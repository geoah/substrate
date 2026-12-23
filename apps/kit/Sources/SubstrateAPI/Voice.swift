import Foundation
import SubstrateCore

#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// What `GET /api/v1/voice` says of one agent's live voice: what a session
/// with it runs on now, the owner's override folded over its declaration.
public struct LiveVoiceAgentCapability: Codable, Equatable, Sendable, Identifiable {
    public var id: String { agent }
    public var agent: String
    public var name: String
    /// The `llm/provider` row's id.
    public var provider: String
    public var wire: String?
    public var model: String
    public var voice: String
    public var mode: String
    public var source: String
    public var ready: Bool
    public var problem: String?
    public var idleTimeoutSeconds: Int
    public var maxSessionSeconds: Int
    public var proactive: Bool
    public var storeAudio: Bool

    public init(
        agent: String, name: String, provider: String, wire: String? = nil, model: String, voice: String, mode: String = "dualbrain",
        source: String = "declared", ready: Bool = true, problem: String? = nil, idleTimeoutSeconds: Int = 0, maxSessionSeconds: Int = 0,
        proactive: Bool = false, storeAudio: Bool = false
    ) {
        self.agent = agent
        self.name = name
        self.provider = provider
        self.wire = wire
        self.model = model
        self.voice = voice
        self.mode = mode
        self.source = source
        self.ready = ready
        self.problem = problem
        self.idleTimeoutSeconds = idleTimeoutSeconds
        self.maxSessionSeconds = maxSessionSeconds
        self.proactive = proactive
        self.storeAudio = storeAudio
    }

    enum CodingKeys: String, CodingKey {
        case agent, name, provider, wire, model, voice, mode, source, ready, problem, idleTimeoutSeconds, maxSessionSeconds, proactive
        case storeAudio
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        agent = try c.decode(String.self, forKey: .agent)
        name = c.value(.name, or: agent)
        provider = c.value(.provider, or: "")
        wire = c.value(.wire, or: nil)
        model = c.value(.model, or: "")
        voice = c.value(.voice, or: "")
        mode = c.value(.mode, or: "")
        source = c.value(.source, or: "")
        ready = c.value(.ready, or: false)
        problem = c.value(.problem, or: nil)
        idleTimeoutSeconds = c.value(.idleTimeoutSeconds, or: 0)
        maxSessionSeconds = c.value(.maxSessionSeconds, or: 0)
        proactive = c.value(.proactive, or: false)
        storeAudio = c.value(.storeAudio, or: false)
    }
}

/// One `llm/provider` row a live voice session may run on, as
/// `GET /api/v1/voice` lists it: its wire, the models and voices it offers,
/// and whether it can run one now.
public struct VoiceProviderCapability: Codable, Equatable, Sendable, Identifiable {
    /// The provider row's id.
    public var id: String
    public var label: String
    public var wire: String
    public var defaultModel: String?
    public var defaultVoice: String?
    public var models: [String]
    public var voices: [String]
    public var source: String
    public var ready: Bool
    public var problem: String?

    public init(
        id: String, label: String, wire: String, defaultModel: String? = nil, defaultVoice: String? = nil, models: [String] = [],
        voices: [String] = [], source: String = "builtin", ready: Bool = true, problem: String? = nil
    ) {
        self.id = id
        self.label = label
        self.wire = wire
        self.defaultModel = defaultModel
        self.defaultVoice = defaultVoice
        self.models = models
        self.voices = voices
        self.source = source
        self.ready = ready
        self.problem = problem
    }

    enum CodingKeys: String, CodingKey {
        case id, label, wire, defaultModel, defaultVoice, models, voices, source, ready, problem
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        label = c.value(.label, or: id)
        wire = c.value(.wire, or: "")
        defaultModel = c.value(.defaultModel, or: nil)
        defaultVoice = c.value(.defaultVoice, or: nil)
        models = c.value(.models, or: [])
        voices = c.value(.voices, or: [])
        source = c.value(.source, or: "")
        ready = c.value(.ready, or: false)
        problem = c.value(.problem, or: nil)
    }
}

/// `GET /api/v1/voice`: the agents a live voice session may talk to, and
/// the providers it may run on. A server older than the providers list
/// answers the agents alone.
public struct LiveVoiceCapabilitiesResponse: Codable, Equatable, Sendable {
    public var agents: [LiveVoiceAgentCapability]
    public var providers: [VoiceProviderCapability]?

    public init(agents: [LiveVoiceAgentCapability], providers: [VoiceProviderCapability]? = nil) {
        self.agents = agents
        self.providers = providers
    }
}

public extension SubstrateClient {
    /// What live voice runs on for each agent, and what it may run on.
    func voiceCapabilities() async throws -> LiveVoiceCapabilitiesResponse {
        try await send("GET", "api/v1/voice").decode(LiveVoiceCapabilitiesResponse.self)
    }
}
