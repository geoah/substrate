import Foundation

/// What a live session says as it hears: a guess that replaces the one
/// before it, or words that are final and are never taken back.
public enum SpeechEvent: Equatable, Sendable {
    case guess(String)
    case final(String)
    /// The vendor ended the session, in a sentence.
    case failed(String)
    /// Everything sent was answered; nothing more comes.
    case finished
}

/// A live connection to one vendor: where it is, how its credential is
/// presented, what audio it reads, and its messages each way. The parsers
/// are pure, so each vendor's protocol is tested without a socket.
public struct LiveWire: Sendable {
    public var vendor: SpeechVendor
    public var request: URLRequest
    /// The rate the vendor reads, PCM 16-bit little-endian, mono.
    public var sampleRate: Double
    /// Sent once the socket opens, before any audio.
    public var opening: [WireFrame]
    /// One chunk of audio as the vendor takes it.
    public var audio: @Sendable (Data) -> WireFrame
    /// What ends the input, so the vendor finalizes what it holds.
    public var closing: [WireFrame]
    /// Whether the vendor says so itself once everything is answered; one
    /// that does not is waited for briefly instead.
    public var answersFinish: Bool
    /// The state a parser carries between messages.
    public var parser: @Sendable () -> WireParser
}

public enum WireFrame: Equatable, Sendable {
    case text(String)
    case binary(Data)
}

/// Reads one vendor's messages into events, carrying what it must between
/// them (OpenAI sends deltas, Soniox tokens).
public final class WireParser: @unchecked Sendable {
    private let lock = NSLock()
    private var parse: (Data) -> [SpeechEvent]

    init(_ parse: @escaping (Data) -> [SpeechEvent]) {
        self.parse = parse
    }

    public func events(_ message: Data) -> [SpeechEvent] {
        lock.lock()
        defer { lock.unlock() }
        return parse(message)
    }
}

/// The credential a live session opens with: the owner's own key, or a
/// short-lived one the substrate minted for this session alone.
public enum LiveCredential: Sendable {
    case ownKey(String)
    case minted(HostedSpeech.Session)
}

extension LiveWire {
    static func json(_ object: [String: Any]) -> String {
        let data = (try? JSONSerialization.data(withJSONObject: object, options: [.sortedKeys, .withoutEscapingSlashes])) ?? Data()
        return String(decoding: data, as: UTF8.self)
    }

    static func object(_ data: Data) -> [String: Any]? {
        (try? JSONSerialization.jsonObject(with: data)) as? [String: Any]
    }

    /// The wire for `vendor` with `credential`, in `language` (a BCP 47
    /// code's language, or nil to let the vendor tell).
    public static func make(_ credential: LiveCredential, vendor: SpeechVendor, language: String?) throws -> LiveWire {
        switch vendor {
        case .openai: try openAI(credential, language: language)
        case .elevenlabs: try elevenLabs(credential, language: language)
        case .soniox: try soniox(credential, language: language)
        }
    }

    // MARK: OpenAI

    /// Realtime transcription: a session of type `transcription`, PCM at
    /// 24 kHz as base64 in `input_audio_buffer.append`, server-side
    /// turn detection; each turn's words arrive as deltas and then whole.
    static func openAI(_ credential: LiveCredential, language: String?) throws -> LiveWire {
        let token: String
        let url: URL
        var opening: [WireFrame] = []
        switch credential {
        case .ownKey(let key):
            token = key
            url = URL(string: "wss://api.openai.com/v1/realtime?intent=transcription")!
            var transcription: [String: Any] = ["model": SpeechVendor.openai.liveModel]
            if let language { transcription["language"] = language }
            opening.append(
                .text(
                    json([
                        "type": "session.update",
                        "session": [
                            "type": "transcription",
                            "audio": [
                                "input": [
                                    "format": ["type": "audio/pcm", "rate": 24000],
                                    "transcription": transcription,
                                    "turn_detection": ["type": "server_vad", "silence_duration_ms": 500],
                                ]
                            ],
                        ],
                    ])))
        case .minted(let session):
            // The session's model, language and turn detection are the
            // minted credential's: the server set them.
            token = session.token
            url = try session.socketURL()
        }
        var request = URLRequest(url: url)
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        return LiveWire(
            vendor: .openai, request: request, sampleRate: 24000, opening: opening,
            audio: { .text(json(["type": "input_audio_buffer.append", "audio": $0.base64EncodedString()])) },
            closing: [.text(json(["type": "input_audio_buffer.commit"]))],
            answersFinish: false,
            parser: { openAIParser() })
    }

    /// Deltas and completions name their turn (`item_id`) and may arrive
    /// out of order: each turn's words grow apart, and a turn completed
    /// leaves the guess.
    static func openAIParser() -> WireParser {
        var order: [String] = []
        var partial: [String: String] = [:]
        func guess() -> SpeechEvent { .guess(order.compactMap { partial[$0] }.joined().trimmingCharacters(in: .whitespaces)) }
        return WireParser { data in
            guard let message = object(data), let type = message["type"] as? String else { return [] }
            let item = message["item_id"] as? String ?? ""
            switch type {
            case "conversation.item.input_audio_transcription.delta":
                if partial[item] == nil { order.append(item) }
                partial[item, default: ""] += message["delta"] as? String ?? ""
                return [guess()]
            case "conversation.item.input_audio_transcription.completed":
                partial[item] = nil
                order.removeAll { $0 == item }
                let text = (message["transcript"] as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
                return text.isEmpty ? [guess()] : [.final(text), guess()]
            case "conversation.item.input_audio_transcription.failed":
                partial[item] = nil
                order.removeAll { $0 == item }
                return [guess()]
            case "error":
                let error = message["error"] as? [String: Any]
                // An empty buffer committed at the end is not a failure:
                // the last turn was already answered.
                if (error?["code"] as? String) == "input_audio_buffer_commit_empty" { return [] }
                return [.failed(error?["message"] as? String ?? "OpenAI ended the session.")]
            default:
                return []
            }
        }
    }

    // MARK: ElevenLabs

    /// Scribe realtime: base64 PCM at 16 kHz in `input_audio_chunk`
    /// messages, segments committed on silence; a chunk with `commit`
    /// ends the last one.
    static func elevenLabs(_ credential: LiveCredential, language: String?) throws -> LiveWire {
        var request: URLRequest
        switch credential {
        case .ownKey(let key):
            var parts = URLComponents(string: "wss://api.elevenlabs.io/v1/speech-to-text/realtime")!
            parts.queryItems = [
                URLQueryItem(name: "model_id", value: SpeechVendor.elevenlabs.liveModel),
                URLQueryItem(name: "audio_format", value: "pcm_16000"),
                URLQueryItem(name: "commit_strategy", value: "vad"),
            ]
            if let language { parts.queryItems?.append(URLQueryItem(name: "language_code", value: language)) }
            request = URLRequest(url: parts.url!)
            request.setValue(key, forHTTPHeaderField: "xi-api-key")
        case .minted(let session):
            // The minted session's address carries its single-use token.
            request = URLRequest(url: try session.socketURL())
        }
        let chunk: @Sendable (Data, Bool) -> WireFrame = { audio, commit in
            .text(json(["message_type": "input_audio_chunk", "audio_base_64": audio.base64EncodedString(), "commit": commit, "sample_rate": 16000]))
        }
        return LiveWire(
            vendor: .elevenlabs, request: request, sampleRate: 16000, opening: [],
            audio: { chunk($0, false) },
            closing: [chunk(Data(count: 3200), true)],
            answersFinish: false,
            parser: { elevenLabsParser() })
    }

    static func elevenLabsParser() -> WireParser {
        WireParser { data in
            guard let message = object(data), let type = message["message_type"] as? String else { return [] }
            switch type {
            case "partial_transcript":
                return [.guess(message["text"] as? String ?? "")]
            case "committed_transcript":
                let text = (message["text"] as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
                return text.isEmpty ? [.guess("")] : [.final(text)]
            case "session_started", "committed_transcript_with_timestamps", "warning":
                return []
            case "insufficient_audio_activity":
                return []
            default:
                // Every other type is one of its errors, each with `error`.
                if let error = message["error"] as? String { return [.failed(error)] }
                return []
            }
        }
    }

    // MARK: Soniox

    /// Soniox real-time: the key in the upgrade's `Authorization` header (a
    /// key in the configuration is retired), a JSON configuration first,
    /// then binary PCM at 16 kHz; tokens come back final or not, and an
    /// empty text frame ends the stream, answered with `finished`.
    static func soniox(_ credential: LiveCredential, language: String?) throws -> LiveWire {
        let key: String
        let url: URL
        var model = SpeechVendor.soniox.liveModel
        switch credential {
        case .ownKey(let own):
            key = own
            url = URL(string: "wss://stt-rt.soniox.com/transcribe-websocket")!
        case .minted(let session):
            key = session.token
            url = try session.socketURL()
            model = session.model
        }
        var configuration: [String: Any] = [
            "model": model, "audio_format": "pcm_s16le", "sample_rate": 16000, "num_channels": 1,
            "enable_endpoint_detection": true,
        ]
        if let language { configuration["language_hints"] = [language] }
        var request = URLRequest(url: url)
        request.setValue("Bearer \(key)", forHTTPHeaderField: "Authorization")
        return LiveWire(
            vendor: .soniox, request: request, sampleRate: 16000, opening: [.text(json(configuration))],
            audio: { .binary($0) },
            closing: [.text("")],
            answersFinish: true,
            parser: { sonioxParser() })
    }

    static func sonioxParser() -> WireParser {
        WireParser { data in
            guard let message = object(data) else { return [] }
            if let code = message["error_code"] {
                return [.failed(message["error_message"] as? String ?? "Soniox ended the session (\(code)).")]
            }
            var final = ""
            var guess = ""
            for token in message["tokens"] as? [[String: Any]] ?? [] {
                let text = token["text"] as? String ?? ""
                // The markers of an endpoint and of a finalization are not words.
                if text == "<end>" || text == "<fin>" { continue }
                if token["is_final"] as? Bool == true { final += text } else { guess += text }
            }
            var events: [SpeechEvent] = []
            let trimmed = final.trimmingCharacters(in: .whitespacesAndNewlines)
            if !trimmed.isEmpty { events.append(.final(trimmed)) }
            if !final.isEmpty || !guess.isEmpty { events.append(.guess(guess.trimmingCharacters(in: .whitespacesAndNewlines))) }
            if message["finished"] as? Bool == true { events.append(.finished) }
            return events
        }
    }
}
