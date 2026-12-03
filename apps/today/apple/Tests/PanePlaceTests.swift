#if os(macOS)
import Foundation
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// The places of the day that leads with Next: its parts in the order
/// drawn, the head over a named part's rows, what Next says in its rows'
/// place, which lines share a surface, and how "Earlier today" starts.
@MainActor
@Suite struct PanePlaceTests {
    static let h = HandScenes.self

    static func places(_ pane: PanePresentation, in sections: [PaneSection] = PaneSection.allCases, showsDone: Bool = false) -> [PanePlace] {
        PanePlace.places(of: pane, in: sections, open: [], showsDone: showsDone)
    }

    @Test func oneColumnDrawsThePartsInTheirOrder() {
        let pane = Self.h.full
        let all = Self.places(pane).map(\.id)
        // The day leads with Next: above it only what is done, closed. Then Updates under its head, one row a
        // project. Then Next under its name with its lines, which are one group, the suggested tasks' the last
        // of them. Then what is below it, the priorities and the saved plan's row. Then the clock.
        #expect(Array(all.prefix(6)) == ["earlier", "updates:head", "update:security", "update:api", "update:unfiled", "next:head"])
        #expect(
            Array(all.dropFirst(6).prefix(10)) == pane.next.rows.map { "row:" + $0.id } + ["line:looksdone", "line:opentasks", "line:suggested"])
        #expect(Array(all.dropFirst(16).prefix(3)) == ["priorities", "row:plan", "meeting:tomas"])
        #expect(all.last == "row:r-evening" && all.filter { $0 == "line:suggested" }.count == 1 && all.filter { $0 == "earlier" }.count == 1)
        #expect(all.count == pane.items.count + 2 && Set(all).count == all.count, "each thing has one place, and each part's head is one more")
        // Each part is drawn by itself as well, so a wider window can give Next and the clock a column each: the
        // first column is the same order without the clock's part.
        let first = Self.places(pane, in: PaneSection.besideTheClock).map(\.id)
        let clock = Self.places(pane, in: [.clock]).map(\.id)
        #expect(first + clock == all && clock.first == "meeting:tomas" && first.last == "row:plan")
        #expect(PaneSection.allCases == [.above, .updates, .next, .below, .clock] && PaneSection.besideTheClock == [.above, .updates, .next, .below])
        for section in PaneSection.allCases { #expect(Self.places(pane, in: [section]).count >= pane.items(in: section).count) }
    }

    @Test func thePlansRowIsOnePlaceAboveNextUntilThePlanIsSavedAndBelowItAfter() throws {
        // "Plan the day" stands above Next, since planning comes before working; saved, the same place, by its
        // id, is below Next's lines and under the priorities: one list of places down the column sees it move.
        let before = Self.places(Self.h.gate).map(\.id)
        let after = Self.places(Self.h.focus()).map(\.id)
        #expect(try #require(before.firstIndex(of: "row:plan")) < (try #require(before.firstIndex(of: "next:head"))))
        #expect(before.last { $0 == "priorities" || $0.hasPrefix("line:") } == "priorities", "the priorities are under Next's lines")
        let plan = try #require(after.firstIndex(of: "row:plan"))
        #expect(after[plan - 1] == "priorities" && after[plan - 2] == "line:suggested")
        #expect(before.filter { $0 == "row:plan" }.count == 1 && after.filter { $0 == "row:plan" }.count == 1)
    }

    @Test func whatIsOwedAtAMeetingAboutToStartStandsDirectlyAboveItOnASurfaceOfItsOwn() throws {
        let places = Self.places(Self.h.premeet)
        // What is done, then what is owed at the meeting, the meeting with Join; then Updates, and Next.
        #expect(places.prefix(6).map(\.id) == ["earlier", "row:t-budget", "meeting:tomas", "updates:head", "update:eu", "next:head"])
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
        // Rows, and each named part's head is there once.
        #expect(Self.places(Self.h.full).filter { if case .head = $0.kind { true } else { false } }.map(\.id) == ["updates:head", "next:head"])
    }

    @Test func updatesAreOnePartUnderItsHeadAndItsClosedRowsShareASurface() throws {
        let pane = Self.h.full
        let places = Self.places(pane, in: [.updates])
        #expect(places.map(\.id) == ["updates:head", "update:security", "update:api", "update:unfiled"])
        // The head every named part has: its name, and the one door to all it holds.
        guard case let .head(head) = places[0].kind else { return #expect(Bool(false)) }
        #expect(head == PartHead("Updates", door: ButtonPresentation("All updates, 8", role: .quiet, opens: .updates)))
        #expect(pane.items(in: .updates) == pane.updates?.items && pane.items(in: .above).allSatisfy { !$0.id.hasPrefix("update") })
        // Rows of one kind on one surface, under the head and apart from it.
        #expect(places.map(\.joined) == [false, false, true, true])
        let slots = PaneSlot.slots(of: pane.items(in: .updates), open: [])
        #expect(slots.map(\.joins) == [Joins(below: true), Joins(above: true, below: true), Joins(above: true)])
        // A row opened in place is its own card: it stands out of the list, and the rows around it close ranks.
        let opened = PaneSlot.slots(of: pane.items(in: .updates), open: ["update:api"])
        #expect(opened.map(\.joins) == [Joins(), Joins(), Joins()])
        #expect(PaneSlot.slots(of: pane.items(in: .updates), open: ["update:unfiled"]).map(\.joins) == [Joins(below: true), Joins(above: true), Joins()])
        // With nothing new the part is its head alone, with no row and no line said in their place.
        var read = pane
        read.updates = Self.h.updatesRead
        #expect(
            Self.places(read, in: [.updates]).map(\.id) == ["updates:head"]
                && Self.places(read).map(\.id).prefix(3) == ["earlier", "updates:head", "next:head"])
        // With nothing since the owner stopped it is not drawn at all.
        read.updates = nil
        #expect(Self.places(read, in: [.updates]).isEmpty && !Self.places(read).contains { $0.id.hasPrefix("update") })
        // Where the clock has a column of its own, the part stands in the first column, after what stands above.
        let first = Self.places(pane, in: PaneSection.besideTheClock).map(\.id)
        #expect(Array(first.prefix(2)) == ["earlier", "updates:head"] && !Self.places(pane, in: [.clock]).contains { $0.id.hasPrefix("update") })
        // An update's row has no page: beside the page column a tap selects nothing, and it opens in place.
        #expect(!PageColumn.entries(of: pane).contains { $0.id.hasPrefix("update") })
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
        let lines = ["line:looksdone", "line:opentasks", "line:suggested"]
        // Closed: one place directly under the seventh row, on the rows' surface. The lines that stand for more
        // follow as a group of their own.
        let closed = Self.places(pane, in: [.next])
        #expect(closed.map(\.id) == ["next:head"] + rows + [PanePlace.moreID] + lines)
        guard case let .more(more, joins) = closed[8].kind else { return #expect(Bool(false)) }
        #expect(more.title == "More that needs you, 2" && joins == Joins(above: true) && closed[8].joined)
        #expect(!closed[9].joined && closed[10].joined && closed[11].joined, "the three lines are one surface, apart from Next's list")
        // Open: what it holds follows it on the same surface, in the order given, each a row of the day; then the
        // lines, apart as before.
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
        // One column draws it in its place among the day's parts, and where the clock has a column the first
        // column has it.
        let all = Self.places(pane).map(\.id)
        #expect(all.filter { $0 == PanePlace.moreID }.count == 1 && all.count == pane.items.count + 3)
        #expect(Self.places(pane, in: PaneSection.besideTheClock).map(\.id).contains(PanePlace.moreID))
        #expect(!Self.places(pane, in: [.clock]).map(\.id).contains(PanePlace.moreID))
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
