import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateScreens
import SubstrateTesting
import Testing

@testable import TodayCore

// The send (proposal 111, "Answer"): every step of it and every way it can
// end, with the root's effects held and answered by the test, so each case
// is the order the effects are asked for in and what the records hold after.

private let pilot = "s-pilot"
private let words = "4.2. It passed the soak test, and the nightly has not."

/// One reply being sent, driven step by step.
private struct Sender {
    let harness: ControllerHarness<TodayApp>
    var clock: String
    /// The entries handed to the outbox that still wait in it, and the ones the server took: what its next look reports.
    var queue: [OutboxEntry] = []
    var landed: Set<UUID> = []

    static func make(_ clock: String = "11:30", edit: (inout TodayApp.State) -> Void = { _ in }) async -> Sender {
        // The harness moves the clock the root runs on: an outbox's report is acted on a moment after it comes.
        let time = TestClock(now: TodayFixtures.at(clock))
        let harness = ControllerHarness(TodayFixtures.app, clock: time, environment: startEnvironment(time), performsEffects: false)
        await startLoad(harness, clock, edit: edit)
        return Sender(harness: harness, clock: clock)
    }

    /// The instant on the root's clock, which keeping a receipt moves a moment on.
    var now: Date { harness.clock.now }

    var starts: [StartEffect] {
        harness.effects.compactMap { if case let .start(effect) = $0 { effect } else { nil } }
    }

    /// The effects of this part asked for since the trace was last cleared, but for what is kept on the device.
    var asked: [StartEffect] { starts.filter { if case .saveKept = $0 { false } else { true } } }

    func draft(_ task: String = pilot) async -> ReplyDraft? { await harness.state.starts.replies[task] }

    func card(_ task: String = pilot) async -> ReplyCard? {
        let day = TodayPresenter.day(await harness.state, now: now, calendar: TodayFixtures.calendar)
        return day.task(task).flatMap(DayEngine(day).reply)
    }

    func record(_ kind: String, _ id: String) async -> Record? { await harness.state.linked.records[RecordFold.key(kind, id)] }

    func receipts(of task: String = pilot) async -> [Receipt] {
        await harness.state.linked.records.values.compactMap(Receipt.init).filter { $0.task == task }.sorted { $0.id < $1.id }
    }

    /// Opens the reply and answers its live read.
    mutating func open(_ task: String = pilot, since: [ThreadMessage] = TodayFixtures.pilotSince) async {
        await harness.send(.start(.reply(task: task)))
        await harness.deliver(.start(.threadRead(task: task, for: .open, .read(since, more: false), at: now)))
        harness.clearTrace()
    }

    /// Send, then the ten seconds: answers the receipt's id.
    mutating func sendAndCount(_ task: String = pilot, text: String? = words) async throws -> String {
        await harness.send(.start(.send(task: task, text: text)))
        guard case let .count(_, receipt, until)? = asked.last else { throw Missing(what: "the ten seconds") }
        #expect(until == now.addingTimeInterval(10))
        await harness.deliver(.start(.due(task: task, receipt: receipt, at: now.addingTimeInterval(10))))
        return receipt
    }

    /// What the work of a write effect does: each write to the outbox, with ids, laid over at once.
    mutating func hand(_ writes: [LocalWrite]) async -> [LocalWrite] {
        var minted: [LocalWrite] = []
        for write in writes {
            let own = StartWrites.minted(write) { UUID() }
            queue += own.entries
            minted.append(own)
            await harness.deliver(.records(.wrote(own)))
        }
        return minted
    }

    /// The outbox says the server took these writes: they have left its queue, and landed.
    mutating func keep(_ writes: [LocalWrite]) async {
        let ids = Set(writes.flatMap(\.entries).map(\.id))
        queue.removeAll { ids.contains($0.id) }
        landed.formUnion(ids)
        await harness.deliver(.records(.queueReported(queue, landed: landed)))
        await harness.advance(by: 0.2)
    }

    /// The whole way to the post: Send, ten seconds, a clean read, the receipt kept. Answers the receipt's id.
    mutating func upToThePost(_ task: String = pilot) async throws -> String {
        let receipt = try await sendAndCount(task)
        await harness.deliver(.start(.threadRead(task: task, for: .send(receipt: receipt), .read([], more: false), at: now)))
        guard case let .write(writes)? = asked.last else { throw Missing(what: "the receipt") }
        let kept = await hand(writes)
        await keep(kept)
        guard case .post? = asked.last else { throw Missing(what: "the post") }
        return receipt
    }

    /// How the post ended, and the writes that followed handed to the outbox.
    mutating func end(_ receipt: String, _ outcome: PostOutcome, task: String = pilot) async -> [LocalWrite] {
        harness.clearTrace()
        await harness.deliver(.start(.posted(task: task, receipt: receipt, outcome, at: now.addingTimeInterval(11))))
        guard case let .write(writes)? = asked.last else { return [] }
        return await hand(writes)
    }
}

private struct Missing: Error { var what: String }

private let target = ReplyTarget(provider: "providers.substrate.reamde.dev/slack", channel: "D0LENA", words: "To Lena, direct message")

@Suite("A reply is sent", .timeLimit(.minutes(10)))
struct SendTests {
    @Test func openingTheReplyReadsTheThreadLiveAndShowsWhatWasSaidSince() async throws {
        var sender = await Sender.make()
        await sender.harness.send(.start(.reply(task: pilot)))
        // Read from the provider now, from the ask on: not from the mirror.
        #expect(sender.asked == [.readThread(task: pilot, for: .open, target: target, after: TodayFixtures.slackTS("18:55", day: -1))])
        var card = try #require(await sender.card())
        #expect(card.since?.reading == true && card.since?.note == "Reading the thread…")
        await sender.open()
        card = try #require(await sender.card())
        #expect(card.state == .writing && card.goes == "To Lena, direct message")
        #expect(card.ask.quote == "Which build should we give the pilot group on Monday?" && card.ask.line == "Lena Fischer, Wed 18 Nov 18:55")
        #expect(card.ask.links.map(\.title) == ["Slack", "Record"] && card.question == "Which build goes to the pilot: 4.2, or the nightly?")
        #expect(card.since?.lines.map(\.text) == ["No rush tonight. Tomorrow morning is fine.", "The pilot group asked again. Do you know yet?"])
        #expect(card.since?.lines.map(\.time) == ["Wed 19:20", "Thu 09:02"] && card.since?.lines.map(\.who) == ["Lena Fischer", "Lena Fischer"])
        #expect(card.since?.note == "Read at 11:30." && card.since?.label == "Since then")
        #expect(
            card.facts.map(\.quote) == ["4.2 passed the soak test on Tuesday. The nightly has not been through it."] && card.facts[0].source == "Slack, #launch"
        )
        #expect(card.field == ReplyCard.Field(label: "Your reply", text: "", placeholder: "Write your reply"))
        #expect(card.send == ButtonPresentation("Send", glyph: .send, role: .primary, command: .start(.send(task: pilot))) && card.copy == nil)
        // What is typed is kept, on the device too, and nothing is sent by typing.
        await sender.harness.send(.start(.typed(task: pilot, text: "4.2.")))
        #expect(await sender.card()?.field?.text == "4.2." && sender.asked.isEmpty)
        #expect(sender.starts.contains { if case let .saveKept(kept) = $0 { kept.drafts == [pilot: "4.2."] } else { false } })
        // A read that left older messages out says the thread holds more.
        await sender.harness.send(.start(.reply(task: pilot)))
        await sender.harness.deliver(.start(.threadRead(task: pilot, for: .open, .read(TodayFixtures.pilotSince, more: true), at: sender.now)))
        #expect(await sender.card()?.since?.note == "Read at 11:30. Only the latest are here: the thread holds more.")
        // A read that fails says so in place, and one with nothing new says that.
        var failed = await Sender.make()
        await failed.harness.send(.start(.reply(task: pilot)))
        await failed.harness.deliver(.start(.threadRead(task: pilot, for: .open, .failed("Slack did not answer in time."), at: failed.now)))
        #expect(await failed.card()?.since?.note == "Could not read the thread just now.")
        await failed.open(since: [])
        #expect(await failed.card()?.since?.note == "Nothing was said since. Read at 11:30.")
    }

    @Test func sendCountsTenSecondsThatTheSameButtonStops() async throws {
        var sender = await Sender.make()
        await sender.open()
        await sender.harness.send(.start(.send(task: pilot, text: " \(words)\n")))
        // Ten seconds, and nothing else: no read, no receipt, no post.
        guard case let .count(task, receipt, until)? = sender.asked.first, sender.asked.count == 1 else {
            return #expect(Bool(false), "Send only starts the ten seconds")
        }
        #expect(task == pilot && until == sender.now.addingTimeInterval(10) && receipt.count == 36)
        #expect(startWrites(sender.harness).isEmpty)
        #expect((await sender.receipts()).isEmpty)
        var card = try #require(await sender.card())
        #expect(card.state == .counting && card.send == nil && card.goes == "To Lena, direct message")
        #expect(card.field == ReplyCard.Field(text: words, locked: true), "the words go as they stand, trimmed")
        #expect(
            card.countdown?.began == sender.now && card.countdown?.ends == sender.now.addingTimeInterval(10) && card.countdown?.line == "Sending in 10 seconds")
        #expect(card.countdown?.stop == ButtonPresentation("Stop", role: .quiet, command: .start(.stop(task: pilot))))
        // A second press while it counts is the first.
        sender.harness.clearTrace()
        await sender.harness.send(.start(.send(task: pilot, text: "other words")))
        #expect(sender.asked.isEmpty)
        // Stop: the countdown is cancelled, and the field is the owner's again with its words.
        await sender.harness.send(.start(.stop(task: pilot)))
        #expect(sender.asked == [.stopCounting(task: pilot)])
        card = try #require(await sender.card())
        #expect(card.state == .writing && card.field?.text == words && card.send != nil && card.notice == nil)
        // The ten seconds ending after a stop sends nothing.
        sender.harness.clearTrace()
        await sender.harness.deliver(.start(.due(task: pilot, receipt: receipt, at: sender.now.addingTimeInterval(10))))
        #expect(sender.asked.isEmpty)
        #expect((await sender.draft())?.phase == .writing)
    }

    @Test func atZeroTheThreadIsReadTheReceiptKeptAndOnlyThenTheMessagePosted() async throws {
        var sender = await Sender.make()
        await sender.open()
        let receipt = try await sender.sendAndCount()
        // 1. The thread, live, from the newest message he was shown.
        #expect(sender.asked.last == .readThread(task: pilot, for: .send(receipt: receipt), target: target, after: TodayFixtures.slackTS("09:02")))
        #expect(await sender.card()?.state == .sending)
        #expect((await sender.card())?.sending == "Sending…")
        sender.harness.clearTrace()
        await sender.harness.deliver(.start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([], more: false), at: sender.now)))
        // 2. The receipt, in `sending`, under the id the device chose, before anything goes out.
        guard case let .write(writes)? = sender.asked.last, sender.asked.count == 1 else {
            return #expect(Bool(false), "the receipt is kept and nothing else is asked")
        }
        let create = try #require(writes.first?.entries.first)
        #expect(writes.count == 1 && create.kind == TodayKinds.receipt && create.recordID == receipt && create.method == .put && create.baseVersion == 0)
        #expect(
            create.properties
                == [
                    "task": .string("\(TodayKinds.task)/\(pilot)"), "act": "reply", "to": "To Lena, direct message", "text": .string(words),
                    "target": ["provider": "providers.substrate.reamde.dev/slack", "channel": "D0LENA"], "state": "sending", "approved": "send",
                    "at": .string(TodayFixtures.stamp(sender.now)),
                ])
        sender.harness.clearTrace()
        let handed = await sender.hand(writes)
        // Handed to the outbox, and still nothing is posted.
        #expect(startWrites(sender.harness) == handed && !sender.asked.contains { if case .post = $0 { true } else { false } })
        #expect((await sender.receipts()).map(\.state) == [.sending])
        // Kept on the device is not yet kept in the repository, and another write landing is not this one.
        let own = Set(handed.flatMap(\.entries).map(\.id))
        await sender.harness.deliver(.records(.enqueued(own, queue: sender.queue, landed: [])))
        await sender.harness.deliver(.records(.queueReported(sender.queue, landed: [UUID()])))
        await sender.harness.advance(by: 0.2)
        #expect(!sender.asked.contains { if case .post = $0 { true } else { false } })
        #expect(await sender.card()?.state == .sending)
        // 3. The repository holds it: the post, once, under the receipt's id.
        await sender.keep(handed)
        #expect(sender.asked == [.post(task: pilot, receipt: receipt, target: target, text: words)])
        // A post shares its key with nothing, so nothing ever cancels one.
        #expect(TodayFixtures.app.ownKey(of: .start(.post(task: pilot, receipt: receipt, target: target, text: words))) == "starts.post:\(receipt)")
        // 4 and 5. It answered that it posted: the receipt says so with the message's address, and the task is done.
        let after = await sender.end(receipt, .sent(ts: "1795174211.000300", url: "https://example.slack.com/archives/D0LENA/p1795174211000300"))
        #expect(after.count == 2)
        let settled = try #require(await sender.receipts().first)
        #expect(settled.state == .sent && settled.url == "https://example.slack.com/archives/D0LENA/p1795174211000300" && settled.ts == "1795174211.000300")
        #expect(await sender.record(TodayKinds.task, pilot)?["status"]?.text == "done")
        #expect(after[1].entries.map(\.recordID) == [pilot] && after[1].entries[0].properties == ["status": "done"])
        // As a tick finishes one: it is a row of what is done from this moment, and its reply says it went.
        #expect(await sender.harness.state.notes?.doneAt?[pilot] == sender.now.addingTimeInterval(11))
        #expect(await sender.draft() == nil)
        let card = try #require(await sender.card())
        #expect(card.state == .sent && card.sent == "Sent at 11:30." && card.sentLink?.url == "https://example.slack.com/archives/D0LENA/p1795174211000300")
        // The usual way back opens it again.
        sender.harness.clearTrace()
        await sender.harness.send(.reopen(pilot))
        #expect(startWrites(sender.harness).first?.entries.first?.properties == ["status": "open"])
    }

    @Test func aNewerMessageWithdrawsTheSendAndKeepsTheWords() async throws {
        var sender = await Sender.make()
        await sender.open()
        let receipt = try await sender.sendAndCount()
        sender.harness.clearTrace()
        let newer = ThreadMessage(ts: TodayFixtures.slackTS("11:30", 300), at: sender.now, name: "Lena Fischer", text: "Never mind, Tomas told me: 4.2.")
        // What the read gives back up to what he was shown is not new; what came after is.
        await sender.harness.deliver(
            .start(.threadRead(task: pilot, for: .send(receipt: receipt), .read(TodayFixtures.pilotSince + [newer], more: false), at: sender.now)))
        #expect(sender.asked.isEmpty, "nothing is kept and nothing goes out")
        #expect(startWrites(sender.harness).isEmpty)
        #expect((await sender.receipts()).isEmpty)
        let card = try #require(await sender.card())
        #expect(card.state == .writing && card.notice == "Lena Fischer wrote since. Not sent." && card.field?.text == words && card.send != nil)
        #expect(card.since?.lines.last?.text == "Never mind, Tomas told me: 4.2." && card.since?.lines.count == 3)
        // The owner's own message from another device withdraws it too.
        let receiptAgain = try await sender.sendAndCount()
        guard case let .readThread(_, _, _, after)? = sender.asked.last else { return #expect(Bool(false)) }
        #expect(after == newer.ts, "held against the newest message he has now been shown")
        let mine = ThreadMessage(ts: TodayFixtures.slackTS("11:31"), at: sender.now, name: "You", mine: true, text: "4.2, sent from my phone.")
        await sender.harness.deliver(.start(.threadRead(task: pilot, for: .send(receipt: receiptAgain), .read([mine], more: false), at: sender.now)))
        #expect(await sender.card()?.notice == "You wrote there since. Not sent.")
        #expect((await sender.receipts()).isEmpty)
        // A message that arrives while the ten seconds run stops them: he has not read it.
        var counting = await Sender.make()
        await counting.open()
        await counting.harness.send(.start(.send(task: pilot, text: words)))
        counting.harness.clearTrace()
        await counting.harness.deliver(.start(.threadRead(task: pilot, for: .open, .read(TodayFixtures.pilotSince + [newer], more: false), at: counting.now)))
        #expect(counting.asked == [.stopCounting(task: pilot)])
        #expect((await counting.card())?.notice == "Lena Fischer wrote since. Not sent.")
    }

    @Test func aReadThatFailsWithdrawsTheSend() async throws {
        var sender = await Sender.make()
        await sender.open()
        let receipt = try await sender.sendAndCount()
        sender.harness.clearTrace()
        await sender.harness.deliver(.start(.threadRead(task: pilot, for: .send(receipt: receipt), .failed("Slack did not answer in time."), at: sender.now)))
        #expect(sender.asked.isEmpty)
        #expect((await sender.receipts()).isEmpty)
        let card = try #require(await sender.card())
        #expect(card.state == .writing && card.notice == "Could not read the thread just now. Not sent." && card.field?.text == words)
        // A provider that turns out to have no live read withdraws it, and from then on the words are copied.
        let again = try await sender.sendAndCount()
        await sender.harness.deliver(.start(.threadRead(task: pilot, for: .send(receipt: again), .unavailable, at: sender.now)))
        let copied = try #require(await sender.card())
        #expect(copied.notice == "Could not read the thread just now. Not sent." && copied.send == nil && copied.goes == nil)
        #expect(
            copied.copy?.button
                == ButtonPresentation(
                    "Copy and open", glyph: .link, role: .primary, command: .start(.open(task: pilot)),
                    url: "https://example.slack.com/archives/D0LENA/p1795114500000100"))
        #expect(copied.copy?.text == words && copied.copy?.note == "This cannot be sent from here. Your words are copied, and Slack opens.")
        // The ten seconds ending long after they were due means the app was away: nothing goes out on the way back.
        var away = await Sender.make()
        await away.open()
        await away.harness.send(.start(.send(task: pilot, text: words)))
        guard case let .count(_, late, _)? = away.asked.last else { return #expect(Bool(false)) }
        away.harness.clearTrace()
        await away.harness.deliver(.start(.due(task: pilot, receipt: late, at: away.now.addingTimeInterval(600))))
        #expect(away.asked == [.stopCounting(task: pilot)], "nothing is read, kept or posted")
        #expect((await away.card())?.notice == "The app was away when the ten seconds ended. Not sent.")
        #expect((await away.card())?.field?.text == words)
        // A receipt the server refuses sends nothing: a message never goes out with no record of it.
        var refused = await Sender.make()
        await refused.open()
        let turned = try await refused.sendAndCount()
        await refused.harness.deliver(.start(.threadRead(task: pilot, for: .send(receipt: turned), .read([], more: false), at: refused.now)))
        guard case let .write(creates)? = refused.asked.last else { return #expect(Bool(false)) }
        var parked = await refused.hand(creates).flatMap(\.entries)
        for index in parked.indices { parked[index].parked = true }
        refused.harness.clearTrace()
        await refused.harness.deliver(.records(.queueReported(parked, landed: [])))
        await refused.harness.advance(by: 0.2)
        #expect(refused.asked.isEmpty)
        #expect(await refused.card()?.notice == "The server refused to keep a record of the send. Not sent.")
        #expect(await refused.card()?.field?.text == words)
        // Nor does one that is never heard of: after a minute and a half the send is given up on, with its words.
        var slow = await Sender.make()
        await slow.open()
        let waiting = try await slow.sendAndCount()
        await slow.harness.deliver(.start(.threadRead(task: pilot, for: .send(receipt: waiting), .read([], more: false), at: slow.now)))
        guard case let .write(pending)? = slow.asked.last else { return #expect(Bool(false)) }
        _ = await slow.hand(pending)
        slow.harness.clearTrace()
        await slow.harness.deliver(.ticked(slow.now.addingTimeInterval(60)))
        #expect(await slow.card()?.state == .sending)
        await slow.harness.deliver(.ticked(slow.now.addingTimeInterval(120)))
        #expect(!slow.asked.contains { if case .post = $0 { true } else { false } })
        #expect(await slow.draft()?.notice == "A record of the send could not be kept in time. Not sent.")
        // A device that cannot keep the receipt sends nothing.
        var unkept = await Sender.make()
        await unkept.open()
        let lost = try await unkept.sendAndCount()
        await unkept.harness.deliver(.start(.threadRead(task: pilot, for: .send(receipt: lost), .read([], more: false), at: unkept.now)))
        guard case let .write(writes)? = unkept.asked.last else { return #expect(Bool(false)) }
        let handed = await unkept.hand(writes)
        unkept.harness.clearTrace()
        await unkept.harness.deliver(.records(.notQueued(Set(handed.flatMap(\.entries).map(\.id)), "This iPhone could not keep the change.")))
        #expect(unkept.asked.isEmpty)
        #expect((await unkept.receipts()).isEmpty)
        #expect(await unkept.card()?.notice == "This device could not keep a record of the send. Not sent.")
    }

    @Test func aRefusedPostLeavesARefusedReceiptAndAnOpenTask() async throws {
        var sender = await Sender.make()
        await sender.open()
        let receipt = try await sender.upToThePost()
        let after = await sender.end(receipt, .refused("Slack cannot find this conversation. slack chat.postMessage refused: channel_not_found"))
        #expect(after.count == 1 && after[0].entries.map(\.kind) == [TodayKinds.receipt])
        let kept = try #require(await sender.receipts().first)
        #expect(kept.state == .refused && kept.error == "Slack cannot find this conversation. slack chat.postMessage refused: channel_not_found")
        #expect(await sender.record(TodayKinds.task, pilot)?["status"]?.text == "open")
        #expect((await sender.harness.state.notes?.doneAt?[pilot]) == nil)
        // The field is the owner's again with its words, and the row says why.
        let card = try #require(await sender.card())
        #expect(card.state == .writing && card.field?.text == words && card.send != nil && card.doubt == nil)
        #expect(card.notice == "Not sent. Slack cannot find this conversation. slack chat.postMessage refused: channel_not_found")
        // After a relaunch the receipt alone still gives the words back.
        let state = TodayFixtures.state(at: "11:40") { state in
            TodayFixtures.starts(&state)
            state.linked.records[RecordFold.key(TodayKinds.receipt, kept.id)] = Record(
                id: kept.id, kind: TodayKinds.receipt,
                properties: [
                    "task": .string("\(TodayKinds.task)/\(pilot)"), "text": .string(words), "state": "refused", "error": "Slack cannot find this conversation",
                    "at": TodayFixtures.ts("11:30"),
                ])
        }
        let later = DayEngine(TodayPresenter.day(state, now: TodayFixtures.at("11:40"), calendar: TodayFixtures.calendar))
        let again = try #require(later.day.task(pilot))
        let reopened = try #require(later.reply(again))
        #expect(reopened.field?.text == words && reopened.notice == "Not sent. Slack cannot find this conversation." && reopened.send != nil)
        // And a second Send is a second receipt: the first one's refusal does not block it.
        sender.harness.clearTrace()
        let second = try await sender.sendAndCount(text: nil)
        #expect(second != receipt)
    }

    @Test func aTimeoutLeavesTheReceiptUnknownAndOffersNoSecondSend() async throws {
        var sender = await Sender.make()
        await sender.open()
        let receipt = try await sender.upToThePost()
        let after = await sender.end(receipt, .unknown("Slack did not answer in time. Try again."))
        #expect(after.count == 1 && after[0].entries.first?.properties == ["state": "unknown", "error": "Slack did not answer in time. Try again."])
        #expect((await sender.receipts()).map(\.state) == [.unknown])
        #expect((await sender.record(TodayKinds.task, pilot))?["status"]?.text == "open")
        // The row says it may have gone, links the thread, and has no field and no Send.
        var card = try #require(await sender.card())
        #expect(card.state == .doubt && card.send == nil && card.field == nil && card.countdown == nil && card.copy == nil)
        #expect(card.doubt?.line == "This may have gone." && card.doubt?.text == words && card.doubt?.note == "Slack did not answer in time. Try again.")
        #expect(card.doubt?.link?.url == "https://example.slack.com/archives/D0LENA/p1795114500000100" && card.goes == "To Lena, direct message")
        #expect(card.doubt?.check == ButtonPresentation("Check the thread", command: .start(.check(task: pilot))) && card.doubt?.notGone == nil)
        // Send, however it is pressed, is refused in words: nothing counts down and nothing is written.
        sender.harness.clearTrace()
        await sender.harness.send(.start(.send(task: pilot, text: "again")))
        #expect(sender.asked.isEmpty && startWrites(sender.harness).isEmpty)
        #expect(await sender.draft()?.notice == "An earlier reply may have gone. Check the thread before you send another.")
        // "It did not go" is not his to say before the thread was read.
        await sender.harness.send(.start(.didNotGo(task: pilot)))
        #expect(startWrites(sender.harness).isEmpty)
        #expect((await sender.receipts()).map(\.state) == [.unknown])
        // It settles by a live read: from a little before the receipt's time, for the clocks' sake.
        await sender.harness.send(.start(.check(task: pilot)))
        let from = TodayFixtures.stamp(sender.now.addingTimeInterval(-Receipt.skew))
        #expect(sender.asked == [.readThread(task: pilot, for: .settle(receipt: receipt), target: target, after: from)])
        #expect(await sender.card()?.doubt?.checking == true)
        #expect((await sender.card())?.doubt?.note == "Looking for it in the thread…")
        // His words are there after the receipt's time: it went, and its task is done.
        sender.harness.clearTrace()
        let mine = ThreadMessage(ts: TodayFixtures.slackTS("11:30", 500), at: sender.now.addingTimeInterval(11), name: "You", mine: true, text: words)
        await sender.harness.deliver(
            .start(.threadRead(task: pilot, for: .settle(receipt: receipt), .read([mine], more: false), at: sender.now.addingTimeInterval(60))))
        guard case let .write(writes)? = sender.asked.last else { return #expect(Bool(false), "found: the receipt is settled") }
        _ = await sender.hand(writes)
        let settled = try #require(await sender.receipts().first)
        #expect(settled.state == .sent && settled.ts == mine.ts && settled.error == nil)
        #expect(await sender.record(TodayKinds.task, pilot)?["status"]?.text == "done")
        #expect((await sender.draft()) == nil)
        card = try #require(await sender.card())
        #expect(card.state == .sent)
    }

    @Test func whatTheThreadDoesNotHoldIsTheOwnersToSayDidNotGo() async throws {
        var sender = await Sender.make()
        await sender.open()
        let receipt = try await sender.upToThePost()
        _ = await sender.end(receipt, .unknown("Slack did not answer in time."))
        await sender.harness.send(.start(.check(task: pilot)))
        sender.harness.clearTrace()
        // Someone else's message, and his own other words: not it.
        let others = [
            ThreadMessage(ts: TodayFixtures.slackTS("11:31"), at: sender.now.addingTimeInterval(60), name: "Lena Fischer", text: words),
            ThreadMessage(ts: TodayFixtures.slackTS("11:32"), at: sender.now.addingTimeInterval(120), name: "You", mine: true, text: "Something else."),
        ]
        await sender.harness.deliver(
            .start(.threadRead(task: pilot, for: .settle(receipt: receipt), .read(others, more: false), at: TodayFixtures.at("11:33"))))
        #expect(sender.asked.isEmpty, "not found settles nothing by itself")
        #expect((await sender.receipts()).map(\.state) == [.unknown])
        var card = try #require(await sender.card())
        #expect(card.state == .doubt && card.doubt?.note == "Looked at 11:33: your reply is not in the thread." && card.doubt?.checking == false)
        #expect(card.doubt?.notGone == ButtonPresentation("It did not go", role: .quiet, command: .start(.didNotGo(task: pilot))))
        // A read that fails leaves it in doubt, and says so.
        await sender.harness.send(.start(.check(task: pilot)))
        await sender.harness.deliver(.start(.threadRead(task: pilot, for: .settle(receipt: receipt), .failed("offline"), at: nil)))
        #expect(await sender.card()?.doubt?.note == "Could not read the thread just now.")
        // "It did not go": the receipt is refused, by his word, and the field comes back with the text.
        sender.harness.clearTrace()
        await sender.harness.send(.start(.didNotGo(task: pilot)))
        let written = startWrites(sender.harness)
        #expect(written.count == 1 && written[0].entries.first?.properties == ["state": "refused", "error": "You said it did not go."])
        #expect((await sender.receipts()).map(\.state) == [.refused])
        #expect((await sender.record(TodayKinds.task, pilot))?["status"]?.text == "open")
        card = try #require(await sender.card())
        #expect(card.state == .writing && card.field?.text == words && card.send != nil && card.doubt == nil)
    }

    @Test func aSendingReceiptFoundWhenTheAppStartsIsUnknown() async throws {
        // The app closed while a reply was on its way: its receipt is still `sending`.
        let stale = Record(
            id: "0193a1b2-0000-7000-8000-000000000b07", kind: TodayKinds.receipt,
            properties: [
                "task": .string("\(TodayKinds.task)/\(pilot)"), "act": "reply", "to": "To Lena, direct message", "text": .string(words),
                "target": ["provider": "providers.substrate.reamde.dev/slack", "channel": "D0LENA"], "state": "sending", "approved": "send",
                "at": TodayFixtures.ts("11:20"),
            ], version: 1)
        let harness = ControllerHarness(TodayFixtures.app, environment: startEnvironment("11:30"), performsEffects: false)
        let state = TodayFixtures.state(at: "11:30") { state in
            TodayFixtures.starts(&state)
            state.linked.records[RecordFold.key(stale.kind, stale.id)] = stale
        }
        await harness.deliver(.discovered(state.discovery ?? TodayFixtures.discovery))
        await harness.deliver(.records(.linked(LinkSnapshot(phase: .signedIn, server: TodayFixtures.server, online: true))))
        await harness.deliver(.records(.loaded(Array(state.linked.records.values), cursor: nil, queue: [])))
        var sender = Sender(harness: harness, clock: "11:30")
        // Marked as in doubt, once, and looked for in its thread at once.
        let marks = sender.asked.compactMap { effect -> [LocalWrite]? in if case let .write(writes) = effect { writes } else { nil } }
        #expect(marks.count == 1 && marks[0].count == 1)
        #expect(marks[0][0].entries.first?.recordID == stale.id)
        #expect(marks[0][0].entries.first?.properties == ["state": "unknown", "error": "The app closed before the send answered."])
        #expect(sender.asked.contains { if case .readThread(pilot, .settle(receipt: stale.id), _, _) = $0 { true } else { false } })
        // Before the write is even made it counts as in doubt: no second Send.
        #expect(await sender.card()?.state == .doubt)
        _ = await sender.hand(marks[0])
        #expect((await sender.receipts()).map(\.state) == [.unknown])
        // The records arriving again mark nothing a second time.
        harness.clearTrace()
        await harness.deliver(.records(.loaded(Array(await harness.state.linked.records.values), cursor: nil, queue: sender.queue)))
        #expect(!sender.asked.contains { if case .write = $0 { true } else { false } })
        // One of this run that is on its way is not in doubt, and one another device left long ago is.
        var live = await Sender.make()
        await live.open()
        let receipt = try await live.upToThePost()
        live.harness.clearTrace()
        await live.harness.deliver(.ticked(live.now.addingTimeInterval(600)))
        #expect(!live.asked.contains { if case .write = $0 { true } else { false } })
        #expect((await live.card())?.state == .sending)
        #expect((await live.receipts()).map(\.id) == [receipt])
        let other = await Sender.make { state in
            var old = stale
            old.properties["at"] = TodayFixtures.ts("09:00")
            state.linked.records[RecordFold.key(old.kind, old.id)] = old
        }
        // (At its own start it marks what it finds, as above.) A later look does the same for one that arrives after.
        await other.harness.deliver(
            .records(
                .changed(
                    RecordFold.key(stale.kind, "r-late"),
                    {
                        var late = stale
                        late.id = "r-late"
                        late.properties["at"] = TodayFixtures.ts("11:00")
                        return late
                    }())))
        other.harness.clearTrace()
        await other.harness.deliver(.ticked(other.now.addingTimeInterval(60)))
        #expect(
            other.asked.contains {
                if case let .write(writes) = $0 {
                    writes.flatMap(\.entries).contains { $0.recordID == "r-late" && $0.properties?["state"] == "unknown" }
                } else {
                    false
                }
            })
    }

    @Test func theTaskClosesOnSentAloneAndASuggestionAsAlreadyDone() async throws {
        // A suggestion, with a step still open under it: answered, it is "Already done" and its step goes with it.
        let suggestion: (inout TodayApp.State) -> Void = { state in
            state.linked.records[RecordFold.key(TodayKinds.task, pilot)]?.properties["status"] = "proposed"
            let step = TodayFixtures.task(
                "s-pilot-step", "Check the soak results", created: TodayFixtures.at("09:00"), extra: ["parent": .string("\(TodayKinds.task)/\(pilot)")])
            state.linked.records[RecordFold.key(step.kind, step.id)] = step
        }
        var sender = await Sender.make(edit: suggestion)
        await sender.open()
        var receipt = try await sender.upToThePost()
        var after = await sender.end(receipt, .sent(ts: "1795174211.000300", url: nil))
        #expect(after.count == 2 && after[1].entries.map(\.recordID) == ["s-pilot-step", pilot], "the step first, then the task, in one write")
        #expect(after[1].entries.allSatisfy { $0.properties == ["status": "done"] && $0.batch == LocalWrite.batch(TodayKinds.task, pilot) })
        #expect(await sender.record(TodayKinds.task, pilot)?["status"]?.text == "done")
        #expect((await sender.record(TodayKinds.task, "s-pilot-step"))?["status"]?.text == "done")
        // Finished, and not something done today: as "Already done" is counted.
        #expect(await sender.harness.state.notes?.suggestedDone?.contains(pilot) == true)
        #expect((await sender.harness.state.notes?.doneAt?[pilot]) == nil)
        // An open task with a step: both are rows of what is done from this moment.
        var open = await Sender.make { state in
            suggestion(&state)
            state.linked.records[RecordFold.key(TodayKinds.task, pilot)]?.properties["status"] = "open"
        }
        await open.open()
        receipt = try await open.upToThePost()
        after = await open.end(receipt, .sent(ts: "1795174211.000300", url: nil))
        #expect(Set((await open.harness.state.notes?.doneAt ?? [:]).keys).isSuperset(of: [pilot, "s-pilot-step"]))
        // Refused and unknown close nothing, in the records or in the day's notes.
        for outcome in [PostOutcome.refused("no"), .unknown("perhaps")] {
            var other = await Sender.make()
            await other.open()
            let receipt = try await other.upToThePost()
            let after = await other.end(receipt, outcome)
            #expect(after.flatMap(\.entries).allSatisfy { $0.kind == TodayKinds.receipt })
            #expect(await other.record(TodayKinds.task, pilot)?["status"]?.text == "open")
            #expect((await other.harness.state.notes?.doneAt?[pilot]) == nil)
        }
        // A task someone finished meanwhile is not written again: the receipt alone is settled.
        var done = await Sender.make()
        await done.open()
        receipt = try await done.upToThePost()
        await done.harness.deliver(
            .records(
                .changed(
                    RecordFold.key(TodayKinds.task, pilot),
                    {
                        var record = TodayFixtures.startRecords.first { $0.id == pilot && $0.kind == TodayKinds.task }!
                        record.properties["status"] = "done"
                        return record
                    }())))
        after = await done.end(receipt, .sent(ts: "1795174211.000300", url: nil))
        #expect(after.count == 1 && after[0].entries.first?.kind == TodayKinds.receipt)
    }

    @Test func offlineSendIsRefusedInWordsAndNothingIsQueued() async throws {
        var sender = await Sender.make()
        await sender.open()
        await sender.harness.deliver(.records(.linked(LinkSnapshot(phase: .signedIn, server: TodayFixtures.server, online: false))))
        sender.harness.clearTrace()
        await sender.harness.send(.start(.send(task: pilot, text: words)))
        #expect(sender.asked.isEmpty)
        #expect(startWrites(sender.harness).isEmpty)
        #expect((await sender.receipts()).isEmpty)
        var card = try #require(await sender.card())
        #expect(card.state == .writing && card.notice == "You are offline. Not sent, and nothing is queued." && card.field?.text == words)
        // Back online nothing goes by itself: Send is the owner's to press again.
        await sender.harness.deliver(.records(.linked(LinkSnapshot(phase: .signedIn, server: TodayFixtures.server, online: true))))
        #expect(!sender.asked.contains { if case .count = $0 { true } else { false } })
        #expect((await sender.draft())?.phase == .writing)
        // Nothing to send, and a task that is gone, send nothing either.
        sender.harness.clearTrace()
        await sender.harness.send(.start(.send(task: pilot, text: "  ")))
        await sender.harness.send(.start(.send(task: "no-such-task", text: words)))
        #expect(sender.asked.isEmpty)
        card = try #require(await sender.card())
        #expect(card.notice == "There is nothing to send yet.")
        // Signed out, the same.
        await sender.harness.deliver(.records(.linked(LinkSnapshot(phase: .signedOut, server: TodayFixtures.server, online: true))))
        sender.harness.clearTrace()
        await sender.harness.send(.start(.send(task: pilot, text: words)))
        #expect(sender.asked.isEmpty)
        #expect((await sender.draft())?.notice == "You are signed out. Not sent.")
    }

    @Test func whereNothingCanSendItTheWordsAreCopiedAndThePlaceOpens() async throws {
        // Made from a mail: no function takes a reply to it.
        let sender = await Sender.make()
        await sender.harness.send(.start(.reply(task: "s-auditor")))
        #expect(sender.asked.isEmpty, "there is no thread to read live")
        await sender.harness.send(.start(.typed(task: "s-auditor", text: "The review is attached.")))
        let card = try #require(await sender.card("s-auditor"))
        #expect(card.state == .writing && card.send == nil && card.goes == nil && card.since == nil && card.field?.text == "The review is attached.")
        #expect(card.ask.line == "Maya Keller, Thu 19 Nov 08:05")
        let copy = try #require(card.copy)
        #expect(copy.text == "The review is attached." && copy.note == "This cannot be sent from here. Your words are copied, and Gmail opens.")
        #expect(copy.button.title == "Copy and open" && copy.button.url == "https://mail.google.com/mail/u/owner@example.com/#all/18c2f0a1b2c30051")
        // Its button opens the place and has the core remember he went: a return point, and no receipt.
        sender.harness.clearTrace()
        await sender.harness.send(try #require(copy.button.command))
        let written = startWrites(sender.harness)
        #expect(written.count == 1)
        #expect(written[0].entries.first?.kind == TodayKinds.returnpoint)
        #expect((await sender.receipts(of: "s-auditor")).isEmpty)
        // Send on it is refused in words.
        await sender.harness.send(.start(.send(task: "s-auditor", text: "The review is attached.")))
        #expect(await sender.draft("s-auditor")?.notice == "This cannot be sent from here. Copy it and open the place.")
        // A task with no reply at all has no card.
        #expect(await sender.card("s-export") == nil)
        #expect((await sender.card("t-pharmacy")) == nil)
    }

    @Test func aSignInThatChangesMidwayEndsWhatWasOnItsWayInWords() {
        let app = TodayFixtures.app
        // A post whose answer was dropped may have gone; a read that never answered did not read.
        #expect(
            app.ended(bySessionChange: .start(.post(task: pilot, receipt: "r-1", target: target, text: words)))
                == .start(.posted(task: pilot, receipt: "r-1", .unknown("The sign-in changed while this was being sent."), at: nil)))
        #expect(
            app.ended(bySessionChange: .start(.readThread(task: pilot, for: .send(receipt: "r-1"), target: target, after: nil)))
                == .start(.threadRead(task: pilot, for: .send(receipt: "r-1"), .failed("The sign-in changed while the thread was being read."), at: nil)))
        #expect(app.ended(bySessionChange: .start(.readPlaces(["a"]))) == .start(.placesRead([:], none: [], failed: ["a"])))
        // The ten seconds ask the server for nothing, and a write is the outbox's.
        #expect(app.ended(bySessionChange: .start(.count(task: pilot, receipt: "r-1", until: .distantFuture))) == nil)
        #expect(app.ended(bySessionChange: .readUsage) == nil)
        // Each kind of work has a key of its own, so a read never cancels a countdown and nothing cancels a post.
        let keys = [
            StartEffect.readThread(task: pilot, for: .open, target: target, after: nil),
            .readThread(task: pilot, for: .send(receipt: "r-1"), target: target, after: nil),
            .readThread(task: pilot, for: .settle(receipt: "r-1"), target: target, after: nil),
            .count(task: pilot, receipt: "r-1", until: .distantFuture), .post(task: pilot, receipt: "r-1", target: target, text: words),
        ].map { app.ownKey(of: .start($0)) }
        #expect(Set(keys).count == 5 && !keys.contains(nil))
        #expect(app.ownKey(of: .start(.stopCounting(task: pilot))) == app.ownKey(of: .start(.count(task: pilot, receipt: "r-2", until: .distantPast))))
        #expect(app.ownKey(of: .start(.write([]))) == nil)
    }

    @Test func whatWasTypedIsThereAfterARelaunchAndASendThatWasCountingIsNot() async throws {
        // What the device kept: where replies go and one draft. The countdown it was in is not kept: it never went.
        let harness = ControllerHarness(TodayFixtures.app, environment: startEnvironment("11:30"), performsEffects: false)
        await startLoad(harness, "11:30", kept: StartsKept(places: TodayFixtures.places, drafts: [pilot: "4.2, I think."]))
        let sender = Sender(harness: harness, clock: "11:30")
        let card = try #require(await sender.card())
        #expect(card.state == .writing && card.field?.text == "4.2, I think." && card.countdown == nil)
        // A draft kept says only its words.
        var draft = ReplyDraft()
        draft.text = words
        draft.phase = .counting(ReplyDraft.Sending(receipt: "r", target: target, text: words, since: TodayFixtures.at("11:30")))
        var state = StartsState()
        state.replies = [pilot: draft, "empty": ReplyDraft()]
        let kept = StartsKept(state)
        #expect(kept.drafts == [pilot: words])
        #expect(try JSONDecoder().decode(StartsKept.self, from: Data("{}".utf8)) == StartsKept())
        // What an earlier build kept of the state reads with the new part empty.
        #expect(try JSONDecoder().decode(StartsState.self, from: Data("{}".utf8)) == StartsState())
    }
}
