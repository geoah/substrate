#if os(macOS)
import Foundation
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// The places of the day that leads with Next: its parts in the order
/// drawn, the head of each named part, what Next says in its rows' place,
/// which lines share a surface, and how "Earlier today" starts.
@MainActor
@Suite struct PanePlaceTests {
    static let h = HandScenes.self

    static func places(_ pane: PanePresentation, in sections: [PaneSection] = PaneSection.allCases, showsDone: Bool = false) -> [PanePlace] {
        PanePlace.places(of: pane, in: sections, open: [], showsDone: showsDone)
    }

    @Test func oneColumnDrawsThePartsInTheirOrder() {
        let pane = Self.h.full
        let all = Self.places(pane).map(\.id)
        // The day leads with Next: above it only what is happening. Then Next under its head, with the line of
        // what looks done under its rows. Then what is below it, the saved plan's row. Then Today under its head:
        // what is done, closed, and the timeline. The priorities, what is not with the owner and the suggested
        // tasks are no places of the day.
        #expect(all.prefix(2) == ["happening", "next:head"])
        #expect(Array(all.dropFirst(2).prefix(8)) == pane.next.rows.map { "row:" + $0.id } + ["line:looksdone"])
        #expect(Array(all.dropFirst(10).prefix(4)) == ["row:plan", "today:head", "earlier", "meeting:tomas"] && !all.contains("priorities"))
        #expect(all.last == "row:r-evening" && all.filter { $0.hasPrefix("line:") } == ["line:looksdone"] && all.filter { $0 == "earlier" }.count == 1)
        #expect(all.count == pane.items.count + 2 && Set(all).count == all.count, "each thing has one place, and each named part's head is one more")
        // Each part is drawn by itself as well, so a wider window can give Next and Today a column each: the
        // first column is the same order without Today.
        let first = Self.places(pane, in: PaneSection.besideToday).map(\.id)
        let today = Self.places(pane, in: [.today]).map(\.id)
        #expect(first + today == all && Array(today.prefix(3)) == ["today:head", "earlier", "meeting:tomas"] && first.last == "row:plan")
        #expect(PaneSection.allCases == [.above, .next, .below, .today] && PaneSection.besideToday == [.above, .next, .below])
        for section in PaneSection.allCases { #expect(Self.places(pane, in: [section]).count >= pane.items(in: section).count) }
    }

    @Test func thePlansRowLeadsNextUntilThePlanIsSavedAndIsBelowItAfter() throws {
        // "Plan the day" is Next's first row, directly under its head and on the rows' surface, since planning
        // is the next thing to do; saved, the same place, by its id, is below Next's line: one list of places
        // down the column sees it move.
        let before = Self.places(Self.h.gate)
        let after = Self.places(Self.h.focus()).map(\.id)
        let head = try #require(before.firstIndex { $0.id == "next:head" })
        #expect(before[head + 1].id == "row:plan" && !before[head + 1].joined && before[head + 2].joined, "the first task's row joins it")
        guard case let .slot(slot) = before[head + 1].kind else { return #expect(Bool(false)) }
        #expect(slot.joins == Joins(below: true) && PaneRun.of(slot.item, open: []) == .rows)
        let plan = try #require(after.firstIndex(of: "row:plan"))
        #expect(after[plan - 1] == "line:looksdone")
        #expect(before.filter { $0.id == "row:plan" }.count == 1 && after.filter { $0 == "row:plan" }.count == 1)
        // What Next says in its rows' place stands under the plan's row, and joins nothing.
        var reading = Self.h.gate
        reading.next.rows = []
        reading.next.empty = "Reading\u{2026}"
        #expect(Array(Self.places(reading, in: [.next]).map(\.id).prefix(3)) == ["next:head", "row:plan", "next:empty"])
        // Beside the page column the plan's row is the first a tap selects, and has the plan's page.
        #expect(PageColumn.entries(of: Self.h.gate).first == PageColumn.Entry(id: "row:plan", route: .plan))
        #expect(PageColumn.entries(of: Self.h.gate.next).map(\.id) == ["row:plan", "row:t-vendor", "row:t-marcus"])
        #expect(PageColumn.of(path: [], selected: nil, entries: PageColumn.entries(of: Self.h.gate)) == PageColumn(route: .plan, row: "row:plan"))
    }

    @Test func whatIsOwedAtAMeetingAboutToStartStandsDirectlyAboveItOnASurfaceOfItsOwn() throws {
        let places = Self.places(Self.h.premeet)
        // What is owed at the meeting, the meeting with Join, what is happening, and Next.
        #expect(places.prefix(4).map(\.id) == ["row:t-budget", "meeting:tomas", "happening", "next:head"])
        // A task's row and a meeting's line are lines of two kinds: neither joins the other's surface.
        #expect(!places[0].joined && !places[1].joined)
        // Today follows Next's rows, under its head: what is done, then the timeline.
        let ids = places.map(\.id)
        let row = try #require(ids.firstIndex(of: "row:t-vigil"))
        #expect(Array(ids[(row + 1)...].prefix(3)) == ["today:head", "earlier", "unfinished:u1"])
        // Beside the page column it is among the rows a tap selects, before Next's own.
        #expect(PageColumn.entries(of: Self.h.premeet).map(\.id) == ["row:t-budget", "row:t-vigil"])
        #expect(PageColumn.entries(of: Self.h.premeet.next).map(\.id) == ["row:t-vigil"])
    }

    @Test func nextIsHeadedWhereverItHasADoorOrRows() {
        // With nothing in Next, what it says stands in the rows' place, under the part's head: the door to every
        // open task is there while one is open, also over "Nothing needs you now".
        let quiet = Self.places(Self.h.quiet, in: [.next])
        #expect(quiet.map(\.id) == ["next:head", "next:empty"])
        guard case let .head(head) = quiet[0].kind, case let .quiet(words) = quiet[1].kind else { return #expect(Bool(false)) }
        #expect(head == PartHead("Next", door: Self.h.door(3)) && words == "Nothing needs you now")
        // With no task open there is no door, and no name is drawn over nothing: what Next says stands alone.
        var none = Self.h.quiet
        none.next.door = nil
        #expect(Self.places(none, in: [.next]).map(\.id) == ["next:empty"])
        // A repository with nothing in it draws no part at all.
        let bare = PanePresentation(bar: Self.h.bar, ground: .working, empty: "Nothing to draw a day from yet.")
        #expect(Self.places(bare).isEmpty)
        // Rows, and each named part's head is there once: Next's with its door, then Today's.
        let heads = Self.places(Self.h.full).filter(\.isHead)
        #expect(heads.map(\.id) == ["next:head", "today:head"])
        guard case let .head(full)? = heads.first?.kind, case let .head(today)? = heads.last?.kind else { return #expect(Bool(false)) }
        #expect(full.title == "Next" && full.door?.title == "All tasks, 80" && full.door?.opens == .openTasks)
        #expect(today == PartHead("Today"))
        // Today is headed wherever it holds anything, and a Today that holds nothing draws no name.
        var unheaded = Self.h.full
        unheaded.today.items = []
        #expect(Self.places(unheaded, in: [.today]).isEmpty && !Self.places(unheaded).contains { $0.id == "today:head" })
        unheaded.today.items = [.earlier(Self.h.earlier)]
        #expect(Self.places(unheaded, in: [.today]).map(\.id) == ["today:head", "earlier"])
    }

    @Test func theLinesThatStandForMoreShareASurface() {
        let pane = Self.h.full
        let slots = PaneSlot.slots(of: pane.next.items, open: [])
        // Next's rows are one list, and the line under them another.
        #expect(slots.prefix(7).allSatisfy { PaneRun.of($0.item, open: []) == .rows })
        #expect(slots.suffix(1).map(\.joins) == [Joins()])
        #expect(slots[6].joins == Joins(above: true), "the last row does not join the line under it")
        // What is done, closed, is such a line, and joins a line that stands for more where one follows it; shown,
        // it stands alone over what it holds.
        let lines: [PaneItem] = [.earlier(Self.h.earlier), .line(Self.h.looksDoneLine)]
        #expect(PaneSlot.slots(of: lines, open: []).map(\.joins) == [Joins(below: true), Joins(above: true)])
        #expect(PaneSlot.slots(of: lines, open: [], showsDone: true).map(\.joins) == [Joins(), Joins()])
        // Below Next the saved plan's row is a line of its own: it does not join the lines over it, which are
        // another part.
        #expect(PaneSlot.slots(of: pane.below, open: []).map(\.joins) == [Joins()])
        #expect(Self.places(pane).first { $0.id == "row:plan" }?.joined == false)
        // A row of Next that is opened stands alone, as every row does.
        let opened = PaneSlot.slots(of: pane.next.items, open: ["row:n-lena"])
        #expect(opened[1].joins == Joins() && opened[0].joins == Joins() && opened[2].joins == Joins(below: true))
    }

    /// Next where more things have a reason to be in it than it has rows:
    /// two that are behind the line, as the core hands them.
    static var more: PanePresentation {
        var pane = h.full
        pane.next.more = NextMore(
            title: "More that needs you, 2",
            rows: [
                h.next(.due, h.taskRow("n-order", "Send the signed order form back", "Was due Tue 17 Nov", flag: nil, state: .next)),
                h.next(.putOff, h.taskRow("n-dentist", "Book the dentist", "Put off twice", flag: nil, state: .next)),
            ])
        return pane
    }

    @Test func theLineThatSaysNextHoldsMoreIsALineOfNextsOwnList() throws {
        let pane = Self.more
        let rows = pane.next.rows.map { "row:" + $0.id }
        let lines = ["line:looksdone"]
        // Closed: one place directly under the seventh row, on the rows' surface. The line of what looks done
        // follows on a surface of its own.
        let closed = Self.places(pane, in: [.next])
        #expect(closed.map(\.id) == ["next:head"] + rows + [PanePlace.moreID] + lines)
        guard case let .more(more, joins) = closed[8].kind else { return #expect(Bool(false)) }
        #expect(more.title == "More that needs you, 2" && joins == Joins(above: true) && closed[8].joined)
        #expect(!closed[9].joined, "apart from Next's list")
        // Open: what it holds follows it on the same surface, in the order given, each a row of the day; then the
        // line, apart as before.
        let opened = PanePlace.places(of: pane, in: [.next], open: [PanePlace.moreID], showsDone: false)
        #expect(opened.map(\.id) == ["next:head"] + rows + [PanePlace.moreID, "row:n-order", "row:n-dentist"] + lines)
        guard case let .more(_, open) = opened[8].kind else { return #expect(Bool(false)) }
        #expect(open == Joins(above: true, below: true) && opened[9].joined && opened[10].joined && !opened[11].joined)
        guard case let .slot(last) = opened[10].kind else { return #expect(Bool(false)) }
        #expect(last.joins == Joins(above: true), "the last of them does not join the line under it")
        // The row over the line opened in place stands alone as a card, and the line starts a surface of its own.
        let card = PanePlace.places(of: pane, in: [.next], open: ["row:n-passport"], showsDone: false)
        guard case let .more(_, alone) = card[8].kind else { return #expect(Bool(false)) }
        #expect(alone == Joins() && !card[8].joined)
        // One column draws it in its place among the day's parts, and where Today has a column the first column
        // has it.
        let all = Self.places(pane).map(\.id)
        #expect(all.filter { $0 == PanePlace.moreID }.count == 1 && all.count == pane.items.count + 3)
        #expect(Self.places(pane, in: PaneSection.besideToday).map(\.id).contains(PanePlace.moreID))
        #expect(!Self.places(pane, in: [.today]).map(\.id).contains(PanePlace.moreID))
        // With nothing behind a line there is no such place.
        #expect(!Self.places(Self.h.full).map(\.id).contains(PanePlace.moreID))
    }

    @Test func whatIsBehindTheLineIsSelectedAndFinishedAsARowOfNext() {
        let pane = Self.more
        // Beside the page column a tap selects such a row as it selects Next's own, which come first.
        let entries = PageColumn.entries(of: pane)
        #expect(entries.map(\.id) == pane.next.rows.map { "row:" + $0.id } + ["row:n-order", "row:n-dentist"])
        #expect(entries.last?.route == .task("n-dentist"))
        #expect(PageColumn.of(path: [], selected: "row:n-order", entries: entries) == PageColumn(route: .task("n-order"), row: "row:n-order"))
        // With nothing selected the page column still holds the page of Next's first row.
        #expect(PageColumn.of(path: [], selected: nil, entries: entries).row == "row:" + pane.next.rows[0].id)
        // Its tick counts down and is taken back as every tick is: the day says it can still be finished.
        #expect(pane.unfinished.isSuperset(of: ["n-order", "task:n-order", "n-dentist", "task:n-dentist"]))
        #expect(!Self.h.full.unfinished.contains("task:n-order"))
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
