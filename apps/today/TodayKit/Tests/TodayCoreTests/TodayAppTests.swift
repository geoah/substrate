import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateDevice
import SubstrateLocal
import SubstrateRuntime
import SubstrateScreens
import SubstrateTesting
import Testing

@testable import TodayCore

/// The pane at a moment of the invented day.
private func pane(_ clock: String, urgent: Bool = true, held: Bool = true, reachable: Bool = true, edit: (inout TodayApp.State) -> Void = { _ in })
    -> PanePresentation
{
    TodayFixtures.present(TodayFixtures.state(at: clock, urgent: urgent, held: held, reachable: reachable, edit: edit), at: clock).pane
}

/// The engine at a moment of the invented day, for what a test reads of it directly.
private func engine(_ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) -> DayEngine {
    DayEngine(TodayPresenter.day(TodayFixtures.state(at: clock, edit: edit), now: TodayFixtures.at(clock), calendar: TodayFixtures.calendar))
}

private func page(_ clock: String, _ route: TodayRoute, edit: (inout TodayApp.State) -> Void = { _ in }) -> PagePresentation {
    TodayFixtures.present(TodayFixtures.state(at: clock, edit: edit), at: clock).page(route)
}

/// A morning on which no routine was logged: the logs are taken out of the invented day.
private func nothingLogged(_ state: inout TodayApp.State) {
    for (key, record) in state.linked.records where record.kind == TodayKinds.log { state.linked.records[key] = nil }
}

private func rows(_ pane: PanePresentation) -> [Row] {
    pane.items.compactMap { if case let .row(row) = $0 { row } else { nil } }
}

private func row(_ pane: PanePresentation, _ id: String) -> Row? { rows(pane).first { $0.id == id } }

/// The rows of one part of the day.
private func rows(_ items: [PaneItem]) -> [Row] {
    items.compactMap { if case let .row(row) = $0 { row } else { nil } }
}

/// The priorities, as their page lists them: the ones the owner flagged.
private func priorities(_ app: TodayPresentation) -> [PriorityEntry] {
    if case let .priorities(page) = app.page(.priorities) { page.entries } else { [] }
}

/// The line for the suggested tasks at the head of the page of every open task, where any waits: "Suggested
/// tasks, 13". The day draws no line of them.
private func suggestedLine(_ page: PagePresentation) -> DayLine? {
    if case let .openTasks(open) = page { open.lines.first { $0.opens == .page(.suggested) } } else { nil }
}

private func meetings(_ pane: PanePresentation) -> [MeetingRow] {
    pane.items.flatMap { item -> [MeetingRow] in
        switch item {
        case let .meeting(meeting): [meeting]
        default: []
        }
    }
}

@Suite("The order of the day", .timeLimit(.minutes(10)))
struct OrderTests {
    @Test func dump() throws {
        guard ProcessInfo.processInfo.environment["TODAY_DUMP"] != nil else { return }
        for fixture in TodayFixtures.all {
            print("==== \(fixture.name)")
            print(outline(fixture.app.pane))
        }
    }

    // The day leads with Next (proposal 111): on waking what came in since the owner stopped is one named part
    // over Next, Updates, and the routine stands in Today at its time, not drawn in full in the day's first
    // place.
    @Test func onWakingWhatCameInIsOneNamedPartAndTheRoutineIsInToday() throws {
        let pane = pane("07:05")
        #expect(pane.ground == .waking)
        // Twelve things on seven projects, all of them new: the head's door counts them, and three rows are drawn.
        let updates = try #require(pane.updates, "something came in since the owner stopped")
        #expect(updates.head == PartHead("Updates", door: ButtonPresentation("All updates, 12", role: .quiet, opens: .updates)))
        // The two that may be the owner's first, the newest first, then a flagged one.
        #expect(updates.rows.map(\.name) == ["Northfield bring-up", "Security hardening", "EU AI Act"])
        // It is a part of its own: nothing of it stands among what is above Next.
        #expect(!pane.above.contains { $0.id.hasPrefix("update") } && pane.items.filter { $0.id.hasPrefix("update:") }.count == 3)
        // One row and one tap for a group: five items, named inside the app only.
        let routine = rows(timeline(pane))[0]
        #expect(routine.title == "Morning medication" && routine.line == "5 items" && routine.state == .next)
        // When it is due is a field of its own, which a view draws in the column the meetings' times stand in.
        #expect(routine.time == "07:30")
        guard case let .routine(card) = routine.body else { return #expect(Bool(false)) }
        #expect(card.items.map(\.name).sorted() == ["Magnesium", "Omega-3", "Probiotic", "Vitamin D", "Zinc"])
        #expect(card.done?.title == "All taken" && card.done?.command == .log(row: routine.id, done: true))
        #expect(card.skip?.title == "Skip" && card.skip?.command == .log(row: routine.id, done: false))
        // Each item has a tick of its own, which logs that one.
        #expect(card.items.allSatisfy { $0.tick?.iconOnly == true && $0.tick?.title == "Taken" && $0.tick?.command == .logOccurrence($0.id, done: true) })
        if case let .tick(all) = routine.trailing { #expect(all.title == "All taken") } else { #expect(Bool(false), "a closed routine ends with its tick") }
        #expect(card.notLogged == nil, "yesterday's were logged")
    }

    @Test func whereLoggingStoppedTheRoutineSaysSoAndYesterdayIsNotAskedAfter() throws {
        let pane = try #require(TodayFixtures.all.first { $0.name == "today-wake-stale" }).app.pane
        guard case let .routine(card) = rows(timeline(pane))[0].body else { return #expect(Bool(false)) }
        #expect(card.notLogged == "Not logged since Sat 17 Oct.")
        // Not a month of doses: nothing of yesterday's routines is asked after, and the task that was due is on the plan page.
        #expect(row(pane, "yesterday") == nil)
        #expect(row(pane, "plan")?.line?.hasSuffix(", one left from yesterday") == true)
    }

    // The suggested tasks are no thing of the day, and one line of the page of every open task: the morning is
    // Updates above Next, the plan's row leading Next, since planning comes before working, and Today directly
    // under Next, with no door on its head yet.
    @Test func theMorningIsUpdatesAboveNextAndThePlansRowLeadingItAndTodayUnderIt() throws {
        let pane = pane("08:20")
        #expect(pane.lead == "row:plan" && pane.ground == .planning)
        // Nothing interrupts, so nothing stands above the named parts. Updates is all that stands over Next; the
        // plan's row is Next's first while the plan is not saved; and what is done today is Today's first line,
        // closed.
        #expect(pane.above.isEmpty && pane.next.plan?.id == "plan" && pane.today.door == nil)
        #expect(pane.updates?.rows.count == 3 && Array(pane.items.map(\.id).dropFirst(2).prefix(2)) == ["update:euai", "row:plan"])
        #expect(pane.today.items.first?.id == "earlier" && pane.items == pane.above + (pane.updates?.items ?? []) + pane.next.items + pane.today.items)
        // The plan's row opens a page, so it ends with the arrow right and a tap opens the page.
        #expect(row(pane, "plan")?.trailing == .page(.plan) && row(pane, "suggested") == nil)
        let suggested = try #require(suggestedLine(page("08:20", .openTasks)), "the suggested tasks are a line of the page of every open task")
        #expect(suggested.title == "Suggested tasks, 10" && suggested.opens == .page(.suggested))
        #expect(!pane.items.contains { $0.id == "line:suggested" }, "the day draws no line of them")
        // On waking, only a routine yesterday left with nothing logged is asked after in the day, by name.
        let waking = try #require(row(TodayCoreTests.pane("07:05"), "yesterday"))
        #expect(waking.title == "Not logged yesterday" && waking.line == "Weekly medication" && waking.glyph == .routine)
        #expect(TodayCoreTests.pane("07:05").lead == "row:routine:g:Morning medication:2026-11-19", "a routine that is due leads, as its reminder says it")
        // What yesterday left is asked after as Today's first line: it is no thing to work from.
        #expect(TodayCoreTests.pane("07:05").above.isEmpty && TodayCoreTests.pane("07:05").next.plan != nil)
        #expect(TodayCoreTests.pane("07:05").today.door == nil && TodayCoreTests.pane("07:05").today.items.first?.id == "row:yesterday")
        #expect(row(TodayCoreTests.pane("07:38"), "yesterday") == nil, "logged at 07:33")
        let saved = TodayCoreTests.pane("08:40")
        #expect(saved.lead == "row:plan")
    }

    @Test func aSavedPlanIsTheDoorOnTodaysHeadAndNeverLeads() throws {
        // Before it is saved the plan's row says what yesterday left. Four meetings that overlap in a row are
        // one overlap to choose, with the two pairs: three, where pairs made four.
        let before = try #require(row(pane("08:40"), "plan"))
        #expect(
            before.title == "Plan the day"
                && before.line == "What is for today and how much each matters, three overlaps to choose, one left from yesterday")
        // Saved, the plan is no row of the day: Today's head has the way back into it, a door that opens its
        // page. The page says what the row said, when the plan was saved and how much it was saved with, and
        // under it how many it still holds for today: thirteen were saved, and three of them are done since.
        let pane = pane("11:30")
        #expect(row(pane, "plan") == nil && pane.next.plan == nil)
        let door = try #require(pane.today.door)
        #expect(door.title == "Plan" && door.opens == .plan && pane.today.head == PartHead("Today", door: door))
        guard case let .plan(plan) = page("11:30", .plan) else { return #expect(Bool(false)) }
        #expect(plan.title == "Today's plan" && plan.saved == "Plan saved at 08:44, thirteen tasks." && plan.barLine == "10 for today, 4 of them High.")
        // Nothing stands above the named parts, Updates is all that stands over Next, and what leads is the first
        // of Next.
        #expect(pane.above.isEmpty && pane.updates != nil)
        #expect(pane.lead == "row:task:t-vigil" && pane.next.rows.first?.id == "task:t-vigil")
        // "Earlier today" keeps its line, Today's first, and what yesterday left is named there with its answer.
        guard case let .earlier(earlier)? = pane.today.items.first else { return #expect(Bool(false)) }
        #expect(earlier.lines.contains { $0.text == "Plan saved." && $0.button == nil })
        #expect(earlier.lines.contains { $0.text == "From yesterday: Verify the safety vendor endpoint claims, moved to today." })
        // The page says it is saved, and has nothing to save until something changes.
        guard case let .plan(page) = page("11:30", .plan) else { return #expect(Bool(false)) }
        #expect(page.saved == "Plan saved at 08:44, thirteen tasks." && !page.save.enabled && page.left.isEmpty)
    }

    // Nothing is folded before a meeting any more: the tasks are in Next and the routines in Today, so the
    // line that held "what waits until you are out" is gone, and the meeting stands above Next with Join.
    @Test func aMeetingWithinTenMinutesStandsAboveNextWithJoinAndNothingIsFolded() throws {
        let pane = pane("07:52")
        #expect(pane.lead == "meeting:physio" && pane.ground == .meeting)
        let above = pane.above.compactMap { item -> MeetingRow? in if case let .meeting(row) = item { row } else { nil } }
        #expect(above.map(\.id) == ["physio"] && above[0].until == "in 8 min")
        #expect(above[0].step?.kind == .join && above[0].step?.title == "Join" && above[0].step?.url == "https://meet.example.com/physio-second")
        // It is drawn once: the clock holds the rest of the day's meetings, and only the next fixed point says how long until it.
        #expect(!timeline(pane).contains { $0.id == "meeting:physio" })
        #expect(meetings(pane).filter { $0.until != nil }.map(\.id) == ["physio"])
        #expect(meetings(pane).filter { $0.step != nil }.map(\.id) == ["physio"], "no meeting hours ahead ends with Join")
        // Next is as it was a minute before: nothing waits behind a sentence.
        #expect(pane.next.rows.map(\.id) == TodayCoreTests.pane("07:49").next.rows.map(\.id) && pane.next.rows.count == 7)
        // A morning routine nobody logged stands in Today with its own way to log it.
        let unlogged = TodayFixtures.present(TodayFixtures.state(at: "07:52", edit: nothingLogged), at: "07:52").pane
        let routine = try #require(rows(timeline(unlogged)).first { if case .routine = $0.body { true } else { false } })
        #expect(routine.title == "Morning medication")
        guard case let .routine(card) = routine.body else { return #expect(Bool(false)) }
        #expect(card.done?.command == .log(row: routine.id, done: true))
    }

    // Tasks stand in Next, in its order (`NextTests`), and no task stands between the meetings.
    @Test func tasksStandInNextAndNeverBetweenTheMeetings() {
        let pane = pane("11:30")
        #expect(pane.ground == .working && pane.lead == "row:task:t-vigil")
        let tasks = pane.next.rows.map(\.row)
        #expect(tasks.count == 7 && tasks.allSatisfy { $0.state == .next }, "nothing of Next is drawn in full by itself")
        #expect(!(pane.above + pane.today.items).contains { $0.id.hasPrefix("row:task:") })
        // The owner's High flag first, then the rest.
        #expect(tasks.map(\.stripe.flag) == [.high, .high, .high, .medium, .medium, .medium, .medium])
        // A task with no first step ends its closed row with its tick, and no flag control.
        guard let vendor = tasks.first(where: { $0.id == "task:p-vendor" }), case let .tick(tick) = vendor.trailing else { return #expect(Bool(false)) }
        #expect(tick.iconOnly && tick.title == "Done" && tick.command == .done("p-vendor") && tick.command?.finishing == "task:p-vendor")
        // The flag is changed from the opened row, and its list never offers Urgent.
        guard case let .task(card) = vendor.body, let door = card.doors.first(where: { $0.id == "flag" }) else { return #expect(Bool(false)) }
        #expect(door.options.rows.map(\.name) == ["High", "Medium", "Low"])
        #expect(door.options.selected?.id == "high")
    }

    @Test func aFlagReordersOnlyWhenItsListIsClosed() async throws {
        let harness = ControllerHarness(TodayFixtures.app, performsEffects: false)
        // The state is laid over through the root's own events.
        await harness.deliver(.discovered(TodayFixtures.discovery))
        await harness.deliver(.records(.loaded(TodayFixtures.records(at: TodayFixtures.at("11:30")), cursor: nil, queue: [])))
        let before = await harness.state
        var state = before
        state.windows.meetings = TodayFixtures.meetings
        let engine = DayEngine(TodayPresenter.day(state, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        let first = try #require(engine.todaysTasks.first { $0.id == "t-pharmacy" })
        #expect(engine.orderFlag(first) == .low)
        var held = state
        held.drafts.held["t-pharmacy"] = .low
        held.linked.records[RecordFold.key(TodayKinds.task, "t-pharmacy")]?.properties["priority"] = "high"
        let open = DayEngine(TodayPresenter.day(held, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        let moved = try #require(open.todaysTasks.first { $0.id == "t-pharmacy" })
        #expect(moved.flag == .high && open.orderFlag(moved) == .low)
        held.drafts.held = [:]
        let closed = DayEngine(TodayPresenter.day(held, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        let settled = try #require(closed.todaysTasks.first { $0.id == "t-pharmacy" })
        #expect(closed.orderFlag(settled) == .high)
    }

    @Test func updatesStandDirectlyAboveTheItemThatLeadsOneRowAProject() throws {
        let pane = pane("11:30")
        let index = try #require(pane.items.lastIndex { if case .update = $0 { true } else { false } })
        // Directly above the next thing to do. Nothing else stands over Next at 11:30: nothing interrupts, and
        // what is done today is Today's line.
        #expect(pane.items[index + 1].id == pane.lead && pane.above.isEmpty)
        let updates = try #require(pane.updates)
        // One row a project, the flagged ones in flag order.
        #expect(updates.rows.map(\.name) == ["Lantern", "Security hardening", "Hiring"] && updates.door.title == "All updates, 4")
        // A row says its project by name, and under it the newest new thing itself, with its time.
        let lantern = updates.rows[0]
        #expect(lantern.when == "09:10" && lantern.items.first?.text == "Callum accepted Friday at 16:30. The 17:20 slot is free.")
        #expect(lantern.end == nil && lantern.tile != nil && lantern.gotIt?.command == .gotIt(project: "lantern"))
        // Opened, a row is its own project's new items and no other project's.
        #expect(updates.rows[1].items.map(\.time) == ["11:12", "09:34"] && updates.rows[1].items.allSatisfy { $0.id.hasPrefix("security-") })
        #expect(updates.rows[1].end == .count("2 new") && updates.rows[1].decision == nil)
    }

    @Test func thePageOfUpdatesListsEveryProjectWithNothingFoldedInside() throws {
        // Something came in on a project with no flag, and something on no project.
        let edit: (inout TodayApp.State) -> Void = { state in
            state.linked.records[RecordFold.key(TodayKinds.digest, "northfield")] = TodayFixtures.digest(
                "northfield", line: "Stefan gave the go-ahead on one node.",
                [("06:23", "Stefan gave the go-ahead on one node.", nil), ("10:40", "Stefan asked when the cable swap can start.", nil)])
        }
        guard case let .updates(page) = page("18:00", .updates, edit: edit) else { return #expect(Bool(false), "the page of every update") }
        // The flagged projects, the one where something urgent waits first and the rest in flag order; then the
        // others, the newest first. Nothing is the owner's to decide by now.
        #expect(page.groups.map(\.label) == ["On your priorities", "The rest"])
        #expect(
            page.groups.map { $0.rows.map(\.name) } == [
                ["Lantern", "EU AI Act", "External API reliability", "Security hardening", "Hiring"], ["On no project", "Northfield bring-up"],
            ])
        #expect(page.groups[0].rows.allSatisfy { $0.stripe.flag != nil } && page.groups[1].rows.allSatisfy { $0.stripe.flag == nil })
        let northfield = try #require(page.rows.first { $0.id == "northfield" })
        #expect(northfield.open?.opens == .project("northfield"))
        #expect(northfield.items.map(\.text) == ["Stefan asked when the cable swap can start."], "its new items and nothing else")
        let unfiled = try #require(page.rows.first { $0.id == TodayKinds.unfiled })
        #expect(unfiled.name == "On no project" && unfiled.tile == nil && unfiled.open == nil)
        #expect(unfiled.items.map(\.text) == ["The Product Review moved to next Thursday."])
        #expect(unfiled.gotIt?.title == "Got it" && page.gotIt?.title == "Got it, all read")
        // The day draws three of them, and its door counts every new item of the page.
        let part = try #require(pane("18:00", edit: edit).updates)
        #expect(part.rows.map(\.name) == ["Lantern", "EU AI Act", "External API reliability"] && part.door.title == "All updates, 9")
        #expect(page.rows.map(\.items.count).reduce(0, +) == 10, "nine new items, and what is marked urgent and waits")
    }

    @Test func anEventOnACalendarThatIsNotTheOwnersIsDrawnNowhere() throws {
        let kind = "providers.substrate.reamde.dev/google/calendar"
        func calendar(_ id: String, _ properties: [String: JSONValue]) -> Record { Record(id: id, kind: kind, properties: properties, version: 1) }
        func on(_ calendar: String, _ event: Record) -> Record {
            var event = event
            event.properties["calendar"] = .object(["ref": .string("\(kind)/\(calendar)")])
            return event
        }
        // Whose a calendar is, by what its record says.
        let mine = calendar("mine", ["primary": true, "accessRole": "owner"])
        let account = "providers.substrate.reamde.dev/google/account/one"
        let addresses = [account: "providers.substrate.reamde.dev/google/emailaddress/me"]
        let second = calendar(
            "second",
            ["account": .string(account), "accessRole": "owner", "dataOwner": .object(["ref": "providers.substrate.reamde.dev/google/emailaddress/me"])])
        let colleague = calendar("colleague", ["accessRole": "reader"])
        #expect(Meeting.isOwn(calendar: mine) && Meeting.isOwn(calendar: second, accountAddresses: addresses))
        #expect(!Meeting.isOwn(calendar: second) && !Meeting.isOwn(calendar: second, accountAddresses: [account: "other"]))
        #expect(!Meeting.isOwn(calendar: colleague) && !Meeting.isOwn(calendar: calendar("team", ["accessRole": "writer"])))
        #expect(!Meeting.isOwn(calendar: calendar("partner", ["accessRole": "owner"])), "another person's calendar, with an owner's rights on it")
        #expect(!Meeting.isOwn(calendar: calendar("put-away", ["primary": true, "accessRole": "owner", "hidden": true])))
        #expect(Meeting.isOwn(calendar: calendar("home", ["title": "Home"])) && !Meeting.isOwn(calendar: calendar("feed", ["isSubscribed": true])))

        // A colleague's calendar the account can see holds two events today, one past and one across a meeting of the owner's.
        func state(at clock: String) -> TodayApp.State {
            TodayFixtures.state(at: clock) { state in
                state.windows.calendars = [mine, second, colleague]
                state.windows.accountAddresses = addresses
                state.windows.meetings = state.windows.meetings.map { on("mine", $0) }
                state.windows.meetings += [
                    on("colleague", TodayFixtures.event("x-early", "09:00", "09:30", "Their standup", people: ["Stefan"])),
                    on("colleague", TodayFixtures.event("x-across", "14:20", "14:50", "Their vendor call", people: ["Stefan"])),
                    on("second", TodayFixtures.event("x-mine", "21:30", "21:45", "Collect the parcel", meet: false)),
                    on("never-read", TodayFixtures.event("x-unknown", "21:50", "21:55", "On a calendar that was not read")),
                ]
            }
        }
        let engine = DayEngine(TodayPresenter.day(state(at: "11:30"), now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        let titles = Set(engine.todaysMeetings.map(\.title))
        #expect(titles.contains("Collect the parcel"), "a second calendar of the owner's own")
        #expect(titles.isDisjoint(with: ["Their standup", "Their vendor call", "On a calendar that was not read"]))
        // And what the fixture holds is all there: its events are on the owner's calendar.
        let plain = DayEngine(TodayPresenter.day(TodayFixtures.state(at: "11:30"), now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        #expect(titles.subtracting(["Collect the parcel"]) == Set(plain.todaysMeetings.map(\.title)))
        #expect(engine.overlaps.map { $0.meetings.map(\.id) } == plain.overlaps.map { $0.meetings.map(\.id) }, "no overlap with what is not theirs")
        // Nowhere in the day or on a page, before it or after it.
        for clock in ["11:30", "18:00"] {
            let app = TodayFixtures.present(state(at: clock), at: clock)
            var words: [String] = []
            collect(String.self, in: app.pane, into: &words)
            for route in [TodayRoute.plan, .priorities, .projects] { collect(String.self, in: app.page(route), into: &words) }
            #expect(!words.contains { $0.contains("Their standup") || $0.contains("Their vendor call") || $0.contains("was not read") }, "at \(clock)")
            #expect(words.contains { $0.contains("Collect the parcel") }, "at \(clock)")
        }
        // What an earlier build kept holds no calendars, and is read.
        let kept = try JSONDecoder().decode(Windows.self, from: Data(#"{"meetings":[],"occurrences":[]}"#.utf8))
        #expect(kept.calendars.isEmpty && kept.ownMeetings.isEmpty)
    }

    // Meetings that overlap in a chain are one choice, not pairs: the four from 17:00 were two questions.
    @Test func meetingsThatShareTimeAreOneChoiceAndAChoiceStrikesTheOnesNotGoneTo() throws {
        // They are lines of the day, one under the other, each tied to the others.
        let morning = pane("08:30")
        let tied = meetings(morning).filter { $0.tie != nil }
        #expect(
            tied.map(\.title) == ["Henrik", "Karim", "Lantern standup", "Callum", "Beacon and Lantern weekly", "Marcus", "Audit tiger team", "Cloud standup"])
        #expect(
            tied.compactMap(\.tie?.id) == ["ov-henrik+karim", "ov-henrik+karim"] + Array(repeating: "ov-standup+callum+weekly+marcus", count: 4) + [
                "ov-audit+cloud", "ov-audit+cloud",
            ])
        #expect(Set(tied.compactMap(\.card.overlap?.name)) == ["The 15:00 overlap", "The 17:20 overlap", "The 21:00 overlap"])
        let all = meetings(morning)
        for (index, row) in all.enumerated() {
            guard let tie = row.tie else { continue }
            // The others are the lines next to it: nothing stands between the lines of one overlap.
            if tie.second { #expect(tie.others.contains(all[index - 1].id)) }
            if !tie.last { #expect(tie.others.contains(all[index + 1].id)) }
        }
        // None is chosen: all are marked, the last of each asks, and none says a line of its own.
        #expect(tied.allSatisfy { $0.tie?.toChoose == true && $0.card.overlap?.options.selected == nil && $0.line == nil && !$0.off })
        #expect(
            tied.map { $0.tie?.ask } == [
                nil, "These two overlap. Choose one.", nil, nil, nil, "These four overlap. Choose which you go to.", nil, "These two overlap. Choose one.",
            ])
        #expect(tied.map { $0.tie?.second } == [false, true, false, true, true, true, false, true])
        #expect(tied.map { $0.tie?.last } == [false, true, false, false, false, true, false, true])
        // Two that start together are each alone; the four in a row are the ways through them, as one list.
        #expect(tied[0].card.overlap?.options.rows.map(\.name) == ["Henrik", "Karim"])
        let chain = try #require(tied[2].card.overlap)
        #expect(
            chain.options.rows.map(\.name) == [
                "Lantern standup, then Beacon and Lantern weekly", "Lantern standup, then Marcus", "Callum, then Marcus",
            ])
        #expect(chain.options.rows[1].line == "You go to Lantern standup and Marcus. Callum and Beacon and Lantern weekly are left.")
        #expect(chain.text == "Lantern standup at 17:00, Callum at 17:20, Beacon and Lantern weekly at 17:30 and Marcus at 17:40 share time.")
        // Chosen: nothing asks, and the ones not gone to are struck through.
        let planned = meetings(pane("11:30")).filter { $0.tie != nil }
        #expect(planned[0].card.overlap?.pill.word == "Chosen" && planned[0].tie?.toChoose == false && planned.allSatisfy { $0.tie?.ask == nil })
        #expect(planned.map(\.off) == [false, true, false, true, true, false, false, true])
        #expect(planned[2].card.overlap?.options.selected?.name == "Lantern standup, then Marcus")
    }

    @Test func theCountToAMeetingIsForTheHourBeforeIt() {
        // Tomas is at 14:20: hours ahead his line says his time alone.
        #expect(meetings(pane("08:30")).first { $0.id == "tomas" }?.until == nil)
        #expect(meetings(pane("13:19")).first { $0.id == "tomas" }?.until == nil)
        #expect(
            meetings(pane("13:20")).first { $0.id == "tomas" }?.until == "in 60 min" || meetings(pane("13:21")).first { $0.id == "tomas" }?.until == "in 59 min"
        )
        #expect(meetings(pane("13:50")).first { $0.id == "tomas" }?.until == "in 30 min")
    }

    // The meeting that is on stands above Next as a line that ends with Join, and opens to what its dossier
    // holds: it is no longer drawn in full by itself.
    @Test func theMeetingThatIsOnStandsAboveNextWithJoin() {
        let pane = pane("14:25")
        #expect(pane.lead == "meeting:tomas" && pane.ground == .meeting)
        let live = meetings(pane).first { $0.id == "tomas" }
        #expect(live?.live == true && live?.leads == false && live?.step?.kind == .join)
        #expect(pane.above.contains { $0.id == "meeting:tomas" } && !timeline(pane).contains { $0.id == "meeting:tomas" })
        #expect(live?.card.purpose?.hasPrefix("Weekly 1:1.") == true)
        #expect(live?.card.betweenTitle == "Open between you and Tomas" && live?.card.between.map(\.id) == ["p-tomas"])
        #expect(live?.card.raise == ["Tomas sent core PR 4127 with no words. It reads as a review request."])
        // The next one comes within ten minutes while this one is on: both stand above Next, in the order they start.
        let both = TodayCoreTests.pane("14:32")
        #expect(both.above.compactMap { item -> String? in if case let .meeting(row) = item { row.id } else { nil } } == ["tomas", "viktor"])
    }

    @Test func theSixGroundsFollowTheMoment() {
        #expect(pane("07:05").ground == .waking)
        #expect(pane("08:30").ground == .planning)
        #expect(pane("11:30").ground == .working)
        #expect(pane("14:25").ground == .meeting)
        #expect(pane("11:40").ground == .urgent)
        #expect(pane("22:15").ground == .closing)
    }

    @Test func nothingInThePaneAssumesADuration() throws {
        // No sizes, no meter, no "may not fit": no word of minutes that is not a real time until a fixed point.
        for fixture in TodayFixtures.all {
            let text = String(decoding: try JSONEncoder().encode(fixture.app.pane), as: UTF8.self)
            #expect(!text.contains("minutes"), "\(fixture.name)")
            #expect(!text.contains("may not fit"), "\(fixture.name)")
        }
    }
}

@Suite("Suggested tasks, the plan and the wrap", .timeLimit(.minutes(10)))
struct SaveCardTests {
    /// The suggested tasks' page at a moment of the invented day.
    private func suggestedPage(_ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) throws -> SuggestedPage {
        guard case let .suggested(page) = page(clock, .suggested, edit: edit) else { throw CancellationError() }
        return page
    }

    @Test func theSuggestedTasksOpenAsAPageOfRowsGroupedByWhatMossFound() throws {
        let pane = pane("08:30")
        // Their line, at the head of the page of every open task, says how many are to answer, which the three
        // Moss would drop are not among, and opens the page: the day lists none of them, and what Moss found is
        // said by the page's groups.
        let suggested = try #require(suggestedLine(page("08:30", .openTasks)))
        #expect(suggested.title == "Suggested tasks, 10" && suggested.opens == .page(.suggested) && row(pane, "suggested") == nil)
        // What a tap does is the line's arrow to the eye, and a sentence to a screen reader.
        #expect(suggested.hint == "They open as a page, one row each. Nothing changes until you save.")
        // The only suggestions the day itself draws are the ones someone is waiting on (`NextTests`): in Next,
        // fresh ones first, whoever has waited longest first and no more than three of them, and the stale fourth
        // behind the line that says Next holds more.
        var listed: [SuggestedItem] = []
        collect(SuggestedItem.self, in: pane, into: &listed)
        #expect(listed.map(\.id) == ["t-stefan", "p-tomas", "t-wei", "p-marcus"])
        #expect(pane.next.rows.filter { $0.rule == .waiting }.map(\.id) == ["heard:t-stefan", "heard:p-tomas", "heard:t-wei"])
        #expect(pane.next.more?.rows.map(\.id).filter { $0.hasPrefix("heard:") } == ["heard:p-marcus"])

        let page = try suggestedPage("08:30")
        // Groups by what the check found, in the order they are answered in: who waits first, and last what
        // Moss would drop, closed. Nothing was left unchecked that morning, so that group is not there.
        #expect(page.groups.map(\.title) == ["Someone is waiting", "Moss would make a task", "Moss is not sure", "Moss would drop"])
        #expect(page.groups.map(\.id) == ["suggested:waiting", "suggested:task", "suggested:unsure", "suggested:dropped"])
        #expect(page.groups.map(\.count) == ["4", "5", "1", "3"] && page.groups.map(\.closed) == [false, false, false, true])
        // Within one, a flagged project's first, then the newest first.
        #expect(page.groups[0].items.map(\.id) == ["t-wei", "p-marcus", "p-tomas", "t-stefan"])
        #expect(page.groups[1].items.map(\.id) == ["p-dataplatform", "p-marco", "p-kenji", "p-ticket", "o-ben"])
        for item in page.items {
            #expect(item.options.rows.map(\.name) == ["Keep as a task", "Done", "Won't do", "Not mine", "Bad suggestion"])
            // Nothing is chosen for the owner on the page: no option is selected, and no row has a Save of its own.
            #expect(item.save == nil && item.other == nil && item.options.selected == nil && !item.pending && item.chosen == nil)
        }
        // Moss's option of each it would make a task carries the pill.
        for item in page.groups[0].items + page.groups[1].items {
            #expect(item.options.rows.first { $0.suggested }?.id == "task" && item.doubt == nil && item.evidence == nil)
        }
        // The page has one Save, which writes what was chosen: nothing yet.
        #expect(page.save.save.title == "Save" && page.save.save.enabled == false)
        #expect(page.save.save.command == .saveSuggested([], words: [:]))
        // One its check says still stands is not ended by age, so it says how old it is and counts nothing down.
        let ben = try #require(page.groups[1].items.last)
        #expect(ben.id == "o-ben" && ben.fade == .init(level: 0, label: "Nine days old."))
        // One the check is unsure of fades by the days nothing new was said about it: heard nine days ago, its
        // thread answered in five days ago, it has two days left.
        let advice = RecordFold.key(TodayKinds.advice, "o-ben")
        let task = RecordFold.key(TodayKinds.task, "o-ben")
        func fade(_ change: (inout TodayApp.State) -> Void = { _ in }) throws -> SuggestedItem.Fade {
            let page = try suggestedPage("08:30") { state in
                state.linked.records[advice]?.properties["verdict"] = "unsure"
                state.linked.records[advice]?.properties["unsureWhy"] = "undecided"
                change(&state)
            }
            return try #require(page.items.first { $0.id == "o-ben" }).fade
        }
        #expect(try fade() == .init(level: 2, label: "Fading. Gone Sat 21 Nov."))
        // Pressing, doubted for a reason that says nothing against it, ended by age before, or where the owner set
        // no quiet days: age ends none of them, and none is said to be gone.
        for (key, name, value) in [
            (task, "priority", "high"), (task, "priority", "urgent"), (advice, "unsureWhy", "openpull"), (advice, "fadedAt", "2026-11-01T03:10:00Z"),
        ] as [(String, String, JSONValue)] {
            #expect(try fade { $0.linked.records[key]?.properties[name] = value }.level == 0, "\(name) \(value)")
        }
        let preference = RecordFold.key(TodayKinds.preference, "default")
        func quiet(_ days: Int) throws -> SuggestedItem.Fade { try fade { $0.linked.records[preference]?.properties["quietDays"] = .number(Decimal(days)) } }
        #expect(try quiet(0) == .init(level: 0, label: "Nine days old."))
        // The owner's own number of days.
        #expect(try quiet(5) == .init(level: 3, label: "Five days with nothing new. It is gone tonight unless you answer."))
        #expect(try quiet(14) == .init(level: 0, label: "Nine days old. It is gone after fourteen days with nothing new."))
        // Put back after it had been closed, it counts from then.
        #expect(
            try fade { state in
                state.linked.records[advice]?.properties["quietSince"] = nil
                state.linked.records[task]?.properties["putBackAt"] = .string(TodayFixtures.stamp(TodayFixtures.at("09:00", day: -1)))
            }.level == 0)
        // Where no check read its thread, its own words are all there is to count from.
        #expect(
            try fade { $0.linked.records[advice]?.properties["quietSince"] = nil }
                == .init(level: 3, label: "Over a week with nothing new. It is gone tonight unless you answer."))
        // Put off, it counts from when it comes back, as the `fade` function does.
        let back = try fade { state in
            state.linked.records[advice]?.properties["quietSince"] = nil
            state.linked.records[task]?.properties["notBefore"] = .string(TodayFixtures.stamp(TodayFixtures.at("00:00", day: -1)))
        }
        #expect(back == .init(level: 0, label: "Nine days old. It is gone after a week with nothing new."))
        // A time the check gives that has not come is not believed.
        #expect(try fade { $0.linked.records[advice]?.properties["quietSince"] = .string(TodayFixtures.stamp(TodayFixtures.at("09:00", day: 3))) }.level == 3)
        // One for a day stays until a week after that day: for tomorrow it has not begun to fade.
        let tomorrow = try fade { state in
            state.linked.records[advice]?.properties["quietSince"] = nil
            state.linked.records[task]?.properties["dueDay"] = .string("2026-11-20")
        }
        #expect(tomorrow == .init(level: 0, label: "Nine days old. It is gone after a week with nothing new."))
    }

    @Test func whatMossWouldDropIsOneClosedGroupAtTheEndWithEveryOptionStillThere() throws {
        let page = try suggestedPage("08:30")
        let dropped = try #require(page.groups.last)
        // The last group, closed until it is opened, whatever the projects: a flagged project's first, then the newest.
        #expect(dropped.title == "Moss would drop" && dropped.count == "3" && dropped.id == "suggested:dropped" && dropped.closed)
        #expect(dropped.items.map(\.id) == ["o-maya", "p-casey", "o-farid"])
        #expect(!page.groups.dropLast().flatMap(\.items).contains { dropped.items.map(\.id).contains($0.id) })
        // Moss's option of each, by the Suggested pill.
        func advised(_ item: SuggestedItem) -> OptionRow? { item.options.rows.first { $0.suggested } }
        for item in dropped.items {
            // Nothing is answered for the owner: every option is there and none is selected. Moss's carries the
            // Suggested pill and its reason, and no other does. A wrong verdict closes nothing by one tap.
            #expect(item.options.rows.map(\.name) == ["Keep as a task", "Done", "Won't do", "Not mine", "Bad suggestion"])
            #expect(item.options.selected == nil && !item.pending && item.save == nil && item.doubt == nil)
            #expect(item.options.rows.filter(\.suggested).count == 1 && advised(item)?.reason != nil)
        }
        // A closed row says what Moss would do with it, since the head of this group does not.
        #expect(dropped.items.map(\.advised) == ["Moss: won't do", "Moss: done", "Moss: won't do"])
        // The page's Save counts what the owner chose, and is not enabled until something is.
        #expect(page.save.save.title == "Save" && page.save.save.enabled == false)
        // Settled: a later message shows it done, and that message is the link.
        let casey = dropped.items[1]
        #expect(advised(casey)?.id == "done" && advised(casey)?.reason == "Marco finished the rename at 00:42 and told Casey.")
        #expect(casey.evidence?.label == "What shows it is done" && casey.evidence?.links.map(\.title) == ["Slack", "Record"])
        #expect(casey.evidence?.links.first?.url == "https://example.slack.com/archives/D0MARCO/p1763512920" && casey.evidence?.task == nil)
        // Merged: the task it is the same as, as a line that opens it. Its project is said, since no header says it.
        let farid = dropped.items[2]
        #expect(advised(farid)?.id == "dismiss" && farid.evidence?.label == "You already have this as a task")
        #expect(farid.evidence?.task?.id == "t-contrib" && farid.evidence?.task?.opens == .task("t-contrib") && farid.evidence?.links.isEmpty == true)
        #expect(farid.chips.project?.id == "tally")
        // Dropped: its reason alone.
        let maya = dropped.items[0]
        #expect(advised(maya)?.id == "dismiss" && maya.fade.level == 3 && maya.evidence == nil && maya.chips.project?.id == "hiring")
        // An advice written before verdicts says the same by its answer: "done" and "dismiss" are dropped, "task" is not.
        let old = try suggestedPage("08:30") { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.advice {
                for name in ["verdict", "quote", "quoteFrom", "waiting", "mergeInto", "checkedAt"] { state.linked.records[key]?.properties[name] = nil }
            }
        }
        #expect(old.groups.last?.items.map(\.id) == ["o-maya", "p-casey", "o-farid"] && old.groups.dropLast().flatMap(\.items).count == 10)
        #expect(old.groups.last?.items[2].evidence == nil, "an old advice names no task it merges into")
        #expect(old.groups.last?.items.allSatisfy { $0.options.selected == nil && $0.options.rows.contains { $0.suggested } } == true)
        // With no advice on them they are not checked yet, and there is no such group.
        let none = try suggestedPage("08:30") { state in
            for id in ["p-casey", "o-farid", "o-maya"] { state.linked.records[RecordFold.key(TodayKinds.advice, id)] = nil }
        }
        #expect(none.groups.map(\.id) == ["suggested:waiting", "suggested:task", "suggested:unsure", "suggested:unchecked"])
        #expect(none.groups.last?.items.map(\.id) == ["o-maya", "p-casey", "o-farid"] && none.groups.last?.closed == false && none.items.count == 13)
    }

    @Test func aSuggestionToKeepSaysTheSentenceThatMakesItYoursAndWhoWaits() throws {
        let items = try suggestedPage("08:30").items
        // The sentence the check quotes is drawn as a quotation where the suggestion's own words do not hold it.
        let stefan = try #require(items.first { $0.id == "t-stefan" })
        #expect(stefan.quote == nil && stefan.proof == "Can you reply on the inventory before Halden and Brightwell on Friday?")
        // Who waits is the row's own line, under the head that says someone does: the opened row does not say it again.
        // Its day is written short, as the reason of its row of Next writes it.
        #expect(stefan.asked == "Stefan is waiting since Tue 17 Nov" && stefan.waiting == nil)
        // Where they do, it is not said twice.
        let kenji = try #require(items.first { $0.id == "p-kenji" })
        #expect(kenji.quote == "I will catch Kenji in the morning, we are in the same office" && kenji.proof == nil && kenji.waiting == nil)
        // On the task's own page, made from a chat message, the sentence is the quoted ask of its reply, drawn once.
        // The quotation's own line names Stefan and when he said it, so that he waits is not said a second time.
        guard case let .task(own) = page("08:30", .task("t-stefan")) else { return #expect(Bool(false)) }
        #expect(own.suggestion?.reply?.ask.quote == stefan.proof && own.suggestion?.proof == nil)
        #expect(own.suggestion?.reply?.ask.line == "Stefan, Tue 17 Nov 11:00" && own.suggestion?.waiting == nil)
        // Where the check says someone else waits than who the quotation's line names, it is still said.
        guard
            case let .task(apart) = page(
                "08:30", .task("t-stefan"),
                edit: {
                    $0.linked.records[RecordFold.key(TodayKinds.advice, "t-stefan")]?.properties["waiting"] = "Halden Brightwell, since Monday 16 November"
                })
        else { return #expect(Bool(false)) }
        #expect(apart.suggestion?.waiting == "Halden is waiting since Mon 16 Nov")
        // Where the suggestion's own words are that sentence, they are the ask and nothing more.
        guard case let .task(same) = page("08:30", .task("p-kenji")) else { return #expect(Bool(false)) }
        #expect(same.suggestion?.reply?.ask.quote == kenji.quote && same.suggestion?.quote == nil && same.suggestion?.proof == nil)
    }

    @Test func savingWhatMossWouldDropWritesOnlyWhatTheOwnerChose() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
        await load(harness, "08:30")
        guard case let .suggested(page) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        // Nothing chosen: the page's Save is not enabled, and sent anyway it writes nothing. Moss's verdict is
        // no answer of the owner's, so a wrong one closes nothing.
        #expect(page.save.save.enabled == false)
        await harness.send(try #require(page.save.save.command))
        #expect(writes(harness).isEmpty)
        #expect(await harness.state.notes?.suggestedSavedAt == nil)
        // The owner agrees with Moss on one and answers another their own way. The third is left alone.
        await harness.send(.suggest("p-casey", .done))
        await harness.send(.suggest("o-maya", .task))
        #expect(writes(harness).isEmpty, "a pick writes nothing")
        guard case let .suggested(picked) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        let dropped = try #require(picked.groups.last)
        #expect(dropped.items.map(\.id) == ["o-maya", "p-casey", "o-farid"])
        #expect(dropped.items.map(\.options.selected?.id) == ["task", "done", nil] && dropped.items.map(\.pending) == [true, true, false])
        // A closed row says the owner's answer, in place of Moss's.
        #expect(dropped.items.map(\.chosen) == ["Your answer: Keep as a task", "Your answer: Done", nil])
        // The pill stays on Moss's option whatever the owner picks.
        #expect(dropped.items.map { $0.options.rows.first { $0.suggested }?.id } == ["dismiss", "done", "dismiss"])
        #expect(picked.save.save.title == "Save 2 answers" && picked.save.save.enabled == true)
        #expect(picked.save.line == "1 is kept as a task and 1 is closed as done.")
        await harness.send(try #require(picked.save.save.command))
        let written = Dictionary(uniqueKeysWithValues: writes(harness).flatMap(\.entries).map { ($0.recordID, $0.properties) })
        #expect(written == ["p-casey": ["status": "done"], "o-maya": ["status": "open"]])
        // The one not chosen is still a suggestion, in the same group, with nothing selected.
        guard case let .suggested(after) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        #expect(after.groups.last?.items.map(\.id) == ["o-farid"] && after.groups.last?.items.first?.options.selected == nil)
        // Alone on its own page it is the same: marked, not selected, and its own Save not enabled.
        guard case let .task(own) = await harness.presentation.page(.task("o-farid")) else { return #expect(Bool(false)) }
        let farid = try #require(own.suggestion)
        #expect(farid.options.selected == nil && farid.options.rows.first { $0.suggested }?.id == "dismiss" && farid.save?.button?.enabled == false)
    }

    @Test func aSuggestionMossIsNotSureOfIsDrawnPlainWithItsDoubtAndCountedToAnswer() async throws {
        let listed = try suggestedPage("08:30")
        // It is in a group of its own, after what Moss would make a task, and not among what Moss would drop.
        let unsure = try #require(listed.groups.first { $0.id == "suggested:unsure" })
        #expect(unsure.title == "Moss is not sure" && unsure.count == "1" && unsure.items.map(\.id) == ["p-origin"] && !unsure.closed)
        #expect(listed.groups.last?.items.contains { $0.id == "p-origin" } == false)
        let origin = try #require(unsure.items.last)
        // A plain suggestion: every option, none selected, none marked Suggested and none with a reason under it.
        #expect(origin.options.rows.map(\.name) == ["Keep as a task", "Done", "Won't do", "Not mine", "Bad suggestion"])
        #expect(origin.options.selected == nil && origin.options.rows.allSatisfy { !$0.suggested && $0.reason == nil })
        // Moss's reason is one quiet line that reads as doubt. The head of its group says Moss is not sure: its row does not.
        #expect(origin.doubt == "Moss is not sure: You said you would ask, and nothing since shows whether you did.")
        #expect(!origin.pending && origin.evidence == nil && origin.proof == nil && origin.quote == "I will ask, though" && origin.advised == nil)
        // It is counted among the ones to answer, and not among the ones Moss would make tasks.
        #expect(suggestedLine(page("08:30", .openTasks))?.title == "Suggested tasks, 10")
        // The pages' branch took the page's own line away: its groups say how many Moss would make tasks, and this is in neither.
        #expect(listed.groups.prefix(2).map(\.count) == ["4", "5"] && !listed.groups.prefix(2).flatMap(\.items).contains { $0.id == "p-origin" })
        // No other suggestion says a doubt.
        #expect(listed.items.filter { $0.doubt != nil }.map(\.id) == ["p-origin"])
        // On its own page the same, with its own Save not enabled until the owner picks.
        guard case let .task(own) = page("08:30", .task("p-origin")) else { return #expect(Bool(false)) }
        #expect(own.suggestion?.doubt == origin.doubt && own.suggestion?.options.selected == nil && own.suggestion?.save?.button?.enabled == false)
        // With no reason written it still says so, in words of its own.
        let bare = try suggestedPage("08:30") { state in
            state.linked.records[RecordFold.key(TodayKinds.advice, "p-origin")]?.properties["reason"] = nil
        }
        #expect(bare.items.first { $0.id == "p-origin" }?.doubt == "Moss is not sure about this one.")

        // Moss has no answer to take for it: its group offers none, and the group above it takes nothing of it.
        #expect(unsure.take == nil)
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
        await load(harness, "08:30")
        await harness.send(try #require(listed.groups[1].take?.command))
        guard case let .suggested(taken) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        await harness.send(try #require(taken.save.save.command))
        #expect(Set(writes(harness).flatMap(\.entries).map(\.recordID)) == ["p-dataplatform", "p-marco", "p-kenji", "p-ticket", "o-ben"])
        guard case let .suggested(after) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        #expect(after.groups.first { $0.id == "suggested:unsure" }?.items.map(\.id) == ["p-origin"])
        #expect(after.save.save.title == "Save" && after.save.save.enabled == false)
        // A pick is an answer like any other, and the doubt stays said beside it.
        await harness.send(.suggest("p-origin", .done))
        guard case let .suggested(picked) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        let chosen = try #require(picked.items.first { $0.id == "p-origin" })
        #expect(chosen.options.selected?.id == "done" && chosen.pending && chosen.doubt == origin.doubt && !chosen.options.rows.contains { $0.suggested })
        #expect(chosen.chosen == "Your answer: Done" && picked.save.save.title == "Save 1 answer")
    }

    @Test func notMineDismissesTheSuggestionAndKeepsACorrectionThatSaysSo() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
        await load(harness, "08:30")
        await harness.send(.suggest("p-marco", .notMine))
        #expect(writes(harness).isEmpty, "a pick writes nothing")
        guard case let .task(own) = await harness.presentation.page(.task("p-marco")) else { return #expect(Bool(false)) }
        // Alone on its page it has no "Keep as a task" for Moss's pill to stand on: it is a task as it stands.
        #expect(own.suggestion?.options.selected?.id == "notmine" && own.suggestion?.options.rows.contains { $0.suggested } == false)
        await harness.send(.saveSuggested(["p-marco"], words: [:]))
        let written = writes(harness).flatMap(\.entries)
        // The task is abandoned as Dismiss does, and the correction names it with the reason and the option's own words.
        #expect(written.first { $0.kind == TodayKinds.task }?.recordID == "p-marco")
        #expect(written.first { $0.kind == TodayKinds.task }?.properties == ["status": "abandoned"])
        let correction = try #require(written.first { $0.kind == TodayKinds.correction })
        #expect(correction.method == .put)
        #expect(correction.properties == ["subject": ["ref": .string("\(TodayKinds.task)/p-marco")], "text": "Not mine", "reason": "notmine"])
        // It is counted as a dismissal, and nothing is asked of the assistant.
        let counts = await harness.state.notes?.suggestedSaved
        #expect(counts == [0, 0, 1, 0])
        #expect(!harness.effects.contains { if case .ask = $0 { true } else { false } })
        // A correction that only names a reason is not the owner's words to the assistant: a suggestion it is
        // about, still open, is asked as before.
        let left = try suggestedPage("08:30") { state in
            let record = Record(
                id: "c-reason", kind: TodayKinds.correction,
                properties: ["subject": ["ref": .string("\(TodayKinds.task)/p-marco")], "text": "Not mine", "reason": "notmine"], version: 1,
                createdAt: TodayFixtures.stamp(TodayFixtures.at("08:29")))
            state.linked.records[RecordFold.key(record.kind, record.id)] = record
        }
        #expect(left.items.contains { $0.id == "p-marco" })
        // Where the repository's corrections cannot say why, the option is not there, and a pick of it is none:
        // nothing is chosen on its row, or alone on its page.
        let edit: (inout TodayApp.State) -> Void = { state in
            state.discovery?.correctionReason = false
            state.drafts.suggested["p-marco"] = .notMine
        }
        let marco = try #require(try suggestedPage("08:30", edit: edit).items.first { $0.id == "p-marco" })
        #expect(marco.options.rows.map(\.id) == ["task", "done", "dismiss", "other"] && marco.options.selected == nil && marco.chosen == nil)
        guard case let .task(alone) = page("08:30", .task("p-marco"), edit: edit) else { return #expect(Bool(false)) }
        #expect(alone.suggestion?.options.rows.map(\.id) == ["done", "dismiss", "other"] && alone.suggestion?.options.selected == nil)
    }

    @Test func aPickIsADraftAndTheAssistantObjectsOnceInPlace() throws {
        let page = try suggestedPage("08:30") { $0.drafts.suggested["p-marcus"] = .dismiss }
        let marcus = try #require(page.items.first { $0.id == "p-marcus" })
        #expect(marcus.options.selected?.id == "dismiss")
        // The pill stays on the assistant's option.
        #expect(marcus.options.rows.first { $0.suggested }?.id == "task")
        #expect(marcus.objection?.heading == "Moss objects, once")
    }

    @Test func savingThePageWritesTheAnswersChosenAndNoOthers() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
        await load(harness, "08:30")
        await harness.send(.suggest("p-kenji", .done))
        await harness.send(.suggest("p-ticket", .task))
        // The one Moss is not sure of has no answer until the owner gives one.
        await harness.send(.suggest("p-origin", .task))
        #expect(writes(harness).isEmpty, "a pick writes nothing")
        guard case let .suggested(page) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        #expect(page.save.save.title == "Save 3 answers" && page.save.line == "2 are kept as tasks and 1 is closed as done.")
        await harness.send(try #require(page.save.save.command))
        let written = writes(harness).flatMap(\.entries)
        // The three chosen, and none of the ten others, whatever Moss would do with them.
        #expect(Set(written.map(\.recordID)) == ["p-kenji", "p-ticket", "p-origin"])
        // The one answered "Already done" is finished, but it is not a row of what was done today,
        // even once the server has stamped when it was completed. A task marked done by hand is.
        var state = await harness.state
        let stamp = JSONValue.string("2026-11-19T08:30:00Z")
        state.linked.records[RecordFold.key(TodayKinds.task, "p-kenji")]?.properties["completedAt"] = stamp
        state.linked.records[RecordFold.key(TodayKinds.task, "p-ticket")]?.properties["status"] = "done"
        state.linked.records[RecordFold.key(TodayKinds.task, "p-ticket")]?.properties["completedAt"] = stamp
        state.notes?.suggestedDone?.remove("p-ticket")
        let rows = DayEngine(TodayPresenter.day(state, now: TodayFixtures.at("08:31"), calendar: TodayFixtures.calendar)).earlier?.rows ?? []
        #expect(!rows.contains { $0.id == "task:p-kenji" } && rows.contains { $0.id == "task:p-ticket" })
        let byID = Dictionary(uniqueKeysWithValues: written.map { ($0.recordID, $0.properties) })
        #expect(byID["p-kenji"] == ["status": "done"])
        #expect(byID["p-ticket"] == ["status": "open"])
        let notes = try #require(await harness.state.notes)
        #expect(notes.suggestedSaved == [2, 1, 0, 0] && notes.suggestedSavedAt == TodayFixtures.at("08:30"))
        // What was answered leaves the page, and the row counts what is left.
        guard case let .suggested(after) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        #expect(!after.items.contains { ["p-kenji", "p-ticket", "p-origin"].contains($0.id) } && after.items.count == 10)
        #expect(after.groups.map(\.id) == ["suggested:waiting", "suggested:task", "suggested:dropped"] && after.groups.map(\.count) == ["4", "3", "3"])
        #expect(after.save.save.title == "Save")
        #expect(suggestedLine(await harness.presentation.page(.openTasks))?.title == "Suggested tasks, 7")
    }

    @Test func aLargeBacklogIsOneRowEachAndEveryRowIsListed() async throws {
        // Their line counts the 110 to answer; the three Moss would close or dismiss are behind it too, in the page's last group.
        #expect(suggestedLine(page("08:30", .openTasks, edit: TodayFixtures.crowd))?.title == "Suggested tasks, 110")
        let page = try suggestedPage("08:30", edit: TodayFixtures.crowd)
        // What Moss would make a task, what no check has looked at, and what it would drop. A row is one line of
        // a list, so every one is listed: none waits behind a button.
        #expect(page.groups.map(\.title) == ["Moss would make a task", "Not checked yet", "Moss would drop"])
        #expect(page.groups.map(\.count) == ["2", "108", "3"] && page.groups.map(\.items.count) == [2, 108, 3])
        #expect(page.groups[0].items.map(\.id) == ["p-kenji", "b-001"])
        // A flagged project's first, then the newest.
        #expect(page.groups[1].items.prefix(6).map(\.id) == ["p-dataplatform", "t-wei", "p-marcus", "b-091", "b-078", "b-065"])
        #expect(page.groups[2].items.map(\.id) == ["o-maya", "b-002", "b-003"])
        // With no advice nothing is marked and no answer can be taken; nothing is selected anywhere.
        #expect(page.groups[1].take == nil && page.groups[1].items.allSatisfy { $0.advised == nil && !$0.options.rows.contains { $0.suggested } })
        #expect(page.items.allSatisfy { $0.options.selected == nil && !$0.pending })
        #expect(page.groups[0].take?.title == "Take Moss's answer for both")

        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
        await load(harness, "08:30", edit: TodayFixtures.crowd)
        await harness.send(.suggest("b-091", .dismiss))
        await harness.send(.suggest("b-078", .task))
        await harness.send(try #require(page.groups[0].take?.command))
        guard case let .suggested(drawn) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        #expect(drawn.groups[1].items.map(\.id) == page.groups[1].items.map(\.id), "a pick moves nothing")
        #expect(drawn.save.save.title == "Save 4 answers" && drawn.save.line == "3 are kept as tasks and 1 is closed as not done.")
        await harness.send(try #require(drawn.save.save.command))
        // Exactly the four chosen are written, of 113.
        let written = writes(harness).flatMap(\.entries)
        #expect(Set(written.map(\.recordID)) == ["p-kenji", "b-001", "b-091", "b-078"])
        #expect(written.first { $0.recordID == "b-091" }?.properties == ["status": "abandoned"])
        // They leave the page, and the rest stay as they were.
        guard case let .suggested(next) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        #expect(next.groups.map(\.id) == ["suggested:unchecked", "suggested:dropped"] && next.groups.map(\.count) == ["106", "3"])
        #expect(next.save.save.title == "Save" && next.save.save.enabled == false)
        // Four of the 110 to answer were written.
        #expect(suggestedLine(await harness.presentation.page(.openTasks))?.title == "Suggested tasks, 106")
    }

    @Test func badSuggestionWithNothingTypedIsWhatTheRowsMenuWritesUnderThatName() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
        await load(harness, "08:30")
        await harness.send(.suggest("p-marco", .other))
        // Saved with no words, only spaces: the suggestion is bad and that is all there is to say. It is dismissed,
        // and the fixed words are kept for whoever suggests tasks, as the long press writes them.
        await harness.send(.saveSuggested(["p-marco"], words: ["p-marco": "  "]))
        let entries = writes(harness).flatMap(\.entries)
        #expect(entries.filter { $0.kind == TodayKinds.task }.map(\.recordID) == ["p-marco"])
        #expect(entries.filter { $0.kind == TodayKinds.task }.allSatisfy { $0.properties == ["status": "abandoned"] })
        let correction = try #require(entries.first { $0.kind == TodayKinds.correction })
        #expect(correction.properties == ["subject": ["ref": .string("\(TodayKinds.task)/p-marco")], "text": "Bad suggestion", "reason": "other"])
        // Nothing is asked of the assistant, the pick is one no more, and it is counted among what will not be done.
        #expect(!harness.effects.contains { if case .ask = $0 { true } else { false } })
        let picked = await harness.state.drafts.suggested["p-marco"]
        let counts = await harness.state.notes?.suggestedSaved
        #expect(picked == nil && counts == [0, 0, 1, 0])
        // The same records as the row's menu writes under the same name.
        let menu = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
        await load(menu, "08:30")
        await menu.send(.row(task: "p-marco", .bad))
        let same = writes(menu).flatMap(\.entries)
        #expect(same.map(\.kind) == entries.map(\.kind) && same.map(\.properties) == entries.map(\.properties))
    }

    @Test func badSuggestionKeepsTheOwnersWordsAndSendsThemToTheAssistantAboutThatTask() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
        await load(harness, "08:30")
        await harness.send(.suggest("p-marco", .other))
        guard case let .suggested(page) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        let marco = try #require(page.items.first { $0.id == "p-marco" })
        // Chosen, it shows its field; the pill stays on the assistant's option.
        #expect(marco.options.selected?.id == "other" && marco.other?.placeholder == "What is wrong, or what to do instead")
        #expect(marco.options.rows.first { $0.suggested }?.id == "task" && marco.pending && marco.chosen == "Your answer: Bad suggestion")
        #expect(writes(harness).isEmpty, "nothing is written before the Save")

        // Saved with two others the owner chose, in one Save.
        await harness.send(.suggest("p-tomas", .task))
        await harness.send(.suggest("o-ben", .task))
        guard case let .suggested(chosen) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        #expect(chosen.save.save.title == "Save 3 answers" && chosen.save.line == "2 are kept as tasks and 1 is marked a bad suggestion.")
        guard case let .saveSuggested(ids, _)? = chosen.save.save.command else { return #expect(Bool(false)) }
        #expect(Set(ids) == ["p-marco", "p-tomas", "o-ben"])
        await harness.send(.saveSuggested(ids, words: ["p-marco": " Marco asked about the offsite, not what I drink. Ask him the dates. "]))
        let written = writes(harness).flatMap(\.entries)
        let correction = try #require(written.first { $0.kind == TodayKinds.correction })
        let path = "\(TodayKinds.task)/p-marco"
        #expect(correction.method == .put)
        #expect(
            correction.properties == [
                "subject": ["ref": .string(path)], "text": "Marco asked about the offsite, not what I drink. Ask him the dates.",
            ])
        #expect(!written.contains { $0.recordID == "p-marco" }, "the task itself is not changed: Moss acts on it")
        #expect(Set(written.filter { $0.kind == TodayKinds.task }.map(\.recordID)) == ["p-tomas", "o-ben"])
        // The words go to the assistant about that task, with the task as the turn's context.
        guard case let .ask(exchange, message, context, _, _)? = harness.effects.last(where: { if case .ask = $0 { true } else { false } }) else {
            return #expect(Bool(false))
        }
        #expect(exchange.subject == .task("p-marco") && context == [path])
        #expect(message == "Marco asked about the offsite, not what I drink. Ask him the dates.")
        let counts = await harness.state.notes?.suggestedSaved
        #expect(counts == [2, 0, 0, 1])

        // It is with Moss: not asked again, not counted, and drawn where it stood with what was said while the
        // exchange is here.
        guard case let .suggested(after) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        let group = try #require(after.groups.first { $0.id == "suggested:task" })
        #expect(group.items.map(\.id) == ["p-dataplatform", "p-marco", "p-kenji", "p-ticket"] && group.count == "3")
        let told = try #require(group.items.first { $0.id == "p-marco" })
        #expect(told.told?.words == "Marco asked about the offsite, not what I drink. Ask him the dates.")
        #expect(told.told?.answer?.state == .waiting && told.options.isEmpty && told.chosen == nil && told.advised == "With Moss")
        // Moss's answer is taken for the three that still wait, and not for the one that is with it.
        #expect(group.take?.title == "Take Moss's answer for all 3")
        #expect(group.take?.command == .suggestAdvised(["p-dataplatform", "p-kenji", "p-ticket"]))
        #expect(suggestedLine(await harness.presentation.page(.openTasks))?.title == "Suggested tasks, 7")
        await harness.deliver(.answer(exchange.id, .done("I asked Marco for the dates and dismissed the suggestion.")))
        guard case let .suggested(answered) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        #expect(answered.items.first { $0.id == "p-marco" }?.told?.answer?.text == "I asked Marco for the dates and dismissed the suggestion.")
        // On its own page it says the same, once: the box under it does not hold that exchange a second time.
        guard case let .task(own) = await harness.presentation.page(.task("p-marco")) else { return #expect(Bool(false)) }
        #expect(own.suggestion?.told?.answer?.state == .done && own.suggestion?.told?.words.hasPrefix("Marco asked") == true)
        #expect(own.suggestion?.options.isEmpty == true && own.card.moss?.exchanges.isEmpty == true)
        // Closed, it leaves the page; the record stays for whoever suggests tasks.
        await harness.send(.closeAnswer(exchange.id))
        guard case let .suggested(closed) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        #expect(!closed.items.contains { $0.id == "p-marco" })
    }

    @Test func aCorrectedSuggestionIsAskedAgainOnlyOnceItChanges() throws {
        func correction(_ clock: String) -> Record {
            Record(
                id: "c1", kind: TodayKinds.correction,
                properties: ["subject": ["ref": .string("\(TodayKinds.task)/p-marco")], "text": "Not what he asked."], version: 1,
                createdAt: TodayFixtures.stamp(TodayFixtures.at(clock)))
        }
        func ids(_ edit: @escaping (inout TodayApp.State) -> Void) throws -> [String] {
            try suggestedPage("08:30", edit: edit).items.map(\.id)
        }
        // The suggestion was written at 00:40: words said after that stand, and it is with Moss.
        #expect(try !ids { $0.linked.records[RecordFold.key(TodayKinds.correction, "c1")] = correction("08:00") }.contains("p-marco"))
        // Rewritten since, it is a suggestion again.
        let rewritten = try ids { state in
            state.linked.records[RecordFold.key(TodayKinds.correction, "c1")] = correction("08:00")
            state.linked.records[RecordFold.key(TodayKinds.task, "p-marco")]?.updatedAt = TodayFixtures.stamp(TodayFixtures.at("08:10"))
        }
        #expect(rewritten.contains("p-marco"))
        // A repository that does not keep such words offers the three answers and no other.
        let without = try suggestedPage("08:30") { state in
            state.discovery?.present.removeAll { $0 == TodayKinds.correction }
            state.drafts.suggested["p-marco"] = .other
        }
        #expect(without.items.allSatisfy { $0.options.rows.map(\.id) == ["task", "done", "dismiss"] && $0.other == nil })
    }

    @Test func otherIsNotWrittenWhereTheRepositoryDoesNotKeepIt() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
        await load(harness, "08:30")
        var discovery = TodayFixtures.discovery
        discovery.present.removeAll { $0 == TodayKinds.correction }
        await harness.deliver(.discovered(discovery))
        await harness.send(.suggest("p-marco", .other))
        harness.clearTrace()
        // The pick is no pick there: nothing is selected, Save is not enabled, and sent anyway it writes nothing.
        guard case let .task(page) = await harness.presentation.page(.task("p-marco")) else { return #expect(Bool(false)) }
        #expect(page.suggestion?.options.rows.map(\.id) == ["done", "dismiss"] && page.suggestion?.options.selected == nil)
        #expect(page.suggestion?.save?.button?.enabled == false)
        await harness.send(.saveSuggested(["p-marco"], words: ["p-marco": "Not what he asked."]))
        #expect(writes(harness).isEmpty)
        #expect(!harness.effects.contains { if case .ask = $0 { true } else { false } })
    }

    @Test func aSuggestionSaysWhenItWasHeardOnlyWhereItsRecordSaysSo() throws {
        let page = try suggestedPage("08:30", edit: TodayFixtures.crowd)
        let items = page.items
        // The record names when the words were said: that, and not when the suggestion was written four minutes later.
        #expect(items.first { $0.id == "p-kenji" }?.origin == "Heard Wed 18 Nov 21:37, from a message, with Kenji")
        #expect(items.first { $0.id == "p-marcus" }?.origin == "Heard Thu 22 Oct 17:00, from a message, with Marcus")
        // An older record says only when it was written, and is not called heard.
        #expect(items.first { $0.id == "b-091" }?.origin == "Suggested today 07:31")
        // It fades by when it was said: one the check is unsure of, written yesterday from words two weeks old, is gone tonight.
        let late = try suggestedPage("08:30") { state in
            let key = RecordFold.key(TodayKinds.task, "p-marco")
            state.linked.records[key]?.createdAt = TodayFixtures.stamp(TodayFixtures.at("22:59", day: -1))
            state.linked.records[key]?.properties["originAt"] = .string(TodayFixtures.stamp(TodayFixtures.at("15:06", day: -15)))
            let advice = RecordFold.key(TodayKinds.advice, "p-marco")
            state.linked.records[advice]?.properties["verdict"] = "unsure"
            state.linked.records[advice]?.properties["unsureWhy"] = "undecided"
        }
        let old = try #require(late.items.first { $0.id == "p-marco" })
        #expect(old.origin == "Heard Wed 4 Nov 15:06, from a message, with Marco" && old.fade.level == 3)
    }

    @Test func thePlanListsNoSuggestedTaskAndHasADoorToTheirPage() throws {
        guard case let .plan(plan) = page("08:30", .plan, edit: TodayFixtures.crowd) else { return #expect(Bool(false)) }
        let listed = Set(plan.groups.flatMap { $0.items + $0.more }.map(\.id))
        #expect(!listed.contains { $0.hasPrefix("b-") } && !listed.contains("p-kenji"))
        #expect(plan.suggested == "110 suggested tasks wait for an answer, on a page of their own. Moss would drop three more.")
        #expect(plan.suggestedOpen?.opens == .suggested)
        guard case let .plan(none) = page("11:30", .plan) else { return #expect(Bool(false)) }
        #expect(none.suggested == nil && none.suggestedOpen == nil)
        // With every one put off nothing is asked, and there is no door to an empty page.
        let later = page("08:30", .plan) { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.task && record.properties["status"] == "proposed" {
                state.linked.records[key]?.properties["notBefore"] = .string(TodayFixtures.stamp(TodayFixtures.at("23:00")))
            }
        }
        guard case let .plan(later) = later else { return #expect(Bool(false)) }
        #expect(later.suggested == nil && later.suggestedOpen == nil)
    }

    // A suggestion is no row of its own in the day: every one waits behind their line at the head of the page of
    // every open task, and the ones someone is waiting on are in Next (`NextTests`).
    @Test func aSuggestionHeardInTheDayWaitsBehindTheLineOfThePageOfEveryOpenTask() throws {
        // At 16:35 one suggestion was heard after the others were saved, and nobody waits on it.
        let few = pane("16:35")
        #expect(!rows(few).contains { $0.id.hasPrefix("heard:") || $0.id == "suggested" })
        let line = try #require(suggestedLine(page("16:35", .openTasks)))
        #expect(line.title == "Suggested tasks, 1" && line.opens == .page(.suggested))
        // The day draws no line of them, and the door on Next's head, which leads to that page, counts the one.
        #expect(!few.items.contains { $0.id == "line:suggested" } && few.next.lines.allSatisfy { $0.id != "suggested" })
        // With a hundred waiting it is still one line: it counts the 99 to answer, and the two Moss would drop are behind it too.
        let many = try #require(suggestedLine(page("16:35", .openTasks, edit: TodayFixtures.crowd)))
        #expect(many.title == "Suggested tasks, 99")
        // With none, the page has no line for them.
        #expect(suggestedLine(page("11:30", .openTasks)) == nil)
    }

    // The wrap says no count of the suggested tasks that wait: their own line says it, at the head of the page of
    // every open task.
    @Test func theWrapListsNoSuggestedTaskAndLeavesTheirCountToTheirOwnLine() throws {
        let crowded = pane("22:15", edit: TodayFixtures.crowd)
        guard case let .wrap(card) = try #require(row(crowded, "wrap")).body else { return #expect(Bool(false)) }
        // What it says of them is what was saved today, never how many wait.
        var said: [String] = []
        collect(String.self, in: card, into: &said)
        #expect(!said.contains { $0.contains("99") || $0.contains("101") || $0.contains("not answered") })
        var items: [SuggestedItem] = []
        collect(SuggestedItem.self, in: card, into: &items)
        #expect(items.isEmpty, "the wrap never lists a suggested task")
        let line = try #require(suggestedLine(page("22:15", .openTasks, edit: TodayFixtures.crowd)))
        #expect(line.title == "Suggested tasks, 99" && line.opens == .page(.suggested))
        // Nor does its closed line count what is done beside "Earlier today": it says what carries over.
        #expect(row(pane("22:15"), "wrap")?.line == "Five things carry over")
    }

    @Test func aDescriptionIsDrawnAsMarkdownWithoutABracketedRecordPath() throws {
        let said = """
            Agreed on the call: you would send everyone the answers.

            **Question:** do the drafts need the same sign-off? (source: providers.example.dev/chat/message/chat-733f1dd2ad0a) Seen again on 21 November.
            """
        // Where the words came from is the task's origin already: a record's path in brackets is not shown.
        #expect(
            Words.prose(said)
                == "Agreed on the call: you would send everyone the answers.\n\n**Question:** do the drafts need the same sign-off? Seen again on 21 November.")
        #expect(
            Words.prose("Both asked (sources: a.example.dev/chat/message/m1, a.example.dev/chat/message/m2 and a.example.dev/mail/message/m3).")
                == "Both asked.")
        #expect(Words.prose("Asked twice (see (a.example.dev/chat/message/m1)).") == "Asked twice (see).")
        // Brackets that say something stay, and so does a record named in the sentence, which is drawn as its pill.
        #expect(Words.prose("He agreed (twice, by Friday).") == "He agreed (twice, by Friday).")
        #expect(Words.prose("See a.example.dev/chat/message/m1 for the rest.") == "See a.example.dev/chat/message/m1 for the rest.")
        #expect(Words.prose("> But yes.\n> > Fixing it") == "But yes.\nFixing it")
        // A cut never leaves a mark or a link open.
        #expect(
            Words.excerpt("Intro words here and **a bold run that is cut in the middle of it** end.", limit: 40)
                == "Intro words here and a bold run that\u{2026}")
        #expect(Words.excerpt("**Whole:** kept as it was written.", limit: 40) == "**Whole:** kept as it was written.")
        #expect(
            Words.excerpt("Read [the proposal for the new bastion](https://example.com/a/long/address) today", limit: 30)
                == "Read the proposal for the new\u{2026}")
        #expect(Words.excerpt("Run `make check` and then `make all the things` twice", limit: 34) == "Run `make check` and then make\u{2026}")
        #expect(Words.closed("one *two") == "one two" && Words.closed("**one** *two* three") == "**one** *two* three")
        // A row's line draws no Markdown: there the same words are plain.
        #expect(Words.plain("**Question:** see [the doc](https://example.com/x) and `the script`") == "Question: see the doc and the script")

        // A suggested task's description on the page, whole on its own page, and a task's line in the day.
        let key = RecordFold.key(TodayKinds.task, "p-marco")
        func lay(_ state: inout TodayApp.State) { state.linked.records[key]?.properties["description"] = .string(said) }
        let item = try #require(try suggestedPage("08:30", edit: lay).groups.flatMap(\.items).first { $0.id == "p-marco" })
        // A text a little over a card's cut is shown whole, with its marks; cut, it would keep them closed.
        #expect(item.quote == Words.prose(said) && item.brief == nil)
        #expect(
            Words.excerpt(said)
                == "Agreed on the call: you would send everyone the answers. **Question:** do the drafts need the same sign-off? Seen again\u{2026}")
        guard case let .task(own) = page("08:30", .task("p-marco"), edit: lay) else { return #expect(Bool(false)) }
        #expect(own.suggestion?.quote == Words.prose(said) && own.suggestion?.brief == nil)
        // A row of the day says why it is in Next and never its description: where a task has no reason to give,
        // the opening words of its description are its line on the plan's page, as plain words.
        let engine = engine("11:30") { state in
            state.linked.records[RecordFold.key(TodayKinds.task, "t-leo")]?.properties["priorityReason"] = nil
            state.linked.records[RecordFold.key(TodayKinds.task, "t-leo")]?.properties["description"] =
                "**Question:** which of the decisions are [ours](https://example.com/x)?"
            state.linked.records[RecordFold.key(TodayKinds.task, "t-leo")]?.properties["dueDay"] = nil
            state.linked.records[RecordFold.key(TodayKinds.task, "t-leo")]?.properties["notBefore"] = TodayFixtures.ts("10:00")
            // Made on an earlier day and moved to today: one made today would say when it was added.
            state.linked.records[RecordFold.key(TodayKinds.task, "t-leo")]?.createdAt = TodayFixtures.stamp(TodayFixtures.at("09:00", day: -3))
        }
        #expect(engine.why(try #require(engine.day.task("t-leo"))) == "Question: which of the decisions are ours?")
    }

    // No task is drawn open without being asked any more (the day leads with Next, proposal 111), so none
    // shows a part of its description behind "Show all": a row of Next is its name and why it is there, and
    // opened it shows all of what it holds.
    @Test func anOpenTaskShowsAllOfItsDescriptionAndARowOfTheDayItsReason() throws {
        let long = TodayFixtures.longDescription
        let short = "Asked in the finance channel whether the October ledger was checked against the bank export, and you said you would look\u{2026}"
        #expect(Words.excerpt(long) == short && short.count <= Words.excerptLimit + 1)
        #expect(Words.excerpt("One line.\n\nAnother.") == "One line. Another.", "a short text is one paragraph, not cut")
        #expect(Words.excerpt("> But yes.\n> > Fixing it") == "But yes. Fixing it", "a quote's marks are not words")
        #expect(Words.excerpt(String(repeating: "a", count: 300)).count == Words.excerptLimit + 1, "a run with no word to cut at is still cut")
        // A suggested task on the page, and on a project's or a person's page.
        let suggested = try suggestedPage("08:30", edit: TodayFixtures.crowd)
        let crowded = try #require(suggested.groups.flatMap(\.items).first { $0.id == "b-091" })
        #expect(crowded.brief?.text == short && crowded.quote == long)
        #expect(suggested.groups.flatMap(\.items).first { $0.quote == "I will get to it this week." }?.brief == nil, "a short one has no button")
        // A text a little over the cut is whole: no button for a dozen words.
        let some = String(repeating: "word ", count: 30) + "end."
        func lay(_ state: inout TodayApp.State) {
            TodayFixtures.crowd(&state)
            state.linked.records[RecordFold.key(TodayKinds.task, "b-091")]?.properties["description"] = .string(some)
        }
        let near = try #require(try suggestedPage("08:30", edit: lay).groups.flatMap(\.items).first { $0.id == "b-091" })
        #expect(some.count > Words.excerptLimit && some.count <= Words.excerptWholeLimit && near.quote == some && near.brief == nil)
        // A row of Next: closed, its name and why it is there. Opened, the card holds all of the description.
        let day = pane("11:30", edit: TodayFixtures.longTasks)
        let first = try #require(row(day, "task:t-ledger"))
        guard case let .task(open) = first.body else { return #expect(Bool(false)) }
        #expect(first.state == .next && first.line == "Due today" && open.details == long)
        // A task with no reason to give: the opening words of its description are its line on the plan's page,
        // cut once and shorter than a card's, a line being narrower. Its card holds all of it.
        let engine = engine("11:30", edit: TodayFixtures.longTasks)
        let archive = try #require(engine.day.task("t-archive"))
        let line = "Asked in the finance channel whether the October ledger was checked against the\u{2026}"
        #expect(engine.reason(archive) == nil && engine.why(archive) == line && line.count <= Words.lineExcerptLimit + 1)
        #expect(engine.taskCard(archive).details == long)
        // A short description is whole, and one of blank lines alone is none.
        func lay(_ text: String) -> (inout TodayApp.State) -> Void {
            { state in
                TodayFixtures.longTasks(&state)
                state.linked.records[RecordFold.key(TodayKinds.task, "t-ledger")]?.properties["description"] = .string(text)
            }
        }
        guard case let .task(few) = try #require(row(pane("11:30", edit: lay("Two accounts.\n\nBoth small.")), "task:t-ledger")).body else {
            return #expect(Bool(false))
        }
        #expect(few.details == "Two accounts.\n\nBoth small.")
        guard case let .task(none) = try #require(row(pane("11:30", edit: lay(" \n\n ")), "task:t-ledger")).body else {
            return #expect(Bool(false))
        }
        #expect(none.details == nil)
        // The task's own page shows all of it as well, and its line does not say its opening.
        guard case let .task(own) = page("11:30", .task("t-archive"), edit: TodayFixtures.longTasks) else { return #expect(Bool(false)) }
        #expect(own.card.details == long && own.line == nil)
        guard case let .task(suggestion) = page("08:30", .task("b-091"), edit: TodayFixtures.crowd) else { return #expect(Bool(false)) }
        #expect(suggestion.suggestion?.quote == long && suggestion.suggestion?.brief == nil)
    }

    @Test func thePlanPageTicksWhatIsSuggestedAndNeverAMessage() throws {
        guard case let .plan(plan) = page("08:40", .plan) else { return #expect(Bool(false)) }
        #expect(plan.groups.prefix(5).map(\.name) == ["EU AI Act", "External API reliability", "Lantern", "GitHub orgs", "Hiring"])
        let all = plan.groups.flatMap { $0.items + $0.more }
        #expect(all.filter(\.suggested).allSatisfy { $0.ticked })
        #expect(all.first { $0.id == "t-proxy" }?.ticked == true)
        #expect(all.first { $0.id == "t-keys" }?.ticked == false)
        // What yesterday left is the first section: each task by name with its own list, and nothing chosen for the owner.
        #expect(plan.leftTitle == "Left from yesterday" && plan.left.map(\.id) == ["p-vendor"] && !all.contains { $0.id == "p-vendor" })
        let left = try #require(plan.left.first)
        #expect(left.title == "Verify the safety vendor endpoint claims" && left.chips.project?.name == "External API reliability")
        #expect(left.line == "Was due Wed 18 Nov. A day late, and the vendors saw last night's errors." && left.chips.pills.isEmpty)
        #expect(left.options.rows.map(\.name) == ["Today", "Tomorrow, Fri 20 Nov", "Won't do"] && left.options.selected == nil)
        #expect(plan.barLine.hasSuffix("One from yesterday has no answer yet."))
        #expect(plan.overlaps.count == 3 && plan.overlaps.allSatisfy { $0.options.selected == nil })
        #expect(plan.sends.rows.allSatisfy { !$0.selected })
        #expect(plan.save.title == "Save the plan" && plan.save.enabled)
        // The plan offers no message to send here, so the bar says nothing of one.
        #expect(plan.sends.rows.isEmpty && plan.barLine.hasPrefix("Save ") && !plan.barLine.contains("message"))
        #expect(plan.opening == "Free until Tomas at 14:20, then meetings until 21:30, with gaps at 16:30, 18:15 and 20:30.")
    }

    @Test func savingThePlanKeepsOnlyWhatWasTicked() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:40"), performsEffects: false)
        await load(harness, "08:40")
        await harness.send(.planPick("t-leo"))
        await harness.send(.planFlag("t-leo", .medium))
        await harness.send(.planOverlap("ov-henrik+karim", option: "\(TodayFixtures.eventKind)/henrik"))
        // What yesterday left: a choice is a draft too, and the option chosen again takes it back.
        await harness.send(.planLeft("p-vendor", option: "drop"))
        await harness.send(.planLeft("p-vendor", option: "drop"))
        let taken = await harness.state.drafts.plan?.left
        #expect(taken?.isEmpty == true)
        await harness.send(.planLeft("p-vendor", option: "today"))
        guard case let .plan(draft) = await harness.presentation.page(.plan) else { return #expect(Bool(false)) }
        #expect(draft.left.first?.options.selected?.id == "today" && !draft.barLine.contains("from yesterday"))
        #expect(writes(harness).isEmpty, "the plan is a draft until it is saved")
        await harness.send(.planSave)
        let written = writes(harness).flatMap(\.entries)
        // The one left from yesterday is for today: its day moves, and the plan holds it.
        #expect(written.first { $0.recordID == "p-vendor" }?.properties == ["dueDay": "2026-11-19"])
        let noted = await harness.state.notes?.yesterday["y-task:p-vendor"]
        #expect(noted == "today")
        let flag = try #require(written.first { $0.recordID == "t-leo" })
        #expect(flag.properties?["priority"] == "medium" && flag.properties?["prioritySetBy"] == "owner")
        let plan = written.filter { $0.kind == TodayKinds.plan }
        #expect(plan.map(\.recordID) == ["d20261119", "d20261119"] && plan.map(\.method) == [.put, .patch])
        #expect(plan[0].properties == ["day": "2026-11-19"])
        let picked = (plan[1].properties?["picked"]?.array ?? []).compactMap(\.text)
        #expect(picked.contains("\(TodayKinds.task)/t-leo") && !picked.contains("\(TodayKinds.task)/t-keys"))
        #expect(picked.contains("\(TodayKinds.task)/p-vendor"))
        #expect(plan[1].properties?["savedAt"] == .string("2026-11-19T08:40:00Z"))
        #expect(plan[1].properties?["overlaps"]?.array?.first?["chosen"]?.text == "\(TodayFixtures.eventKind)/henrik")
        #expect(await harness.state.drafts.plan == nil)
    }

    @Test func whatYesterdayLeftCanLeaveTodayOrBeDroppedFromThePlan() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:40"), performsEffects: false)
        await load(harness, "08:40")
        await harness.send(.planLeft("p-vendor", option: "tomorrow"))
        guard case let .plan(draft) = await harness.presentation.page(.plan) else { return #expect(Bool(false)) }
        #expect(draft.barLine.contains("One from yesterday leaves today."))
        await harness.send(.planSave)
        let moved = try #require(writes(harness).flatMap(\.entries).first { $0.recordID == "p-vendor" })
        #expect(
            moved.properties == ["dueDay": "2026-11-20", "notBefore": "2026-11-20T00:00:00Z", "deferrals": 1])
        let picked = (writes(harness).flatMap(\.entries).last?.properties?["picked"]?.array ?? []).compactMap(\.text)
        #expect(!picked.contains("\(TodayKinds.task)/p-vendor"))

        let other = ControllerHarness(TodayFixtures.app, environment: environment("08:40"), performsEffects: false)
        await load(other, "08:40")
        await other.send(.planLeft("p-vendor", option: "drop"))
        await other.send(.planSave)
        #expect(writes(other).flatMap(\.entries).first { $0.recordID == "p-vendor" }?.properties == ["status": "abandoned"])
        // Answered, it is named with its answer in what is done, and is asked after no more.
        let lines = await other.presentation.pane.items.compactMap { item -> [String]? in
            if case let .earlier(earlier) = item { earlier.lines.map(\.text) } else { nil }
        }.flatMap { $0 }
        #expect(lines.contains("From yesterday: Verify the safety vendor endpoint claims, won't do."))
        guard case let .plan(after) = await other.presentation.page(.plan) else { return #expect(Bool(false)) }
        #expect(after.left.isEmpty && after.leftTitle == nil)
    }

    @Test func aTaskPutOnTodayIsCountedAndTickedWhereverTodayIsDrawn() async throws {
        // What Moss adds when the owner asks: an open task in a project, `notBefore` now, no flag and no due day.
        let added = TodayFixtures.task(
            "m-caddies", "Test the drive caddies", list: "hiring", created: TodayFixtures.at("08:35"), extra: ["notBefore": TodayFixtures.ts("08:35")])
        func lay(_ state: inout TodayApp.State) { state.linked.records[RecordFold.key(added.kind, added.id)] = added }
        // Before the plan is saved: its project's line in the list of projects counts it open, the page of open
        // tasks says when it was added (it was made today, so nothing moved it here), and the plan has it ticked.
        guard case let .projects(projects) = page("08:40", .projects, edit: lay) else { return #expect(Bool(false)) }
        #expect(projects.everything.first { $0.id == "hiring" }?.line?.hasPrefix("3 open") == true)
        guard case let .openTasks(open) = page("08:40", .openTasks, edit: lay) else { return #expect(Bool(false)) }
        #expect(open.groups.first { $0.id == "hiring" }?.rows.first { $0.id == "m-caddies" }?.line == "You added it at 08:35")
        guard case let .plan(plan) = page("08:40", .plan, edit: lay) else { return #expect(Bool(false)) }
        let hiring = try #require(plan.groups.first { $0.id == "hiring" })
        #expect(hiring.count == "1 today" && hiring.items.map(\.id) == ["m-caddies"] && hiring.items[0].ticked && hiring.items[0].suggested)
        // Added after the plan was saved, it is today's all the same.
        let after = DayEngine(TodayPresenter.day(TodayFixtures.state(at: "11:30", edit: lay), now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        #expect(after.todaysTasks.contains { $0.id == "m-caddies" })
        #expect(after.nextCandidates(with: after.nextFacts).first { $0.task.id == "m-caddies" }?.reason == "You added it at 08:35")
        guard case let .plan(saved) = page("11:30", .plan, edit: lay) else { return #expect(Bool(false)) }
        #expect(saved.groups.flatMap { $0.items + $0.more }.first { $0.id == "m-caddies" }?.ticked == true)
        // Unticked and saved, it leaves today: its place is taken back.
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30", edit: lay)
        await harness.send(.planPick("m-caddies"))
        await harness.send(.planSave)
        #expect(writes(harness).flatMap(\.entries).first { $0.recordID == "m-caddies" }?.properties == ["notBefore": .null])
    }

    @Test(arguments: [false, true]) func aClosureProposalIsReviewedOnTheTaskAndDecidesOnlyTheVersionShown(accept: Bool) async throws {
        let request = Record(
            id: "close-review", kind: TodayKinds.patchRequest,
            properties: [
                "target": .string("\(TodayKinds.task)/t-keys"), "decision": "proposed",
                "diff": ["properties": ["status": "done"]], "rationale": "The linked review was completed.",
            ], version: 3)
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:40"), performsEffects: false)
        await load(harness, "08:40") { $0.requests.append(request) }
        guard case let .task(page) = await harness.presentation.page(.task("t-keys")) else { return #expect(Bool(false)) }
        let proposal = try #require(page.card.closure)
        #expect(proposal.reason == "The linked review was completed." && proposal.accept.title == "Mark done")
        await harness.send(.decideTaskClosure(task: "t-keys", request: request.id, version: 2, accept: true))
        #expect(writes(harness).flatMap(\.entries).isEmpty)
        let choice = try #require((accept ? proposal.accept : proposal.reject).command)
        await harness.send(choice)
        let entry = try #require(writes(harness).flatMap(\.entries).first)
        #expect(entry.kind == TodayKinds.patchRequest && entry.properties?["decision"]?.text == (accept ? "accepted" : "rejected") && entry.baseVersion == 3)
        var mixed = request
        mixed.properties["diff"] = ["properties": ["status": "done", "name": "Other change"]]
        #expect(Suggestion(mixed)?.closingStatus == nil)
    }

    @Test func aFlagSuggestedOnATaskStartsSelectedInThePlanAndIsTakenOnSave() async throws {
        let request = Record(
            id: "req-keys", kind: TodayKinds.patchRequest,
            properties: [
                "target": .string("\(TodayKinds.task)/t-keys"), "decision": "proposed", "diff": ["properties": ["priority": "high"]],
                "rationale": "The order closes on Friday.",
            ], version: 1)
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:40"), performsEffects: false)
        await load(harness, "08:40") { $0.requests.append(request) }
        guard case let .plan(plan) = await harness.presentation.page(.plan) else { return #expect(Bool(false)) }
        let item = try #require(plan.groups.flatMap { $0.items + $0.more }.first { $0.id == "t-keys" })
        // Above the Save the assistant's option starts selected, with its pill and its reason, and the stripe is hollow.
        #expect(item.flag.stripe == Stripe(.high, suggested: true))
        let high = try #require(item.flag.options.rows.first { $0.id == "high" })
        #expect(high.selected && high.suggested && high.reason == "The order closes on Friday.")
        await harness.send(.planPick("t-keys"))
        #expect(writes(harness).isEmpty, "nothing above the Save takes effect before it")
        await harness.send(.planSave)
        let entries = writes(harness).flatMap(\.entries)
        let decision = try #require(entries.first { $0.kind == TodayKinds.patchRequest })
        #expect(decision.recordID == "req-keys" && decision.properties?["decision"]?.text == "accepted" && decision.baseVersion == 1)
        #expect(decision.properties?["adjustedDiff"]?["properties"]?["prioritySetBy"]?.text == "owner")
        #expect(entries.contains { $0.recordID == "t-keys" && $0.properties?["priority"] == "high" })
        #expect(await !harness.state.requests.contains { $0.id == "req-keys" }, "a request decided here is hidden until it is read again")
    }

    // The wrap is the last line of Today, all day as it was the last row of the day, and no longer drawn in
    // full at the close.
    @Test func theWrapEndsTodayAndSavesWhereEachThingGoes() async throws {
        let pane = pane("22:15")
        #expect(pane.ground == .closing && timeline(pane).last?.id == "row:wrap")
        #expect(timeline(TodayCoreTests.pane("11:30")).last?.id == "row:wrap" && timeline(TodayCoreTests.pane("07:05")).last?.id == "row:wrap")
        #expect(row(TodayCoreTests.pane("11:30"), "wrap")?.line == "What got done, what carries over, and what is first tomorrow")
        // Before the evening it is never the one thing of a clock with nothing else on it; from the evening it is.
        let bare: (inout TodayApp.State) -> Void = { state in
            state.windows.meetings = []
            for (key, record) in state.linked.records where [TodayFixtures.scheduleKind, TodayFixtures.routineKind].contains(record.kind) {
                state.linked.records[key] = nil
            }
        }
        #expect(timeline(TodayCoreTests.pane("11:30", edit: bare)).isEmpty)
        #expect(timeline(TodayCoreTests.pane("18:05", edit: bare)).map(\.id) == ["row:wrap"])
        guard case let .wrap(card) = try #require(row(pane, "wrap")).body else { return #expect(Bool(false)) }
        #expect(card.carry.map(\.id).contains("p-vendor"))
        #expect(card.carry.allSatisfy { $0.options.selected?.id == "tomorrow" && $0.options.selected?.suggested == true })
        #expect(card.save.button?.title == "Save and close the day")
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("22:15"), performsEffects: false)
        await load(harness, "22:15")
        await harness.send(.carry(task: "t-pharmacy", option: "drop"))
        #expect(writes(harness).isEmpty)
        await harness.send(.saveWrap)
        let written = writes(harness).flatMap(\.entries)
        #expect(written.first { $0.recordID == "t-pharmacy" }?.properties == ["status": "abandoned"])
        let vendor = try #require(written.first { $0.recordID == "p-vendor" })
        #expect(vendor.properties?["notBefore"] == .string("2026-11-20T00:00:00Z") && vendor.properties?["deferrals"] == 1)
        #expect(written.last?.properties?["wrapSavedAt"] == .string("2026-11-19T22:15:00Z"))
    }
}

@Suite("Urgent", .timeLimit(.minutes(10)))
struct UrgentTests {
    @Test func somethingUrgentTheAssistantCheckedInterruptsAboveTheDay() throws {
        let pane = pane("11:40")
        #expect(pane.lead == "row:urgent:inc-2" && pane.ground == .urgent)
        let urgent = try #require(row(pane, "urgent:inc-2"))
        guard case let .urgent(card) = urgent.body else { return #expect(Bool(false)) }
        #expect(card.setBy == "An automation marked it urgent at 11:38.")
        #expect(card.voices == [.init(who: "Moss", says: "agrees it cannot wait.")])
        #expect(card.unchecked == nil)
        // It stands above the day and takes nothing's place: Next is under it, as it was.
        #expect(pane.above.first?.id == "row:urgent:inc-2" && pane.next.rows.first?.id == "task:t-vigil")
        // No option is selected in advance, and the owner can only take urgent off.
        #expect(card.options.selected == nil && card.options.rows.map(\.name) == ["Not now", "Not urgent"])
        // No row of updates repeats the thing that leads.
        guard case let .updates(all) = page("11:40", .updates) else { return #expect(Bool(false)) }
        #expect(!all.rows.flatMap(\.items).contains { $0.id.contains("inc-2") } && !all.rows.contains { $0.end == .pill(.urgent) })
    }

    @Test func somethingTheAssistantHoldsBackWaitsInItsProjectsRowOfUpdates() throws {
        let pane = pane("16:35")
        #expect(pane.ground != .urgent)
        // Its project's row stands first in the part, and says so with the one thing its name's line ends with.
        let lantern = try #require(pane.updates?.rows.first)
        #expect(lantern.name == "Lantern" && lantern.end == .pill(.urgent))
        let item = try #require(lantern.items.first)
        #expect(item.pill == .urgent, "first in its project's row, with the urgent pill")
        // The closed row shows the thing the opened row starts with: when it was held back, and its name.
        #expect(lantern.when == "16:23" && item.time == "16:23" && item.text == "Review Wei's refactor, PR 4188.")
        // Under it, the project's new items and nothing else.
        #expect(lantern.items.dropFirst().map(\.time) == ["16:12", "09:10"] && lantern.items.allSatisfy { !$0.read })
        let marked = try #require(item.marked)
        #expect(marked.options.rows.map(\.name) == ["Take it now", "Leave it here", "Not urgent"])
        // A tap takes effect at once: the assistant's option has the pill and nothing is selected.
        #expect(marked.options.selected == nil && marked.options.rows[1].suggested)
        // Why it can wait is said once, on the thing itself, and not again under the option.
        #expect(item.source == "Moss thinks it can wait. It is a task for Friday morning, and Wei is here until Monday.")
        #expect(marked.options.rows[1].reason == nil)
    }

    @Test func anUncheckedMarkWaitsTwoMinutesThenInterruptsAndSaysSo() throws {
        // Set at 16:22 by an automation; nobody has written a check.
        let waiting = pane("16:23", held: false, reachable: false)
        #expect(waiting.ground != .urgent)
        let pane = pane("16:35", held: false, reachable: false)
        #expect(pane.lead == "row:urgent:t-wei" && pane.ground == .urgent)
        guard case let .urgent(card) = try #require(row(pane, "urgent:t-wei")).body else { return #expect(Bool(false)) }
        #expect(card.unchecked == "Moss cannot be reached, so nobody has checked this.")
        let engine = DayEngine(
            TodayPresenter.day(TodayFixtures.state(at: "16:23", held: false), now: TodayFixtures.at("16:23"), calendar: TodayFixtures.calendar))
        #expect(engine.nextChange == TodayFixtures.at("16:24"), "the pane is drawn again when the wait ends")
    }

    @Test func notUrgentPutsBackTheFlagItHadAndTheAppNeverWritesUrgent() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("16:35"), performsEffects: false)
        await load(harness, "16:35")
        await harness.send(.urgent(task: "t-wei", .notUrgent))
        let entry = try #require(writes(harness).flatMap(\.entries).first)
        #expect(
            entry.properties == [
                "priority": "medium", "prioritySetBy": "owner", "priorityReason": .null, "priorityWas": .null, "urgentCheckedAt": .null,
                "urgentHeldAt": .null, "urgentHeldReason": .null,
            ])
        await harness.send(.setFlag(task: "p-vendor", .low))
        for write in writes(harness).flatMap(\.entries) { #expect(write.properties?["priority"] != "urgent") }
        // "Take it now" is the owner's choice, kept on the device: it writes no record.
        let other = ControllerHarness(TodayFixtures.app, environment: environment("16:35"), performsEffects: false)
        await load(other, "16:35")
        await other.send(.urgent(task: "t-wei", .takeNow))
        #expect(writes(other).isEmpty)
        #expect(await other.state.notes?.urgentTaken["t-wei"] == TodayFixtures.at("16:35"))
        #expect(await other.presentation.pane.lead == "row:urgent:t-wei")
    }
}

@Suite("Writes", .timeLimit(.minutes(10)))
struct WriteTests {
    // Nothing folds the rows before a meeting any more: a routine is logged from its own row in Today.
    @Test func aRoutineBeforeAMeetingIsLoggedFromItsOwnRowInToday() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("07:52"), performsEffects: false)
        await load(harness, "07:52", edit: nothingLogged)
        func open() async -> [Row] {
            rows(timeline(await harness.presentation.pane)).filter { if case .routine = $0.body { true } else { false } }
        }
        let before = await open()
        let routine = try #require(before.first)
        #expect(routine.title == "Morning medication")
        await harness.send(.log(row: routine.id, done: true))
        // It is written, and it leaves the clock for what is done.
        #expect(!writes(harness).flatMap(\.entries).isEmpty)
        let after = await open()
        #expect(!after.contains { $0.id == routine.id } && after.count == before.count - 1)
    }

    @Test func aRoutineRowLogsEveryOccurrenceUnderTheOccurrencesOwnID() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("07:05"), performsEffects: false)
        await load(harness, "07:05")
        let pane = await harness.presentation.pane
        // The routine stands in Today's timeline, which it leads on waking.
        let routine = try #require(rows(timeline(pane)).first)
        await harness.send(.log(row: routine.id, done: true))
        let entries = writes(harness).flatMap(\.entries)
        #expect(entries.count == 5 && entries.allSatisfy { $0.method == .put && $0.kind == TodayKinds.log && $0.baseVersion == 0 })
        // The steps of the group sit a minute apart: each is logged at its own slot's id.
        #expect(Set(entries.map(\.recordID)).count == 5)
        let vitd = try #require(entries.first { $0.recordID == "vitd_20261119T073300Z" })
        #expect(
            vitd.properties == [
                "series": "substrate.reamde.dev/health/medicationschedule/vitd", "scheduledAt": "2026-11-19T07:33:00Z", "at": "2026-11-19T07:05:00Z",
            ])
        // The row is done at once, laid over before the server answers.
        #expect(rows(timeline(await harness.presentation.pane)).first?.id != routine.id)
    }

    @Test func aFinishWaitsAndCanBeTakenBackAndIsNeverLost() {
        let start = Date(timeIntervalSince1970: 1_800_000_000)
        func at(_ seconds: TimeInterval) -> Date { start.addingTimeInterval(seconds) }
        var finishing = Finishing()
        // A command that finishes nothing does not wait.
        #expect(!finishing.begin(.reopen("a"), at: start) && finishing.isEmpty && TodayCommand.unlog("x").finishing == nil)
        #expect(finishing.begin(.done("a"), at: start) && finishing.command("task:a") == .done("a"))
        // For three seconds the control counts down, then for two more the thing is drawn finished; nothing is due.
        #expect(finishing.phase("task:a", at: at(0)) == .counting && finishing.left("task:a", at: at(1.5)) == 0.5)
        #expect(finishing.phase("task:a", at: at(2.9)) == .counting && finishing.phase("task:a", at: at(3)) == .settled)
        #expect(finishing.next(after: at(0)) == at(3) && finishing.next(after: at(3)) == at(5))
        #expect(finishing.due(at: at(4.9)).isEmpty && finishing.phase("task:a", at: at(4.9)) == .settled)
        // Then it is sent, once.
        #expect(finishing.due(at: at(5)) == [.done("a")] && finishing.isEmpty && finishing.due(at: at(9)).isEmpty)
        #expect(finishing.next(after: at(5)) == nil && finishing.phase("task:a", at: at(5)) == nil)

        // Taken back while it counts, or while it is drawn finished: nothing is ever sent.
        finishing.begin(.done("b"), at: start)
        finishing.cancel("task:b")
        finishing.begin(.log(row: "r", done: true), at: start)
        #expect(finishing.phase("r", at: at(4)) == .settled)
        finishing.cancel("r")
        #expect(finishing.isEmpty && finishing.due(at: at(60)).isEmpty)

        // One item ticked, then the whole group: both are sent, the item first, and what was begun later waits its own time.
        finishing.begin(.logOccurrence("o1", done: true), at: at(0))
        finishing.begin(.log(row: "r", done: true), at: at(2))
        #expect(finishing.due(at: at(5)) == [.logOccurrence("o1", done: true)] && finishing.command("r") != nil)
        #expect(finishing.due(at: at(7)) == [.log(row: "r", done: true)])
        // A second way of finishing the same thing takes the place of the first.
        finishing.begin(.log(row: "r", done: true), at: at(0))
        finishing.begin(.log(row: "r", done: false), at: at(1))
        #expect(finishing.pending.count == 1 && finishing.command("r") == .log(row: "r", done: false))
        // Leaving the app sends everything that waits, in order, at once.
        finishing.begin(.done("c"), at: at(1.5))
        #expect(finishing.flush() == [.log(row: "r", done: false), .done("c")] && finishing.isEmpty)
    }

    /// A suggestion is a task as it stands, and nothing asks to keep it:
    /// its flag, its project, a step of its own and "Today" make it the
    /// owner's, each in the one write that says the change.
    @Test func whatTheOwnerChangesOnASuggestionMakesItTheirTask() async throws {
        let changes: [(TodayCommand, JSONObject)] = [
            (.setFlag(task: "t-stefan", .medium), ["priority": "medium", "prioritySetBy": "owner"]),
            (.setProject(task: "t-stefan", project: "lantern"), ["list": .string("\(TodayKinds.list)/lantern")]),
            (.setWhen(task: "t-stefan", option: "today"), ["notBefore": "2026-11-19T00:00:00Z"]),
            (.addStep(task: "t-stefan", name: "Ask for the list"), [:]),
        ]
        for (command, change) in changes {
            let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:20"), performsEffects: false)
            await load(harness, "08:20")
            let before = await harness.presentation
            #expect(before.island.proposedTaskIDs.contains("t-stefan") && before.island.openTaskIDs.contains("t-stefan"))
            // An answer chosen for it and not saved yet is forgotten: it is no suggestion any more.
            await harness.send(.suggest("t-stefan", .dismiss))
            await harness.send(command)
            let written = writes(harness)
            #expect(written.count == 1, "\(command) is one write")
            let entry = try #require(written.first?.entries.first { $0.recordID == "t-stefan" }, "\(command)")
            #expect(entry.properties?["status"] == "open", "\(command) opens it")
            for (key, value) in change { #expect(entry.properties?[key] == value, "\(command) writes \(key)") }
            // Nobody else set its flag, so there is none to take over.
            #expect(entry.properties?["prioritySetBy"] == change["prioritySetBy"], "\(command)")
            #expect(await harness.state.drafts.suggested["t-stefan"] == nil, "\(command)")
            // It is an open task now: on the page of every open task as one, with a task's own menu, and no longer
            // among what waits for an answer.
            let now = await harness.presentation
            #expect(!now.island.proposedTaskIDs.contains("t-stefan") && now.island.openTaskIDs.contains("t-stefan"), "\(command)")
            #expect(!now.pane.next.rows.contains { $0.id == "heard:t-stefan" }, "\(command)")
            guard case let .openTasks(open) = now.page(.openTasks) else { return #expect(Bool(false)) }
            let taken = try #require(open.groups.flatMap(\.rows).first { $0.id == "t-stefan" }, "\(command)")
            #expect(!taken.suggested && taken.tick.title == "Done" && taken.menu.map { $0.title } == ["Done", "Won't do"], "\(command)")
        }
        // The step is written with it, under it.
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:20"), performsEffects: false)
        await load(harness, "08:20")
        await harness.send(.addStep(task: "t-stefan", name: "Ask for the list"))
        let step = try #require(writes(harness).first?.entries.first { $0.recordID != "t-stefan" })
        #expect(step.properties?["name"] == "Ask for the list" && step.properties?["parent"] == .string("\(TodayKinds.task)/t-stefan"))
    }

    /// A flag somebody else gave a suggestion is the owner's once they take
    /// the task, whatever they change on it, and also when they keep it.
    @Test(arguments: ["assistant", "automation"])
    func aSuggestionsFlagIsTheOwnersOnceTheyTakeTheTask(setBy: String) async throws {
        func written(_ commands: [TodayCommand]) async throws -> JSONObject {
            let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:20"), performsEffects: false)
            await load(harness, "08:20") { state in
                state.linked.records[RecordFold.key(TodayKinds.task, "t-stefan")]?.properties["prioritySetBy"] = .string(setBy)
            }
            for command in commands { await harness.send(command) }
            if writes(harness).isEmpty, case let .suggested(page) = await harness.presentation.page(.suggested) {
                await harness.send(try #require(page.save.save.command))
            }
            return try #require(writes(harness).first?.entries.first { $0.recordID == "t-stefan" }?.properties)
        }
        for command: TodayCommand in [
            .setProject(task: "t-stefan", project: "lantern"), .setWhen(task: "t-stefan", option: "today"),
            .addStep(task: "t-stefan", name: "Ask for the list"), .suggest("t-stefan", .task),
        ] {
            let properties = try await written([command])
            #expect(properties["status"] == "open" && properties["prioritySetBy"] == "owner", "\(command)")
        }
        // Putting it off takes nothing: it is still Moss's suggestion.
        let later = try await written([.setWhen(task: "t-stefan", option: "tomorrow")])
        #expect(later["status"] == nil && later["prioritySetBy"] == nil)
    }

    /// Its own page has the lines every task has: its flag, its project and
    /// when it is for, and says of "When" what putting off a suggestion does.
    @Test func aSuggestedTasksPageHasTheLinesOfEveryTask() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:20"), performsEffects: false)
        await load(harness, "08:20")
        guard case let .task(page) = await harness.presentation.page(.task("t-stefan")) else { return #expect(Bool(false)) }
        #expect(page.suggestion != nil && page.card.doors.map(\.id) == ["flag", "project", "when"] && page.card.addStep != nil)
        // What it was suggested with is marked so and is not chosen: the flag is the owner's once they choose one.
        let flag = try #require(page.card.doors.first { $0.id == "flag" })
        #expect(flag.options.selected == nil && flag.options.rows.first { $0.suggested }?.id == "high")
        let when = try #require(page.card.doors.first { $0.id == "when" })
        #expect(when.options.rows.first?.id == "today" && when.options.rows.first?.line == "It becomes a task for today.")
        #expect(when.options.rows.dropFirst().allSatisfy { $0.line == "It is suggested again then." })
        // An open task's says what it always said.
        guard case let .task(open) = await harness.presentation.page(.task("p-vendor")) else { return #expect(Bool(false)) }
        #expect(open.card.doors.first { $0.id == "when" }?.options.rows.first?.line == "It is in today's order.")
    }

    /// Putting a suggestion off answers nothing: it is out of sight until
    /// its day, and is suggested again then. The page of every open task
    /// lists it meanwhile, as it lists an open task that was put off.
    @Test func aSuggestionThatIsPutOffIsStillOneAndIsAskedAboutWhenItIsBack() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:20"), performsEffects: false)
        await load(harness, "08:20")
        func counted() async -> String? { suggestedLine(await harness.presentation.page(.openTasks))?.title }
        #expect(await counted() == "Suggested tasks, 10")
        #expect(await harness.presentation.pane.next.rows.contains { $0.id == "heard:t-stefan" })
        await harness.send(.setWhen(task: "t-stefan", option: "tomorrow"))
        let entries = writes(harness).flatMap(\.entries)
        #expect(entries.map(\.recordID) == ["t-stefan"] && entries.first?.properties == ["notBefore": "2026-11-20T00:00:00Z", "deferrals": 1])
        let now = await harness.presentation
        #expect(!now.pane.next.rows.contains { $0.id == "heard:t-stefan" } && !(now.pane.next.more?.rows ?? []).contains { $0.id == "heard:t-stefan" })
        #expect(!now.island.now.needsYou.contains { $0.id == "suggested:t-stefan" || $0.nestedItems.contains { $0.id == "suggested:t-stefan" } })
        guard case let .suggested(page) = now.page(.suggested), case let .openTasks(open) = now.page(.openTasks) else { return #expect(Bool(false)) }
        #expect(!page.items.contains { $0.id == "t-stefan" })
        #expect(await counted() == "Suggested tasks, 9")
        let listed = try #require(open.groups.flatMap(\.rows).first { $0.id == "t-stefan" })
        #expect(listed.suggested && listed.line == "Comes back Fri 20 Nov")
        // Its day has come: it is asked about again, and is still a suggestion.
        let back = engine("08:20") { state in
            state.linked.records[RecordFold.key(TodayKinds.task, "t-stefan")]?.properties["notBefore"] = .string(TodayFixtures.stamp(TodayFixtures.at("00:00")))
        }
        #expect(back.toAnswer.contains { $0.id == "t-stefan" } && back.asked.count == back.proposed.count)
    }

    /// While it is put off nothing asks about a suggestion: not its
    /// project, not the person it is with, not the updates, and no list,
    /// filter or count of what is suggested. It is listed once, on the page
    /// of every open task, also where the assistant would drop it, and a
    /// line that names it says when it comes back.
    @Test(arguments: [
        (id: "t-stefan", project: "northfield", who: "stefan", door: "1 suggested, Stefan is waiting", kept: true),
        (id: "o-maya", project: "hiring", who: "maya", door: "1 suggested, Moss would drop it", kept: false),
    ])
    func nothingAsksAboutASuggestionWhileItIsPutOff(id: String, project: String, who: String, door: String, kept: Bool) throws {
        for putOff in [false, true] {
            let day = engine("08:20") { state in
                guard putOff else { return }
                state.linked.records[RecordFold.key(TodayKinds.task, id)]?.properties["notBefore"] = .string(
                    TodayFixtures.stamp(TodayFixtures.at("00:00", day: 1)))
            }
            let task = try #require(day.day.task(id))
            guard case let .project(own) = day.page(.project(project)), case let .person(person) = day.page(.person(TodayFixtures.person(who))),
                case let .suggested(suggested) = day.page(.suggested)
            else { return #expect(Bool(false)) }
            #expect(own.suggested?.title == (putOff ? nil : door))
            #expect(person.suggested.contains { $0.id == id } != putOff && suggested.items.contains { $0.id == id } != putOff)
            let open = day.openTasksPage
            let proposals = day.updatesPage(tasks: open).projectStatuses.first { $0.id == project }?.proposals ?? []
            #expect(proposals.contains { $0.id == "suggested:" + id } == (kept && !putOff))
            // The filter lists and counts what waits for an answer, which is what every other count says.
            #expect(open.filter.options.rows.first { $0.id == "suggested" }?.count == String(day.toAnswer.count))
            let rows = open.everything.flatMap(\.rows).filter { $0.id == id }
            #expect(rows.count == (kept || putOff ? 1 : 0) && rows.allSatisfy { $0.suggested && $0.putOff == putOff && $0.asked != putOff })
            let said = putOff ? "Comes back Fri 20 Nov" : "A suggestion, not answered yet"
            #expect(day.taskLine(task).line == said && day.pageLine(task) == said)
            if putOff { #expect(rows.first?.line == said) }
        }
    }

    /// Drawn alone a suggestion has no "Keep as a task" to say the
    /// assistant's reason under, so the reason is said by itself. In the
    /// list its answer says it. What the assistant would drop, and what it
    /// is not sure about, is given no reason to keep it.
    @Test func whyASuggestionWouldBeKeptIsSaidWhereNoAnswerSaysIt() throws {
        let day = engine("08:20")
        let why = "Halden and Brightwell is Friday at 20:00."
        guard case let .task(page) = day.page(.task("t-stefan")), case let .person(stefan) = day.page(.person(TodayFixtures.person("stefan")))
        else { return #expect(Bool(false)) }
        for item in [page.suggestion, stefan.suggested.first { $0.id == "t-stefan" }] {
            #expect(item?.reason == why && item?.options.rows.contains { $0.suggested || $0.reason != nil } == false)
        }
        let listed = day.suggestedItem(try #require(day.day.task("t-stefan")), own: false)
        #expect(listed.reason == nil && listed.options.rows.first { $0.id == "task" }?.reason == why)
        for (id, marked) in [("o-maya", "dismiss"), ("p-origin", nil)] {
            let item = day.suggestedItem(try #require(day.day.task(id)), own: true)
            #expect(item.reason == nil && item.options.rows.first { $0.suggested }?.id == marked, "\(id)")
        }
    }

    /// The steps of a task move to a project with it. The owner chose the
    /// project of the task, not of each step: one that is only suggested
    /// stays so.
    @Test func aSuggestedStepThatMovesWithItsTaskStaysSuggested() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:20"), performsEffects: false)
        await load(harness, "08:20") { state in
            state.linked.records[RecordFold.key(TodayKinds.task, "s-room")] = Record(
                id: "s-room", kind: TodayKinds.task,
                properties: ["name": "Book a room", "status": "proposed", "parent": .string("\(TodayKinds.task)/t-stefan")], version: 1)
        }
        await harness.send(.setProject(task: "t-stefan", project: "lantern"))
        let entries = try #require(writes(harness).first?.entries)
        #expect(entries.map(\.recordID) == ["s-room", "t-stefan"])
        #expect(entries.first?.properties == ["list": .string("\(TodayKinds.list)/lantern")])
        #expect(entries.last?.properties?["status"] == "open")
    }

    @Test func whatIsFinishedStaysInTheDayAsARowThatTakesItBack() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("07:05"), performsEffects: false)
        await load(harness, "07:05")
        let routine = try #require(rows(timeline(await harness.presentation.pane)).first)
        let task = try #require(rows(await harness.presentation.pane).first { $0.id.hasPrefix("task:") })
        func earlier() async -> EarlierPresentation? {
            for item in await harness.presentation.pane.items { if case let .earlier(earlier) = item { return earlier } }
            return nil
        }
        #expect(await earlier()?.rows.contains { $0.id == routine.id || $0.id == task.id } != true)
        await harness.send(.log(row: routine.id, done: true))
        await harness.send(.done(String(task.id.dropFirst("task:".count))))
        let done = try #require(await earlier())
        // Each is a closed row of what is done, with when, and a filled tick that takes it back.
        let taken = try #require(done.rows.first { $0.id == routine.id })
        #expect(taken.state == .done && taken.title == routine.title && taken.line == "Taken at 07:05")
        guard case let .tick(back) = taken.trailing, case .routine = taken.body else { return #expect(Bool(false)) }
        #expect(back.role == .primary && back.command == .unlogRow(routine.id) && back.command?.finishing == nil)
        let finished = try #require(done.rows.first { $0.id == task.id })
        #expect(
            finished.state == .done && finished.line == "Done at 07:05"
                && finished.trailing
                    == .tick(
                        ButtonPresentation(
                            "Open again", glyph: .done, iconOnly: true, role: .primary, command: .reopen(String(task.id.dropFirst("task:".count)))))
        )
        // It says what was finished, named and counted: a task and a routine.
        #expect(done.count == "1 task and 1 routine done" && done.entries.count == 2)
        // Taking the routine back removes every log it has, and it is a row of the day again.
        let before = writes(harness).flatMap(\.entries).count
        await harness.send(.unlogRow(routine.id))
        let removed = writes(harness).flatMap(\.entries).dropFirst(before)
        #expect(removed.count == 5 && removed.allSatisfy { $0.method == .purge && $0.kind == TodayKinds.log })
        #expect(rows(timeline(await harness.presentation.pane)).first?.id == routine.id)
        #expect(await earlier()?.rows.contains { $0.id == routine.id } != true)
        // A row skipped says so.
        await harness.send(.log(row: routine.id, done: false))
        #expect(await earlier()?.rows.first { $0.id == routine.id }?.line == "Skipped at 07:05")
    }

    @Test func oneItemOfAGroupIsTickedByItselfAndTheGroupsButtonLogsTheRest() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("07:05"), performsEffects: false)
        await load(harness, "07:05")
        let routine = try #require(rows(timeline(await harness.presentation.pane)).first)
        func card() async throws -> RoutineCard {
            let row = try #require(rows(await harness.presentation.pane).first { $0.id == routine.id })
            guard case let .routine(card) = row.body else { throw CancellationError() }
            return card
        }
        let item = try #require(try await card().items.first { $0.name == "Vitamin D" })
        await harness.send(try #require(item.tick?.command))
        let first = writes(harness).flatMap(\.entries)
        #expect(first.count == 1 && first[0].recordID == item.id && first[0].method == .put && first[0].kind == TodayKinds.log)
        // Its line shows as taken with a filled tick that takes the log back; the row counts it and stays open.
        #expect(rows(await harness.presentation.pane).first { $0.id == routine.id }?.line == "1 of 5 logged")
        // The row's own tick says how much of it is logged, and is not a finished one.
        func part() async -> ButtonPresentation? {
            guard case let .tick(tick) = rows(await harness.presentation.pane).first(where: { $0.id == routine.id })?.trailing else { return nil }
            return tick
        }
        let some = await part()
        #expect(some?.part == 0.2 && some?.role == .secondary)
        let ticked = try #require(try await card().items.first { $0.id == item.id })
        #expect(ticked.logged == "Taken at 07:05" && ticked.tick?.role == .primary && ticked.tick?.command == .unlog(item.id))
        #expect(try await card().done?.title == "All taken")
        await harness.send(.unlog(item.id))
        // Taken back, the log is purged: kept as deleted, the server would refuse the next tick's create.
        #expect(writes(harness).flatMap(\.entries).last?.method == .purge)
        #expect(rows(await harness.presentation.pane).first { $0.id == routine.id }?.line == "5 items")
        // With nothing logged its tick shows no part: an empty ring.
        let none = await part()
        #expect(none != nil && none?.part == nil)
        // Ticked again, it is a create like the first, and the group's button logs what is not ticked yet: the row is done.
        await harness.send(.logOccurrence(item.id, done: true))
        let again = try #require(writes(harness).flatMap(\.entries).last)
        #expect(again.method == .put)
        #expect(again.baseVersion == 0 && again.recordID == item.id)
        let before = writes(harness).flatMap(\.entries).count
        await harness.send(.log(row: routine.id, done: true))
        let rest = writes(harness).flatMap(\.entries).dropFirst(before)
        #expect(rest.count == 4 && !rest.contains { $0.recordID == item.id })
        #expect(rows(await harness.presentation.pane).first?.id != routine.id)
    }

    @Test func anAnswerToWhatYesterdayLeftStaysWithItsChoiceAndTheChoiceMoves() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("07:05"), performsEffects: false)
        await load(harness, "07:05")
        func card() async -> YesterdayCard? {
            for row in rows(await harness.presentation.pane) { if case let .yesterday(card) = row.body { return card } }
            return nil
        }
        let before = try #require(await card())
        let dose = try #require(before.items.first { $0.title == "Weekly medication" })
        #expect(dose.options.rows.allSatisfy { !$0.selected } && dose.chosen == nil && dose.text == "It was due yesterday at 07:30. Not logged.")
        await harness.send(.answerYesterday(item: dose.id, option: "took"))
        let first = writes(harness).flatMap(\.entries)
        #expect(first.map(\.method) == [.put] && first[0].recordID == "b12_20261118T073000Z")
        // Choosing hides nothing: while another thing waits, the answered one stays in the card with its choice filled.
        if let after = await card() {
            let answered = try #require(after.items.first { $0.id == dose.id })
            #expect(answered.options.rows.first { $0.id == "took" }?.selected == true && answered.chosen == "Chosen at 07:05.")
            #expect(answered.text == "It was due yesterday at 07:30.")
        }
        // What is done holds it as a row, by name and with its answer, and the row opens to the same options: an
        // answer given by mistake is changed there once nothing else is asked after.
        func done() async -> [String] {
            for item in await harness.presentation.pane.items {
                if case let .earlier(earlier) = item { return earlier.rows.filter { $0.id == dose.id }.compactMap(\.line) }
            }
            return []
        }
        #expect(await done() == ["From yesterday: taken"])
        for item in await harness.presentation.pane.items {
            guard case let .earlier(earlier) = item, let row = earlier.rows.first(where: { $0.id == dose.id }) else { continue }
            guard case let .yesterday(kept) = row.body else { throw CancellationError() }
            #expect(row.title == "Weekly medication" && row.state == .done && kept.items.map(\.id) == [dose.id])
            #expect(kept.items[0].options.rows.first { $0.id == "skipped" }?.command == .answerYesterday(item: dose.id, option: "skipped"))
        }
        // Another tap moves the choice: the log that answer made is changed, not made again.
        harness.clearTrace()
        await harness.deliver(.records(.enqueued(Set(first.map(\.id)), queue: first, landed: [])))
        await harness.send(.answerYesterday(item: dose.id, option: "skipped"))
        let second = writes(harness).flatMap(\.entries)
        #expect(second.map(\.method) == [.patch] && second[0].recordID == "b12_20261118T073000Z" && second[0].properties == ["status": "skipped"])
        #expect(await harness.state.notes?.yesterday[dose.id] == "skipped")
        #expect(await done() == ["From yesterday: skipped"])
    }

    /// The owner's case: one or two things of a routine were not logged yesterday. The card says which, each is
    /// ticked by itself, and an option then answers only what is still open.
    @Test func whatARoutineLeftYesterdayIsListedAndEachLineIsAnsweredByItself() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("07:05"), performsEffects: false)
        // Two of yesterday's five morning doses were never logged.
        let missed = TodayFixtures.morningSlots.prefix(2).map { "\($0.key)_\(Occurrence.stamp(TodayFixtures.at($0.slot, day: -1)))" }
        await load(harness, "07:05") { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.log && missed.contains(record.id) {
                state.linked.records[key] = nil
            }
        }
        func item() async -> YesterdayCard.Item? {
            guard case let .yesterday(card)? = row(await harness.presentation.pane, "yesterday")?.body else { return nil }
            return card.items.first { $0.title == "Morning medication" }
        }
        // The row names both routines, and the card names the two doses: the three logged yesterday are not asked after.
        #expect(row(await harness.presentation.pane, "yesterday")?.line == "Morning medication and Weekly medication")
        let before = try #require(await item())
        #expect(before.text == "Two were due yesterday at 07:30. Not logged.")
        #expect(before.lines.map(\.id) == missed && before.lines.map(\.name) == ["Magnesium", "Omega-3"])
        #expect(before.lines.allSatisfy { $0.logged == nil && $0.tick?.role == .secondary })
        #expect(before.options.rows.map(\.name) == ["Took them all yesterday", "Skipped them all"])
        // One is ticked: it is logged alone, and stays in the card as taken, with a tick that takes it back.
        await harness.send(try #require(before.lines[0].tick?.command))
        let first = writes(harness).flatMap(\.entries)
        #expect(first.map(\.recordID) == [missed[0]] && first[0].method == .put)
        let one = try #require(await item())
        #expect(one.text == "Two were due yesterday at 07:30. One is not logged.")
        #expect(one.lines.map(\.logged) == ["Taken", nil] && one.lines[0].tick?.command == .unlog(missed[0]))
        #expect(one.options.rows.map(\.name) == ["Took the rest yesterday", "Skipped the rest"] && one.options.rows.allSatisfy { !$0.selected })
        // "Skipped the rest" logs only the one still open: the ticked one stays taken.
        harness.clearTrace()
        await harness.send(.answerYesterday(item: one.id, option: "skipped"))
        #expect(Set(writes(harness).flatMap(\.entries).map(\.recordID)) == [missed[1]])
        let both = try #require(await item())
        #expect(both.lines.map(\.logged) == ["Taken", "Skipped"] && both.text == "Two were due yesterday at 07:30.")
        // The two lines differ, so neither option is the answer of all of it, and what is done says how many of each.
        #expect(both.options.rows.allSatisfy { !$0.selected } && both.chosen == "Chosen at 07:05.")
        #expect(row(await harness.presentation.pane, "yesterday")?.line == "Weekly medication")
        for entry in await harness.presentation.pane.items {
            guard case let .earlier(earlier) = entry else { continue }
            #expect(earlier.rows.first { $0.id == one.id }?.line == "From yesterday: one taken and one skipped")
        }
        // A tick taken back opens its line again, and the routine is asked after again.
        await harness.send(.unlog(missed[0]))
        #expect(row(await harness.presentation.pane, "yesterday")?.line == "Morning medication and Weekly medication")
        #expect(try #require(await item()).lines.map(\.logged) == [nil, "Skipped"])
    }

    /// The owner's question: with some of a routine ticked, Skip skips the others alone, and what was skipped is
    /// not asked after the next day.
    @Test func skipLeavesWhatIsTickedAndWhatWasSkippedIsNotAskedAfter() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("07:05"), performsEffects: false)
        await load(harness, "07:05")
        let routine = try #require(rows(await harness.presentation.pane).first { $0.title == "Morning medication" })
        guard case let .routine(card) = routine.body else { throw CancellationError() }
        let ticked = Array(card.items.prefix(2))
        for item in ticked { await harness.send(try #require(item.tick?.command)) }
        harness.clearTrace()
        await harness.send(try #require(card.skip?.command))
        // A skip is a create and then a patch of its state, for each of the three not ticked, and for none of the two that were.
        let skipped = writes(harness).flatMap(\.entries)
        #expect(Set(skipped.map(\.recordID)) == Set(card.items.dropFirst(2).map(\.id)) && skipped.count == 6)
        #expect(skipped.filter { $0.method == .patch }.allSatisfy { $0.properties == ["status": "skipped"] })
        // The row is finished, and says how: it is not said to be taken.
        for entry in await harness.presentation.pane.items {
            guard case let .earlier(earlier) = entry, let done = earlier.rows.first(where: { $0.id == routine.id }) else { continue }
            #expect(done.line == "2 of 5 taken, 3 skipped, at 07:05")
            guard case let .routine(kept) = done.body else { throw CancellationError() }
            #expect(kept.said == "2 of 5 taken, 3 skipped, at 07:05." && kept.done == nil && kept.skip == nil)
            #expect(kept.items.map(\.logged) == ["Taken at 07:05", "Taken at 07:05", "Skipped", "Skipped", "Skipped"])
        }
        // The next day: yesterday's doses that were skipped have their answer, and only the weekly dose is asked after.
        let next = pane("07:05") { state in
            for dose in TodayFixtures.morningSlots.dropFirst(2) {
                let log = TodayFixtures.log(
                    TodayFixtures.scheduleKind, dose.key, slot: TodayFixtures.at(dose.slot, day: -1), at: TodayFixtures.at("07:40", day: -1), done: false)
                state.linked.records["\(log.kind)/\(log.id)"] = log
            }
        }
        let asked = try #require(row(next, "yesterday"))
        #expect(asked.line == "Weekly medication")
        guard case let .yesterday(left) = asked.body else { throw CancellationError() }
        #expect(left.items.map(\.title) == ["Weekly medication"])
    }

    @Test func aSkipIsACreateThenAPatchOfItsState() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("07:38"), performsEffects: false)
        await load(harness, "07:38")
        await harness.send(.logOccurrence("skin_20261119T073500Z", done: false))
        let entries = writes(harness).flatMap(\.entries)
        #expect(entries.map(\.method) == [.put, .patch])
        #expect(entries[1].properties == ["status": "skipped"])
    }

    @Test func aFlagWriteIsTheOwnersAndClearsWhatUrgentLeft() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        await harness.send(.setFlag(task: "t-lin", .high))
        let entry = try #require(writes(harness).flatMap(\.entries).first)
        #expect(entry.method == .patch && entry.guarded && entry.properties?["priority"] == "high" && entry.properties?["prioritySetBy"] == "owner")
        #expect(entry.properties?["urgentHeldAt"] == .null)
        // The order holds until the list is closed.
        #expect(await harness.state.drafts.held["t-lin"] == .medium)
        await harness.send(.settleFlags)
        #expect(await harness.state.drafts.held.isEmpty)
    }

    @Test func whenWritesNotBeforeAndCountsADeferral() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        guard case let .task(task) = await harness.presentation.page(.task("p-vendor")) else { return #expect(Bool(false)) }
        let when = try #require(task.card.doors.first { $0.id == "when" })
        // Every day after today is said with its date: never "Tomorrow" or "Next week" alone.
        #expect(
            when.options.rows.map(\.name) == [
                "Today", "The 16:30 gap", "The 18:15 gap", "The 20:30 gap", "Tonight, after 21:30", "Tomorrow, Fri 20 Nov", "Mon 23 Nov",
            ])
        #expect(when.value == "Today")
        await harness.send(.setWhen(task: "p-vendor", option: "tomorrow"))
        let entry = try #require(writes(harness).flatMap(\.entries).first)
        #expect(entry.properties == ["notBefore": "2026-11-20T00:00:00Z", "deferrals": 1])
        // From the third time, the row says how many times.
        guard case let .task(passport) = await harness.presentation.page(.task("t-passport")) else { return #expect(Bool(false)) }
        #expect(passport.card.deferred == "Put off three times.")
    }

    @Test func choosingTheSuggestedFlagAcceptsTheRequestAndAnotherRejectsIt() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
        await load(harness, "08:30")
        // Moss suggests Low for GitHub orgs, and adding Security hardening as High: said on the priorities' page,
        // on the project's own entry and on one it would add, and by the assistant's mark on the line of the list
        // of projects that opens that page.
        guard case let .priorities(page) = await harness.presentation.page(.priorities) else { return #expect(Bool(false)) }
        let orgs = try #require(page.entries.first { $0.id == "ghorgs" })
        #expect(orgs.flag.open && orgs.flag.options.rows.first { $0.suggested }?.id == Flag.low.rawValue)
        let add = try #require(page.suggested.first { $0.id == "security" })
        #expect(add.flag.stripe == Stripe(.high, suggested: true) && add.tile.suggested && add.opens == .project("security"))
        guard case let .projects(projects) = await harness.presentation.page(.projects) else { return #expect(Bool(false)) }
        #expect(projects.priorities?.glyph == .moss && projects.priorities?.opens == .page(.priorities))
        await harness.send(.setPriority(project: "ghorgs", .low))
        await harness.send(.setPriority(project: "security", .medium))
        let entries = writes(harness).flatMap(\.entries)
        let decisions = entries.filter { $0.kind == TodayKinds.patchRequest }
        #expect(decisions.map(\.recordID) == ["req-ghorgs", "req-security"])
        #expect(decisions.map { $0.properties?["decision"]?.text } == ["accepted", "rejected"])
        #expect(decisions.allSatisfy { $0.baseVersion == 1 }, "a decision carries the version the owner saw")
        #expect(entries.filter { $0.kind == TodayKinds.list }.map { $0.properties?["priority"]?.text } == ["low", "medium"])
        #expect(await harness.state.requests.isEmpty)
    }

    @Test func gotItWritesTheReviewMarkAndTheNightIsReadInThePreference() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        await harness.send(.gotIt(project: nil))
        let marks = writes(harness).flatMap(\.entries).filter { $0.kind == TodayKinds.reviewmark }
        #expect(Set(marks.map(\.recordID)) == ["lantern", "security", "hiring"])
        #expect(marks.first { $0.recordID == "lantern" }?.properties == ["through": "2026-11-19T11:30:00Z"])
        let night = ControllerHarness(TodayFixtures.app, environment: environment("08:20"), performsEffects: false)
        await load(night, "08:20")
        await night.send(.readNight)
        #expect(writes(night).flatMap(\.entries).last?.properties == ["nightReadAt": "2026-11-19T08:20:00Z"])
    }

    @Test func gotItOnARowMarksItsProjectAloneAndAllReadWritesBoth() async throws {
        // "Got it" on a row of updates: that project's review mark, and nothing else.
        let row = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(row, "11:30")
        let lantern = try #require(await row.presentation.pane.updates?.rows.first { $0.id == "lantern" })
        await row.send(try #require(lantern.gotIt?.command))
        let one = writes(row).flatMap(\.entries)
        #expect(one.map(\.kind) == [TodayKinds.reviewmark] && one.first?.recordID == "lantern")
        // The row leaves the day, and the door counts what is left.
        let after = await row.presentation.pane.updates
        #expect(after?.rows.map(\.id) == ["security", "hiring"] && after?.door.title == "All updates, 3")
        // On waking the two projects that may be the owner's stand first, and say so. One's reason is one of
        // its own items, which is not its newest: its options stand under that item, with no question said.
        let waking = TodayCoreTests.pane("07:05").updates?.rows ?? []
        #expect(waking.prefix(2).map(\.id) == ["northfield", "security"] && waking.prefix(2).allSatisfy { $0.end == .pill(Pill(.caution, "Yours?")) })
        let northfield = try #require(waking.first)
        #expect(
            northfield.items.map(\.text) == ["Stefan gave the go-ahead on one node.", "Northfield asked for a list of nodes to be drained for a cable swap."])
        #expect(northfield.decision?.under == northfield.items[1].id && northfield.decision?.question == nil)
        #expect(northfield.decision?.options.rows.first?.line == "A task on Northfield bring-up: \(northfield.items[1].text)")
        // The other's is a sentence of its own, about all that came in on it: it stands after the row's items.
        let security = try #require(waking.dropFirst().first?.decision)
        #expect(security.question == "Nobody has these in the sources checked. Are they yours?" && security.under == nil)
        // "Got it, all read": the night is read, as its own command writes it, and every project that holds
        // something new is marked, as its own "Got it" marks it. One command, on one button.
        let all = ControllerHarness(TodayFixtures.app, environment: environment("08:20"), performsEffects: false)
        await load(all, "08:20")
        guard case let .updates(page) = await all.presentation.page(.updates) else { return #expect(Bool(false)) }
        #expect(page.gotIt?.command == .readUpdates && page.read == nil)
        await all.send(.readUpdates)
        let both = writes(all).flatMap(\.entries)
        #expect(both.first { $0.kind == TodayKinds.preference }?.properties == ["nightReadAt": "2026-11-19T08:20:00Z"])
        let marked = both.filter { $0.kind == TodayKinds.reviewmark }
        #expect(Set(marked.map(\.recordID)) == ["extapi", "euai", "lantern", "security", "hiring", "northfield", TodayKinds.unfiled])
        #expect(marked.first { $0.recordID == "northfield" }?.properties?["through"] == "2026-11-19T08:20:00Z")
        // Nothing is new after it: the part is its head alone, and the page says when it was read.
        let read = await all.presentation
        #expect(read.pane.updates?.rows.isEmpty == true && read.pane.updates?.door.title == "All updates")
        guard case let .updates(done) = read.page(.updates) else { return #expect(Bool(false)) }
        #expect(done.gotIt == nil && done.read == "Read at 08:20." && done.rows.allSatisfy { $0.read && $0.gotIt == nil })
    }

    @Test func whatIsTypedGoesToTheAssistantAndIsKeptAsATaskWhereItCannotBeSent() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        // A task's name is sent as it was typed, lines and all, and nothing is written here.
        await harness.send(.addOrAsk(" send Callum the snapshot restore numbers\nand the runbook "))
        guard case let .ask(told, words, _, _, _)? = harness.effects.last(where: { if case .ask = $0 { true } else { false } }) else {
            return #expect(Bool(false))
        }
        #expect(told.subject == .day && words == "send Callum the snapshot restore numbers\nand the runbook" && writes(harness).isEmpty)
        #expect(await harness.presentation.pane.answer?.heading == "You said to Moss")
        #expect(await harness.presentation.pane.answer?.keep == nil, "nothing is kept while the assistant has the words")
        // Where the assistant could not take them, they are kept as a task the owner asks for.
        await harness.deliver(.answer(told.id, .failed("Moss could not be reached. This iPhone is offline.")))
        let failed = try #require(await harness.presentation.pane.answer)
        #expect(failed.state == .failed && failed.keep?.title == "Add as a task" && failed.keep?.command == .addUnanswered(told.id))
        await harness.send(.addUnanswered(told.id))
        let entry = try #require(writes(harness).flatMap(\.entries).first)
        #expect(
            entry.kind == TodayKinds.task && entry.method == .put
                && entry.properties == ["name": "Send Callum the snapshot restore numbers and the runbook"])
        // It is an open task, with when it was typed as its line on the page of them. Next is full of what is due
        // and waited on at 11:30, so no row of the day is its own and the day scrolls to none: the card over the
        // field says it was added.
        let pane = await harness.presentation.pane
        guard case let .openTasks(open) = await harness.presentation.page(.openTasks) else { return #expect(Bool(false)) }
        let added = try #require(open.groups.flatMap(\.rows).first { $0.id == entry.recordID })
        #expect(added.stripe == .none && added.line == "You added it today")
        #expect(pane.next.rows.count == 7 && row(pane, "task:" + entry.recordID) == nil && pane.composer.added == nil)
        #expect(pane.answer?.state == .done && pane.answer?.text == "Added as a task. Moss did not see it." && pane.answer?.keep == nil)
        await harness.send(.addUnanswered(told.id))
        #expect(writes(harness).flatMap(\.entries).count == 1, "an exchange is kept once")

        await harness.send(.addOrAsk("What can I drop this afternoon?"))
        guard case let .ask(exchange, message, context, _, _)? = harness.effects.last(where: { if case .ask = $0 { true } else { false } }) else {
            return #expect(Bool(false))
        }
        #expect(exchange.subject == .day && message == "What can I drop this afternoon?" && context.isEmpty)
        #expect(await harness.presentation.pane.answer?.state == .waiting)
        // What it says before a step of work is a paragraph of its own.
        await harness.deliver(.answer(exchange.id, .step))
        await harness.deliver(.answer(exchange.id, .delta("Reading the afternoon.")))
        await harness.deliver(.answer(exchange.id, .step))
        await harness.deliver(.answer(exchange.id, .step))
        await harness.deliver(.answer(exchange.id, .delta("Callum is at the standup too.")))
        await harness.deliver(.answer(exchange.id, .done(nil)))
        let answer = try #require(await harness.presentation.pane.answer)
        #expect(answer.text == "Reading the afternoon.\n\nCallum is at the standup too." && answer.state == .done && answer.keep == nil)
    }

    @Test func aQuestionAboutATaskCarriesItsRecordAndAFailureIsSaidInPlace() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        await harness.send(.ask(.task("p-vendor"), "Break it into steps"))
        guard case let .ask(exchange, _, context, _, _)? = harness.effects.last(where: { if case .ask = $0 { true } else { false } }) else {
            return #expect(Bool(false))
        }
        #expect(context == ["\(TodayKinds.task)/p-vendor"])
        await harness.deliver(.answer(exchange.id, .failed("Moss could not be reached. The server did not answer.")))
        guard case let .task(page) = await harness.presentation.page(.task("p-vendor")) else { return #expect(Bool(false)) }
        #expect(page.card.moss?.exchanges.first?.state == .failed)
        #expect(page.card.moss?.unreachable == "Moss cannot be reached right now.")
    }

    @Test func theAssistantsStreamIsReadLineByLine() {
        #expect(Assistant.parse(#"{"kind":"thread","thread":"t1"}"#) == .thread("t1"))
        #expect(Assistant.parse(#"{"kind":"delta","turn":1,"text":"Two "}"#) == .delta("Two "))
        #expect(Assistant.parse("{}") == nil)
        #expect(Assistant.parse(#"{"kind":"toolStarted","name":"query"}"#) == .step)
        #expect(Assistant.parse(#"{"kind":"toolFinished","name":"query"}"#) == nil)
        #expect(Assistant.parse(#"{"kind":"done","result":{"reply":"Two things.","status":"completed"}}"#) == .done("Two things."))
        #expect(Assistant.parse(#"{"kind":"error","text":"The provider refused."}"#) == .failed("The provider refused."))
        // The server says why a turn failed in `error`.
        #expect(Assistant.parse(#"{"kind":"error","error":"The model is over its budget for today."}"#) == .failed("The model is over its budget for today."))
        #expect(Assistant.parse(#"{"kind":"messageQueued","messageId":"m2"}"#) == nil)
        let body = Assistant.body(message: "Why?", context: (0 ..< 12).map { "a.b/c/d/\($0)" }, timezone: "Europe/Lisbon", messageID: "m1")
        #expect(body["context"]?.array?.count == 8, "at most eight records go with a turn")
        #expect(body["messageId"] == "m1" && body["thread"] == "")
        let next = Assistant.body(message: "And then?", context: [], timezone: "Europe/Lisbon", messageID: "m2", thread: "t1")
        #expect(next["thread"] == "t1" && next["messageId"] == "m2" && next["context"] == nil)
    }
}

@Suite("A conversation with the assistant is continued", .timeLimit(.minutes(10)))
struct ConversationTests {
    private typealias Asked = (exchange: Exchange, thread: String?, after: String?)

    private func asked(_ harness: ControllerHarness<TodayApp>) -> Asked? {
        guard case let .ask(exchange, _, _, thread, after)? = harness.effects.last(where: { if case .ask = $0 { true } else { false } }) else {
            return nil
        }
        return (exchange, thread, after)
    }

    private func kept(_ harness: ControllerHarness<TodayApp>) -> MossKept? {
        guard case let .saveMoss(kept)? = harness.effects.last(where: { if case .saveMoss = $0 { true } else { false } }) else { return nil }
        return kept
    }

    @Test func aSecondQuestionGoesIntoTheThreadOfTheFirstAndEachThingAndTheDayHaveTheirOwn() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        await harness.send(.ask(.task("p-vendor"), "Break it into steps"))
        let first = try #require(asked(harness))
        #expect(first.exchange.scope == "task:p-vendor" && first.thread == nil && first.after == nil)
        await harness.deliver(.answer(first.exchange.id, .thread("t-vendor")))
        await harness.deliver(.answer(first.exchange.id, .done("Three steps.")))
        await harness.send(.ask(.task("p-vendor"), "Do the second one first"))
        let second = try #require(asked(harness))
        #expect(second.thread == "t-vendor" && second.after == nil && second.exchange.id != first.exchange.id)
        // Another task has a conversation of its own, and so has the day.
        await harness.send(.ask(.task("t-vigil"), "Who owns these?"))
        #expect(asked(harness)?.exchange.scope == "task:t-vigil" && asked(harness)?.thread == nil)
        await harness.send(.addOrAsk("What can I drop this afternoon?"))
        let day = try #require(asked(harness))
        #expect(day.exchange.scope == "day:2026-11-19" && day.thread == nil && day.after == nil)
        await harness.deliver(.answer(day.exchange.id, .thread("t-day")))
        await harness.deliver(.answer(day.exchange.id, .done("The refill.")))
        await harness.send(.addOrAsk("And what is first tomorrow?"))
        #expect(asked(harness)?.thread == "t-day")
        // The device keeps each conversation's thread, and what was said in it.
        let kept = try #require(kept(harness))
        #expect(kept.threads["task:p-vendor"]?.thread == "t-vendor" && kept.threads["day:2026-11-19"]?.thread == "t-day")
        #expect(kept.threads["task:t-vigil"] == nil, "a thread is kept once the server names it")
        #expect(kept.exchanges.contains { $0.id == first.exchange.id && $0.text == "Three steps." && $0.thread == "t-vendor" })
    }

    @Test func backgroundActionsOnOneRecordHaveIndependentThreadsAndStops() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        for action in ["Review PR", "Check CI"] {
            await harness.send(
                .runAgent(
                    agent: TodayKinds.architect, agentName: "Architect", title: "Vendor",
                    actionTitle: action, subject: .task("p-vendor"), prompt: action, context: []))
        }
        let runs = await harness.presentation.runs
        #expect(runs.count == 2 && Set(runs.map(\.scope)).count == 2)
        let run = try #require(runs.first)
        let source = try #require(run.origin)
        #expect(source.path == TodayKinds.task + "/p-vendor" && source.opens == .task("p-vendor"))
        #expect(!source.title.isEmpty && source.title != "Vendor")
        let saved = try #require(await harness.state.exchanges.first { $0.id == run.id })
        #expect(try JSONDecoder().decode(Exchange.self, from: JSONEncoder().encode(saved)).origin == source)
        await harness.deliver(.answer(run.id, .thread("thread-a")))
        await harness.send(.stopRun(run.id))
        #expect(harness.effects.contains(.stopRun(run.id, thread: "thread-a")))
        await harness.deliver(.runStopped(run.id))
        let active = await harness.presentation.runs.filter(\.isRunning)
        #expect(active.count == 1 && active.first?.id != run.id)
    }

    @Test func aRunKeepsItsOriginalUpdateAfterTheDigestLeaves() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        guard case let .updates(page) = await harness.presentation.page(.updates) else { return #expect(Bool(false)) }
        let row = try #require(page.groups.flatMap(\.rows).first { $0.items.contains { !$0.actions.isEmpty } })
        let item = try #require(row.items.first { !$0.actions.isEmpty })
        await harness.send(
            .runAgent(
                agent: TodayKinds.assistant, agentName: "Moss", title: "Short label", actionTitle: "Summarize",
                subject: .update(item.id), prompt: "Summarize", context: []))
        var state = await harness.state
        let source = try #require(state.exchanges.last?.origin)
        #expect(source.title == item.text && source.projectID == row.id && source.path == item.recordPath && source.links == item.links)
        state.linked.records = state.linked.records.filter { $0.value.kind != TodayKinds.digest }
        #expect(TodayFixtures.present(state, at: "11:30").runs.first?.origin == source)
    }

    @Test func aQuestionAskedBeforeTheFirstIsAnsweredJoinsItAndFindsItsThreadByItsMessage() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        await harness.send(.ask(.task("p-vendor"), "Break it into steps"))
        let first = try #require(asked(harness))
        await harness.send(.ask(.task("p-vendor"), "Shorter, please"))
        let second = try #require(asked(harness))
        // No thread is known yet: the message asked before names it.
        #expect(second.thread == nil && second.after == first.exchange.id)
        guard case let .task(page) = await harness.presentation.page(.task("p-vendor")) else { return #expect(Bool(false)) }
        let said = try #require(page.card.moss?.exchanges)
        #expect(said.map(\.state) == [.done, .waiting] && said[0].text == "You asked again before this was answered. Moss answers both below.")
        // One answer is read at a time in a conversation, and another conversation does not stop it.
        let app = TodayFixtures.app
        #expect(app.ownKey(of: .ask(second.exchange, message: "", context: [], thread: nil, after: nil)) == "ask:task:p-vendor")
        #expect(app.ownKey(of: .stopAsking("day:2026-11-19")) == "ask:day:2026-11-19")
        await harness.send(.addOrAsk("What is left today?"))
        await harness.send(.stopAnswer)
        let stopped = harness.effects.compactMap { effect -> String? in if case let .stopAsking(scope) = effect { scope } else { nil } }
        #expect(stopped == ["day:2026-11-19", "task:p-vendor"])
    }

    @Test func whatWasSaidIsKeptOnTheDeviceAndTheNextQuestionContinuesIt() async throws {
        let at = TodayFixtures.at("09:10")
        let before = at.addingTimeInterval(-86400)
        let was = MossKept(
            threads: [
                "task:p-vendor": MossThread(thread: "t-vendor", at: at), "day:2026-11-19": MossThread(thread: "t-day", at: at),
                "day:2026-11-18": MossThread(thread: "t-yesterday", at: before),
                "task:long-gone": MossThread(thread: "t-old", at: at.addingTimeInterval(-200 * 86400)),
            ],
            exchanges: [
                Exchange(
                    id: "e1", subject: .task("p-vendor"), scope: "task:p-vendor", question: "Break it into steps", text: "Three steps.", state: .done,
                    thread: "t-vendor", at: at),
                Exchange(id: "e2", subject: .task("p-vendor"), scope: "task:p-vendor", question: "Shorter", state: .writing, thread: "t-vendor", at: at),
                Exchange(id: "e3", subject: .day, scope: "day:2026-11-18", question: "What is left?", text: "Two things.", state: .done, at: before),
            ])
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30", moss: was)
        // The task's box shows what was said before the app closed, and what was being answered then is closed.
        guard case let .task(page) = await harness.presentation.page(.task("p-vendor")) else { return #expect(Bool(false)) }
        let said = try #require(page.card.moss?.exchanges)
        #expect(said.map(\.question) == ["Break it into steps", "Shorter"] && said[0].text == "Three steps.")
        #expect(said[1].state == .done && said[1].text == "The app closed before this was answered. The answer may be in Chat, under Moss.")
        // Yesterday's conversation about the day is not today's, and a thread nobody asked in for months is let go.
        #expect(await harness.presentation.pane.answer == nil)
        let threads = await harness.state.threads
        #expect(threads.keys.sorted() == ["day:2026-11-19", "task:p-vendor"])
        await harness.send(.ask(.task("p-vendor"), "And the third?"))
        #expect(asked(harness)?.thread == "t-vendor")
        await harness.send(.addOrAsk("What is left?"))
        #expect(asked(harness)?.thread == "t-day")
        // Clearing what the device kept, as signing out does, forgets every conversation.
        await harness.deliver(.records(.cleared))
        #expect(kept(harness) == MossKept())
        let after = await harness.state
        #expect(after.threads.isEmpty && after.exchanges.isEmpty)
    }

    /// The owner's words: "when I click on chat, I should see the rest of the discussion … it should be a
    /// continuous thread for the whole day". The field's door names the day's conversation for the chat's own
    /// screen, the thread that screen opens is kept for the day, and what is asked of the day anywhere else goes
    /// into the same thread.
    @Test func theDaysConversationIsOneThreadADayWhichTheChatScreenOpens() async throws {
        let before = TodayFixtures.at("20:00", day: -1)
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("10:30"), performsEffects: false)
        await load(harness, "10:30", moss: MossKept(threads: ["day:2026-11-18": MossThread(thread: "t-yesterday", at: before)]))
        // A new day has no thread yet: yesterday's is not carried into it.
        let door = try #require(await harness.presentation.pane.composer.chat)
        #expect(door == ChatDoor(scope: "day:2026-11-19", agent: TodayKinds.assistant, thread: nil, name: "Thursday 19 November"))
        // The screen sent the first message and says the thread it opened: the door has it, and the device keeps it.
        await harness.send(.chatThread(scope: door.scope, thread: "t-today"))
        #expect(await harness.presentation.pane.composer.chat?.thread == "t-today")
        #expect(kept(harness)?.threads == ["day:2026-11-19": MossThread(thread: "t-today", at: TodayFixtures.at("10:30"))])
        // Said again, as the screen does each time it opens, it writes nothing.
        harness.clearTrace()
        await harness.send(.chatThread(scope: door.scope, thread: "t-today"))
        #expect(harness.effects.isEmpty)
        // A message the plan asks the assistant to send is about the day too: it goes into the day's thread.
        await harness.send(.addOrAsk("Send it"))
        #expect(asked(harness)?.thread == "t-today")
        // While the assistant cannot be reached the door still opens what was said, and what is typed is asked
        // from the core instead, where its words can be kept as a task.
        let exchange = try #require(asked(harness)?.exchange)
        await harness.deliver(.answer(exchange.id, .failed("Moss could not be reached. The server did not answer.")))
        let unreachable = try #require(await harness.presentation.pane.composer.chat)
        #expect(!unreachable.sends && unreachable.thread == "t-today")
        #expect(await harness.presentation.pane.answer?.keep?.command == .addUnanswered(exchange.id))
    }

    @Test func aThreadThatIsGoneIsOpenedAgainAndOneThatWasNotHeardOfIsFoundByItsMessage() async throws {
        func said(_ stream: AsyncStream<AssistantEvent>) async -> [AssistantEvent] {
            var out: [AssistantEvent] = []
            for await event in stream { out.append(event) }
            return out
        }
        func bodies(_ server: ScriptedLines) -> [JSONValue] {
            server.requests.filter { $0.httpMethod == "POST" }.compactMap { $0.httpBody.flatMap { try? JSONValue(data: $0) } }
        }
        let origin = try #require(URL(string: "https://s.example.com"))
        let answer = [#"{"kind":"thread","thread":"t-new"}"#, #"{"kind":"done","result":{"reply":"Yes.","status":"completed"}}"#]

        // The thread the conversation was kept in is gone: the same message opens a new one, once.
        let gone = ScriptedLines()
        gone.answer(status: 404, lines: [#"{"error":{"code":"not_found","message":"thread t-gone"}}"#])
        gone.answer(lines: answer)
        var events = await said(
            Assistant.ask(
                SubstrateClient(server: origin, token: "secret", transport: gone), message: "Still on?", context: [], timezone: "UTC",
                messageID: "m2", thread: "t-gone", app: TodayApp.appName))
        #expect(events == [.thread("t-new"), .done("Yes.")])
        #expect(bodies(gone).map { $0["thread"] } == ["t-gone", ""] && bodies(gone).allSatisfy { $0["messageId"] == "m2" })

        // A new thread that is refused is said, and not tried a third time.
        let refused = ScriptedLines()
        refused.answer(status: 404, lines: [#"{"error":{"code":"not_found","message":"thread t-gone"}}"#])
        refused.answer(status: 404, lines: [#"{"error":{"code":"not_found","message":"record"}}"#])
        events = await said(
            Assistant.ask(
                SubstrateClient(server: origin, token: "secret", transport: refused), message: "Still on?", context: [], timezone: "UTC",
                messageID: "m2", thread: "t-gone", app: TodayApp.appName))
        #expect(events.count == 1 && refused.requests.count == 2)
        if case .failed = events.first {} else { #expect(Bool(false), "a refusal is said in place") }

        // No thread was heard of, and something was asked before: its message's row names the thread.
        let lost = ScriptedLines()
        let row = Record(id: "m1", kind: TodayKinds.message, properties: ["role": "user", "thread": .string("substrate.reamde.dev/llm/thread/t-kept")])
        lost.answer(lines: [String(decoding: try JSONEncoder().encode(row), as: UTF8.self)])
        lost.answer(lines: [#"{"kind":"thread","thread":"t-kept"}"#, #"{"kind":"done","result":{"reply":"Shorter.","status":"completed"}}"#])
        events = await said(
            Assistant.ask(
                SubstrateClient(server: origin, token: "secret", transport: lost), message: "Shorter", context: [], timezone: "UTC",
                messageID: "m2", after: "m1", app: TodayApp.appName))
        #expect(events == [.thread("t-kept"), .done("Shorter.")])
        #expect(lost.requests.first?.httpMethod == "GET" && lost.requests.first?.url?.path.hasSuffix("/llm/message/m1") == true)
        #expect(bodies(lost).map { $0["thread"] } == ["t-kept"])
    }

    /// A task, a project, a person and a meeting each have a conversation of their own, which the box on their
    /// page opens in the chat's screen: the thing's record goes with what is sent there, a meeting, which has no
    /// record, is named in words, and every door names the id its conversation is opened under.
    @Test func aThingsBoxOpensItsOwnConversationWithItsRecordAndEveryDoorNamesItsOpening() async throws {
        func door(_ route: TodayRoute, kept: [String: MossThread] = [:]) -> ChatDoor? {
            var boxes: [MossBox] = []
            collect(MossBox.self, in: page("11:30", route) { $0.threads = kept }, into: &boxes)
            return boxes.first?.chat
        }
        let task = try #require(door(.task("p-vendor")))
        #expect(task.scope == "task:p-vendor" && task.agent == TodayKinds.assistant && task.thread == nil && task.sends)
        #expect(task.about == ["\(TodayKinds.task)/p-vendor"] && task.lead == nil)
        #expect(task.opening == "today:task:p-vendor")
        // The thread the device kept for the thing is the door's.
        let at = TodayFixtures.at("09:00")
        #expect(door(.task("p-vendor"), kept: ["task:p-vendor": MossThread(thread: "t-vendor", at: at)])?.thread == "t-vendor")
        // A meeting carries its event record, its dossier, and any non-skipped attachments in `about`.
        let meeting = try #require(door(.meeting("tomas")))
        #expect(meeting.scope == "meeting:tomas")
        #expect(meeting.about == [TodayFixtures.invite("tomas"), "\(TodayKinds.dossier)/tomas"])
        #expect(meeting.lead == nil)
        // A person's scope is their record's path, slashes and all: a legal id still.
        let person = try #require(door(.person(TodayFixtures.person("tomas"))))
        #expect(person.about == [TodayFixtures.person("tomas")] && person.opening == "today:person:" + TodayFixtures.person("tomas"))
        // The day's is made the same way on every device, and what makes no record id opens nothing by one.
        #expect(ChatDoor.opening("day:2026-11-19") == "today:day:2026-11-19")
        #expect(ChatDoor.opening("meeting:a b") == nil && ChatDoor.opening("") == nil)
        #expect(ChatDoor.opening("task:" + String(repeating: "x", count: 200)) == nil)
    }

    /// "Other devices: the day's thread is kept on the device, so your Mac won't find the one your phone
    /// started." A conversation's opening message goes under an id made from its scope, so a device that kept
    /// no thread reads that message's row and continues the thread it names.
    @Test func aConversationIsFoundByItsOpeningMessageAndOpenedUnderItsIdWhereThereIsNone() async throws {
        func said(_ stream: AsyncStream<AssistantEvent>) async -> [AssistantEvent] {
            var out: [AssistantEvent] = []
            for await event in stream { out.append(event) }
            return out
        }
        func bodies(_ server: ScriptedLines) -> [JSONValue] {
            server.requests.filter { $0.httpMethod == "POST" }.compactMap { $0.httpBody.flatMap { try? JSONValue(data: $0) } }
        }
        func ask(_ server: ScriptedLines, _ id: String) -> AsyncStream<AssistantEvent> {
            Assistant.ask(
                SubstrateClient(server: origin, token: "secret", transport: server), message: "Plan my day", context: [], timezone: "UTC",
                messageID: id, opening: opening, app: TodayApp.appName)
        }
        let origin = try #require(URL(string: "https://s.example.com"))
        let opening = try #require(ChatDoor.opening("day:2026-11-19"))
        let missing = [#"{"error":{"code":"not_found","message":"record"}}"#]
        let row = Record(id: opening, kind: TodayKinds.message, properties: ["role": "user", "thread": .string("substrate.reamde.dev/llm/thread/t-day")])
        let found = [String(decoding: try JSONEncoder().encode(row), as: UTF8.self)]
        let answer = [#"{"kind":"thread","thread":"t-day"}"#, #"{"kind":"done","result":{"reply":"Yes.","status":"completed"}}"#]

        // Nothing was sent under the opening: this message is the one that opens the conversation.
        let first = ScriptedLines()
        first.answer(status: 404, lines: missing)
        first.answer(lines: answer)
        #expect(await said(ask(first, "m1")) == [.thread("t-day"), .done("Yes.")])
        #expect(first.requests.first?.httpMethod == "GET" && first.requests.first?.url?.absoluteString.contains("today") == true)
        #expect(bodies(first).map { $0["messageId"] } == [.string(opening)] && bodies(first).map { $0["thread"] } == [""])

        // Another device opened it: the thread its message names is continued, under the message's own id.
        let second = ScriptedLines()
        second.answer(lines: found)
        second.answer(lines: answer)
        #expect(await said(ask(second, "m2")) == [.thread("t-day"), .done("Yes.")])
        #expect(bodies(second).map { $0["messageId"] } == ["m2"] && bodies(second).map { $0["thread"] } == ["t-day"])

        // Opened between the read and the send: the server refuses the id and writes nothing, the row is read
        // again, and the message goes into the thread under its own id.
        let raced = ScriptedLines()
        raced.answer(status: 404, lines: missing)
        raced.answer(status: 409, lines: [#"{"error":{"code":"conflict","reason":"message_id_taken","message":"the messageId is taken"}}"#])
        raced.answer(lines: found)
        raced.answer(lines: answer)
        #expect(await said(ask(raced, "m3")) == [.thread("t-day"), .done("Yes.")])
        #expect(bodies(raced).map { $0["messageId"] } == [.string(opening), "m3"] && bodies(raced).map { $0["thread"] } == ["", "t-day"])

        // The row could not be read: the message goes as it always did, and nothing claims the opening.
        let unread = ScriptedLines()
        unread.answer(status: 500, lines: ["no"])
        unread.answer(lines: answer)
        #expect(await said(ask(unread, "m4")) == [.thread("t-day"), .done("Yes.")])
        #expect(bodies(unread).map { $0["messageId"] } == ["m4"] && bodies(unread).map { $0["thread"] } == [""])

        // A thread the device kept is continued with no read at all.
        let kept = ScriptedLines()
        kept.answer(lines: answer)
        let events = await said(
            Assistant.ask(
                SubstrateClient(server: origin, token: "secret", transport: kept), message: "And then?", context: [], timezone: "UTC",
                messageID: "m5", thread: "t-day", opening: opening, app: TodayApp.appName))
        #expect(events == [.thread("t-day"), .done("Yes.")] && kept.requests.count == 1)
    }

    @Test func meetingChatContextIncludesEventDossierAndNonSkippedAttachmentsWithinLimit() async throws {
        let targetPath = TodayFixtures.invite("tomas")
        let eng = engine("11:30") { state in
            func putAttachment(_ id: String, status: String) {
                let kind = TodayKinds.attachmentCandidates[0]
                state.linked.records["\(kind)/\(id)"] = Record(
                    id: id, kind: kind,
                    properties: [
                        "target": .string(targetPath),
                        "phase": "pre",
                        "status": .string(status),
                        "title": .string(id),
                    ],
                    version: 1)
            }
            putAttachment("att-ready", status: "ready")
            putAttachment("att-skip", status: "skipped")
            for i in 0 ..< 10 {
                putAttachment("att-extra-\(i)", status: "waiting")
            }
            state.threads["meeting:tomas"] = MossThread(thread: "t-tomas", at: TodayFixtures.at("11:00"))
        }
        let day = eng.day

        let ctx = Assistant.context(.meeting("tomas"), day: day)
        #expect(ctx.count == Assistant.contextLimit)
        #expect(ctx[0] == targetPath)
        #expect(ctx[1] == "\(TodayKinds.dossier)/tomas")
        #expect(ctx[2] == "\(TodayKinds.attachmentCandidates[0])/att-ready")
        #expect(!ctx.contains("\(TodayKinds.attachmentCandidates[0])/att-skip"))
        #expect(Set(ctx).count == ctx.count)
        #expect(Assistant.lead(.meeting("tomas"), day: day) == nil)

        let tomasMeeting = try #require(day.meeting("tomas"))
        let inline = eng.meetingInlineContext(for: tomasMeeting)
        let door = try #require(inline.conversations.first?.chatDoor)
        #expect(door.about == ctx)
        #expect(door.lead == nil)
    }
}

@Suite("Reads, pages and reminders", .timeLimit(.minutes(10)))
struct ReadTests {
    @Test func theCodecReadsEveryKindTolerantly() throws {
        var day = Day(now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar)
        day.discovery = TodayFixtures.discovery
        day.take(TodayFixtures.records(at: TodayFixtures.at("11:30")))
        #expect(day.lists.count == 15 && day.tasks.count == 42)
        let vendor = try #require(day.task("p-vendor"))
        #expect(vendor.flag == .high && vendor.list == "extapi" && vendor.dueDay == CivilDay("2026-11-19") && vendor.setBy == .owner)
        #expect(day.series.count == 14 && day.series.values.filter(\.isDose).count == 10)
        #expect(day.series["\(TodayFixtures.scheduleKind)/vitd"]?.dose == "1 tablet")
        #expect(day.strengths["\(TodayKinds.medication)/vitd"] == "1,000 IU" && day.strengths["\(TodayKinds.medication)/omega"] == nil)
        // Four meetings that overlap in a chain are one overlap, with the two pairs: three.
        #expect(day.plan?.picked.count == 13 && day.plan?.overlaps.count == 3)
        #expect(day.preference.urgentWait == 120 && day.preference.nightReadAt == TodayFixtures.at("08:27"))
        let occurrence = try #require(Occurrence(TodayFixtures.occurrences[0]))
        #expect(occurrence.id == "mag_20261118T073000Z" && occurrence.series == "\(TodayFixtures.scheduleKind)/mag")
        #expect(Occurrence.slot("20261118T073000Z") == TodayFixtures.at("07:30", day: -1) && Occurrence.stamp(occurrence.slot) == "20261118T073000Z")
        // A property of another shape reads as absent, never as a crash.
        let odd = Record(id: "x", kind: TodayKinds.task, properties: ["name": 3, "priority": ["a"], "people": "nobody", "dueDay": "soon"])
        #expect(TaskItem(odd)?.name == "Untitled task" && TaskItem(odd)?.flag == nil && TaskItem(odd)?.people == [])
        #expect(
            Meeting(Record(id: "m", kind: "a.b/c/d", properties: ["at": "2026-11-19T10:00:00Z", "endsAt": "2026-11-19T10:30:00Z", "status": "cancelled"]))
                == nil)
    }

    @Test func aRepositoryWithoutThePackagesDrawsAnEmptyPaneAndWritesNothing() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await harness.deliver(.discovered(Discovery(taskMoves: false, listPriority: false)))
        let pane = await harness.presentation.pane
        #expect(pane.empty != nil && rows(pane).isEmpty)
        await harness.send(.addOrAsk("Buy milk"))
        await harness.send(.readNight)
        await harness.send(.readUpdates)
        #expect(writes(harness).isEmpty, "a kind the repository lacks is never written")
        // And a read over no kinds is never asked for.
        #expect(!harness.effects.contains { if case .records(.read) = $0 { true } else { false } })
    }

    @Test func discoveryOpensTheLinkOverTheKindsFoundAndKeepsThem() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await harness.deliver(.records(.loaded([], cursor: nil, queue: [])))
        await harness.deliver(.discovered(TodayFixtures.discovery))
        #expect(await harness.state.linked.kinds == TodayFixtures.discovery.linked)
        #expect(harness.effects.contains(.saveDiscovery(TodayFixtures.discovery)) && harness.effects.contains(.readWindows(TodayFixtures.discovery)))
        #expect(TodayFixtures.discovery.linked.contains(TodayFixtures.scheduleKind) && !TodayFixtures.discovery.linked.contains(TodayFixtures.eventKind))
    }

    @Test func thePagesAnswerTheirRoutes() throws {
        guard case let .priorities(priorities) = page("08:30", .priorities) else { return #expect(Bool(false)) }
        // Each by its own name; one inside another says where it is under its name.
        #expect(priorities.entries.map(\.name) == ["EU AI Act", "External API reliability", "Lantern", "GitHub orgs", "Hiring", "Kitchen renovation"])
        #expect(priorities.entries.map(\.path) == [nil, nil, nil, nil, nil, "In Home"])
        #expect(priorities.suggested.map(\.name) == ["Security hardening"] && priorities.suggestedTitle == "Moss suggests adding")
        let orgs = try #require(priorities.entries.first { $0.id == "ghorgs" })
        #expect(orgs.flag.open && orgs.flag.options.selected?.id == "medium" && orgs.flag.options.rows.first { $0.suggested }?.id == "low")
        #expect(orgs.remove?.command == .removePriority(project: "ghorgs"))
        #expect(priorities.add.mark == .square && !priorities.add.rows.contains { $0.id == "security" })

        // The projects that need you, until another filter is chosen.
        guard case let .projects(projects) = page("11:30", .projects) else { return #expect(Bool(false)) }
        #expect(projects.title == "Projects" && projects.filter.value == "Needs you" && projects.lines.map(\.id) == ["extapi", "lantern", "security"])
        // All of them, as a tree: each project stands once, in its place, the ones inside it under it.
        guard case let .projects(all) = page("11:30", .projects, edit: { $0.drafts.filters.projects = .all }) else { return #expect(Bool(false)) }
        #expect(
            all.lines.map(\.name) == [
                "EU AI Act", "External API reliability", "Lantern", "Security hardening", "Cluster lockdown", "Hiring", "GitHub orgs", "Home",
                "Kitchen renovation", "Appliances", "Garden", "Bastion", "Northfield bring-up", "Paperwork", "Tally",
            ])

        // A project's open tasks, in the order of your flags, with the others behind its filter.
        guard case let .project(project) = page("11:30", .project("security")) else { return #expect(Bool(false)) }
        #expect(project.tasks.filter { $0.nesting.depth == 0 }.map(\.id) == ["t-vigil", "p-ticket", "p-origin"])
        #expect(project.filter?.value == "Open" && project.filter?.options.rows.map(\.count) == ["3", "2", "5"])
        #expect(project.projects.map(\.id) == ["lockdown"] && project.inside == "1 project inside")
        #expect(project.happened == "What happened, Thu 19 Nov" && project.timeline.compactMap(\.day) == ["Thu 19 Nov", "Wed 18 Nov"])
        guard case let .project(done) = page("11:30", .project("security"), edit: { $0.drafts.filters.tasks["security"] = .done }) else {
            return #expect(Bool(false))
        }
        #expect(done.tasks.map(\.id) == ["t-proxy", "p-kenji"] && done.filter?.value == "Done")

        guard case let .person(person) = page("11:30", .person(TodayFixtures.person("tomas"))) else { return #expect(Bool(false)) }
        #expect(person.name == "Tomas Varga" && person.sees == "You see Tomas at 14:20." && person.tasks.map(\.id) == ["t-budget", "t-offsite", "p-tomas"])
        #expect(person.badge.initials == "TV")

        guard case let .meeting(meeting) = page("11:30", .meeting("tomas")) else { return #expect(Bool(false)) }
        #expect(meeting.eyebrow == "14:20 to 14:40, in 2 h 50" && meeting.card.meta == "Google Meet, 2 people")

        guard case let .task(heard) = page("16:35", .task("h-tomas-pr")) else { return #expect(Bool(false)) }
        #expect(heard.suggestion?.save?.button?.command == .saveSuggested(["h-tomas-pr"], words: [:]))
        #expect(heard.card.doors.map(\.id) == ["flag", "project", "when"])
        guard case .missing = page("11:30", .task("gone")) else { return #expect(Bool(false)) }
    }

    @Test func aPersonIsNamedFromWhatTheContactHolds() throws {
        func name(_ properties: [String: JSONValue]) -> Person { Person(Record(id: "c", kind: TodayKinds.contact, properties: properties)) }
        // `name` when it has a capital.
        #expect(name(["name": "Tomas Varga", "givenName": "Tom", "title": "tvarga"]).name == "Tomas Varga")
        // A `name` in lower case is a handle: the given and family names are the name.
        let handled = name(["name": "odilem", "givenName": "Odile", "familyName": "Marchetti", "title": "odilem"])
        #expect(handled.name == "Odile Marchetti" && handled.short == "Odile" && handled.badge.initials == "OM")
        #expect(name(["givenName": "Odile", "nickname": "odi"]).name == "Odile")
        // No `name` and no parts: the title, when it is written as a name.
        #expect(name(["title": "Pilar Quint"]).name == "Pilar Quint" && name(["title": "Pilar Quint"]).short == "Pilar")
        // Else the nickname or the handle, with its first letter in upper case.
        #expect(name(["name": "rsato", "title": "rsato"]).name == "Rsato" && name(["name": "rsato"]).short == "Rsato")
        #expect(name(["nickname": "odi", "title": "odi"]).name == "Odi" && name(["title": "rsato@example.com"]).name == "Rsato")
        #expect(name([:]).name == "Someone")
        // A given name a source filled with a handle or an address is read as one: never "for christopher".
        let handle = name(["givenName": "odile"])
        #expect(handle.name == "Odile" && handle.short == "Odile")
        let address = name(["name": "pilar@example.com", "givenName": "pilar@example.com"])
        #expect(address.name == "Pilar" && address.short == "Pilar")
        #expect(
            name(["givenName": "ines.castel@example.com"]).name == "Ines Castel"
                && name(["givenName": "odile", "familyName": "marchetti"]).name == "Odile Marchetti")
        // The short name is the given name where there is one, else the first word.
        #expect(name(["name": "Dr Ines Castel", "givenName": "Ines"]).short == "Ines" && name(["name": "Ines Castel"]).short == "Ines")

        // Wherever a person is named: "for …", "with …", the circle, the page.
        guard case let .suggested(suggested) = page("08:30", .suggested, edit: TodayFixtures.crowd) else { return #expect(Bool(false)) }
        // A row's line says who it is with, once: the chips under it leave that person out.
        let odile = try #require(suggested.items.first { $0.id == "b-078" })
        #expect(odile.asked == "Suggested today 07:18, with Odile" && odile.chips.people.isEmpty)
        #expect(odile.origin.hasSuffix(", with Odile"))
        let sato = try #require(suggested.items.first { $0.id == "b-065" })
        #expect(sato.asked?.hasSuffix(", with Rsato") == true && sato.origin.hasSuffix(", with Rsato"))
        // Alone on its page, the chip names the person.
        guard case let .task(alone) = page("08:30", .task("b-078"), edit: TodayFixtures.crowd) else { return #expect(Bool(false)) }
        #expect(alone.suggestion?.chips.people.map(\.label) == ["for Odile"] && alone.suggestion?.chips.people.first?.badge.initials == "OM")
        guard case let .person(person) = page("08:30", .person(TodayFixtures.person("odile")), edit: TodayFixtures.crowd) else {
            return #expect(Bool(false))
        }
        #expect(person.name == "Odile Marchetti" && person.tasksTitle == "Tasks with Odile" && person.moss?.title == "Ask Moss about Odile")
        // An attendee with no name written out is named by the handle of the address.
        let event = Record(
            id: "m", kind: TodayFixtures.eventKind,
            properties: [
                "summary": "Sync", "at": "2026-11-19T10:00:00Z", "endsAt": "2026-11-19T10:30:00Z",
                "attendees": [["value": "rsato@example.com"], ["displayName": "odilem", "value": "odile@example.com"]],
            ])
        #expect(Meeting(event)?.people.map(\.name) == ["Rsato", "Odilem"])
    }

    @Test func oneEventFromTwoCalendarsIsOneMeeting() throws {
        // The invented day holds the 08:00 call twice, from two accounts, and a "Busy" block over the 14:20 1:1.
        #expect(TodayFixtures.meetings.filter { ["physio", "physio-second", "tomas", "tomas-busy"].contains($0.id) }.count == 4)
        let day = TodayPresenter.day(TodayFixtures.state(at: "11:30"), now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar)
        let call = try #require(day.meetings.first { $0.id == "physio" })
        #expect(day.meetings.filter { $0.start == call.start }.map(\.id) == ["physio"], "same start, end and title, without case or space")
        // Every attendee of each, once; where it is and how to join from whichever has them.
        #expect(call.people.map(\.name) == ["Dana Whitlock", "Ines Castel"] && call.count == 3 && call.also == ["physio-second"])
        #expect(call.place == "Room 2" && call.join == "https://meet.example.com/physio-second")
        // "Earlier today" lists it once, and nothing overlaps itself.
        let pane = pane("11:30")
        guard case let .earlier(earlier)? = pane.items.first(where: { if case .earlier = $0 { true } else { false } }) else { return #expect(Bool(false)) }
        let ended = earlier.entries.compactMap { entry -> MeetingRow? in if case let .meeting(row) = entry { row } else { nil } }
        #expect(ended.filter { $0.title.lowercased().contains("physiotherapy") }.map(\.id) == ["physio"] && ended.allSatisfy(\.ended))
        let waking = TodayCoreTests.pane("07:52")
        #expect(meetings(waking).filter { $0.start == "08:00" }.map(\.id) == ["physio"])
        #expect(!meetings(waking).contains { $0.start == "08:00" && $0.tie != nil })
        // One page, under either id.
        guard case let .meeting(first) = page("11:30", .meeting("physio")), case let .meeting(second) = page("11:30", .meeting("physio-second")) else {
            return #expect(Bool(false))
        }
        #expect(first.id == "physio" && second.id == "physio" && first.card.meta == "Room 2, 3 people")
        // A "Busy" block at the time of a named meeting is its shadow: not drawn, and not an overlap.
        #expect(day.meetings.filter { $0.start == TodayFixtures.at("14:20") }.map(\.title) == ["Tomas"])
        #expect(day.meeting("tomas-busy")?.id == "tomas" && day.meeting("tomas")?.count == 2)
        #expect(!meetings(pane).contains { $0.title == "Busy" })
        #expect(Set(meetings(pane).compactMap(\.tie?.id)).count == 3, "four that overlap in a chain are one")
        // A "Busy" block with nothing named at its time is still drawn, and two of them are one.
        func busy(_ id: String) -> Record {
            Record(id: id, kind: TodayFixtures.eventKind, properties: ["summary": "Busy", "at": "2026-11-19T11:00:00Z", "endsAt": "2026-11-19T11:30:00Z"])
        }
        #expect(Meeting.merged([busy("b"), busy("a")].compactMap(Meeting.init)).map(\.id) == ["a"])
    }

    @Test func remindersNameNoMedicineAndStayUnderTheSystemsLimit() {
        let state = TodayFixtures.state(at: "07:05")
        let plan = TodayFixtures.present(state, at: "07:05").reminders
        #expect(plan.count <= 60 && plan.count == 18)
        let first = plan[0]
        #expect(first.title == "Morning medication" && first.body == "5 items" && first.fireAt == TodayFixtures.at("07:30"))
        let medicines = (TodayFixtures.morning.values.map(\.0) + TodayFixtures.evening.values.map(\.0))
        for reminder in plan { for medicine in medicines { #expect(!reminder.title.contains(medicine) && !reminder.body.contains(medicine)) } }
        let request = TodayReminders.request(first)
        #expect(request.category == TodayReminders.category && request.userInfo["row"] == first.row)
        #expect(TodayReminders.categoryValue.actions.map(\.title) == ["Taken", "Skip", "Later"])
        let response = NotificationResponse(id: first.id, category: TodayReminders.category, action: .named(TodayReminders.skip), userInfo: ["row": first.row])
        #expect(TodayReminders.command(for: response) == .log(row: first.row, done: false))
    }

    @Test func aGroupIsOneRowADayWhateverItsSlotsInSlotOrder() throws {
        // The morning doses sit a minute apart, 07:30 to 07:34, to keep their order.
        let pane = pane("07:05")
        let routine = rows(timeline(pane))[0]
        #expect(routine.id == "routine:g:Morning medication:2026-11-19" && routine.line == "5 items")
        guard case let .routine(card) = routine.body else { return #expect(Bool(false)) }
        #expect(card.items.map(\.name) == ["Magnesium", "Omega-3", "Probiotic", "Vitamin D", "Zinc"])
        // A strength where the medication's record gives one, else the dose, written as people write them.
        #expect(card.items.map(\.detail) == ["200 mg", "1 capsule", "1 capsule", "1,000 IU", "15 mg"])
        // One reminder a day for the group, at its first slot.
        let plan = TodayFixtures.present(TodayFixtures.state(at: "07:05"), at: "07:05").reminders
        let morning = plan.filter { $0.title == "Morning medication" }
        #expect(morning.map(\.fireAt) == [TodayFixtures.at("07:30"), TodayFixtures.at("07:30", day: 1), TodayFixtures.at("07:30", day: 2)])
        #expect(morning.allSatisfy { $0.body == "5 items" })
        // Part of the way through the group's minutes it is still one row, and no reminder is planned for a slot gone by.
        let midway = TodayFixtures.present(TodayFixtures.state(at: "07:32"), at: "07:32")
        #expect(rows(timeline(midway.pane)).first?.id == routine.id)
        #expect(midway.reminders.filter { $0.title == "Morning medication" }.count == 2)
    }

    @Test func aRowOfOneThingListsNoItems() throws {
        let pane = pane("07:38")
        let skin = try #require(rows(pane).first { $0.title == "Skincare" })
        guard case let .routine(card) = skin.body else { return #expect(Bool(false)) }
        // It has nothing to say of itself under its name: when it is due is the row's time.
        #expect(card.items.isEmpty && skin.line == nil && skin.time == "07:35")
    }

    /// The day has one column of times (the owner's third review of the
    /// day: a routine stood on a card of its own, "At 07:30" under its
    /// name, apart from the meetings). A routine's row of Today has
    /// when it is due as a field of its own, written as a meeting's line
    /// writes its start, and does not say it under its name; what it
    /// holds stays there. Where no time is drawn before the name (the row
    /// opened, a widget) one thing alone still says when. A row where
    /// there are no times has none: what is done today.
    @Test func aRoutinesRowOfTodayHasItsTimeAsAMeetingsLineHasItsStart() throws {
        let morning = engine("07:05")
        let group = try #require(morning.todaysRoutines.first { $0.title == "Morning medication" })
        let row = try #require(rows(timeline(morning.pane)).first { $0.id == group.id })
        #expect(row.time == "07:30" && row.time == morning.clock(group.slot))
        #expect(row.line == "5 items" && row.lineWithTime == "5 items", "what it holds stays under its name")
        // One thing with nothing to say of it: its time, and no line.
        let skin = try #require(rows(pane("07:38")).first { $0.title == "Skincare" })
        #expect(skin.time == "07:35" && skin.line == nil && skin.lineWithTime == "At 07:35")
        // A meeting's line writes its start by the same clock, so the two are one column.
        let meeting = try #require(morning.todaysMeetings.first)
        #expect(timeline(morning.pane).contains { if case let .meeting(line) = $0 { line.start == morning.clock(meeting.start) } else { false } })
        // A widget draws no time column, and says what it said.
        let glance = GlancePresenter.item(skin, engine("07:38"))
        #expect(glance.line == "At 07:35")
        // What is done today says when it was done, and has no time before its name.
        let later = engine("11:30")
        let finished = try #require(later.todaysRoutines.first { later.doneAt($0) != nil })
        let done = later.doneRow(finished, at: try #require(later.doneAt(finished)))
        #expect(done.time == nil && done.line != nil && done.lineWithTime == done.line)
    }

    @Test func amountsAreWrittenAsPeopleWriteThem() {
        #expect(Words.amount(1000, "iu") == "1,000 IU" && Words.amount(200, "mg") == "200 mg" && Words.amount(100, "mcg") == "100 mcg")
        #expect(Words.amount(5, "percent") == "5%" && Words.amount(Decimal(string: "0.5")!, "ml") == "0.5 ml" && Words.amount(12500, "units") == "12,500 units")
        #expect(Words.amount(1, "capsule") == "1 capsule" && Words.amount(2, "capsule") == "2 capsules" && Words.amount(2, "gummy") == "2 gummies")
        #expect(Words.amount(3, nil) == "3")
    }

    @Test func noTwoProjectsShareInitials() {
        #expect(Words.initials("EU AI Act", last: false) == "EU" && Words.initials("External API reliability", last: false) == "EA")
        #expect(Words.initials("GitHub orgs", last: false) == "GO" && Words.initials("Tomas Varga", last: true) == "TV")
        let lines = priorities(TodayFixtures.present(TodayFixtures.state(at: "11:30"), at: "11:30"))
        #expect(lines.first { $0.name == "EU AI Act" }?.tile.initials == "EU")
        #expect(lines.first { $0.name == "External API reliability" }?.tile.initials == "EA")
        #expect(Set(lines.map(\.tile.initials)).count == lines.count)
        // One whose initials are taken is drawn by the first two letters of its first word.
        let lists = ["Personal; Health", "Personal; Home", "Personal; Other", "Platform hiring"].enumerated().map { index, name in
            ListItem(Record(id: "l\(index)", kind: TodayKinds.list, properties: ["name": .string(name), "status": "active"], version: 1))!
        }
        let drawn = DayEngine.initials(lists)
        #expect(drawn["l0"] == "PH" && drawn["l1"] == "PE" && drawn["l2"] == "PO")
        #expect(Set(drawn.values).count >= 3)
    }

    @Test func mossIsOneLineThatSaysWhatItIsAskedAbout() throws {
        // One line that opens the thing's conversation. A person is named; a project, a task and a meeting are not,
        // since their page's title says them.
        guard case let .project(project) = page("11:30", .project("extapi")) else { return #expect(Bool(false)) }
        #expect(project.moss?.title == "Ask Moss about this project" && project.moss?.chat?.scope == "project:extapi")
        guard case let .meeting(meeting) = page("11:30", .meeting("tomas")) else { return #expect(Bool(false)) }
        #expect(meeting.card.moss?.title == "Ask Moss about this meeting")
        guard case let .task(task) = page("11:30", .task("p-vendor")) else { return #expect(Bool(false)) }
        #expect(task.card.moss?.title == "Moss thread" && task.card.moss?.chat?.name == "Verify the safety vendor endpoint claims")
        guard case let .person(person) = page("11:30", .person(TodayFixtures.person("tomas"))) else { return #expect(Bool(false)) }
        #expect(person.moss?.title == "Ask Moss about Tomas")
    }

    @Test func settingsListTheAssistantsInstructionsAndWriteGuardedPatches() async throws {
        let instruction = Record(
            id: "today-suggest", kind: TodayKinds.instruction,
            properties: [
                "agent": .string("substrate.reamde.dev/core/agent/\(TodayKinds.assistant)"), "text": "Suggest, never act.", "active": true,
                "source": "import",
            ], version: 3, createdAt: TodayFixtures.stamp(TodayFixtures.at("09:00", day: -3)))
        let other = Record(
            id: "someone-elses", kind: TodayKinds.instruction,
            properties: ["agent": "substrate.reamde.dev/core/agent/example.com/helpers/other", "text": "Not Moss's."], version: 1)
        let edit: (inout TodayApp.State) -> Void = { state in
            for record in [instruction, other] { state.linked.records["\(record.kind)/\(record.id)"] = record }
        }
        let shown = TodayFixtures.present(TodayFixtures.state(at: "11:30", edit: edit), at: "11:30")
        #expect(shown.moss.rows == [MossSettings.Row(id: "today-suggest", text: "Suggest, never act.", on: true, source: "Came with a package")])
        #expect(shown.settings.first?.rows.map(\.id) == [.app("assistantPrepares"), .app("prepareAt"), .app("urgentWait")])

        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30", edit: edit)
        await harness.send(.instruction("today-suggest", on: false))
        await harness.send(.rewriteInstruction("today-suggest", text: "  Suggest, and never act.  "))
        await harness.send(.settings(.choose(row: .app("urgentWait"), option: "300")))
        await harness.send(.settings(.toggle(row: .app("assistantPrepares"), on: false)))
        let entries = writes(harness).flatMap(\.entries)
        #expect(entries.count == 4 && entries.allSatisfy { $0.method == .patch })
        #expect(entries[0].kind == TodayKinds.instruction && entries[0].recordID == "today-suggest" && entries[0].properties == ["active": false])
        #expect(entries[0].baseVersion == 3)
        #expect(entries[1].properties == ["text": "Suggest, and never act."])
        #expect(entries[2].kind == TodayKinds.preference && entries[2].properties == ["urgentWait": "PT300S"])
        #expect(entries[3].properties == ["assistantPrepares": false])
    }

    @Test func settingsHoldWhatGoesWithASessionsBriefAndWriteItToThePreference() async throws {
        // The two fields, from the one preference: what is added to every brief, several lines, and where a
        // session starts, one line that says it holds the place the brief goes.
        let kept: (inout TodayApp.State) -> Void = { TodayFixtures.starts(&$0) }
        let shown = try #require(TodayFixtures.present(TodayFixtures.state(at: "11:30", edit: kept), at: "11:30").briefs)
        #expect(shown.fields.map(\.id) == [.recipe])
        #expect(shown.recipe.label == "Added to every brief" && shown.recipe.long)
        #expect(shown.recipe.text == "Work in a new worktree. Open a pull request, and do not merge it.")
        // No model writes a brief: the recipe's line does not say one does.
        // With nothing kept both are empty, and say what would go there.
        let none = try #require(TodayFixtures.present(TodayFixtures.state(at: "11:30"), at: "11:30").briefs)
        #expect(none.recipe.text.isEmpty && !none.recipe.placeholder.isEmpty)
        // A repository without the preference has nowhere to keep them: they are not drawn.
        let without = TodayFixtures.state(at: "11:30") { $0.discovery?.present.removeAll { $0 == TodayKinds.preference } }
        #expect(TodayFixtures.present(without, at: "11:30").briefs == nil)

        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30", edit: kept)
        // A field left with other words patches its one property, trimmed; emptied, it clears it.
        await harness.send(.setBrief(.recipe, "  Work in a new worktree.\nSay what you changed.  "))
        let entries = writes(harness).flatMap(\.entries)
        #expect(entries.count == 1 && entries.allSatisfy { $0.method == .patch && $0.kind == TodayKinds.preference })
        #expect(entries[0].properties == ["recipe": "Work in a new worktree.\nSay what you changed."])
        // At once on the device: the brief of a task is made with the new words, and has no address to start at.
        let now = await harness.presentation
        #expect(now.briefs?.recipe.text == "Work in a new worktree.\nSay what you changed.")
        guard case let .task(page) = now.page(.task("s-export")) else { return #expect(Bool(false), "the task's page") }
        #expect(page.card.brief?.recipe?.text == "Work in a new worktree.\nSay what you changed." && page.card.brief?.start?.command != nil)
        // Left with the words it holds already, a field writes nothing.
        harness.clearTrace()
        await harness.send(.setBrief(.recipe, "Work in a new worktree.\nSay what you changed."))
        #expect(writes(harness).isEmpty)
    }

    @Test func theManifestIsTheRequestAppJSONRecords() throws {
        struct Recorded: Decodable {
            struct Ask: Decodable, Equatable {
                var package: String
                var atLeast: Int
            }
            var name: String
            var scopes: [String]
            var asks: [Ask]
            var publishes: [String]
            var apple: [String: JSONValue]
        }
        let file = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("../../../app.json").standardized
        let recorded = try JSONDecoder().decode(Recorded.self, from: Data(contentsOf: file))
        let manifest = TodayManifest.manifest(clientID: TodayManifest.localClientID)
        #expect(recorded.name == manifest.appName)
        #expect(recorded.scopes == manifest.scopes && manifest.scopes == ["full"])
        #expect(recorded.asks.isEmpty)
        #expect(recorded.publishes.isEmpty)
        #expect(manifest.details.isEmpty)
        #expect(recorded.apple["clientIDKey"] == .string(TodayManifest.clientIDKey))
        #expect(recorded.apple["redirectKey"] == .string(TodayManifest.redirectKey))
    }

    @Test func everyFixtureEncodesAndEveryRouteItNamesIsAPage() throws {
        #expect(TodayFixtures.all.count >= 18)
        for fixture in TodayFixtures.all {
            _ = try JSONEncoder().encode(fixture.app)
            for route in fixture.routes {
                if case .missing = fixture.app.page(route) { #expect(Bool(false), "\(fixture.name) \(route)") }
            }
        }
    }

    @Test func aNewDayStartsTheNightAtTheLastLookOfTheDayBefore() {
        var old = DayNotes(day: CivilDay(year: 2026, month: 11, day: 18))
        old.wokeAt = TodayFixtures.at("07:10", day: -1)
        old.lastLook = TodayFixtures.at("01:57")
        let fresh = TodayApp.rolled(old, at: TodayFixtures.at("07:05"), today: CivilDay(year: 2026, month: 11, day: 19))
        #expect(fresh.nightFrom == TodayFixtures.at("01:57") && fresh.wokeAt == TodayFixtures.at("07:05") && fresh.suggestedSavedAt == nil)
        let same = TodayApp.rolled(fresh, at: TodayFixtures.at("09:00"), today: fresh.day)
        #expect(same.wokeAt == TodayFixtures.at("07:05") && same.lastLook == TodayFixtures.at("09:00"))
    }
}

// MARK: Harness

private func environment(_ clock: String) -> AppEnvironment {
    var environment = AppEnvironment.testing(clock: TestClock(now: TodayFixtures.at(clock)))
    environment.timeZone = TodayFixtures.zone
    return environment
}

/// The root at a moment of the invented day, laid over through its own events.
private func load(
    _ harness: ControllerHarness<TodayApp>, _ clock: String, moss: MossKept? = nil, edit: (inout TodayApp.State) -> Void = { _ in }
) async {
    let state = TodayFixtures.state(at: clock, edit: edit)
    await harness.deliver(.discovered(TodayFixtures.discovery))
    await harness.deliver(.records(.loaded(Array(state.linked.records.values), cursor: nil, queue: [])))
    await harness.deliver(
        .localRead(
            notes: state.notes, windows: state.windows, sources: state.sources, moss: moss, at: TodayFixtures.at(clock),
            today: CivilDay(year: 2026, month: 11, day: 19),
            zone: TodayFixtures.zone.identifier))
    await harness.deliver(.windowsRead(state.windows, requests: state.requests, stale: []))
    await harness.deliver(.contactsRead(Array(state.contacts.values), asked: []))
    await harness.deliver(.permission(.on))
    harness.clearTrace()
}

private func writes(_ harness: ControllerHarness<TodayApp>) -> [LocalWrite] {
    harness.effects.compactMap { effect -> LocalWrite? in
        if case let .records(.enqueue(write)) = effect { return write }
        return nil
    }
}

/// Every value of one type anywhere inside another, by reflection.
private func collect<T>(_ type: T.Type, in value: Any, into out: inout [T]) {
    if let found = value as? T {
        out.append(found)
        return
    }
    for child in Mirror(reflecting: value).children { collect(type, in: child.value, into: &out) }
}

@Suite("The one control for a choice", .timeLimit(.minutes(10)))
struct OptionListTests {
    /// Every option list of every scene, and of every page each scene names.
    static var lists: [(String, OptionList)] {
        var out: [(String, OptionList)] = []
        for fixture in TodayFixtures.all {
            var found: [OptionList] = []
            collect(OptionList.self, in: fixture.app.pane, into: &found)
            for route in fixture.routes + [.plan, .priorities, .projects, .suggested] { collect(OptionList.self, in: fixture.app.page(route), into: &found) }
            out += found.map { (fixture.name, $0) }
        }
        return out
    }

    @Test func atMostOneOptionOfARoundListIsSelectedAndNoneOffersUrgent() {
        let lists = Self.lists
        #expect(lists.count > 200)
        for (name, list) in lists {
            if list.mark == .round { #expect(list.rows.filter { $0.selected }.count <= 1, "\(name)") }
            #expect(!list.rows.contains { $0.name.lowercased() == "urgent" || $0.id == "urgent" }, "\(name)")
            #expect(Set(list.rows.map(\.id)).count == list.rows.count, "\(name)")
        }
    }

    @Test func nothingThatSendsIsSelectedInAdvanceAndASquareRowIsNeverSuggested() {
        for (name, list) in Self.lists where list.mark == .square {
            #expect(!list.rows.contains { $0.quote != nil && $0.selected }, "\(name)")
        }
    }

    @Test func whereATapTakesEffectAtOnceNothingIsSelectedThatWasNotChosen() throws {
        // A flag, on a task the assistant has a suggestion for: the pill, and the owner's own flag filled.
        guard case let .priorities(page) = TodayFixtures.present(TodayFixtures.state(at: "08:30"), at: "08:30").page(.priorities) else { return }
        let suggested = try #require(page.suggested.first)
        #expect(suggested.flag.options.selected == nil && suggested.flag.options.rows.first { $0.suggested }?.id == "high")
        // On the suggested tasks' page, under one Save for every row, nothing is selected for the owner.
        let morning = TodayFixtures.present(TodayFixtures.state(at: "08:30"), at: "08:30")
        guard case let .suggested(answers) = morning.page(.suggested) else { return }
        #expect(answers.items.count == 13 && answers.items.allSatisfy { $0.options.selected == nil })
        // Alone, above a Save of its own, neither: every answer there closes it, and what the assistant would keep
        // needs none.
        func alone(_ id: String) throws -> SuggestedItem {
            guard case let .task(page) = morning.page(.task(id)) else { throw CancellationError() }
            return try #require(page.suggestion)
        }
        #expect(try alone("p-kenji").options.selected == nil && !alone("p-kenji").options.rows.contains { $0.suggested || $0.id == "task" })
        #expect(try alone("p-origin").options.selected == nil && alone("p-origin").doubt != nil)
        for id in ["p-casey", "o-farid", "o-maya"] {
            #expect(try alone(id).options.selected == nil && alone(id).options.rows.contains { $0.suggested })
        }
    }
}

@Suite("Where a task came from")
struct SourceTests {
    private static let slack = "providers.substrate.reamde.dev/slack/message"
    private static let mail = "providers.substrate.reamde.dev/google/gmailmessage"

    @Test func aRecordsPageIsTheAddressItNamesForItself() {
        let message = Record(id: "m1", kind: Self.slack, properties: ["permalink": "https://example.slack.com/archives/C01/p170"])
        #expect(SourcePages.page(of: message) == SourcePage(name: "Slack", url: "https://example.slack.com/archives/C01/p170"))
        // GitHub's `url` is its API's: the page is `htmlUrl`.
        let pull = Record(
            id: "p1", kind: "providers.substrate.reamde.dev/github/pullrequest",
            properties: ["url": "https://api.github.com/repos/example/app/pulls/7", "htmlUrl": "https://github.com/example/app/pull/7"])
        #expect(SourcePages.page(of: pull) == SourcePage(name: "GitHub", url: "https://github.com/example/app/pull/7"))
        // An API's address alone is no page, and neither is what is not a web address.
        let bare = Record(id: "p2", kind: "providers.substrate.reamde.dev/github/pullrequest", properties: ["url": "https://api.github.com/x"])
        #expect(SourcePages.page(of: bare) == nil)
        #expect(SourcePages.page(of: Record(id: "x", kind: Self.slack, properties: ["permalink": "slack://channel?id=C01"])) == nil)
        #expect(SourcePages.page(of: Record(id: "b1", kind: "providers.substrate.reamde.dev/beeper/message", properties: ["text": "hello"])) == nil)
        let issue = Record(id: "i1", kind: "providers.substrate.reamde.dev/linear/issue", properties: ["url": "https://linear.app/example/issue/OPS-1/x"])
        #expect(SourcePages.page(of: issue)?.name == "Linear")
        let transcript = Record(id: "t1", kind: "example.dev/capture/transcript", properties: ["externalUrl": "https://docs.google.com/document/d/abc"])
        #expect(SourcePages.page(of: transcript)?.name == "Google Docs")
        let event = Record(
            id: "e1", kind: "providers.substrate.reamde.dev/google/calendarevent", properties: ["htmlLink": "https://www.google.com/calendar/event?eid=abc"])
        #expect(SourcePages.page(of: event)?.name == "Google Calendar")
        // A place with no name of its own is called by its host.
        #expect(SourcePages.name(of: URL(string: "https://www.example.org/a/b")!) == "example.org")
    }

    @Test func aMailsPageIsComposedFromItsThreadAndItsAccount() {
        let thread = "providers.substrate.reamde.dev/google/gmailthread/t1"
        let account = "providers.substrate.reamde.dev/google/account/a1"
        let message = Record(
            id: "g1", kind: Self.mail, properties: ["messageId": "18c2aaaa", "thread": ["ref": .string(thread)], "account": ["ref": .string(account)]])
        #expect(SourcePages.related(message) == [thread, account])
        let related: [String: Record] = [
            thread: Record(id: "t1", kind: "providers.substrate.reamde.dev/google/gmailthread", properties: ["threadId": "18c2f0a1"]),
            account: Record(id: "a1", kind: "providers.substrate.reamde.dev/google/account", properties: ["email": "owner+work@example.com"]),
        ]
        #expect(
            SourcePages.page(of: message, with: related)
                == SourcePage(name: "Gmail", url: "https://mail.google.com/mail/u/owner%2Bwork@example.com/#all/18c2f0a1"))
        // Without the thread the message's own id opens its conversation.
        #expect(SourcePages.page(of: message, with: [account: related[account]!])?.url.hasSuffix("#all/18c2aaaa") == true)
        // Without the account's address the link would open in another account and find nothing: there is none.
        #expect(SourcePages.page(of: message, with: [thread: related[thread]!]) == nil)
    }

    @Test func aRecordOpensInTheServersConsole() {
        let server = URL(string: "https://substrate.example.com/")
        #expect(
            SourcePages.console(server, path: "\(Self.slack)/m 1")
                == "https://substrate.example.com/data/providers.substrate.reamde.dev/slack/message/m%201")
        #expect(SourcePages.console(nil, path: "\(Self.slack)/m1") == nil)
        #expect(SourcePages.console(server, path: "not a path") == nil)
    }

    @Test func aTaskMadeFromARecordHasItsLinks() {
        // On its page a suggestion has its page at the source, then the record itself. One made from a chat message
        // has them once, under the quoted ask of its reply, and not a second time among its own.
        guard case let .task(heard) = page("08:30", .task("p-kenji")), let item = heard.suggestion else { return #expect(Bool(false)) }
        let links = item.reply?.ask.links ?? []
        #expect(links.map(\.title) == ["Slack", "Record"] && links.map(\.label) == ["Open in Slack", "Open the record in Substrate"])
        #expect(links.count == 2 && links.last?.url == "https://substrate.example.com/data/\(TodayFixtures.origin("p-kenji"))" && item.links.isEmpty)
        // One whose record names no page has the record alone, and one made from nothing has no link.
        guard case let .task(bare) = page("08:30", .task("p-marco")) else { return #expect(Bool(false)) }
        #expect(bare.suggestion?.reply?.ask.links.map(\.title) == ["Record"] && bare.suggestion?.links.isEmpty == true)
        guard case let .task(typed) = page("11:30", .task("t-pharmacy")) else { return #expect(Bool(false)) }
        #expect(typed.card.links.isEmpty)
        // Made a task, it keeps them, and its title ends with the tick that finishes it.
        let opened = TodayFixtures.state(at: "11:30") { state in
            state.linked.records[RecordFold.key(TodayKinds.task, "p-ticket")]?.properties["status"] = "open"
        }
        guard case let .task(open) = TodayFixtures.present(opened, at: "11:30").page(.task("p-ticket")) else { return #expect(Bool(false)) }
        #expect(open.card.links.map(\.title) == ["Linear", "Record"] && open.tick?.command == .done("p-ticket"))
    }

    @Test func pagesAreReadABatchAtATimeAndKept() async {
        // This test delivers the cache and each batch completion explicitly.
        let harness = ControllerHarness(TodayFixtures.app, performsEffects: false)
        var state = TodayFixtures.state(at: "08:30")
        let known = state.sources
        state.sources = [:]
        await harness.deliver(.discovered(TodayFixtures.discovery))
        await harness.deliver(.records(.linked(LinkSnapshot(phase: .signedIn, server: TodayFixtures.server, online: true))))
        await harness.deliver(.records(.loaded(Array(state.linked.records.values), cursor: nil, queue: [])))
        // Nothing is asked before the device's own notes are read: what it kept comes first.
        #expect(!harness.effects.contains { if case .readSources = $0 { true } else { false } })
        let kept = Dictionary(uniqueKeysWithValues: known.sorted { $0.key < $1.key }.prefix(3).map { ($0.key, $0.value) })
        await harness.deliver(
            .localRead(
                notes: nil, windows: nil, sources: kept, moss: nil, at: TodayFixtures.at("08:30"), today: CivilDay(year: 2026, month: 11, day: 19),
                zone: "UTC"))
        guard case let .readSources(first)? = harness.effects.last(where: { if case .readSources = $0 { true } else { false } }) else {
            return #expect(Bool(false))
        }
        #expect(first.count == 8 && first == first.sorted() && Set(first).isDisjoint(with: kept.keys))
        // The batch answers: what was found is kept, and the next batch is what is still missing.
        let found = Dictionary(uniqueKeysWithValues: first.dropLast(2).map { ($0, SourcePage(name: "Slack", url: "https://example.slack.com/x")) })
        await harness.deliver(.sourcesRead(found, none: [first[6]], failed: [first[7]]))
        #expect(harness.effects.contains { if case let .saveSources(saved) = $0 { saved.count == kept.count + found.count } else { false } })
        guard case let .readSources(second)? = harness.effects.last(where: { if case .readSources = $0 { true } else { false } }) else {
            return #expect(Bool(false))
        }
        #expect(Set(second).isDisjoint(with: first) && !second.isEmpty)
        // What failed is asked again when the app comes back; what names no page is not.
        await harness.deliver(.sourcesRead([:], none: second, failed: []))
        var asked: Set<String> = []
        while case let .readSources(batch)? = harness.effects.last(where: { if case .readSources = $0 { true } else { false } }), !asked.isSuperset(of: batch) {
            asked.formUnion(batch)
            await harness.deliver(.sourcesRead([:], none: batch, failed: []))
        }
        #expect(!asked.contains(first[7]) && !asked.contains(first[6]))
        harness.clearTrace()
        await harness.deliver(.records(.foregrounded))
        #expect(harness.effects.contains(.readSources([first[7]])))
    }
}

@Suite("What a line was written from", .timeLimit(.minutes(10)))
struct DigestSourceTests {
    private static let p = "providers.substrate.reamde.dev"

    private func project(_ clock: String, _ id: String, edit: (inout TodayApp.State) -> Void = { _ in }) throws -> ProjectPage {
        guard case let .project(project) = page(clock, .project(id), edit: edit) else { throw Missing() }
        return project
    }

    private struct Missing: Error {}

    /// What happened on a project, a line each: its day where it says one, its time, and what its link is called.
    private func outline(_ page: ProjectPage) -> [String] {
        page.timeline.map { ([$0.day, $0.time] + $0.links.map(\.title)).compactMap { $0 }.joined(separator: " | ") }
    }

    @Test func whatHappenedOnAProjectIsInOneOrderByTimeAndEachDaySaysItsDateOnce() throws {
        let page = try project("13:00", "extapi")
        // One line on the page says there is something, with the day of the newest.
        #expect(page.happened == "What happened, Thu 19 Nov")
        // The newest first, whatever each line was written from. The first line of each day says the day, as a
        // real date, and a line written from a record has one link, named for where that is.
        #expect(
            outline(page) == [
                "Thu 19 Nov | 12:10", "12:05", "12:02 | Slack, #api-reliability", "04:05 | Slack, #api-reliability", "03:47 | Slack, #api-alerts",
                "03:12 | Slack, #api-alerts", "02:50 | GitHub", "Wed 18 Nov | 16:40 | Gmail", "11:05 | GitHub", "09:30 | Slack, #api-reliability",
                "Tue 17 Nov | 15:20 | Google Calendar", "10:10 | Linear",
            ])
        let security = try project("13:00", "security")
        #expect(outline(security).prefix(4) == ["Thu 19 Nov | 11:12 | Slack, direct message", "10:05", "09:34 | Linear", "09:20"])
        // A time is a clock time, never a day; no day is named from today; nothing joins facts with a middot; every id is one line's.
        #expect(page.timeline.allSatisfy { $0.time.count == 5 && $0.time.dropFirst(2).first == ":" && $0.time.allSatisfy { $0.isNumber || $0 == ":" } })
        let words = page.timeline.compactMap(\.day) + page.timeline.flatMap(\.links).map(\.title) + [page.happened ?? ""]
        #expect(!words.contains { $0.contains("\u{B7}") || $0.contains("Today") || $0.contains("Overnight") || $0.contains("Yesterday") })
        #expect(Set(page.timeline.map(\.id)).count == page.timeline.count)
        // What you finished was written from no record: no link under it.
        #expect(page.timeline.prefix(2).allSatisfy { $0.who == "You" && $0.links.isEmpty })
        // A meeting ahead has not happened: it is no line here, whatever its dossier ties to the project.
        let euai = try project("11:30", "euai")
        #expect(euai.timeline.map(\.time) == ["05:30"] && euai.timeline.allSatisfy { $0.opens == nil })
        // A project nothing happened on says nothing of it.
        let bastion = try project("11:30", "bastion")
        #expect(bastion.happened == nil && bastion.timeline.isEmpty)
    }

    @Test func aProjectsMeetingsTodayAreOneLineOfItsPage() throws {
        // The 19:30 call's dossier ties a task of the project to it: one line says so, and opens in place to the
        // meeting, which opens its own page.
        let euai = try project("11:30", "euai")
        #expect(euai.meetings == "1 meeting today" && euai.coming.map(\.id) == ["euai"])
        #expect(euai.coming.first?.line == "19:30 to 20:00" && euai.coming.first?.opens == .meeting("euai"))
        #expect(euai.coming.first?.title == "EU AI Act, Sprout, checkpoints")
        // While it is on it says so, and once it is over the line is gone. The day finishes the task at 16:52, and a
        // finished task ties no meeting to its project: here it is still open at the call.
        let open: (inout TodayApp.State) -> Void = { state in
            let key = RecordFold.key(TodayKinds.task, "p-dataplatform")
            state.linked.records[key]?.properties["status"] = "open"
            state.linked.records[key]?.properties["completedAt"] = nil
        }
        #expect(try project("19:45", "euai", edit: open).coming.first?.line == "19:30 to 20:00, on now")
        let over = try project("20:05", "euai", edit: open)
        #expect(over.meetings == nil && over.coming.isEmpty)
        #expect(try project("19:45", "euai").meetings == nil, "the task it was tied by is done")
        // Who is in a meeting ties no project to it: Henrik's has no dossier, and his proposal's project no meeting.
        let bastion = try project("11:30", "bastion")
        #expect(bastion.meetings == nil && bastion.coming.isEmpty)
        // Two are said as two, in the order they start: the 1:1 with Tomas is tied to a task that is put on the project.
        let two = try project("11:30", "euai") { state in
            state.linked.records[RecordFold.key(TodayKinds.task, "p-tomas")]?.properties["list"] = .string("\(TodayKinds.list)/euai")
        }
        #expect(two.meetings == "2 meetings today" && two.coming.map(\.id) == ["tomas", "euai"])
    }

    @Test func aLineWrittenFromNoRecordHasNoLink() throws {
        let security = try project("08:00", "security")
        #expect(outline(security) == ["Thu 19 Nov | 02:03 | Slack, #security-ops", "Wed 18 Nov | 17:25 | Slack, #security-ops"])
        // A digest whose items name nothing: lines with their day and time, and no link.
        let bare = try project("11:30", "ghorgs") { state in
            state.linked.records[RecordFold.key(TodayKinds.digest, "ghorgs")] = TodayFixtures.digest(
                "ghorgs", line: "The audit of the old organisations began.",
                [("06:23", "The audit of the old organisations began.", nil), ("10:40", "Two empty organisations were found.", nil)])
        }
        #expect(outline(bare) == ["Thu 19 Nov | 10:40", "06:23"] && bare.timeline.allSatisfy { $0.links.isEmpty })
    }

    @Test func everyDayOfWhatHappenedIsARealDateWheneverTheOwnerLastLooked() throws {
        func days(nightFrom: Date, _ items: [(Int, String)]) throws -> [String] {
            // A project with no task of its own, so every line is the digest's.
            let page = try project("11:30", "ghorgs") { state in
                state.notes?.nightFrom = nightFrom
                state.linked.records[RecordFold.key(TodayKinds.digest, "ghorgs")] = TodayFixtures.digest(
                    "ghorgs", line: "A line.", [], before: items.map { ($0.0, $0.1, "It happened at \($0.1).", nil) })
            }
            return outline(page)
        }
        // A day is the calendar's, by its date: what came in overnight is the day it came in on.
        let late = try days(nightFrom: TodayFixtures.at("01:57"), [(0, "09:00"), (0, "03:00"), (0, "00:30"), (1, "23:30"), (1, "08:00")])
        #expect(late == ["Thu 19 Nov | 09:00", "03:00", "00:30", "Wed 18 Nov | 23:30", "08:00"])
        // When the owner last looked changes nothing of it.
        let away = try days(nightFrom: TodayFixtures.at("09:00", day: -4), [(0, "03:00"), (1, "20:00"), (1, "10:00"), (2, "10:00"), (4, "10:00")])
        #expect(away == ["Thu 19 Nov | 03:00", "Wed 18 Nov | 20:00", "10:00", "Tue 17 Nov | 10:00", "Sun 15 Nov | 10:00"])
    }

    @Test func aLineHasItsRecordAtOnceAndItsSourceOnceThatIsRead() throws {
        let read = try project("13:00", "extapi")
        let note = try #require(read.timeline.first { $0.time == "04:05" })
        // One link: its page at the source, named for where that is and told aloud in full.
        #expect(note.links.map(\.title) == ["Slack, #api-reliability"] && note.links.map(\.label) == ["Open in Slack"])
        #expect(note.links[0].url.hasPrefix("https://example.slack.com/archives/C0RELIAB/p"))
        let mail = try #require(read.timeline.first { $0.time == "16:40" })
        #expect(mail.links.first?.url == "https://mail.google.com/mail/u/owner@example.com/#all/18c2f0a1b2c30001")
        // Before anything is read: the record alone.
        let unread = try project("13:00", "extapi") { $0.sources = [:] }
        #expect(unread.timeline.filter { $0.who == nil }.allSatisfy { $0.links.map(\.title) == ["Record"] })
        #expect(unread.timeline.first { $0.time == "04:05" }?.links.first?.url == "https://substrate.example.com/data/\(Self.p)/slack/message/m-note")
        // A document's kind says no one place: its address does, once read.
        let doc = try project("08:00", "euai")
        #expect(outline(doc) == ["Thu 19 Nov | 05:30 | Google Docs"])
        let unreadDoc = try project("08:00", "euai") { $0.sources = [:] }
        #expect(outline(unreadDoc) == ["Thu 19 Nov | 05:30 | Record"])
    }

    @Test func anUpdateSaysWhereItCameFromAndLinksToIt() throws {
        let items = Dictionary(uniqueKeysWithValues: (pane("11:30").updates?.rows ?? []).flatMap(\.items).map { ($0.text, $0) })
        let kenji = try #require(items["Kenji replied: the VMs can stay stopped until Monday."])
        // The line says its place in words, so the button under it does not say it again.
        #expect(kenji.source == "Slack, direct message." && kenji.links.map(\.title) == ["Slack", "Record"])
        #expect(kenji.links.first?.label == "Open in Slack")
        #expect(items["Ned closed nine of the 26 noisy alert tickets."]?.source == "Linear.")
        #expect(items["Ned closed nine of the 26 noisy alert tickets."]?.links.first?.url == "https://linear.app/example/issue/OPS-2038")
        #expect(items["Callum accepted Friday at 16:30. The 17:20 slot is free."]?.source == "Google Calendar.")
        #expect(items["Grant's CV was updated before tonight's interview."]?.source == "Gmail.")
        // A chat with no page anywhere: no place is said, and the record is its one link.
        guard case let .updates(evening) = page("18:00", .updates) else { return #expect(Bool(false)) }
        let moved = try #require(evening.rows.flatMap(\.items).first { $0.text == "The Product Review moved to next Thursday." })
        #expect(moved.source == nil && moved.links.map(\.title) == ["Record"])
        // What is marked urgent and waits keeps what it says, and is written from no record.
        let afternoon = (pane("16:35").updates?.rows ?? []).flatMap(\.items)
        let urgent = try #require(afternoon.first { $0.pill == .urgent })
        #expect(urgent.source?.hasPrefix("Moss thinks it can wait.") == true && urgent.links.isEmpty)
        // A channel is said by its name, and a group message by what it is.
        #expect(afternoon.first { $0.text.hasPrefix("Marcus thanked you") }?.source == "Slack, #lantern-dev.")
    }

    @Test func whatCameInBeforeTheFirstLookLinksToWhatItWasWrittenFrom() throws {
        guard case let .updates(page) = page("07:05", .updates) else { return #expect(Bool(false)) }
        let api = try #require(page.rows.first { $0.id == "extapi" })
        // The newest first, the first being the one the closed row shows: three are listed, and one is earlier.
        #expect(api.items.map(\.time) == ["04:05", "03:47", "03:12"] && api.earlier.map(\.time) == ["02:50"] && api.earlierLine == "1 earlier")
        #expect(api.when == "04:05" && api.end == .count("4 new"))
        #expect(
            (api.items + api.earlier).map { $0.links.map(\.title) } == [
                ["Slack", "Record"], ["Slack", "Record"], ["Slack", "Record"], ["GitHub", "Record"],
            ])
        let unfiled = try #require(page.rows.first { $0.name == "On no project" })
        #expect(unfiled.items.first?.links.map(\.title) == ["Slack", "Record"])
    }

    @Test func aSlackMessageSaysItsChannel() throws {
        let records = Dictionary(uniqueKeysWithValues: TodayFixtures.written.map { ("\($0.kind)/\($0.id)", $0) })
        func record(_ path: String) throws -> Record { try #require(records[path]) }
        // A message in a channel is read with its conversation, which holds the name.
        let note = try record(TodayFixtures.said("m-note"))
        let channel = "\(Self.p)/slack/conversation/c0reliab"
        #expect(SourcePages.related(note) == [channel])
        #expect(SourcePages.page(of: note, with: [channel: try record(channel)])?.group == "#api-reliability")
        // Without it the page is still the message's, with no channel said.
        #expect(SourcePages.page(of: note)?.group == nil && SourcePages.page(of: note)?.name == "Slack")
        // A direct message says so itself, and needs no second read; one whose type is not said is read with its conversation.
        let reply = try record(TodayFixtures.said("m-kenji-reply"))
        #expect(SourcePages.related(reply).isEmpty && SourcePages.page(of: reply)?.group == "Direct message")
        var untyped = reply
        untyped.properties["channelType"] = nil
        let direct = "\(Self.p)/slack/conversation/d0kenji"
        #expect(SourcePages.related(untyped) == [direct])
        #expect(SourcePages.page(of: untyped, with: [direct: try record(direct)])?.group == "Direct message")
        // A group message is not called by the name Slack makes up for it.
        let leo = try record(TodayFixtures.said("m-leo"))
        let group = "\(Self.p)/slack/conversation/g0leads"
        #expect(SourcePages.page(of: leo, with: [group: try record(group)])?.group == "Group message")
        // A conversation with no name gets none, and no other kind has one.
        let nameless = Record(id: "c9", kind: "\(Self.p)/slack/conversation", properties: ["isChannel": true])
        var stray = note
        stray.properties["channel"] = .string("\(Self.p)/slack/conversation/c9")
        #expect(SourcePages.page(of: stray, with: ["\(Self.p)/slack/conversation/c9": nameless])?.group == nil)
        #expect(TodayFixtures.writtenPages.filter { !$0.key.contains("/slack/") }.values.allSatisfy { $0.group == nil })
        // The label a line says: the place, then the channel; never a middot.
        #expect(
            SourcePages.label(for: TodayFixtures.said("m-note"), page: TodayFixtures.writtenPages[TodayFixtures.said("m-note")]) == "Slack, #api-reliability")
        #expect(SourcePages.label(for: TodayFixtures.said("m-leo"), page: TodayFixtures.writtenPages[TodayFixtures.said("m-leo")]) == "Slack, group message")
        #expect(SourcePages.label(for: TodayFixtures.said("m-note"), page: nil) == "Slack" && SourcePages.label(for: nil, page: nil) == nil)
        // The place from the kind alone.
        #expect(
            SourcePages.place(ofKind: "\(Self.p)/google/gmailthread") == "Gmail"
                && SourcePages.place(ofKind: "\(Self.p)/google/calendarevent") == "Google Calendar")
        #expect(SourcePages.place(ofKind: "\(Self.p)/linear/issue") == "Linear" && SourcePages.place(ofKind: "\(Self.p)/github/pullrequest") == "GitHub")
        #expect(SourcePages.place(ofKind: "\(Self.p)/google/drivefile") == nil && SourcePages.place(ofKind: "\(Self.p)/beeper/message") == nil)
        // What an earlier build kept names no channel, and still reads.
        let kept = try JSONDecoder().decode([String: SourcePage].self, from: Data(#"{"a/b/c/1":{"name":"Slack","url":"https://example.slack.com/x"}}"#.utf8))
        #expect(kept["a/b/c/1"] == SourcePage(name: "Slack", url: "https://example.slack.com/x"))
    }

    @Test func aBatchReadsEachChannelOnceAndAMessageKeepsItsPageWithoutIt() async throws {
        let stub = StubTransport()
        let records = Dictionary(uniqueKeysWithValues: TodayFixtures.written.map { ("\($0.kind)/\($0.id)", $0) })
        func serve(_ path: String) throws {
            stub.on("GET", "/api/v1/" + path, json: String(decoding: try JSONEncoder().encode(try #require(records[path])), as: UTF8.self))
        }
        let alerts = "\(Self.p)/slack/conversation/c0alerts"
        let reliability = "\(Self.p)/slack/conversation/c0reliab"
        let asked = [
            TodayFixtures.said("m-alert"), TodayFixtures.said("m-rollback"), TodayFixtures.said("m-note"), TodayFixtures.said("m-kenji-reply"),
            TodayFixtures.mail("g-vendors"), TodayFixtures.chat("b-product-review"), TodayFixtures.said("m-gone"),
        ]
        for path in asked.dropLast() + [alerts, "\(Self.p)/google/gmailthread/18c2f0a1b2c30001", "\(Self.p)/google/account/owner"] { try serve(path) }
        // One channel the app may not read.
        stub.on("GET", "/api/v1/" + reliability, status: 403, json: #"{"error":{"code":"forbidden","message":"not allowed"}}"#)
        let client = SubstrateClient(server: try #require(TodayFixtures.server), token: "t", transport: stub)
        let read = await TodayReads.sources(client, asked)
        // Two messages of one channel: its conversation is read once, and both say it.
        #expect(read.found[TodayFixtures.said("m-alert")]?.group == "#api-alerts" && read.found[TodayFixtures.said("m-rollback")]?.group == "#api-alerts")
        #expect(stub.sent("GET", "/api/v1/" + alerts).count == 1)
        // A channel that may not be read leaves the message its page, with no channel said.
        let note = try #require(read.found[TodayFixtures.said("m-note")])
        #expect(note.name == "Slack" && note.group == nil)
        // A direct message says what it is, and its conversation is not read.
        #expect(read.found[TodayFixtures.said("m-kenji-reply")]?.group == "Direct message")
        #expect(stub.sent("GET", "/api/v1/\(Self.p)/slack/conversation/d0kenji").isEmpty)
        // A mail is still composed from its thread and account; a chat with no address and a record that is gone name no page.
        #expect(read.found[TodayFixtures.mail("g-vendors")]?.url == "https://mail.google.com/mail/u/owner@example.com/#all/18c2f0a1b2c30001")
        #expect(Set(read.none) == [TodayFixtures.chat("b-product-review"), TodayFixtures.said("m-gone")] && read.failed.isEmpty)
    }

    @Test func aMessagesPageIsReadWithWhoWroteItAndWhetherThatIsTheOwner() async throws {
        let stub = StubTransport()
        func serve(_ record: Record) throws {
            stub.on("GET", "/api/v1/\(record.kind)/\(record.id)", json: String(decoding: try JSONEncoder().encode(record), as: UTF8.self))
        }
        let account = Record(id: "acme", kind: "\(Self.p)/slack/account", properties: ["user": .string("\(Self.p)/slack/user/u-me")], version: 1)
        let lena = Record(id: "u-lena", kind: "\(Self.p)/slack/user", properties: ["name": "lena.f", "profile": ["realName": "Lena Fischer"]], version: 1)
        let me = Record(id: "u-me", kind: "\(Self.p)/slack/user", properties: ["realName": "Robin Vale"], version: 1)
        func message(_ id: String, by user: String) -> Record {
            Record(
                id: id, kind: TodayFixtures.messageKind,
                properties: [
                    "permalink": .string("https://example.slack.com/archives/D0LENA/p\(id.count)"), "channelType": "im",
                    "account": .string("\(Self.p)/slack/account/acme"), "user": .string("\(Self.p)/slack/user/\(user)"),
                ], version: 1)
        }
        let records = [account, lena, me, message("m-ask", by: "u-lena"), message("m-again", by: "u-lena"), message("m-promise", by: "u-me")]
        for record in records { try serve(record) }
        // One person's record the app may not read: their message keeps its page, with nobody named.
        let hidden = Record(
            id: "m-hidden", kind: TodayFixtures.messageKind,
            properties: [
                "permalink": "https://example.slack.com/archives/D0LENA/p9", "channelType": "im", "account": .string("\(Self.p)/slack/account/acme"),
                "user": .string("\(Self.p)/slack/user/u-gone"),
            ], version: 1)
        try serve(hidden)
        stub.on("GET", "/api/v1/\(Self.p)/slack/user/u-gone", status: 403, json: #"{"error":{"code":"forbidden","message":"not allowed"}}"#)
        let client = SubstrateClient(server: try #require(TodayFixtures.server), token: "t", transport: stub)
        let asked = ["m-ask", "m-again", "m-promise", "m-hidden"].map(TodayFixtures.said)
        let read = await TodayReads.sources(client, asked)
        // Another person's message: their name, and not the owner's. The owner's own: the account's person wrote it.
        let ask = try #require(read.found[TodayFixtures.said("m-ask")])
        #expect(ask.author == "Lena Fischer" && ask.mine == false && ask.group == "Direct message")
        let promise = try #require(read.found[TodayFixtures.said("m-promise")])
        #expect(promise.author == "Robin Vale" && promise.mine == true)
        // Each person and the account are read once for the batch, however many messages name them.
        #expect(stub.sent("GET", "/api/v1/\(Self.p)/slack/user/u-lena").count == 1 && stub.sent("GET", "/api/v1/\(Self.p)/slack/account/acme").count == 1)
        let unnamed = try #require(read.found[TodayFixtures.said("m-hidden")])
        #expect(unnamed.author == nil && unnamed.mine == false && read.failed.isEmpty && read.none.isEmpty)
    }

    @Test func thePageOfWhatACheckQuotedFromIsReadWhereItIsAnotherRecordThanTheTasksOrigin() async {
        // The check of an open task quoted a later message of its thread, and one of a finished task another. A
        // third check quoted the message that settles its task, which is not what was asked.
        let quoted = TodayFixtures.said("m-quoted-elsewhere")
        let done = TodayFixtures.said("m-quoted-of-a-done-task")
        let settling = TodayFixtures.said("m-that-settles")
        let harness = await signedIn("11:30") { state in
            state.linked.records[RecordFold.key(TodayKinds.advice, "p-vendor")] = TodayFixtures.advice(
                "p-vendor", "task", "It was asked for.", check: ["verdict": "show", "quote": "Can you check the vendor claims?", "quoteFrom": .string(quoted)],
                open: true)
            state.linked.records[RecordFold.key(TodayKinds.advice, "p-kenji")] = TodayFixtures.advice(
                "p-kenji", "task", "It was said.", check: ["verdict": "show", "quote": "I will catch Kenji", "quoteFrom": .string(done)])
            state.linked.records[RecordFold.key(TodayKinds.advice, "p-marcus")] = TodayFixtures.advice(
                "p-marcus", "done", "A later message shows it done.",
                check: ["verdict": "settled", "quote": "Thanks, got the list.", "quoteFrom": .string(settling)], open: true)
        }
        let open = await harness.state.linked.records[RecordFold.key(TodayFixtures.taskKind, "p-marcus")]?["status"]?.text
        #expect(open == "open" || open == "proposed")
        let asked = await drain(harness).flatMap { $0 }
        // Its author says whose words the quotation holds: it is read as an origin is. A finished task's is not, and
        // neither is a message quoted for settling a task: no line says who wrote that.
        #expect(asked.contains(quoted) && !asked.contains(done) && !asked.contains(settling) && Set(asked).count == asked.count)
    }

    /// The root signed in at a moment of the invented day, with no page read yet and every effect held.
    private func signedIn(_ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) async -> ControllerHarness<TodayApp> {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment(clock), performsEffects: false)
        let state = TodayFixtures.state(at: clock, edit: edit)
        await harness.deliver(.discovered(TodayFixtures.discovery))
        await harness.deliver(.records(.linked(LinkSnapshot(phase: .signedIn, server: TodayFixtures.server, online: true))))
        await harness.deliver(.records(.loaded(Array(state.linked.records.values), cursor: nil, queue: [])))
        await harness.deliver(
            .localRead(
                notes: state.notes, windows: state.windows, sources: nil, moss: nil, at: TodayFixtures.at(clock),
                today: CivilDay(year: 2026, month: 11, day: 19), zone: TodayFixtures.zone.identifier))
        return harness
    }

    /// What the invented day's tasks were made from.
    private static var origins: Set<String> {
        Set(TodayFixtures.state(at: "08:30").linked.records.values.compactMap { $0.kind == TodayKinds.task ? $0["origin"]?.referencePath : nil })
    }

    /// The batch being asked for now.
    private func asking(_ harness: ControllerHarness<TodayApp>) async -> [String] { await harness.state.sourcesAsking }

    /// Answers every batch as naming no page until `stop` holds of one, which is left unanswered, or none is asked.
    private func drain(_ harness: ControllerHarness<TodayApp>, until stop: ([String]) -> Bool = { _ in false }) async -> [[String]] {
        var batches: [[String]] = []
        while batches.count < 40 {
            let batch = await asking(harness)
            guard !batch.isEmpty, !stop(batch) else { break }
            batches.append(batch)
            await harness.deliver(.sourcesRead([:], none: batch, failed: []))
        }
        return batches
    }

    @Test func whatTheDayDrawsIsReadAfterTheTasksOriginsAndNoMore() async {
        let harness = await signedIn("08:30")
        let batches = await drain(harness)
        let asked = batches.flatMap { $0 }
        #expect(batches.allSatisfy { $0.count <= 8 } && Set(asked).count == asked.count)
        // The tasks' origins come first, all of them.
        let origins = asked.prefix { Self.origins.contains($0) }
        #expect(origins.count == 13 && Self.origins.count == 13)
        // Then what the dossiers link and the advice rests on, where the record names no page in them: a document
        // of notes, and two direct messages. A link that holds its own address, and one to a task, are not read.
        let cited = Array(asked.dropFirst(origins.count).prefix(3))
        #expect(cited == [TodayFixtures.file("f-checkpoint"), TodayFixtures.said("m-rename"), TodayFixtures.said("m-tomas-slot")])
        #expect(!asked.contains(TodayFixtures.said("m-euai-setup")))
        // Then what Updates draws: every item since the owner stopped the day before, the newest first.
        let drawn = Array(asked.dropFirst(origins.count + cited.count))
        #expect(drawn.first == TodayFixtures.said("m-cause") && drawn.last == TodayFixtures.said("m-vigil"))
        #expect(drawn.contains(TodayFixtures.mail("g-grant")) && drawn.contains(TodayFixtures.file("f-custody")) && drawn.count == 21)
        // Nothing older is read up front: it is on a project's page alone.
        for older in [TodayFixtures.mail("g-vendors"), TodayFixtures.pull("pr-4402"), TodayFixtures.said("m-claims"), TodayFixtures.said("m-patch")] {
            #expect(!asked.contains(older))
        }
        // And no record beside them: a channel is read with its message, not as a page of its own.
        #expect(!asked.contains { $0.contains("/slack/conversation/") })
    }

    @Test func aProjectsTimelineIsReadOnceItsPageIsOpened() async {
        let harness = await signedIn("08:30")
        _ = await drain(harness)
        #expect(await asking(harness) == [])
        // The page appears: what its older lines were written from is asked for, the newest first.
        await harness.send(.opened(.project("extapi")))
        #expect(await harness.state.projectsOpened == ["extapi"])
        let batch = await asking(harness)
        #expect(
            batch == [
                TodayFixtures.mail("g-vendors"), TodayFixtures.pull("pr-4402"), TodayFixtures.said("m-claims"), TodayFixtures.invite("e-review"),
                TodayFixtures.issue("ops-1987"),
            ])
        #expect(harness.effects.contains(.readSources(batch)))
        // It answers: the links are on the lines, and the page is not asked for again when opened again.
        let pages = TodayFixtures.writtenPages
        await harness.deliver(.sourcesRead(pages.filter { batch.contains($0.key) }, none: [], failed: []))
        guard case let .project(page) = await harness.presentation.page(.project("extapi")) else { return #expect(Bool(false)) }
        let yesterday = page.timeline.filter { ["16:40", "11:05", "09:30"].contains($0.time) }
        #expect(yesterday.map { $0.links.map(\.title) } == [["Gmail"], ["GitHub"], ["Slack, #api-reliability"]])
        await harness.send(.opened(.project("extapi")))
        await harness.send(.opened(.priorities))
        #expect(await asking(harness) == [])
        #expect(await harness.state.projectsOpened == ["extapi"])
        // Another project's page: its own lines, and no other project's.
        await harness.send(.opened(.project("security")))
        #expect(await asking(harness) == [TodayFixtures.said("m-patch")])
        #expect(await harness.state.projectsOpened == ["extapi", "security"])
    }

    @Test func thePageOnTheScreenIsReadBeforeTheRestOfTheDay() async {
        // Opened while the tasks' origins are still being read: its timeline is next, before the other projects' news.
        let harness = await signedIn("08:30")
        await harness.send(.opened(.project("extapi")))
        let asked = await drain(harness).flatMap { $0 }
        #expect(asked.prefix(13).allSatisfy { Self.origins.contains($0) })
        // After them, the three records the dossiers and the advice cite.
        let next = Array(asked.dropFirst(16))
        #expect(
            next.prefix(4) == [TodayFixtures.said("m-cause"), TodayFixtures.said("m-writeup"), TodayFixtures.said("m-note"), TodayFixtures.said("m-rollback")])
        let digest = await harness.state.linked.records[RecordFold.key(TodayKinds.digest, "extapi")].flatMap(Digest.init)
        #expect(Set(next.prefix(11)) == Set(digest?.items.compactMap(\.sources.first) ?? []))
    }

    @Test func aSlackPageKeptWithNoChannelIsReadOnceMore() async {
        // An earlier build read the page of what a suggested task was made from, and kept no channel with it.
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
        let state = TodayFixtures.state(at: "08:30")
        var kept = state.sources
        let origin = TodayFixtures.origin("p-kenji")
        kept[origin] = SourcePage(name: "Slack", url: "https://example.slack.com/archives/C0EXAMPLE/p1")
        await harness.deliver(.discovered(TodayFixtures.discovery))
        await harness.deliver(.records(.linked(LinkSnapshot(phase: .signedIn, server: TodayFixtures.server, online: true))))
        await harness.deliver(.records(.loaded(Array(state.linked.records.values), cursor: nil, queue: [])))
        await harness.deliver(
            .localRead(
                notes: state.notes, windows: state.windows, sources: kept, moss: nil, at: TodayFixtures.at("08:30"),
                today: CivilDay(year: 2026, month: 11, day: 19), zone: TodayFixtures.zone.identifier))
        // Every message's page the fixture's tasks hold was kept with no channel: each is asked for again, with the
        // one task's that was never read. So is a mail's page kept with no word of whether the owner sent it. Nothing
        // else is.
        let first = await asking(harness)
        #expect(first.contains(origin) && first.count == 8, "\(first)")
        #expect(
            first.allSatisfy { path in
                guard let page = kept[path] else { return true }
                return (page.name == "Slack" && page.group == nil) || (SourcePages.namesAuthor(path) && page.mine == nil)
            }, "\(first)")
        // Read with its channel, it says it; read with none again, it is left as it is.
        var asked: [String] = []
        while case let batch = await asking(harness), !batch.isEmpty, asked.count < 80 {
            asked += batch
            let found = Dictionary(
                uniqueKeysWithValues: batch.map {
                    ($0, SourcePage(name: "Slack", url: "https://example.slack.com/x", group: $0 == origin ? "#security-ops" : nil))
                })
            await harness.deliver(.sourcesRead(found, none: [], failed: []))
        }
        #expect(Set(asked).count == asked.count, "each once")
        let group = await harness.state.sources[origin]?.group
        #expect(group == "#security-ops")
        // An issue's page has no channel to say and names no author: it is not read again. A mail's page that was
        // kept without a word of who sent it is read once more, and then left as it is.
        #expect(!asked.contains(TodayFixtures.origin("p-ticket")), "a page with nothing more to say is not read again")
        #expect(asked.filter { $0 == TodayFixtures.mail("g-grant") }.count <= 1)
    }
}

@Suite("What belongs on a meeting", .timeLimit(.minutes(10)))
struct DossierTests {
    private func card(_ clock: String, _ id: String, edit: (inout TodayApp.State) -> Void = { _ in }) throws -> MeetingCard {
        guard case let .meeting(meeting) = page(clock, .meeting(id), edit: edit) else { throw CancellationError() }
        return meeting.card
    }

    private func row(_ clock: String, _ id: String, edit: (inout TodayApp.State) -> Void = { _ in }) throws -> MeetingRow {
        try #require(meetings(pane(clock, edit: edit)).first { $0.id == id })
    }

    @Test func noTaskReachesAMeetingByWhoIsInIt() throws {
        // Henrik's proposal is a task that names Henrik, Casey's rename one that names Casey, and each of them is
        // met today. Neither meeting has a dossier that was checked, so neither says or holds a task.
        for id in ["henrik", "casey", "viktor", "marcus"] {
            let card = try card("11:30", id)
            #expect(card.purpose == nil && card.related.isEmpty && card.between.isEmpty && card.held == nil && card.checked == nil, "\(id)")
            #expect(card.raise.isEmpty && card.invite.isEmpty && card.betweenTitle == nil, "\(id)")
            // Its time, its people and its join link, and nothing else.
            #expect(!card.chips.people.isEmpty && card.moss != nil, "\(id)")
        }
        #expect(try card("11:30", "henrik").join?.title == "Join link")
        // No line of the day is a task's: a meeting says its purpose, or nothing.
        for clock in ["08:30", "11:30", "14:12", "16:35"] {
            for meeting in meetings(pane(clock)) {
                // The row says it as a row's line is said, with no full stop after one sentence: its card says the sentence.
                #expect(meeting.line == nil || meeting.line == meeting.card.purpose.map(Words.fragment), "\(meeting.id) at \(clock)")
                #expect(meeting.line?.hasPrefix("Your task") != true && meeting.line?.hasPrefix("Suggested") != true, "\(meeting.id) at \(clock)")
            }
        }
        #expect(try row("11:30", "euai").line == "The checkpoint call you set up with the data platform group, to agree who keeps the custody records")
        #expect(try row("11:30", "groups").line == nil && row("11:30", "marcus").line == nil)
        // A task that names someone in a meeting is on that meeting only where its dossier says so.
        let engine = DayEngine(TodayPresenter.day(TodayFixtures.state(at: "11:30"), now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        let byID = Dictionary(uniqueKeysWithValues: engine.todaysMeetings.map { ($0.id, $0) })
        #expect(try engine.tasks(of: #require(byID["henrik"])).isEmpty)
        #expect(try engine.tasks(of: #require(byID["tomas"])).map(\.id) == ["p-tomas"])
        #expect(try engine.tasks(of: #require(byID["euai"])).map(\.id) == ["p-dataplatform"])
    }

    @Test func aDossierWrittenBeforeItWasCheckedIsNoDossier() throws {
        // Henrik's dossier has a purpose and a task, and no `checkedAt`: it was written before today 5.
        let state = TodayFixtures.state(at: "11:30")
        let held = try #require(state.linked.records[RecordFold.key(TodayKinds.dossier, "henrik")])
        #expect(held["purpose"]?.text != nil && held["checkedAt"] == nil)
        #expect(try row("11:30", "henrik").line == nil)
        #expect(try card("11:30", "henrik").purpose == nil)
        // Checked, the same record is drawn.
        let checked = try card("11:30", "henrik") { state in
            state.linked.records[RecordFold.key(TodayKinds.dossier, "henrik")]?.properties["checkedAt"] = "2026-11-19T06:42:00Z"
        }
        #expect(checked.purpose == "Weekly 1:1. Henrik will want your view on the proposal." && checked.checked == "Checked at 06:42.")
        // Even then, what it no longer writes is not drawn: the tasks it listed by who is in the meeting.
        #expect(checked.between.isEmpty && checked.related.isEmpty)
        // A dossier is a brief until its meeting ends (`validUntil`): at 16:35 Tomas's is over.
        #expect(try card("14:25", "tomas").purpose != nil)
        let over = try card("16:35", "tomas")
        #expect(over.purpose == nil && over.related.isEmpty && over.between.isEmpty && over.held == nil && over.checked == nil)
        // One checked on an earlier day says the day.
        let yesterday = try card("11:30", "tomas") { state in
            state.linked.records[RecordFold.key(TodayKinds.dossier, "tomas")]?.properties["checkedAt"] = "2026-11-18T21:10:00Z"
        }
        #expect(yesterday.checked == "Checked Wed 18 Nov 21:10.")
    }

    @Test func theCardDrawsWhatTheDossierHoldsInItsOrder() throws {
        let card = try card("11:30", "euai")
        #expect(card.purpose?.hasPrefix("The checkpoint call you set up") == true)
        // Each link: what it is to the meeting, what it is and its date, the line that proves it, why, and the way to it.
        #expect(card.related.map(\.id) == ["l-euai-setup", "l-euai-notes", "l-euai-docs"])
        #expect(card.related.map(\.pill) == [Pill(.neutral, "Arranged here"), Pill(.neutral, "Previous occurrence"), Pill(.neutral, "Your task")])
        #expect(card.related.map(\.inferred) == [nil, Pill(.caution, "Inferred"), nil])
        let setup = card.related[0]
        #expect(setup.title == "#eu-ai-act, 6 messages" && setup.date == "Tue 17 Nov")
        #expect(setup.quote == "Thursday at 19:30 works for all of us. Send the invite and I will bring the custody question.")
        #expect(setup.why == "The thread this call was set up in, where Jun said what the group wants settled.")
        // The address the link holds is where it opens, named by its place.
        #expect(
            setup.links == [SourceLink(id: "source", title: "Slack", label: "Open in Slack", url: "https://example.slack.com/archives/C0EUAIACT/p1763396400")])
        #expect(setup.page == nil && setup.remove?.title == "Not related")
        #expect(setup.remove?.command == .notRelated(meeting: "euai", link: "l-euai-setup"))
        // One with no address of its own opens as a task's origin does: its page once read, else the record.
        let notes = card.related[1]
        #expect(notes.date == "Thu 5 Nov" && notes.links.map(\.title) == ["Google Docs"])
        #expect(notes.links.first?.url == "https://docs.google.com/document/d/checkpointnotes/edit")
        let unread = try self.card("11:30", "euai") { $0.sources = [:] }
        #expect(unread.related[1].links.map(\.title) == ["Record"])
        #expect(unread.related[1].links.first?.url == "https://substrate.example.com/data/providers.substrate.reamde.dev/google/drivefile/f-checkpoint")
        // A task has no quote, and opens as a task: its page.
        let task = card.related[2]
        #expect(task.title == "Find the docs for the 19:30 call" && task.quote == nil && task.links.isEmpty)
        #expect(task.page?.opens == .task("p-dataplatform") && task.page?.title == "Open the task")
        // Then what to raise, what the invitation links, and when it was checked.
        #expect(card.raise == ["Whether legal has answered on the retention period."])
        #expect(card.invite.map(\.title) == ["Custody doc", "Agenda"] && card.invite.map(\.label) == ["Open Custody doc", "Open Agenda"])
        #expect(card.invite.first?.url == "https://docs.google.com/document/d/custodydoc/edit")
        #expect(card.between.isEmpty && card.betweenTitle == nil && card.held == nil && card.checked == "Checked at 06:42.")
        // Only what its invitation links.
        let groups = try self.card("11:30", "groups")
        #expect(groups.purpose == nil && groups.related.isEmpty && groups.raise.isEmpty && groups.invite.map(\.title) == ["Permissions matrix"])
        #expect(groups.checked == "Checked at 06:42.")
    }

    @Test func aMeetingWithOneOtherPersonSaysWhatIsOpenBetweenYouAndWhatOnlyNamesThem() throws {
        let card = try card("11:30", "tomas")
        #expect(card.related.map(\.pill.word) == ["Same subject"] && card.related[0].date == "Wed 18 Nov")
        #expect(card.related[0].links.map(\.title) == ["Slack"])
        // The tasks between the two, by the given name; one the dossier names that is not there yet is left out.
        #expect(card.betweenTitle == "Open between you and Tomas" && card.between.map(\.id) == ["p-tomas"])
        #expect(card.between[0].opens == .task("p-tomas"))
        #expect(try self.card("14:35", "tomas").between.map(\.id) == ["p-tomas", "h-tomas-pr"])
        // What only names Tomas is one closed line that says how many, and opens to them.
        let held = try #require(card.held)
        #expect(held.line == "Two other open items name someone here and are not about this meeting.")
        #expect(held.tasks.map(\.id) == ["t-offsite", "t-budget"] && held.more == nil)
        // The dossier lists twelve at most and says how many there are.
        let more = try #require(
            try self.card("11:30", "tomas") { $0.linked.records[RecordFold.key(TodayKinds.dossier, "tomas")]?.properties["heldCount"] = 5 }.held)
        #expect(more.line == "Five other open items name someone here and are not about this meeting." && more.more == "Three more are not listed.")
        // A writer that keeps only the count: the line says it, and has nothing to open to.
        let counted = try #require(
            try self.card("11:30", "tomas") { state in
                let key = RecordFold.key(TodayKinds.dossier, "tomas")
                state.linked.records[key]?.properties["held"] = 1
                state.linked.records[key]?.properties["heldCount"] = nil
            }.held)
        #expect(counted.line == "One other open item names someone here and is not about this meeting." && counted.tasks.isEmpty && counted.more == nil)
        // One that was closed since the check is no open item.
        let closed = try self.card("11:30", "tomas") { $0.linked.records[RecordFold.key(TodayKinds.task, "t-offsite")]?.properties["status"] = "done" }
        #expect(closed.held?.tasks.map(\.id) == ["t-budget"])
    }

    @Test func notRelatedWritesTheOwnersCorrectionAndTheLinkLeavesTheCard() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        guard case let .meeting(before) = await harness.presentation.page(.meeting("euai")) else { return #expect(Bool(false)) }
        let notes = try #require(before.card.related.first { $0.id == "l-euai-notes" })
        let command = try #require(notes.remove?.command)
        // It waits where it can be taken back, as a finish does, under a key of its own.
        #expect(command.finishing == "link:euai:l-euai-notes")
        await harness.send(command)
        let written = writes(harness).flatMap(\.entries)
        #expect(written.count == 1 && written[0].kind == TodayKinds.correction && written[0].method == .put)
        #expect(
            written[0].properties == [
                "subject": ["ref": .string("\(TodayKinds.dossier)/euai")], "text": "Not related", "reason": "notrelated", "link": "l-euai-notes",
            ])
        // The link has left the card, and what was to be raised from it with it; the others stand.
        guard case let .meeting(after) = await harness.presentation.page(.meeting("euai")) else { return #expect(Bool(false)) }
        #expect(after.card.related.map(\.id) == ["l-euai-setup", "l-euai-docs"] && after.card.raise.isEmpty)
        #expect(after.card.purpose == before.card.purpose && after.card.invite == before.card.invite)
        // Said twice, it is written once.
        harness.clearTrace()
        await harness.send(command)
        #expect(writes(harness).isEmpty)
        // A task's link that is not related takes the task off the meeting everywhere it was tied to it.
        await harness.send(.notRelated(meeting: "euai", link: "l-euai-docs"))
        guard case let .plan(plan) = await harness.presentation.page(.plan) else { return #expect(Bool(false)) }
        #expect(plan.groups.first { $0.id == "euai" }?.meetings == nil)
        // A link the dossier does not hold writes nothing.
        harness.clearTrace()
        await harness.send(.notRelated(meeting: "euai", link: "l-other"))
        await harness.send(.notRelated(meeting: "viktor", link: "l-euai-setup"))
        #expect(writes(harness).isEmpty)
        // The purpose rests on a link too, and goes with it: on the card and on the meeting's line in the day.
        #expect(after.card.purpose != nil)
        await harness.send(.notRelated(meeting: "euai", link: "l-euai-setup"))
        guard case let .meeting(last) = await harness.presentation.page(.meeting("euai")) else { return #expect(Bool(false)) }
        #expect(last.card.purpose == nil && last.card.related.isEmpty)
    }

    @Test func notRelatedIsOfferedOnlyWhereACorrectionCanSayWhy() async throws {
        // A repository whose corrections hold only words (today 4) could not keep the reason or the link.
        let card = try card("11:30", "euai") { $0.discovery?.correctionReason = false }
        #expect(card.related.count == 3 && card.related.allSatisfy { $0.remove == nil })
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        var discovery = TodayFixtures.discovery
        discovery.correctionReason = false
        await harness.deliver(.discovered(discovery))
        harness.clearTrace()
        await harness.send(.notRelated(meeting: "euai", link: "l-euai-setup"))
        #expect(writes(harness).isEmpty)
    }

    @Test func theRecordsADossierAndAnAdviceNameAreReadTolerantly() throws {
        func dossier(_ properties: [String: JSONValue]) throws -> Dossier {
            try #require(Dossier(Record(id: "d", kind: TodayKinds.dossier, properties: properties, version: 1)))
        }
        // References as the server writes them, a link with no id left out, and a label from the relation where none is written.
        let read = try dossier([
            "checkedAt": "2026-11-19T06:42:00Z", "validUntil": "2026-11-19T20:00:00Z", "purpose": "  ",
            "links": [
                ["id": "a", "relation": "previous", "record": "p/q/kind/1", "quote": "Said.", "inferred": true],
                ["relation": "task"], ["id": "b", "relation": "new", "label": "Seen before", "url": ""],
            ],
            "between": [["ref": .string("\(TodayKinds.task)/t1")], .string("\(TodayKinds.task)/t2")], "held": [["ref": .string("\(TodayKinds.task)/t3")]],
            "invite": [
                ["title": "Notes", "url": "https://example.com/notes"], ["title": "A file", "url": "file:///etc/hosts"], ["url": "https://docs.google.com/x"],
            ],
            "raiseFrom": [["text": "One", "link": "a"], ["link": "a"]],
        ])
        #expect(read.purpose == nil && read.links.map(\.id) == ["a", "b"] && read.links.map(\.label) == ["Previous occurrence", "Seen before"])
        #expect(read.links[0].inferred && read.links[0].quote == "Said." && read.links[1].url == nil && !read.links[1].inferred)
        #expect(read.between == ["t1", "t2"] && read.held == ["t3"] && read.heldCount == 1)
        #expect(read.invite.map(\.title) == ["Notes", "Google Docs"] && read.raiseFrom == [Dossier.Raise(text: "One", link: "a")])
        #expect(read.stands(at: TodayFixtures.at("19:59")) && !read.stands(at: TodayFixtures.at("20:00")))
        #expect(try !dossier(["purpose": "Old."]).stands(at: TodayFixtures.at("11:30")))
        // An advice: its verdict, what it rests on, and the answer its verdict stands for where none is written.
        func advice(_ properties: [String: JSONValue]) -> Advice? { Advice(Record(id: "t", kind: TodayKinds.advice, properties: properties, version: 1)) }
        let merged = try #require(advice(["verdict": "merge", "mergeInto": ["ref": .string("\(TodayKinds.task)/t9")], "reason": "The same."]))
        #expect(merged.answer == .dismiss && merged.mergeInto == "t9" && merged.drops)
        let shown = try #require(advice(["verdict": "show", "answer": "task", "quote": " Mine. ", "waiting": "Ana Lima, since Monday 23 November"]))
        #expect(!shown.drops && shown.quote == "Mine." && shown.waiting == "Ana Lima, since Monday 23 November")
        #expect(advice(["answer": "done"])?.drops == true && advice(["answer": "task"])?.drops == false)
        // Not sure: its answer is "task" for a reader that knows only answers, and to this one it is no advice.
        let unsure = try #require(advice(["verdict": "unsure", "reason": "It was said to the room."]))
        #expect(unsure.answer == .task && unsure.unsure && !unsure.drops && unsure.reason == "It was said to the room.")
        #expect(advice(["verdict": "unsure", "answer": "task"])?.unsure == true)
        #expect(!shown.unsure && !merged.unsure)
        // A verdict this build does not know is read by its answer.
        #expect(advice(["verdict": "later", "answer": "task"])?.drops == false && advice(["verdict": "later"]) == nil)
    }

    @Test func presentationCarriesServerAndInspectorRecordPaths() throws {
        var state = TodayFixtures.state(at: "08:30")
        state.linked.link = LinkSnapshot(phase: .signedIn, server: TodayFixtures.server, online: true)
        let presentation = TodayFixtures.present(state, at: "08:30")
        let encoded = try JSONEncoder().encode(presentation)
        let decoded = try JSONDecoder().decode(TodayPresentation.self, from: encoded)
        #expect(decoded.server == TodayFixtures.server)

        if case let .meeting(meetingPage) = presentation.page(.meeting("tomas")) {
            let recordPath = try #require(meetingPage.recordPath)
            #expect(recordPath.hasSuffix("/tomas"))
            #expect(SourcePages.console(decoded.server, path: recordPath) != nil)
        } else {
            Issue.record("expected tomas meeting page")
        }

        let urgentPresentation = TodayFixtures.present(TodayFixtures.state(at: "16:30"), at: "16:30")
        let urgentEntry = urgentPresentation.island.updates.entries.first { $0.id == "urgent-t-wei" }
        #expect(urgentEntry?.item.recordPath == "\(TodayKinds.task)/t-wei")
    }
}
