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
/// - the four-tab IslandBar + ⌘K + chat button fit a 375pt iPhone width
/// - Now, Tasks, Updates, Moss, Command Palette and Inspector lay out cleanly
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

    @Test func islandBarFourTabsFitNarrowIPhoneWidth() {
        let bar = IslandBar(
            tab: .now,
            tabs: IslandTab.allCases,
            mossBadge: 3,
            chatting: false,
            paletteOpen: false,
            pick: { _ in },
            openPalette: {},
            chat: {}
        )
        .environment(\.horizontalSizeClass, .compact)

        let measured = Self.size(bar)
        #expect(measured.width <= 375, "IslandBar width \(measured.width) exceeded 375pt iPhone width")
        #expect(measured.height > 40)
    }

    @Test func allFourTabsPaletteAndInspectorLayoutWithApprovalsStepsAndSessions() {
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
        let app = TodayFixtures.present(state, at: "11:30")
        #expect(app.island.moss.approvals.contains { $0.id == "approval:ap-wave" })
        #expect(app.island.moss.runs.first?.steps.count == 1)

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

        let inspector = IslandInspector(app: app, route: .task("t-keys"), close: {})
            .environment(paneState)
            .environment(nav)
        let inspectorSize = Self.size(inspector, width: 480)
        #expect(inspectorSize.width > 0 && inspectorSize.height > 0)
    }
}
#endif
