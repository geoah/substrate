#if os(macOS)
import AppKit
import Foundation
import ImageIO
import SubstrateCore
import SubstrateScreens
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

private struct TestCommandHarness: View {
    var app: TodayPresentation
    var mode: IslandCommandMode = .search
    @State var query: String = ""
    @State var projectID: String? = nil
    @FocusState private var focused: Bool

    var body: some View {
        IslandCommandPalette(
            app: app,
            mode: mode,
            query: $query,
            projectID: $projectID,
            inputFocused: $focused,
            canGoBack: false,
            presentation: .popup,
            availableHeight: 760,
            askMoss: { _ in },
            openSettings: {},
            close: {}
        )
    }
}

private struct TestProjectPickerHarness: View {
    var request: IslandProjectPickerRequest
    @State var query: String = ""
    var presentation: IslandSheetPresentation = .popup
    var canGoBack = false
    @FocusState private var focused: Bool

    var body: some View {
        IslandProjectPickerView(
            request: request,
            query: $query,
            inputFocused: $focused,
            canGoBack: canGoBack,
            presentation: presentation,
            availableHeight: 760,
            back: canGoBack ? {} : nil,
            close: {}
        )
    }
}

/// Integration coverage for Today Island UI:
/// - overlapping meetings stay directly clickable
/// - the three-tab IslandBar + ⌘K + floating Moss chat fit a 375pt iPhone width
/// - all 5 canonical `IslandSheetRoute`s lay out cleanly across width tiers on `IslandSheetFrame`
@MainActor
@Suite struct IslandWaveTests {
    @Test func inspectorShowsOneCurrentStepAndNeverPromotesAWaitingStep() {
        let page = TaskPage(id: "receipt", title: "Confirm checkout", card: .init(id: "receipt", details: "Read the test plan."))
        var work = ContextAttachment(
            id: "work-receipt", phase: .live, badge: "Ready", title: page.title, summary: "Waiting for staging.",
            links: [.init(id: "notes", label: "Test notes", url: "https://example.com/notes")],
            sections: [.init(id: "work-next", title: "Next step", body: "Capture a receipt.\n\nInclude the order number.")])
        func overview() -> TaskInspectorOverview {
            .init(page: page, context: .init(id: page.id, attachments: [work], summary: "Earlier prep"))
        }
        #expect(overview().text(expanded: false) == "Capture a receipt.")
        #expect(overview().text(expanded: true) == work.sections[0].body)
        #expect(overview().source?.label == "Test notes")
        work.badge = "Waiting"
        #expect(overview().summary == "Waiting for staging.")
        work.summary = nil
        #expect(overview().summary == "Read the test plan.")
    }

    @Test func inspectorAvoidsRepeatingTheHeaderAndPreservesTheOriginalSource() {
        var page = TaskPage(id: "t", title: "Review draft", line: "Due today", card: .init(id: "t", details: "Due today"))
        page.card.links = [.init(id: "origin", title: "Mail", label: "Open mail", url: "https://example.com/mail")]
        let context = TaskInlineContext(id: page.id, links: [.init(id: "other", label: "Another record", record: "other")], summary: "  Review draft ")
        let overview = TaskInspectorOverview(page: page, context: context)
        #expect(overview.summary == nil)
        #expect(overview.source?.url == "https://example.com/mail")
        #expect(TaskInspectorOverview(page: page, context: nil).summary == nil)
    }

    @Test func taskSectionsSeparateWorkFromReferencesAndCountEachDestinationOnce() {
        let project = "providers.substrate.reamde.dev/github/pullrequest/receipt"
        let task = TaskPage(id: "checkout", title: "Investigate checkout", card: .init(id: "checkout"))
        let notes = "https://example.com/notes"
        let pr = "https://github.com/acme/web/pull/42"
        let report = "https://example.com/report"
        let work = ContextAttachment(
            id: "work-checkout", phase: .live, title: task.title, summary: "Start with the latest run.",
            links: [
                .init(id: "primary", label: "Notes", url: notes),
                .init(id: "repo", label: "Receipt", kind: .pr, url: pr, record: project),
                .init(id: "diff", label: "Duplicate PR", kind: .pr, url: pr),
                .init(id: "report", label: "Daily report", url: report),
                .init(id: "empty", label: "No destination"),
            ],
            sources: [project, TodayKinds.task + "/checkout"],
            citations: [.init(index: 2, title: "Report", path: "example.com/mail/thread/billing", url: report)])
        var page = task
        page.card.related = [
            .init(id: "step:a", kind: .task, title: "Collect logs", opens: .task("a")),
            .init(id: "duplicate", kind: .task, title: "Collect logs", opens: .task("a")),
            .init(id: "origin:x", kind: .slack, title: "Notes", url: notes),
        ]
        let context = TaskInlineContext(id: page.id, attachments: [work], links: [.init(id: "old", label: "Old", url: "https://example.com/old")])
        let overview = TaskInspectorOverview(page: page, context: context)
        let sections = TaskInspectorSections(page: page, overview: overview, context: context, sessions: [])
        #expect(overview.source?.url == notes)
        #expect(sections.related.map(\.id) == ["step:a"])
        #expect(sections.relatedLinks.map(\.url) == [pr])
        #expect(sections.references.map(\.url) == [report])
        #expect(sections.references.first?.index == 2)
        #expect(!sections.hasExplanation)
    }

    @Test func taskExplanationPreservesProofButSkipsRepeatedTextAndEmptySections() {
        var page = TaskPage(id: "t", title: "Fix checkout", card: .init(id: "t"))
        func sections() -> TaskInspectorSections {
            .init(page: page, overview: .init(page: page, context: nil), context: nil, sessions: [])
        }
        #expect(!sections().hasExplanation)
        #expect(sections().related.isEmpty && sections().references.isEmpty && sections().notes.isEmpty)
        page.suggestion = .init(
            id: page.id, title: page.title, origin: "From notes", quote: "Check the test log.",
            fade: .init(level: 0, label: ""), options: .empty, pending: false)
        page.suggestion?.proof = "Can you check the first failure?"
        #expect(sections().quote == nil)
        #expect(sections().proof == "Can you check the first failure?")
        #expect(sections().hasExplanation)
        // Why Moss would keep it is said first: a suggestion's own answers have no line that says it.
        #expect(sections().reason == nil)
        page.suggestion?.reason = "Mira asked, and nothing since answers it."
        #expect(sections().reason == "Mira asked, and nothing since answers it.")
    }

    /// A suggestion the owner put off is still a row of the Tasks tab, and
    /// is counted neither as suggested nor as an open task: "Suggested"
    /// lists and counts the ones that wait for an answer.
    @Test func aSuggestionThatWasPutOffIsListedInTheTasksTabAndNotCounted() throws {
        func counted(_ mode: IslandTasksMode, putOff: Bool) throws -> (counts: IslandTasksFilterModel.Counts, line: String) {
            let state = TodayFixtures.state(at: "08:20") { state in
                guard putOff else { return }
                state.linked.records["\(TodayKinds.task)/t-stefan"]?.properties["notBefore"] = .string(
                    TodayFixtures.stamp(TodayFixtures.at("00:00", day: 1)))
            }
            let app = TodayFixtures.present(state, at: "08:20")
            let nav = IslandNav()
            nav.tasksMode = mode
            let model = IslandTasksFilterModel(
                app: app, page: try #require(app.island.tasksPage), projects: app.island.taskProjects, nav: nav, scope: .all)
            let counts = model.computeCounts()
            return (counts, model.subtitle(counts: counts))
        }
        let asked = try counted(.open, putOff: false)
        let putOff = try counted(.open, putOff: true)
        #expect(asked.counts.suggested > 1 && asked.counts.accepted + asked.counts.suggested == asked.counts.open)
        #expect(putOff.counts.open == asked.counts.open && putOff.counts.accepted == asked.counts.accepted)
        #expect(putOff.counts.suggested == asked.counts.suggested - 1)
        #expect(putOff.line.hasPrefix("\(asked.counts.accepted) open · \(putOff.counts.suggested) suggested"))
        let row = putOff.counts.groups.flatMap(\.rows).first { $0.id == "t-stefan" }
        #expect(row?.suggested == true && row?.line == "Comes back Fri 20 Nov")
        for listed in [try counted(.suggested, putOff: false), try counted(.suggested, putOff: true)] {
            #expect(listed.counts.total == listed.counts.suggested && listed.counts.groups.flatMap(\.rows).allSatisfy(\.asked))
        }
    }

    @Test func inspectorKeepsTimeSensitiveActionsOutsideTheDisclosure() {
        for state in [TaskCard.PrepCard.State.requested, .countdown, .executing, .failed] {
            #expect(TaskInspectorOverview.needsAttention(TaskCard.PrepCard(taskID: "t", state: state)))
        }
        #expect(!TaskInspectorOverview.needsAttention(TaskCard.PrepCard(taskID: "t", state: .none)))
        for state in [ReplyCard.State.counting, .sending, .doubt] {
            #expect(TaskInspectorOverview.needsAttention(ReplyCard(id: "t", state: state, ask: .init())))
        }
        #expect(!TaskInspectorOverview.needsAttention(ReplyCard(id: "t", ask: .init())))
    }

    @Test func imagePreviewKeepsThePixelsAndDropsImportedMetadata() throws {
        let pixels = try #require(Data(base64Encoded: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="))
        let pixel = try #require(TaskEvidenceControls.decode(pixels))
        let annotated = NSMutableData()
        let writer = try #require(CGImageDestinationCreateWithData(annotated, "public.png" as CFString, 1, nil))
        let note = "private synthetic annotation"
        CGImageDestinationAddImage(writer, pixel, [kCGImagePropertyPNGDictionary: [kCGImagePropertyPNGDescription: note]] as CFDictionary)
        try #require(CGImageDestinationFinalize(writer))
        try #require((annotated as Data).range(of: Data(note.utf8)) != nil)
        let imported = try #require(TaskEvidenceControls.decode(annotated as Data))
        let selection = try #require(TaskEvidenceControls.selection(imported))
        let clean = try #require(selection.png)
        #expect(selection.capturedAt == nil && clean.range(of: Data(note.utf8)) == nil)
        let preview = try #require(TaskEvidenceControls.decode(clean))
        #expect(preview.width == 1 && preview.height == 1)
        let date = TodayFixtures.at("11:30")
        #expect(TaskEvidenceControls.selection(preview, capturedAt: date)?.capturedAt == date)
        #expect(TaskEvidenceControls.decode(Data("invalid".utf8)) == nil)
    }

    private static func size<V: View>(_ view: V, width: CGFloat? = nil) -> CGSize {
        let wrapped = Group {
            if let width {
                view.frame(width: width).fixedSize(horizontal: false, vertical: true)
            } else {
                view.fixedSize()
            }
        }
        return NSHostingView(rootView: wrapped).fittingSize
    }

    @Test func overlappingMeetingsOpenDirectlyAndIgnoreOffTapBlock() {
        let items = HandScenes.tied(toChoose: true)
        guard case let .meeting(first) = items.first, case let .meeting(second) = items.dropFirst().first else {
            Issue.record("Missing tied fixture meetings")
            return
        }
        var flaggedFirst = first
        flaggedFirst.overlapsWith = [second.title]
        var declinedSecond = second
        declinedSecond.off = true
        declinedSecond.overlapsWith = [first.title]

        let state = PaneViewState(showsDone: false)
        let firstView = MeetingRowView(meeting: flaggedFirst)
        let secondView = MeetingRowView(meeting: declinedSecond)

        // Neither row is trapped behind an overlap chooser before tap.
        #expect(state.isOpen("meeting:" + flaggedFirst.id) == false)
        #expect(state.isOpen("meeting:" + declinedSecond.id) == false)

        let firstClosedSize = Self.size(firstView.environment(state), width: 375)
        let secondClosedSize = Self.size(secondView.environment(state), width: 375)
        #expect(firstClosedSize.height > 40 && firstClosedSize.width <= 375)
        #expect(secondClosedSize.height > 40 && secondClosedSize.width <= 375)

        // Toggling each meeting directly opens that meeting card, even when off == true.
        state.toggle("meeting:" + flaggedFirst.id)
        state.toggle("meeting:" + declinedSecond.id)
        #expect(state.isOpen("meeting:" + flaggedFirst.id))
        #expect(state.isOpen("meeting:" + declinedSecond.id))

        let firstOpenSize = Self.size(firstView.environment(state), width: 375)
        let secondOpenSize = Self.size(secondView.environment(state), width: 375)
        #expect(firstOpenSize.height > firstClosedSize.height)
        #expect(secondOpenSize.height > secondClosedSize.height)
    }

    @Test func islandBarThreeTabsAndChatFitNarrowIPhoneWidth() {
        for count in [0, 3] {
            let bar = IslandBar(
                tab: .now,
                tabs: IslandTab.allCases,
                chatOpen: false,
                paletteOpen: false,
                filtersOpen: count > 0,
                activeFilterCount: count,
                pick: { _ in },
                openPalette: {},
                openFilters: {},
                openChat: {}
            )
            .environment(\.horizontalSizeClass, .compact)

            let measured = Self.size(bar)
            #expect(measured.width <= 375, "IslandBar width \(measured.width) (count \(count)) exceeded 375pt iPhone width")
            #expect(measured.height > 40)
        }
    }

    @Test func allThreeTabsPaletteAndInspectorLayoutWithApprovalsStepsAndSessions() {
        var state = TodayFixtures.state(at: "11:30")
        state.approvals = [
            Record(
                id: "ap-wave",
                kind: TodayKinds.approval,
                properties: [
                    "thread": .string("\(TodayKinds.thread)/t1"),
                    "agent": .string("core/agent/\(TodayKinds.assistant)"),
                    "function": .string("substrate.reamde.dev/core/function/providers.substrate.reamde.dev%2Fslack%2Fpostmessage"),
                    "tool": "slack_post_message",
                    "arguments": ["channel": "#eng", "text": "Deploying fix"],
                    "writes": ["substrate.reamde.dev/tasks/task"],
                    "state": "pending",
                ],
                version: 1
            )
        ]
        var exchange = Exchange(
            id: "ex-wave",
            subject: .task("t-keys"),
            scope: "task:t-keys:run:ex-wave",
            question: "Check PR status",
            text: "PR merged cleanly.",
            state: .done,
            at: TodayFixtures.at("11:25"),
            title: "Check PR status",
            actionTitle: "Check status"
        )
        exchange.steps = [
            AgentRunStep(
                id: "s1",
                tool: "slack_read_messages",
                argsSummary: "channel: #eng",
                ok: true,
                startedAt: TodayFixtures.at("11:25"),
                finishedAt: TodayFixtures.at("11:26")
            )
        ]
        state.exchanges = [exchange]
        let waitingRecord = Record(
            id: "s-wave",
            kind: TodayKinds.session,
            properties: [
                "name": "Fix CI pipeline",
                "project": "Substrate",
                "tool": "Claude Code",
                "state": "waiting",
                "at": "2026-11-19T11:28:00Z",
                "question": "Apply migration?",
                "url": "https://app.t3.codes/threads/wave",
            ],
            version: 1
        )
        state.linked.records["\(waitingRecord.kind)/\(waitingRecord.id)"] = waitingRecord
        let runningRecord = Record(
            id: "s-run",
            kind: TodayKinds.session,
            properties: [
                "name": "Run island checks",
                "project": "geoah/lantern",
                "tool": "Claude Code",
                "state": "running",
                "at": "2026-11-19T11:29:00Z",
                "lastLine": "Running tests",
                "url": "https://app.t3.codes/threads/run",
            ],
            version: 1
        )
        state.linked.records["\(runningRecord.kind)/\(runningRecord.id)"] = runningRecord
        let app = TodayFixtures.present(state, at: "11:30")
        #expect(app.island.moss.approvals.contains { $0.id == "approval:ap-wave" })
        #expect(app.island.moss.runs.first?.steps.count == 1)
        #expect(app.island.now.runningSessions.contains { $0.id == "s-run" })
        #expect(app.island.sessionProjects["s-run"]?.id == "lantern")

        let paneState = PaneViewState(showsDone: false)
        let nav = IslandNav()
        for tab in IslandTab.allCases {
            let tabView = ScrollView {
                IslandTabsView(app: app, tab: tab, scope: .constant(.important))
            }
            .environment(paneState)
            .environment(nav)

            let size = Self.size(tabView, width: 420)
            #expect(size.width > 0 && size.height > 0, "Tab \(tab.rawValue) failed to measure")
        }

        let narrowNow = VStack(alignment: .leading, spacing: 14) {
            IslandNowTab(app: app)
        }
        .padding(.horizontal, 14)
        .environment(paneState)
        .environment(nav)
        let narrowSize = Self.size(narrowNow, width: 402)
        #expect(narrowSize.width <= 402 && narrowSize.height > 0)

        let groups = IslandProjectGroup.group(app.island.now.needsYou, preserveItemOrder: true) { $0.project }
        #expect(!groups.isEmpty)
        #expect(groups.filter { $0.id == TodayKinds.unfiled }.allSatisfy { $0.name == "Unlinked" })
        #expect(Set(groups.map(\.id)).count == groups.count)

        for paletteQuery in ["", "review"] {
            let palette = TestCommandHarness(app: app, mode: .search, query: paletteQuery)
                .environment(paneState)
                .environment(nav)
            let paletteSize = Self.size(palette, width: 540)
            #expect(paletteSize.width <= 540 && paletteSize.height > 0 && paletteSize.height <= 600)
        }
        let addCommand = TestCommandHarness(app: app, mode: .add, query: "Write tests")
            .environment(paneState)
            .environment(nav)
        let addSize = Self.size(addCommand, width: 540)
        #expect(addSize.width <= 540 && addSize.height > 0 && addSize.height < 420)

        // Adaptive 1/2/3/4-column breakpoints, visible strip columns, and bar offers.
        #expect(Island.columns(402) == 1 && Island.columns(819) == 1)
        #expect(Island.columns(820) == 2 && Island.columns(834) == 2 && Island.columns(1159) == 2)
        #expect(Island.columns(1160) == 3 && Island.columns(1180) == 3 && Island.columns(1519) == 3)
        #expect(Island.columns(1520) == 4 && Island.columns(1728) == 4)
        #expect(Island.visibleTabColumns(for: 1) == 1)
        #expect(Island.visibleTabColumns(for: 2) == 2)
        #expect(Island.visibleTabColumns(for: 3) == 3)
        #expect(Island.visibleTabColumns(for: 4) == 3)
        #expect(Island.offered(visibleTabColumns: 3).isEmpty)
        #expect(Island.offered(visibleTabColumns: 2) == IslandTab.allCases)
        #expect(Island.offered(visibleTabColumns: 1) == IslandTab.allCases)

        nav.openDetail(.route(.task("t-keys")))
        #expect(nav.selectedRoute == .task("t-keys") && nav.sheetStack.count == 1)
        nav.pushDetail(.route(.meeting("m1")))
        #expect(nav.selectedRoute == .meeting("m1") && nav.sheetStack.count == 2)
        nav.popSheet()
        #expect(nav.selectedRoute == .task("t-keys") && nav.sheetStack.count == 1)
        nav.closeSheet()
        #expect(nav.detail == nil && nav.selectedRoute == nil)

        let taskPanel = IslandDetailPanel(app: app, detail: .route(.task("t-keys")), canGoBack: true, back: {}, close: {})
            .environment(paneState)
            .environment(nav)
        let panelSize = Self.size(taskPanel, width: 480)
        #expect(panelSize.width > 0 && panelSize.height > 0)

        if let firstMeeting = app.island.now.timeline.compactMap({ item -> MeetingRow? in
            if case let .meeting(row) = item { row } else { nil }
        }).first {
            let meetingPanel = IslandDetailPanel(app: app, detail: .route(.meeting(firstMeeting.id)), close: {})
                .environment(paneState)
                .environment(nav)
            let meetingSize = Self.size(meetingPanel, width: 480)
            #expect(meetingSize.width > 0 && meetingSize.height > 0)
        }

        if let firstApproval = app.island.moss.approvals.first {
            let approvalPanel = IslandDetailPanel(app: app, detail: .approval(firstApproval), close: {})
                .environment(paneState)
                .environment(nav)
            let approvalSize = Self.size(approvalPanel, width: 480)
            #expect(approvalSize.width > 0 && approvalSize.height > 0)
        }

        if let firstSession = app.island.now.sessions.first {
            let sessionPanel = IslandDetailPanel(app: app, detail: .session(firstSession), close: {})
                .environment(paneState)
                .environment(nav)
            let sessionSize = Self.size(sessionPanel, width: 480)
            #expect(sessionSize.width > 0 && sessionSize.height > 0 && sessionSize.height < 600)
        } else {
            Issue.record("Missing waiting session fixture")
        }

        if let runningSession = app.island.now.runningSessions.first {
            let runningPanel = IslandDetailPanel(app: app, detail: .session(runningSession), close: {})
                .environment(paneState)
                .environment(nav)
            let runningSize = Self.size(runningPanel, width: 480)
            #expect(runningSize.width > 0 && runningSize.height > 0 && runningSize.height < 600)
        } else {
            Issue.record("Missing running session fixture")
        }
    }

    @Test func rowActionButtonsMatchTickGeometryAndCardBandsStaySquare() {
        let sizes = PaneSizes()
        let joinButton = ButtonPresentation("Join", glyph: .join, role: .primary, wide: true, url: "https://meet.example.com/123")
        let joinSize = Self.size(IslandRowActionButton(button: joinButton, symbol: "video.fill", role: .primary))
        let expectedWidth = IslandRowActionMetrics.slotWidth(sizes)
        #expect(joinSize.width == expectedWidth && joinSize.width <= 34)

        let quietJoin = ButtonPresentation("Join link", glyph: .join, role: .quiet, url: "https://meet.example.com/456")
        let quietJoinSize = Self.size(IslandRowActionButton(button: quietJoin, symbol: "video.fill", role: .secondary))
        #expect(quietJoinSize.width == expectedWidth && quietJoinSize.width <= 34)

        let picker = IslandRowProjectPicker(
            projects: [ProjectChip(id: "p1", name: "Lantern", tile: Tile(initials: "LA", hue: 0))],
            selectedID: nil,
            enabled: true
        ) { _ in }
        let tick = ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .quiet, command: .settleSession(id: "s1"))
        let rowWithThree = IslandRow(
            title: "Unlinked session with long title that wraps cleanly beside three actions",
            line: "Claude Code · Waiting for confirmation",
            assignProject: picker,
            tap: .page,
            action: {},
            lead: { IslandTypeBadge(symbol: "terminal.fill", tone: .caution) },
            accessory: {
                IslandRowActionButton(symbol: Symbol.leaves.systemName, label: "Open in T3", role: .secondary) {}
                IslandRowTick(button: tick)
            }
        )
        .environment(PaneViewState(showsDone: false))
        let threeSize = Self.size(rowWithThree, width: 402)
        #expect(threeSize.width <= 402 && threeSize.height > 40)

        let rowWithJoin = IslandRow(
            title: "Lethe Ways of Working Brainstorm",
            line: "16:00-16:30",
            tap: .page,
            action: {},
            lead: { IslandTypeBadge(symbol: "calendar", tone: .neutral) },
            accessory: {
                IslandRowActionButton(button: joinButton, symbol: "video.fill", role: .primary)
            }
        )
        let joinRowSize = Self.size(rowWithJoin, width: 402)
        #expect(joinRowSize.width <= 402 && joinRowSize.height > 40)

        struct SampleItem: Identifiable { let id: String }
        let groups = [
            IslandProjectGroup(
                id: TodayKinds.unfiled,
                name: "Unlinked",
                tile: nil,
                route: nil,
                suggested: false,
                items: [SampleItem(id: "item-1")]
            )
        ]
        let grouped = IslandGroupedList(groups: groups) { _ in
            IslandRow(
                title: "First row inside card",
                line: "Subtitle",
                tap: .page,
                action: {},
                lead: { IslandTypeBadge(symbol: "terminal.fill", tone: .neutral) },
                accessory: { EmptyView() }
            )
        }
        .frame(width: 320)
        .fixedSize(horizontal: false, vertical: true)
        .environment(\.colorScheme, .light)

        let renderer = ImageRenderer(content: grouped)
        renderer.scale = 1
        guard let cgImage = renderer.cgImage else {
            Issue.record("Failed to render IslandGroupedList image")
            return
        }
        let rep = NSBitmapImageRep(cgImage: cgImage)
        guard let outerCorner = rep.colorAt(x: 1, y: 1), let headerBottomCorner = rep.colorAt(x: 2, y: 32) else {
            Issue.record("Missing pixels in rendered IslandGroupedList")
            return
        }
        #expect(outerCorner.alphaComponent < 0.05)
        #expect(headerBottomCorner.alphaComponent > 0.99 && headerBottomCorner.redComponent < 0.985)

        var overlapApp = TodayFixtures.present(TodayFixtures.state(at: "11:30"), at: "11:30")
        var overlapMeeting = MeetingRow(
            id: "ov-upcoming",
            start: "16:00",
            end: "16:30",
            title: "Overlapping Architecture Sync",
            live: false,
            leads: false,
            off: true,
            card: MeetingCard(join: quietJoin)
        )
        overlapMeeting.overlapsWith = ["Weekly Standup"]
        overlapApp.island.now.timeline.append(.meeting(overlapMeeting))
        let overlapNow = VStack(alignment: .leading, spacing: 14) {
            IslandNowTab(app: overlapApp)
        }
        .padding(.horizontal, 14)
        .environment(PaneViewState(showsDone: false))
        .environment(IslandNav())
        let overlapNowSize = Self.size(overlapNow, width: 402)
        #expect(overlapNowSize.width <= 402 && overlapNowSize.height > 0)
    }

    @Test func tasksTabGroupedModesAndNarrowLayout() {
        #expect(IslandScope.important.label == "Priority projects")
        #expect(IslandScope.noProject.label == "Unlinked")
        let app = TodayFixtures.present(TodayFixtures.state(at: "11:30"), at: "11:30")
        guard case let .openTasks(page) = app.page(.openTasks) else {
            Issue.record("Missing openTasks page fixture")
            return
        }
        let paneState = PaneViewState(showsDone: false)
        let nav = IslandNav()
        for grouping in IslandTasksGrouping.allCases {
            for mode in IslandTasksMode.allCases {
                nav.tasksGroupBy = grouping
                nav.tasksMode = mode
                let view = VStack(alignment: .leading, spacing: 14) {
                    IslandTasksTab(app: app, page: page, projects: app.island.taskProjects, scope: .constant(.all))
                }
                .padding(.horizontal, 14)
                .environment(paneState)
                .environment(nav)
                let measured = Self.size(view, width: 402)
                #expect(
                    measured.width <= 402 && measured.height > 0,
                    "Tasks tab (\(grouping.rawValue)/\(mode.rawValue)) size \(measured) exceeded 402pt width"
                )
            }
        }

        // Multi-select projects + flag filter + separate `IslandFiltersSheet(.tasks)` layout.
        nav.tasksGroupBy = .project
        nav.tasksMode = .open
        nav.selectedProjects = Set(app.island.projectTree.prefix(2).map(\.id))
        nav.tasksFlagFilters = [.urgent, .high]
        let multiView = VStack(alignment: .leading, spacing: 14) {
            IslandTasksTab(app: app, page: page, projects: app.island.taskProjects, scope: .constant(.all))
        }
        .padding(.horizontal, 14)
        .environment(paneState)
        .environment(nav)
        let multiSize = Self.size(multiView, width: 402)
        #expect(multiSize.width <= 402 && multiSize.height > 0)

        let tasksFiltersSheet = IslandFiltersSheet(app: app, scope: .constant(.all), close: {})
            .environment(paneState)
            .environment(nav)
        let filtersSheetSize = Self.size(tasksFiltersSheet, width: 540)
        #expect(filtersSheetSize.width <= 540 && filtersSheetSize.height > 0 && filtersSheetSize.height <= 600)

        let treeList = IslandProjectTreeList(
            projectTree: app.island.activeProjectTree,
            checkState: { option, _ in option.flag != nil ? .on : .off },
            onToggle: { _, _ in }
        )
        let listSize = Self.size(treeList, width: 360)
        #expect(listSize.width <= 360 && listSize.height > 0)

        // Project priorities detail sheet layout at 480pt and narrow 402pt widths.
        for width: CGFloat in [480, 402] {
            let prioritiesSheet = IslandDetailPanel(app: app, detail: .route(.priorities), close: {})
                .environment(paneState)
                .environment(nav)
            let prioritiesSize = Self.size(prioritiesSheet, width: width)
            #expect(prioritiesSize.width <= width && prioritiesSize.height > 0)
        }

        // Flagged row + flagged group header layout cleanly.
        struct FlaggedRowItem: Identifiable { let id: String }
        let flaggedGroups = [
            IslandProjectGroup(
                id: "flagged-1",
                name: "Cloud Migration",
                tile: Tile(initials: "CM", hue: 1),
                route: .project("flagged-1"),
                stripe: Stripe(.medium),
                items: [FlaggedRowItem(id: "r1")]
            )
        ]
        let flaggedList = IslandGroupedList(groups: flaggedGroups) { _ in
            IslandRow(
                title: "Flagged high task inside flagged project",
                line: "High · Due today",
                stripe: Stripe(.high),
                tap: .page,
                action: {},
                lead: { IslandTypeBadge(symbol: Glyph.task.systemName, tone: .accent) },
                accessory: { EmptyView() }
            )
        }
        let flaggedSize = Self.size(flaggedList, width: 402)
        #expect(flaggedSize.width <= 402 && flaggedSize.height > 0)
    }

    @Test func allIslandPillsShareCanonicalHeight() {
        let canonical = IslandPillMetrics.height(PaneSizes())
        let pills: [AnyView] = [
            AnyView(
                IslandControlPill(title: "Focus", count: 1, highlighted: true) {
                    Image(systemName: "scope")
                }
            ),
            AnyView(
                IslandFilterChip(title: "Priority projects") {
                    Image(systemName: "exclamationmark.2")
                } remove: {
                }
            ),
            AnyView(
                IslandFilterChip(title: "External API") {
                    TileView(tile: Tile(initials: "EA", hue: 1), size: .chip)
                } remove: {
                }
            ),
            AnyView(
                IslandFilterChip(title: "High") {
                    IslandFlagSwatch(filter: .high)
                } remove: {
                }
            ),
            AnyView(IslandFilterChip(title: "Suggested") {}),
            AnyView(IslandFilterPill(title: "Open", count: 42, active: true) {}),
            AnyView(
                IslandFilterPill(title: "High", active: false) {
                    IslandFlagSwatch(flag: .high)
                } action: {
                }
            ),
        ]
        for pill in pills {
            let measured = Self.size(pill, width: 320)
            #expect(
                abs(measured.height - canonical) <= 0.5,
                "Expected pill height \(canonical)pt, got \(measured.height)pt"
            )
        }
    }

    @Test func updatesTabGroupedModesAndDetailSheet() throws {
        let navDefaults = IslandNav()
        #expect(navDefaults.updatesGroupBy == .project)

        let app = TodayFixtures.present(TodayFixtures.state(at: "11:30"), at: "11:30")
        guard case let .updates(page) = app.page(.updates) else {
            Issue.record("Missing updates page fixture")
            return
        }
        let paneState = PaneViewState(showsDone: false)
        let nav = IslandNav()
        for grouping in IslandUpdatesGrouping.allCases {
            for filtered in [false, true] {
                nav.updatesGroupBy = grouping
                nav.updatesUnreadOnly = filtered
                nav.selectedProjects = filtered ? Set(app.island.updateProjectTree.prefix(2).map(\.id)) : []
                nav.sourceFilter = filtered ? app.island.updates.entries.compactMap(\.originKind).first : nil
                let view = VStack(alignment: .leading, spacing: 14) {
                    IslandUpdatesTab(
                        page: page,
                        feed: app.island.updates,
                        projects: app.island.updateProjects,
                        scope: .constant(.all),
                        projectTree: app.island.updateProjectTree
                    )
                }
                .padding(.horizontal, 14)
                .environment(paneState)
                .environment(nav)
                let measured = Self.size(view, width: 402)
                #expect(
                    measured.width <= 402 && measured.height > 0,
                    "Updates tab (\(grouping.rawValue)/filtered:\(filtered)) size \(measured) exceeded 402pt width"
                )
            }
        }

        let updatesFiltersSheet = IslandFiltersSheet(app: app, scope: .constant(.all), close: {})
            .environment(paneState)
            .environment(nav)
        let updatesFilterSize = Self.size(updatesFiltersSheet, width: 540)
        #expect(updatesFilterSize.width <= 540 && updatesFilterSize.height > 0 && updatesFilterSize.height <= 600)

        let sampleEntry = try #require(app.island.updates.entries.first)
        for width: CGFloat in [480, 402] {
            let sheet = IslandDetailPanel(app: app, detail: .update(sampleEntry), close: {})
                .environment(paneState)
                .environment(nav)
            let sheetSize = Self.size(sheet, width: width)
            #expect(sheetSize.width <= width && sheetSize.height > 0)
        }
    }

    @Test func needsYouNestedSuggestionsChatPanelAndMossSettingsLayout() throws {
        var state = TodayFixtures.state(at: "11:30")
        state.approvals = [
            Record(
                id: "ap-moss",
                kind: TodayKinds.approval,
                properties: [
                    "thread": .string("\(TodayKinds.thread)/t-moss"),
                    "agent": .string("core/agent/\(TodayKinds.assistant)"),
                    "function": .string("substrate.reamde.dev/core/function/providers.substrate.reamde.dev%2Fslack%2Fpostmessage"),
                    "tool": "slack_post_message",
                    "arguments": ["channel": "#eng", "text": "Deploying fix"],
                    "writes": ["substrate.reamde.dev/tasks/task"],
                    "state": "pending",
                ],
                version: 1
            )
        ]
        state.requests = [
            Record(
                id: "p-flag",
                kind: TodayKinds.patchRequest,
                properties: [
                    "target": .string("\(TodayKinds.task)/t-wei"),
                    "decision": "proposed",
                    "diff": ["properties": ["priority": "high"]],
                    "rationale": "Blocking this week.",
                ],
                version: 1
            ),
            Record(
                id: "p-close",
                kind: TodayKinds.patchRequest,
                properties: [
                    "target": .string("\(TodayKinds.task)/t-wei"),
                    "decision": "proposed",
                    "diff": ["properties": ["status": "done"]],
                    "rationale": "Merged in PR 4188.",
                ],
                version: 1
            ),
            Record(
                id: "p-proj",
                kind: TodayKinds.patchRequest,
                properties: [
                    "target": .string("\(TodayKinds.list)/lantern"),
                    "decision": "proposed",
                    "diff": ["properties": ["priority": "medium"]],
                    "rationale": "Key launch project.",
                ],
                version: 1
            ),
        ]
        var runningExchange = Exchange(
            id: "ex-running",
            subject: .task("t-wei"),
            scope: "task:t-wei:run:ex-running",
            question: "Inspect CI failure",
            text: "Checking workflow logs…",
            state: .writing,
            at: TodayFixtures.at("11:29"),
            title: "Inspect CI failure",
            actionTitle: "Check CI"
        )
        runningExchange.steps = [
            AgentRunStep(
                id: "s-run",
                tool: "github_get_pull_request",
                argsSummary: "repo: lantern, pr: 4188",
                startedAt: TodayFixtures.at("11:29")
            )
        ]
        var doneExchange = Exchange(
            id: "ex-moss",
            subject: .task("t-wei"),
            scope: "task:t-wei:run:ex-moss",
            question: "Check PR 4188 status",
            text: "PR merged cleanly with all checks passing.",
            state: .done,
            at: TodayFixtures.at("11:25"),
            title: "Check PR 4188 status",
            actionTitle: "Check status"
        )
        doneExchange.steps = [
            AgentRunStep(
                id: "s1",
                tool: "github_get_pull_request",
                argsSummary: "repo: lantern, pr: 4188",
                ok: true,
                startedAt: TodayFixtures.at("11:25"),
                finishedAt: TodayFixtures.at("11:26")
            )
        ]
        state.exchanges = [runningExchange, doneExchange]
        let rule = Record(
            id: "rule-moss",
            kind: TodayKinds.rule,
            properties: ["text": "Hold messages from vendors", "scope": "sender", "match": "vendor.example", "effect": "hold", "enabled": true],
            version: 1
        )
        let memory = Record(
            id: "mem-moss",
            kind: TodayKinds.memory,
            properties: ["text": "Prefer concise morning summaries", "active": true, "source": "agent"],
            version: 1
        )
        let instruction = Record(
            id: "inst-moss",
            kind: TodayKinds.instruction,
            properties: ["text": "Never use exclamation marks", "enabled": true, "source": "owner"],
            version: 1
        )
        let codingSession = Record(
            id: "sess-lantern",
            kind: TodayKinds.session,
            properties: [
                "name": "Fix Lantern CI pipeline",
                "project": "geoah/lantern",
                "tool": "t3",
                "state": "waiting",
                "at": "2026-11-19T11:28:00Z",
                "question": "Apply database index migration?",
                "url": "https://app.t3.codes/threads/lantern-ci",
            ],
            version: 1
        )
        for record in [rule, memory, instruction, codingSession] {
            state.linked.records["\(record.kind)/\(record.id)"] = record
        }

        let app = TodayFixtures.present(state, at: "11:30")
        #expect(app.island.moss.sessions.isEmpty)
        #expect(app.island.moss.pendingCount == app.island.moss.approvals.count)
        #expect(app.island.now.approvals.count >= 4)
        #expect(app.island.now.runningRuns.map(\.id) == ["ex-running"])
        let weiNeedsYou = try #require(app.island.now.needsYou.first { $0.recordPath == "\(TodayKinds.task)/t-wei" })
        #expect(weiNeedsYou.suggestedChanges.count == 2)
        let lanternNeedsYou = try #require(app.island.now.needsYou.first { $0.recordPath == "\(TodayKinds.list)/lantern" })
        #expect(lanternNeedsYou.recordSymbol == "folder.fill" && lanternNeedsYou.suggestedChanges.count == 1)
        #expect(app.island.sessions.contains { $0.id == "sess-lantern" })
        #expect(app.island.sessionProjects["sess-lantern"]?.id == "lantern")

        let paneState = PaneViewState(showsDone: false)
        let nav = IslandNav()

        let nowView = VStack(alignment: .leading, spacing: 14) {
            IslandNowTab(app: app)
        }
        .padding(.horizontal, 14)
        .environment(paneState)
        .environment(nav)
        let nowMeasured = Self.size(nowView, width: 402)
        #expect(nowMeasured.width <= 402 && nowMeasured.height > 0)

        for width: CGFloat in [402, 680] {
            let dayChatPanel = IslandChatPanel(
                about: nil, subtitle: "Thu 19 Nov", onOpenSettings: {}, close: {},
                conversation: {
                    Text("Day chat body")
                        .padding()
                        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                })
            let dayMeasured = Self.size(dayChatPanel, width: width)
            #expect(dayMeasured.width <= width && dayMeasured.height >= 320)

            let scopedPanel = IslandChatPanel(
                about: "Review Wei's refactor, PR 4188", close: {},
                conversation: {
                    Text("Conversation body")
                        .padding()
                        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                })
            let scopedMeasured = Self.size(scopedPanel, width: width)
            #expect(scopedMeasured.width <= width && scopedMeasured.height >= 320)
        }

        let sampleRun = try #require(app.island.moss.runs.first)
        let patchApproval = try #require(weiNeedsYou.suggestedChanges.first)
        for width: CGFloat in [402, 480] {
            for detail: IslandDetail in [.mossSettings, .playbooks, .run(sampleRun), .approval(patchApproval), .route(.project("lantern"))] {
                let panel = IslandDetailPanel(app: app, detail: detail, close: {})
                    .environment(paneState)
                    .environment(nav)
                let measured = Self.size(panel, width: width)
                #expect(measured.width <= width && measured.height > 0, "Detail \(detail.id) failed at width \(width)")
            }
        }

        if case let .openTasks(tasksPage) = app.page(.openTasks) {
            for mode in IslandTasksMode.allCases {
                nav.tasksMode = mode
                let tasksView = VStack(alignment: .leading, spacing: 14) {
                    IslandTasksTab(app: app, page: tasksPage, projects: app.island.taskProjects, scope: .constant(.all))
                }
                .padding(.horizontal, 14)
                .environment(paneState)
                .environment(nav)
                let measured = Self.size(tasksView, width: 402)
                #expect(measured.width <= 402 && measured.height > 0, "Tasks mode \(mode.rawValue) failed layout")
            }
        } else {
            Issue.record("Missing openTasks fixture")
        }
    }

    @Test func chatSheetProjectPickerSheetAndDetailProjectButtonsLayout() throws {
        var state = TodayFixtures.state(at: "11:30")
        let codingSession = Record(
            id: "sess-picker",
            kind: TodayKinds.session,
            properties: [
                "name": "Ship project picker",
                "project": "geoah/lantern",
                "tool": "t3",
                "state": "waiting",
                "at": "2026-11-19T11:28:00Z",
                "question": "Ready to verify?",
                "url": "https://app.t3.codes/threads/picker",
            ],
            version: 1
        )
        state.linked.records["\(codingSession.kind)/\(codingSession.id)"] = codingSession
        let app = TodayFixtures.present(state, at: "11:30")
        let tree = app.island.assignableProjectTree
        #expect(!tree.isEmpty)

        for width: CGFloat in [375, 402, 540] {
            let sheetChat = IslandChatPanel(about: nil, subtitle: "Thu 19 Nov", presentation: .nativeSheet, onOpenSettings: {}, close: {}) {
                Text("Sheet conversation body")
                    .padding()
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            }
            .frame(width: width, height: 640)
            let measured = Self.size(sheetChat)
            #expect(measured.width <= width && measured.height <= 640)
        }

        let nav = IslandNav()
        var picked: String? = "initial"
        let sampleID = try #require(tree.first?.id)
        let assignRequest = IslandProjectPickerRequest(
            title: "Assign project",
            itemTitle: "Long task title that should truncate cleanly on iPhone widths",
            projectTree: tree,
            selectedID: nil
        ) { picked = $0 }
        let changeRequest = IslandProjectPickerRequest(
            title: "Change project",
            itemTitle: "Assigned task",
            projectTree: tree,
            selectedID: sampleID
        ) { picked = $0 }
        let multiRequest = IslandProjectPickerRequest(
            title: "Choose projects",
            itemTitle: "Tasks",
            projectTree: tree,
            mode: .multi(
                selected: { nav.selectedProjects },
                countForOption: nil,
                onToggle: { nav.selectedProjects = $0 }
            )
        )

        nav.presentProjectPicker(assignRequest)
        #expect(nav.sheet?.id == "picker:\(assignRequest.id.uuidString)")
        assignRequest.select(sampleID)
        #expect(picked == sampleID)
        assignRequest.select(nil)
        #expect(picked == nil)

        for width: CGFloat in [375, 540] {
            for request in [assignRequest, changeRequest, multiRequest] {
                let sheet = TestProjectPickerHarness(request: request)
                    .frame(width: width, height: 640)
                let measured = Self.size(sheet)
                #expect(measured.width <= width && measured.height <= 640)
            }
        }

        let paneState = PaneViewState(showsDone: false)
        for width: CGFloat in [375, 480] {
            let taskDetail = IslandDetailPanel(app: app, detail: .route(.task("t-keys")), close: {})
                .environment(paneState)
                .environment(nav)
            let taskSize = Self.size(taskDetail, width: width)
            #expect(taskSize.width <= width && taskSize.height > 0)

            if let session = app.island.now.sessions.first {
                let sessionDetail = IslandDetailPanel(app: app, detail: .session(session), close: {})
                    .environment(paneState)
                    .environment(nav)
                let sessionSize = Self.size(sessionDetail, width: width)
                #expect(sessionSize.width <= width && sessionSize.height > 0)
            } else {
                Issue.record("Missing waiting session fixture for detail layout test")
            }
        }
    }

    @Test func multiColumnAdaptiveLayoutAndDockedPanels() throws {
        let app = TodayFixtures.present(TodayFixtures.state(at: "11:30"), at: "11:30")
        let paneState = PaneViewState(showsDone: false)
        let nav = IslandNav()

        // Horizontal strip sliding math (`Now + Tasks` <-> `Tasks + Updates`), clamping, and range spans.
        #expect(Island.visibleTabs(leading: .now, visible: 2) == [.now, .tasks])
        #expect(Island.visibleRange(leading: .now, visible: 2) == 0 ... 1)
        #expect(Island.targetLeadingTab(for: .tasks, current: .now, visible: 2) == .now)
        #expect(Island.targetLeadingTab(for: .updates, current: .now, visible: 2) == .tasks)
        #expect(Island.visibleTabs(leading: .tasks, visible: 2) == [.tasks, .updates])
        #expect(Island.visibleRange(leading: .tasks, visible: 2) == 1 ... 2)
        #expect(Island.targetLeadingTab(for: .now, current: .tasks, visible: 2) == .now)
        #expect(Island.clampLeading(.updates, visible: 2) == .tasks)
        #expect(Island.clampLeading(.tasks, visible: 3) == .now)

        nav.openDetail(.route(.priorities), from: .updates)
        #expect(nav.tab == .updates)
        #expect(Island.targetLeadingTab(for: nav.tab, current: .now, visible: 2) == .tasks)

        // Multi-tab sliding lens inside IslandBar at narrow & 2-column widths.
        for activeRange in [0 ... 1, 1 ... 2] {
            let phoneBar = IslandBar(
                tab: .now,
                activeRange: activeRange,
                tabs: IslandTab.allCases,
                chatOpen: false,
                paletteOpen: false,
                pick: { _ in },
                openPalette: {},
                openFilters: {},
                openChat: {}
            )
            .environment(\.horizontalSizeClass, .compact)
            let phoneBarSize = Self.size(phoneBar)
            #expect(phoneBarSize.width <= 375 && phoneBarSize.height > 40)

            let compactBar = IslandBar(
                tab: .now,
                activeRange: activeRange,
                tabs: IslandTab.allCases,
                chatOpen: false,
                paletteOpen: false,
                compactPalette: true,
                pick: { _ in },
                openPalette: {},
                openFilters: {},
                openChat: {}
            )
            let barSize = Self.size(compactBar)
            #expect(barSize.width <= 409 && barSize.height > 40)
        }

        // Island-expanding popup detail panel & chat panel across narrow and wide widths.
        var popupDetails: [IslandDetail] = [.route(.task("t-keys")), .route(.priorities), .mossSettings, .playbooks]
        if let meeting = app.island.now.timeline.compactMap({ item -> MeetingRow? in
            if case let .meeting(row) = item { row } else { nil }
        }).first {
            popupDetails.append(.route(.meeting(meeting.id)))
        }
        if let update = app.island.updates.entries.first {
            popupDetails.append(.update(update))
        }
        if let session = app.island.sessions.first {
            popupDetails.append(.session(session))
        }
        for width: CGFloat in [390, 540] {
            for detail in popupDetails {
                let panel = IslandDetailPanel(app: app, detail: detail, presentation: .popup, close: {})
                    .environment(paneState)
                    .environment(nav)
                    .frame(width: width, height: 760)
                let measured = Self.size(panel)
                #expect(measured.width <= width && measured.height <= 760)
            }
            let popupChat = IslandChatPanel(about: nil, subtitle: "Thu 19 Nov", presentation: .popup, onOpenSettings: {}, close: {}) {
                Text("Island expanding chat panel")
                    .padding()
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            }
            .frame(width: width, height: 760)
            let chatMeasured = Self.size(popupChat)
            #expect(chatMeasured.width <= width && chatMeasured.height <= 760)
        }

        // Static columns render cleanly across 1/2/3/4-column widths (with and without open chat popup).
        let canvasSizes: [CGSize] = [
            CGSize(width: 402, height: 874),
            CGSize(width: 834, height: 1194),
            CGSize(width: 1180, height: 820),
            CGSize(width: 1194, height: 834),
            CGSize(width: 1600, height: 960),
        ]
        for size in canvasSizes {
            for openChat in [nil, app.pane.composer.chat] {
                let screen = DayScreen(app: app, asking: openChat, alwaysIsland: true)
                    .frame(width: size.width, height: size.height)
                let measured = Self.size(screen)
                #expect(measured.width <= size.width && measured.height <= size.height)
            }
        }
    }

    @Test func deduplicatedUpdateSubtitlesAndDayScreenWithNoticesRenderCleanly() {
        #expect(IslandUpdateEntry.sourceDetail(kindLabel: "Slack", source: "Slack") == nil)
        #expect(IslandUpdateEntry.sourceDetail(kindLabel: "Slack", source: "Slack, #api-alerts.") == "#api-alerts")

        let app = TodayFixtures.present(TodayFixtures.state(at: "11:30"), at: "11:30")
        let paneState = PaneViewState(showsDone: false)
        let nav = IslandNav()
        let updatesPageView = IslandTabsView(
            app: app,
            tab: .updates,
            scope: .constant(.all),
            addsWindowControlsRoom: false,
            addsTopEdgeFade: false
        )
        .environment(paneState)
        .environment(nav)
        let measuredUpdates = Self.size(updatesPageView, width: 393)
        #expect(measuredUpdates.width <= 393 && measuredUpdates.height > 0)

        for size in [CGSize(width: 393, height: 852), CGSize(width: 834, height: 1194), CGSize(width: 1440, height: 900)] {
            let screenWithNotices = DayScreen(app: app, alwaysIsland: true) {
                Text("2 changes need you")
            }
            .frame(width: size.width, height: size.height)
            let measured = Self.size(screenWithNotices)
            #expect(measured.width <= size.width && measured.height <= size.height)
        }

        // Closing dark ground renders cleanly with open sheet across compact/medium/wide.
        let closingApp = TodayFixtures.present(TodayFixtures.state(at: "22:15"), at: "22:15")
        for size in [CGSize(width: 393, height: 852), CGSize(width: 1200, height: 820)] {
            let closingScreen = DayScreen(app: closingApp, asking: closingApp.pane.composer.chat, alwaysIsland: true)
                .frame(width: size.width, height: size.height)
            let measured = Self.size(closingScreen)
            #expect(measured.width <= size.width && measured.height <= size.height)
        }
    }

    @Test func islandSheetFrameFittedVsFilledSizingAndRouteStackSemantics() throws {
        // 1. Fitted mode hugs short body cleanly without geometry-reader round-trips.
        let shortFrame = IslandSheetFrame(
            eyebrow: "Test",
            title: "Short sheet",
            presentation: .popup,
            bodyMode: .fitted(),
            availableHeight: 760,
            hasBottom: true,
            close: {},
            lead: { IslandTypeBadge(symbol: "checkmark.circle", tone: .neutral) },
            headerTrailing: { EmptyView() },
            headerAction: { EmptyView() },
            bodyContent: {
                Text("One compact line")
                    .padding(18)
            },
            bottomContent: {
                Text("Footer")
                    .padding(12)
            }
        )
        let shortMeasured = Self.size(shortFrame, width: 540)
        #expect(shortMeasured.width <= 540 && shortMeasured.height > 100 && shortMeasured.height < 260)

        // 2. Fitted mode caps tall content cleanly via ViewThatFits -> ScrollView fallback.
        let tallFrame = IslandSheetFrame(
            eyebrow: "Test",
            title: "Tall sheet",
            presentation: .popup,
            bodyMode: .fitted(),
            availableHeight: 760,
            hasBottom: false,
            close: {},
            lead: { IslandTypeBadge(symbol: "checkmark.circle", tone: .neutral) },
            headerTrailing: { EmptyView() },
            headerAction: { EmptyView() },
            bodyContent: {
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(0 ..< 45, id: \.self) { index in
                        Text("Row item \(index) with enough copy to exceed window height")
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                .padding(18)
            },
            bottomContent: { EmptyView() }
        )
        let tallMeasured = Self.size(tallFrame, width: 540)
        #expect(tallMeasured.width <= 540 && tallMeasured.height <= 600 && tallMeasured.height > 300)

        // 3. Filled mode spans popup height cap for transcripts.
        let filledFrame = IslandSheetFrame(
            eyebrow: "Moss",
            title: "Chat",
            presentation: .popup,
            bodyMode: .filled,
            availableHeight: 760,
            close: {},
            lead: { IslandTypeBadge(symbol: "sparkles", tone: .moss) },
            headerTrailing: { EmptyView() },
            headerAction: { EmptyView() },
            bodyContent: { Text("Conversation") },
            bottomContent: { EmptyView() }
        )
        let filledMeasured = Self.size(filledFrame, width: 540)
        #expect(filledMeasured.width <= 540 && filledMeasured.height >= 450 && filledMeasured.height <= 600)

        // 4. Unified stack semantics, id-based equality, dismissal classes, and Esc precedence.
        let nav = IslandNav()
        let pickerReq = IslandProjectPickerRequest(title: "Choose", projectTree: [], selectedID: nil) { _ in }
        nav.openDetail(.route(.task("t-keys")))
        #expect(nav.sheetStack.count == 1)
        // Pushing the same route ID does not create a duplicate stack frame.
        nav.pushDetail(.route(.task("t-keys")))
        #expect(nav.sheetStack.count == 1)

        nav.presentProjectPicker(pickerReq, push: true)
        #expect(nav.sheetStack.count == 2)
        nav.projectSearchQuery = "abc"
        #expect(nav.sheet?.dismissal == .transient)
        #expect(nav.sheet?.prefersLargeDetent == true)

        // All 5 sheet routes dismiss on outside tap.
        let allRoutes: [IslandSheetRoute] = [
            .detail(.route(.task("t-keys"))),
            .chat(id: UUID()),
            .command(.search),
            .filters,
            .projectPicker(pickerReq),
        ]
        #expect(allRoutes.allSatisfy { $0.dismissal == .transient })

        // Esc step 1: clears non-empty search query before popping.
        #expect(nav.handleEscape() == true)
        #expect(nav.projectSearchQuery.isEmpty && nav.sheetStack.count == 2)

        // Esc step 2: pops project picker back to task detail.
        #expect(nav.handleEscape() == true)
        #expect(nav.sheetStack.count == 1 && nav.selectedRoute == .task("t-keys"))

        // Esc step 3: closes final route.
        #expect(nav.handleEscape() == true)
        #expect(nav.sheet == nil && nav.sheetStack.isEmpty)
        #expect(nav.handleEscape() == false)

        // 5. Shared FilterModels & IslandGlobalFilterModel filter Now/Tasks/Updates consistently and reset cleanly.
        var filterState = TodayFixtures.state(at: "11:30")
        filterState.approvals = [
            Record(
                id: "ap-global",
                kind: TodayKinds.approval,
                properties: [
                    "thread": .string("\(TodayKinds.thread)/t1"),
                    "agent": .string("core/agent/\(TodayKinds.assistant)"),
                    "function": .string("substrate.reamde.dev/core/function/providers.substrate.reamde.dev%2Fslack%2Fpostmessage"),
                    "tool": "slack_post_message",
                    "arguments": ["channel": "#eng", "text": "Ready"],
                    "writes": ["substrate.reamde.dev/tasks/task"],
                    "state": "pending",
                ],
                version: 1
            )
        ]
        let app = TodayFixtures.present(filterState, at: "11:30")
        let tasksPage = try #require(
            {
                if case let .openTasks(p) = app.page(.openTasks) { p } else { nil }
            }()
        )
        #expect(IslandTasksMode.allCases == [.open, .suggested, .waiting])
        nav.tasksMode = .waiting
        nav.tasksFlagFilters = [.high]
        let tasksModel = IslandTasksFilterModel(app: app, page: tasksPage, projects: app.island.taskProjects, nav: nav, scope: .important)
        let taskCounts = tasksModel.computeCounts()
        #expect(tasksModel.activeCount > 0)
        #expect(!tasksModel.subtitle(counts: taskCounts).isEmpty)

        // Global model filters Needs you by source and project, and resets all shared fields.
        nav.sourceFilter = .agentRun
        nav.tasksFlagFilters.removeAll()
        let agentFiltered = IslandGlobalFilterModel(app: app, nav: nav, scope: .all)
        let agentMatches = app.island.now.needsYou.filter { agentFiltered.matchesNeedsYou($0) }
        #expect(!agentMatches.isEmpty && agentMatches.allSatisfy { $0.originKind == .agentRun })

        if let firstProject = app.island.now.needsYou.compactMap(\.project).first {
            nav.sourceFilter = nil
            nav.selectedProjects = [firstProject.id]
            let projFiltered = IslandGlobalFilterModel(app: app, nav: nav, scope: .all)
            let projMatches = app.island.now.needsYou.filter { projFiltered.matchesNeedsYou($0) }
            #expect(!projMatches.isEmpty && projMatches.allSatisfy { $0.project?.id == firstProject.id })
        }

        nav.updatesUnreadOnly = true
        nav.updatesGroupBy = .time
        nav.tasksGroupBy = .flat
        nav.sourceFilter = .slack
        var scopeState = IslandScope.important
        IslandGlobalFilterModel.reset(nav: nav, scope: Binding(get: { scopeState }, set: { scopeState = $0 }))
        #expect(
            nav.tasksMode == .open
                && nav.tasksFlagFilters.isEmpty
                && nav.tasksGroupBy == .project
                && nav.updatesGroupBy == .project
                && !nav.updatesUnreadOnly
                && nav.sourceFilter == nil
                && nav.selectedProjects.isEmpty
                && scopeState == .all
        )

        // 6. Panel blur setting defaults to true and renders cleanly in Settings.
        let suiteName = "today.test.panels.\(UUID().uuidString)"
        let testDefaults = try #require(UserDefaults(suiteName: suiteName))
        testDefaults.removePersistentDomain(forName: suiteName)
        let sectionSize = Self.size(Form { IslandPanelSettingsSection(store: testDefaults) }.formStyle(.grouped), width: 420)
        #expect(sectionSize.width <= 420 && sectionSize.height > 30)
        #expect((testDefaults.object(forKey: Island.blurBackdropKey) as? Bool) ?? true == true)
        testDefaults.removePersistentDomain(forName: suiteName)
    }

    @Test func islandSheetFrameFittedHugsContentInsideFullHeightContainer() throws {
        var sheetSize: CGSize = .zero
        var bodyFrame: CGRect = .zero
        let frame = IslandSheetFrame(
            eyebrow: "Test",
            title: "A wrapped title that takes multiple lines inside the sheet header",
            canGoBack: false,
            presentation: .popup,
            bodyMode: .fitted(),
            availableHeight: 760,
            hasBottom: true,
            close: {},
            lead: { IslandTypeBadge(symbol: "checkmark.circle", tone: .neutral, size: 32) },
            headerTrailing: { EmptyView() },
            headerAction: { EmptyView() },
            bodyContent: {
                Text("Short body line")
                    .padding(16)
                    .frame(maxWidth: .infinity, alignment: .topLeading)
                    .background(
                        GeometryReader { proxy in
                            Color.clear
                                .onAppear { bodyFrame = proxy.frame(in: .named("sheet-space")) }
                                .onChange(of: proxy.frame(in: .named("sheet-space"))) { _, frame in bodyFrame = frame }
                        }
                    )
            },
            bottomContent: {
                Text("Footer")
                    .padding(12)
            }
        )
        .coordinateSpace(name: "sheet-space")
        .background(
            GeometryReader { proxy in
                Color.clear
                    .onAppear { sheetSize = proxy.size }
                    .onChange(of: proxy.size) { _, size in sheetSize = size }
            }
        )

        let host = NSHostingView(
            rootView: ZStack(alignment: .bottom) {
                Color.clear.frame(width: 900, height: 900)
                frame
            }
        )
        host.frame = NSRect(x: 0, y: 0, width: 900, height: 900)
        for _ in 0 ..< 4 {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        }
        #expect(sheetSize.height > 120 && sheetSize.height < 320)
        #expect(bodyFrame.height > 20 && bodyFrame.height < 90)
        #expect(bodyFrame.minY < 160)
    }

    @Test func unifiedColumnHeadersAndFilterPrioritiesNavigation() throws {
        let headers: [(String, AnyView)] = [
            ("Now", AnyView(IslandHeader(title: "Now", line: "Sunday 6 December"))),
            ("Now nil subtitle", AnyView(IslandHeader(title: "Now", line: nil))),
            (
                "Tasks",
                AnyView(
                    IslandHeader(title: "Tasks", line: "67 open · 34 suggested · 7 waiting") {
                        IslandIconButton(symbol: "plus", label: "Add a task", action: {})
                    }
                )
            ),
            (
                "Updates enabled",
                AnyView(
                    IslandHeader(title: "Updates", line: "16 new · 3 earlier") {
                        IslandIconButton(symbol: "checkmark", label: "Mark all read", disabled: false, action: {})
                    }
                )
            ),
            (
                "Updates disabled",
                AnyView(
                    IslandHeader(title: "Updates", line: "All read") {
                        IslandIconButton(symbol: "checkmark", label: "Mark all read", disabled: true, action: {})
                    }
                )
            ),
        ]
        let heights = headers.map { label, view in (label, Self.size(view, width: 360).height) }
        let baseline = try #require(heights.first?.1)
        #expect(baseline > 0)
        for (label, height) in heights {
            #expect(
                abs(height - baseline) <= 0.5,
                "Expected unified header height ~\(baseline)pt for \(label), got \(height)pt"
            )
        }

        let app = TodayFixtures.present(TodayFixtures.state(at: "11:30"), at: "11:30")
        let tasksPage = try #require(
            {
                if case let .openTasks(p) = app.page(.openTasks) { p } else { nil }
            }()
        )
        let updatesPage = try #require(
            {
                if case let .updates(p) = app.page(.updates) { p } else { nil }
            }()
        )
        let paneState = PaneViewState(showsDone: false)
        let nav = IslandNav()

        for width: CGFloat in [402, 480] {
            for grouping in [IslandTasksGrouping.project, .flat, .priority] {
                nav.tasksGroupBy = grouping
                let tasksView = VStack(alignment: .leading, spacing: 14) {
                    IslandTasksTab(app: app, page: tasksPage, projects: app.island.taskProjects, scope: .constant(.all))
                }
                .padding(.horizontal, 14)
                .environment(paneState)
                .environment(nav)
                let tasksSize = Self.size(tasksView, width: width)
                #expect(tasksSize.width <= width && tasksSize.height > 0)
            }

            let updatesView = VStack(alignment: .leading, spacing: 14) {
                IslandUpdatesTab(
                    page: updatesPage,
                    feed: app.island.updates,
                    projects: app.island.updateProjects,
                    scope: .constant(.all),
                    projectTree: app.island.updateProjectTree
                )
            }
            .padding(.horizontal, 14)
            .environment(paneState)
            .environment(nav)
            let updatesSize = Self.size(updatesView, width: width)
            #expect(updatesSize.width <= width && updatesSize.height > 0)

            let filtersSheet = IslandFiltersSheet(app: app, scope: .constant(.all), close: {})
                .environment(paneState)
                .environment(nav)
            let filtersSize = Self.size(filtersSheet, width: width)
            #expect(filtersSize.width <= width && filtersSize.height > 0)
        }

        // Project Priorities is pushed onto the Filters sheet stack and unwinds cleanly on Esc.
        nav.openSheet(.filters, from: .tasks)
        #expect(nav.sheet == .filters && nav.sheetStack.count == 1)
        nav.pushSheet(.detail(.route(.priorities)))
        #expect(nav.sheetStack.count == 2 && nav.detail == .route(.priorities))
        #expect(nav.handleEscape() == true)
        #expect(nav.sheet == .filters && nav.sheetStack.count == 1)
    }

    @Test func unifiedPriorityAndAdditiveProjectFiltering() throws {
        var state = TodayFixtures.state(at: "11:30")
        let urgentTask = Record(
            id: "t-urgent-nf",
            kind: TodayKinds.task,
            properties: [
                "name": "Emergency Northfield restart",
                "list": .string("\(TodayKinds.list)/northfield"),
                "status": "open",
                "priority": "urgent",
            ],
            version: 1
        )
        state.linked.records["\(urgentTask.kind)/\(urgentTask.id)"] = urgentTask
        let app = TodayFixtures.present(state, at: "11:30")
        let tasksPage = try #require(
            {
                if case let .openTasks(p) = app.page(.openTasks) { p } else { nil }
            }()
        )
        let updatesPage = try #require(
            {
                if case let .updates(p) = app.page(.updates) { p } else { nil }
            }()
        )

        func taskIDs(_ nav: IslandNav, scope: IslandScope) -> Set<String> {
            let counts = IslandTasksFilterModel(
                app: app,
                page: tasksPage,
                projects: app.island.taskProjects,
                nav: nav,
                scope: scope
            ).computeCounts()
            return Set(counts.groups.flatMap(\.rows).map(\.id))
        }

        // 1. Priority-only with includeProjectPriority = true covers both item-priority and project-priority items/updates.
        let nav = IslandNav()
        nav.tasksFlagFilters = [.high]
        nav.includeProjectPriority = true
        let highAndProjects = taskIDs(nav, scope: .all)
        #expect(highAndProjects.contains("t-vigil"))
        #expect(highAndProjects.contains("t-budget"))
        #expect(!highAndProjects.contains("t-tally"))

        let highUpdates = IslandUpdatesFilterModel(
            page: updatesPage,
            feed: app.island.updates,
            projects: app.island.updateProjects,
            projectTree: app.island.updateProjectTree,
            nav: nav,
            scope: .all
        ).computeCounts()
        let updateTreeByID = Dictionary(app.island.updateProjectTree.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        let highUpdateProjects = Set((highUpdates.newItems + highUpdates.earlierItems).map { IslandProjectOption.key($0.projectID) })
        #expect(!highUpdateProjects.isEmpty)
        #expect(highUpdateProjects.allSatisfy { islandProjectMatchesPriority($0, byID: updateTreeByID, priorities: [.high]) })

        // Child project inherits Low priority from ancestor (`appliances` -> `kitchen`).
        nav.tasksFlagFilters = [.low]
        let lowAndProjects = taskIDs(nav, scope: .all)
        #expect(lowAndProjects.contains("t-dishwasher"))

        // 2. Priority-only with includeProjectPriority = false narrows strictly to item-level priority.
        nav.tasksFlagFilters = [.high]
        nav.includeProjectPriority = false
        let highItemsOnly = taskIDs(nav, scope: .all)
        #expect(highItemsOnly.contains("t-vigil"))
        #expect(!highItemsOnly.contains("t-budget"))

        // 3. Specific unprioritized project + Urgent/High priority in .either mode unions them.
        nav.selectedProjects = ["tally"]
        nav.tasksFlagFilters = [.urgent, .high]
        nav.priorityCombineMode = .either
        let tallyPlusUrgentHigh = taskIDs(nav, scope: .all)
        #expect(tallyPlusUrgentHigh.contains("t-tally"))
        #expect(tallyPlusUrgentHigh.contains("t-contrib"))
        #expect(tallyPlusUrgentHigh.contains("t-urgent-nf"))
        #expect(tallyPlusUrgentHigh.contains("t-vigil"))
        #expect(!tallyPlusUrgentHigh.contains("t-proxy"))
        #expect(!tallyPlusUrgentHigh.contains("t-budget"))

        let globalEither = IslandGlobalFilterModel(app: app, nav: nav, scope: .all)
        let needsYouIDs = Set(app.island.now.needsYou.filter { globalEither.matchesNeedsYou($0) }.map(\.id))
        #expect(needsYouIDs.contains("urgent:t-urgent-nf"))

        // 4. Priority projects scope + Urgent/High priority in .either mode includes priority projects + urgent/high elsewhere.
        nav.selectedProjects.removeAll()
        let scopedEither = taskIDs(nav, scope: .important)
        #expect(scopedEither.contains("t-budget"))
        #expect(scopedEither.contains("t-lin"))
        #expect(scopedEither.contains("t-worktop"))
        #expect(scopedEither.contains("t-urgent-nf"))
        #expect(scopedEither.contains("t-vigil"))

        // 5. .both mode narrows strictly to intersection inside selected projects.
        nav.selectedProjects = ["security"]
        nav.tasksFlagFilters = [.high]
        nav.priorityCombineMode = .both
        let securityHighOnly = taskIDs(nav, scope: .all)
        #expect(securityHighOnly.contains("t-vigil"))
        #expect(!securityHighOnly.contains("t-proxy"))
        #expect(!securityHighOnly.contains("p-vendor"))

        // 6. Source filter stays ANDed even in .either mode.
        nav.priorityCombineMode = .either
        let sourceKind = try #require(tasksPage.everything.flatMap(\.rows).first { $0.id == "t-tally" }?.originKind ?? .task)
        nav.sourceFilter = sourceKind
        let filteredWithSource = IslandTasksFilterModel(
            app: app,
            page: tasksPage,
            projects: app.island.taskProjects,
            nav: nav,
            scope: .all
        ).computeCounts().groups.flatMap(\.rows)
        #expect(filteredWithSource.allSatisfy { $0.originKind == sourceKind })

        // 7. Reset restores priorityCombineMode and includeProjectPriority defaults.
        var scopeState: IslandScope = .important
        nav.includeProjectPriority = false
        nav.priorityCombineMode = .both
        IslandGlobalFilterModel.reset(nav: nav, scope: Binding(get: { scopeState }, set: { scopeState = $0 }))
        #expect(nav.priorityCombineMode == .either)
        #expect(nav.includeProjectPriority == true)
        #expect(scopeState == .all)

        // 8. UI components render within expected dimensions across combine and priority-only states.
        let paneState = PaneViewState(showsDone: false)
        nav.selectedProjects = ["tally"]
        nav.tasksFlagFilters = [.urgent, .high]
        nav.priorityCombineMode = .either
        let combinedSheet = IslandFiltersSheet(app: app, scope: .constant(.all), close: {})
            .environment(paneState)
            .environment(nav)
        let combinedSheetSize = Self.size(combinedSheet, width: 540)
        #expect(combinedSheetSize.width <= 540 && combinedSheetSize.height > 0 && combinedSheetSize.height <= 600)

        let activeBar = IslandGlobalActiveFilterBar(app: app, scope: .constant(.all))
            .environment(paneState)
            .environment(nav)
        let activeBarSize = Self.size(activeBar, width: 480)
        #expect(activeBarSize.width <= 480 && activeBarSize.height > 0)

        nav.selectedProjects.removeAll()
        let priorityOnlySheet = IslandFiltersSheet(app: app, scope: .constant(.all), close: {})
            .environment(paneState)
            .environment(nav)
        let priorityOnlySize = Self.size(priorityOnlySheet, width: 402)
        #expect(priorityOnlySize.width <= 402 && priorityOnlySize.height > 0)

        for width: CGFloat in [402, 480] {
            for route in [TodayRoute.project("tally"), .priorities] {
                let panel = IslandDetailPanel(app: app, detail: .route(route), close: {})
                    .environment(paneState)
                    .environment(nav)
                let panelSize = Self.size(panel, width: width)
                #expect(panelSize.width <= width && panelSize.height > 0)
            }
        }
    }

    @Test func scheduleNeverFilteredByFocusAndFocusStatePersists() throws {
        // 1. Schedule & Earlier today stay invariant regardless of project/priority/combine focus.
        let baseApp = TodayFixtures.present(TodayFixtures.state(at: "11:30"), at: "11:30")
        var scheduleOnlyApp = baseApp
        scheduleOnlyApp.island.now.needsYou = []
        scheduleOnlyApp.island.now.runningSessions = []
        scheduleOnlyApp.island.now.runningRuns = []

        #expect(
            scheduleOnlyApp.island.now.timeline.contains { item in
                if case let .meeting(meeting) = item { meeting.project == nil } else { false }
            }
        )

        let paneState = PaneViewState(showsDone: false)
        func measureNow(_ configure: (IslandNav) -> Void, scope: IslandScope) -> CGSize {
            let nav = IslandNav()
            configure(nav)
            let view = VStack(alignment: .leading, spacing: 14) {
                IslandNowTab(app: scheduleOnlyApp, scope: .constant(scope))
            }
            .padding(.horizontal, 14)
            .environment(paneState)
            .environment(nav)
            return Self.size(view, width: 402)
        }

        let baselineSize = measureNow({ _ in }, scope: .all)
        #expect(baselineSize.width <= 402 && baselineSize.height > 100)

        let focusVariants: [(IslandScope, (IslandNav) -> Void)] = [
            (.important, { _ in }),
            (
                .all,
                { nav in
                    nav.selectedProjects = ["tally"]
                    nav.tasksFlagFilters = [.high]
                    nav.priorityCombineMode = .either
                }
            ),
            (
                .closed,
                { nav in
                    nav.selectedProjects = ["nonexistent-project"]
                    nav.tasksFlagFilters = [.low]
                    nav.priorityCombineMode = .both
                }
            ),
        ]
        for (variantScope, configure) in focusVariants {
            let measured = measureNow(configure, scope: variantScope)
            #expect(
                abs(measured.height - baselineSize.height) <= 0.5,
                "Expected Schedule/Earlier today height \(baselineSize.height)pt to remain unchanged under focus, got \(measured.height)pt"
            )
        }

        // 2. Focus state persists cleanly across IslandNav instances and resets persist too.
        let suiteName = "today.test.focus.\(UUID().uuidString)"
        let testDefaults = try #require(UserDefaults(suiteName: suiteName))
        testDefaults.removePersistentDomain(forName: suiteName)
        defer { testDefaults.removePersistentDomain(forName: suiteName) }

        let nav1 = IslandNav(storage: testDefaults)
        nav1.selectedProjects = ["tally", "security"]
        nav1.sourceFilter = .githubPR
        nav1.tasksMode = .waiting
        nav1.tasksGroupBy = .priority
        nav1.tasksFlagFilters = [.urgent, .high]
        nav1.priorityCombineMode = .both
        nav1.includeProjectPriority = false
        nav1.updatesGroupBy = .time
        nav1.updatesUnreadOnly = true

        let nav2 = IslandNav(storage: testDefaults)
        #expect(nav2.selectedProjects == ["tally", "security"])
        #expect(nav2.sourceFilter == .githubPR)
        #expect(nav2.tasksMode == .waiting)
        #expect(nav2.tasksGroupBy == .priority)
        #expect(nav2.tasksFlagFilters == [.urgent, .high])
        #expect(nav2.priorityCombineMode == .both)
        #expect(nav2.includeProjectPriority == false)
        #expect(nav2.updatesGroupBy == .time)
        #expect(nav2.updatesUnreadOnly == true)

        var scopeState: IslandScope = .important
        IslandGlobalFilterModel.reset(nav: nav2, scope: Binding(get: { scopeState }, set: { scopeState = $0 }))
        let nav3 = IslandNav(storage: testDefaults)
        #expect(nav3.selectedProjects.isEmpty)
        #expect(nav3.sourceFilter == nil)
        #expect(nav3.tasksMode == .open)
        #expect(nav3.tasksGroupBy == .project)
        #expect(nav3.tasksFlagFilters.isEmpty)
        #expect(nav3.priorityCombineMode == .either)
        #expect(nav3.includeProjectPriority == true)
        #expect(nav3.updatesGroupBy == .project)
        #expect(nav3.updatesUnreadOnly == false)
    }

    @Test func nestedProjectHierarchySubtasksHorizonClashesAndInspectorBriefFitWidthTiers() throws {
        var state = TodayFixtures.state(at: "11:30")
        state.discovery = Discovery(
            present: TodayKinds.linkable,
            projectBriefKind: "mneme.rxtx.dev/assistant/projectbrief",
            scheduledActions: true,
            t3Start: true,
            t3Send: true,
            actionFunctions: [:]
        )
        let parentList = Record(id: "l-root", kind: TodayKinds.list, properties: ["name": "Engineering", "priority": "high"], version: 1)
        let childList = Record(
            id: "l-app", kind: TodayKinds.list,
            properties: ["name": "Today App", "parent": .string("\(TodayKinds.list)/l-root")], version: 1)
        let parentTask = Record(
            id: "t-nested", kind: TodayKinds.task,
            properties: ["name": "Ship nested tasks view", "status": "open", "list": .string("\(TodayKinds.list)/l-app"), "dueDay": "2026-11-19"],
            version: 1)
        let stepTask = Record(
            id: "t-sub", kind: TodayKinds.task,
            properties: [
                "name": "Wire inline fold chevron", "status": "open", "parent": .string("\(TodayKinds.task)/t-nested"),
                "list": .string("\(TodayKinds.list)/l-app"),
            ],
            version: 1)
        let brief = Record(
            id: "l-app", kind: "mneme.rxtx.dev/assistant/projectbrief",
            properties: [
                "project": .string("\(TodayKinds.list)/l-app"),
                "status": "ready",
                "stateBand": "needsyou",
                "stateWord": "Needs you",
                "summary": "Nested UI ready; review PR #99.",
                "nextMove": "Approve PR #99 and test narrow layouts.",
                "citations": .array([.object(["index": 1, "title": "PR #99", "url": "https://github.com/acme/repo/pull/99"])]),
                "openPRs": .array([
                    .object(["number": 99, "repo": "acme/repo", "title": "Nested Today UI", "checks": "passing", "reviewState": "review_required"])
                ]),
                "activeThreads": .array([.object(["id": "th-9", "title": "UI Sync", "channel": "#today", "waitingOnMe": true, "summary": "Ready for QA"])]),
                "keyDocs": .array([.object(["id": "d-1", "title": "Proposal 113", "kind": "doc", "url": "https://docs.example/113"])]),
            ],
            version: 1)
        let emergent = Record(
            id: "emergent", kind: "mneme.rxtx.dev/assistant/projectbrief",
            properties: [
                "status": "ready",
                "stateBand": "needs_you",
                "stateWord": "Unfiled build alert",
                "summary": "Nightly runner reported a timeout.",
                "nextMove": "Check build logs.",
            ],
            version: 1)
        let scheduled = Record(
            id: "sa-wave", kind: TodayKinds.scheduledAction,
            properties: [
                "label": "Bump priority tomorrow", "state": "scheduled", "enabled": true,
                "runAt": "2026-11-19T17:00:00Z", "subject": .string("\(TodayKinds.task)/t-nested"),
                "actionKind": "patch", "actionSummary": "Priority -> high",
            ],
            version: 1)
        let t3Session = Record(
            id: "dev-geoah:s-wave", kind: TodayKinds.session,
            properties: [
                "name": "Nested tasks refactor", "tool": "t3", "host": "dev-geoah",
                "list": .string("\(TodayKinds.list)/l-app"), "state": "waiting", "threadID": "th-wave",
                "at": "2026-11-19T11:25:00Z",
                "links": .array([.string("\(TodayKinds.task)/t-nested")]),
            ],
            version: 1)

        for rec in [parentList, childList, parentTask, stepTask, brief, emergent, scheduled, t3Session] {
            state.linked.records["\(rec.kind)/\(rec.id)"] = rec
        }
        let m1 = Record(
            id: "mw-1", kind: TodayKinds.appleEvent,
            properties: [
                "eventTitle": "Architecture Sync",
                "startDate": .string(TodayFixtures.stamp(TodayFixtures.at("14:00"))),
                "endDate": .string(TodayFixtures.stamp(TodayFixtures.at("14:45"))),
                "isAllDay": false,
            ], version: 1)
        let m2 = Record(
            id: "mw-2", kind: TodayKinds.appleEvent,
            properties: [
                "eventTitle": "1:1 Sync",
                "startDate": .string(TodayFixtures.stamp(TodayFixtures.at("14:15"))),
                "endDate": .string(TodayFixtures.stamp(TodayFixtures.at("15:00"))),
                "isAllDay": false,
            ], version: 1)
        state.discovery?.appleEvents = true
        state.windows.meetings = [m1, m2]

        let app = TodayFixtures.present(state, at: "11:30")
        let tasksPage = try #require(
            {
                if case let .openTasks(p) = app.page(.openTasks) { p } else { nil }
            }())
        let paneState = PaneViewState(showsDone: false)
        let nav = IslandNav()
        nav.flip("tasks-task:t-nested")

        for width: CGFloat in [375, 402, 480] {
            for grouping in [IslandTasksGrouping.project, .horizon] {
                nav.tasksGroupBy = grouping
                let tasksView = VStack(alignment: .leading, spacing: 14) {
                    IslandTasksTab(app: app, page: tasksPage, projects: app.island.taskProjects, scope: .constant(.all))
                }
                .padding(.horizontal, 14)
                .environment(paneState)
                .environment(nav)
                let measured = Self.size(tasksView, width: width)
                #expect(measured.width <= width && measured.height > 0)
            }

            let nowView = VStack(alignment: .leading, spacing: 14) {
                IslandNowTab(app: app, scope: .constant(.all))
            }
            .padding(.horizontal, 14)
            .environment(paneState)
            .environment(nav)
            let nowMeasured = Self.size(nowView, width: width)
            #expect(nowMeasured.width <= width && nowMeasured.height > 0)

            for detail: IslandDetail in [.route(.project("l-app")), .route(.task("t-nested"))] {
                let inspector = IslandDetailPanel(app: app, detail: detail, presentation: .popup, close: {})
                    .environment(paneState)
                    .environment(nav)
                let inspectorMeasured = Self.size(inspector, width: width)
                #expect(inspectorMeasured.width <= width && inspectorMeasured.height > 0)
            }
        }
    }

    @Test func updatesTabShowsFocusedBriefsOpenWorkAndThumbsSuggestedCountdown() throws {
        var state = TodayFixtures.state(at: "11:30")
        state.linked.records = state.linked.records.filter { !$0.key.hasPrefix("\(TodayKinds.digest)/") }

        let parent = Record(
            id: "l-sec", kind: TodayKinds.list,
            properties: ["name": "Security", "active": true, "flag": "high"], version: 1)
        let soc2 = Record(
            id: "l-audit", kind: TodayKinds.list,
            properties: ["name": "Audit", "active": true, "parent": .string("\(TodayKinds.list)/l-sec")], version: 1)
        let euai = Record(
            id: "l-euai", kind: TodayKinds.list,
            properties: ["name": "EU AI", "active": true], version: 1)
        let extapi = Record(
            id: "l-extapi", kind: TodayKinds.list,
            properties: ["name": "External API", "active": true], version: 1)

        let socTask = Record(
            id: "t-soc2", kind: TodayKinds.task,
            properties: ["name": "Finalize SOC 2 evidence pack", "status": "open", "list": .string("\(TodayKinds.list)/l-audit")],
            version: 1)
        let euSuggestion = Record(
            id: "p-euai", kind: TodayKinds.task,
            properties: [
                "name": "Review AI Act conformity draft", "status": "proposed",
                "list": .string("\(TodayKinds.list)/l-euai"), "from": "Compliance bot",
            ],
            version: 1)
        let socBrief = Record(
            id: "l-audit", kind: "mneme.rxtx.dev/assistant/projectbrief",
            properties: [
                "project": .string("\(TodayKinds.list)/l-audit"),
                "status": "ready",
                "stateBand": "needs_you",
                "stateWord": "Needs review",
                "summary": "Teammate PR open [1] and evidence ready.",
                "nextMove": "Review Maria's PR #412.",
                "citations": .array([.object(["index": 1, "title": "SOC 2 evidence", "path": .string("\(TodayKinds.task)/t-soc2")])]),
                "openPRs": .array([
                    .object([
                        "number": 412, "repo": "acme/sec", "title": "SOC 2 logging", "author": "maria", "checks": "passing", "reviewState": "review_required",
                    ])
                ]),
                "activeThreads": .array([
                    .object(["id": "th-soc", "title": "Auditor Q&A", "channel": "#soc2", "waitingOnMe": true, "summary": "Confirm cadence"])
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
                "summary": "Partner sandbox green.",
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
        let updatesPage = try #require(app.island.updatesPage)
        let nav = IslandNav()
        let paneState = PaneViewState(showsDone: false)

        // All active projects with briefs / open items populate Updates even with zero digest items.
        let modelAll = IslandUpdatesFilterModel(
            app: app,
            page: updatesPage,
            feed: app.island.updates,
            projects: app.island.updateProjects,
            projectTree: app.island.updateProjectTree,
            nav: nav,
            scope: .all
        )
        let allCounts = modelAll.computeCounts()
        #expect(Set(allCounts.matchingStatuses.map(\.id)).isSuperset(of: ["l-audit", "l-euai", "l-extapi"]))
        #expect(modelAll.subtitle(counts: allCounts)?.contains("project") == true)

        // Filtering Updates specifically to SOC 2 keeps SOC 2's living brief, non-owner PR, thread & task.
        nav.selectProject("l-audit")
        let socCounts = IslandUpdatesFilterModel(
            app: app,
            page: updatesPage,
            feed: app.island.updates,
            projects: app.island.updateProjects,
            projectTree: app.island.updateProjectTree,
            nav: nav,
            scope: .all
        ).computeCounts()
        #expect(socCounts.matchingStatuses.map(\.id) == ["l-audit"])

        for width: CGFloat in [375, 480] {
            for grouping in [IslandUpdatesGrouping.project, .time] {
                nav.updatesGroupBy = grouping
                let view = VStack(alignment: .leading, spacing: 14) {
                    IslandUpdatesTab(
                        app: app,
                        page: updatesPage,
                        feed: app.island.updates,
                        projects: app.island.updateProjects,
                        scope: .constant(.all),
                        projectTree: app.island.updateProjectTree
                    )
                }
                .padding(.horizontal, 14)
                .environment(paneState)
                .environment(nav)
                let measured = Self.size(view, width: width)
                #expect(measured.width <= width && measured.height > 0)
            }
        }

        // Thumbs up/down symbols and countdown/undo button rendering on suggested task rows.
        #expect(Symbol.thumbsUp.systemName == "hand.thumbsup")
        #expect(Symbol.thumbsDown.systemName == "hand.thumbsdown")
        #expect(allCounts.matchingStatuses.allSatisfy { $0.proposals.isEmpty })
        let euStatus = try #require(updatesPage.projectStatuses.first { $0.id == "l-euai" })
        let suggestedRow = try #require(euStatus.proposals.compactMap(\.suggestedTask).first)
        let began = Date(timeIntervalSince1970: 1_800_000_000)
        paneState.frozen = began
        paneState.send(.row(task: suggestedRow.id, .wontDo)) { _ in }
        paneState.frozen = began.addingTimeInterval(1.2)
        let countdownAccessory = IslandTaskRowAccessory(row: suggestedRow)
            .environment(paneState)
        let accessorySize = Self.size(HStack { countdownAccessory }, width: 120)
        #expect(accessorySize.width > 0 && accessorySize.height > 0)
    }

    @Test func projectPickerTopSearchAndTopAlignedTreeLayoutCleanly() {
        let tree = [
            IslandProjectOption(id: "l-audit", name: "SOC 2", active: true, opens: .project("l-audit")),
            IslandProjectOption(id: "l-euai", name: "EU AI", active: true, opens: .project("l-euai")),
        ]
        var picked: String? = "l-audit"
        let request = IslandProjectPickerRequest(
            title: "Choose project",
            eyebrow: "New task",
            itemTitle: "Draft policy review",
            projectTree: tree,
            selectedID: picked
        ) { picked = $0 }

        for presentation in [IslandSheetPresentation.popup, .nativeSheet] {
            for query in ["", "EU AI", "missing"] {
                let sheet = TestProjectPickerHarness(request: request, query: query, presentation: presentation)
                    .frame(width: 375, height: 640)
                let measured = Self.size(sheet)
                #expect(measured.width <= 375 && measured.height <= 640 && measured.height > 0)
            }
        }
    }

    @Test func redesignThreeColumnsPlaybooksAndInlineContextsLayoutAndFilterCleanly() throws {
        #expect(IslandTab.now.rawValue == "now" && IslandTab.now.title == "Today")
        #expect(IslandTasksMode.allCases == [.open, .suggested, .waiting])

        var state = TodayFixtures.state(at: "11:30")
        state.discovery = Discovery(
            present: TodayKinds.linkable,
            projectBriefKind: "mneme.rxtx.dev/assistant/projectbrief",
            attachmentKind: "mneme.rxtx.dev/assistant/attachment",
            playbookKind: "mneme.rxtx.dev/assistant/playbook",
            t3Start: true,
            t3Send: true,
            actionFunctions: [:]
        )
        let parent = Record(id: "l-refl", kind: TodayKinds.list, properties: ["name": "Reflection", "active": true], version: 1)
        let child = Record(
            id: "l-sec", kind: TodayKinds.list,
            properties: ["name": "Security", "active": true, "parent": .string("\(TodayKinds.list)/l-refl")], version: 1)
        let openTask = Record(
            id: "t-sec-open", kind: TodayKinds.task,
            properties: [
                "name": "Audit SSO tokens", "status": "open", "list": .string("\(TodayKinds.list)/l-sec"),
                "url": "https://github.com/acme/sec/pull/101",
            ], version: 1)
        let subtask = Record(
            id: "t-sec-sub", kind: TodayKinds.task,
            properties: [
                "name": "Rotate signing key", "status": "open", "parent": .string("\(TodayKinds.task)/t-sec-open"),
                "list": .string("\(TodayKinds.list)/l-sec"),
            ], version: 1)
        let propTask = Record(
            id: "t-sec-prop", kind: TodayKinds.task,
            properties: [
                "name": "Add SAML audit alert", "status": "proposed", "list": .string("\(TodayKinds.list)/l-sec"),
            ], version: 1)
        let secBrief = Record(
            id: "l-sec", kind: "mneme.rxtx.dev/assistant/projectbrief",
            properties: [
                "project": .string("\(TodayKinds.list)/l-sec"),
                "status": "ready",
                "stateBand": "active",
                "stateWord": "Active",
                "summary": "SSO token audit underway.",
                "nextMove": "Verify signing key rotation.",
                "openPRs": .array([
                    .object(["number": 101, "repo": "acme/sec", "title": "Rotate SSO tokens", "checks": "passing", "reviewState": "approved"])
                ]),
            ], version: 1)
        let emergent = Record(
            id: "emergent", kind: "mneme.rxtx.dev/assistant/projectbrief",
            properties: [
                "status": "ready",
                "stateBand": "needsyou",
                "stateWord": "Emergent signal",
                "summary": "Spike in auth retries on edge gateway.",
                "nextMove": "Inspect edge auth logs.",
            ], version: 1)
        let attMeeting = Record(
            id: "att-meet-1", kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "target": "providers.substrate.reamde.dev/google/calendarevent/m-int",
                "phase": "pre",
                "status": "ready",
                "badge": "Prepped",
                "title": "Candidate Briefing",
                "summary": "Review distributed systems architecture.",
                "links": .array([.object(["id": "l-ashby", "label": "Ashby", "kind": "ashby", "url": "https://ashby.example/1"])]),
                "sections": .array([.object(["id": "s-q", "title": "Questions", "body": "- Ask about consensus", "copyable": true, "defaultOpen": true])]),
                "actions": .array([.object(["id": "a-mneme", "kind": "mnemechat", "label": "Ask Mneme", "prompt": "Brief me"])]),
            ], version: 1)
        let attQueued = Record(
            id: "att-queued-1", kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "target": .string("\(TodayKinds.task)/t-sec-open"),
                "phase": "brief",
                "status": "queued",
                "scheduledFor": "2026-11-19T12:00:00Z",
                "title": "Prep SSO audit",
            ], version: 1)
        let pb = Record(
            id: "pb-interview", kind: "mneme.rxtx.dev/assistant/playbook",
            properties: [
                "title": "Interview Prep & Scorecard",
                "enabled": true,
                "autonomy": "propose",
                "instructions": "Collect Ashby & LinkedIn context 1h ahead.",
                "triggerKind": "calendar",
                "matcher": .object(["titleContains": "Interview"]),
                "tools": .array([.string("ashby"), .string("linkedin")]),
                "attachesTo": "event",
                "runCount": 3,
                "lastRunSummary": "Prepped 1 interview today.",
            ], version: 1)
        let evt = Record(
            id: "m-int", kind: "providers.substrate.reamde.dev/google/calendarevent",
            properties: [
                "summary": "Backend Staff Interview",
                "at": .string(TodayFixtures.stamp(TodayFixtures.at("14:00"))),
                "endsAt": .string(TodayFixtures.stamp(TodayFixtures.at("15:00"))),
            ], version: 1)
        for rec in [parent, child, openTask, subtask, propTask, secBrief, emergent, attMeeting, attQueued, pb] {
            state.linked.records["\(rec.kind)/\(rec.id)"] = rec
        }
        state.windows.meetings.append(evt)

        let app = TodayFixtures.present(state, at: "11:30")
        let tasksPage = try #require(app.island.tasksPage)
        let updatesPage = try #require(app.island.updatesPage)
        let nav = IslandNav()
        let paneState = PaneViewState(showsDone: false)
        nav.flip("now-meeting:m-int")
        nav.flip("tasks-task:t-sec-open")

        // Verify hierarchical parent selection in IslandFiltersSheet ("l-refl" + descendants)
        // includes descendant ("l-sec") in flat Col 2 list with its parent breadcrumb and compacts to 1 chip.
        let tasksModelPre = IslandTasksFilterModel(
            app: app, page: tasksPage, projects: app.island.taskProjects, nav: nav, scope: .all)
        let childMap = IslandProjectTreeHelper.childrenByParent(in: tasksModelPre.tree)
        #expect(childMap["l-refl"]?.contains("l-sec") == true)
        nav.selectedProjects = Set(["l-refl"] + IslandProjectTreeHelper.descendants(of: "l-refl", children: childMap))
        let tasksModel = IslandTasksFilterModel(
            app: app, page: tasksPage, projects: app.island.taskProjects, nav: nav, scope: .all)
        let counts = tasksModel.computeCounts()
        #expect(counts.groups.contains { $0.id == "l-sec" && $0.path == "Reflection" })
        #expect(tasksModel.compactProjects.map(\.id) == ["l-refl"])
        #expect(app.island.now.emergentBrief == nil)
        #expect(app.island.now.queuedAttachments.count == 1)
        #expect(updatesPage.emergentBrief != nil)
        let secStatus = try #require(updatesPage.projectStatuses.first { $0.id == "l-sec" })
        #expect(secStatus.openTaskCount == 1 && secStatus.path == "Reflection")
        #expect(secStatus.proposals.count == 1 && secStatus.deltas.count == 1)
        #expect(updatesPage.projectStatuses.allSatisfy { $0.openTasks.isEmpty })

        let openRowIDs = counts.groups.flatMap(\.rows).map(\.id)
        #expect(openRowIDs.contains("t-sec-open"))
        #expect(openRowIDs.contains("t-sec-prop"))
        #expect(counts.suggested >= 1)

        nav.tasksMode = .suggested
        let suggestedCounts = IslandTasksFilterModel(
            app: app, page: tasksPage, projects: app.island.taskProjects, nav: nav, scope: .all
        ).computeCounts()
        let suggestedRowIDs = suggestedCounts.groups.flatMap(\.rows).map(\.id)
        #expect(suggestedRowIDs.contains("t-sec-prop"))
        #expect(!suggestedRowIDs.contains("t-sec-open"))
        #expect(suggestedCounts.groups.flatMap(\.rows).allSatisfy { $0.suggested })

        nav.tasksMode = .waiting
        let waitingCounts = IslandTasksFilterModel(
            app: app, page: tasksPage, projects: app.island.taskProjects, nav: nav, scope: .all
        ).computeCounts()
        #expect(!waitingCounts.groups.flatMap(\.rows).contains { $0.id == "t-sec-prop" })
        nav.tasksMode = .open

        nav.updatesUnreadOnly = true
        let unreadUpdatesCounts = IslandUpdatesFilterModel(
            app: app,
            page: updatesPage,
            feed: app.island.updates,
            projects: app.island.updateProjects,
            projectTree: app.island.updateProjectTree,
            nav: nav,
            scope: .all
        ).computeCounts()
        #expect(unreadUpdatesCounts.matchingStatuses.isEmpty)
        nav.updatesUnreadOnly = false
        nav.selectedProjects = []

        for width: CGFloat in [375, 480] {
            let nowView = IslandNowTab(app: app, scope: .constant(.all))
                .padding(.horizontal, 14)
                .environment(paneState)
                .environment(nav)
            let nowSize = Self.size(nowView, width: width)
            #expect(nowSize.width <= width && nowSize.height > 0)

            let tasksView = IslandTasksTab(app: app, page: tasksPage, projects: app.island.taskProjects, scope: .constant(.all))
                .padding(.horizontal, 14)
                .environment(paneState)
                .environment(nav)
            let tasksSize = Self.size(tasksView, width: width)
            #expect(tasksSize.width <= width && tasksSize.height > 0)

            let updatesView = IslandUpdatesTab(
                app: app, page: updatesPage, feed: app.island.updates,
                projects: app.island.updateProjects, scope: .constant(.all),
                projectTree: app.island.updateProjectTree
            )
            .padding(.horizontal, 14)
            .environment(paneState)
            .environment(nav)
            let updatesSize = Self.size(updatesView, width: width)
            #expect(updatesSize.width <= width && updatesSize.height > 0)

            let playbooksPanel = IslandDetailPanel(app: app, detail: .playbooks, presentation: .popup, close: {})
                .environment(paneState)
                .environment(nav)
            let playbooksSize = Self.size(playbooksPanel, width: width)
            #expect(playbooksSize.width <= width && playbooksSize.height > 0)
        }
    }

    @Test func citedMarkdownLinkingPreservesDisplayTextAndTargetsInvalidScheme() throws {
        let linked = IslandCitedMarkdownText.linkingCitations(in: "Blocked on PR [1] and [2].", indices: [1, 2])
        let attributed = try AttributedString(
            markdown: linked,
            options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace)
        )
        #expect(String(attributed.characters) == "Blocked on PR [1] and [2].")
        let urls = attributed.runs.compactMap { $0.link?.absoluteString }
        #expect(urls == ["https://substrate.invalid/cite/1", "https://substrate.invalid/cite/2"])
    }

    @Test func islandDayScreenAndRootRenderAcrossCompactAndWideSizes() {
        let app = TodayFixtures.present(TodayFixtures.state(at: "11:30"), at: "11:30")
        let shell = TodayShell(drawing: Today.configuration)
        let link = LinkPresentation(
            snapshot: shell.presentation.snapshot,
            repository: nil,
            banner: nil,
            ended: nil,
            status: shell.presentation.status,
            signOutProblem: nil,
            app: app
        )
        for size in [CGSize(width: 393, height: 852), CGSize(width: 834, height: 1194), CGSize(width: 1440, height: 900)] {
            let screen = DayScreen(app: app, alwaysIsland: true)
                .frame(width: size.width, height: size.height)
            let screenSize = Self.size(screen)
            #expect(screenSize.width <= size.width && screenSize.height <= size.height)

            let root = DayRoot(link: link, app: app)
                .environment(shell)
                .frame(width: size.width, height: size.height)
            let rootSize = Self.size(root)
            #expect(rootSize.width <= size.width && rootSize.height <= size.height)
        }
    }

    @Test func attachmentDetailAndFallbackRoutingNeverRenderNotHerePanel() throws {
        var state = TodayFixtures.state(at: "11:30")
        let evtKind = "providers.substrate.reamde.dev/google/calendarevent"
        let yesterdayEvt = Record(
            id: "gcal-event-josh-yesterday",
            kind: evtKind,
            properties: [
                "summary": "Debrief - Josh Liburdi - MTS, Defense",
                "at": .string(TodayFixtures.stamp(TodayFixtures.at("20:00", day: -1))),
                "endsAt": .string(TodayFixtures.stamp(TodayFixtures.at("20:15", day: -1))),
            ],
            version: 1
        )
        let preJosh = Record(
            id: "att-pre-josh",
            kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "target": .string("\(evtKind)/gcal-event-josh-yesterday"),
                "phase": "pre",
                "status": "ready",
                "badge": "Prepped",
                "scheduledFor": .string(TodayFixtures.stamp(TodayFixtures.at("18:00", day: -1))),
                "title": "Prep · Debrief - Josh Liburdi - MTS, Defense",
                "summary": "Strong systems candidate; check [1] before debrief.",
                "citations": .array([
                    .object(["index": 1, "title": "Ashby Briefing", "kind": "ashby", "url": "https://app.ashbyhq.com/interview-briefings/josh"])
                ]),
                "links": .array([
                    .object(["id": "li", "label": "LinkedIn", "kind": "linkedin", "url": "https://www.linkedin.com/in/jliburdi"])
                ]),
                "sections": .array([
                    .object(["id": "q-1", "title": "Questions to ask", "body": "- Architecture trade-offs", "copyable": true, "defaultOpen": true])
                ]),
            ],
            version: 1
        )
        let postJoshRunning = Record(
            id: "att-post-josh",
            kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "target": .string("\(evtKind)/gcal-event-josh-yesterday"),
                "phase": "post",
                "status": "running",
                "scheduledFor": .string(TodayFixtures.stamp(TodayFixtures.at("20:30", day: -1))),
                "title": "Follow-up · Debrief - Josh Liburdi - MTS, Defense",
            ],
            version: 1
        )
        let unloadedAttachmentRec = Record(
            id: "att-pre-far-past",
            kind: "mneme.rxtx.dev/assistant/attachment",
            properties: [
                "target": .string("\(evtKind)/gcal-event-far-past"),
                "phase": "pre",
                "status": "ready",
                "badge": "Prepped",
                "scheduledFor": .string(TodayFixtures.stamp(TodayFixtures.at("17:00", day: -5))),
                "title": "Prep · Debrief - Far Past Event",
                "summary": "Prepared notes for an older event outside the calendar window.",
            ],
            version: 1
        )
        state.windows.meetings.append(yesterdayEvt)
        for rec in [preJosh, postJoshRunning, unloadedAttachmentRec] {
            state.linked.records["\(rec.kind)/\(rec.id)"] = rec
        }

        let app = TodayFixtures.present(state, at: "11:30")
        let unloadedAttachment = try #require(app.island.attachments.first { $0.id == "att-pre-far-past" })

        // Verify page resolution, helper lookup, and `islandDetailOrFallback` routing invariants.
        guard case let .meeting(joshPage) = app.page(.meeting("gcal-event-josh-yesterday")) else {
            Issue.record("Expected yesterday meeting to resolve cleanly")
            return
        }
        #expect(joshPage.title == "Debrief - Josh Liburdi - MTS, Defense")
        #expect(app.island.meetingContexts["gcal-event-josh-yesterday"]?.attachments.count == 2)
        #expect(islandHasPage(.meeting("gcal-event-josh-yesterday"), in: app) == true)
        #expect(islandHasPage(.meeting("gcal-event-far-past"), in: app) == false)
        #expect(islandBestAttachment(matchingRecordID: "gcal-event-far-past", path: nil, in: app)?.id == "att-pre-far-past")

        let nav = IslandNav()
        var openedURLs: [String] = []
        let pane = PaneActions(
            openURL: { url in openedURLs.append(url) }
        )

        // 1. Loaded yesterday meeting opens `.route(.meeting(...))`.
        islandDetailOrFallback(
            forPath: "\(evtKind)/gcal-event-josh-yesterday",
            url: nil,
            app: app,
            nav: nav,
            pane: pane,
            sourceTab: .now
        )
        #expect(nav.sheet == .detail(.route(.meeting("gcal-event-josh-yesterday"))))
        #expect(openedURLs.isEmpty)

        // 2. Unloaded meeting with matching attachment opens `.attachment(...)`, never a missing route.
        nav.closeSheet()
        islandDetailOrFallback(
            forPath: "\(evtKind)/gcal-event-far-past",
            url: nil,
            app: app,
            nav: nav,
            pane: pane,
            sourceTab: .now
        )
        #expect(nav.sheet == .detail(.attachment(unloadedAttachment)))
        #expect(openedURLs.isEmpty)

        // 3. Target pill inside attachment detail (`allowAttachmentFallback: false`) opens Console URL instead of self-pushing.
        islandDetailOrFallback(
            forPath: "\(evtKind)/gcal-event-far-past",
            url: nil,
            app: app,
            nav: nav,
            pane: pane,
            sourceTab: .now,
            push: true,
            allowAttachmentFallback: false
        )
        #expect(nav.sheetStack.count == 1)
        #expect(openedURLs.last?.contains("gcal-event-far-past") == true)

        // 4. Unloaded meeting with no matching attachment opens Console URL rather than `.route(.meeting(...))`.
        nav.closeSheet()
        islandDetailOrFallback(
            forPath: "\(evtKind)/gcal-event-orphan",
            url: nil,
            app: app,
            nav: nav,
            pane: pane,
            sourceTab: .now
        )
        #expect(nav.sheet == nil)
        #expect(openedURLs.last?.contains("gcal-event-orphan") == true)

        // Render all panels and tabs to confirm clean sizing & presentation, and verify the missing-route fallback renders attachment UI instead of MissingPage.
        let paneState = PaneViewState(showsDone: false)
        let details: [IslandDetail] = [
            .route(.meeting("gcal-event-josh-yesterday")),
            .attachment(unloadedAttachment),
            .route(.meeting("gcal-event-far-past")),
        ]
        for width: CGFloat in [375, 480] {
            for detail in details {
                let panel = IslandDetailPanel(app: app, detail: detail, presentation: .popup, close: {})
                    .environment(paneState)
                    .environment(nav)
                let size = Self.size(panel, width: width)
                #expect(size.width <= width && size.height > 120)
            }
            let fallbackSize = Self.size(
                IslandDetailPanel(app: app, detail: .route(.meeting("gcal-event-far-past")), presentation: .popup, close: {})
                    .environment(paneState)
                    .environment(nav),
                width: width
            )
            let directSize = Self.size(
                IslandDetailPanel(app: app, detail: .attachment(unloadedAttachment), presentation: .popup, close: {})
                    .environment(paneState)
                    .environment(nav),
                width: width
            )
            #expect(abs(fallbackSize.height - directSize.height) < 1.0)
            let nowView = IslandNowTab(app: app, scope: .constant(.all))
                .padding(.horizontal, 14)
                .environment(paneState)
                .environment(nav)
            let nowSize = Self.size(nowView, width: width)
            #expect(nowSize.width <= width && nowSize.height > 0)
        }
    }

    @Test func nestedSuggestedOriginGroupsAndProposedTaskStillOpenKey() async throws {
        let originPath = "providers.substrate.reamde.dev/slack/message/m-multi"
        var state = TodayFixtures.state(at: "11:30")
        state.recentRecords = [
            Record(
                id: "m-multi",
                kind: "providers.substrate.reamde.dev/slack/message",
                properties: ["text": "I have two asks for the audit today"],
                version: 1
            )
        ]
        state.sources[originPath] = SourcePage(
            name: "Slack",
            url: "https://acme.slack.example/archives/C1/p9",
            group: "#audit-dm",
            author: "Ada Example"
        )
        let socList = Record(
            id: "l-audit", kind: TodayKinds.list, properties: ["name": "Audit", "priority": "high", "status": "active"], version: 1)
        let stamp = TodayFixtures.stamp(TodayFixtures.at("10:00"))
        let t1 = Record(
            id: "t-prop-1", kind: TodayKinds.task,
            properties: [
                "name": "First ask from Ada",
                "list": .string("\(TodayKinds.list)/l-audit"),
                "status": "proposed",
                "origin": .string(originPath),
                "originAt": .string(stamp),
            ], version: 1)
        let t2 = Record(
            id: "t-prop-2", kind: TodayKinds.task,
            properties: [
                "name": "Second ask from Ada",
                "list": .string("\(TodayKinds.list)/l-audit"),
                "status": "proposed",
                "origin": .string(originPath),
                "originAt": .string(stamp),
            ], version: 1)
        for rec in [socList, t1, t2] {
            state.linked.records["\(rec.kind)/\(rec.id)"] = rec
        }
        let app = TodayFixtures.present(state, at: "11:30")
        #expect(app.island.now.needsYou.contains { $0.id == "origin-group:\(originPath)" && $0.nestedItems.count == 2 })

        let paneState = PaneViewState(showsDone: false)
        let nav = IslandNav()
        for width: CGFloat in [375, 480] {
            let nowView = IslandNowTab(app: app, scope: .constant(.all))
                .padding(.horizontal, 14)
                .environment(paneState)
                .environment(nav)
            let size = Self.size(nowView, width: width)
            #expect(size.width <= width && size.height > 0)
        }

        // Regression test: dismissing a proposed task writes under finishing key `"task:<id>"`,
        // so stillOpen must keep `"task:<id>"` while `<id>` stays in proposedTaskIDs.
        let dismissCmd = TodayCommand.row(task: "t-prop-1", .wontDo)
        let finishingKey = try #require(dismissCmd.finishing)
        #expect(finishingKey == "task:t-prop-1")
        let started = Date(timeIntervalSince1970: 1_800_000_000)
        paneState.frozen = started
        paneState.send(dismissCmd) { _ in }
        paneState.frozen = started.addingTimeInterval(Finishing.countdown + Finishing.settle + 0.1)
        paneState.tick()
        #expect(paneState.isWritten(finishingKey))
        let emptyPane = PanePresentation(bar: app.pane.bar, ground: app.pane.ground)
        #expect(!emptyPane.unfinished.contains(finishingKey))
        let stillOpenSet = DayScreen<EmptyView>.stillOpen(pane: emptyPane, island: app.island)
        #expect(stillOpenSet.contains(finishingKey))
        paneState.followed(open: stillOpenSet)
        try? await Task.sleep(for: .milliseconds(800))
        #expect(paneState.isWritten(finishingKey))

        var abandonedT1 = t1
        abandonedT1.properties["status"] = "abandoned"
        abandonedT1.version = 2
        state.linked.records["\(TodayKinds.task)/t-prop-1"] = abandonedT1
        let resolved = TodayFixtures.present(state, at: "11:30")
        let resolvedOpenSet = DayScreen<EmptyView>.stillOpen(pane: resolved.pane, island: resolved.island)
        #expect(!resolvedOpenSet.contains(finishingKey))
        paneState.followed(open: resolvedOpenSet)
        try? await Task.sleep(for: .milliseconds(800))
        #expect(!paneState.isWritten(finishingKey))
    }
}
#endif
