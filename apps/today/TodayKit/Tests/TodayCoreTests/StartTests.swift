import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateScreens
import SubstrateTesting
import Testing

@testable import TodayCore

#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

// Where each thing starts (proposal 111), below the send: the records as
// values, where a reply goes, a function call and its failures, the first
// step, the brief, who has a task and what was sent. The send itself is in
// SendTests.swift.

private let slack = "providers.substrate.reamde.dev/slack"
private let messageKind = "\(slack)/message"
private let conversationKind = "\(slack)/conversation"

/// The engine over the invented day with proposal 111's records, at a moment.
private func engine(_ clock: String = "11:30", edit: @escaping (inout TodayApp.State) -> Void = { _ in }) -> DayEngine {
    let state = TodayFixtures.state(at: clock) { state in
        TodayFixtures.starts(&state)
        edit(&state)
    }
    return DayEngine(TodayPresenter.day(state, now: TodayFixtures.at(clock), calendar: TodayFixtures.calendar))
}

/// A task of the invented day, which a test names by an id it holds.
private func task(_ engine: DayEngine, _ id: String) -> TaskItem { engine.day.task(id)! }

private func set(_ state: inout TodayApp.State, _ kind: String, _ id: String, _ properties: [String: JSONValue]) {
    let key = RecordFold.key(kind, id)
    var record = state.linked.records[key] ?? Record(id: id, kind: kind, properties: [:], version: 1)
    for (name, value) in properties { record.properties[name] = value == .null ? nil : value }
    state.linked.records[key] = record
}

@Suite("The records of where a thing starts")
struct StartRecordTests {
    @Test func anAdviceReadsWhatTodayEightAddsAndOneWithoutItStillReads() throws {
        let advice = try #require(engine().day.advice["s-pilot"])
        #expect(advice.step == .answer && advice.question == "Which build goes to the pilot: 4.2, or the nightly?")
        #expect(advice.asker == "Lena Fischer" && advice.askedAt == TodayFixtures.at("18:55", day: -1))
        #expect(
            advice.facts == [
                Advice.Fact(record: TodayFixtures.said("m-s-pilot-soak"), quote: "4.2 passed the soak test on Tuesday. The nightly has not been through it.")
            ])
        #expect(advice.holder == nil && advice.brief == nil)
        let held = try #require(engine().day.advice["s-capacity"])
        #expect(held.holder == .person && held.holderName == "Andrei Popa" && held.holderSince == TodayFixtures.at("10:12", day: -1))
        #expect(held.holderFrom == TodayFixtures.said("m-s-capacity-ask") && held.holderQuote?.hasPrefix("Andrei, can you send") == true)
        // An advice of today 7 holds none of it, and reads as it did.
        let old = try #require(engine().day.advice["p-kenji"])
        #expect(old.step == nil && old.facts.isEmpty && old.holder == nil && old.asker == nil && old.verdict == .show)
    }

    @Test func whatIsOfAnotherShapeReadsAsAbsent() throws {
        let record = Record(
            id: "x", kind: TodayKinds.advice,
            properties: [
                "task": .string("\(TodayKinds.task)/x"), "verdict": "show", "step": "telephone", "question": ["a": 1], "brief": "  ", "holder": "committee",
                "facts": [["record": "not a path", "quote": "a"], ["record": .string(TodayFixtures.said("m1")), "quote": ""], "loose"],
                "askedAt": "yesterday", "holderSince": true,
            ])
        let advice = try #require(Advice(record))
        #expect(advice.step == nil && advice.question == nil && advice.brief == nil && advice.holder == nil && advice.facts.isEmpty)
        #expect(advice.askedAt == nil && advice.holderSince == nil)
        // Never more than three facts.
        let many = Record(
            id: "y", kind: TodayKinds.advice,
            properties: [
                "task": .string("\(TodayKinds.task)/y"), "verdict": "show",
                "facts": .array((1 ... 5).map { ["record": .string(TodayFixtures.said("m\($0)")), "quote": .string("line \($0)")] }),
            ])
        #expect(Advice(many)?.facts.map(\.quote) == ["line 1", "line 2", "line 3"])
    }

    @Test func aSessionReadsTolerantly() throws {
        let sessions = engine().day.starts.sessions
        let running = try #require(sessions.first { $0.id == "studio-a1" })
        #expect(running.state == .running && running.tool == "Claude Code" && running.host == "studio" && running.project == "app")
        #expect(running.links == ["https://github.com/example/app/pull/212/files"] && running.holds && !running.needsOwner)
        let waiting = try #require(sessions.first { $0.id == "studio-b2" })
        #expect(waiting.state == .waiting && waiting.needsOwner && waiting.holds && waiting.question?.hasPrefix("Should the old table") == true)
        // Ended with no look since it last did anything: it needs the owner. Looked at since: it does not.
        #expect(sessions.first { $0.id == "studio-c3" }?.needsOwner == true && sessions.first { $0.id == "studio-d4" }?.needsOwner == false)
        // A state this build does not know runs; an address that is no web address is none; one link where several are meant is one.
        let odd = try #require(
            AgentSession(
                Record(
                    id: "h-1", kind: TodayKinds.session,
                    properties: ["state": "dreaming", "url": "file:///etc/passwd", "links": "https://example.com/a", "lastLine": 3])))
        #expect(odd.state == .running && odd.url == nil && odd.links == ["https://example.com/a"] && odd.name == "Untitled session" && odd.lastLine == nil)
        #expect(AgentSession(Record(id: "t", kind: TodayKinds.task, properties: [:])) == nil)
    }

    @Test func aReceiptReadsTolerantlyAndAStateItDoesNotKnowIsInDoubt() throws {
        let sent = try #require(engine("12:00").day.starts.receipts.first { $0.id == "r-thanks" })
        // Before it was sent there is none, and its task is open.
        #expect(engine("11:30").day.starts.receipts.isEmpty && engine("11:30").day.task("s-thanks")?.isOpen == true)
        #expect(sent.state == .sent && sent.task == "s-thanks" && sent.to == "To Lena, direct message" && sent.at == TodayFixtures.at("11:43"))
        #expect(sent.provider == slack && sent.channel == "D0LENA" && sent.thread == nil && sent.url?.hasPrefix("https://example.slack.com/") == true)
        #expect(sent.ts == TodayFixtures.slackTS("11:43", 200) && sent.approved == "send")
        let odd = try #require(Receipt(Record(id: "r", kind: TodayKinds.receipt, properties: ["state": "teleported", "text": "hello"])))
        #expect(odd.state == .unknown && odd.task == nil && odd.text == "hello" && odd.url == nil)
        #expect(Receipt(Record(id: "r", kind: TodayKinds.receipt, properties: [:]))?.state == .unknown)
    }

    @Test func aMessageIsAReceiptsOwnByItsWordsItsWriterAndItsPlaceInTheThread() throws {
        // Sent after the message of 11:20, which is where the thread ended before it went.
        func kept(_ text: String, after: String? = TodayFixtures.slackTS("11:20"), at clock: String = "11:30") throws -> Receipt {
            var target: JSONObject = ["provider": .string(slack), "channel": "D0LENA"]
            if let after { target["after"] = .string(after) }
            return try #require(
                Receipt(
                    Record(
                        id: "r", kind: TodayKinds.receipt,
                        properties: ["text": .string(text), "state": "unknown", "target": .object(target), "at": TodayFixtures.ts(clock)])))
        }
        func message(_ text: String, mine: Bool = true, at clock: String = "11:30", _ serial: Int = 100) -> ThreadMessage {
            ThreadMessage(ts: TodayFixtures.slackTS(clock, serial), at: TodayFixtures.at(clock), name: "You", mine: mine, text: text)
        }
        let receipt = try kept("See https://example.com/a & tell me 👍 <now>")
        #expect(receipt.after == TodayFixtures.slackTS("11:20") && receipt.looks)
        // As a chat stores it: the address in brackets, the entities, the picture by its name.
        #expect(receipt.isMine(message("See <https://example.com/a> &amp; tell me :+1: &lt;now&gt;")))
        #expect(receipt.isMine(message("See  https://example.com/a &  tell me <now>")))
        // Someone else's, or other words: not it.
        #expect(!receipt.isMine(message("See https://example.com/a & tell me <now>", mine: false)))
        #expect(!receipt.isMine(message("See https://example.com/b & tell me <now>")))
        // The same words from before the send are not it, however shortly before: he typed "Yes" in the chat
        // app, then sent "Yes" from here, and only the second is this receipt's.
        let yes = try kept("Yes")
        #expect(!yes.isMine(message("Yes", at: "11:19")) && !yes.isMine(message("Yes", at: "11:20")), "before it, and the very message it went after")
        #expect(yes.isMine(message("Yes", at: "11:20", 200)), "strictly after, by the provider's own order")
        // The device's clock is not read. One five minutes ahead of the provider still finds its message, and one
        // five minutes behind does not take an earlier message for it.
        #expect(try kept("Yes", at: "11:35").isMine(message("Yes", at: "11:30")))
        #expect(try !kept("Yes", at: "11:14").isMine(message("Yes", at: "11:19")))
        // Ids are compared as numbers: a message of ten digits is after one of nine.
        #expect(
            try kept("Yes", after: "999999999.000100").isMine(ThreadMessage(ts: "1000000000.000100", at: .distantPast, name: "You", mine: true, text: "Yes")))
        // A receipt that does not say what it went after cannot be looked for: nothing is its own.
        let loose = try kept("Yes", after: nil)
        #expect(!loose.looks && !loose.isMine(message("Yes")))
        // Pictures alone: every such reply would compare as empty, so these are compared as they stand.
        let thumb = try kept("👍")
        #expect(thumb.isMine(message("👍")) && !thumb.isMine(message("🎉")) && !thumb.isMine(message(":+1:")) && !thumb.isMine(message("Yes")))
        // Any message of the owner's after the same message may be it, whatever its words: what a provider gives
        // back is not always what was typed. It is said to be so, and is no miss.
        #expect(thumb.mayBeMine(message(":+1:")) && thumb.mayBeMine(message("🎉")) && thumb.mayBeMine(message("Yes")) && yes.mayBeMine(message(":+1:")))
        #expect(!thumb.mayBeMine(message(":+1:", mine: false)) && !thumb.mayBeMine(message(":+1:", at: "11:19")))
        #expect(!yes.mayBeMine(message("Yes", at: "11:20")) && !loose.mayBeMine(message("Yes")), "not the message it went after, nor with none")
        // A message is the receipt's by its text as it reads or as the provider holds it. A link written with a
        // label reads as the label alone, and a tag as a name: only the raw text is then the typed one.
        let linked = try kept("See <https://example.com/soak|the soak run> & tell <@U0TOMAS>.")
        var read = message("See the soak run & tell @Tomas Berg.")
        #expect(!linked.isMine(read), "as it reads, it is other words")
        read.raw = "See <https://example.com/soak|the soak run> &amp; tell <@U0TOMAS>."
        #expect(linked.isMine(read), "as the provider holds it, it is the reply")
        // And by the text as it reads where the raw one is not the typed: an address the provider linked itself.
        let bare = try kept("The run is at example.com/soak, see there.")
        var auto = message("The run is at example.com/soak, see there.")
        auto.raw = "The run is at <http://example.com/soak|example.com/soak>, see there."
        #expect(bare.isMine(auto))
        // A raw text that is other words does not make it so.
        read.raw = "See you tomorrow."
        #expect(!linked.isMine(read))
        // With words beside the picture, the words decide.
        #expect(try kept("Yes 👍").isMine(message("Yes :+1:")))
        #expect(Receipt.comparable("a < b") == "a < b" && Receipt.comparable("<@U123> hi") == "<@U123> hi")
    }

    @Test func thePreferenceHoldsTheRecipeAndWhereASessionStarts() {
        let preference = engine().day.preference
        #expect(preference.recipe == "Work in a new worktree. Open a pull request, and do not merge it.")
        #expect(preference.sessionStart == "https://agents.example.com/new?prompt={prompt}")
        let bare = engine { set(&$0, TodayKinds.preference, TodayKinds.preferenceID, ["recipe": .null, "sessionStart": .null]) }.day.preference
        #expect(bare.recipe.isEmpty && bare.sessionStart == nil)
    }

    @Test func aServerWithoutTheNewKindsDrawsTheDayAsBefore() async throws {
        // Today 7: no receipts, no sessions, no functions found, corrections that take no "withme".
        var discovery = TodayFixtures.discovery
        discovery.present.removeAll { $0 == TodayKinds.receipt || $0 == TodayKinds.session }
        #expect(!discovery.linked.contains(TodayKinds.receipt) && !discovery.linked.contains(TodayKinds.session))
        #expect(discovery.functions == nil && discovery.correctionWithMe == nil)
        let old: (inout TodayApp.State) -> Void = { state in
            state.discovery = discovery
            for (key, record) in state.linked.records where record.kind == TodayKinds.receipt || record.kind == TodayKinds.session {
                state.linked.records[key] = nil
            }
        }
        let engine = engine(edit: old)
        let pilot = task(engine, "s-pilot")
        // A reply has where it goes, and cannot be sent from here: its words are copied.
        #expect(engine.replyTarget(pilot)?.words == "To Lena, direct message" && engine.sendTarget(pilot) == nil)
        let card = try #require(engine.reply(pilot))
        #expect(card.send == nil && card.goes == nil && card.since == nil && card.copy?.button.title == "Copy and open")
        #expect(engine.firstStep(pilot)?.kind == .answer && engine.firstStep(task(engine, "s-checklist"))?.kind == .open)
        #expect(engine.sentToday == nil && engine.sessionsBack.isEmpty && engine.notWithYou.sessions.isEmpty)
        // Someone has a task by its advice alone, and it cannot be taken back where the answer cannot be kept.
        #expect(engine.notWithYou.waiting.map(\.id) == ["s-capacity"] && engine.notWithYou.waiting[0].give == nil)
        // Send is refused in words and nothing is asked of the device; "Give it to me" writes nothing.
        let harness = ControllerHarness(TodayFixtures.app, environment: startEnvironment("11:30"), performsEffects: false)
        await startLoad(harness, "11:30", edit: old)
        await harness.send(.start(.send(task: "s-pilot", text: "4.2.")))
        await harness.send(.start(.giveToMe(task: "s-capacity")))
        #expect(await harness.state.starts.replies["s-pilot"]?.notice == "This cannot be sent from here. Copy it and open the place.")
        #expect(harness.effects.allSatisfy { if case .start(.saveKept) = $0 { true } else { false } })
        // The day itself still draws.
        #expect(
            TodayFixtures.present(
                TodayFixtures.state(
                    at: "11:30",
                    edit: {
                        TodayFixtures.starts(&$0)
                        old(&$0)
                    }), at: "11:30"
            ).pane.items.count > 3)
    }
}

@Suite("Where a reply goes")
struct ReplyPlaceTests {
    private func message(_ id: String, ts: String, in channel: String, type: String? = nil, parent: String? = nil, permalink: String? = nil) -> Record {
        var properties: [String: JSONValue] = ["ts": .string(ts), "channel": .string("\(conversationKind)/\(channel)"), "text": "hello"]
        if let type { properties["channelType"] = .string(type) }
        if let parent { properties["parent"] = .string("\(messageKind)/\(parent)") }
        if let permalink { properties["permalink"] = .string(permalink) }
        return Record(id: id, kind: messageKind, properties: properties)
    }

    private func conversation(_ id: String, _ properties: [String: JSONValue]) -> (String, Record) {
        (
            "\(conversationKind)/\(id)",
            Record(id: id, kind: conversationKind, properties: properties.merging(["conversationId": .string(id.uppercased())]) { a, _ in a })
        )
    }

    private var related: [String: Record] {
        Dictionary(
            uniqueKeysWithValues: [
                conversation("d0lena", ["isIm": true]), conversation("c0launch", ["name": "launch", "isChannel": true]),
                conversation("g0leads", ["name": "mpdm-a--b--you-1", "isMpim": true]), conversation("c0bare", ["isChannel": true]),
                ("\(messageKind)/first", message("first", ts: "1795100000.000100", in: "c0launch", parent: "first")),
            ])
    }

    @Test func aDirectMessageOutsideAThreadIsAnsweredInTheConversation() throws {
        let place = try #require(ReplyPlaces.place(of: message("m", ts: "1795114500.000100", in: "d0lena", type: "im"), with: related))
        #expect(place == ReplyPlace(provider: slack, conversation: "D0LENA", ts: "1795114500.000100", kind: .direct))
        let target = ReplyTarget(place, person: "Lena")
        #expect(target.thread == nil && target.channel == "D0LENA" && target.words == "To Lena, direct message")
        #expect(ReplyTarget(place).words == "In the direct message")
        // One live read, under one name. `readthread` is another provider's function with another contract: the
        // app neither looks for it nor calls it.
        #expect(target.postFunction == "\(slack)/postmessage" && target.readFunction == "\(slack)/readmessages")
        #expect(target.readFunctions == ["\(slack)/readmessages"] && ReplyPlaces.functions == ["\(slack)/postmessage", "\(slack)/readmessages"])
        // By what the conversation says where the message does not.
        #expect(ReplyPlaces.place(of: message("m", ts: "1795114500.000100", in: "d0lena"), with: related)?.kind == .direct)
    }

    @Test func aMessageInAChannelIsAnsweredInItsThread() throws {
        // Not in a thread: the reply starts one under it.
        let top = try #require(ReplyPlaces.place(of: message("m", ts: "1795106400.000100", in: "c0launch", type: "channel"), with: related))
        #expect(top.thread == nil && top.replyThread == "1795106400.000100" && top.name == "#launch")
        #expect(ReplyTarget(top, person: "Ines").words == "In the thread in #launch" && ReplyTarget(top).thread == "1795106400.000100")
        // A reply in a thread: the reply goes under the thread's first message, which is read beside it.
        let reply = message("m", ts: "1795106400.000100", in: "c0launch", parent: "first")
        #expect(ReplyPlaces.related(reply) == ["\(conversationKind)/c0launch", "\(messageKind)/first"])
        #expect(ReplyPlaces.place(of: reply, with: related)?.replyThread == "1795100000.000100")
        // A thread's own first message names itself, and nothing more is read for it.
        let first = try #require(related["\(messageKind)/first"])
        #expect(
            ReplyPlaces.related(first) == ["\(conversationKind)/c0launch"] && ReplyPlaces.place(of: first, with: related)?.replyThread == "1795100000.000100")
        // A channel whose name is not known is still a channel.
        #expect(
            ReplyTarget(try #require(ReplyPlaces.place(of: message("m", ts: "1.000001", in: "c0bare"), with: related))).words == "In the thread in its channel")
    }

    @Test func aDirectMessageInAThreadAndAGroupOne() throws {
        let threaded = try #require(
            ReplyPlaces.place(of: message("m", ts: "1795114500.000100", in: "d0lena", type: "im", parent: "m"), with: related))
        #expect(ReplyTarget(threaded, person: "Lena").thread == "1795114500.000100")
        #expect(ReplyTarget(threaded, person: "Lena").words == "To Lena, in the thread of your direct messages")
        let group = try #require(ReplyPlaces.place(of: message("m", ts: "1795114500.000100", in: "g0leads", type: "mpim"), with: related))
        #expect(group.kind == .group && group.name == nil && ReplyTarget(group, person: "Lena").words == "In the group message")
        #expect(ReplyTarget(group).thread == nil)
    }

    @Test func aThreadWhoseFirstMessageIsNotMirroredIsReadFromTheMessagesOwnAddress() throws {
        let reply = message(
            "m", ts: "1795106400.000100", in: "c0launch", parent: "missing",
            permalink: "https://example.slack.com/archives/C0LAUNCH/p1795106400000100?thread_ts=1795100000.000100")
        #expect(ReplyPlaces.place(of: reply, with: related)?.replyThread == "1795100000.000100")
        // With neither, a reply has nowhere it is known to go.
        #expect(ReplyPlaces.place(of: message("m", ts: "1795106400.000100", in: "c0launch", parent: "missing"), with: related) == nil)
    }

    /// Every kind of place a task is made from, and where a reply to it goes: finding by finding of the review,
    /// a reply that lands in another place than the row said is the one fault the owner cannot take back.
    @Test func eachKindOfPlaceIsAnsweredWhereItStands() throws {
        func target(_ record: Record) -> ReplyTarget? { ReplyPlaces.place(of: record, with: related).map { ReplyTarget($0, person: "Lena") } }
        // A direct message: in the conversation itself, under no message.
        var to = try #require(target(message("m", ts: "1795114500.000100", in: "d0lena", type: "im")))
        #expect(to.channel == "D0LENA" && to.thread == nil && to.words == "To Lena, direct message")
        // It goes beside the asked message and not under it, so the target keeps that message: its reads name
        // it, or a thread opened under the question would not be seen.
        #expect(to.message == "1795114500.000100")
        // A group message: the same.
        to = try #require(target(message("m", ts: "1795114500.000100", in: "g0leads", type: "mpim")))
        #expect(to.channel == "G0LEADS" && to.thread == nil && to.message == "1795114500.000100" && to.words == "In the group message")
        // A message in a channel: in a thread under the message itself. A thread is read whole, and names no message.
        to = try #require(target(message("m", ts: "1795106400.000100", in: "c0launch", type: "channel")))
        #expect(to.channel == "C0LAUNCH" && to.thread == "1795106400.000100" && to.message == nil && to.words == "In the thread in #launch")
        // A reply inside a thread in a channel: in that thread, under its first message.
        to = try #require(target(message("m", ts: "1795106400.000100", in: "c0launch", type: "channel", parent: "first")))
        #expect(to.channel == "C0LAUNCH" && to.thread == "1795100000.000100" && to.message == nil && to.words == "In the thread in #launch")
        // A reply inside a thread in a direct conversation: in that thread, and never loose in the conversation.
        var beside = related
        beside["\(messageKind)/dm-first"] = message("dm-first", ts: "1795110000.000100", in: "d0lena", type: "im", parent: "dm-first")
        let inDirect = message("m", ts: "1795114500.000100", in: "d0lena", type: "im", parent: "dm-first")
        to = ReplyTarget(try #require(ReplyPlaces.place(of: inDirect, with: beside)), person: "Lena")
        #expect(to.channel == "D0LENA" && to.thread == "1795110000.000100" && to.words == "To Lena, in the thread of your direct messages")
        #expect(to.message == nil)
        // What a receipt keeps of where it went names no message: a look for it reads the conversation it went into.
        #expect(
            to.json(after: "1795114500.000100") == [
                "provider": .string(slack), "channel": "D0LENA", "thread": "1795110000.000100", "after": "1795114500.000100",
            ])
        // A thread whose first message is not mirrored: the thread the message's own address names.
        let unmirrored = message(
            "m", ts: "1795106400.000100", in: "c0launch", type: "channel", parent: "missing",
            permalink: "https://example.slack.com/archives/C0LAUNCH/p1795106400000100?thread_ts=1795100000.000100")
        #expect(target(unmirrored)?.thread == "1795100000.000100")
        // The same where the record names no parent at all: the address still says which thread it is in.
        let loose = message(
            "m", ts: "1795114500.000100", in: "d0lena", type: "im",
            permalink: "https://example.slack.com/archives/D0LENA/p1795114500000100?thread_ts=1795110000.000100")
        #expect(target(loose)?.thread == "1795110000.000100" && target(loose)?.words == "To Lena, in the thread of your direct messages")
        let looseInChannel = message(
            "m", ts: "1795106400.000100", in: "c0launch", type: "channel",
            permalink: "https://example.slack.com/archives/C0LAUNCH/p1795106400000100?thread_ts=1795100000.000100")
        #expect(target(looseInChannel)?.thread == "1795100000.000100")
        // An address that names no thread, or one that is no message id, leaves it outside a thread.
        let plain = message("m", ts: "1795114500.000100", in: "d0lena", type: "im", permalink: "https://example.slack.com/archives/D0LENA/p1795114500000100")
        #expect(target(plain)?.thread == nil)
        let odd = message(
            "m", ts: "1795114500.000100", in: "d0lena", type: "im", permalink: "https://example.slack.com/archives/D0LENA/p1?thread_ts=yesterday")
        #expect(target(odd)?.thread == nil)
    }

    @Test func aConversationOfUnknownKindTakesNoReplyFromHere() throws {
        var beside = related
        // Nothing says what these are: no type on the message, no flag on the conversation.
        for (id, record) in [conversation("c0unknown", ["name": "mystery"]), conversation("d0bare", [:]), conversation("g0bare", [:])] {
            beside[id] = record
        }
        // Treated as a channel, a direct message would be answered in a thread under the message. So: no place, and
        // the row offers "Copy and open".
        #expect(ReplyPlaces.place(of: message("m", ts: "1795114500.000100", in: "c0unknown"), with: beside) == nil)
        // Slack's own id says a conversation of two (D) and one of several (G) where nothing else does.
        let direct = try #require(ReplyPlaces.place(of: message("m", ts: "1795114500.000100", in: "d0bare"), with: beside))
        #expect(direct.kind == .direct && direct.replyThread == nil && direct.name == nil)
        let group = try #require(ReplyPlaces.place(of: message("m", ts: "1795114500.000100", in: "g0bare"), with: beside))
        #expect(group.kind == .group && group.replyThread == nil)
        // What the records say stands over the letter: a private channel of the old kind has a G id.
        beside["\(conversationKind)/g0old"] = conversation("g0old", ["name": "ops-private", "isGroup": true]).1
        let old = try #require(ReplyPlaces.place(of: message("m", ts: "1795114500.000100", in: "g0old"), with: beside))
        #expect(old.kind == .channel && old.replyThread == "1795114500.000100" && old.name == "#ops-private")
        // And the engine then has no target for it: the reply's words are copied.
        let engine = engine { state in
            state.starts.places[TodayFixtures.said("m-s-pilot")] = nil
            state.starts.placesNone.insert(TodayFixtures.said("m-s-pilot"))
        }
        let card = try #require(engine.reply(task(engine, "s-pilot")))
        #expect(engine.sendTarget(task(engine, "s-pilot")) == nil && card.send == nil && card.copy?.button.title == "Copy and open")
    }

    @Test func whatCannotBeAddressedHasNoPlace() {
        // The conversation could not be read, the message names no id of its own, or it is no chat message at all.
        #expect(ReplyPlaces.place(of: message("m", ts: "1795114500.000100", in: "d0gone", type: "im"), with: related) == nil)
        #expect(ReplyPlaces.place(of: message("m", ts: "not a ts", in: "d0lena", type: "im"), with: related) == nil)
        let mail = Record(id: "g1", kind: "providers.substrate.reamde.dev/google/gmailmessage", properties: ["ts": "1.000001"])
        #expect(ReplyPlaces.place(of: mail, with: related) == nil && ReplyPlaces.related(mail).isEmpty)
        #expect(
            !ReplyPlaces.takesReply(TodayFixtures.mail("m1")) && !ReplyPlaces.takesReply(TodayFixtures.issue("i1"))
                && ReplyPlaces.takesReply(TodayFixtures.said("m1")))
        // Another authority's kind of the same name is not the provider the app knows how to answer through.
        #expect(!ReplyPlaces.takesReply("example.dev/slack/message/m1"))
    }

    @Test func placesAreReadWithWhatStandsBesideThemAndKept() async throws {
        let stub = StubTransport()
        func serve(_ record: Record) throws {
            stub.on("GET", "/api/v1/\(record.kind)/\(record.id)", json: String(decoding: try JSONEncoder().encode(record), as: UTF8.self))
        }
        let direct = message("m-direct", ts: "1795114500.000100", in: "d0lena", type: "im")
        let reply = message("m-reply", ts: "1795106400.000100", in: "c0launch", parent: "first")
        let hidden = message("m-hidden", ts: "1795106400.000200", in: "c0secret")
        for record in [direct, reply, hidden] + related.values { try serve(record) }
        stub.on("GET", "/api/v1/\(conversationKind)/c0secret", status: 403, json: #"{"error":{"code":"forbidden","message":"not allowed"}}"#)
        stub.fail("GET", "/api/v1/\(messageKind)/m-flaky", with: URLError(.timedOut))
        let client = SubstrateClient(server: try #require(TodayFixtures.server), token: "t", transport: stub)
        let asked = ["m-direct", "m-reply", "m-hidden", "m-gone", "m-flaky"].map { "\(messageKind)/\($0)" }
        let read = await TodayReads.places(client, asked)
        #expect(read.found[asked[0]]?.kind == .direct && read.found[asked[1]]?.replyThread == "1795100000.000100")
        // A conversation the app may not read, and a record that is gone, take no reply; a read that failed is asked again.
        #expect(Set(read.none) == [asked[2], asked[3]] && read.failed == [asked[4]])
        // The root reads a batch for the tasks made from chat messages, and keeps what it finds on the device.
        let harness = ControllerHarness(TodayFixtures.app, environment: startEnvironment("11:30"), performsEffects: false)
        await startLoad(harness, "11:30", kept: StartsKept(), clear: false) { $0.starts.places = [:] }
        let wanted = [TodayFixtures.said("m-s-capacity"), TodayFixtures.said("m-s-checklist"), TodayFixtures.said("m-s-pilot")]
        func asking() -> [String]? {
            harness.effects.compactMap { effect -> [String]? in if case let .start(.readPlaces(batch)) = effect { batch } else { nil } }.last
        }
        // A batch at a time, each record once: the pilot's is found, one takes no reply and one fails.
        var named: [String] = []
        var saved: StartsKept?
        while let batch = asking(), named.count < 80 {
            #expect(batch.count <= TodayApp.placeBatch && batch.allSatisfy { ReplyPlaces.takesReply($0) } && Set(batch).isDisjoint(with: named))
            named += batch
            harness.clearTrace()
            let found = batch.contains(wanted[2]) ? [wanted[2]: try #require(TodayFixtures.places[wanted[2]])] : [:]
            await harness.deliver(
                .start(.placesRead(found, none: batch.filter { $0 != wanted[1] && $0 != wanted[2] }, failed: batch.filter { $0 == wanted[1] })))
            for case let .start(.saveKept(kept)) in harness.effects { saved = kept }
        }
        #expect(Set(wanted).isSubset(of: named), "every open task made from a chat message is asked for")
        #expect(saved?.places.keys.sorted() == [wanted[2]], "and what is found is kept on the device")
        // What failed is asked again when the app comes back; what takes no reply is not.
        harness.clearTrace()
        await harness.deliver(.records(.foregrounded))
        #expect(harness.effects.contains(.start(.readPlaces([wanted[1]]))))
    }
}

@Suite("A function call")
struct FunctionCallTests {
    private static let post = "\(slack)/postmessage"
    private static let path = "/api/v1/substrate.reamde.dev/core/function/providers.substrate.reamde.dev%2Fslack%2Fpostmessage/call"
    private static let target = ReplyTarget(provider: slack, channel: "D0LENA", thread: "1795100000.000100", words: "To Lena")

    private func client(_ stub: StubTransport) throws -> SubstrateClient {
        SubstrateClient(server: try #require(TodayFixtures.server), token: "t", transport: stub)
    }

    private func refusal(_ code: String, _ message: String, reason: String? = nil) -> String {
        let reason = reason.map { #","reason":"\#($0)""# } ?? ""
        return #"{"error":{"code":"\#(code)","message":"\#(message)"\#(reason)}}"#
    }

    @Test func aCallIsOnePostWithItsInputAndItsKey() async throws {
        let stub = StubTransport()
        stub.on("POST", Self.path, json: #"{"output":{"channel":"D0LENA","ts":"1795175000.000200"},"effects":0}"#)
        let called = await Functions.call(try client(stub), Self.post, input: ["channel": "D0LENA", "text": "hello"], key: "r-1", timeout: 5, app: "Today")
        #expect(try called.get() == Functions.Called(output: ["channel": "D0LENA", "ts": "1795175000.000200"], effects: 0))
        let sent = try #require(stub.sent("POST", Self.path).first)
        #expect(stub.requests.count == 1 && sent.value(forHTTPHeaderField: "Idempotency-Key") == "r-1")
        #expect(sent.value(forHTTPHeaderField: "Authorization") == "Bearer t")
        #expect(try JSONValue(data: try #require(sent.httpBody)) == ["input": ["channel": "D0LENA", "text": "hello"]])
    }

    @Test func itsFailuresAreToldApart() async throws {
        func failure(status: Int, _ body: String) async throws -> Functions.Failure? {
            let stub = StubTransport()
            stub.on("POST", Self.path, status: status, json: body)
            let called = await Functions.call(try client(stub), Self.post, input: [:], key: "r-1", timeout: 5, app: "Today")
            // Whatever it answered, it was asked once.
            #expect(stub.requests.count == 1)
            if case let .failure(failure) = called { return failure }
            return nil
        }
        #expect(try await failure(status: 404, refusal("not_found", "no such function")) == .missing("no such function"))
        #expect(
            try await failure(status: 500, refusal("function_failed", "substrate: function body failed: refused: channel_not_found"))
                == .failed("substrate: function body failed: refused: channel_not_found"))
        #expect(
            try await failure(status: 409, refusal("conflict", "the first request is still running", reason: "first_attempt_running"))
                == .running("the first request is still running"))
        #expect(
            try await failure(status: 409, refusal("conflict", "the first request succeeded", reason: "first_attempt_landed"))
                == .landed("the first request succeeded"))
        #expect(
            try await failure(status: 409, refusal("conflict", "used with a different request")) == .refused(code: "conflict", "used with a different request"))
        #expect(try await failure(status: 422, refusal("validation", "channel is required")) == .refused(code: "validation", "channel is required"))
        #expect(try await failure(status: 429, refusal("rate_limited", "slow down")) == .refused(code: "rate_limited", "slow down"))
        // An error of the server's own, and an answer that is not the server's, say nothing of whether it ran.
        for (status, body) in [(500, refusal("internal", "internal error")), (503, refusal("unavailable", "try again")), (502, "<html>bad gateway</html>")] {
            guard case .unknown? = try await failure(status: status, body) else { return #expect(Bool(false), "\(status) is not known to have run") }
        }
        guard case .refused(code: "auth", _)? = try await failure(status: 401, refusal("auth", "no")) else { return #expect(Bool(false)) }
        // The connection: one that was never made sent nothing; one that dropped or timed out may have.
        func network(_ code: URLError.Code) async throws -> Functions.Failure? {
            let stub = StubTransport()
            stub.fail("POST", Self.path, with: URLError(code))
            if case let .failure(failure) = await Functions.call(try client(stub), Self.post, input: [:], timeout: 5, app: "Today") { return failure }
            return nil
        }
        for code in [URLError.Code.notConnectedToInternet, .cannotConnectToHost, .cannotFindHost] {
            guard case .unsent? = try await network(code) else { return #expect(Bool(false), "\(code) left the device") }
        }
        for code in [URLError.Code.timedOut, .networkConnectionLost, .badServerResponse] {
            guard case .unknown? = try await network(code) else { return #expect(Bool(false), "\(code) may have arrived") }
        }
    }

    @Test func aPostEndsSentRefusedOrUnknown() async throws {
        func outcome(_ answers: [(Int, String)], waits: Bool = true) async throws -> (PostOutcome, StubTransport) {
            let stub = StubTransport()
            for (status, body) in answers { stub.on("POST", Self.path, status: status, json: body) }
            return (await Functions.post(try client(stub), Self.target, text: "hello", key: "r-1", app: "Today") { _ in waits }, stub)
        }
        let done =
            #"{"output":{"channel":"D0LENA","ts":"1795175000.000200","permalink":"https://example.slack.com/archives/D0LENA/p1795175000000200"},"effects":0}"#
        var (ended, stub) = try await outcome([(200, done)])
        #expect(ended == .sent(ts: "1795175000.000200", url: "https://example.slack.com/archives/D0LENA/p1795175000000200"))
        let body = try JSONValue(data: try #require(stub.requests.first?.httpBody))
        #expect(body == ["input": ["channel": "D0LENA", "text": "hello", "threadTs": "1795100000.000100"]])
        // An answer with no address of the message is sent all the same: the provider said it posted.
        #expect(try await outcome([(200, #"{"output":{"channel":"D0LENA","ts":"1.000002"},"effects":0}"#)]).0 == .sent(ts: "1.000002", url: nil))
        // Slack refused, in its own words after "refused:": not sent.
        let refused = refusal(
            "function_failed", #"substrate: function body failed: Slack cannot find this conversation.\nslack chat.postMessage refused: channel_not_found"#)
        #expect(
            try await outcome([(500, refused)]).0 == .refused("Slack cannot find this conversation. slack chat.postMessage refused: channel_not_found"))
        // A function that failed any other way may have posted first.
        #expect(
            try await outcome([(500, refusal("function_failed", "substrate: function body failed: Slack did not answer in time. Try again."))]).0
                == .unknown("Slack did not answer in time. Try again."))
        guard case .unknown = try await outcome([(503, refusal("unavailable", "try again"))]).0 else { return #expect(Bool(false)) }
        guard case .refused = try await outcome([(404, refusal("not_found", "no such function"))]).0 else { return #expect(Bool(false)) }
        // An earlier attempt still running is asked again under the same key, and nothing else is.
        let running = refusal("conflict", "the first request is still running", reason: "first_attempt_running")
        (ended, stub) = try await outcome([(409, running), (409, running), (200, done)])
        #expect(ended == .sent(ts: "1795175000.000200", url: "https://example.slack.com/archives/D0LENA/p1795175000000200") && stub.requests.count == 3)
        #expect(stub.requests.allSatisfy { $0.value(forHTTPHeaderField: "Idempotency-Key") == "r-1" })
        // Still running after every try, or the wait cut short: nobody knows.
        (ended, stub) = try await outcome([(409, running)])
        #expect(ended == .unknown("the first request is still running") && stub.requests.count == Functions.runningTries)
        (ended, stub) = try await outcome([(409, running)], waits: false)
        #expect(ended == .unknown("the first request is still running") && stub.requests.count == 1)
        // The asking has an end by the clock as well as by the count: past the instant it is given, nothing is
        // asked again, whatever the wait was. The wait is where the app may have been away.
        let clock = Ticker(TodayFixtures.at("11:30"))
        func asked(wait seconds: TimeInterval, until deadline: TimeInterval) async throws -> Int {
            let stub = StubTransport()
            stub.on("POST", Self.path, status: 409, json: running)
            clock.set(TodayFixtures.at("11:30"))
            _ = await Functions.post(
                try client(stub), Self.target, text: "hello", key: "r-1", app: "Today", until: TodayFixtures.at("11:30").addingTimeInterval(deadline),
                now: { clock.now }
            ) { _ in
                clock.advance(seconds)
                return true
            }
            return stub.requests.count
        }
        #expect(try await asked(wait: 2, until: 5) == 3, "at 0, 2 and 4 seconds, and not at 6")
        #expect(try await asked(wait: 2, until: 4) == 3, "at the instant itself it still asks")
        #expect(try await asked(wait: 2, until: 3.999) == 2)
        #expect(try await asked(wait: 3600, until: 5) == 1, "an hour in the wait: nothing more")
        #expect(try await asked(wait: 2, until: -1) == 1, "already past it: the one call it was asked for, and no other")
        // One that ran to its end and kept no answer went, as far as the server says: the thread settles it.
        guard case .unknown = try await outcome([(409, refusal("conflict", "the first request succeeded", reason: "first_attempt_landed"))]).0 else {
            return #expect(Bool(false))
        }
    }

    @Test func onlyTheProvidersRefusalAndTheServersBeforeItRanMeanNothingWent() async throws {
        func answered(_ status: Int, _ body: String) async throws -> PostOutcome {
            let stub = StubTransport()
            stub.on("POST", Self.path, status: status, json: body)
            return await Functions.post(try client(stub), Self.target, text: "hello", key: "r-1", app: "Today") { _ in true }
        }
        func dropped(_ code: URLError.Code) async throws -> PostOutcome {
            let stub = StubTransport()
            stub.fail("POST", Self.path, with: URLError(code))
            return await Functions.post(try client(stub), Self.target, text: "hello", key: "r-1", app: "Today") { _ in true }
        }
        // Every failure of the connection is in doubt, "not connected" too: none of them proves the request stayed
        // on the device.
        for code in [
            URLError.Code.notConnectedToInternet, .cannotConnectToHost, .cannotFindHost, .dnsLookupFailed, .dataNotAllowed, .timedOut,
            .networkConnectionLost, .badServerResponse,
        ] {
            guard case .unknown = try await dropped(code) else { return #expect(Bool(false), "\(code) is not known to have sent nothing") }
        }
        // The server refused the call before the function ran: nothing went.
        for (status, code, words) in [
            (404, "not_found", "no such function"), (403, "forbidden", "this token may not call it"), (401, "auth", "the token ended"),
            (400, "bad_request", "the body is no JSON"), (429, "rate_limited", "slow down"),
            (422, "validation", "validation: input: channel is required"),
        ] {
            guard case .refused = try await answered(status, refusal(code, words)) else { return #expect(Bool(false), "\(code) ran nothing") }
        }
        // What it may answer once the function has run is in doubt, whatever its code: an answer of another
        // shape than declared is refused after the message was posted.
        for (status, code, words) in [
            (422, "validation", "validation: output: ts is required"), (409, "conflict", "the record moved"), (403, "guard", "an effect was held"),
            (500, "internal", "internal error"), (503, "unavailable", "try again"),
        ] {
            guard case .unknown = try await answered(status, refusal(code, words)) else { return #expect(Bool(false), "\(code) may have run") }
        }
        // The provider's own refusal is the other answer that means nothing went.
        #expect(
            try await answered(500, refusal("function_failed", "substrate: function body failed: slack chat.postMessage refused: not_in_channel"))
                == .refused("slack chat.postMessage refused: not_in_channel"))
    }

    @Test func aThreadIsReadLive() async throws {
        let path = "/api/v1/substrate.reamde.dev/core/function/providers.substrate.reamde.dev%2Fslack%2Freadmessages/call"
        let older = "/api/v1/substrate.reamde.dev/core/function/providers.substrate.reamde.dev%2Fslack%2Freadthread/call"
        let stub = StubTransport()
        let answer = """
            {"output":{"messages":[
              {"ts":"1795175000.000200","at":"2026-11-19T11:43:20Z","user":{"id":"U2","name":"You"},"mine":true,"text":"Friday works & so on.",
               "raw":"Friday works &amp; so on."},
              {"ts":"1795174260.000100","at":"2026-11-19T11:31:00Z","user":{"id":"U1","name":"Lena Fischer"},"mine":false,"text":"Does Friday work?"},
              {"text":"no id"}],"through":"2026-11-19T11:44:00Z","more":true},"effects":0}
            """
        stub.on("POST", path, json: answer)
        let read = await Functions.readThread(try client(stub), Self.target, after: "1795174000.000100", limit: 20, app: "Today")
        guard case let .read(messages, more) = read else { return #expect(Bool(false)) }
        // The oldest first, whatever order they came in; one with no id is left out.
        #expect(messages.map(\.name) == ["Lena Fischer", "You"] && messages.map(\.mine) == [false, true] && more)
        #expect(messages[0].at == TodayFixtures.at("11:31") && messages[1].text == "Friday works & so on.")
        // Each message's text as the provider holds it is kept beside the one that reads, where the read gives it.
        #expect(messages[1].raw == "Friday works &amp; so on." && messages[0].raw == nil)
        let sent = try JSONValue(data: try #require(stub.requests.first?.httpBody))
        #expect(sent == ["input": ["channel": "D0LENA", "limit": 20, "threadTs": "1795100000.000100", "after": "1795174000.000100"]])
        #expect(stub.requests.count == 1 && stub.requests.first?.value(forHTTPHeaderField: "Idempotency-Key") == nil)
        // One message a `ts`, kept before they are put in order: two chained reads can answer the same one twice.
        let twice = StubTransport()
        twice.on(
            "POST", path,
            json: """
                {"output":{"messages":[
                  {"ts":"1795174260.000100","at":"2026-11-19T11:31:00Z","user":{"id":"U1","name":"Lena Fischer"},"mine":false,"text":"Does Friday work?"},
                  {"ts":"1795175000.000200","at":"2026-11-19T11:43:20Z","user":{"id":"U2","name":"You"},"mine":true,"text":"Friday works."},
                  {"ts":"1795174260.000100","at":"2026-11-19T11:31:00Z","user":{"id":"U1","name":"Lena Fischer"},"mine":false,"text":"Does Friday work?",
                   "threadTs":"1795174000.000100"}],"through":"2026-11-19T11:44:00Z","more":false},"effects":0}
                """)
        guard case let .read(once, _) = await Functions.readThread(try client(twice), Self.target, after: nil, app: "Today") else {
            return #expect(Bool(false))
        }
        #expect(once.map(\.ts) == ["1795174260.000100", "1795175000.000200"])
        // A provider with no live read says so by the server's own not-found for the function. No other function
        // is tried in its place: one named `readthread` is there, and would answer, and is never called.
        stub.replace("POST", path, status: 404, json: refusal("not_found", "no function providers.substrate.reamde.dev/slack/readmessages"))
        stub.on("POST", older, json: answer)
        #expect(await Functions.readThread(try client(stub), Self.target, after: nil, app: "Today") == .unavailable)
        #expect(stub.sent("POST", older).isEmpty && stub.requests.count == 2)
        // Anything else is a read that failed.
        stub.replace("POST", path, status: 500, json: refusal("function_failed", "substrate: function body failed: Slack did not answer in time."))
        #expect(await Functions.readThread(try client(stub), Self.target, after: nil, app: "Today") == .failed("Slack did not answer in time."))
        stub.replace("POST", path, json: #"{"output":{"nothing":true},"effects":0}"#)
        guard case .failed = await Functions.readThread(try client(stub), Self.target, after: nil, app: "Today") else { return #expect(Bool(false)) }
        // The message the read was made under is gone: the provider's `thread_not_found`, in the failure's words.
        // That is neither a read to try again nor a function that is absent, however the server reports it.
        let gone = #"Slack cannot find the message this was asked about.\nslack conversations.replies refused: thread_not_found"#
        stub.replace("POST", path, status: 500, json: refusal("function_failed", "substrate: function body failed: " + gone))
        #expect(await Functions.readThread(try client(stub), Self.target, after: nil, app: "Today") == .gone)
        stub.replace("POST", path, status: 404, json: refusal("not_found", gone))
        #expect(await Functions.readThread(try client(stub), Self.target, after: nil, app: "Today") == .gone)
        #expect(stub.sent("POST", older).isEmpty)
    }
}

@Suite("The first step, the brief and coming back")
struct FirstStepTests {
    @Test func aTasksFirstStepFollowsTheTable() throws {
        let engine = engine()
        // The kind of the button a row ends with; nil where it ends with its tick.
        func step(_ id: String) -> FirstStep.Kind? { engine.firstStep(task(engine, id))?.kind }
        // Made from a chat message whose provider posts and reads live: an answer, judged so or not judged at all.
        #expect(step("s-pilot") == .answer && step("s-checklist") == .answer)
        // Something must be looked up first, and the brief is written.
        #expect(step("s-export") == .session)
        // Judged an answer and made from a mail: still an answer, whose words are copied.
        #expect(step("s-auditor") == .answer)
        // Anything else with a place: a mail, and a pull request its description names. A task typed by hand has none.
        #expect(step("s-contract") == .open && step("s-upload") == .open && step("t-pharmacy") == .none)
        #expect(engine.place(of: task(engine, "s-upload")) == TaskPlace(name: "GitHub", url: "https://github.com/example/app/pull/212"))
        #expect(engine.place(of: task(engine, "s-contract"))?.name == "Gmail" && engine.place(of: task(engine, "t-pharmacy")) == nil)
        // The checker's own judgement stands: none is none, open opens, and a check with no brief is not a session.
        func judged(_ step: String, brief: JSONValue = .null) -> FirstStep.Kind? {
            let engine = TodayCoreTests.engine { set(&$0, TodayKinds.advice, "s-pilot", ["step": .string(step), "brief": brief]) }
            return engine.firstStep(task(engine, "s-pilot"))?.kind
        }
        #expect(judged("none") == .none && judged("open") == .open && judged("check") == .answer && judged("check", brief: "Read the thread.") == .session)
        // A finished task has no first step.
        let later = TodayCoreTests.engine("12:00")
        #expect(later.firstStep(task(later, "s-thanks")) == nil && step("s-thanks") == .answer)
        // Where the provider cannot read live, a chat-made task that was not judged opens its place.
        let old = TodayCoreTests.engine { $0.starts.noLiveRead = [slack] }
        #expect(old.firstStep(task(old, "s-checklist"))?.kind == .open && old.firstStep(task(old, "s-pilot"))?.kind == .answer)
        #expect(old.sendTarget(task(old, "s-pilot")) == nil)
        // A repository that holds a function named `readthread` and not the read itself has no live read: that
        // name is another provider's, with another contract, and nothing is sent on the strength of it.
        let other = TodayCoreTests.engine { $0.discovery?.functions = ["\(slack)/postmessage", "\(slack)/readthread"] }
        #expect(other.sendTarget(task(other, "s-pilot")) == nil && !other.answers(through: slack))
        #expect(engine.answers(through: slack))
    }

    @Test func pullRequestsAreFoundInADescriptionAndComparedAsPlaces() {
        let text =
            "See (https://github.com/example/app/pull/212), https://gitlab.example.com/g/p/-/merge_requests/7. Not https://github.com/example/app/issues/3."
        #expect(DayEngine.pullRequests(in: text) == ["https://github.com/example/app/pull/212", "https://gitlab.example.com/g/p/-/merge_requests/7"])
        // A pull request's page of files, and one of its comments, are the same place.
        let key = DayEngine.placeKey("https://GitHub.com/example/app/pull/212")
        #expect(key == DayEngine.placeKey("https://github.com/example/app/pull/212/files#diff-1") && key?.hasSuffix("#pull") == true)
        #expect(key != DayEngine.placeKey("https://github.com/example/app/pull/213"))
        // A chat's address keeps what names its thread.
        #expect(DayEngine.placeKey("https://example.slack.com/archives/C1/p1?thread_ts=1.2") != DayEngine.placeKey("https://example.slack.com/archives/C1/p1"))
        #expect(
            DayEngine.placeKey("https://example.com/a/") == DayEngine.placeKey("https://example.com/a") && DayEngine.placeKey("mailto:a@example.com") == nil)
    }

    @Test func theBriefIsTheCheckersThenTheOwnersRecipeAndItsAddressCarriesBoth() throws {
        let engine = engine()
        let brief = try #require(engine.sessionBrief(task(engine, "s-export")))
        #expect(brief.brief.hasPrefix("Read the export job's last ten runs") && brief.brief.hasSuffix("Change nothing."))
        #expect(brief.recipe == SessionBrief.Recipe(label: "Added to every brief", text: "Work in a new worktree. Open a pull request, and do not merge it."))
        #expect(brief.prompt == brief.brief + "\n\n" + "Work in a new worktree. Open a pull request, and do not merge it.")
        // The address is the template with the prompt in it, every character of it encoded.
        let address = try #require(brief.start?.url)
        #expect(address.hasPrefix("https://agents.example.com/new?prompt=Read%20the%20export%20job%27s%20last%20ten%20runs"))
        #expect(!address.contains(" ") && !address.contains("\n") && address.contains("%0A%0AWork%20in%20a%20new%20worktree."))
        #expect(URLComponents(string: address)?.queryItems?.first { $0.name == "prompt" }?.value == brief.prompt)
        #expect(brief.start?.title == "Start a session" && brief.start?.command == nil && brief.copy.title == "Copy the brief")
        #expect(brief.note == "Nothing runs until you send it there.")
        // A template that names no place for it takes the prompt at its end; what would break an address cannot.
        #expect(DayEngine.sessionAddress("agent://new?q=", prompt: "a&b=c d") == "agent://new?q=a%26b%3Dc%20d")
        #expect(DayEngine.sessionAddress("https://h.example/{prompt}/go", prompt: "a/b?c#d") == "https://h.example/a%2Fb%3Fc%23d/go")
        // No template: the brief is copied and nothing is opened. No recipe: the brief alone.
        let bare = TodayCoreTests.engine { set(&$0, TodayKinds.preference, TodayKinds.preferenceID, ["recipe": .null, "sessionStart": .null]) }
        let plain = try #require(bare.sessionBrief(task(bare, "s-export")))
        #expect(plain.start == nil && plain.recipe == nil && plain.prompt == plain.brief && plain.note == "Copy it into a new session at your agent host.")
        #expect(DayEngine.sessionAddress(nil, prompt: "x") == nil && DayEngine.sessionAddress("  ", prompt: "x") == nil)
        // A task with no brief has none.
        #expect(engine.sessionBrief(task(engine, "s-pilot")) == nil)
    }

    @Test func openingAPlaceKeepsAReturnPointAndNeverWritesOverANote() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: startEnvironment("14:00"), performsEffects: false)
        // At 14:00 the invented day holds a note on the Vigil task, and here a mark of having looked on the export one.
        await startLoad(harness, "14:00") { state in
            set(
                &state, TodayKinds.returnpoint, "s-export",
                ["record": .string("\(TodayKinds.task)/s-export"), "mark": "viewed", "at": TodayFixtures.ts("09:15")])
            state.linked.records[RecordFold.key(TodayKinds.returnpoint, "s-export")]?.version = 4
        }
        // A task with none: one create, which the server refuses over a row it already keeps, and nothing after it.
        await harness.send(.start(.open(task: "s-contract")))
        var written = startWrites(harness)
        #expect(written.count == 1 && written[0].entries.count == 1)
        var entry = try #require(written.first?.entries.first)
        #expect(entry.kind == TodayKinds.returnpoint && entry.recordID == "s-contract" && entry.method == .put && entry.baseVersion == 0)
        #expect(
            entry.properties
                == ["record": .string("\(TodayKinds.task)/s-contract"), "mark": "viewed", "at": .string(TodayFixtures.stamp(TodayFixtures.at("14:00")))])
        // A note there is the owner's words: nothing is written, and the app still remembers he went.
        harness.clearTrace()
        await harness.send(.start(.open(task: "t-vigil")))
        #expect(startWrites(harness).isEmpty)
        #expect(await harness.state.starts.opened == StartsState.Opened(task: "t-vigil", at: TodayFixtures.at("14:00")))
        #expect(await harness.state.linked.records[RecordFold.key(TodayKinds.returnpoint, "t-vigil")]?["mark"]?.text == "note")
        // A mark of having looked is moved, on the version seen: a change made since is not written over.
        harness.clearTrace()
        await harness.send(.start(.open(task: "s-export")))
        written = startWrites(harness)
        entry = try #require(written.first?.entries.first)
        #expect(written.count == 1 && entry.method == .patch && entry.baseVersion == 4 && !entry.guarded)
        #expect(entry.properties == ["mark": "viewed", "at": .string(TodayFixtures.stamp(TodayFixtures.at("14:00")))])
        // Back in the app, each says when: the one opened last stands as returned to.
        let state = await harness.state
        let engine = DayEngine(TodayPresenter.day(state, now: TodayFixtures.at("14:05"), calendar: TodayFixtures.calendar))
        #expect(engine.opened(task(engine, "s-export")) == OpenedMark(line: "You opened this at 14:00", at: TodayFixtures.at("14:00"), returned: true))
        #expect(engine.opened(task(engine, "s-contract"))?.line == "You opened this at 14:00" && engine.opened(task(engine, "s-contract"))?.returned == false)
        #expect(engine.opened(task(engine, "s-pilot")) == nil)
        // The note stands where it was, and its task says where he left it as before.
        #expect(engine.day.returns["\(TodayKinds.task)/t-vigil"]?.text.hasPrefix("Findings sorted") == true)
        // On another day the mark says the day.
        let later = DayEngine(TodayPresenter.day(state, now: TodayFixtures.at("09:00", day: 1), calendar: TodayFixtures.calendar))
        #expect(later.opened(task(later, "s-contract"))?.line == "You opened this on Thu 19 Nov at 14:00")
    }
}

@Suite("Who has a task")
struct HolderTests {
    @Test func aTaskIsWithTheOwnerAPersonOrASession() throws {
        let engine = engine()
        // A person: what the checked advice holds.
        guard case let .person(hold) = engine.holder(of: task(engine, "s-capacity")) else { return #expect(Bool(false)) }
        #expect(hold.name == "Andrei Popa" && hold.since == TodayFixtures.at("10:12", day: -1) && hold.from == TodayFixtures.said("m-s-capacity-ask"))
        #expect(engine.holderLine(task(engine, "s-capacity")) == "With Andrei since Wed 18 Nov" && engine.away(task(engine, "s-capacity")))
        // A session: one that runs and names the pull request the task's description names.
        guard case let .session(session) = engine.holder(of: task(engine, "s-upload")) else { return #expect(Bool(false)) }
        #expect(session.id == "studio-a1" && engine.holderLine(task(engine, "s-upload")) == "In a session: Fix the flaky upload test")
        #expect(engine.away(task(engine, "s-upload")))
        // The owner: everything else.
        #expect(engine.holder(of: task(engine, "s-pilot")) == .owner && engine.holderLine(task(engine, "s-pilot")) == nil)
        #expect(!engine.away(task(engine, "s-pilot")))
    }

    @Test func aSessionHasATaskByThePageOfWhatItWasMadeFromAndOnlyWhileItHasNotEnded() throws {
        let export = "https://linear.app/example/issue/OPS-431"
        func holder(_ state: String) -> TaskHolder {
            let engine = engine {
                set(&$0, TodayKinds.session, "studio-e5", ["name": "Read the export runs", "state": .string(state), "links": [.string(export)]])
            }
            return engine.holder(of: task(engine, "s-export"))
        }
        guard case .session = holder("running"), case .session = holder("waiting") else { return #expect(Bool(false)) }
        #expect(holder("finished") == .owner && holder("failed") == .owner)
        // Of two that name it, the one that did something last.
        let two = engine {
            set(&$0, TodayKinds.session, "studio-e5", ["name": "First", "state": "running", "links": [.string(export)], "at": TodayFixtures.ts("09:00")])
            set(
                &$0, TodayKinds.session, "studio-e6", ["name": "Second", "state": "running", "links": [.string(export)], "at": TodayFixtures.ts("10:00")])
        }
        guard case let .session(latest) = two.holder(of: task(two, "s-export")) else { return #expect(Bool(false)) }
        #expect(latest.name == "Second")
    }

    @Test func givingItToMePutsItBackAtOnceAndHoldsUntilTheOwnerAsksAgain() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: startEnvironment("11:30"), performsEffects: false)
        await startLoad(harness, "11:30")
        await harness.send(.start(.giveToMe(task: "s-capacity")))
        let written = startWrites(harness)
        let entry = try #require(written.first?.entries.first)
        #expect(written.count == 1 && entry.kind == TodayKinds.correction && entry.method == .put)
        #expect(
            entry.properties
                == ["subject": ["ref": .string("\(TodayKinds.task)/s-capacity")], "text": "Give it to me", "reason": "withme"])
        // At once on the device, before the write is sent: it is the owner's, and off the page.
        var state = await harness.state
        var engine = DayEngine(TodayPresenter.day(state, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        #expect(engine.holder(of: task(engine, "s-capacity")) == .owner && !engine.notWithYou.waiting.contains { $0.id == "s-capacity" })
        // Pressed again it writes nothing: nobody has it.
        harness.clearTrace()
        await harness.send(.start(.giveToMe(task: "s-capacity")))
        #expect(startWrites(harness).isEmpty)
        // Once the write has landed it holds against the same asking, and gives way to a later one.
        let key = RecordFold.key(TodayKinds.correction, entry.recordID)
        state.linked.records[key]?.createdAt = TodayFixtures.stamp(TodayFixtures.at("11:30"))
        engine = DayEngine(TodayPresenter.day(state, now: TodayFixtures.at("12:00"), calendar: TodayFixtures.calendar))
        #expect(engine.holder(of: task(engine, "s-capacity")) == .owner)
        set(&state, TodayKinds.advice, "s-capacity", ["holderSince": TodayFixtures.ts("11:45")])
        engine = DayEngine(TodayPresenter.day(state, now: TodayFixtures.at("12:00"), calendar: TodayFixtures.calendar))
        guard case .person = engine.holder(of: task(engine, "s-capacity")) else { return #expect(Bool(false), "asked again after it was taken back") }
        // A correction older than the asking changes nothing.
        state.linked.records[key]?.createdAt = TodayFixtures.stamp(TodayFixtures.at("09:00", day: -2))
        set(&state, TodayKinds.advice, "s-capacity", ["holderSince": TodayFixtures.ts("10:12", day: -1)])
        engine = DayEngine(TodayPresenter.day(state, now: TodayFixtures.at("12:00"), calendar: TodayFixtures.calendar))
        guard case .person = engine.holder(of: task(engine, "s-capacity")) else { return #expect(Bool(false)) }
    }

    @Test func aHoldDatedInTheFutureIsNoHoldSoGivingItToMeHolds() async throws {
        // An asking dated tomorrow: it is never three days quiet, and no "Give it to me" is ever later than it.
        let ahead: (inout TodayApp.State) -> Void = { set(&$0, TodayKinds.advice, "s-capacity", ["holderSince": TodayFixtures.ts("10:12", day: 1)]) }
        let engine = engine(edit: ahead)
        let capacity = task(engine, "s-capacity")
        #expect(engine.personHold(capacity) == nil && engine.holder(of: capacity) == .owner && !engine.away(capacity))
        #expect(engine.holderLine(capacity) == nil && engine.quiet(capacity) == nil && !engine.notWithYou.waiting.contains { $0.id == "s-capacity" })
        // The owner's taking it back holds against one too: the task was said to be with Andrei until a time not come.
        let harness = ControllerHarness(TodayFixtures.app, environment: startEnvironment("11:30"), performsEffects: false)
        await startLoad(harness, "11:30")
        await harness.send(.start(.giveToMe(task: "s-capacity")))
        var state = await harness.state
        let key = try #require(state.linked.records.values.first { $0.kind == TodayKinds.correction && $0["reason"]?.text == "withme" }).id
        state.linked.records[RecordFold.key(TodayKinds.correction, key)]?.createdAt = TodayFixtures.stamp(TodayFixtures.at("11:30"))
        ahead(&state)
        let later = DayEngine(TodayPresenter.day(state, now: TodayFixtures.at("12:00"), calendar: TodayFixtures.calendar))
        #expect(later.holder(of: task(later, "s-capacity")) == .owner)
        // The moment it was asked, to the second, is a hold: only a time after now is none.
        let now = TodayCoreTests.engine { set(&$0, TodayKinds.advice, "s-capacity", ["holderSince": TodayFixtures.ts("11:30")]) }
        guard case .person = now.holder(of: task(now, "s-capacity")) else { return #expect(Bool(false), "asked this minute") }
    }

    @Test func aQuietPersonAndASessionThatNeedsTheOwnerComeBack() throws {
        let engine = engine()
        // Rule 8: three days with no answer. The person still has it, and it is back.
        let contract = task(engine, "s-contract")
        #expect(engine.quiet(contract) == "No answer from Ines since Sun 15 Nov" && !engine.away(contract))
        guard case .person = engine.holder(of: contract) else { return #expect(Bool(false)) }
        #expect(engine.quiet(task(engine, "s-capacity")) == nil)
        // To the hour: quiet at three days, not a minute before.
        let edge = TodayCoreTests.engine { set(&$0, TodayKinds.advice, "s-capacity", ["holderSince": TodayFixtures.ts("11:31", day: -3)]) }
        #expect(edge.quiet(task(edge, "s-capacity")) == nil)
        let over = TodayCoreTests.engine { set(&$0, TodayKinds.advice, "s-capacity", ["holderSince": TodayFixtures.ts("11:30", day: -3)]) }
        #expect(over.quiet(task(over, "s-capacity")) == "No answer from Andrei since Mon 16 Nov")
        // Rule 4: a session that asked something, and one that ended unseen, the latest first. One looked at since is not back.
        let back = engine.sessionsBack
        #expect(back.map(\.id) == ["studio-c3", "studio-b2"])
        #expect(back.map(\.line) == ["Finished Tue 23:08", "Asked you something Tue 12:29"])
        #expect(back[1].question == "Should the old table be kept for one release, or dropped in the same change?" && back.allSatisfy(\.needsYou))
        #expect(back[1].open == ButtonPresentation("Open the session", role: .primary, url: "https://agents.example.com/s/b2"))
        #expect(back[0].last == "Three roles hold write access they do not use." && back[0].place == "Claude Code on studio")
        // One that failed unseen is back as one that finished is.
        let failed = TodayCoreTests.engine { set(&$0, TodayKinds.session, "studio-c3", ["state": "failed"]) }
        #expect(failed.sessionsBack.first?.line == "Failed Tue 23:08")
    }

    @Test func thePageOfWhatIsNotWithTheOwnerHasItsTwoGroups() throws {
        let page = engine().notWithYou
        #expect(page.title == "Not with you now" && page.waitingLabel == "Waiting on someone" && page.sessionsLabel == "In a session" && page.empty == nil)
        // Waiting on someone: who, since when, the owner's asking line, and who is waiting on the owner for it.
        #expect(page.waiting.map(\.id) == ["s-capacity"], "the one whose person has been quiet is in Next, not here")
        let row = page.waiting[0]
        #expect(row.title == "Get the capacity numbers to Lena" && row.line == "Andrei, since Wed 18 Nov" && row.page == .task("s-capacity"))
        #expect(row.quote == "Andrei, can you send me the capacity numbers for the pilot by Thursday?" && row.waiting == "Lena is waiting on you for it.")
        #expect(row.links.map(\.title) == ["Slack", "Record"])
        #expect(row.give == ButtonPresentation("Give it to me", role: .quiet, command: .start(.giveToMe(task: "s-capacity"))))
        // In a session: the ones that run, each with the tasks it has. One that asked or ended is in Next.
        #expect(page.sessions.map(\.id) == ["studio-a1"])
        let session = page.sessions[0]
        #expect(session.title == "Fix the flaky upload test" && session.line == "Running since Thu 11:20" && !session.needsYou)
        #expect(session.place == "Claude Code on studio, in app" && session.last == "Removing the second retry and running the upload suite again.")
        #expect(session.tasks == [SessionRow.Held(id: "s-upload", title: "Fix the flaky upload test")])
        #expect(session.open == ButtonPresentation("Open the session", role: .secondary, url: "https://agents.example.com/s/a1"))
        #expect(page.count == 2 && engine().notWithYouLine == "Not with you now, 2")
        // With nothing there the line is gone and the page says so.
        let none = TodayFixtures.state(at: "11:30")
        let bare = DayEngine(TodayPresenter.day(none, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        #expect(bare.notWithYouLine == nil && bare.notWithYou.empty == "Nothing is with anyone else.")
        // The page has a route of its own, which answers the same page; it is no page a widget's line opens.
        #expect(engine().page(.notWithYou) == .notWithYou(page) && bare.page(.notWithYou) == .notWithYou(bare.notWithYou))
        #expect(TodayLinks.link(.notWithYou) == TodayLinks.link(nil))
        #expect(try JSONDecoder().decode(TodayRoute.self, from: JSONEncoder().encode(TodayRoute.notWithYou)) == .notWithYou)
    }
}

@Suite("Sent from Today in your name")
struct ReceiptLineTests {
    @Test func theCloseListsEveryReceiptOfTheDay() throws {
        func receipt(_ id: String, _ state: String, at clock: String, day: Int = 0, error: String? = nil, task: String = "s-pilot") -> (
            String, [String: JSONValue]
        ) {
            var properties: [String: JSONValue] = [
                "task": .string("\(TodayKinds.task)/\(task)"), "to": "To Lena, direct message", "text": .string("Words of \(id)"), "state": .string(state),
                "approved": "send", "at": TodayFixtures.ts(clock, day: day),
            ]
            if let error { properties["error"] = .string(error) }
            return (id, properties)
        }
        let engine = engine("22:15") { state in
            for (id, properties) in [
                receipt("r-doubt", "unknown", at: "15:02"), receipt("r-refused", "refused", at: "16:10", error: "Slack cannot find this conversation"),
                receipt("r-yesterday", "sent", at: "17:00", day: -1), receipt("r-gone", "sent", at: "18:30", task: "t-deleted"),
            ] { set(&state, TodayKinds.receipt, id, properties) }
        }
        let section = try #require(engine.sentToday)
        // Counted: what went and what may have. Listed: every receipt of the day, the earliest first.
        #expect(section.title == "Sent from Today in your name, 3" && section.lines.map(\.id) == ["r-thanks", "r-doubt", "r-refused", "r-gone"])
        let sent = section.lines[0]
        #expect(sent.text == "Friday works. I will send the agenda tomorrow." && sent.goes == "To Lena, direct message" && sent.approved == "Your Send, 11:43")
        #expect(sent.state == .sent && sent.status == "Sent." && sent.page == .task("s-thanks"))
        #expect(
            sent.link == SourceLink(id: "message", title: "Open", label: "Open the message", url: "https://example.slack.com/archives/D0LENA/p1795175000000200")
        )
        // One that may have gone says so and links its thread; one that did not go says why.
        #expect(section.lines[1].state == .doubt && section.lines[1].status == "This may have gone." && section.lines[1].link?.id == "source")
        #expect(section.lines[2].state == .notSent && section.lines[2].status == "Not sent. Slack cannot find this conversation.")
        // A receipt outlives its task.
        #expect(section.lines[3].page == nil && section.lines[3].state == .sent)
        // A day on which only a refusal happened says nothing was sent; a day with no receipt has no section.
        let refusedOnly = TodayCoreTests.engine("22:15") { state in
            state.linked.records[RecordFold.key(TodayKinds.receipt, "r-thanks")] = nil
            set(&state, TodayKinds.receipt, "r-refused", receipt("r-refused", "refused", at: "16:10").1)
        }
        #expect(refusedOnly.sentToday?.title == "Nothing was sent from Today in your name")
        let none = TodayFixtures.state(at: "22:15")
        #expect(DayEngine(TodayPresenter.day(none, now: TodayFixtures.at("22:15"), calendar: TodayFixtures.calendar)).sentToday == nil)
    }
}

/// An instant a test moves by hand, for work that is handed how to read the clock.
final class Ticker: @unchecked Sendable {
    private let lock = NSLock()
    private var instant: Date

    init(_ instant: Date) { self.instant = instant }

    var now: Date { lock.withLock { instant } }

    func set(_ instant: Date) { lock.withLock { self.instant = instant } }

    func advance(_ seconds: TimeInterval) { lock.withLock { instant = instant.addingTimeInterval(seconds) } }
}

// MARK: Harness

func startEnvironment(_ clock: String) -> AppEnvironment { startEnvironment(TestClock(now: TodayFixtures.at(clock))) }

func startEnvironment(_ clock: TestClock) -> AppEnvironment {
    var environment = AppEnvironment.testing(clock: clock)
    environment.timeZone = TodayFixtures.zone
    return environment
}

/// The root signed in and online at a moment of the invented day with
/// proposal 111's records, every effect held for the test to answer.
func startLoad(
    _ harness: ControllerHarness<TodayApp>, _ clock: String, kept: StartsKept? = nil, clear: Bool = true,
    edit: (inout TodayApp.State) -> Void = { _ in }
) async {
    let state = TodayFixtures.state(at: clock) { state in
        TodayFixtures.starts(&state)
        edit(&state)
    }
    await harness.deliver(.discovered(state.discovery ?? TodayFixtures.discovery))
    await harness.deliver(.records(.linked(LinkSnapshot(phase: .signedIn, server: TodayFixtures.server, online: true))))
    await harness.deliver(.records(.loaded(Array(state.linked.records.values), cursor: nil, queue: [])))
    await harness.deliver(
        .localRead(
            notes: state.notes, windows: state.windows, sources: state.sources, moss: nil, at: TodayFixtures.at(clock),
            today: CivilDay(year: 2026, month: 11, day: 19), zone: TodayFixtures.zone.identifier))
    await harness.deliver(.contactsRead(Array(state.contacts.values), asked: []))
    await harness.deliver(.start(.kept(kept ?? StartsKept(places: state.starts.places))))
    if clear { harness.clearTrace() }
}

/// The writes a command made at once, through the outbox.
func startWrites(_ harness: ControllerHarness<TodayApp>) -> [LocalWrite] {
    harness.effects.compactMap { effect -> LocalWrite? in
        if case let .records(.enqueue(write)) = effect { return write }
        return nil
    }
}
