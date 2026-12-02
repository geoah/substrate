import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateDevice
import SubstrateLocal
import SubstrateRuntime
import SubstrateScreens
import SubstrateTesting
import Testing

@testable import TodayCore

#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

// The send with its real work: the effects of this part, and the outbox's,
// are performed as the root performs them, against a scripted server that
// stands in for the provider's two functions and a real outbox on disk. No
// other effect of the root runs, so nothing but the send reaches the server.

private let slack = "providers.substrate.reamde.dev/slack"
private let readPath = "/api/v1/substrate.reamde.dev/core/function/providers.substrate.reamde.dev%2Fslack%2Freadmessages/call"
private let postPath = "/api/v1/substrate.reamde.dev/core/function/providers.substrate.reamde.dev%2Fslack%2Fpostmessage/call"
private let pilot = "s-pilot"
private let words = "4.2. It passed the soak test, and the nightly has not."

/// The server as the outbox writes to it: every write is taken, and kept in the order it came, with how many
/// messages had been posted by then.
private final class Taken: RecordWriter, @unchecked Sendable {
    struct Write: Sendable {
        var kind: String
        var id: String
        var method: String
        var properties: JSONObject
        /// How many messages the provider had been asked to post when this write arrived.
        var posted: Int
    }

    private let lock = NSLock()
    private var kept: [Write] = []
    private var turned: [(method: String, id: String, ifVersion: Int?)] = []
    private var versions: [String: Int] = [:]
    /// The records another device wrote: a write that names a version is refused unless it names the one held.
    private var held: Set<String> = []
    let posted: @Sendable () -> Int

    init(posted: @escaping @Sendable () -> Int) { self.posted = posted }

    var writes: [Write] { lock.withLock { kept } }
    /// The writes the server refused because the record had moved.
    var refused: [(method: String, id: String, ifVersion: Int?)] { lock.withLock { turned } }

    /// Another device wrote this record: it stands at this version.
    func moved(_ kind: String, _ id: String, to version: Int) {
        lock.withLock {
            versions["\(kind)/\(id)"] = version
            held.insert("\(kind)/\(id)")
        }
    }

    func write(_ method: String, _ kind: String, _ id: String, properties: JSONObject, ifVersion: Int?) async throws -> Int {
        let count = posted()
        return try lock.withLock {
            let key = "\(kind)/\(id)"
            if held.contains(key), let ifVersion, ifVersion != versions[key] {
                turned.append((method, id, ifVersion))
                throw ServerError(status: 409, code: "conflict", message: "\(key) is at version \(versions[key] ?? 0)")
            }
            kept.append(Write(kind: kind, id: id, method: method, properties: properties, posted: count))
            versions[key, default: 0] += 1
            return versions[key] ?? 1
        }
    }

    /// Every record asked after is there: the tasks the invented day holds were never written through here.
    func stored(_ kind: String, _ id: String) async throws -> Record? {
        lock.withLock { Record(id: id, kind: kind, properties: [:], version: versions["\(kind)/\(id)"] ?? 1) }
    }

    func purge(_ kind: String, _ id: String, ifVersion: Int?) async throws {}
    func delete(_ kind: String, _ id: String, ifVersion: Int?) async throws {}
}

/// The root with an outbox, its effects held, and this part's performed by hand.
private final class Rig: @unchecked Sendable {
    let app: TodayApp
    let outbox: Outbox
    let stub = StubTransport()
    let clock: TestClock
    let environment: AppEnvironment
    let harness: ControllerHarness<TodayApp>
    let server: Taken
    private var performed = 0
    /// The ten seconds of each send, running until the clock passes them.
    private var counting: [Task<TodayApp.Event?, Never>] = []
    /// Run before an effect of this part is performed: where a test leaves the app for a while.
    var before: (@Sendable (StartEffect) -> Void)?
    /// Whether the app leaves the front as this effect's work begins: its work still runs to its end, as the
    /// system lets an app that left a moment ago.
    var leaves: (@Sendable (StartEffect) -> Bool)?

    /// - Parameter chat: the provider's two functions as the finished ones answer, in place of a scripted answer.
    init(_ at: String = "11:30", chat: FakeChat? = nil) throws {
        outbox = Outbox(folder: try RepositoryFolder(root: temporaryFolder("today-send")))
        app = TodayApp(cache: nil, outbox: outbox, words: TodayApp.words(device: "this iPhone"), build: TodayFixtures.app.build)
        clock = TestClock(now: TodayFixtures.at(at))
        let transport: any HTTPTransport = chat ?? stub
        let client = SubstrateClient(server: TodayFixtures.server!, token: "t", transport: transport)
        var environment = AppEnvironment.testing(clock: clock, transport: transport, client: .fixed(client))
        environment.timeZone = TodayFixtures.zone
        self.environment = environment
        harness = ControllerHarness(app, clock: clock, environment: environment, performsEffects: false)
        let stub = stub
        server = Taken { chat?.posts.count ?? stub.sent("POST", postPath).count }
    }

    /// What the link does when the outbox holds something: it is sent, and the outbox says what the server took.
    func flush() async {
        await outbox.flush(server)
        let look = await outbox.report()
        await harness.deliver(.records(.queueReported(look.entries, landed: look.landed, order: look.order)))
        // The root acts on an outbox's report a moment after it comes.
        await harness.advance(by: 0.2)
    }

    func load() async {
        await startLoad(harness, "11:30")
        performed = harness.effects.count
    }

    /// Opened over records another launch left, with these kept as the device's own sends: what opening asks
    /// for is left to be performed.
    func open(_ records: [Record], own: [String]) async {
        await startLoad(harness, "11:30", kept: StartsKept(places: TodayFixtures.places, sends: own), clear: false) { state in
            for record in records { state.linked.records[RecordFold.key(record.kind, record.id)] = record }
        }
    }

    /// Performs what was asked for since the last time: this part's effects and the outbox's enqueue, each to its
    /// end, their events delivered in order, until nothing more is asked. The ten seconds are left running.
    func pump() async {
        var turns = 0
        while turns < 200 {
            turns += 1
            let effects = harness.effects
            guard performed < effects.count else { return }
            let effect = effects[performed]
            performed += 1
            switch effect {
            case .start(.count):
                guard case let .once(body) = app.perform(effect, in: environment) else { continue }
                counting.append(Task { await body() })
            case .start(.stopCounting):
                for task in counting { task.cancel() }
                counting = []
            case .start, .records(.enqueue):
                if case let .start(own) = effect { before?(own) }
                if case let .start(own) = effect, leaves?(own) == true {
                    leaves = nil
                    await harness.send(.leftFront)
                }
                switch app.perform(effect, in: environment) {
                case let .once(body):
                    if let event = await body() { await harness.deliver(event) }
                case let .sequence(make):
                    for await event in make() { await harness.deliver(event) }
                case .none, .cancel:
                    break
                }
                // The link sends what the outbox holds whenever its queue changed.
                switch effect {
                case .records(.enqueue), .start(.resolve): await flush()
                default: break
                }
            default:
                break
            }
        }
    }

    /// The clock passes the ten seconds, and what follows runs to its end.
    /// - Parameter more: how far the clock moves; 0 where a test moved it itself.
    func tenSeconds(more: TimeInterval = 10) async {
        clock.advance(by: more)
        let waiting = counting
        counting = []
        for task in waiting {
            if let event = await task.value { await harness.deliver(event) }
        }
        await pump()
    }

    func card() async -> ReplyCard? {
        let day = TodayPresenter.day(await harness.state, now: clock.now, calendar: TodayFixtures.calendar)
        return day.task(pilot).flatMap(DayEngine(day).reply)
    }

    func posts() -> [URLRequest] { stub.sent("POST", postPath) }
    func reads() -> [URLRequest] { stub.sent("POST", readPath) }

    func read(_ messages: String) {
        stub.replace("POST", readPath, json: #"{"output":{"messages":[\#(messages)],"through":"2026-11-19T11:30:00Z","more":false},"effects":0}"#)
    }

    static func message(_ ts: String, _ name: String, _ text: String, mine: Bool = false) -> String {
        let at = Timestamp.format(Date(timeIntervalSince1970: Double(ts) ?? 0), precision: .seconds)
        return #"{"ts":"\#(ts)","at":"\#(at)","user":{"id":"U1","name":"\#(name)"},"mine":\#(mine),"text":"\#(text)"}"#
    }
}

@Suite("The send's work", .timeLimit(.minutes(5)))
struct SendWorkTests {
    @Test func aReplyGoesOutOnceUnderItsReceiptAfterTheReceiptIsKept() async throws {
        let rig = try Rig()
        await rig.load()
        let since = Rig.message(TodayFixtures.slackTS("09:02"), "Lena Fischer", "The pilot group asked again. Do you know yet?")
        rig.read(since)
        rig.stub.on(
            "POST", postPath,
            json:
                #"{"output":{"channel":"D0LENA","ts":"1795174211.000300","permalink":"https://example.slack.com/archives/D0LENA/p1795174211000300"},"effects":0}"#
        )

        // Opened: the thread is read from the provider, from the ask on, and by the ask: the reply goes beside it.
        await rig.harness.send(.start(.reply(task: pilot)))
        await rig.pump()
        #expect(rig.reads().count == 1 && rig.posts().isEmpty)
        let opened = try JSONValue(data: try #require(rig.reads().first?.httpBody))
        let ask = TodayFixtures.slackTS("18:55", day: -1)
        #expect(opened == ["input": ["channel": "D0LENA", "limit": 50, "message": .string(ask), "after": .string(ask)]])
        #expect(await rig.card()?.since?.lines.map(\.text) == ["The pilot group asked again. Do you know yet?"])

        // Send: ten seconds in which nothing is read, kept or posted.
        await rig.harness.send(.start(.send(task: pilot, text: words)))
        await rig.pump()
        #expect(rig.reads().count == 1 && rig.posts().isEmpty)
        #expect(await rig.outbox.entries.isEmpty)
        #expect(rig.server.writes.isEmpty)
        #expect(await rig.card()?.state == .counting)

        // Zero: the receipt kept, the thread read once more from the newest message shown, then one post under its id.
        rig.read("")
        await rig.tenSeconds()
        #expect(rig.reads().count == 2 && rig.posts().count == 1)
        let atSend = try JSONValue(data: try #require(rig.reads().last?.httpBody))
        #expect(atSend["input"]?["after"] == .string(TodayFixtures.slackTS("09:02")) && atSend["input"]?["message"] == .string(ask))
        let post = try #require(rig.posts().first)
        let receipt = try #require(post.value(forHTTPHeaderField: "Idempotency-Key"))
        #expect(try JSONValue(data: try #require(post.httpBody)) == ["input": ["channel": "D0LENA", "text": .string(words)]])
        // The repository held the receipt before the message left: its create arrived with nothing posted yet, and
        // what settles it and finishes the task came after the one post.
        let taken = rig.server.writes
        #expect(taken.map(\.kind) == [TodayKinds.receipt, TodayKinds.receipt, TodayKinds.task])
        guard taken.count == 3 else { return }
        #expect(taken.map(\.id) == [receipt, receipt, pilot] && taken.map(\.method) == ["PUT", "PATCH", "PATCH"] && taken.map(\.posted) == [0, 1, 1])
        #expect(taken[0].properties["state"] == "sending" && taken[0].properties["text"] == .string(words))
        #expect(taken[1].properties["state"] == "sent" && taken[1].properties["url"] == "https://example.slack.com/archives/D0LENA/p1795174211000300")
        #expect(taken[2].properties == ["status": "done"])
        let order = rig.harness.effects.compactMap { effect -> String? in
            switch effect {
            case .records(.enqueue): "kept"
            case .start(.post): "post"
            case .start(.readThread): "read"
            default: nil
            }
        }
        #expect(order == ["read", "kept", "read", "post", "kept", "kept"], "the receipt, the thread, the post at once, and only then the settling")
        // Nothing waits in the outbox, and every write it was handed had an id of its own.
        #expect(await rig.outbox.entries.isEmpty)
        let handed = rig.harness.effects.flatMap { effect -> [UUID] in
            if case let .records(.enqueue(write)) = effect { write.entries.map(\.id) } else { [] }
        }
        #expect(Set(handed).count == 3 && !handed.contains(StartWrites.unminted))
        #expect(await rig.card()?.state == .sent)
        #expect(await rig.harness.state.linked.records[RecordFold.key(TodayKinds.task, pilot)]?["status"]?.text == "done")
    }

    @Test func aNewMessageAtZeroAndAStopBothSendNothing() async throws {
        let rig = try Rig()
        await rig.load()
        rig.read("")
        await rig.harness.send(.start(.reply(task: pilot)))
        await rig.pump()
        // Stopped inside the ten seconds: the clock passing them sends nothing.
        await rig.harness.send(.start(.send(task: pilot, text: words)))
        await rig.pump()
        await rig.harness.send(.start(.stop(task: pilot)))
        await rig.pump()
        await rig.tenSeconds()
        #expect(rig.reads().count == 1 && rig.posts().isEmpty)
        #expect(await rig.outbox.entries.isEmpty)
        #expect(rig.server.writes.isEmpty)
        // Sent again, and someone writes before zero: the read at zero withdraws it.
        await rig.harness.send(.start(.send(task: pilot)))
        await rig.pump()
        rig.read(Rig.message(TodayFixtures.slackTS("11:30", 400), "Lena Fischer", "Never mind, Tomas told me."))
        await rig.tenSeconds()
        #expect(rig.reads().count == 2 && rig.posts().isEmpty)
        // The receipt was kept before the read, so it is there, and it says nothing went.
        let taken = rig.server.writes
        #expect(taken.map(\.method) == ["PUT", "PATCH"] && taken.allSatisfy { $0.kind == TodayKinds.receipt && $0.posted == 0 })
        #expect(taken.last?.properties == ["state": "refused", "error": "Withdrawn before anything was sent. Lena Fischer wrote since."])
        let card = try #require(await rig.card())
        #expect(card.state == .writing && card.notice == "Lena Fischer wrote since. Not sent." && card.field?.text == words)
        #expect(card.since?.lines.last?.text == "Never mind, Tomas told me.")
        #expect(await rig.harness.state.linked.records[RecordFold.key(TodayKinds.task, pilot)]?["status"]?.text == "open")
    }

    /// The send's limits by the clock, held where the work reads it. The engine's own tests hand it instants;
    /// here the clock is moved to just inside and just past each limit before the work that reads it runs, so
    /// the direction of each comparison and its boundary are pinned from the clock to the provider.
    @Test func eachLimitOfASendHoldsToTheInstantWhereTheWorkReadsTheClock() async throws {
        let tooLong: JSONObject = ["state": "refused", "error": "Withdrawn before anything was sent. It took too long."]
        /// One send over the provider, with the clock moved by `move` as the named work is about to run.
        func send(count: TimeInterval = 10, _ move: @escaping @Sendable (StartEffect, TestClock, Date) -> Void) async throws -> (Rig, FakeChat) {
            let chat = FakeChat()
            chat.say(.init(ts: TodayFixtures.slackTS("18:55", day: -1), name: "Lena Fischer", text: "Which build should we give the pilot group on Monday?"))
            let rig = try Rig(chat: chat)
            await rig.load()
            await rig.harness.send(.start(.reply(task: pilot)))
            await rig.pump()
            let pressed = rig.clock.now
            await rig.harness.send(.start(.send(task: pilot, text: words)))
            await rig.pump()
            let clock = rig.clock
            // Zero is ten seconds after Send was pressed, where the ten seconds end on time.
            rig.before = { effect in move(effect, clock, pressed.addingTimeInterval(10)) }
            await rig.tenSeconds(more: count)
            return (rig, chat)
        }
        // The thirty seconds from zero to the post starting: a read that answers at them is in time, and its post
        // is made in that same instant.
        var (rig, chat) = try await send { effect, clock, zero in
            if case .readThread(_, .send, _, _) = effect { clock.advance(to: zero.addingTimeInterval(30)) }
        }
        #expect(chat.posts.count == 1, "thirty seconds: in time")
        #expect(await rig.card()?.state == .sent)
        // A thousandth past them: nothing is posted, and the receipt says why.
        (rig, chat) = try await send { effect, clock, zero in
            if case .readThread(_, .send, _, _) = effect { clock.advance(to: zero.addingTimeInterval(30.001)) }
        }
        #expect(chat.posts.isEmpty, "a moment past thirty seconds")
        #expect(rig.server.writes.last?.properties == tooLong)
        #expect(await rig.card()?.notice == "It took too long. Not sent.")
        // The five seconds from the read's answer to the post starting: the work that starts at them makes its call.
        (rig, chat) = try await send { effect, clock, _ in
            if case let .post(_, _, _, _, by) = effect { clock.advance(to: by) }
        }
        #expect(chat.posts.count == 1, "at the instant itself")
        #expect(await rig.card()?.state == .sent)
        // That instant is five seconds after the read answered, and no later than thirty after zero.
        let asked = rig.harness.effects.compactMap { effect -> Date? in if case let .start(.post(_, _, _, _, by)) = effect { by } else { nil } }
        let taken = rig.server.writes.first { $0.kind == TodayKinds.receipt && $0.method == "PUT" }
        #expect(asked.count == 1 && taken != nil)
        // A thousandth past it the work reads the clock and makes no call.
        (rig, chat) = try await send { effect, clock, _ in
            if case let .post(_, _, _, _, by) = effect { clock.advance(to: by.addingTimeInterval(0.001)) }
        }
        #expect(chat.posts.isEmpty, "a moment past the five seconds")
        #expect(rig.server.writes.last?.properties == tooLong)
        #expect(await rig.card()?.notice == "It took too long. Not sent.")
        // The post's instant is the read's answer and five seconds: measured, not assumed.
        (rig, chat) = try await send { effect, clock, zero in
            if case .readThread(_, .send, _, _) = effect { clock.advance(to: zero.addingTimeInterval(7)) }
            if case let .post(_, _, _, _, by) = effect {
                #expect(by == zero.addingTimeInterval(12), "seven seconds after zero, and five")
                clock.advance(to: by)
            }
        }
        #expect(chat.posts.count == 1)
        // The ten seconds themselves: their end five seconds late still sends, and a thousandth later the app was
        // away when they ended.
        (rig, chat) = try await send(count: 15) { _, _, _ in }
        #expect(chat.posts.count == 1, "five seconds late")
        (rig, chat) = try await send(count: 15.001) { _, _, _ in }
        #expect(chat.posts.isEmpty && rig.server.writes.isEmpty, "a moment later than that")
        #expect(await rig.card()?.notice == "The app was away when the ten seconds ended. Not sent.")
        #expect((await rig.card())?.field?.text == words)
    }

    /// The re-check's second finding, with the real work. Send, and the app leaves the front at eight seconds.
    /// The system keeps it running, so the ten seconds end on time by every clock: nothing is late, and only
    /// being told that the app left keeps the reply from going out with nobody looking.
    @Test func aSendLeftAtEightSecondsDoesNotGoThoughTheAppKeepsRunning() async throws {
        let chat = FakeChat()
        chat.say(.init(ts: TodayFixtures.slackTS("18:55", day: -1), name: "Lena Fischer", text: "Which build should we give the pilot group on Monday?"))
        let rig = try Rig(chat: chat)
        await rig.load()
        await rig.harness.send(.start(.reply(task: pilot)))
        await rig.pump()
        await rig.harness.send(.start(.send(task: pilot, text: words)))
        await rig.pump()
        // Eight seconds in, the app is no longer in front. It goes on running.
        rig.clock.advance(by: 8)
        await rig.harness.send(.leftFront)
        await rig.pump()
        // The ten seconds end, on time.
        rig.clock.advance(by: 2)
        await rig.tenSeconds(more: 0)
        #expect(chat.posts.isEmpty && chat.reads.count == 1, "nothing is read for sending, and nothing is posted")
        #expect(rig.server.writes.isEmpty && chat.messages.count == 1, "no receipt was kept: the send never reached zero")
        let card = try #require(await rig.card())
        #expect(card.state == .writing && card.notice == "The app was away when the ten seconds ended. Not sent." && card.field?.text == words)
        // Left a moment after zero instead, with the receipt kept and the thread about to be read: taken back
        // there too, and the receipt says so.
        let late = try Rig(chat: chat)
        await late.load()
        await late.harness.send(.start(.reply(task: pilot)))
        await late.pump()
        await late.harness.send(.start(.send(task: pilot, text: words)))
        await late.pump()
        let harness = late.harness
        late.leaves = { effect in if case .readThread(_, .send, _, _) = effect { true } else { false } }
        await late.tenSeconds()
        #expect(chat.posts.isEmpty)
        #expect(late.server.writes.map(\.method) == ["PUT", "PATCH"])
        #expect(
            late.server.writes.last?.properties
                == ["state": "refused", "error": "Withdrawn before anything was sent. The app was away when the ten seconds ended."])
        #expect(await harness.state.starts.replies[pilot]?.phase == .writing)
    }

    /// The reviewer's first blocker, with the real work: the app is left between the read and the post, and
    /// between the receipt and the read. The clock the work reads has moved an hour each time.
    @Test func theAppAwayBetweenTheReadAndThePostSendsNothing() async throws {
        // Away once the read had answered and before the post's work started: the work reads the clock and
        // makes no call.
        var rig = try Rig()
        await rig.load()
        rig.read("")
        rig.stub.on("POST", postPath, json: #"{"output":{"channel":"D0LENA","ts":"1795174211.000300"},"effects":0}"#)
        await rig.harness.send(.start(.reply(task: pilot)))
        await rig.pump()
        await rig.harness.send(.start(.send(task: pilot, text: words)))
        await rig.pump()
        let clock = rig.clock
        rig.before = { effect in if case .post = effect { clock.advance(by: 3600) } }
        await rig.tenSeconds()
        #expect(rig.reads().count == 2 && rig.posts().isEmpty, "the thread was read, and nothing was posted on it an hour later")
        var taken = rig.server.writes
        #expect(taken.map(\.method) == ["PUT", "PATCH"])
        #expect(taken.last?.properties == ["state": "refused", "error": "Withdrawn before anything was sent. It took too long."])
        var card = try #require(await rig.card())
        #expect(card.state == .writing && card.notice == "It took too long. Not sent." && card.field?.text == words && card.send != nil)
        // Away once the receipt had landed and before the thread was read: the read is made on the way back, its
        // answer carries the hour, and no post is asked for at all.
        rig = try Rig()
        await rig.load()
        rig.read("")
        rig.stub.on("POST", postPath, json: #"{"output":{"channel":"D0LENA","ts":"1795174211.000300"},"effects":0}"#)
        await rig.harness.send(.start(.reply(task: pilot)))
        await rig.pump()
        await rig.harness.send(.start(.send(task: pilot, text: words)))
        await rig.pump()
        let later = rig.clock
        rig.before = { effect in if case .readThread(_, .send, _, _) = effect { later.advance(by: 3600) } }
        await rig.tenSeconds()
        #expect(rig.posts().isEmpty)
        #expect(!rig.harness.effects.contains { if case .start(.post) = $0 { true } else { false } })
        taken = rig.server.writes
        #expect(taken.last?.properties == ["state": "refused", "error": "Withdrawn before anything was sent. It took too long."])
        card = try #require(await rig.card())
        #expect(card.state == .writing && card.notice == "It took too long. Not sent.")
        // The post's work, asked to start past its instant, answers that it made no call, whatever the session.
        let target = ReplyTarget(provider: slack, channel: "D0LENA", words: "To Lena, direct message")
        let overdue = TodayApp.Effect.start(.post(task: pilot, receipt: "r-late", target: target, text: words, by: rig.clock.now.addingTimeInterval(-1)))
        guard case let .once(body) = rig.app.perform(overdue, in: rig.environment) else { return #expect(Bool(false)) }
        #expect(await body() == .start(.posted(task: pilot, receipt: "r-late", .withdrawn("It took too long."), at: rig.clock.now)))
        #expect(rig.posts().isEmpty)
    }

    /// The reviewer's sixth finding, with a real outbox: this device left a send on its way, and another device
    /// has since found the message and settled the receipt as sent. The mark this device makes as it opens is
    /// refused by the server and dropped. Nothing is forced over `sent`.
    @Test func aMarkOfDoubtNeverOverwritesWhatAnotherDeviceSettled() async throws {
        let rig = try Rig()
        func receipt(_ state: String, version: Int) -> Record {
            Record(
                id: "r-own", kind: TodayKinds.receipt,
                properties: [
                    "task": .string("\(TodayKinds.task)/\(pilot)"), "act": "reply", "to": "To Lena, direct message", "text": .string(words),
                    "target": ["provider": .string(slack), "channel": "D0LENA", "after": .string(TodayFixtures.slackTS("09:02"))],
                    "state": .string(state), "approved": "send", "at": TodayFixtures.ts("11:20"),
                ], version: version)
        }
        rig.server.moved(TodayKinds.receipt, "r-own", to: 3)
        rig.read("")
        // What this device holds is the receipt as it left it: `sending`, at version 1.
        await rig.open([receipt("sending", version: 1)], own: ["r-own"])
        await rig.pump()
        // Its mark went out on the version it held, and the server turned it down.
        #expect(rig.server.refused.map(\.method) == ["PATCH"] && rig.server.refused.first?.ifVersion == 1)
        #expect(rig.server.writes.isEmpty, "nothing was written over the receipt")
        // It is not left in the outbox for a retry, or for the owner to force.
        #expect(await rig.outbox.entries.isEmpty)
        #expect(rig.harness.effects.contains { if case .start(.resolve) = $0 { true } else { false } })
        // Read again, the receipt is `sent`, and stays so: nothing more is asked of the server.
        await rig.harness.deliver(.records(.changed(RecordFold.key(TodayKinds.receipt, "r-own"), receipt("sent", version: 3))))
        await rig.harness.advance(by: 0.2)
        await rig.pump()
        #expect(rig.server.writes.isEmpty && rig.server.refused.count == 1)
        #expect(await rig.harness.state.linked.records[RecordFold.key(TodayKinds.receipt, "r-own")]?["state"]?.text == "sent")
    }

    /// The re-check's blocker. A question asked at the top level of a direct conversation, and answered by its
    /// asker in a thread under it: a read of the conversation alone sees nothing of that thread, so the row said
    /// nothing was said since and the reply went. The provider here answers by the input it is really sent.
    @Test func whatWasSaidInAThreadUnderTheQuestionIsReadAndTakesTheSendBack() async throws {
        let chat = FakeChat()
        let ask = TodayFixtures.slackTS("18:55", day: -1)
        chat.say(.init(ts: ask, name: "Lena Fischer", text: "Which build should we give the pilot group on Monday?"))
        // Lena answered that question, in a thread under it.
        chat.say(.init(ts: TodayFixtures.slackTS("09:10"), name: "Lena Fischer", text: "Never mind, Tomas told me: 4.2.", thread: ask))
        let rig = try Rig(chat: chat)
        await rig.load()
        // Opened: the read names the asked message, so what was said under it is read with the conversation.
        await rig.harness.send(.start(.reply(task: pilot)))
        await rig.pump()
        #expect(chat.reads == [["channel": "D0LENA", "limit": 50, "message": .string(ask), "after": .string(ask)]])
        var card = try #require(await rig.card())
        #expect(card.since?.lines.map(\.text) == ["Never mind, Tomas told me: 4.2."] && card.since?.note == "Read at 11:30.")
        // The owner answers all the same. While the ten seconds run Lena writes in that thread again, and at the top
        // level a moment before: both are newer than what the row had shown.
        await rig.harness.send(.start(.send(task: pilot, text: words)))
        await rig.pump()
        chat.say(.init(ts: TodayFixtures.slackTS("11:30", 200), name: "Lena Fischer", text: "Are you there?"))
        chat.say(.init(ts: TodayFixtures.slackTS("11:30", 300), name: "Lena Fischer", text: "Ignore my question above.", thread: ask))
        await rig.tenSeconds()
        // The read at the moment of sending names it too, from the newest message the row had shown. Nothing goes.
        #expect(
            chat.reads.count == 2
                && chat.reads.last == ["channel": "D0LENA", "limit": 50, "message": .string(ask), "after": .string(TodayFixtures.slackTS("09:10"))])
        #expect(chat.posts.isEmpty)
        card = try #require(await rig.card())
        #expect(card.state == .writing && card.notice == "Lena Fischer wrote since. Not sent." && card.field?.text == words)
        // What came back from the thread is shown with the rest, in the order it was said.
        #expect(card.since?.lines.map(\.text) == ["Never mind, Tomas told me: 4.2.", "Are you there?", "Ignore my question above."])
        #expect(rig.server.writes.last?.properties == ["state": "refused", "error": "Withdrawn before anything was sent. Lena Fischer wrote since."])
        // Sent again with nothing new since: it goes, into the conversation, as the row said it would.
        await rig.harness.send(.start(.send(task: pilot)))
        await rig.pump()
        await rig.tenSeconds()
        #expect(chat.reads.last == ["channel": "D0LENA", "limit": 50, "message": .string(ask), "after": .string(TodayFixtures.slackTS("11:30", 300))])
        #expect(chat.posts.count == 1)
        #expect(try JSONValue(data: try #require(chat.posts.first?.httpBody)) == ["input": ["channel": "D0LENA", "text": .string(words)]])
        #expect(await rig.card()?.state == .sent)
    }

    /// Two parts of one read can answer the same message: a reply in the thread under the question that was also
    /// sent to the conversation is in both. It is one message, shown once and counted once.
    @Test func aMessageAnsweredTwiceByOneReadIsOneMessage() async throws {
        let chat = FakeChat()
        let ask = TodayFixtures.slackTS("18:55", day: -1)
        chat.say(.init(ts: ask, name: "Lena Fischer", text: "Which build should we give the pilot group on Monday?"))
        chat.say(.init(ts: TodayFixtures.slackTS("09:10"), name: "Lena Fischer", text: "Any news?", thread: ask, broadcast: true))
        chat.say(.init(ts: TodayFixtures.slackTS("09:05"), name: "Lena Fischer", text: "Good morning."))
        let rig = try Rig(chat: chat)
        await rig.load()
        await rig.harness.send(.start(.reply(task: pilot)))
        await rig.pump()
        var card = try #require(await rig.card())
        #expect(card.since?.lines.map(\.text) == ["Good morning.", "Any news?"], "once each, the oldest first")
        #expect(Set(card.since?.lines.map(\.id) ?? []).count == 2, "a line's id is its message's, and no two lines share one")
        // The same at the moment of sending: a message answered twice is one newer message, and is shown once.
        await rig.harness.send(.start(.send(task: pilot, text: words)))
        await rig.pump()
        chat.say(.init(ts: TodayFixtures.slackTS("11:30", 300), name: "Lena Fischer", text: "Still there?", thread: ask, broadcast: true))
        await rig.tenSeconds()
        card = try #require(await rig.card())
        #expect(chat.posts.isEmpty && card.notice == "Lena Fischer wrote since. Not sent.")
        #expect(card.since?.lines.map(\.text) == ["Good morning.", "Any news?", "Still there?"])
    }

    /// The asked message is deleted. Reading by it fails with the provider's `thread_not_found`, which the server
    /// may report as the function's failure or as not found: either way the row says the message is gone, the
    /// send is taken back, no other function is called in the read's place and sending is not turned off.
    @Test func aDeletedQuestionIsSaidGoneWhicheverWayTheServerReportsIt() async throws {
        for notFound in [false, true] {
            let chat = FakeChat()
            chat.missingIsNotFound = notFound
            let ask = TodayFixtures.slackTS("18:55", day: -1)
            chat.say(.init(ts: ask, name: "Lena Fischer", text: "Which build should we give the pilot group on Monday?"))
            let rig = try Rig(chat: chat)
            await rig.load()
            await rig.harness.send(.start(.reply(task: pilot)))
            await rig.pump()
            await rig.harness.send(.start(.send(task: pilot, text: words)))
            await rig.pump()
            // Deleted while the ten seconds run.
            chat.delete(ask)
            await rig.tenSeconds()
            #expect(chat.posts.isEmpty, "\(notFound)")
            var card = try #require(await rig.card())
            #expect(card.state == .writing && card.notice == "The message this answers is no longer there. Not sent." && card.field?.text == words)
            #expect(
                rig.server.writes.last?.properties
                    == ["state": "refused", "error": "Withdrawn before anything was sent. The message this answers is no longer there."])
            // Opened again: the row says so in place.
            await rig.harness.send(.start(.reply(task: pilot)))
            await rig.pump()
            card = try #require(await rig.card())
            #expect(card.since?.note == "The message this answers is no longer there.")
            // Nothing else was asked of the server in the read's place, and the provider still sends.
            #expect(chat.strays.isEmpty && card.send != nil, "\(notFound)")
            #expect(await rig.harness.state.starts.noLiveRead.isEmpty)
        }
    }

    /// "It did not go" was offered for a reply that went. The provider keeps a text otherwise than it reads: a
    /// link written with its label reads as the label alone. The look compared what it read, which is not what
    /// was typed, found no match, and called the owner's own message there a miss.
    @Test func aReplyIsFoundByTheTextAsTheProviderHoldsItToo() async throws {
        let typed = "4.2. See <https://example.com/soak|the soak run> & tell Tomas."
        let chat = FakeChat()
        let ask = TodayFixtures.slackTS("18:55", day: -1)
        chat.say(.init(ts: ask, name: "Lena Fischer", text: "Which build should we give the pilot group on Monday?"))
        chat.stores = { _ in ("4.2. See the soak run & tell Tomas.", "4.2. See <https://example.com/soak|the soak run> &amp; tell Tomas.") }
        chat.next(.postsUnheard)
        let rig = try Rig(chat: chat)
        await rig.load()
        await rig.harness.send(.start(.reply(task: pilot)))
        await rig.pump()
        await rig.harness.send(.start(.send(task: pilot, text: typed)))
        await rig.pump()
        await rig.tenSeconds()
        #expect(chat.posts.count == 1 && chat.messages.last?.mine == true)
        #expect(await rig.card()?.state == .doubt)
        // Looked for long after: the message is the owner's, after the kept point, and its raw text is the reply's.
        rig.clock.advance(by: 600)
        await rig.harness.send(.start(.check(task: pilot)))
        await rig.pump()
        #expect(await rig.card()?.state == .sent, "found, and not offered as one that did not go")
        #expect(chat.posts.count == 1)
        #expect(rig.server.writes.contains { $0.kind == TodayKinds.receipt && $0.properties["state"] == "sent" })
    }

    /// The re-check's ninth finding, over the provider: the reply went, its answer was lost, and by the time
    /// anyone looks more than a hundred messages follow it. Every look takes the newest hundred and says it left
    /// some out. The owner opens the thread from the row, sees the reply, and says so.
    @Test func aBusyConversationIsSettledByTheOwnersWordAfterTheyLooked() async throws {
        let chat = FakeChat()
        let ask = TodayFixtures.slackTS("18:55", day: -1)
        chat.say(.init(ts: ask, name: "Lena Fischer", text: "Which build should we give the pilot group on Monday?"))
        chat.next(.postsUnheard)
        let rig = try Rig(chat: chat)
        await rig.load()
        await rig.harness.send(.start(.reply(task: pilot)))
        await rig.pump()
        await rig.harness.send(.start(.send(task: pilot, text: words)))
        await rig.pump()
        await rig.tenSeconds()
        #expect(chat.posts.count == 1 && chat.messages.last?.text == words)
        // An afternoon of talk follows it.
        let sent = Int(Double(try #require(chat.messages.last?.ts)) ?? 0)
        for index in 1 ... 120 { chat.say(.init(ts: "\(sent + 60 + index).000100", name: "Lena Fischer", text: "Message \(index)")) }
        rig.clock.advance(by: 3 * 3600)
        await rig.harness.send(.start(.check(task: pilot)))
        await rig.pump()
        #expect(chat.reads.last?["limit"] == 100)
        var doubt = try #require(await rig.card()?.doubt)
        #expect(doubt.note == "The thread holds more than could be read from here. Open it to look." && doubt.went == nil && doubt.notGone == nil)
        // Looked for again, it says the same: no look from here can reach the reply any more.
        await rig.harness.send(.start(.check(task: pilot)))
        await rig.pump()
        #expect((await rig.card())?.doubt?.went == nil)
        // The owner opens the thread from the row, and comes back.
        await rig.harness.send(try #require(doubt.open?.command))
        await rig.pump()
        doubt = try #require(await rig.card()?.doubt)
        #expect(doubt.went != nil && doubt.notGone != nil)
        await rig.harness.send(try #require(doubt.went?.command))
        await rig.pump()
        // Sent, by the owner's word, once: nothing was posted a second time, and the task is done.
        #expect(chat.posts.count == 1)
        let taken = rig.server.writes.filter { $0.kind == TodayKinds.receipt }
        #expect(taken.last?.properties["state"] == "sent" && taken.last?.properties["result"] == ["note": "You said it went."])
        #expect(await rig.card()?.state == .sent)
        #expect(await rig.harness.state.linked.records[RecordFold.key(TodayKinds.task, pilot)]?["status"]?.text == "done")
    }

    /// The re-check's sixth finding, over the provider. The device gives the post up after forty-five seconds;
    /// the request reaches the server only then, and the message lands twenty seconds later. A look made ten
    /// seconds after the doubt was recorded used to be a miss, and "It did not go" then let the owner send the
    /// reply a second time.
    @Test func aPostThatLandsLateIsFoundAndNeverOfferedAsOneThatDidNotGo() async throws {
        let chat = FakeChat()
        let ask = TodayFixtures.slackTS("18:55", day: -1)
        chat.say(.init(ts: ask, name: "Lena Fischer", text: "Which build should we give the pilot group on Monday?"))
        chat.next(.lost)
        let rig = try Rig(chat: chat)
        await rig.load()
        await rig.harness.send(.start(.reply(task: pilot)))
        await rig.pump()
        await rig.harness.send(.start(.send(task: pilot, text: words)))
        await rig.pump()
        // The call is with the provider for forty-five seconds, and no answer comes.
        let clock = rig.clock
        chat.whilePosting = { clock.advance(by: 45) }
        await rig.tenSeconds()
        chat.whilePosting = nil
        #expect(chat.posts.count == 1)
        #expect(await rig.card()?.state == .doubt)
        // The doubt was recorded as the call ended, forty-five seconds and a moment after zero: a miss counts from
        // thirty seconds after that, which is later than forty-five after the post could last begin.
        let from = try #require(await rig.harness.state.starts.replies[pilot]?.settlesFrom)
        let recorded = from.addingTimeInterval(-30)
        #expect(recorded <= rig.clock.now && recorded > rig.clock.now.addingTimeInterval(-2))
        // Ten seconds on the owner looks. The thread, read whole, does not hold the reply: it has not landed yet.
        rig.clock.advance(to: recorded.addingTimeInterval(10))
        await rig.harness.send(.start(.check(task: pilot)))
        await rig.pump()
        var doubt = try #require(await rig.card()?.doubt)
        #expect(doubt.notGone == nil && doubt.checking, "no miss, and nothing to press")
        await rig.harness.send(.start(.didNotGo(task: pilot)))
        await rig.pump()
        #expect(await rig.card()?.state == .doubt)
        // The message lands, twenty seconds after the device gave it up.
        let landed = "\(Int(recorded.addingTimeInterval(20).timeIntervalSince1970)).000100"
        chat.say(.init(ts: landed, name: "You", text: words, mine: true))
        // Thirty seconds after the doubt was recorded the thread is read again by itself, and finds it.
        rig.clock.advance(to: recorded.addingTimeInterval(29.9))
        await rig.harness.deliver(.ticked(rig.clock.now))
        await rig.pump()
        doubt = try #require(await rig.card()?.doubt)
        #expect(doubt.checking && doubt.notGone == nil, "not read again a moment early")
        rig.clock.advance(to: recorded.addingTimeInterval(30))
        await rig.harness.deliver(.ticked(rig.clock.now))
        await rig.pump()
        #expect(await rig.card()?.state == .sent)
        #expect(chat.posts.count == 1 && chat.messages.filter { $0.mine }.count == 1, "one message of the owner's, and no second post")
    }

    /// The other half of it: a reply that may have gone went into the conversation, so it is looked for there
    /// and by no message. An ask deleted meanwhile, which a read that named it would fail on, costs the look nothing.
    @Test func aReplyThatMayHaveGoneIsLookedForInTheConversationAndNeverByTheAskedMessage() async throws {
        let chat = FakeChat()
        let ask = TodayFixtures.slackTS("18:55", day: -1)
        chat.say(.init(ts: ask, name: "Lena Fischer", text: "Which build should we give the pilot group on Monday?"))
        // The message is posted, and its answer never reaches the device.
        chat.next(.postsUnheard)
        let rig = try Rig(chat: chat)
        await rig.load()
        await rig.harness.send(.start(.reply(task: pilot)))
        await rig.pump()
        await rig.harness.send(.start(.send(task: pilot, text: words)))
        await rig.pump()
        await rig.tenSeconds()
        #expect(chat.posts.count == 1 && chat.messages.last?.text == words)
        #expect(await rig.card()?.state == .doubt)
        // Lena deletes the question. The look reads the conversation after the message the reply went after.
        chat.delete(ask)
        let before = chat.reads.count
        await rig.harness.send(.start(.check(task: pilot)))
        await rig.pump()
        #expect(chat.reads.count == before + 1 && chat.reads.last == ["channel": "D0LENA", "limit": 100, "after": .string(ask)])
        // It is there: sent, once, and the task is done.
        #expect(chat.posts.count == 1)
        #expect(await rig.card()?.state == .sent)
        #expect(await rig.harness.state.linked.records[RecordFold.key(TodayKinds.task, pilot)]?["status"]?.text == "done")
    }

    /// The re-check's eighth finding. The server may answer that an earlier attempt under the post's key is
    /// still running, and the post then waits and asks again. That wait had no end by the clock: with the app
    /// suspended in it, the next attempt went out when the app ran again, however much later. An attempt under
    /// a key the server has released runs the function afresh, so that is a message posted on the way back.
    @Test func aPostDoesNotAskAgainPastItsOwnDeadline() async throws {
        let target = ReplyTarget(provider: slack, channel: "D0LENA", words: "To Lena, direct message")
        /// One post whose first attempt is answered "still running": the wait before it asks again ends this
        /// long after the instant the call could last be made. Answers how it ended and what was asked.
        func post(wakes after: TimeInterval) async throws -> (ended: TodayApp.Event?, asked: Int, said: Int) {
            let chat = FakeChat()
            chat.next(.running)
            let rig = try Rig(chat: chat)
            let clock = rig.clock
            let by = clock.now.addingTimeInterval(3)
            let effect = TodayApp.Effect.start(.post(task: pilot, receipt: "r-running", target: target, text: words, by: by))
            guard case let .once(body) = rig.app.perform(effect, in: rig.environment) else { return (nil, 0, 0) }
            let work = Task { await body() }
            // Asked once, and waiting to ask again.
            while clock.sleeping == 0 { try await Task.sleep(for: .milliseconds(1)) }
            #expect(chat.posts.count == 1)
            clock.advance(to: by.addingTimeInterval(after))
            let ended = await work.value
            return (ended, chat.posts.count, chat.messages.count)
        }
        func outcome(_ event: TodayApp.Event?) -> PostOutcome? {
            if case let .start(.posted(_, _, outcome, _))? = event { outcome } else { nil }
        }
        // Suspended in the wait, and running again an hour later: nothing is asked again. Nobody knows whether
        // the earlier attempt went, so it ends in doubt, for the thread to settle.
        var run = try await post(wakes: 3600)
        #expect(run.asked == 1 && run.said == 0, "no attempt goes out on the way back")
        #expect(outcome(run.ended) == .unknown("the first request is still running"))
        // Inside its time it asks again as before, and hears the answer.
        run = try await post(wakes: 0)
        #expect(run.asked == 2 && run.said == 1)
        guard case .sent? = outcome(run.ended) else { return #expect(Bool(false), "asked again in time") }
        // To the instant: the margin past the last moment the call could be made is ten seconds.
        #expect(Functions.runningMargin == 10)
        run = try await post(wakes: 10)
        #expect(run.asked == 2, "just inside")
        run = try await post(wakes: 10.001)
        #expect(run.asked == 1 && outcome(run.ended) == .unknown("the first request is still running"), "just past")
    }

    @Test func aPostThatTimesOutIsSettledByTheThread() async throws {
        let rig = try Rig()
        await rig.load()
        rig.read("")
        rig.stub.fail("POST", postPath, with: URLError(.timedOut))
        await rig.harness.send(.start(.reply(task: pilot)))
        await rig.pump()
        await rig.harness.send(.start(.send(task: pilot, text: words)))
        await rig.pump()
        await rig.tenSeconds()
        // One post, and no second one: the receipt is unknown and the row offers no Send.
        #expect(rig.posts().count == 1)
        var taken = rig.server.writes
        #expect(taken.map(\.method) == ["PUT", "PATCH"] && taken.map(\.posted) == [0, 1])
        #expect(taken[1].properties["state"] == "unknown")
        #expect(await rig.card()?.state == .doubt)
        await rig.harness.send(.start(.send(task: pilot, text: words)))
        await rig.pump()
        #expect(rig.posts().count == 1)
        // The thread holds his words after all: it went, once, and the task is done.
        rig.read(Rig.message(TodayFixtures.slackTS("11:30", 500), "You", words, mine: true))
        await rig.harness.send(.start(.check(task: pilot)))
        await rig.pump()
        #expect(rig.posts().count == 1)
        // Looked for after the message it went after, by the provider's own id, and as many messages as it gives at once.
        let settle = try JSONValue(data: try #require(rig.reads().last?.httpBody))
        #expect(settle == ["input": ["channel": "D0LENA", "limit": 100, "after": .string(TodayFixtures.slackTS("18:55", day: -1))]])
        taken = rig.server.writes
        #expect(taken.count == 4 && taken[2].kind == TodayKinds.receipt && taken[2].properties["state"] == "sent")
        #expect(taken[3].kind == TodayKinds.task && taken[3].properties == ["status": "done"])
        #expect(await rig.card()?.state == .sent)
    }
}
