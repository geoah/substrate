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
        // Nothing interrupts on this day, so nothing stands above the named parts. Updates under its head, one row
        // a project. Then Next under its head, with the line of what looks done under its rows. Then, with
        // nothing between them, Today under its head: what is done, closed, and the timeline. The saved plan,
        // the priorities, what is not with the owner and the suggested tasks are no places of the day.
        #expect(Array(all.prefix(5)) == ["updates:head", "update:security", "update:api", "update:unfiled", "next:head"])
        #expect(Array(all.dropFirst(5).prefix(8)) == pane.next.rows.map { "row:" + $0.id } + ["line:looksdone"])
        #expect(Array(all.dropFirst(13).prefix(3)) == ["today:head", "earlier", "meeting:tomas"])
        #expect(!all.contains("priorities") && !all.contains("row:plan"))
        #expect(all.last == "row:r-evening" && all.filter { $0.hasPrefix("line:") } == ["line:looksdone"] && all.filter { $0 == "earlier" }.count == 1)
        #expect(all.count == pane.items.count + 3 && Set(all).count == all.count, "each thing has one place, and each named part's head is one more")
        // Each part is drawn by itself as well, so a wider window can give Next and Today a column each: the
        // first column is the same order without Today.
        let first = Self.places(pane, in: PaneSection.besideToday).map(\.id)
        let today = Self.places(pane, in: [.today]).map(\.id)
        #expect(first + today == all && Array(today.prefix(3)) == ["today:head", "earlier", "meeting:tomas"] && first.last == "line:looksdone")
        #expect(PaneSection.allCases == [.above, .updates, .next, .today] && PaneSection.besideToday == [.above, .updates, .next])
        for section in PaneSection.allCases { #expect(Self.places(pane, in: [section]).count >= pane.items(in: section).count) }
    }

    @Test func thePlansRowLeadsNextUntilThePlanIsSavedAndIsTheDoorOnTodaysHeadAfter() throws {
        // "Plan the day" is Next's first row, directly under its head and on the rows' surface, since planning
        // is the next thing to do, and Today's head has no door. Saved, the row is no place of the day: the way
        // back into the plan is the door on Today's head, which stands directly under Next's last line.
        let before = Self.places(Self.h.gate)
        let after = Self.places(Self.h.focus())
        let head = try #require(before.firstIndex { $0.id == "next:head" })
        #expect(before[head + 1].id == "row:plan" && !before[head + 1].joined && before[head + 2].joined, "the first task's row joins it")
        guard case let .slot(slot) = before[head + 1].kind else { return #expect(Bool(false)) }
        #expect(slot.joins == Joins(below: true) && PaneRun.of(slot.item, open: []) == .rows)
        #expect(before.filter { $0.id == "row:plan" }.count == 1 && !after.contains { $0.id == "row:plan" })
        guard case let .head(unsaved)? = before.first(where: { $0.id == "today:head" })?.kind else { return #expect(Bool(false)) }
        #expect(unsaved == PartHead("Today"))
        let today = try #require(after.firstIndex { $0.id == "today:head" })
        guard case let .head(saved) = after[today].kind else { return #expect(Bool(false)) }
        #expect(saved.title == "Today" && saved.door?.title == "Plan" && saved.door?.opens == .plan && saved.door?.spoken == "Today's plan")
        #expect(after[today - 1].id == "line:looksdone", "nothing stands between Next and Today")
        // The door is there while the plan is saved, whatever Today holds: a Today that holds nothing is its
        // head alone, and with no door either it is nothing.
        var bare = Self.h.focus()
        bare.today.items = []
        #expect(Self.places(bare, in: [.today]).map(\.id) == ["today:head"])
        bare.today.door = nil
        #expect(Self.places(bare, in: [.today]).isEmpty)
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
        // What is owed at the meeting, and the meeting with Join; then Updates, and Next.
        #expect(places.prefix(5).map(\.id) == ["row:t-budget", "meeting:tomas", "updates:head", "update:eu", "next:head"])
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
        // Rows, and each named part's head is there once: Updates', Next's with its door, then Today's.
        let heads = Self.places(Self.h.full).filter(\.isHead)
        #expect(heads.map(\.id) == ["updates:head", "next:head", "today:head"])
        guard case let .head(full)? = heads.dropFirst().first?.kind, case let .head(today)? = heads.last?.kind else { return #expect(Bool(false)) }
        #expect(full.title == "Next" && full.door?.title == "All tasks, 80" && full.door?.opens == .openTasks)
        #expect(today == PartHead("Today", door: Self.h.planDoor))
        // Today is headed wherever it has a door or holds anything, and with neither it draws no name.
        var unheaded = Self.h.full
        unheaded.today = TodayPart()
        #expect(Self.places(unheaded, in: [.today]).isEmpty && !Self.places(unheaded).contains { $0.id == "today:head" })
        unheaded.today.items = [.earlier(Self.h.earlier)]
        #expect(Self.places(unheaded, in: [.today]).map(\.id) == ["today:head", "earlier"])
    }

    @Test func updatesAreOnePartUnderItsHeadAndItsClosedRowsShareASurface() throws {
        let pane = Self.h.full
        let places = Self.places(pane, in: [.updates])
        #expect(places.map(\.id) == ["updates:head", "update:security", "update:api", "update:unfiled"])
        // The head every named part has: its name, and the one door to all it holds.
        guard case let .head(head) = places[0].kind else { return #expect(Bool(false)) }
        #expect(head == PartHead("Updates", door: ButtonPresentation("All updates, 8", role: .quiet, opens: .updates)))
        #expect(pane.items(in: .updates) == pane.updates?.items && pane.items(in: .above).allSatisfy { !$0.id.hasPrefix("update") })
        // Rows of one kind on one surface, under the head and apart from it: the part's one list, as Next's rows
        // and Today's lines are.
        #expect(places.map(\.joined) == [false, false, true, true])
        let slots = PaneSlot.slots(of: pane.items(in: .updates), open: [], named: true)
        #expect(slots.map(\.joins) == [Joins(below: true), Joins(above: true, below: true), Joins(above: true)] && slots.allSatisfy { $0.run == .list })
        // A row opened in place is its own card: it stands out of the list, and the rows around it close ranks.
        let opened = PaneSlot.slots(of: pane.items(in: .updates), open: ["update:api"], named: true)
        #expect(opened.map(\.joins) == [Joins(), Joins(), Joins()] && opened[1].run == nil)
        let last = PaneSlot.slots(of: pane.items(in: .updates), open: ["update:unfiled"], named: true)
        #expect(last.map(\.joins) == [Joins(below: true), Joins(above: true), Joins()])
        // With nothing new the part is its head alone, with no row and no line said in their place.
        var read = pane
        read.updates = Self.h.updatesRead
        #expect(Self.places(read, in: [.updates]).map(\.id) == ["updates:head"] && Self.places(read).map(\.id).prefix(2) == ["updates:head", "next:head"])
        // With nothing since the owner stopped it is not drawn at all.
        read.updates = nil
        #expect(Self.places(read, in: [.updates]).isEmpty && !Self.places(read).contains { $0.id.hasPrefix("update") })
        // Where Today has a column of its own, the part stands in the first column, after what stands above.
        let first = Self.places(pane, in: PaneSection.besideToday).map(\.id)
        #expect(first.first == "updates:head" && !Self.places(pane, in: [.today]).contains { $0.id.hasPrefix("update") })
        let near = Self.places(Self.h.premeet, in: PaneSection.besideToday).map(\.id)
        #expect(Array(near.prefix(3)) == ["row:t-budget", "meeting:tomas", "updates:head"])
        // An update's row has no page: beside the page column a tap selects nothing, and it opens in place.
        #expect(!PageColumn.entries(of: pane).contains { $0.id.hasPrefix("update") })
    }

    @Test func theLineThatSaysNowIsOnePlaceOnTheGroundBetweenTwoSurfaces() throws {
        // The line is drawn by itself: it is of no run, so what stands before it ends its surface and what stands
        // after it begins another, with no hairline of a list under the line's own rule.
        let now = PaneItem.now(NowLine(time: "10:40", said: "Now, 10:40"))
        var pane = Self.h.focus()
        let meeting = try #require(pane.today.items.firstIndex { if case .meeting = $0 { true } else { false } })
        pane.today.items.insert(now, at: meeting)
        #expect(now.id == "now" && PaneRun.of(now, open: []) == nil)
        let places = Self.places(pane, in: [.today])
        let at = try #require(places.firstIndex { $0.id == "now" })
        guard case let .slot(slot) = places[at].kind, case let .slot(before) = places[at - 1].kind, case let .slot(after) = places[at + 1].kind else {
            return #expect(Bool(false))
        }
        #expect(!places[at].joined && slot.joins == Joins() && !places[at + 1].joined && !before.joins.below && !after.joins.above)
        // It is one place with one id wherever it stands, so a view sees it move and does not swap it.
        #expect(places.filter { $0.id == "now" }.count == 1 && Self.places(pane).filter { $0.id == "now" }.count == 1)
    }

    @Test func aNamedPartsClosedLinesAreOneList() throws {
        let pane = Self.h.full
        // Next: its rows and the line of what looks done under them are one list, on one surface.
        let next = Self.places(pane, in: [.next])
        #expect(next.map(\.id) == ["next:head"] + pane.next.rows.map { "row:" + $0.id } + ["line:looksdone"])
        #expect(!next[0].joined && !next[1].joined && next.dropFirst(2).allSatisfy(\.joined), "the head is on the ground, and every line after the first joins")
        guard case let .slot(line)? = next.last?.kind else { return #expect(Bool(false)) }
        #expect(line.joins == Joins(above: true) && line.run == .list && PaneRun.of(line.item, open: [], named: true) == .list)
        // Today: what is done, the meetings, the routine that follows them: one list from its first line to its
        // last, so a routine's line that follows a meeting's shares its surface and its hairline.
        let today = Self.places(pane, in: [.today])
        #expect(today.first?.id == "today:head" && !today[1].joined && today.dropFirst(2).allSatisfy(\.joined))
        let kinds: [String] = today.dropFirst().compactMap { place in
            guard case let .slot(slot) = place.kind else { return nil }
            switch slot.item {
            case .earlier: return "earlier"
            case .meeting: return "meeting"
            case .row: return "row"
            default: return "other"
            }
        }
        #expect(kinds.first == "earlier" && kinds.contains("meeting") && kinds.last == "row", "\(kinds)")
        // It is broken only by what is a card of its own. What is done, while it is shown, stands alone over what
        // it holds; a row or a meeting opened in place is a card; and the list goes on after each.
        let shown = Self.places(pane, in: [.today], showsDone: true)
        #expect(!shown[1].joined && !shown[2].joined && shown.dropFirst(3).allSatisfy(\.joined))
        let meeting = try #require(today.first { $0.id.hasPrefix("meeting:") }?.id)
        let opened = PanePlace.places(of: pane, in: [.today], open: [meeting], showsDone: false)
        let at = try #require(opened.firstIndex { $0.id == meeting })
        guard case let .slot(card) = opened[at].kind, case let .slot(before) = opened[at - 1].kind else { return #expect(Bool(false)) }
        #expect(card.joins == Joins() && card.run == nil && !before.joins.below && !opened[at + 1].joined)
        let row = PaneSlot.slots(of: pane.next.items, open: ["row:n-lena"], named: true)
        #expect(row[1].joins == Joins() && row[0].joins == Joins() && row[2].joins == Joins(below: true))
        // Where no head names a part, the lines of one kind are a list and two kinds are two: above Next a
        // task's row does not join a meeting's line.
        let unnamed: [PaneItem] = [.earlier(Self.h.earlier), .line(Self.h.looksDoneLine)] + Array(pane.next.items.prefix(2))
        #expect(PaneSlot.slots(of: unnamed, open: []).map(\.joins) == [Joins(below: true), Joins(above: true), Joins(below: true), Joins(above: true)])
        let named = PaneSlot.slots(of: unnamed, open: [], named: true).map(\.joins)
        #expect(named == [Joins(below: true), Joins(above: true, below: true), Joins(above: true, below: true), Joins(above: true)])
        #expect(PaneSlot.slots(of: Array(unnamed.prefix(2)), open: [], showsDone: true).map(\.joins) == [Joins(), Joins()])
    }

    @Test func whatTodaySaysWhileTheCalendarIsReadIsALineOfItsList() {
        // "Reading the calendar…" is one quiet line of Today's list, between what is done and what is still open:
        // the surface is one while the calendar is read and when it arrives. Anywhere else it is words on the
        // ground.
        let note = PaneItem.note(NoteLine(id: "calendar", text: "Reading the calendar\u{2026}"))
        var pane = Self.h.closing
        pane.today.items.insert(note, at: 1)
        let today = Self.places(pane, in: [.today])
        guard case let .slot(slot) = today[2].kind else { return #expect(Bool(false)) }
        #expect(today[2].id == "note:calendar" && slot.run == .list && slot.joins == Joins(above: true, below: true) && today[3].joined)
        #expect(PaneRun.of(note, open: []) == nil && PaneSlot.slots(of: [note], open: []).first?.run == nil)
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
        // Closed: one place directly under the seventh row, on the rows' surface, and the line of what looks done
        // follows it on the same surface: Next is one list.
        let closed = Self.places(pane, in: [.next])
        #expect(closed.map(\.id) == ["next:head"] + rows + [PanePlace.moreID] + lines)
        guard case let .more(more, joins) = closed[8].kind else { return #expect(Bool(false)) }
        #expect(more.title == "More that needs you, 2" && joins == Joins(above: true, below: true) && closed[8].joined)
        #expect(closed[9].joined, "the line of what looks done ends Next's list")
        // Open: what it holds follows it on the same surface, in the order given, each a row of the day; then the
        // line of what looks done, which ends the list as before.
        let opened = PanePlace.places(of: pane, in: [.next], open: [PanePlace.moreID], showsDone: false)
        #expect(opened.map(\.id) == ["next:head"] + rows + [PanePlace.moreID, "row:n-order", "row:n-dentist"] + lines)
        guard case let .more(_, open) = opened[8].kind else { return #expect(Bool(false)) }
        #expect(open == Joins(above: true, below: true) && opened[9].joined && opened[10].joined && opened[11].joined)
        guard case let .slot(last) = opened[10].kind, case let .slot(end) = opened[11].kind else { return #expect(Bool(false)) }
        #expect(last.joins == Joins(above: true, below: true) && end.joins == Joins(above: true))
        // The row over the line opened in place stands alone as a card, and the line starts a surface that the
        // line of what looks done shares.
        let card = PanePlace.places(of: pane, in: [.next], open: ["row:n-passport"], showsDone: false)
        guard case let .more(_, alone) = card[8].kind else { return #expect(Bool(false)) }
        #expect(alone == Joins(below: true) && !card[8].joined && card[9].joined)
        // With no line of what looks done, the line that says Next holds more ends the list.
        var bare = pane
        bare.next.lines = []
        guard case let .more(_, ends)? = Self.places(bare, in: [.next]).last?.kind else { return #expect(Bool(false)) }
        #expect(ends == Joins(above: true))
        // One column draws it in its place among the day's parts, and where Today has a column the first column
        // has it.
        let all = Self.places(pane).map(\.id)
        #expect(all.filter { $0 == PanePlace.moreID }.count == 1 && all.count == pane.items.count + 4)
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
