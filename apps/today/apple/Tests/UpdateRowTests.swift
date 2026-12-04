#if os(macOS)
import AppKit
import Foundation
import SwiftUI
import Testing
import TodayCore
import SubstrateCore

@testable import SubstrateTodayUI

/// A row of updates opened in place is short. The core says what it lists
/// and what is earlier (`UpdateRow.items`, `earlier`); here it is what the
/// view keeps: that the line of the earlier ones lists them where it
/// stood, and that closing the row forgets they were shown.
@MainActor
@Suite struct UpdateRowTests {
    /// Nine new things on one project: three are listed and six are earlier.
    private static let busy = HandScenes.busyUpdates()

    @Test func aDigestItemKeepsItsAgentRunsTogetherAndASourceWithoutADigestStillAppears() throws {
        let state = TodayFixtures.state(at: "11:30")
        let app = TodayFixtures.present(state, at: "11:30")
        guard case var .updates(updates) = app.page(.updates) else {
            Issue.record("Missing updates")
            return
        }
        let row = Self.busy
        updates.groups = [.init(id: "new", label: "New", rows: [row])]
        let item = try #require(row.earlier.first)
        func run(_ id: String, _ subject: MossSubject, _ state: AnswerCard.State) -> AgentRunPresentation {
            AgentRunPresentation(
                id: id, agent: TodayKinds.assistant, agentName: "Moss", title: "Original title", actionTitle: "Summarize",
                scope: subject.scope(on: CivilDay(TodayFixtures.at("11:30"), in: TodayFixtures.calendar)) + ":run:" + id, subject: subject, state: state,
                text: "Result", at: TodayFixtures.at("11:30"))
        }
        let runs = [run("done", .update(item.id), .done), run("active", .update(item.id), .writing), run("meeting", .meeting("past"), .failed)]
        let feed = IslandUpdateFeed(page: updates, runs: runs)
        let entries = try #require(feed.groups.first { $0.id == row.id }?.entries)
        #expect(entries.count == row.items.count + row.earlier.count)
        #expect(entries.first?.item == item && entries.first?.runs.map(\.id) == ["active", "done"])
        #expect(feed.groups.last?.id == TodayKinds.unfiled && feed.groups.last?.entries.first?.runs.first?.statusLabel == "Failed")
    }

    @Test func tasksAndUpdatesOfferTheSameProjectsWithCountsForTheirTab() throws {
        let app = TodayFixtures.present(TodayFixtures.state(at: "11:30"), at: "11:30")
        guard case let .openTasks(tasks) = app.page(.openTasks), case var .updates(updates) = app.page(.updates) else {
            Issue.record("Missing project pages")
            return
        }
        var onlyUpdates = Self.busy
        onlyUpdates.id = "updates-only"
        updates.groups = [.init(id: "new", label: "New", rows: [onlyUpdates])]
        let taskChoices = IslandProjectOption.options(tasks: tasks, updates: updates, tab: .tasks)
        let updateChoices = IslandProjectOption.options(tasks: tasks, updates: updates, tab: .updates)
        #expect(taskChoices.map(\.id) == updateChoices.map(\.id))
        #expect(taskChoices.last?.id == onlyUpdates.id && taskChoices.last?.counted == "0 open")
        #expect(updateChoices.last?.counted == "9 new")
        #expect(IslandProjectOption.key(OpenTasksPage.noProject) == TodayKinds.unfiled)
    }

    @Test func theLineListsTheEarlierOnesAndClosingTheRowForgetsThem() {
        let row = Self.busy
        let state = PaneViewState(showsDone: false)
        let open = PaneItem.update(row).id
        func listed() -> [String] { UpdateRowView.listed(row, open: open, in: state).map(\.id) }
        func line() -> String? { UpdateRowView.line(row, open: open, in: state) }
        // Opened: three, and the line that says how many came in before them.
        UpdateRowView.flip(open, in: state)
        #expect(state.isOpen(open) && listed() == ["b9", "b8", "b7"] && line() == "6 earlier")
        // The line is tapped: they are listed under the three, each once, and the line is gone.
        state.toggle(UpdateRowView.earlierID(open))
        #expect(listed() == ["b9", "b8", "b7", "b6", "b5", "b4", "b3", "b2", "b1"] && line() == nil)
        // The row is closed, as its button and "Got it" close it: that they were shown is forgotten with it.
        UpdateRowView.flip(open, in: state)
        #expect(!state.isOpen(open) && !state.isOpen(UpdateRowView.earlierID(open)) && state.opened.isEmpty)
        // Opened again it is short again, with its line.
        UpdateRowView.flip(open, in: state)
        #expect(state.isOpen(open) && listed() == ["b9", "b8", "b7"] && line() == "6 earlier")
        // The page keeps its rows under names of its own: listed in the day's row, they are not listed in the page's.
        state.toggle(UpdateRowView.earlierID(open))
        let paged = UpdatesGroupView.openID(row.id)
        UpdateRowView.flip(paged, in: state)
        #expect(line() == nil && UpdateRowView.line(row, open: paged, in: state) == "6 earlier")
        #expect(UpdateRowView.listed(row, open: paged, in: state).count == 3)
    }

    @Test func aRowThatListsAllItHoldsHasNoLineAndADecisionsItemIsListedOnce() {
        let state = PaneViewState(showsDone: false)
        // Three things: no line, closed or opened.
        let three = HandScenes.securityUpdates()
        let open = PaneItem.update(three).id
        UpdateRowView.flip(open, in: state)
        #expect(UpdateRowView.line(three, open: open, in: state) == nil && UpdateRowView.listed(three, open: open, in: state).count == 3)
        // Nine, with a question about the fifth: it is listed after the three, and not again among the five earlier.
        let asked = HandScenes.busyUpdates(asked: true)
        let id = PaneItem.update(asked).id
        UpdateRowView.flip(id, in: state)
        #expect(
            UpdateRowView.listed(asked, open: id, in: state).map(\.id) == ["b9", "b8", "b7", "b5"]
                && UpdateRowView.line(asked, open: id, in: state) == "5 earlier")
        state.toggle(UpdateRowView.earlierID(id))
        let all = UpdateRowView.listed(asked, open: id, in: state).map(\.id)
        #expect(all == ["b9", "b8", "b7", "b5", "b6", "b4", "b3", "b2", "b1"] && Set(all).count == 9)
    }

    /// How tall the row is drawn at a phone's width, with what the state holds.
    private func height(_ row: UpdateRow, _ state: PaneViewState) -> CGFloat {
        let view = UpdateRowView(row: row).environment(state).fixedSize(horizontal: false, vertical: true).frame(width: 361)
        return NSHostingView(rootView: view).fittingSize.height
    }

    @Test func anOpenedRowIsShortUntilItsLineIsTapped() {
        let row = Self.busy
        let open = PaneItem.update(row).id
        let state = PaneViewState(showsDone: false)
        let closed = height(row, state)
        UpdateRowView.flip(open, in: state)
        let short = height(row, state)
        state.toggle(UpdateRowView.earlierID(open))
        let long = height(row, state)
        // Three things, the line and the buttons fit a phone's screen under the day's bar; all nine do not.
        #expect(closed < short && short < 620 && long > 1000, "closed \(closed), opened \(short), with the earlier ones \(long)")
        // Closed and opened again, it is as short as it was.
        UpdateRowView.flip(open, in: state)
        UpdateRowView.flip(open, in: state)
        #expect(height(row, state) == short)
    }
}
#endif
