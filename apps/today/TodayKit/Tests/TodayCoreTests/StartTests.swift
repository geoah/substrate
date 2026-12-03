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
        #expect(advice.holder == nil)
        let held = try #require(engine().day.advice["s-capacity"])
        #expect(held.holder == .person && held.holderName == "Andrei Popa" && held.holderSince == TodayFixtures.at("10:12", day: -1))
        #expect(held.holderFrom == TodayFixtures.said("m-s-capacity-ask") && held.holderQuote?.hasPrefix("Andrei, can you send") == true)
        // Which of two shapes the line is, and what the task was when it was checked.
        #expect(held.holderWhy == .asked && engine().day.advice["s-latency"]?.holderWhy == .taken)
        #expect(held.checkedAs == .open && !held.answered && held.checkedOpen)
        // An advice of today 7 holds none of it, and reads as it did: a suggestion's, with its answer.
        let old = try #require(engine("08:20").day.advice["p-kenji"])
        #expect(old.step == nil && old.facts.isEmpty && old.holder == nil && old.asker == nil && old.verdict == .show)
        #expect(old.checkedAs == nil && old.answered && !old.checkedOpen)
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
        #expect(advice.step == nil && advice.question == nil && advice.holder == nil && advice.facts.isEmpty)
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
        // Put away at its host (`settledAt`): it needs nobody and holds nothing, though it asked something.
        let away = try #require(sessions.first { $0.id == "studio-z9" })
        #expect(away.state == .waiting && away.putAway && !away.needsOwner && !away.holds && away.settledAt == TodayFixtures.at("11:05", day: -1))
        #expect(!running.putAway && running.settledAt == nil)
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
        // Today 7: no receipts, no sessions, no functions found, corrections that take neither "waiting" nor "withme".
        var discovery = TodayFixtures.discovery
        discovery.present.removeAll { $0 == TodayKinds.receipt || $0 == TodayKinds.session }
        #expect(!discovery.linked.contains(TodayKinds.receipt) && !discovery.linked.contains(TodayKinds.session))
        #expect(discovery.functions == nil && discovery.correctionWithMe == nil && discovery.correctionWaiting == nil)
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
        // The owner's word is read where a record holds it, whatever the kind declares now. It cannot be taken
        // back where the answer cannot be kept, and "Waiting on…" is offered nowhere.
        #expect(engine.notWithYou.waiting.map(\.id) == ["s-capacity"] && engine.notWithYou.waiting[0].give == nil)
        #expect(!engine.keepsWaiting && !engine.keepsWithMe)
        #expect(engine.holding(task(engine, "s-capacity")) == Holding(line: "Waiting on Andrei since Wed 18 Nov"))
        #expect(engine.holding(task(engine, "s-latency")) == nil && engine.holding(pilot) == nil)
        // Send is refused in words and nothing is asked of the device; "Give it to me" and "Waiting on…" write nothing.
        let harness = ControllerHarness(TodayFixtures.app, environment: startEnvironment("11:30"), performsEffects: false)
        await startLoad(harness, "11:30", edit: old)
        await harness.send(.start(.send(task: "s-pilot", text: "4.2.")))
        await harness.send(.start(.giveToMe(task: "s-capacity")))
        await harness.send(.start(.waitOn(task: "s-latency", name: "Dana Whitfield")))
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
        #expect(ReplyTarget(threaded, person: "Lena").words == "To Lena, as a reply under their message")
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
        #expect(to.channel == "D0LENA" && to.thread == "1795110000.000100" && to.words == "To Lena, as a reply under their message")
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
        #expect(target(loose)?.thread == "1795110000.000100" && target(loose)?.words == "To Lena, as a reply under their message")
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
        // The checker's own judgement stands: none is none, open opens, and a check is a session by itself.
        func judged(_ step: String) -> FirstStep.Kind? {
            let engine = TodayCoreTests.engine { set(&$0, TodayKinds.advice, "s-pilot", ["step": .string(step)]) }
            return engine.firstStep(task(engine, "s-pilot"))?.kind
        }
        #expect(judged("none") == .none && judged("open") == .open && judged("check") == .session && judged("answer") == .answer)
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

    @Test func theBriefIsMadeByCodeFromRecordsAndItsAddressCarriesAllOfIt() throws {
        let engine = engine()
        // Priya asked, by her name on the advice: the brief says that someone did.
        let opening =
            "Someone asked me the thing quoted below. Look into it and tell me what you find. Read only: do not change, send, post, merge or apply anything."
        let recipe = "Work in a new worktree. Open a pull request, and do not merge it."
        // A check judged that something must be looked up: the brief is the first step, and every word of it
        // is a record's or one of the fixed sentences. Who asked, when and where are the words the row says them in.
        let brief = try #require(engine.sessionBrief(task(engine, "s-export")))
        #expect(brief.first && engine.firstStep(task(engine, "s-export"))?.kind == .session)
        #expect(
            brief.brief
                == [
                    opening,
                    "Priya asked Wed 18 Nov 15:20, in Linear:\n> The nightly export took 41 minutes on Tuesday, up from 12. Can someone find out why?",
                    "Linear: https://linear.app/example/issue/OPS-431\n"
                        + "Record: https://substrate.example.com/data/providers.substrate.reamde.dev/linear/issue/m-s-export",
                    "Task: Find out why the export job slowed down",
                ].joined(separator: "\n\n"))
        #expect(brief.recipe == SessionBrief.Recipe(label: "Added to every brief", text: recipe))
        #expect(brief.prompt == brief.brief + "\n\n" + recipe)
        // The address is the template with the prompt in it, every character of it encoded.
        let address = try #require(brief.start?.url)
        #expect(address.hasPrefix("https://agents.example.com/new?prompt=Someone%20asked%20me%20the%20thing%20quoted%20below."))
        #expect(!address.contains(" ") && !address.contains("\n") && address.contains("%0A%0AWork%20in%20a%20new%20worktree."))
        #expect(address.contains("%0A%3E%20The%20nightly%20export"))
        #expect(URLComponents(string: address)?.queryItems?.first { $0.name == "prompt" }?.value == brief.prompt)
        #expect(brief.start?.title == "Start a session" && brief.start?.command == nil && brief.start?.role == .primary)
        #expect(brief.copy.title == "Copy the brief" && brief.note == "Nothing runs until you send it there.")
        // A template that names no place for it takes the prompt at its end; what would break an address cannot.
        #expect(DayEngine.sessionAddress("agent://new?q=", prompt: "a&b=c d") == "agent://new?q=a%26b%3Dc%20d")
        #expect(DayEngine.sessionAddress("https://h.example/{prompt}/go", prompt: "a/b?c#d") == "https://h.example/a%2Fb%3Fc%23d/go")
        // No template: the brief is copied and nothing is opened. No recipe: the brief alone.
        let bare = TodayCoreTests.engine { set(&$0, TodayKinds.preference, TodayKinds.preferenceID, ["recipe": .null, "sessionStart": .null]) }
        let plain = try #require(bare.sessionBrief(task(bare, "s-export")))
        #expect(plain.start == nil && plain.recipe == nil && plain.prompt == plain.brief && plain.note == "Copy it into a new session at your agent host.")
        #expect(DayEngine.sessionAddress(nil, prompt: "x") == nil && DayEngine.sessionAddress("  ", prompt: "x") == nil)
    }

    @Test func aBriefIsOfferedOnAnyTaskWithAPlaceAndQuotesOnlyWhatARecordSays() throws {
        let engine = engine()
        // Any task with a place has one, behind its one line: it is not the first step, and its button is not filled.
        let pilot = try #require(engine.sessionBrief(task(engine, "s-pilot")))
        #expect(!pilot.first && pilot.title == "Brief for a session" && pilot.start?.role == .secondary)
        #expect(pilot.brief.contains("Lena asked Wed 18 Nov 18:55, in Slack, direct message:\n> Which build should we give the pilot group on Monday?"))
        #expect(pilot.brief.hasSuffix("Task: Tell Lena which build goes to the pilot"))
        // The reply is the card's filled button, and the brief's is tinted: one filled button on a card. The card
        // has no button that finishes the task: its row's tick does.
        let card = try #require(engine.taskCard(task(engine, "s-pilot")))
        #expect(card.reply?.send?.role == .primary && card.brief?.start?.role == .secondary)
        // A check quoted nothing: the task's own words are quoted, and said to be the task's. Its description,
        // as it was written and less the paths of records; where it has none, its name, which is then not said twice.
        let upload = try #require(engine.sessionBrief(task(engine, "s-upload")))
        #expect(
            upload.brief.contains(
                "\n\nThe task as it was written down:\n> The fix is in https://github.com/example/app/pull/212 and still retries twice.\n\n"
                    + "GitHub: https://github.com/example/app/pull/212\n\nTask: Fix the flaky upload test"))
        let auditor = try #require(engine.sessionBrief(task(engine, "s-auditor")))
        #expect(
            auditor.brief.contains(
                "\n\nMaya asked today 08:05, in Gmail.\nThe task as it was written down:\n> Answer the auditor about the access review\n\nGmail: "))
        #expect(!auditor.brief.contains("Task: "))
        // No record says who asked: the brief says where it is from and when, and that nobody asked is not said.
        let contract = try #require(engine.sessionBrief(task(engine, "s-contract")))
        #expect(contract.brief.contains("\n\nFrom Gmail, Sat 14 Nov 09:10.\nThe task as it was written down:\n> Agree the contract wording with Ines\n\n"))
        #expect(contract.brief.hasPrefix(DayEngine.briefOpening(.task) + "\n\n") && !contract.brief.contains("asked"))
        // What a model wrote about the task is never in it: not the check's reason, its question or its facts.
        let advice = try #require(engine.day.advice["s-pilot"])
        #expect(advice.question != nil && !advice.facts.isEmpty && advice.reason?.isEmpty == false)
        #expect(!pilot.prompt.contains(advice.question ?? "?") && !pilot.prompt.contains(advice.facts[0].quote))
        #expect(!pilot.prompt.contains(advice.reason ?? "?"))
        // A task with no place and no check that asks for one has none: there is nothing for a session to open.
        #expect(engine.sessionBrief(task(engine, "t-pharmacy")) == nil && engine.place(of: task(engine, "t-pharmacy")) == nil)
        // A finished task has none. One answered from here keeps the reply that says it was sent, and the way
        // to where it was asked stands under that ask alone, not a second time beside the card's own action.
        let later = TodayCoreTests.engine("12:00")
        #expect(later.sessionBrief(task(later, "s-thanks")) == nil)
        let answered = try #require(later.taskCard(task(later, "s-thanks")))
        #expect(answered.reply?.state == .sent && answered.reply?.sent == "Sent at 11:43." && answered.brief == nil && answered.holding == nil)
        #expect(answered.reply?.ask.links.map(\.title) == ["Slack", "Record"] && answered.links.isEmpty)
        // A description of several lines is quoted line by line, and one longer than an address carries is cut at a word.
        #expect(DayEngine.quotation("One.\n\nTwo (source: \(TodayFixtures.said("m1"))).") == "> One.\n>\n> Two (source: \(TodayFixtures.said("m1"))).")
        #expect(DayEngine.briefWords("One.\n\nTwo (source: \(TodayFixtures.said("m1"))).") == "One.\n\nTwo.")
        let long = Array(repeating: "word", count: 400).joined(separator: " ")
        let cut = try #require(DayEngine.briefWords(long))
        #expect(cut.count <= DayEngine.briefLimit + 1 && cut.hasSuffix("word\u{2026}") && DayEngine.briefWords("  ") == nil)
    }

    @Test func aBriefSaysWhoseWordsItQuotesAndThatSomeoneAskedOnlyWhereARecordNamesWho() throws {
        let fixed = "Read only: do not change, send, post, merge or apply anything."
        let asked = "Someone asked me the thing quoted below. Look into it and tell me what you find. " + fixed
        let mine = "I said the thing quoted below. Look into it and tell me what you find. " + fixed
        let neither = "Look into the task below and tell me what you find. " + fixed
        #expect(DayEngine.briefOpening(.asked) == asked && DayEngine.briefOpening(.mine) == mine && DayEngine.briefOpening(.task) == neither)
        let recipe = "Work in a new worktree. Open a pull request, and do not merge it."
        let engine = TodayCoreTests.engine { TodayFixtures.ownWords(&$0) }
        func brief(_ id: String, in engine: DayEngine = engine) throws -> SessionBrief { try #require(engine.sessionBrief(task(engine, id))) }

        // 1. Someone else's message: the advice names who asked, and the line the check quoted is under their name.
        let export = try brief("s-export")
        #expect(export.brief.hasPrefix(asked + "\n\nPriya asked Wed 18 Nov 15:20, in Linear:\n> The nightly export took 41 minutes on Tuesday"))
        #expect(export.prompt == export.brief + "\n\n" + recipe && export.prompt.hasPrefix(asked))

        // 2. The owner's own words: the task's record says they said it, and the check quotes the same line. Nobody
        // is said to have asked, in what is drawn or in what is copied.
        let numbers = try brief("s-numbers")
        let own = [
            mine, "What I said, Wed 18 Nov 17:10, in Slack, #launch:\n> I will send the load test numbers once the run is in.",
            "Slack: https://example.slack.com/archives/C0LAUNCH/p1795108200000100\n"
                + "Record: https://substrate.example.com/data/providers.substrate.reamde.dev/slack/message/m-s-numbers",
            "Task: Send Andrei the load test numbers",
        ].joined(separator: "\n\n")
        #expect(numbers.brief == own && numbers.prompt == own + "\n\n" + recipe)
        #expect(!numbers.prompt.contains("asked") && !numbers.prompt.contains("You said"))
        // With no line quoted by a check, the words its own sentence quotes are what the owner said.
        let unchecked = TodayCoreTests.engine {
            TodayFixtures.ownWords(&$0)
            $0.linked.records[RecordFold.key(TodayKinds.advice, "s-numbers")] = nil
        }
        #expect(try brief("s-numbers", in: unchecked).brief == own)
        // The check read that very line as the owner's own in the thread: the same, whatever the description says.
        let read = TodayCoreTests.engine {
            TodayFixtures.ownWords(&$0)
            set(&$0, TodayKinds.task, "s-numbers", ["description": "Andrei needs the load test numbers."])
            set(
                &$0, TodayKinds.advice, "s-numbers",
                ["holder": "person", "holderName": "Andrei Popa", "holderWhy": "asked", "holderQuote": "I will send the load test numbers once the run is in."])
        }
        #expect(try brief("s-numbers", in: read).brief.hasPrefix(mine + "\n\nWhat I said, Wed 18 Nov 17:10, in Slack, #launch:\n> I will send"))
        // Someone is named as asking in the same thread, and the line quoted is still the owner's: it is not put
        // under their name, and no time is said, since the one kept is when they asked.
        let both = TodayCoreTests.engine {
            TodayFixtures.ownWords(&$0)
            set(&$0, TodayKinds.advice, "s-numbers", ["asker": "Andrei Popa", "askedAt": .string(TodayFixtures.stamp(TodayFixtures.at("16:50", day: -1)))])
        }
        #expect(try brief("s-numbers", in: both).brief.hasPrefix(mine + "\n\nWhat I said, in Slack, #launch:\n> I will send"))

        // 3. Neither. A task typed in, whose description names its place: its own words, said to be the task's.
        let upload = try brief("s-upload")
        #expect(upload.brief.hasPrefix(neither + "\n\nThe task as it was written down:\n> The fix is in https://github.com/example/app/pull/212"))
        #expect(upload.prompt == upload.brief + "\n\n" + recipe)
        // A mail nobody is named as having asked in.
        #expect(try brief("s-contract").prompt.hasPrefix(neither + "\n\nFrom Gmail, Sat 14 Nov 09:10.\nThe task as it was written down:\n"))
        // The owner said something, and the line the check quoted is somebody else's: it is neither the owner's
        // words nor an ask anyone is named for, so the brief says where it is from and no more.
        let other = TodayCoreTests.engine {
            TodayFixtures.ownWords(&$0)
            set(&$0, TodayKinds.task, "s-numbers", ["description": "You said to Andrei on Wednesday 18 November: \"fine. Fine.\""])
            set(&$0, TodayKinds.advice, "s-numbers", ["quote": "[Someone in the room] Load test: send the numbers to Andrei."])
        }
        let notes = try brief("s-numbers", in: other)
        #expect(
            notes.brief.hasPrefix(neither + "\n\nFrom Slack, #launch, Wed 18 Nov 17:10:\n> [Someone in the room] Load test: send the numbers to Andrei.\n\n"))
        // A line quoted with nothing known of who, where or when is said to have been said, never asked.
        let bare = TodayCoreTests.engine {
            TodayFixtures.ownWords(&$0)
            set(&$0, TodayKinds.task, "s-numbers", ["description": "Numbers for Andrei.", "originAt": .null, "origin": .null])
            set(&$0, TodayKinds.advice, "s-numbers", ["step": "check", "quote": "Send the numbers to Andrei."])
        }
        #expect(
            try brief("s-numbers", in: bare).brief == neither + "\n\nWhat was said:\n> Send the numbers to Andrei.\n\nTask: Send Andrei the load test numbers")

        // No brief of the day says "Before I answer", and one says that someone asked only where its advice names who.
        for task in engine.day.tasks {
            guard let brief = engine.sessionBrief(task) else { continue }
            #expect(!brief.prompt.contains("Before I answer") && brief.prompt.hasSuffix(recipe))
            #expect(brief.prompt.hasPrefix("Someone asked me") == (engine.asking(task) != nil && task.id != "s-numbers"), "\(task.id)")
        }
    }

    @Test func theOwnersOwnWordsAreReadFromTheSentenceATaskWasMadeWith() {
        #expect(DayEngine.ownWords(in: "You said on Tuesday: \u{201C}I will go over these tomorrow.\u{201D}") == "I will go over these tomorrow.")
        #expect(DayEngine.ownWords(in: "You said to Andrei on Wednesday 18 November: \"fine. Fine.\"") == "fine. Fine.")
        #expect(DayEngine.ownWords(in: "You said at 09:30: \u{201C}Back at 11:00: start without me\u{201D}.") == "Back at 11:00: start without me")
        // It says the owner said something and quotes nothing; someone else asked; it only describes the task.
        #expect(DayEngine.ownWords(in: "You said you would find the relevant docs before this call.") == nil)
        #expect(DayEngine.ownWords(in: "You said it on 24 September.") == nil && DayEngine.ownWords(in: "You said: \u{201C}\u{201D}") == nil)
        #expect(DayEngine.ownWords(in: "Lena asked you on Tuesday: \u{201C}Which build goes to the pilot?\u{201D}") == nil)
        #expect(DayEngine.ownWords(in: "The fix is in pull request 212.") == nil && DayEngine.ownWords(in: nil) == nil)
        // Whether one text holds another's words, whatever their marks and case, and never part of a word.
        #expect(DayEngine.holds("\u{201C}Yes. Fixing it.\u{201D}", "yes, fixing it") && !DayEngine.holds("I will ask, though", "ask the"))
        #expect(!DayEngine.holds("Surely", "sure") && !DayEngine.holds("anything", ""))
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
        #expect(later.opened(task(later, "s-contract"))?.line == "You opened this Thu 19 Nov 14:00")
    }
}

@Suite("Who has a task")
struct HolderTests {
    /// The owner's own word about a task, as a record: waiting on someone, or back with the owner.
    private static func word(_ id: String, _ task: String, waitingOn name: String?, at said: Date?) -> Record {
        Record(
            id: id, kind: TodayKinds.correction,
            properties: [
                "subject": ["ref": .string("\(TodayKinds.task)/\(task)")], "text": .string(name ?? "Give it to me"),
                "reason": .string(name == nil ? "withme" : "waiting"),
            ], version: 1, createdAt: said.map(TodayFixtures.stamp) ?? "")
    }

    private static func put(_ record: Record, into state: inout TodayApp.State) { state.linked.records[RecordFold.key(record.kind, record.id)] = record }

    @Test func aTaskIsWithTheOwnerAPersonOrASession() throws {
        let engine = engine()
        // A person: the owner said so. Since when is when they said it, never when the thread was read.
        guard case let .person(hold) = engine.holder(of: task(engine, "s-capacity")) else { return #expect(Bool(false)) }
        #expect(hold == PersonHold(name: "Andrei Popa", since: TodayFixtures.at("10:14", day: -1)))
        #expect(engine.holderLine(task(engine, "s-capacity")) == "Waiting on Andrei since Wed 18 Nov" && engine.away(task(engine, "s-capacity")))
        // A session: one that runs and names the pull request the task's description names.
        guard case let .session(session) = engine.holder(of: task(engine, "s-upload")) else { return #expect(Bool(false)) }
        #expect(session.id == "studio-a1" && engine.holderLine(task(engine, "s-upload")) == "In a session: Fix the flaky upload test")
        #expect(engine.away(task(engine, "s-upload")))
        // The owner: everything else.
        #expect(engine.holder(of: task(engine, "s-pilot")) == .owner && engine.holderLine(task(engine, "s-pilot")) == nil)
        #expect(!engine.away(task(engine, "s-pilot")))
    }

    @Test func aTaskIsWithAPersonOnlyByTheOwnersOwnWord() throws {
        // The check reads Andrei as asked and Dana as having taken it. Neither is a hold: only the owner's word is.
        let engine = engine()
        let latency = task(engine, "s-latency")
        #expect(engine.holdSuggestion(latency)?.name == "Dana Whitfield" && engine.personHold(latency) == nil)
        #expect(engine.holder(of: latency) == .owner && !engine.away(latency) && engine.holderLine(latency) == nil)
        // With the owner's word taken away, the task the check reads as asked of Andrei is the owner's too.
        let unsaid = TodayCoreTests.engine { $0.linked.records[RecordFold.key(TodayKinds.correction, "c-s-capacity")] = nil }
        let capacity = task(unsaid, "s-capacity")
        #expect(unsaid.holdSuggestion(capacity)?.name == "Andrei Popa" && unsaid.holder(of: capacity) == .owner && !unsaid.away(capacity))
        #expect(unsaid.notWithYou.waiting.isEmpty)
        // The newest of the owner's words stands: waiting, then back, then waiting on another.
        func held(_ words: [Record]) -> PersonHold? {
            let engine = TodayCoreTests.engine { state in
                state.linked.records[RecordFold.key(TodayKinds.correction, "c-s-capacity")] = nil
                for word in words { Self.put(word, into: &state) }
            }
            return engine.personHold(task(engine, "s-capacity"))
        }
        let first = Self.word("w1", "s-capacity", waitingOn: "Andrei Popa", at: TodayFixtures.at("09:00"))
        let back = Self.word("w2", "s-capacity", waitingOn: nil, at: TodayFixtures.at("10:00"))
        let second = Self.word("w3", "s-capacity", waitingOn: "Lena Fischer", at: TodayFixtures.at("11:00"))
        #expect(held([first]) == PersonHold(name: "Andrei Popa", since: TodayFixtures.at("09:00")))
        #expect(held([first, back]) == nil && held([back, first]) == nil)
        #expect(held([first, back, second]) == PersonHold(name: "Lena Fischer", since: TodayFixtures.at("11:00")))
        // A word about another task, a correction of another reason, and a waiting word that names nobody say nothing.
        #expect(held([Self.word("w4", "s-pilot", waitingOn: "Andrei Popa", at: TodayFixtures.at("09:00"))]) == nil)
        #expect(held([Self.word("w5", "s-capacity", waitingOn: "  ", at: TodayFixtures.at("09:00"))]) == nil)
        var other = first
        other.properties["reason"] = "notmine"
        #expect(held([other]) == nil)
        // Only an open task is with anyone: finished, it is nobody's.
        let done = TodayCoreTests.engine { set(&$0, TodayKinds.task, "s-capacity", ["status": "done"]) }
        #expect(done.personHold(task(done, "s-capacity")) == nil && done.notWithYou.waiting.isEmpty)
    }

    /// A task is said once. One that looks done and is with someone else
    /// now was listed under "3 look done" and again on "Not with you now"
    /// or under its session's row: it is said where it is held, and is
    /// offered as done once it is back with the owner.
    @Test func whatLooksDoneWhileSomeoneElseHasItIsNotOfferedAsDoneAsWell() throws {
        /// Three whose check found them finished: one the owner is waiting on Andrei for, one a session works on,
        /// and one that is the owner's.
        func day(_ edit: @escaping (inout TodayApp.State) -> Void = { _ in }) -> DayEngine {
            TodayCoreTests.engine { state in
                for id in ["s-capacity", "s-pilot"] { set(&state, TodayKinds.advice, id, ["verdict": "settled"]) }
                Self.put(TodayFixtures.advice("s-upload", "done", "The pull request was merged.", check: ["verdict": "settled"], open: true), into: &state)
                edit(&state)
            }
        }
        let engine = day()
        // The check's finding stands for each of them, and each is with whom it was with.
        for id in ["s-capacity", "s-upload", "s-pilot"] { #expect(engine.looksDone(task(engine, id)), "\(id)") }
        #expect(engine.away(task(engine, "s-capacity")) && engine.away(task(engine, "s-upload")) && !engine.away(task(engine, "s-pilot")))
        // Only the owner's is offered as done, and the line counts that one.
        #expect(engine.lookDone.map(\.id) == ["s-pilot"] && engine.looksDoneLine?.title == "Tasks that look done, 1")
        guard case let .looksDone(rows)? = engine.looksDoneLine?.opens else { return #expect(Bool(false), "it opens in place") }
        #expect(rows.map(\.id) == ["s-pilot"])
        // The other two are said where they are held, as before, and none of the three is work in Next.
        let away = engine.notWithYou
        #expect(away.waiting.map(\.id) == ["s-capacity"] && away.sessions.map(\.id) == ["studio-a1"])
        #expect(!engine.nextEntries.contains { ["s-capacity", "s-upload", "s-pilot"].contains($0.task.id) })
        // With nothing of the owner's that looks done, there is no line: it does not count what is away.
        let none = day { set(&$0, TodayKinds.advice, "s-pilot", ["verdict": "show"]) }
        #expect(none.lookDone.isEmpty && none.looksDoneLine == nil)

        // "Give it to me": it is the owner's again, and is offered as done from then.
        let taken = day { Self.put(Self.word("w-back", "s-capacity", waitingOn: nil, at: TodayFixtures.at("11:00")), into: &$0) }
        #expect(taken.lookDone.map(\.id) == ["s-pilot", "s-capacity"] && taken.looksDoneLine?.title == "Tasks that look done, 2")
        #expect(!taken.notWithYou.waiting.contains { $0.id == "s-capacity" })
        // The session ended: it handed the task back.
        let ended = day { set(&$0, TodayKinds.session, "studio-a1", ["state": "finished"]) }
        #expect(ended.lookDone.map(\.id) == ["s-pilot", "s-upload"] && ended.notWithYou.sessions.isEmpty)
        // Something was said in the thread since the owner's word: the task is back in the owner's hands, and so
        // is offered as done.
        let news = day { set(&$0, TodayKinds.advice, "s-capacity", ["quietSince": TodayFixtures.ts("09:00")]) }
        #expect(!news.away(task(news, "s-capacity")) && news.lookDone.map(\.id) == ["s-pilot", "s-capacity"])
    }

    @Test func aSuggestionNeverHidesATask() throws {
        // What the check reads of the thread leaves the task in Next, where its rule put it, with its reason.
        let engine = engine()
        let entry = try #require(engine.nextEntries.first { $0.task.id == "s-latency" })
        #expect(entry.rule == .waiting && entry.reason == "Lena asked Wed 18 Nov 13:05")
        #expect(!engine.notWithYou.waiting.contains { $0.id == "s-latency" })
        // The opened task offers the people of its thread, the suggested one first with the pill and the quoted
        // line under who wrote it and when. Nobody is chosen: a tap here takes effect at once.
        let holding = try #require(engine.holding(task(engine, "s-latency")))
        #expect(holding.line == nil && holding.give == nil)
        let door = try #require(holding.door)
        #expect(door.label == "Waiting on\u{2026}" && door.value == "Dana" && door.pills == [.suggested])
        #expect(door.options.mark == .round && door.options.selected == nil && door.options.rows.map(\.name) == ["Dana Whitfield", "Lena Fischer"])
        let dana = door.options.rows[0]
        #expect(dana.suggested && !dana.selected && dana.line == "Dana wrote Wed 18 Nov 14:20:")
        #expect(dana.quote == "\u{201C}I am pulling the latency numbers now. You will have them Thursday.\u{201D}")
        #expect(dana.command == .start(.waitOn(task: "s-latency", name: "Dana Whitfield")))
        #expect(!door.options.rows[1].suggested && door.options.rows[1].line == nil && door.options.rows[1].quote == nil)
        // One the check reads as asked by the owner says the owner wrote the line.
        let asked = TodayCoreTests.engine { $0.linked.records[RecordFold.key(TodayKinds.correction, "c-s-capacity")] = nil }
        let andrei = try #require(asked.holding(task(asked, "s-capacity"))?.door?.options.rows.first)
        #expect(andrei.name == "Andrei Popa" && andrei.suggested && andrei.line == "You wrote Wed 18 Nov 10:12:")
        // With nobody suggested the list is the asker and who wrote in the thread the reply shows, never the owner.
        let thread = TodayCoreTests.engine { state in
            var draft = ReplyDraft()
            draft.shown =
                TodayFixtures.pilotSince + [
                    ThreadMessage(ts: TodayFixtures.slackTS("09:30"), at: TodayFixtures.at("09:30"), name: "Tomas Varga", text: "I can ask the pilot group."),
                    ThreadMessage(ts: TodayFixtures.slackTS("09:40"), at: TodayFixtures.at("09:40"), name: "You", mine: true, text: "Thanks."),
                ]
            state.starts.replies["s-pilot"] = draft
        }
        let pilot = try #require(thread.holding(task(thread, "s-pilot"))?.door)
        // Nobody is chosen and nobody suggested: the line says that it stands at nobody, and marks nothing.
        #expect(pilot.value == "Nobody" && pilot.pills.isEmpty && pilot.options.rows.map(\.name) == ["Lena Fischer", "Tomas Varga"])
        #expect(pilot.options.rows.allSatisfy { !$0.suggested && !$0.selected })
        // A task nobody asked for and nobody wrote about offers nobody.
        #expect(engine.holding(task(engine, "t-pharmacy")) == nil)
    }

    @Test func aSessionHasATaskByThePageOfWhatItWasMadeFromAndOnlyWhileItHasNotEnded() throws {
        let export = "https://linear.app/example/issue/OPS-431"
        func holder(_ state: String, settled: JSONValue = .null) -> TaskHolder {
            let engine = engine {
                set(
                    &$0, TodayKinds.session, "studio-e5",
                    ["name": "Read the export runs", "state": .string(state), "links": [.string(export)], "settledAt": settled])
            }
            return engine.holder(of: task(engine, "s-export"))
        }
        guard case .session = holder("running"), case .session = holder("waiting") else { return #expect(Bool(false)) }
        #expect(holder("finished") == .owner && holder("failed") == .owner)
        // One the owner put away at its host has nothing, whatever it says of itself.
        #expect(holder("running", settled: TodayFixtures.ts("11:00")) == .owner && holder("waiting", settled: TodayFixtures.ts("11:00")) == .owner)
        // Of two that name it, the one that did something last.
        let two = engine {
            set(&$0, TodayKinds.session, "studio-e5", ["name": "First", "state": "running", "links": [.string(export)], "at": TodayFixtures.ts("09:00")])
            set(
                &$0, TodayKinds.session, "studio-e6", ["name": "Second", "state": "running", "links": [.string(export)], "at": TodayFixtures.ts("10:00")])
        }
        guard case let .session(latest) = two.holder(of: task(two, "s-export")) else { return #expect(Bool(false)) }
        #expect(latest.name == "Second")
    }

    @Test func waitingOnSomeoneAndGivingItToMeAreWrittenAtOnce() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: startEnvironment("11:30"), performsEffects: false)
        await startLoad(harness, "11:30")
        func engine(at clock: String = "11:30") async -> DayEngine {
            DayEngine(TodayPresenter.day(await harness.state, now: TodayFixtures.at(clock), calendar: TodayFixtures.calendar))
        }
        // "Waiting on…": the owner's word, a correction whose text is the person's name.
        await harness.send(.start(.waitOn(task: "s-latency", name: "Dana Whitfield")))
        var written = startWrites(harness)
        var entry = try #require(written.first?.entries.first)
        #expect(written.count == 1 && entry.kind == TodayKinds.correction && entry.method == .put)
        #expect(
            entry.properties
                == ["subject": ["ref": .string("\(TodayKinds.task)/s-latency")], "text": "Dana Whitfield", "reason": "waiting"])
        // At once on the device, before the write is sent: it is with Dana since now, off Next and on the page.
        var now = await engine()
        #expect(now.personHold(task(now, "s-latency")) == PersonHold(name: "Dana Whitfield", since: TodayFixtures.at("11:30")))
        #expect(now.away(task(now, "s-latency")) && !now.nextEntries.contains { $0.task.id == "s-latency" })
        #expect(now.notWithYou.waiting.map(\.id) == ["s-capacity", "s-latency"])
        // The opened task then says so, with "Give it to me", and the one chosen is the row drawn filled.
        let holding = try #require(now.holding(task(now, "s-latency")))
        #expect(holding.line == "Waiting on Dana since Thu 19 Nov")
        #expect(holding.give == ButtonPresentation("Give it to me", role: .quiet, command: .start(.giveToMe(task: "s-latency"))))
        #expect(holding.door?.options.selected?.name == "Dana Whitfield" && holding.door?.options.rows.contains { $0.suggested } == false)
        // The line that opens the list says who it stands at, as every such line does, with no Suggested pill.
        #expect(holding.door?.value == "Dana" && holding.door?.pills == [])
        // "Give it to me": the owner has it back, at once.
        harness.clearTrace()
        await harness.send(.start(.giveToMe(task: "s-latency")))
        written = startWrites(harness)
        entry = try #require(written.first?.entries.first)
        #expect(
            written.count == 1
                && entry.properties == ["subject": ["ref": .string("\(TodayKinds.task)/s-latency")], "text": "Give it to me", "reason": "withme"])
        now = await engine()
        #expect(now.holder(of: task(now, "s-latency")) == .owner && now.nextEntries.contains { $0.task.id == "s-latency" })
        #expect(now.holding(task(now, "s-latency"))?.line == nil && now.holding(task(now, "s-latency"))?.door?.value == "Dana")
        // Pressed again it writes nothing: nobody has it. Nor does a name of nothing, or a task that is not open.
        harness.clearTrace()
        await harness.send(.start(.giveToMe(task: "s-latency")))
        await harness.send(.start(.waitOn(task: "s-latency", name: "  ")))
        await harness.send(.start(.waitOn(task: "s-thanks-done", name: "Lena Fischer")))
        #expect(startWrites(harness).isEmpty)
        // Said again, it is with them again from then: the newest word stands, whichever landed.
        await harness.send(.start(.waitOn(task: "s-latency", name: "Dana Whitfield")))
        now = await engine()
        guard case .person = now.holder(of: task(now, "s-latency")) else { return #expect(Bool(false), "said again after it was taken back") }
    }

    @Test func waitingOnWritesTheNameExactlyAsARecordHasItAndNeverOneThatWasTyped() async throws {
        // The live read of the thread names a writer its own way, a handle here; the advice names the asker.
        let handle = "tomas.varga (Ops)"
        let harness = ControllerHarness(TodayFixtures.app, environment: startEnvironment("11:30"), performsEffects: false)
        await startLoad(harness, "11:30")
        let thread =
            TodayFixtures.pilotSince + [
                ThreadMessage(ts: TodayFixtures.slackTS("09:30"), at: TodayFixtures.at("09:30"), name: handle, text: "I can ask the pilot group."),
                // The asker again, as the thread writes her: one person, named once, by the first record that names her.
                ThreadMessage(ts: TodayFixtures.slackTS("09:35"), at: TodayFixtures.at("09:35"), name: "Lena", text: "Thanks, Tomas."),
            ]
        // The reply is opened, which reads its thread live, and the read lands.
        await harness.send(.start(.reply(task: "s-pilot")))
        await harness.deliver(.start(.threadRead(task: "s-pilot", for: .open, .read(thread, more: false), at: TodayFixtures.at("11:30"))))
        harness.clearTrace()
        func engine() async -> DayEngine {
            DayEngine(TodayPresenter.day(await harness.state, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        }
        var now = await engine()
        #expect(now.waitingPeople(task(now, "s-pilot")) == ["Lena Fischer", handle])
        let rows = try #require(now.holding(task(now, "s-pilot"))?.door?.options.rows)
        #expect(rows.map(\.command) == [.start(.waitOn(task: "s-pilot", name: "Lena Fischer")), .start(.waitOn(task: "s-pilot", name: handle))])
        // A name that was not offered is never written, however near: none is typed, and none is tidied.
        for typed in ["Tomas Varga", "tomas.varga", "TOMAS.VARGA (OPS)", " \(handle) ", "Lena", "Somebody Else", ""] {
            await harness.send(.start(.waitOn(task: "s-pilot", name: typed)))
        }
        #expect(startWrites(harness).isEmpty)
        // The one offered is written letter for letter.
        await harness.send(.start(.waitOn(task: "s-pilot", name: handle)))
        let entry = try #require(startWrites(harness).first?.entries.first)
        #expect(entry.properties == ["subject": ["ref": .string("\(TodayKinds.task)/s-pilot")], "text": .string(handle), "reason": "waiting"])
        now = await engine()
        #expect(now.personHold(task(now, "s-pilot"))?.name == handle && now.holding(task(now, "s-pilot"))?.door?.options.selected?.name == handle)
        // The way back does not read the name: anything said in the thread after his word brings it back,
        // whoever wrote it and however they are named there.
        #expect(now.away(task(now, "s-pilot")))
        let later = TodayCoreTests.engine("11:45") { state in
            Self.put(Self.word("w-pilot", "s-pilot", waitingOn: handle, at: TodayFixtures.at("11:30")), into: &state)
            var draft = ReplyDraft()
            draft.shown =
                thread + [
                    ThreadMessage(ts: TodayFixtures.slackTS("11:40"), at: TodayFixtures.at("11:40"), name: "T. Varga", text: "They can take it Monday.")
                ]
            state.starts.replies["s-pilot"] = draft
        }
        #expect(later.personHold(task(later, "s-pilot"))?.name == handle)
        #expect(!later.away(task(later, "s-pilot")) && later.back(task(later, "s-pilot")) == "T. wrote Thu 19 Nov")
    }

    @Test func aWordStillOnItsWayIsTheNewestAndIsSaidNow() throws {
        // A word the server has not stamped yet is newer than every one it has, and was said now.
        let landed = Self.word("w1", "s-latency", waitingOn: "Dana Whitfield", at: TodayFixtures.at("10:00"))
        let onItsWay = Self.word("w2", "s-latency", waitingOn: nil, at: nil)
        let back = TodayCoreTests.engine { state in
            Self.put(landed, into: &state)
            Self.put(onItsWay, into: &state)
        }
        #expect(back.holder(of: task(back, "s-latency")) == .owner)
        let waiting = TodayCoreTests.engine { Self.put(Self.word("w3", "s-latency", waitingOn: "Dana Whitfield", at: nil), into: &$0) }
        #expect(waiting.personHold(task(waiting, "s-latency")) == PersonHold(name: "Dana Whitfield", since: TodayFixtures.at("11:30")))
        // A stamp ahead of this device's clock is no later than now here: the task is never quiet-proof.
        let ahead = TodayCoreTests.engine { Self.put(Self.word("w4", "s-latency", waitingOn: "Dana Whitfield", at: TodayFixtures.at("11:45")), into: &$0) }
        #expect(ahead.personHold(task(ahead, "s-latency"))?.since == TodayFixtures.at("11:30"))
    }

    @Test func aTaskWaitedOnComesBackWhenSomethingIsSaidOrAfterThreeQuietDays() throws {
        let engine = engine()
        // Rule 8: three days with nothing said since the owner's word. The word still stands, and the task is back.
        let contract = task(engine, "s-contract")
        #expect(engine.quiet(contract) == "No answer from Ines since Sun 15 Nov" && engine.back(contract) == engine.quiet(contract))
        #expect(!engine.away(contract) && engine.holderLine(contract) == "Waiting on Ines since Sun 15 Nov")
        guard case .person = engine.holder(of: contract) else { return #expect(Bool(false)) }
        // Before the limit of seven, which a rule this late may not pass on a full day: every thing a rule names.
        func named(_ engine: DayEngine, _ id: String) -> DayEngine.NextEntry? {
            engine.nextCandidates(with: engine.nextFacts).first { $0.task.id == id }
        }
        let row = try #require(named(engine, "s-contract"))
        #expect(row.rule == .quiet && row.reason == "No answer from Ines since Sun 15 Nov")
        #expect(engine.quiet(task(engine, "s-capacity")) == nil && engine.back(task(engine, "s-capacity")) == nil)
        #expect(named(engine, "s-capacity") == nil)
        // To the minute: quiet at three days from the owner's word, not a minute before.
        func said(_ clock: String, day: Int, also: @escaping (inout TodayApp.State) -> Void = { _ in }) -> DayEngine {
            TodayCoreTests.engine { state in
                Self.put(Self.word("c-s-capacity", "s-capacity", waitingOn: "Andrei Popa", at: TodayFixtures.at(clock, day: day)), into: &state)
                // Nothing was said in the thread since: the check read no message later than the owner's word.
                set(&state, TodayKinds.advice, "s-capacity", ["holderSince": .null, "quietSince": .null])
                also(&state)
            }
        }
        let edge = said("11:31", day: -3)
        #expect(edge.quiet(task(edge, "s-capacity")) == nil && edge.away(task(edge, "s-capacity")))
        let over = said("11:30", day: -3)
        #expect(over.quiet(task(over, "s-capacity")) == "No answer from Andrei since Mon 16 Nov" && !over.away(task(over, "s-capacity")))

        // Something said in its thread after the owner's word brings it back at once, and its row says what.
        func back(_ edit: @escaping (inout TodayApp.State) -> Void) -> (line: String?, entry: DayEngine.NextEntry?) {
            let engine = TodayCoreTests.engine(edit: edit)
            let capacity = task(engine, "s-capacity")
            #expect((engine.back(capacity) != nil) == !engine.away(capacity))
            return (engine.back(capacity), named(engine, "s-capacity"))
        }
        // Who wrote, where the row's own live read of the thread shows the message.
        let live = back { state in
            var draft = ReplyDraft()
            draft.shown = [
                ThreadMessage(ts: TodayFixtures.slackTS("10:00", day: -1), at: TodayFixtures.at("10:00", day: -1), name: "Lena Fischer", text: "Earlier."),
                ThreadMessage(ts: TodayFixtures.slackTS("09:05"), at: TodayFixtures.at("09:05"), name: "Andrei Popa", text: "Here they are."),
            ]
            state.starts.replies["s-capacity"] = draft
        }
        // It stands where someone waiting does: the thread waits on the owner again.
        #expect(live.line == "Andrei wrote Thu 19 Nov" && live.entry?.rule == .waiting && live.entry?.reason == "Andrei wrote Thu 19 Nov")
        let mine = back { state in
            var draft = ReplyDraft()
            draft.shown = [ThreadMessage(ts: TodayFixtures.slackTS("09:05"), at: TodayFixtures.at("09:05"), name: "You", mine: true, text: "Any news?")]
            state.starts.replies["s-capacity"] = draft
        }
        #expect(mine.line == "You wrote Thu 19 Nov")
        // What was said before the owner's word brings nothing back.
        let before = back { state in
            var draft = ReplyDraft()
            draft.shown = [
                ThreadMessage(ts: TodayFixtures.slackTS("10:00", day: -1), at: TodayFixtures.at("10:00", day: -1), name: "Lena Fischer", text: "Earlier.")
            ]
            state.starts.replies["s-capacity"] = draft
        }
        #expect(before.line == nil && before.entry == nil)
        // Who wrote, where the check read it off the thread's last message: the one who took it, or the owner's own asking.
        let taken = back {
            set(
                &$0, TodayKinds.advice, "s-capacity",
                ["holderWhy": "taken", "holderSince": TodayFixtures.ts("09:05"), "quietSince": TodayFixtures.ts("09:05")])
        }
        #expect(taken.line == "Andrei wrote Thu 19 Nov")
        let asked = back {
            set(&$0, TodayKinds.advice, "s-capacity", ["holderSince": TodayFixtures.ts("09:05"), "quietSince": TodayFixtures.ts("09:05")])
        }
        #expect(asked.line == "You wrote Thu 19 Nov")
        // Else that something was: a check's sentence is a model's words, and names nobody here.
        let something = back {
            set(
                &$0, TodayKinds.advice, "s-capacity",
                ["holder": .null, "holderName": .null, "reason": "Andrei answered with the numbers.", "quietSince": TodayFixtures.ts("09:05")])
        }
        #expect(something.line == "Something new was said Thu 19 Nov")
        // A message dated after now is not believed.
        #expect(back { set(&$0, TodayKinds.advice, "s-capacity", ["quietSince": TodayFixtures.ts("09:05", day: 1)]) }.line == nil)
        // Where an earlier rule holds for it too, it stands under that rule and still says why it is back.
        let ruled = back {
            set(&$0, TodayKinds.advice, "s-capacity", ["holder": .null, "quietSince": TodayFixtures.ts("09:05")])
            set(&$0, TodayKinds.task, "s-capacity", ["dueDay": "2026-11-19"])
        }
        #expect(ruled.entry?.rule == .due && ruled.entry?.reason == "Something new was said Thu 19 Nov")
        let waited = said("11:30", day: -3) {
            set(&$0, TodayKinds.advice, "s-capacity", ["waiting": "Lena Fischer, since Wednesday 18 November"])
        }
        #expect(named(waited, "s-capacity")?.rule == .waiting && named(waited, "s-capacity")?.reason == "No answer from Andrei since Mon 16 Nov")
        // Said again after what was said, it is away again.
        let again = TodayCoreTests.engine { state in
            set(&state, TodayKinds.advice, "s-capacity", ["quietSince": TodayFixtures.ts("09:05")])
            Self.put(Self.word("c-again", "s-capacity", waitingOn: "Andrei Popa", at: TodayFixtures.at("09:30")), into: &state)
        }
        #expect(again.back(task(again, "s-capacity")) == nil && again.away(task(again, "s-capacity")))
    }

    @Test func aSessionThatNeedsTheOwnerIsARowOfNextAndOnePutAwayIsNeverShown() throws {
        let engine = engine()
        // Rule 4: a session that asked something, and one that ended unseen, the latest first. One looked at since is not back.
        let back = engine.sessionsBack
        #expect(back.map(\.id) == ["studio-c3", "studio-b2"])
        #expect(back.map(\.line) == ["Finished Tue 17 Nov 23:08", "Asked you something Tue 17 Nov 12:29"])
        #expect(back[1].question == "Should the old table be kept for one release, or dropped in the same change?" && back.allSatisfy(\.needsYou))
        #expect(back[1].open == ButtonPresentation("Open the session", glyph: .link, role: .primary, url: "https://agents.example.com/s/b2"))
        #expect(back[0].last == "Three roles hold write access they do not use." && back[0].place == "Claude Code on studio")
        // One that failed unseen is back as one that finished is.
        let failed = TodayCoreTests.engine { set(&$0, TodayKinds.session, "studio-c3", ["state": "failed"]) }
        #expect(failed.sessionsBack.first?.line == "Failed Tue 17 Nov 23:08")
        // Each is a row of Next under rule 4, and its button opens the session's own address. On a day that holds
        // no task, so the limit of seven cuts none.
        let alone: (inout TodayApp.State) -> Void = { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.task { state.linked.records[key] = nil }
        }
        let pane = TodayCoreTests.engine(edit: alone).pane
        let rows = pane.next.rows.filter { $0.rule == .session }
        #expect(rows.map(\.id) == ["session:studio-c3", "session:studio-b2"])
        #expect(rows.map(\.row.title) == ["Audit the export job's permissions", "Draft the migration plan"])
        #expect(
            rows.map(\.row.line) == ["Finished Tue 17 Nov 23:08", "Asked you something Tue 17 Nov 12:29"] && rows.allSatisfy { $0.row.glyph == .session })
        #expect(rows[1].step == FirstStep(.open, title: "Open", label: "Open the session", url: "https://agents.example.com/s/b2"))
        guard case let .session(card) = rows[1].row.body else { return #expect(Bool(false)) }
        #expect(card == back[1] && rows[1].step?.leaves == true && rows[1].step?.command == nil)
        // They stand where rule 4 does, in Next's one order: after what is due, who is waiting and what a meeting
        // is owed, and before what the plan picked, what is flagged and what was put off.
        let mixed = TodayCoreTests.engine { state in
            alone(&state)
            for (id, extra) in [("m-due", ["dueDay": "2026-11-19"] as [String: JSONValue]), ("m-off", ["deferrals": 2])] {
                let record = TodayFixtures.task(id, "A task", created: TodayFixtures.at("09:00", day: -3), extra: extra)
                state.linked.records[RecordFold.key(record.kind, record.id)] = record
            }
        }
        #expect(mixed.pane.next.rows.map(\.id) == ["task:m-due", "session:studio-c3", "session:studio-b2", "task:m-off"])
        #expect(mixed.nextEntries.map(\.task.id) == ["m-due", "m-off"], "the tasks of Next, for what reads only them")
        // With no address of its own the row opens in place, and has no button.
        let bare = TodayCoreTests.engine { state in
            alone(&state)
            set(&state, TodayKinds.session, "studio-b2", ["url": .null])
        }
        #expect(bare.pane.next.rows.first { $0.id == "session:studio-b2" }?.row.trailing == .opens)
        // One the owner put away at its host is never shown: not in Next, not on the page, though it asked something.
        #expect(!engine.sessionsBack.contains { $0.id == "studio-z9" } && !pane.next.rows.contains { $0.id == "session:studio-z9" })
        #expect(!engine.notWithYou.sessions.contains { $0.id == "studio-z9" })
        let settled = TodayCoreTests.engine {
            set(&$0, TodayKinds.session, "studio-b2", ["settledAt": TodayFixtures.ts("09:00")])
            set(&$0, TodayKinds.session, "studio-a1", ["settledAt": TodayFixtures.ts("09:00")])
        }
        #expect(settled.sessionsBack.map(\.id) == ["studio-c3"] && settled.notWithYou.sessions.isEmpty)
        #expect(settled.holder(of: task(settled, "s-upload")) == .owner, "a session put away holds no task")
        // A session counts toward the seven like any row: on the invented day, which is full, Next is seven.
        #expect(engine.pane.next.rows.count == DayEngine.nextLimit)
    }

    @Test func thePageOfWhatIsNotWithTheOwnerHasItsTwoGroups() throws {
        let page = engine().notWithYou
        #expect(page.title == "Not with you now" && page.waitingLabel == "Waiting on someone" && page.sessionsLabel == "In a session" && page.empty == nil)
        // Waiting on someone: who, since when the owner said so, and who is waiting on the owner for it.
        #expect(page.waiting.map(\.id) == ["s-capacity"], "the one whose person has been quiet is in Next, not here")
        let row = page.waiting[0]
        #expect(row.title == "Get the capacity numbers to Lena" && row.line == "Waiting on Andrei since Wed 18 Nov" && row.page == .task("s-capacity"))
        #expect(row.waiting == "Lena asked Wed 18 Nov 09:48")
        // On a list where every row has the button, a screen reader is told whose it is; the word drawn is the same.
        #expect(
            row.give
                == ButtonPresentation(
                    "Give it to me", role: .quiet, command: .start(.giveToMe(task: "s-capacity")), said: "Give it to me: Get the capacity numbers to Lena"))
        // In a session: the ones that run. One that asked or ended is in Next. A task named as its session is not said twice.
        #expect(page.sessions.map(\.id) == ["studio-a1"])
        let session = page.sessions[0]
        #expect(session.title == "Fix the flaky upload test" && session.line == "Running, last active today 11:28" && !session.needsYou)
        #expect(session.place == "Claude Code on studio" && session.last == "Removing the second retry and running the upload suite again.")
        #expect(session.tasks.isEmpty)
        #expect(session.open == ButtonPresentation("Open the session", glyph: .link, role: .secondary, url: "https://agents.example.com/s/a1"))
        let renamed = engine { set(&$0, TodayKinds.task, "s-upload", ["name": "Stop the upload test failing"]) }.notWithYou.sessions[0]
        #expect(renamed.tasks == [SessionRow.Held(id: "s-upload", title: "Stop the upload test failing")])
        // Its one line, at the head of the page of every open task, says how many, and opens the page. The day
        // draws no line of it.
        let line = try #require(engine().notWithYouLine)
        #expect(page.count == 2 && line.title == "Not with you now, 2" && line.opens == .page(.notWithYou) && line.glyph == .away)
        #expect(engine().openTasksPage.lines == [line] && !engine().pane.items.contains { $0.id == "line:notwithyou" })
        // The page of every open task says who has a task on its row.
        guard case let .openTasks(open) = engine().page(.openTasks) else { return #expect(Bool(false)) }
        let rows = Dictionary(open.everything.flatMap(\.rows).map { ($0.id, $0.line) }, uniquingKeysWith: { first, _ in first })
        #expect(rows["s-capacity"] == "Waiting on Andrei since Wed 18 Nov" && rows["s-upload"] == "In a session: Fix the flaky upload test")
        #expect(rows["s-contract"] == "No answer from Ines since Sun 15 Nov" && rows["s-latency"] == "Lena asked Wed 18 Nov 13:05")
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
        #expect(
            sent.text == "Friday works. I will send the agenda tomorrow." && sent.goes == "To Lena, direct message"
                && sent.approved == "You pressed Send at 11:43")
        #expect(sent.state == .sent && sent.status == "Sent." && sent.page == .task("s-thanks"))
        #expect(
            sent.link
                == SourceLink(
                    id: "message", title: "Slack", label: "Open the message in Slack", url: "https://example.slack.com/archives/D0LENA/p1795175000000200")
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
