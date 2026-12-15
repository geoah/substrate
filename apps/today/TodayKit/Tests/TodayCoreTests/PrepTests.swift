import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateTesting
import Testing

@testable import TodayCore

#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

@Suite("Chief of Staff Prep Briefs & Actions")
struct PrepTests {
    private static let t3Start = "~/t3/start"
    private static let gcalCreate = "providers.substrate.reamde.dev/google/createevent"
    private static let customNotify = "~/custom/notify"

    private static var sampleDescriptors: [String: FunctionDescriptor] {
        [
            TodayKinds.githubSubmitReview: FunctionDescriptor(
                id: TodayKinds.githubSubmitReview,
                description: "Submit a pull request review.",
                effect: "external",
                approval: "required",
                arguments: [
                    FunctionArgument(name: "repository", type: "string", required: true),
                    FunctionArgument(name: "number", type: "int", required: true),
                    FunctionArgument(name: "event", type: "enum", required: true, enumValues: ["approve", "comment"]),
                    FunctionArgument(name: "body", type: "string", required: false),
                ]),
            TodayKinds.slackPostMessage: FunctionDescriptor(
                id: TodayKinds.slackPostMessage,
                description: "Post a message to Slack.",
                effect: "external",
                approval: "required",
                arguments: [
                    FunctionArgument(name: "channel", type: "string", required: true),
                    FunctionArgument(name: "text", type: "string", required: true),
                ]),
            t3Start: FunctionDescriptor(
                id: t3Start,
                description: "Start a T3 session.",
                effect: "external",
                approval: "required",
                arguments: [
                    FunctionArgument(name: "project", type: "enum", required: true, enumValues: ["substrate", "rxtx.dev"]),
                    FunctionArgument(name: "prompt", type: "string", required: true),
                ]),
            gcalCreate: FunctionDescriptor(
                id: gcalCreate,
                description: "Create a Google Calendar event.",
                effect: "irreversible",
                approval: "required",
                arguments: [
                    FunctionArgument(name: "summary", type: "string", required: true),
                    FunctionArgument(name: "start", type: "string", required: true),
                    FunctionArgument(name: "meet", type: "bool", required: false),
                    FunctionArgument(name: "notify", type: "enum", required: false, enumValues: ["all", "externalOnly", "none"]),
                ]),
            customNotify: FunctionDescriptor(
                id: customNotify,
                description: "Custom internal notification.",
                effect: "none",
                approval: "none",
                arguments: [
                    FunctionArgument(name: "topic", type: "string", required: true),
                    FunctionArgument(name: "retries", type: "int", required: false),
                    FunctionArgument(name: "silent", type: "bool", required: false),
                    FunctionArgument(name: "level", type: "enum", required: true, enumValues: ["info", "warn"]),
                ]),
        ]
    }

    private func taskRecord(_ id: String = "t-pr") -> Record {
        Record(
            id: id, kind: TodayKinds.task,
            properties: ["name": "Approve security pull request #12", "status": "open"],
            version: 1)
    }

    private func readyPrepRecord(taskID: String = "t-pr", version: Int = 2) -> Record {
        Record(
            id: "prep-\(taskID)", kind: "mneme.rxtx.dev/assistant/prep",
            properties: [
                "task": .object(["ref": .string("\(TodayKinds.task)/\(taskID)")]),
                "status": "ready",
                "mode": "ondemand",
                "summary": "Scoped cleanly to security module.",
                "riskLevel": "low",
                "confidence": 92,
                "missingChecks": .array([.string("Integration suite skipped on CI")]),
                "sources": .array([.object(["ref": .string("providers.substrate.reamde.dev/github/pullrequest/pr-12")])]),
                "proposedActions": .array([
                    .object([
                        "id": "gh-review",
                        "kind": "github_review",
                        "label": "Approve PR",
                        "callable": .string(TodayKinds.githubSubmitReview),
                        "summary": "Approve PR #12 in acme/monorepo",
                        "payload": .object([
                            "repository": "acme/monorepo",
                            "number": 12,
                            "event": "approve",
                            "body": "LGTM, verified scope.",
                        ]),
                    ]),
                    .object([
                        "id": "slack-reply",
                        "kind": "slack_reply",
                        "label": "Send Reply",
                        "callable": .string(TodayKinds.slackPostMessage),
                        "summary": "Reply to Chris Example in D0123",
                        "payload": .object([
                            "channel": "D0123",
                            "text": "Approved PR #12!",
                        ]),
                    ]),
                ]),
            ],
            version: version)
    }

    @Test func discoveryProbesOptionalPrepAndActionFunctionsSafely() async throws {
        let absent = StubTransport()
        let clientAbsent = SubstrateClient(server: try #require(TodayFixtures.server), token: "test", transport: absent)
        let dAbsent = try await TodayReads.discover(clientAbsent, now: TodayFixtures.at("09:00"))
        #expect(dAbsent.prepBriefKind == "")
        #expect(dAbsent.githubSubmitReview == false)
        #expect(dAbsent.actionFunctions == [:])

        let present = StubTransport()
        present.on(
            "GET", "/api/v1/substrate.reamde.dev/core/kind/mneme.rxtx.dev%2Fassistant%2Fprep",
            json: #"{"id":"mneme.rxtx.dev/assistant/prep","kind":"substrate.reamde.dev/core/kind","properties":{},"version":1}"#)
        present.on(
            "GET", "/api/v1/records",
            json: #"""
                {
                  "records": [
                    {
                      "id": "providers.substrate.reamde.dev/github/submitreview",
                      "kind": "substrate.reamde.dev/core/function",
                      "properties": {"effect": "external", "approval": "required", "arguments": [{"name": "repository", "type": "string", "required": true}]},
                      "version": 1
                    },
                    {
                      "id": "~/t3/start",
                      "kind": "substrate.reamde.dev/core/function",
                      "properties": {"effect": "external", "approval": "required", "arguments": [{"name": "project", "type": "enum", "required": true, "values": ["substrate", "rxtx.dev"]}, {"name": "prompt", "type": "string", "required": true}]},
                      "version": 3
                    }
                  ]
                }
                """#)
        let clientPresent = SubstrateClient(server: try #require(TodayFixtures.server), token: "test", transport: present)
        let dPresent = try await TodayReads.discover(clientPresent, now: TodayFixtures.at("09:00"))
        #expect(dPresent.prepBriefKind == "mneme.rxtx.dev/assistant/prep")
        #expect(dPresent.githubSubmitReview == true)
        #expect(dPresent.actionFunctions?["~/t3/start"]?.requiresCountdown == true)
        #expect(dPresent.holds("mneme.rxtx.dev/assistant/prep"))
        #expect(dPresent.linked.contains("mneme.rxtx.dev/assistant/prep"))
    }

    @Test func schemaDrivenCardsRenderEveryCallableWithoutHardcoding() throws {
        var dayWithout = Day(now: TodayFixtures.at("10:00"), calendar: TodayFixtures.calendar)
        dayWithout.discovery = Discovery(present: [TodayKinds.task], prepBriefKind: "")
        dayWithout.take([taskRecord()])
        #expect(DayEngine(dayWithout).taskCard(dayWithout.tasks[0]).prep == nil)

        var dayWith = Day(now: TodayFixtures.at("10:00"), calendar: TodayFixtures.calendar)
        dayWith.discovery = Discovery(
            present: [TodayKinds.task], prepBriefKind: "mneme.rxtx.dev/assistant/prep", githubSubmitReview: true, actionFunctions: Self.sampleDescriptors)
        dayWith.take([taskRecord()])
        let cardNone = DayEngine(dayWith).taskCard(dayWith.tasks[0])
        #expect(cardNone.prep?.state == TaskCard.PrepCard.State.none)

        let multiPrep = Record(
            id: "prep-t-pr", kind: "mneme.rxtx.dev/assistant/prep",
            properties: [
                "task": .object(["ref": .string("\(TodayKinds.task)/t-pr")]),
                "status": "ready",
                "mode": "ondemand",
                "summary": "Prepared four action variants.",
                "riskLevel": "medium",
                "confidence": 88,
                "proposedActions": .array([
                    .object([
                        "id": "a-t3", "kind": "coding_session", "label": "Start Coding Session",
                        "callable": .string(Self.t3Start),
                        "payload": .object(["project": "substrate", "prompt": "Implement schema-driven forms\nwith full tests."]),
                    ]),
                    .object([
                        "id": "a-gcal", "kind": "calendar_event", "label": "Schedule Sync",
                        "callable": .string(Self.gcalCreate),
                        "payload": .object(["summary": "Architecture Sync", "start": "2026-12-08T10:00:00Z", "meet": true, "notify": "all"]),
                    ]),
                    .object([
                        "id": "a-custom", "kind": "custom", "label": "Send Alert",
                        "callable": .string(Self.customNotify),
                        "payload": .object(["topic": "deploy", "retries": 2, "silent": false, "level": "info"]),
                    ]),
                    .object([
                        "id": "a-missing", "kind": "missing", "label": "Missing Tool",
                        "callable": "~/missing/fn",
                        "payload": .object([:]),
                    ]),
                ]),
            ],
            version: 2)
        dayWith.take([multiPrep])
        let cardReady = DayEngine(dayWith).taskCard(dayWith.tasks[0])
        let prep = try #require(cardReady.prep)
        #expect(prep.state == .ready)
        #expect(prep.actions.count == 4)

        let t3Card = prep.actions[0]
        #expect(t3Card.supported && t3Card.requiresCountdown)
        #expect(t3Card.targetLabel == "substrate")
        #expect(t3Card.fields.map(\.kind) == [.choice(["substrate", "rxtx.dev"]), .text(multiline: true)])

        let gcalCard = prep.actions[1]
        #expect(gcalCard.supported && gcalCard.requiresCountdown)
        #expect(gcalCard.fields.first { $0.id == "meet" }?.kind == .toggle)
        #expect(gcalCard.fields.first { $0.id == "notify" }?.kind == .choice(["all", "externalOnly", "none"]))

        let customCard = prep.actions[2]
        #expect(customCard.supported && !customCard.requiresCountdown)
        #expect(customCard.fields.first { $0.id == "retries" }?.kind == .integer)
        #expect(customCard.fields.first { $0.id == "silent" }?.kind == .toggle)
        #expect(customCard.fields.first { $0.id == "level" }?.kind == .choice(["info", "warn"]))

        let missingCard = prep.actions[3]
        #expect(!missingCard.supported && missingCard.unsupportedReason?.contains("not installed") == true)
    }

    @Test func requestPrepWritesRequestedRecord() async throws {
        let time = TestClock(now: TodayFixtures.at("11:30"))
        let harness = ControllerHarness(TodayFixtures.app, clock: time, environment: startEnvironment(time), performsEffects: false)
        let task = taskRecord()
        await startLoad(harness, "11:30") { state in
            state.discovery = Discovery(
                present: [TodayKinds.task], prepBriefKind: "mneme.rxtx.dev/assistant/prep", githubSubmitReview: true, actionFunctions: Self.sampleDescriptors)
            state.linked.records[RecordFold.key(task.kind, task.id)] = task
        }
        harness.clearTrace()

        await harness.send(.requestPrep(task: "t-pr"))
        let written = harness.effects.compactMap { effect -> LocalWrite? in
            if case let .records(.enqueue(w)) = effect { return w }
            return nil
        }.flatMap(\.entries)
        #expect(!written.isEmpty)
        #expect(written.allSatisfy { $0.kind == "mneme.rxtx.dev/assistant/prep" && $0.recordID == "prep-t-pr" })
    }

    @Test func schemaValidationCountdownEditsDiffAndCustomExecution() async throws {
        let time = TestClock(now: TodayFixtures.at("11:30"))
        let harness = ControllerHarness(TodayFixtures.app, clock: time, environment: startEnvironment(time), performsEffects: false)
        let task = taskRecord()
        let customPrep = Record(
            id: "prep-t-pr", kind: "mneme.rxtx.dev/assistant/prep",
            properties: [
                "task": .object(["ref": .string("\(TodayKinds.task)/t-pr")]),
                "status": "ready",
                "mode": "ondemand",
                "summary": "Ready.",
                "proposedActions": .array([
                    .object([
                        "id": "gh-review", "kind": "github_review", "label": "Approve PR",
                        "callable": .string(TodayKinds.githubSubmitReview),
                        "payload": .object(["repository": "acme/monorepo", "number": 12, "event": "approve", "body": "LGTM"]),
                    ]),
                    .object([
                        "id": "t3-go", "kind": "coding_session", "label": "Start Session",
                        "callable": .string(Self.t3Start),
                        "payload": .object(["project": "substrate", "prompt": "Fix the bug"]),
                    ]),
                    .object([
                        "id": "notify", "kind": "custom", "label": "Notify",
                        "callable": .string(Self.customNotify),
                        "payload": .object(["topic": "ci", "level": "info"]),
                    ]),
                ]),
            ],
            version: 2)
        await startLoad(harness, "11:30") { state in
            state.discovery = Discovery(
                present: [TodayKinds.task], prepBriefKind: "mneme.rxtx.dev/assistant/prep", githubSubmitReview: true, actionFunctions: Self.sampleDescriptors)
            state.linked.records[RecordFold.key(task.kind, task.id)] = task
            state.linked.records[RecordFold.key(customPrep.kind, customPrep.id)] = customPrep
        }
        harness.clearTrace()

        // Missing required argument fails cleanly before starting countdown.
        await harness.send(.executePrepAction(task: "t-pr", prepID: "prep-t-pr", actionID: "t3-go", payload: ["project": "substrate", "prompt": "   "]))
        if case let .failed(msg)? = await harness.state.prepRuns["t-pr"]?.phase {
            #expect(msg == "prompt is required.")
        } else {
            Issue.record("Expected validation error for empty required prompt")
        }

        // Invalid enum choice fails cleanly.
        await harness.send(.executePrepAction(task: "t-pr", prepID: "prep-t-pr", actionID: "t3-go", payload: ["project": "unknown", "prompt": "Go"]))
        if case let .failed(msg)? = await harness.state.prepRuns["t-pr"]?.phase {
            #expect(msg.contains("Invalid choice"))
        } else {
            Issue.record("Expected validation error for invalid enum choice")
        }

        // Execute All with edits triggers countdown and computes minimal structured ownerEdits diff.
        harness.clearTrace()
        await harness.send(
            .executeAllPrepActions(
                task: "t-pr", prepID: "prep-t-pr",
                payloads: [
                    "gh-review": ["event": "comment", "body": "Edited note"],
                    "t3-go": ["project": "rxtx.dev", "prompt": "Fix the bug"],
                ]))
        let running = try #require(await harness.state.prepRuns["t-pr"])
        guard case let .counting(until) = running.phase else {
            Issue.record("Expected countdown phase, got \(running.phase)")
            return
        }
        #expect(until == TodayFixtures.at("11:30").addingTimeInterval(10))
        #expect(running.edits["gh-review"] == ["event": "comment", "body": "Edited note"])
        #expect(running.edits["t3-go"] == ["project": "rxtx.dev"])
        #expect(running.edits["notify"] == nil)

        // Cancel and LeaveFront abort countdown cleanly.
        harness.clearTrace()
        await harness.send(.cancelPrepAction(task: "t-pr"))
        #expect(await harness.state.prepRuns["t-pr"] == nil)
        #expect(harness.effects.contains(where: { if case .stopPrepCount("t-pr") = $0 { true } else { false } }))

        await harness.send(.executePrepAction(task: "t-pr", prepID: "prep-t-pr", actionID: "gh-review", payload: [:]))
        #expect(await harness.state.prepRuns["t-pr"] != nil)
        harness.clearTrace()
        await harness.send(.leftFront)
        #expect(await harness.state.prepRuns["t-pr"] == nil)

        // Non-external custom callable runs immediately without countdown and writes ownerEdits diff on success.
        await harness.send(
            .executePrepAction(
                task: "t-pr", prepID: "prep-t-pr", actionID: "notify",
                payload: ["topic": "ci", "level": "warn", "retries": 3]))
        let immediateRun = try #require(await harness.state.prepRuns["t-pr"])
        guard case .executing = immediateRun.phase else {
            Issue.record("Expected immediate execution for effect=none approval=none callable")
            return
        }
        harness.clearTrace()
        await harness.deliver(.prepExecuted(task: "t-pr", runID: immediateRun.runID, error: "Transient error", at: time.now))
        #expect(!harness.effects.contains(where: { if case .prepWrite = $0 { true } else { false } }))
        if case let .failed(msg)? = await harness.state.prepRuns["t-pr"]?.phase {
            #expect(msg == "Transient error")
        } else {
            Issue.record("Expected failed run state")
        }

        await harness.send(
            .executePrepAction(
                task: "t-pr", prepID: "prep-t-pr", actionID: "notify",
                payload: ["topic": "ci", "level": "warn"]))
        let okRun = try #require(await harness.state.prepRuns["t-pr"])
        harness.clearTrace()
        await harness.deliver(.prepExecuted(task: "t-pr", runID: okRun.runID, error: nil, at: time.now))
        #expect(await harness.state.prepRuns["t-pr"] == nil)
        let prepWrites: [LocalWrite] = harness.effects.compactMap { effect in
            if case let .prepWrite(w) = effect { return w }
            return nil
        }
        let approveEntries = prepWrites.flatMap(\.entries).filter {
            $0.kind == "mneme.rxtx.dev/assistant/prep" && $0.recordID == "prep-t-pr"
        }
        let editedLevel = approveEntries.first?.properties?["ownerEdits"]?["notify"]?["level"]
        #expect(editedLevel == .string("warn"))

        // Dismiss still works cleanly.
        harness.clearTrace()
        await harness.send(.dismissPrep(task: "t-pr", prepID: "prep-t-pr"))
        #expect(await harness.state.prepRuns["t-pr"] == nil)
        #expect(
            harness.effects.contains(where: { effect in
                if case let .records(.enqueue(w)) = effect {
                    return w.entries.contains { $0.kind == "mneme.rxtx.dev/assistant/prep" && $0.recordID == "prep-t-pr" }
                }
                return false
            }))
    }
}
