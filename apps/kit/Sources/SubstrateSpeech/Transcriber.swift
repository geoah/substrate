#if canImport(Speech)
@preconcurrency import AVFoundation
import Foundation
import Observation
import Speech
import SubstrateAPI

/// What a transcriber needs from the app: the owner's choice, their keys,
/// and the substrate it is signed in to, read at each start so a change in
/// Settings takes effect at the next one.
public struct SpeechConfiguration: Sendable {
    public var appName: String
    public var settings: @Sendable () -> SpeechSettings
    public var keys: SpeechKeys?
    /// The signed-in substrate, or nil while signed out.
    public var substrate: @Sendable () async -> SubstrateClient?
    /// Why the microphone is not this app's to listen with now, in a
    /// sentence; nil where it is free. Asked at each start. For an app that
    /// also records on its own (a meeting): it has one audio session, so
    /// whatever starts to listen takes the microphone from the recording,
    /// and whatever stops ends the session for both.
    public var microphoneTaken: (@MainActor @Sendable () -> String?)?

    public init(
        appName: String, settings: @escaping @Sendable () -> SpeechSettings, keys: SpeechKeys?,
        substrate: @escaping @Sendable () async -> SubstrateClient?
    ) {
        self.appName = appName
        self.settings = settings
        self.keys = keys
        self.substrate = substrate
    }

    /// On this device alone.
    public static func onDevice(appName: String) -> SpeechConfiguration {
        SpeechConfiguration(appName: appName, settings: { SpeechSettings() }, keys: nil, substrate: { nil })
    }
}

/// Speech to text from the microphone, live, through the source the owner
/// chose: Apple's on-device model (`SpeechAnalyzer`), a vendor through the
/// substrate, or a vendor with the owner's own key. Finalized words and the
/// guess after them are kept apart, so a field can draw the guess dimmed.
/// A source that cannot run (no key, no substrate, offline) falls back to
/// the device and says why in `notice`.
@MainActor
@Observable
public final class Transcriber {
    public enum State: Equatable, Sendable {
        case idle
        /// Asking for access, connecting, or downloading the speech model.
        case preparing(String)
        case listening
        case finishing
    }

    /// Which source is listening now.
    public enum Running: Equatable, Sendable {
        case onDevice
        case vendor(SpeechVendor, hosted: Bool)
    }

    public private(set) var state = State.idle
    public private(set) var finalized = ""
    public private(set) var volatile = ""
    /// The input's loudness, 0 to 1, for the meter.
    public private(set) var level: Float = 0
    /// Why listening stopped or never started, in a sentence.
    public var problem: String?
    /// Why the chosen source is not the one listening, in a sentence.
    public private(set) var notice: String?
    public private(set) var running: Running?
    /// The last session's audio as a 16 kHz WAV, where `start` was asked to
    /// keep it: for a transcript after the fact (`BatchTranscriber`).
    public private(set) var recording: Data?

    public var configuration: SpeechConfiguration

    @ObservationIgnored private var engine: AVAudioEngine?
    @ObservationIgnored private var analyzer: SpeechAnalyzer?
    @ObservationIgnored private var analyzerInput: AsyncStream<AnalyzerInput>.Continuation?
    @ObservationIgnored private var socket: LiveSocket?
    @ObservationIgnored private var kept: PCMRecording?
    @ObservationIgnored private var results: Task<Void, Never>?
    @ObservationIgnored private var lastWords: CheckedContinuation<Void, Never>?
    /// Whether Stop's queued audio and closing frames are sent. A vendor
    /// that answers no end of input ends Stop with its next final words,
    /// and a final for an earlier turn can arrive while the tail is still
    /// queued: only one after this answers Stop, or the tail is cut.
    @ObservationIgnored private var inputSent = false
    @ObservationIgnored private var interruption: NSObjectProtocol?
    @ObservationIgnored private var routeChange: NSObjectProtocol?
    @ObservationIgnored private var generation = 0

    public init(configuration: SpeechConfiguration = .onDevice(appName: "This app")) {
        self.configuration = configuration
    }

    public var active: Bool { state != .idle }
    public var heard: String { finalized + volatile }

    /// Starts listening in `localeID`'s language, else the device's.
    /// `keepRecording` keeps the audio for `recording`; `configuration`
    /// replaces the one it was made with.
    public func start(localeID: String?, keepRecording: Bool = false, using override: SpeechConfiguration? = nil) async {
        guard state == .idle else { return }
        if let override { configuration = override }
        generation += 1
        let generation = generation
        problem = nil
        notice = nil
        finalized = ""
        volatile = ""
        recording = nil
        if let why = configuration.microphoneTaken?() {
            problem = why
            return
        }
        state = .preparing("Starting…")
        let wanted = localeID.map(Locale.init(identifier:)) ?? Locale.current
        do {
            let allowed = Self.inputFile != nil ? true : await Self.microphoneAllowed()
            guard allowed else {
                throw SpeechProblem("\(configuration.appName) may not use the microphone. Allow it in Settings → Privacy & Security → Microphone.")
            }
            let plan = await plan(language: wanted.language.languageCode?.identifier)
            guard generation == self.generation else { return }
            notice = plan.notice
            let session: LiveSocket?
            let module: Module?
            switch plan.route {
            case .onDevice:
                session = nil
                module = try await Self.module(for: wanted, update: { [weak self] in self?.state = .preparing($0) })
                running = .onDevice
            case .vendor(let wire, let hosted):
                session = LiveSocket(wire)
                module = nil
                running = .vendor(wire.vendor, hosted: hosted)
            }
            // Closed on every way out of this start but the one that hands
            // it to `socket`: a start that throws or is overtaken leaves no
            // connection to the vendor open.
            var unclaimed = session
            defer { unclaimed?.close() }
            guard generation == self.generation else { return }
            try configureSession()
            let format: AVAudioFormat?
            if let module {
                format = await SpeechAnalyzer.bestAvailableAudioFormat(compatibleWith: [module.speech])
                guard format != nil else { throw SpeechProblem("This device has no audio format the speech model reads.") }
            } else {
                format = nil
            }
            // Stopped while it was being asked (a hold let go at once):
            // nothing is listening yet, and nothing will. The session is
            // let go unless a newer start holds it.
            guard generation == self.generation else {
                if state == .idle { await teardown() }
                return
            }
            let engine = AVAudioEngine()
            let input = try Self.input(engine)
            let node = input.node
            let natural = node.outputFormat(forBus: 0)
            guard natural.sampleRate > 0 else { throw SpeechProblem("No microphone is available.") }
            let fan = AudioFan { [weak self] level in Task { @MainActor in self?.level = level } }
            var analyzer: SpeechAnalyzer?
            if let module, let format {
                let (stream, continuation) = AsyncStream<AnalyzerInput>.makeStream()
                try fan.add(from: natural, to: format) { continuation.yield(AnalyzerInput(buffer: $0)) }
                let made = SpeechAnalyzer(modules: [module.speech])
                try await made.start(inputSequence: stream)
                analyzer = made
                analyzerInput = continuation
            }
            if let session {
                try fan.add(from: natural, to: AudioFan.pcm16(session.wire.sampleRate)) { session.send(AudioFan.bytes($0)) }
                session.open()
            }
            if keepRecording {
                let kept = PCMRecording(rate: 16000)
                try fan.add(from: natural, to: AudioFan.pcm16(16000)) { kept.append(AudioFan.bytes($0)) }
                self.kept = kept
            }
            node.installTap(onBus: 0, bufferSize: 2048, format: natural, block: fan.tap())
            engine.prepare()
            try engine.start()
            input.play()
            // Stopped while it started: what this start built is let go,
            // never left listening after the stop answered, and never put
            // in the place of a newer start's.
            guard generation == self.generation else {
                node.removeTap(onBus: 0)
                engine.stop()
                analyzerInput?.finish()
                await analyzer?.cancelAndFinishNow()
                if state == .idle { await teardown() }
                return
            }
            self.engine = engine
            self.analyzer = analyzer
            self.socket = session
            unclaimed = nil
            if let module {
                results = Task { [weak self] in
                    do {
                        for try await (text, final) in module.results {
                            self?.take(final ? .final(text) : .guess(text))
                        }
                    } catch {}
                }
            } else if let session {
                results = Task { [weak self] in
                    for await event in session.events { self?.take(event) }
                    self?.wordsDone()
                }
            }
            observeInterruptions()
            state = .listening
        } catch {
            await teardown()
            problem = (error as? SpeechProblem)?.text ?? "Couldn't start listening: \(error.localizedDescription)"
            running = nil
            state = .idle
        }
    }

    private func take(_ event: SpeechEvent) {
        switch event {
        case .guess(let text):
            volatile = finalized.isEmpty ? text : (text.isEmpty ? "" : Self.join(" ", text))
        case .final(let text):
            finalized = Self.join(finalized, text)
            volatile = ""
            if state == .finishing, inputSent, socket?.wire.answersFinish == false { wordsDone() }
        case .failed(let text):
            problem = text
            if state == .listening { Task { await self.stop() } }
        case .finished:
            wordsDone()
        }
    }

    private func wordsDone() {
        lastWords?.resume()
        lastWords = nil
    }

    /// Stops listening and answers everything heard, finalized within a
    /// moment; what is still a guess then is kept as heard.
    @discardableResult
    public func stop() async -> String {
        guard state != .idle else { return heard }
        generation += 1
        state = .finishing
        engine?.inputNode.removeTap(onBus: 0)
        engine?.stop()
        analyzerInput?.finish()
        if let analyzer {
            let finishing = Task { try? await analyzer.finalizeAndFinishThroughEndOfInput() }
            let deadline = Task {
                try? await Task.sleep(for: .seconds(1))
                await analyzer.cancelAndFinishNow()
            }
            await finishing.value
            deadline.cancel()
            _ = await withTaskGroup(of: Void.self) { [results] group in
                if let results { group.addTask { await results.value } }
                group.addTask { try? await Task.sleep(for: .milliseconds(400)) }
                await group.next()
                group.cancelAll()
            }
        }
        if let socket {
            // A vendor answers the end of the input with the last words, or
            // with nothing where the last turn was answered already. Sending
            // the queued audio and the closing frames, and waiting for that
            // answer, share one deadline: a socket that stalls is closed at
            // it, and what was heard is kept.
            inputSent = false
            Task { [weak self] in
                await socket.endInput()
                self?.inputSent = true
            }
            let deadline = Task { [weak self] in
                do { try await Task.sleep(for: .seconds(3)) } catch { return }
                socket.close()
                self?.wordsDone()
            }
            await withCheckedContinuation { lastWords = $0 }
            deadline.cancel()
        }
        let text = heard
        recording = kept?.wav
        await teardown()
        state = .idle
        return text
    }

    /// Stops without waiting for the last words. One that is not listening
    /// is left alone: the app's audio session is then somebody else's, and
    /// not this one's to end.
    public func cancel() {
        guard state != .idle else { return }
        generation += 1
        wordsDone()
        Task {
            await analyzer?.cancelAndFinishNow()
            await teardown()
            state = .idle
        }
    }

    private func teardown() async {
        engine?.inputNode.removeTap(onBus: 0)
        engine?.stop()
        engine = nil
        analyzerInput?.finish()
        analyzerInput = nil
        socket?.close()
        socket = nil
        results?.cancel()
        results = nil
        analyzer = nil
        kept = nil
        level = 0
        if let interruption { NotificationCenter.default.removeObserver(interruption) }
        if let routeChange { NotificationCenter.default.removeObserver(routeChange) }
        interruption = nil
        routeChange = nil
        #if os(iOS)
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
        #endif
    }

    private func configureSession() throws {
        #if os(iOS)
        let session = AVAudioSession.sharedInstance()
        try session.setCategory(.playAndRecord, mode: .spokenAudio, options: [.duckOthers, .defaultToSpeaker, .allowBluetoothHFP])
        try session.setActive(true, options: .notifyOthersOnDeactivation)
        #endif
    }

    /// A call, Siri or another app taking the input, or the input changing
    /// under the engine (headphones in or out, whose format the tap no longer
    /// matches), stops listening and keeps what was heard.
    private func observeInterruptions() {
        #if os(iOS)
        let stop: @Sendable (Notification) -> Void = { [weak self] _ in
            Task { @MainActor in
                guard let self, self.state == .listening else { return }
                await self.stop()
            }
        }
        interruption = NotificationCenter.default.addObserver(
            forName: AVAudioSession.interruptionNotification, object: nil, queue: .main, using: stop)
        routeChange = NotificationCenter.default.addObserver(
            forName: AVAudioSession.routeChangeNotification, object: nil, queue: .main, using: stop)
        #endif
    }

    /// Two runs of heard words, a space between them unless one is there or
    /// the second opens with punctuation.
    nonisolated public static func join(_ head: String, _ tail: String) -> String {
        guard let last = head.last, let first = tail.first else { return head + tail }
        if last.isWhitespace || first.isWhitespace || ",.;:!?)".contains(first) { return head + tail }
        return head + " " + tail
    }

    // MARK: Which source listens

    private enum Route {
        case onDevice
        case vendor(LiveWire, hosted: Bool)
    }

    private struct Plan {
        var route: Route
        var notice: String?
    }

    /// The owner's choice where it can run, else the device with the reason.
    private func plan(language: String?) async -> Plan {
        let settings = configuration.settings()
        switch settings.source {
        case .onDevice:
            return Plan(route: .onDevice)
        case .ownKey:
            let vendor = settings.vendor ?? .openai
            guard let key = configuration.keys?.key(vendor) else {
                return Plan(route: .onDevice, notice: "No \(vendor.name) key is set, so this device is listening. Add one in Settings → Voice.")
            }
            do {
                return Plan(route: .vendor(try LiveWire.make(.ownKey(key), vendor: vendor, language: language), hosted: false))
            } catch {
                return Plan(route: .onDevice, notice: (error as? SpeechProblem)?.text)
            }
        case .substrate:
            state = .preparing("Connecting…")
            guard let client = await configuration.substrate() else {
                return Plan(route: .onDevice, notice: "Not signed in to a substrate, so this device is listening.")
            }
            let hosted = HostedSpeech(client: client)
            do {
                let offers = try await hosted.offers().filter { $0.liveModel != nil }
                guard let vendor = settings.vendor.flatMap({ v in offers.contains { $0.vendor == v } ? v : nil }) ?? offers.first?.vendor else {
                    return Plan(route: .onDevice, notice: "This substrate offers no live transcription, so this device is listening.")
                }
                let session = try await hosted.session(vendor, language: language)
                return Plan(route: .vendor(try LiveWire.make(.minted(session), vendor: vendor, language: language), hosted: true))
            } catch {
                let why = (error as? LocalizedError)?.errorDescription ?? error.localizedDescription
                return Plan(route: .onDevice, notice: "The substrate's transcription is unavailable (\(why)), so this device is listening.")
            }
        }
    }

    // MARK: The on-device model

    struct Module {
        let speech: any SpeechModule
        let results: AsyncThrowingStream<(String, Bool), Error>
    }

    nonisolated static func module(for wanted: Locale, update: @MainActor @Sendable (String) -> Void) async throws -> Module {
        let module = try await moduleFor(wanted)
        if let request = try await AssetInventory.assetInstallationRequest(supporting: [module.speech]) {
            await update("Downloading the speech model…")
            try await request.downloadAndInstall()
        }
        return module
    }

    nonisolated private static func moduleFor(_ wanted: Locale) async throws -> Module {
        if SpeechTranscriber.isAvailable,
            let locale = await supported(
                wanted, all: { await SpeechTranscriber.supportedLocales },
                equivalent: { await SpeechTranscriber.supportedLocale(equivalentTo: $0) })
        {
            let transcriber = SpeechTranscriber(
                locale: locale, transcriptionOptions: [],
                reportingOptions: [.volatileResults], attributeOptions: [])
            return Module(speech: transcriber, results: map(transcriber.results) { (String($0.text.characters), $0.isFinal) })
        }
        if let locale = await supported(
            wanted, all: { await DictationTranscriber.supportedLocales },
            equivalent: { await DictationTranscriber.supportedLocale(equivalentTo: $0) })
        {
            let transcriber = DictationTranscriber(locale: locale, preset: .progressiveLongDictation)
            return Module(speech: transcriber, results: map(transcriber.results) { (String($0.text.characters), $0.isFinal) })
        }
        throw SpeechProblem(
            "Speech recognition doesn't support \(wanted.localizedString(forIdentifier: wanted.identifier) ?? wanted.identifier) on this device. Pick another language in Settings → Voice."
        )
    }

    /// The locale itself, else one of the same language.
    nonisolated private static func supported(
        _ wanted: Locale, all: () async -> [Locale],
        equivalent: (Locale) async -> Locale?
    ) async -> Locale? {
        if let match = await equivalent(wanted) { return match }
        let language = wanted.language.languageCode
        return await all().first { $0.language.languageCode == language }
    }

    nonisolated private static func map<S: AsyncSequence & Sendable>(
        _ sequence: S, _ transform: @escaping @Sendable (S.Element) -> (String, Bool)
    ) -> AsyncThrowingStream<(String, Bool), Error> where S.Element: Sendable {
        AsyncThrowingStream { continuation in
            let task = Task {
                do {
                    for try await element in sequence { continuation.yield(transform(element)) }
                    continuation.finish()
                } catch {
                    continuation.finish(throwing: error)
                }
            }
            continuation.onTermination = { _ in task.cancel() }
        }
    }

    // MARK: The input

    struct Input {
        let node: AVAudioNode
        let play: () -> Void
    }

    /// The microphone; in a debug build, a recording in its place where the
    /// `SubstrateSpeechInputFile` default names one (a launch argument
    /// `-SubstrateSpeechInputFile <path>`), played at its own pace and
    /// heard by no one: what a simulator, which has nobody speaking to it,
    /// is driven with.
    static func input(_ engine: AVAudioEngine) throws -> Input {
        #if DEBUG
        if let path = inputFile {
            let file = try AVAudioFile(forReading: URL(fileURLWithPath: path))
            let player = AVAudioPlayerNode()
            engine.attach(player)
            engine.connect(player, to: engine.mainMixerNode, format: file.processingFormat)
            engine.mainMixerNode.outputVolume = 0
            return Input(node: player) {
                player.scheduleFile(file, at: nil)
                player.play()
            }
        }
        #endif
        return Input(node: engine.inputNode) {}
    }

    nonisolated static var inputFile: String? {
        #if DEBUG
        UserDefaults.standard.string(forKey: "SubstrateSpeechInputFile")
        #else
        nil
        #endif
    }

    /// The system answers on a thread of its own: asked through the call
    /// that is awaited, never through a block made here on the main actor.
    static func microphoneAllowed() async -> Bool {
        await AVAudioApplication.requestRecordPermission()
    }
}
#endif
