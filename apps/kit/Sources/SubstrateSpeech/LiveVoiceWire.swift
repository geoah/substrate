import Foundation

#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

public enum LiveVoiceCodec: UInt8, Sendable, Codable {
    case pcm16 = 0x01
    case adpcm = 0x02

    public var wireName: String {
        switch self {
        case .pcm16: "pcm16"
        case .adpcm: "adpcm"
        }
    }
}

public enum LiveVoiceFrameError: Error, Equatable, Sendable {
    case tooShort(Int)
    case unknownCodec(UInt8)
}

public struct LiveVoiceBinaryFrame: Equatable, Sendable {
    public static let headerLength = 5

    public let codec: LiveVoiceCodec
    public let epoch: UInt32
    public let payload: Data

    public init(codec: LiveVoiceCodec, epoch: UInt32, payload: Data) {
        self.codec = codec
        self.epoch = epoch
        self.payload = payload
    }

    public func encode() -> Data {
        var out = Data(capacity: Self.headerLength + payload.count)
        out.append(codec.rawValue)
        var beEpoch = epoch.bigEndian
        withUnsafeBytes(of: &beEpoch) { out.append(contentsOf: $0) }
        out.append(payload)
        return out
    }

    public static func decode(_ data: Data) throws -> LiveVoiceBinaryFrame {
        guard data.count >= Self.headerLength else {
            throw LiveVoiceFrameError.tooShort(data.count)
        }
        let codecByte = data[data.startIndex]
        guard let codec = LiveVoiceCodec(rawValue: codecByte) else {
            throw LiveVoiceFrameError.unknownCodec(codecByte)
        }
        var rawEpoch: UInt32 = 0
        let epochRange = data.index(data.startIndex, offsetBy: 1) ..< data.index(data.startIndex, offsetBy: 5)
        _ = withUnsafeMutableBytes(of: &rawEpoch) { ptr in
            data.copyBytes(to: ptr, from: epochRange)
        }
        let epoch = UInt32(bigEndian: rawEpoch)
        let payload = data.subdata(in: data.index(data.startIndex, offsetBy: 5) ..< data.endIndex)
        return LiveVoiceBinaryFrame(codec: codec, epoch: epoch, payload: payload)
    }
}

public struct LiveVoiceAgentCapability: Codable, Equatable, Sendable, Identifiable {
    public var id: String { agent }
    public let agent: String
    public let name: String
    public let provider: String
    public let wire: String?
    public let model: String
    public let voice: String
    public let mode: String
    public let source: String
    public let ready: Bool
    public let problem: String?
    public let idleTimeoutSeconds: Int
    public let maxSessionSeconds: Int
    public let proactive: Bool
    public let storeAudio: Bool
}

public struct LiveVoiceCapabilitiesResponse: Codable, Equatable, Sendable {
    public let agents: [LiveVoiceAgentCapability]
}

public struct LiveVoiceTicket: Codable, Equatable, Sendable {
    public let ticket: String
    public let expiresAt: String
}

public struct LiveVoicePendingApproval: Equatable, Sendable, Identifiable {
    public let id: String
    public let kind: String
    public let version: Int
    public let threadId: String
    public let tool: String?
    public let summary: String

    public init(id: String, kind: String, version: Int, threadId: String, tool: String? = nil, summary: String) {
        self.id = id
        self.kind = kind
        self.version = version
        self.threadId = threadId
        self.tool = tool
        self.summary = summary
    }
}

public struct LiveVoiceTranscriptEntry: Equatable, Sendable, Identifiable {
    public enum Role: String, Equatable, Sendable {
        case user
        case assistant
        case system
    }

    public let id: String
    public let role: Role
    public var text: String
    public var isFinal: Bool
    public var interrupted: Bool
    public var spokenMs: Int?

    public init(id: String, role: Role, text: String, isFinal: Bool, interrupted: Bool = false, spokenMs: Int? = nil) {
        self.id = id
        self.role = role
        self.text = text
        self.isFinal = isFinal
        self.interrupted = interrupted
        self.spokenMs = spokenMs
    }
}

public enum LiveVoiceServerEvent: Equatable, Sendable {
    case sessionReady(
        sessionId: String, threadId: String, agent: String, voice: String, codec: String, resumed: Bool,
        proactive: Bool = false, proactiveSpeech: Bool = false,
        provider: String? = nil, wire: String? = nil, model: String? = nil)
    case preferences(proactiveSpeech: Bool)
    case sessionEnded
    case transcriptUser(text: String, isFinal: Bool, messageId: String?)
    case transcriptAssistant(text: String, isFinal: Bool, interrupted: Bool, spokenMs: Int?, messageId: String?)
    case turnInterrupted(epoch: UInt32, playedMs: Int)
    case turnComplete(epoch: UInt32)
    case mossWorking(summary: String, callId: String = "")
    case mossProgress(tool: String, state: String, callId: String = "", toolCallId: String = "", callable: String? = nil)
    case mossDone(status: String, callId: String = "")
    case toolCanceled([String])
    case approvalPending(LiveVoicePendingApproval)
    case approvalResolved(kind: String, id: String, via: String, to: String)
    case proactiveNote(summary: String)
    case error(message: String, code: String?, fatal: Bool)
    case ignored

    public static func parse(_ data: Data, minimumEpoch: UInt32 = 0) -> LiveVoiceServerEvent {
        guard let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
            let type = obj["type"] as? String
        else {
            return .ignored
        }
        if let epoch = (obj["epoch"] as? NSNumber)?.uint32Value, epoch < minimumEpoch {
            return .ignored
        }
        let callId = obj["callId"] as? String ?? ""
        switch type {
        case "session.ready":
            let nonEmpty: (String) -> String? = { key in
                guard let value = obj[key] as? String, !value.isEmpty else { return nil }
                return value
            }
            return .sessionReady(
                sessionId: obj["sessionId"] as? String ?? "",
                threadId: obj["threadId"] as? String ?? "",
                agent: obj["agent"] as? String ?? "",
                voice: obj["voice"] as? String ?? "",
                codec: obj["codec"] as? String ?? "pcm16",
                resumed: obj["resumed"] as? Bool ?? false,
                proactive: obj["proactive"] as? Bool ?? false,
                proactiveSpeech: obj["proactiveSpeech"] as? Bool ?? false,
                provider: nonEmpty("provider"),
                wire: nonEmpty("wire"),
                model: nonEmpty("model")
            )
        case "session.preferences":
            return .preferences(proactiveSpeech: obj["proactiveSpeech"] as? Bool ?? false)
        case "session.ended":
            return .sessionEnded
        case "transcript.user":
            return .transcriptUser(
                text: obj["text"] as? String ?? "",
                isFinal: obj["final"] as? Bool ?? false,
                messageId: obj["messageId"] as? String
            )
        case "transcript.assistant":
            return .transcriptAssistant(
                text: obj["text"] as? String ?? "",
                isFinal: obj["final"] as? Bool ?? false,
                interrupted: obj["interrupted"] as? Bool ?? false,
                spokenMs: obj["spokenMs"] as? Int,
                messageId: obj["messageId"] as? String
            )
        case "turn.interrupted":
            let ep = (obj["epoch"] as? NSNumber)?.uint32Value ?? 1
            let played = (obj["playedMs"] as? NSNumber)?.intValue ?? 0
            return .turnInterrupted(epoch: ep, playedMs: played)
        case "turn.complete":
            let ep = (obj["epoch"] as? NSNumber)?.uint32Value ?? 1
            return .turnComplete(epoch: ep)
        case "moss.working":
            return .mossWorking(summary: obj["summary"] as? String ?? "Working", callId: callId)
        case "moss.progress":
            return .mossProgress(
                tool: obj["tool"] as? String ?? "",
                state: obj["state"] as? String ?? "",
                callId: callId, toolCallId: obj["toolCallId"] as? String ?? "", callable: obj["callable"] as? String
            )
        case "moss.done":
            return .mossDone(status: obj["status"] as? String ?? "ok", callId: callId)
        case "tool.cancel":
            return .toolCanceled(obj["callIds"] as? [String] ?? [])
        case "approval.pending", "interaction.pending":
            return .approvalPending(
                LiveVoicePendingApproval(
                    id: obj["id"] as? String ?? "",
                    kind: obj["kind"] as? String ?? "",
                    version: (obj["version"] as? NSNumber)?.intValue ?? 1,
                    threadId: obj["threadId"] as? String ?? "",
                    tool: obj["tool"] as? String,
                    summary: obj["summary"] as? String ?? "Needs your confirmation"
                ))
        case "approval.resolved":
            return .approvalResolved(
                kind: obj["kind"] as? String ?? "",
                id: obj["id"] as? String ?? "",
                via: obj["via"] as? String ?? "voice",
                to: obj["to"] as? String ?? ""
            )
        case "proactive.prompt", "job.completed":
            let summary = obj["summary"] as? String ?? obj["status"] as? String ?? ""
            return summary.isEmpty ? .ignored : .proactiveNote(summary: summary)
        case "error":
            return .error(
                message: obj["message"] as? String ?? obj["reason"] as? String ?? "Voice session error",
                code: obj["code"] as? String,
                fatal: obj["fatal"] as? Bool ?? false
            )
        default:
            return .ignored
        }
    }
}

public func liveVoiceAgentPath(_ agentIdentity: String) -> String {
    var allowed = CharacterSet.urlPathAllowed
    allowed.remove(charactersIn: "/")
    let escaped = agentIdentity.addingPercentEncoding(withAllowedCharacters: allowed) ?? agentIdentity
    return "api/v1/substrate.reamde.dev/core/agent/\(escaped)/voice"
}

public func liveVoiceWebSocketURL(server: URL, agentIdentity: String, ticket: String) -> URL? {
    guard var components = URLComponents(url: server, resolvingAgainstBaseURL: false) else {
        return nil
    }
    components.scheme = components.scheme?.lowercased() == "https" ? "wss" : "ws"
    let basePath = components.percentEncodedPath.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
    let voicePath = liveVoiceAgentPath(agentIdentity)
    components.percentEncodedPath = basePath.isEmpty ? "/\(voicePath)" : "/\(basePath)/\(voicePath)"
    components.queryItems = [URLQueryItem(name: "ticket", value: ticket)]
    return components.url
}
