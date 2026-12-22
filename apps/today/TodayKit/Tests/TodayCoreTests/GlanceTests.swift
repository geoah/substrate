import Foundation
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateScreens
import SubstrateTesting
import Testing
import TodayGlance

@testable import TodayCore

/// A widget's day as indented text: what a reader checks a moment by.
func outline(_ day: GlanceDay) -> String {
    func item(_ item: GlanceItem) -> String {
        "\(item.glyph.rawValue) \(item.time.map { $0 + (item.until.map { "–" + $0 } ?? "") + " " } ?? "")\(item.title) | \(item.line ?? "") | \(item.flag?.rawValue ?? "-")\(item.suggested ? "?" : "") | \(item.project ?? "") | \(item.count.map { _ in "counts " } ?? "")\(item.link)"
    }
    var out: [String] = ["\(day.dateShort) message: \(day.message ?? "-")"]
    out.append("now: \(day.now.map(item) ?? day.quiet ?? "-")")
    out.append("next: \(day.next.map { "\($0.time) \($0.title)\($0.counts ? " counts" : "")" } ?? "-")")
    out.append("left: \(day.left ?? "-")")
    out += day.upcoming.map { "  then: " + item($0) }
    out.append("tasks: \(day.tasks.standing ?? "-")")
    out += day.tasks.items.map { "  " + item($0) }
    out.append("meetings: \(day.meetings.standing ?? "-")")
    out += day.meetings.items.map {
        "  \($0.time)\($0.until.map { "–" + $0 } ?? "") \($0.title) | \($0.note ?? "")\($0.live ? " live" : "")\($0.off ? " off" : "")\($0.pair.map { " pair:" + $0.rawValue } ?? "")\($0.counts ? " counts" : "")"
    }
    return out.joined(separator: "\n")
}

private func glance(_ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) -> GlanceDay { TodayFixtures.glance(at: clock, edit: edit) }

private func pane(_ clock: String) -> PanePresentation { TodayFixtures.present(TodayFixtures.state(at: clock), at: clock).pane }

private func timeline(_ clock: String, limit: Int = GlancePresenter.limit, edit: (inout TodayApp.State) -> Void = { _ in }) -> GlanceTimeline {
    GlancePresenter.timeline(TodayFixtures.state(at: clock, edit: edit), now: TodayFixtures.at(clock), calendar: TodayFixtures.calendar, limit: limit)
}

@Suite("The widgets' day", .timeLimit(.minutes(10)))
struct GlanceTests {
    @Test func dump() {
        guard ProcessInfo.processInfo.environment["TODAY_DUMP"] != nil else { return }
        for (name, day) in TodayFixtures.glances {
            print("==== \(name)")
            print(outline(day))
        }
    }

    @Test func theDayIsThePanesOwnAtThatInstant() throws {
        let day = glance("11:30")
        let pane = pane("11:30")
        #expect(day.date == "Thursday 19 November" && day.dateShort == "Thu 19 Nov" && day.message == nil)
        // What leads is the pane's current item, with its flag, its project and what a tap opens.
        let now = try #require(day.now)
        #expect(pane.lead == now.id && now.id == "row:task:t-vigil")
        #expect(
            now.glyph == .task && now.title == "Triage the Vigil findings and review the four lockdown PRs" && now.flag == .high && !now.suggested)
        // Its line is the row's: why it is in Next, which here is a step of it that is due, by its name.
        #expect(now.line == "Review lockdown PR 1 is due today" && now.project == "Security hardening")
        #expect(now.link == "substrate-today://task/t-vigil")
        // The next fixed point has its real instants, and no count hours ahead.
        let next = try #require(day.next)
        #expect(
            next.title == "Tomas" && next.time == "14:20" && !next.counts && next.start == TodayFixtures.at("14:20") && next.end == TodayFixtures.at("14:40"))
        // The tasks ahead are today's, every one of them, and the meetings the four the owner chose not to go to less.
        #expect(day.left == "11 tasks and 11 meetings left")
        // The tasks are the pane's task rows, which stand in Next, in its order. The saved plan is no thing ahead:
        // it is no row of the day, and the way back into it is a door on Today's head.
        let rows = pane.items.compactMap { item -> String? in
            if case let .row(row) = item, row.id.hasPrefix("task:") { "row:" + row.id } else { nil }
        }
        #expect(day.tasks.items.map(\.id) == rows && rows == pane.next.rows.map { "row:" + $0.id } && rows.count == 7)
        // Under those seven rows, how the day stands: three done of the fourteen that were on today.
        #expect(day.tasks.standing == "3 of 14 tasks done")
        #expect(day.tasks.items.map(\.flag).prefix(4) == [.high, .high, .high, .medium])
        // A row of the day is two lines, and a widget still says each task's project.
        #expect(day.tasks.items.map(\.project).prefix(3) == ["Security hardening", "External API reliability", "Lantern"])
        #expect(!day.upcoming.contains { $0.id == "row:plan" } && pane.today.door?.opens == .plan && !day.upcoming.contains { $0.id == now.id })
        #expect(GlanceWords.more(7) == "and 7 more" && GlanceWords.more(0) == nil)
        // What follows is rows and meetings as the pane orders them, the next fixed point in its own place with its start and its end.
        let order = pane.items.compactMap { item -> String? in
            switch item {
            case .row: item.id
            case let .meeting(meeting): meeting.off ? nil : item.id
            default: nil
            }
        }.filter { $0 != now.id }
        #expect(day.upcoming.map(\.id) == order)
        let tomas = try #require(day.upcoming.first { $0.id == "meeting:" + next.id })
        #expect(tomas.time == "14:20" && tomas.until == "14:40" && tomas.line == nil && tomas.count == nil)
        #expect(day.upcoming.firstIndex { $0.id == tomas.id } == 6, "after the six other rows of Next")
        // The meetings of the rest of today: one the owner does not go to is struck through and not counted. Of
        // the four that overlap in a chain he goes to the first and the last.
        #expect(day.meetings.standing == "11 meetings left" && day.meetings.items.count == 15)
        #expect(day.meetings.items[0].time == "14:20" && day.meetings.items[0].until == "14:40")
        #expect(day.meetings.items.filter(\.off).map(\.title) == ["Karim", "Callum", "Beacon and Lantern weekly", "Cloud standup"])
        #expect(day.meetings.items[0].link == "substrate-today://meeting/tomas")
    }

    @Test func aRoutineSaysItsGroupAndACountAndNeverWhatIsInIt() throws {
        let day = glance("07:05")
        let now = try #require(day.now)
        #expect(now.glyph == .routine && now.title == "Morning medication" && now.line == "5 items" && now.link == GlanceLinks.day)
        #expect(day.next?.title == "Physiotherapy call" && day.next?.counts == true)
        // What was not logged yesterday is said, and not which.
        #expect(day.upcoming.first { $0.id == "row:yesterday" }?.line == nil)
        // A dose in no group is "Medication" and a count, as its reminder says it.
        let alone = glance("07:05") { state in
            state.linked.records[RecordFold.key(TodayFixtures.scheduleKind, "vitd")]?.properties["group"] = nil
        }
        let lines = [alone.now].compactMap { $0 } + alone.upcoming
        let dose = try #require(lines.first { $0.id.hasPrefix("row:routine:vitd") })
        #expect(dose.title == "Medication" && dose.line == "1 item")
        // Nothing a widget is handed, from waking to the end of tomorrow, names a medicine or a dose.
        for state in [TodayFixtures.state(at: "07:05"), TodayFixtures.state(at: "19:20")] {
            let whole = GlancePresenter.timeline(state, now: state.windows.readAt ?? .distantPast, calendar: TodayFixtures.calendar, limit: 200)
            let text = String(decoding: try whole.encoded(), as: UTF8.self)
            for word in ["Magnesium", "Vitamin", "Omega", "Zinc", "Probiotic", "Iron", " mg", "capsule", "tablet", " iu", "mcg"] {
                #expect(!text.contains(word), "\(word)")
            }
        }
    }

    @Test func inAMeetingTheWidgetsSaySoAndCountToTheNext() throws {
        let day = glance("14:25", edit: TodayFixtures.unchosen)
        let now = try #require(day.now)
        #expect(now.id == "meeting:tomas" && now.glyph == .meeting && now.title == "Tomas" && now.line == "now" && now.count == nil)
        #expect(now.time == "14:20" && now.until == "14:40")
        #expect(now.link == "substrate-today://meeting/tomas")
        // The next fixed point starts within the hour: its count runs to its start.
        #expect(day.next?.id == "viktor" && day.next?.counts == true && day.next?.start == TodayFixtures.at("14:40"))
        let meetings = day.meetings.items
        #expect(meetings[0].live && meetings[0].note == "now" && meetings[0].until == "14:40" && !meetings[0].counts)
        #expect(meetings[1].id == "viktor" && meetings[1].counts && meetings.filter(\.counts).count == 1)
        // Two that share time and wait for a choice are a pair, and the first asks for one.
        #expect(meetings[2].title == "Henrik" && meetings[2].pair == .first && meetings[2].note == "Choose one")
        #expect(meetings[3].title == "Karim" && meetings[3].pair == .second && meetings[3].note == nil && !meetings[3].off)
        // Chosen, they are no pair: the one the owner does not go to is struck through.
        let chosen = glance("14:25").meetings.items
        #expect(chosen[2].pair == nil && chosen[3].pair == nil && chosen[3].off && !chosen[2].off)
    }

    @Test func aMeetingAtAGlanceIsItsTimeAndTitleAndNothingOfItsDossier() throws {
        // What the day's dossiers say: a purpose, what to raise, and of each link its title, its quote and why it
        // bears on the meeting, and what the invitation links. None of it is for a Lock Screen, a widget or a
        // notification (design guide, principle 14). A link to a task is titled by the task, which has a row of
        // its own once it is one, so that title is not among them.
        var said: [String] = []
        for dossier in TodayFixtures.dossiers.compactMap(Dossier.init) {
            said += [dossier.purpose].compactMap { $0 } + dossier.raise + dossier.raiseFrom.map(\.text) + dossier.invite.map(\.title)
            for link in dossier.links { said += [link.task == nil ? link.title : nil, link.quote, link.why].compactMap { $0 } }
        }
        said = Array(Set(said)).filter { !$0.isEmpty }
        #expect(said.count >= 14)
        /// Every text anywhere inside a value, by reflection.
        func texts(_ value: Any, into out: inout [String]) {
            if let text = value as? String { return out.append(text) }
            for child in Mirror(reflecting: value).children { texts(child.value, into: &out) }
        }
        var drew = 0
        // Before, eight minutes before, during and after the 1:1; before and during the 19:30 call; and every
        // instant of the timelines a widget is given from the morning and from the afternoon.
        var days = ["07:05", "10:30", "14:12", "14:25", "16:35", "19:00", "19:25", "19:35"].map { ($0, glance($0)) }
        for clock in ["07:05", "14:00"] { days += timeline(clock).entries.map { ("timeline from \(clock)", $0) } }
        for (clock, day) in days {
            var drawn: [String] = []
            texts(day, into: &drawn)
            for text in said { #expect(!drawn.contains { $0.contains(text) }, "\(text), at \(clock)") }
            // A meeting is its start, its end and its title; what ends its row says only "now" or asks for a choice.
            for item in day.upcoming + [day.now].compactMap({ $0 }) where item.glyph == .meeting {
                #expect(item.line == nil || item.line == GlanceWords.now, "\(item.title) at \(clock)")
                #expect(item.time != nil && item.project == nil)
            }
            #expect(
                day.meetings.items.allSatisfy { $0.note == nil || $0.note == GlanceWords.now || $0.note == "Choose one" || $0.note == "Choose" },
                "at \(clock)")
            drew += day.meetings.items.count
        }
        #expect(drew > 60)
        // The same meetings in the app do say their purpose on their row, so this is not passed by an empty day.
        let purposes = ["14:12", "19:25"].flatMap { clock in
            pane(clock).items.compactMap { item -> String? in if case let .meeting(row) = item { row.line } else { nil } }
        }
        #expect(purposes.contains("Weekly 1:1. Tomas has asked twice for this slot to stop clashing with two other meetings."))
        #expect(purposes.contains("The checkpoint call you set up with the data platform group, to agree who keeps the custody records"))
        #expect(glance("14:12").now?.title == "Tomas" && glance("14:12").now?.line == nil)
        // A reminder is a routine's group and a count: no meeting has one, so no dossier reaches a notification.
        for clock in ["07:05", "14:12", "19:25"] {
            let engine = DayEngine(TodayPresenter.day(TodayFixtures.state(at: clock), now: TodayFixtures.at(clock), calendar: TodayFixtures.calendar))
            #expect(!engine.reminders.isEmpty && engine.reminders.allSatisfy { $0.id.hasPrefix("today.routine.") })
            var words: [String] = []
            for reminder in engine.reminders { words += [reminder.title, reminder.body] }
            for text in said { #expect(!words.contains { $0.contains(text) }, "\(text), in a reminder at \(clock)") }
        }
    }

    @Test func aMeetingAboutToStartLeadsAndCountsAndTheTasksThatWaitAreStillListed() throws {
        let day = glance("14:12")
        let pane = pane("14:12")
        let now = try #require(day.now)
        #expect(pane.lead == "meeting:tomas" && now.id == "meeting:tomas" && now.line == nil && now.count == TodayFixtures.at("14:20"))
        #expect(now.time == "14:20" && now.until == "14:40")
        // The meeting that leads is not said again as what is next.
        #expect(day.next?.id == "viktor" && day.next?.counts == false)
        // The meeting stands above Next with what is owed at it directly above it, and a widget lists the tasks in
        // the order the day draws them: what is owed at the meeting first, then Next's.
        #expect(pane.above.contains { $0.id == "meeting:tomas" })
        #expect(
            day.tasks.items.map(\.title).prefix(3) == [
                "Fix the clash on the 1:1 with Tomas", "Triage the Vigil findings and review the four lockdown PRs",
                "Verify the safety vendor endpoint claims",
            ])
        #expect(day.tasks.items.map(\.id) == pane.nextRows.map { "row:" + $0.id } && day.upcoming.first?.id == "row:task:p-tomas")
        #expect(day.tasks.items.count == 7 && day.tasks.standing == "8 of 15 tasks done")
    }

    /// A widget lists no task that it does not count. Before the plan is
    /// saved Next can hold more tasks than today has: flagged ones that
    /// are not due today. Counted over today's tasks alone, the Tasks
    /// widget then drew five rows over "0 of 3 tasks done". Where Next
    /// shows more tasks than today has, the ones it shows are counted.
    @Test func everyTaskAWidgetListsIsCountedAsLeft() throws {
        /// What is left, from "2 of 6 tasks done".
        func left(_ day: GlanceDay) -> Int? {
            guard let numbers = day.tasks.standing?.split(separator: " ").compactMap({ Int($0) }), numbers.count == 2 else { return nil }
            return numbers[1] - numbers[0]
        }
        for (moment, day) in TodayFixtures.glances where !day.tasks.items.isEmpty {
            let count = try #require(left(day), "\(moment)")
            #expect(count >= day.tasks.items.count, "\(moment): \(day.tasks.items.count) rows over \(day.tasks.standing ?? "-")")
        }
        // Five past seven, before the plan is saved: three tasks are today's, and Next holds four (a step and its
        // task are one row of Next).
        let wake = glance("07:05")
        let state = TodayFixtures.state(at: "07:05")
        let engine = DayEngine(TodayPresenter.day(state, now: TodayFixtures.at("07:05"), calendar: TodayFixtures.calendar))
        #expect(engine.tasksAhead() == 3 && wake.tasks.items.count == 4)
        #expect(wake.tasks.standing == "0 of 4 tasks done" && wake.left?.hasPrefix("4 tasks") == true)
        // Where today has more than Next shows, the count is today's, whatever Next shows.
        #expect(engine.tasksAhead(with: ["a", "b"]) == 3 && engine.tasksAhead(with: ["a", "b", "c", "d"]) == 4)
    }

    /// "3 tasks left" and "2 of 6 tasks done" say how the day stands: over
    /// every task of today, as they did before the day led with Next, and
    /// not over the rows Next draws, which are seven at most. The Tasks
    /// widget's rows are Next's all the same.
    @Test func howTheDayStandsIsCountedOverTodaysTasksAndNotOverTheRowsOfNext() throws {
        /// Six more tasks due today than the invented day holds, none of them flagged.
        func more(_ state: inout TodayApp.State) {
            for index in 1 ... 6 {
                let record = TodayFixtures.task(
                    "x-\(index)", "Something more for today, \(index)", created: TodayFixtures.at("09:00", day: -2), extra: ["dueDay": "2026-11-19"])
                state.linked.records[RecordFold.key(record.kind, record.id)] = record
            }
        }
        let plain = glance("11:30")
        let heavy = glance("11:30", edit: more)
        // Next draws seven of them, and the widget's rows are those seven on both days.
        #expect(plain.tasks.items.count == 7 && heavy.tasks.items.count == 7)
        // What is left and what the day held count all of them.
        #expect(plain.left == "11 tasks and 11 meetings left" && plain.tasks.standing == "3 of 14 tasks done")
        #expect(heavy.left == "17 tasks and 11 meetings left" && heavy.tasks.standing == "3 of 20 tasks done")
        // The count is the engine's own of today's tasks: what the plan picked, what is due, what was typed or
        // moved to today, and what cannot wait, each once.
        let state = TodayFixtures.state(at: "11:30", edit: more)
        let engine = DayEngine(TodayPresenter.day(state, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        #expect(engine.tasksAhead() == 17 && engine.todaysTasks.count == 17 && engine.nextEntries.count == 7)
        // One of them done: one less is left, and one more is done, of the same twenty.
        let one = glance("11:30") { state in
            more(&state)
            state.linked.records[RecordFold.key(TodayKinds.task, "x-6")]?.properties["status"] = "done"
            state.linked.records[RecordFold.key(TodayKinds.task, "x-6")]?.properties["completedAt"] = TodayFixtures.ts("11:20")
        }
        #expect(one.left == "16 tasks and 11 meetings left" && one.tasks.standing == "4 of 20 tasks done")
        // What cannot wait is a task of today, once, whether it interrupts or waits in Updates.
        let urgent = glance("11:40")
        #expect(urgent.tasks.items.first?.id == "row:urgent:inc-2" && urgent.left?.hasPrefix("12 tasks") == true)

        // Tasks are left today and Next holds none of them: each is hidden until later in the day. The Tasks
        // widget has no row to draw, and does not say that none is left.
        func later(_ count: Int) -> GlanceDay {
            glance("11:30") { state in
                for (key, record) in state.linked.records where record.kind == TodayKinds.task || record.kind == TodayKinds.advice {
                    state.linked.records[key] = nil
                }
                state.notes?.added = []
                for index in 1 ... count {
                    let record = TodayFixtures.task(
                        "l-\(index)", "For this afternoon, \(index)", created: TodayFixtures.at("09:00", day: -2),
                        extra: ["dueDay": "2026-11-19", "notBefore": TodayFixtures.ts("16:00")])
                    state.linked.records[RecordFold.key(record.kind, record.id)] = record
                }
            }
        }
        let two = later(2)
        #expect(two.tasks.items.isEmpty && two.left?.hasPrefix("2 tasks") == true && two.tasks.standing == "0 of 2 tasks done")
        #expect(two.tasks.empty == "2 tasks are left today. None is in Next.")
        #expect(later(1).tasks.empty == "1 task is left today. It is not in Next.")
        // With none left it says so, as before.
        #expect(GlanceTasks().empty == "No tasks are left today.")
    }

    /// A suggested task is no task of the owner's until it is made one:
    /// open, it was never counted as left, and ticked "Already done" from
    /// its row it is not counted as done either, though it is a row of
    /// what is done. Made a task, it is counted as any task is.
    @Test func aSuggestionIsCountedOnNeitherSideUnlessItBecameATask() async throws {
        func stands(_ harness: ControllerHarness<TodayApp>) async -> (left: String?, standing: String?, done: [String]) {
            let state = await harness.state
            let day = GlancePresenter.day(state, now: TodayFixtures.at("08:20"), calendar: TodayFixtures.calendar)
            var done: [String] = []
            for item in await harness.presentation.pane.today.items { if case let .earlier(earlier) = item { done = earlier.rows.map(\.id) } }
            return (day.left, day.tasks.standing, done)
        }
        let harness = root(app(), at: "08:20")
        await load(harness, "08:20")
        let before = await stands(harness)
        // A suggestion that is no row of Next this morning: its tick is the one its row has in "All open tasks",
        // and keeping it with a non-High flag still leaves it outside Next until it is done.
        let waits = await harness.state.linked.records[RecordFold.key(TodayKinds.task, "p-ticket")]?["status"]?.text
        #expect(waits == "proposed", "the suggestion waits for an answer")
        #expect(before.left?.contains("tasks") == true && before.standing != nil && !before.done.contains("task:p-ticket"))

        // Its tick, which answers it "Done": a row of what is done, and no task done.
        await harness.send(.done("p-ticket"))
        var after = await stands(harness)
        #expect(after.done.contains("task:p-ticket"))
        #expect(after.left == before.left && after.standing == before.standing, "\(after.standing ?? "-") after \(before.standing ?? "-")")
        #expect(await harness.state.notes?.suggestedTicked == ["p-ticket"])

        // Its filled tick takes that back: it is an open task from here, one that is not on today.
        await harness.send(.reopen("p-ticket"))
        after = await stands(harness)
        #expect(after.left == before.left && after.standing == before.standing && !after.done.contains("task:p-ticket"))
        #expect(await harness.state.notes?.suggestedTicked?.contains("p-ticket") != true)
        // Done as the task it became, it is one more task done.
        await harness.send(.done("p-ticket"))
        after = await stands(harness)
        let counts = try #require(before.standing?.split(separator: " ").compactMap { Int($0) })
        #expect(counts.count == 2 && after.standing == "\(counts[0] + 1) of \(counts[1] + 1) tasks done" && after.left == before.left)

        // Kept as a task on the suggested tasks' page, then its tick: counted as done likewise, since it became a task first.
        let kept = root(app(), at: "08:20")
        await load(kept, "08:20")
        await kept.send(.suggest("p-ticket", .task))
        await kept.send(.saveSuggested(["p-ticket"], words: [:]))
        #expect(await stands(kept).standing == before.standing)
        await kept.send(.done("p-ticket"))
        #expect(await stands(kept).standing == after.standing)
        #expect(await kept.state.notes?.suggestedTicked == nil)
    }

    @Test func somethingUrgentLeadsAndIsATask() throws {
        let day = glance("11:40")
        let now = try #require(day.now)
        #expect(
            now.id == "row:urgent:inc-2" && now.glyph == .urgent && now.title == "External API is failing again" && now.link == "substrate-today://task/inc-2")
        #expect(now.line?.hasPrefix("Since 11:31") == true)
        #expect(day.tasks.items.first?.id == now.id)
    }

    @Test func aDayWithNothingToDrawSaysSoAndSignedOutSaysToOpenTheApp() throws {
        let empty = GlancePresenter.day(TodayApp.State(), now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar)
        #expect(empty.message == "Nothing to draw a day from yet. Add the tasks, routines and today packages to this repository.")
        #expect(empty.now == nil && empty.tasks.items.isEmpty && empty.meetings.items.isEmpty)
        let closed = GlanceTimeline.closed(at: TodayFixtures.at("11:30"))
        #expect(closed.until == nil && closed.days(from: TodayFixtures.at("23:00")).map(\.message) == ["Open Mneme to see your day."])
        // A day with its tasks done and its meetings over says each in its own widget.
        let late = glance("23:40") { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.task && record["status"]?.text == "open" {
                state.linked.records[key]?.properties["status"] = "done"
            }
        }
        #expect(late.tasks.items.isEmpty && late.tasks.empty == "No tasks are left today.")
        #expect(late.meetings.items.isEmpty && late.meetings.empty == "No more meetings today." && late.meetings.standing == nil)
    }

    // MARK: The timeline

    /// The timeline is made at the day's turns alone. At every instant
    /// between them it must still say what the pane says then: from waking
    /// through the morning, where routines come due and nothing is chosen
    /// yet, and from the afternoon to the end of tomorrow.
    @Test(arguments: [("07:05", "13:00", 0), ("13:00", "00:00", 2)])
    func theTimelineSaysAtEveryInstantWhatThePaneSaysThen(from clock: String, to end: String, day offset: Int) throws {
        let state = TodayFixtures.state(at: clock)
        let from = TodayFixtures.at(clock)
        let last = TodayFixtures.at(end, day: offset)
        let whole = GlancePresenter.timeline(state, now: from, calendar: TodayFixtures.calendar, limit: 500)
        #expect(whole.until == TodayFixtures.at("00:00", day: 2), "made to the end of tomorrow")
        #expect(whole.entries.map(\.at) == whole.entries.map(\.at).sorted() && Set(whole.entries.map(\.at)).count == whole.entries.count)
        // Every five minutes to two in the night, then every twenty, off the round minutes.
        var instant = from.addingTimeInterval(61)
        while instant < last {
            let direct = GlancePresenter.day(state, now: instant, calendar: TodayFixtures.calendar)
            let held = whole.day(at: instant)
            guard held.says(sameAs: direct) else {
                Issue.record("at \(TodayFixtures.stamp(instant)) the timeline says\n\(outline(held))\nand the pane says\n\(outline(direct))")
                return
            }
            instant = instant.addingTimeInterval(instant < TodayFixtures.at("02:00", day: 1) ? 5 * 60 : 20 * 60)
        }
    }

    @Test func theCountComesOnAnHourBeforeWithoutAPaneOfItsOwn() throws {
        let whole = timeline("12:30")
        let on = try #require(whole.entries.first { $0.at == TodayFixtures.at("13:20") })
        let before = try #require(whole.entries.last { $0.at < TodayFixtures.at("13:20") })
        #expect(before.next?.id == "tomas" && before.next?.counts == false && on.next?.counts == true)
        #expect(on.meetings.items[0].counts && !before.meetings.items[0].counts)
        // Nothing else moved: it is the day before it with the count on.
        var same = before
        same.next?.counts = true
        same.meetings.items[0].counts = true
        let row = try #require(same.upcoming.firstIndex { $0.id == "meeting:tomas" })
        #expect(before.upcoming[row].count == nil && on.upcoming[row].count == TodayFixtures.at("14:20"))
        same.upcoming[row].count = TodayFixtures.at("14:20")
        #expect(same.says(sameAs: on))
    }

    @Test func aTimelineEndsWhereItWasMadeUpToAndSaysSoFromThere() throws {
        let short = timeline("14:25", limit: 3)
        // Three instants: now, ten minutes before the next meeting, where it comes to stand above Next, and the end
        // of this one. The turn after is where it ends.
        #expect(short.entries.map(\.at) == [TodayFixtures.at("14:25"), TodayFixtures.at("14:30"), TodayFixtures.at("14:40")])
        // While Tomas's meeting is on, what is owed at it stands directly above it, and is what follows first.
        #expect(short.entries[0].upcoming.first?.id == "row:task:p-tomas" && short.entries[0].now?.id == "meeting:tomas")
        #expect(short.entries[1].upcoming.prefix(2).map(\.id) == ["row:task:p-tomas", "meeting:viktor"])
        let until = try #require(short.until)
        #expect(until > short.entries[short.entries.count - 1].at && until < TodayFixtures.at("16:00"))
        let days = short.days(from: TodayFixtures.at("14:45"))
        #expect(days[0].at == TodayFixtures.at("14:40") && days[0].now?.id == "meeting:viktor")
        #expect(days.last?.at == until && days.last?.message == "Open Mneme to bring your day up to date.")
        #expect(short.days(from: until.addingTimeInterval(3600)).map(\.message) == ["Open Mneme to bring your day up to date."])
        // Stopped, it ends at once: the day at the instant asked for, and no more.
        let stopped = GlancePresenter.timeline(TodayFixtures.state(at: "14:25"), now: TodayFixtures.at("14:25"), calendar: TodayFixtures.calendar) { true }
        #expect(stopped.entries.count == 1 && stopped.until == TodayFixtures.at("14:30"))
    }

    @Test func makingATimelineTakesAFractionOfASecond() {
        // The busiest moment of the invented day: thirteen tasks and seventeen meetings ahead.
        let state = TodayFixtures.state(at: "09:05")
        let started = Date()
        let whole = GlancePresenter.timeline(state, now: TodayFixtures.at("09:05"), calendar: TodayFixtures.calendar)
        let took = Date().timeIntervalSince(started)
        print("GLANCE a timeline of \(whole.entries.count) entries, to \(whole.until.map(TodayFixtures.stamp) ?? "no end"), took \(Int(took * 1000)) ms")
        #expect(whole.entries.count >= 12 && whole.entries.count <= GlancePresenter.limit + 2)
        #expect((whole.until ?? .distantPast) >= TodayFixtures.at("18:00"), "from the morning it reaches the evening")
        #expect(took < 5, "a bound for a loaded machine, not what it takes")
    }

    @Test func aCountIsSaidInMinutesAsTheAppSaysIt() {
        let from = TodayFixtures.at("14:25")
        #expect(GlanceWords.count(from: from, to: TodayFixtures.at("14:40")) == "in 15 min")
        #expect(GlanceWords.count(from: from, to: TodayFixtures.at("15:20")) == "in 55 min")
        // A minute that has started is counted, and at the start it is "now": never minutes and seconds.
        #expect(GlanceWords.count(from: from, to: from.addingTimeInterval(14 * 60 + 1)) == "in 15 min")
        #expect(GlanceWords.count(from: from, to: from.addingTimeInterval(1)) == "in 1 min")
        #expect(GlanceWords.count(from: from, to: from) == "now" && GlanceWords.count(from: from, to: from.addingTimeInterval(-5)) == "now")
        // Under an hour these are the pane's own words for the next fixed point.
        for seconds in stride(from: 0.0, to: 3541, by: 7) {
            let to = from.addingTimeInterval(seconds)
            #expect(GlanceWords.count(from: from, to: to) == Words.until(to, now: from), "\(seconds)")
        }
        #expect(GlanceWords.until == "in" && GlanceWords.now == "now" && GlanceWords.more(3) == "and 3 more" && GlanceWords.more(0) == nil)
    }

    @Test func theFileIsReadBackAsWrittenAndATimelineThatSaysTheSameIsNotWrittenAgain() throws {
        let whole = timeline("14:25", limit: 6)
        let read = try GlanceTimeline(data: whole.encoded())
        #expect(read == whole)
        #expect(try whole.encoded() == read.encoded())
        // Made again a moment later with nothing changed, it says the same from then on.
        let later = GlancePresenter.timeline(
            TodayFixtures.state(at: "14:25"), now: TodayFixtures.at("14:25").addingTimeInterval(20), calendar: TodayFixtures.calendar, limit: 6)
        #expect(later != whole && later.says(sameAs: whole, from: later.writtenAt))
        let changed = timeline("14:25", limit: 6, edit: TodayFixtures.unchosen)
        #expect(!changed.says(sameAs: whole, from: changed.writtenAt))
        #expect(!GlanceTimeline.closed(at: whole.writtenAt).says(sameAs: whole, from: whole.writtenAt))
    }

    // MARK: Links

    @Test func aLinkIsTheRouteOfThePageItOpensAndAnUnknownOneIsTheDay() throws {
        #expect(TodayLinks.link(nil) == "substrate-today://day" && GlanceLinks.day == "substrate-today://day")
        #expect(TodayLinks.link(.task("p-vendor")) == "substrate-today://task/p-vendor")
        #expect(TodayLinks.link(.meeting("tomas")) == "substrate-today://meeting/tomas")
        #expect(TodayLinks.link(.plan) == "substrate-today://plan" && TodayLinks.link(.suggested) == "substrate-today://suggested")
        // A page no widget line opens has no link of its own.
        #expect(TodayLinks.link(.priorities) == GlanceLinks.day)
        for route in [TodayRoute.task("p-vendor"), .meeting("tomas"), .plan, .suggested, .task("a b/c?d#e"), .meeting("7f3c1b1e_20261119T142000Z")] {
            #expect(TodayLinks.route(TodayLinks.link(route)) == route, "\(route)")
        }
        for link in [
            "substrate-today://day", "substrate-today://", "substrate-today://task", "substrate-today://task/", "substrate-today://elsewhere/x",
            "https://example.com/task/1", "not a link",
        ] {
            #expect(TodayLinks.route(link) == nil, "\(link)")
        }
        #expect(TodayLinks.route(try #require(URL(string: "SUBSTRATE-TODAY://task/t-1"))) == .task("t-1"))
        // Every line of every fixture day opens the day or a page that exists.
        for (name, day) in TodayFixtures.glances {
            let links = [day.now?.link].compactMap { $0 } + day.upcoming.map(\.link) + day.tasks.items.map(\.link) + day.meetings.items.map(\.link)
            for link in links where link != GlanceLinks.day { #expect(TodayLinks.route(link) != nil, "\(name) \(link)") }
        }
    }
}

// MARK: The root writes it

/// What the root handed its writer, in order.
private actor Written {
    var timelines: [GlanceTimeline] = []
    func take(_ timeline: GlanceTimeline) { timelines.append(timeline) }
}

private func app(_ written: Written? = nil) -> TodayApp {
    var write: (@Sendable (GlanceTimeline) async -> Void)?
    if let written { write = { await written.take($0) } }
    return TodayApp(
        cache: nil, outbox: nil, words: TodayApp.words(device: "this iPhone"), build: BuildFacts(version: "0.1.0 (1)"), glance: write)
}

/// A harness whose clock is the environment's, at a moment of the invented day in its time zone.
private func root(_ app: TodayApp, at clock: String, performsEffects: Bool = false) -> ControllerHarness<TodayApp> {
    let clock = TestClock(now: TodayFixtures.at(clock))
    var environment = AppEnvironment.testing(clock: clock)
    environment.timeZone = TodayFixtures.zone
    return ControllerHarness(app, clock: clock, environment: environment, performsEffects: performsEffects)
}

private let signedIn = LinkSnapshot(phase: .signedIn, server: TodayFixtures.server, online: true)

/// The root at a moment of the invented day, signed in, laid over through its own events.
private func load(_ harness: ControllerHarness<TodayApp>, _ clock: String) async {
    let state = TodayFixtures.state(at: clock)
    await harness.deliver(.records(.linked(signedIn)))
    await harness.deliver(.discovered(TodayFixtures.discovery))
    await harness.deliver(.records(.loaded(Array(state.linked.records.values), cursor: nil, queue: [])))
    await harness.deliver(
        .localRead(
            notes: state.notes, windows: state.windows, sources: state.sources, moss: nil, at: TodayFixtures.at(clock),
            today: CivilDay(year: 2026, month: 11, day: 19), zone: TodayFixtures.zone.identifier))
    await harness.deliver(.windowsRead(state.windows, requests: state.requests, stale: []))
    await harness.deliver(.contactsRead(Array(state.contacts.values), asked: []))
}

private func glances(_ harness: ControllerHarness<TodayApp>) -> [TodayApp.State?] {
    harness.effects.compactMap { if case let .writeGlance(state) = $0 { .some(state) } else { nil } }
}

@Suite("The root writes the widgets' day", .timeLimit(.minutes(10)))
struct GlanceWritingTests {
    @Test func theDayIsMadeAgainEachTimeTheStateMovesOnceItsRecordsAreRead() async throws {
        let harness = root(app(Written()), at: "11:30")
        let state = TodayFixtures.state(at: "11:30")
        // Signed in, and nothing read yet: there is no day to write.
        await harness.deliver(.records(.linked(signedIn)))
        await harness.deliver(.discovered(TodayFixtures.discovery))
        #expect(glances(harness).isEmpty)
        await harness.deliver(.records(.loaded(Array(state.linked.records.values), cursor: nil, queue: [])))
        #expect(glances(harness).count == 1)
        #expect(glances(harness)[0]?.linked.records.count == state.linked.records.count)
        // An event that leaves the state as it was asks for nothing.
        harness.clearTrace()
        await harness.deliver(.problemDismissed)
        #expect(glances(harness).isEmpty)
        // One that moves it asks for the day again, from the state as it now stands, under one key.
        await harness.deliver(.windowsRead(state.windows, requests: state.requests, stale: []))
        let asked = glances(harness)
        #expect(asked.count == 1 && asked[0]?.windows == state.windows)
        #expect(TodayFixtures.app.ownKey(of: .writeGlance(nil)) == "glance")
    }

    @Test func aRootWithNoWriterAsksForNoDay() async throws {
        let harness = root(app(), at: "11:30")
        await load(harness, "11:30")
        await harness.deliver(.records(.cleared))
        #expect(glances(harness).isEmpty)
    }

    @Test func signingOutAndClearingWhatTheDeviceKeptCloseTheDay() async throws {
        let harness = root(app(Written()), at: "11:30")
        await load(harness, "11:30")
        harness.clearTrace()
        // Clear Saved Copies: what the widgets showed is taken back, and the records read again bring the day back.
        await harness.deliver(.records(.cleared))
        #expect(glances(harness).count == 1 && glances(harness)[0] == nil)
        harness.clearTrace()
        await harness.deliver(.records(.linked(LinkSnapshot(phase: .signedOut, server: TodayFixtures.server, generation: 1))))
        #expect(glances(harness).count == 1 && glances(harness)[0] == nil)
        // Signed out, the state may still move: nothing of the day is written.
        harness.clearTrace()
        await harness.deliver(.windowsRead(Windows(), requests: [], stale: []))
        await harness.deliver(.records(.linked(LinkSnapshot(phase: .signedOut, server: TodayFixtures.server, generation: 1, online: true))))
        #expect(glances(harness).isEmpty)
        // A launch that finds no session says so once.
        let fresh = root(app(Written()), at: "11:30")
        await fresh.deliver(.records(.linked(LinkSnapshot(phase: .signedOut))))
        #expect(glances(fresh).count == 1 && glances(fresh)[0] == nil)
    }

    @Test func aRunOfChangesIsWrittenOnceAfterAMomentAsTheDayAtThatInstant() async throws {
        let written = Written()
        let harness = root(app(written), at: "11:30", performsEffects: true)
        // What the root reads as it opens (nothing, with no folder) has answered before the day is laid over it.
        try await harness.until { harness in
            let state = await harness.state
            return state.notesRead && state.linked.loaded
        }
        try await harness.untilIdle()
        await load(harness, "11:30")
        // Six events moved the state, each asking for the day: none is written before its moment has passed.
        await harness.settle()
        #expect(await written.timelines.isEmpty)
        try await harness.until(advancing: 1) { _ in await written.timelines.count == 1 }
        let first = try #require(await written.timelines.first)
        #expect(first.writtenAt == TodayFixtures.at("11:30").addingTimeInterval(0.4))
        #expect(first.entries[0].now?.id == "row:task:t-vigil" && first.entries[0].at == first.writtenAt)
        #expect(first.entries.count > 8 && first.until != nil)
        // Another change, another day, once.
        var notes = try #require(await harness.state.notes)
        notes.added.append("typed")
        await harness.deliver(.noted(notes))
        try await harness.until(advancing: 1) { _ in await written.timelines.count == 2 }
        #expect(await written.timelines.count == 2)
        // Signing out takes it back without waiting.
        await harness.deliver(.records(.linked(LinkSnapshot(phase: .signedOut, server: TodayFixtures.server, generation: 1))))
        try await harness.until { _ in await written.timelines.count == 3 }
        let last = try #require(await written.timelines.last)
        #expect(last == .closed(at: last.writtenAt) && last.days(from: last.writtenAt).map(\.message) == [GlanceWords.closed])
    }
}
