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
    private func taskRecord(_ id: String = "t-pr") -> Record {
        Record(
            id: id, kind: TodayKinds.task,
            properties: ["name": "Approve security pull request #12", "status": "open"],
            version: 1)
    }

    private func readyPrepRecord(taskID: String = "t-pr", version: Int = 2) -> Record {
        Record(
            id: "prep-\(taskID)", kind: "~/prep/prep",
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

    @Test func discoveryProbesOptionalPrepAndGitHubSubmitReviewSafely() async throws {
        let absent = StubTransport()
        let clientAbsent = SubstrateClient(server: try #require(TodayFixtures.server), token: "test", transport: absent)
        let dAbsent = try await TodayReads.discover(clientAbsent, now: TodayFixtures.at("09:00"))
        #expect(dAbsent.prepBriefKind == "")
        #expect(dAbsent.githubSubmitReview == false)

        let present = StubTransport()
        present.on(
            "GET", "/api/v1/substrate.reamde.dev/core/kind/~%2Fprep%2Fprep",
            json: #"{"id":"~/prep/prep","kind":"substrate.reamde.dev/core/kind","properties":{},"version":1}"#)
        present.on(
            "GET", "/api/v1/substrate.reamde.dev/core/function/providers.substrate.reamde.dev%2Fgithub%2Fsubmitreview",
            json: #"{"id":"providers.substrate.reamde.dev/github/submitreview","kind":"substrate.reamde.dev/core/function","properties":{},"version":1}"#)
        let clientPresent = SubstrateClient(server: try #require(TodayFixtures.server), token: "test", transport: present)
        let dPresent = try await TodayReads.discover(clientPresent, now: TodayFixtures.at("09:00"))
        #expect(dPresent.prepBriefKind == "~/prep/prep")
        #expect(dPresent.githubSubmitReview == true)
        #expect(dPresent.holds("~/prep/prep"))
        #expect(dPresent.linked.contains("~/prep/prep"))
    }

    @Test func gracefulFallbackWhenAddonAbsentAndPullFirstWhenPresent() {
        var dayWithout = Day(now: TodayFixtures.at("10:00"), calendar: TodayFixtures.calendar)
        dayWithout.discovery = Discovery(present: [TodayKinds.task], prepBriefKind: "")
        dayWithout.take([taskRecord()])
        #expect(DayEngine(dayWithout).taskCard(dayWithout.tasks[0]).prep == nil)

        var dayWith = Day(now: TodayFixtures.at("10:00"), calendar: TodayFixtures.calendar)
        dayWith.discovery = Discovery(present: [TodayKinds.task], prepBriefKind: "~/prep/prep", githubSubmitReview: true)
        dayWith.discovery.functions = [TodayKinds.slackPostMessage]
        dayWith.take([taskRecord()])
        let cardNone = DayEngine(dayWith).taskCard(dayWith.tasks[0])
        #expect(cardNone.prep?.state == TaskCard.PrepCard.State.none)

        dayWith.take([readyPrepRecord()])
        let cardReady = DayEngine(dayWith).taskCard(dayWith.tasks[0])
        #expect(cardReady.prep?.state == .ready)
        #expect(cardReady.prep?.riskLevel == "low")
        #expect(cardReady.prep?.confidence == 92)
        #expect(cardReady.prep?.missingChecks == ["Integration suite skipped on CI"])
        #expect(cardReady.prep?.actions.count == 2)
        #expect(cardReady.prep?.actions.allSatisfy(\.supported) == true)
        #expect(cardReady.prep?.summary?.contains("·") != true)
    }

    @Test func requestPrepWritesRequestedRecord() async throws {
        let time = TestClock(now: TodayFixtures.at("11:30"))
        let harness = ControllerHarness(TodayFixtures.app, clock: time, environment: startEnvironment(time), performsEffects: false)
        let task = taskRecord()
        await startLoad(harness, "11:30") { state in
            state.discovery = Discovery(present: [TodayKinds.task], prepBriefKind: "~/prep/prep", githubSubmitReview: true)
            state.linked.records[RecordFold.key(task.kind, task.id)] = task
        }
        harness.clearTrace()

        await harness.send(.requestPrep(task: "t-pr"))
        let written = harness.effects.compactMap { effect -> LocalWrite? in
            if case let .records(.enqueue(w)) = effect { return w }
            return nil
        }.flatMap(\.entries)
        #expect(!written.isEmpty)
        #expect(written.allSatisfy { $0.kind == "~/prep/prep" && $0.recordID == "prep-t-pr" })
    }

    @Test func compoundCountdownCancellationLeftFrontAndRefusalHandling() async throws {
        let time = TestClock(now: TodayFixtures.at("11:30"))
        let harness = ControllerHarness(TodayFixtures.app, clock: time, environment: startEnvironment(time), performsEffects: false)
        let task = taskRecord()
        let prep = readyPrepRecord()
        await startLoad(harness, "11:30") { state in
            var disc = Discovery(present: [TodayKinds.task], prepBriefKind: "~/prep/prep", githubSubmitReview: true)
            disc.functions = [TodayKinds.slackPostMessage]
            state.discovery = disc
            state.linked.records[RecordFold.key(task.kind, task.id)] = task
            state.linked.records[RecordFold.key(prep.kind, prep.id)] = prep
        }
        harness.clearTrace()

        // Approve Both triggers a 10s countdown because Slack reply is included.
        await harness.send(
            .executeAllPrepActions(
                task: "t-pr", prepID: "prep-t-pr",
                edits: ["gh-review": "Approved with edited note.", "slack-reply": "Sent after check."],
                reviewEvent: "approve"))
        let running = try #require(await harness.state.prepRuns["t-pr"])
        guard case let .counting(until) = running.phase else {
            Issue.record("Expected countdown phase, got \(running.phase)")
            return
        }
        #expect(until == TodayFixtures.at("11:30").addingTimeInterval(10))
        #expect(harness.effects.contains(where: { if case .prepCount("t-pr", running.runID, until) = $0 { true } else { false } }))

        // Cancel aborts countdown before any Function.call runs.
        harness.clearTrace()
        await harness.send(.cancelPrepAction(task: "t-pr"))
        #expect(await harness.state.prepRuns["t-pr"] == nil)
        #expect(harness.effects.contains(where: { if case .stopPrepCount("t-pr") = $0 { true } else { false } }))

        // Start again and leave front -> automatically cancels countdown!
        harness.clearTrace()
        await harness.send(
            .executeAllPrepActions(
                task: "t-pr", prepID: "prep-t-pr", edits: [:], reviewEvent: "approve"))
        #expect(await harness.state.prepRuns["t-pr"] != nil)
        harness.clearTrace()
        await harness.send(.leftFront)
        #expect(await harness.state.prepRuns["t-pr"] == nil)
        #expect(harness.effects.contains(where: { if case .stopPrepCount("t-pr") = $0 { true } else { false } }))

        // Provider refusal keeps prep record un-approved and surfaces failure on card.
        await harness.send(
            .executePrepAction(
                task: "t-pr", prepID: "prep-t-pr", actionID: "gh-review", editedText: "Comment only.", reviewEvent: "comment"))
        let directRun = try #require(await harness.state.prepRuns["t-pr"])
        guard case .executing = directRun.phase else {
            Issue.record("Expected immediate execution for GitHub-only action")
            return
        }
        harness.clearTrace()
        await harness.deliver(.prepExecuted(task: "t-pr", runID: directRun.runID, error: "GitHub API refused", at: time.now))
        #expect(!harness.effects.contains(where: { if case .prepWrite = $0 { true } else { false } }))
        if case let .failed(msg)? = await harness.state.prepRuns["t-pr"]?.phase {
            #expect(msg == "GitHub API refused")
        } else {
            Issue.record("Expected failed run state")
        }

        // Successful execution emits prepWrite marking brief approved.
        await harness.send(
            .executePrepAction(
                task: "t-pr", prepID: "prep-t-pr", actionID: "gh-review", editedText: "Looks great.", reviewEvent: "approve"))
        let okRun = try #require(await harness.state.prepRuns["t-pr"])
        harness.clearTrace()
        await harness.deliver(.prepExecuted(task: "t-pr", runID: okRun.runID, error: nil, at: time.now))
        #expect(await harness.state.prepRuns["t-pr"] == nil)
        #expect(
            harness.effects.contains(where: { effect in
                if case let .prepWrite(w) = effect {
                    return w.entries.contains { $0.kind == "~/prep/prep" && $0.recordID == "prep-t-pr" }
                }
                return false
            }))

        // Dismissing emits .records(.enqueue(w)) updating the prep brief status.
        harness.clearTrace()
        await harness.send(.dismissPrep(task: "t-pr", prepID: "prep-t-pr"))
        #expect(await harness.state.prepRuns["t-pr"] == nil)
        #expect(
            harness.effects.contains(where: { effect in
                if case let .records(.enqueue(w)) = effect {
                    return w.entries.contains { $0.kind == "~/prep/prep" && $0.recordID == "prep-t-pr" }
                }
                return false
            }))
    }
}
