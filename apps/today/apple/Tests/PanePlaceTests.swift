#if os(macOS)
import Foundation
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// The places of the day that leads with Next: its four named parts in
/// the order drawn, the name over Next's rows, what it says in their
/// place, which lines share a surface, and how "Earlier today" starts.
@MainActor
@Suite struct PanePlaceTests {
    static let h = HandScenes.self

    static func places(_ pane: PanePresentation, in sections: [PaneSection] = PaneSection.allCases, showsDone: Bool = false) -> [PanePlace] {
        PanePlace.places(of: pane, in: sections, open: [], showsDone: showsDone)
    }

    @Test func oneColumnDrawsTheFourPartsInTheirOrder() {
        let pane = Self.h.full
        let all = Self.places(pane).map(\.id)
        // The day leads with Next: above it only what is done, closed, and what is happening. Then Next under its
        // name with its lines, which are one group, the suggested tasks' the last of them. Then what is below it,
        // the priorities and the saved plan's row. Then the clock.
        #expect(all.prefix(3) == ["earlier", "happening", "next:label"])
        #expect(
            Array(all.dropFirst(3).prefix(10)) == pane.next.rows.map { "row:" + $0.id } + ["line:looksdone", "line:opentasks", "line:suggested"])
        #expect(Array(all.dropFirst(13).prefix(3)) == ["priorities", "row:plan", "meeting:tomas"])
        #expect(all.last == "row:r-evening" && all.filter { $0 == "line:suggested" }.count == 1 && all.filter { $0 == "earlier" }.count == 1)
        #expect(all.count == pane.items.count + 1 && Set(all).count == all.count, "each thing has one place, and the name is one more")
        // Each part is drawn by itself as well, so a wider window can give Next and the clock a column each: the
        // first column is the same order without the clock's part.
        let first = Self.places(pane, in: PaneSection.besideTheClock).map(\.id)
        let clock = Self.places(pane, in: [.clock]).map(\.id)
        #expect(first + clock == all && clock.first == "meeting:tomas" && first.last == "row:plan")
        #expect(PaneSection.allCases == [.above, .next, .below, .clock] && PaneSection.besideTheClock == [.above, .next, .below])
        for section in PaneSection.allCases { #expect(Self.places(pane, in: [section]).count >= pane.items(in: section).count) }
    }

    @Test func thePlansRowIsOnePlaceAboveNextUntilThePlanIsSavedAndBelowItAfter() throws {
        // "Plan the day" stands above Next, since planning comes before working; saved, the same place, by its
        // id, is below Next's lines and under the priorities: one list of places down the column sees it move.
        let before = Self.places(Self.h.gate).map(\.id)
        let after = Self.places(Self.h.focus()).map(\.id)
        #expect(try #require(before.firstIndex(of: "row:plan")) < (try #require(before.firstIndex(of: "next:label"))))
        #expect(before.last { $0 == "priorities" || $0.hasPrefix("line:") } == "priorities", "the priorities are under Next's lines")
        let plan = try #require(after.firstIndex(of: "row:plan"))
        #expect(after[plan - 1] == "priorities" && after[plan - 2] == "line:suggested")
        #expect(before.filter { $0 == "row:plan" }.count == 1 && after.filter { $0 == "row:plan" }.count == 1)
    }

    @Test func whatIsOwedAtAMeetingAboutToStartStandsDirectlyAboveItOnASurfaceOfItsOwn() throws {
        let places = Self.places(Self.h.premeet)
        // What is done, then what is owed at the meeting, the meeting with Join, what is happening, and Next.
        #expect(places.prefix(5).map(\.id) == ["earlier", "row:t-budget", "meeting:tomas", "happening", "next:label"])
        // A task's row and a meeting's line are lines of two kinds: neither joins the other's surface.
        #expect(!places[1].joined && !places[2].joined)
        // The priorities are below Next, and the clock under them.
        let ids = places.map(\.id)
        let priorities = try #require(ids.firstIndex(of: "priorities"))
        #expect(ids[priorities - 1] == "line:opentasks" && ids[priorities + 1] == "unfinished:u1")
        // Beside the page column it is among the rows a tap selects, before Next's own.
        #expect(PageColumn.entries(of: Self.h.premeet).map(\.id) == ["row:t-budget", "row:t-vigil"])
        #expect(PageColumn.entries(of: Self.h.premeet.next).map(\.id) == ["row:t-vigil"])
    }

    @Test func noEmptyPartDrawsAName() {
        // With nothing in Next, what it says stands in the rows' place, and no name over it.
        let quiet = Self.places(Self.h.quiet, in: [.next])
        #expect(quiet.map(\.id) == ["next:empty", "line:opentasks"])
        guard case let .quiet(words) = quiet[0].kind else { return #expect(Bool(false)) }
        #expect(words == "Nothing needs you now")
        // A repository with nothing in it draws no part at all.
        let bare = PanePresentation(bar: Self.h.bar, ground: .working, empty: "Nothing to draw a day from yet.")
        #expect(Self.places(bare).isEmpty)
        // Rows, and the name is there once.
        #expect(Self.places(Self.h.full).filter { if case .label = $0.kind { true } else { false } }.map(\.id) == ["next:label"])
    }

    @Test func theLinesThatStandForMoreShareASurface() {
        let pane = Self.h.full
        let slots = PaneSlot.slots(of: pane.next.items, open: [])
        // Next's rows are one list, and the three lines under them another.
        #expect(slots.prefix(7).allSatisfy { PaneRun.of($0.item, open: []) == .rows })
        #expect(slots.suffix(3).map(\.joins) == [Joins(below: true), Joins(above: true, below: true), Joins(above: true)])
        #expect(slots[6].joins == Joins(above: true), "the last row does not join the line under it")
        // What is done, closed, is such a line, and joins a line that stands for more where one follows it; shown,
        // it stands alone over what it holds.
        let lines: [PaneItem] = [.earlier(Self.h.earlier), .line(Self.h.suggestedLine)]
        #expect(PaneSlot.slots(of: lines, open: []).map(\.joins) == [Joins(below: true), Joins(above: true)])
        #expect(PaneSlot.slots(of: lines, open: [], showsDone: true).map(\.joins) == [Joins(), Joins()])
        // Below Next the priorities are a card of their own and the saved plan's row a line of its own: neither
        // joins the other, nor the lines over them, which are another part.
        #expect(PaneSlot.slots(of: pane.below, open: []).map(\.joins) == [Joins(), Joins()])
        #expect(Self.places(pane).first { $0.id == "priorities" }?.joined == false)
        // A row of Next that is opened stands alone, as every row does.
        let opened = PaneSlot.slots(of: pane.next.items, open: ["row:n-lena"])
        #expect(opened[1].joins == Joins() && opened[0].joins == Joins() && opened[2].joins == Joins(below: true))
    }

    @Test func earlierTodayStartsClosedUnderAKeyOfItsOwn() {
        #expect(PaneViewState.showsDoneKey == "today.earlierShown")
        let defaults = UserDefaults.standard
        let before = (defaults.object(forKey: "today.showsDone"), defaults.object(forKey: PaneViewState.showsDoneKey))
        defer {
            defaults.set(before.0, forKey: "today.showsDone")
            defaults.set(before.1, forKey: PaneViewState.showsDoneKey)
        }
        // A device that kept "shown" under the key before starts closed all the same.
        defaults.set(true, forKey: "today.showsDone")
        defaults.removeObject(forKey: PaneViewState.showsDoneKey)
        #expect(!PaneViewState().showsDone)
        // What the owner chooses is kept from then on.
        let state = PaneViewState()
        state.show(done: true)
        #expect(PaneViewState().showsDone)
        state.show(done: false)
        #expect(!PaneViewState().showsDone)
    }

    @Test func whatLooksDoneCanStillBeFinishedSoItsTickCountsDown() {
        // A finish names what it finishes; the day says what can still be finished, and a task offered under Next is among it.
        #expect(Self.h.full.unfinished.isSuperset(of: ["task:d-quota", "task:d-invite", "task:d-rota"]))
        #expect(TodayCommand.done("d-quota").finishing == "task:d-quota")
    }
}
#endif
