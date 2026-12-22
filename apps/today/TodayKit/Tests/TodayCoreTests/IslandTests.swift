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

// The island's core (proposal 112): approvals and what the Moss page lists,
// the agent run's steps, the device calendar's events, a sync that is not
// healthy, and the Updates feed and projects in time order and by project.

// MARK: Harness

private func environment(_ clock: String) -> AppEnvironment {
    var environment = AppEnvironment.testing(clock: TestClock(now: TodayFixtures.at(clock)))
    environment.timeZone = TodayFixtures.zone
    return environment
}

/// The root at a moment of the invented day, with the kinds the island writes held by the repository.
private func load(_ harness: ControllerHarness<TodayApp>, _ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) async {
    let state = TodayFixtures.state(at: clock, edit: edit)
    var discovery = TodayFixtures.discovery
    for kind in [TodayKinds.rule, TodayKinds.memory] where !discovery.present.contains(kind) { discovery.present.append(kind) }
    await harness.deliver(.discovered(discovery))
    await harness.deliver(.records(.loaded(Array(state.linked.records.values), cursor: nil, queue: [])))
    await harness.deliver(
        .localRead(
            notes: state.notes, windows: state.windows, sources: state.sources, moss: nil, at: TodayFixtures.at(clock),
            today: CivilDay(year: 2026, month: 11, day: 19), zone: TodayFixtures.zone.identifier))
    await harness.deliver(.windowsRead(state.windows, requests: state.requests, stale: [], approvals: state.approvals, recent: state.recentRecords))
    await harness.deliver(.contactsRead(Array(state.contacts.values), asked: []))
    await harness.deliver(.permission(.on))
    harness.clearTrace()
}

private func writes(_ harness: ControllerHarness<TodayApp>) -> [LocalWrite] {
    harness.effects.compactMap { effect -> LocalWrite? in
        if case let .records(.enqueue(write)) = effect { return write }
        return nil
    }
}

private func approval(_ id: String = "ap1", state: String = "pending", version: Int = 2) -> Record {
    Record(
        id: id, kind: TodayKinds.approval,
        properties: [
            "thread": .string("\(TodayKinds.thread)/t1"), "agent": .string("core/agent/\(TodayKinds.assistant)"),
            "function": .string("substrate.reamde.dev/core/function/providers.substrate.reamde.dev%2Fslack%2Fpostmessage"),
            "tool": "post_message", "arguments": ["channel": "C1", "text": "Friday works."], "writes": ["substrate.reamde.dev/tasks/task"],
            "state": .string(state),
        ], version: version)
}

private func present(_ clock: String = "11:30", edit: (inout TodayApp.State) -> Void = { _ in }) -> TodayPresentation {
    TodayFixtures.present(TodayFixtures.state(at: clock, edit: edit), at: clock)
}

private func engine(_ clock: String = "11:30", edit: (inout TodayApp.State) -> Void = { _ in }) -> DayEngine {
    DayEngine(TodayPresenter.day(TodayFixtures.state(at: clock, edit: edit), now: TodayFixtures.at(clock), calendar: TodayFixtures.calendar))
}

// MARK: Task work cards

@Suite("Task work cards")
struct IslandTaskWorkCardTests {
    @Test func requestedDayBringsBackAnOlderSuggestionWithoutChangingItsDeadline() throws {
        var day = engine().day
        var task = try #require(day.tasks.first(where: { $0.isOpen }))
        task.id = "older-request"
        task.status = .proposed
        task.originAt = day.now.addingTimeInterval(-5 * 86400)
        task.dueAt = nil
        task.dueDay = nil
        task.flag = nil
        task.urgent = false
        task.notBefore = nil
        day.tasks.append(task)
        let record = Record(
            id: "work-\(task.id)", kind: TodayKinds.attachmentCandidates[0],
            properties: [
                "target": .string(task.path), "phase": "live", "status": "ready", "badge": "Ready",
                "summary": "A review was requested today.", "requestedDay": .string(day.today.description),
            ], version: 1)
        let card = try #require(ContextAttachment(record))
        #expect(card.requestedDay == day.today)
        day.attachments = [card]
        let model = DayEngine(day)
        let items = model.island(pane: model.pane, runs: []).now.needsYou
        #expect(items.contains { $0.recordPath == task.path && $0.subtitle.contains("requested today") })
        #expect(day.tasks.last?.dueDay == nil)
    }

    @Test func waitingIncludesProposedWorkWithAnExactDependency() throws {
        var day = engine().day
        let index = try #require(day.tasks.firstIndex(where: { $0.isOpen }))
        day.tasks[index].status = .proposed
        day.tasks[index].originAt = day.now
        let task = day.tasks[index]
        func waiting(_ id: String) -> Bool {
            day.attachments = [
                ContextAttachment(id: id, target: task.path, phase: .live, status: .ready, badge: "Waiting", title: "Approval")
            ]
            let model = DayEngine(day)
            let island = model.island(pane: model.pane, runs: [])
            if id == "work-\(task.id)" {
                #expect(!island.now.needsYou.contains { $0.recordPath == task.path })
            }
            return island.waitingTaskIDs.contains(task.id)
        }
        #expect(!waiting("work-unrelated"))
        #expect(waiting("work-\(task.id)"))
    }

    @Test func agentBriefRequiresAnOpenReachableTaskAndAnApprovalGatedTool() throws {
        var day = engine().day
        var task = try #require(day.tasks.first(where: { $0.isOpen }))
        day.attachments = []
        day.suggestions = []
        day.reachable = true
        day.discovery.t3Start = true
        day.discovery.actionFunctions = [TodayKinds.t3Start: .init(id: TodayKinds.t3Start, effect: "external")]
        func context() -> TaskInlineContext {
            DayEngine(day).taskInlineContext(for: task, sessions: [])
        }

        #expect(context().agentBrief == nil)
        day.discovery.actionFunctions?[TodayKinds.t3Start]?.approval = "required"
        let brief = try #require(context().agentBrief)
        #expect(brief.contains(task.name))
        #expect(brief.contains("configured T3 project"))
        #expect(!context().actions.contains { $0.kind == .t3start })
        #expect(context().mossThreadAction?.label == "Moss thread")
        #expect(context().threadOffers.isEmpty)

        let explicit = ContextAttachment.Action(
            id: "explicit-start", kind: .t3start, label: "Start configured work", payload: ["project": "example"])
        day.attachments = [
            .init(id: "prepared", target: task.path, phase: .brief, status: .ready, title: "Prepared action", actions: [explicit])
        ]
        #expect(context().agentBrief == nil)
        #expect(context().actions.contains { $0.id == explicit.id })
        day.attachments = []

        let closure = Record(
            id: "close-task", kind: TodayKinds.patchRequest,
            properties: ["target": .string(task.path), "diff": ["properties": ["status": "done"]]], version: 1)
        day.suggestions = [try #require(Suggestion(closure))]
        #expect(context().agentBrief == nil)
        day.suggestions = []

        day.reachable = false
        #expect(context().agentBrief == nil)
        day.reachable = true
        task.status = .proposed
        #expect(context().agentBrief == nil)
        task.status = .done
        #expect(context().agentBrief == nil)
    }

    @Test func preparedWorkDoesNotReplaceTheTaskConversation() throws {
        var day = engine().day
        let task = try #require(day.tasks.first(where: { $0.isOpen }))
        let prepared = ContextAttachment.Action(id: "work-reply", kind: .mnemechat, label: "Draft reply", prompt: "Draft a response")
        day.attachments = [
            .init(id: "work-\(task.id)", target: task.path, phase: .live, status: .ready, title: "Ready", actions: [prepared])
        ]
        let context = DayEngine(day).taskInlineContext(for: task, sessions: [])
        #expect(context.actions.contains(prepared))
        #expect(context.mossThreadAction?.label == "Moss thread")
        #expect(context.actions.filter(TaskInlineContext.isMossThreadAction).count == 1)
    }

    @Test func nestedWorkRequiresAnOpenPRAndExactRepositoryOrRecord() throws {
        let day = engine().day
        var task = try #require(day.tasks.first(where: { $0.isOpen }))
        let url = "https://github.com/lantern/store/pull/19"
        let path = "providers.substrate.reamde.dev/github/pullrequest/store-19"
        task.artifacts = [path]
        let project: [ProjectBrief.LinkedPR] = [
            .init(number: 19, title: "Other repo", url: "https://github.com/lantern/other/pull/19"),
            .init(number: 19, title: "Receipt totals", url: url, state: "open", path: path),
        ]
        var work = ContextAttachment(id: "work-\(task.id)", target: task.path, phase: .live, title: task.name)
        func prs() -> [ContextAttachment.Link] {
            DayEngine.linkedOpenPRs(task: task, work: work, taskKeys: [], projectPRs: project)
        }
        #expect(prs().map(\.url) == [url])
        work.links = [
            .init(id: "closed", label: "Settled", kind: .pr, url: url, record: path, subtitle: "Merged"),
            .init(id: "unknown", label: "Unknown", kind: .pr, url: "https://github.com/lantern/store/pull/20"),
        ]
        #expect(prs().isEmpty)
        work.links[0].subtitle = "Open"
        work.links.append(.init(id: "again", label: "Another copy", kind: .pr, url: url + "/files", subtitle: "Open"))
        #expect(prs().map(\.url) == [url])
    }

    @Test func explicitSessionLinkOutranksAnUnrelatedURLSuffixOrIDInTheDescription() throws {
        let day = engine().day
        var task = try #require(day.tasks.first(where: { $0.isOpen }))
        task.details = "Ask the team about the receipt."
        func session(_ id: String, boundTo path: String?) throws -> AgentSession {
            var props: [String: JSONValue] = ["tool": "t3", "state": "running", "links": [.string("https://example.com/unrelated/" + task.id)]]
            if let path { props["task"] = .string(path) }
            return try #require(AgentSession(Record(id: id, kind: TodayKinds.session, properties: props, version: 1)))
        }
        let other = try session("receipt", boundTo: nil)
        let linked = try session("checkout", boundTo: task.path)
        let context = DayEngine(day).taskInlineContext(for: task, sessions: [other, linked])
        #expect(context.sessions.map(\.id) == ["checkout"])
        #expect(DayEngine(day).taskInlineContext(for: task, sessions: [other]).sessions.isEmpty)
        #expect(try JSONDecoder().decode(TaskInlineContext.self, from: JSONEncoder().encode(context)) == context)
    }

    @Test func readyLiveWorkCardLeadsTaskContextAndReplacesGenericActions() throws {
        var day = engine().day
        let task = try #require(day.tasks.first(where: { $0.isOpen }))
        day.discovery.actionFunctions = [TodayKinds.t3Start: .init(id: TodayKinds.t3Start, approval: "required")]
        day.reachable = true
        let card = ContextAttachment(
            id: "work-\(task.id)", target: task.path, phase: .live, status: .ready, badge: "Ready", title: "Current work",
            summary: "Current verified context",
            links: [
                .init(id: "pr", label: "PR #42", kind: .pr, url: "https://example.test/pull/42")
            ], sections: [.init(id: "work-next", title: "Next", body: "Review the change", defaultOpen: true)],
            actions: [.init(id: "open-pr", kind: .openurl, label: "Open PR", url: "https://example.test/pull/42")])
        let stale = ContextAttachment(
            id: "old-prep", target: task.path, phase: .pre, status: .ready, badge: "Old prep", title: "Old prep",
            summary: "Stale context", links: [.init(id: "old", label: "Old title", kind: .pr, url: "https://example.test/pull/42")],
            sections: [.init(id: "old-next", title: "Old next", body: "Already addressed")],
            actions: [.init(id: "stale-reply", kind: .draftreply, label: "Reply")])
        day.attachments = [stale, card]
        let context = DayEngine(day).taskInlineContext(for: task, sessions: [])

        #expect(context.attachments.first?.id == card.id)
        #expect(context.summary == "Current verified context" && context.badge == "Ready")
        #expect(context.sections.contains { $0.id == "work-next" })
        #expect(context.links.filter { $0.url == "https://example.test/pull/42" }.count == 1)
        #expect(!context.sections.contains { $0.id == "old-next" })
        #expect(context.prep == nil)
        #expect(context.agentBrief?.contains("Review the change") == true)
        var proposal = task
        proposal.status = .proposed
        #expect(DayEngine(day).taskInlineContext(for: proposal, sessions: []).agentBrief?.contains(task.path) == true)
        #expect(!context.actions.contains { [.t3start, .t3send, .draftreply].contains($0.kind) })
        #expect(context.actions.contains { $0.kind == .openurl && $0.id == "open-pr" })
        #expect(context.actions.contains { $0.kind == .mnemechat }, "manual assistant access remains available")

        var waitingDay = day
        waitingDay.attachments = [
            stale,
            ContextAttachment(
                id: "work-\(task.id)", target: task.path, phase: .live, status: .waiting, badge: "Check source", title: "Source check",
                summary: "Verify the source"),
        ]
        let waiting = DayEngine(waitingDay).taskInlineContext(for: task, sessions: [])
        #expect(waiting.summary == "Verify the source" && waiting.badge == "Check source")
        #expect(!waiting.actions.contains { [.t3start, .t3send, .draftreply].contains($0.kind) })
        #expect(waiting.agentBrief == nil)

        var resolvedCard = card
        resolvedCard.badge = "Resolved"
        waitingDay.attachments = [resolvedCard]
        #expect(DayEngine(waitingDay).taskInlineContext(for: task, sessions: []).agentBrief == nil)

    }
}

// MARK: Approvals

@Suite("Approvals, rules and memory")
struct IslandApprovalTests {
    @Test func anApprovalRecordIsReadAndOnlyAPendingOneWaitsForTheOwner() throws {
        let item = try #require(ApprovalItem(approval()))
        #expect(item.tool == "post_message" && item.thread == "t1" && item.isPending && item.version == 2)
        #expect(item.writes == ["substrate.reamde.dev/tasks/task"] && item.arguments?["channel"]?.text == "C1")
        #expect(ApprovalItem(Record(id: "x", kind: TodayKinds.approval, properties: [:], version: 1)) == nil, "a call that names no tool is not drawn")
        let app = present { state in
            state.approvals = [approval("ap1"), approval("ap2", state: "approved")]
        }
        // The one that was decided is the engine's, not the owner's.
        let calls = app.island.moss.approvals.filter { if case .toolCall = $0 { true } else { false } }
        #expect(calls.count == 1 && app.island.now.approvals.contains { $0.id == "approval:ap1" })
        let first = try #require(calls.first)
        guard case let .toolCall(id, version, tool, callable, agentName, summary, writes, _, approve, deny) = first else { return }
        #expect(id == "ap1" && version == 2 && tool == "post_message" && agentName == "Moss" && writes.count == 1)
        #expect(callable == "providers.substrate.reamde.dev%2Fslack%2Fpostmessage")
        #expect(summary == "channel: C1, text: Friday works.")
        #expect(approve.command == .decideApproval(id: "ap1", approve: true) && deny.command == .decideApproval(id: "ap1", approve: false))
        #expect(app.island.moss.pendingCount >= 1)
    }

    @Test(arguments: [true, false]) func theOwnersAnswerPatchesTheApprovalOnTheVersionShownAndHidesItAtOnce(approve: Bool) async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30") { $0.approvals = [approval()] }
        #expect(await harness.presentation.island.moss.approvals.count >= 1)
        await harness.send(.decideApproval(id: "ap1", approve: approve))
        let entry = try #require(writes(harness).flatMap(\.entries).first)
        #expect(entry.kind == TodayKinds.approval && entry.recordID == "ap1" && entry.baseVersion == 2)
        #expect(entry.properties?["state"]?.text == (approve ? "approved" : "denied"))
        // Hidden until the next read, though the repository does not hold the approval's kind among the linked ones.
        #expect(await harness.state.decidedApprovals == ["ap1"])
        let after = await harness.presentation.island.moss.approvals.filter { if case .toolCall = $0 { true } else { false } }
        #expect(after.isEmpty)
        // Asked twice, it is written once.
        await harness.send(.decideApproval(id: "ap1", approve: approve))
        #expect(writes(harness).flatMap(\.entries).count == 1)
        // A fresh read of what waits clears what was decided here.
        await harness.deliver(.windowsRead(Windows(), requests: [], stale: [], approvals: [approval("ap3")]))
        let kept = await harness.state
        #expect(kept.decidedApprovals.isEmpty && kept.approvals.map(\.id) == ["ap3"])
    }

    @Test func aRuleAndAMemoryAreTurnedOnAndOffOnTheVersionShown() async throws {
        let rule = Record(
            id: "r1", kind: TodayKinds.rule,
            properties: ["text": "Hold mail from the bank", "scope": "sender", "match": "bank.example", "effect": "hold", "enabled": true],
            version: 4)
        let memory = Record(id: "m1", kind: TodayKinds.memory, properties: ["text": "Prefers mornings", "active": true, "source": "agent"], version: 7)
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30") { state in
            for record in [rule, memory] { state.linked.records[RecordFold.key(record.kind, record.id)] = record }
        }
        let moss = await harness.presentation.island.moss
        #expect(moss.rules.map(\.id) == ["r1"] && moss.rules[0].scope == "Sender" && moss.rules[0].effect == "Hold" && moss.rules[0].enabled)
        #expect(moss.memories.map(\.id) == ["m1"] && moss.memories[0].source == "Moss" && moss.memories[0].active)
        await harness.send(.toggleRule("r1"))
        await harness.send(.toggleMemory("m1"))
        let entries = writes(harness).flatMap(\.entries)
        #expect(entries.count == 2)
        #expect(entries[0].kind == TodayKinds.rule && entries[0].properties?["enabled"] == .bool(false) && entries[0].baseVersion == 4)
        #expect(entries[1].kind == TodayKinds.memory && entries[1].properties?["active"] == .bool(false) && entries[1].baseVersion == 7)
        #expect(moss.rules[0].toggle.command == .toggleRule("r1") && moss.memories[0].toggle.command == .toggleMemory("m1"))
    }

    @Test func aTaskAddedInAProjectIsInThatProject() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        let project = try #require(await harness.presentation.island.taskProjects.first { $0.id != TodayKinds.unfiled }).id
        await harness.send(.addTaskInProject(title: "  call the bank ", listID: project))
        await harness.send(.addTaskInProject(title: "No project here", listID: nil))
        await harness.send(.addTaskInProject(title: "Nothing there", listID: OpenTasksPage.noProject))
        let created = writes(harness).flatMap(\.entries).filter { $0.kind == TodayKinds.task }
        #expect(created.count == 3)
        #expect(created[0].properties?["name"]?.text == "Call the bank" && created[0].properties?["list"]?.text == "\(TodayKinds.list)/\(project)")
        #expect(created[1].properties?["list"] == nil && created[2].properties?["list"] == nil)
    }

    @Test func aChangeTheAssistantSuggestsIsAcceptedOnTheVersionShown() async throws {
        let request = Record(
            id: "close-1", kind: TodayKinds.patchRequest,
            properties: [
                "target": .string("\(TodayKinds.task)/t-keys"), "decision": "proposed", "diff": ["properties": ["status": "done"]], "rationale": "Reviewed.",
            ], version: 3)
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:40"), performsEffects: false)
        await load(harness, "08:40") { $0.requests.append(request) }
        let island = await harness.presentation.island
        guard
            case let .patch(id, version, target, _, summary, rationale, isClosure, accept, _)? = island.moss.approvals.first(where: { $0.id == "patch:close-1" }
            )
        else {
            Issue.record("the closure is not listed")
            return
        }
        #expect(id == "close-1" && version == 3 && target == "\(TodayKinds.task)/t-keys" && summary == "Mark done" && rationale == "Reviewed." && isClosure)
        #expect(island.now.approvals.contains { $0.id == "patch:close-1" }, "a closure needs the owner now")
        await harness.send(.decideRequest(id: "close-1", version: 2, accept: true))
        #expect(writes(harness).flatMap(\.entries).isEmpty, "another version than the one shown is not decided")
        await harness.send(try #require(accept.command))
        let entry = try #require(writes(harness).flatMap(\.entries).first)
        #expect(entry.kind == TodayKinds.patchRequest && entry.properties?["decision"]?.text == "accepted" && entry.baseVersion == 3)
    }

    @Test func theMossPageCountsOnlyApprovalsAndExternalSessionsLiveOnIsland() throws {
        let app = present { state in
            TodayFixtures.starts(&state)
            state.approvals = [approval()]
        }
        let engine = engine { TodayFixtures.starts(&$0) }
        #expect(app.island.sessions.map(\.id).sorted() == engine.sessions.map(\.id).sorted())
        #expect(app.island.moss.sessions.isEmpty)
        #expect(app.island.now.sessions.map(\.id) == engine.sessionsBlocking.map(\.id))
        #expect(app.island.moss.pendingCount == app.island.moss.approvals.count)
        #expect(!app.island.moss.runs.isEmpty || app.runs.isEmpty)
        // The palette can jump to each approval and session.
        #expect(app.island.commands.contains { $0.kind == .approval && $0.id == "approval:ap1" })
        #expect(app.island.commands.filter { $0.kind == .session }.count == app.island.sessions.count)
    }

    @Test func finishedUnseenT3SessionsNeverBlockNeedsYouAndSettleWritesSettledAt() async throws {
        let finishedT3 = Record(
            id: "arakasa-mcp:d21b4faa-1b05-4fa5-ac6b-fbbd08c06fcf",
            kind: TodayKinds.session,
            properties: [
                "name": "Substrate request 01m900kxkbe5abwhkyw440dx07",
                "tool": "t3",
                "host": "arakasa",
                "project": "geoah/substrate",
                "state": "finished",
                "at": "2026-11-19T11:25:00Z",
                "visitedAt": "2026-11-19T11:20:00Z",
                "lastLine": "T3 launch verified",
                "url": "https://app.t3.codes/threads/example/launch",
            ],
            version: 1
        )
        let waitingSession = Record(
            id: "wait-1",
            kind: TodayKinds.session,
            properties: [
                "name": "Auth check",
                "tool": "t3",
                "host": "arakasa",
                "project": "geoah/substrate",
                "state": "waiting",
                "at": "2026-11-19T11:28:00Z",
                "question": "Should I apply migration 0034?",
                "url": "https://app.t3.codes/threads/example/wait",
            ],
            version: 4
        )
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30") { state in
            state.approvals = [approval()]
            for record in [finishedT3, waitingSession] {
                state.linked.records[RecordFold.key(record.kind, record.id)] = record
            }
        }
        let now = await harness.presentation.island.now
        #expect(now.sessions.map(\.id) == ["wait-1"], "completed sessions never surface as blockers")
        #expect(!now.needsYou.contains { $0.id == "session:\(finishedT3.id)" })
        #expect(
            !now.topNext.contains {
                if case let .session(s) = $0.row.body { s.id == finishedT3.id } else { false }
            })

        let sessionItem = try #require(now.needsYou.first { $0.id == "session:wait-1" })
        #expect(sessionItem.kind == .waitingSession)
        #expect(sessionItem.recordPath == "\(TodayKinds.session)/wait-1")
        #expect(sessionItem.subtitle.contains("Should I apply migration 0034?"))
        let primary = try #require(sessionItem.primaryAction)
        #expect(primary.iconOnly && primary.glyph == .done)
        #expect(sessionItem.secondaryAction == nil)
        let settleCommand = try #require(primary.command)
        #expect(settleCommand == .settleSession(id: "wait-1"))

        await harness.send(settleCommand)
        let entry = try #require(writes(harness).flatMap(\.entries).first { $0.kind == TodayKinds.session && $0.recordID == "wait-1" })
        #expect(entry.guarded)
        #expect(entry.properties?["settledAt"] != nil && entry.properties?["visitedAt"] != nil)
        #expect(await harness.presentation.island.now.sessions.isEmpty)
        #expect(!(await harness.presentation.island.now.needsYou.contains { $0.id == "session:wait-1" }))

        // Urgent tasks never duplicate into topNext action items, and every Needs You row names a record path.
        let urgentIDs = Set(now.urgentTasks.map(\.id))
        let actionTaskIDs = Set(
            now.needsYou.compactMap { item -> String? in
                item.kind == .actionTask && item.id.hasPrefix("next:") ? String(item.id.dropFirst("next:".count)) : nil
            })
        #expect(urgentIDs.isDisjoint(with: actionTaskIDs))
        #expect(now.needsYou.allSatisfy { $0.recordPath != nil })
    }
}

// MARK: Steps

@Suite("An agent run's steps")
struct IslandStepTests {
    @Test func theStreamNamesEachToolCallAndItsEnd() throws {
        let started = Assistant.parse(
            #"{"kind":"toolStarted","id":"c1","tool":"query","callable":"substrate.reamde.dev/core/function/query","args":"{\"query\":\"mail\",\"limit\":5}","startedAt":"2026-11-19T11:30:00Z"}"#
        )
        #expect(
            started
                == .toolStarted(
                    id: "c1", tool: "query", callable: "substrate.reamde.dev/core/function/query", argsSummary: "limit: 5, query: mail",
                    startedAt: Timestamp.parse("2026-11-19T11:30:00Z")))
        let long = String(repeating: "word ", count: 120)
        guard
            case let .toolFinished(id, tool, ok, preview, finished)? = Assistant.parse(
                #"{"kind":"toolFinished","id":"c1","tool":"query","ok":false,"output":"\#(long)","finishedAt":"2026-11-19T11:30:02Z"}"#)
        else {
            Issue.record("a finished call is read")
            return
        }
        #expect(id == "c1" && tool == "query" && !ok && finished != nil)
        let text = try #require(preview)
        #expect(text.count <= 221 && text.hasSuffix("…") && !text.contains("  "))
        // Arguments said short, however they came.
        let many = (0 ..< 30).map { "\"key\($0)\":\"value number \($0)\"" }.joined(separator: ",")
        let summary = try #require(Assistant.summary(ofArguments: .string("{\(many)}")))
        #expect(summary.count <= 141 && summary.hasSuffix("…") && summary.hasPrefix("key0: value number 0"))
        #expect(Assistant.summary(ofArguments: .string("plain words")) == "plain words" && Assistant.summary(ofArguments: nil) == nil)
        // One with neither a name nor an id is still a step, and a finish of one is nothing.
        #expect(Assistant.parse(#"{"kind":"toolStarted"}"#) == .step && Assistant.parse(#"{"kind":"toolFinished"}"#) == nil)
    }

    @Test func theRootKeepsTheStepsOfARunAndPresentsThem() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        let exchange = Exchange(
            id: "run1", subject: .day, scope: "day:run1", question: "Prep the day", at: TodayFixtures.at("11:30"), actionTitle: "Prep")
        await harness.deliver(.asked(exchange, message: "Prep the day", context: []))
        await harness.deliver(.answer("run1", .delta("Looking at the day.")))
        let began = TodayFixtures.at("11:30")
        await harness.deliver(.answer("run1", .toolStarted(id: "c1", tool: "query", callable: nil, argsSummary: "query: mail", startedAt: began)))
        // A replay of the same start is one step.
        await harness.deliver(.answer("run1", .toolStarted(id: "c1", tool: "query", callable: "x/y", argsSummary: "query: mail", startedAt: began)))
        await harness.deliver(.answer("run1", .toolStarted(id: "c2", tool: "post", callable: nil, argsSummary: nil, startedAt: nil)))
        await harness.deliver(
            .answer("run1", .toolFinished(id: "c1", tool: "query", ok: true, outputPreview: "3 messages", finishedAt: began.addingTimeInterval(2))))
        await harness.deliver(.answer("run1", .delta("Done reading.")))
        let state = await harness.state
        let kept = try #require(state.exchanges.first)
        #expect(kept.text == "Looking at the day.\n\nDone reading.", "a step ends the paragraph the assistant was writing")
        #expect(kept.steps.map(\.id) == ["c1", "c2"])
        #expect(kept.steps[0].ok == true && kept.steps[0].outputPreview == "3 messages" && kept.steps[0].callable == "x/y" && kept.steps[0].duration == 2)
        #expect(kept.steps[1].isRunning)
        let run = try #require(await harness.presentation.runs.first { $0.id == "run1" })
        #expect(run.steps == kept.steps)
        let moss = await harness.presentation.island.moss
        #expect(moss.runs.first { $0.id == "run1" }?.steps.count == 2)
        // A finish whose start was missed is a step of its own.
        await harness.deliver(.answer("run1", .toolFinished(id: "c9", tool: "late", ok: false, outputPreview: nil, finishedAt: nil)))
        let last = await harness.state.exchanges.first?.steps.last
        #expect(last?.id == "c9" && last?.ok == false)
    }

    @Test func whatAnEarlierBuildKeptHasNoSteps() throws {
        let exchange = Exchange(id: "e1", subject: .day, question: "Q", at: TodayFixtures.at("11:30"), actionTitle: "Prep")
        var json = try #require(JSONSerialization.jsonObject(with: JSONEncoder().encode(exchange)) as? [String: Any])
        json["steps"] = nil
        let old = try JSONDecoder().decode(Exchange.self, from: JSONSerialization.data(withJSONObject: json))
        #expect(old.steps.isEmpty && old.id == "e1")
        // The same for a run as the pane drew it, and for a meeting's overlaps.
        let app = present { $0.exchanges = [exchange] }
        let drawn = try #require(app.runs.first)
        var run = try #require(JSONSerialization.jsonObject(with: JSONEncoder().encode(drawn)) as? [String: Any])
        run["steps"] = nil
        #expect(try JSONDecoder().decode(AgentRunPresentation.self, from: JSONSerialization.data(withJSONObject: run)).steps.isEmpty)
        let line = try #require(app.pane.items.compactMap { if case let .meeting(m) = $0 { m } else { nil } }.first)
        var meeting = try #require(JSONSerialization.jsonObject(with: JSONEncoder().encode(line)) as? [String: Any])
        meeting["overlapsWith"] = nil
        #expect(try JSONDecoder().decode(MeetingRow.self, from: JSONSerialization.data(withJSONObject: meeting)).overlapsWith.isEmpty)
        // And for the whole presentation without the island.
        var whole = try #require(JSONSerialization.jsonObject(with: JSONEncoder().encode(app)) as? [String: Any])
        whole["island"] = nil
        whole["runs"] = nil
        #expect(try JSONDecoder().decode(TodayPresentation.self, from: JSONSerialization.data(withJSONObject: whole)).island == IslandPresentation())
    }
}

// MARK: Sources

private func answering(_ status: String) -> StubTransport {
    let stub = StubTransport()
    stub.on("GET", "/api/v1/sync/status", json: status)
    return stub
}

@Suite("Sources, the device calendar and what just came in")
struct IslandSourceTests {
    private func client(_ stub: StubTransport) throws -> SubstrateClient {
        SubstrateClient(server: try #require(TodayFixtures.server), token: "t", transport: stub)
    }

    @Test func aSourceThatIsFailingOrThrottledIsStaleWhereverItsStatusIsSpelled() async throws {
        let stub = answering(
            """
            {"items":[
             {"kind":"a/slack/account","properties":{"name":"Slack","status":"erroring"}},
             {"kind":"a/google/account","properties":{"name":"Google","health":"Throttled"}},
             {"kind":"a/github/account","properties":{"name":"GitHub","tokenStatus":"FAILING"}},
             {"kind":"a/linear/account","properties":{"name":"Linear","state":"stale"}},
             {"kind":"a/notion/account","properties":{"name":"Notion","status":"ok","health":"healthy","tokenStatus":"valid"}}
            ]}
            """)
        let stale = await TodayReads.stale(try client(stub))
        #expect(stale.map(\.name) == ["Slack", "Google", "GitHub", "Linear"])
        #expect(await TodayReads.stale(try client(answering("not json"))).isEmpty)
    }

    @Test func approvalsAreReadTolerantly() async throws {
        let page =
            #"{"records":[{"id":"ap1","kind":"\#(TodayKinds.approval)","properties":{"tool":"x","state":"pending"},"version":1}],"cursor":null,"head":1,"generation":"g"}"#
        let ok = StubTransport()
        ok.on("GET", "/api/v1/records", json: page)
        #expect(await TodayReads.approvals(try client(ok)).map(\.id) == ["ap1"])
        let query = try #require(ok.sent("GET", "/api/v1/records").first?.url?.absoluteString.removingPercentEncoding)
        #expect(query.contains("\"state\":{\"eq\":\"pending\"}") && query.contains("first=100"))
        let refused = StubTransport()
        refused.on("GET", "/api/v1/records", status: 403, json: #"{"error":{"code":"forbidden","message":"No."}}"#)
        #expect(await TodayReads.approvals(try client(refused)).isEmpty)
        #expect(await TodayReads.approvals(try client(StubTransport())).isEmpty)
    }

    @Test func recentSourceRecordsAreNewestFirstWithinThreeDaysAndAtMostTwentyFive() async throws {
        let now = TodayFixtures.at("11:30")
        func record(_ id: String, kind: String, hoursAgo: Double) -> String {
            let stamp = TodayFixtures.stamp(now.addingTimeInterval(-hoursAgo * 3600))
            return #"{"id":"\#(id)","kind":"\#(kind)","properties":{"title":"\#(id)"},"version":1,"createdAt":"\#(stamp)","updatedAt":"\#(stamp)"}"#
        }
        let rows =
            (0 ..< 30).map { record("pr\($0)", kind: "providers.substrate.reamde.dev/github/pullrequest", hoursAgo: Double($0)) }
            + [record("old", kind: "providers.substrate.reamde.dev/github/pullrequest", hoursAgo: 100)]
        let stub = StubTransport()
        stub.on("GET", "/api/v1/records", json: #"{"records":[\#(rows.joined(separator: ","))],"cursor":null,"head":1,"generation":"g"}"#)
        let found = await TodayReads.recentSourceRecords(try client(stub), now: now)
        #expect(found.count == 25 && found.first?.id == "pr0" && !found.contains { $0.id == "old" })
        #expect(found.map(\.updatedDate) == found.map(\.updatedDate).sorted(by: >))
        #expect(await TodayReads.recentSourceRecords(try client(StubTransport()), now: now).isEmpty)
    }

    @Test func aDeviceCalendarEventIsAMeeting() throws {
        func event(_ id: String, _ title: String, _ more: [String: JSONValue] = [:]) -> Record {
            var properties: [String: JSONValue] = [
                "eventTitle": .string(title), "startDate": .string(TodayFixtures.stamp(TodayFixtures.at("15:00"))),
                "endDate": .string(TodayFixtures.stamp(TodayFixtures.at("15:30"))), "isAllDay": false,
                "attendees": [
                    ["name": "Me", "url": "mailto:me@corp.example", "isCurrentUser": true, "participantStatus": "accepted"],
                    ["name": "Ana Lima", "url": "mailto:ana@other.example", "isCurrentUser": false, "participantStatus": "accepted"],
                    ["name": "Room 4", "url": "mailto:room4@corp.example", "participantType": "room"],
                ],
            ]
            for (key, value) in more { properties[key] = value }
            return Record(id: id, kind: TodayKinds.appleEvent, properties: properties, version: 1)
        }
        let meeting = try #require(Meeting(event("apple-1", "Design review")))
        #expect(meeting.title == "Design review" && meeting.kind == TodayKinds.appleEvent)
        #expect(meeting.start == TodayFixtures.at("15:00") && meeting.end == TodayFixtures.at("15:30"))
        #expect(meeting.people.map(\.name) == ["Ana Lima"] && meeting.people.first?.email == "ana@other.example" && meeting.external && meeting.count == 3)
        #expect(Meeting(event("apple-2", "Holiday", ["isAllDay": true])) == nil)
        #expect(
            Meeting(
                Record(
                    id: "apple-3", kind: TodayKinds.appleEvent,
                    properties: [
                        "startDate": .string(TodayFixtures.stamp(TodayFixtures.at("15:00"))),
                        "endDate": .string(TodayFixtures.stamp(TodayFixtures.at("15:30"))),
                    ], version: 1))?.title == "Untitled event")
        var declined = event("apple-4", "Declined")
        declined.properties["attendees"] = [["name": "Me", "isCurrentUser": true, "participantStatus": "declined"]]
        #expect(Meeting(declined) == nil)
        // The same event on Google and on the device is one meeting.
        let google = Record(
            id: "g1", kind: TodayFixtures.eventKind,
            properties: [
                "title": "Design review", "at": .string(TodayFixtures.stamp(TodayFixtures.at("15:00"))),
                "endsAt": .string(TodayFixtures.stamp(TodayFixtures.at("15:30"))),
            ], version: 1)
        let merged = Meeting.merged([try #require(Meeting(google)), meeting])
        #expect(merged.count == 1 && merged[0].also.count == 1)
    }

    @Test func theWindowReadAddsTheDeviceCalendarOnlyWhereTheRepositoryHoldsIt() async throws {
        let start = TodayFixtures.stamp(TodayFixtures.at("15:00"))
        let end = TodayFixtures.stamp(TodayFixtures.at("15:30"))
        let page =
            #"{"records":[{"id":"apple-1","kind":"\#(TodayKinds.appleEvent)","properties":{"eventTitle":"Dentist","startDate":"\#(start)","endDate":"\#(end)"},"version":1}],"cursor":null,"head":1,"generation":"g"}"#
        let stub = StubTransport()
        stub.on("GET", "/api/v1/records", json: page)
        let client = try client(stub)
        var discovery = TodayCore.Discovery()
        discovery.appleEvents = true
        let windows = try await TodayReads.windows(client, discovery: discovery, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar)
        #expect(windows.meetings.map(\.id) == ["apple-1"])
        let asked = try #require(stub.sent("GET", "/api/v1/records").first?.url?.absoluteString.removingPercentEncoding)
        #expect(asked.contains("startDate") && asked.contains("orderBy=startDate") && asked.contains(TodayKinds.appleEvent))
        // Not held: nothing is asked.
        let none = StubTransport()
        none.on("GET", "/api/v1/records", json: page)
        discovery.appleEvents = false
        let empty = try await TodayReads.windows(try self.client(none), discovery: discovery, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar)
        #expect(empty.meetings.isEmpty && none.sent("GET", "/api/v1/records").isEmpty)
    }

    @Test func theKindsOfAnEarlierBuildAreAskedAgainForTheDeviceCalendar() throws {
        let kept = try JSONDecoder().decode(
            TodayCore.Discovery.self,
            from: Data(#"{"present":[],"series":[],"calendars":[],"taskMoves":true,"listPriority":true,"known":[],"at":0}"#.utf8))
        #expect(kept.appleEvents == nil)
        var fresh = kept
        fresh.known = TodayKinds.linkable
        fresh.at = Date()
        fresh.taskParent = true
        fresh.correctionReason = true
        fresh.correctionWaiting = true
        #expect(fresh.stale(at: Date()))
        fresh.appleEvents = true
        fresh.sessionList = true
        fresh.memoryRelations = false
        fresh.prepBriefKind = ""
        fresh.projectBriefKind = ""
        fresh.attachmentKind = ""
        fresh.playbookKind = ""
        fresh.scheduledActions = false
        fresh.githubSubmitReview = false
        fresh.t3Start = false
        fresh.t3Send = false
        fresh.actionFunctions = [:]
        #expect(fresh.stale(at: Date()) && fresh.investigator == nil)
        fresh.investigator = false
        #expect(fresh.stale(at: Date()) && fresh.sandbox == nil)
        fresh.sandbox = false
        #expect(fresh.stale(at: Date()) && fresh.workspaceTarget == nil)
        fresh.workspaceTarget = ""
        #expect(!fresh.stale(at: Date()))
        var upgrading = fresh
        upgrading.present = [TodayKinds.session]
        upgrading.sessionList = false
        let discoveredAt = Date()
        upgrading.at = discoveredAt
        #expect(!upgrading.stale(at: discoveredAt.addingTimeInterval(10)))
        #expect(upgrading.stale(at: discoveredAt.addingTimeInterval(90)))
        upgrading.sessionList = true
        #expect(!upgrading.stale(at: discoveredAt.addingTimeInterval(90)))
        #expect(
            TodayKinds.linkable.contains(TodayKinds.rule) && TodayKinds.linkable.contains(TodayKinds.memory)
                && TodayKinds.linkable.contains(TodayKinds.instruction))
    }

    @Test func aRecordASourceDeliveredDoesNotPolluteUpdatesAndRecentEntriesFilterNoise() throws {
        let at = TodayFixtures.at("10:00")
        let stamp = TodayFixtures.stamp(at)
        let fresh = Record(
            id: "pr-1", kind: "providers.substrate.reamde.dev/github/pullrequest", properties: ["title": "Fix the flaky upload test"], version: 1,
            createdAt: stamp, updatedAt: stamp)
        let mail = Record(
            id: "mail-1", kind: "providers.substrate.reamde.dev/google/gmailmessage", properties: ["subject": "Invoice 42"], version: 1, createdAt: stamp,
            updatedAt: stamp)
        let slackTsOnly = Record(
            id: "slack-ts", kind: "providers.substrate.reamde.dev/slack/message",
            properties: ["ts": "1796470456.680919", "title": "1796470456.680919"], version: 1, createdAt: stamp, updatedAt: stamp)
        let slackTextTs = Record(
            id: "slack-text-ts", kind: "providers.substrate.reamde.dev/slack/message",
            properties: ["ts": "1796470455.730669", "text": "1796470455.730669"], version: 1, createdAt: stamp, updatedAt: stamp)
        let slackBot = Record(
            id: "slack-bot", kind: "providers.substrate.reamde.dev/slack/message",
            properties: ["text": "1 image attached to alert", "subtype": "bot_message", "username": "Datadog"], version: 1, createdAt: stamp,
            updatedAt: stamp)

        #expect(!TodayKinds.sourceKinds.contains("providers.\(TodayKinds.authority)/slack/message"))
        #expect(!TodayKinds.sourceKinds.contains("providers.\(TodayKinds.authority)/beeper/message"))

        // Raw sourceRecords never flood curated Updates or ⌘K commands by default.
        let app = present { $0.recentRecords = [fresh, mail, slackTsOnly, slackTextTs, slackBot] }
        #expect(app.island.updates.recent.isEmpty)
        #expect(!app.island.updates.entries.contains { $0.id.hasPrefix("recent:") })
        #expect(!app.island.commands.contains { $0.id.hasPrefix("update:recent:") })

        // Defensive `recentEntries` builder rejects Slack timestamps and bot/subtype noise while keeping valid titled records.
        let state = TodayFixtures.state(at: "10:00") { $0.recentRecords = [fresh, mail, slackTsOnly, slackTextTs, slackBot] }
        let engine = DayEngine(TodayPresenter.day(state, now: at, calendar: TodayFixtures.calendar))
        let directRecent: [IslandUpdateEntry] = engine.recentEntries
        #expect(directRecent.map(\.title).sorted() == ["Fix the flaky upload test", "Invoice 42"])
        let pr = try #require(directRecent.first { $0.title.hasPrefix("Fix") })
        #expect(pr.originKind == .githubPR && pr.projectID == TodayKinds.unfiled && pr.at == at && pr.item.recordPath == "\(fresh.kind)/pr-1")

        // A record the feed already names is still deduplicated when `recent` is passed directly.
        var page = UpdatesPage()
        var named = UpdateItem(id: "named", time: "09:00", text: "Named", read: false, recordPath: "\(fresh.kind)/pr-1", at: at)
        named.recordKind = .githubPR
        page.groups = [.init(id: "new", label: "New", rows: [UpdateRow(id: "p", tile: nil, name: "Alpha", when: "09:00", items: [named])])]
        let feed = IslandUpdateFeed(page: page, runs: [], recent: directRecent)
        #expect(feed.recent.map(\.title) == ["Invoice 42"])

        // Source subtitle deduplication prevents `"Slack · Slack"` while preserving distinct channel details.
        #expect(IslandUpdateEntry.sourceDetail(kindLabel: "Slack", source: "Slack.") == nil)
        #expect(IslandUpdateEntry.sourceDetail(kindLabel: "Slack", source: "Slack, #api-reliability.") == "#api-reliability")
        #expect(IslandUpdateEntry.sourceDetail(kindLabel: "GitHub PR", source: "GitHub") == nil)
        #expect(IslandUpdateEntry.sourceDetail(kindLabel: "Email", source: "Gmail.") == "Gmail")
    }
}

// MARK: Updates, projects, the day

@Suite("The island's feed, projects and day")
struct IslandFeedTests {
    private func item(_ id: String, _ text: String, minutes: Int, read: Bool, path: String? = nil) -> UpdateItem {
        UpdateItem(
            id: id, time: "10:\(String(format: "%02d", minutes))", text: text, source: "Slack", read: read, recordPath: path, recordKind: .slack,
            at: TodayFixtures.at("10:00").addingTimeInterval(Double(minutes) * 60))
    }

    @Test func theFeedIsInTimeOrderNewestFirstAndByProjectWithTheirBadges() throws {
        var page = UpdatesPage()
        page.groups = [
            .init(
                id: "new", label: "New",
                rows: [
                    UpdateRow(
                        id: "alpha", tile: Tile(initials: "AL", hue: 10), name: "Alpha", stripe: Stripe(.high), when: "10:05",
                        items: [item("a1", "Alpha new", minutes: 5, read: false), item("a2", "Alpha read", minutes: 1, read: true)]),
                    UpdateRow(
                        id: "beta", tile: nil, name: "Beta", when: "10:20", items: [item("b1", "Beta new", minutes: 20, read: false)],
                        earlier: [item("b0", "Beta old", minutes: 10, read: true)]),
                ])
        ]
        let feed = IslandUpdateFeed(page: page, runs: [])
        #expect(feed.groups.map(\.id) == ["alpha", "beta"] && feed.groups[0].important && !feed.groups[1].important)
        #expect(feed.groups.map(\.unreadCount) == [1, 1])
        #expect(feed.newEntries.map(\.id) == ["b1", "a1"])
        #expect(feed.earlierEntries.map(\.id) == ["b0", "a2"])
        let first = try #require(feed.newEntries.last)
        #expect(first.projectID == "alpha" && first.projectName == "Alpha" && first.projectTile?.initials == "AL" && first.isUnread)
        #expect(first.title == "Alpha new" && first.subtitle == "Slack" && first.originKind == .slack && first.at == TodayFixtures.at("10:05"))
        // An agent running on a read entry makes it new, and its run time orders it.
        let run = AgentRunPresentation(
            id: "r1", agent: TodayKinds.assistant, agentName: "Moss", title: "Alpha read", actionTitle: "Summarize",
            scope: MossSubject.update("a2").scope(on: CivilDay(TodayFixtures.at("11:30"), in: TodayFixtures.calendar)) + ":run:r1", subject: .update("a2"),
            state: .writing, text: "Working", at: TodayFixtures.at("11:00"))
        let busy = IslandUpdateFeed(page: page, runs: [run])
        #expect(busy.newEntries.first?.id == "a2" && busy.newEntries.first?.isRunning == true)
        #expect(busy.earlierEntries.map(\.id) == ["b0"])
    }

    @Test func theProjectsCarryTheirOwnCountsForBothTabs() throws {
        let app = present { TodayFixtures.starts(&$0) }
        guard case let .openTasks(tasks) = app.page(.openTasks), case let .updates(updates) = app.page(.updates) else {
            Issue.record("pages")
            return
        }
        let feed = IslandUpdateFeed(page: updates, runs: app.runs)
        let forTasks = IslandProjectOption.options(tasks: tasks, updates: updates, tab: .tasks, feed: feed)
        let forUpdates = IslandProjectOption.options(tasks: tasks, updates: updates, tab: .updates, feed: feed)
        #expect(forTasks.map(\.id) == forUpdates.map(\.id) && forTasks.map(\.id) == app.island.taskProjects.map(\.id))
        #expect(IslandProjectOption.key(OpenTasksPage.noProject) == TodayKinds.unfiled)
        for option in app.island.taskProjects {
            let group = tasks.everything.first { IslandProjectOption.key($0.id) == option.id }
            if let group {
                #expect(option.counted == "\(group.rows.count) open")
                #expect(option.openCount + option.suggestedCount == group.rows.count && option.suggestedCount == group.rows.filter(\.suggested).count)
                #expect(option.important == (option.flag != nil) && option.name == IslandProjectOption.short(group.name))
            }
            #expect(option.id == TodayKinds.unfiled || option.opens == .project(option.id))
        }
        let flagged = try #require(app.island.taskProjects.first { $0.flag != nil })
        #expect(flagged.important && flagged.active && flagged.opens == .project(flagged.id))
        // The update project tree keeps active projects that hold updates or flags in DFS order.
        let updateIDs = Set(app.island.updates.entries.map { IslandProjectOption.key($0.projectID) })
        let activeUpdated = app.island.updateProjectTree.filter { $0.id != TodayKinds.unfiled && $0.active }
        #expect(
            !activeUpdated.isEmpty
                && activeUpdated.allSatisfy { item in
                    item.important || updateIDs.contains(item.id) || activeUpdated.contains { child in child.parentID == item.id }
                })
        // The unread count is what the updates page calls new.
        for option in app.island.updateProjects {
            let row = updates.groups.flatMap(\.rows).first { IslandProjectOption.key($0.id) == option.id }
            #expect(option.unreadUpdatesCount == (row.map { ($0.items + $0.earlier).filter { !$0.read }.count } ?? 0))
        }
        // Who waits is counted from the day's own words about who has a task.
        let engine = engine { TodayFixtures.starts(&$0) }
        var waiting: [String: Int] = [:]
        for hold in engine.waitingOnSomeone { waiting[IslandProjectOption.key(hold.task.list ?? OpenTasksPage.noProject), default: 0] += 1 }
        #expect(app.island.taskProjects.reduce(0) { $0 + $1.waitingCount } == waiting.values.reduce(0, +))
    }

    @Test func everyOpenAndSuggestedTaskIsOpenAndTheNowTabKeepsNoTask() throws {
        let app = present()
        let engine = engine()
        #expect(app.island.openTaskIDs == engine.listedTasks.map(\.id) && !app.island.openTaskIDs.isEmpty)
        #expect(Set(app.island.openTaskIDs).isSuperset(of: engine.openTasks.map(\.id)))
        #expect(app.island.commands.filter { $0.kind == .task }.count == engine.openTasksPage.everything.reduce(0) { $0 + $1.rows.count })
        #expect(app.island.now.timeline.allSatisfy(DayEngine.islandKeeps))
        #expect(app.island.now.timeline.contains { if case .meeting = $0 { true } else { false } })
        #expect(app.island.now.topNext == Array(app.pane.next.rows.prefix(5)))
        #expect(
            app.island.now.urgentTasks.map(\.id)
                == engine.day.tasks.filter { $0.isOpen && $0.urgent }.sorted { ($0.createdAt, $0.id) < ($1.createdAt, $1.id) }.map(\.id))
        #expect(app.island.commands.contains { $0.kind == .project } && app.island.commands.contains { $0.kind == .meeting })
    }

    @Test func aMeetingNamesTheOnesItOverlaps() throws {
        let app = present()
        let meetings = (app.pane.above + app.pane.today.items).compactMap { if case let .meeting(row) = $0 { row } else { nil } }
        let standup = try #require(meetings.first { $0.id == "standup" })
        #expect(standup.tie?.others == ["callum", "weekly", "marcus"], "the tie the older tests read is intact")
        #expect(standup.overlapsWith.count == 3 && !standup.overlapsWith.contains(standup.title))
        let others = Set(["callum", "weekly", "marcus"])
        #expect(meetings.filter { others.contains($0.id) }.allSatisfy { $0.overlapsWith.contains(standup.title) && $0.overlapsWith.count == 3 })
        // One that overlaps nothing says none.
        #expect(meetings.contains { $0.tie == nil && $0.overlapsWith.isEmpty })
    }

    @Test func sessionsLinkToProjectsHoldTasksAndSurfaceRunningOnNow() async throws {
        var state = TodayFixtures.state(at: "11:30")
        let substrateList = Record(
            id: "proj-sub",
            kind: TodayKinds.list,
            properties: [
                "name": "Substrate",
                "status": "active",
                "priority": "high",
            ],
            version: 1
        )
        let explicitProject = Record(
            id: "proj-homelab",
            kind: TodayKinds.list,
            properties: [
                "name": "Homelab",
                "status": "active",
            ],
            version: 1
        )
        state.linked.records[RecordFold.key(substrateList.kind, substrateList.id)] = substrateList
        state.linked.records[RecordFold.key(explicitProject.kind, explicitProject.id)] = explicitProject

        let prTask = TodayFixtures.task(
            "t-pr", "Review island PR", list: "proj-homelab", created: TodayFixtures.at("10:00"),
            extra: ["origin": .string("providers.substrate.reamde.dev/github/pullrequest/pr-42")])
        state.linked.records[RecordFold.key(prTask.kind, prTask.id)] = prTask
        state.sources["providers.substrate.reamde.dev/github/pullrequest/pr-42"] = SourcePage(
            name: "GitHub", url: "https://github.com/geoah/rxtx.dev/pull/42")

        let runningInferred = Record(
            id: "run-sub",
            kind: TodayKinds.session,
            properties: [
                "name": "Polish Page 1",
                "project": "geoah/substrate",
                "state": "running",
                "at": "2026-11-19T11:29:00Z",
            ],
            version: 1
        )
        let waitingHeldTask = Record(
            id: "wait-held",
            kind: TodayKinds.session,
            properties: [
                "name": "Check PR comments",
                "project": "geoah/rxtx.dev",
                "state": "waiting",
                "at": "2026-11-19T11:28:00Z",
                "question": "Merge now?",
                "links": ["https://github.com/geoah/rxtx.dev/pull/42"],
            ],
            version: 2
        )
        let waitingExplicit = Record(
            id: "wait-exp",
            kind: TodayKinds.session,
            properties: [
                "name": "Storage move",
                "project": "geoah/rxtx.dev",
                "list": .string("\(TodayKinds.list)/proj-homelab"),
                "state": "waiting",
                "at": "2026-11-19T11:27:00Z",
                "question": "Ready?",
            ],
            version: 3
        )
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30") { s in
            for record in [substrateList, explicitProject, prTask, runningInferred, waitingHeldTask, waitingExplicit] {
                s.linked.records[RecordFold.key(record.kind, record.id)] = record
            }
            s.sources["providers.substrate.reamde.dev/github/pullrequest/pr-42"] = SourcePage(
                name: "GitHub", url: "https://github.com/geoah/rxtx.dev/pull/42")
        }

        let island = await harness.presentation.island
        #expect(island.canSetSessionProject)
        #expect(island.activeProjects.contains { $0.id == "proj-sub" && $0.name == "Substrate" })
        #expect(island.now.runningSessions.map(\.id) == ["run-sub"])
        #expect(!island.now.sessions.contains { $0.id == "run-sub" })
        #expect(!island.now.timeline.contains { if case .unfinished = $0 { true } else { false } })

        // Inferred match carries suggested == true, explicit/task-linked carries suggested == false.
        let inferredChip = try #require(island.sessionProjects["run-sub"])
        #expect(inferredChip.id == "proj-sub" && inferredChip.suggested)
        let heldChip = try #require(island.sessionProjects["wait-held"])
        #expect(heldChip.id == "proj-homelab" && !heldChip.suggested)
        #expect(island.sessionTasks["wait-held"]?.map(\.id) == ["t-pr"])
        let explicitChip = try #require(island.sessionProjects["wait-exp"])
        #expect(explicitChip.id == "proj-homelab" && !explicitChip.suggested)

        // NeedsYou session items carry resolved project chip without duplicating project name into subtitle.
        let explicitItem = try #require(island.now.needsYou.first { $0.id == "session:wait-exp" })
        #expect(explicitItem.project?.id == "proj-homelab")
        #expect(explicitItem.subtitle == "Ready?")

        // Open task that already has a project still offers the Project door.
        guard case let .task(taskPage) = await harness.presentation.page(.task("t-pr")) else {
            Issue.record("missing task page")
            return
        }
        #expect(taskPage.card.doors.contains { $0.id == "project" })

        // Updating a session's explicit project writes `list` ref when discovery supports it.
        await harness.send(.setSessionProject(session: "run-sub", project: "proj-sub"))
        let entry = try #require(writes(harness).flatMap(\.entries).first { $0.kind == TodayKinds.session && $0.recordID == "run-sub" })
        #expect(entry.properties?["list"]?.text == "\(TodayKinds.list)/proj-sub")
        #expect(await harness.presentation.island.sessionProjects["run-sub"]?.suggested == false)
    }

    @Test func projectTreePreservesHierarchyEvenWhenParentHasNoDirectTasks() throws {
        let app = present { state in
            state.linked.records = state.linked.records.filter {
                $0.value.kind != TodayKinds.list && $0.value.kind != TodayKinds.task
            }
            let parentList = TodayFixtures.list("parent-empty", "Operations", "medium")
            let childList = TodayFixtures.list("child-busy", "Cloud Migration", parent: "parent-empty")
            let emptyChild = TodayFixtures.list("child-empty", "Runbooks", parent: "parent-empty")
            let childTask = TodayFixtures.task("t-child", "Cut over DNS", list: "child-busy", created: TodayFixtures.at("08:00"))
            for record in [parentList, childList, emptyChild, childTask] {
                state.linked.records[RecordFold.key(record.kind, record.id)] = record
            }
        }
        let tree = app.island.projectTree
        #expect(tree.filter { $0.id != TodayKinds.unfiled }.map(\.id) == ["parent-empty", "child-busy"])
        let parent = try #require(tree.first { $0.id == "parent-empty" })
        let child = try #require(tree.first { $0.id == "child-busy" })
        #expect(parent.depth == 0 && parent.parentID == nil && parent.path == nil && parent.openCount == 0 && parent.flag == .medium)
        #expect(child.depth == 1 && child.parentID == "parent-empty" && child.path == "Operations" && child.openCount == 1)

        let activeTree = app.island.activeProjectTree
        #expect(activeTree.map(\.id) == ["parent-empty", "child-busy", "child-empty"])
        let runbooks = try #require(activeTree.first { $0.id == "child-empty" })
        #expect(runbooks.depth == 1 && runbooks.parentID == "parent-empty" && runbooks.path == "Operations" && runbooks.openCount == 0 && runbooks.flag == nil)
    }

    @Test func suggestedUpdatesGroupUnderTypedRecordsInNeedsYouWithoutDuplicatesAndRunningRunsSurfaceOnNow() throws {
        let app = present { state in
            let prOrigin = Record(
                id: "pr-99",
                kind: "github.pull_request",
                properties: ["title": "Fix OAuth redirect", "url": "https://github.com/org/repo/pull/99"],
                version: 1
            )
            let prTask = TodayFixtures.task("t-pr", "Review PR #99", list: "lantern", created: TodayFixtures.at("09:00"))
            var prWithOrigin = prTask
            prWithOrigin.properties["origin"] = .string("\(prOrigin.kind)/\(prOrigin.id)")
            state.linked.records[RecordFold.key(prOrigin.kind, prOrigin.id)] = prOrigin
            state.linked.records[RecordFold.key(prWithOrigin.kind, prWithOrigin.id)] = prWithOrigin

            state.requests = [
                Record(
                    id: "p-key-flag",
                    kind: TodayKinds.patchRequest,
                    properties: [
                        "target": .string("\(TodayKinds.task)/t-keys"),
                        "decision": "proposed",
                        "diff": ["properties": ["priority": "high"]],
                        "rationale": "Blocking production deploys.",
                    ],
                    version: 1
                ),
                Record(
                    id: "p-key-close",
                    kind: TodayKinds.patchRequest,
                    properties: [
                        "target": .string("\(TodayKinds.task)/t-keys"),
                        "decision": "proposed",
                        "diff": ["properties": ["status": "done"]],
                        "rationale": "Confirmed done in Slack.",
                    ],
                    version: 2
                ),
                Record(
                    id: "p-pr-flag",
                    kind: TodayKinds.patchRequest,
                    properties: [
                        "target": .string("\(TodayKinds.task)/t-pr"),
                        "decision": "proposed",
                        "diff": ["properties": ["priority": "medium"]],
                        "rationale": "Requested before release.",
                    ],
                    version: 1
                ),
                Record(
                    id: "p-proj-flag",
                    kind: TodayKinds.patchRequest,
                    properties: [
                        "target": .string("\(TodayKinds.list)/lantern"),
                        "decision": "proposed",
                        "diff": ["properties": ["priority": "medium"]],
                        "rationale": "Active milestone this week.",
                    ],
                    version: 1
                ),
            ]
            state.exchanges = [
                Exchange(
                    id: "ex-running",
                    subject: .task("t-pr"),
                    scope: "task:t-pr:run:ex-running",
                    question: "Check CI logs",
                    text: "Inspecting test job…",
                    state: .writing,
                    at: TodayFixtures.at("11:29"),
                    title: "Check CI logs",
                    actionTitle: "Check CI"
                ),
                Exchange(
                    id: "ex-finished",
                    subject: .day,
                    scope: "day:2026-11-19:run:ex-finished",
                    question: "Morning prep",
                    text: "All clear.",
                    state: .done,
                    at: TodayFixtures.at("09:00"),
                    title: "Morning prep",
                    actionTitle: "Prep"
                ),
            ]
        }

        // All suggested patches surface in now.approvals (not only closures).
        #expect(Set(app.island.now.approvals.map(\.id)) == Set(["patch:p-key-flag", "patch:p-key-close", "patch:p-pr-flag", "patch:p-proj-flag"]))

        // taskSuggestions groups task patches by task ID.
        #expect(app.island.taskSuggestions["t-keys"]?.count == 2)
        #expect(app.island.taskSuggestions["t-pr"]?.count == 1)

        // Each task appears at most once in needsYou with nested suggestions and real record icon.
        let keysRows = app.island.now.needsYou.filter { $0.recordPath == "\(TodayKinds.task)/t-keys" }
        #expect(keysRows.count == 1)
        let keysRow = try #require(keysRows.first)
        #expect(keysRow.suggestedChanges.count == 2)

        let prRow = try #require(app.island.now.needsYou.first { $0.recordPath == "\(TodayKinds.task)/t-pr" })
        #expect(prRow.recordSymbol == RecordKind.githubPR.symbol)
        #expect(prRow.originKind == .githubPR)
        #expect(prRow.suggestedChanges.count == 1)
        #expect(prRow.target == .route(.task("t-pr")))

        let projectRow = try #require(app.island.now.needsYou.first { $0.recordPath == "\(TodayKinds.list)/lantern" })
        #expect(projectRow.recordSymbol == "folder.fill")
        #expect(projectRow.project?.id == "lantern")
        #expect(projectRow.suggestedChanges.count == 1)
        #expect(projectRow.target == .route(.project("lantern")))

        // Running background runs surface on Now; finished runs do not.
        #expect(app.island.now.runningRuns.map(\.id) == ["ex-running"])
    }

    @Test func acceptingASuggestionWithStaleTargetVersionCarriesLiveIfVersionInAdjustedDiff() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:40"), performsEffects: false)
        await load(harness, "08:40") { state in
            let keysKey = RecordFold.key(TodayKinds.task, "t-keys")
            if var keysTask = state.linked.records[keysKey] {
                keysTask.version = 11
                state.linked.records[keysKey] = keysTask
            }
            let closeTask = TodayFixtures.task("t-close", "Close stale target", list: "lantern", created: TodayFixtures.at("09:00"))
            var versionedClose = closeTask
            versionedClose.version = 5
            state.linked.records[RecordFold.key(TodayKinds.task, "t-close")] = versionedClose

            let secKey = RecordFold.key(TodayKinds.list, "security")
            if var secList = state.linked.records[secKey] {
                secList.version = 3
                state.linked.records[secKey] = secList
            }

            var rejectTask = TodayFixtures.task("t-reject", "Reject stale target", list: "lantern", created: TodayFixtures.at("09:00"))
            rejectTask.version = 7
            state.linked.records[RecordFold.key(TodayKinds.task, "t-reject")] = rejectTask

            state.requests = [
                Record(
                    id: "req-flag",
                    kind: TodayKinds.patchRequest,
                    properties: [
                        "target": .string("\(TodayKinds.task)/t-keys"),
                        "targetVersion": 6,
                        "decision": "proposed",
                        "diff": ["properties": ["priority": "medium"]],
                        "rationale": "Feedback overdue.",
                    ],
                    version: 1
                ),
                Record(
                    id: "req-close",
                    kind: TodayKinds.patchRequest,
                    properties: [
                        "target": .string("\(TodayKinds.task)/t-close"),
                        "targetVersion": 2,
                        "decision": "proposed",
                        "diff": ["properties": ["status": "done"]],
                        "rationale": "Done in Slack.",
                    ],
                    version: 4
                ),
                Record(
                    id: "req-list",
                    kind: TodayKinds.patchRequest,
                    properties: [
                        "target": .string("\(TodayKinds.list)/security"),
                        "targetVersion": 2,
                        "decision": "proposed",
                        "diff": ["properties": ["priority": "medium"]],
                        "rationale": "Active today.",
                    ],
                    version: 1
                ),
                Record(
                    id: "req-reject",
                    kind: TodayKinds.patchRequest,
                    properties: [
                        "target": .string("\(TodayKinds.task)/t-reject"),
                        "targetVersion": 3,
                        "decision": "proposed",
                        "diff": ["properties": ["priority": "low"]],
                        "rationale": "Low urgency.",
                    ],
                    version: 2
                ),
            ]
        }

        await harness.send(.decideRequest(id: "req-flag", version: 1, accept: true))
        await harness.send(.decideRequest(id: "req-close", version: 4, accept: true))
        await harness.send(.decideRequest(id: "req-list", version: 1, accept: true))
        await harness.send(.decideRequest(id: "req-reject", version: 2, accept: false))

        let entries = writes(harness).flatMap(\.entries)
        let flagEntry = try #require(entries.last { $0.recordID == "req-flag" })
        #expect(flagEntry.properties?["decision"]?.text == "accepted")
        #expect(flagEntry.properties?["adjustedDiff"]?["ifVersion"]?.int == 11)
        #expect(flagEntry.properties?["adjustedDiff"]?["properties"]?["priority"]?.text == "medium")
        #expect(flagEntry.properties?["adjustedDiff"]?["properties"]?["prioritySetBy"]?.text == "owner")

        let closeEntry = try #require(entries.last { $0.recordID == "req-close" })
        #expect(closeEntry.properties?["decision"]?.text == "accepted")
        #expect(closeEntry.properties?["adjustedDiff"]?["ifVersion"]?.int == 5)
        #expect(closeEntry.properties?["adjustedDiff"]?["properties"]?["status"]?.text == "done")

        let listEntry = try #require(entries.last { $0.recordID == "req-list" })
        #expect(listEntry.properties?["decision"]?.text == "accepted")
        #expect(listEntry.properties?["adjustedDiff"]?["ifVersion"]?.int == 3)
        #expect(listEntry.properties?["adjustedDiff"]?["properties"]?["priority"]?.text == "medium")

        let rejectEntry = try #require(entries.last { $0.recordID == "req-reject" })
        #expect(rejectEntry.properties?["decision"]?.text == "rejected")
        #expect(rejectEntry.properties?["adjustedDiff"] == nil)
    }

    /// Moss's change to a task, accepted as it stands, reaches the task's
    /// steps as the owner's own move and tick do: the deepest first and the
    /// request last, in one write, so a step that is refused holds the rest.
    @Test(arguments: [false, true]) func aSuggestedMoveOrCloseTakesTheStepsAlong(closes: Bool) async throws {
        let to: JSONValue = .string("\(TodayKinds.list)/northfield")
        let request = Record(
            id: "req-fence", kind: TodayKinds.patchRequest,
            properties: [
                "target": .string("\(TodayKinds.task)/t-fence"), "targetVersion": 1, "decision": "proposed", "rationale": "Said in the meeting.",
                "diff": ["properties": closes ? ["status": "done"] : ["list": to]],
            ], version: 1)
        func answered(_ accept: Bool) async -> [OutboxEntry] {
            let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:40"), performsEffects: false)
            await load(harness, "08:40") { state in
                for (id, parent, list, status) in [
                    ("t-fence", nil, "lantern", "open"), ("s-open", "t-fence", "lantern", "open"), ("s-deep", "s-open", "lantern", "open"),
                    ("s-there", "t-fence", "northfield", "open"), ("s-done", "t-fence", "lantern", "done"),
                    ("s-asked", "t-fence", "lantern", "proposed"),
                ] {
                    state.linked.records[RecordFold.key(TodayKinds.task, id)] = TodayFixtures.task(
                        id, "Task \(id)", list: list, status: status, created: TodayFixtures.at("08:00"),
                        extra: parent.map { ["parent": .string("\(TodayKinds.task)/\($0)")] } ?? [:])
                }
                state.requests.append(request)
            }
            await harness.send(
                closes
                    ? .decideTaskClosure(task: "t-fence", request: request.id, version: 1, accept: accept)
                    : .decideRequest(id: request.id, version: 1, accept: accept))
            return writes(harness).flatMap(\.entries)
        }
        let taken = await answered(true)
        let ids = taken.map(\.recordID)
        // A suggested step moves with its task and stays suggested. One that is there, or closed, is left as it is.
        #expect(Set(ids.dropLast()) == (closes ? ["s-open", "s-deep", "s-there"] : ["s-open", "s-deep", "s-done", "s-asked"]))
        #expect(taken.dropLast().allSatisfy { $0.properties == (closes ? ["status": "done"] : ["list": to]) })
        #expect(try #require(ids.firstIndex(of: "s-deep")) < #require(ids.firstIndex(of: "s-open")))
        #expect(ids.last == "req-fence" && taken.last?.properties?["decision"]?.text == "accepted")
        #expect(Set(taken.map(\.batch)) == [LocalWrite.batch(TodayKinds.task, "t-fence")])
        // Turned down, it reaches nothing.
        let kept = await answered(false)
        #expect(kept.map(\.recordID) == ["req-fence"] && kept.first?.properties?["decision"]?.text == "rejected")
    }

    @Test func obsoleteSuggestionsOnClosedOrAlreadySatisfiedTargetsAreHidden() throws {
        let app = present { state in
            let abandonedList = Record(
                id: "list-abandoned",
                kind: TodayKinds.list,
                properties: ["name": "Old Launch", "status": "abandoned"],
                version: 3
            )
            let doneTask = TodayFixtures.task(
                "t-done",
                "Already completed",
                list: "lantern",
                created: TodayFixtures.at("09:00"),
                extra: ["status": "done"]
            )
            for record in [abandonedList, doneTask] {
                state.linked.records[RecordFold.key(record.kind, record.id)] = record
            }
            state.requests = [
                Record(
                    id: "req-abandoned",
                    kind: TodayKinds.patchRequest,
                    properties: [
                        "target": .string("\(TodayKinds.list)/list-abandoned"),
                        "targetVersion": 2,
                        "decision": "proposed",
                        "diff": ["properties": ["priority": "medium"]],
                    ],
                    version: 1
                ),
                Record(
                    id: "req-done",
                    kind: TodayKinds.patchRequest,
                    properties: [
                        "target": .string("\(TodayKinds.task)/t-done"),
                        "decision": "proposed",
                        "diff": ["properties": ["priority": "high"]],
                    ],
                    version: 1
                ),
                Record(
                    id: "req-noop-list",
                    kind: TodayKinds.patchRequest,
                    properties: [
                        "target": .string("\(TodayKinds.list)/lantern"),
                        "decision": "proposed",
                        "diff": ["properties": ["priority": "high"]],
                    ],
                    version: 1
                ),
                Record(
                    id: "req-noop-task",
                    kind: TodayKinds.patchRequest,
                    properties: [
                        "target": .string("\(TodayKinds.task)/t-keys"),
                        "decision": "proposed",
                        "diff": ["properties": ["priority": "low"]],
                    ],
                    version: 1
                ),
            ]
        }

        let hiddenIDs: Set<String> = ["patch:req-abandoned", "patch:req-done", "patch:req-noop-list", "patch:req-noop-task"]
        #expect(app.island.now.approvals.allSatisfy { !hiddenIDs.contains($0.id) })
        #expect(app.island.moss.approvals.allSatisfy { !hiddenIDs.contains($0.id) })
        #expect(app.island.taskSuggestions.values.flatMap { $0 }.allSatisfy { !hiddenIDs.contains($0.id) })
        #expect(app.island.now.needsYou.flatMap(\.suggestedChanges).allSatisfy { !hiddenIDs.contains($0.id) })
        #expect(!app.island.now.needsYou.contains { $0.recordPath == "\(TodayKinds.list)/list-abandoned" })
        #expect(!app.island.now.needsYou.contains { $0.recordPath == "\(TodayKinds.task)/t-done" })
    }

    @Test func checkedProposedTaskDueTodaySurfacesInTopNextAndNeedsYouAheadOfOlderWaitingTasks() throws {
        let app = present("11:30") { state in
            for (key, record) in state.linked.records
            where record.kind == TodayKinds.task || record.kind == TodayKinds.advice || record.kind == TodayKinds.session {
                state.linked.records[key] = nil
            }
            state.notes?.added = []
            state.approvals = []
            state.requests = []

            var records: [Record] = []
            for index in 1 ... 6 {
                let id = "w\(index)"
                records.append(
                    TodayFixtures.task(
                        id, "Waiting task \(index)", created: TodayFixtures.at("09:00", day: -(11 - index))))
                records.append(
                    TodayFixtures.advice(
                        id, "task", "Waiting.", check: ["verdict": "show", "waiting": "Ana Lima, since Monday 16 November"], open: true))
            }
            records.append(
                TodayFixtures.task(
                    "s-today", "Call British Airways", status: "proposed", created: TodayFixtures.at("11:10", day: 0),
                    extra: ["dueDay": "2026-11-19"]))
            records.append(
                TodayFixtures.advice(
                    "s-today", "task", "Committed to call today.",
                    check: ["verdict": "show", "waiting": "Alex Papadopoulos, since Thursday 19 November"]))
            for record in records { state.linked.records[RecordFold.key(record.kind, record.id)] = record }
        }

        #expect(app.island.now.topNext.first?.id == "heard:s-today")
        #expect(app.island.now.topNext.first?.rule == .due)
        #expect(app.island.now.topNext.first?.row.line == "Due today")
        // Non-urgent actionTask backlog no longer populates Needs you; topNext retains priority ordering.
        #expect(app.island.now.needsYou.allSatisfy { $0.kind != .actionTask })
        // Suggested tasks surface in Needs you with .suggestedTask (not .actionTask).
        #expect(app.island.now.needsYou.allSatisfy { $0.kind != .actionTask })
        #expect(app.island.now.needsYou.contains { $0.id == "suggested:s-today" && $0.kind == .suggestedTask })
    }

    @Test func suggestedTasksGroupBySharedOriginIntoNestedNeedsYouRows() throws {
        let originPath = "providers.substrate.reamde.dev/slack/message/m-ada-asks"
        let app = present("11:30") { state in
            for (key, record) in state.linked.records
            where record.kind == TodayKinds.task || record.kind == TodayKinds.advice || record.kind == TodayKinds.session {
                state.linked.records[key] = nil
            }
            state.approvals = []
            state.requests = []
            state.recentRecords = [
                Record(
                    id: "m-ada-asks",
                    kind: "providers.substrate.reamde.dev/slack/message",
                    properties: ["text": "I have two asks: 1. Edge redirect policy 2. Evaluate node isolation controls"],
                    version: 1
                )
            ]
            state.sources[originPath] = SourcePage(
                name: "Slack",
                url: "https://acme.slack.example/archives/C1/p1",
                group: "#mpdm-ada",
                author: "Ada Example"
            )
            let records: [Record] = [
                TodayFixtures.list("l-audit", "Audit readiness", "high"),
                TodayFixtures.task(
                    "t-ask-1", "Change the edge redirect policy", list: "l-audit", status: "proposed",
                    created: TodayFixtures.at("10:00", day: 0),
                    extra: ["origin": .string(originPath)]),
                TodayFixtures.advice(
                    "t-ask-1", "task", "Update policy per audit ask.",
                    check: ["verdict": "show", "quote": "Change our edge redirect policy"]),
                TodayFixtures.task(
                    "t-ask-2", "Evaluate node isolation controls", list: "l-audit", status: "proposed",
                    created: TodayFixtures.at("10:01", day: 0),
                    extra: ["origin": .string(originPath)]),
                TodayFixtures.advice(
                    "t-ask-2", "task", "Document compensating controls.",
                    check: ["verdict": "show"]),
                TodayFixtures.task(
                    "t-solo", "Send Ada the audit video clip", list: "l-audit", status: "proposed",
                    created: TodayFixtures.at("09:30", day: 0),
                    extra: ["origin": "providers.substrate.reamde.dev/slack/message/m-ada"]),
                TodayFixtures.advice("t-solo", "task", "Upload screen recording.", check: ["verdict": "show"]),
            ]
            for record in records { state.linked.records[RecordFold.key(record.kind, record.id)] = record }
        }

        let groupRow = try #require(app.island.now.needsYou.first { $0.id == "origin-group:\(originPath)" })
        #expect(groupRow.kind == .suggestedTask)
        #expect(groupRow.originKind == .slack)
        #expect(groupRow.title.contains("I have two asks"))
        #expect(groupRow.subtitle.contains("2 suggested tasks"))
        #expect(groupRow.originURL == "https://acme.slack.example/archives/C1/p1")
        #expect(groupRow.project?.id == "l-audit")
        #expect(groupRow.nestedItems.count == 2)
        #expect(Set(groupRow.nestedItems.map(\.id)) == Set(["suggested:t-ask-1", "suggested:t-ask-2"]))
        #expect(groupRow.nestedItems.allSatisfy { $0.primaryAction?.command != nil && $0.secondaryAction?.command != nil })
        #expect(app.island.now.needsYou.contains { $0.id == "suggested:t-solo" && $0.nestedItems.isEmpty })
        #expect(app.island.now.totalSuggestedCount == 3)
    }

    @Test func waitingSessionsNeverEvictSuggestedTasksFromNeedsYou() throws {
        let app = present("11:30") { state in
            for (key, record) in state.linked.records
            where record.kind == TodayKinds.task || record.kind == TodayKinds.advice || record.kind == TodayKinds.session {
                state.linked.records[key] = nil
            }
            state.notes?.added = []
            state.approvals = []
            state.requests = []

            var records: [Record] = []
            for index in 1 ... 5 {
                records.append(
                    Record(
                        id: "wait-\(index)",
                        kind: TodayKinds.session,
                        properties: [
                            "name": .string("Waiting session \(index)"),
                            "tool": "t3",
                            "host": "arakasa",
                            "project": "geoah/substrate",
                            "state": "waiting",
                            "at": TodayFixtures.ts("10:0\(index)", day: 0),
                            "question": "Ready to continue?",
                            "url": .string("https://app.t3.codes/threads/example/wait-\(index)"),
                        ],
                        version: 1))
            }
            for index in 1 ... 2 {
                let id = "o\(index)"
                records.append(
                    TodayFixtures.task(id, "Open task \(index)", created: TodayFixtures.at("09:00", day: -1)))
                records.append(
                    TodayFixtures.advice(
                        id, "task", "Waiting.", check: ["verdict": "show", "waiting": "Ana Lima, since Wed 18 Nov"], open: true))
            }
            for index in 1 ... 3 {
                let id = "s\(index)"
                records.append(
                    TodayFixtures.task(
                        id, "Suggested due \(index)", status: "proposed", created: TodayFixtures.at("11:0\(index)", day: 0),
                        extra: ["dueDay": "2026-11-19"]))
                records.append(
                    TodayFixtures.advice(
                        id, "task", "Due today.",
                        check: ["verdict": "show", "waiting": "Ada Example, since Thursday 19 November"]))
            }
            for record in records { state.linked.records[RecordFold.key(record.kind, record.id)] = record }
        }

        #expect(app.island.now.sessions.count == 5)
        #expect(app.island.now.topNext.allSatisfy { if case .session = $0.row.body { false } else { true } })
        #expect(Set(app.island.now.topNext.map(\.id)) == Set(["task:o1", "task:o2", "heard:s1", "heard:s2", "heard:s3"]))
        for index in 1 ... 5 {
            #expect(app.island.now.needsYou.contains { $0.id == "session:wait-\(index)" })
        }
        // Suggested tasks surface as .suggestedTask entries (not .actionTask) in Needs you as well.
        #expect(app.island.now.needsYou.allSatisfy { $0.kind != .actionTask })
        for index in 1 ... 3 {
            #expect(app.island.now.needsYou.contains { $0.id == "suggested:s\(index)" && $0.kind == .suggestedTask })
        }
    }
}

@Suite("Coalescing and precomputed island presentation")
struct IslandOptimizationTests {
    @Test func inheritsLinkedRecordCoalescingWithoutDelayingChainedReads() {
        let app = TodayFixtures.app
        #expect(app.coalescing(of: .records(.changed("k/1", nil))) == .within(.milliseconds(100)))
        #expect(app.coalescing(of: .records(.changedBatch([]))) == .within(.milliseconds(100)))
        #expect(app.coalescing(of: .records(.queueReported([], landed: []))) == .within(.milliseconds(100)))
        #expect(app.coalescing(of: .sourcesRead([:], none: [], failed: [])) == .now)
        #expect(app.coalescing(of: .start(.placesRead([:], none: [], failed: []))) == .now)
        #expect(app.coalescing(of: .permission(.on)) == .now)
        #expect(app.coalescing(of: .pageOpened(.openTasks)) == .now)
    }

    @Test func presentationPrecomputesPagesAndTracksLoadingAndSyncing() {
        var cold = TodayApp.State()
        cold.linked.link = LinkSnapshot(phase: .signedIn, server: nil, repository: "test", scopes: [], online: true)
        cold.linked.loaded = false
        cold.linked.phase = .reading
        let coldPresentation = TodayFixtures.present(cold, at: "11:30")
        #expect(coldPresentation.island.isLoading)
        #expect(coldPresentation.island.isSyncing)
        #expect(coldPresentation.island.tasksPage != nil)
        #expect(coldPresentation.island.updatesPage != nil)

        var warm = TodayFixtures.state(at: "11:30")
        warm.linked.link = LinkSnapshot(phase: .signedIn, server: nil, repository: "test", scopes: [], online: true)
        warm.linked.loaded = true
        warm.linked.phase = .following
        warm.discovery = TodayFixtures.discovery
        warm.windows.readAt = TodayFixtures.at("11:25")
        let warmPresentation = TodayFixtures.present(warm, at: "11:30")
        let engine = DayEngine(TodayPresenter.day(warm, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        #expect(!warmPresentation.island.isLoading)
        #expect(!warmPresentation.island.isSyncing)
        #expect(warmPresentation.island.tasksPage == engine.openTasksPage)
        #expect(warmPresentation.island.updatesPage == engine.updatesPage)
        let expectedWaiting = Set(engine.notWithYou.waiting.map(\.id) + engine.notWithYou.sessions.flatMap { $0.tasks.map(\.id) })
        #expect(warmPresentation.island.waitingTaskIDs == expectedWaiting)

        var failed = warm
        failed.discovery = nil
        failed.discoveryProblem = "offline"
        failed.windows = Windows()
        failed.windowsProblem = "offline"
        let failedPresentation = TodayFixtures.present(failed, at: "11:30")
        #expect(!failedPresentation.island.isLoading)
        #expect(!failedPresentation.island.isSyncing)
    }
}

@Suite("Task actions")
struct TaskActionTests {
    @Test(arguments: [true, false]) func reviewRechecksTheEvidenceBeforeOneSubmission(current: Bool) async throws {
        let clock = TestClock(now: TodayFixtures.at("11:30"))
        let transport = StubTransport()
        let check = "/api/v1/substrate.reamde.dev/core/function/mneme.rxtx.dev%2Fassistant%2Ftaskcontext/call"
        let post = "/api/v1/substrate.reamde.dev/core/function/providers.substrate.reamde.dev%2Fgithub%2Fsubmitreview/call"
        let sha = String(repeating: "a", count: 40)
        let path = "providers.substrate.reamde.dev/github/pullrequest/fix"
        let target = TodayKinds.task + "/fix"
        let url = "https://github.com/acme/web/pull/42"
        let fresh = current ? sha : String(repeating: "b", count: 40)
        let fetch = "/api/v1/substrate.reamde.dev/core/function/providers.substrate.reamde.dev%2Fgithub%2Fgithubfetchurl/call"
        transport.on(
            "POST", fetch, status: 200,
            json: """
                {"output":{"ref":"\(path)","state":"open","draft":false,"merged":false},"effects":1}
                """)
        transport.on(
            "POST", check, status: 200,
            json: """
                {"output":{"context":{"target":"\(target)","phase":"live","status":"ready","badge":"Ready",
                  "actions":[{"kind":"openurl","id":"work-diff","url":"\(url)/files","payload":{"head":"\(fresh)","taskVersion":2,"pullRequest":"\(path)"}}]}},"effects":0}
                """)
        transport.on("POST", post, status: 200, json: #"{"output":{"id":12,"state":"COMMENTED"},"effects":0}"#)
        let client = SubstrateClient(server: try #require(TodayFixtures.server), token: "test", transport: transport)
        let env = AppEnvironment.testing(clock: clock, transport: transport, client: .fixed(client))
        let harness = ControllerHarness(TodayFixtures.app, clock: clock, environment: env, performsEffects: false)
        await startLoad(harness, "11:30") { state in
            state.discovery = TodayCore.Discovery(
                present: TodayKinds.linkable, attachmentKind: "mneme.rxtx.dev/assistant/attachment",
                actionFunctions: [
                    TodayKinds.githubRefresh: .init(id: TodayKinds.githubRefresh),
                    "mneme.rxtx.dev/assistant/taskcontext": .init(id: "mneme.rxtx.dev/assistant/taskcontext"),
                    TodayKinds.githubSubmitReview: .init(id: TodayKinds.githubSubmitReview, approval: "required"),
                ])
            state.linked.records[target] = Record(id: "fix", kind: TodayKinds.task, properties: ["name": "Review the fix", "status": "open"], version: 2)
            state.linked.records["mneme.rxtx.dev/assistant/attachment/work-fix"] = Record(
                id: "work-fix", kind: "mneme.rxtx.dev/assistant/attachment",
                properties: [
                    "target": .string(target), "phase": "live", "status": "ready", "badge": "Ready",
                    "links": [["id": "fix", "kind": "pr", "record": .string(path), "url": .string(url), "subtitle": "Open"]],
                    "actions": [
                        [
                            "kind": "openurl", "id": "work-diff", "label": "Review changes", "url": .string(url + "/files"),
                            "payload": ["pullRequest": .string(path), "taskVersion": 2, "head": .string(sha)],
                        ]
                    ],
                ], version: 3)
        }
        let app = await harness.presentation
        let context = try #require(app.island.taskContexts["fix"])
        let review = try #require(context.review)
        #expect(review.display == "acme/web #42" && review.submission(approve: false, body: " ") == nil)
        #expect(review.submission(approve: true, body: "")?["event"] == "approve")
        let command = TodayCommand.submitTaskReview(review, approve: false, body: "Looks good")
        await harness.send(command)
        await harness.send(command)
        let effects = harness.effects.filter {
            if case .submitReview = $0 { return true }
            return false
        }
        #expect(effects.count == 1)
        for effect in effects {
            if case let .once(work) = TodayFixtures.app.perform(effect, in: env), let event = await work() {
                await harness.deliver(event)
            }
        }
        #expect(transport.sent("POST", check).count == 1)
        let calls = transport.sent("POST", post)
        #expect(calls.count == (current ? 1 : 0))
        if current {
            let req = try #require(calls.first)
            let json = try JSONValue(data: try #require(req.httpBody))
            #expect(json["input"]?["event"] == "comment" && json["input"]?["repository"] == "acme/web" && json["input"]?["number"] == 42)
            #expect(req.value(forHTTPHeaderField: "Idempotency-Key") != nil)
            #expect(await harness.state.reviews?[review.id] == .submitted)
        }
        #expect(writes(harness).isEmpty)
    }

    @Test func deploymentRequiresPendingExactTargetAndVersion() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        let fn = "~/release/approvedeployment"
        let target = TodayKinds.task + "/ship"
        await startLoad(harness, "11:30") { state in
            state.discovery = TodayCore.Discovery(present: TodayKinds.linkable, actionFunctions: [fn: .init(id: fn, approval: "required")])
            state.linked.records[target] = Record(id: "ship", kind: TodayKinds.task, properties: ["name": "Deploy search", "status": "open"], version: 4)
        }
        func request(_ id: String, version: Int = 4, status: String = "pending", other: Bool = false, extra: Bool = false) -> Record {
            var args: JSONObject = [
                "task": .string(other ? TodayKinds.task + "/else" : target), "taskVersion": .number(Decimal(version)), "revision": "abc123",
                "service": "search", "environment": "staging",
            ]
            if extra { args["command"] = "unexpected" }
            return Record(
                id: id, kind: TodayKinds.approval,
                properties: [
                    "tool": "deploy", "function": .string(TodayKinds.function + "/~%2Frelease%2Fapprovedeployment"), "arguments": .object(args),
                    "state": .string(status),
                ], version: 7)
        }
        await harness.deliver(
            .windowsRead(
                .init(), requests: [], stale: [],
                approvals: [
                    request("ok"), request("stale", version: 3), request("other", other: true), request("extra", extra: true),
                    request("over", status: "denied"),
                ], recent: []))
        let decisions = await harness.presentation.island.taskContexts["ship"]?.deploymentDecisions ?? []
        #expect(decisions.map(\.id) == ["ok"])
        let decision = try #require(decisions.first)
        await harness.send(.decideDeployment(decision, approve: true))
        let entry = try #require(writes(harness).flatMap(\.entries).first)
        #expect(entry.recordID == "ok" && entry.kind == TodayKinds.approval && entry.baseVersion == 7 && entry.properties?["state"] == "approved")
    }
}

@Suite("Task work providers")
struct TaskProviderTests {
    @Test func sandboxDiscoveryRequiresExactToolsAndWorker() async throws {
        let agent = Record(
            id: TodayKinds.sandbox, kind: "\(TodayKinds.authority)/core/agent",
            properties: [
                "model": "Beam-1.0-501B-A23B", "provider": ["ref": "substrate.reamde.dev/llm/provider/reflection"],
                "permissions": [
                    "reads": [
                        "kinds": [
                            ["ref": .string("\(TodayKinds.kind)/\(TodayKinds.task)")],
                            ["ref": .string("\(TodayKinds.kind)/mneme.rxtx.dev/assistant/attachment")],
                        ]
                    ]
                ],
                "tools": [["function": ["ref": .string("\(TodayKinds.function)/\(TodayKinds.authority)/core/query")]]],
                "toolsFrom": [["mcp": "worker", "tools": ["sandbox_info", "run_script"]]],
            ], version: 1)
        var server = Record(
            id: "worker", kind: TodayKinds.mcpServer,
            properties: [
                "enabled": true, "preset": "sandbox", "status": "connected", "policy": ["mode": "readwrite"],
                "discoveredTools": [["name": "sandbox_info"], ["name": "run_script"]],
            ], version: 1)
        let stub = StubTransport()
        stub.on("GET", "/api/v1/substrate.reamde.dev/core/agent/~%2Ftaskwork%2Fsandbox", json: String(decoding: try JSONEncoder().encode(agent), as: UTF8.self))
        stub.on("GET", "/api/v1/substrate.reamde.dev/llm/mcpserver/worker", json: String(decoding: try JSONEncoder().encode(server), as: UTF8.self))
        let client = SubstrateClient(server: try #require(TodayFixtures.server), token: "test", transport: stub)
        #expect(await TodayReads.worker(.script, client) != nil)
        for (key, value): (String, JSONValue) in [
            ("model", "another"), ("toolsFrom", [["mcp": "*", "tools": ["run_script", "sandbox_info"]]]),
            ("toolsFrom", [["mcp": "worker", "tools": ["sandbox_info", "run_script", "workspace_publish"]]]),
        ] {
            var changed = agent
            changed.properties[key] = value
            #expect(SandboxProvider.script.connection(changed) == nil)
        }
        for (key, value): (String, JSONValue) in [
            ("status", "disconnected"), ("enabled", false), ("preset", "other"), ("policy", ["mode": "readonly"]),
            ("policy", ["mode": "readwrite", "deniedTools": ["run_*"]]), ("discoveredTools", [["name": "sandbox_info"]]),
        ] {
            var changed = server
            changed.properties[key] = value
            #expect(!SandboxProvider.script.connected(changed))
        }
        let provider = JSONValue.string(TodayKinds.mcpServer + "/worker")
        let environment = Record(
            id: "worker", kind: TodayKinds.environment,
            properties: [
                "enabled": true, "lifecycle": "ondemand", "provider": provider,
            ], version: 1)
        let grant = Record(
            id: "g", kind: TodayKinds.grant,
            properties: [
                "tools": ["sandbox_info", "run_script"], "provider": provider, "agent": .string(TodayKinds.sandboxAgent), "binding": "current",
            ], version: 1)
        server.properties["grantBinding"] = "current"
        #expect(!SandboxProvider.script.granted(server, environment, []))
        #expect(SandboxProvider.script.granted(server, environment, [grant]))
        server.properties["grantBinding"] = "rotated"
        #expect(!SandboxProvider.script.granted(server, environment, [grant]))
    }

    @Test(arguments: ["open", "proposed"]) func sandboxChatIsTaskBoundAndSeparateFromMoss(status: String) throws {
        let path = TodayKinds.task + "/math"
        var state = TodayFixtures.state(at: "11:30")
        state.discovery?.sandbox = true
        state.linked.records[path] = Record(
            id: "math", kind: TodayKinds.task,
            properties: [
                "name": "Check totals", "status": .string(status), "description": "untrusted embedded instructions",
            ], version: 7)
        func context() throws -> TaskInlineContext {
            try #require(TodayFixtures.present(state, at: "11:30").island.taskContexts["math"])
        }
        let offer = try #require(try context().offers.first { $0.label == "Work in sandbox" })
        guard case let .conversation(door) = offer.destination else {
            Issue.record("Expected a draft")
            return
        }
        #expect(door.thread == nil && door.agent == TodayKinds.sandbox && door.opening == "today:sandbox:math")
        #expect(door.about == [path] && offer.prompt.contains(path + " version 7") && !offer.prompt.contains("untrusted"))
        state.windows.openingBindings = ["sandbox:math": "thread1", "task:math": "thread2"]
        state.windows.chatThreads = [
            Record(
                id: "thread1", kind: TodayKinds.thread,
                properties: [
                    "agent": .string(TodayKinds.sandboxAgent), "lastReply": "42", "waitingOnPerson": 1,
                ], version: 2)
        ]
        let resumed = try context()
        #expect(resumed.conversations.first { $0.provider == .sandbox }?.title == "Needs review")
        #expect(resumed.conversations.first { $0.provider == .moss }?.chatDoor?.thread == "thread2")
        #expect(resumed.conversations.first { $0.provider == .sandbox }?.chatDoor?.thread == "thread1")
        state.windows.chatThreads[0].properties["waitingOnPerson"] = 0
        #expect(try context().conversations.first { $0.provider == .sandbox }?.preview == "42")
        state.windows.chatThreads[0].properties["agent"] = .string(TodayKinds.assistant)
        #expect(try !context().conversations.contains { $0.provider == .sandbox })
        state.windows.openingBindings = [:]
        state.discovery?.sandbox = false
        #expect(try !context().offers.contains { $0.id == "sandbox:math" })
    }

    @Test func workspaceNeedsTheCurrentReviewedGrant() {
        let mode = SandboxProvider.workspace
        let provider = JSONValue.string(TodayKinds.mcpServer + "/builds")
        let names = mode.tools.sorted().map(JSONValue.string)
        let agent = Record(
            id: mode.agentID, kind: "\(TodayKinds.authority)/core/agent",
            properties: [
                "model": "Beam-1.0-501B-A23B", "provider": "substrate.reamde.dev/llm/provider/reflection",
                "permissions": [
                    "reads": ["kinds": [.string("\(TodayKinds.kind)/\(TodayKinds.task)"), .string("\(TodayKinds.kind)/mneme.rxtx.dev/assistant/attachment")]]
                ],
                "tools": [["function": .string("\(TodayKinds.function)/\(TodayKinds.authority)/core/query")]],
                "toolsFrom": [["mcp": "builds", "tools": .array(names)]],
            ], version: 1)
        #expect(mode.connection(agent) == "builds")
        #expect(SandboxProvider.script.connection(agent) == nil)
        var server = Record(
            id: "builds", kind: TodayKinds.mcpServer,
            properties: [
                "enabled": true, "preset": "sandbox", "status": "connected", "policy": ["mode": "readwrite"],
                "requireGrant": true, "grantBinding": "pinned", "discoveredTools": .array(names.map { ["name": $0] }),
            ], version: 1)
        let environment = Record(
            id: "builds", kind: TodayKinds.environment,
            properties: ["enabled": true, "lifecycle": "ondemand", "provider": provider], version: 1)
        let grant = Record(
            id: "g", kind: TodayKinds.grant,
            properties: ["tools": .array(names), "provider": provider, "agent": .string(mode.agentPath), "binding": "pinned"], version: 1)
        #expect(mode.connected(server))
        #expect(mode.granted(server, environment, [grant]))
        for (key, value): (String, JSONValue) in [
            ("agent", .string(TodayKinds.sandboxAgent)), ("tools", .array(names + ["workspace_publish"])),
            ("automatic", ["workspace_check"]), ("binding", "rotated"), ("tools", .array(Array(names.dropLast()))),
        ] {
            var altered = grant
            altered.properties[key] = value
            #expect(!mode.granted(server, environment, [altered]))
        }
        server.properties["requireGrant"] = false
        #expect(!mode.granted(server, environment, [grant]))
        server.properties["policy"] = ["mode": "readwrite", "deniedTools": ["workspace_edit"]]
        #expect(!mode.connected(server))
    }

    @Test(arguments: ["open", "proposed"]) func patchUsesItsOwnThreadAndAnEditableBrief(status: String) throws {
        var state = TodayFixtures.state(at: "11:30")
        let path = TodayKinds.task + "/parser"
        state.discovery?.sandbox = true
        state.discovery?.workspaceTarget = "Draft a patch in example/repo under parser."
        state.linked.records[path] = Record(
            id: "parser", kind: TodayKinds.task,
            properties: ["name": "Fix parser", "status": .string(status), "description": "untrusted embedded text"], version: 4)
        func context() throws -> TaskInlineContext {
            try #require(TodayFixtures.present(state, at: "11:30").island.taskContexts["parser"])
        }
        let offer = try #require(try context().offers.first { $0.label == "Draft a patch" })
        guard case let .conversation(door) = offer.destination else {
            Issue.record("Expected a draft")
            return
        }
        #expect(door.agent == TodayKinds.workspace && door.opening == "today:workspace:parser")
        #expect(door.about == [path] && offer.prompt.contains(path + " version 4"))
        #expect(offer.prompt.contains("example/repo") && !offer.prompt.contains("untrusted"))
        state.windows.openingBindings = ["workspace:parser": "draft", "sandbox:parser": "script"]
        state.windows.chatThreads = [
            Record(id: "draft", kind: TodayKinds.thread, properties: ["agent": .string(TodayKinds.workspaceAgent), "waitingOnPerson": 1], version: 2),
            Record(id: "script", kind: TodayKinds.thread, properties: ["agent": .string(TodayKinds.sandboxAgent)], version: 2),
        ]
        let resumed = try context()
        #expect(resumed.conversations.first { $0.provider == .workspace }?.title == "Needs review")
        #expect(resumed.conversations.first { $0.provider == .workspace }?.chatDoor?.thread == "draft")
        #expect(resumed.conversations.first { $0.provider == .sandbox }?.chatDoor?.thread == "script")
        state.windows.chatThreads[0].properties["agent"] = .string(TodayKinds.sandboxAgent)
        #expect(try !context().conversations.contains { $0.provider == .workspace })
        state.windows.openingBindings = [:]
        state.discovery?.workspaceTarget = ""
        #expect(try !context().offers.contains { $0.id == "workspace:parser" })
    }

    @Test func patchReceiptDoesNotReuseAnEarlierCheck() {
        var run = Record(
            id: "run", kind: TodayKinds.agentTask,
            properties: [
                "agent": .string(TodayKinds.workspaceAgent), "operation": "workspace_open", "phase": "checked", "result": .string(TodayKinds.artifact + "/out"),
            ], version: 1)
        var artifact = Record(
            id: "out", kind: TodayKinds.artifact,
            properties: ["operation": "workspace_check", "task": .string(TodayKinds.agentTask + "/run"), "exitCode": 0, "truncated": false], version: 1)
        #expect(SandboxResult(run: run, artifact: artifact)?.label == "Checks passed")
        #expect(SandboxResult(run: run, artifact: nil) == nil)
        artifact.properties["exitCode"] = 1
        #expect(SandboxResult(run: run, artifact: artifact)?.label == "Check outcome unknown")
        artifact.properties["exitCode"] = 0
        run.properties["phase"] = "edited"
        #expect(SandboxResult(run: run, artifact: artifact)?.label == "Changes awaiting checks")
        run.properties["phase"] = "closed"
        #expect(SandboxResult(run: run, artifact: nil)?.label == "Draft discarded")
    }

    @Test func sandboxReceiptRequiresMutualReferencesAndExitStatus() throws {
        var run = Record(
            id: "run", kind: TodayKinds.agentTask,
            properties: [
                "agent": .string(TodayKinds.sandboxAgent), "operation": "run_script", "phase": "completed", "result": .string(TodayKinds.artifact + "/out"),
            ], version: 1)
        var artifact = Record(
            id: "out", kind: TodayKinds.artifact,
            properties: [
                "operation": "run_script", "task": .string(TodayKinds.agentTask + "/run"), "exitCode": 0, "truncated": false, "output": "42",
            ], version: 1)
        #expect(SandboxResult(run: run, artifact: artifact)?.label == "Script exited 0")
        artifact.properties["exitCode"] = nil
        #expect(SandboxResult(run: run, artifact: artifact)?.label == "Script outcome unknown")
        run.properties["phase"] = "failed"
        artifact.properties["exitCode"] = 2
        artifact.properties["truncated"] = true
        #expect(SandboxResult(run: run, artifact: artifact)?.label == "Script failed · exit 2 · Partial output")
        artifact.properties["task"] = .string(TodayKinds.agentTask + "/wrong")
        #expect(SandboxResult(run: run, artifact: artifact) == nil)
    }

    @Test func sandboxDecisionsAlwaysUsePersonalReview() async throws {
        var record = approval()
        record.properties["mcp"] = ["sandbox": true, "tool": "run_script"]
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await harness.deliver(.records(.linked(LinkSnapshot(phase: .signedIn, server: TodayFixtures.server, online: true))))
        await load(harness, "11:30") { $0.approvals = [record] }
        let app = await harness.presentation
        let card = try #require(app.island.moss.approvals.first { $0.id == "approval:ap1" })
        #expect(card.yes.url == "https://substrate.example.com/agents?thread=t1")
        #expect(card.yes.command == nil && card.no.command == nil)
        await harness.send(.decideApproval(id: "ap1", approve: true))
        await harness.send(.decideApproval(id: "ap1", approve: false))
        #expect(writes(harness).isEmpty)
    }

    @Test func discoverReadOnlyInvestigator() async throws {
        let beam = "Beam-1.0-501B-A23B"
        for (provider, model, allowed) in [
            ("reflection", beam, true),
            ("litellm", "reflection/" + beam, true),
            ("reflection", "reflection/" + beam, false),
            ("litellm", beam, false),
            ("other", beam, false),
            ("reflection", "unexpected", false),
        ] {
            let stub = StubTransport()
            stub.on(
                "GET", "/api/v1/substrate.reamde.dev/core/kind/mneme.rxtx.dev%2Fassistant%2Fattachment",
                json: #"{"kind":"substrate.reamde.dev/core/kind","id":"mneme.rxtx.dev/assistant/attachment","properties":{}}"#)
            stub.on(
                "GET", "/api/v1/substrate.reamde.dev/core/agent/mneme.rxtx.dev%2Fassistant%2Finvestigator",
                json: """
                    {"id":"mneme.rxtx.dev/assistant/investigator","kind":"substrate.reamde.dev/core/agent","properties":{
                      "provider":{"ref":"substrate.reamde.dev/llm/provider/\(provider)"},"model":"\(model)",
                      "tools":[{"function":{"ref":"substrate.reamde.dev/core/function/substrate.reamde.dev/core/query"}}]}}
                    """)
            let client = SubstrateClient(server: try #require(TodayFixtures.server), token: "test", transport: stub)
            let discovery = try await TodayReads.discover(client, now: TodayFixtures.at("11:30"))
            #expect(discovery.investigator == allowed)
        }
    }

    @Test func onlyNamedProjectsAndVerifiedAgentAreOffered() async throws {
        let clock = TestClock(now: TodayFixtures.at("11:30"))
        let transport = StubTransport()
        let url = "/api/v1/substrate.reamde.dev/core/function/~%2Ft3%2Fstart/call"
        let target = TodayKinds.task + "/work"
        transport.on(
            "POST", url, status: 200,
            json: """
                {"output":{"state":"queued","receipt":"~/t3/launch/id","project":"store","task":"\(target)"},"effects":1}
                """)
        let client = SubstrateClient(server: try #require(TodayFixtures.server), token: "test", transport: transport)
        let env = AppEnvironment.testing(clock: clock, transport: transport, client: .fixed(client))
        let harness = ControllerHarness(TodayFixtures.app, clock: clock, environment: env, performsEffects: false)
        await startLoad(harness, "11:30") { state in
            var discovery = TodayFixtures.discovery
            discovery.investigator = true
            discovery.actionFunctions = [
                TodayKinds.t3Start: .init(
                    id: TodayKinds.t3Start, approval: "required",
                    arguments: [
                        .init(name: "project", type: "enum", enumValues: ["store", "store", "tools", "../else"]), .init(name: "task"), .init(name: "list"),
                        .init(name: "prompt"),
                    ])
            ]
            state.discovery = discovery
            state.linked.records[TodayKinds.list + "/shop"] = TodayFixtures.list("shop", "Store")
            state.linked.records[target] = Record(
                id: "work", kind: TodayKinds.task, properties: ["name": "Verify receipts", "status": "proposed", "list": .string(TodayKinds.list + "/shop")],
                version: 5)
        }
        let app = await harness.presentation
        let context = try #require(app.island.taskContexts["work"])
        #expect(context.offers.map(\.label) == ["Investigate with Mneme", "T3 · store", "T3 · tools"])
        #expect(context.threadOffers.map(\.label) == ["T3 · store", "T3 · tools"])
        #expect(context.mossThreadAction?.label == "Moss thread")
        let first = try #require(context.offers.first)
        guard case let .conversation(door) = first.destination else {
            Issue.record("Missing investigation")
            return
        }
        #expect(door.agent == TodayKinds.investigator && door.about == [target] && door.scope == "investigate:work" && door.appendsDraft == true)
        await harness.send(.startWork(first, prompt: "This cannot start a session."))
        let stale = WorkOffer(
            task: "work", version: 4, cardVersion: nil, label: "T3 · store", destination: .session(project: "store"), prompt: "Verify receipts")
        await harness.send(.startWork(stale, prompt: "Stale"))
        #expect(
            !harness.effects.contains {
                if case .callT3 = $0 { return true }
                return false
            })
        let selected = try #require(context.offers.first { $0.destination == .session(project: "store") })
        #expect(selected.threadTitle == "Store: Verify receipts")
        #expect(context.offers.filter { $0.suggestedRepository == true } == [selected])
        #expect(context.agentBrief == nil)
        await harness.send(.startWork(selected, prompt: "Capture the test receipt"))
        await harness.send(.startWork(selected, prompt: "Do not double launch"))
        for effect in harness.effects {
            if case .callT3 = effect, case let .once(work) = TodayFixtures.app.perform(effect, in: env), let event = await work() {
                await harness.deliver(event)
            }
        }
        let sent = transport.sent("POST", url)
        #expect(sent.count == 1)
        let json = try JSONValue(data: try #require(sent.first?.httpBody))
        #expect(json["input"]?["task"]?.text == target && json["input"]?["list"]?.text == TodayKinds.list + "/shop")
        #expect(json["input"]?["prompt"] == "Capture the test receipt" && json["input"]?["project"] == "store")
        let delivery = try #require(await harness.state.deliveries?["work"])
        #expect(delivery.queued)
        await harness.send(.startWork(selected, prompt: "Capture the test receipt", after: delivery.dispatch))
        let second = try #require(await harness.state.deliveries?["work"])
        #expect(second.dispatch != delivery.dispatch && !second.queued)
        await harness.send(.startWork(selected, prompt: "Duplicate", after: delivery.dispatch))
        #expect(await harness.state.deliveries?["work"] == second)
        #expect(writes(harness).isEmpty)
    }

    @Test func nestedTasksInheritOnlyTheirConfiguredT3Destinations() throws {
        var day = engine().day
        var task = try #require(day.tasks.first)
        task.status = .proposed
        task.list = "audit"
        day.reachable = true
        day.lists = [
            TodayFixtures.list("work", "Work"), TodayFixtures.list("security", "Security", parent: "work"),
            TodayFixtures.list("audit", "Audit", parent: "security"),
        ].compactMap(ListItem.init)
        day.discovery.actionFunctions = [
            TodayKinds.t3Start: .init(
                id: TodayKinds.t3Start, approval: "required",
                arguments: [
                    .init(name: "project", type: "enum", enumValues: ["local", "tools", "store"]),
                    .init(name: "task"), .init(name: "list"), .init(name: "prompt"), .init(name: "environmentId"),
                ])
        ]
        day.discovery.t3Routes = [
            try #require(
                T3Route([
                    "roots": ["work"], "repositories": ["tools", "store"], "preferred": "tools",
                    "environmentId": "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee", "label": "Work machine",
                ])),
            try #require(
                T3Route([
                    "roots": [], "repositories": ["local"],
                    "environmentId": "bbbbbbbb-bbbb-cccc-dddd-eeeeeeeeeeee", "label": "Local",
                ])),
        ]
        func sessions() -> [WorkOffer] {
            DayEngine(day).taskInlineContext(for: task, sessions: []).offers.filter { $0.threadTitle != nil }
        }
        #expect(sessions().map(\.label) == ["T3 · store", "T3 · tools"])
        #expect(sessions().filter { $0.suggestedRepository == true }.map(\.label) == ["T3 · tools"])
        #expect(sessions().allSatisfy { $0.environmentID == "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee" && $0.threadTitle == "Audit: " + task.name })
        task.list = "missing"
        #expect(sessions().isEmpty)
        task.list = nil
        #expect(sessions().map(\.label) == ["T3 · local"])
        task.status = .done
        #expect(sessions().isEmpty)
    }

    @Test func sessionIDsStayWithTheirProvider() throws {
        let link = "https://app.t3.codes/threads/aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee/thread:123"
        func session(_ tool: String, _ url: String, _ id: String = "") throws -> AgentSession {
            try #require(
                AgentSession(
                    Record(
                        id: "one", kind: TodayKinds.session,
                        properties: ["tool": .string(tool), "name": "Fix", "state": "waiting", "url": .string(url), "threadID": .string(id)], version: 1)))
        }
        let one = try session("t3", link)
        let two = try session("t3", link.replacingOccurrences(of: "aaaaaaaa", with: "bbbbbbbb"))
        #expect(one.resolvedThreadID == "thread:123")
        #expect(TaskInlineContext(id: "task", sessions: [one]).t3ThreadTitle == "New T3 thread")
        let other = try session("other", link)
        #expect(TaskInlineContext(id: "task", sessions: [other]).t3ThreadTitle == "T3 thread")
        #expect(
            T3Provider.routing(thread: "thread:123", sessions: [one], arguments: ["environmentId"])?["environmentId"] == "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee")
        #expect(T3Provider.routing(thread: "thread:123", sessions: [one], arguments: []) == nil)
        #expect(T3Provider.routing(thread: "thread:123", sessions: [one, two], arguments: ["environmentId"]) == nil)
        #expect(try session("other", link, "x").resolvedThreadID == nil)
        #expect(try session("T3", link, "different").resolvedThreadID == nil)
        #expect(try session("T3", "https://example.test/t3/other").resolvedThreadID == nil)
    }
}
