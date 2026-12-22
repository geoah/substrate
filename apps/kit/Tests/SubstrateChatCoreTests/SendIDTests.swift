import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateRuntime
import SubstrateTesting
import Testing

@testable import SubstrateChatCore

/// The `messageId` a chat request carried, or nil.
private func messageID(_ body: String?) -> String? {
    body.flatMap(JSONValue.parse)?["messageId"]?.string
}

/// The newest-first page the transcript read answers once the server holds
/// the message under `id`, with its reply.
private func rows(user id: String, text: String = "Hi") -> String {
    #"{"head":10,"generation":"g","records":[{"id":"m2","kind":"substrate.reamde.dev/llm/message","version":1,"createdAt":"2026-10-31T10:00:04Z","updatedAt":"2026-10-31T10:00:04Z","properties":{"role":"assistant","content":"Hello","turn":1,"thread":{"ref":"substrate.reamde.dev/llm/thread/t1"}}},{"id":"\#(id)","kind":"substrate.reamde.dev/llm/message","version":1,"createdAt":"2026-10-31T10:00:01Z","updatedAt":"2026-10-31T10:00:01Z","properties":{"role":"user","content":"\#(text)","turn":0,"thread":{"ref":"substrate.reamde.dev/llm/thread/t1"}}}]}"#
}

/// The message's own record, as a read by its id answers.
private func messageJSON(_ id: String, text: String = "Hi") -> String {
    #"{"id":"\#(id)","kind":"substrate.reamde.dev/llm/message","version":1,"createdAt":"2026-10-31T10:00:01Z","updatedAt":"2026-10-31T10:00:01Z","properties":{"role":"user","content":"\#(text)","turn":0,"thread":{"ref":"substrate.reamde.dev/llm/thread/t1"}}}"#
}

private let gateway = ChatServer.Answer.json(502, "<html>bad gateway</html>")

private func refusal(_ status: Int, code: String, reason: String? = nil, _ message: String) -> ChatServer.Answer {
    let reason = reason.map { #""reason":"\#($0)","# } ?? ""
    return .json(status, #"{"error":{"code":"\#(code)",\#(reason)"message":"\#(message)"}}"#)
}

/// A composer's field as the app's view keeps it: its own text, and what it
/// tells its conversation of it. The view does these same steps.
private struct TypedField {
    var text = ""
    var reports = DraftReports()

    /// The person makes the field hold `text`, and nothing is told.
    mutating func hold(_ text: String) {
        self.text = text
        reports.typed(text, at: Date(timeIntervalSince1970: 0))
    }

    /// The tree's composer arrived or changed: the field takes what moved,
    /// and answers what it then has to say.
    mutating func look(_ composer: ComposerPresentation?) -> Conversation.Command? {
        guard let composer else { return nil }
        if let next = reports.take(composer, holding: text) { text = next }
        let said = reports.say()
        reports.typed(text, at: Date(timeIntervalSince1970: 0))
        return said
    }
}

extension ChatRig {
    /// The field looks at the tree and says what it has to, until it has
    /// nothing more to say.
    fileprivate func settle(_ field: inout TypedField, _ key: ChildKey) async throws {
        for _ in 0 ..< 6 {
            guard let command = field.look(await conversation(key)?.composer) else { return }
            try await send(command, to: key)
        }
    }
}

/// The one chat in the list, as its read answers.
private let oneThread = #"{"head":10,"generation":"g","records":[\#(threadJSON(version: 3))]}"#

extension ChatRig {
    /// A new chat with "Hi" sent from it.
    fileprivate func sendHi(_ text: String = "Hi") async throws -> ChildKey {
        let key = try await newChat()
        try await send(.draft(text), to: key)
        try await send(.send, to: key)
        return key
    }

    /// The ids the `/chat` requests carried, in order.
    fileprivate var sentIDs: [String?] { server.bodies("POST", "/chat").map(messageID) }

    /// The waits the conversations asked for before sending a message
    /// again, in seconds and in order.
    fileprivate var repeatWaits: [Double] {
        harness.trace.compactMap { entry in
            guard case let .effect(_, effect) = entry, case let .repeatWait(_, seconds)? = (effect as? Conversation.Effect)?.ask else { return nil }
            return seconds
        }
    }

    /// The waits the list asked for before writing the unsent messages
    /// again, in seconds and in order.
    fileprivate var unsavedWaits: [Double] {
        harness.trace.compactMap { entry in
            guard case let .effect(_, effect) = entry, case let .retryUnsent(seconds)? = (effect as? ChatApp.Effect)?.ask else { return nil }
            return seconds
        }
    }

    /// Makes the folder refuse `unsent.json`: a directory stands where the
    /// file goes. Returns what lets it be written again.
    fileprivate func refuseUnsent() throws -> () throws -> Void {
        let blocked = root.appendingPathComponent("unsent.json")
        try FileManager.default.createDirectory(at: blocked.appendingPathComponent("x"), withIntermediateDirectories: true)
        return { try FileManager.default.removeItem(at: blocked) }
    }

    /// What `drafts.json` holds, as text.
    fileprivate var draftsFile: String {
        (try? String(contentsOf: root.appendingPathComponent("drafts.json"), encoding: .utf8)) ?? ""
    }

    /// What `unsent.json` holds, as text.
    fileprivate var unsentFile: String {
        (try? String(contentsOf: root.appendingPathComponent("unsent.json"), encoding: .utf8)) ?? ""
    }
}

@Suite("A send that carries its own id", .timeLimit(.minutes(10)))
struct SendsUnderAnID {
    @Test func theBubbleIsTheStoredRowFromTheStart() async throws {
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .stream(replyStream, holdAfter: 1))])
        try await rig.signIn(agents: 3)
        let key = try await rig.sendHi()
        try await rig.harness.until { _ in await rig.live(key)?.thread == "t1" }
        let id = try #require(rig.sentIDs.first ?? nil)
        // A lowercase UUID, minted by the app: a legal record id.
        #expect(id == id.lowercased() && UUID(uuidString: id) != nil)
        // The bubble carries the id its row will have.
        #expect(await rig.conversation(key)?.turns.first?.id == id)
        #expect(await rig.live(key)?.pending == nil)
        rig.server.route("GET", "/api/v1/records", query: "llm/message", .json(200, rows(user: id)))
        rig.server.release()
        try await rig.harness.until { _ in await rig.live(key)?.settles == 1 }
        // The stored message is the same row: the handover replaced nothing.
        // The reply keeps the id the stream gave its turn (`TurnFold`).
        #expect(await rig.conversation(key)?.turns.map(\.id) == [id, "turn-1"])
        #expect(await rig.turns(key) == ["Hi", "Hello"])
        #expect(rig.server.count("/chat") == 1)
        #expect(await rig.harness.state.unsent.isEmpty)
    }

    @Test func belowTheRevisionNoIdIsSentAndTheDeliveryCheckStands() async throws {
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: gateway)])
        try await rig.signIn(agents: 2)
        let key = try await rig.sendHi()
        try await rig.harness.until { _ in await rig.live(key)?.checking == true }
        // An older server refuses a body field it does not know.
        #expect(rig.sentIDs == [nil])
        #expect(rig.server.body("POST", "/chat")?.contains("messageId") == false)
        #expect(await rig.strip(key)?.sentence == "Checking whether your message arrived…")
        try await rig.harness.until(advancing: 2) { _ in await rig.live(key)?.chatFailure?.unconfirmed == true }
        #expect(await rig.strip(key)?.sentence == "Your message may not have arrived.")
        #expect(await rig.conversation(key)?.composer.draft == "Hi")
        // Nothing is sent again on its own, and nothing is kept as pending.
        #expect(rig.server.count("/chat") == 1)
        #expect(await rig.live(key)?.pending == nil)
        #expect(await rig.harness.state.unsent.isEmpty)
    }

    @Test func theDeviceKeepsTheMessageBeforeItsRequestLeaves() async throws {
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .stream(replyStream))])
        let seen = Noted()
        rig.server.onRequest { request in
            if request.contains("/chat") { seen.note(rig.unsentFile) }
        }
        try await rig.signIn(agents: 3)
        let key = try await rig.sendHi("Water the basil")
        try await rig.harness.until { _ in await rig.live(key)?.settles == 1 }
        let id = try #require(rig.sentIDs.first ?? nil)
        // When the request reached the server, the folder already held the
        // message and the id to send it again under.
        let held = try #require(seen.notes.first)
        #expect(held.contains(id) && held.contains("Water the basil"))
        // And once the server took it, the folder let it go.
        try await rig.harness.until(advancing: 1) { _ in !rig.unsentFile.contains(id) }
    }

    @Test func aMessageTheDeviceCouldNotSaveGoesAllTheSameAndSaysSoUntilAWriteLands() async throws {
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .stream(replyStream))])
        rig.server.hold("/chat")
        try await rig.signIn(agents: 3)
        let allow = try rig.refuseUnsent()
        let key = try await rig.sendHi("Water the basil")
        // The message goes all the same: a folder that cannot be written
        // does not hold it back.
        try await rig.harness.until { _ in rig.server.count("/chat") == 1 }
        let id = try #require(rig.sentIDs.first ?? nil)
        #expect(await rig.harness.state.unsaved?.ids == [id])
        // And the person is told, above the composer, with nothing to
        // press: the write is tried again on its own.
        let strip = try #require(await rig.strip(key))
        #expect(strip.sentence == "Your message is on its way, but it isn't saved on this device yet.")
        #expect(strip.note == "Keep Substrate Chat open until it shows as sent." && strip.button == nil && strip.dismiss == nil)
        #expect(strip.details?.label == "This device reported")
        // Again after 2 s and after 5 more, and the folder still refuses.
        try await rig.harness.until(advancing: 2) { _ in rig.unsavedWaits == [2, 5] }
        try await rig.harness.until(advancing: 5) { _ in rig.unsavedWaits == [2, 5, 15] }
        #expect(await rig.strip(key) == strip && !rig.unsentFile.contains(id))
        // The folder takes writes again: the next one lands, the strip
        // goes, and nothing more is tried.
        try allow()
        try await rig.harness.until(advancing: 15) { _ in rig.unsentFile.contains(id) }
        try await rig.harness.until { _ in await rig.strip(key) == nil }
        let state = await rig.harness.state
        #expect(state.unsaved == nil && state.keptUnsent == [id])
        await rig.harness.advance(by: 120)
        #expect(rig.unsavedWaits == [2, 5, 15] && rig.server.count("/chat") == 1)
    }

    @Test func aMessageTheDeviceNeverSavedStopsSayingSoOnceTheServerHasIt() async throws {
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .stream(replyStream))])
        rig.server.hold("/chat")
        try await rig.signIn(agents: 3)
        _ = try rig.refuseUnsent()
        let key = try await rig.sendHi("Water the basil")
        try await rig.harness.until { _ in await rig.strip(key)?.sentence.contains("isn't saved on this device") == true }
        // The reply comes: the message is the server's, and no strip is
        // about it any more, though the folder never took a write.
        rig.server.letGo("/chat")
        try await rig.harness.until { _ in await rig.live(key)?.settles == 1 }
        try await rig.harness.until { _ in await rig.strip(key) == nil }
        #expect(await rig.live(key)?.pending == nil)
    }

    @Test func aMessageThatStandsUnsavedSaysItIsNotOnItsWay() async throws {
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: gateway)])
        try await rig.signIn(agents: 3)
        _ = try rig.refuseUnsent()
        let key = try await rig.sendHi("Water the basil")
        try await rig.harness.until(advancing: 4) { _ in await rig.live(key)?.standing == true }
        let id = try #require(rig.sentIDs.first ?? nil)
        // The message's own card stays at its place, with Send Again, and
        // the strip says what the device could not do.
        let screen = try #require(await rig.conversation(key))
        #expect(screen.failures.turns[id]?.button?.action == .sendAgain)
        #expect(screen.failures.strip?.sentence == "Your message isn't saved on this device yet.")
        #expect(screen.failures.strip?.note == "Keep Substrate Chat open until it is sent.")
    }

    @Test func aRequestThatRefusesTheFieldIsSentWithoutItAndTheNextOnesToo() async throws {
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .stream(replyStream))])
        // The document says revision 3; the server behind it is older.
        rig.server.route("POST", "/chat", once: true, refusal(400, code: "bad_request", #"unknown field \"messageId\""#))
        try await rig.signIn(agents: 3)
        let key = try await rig.sendHi()
        try await rig.harness.until { _ in await rig.live(key)?.settles == 1 }
        let ids = rig.sentIDs
        #expect(ids.count == 2 && ids[0] != nil && ids[1] == nil)
        #expect(await rig.harness.state.sendsIDs == false)
        #expect(await rig.strip(key) == nil)
        #expect(await rig.live(key)?.pending == nil)
        // The next message goes without one, until the document is read again.
        try await rig.send(.draft("And the mint"), to: key)
        try await rig.send(.send, to: key)
        try await rig.harness.until { _ in rig.server.count("/chat") == 3 }
        #expect(rig.sentIDs.last == .some(nil))
    }
}

@Suite("A send whose answer was lost", .timeLimit(.minutes(10)))
struct LostAnswers {
    @Test func isSentAgainUnderItsIdAndArrivesOnce() async throws {
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .stream(replyStream, holdAfter: 1))])
        rig.server.route("POST", "/chat", once: true, gateway)
        try await rig.signIn(agents: 3)
        let key = try await rig.sendHi()
        // The answer was a gateway's page: whether the turn was admitted is
        // not known. The bubble stays, nothing is read for, nothing is
        // drawn as a failure, and the text is not handed back.
        try await rig.harness.until { _ in await rig.live(key)?.reconnecting == true }
        let waiting = try #require(await rig.conversation(key))
        #expect(waiting.failures.strip == nil && waiting.failures.turns.isEmpty && waiting.failures.reconnecting)
        #expect(waiting.turns.count == 1 && waiting.composer.draft == "" && waiting.composer.blocked == "Waiting for the answer")
        #expect(await rig.live(key)?.checking == false)
        let id = try #require(rig.sentIDs.first ?? nil)
        // A second later it goes again, as it was.
        try await rig.harness.until(advancing: 2) { _ in await rig.live(key)?.thread == "t1" }
        #expect(rig.sentIDs == [id, id])
        let bodies = rig.server.bodies("POST", "/chat")
        #expect(bodies[0] == bodies[1])
        #expect(await rig.live(key)?.pending == nil && rig.server.count("/events") == 0)
        rig.server.route("GET", "/api/v1/records", query: "llm/message", .json(200, rows(user: id)))
        rig.server.release()
        try await rig.harness.until { _ in await rig.live(key)?.settles == 1 }
        #expect(await rig.turns(key) == ["Hi", "Hello"])
        #expect(await rig.conversation(key)?.turns.map(\.id) == [id, "turn-1"])
        #expect(await rig.conversation(key)?.failures == ScreenFailures())
        // The first message of a new chat: one thread, one conversation,
        // one chat in the list.
        let state = await rig.harness.state
        #expect(state.chats.map(\.id) == ["t1"] && state.conversations.count == 1 && state.key(of: "t1") == key)
        #expect(bodies.allSatisfy { $0.contains(#""thread":"""#) })
    }

    @Test func isRepeatedThreeTimesAtMostAndThenStandsWithSendAgain() async throws {
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: gateway)])
        try await rig.signIn(agents: 3)
        let key = try await rig.sendHi("Water the basil")
        try await rig.harness.until(advancing: 10) { _ in await rig.live(key)?.standing == true }
        // One second, three and eight after each answer that did not come.
        #expect(rig.repeatWaits == [1, 3, 8])
        let id = try #require(rig.sentIDs.first ?? nil)
        #expect(rig.sentIDs == [id, id, id, id])
        // The message stands where it was sent, with its card; the composer
        // is the person's again but for sending, and nothing is in it.
        let screen = try #require(await rig.conversation(key))
        #expect(screen.turns.map(\.id) == [id])
        guard case let .user(bubble) = screen.turns[0].body else {
            Issue.record("the unsent message is not a bubble")
            return
        }
        #expect(bubble.text == "Water the basil" && bubble.pending)
        let card = try #require(screen.failures.turns[id])
        #expect(card.sentence == "No answer came back for your message.")
        #expect(card.note == "The server answered with something Substrate Chat can't read.")
        #expect(card.button == FailureButton(title: "Send Again", action: .sendAgain))
        #expect(card.dismiss == .edit)
        #expect(screen.failures.strip == nil && screen.failures.turns.count == 1)
        #expect(screen.composer.draft == "" && screen.composer.blocked == "Send or edit the message above first")
        #expect(!screen.streaming && !screen.typing)
        // Nothing more goes on its own, however long it stands: no wait
        // is left to end.
        await rig.harness.advance(by: 600)
        #expect(rig.repeatWaits.count == 3 && rig.server.count("/chat") == 4)
        #expect(await rig.live(key)?.standing == true)
        // The window may leave: the conversation stays while its message
        // stands, and New Chat is the way back to a chat with no thread.
        await rig.harness.send(.back(scene: "s"))
        #expect(await rig.harness.state.conversations[key] != nil)
        #expect(try await rig.newChat() == key)
        #expect(await rig.harness.state.conversations.count == 1)

        // Send Again: the same request, under the same id.
        rig.server.route("POST", "/chat", .stream(replyStream, holdAfter: 1))
        try await rig.send(.sendAgain, to: key)
        try await rig.harness.until { _ in await rig.live(key)?.thread == "t1" }
        #expect(rig.sentIDs.count == 5 && rig.sentIDs.allSatisfy { $0 == id })
        rig.server.route("GET", "/api/v1/records", query: "llm/message", .json(200, rows(user: id, text: "Water the basil")))
        rig.server.release()
        try await rig.harness.until { _ in await rig.live(key)?.settles == 1 }
        #expect(await rig.turns(key) == ["Water the basil", "Hello"])
        #expect(await rig.harness.state.unsent.isEmpty)
    }

    @Test func aNewChatIsTheThreadItsLostFirstCopyOpenedOnceThatThreadIsRead() async throws {
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .fail(.timedOut))])
        try await rig.signIn(agents: 3)
        let key = try await rig.sendHi()
        try await rig.harness.until { _ in await rig.live(key)?.reconnecting == true }
        let id = try #require(rig.sentIDs.first ?? nil)
        // The first copy landed after all and opened a thread. The list
        // reads it, and the person opens it while the new chat still asks.
        rig.server.route("GET", "/api/v1/records", query: "llm/thread", .json(200, oneThread))
        rig.server.route("GET", "/api/v1/records", query: "llm/message", .json(200, rows(user: id)))
        await rig.harness.send(.refresh)
        try await rig.harness.until { _ in await rig.harness.state.chats.map(\.id) == ["t1"] }
        await rig.harness.send(.show(thread: "t1", scene: "s"))
        let opened = try #require(await rig.harness.state.scenes["s"]?.current)
        #expect(opened != key)
        // Its rows hold the new chat's message: the new chat is that
        // thread, and gives way to the conversation already on it. One
        // chat, one conversation, the message once, nothing left pending.
        try await rig.harness.until { _ in await rig.harness.state.conversations[key] == nil }
        let state = await rig.harness.state
        #expect(state.conversations.count == 1 && state.key(of: "t1") == opened && state.unsent.isEmpty)
        try await rig.harness.until { _ in await rig.turns(opened) == ["Hi", "Hello"] }
        #expect(await rig.conversation(opened)?.turns.map(\.id) == [id, "m2"])
        // And no copy asks any more.
        let asked = rig.server.count("/chat")
        await rig.harness.advance(by: 30)
        #expect(rig.server.count("/chat") == asked)
    }

    @Test func aNewChatBindsToThatThreadWhereNoConversationHasIt() async throws {
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .fail(.timedOut))])
        try await rig.signIn(agents: 3)
        let key = try await rig.sendHi()
        try await rig.harness.until { _ in await rig.live(key)?.reconnecting == true }
        let id = try #require(rig.sentIDs.first ?? nil)
        // Its repeats run out and it stands. The list then reads the thread
        // ahead, as it does for recent chats once nothing streams.
        try await rig.harness.until(advancing: 10) { _ in await rig.live(key)?.standing == true }
        rig.server.route("GET", "/api/v1/records", query: "llm/thread", .json(200, oneThread))
        rig.server.route("GET", "/api/v1/records", query: "llm/message", .json(200, rows(user: id)))
        await rig.harness.send(.refresh)
        try await rig.harness.until(advancing: 1) { _ in
            let live = await rig.live(key)
            return live?.thread == "t1" && live?.phase == .idle
        }
        let state = await rig.harness.state
        #expect(state.conversations.count == 1 && state.key(of: "t1") == key && state.unsent.isEmpty)
        #expect(await rig.conversation(key)?.turns.map(\.id) == [id, "m2"])
        #expect(await rig.live(key)?.pending == nil)
    }

    @Test func aMessageThatLandedStopsStandingOnceItsRowsAreRead() async throws {
        let rig = ChatRig(baseRoutes(threads: oneThread) + [.init(method: "POST", path: "/chat", answer: gateway)])
        try await rig.signIn(agents: 3)
        await rig.harness.send(.show(thread: "t1", scene: "s"))
        let key = try #require(await rig.harness.state.scenes["s"]?.current)
        try await rig.harness.until { _ in await rig.turns(key) == ["Hi", "Hello"] }
        try await rig.send(.draft("And the tomatoes?"), to: key)
        try await rig.send(.send, to: key)
        try await rig.harness.until { _ in rig.server.count("/chat") == 1 }
        let id = try #require(rig.sentIDs.first ?? nil)
        // The first copy landed and its turn ran, and every answer was
        // lost. The list hears the thread moved while the conversation
        // holds it, when no read may publish.
        let moved = #"{"head":11,"generation":"g","records":[\#(threadJSON(version: 4))]}"#
        let held =
            #"{"head":11,"generation":"g","records":[{"id":"m4","kind":"substrate.reamde.dev/llm/message","version":1,"createdAt":"2026-10-31T10:01:04Z","updatedAt":"2026-10-31T10:01:04Z","properties":{"role":"assistant","content":"Every second day.","turn":3,"thread":{"ref":"substrate.reamde.dev/llm/thread/t1"}}},{"id":"\#(id)","kind":"substrate.reamde.dev/llm/message","version":1,"createdAt":"2026-10-31T10:01:01Z","updatedAt":"2026-10-31T10:01:01Z","properties":{"role":"user","content":"And the tomatoes?","turn":2,"thread":{"ref":"substrate.reamde.dev/llm/thread/t1"}}}]}"#
        rig.server.route("GET", "/api/v1/records", query: "llm/thread", .json(200, moved))
        rig.server.route("GET", "/llm/thread/t1", .json(200, threadJSON(version: 4)))
        rig.server.route("GET", "/api/v1/records", query: "llm/message", .json(200, held))
        await rig.harness.send(.refresh)
        try await rig.harness.until { _ in await rig.harness.state.thread("t1")?.record.version == 4 }
        // Once the app's own repeats are spent the thread is the list's
        // again: its rows are read, they hold the message, and it is the
        // stored row with no card and nothing to press.
        try await rig.harness.until(advancing: 10) { _ in
            let live = await rig.live(key)
            return live?.pending == nil && live?.phase == .idle && rig.server.count("/chat") == 4
        }
        try await rig.harness.until { _ in await rig.turns(key) == ["And the tomatoes?", "Every second day."] }
        let screen = try #require(await rig.conversation(key))
        #expect(screen.turns.map(\.id) == [id, "m4"] && screen.failures == ScreenFailures())
        #expect(await rig.harness.state.unsent.isEmpty)
    }

    @Test func noCopyGoesOnItsOwnOnceTheWindowHasPassed() async throws {
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .fail(.timedOut))])
        try await rig.signIn(agents: 3)
        let key = try await rig.sendHi()
        try await rig.harness.until { _ in await rig.live(key)?.reconnecting == true }
        // The app slept: when its wait ends, the press is long ago. The
        // wait ends with this move of the clock, or began after it and is
        // stepped to: late either way.
        await rig.harness.advance(by: Conversation.repeatWindow + 60)
        try await rig.harness.until(advancing: 2) { _ in await rig.live(key)?.standing == true }
        #expect(rig.server.count("/chat") == 1)
        let card = try #require(await rig.card(key))
        #expect(card.sentence == "No answer came back for your message." && card.note == "The server took too long to answer.")
        #expect(card.button?.action == .sendAgain)
    }

    @Test func aStreamThatEndsBeforeItsThreadEventIsRepeatedToo() async throws {
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .stream(replyStream))])
        rig.server.route("POST", "/chat", once: true, .stream([]))
        try await rig.signIn(agents: 3)
        let key = try await rig.sendHi()
        try await rig.harness.until(advancing: 2) { _ in await rig.live(key)?.settles == 1 }
        let ids = rig.sentIDs
        #expect(ids.count == 2 && ids[0] != nil && ids[0] == ids[1])
    }

    @Test func aRepeatTheServerAlreadyAnsweredReadsTheThreadAndRunsNothing() async throws {
        // The first copy landed and its turn finished; its answer was lost.
        let rig = ChatRig(
            baseRoutes() + [
                .init(method: "POST", path: "/chat", answer: .stream([#"{"kind":"thread","thread":"t1"}"#, #"{"kind":"idle","thread":"t1","status":"ok"}"#]))
            ])
        rig.server.route("POST", "/chat", once: true, .fail(.networkConnectionLost))
        try await rig.signIn(agents: 3)
        let key = try await rig.newChat()
        try await rig.send(.draft("Hi"), to: key)
        try await rig.send(.send, to: key)
        try await rig.harness.until { _ in rig.server.count("/chat") == 1 }
        let id = try #require(rig.sentIDs.first ?? nil)
        rig.server.route("GET", "/api/v1/records", query: "llm/message", .json(200, rows(user: id)))
        try await rig.harness.until(advancing: 2) { _ in await rig.live(key)?.settles == 1 }
        // The `thread` event and one `idle` line: the rows are read, with
        // no attach in between.
        #expect(rig.server.count("/chat") == 2 && rig.server.count("/events") == 0)
        #expect(await rig.turns(key) == ["Hi", "Hello"])
        #expect(await rig.conversation(key)?.turns.map(\.id) == [id, "m2"])
    }

    @Test func comingBackToTheFrontSendsAnUnansweredMessageAgainAndNeverDropsIt() async throws {
        let rig = ChatRig(baseRoutes(threads: oneThread) + [.init(method: "POST", path: "/chat", answer: .stream(replyStream))])
        try await rig.signIn(agents: 3)
        await rig.harness.send(.show(thread: "t1", scene: "s"))
        let key = try #require(await rig.harness.state.scenes["s"]?.current)
        try await rig.harness.until { _ in await rig.turns(key) == ["Hi", "Hello"] }
        // The request is out and nothing comes back: the app was suspended.
        rig.server.hold("/chat")
        try await rig.send(.draft("And the tomatoes?"), to: key)
        try await rig.send(.send, to: key)
        try await rig.harness.until { _ in rig.server.count("/chat") == 1 }
        await rig.harness.send(.phase(.background))
        await rig.harness.send(.phase(.active))
        try await rig.harness.until { _ in rig.server.count("/chat") == 2 }
        // Never an attach: that would end the send and what was typed.
        #expect(rig.server.count("/events") == 0)
        let ids = rig.sentIDs
        #expect(ids[0] != nil && ids[0] == ids[1])
        #expect(await rig.turns(key).last == "And the tomatoes?")
    }

    @Test func belowTheRevisionComingBackToTheFrontLeavesAnUnansweredSendAlone() async throws {
        let rig = ChatRig(baseRoutes(threads: oneThread) + [.init(method: "POST", path: "/chat", answer: .stream(replyStream))])
        try await rig.signIn(agents: 2)
        await rig.harness.send(.show(thread: "t1", scene: "s"))
        let key = try #require(await rig.harness.state.scenes["s"]?.current)
        try await rig.harness.until { _ in await rig.turns(key) == ["Hi", "Hello"] }
        rig.server.hold("/chat")
        try await rig.send(.draft("And the tomatoes?"), to: key)
        try await rig.send(.send, to: key)
        try await rig.harness.until { _ in rig.server.count("/chat") == 1 }
        await rig.harness.send(.phase(.background))
        await rig.harness.send(.phase(.active))
        try await rig.harness.until { _ in await rig.harness.state.refreshing == false }
        await rig.harness.settle()
        // The send is still the run, its bubble still on screen: an attach
        // here would have settled an idle thread and dropped the message.
        #expect(rig.server.count("/events") == 0 && rig.server.count("/chat") == 1)
        #expect(await rig.turns(key).last == "And the tomatoes?")
        rig.server.letGo("/chat")
        try await rig.harness.until { _ in await rig.live(key)?.settles == 1 }
    }

    @Test func stopOnAnUnansweredSendLeavesTheMessageStandingAndNeverDropsIt() async throws {
        let rig = ChatRig(baseRoutes(threads: oneThread) + [.init(method: "POST", path: "/chat", answer: .stream(replyStream))])
        try await rig.signIn(agents: 3)
        await rig.harness.send(.show(thread: "t1", scene: "s"))
        let key = try #require(await rig.harness.state.scenes["s"]?.current)
        try await rig.harness.until { _ in await rig.turns(key) == ["Hi", "Hello"] }
        rig.server.hold("/chat")
        try await rig.send(.draft("And the tomatoes?"), to: key)
        try await rig.send(.send, to: key)
        try await rig.harness.until { _ in rig.server.count("/chat") == 1 }
        let id = try #require(rig.sentIDs.first ?? nil)
        try await rig.send(.stop, to: key)
        // The message stands, under its id, with Send Again: no attach took
        // its place and dropped it.
        let screen = try #require(await rig.conversation(key))
        #expect(screen.turns.last?.id == id && !screen.streaming && rig.server.count("/events") == 0)
        let card = try #require(screen.failures.turns[id])
        #expect(card.sentence == "No answer came back for your message." && card.note == "It was stopped before the server answered.")
        #expect(card.button?.action == .sendAgain && card.dismiss == .edit)
        // A turn a copy may have started is stopped where its thread is known.
        try await rig.harness.until { _ in rig.server.count("/stop") == 1 }
    }

    @Test func aSignInThatEndedGivesTheTextBack() async throws {
        for revision in [2, 3] {
            let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: refusal(401, code: "unauthorized", "the token was revoked"))])
            try await rig.signIn(agents: revision)
            let key = try await rig.sendHi("Water the basil")
            try await rig.harness.until { _ in await rig.live(key)?.phase == .idle && rig.server.count("/chat") == 1 }
            try await rig.harness.until { _ in await rig.live(key)?.draft == "Water the basil" }
            // The signed-out screen says the rest: no strip, no card, and
            // nothing kept as pending under an id nothing was written for.
            let live = try #require(await rig.live(key))
            #expect(live.chatFailure == nil && live.pending == nil && live.provisional.isEmpty, "revision \(revision)")
        }
    }
}

@Suite("A send the server refused", .timeLimit(.minutes(10)))
struct RefusedSends {
    @Test func theOnlyCopyRefusedGivesTheTextBackAndItsIdIsDoneWith() async throws {
        let rig = ChatRig(
            baseRoutes() + [
                .init(method: "POST", path: "/chat", answer: refusal(409, code: "conflict", reason: "thread_busy", "a turn is running on the thread"))
            ])
        try await rig.signIn(agents: 3)
        let key = try await rig.sendHi()
        try await rig.harness.until { _ in await rig.strip(key) != nil }
        // The server's own refusal of the one copy sent: nothing was
        // written under the id, so the text is the composer's again.
        let strip = try #require(await rig.strip(key))
        #expect(strip.sentence == "Helper is still answering in this chat." && strip.note == "Your message is in the box below.")
        #expect(strip.button == FailureButton(title: "Send Again", action: .send))
        let screen = try #require(await rig.conversation(key))
        #expect(screen.composer.draft == "Hi" && screen.turns.isEmpty && screen.composer.blocked == nil)
        #expect(await rig.live(key)?.pending == nil)
        #expect(await rig.harness.state.unsent.isEmpty)
        // Sent from the composer it is a new message, by the person's word.
        rig.server.route("POST", "/chat", .stream(replyStream))
        try await rig.send(.send, to: key)
        try await rig.harness.until { _ in await rig.live(key)?.settles == 1 }
        let ids = rig.sentIDs
        #expect(ids.count == 2 && ids[0] != nil && ids[1] != nil && ids[0] != ids[1])
    }

    @Test func aTextGivenBackIsNotLostToAFieldThatHoldsOtherThanWasHeard() async throws {
        let busy = refusal(409, code: "conflict", reason: "thread_busy", "a turn is running on the thread")
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: busy)])
        rig.server.hold("/chat")
        try await rig.signIn(agents: 3)
        let key = try await rig.newChat()
        var field = TypedField()
        try await rig.settle(&field, key)
        field.hold("Water the basil")
        try await rig.send(field.reports.tell(field.text), to: key)
        try await rig.send(.send, to: key)
        try await rig.settle(&field, key)
        #expect(field.text.isEmpty)
        // While it is out: the conversation hears "abc", and then the
        // person types other text over it, which it has not heard yet.
        field.hold("abc")
        try await rig.send(#require(field.reports.say()), to: key)
        field.hold("xyz")
        // The only copy is refused: the message goes back into the
        // composer, above the "abc" the conversation holds.
        rig.server.letGo("/chat")
        try await rig.harness.until { _ in await rig.live(key)?.draft == "Water the basil\n\nabc" }
        // The field holds "xyz", which does not begin with "abc": it keeps
        // its own text over the rewrite. The message is in no other place,
        // so the field takes it all the same, above what it holds.
        let said = try #require(field.look(await rig.conversation(key)?.composer))
        #expect(field.text == "Water the basil\n\nxyz" && said == .draft("Water the basil\n\nxyz"))
        try await rig.send(said, to: key)
        #expect(await rig.live(key)?.draft == "Water the basil\n\nxyz")
        #expect(await rig.harness.state.drafts.values.contains("Water the basil\n\nxyz"))
        // From here it is the person's: taken out, it stays out, whatever
        // is typed after.
        field.hold("xyz")
        try await rig.send(#require(field.reports.say()), to: key)
        try await rig.settle(&field, key)
        field.hold("xyz!")
        try await rig.send(#require(field.reports.say()), to: key)
        try await rig.settle(&field, key)
        #expect(field.text == "xyz!")
        #expect(await rig.live(key)?.draft == "xyz!")
        try await rig.send(.send, to: key)
        try await rig.harness.until { _ in rig.server.count("/chat") == 2 }
        #expect(rig.server.bodies("POST", "/chat").last?.contains(#""message":"xyz!""#) == true)
        rig.server.letGo("/chat")
    }

    @Test func aRepeatRefusedKeepsItsIdAndStandsWithSendAgain() async throws {
        let reasons: [(String, Int, String, String)] = [
            ("thread_busy", 409, "conflict", "Helper is still answering in this chat."),
            ("turn_cap", 409, "conflict", "Too many replies are being written at once."),
            ("spend_cap", 403, "guard", "Today's spending limit is reached."),
            ("provider_key_missing", 422, "validation", "The provider has no API key yet."),
            ("quota", 403, "guard", "Today's allowance is used up."),
        ]
        for (reason, status, code, sentence) in reasons {
            let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: refusal(status, code: code, reason: reason, "refused"))])
            // The first copy's answer was lost: whether it landed is not
            // known, and a copy still on its way can land after this refusal.
            rig.server.route("POST", "/chat", once: true, gateway)
            try await rig.signIn(agents: 3)
            let key = try await rig.sendHi()
            try await rig.harness.until(advancing: 2) { _ in await rig.live(key)?.standing == true }
            let id = try #require(rig.sentIDs.first ?? nil)
            #expect(rig.sentIDs == [id, id], "\(reason)")
            let card = try #require(await rig.conversation(key)?.failures.turns[id], "\(reason)")
            #expect(card.sentence == sentence, "\(reason)")
            // Whatever refused it, the way on is the same message again.
            #expect(card.button == FailureButton(title: "Send Again", action: .sendAgain), "\(reason)")
            #expect(card.dismiss == .edit && card.details?.text == "refused", "\(reason)")
            #expect(await rig.conversation(key)?.composer.draft == "", "\(reason)")
            #expect(await rig.conversation(key)?.failures.strip == nil, "\(reason)")
            rig.server.route("POST", "/chat", .stream(replyStream))
            try await rig.send(.sendAgain, to: key)
            try await rig.harness.until { _ in await rig.live(key)?.settles == 1 }
            #expect(rig.sentIDs == [id, id, id], "\(reason)")
        }
    }

    @Test func anUnsentMessageAtASpendCapFollowsWhenItCanGo() async throws {
        let refused =
            #"{"error":{"code":"guard","reason":"spend_cap","message":"refused","limitKind":"agent_cap","retryAt":"2026-11-03T09:20:00Z"}}"#
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .json(403, refused))])
        rig.server.route("POST", "/chat", once: true, gateway)
        try await rig.signIn(agents: 3)
        let key = try await rig.sendHi()
        try await rig.harness.until(advancing: 2) { _ in await rig.live(key)?.standing == true }
        let id = try #require(rig.sentIDs.first ?? nil)
        @Sendable func note() async -> String? {
            await rig.conversation(key)?.failures.turns[id]?.note?.replacingOccurrences(of: "\u{202F}", with: " ")
        }
        #expect(await note() == "It can run again from 9:20 AM, or as soon as you raise the cap.")
        try await rig.harness.until(advancing: 60) { _ in await note() == "It can run again now." }
        #expect(rig.clock.now >= Timestamp.parse("2026-11-03T09:20:00Z")!)
    }

    @Test func aBusyThreadIsReadAndTheMessageItHoldsIsNoLongerPending() async throws {
        // The first copy landed and its turn runs; the repeat raced it.
        let rig = ChatRig(
            baseRoutes(threads: oneThread) + [
                .init(method: "POST", path: "/chat", answer: refusal(409, code: "conflict", reason: "thread_busy", "a turn is running on the thread")),
                .init(method: "GET", path: "/events", answer: .stream([#"{"kind":"idle","status":"ok"}"#])),
            ])
        rig.server.route("POST", "/chat", once: true, gateway)
        try await rig.signIn(agents: 3)
        await rig.harness.send(.show(thread: "t1", scene: "s"))
        let key = try #require(await rig.harness.state.scenes["s"]?.current)
        try await rig.harness.until { _ in await rig.turns(key) == ["Hi", "Hello"] }
        try await rig.send(.draft("And the tomatoes?"), to: key)
        try await rig.send(.send, to: key)
        try await rig.harness.until { _ in rig.server.count("/chat") == 1 }
        let id = try #require(rig.sentIDs.first ?? nil)
        let held =
            #"{"head":10,"generation":"g","records":[{"id":"\#(id)","kind":"substrate.reamde.dev/llm/message","version":1,"createdAt":"2026-10-31T10:01:01Z","updatedAt":"2026-10-31T10:01:01Z","properties":{"role":"user","content":"And the tomatoes?","turn":2,"thread":{"ref":"substrate.reamde.dev/llm/thread/t1"}}}]}"#
        rig.server.route("GET", "/api/v1/records", query: "llm/message", .json(200, held))
        try await rig.harness.until(advancing: 2) { _ in await rig.live(key)?.settles == 1 }
        // The attach read the rows, and they hold the message: it is the
        // stored row, once, with no card.
        #expect(rig.server.count("/events") == 1)
        let screen = try #require(await rig.conversation(key))
        #expect(screen.turns.map(\.id) == [id] && screen.failures.turns.isEmpty && screen.failures.strip == nil)
        #expect(await rig.live(key)?.pending == nil)
        #expect(await rig.harness.state.unsent.isEmpty)
    }

    @Test func anIdThatNamesAnotherMessageIsSaidAndNeverAnsweredWithANewId() async throws {
        let taken = #"substrate: conflict: the messageId is taken: messageId \"x\" was sent with another text: send the message under a new id"#
        let rig = ChatRig(
            baseRoutes() + [.init(method: "POST", path: "/chat", answer: refusal(409, code: "conflict", reason: "message_id_taken", taken))])
        rig.server.route("POST", "/chat", once: true, gateway)
        try await rig.signIn(agents: 3)
        let key = try await rig.sendHi("Water the basil")
        try await rig.harness.until(advancing: 2) { _ in await rig.live(key)?.standing == true }
        let id = try #require(rig.sentIDs.first ?? nil)
        let card = try #require(await rig.conversation(key)?.failures.turns[id])
        #expect(card.sentence == "This message can't be sent again as it is." && card.tone == .bad)
        #expect(card.note == "Something went wrong in Substrate Chat. Edit the message to send it as a new one.")
        #expect(card.button == FailureButton(title: "Edit Message", action: .edit) && card.dismiss == nil)
        #expect(card.details?.label == "The server said" && card.details?.text.contains("the messageId is taken") == true)
        // Nothing was sent under another id, and nothing goes on its own.
        await rig.harness.advance(by: 60)
        #expect(rig.sentIDs == [id, id] && rig.repeatWaits == [1])
        // Edit Message: the text is the composer's, ahead of what was typed
        // since, and the message no longer stands.
        try await rig.send(.draft("and the mint"), to: key)
        try await rig.send(.takeBack, to: key)
        let screen = try #require(await rig.conversation(key))
        #expect(screen.composer.draft == "Water the basil\n\nand the mint" && screen.turns.isEmpty && screen.failures.turns.isEmpty)
        #expect(screen.composer.blocked == nil)
        #expect(await rig.harness.state.unsent.isEmpty)
        #expect(await rig.harness.state.drafts.values.contains("Water the basil\n\nand the mint"))
    }

    @Test func everyReasonARepeatCanMeetIsAnsweredBySendingAgain() {
        var context = FailurePresenter.Context()
        context.agent = "Moss"
        context.provider = "Anthropic"
        context.providerPage = "https://s.example.com/data/substrate.reamde.dev/llm/provider/anthropic"
        context.agentPage = "https://s.example.com/agents/moss"
        for reason in RefusalReason.allCases where reason != .nothingToContinue && reason != .messageIDTaken {
            let card = FailurePresenter.present(Failure(.message, .http(status: 409, code: "conflict", reason: reason.rawValue)), context)
            #expect(card.button == FailureButton(title: "Send Again", action: .sendAgain), "\(reason)")
            #expect(card.note != "Your message is in the box below.", "\(reason)")
        }
        // A conflict with no reason that does not name the field is a
        // refusal like any other: a server older than `turn_cap` answers a
        // full set of turns so.
        let cap = FailurePresenter.present(Failure(.message, .http(status: 409, code: "conflict", reason: nil), said: "4 chat turns are running"), context)
        #expect(cap.sentence == "The server turned your message down." && cap.button?.action == .sendAgain)
    }

    @Test func anIdTakenIsReadFromTheReasonAndFromTheWordsOnlyWhereThereIsNone() {
        let edit = FailureButton(title: "Edit Message", action: .edit)
        func card(_ reason: String?, _ said: String?) -> FailurePresentation {
            FailurePresenter.present(Failure(.message, .http(status: 409, code: "conflict", reason: reason), said: said))
        }
        // The server's reason, whatever its words.
        #expect(card("message_id_taken", "words that name no field").sentence == "This message can't be sent again as it is.")
        #expect(card("message_id_taken", nil).button == edit)
        // A server that names no reason: its words, read for the field.
        #expect(card(nil, "substrate: conflict: the messageId is taken").button == edit)
        // Another reason is that reason, whatever the words say.
        let cap = card("turn_cap", "messageId \"x\": 4 chat turns are running")
        #expect(cap.sentence == "Too many replies are being written at once." && cap.button?.action == .sendAgain)
        #expect(!FailurePresenter.takenID(Failure(.message, .http(status: 409, code: "conflict", reason: "a_new_reason"), said: "messageId")))
        // A first copy refused so wrote nothing: its text is back in the
        // box, and sending it from there is the person's new message.
        let first = FailurePresenter.present(Failure(.send, .http(status: 409, code: "conflict", reason: "message_id_taken"), said: "the messageId is taken"))
        #expect(first.sentence == "Your message wasn't sent." && first.note == "Your message is in the box below." && first.button?.action == .send)
    }
}

@Suite("A message pending when the app was killed", .timeLimit(.minutes(10)))
struct KilledMidSend {
    /// The app with "Water the basil" sent and no answer, as the device
    /// holds it when the process dies.
    private func killed() async throws -> (rig: ChatRig, id: String) {
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .stream(replyStream))])
        rig.server.hold("/chat")
        try await rig.signIn(agents: 3)
        _ = try await rig.sendHi("Water the basil")
        try await rig.harness.until { _ in rig.server.count("/chat") == 1 }
        let id = try #require(rig.sentIDs.first ?? nil)
        #expect(rig.unsentFile.contains(id))
        return (rig, id)
    }

    @Test func standsUnsentAtTheNextLaunchAndIsSentAgainUnderItsId() async throws {
        let (before, id) = try await killed()
        // No record has the id: the read by it answers 404.
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .stream(replyStream, holdAfter: 1))], base: before.base)
        try await rig.signIn(agents: 3)
        let key = try await rig.newChat()
        try await rig.harness.until { _ in await rig.live(key)?.standing == true }
        // Never sent again without a press, and never dropped.
        #expect(rig.server.count("/chat") == 0 && rig.server.count("/llm/message/\(id)") == 1)
        let screen = try #require(await rig.conversation(key))
        #expect(screen.turns.map(\.id) == [id] && screen.composer.draft == "")
        let card = try #require(screen.failures.turns[id])
        #expect(card.sentence == "No answer came back for your message.")
        #expect(card.note == "Substrate Chat closed while it was being sent.")
        #expect(card.button == FailureButton(title: "Send Again", action: .sendAgain) && card.dismiss == .edit)
        try await rig.send(.sendAgain, to: key)
        try await rig.harness.until { _ in await rig.live(key)?.thread == "t1" }
        #expect(rig.sentIDs == [id])
        #expect(rig.server.bodies("POST", "/chat") == before.server.bodies("POST", "/chat"))
        rig.server.route("GET", "/api/v1/records", query: "llm/message", .json(200, rows(user: id, text: "Water the basil")))
        rig.server.release()
        try await rig.harness.until { _ in await rig.live(key)?.settles == 1 }
        #expect(await rig.turns(key) == ["Water the basil", "Hello"])
        try await rig.harness.until(advancing: 1) { _ in !rig.unsentFile.contains(id) }
    }

    @Test func isTheStoredRowWhereTheServerHoldsItAndNothingIsSent() async throws {
        let (before, id) = try await killed()
        // The send landed before the kill: its record is there.
        let rig = ChatRig(
            baseRoutes() + [
                .init(method: "POST", path: "/chat", answer: .stream(replyStream)),
                .init(method: "GET", path: "/llm/message/\(id)", answer: .json(200, messageJSON(id, text: "Water the basil"))),
            ], base: before.base)
        rig.server.route("GET", "/api/v1/records", query: "llm/message", .json(200, rows(user: id, text: "Water the basil")))
        try await rig.signIn(agents: 3)
        let key = try await rig.newChat()
        try await rig.harness.until { _ in await rig.live(key)?.settles == 1 }
        // Bound to the thread the message opened: one chat, its rows read,
        // no card, and no request sent.
        #expect(rig.server.count("/chat") == 0)
        #expect(await rig.live(key)?.thread == "t1")
        #expect(await rig.conversation(key)?.turns.map(\.id) == [id, "m2"])
        #expect(await rig.conversation(key)?.failures == ScreenFailures())
        let state = await rig.harness.state
        #expect(state.unsent.isEmpty && state.conversations.count == 1 && state.key(of: "t1") == key)
    }

    @Test func aMessageKeptInBothFilesIsTheUnsentOneAndNoDraft() async throws {
        // The kill came between the two writes: unsent.json has the
        // message, drafts.json still has its text.
        let storage = ChatStorage(base: temporaryFolder("chat"))
        let lease = await storage.open(identity).value
        let message = UnsentMessage(id: "0195c1f2-7a3e-7b10-9c44-2f6d8e1a5b03", message: "Water the basil", agent: helper, thread: "t1", sentAt: Date())
        storage.save(drafts: ["t1": "Water the basil", "t2": "half a thought"], unsent: ["t1": message], lease, ticket: storage.draftsTicket())
        let app = ChatApp(storage: storage, preferences: MemoryPreferenceStore(), platform: .macos)
        var state = signedInState()
        state.disk = nil
        state = try app.apply(
            .init(
                .diskOpened(
                    .init(lease: lease, state: nil, drafts: storage.drafts(lease), unsent: storage.unsent(lease), preferences: ChatPreferences(), stale: []))),
            to: state)
        #expect(state.unsent == ["t1": message] && state.drafts == ["t2": "half a thought"])
        #expect(state.keptUnsent == [message.id])
        // The other way: Edit Message had put it back, with what was typed
        // since behind it, and the kill came before it left the unsent
        // messages. It is the draft, once, and nothing stands to be sent.
        var back = signedInState()
        back.disk = nil
        back = try app.apply(
            .init(
                .diskOpened(
                    .init(
                        lease: lease, state: nil, drafts: ["t1": "Water the basil\n\nand the mint"], unsent: ["t1": message],
                        preferences: ChatPreferences(), stale: []))), to: back)
        #expect(back.unsent.isEmpty && back.drafts == ["t1": "Water the basil\n\nand the mint"])
    }

    @Test func aSentTextIsNoDraftOnDiskOnceItsRequestIsOut() async throws {
        // On any server: the draft's own save waits out a pause, and a kill
        // inside it would bring the sent text back as a draft.
        for revision in [2, 3] {
            let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .stream(replyStream, holdAfter: 1))])
            try await rig.signIn(agents: revision)
            let key = try await rig.newChat()
            try await rig.send(.draft("Water the basil"), to: key)
            // Typed long enough ago to be saved.
            try await rig.harness.until(advancing: 1) { _ in rig.draftsFile.contains("Water the basil") }
            try await rig.send(.send, to: key)
            try await rig.harness.until { _ in rig.server.count("/chat") == 1 }
            // With no move of the clock: the write was not left to the pause.
            try await rig.harness.until { _ in !rig.draftsFile.contains("Water the basil") }
            rig.server.release()
        }
    }

    @Test func aKillBetweenTheTwoFilesLeavesTheTextInOneOfThemEitherWay() async throws {
        let base = temporaryFolder("chat")
        let storage = ChatStorage(base: base)
        let lease = await storage.open(identity).value
        let folder = base.appendingPathComponent(ChatStorage.hash(identity), isDirectory: true)
        let message = UnsentMessage(id: "a", message: "Water the basil", agent: helper, thread: "t1", sentAt: Date())
        // What the two files hold, read as a launch after a kill reads them.
        let held = { () -> Bool in
            let read = { (name: String) in (try? String(contentsOf: folder.appendingPathComponent(name), encoding: .utf8)) ?? "" }
            return read("drafts.json").contains("Water the basil") || read("unsent.json").contains("Water the basil")
        }
        let stops = Noted()
        let stop = { stops.note(held() ? "held" : "lost") }
        // Typed and saved as a draft; then sent: out of the drafts, into
        // the unsent messages.
        storage.save(drafts: ["t1": "Water the basil"], lease, ticket: storage.draftsTicket())
        storage.save(drafts: [:], unsent: ["t1": message], lease, ticket: storage.draftsTicket(), between: stop)
        #expect(storage.unsent(lease) == ["t1": message] && storage.drafts(lease).isEmpty)
        // Edit Message, or a refusal: out of the unsent messages, back into
        // the drafts.
        storage.save(drafts: ["t1": "Water the basil"], unsent: [:], lease, ticket: storage.draftsTicket(), between: stop)
        #expect(storage.unsent(lease).isEmpty && storage.drafts(lease) == ["t1": "Water the basil"])
        // One message sent as another is taken back, in one write.
        let other = UnsentMessage(id: "b", message: "And the mint", agent: helper, thread: "t2", sentAt: Date())
        storage.save(drafts: [:], unsent: ["t1": message], lease, ticket: storage.draftsTicket())
        storage.save(drafts: ["t1": "Water the basil"], unsent: ["t2": other], lease, ticket: storage.draftsTicket(), between: stop)
        #expect(storage.unsent(lease) == ["t2": other])
        // A stop after each file but the last, every time, and the text
        // was in one of the two at each.
        #expect(stops.notes.count == 4 && stops.notes.allSatisfy { $0 == "held" })
    }

    @Test func aNewChatGivesWayToAConversationOnItsThreadThatHoldsSomething() throws {
        let app = ChatApp(storage: ChatStorage(base: nil), preferences: MemoryPreferenceStore(), platform: .macos)
        var state = signedInState()
        let new = ChildKey("new")
        let open = ChildKey("open")
        let theirs = UnsentMessage(id: "b", message: "And the mint", agent: helper, thread: "t1", sentAt: Date())
        state.conversations[new] = .init(seed: .init(thread: nil, agent: helper, draft: "", listen: false), agent: helper, unsent: "a")
        // The thread the new chat's first copy opened, opened from the list
        // meanwhile, with a message of its own waiting on the server.
        state.conversations[open] = .init(
            seed: .init(thread: "t1", agent: helper, draft: "", listen: false), thread: "t1", agent: helper, owns: true, active: true, unsent: "b")
        state.unsent = ["new:new": UnsentMessage(id: "a", message: "Hi", agent: helper, thread: nil, sentAt: Date()), "t1": theirs]
        state.scenes["s"] = .init(current: new)
        // The new chat's repeat is answered at last: its `thread` event.
        var report = ChatAppStep.Report(
            thread: "t1", agent: helper, owns: true, active: true, streaming: true, outcomes: 0, name: "Helper", settles: 0, named: "t1",
            read: nil, draft: nil, sent: false, failure: nil)
        let after = try app.apply(.init(.conversation(new, report)), to: state)
        // The conversation already there stays, with what it holds, and the
        // new chat gives way to it.
        #expect(after.conversations[new] == nil && after.conversations[open] != nil)
        #expect(after.unsent == ["t1": theirs] && after.scenes["s"]?.current == open)
        // A draft the folder keeps for the thread is something held too.
        state.conversations[open] = .init(seed: .init(thread: "t1", agent: helper, draft: "", listen: false), thread: "t1", agent: helper)
        state.unsent["t1"] = nil
        state.drafts = ["t1": "half a thought", "new:new": "typed while it was out"]
        report.unsent = nil
        let drafted = try app.apply(.init(.conversation(new, report)), to: state)
        #expect(drafted.conversations[new] == nil && drafted.conversations[open] != nil)
        #expect(drafted.drafts == ["t1": "half a thought", "new:new": "typed while it was out"])
        // Where the one on the thread holds nothing, it is the one that
        // goes, and the new chat's draft is the thread's.
        state.drafts["t1"] = nil
        let plain = try app.apply(.init(.conversation(new, report)), to: state)
        #expect(plain.conversations[open] == nil && plain.conversations[new]?.thread == "t1" && plain.unsent.isEmpty)
        #expect(plain.drafts == ["t1": "typed while it was out"])
    }

    @Test func aNewChatThatTurnsOutToBeAThreadWithAKeptDraftKeepsBothTexts() async throws {
        // The folder keeps a draft for a thread no window has open.
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .fail(.timedOut))])
        try FileManager.default.createDirectory(at: rig.root, withIntermediateDirectories: true)
        try Data(#"{"t1":"an older thought"}"#.utf8).write(to: rig.root.appendingPathComponent("drafts.json"))
        try await rig.signIn(agents: 3)
        #expect(await rig.harness.state.drafts == ["t1": "an older thought"])
        // A new chat's first copy opens that thread and its answer is
        // lost; more is typed in the new chat while it stands.
        let key = try await rig.sendHi()
        try await rig.harness.until { _ in await rig.live(key)?.reconnecting == true }
        let id = try #require(rig.sentIDs.first ?? nil)
        try await rig.harness.until(advancing: 10) { _ in await rig.live(key)?.standing == true }
        try await rig.send(.draft("typed while it was out"), to: key)
        try await rig.harness.until(advancing: 1) { _ in await rig.harness.state.drafts.values.contains("typed while it was out") }
        rig.server.route("GET", "/api/v1/records", query: "llm/thread", .json(200, oneThread))
        rig.server.route("GET", "/api/v1/records", query: "llm/message", .json(200, rows(user: id)))
        await rig.harness.send(.refresh)
        try await rig.harness.until(advancing: 1) { _ in await rig.live(key)?.thread == "t1" }
        // Both texts, the newer above the older: in the composer, in what
        // the list keeps for the thread, and in the folder.
        let both = "typed while it was out\n\nan older thought"
        try await rig.harness.until { _ in await rig.live(key)?.draft == both }
        #expect(await rig.conversation(key)?.composer.draft == both)
        try await rig.harness.until { _ in await rig.harness.state.drafts == ["t1": both] }
        try await rig.harness.until(advancing: 1) { _ in rig.draftsFile.contains("typed while it was out") && rig.draftsFile.contains("an older thought") }
        #expect(await rig.harness.state.conversations[key]?.draftFound == nil)
        // What is typed from here is the composer's word, and the older
        // text goes only if the person takes it out.
        try await rig.send(.draft(both + " and more"), to: key)
        try await rig.harness.until(advancing: 1) { _ in await rig.harness.state.drafts == ["t1": both + " and more"] }
    }

    @Test func aKeptDraftIsNotLostToAFieldThatHoldsOtherThanWasHeard() async throws {
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .fail(.timedOut))])
        try FileManager.default.createDirectory(at: rig.root, withIntermediateDirectories: true)
        try Data(#"{"t1":"an older thought"}"#.utf8).write(to: rig.root.appendingPathComponent("drafts.json"))
        try await rig.signIn(agents: 3)
        let key = try await rig.sendHi()
        try await rig.harness.until { _ in await rig.live(key)?.reconnecting == true }
        let id = try #require(rig.sentIDs.first ?? nil)
        try await rig.harness.until(advancing: 10) { _ in await rig.live(key)?.standing == true }
        // The conversation heard "first", and the field holds "second",
        // typed over it and not said yet.
        var field = TypedField()
        try await rig.settle(&field, key)
        field.hold("first")
        try await rig.send(#require(field.reports.say()), to: key)
        field.hold("second")
        rig.server.route("GET", "/api/v1/records", query: "llm/thread", .json(200, oneThread))
        rig.server.route("GET", "/api/v1/records", query: "llm/message", .json(200, rows(user: id)))
        await rig.harness.send(.refresh)
        try await rig.harness.until(advancing: 1) { _ in await rig.live(key)?.thread == "t1" }
        try await rig.harness.until { _ in await rig.live(key)?.draft == "first\n\nan older thought" }
        // The field keeps "second" over the rewrite, and takes the older
        // text under it: neither is dropped.
        try await rig.settle(&field, key)
        #expect(field.text == "second\n\nan older thought")
        #expect(await rig.live(key)?.draft == "second\n\nan older thought")
        try await rig.harness.until { _ in await rig.harness.state.drafts == ["t1": "second\n\nan older thought"] }
        try await rig.harness.until(advancing: 1) { _ in rig.draftsFile.contains("second") && rig.draftsFile.contains("an older thought") }
        // Taken out by the person, the older text stays out.
        field.hold("second")
        try await rig.send(#require(field.reports.say()), to: key)
        try await rig.settle(&field, key)
        field.hold("second thoughts")
        try await rig.send(#require(field.reports.say()), to: key)
        try await rig.settle(&field, key)
        #expect(field.text == "second thoughts")
        try await rig.harness.until(advancing: 1) { _ in await rig.harness.state.drafts == ["t1": "second thoughts"] }
    }

    @Test func aNewChatWithNothingTypedTakesTheThreadsKeptDraftIntoItsComposer() throws {
        let app = ChatApp(storage: ChatStorage(base: nil), preferences: MemoryPreferenceStore(), platform: .macos)
        var state = signedInState()
        let new = ChildKey("new")
        state.conversations[new] = .init(seed: .init(thread: nil, agent: helper, draft: "", listen: false), agent: helper, unsent: "a")
        state.unsent = ["new:new": UnsentMessage(id: "a", message: "Hi", agent: helper, thread: nil, sentAt: Date())]
        state.drafts = ["t1": "an older thought"]
        var report = ChatAppStep.Report(
            thread: "t1", agent: helper, owns: true, active: true, streaming: true, outcomes: 0, name: "Helper", settles: 0, named: "t1",
            read: nil, draft: nil, sent: false, failure: nil)
        var after = try app.apply(.init(.conversation(new, report)), to: state)
        // The thread's draft stays, and the conversation is told of it.
        #expect(after.drafts == ["t1": "an older thought"] && after.conversations[new]?.draftFound == "an older thought")
        #expect(app.children(in: after)[new]?.draftFound == "an older thought")
        // A word of the composer's draft from before it took the older
        // text does not drop it.
        report.named = nil
        report.draft = "typed since"
        after = try app.apply(.init(.conversation(new, report)), to: after)
        #expect(after.drafts == ["t1": "typed since\n\nan older thought"] && after.conversations[new]?.draftFound == "an older thought")
        // The conversation's own word with both ends it.
        report.draft = "typed since\n\nan older thought"
        report.gaveBack = true
        after = try app.apply(.init(.conversation(new, report)), to: after)
        #expect(after.drafts == ["t1": "typed since\n\nan older thought"] && after.conversations[new]?.draftFound == nil)
    }

    @Test func aTextPutBackIntoTheComposerIsOnDiskAtOnce() async throws {
        // A refusal hands the text back. It was sent, so the folder's
        // draft of it is gone: until it is written again it is nowhere.
        for revision in [2, 3] {
            let rig = ChatRig(
                baseRoutes() + [
                    .init(method: "POST", path: "/chat", answer: refusal(409, code: "conflict", reason: "thread_busy", "a turn is running on the thread"))
                ])
            try await rig.signIn(agents: revision)
            let key = try await rig.sendHi("Water the basil")
            try await rig.harness.until { _ in await rig.strip(key) != nil }
            // With no move of the clock: not left to the draft's pause.
            // And out of the unsent messages after, never before.
            try await rig.harness.until { _ in rig.draftsFile.contains("Water the basil") && !rig.unsentFile.contains("Water the basil") }
        }
    }

    @Test func aMessageStandingInAChatThatIsGoneIsTheComposersAndTheLists() throws {
        let app = ChatApp(storage: ChatStorage(base: nil), preferences: MemoryPreferenceStore(), platform: .macos)
        let key = ChildKey("k")
        let conversation = Conversation(
            key: key, seed: .init(thread: "t1", agent: helper, draft: "", listen: false), facts: nil, online: true, keyless: nil, newestTurn: nil,
            visible: true, pollNudge: 0, resumeNudge: 0, sendsIDs: true)
        var state = conversation.initialState
        state.pending = UnsentMessage(id: "a", message: "Water the basil", agent: helper, thread: "t1", sentAt: Date())
        state.unsentFailure = Failure(.message, .timeout)
        state.draft = "and the mint"
        // The chat was deleted elsewhere: a read of it finds no thread.
        let event = Conversation.Event(.handedOver(thread: nil, rows: []))
        let gone = try conversation.apply(event, to: state)
        #expect(gone.deleted && gone.pending == nil && gone.draft == "Water the basil\n\nand the mint")
        // And the list keeps it, so it outlives the window and the launch.
        guard case let .conversation(_, report)? = app.event(fromChild: key, event, after: gone)?.step else {
            Issue.record("the list is not told")
            return
        }
        #expect(report.draft == "Water the basil\n\nand the mint" && report.gaveBack && report.unsent == nil)
    }

    @Test func aWriteTheFolderRefusesIsReportedAndLeavesTheDraftsAsTheyWere() async throws {
        let base = temporaryFolder("chat")
        let storage = ChatStorage(base: base)
        let lease = await storage.open(identity).value
        let folder = base.appendingPathComponent(ChatStorage.hash(identity), isDirectory: true)
        let message = UnsentMessage(id: "a", message: "Water the basil", agent: helper, thread: "t1", sentAt: Date())
        #expect(storage.save(drafts: ["t1": "Water the basil"], lease) == .written)
        let blocked = folder.appendingPathComponent("unsent.json")
        try FileManager.default.createDirectory(at: blocked.appendingPathComponent("x"), withIntermediateDirectories: true)
        // The send's write: the message into the unsent messages, its text
        // out of the drafts. The folder refuses the first file.
        guard case .failed = storage.save(drafts: [:], unsent: ["t1": message], lease) else {
            Issue.record("a write the folder refused was not reported")
            return
        }
        #expect(storage.drafts(lease) == ["t1": "Water the basil"])
        // Written again once it can be.
        try FileManager.default.removeItem(at: blocked)
        #expect(storage.save(drafts: [:], unsent: ["t1": message], lease) == .written)
        #expect(storage.unsent(lease) == ["t1": message] && storage.drafts(lease).isEmpty)
    }

    @Test func aLaterWriteThatFailedDoesNotLetAnEarlierOneTakeAMessageOutOfBothFiles() async throws {
        let base = temporaryFolder("chat")
        let storage = ChatStorage(base: base)
        let lease = await storage.open(identity).value
        let folder = base.appendingPathComponent(ChatStorage.hash(identity), isDirectory: true)
        let message = UnsentMessage(id: "a", message: "Water the basil", agent: helper, thread: "t1", sentAt: Date())
        #expect(storage.save(drafts: [:], unsent: ["t1": message], lease) == .written)
        // Edit Message's write (the text into the drafts, out of the unsent
        // messages) is asked for, then a write of the drafts alone for
        // what was typed after it. The later one runs first, and fails.
        let edit = storage.draftsTicket()
        let typed = storage.draftsTicket()
        let blocked = folder.appendingPathComponent("drafts.json")
        try? FileManager.default.removeItem(at: blocked)
        try FileManager.default.createDirectory(at: blocked.appendingPathComponent("x"), withIntermediateDirectories: true)
        guard case .failed = storage.save(drafts: ["t1": "Water the basil and the mint"], lease, ticket: typed) else {
            Issue.record("a write the folder refused was not reported")
            return
        }
        try FileManager.default.removeItem(at: blocked)
        // The earlier one then writes its own drafts before it takes the
        // message out: the text is in the folder either way.
        #expect(storage.save(drafts: ["t1": "Water the basil"], unsent: [:], lease, ticket: edit) == .written)
        #expect(storage.drafts(lease) == ["t1": "Water the basil"] && storage.unsent(lease).isEmpty)
    }

    @Test func aFolderThatNeverOpenedIsAWriteThatFailedAndAPreviewsIsNot() async throws {
        // A file stands where the repository's folder goes.
        let base = temporaryFolder("chat")
        try FileManager.default.createDirectory(at: base, withIntermediateDirectories: true)
        try Data("x".utf8).write(to: base.appendingPathComponent(ChatStorage.hash(identity)))
        let storage = ChatStorage(base: base)
        let lease = await storage.open(identity).value
        let message = UnsentMessage(id: "a", message: "Water the basil", agent: helper, thread: "t1", sentAt: Date())
        #expect(storage.save(drafts: [:], unsent: ["t1": message], lease) == .failed("Substrate Chat could not open its folder on this device."))
        // With no base there is no folder to open, and nothing to say.
        let preview = ChatStorage(base: nil)
        let none = await preview.open(identity).value
        #expect(preview.save(drafts: [:], unsent: ["t1": message], none) == .written)
    }

    @Test func aLaterWriteOfTheDraftsAloneDoesNotKeepAMessageOutOfTheFolder() async throws {
        let storage = ChatStorage(base: temporaryFolder("chat"))
        let lease = await storage.open(identity).value
        let message = UnsentMessage(id: "a", message: "Water the basil", agent: helper, thread: "t1", sentAt: Date())
        // The send's write was asked for first and the drafts' own after
        // it, and the later one came to run first.
        let sends = storage.draftsTicket()
        let drafts = storage.draftsTicket()
        #expect(storage.save(drafts: ["t2": "typed after the send"], lease, ticket: drafts) == .written)
        #expect(storage.save(drafts: ["t2": "typed"], unsent: ["t1": message], lease, ticket: sends) == .written)
        // The message is in the folder, and the newer drafts stay.
        #expect(storage.unsent(lease) == ["t1": message] && storage.drafts(lease) == ["t2": "typed after the send"])
        // An older write of the unsent messages after a newer one is not
        // made at all.
        let older = storage.draftsTicket()
        let newer = storage.draftsTicket()
        #expect(storage.save(drafts: [:], unsent: [:], lease, ticket: newer) == .written)
        #expect(storage.save(drafts: [:], unsent: ["t1": message], lease, ticket: older) == .passed)
        #expect(storage.unsent(lease).isEmpty)
    }

    @Test func aWriteAskedForEarlierNeverLandsOverALaterOne() async throws {
        let storage = ChatStorage(base: temporaryFolder("chat"))
        let lease = await storage.open(identity).value
        // The draft's coalesced save was asked for first and waits; the
        // send's write lands meanwhile, with the draft cleared.
        let waiting = storage.draftsTicket()
        let sent = storage.draftsTicket()
        let message = UnsentMessage(id: "a", message: "Hi", agent: helper, thread: "t1", sentAt: Date())
        storage.save(drafts: [:], unsent: ["t1": message], lease, ticket: sent)
        storage.save(drafts: ["t1": "Hi"], lease, ticket: waiting)
        #expect(storage.drafts(lease).isEmpty && storage.unsent(lease) == ["t1": message])
        // A later save of the drafts alone leaves the unsent messages.
        storage.save(drafts: ["t1": "more"], lease, ticket: storage.draftsTicket())
        #expect(storage.drafts(lease) == ["t1": "more"] && storage.unsent(lease) == ["t1": message])
    }
}

/// What a watcher noted, in order.
private final class Noted: @unchecked Sendable {
    private let lock = NSLock()
    private var kept: [String] = []

    func note(_ text: String) { lock.withLock { kept.append(text) } }
    var notes: [String] { lock.withLock { kept } }
}

extension ChatRig {
    /// A new chat that is a conversation of an embedding app's own, and
    /// its key.
    fileprivate func newChat(as opening: String, _ scene: String = "s") async throws -> ChildKey {
        await harness.send(.newChatAs(opening: opening, agent: helper, scene: scene))
        return try #require(await harness.state.scenes[scene]?.current)
    }

    /// What the `/chat` requests said the message is about, in order.
    fileprivate var sentContexts: [[String]] {
        server.bodies("POST", "/chat").map { body in JSONValue.parse(body)?["context"]?.array?.compactMap(\.string) ?? [] }
    }
}

/// An app that shows a chat keeps conversations of its own: one for a day,
/// one for each of its things. Its opening message goes under an id the
/// app chose, by which any device finds the thread, and what the
/// conversation is shown beside goes with what is sent in it.
@Suite("A conversation of an embedding app's own", .timeLimit(.minutes(10)))
struct ConversationsOfAnApp {
    private let opening = "today:day:2026-11-25"

    @Test func itsOpeningMessageGoesUnderTheAppsIdAndTheNextUnderOneOfItsOwn() async throws {
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .stream(replyStream, holdAfter: 1))])
        try await rig.signIn(agents: 3)
        let key = try await rig.newChat(as: opening)
        try await rig.send(.draft("Hi"), to: key)
        try await rig.send(.send, to: key)
        try await rig.harness.until { _ in await rig.live(key)?.thread == "t1" }
        #expect(rig.sentIDs == [opening])
        // The bubble is the row the server writes under that id.
        #expect(await rig.conversation(key)?.turns.first?.id == opening)
        rig.server.route("GET", "/api/v1/records", query: "llm/message", .json(200, rows(user: opening)))
        rig.server.release()
        try await rig.harness.until { _ in await rig.live(key)?.settles == 1 }
        // The thread is open: what is sent next is a message like any other.
        try await rig.send(.draft("And the mint"), to: key)
        try await rig.send(.send, to: key)
        try await rig.harness.until { _ in rig.sentIDs.count == 2 }
        let second = try #require(rig.sentIDs.last ?? nil)
        #expect(second != opening && UUID(uuidString: second) != nil)
    }

    @Test func anOpeningTheServerSaysIsAnotherMessagesIsNotSentUnderTwice() async throws {
        let taken = #"substrate: conflict: the messageId is taken: messageId \"x\" was sent with another text: send the message under a new id"#
        let rig = ChatRig(
            baseRoutes() + [.init(method: "POST", path: "/chat", answer: refusal(409, code: "conflict", reason: "message_id_taken", taken))])
        // The first copy's answer is lost on the way, as when another
        // device's message took the id a moment before.
        rig.server.route("POST", "/chat", once: true, gateway)
        try await rig.signIn(agents: 3)
        let key = try await rig.newChat(as: opening)
        try await rig.send(.draft("Water the basil"), to: key)
        try await rig.send(.send, to: key)
        try await rig.harness.until(advancing: 2) { _ in await rig.live(key)?.standing == true }
        #expect(rig.sentIDs == [opening, opening])
        #expect(await rig.live(key)?.openingTaken == true)
        // Edit Message, and sent again: under an id of its own, so the
        // message is never held back by an opening somebody else used.
        try await rig.send(.takeBack, to: key)
        rig.server.route("POST", "/chat", .stream(replyStream, holdAfter: 1))
        try await rig.send(.send, to: key)
        try await rig.harness.until { _ in rig.sentIDs.count == 3 }
        let second = try #require(rig.sentIDs.last ?? nil)
        #expect(second != opening && UUID(uuidString: second) != nil)
    }

    @Test func theNewChatOfAnOpeningIsComeBackToWithWhatWasTypedAndIsNotTheNewChat() async throws {
        let rig = ChatRig()
        try await rig.signIn(agents: 3)
        let key = try await rig.newChat(as: opening, "day")
        try await rig.send(.draft("half a thought"), to: key)
        // Another conversation of the app's own is another chat.
        let other = try await rig.newChat(as: "today:task:q4", "task")
        #expect(other != key)
        await rig.harness.send(.sceneGone(scene: "task"))
        // Opened again while its window still shows it elsewhere, or after:
        // the same conversation, never a second one for the same opening.
        let again = try await rig.newChat(as: opening, "day2")
        #expect(again == key)
        #expect(await rig.live(again)?.draft == "half a thought")
        #expect(await rig.harness.state.conversations[key]?.seed.opening == opening)
    }

    @Test func theRecordsItIsAboutGoWithEveryMessageFromTheComposer() async throws {
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .stream(replyStream, holdAfter: 1))])
        try await rig.signIn(agents: 3)
        let key = try await rig.newChat()
        let task = RecordReference(kind: "ada.example.com/tasks/task", id: "q4")
        try await rig.send(.about([task]), to: key)
        try await rig.send(.draft("Hi"), to: key)
        try await rig.send(.send, to: key)
        try await rig.harness.until { _ in await rig.live(key)?.thread == "t1" }
        #expect(rig.sentContexts == [["ada.example.com/tasks/task/q4"]])
        let id = try #require(rig.sentIDs.first ?? nil)
        rig.server.route("GET", "/api/v1/records", query: "llm/message", .json(200, rows(user: id)))
        rig.server.release()
        try await rig.harness.until { _ in await rig.live(key)?.settles == 1 }
        // It stands for the conversation, not for one message.
        try await rig.send(.draft("And when is it due?"), to: key)
        try await rig.send(.send, to: key)
        try await rig.harness.until { _ in rig.sentContexts.count == 2 }
        #expect(rig.sentContexts.last == ["ada.example.com/tasks/task/q4"])
        // Until the app says it is about nothing.
        #expect(await rig.live(key)?.about == [task])
        try await rig.send(.about([]), to: key)
        #expect(await rig.live(key)?.about == [])
    }

    @Test func aMessageWithNothingItIsAboutNamesNoContext() async throws {
        let rig = ChatRig(baseRoutes() + [.init(method: "POST", path: "/chat", answer: .stream(replyStream, holdAfter: 1))])
        try await rig.signIn(agents: 3)
        _ = try await rig.sendHi()
        try await rig.harness.until { _ in rig.server.count("/chat") == 1 }
        #expect(JSONValue.parse(try #require(rig.server.body("POST", "/chat")))?["context"] == nil)
    }
}
