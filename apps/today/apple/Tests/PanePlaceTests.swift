#if os(macOS)
import Foundation
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// The places of the day that leads with Next: its four named parts, the
/// name over Next's rows, what it says in their place, which lines share a
/// surface, and how "Earlier today" starts.
@MainActor
@Suite struct PanePlaceTests {
    static let h = HandScenes.self

    static func places(_ pane: PanePresentation, in sections: [PaneSection] = PaneSection.allCases, showsDone: Bool = false) -> [PanePlace] {
        PanePlace.places(of: pane, in: sections, open: [], showsDone: showsDone)
    }

    @Test func oneColumnDrawsTheFourPartsInTheirOrder() {
        let pane = Self.h.full
        let all = Self.places(pane).map(\.id)
        // Above Next, then Next under its name with its lines, then the clock, then what is below. The lines that
        // stand for more are one group under Next, the suggested tasks' the last of them.
        #expect(all.prefix(4) == ["priorities", "row:plan", "happening", "next:label"])
        #expect(
            Array(all.dropFirst(4).prefix(10)) == pane.next.rows.map { "row:" + $0.id } + ["line:looksdone", "line:opentasks", "line:suggested"])
        #expect(all.last == "earlier" && all.filter { $0 == "line:suggested" }.count == 1)
        #expect(all.count == pane.items.count + 1 && Set(all).count == all.count, "each thing has one place, and the name is one more")
        // Each part is drawn by itself as well, so a wider window can give Next and the clock a column each.
        let next = Self.places(pane, in: [.above, .next]).map(\.id)
        let clock = Self.places(pane, in: [.clock, .below]).map(\.id)
        #expect(next + clock == all && clock.first == "meeting:tomas")
        #expect(PaneSection.allCases == [.above, .next, .clock, .below])
        for section in PaneSection.allCases { #expect(Self.places(pane, in: [section]).count >= pane.items(in: section).count) }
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
        #expect(PaneSlot.slots(of: pane.below, open: []).map(\.joins) == [Joins()])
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
