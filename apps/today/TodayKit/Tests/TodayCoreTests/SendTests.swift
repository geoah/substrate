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

/// One reply being sent, driven step by step. Every instant an answer carries is the test's to say: the root
/// weighs what it is handed, so a test hands a late one and no clock is moved to make it so.
private struct Sender {
    let harness: ControllerHarness<TodayApp>
    var clock: String
    /// The entries handed to the outbox that still wait in it, and the ones the server took: what its next look reports.
    var queue: [OutboxEntry] = []
    var landed: Set<UUID> = []
    /// When the ten seconds of the last send ended.
    var zero = Date.distantPast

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

    /// Whether a post was asked for since the trace was last cleared.
    var posts: Bool { asked.contains { if case .post = $0 { true } else { false } } }

    /// The writes this part asked for since the trace was last cleared, flat.
    var writes: [LocalWrite] { asked.flatMap { effect -> [LocalWrite] in if case let .write(writes) = effect { writes } else { [] } } }

    func draft(_ task: String = pilot) async -> ReplyDraft? { await harness.state.starts.replies[task] }

    func card(_ task: String = pilot) async -> ReplyCard? {
        let day = TodayPresenter.day(await harness.state, now: now, calendar: TodayFixtures.calendar)
        return day.task(task).flatMap(DayEngine(day).reply)
    }

    func record(_ kind: String, _ id: String) async -> Record? { await harness.state.linked.records[RecordFold.key(kind, id)] }

    func receipts(of task: String = pilot) async -> [Receipt] {
        await harness.state.linked.records.values.compactMap(Receipt.init).filter { $0.task == task }.sorted { ($0.at, $0.id) < ($1.at, $1.id) }
    }

    /// Opens the reply and answers its live read.
    mutating func open(_ task: String = pilot, since: [ThreadMessage] = TodayFixtures.pilotSince) async {
        await harness.send(.start(.reply(task: task)))
        await harness.deliver(.start(.threadRead(task: task, for: .open, .read(since, more: false), at: now)))
        harness.clearTrace()
    }

    /// Send, then the ten seconds, ended on time: answers the receipt's id. The receipt is then asked to be kept.
    mutating func sendAndCount(_ task: String = pilot, text: String? = words) async throws -> String {
        await harness.send(.start(.send(task: task, text: text)))
        guard case let .count(_, receipt, until)? = asked.last else { throw Missing(what: "the ten seconds") }
        #expect(until == now.addingTimeInterval(10))
        zero = until
        await harness.deliver(.start(.due(task: task, receipt: receipt, at: zero)))
        return receipt
    }

    /// What the work of a write effect does, and the outbox's answer to it: each write laid over at once with ids
    /// of its own, then said to be queued on the device.
    mutating func hand(_ writes: [LocalWrite]) async -> [LocalWrite] {
        var minted: [LocalWrite] = []
        for write in writes {
            let own = StartWrites.minted(write) { UUID() }
            queue += own.entries
            minted.append(own)
            await harness.deliver(.records(.wrote(own)))
            await harness.deliver(.records(.enqueued(Set(own.entries.map(\.id)), queue: queue, landed: landed)))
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

    /// Zero, the receipt handed to the outbox and taken by the server: the thread is then read for the last time.
    mutating func upToTheRead(_ task: String = pilot) async throws -> String {
        let receipt = try await sendAndCount(task)
        guard case let .write(writes)? = asked.last else { throw Missing(what: "the receipt") }
        let kept = await hand(writes)
        await keep(kept)
        guard case .readThread(_, .send(receipt: receipt), _, _)? = asked.last else { throw Missing(what: "the read at the moment of sending") }
        return receipt
    }

    /// The whole way to the post: Send, ten seconds, the receipt kept, a clean read a second after zero. Answers
    /// the receipt's id.
    mutating func upToThePost(_ task: String = pilot) async throws -> String {
        let receipt = try await upToTheRead(task)
        await harness.deliver(.start(.threadRead(task: task, for: .send(receipt: receipt), .read([], more: false), at: zero.addingTimeInterval(1))))
        guard case .post? = asked.last else { throw Missing(what: "the post") }
        return receipt
    }

    /// How the post ended, two seconds after zero, and the writes that followed handed to the outbox.
    mutating func end(_ receipt: String, _ outcome: PostOutcome, task: String = pilot) async -> [LocalWrite] {
        harness.clearTrace()
        await harness.deliver(.start(.posted(task: task, receipt: receipt, outcome, at: zero.addingTimeInterval(2))))
        guard case let .write(writes)? = asked.last else { return [] }
        return await hand(writes)
    }

    /// The server's copy of a task changes: ticked done or dropped, here or on another device.
    func close(_ task: String = pilot, as status: String) async {
        guard var record = await record(TodayKinds.task, task) else { return }
        record.properties["status"] = .string(status)
        await harness.deliver(.records(.changed(RecordFold.key(TodayKinds.task, task), record)))
        await harness.advance(by: 0.2)
    }
}

private struct Missing: Error { var what: String }

/// Where the pilot reply goes: into the conversation, so its reads name the asked message.
private let target = ReplyTarget(
    provider: "providers.substrate.reamde.dev/slack", channel: "D0LENA", message: TodayFixtures.slackTS("18:55", day: -1), words: "To Lena, direct message")
/// Where a reply that may have gone is looked for: the conversation it went into, by no message.
private let lookTarget = ReplyTarget(provider: "providers.substrate.reamde.dev/slack", channel: "D0LENA", words: "To Lena, direct message")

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
        #expect(card.ask.quote == "Which build should we give the pilot group on Monday?" && card.ask.line == "Lena, Wed 18 Nov 18:55")
        #expect(card.ask.links.map(\.title) == ["Slack", "Record"] && card.question == "Which build goes to the pilot: 4.2, or the nightly?")
        #expect(card.since?.lines.map(\.text) == ["No rush tonight. Tomorrow morning is fine.", "The pilot group asked again. Do you know yet?"])
        // A person's whole name once, then their first name.
        #expect(card.since?.lines.map(\.time) == ["Wed 18 Nov 19:20", "today 09:02"] && card.since?.lines.map(\.who) == ["Lena Fischer", "Lena"])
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

    /// Wherever a read's answer is taken, a message is one message by its id: twice in an answer, it is shown
    /// once, in its place, and counted once.
    @Test func aMessageAnsweredTwiceIsShownAndCountedOnce() async throws {
        var sender = await Sender.make()
        let since = TodayFixtures.pilotSince
        // Out of order and with one of them twice, as two chained reads may answer.
        await sender.open(since: [since[1], since[0], since[1]])
        #expect(await sender.draft()?.shown.map(\.ts) == since.map(\.ts))
        #expect(await sender.card()?.since?.lines.map(\.id) == since.map(\.ts))
        // At the moment of sending, a newer message that came twice is one line more, not two.
        let receipt = try await sender.upToTheRead()
        let newer = ThreadMessage(ts: TodayFixtures.slackTS("11:30", 300), at: sender.now, name: "Lena Fischer", text: "Never mind.")
        await sender.harness.deliver(
            .start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([newer, since[1], newer], more: false), at: sender.zero.addingTimeInterval(1))))
        #expect(await sender.draft()?.shown.map(\.ts) == since.map(\.ts) + [newer.ts])
        #expect(await sender.card()?.notice == "Lena Fischer wrote since. Not sent.")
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
        // The button's word is "Stop"; a screen reader is told whose reply it stops, since two may count at once.
        #expect(
            card.countdown?.stop
                == ButtonPresentation("Stop", role: .quiet, command: .start(.stop(task: pilot)), said: "Stop sending your reply to Lena"))
        #expect(card.countdown?.stop.title == "Stop" && card.countdown?.stop.spoken == "Stop sending your reply to Lena")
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

    @Test func atZeroTheReceiptIsKeptThenTheThreadIsReadAndTheMessagePostedAtOnce() async throws {
        var sender = await Sender.make()
        await sender.open()
        let receipt = try await sender.sendAndCount()
        // 1. The receipt, in `sending`, under the id the device chose, before anything is read or goes out.
        guard case let .write(writes)? = sender.asked.last else { return #expect(Bool(false), "the receipt is kept first") }
        #expect(!sender.posts && !sender.asked.contains { if case .readThread = $0 { true } else { false } })
        let create = try #require(writes.first?.entries.first)
        #expect(writes.count == 1 && create.kind == TodayKinds.receipt && create.recordID == receipt && create.method == .put && create.baseVersion == 0)
        #expect(
            create.properties
                == [
                    "task": .string("\(TodayKinds.task)/\(pilot)"), "act": "reply", "to": "To Lena, direct message", "text": .string(words),
                    // Where it goes, and after which message: the newest one he had been shown when he pressed Send.
                    "target": ["provider": "providers.substrate.reamde.dev/slack", "channel": "D0LENA", "after": .string(TodayFixtures.slackTS("09:02"))],
                    "state": "sending", "approved": "send", "at": .string(TodayFixtures.stamp(sender.now)),
                ])
        #expect(await sender.card()?.state == .sending)
        #expect((await sender.card())?.sending == "Sending…")
        sender.harness.clearTrace()
        let handed = await sender.hand(writes)
        // Handed to the outbox, and still nothing is read or posted.
        #expect(startWrites(sender.harness) == handed && sender.asked.isEmpty)
        #expect((await sender.receipts()).map(\.state) == [.sending])
        // Kept on the device is not yet kept in the repository, and another write landing is not this one.
        let own = Set(handed.flatMap(\.entries).map(\.id))
        await sender.harness.deliver(.records(.enqueued(own, queue: sender.queue, landed: [])))
        await sender.harness.deliver(.records(.queueReported(sender.queue, landed: [UUID()])))
        await sender.harness.advance(by: 0.2)
        #expect(sender.asked.isEmpty)
        #expect(await sender.card()?.state == .sending)
        // 2. The repository holds it: the thread, live, from the newest message he had been shown when he pressed Send.
        await sender.keep(handed)
        #expect(sender.asked == [.readThread(task: pilot, for: .send(receipt: receipt), target: target, after: TodayFixtures.slackTS("09:02"))])
        // 3. Nothing is new, a second after zero: the post, at once and once, under the receipt's id. It is not
        //    made past five seconds from this answer.
        sender.harness.clearTrace()
        await sender.harness.deliver(
            .start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([], more: false), at: sender.zero.addingTimeInterval(1))))
        let post = StartEffect.post(task: pilot, receipt: receipt, target: target, text: words, by: sender.zero.addingTimeInterval(6))
        #expect(sender.asked == [post], "nothing is asked for between the read and the post")
        // A post shares its key with nothing, so nothing ever cancels one.
        #expect(TodayFixtures.app.ownKey(of: .start(post)) == "starts.post:\(receipt)")
        // 4 and 5. It answered that it posted: the receipt says so with the message's address, and the task is done.
        let after = await sender.end(receipt, .sent(ts: "1795174211.000300", url: "https://example.slack.com/archives/D0LENA/p1795174211000300"))
        #expect(after.count == 2)
        let settled = try #require(await sender.receipts().first)
        #expect(settled.state == .sent && settled.url == "https://example.slack.com/archives/D0LENA/p1795174211000300" && settled.ts == "1795174211.000300")
        #expect(await sender.record(TodayKinds.task, pilot)?["status"]?.text == "done")
        #expect(after[1].entries.map(\.recordID) == [pilot] && after[1].entries[0].properties == ["status": "done"])
        // As a tick finishes one: it is a row of what is done from this moment, and its reply says it went.
        #expect(await sender.harness.state.notes?.doneAt?[pilot] == sender.zero.addingTimeInterval(2))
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
        let receipt = try await sender.upToTheRead()
        sender.harness.clearTrace()
        let newer = ThreadMessage(ts: TodayFixtures.slackTS("11:30", 300), at: sender.now, name: "Lena Fischer", text: "Never mind, Tomas told me: 4.2.")
        // What the read gives back up to what he was shown is not new; what came after is.
        await sender.harness.deliver(
            .start(
                .threadRead(
                    task: pilot, for: .send(receipt: receipt), .read(TodayFixtures.pilotSince + [newer], more: false),
                    at: sender.zero.addingTimeInterval(1))))
        // Nothing goes out. The receipt, which the repository holds by now, is settled as not sent, in words that
        // say nothing went.
        #expect(!sender.posts && sender.asked.count == 1)
        var settles = sender.writes
        #expect(settles.count == 1 && settles[0].entries.first?.recordID == receipt)
        #expect(settles[0].entries.first?.properties == ["state": "refused", "error": "Withdrawn before anything was sent. Lena Fischer wrote since."])
        _ = await sender.hand(settles)
        #expect((await sender.receipts()).map(\.state) == [.refused])
        #expect(await sender.record(TodayKinds.task, pilot)?["status"]?.text == "open")
        let card = try #require(await sender.card())
        #expect(card.state == .writing && card.notice == "Lena Fischer wrote since. Not sent." && card.field?.text == words && card.send != nil)
        #expect(card.since?.lines.last?.text == "Never mind, Tomas told me: 4.2." && card.since?.lines.count == 3)
        // The owner's own message from another device withdraws it too.
        let receiptAgain = try await sender.upToTheRead()
        guard case let .readThread(_, _, _, after)? = sender.asked.last else { return #expect(Bool(false)) }
        #expect(after == newer.ts, "held against the newest message he had been shown when he pressed Send again")
        let mine = ThreadMessage(ts: TodayFixtures.slackTS("11:31"), at: sender.now, name: "You", mine: true, text: "4.2, sent from my phone.")
        sender.harness.clearTrace()
        await sender.harness.deliver(
            .start(.threadRead(task: pilot, for: .send(receipt: receiptAgain), .read([mine], more: false), at: sender.zero.addingTimeInterval(1))))
        #expect(await sender.card()?.notice == "You wrote there since. Not sent.")
        settles = sender.writes
        #expect(!sender.posts && settles.first?.entries.first?.properties?["error"] == "Withdrawn before anything was sent. You wrote there since.")
        // A message that arrives while the ten seconds run stops them: he has not read it. No receipt was kept yet.
        var counting = await Sender.make()
        await counting.open()
        await counting.harness.send(.start(.send(task: pilot, text: words)))
        counting.harness.clearTrace()
        await counting.harness.deliver(.start(.threadRead(task: pilot, for: .open, .read(TodayFixtures.pilotSince + [newer], more: false), at: counting.now)))
        #expect(counting.asked == [.stopCounting(task: pilot)])
        #expect((await counting.card())?.notice == "Lena Fischer wrote since. Not sent.")
        #expect((await counting.receipts()).isEmpty)
    }

    /// The reviewer's second blocker. The row's own read may answer at any moment after Send was pressed. What
    /// it shows then, the owner had not seen when he pressed: it takes the send back in every phase before the
    /// post, and is never quietly added to what he "was shown".
    @Test func theOpeningReadAnsweringLateTakesTheSendBackInEveryPhaseBeforeThePost() async throws {
        for phase in ["counting", "handing", "keeping", "reading"] {
            var sender = await Sender.make()
            // Opened, and its read has not answered: he has been shown the ask and nothing said since.
            await sender.harness.send(.start(.reply(task: pilot)))
            sender.harness.clearTrace()
            var receipt: String?
            var create: [LocalWrite] = []
            switch phase {
            case "counting":
                await sender.harness.send(.start(.send(task: pilot, text: words)))
            case "handing":
                receipt = try await sender.sendAndCount()
                create = sender.writes
            case "keeping":
                receipt = try await sender.sendAndCount()
                _ = await sender.hand(sender.writes)
            default:
                receipt = try await sender.upToTheRead()
                // Held against the ask itself: nothing else had been shown.
                #expect(
                    sender.asked.last
                        == .readThread(task: pilot, for: .send(receipt: receipt ?? ""), target: target, after: TodayFixtures.slackTS("18:55", day: -1)))
            }
            sender.harness.clearTrace()
            await sender.harness.deliver(.start(.threadRead(task: pilot, for: .open, .read(TodayFixtures.pilotSince, more: false), at: sender.now)))
            #expect(await sender.draft()?.phase == .writing, "\(phase): the send is taken back")
            let card = try #require(await sender.card())
            #expect(card.notice == "Lena Fischer wrote since. Not sent." && card.field?.text == words, "\(phase)")
            #expect(card.since?.lines.count == 2, "\(phase): and he is shown it now")
            #expect(!sender.posts)
            // The receipt handed over a moment later belongs to no send: it is settled as it arrives.
            if phase == "handing" {
                #expect(sender.asked.isEmpty)
                _ = await sender.hand(create)
            }
            if let receipt {
                #expect(sender.writes.count == 1, "\(phase): its receipt says nothing went")
                #expect(sender.writes.first?.entries.first?.recordID == receipt)
                #expect(
                    sender.writes.first?.entries.first?.properties == [
                        "state": "refused", "error": "Withdrawn before anything was sent. Lena Fischer wrote since.",
                    ])
            } else {
                #expect(sender.asked == [.stopCounting(task: pilot)])
            }
            // The read at the moment of sending, where one was on its way, posts nothing when it answers clean.
            if let receipt {
                sender.harness.clearTrace()
                await sender.harness.deliver(
                    .start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([], more: false), at: sender.zero.addingTimeInterval(1))))
                #expect(sender.asked.isEmpty, "\(phase)")
            }
        }
        // What he had been shown before he pressed, read again, takes nothing back.
        var seen = await Sender.make()
        await seen.open()
        let receipt = try await seen.upToTheRead()
        await seen.harness.send(.start(.reply(task: pilot)))
        await seen.harness.deliver(.start(.threadRead(task: pilot, for: .open, .read(TodayFixtures.pilotSince, more: false), at: seen.now)))
        #expect(await seen.draft()?.phase.sending?.receipt == receipt)
        #expect((await seen.card())?.state == .sending)
        // Once the message is with the provider nothing takes it back: the new message is shown, and the post stands.
        await seen.harness.deliver(.start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([], more: false), at: seen.zero.addingTimeInterval(1))))
        let newer = ThreadMessage(ts: TodayFixtures.slackTS("11:30", 300), at: seen.now, name: "Lena Fischer", text: "Never mind.")
        seen.harness.clearTrace()
        await seen.harness.deliver(.start(.threadRead(task: pilot, for: .open, .read(TodayFixtures.pilotSince + [newer], more: false), at: seen.now)))
        guard case .posting? = await seen.draft()?.phase else { return #expect(Bool(false), "with the provider") }
        #expect(seen.asked.isEmpty)
        #expect((await seen.draft())?.shown.count == 3)
        // The read at the moment of sending is held against what he had been shown when he pressed, and against
        // nothing the row came to show afterwards: a state in which a later message stands among what is shown
        // still withdraws on it.
        var sending = ReplyDraft.Sending(
            receipt: "r-held", target: target, text: words, since: TodayFixtures.at("11:30"), shown: TodayFixtures.slackTS("09:02"))
        sending.zero = TodayFixtures.at("11:30").addingTimeInterval(10)
        let held = TodayFixtures.state(at: "11:30") { state in
            TodayFixtures.starts(&state)
            var draft = ReplyDraft()
            draft.target = target
            draft.after = TodayFixtures.slackTS("18:55", day: -1)
            draft.shown = TodayFixtures.pilotSince + [newer]
            draft.text = words
            draft.phase = .reading(sending)
            state.starts.replies[pilot] = draft
        }
        let answered = try TodayFixtures.app.apply(
            .start(.threadRead(task: pilot, for: .send(receipt: "r-held"), .read([newer], more: false), at: TodayFixtures.at("11:30").addingTimeInterval(11))),
            to: held)
        #expect(answered.starts.replies[pilot]?.phase == .writing && answered.starts.replies[pilot]?.notice == "Lena Fischer wrote since. Not sent.")
    }

    /// The reviewer's first blocker. Whatever is slow, the post is never made against an old read: each answer
    /// is weighed by the instant it carries, and coming back to the app starts a read at most.
    @Test func nothingIsPostedOnAReadTheAppWasAwayFor() async throws {
        func refusal(_ sender: Sender) -> JSONObject? { sender.writes.first?.entries.first?.properties }
        let tooLong: JSONObject = ["state": "refused", "error": "Withdrawn before anything was sent. It took too long."]
        // He left after the ten seconds. The outbox's word that the receipt landed comes with the app, an hour
        // later, and carries no instant: it starts the read and never the post.
        var sender = await Sender.make()
        await sender.open()
        var receipt = try await sender.upToTheRead()
        #expect(!sender.posts)
        // That read answers with the hour in its instant: nothing goes, and the receipt says so.
        sender.harness.clearTrace()
        await sender.harness.deliver(
            .start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([], more: false), at: sender.zero.addingTimeInterval(3600))))
        #expect(!sender.posts && sender.asked.count == 1 && refusal(sender) == tooLong)
        var card = try #require(await sender.card())
        #expect(card.state == .writing && card.notice == "It took too long. Not sent." && card.field?.text == words)
        // To the second: thirty from zero is in time, and the post is then not made past that same second.
        var edge = await Sender.make()
        await edge.open()
        receipt = try await edge.upToTheRead()
        edge.harness.clearTrace()
        await edge.harness.deliver(
            .start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([], more: false), at: edge.zero.addingTimeInterval(30))))
        #expect(edge.asked == [.post(task: pilot, receipt: receipt, target: target, text: words, by: edge.zero.addingTimeInterval(30))])
        // A moment more is not.
        var over = await Sender.make()
        await over.open()
        receipt = try await over.upToTheRead()
        over.harness.clearTrace()
        await over.harness.deliver(
            .start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([], more: false), at: over.zero.addingTimeInterval(30.5))))
        #expect(!over.posts && refusal(over) == tooLong)
        // An answer that says no instant cannot be weighed, and is not posted on.
        var blind = await Sender.make()
        await blind.open()
        receipt = try await blind.upToTheRead()
        blind.harness.clearTrace()
        await blind.harness.deliver(.start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([], more: false), at: nil)))
        #expect(!blind.posts && refusal(blind) == tooLong)
        // A receipt that never lands: after thirty seconds the send is given up on, with its words, and the
        // receipt still waiting in the outbox is followed by what settles it.
        var slow = await Sender.make()
        await slow.open()
        receipt = try await slow.sendAndCount()
        _ = await slow.hand(slow.writes)
        slow.harness.clearTrace()
        await slow.harness.deliver(.ticked(slow.zero.addingTimeInterval(20)))
        #expect(await slow.card()?.state == .sending)
        await slow.harness.deliver(.ticked(slow.zero.addingTimeInterval(31)))
        #expect(!slow.posts && refusal(slow) == tooLong)
        #expect(await slow.draft()?.notice == "It took too long. Not sent.")
        // Landing after that starts nothing.
        slow.harness.clearTrace()
        await slow.keep([LocalWrite(entries: slow.queue)])
        #expect(slow.asked.isEmpty)
        // A read that never answers is given up on the same way.
        var deaf = await Sender.make()
        await deaf.open()
        receipt = try await deaf.upToTheRead()
        deaf.harness.clearTrace()
        await deaf.harness.deliver(.ticked(deaf.zero.addingTimeInterval(31)))
        #expect(!deaf.posts && refusal(deaf) == tooLong)
        card = try #require(await deaf.card())
        #expect(card.state == .writing && card.notice == "It took too long. Not sent.")
        // And its answer, when it does come, clean and with an early instant, posts nothing: the send is over.
        deaf.harness.clearTrace()
        await deaf.harness.deliver(
            .start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([], more: false), at: deaf.zero.addingTimeInterval(1))))
        #expect(deaf.asked.isEmpty)
        // The post's own work was told the instant past which it makes no call. It says it made none, and the
        // receipt is settled as not sent.
        var late = await Sender.make()
        await late.open()
        receipt = try await late.upToThePost()
        let after = await late.end(receipt, .withdrawn("It took too long."))
        #expect(after.count == 1 && after[0].entries.first?.properties == tooLong)
        #expect((await late.receipts()).map(\.state) == [.refused])
        card = try #require(await late.card())
        #expect(card.state == .writing && card.notice == "It took too long. Not sent." && card.field?.text == words && card.send != nil)
        #expect(await late.record(TodayKinds.task, pilot)?["status"]?.text == "open")
    }

    @Test func aTaskClosedWhileItsReplyWasOnTheWayTakesTheSendBack() async throws {
        // Ticked done during the ten seconds, here or on another device: at zero nothing is kept and nothing goes.
        var sender = await Sender.make()
        await sender.open()
        await sender.harness.send(.start(.send(task: pilot, text: words)))
        guard case let .count(_, counted, until)? = sender.asked.last else { return #expect(Bool(false)) }
        await sender.close(as: "done")
        sender.harness.clearTrace()
        await sender.harness.deliver(.start(.due(task: pilot, receipt: counted, at: until)))
        #expect(sender.asked == [.stopCounting(task: pilot)], "nothing is kept, read or posted")
        #expect((await sender.receipts()).isEmpty)
        #expect(await sender.draft()?.notice == "This task was closed. Not sent.")
        #expect((await sender.draft())?.text == words)
        // A suggestion answered "Not mine" between zero and the read's answer: the read is clean and in time, and
        // still nothing is posted. Its receipt says nothing went.
        var late = await Sender.make { $0.linked.records[RecordFold.key(TodayKinds.task, pilot)]?.properties["status"] = "proposed" }
        await late.open()
        var receipt = try await late.upToTheRead()
        await late.close(as: "abandoned")
        late.harness.clearTrace()
        await late.harness.deliver(
            .start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([], more: false), at: late.zero.addingTimeInterval(1))))
        #expect(!late.posts && late.asked.count == 1)
        #expect(
            late.writes.first?.entries.first?.properties == ["state": "refused", "error": "Withdrawn before anything was sent. This task was closed."])
        #expect(await late.draft()?.notice == "This task was closed. Not sent.")
        // A task that is gone altogether takes no reply either.
        var gone = await Sender.make()
        await gone.open()
        receipt = try await gone.upToTheRead()
        await gone.harness.deliver(.records(.changed(RecordFold.key(TodayKinds.task, pilot), nil)))
        await gone.harness.advance(by: 0.2)
        gone.harness.clearTrace()
        await gone.harness.deliver(
            .start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([], more: false), at: gone.zero.addingTimeInterval(1))))
        #expect(!gone.posts && gone.writes.first?.entries.first?.properties?["state"] == "refused")
        // One moved to tomorrow is still open, and its reply goes.
        var moved = await Sender.make()
        await moved.open()
        receipt = try await moved.upToTheRead()
        await moved.harness.send(.setWhen(task: pilot, option: "tomorrow"))
        moved.harness.clearTrace()
        await moved.harness.deliver(
            .start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([], more: false), at: moved.zero.addingTimeInterval(1))))
        #expect(moved.posts)
    }

    @Test func aSessionThatEndsStopsEveryCountdownAndTakesBackEverySendNotYetWithTheProvider() async throws {
        let another = LinkSnapshot(phase: .signedIn, server: TodayFixtures.server, tokenID: "another", online: true)
        let out = LinkSnapshot(phase: .signedOut, server: TodayFixtures.server, online: true)
        // Counting: the ten seconds stop, and their end sends nothing.
        var counting = await Sender.make()
        await counting.open()
        await counting.harness.send(.start(.send(task: pilot, text: words)))
        guard case let .count(_, counted, until)? = counting.asked.last else { return #expect(Bool(false)) }
        counting.harness.clearTrace()
        await counting.harness.deliver(.records(.linked(another)))
        #expect(counting.asked.contains(.stopCounting(task: pilot)))
        #expect(await counting.draft()?.phase == .writing)
        #expect((await counting.draft())?.notice == "The sign-in changed. Not sent.")
        #expect((await counting.draft())?.text == words)
        counting.harness.clearTrace()
        await counting.harness.deliver(.start(.due(task: pilot, receipt: counted, at: until)))
        #expect(counting.asked.isEmpty)
        #expect((await counting.receipts()).isEmpty)
        // The receipt kept and the thread being read: taken back, and the receipt says nothing went.
        for link in [another, out] {
            var reading = await Sender.make()
            await reading.open()
            let receipt = try await reading.upToTheRead()
            reading.harness.clearTrace()
            await reading.harness.deliver(.records(.linked(link)))
            // (Signed out, the row is gone from the device with its words; under another token it is the field again.)
            #expect((await reading.draft())?.phase.sending == nil)
            #expect(
                reading.writes.first?.entries.first?.properties
                    == ["state": "refused", "error": "Withdrawn before anything was sent. The sign-in changed."])
            // Its read answering under the new session posts nothing.
            reading.harness.clearTrace()
            await reading.harness.deliver(
                .start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([], more: false), at: reading.zero.addingTimeInterval(1))))
            #expect(reading.asked.isEmpty)
        }
        // With the provider: past taking back. It stands until its own answer, or the session's word for it, which
        // is that the reply may have gone.
        var posting = await Sender.make()
        await posting.open()
        let receipt = try await posting.upToThePost()
        posting.harness.clearTrace()
        await posting.harness.deliver(.records(.linked(another)))
        guard case .posting? = await posting.draft()?.phase else { return #expect(Bool(false), "a post is not taken back") }
        #expect(posting.writes.isEmpty)
        let ended = try #require(
            TodayFixtures.app.ended(
                bySessionChange: .start(.post(task: pilot, receipt: receipt, target: target, text: words, by: posting.zero.addingTimeInterval(6)))))
        await posting.harness.deliver(ended)
        #expect(posting.writes.first?.entries.first?.properties?["state"] == "unknown")
        // The network's own reports are no new session: a send is not taken back by going online.
        var online = await Sender.make()
        await online.open()
        _ = try await online.upToTheRead()
        await online.harness.deliver(.records(.linked(LinkSnapshot(phase: .signedIn, server: TodayFixtures.server, online: true))))
        guard case .reading? = await online.draft()?.phase else { return #expect(Bool(false)) }
    }

    /// The re-check's second finding. The core was never told that the app left the front: Send pressed, the app
    /// left at eight seconds, the system kept it running a few seconds more, the ten seconds ended on time and
    /// the reply went with nobody looking. On a Mac, an app that is not in front is never suspended at all.
    /// "The app is no longer in front" takes back every send not yet with the provider.
    @Test func leavingTheFrontTakesBackEverySendNotYetWithTheProvider() async throws {
        let away = "You left the app."
        let refused: JSONObject = ["state": "refused", "error": .string("Withdrawn before anything was sent. " + away)]
        // Counting: the ten seconds stop, the words stay, and their end, on time, sends nothing.
        var sender = await Sender.make()
        await sender.open()
        await sender.harness.send(.start(.send(task: pilot, text: words)))
        guard case let .count(_, counted, until)? = sender.asked.last else { return #expect(Bool(false)) }
        sender.harness.clearTrace()
        await sender.harness.send(.leftFront)
        #expect(sender.asked == [.stopCounting(task: pilot)])
        var card = try #require(await sender.card())
        #expect(card.state == .writing && card.notice == away + " Not sent." && card.field?.text == words && card.send != nil)
        sender.harness.clearTrace()
        await sender.harness.deliver(.start(.due(task: pilot, receipt: counted, at: until)))
        #expect(sender.asked.isEmpty && startWrites(sender.harness).isEmpty)
        #expect((await sender.receipts()).isEmpty)
        // Past zero, in every phase before the post: taken back, and the receipt says nothing went.
        for phase in ["handing", "keeping", "reading"] {
            var leaving = await Sender.make()
            await leaving.open()
            var receipt = ""
            var create: [LocalWrite] = []
            switch phase {
            case "handing":
                receipt = try await leaving.sendAndCount()
                create = leaving.writes
            case "keeping":
                receipt = try await leaving.sendAndCount()
                _ = await leaving.hand(leaving.writes)
            default:
                receipt = try await leaving.upToTheRead()
            }
            leaving.harness.clearTrace()
            await leaving.harness.send(.leftFront)
            #expect(await leaving.draft()?.phase == .writing, "\(phase)")
            #expect((await leaving.card())?.notice == away + " Not sent.", "\(phase)")
            #expect((await leaving.card())?.field?.text == words, "\(phase)")
            // The receipt handed over a moment later belongs to no send: it is settled as it arrives.
            if phase == "handing" {
                #expect(leaving.asked.isEmpty)
                _ = await leaving.hand(create)
            }
            #expect(leaving.writes.count == 1 && leaving.writes.first?.entries.first?.recordID == receipt, "\(phase)")
            #expect(leaving.writes.first?.entries.first?.properties == refused, "\(phase)")
            #expect(!leaving.posts)
            // Whatever answers afterwards, in time and clean, posts nothing: the send is over.
            leaving.harness.clearTrace()
            await leaving.keep([LocalWrite(entries: leaving.queue)])
            await leaving.harness.deliver(
                .start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([], more: false), at: leaving.zero.addingTimeInterval(1))))
            #expect(!leaving.posts && !leaving.asked.contains { if case .readThread = $0 { true } else { false } }, "\(phase)")
        }
        // With the provider: past taking back. It stands until its own answer.
        var posting = await Sender.make()
        await posting.open()
        let receipt = try await posting.upToThePost()
        posting.harness.clearTrace()
        await posting.harness.send(.leftFront)
        guard case .posting? = await posting.draft()?.phase else { return #expect(Bool(false), "a post is not taken back") }
        #expect(posting.asked.isEmpty && posting.writes.isEmpty)
        let after = await posting.end(receipt, .sent(ts: "1795174211.000300", url: nil))
        #expect(after.first?.entries.first?.properties?["state"] == "sent")
        // Every send, on whatever task; and with nothing on its way, leaving changes nothing and says nothing.
        var two = await Sender.make()
        await two.open()
        await two.open("s-checklist", since: [])
        await two.harness.send(.start(.send(task: pilot, text: words)))
        await two.harness.send(.start(.send(task: "s-checklist", text: "Ines owns it.")))
        two.harness.clearTrace()
        await two.harness.send(.leftFront)
        #expect(two.asked.count == 2 && two.asked.contains(.stopCounting(task: pilot)) && two.asked.contains(.stopCounting(task: "s-checklist")))
        #expect(await two.draft()?.phase == .writing)
        #expect((await two.draft("s-checklist"))?.notice == away + " Not sent.")
        two.harness.clearTrace()
        let before = await two.harness.state
        await two.harness.send(.leftFront)
        #expect(two.asked.isEmpty)
        #expect(await two.harness.state == before)
        // Back in front nothing goes by itself: Send is the owner's to press again, and it then counts as before.
        await two.harness.send(.foreground)
        #expect(await two.draft()?.phase == .writing)
        await two.harness.send(.start(.send(task: pilot)))
        card = try #require(await two.card())
        #expect(card.state == .counting && card.notice == nil)
    }

    @Test func aReadThatFailsWithdrawsTheSend() async throws {
        var sender = await Sender.make()
        await sender.open()
        let receipt = try await sender.upToTheRead()
        sender.harness.clearTrace()
        await sender.harness.deliver(
            .start(.threadRead(task: pilot, for: .send(receipt: receipt), .failed("Slack did not answer in time."), at: sender.zero.addingTimeInterval(1))))
        #expect(!sender.posts)
        #expect(
            sender.writes.first?.entries.first?.properties
                == ["state": "refused", "error": "Withdrawn before anything was sent. Could not read the thread just now."])
        _ = await sender.hand(sender.writes)
        #expect((await sender.receipts()).map(\.state) == [.refused])
        let card = try #require(await sender.card())
        #expect(card.state == .writing && card.notice == "Could not read the thread just now. Not sent." && card.field?.text == words)
        // A provider that turns out to have no live read withdraws it, and from then on the words are copied.
        let again = try await sender.upToTheRead()
        await sender.harness.deliver(.start(.threadRead(task: pilot, for: .send(receipt: again), .unavailable, at: sender.zero.addingTimeInterval(1))))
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
        #expect(away.asked == [.stopCounting(task: pilot)], "nothing is kept, read or posted")
        #expect((await away.card())?.notice == "You left the app. Not sent.")
        #expect((await away.card())?.field?.text == words)
        // So does a tick that finds the ten seconds long over with their end never heard.
        var unheard = await Sender.make()
        await unheard.open()
        await unheard.harness.send(.start(.send(task: pilot, text: words)))
        unheard.harness.clearTrace()
        await unheard.harness.deliver(.ticked(unheard.now.addingTimeInterval(60)))
        #expect(unheard.asked == [.stopCounting(task: pilot)])
        #expect((await unheard.draft())?.notice == "You left the app. Not sent.")
        // A receipt the server refuses sends nothing: a message never goes out with no record of it.
        var refused = await Sender.make()
        await refused.open()
        _ = try await refused.sendAndCount()
        var parked = await refused.hand(refused.writes).flatMap(\.entries)
        for index in parked.indices { parked[index].parked = true }
        refused.harness.clearTrace()
        await refused.harness.deliver(.records(.queueReported(parked, landed: [])))
        await refused.harness.advance(by: 0.2)
        #expect(refused.asked.isEmpty, "nothing is read or posted, and there is no record to settle")
        #expect(await refused.card()?.notice == "The server refused to keep a record of the send. Not sent.")
        #expect(await refused.card()?.field?.text == words)
        // A device that cannot keep the receipt sends nothing.
        var unkept = await Sender.make()
        await unkept.open()
        _ = try await unkept.sendAndCount()
        let handed = await unkept.hand(unkept.writes)
        unkept.harness.clearTrace()
        await unkept.harness.deliver(.records(.notQueued(Set(handed.flatMap(\.entries).map(\.id)), "This iPhone could not keep the change.")))
        #expect(unkept.asked.isEmpty)
        #expect((await unkept.receipts()).isEmpty)
        #expect(await unkept.card()?.notice == "This device could not keep a record of the send. Not sent.")
    }

    /// The message a read was made under is gone (the provider's `thread_not_found`). The row says that, in its
    /// own words; a send on its way is taken back; and nothing reads again by itself. It is not a provider with
    /// no live read: sending stays as it was for everything else.
    @Test func aMessageThatIsGoneIsSaidSoAndTakesTheSendBack() async throws {
        let gone = "The message this answers is no longer there."
        // As the row opens.
        var sender = await Sender.make()
        await sender.harness.send(.start(.reply(task: pilot)))
        await sender.harness.deliver(.start(.threadRead(task: pilot, for: .open, .gone, at: sender.now)))
        var card = try #require(await sender.card())
        #expect(card.since?.note == gone && card.since?.reading == false)
        #expect(await sender.harness.state.starts.noLiveRead.isEmpty, "the provider reads live as before")
        #expect((await sender.card("s-checklist"))?.send != nil)
        // At the moment of sending: nothing goes, and the receipt says why.
        await sender.open()
        let receipt = try await sender.upToTheRead()
        sender.harness.clearTrace()
        await sender.harness.deliver(.start(.threadRead(task: pilot, for: .send(receipt: receipt), .gone, at: sender.zero.addingTimeInterval(1))))
        #expect(!sender.posts && sender.asked.count == 1)
        #expect(
            sender.writes.first?.entries.first?.properties
                == ["state": "refused", "error": .string("Withdrawn before anything was sent. " + gone)])
        card = try #require(await sender.card())
        #expect(card.state == .writing && card.notice == gone + " Not sent." && card.field?.text == words && card.send != nil)
        // The row's own read finding it gone takes a send back in every phase before the post.
        for phase in ["counting", "reading"] {
            var early = await Sender.make()
            await early.open()
            if phase == "counting" { await early.harness.send(.start(.send(task: pilot, text: words))) } else { _ = try await early.upToTheRead() }
            early.harness.clearTrace()
            await early.harness.deliver(.start(.threadRead(task: pilot, for: .open, .gone, at: early.now)))
            #expect(await early.draft()?.phase == .writing, "\(phase)")
            #expect((await early.card())?.notice == gone + " Not sent." && !early.posts, "\(phase)")
        }
        // A look for a reply that may have gone, in a thread whose first message is gone: said so, with no button
        // that would read it again, and nothing reads it again when the app comes forward.
        var doubted = await Sender.make()
        await doubted.open()
        let sent = try await doubted.upToThePost()
        _ = await doubted.end(sent, .unknown("Slack did not answer in time."))
        await doubted.harness.send(.start(.check(task: pilot)))
        await doubted.harness.deliver(
            .start(.threadRead(task: pilot, for: .settle(receipt: sent), .gone, at: TodayFixtures.at("11:40"), asked: TodayFixtures.at("11:40"))))
        card = try #require(await doubted.card())
        #expect(card.state == .doubt && card.doubt?.note == gone + " Open the thread to look." && card.doubt?.checking == false)
        #expect(card.doubt?.check == nil && card.doubt?.notGone == nil && card.doubt?.link != nil)
        doubted.harness.clearTrace()
        await doubted.harness.send(.foreground)
        await doubted.harness.send(.start(.reply(task: pilot)))
        await doubted.harness.send(.start(.check(task: pilot)))
        await doubted.harness.deliver(.ticked(TodayFixtures.at("11:45")))
        #expect(!doubted.asked.contains { if case .readThread(_, .settle, _, _) = $0 { true } else { false } }, "no look is made again")
        #expect((await doubted.card())?.doubt?.note == gone + " Open the thread to look.")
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
        #expect(card.doubt?.check == ButtonPresentation("Look again", command: .start(.check(task: pilot))) && card.doubt?.notGone == nil)
        // Send, however it is pressed, is refused in words: nothing counts down and nothing is written.
        sender.harness.clearTrace()
        await sender.harness.send(.start(.send(task: pilot, text: "again")))
        #expect(sender.asked.isEmpty && startWrites(sender.harness).isEmpty)
        #expect(await sender.draft()?.notice == "An earlier reply may have gone. Look at the thread before you send another.")
        // "It did not go" is not his to say before the thread was read.
        await sender.harness.send(.start(.didNotGo(task: pilot)))
        #expect(startWrites(sender.harness).isEmpty)
        #expect((await sender.receipts()).map(\.state) == [.unknown])
        // It settles by a live read of what came after the message the receipt says it went after: by the
        // provider's own ids, and no clock.
        await sender.harness.send(.start(.check(task: pilot)))
        #expect(sender.asked == [.readThread(task: pilot, for: .settle(receipt: receipt), target: lookTarget, after: TodayFixtures.slackTS("09:02"))])
        #expect(await sender.card()?.doubt?.checking == true)
        #expect((await sender.card())?.doubt?.note == "Looking for it in the thread…")
        // His words are there, after it: it went, and its task is done. A look that finds it counts whenever it is made.
        sender.harness.clearTrace()
        let mine = ThreadMessage(ts: TodayFixtures.slackTS("11:30", 500), at: sender.now.addingTimeInterval(11), name: "You", mine: true, text: words)
        await sender.harness.deliver(
            .start(
                .threadRead(
                    task: pilot, for: .settle(receipt: receipt), .read([mine], more: false), at: sender.zero.addingTimeInterval(4),
                    asked: sender.zero.addingTimeInterval(3))))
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
        // Someone else's message with the very words is not it, and nothing there since is the owner's.
        let others = [
            ThreadMessage(ts: TodayFixtures.slackTS("11:31"), at: sender.now.addingTimeInterval(60), name: "Lena Fischer", text: words),
            ThreadMessage(ts: TodayFixtures.slackTS("11:32"), at: sender.now.addingTimeInterval(120), name: "Lena Fischer", text: "Something else."),
        ]
        await sender.harness.deliver(
            .start(
                .threadRead(
                    task: pilot, for: .settle(receipt: receipt), .read(others, more: false), at: TodayFixtures.at("11:33"), asked: TodayFixtures.at("11:33")
                )))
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

    /// The re-check's third finding. A message of the owner's after the kept point whose words do not match is
    /// never a miss: the comparison reads what a provider gives back, which is not always what was typed. The row
    /// says it cannot tell and shows the message, and does not offer "It did not go" on it.
    @Test func aMessageOfTheOwnersThatDoesNotMatchIsNeverAMiss() async throws {
        var sender = await Sender.make()
        await sender.open()
        let receipt = try await sender.upToThePost()
        _ = await sender.end(receipt, .unknown("Slack did not answer in time."))
        func look(_ messages: [ThreadMessage]) async {
            await sender.harness.send(.start(.check(task: pilot)))
            sender.harness.clearTrace()
            await sender.harness.deliver(
                .start(
                    .threadRead(
                        task: pilot, for: .settle(receipt: receipt), .read(messages, more: false), at: TodayFixtures.at("11:40"),
                        asked: TodayFixtures.at("11:40"))))
        }
        // Whole and late enough, and the owner wrote there since in other words.
        let mine = ThreadMessage(ts: TodayFixtures.slackTS("11:32"), at: TodayFixtures.at("11:32"), name: "You", mine: true, text: "4.2, as agreed with Tomas.")
        let before = ThreadMessage(ts: TodayFixtures.slackTS("09:01"), at: TodayFixtures.at("09:01"), name: "You", mine: true, text: "Morning.")
        await look([before, mine])
        var card = try #require(await sender.card())
        #expect(card.state == .doubt && sender.writes.isEmpty)
        #expect(card.doubt?.note == "You wrote there since, and this reply cannot be told from that by its words. Open the thread to look.")
        #expect(card.doubt?.notGone == nil && card.doubt?.checking == false && card.doubt?.check != nil && card.doubt?.link != nil)
        // The message is shown, so the owner sees what the app saw: the one after the kept point, and no other.
        #expect(card.doubt?.unmatched == [ReplyCard.Line(id: mine.ts, who: "You", time: "today 11:32", text: "4.2, as agreed with Tomas.", mine: true)])
        // "It did not go" by any route does nothing.
        await sender.harness.send(.start(.didNotGo(task: pilot)))
        #expect(startWrites(sender.harness).isEmpty)
        #expect((await sender.receipts()).map(\.state) == [.unknown])
        // The reply itself, as the provider holds it and not as it reads: found by either form.
        var raw = ThreadMessage(ts: TodayFixtures.slackTS("11:33"), at: TodayFixtures.at("11:33"), name: "You", mine: true, text: "4.2. It passed, and so on.")
        raw.raw = "4.2. It passed the soak test, and the nightly has not."
        await look([mine, raw])
        #expect(sender.writes.first?.entries.first?.properties?["state"] == "sent")
        #expect(sender.writes.first?.entries.first?.properties?["result"] == ["ts": .string(raw.ts)])
    }

    /// The reviewer's fourth finding: the connection drops two seconds into the post, the owner checks at once,
    /// the message is not there yet. That look is no miss, and nothing is offered on it.
    @Test func aLookTooSoonAfterThePostIsNoMiss() async throws {
        var sender = await Sender.make()
        await sender.open()
        // The read answered a second after zero, so the post could start until six seconds after it.
        let receipt = try await sender.upToThePost()
        _ = await sender.end(receipt, .unknown("The network connection was lost."))
        func looked(asked: TimeInterval, _ messages: [ThreadMessage] = []) async {
            await sender.harness.deliver(
                .start(
                    .threadRead(
                        task: pilot, for: .settle(receipt: receipt), .read(messages, more: false), at: sender.zero.addingTimeInterval(asked + 1),
                        asked: sender.zero.addingTimeInterval(asked))))
        }
        // He checks at once. The thread, read whole three seconds after zero, does not hold it.
        await sender.harness.send(.start(.check(task: pilot)))
        await looked(asked: 3)
        var card = try #require(await sender.card())
        #expect(card.state == .doubt && card.doubt?.checking == true && card.send == nil && card.field == nil)
        #expect(card.doubt?.note == "Still being checked: a reply can take a minute to arrive. The thread is read again then.")
        #expect(card.doubt?.check == nil && card.doubt?.notGone == nil, "nothing is offered on a look that came too soon")
        // Too soon, a look says nothing whatever it holds: not that the owner wrote there since in other words, nor
        // that it left messages out. The reply may still arrive, and the thread is read again by itself.
        let since = ThreadMessage(ts: TodayFixtures.slackTS("11:30", 700), at: sender.now, name: "You", mine: true, text: "Other words.")
        await sender.harness.deliver(
            .start(
                .threadRead(
                    task: pilot, for: .settle(receipt: receipt), .read([since], more: true), at: sender.zero.addingTimeInterval(5),
                    asked: sender.zero.addingTimeInterval(4))))
        card = try #require(await sender.card())
        #expect(card.doubt?.note == "Still being checked: a reply can take a minute to arrive. The thread is read again then.")
        #expect(card.doubt?.unmatched.isEmpty == true && card.doubt?.check == nil && card.doubt?.checking == true)
        // "It did not go", by whatever route, does nothing, and Send stays refused.
        sender.harness.clearTrace()
        await sender.harness.send(.start(.didNotGo(task: pilot)))
        await sender.harness.send(.start(.send(task: pilot, text: words)))
        #expect(startWrites(sender.harness).isEmpty && sender.asked.isEmpty)
        #expect((await sender.receipts()).map(\.state) == [.unknown])
        // Forty-five seconds after the last instant the post could begin, and not before, the thread is read
        // again by itself.
        await sender.harness.deliver(.ticked(sender.zero.addingTimeInterval(50)))
        #expect(sender.asked.isEmpty)
        await sender.harness.deliver(.ticked(sender.zero.addingTimeInterval(51)))
        #expect(sender.asked == [.readThread(task: pilot, for: .settle(receipt: receipt), target: lookTarget, after: TodayFixtures.slackTS("09:02"))])
        // To the second, by when the read was made and not by when it answered: one made a moment early is still no miss.
        await looked(asked: 50.9)
        card = try #require(await sender.card())
        #expect(card.doubt?.notGone == nil && card.doubt?.checking == true)
        // One made at that instant is: now, and only now, it is the owner's to say.
        await sender.harness.deliver(.ticked(sender.zero.addingTimeInterval(60)))
        await looked(asked: 60)
        card = try #require(await sender.card())
        #expect(card.doubt?.note == "Looked at 11:31: your reply is not in the thread." && card.doubt?.checking == false)
        #expect(card.doubt?.check != nil && card.doubt?.notGone == ButtonPresentation("It did not go", role: .quiet, command: .start(.didNotGo(task: pilot))))
        // A reply this run did not post, found in doubt when the app opens: there is no instant for its post here,
        // so a miss counts from when this device first read for it, by its own clock, with the whole run and the
        // post still allowed for.
        let foreign = Record(
            id: "r-foreign", kind: TodayKinds.receipt,
            properties: [
                "task": .string("\(TodayKinds.task)/\(pilot)"), "act": "reply", "to": "To Lena, direct message", "text": .string(words),
                "target": ["provider": "providers.substrate.reamde.dev/slack", "channel": "D0LENA", "after": .string(TodayFixtures.slackTS("09:02"))],
                "state": "unknown", "approved": "send", "at": TodayFixtures.ts("09:30"),
            ], version: 2)
        let other = await Sender.make { $0.linked.records[RecordFold.key(foreign.kind, foreign.id)] = foreign }
        let first = TodayFixtures.at("11:30")
        func found(asked: TimeInterval) async -> ReplyCard.Doubt? {
            await other.harness.deliver(
                .start(
                    .threadRead(
                        task: pilot, for: .settle(receipt: "r-foreign"), .read([], more: false), at: first.addingTimeInterval(asked + 1),
                        asked: first.addingTimeInterval(asked))))
            return await other.card()?.doubt
        }
        // Sent two hours ago by its own time, which is another device's clock: that is not read.
        #expect(await found(asked: 0)?.notGone == nil)
        #expect((await other.card())?.doubt?.checking == true)
        other.harness.clearTrace()
        await other.harness.deliver(.ticked(first.addingTimeInterval(74)))
        #expect(other.asked.isEmpty)
        await other.harness.deliver(.ticked(first.addingTimeInterval(75)))
        #expect(other.asked.count == 1)
        #expect(await found(asked: 75)?.notGone != nil)
    }

    /// The re-check's sixth finding. A post can end in doubt long after it was handed over, and the request may
    /// reach the server only then, where the function's own thirty seconds begin. A look right after the doubt
    /// was recorded is no miss, however long ago the post could last have begun. Held to the instant.
    @Test func aMissCountsNoEarlierThanThirtySecondsAfterTheDoubtWasRecorded() async throws {
        var sender = await Sender.make()
        await sender.open()
        // The read answered a second after zero: the post could begin until six seconds after zero, and by that
        // alone a miss would count from fifty-one.
        let receipt = try await sender.upToThePost()
        sender.harness.clearTrace()
        // The post ends in doubt a minute after zero.
        await sender.harness.deliver(
            .start(.posted(task: pilot, receipt: receipt, .unknown("Slack did not answer in time."), at: sender.zero.addingTimeInterval(60))))
        _ = await sender.hand(sender.writes)
        func looked(asked: TimeInterval) async -> ReplyCard.Doubt? {
            await sender.harness.deliver(
                .start(
                    .threadRead(
                        task: pilot, for: .settle(receipt: receipt), .read([], more: false), at: sender.zero.addingTimeInterval(asked + 0.5),
                        asked: sender.zero.addingTimeInterval(asked))))
            return await sender.card()?.doubt
        }
        await sender.harness.send(.start(.check(task: pilot)))
        var doubt = try #require(await looked(asked: 61))
        #expect(doubt.notGone == nil && doubt.checking, "past fifty-one, and still no miss: the doubt is a second old")
        #expect(doubt.note == "Still being checked: a reply can take a minute to arrive. The thread is read again then.")
        // The thread is read again by itself thirty seconds after the doubt was recorded, and not a moment before.
        sender.harness.clearTrace()
        await sender.harness.deliver(.ticked(sender.zero.addingTimeInterval(89.9)))
        #expect(sender.asked.isEmpty)
        await sender.harness.deliver(.ticked(sender.zero.addingTimeInterval(90)))
        #expect(sender.asked == [.readThread(task: pilot, for: .settle(receipt: receipt), target: lookTarget, after: TodayFixtures.slackTS("09:02"))])
        // A look made just inside the thirty seconds is no miss; one made as they end is.
        doubt = try #require(await looked(asked: 89.9))
        #expect(doubt.notGone == nil && doubt.checking)
        await sender.harness.deliver(.ticked(sender.zero.addingTimeInterval(91)))
        doubt = try #require(await looked(asked: 90))
        #expect(doubt.notGone != nil && !doubt.checking)
        // The existing rule stands beside it: a post that ended in doubt at once still waits its forty-five
        // seconds from the last instant it could begin, which is the later of the two.
        var quick = await Sender.make()
        await quick.open()
        let other = try await quick.upToThePost()
        _ = await quick.end(other, .unknown("The network connection was lost."))
        #expect(await quick.draft()?.settlesFrom == quick.zero.addingTimeInterval(51))
        // A post given up on after its fifteen minutes is in doubt from that tick: the same thirty seconds from it.
        var silent = await Sender.make()
        await silent.open()
        let third = try await silent.upToThePost()
        await silent.harness.deliver(.ticked(silent.zero.addingTimeInterval(902)))
        #expect(await silent.card()?.state == .doubt)
        let given = try #require(await silent.draft())
        #expect(given.checkFor == third && given.settlesFrom == silent.zero.addingTimeInterval(932))
        // A post whose end carries no instant (the sign-in changed under it) is known to be in doubt from the next
        // instant the device reads: nothing counts as a miss before then, nor for the full run and post after it.
        var blind = await Sender.make()
        await blind.open()
        let fourth = try await blind.upToThePost()
        await blind.harness.deliver(.start(.posted(task: pilot, receipt: fourth, .unknown("The sign-in changed while this was being sent."), at: nil)))
        #expect(await blind.draft()?.settlesFrom == nil)
        await blind.harness.deliver(.ticked(blind.zero.addingTimeInterval(200)))
        #expect(await blind.draft()?.settlesFrom == blind.zero.addingTimeInterval(275))
    }

    /// The reviewer's third finding: a busy conversation checked hours later answers only its newest messages,
    /// and the owner's reply would be among the oldest. A look that left any out is no miss.
    @Test func aLookThatCouldNotSeeTheWholeThreadIsNoMiss() async throws {
        var sender = await Sender.make()
        await sender.open()
        let receipt = try await sender.upToThePost()
        _ = await sender.end(receipt, .unknown("Slack did not answer in time."))
        await sender.harness.send(.start(.check(task: pilot)))
        let busy = (1 ... 100).map { index in
            ThreadMessage(ts: TodayFixtures.slackTS("14:00", index), at: TodayFixtures.at("14:00"), name: "Lena Fischer", text: "Message \(index)")
        }
        // Hours later, so late enough: and still no miss, since the read says it left older messages out.
        await sender.harness.deliver(
            .start(
                .threadRead(
                    task: pilot, for: .settle(receipt: receipt), .read(busy, more: true), at: TodayFixtures.at("15:00"), asked: TodayFixtures.at("15:00"))))
        var card = try #require(await sender.card())
        #expect(card.state == .doubt && card.doubt?.note == "The thread holds more than could be read from here. Open it to look.")
        #expect(card.doubt?.notGone == nil && card.doubt?.checking == false && card.doubt?.check != nil && card.doubt?.link != nil)
        sender.harness.clearTrace()
        await sender.harness.send(.start(.didNotGo(task: pilot)))
        #expect(startWrites(sender.harness).isEmpty)
        #expect((await sender.receipts()).map(\.state) == [.unknown])
        // The same read without that flag is a miss, and is his to say.
        await sender.harness.send(.start(.check(task: pilot)))
        await sender.harness.deliver(
            .start(
                .threadRead(
                    task: pilot, for: .settle(receipt: receipt), .read(busy, more: false), at: TodayFixtures.at("15:01"), asked: TodayFixtures.at("15:01"))))
        card = try #require(await sender.card())
        #expect(card.doubt?.note == "Looked at 15:01: your reply is not in the thread." && card.doubt?.notGone != nil)
        // What a partial read does hold still settles it: his words among the newest are his words.
        var lucky = await Sender.make()
        await lucky.open()
        let again = try await lucky.upToThePost()
        _ = await lucky.end(again, .unknown("Slack did not answer in time."))
        await lucky.harness.send(.start(.check(task: pilot)))
        lucky.harness.clearTrace()
        let mine = ThreadMessage(ts: TodayFixtures.slackTS("14:00", 500), at: TodayFixtures.at("14:00"), name: "You", mine: true, text: words)
        await lucky.harness.deliver(
            .start(
                .threadRead(
                    task: pilot, for: .settle(receipt: again), .read(busy + [mine], more: true), at: TodayFixtures.at("15:00"),
                    asked: TodayFixtures.at("15:00"))))
        #expect(lucky.writes.first?.entries.first?.properties?["state"] == "sent")
    }

    /// The re-check's ninth finding. Once more than a hundred messages follow the kept point every look says it
    /// left some out, and the task could neither settle nor be answered again. Where no look can settle a reply,
    /// the row links the thread, and once the owner has opened it from the row offers the two answers as the
    /// owner's own word: never before.
    @Test func whereNoLookCanSettleItTheOwnersWordDoesOnceTheThreadWasOpenedFromTheRow() async throws {
        let busy = (1 ... 100).map { index in
            ThreadMessage(ts: TodayFixtures.slackTS("14:00", index), at: TodayFixtures.at("14:00"), name: "Lena Fischer", text: "Message \(index)")
        }
        let thread = "https://example.slack.com/archives/D0LENA/p1795114500000100"
        /// A reply in doubt whose look, hours later, left older messages out.
        func stuck() async throws -> (Sender, String) {
            var sender = await Sender.make()
            await sender.open()
            let receipt = try await sender.upToThePost()
            _ = await sender.end(receipt, .unknown("Slack did not answer in time."))
            await sender.harness.send(.start(.check(task: pilot)))
            await sender.harness.deliver(
                .start(
                    .threadRead(
                        task: pilot, for: .settle(receipt: receipt), .read(busy, more: true), at: TodayFixtures.at("15:00"),
                        asked: TodayFixtures.at("15:00"))))
            // It is a minute past three by the device's clock too: what the owner does next, they do then.
            sender.harness.clock.advance(to: TodayFixtures.at("15:01"))
            sender.harness.clearTrace()
            return (sender, receipt)
        }
        var (sender, receipt) = try await stuck()
        // The row says why no look can tell, and its way to the thread is a button that tells the core the owner went.
        var doubt = try #require(await sender.card()?.doubt)
        #expect(doubt.note == "The thread holds more than could be read from here. Open it to look.")
        #expect(doubt.open == ButtonPresentation("Open the thread", glyph: .link, role: .secondary, command: .start(.open(task: pilot)), url: thread))
        #expect(doubt.link?.url == thread && doubt.ask == nil)
        // Neither answer is there before the thread was opened from the row, and neither is taken by any route.
        #expect(doubt.went == nil && doubt.notGone == nil)
        await sender.harness.send(.start(.went(task: pilot)))
        await sender.harness.send(.start(.didNotGo(task: pilot)))
        #expect(startWrites(sender.harness).isEmpty && sender.writes.isEmpty)
        #expect((await sender.receipts()).map(\.state) == [.unknown])
        // Opened from the row: the two answers, as the owner's own word after looking.
        await sender.harness.send(try #require(doubt.open?.command))
        sender.harness.clearTrace()
        doubt = try #require(await sender.card()?.doubt)
        #expect(doubt.ask == "You opened the thread at 15:01. Did your reply go?")
        #expect(doubt.went == ButtonPresentation("It went", role: .secondary, command: .start(.went(task: pilot))))
        #expect(doubt.notGone == ButtonPresentation("It did not go", role: .quiet, command: .start(.didNotGo(task: pilot))))
        #expect(doubt.note == "The thread holds more than could be read from here. Open it to look." && doubt.check != nil)
        // "It went": the receipt is sent, with a note that the owner said so, and the task closes as on any sent reply.
        await sender.harness.send(try #require(doubt.went?.command))
        var written = sender.writes
        #expect(written.count == 2 && written[0].entries.first?.recordID == receipt)
        #expect(written[0].entries.first?.properties == ["state": "sent", "error": .null, "result": ["note": "You said it went."]])
        #expect(written[1].entries.map(\.recordID) == [pilot] && written[1].entries[0].properties == ["status": "done"])
        _ = await sender.hand(written)
        #expect((await sender.receipts()).map(\.state) == [.sent])
        #expect(await sender.record(TodayKinds.task, pilot)?["status"]?.text == "done")
        #expect(await sender.harness.state.notes?.doneAt?[pilot] != nil)
        let card = try #require(await sender.card())
        #expect(card.state == .sent && card.sent == "Sent at 11:30. You said it went." && card.doubt == nil)
        let day = TodayPresenter.day(await sender.harness.state, now: sender.now, calendar: TodayFixtures.calendar)
        #expect(DayEngine(day).sentToday?.lines.first { $0.id == receipt }?.status == "Sent. You said it went.")
        // "It did not go": refused by the owner's word, and the field comes back with the text.
        (sender, receipt) = try await stuck()
        await sender.harness.send(.start(.open(task: pilot)))
        sender.harness.clearTrace()
        await sender.harness.send(.start(.didNotGo(task: pilot)))
        written = startWrites(sender.harness)
        #expect(written.count == 1 && written[0].entries.first?.properties == ["state": "refused", "error": "You said it did not go."])
        #expect((await sender.receipts()).map(\.state) == [.refused])
        let back = try #require(await sender.card())
        #expect(back.state == .writing && back.field?.text == words && back.send != nil && back.doubt == nil)
        #expect(await sender.record(TodayKinds.task, pilot)?["status"]?.text == "open")
        // A look that is on its way hides the answers until it says what it found: it may settle it by itself.
        (sender, receipt) = try await stuck()
        await sender.harness.send(.start(.open(task: pilot)))
        await sender.harness.send(.start(.check(task: pilot)))
        doubt = try #require(await sender.card()?.doubt)
        #expect(doubt.checking && doubt.went == nil && doubt.notGone == nil && doubt.ask == nil)
        sender.harness.clearTrace()
        await sender.harness.send(.start(.went(task: pilot)))
        #expect(sender.writes.isEmpty)
        // It says the same again: the answers are back, since the thread was opened from this row for this reply.
        await sender.harness.deliver(
            .start(
                .threadRead(
                    task: pilot, for: .settle(receipt: receipt), .read(busy, more: true), at: TodayFixtures.at("15:05"), asked: TodayFixtures.at("15:05"))))
        #expect((await sender.card())?.doubt?.went != nil)
    }

    /// The owner's own word needs a look of the owner's that could have seen the reply: the thread opened from
    /// the row once a miss would count, and not a moment before. Held to the second.
    @Test func theOwnersWordCountsOnlyOnALookTheyMadeLateEnough() async throws {
        // A reply whose receipt says no message it went after: its thread cannot be read from here at all.
        let loose = Record(
            id: "r-loose", kind: TodayKinds.receipt,
            properties: [
                "task": .string("\(TodayKinds.task)/\(pilot)"), "act": "reply", "to": "To Lena, direct message", "text": .string(words),
                "target": ["provider": "providers.substrate.reamde.dev/slack", "channel": "D0LENA"], "state": "unknown", "approved": "send",
                "at": TodayFixtures.ts("09:30"),
            ], version: 2)
        let sender = await Sender.make { $0.linked.records[RecordFold.key(loose.kind, loose.id)] = loose }
        let first = TodayFixtures.at("11:30")
        var doubt = try #require(await sender.card()?.doubt)
        #expect(doubt.note == "The thread cannot be read from here. Open it to look." && doubt.check == nil && doubt.open != nil)
        #expect(doubt.went == nil && doubt.notGone == nil)
        // This device knows of it from now, by its own clock: whoever sent it may have the whole run and the post
        // before them still. Opened a moment before a miss would count: that look could not have seen it.
        await sender.harness.deliver(.ticked(first))
        await sender.harness.deliver(.start(.placeOpened(task: pilot, at: first.addingTimeInterval(74.9))))
        doubt = try #require(await sender.card()?.doubt)
        #expect(doubt.went == nil && doubt.notGone == nil && doubt.ask == nil)
        #expect(doubt.note == "A reply can take a minute to arrive. Open the thread again to look." && doubt.open != nil)
        sender.harness.clearTrace()
        await sender.harness.send(.start(.went(task: pilot)))
        await sender.harness.send(.start(.didNotGo(task: pilot)))
        #expect(sender.writes.isEmpty && startWrites(sender.harness).isEmpty)
        // Opened at that instant: it counts.
        await sender.harness.deliver(.start(.placeOpened(task: pilot, at: first.addingTimeInterval(75))))
        doubt = try #require(await sender.card()?.doubt)
        #expect(doubt.went != nil && doubt.notGone != nil && doubt.ask == "You opened the thread at 11:31. Did your reply go?")
        #expect(doubt.note == "The thread cannot be read from here. Open it to look.")
        // A reply this device has not known of for a moment yet is known of from when the thread was opened: that
        // look comes too soon as well.
        let fresh = await Sender.make { $0.linked.records[RecordFold.key(loose.kind, loose.id)] = loose }
        await fresh.harness.send(.start(.open(task: pilot)))
        #expect((await fresh.card())?.doubt?.went == nil)
        #expect((await fresh.card())?.doubt?.note == "A reply can take a minute to arrive. Open the thread again to look.")
        // One still `sending` may be another device's, going out now: it is not the owner's to settle by a word.
        var going = loose
        going.properties["state"] = "sending"
        let other = await Sender.make { $0.linked.records[RecordFold.key(going.kind, going.id)] = going }
        await other.harness.deliver(.ticked(first))
        await other.harness.deliver(.start(.placeOpened(task: pilot, at: first.addingTimeInterval(80))))
        let theirs = try #require(await other.card()?.doubt)
        #expect(theirs.went == nil && theirs.notGone == nil && theirs.open != nil)
        // The other dead ends take the owner's word the same way: a look that cannot tell, and a thread that is gone.
        for answer in [
            ThreadRead.read([ThreadMessage(ts: TodayFixtures.slackTS("11:32"), at: first, name: "You", mine: true, text: "Other words.")], more: false), .gone,
        ] {
            var stuck = await Sender.make()
            await stuck.open()
            let receipt = try await stuck.upToThePost()
            _ = await stuck.end(receipt, .unknown("Slack did not answer in time."))
            await stuck.harness.send(.start(.check(task: pilot)))
            await stuck.harness.deliver(
                .start(.threadRead(task: pilot, for: .settle(receipt: receipt), answer, at: TodayFixtures.at("11:40"), asked: TodayFixtures.at("11:40"))))
            let unopened = try #require(await stuck.card()?.doubt)
            #expect(unopened.went == nil && unopened.notGone == nil && unopened.open != nil, "\(answer)")
            // For a reply this run posted, a miss counts 45 seconds after the last instant its post could begin.
            await stuck.harness.deliver(.start(.placeOpened(task: pilot, at: stuck.zero.addingTimeInterval(50.9))))
            #expect((await stuck.card())?.doubt?.went == nil, "\(answer)")
            await stuck.harness.deliver(.start(.placeOpened(task: pilot, at: stuck.zero.addingTimeInterval(51))))
            let offered = try #require(await stuck.card()?.doubt)
            #expect(offered.went != nil && offered.notGone != nil, "\(answer)")
        }
        // A look that failed is a look to make again, and a miss has its one answer: neither takes "It went".
        var failed = await Sender.make()
        await failed.open()
        let receipt = try await failed.upToThePost()
        _ = await failed.end(receipt, .unknown("Slack did not answer in time."))
        await failed.harness.send(.start(.check(task: pilot)))
        await failed.harness.deliver(.start(.threadRead(task: pilot, for: .settle(receipt: receipt), .failed("offline"), at: TodayFixtures.at("11:40"))))
        await failed.harness.send(.start(.open(task: pilot)))
        await failed.harness.deliver(.start(.placeOpened(task: pilot, at: TodayFixtures.at("11:41"))))
        doubt = try #require(await failed.card()?.doubt)
        #expect(doubt.note == "Could not read the thread just now." && doubt.went == nil && doubt.notGone == nil && doubt.check != nil)
        await failed.harness.send(.start(.check(task: pilot)))
        await failed.harness.deliver(
            .start(
                .threadRead(
                    task: pilot, for: .settle(receipt: receipt), .read([], more: false), at: TodayFixtures.at("11:42"), asked: TodayFixtures.at("11:42"))))
        doubt = try #require(await failed.card()?.doubt)
        #expect(doubt.went == nil && doubt.notGone != nil && doubt.note == "Looked at 11:42: your reply is not in the thread.")
    }

    /// The reviewer's fifth finding, at the row: a reply of pictures alone cannot be told from another by its
    /// words, so a message of the owner's that may be it is neither taken for it nor called a miss.
    @Test func aReplyOfPicturesAloneIsNeitherFoundNorMissedByItsWords() async throws {
        var sender = await Sender.make()
        await sender.open()
        await sender.harness.send(.start(.send(task: pilot, text: "👍")))
        guard case let .count(_, receipt, until)? = sender.asked.last else { return #expect(Bool(false)) }
        sender.zero = until
        await sender.harness.deliver(.start(.due(task: pilot, receipt: receipt, at: until)))
        let kept = await sender.hand(sender.writes)
        await sender.keep(kept)
        await sender.harness.deliver(.start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([], more: false), at: until.addingTimeInterval(1))))
        _ = await sender.end(receipt, .unknown("Slack did not answer in time."))
        func look(_ text: String) async {
            await sender.harness.send(.start(.check(task: pilot)))
            sender.harness.clearTrace()
            let said = ThreadMessage(ts: TodayFixtures.slackTS("11:31"), at: TodayFixtures.at("11:31"), name: "You", mine: true, text: text)
            await sender.harness.deliver(
                .start(
                    .threadRead(
                        task: pilot, for: .settle(receipt: receipt), .read([said], more: false), at: TodayFixtures.at("11:40"),
                        asked: TodayFixtures.at("11:40"))))
        }
        // Another picture of his, as the chat stores one: it may be the reply, by a name the app does not know.
        await look(":tada:")
        let card = try #require(await sender.card())
        #expect(card.state == .doubt && card.doubt?.notGone == nil && sender.writes.isEmpty)
        #expect(card.doubt?.note == "You wrote there since, and this reply cannot be told from that by its words. Open the thread to look.")
        #expect(card.doubt?.unmatched.map(\.text) == [":tada:"])
        // The very same characters are it.
        await look("👍")
        #expect(sender.writes.first?.entries.first?.properties?["state"] == "sent")
    }

    /// A receipt as another launch or another device left it.
    private static func left(_ id: String, _ state: String, at clock: String, version: Int = 1) -> Record {
        Record(
            id: id, kind: TodayKinds.receipt,
            properties: [
                "task": .string("\(TodayKinds.task)/\(pilot)"), "act": "reply", "to": "To Lena, direct message", "text": .string(words),
                "target": ["provider": "providers.substrate.reamde.dev/slack", "channel": "D0LENA", "after": .string(TodayFixtures.slackTS("09:02"))],
                "state": .string(state), "approved": "send", "at": TodayFixtures.ts(clock),
            ], version: version)
    }

    /// A device opened with these records, having kept these as its own sends, and when it first saw the
    /// receipts that were on their way.
    private static func opened(_ records: [Record], own: [String] = [], seen: [String: Date] = [:], at clock: String = "11:30") async -> Sender {
        let time = TestClock(now: TodayFixtures.at(clock))
        let harness = ControllerHarness(TodayFixtures.app, clock: time, environment: startEnvironment(time), performsEffects: false)
        await startLoad(harness, clock, kept: StartsKept(places: TodayFixtures.places, sends: own, seen: seen), clear: false) { state in
            for record in records { state.linked.records[RecordFold.key(record.kind, record.id)] = record }
        }
        return Sender(harness: harness, clock: clock)
    }

    @Test func aDevicesOwnSendLeftOnItsWayIsInDoubtWhenItOpens() async throws {
        // The app closed while a reply of its own was on its way: the receipt is still `sending`, and the device
        // kept its id.
        let stale = Self.left("0193a1b2-0000-7000-8000-000000000b07", "sending", at: "11:20")
        var sender = await Self.opened([stale], own: [stale.id])
        // Marked as in doubt, once, on the version seen, and looked for in its thread at once.
        let marks = sender.writes
        let mark = try #require(marks.first?.entries.first)
        #expect(marks.count == 1 && mark.recordID == stale.id && mark.method == .patch && mark.baseVersion == 1 && !mark.guarded)
        #expect(mark.properties == ["state": "unknown", "error": "The app closed before the send answered."])
        #expect(sender.asked.contains { if case .readThread(pilot, .settle(receipt: stale.id), _, _) = $0 { true } else { false } })
        // Before the write is even made it counts as in doubt: no second Send.
        #expect(await sender.card()?.state == .doubt)
        _ = await sender.hand(marks)
        #expect((await sender.receipts()).map(\.state) == [.unknown])
        // Settled, it is no longer one the device keeps as its own.
        #expect(await sender.harness.state.starts.sends.isEmpty)
        #expect(sender.starts.contains { if case let .saveKept(kept) = $0 { kept.sends.isEmpty } else { false } })
        // The records arriving again mark nothing a second time.
        sender.harness.clearTrace()
        await sender.harness.deliver(.records(.loaded(Array(await sender.harness.state.linked.records.values), cursor: nil, queue: sender.queue)))
        #expect(sender.writes.isEmpty)
        // A send is the device's own from zero: its receipt's id is kept before the receipt is even handed over.
        var live = await Sender.make()
        await live.open()
        let receipt = try await live.sendAndCount()
        #expect(live.starts.contains { if case let .saveKept(kept) = $0 { kept.sends == [receipt] } else { false } })
        // One of this run that is on its way is not in doubt, however long it takes.
        _ = await live.hand(live.writes)
        await live.keep([LocalWrite(entries: live.queue)])
        await live.harness.deliver(.start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([], more: false), at: live.zero.addingTimeInterval(1))))
        live.harness.clearTrace()
        await live.harness.deliver(.ticked(live.zero.addingTimeInterval(600)))
        #expect(live.writes.isEmpty)
        #expect((await live.card())?.state == .sending)
        // What the device kept before it knew of sends reads with none.
        #expect(try JSONDecoder().decode(StartsKept.self, from: Data(#"{"drafts":{"t":"words"}}"#.utf8)) == StartsKept(drafts: ["t": "words"]))
    }

    /// The reviewer's sixth finding. Another device is sending right now: its receipt is `sending`, and this
    /// device opening must not mark it, nor offer to say it did not go.
    @Test func anotherDevicesSendInProgressIsLeftAlone() async throws {
        // Send was pressed there a minute ago.
        let going = Self.left("r-there", "sending", at: "11:29")
        var sender = await Self.opened([going])
        #expect(sender.writes.isEmpty, "opening the app marks no send but the device's own")
        // This device knows of it from now, by its own clock.
        await sender.harness.deliver(.ticked(TodayFixtures.at("11:30")))
        #expect(sender.writes.isEmpty)
        // It shows here as a reply that may have gone, which blocks a second Send from this device too.
        var card = try #require(await sender.card())
        #expect(card.state == .doubt && card.send == nil && card.field == nil)
        // Looked for, whole and late enough by this device's own clock, and not found: still not this device's
        // to say it did not go, while the receipt is `sending`.
        let first = TodayFixtures.at("11:30")
        func look(asked: TimeInterval) async {
            await sender.harness.send(.start(.check(task: pilot)))
            await sender.harness.deliver(
                .start(
                    .threadRead(
                        task: pilot, for: .settle(receipt: "r-there"), .read([], more: false), at: first.addingTimeInterval(asked + 1),
                        asked: first.addingTimeInterval(asked))))
        }
        await look(asked: 0)
        await look(asked: 80)
        card = try #require(await sender.card())
        #expect(card.doubt?.note == "Looked at 11:31: your reply is not in the thread." && card.doubt?.notGone == nil)
        sender.harness.clearTrace()
        await sender.harness.send(.start(.didNotGo(task: pilot)))
        #expect(startWrites(sender.harness).isEmpty && sender.writes.isEmpty)
        // Four minutes after this device first saw it: nothing. Past five, whoever was sending it is gone, and it
        // is in doubt: written on the version seen.
        await sender.harness.deliver(.ticked(TodayFixtures.at("11:34")))
        #expect(sender.writes.isEmpty)
        await sender.harness.deliver(.ticked(TodayFixtures.at("11:35").addingTimeInterval(1)))
        let mark = try #require(sender.writes.first?.entries.first)
        #expect(sender.writes.count == 1 && mark.recordID == "r-there" && mark.method == .patch && mark.baseVersion == 1 && !mark.guarded)
        #expect(mark.properties == ["state": "unknown", "error": "The send was never heard of again."])
        _ = await sender.hand(sender.writes)
        // In doubt, with this device's own look behind it: now it is the owner's to say.
        card = try #require(await sender.card())
        #expect(card.doubt?.notGone != nil)
        sender.harness.clearTrace()
        await sender.harness.send(.start(.didNotGo(task: pilot)))
        let said = try #require(startWrites(sender.harness).first?.entries.first)
        #expect(said.method == .patch && said.properties == ["state": "refused", "error": "You said it did not go."] && !said.guarded)
        #expect(said.baseVersion == 1, "on the version this device holds, which the outbox moves along its own mark")
    }

    /// The re-check's tenth finding. The five minutes after which any device marks a send as in doubt were
    /// weighed against the receipt's own time, which is its sender's clock: a sender ten minutes behind had its
    /// send marked while it was still going out, and one ahead was never marked. A receipt is aged from when
    /// this device first saw it, by this device's clock. Held to the instant.
    @Test func aReceiptStillOnItsWayIsAgedFromWhenThisDeviceFirstSawIt() async throws {
        func marks(_ sender: Sender) -> [String] {
            sender.writes.flatMap(\.entries).filter { $0.properties?["state"] == "unknown" }.map(\.recordID)
        }
        let first = TodayFixtures.at("11:30")
        // Sent from a device whose clock is ten minutes behind this one's, a moment ago: its time says 11:20.
        let behind = Self.left("r-behind", "sending", at: "11:20")
        var sender = await Self.opened([behind])
        await sender.harness.deliver(.ticked(first))
        #expect(marks(sender).isEmpty, "ten minutes old by its sender's clock, and seen here this instant")
        // Kept on the device, so the five minutes do not begin again with the next launch.
        #expect(sender.starts.contains { if case let .saveKept(kept) = $0 { kept.seen == ["r-behind": first] } else { false } })
        // Five minutes by this device's clock, to the instant: not at them, a moment past.
        await sender.harness.deliver(.ticked(first.addingTimeInterval(300)))
        #expect(marks(sender).isEmpty)
        await sender.harness.deliver(.ticked(first.addingTimeInterval(300.1)))
        #expect(marks(sender) == ["r-behind"])
        #expect(sender.writes.last?.entries.first?.properties == ["state": "unknown", "error": "The send was never heard of again."])
        // Marked, it is no longer one the device keeps the first sight of.
        _ = await sender.hand(sender.writes)
        await sender.harness.deliver(.ticked(first.addingTimeInterval(301)))
        #expect(await sender.harness.state.starts.sendingSeen.isEmpty)
        // A sender whose clock is twenty minutes ahead: its time is still to come, and it is marked all the same.
        let ahead = Self.left("r-ahead", "sending", at: "11:50")
        sender = await Self.opened([ahead])
        await sender.harness.deliver(.ticked(first))
        await sender.harness.deliver(.ticked(first.addingTimeInterval(299)))
        #expect(marks(sender).isEmpty)
        await sender.harness.deliver(.ticked(first.addingTimeInterval(301)))
        #expect(marks(sender) == ["r-ahead"])
        // A device that first saw it four minutes ago, and was closed since, counts from then and not from now.
        sender = await Self.opened([behind], seen: ["r-behind": first.addingTimeInterval(-240)])
        await sender.harness.deliver(.ticked(first))
        #expect(marks(sender).isEmpty)
        await sender.harness.deliver(.ticked(first.addingTimeInterval(61)))
        #expect(marks(sender) == ["r-behind"])
        // What the device kept of a receipt that is settled, or gone, is dropped once the records are read.
        sender = await Self.opened([Self.left("r-done", "sent", at: "11:20")], seen: ["r-done": first, "r-gone": first])
        await sender.harness.deliver(.ticked(first))
        #expect(await sender.harness.state.starts.sendingSeen.isEmpty)
        // A send of this run, on its way, is never one of them, however long it takes.
        var live = await Sender.make()
        await live.open()
        let own = try await live.upToThePost()
        await live.harness.deliver(.ticked(live.zero.addingTimeInterval(600)))
        #expect(await live.harness.state.starts.sendingSeen.isEmpty && marks(live).isEmpty)
        // Given up on after its fifteen minutes, its receipt says so in that same tick: this run knows nobody
        // heard of it again, and waits for no five minutes more to say it.
        live.harness.clearTrace()
        await live.harness.deliver(.ticked(live.zero.addingTimeInterval(902)))
        #expect(marks(live) == [own])
        #expect(live.writes.first?.entries.first?.properties == ["state": "unknown", "error": "The send was never heard of again."])
        _ = await live.hand(live.writes)
        await live.harness.deliver(.ticked(live.zero.addingTimeInterval(1300)))
        #expect(marks(live) == [own], "once")
        // What an earlier build kept reads with none.
        #expect(try JSONDecoder().decode(StartsKept.self, from: Data(#"{"reading":2,"sends":["r"]}"#.utf8)).seen.isEmpty)
    }

    /// Updates of a receipt do not overwrite each other: each is an edit on the version seen, and one the server
    /// refuses is read again and weighed, never forced.
    @Test func aReceiptIsWrittenOnTheVersionSeenAndARefusedWriteIsReadAgain() async throws {
        func parked(_ write: LocalWrite) -> OutboxEntry {
            var entry = write.entries[0]
            entry.parked = true
            entry.conflict = true
            entry.lastError = "the record changed since version 1"
            return entry
        }
        // This device's post ended in doubt, and its mark says so on the version it holds.
        var sender = await Sender.make()
        await sender.open()
        var receipt = try await sender.upToThePost()
        var after = await sender.end(receipt, .unknown("Slack did not answer in time."))
        var entry = try #require(after.first?.entries.first)
        #expect(entry.method == .patch && !entry.guarded)
        #expect(entry.baseVersion == (await sender.record(TodayKinds.receipt, receipt))?.version)
        // The server refuses it: another device found the message meanwhile and settled the receipt. The write
        // leaves the outbox, and nothing is sent in its place.
        var refused = parked(after[0])
        sender.harness.clearTrace()
        await sender.harness.deliver(.records(.queueReported([refused], landed: sender.landed)))
        await sender.harness.advance(by: 0.2)
        #expect(sender.asked == [.resolve([refused.id])])
        // Reported again while it is being dropped: asked for once.
        sender.harness.clearTrace()
        await sender.harness.deliver(.records(.queueReported([refused], landed: sender.landed)))
        await sender.harness.advance(by: 0.2)
        #expect(sender.asked.isEmpty)
        // Gone from the outbox, and its record read again: `sent`. It is never changed again.
        var settled = Self.left(receipt, "sent", at: "11:30", version: 3)
        await sender.harness.deliver(.records(.queueReported([], landed: sender.landed)))
        await sender.harness.deliver(.records(.changed(RecordFold.key(TodayKinds.receipt, receipt), settled)))
        await sender.harness.advance(by: 0.2)
        #expect(sender.writes.isEmpty)
        #expect((await sender.receipts()).map(\.state) == [.sent])
        #expect(await sender.harness.state.starts.settling.isEmpty)
        for late in [PostOutcome.unknown("late"), .refused("late"), .withdrawn("late")] {
            await sender.harness.deliver(.start(.posted(task: pilot, receipt: receipt, late, at: sender.zero.addingTimeInterval(90))))
        }
        await sender.harness.deliver(.ticked(sender.zero.addingTimeInterval(3600)))
        #expect(sender.writes.isEmpty, "whatever arrives, a receipt that is sent stays as it is")
        // The other way round: this device's post answered that it went, and another device had marked the
        // receipt as in doubt meanwhile. Read again, it is written again on the version now seen: it knows more.
        var poster = await Sender.make()
        await poster.open()
        receipt = try await poster.upToThePost()
        after = await poster.end(receipt, .sent(ts: "1795174211.000300", url: nil))
        refused = parked(after[0])
        poster.harness.clearTrace()
        await poster.harness.deliver(.records(.queueReported([refused], landed: poster.landed)))
        await poster.harness.advance(by: 0.2)
        #expect(poster.asked == [.resolve([refused.id])])
        settled = Self.left(receipt, "unknown", at: "11:30", version: 2)
        await poster.harness.deliver(.records(.queueReported([], landed: poster.landed)))
        await poster.harness.deliver(.records(.changed(RecordFold.key(TodayKinds.receipt, receipt), settled)))
        await poster.harness.advance(by: 0.2)
        entry = try #require(poster.writes.first?.entries.first)
        #expect(poster.writes.count == 1 && entry.recordID == receipt && entry.method == .patch && entry.baseVersion == 2)
        #expect(entry.properties?["state"] == "sent" && entry.properties?["result"] == ["ts": "1795174211.000300"])
        // A mark of doubt refused over a receipt that someone knows did not go changes nothing: it would say less.
        var marker = await Self.opened([Self.left("r-own", "sending", at: "11:20")], own: ["r-own"])
        refused = parked(await marker.hand(marker.writes)[0])
        marker.harness.clearTrace()
        await marker.harness.deliver(.records(.queueReported([refused], landed: [])))
        await marker.harness.advance(by: 0.2)
        #expect(marker.asked.contains(.resolve([refused.id])))
        marker.harness.clearTrace()
        await marker.harness.deliver(.records(.queueReported([], landed: [])))
        await marker.harness.deliver(.records(.changed(RecordFold.key(TodayKinds.receipt, "r-own"), Self.left("r-own", "refused", at: "11:20", version: 2))))
        await marker.harness.advance(by: 0.2)
        #expect(marker.writes.isEmpty)
        #expect((await marker.receipts()).map(\.state) == [.refused])
        // A receipt that is gone when it is read again is not written to at all.
        var gone = await Self.opened([Self.left("r-own", "sending", at: "11:20")], own: ["r-own"])
        refused = parked(await gone.hand(gone.writes)[0])
        await gone.harness.deliver(.records(.queueReported([refused], landed: [])))
        await gone.harness.advance(by: 0.2)
        gone.harness.clearTrace()
        await gone.harness.deliver(.records(.queueReported([], landed: [])))
        await gone.harness.deliver(.records(.changed(RecordFold.key(TodayKinds.receipt, "r-own"), nil)))
        await gone.harness.advance(by: 0.2)
        #expect(gone.writes.isEmpty)
        #expect(await gone.harness.state.starts.settling.isEmpty)
        // The order a receipt moves in, and no other.
        #expect([Receipt.State.sending, .unknown, .refused, .sent].map(\.rank) == [0, 1, 2, 3])
    }

    /// The re-check's seventh finding. What a receipt may be written to say was weighed against the record as
    /// the device holds it, which this device's own writes can be ahead of: asked for and not yet laid over, or
    /// waiting in the outbox where the server turned them down for the moment. A write that says less than one
    /// of those went out after it, on the version that one made, and the receipt's state went backwards.
    @Test func nothingADeviceQueuesLowersWhatItAlreadyQueuedOrSaw() async throws {
        func states(_ sender: Sender, of receipt: String) -> [JSONValue?] {
            sender.writes.flatMap(\.entries).filter { $0.kind == TodayKinds.receipt && $0.recordID == receipt }.map { $0.properties?["state"] }
        }
        // The post answered that it went. The write that says so is asked for, and not yet laid over the record,
        // which still reads `sending`.
        var sender = await Sender.make()
        await sender.open()
        var receipt = try await sender.upToThePost()
        sender.harness.clearTrace()
        await sender.harness.deliver(
            .start(.posted(task: pilot, receipt: receipt, .sent(ts: "1795174211.000300", url: nil), at: sender.zero.addingTimeInterval(2))))
        let sent = sender.writes
        #expect(states(sender, of: receipt) == ["sent"])
        #expect((await sender.receipts()).map(\.state) == [.sending])
        #expect(await sender.harness.state.starts.said[receipt] == .sent)
        // Whatever else arrives for it meanwhile says less, and is not written after it: a second end of the same
        // post, and the minutes passing over a receipt nobody sends under any more.
        sender.harness.clearTrace()
        for late in [PostOutcome.unknown("late"), .refused("late"), .withdrawn("late")] {
            await sender.harness.deliver(.start(.posted(task: pilot, receipt: receipt, late, at: sender.zero.addingTimeInterval(3))))
        }
        await sender.harness.deliver(.ticked(sender.zero.addingTimeInterval(4)))
        await sender.harness.deliver(.ticked(sender.zero.addingTimeInterval(400)))
        #expect(states(sender, of: receipt).isEmpty, "nothing that says less than `sent` is asked for")
        // Laid over at last, it reads `sent`, and stays so.
        _ = await sender.hand(sent)
        #expect((await sender.receipts()).map(\.state) == [.sent])
        // The same for a send taken back: its receipt is asked to say nothing went, and before that is laid over
        // nothing puts it back in doubt.
        sender = await Sender.make()
        await sender.open()
        receipt = try await sender.upToTheRead()
        sender.harness.clearTrace()
        await sender.harness.deliver(
            .start(.threadRead(task: pilot, for: .send(receipt: receipt), .failed("Slack did not answer in time."), at: sender.zero.addingTimeInterval(1))))
        let refused = sender.writes
        #expect(states(sender, of: receipt) == ["refused"])
        #expect(await sender.harness.state.starts.said[receipt] == .refused)
        sender.harness.clearTrace()
        await sender.harness.deliver(.start(.posted(task: pilot, receipt: receipt, .unknown("late"), at: sender.zero.addingTimeInterval(3))))
        #expect(states(sender, of: receipt).isEmpty)
        _ = await sender.hand(refused)
        #expect((await sender.receipts()).map(\.state) == [.refused])
        // A write of this device's own that waits in the outbox is weighed where the records do not show it: the
        // server turned it down because the record had moved, so it is not laid over. The device opens with its
        // own send still reading `sending`, and its own "nothing went" waiting: it does not mark it as in doubt.
        let own = Self.left("r-own", "sending", at: "11:20")
        var waiting = OutboxEntry(method: .patch, kind: TodayKinds.receipt, recordID: "r-own", properties: StartWrites.withdrawn(why: "It took too long."))
        waiting.baseVersion = 1
        waiting.parked = true
        waiting.conflict = true
        let time = TestClock(now: TodayFixtures.at("11:30"))
        let harness = ControllerHarness(TodayFixtures.app, clock: time, environment: startEnvironment(time), performsEffects: false)
        let state = TodayFixtures.state(at: "11:30") { state in
            TodayFixtures.starts(&state)
            state.linked.records[RecordFold.key(own.kind, own.id)] = own
        }
        await harness.deliver(.discovered(state.discovery ?? TodayFixtures.discovery))
        await harness.deliver(.records(.linked(LinkSnapshot(phase: .signedIn, server: TodayFixtures.server, online: true))))
        await harness.deliver(.records(.loaded(Array(state.linked.records.values), cursor: nil, queue: [waiting])))
        await harness.deliver(.start(.kept(StartsKept(places: TodayFixtures.places, sends: ["r-own"]))))
        let opened = Sender(harness: harness, clock: "11:30")
        #expect((await opened.receipts()).map(\.state) == [.sending], "the write that waits is not laid over")
        #expect(states(opened, of: "r-own").isEmpty, "and nothing is asked for that says less than it")
        // A write the server turned down for itself is no word of this device's that stands: the mark is made.
        waiting.conflict = false
        let other = ControllerHarness(TodayFixtures.app, clock: time, environment: startEnvironment(time), performsEffects: false)
        await other.deliver(.discovered(state.discovery ?? TodayFixtures.discovery))
        await other.deliver(.records(.linked(LinkSnapshot(phase: .signedIn, server: TodayFixtures.server, online: true))))
        await other.deliver(.records(.loaded(Array(state.linked.records.values), cursor: nil, queue: [waiting])))
        await other.deliver(.start(.kept(StartsKept(places: TodayFixtures.places, sends: ["r-own"]))))
        #expect(states(Sender(harness: other, clock: "11:30"), of: "r-own") == ["unknown"])
        // Saying the same again is not saying less: a write the server refused is made again once its record is
        // read, on the version then seen (`aReceiptIsWrittenOnTheVersionSeenAndARefusedWriteIsReadAgain`).
        #expect(TodayApp.settle("r-own", StartWrites.unknown("again"), in: state, after: ["r-own": .unknown]) != nil)
        #expect(TodayApp.settle("r-own", StartWrites.unknown("less"), in: state, after: ["r-own": .refused]) == nil)
        #expect(TodayApp.settle("r-own", StartWrites.sent(ts: nil, url: nil), in: state, after: ["r-own": .refused]) != nil)
    }

    /// The owner said a reply did not go and sent it again, while a look at the thread was still on its way.
    /// That look finds the first one: the second send is taken back before it posts, and the first is `sent`.
    @Test func aLookThatFindsTheReplyTakesBackASecondSendOfIt() async throws {
        for phase in ["counting", "reading"] {
            var sender = await Sender.make()
            await sender.open()
            let first = try await sender.upToThePost()
            _ = await sender.end(first, .unknown("Slack did not answer in time."))
            // Looked for, whole and late enough, and not found: his to say, and he says it.
            await sender.harness.send(.start(.check(task: pilot)))
            await sender.harness.deliver(
                .start(
                    .threadRead(
                        task: pilot, for: .settle(receipt: first), .read([], more: false), at: sender.zero.addingTimeInterval(121),
                        asked: sender.zero.addingTimeInterval(120))))
            // He looks once more, and without waiting for it says it did not go, and sends again.
            await sender.harness.send(.start(.check(task: pilot)))
            await sender.harness.send(.start(.didNotGo(task: pilot)))
            _ = await sender.hand(startWrites(sender.harness).suffix(1))
            #expect((await sender.receipts()).map(\.state) == [.refused])
            var second: String?
            if phase == "counting" {
                await sender.harness.send(.start(.send(task: pilot)))
                #expect(await sender.card()?.state == .counting)
            } else {
                second = try await sender.upToTheRead()
            }
            // The look answers: the first reply is in the thread after all.
            sender.harness.clearTrace()
            let mine = ThreadMessage(ts: TodayFixtures.slackTS("11:32"), at: TodayFixtures.at("11:32"), name: "You", mine: true, text: words)
            await sender.harness.deliver(
                .start(
                    .threadRead(
                        task: pilot, for: .settle(receipt: first), .read([mine], more: false), at: sender.zero.addingTimeInterval(5),
                        asked: sender.zero.addingTimeInterval(4))))
            #expect(!sender.posts, "\(phase): the second send does not go")
            let changes = sender.writes.flatMap(\.entries).filter { $0.kind == TodayKinds.receipt }
            #expect(changes.first { $0.recordID == first }?.properties?["state"] == "sent", "\(phase): it went, whatever was said of it")
            #expect(sender.writes.flatMap(\.entries).contains { $0.kind == TodayKinds.task && $0.properties == ["status": "done"] })
            if let second {
                #expect(
                    changes.first { $0.recordID == second }?.properties
                        == ["state": "refused", "error": "Withdrawn before anything was sent. The earlier reply had gone after all."])
                // And its own read, answering clean a moment later, posts nothing.
                sender.harness.clearTrace()
                await sender.harness.deliver(
                    .start(.threadRead(task: pilot, for: .send(receipt: second), .read([], more: false), at: sender.zero.addingTimeInterval(1))))
                #expect(sender.asked.isEmpty)
            } else {
                #expect(sender.asked.contains(.stopCounting(task: pilot)))
            }
        }
    }

    @Test func theTaskClosesOnSentAloneAndASuggestionAsATickOfItsRowClosesIt() async throws {
        // A suggestion, with a step still open under it: answered, it is done and its step goes with it.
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
        // Answered here and now: a row of what is done today on this device, as on every other, which lists it by
        // its record alone. It was never a task of the owner's, so a widget's count leaves it out, as it leaves
        // out a suggestion ticked from its row.
        let noted = await sender.harness.state.notes
        #expect(noted?.suggestedDone?.contains(pilot) != true && noted?.suggestedTicked == [pilot])
        #expect(noted?.doneAt?[pilot] != nil)
        let listed = await sender.harness.state
        let rows = DayEngine(TodayPresenter.day(listed, now: (noted?.doneAt?[pilot] ?? .distantPast).addingTimeInterval(60), calendar: TodayFixtures.calendar))
            .finishedToday.map(\.task.id)
        #expect(rows.contains(pilot) && !rows.contains("s-pilot-step"), "listed once, by its task: \(rows)")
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
        #expect(card.ask.line == "Maya, today 08:05")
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
            app.ended(bySessionChange: .start(.post(task: pilot, receipt: "r-1", target: target, text: words, by: .distantFuture)))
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
            .count(task: pilot, receipt: "r-1", until: .distantFuture),
            .post(task: pilot, receipt: "r-1", target: target, text: words, by: .distantFuture),
        ].map { app.ownKey(of: .start($0)) }
        #expect(Set(keys).count == 5 && !keys.contains(nil))
        #expect(app.ownKey(of: .start(.stopCounting(task: pilot))) == app.ownKey(of: .start(.count(task: pilot, receipt: "r-2", until: .distantPast))))
        #expect(app.ownKey(of: .start(.write([]))) == nil)
    }

    /// The reviewer's ninth finding: what the owner typed and did not send stayed on the device after clearing
    /// and after signing out, and the kept file was written again with the words in it.
    @Test func clearingAndSigningOutLeaveNothingTypedOnTheDevice() async throws {
        func saved(_ sender: Sender) -> StartsKept? {
            sender.starts.compactMap { effect -> StartsKept? in if case let .saveKept(kept) = effect { kept } else { nil } }.last
        }
        let out = LinkSnapshot(phase: .signedOut, server: TodayFixtures.server, online: true)
        for forgets in [TodayApp.Event.records(.cleared), .records(.linked(out))] {
            // A reply is typed, and kept on the device with where replies go.
            var sender = await Sender.make()
            await sender.open()
            await sender.harness.send(.start(.typed(task: pilot, text: "4.2, I think.")))
            await sender.harness.send(.start(.open(task: "s-contract")))
            #expect(saved(sender)?.drafts == [pilot: "4.2, I think."] && saved(sender)?.places.isEmpty == false)
            sender.harness.clearTrace()
            await sender.harness.deliver(forgets)
            // Gone from the state, and the file is written with nothing in it.
            #expect(saved(sender) == StartsKept(), "\(forgets)")
            #expect(await sender.harness.state.starts.replies.isEmpty)
            #expect(await sender.harness.state.starts.places.isEmpty)
            #expect(await sender.harness.state.starts.opened == nil)
            // Whatever is saved afterwards holds none of the words.
            sender.harness.clearTrace()
            await sender.harness.deliver(
                .start(.placesRead([TodayFixtures.said("m-s-pilot"): TodayFixtures.places[TodayFixtures.said("m-s-pilot")]!], none: [], failed: [])))
            #expect(saved(sender)?.drafts.isEmpty == true)
        }
        // The file is emptied even where it had not been read yet: nothing typed before is read back later.
        let unread = ControllerHarness(TodayFixtures.app, environment: startEnvironment("11:30"), performsEffects: false)
        await unread.deliver(.records(.linked(LinkSnapshot(phase: .signedIn, server: TodayFixtures.server, online: true))))
        await unread.deliver(.records(.cleared))
        #expect(unread.effects.contains(.start(.saveKept(StartsKept()))))
        // A send on its way when the device is cleared is taken back, and its receipt says so. Its read answering
        // afterwards posts nothing.
        var sending = await Sender.make()
        await sending.open()
        var receipt = try await sending.upToTheRead()
        sending.harness.clearTrace()
        await sending.harness.deliver(.records(.cleared))
        #expect(
            sending.writes.first?.entries.first?.properties
                == ["state": "refused", "error": "Withdrawn before anything was sent. What this device kept was cleared."])
        #expect(sending.writes.first?.entries.first?.recordID == receipt && saved(sending) == StartsKept())
        sending.harness.clearTrace()
        await sending.harness.deliver(
            .start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([], more: false), at: sending.zero.addingTimeInterval(1))))
        #expect(sending.asked.isEmpty)
        // Ten seconds that were running stop.
        var counting = await Sender.make()
        await counting.open()
        await counting.harness.send(.start(.send(task: pilot, text: words)))
        counting.harness.clearTrace()
        await counting.harness.deliver(.records(.cleared))
        #expect(counting.asked.contains(.stopCounting(task: pilot)) && saved(counting) == StartsKept())
        // A message already with the provider is past taking back: it stands until its answer, and none of its
        // words are kept beside it.
        var posting = await Sender.make()
        await posting.open()
        receipt = try await posting.upToThePost()
        posting.harness.clearTrace()
        await posting.harness.deliver(.records(.cleared))
        guard case .posting? = await posting.draft()?.phase else { return #expect(Bool(false), "a post is not taken back") }
        #expect(saved(posting) == StartsKept() && posting.writes.isEmpty)
        let after = await posting.end(receipt, .sent(ts: "1795174211.000300", url: nil))
        #expect(after.first?.entries.first?.properties?["state"] == "sent")
    }

    /// The list under the reply's field: Not now, Not mine, Wrong and why. One list of round rows, nothing
    /// selected until the owner picks, and nothing written before its Save.
    @Test func theOtherAnswersUnderTheFieldArePickedAndThenSaved() async throws {
        var sender = await Sender.make()
        await sender.open()
        var answers = try #require(await sender.card()?.answers)
        #expect(answers.label == "Instead of a reply" && answers.options.mark == .round)
        #expect(answers.options.rows.map(\.name) == ["Not now", "Not mine", "Wrong, and why"] && answers.options.selected == nil)
        // What choosing each means. The owner's own words have no line under their name: the field they open says
        // what to write, and a line that said it too would say it twice.
        #expect(
            answers.options.rows.map(\.line) == ["It leaves today and is in tomorrow's order.", "Won't do. Kept, so Moss suggests better.", nil])
        #expect(answers.save == ButtonPresentation("Save", role: .secondary, enabled: false, command: .start(.saveAnswer(task: pilot))))
        #expect(answers.wrong == nil && answers.options.rows.allSatisfy { !$0.suggested })
        // Save with nothing picked does nothing.
        sender.harness.clearTrace()
        await sender.harness.send(.start(.saveAnswer(task: pilot)))
        #expect(startWrites(sender.harness).isEmpty)
        // Not now. A pick writes nothing; its Save moves the task to tomorrow, as "When" does, and the pick is gone.
        await sender.harness.send(try #require(answers.options.rows.first?.command))
        answers = try #require(await sender.card()?.answers)
        #expect(answers.options.selected?.id == "notNow" && answers.save.enabled && startWrites(sender.harness).isEmpty)
        await sender.harness.send(try #require(answers.save.command))
        var written = startWrites(sender.harness)
        #expect(written.count == 1 && written[0].entries.map(\.recordID) == [pilot])
        #expect(
            written[0].entries.first?.properties
                == ["notBefore": .string(TodayFixtures.stamp(TodayFixtures.at("00:00", day: 1))), "deferrals": 1])
        #expect(await sender.card()?.answers?.options.selected == nil)
        // Wrong, and why. The row opens a field of its own; a Save with no words writes nothing and keeps the pick.
        sender.harness.clearTrace()
        await sender.harness.send(.start(.answer(task: pilot, .wrong)))
        answers = try #require(await sender.card()?.answers)
        #expect(answers.wrong?.placeholder == "What is wrong, or what to do instead")
        #expect(answers.wrong?.note == "Kept, so Moss suggests better.")
        await sender.harness.send(.start(.saveAnswer(task: pilot, words: "  ")))
        #expect(startWrites(sender.harness).isEmpty)
        #expect(await sender.card()?.answers?.options.selected?.id == "wrong")
        // With words: kept as a correction on the task, and sent to the assistant about it, as "Other" is.
        await sender.harness.send(.start(.saveAnswer(task: pilot, words: "Tomas owns the pilot now. ")))
        written = startWrites(sender.harness)
        #expect(written.count == 1 && written[0].entries.first?.kind == TodayKinds.correction)
        #expect(
            written[0].entries.first?.properties == ["subject": ["ref": .string("\(TodayKinds.task)/\(pilot)")], "text": "Tomas owns the pilot now."])
        let asked = sender.harness.effects.compactMap { effect -> (Exchange, [String])? in
            if case let .ask(exchange, _, context, _, _) = effect { (exchange, context) } else { nil }
        }
        #expect(asked.count == 1 && asked.first?.0.subject == .task(pilot) && asked.first?.0.question == "Tomas owns the pilot now.")
        #expect(asked.first?.1 == ["\(TodayKinds.task)/\(pilot)"])
        #expect(await sender.card()?.answers?.options.selected == nil)
        // Not mine, on an open task with a step: dropped with its step in one write, and a correction says why.
        var mine = await Sender.make { state in
            let step = TodayFixtures.task(
                "s-pilot-step", "Check the soak results", created: TodayFixtures.at("09:00"), extra: ["parent": .string("\(TodayKinds.task)/\(pilot)")])
            state.linked.records[RecordFold.key(step.kind, step.id)] = step
        }
        await mine.open()
        await mine.harness.send(.start(.answer(task: pilot, .notMine)))
        await mine.harness.send(.start(.saveAnswer(task: pilot)))
        written = startWrites(mine.harness)
        #expect(written.count == 2 && written[0].entries.map(\.recordID) == ["s-pilot-step", pilot])
        #expect(written[0].entries.allSatisfy { $0.properties == ["status": "abandoned"] })
        #expect(
            written[1].entries.first?.properties
                == ["subject": ["ref": .string("\(TodayKinds.task)/\(pilot)")], "text": "Not mine", "reason": "notmine"])
        #expect(await mine.record(TodayKinds.task, pilot)?["status"]?.text == "abandoned")
        // A suggestion takes the two it takes on its own page, by the same writes: "Not now" is no answer to one.
        var suggested = await Sender.make { $0.linked.records[RecordFold.key(TodayKinds.task, pilot)]?.properties["status"] = "proposed" }
        await suggested.open()
        answers = try #require(await suggested.card()?.answers)
        // On a suggested task the owner's words are named as its own list names them: "Bad suggestion".
        #expect(answers.options.rows.map(\.name) == ["Not mine", "Bad suggestion"])
        #expect(answers.options.rows.first?.line == "Won't do. Kept, so Moss suggests better.")
        await suggested.harness.send(.start(.answer(task: pilot, .notNow)))
        #expect(await suggested.card()?.answers?.options.selected == nil)
        await suggested.harness.send(.start(.answer(task: pilot, .notMine)))
        await suggested.harness.send(.start(.saveAnswer(task: pilot)))
        written = startWrites(suggested.harness)
        #expect(written.count == 2 && written[0].entries.first?.properties == ["status": "abandoned"])
        #expect(written[1].entries.first?.properties?["reason"] == "notmine")
        // While a send is on its way the list is not there, and its Save does nothing: one thing at a time.
        var counting = await Sender.make()
        await counting.open()
        await counting.harness.send(.start(.answer(task: pilot, .notMine)))
        await counting.harness.send(.start(.send(task: pilot, text: words)))
        #expect(await counting.card()?.answers == nil)
        counting.harness.clearTrace()
        await counting.harness.send(.start(.saveAnswer(task: pilot)))
        #expect(startWrites(counting.harness).isEmpty)
        // Nor while a reply may have gone.
        var doubted = await Sender.make()
        await doubted.open()
        let receipt = try await doubted.upToThePost()
        _ = await doubted.end(receipt, .unknown("Slack did not answer in time."))
        #expect(await doubted.card()?.answers == nil)
        // A repository whose corrections say no reason offers no "Not mine", and one that keeps none offers neither.
        let plain = TodayFixtures.state(at: "11:30") { state in
            TodayFixtures.starts(&state)
            state.discovery?.correctionReason = false
        }
        let engine = DayEngine(TodayPresenter.day(plain, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        let offered = engine.replyAnswers(try #require(engine.day.task(pilot)))
        #expect(!engine.keepsReasons && offered == [.notNow, .wrong])
        let bare = TodayFixtures.state(at: "11:30") { state in
            TodayFixtures.starts(&state)
            state.discovery?.present.removeAll { $0 == TodayKinds.correction }
            state.discovery?.taskMoves = false
        }
        let none = DayEngine(TodayPresenter.day(bare, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        let unkept = try #require(none.day.task(pilot))
        #expect(none.replyAnswers(unkept).isEmpty && none.reply(unkept)?.answers == nil)
    }

    /// The reply at each state a view meets, as the fixtures name them: what a gallery draws is the engine's
    /// own card, so each name holds the parts its state is made of.
    @Test func theReplyFixturesHoldEachStateAViewDraws() throws {
        #expect(
            TodayFixtures.replyStates.map(\.name) == [
                "reply-writing", "reply-counting", "reply-sending", "reply-withdrawn", "reply-gone", "reply-refused", "reply-doubt", "reply-still-checking",
                "reply-not-found", "reply-cannot-tell", "reply-your-word", "reply-copy",
            ])
        for scene in TodayFixtures.replyStates { #expect(TodayFixtures.reply(scene.name) != nil, "\(scene.name)") }
        let writing = try #require(TodayFixtures.reply("reply-writing"))
        #expect(writing.state == .writing && writing.goes == "To Lena, direct message" && writing.send != nil && writing.since?.lines.count == 2)
        #expect(TodayFixtures.reply("reply-counting")?.countdown != nil && TodayFixtures.reply("reply-sending")?.sending == "Sending…")
        #expect(TodayFixtures.reply("reply-withdrawn")?.notice == "Lena Fischer wrote since. Not sent.")
        let gone = try #require(TodayFixtures.reply("reply-gone"))
        #expect(gone.state == .writing && gone.since?.note == "The message this answers is no longer there.")
        #expect(gone.notice == "The message this answers is no longer there. Not sent." && gone.field?.text.isEmpty == false)
        #expect(TodayFixtures.reply("reply-refused")?.notice?.hasPrefix("Not sent. Slack cannot find") == true)
        // A reply that may have gone always has its way to the thread as a button that tells the core.
        let doubt = try #require(TodayFixtures.reply("reply-doubt")?.doubt)
        #expect(doubt.check != nil && doubt.notGone == nil && doubt.went == nil && doubt.unmatched.isEmpty)
        #expect(doubt.open?.title == "Open the thread" && doubt.open?.role == .quiet && doubt.open?.url == doubt.link?.url)
        #expect(doubt.open?.command == .start(.open(task: "s-pilot")))
        #expect(TodayFixtures.reply("reply-still-checking")?.doubt?.checking == true && TodayFixtures.reply("reply-still-checking")?.doubt?.check == nil)
        let missed = try #require(TodayFixtures.reply("reply-not-found")?.doubt)
        #expect(missed.note == "Looked at 11:33: your reply is not in the thread." && missed.notGone != nil && missed.went == nil && missed.ask == nil)
        // A look that cannot tell: the owner's own message there is shown, the thread is the way forward, and
        // neither answer is offered yet.
        let untold = try #require(TodayFixtures.reply("reply-cannot-tell")?.doubt)
        #expect(untold.note == "You wrote there since, and this reply cannot be told from that by its words. Open the thread to look.")
        #expect(
            untold.unmatched == [
                ReplyCard.Line(id: TodayFixtures.slackTS("11:32"), who: "You", time: "today 11:32", text: "4.2, as agreed with Tomas.", mine: true)
            ])
        #expect(untold.open?.role == .secondary && untold.check != nil && untold.went == nil && untold.notGone == nil && untold.ask == nil)
        // The thread was opened from the row: both answers, as the owner's own word.
        let word = try #require(TodayFixtures.reply("reply-your-word")?.doubt)
        #expect(word.note == "The thread holds more than could be read from here. Open it to look.")
        #expect(word.ask == "You opened the thread at 11:35. Did your reply go?" && word.open?.role == .quiet)
        #expect(word.went?.title == "It went" && word.went?.command == .start(.went(task: "s-pilot")))
        #expect(word.notGone?.title == "It did not go" && word.notGone?.command == .start(.didNotGo(task: "s-pilot")))
        let copy = try #require(TodayFixtures.reply("reply-copy"))
        #expect(copy.copy?.button.title == "Copy and open" && copy.send == nil)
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
    @Test func aCountdownSaysHowMuchIsLeftAndCountsItsSecondsInWords() throws {
        let began = TodayFixtures.at("11:30")
        let countdown = ReplyCard.Countdown(began: began, ends: began.addingTimeInterval(10), line: "Sending in 10 seconds", stop: ButtonPresentation("Stop"))
        // From 1 to 0 between its two instants, and no further either way.
        #expect(countdown.left(at: began) == 1 && countdown.left(at: began.addingTimeInterval(2.5)) == 0.75)
        #expect(countdown.left(at: began.addingTimeInterval(10)) == 0 && countdown.left(at: began.addingTimeInterval(40)) == 0)
        #expect(countdown.left(at: began.addingTimeInterval(-3)) == 1)
        // The seconds left, rounded up: ten is said until the first second has passed, and one until the end.
        #expect(countdown.line(at: began) == "Sending in 10 seconds" && countdown.line(at: began.addingTimeInterval(0.4)) == "Sending in 10 seconds")
        #expect(countdown.line(at: began.addingTimeInterval(3)) == "Sending in 7 seconds")
        #expect(countdown.line(at: began.addingTimeInterval(9.01)) == "Sending in 1 second")
        #expect(countdown.line(at: began.addingTimeInterval(10)) == "Sending\u{2026}" && countdown.line(at: began.addingTimeInterval(30)) == "Sending\u{2026}")
        #expect(countdown.line(at: began.addingTimeInterval(-3)) == "Sending in 10 seconds")
        // The card the engine makes says the same at the instant Send was pressed, and its Stop takes the send back.
        let card = try #require(TodayFixtures.reply("reply-counting")?.countdown)
        #expect(card.line == card.line(at: card.began) && card.ends.timeIntervalSince(card.began) == ReplyDraft.countdown)
        #expect(card.stop.command == .start(.stop(task: "s-pilot")))
        // One of no length has nothing left.
        #expect(ReplyCard.Countdown(began: began, ends: began, line: "", stop: ButtonPresentation("Stop")).left(at: began) == 0)
    }
}

// MARK: A send follows the owner

private let checklist = "s-checklist"

/// What the pane says of the replies on their way and of the ones that did
/// not go (`SendLine`), whatever the screen is showing: a send whose card
/// left the screen counted on with no Stop in view, and went out or was
/// taken back with nothing said.
@Suite("A send follows the owner", .timeLimit(.minutes(10)))
struct SendLineTests {
    private func lines(_ sender: Sender) async -> [SendLine] { await sender.harness.presentation.pane.sends }

    @Test func aReplyThatIsOnlyWrittenHasNoLine() async throws {
        var sender = await Sender.make()
        #expect(await lines(sender).isEmpty)
        await sender.open()
        await sender.harness.send(.start(.typed(task: pilot, text: words)))
        await sender.harness.send(.start(.answer(task: pilot, .notNow)))
        #expect(await lines(sender).isEmpty, "typing, reading the thread and picking another answer send nothing")
        // No day the fixtures draw holds one: nothing is on its way in a picture that does not say so.
        for fixture in TodayFixtures.all + TodayFixtures.next { #expect(fixture.app.pane.sends.isEmpty, "\(fixture.name)") }
    }

    @Test func whileItCountsTheLineIsWhereItGoesAndTheRepliesOwnTenSecondsWithTheirStop() async throws {
        var sender = await Sender.make()
        await sender.open()
        await sender.harness.send(.start(.send(task: pilot, text: words)))
        let card = try #require(await sender.card())
        let line = try #require(await lines(sender).first)
        #expect(await lines(sender).count == 1)
        #expect(line.id == pilot && line.title == "Tell Lena which build goes to the pilot" && line.page == .task(pilot))
        #expect(line.state == .counting && line.goes == "To Lena, direct message" && line.sending == nil && line.notice == nil)
        #expect(line.open == nil && line.close == nil, "a send on its way is stopped, not put away")
        // The same ten seconds the reply's card draws, and the same Stop: one send, counted once.
        #expect(line.countdown == card.countdown && line.countdown?.began == sender.now && line.countdown?.ends == sender.now.addingTimeInterval(10))
        #expect(line.countdown?.stop.command == .start(.stop(task: pilot)))
        #expect(line.said == "Your reply. To Lena, direct message. Tell Lena which build goes to the pilot")
        // Stop, from the line as from the card: the send is taken back, and with nothing to say the line is gone.
        if let stop = line.countdown?.stop.command { await sender.harness.send(stop) }
        #expect(await lines(sender).isEmpty)
        #expect(await sender.card()?.state == .writing && sender.asked.last == .stopCounting(task: pilot))
    }

    @Test func pastZeroItSaysSendingUntilTheProviderAnswersAndAReplyThatWentHasNoLine() async throws {
        var sender = await Sender.make()
        await sender.open()
        // The receipt is being kept.
        var receipt = try await sender.sendAndCount()
        var line = try #require(await lines(sender).first)
        #expect(line.state == .sending && line.sending == "Sending\u{2026}" && line.countdown == nil && line.goes == "To Lena, direct message")
        #expect(line.notice == nil && line.open == nil && line.close == nil)
        // The thread is read, and the message is with the provider: the same line, which no tap takes back.
        sender = await Sender.make()
        await sender.open()
        _ = try await sender.upToTheRead()
        #expect(await lines(sender).map(\.state) == [.sending])
        sender = await Sender.make()
        await sender.open()
        receipt = try await sender.upToThePost()
        line = try #require(await lines(sender).first)
        let said = await sender.card()?.sending
        #expect(line.state == .sending && line.sending == said)
        // It went: the task is finished, as a tick finishes one, and nothing more is said of the send.
        _ = await sender.end(receipt, .sent(ts: "1795174211.000300", url: nil))
        #expect(await lines(sender).isEmpty)
        #expect(await sender.record(TodayKinds.task, pilot)?["status"]?.text == "done")
    }

    @Test func aSendThatDidNotGoSaysWhyWhereItWasToGoAndTheWayToItsReply() async throws {
        var sender = await Sender.make()
        await sender.open()
        let receipt = try await sender.upToTheRead()
        let newer = ThreadMessage(ts: TodayFixtures.slackTS("11:30", 300), at: sender.now, name: "Lena Fischer", text: "Never mind, Tomas told me: 4.2.")
        await sender.harness.deliver(
            .start(.threadRead(task: pilot, for: .send(receipt: receipt), .read([newer], more: false), at: sender.zero.addingTimeInterval(1))))
        var line = try #require(await lines(sender).first)
        #expect(await lines(sender).count == 1)
        #expect(line.state == .notSent && line.notice == "Lena Fischer wrote since. Not sent." && line.goes == "To Lena, direct message")
        #expect(line.notice == (await sender.card())?.notice, "the words the reply's own card says")
        #expect(line.countdown == nil && line.sending == nil)
        // One button opens the task's page, where the reply is; the other puts the line away, and sends nothing.
        #expect(line.open == ButtonPresentation("Open the reply", role: .secondary, opens: .task(pilot)) && line.page == .task(pilot))
        #expect(line.close == ButtonPresentation("Close", role: .quiet))
        // Sent again: it is on its way again, and what it said of the send before is said no more.
        _ = try await sender.sendAndCount(text: nil)
        line = try #require(await lines(sender).first)
        #expect(line.state == .sending && line.notice == nil && line.open == nil)

        // The provider refused it: its own words.
        var refused = await Sender.make()
        await refused.open()
        let second = try await refused.upToThePost()
        _ = await refused.end(second, .refused("Slack cannot find this conversation."))
        #expect(await lines(refused).map(\.notice) == ["Not sent. Slack cannot find this conversation."])
        // It ended in doubt: the reply may have gone, which its card says in place of a field. That is no notice
        // of a send that did not go, and there is no line.
        var doubt = await Sender.make()
        await doubt.open()
        let third = try await doubt.upToThePost()
        _ = await doubt.end(third, .unknown("Slack did not answer in time."))
        #expect(await doubt.card()?.state == .doubt)
        #expect(await lines(doubt).isEmpty)
    }

    /// Leaving the app takes back a send that is counting, as before. Back
    /// in the app, the line says so wherever the owner is, with the way to
    /// the reply.
    @Test func aSendTakenBackBecauseTheAppWasLeftIsSaidOnTheWayBack() async throws {
        var sender = await Sender.make()
        await sender.open()
        await sender.harness.send(.start(.send(task: pilot, text: words)))
        #expect(await lines(sender).map(\.state) == [.counting])
        await sender.harness.send(.leftFront)
        var line = try #require(await lines(sender).first)
        #expect(line.state == .notSent && line.notice == "You left the app. Not sent.")
        #expect(line.goes == "To Lena, direct message" && line.open?.title == "Open the reply" && line.open?.opens == .task(pilot))
        // Back in front, a minute later: it still says so, until the owner has had it.
        await sender.harness.advance(by: 60)
        await sender.harness.send(.foreground)
        line = try #require(await lines(sender).first)
        #expect(line.state == .notSent && line.notice == "You left the app. Not sent.")
        #expect(await sender.card()?.field?.text == words, "the words are in the field")
        // Past zero, likewise.
        var later = await Sender.make()
        await later.open()
        _ = try await later.upToTheRead()
        await later.harness.send(.leftFront)
        #expect(await lines(later).map(\.notice) == ["You left the app. Not sent."])
    }

    @Test func twoSendsAreTwoLinesInTheOrderTheyBegan() async throws {
        var sender = await Sender.make()
        await sender.open()
        await sender.open(checklist, since: [])
        // The checklist's first, four seconds before the pilot's: by when each began, not by name.
        await sender.harness.send(.start(.send(task: checklist, text: "Ines owns it.")))
        await sender.harness.advance(by: 4)
        await sender.harness.send(.start(.send(task: pilot, text: words)))
        var both = await lines(sender)
        #expect(both.map(\.id) == [checklist, pilot] && both.map(\.state) == [.counting, .counting])
        #expect(both.map(\.goes) == ["In the thread in #launch", "To Lena, direct message"])
        try #require(both.count == 2)
        #expect(both[0].countdown?.began == sender.now.addingTimeInterval(-4) && both[1].countdown?.began == sender.now)
        #expect(both[0].countdown?.stop.command == .start(.stop(task: checklist)) && both[1].countdown?.stop.command == .start(.stop(task: pilot)))
        // The first is taken back by a message that arrived, and stays where it stood: its send began first.
        let newer = ThreadMessage(ts: TodayFixtures.slackTS("11:30", 300), at: sender.now, name: "Ines Duarte", text: "I have it.")
        await sender.harness.deliver(.start(.threadRead(task: checklist, for: .open, .read([newer], more: false), at: sender.now)))
        both = await lines(sender)
        #expect(both.map(\.id) == [checklist, pilot] && both.map(\.state) == [.notSent, .counting])
        #expect(both.first?.notice == "Ines Duarte wrote since. Not sent." && both.first?.goes == "In the thread in #launch")
        // Stopping one leaves the other as it is.
        await sender.harness.send(.start(.stop(task: pilot)))
        #expect(await lines(sender).map(\.id) == [checklist])
        // Sent again later, it stands after a send that began before it.
        await sender.harness.advance(by: 30)
        await sender.harness.send(.start(.send(task: pilot, text: words)))
        await sender.harness.advance(by: 2)
        await sender.harness.send(.start(.send(task: checklist, text: "Ines owns it.")))
        #expect(await lines(sender).map(\.id) == [pilot, checklist])
    }

    @Test func aLineOfATaskThatWasClosedOpensTheTaskAndSaysNothingOfAReplyThatMayHaveGone() async throws {
        // The task was ticked done on another device while its reply counted: the send is taken back at zero.
        var sender = await Sender.make()
        await sender.open()
        await sender.harness.send(.start(.send(task: pilot, text: words)))
        guard case let .count(_, receipt, until)? = sender.asked.last else { return #expect(Bool(false)) }
        await sender.close(as: "done")
        await sender.harness.deliver(.start(.due(task: pilot, receipt: receipt, at: until)))
        let line = try #require(await lines(sender).first)
        #expect(line.state == .notSent && line.notice == "This task was closed. Not sent.")
        // Its page holds no reply any more: the button says what it opens.
        #expect(line.open == ButtonPresentation("Open the task", role: .secondary, opens: .task(pilot)))
        // The lines are the engine's, from the drafts alone: a state laid down by hand says the same.
        let engine = DayEngine(
            TodayPresenter.day(
                TodayFixtures.state(at: "11:30") { state in
                    TodayFixtures.starts(&state)
                    var gone = ReplyDraft()
                    gone.notice = "It took too long. Not sent."
                    state.starts.replies["no-such-task"] = gone
                    state.starts.replies[checklist] = ReplyDraft()
                }, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        // A task that is no longer there has a line with no way to open it, and a draft with nothing to say has none.
        let gone = try #require(engine.sendLines.first)
        #expect(engine.sendLines.map(\.id) == ["no-such-task"] && gone.open == nil && gone.close?.title == "Close")
        #expect(gone.title.isEmpty && gone.said == "Your reply")
        #expect(engine.pane.sends == engine.sendLines)
    }

    /// A send's Stop says whose reply it stops to a screen reader: who
    /// asked, where the task says so, else the task, and the words alone
    /// where the task is gone. On the reply's card and on its line it is
    /// the same button.
    @Test func aSendsStopSaysWhoseReplyItStops() async throws {
        var sender = await Sender.make()
        await sender.open()
        await sender.harness.send(.start(.send(task: pilot, text: words)))
        let card = try #require(await sender.card())
        let line = try #require(await lines(sender).first)
        #expect(line.countdown == card.countdown && line.countdown?.stop.said == "Stop sending your reply to Lena")
        let engine = DayEngine(
            TodayPresenter.day(
                TodayFixtures.state(at: "11:30") { state in
                    TodayFixtures.starts(&state)
                    // A task that names nobody: nothing says who asked.
                    state.linked.records[RecordFold.key(TodayKinds.task, "t-nobody")] = TodayFixtures.task(
                        "t-nobody", "Renew the vendor contract", created: TodayFixtures.at("09:00"))
                }, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        #expect(engine.stopSaid(pilot) == "Stop sending your reply to Lena")
        #expect(engine.stopSaid("t-nobody") == "Stop sending your reply: Renew the vendor contract")
        #expect(engine.stopSaid("no-such-task") == "Stop sending your reply")
    }
}
