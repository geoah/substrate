import Foundation
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateTesting
import Testing

@testable import TodayCore

// Next (proposal 111): what is in it, why, in what order, how each row
// ends, and the lines under it. Each rule is pinned on a day that holds
// only the tasks the test lays down, and the whole on the invented day.

private func engine(_ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) -> DayEngine {
    DayEngine(TodayPresenter.day(TodayFixtures.state(at: clock, edit: edit), now: TodayFixtures.at(clock), calendar: TodayFixtures.calendar))
}

private func pane(_ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) -> PanePresentation {
    TodayFixtures.present(TodayFixtures.state(at: clock, edit: edit), at: clock).pane
}

/// The invented day with its own tasks, suggestions and advice taken out
/// and `records` laid in their place: its projects, meetings, dossiers and
/// plan stay, so a rule reads exactly what the test gives it.
private func only(_ records: [Record], also: @escaping (inout TodayApp.State) -> Void = { _ in }) -> (inout TodayApp.State) -> Void {
    { state in
        for (key, record) in state.linked.records where record.kind == TodayKinds.task || record.kind == TodayKinds.advice {
            state.linked.records[key] = nil
        }
        state.notes?.added = []
        for record in records { state.linked.records[RecordFold.key(record.kind, record.id)] = record }
        also(&state)
    }
}

private func task(
    _ id: String, name: String = "A task", list: String? = nil, flag: String = "none", status: String = "open", day: Int = -5,
    _ extra: [String: JSONValue] = [:]
) -> Record {
    TodayFixtures.task(id, name, list: list, flag: flag, status: status, created: TodayFixtures.at("09:00", day: day), extra: extra)
}

/// An advice that a check wrote: someone is waiting. The check of an open
/// task, unless the task is a suggestion.
private func waiting(_ task: String, _ who: String = "Ana Lima, since Monday 16 November", open: Bool = true) -> Record {
    TodayFixtures.advice(task, "task", "It was asked for.", check: ["verdict": "show", "waiting": .string(who)], open: open)
}

/// What Next holds, as "id rule": the order a test pins.
private func held(_ engine: DayEngine) -> [String] { engine.nextEntries.map { "\($0.task.id) \($0.rule)" } }

private func reason(_ engine: DayEngine, _ id: String) -> String? { engine.nextEntries.first { $0.task.id == id }?.reason }

@Suite("Next", .timeLimit(.minutes(10)))
struct NextTests {
    // MARK: The rules

    @Test func ruleOneIsWhatIsDueTodayOrWasDueAndSaysItsRealDay() {
        let day = engine(
            "11:30",
            edit: only([
                task("today", ["dueDay": "2026-11-19"]), task("at-noon", ["dueAt": "2026-11-19T12:00:00Z"]),
                task("this-morning", ["dueAt": "2026-11-19T09:00:00Z"]), task("wednesday", ["dueDay": "2026-11-18"]),
                task("monday-at-five", ["dueAt": "2026-11-16T17:00:00Z"]), task("last-year", ["dueDay": "2025-12-30"]),
                task("tomorrow", ["dueDay": "2026-11-20"]), task("tomorrow-at-nine", ["dueAt": "2026-11-20T09:00:00Z"]), task("no-day"),
            ]))
        #expect(reason(day, "today") == "Due today" && reason(day, "at-noon") == "Due today at 12:00")
        #expect(reason(day, "this-morning") == "Was due today at 09:00")
        // A day that is past is said as its date, never as a day named from today, and with its year where that is another.
        #expect(reason(day, "wednesday") == "Was due Wed 18 Nov" && reason(day, "monday-at-five") == "Was due Mon 16 Nov")
        #expect(reason(day, "last-year") == "Was due Tue 30 Dec 2025")
        // What is due on another day, or on none, is not here by this rule.
        #expect(Set(day.nextEntries.map(\.task.id)) == ["today", "at-noon", "this-morning", "wednesday", "monday-at-five", "last-year"])
        #expect(day.nextEntries.allSatisfy { $0.rule == .due })
    }

    @Test func ruleTwoIsSomeoneWaitingByAnAdviceThatWasChecked() {
        let day = engine(
            "11:30",
            edit: only([
                task("asked"), waiting("asked"),
                // An advice written before checks, which says only its answer: nobody is known to wait.
                task("unchecked"), TodayFixtures.advice("unchecked", "task", "It was asked for.", open: true),
                // A check that could not tell, and one that found it done, say nothing of who waits.
                task("unsure"),
                TodayFixtures.advice(
                    "unsure", "task", "Unclear.", check: ["verdict": "unsure", "waiting": "Ana Lima, since Monday 16 November"], open: true),
                task("shown"), TodayFixtures.advice("shown", "task", "It is yours.", check: ["verdict": "show"], open: true),
                task("other-words"), waiting("other-words", "two people in the launch channel"),
            ]))
        // The advice's own words in the one frame a row says them in, the day written as a row writes one.
        #expect(reason(day, "asked") == "Ana is waiting since Mon 16 Nov")
        #expect(reason(day, "other-words") == "two people in the launch channel", "words in another shape are said as they are")
        #expect(Set(day.nextEntries.map(\.task.id)) == ["asked", "other-words"] && day.nextEntries.allSatisfy { $0.rule == .waiting })
        #expect(day.waits("Ana Lima and Ben Ortiz, since Monday 23 November") == "Ana and Ben are waiting since Mon 23 Nov")
        #expect(Words.shortDates("since Thursday 19 November, by March Hare") == "since Thu 19 Nov, by Mar Hare")
        #expect(day.waits("May Lee, since Saturday 5 December") == "May is waiting since Sat 5 Dec", "only the day is written short")
    }

    @Test func ruleTwoSaysWhoAskedAndWhenWhereTheAdviceHasThem() throws {
        // The advice names who asked and when, written by code from the message the task was made from (today 8).
        func asked(_ task: String, _ extra: [String: JSONValue], open: Bool = true) -> Record {
            var check: [String: JSONValue] = ["verdict": "show", "waiting": "Lena Brandt, since Tuesday 17 November"]
            for (key, value) in extra { check[key] = value }
            return TodayFixtures.advice(task, "task", "It was asked for.", check: check, open: open)
        }
        let day = engine(
            "11:30",
            edit: only([
                task("both"), asked("both", ["asker": "Lena Brandt", "askedAt": "2026-11-17T18:55:00Z"]),
                // Who, with no time of its own: when the task's own record says its words were said.
                task("origin", ["originAt": "2026-11-16T09:05:00Z"]), asked("origin", ["asker": "Lena Brandt"]),
                // With no time at all, and with nobody named, the check's own words stand.
                task("who-only"), asked("who-only", ["asker": "Lena Brandt"]),
                task("when-only"), asked("when-only", ["askedAt": "2026-11-17T18:55:00Z"]),
                task("last-year"), asked("last-year", ["asker": "andrei.popescu@example.com", "askedAt": "2025-12-30T09:05:00Z"]),
                task("suggested", status: "proposed"), asked("suggested", ["asker": "Lena Brandt", "askedAt": "2026-11-18T08:10:00Z"], open: false),
            ]))
        #expect(reason(day, "both") == "Lena asked Tue 17 Nov 18:55" && reason(day, "origin") == "Lena asked Mon 16 Nov 09:05")
        #expect(reason(day, "who-only") == "Lena is waiting since Tue 17 Nov" && reason(day, "when-only") == "Lena is waiting since Tue 17 Nov")
        // A name written as an address is said by its first word, and another year is said.
        #expect(reason(day, "last-year") == "Andrei asked Tue 30 Dec 2025 09:05")
        // One reading: a suggestion's row on its page, the reason of its row in Next and who waits on a project
        // say the same person and the same time.
        let suggestion = try #require(day.day.task("suggested"))
        #expect(reason(day, "suggested") == "Lena asked Wed 18 Nov 08:10")
        #expect(day.askedLine(suggestion).line == "Lena, Wed 18 Nov 08:10" && day.waiter(suggestion) == "Lena")
        #expect(day.asking(suggestion) == DayEngine.Asking(who: "Lena", person: nil, at: TodayFixtures.at("08:10", day: -1)))
        // The page of every open task says a task's reason in Next's words.
        guard case let .openTasks(page) = day.page(.openTasks) else { return #expect(Bool(false)) }
        #expect(page.groups.flatMap(\.rows).first { $0.id == "both" }?.line == "Lena asked Tue 17 Nov 18:55")
    }

    @Test func ruleThreeIsWhatIsOwedAtAMeetingTodayByItsDossier() {
        // The day's dossiers tie one task to the 1:1 with Tomas at 14:20 and one to the 19:30 call.
        let records = [task("p-tomas"), task("p-dataplatform"), task("nothing-owed")]
        let day = engine("11:30", edit: only(records))
        #expect(reason(day, "p-tomas") == "For your 14:20 with Tomas")
        #expect(reason(day, "p-dataplatform") == "For your 19:30, EU AI Act, Sprout, checkpoints")
        #expect(held(day) == ["p-tomas owed", "p-dataplatform owed"] || held(day) == ["p-dataplatform owed", "p-tomas owed"])
        // Once the meeting is over nothing is owed at it.
        let later = engine("16:35", edit: only(records))
        #expect(held(later) == ["p-dataplatform owed"])
        // Nor at a meeting the owner chose not to go to.
        let away = engine("11:30") { state in
            only(records)(&state)
            let key = RecordFold.key(TodayKinds.plan, "d20261119")
            let event = "\(TodayFixtures.eventKind)/euai"
            state.linked.records[key]?.properties["overlaps"] = .array([
                ["events": .array([.string(event), .string("\(TodayFixtures.eventKind)/groups")]), "chosen": .string("\(TodayFixtures.eventKind)/groups")]
            ])
            // The 20:00 sync starts at 19:45 here, so it shares time with the call, and the owner chose it.
            state.windows.meetings = state.windows.meetings.map { record in
                var record = record
                if record.id == "groups" { record.properties["at"] = TodayFixtures.ts("19:45") }
                return record
            }
        }
        #expect(away.attends(away.day.meeting("euai")!) == false && away.nextFacts.owed["p-dataplatform"] == nil)
        // The plan picked it all the same, so it is in Next by that rule and says so.
        #expect(reason(away, "p-dataplatform") == "On today's plan")
    }

    @Test func ruleFiveIsWhatThePlanPickedOrTheOwnerPutOnToday() {
        func records() -> [Record] {
            [task("t-lin"), task("typed", day: 0), task("moved", ["notBefore": TodayFixtures.ts("10:00")]), task("left-alone")]
        }
        let typed: (inout TodayApp.State) -> Void = { $0.notes?.added = ["typed"] }
        let day = engine("11:30", edit: only(records(), also: typed))
        #expect(reason(day, "t-lin") == "On today's plan", "the saved plan picked it")
        #expect(reason(day, "typed") == "You added it at 09:00" && reason(day, "moved") == "Moved to today")
        #expect(Set(day.nextEntries.map(\.task.id)) == ["t-lin", "typed", "moved"] && day.nextEntries.allSatisfy { $0.rule == .planned })
        // Before the plan is saved nothing is picked.
        #expect(reason(engine("08:20", edit: only(records(), also: typed)), "t-lin") == nil)
        // Moved to later today, it is not for now; from then on it is.
        let later = only([task("afternoon", ["notBefore": TodayFixtures.ts("16:30")])])
        #expect(engine("11:30", edit: later).nextEntries.isEmpty)
        #expect(reason(engine("16:35", edit: later), "afternoon") == "Moved to today")
    }

    @Test func ruleSixIsHisOwnHighFlagAndRuleSevenWhatWasPutOffTwice() {
        let day = engine(
            "11:30",
            edit: only([
                task("his", flag: "high"), task("the-assistants", flag: "high", ["prioritySetBy": "assistant"]), task("medium", flag: "medium"),
                task("once", ["deferrals": 1]), task("twice", ["deferrals": 2]), task("thrice", ["deferrals": 3]), task("often", ["deferrals": 12]),
            ]))
        // His flag puts it in Next and is no reason to write out: its stripe says it.
        #expect(reason(day, "his") == nil && day.nextEntries.contains { $0.task.id == "his" && $0.rule == .flagged })
        // A flag the assistant set is its reading, not his words: it puts nothing in Next.
        #expect(reason(day, "the-assistants") == nil && reason(day, "medium") == nil && reason(day, "once") == nil)
        #expect(reason(day, "twice") == "Put off twice" && reason(day, "thrice") == "Put off three times" && reason(day, "often") == "Put off twelve times")
        #expect(held(day).first == "his flagged" && Set(held(day).dropFirst()) == ["twice putOff", "thrice putOff", "often putOff"])
    }

    @Test func rulesFourAndEightAreNamedAndSayNothingYet() {
        // A session that asked something, and someone waited on who has gone quiet: what they read is another
        // part of the build. Each is a case in its place in the order, and its branch of `says` is where it lands.
        #expect(NextRule.allCases.map(\.rawValue) == [1, 2, 3, 4, 5, 6, 7, 8])
        #expect(NextRule.allCases == [.due, .waiting, .owed, .session, .planned, .flagged, .putOff, .quiet] && NextRule.due < .waiting)
        let day = engine("11:30")
        for task in day.day.tasks {
            #expect(day.says(.session, of: task, with: day.nextFacts) == nil && day.says(.quiet, of: task, with: day.nextFacts) == nil)
            #expect(!day.heldElsewhere(task))
        }
    }

    @Test func noReasonNamesADayFromToday() {
        // "Was due Mon 30 Nov", never "yesterday": at every moment the invented day is drawn, heavy or not.
        var said: [String] = []
        for fixture in TodayFixtures.all {
            said += fixture.app.pane.next.rows.compactMap(\.row.line)
            if case let .openTasks(page) = fixture.app.page(.openTasks) { said += page.groups.flatMap(\.rows).compactMap(\.line) }
        }
        #expect(said.count > 200)
        for line in said {
            for word in ["yesterday", "tomorrow", "last week", "days ago"] { #expect(!line.lowercased().contains(word), "\(line)") }
        }
        #expect(said.contains("Was due Wed 18 Nov") && said.contains("Was due Mon 16 Nov") && said.contains("Comes back Mon 23 Nov"))
    }

    // MARK: The order

    @Test func aThingIsListedOnceUnderItsFirstRule() {
        // Due today, waited on, on the plan, flagged High and put off: it is one row, and says the first.
        let day = engine("11:30", edit: only([task("t-lin", flag: "high", ["dueDay": "2026-11-19", "deferrals": 4]), waiting("t-lin")]))
        #expect(held(day) == ["t-lin due"] && reason(day, "t-lin") == "Due today")
        let pane = pane("11:30", edit: only([task("t-lin", flag: "high", ["dueDay": "2026-11-19", "deferrals": 4]), waiting("t-lin")]))
        #expect(pane.items.filter { $0.id == "row:task:t-lin" }.count == 1)
    }

    @Test func theOrderIsHisHighFlagThenTheRuleThenTheTieBreaks() {
        let day = engine(
            "11:30",
            edit: only([
                // His High flag stands above every task he did not flag so, whatever its rule.
                task("high-put-off", flag: "high", ["deferrals": 2]), task("high-due", flag: "high", ["dueDay": "2026-11-19"]),
                task("high-only", flag: "high"),
                // Then the rules in their order.
                task("due", ["dueDay": "2026-11-19"]), task("waited"), waiting("waited"), task("p-tomas"), task("t-lin"),
                task("put-off", ["deferrals": 2]),
            ]))
        #expect(
            held(day) == [
                "high-due due", "high-only flagged", "high-put-off flagged", "due due", "waited waiting", "p-tomas owed", "t-lin planned",
            ], "seven: the one only put off is left out")
        // Within one rule: a flagged project's task first, then Medium before Low before none, then the most recent.
        let ties = engine(
            "11:30",
            edit: only([
                task("none-old", ["dueDay": "2026-11-19"]), task("none-new", day: -1, ["dueDay": "2026-11-19"]),
                task("low", flag: "low", ["dueDay": "2026-11-19"]), task("medium", flag: "medium", ["dueDay": "2026-11-19"]),
                // Bastion has no flag; Hiring is flagged Medium.
                task("on-bastion-medium", list: "bastion", flag: "medium", day: -2, ["dueDay": "2026-11-19"]),
                task("on-hiring", list: "hiring", ["dueDay": "2026-11-19"]), task("on-hiring-low", list: "hiring", flag: "low", ["dueDay": "2026-11-19"]),
            ]))
        #expect(ties.nextEntries.map(\.task.id) == ["on-hiring-low", "on-hiring", "on-bastion-medium", "medium", "low", "none-new", "none-old"])
        // A High flag the assistant set is not his: the task stands by its rule, and first among the flags there.
        let read = engine(
            "11:30",
            edit: only([
                task("its-high", flag: "high", ["prioritySetBy": "assistant", "deferrals": 2]), task("medium", flag: "medium", ["deferrals": 2]),
                task("due", ["dueDay": "2026-11-19"]),
            ]))
        #expect(held(read) == ["due due", "its-high putOff", "medium putOff"])
    }

    @Test func nextHoldsAtMostSevenAndAtMostThreeSuggestionsAndThoseOnlyWhereSomeoneWaits() {
        var records: [Record] = []
        for index in 1 ... 5 {
            records += [task("s\(index)", status: "proposed", day: -index), waiting("s\(index)", open: false)]
        }
        // An unchecked suggestion nobody waits on is not in Next whatever else is true of it.
        records += [task("s-due", flag: "high", status: "proposed", ["dueDay": "2026-11-19", "deferrals": 3])]
        let few = engine("11:30", edit: only(records + [task("open", ["deferrals": 2])]))
        #expect(held(few) == ["s5 waiting", "s4 waiting", "s3 waiting", "open putOff"], "the three that have waited longest, and room left for the rest")
        // Ten open tasks with a reason: seven.
        let many = engine("11:30", edit: only(records + (1 ... 10).map { task("t\($0)", day: -$0, ["dueDay": "2026-11-19"]) }))
        #expect(many.nextEntries.count == DayEngine.nextLimit && many.nextCandidates(with: many.nextFacts).count == 15)
        #expect(many.nextEntries.map(\.task.id) == ["t1", "t2", "t3", "t4", "t5", "t6", "t7"])
        // A suggestion's flag is what the assistant suggests, so it never stands with his High.
        let flagged = engine(
            "11:30", edit: only([task("s", flag: "high", status: "proposed"), waiting("s", open: false), task("due", ["dueDay": "2026-11-19"])]))
        #expect(held(flagged) == ["due due", "s waiting"])
        // One the assistant would drop, and one answered in words, are not offered.
        let dropped = engine(
            "11:30",
            edit: only([
                task("gone", status: "proposed"),
                TodayFixtures.advice("gone", "dismiss", "Past acting on.", check: ["verdict": "drop", "waiting": "Ana Lima, since Monday 16 November"]),
            ]))
        #expect(dropped.nextEntries.isEmpty)
    }

    @Test func ruleOneHoldsCheckedSuggestionsThatAreDueAheadOfWaitingTasks() throws {
        // 1. A checked suggestion due today surfaces ahead of older open and proposed waiting tasks.
        var records: [Record] = []
        for index in 1 ... 6 {
            records += [task("w\(index)", day: -(11 - index)), waiting("w\(index)")]
        }
        records += [
            task("sw1", status: "proposed", day: -4), waiting("sw1", open: false),
            task("sw2", status: "proposed", day: -3), waiting("sw2", open: false),
            task("s-today", status: "proposed", day: 0, ["dueDay": "2026-11-19"]),
            waiting("s-today", "Alex Papadopoulos, since Thursday 19 November", open: false),
        ]
        let surface = engine("11:30", edit: only(records))
        #expect(surface.nextEntries.first?.task.id == "s-today" && surface.nextEntries.first?.rule == .due)
        #expect(reason(surface, "s-today") == "Due today")
        let entry = try #require(surface.nextEntries.first)
        let rendered = surface.nextRow(entry)
        #expect(rendered.rule == .due && rendered.row.glyph == .moss && rendered.row.line == "Due today" && !rendered.row.lineInCard)
        guard case let .heard(heard) = rendered.row.body else {
            Issue.record("expected heard card")
            return
        }
        #expect(heard.waiting != nil)

        // 2. Checked proposed due without `waiting` (self-commitment), overdue dueDay < today, and timed dueAt today.
        let dueOnly = engine(
            "11:30",
            edit: only([
                task("self-today", status: "proposed", day: 0, ["dueDay": "2026-11-19"]),
                TodayFixtures.advice("self-today", "task", "You committed to call today.", check: ["verdict": "show"]),
                task("self-overdue", status: "proposed", day: -2, ["dueDay": "2026-11-18"]),
                TodayFixtures.advice("self-overdue", "task", "Asked for Wednesday.", check: ["verdict": "show"]),
                task("self-timed", status: "proposed", day: 0, ["dueAt": "2026-11-19T12:00:00Z"]),
                TodayFixtures.advice("self-timed", "task", "By noon.", check: ["verdict": "show"]),
            ]))
        #expect(reason(dueOnly, "self-today") == "Due today")
        #expect(reason(dueOnly, "self-overdue") == "Was due Wed 18 Nov")
        #expect(reason(dueOnly, "self-timed") == "Due today at 12:00")
        #expect(dueOnly.nextEntries.allSatisfy { $0.rule == .due })

        // 3. Unchecked, pre-check, unsure, dropped, answered-in-words, and future due suggestions do not enter under .due.
        let gated = engine("11:30") { state in
            only([
                task("s-unchecked", status: "proposed", ["dueDay": "2026-11-19"]),
                task("s-precheck", status: "proposed", ["dueDay": "2026-11-19"]),
                TodayFixtures.advice("s-precheck", "task", "Pre-check only."),
                task("s-unsure", status: "proposed", ["dueDay": "2026-11-19"]),
                TodayFixtures.advice("s-unsure", "task", "Unclear.", check: ["verdict": "unsure"]),
                task("s-drop", status: "proposed", ["dueDay": "2026-11-19"]),
                TodayFixtures.advice("s-drop", "dismiss", "Not yours.", check: ["verdict": "drop"]),
                task("s-settled", status: "proposed", ["dueDay": "2026-11-19"]),
                TodayFixtures.advice("s-settled", "done", "Already done.", check: ["verdict": "settled"]),
                task("s-merge", status: "proposed", ["dueDay": "2026-11-19"]),
                TodayFixtures.advice("s-merge", "dismiss", "Already tracked.", check: ["verdict": "merge"]),
                task("s-answered", status: "proposed", day: -1, ["dueDay": "2026-11-19"]),
                TodayFixtures.advice("s-answered", "task", "Confirmed.", check: ["verdict": "show"]),
                task("s-tomorrow-only", status: "proposed", ["dueDay": "2026-11-20"]),
                TodayFixtures.advice("s-tomorrow-only", "task", "Due tomorrow.", check: ["verdict": "show"]),
                task("s-tomorrow-wait", status: "proposed", ["dueDay": "2026-11-20"]),
                waiting("s-tomorrow-wait", "Tomas Varga, since Tuesday 17 November", open: false),
            ])(&state)
            let told = Record(
                id: "c-s-answered", kind: TodayKinds.correction,
                properties: ["subject": ["ref": .string("\(TodayKinds.task)/s-answered")], "text": "Close it."],
                version: 1, createdAt: TodayFixtures.stamp(TodayFixtures.at("10:00")))
            state.linked.records[RecordFold.key(told.kind, told.id)] = told
        }
        #expect(held(gated) == ["s-tomorrow-wait waiting"])
        #expect(reason(gated, "s-tomorrow-wait") == "Due Fri 20 Nov, Tomas is waiting")

        // 4. Within .due: own High open > open on flagged project > open on plain project > checked proposed on flagged project > checked proposed on plain project (newest heard first) > open .waiting.
        let ordered = engine(
            "11:30",
            edit: only([
                task("open-waiting", day: -4), waiting("open-waiting"),
                task("prop-old", status: "proposed", day: -2, ["dueDay": "2026-11-19"]),
                TodayFixtures.advice("prop-old", "task", "Checked.", check: ["verdict": "show"]),
                task("prop-high-new", flag: "high", status: "proposed", day: 0, ["dueDay": "2026-11-19"]),
                TodayFixtures.advice("prop-high-new", "task", "Checked.", check: ["verdict": "show"]),
                task("prop-flagged", list: "hiring", status: "proposed", day: -3, ["dueDay": "2026-11-19"]),
                TodayFixtures.advice("prop-flagged", "task", "Checked.", check: ["verdict": "show"]),
                task("open-plain", day: -4, ["dueDay": "2026-11-19"]),
                task("open-flagged", list: "hiring", day: -4, ["dueDay": "2026-11-19"]),
                task("own-high", flag: "high", day: -4, ["dueDay": "2026-11-19"]),
            ]))
        #expect(
            held(ordered) == [
                "own-high due", "open-flagged due", "open-plain due",
                "prop-flagged due", "prop-high-new due", "prop-old due",
                "open-waiting waiting",
            ])

        // 5. Checked proposed due tasks still respect the 3-suggestion cap (`nextSuggestions = 3`).
        let capped = engine(
            "11:30",
            edit: only([
                task("p1", status: "proposed", day: -1, ["dueDay": "2026-11-19"]),
                TodayFixtures.advice("p1", "task", "Checked.", check: ["verdict": "show"]),
                task("p2", status: "proposed", day: -2, ["dueDay": "2026-11-19"]),
                TodayFixtures.advice("p2", "task", "Checked.", check: ["verdict": "show"]),
                task("p3", status: "proposed", day: -3, ["dueDay": "2026-11-19"]),
                TodayFixtures.advice("p3", "task", "Checked.", check: ["verdict": "show"]),
                task("p4", status: "proposed", day: -4, ["dueDay": "2026-11-19"]),
                TodayFixtures.advice("p4", "task", "Checked.", check: ["verdict": "show"]),
                task("w1", day: -6), waiting("w1"),
                task("w2", day: -5), waiting("w2"),
                task("w3", day: -4), waiting("w3"),
                task("w4", day: -3), waiting("w4"),
            ]))
        #expect(ids(capped.nextSplit.rows) == ["p1", "p2", "p3", "w1", "w2", "w3", "w4"])
        #expect(ids(capped.nextSplit.more) == ["p4"])
    }

    @Test func olderUnflaggedTasksAreDemotedBehindFreshAndPriorityFlaggedItems() {
        // 1. Unflagged .waiting task older than 7 days is demoted behind fresh .waiting (open & proposed),
        //    .owed, .planned, .putOff, and active Rule 4 sessions.
        let asked = session("asked", "waiting", at: "10:45")
        let demoted = engine(
            "11:30",
            edit: only([
                task("stale-wait", day: -20), waiting("stale-wait"),
                task("fresh-open", day: -2), waiting("fresh-open"),
                task("fresh-prop", status: "proposed", day: -1), waiting("fresh-prop", open: false),
                task("p-tomas"),
                task("t-lin"),
                task("put-off", day: -2, ["deferrals": 2]),
                asked,
            ]))
        #expect(
            ids(demoted.nextOrdered(with: demoted.nextFacts)) == [
                "fresh-open", "fresh-prop", "p-tomas", "session asked", "t-lin", "put-off", "stale-wait",
            ])

        // 2. Same > 7d .waiting task WITH an owner priority flag (medium, low, high) is NOT demoted.
        let flagged = engine(
            "11:30",
            edit: only([
                task("stale-medium", flag: "medium", day: -20), waiting("stale-medium"),
                task("stale-low", flag: "low", day: -25), waiting("stale-low"),
                task("stale-high", flag: "high", day: -30), waiting("stale-high"),
                task("fresh-open", day: -2), waiting("fresh-open"),
                task("p-tomas"),
            ]))
        #expect(
            ids(flagged.nextOrdered(with: flagged.nextFacts)) == [
                "stale-high", "stale-low", "stale-medium", "fresh-open", "p-tomas",
            ])

        // 3. Unflagged .due task overdue > 7 days is demoted behind fresh due/waiting/planned tasks,
        //    whereas a task created 30 days ago that is due today or 3 days overdue is NOT demoted.
        let dueOrder = engine(
            "11:30",
            edit: only([
                task("very-overdue", day: -20, ["dueDay": "2026-11-10"]),
                task("old-due-today", day: -30, ["dueDay": "2026-11-19"]),
                task("few-days-late", day: -10, ["dueDay": "2026-11-16"]),
                task("fresh-wait", day: -2), waiting("fresh-wait"),
                task("t-lin"),
            ]))
        #expect(
            ids(dueOrder.nextOrdered(with: dueOrder.nextFacts)) == [
                "few-days-late", "old-due-today", "fresh-wait", "t-lin", "very-overdue",
            ])

        // 4. Multiple stale unflagged .waiting tasks sort newest-first (9d before 60d).
        let multiStale = engine(
            "11:30",
            edit: only([
                task("old-60", day: -60), waiting("old-60"),
                task("old-9", day: -9), waiting("old-9"),
                task("old-30", day: -30), waiting("old-30"),
            ]))
        #expect(multiStale.nextEntries.map(\.task.id) == ["old-9", "old-30", "old-60"])
    }

    // MARK: When Next holds more

    /// A session as its host's reader writes it, last active at `clock`.
    private func session(_ id: String, _ state: String, at clock: String, day: Int = 0) -> Record {
        Record(
            id: id, kind: TodayKinds.session,
            properties: [
                "name": .string("Session \(id)"), "tool": "Agent", "host": "studio", "state": .string(state),
                "at": TodayFixtures.ts(clock, day: day), "question": "Which of the two?", "url": .string("https://agents.example.com/s/\(id)"),
            ], version: 1)
    }

    /// The things of a split, as "id" for a task and "session id" for a session.
    private func ids(_ things: [DayEngine.NextThing]) -> [String] {
        things.map { thing in
            switch thing {
            case let .task(entry): entry.task.id
            case let .session(session): "session " + session.id
            }
        }
    }

    @Test func nextSaysWhenItHoldsMoreAndItsLineOpensToThemInNextsOwnOrder() throws {
        // Ten tasks are due today: seven are rows of Next, and the other three stand behind one line under them.
        let records = (1 ... 10).map { task("t\($0)", name: "Task \($0)", day: -$0, ["dueDay": "2026-11-19"]) }
        let shown = pane("11:30", edit: only(records))
        #expect(shown.next.rows.map(\.row.id) == (1 ... 7).map { "task:t\($0)" })
        let more = try #require(shown.next.more)
        #expect(more.title == "More that needs you, 3" && more.rows.map(\.row.id) == ["task:t8", "task:t9", "task:t10"])
        // Each is the row Next would hold: why it is there, its tick and its menu.
        for row in more.rows {
            #expect(row.rule == .due && row.row.line == "Due today" && row.row.state == .next && row.row.menu.map(\.title) == ["Done", "Won't do"])
            guard case let .tick(tick) = row.row.trailing else {
                Issue.record("\(row.id) does not end with its tick")
                continue
            }
            #expect(tick.command == .done(String(row.row.id.dropFirst("task:".count))))
        }
        // They are no things of the day as one column draws it closed, so a widget lists none of them; a window
        // that selects rows selects among them, after Next's own.
        #expect(!shown.items.contains { $0.id == "row:task:t8" } && shown.next.items.count == shown.next.rows.count + shown.next.lines.count)
        #expect(shown.nextRows.map(\.id) == (1 ... 10).map { "task:t\($0)" })
        // The door on Next's head still counts all ten: what is behind the line is among every open task.
        #expect(shown.next.lines.isEmpty && shown.next.door?.title == "All tasks, 10")
        // With seven things or fewer nothing is behind a line, and the eighth is one.
        #expect(pane("11:30", edit: only(Array(records.prefix(7)))).next.more == nil)
        #expect(pane("11:30", edit: only(Array(records.prefix(8)))).next.more?.title == "More that needs you, 1")
        // Ticked from behind the line, a thing is finished as from any row: the count follows.
        let ticked = pane("11:30", edit: only(Array(records.dropLast())))
        #expect(ticked.next.more?.title == "More that needs you, 2" && ticked.next.more?.rows.map(\.row.id) == ["task:t8", "task:t9"])
    }

    @Test func aSessionThatAskedAndATaskOnTodaysPlanKeepTheirRowsAndSuggestedTasksGiveWayFirst() throws {
        // Four tasks someone waits for, three suggested ones someone waits for, a session that asked something
        // (rule 4) and the task the saved plan picked (rule 5): nine, in that order.
        var records: [Record] = []
        for index in 1 ... 4 { records += [task("w\(index)", day: index - 7), waiting("w\(index)")] }
        for index in 1 ... 3 { records += [task("s\(index)", status: "proposed", day: index - 5), waiting("s\(index)", open: false)] }
        let asked = session("asked", "waiting", at: "10:45")
        let day = engine("11:30", edit: only(records + [task("t-lin"), asked]))
        #expect(ids(day.nextOrdered(with: day.nextFacts)) == ["w1", "w2", "w3", "w4", "s1", "s2", "s3", "session asked", "t-lin"])
        // The first seven would leave the session and the plan's task out. Each takes the place of a suggested
        // task, the last of them first, and Next stays in its own order.
        let split = day.nextSplit
        #expect(ids(split.rows) == ["w1", "w2", "w3", "w4", "s1", "session asked", "t-lin"])
        #expect(ids(split.more) == ["s2", "s3"] && day.nextThings == split.rows)
        let shown = pane("11:30", edit: only(records + [task("t-lin"), asked]))
        #expect(shown.next.rows.map(\.row.id) == ["task:w1", "task:w2", "task:w3", "task:w4", "heard:s1", "session:asked", "task:t-lin"])
        #expect(shown.next.more?.title == "More that needs you, 2" && shown.next.more?.rows.map(\.row.id) == ["heard:s2", "heard:s3"])
        #expect(shown.next.rows.last?.row.line == "On today's plan" && shown.next.rows[5].row.line == "Asked you something today 10:45")
        // With neither, the three suggestions have their rows and nothing is behind a line.
        let plain = engine("11:30", edit: only(records)).nextSplit
        #expect(ids(plain.rows) == ["w1", "w2", "w3", "w4", "s1", "s2", "s3"] && plain.more.isEmpty)

        // With no suggested task among the rows, a session that asked still has a row: the last thing with no
        // claim gives way to it. The invented day's plan picked thirteen tasks, more than Next has rows, so its
        // task takes no row from a task the owner took on: it is behind the line, in its place in Next's order.
        let due = (1 ... 7).map { task("d\($0)", day: -$0, ["dueDay": "2026-11-19"]) }
        let crowded = engine("11:30", edit: only(due + [task("t-lin"), asked])).nextSplit
        #expect(day.nextFacts.picked.count > DayEngine.nextLimit)
        #expect(ids(crowded.rows) == ["d1", "d2", "d3", "d4", "d5", "d6", "session asked"] && ids(crowded.more) == ["d7", "t-lin"])
        #expect(crowded.rows.map { day.rowClaim($0, with: day.nextFacts) }.last == .always)

        // The tasks of a plan no longer than Next take a row with no claim too. With one task picked, as on the
        // day this was found, that task and the session both have rows, and the last two things with no claim
        // are behind the line.
        func withPlan(_ records: [Record], picks: [String]) -> DayEngine {
            engine("11:30") { state in
                only(records)(&state)
                state.linked.records[RecordFold.key(TodayKinds.plan, "d20261119")]?.properties["picked"] = .array(
                    picks.map { .string("\(TodayKinds.task)/\($0)") })
            }
        }
        let one = withPlan(due + [task("t-lin"), asked], picks: ["t-lin"]).nextSplit
        #expect(ids(one.rows) == ["d1", "d2", "d3", "d4", "d5", "session asked", "t-lin"] && ids(one.more) == ["d6", "d7"])
        // Three picked, and the session: four of the seven rows are theirs, in Next's own order.
        let three = withPlan(due + (1 ... 3).map { task("p\($0)", day: -$0) } + [asked], picks: ["p1", "p2", "p3"]).nextSplit
        #expect(ids(three.rows) == ["d1", "d2", "d3", "session asked", "p1", "p2", "p3"] && ids(three.more) == ["d4", "d5", "d6", "d7"])
        // Seven picked, all of them open, and the session: the session has its row, six of the plan's have theirs,
        // and the seventh finds nothing to give way.
        let seven = withPlan(due + (1 ... 7).map { task("p\($0)", day: -$0) } + [asked], picks: (1 ... 7).map { "p\($0)" }).nextSplit
        #expect(ids(seven.rows) == ["session asked", "p1", "p2", "p3", "p4", "p5", "p6"])
        #expect(ids(seven.more) == ["d1", "d2", "d3", "d4", "d5", "d6", "d7", "p7"])

        // A session that ended with nobody looking is in Next by the same rule, and has no claim: it is behind
        // the line, where it is still one tap away.
        let ended = session("ended", "finished", at: "09:08")
        let unseen = pane("11:30", edit: only(due + [ended]))
        #expect(unseen.next.rows.map(\.row.id) == (1 ... 7).map { "task:d\($0)" })
        let behind = try #require(unseen.next.more)
        #expect(behind.title == "More that needs you, 1" && behind.rows.map(\.row.id) == ["session:ended"])
        #expect(behind.rows[0].rule == .session && behind.rows[0].row.trailing == .opens && behind.rows[0].row.line == "Finished today 09:08")

        // A plan that picked more than Next holds does not empty Next of what else needs the owner: its tasks
        // take the suggested tasks' rows and no others, and the rest of them are behind the line.
        let picks = (1 ... 8).map { task("p\($0)", day: -$0) }
        var mixed: [Record] = picks + [asked]
        for index in 1 ... 5 { mixed += [task("w\(index)", day: index - 7), waiting("w\(index)")] }
        for index in 1 ... 3 { mixed += [task("s\(index)", status: "proposed", day: index - 5), waiting("s\(index)", open: false)] }
        let planned = engine("11:30") { state in
            only(mixed)(&state)
            state.linked.records[RecordFold.key(TodayKinds.plan, "d20261119")]?.properties["picked"] = .array(
                (1 ... 8).map { .string("\(TodayKinds.task)/p\($0)") })
        }
        let full = planned.nextSplit
        // Five someone waits for, then the session and the first of the plan's in the places of the suggested ones.
        #expect(ids(full.rows) == ["w1", "w2", "w3", "w4", "w5", "session asked", "p1"])
        #expect(ids(full.more) == ["s1", "s2", "s3", "p2", "p3", "p4", "p5", "p6", "p7", "p8"])
        #expect(planned.rowClaim(full.rows[6], with: planned.nextFacts) == .planned && planned.rowClaim(full.rows[0], with: planned.nextFacts) == .none)
    }

    @Test func staleWaitingSessionsDropClaimAndDemoteBehindFreshSuggestions() {
        let oldSession = session("stale", "waiting", at: "10:00", day: -10)
        var records: [Record] = [oldSession]
        for index in 1 ... 5 { records += [task("d\(index)", day: 0, ["dueDay": "2026-11-19"])] }
        for index in 1 ... 3 {
            records += [
                task("s\(index)", status: "proposed", day: 0, ["dueDay": "2026-11-19"]),
                TodayFixtures.advice("s\(index)", "task", "Due today.", check: ["verdict": "show"]),
            ]
        }
        let day = engine("11:30", edit: only(records))
        let split = day.nextSplit
        #expect(day.rowClaim(.session(day.sessions.first!), with: day.nextFacts) == .none)
        #expect(ids(split.rows) == ["d1", "d2", "d3", "d4", "d5", "s1", "s2"])
        #expect(ids(split.more) == ["s3", "session stale"])
    }

    @Test func theLineOpensToTwentyAtMostAndASessionIsNeverTheOneLeftOut() throws {
        // Thirty tasks due today and a session that ended unseen: seven rows, and twenty behind the line.
        let due = (1 ... 30).map { task("d\($0)", day: -$0, ["dueDay": "2026-11-19"]) }
        let many = pane("11:30", edit: only(due))
        #expect(many.next.rows.count == 7 && many.next.more?.rows.count == DayEngine.moreLimit)
        #expect(many.next.more?.title == "More that needs you, 20", "the line counts what it lists")
        #expect(many.next.more?.rows.map(\.row.id) == (8 ... 27).map { "task:d\($0)" })
        // A task past the twentieth is on the page of every open task still. A session is in no other list, so
        // it is a task that is left out for it.
        let day = engine("11:30", edit: only(due + [session("ended", "finished", at: "09:08")]))
        let split = day.nextSplit
        #expect(split.more.count == DayEngine.moreLimit && ids(split.more).last == "session ended")
        #expect(Array(ids(split.more).dropLast()) == (8 ... 26).map { "d\($0)" })
        guard case let .openTasks(page) = day.page(.openTasks) else { return #expect(Bool(false)) }
        #expect(page.groups.flatMap(\.rows).contains { $0.id == "d30" })
    }

    @Test func whatIsOwedAtAMeetingAboutToStartIsNoRowOfNextAndNoneOfWhatIsBehindItsLine() throws {
        // Eight minutes before the 1:1 with Tomas: five tasks due today, the one his dossier ties to the meeting,
        // and four put off twice. Ten have a reason. The one that is owed stands above its meeting and costs Next
        // no row: Next's seven are the five and two of the four, and the other two are behind the line.
        let records =
            (1 ... 5).map { task("d\($0)", day: -$0, ["dueDay": "2026-11-19"]) } + [task("p-tomas")]
            + (1 ... 4).map { task("o\($0)", day: -$0, ["deferrals": 2]) }
        let shown = pane("14:12", edit: only(records))
        // What is owed stands directly above its meeting, once.
        let above = shown.above.map(\.id)
        let meeting = try #require(above.firstIndex(of: "meeting:tomas"))
        #expect(above[meeting - 1] == "row:task:p-tomas")
        #expect(shown.next.rows.map(\.row.id) == ["task:d1", "task:d2", "task:d3", "task:d4", "task:d5", "task:o1", "task:o2"])
        let more = try #require(shown.next.more)
        #expect(more.title == "More that needs you, 2" && more.rows.map(\.row.id) == ["task:o3", "task:o4"])
        let everywhere = above + shown.next.rows.map { "row:" + $0.row.id } + more.rows.map { "row:" + $0.row.id }
        #expect(everywhere.filter { $0 == "row:task:p-tomas" }.count == 1)
        // A window that selects rows selects it first, then Next's own, then what is behind the line.
        #expect(
            shown.nextRows.map(\.id) == ["task:p-tomas", "task:d1", "task:d2", "task:d3", "task:d4", "task:d5", "task:o1", "task:o2", "task:o3", "task:o4"])
        // Eleven minutes before, the meeting is in Today and the task is a row of Next like any other: the
        // sixth of its seven, with three behind the line.
        let before = pane("14:09", edit: only(records))
        #expect(before.next.rows.map(\.row.id) == ["task:d1", "task:d2", "task:d3", "task:d4", "task:d5", "task:p-tomas", "task:o1"])
        #expect(before.next.more?.rows.map(\.row.id) == ["task:o2", "task:o3", "task:o4"] && !before.above.contains { $0.id == "row:task:p-tomas" })
    }

    @Test func whatIsOwedStandsAboveItsMeetingWhenSevenThingsOutrankIt() throws {
        // Seven tasks due today, and the one the dossier ties to the 1:1 that starts in eight minutes. By Next's
        // order the seven are the due ones and the owed task is the eighth: it stands above its meeting all the
        // same, Next keeps its seven, and nothing is behind a line.
        let records = (1 ... 7).map { task("d\($0)", day: -$0, ["dueDay": "2026-11-19"]) } + [task("p-tomas")]
        let day = engine("14:12", edit: only(records))
        #expect(ids(day.nextOrdered(with: day.nextFacts)) == ["d1", "d2", "d3", "d4", "d5", "d6", "d7", "p-tomas"])
        let shown = day.pane
        let above = shown.above.map(\.id)
        let meeting = try #require(above.firstIndex(of: "meeting:tomas"))
        #expect(meeting > 0 && above[meeting - 1] == "row:task:p-tomas", "\(above)")
        #expect(shown.next.rows.map(\.row.id) == (1 ... 7).map { "task:d\($0)" } && shown.next.more == nil)
        // The engine's own split is Next's: what is owed is of neither part.
        let parts = day.nextParts(above: day.meetingLines.above)
        #expect(parts.owed.mapValues { $0.map(\.task.id) } == ["tomas": ["p-tomas"]])
        #expect(ids(parts.rows) == ["d1", "d2", "d3", "d4", "d5", "d6", "d7"] && parts.more.isEmpty)
        #expect(ids(day.nextSplit.rows) == ids(parts.rows) && day.nextSplit.more.isEmpty)
        // What reads the tasks to work on now (a project that needs the owner) reads it with Next's, in Next's order.
        #expect(day.nextEntries.map(\.task.id) == ["d1", "d2", "d3", "d4", "d5", "d6", "d7", "p-tomas"])
        // Eleven minutes before, it is what is behind the line, since seven things outrank it.
        let before = pane("14:09", edit: only(records))
        #expect(before.next.more?.rows.map(\.row.id) == ["task:p-tomas"] && !before.above.contains { $0.id == "row:task:p-tomas" })
    }

    @Test func aSavedPlanDoesNotTakeWhatIsOwedFromAboveItsMeeting() throws {
        // Five tasks due today, the one owed at the 1:1 that starts in eight minutes, and a saved plan of three.
        // The plan is no longer than Next, so its three have rows; they take them from a task with no claim, and
        // never the place of what is owed, which stands above its meeting.
        let records =
            (1 ... 5).map { task("d\($0)", day: -$0, ["dueDay": "2026-11-19"]) } + [task("p-tomas")] + (1 ... 3).map { task("q\($0)", day: -$0) }
        let planned: (inout TodayApp.State) -> Void = { state in
            only(records)(&state)
            state.linked.records[RecordFold.key(TodayKinds.plan, "d20261119")]?.properties["picked"] = .array(
                (1 ... 3).map { .string("\(TodayKinds.task)/q\($0)") })
        }
        let shown = pane("14:12", edit: planned)
        let above = shown.above.map(\.id)
        let meeting = try #require(above.firstIndex(of: "meeting:tomas"))
        #expect(meeting > 0 && above[meeting - 1] == "row:task:p-tomas", "\(above)")
        #expect(shown.next.rows.map(\.row.id) == ["task:d1", "task:d2", "task:d3", "task:d4", "task:q1", "task:q2", "task:q3"])
        let more = try #require(shown.next.more)
        #expect(more.title == "More that needs you, 1" && more.rows.map(\.row.id) == ["task:d5"])
        // The invented day's own plan picked none of the three, so they have no reason to be in Next: it holds the
        // five, nothing is behind a line, and the owed task stands above its meeting.
        let plain = pane("14:12", edit: only(records))
        #expect(plain.next.rows.map(\.row.id) == (1 ... 5).map { "task:d\($0)" } && plain.next.more == nil)
        #expect(plain.above.contains { $0.id == "row:task:p-tomas" })
    }

    @Test func inEveryFixtureWhatIsBehindTheLineIsCountedAndListedOnce() {
        var lines = 0
        for fixture in TodayFixtures.all {
            let pane = fixture.app.pane
            let rows = pane.next.rows.map(\.row.id)
            let more = pane.next.more?.rows.map(\.row.id) ?? []
            #expect(rows.count <= DayEngine.nextLimit && more.count <= DayEngine.moreLimit && Set(rows).isDisjoint(with: more), "\(fixture.name)")
            #expect(Set(more).count == more.count && more.allSatisfy { id in !pane.items.contains { $0.id == "row:" + id } }, "\(fixture.name)")
            if let line = pane.next.more {
                lines += 1
                #expect(line.title == "More that needs you, \(more.count)" && !more.isEmpty, "\(fixture.name)")
            }
        }
        // The heavy day has more with a reason than Next has rows.
        #expect(lines > 0)
    }

    @Test func aStepStandsAsItselfOnlyWhenItIsDueOrPutOnToday() {
        func step(_ id: String, _ extra: [String: JSONValue] = [:], flag: String = "none") -> Record {
            var extra = extra
            extra["parent"] = .string("\(TodayKinds.task)/whole")
            return task(id, name: "Step \(id)", flag: flag, extra)
        }
        let day = engine(
            "11:30",
            edit: only([
                task("whole", name: "The whole task"), step("due", ["dueDay": "2026-11-19"]), step("moved", ["notBefore": TodayFixtures.ts("10:00")]),
                // Flagged, put off and waited on, a step is reached through its task.
                step("flagged", flag: "high"), step("put-off", ["deferrals": 5]), step("waited"), waiting("waited"),
            ]))
        #expect(Set(held(day)) == ["due due", "moved planned"])
        let row = day.nextRow(day.nextEntries[0])
        #expect(row.row.context == "In The whole task")
    }

    @Test func whatIsNotTheOwnersToActOnNowIsNotInNext() {
        let day = engine(
            "11:30",
            edit: only([
                // What cannot wait interrupts above Next, and is listed once, there.
                task("urgent", flag: "urgent", ["dueDay": "2026-11-19", "prioritySetBy": "owner"]),
                // What looks done is offered as done under Next.
                task("settled", ["dueDay": "2026-11-19"]),
                TodayFixtures.advice("settled", "done", "A later message shows it.", check: ["verdict": "settled"], open: true),
                // Hidden until another day.
                task("next-week", flag: "high", ["notBefore": TodayFixtures.ts("09:00", day: 5)]),
                task("done", status: "done", ["dueDay": "2026-11-19", "completedAt": TodayFixtures.ts("10:00")]),
                task("dropped", flag: "high", status: "abandoned"),
            ]))
        #expect(day.nextEntries.isEmpty && day.interrupting.map(\.id) == ["urgent"] && day.lookDone.map(\.id) == ["settled"])
        let pane = pane("11:30", edit: only([task("urgent", flag: "urgent", ["dueDay": "2026-11-19", "prioritySetBy": "owner"])]))
        #expect(pane.above.first { $0.id != "earlier" }?.id == "row:urgent:urgent" && pane.next.rows.isEmpty && pane.lead == "row:urgent:urgent")
    }

    @Test func anEmptyNextSaysSoAndACountsNothing() {
        let quiet = pane("11:30", edit: TodayFixtures.quiet)
        #expect(quiet.next.rows.isEmpty && quiet.next.empty == "Nothing needs you now" && quiet.next.title == "Next")
        // Three tasks are open that no rule names: they are one door away, on the head that stands over what
        // Next says in its rows' place.
        #expect(quiet.next.lines.isEmpty && quiet.next.door == ButtonPresentation("All tasks, 3", role: .quiet, opens: .openTasks))
        #expect(quiet.next.head == PartHead("Next", door: quiet.next.door))
        // With no task open and no suggested one waiting there is no page to open, and no door.
        #expect(pane("11:30", edit: only([])).next.door == nil)
        #expect(quiet.lead == nil, "nothing leads a day with nothing to act on")
        // With rows it says nothing in their place.
        #expect(pane("11:30").next.empty == nil)
        // Before the records are read it does not say that nothing needs him: it is not known.
        var cold = TodayFixtures.state(at: "07:05")
        cold.linked.phase = .reading
        cold.linked.cursor = nil
        cold.linked.records = cold.linked.records.filter { $0.value.kind != TodayKinds.task }
        let reading = TodayFixtures.present(cold, at: "07:05").pane
        #expect(reading.next.rows.isEmpty && reading.next.empty == "Reading\u{2026}")
        // The plan's row leads that Next (the meetings the device kept overlap), and it still says it is reading.
        #expect(reading.next.plan?.title == "Plan the day")
        // Where the plan's row is all Next holds, planning needs the owner: Next does not say that nothing does.
        let planning = pane("08:20", edit: only([task("plain")]))
        #expect(planning.next.rows.isEmpty && planning.next.plan?.title == "Plan the day" && planning.next.empty == nil)
        #expect(planning.next.items.map(\.id) == ["row:plan"] && planning.lead == "row:plan")
        // Saved, the plan's row is gone from Next, and a Next with nothing in it says so again.
        #expect(pane("11:30", edit: only([task("plain")])).next.plan == nil)
        #expect(pane("11:30", edit: only([task("plain")])).next.empty == "Nothing needs you now")
    }

    // MARK: A row and its first step

    @Test func aRowIsTwoLinesItsNameAndWhyItIsHere() throws {
        for fixture in TodayFixtures.all {
            for row in fixture.app.pane.next.rows {
                // It says why it is here in words, or it is here for the owner's High flag, which its stripe says.
                let flagged = row.rule == .flagged && row.row.stripe == Stripe(.high)
                #expect(row.row.line?.isEmpty == false || (row.row.line == nil && flagged), "\(fixture.name) \(row.id) says why it is here")
                // Its project and its people are its card's: a third line of chips made a row ninety points tall.
                #expect(row.row.chips.project == nil && row.row.chips.people.isEmpty && row.row.state == .next, "\(fixture.name) \(row.id)")
                // A suggestion is led by the assistant's mark and its stripe is hollow; a task by a task's.
                #expect(row.row.chips.pills.isEmpty && row.row.glyph == (row.id.hasPrefix("heard:") ? .moss : .task))
                if row.id.hasPrefix("heard:") { #expect(row.row.stripe.flag == nil || row.row.stripe.suggested) }
            }
        }
        // Opened, the row says why the task matters where its record does: the closed row said why it is in Next.
        let first = try #require(pane("11:30").next.rows.first { $0.id == "task:p-vendor" })
        guard case let .task(card) = first.row.body else { return #expect(Bool(false)) }
        #expect(first.row.line == "Due today" && card.why == "A day late, and the vendors saw last night's errors.")
        #expect(card.chips.project?.name == "External API reliability")
        // Its own page says that on its line, so its card there does not.
        guard case let .task(page) = TodayFixtures.present(TodayFixtures.state(at: "11:30"), at: "11:30").page(.task("p-vendor")) else {
            return #expect(Bool(false))
        }
        #expect(page.card.why == nil)
    }

    /// The owner, 3 December, of Next's rows: under the task's name the
    /// project's name "takes up way too much space". The first step's
    /// button and the project's name were what cost every row a line, and
    /// Answer and Investigate with Moss only opened the row, which a tap on the
    /// row does. So a closed row has no button for its first step: the
    /// step stays the row's, the opened row holds it, and the row's menu
    /// offers it first, in the step's own words.
    @Test func aTasksRowAlwaysEndsWithItsTickAndItsMenuOffersItsFirstStepFirst() throws {
        let pane = pane("11:30")
        // A task made from a message whose page is read: Open, which leaves the app for that page. It is a task,
        // so its row ends with its tick, and the step is never in the tick's place.
        let marcus = try #require(pane.next.rows.first { $0.id == "task:p-marcus" })
        let open = try #require(marcus.step)
        // The step's word is "Open"; a screen reader is told where it goes and which task it is of.
        #expect(open.kind == .open && open.title == "Open" && open.label == "Open in Slack: " + marcus.row.title && open.leaves && !open.opensRow)
        // Its tap is remembered for the task, so the row stands opened when the owner comes back.
        #expect(open.url?.hasPrefix("https://example.slack.com/archives/") == true && open.command == .start(.open(task: "p-marcus")))
        // The first entry of the row's menu is that step in its own words, told to a screen reader as the step is,
        // and it does all the step's button did: its command, and its address. Then what a task's menu holds.
        let entry = try #require(marcus.row.menu.first)
        #expect(entry.title == "Open in Slack" && entry.said == open.label && entry.command == open.command && entry.url == open.url)
        #expect(marcus.row.stepEntry == entry && marcus.row.menu.map(\.title) == ["Open in Slack", "Done", "Won't do"])
        guard case let .tick(done) = marcus.row.trailing else { return #expect(Bool(false), "a task's row ends with its tick") }
        #expect(done.command == .done("p-marcus") && done.iconOnly && done.glyph == .done && done.role == .secondary)
        // A task made from nothing has no first step: its row ends with its tick alone, it opens to the task, and
        // its menu is a task's and no more.
        let vendor = try #require(pane.next.rows.first { $0.id == "task:p-vendor" })
        guard case let .tick(tick) = vendor.row.trailing, case .task = vendor.row.body else { return #expect(Bool(false)) }
        #expect(vendor.step == nil && tick.command == .done("p-vendor") && tick.role == .secondary)
        #expect(vendor.row.stepEntry == nil && vendor.row.menu.map(\.title) == ["Done", "Won't do"])
        // Every task of Next can be marked done from its row, whatever its first step, on every day the fixtures hold.
        for fixture in TodayFixtures.all + TodayFixtures.next {
            for row in fixture.app.pane.next.rows where row.id.hasPrefix("task:") {
                guard case let .tick(button) = row.row.trailing else {
                    #expect(Bool(false), "\(fixture.name) \(row.id) has no tick")
                    continue
                }
                #expect(button.command == .done(String(row.id.dropFirst("task:".count))))
            }
        }
        // With where each thing starts: Answer and Investigate with Moss are steps too, taken in the row. Their entry
        // carries no command, no page and no address: a view opens the row for it, as a tap on the row does.
        let starts = TodayFixtures.present(TodayFixtures.state(at: "11:30", edit: TodayFixtures.starts), at: "11:30").pane
        #expect(starts.next.rows.contains { $0.step?.kind == .answer }, "the invented day has one to answer in Next")
        for row in starts.next.rows where row.id.hasPrefix("task:") {
            guard case .tick = row.row.trailing else { return #expect(Bool(false), "\(row.id) keeps its tick") }
            #expect(row.step.map { $0.kind != .join } ?? true)
            // A row with a step offers it first, and no other row has such an entry.
            #expect(row.row.stepEntry == (row.step == nil ? nil : row.row.menu.first), "\(row.id)")
            guard let step = row.step, step.opensRow, let entry = row.row.stepEntry else { continue }
            #expect(entry.command == nil && entry.opens == nil && entry.url == nil && entry.spoken == step.label, "\(row.id)")
        }
        // A suggested task ends with a tick too, which answers it "Already done" (below), and its menu offers its
        // first step first as a task's does. With no page read, neither has a step and both keep their tick.
        let morning = TodayCoreTests.pane("08:20")
        let stefan = try #require(morning.next.rows.first { $0.id == "heard:t-stefan" })
        #expect(stefan.step?.kind == .open && stefan.rule == .waiting && stefan.row.stepEntry == stefan.row.menu.first)
        guard case .heard = stefan.row.body, case .tick = stefan.row.trailing else { return #expect(Bool(false)) }
        let unread = TodayCoreTests.pane("08:20") { $0.sources = [:] }
        let bare = try #require(unread.next.rows.first { $0.id == "heard:t-stefan" })
        guard case .tick = bare.row.trailing else { return #expect(Bool(false), "a suggested task keeps its tick with no step") }
        #expect(bare.step == nil && bare.row.stepEntry == nil && unread.next.rows.first { $0.id == "task:p-marcus" }?.step == nil)
        // A session is no task: it has no tick, and ends with the arrow of what opens in place. Its step is its
        // own page at its host, and its menu offers that alone.
        for row in starts.next.rows where row.rule == .session {
            #expect(row.row.trailing == .opens && row.step?.kind == .open, "a session has no tick")
            #expect(row.row.menu.map(\.title) == ["Open the session"] && row.row.menu.first?.url == row.step?.url && row.row.menu.first?.said == nil)
        }
    }

    /// The owner, 2 December, of a suggested task's row of Next, which had
    /// the assistant's mark, an arrow and no tick: "why can I not complete
    /// this? what is this", and then "on the row just have a sparkles icon
    /// and consider this a task". The mark, where a task's glyph stands, is
    /// all that says it is a suggested one. In every other way it is a
    /// task's row: it ends with its tick, which answers it "Already done".
    @Test func aSuggestedTasksRowIsATasksRowWithTheAssistantsMarkAndItsTickAnswersItAlreadyDone() async throws {
        let morning = TodayCoreTests.pane("08:20")
        let stefan = try #require(morning.next.rows.first { $0.id == "heard:t-stefan" })
        // The assistant's mark for its glyph, a hollow stripe, and no pill of any kind; a screen reader is told.
        #expect(stefan.row.glyph == .moss && stefan.row.chips.pills.isEmpty && Row.suggestedTask == "Suggested task")
        // It ends with a tick, in place of the arrow: the row is tapped open as before, and needs no arrow for it.
        guard case let .tick(tick) = stefan.row.trailing else { return #expect(Bool(false), "a suggested task's row ends with its tick") }
        #expect(tick.title == "Done" && tick.iconOnly && tick.glyph == .done && tick.role == .secondary)
        // The finish every tick sends, so it waits three seconds under the control that takes it back.
        #expect(tick.command == .done("t-stefan") && tick.command?.finishing == "task:t-stefan")
        // Its first step stays where a task's is; opened, it holds what was said and all five answers over its Save.
        #expect(stefan.step?.kind == .open)
        guard case let .heard(item) = stefan.row.body else { return #expect(Bool(false)) }
        #expect(item.options.rows.map(\.name) == ["Keep as a task", "Done", "Won't do", "Not mine", "Bad suggestion"] && item.save != nil)
        // Every suggested task of Next, on every day the fixtures hold; three at most, as before.
        var suggested = 0
        for fixture in TodayFixtures.all + TodayFixtures.next {
            for row in fixture.app.pane.next.rows where row.id.hasPrefix("heard:") {
                suggested += 1
                guard case let .tick(button) = row.row.trailing else {
                    #expect(Bool(false), "\(fixture.name) \(row.id) has no tick")
                    continue
                }
                #expect(button.command == .done(String(row.id.dropFirst("heard:".count))) && row.row.glyph == .moss)
            }
            #expect(fixture.app.pane.next.rows.filter { $0.id.hasPrefix("heard:") }.count <= 3, "\(fixture.name) holds three suggestions at most")
        }
        #expect(suggested > 0)

        // Ticked, it is answered "Already done": the write is the one that answer's Save makes on the suggested
        // tasks' page, the task done with its open step in one write.
        let ticked = ControllerHarness(TodayFixtures.app, environment: environment("08:20"), performsEffects: false)
        await load(ticked, "08:20", edit: Self.withStep)
        let counted = await ticked.state.notes?.suggestedSaved
        // An answer picked for it on the page earlier, and not saved.
        await ticked.send(.suggest("t-stefan", .dismiss))
        await ticked.send(.done("t-stefan"))
        let paged = ControllerHarness(TodayFixtures.app, environment: environment("08:20"), performsEffects: false)
        await load(paged, "08:20", edit: Self.withStep)
        await paged.send(.suggest("t-stefan", .done))
        await paged.send(.saveSuggested(["t-stefan"], words: [:]))
        #expect(Self.written(ticked) == Self.written(paged) && Self.written(ticked).count == 1)
        #expect(writes(ticked).first?.entries.map(\.recordID) == ["s-room", "t-stefan"])
        #expect(writes(ticked).first?.entries.allSatisfy { $0.properties == ["status": "done"] } == true)
        // It left Next, and stands in what is done today as a finished thing, whose filled tick opens it again.
        let pane = await ticked.presentation.pane
        #expect(!pane.next.rows.contains { $0.id == "heard:t-stefan" })
        let earlier = try #require(
            pane.today.items.compactMap { item -> EarlierPresentation? in if case let .earlier(earlier) = item { earlier } else { nil } }.first)
        let done = try #require(earlier.rows.first { $0.id == "task:t-stefan" })
        guard case let .tick(again) = done.trailing else { return #expect(Bool(false)) }
        #expect(done.state == .done && again.command == .reopen("t-stefan") && again.role == .primary)
        // The pick is a pick no more, and the page was not saved: its count of saves stands as it stood.
        let after = await ticked.state
        #expect(after.drafts.suggested["t-stefan"] == nil)
        #expect(after.notes?.suggestedSaved == counted && after.notes?.suggestedDone?.contains("t-stefan") != true)
        // Saved from the page, the same suggestion is bookkeeping, as before, and no row of what is done.
        let saved = await paged.presentation.pane.above.compactMap { item -> EarlierPresentation? in
            if case let .earlier(earlier) = item { earlier } else { nil }
        }.first
        #expect(saved?.rows.contains { $0.id == "task:t-stefan" } != true)
    }

    /// The suggested task of the morning, with a step still open under it.
    private static let withStep: @Sendable (inout TodayApp.State) -> Void = { state in
        state.linked.records[RecordFold.key(TodayKinds.task, "s-room")] = Record(
            id: "s-room", kind: TodayKinds.task, properties: ["name": "Book a room", "status": "open", "parent": .string("\(TodayKinds.task)/t-stefan")],
            version: 1)
    }

    /// What a harness wrote, one line an entry: its record, what it holds and the write it is part of.
    private static func written(_ harness: ControllerHarness<TodayApp>) -> [[String]] {
        writes(harness).map { write in
            write.entries.map { entry in
                let held = (entry.properties ?? [:]).sorted { $0.key < $1.key }.map { "\($0.key)=\($0.value.text ?? "\($0.value)")" }.joined(separator: " ")
                return "\(entry.kind)/\(entry.kind == TodayKinds.correction ? "new" : entry.recordID) \(held) \(entry.batch ?? "")"
            }
        }
    }

    /// A row's controls say one word each, the same on every row: Answer,
    /// Open, Investigate with Moss, a suggested task's tick, the entries of the
    /// row's menu. A screen reader that goes from control to control
    /// heard the same word again and again and could not tell whose it
    /// was. Each is told with its task, and Answer with who is answered;
    /// the words drawn are as they were.
    @Test func aScreenReaderIsToldWhoseEachControlOfARowIs() throws {
        let day = TodayCoreTests.engine("11:30") { TodayFixtures.starts(&$0) }
        func step(_ id: String) throws -> FirstStep {
            let task = try #require(day.day.task(id))
            return try #require(day.firstStep(task))
        }
        // Answer: who is answered, and the task.
        let answer = try step("s-pilot")
        #expect(answer.kind == .answer && answer.title == "Answer" && answer.label == "Answer Lena: Tell Lena which build goes to the pilot")
        // Investigate with Moss: the task.
        let session = try step("s-export")
        #expect(session.title == "Investigate with Moss" && session.label == "Investigate with Moss: Find out why the export job slowed down")
        // Another Answer is another's: the two are told apart by ear.
        #expect(try step("s-checklist").label == "Answer Ines: Confirm who owns the launch checklist")
        // Open says where it goes and its task: `aTasksRowAlwaysEndsWithItsTickAndItsMenuOffersItsFirstStepFirst` holds it.
        // A session's own Open says what it opens already, and is as it was.
        #expect(FirstStep.open(session: "https://agents.example.com/s/b2").label == "Open the session")
        // Each step as the first entry of its row's menu: its own words drawn ("Answer Lena", and never "Answer"
        // alone, which every such row would say), and the step with its task told to a screen reader.
        func entry(_ id: String) throws -> ButtonPresentation { DayEngine.stepEntry(try step(id), of: try #require(day.day.task(id)).name) }
        #expect(try entry("s-pilot").title == "Answer Lena" && entry("s-pilot").said == answer.label)
        #expect(try entry("s-export").title == "Investigate with Moss" && entry("s-export").said == session.label)
        #expect(try entry("s-checklist").title == "Answer Ines")
        // A session's own step has no task to be told with: its words say it all.
        let own = DayEngine.stepEntry(.open(session: "https://agents.example.com/s/b2"))
        #expect(own.title == "Open the session" && own.said == nil && own.url == "https://agents.example.com/s/b2")
        // The word of what was said with a task's name, and of what was said without one.
        #expect(DayEngine.word(in: DayEngine.said("Answer Lena", of: " Book the room "), of: "Book the room") == "Answer Lena")
        #expect(DayEngine.word(in: "Open the session", of: "") == "Open the session" && DayEngine.word(in: "Join Tomas", of: "Tomas") == "Join Tomas")
        // The menu behind a long press: each entry with its task, in the menu's own words.
        let morning = TodayCoreTests.pane("08:20")
        let wei = try #require(morning.next.rows.first { $0.id == "heard:t-wei" }).row
        #expect(wei.menu.map(\.said) == wei.menu.map { "\($0.title): \(wei.title)" })
        #expect(wei.menu.first { $0.title == "Won't do" }?.spoken == "Won't do: " + wei.title)
        let vendor = try #require(morning.next.rows.first { $0.id == "task:p-vendor" }).row
        #expect(vendor.menu.map(\.spoken) == ["Done: " + vendor.title, "Won't do: " + vendor.title])
        // A suggested task's tick answers it "Done": said with its task.
        guard case let .tick(tick) = wei.trailing else { return #expect(Bool(false), "a suggested task's row ends with its tick") }
        #expect(tick.title == "Done" && tick.said == "Done: " + wei.title)
        // A control whose word says it all is named by its word.
        #expect(ButtonPresentation("Save").said == nil && ButtonPresentation("Save").spoken == "Save")
        #expect(DayEngine.said("Done", of: "  ") == "Done")
    }

    /// A long press on a task's row opens the system's menu (the owner,
    /// 2 December: "with the option to long press and mark as bad
    /// suggestion/done/won't do or something"). Each entry is a word and a
    /// command; each that closes the row waits as a finish waits, under
    /// the task, so the same control takes it back; and each writes what
    /// its answer writes on the suggested tasks' page.
    @Test func aLongPressOnATasksRowOffersTheRestAndEachEntryWritesWhatItSays() async throws {
        let morning = TodayCoreTests.pane("08:20")
        let stefan = try #require(morning.next.rows.first { $0.id == "heard:t-stefan" }).row
        // Its first step first (`aTasksRowAlwaysEndsWithItsTickAndItsMenuOffersItsFirstStepFirst`), then the rest.
        #expect(stefan.stepEntry == stefan.menu.first)
        let rest = Array(stefan.menu.dropFirst())
        #expect(rest.map(\.title) == ["Keep as a task", "Done", "Won't do", "Bad suggestion", "Not mine"])
        #expect(
            rest.map(\.command) == [
                .row(task: "t-stefan", .keep), .done("t-stefan"), .row(task: "t-stefan", .wontDo), .row(task: "t-stefan", .bad),
                .row(task: "t-stefan", .notMine),
            ])
        // An open task has what applies to it: Done, as its tick, and Won't do.
        let vendor = try #require(morning.next.rows.first { $0.id == "task:p-vendor" }).row
        #expect(vendor.menu.map(\.title) == ["Done", "Won't do"] && vendor.menu.map(\.command) == [.done("p-vendor"), .row(task: "p-vendor", .wontDo)])
        // Every task's row of Next has it, on every day the fixtures hold. A session's offers its first step and
        // nothing that is a task's; a routine's has none.
        for fixture in TodayFixtures.all + TodayFixtures.next {
            for row in fixture.app.pane.next.rows {
                let task = row.id.hasPrefix("task:") || row.id.hasPrefix("heard:")
                #expect(row.row.menu.filter { $0 != row.row.stepEntry }.isEmpty != task, "\(fixture.name) \(row.id)")
            }
            for case let .row(row) in timeline(fixture.app.pane) { #expect(row.menu.isEmpty, "\(fixture.name) \(row.id)") }
        }
        let starts = TodayFixtures.present(TodayFixtures.state(at: "11:30", edit: TodayFixtures.starts), at: "11:30").pane
        #expect(starts.next.rows.filter { $0.rule == .session }.allSatisfy { $0.row.menu == [$0.row.stepEntry].compactMap { $0 } })
        // A repository that keeps no corrections offers neither word about a bad suggestion.
        let bare = TodayCoreTests.pane("08:20") { state in
            var discovery = state.discovery ?? TodayFixtures.discovery
            discovery.present.removeAll { $0 == TodayKinds.correction }
            state.discovery = discovery
        }
        let unkept = try #require(bare.next.rows.first { $0.id == "heard:t-stefan" }).row
        #expect(unkept.menu.filter { $0 != unkept.stepEntry }.map { $0.title } == ["Keep as a task", "Done", "Won't do"])

        // What closes the row is a finish under the task, as Done is: one way back for whichever was chosen, and
        // a second choice takes the place of the first. Keep as a task closes nothing, and is done at once.
        let closing: [TodayCommand] = [.done("t-stefan"), .row(task: "t-stefan", .wontDo), .row(task: "t-stefan", .bad), .row(task: "t-stefan", .notMine)]
        #expect(closing.allSatisfy { $0.finishing == "task:t-stefan" } && TodayCommand.row(task: "t-stefan", .keep).finishing == nil)
        let began = TodayFixtures.at("08:20")
        var finishing = Finishing()
        let waits = finishing.begin(.row(task: "t-stefan", .wontDo), at: began)
        #expect(waits && finishing.phase("task:t-stefan", at: began.addingTimeInterval(1)) == .counting)
        let replaced = finishing.begin(.row(task: "t-stefan", .bad), at: began)
        #expect(replaced && finishing.command("task:t-stefan") == .row(task: "t-stefan", .bad) && finishing.pending.count == 1)
        finishing.cancel("task:t-stefan")
        let due = finishing.due(at: began.addingTimeInterval(60))
        #expect(due.isEmpty, "taken back, nothing is written")
        let kept = finishing.begin(.row(task: "t-stefan", .keep), at: began)
        #expect(!kept && finishing.isEmpty)

        /// What an entry of the menu writes, and what the same answer writes saved from the suggested tasks' page.
        func compare(_ entry: RowAnswer, _ answer: SuggestedAnswer) async -> (menu: ControllerHarness<TodayApp>, same: Bool) {
            let menu = ControllerHarness(TodayFixtures.app, environment: environment("08:20"), performsEffects: false)
            await load(menu, "08:20", edit: Self.withStep)
            await menu.send(.row(task: "t-stefan", entry))
            let page = ControllerHarness(TodayFixtures.app, environment: environment("08:20"), performsEffects: false)
            await load(page, "08:20", edit: Self.withStep)
            await page.send(.suggest("t-stefan", answer))
            await page.send(.saveSuggested(["t-stefan"], words: [:]))
            return (menu, Self.written(menu) == Self.written(page))
        }
        // Keep as a task: "Make it a task". Open, the owner's, and no suggestion any more, so it does not fade.
        let made = await compare(.keep, .task)
        #expect(made.same && writes(made.menu).flatMap(\.entries).map(\.recordID) == ["t-stefan"])
        #expect(writes(made.menu).first?.entries.first?.properties?["status"] == "open")
        // It is an open task now: on the page of every open task as one, with a task's own menu. What its check
        // said of the suggestion is not read of the task the owner took on, so no rule of Next names it.
        let now = await made.menu.presentation
        #expect(!now.pane.next.rows.contains { $0.id == "heard:t-stefan" })
        guard case let .openTasks(open) = now.page(.openTasks) else { return #expect(Bool(false)) }
        let taken = try #require(open.groups.flatMap(\.rows).first { $0.id == "t-stefan" })
        #expect(!taken.suggested && taken.tick.title == "Done" && taken.menu.map { $0.title } == ["Done", "Won't do"])
        // Won't do: "Dismiss". Abandoned, its open step with it in the one write, and it is gone from Next.
        let dropped = await compare(.wontDo, .dismiss)
        #expect(dropped.same && writes(dropped.menu).first?.entries.map(\.recordID) == ["s-room", "t-stefan"])
        #expect(writes(dropped.menu).first?.entries.allSatisfy { $0.properties == ["status": "abandoned"] } == true)
        let gone = await dropped.menu.presentation.pane
        #expect(!gone.next.rows.contains { $0.id.hasSuffix(":t-stefan") })
        // Not mine: dismissed, with the correction that says so, as its answer writes.
        let notMine = await compare(.notMine, .notMine)
        #expect(notMine.same && writes(notMine.menu).flatMap(\.entries).map(\.kind) == [TodayKinds.task, TodayKinds.task, TodayKinds.correction])
        // Bad suggestion: dismissed, and a correction of the suggestion with reason `other` and those words, for
        // whoever suggests tasks. Nothing is asked of the assistant.
        let bad = ControllerHarness(TodayFixtures.app, environment: environment("08:20"), performsEffects: false)
        await load(bad, "08:20", edit: Self.withStep)
        await bad.send(.row(task: "t-stefan", .bad))
        let entries = writes(bad).flatMap(\.entries)
        #expect(entries.filter { $0.kind == TodayKinds.task }.map(\.recordID) == ["s-room", "t-stefan"])
        #expect(entries.filter { $0.kind == TodayKinds.task }.allSatisfy { $0.properties == ["status": "abandoned"] })
        let correction = try #require(entries.first { $0.kind == TodayKinds.correction })
        #expect(correction.method == .put)
        #expect(correction.properties == ["subject": ["ref": .string("\(TodayKinds.task)/t-stefan")], "text": "Bad suggestion", "reason": "other"])
        #expect(!bad.effects.contains { if case .ask = $0 { true } else { false } })
        // None of them is a save of the suggested tasks' page.
        #expect(await bad.state.notes?.suggestedSaved == dropped.menu.state.notes?.suggestedSaved)

        // An open task, Won't do: dropped as the plan's "Drop it" drops one, its open steps with it in one write.
        let day = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(day, "11:30")
        let before = await day.presentation.pane
        let vigil = try #require(before.next.rows.first { $0.id == "task:t-vigil" })
        #expect(vigil.row.menu.filter { $0 != vigil.row.stepEntry }.map { $0.title } == ["Done", "Won't do"])
        await day.send(.row(task: "t-vigil", .wontDo))
        let write = try #require(writes(day).first)
        #expect(writes(day).count == 1 && write.entries.last?.recordID == "t-vigil" && write.entries.count > 1)
        #expect(write.entries.allSatisfy { $0.properties == ["status": "abandoned"] && $0.batch == LocalWrite.batch(TodayKinds.task, "t-vigil") })
        let left = await day.presentation
        #expect(!left.pane.next.rows.contains { $0.id == "task:t-vigil" })
        // The words a suggestion alone is given do nothing to a task the owner took on.
        for answer in [RowAnswer.keep, .bad, .notMine] { await day.send(.row(task: "p-vendor", answer)) }
        #expect(writes(day).count == 1)
    }

    /// A finish is written five seconds after its tap, and the task may
    /// have closed by then: a suggestion fades on the server during the
    /// wait, or the same tick is pressed twice. Only what is still open or
    /// still suggested is finished. Written over a record that was
    /// abandoned, "Done" would bring it back as done today.
    @Test func aFinishThatFindsItsTaskClosedWritesNothing() async throws {
        func earlier(_ harness: ControllerHarness<TodayApp>) async -> [String] {
            for item in await harness.presentation.pane.today.items { if case let .earlier(earlier) = item { return earlier.rows.map(\.id) } }
            return []
        }
        // The suggestion faded while its tick counted: the tick's command arrives at a record that is abandoned.
        let faded = ControllerHarness(TodayFixtures.app, environment: environment("08:20"), performsEffects: false)
        await load(faded, "08:20") { state in
            Self.withStep(&state)
            state.linked.records[RecordFold.key(TodayKinds.task, "t-wei")]?.properties["status"] = "abandoned"
        }
        let before = await faded.state
        await faded.send(.done("t-wei"))
        #expect(writes(faded).isEmpty, "nothing is written over a record that was abandoned")
        let after = await faded.state
        #expect(after.notes?.doneAt?["t-wei"] == nil && after.notes == before.notes && after.drafts == before.drafts)
        #expect(await !earlier(faded).contains("task:t-wei"), "and it is no row of what is done today")
        // Every choice of its menu finds the same: none of them reaches a task that is closed.
        for answer in RowAnswer.allCases { await faded.send(.row(task: "t-wei", answer)) }
        #expect(writes(faded).isEmpty && !faded.effects.contains { if case .ask = $0 { true } else { false } })

        // A task ticked twice, a minute and a half apart: the second tick is the first, and writes nothing over
        // the task that is done.
        let clock = TestClock(now: TodayFixtures.at("11:30"))
        let twice = ControllerHarness(TodayFixtures.app, clock: clock, environment: startEnvironment(clock), performsEffects: false)
        await load(twice, "11:30")
        await twice.send(.done("p-vendor"))
        #expect(writes(twice).count == 1 && writes(twice).first?.entries.last?.properties == ["status": "done"])
        let marked = try #require(await twice.state.notes?.doneAt?["p-vendor"])
        #expect(marked == TodayFixtures.at("11:30"))
        twice.clearTrace()
        await twice.advance(by: 90)
        await twice.send(.done("p-vendor"))
        await twice.send(.row(task: "p-vendor", .wontDo))
        #expect(writes(twice).isEmpty, "a task that is done is not written again")
        #expect(await twice.state.notes?.doneAt?["p-vendor"] == marked, "and when it was done stands as it stood")
        // One dropped, likewise: "Done" does not bring back what the owner said they will not do.
        let dropped = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(dropped, "11:30")
        await dropped.send(.row(task: "t-vigil", .wontDo))
        dropped.clearTrace()
        await dropped.send(.done("t-vigil"))
        #expect(writes(dropped).isEmpty)
        #expect(await !earlier(dropped).contains("task:t-vigil"))
    }

    @Test func aRowOfNextSaysItsProjectBeforeItsReason() throws {
        let pane = pane("11:30")
        // The project's tile and its own name, as everywhere a project is named.
        let marcus = try #require(pane.next.rows.first { $0.id == "task:p-marcus" })
        let project = try #require(marcus.row.project)
        let list = try #require(TodayFixtures.state(at: "11:30").linked.records.values.first { $0.kind == TodayKinds.list && $0.id == project.id })
        #expect(project.name == list["name"]?.text && project.tile.initials.count == 2 && !project.suggested && project.route == .project(project.id))
        // Every row of Next on a project says it, and one on no project says its reason alone.
        let engine = engine("11:30")
        for row in pane.next.rows {
            let id = row.id.split(separator: ":").dropFirst().joined(separator: ":")
            guard let task = engine.day.task(id) else { continue }
            #expect(row.row.project?.id == engine.day.list(task.list)?.id, "\(row.id)")
        }
        let loose = TodayCoreTests.engine("11:30", edit: only([task("loose", ["dueDay": "2026-11-19"])]))
        #expect(loose.nextRow(loose.nextEntries[0]).row.project == nil && loose.nextRow(loose.nextEntries[0]).row.line == "Due today")
        // A project inside another is named by its own name here: its path is its page's.
        let nested = TodayCoreTests.engine("11:30", edit: only([task("inside", list: "kitchen", ["dueDay": "2026-11-19"])]))
        let inside = try #require(nested.nextEntries.first.map(nested.nextRow))
        let kitchen = try #require(nested.day.list("kitchen"))
        #expect(inside.row.project?.name == kitchen.name && nested.pathName(kitchen) != kitchen.name, "its path is longer than its name")
        // A row always names its project, also where its reason holds the project's name: a check's words that
        // say "the Lantern standup" name a meeting, and are no stand-in for the project Lantern.
        let named = TodayCoreTests.engine(
            "11:30",
            edit: only([task("named", list: "lantern"), waiting("named", "Corin, who asked in the Lantern standup, since Wednesday 18 November")]))
        let entry = try #require(named.nextEntries.first)
        let row = named.nextRow(entry).row
        #expect(row.line?.contains("Lantern standup") == true && row.project?.name == "Lantern" && named.rowProject(entry.task)?.id == "lantern")
        // A suggestion says its project the same way; its card still holds its chip.
        let morning = TodayCoreTests.pane("08:20")
        let stefan = try #require(morning.next.rows.first { $0.id == "heard:t-stefan" })
        #expect(stefan.row.project != nil && stefan.row.chips == .none)
    }

    @Test func earlierTodayIsTodaysOwnLineAfterWhatYesterdayLeft() throws {
        // What is done today is one closed line of Today, the day's timeline: the first where yesterday left nothing.
        let working = pane("11:30")
        guard case let .earlier(earlier)? = working.today.items.first else { return #expect(Bool(false), "Today's first line") }
        #expect(!earlier.entries.isEmpty && earlier.title == "Earlier today" && working.today.items.first?.id == "earlier")
        // It is a thing of Today, and of no other part: nothing of it stands above Next.
        for part in [working.above, working.next.items] { #expect(!part.contains { $0.id == "earlier" }) }
        #expect(working.items.filter { $0.id == "earlier" }.count == 1)
        // While something that came in before the first look is unread, Updates is a part of its own, and what is
        // done is still Today's: nothing of it stands above the named parts, nor in Updates.
        let waking = pane("07:55")
        #expect(waking.updates?.rows.isEmpty == false && !(waking.above + (waking.updates?.items ?? [])).contains { $0.id == "earlier" })
        #expect(waking.today.items.first?.id == "earlier" && waking.items.filter { $0.id == "earlier" }.count == 1)
        // What cannot wait stands above the named parts alone: what is done is not over it.
        let urgent = TodayFixtures.all.first { $0.name == "today-interrupt" }?.app.pane
        #expect(urgent?.above.first?.id.hasPrefix("row:urgent:") == true && urgent?.today.items.first?.id == "earlier")
        // What yesterday left, while it is unanswered, stands before it: it asks something of the owner.
        let unanswered = pane("11:30") { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.log && record.id.hasPrefix("b12_") {
                state.linked.records[key] = nil
            }
        }
        #expect(Array(unanswered.today.items.map(\.id).prefix(2)) == ["row:yesterday", "earlier"])
        // The timeline follows it: everything still open in time order, and the wrap last.
        #expect(Array(working.today.items.dropFirst()) == timeline(working) && working.today.items.last?.id == "row:wrap")
        // A day on which nothing is done yet has no such line.
        let fresh = pane("11:30", edit: only([task("one", ["dueDay": "2026-11-19"])]))
        #expect(
            fresh.today.items.contains { $0.id == "earlier" } == !fresh.items.compactMap { item -> EarlierPresentation? in
                if case let .earlier(earlier) = item { earlier } else { nil }
            }.isEmpty)
    }

    @Test func todaySaysTheCalendarIsBeingReadUntilItsMeetingsAre() throws {
        // A cold launch on a device that kept no meetings: the timeline is not known to be empty, and says so
        // first, under what is done today.
        let cold: (inout TodayApp.State) -> Void = { state in
            state.windows.meetings = []
            state.windows.calendars = []
            state.windows.readAt = nil
        }
        let reading = pane("11:30", edit: cold)
        #expect(timeline(reading).first == .note(NoteLine(id: "calendar", text: "Reading the calendar\u{2026}")))
        #expect(Array(reading.today.items.map(\.id).prefix(2)) == ["earlier", "note:calendar"])
        #expect(!timeline(reading).contains { if case .meeting = $0 { true } else { false } })
        // A row of Next that rests on a meeting is not there yet, and is once they are read.
        let owed = pane("11:30").next.rows.filter { $0.rule == .owed }.map(\.id)
        #expect(reading.next.rows.allSatisfy { $0.rule != .owed })
        let read = pane("11:30")
        #expect(!timeline(read).contains { $0.id == "note:calendar" } && read.next.rows.filter { $0.rule == .owed }.map(\.id) == owed)
        // What the device kept counts where it covers today: a read of its own day and the two after.
        func noted(_ readAt: Date?, calendars: Bool = true) -> Bool {
            pane("11:30") { state in
                state.windows.readAt = readAt
                if !calendars { state.discovery?.calendars = [] }
            }.today.items.contains { $0.id == "note:calendar" }
        }
        #expect(!noted(TodayFixtures.at("23:50", day: -2)) && noted(TodayFixtures.at("00:10", day: -3)) && noted(nil))
        // A repository with no calendar has none to read, and its clock says nothing of one.
        #expect(!noted(nil, calendars: false))
        // The widgets say nothing of what is being read: they say what is known.
        let glance = GlancePresenter.day(TodayFixtures.state(at: "11:30", edit: cold), now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar)
        #expect(glance.quiet != "Reading the calendar\u{2026}" && glance.message == nil)
    }

    @Test func theStepsToComeAreInTheTypeAndOpenTheRow() throws {
        // Answer and Investigate with Moss are drawn as buttons that open the row: what they do there is another part.
        #expect(FirstStep.answer.kind == .answer && FirstStep.answer.title == "Answer" && FirstStep.answer.opensRow && !FirstStep.answer.leaves)
        #expect(FirstStep.session.kind == .session && FirstStep.session.title == "Investigate with Moss" && FirstStep.session.opensRow)
        #expect(FirstStep.answer.url == nil && FirstStep.session.url == nil && FirstStep.answer.command == nil)
        let join = FirstStep.join("https://meet.example.com/x", meeting: "Tomas")
        #expect(join.kind == .join && join.title == "Join" && join.label == "Join Tomas" && !join.opensRow && !join.leaves)
        let open = FirstStep.open(SourceLink(id: "source", title: "Gmail", label: "Open in Gmail", url: "https://mail.example.com/1"))
        #expect(open == FirstStep(.open, title: "Open", label: "Open in Gmail", url: "https://mail.example.com/1"))
        // A row that has one keeps it through its encoding, as every presentation does, beside what ends it.
        var row = Row(id: "task:x", glyph: .task, title: "X", state: .next, body: .task(TaskCard(id: "x")), step: .answer)
        #expect(NextRow(rule: .waiting, row: row).step == .answer)
        #expect(try JSONDecoder().decode(Row.self, from: JSONEncoder().encode(row)) == row)
        row.step = nil
        #expect(NextRow(rule: .waiting, row: row).step == nil)
    }

    @Test func aMeetingThatIsOnOrAboutToStartEndsWithJoin() throws {
        func rows(_ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) -> [MeetingRow] {
            pane(clock, edit: edit).items.compactMap { if case let .meeting(row) = $0 { row } else { nil } }
        }
        // Eight minutes before: it stands above Next and ends with Join.
        let before = pane("14:12")
        #expect(before.above.contains { $0.id == "meeting:tomas" } && !timeline(before).contains { $0.id == "meeting:tomas" })
        let tomas = try #require(rows("14:12").first { $0.id == "tomas" })
        #expect(tomas.step?.kind == .join && tomas.step?.title == "Join" && tomas.step?.label == "Join Tomas" && tomas.step?.url != nil)
        // Eleven minutes before it is in Today, with no button.
        #expect(timeline(pane("14:09")).contains { $0.id == "meeting:tomas" } && rows("14:09").allSatisfy { $0.step == nil })
        // While it is on it still ends with Join, and the next one comes to stand under it ten minutes before its start.
        #expect(rows("14:25").filter { $0.step != nil }.map(\.id) == ["tomas"])
        #expect(pane("14:31").above.compactMap { item -> String? in if case let .meeting(row) = item { row.id } else { nil } } == ["tomas", "viktor"])
        // A meeting with no link has no button, and one that is over none either.
        let unlinked = rows("14:12") { state in
            state.windows.meetings = state.windows.meetings.map { record in
                var record = record
                if record.id == "tomas" { record.properties["hangoutLink"] = nil }
                return record
            }
        }
        #expect(unlinked.first { $0.id == "tomas" }?.step == nil)
        #expect(rows("14:45").allSatisfy { $0.id != "tomas" }, "over, it is in what is done")
    }

    // MARK: The lines under Next

    @Test func whatLooksDoneIsOneLineThatOpensToRowsWithTheirEvidenceAndAnEmptyTick() throws {
        let pane = pane("11:30", edit: TodayFixtures.settled)
        let line = try #require(pane.next.lines.first)
        #expect(line.id == "looksdone" && line.title == "Tasks that look done, 3")
        guard case let .looksDone(rows) = line.opens else { return #expect(Bool(false), "it opens in place") }
        // The most recent first.
        #expect(rows.map(\.id) == ["d-rota", "d-invite", "d-quota"])
        let quota = rows[2]
        #expect(quota.title == "Raise the build cache quota" && quota.stripe.flag == .medium && quota.opens == .task("d-quota"))
        #expect(quota.reason == "Petra raised the quota on Tue 17 Nov and said so in the channel" && quota.quote == "Quota is up to 2 TB as of this morning.")
        // Its evidence as the suggested page draws evidence: a label, and the buttons that open the record.
        #expect(quota.evidence?.label == "What shows it is done" && quota.evidence?.links.map(\.title) == ["Slack", "Record"])
        #expect(rows[1].evidence?.links.first?.label == "Open in Gmail" && rows[1].quote == nil)
        #expect(rows[0].evidence == nil && rows[0].reason == "The rota has shown Dmitri on Fri 20 Nov since Wed 18 Nov")
        // Nothing is ticked for him: each tick is empty and runs the countdown every tick does.
        for row in rows {
            #expect(row.tick.role == .secondary && row.tick.iconOnly && row.tick.command == .done(row.id) && row.tick.command?.finishing == "task:" + row.id)
        }
        // They are offered here and not as work: none is in Next.
        #expect(!pane.next.rows.contains { ["task:d-rota", "task:d-invite", "task:d-quota"].contains($0.id) })
        // One says "looks", and none draws no line.
        let one = TodayCoreTests.pane("11:30") { state in
            TodayFixtures.settled(&state)
            for id in ["d-rota", "d-invite"] { state.linked.records[RecordFold.key(TodayKinds.advice, id)] = nil }
        }
        #expect(one.next.lines.first?.title == "Tasks that look done, 1")
        #expect(!TodayCoreTests.pane("11:30").next.lines.contains { $0.id == "looksdone" })
    }

    @Test func anAdviceFromWhenItWasASuggestionIsNotReadOnAnOpenTask() {
        // A check that read the task as an open one stands, whatever changed on the task since: its flag, its day.
        let day = engine("11:30") { state in
            TodayFixtures.settled(&state)
            state.linked.records[RecordFold.key(TodayKinds.task, "d-rota")]?.updatedAt = TodayFixtures.stamp(TodayFixtures.at("08:38"))
        }
        #expect(day.lookDone.map(\.id) == ["d-rota", "d-invite", "d-quota"])
        // What a check left while the task was a suggestion is not read once the owner took it on: it says so
        // (`checkedAs: proposed`), or, written before the package said, it carries the answer a suggestion's does.
        func settled(_ id: String, _ extra: [String: JSONValue]) -> [Record] {
            var record = TodayFixtures.advice(id, "done", "A later message shows it.", check: ["verdict": "settled"], open: true)
            for (key, value) in extra { record.properties[key] = value == .null ? nil : value }
            return [task(id), record]
        }
        let mixed = engine(
            "11:30",
            edit: only(
                settled("open", [:]) + settled("unsaid", ["checkedAs": .null]) + settled("said-open", ["answer": "done"])
                    + settled("proposed", ["checkedAs": "proposed"]) + settled("answered", ["checkedAs": .null, "answer": "done"])
                    + settled("other", ["checkedAs": "something else"])))
        // Checked as open, said or not; and one that says open is believed though it carries an answer.
        #expect(Set(mixed.lookDone.map(\.id)) == ["open", "unsaid", "said-open", "other"])
        for id in ["proposed", "answered"] { #expect(mixed.advice(mixed.day.task(id)!) == nil, "\(id)") }
        // Nothing else of it is read either: who waits (rule 2), who asked, the first step, the brief, who it suggests.
        let before = TodayFixtures.advice(
            "was",
            "task", "It was asked for.",
            check: [
                "verdict": "show", "waiting": "Ana Lima, since Monday 16 November", "asker": "Ana Lima", "askedAt": "2026-11-16T10:00:00Z",
                "step": "check", "quote": "Can you look at why it failed?", "holder": "person", "holderName": "Ben Ortiz",
            ])
        let now = TodayFixtures.advice(
            "is", "task", "It was asked for.", check: before.properties.filter { $0.key != "task" && $0.key != "reason" }, open: true)
        let read = engine(
            "11:30",
            edit: only([
                task("was"), before, task("is"), now, task("still", status: "proposed"),
                {
                    var record = before
                    record.id = "still"
                    record.properties["task"] = .string("\(TodayKinds.task)/still")
                    return record
                }(),
            ]))
        let (was, isNow, still) = (read.day.task("was")!, read.day.task("is")!, read.day.task("still")!)
        #expect(read.says(.waiting, of: was, with: read.nextFacts) == nil && read.asking(was) == nil && read.waiter(was) == nil)
        #expect(read.firstStep(was) == nil && read.sessionBrief(was) == nil && read.holdSuggestion(was) == nil && !read.looksDone(was))
        #expect(read.says(.waiting, of: isNow, with: read.nextFacts) == "Ana asked Mon 16 Nov 10:00" && read.firstStep(isNow)?.kind == .session)
        #expect(read.sessionBrief(isNow)?.brief.contains("> Can you look at why it failed?") == true && read.holdSuggestion(isNow)?.name == "Ben Ortiz")
        // A suggestion's advice is its own, as before.
        #expect(read.says(.waiting, of: still, with: read.nextFacts) == "Ana asked Mon 16 Nov 10:00" && read.advice(still) != nil)
        #expect(held(read) == ["is waiting", "still waiting"])
        // An urgent task, a done one and a suggestion never look done here.
        let none = engine(
            "11:30",
            edit: only([
                task("s", status: "proposed"), TodayFixtures.advice("s", "done", "Shown done.", check: ["verdict": "settled"]),
                task("d", status: "done"), TodayFixtures.advice("d", "done", "Shown done.", check: ["verdict": "settled"], open: true),
                task("o"), TodayFixtures.advice("o", "done", "Written before checks.", open: true),
            ]))
        #expect(none.lookDone.isEmpty && none.looksDoneLine == nil)
    }

    @Test func tickingOneThatLooksDoneFinishesItAndTheLineCountsWhatIsLeft() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30", edit: TodayFixtures.settled)
        #expect(await harness.presentation.pane.next.lines.first?.title == "Tasks that look done, 3")
        await harness.send(.done("d-rota"))
        #expect(writes(harness).flatMap(\.entries).first { $0.recordID == "d-rota" }?.properties?["status"] == "done")
        let pane = await harness.presentation.pane
        #expect(pane.next.lines.first?.title == "Tasks that look done, 2")
        guard case let .earlier(earlier)? = pane.today.items.first else { return #expect(Bool(false)) }
        #expect(earlier.rows.contains { $0.id == "task:d-rota" && $0.state == .done })
    }

    @Test func stillOpenIsTheOwnersWordAndTheTaskIsOfferedAsDoneNoMoreUntilALaterCheck() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30", edit: TodayFixtures.settled)
        // Each row under "Tasks that look done, 3" has its two answers: the empty tick, and "Still open", a button with its word.
        guard case let .looksDone(rows)? = await harness.presentation.pane.next.lines.first?.opens else { return #expect(Bool(false)) }
        // Every row has the button, so a screen reader is told whose each is; the word drawn is the same on all.
        #expect(
            rows.map(\.still)
                == rows.map { ButtonPresentation("Still open", role: .quiet, command: .start(.stillOpen(task: $0.id)), said: "Still open: \($0.title)") })
        // Pressed, it writes his word as a correction of that task, and from that moment it is not offered as done.
        await harness.send(.start(.stillOpen(task: "d-invite")))
        let written = writes(harness).flatMap(\.entries)
        #expect(written.count == 1 && written.first?.kind == TodayKinds.correction && written.first?.method == .put)
        #expect(
            written.first?.properties == ["subject": ["ref": .string("\(TodayKinds.task)/d-invite")], "text": "Still open", "reason": "stillopen"])
        var pane = await harness.presentation.pane
        #expect(pane.next.lines.first?.title == "Tasks that look done, 2")
        guard case let .looksDone(left)? = pane.next.lines.first?.opens else { return #expect(Bool(false)) }
        #expect(left.map(\.id) == ["d-rota", "d-quota"])
        // It is an open task like any other again: nothing was done to it, and it is where the open tasks are.
        let state = await harness.state
        #expect(state.linked.records[RecordFold.key(TodayKinds.task, "d-invite")]?["status"]?.text == "open")
        // Pressed again, or on a task that is not offered as done, it writes nothing.
        harness.clearTrace()
        await harness.send(.start(.stillOpen(task: "d-invite")))
        await harness.send(.start(.stillOpen(task: "t-pharmacy")))
        #expect(writes(harness).isEmpty)

        // The word stands against the check it answered and no later one: a `settled` advice is ignored on an open
        // task while a `stillopen` correction of that task is newer than the advice's `checkedAt`.
        func offered(said: String?, checked: String) -> Bool {
            let day = engine("11:30") { state in
                TodayFixtures.settled(&state)
                state.linked.records[RecordFold.key(TodayKinds.advice, "d-invite")]?.properties["checkedAt"] = TodayFixtures.ts(checked)
                var word = Record(
                    id: "still-1", kind: TodayKinds.correction,
                    properties: ["subject": ["ref": .string("\(TodayKinds.task)/d-invite")], "text": "Still open", "reason": "stillopen"], version: 1)
                // One the server has not stamped yet is on its way, and is the newest there is.
                if let said { word.createdAt = TodayFixtures.stamp(TodayFixtures.at(said)) }
                state.linked.records[RecordFold.key(TodayKinds.correction, word.id)] = word
            }
            return day.looksDone(day.day.task("d-invite")!)
        }
        #expect(!offered(said: "10:00", checked: "09:00") && !offered(said: nil, checked: "09:00"))
        #expect(offered(said: "10:00", checked: "10:30"), "a check made after his word may find it done again")
        // Another reason on the same task is not this word: a correction that says it is not his leaves it offered.
        let other = engine("11:30") { state in
            TodayFixtures.settled(&state)
            state.linked.records[RecordFold.key(TodayKinds.correction, "other-1")] = Record(
                id: "other-1", kind: TodayKinds.correction,
                properties: ["subject": ["ref": .string("\(TodayKinds.task)/d-invite")], "text": "Not mine", "reason": "notmine"], version: 1)
        }
        #expect(other.looksDone(other.day.task("d-invite")!))
        // A repository that keeps no reasons cannot keep the word: the button is not offered there.
        pane = TodayCoreTests.pane("11:30") { state in
            TodayFixtures.settled(&state)
            state.discovery?.correctionReason = false
        }
        guard case let .looksDone(plain)? = pane.next.lines.first?.opens else { return #expect(Bool(false)) }
        #expect(plain.count == 3 && plain.allSatisfy { $0.still == nil })
    }

    @Test func theLinesStandForMoreAndEachSaysItsCountOnce() throws {
        let pane = pane("11:30", edit: TodayFixtures.heavy)
        // Under Next's rows: what looks done, which opens in place. Every open task is no line: it is the door on
        // Next's head, which says how many there are and opens their page.
        #expect(pane.next.lines.map(\.id) == ["looksdone"])
        #expect(pane.next.lines.map(\.title) == ["Tasks that look done, 3"])
        let door = try #require(pane.next.door)
        #expect(door.title == "All tasks, 80" && door.opens == .openTasks && door.role == .quiet && door.command == nil)
        // No count stands twice on one screen: every line of the day says its own, and no other thing says it.
        var counts: [String] = pane.next.lines.map(\.title) + [door.title]
        for item in pane.above + pane.today.items {
            if case let .line(line) = item { counts.append(line.title) }
            if case let .earlier(earlier) = item { counts.append("\(earlier.title), \(earlier.count)") }
        }
        #expect(Set(counts).count == counts.count)
        let numbers = counts.flatMap { $0.split(whereSeparator: { !$0.isNumber }).map(String.init) }
        #expect(numbers == ["3", "80", "3", "3"], "three look done, eighty open, three tasks and three routines done; no suggestion waits at 11:30")
        // The door on Today's head says none of them again: it is one word.
        #expect(pane.today.door?.title == "Plan" && !pane.items.contains { $0.id == "row:plan" })
    }

    @Test func whatIsNotWithTheOwnerAndTheSuggestedTasksAreLinesOfThePageOfEveryOpenTask() throws {
        func open(_ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) throws -> OpenTasksPage {
            guard case let .openTasks(page) = TodayFixtures.present(TodayFixtures.state(at: clock, edit: edit), at: clock).page(.openTasks) else {
                throw CancellationError()
            }
            return page
        }
        // The day draws neither: under Next's rows stands only what opens in place, and nothing stands under the
        // clock, which is the day's last part.
        let pane = pane("08:20")
        #expect(pane.next.lines.isEmpty && !pane.items.contains { if case .line = $0 { true } else { false } })
        #expect(pane.items.last == timeline(pane).last && !timeline(pane).isEmpty)
        // The suggested tasks' line is at the head of the page of every open task, which the door on Next's head
        // opens: it counts the ones to answer and opens their page.
        let suggested = try #require(try open("08:20").lines.last)
        #expect(suggested.id == "suggested" && suggested.title == "Suggested tasks, 10" && suggested.opens == .page(.suggested))
        #expect(suggested.glyph == .moss && pane.next.door?.opens == .openTasks)
        // What is not with the owner stands before it, in one order, each only where it has something.
        let started = try open("08:20") { state in
            TodayFixtures.heavy(&state)
            TodayFixtures.starts(&state)
        }
        #expect(started.lines.map(\.id) == ["notwithyou", "suggested"] && started.lines.allSatisfy { if case .page = $0.opens { true } else { false } })
        #expect(started.lines.first?.title.hasPrefix("Not with you now, ") == true && started.lines.first?.opens == .page(.notWithYou))
        #expect(try open("11:30").lines.isEmpty, "nothing is with anyone else and no suggestion waits: the page starts as it did")
        // What looks done still stands under Next's rows: it opens in place, and is no list of its own.
        let settled = TodayCoreTests.pane("11:30") { state in
            TodayFixtures.heavy(&state)
            TodayFixtures.starts(&state)
        }
        #expect(settled.next.lines.map(\.id) == ["looksdone"])
        // The suggested tasks' line counts the ones to answer. What Moss would drop is not counted, and where only
        // such wait the line says so: they are still one tap away, in the page's last group.
        func line(_ keep: Set<String>) throws -> DayLine? {
            try open("08:20") { state in
                for (key, record) in state.linked.records where record.kind == TodayKinds.task && record["status"]?.text == "proposed" {
                    if !keep.contains(record.id) { state.linked.records[key] = nil }
                }
            }.lines.first { $0.id == "suggested" }
        }
        // Casey's, Farid's and Maya's are the three Moss would drop.
        #expect(try line(["p-casey", "o-farid", "o-maya"])?.title == "Moss would drop 3 suggestions")
        #expect(try line(["p-casey", "o-farid", "o-maya"])?.opens == .page(.suggested) && line(["p-casey"])?.title == "Moss would drop 1 suggestion")
        #expect(try line(["p-casey", "p-kenji"])?.title == "Suggested tasks, 1" && line([]) == nil)
        // With no suggestion waiting and nothing done, the day ends with the clock: no empty section, no heading.
        let bare = TodayCoreTests.pane("07:05", edit: only([]))
        #expect(bare.next.lines.isEmpty && bare.next.rows.isEmpty && !bare.items.contains { if case .line = $0 { true } else { false } })
    }

    @Test func thePageOfEveryOpenTaskHasItsDoorWhileItHoldsAnything() throws {
        // No task is open and none waits for an answer, but the assistant would drop three suggestions: the page
        // holds the way to them, so the door on Next's head is there, with no count of tasks to say.
        let dropping = pane("08:20") { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.task {
                if !["p-casey", "o-farid", "o-maya"].contains(record.id) { state.linked.records[key] = nil }
            }
            state.notes?.added = []
        }
        #expect(dropping.next.rows.isEmpty && dropping.next.door == ButtonPresentation("All tasks", role: .quiet, opens: .openTasks))
        // With nothing for the page to hold there is no door.
        #expect(pane("08:20", edit: only([])).next.door == nil)
    }

    // MARK: The priorities

    @Test func thePrioritiesAreNoThingOfTheDayAndOneLineOfTheListOfProjects() throws {
        func projects(_ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) throws -> ProjectsPage {
            guard case let .projects(page) = TodayFixtures.present(TodayFixtures.state(at: clock, edit: edit), at: clock).page(.projects) else {
                throw CancellationError()
            }
            return page
        }
        // No moment of the invented day draws the priorities in the day: every thing of it is another kind.
        for fixture in TodayFixtures.all + TodayFixtures.next {
            #expect(!fixture.app.pane.items.contains { $0.id.hasPrefix("priorit") }, "\(fixture.name)")
        }
        // The list of projects has the way to them as its first line: what they are, then how many are flagged, and
        // it opens the page where they are set.
        let heavy = try projects("11:30", edit: TodayFixtures.heavy)
        let line = try #require(heavy.priorities)
        #expect(line.id == "priorities" && line.title == "Priorities, 7" && line.opens == .page(.priorities))
        #expect(line.glyph == .edit && line.hint == nil, "nothing is suggested at 11:30")
        // It counts the projects the owner flagged, as the page it opens lists them, at any depth.
        guard case let .priorities(page) = TodayFixtures.present(TodayFixtures.state(at: "11:30", edit: TodayFixtures.heavy), at: "11:30").page(.priorities)
        else { return #expect(Bool(false)) }
        #expect(page.entries.count == 7 && page.entries.contains { $0.name == "Kitchen renovation" })
        // Where the assistant suggests a change of flag the line is led by its mark and says so to a screen
        // reader: in the morning it would lower one flag and flag one project more. What it would add is not
        // counted: it is no priority until the owner chooses.
        let morning = try #require(try projects("08:20").priorities)
        #expect(morning.glyph == .moss && morning.title == "Priorities, 6" && morning.opens == .page(.priorities))
        #expect(morning.hint == "Moss suggests a change. It opens the page where they are set, and nothing changes until you choose.")
        // A suggestion of the flag a project already has is no change.
        let same = try #require(
            try projects("08:20") { state in
                state.requests = state.requests.filter { $0.id != "req-security" }
                state.linked.records[RecordFold.key(TodayKinds.list, "ghorgs")]?.properties["priority"] = "low"
            }.priorities)
        #expect(same.glyph == .edit && same.hint == nil)
        // With no project flagged it is its name alone, and still the way to flag one.
        let unflagged = try projects("11:30") { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.list { state.linked.records[key]?.properties["priority"] = nil }
        }
        #expect(unflagged.priorities?.title == "Priorities" && unflagged.priorities?.glyph == .edit)
        // A repository with no project has none to flag, and no such line.
        let bare = try projects("11:30") { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.list { state.linked.records[key] = nil }
        }
        #expect(bare.priorities == nil && bare.empty == "No projects yet.")
    }
}

// MARK: Every open task

@Suite("All open tasks", .timeLimit(.minutes(10)))
struct OpenTasksTests {
    private func page(_ clock: String = "11:30", edit: (inout TodayApp.State) -> Void = TodayFixtures.heavy) throws -> OpenTasksPage {
        guard case let .openTasks(page) = TodayFixtures.present(TodayFixtures.state(at: clock, edit: edit), at: clock).page(.openTasks) else {
            throw CancellationError()
        }
        return page
    }

    @Test func aHeavyDayIsEightyOpenTasksMostWithNoDate() throws {
        let page = try page()
        let rows = page.groups.flatMap(\.rows)
        #expect(page.title == "All open tasks" && rows.count == 80 && Set(rows.map(\.id)).count == 80)
        #expect(page.filter.label == "Show" && page.filter.value == "All" && page.filter.options.selected?.count == "80" && page.empty == nil)
        // Most say nothing: no date, nobody waiting, and a flag is its stripe and no words.
        #expect(rows.filter { $0.line == nil }.count == 52)
        // Next still holds seven, and the door on its head says how many are open.
        let pane = TodayFixtures.present(TodayFixtures.state(at: "11:30", edit: TodayFixtures.heavy), at: "11:30").pane
        #expect(pane.next.rows.count == 7 && pane.next.door?.title == "All tasks, 80")
    }

    @Test func itIsGroupedByProjectTheFlaggedFirst() throws {
        let page = try page()
        // The flagged in flag order, then the others by the name they are drawn under, then what is on no
        // project, then a closed project that still holds open tasks.
        #expect(
            page.groups.map(\.name) == [
                "EU AI Act", "External API reliability", "Lantern", "Security hardening", "Hiring", "GitHub orgs", "Home › Kitchen renovation", "Bastion",
                "Home", "Home › Garden", "Home › Kitchen renovation › Appliances", "Northfield bring-up", "Paperwork",
                "Security hardening › Cluster lockdown", "Tally", "On no project", "Office move",
            ])
        #expect(page.groups.prefix(7).map(\.stripe.flag) == [.high, .high, .high, .high, .medium, .low, .low])
        #expect(page.groups.dropFirst(7).allSatisfy { $0.stripe.flag == nil })
        let closed = try #require(page.groups.last)
        #expect(closed.pill?.word == "Closed" && closed.rows.map(\.id) == ["h-officekeys", "h-expenses"] && closed.opens == .project("officemove"))
        let loose = try #require(page.groups.first { $0.id == OpenTasksPage.noProject })
        #expect(loose.tile == nil && loose.opens == nil && loose.rows.count == 14)
        #expect(page.groups.filter { $0.id != OpenTasksPage.noProject }.allSatisfy { $0.tile != nil && $0.opens == .project($0.id) })
    }

    @Test func eachRowHasItsTickAndOneLineOfWhyOrWhen() throws {
        let page = try page()
        let rows = Dictionary(uniqueKeysWithValues: page.groups.flatMap(\.rows).map { ($0.id, $0) })
        // Next's reason where a rule names it, in the same words.
        #expect(rows["p-vendor"]?.line == "Due today" && rows["h-credits"]?.line == "Was due Mon 16 Nov")
        #expect(rows["h-ingrid"]?.line == "Ingrid asked Mon 16 Nov 17:05" && rows["t-lin"]?.line == "On today's plan")
        // A task whose step has the stronger reason says the step's, by its name, as its row of Next does.
        #expect(rows["t-vigil"]?.line == "Review lockdown PR 1 is due today")
        // A task checked before the advice said who asked says the check's own words.
        #expect(rows["p-marcus"]?.line == "Marcus is waiting since Thu 22 Oct")
        // One that is in Next for its flag alone says nothing: its stripe says it.
        #expect(rows["h-custody"]?.line == nil && rows["h-custody"]?.stripe.flag == .high && rows["h-badges"]?.line == "Put off four times")
        // Else its real date: the day it is due, or the day it comes back.
        #expect(rows["h-dryrun"]?.line == "Due Tue 24 Nov" && rows["h-insurance"]?.line == "Due Mon 30 Nov")
        #expect(rows["h-compost"]?.line == "Comes back Mon 23 Nov" && rows["h-trial"]?.line == "Comes back today at 16:30")
        // Else nothing.
        #expect(rows["h-photos"]?.line == nil && rows["h-photos"]?.stripe == Stripe.none)
        for row in rows.values {
            #expect(row.tick.command == .done(row.id) && row.tick.role == .secondary && row.tick.iconOnly && row.opens == .task(row.id))
        }
        // Within a project: what a rule names first, in Next's order, then the rest by flag and the most recent.
        let extapi = try #require(page.groups.first { $0.id == "extapi" })
        #expect(extapi.rows.map(\.id) == ["p-vendor", "t-incident", "h-credits", "h-ingrid", "h-canary", "d-quota", "h-runbook", "h-retries"])
        // A step of an open task stands under that task on its page, not here; the task counts once.
        #expect(rows["s-pr2"] == nil && rows["t-vigil"] != nil)
    }

    /// The owner, 2 December, asked whether suggestions should be listed
    /// inside "All open tasks": "probably yes". The suggested tasks that
    /// wait for an answer stand in their project's group after its open
    /// tasks, each a task's row with the assistant's mark; what the
    /// assistant would drop stays on the suggested tasks' page alone. The
    /// page's count and the day's line count them, and the filter has
    /// "Suggested".
    @Test func thePageListsTheSuggestedTasksThatWaitForAnAnswerAsTasksRows() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
        await load(harness, "08:30")
        let app = await harness.presentation
        guard case let .openTasks(page) = app.page(.openTasks), case let .suggested(suggested) = app.page(.suggested) else {
            return #expect(Bool(false))
        }
        let rows = page.groups.flatMap(\.rows)
        let listed = rows.filter(\.suggested)
        // The ones to answer, as their own page groups them, and none of the ones the assistant would drop.
        let toAnswer = suggested.groups.filter { !$0.closed }.flatMap(\.items).map(\.id)
        let dropped = suggested.groups.filter(\.closed).flatMap(\.items).map(\.id)
        #expect(Set(listed.map(\.id)) == Set(toAnswer) && listed.count == 10 && dropped.count == 3)
        #expect(!rows.contains { dropped.contains($0.id) })
        // Each is a task's row: its tick answers it "Already done", a long press offers the rest, its words open
        // its page, and its line says who asked or who waits, as its row on the suggested tasks' page does.
        for row in listed {
            #expect(row.tick.command == .done(row.id) && row.tick.title == "Done" && row.tick.iconOnly && row.opens == .task(row.id))
            #expect(row.menu.map { $0.title } == ["Keep as a task", "Done", "Won't do", "Bad suggestion", "Not mine"], "\(row.id)")
            #expect(row.line?.isEmpty == false && (row.stripe.flag == nil || row.stripe.suggested), "\(row.id)")
        }
        let lines = Dictionary(uniqueKeysWithValues: suggested.groups.flatMap(\.items).map { ($0.id, $0.asked) })
        #expect(listed.allSatisfy { $0.line == lines[$0.id] })
        // An open task's row is as it was, with a task's menu.
        let open = rows.filter { !$0.suggested }
        #expect(!open.isEmpty && open.allSatisfy { $0.tick.title == "Done" && $0.menu.map { $0.title } == ["Done", "Won't do"] })
        // In each project's group the suggested ones stand after the open ones.
        for group in page.groups {
            let marks = group.rows.map(\.suggested)
            #expect(marks == marks.filter { !$0 } + marks.filter { $0 }, "\(group.name)")
        }
        #expect(page.groups.contains { group in group.rows.contains { $0.suggested } && group.rows.contains { !$0.suggested } })
        // The page's count and the door on Next's head count them; the suggested tasks' own line still says how
        // many wait.
        #expect(page.filter.options.selected?.count == String(rows.count) && rows.count == open.count + 10)
        #expect(app.pane.next.door?.title == "All tasks, \(rows.count)")
        #expect(page.lines.last?.title == "Suggested tasks, 10")
        // The filter has "Suggested", which lists them alone, in their groups; the search finds one by its name.
        let option = try #require(page.filter.options.rows.first { $0.id == "suggested" })
        #expect(option.name == "Suggested" && option.count == "10" && option.command == .filter(.openTasks(.suggested)))
        await harness.send(.filter(.openTasks(.suggested)))
        guard case let .openTasks(narrowed) = await harness.presentation.page(.openTasks) else { return #expect(Bool(false)) }
        #expect(narrowed.filter.value == "Suggested" && narrowed.groups.flatMap(\.rows).allSatisfy(\.suggested))
        #expect(Set(narrowed.groups.flatMap(\.rows).map(\.id)) == Set(toAnswer))
        let one = try #require(listed.first)
        #expect(narrowed.shown(typed: one.title).flatMap(\.rows).contains { $0.id == one.id })
        await harness.send(.filter(.openTasks(.all)))
        // Ticked on the page, it is answered "Already done": it leaves the page, and both counts follow.
        await harness.send(.done(one.id))
        #expect(writes(harness).flatMap(\.entries).first { $0.recordID == one.id }?.properties?["status"] == "done")
        let after = await harness.presentation
        guard case let .openTasks(fewer) = after.page(.openTasks) else { return #expect(Bool(false)) }
        #expect(!fewer.groups.flatMap(\.rows).contains { $0.id == one.id } && fewer.groups.flatMap(\.rows).count == rows.count - 1)
        #expect(after.pane.next.door?.title == "All tasks, \(rows.count - 1)")
        // With none to answer the option counts none, and chosen it says so.
        let none = try self.page(edit: { state in
            TodayFixtures.heavy(&state)
            state.drafts.filters.openTasks = .suggested
        })
        #expect(none.groups.isEmpty && none.empty == "No suggested task waits for an answer.")
    }

    @Test func theFilterIsOneListAndAChoiceTakesEffectAtOnce() async throws {
        let all = try page()
        #expect(all.filter.options.mark == .round)
        // By this hour of the heavy day every suggestion was answered: none waits, and a choice that holds nothing
        // is not offered.
        #expect(all.filter.options.rows.map(\.name) == ["All", "Someone is waiting", "Flagged projects", "No project", "Closed projects"])
        #expect(all.filter.options.rows.map(\.selected) == [true, false, false, false, false])
        // It is narrowed as every page is: each row sends the one filter command, and says how many it lists.
        #expect(all.filter.options.rows.map(\.command) == OpenTasksFilter.allCases.filter { $0 != .suggested }.map { .filter(.openTasks($0)) })
        #expect(all.filter.options.rows.map(\.count) == ["80", "4", "40", "14", "2"])
        // In the morning, with suggestions waiting, it is among them.
        let morning = DayEngine(TodayPresenter.day(TodayFixtures.state(at: "08:20"), now: TodayFixtures.at("08:20"), calendar: TodayFixtures.calendar))
            .openTasksPage
        #expect(morning.filter.options.rows.contains { $0.id == "suggested" && $0.count == "10" })
        #expect(!morning.filter.options.rows.contains { $0.count == "0" })
        #expect(all.filter.options.rows.allSatisfy { $0.line == nil })

        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30", edit: TodayFixtures.heavy)
        func shown(_ filter: OpenTasksFilter) async throws -> OpenTasksPage {
            await harness.send(.filter(.openTasks(filter)))
            guard case let .openTasks(page) = await harness.presentation.page(.openTasks) else { throw CancellationError() }
            return page
        }
        let waiting = try await shown(.waiting)
        #expect(waiting.filter.value == "Someone is waiting" && waiting.filter.options.selected?.id == "waiting")
        #expect(waiting.groups.flatMap(\.rows).map(\.id) == ["h-ingrid", "p-marcus", "t-wei", "p-tomas"])
        let flagged = try await shown(.flagged)
        #expect(flagged.filter.value == "Flagged projects" && flagged.groups.map(\.name).last == "Home › Kitchen renovation")
        #expect(flagged.groups.flatMap(\.rows).count == 40)
        let loose = try await shown(.none)
        #expect(loose.filter.value == "No project" && loose.groups.map(\.id) == [OpenTasksPage.noProject] && loose.groups[0].rows.count == 14)
        let closed = try await shown(.closed)
        #expect(closed.filter.value == "Closed projects" && closed.groups.map(\.name) == ["Office move"])
        // It is what the device holds, written nowhere, and "all" clears it.
        #expect(await harness.state.drafts.filters.openTasks == .closed)
        #expect(writes(harness).isEmpty)
        let back = try await shown(.all)
        #expect(back.filter.value == "All" && back.groups.count == 17)
        #expect(await harness.state.drafts.filters.openTasks == nil)
        // A filter that lists none says so in the groups' place.
        let quiet = try page(edit: { state in
            TodayFixtures.quiet(&state)
            state.drafts.filters.openTasks = .waiting
        })
        #expect(quiet.groups.isEmpty && quiet.empty == "No open task has someone waiting." && quiet.filter.options.selected?.count == "0")
        let nothing = try page(edit: only([]))
        #expect(nothing.groups.isEmpty && nothing.empty == "No task is open." && nothing.filter.options.selected?.count == "0")
        // The choice is kept with every page's filter, and choosing All again is the same as never choosing.
        var filters = Filters()
        filters.take(.openTasks(.flagged))
        #expect(filters.openTasks == .flagged)
        #expect(try JSONDecoder().decode(Filters.self, from: JSONEncoder().encode(filters)) == filters)
        filters.take(.openTasks(.all))
        #expect(filters == Filters())
    }

    @Test func theSearchFieldNarrowsTheRowsAsItIsTypedIn() throws {
        let page = try page()
        #expect(page.search == SearchField(placeholder: "Search open tasks", none: "No open task matches."))
        #expect(page.shown(typed: "") == page.groups && page.shown(typed: "   ") == page.groups)
        // Every word typed, in any order and whatever its case.
        #expect(page.shown(typed: "northfield rack").flatMap(\.rows).map(\.id) == ["h-rack"])
        #expect(page.shown(typed: "RACK order").flatMap(\.rows).map(\.id) == ["h-rack"])
        // A project's own name shows all of its rows, under its head.
        let tally = page.shown(typed: "tally")
        #expect(tally.map(\.name) == ["Tally"] && tally[0].rows.count == 4)
        // A part of a word matches as it is typed, in every group that holds it, and a group left with no row is not drawn.
        let part = page.shown(typed: "renat")
        #expect(part.map(\.name) == ["Hiring"] && part[0].rows.map(\.id) == ["h-bands"])
        #expect(page.shown(typed: "zebra crossing").isEmpty)
        // Accents do not have to be typed.
        let accented = try self.page(edit: only([task("j", name: "Read the article João sent")]))
        #expect(accented.shown(typed: "joao").flatMap(\.rows).map(\.id) == ["j"] && accented.shown(typed: "JOÃO").count == 1)
        // "On no project" is not a project's name to search by.
        #expect(page.shown(typed: "no project").flatMap(\.rows).isEmpty)
    }

    @Test func theSearchLooksThroughEveryOpenTaskWhateverTheFilter() throws {
        // Narrowed to who is waiting, the page lists four tasks; what is typed still finds any of the eighty, as
        // the projects' search finds any project: "No open task matches." is then true of all of them.
        let waiting = try page(edit: { state in
            TodayFixtures.heavy(&state)
            state.drafts.filters.openTasks = .waiting
        })
        #expect(waiting.groups.flatMap(\.rows).count == 4 && waiting.everything.flatMap(\.rows).count == 80)
        #expect(waiting.shown(typed: "") == waiting.groups)
        #expect(waiting.shown(typed: "northfield rack").flatMap(\.rows).map(\.id) == ["h-rack"])
        #expect(!waiting.groups.flatMap(\.rows).contains { $0.id == "h-rack" })
        #expect(waiting.shown(typed: "zebra crossing").isEmpty)
        // With every task listed, what the search looks through is what is listed.
        let all = try page()
        #expect(all.everything == all.groups)
    }

    @Test func itIsReachedByALinkOfTheAppsOwnScheme() throws {
        #expect(TodayLinks.link(.openTasks) == "substrate-today://tasks")
        #expect(TodayLinks.route("substrate-today://tasks") == .openTasks && TodayLinks.route("substrate-today://tasks/") == .openTasks)
        #expect(TodayLinks.route(try #require(URL(string: "substrate-today://tasks"))) == .openTasks)
        // A task's own link is not confused with it.
        #expect(TodayLinks.route("substrate-today://task/p-vendor") == .task("p-vendor"))
        // The door on Next's head opens the same page.
        let pane = TodayFixtures.present(TodayFixtures.state(at: "11:30"), at: "11:30").pane
        #expect(pane.next.door?.opens == .openTasks && pane.next.door?.title == "All tasks, 27")
    }

    @Test func tickingARowFinishesTheTaskAndItLeavesThePage() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30", edit: TodayFixtures.heavy)
        await harness.send(.done("h-photos"))
        guard case let .openTasks(page) = await harness.presentation.page(.openTasks) else { return #expect(Bool(false)) }
        #expect(page.filter.options.selected?.count == "79" && !page.groups.flatMap(\.rows).contains { $0.id == "h-photos" })
        #expect(await harness.presentation.pane.next.door?.title == "All tasks, 79")
    }
}

// MARK: Overlaps in a chain

@Suite("Meetings that overlap in a chain", .timeLimit(.minutes(10)))
struct OverlapChainTests {
    @Test func fourThatOverlapInARowAreOneChoice() throws {
        let day = engine("08:40")
        // Standup 17:00 to 17:30, Callum 17:20 to 17:40, the weekly 17:30 to 18:15, Marcus 17:40 to 18:00: each
        // overlaps the next, so they are one overlap and not two pairs.
        #expect(day.overlaps.map(\.id) == ["ov-henrik+karim", "ov-standup+callum+weekly+marcus", "ov-audit+cloud"])
        let chain = try #require(day.overlaps.first { $0.meetings.count == 4 })
        #expect(day.name(chain) == "The 17:20 overlap" && chain.chosen == nil)
        // Its options are the ways through it: every set of its meetings no two of which share time.
        let options = day.card(chain).options
        #expect(options.mark == .round && options.selected == nil)
        #expect(options.rows.map(\.name) == ["Lantern standup, then Beacon and Lantern weekly", "Lantern standup, then Marcus", "Callum, then Marcus"])
        #expect(options.rows[1].line == "You go to Lantern standup and Marcus. Callum and Beacon and Lantern weekly are left.")
        let event = TodayFixtures.eventKind
        #expect(options.rows[1].id == "\(event)/standup+\(event)/marcus")
        // Two that only touch do not overlap, and two that start together have no "both".
        #expect(DayEngine.shareTime(chain.meetings[0], chain.meetings[1]) && !DayEngine.shareTime(chain.meetings[0], chain.meetings[2]))
        #expect(day.card(day.overlaps[0]).options.rows.map(\.name) == ["Henrik", "Karim"])
        // Past ten meetings each alone is an option: the ways through are not worked out.
        #expect(DayEngine.ways(through: Array(repeating: chain.meetings[0], count: 11)).count == 11)
    }

    @Test func theChoiceIsWrittenOnceAndStrikesTheOnesNotGoneTo() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30") { state in
            // The plan was saved with the chain left open.
            let key = RecordFold.key(TodayKinds.plan, "d20261119")
            guard let overlaps = state.linked.records[key]?.properties["overlaps"]?.array else { return }
            state.linked.records[key]?.properties["overlaps"] = .array(overlaps.filter { ($0["events"]?.array?.count ?? 0) != 4 })
        }
        func rows() async -> [MeetingRow] {
            await harness.presentation.pane.items.compactMap { if case let .meeting(row) = $0 { row } else { nil } }.filter {
                $0.tie?.id.contains("standup") == true
            }
        }
        // To choose: the four lines are tied as one, and the last asks, once.
        let open = await rows()
        #expect(open.map(\.id) == ["standup", "callum", "weekly", "marcus"] && open.allSatisfy { $0.tie?.toChoose == true && !$0.off })
        #expect(open.map { $0.tie?.second } == [false, true, true, true] && open.map { $0.tie?.last } == [false, false, false, true])
        #expect(open.compactMap { $0.tie?.ask } == ["These four overlap. Choose which you go to."])
        #expect(open[0].tie?.others == ["callum", "weekly", "marcus"])
        let event = TodayFixtures.eventKind
        await harness.send(.decideOverlap("ov-standup+callum+weekly+marcus", option: "\(event)/callum+\(event)/marcus"))
        let entry = try #require(writes(harness).flatMap(\.entries).last)
        #expect(entry.kind == TodayKinds.plan)
        let kept = try #require(entry.properties?["overlaps"]?.array?.last)
        #expect(kept["chosen"] == .string("\(event)/callum+\(event)/marcus"))
        #expect(kept["events"]?.array?.count == 4)
        let chosen = await rows()
        #expect(chosen.filter(\.off).map(\.id) == ["standup", "weekly"] && chosen.allSatisfy { $0.tie?.toChoose == false && $0.tie?.ask == nil })
    }

    @Test func aPairStillAsksAsBeforeAndItsLinesStayTogetherInToday() throws {
        let pane = pane("11:30", edit: TodayFixtures.unchosen)
        let rows = timeline(pane).compactMap { item -> MeetingRow? in if case let .meeting(row) = item { row } else { nil } }
        let pair = rows.filter { $0.tie?.id == "ov-henrik+karim" }
        #expect(pair.map(\.id) == ["henrik", "karim"] && pair[1].tie?.ask == "These two overlap. Choose one." && pair[0].tie?.ask == nil)
        let at = try #require(rows.firstIndex { $0.id == "henrik" })
        #expect(rows[at + 1].id == "karim", "nothing stands between the lines of one overlap")
    }
}

// MARK: Harness

private func environment(_ clock: String) -> AppEnvironment {
    var environment = AppEnvironment.testing(clock: TestClock(now: TodayFixtures.at(clock)))
    environment.timeZone = TodayFixtures.zone
    return environment
}

/// The root at a moment of the invented day, laid over through its own events.
private func load(_ harness: ControllerHarness<TodayApp>, _ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) async {
    let state = TodayFixtures.state(at: clock, edit: edit)
    await harness.deliver(.discovered(TodayFixtures.discovery))
    await harness.deliver(.records(.loaded(Array(state.linked.records.values), cursor: nil, queue: [])))
    await harness.deliver(
        .localRead(
            notes: state.notes, windows: state.windows, sources: state.sources, moss: nil, at: TodayFixtures.at(clock),
            today: CivilDay(year: 2026, month: 11, day: 19), zone: TodayFixtures.zone.identifier))
    await harness.deliver(.windowsRead(state.windows, requests: state.requests, stale: []))
    await harness.deliver(.contactsRead(Array(state.contacts.values), asked: []))
    await harness.deliver(.permission(.on))
    harness.clearTrace()
}

private func writes(_ harness: ControllerHarness<TodayApp>) -> [LocalWrite] {
    harness.effects.compactMap { effect -> LocalWrite? in if case let .records(.enqueue(write)) = effect { write } else { nil } }
}
