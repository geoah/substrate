import Foundation
import Observation

#if canImport(AVFoundation)
@preconcurrency import AVFoundation
#endif

#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

public enum LiveVoicePhase: String, Equatable, Sendable {
    case idle
    case connecting
    case listening
    case thinking
    case working
    case speaking
    case approval
    case error

    public var label: String {
        switch self {
        case .idle: "Ready"
        case .connecting: "Connecting…"
        case .listening: "Listening"
        case .thinking: "Thinking"
        case .working: "Working"
        case .speaking: "Speaking"
        case .approval: "Needs approval"
        case .error: "Connection issue"
        }
    }
}

/// Count microphone samples, so the threshold is independent of tap size.
/// The microphone is echo-cancelled. Ignore isolated clicks and quiet leakage.
struct LiveVoiceInterruption {
    private var loudSamples = 0

    mutating func detect(_ pcm: Data, duringPlayback: Bool) -> Bool {
        guard duringPlayback, !pcm.isEmpty else {
            loudSamples = 0
            return false
        }
        let rms = pcm.withUnsafeBytes { raw -> Double in
            let samples = raw.bindMemory(to: Int16.self)
            let energy = samples.reduce(0.0) { sum, sample in
                let amplitude = Double(Int16(littleEndian: sample)) / 32768
                return sum + amplitude * amplitude
            }
            return (energy / Double(max(1, samples.count))).squareRoot()
        }
        loudSamples = rms >= 0.035 ? loudSamples + pcm.count / 2 : 0
        guard loudSamples >= 1280 else { return false }  // 80 ms at 16 kHz
        loudSamples = 0
        return true
    }
}

public struct LiveVoiceTool: Equatable, Sendable {
    public let callId: String
    public let toolCallId: String
    public let tool: String
    public let callable: String?
}

@MainActor
@Observable
public final class LiveVoiceSession {
    public private(set) var phase: LiveVoicePhase = .idle
    public var active: Bool { phase != .idle && phase != .error }
    public private(set) var isMuted = false
    public private(set) var epoch: UInt32 = 1
    public private(set) var playedMs = 0
    public private(set) var audioLevel: Float = 0
    public private(set) var threadId = ""
    public private(set) var boundThreadId: String?
    public private(set) var sessionId = ""
    public private(set) var agent = ""
    public private(set) var provider: String?
    public private(set) var wire: String?
    public private(set) var model: String?
    public private(set) var voiceName = ""
    public private(set) var resumed = false
    public private(set) var allowsProactiveSpeech = false
    public private(set) var proactiveSpeech = false
    public private(set) var notice: String?
    /// The chat reads the saved rows on each commit and once more on disconnect.
    @ObservationIgnored public var onTranscriptChange: ((String) -> Void)?
    /// Why the microphone is not this app's to listen with now, in a sentence
    /// (`SpeechConfiguration.microphoneTaken`), asked at each start.
    @ObservationIgnored public var microphoneTaken: (@MainActor @Sendable () -> String?)?
    private var finishing = false
    public var canSendText: Bool { active && !finishing && !sessionId.isEmpty && phase != .connecting }
    public private(set) var activeTools: [LiveVoiceTool] = []
    public private(set) var handoffs: [(id: String, summary: String)] = []
    public var mossSummary: String? { handoffs.last?.summary }
    public var mossActiveTool: String? { activeTools.last?.tool }
    private var playing = false
    private var restingPhase: LiveVoicePhase {
        if playing { return .speaking }
        if !pendingApprovals.isEmpty { return .approval }
        if !handoffs.isEmpty || !activeTools.isEmpty { return .working }
        return .listening
    }
    public private(set) var pendingApprovals: [LiveVoicePendingApproval] = []
    public private(set) var transcript: [LiveVoiceTranscriptEntry] = []
    public private(set) var liveUserText = ""
    public private(set) var liveUserFinal = false
    public private(set) var liveUserMessageId: String?
    public private(set) var liveAssistantText = ""
    public private(set) var liveAssistantFinal = false
    public private(set) var liveAssistantInterrupted = false
    public private(set) var liveAssistantMessageId: String?
    public private(set) var liveRevision = 0
    public private(set) var errorMessage: String?

    private var urlSession: URLSession?
    private var webSocketTask: URLSessionWebSocketTask?
    private var receiveTask: Task<Void, Never>?
    private var seq = 0
    private var generation = 0
    private var lastPlaybackPosSentAt: TimeInterval = 0
    private var interruption = LiveVoiceInterruption()

    #if canImport(AVFoundation)
    private var audioEngine: LiveVoiceAudioEngine?
    #endif

    public init() {}

    public func start(
        server: URL,
        token: String,
        agent agentIdentity: String,
        threadId: String? = nil,
        newThread: Bool = false,
        timezone: String = TimeZone.current.identifier
    ) async {
        stop()
        if let why = microphoneTaken?() {
            phase = .error
            errorMessage = why
            return
        }
        let attempt = generation
        phase = .connecting
        errorMessage = nil
        agent = agentIdentity
        boundThreadId = threadId

        do {
            #if canImport(AVFoundation)
            guard await AVAudioApplication.requestRecordPermission() else {
                throw SpeechProblem("Allow microphone access in Settings → Privacy & Security → Microphone.")
            }
            #endif
            guard generation == attempt else { return }
            let ticket = try await mintTicket(server: server, token: token)
            guard generation == attempt else { return }
            guard let wsURL = liveVoiceWebSocketURL(server: server, agentIdentity: agentIdentity, ticket: ticket.ticket) else {
                throw SpeechProblem("Could not build the voice session WebSocket URL.")
            }

            let session = URLSession(configuration: .ephemeral)
            var req = URLRequest(url: wsURL)
            req.timeoutInterval = 15
            let task = session.webSocketTask(with: req)
            self.urlSession = session
            self.webSocketTask = task
            task.resume()

            var startPayload: [String: Any] = [
                "type": "session.start",
                "codec": "pcm16",
                "timezone": timezone,
            ]
            if let threadId, !threadId.isEmpty, !newThread {
                startPayload["threadId"] = threadId
            }
            if newThread {
                startPayload["newThread"] = true
            }
            try await sendJSON(startPayload, on: task)

            // The server expects session.start before any microphone frames.
            guard self.webSocketTask === task else { return }
            #if canImport(AVFoundation)
            let audio = LiveVoiceAudioEngine()
            self.audioEngine = audio
            try audio.start(
                onCapturePCM: { [weak self] data in
                    Task { @MainActor [weak self] in
                        guard let self, self.generation == attempt else { return }
                        self.sendCapturePCM(data)
                    }
                },
                onLevels: { [weak self] level, playing in
                    Task { @MainActor [weak self] in
                        guard let self, self.generation == attempt else { return }
                        self.updateAudioLevel(level, playing: playing)
                    }
                },
                onPlaybackDrained: { [weak self] epoch in
                    Task { @MainActor [weak self] in
                        guard let self, self.generation == attempt else { return }
                        self.playbackFinished(epoch: epoch)
                    }
                }
            )
            #endif

            receiveTask = Task { [weak self, task] in
                while !Task.isCancelled {
                    do {
                        let msg = try await task.receive()
                        guard self?.webSocketTask === task else { return }
                        self?.handleWebSocketMessage(msg)
                    } catch {
                        guard !Task.isCancelled, let self, self.webSocketTask === task else { return }
                        self.handleServerEvent(.error(message: error.localizedDescription, code: nil, fatal: true))
                        return
                    }
                }
            }
        } catch {
            guard generation == attempt else { return }
            stop()
            phase = .error
            errorMessage = error.localizedDescription
        }
    }

    public func toggleMute() {
        guard !finishing else { return }
        isMuted.toggle()
        interruption = LiveVoiceInterruption()
        #if canImport(AVFoundation)
        audioEngine?.setMuted(isMuted)
        #endif
    }

    public func dismissNotice() {
        notice = nil
    }

    public func setProactiveSpeech(_ enabled: Bool) {
        guard allowsProactiveSpeech else { return }
        sendControlJSON(["type": "session.preferences", "proactiveSpeech": enabled])
    }

    public func bargeIn() {
        if finishing {
            stop()
            return
        }
        let stoppedEpoch = epoch
        epoch &+= 1
        playing = false
        interruption = LiveVoiceInterruption()
        var currentPlayed = playedMs
        #if canImport(AVFoundation)
        if let audioEngine {
            currentPlayed = audioEngine.flushPlayback(nextEpoch: epoch)
        }
        #endif
        playedMs = currentPlayed
        phase = restingPhase
        sendControlJSON(["type": "barge_in", "epoch": stoppedEpoch, "playedMs": currentPlayed])
    }

    public func decideApproval(_ approval: LiveVoicePendingApproval, approve: Bool) {
        sendControlJSON([
            "type": "approval.decide",
            "id": approval.id,
            "kind": approval.kind,
            "decision": approve ? "approve" : "deny",
        ])
    }

    public func clearError() {
        errorMessage = nil
        if phase == .error {
            phase = .idle
        }
    }

    @discardableResult public func sendText(_ text: String) -> Bool {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard canSendText, !trimmed.isEmpty else { return false }
        liveUserText = trimmed
        liveUserFinal = true
        liveUserMessageId = nil
        liveAssistantText = ""
        liveAssistantFinal = false
        liveAssistantInterrupted = false
        liveAssistantMessageId = nil
        if restingPhase == .listening {
            phase = .thinking
        }
        liveRevision += 1
        // The server finalizes this entry when it returns its stored message id.
        upsertTranscript(role: .user, text: trimmed, isFinal: false)
        sendControlJSON(["type": "text", "text": trimmed, "turnComplete": true])
        return true
    }

    private func disconnect() {
        receiveTask?.cancel()
        receiveTask = nil
        webSocketTask?.cancel(with: .normalClosure, reason: nil)
        webSocketTask = nil
        urlSession?.invalidateAndCancel()
        urlSession = nil
    }

    public func stop(preserveError: Bool = false) {
        generation &+= 1
        disconnect()
        if !threadId.isEmpty { onTranscriptChange?(threadId) }
        finishing = false
        #if canImport(AVFoundation)
        audioEngine?.stop()
        audioEngine = nil
        #endif
        audioLevel = 0
        epoch = 1
        playedMs = 0
        interruption = LiveVoiceInterruption()
        isMuted = false
        threadId = ""
        boundThreadId = nil
        sessionId = ""
        provider = nil
        wire = nil
        model = nil
        lastPlaybackPosSentAt = 0
        resumed = false
        playing = false
        activeTools = []
        handoffs = []
        allowsProactiveSpeech = false
        proactiveSpeech = false
        notice = nil
        pendingApprovals = []
        transcript = []
        liveUserText = ""
        liveUserFinal = false
        liveUserMessageId = nil
        liveAssistantText = ""
        liveAssistantFinal = false
        liveAssistantInterrupted = false
        liveAssistantMessageId = nil
        if !preserveError {
            errorMessage = nil
            phase = .idle
        } else if phase != .error {
            phase = .idle
        }
    }

    // Exposed cleanly for unit tests validating epoch fencing and event handling.
    public func handleBinaryFrame(_ data: Data) -> Bool {
        guard let frame = try? LiveVoiceBinaryFrame.decode(data),
            frame.codec == .pcm16
        else {
            return false
        }
        guard frame.epoch >= epoch else {
            return false
        }
        if frame.epoch > epoch {
            epoch = frame.epoch
            #if canImport(AVFoundation)
            _ = audioEngine?.flushPlayback(nextEpoch: epoch)
            #endif
        }
        #if canImport(AVFoundation)
        audioEngine?.enqueuePCM16(frame.payload, epoch: frame.epoch)
        #endif
        if !frame.payload.isEmpty {
            let wasPlaying = playing
            playing = true
            phase = .speaking
            if !wasPlaying, wire == "sonioxomnio" {
                lastPlaybackPosSentAt = Date().timeIntervalSinceReferenceDate
                sendPlaybackPosition(epoch: frame.epoch, playedMs: 0, playing: true)
            }
        }
        return true
    }

    // A turn can finish on the wire while seconds of audio remain queued.
    func playbackFinished(epoch: UInt32) {
        guard self.epoch == epoch, playing else { return }
        #if canImport(AVFoundation)
        guard audioEngine?.hasPendingAudio != true else { return }
        if let audioEngine {
            playedMs = max(playedMs, audioEngine.playedMs())
        }
        #endif
        playing = false
        if wire == "sonioxomnio" {
            lastPlaybackPosSentAt = Date().timeIntervalSinceReferenceDate
            sendPlaybackPosition(epoch: epoch, playedMs: playedMs, playing: false)
        }
        if finishing {
            stop()
        } else {
            phase = restingPhase
        }
    }

    public func handleServerEvent(_ event: LiveVoiceServerEvent) {
        switch event {
        case let .preferences(enabled):
            proactiveSpeech = allowsProactiveSpeech && enabled
        case let .sessionReady(sid, tid, ag, voice, _, isResumed, proactive, enabled, prov, wireName, modelName):
            allowsProactiveSpeech = proactive
            proactiveSpeech = proactive && enabled
            sessionId = sid
            threadId = tid
            if !tid.isEmpty {
                boundThreadId = tid
            }
            agent = ag
            provider = prov
            wire = wireName
            model = modelName
            lastPlaybackPosSentAt = 0
            voiceName = voice
            resumed = isResumed
            phase = .listening
            liveRevision += 1
        case .sessionEnded:
            // The server finished before the speaker played the last buffers.
            // Disconnect immediately and let only the goodbye finish.
            if playing {
                finishing = true
                disconnect()
                isMuted = true
                #if canImport(AVFoundation)
                audioEngine?.setMuted(true)
                #endif
            } else {
                stop()
            }
        case let .transcriptUser(text, isFinal, messageId):
            if text.isEmpty, !isFinal {
                if !liveUserFinal {
                    liveUserText = ""
                    liveUserMessageId = nil
                    if let last = transcript.last, last.role == .user, !last.isFinal {
                        transcript.removeLast()
                    }
                    liveRevision += 1
                }
                return
            }
            if liveUserFinal, !liveAssistantText.isEmpty || liveAssistantFinal {
                liveAssistantText = ""
                liveAssistantFinal = false
                liveAssistantInterrupted = false
                liveAssistantMessageId = nil
                liveUserMessageId = nil
            }
            liveUserText = text
            liveUserFinal = isFinal
            if let messageId, !messageId.isEmpty {
                liveUserMessageId = messageId
            } else if !isFinal {
                liveUserMessageId = nil
            }
            upsertTranscript(role: .user, text: text, isFinal: isFinal)
            if isFinal, !threadId.isEmpty { onTranscriptChange?(threadId) }
            if isFinal, phase == .listening {
                phase = .thinking
            }
            liveRevision += 1
        case let .transcriptAssistant(text, isFinal, interrupted, spoken, messageId):
            liveAssistantText = text
            liveAssistantFinal = isFinal
            liveAssistantInterrupted = interrupted
            if let messageId, !messageId.isEmpty {
                liveAssistantMessageId = messageId
            }
            upsertTranscript(role: .assistant, text: text, isFinal: isFinal, interrupted: interrupted, spokenMs: spoken)
            if isFinal, !threadId.isEmpty { onTranscriptChange?(threadId) }
            liveRevision += 1
        case let .turnInterrupted(nextEpoch, played):
            guard nextEpoch >= epoch else { return }
            #if canImport(AVFoundation)
            if nextEpoch != epoch { _ = audioEngine?.flushPlayback(nextEpoch: nextEpoch) }
            #endif
            epoch = nextEpoch
            playedMs = played
            // A preview can include words never played. The server sends
            // a separate final if any of the utterance was heard.
            if !liveAssistantFinal {
                liveAssistantText = ""
                liveAssistantMessageId = nil
                transcript.removeAll { $0.role == .assistant && !$0.isFinal }
            }
            liveAssistantInterrupted = true
            liveAssistantFinal = true
            playing = false
            interruption = LiveVoiceInterruption()
            phase = restingPhase
            liveRevision += 1
        case .turnComplete:
            liveAssistantFinal = true
            phase = restingPhase
            liveRevision += 1
        case let .mossWorking(summary, callId):
            handoffs.removeAll { $0.id == callId }
            handoffs.append((callId, summary))
            phase = restingPhase
            liveRevision += 1
        case let .mossProgress(tool, state, callId, toolCallId, callable):
            guard state == "started" || state == "finished" else { return }
            let id = toolCallId.isEmpty ? tool : toolCallId
            activeTools.removeAll { $0.callId == callId && $0.toolCallId == id }
            if state == "started" {
                activeTools.append(LiveVoiceTool(callId: callId, toolCallId: id, tool: tool, callable: callable))
            }
            phase = restingPhase
            liveRevision += 1
        case let .mossDone(_, callId):
            finishCalls([callId])
        case let .toolCanceled(ids):
            finishCalls(Set(ids))
        case let .approvalPending(item):
            pendingApprovals.removeAll { $0.id == item.id }
            pendingApprovals.append(item)
            phase = restingPhase
            liveRevision += 1
        case let .approvalResolved(kind, id, via, to):
            pendingApprovals.removeAll { $0.id == id }
            let short = kind.split(separator: "/").last.map(String.init) ?? "item"
            upsertTranscript(role: .system, text: "\(short) \(to) via \(via)", isFinal: true)
            phase = restingPhase
            liveRevision += 1
        case let .proactiveNote(summary):
            notice = summary
            liveRevision += 1
        case let .error(message, _, fatal):
            if fatal {
                errorMessage = message
                phase = .error
                stop(preserveError: true)
            } else {
                notice = message
                liveRevision += 1
            }
        case .ignored:
            break
        }
    }

    private func finishCalls(_ ids: Set<String>) {
        handoffs.removeAll { ids.contains($0.id) }
        activeTools.removeAll { ids.contains($0.callId) }
        phase = restingPhase
        liveRevision += 1
    }

    private func handleWebSocketMessage(_ msg: URLSessionWebSocketTask.Message) {
        switch msg {
        case let .data(bytes):
            _ = handleBinaryFrame(bytes)
        case let .string(text):
            handleServerEvent(LiveVoiceServerEvent.parse(Data(text.utf8), minimumEpoch: epoch))
        @unknown default:
            break
        }
    }

    private func updateAudioLevel(_ level: Float, playing isPlaybackChunk: Bool) {
        audioLevel = level
        #if canImport(AVFoundation)
        if self.playing || isPlaybackChunk, let audioEngine {
            playedMs = audioEngine.playedMs()
            if self.playing, wire == "sonioxomnio" {
                let now = Date().timeIntervalSinceReferenceDate
                if now - lastPlaybackPosSentAt >= 0.25 {
                    lastPlaybackPosSentAt = now
                    sendPlaybackPosition(epoch: epoch, playedMs: playedMs, playing: true)
                }
            }
        }
        #endif
    }

    private func sendPlaybackPosition(epoch: UInt32, playedMs: Int, playing: Bool) {
        guard wire == "sonioxomnio", !sessionId.isEmpty else { return }
        sendControlJSON([
            "type": "playback.position",
            "epoch": epoch,
            "playedMs": max(0, playedMs),
            "playing": playing,
        ])
    }

    private func sendCapturePCM(_ pcm: Data) {
        guard !isMuted, let task = webSocketTask else { return }
        #if canImport(AVFoundation)
        if wire != "sonioxomnio", interruption.detect(pcm, duringPlayback: audioEngine?.hasPendingAudio == true) {
            bargeIn()
        }
        #endif
        let frame = LiveVoiceBinaryFrame(codec: .pcm16, epoch: epoch, payload: pcm).encode()
        Task {
            try? await task.send(.data(frame))
        }
    }

    private func sendControlJSON(_ payload: [String: Any]) {
        guard let task = webSocketTask else { return }
        Task {
            try? await sendJSON(payload, on: task)
        }
    }

    private func sendJSON(_ payload: [String: Any], on task: URLSessionWebSocketTask) async throws {
        let data = try JSONSerialization.data(withJSONObject: payload)
        guard let text = String(data: data, encoding: .utf8) else { return }
        try await task.send(.string(text))
    }

    private func mintTicket(server: URL, token: String) async throws -> LiveVoiceTicket {
        let url = server.appendingPathComponent("api/v1/voice/tickets")
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        let (data, response) = try await URLSession.shared.data(for: req)
        guard let http = response as? HTTPURLResponse, (200 ..< 300).contains(http.statusCode) else {
            let code = (response as? HTTPURLResponse)?.statusCode ?? 0
            if code == 404 {
                throw SpeechProblem("This server doesn't support live voice yet.")
            }
            throw SpeechProblem("Voice authentication ticket request failed (\(code)).")
        }
        return try JSONDecoder().decode(LiveVoiceTicket.self, from: data)
    }

    private func upsertTranscript(
        role: LiveVoiceTranscriptEntry.Role,
        text: String,
        isFinal: Bool,
        interrupted: Bool = false,
        spokenMs: Int? = nil
    ) {
        guard !text.isEmpty else { return }
        if let last = transcript.last, last.role == role, !last.isFinal {
            transcript[transcript.count - 1].text = text
            transcript[transcript.count - 1].isFinal = isFinal
            transcript[transcript.count - 1].interrupted = interrupted
            transcript[transcript.count - 1].spokenMs = spokenMs
        } else {
            seq += 1
            transcript.append(
                LiveVoiceTranscriptEntry(
                    id: "\(role.rawValue)-\(seq)",
                    role: role,
                    text: text,
                    isFinal: isFinal,
                    interrupted: interrupted,
                    spokenMs: spokenMs
                ))
        }
        if transcript.count > 50 {
            transcript.removeFirst(transcript.count - 50)
        }
    }
}
