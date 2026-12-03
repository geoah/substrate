import Foundation
import SubstrateCore
import SubstrateLocal
import Testing

@testable import TodayCore

// The order of the one column, in each state that changes it: the day leads with Next. Above Next stand only
// what is done today, one closed line, what interrupts (what cannot wait, and a meeting that is on or about to
// start with what is owed at it directly above it) and "Plan the day" while today's plan is not saved; then
// Updates, a named part of its own, directly above Next. Below Next, what is looked up and not worked from: the
// priorities, what yesterday left, and "Today's plan" once it is saved. The clock is the day's last part.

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
        case .priorities: "priorities"
        case .meeting: "meeting"
        case .unfinished: "unfinished"
        case .line: "line"
        case .note: "note"
        case let .row(row):
            switch row.body {
            case .urgent: "urgent"
            // A task's row, or a suggested one's, outside Next: what is owed at a meeting.
            case .task, .heard: "owed"
            case .plan: row.title == "Plan the day" ? "plan" : "saved plan"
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
    /// Where each kind of thing stands among what is above Next, least first.
    static let aboveRank = ["earlier": 1, "urgent": 2, "owed": 3, "meeting": 3, "plan": 4]

    @Test func everyMomentOfTheInventedDayKeepsTheOrder() {
        var seen: Set<String> = []
        for fixture in TodayFixtures.all + TodayFixtures.next {
            let pane = fixture.app.pane
            // The parts in the order drawn, and each thing once.
            let updates = pane.updates?.items ?? []
            #expect(pane.items == pane.above + updates + pane.next.items + pane.below + pane.clock, "\(fixture.name)")
            #expect(Set(pane.items.map(\.id)).count == pane.items.count, "\(fixture.name): a thing is listed once")
            // Above Next: the closed line of what is done, what interrupts, planning. In that order, and nothing else.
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
            // Below Next: the priorities, what yesterday left, the saved plan. In that order, and nothing else.
            let below = kinds(pane.below)
            #expect(below == ["priorities", "yesterday", "saved plan"].filter(below.contains), "\(fixture.name): \(below)")
            // The clock holds none of them, and ends the day.
            let clock = kinds(pane.clock)
            #expect(clock.allSatisfy { ["meeting", "routine", "unfinished", "note", "wrap"].contains($0) }, "\(fixture.name): \(clock)")
            // A plan is one row, above Next until it is saved and below it after.
            #expect(!(above.contains("plan") && below.contains("saved plan")), "\(fixture.name)")
            seen.formUnion(above + below)
        }
        // Each thing whose place the order decides is drawn in some fixture, so the loop above has read it.
        #expect(seen.isSuperset(of: ["earlier", "urgent", "owed", "meeting", "plan", "update", "priorities", "yesterday", "saved plan"]), "\(seen)")
    }

    @Test func planTheDayStandsAboveNextOnlyWhileThePlanIsNotSaved() throws {
        // Not saved: planning comes before working, so its row stands above Next, with nothing but Updates
        // between the two. The priorities are below Next all the same.
        let before = pane("08:40")
        let row = try #require(before.above.first { $0.id == "row:plan" })
        guard case let .row(plan) = row else { return #expect(Bool(false)) }
        #expect(plan.title == "Plan the day" && before.lead == "row:plan")
        #expect(before.above.last?.id == "row:plan")
        let between = before.items.drop { $0.id != "row:plan" }.dropFirst().prefix { $0.id != before.next.items.first?.id }
        #expect(kinds(Array(between)).allSatisfy { $0 == "update" } && between.count == before.updates?.rows.count)
        #expect(!before.below.contains { $0.id == "row:plan" } && before.below.first?.id == "priorities")
        // Saved at 08:44: the same row, by its id, now says "Today's plan" and stands below Next, after the
        // priorities. A view that draws the day as one list of places sees it move.
        let after = pane("11:30")
        #expect(!after.above.contains { $0.id == "row:plan" } && after.above.map(\.id) == ["earlier"])
        #expect(after.below.map(\.id) == ["priorities", "row:plan"])
        guard case let .row(saved)? = after.below.last else { return #expect(Bool(false)) }
        #expect(saved.title == "Today's plan" && saved.trailing == .page(.plan) && after.lead == "row:" + (after.next.rows.first?.id ?? ""))
        // Under the last line of Next, and over the clock.
        let ids = after.items.map(\.id)
        let priorities = try #require(ids.firstIndex(of: "priorities"))
        #expect(ids[priorities - 1] == after.next.items.last?.id && ids[priorities + 2] == after.clock.first?.id)
    }

    @Test func whatIsOwedAtAMeetingThatIsOnOrAboutToStartStandsDirectlyAboveIt() throws {
        // Eleven minutes before, the meeting is on the clock, and what is owed at it is a row of Next like any other.
        let far = pane("14:09")
        let was = try #require(far.next.rows.first { $0.id == "task:p-tomas" }?.row, "open between the owner and Tomas, by the meeting's dossier")
        #expect(!far.above.contains { $0.id == "row:task:p-tomas" } && far.clock.contains { $0.id == "meeting:tomas" })
        // Eight minutes before, the meeting stands above Next with Join, and what is owed at it directly above it.
        let near = pane("14:12")
        let ids = near.above.map(\.id)
        let meeting = try #require(ids.firstIndex(of: "meeting:tomas"))
        #expect(meeting > 0 && ids[meeting - 1] == "row:task:p-tomas", "\(ids)")
        // Under what is done, and the last of what stands above: Updates and Next follow.
        #expect(ids.first == "earlier" && ids.last == "meeting:tomas" && near.lead == "meeting:tomas")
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

    @Test func whatCannotWaitStandsUnderWhatIsDoneAndOverEverythingToDo() throws {
        let pane = pane("11:40")
        // The closed line of what is done, then what interrupts; then Updates, then Next.
        #expect(pane.above.map(\.id) == ["earlier", "row:urgent:inc-2"] && pane.lead == "row:urgent:inc-2")
        #expect(pane.items[2].id.hasPrefix("update:") && pane.updates?.rows.isEmpty == false)
        #expect(pane.ground == .urgent && pane.next.rows.count == 7)
        // What is looked up is below Next, as on every other moment.
        #expect(pane.below.map(\.id) == ["priorities", "row:plan"])
        // With a meeting about to start as well, what cannot wait is over what is owed at that meeting and over
        // the meeting, and it is what leads.
        let both = TodayCoreTests.pane("14:12") { state in
            let record = TodayFixtures.task(
                "gateway", "The gateway is down", flag: "urgent", created: TodayFixtures.at("14:05"), extra: ["prioritySetBy": "owner"])
            state.linked.records[RecordFold.key(record.kind, record.id)] = record
        }
        #expect(kinds(both.above) == ["earlier", "urgent", "owed", "meeting"], "\(both.above.map(\.id))")
        #expect(both.lead == "row:urgent:gateway" && both.ground == .urgent)
    }

    @Test func updatesAreAPartOfTheirOwnDirectlyAboveNextWhateverIsRead() throws {
        // On waking nothing is done yet: planning, then Updates, then Next. What yesterday left is asked after
        // below Next, under the priorities.
        let waking = pane("07:05")
        #expect(waking.above.map(\.id) == ["row:plan"] && waking.below.map(\.id) == ["priorities", "row:yesterday"])
        #expect(waking.items.dropFirst().prefix(3).allSatisfy { $0.id.hasPrefix("update:") } && waking.items[4].id == "row:" + waking.next.rows[0].id)
        // Once something is done, its line is the day's first, and Updates keeps its place. While something from
        // before the first look is unread the ground is the planning one.
        let morning = pane("08:20")
        #expect(morning.above.map(\.id) == ["earlier", "row:plan"] && morning.below.map(\.id) == ["priorities"])
        #expect(engine("08:20").nightWaits && morning.ground == .planning && morning.updates?.rows.count == 3)
        // Read, the part is its head alone, with no row and no line in their place, and it is still a part.
        let read = pane("08:30")
        #expect(read.updates?.rows.isEmpty == true && read.updates?.door.title == "All updates" && !engine("08:30").nightWaits)
        // With something new since, it has rows again, and the rest keeps its order.
        let later = pane("11:30")
        #expect(later.above.map(\.id) == ["earlier"] && later.updates?.rows.isEmpty == false && !engine("11:30").nightWaits)
    }

    @Test func withNothingInNextTheDayKeepsItsOrder() throws {
        let pane = try fixture("today-next-empty")
        #expect(pane.next.rows.isEmpty && pane.next.empty == DayEngine.nothingNeedsYou)
        // What Next says in its rows' place stands where its rows would, with its lines under it; the priorities
        // follow, and then the clock.
        #expect(!kinds(pane.above).contains { ["priorities", "yesterday", "saved plan"].contains($0) })
        #expect(pane.below.first?.id == "priorities" && pane.items == pane.above + (pane.updates?.items ?? []) + pane.next.items + pane.below + pane.clock)
        // Nothing of below leads while nothing is in Next but what yesterday left, the last of what is to act on.
        #expect(pane.lead == nil || pane.lead == "row:yesterday" || pane.clock.contains { $0.id == pane.lead })
    }

    @Test func whatLeadsIsTheFirstThingToActOnInTheOrderDrawn() throws {
        // A routine that is due leads, as its reminder says it; else the plan while it is not saved, which stands
        // above Next.
        #expect(pane("07:05").lead?.hasPrefix("row:routine:") == true && pane("08:20").lead == "row:plan")
        // Yesterday's routine never answered: its row is still in the day at 11:30, below Next. The first of Next
        // leads, since that is the first thing to act on in the order drawn, and not what yesterday left.
        let unanswered: (inout TodayApp.State) -> Void = { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.log && record.id.hasPrefix("b12_") {
                state.linked.records[key] = nil
            }
        }
        let working = pane("11:30", edit: unanswered)
        #expect(working.below.map(\.id) == ["priorities", "row:yesterday", "row:plan"])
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
