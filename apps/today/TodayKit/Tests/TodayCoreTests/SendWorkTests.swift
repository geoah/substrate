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
    private var versions: [String: Int] = [:]
    let posted: @Sendable () -> Int

    init(posted: @escaping @Sendable () -> Int) { self.posted = posted }

    var writes: [Write] { lock.withLock { kept } }

    func write(_ method: String, _ kind: String, _ id: String, properties: JSONObject, ifVersion: Int?) async throws -> Int {
        let count = posted()
        return lock.withLock {
            kept.append(Write(kind: kind, id: id, method: method, properties: properties, posted: count))
            versions["\(kind)/\(id)", default: 0] += 1
            return versions["\(kind)/\(id)"] ?? 1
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

    init(_ at: String = "11:30") throws {
        outbox = Outbox(folder: try RepositoryFolder(root: temporaryFolder("today-send")))
        app = TodayApp(cache: nil, outbox: outbox, words: TodayApp.words(device: "this iPhone"), build: TodayFixtures.app.build)
        clock = TestClock(now: TodayFixtures.at(at))
        let client = SubstrateClient(server: TodayFixtures.server!, token: "t", transport: stub)
        var environment = AppEnvironment.testing(clock: clock, transport: stub, client: .fixed(client))
        environment.timeZone = TodayFixtures.zone
        self.environment = environment
        harness = ControllerHarness(app, clock: clock, environment: environment, performsEffects: false)
        let stub = stub
        server = Taken { stub.sent("POST", postPath).count }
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
                switch app.perform(effect, in: environment) {
                case let .once(body):
                    if let event = await body() { await harness.deliver(event) }
                case let .sequence(make):
                    for await event in make() { await harness.deliver(event) }
                case .none, .cancel:
                    break
                }
                if case .records(.enqueue) = effect { await flush() }
            default:
                break
            }
        }
    }

    /// The clock passes the ten seconds, and what follows runs to its end.
    func tenSeconds() async {
        clock.advance(by: 10)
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

        // Opened: the thread is read from the provider, from the ask on.
        await rig.harness.send(.start(.reply(task: pilot)))
        await rig.pump()
        #expect(rig.reads().count == 1 && rig.posts().isEmpty)
        let opened = try JSONValue(data: try #require(rig.reads().first?.httpBody))
        #expect(opened == ["input": ["channel": "D0LENA", "limit": 50, "after": .string(TodayFixtures.slackTS("18:55", day: -1))]])
        #expect(await rig.card()?.since?.lines.map(\.text) == ["The pilot group asked again. Do you know yet?"])

        // Send: ten seconds in which nothing is read, kept or posted.
        await rig.harness.send(.start(.send(task: pilot, text: words)))
        await rig.pump()
        #expect(rig.reads().count == 1 && rig.posts().isEmpty)
        #expect(await rig.outbox.entries.isEmpty)
        #expect(rig.server.writes.isEmpty)
        #expect(await rig.card()?.state == .counting)

        // Zero: read once more from the newest message shown, the receipt kept, then one post under its id.
        rig.read("")
        await rig.tenSeconds()
        #expect(rig.reads().count == 2 && rig.posts().count == 1)
        let atSend = try JSONValue(data: try #require(rig.reads().last?.httpBody))
        #expect(atSend["input"]?["after"] == .string(TodayFixtures.slackTS("09:02")))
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
        #expect(order == ["read", "read", "kept", "post", "kept", "kept"], "the thread, the receipt, the post, and only then the settling")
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
        #expect(rig.server.writes.isEmpty, "no receipt is kept for a send that was withdrawn")
        let card = try #require(await rig.card())
        #expect(card.state == .writing && card.notice == "Lena Fischer wrote since. Not sent." && card.field?.text == words)
        #expect(card.since?.lines.last?.text == "Never mind, Tomas told me.")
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
        let settle = try JSONValue(data: try #require(rig.reads().last?.httpBody))
        #expect(settle["input"]?["after"] == .string(TodayFixtures.stamp(TodayFixtures.at("11:30").addingTimeInterval(-Receipt.skew))))
        taken = rig.server.writes
        #expect(taken.count == 4 && taken[2].kind == TodayKinds.receipt && taken[2].properties["state"] == "sent")
        #expect(taken[3].kind == TodayKinds.task && taken[3].properties == ["status": "done"])
        #expect(await rig.card()?.state == .sent)
    }
}
