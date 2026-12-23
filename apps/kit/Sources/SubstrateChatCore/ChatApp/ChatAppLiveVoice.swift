import Foundation
import SubstrateAPI
import SubstrateCore

/// Settings → Voice's live voice choice: the model and the voice the
/// default assistant speaks with in a live session. Read when Settings
/// shows it, and written to the owner's `llm/agentoverride` for that agent,
/// the record the console's live voice editor writes, so it holds on every
/// device. A patch names only the live voice fields and the version shown,
/// so the override's other settings stay and a write over one that moved
/// is refused and read again.
extension ChatApp {
    func liveVoice(_ state: inout State, _ step: ChatAppStep.LiveVoiceStep) {
        switch step {
        case .asked:
            guard state.session != nil, state.voiceListed else { return }
            // A read out already may have left before the last write: the
            // next one follows it.
            guard !state.liveVoice.reading else {
                state.liveVoice.again = true
                return
            }
            state.liveVoice.reading = true
            state.asks.append(.readLiveVoice)
        case let .read(capabilities, overrides):
            state.liveVoice.capabilities = capabilities
            state.liveVoice.overrides = overrides.filter { $0.deletedAt == nil }
            state.liveVoice.read = true
            state.liveVoice.problem = nil
            readSettled(&state)
        case let .readFailed(failure):
            if failure.report == nil { state.liveVoice.problem = failure }
            readSettled(&state)
        case let .modelChosen(option):
            guard let slash = option.firstIndex(of: "/") else { return }
            let provider = String(option[..<slash])
            let model = String(option[option.index(after: slash)...])
            guard !provider.isEmpty, !model.isEmpty, let agent = state.defaultAgent?.id, let shown = state.liveVoiceShown(agent),
                shown.provider != provider || shown.model != model
            else { return }
            var properties = Self.liveVoiceProperties(provider: provider, model: model)
            // Another provider's voices are not this one's.
            if provider != shown.provider { properties["voice"] = .null }
            writeLiveVoice(&state, agent: agent, properties)
        case let .voiceChosen(voice):
            guard let agent = state.defaultAgent?.id, let shown = state.liveVoiceShown(agent), shown.voice != voice else { return }
            var properties = Self.liveVoiceProperties(provider: shown.provider, model: shown.model)
            properties["voice"] = voice.isEmpty ? .null : .string(voice)
            writeLiveVoice(&state, agent: agent, properties)
        case let .written(record):
            state.liveVoice.pending = nil
            state.liveVoice.put(record)
            // What a session runs on now is the server's to say.
            liveVoice(&state, .asked)
        case let .writeFailed(failure):
            state.liveVoice.pending = nil
            guard failure.report == nil else { return }
            state.liveVoice.failed = failure
            if failure.status == 409 || failure.status == 404 { liveVoice(&state, .asked) }
        }
    }

    /// The live voice fields a choice writes: the provider and the model
    /// together, so the override names the whole choice shown.
    static func liveVoiceProperties(provider: String, model: String) -> [String: JSONValue] {
        ["voiceProvider": .object(["ref": .string("\(Kinds.provider)/\(provider)")]), "voiceModel": .string(model)]
    }

    private func writeLiveVoice(_ state: inout State, agent: String, _ properties: [String: JSONValue]) {
        guard state.liveVoice.pending == nil else { return }
        state.liveVoice.pending = properties
        state.liveVoice.failed = nil
        state.asks.append(.writeLiveVoice(agent: agent, properties: properties, over: state.liveVoice.override(of: agent)))
    }

    private func readSettled(_ state: inout State) {
        state.liveVoice.reading = false
        if state.liveVoice.again {
            state.liveVoice.again = false
            liveVoice(&state, .asked)
        }
    }
}

/// What Settings shows as the live voice an agent speaks with: the
/// override's fields, with a write out shown at once, over what the server
/// last said it runs on.
struct LiveVoiceShown: Equatable {
    var capability: LiveVoiceAgentCapability
    /// The provider row's id.
    var provider: String
    var model: String
    /// Empty for the provider's default.
    var voice: String
}

extension ChatAppState {
    func liveVoiceShown(_ agent: String) -> LiveVoiceShown? {
        guard let capability = liveVoice.capabilities?.agents.first(where: { $0.agent == agent }) else { return nil }
        var properties = liveVoice.override(of: agent)?.properties ?? [:]
        if let pending = liveVoice.pending { properties.merge(pending) { _, new in new } }
        let prefix = "\(Kinds.provider)/"
        let held = properties["voiceProvider"]?.referencePath.map { $0.hasPrefix(prefix) ? String($0.dropFirst(prefix.count)) : $0 }
        let provider = held ?? capability.provider
        let offered = liveVoice.capabilities?.providers?.first { $0.id == provider }
        let model =
            properties["voiceModel"]?.string ?? (provider == capability.provider ? capability.model : offered?.defaultModel ?? "")
        let voice: String
        if let written = properties["voice"] {
            voice = written.string ?? ""
        } else if provider == capability.provider, capability.voice != offered?.defaultVoice {
            // Not the override's: the agent's own, which is no default.
            voice = capability.voice
        } else {
            voice = ""
        }
        return LiveVoiceShown(capability: capability, provider: provider, model: model, voice: voice)
    }
}
