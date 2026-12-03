import Foundation
import SubstrateCore
import SubstrateLocal
import Testing

@testable import TodayCore

// The order of the one column, in each state that changes it. Above the named parts stands only what
// interrupts: what cannot wait, and a meeting that is on or about to start with what is owed at it directly
// above it. Then Updates, a named part of its own, directly above Next. "Plan the day" is Next's first row
// while today's plan is not saved. Nothing stands between Next and Today, the day's last part: on its head the
// way back into the plan once it is saved, then what yesterday left, what is done today, and the timeline,
// which the wrap ends. The priorities are no thing of the day.

private func engine(_ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) -> DayEngine {
    DayEngine(TodayPresenter.day(TodayFixtures.state(at: clock, edit: edit), now: TodayFixtures.at(clock), calendar: TodayFixtures.calendar))
}

private func pane(_ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) -> PanePresentation {
    TodayFixtures.present(TodayFixtures.state(at: clock, edit: edit), at: clock).pane
}

private func fixture(_ name: String) throws -> PanePresentation {
    try #require((TodayFixtures.all + TodayFixtures.next).first { $0.name == name }, "no fixture \(name)").app.pane
}

/// What each thing of a part is, in a word: a part's order read at a glance.
private func kinds(_ items: [PaneItem]) -> [String] {
    items.map { item in
        switch item {
        case .update: "update"
        case .earlier: "earlier"
        case .meeting: "meeting"
        case .unfinished: "unfinished"
        case .line: "line"
        case .note: "note"
        case .now: "now"
        case let .row(row):
            switch row.body {
            case .urgent: "urgent"
            // A task's row, or a suggested one's, outside Next: what is owed at a meeting.
            case .task, .heard: "owed"
            case .plan: "plan"
            case .yesterday: "yesterday"
            case .routine: "routine"
            case .wrap: "wrap"
            case .session: "session"
            }
        }
    }
}

@Suite("The order of the one column", .timeLimit(.minutes(10)))
struct PaneOrderTests {
    /// Where each kind of thing stands among what is above the named parts, least first.
    static let aboveRank = ["urgent": 2, "owed": 3, "meeting": 3]
    /// Where each kind of thing stands in Today, least first: what yesterday left, what is done, what is said while
    /// the calendar is read, the timeline with the line that says now in it, and the wrap.
    static let todayRank = ["yesterday": 0, "earlier": 1, "note": 2, "meeting": 3, "routine": 3, "unfinished": 3, "now": 3, "wrap": 4]

    @Test func everyMomentOfTheInventedDayKeepsTheOrder() {
        var seen: Set<String> = []
        for fixture in TodayFixtures.all + TodayFixtures.next {
            let pane = fixture.app.pane
            // The parts in the order drawn, and each thing once.
            let updates = pane.updates?.items ?? []
            #expect(pane.items == pane.above + updates + pane.next.items + pane.today.items, "\(fixture.name)")
            #expect(Set(pane.items.map(\.id)).count == pane.items.count, "\(fixture.name): a thing is listed once")
            // Above the named parts: what interrupts. In that order, and nothing else: what came in is Updates',
            // and what is done today is Today's line.
            let above = kinds(pane.above)
            let ranks = above.map { Self.aboveRank[$0] ?? -1 }
            #expect(!ranks.contains(-1) && ranks == ranks.sorted(), "\(fixture.name): \(above)")
            // Updates: rows of one kind, three at most, each a project that holds something not read.
            #expect(kinds(updates).allSatisfy { $0 == "update" } && updates.count <= 3, "\(fixture.name): \(kinds(updates))")
            #expect((pane.updates?.rows ?? []).allSatisfy { !$0.read && !$0.items.isEmpty }, "\(fixture.name)")
            if !updates.isEmpty { seen.insert("update") }
            // What is owed stands directly above its meeting: after it come only more of what is owed, then a meeting.
            for (index, kind) in above.enumerated() where kind == "owed" {
                #expect(above[(index + 1)...].first { $0 != "owed" } == "meeting", "\(fixture.name): \(above)")
            }
            // Today ends the day: what yesterday left, what is done, what is said while the calendar is read, then
            // everything still open in time order, and the wrap last. In that order, and nothing else.
            let today = kinds(pane.today.items)
            let order = today.map { Self.todayRank[$0] ?? -1 }
            #expect(!order.contains(-1) && order == order.sorted(), "\(fixture.name): \(today)")
            for kind in ["yesterday", "earlier", "note", "now", "wrap"] { #expect(today.filter { $0 == kind }.count <= 1, "\(fixture.name): \(today)") }
            // The line that says now has a routine still open before it, and a meeting or a routine after it.
            if let at = today.firstIndex(of: "now") {
                #expect(today[..<at].contains("routine") && today[(at + 1)...].contains { ["meeting", "routine"].contains($0) }, "\(fixture.name): \(today)")
            }
            #expect(pane.today.title == "Today" && pane.today.head == PartHead("Today", door: pane.today.door), "\(fixture.name)")
            // The plan is one row, Next's first and none of its seven, until it is saved. From then on it is no
            // row of the day: the way back into it is the door on Today's head. Never both.
            let leads = pane.next.plan.map { kinds([.row($0)]) } ?? []
            #expect(leads == ["plan"].filter(leads.contains) && !(pane.next.plan != nil && pane.today.door != nil), "\(fixture.name)")
            #expect(pane.items.filter { $0.id == "row:plan" }.count == (pane.next.plan == nil ? 0 : 1), "\(fixture.name)")
            #expect(pane.next.items.first.map { $0.id == "row:plan" } ?? false == (pane.next.plan != nil), "\(fixture.name)")
            #expect(pane.next.rows.count <= DayEngine.nextLimit && !pane.next.rows.contains { $0.id == "plan" }, "\(fixture.name)")
            if let door = pane.today.door {
                #expect(door.title == "Plan" && door.opens == .plan && door.spoken == "Today's plan", "\(fixture.name)")
                seen.insert("plan door")
            }
            seen.formUnion(above + leads + today)
        }
        // Each thing whose place the order decides is drawn in some fixture, so the loop above has read it.
        #expect(
            seen.isSuperset(of: [
                "earlier", "urgent", "owed", "meeting", "plan", "update", "yesterday", "plan door", "routine", "unfinished", "wrap",
            ]), "\(seen)")
    }

    @Test func planTheDayLeadsNextOnlyWhileThePlanIsNotSaved() throws {
        // Not saved: planning is the next thing to do, so its row is Next's first, on the rows' surface. It is
        // none of the seven, and nothing of it stands above Next. Today's head has no door yet.
        let before = pane("08:40")
        let plan = try #require(before.next.plan)
        #expect(plan.title == "Plan the day" && plan.trailing == .page(.plan) && before.lead == "row:plan")
        #expect(before.next.items.first == .row(plan) && before.next.listed.first == plan && !before.above.contains { $0.id == "row:plan" })
        // Nothing but Updates stands over it: the part is directly above Next.
        let over = Array(before.items.prefix { $0.id != "row:plan" })
        #expect(before.above.isEmpty && kinds(over).allSatisfy { $0 == "update" } && over.count == before.updates?.rows.count)
        #expect(before.next.rows.count == 7 && !before.next.rows.contains { $0.row == plan } && before.next.listed.count == 8)
        #expect(before.items.filter { $0.id == "row:plan" }.count == 1)
        // A window that selects rows selects among Next's own, and the plan's row is the first of them.
        #expect(before.nextRows.first == plan && before.nextRows.dropFirst().prefix(7).map(\.id) == before.next.rows.map(\.id))
        #expect(before.today.door == nil && before.today.head == PartHead("Today"))
        // Saved at 08:44: the row is gone from the day, and the way back into the plan is the door on Today's
        // head, which opens the plan's page. Nothing stands between Next and Today.
        let after = pane("11:30")
        #expect(after.next.plan == nil && !after.items.contains { $0.id == "row:plan" } && after.above.isEmpty)
        let door = try #require(after.today.door)
        #expect(door.title == "Plan" && door.opens == .plan && door.role == .quiet && door.command == nil && door.spoken == "Today's plan")
        #expect(after.today.head == PartHead("Today", door: door) && after.lead == "row:" + (after.next.rows.first?.id ?? ""))
        #expect(after.items == after.above + (after.updates?.items ?? []) + after.next.items + after.today.items)
        // The page the door opens says when the plan was saved and how much it was saved with, as the row did,
        // and how many are still for today.
        let page = engine("11:30").planPage
        #expect(page.title == "Today's plan" && page.saved == "Plan saved at 08:44, thirteen tasks." && page.barLine.hasPrefix("10 for today"))
        // The door is the plan's for as long as it is saved, to the end of the day.
        #expect(pane("22:15").today.door == door && pane("08:43").today.door == nil)
    }

    @Test func whatIsOwedAtAMeetingThatIsOnOrAboutToStartStandsDirectlyAboveIt() throws {
        // Eleven minutes before, the meeting is in Today, and what is owed at it is a row of Next like any other.
        let far = pane("14:09")
        let was = try #require(far.next.rows.first { $0.id == "task:p-tomas" }?.row, "open between the owner and Tomas, by the meeting's dossier")
        #expect(!far.above.contains { $0.id == "row:task:p-tomas" } && timeline(far).contains { $0.id == "meeting:tomas" })
        // Eight minutes before, the meeting stands above Next with Join, and what is owed at it directly above it.
        let near = pane("14:12")
        let ids = near.above.map(\.id)
        let meeting = try #require(ids.firstIndex(of: "meeting:tomas"))
        #expect(meeting > 0 && ids[meeting - 1] == "row:task:p-tomas", "\(ids)")
        // The first thing of the day, and with its meeting all that stands above the named parts: Updates and
        // Next follow.
        #expect(ids == ["row:task:p-tomas", "meeting:tomas"] && near.lead == "meeting:tomas")
        #expect(near.items[ids.count].id.hasPrefix("update:"))
        // It is the row Next drew, with its project, its reason, its first step and its tick.
        guard case let .row(row) = near.above[meeting - 1] else { return #expect(Bool(false)) }
        #expect(row.title == was.title && row.line == was.line && row.project == was.project && row.step == was.step && row.trailing == was.trailing)
        #expect(row.state == .next && row.menu == was.menu)
        // Listed once: Next holds it no more, and the rest of Next is as it was, in its order.
        #expect(near.items.filter { $0.id == "row:task:p-tomas" }.count == 1)
        #expect(near.next.rows.map(\.id) == far.next.rows.map(\.id).filter { $0 != "task:p-tomas" } && near.next.rows.count == 6)
        // The rows a window selects among are the things to work on wherever each stands: it first, then Next's.
        #expect(near.nextRows.map(\.id) == ["task:p-tomas"] + near.next.rows.map(\.id))
        #expect(far.nextRows.map(\.id) == far.next.rows.map(\.id))
        // At every moment a meeting stands above Next, on now or about to start, what is owed at it stands there
        // and nowhere else, in Next's own order.
        for clock in ["14:12", "14:25", "14:35", "19:25", "19:40"] {
            let day = engine(clock)
            let pane = day.pane
            let lines = day.meetingLines.above
            let owed = day.nextEntries.filter { entry in day.nextFacts.owed[entry.task.id].map { meeting in lines.contains { $0.id == meeting.id } } ?? false }
            let rows = owed.map { "row:" + day.nextRow($0).row.id }
            #expect(kinds(pane.above).filter { $0 == "owed" }.count == rows.count, "\(clock): \(pane.above.map(\.id))")
            for (entry, id) in zip(owed, rows) {
                let at = try #require(pane.above.firstIndex { $0.id == id }, "\(clock): \(id) stands above its meeting")
                let under = pane.above[(at + 1)...].first { item in if case .meeting = item { true } else { false } }
                #expect(under?.id == day.nextFacts.owed[entry.task.id].map { "meeting:" + $0.id }, "\(clock): \(id)")
                #expect(!pane.next.rows.contains { "row:" + $0.id == id }, "\(clock): \(id) is no row of Next as well")
            }
        }
        // A meeting that is on now and one about to start both stand above Next, each with its own.
        #expect(pane("14:35").above.compactMap { item -> String? in if case let .meeting(row) = item { row.id } else { nil } } == ["tomas", "viktor"])
    }

    @Test func whatIsOwedAtMeetingsThatShareTimeStandsAboveTheFirstOfTheirLines() throws {
        // The lines of meetings that share time are tied to each other: a row between two of them would part them.
        let day = engine("14:12")
        let tomas = try #require(day.meetingLines.above.first { $0.id == "tomas" })
        var first = tomas
        first.id = "other"
        first.tie = MeetingTie(id: "ov", other: "tomas", second: false, toChoose: true)
        var second = tomas
        second.tie = MeetingTie(id: "ov", other: "other", second: true, toChoose: true)
        let owed = day.owed(of: day.nextEntries, at: [first, second])
        #expect(owed.keys.sorted() == ["other"] && owed["other"]?.map(\.task.id) == ["p-tomas"])
        // By itself, above its own line; and with no meeting above Next nothing is owed there.
        #expect(day.owed(of: day.nextEntries, at: [tomas]).mapValues { $0.map(\.task.id) } == ["tomas": ["p-tomas"]])
        #expect(day.owed(of: day.nextEntries, at: []).isEmpty && engine("11:30").pane.above.allSatisfy { kinds([$0]) != ["owed"] })
    }

    @Test func somethingOwedAboveAMeetingIsNotNothing() throws {
        // The one thing to work on is owed at the meeting about to start: it stands above that meeting, and Next,
        // with no row left, does not say that nothing needs the owner.
        let alone = pane("14:12") { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.task && record.id != "p-tomas" {
                state.linked.records[key] = nil
            }
        }
        #expect(alone.above.contains { $0.id == "row:task:p-tomas" } && alone.next.rows.isEmpty && alone.next.empty == nil)
        // With that task gone as well, it does.
        let none = pane("14:12") { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.task { state.linked.records[key] = nil }
        }
        #expect(none.next.rows.isEmpty && none.next.empty == DayEngine.nothingNeedsYou && kinds(none.above).contains("meeting"))
    }

    @Test func whatCannotWaitStandsOverEverythingToDo() throws {
        let pane = pane("11:40")
        // What interrupts is the day's first thing; then Updates, then Next.
        #expect(pane.above.map(\.id) == ["row:urgent:inc-2"] && pane.lead == "row:urgent:inc-2")
        #expect(pane.items[1].id.hasPrefix("update:") && pane.updates?.rows.isEmpty == false)
        #expect(pane.ground == .urgent && pane.next.rows.count == 7)
        // The way back into the plan is on Today's head, as on every other moment.
        #expect(pane.today.door?.opens == .plan && !pane.items.contains { $0.id == "row:plan" })
        // With a meeting about to start as well, what cannot wait is over what is owed at that meeting and over
        // the meeting, and it is what leads.
        let both = TodayCoreTests.pane("14:12") { state in
            let record = TodayFixtures.task(
                "gateway", "The gateway is down", flag: "urgent", created: TodayFixtures.at("14:05"), extra: ["prioritySetBy": "owner"])
            state.linked.records[RecordFold.key(record.kind, record.id)] = record
        }
        #expect(kinds(both.above) == ["urgent", "owed", "meeting"], "\(both.above.map(\.id))")
        #expect(both.lead == "row:urgent:gateway" && both.ground == .urgent)
    }

    @Test func updatesAreAPartOfTheirOwnDirectlyAboveNextWhateverIsRead() throws {
        // On waking nothing interrupts: Updates is the day's first part, then Next, which planning leads.
        let waking = pane("07:05")
        #expect(waking.above.isEmpty && waking.updates?.rows.count == 3 && waking.next.plan?.id == "plan")
        #expect(waking.items.prefix(3).allSatisfy { $0.id.hasPrefix("update:") } && waking.items[3].id == "row:plan")
        // While something from before the first look is unread the ground is the planning one, and Updates keeps
        // its place.
        let morning = pane("08:20")
        #expect(morning.above.isEmpty && engine("08:20").nightWaits && morning.ground == .planning && morning.updates?.rows.count == 3)
        // Read, the part is its head alone, with no row and no line in their place, and it is still a part.
        let read = pane("08:30")
        #expect(read.updates?.rows.isEmpty == true && read.updates?.door.title == "All updates" && !engine("08:30").nightWaits)
        // With something new since, it has rows again, and the rest keeps its order.
        let later = pane("11:30")
        #expect(later.above.isEmpty && later.updates?.rows.isEmpty == false && !engine("11:30").nightWaits)
        #expect(later.items.first?.id.hasPrefix("update:") == true && later.today.items.first?.id == "earlier")
    }

    @Test func whatYesterdayLeftAndWhatIsDoneLeadToday() throws {
        // On waking nothing is done yet. What yesterday left is asked after as Today's first line, over the
        // routines of the morning, and Today's head has no door while the plan is not saved.
        let waking = pane("07:05")
        #expect(waking.next.plan?.id == "plan" && waking.today.door == nil)
        #expect(Array(waking.today.items.map(\.id).prefix(2)) == ["row:yesterday", "row:routine:g:Morning medication:2026-11-19"])
        // Once something is done, its line is Today's first, one closed line, and nothing of it stands above the
        // named parts or in Updates.
        let morning = pane("08:20")
        #expect(morning.today.items.first?.id == "earlier" && !(morning.above + (morning.updates?.items ?? [])).contains { $0.id == "earlier" })
        // Where both are there, what yesterday left stands first: it asks something, and what is done only says.
        let both = pane("08:20") { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.log && record.id.hasPrefix("b12_") {
                state.linked.records[key] = nil
            }
        }
        #expect(Array(both.today.items.map(\.id).prefix(2)) == ["row:yesterday", "earlier"])
        // At work the rest keeps its order: what is done is still Today's first line.
        #expect(pane("11:30").today.items.first?.id == "earlier")
    }

    @Test func withNothingInNextTheDayKeepsItsOrder() throws {
        let pane = try fixture("today-next-empty")
        #expect(pane.next.rows.isEmpty && pane.next.empty == DayEngine.nothingNeedsYou)
        // What Next says in its rows' place stands where its rows would, with its lines under it; then Today,
        // with the way back into the saved plan on its head.
        #expect(!kinds(pane.above).contains { ["yesterday", "earlier", "plan"].contains($0) })
        #expect(pane.today.door?.opens == .plan && pane.items == pane.above + (pane.updates?.items ?? []) + pane.next.items + pane.today.items)
        // Nothing leads while nothing is in Next but what yesterday left, the last of what is to act on.
        #expect(pane.lead == nil || pane.lead == "row:yesterday" || timeline(pane).contains { $0.id == pane.lead })
    }

    @Test func whatLeadsIsTheFirstThingToActOnInTheOrderDrawn() throws {
        // A routine that is due leads, as its reminder says it; else the plan while it is not saved, which is
        // Next's first row.
        #expect(pane("07:05").lead?.hasPrefix("row:routine:") == true && pane("08:20").lead == "row:plan")
        // Yesterday's routine never answered: its row is still in the day at 11:30, Today's first line. The first
        // of Next leads, since that is the first thing to act on in the order drawn, and not what yesterday left.
        let unanswered: (inout TodayApp.State) -> Void = { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.log && record.id.hasPrefix("b12_") {
                state.linked.records[key] = nil
            }
        }
        let working = pane("11:30", edit: unanswered)
        #expect(working.today.door?.opens == .plan && Array(working.today.items.map(\.id).prefix(2)) == ["row:yesterday", "earlier"])
        #expect(working.lead == "row:task:t-vigil" && working.next.rows.first?.id == "task:t-vigil")
        let ids = working.items.map(\.id)
        #expect(try #require(ids.firstIndex(of: "row:task:t-vigil")) < (try #require(ids.firstIndex(of: "row:yesterday"))))
        // It leads only where nothing stands before it: no plan to make, and nothing in Next.
        let alone = pane("11:30") { state in
            unanswered(&state)
            for (key, record) in state.linked.records where record.kind == TodayKinds.task { state.linked.records[key] = nil }
        }
        #expect(alone.next.rows.isEmpty && alone.lead == "row:yesterday")
    }
}
