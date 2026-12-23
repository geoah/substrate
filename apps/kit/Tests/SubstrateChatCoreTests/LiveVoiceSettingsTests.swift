import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateLocal
import SubstrateScreens
import Testing

@testable import SubstrateChatCore

private let moss = "substrate.reamde.dev/assistant/moss"

private let app = ChatApp(storage: ChatStorage(base: nil), preferences: MemoryPreferenceStore(), platform: .macos, verifiesParts: true)

private let openAILive = VoiceProviderCapability(
    id: "openai", label: "OpenAI", wire: "openailive", defaultModel: "gpt-live-1.2", defaultVoice: "marin",
    models: ["gpt-live-1.2", "gpt-live-1.1"], voices: ["alloy", "cedar", "marin"])
private let gemini = VoiceProviderCapability(
    id: "gemini", label: "Gemini", wire: "geminilive", defaultModel: "gemini-live-2.5", defaultVoice: "Aoede", models: ["gemini-live-2.5"])
private let soniox = VoiceProviderCapability(
    id: "soniox", label: "Soniox", wire: "sonioxomnio", defaultModel: "omnio-1", models: ["omnio-1"], ready: false, problem: "no API key")

private func capability(provider: String = "gemini", model: String = "gemini-live-2.5", voice: String = "Aoede") -> LiveVoiceAgentCapability {
    LiveVoiceAgentCapability(agent: moss, name: "Moss", provider: provider, model: model, voice: voice)
}

/// An override that holds the owner's other settings for the agent, which
/// a live voice choice must leave as they are.
private func override(_ properties: [String: JSONValue] = [:], version: Int = 4) -> Record {
    var all: [String: JSONValue] = [
        "agent": ["ref": .string("\(Kinds.agent)/\(moss)")], "model": ["ref": .string("\(Kinds.model)/claude")], "spendCentsPerDay": 300,
    ]
    all.merge(properties) { _, new in new }
    return Record(
        id: "o1", kind: Kinds.agentOverride, properties: all, version: version, createdAt: "2026-12-01T09:00:00Z",
        updatedAt: "2026-12-01T09:00:00Z")
}

private func held(
    _ capability: LiveVoiceAgentCapability? = capability(), providers: [VoiceProviderCapability]? = [openAILive, gemini, soniox],
    overrides: [Record] = [], read: Bool = true
) -> ChatAppState {
    var state = signedInState()
    state.voiceRevision = 1
    state.agents = [Record(id: moss, kind: Kinds.agent, properties: ["description": "Your assistant."])]
    state.preferences.defaultAgent = moss
    state.liveVoice.capabilities = LiveVoiceCapabilitiesResponse(agents: capability.map { [$0] } ?? [], providers: providers)
    state.liveVoice.overrides = overrides
    state.liveVoice.read = read
    return state
}

private func step(_ step: ChatAppStep.LiveVoiceStep, _ state: ChatAppState) throws -> ChatAppState {
    try app.apply(.init(.liveVoice(step)), to: state)
}

@Suite("Settings → Live Voice", .timeLimit(.minutes(10)))
struct LiveVoiceSettings {
    @Test func theCapabilitiesDecodeTheProvidersAndTheirVoices() throws {
        let body = #"""
            {"agents":[{"agent":"substrate.reamde.dev/assistant/moss","name":"Moss","provider":"openai","wire":"openailive",
            "model":"gpt-live-1.2","voice":"marin","mode":"dualbrain","source":"override","ready":true,"idleTimeoutSeconds":120,
            "maxSessionSeconds":1800,"proactive":false,"storeAudio":false}],
            "providers":[{"id":"openai","label":"OpenAI","wire":"openailive","defaultModel":"gpt-live-1.2","defaultVoice":"marin",
            "models":["gpt-live-1.2","gpt-live-1.1"],"voices":["alloy","marin"],"source":"builtin","ready":true},
            {"id":"soniox","label":"Soniox","wire":"sonioxomnio","source":"builtin","ready":false,"problem":"no API key"}]}
            """#
        let read = try JSONDecoder().decode(LiveVoiceCapabilitiesResponse.self, from: Data(body.utf8))
        #expect(read.agents.map(\.wire) == ["openailive"])
        #expect(read.agents.first?.idleTimeoutSeconds == 120)
        let providers = try #require(read.providers)
        #expect(providers.map(\.id) == ["openai", "soniox"])
        #expect(providers[0].models == ["gpt-live-1.2", "gpt-live-1.1"] && providers[0].voices == ["alloy", "marin"])
        #expect(providers[0].defaultVoice == "marin")
        // A provider that lists nothing reads as one that offers nothing.
        #expect(providers[1].models.isEmpty && providers[1].voices.isEmpty && providers[1].problem == "no API key")
        // A server older than the providers list answers the agents alone.
        let older = try JSONDecoder().decode(
            LiveVoiceCapabilitiesResponse.self,
            from: Data(#"{"agents":[{"agent":"a","name":"A","provider":"gemini","model":"m","voice":"v","ready":true}]}"#.utf8))
        #expect(older.providers == nil)
        #expect(older.agents.first?.mode == "" && older.agents.first?.ready == true)
    }

    @Test func theModelsAreTheReadyProvidersEachLabelledWithItsProvider() throws {
        let section = try #require(app.settings(held()).liveVoice)
        #expect(section.agent == LabeledValue("Assistant", "Moss"))
        #expect(section.modelLabel == "Live Model" && section.voiceLabel == "Live Voice")
        #expect(section.models.map(\.id) == ["openai", "gemini"])
        #expect(section.models[0].options.map(\.label) == ["OpenAI · gpt-live-1.2", "OpenAI · gpt-live-1.1"])
        #expect(section.models[0].options.map(\.id) == ["openai/gpt-live-1.2", "openai/gpt-live-1.1"])
        #expect(section.modelChoice == "gemini/gemini-live-2.5")
        // Gemini lists no voices: the default alone, which is the agent's.
        #expect(section.voices == [SettingsOption(id: "", label: "Default (Aoede)")])
        #expect(section.voiceChoice == "")
        #expect(section.enabled && section.status == nil && section.problem == nil)
        #expect(section.footer.contains("every device"))
    }

    @Test func whatTheAgentRunsOnIsKeptWhereNoReadyProviderListsIt() throws {
        let state = held(capability(provider: "soniox", model: "omnio-0", voice: "nova"), overrides: [])
        let section = try #require(app.settings(state).liveVoice)
        #expect(section.models.map(\.id) == ["openai", "gemini", "soniox"])
        #expect(section.models[2].options == [SettingsOption(id: "soniox/omnio-0", label: "Soniox · omnio-0")])
        #expect(section.modelChoice == "soniox/omnio-0")
        #expect(section.voices == [SettingsOption(id: "", label: "Default"), SettingsOption(id: "nova", label: "nova")])
        #expect(section.voiceChoice == "nova")
        // A ready provider's model it does not list joins that provider's group.
        let unlisted = try #require(app.settings(held(capability(provider: "openai", model: "gpt-live-0.9", voice: "marin"))).liveVoice)
        #expect(unlisted.models[0].options.map(\.id) == ["openai/gpt-live-1.2", "openai/gpt-live-1.1", "openai/gpt-live-0.9"])
        #expect(unlisted.voiceChoice == "")
    }

    @Test func theVoicesAreTheProvidersAfterItsDefault() throws {
        let state = held(capability(provider: "openai", model: "gpt-live-1.2", voice: "cedar"), overrides: [override(["voice": "cedar"])])
        let section = try #require(app.settings(state).liveVoice)
        #expect(section.voices.map(\.label) == ["Default (marin)", "alloy", "cedar", "marin"])
        #expect(section.voiceChoice == "cedar")
        // One the provider no longer lists is kept, so the picker says it.
        let gone = held(capability(provider: "openai", model: "gpt-live-1.2", voice: "verse"), overrides: [override(["voice": "verse"])])
        #expect(try #require(app.settings(gone).liveVoice).voices.map(\.id) == ["", "alloy", "cedar", "marin", "verse"])
    }

    @Test func itIsHiddenWhereThereIsNothingToChoose() throws {
        // The default agent is not one a live session talks to.
        #expect(app.settings(held(nil)).liveVoice == nil)
        // The server has no live voice.
        var unlisted = held()
        unlisted.voiceRevision = nil
        #expect(app.settings(unlisted).liveVoice == nil)
        // No assistant to speak for.
        var none = held()
        none.agents = []
        #expect(app.settings(none).liveVoice == nil)
    }

    @Test func untilItIsReadThePickersWaitAndAFailedReadOffersTryAgain() throws {
        let loading = try #require(app.settings(held(read: false)).liveVoice)
        #expect(!loading.enabled)
        #expect(loading.status == "Loading the live voice settings…")
        #expect(loading.models.flatMap(\.options).map(\.id) == [loading.modelChoice])
        #expect(loading.voices.map(\.id) == [loading.voiceChoice])
        var state = held(read: false)
        state.liveVoice.capabilities = nil
        let failed = try step(.readFailed(Failure(.liveVoice, .timeout, said: "voice read timed out")), state)
        let section = try #require(app.settings(failed).liveVoice)
        #expect(!section.enabled && section.status == nil)
        let problem = try #require(section.problem)
        #expect(problem.sentence == "Couldn't load the live voice settings.")
        #expect(problem.button == FailureButton(title: "Try Again", action: .readLiveVoice))
        #expect(section.voices == [SettingsOption(id: "", label: "Not available")])
        let again = try step(.asked, failed)
        #expect(again.asks == [.readLiveVoice])
        #expect(app.settings(again).liveVoice?.problem?.button?.busy == true)
    }

    @Test func anotherProvidersModelResetsTheVoiceAndPatchesOnlyTheLiveVoiceFields() throws {
        let next = try step(.modelChosen("openai/gpt-live-1.1"), held(overrides: [override(["voice": "Puck"])]))
        let properties: [String: JSONValue] = [
            "voiceProvider": ["ref": .string("\(Kinds.provider)/openai")], "voiceModel": "gpt-live-1.1", "voice": .null,
        ]
        #expect(next.asks == [.writeLiveVoice(agent: moss, properties: properties, over: override(["voice": "Puck"]))])
        // Shown at once, the pickers waiting for the write.
        let saving = try #require(app.settings(next).liveVoice)
        #expect(saving.modelChoice == "openai/gpt-live-1.1" && saving.voiceChoice == "")
        #expect(saving.voices.first?.label == "Default (marin)")
        #expect(!saving.enabled && saving.status == "Saving…")
        // One write at a time.
        #expect(try step(.voiceChosen("alloy"), next).asks.isEmpty)
        // Landed: the record as the server keeps it, the owner's other
        // settings in it, and what a session runs on read again.
        var written = override(["voiceProvider": ["ref": .string("\(Kinds.provider)/openai")], "voiceModel": "gpt-live-1.1"], version: 5)
        written.properties["voice"] = nil
        let landed = try step(.written(written), next)
        #expect(landed.liveVoice.overrides == [written])
        #expect(landed.liveVoice.override(of: moss)?["spendCentsPerDay"] == 300)
        #expect(landed.asks == [.readLiveVoice])
    }

    @Test func aModelOfTheSameProviderKeepsTheVoice() throws {
        let state = held(capability(provider: "openai", model: "gpt-live-1.2", voice: "cedar"), overrides: [override(["voice": "cedar"])])
        let next = try step(.modelChosen("openai/gpt-live-1.1"), state)
        guard case let .writeLiveVoice(_, properties, _)? = next.asks.first else {
            Issue.record("no write")
            return
        }
        #expect(properties["voice"] == nil)
        #expect(properties["voiceModel"] == "gpt-live-1.1")
        // The model shown already is no change.
        #expect(try step(.modelChosen("openai/gpt-live-1.2"), state).asks.isEmpty)
    }

    @Test func aVoiceIsWrittenWithTheChoiceShownAndDefaultClearsIt() throws {
        let state = held(capability(provider: "openai", model: "gpt-live-1.2", voice: "marin"))
        let next = try step(.voiceChosen("alloy"), state)
        // No override yet: one is created for the agent.
        #expect(
            next.asks == [
                .writeLiveVoice(
                    agent: moss,
                    properties: [
                        "voiceProvider": ["ref": .string("\(Kinds.provider)/openai")], "voiceModel": "gpt-live-1.2", "voice": "alloy",
                    ], over: nil)
            ])
        let chosen = held(capability(provider: "openai", model: "gpt-live-1.2", voice: "alloy"), overrides: [override(["voice": "alloy"])])
        let cleared = try step(.voiceChosen(""), chosen)
        guard case let .writeLiveVoice(_, properties, over)? = cleared.asks.first else {
            Issue.record("no write")
            return
        }
        #expect(properties["voice"] == .null && over?.id == "o1")
    }

    @Test func aWriteThatDidNotGoThroughGoesBackAndSaysWhy() throws {
        let state = held(overrides: [override()])
        let next = try step(.modelChosen("openai/gpt-live-1.2"), state)
        let moved = try step(.writeFailed(Failure(.liveVoiceChange, .http(status: 409, code: "conflict", reason: nil))), next)
        let section = try #require(app.settings(moved).liveVoice)
        #expect(section.modelChoice == "gemini/gemini-live-2.5" && section.enabled)
        #expect(section.saveProblem?.hasPrefix("The live voice settings changed on another device") == true)
        #expect(moved.asks == [.readLiveVoice])
        let offline = try step(.writeFailed(Failure(.liveVoiceChange, .offline)), next)
        #expect(app.settings(offline).liveVoice?.saveProblem == "Your live voice choice wasn't saved. You're offline.")
        #expect(offline.asks.isEmpty)
    }

    @Test func itIsReadWhenSettingsOpensAndTheChoiceMergesIntoTheOverride() async throws {
        let agents =
            #"{"head":10,"generation":"g","records":[{"id":"\#(moss)","kind":"substrate.reamde.dev/core/agent","version":1,"createdAt":"2026-10-30T10:00:00Z","updatedAt":"2026-10-30T10:00:00Z","properties":{"description":"Your assistant."}}]}"#
        let voice =
            #"{"agents":[{"agent":"\#(moss)","name":"Moss","provider":"gemini","wire":"geminilive","model":"gemini-live-2.5","voice":"Aoede","mode":"dualbrain","source":"declared","ready":true,"idleTimeoutSeconds":120,"maxSessionSeconds":1800,"proactive":false,"storeAudio":false}],"providers":[{"id":"openai","label":"OpenAI","wire":"openailive","defaultModel":"gpt-live-1.2","defaultVoice":"marin","models":["gpt-live-1.2","gpt-live-1.1"],"voices":["alloy","marin"],"source":"builtin","ready":true},{"id":"gemini","label":"Gemini","wire":"geminilive","defaultModel":"gemini-live-2.5","defaultVoice":"Aoede","models":["gemini-live-2.5"],"source":"builtin","ready":true}]}"#
        let overrides =
            #"{"head":10,"generation":"g","records":[{"id":"o1","kind":"substrate.reamde.dev/llm/agentoverride","version":4,"createdAt":"2026-12-01T09:00:00Z","updatedAt":"2026-12-01T09:00:00Z","properties":{"agent":{"ref":"substrate.reamde.dev/core/agent/\#(moss)"},"spendCentsPerDay":300,"autonomy":"read"}}]}"#
        let patched =
            #"{"id":"o1","kind":"substrate.reamde.dev/llm/agentoverride","version":5,"createdAt":"2026-12-01T09:00:00Z","updatedAt":"2026-12-23T09:00:00Z","properties":{"agent":{"ref":"substrate.reamde.dev/core/agent/\#(moss)"},"spendCentsPerDay":300,"autonomy":"read","voiceProvider":{"ref":"substrate.reamde.dev/llm/provider/openai"},"voiceModel":"gpt-live-1.1"}}"#
        let rig = ChatRig(
            [
                .init(
                    method: "GET", path: "/.well-known/substrate/server.json",
                    answer: .json(
                        200,
                        #"{"server":{"version":"dev"},"features":[{"name":"agents","stability":"experimental","revision":3},{"name":"voice","stability":"experimental","revision":1}]}"#
                    )),
                .init(method: "GET", path: "/api/v1/records", query: "core/agent", answer: .json(200, agents)),
                .init(method: "GET", path: "/api/v1/voice", answer: .json(200, voice)),
                .init(method: "GET", path: "/api/v1/records", query: "llm/agentoverride", answer: .json(200, overrides)),
                .init(method: "PATCH", path: "/llm/agentoverride/o1", answer: .json(200, patched)),
            ] + baseRoutes())
        try await rig.signIn()
        try await rig.harness.until { harness in
            let state = await harness.state
            return state.voiceListed && state.defaultAgent?.id == moss
        }
        await rig.harness.send(.readSettings)
        try await rig.harness.until { await $0.presentation.settings.liveVoice?.enabled == true }
        let section = try #require(await rig.harness.presentation.settings.liveVoice)
        #expect(section.modelChoice == "gemini/gemini-live-2.5")
        #expect(section.models.flatMap(\.options).map(\.label) == ["OpenAI · gpt-live-1.2", "OpenAI · gpt-live-1.1", "Gemini · gemini-live-2.5"])
        // Read again after the write, the list holds the record as written.
        rig.server.route("GET", "/api/v1/records", query: "llm/agentoverride", .json(200, #"{"head":11,"generation":"g","records":[\#(patched)]}"#))
        await rig.harness.send(.settings(.choose(row: .app("liveVoiceModel"), option: "openai/gpt-live-1.1")))
        try await rig.harness.until { harness in
            let state = await harness.state.liveVoice
            return state.pending == nil && state.override(of: moss)?.version == 5 && !state.reading
        }
        // Only the live voice fields, over the version shown: the server
        // merges them into the record, which keeps the owner's others.
        let body = try #require(rig.server.body("PATCH", "/llm/agentoverride/o1"))
        #expect(
            JSONValue.parse(body) == [
                "properties": [
                    "voiceProvider": ["ref": "substrate.reamde.dev/llm/provider/openai"], "voiceModel": "gpt-live-1.1", "voice": .null,
                ],
                "ifVersion": 4,
            ])
        #expect(await rig.harness.state.liveVoice.override(of: moss)?["autonomy"] == "read")
        #expect(rig.server.count("/api/v1/voice") == 2)
    }

    @Test func anAgentWithoutAnOverrideHasOneCreatedForIt() async throws {
        let agents =
            #"{"head":10,"generation":"g","records":[{"id":"\#(moss)","kind":"substrate.reamde.dev/core/agent","version":1,"createdAt":"2026-10-30T10:00:00Z","updatedAt":"2026-10-30T10:00:00Z","properties":{}}]}"#
        let voice =
            #"{"agents":[{"agent":"\#(moss)","name":"Moss","provider":"openai","model":"gpt-live-1.2","voice":"marin","ready":true}],"providers":[{"id":"openai","label":"OpenAI","wire":"openailive","defaultModel":"gpt-live-1.2","defaultVoice":"marin","models":["gpt-live-1.2"],"voices":["alloy","marin"],"ready":true}]}"#
        let created =
            #"{"id":"o9","kind":"substrate.reamde.dev/llm/agentoverride","version":1,"createdAt":"2026-12-23T09:00:00Z","updatedAt":"2026-12-23T09:00:00Z","properties":{"agent":{"ref":"substrate.reamde.dev/core/agent/\#(moss)"},"voiceProvider":{"ref":"substrate.reamde.dev/llm/provider/openai"},"voiceModel":"gpt-live-1.2","voice":"alloy"}}"#
        let rig = ChatRig(
            [
                .init(
                    method: "GET", path: "/.well-known/substrate/server.json",
                    answer: .json(
                        200,
                        #"{"server":{"version":"dev"},"features":[{"name":"agents","stability":"experimental","revision":3},{"name":"voice","stability":"experimental","revision":1}]}"#
                    )),
                .init(method: "GET", path: "/api/v1/records", query: "core/agent", answer: .json(200, agents)),
                .init(method: "GET", path: "/api/v1/voice", answer: .json(200, voice)),
                .init(method: "POST", path: "/api/v1/records", answer: .json(201, created)),
            ] + baseRoutes())
        try await rig.signIn()
        try await rig.harness.until { harness in
            let state = await harness.state
            return state.voiceListed && state.defaultAgent?.id == moss
        }
        await rig.harness.send(.readSettings)
        try await rig.harness.until { await $0.presentation.settings.liveVoice?.enabled == true }
        await rig.harness.send(.settings(.choose(row: .app("liveVoiceVoice"), option: "alloy")))
        try await rig.harness.until { await $0.state.liveVoice.override(of: moss)?.id == "o9" }
        let body = try #require(rig.server.body("POST", "/api/v1/records"))
        #expect(
            JSONValue.parse(body) == [
                "kind": "substrate.reamde.dev/llm/agentoverride",
                "properties": [
                    "agent": ["ref": .string("substrate.reamde.dev/core/agent/\(moss)")],
                    "voiceProvider": ["ref": "substrate.reamde.dev/llm/provider/openai"], "voiceModel": "gpt-live-1.2", "voice": "alloy",
                ],
            ])
    }
}
