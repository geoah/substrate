import Foundation
import SubstrateCore
import SubstrateTesting
import Testing

@testable import SubstrateChatCore

/// A new chat picks its assistant from its title: the screen carries the
/// picker's words, the composer carries none, and a chat with a thread has
/// no picker, since its assistant is the thread's.
@Suite("The assistant's picker", .timeLimit(.minutes(10)))
struct PickerTests {
    func twoAgents() -> [ChatServer.Route] {
        let agents = #"{"head":10,"generation":"g","records":[\#(agentJSON(helper)),\#(agentJSON(otherAgent))]}"#
        return [.init(method: "GET", path: "/api/v1/records", query: "core/agent", answer: .json(200, agents))] + baseRoutes()
    }

    @Test func aNewChatNamesItsAssistantInItsTitle() async throws {
        let rig = ChatRig(twoAgents())
        try await rig.signIn()
        let key = try await rig.newChat()
        let screen = try #require(await rig.conversation(key))
        #expect(screen.title == "New Chat")
        let picker = try #require(screen.picker)
        #expect(picker.current == helper)
        #expect(picker.name == "Helper")
        #expect(picker.spoken == "Assistant: Helper")
        #expect(picker.hint == "Chooses the assistant this chat goes to.")
    }

    @Test func choosingAnotherAssistantMovesThePicker() async throws {
        let rig = ChatRig(twoAgents())
        try await rig.signIn()
        let key = try await rig.newChat()
        try await rig.harness.until { await $0.state.offered.count == 2 }
        try await rig.send(.choose(agent: otherAgent), to: key)
        let screen = try #require(await rig.conversation(key))
        #expect(screen.picker == AgentPicker(current: otherAgent, name: "Other", spoken: "Assistant: Other", hint: "Chooses the assistant this chat goes to."))
        #expect(screen.composer.placeholder == "Message Other")
    }

    /// An app's own conversation (a day's, a task's) says what it is
    /// called before anything is sent in it, and its assistant is the
    /// app's choice.
    @Test func aChatAnAppNamesIsTitledThatAndOffersNoOtherAssistant() async throws {
        let rig = ChatRig(twoAgents())
        try await rig.signIn()
        let key = try await rig.newChat()
        try await rig.send(.called("Thursday 26 November"), to: key)
        var screen = try #require(await rig.conversation(key))
        #expect(screen.title == "Thursday 26 November")
        #expect(screen.picker == nil)
        #expect(screen.subtitle == "with Helper")
        // Taken back, it is a new chat like any other.
        try await rig.send(.called(nil), to: key)
        screen = try #require(await rig.conversation(key))
        #expect(screen.title == "New Chat")
        #expect(screen.picker?.current == helper)
    }

    @Test func aChatWithAThreadHasNoPicker() async throws {
        let threads = #"{"head":10,"generation":"g","records":[\#(threadJSON(version: 3))]}"#
        let rig = ChatRig(baseRoutes(threads: threads))
        try await rig.signIn()
        await rig.harness.send(.show(thread: "t1", scene: "s"))
        let key = try #require(await rig.harness.state.scenes["s"]?.current)
        try await rig.harness.until { _ in await rig.turns(key) == ["Hi", "Hello"] }
        #expect(try #require(await rig.conversation(key)).picker == nil)
    }

    @Test func noAssistantOfferedIsSaid() {
        #expect(
            ChatApp.picker(nil)
                == AgentPicker(current: nil, name: "No assistant", spoken: "Assistant: No assistant", hint: "Chooses the assistant this chat goes to."))
    }
}

/// Who a new chat goes to where nobody was asked for. Every repository has
/// two primary assistants, Moss and Coder, and Coder is the first by name.
@Suite("The assistant of a new chat", .timeLimit(.minutes(10)))
struct DefaultAssistantTests {
    let moss = "substrate.reamde.dev/assistant/moss"
    let coder = "substrate.reamde.dev/assistant/coder"

    func offering(_ ids: String...) -> ChatAppState {
        var state = signedInState()
        state.agents = ids.map { Record(id: $0, kind: Kinds.agent, properties: ["purpose": "primary"]) }
        return state
    }

    @Test func aFirstChatOpensWithMoss() async throws {
        let agents = #"{"head":10,"generation":"g","records":[\#(agentJSON(coder)),\#(agentJSON(moss))]}"#
        let rig = ChatRig([.init(method: "GET", path: "/api/v1/records", query: "core/agent", answer: .json(200, agents))] + baseRoutes())
        try await rig.signIn()
        await rig.harness.send(.newChat(agent: nil, listen: false, scene: "s"))
        let key = try #require(await rig.harness.state.scenes["s"]?.current)
        #expect(await rig.harness.state.offered.map(\.id) == [coder, moss])
        #expect(await rig.conversation(key)?.picker?.name == "Moss")
    }

    @Test func theLastOneChattedWithComesBeforeMoss() {
        var state = offering(coder, moss)
        state.lastAgent = coder
        #expect(state.defaultAgent?.id == coder)
    }

    @Test func theOneChosenInSettingsComesBeforeBoth() {
        var state = offering(coder, moss, helper)
        state.lastAgent = coder
        state.preferences.defaultAgent = helper
        #expect(state.defaultAgent?.id == helper)
    }

    @Test func withMossSwitchedOffItIsTheFirstByName() {
        var state = offering(moss, helper, coder)
        #expect(state.defaultAgent?.id == moss)
        state.preferences.setOffered(moss, false, defaults: defaultOffered(state.agentList))
        #expect(state.defaultAgent?.id == coder)
    }
}
