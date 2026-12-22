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

@Suite("Chief of Staff Nested UI, Scheduled Actions & T3")
struct ChiefOfStaffUITests {
    private static let projectBriefKind = "mneme.rxtx.dev/assistant/projectbrief"

    private func projectBriefRecord(
        id: String = "l-substrate",
        project: String? = "substrate.reamde.dev/tasks/list/l-substrate",
        status: String = "ready",
        stateBand: String? = "needs_you",
        stateWord: String? = "2 PRs waiting",
        summary: String? = "Runtime is green; [PR #42](https://github.com/acme/repo/pull/42) needs your review.",
        nextMove: String? = "Review PR #42 and merge before deploy window.",
        version: Int = 2
    ) -> Record {
        var props: [String: JSONValue] = [
            "status": .string(status),
            "updatedAt": .string("2026-11-19T11:20:00Z"),
            "citations": .array([
                .object([
                    "index": 1,
                    "title": "PR #42: Fix cache",
                    "kind": "github/pullrequest",
                    "path": "providers.substrate.reamde.dev/github/pullrequest/pr-42",
                    "url": "https://github.com/acme/repo/pull/42",
                ])
            ]),
            "openPRs": .array([
                .object([
                    "number": 42,
                    "repo": "acme/repo",
                    "title": "Fix cache race",
                    "url": "https://github.com/acme/repo/pull/42",
                    "state": "open",
                    "checks": "passing",
                    "reviewState": "review_required",
                    "author": "alex",
                    "path": "providers.substrate.reamde.dev/github/pullrequest/pr-42",
                ])
            ]),
            "activeThreads": .array([
                .object([
                    "id": "th-1",
                    "title": "Cache rollout",
                    "channel": "#infra",
                    "author": "Dana",
                    "summary": "Waiting on sign-off for rollout.",
                    "waitingOnMe": true,
                    "url": "https://slack.example/archives/C1/p123",
                ])
            ]),
            "sessions": .array([
                .object([
                    "id": "s-t3-1",
                    "title": "Cache race fix",
                    "tool": "t3",
                    "host": "dev-geoah",
                    "state": "waiting",
                    "threadID": "thread-cache-42",
                    "lastLine": "Waiting for your review on test output.",
                ])
            ]),
            "upcomingMeetings": .array([
                .object([
                    "id": "m-arch",
                    "title": "Architecture review",
                    "start": "2026-11-19T15:00:00Z",
                    "end": "2026-11-19T15:30:00Z",
                    "attendees": .array([.string("Dana")]),
                ])
            ]),
            "keyDocs": .array([
                .object([
                    "id": "doc-1",
                    "title": "Proposal 113: Chief of Staff",
                    "kind": "doc",
                    "subtitle": "Architecture spec",
                    "url": "https://docs.example/p113",
                ])
            ]),
            "clashes": .array([
                .object([
                    "title": "Architecture review",
                    "withTitle": "Hiring sync",
                    "start": "2026-11-19T15:00:00Z",
                    "end": "2026-11-19T15:30:00Z",
                ])
            ]),
            "sources": .array([
                .string("providers.substrate.reamde.dev/github/pullrequest/pr-42")
            ]),
        ]
        if let project { props["project"] = .string(project) }
        if let stateBand { props["stateBand"] = .string(stateBand) }
        if let stateWord { props["stateWord"] = .string(stateWord) }
        if let summary { props["summary"] = .string(summary) }
        if let nextMove { props["nextMove"] = .string(nextMove) }
        return Record(id: id, kind: Self.projectBriefKind, properties: props, version: version)
    }

    @Test func discoveryGracefullyHandlesMissingAndPresentProjectBriefScheduledActionsAndT3() async throws {
        // Absent repo: 404/403 returns clean defaults with zero failures.
        let absent = StubTransport()
        absent.on("GET", "/api/v1/records", status: 403, json: #"{"error":{"code":"forbidden","message":"denied"}}"#)
        let clientAbsent = SubstrateClient(server: try #require(TodayFixtures.server), token: "test", transport: absent)
        let dAbsent = try await TodayReads.discover(clientAbsent, now: TodayFixtures.at("09:00"))
        #expect(dAbsent.projectBriefKind == "")
        #expect(dAbsent.scheduledActions == false)
        #expect(dAbsent.t3Start == false)
        #expect(dAbsent.t3Send == false)

        // Present repo with legacy/newer optional capabilities.
        let present = StubTransport()
        present.on(
            "GET", "/api/v1/substrate.reamde.dev/core/kind/mnemosyne.reamde.dev%2Fprep%2Fprojectbrief",
            json: #"{"id":"mnemosyne.reamde.dev/prep/projectbrief","kind":"substrate.reamde.dev/core/kind","properties":{},"version":1}"#)
        present.on(
            "GET", "/api/v1/substrate.reamde.dev/core/kind/substrate.reamde.dev%2Fcore%2Fscheduledaction",
            json: #"{"id":"substrate.reamde.dev/core/scheduledaction","kind":"substrate.reamde.dev/core/kind","properties":{},"version":1}"#)
        present.on(
            "GET", "/api/v1/records",
            json: #"""
                {
                  "records": [
                    {
                      "id": "~/t3/start",
                      "kind": "substrate.reamde.dev/core/function",
                      "properties": {
                        "description": "Start coding session",
                        "effect": "external",
                        "approval": "required",
                        "arguments": [
                          {"name": "project", "type": "string", "required": true},
                          {"name": "prompt", "type": "string", "required": true},
                          {"name": "task", "type": "string"},
                          {"name": "list", "type": "string"}
                        ]
                      },
                      "version": 1
                    },
                    {
                      "id": "~/t3/send",
                      "kind": "substrate.reamde.dev/core/function",
                      "properties": {
                        "description": "Follow up in T3",
                        "effect": "external",
                        "approval": "none",
                        "arguments": [
                          {"name": "thread_id", "type": "string", "required": true},
                          {"name": "prompt", "type": "string", "required": true},
                          {"name": "task", "type": "string"}
                        ]
                      },
                      "version": 1
                    }
                  ]
                }
                """#)
        let clientPresent = SubstrateClient(server: try #require(TodayFixtures.server), token: "test", transport: present)
        let dPresent = try await TodayReads.discover(clientPresent, now: TodayFixtures.at("09:00"))
        #expect(dPresent.projectBriefKind == "mnemosyne.reamde.dev/prep/projectbrief")
        #expect(dPresent.scheduledActions == true)
        #expect(dPresent.t3Start == true)
        #expect(dPresent.t3Send == true)
        #expect(dPresent.linked.contains("mnemosyne.reamde.dev/prep/projectbrief"))
        #expect(dPresent.linked.contains(TodayKinds.scheduledAction))
        #expect(dPresent.holds("mnemosyne.reamde.dev/prep/projectbrief"))
        #expect(dPresent.holds(TodayKinds.scheduledAction))
    }

    @Test func legacyJSONAndPartialProjectBriefScheduledActionDecodeDefensively() throws {
        // Legacy Discovery JSON lacking new keys must decode cleanly and report stale for refresh.
        let legacyDiscovery = try JSONDecoder().decode(
            TodayCore.Discovery.self,
            from: Data(#"{"present":[],"series":[],"calendars":[],"taskMoves":true,"listPriority":true}"#.utf8))
        #expect(legacyDiscovery.projectBriefKind == nil)
        #expect(legacyDiscovery.scheduledActions == nil)
        #expect(legacyDiscovery.t3Start == nil)
        #expect(legacyDiscovery.t3Send == nil)
        #expect(legacyDiscovery.stale(at: Date()))

        // Partial snake_case ProjectBrief record decodes cleanly with zero crashes.
        let snakeRecord = Record(
            id: "emergent",
            kind: "substrate.reamde.dev/today/projectbrief",
            properties: [
                "status": "unknown_future_state",
                "state_band": "blocked",
                "state_word": "CI broken",
                "next_move": "Rerun workflow",
                "open_prs": .array([.object(["title": "Hotfix", "number": 7])]),
                "active_threads": .array([.object(["subject": "Prod alert", "waiting_on_me": true])]),
                "upcoming_meetings": .array([.object(["summary": "Incident triage"])]),
                "key_docs": .array([.object(["name": "Runbook", "url": "https://runbook.example"])]),
            ],
            version: 1)
        let brief = try #require(ProjectBrief(snakeRecord))
        #expect(brief.isEmergent && brief.status == .ready && brief.stateBand == "blocked")
        #expect(ProjectBrief.normalizedBand("ontrack") == .onTrack && ProjectBrief.normalizedBand("on_track") == .onTrack)
        #expect(ProjectBrief.normalizedBand("needsyou") == .needsYou && ProjectBrief.normalizedBand("needs_you") == .needsYou)
        #expect(ProjectBrief.bandDisplayLabel("ontrack") == "On track" && ProjectBrief.bandDisplayLabel("needsyou") == "Needs you")
        #expect(ProjectBrief.bandDisplayLabel("custom_band") == "Custom band" && ProjectBrief.bandDisplayLabel(nil) == nil)
        #expect(brief.openPRs.count == 1 && brief.openPRs[0].number == 7)
        #expect(brief.activeThreads.first?.waitingOnMe == true)
        #expect(brief.upcomingMeetings.first?.title == "Incident triage")
        #expect(brief.keyDocs.first?.title == "Runbook")

        // ScheduledActionItem handles "cancelled" spelling and synthesized patch summary.
        let actionRecord = Record(
            id: "sa-1",
            kind: TodayKinds.scheduledAction,
            properties: [
                "label": "Bump priority Monday",
                "state": "cancelled",
                "enabled": false,
                "run_at": "2026-11-23T09:00:00Z",
                "rrule": "FREQ=WEEKLY;BYDAY=MO",
                "subject": .string("\(TodayKinds.task)/t-1"),
                "patch": .object(["priority": "high"]),
            ],
            version: 4)
        let action = try #require(ScheduledActionItem(actionRecord))
        #expect(action.state == .canceled && !action.enabled && action.actionKind == "patch")
        #expect(action.actionSummary == "Priority -> high")
        #expect(action.rrule == "FREQ=WEEKLY;BYDAY=MO")

        // Server canonical nested core/scheduledaction shape (`action: {patch/followup}`, `recurrence: {rrule}`).
        let nestedPatchRecord = Record(
            id: "sa-2",
            kind: TodayKinds.scheduledAction,
            properties: [
                "label": "Raise priority on Monday",
                "state": "scheduled",
                "enabled": true,
                "runAt": "2026-11-23T09:00:00Z",
                "recurrence": .object(["rrule": "FREQ=WEEKLY;BYDAY=MO", "timezone": "Europe/London", "maxRuns": 4]),
                "action": .object([
                    "patch": .object([
                        "op": "patch",
                        "target": .object(["ref": .string("\(TodayKinds.task)/t-99")]),
                        "properties": .object(["priority": "high"]),
                    ])
                ]),
            ],
            version: 1)
        let nestedPatch = try #require(ScheduledActionItem(nestedPatchRecord))
        #expect(nestedPatch.subject == "\(TodayKinds.task)/t-99")
        #expect(nestedPatch.rrule == "FREQ=WEEKLY;BYDAY=MO")
        #expect(nestedPatch.actionKind == "patch" && nestedPatch.actionSummary == "Priority -> high")

        let nestedFollowupRecord = Record(
            id: "sa-3",
            kind: TodayKinds.scheduledAction,
            properties: [
                "label": "Check Ashby scorecard",
                "state": "scheduled",
                "enabled": true,
                "runAt": "2026-11-24T09:00:00Z",
                "recurrence": .object(["rrule": "FREQ=DAILY;BYHOUR=9", "maxRuns": 14]),
                "subject": .object(["ref": .string("\(TodayKinds.task)/t-100")]),
                "action": .object([
                    "followup": .object([
                        "agent": "substrate.reamde.dev/assistant/moss",
                        "prompt": "Check whether the Ashby scorecard is submitted.",
                    ])
                ]),
            ],
            version: 2)
        let nestedFollowup = try #require(ScheduledActionItem(nestedFollowupRecord))
        #expect(nestedFollowup.actionKind == "followup")
        #expect(nestedFollowup.actionSummary == "Check whether the Ashby scorecard is submitted.")
        #expect(nestedFollowup.rrule == "FREQ=DAILY;BYHOUR=9")

        // Legacy presentation JSON without new fields decodes cleanly.
        let oldGroupData = Data(#"{"id":"p1","name":"Work","stripe":{"suggested":false},"rows":[]}"#.utf8)
        let decodedGroup = try JSONDecoder().decode(OpenTasksPage.Group.self, from: oldGroupData)
        #expect(decodedGroup.depth == 0 && decodedGroup.openPRCount == 0 && decodedGroup.briefSummary == nil)

        let oldNowData = Data(
            #"{"needsYou":[],"approvals":[],"sessions":[],"runningSessions":[],"runningRuns":[],"urgentTasks":[],"topNext":[],"timeline":[]}"#.utf8)
        let decodedNow = try JSONDecoder().decode(IslandNowPresentation.self, from: oldNowData)
        #expect(decodedNow.calendarClashes.isEmpty && decodedNow.emergentBrief == nil && decodedNow.upcomingScheduledActions.isEmpty)
    }

    @Test func nestedProjectTreeInlineSubtasksHorizonAndBadgesPopulateCleanly() throws {
        var state = TodayFixtures.state(at: "11:30")
        state.discovery = TodayCore.Discovery(
            present: TodayKinds.linkable,
            series: [],
            calendars: [],
            taskMoves: true,
            listPriority: true,
            taskParent: true,
            correctionReason: true,
            sessionList: true,
            memoryRelations: false,
            prepBriefKind: "",
            projectBriefKind: Self.projectBriefKind,
            scheduledActions: true,
            githubSubmitReview: false,
            t3Start: true,
            t3Send: true,
            actionFunctions: [:]
        )

        let parentList = Record(id: "l-platform", kind: TodayKinds.list, properties: ["name": "Platform", "priority": "high"], version: 1)
        let childList = Record(
            id: "l-substrate", kind: TodayKinds.list,
            properties: ["name": "Substrate", "parent": .string("\(TodayKinds.list)/l-platform")], version: 1)

        let prPath = "providers.substrate.reamde.dev/github/pullrequest/pr-42"
        let parentTask = Record(
            id: "t-parent", kind: TodayKinds.task,
            properties: [
                "name": "Ship cache race fix",
                "status": "open",
                "list": .string("\(TodayKinds.list)/l-substrate"),
                "dueDay": "2026-11-19",
                "origin": .string(prPath),
            ],
            version: 1)
        let stepTask = Record(
            id: "t-step", kind: TodayKinds.task,
            properties: [
                "name": "Add stress regression test",
                "status": "open",
                "parent": .string("\(TodayKinds.task)/t-parent"),
                "list": .string("\(TodayKinds.list)/l-substrate"),
                "position": 1,
            ],
            version: 1)
        let thisWeekTask = Record(
            id: "t-week", kind: TodayKinds.task,
            properties: [
                "name": "Prepare release checklist",
                "status": "open",
                "list": .string("\(TodayKinds.list)/l-substrate"),
                "dueDay": "2026-11-22",
            ],
            version: 1)
        let laterTask = Record(
            id: "t-later", kind: TodayKinds.task,
            properties: [
                "name": "Audit archive retention next month",
                "status": "open",
                "list": .string("\(TodayKinds.list)/l-substrate"),
                "dueDay": "2026-12-20",
            ],
            version: 1)
        let t3Session = Record(
            id: "dev-geoah:sess-1", kind: TodayKinds.session,
            properties: [
                "name": "Fix cache race",
                "tool": "t3",
                "host": "dev-geoah",
                "list": .string("\(TodayKinds.list)/l-substrate"),
                "state": "waiting",
                "threadID": "thread-cache-42",
                "at": "2026-11-19T11:25:00Z",
                "links": .array([.string("https://github.com/acme/repo/pull/42")]),
            ],
            version: 1)
        let prSource = Record(
            id: "pr-42", kind: "providers.substrate.reamde.dev/github/pullrequest",
            properties: ["title": "Fix cache race", "url": "https://github.com/acme/repo/pull/42"],
            version: 1)
        let scheduled = Record(
            id: "sa-parent", kind: TodayKinds.scheduledAction,
            properties: [
                "label": "Nudge reviewer",
                "state": "scheduled",
                "enabled": true,
                "runAt": "2026-11-19T16:00:00Z",
                "subject": .string("\(TodayKinds.task)/t-parent"),
                "actionKind": "followup",
                "actionSummary": "Ping Alex on PR #42",
            ],
            version: 1)
        let brief = projectBriefRecord(id: "l-substrate", project: "\(TodayKinds.list)/l-substrate")
        let emergent = projectBriefRecord(
            id: "emergent", project: nil, status: "ready", stateBand: "needs_you",
            stateWord: "Unfiled CI failure", summary: "Main branch nightly failed.", nextMove: "Triage runner logs.")

        for record in [parentList, childList, parentTask, stepTask, thisWeekTask, laterTask, t3Session, prSource, scheduled, brief, emergent] {
            state.linked.records[RecordFold.key(record.kind, record.id)] = record
        }

        let app = TodayFixtures.present(state, at: "11:30")
        let engine = TodayPresenter.day(state, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar)
        let dayEngine = DayEngine(engine)

        // Nested project metadata + inline subtasks + horizon classification + badges
        guard case let .openTasks(openPage) = app.page(.openTasks) else {
            Issue.record("Missing openTasks page")
            return
        }
        let substrateGroup = try #require(openPage.everything.first { $0.id == "l-substrate" })
        #expect(substrateGroup.parentID == "l-platform")
        #expect(substrateGroup.depth == 1)
        #expect(substrateGroup.stateBand == "needs_you")
        #expect(substrateGroup.stateWord == "2 PRs waiting")
        #expect(substrateGroup.openPRCount == 1)
        #expect(substrateGroup.sessionCount == 1)
        #expect(substrateGroup.todayCount >= 1)
        #expect(substrateGroup.briefSummary?.isEmpty == false)

        let parentRow = try #require(substrateGroup.rows.first { $0.id == "t-parent" })
        #expect(parentRow.horizon == .today)
        #expect(parentRow.steps.map(\.id) == ["t-step"])
        #expect(parentRow.nesting.disclosure?.key == "task:t-parent")
        #expect(parentRow.badges.contains { $0.kind == .pr && $0.label == "PR #42" })
        #expect(parentRow.badges.contains { $0.kind == .scheduled && $0.label == "Nudge reviewer" })

        let weekRow = try #require(substrateGroup.rows.first { $0.id == "t-week" })
        #expect(weekRow.horizon == .thisWeek)
        let laterRow = try #require(substrateGroup.rows.first { $0.id == "t-later" })
        #expect(laterRow.horizon == .later)

        // Search finds parent via subtask title match
        #expect(openPage.shown(typed: "regression").contains { $0.rows.contains { $0.id == "t-parent" } })

        // ProjectPage carries Living Brief, PRs, Threads, Key Docs, Clashes & Refresh CTA
        guard case let .project(projPage) = app.page(.project("l-substrate")) else {
            Issue.record("Missing project page")
            return
        }
        #expect(projPage.livingBrief?.id == "l-substrate")
        #expect(projPage.refreshBrief?.command == .refreshProjectBrief(project: "l-substrate"))
        #expect(projPage.openPRs.count == 1)
        #expect(projPage.activeThreads.count == 1)
        #expect(projPage.keyDocs.count == 1)
        #expect(projPage.clashes.count == 1)

        // Island presentation moves emergent brief to Updates, keeps scheduled actions & T3 capabilities.
        #expect(app.island.now.emergentBrief == nil)
        #expect(app.island.updatesPage?.emergentBrief?.id == "emergent")
        #expect(app.island.now.upcomingScheduledActions.map(\.id) == ["sa-parent"])
        #expect(app.island.scheduledActionsByTask["t-parent"]?.map(\.id) == ["sa-parent"])
        #expect(app.island.projectBriefs["l-substrate"] != nil)
        #expect(app.island.canStartT3 && app.island.canSendT3)

        // Task cards keep scheduled actions without offering a direct T3 launch.
        let parentModel = try #require(engine.task("t-parent"))
        let card = dayEngine.taskCard(parentModel)
        #expect(card.scheduledActions.map(\.id) == ["sa-parent"])
        let enrichment = dayEngine.taskEnrichment(parentModel)
        #expect(!enrichment.actions.contains { $0.id == "t3-start" })

        // Horizon also detects calendar meeting clashes from todaysMeetings
        var clashState = state
        let m1 = Record(
            id: "m-1", kind: TodayKinds.appleEvent,
            properties: [
                "eventTitle": "Eng Sync",
                "startDate": .string(TodayFixtures.stamp(TodayFixtures.at("14:00"))),
                "endDate": .string(TodayFixtures.stamp(TodayFixtures.at("14:45"))),
                "isAllDay": false,
            ], version: 1)
        let m2 = Record(
            id: "m-2", kind: TodayKinds.appleEvent,
            properties: [
                "eventTitle": "Product Sync",
                "startDate": .string(TodayFixtures.stamp(TodayFixtures.at("14:15"))),
                "endDate": .string(TodayFixtures.stamp(TodayFixtures.at("15:00"))),
                "isAllDay": false,
            ], version: 1)
        clashState.discovery?.appleEvents = true
        clashState.windows.meetings = [m1, m2]
        let clashIsland = TodayFixtures.present(clashState, at: "11:30").island
        #expect(
            clashIsland.now.calendarClashes.contains {
                ($0.firstTitle == "Eng Sync" && $0.secondTitle == "Product Sync")
                    || ($0.firstTitle == "Product Sync" && $0.secondTitle == "Eng Sync")
            })
    }

    @Test func commandsWritesAndT3ExecutionWithOldAndNewBackendSchemas() async throws {
        let time = TestClock(now: TodayFixtures.at("11:30"))
        let transport = StubTransport()
        let t3StartPath = "/api/v1/substrate.reamde.dev/core/function/~%2Ft3%2Fstart/call"
        let t3SendPath = "/api/v1/substrate.reamde.dev/core/function/~%2Ft3%2Fsend/call"
        // First ~/t3/start fails with 400 refused on unexpected "task" param, retry succeeds with fallback!
        transport.on("POST", t3StartPath, status: 400, json: #"{"error":{"code":"invalid_argument","message":"unknown argument task"}}"#)
        transport.on("POST", t3StartPath, status: 200, json: #"{"output":{"ok":true},"effects":0}"#)
        transport.on("POST", t3StartPath, status: 200, json: #"{"output":{"ok":true},"effects":0}"#)
        transport.on("POST", t3SendPath, status: 200, json: #"{"output":{"ok":true},"effects":0}"#)
        let client = SubstrateClient(server: try #require(TodayFixtures.server), token: "test", transport: transport)
        let env = AppEnvironment.testing(clock: time, transport: transport, client: .fixed(client))
        let harness = ControllerHarness(TodayFixtures.app, clock: time, environment: env, performsEffects: false)

        let listRec = Record(id: "l-sub", kind: TodayKinds.list, properties: ["name": "Substrate"], version: 1)
        let taskRec = Record(
            id: "t-1", kind: TodayKinds.task,
            properties: ["name": "Fix bug", "status": "open", "list": .string("\(TodayKinds.list)/l-sub")], version: 1)
        let briefRec = projectBriefRecord(id: "l-sub", project: "\(TodayKinds.list)/l-sub", version: 3)
        let actionRec = Record(
            id: "sa-1", kind: TodayKinds.scheduledAction,
            properties: [
                "label": "Bump priority", "state": "scheduled", "enabled": true,
                "runAt": "2026-11-19T17:00:00Z", "subject": .string("\(TodayKinds.task)/t-1"),
            ],
            version: 2)

        await startLoad(harness, "11:30") { state in
            state.discovery = TodayCore.Discovery(
                present: TodayKinds.linkable,
                projectBriefKind: Self.projectBriefKind,
                scheduledActions: true,
                t3Start: true,
                t3Send: true,
                actionFunctions: [
                    TodayKinds.t3Send: FunctionDescriptor(
                        id: TodayKinds.t3Send, description: "Send", effect: "external", approval: "none",
                        arguments: [
                            FunctionArgument(name: "thread_id", type: "string", required: true),
                            FunctionArgument(name: "prompt", type: "string", required: true),
                            FunctionArgument(name: "task", type: "string", required: false),
                        ])
                ]
            )
            for rec in [listRec, taskRec, briefRec, actionRec] {
                state.linked.records[RecordFold.key(rec.kind, rec.id)] = rec
            }
        }
        harness.clearTrace()

        // 1. Refresh project brief writes status=requested.
        await harness.send(.refreshProjectBrief(project: "l-sub"))
        let refreshEntries = startWrites(harness).flatMap(\.entries)
        #expect(refreshEntries.contains { $0.kind == Self.projectBriefKind && $0.recordID == "l-sub" && $0.properties?["status"] == .string("requested") })

        // 2. Toggle & Cancel scheduled action emit guarded patches.
        harness.clearTrace()
        await harness.send(.toggleScheduledAction(id: "sa-1", version: 2, enabled: false))
        await harness.send(.cancelScheduledAction(id: "sa-1", version: 2))
        let saEntries = startWrites(harness).flatMap(\.entries)
        #expect(saEntries.contains { $0.kind == TodayKinds.scheduledAction && $0.recordID == "sa-1" && $0.properties?["enabled"] == .bool(false) })
        #expect(saEntries.contains { $0.kind == TodayKinds.scheduledAction && $0.recordID == "sa-1" && $0.properties?["state"] == .string("canceled") })

        func runT3Effects() async {
            let dispatches: [TodayApp.Effect] = harness.effects.filter {
                if case .callT3 = $0 { return true }
                return false
            }
            for effect in dispatches {
                if case let .once(work) = TodayFixtures.app.perform(effect, in: env), let event = await work() {
                    await harness.deliver(event)
                }
            }
        }

        // 3. ~/t3/start sends deterministic Idempotency-Key & falls back cleanly on old backend refusing "task".
        func body(_ request: URLRequest) -> String { request.httpBody.map { String(decoding: $0, as: UTF8.self) } ?? "" }
        harness.clearTrace()
        await harness.send(.startT3Session(project: "substrate", prompt: "Fix bug", taskID: "t-1", listID: "l-sub"))
        await runT3Effects()
        let firstTwo = transport.sent("POST", t3StartPath)
        #expect(firstTwo.count == 2)
        #expect(firstTwo[0].value(forHTTPHeaderField: "Idempotency-Key") != nil)
        #expect(firstTwo[0].value(forHTTPHeaderField: "Idempotency-Key") == firstTwo[1].value(forHTTPHeaderField: "Idempotency-Key"))
        #expect(body(firstTwo[0]).contains("\"task\"") && !body(firstTwo[1]).contains("\"task\""))

        // 4. ~/t3/send invokes ~/t3/send using schema arg names (thread_id, prompt, task) and omits unsupported list.
        harness.clearTrace()
        await harness.send(.sendT3Message(threadID: "th-123", prompt: "Any update?", taskID: "t-1", listID: "l-sub"))
        await runT3Effects()
        let sentMessages = transport.sent("POST", t3SendPath)
        #expect(sentMessages.count == 1)
        #expect(body(sentMessages[0]).contains("\"thread_id\"") && body(sentMessages[0]).contains("\"task\"") && !body(sentMessages[0]).contains("\"list\""))

        // 5. Verify schema-aware older ~/t3/start omits task/list right away (0 failed requests), and missing ~/t3/send descriptor defaults to threadId.
        transport.on("POST", t3SendPath, status: 200, json: #"{"output":{"ok":true},"effects":0}"#)
        await harness.deliver(
            .discovered(
                TodayCore.Discovery(
                    present: TodayKinds.linkable,
                    t3Start: true,
                    t3Send: true,
                    actionFunctions: [:]
                )))
        harness.clearTrace()
        await harness.send(.sendT3Message(threadID: "th-fallback", prompt: "Default arg name", taskID: "t-1", listID: "l-sub"))
        await runT3Effects()
        let fallbackSend = transport.sent("POST", t3SendPath)
        #expect(fallbackSend.count == 2 && body(fallbackSend[1]).contains("\"threadId\""))

        await harness.deliver(
            .discovered(
                TodayCore.Discovery(
                    present: TodayKinds.linkable,
                    t3Start: true,
                    t3Send: false,
                    actionFunctions: [
                        TodayKinds.t3Start: FunctionDescriptor(
                            id: TodayKinds.t3Start, description: "Start", effect: "external", approval: "required",
                            arguments: [
                                FunctionArgument(name: "project", type: "string", required: true),
                                FunctionArgument(name: "prompt", type: "string", required: true),
                            ])
                    ]
                )))
        harness.clearTrace()
        await harness.send(.startT3Session(project: "substrate", prompt: "Legacy check", taskID: "t-1", listID: "l-sub"))
        await runT3Effects()
        let afterLegacy = transport.sent("POST", t3StartPath)
        #expect(afterLegacy.count == 3 && !body(afterLegacy[2]).contains("\"task\"") && !body(afterLegacy[2]).contains("\"list\""))
        // And ~/t3/send is ignored when t3Send == false.
        harness.clearTrace()
        await harness.send(.sendT3Message(threadID: "th-123", prompt: "Ignored", taskID: "t-1", listID: "l-sub"))
        await runT3Effects()
        #expect(transport.sent("POST", t3SendPath).count == 2)
    }

    @Test func todayRequiresNothingWhenNewFeaturesAreAbsent() throws {
        // Default Day & Discovery without projectBrief / scheduledActions / t3Start|t3Send builds zero-regression presentations.
        var state = TodayFixtures.state(at: "11:30")
        state.discovery = TodayFixtures.discovery
        let app = TodayFixtures.present(state, at: "11:30")
        #expect(app.island.projectBriefs.isEmpty)
        #expect(app.island.scheduledActionsByTask.isEmpty)
        #expect(app.island.now.emergentBrief == nil)
        #expect(app.island.now.upcomingScheduledActions.isEmpty)
        #expect(!app.island.canStartT3 && !app.island.canSendT3)
        guard case let .openTasks(tasks) = app.page(.openTasks) else {
            Issue.record("Expected openTasks page")
            return
        }
        #expect(tasks.everything.allSatisfy { $0.briefSummary == nil && $0.openPRCount == 0 })
    }

    @Test func updatesIncludeLivingBriefsAndOpenItemsWhenDigestsAreEmpty() throws {
        var state = TodayFixtures.state(at: "11:30")
        state.linked.records = state.linked.records.filter { !$0.key.hasPrefix("\(TodayKinds.digest)/") }

        let parent = Record(
            id: "l-sec", kind: TodayKinds.list,
            properties: ["name": "Security", "active": true, "flag": "high"], version: 1)
        let soc2 = Record(
            id: "l-soc2", kind: TodayKinds.list,
            properties: ["name": "SOC 2", "active": true, "parent": .string("\(TodayKinds.list)/l-sec")], version: 1)
        let euai = Record(
            id: "l-euai", kind: TodayKinds.list,
            properties: ["name": "EU AI", "active": true], version: 1)
        let extapi = Record(
            id: "l-extapi", kind: TodayKinds.list,
            properties: ["name": "External API", "active": true], version: 1)

        let socTask = Record(
            id: "t-soc2", kind: TodayKinds.task,
            properties: ["name": "Finalize SOC 2 evidence pack", "status": "open", "list": .string("\(TodayKinds.list)/l-soc2")],
            version: 1)
        let euSuggestion = Record(
            id: "p-euai", kind: TodayKinds.task,
            properties: [
                "name": "Review AI Act conformity draft", "status": "proposed",
                "list": .string("\(TodayKinds.list)/l-euai"), "from": "Compliance bot",
            ],
            version: 1)

        let socBrief = Record(
            id: "l-soc2", kind: "mneme.rxtx.dev/assistant/projectbrief",
            properties: [
                "project": .string("\(TodayKinds.list)/l-soc2"),
                "status": "ready",
                "stateBand": "needs_you",
                "stateWord": "Needs review",
                "summary": "Teammate PR open [1] and evidence checklist ready.",
                "nextMove": "Review Maria's PR #412 and approve control matrix.",
                "citations": .array([
                    .object(["index": 1, "title": "SOC 2 evidence task", "path": .string("\(TodayKinds.task)/t-soc2")]),
                    .object(["index": 2, "title": "PR #412", "url": "https://github.com/acme/sec/pull/412"]),
                ]),
                "openPRs": .array([
                    .object([
                        "number": 412,
                        "repo": "acme/sec",
                        "title": "Add SOC 2 audit logging",
                        "author": "maria",
                        "checks": "passing",
                        "reviewState": "review_required",
                        "url": "https://github.com/acme/sec/pull/412",
                    ])
                ]),
                "activeThreads": .array([
                    .object([
                        "id": "th-soc2",
                        "title": "Auditor Q&A",
                        "channel": "#soc2",
                        "author": "alex",
                        "waitingOnMe": true,
                        "summary": "Need confirmation on key rotation cadence.",
                        "url": "https://slack.example/soc2/th-1",
                    ])
                ]),
            ],
            version: 1)
        let extBrief = Record(
            id: "l-extapi", kind: "mneme.rxtx.dev/assistant/projectbrief",
            properties: [
                "project": .string("\(TodayKinds.list)/l-extapi"),
                "status": "ready",
                "stateBand": "on_track",
                "stateWord": "On track",
                "summary": "Partner sandbox rollout stays green.",
                "nextMove": "Publish v2 OpenAPI schema.",
            ],
            version: 1)
        let euSession = Record(
            id: "dev-geoah:s-euai", kind: TodayKinds.session,
            properties: [
                "name": "EU AI Annex IV notes",
                "tool": "t3",
                "list": .string("\(TodayKinds.list)/l-euai"),
                "state": "waiting",
                "at": "2026-11-19T11:20:00Z",
            ],
            version: 1)

        for rec in [parent, soc2, euai, extapi, socTask, euSuggestion, socBrief, extBrief, euSession] {
            state.linked.records["\(rec.kind)/\(rec.id)"] = rec
        }

        let app = TodayFixtures.present(state, at: "11:30")
        let updates = try #require(app.island.updatesPage)
        #expect(updates.groups.isEmpty)

        let byID = Dictionary(uniqueKeysWithValues: updates.projectStatuses.map { ($0.id, $0) })
        let socStatus = try #require(byID["l-soc2"])
        #expect(socStatus.brief?.stateWord == "Needs review")
        #expect(socStatus.brief?.citations.count == 2)
        #expect(socStatus.openPRs.first?.author == "maria")
        #expect(socStatus.activeThreads.first?.waitingOnMe == true)
        #expect(socStatus.openTasks.isEmpty)
        #expect(socStatus.openTaskCount == 1)
        #expect(socStatus.deltas.map(\.kind) == [.pr, .thread])

        let euStatus = try #require(byID["l-euai"])
        #expect(euStatus.sessions.map(\.id) == ["dev-geoah:s-euai"])
        #expect(euStatus.openTasks.isEmpty)
        #expect(euStatus.openTaskCount == 0)
        #expect(euStatus.proposals.map(\.suggestedTask?.id) == ["p-euai"])
        #expect(euStatus.proposals.first?.suggestedTask?.suggested == true)

        let extStatus = try #require(byID["l-extapi"])
        #expect(extStatus.brief?.nextMove == "Publish v2 OpenAPI schema.")

        let treeIDs = Set(app.island.updateProjectTree.map(\.id))
        #expect(treeIDs.contains("l-soc2") && treeIDs.contains("l-euai") && treeIDs.contains("l-extapi"))
    }

    @Test func suggestedTaskDismissUsesFinishingCountdownAndUndoTakesItBack() {
        let buttons = OpenTasksPage.Row.suggestedButtons(taskID: "p-euai", title: "Review AI Act conformity draft")
        #expect(buttons.dismiss.command == .row(task: "p-euai", .wontDo))
        #expect(buttons.dismiss.command?.finishing == "task:p-euai")
        // Beside it a task's tick, which waits under the same key: nothing accepts the suggestion first.
        #expect(buttons.done.command == .done("p-euai") && buttons.done.said == "Done: Review AI Act conformity draft")
        #expect(buttons.done.command?.finishing == "task:p-euai" && buttons.done.role == .secondary)

        var finishing = Finishing()
        let start = Date(timeIntervalSince1970: 1_800_000_000)
        let startedFirst = finishing.begin(buttons.dismiss.command!, at: start)
        #expect(startedFirst)
        #expect(finishing.due(at: start.addingTimeInterval(Finishing.countdown + 0.5)).isEmpty)

        // Undoing before expiry prevents delivery.
        finishing.cancel("task:p-euai")
        #expect(finishing.due(at: start.addingTimeInterval(Finishing.countdown + Finishing.settle + 5)).isEmpty)

        let startedSecond = finishing.begin(buttons.dismiss.command!, at: start)
        #expect(startedSecond)
        #expect(
            finishing.due(at: start.addingTimeInterval(Finishing.countdown + Finishing.settle + 0.1))
                == [.row(task: "p-euai", .wontDo)]
        )
    }

    @Test func contextAttachmentAndPlaybookDecodeAllEnumValuesAndArrays() throws {
        let allLinks: [JSONValue] = ContextAttachment.Link.Kind.allCases.enumerated().map { idx, kind in
            .object([
                "id": .string("l-\(idx)"),
                "label": .string("Link \(kind.rawValue)"),
                "kind": .string(kind.rawValue),
                "url": .string("https://example.com/\(kind.rawValue)"),
                "record": .string("substrate.reamde.dev/tasks/task/t-\(idx)"),
                "subtitle": .string("Sub \(kind.rawValue)"),
            ])
        }
        let allActions: [JSONValue] = ContextAttachment.Action.Kind.allCases.enumerated().map { idx, kind in
            .object([
                "id": .string("a-\(idx)"),
                "kind": .string(kind.rawValue),
                "label": .string("Action \(kind.rawValue)"),
                "summary": .string("Summary \(kind.rawValue)"),
                "url": .string("https://example.com/act/\(kind.rawValue)"),
                "callable": .string("~/t3/start"),
                "prompt": .string("Prompt \(kind.rawValue)"),
                "copyText": .string("Copy \(kind.rawValue)"),
                "payload": .object(["project": .string("substrate")]),
                "requiresApproval": .bool(idx.isMultiple(of: 2)),
            ])
        }
        for phase in ContextAttachment.Phase.allCases {
            for status in ContextAttachment.Status.allCases {
                let rec = Record(
                    id: "att-\(phase.rawValue)-\(status.rawValue)",
                    kind: "mneme.rxtx.dev/assistant/attachment",
                    properties: [
                        "target": .string("providers.substrate.reamde.dev/google/calendarevent/evt-1"),
                        "targetSlot": "2026-11-19T14:00:00Z",
                        "playbook": .string("mneme.rxtx.dev/assistant/playbook/pb-1"),
                        "phase": .string(phase.rawValue),
                        "status": .string(status.rawValue),
                        "scheduledFor": "2026-11-19T12:00:00Z",
                        "badge": .string("Badge \(phase.rawValue)"),
                        "title": "Interview prep",
                        "summary": "Review system design rubric.",
                        "links": .array(allLinks),
                        "sections": .array([
                            .object(["id": "s-1", "title": "Questions", "body": "- Design cache", "copyable": true, "defaultOpen": true]),
                            .object(["id": "s-2", "title": "Rubric", "body": "- Strong signal", "copyable": false, "defaultOpen": false]),
                        ]),
                        "actions": .array(allActions),
                        "sources": .array([.string("substrate.reamde.dev/tasks/task/t-1")]),
                        "updatedAt": "2026-11-19T11:15:00Z",
                        "error": "none",
                    ],
                    version: 3
                )
                let decoded = try #require(ContextAttachment(rec))
                #expect(decoded.phase == phase && decoded.status == status)
                #expect(decoded.links.map(\.kind) == ContextAttachment.Link.Kind.allCases)
                #expect(decoded.actions.map(\.kind) == ContextAttachment.Action.Kind.allCases)
                #expect(decoded.sections.count == 2 && decoded.sections[0].copyable && decoded.sections[0].defaultOpen)
                #expect(decoded.actions[0].payload?["project"] == .string("substrate"))
                let roundTrip = try JSONDecoder().decode(ContextAttachment.self, from: JSONEncoder().encode(decoded))
                #expect(roundTrip == decoded)
            }
        }

        for autonomy in Playbook.Autonomy.allCases {
            for trigger in Playbook.TriggerKind.allCases {
                for attachesTo in Playbook.AttachesTo.allCases {
                    let rec = Record(
                        id: "pb-\(autonomy.rawValue)-\(trigger.rawValue)-\(attachesTo.rawValue)",
                        kind: "mneme.rxtx.dev/assistant/playbook",
                        properties: [
                            "title": "Interview Scorecard",
                            "enabled": true,
                            "autonomy": .string(autonomy.rawValue),
                            "instructions": "Prepare Ashby links before interview.",
                            "triggerKind": .string(trigger.rawValue),
                            "matcher": .object(["summaryContains": "Interview"]),
                            "tools": .array([.string("ashby"), .string("linkedin")]),
                            "attachesTo": .string(attachesTo.rawValue),
                            "model": "sonnet",
                            "lastRunAt": "2026-11-19T10:00:00Z",
                            "lastRunSummary": "Prepped 2 interviews.",
                            "runCount": 5,
                        ],
                        version: 2
                    )
                    let pb = try #require(Playbook(rec))
                    #expect(pb.autonomy == autonomy && pb.triggerKind == trigger && pb.attachesTo == attachesTo)
                    #expect(pb.tools == ["ashby", "linkedin"] && pb.runCount == 5 && pb.enabled)
                    let roundTrip = try JSONDecoder().decode(Playbook.self, from: JSONEncoder().encode(pb))
                    #expect(roundTrip == pb)
                }
            }
        }
    }

    @Test func meetingInlineContextPrefersPreBeforeAndPostAfterEndAndMergesDossier() throws {
        var state = TodayFixtures.state(at: "11:30")
        let evtKind = "providers.substrate.reamde.dev/google/calendarevent"
        // Upcoming meeting at 14:00 (pre preferred) & ended meeting at 09:00 (post preferred).
        let upcomingEvt = Record(
            id: "series-up_20261119T140000Z", kind: evtKind,
            properties: [
                "summary": "Staff Backend Interview",
                "at": .string(TodayFixtures.stamp(TodayFixtures.at("14:00"))),
                "endsAt": .string(TodayFixtures.stamp(TodayFixtures.at("15:00"))),
                "hangoutLink": "https://meet.google.com/abc-defg",
            ],
            version: 1)
        let endedEvt = Record(
            id: "evt-past", kind: evtKind,
            properties: [
                "summary": "Frontend Screen",
                "at": .string(TodayFixtures.stamp(TodayFixtures.at("09:00"))),
                "endsAt": .string(TodayFixtures.stamp(TodayFixtures.at("10:00"))),
            ],
            version: 1)
        let preUp = Record(
            id: "att-up-pre", kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "target": .string("\(evtKind)/series-up"),
                "targetSlot": .string(TodayFixtures.stamp(TodayFixtures.at("14:00"))),
                "phase": "pre",
                "status": "ready",
                "badge": "Prepped",
                "title": "Candidate dossier",
                "summary": "Strong systems background.",
                "links": .array([.object(["id": "ashby", "label": "Ashby profile", "kind": "ashby", "url": "https://app.ashbyhq.com/c/1"])]),
                "sections": .array([.object(["id": "q", "title": "Questions", "body": "- Caching trade-offs", "copyable": true, "defaultOpen": true])]),
            ],
            version: 1)
        let postUp = Record(
            id: "att-up-post", kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "target": .string("\(evtKind)/series-up"),
                "targetSlot": .string(TodayFixtures.stamp(TodayFixtures.at("14:00"))),
                "phase": "post",
                "status": "queued",
                "scheduledFor": .string(TodayFixtures.stamp(TodayFixtures.at("15:05"))),
                "title": "Scorecard draft",
            ],
            version: 1)
        let prePast = Record(
            id: "att-past-pre", kind: "mneme.rxtx.dev/assistant/attachment",
            properties: ["target": .string("\(evtKind)/evt-past"), "phase": "pre", "status": "ready", "badge": "Prepped", "title": "Prep"],
            version: 1)
        let postPast = Record(
            id: "att-past-post", kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "target": .string("\(evtKind)/evt-past"),
                "phase": "post",
                "status": "ready",
                "badge": "Scorecard draft",
                "title": "Post-interview scorecard",
                "summary": "Hire signal on React architecture.",
                "sections": .array([
                    .object(["id": "sc", "title": "Scorecard draft", "body": "Strong Yes — clean state model.", "copyable": true, "defaultOpen": true])
                ]),
            ],
            version: 1)
        let dossier = Record(
            id: "series-up_20261119T140000Z", kind: TodayKinds.dossier,
            properties: [
                "purpose": "Evaluate backend scale experience.",
                "raise": .array([.string("Ask about distributed locking.")]),
                "checkedAt": .string(TodayFixtures.stamp(TodayFixtures.at("11:00"))),
                "validUntil": .string(TodayFixtures.stamp(TodayFixtures.at("15:00"))),
            ],
            version: 1)
        state.windows.meetings.append(contentsOf: [upcomingEvt, endedEvt])
        for rec in [preUp, postUp, prePast, postPast, dossier] {
            state.linked.records[RecordFold.key(rec.kind, rec.id)] = rec
        }
        let app = TodayFixtures.present(state, at: "11:30")
        let upCtx = try #require(app.island.meetingContexts["series-up_20261119T140000Z"])
        #expect(upCtx.badge == "Prepped")
        #expect(upCtx.links.contains { $0.kind == .ashby })
        #expect(upCtx.sections.contains { $0.title == "Questions" && $0.copyable })
        #expect(upCtx.sections.contains { $0.title == "Topics & questions" })
        #expect(upCtx.attachments.count == 2)

        let pastCtx = try #require(app.island.meetingContexts["evt-past"])
        #expect(pastCtx.badge == "Scorecard draft")
        #expect(pastCtx.summary == "Hire signal on React architecture.")
        #expect(pastCtx.actions.contains { $0.kind == .mnemechat })

        // Post attachment also surfaces in queuedAttachments queue on Now.
        #expect(app.island.now.queuedAttachments.contains { $0.id == "att-up-post" })
    }

    @Test func taskInlineContextLinksSessionsAndGeneratesSmartActionsAndAttachmentCommands() async throws {
        var state = TodayFixtures.state(at: "11:30")
        state.discovery = TodayCore.Discovery(
            present: TodayKinds.linkable,
            attachmentKind: "mneme.rxtx.dev/assistant/attachment",
            playbookKind: "mneme.rxtx.dev/assistant/playbook",
            t3Start: true,
            t3Send: true,
            actionFunctions: [TodayKinds.t3Start: .init(id: TodayKinds.t3Start, effect: "external", approval: "required")]
        )
        let tMail = TodayFixtures.task(
            "t-comms", "Reply to candidate on offer", list: "lantern", created: TodayFixtures.at("09:00"),
            extra: ["origin": .string(TodayFixtures.mail("m-offer"))])
        let tSession = TodayFixtures.task(
            "t-codex", "Fix migration race", list: "lantern", created: TodayFixtures.at("09:05"),
            extra: ["url": "https://github.com/acme/repo/pull/99"])
        let sess = Record(
            id: "dev-box:s-99", kind: TodayKinds.session,
            properties: [
                "name": "Migration race PR #99",
                "tool": "t3",
                "state": "waiting",
                "threadID": "th-mig-99",
                "at": "2026-11-19T11:20:00Z",
                "links": .array([.string("https://github.com/acme/repo/pull/99")]),
            ],
            version: 1)
        let att = Record(
            id: "att-1", kind: "mneme.rxtx.dev/assistant/attachment",
            properties: ["target": .string("\(TodayKinds.task)/t-codex"), "phase": "brief", "status": "queued", "title": "Test summary"],
            version: 4)
        let pb = Record(
            id: "pb-1", kind: "mneme.rxtx.dev/assistant/playbook",
            properties: ["title": "Daily Triage", "enabled": true, "autonomy": "propose", "triggerKind": "schedule", "attachesTo": "day"],
            version: 2)
        for rec in [tMail, tSession, sess, att, pb] {
            state.linked.records[RecordFold.key(rec.kind, rec.id)] = rec
        }
        let app = TodayFixtures.present(state, at: "11:30")
        let commsCtx = try #require(app.island.taskContexts["t-comms"])
        #expect(commsCtx.actions.contains { $0.kind == .draftreply })
        #expect(!commsCtx.actions.contains { $0.kind == .t3start })
        #expect(commsCtx.agentBrief?.contains("Reply to candidate on offer") == true)
        #expect(commsCtx.actions.contains { $0.kind == .mnemechat })

        let codexCtx = try #require(app.island.taskContexts["t-codex"])
        #expect(codexCtx.sessions.map(\.id) == ["dev-box:s-99"])
        #expect(codexCtx.agentBrief == nil)
        #expect(!codexCtx.actions.contains { $0.kind == .t3send })
        #expect(codexCtx.links.contains { $0.url == "https://github.com/acme/repo/pull/99" })
        #expect(app.island.playbooks.map(\.id) == ["pb-1"])

        // Commands produce exact guarded writes.
        let harness = ControllerHarness(
            TodayFixtures.app, clock: TestClock(now: TodayFixtures.at("11:30")),
            environment: AppEnvironment.testing(clock: TestClock(now: TodayFixtures.at("11:30"))), performsEffects: false)
        await startLoad(harness, "11:30") { st in
            st.discovery = state.discovery
            for rec in [att, pb] { st.linked.records[RecordFold.key(rec.kind, rec.id)] = rec }
        }
        harness.clearTrace()
        await harness.send(.runAttachment(id: "att-1", version: 4))
        await harness.send(.skipAttachment(id: "att-1", version: 4))
        await harness.send(.togglePlaybook(id: "pb-1", version: 2, enabled: false))
        let entries = startWrites(harness).flatMap(\.entries)
        #expect(
            entries.contains { $0.kind == "mneme.rxtx.dev/assistant/attachment" && $0.recordID == "att-1" && $0.properties?["status"] == .string("requested") })
        #expect(
            entries.contains { $0.kind == "mneme.rxtx.dev/assistant/attachment" && $0.recordID == "att-1" && $0.properties?["status"] == .string("skipped") })
        #expect(entries.contains { $0.kind == "mneme.rxtx.dev/assistant/playbook" && $0.recordID == "pb-1" && $0.properties?["enabled"] == .bool(false) })
    }

    @Test func dayBriefAttachmentSurfacesForMatchingDateAndDeduplicatesQueue() throws {
        var state = TodayFixtures.state(at: "11:30")
        let todaySlot = TodayFixtures.stamp(TodayFixtures.at("00:00"))
        let tomorrowSlot = TodayFixtures.stamp(TodayFixtures.at("00:00", day: 1))

        let readyDay = Record(
            id: "att-day-20261119",
            kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "targetSlot": .string(todaySlot),
                "phase": "digest",
                "status": "ready",
                "badge": "Morning brief",
                "title": "Morning brief · Thu 19 Nov",
                "summary": "Heavy calendar afternoon with two PR reviews.",
                "links": .array([
                    .object(["id": "l-1", "label": "PR #104", "kind": "pr", "url": "https://github.com/acme/repo/pull/104"])
                ]),
                "sections": .array([
                    .object(["id": "s-1", "title": "Top Priorities", "body": "- Review PR #104", "defaultOpen": true])
                ]),
                "actions": .array([
                    .object(["id": "a-1", "kind": "mnemechat", "label": "Prep debrief notes", "prompt": "Prep notes"])
                ]),
                "updatedAt": .string(TodayFixtures.stamp(TodayFixtures.at("07:31"))),
            ],
            version: 2)
        let tomorrowDay = Record(
            id: "att-day-20261120",
            kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "targetSlot": .string(tomorrowSlot),
                "phase": "digest",
                "status": "ready",
                "badge": "Morning brief",
                "title": "Morning brief · Fri 20 Nov",
            ],
            version: 1)
        let skippedDay = Record(
            id: "att-day-skipped",
            kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "targetSlot": .string(todaySlot),
                "phase": "digest",
                "status": "skipped",
                "badge": "Skipped brief",
                "title": "Skipped brief",
            ],
            version: 1)
        let requestedDigest = Record(
            id: "att-day-extra",
            kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "targetSlot": .string(todaySlot),
                "phase": "digest",
                "status": "requested",
                "badge": "Morning brief",
                "title": "Refreshing brief",
            ],
            version: 1)
        let queuedDigest = Record(
            id: "att-day-queued",
            kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "targetSlot": .string(todaySlot),
                "phase": "digest",
                "status": "queued",
                "badge": "Morning brief · 07:30",
                "title": "Scheduled morning brief",
            ],
            version: 1)

        for rec in [readyDay, tomorrowDay, skippedDay, requestedDigest, queuedDigest] {
            state.linked.records[RecordFold.key(rec.kind, rec.id)] = rec
        }

        let app = TodayFixtures.present(state, at: "11:30")
        #expect(app.island.now.dayBriefs.map(\.id) == ["att-day-20261119", "att-day-extra"])
        let brief = try #require(app.island.now.dayBriefs.first)
        #expect(brief.links.count == 1 && brief.sections.count == 1 && brief.actions.count == 1)
        // Requested day brief stays out of queuedAttachments while queued morning brief remains in queue.
        #expect(!app.island.now.queuedAttachments.contains { $0.id == "att-day-extra" })
        #expect(app.island.now.queuedAttachments.contains { $0.id == "att-day-queued" })
    }

    @Test func citationsPRTitleTruncationAskMossNamingAndLinkedConversationsWork() throws {
        var state = TodayFixtures.state(at: "11:30")
        let taskRecord = TodayFixtures.task("t-pr", "Review ownership PR", created: TodayFixtures.at("09:00"))
        state.linked.records[RecordFold.key(taskRecord.kind, taskRecord.id)] = taskRecord

        let attachment = Record(
            id: "att-pr",
            kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "target": .string("substrate.reamde.dev/tasks/task/t-pr"),
                "phase": "brief",
                "status": "ready",
                "title": "PR brief",
                "summary": "Review [1] and confirm [2] before merge.",
                "citations": .array([
                    .object([
                        "index": 1,
                        "title": "PR #116573",
                        "kind": "pr",
                        "url": "https://github.com/org/repo/pull/116573",
                    ]),
                    .object([
                        "index": 2,
                        "title": "Review ownership PR",
                        "kind": "task",
                        "path": "substrate.reamde.dev/tasks/task/t-pr",
                    ]),
                ]),
                "actions": .array([
                    .object([
                        "id": "open-pr",
                        "kind": "openurl",
                        "label": "Open PR #116573",
                        "summary": "Ownership: review the policy before merging this pull request into main",
                        "url": "https://github.com/org/repo/pull/116573",
                    ]),
                    .object([
                        "id": "ask-legacy",
                        "kind": "mnemechat",
                        "label": "Ask Mneme",
                        "prompt": "Check PR status",
                    ]),
                ]),
            ],
            version: 1
        )
        state.linked.records[RecordFold.key(attachment.kind, attachment.id)] = attachment

        let mossThread = Record(
            id: "thr-moss-1",
            kind: TodayKinds.thread,
            properties: [
                "agent": .string(TodayKinds.assistant),
                "mode": "chat",
                "subject": "Ownership PR check",
                "lastReply": "Looks ready once CI is green.",
                "status": "ok",
            ],
            version: 1
        )
        state.windows.chatThreads = [mossThread]
        state.windows.openingBindings["task:t-pr"] = "thr-moss-1"

        let app = TodayFixtures.present(state, at: "11:30")
        let decodedAttachment = try #require(app.island.attachments.first { $0.id == "att-pr" })
        #expect(decodedAttachment.citations.count == 2)
        #expect(decodedAttachment.citations.first?.url == "https://github.com/org/repo/pull/116573")

        let ctx = try #require(app.island.taskContexts["t-pr"])
        let openPRAction = try #require(ctx.actions.first { $0.id == "open-pr" })
        #expect(openPRAction.label.hasPrefix("PR #116573: Ownership:"))
        #expect(openPRAction.label.hasSuffix("…"))
        #expect(ctx.mossThreadAction?.id == "ask-legacy")

        let mossConv = try #require(ctx.conversations.first { $0.provider == LinkedAgentThread.Provider.moss })
        #expect(mossConv.chatDoor?.thread == "thr-moss-1")
        #expect(mossConv.preview == "Looks ready once CI is green.")
    }

    @Test func runAttachmentOptimisticWriteStampsUpdatedAtAndRequestedStatus() async throws {
        let existingBrief = Record(
            id: "att-day-20261119",
            kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "phase": "digest",
                "status": "ready",
                "badge": "Morning brief",
                "title": "Morning brief",
                "updatedAt": .string(TodayFixtures.stamp(TodayFixtures.at("07:31"))),
            ],
            version: 4
        )
        let harness = ControllerHarness(
            TodayFixtures.app,
            clock: TestClock(now: TodayFixtures.at("19:05")),
            environment: AppEnvironment.testing(clock: TestClock(now: TodayFixtures.at("19:05"))),
            performsEffects: false
        )
        await startLoad(harness, "19:05") { st in
            st.discovery = TodayCore.Discovery(
                present: TodayKinds.linkable,
                attachmentKind: "mneme.rxtx.dev/assistant/attachment",
                playbookKind: "mneme.rxtx.dev/assistant/playbook"
            )
            st.linked.records[RecordFold.key(existingBrief.kind, existingBrief.id)] = existingBrief
        }
        harness.clearTrace()
        await harness.send(.runAttachment(id: "att-day-20261119", version: 4))
        let entries = startWrites(harness).flatMap(\.entries)
        let entry = try #require(entries.first { $0.kind == "mneme.rxtx.dev/assistant/attachment" && $0.recordID == "att-day-20261119" })
        #expect(entry.properties?["status"] == .string("requested"))
        #expect(entry.properties?["updatedAt"] != nil)
    }

    @Test func yesterdayAndFutureMeetingsIncludeContextsWithoutLeakingIntoTodaysSchedule() throws {
        var state = TodayFixtures.state(at: "11:30")
        let evtKind = "providers.substrate.reamde.dev/google/calendarevent"
        let yesterdayEvt = Record(
            id: "gcal-event-josh-debrief",
            kind: evtKind,
            properties: [
                "summary": "Debrief - Josh Liburdi - MTS, Defense",
                "at": .string(TodayFixtures.stamp(TodayFixtures.at("20:00", day: -1))),
                "endsAt": .string(TodayFixtures.stamp(TodayFixtures.at("20:15", day: -1))),
                "also": .array([
                    .string("alt-series-josh"),
                    .string("\(evtKind)/alt-path-josh"),
                ]),
            ],
            version: 1
        )
        let futureEvt = Record(
            id: "gcal-event-future-debrief",
            kind: evtKind,
            properties: [
                "summary": "Debrief - Future Candidate",
                "at": .string(TodayFixtures.stamp(TodayFixtures.at("15:00", day: 5))),
                "endsAt": .string(TodayFixtures.stamp(TodayFixtures.at("15:30", day: 5))),
            ],
            version: 1
        )
        let preJosh = Record(
            id: "att-pre-josh",
            kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "target": .string("\(evtKind)/gcal-event-josh-debrief"),
                "phase": "pre",
                "status": "ready",
                "badge": "Prepped",
                "scheduledFor": .string(TodayFixtures.stamp(TodayFixtures.at("18:00", day: -1))),
                "title": "Prep · Debrief - Josh Liburdi - MTS, Defense",
                "summary": "Strong defense infra background; review scorecard notes.",
                "links": .array([
                    .object(["id": "ashby", "label": "Ashby Brief", "kind": "ashby", "url": "https://app.ashbyhq.com/interview-briefings/josh"])
                ]),
                "sections": .array([
                    .object(["id": "qs", "title": "Discussion prompts", "body": "- Discuss systems ownership", "copyable": true, "defaultOpen": true])
                ]),
            ],
            version: 1
        )
        let postJosh = Record(
            id: "att-post-josh",
            kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "target": .string("\(evtKind)/gcal-event-josh-debrief"),
                "phase": "post",
                "status": "running",
                "scheduledFor": .string(TodayFixtures.stamp(TodayFixtures.at("20:30", day: -1))),
                "title": "Follow-up · Debrief - Josh Liburdi - MTS, Defense",
            ],
            version: 1
        )
        let unloadedPast = Record(
            id: "att-unloaded-past",
            kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "target": .string("\(evtKind)/gcal-event-unloaded"),
                "phase": "post",
                "status": "waiting",
                "scheduledFor": .string(TodayFixtures.stamp(TodayFixtures.at("16:00", day: -4))),
                "title": "Follow-up · Debrief - Older Event",
            ],
            version: 1
        )
        let unloadedUpcoming = Record(
            id: "att-unloaded-upcoming",
            kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "target": .string("\(evtKind)/gcal-event-unloaded-upcoming"),
                "phase": "pre",
                "status": "queued",
                "scheduledFor": .string(TodayFixtures.stamp(TodayFixtures.at("16:00", day: 0))),
                "title": "Prep · Debrief - Upcoming Event",
            ],
            version: 1
        )
        state.windows.meetings.append(contentsOf: [yesterdayEvt, futureEvt])
        for rec in [preJosh, postJosh, unloadedPast, unloadedUpcoming] {
            state.linked.records[RecordFold.key(rec.kind, rec.id)] = rec
        }

        // Day.meeting(_:) resolves primary ID, full path, and normalized `also` aliases.
        let now = TodayFixtures.at("11:30")
        var day = Day(now: now, calendar: TodayFixtures.calendar)
        day.meetings = Meeting.merged(state.windows.meetings.compactMap(Meeting.init))
        // Keep distinct test meetings readable directly if merge left both.
        #expect(day.meeting("gcal-event-josh-debrief")?.title == "Debrief - Josh Liburdi - MTS, Defense")
        #expect(day.meeting("\(evtKind)/gcal-event-josh-debrief")?.id == "gcal-event-josh-debrief")
        var aliasMeeting = try #require(day.meeting("gcal-event-josh-debrief"))
        aliasMeeting.also = ["alt-series-josh", "\(evtKind)/alt-path-josh"]
        day.meetings = [aliasMeeting]
        #expect(day.meeting("alt-series-josh")?.id == "gcal-event-josh-debrief")
        #expect(day.meeting("\(evtKind)/alt-path-josh")?.id == "gcal-event-josh-debrief")
        #expect(day.meeting("alt-path-josh")?.id == "gcal-event-josh-debrief")

        let app = TodayFixtures.present(state, at: "11:30")
        // Yesterday meeting resolves to a real MeetingPage (never MissingPage) and states its date alongside `over`.
        guard case let .meeting(yesterdayPage) = app.page(.meeting("gcal-event-josh-debrief")) else {
            Issue.record("Expected yesterday meeting page to resolve instead of .missing")
            return
        }
        #expect(yesterdayPage.eyebrow.contains("over"))
        #expect(yesterdayPage.eyebrow.contains("18") || yesterdayPage.eyebrow.contains("Wed"))

        // Meeting inline context is built for yesterday and future meetings, while Today's timeline remains today-only.
        let joshCtx = try #require(app.island.meetingContexts["gcal-event-josh-debrief"])
        #expect(joshCtx.summary == "Strong defense infra background; review scorecard notes.")
        #expect(joshCtx.links.contains { $0.kind == .ashby })
        #expect(joshCtx.attachments.map(\.id).contains("att-pre-josh"))
        #expect(app.island.meetingContexts["gcal-event-future-debrief"] != nil)

        let timelineMeetingIDs: Set<String> = Set(
            app.island.now.timeline.compactMap { item in
                if case let .meeting(row) = item { return row.id }
                return nil
            }
        )
        #expect(!timelineMeetingIDs.contains("gcal-event-josh-debrief"))
        #expect(!timelineMeetingIDs.contains("gcal-event-future-debrief"))

        // Stale past waiting attachments (>6h) are excluded from Upcoming automations, while upcoming queued attachments remain.
        #expect(app.island.now.queuedAttachments.first { $0.id == "att-unloaded-past" } == nil)
        let decodedPast = try #require(app.island.attachments.first { $0.id == "att-unloaded-past" })
        #expect(decodedPast.path == "mneme.rxtx.dev/assistant/attachment/att-unloaded-past")
        let decodedUpcoming = try #require(app.island.now.queuedAttachments.first { $0.id == "att-unloaded-upcoming" })
        #expect(decodedUpcoming.path == "mneme.rxtx.dev/assistant/attachment/att-unloaded-upcoming")
    }
}
