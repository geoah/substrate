#if os(macOS)
import AppKit
import Foundation
import SubstrateCore
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// Integration coverage for Wave U0 + Wave U1 + B0 views:
/// - overlapping meetings stay directly clickable (no Choose-overlap trap)
/// - the three-tab IslandBar + ⌘K + floating Moss chat fit a 375pt iPhone width
/// - Now, Tasks, Updates, floating Chat, Moss settings, Command Palette and Inspector lay out cleanly
@MainActor
@Suite struct IslandWaveTests {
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
        let bar = IslandBar(
            tab: .now,
            tabs: IslandTab.allCases,
            chatOpen: false,
            paletteOpen: false,
            pick: { _ in },
            openPalette: {},
            openChat: {}
        )
        .environment(\.horizontalSizeClass, .compact)

        let measured = Self.size(bar)
        #expect(measured.width <= 375, "IslandBar width \(measured.width) exceeded 375pt iPhone width")
        #expect(measured.height > 40)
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

        let palette = IslandCommandPalette(
            app: app,
            askMoss: { _ in },
            openSettings: {},
            close: {}
        )
        .environment(paneState)
        .environment(nav)
        let paletteSize = Self.size(palette, width: 640)
        #expect(paletteSize.width > 0 && paletteSize.height > 0)

        // Adaptive 1/2/3/4-column breakpoints, visible strip columns, and bar offers.
        #expect(Island.columns(402) == 1 && Island.columns(819) == 1)
        #expect(Island.columns(820) == 2 && Island.columns(834) == 2 && Island.columns(1159) == 2)
        #expect(Island.columns(1160) == 3 && Island.columns(1180) == 3 && Island.columns(1519) == 3)
        #expect(Island.columns(1520) == 4 && Island.columns(1728) == 4)
        #expect(Island.visibleTabColumns(for: 1, rightPanelOpen: false) == 1)
        #expect(Island.visibleTabColumns(for: 2, rightPanelOpen: false) == 2)
        #expect(Island.visibleTabColumns(for: 2, rightPanelOpen: true) == 1)
        #expect(Island.visibleTabColumns(for: 3, rightPanelOpen: false) == 3)
        #expect(Island.visibleTabColumns(for: 3, rightPanelOpen: true) == 2)
        #expect(Island.visibleTabColumns(for: 4, rightPanelOpen: false) == 3)
        #expect(Island.visibleTabColumns(for: 4, rightPanelOpen: true) == 3)
        #expect(Island.offered(visibleTabColumns: 3).isEmpty)
        #expect(Island.offered(visibleTabColumns: 2) == IslandTab.allCases)
        #expect(Island.offered(visibleTabColumns: 1) == IslandTab.allCases)

        nav.openDetail(.route(.task("t-keys")))
        #expect(nav.selectedRoute == .task("t-keys") && nav.detailStack.count == 1)
        nav.pushDetail(.route(.meeting("m1")))
        #expect(nav.selectedRoute == .meeting("m1") && nav.detailStack.count == 2)
        nav.popDetail()
        #expect(nav.selectedRoute == .task("t-keys") && nav.detailStack.count == 1)
        nav.closeDetail()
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
        #expect(IslandScope.important.label == "Flagged projects")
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

        // Multi-select projects + flag filter (both collapsed and expanded inline panel) at narrow 402pt width.
        nav.tasksGroupBy = .project
        nav.tasksMode = .open
        nav.selectedProjects = Set(app.island.projectTree.prefix(2).map(\.id))
        nav.tasksFlagFilters = [.urgent, .high]
        for open in [false, true] {
            nav.tasksFiltersOpen = open
            let multiView = VStack(alignment: .leading, spacing: 14) {
                IslandTasksTab(app: app, page: page, projects: app.island.taskProjects, scope: .constant(.all))
            }
            .padding(.horizontal, 14)
            .environment(paneState)
            .environment(nav)
            let multiSize = Self.size(multiView, width: 402)
            #expect(multiSize.width <= 402 && multiSize.height > 0)
        }

        // Reusable searchable nested project tree list and picker at narrow 360pt width.
        var scopeState = IslandScope.all
        var selectedSet = nav.selectedProjects
        let treePicker = IslandProjectTreePicker(
            projectTree: app.island.projectTree,
            scope: Binding(get: { scopeState }, set: { scopeState = $0 }),
            selectedProjects: Binding(get: { selectedSet }, set: { selectedSet = $0 })
        )
        let pickerSize = Self.size(treePicker, width: 360)
        #expect(pickerSize.width <= 360 && pickerSize.height > 0)

        let treeList = IslandProjectTreeList(
            projectTree: app.island.activeProjectTree,
            checkState: { option, _ in option.flag != nil ? .on : .off },
            onToggle: { _, _ in },
            maxScrollHeight: nil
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
                IslandGlassPill(title: "Filters · 1", highlighted: true) {
                    Image(systemName: "line.3.horizontal.decrease")
                } trail: {
                    Image(systemName: "chevron.down")
                }
            ),
            AnyView(
                IslandFilterChip(title: "Flagged projects") {
                    Image(systemName: "flag.fill")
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
        let prioritiesPage: PrioritiesPage? = if case let .priorities(p) = app.page(.priorities) { p } else { nil }
        let paneState = PaneViewState(showsDone: false)
        let nav = IslandNav()
        for grouping in IslandUpdatesGrouping.allCases {
            for open in [false, true] {
                nav.updatesGroupBy = grouping
                nav.updatesFiltersOpen = open
                nav.updatesUnreadOnly = open
                nav.selectedProjects = open ? Set(app.island.updateProjectTree.prefix(2).map(\.id)) : []
                nav.updatesSourceFilter = open ? app.island.updates.entries.compactMap(\.originKind).first : nil
                let view = VStack(alignment: .leading, spacing: 14) {
                    IslandUpdatesTab(
                        page: page,
                        feed: app.island.updates,
                        projects: app.island.updateProjects,
                        scope: .constant(.all),
                        projectTree: app.island.updateProjectTree,
                        prioritiesPage: prioritiesPage
                    )
                }
                .padding(.horizontal, 14)
                .environment(paneState)
                .environment(nav)
                let measured = Self.size(view, width: 402)
                #expect(
                    measured.width <= 402 && measured.height > 0,
                    "Updates tab (\(grouping.rawValue)/open:\(open)) size \(measured) exceeded 402pt width"
                )
            }
        }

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
            let dayChatPanel = IslandChatPanel(about: nil, subtitle: "Thu 19 Nov", onOpenSettings: {}, close: {}) {
                Text("Day chat body")
                    .padding()
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            }
            let dayMeasured = Self.size(dayChatPanel, width: width)
            #expect(dayMeasured.width <= width && dayMeasured.height >= 320)

            let scopedPanel = IslandChatPanel(about: "Review Wei's refactor, PR 4188", close: {}) {
                Text("Conversation body")
                    .padding()
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            }
            let scopedMeasured = Self.size(scopedPanel, width: width)
            #expect(scopedMeasured.width <= width && scopedMeasured.height >= 320)
        }

        let sampleRun = try #require(app.island.moss.runs.first)
        let patchApproval = try #require(weiNeedsYou.suggestedChanges.first)
        for width: CGFloat in [402, 480] {
            for detail: IslandDetail in [.mossSettings, .run(sampleRun), .approval(patchApproval), .route(.project("lantern"))] {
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

        for width: CGFloat in [375, 402, 680] {
            let sheetChat = IslandChatPanel(about: nil, subtitle: "Thu 19 Nov", presentedInSheet: true, onOpenSettings: {}, close: {}) {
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

        nav.presentProjectPicker(assignRequest)
        #expect(nav.projectPicker?.id == assignRequest.id)
        nav.projectPicker?.select(sampleID)
        #expect(picked == sampleID)
        nav.projectPicker?.select(nil)
        #expect(picked == nil)

        for width: CGFloat in [375, 420] {
            for request in [assignRequest, changeRequest] {
                let sheet = IslandProjectPickerSheet(request: request, close: {})
                    .frame(width: width, height: 520)
                let measured = Self.size(sheet)
                #expect(measured.width <= width && measured.height <= 520)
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
                openChat: {}
            )
            let barSize = Self.size(compactBar)
            #expect(barSize.width <= 409 && barSize.height > 40)
        }

        // Island-expanding popup detail panel & chat panel across narrow and wide widths.
        var popupDetails: [IslandDetail] = [.route(.task("t-keys")), .route(.priorities), .mossSettings]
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
    }
}
#endif
