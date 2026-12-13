#if os(macOS)
import AppKit
import SubstrateCore
import SubstrateRuntime
import SubstrateScreens
import SubstrateUI
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// The app's screens and the design guide's components, drawn by the views
/// the app draws them with, in its UI framework's tests, which run on the
/// Mac with no host app: each must draw, and with SUBSTRATE_GALLERY naming
/// a folder (`mise run apps:gallery`), each is written there as a PNG, at
/// an iPhone's size, an iPad's and a Mac's, in light and in dark.
@MainActor
@Suite struct GalleryTests {
    static let phone = OffscreenDrawing.phone
    static let tall = CGSize(width: 393, height: 1500)
    static let pad = CGSize(width: 1180, height: 820)

    let folder = ProcessInfo.processInfo.environment["SUBSTRATE_GALLERY"].map { URL(fileURLWithPath: $0) }

    func write(_ name: String, _ view: some View, size: CGSize = phone, scheme: ColorScheme = .light) async throws {
        let png = try await OffscreenDrawing.png(view.environment(\.drawsGlass, false), size: size, scheme: scheme)
        #expect(!png.isEmpty)
        guard let folder else { return }
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        try png.write(to: folder.appendingPathComponent("\(name)\(scheme == .dark ? "-dark" : "").png"))
    }

    func both(_ name: String, size: CGSize = phone, _ view: () -> some View) async throws {
        try await write(name, view(), size: size)
        try await write(name, view(), size: size, scheme: .dark)
    }

    // MARK: The core's scenes

    @Test func taskThreadButtons() async throws { try await taskThreadGallery(hasWork: false) }
    @Test func nestedOpenWork() async throws { try await taskThreadGallery(hasWork: true) }

    private func taskThreadGallery(hasWork: Bool) async throws {
        var state = TodayFixtures.state(at: "11:30")
        state.discovery = TodayCore.Discovery(
            present: TodayKinds.linkable, attachmentKind: "~/prep/attachment", t3Start: true, t3Send: true,
            actionFunctions: [
                TodayKinds.t3Start: .init(
                    id: TodayKinds.t3Start, effect: "external", approval: "required",
                    arguments: [
                        .init(name: "project", type: "enum", enumValues: ["store", "portal"]), .init(name: "task"), .init(name: "prompt"),
                    ])
            ])
        let project = Record(
            id: "threads", kind: TodayKinds.list, properties: ["name": "Lantern checkout", "status": "active"], version: 1)
        let proposal = Record(
            id: "first-failure", kind: TodayKinds.task,
            properties: [
                "name": "Check the first failed payment", "status": "proposed", "list": .string("\(TodayKinds.list)/threads"),
                "description": "Mira asked you to find the first failed payment before the team resumes the rollout.",
                "originAt": "2026-11-19T09:40:00Z",
            ], version: 1)
        let note = Record(
            id: "work-first-failure", kind: "~/prep/attachment",
            properties: [
                "target": .string("\(TodayKinds.task)/first-failure"), "phase": "live", "status": "ready", "badge": "Sources",
                "summary": "Check which change first broke the checkout test.",
                "links": [
                    ["id": "note", "kind": "doc", "label": "Test output", "url": "https://example.com/notes"],
                    [
                        "id": "fix", "kind": "pr", "label": "#42 Fix receipt totals", "subtitle": .string(hasWork ? "Open" : "Closed"),
                        "url": "https://github.com/acme/web/pull/42",
                    ],
                    ["id": "chat", "kind": "thread", "label": "Checkout discussion", "url": "https://example.com/discussion"],
                    ["id": "plan", "kind": "doc", "label": "Rollout plan", "url": "https://example.com/plan"],
                ],
            ], version: 1)
        if hasWork {
            let session = Record(
                id: "check", kind: TodayKinds.session,
                properties: [
                    "name": "Reproduce failed checkout", "tool": "T3", "threadID": "t3-check", "state": "waiting",
                    "task": .string("\(TodayKinds.task)/first-failure"),
                    "question": "Should I retry with the staging account?",
                ], version: 1)
            state.windows.openingBindings["task:first-failure"] = "moss-test"
            state.windows.chatThreads = [
                Record(
                    id: "moss-test", kind: TodayKinds.thread,
                    properties: [
                        "agent": .string(TodayKinds.assistant), "subject": "Compare payment logs", "status": "running",
                    ], version: 1)
            ]
            state.linked.records["\(session.kind)/\(session.id)"] = session
        }
        for record in [project, proposal, note] {
            state.linked.records["\(record.kind)/\(record.id)"] = record
        }
        let app = TodayFixtures.present(state, at: "11:30")
        let context = try #require(app.island.taskContexts["first-failure"])
        #expect(context.threadOffers.count == 2)
        #expect(context.t3ThreadTitle == (hasWork ? "New T3 thread" : "T3 thread"))
        #expect(context.mossThreadAction?.label == "Moss thread")
        let actions = PaneActions(chat: { _, _ in }, draftChat: { _, _ in })
        let nav = IslandNav()
        nav.tasksGroupBy = .project
        nav.selectedProjects = ["threads"]
        if !hasWork { nav.flip("tasks-task:first-failure") }
        let paneState = PaneViewState(showsDone: false)
        guard case let .openTasks(page) = app.page(.openTasks) else {
            Issue.record("Expected a task list")
            return
        }
        let list = VStack(alignment: .leading, spacing: 14) {
            IslandTasksTab(app: app, page: page, projects: app.island.taskProjects, scope: .constant(.all))
        }
        .padding(16)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .environment(paneState).environment(nav).environment(\.pane, actions)
        let detail = IslandDetailPanel(app: app, detail: .route(.task("first-failure")), close: {})
            .environment(paneState).environment(nav).environment(\.pane, actions)
        if hasWork {
            let items = TaskOpenItem.items(context)
            #expect(items.map(\.id) == ["session:check", "pr:https://github.com/acme/web/pull/42", "chat:moss:moss-test"])
            var history = context
            history.sessions[0].state = .finished
            history.conversations[0].status = "archived"
            #expect(TaskOpenItem.items(history).map(\.id) == ["pr:https://github.com/acme/web/pull/42"])
            history.sessions[0].state = .failed
            #expect(TaskOpenItem.items(history).first?.id == "session:check")
            history.sessions[0].settledAt = Date(timeIntervalSince1970: 1)
            #expect(TaskOpenItem.items(history).count == 1)
            try await write("open-work", list, size: CGSize(width: 542, height: 490), scheme: .dark)
            try await write("open-work-narrow", list, size: CGSize(width: 375, height: 560), scheme: .dark)
            try await write("open-detail", detail, size: CGSize(width: 500, height: 510), scheme: .dark)
            nav.flip("tasks-task:first-failure")
            try await write("open-drawer", list, size: CGSize(width: 542, height: 630), scheme: .dark)
            return
        }
        guard case let .task(task) = app.page(.task("first-failure")) else {
            Issue.record("Expected the suggested task")
            return
        }
        let overview = TaskInspectorOverview(page: task, context: context)
        let sections = TaskInspectorSections(page: task, overview: overview, context: context, sessions: [])
        #expect(sections.hasExplanation)
        #expect(sections.relatedLinks.count == 1)
        #expect(sections.references.count == 2)
        let keys = ["why", "related", "references", "details"].map { "task-\($0):first-failure" }
        #expect(keys.allSatisfy { !paneState.isOpen($0) })
        try await write("task-list", list, size: CGSize(width: 542, height: 484), scheme: .dark)
        try await write("task-detail", detail, size: CGSize(width: 500, height: 402), scheme: .dark)
        try await write("task-compact-narrow", detail, size: CGSize(width: 375, height: 478), scheme: .dark)
        paneState.toggle(keys[0])
        #expect(!paneState.isOpen("task-why:other"))
        #expect(keys.dropFirst().allSatisfy { !paneState.isOpen($0) })
        try await write("task-why", detail, size: CGSize(width: 500, height: 480), scheme: .dark)
        paneState.toggle(keys[1])
        paneState.toggle(keys[2])
        paneState.toggle(keys[0])
        #expect(paneState.isOpen(keys[1]) && paneState.isOpen(keys[2]))
        #expect(!paneState.isOpen(keys[0]) && !paneState.isOpen(keys[3]))
        try await write("task-expanded", detail, size: CGSize(width: 500, height: 530), scheme: .dark)
        try await write("task-light", detail, size: CGSize(width: 375, height: 580))
        try await write("task-narrow", list, size: CGSize(width: 375, height: 530), scheme: .dark)
    }

    @Test func taskAndProjectWork() async throws {
        var state = TodayFixtures.state(at: "11:30")
        state.discovery = TodayCore.Discovery(
            present: TodayKinds.linkable, attachmentKind: "mneme.rxtx.dev/assistant/attachment", t3Start: true, t3Send: true,
            actionFunctions: [
                TodayKinds.t3Start: .init(
                    id: TodayKinds.t3Start, effect: "external", approval: "required",
                    arguments: [
                        .init(name: "project", type: "enum", enumValues: ["store"]), .init(name: "task"), .init(name: "prompt"),
                    ]),
                TodayKinds.githubRefresh: .init(id: TodayKinds.githubRefresh),
                "mneme.rxtx.dev/assistant/taskcontext": .init(id: "mneme.rxtx.dev/assistant/taskcontext"),
                TodayKinds.githubSubmitReview: .init(id: TodayKinds.githubSubmitReview, approval: "required"),
            ])
        state.discovery?.investigator = true
        let task = Record(
            id: "compare", kind: TodayKinds.task,
            properties: ["name": "Verify the checkout fix", "status": "open", "list": .string("\(TodayKinds.list)/lantern")], version: 1)
        let card = Record(
            id: "work-compare", kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "target": .string("\(TodayKinds.task)/compare"), "phase": "live", "status": "ready", "badge": "Ready",
                "summary": "The fix is live in staging. Mira needs a screenshot before sign-off.",
                "sections": [
                    ["id": "work-next", "title": "Next step", "body": "Capture the receipt after a successful checkout.", "defaultOpen": true],
                    ["id": "work-steps", "title": "Steps", "body": "- Confirmed · Staging deployment\n- Pending · Receipt screenshot", "defaultOpen": true],
                ],
            ], version: 1)
        let session = Record(
            id: "checkout-tests", kind: TodayKinds.session,
            properties: [
                "name": "Checkout smoke tests", "tool": "T3", "list": .string("\(TodayKinds.list)/lantern"), "state": "waiting",
                "question": "Use the staging store?", "at": "2026-11-19T11:27:00Z", "threadID": "smoke",
            ], version: 1)
        let checked = Record(
            id: "deploy", kind: TodayKinds.task,
            properties: ["name": "Deploy the checkout fix to staging", "list": .string("\(TodayKinds.list)/lantern"), "status": "open"], version: 1)
        let proposal = Record(
            id: "review", kind: TodayKinds.patchRequest,
            properties: ["target": .string("\(TodayKinds.task)/deploy"), "decision": "proposed", "diff": ["properties": ["status": "done"]]], version: 1)
        let review = Record(id: "pr", kind: TodayKinds.task, properties: ["name": "Review receipt changes", "status": "open"], version: 1)
        let path = "providers.substrate.reamde.dev/github/pullrequest/fix"
        let url = "https://github.com/acme/web/pull/42"
        let reviewCard = Record(
            id: "work-pr", kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "target": .string("\(TodayKinds.task)/pr"), "phase": "live", "status": "ready", "badge": "Ready",
                "summary": "Mira requested a review of the receipt fix.",
                "links": [["id": "fix", "kind": "pr", "label": "#42 Fix receipts", "record": .string(path), "url": .string(url), "subtitle": "Open"]],
                "actions": [
                    [
                        "kind": "openurl", "id": "work-diff", "label": "Review changes", "url": .string(url + "/files"),
                        "payload": ["pullRequest": .string(path), "taskVersion": 1, "head": .string(String(repeating: "a", count: 40))],
                    ]
                ],
            ], version: 3)
        for record in [task, session, card, checked, proposal, review, reviewCard] {
            state.linked.records["\(record.kind)/\(record.id)"] = record
        }
        let app = TodayFixtures.present(state, at: "11:30")
        #expect(app.island.taskContexts["compare"]?.agentBrief?.contains("Capture the receipt") == true)
        let actions = PaneActions(chat: { _, _ in }, draftChat: { _, _ in })
        #expect(app.island.taskContexts["pr"]?.review?.number == 42)
        guard case let .task(reviewPage) = app.page(.task("pr")) else {
            Issue.record("Missing review task")
            return
        }
        let overview = TaskInspectorOverview(page: reviewPage, context: app.island.taskContexts["pr"])
        #expect(overview.source?.url == url + "/files")
        #expect(!overview.actions.contains { $0.id == "work-diff" })
        #expect(app.island.taskContexts["compare"]?.offers.count == 2)
        for (name, route) in [("task", TodayRoute.task("compare")), ("project", .project("lantern")), ("review", .task("pr")), ("closure", .task("deploy"))] {
            let panel = IslandDetailPanel(app: app, detail: .route(route), close: {})
                .environment(PaneViewState(showsDone: false))
                .environment(IslandNav())
                .environment(\.pane, actions)
            try await write("work-\(name)", panel, size: CGSize(width: 430, height: 590), scheme: .dark)
        }
    }

    /// Every scene the core's fixtures hold, as the app draws it: the day
    /// at a phone's size in light and dark, the whole day drawn long, and
    /// each page the fixture names.
    @Test func everyFixtureDraws() async throws {
        for fixture in TodayFixtures.all {
            try await both("scene-\(fixture.name)") { DayScreen(app: fixture.app) }
            try await write("long-scene-\(fixture.name)", DayScreen(app: fixture.app), size: CGSize(width: 393, height: 3600))
            for route in fixture.routes {
                let name = "scene-\(fixture.name)-\(Self.slug(route))"
                try await both(name) { DayScreen(app: fixture.app, path: [route]) }
                try await write("long-\(name)", DayScreen(app: fixture.app, path: [route]), size: CGSize(width: 393, height: 3000))
            }
        }
    }

    /// What the day's lines were written from, from the core's own day: a
    /// project's timeline by day and by source, a row of updates opened in
    /// the day and on the page of all of them, each item with its links;
    /// and the same with no page read yet, where an item has its record
    /// alone and a source no channel.
    @Test func theSourcesOfTheDaysLinesDraw() async throws {
        let afternoon = TodayFixtures.present(TodayFixtures.state(at: "13:00"), at: "13:00")
        try await both("sources-project-extapi", size: CGSize(width: 393, height: 2500)) { DayScreen(app: afternoon, path: [.project("extapi")]) }
        try await write("sources-project-security", DayScreen(app: afternoon, path: [.project("security")]), size: CGSize(width: 393, height: 2500))
        try await write("sources-wide-project-extapi", DayScreen(app: afternoon, path: [.project("extapi")]), size: CGSize(width: 1180, height: 1900))
        let rows: Set<String> = ["update:security", "update:extapi", "update:lantern"]
        try await both("sources-updates", size: CGSize(width: 393, height: 2200)) { DayScreen(app: afternoon, opened: rows) }
        let waking = TodayFixtures.present(TodayFixtures.state(at: "07:05"), at: "07:05")
        let page = Set(["extapi", "lantern", TodayKinds.unfiled].map(UpdatesGroupView.openID))
        try await write("sources-updates-waking", DayScreen(app: waking, path: [.updates], opened: page), size: CGSize(width: 393, height: 2600))
        let unread = TodayFixtures.present(TodayFixtures.state(at: "13:00") { $0.sources = [:] }, at: "13:00")
        try await write("sources-unread-project-extapi", DayScreen(app: unread, path: [.project("extapi")]), size: CGSize(width: 393, height: 2500))
        try await write("sources-unread-updates", DayScreen(app: unread, opened: rows), size: CGSize(width: 393, height: 2200))
    }

    /// A meeting is eight minutes away and a morning's routines were not
    /// logged: the meeting stands above Next and ends with Join, nothing is
    /// folded away, and a routine is opened in Today's timeline to be logged.
    @Test func aMeetingAboutToStartAndARoutineStillToLogDraw() async throws {
        let unlogged = TodayFixtures.state(at: "07:52") { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.log { state.linked.records[key] = nil }
        }
        let app = TodayFixtures.present(unlogged, at: "07:52")
        let routines = app.pane.today.items.compactMap { item -> Row? in
            if case let .row(row) = item, case .routine = row.body { row } else { nil }
        }
        let routine = try #require(routines.first)
        try await both("waiting-closed", size: CGSize(width: 393, height: 1500)) { DayScreen(app: app) }
        try await write("waiting-open-routine", DayScreen(app: app, opened: ["row:" + routine.id]), size: CGSize(width: 393, height: 2300))
    }

    /// Two doses of a routine were not logged yesterday: the card names
    /// them, each with a tick of its own, over the options for the rest;
    /// and again once one is ticked and the other still waits.
    @Test func whatARoutineLeftYesterdayIsDrawnLineByLine() async throws {
        func missed(_ kind: String, _ id: String) -> Bool {
            kind == TodayKinds.log && (id.hasPrefix("mag_20261118") || id.hasPrefix("omega_20261118"))
        }
        let left = TodayFixtures.state(at: "07:05") { state in
            for (key, record) in state.linked.records where missed(record.kind, record.id) { state.linked.records[key] = nil }
        }
        try await both("yesterday-lines", size: CGSize(width: 393, height: 1500)) {
            DayScreen(app: TodayFixtures.present(left, at: "07:05"), opened: ["row:yesterday"])
        }
        // One of the two was ticked this morning.
        let ticked = TodayFixtures.state(at: "07:05") { state in
            for (key, record) in state.linked.records where missed(record.kind, record.id) {
                if record.id.hasPrefix("mag_") {
                    state.linked.records[key]?.properties["at"] = .string("2026-11-19T07:02:00Z")
                } else {
                    state.linked.records[key] = nil
                }
            }
        }
        try await write(
            "yesterday-lines-one-ticked", DayScreen(app: TodayFixtures.present(ticked, at: "07:05"), opened: ["row:yesterday"]),
            size: CGSize(width: 393, height: 1500))
    }

    /// A hundred suggestions, one row each, are taller than the long
    /// drawing every page gets: this one is drawn to its end.
    @Test func theBacklogPageDrawsDownToItsLastSave() async throws {
        guard let backlog = TodayFixtures.all.first(where: { $0.name == "today-backlog" }) else { return }
        try await write("tall-scene-today-backlog-suggested", DayScreen(app: backlog.app, path: [.suggested]), size: CGSize(width: 393, height: 7200))
    }

    /// What belongs on a meeting and on a suggestion (docs/relevance.md),
    /// from the core's own day. A call with its purpose and three links,
    /// one arranged, one a guess and one a task; a 1:1 with what is open
    /// between the two and what only names the other, closed and opened;
    /// a sync with only what its invitation links; two with no dossier,
    /// one of them written before dossiers were checked. A link while "Not
    /// related" counts down, once it has counted, and the card after it
    /// left. The suggested tasks with what Moss would drop closed and
    /// opened. At an iPhone's size in light and dark, at the narrowest
    /// phone, at a large text size and on an iPad.
    @Test func whatBelongsOnAMeetingAndOnASuggestionDraws() async throws {
        let app = TodayFixtures.present(TodayFixtures.state(at: "11:30"), at: "11:30")
        let page = CGSize(width: 393, height: 1900)
        try await both("relevance-meeting-links", size: page) { DayScreen(app: app, path: [.meeting("euai")]) }
        try await both("relevance-meeting-between", size: page) { DayScreen(app: app, path: [.meeting("tomas")]) }
        try await both("relevance-meeting-between-held-open", size: page) {
            DayScreen(app: app, path: [.meeting("tomas")], opened: ["held:page:tomas"])
        }
        try await write("relevance-meeting-invitation-only", DayScreen(app: app, path: [.meeting("groups")]), size: CGSize(width: 393, height: 1000))
        try await write("relevance-meeting-no-dossier", DayScreen(app: app, path: [.meeting("viktor")]), size: CGSize(width: 393, height: 1000))
        try await write("relevance-meeting-old-dossier", DayScreen(app: app, path: [.meeting("henrik")]), size: CGSize(width: 393, height: 1000))
        // The same meetings as lines of the day, eight minutes before the 1:1, which leads and is drawn in full:
        // each line says its purpose or nothing; and the 19:30 call opened in place, with what only names Tomas.
        let before = TodayFixtures.present(TodayFixtures.state(at: "14:12"), at: "14:12")
        try await both("relevance-day", size: CGSize(width: 393, height: 5200)) { DayScreen(app: before, showsDone: false) }
        try await both("relevance-day-meeting-open", size: CGSize(width: 393, height: 6400)) {
            DayScreen(app: before, opened: ["meeting:euai", "held:tomas"], showsDone: false)
        }
        // "Not related": the button is the way back while it counts, the link is dimmed once it has, and then it is gone.
        let began = Date(timeIntervalSince1970: 1_800_000_000)
        let command = TodayCommand.notRelated(meeting: "euai", link: "l-euai-notes")
        for (name, after) in [("counting", 1.2), ("counted", 4.0)] {
            try await write(
                "relevance-not-related-\(name)",
                DayScreen(app: app, path: [.meeting("euai")], finishing: ([command], began, began.addingTimeInterval(after))), size: page)
        }
        let said = TodayFixtures.state(at: "11:30") { state in
            let record = Record(
                id: "c-notes", kind: TodayKinds.correction,
                properties: [
                    "subject": ["ref": .string("\(TodayKinds.dossier)/euai")], "text": "Not related", "reason": "notrelated", "link": "l-euai-notes",
                ], version: 1)
            state.linked.records["\(record.kind)/\(record.id)"] = record
        }
        try await write("relevance-not-related-gone", DayScreen(app: TodayFixtures.present(said, at: "11:30"), path: [.meeting("euai")]), size: page)
        // Before any page is read, a link opens the record itself.
        let unread = TodayFixtures.present(TodayFixtures.state(at: "11:30") { $0.sources = [:] }, at: "11:30")
        try await write("relevance-unread-meeting-links", DayScreen(app: unread, path: [.meeting("euai")]), size: page)
        // The suggested tasks: ten to answer in the groups of what Moss found, one of them it is not sure of, and
        // three it would drop in the last group, none of them answered until the owner picks.
        let morning = TodayFixtures.present(TodayFixtures.state(at: "08:30"), at: "08:30")
        try await both("relevance-day-suggested-row", size: CGSize(width: 393, height: 1500)) { DayScreen(app: morning, showsDone: false) }
        try await both("relevance-suggested-closed", size: CGSize(width: 393, height: 6000)) { DayScreen(app: morning, path: [.suggested]) }
        try await both("relevance-suggested-open", size: CGSize(width: 393, height: 7400)) {
            DayScreen(app: morning, path: [.suggested], opened: ["suggested:dropped"])
        }
        // One of what Moss would drop answered by the owner: its option is filled, and the page's Save counts it alone.
        let picked = TodayFixtures.present(TodayFixtures.state(at: "08:30") { $0.drafts.suggested["o-maya"] = .notMine }, at: "08:30")
        try await write(
            "relevance-suggested-open-picked", DayScreen(app: picked, path: [.suggested], opened: ["suggested:dropped"]),
            size: CGSize(width: 393, height: 7400))
        try await write("relevance-suggested-merged-task", DayScreen(app: morning, path: [.task("o-farid")]), size: CGSize(width: 393, height: 1400))
        try await write("relevance-suggested-settled-task", DayScreen(app: morning, path: [.task("p-casey")]), size: CGSize(width: 393, height: 1400))
        try await write("relevance-suggested-waiting-task", DayScreen(app: morning, path: [.task("t-stefan")]), size: CGSize(width: 393, height: 1400))
        try await both("relevance-suggested-unsure-task", size: CGSize(width: 393, height: 1400)) { DayScreen(app: morning, path: [.task("p-origin")]) }
        // At the narrowest phone and at a large text size, nothing of a link or of the group is cut.
        let narrow = CGSize(width: 320, height: 2300)
        try await write("relevance-narrow-meeting-links", DayScreen(app: app, path: [.meeting("euai")]), size: narrow)
        try await write("relevance-narrow-meeting-between", DayScreen(app: app, path: [.meeting("tomas")], opened: ["held:page:tomas"]), size: narrow)
        try await write(
            "relevance-narrow-suggested-open", DayScreen(app: morning, path: [.suggested], opened: ["suggested:dropped"]),
            size: CGSize(width: 320, height: 8600))
        try await write(
            "relevance-large-text-meeting-links", DayScreen(app: app, path: [.meeting("euai")]).environment(\.dynamicTypeSize, .accessibility2),
            size: CGSize(width: 393, height: 3600))
        try await write(
            "relevance-large-text-suggested-open",
            DayScreen(app: morning, path: [.suggested], opened: ["suggested:dropped"]).environment(\.dynamicTypeSize, .accessibility2),
            size: CGSize(width: 393, height: 14000))
        // Beside the day on an iPad, and in the columns with the conversation.
        try await both("relevance-wide-ipad-meeting-links", size: CGSize(width: Self.pad.width, height: 1500)) {
            DayScreen(app: app, path: [.meeting("euai")])
        }
        try await write(
            "relevance-wide-ipad-suggested-open", DayScreen(app: morning, path: [.suggested], opened: ["suggested:dropped"]),
            size: CGSize(width: Self.pad.width, height: 5200))
    }

    /// The wide layout from the core's own day, at an iPad's size and a Mac's.
    @Test func theCoreDayDrawsWide() async throws {
        guard let working = TodayFixtures.all.first(where: { $0.name == "today-working" }) else { return }
        try await both("wide-ipad-today-working", size: Self.pad) { DayScreen(app: working.app) }
        try await both("wide-mac-today-working", size: OffscreenDrawing.mac) { DayScreen(app: working.app) }
        if let route = working.routes.first(where: { if case .project = $0 { true } else { false } }) {
            try await write("wide-ipad-today-working-project", DayScreen(app: working.app, path: [route]), size: Self.pad)
        }
    }

    /// The day in the columns a window with the room has (`DayColumns`): an
    /// iPhone Duo opened, an iPad upright and an iPad on its side. In the
    /// app the conversation's column is the chat's own screen; a drawing
    /// has a stand-in for it, so what is drawn is how the columns share the
    /// window: the day with no field of its own, a page over the day where
    /// there are two columns and between them where there are three.
    @Test func theDayDrawsInColumnsWithTheConversationBesideIt() async throws {
        guard let working = TodayFixtures.all.first(where: { $0.name == "today-working" }) else { return }
        func columns(_ path: [TodayRoute] = []) -> some View {
            DayScreen(app: working.app, path: path)
                .environment(\.chatScreen, Self.conversationStandIn)
                .environment(\.chatColumn, true)
        }
        let duo = CGSize(width: 951, height: 669)
        let upright = CGSize(width: 1032, height: 1376)
        let side = CGSize(width: 1376, height: 1032)
        try await both("columns-two-duo-open", size: duo) { columns() }
        try await write("columns-two-ipad-upright", columns(), size: upright)
        try await both("columns-three-ipad", size: side) { columns() }
        try await write("columns-three-ipad-11", columns(), size: CGSize(width: 1210, height: 834))
        if let route = working.routes.first(where: { if case .project = $0 { true } else { false } }) {
            try await write("columns-two-duo-open-project", columns([route]), size: duo)
            try await write("columns-three-ipad-project", columns([route]), size: side)
        }
        // A window too narrow for two keeps the day alone, with its field, though it has a conversation to show.
        try await write("columns-one-duo-closed", columns(), size: CGSize(width: 466, height: 678))
    }

    /// What stands where the chat's own screen does in the app: the
    /// conversation's name, in the room the column gives it.
    static let conversationStandIn = ChatScreen { door, _, _, close, _, _ in
        AnyView(
            VStack(spacing: 8) {
                Text(door.name).font(.headline)
                Text("The conversation, in the chat's own screen").font(.subheadline).foregroundStyle(.secondary)
                if close != nil { Text("Done closes it back to the day's").font(.footnote).foregroundStyle(.secondary) }
            }
            .multilineTextAlignment(.center)
            .padding()
            .frame(maxWidth: .infinity, maxHeight: .infinity))
    }

    static func slug(_ route: TodayRoute) -> String {
        switch route {
        case .priorities: "priorities"
        case .projects: "projects"
        case let .project(id): "project-\(id)"
        case let .person(id): "person-\(id.split(separator: "/").last.map(String.init) ?? id)"
        case let .meeting(id): "meeting-\(id.split(separator: "/").last.map(String.init) ?? id)"
        case let .task(id): "task-\(id)"
        case .plan: "plan"
        case .suggested: "suggested"
        case .openTasks: "tasks"
        case .notWithYou: "not-with-you"
        case .updates: "updates"
        }
    }

    /// Projects inside projects and a task's steps (tasks 6), from the core's
    /// own day: the list of projects as a tree, unfolded and folded; a
    /// project's page with the projects inside it and its tasks with their
    /// steps; the day with a task's row opened and its steps unfolded, and
    /// folded; a task's page with its steps and the field that adds one.
    /// At an iPhone's size, an iPad's and a Mac's, in light and in dark.
    @Test func projectsInsideProjectsAndStepsDraw() async throws {
        let nested = try #require(TodayFixtures.all.first { $0.name == "today-nested" })
        let app = nested.app
        let sizes: [(name: String, page: CGSize, day: CGSize)] = [
            ("phone", CGSize(width: 393, height: 1500), CGSize(width: 393, height: 2600)),
            ("ipad", CGSize(width: Self.pad.width, height: 1500), CGSize(width: Self.pad.width, height: 2400)),
            ("mac", CGSize(width: OffscreenDrawing.mac.width, height: 1500), CGSize(width: OffscreenDrawing.mac.width, height: 2400)),
        ]
        // A row of the day holds its task's steps in its card: the row is opened to draw them.
        let vigil = "row:task:t-vigil"
        for size in sizes {
            let prefix = "nested-\(size.name)"
            try await both("\(prefix)-projects", size: size.page) { DayScreen(app: app, path: [.projects], folded: []) }
            try await both("\(prefix)-projects-folded", size: size.page) {
                DayScreen(app: app, path: [.projects], folded: ["project:home", "project:security"])
            }
            try await both("\(prefix)-project-security", size: size.day) { DayScreen(app: app, path: [.project("security")], folded: []) }
            try await both("\(prefix)-project-home", size: size.page) { DayScreen(app: app, path: [.project("home")], folded: []) }
            try await both("\(prefix)-day", size: size.day) { DayScreen(app: app, opened: [vigil], folded: []) }
            try await both("\(prefix)-task", size: size.day) { DayScreen(app: app, path: [.task("t-vigil")], folded: []) }
        }
        // Folded where the device kept it so: a task's steps in the day, and the passport's on its project's page.
        try await both("nested-phone-day-folded", size: CGSize(width: 393, height: 2600)) {
            DayScreen(app: app, opened: [vigil], folded: ["task:t-vigil"])
        }
        try await both("nested-phone-project-admin-folded", size: CGSize(width: 393, height: 1500)) {
            DayScreen(app: app, path: [.project("admin")], folded: ["task:t-passport"])
        }
        try await both("nested-phone-step", size: CGSize(width: 393, height: 1500)) { DayScreen(app: app, path: [.task("s-egress")], folded: []) }
        // A task typed today, opened to its project: the projects as a tree, each named with its path.
        try await both("nested-phone-project-door", size: CGSize(width: 393, height: 4800)) {
            DayScreen(app: app, opened: ["row:task:m-plumber", "door:task:m-plumber:project"], folded: [])
        }
        // At the narrowest phone, nothing in a tree or a step is cut.
        let narrow = CGSize(width: 320, height: 3400)
        try await write("nested-narrow-day", DayScreen(app: app, opened: [vigil], folded: []), size: narrow)
        try await write("nested-narrow-projects", DayScreen(app: app, path: [.projects], folded: []), size: CGSize(width: 320, height: 1500))
        try await write("nested-narrow-project-security", DayScreen(app: app, path: [.project("security")], folded: []), size: narrow)
        try await write("nested-narrow-task", DayScreen(app: app, path: [.task("t-vigil")], folded: []), size: narrow)
    }

    /// The day with something being finished, at a fixed instant of its
    /// wait, and with what is done shown and hidden.
    @Test func finishingDraws() async throws {
        guard let working = TodayFixtures.all.first(where: { $0.name == "today-working" }) else { return }
        let began = Date(timeIntervalSince1970: 1_800_000_000)
        // The first task of Next: a closed row, in view.
        guard
            let task = working.app.pane.items.compactMap({ item -> Row? in
                if case let .row(row) = item, row.id.hasPrefix("task:"), row.state != .now { row } else { nil }
            }).first
        else { return }
        let command = TodayCommand.done(String(task.id.dropFirst("task:".count)))
        for (name, after) in [("counting", 1.2), ("counted", 4.0)] {
            try await write(
                "finish-\(name)", DayScreen(app: working.app, showsDone: true, finishing: ([command], began, began.addingTimeInterval(after))),
                size: CGSize(width: 393, height: 2600))
        }
        try await both("done-shown", size: CGSize(width: 393, height: 2600)) { DayScreen(app: working.app, showsDone: true) }
        try await write("done-hidden", DayScreen(app: working.app, showsDone: false), size: CGSize(width: 393, height: 2600))
    }

    // MARK: Hand-made scenes

    @Test func theDayAtEachMoment() async throws {
        let scenes: [(String, PanePresentation)] = [
            ("wake", HandScenes.wake), ("gate", HandScenes.gate), ("focus", HandScenes.focus()), ("marked", HandScenes.focus(marked: true)),
            ("interrupt", HandScenes.interrupt()), ("unreachable", HandScenes.interrupt(unchecked: true)),
            ("chosen", HandScenes.interrupt(chosen: true)), ("premeet", HandScenes.premeet), ("closing", HandScenes.closing),
        ]
        for (name, pane) in scenes {
            try await both("hand-\(name)") { DayScreen(app: HandScenes.app(pane)) }
        }
    }

    /// The same scenes drawn long, so what is below the fold is seen too.
    @Test func theDayBelowTheFold() async throws {
        let opened: Set<String> = ["update:security", "earlier"]
        try await write("long-focus", DayScreen(app: HandScenes.app(HandScenes.focus()), opened: opened), size: CGSize(width: 393, height: 3400))
        try await write(
            "long-focus", DayScreen(app: HandScenes.app(HandScenes.focus()), opened: opened), size: CGSize(width: 393, height: 3400), scheme: .dark)
        try await write(
            "long-marked", DayScreen(app: HandScenes.app(HandScenes.focus(marked: true)), opened: ["update:lantern"]),
            size: CGSize(width: 393, height: 2600))
        try await write(
            "long-wake", DayScreen(app: HandScenes.app(HandScenes.wake), opened: ["update:security", "row:y-b12"]),
            size: CGSize(width: 393, height: 3000))
        try await write("long-gate", DayScreen(app: HandScenes.app(HandScenes.gate)), size: CGSize(width: 393, height: 2600))
        try await write("long-premeet", DayScreen(app: HandScenes.app(HandScenes.premeet)), size: CGSize(width: 393, height: 2600))
        try await write("long-closing", DayScreen(app: HandScenes.app(HandScenes.closing)), size: CGSize(width: 393, height: 2400))
        try await write("long-chosen", DayScreen(app: HandScenes.app(HandScenes.interrupt(chosen: true))), size: CGSize(width: 393, height: 2000))
        let asked = AnswerCard(
            id: "a1", heading: "You asked Moss", question: "What can I drop this afternoon?",
            text: "Four slots are double-booked. Henrik and Karim both start at 15:00. Callum at 17:20 sits inside Lantern standup.", state: .done,
            sources: ["Calendar"], button: ButtonPresentation("Close", role: .quiet, command: .closeAnswer("a1")))
        try await both("hand-answer") { DayScreen(app: HandScenes.app(HandScenes.focus(answer: asked))) }
    }

    @Test func everyPageDraws() async throws {
        let app = HandScenes.app(HandScenes.focus())
        let pages: [(String, TodayRoute, CGFloat)] = [
            ("priorities", .priorities, 1500), ("projects", .projects, 1100), ("project", .project("api"), 2600), ("person", .person("tomas"), 1700),
            ("meeting", .meeting("tomas"), 1800), ("task", .task("t-vigil"), 1300), ("plan", .plan, 3400), ("suggested", .suggested, 3400),
            ("updates", .updates, 1700), ("missing", .task("gone"), 852),
        ]
        for (name, route, height) in pages {
            try await both("page-\(name)") { DayScreen(app: app, path: [route]) }
            try await write("long-page-\(name)", DayScreen(app: app, path: [route]), size: CGSize(width: 393, height: height))
        }
        try await write(
            "long-page-plan-open", DayScreen(app: app, path: [.plan], opened: ["plan:more:eu", "plan:flag:c1"]),
            size: CGSize(width: 393, height: 3000))
    }

    /// One wide layout of the same pane, at an iPad's size and a Mac's.
    @Test func theWideLayoutDraws() async throws {
        let app = HandScenes.app(HandScenes.focus())
        try await both("wide-ipad", size: Self.pad) { DayScreen(app: app) }
        try await both("wide-mac", size: OffscreenDrawing.mac) { DayScreen(app: app) }
        try await write("wide-ipad-project", DayScreen(app: app, path: [.project("api")]), size: Self.pad)
        try await write("wide-ipad-plan", DayScreen(app: app, path: [.plan]), size: Self.pad)
        try await write("wide-ipad-suggested", DayScreen(app: app, path: [.suggested]), size: Self.pad)
    }

    /// Large text: rows stack and never clip.
    @Test func largeTextDraws() async throws {
        let app = HandScenes.app(HandScenes.focus())
        try await write(
            "large-text-focus", DayScreen(app: app).environment(\.dynamicTypeSize, .accessibility2), size: CGSize(width: 393, height: 2800))
        try await write(
            "large-text-priorities", DayScreen(app: app, path: [.priorities]).environment(\.dynamicTypeSize, .accessibility2),
            size: CGSize(width: 393, height: 2600))
        // Chips that wrap stand above the list under them, never over it.
        try await write(
            "large-text-guide-options", ComponentSheets.sheet("options").environment(\.dynamicTypeSize, .accessibility2),
            size: CGSize(width: 393, height: 4200))
        try await write(
            "large-text-suggested", DayScreen(app: app, path: [.suggested]).environment(\.dynamicTypeSize, .accessibility2),
            size: CGSize(width: 393, height: 5200))
    }

    /// Settings' own part: the assistant's standing instructions, one on,
    /// one off and one the owner wrote, behind the one line that counts
    /// them, and opened in place to each with all of its words, its switch
    /// and Edit; none; and the editor of one.
    @Test func howMossBehavesDraws() async throws {
        let moss = MossSettings(
            rows: [
                MossSettings.Row(
                    id: "a", text: "Suggest, never act. Every change is a proposal the owner accepts. Never send a message; draft it.", on: true,
                    source: "Came with a package"),
                MossSettings.Row(
                    id: "b", text: "Never estimate how long something takes or whether the day fits. Only real times.", on: false,
                    source: "Came with a package"),
                MossSettings.Row(id: "c", text: "Write to me in British English.", on: true, source: "Yours"),
            ], footer: "These are Moss's instructions wherever it works, not this app's alone.")
        try await both("settings-moss", size: CGSize(width: 393, height: 300)) {
            Form { MossSettingsSection(moss: moss, send: { _ in }, edit: { _ in }) }.formStyle(.grouped)
        }
        try await both("settings-moss-open", size: CGSize(width: 393, height: 900)) {
            Form { MossSettingsSection(moss: moss, opened: true, send: { _ in }, edit: { _ in }) }.formStyle(.grouped)
        }
        try await write(
            "settings-moss-empty",
            Form { MossSettingsSection(moss: MossSettings(empty: "Moss has no standing instructions."), send: { _ in }, edit: { _ in }) }.formStyle(.grouped),
            size: CGSize(width: 393, height: 300))
        try await write("settings-moss-edit", InstructionEditor(moss: moss, row: moss.rows[0]) { _ in }, size: CGSize(width: 393, height: 520))
    }

    // MARK: The design guide's components

    @Test func everyComponentDraws() async throws {
        for (name, height) in ComponentSheets.all {
            try await both("guide-\(name)", size: CGSize(width: 393, height: height)) { ComponentSheets.sheet(name) }
        }
    }
}
#endif
