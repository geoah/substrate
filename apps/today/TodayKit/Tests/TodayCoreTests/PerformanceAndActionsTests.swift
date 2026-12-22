import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateScreens
import SubstrateTesting
import Testing

@testable import TodayCore

@Suite("Performance and action fold regressions", .timeLimit(.minutes(5)))
struct PerformanceAndActionsTests {
    @Test func presentingFiveHundredTasksAndHundredSessionsCompletesSubSecond() {
        let now = TodayFixtures.at("10:15")
        let calendar = TodayFixtures.calendar

        var state = TodayApp.State()
        state.discovery = TodayFixtures.discovery
        state.linked.loaded = true
        state.linked.link = LinkSnapshot(phase: .signedIn, server: TodayFixtures.server, online: true)

        // 135 lists with hierarchical parents, flags, and summaries.
        for idx in 0 ..< 135 {
            let id = "list-\(idx)"
            var props: [String: JSONValue] = [
                "name": .string("Project \(idx)"),
                "status": "active",
                "summary": .string("Tracks project-\(idx) deliverables and backend rollout work."),
            ]
            if idx < 15 {
                props["priority"] = .string(idx % 3 == 0 ? "high" : (idx % 3 == 1 ? "medium" : "low"))
            }
            if idx >= 10, idx % 5 == 0 {
                props["parent"] = .string("\(TodayKinds.list)/list-\(idx % 10)")
            }
            let record = Record(id: id, kind: TodayKinds.list, properties: props, version: 1)
            state.linked.records[RecordFold.key(TodayKinds.list, id)] = record
        }

        // 500 open and proposed tasks with detailed PR links & prose.
        for idx in 0 ..< 500 {
            let id = "task-\(idx)"
            let listIdx = idx % 135
            let status = idx % 5 == 0 ? "proposed" : "open"
            let prNum = 1500 + (idx % 100)
            let details =
                "Follow up on implementation details, check review status on https://github.com/geoah/substrate/pull/\(prNum), and verify deployment notes for Project \(listIdx)."
            let props: [String: JSONValue] = [
                "name": .string("Task \(idx)"),
                "status": .string(status),
                "list": .object(["ref": .string("\(TodayKinds.list)/list-\(listIdx)")]),
                "details": .string(details),
                "createdAt": "2026-11-18T09:00:00Z",
                "updatedAt": "2026-11-19T09:30:00Z",
            ]
            let record = Record(id: id, kind: TodayKinds.task, properties: props, version: 1)
            state.linked.records[RecordFold.key(TodayKinds.task, id)] = record
        }

        // 100 active coding sessions matching PR links and project names.
        for idx in 0 ..< 100 {
            let id = "session-\(idx)"
            let prNum = 1500 + idx
            let props: [String: JSONValue] = [
                "name": .string("Fix issue \(idx)"),
                "state": .string(idx % 4 == 0 ? "waiting" : "running"),
                "tool": "T3 Code",
                "host": "macbook",
                "project": .string("geoah/project-\(idx % 135)"),
                "links": .array([.string("https://github.com/geoah/substrate/pull/\(prNum)")]),
                "lastActiveAt": "2026-11-19T10:00:00Z",
                "updatedAt": "2026-11-19T10:00:00Z",
            ]
            let record = Record(id: id, kind: TodayKinds.session, properties: props, version: 1)
            state.linked.records[RecordFold.key(TodayKinds.session, id)] = record
        }

        // 50 open patch suggestions + 500 memory relations.
        for idx in 0 ..< 50 {
            let req = Record(
                id: "req-\(idx)",
                kind: TodayKinds.patchRequest,
                properties: [
                    "target": .object(["ref": .string("\(TodayKinds.task)/task-\(idx)")]),
                    "patch": .object(["priority": "high"]),
                    "reason": "Important follow-up.",
                    "status": "pending",
                ],
                version: 1)
            state.requests.append(req)
        }
        for idx in 0 ..< 500 {
            let rel = Record(
                id: "rel-\(idx)",
                kind: TodayKinds.memoryRelation,
                properties: [
                    "subject": .object(["ref": .string("\(TodayKinds.task)/task-\(idx)")]),
                    "predicate": "belongsto",
                    "object": .object(["ref": .string("\(TodayKinds.list)/list-\(idx % 135)")]),
                    "confidence": 85,
                    "status": "active",
                    "source": "reflection",
                ],
                version: 1)
            state.linked.records[RecordFold.key(TodayKinds.memoryRelation, rel.id)] = rel
        }

        let clock = ContinuousClock()
        var presentation: TodayPresentation?
        let elapsed = clock.measure {
            presentation = TodayPresenter.present(
                state,
                linked: TodayFixtures.app.linked,
                build: TodayFixtures.app.build,
                now: now,
                calendar: calendar)
        }
        print("BENCHMARK_PRESENT_500_TASKS_100_SESSIONS=\(elapsed)")
        #expect(elapsed < .seconds(1), "TodayPresenter.present took \(elapsed), expected < 1s")
        #expect(presentation?.island.openTaskIDs.count == 500)
        #expect(presentation?.island.proposedTaskIDs.count == 100)
    }

    @Test func checkboxDoneAndThumbsUpDownFoldImmediatelyAndEmitWrites() async {
        var env = AppEnvironment.testing(clock: TestClock(now: TodayFixtures.at("10:00")))
        env.timeZone = TodayFixtures.zone
        let harness = ControllerHarness(TodayFixtures.app, environment: env, performsEffects: false)

        let state = TodayFixtures.state(at: "10:00") { s in
            s.linked.records[RecordFold.key(TodayKinds.task, "t-rent")] = Record(
                id: "t-rent",
                kind: TodayKinds.task,
                properties: [
                    "name": "Set up a standing order for rent",
                    "status": "open",
                    "priority": "urgent",
                    "list": .object(["ref": .string("\(TodayKinds.list)/security")]),
                ],
                version: 1)
            s.linked.records[RecordFold.key(TodayKinds.task, "t-suggest-down")] = Record(
                id: "t-suggest-down",
                kind: TodayKinds.task,
                properties: [
                    "name": "Renew rent standing order",
                    "status": "proposed",
                    "list": .object(["ref": .string("\(TodayKinds.list)/security")]),
                ],
                version: 2)
            s.linked.records[RecordFold.key(TodayKinds.task, "t-suggest-up")] = Record(
                id: "t-suggest-up",
                kind: TodayKinds.task,
                properties: [
                    "name": "Send signed NDA",
                    "status": "proposed",
                    "list": .object(["ref": .string("\(TodayKinds.list)/security")]),
                ],
                version: 1)
        }
        await harness.deliver(.discovered(TodayFixtures.discovery))
        await harness.deliver(.records(.loaded(Array(state.linked.records.values), cursor: nil, queue: [])))
        await harness.deliver(
            .localRead(
                notes: state.notes, windows: state.windows, sources: state.sources, moss: nil,
                at: TodayFixtures.at("10:00"), today: CivilDay(year: 2026, month: 11, day: 19),
                zone: TodayFixtures.zone.identifier))
        await harness.deliver(.windowsRead(state.windows, requests: state.requests, stale: []))
        harness.clearTrace()

        var presentation = await harness.presentation
        #expect(presentation.island.openTaskIDs.contains("t-rent"))
        #expect(presentation.island.openTaskIDs.contains("t-suggest-down"))
        #expect(presentation.island.proposedTaskIDs.contains("t-suggest-down"))
        #expect(presentation.island.proposedTaskIDs.contains("t-suggest-up"))

        // 1. Tick checkbox (.done) removes open task from openTaskIDs and emits status=done write.
        await harness.send(.done("t-rent"))
        presentation = await harness.presentation
        #expect(!presentation.island.openTaskIDs.contains("t-rent"))
        let doneWrites = harness.effects.compactMap { effect -> LocalWrite? in
            if case let .records(.enqueue(write)) = effect { return write }
            return nil
        }.flatMap(\.entries)
        #expect(doneWrites.contains { $0.recordID == "t-rent" && $0.properties?["status"]?.text == "done" })

        harness.clearTrace()

        // 2. Thumbs down on suggested task (.row(.wontDo)) removes from open & proposed and emits status=abandoned.
        await harness.send(.row(task: "t-suggest-down", .wontDo))
        presentation = await harness.presentation
        #expect(!presentation.island.openTaskIDs.contains("t-suggest-down"))
        #expect(!presentation.island.proposedTaskIDs.contains("t-suggest-down"))
        let downWrites = harness.effects.compactMap { effect -> LocalWrite? in
            if case let .records(.enqueue(write)) = effect { return write }
            return nil
        }.flatMap(\.entries)
        #expect(downWrites.contains { $0.recordID == "t-suggest-down" && $0.properties?["status"]?.text == "abandoned" })

        harness.clearTrace()

        // 3. A priority chosen on a suggested task removes it from proposedTaskIDs while keeping it in openTaskIDs.
        await harness.send(.setFlag(task: "t-suggest-up", .high))
        presentation = await harness.presentation
        #expect(!presentation.island.proposedTaskIDs.contains("t-suggest-up"))
        #expect(presentation.island.openTaskIDs.contains("t-suggest-up"))
        let upWrites = harness.effects.compactMap { effect -> LocalWrite? in
            if case let .records(.enqueue(write)) = effect { return write }
            return nil
        }.flatMap(\.entries)
        #expect(
            upWrites.contains {
                $0.recordID == "t-suggest-up" && $0.properties?["status"]?.text == "open" && $0.properties?["priority"]?.text == "high"
            })
    }
}
