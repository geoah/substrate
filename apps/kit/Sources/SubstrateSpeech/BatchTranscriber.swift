#if canImport(Speech)
@preconcurrency import AVFoundation
import Foundation
import Speech

/// A recording made into text after the fact, through the source the
/// owner chose: the slower, more careful pass a recorder keeps after the
/// live words. A source that cannot run falls back to the device, as live.
public struct BatchTranscriber: Sendable {
    public var configuration: SpeechConfiguration

    public init(configuration: SpeechConfiguration) {
        self.configuration = configuration
    }

    public struct Result: Equatable, Sendable {
        public var text: String
        public var source: Transcriber.Running
        public var notice: String?
    }

    /// `wav` is 16-bit PCM, as `Transcriber.recording` keeps it.
    public func transcribe(wav: Data, localeID: String?) async throws -> Result {
        let wanted = localeID.map(Locale.init(identifier:)) ?? Locale.current
        let language = wanted.language.languageCode?.identifier
        let settings = configuration.settings()
        var notice: String?
        switch settings.source {
        case .onDevice:
            break
        case .ownKey:
            let vendor = settings.vendor ?? .openai
            if let key = configuration.keys?.key(vendor) {
                let text = try await OwnKeyTranscription(vendor: vendor, key: key).transcribe(wav: wav, language: language)
                return Result(text: text, source: .vendor(vendor, hosted: false))
            }
            notice = "No \(vendor.name) key is set, so this device transcribed it."
        case .substrate:
            if let client = await configuration.substrate() {
                let hosted = HostedSpeech(client: client)
                let offers = (try? await hosted.offers())?.filter { $0.batchModel != nil } ?? []
                if let vendor = settings.vendor.flatMap({ v in offers.contains { $0.vendor == v } ? v : nil }) ?? offers.first?.vendor {
                    let transcript = try await hosted.transcribe(wav: wav, vendor: vendor, language: language)
                    return Result(text: transcript.text, source: .vendor(vendor, hosted: true))
                }
                notice = "This substrate offers no transcription, so this device transcribed it."
            } else {
                notice = "Not signed in to a substrate, so this device transcribed it."
            }
        }
        return Result(text: try await Self.onDevice(wav: wav, locale: wanted), source: .onDevice, notice: notice)
    }

    /// Apple's model over a file: the same module live dictation uses,
    /// reading the whole file and finishing at its end.
    static func onDevice(wav: Data, locale: Locale) async throws -> String {
        let url = FileManager.default.temporaryDirectory.appending(path: "speech-\(UUID().uuidString).wav")
        try wav.write(to: url)
        defer { try? FileManager.default.removeItem(at: url) }
        let module = try await Transcriber.module(for: locale, update: { _ in })
        let file = try AVAudioFile(forReading: url)
        let collected = Task {
            var text = ""
            for try await (piece, final) in module.results where final { text = Transcriber.join(text, piece) }
            return text
        }
        let analyzer = SpeechAnalyzer(modules: [module.speech])
        if let last = try await analyzer.analyzeSequence(from: file) {
            try await analyzer.finalizeAndFinish(through: last)
        } else {
            await analyzer.cancelAndFinishNow()
        }
        return try await collected.value.trimmingCharacters(in: .whitespacesAndNewlines)
    }
}
#endif
