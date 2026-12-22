import Foundation
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateTesting
import Testing

@testable import TodayCore

// The words, decided once: what the core says of one thing it says the
// same way on every row, card and page. One suite a decision, each pinned
// on the producer the screens share and on the screens that draw it.

private func engine(_ clock: String = "11:30", edit: (inout TodayApp.State) -> Void = { _ in }) -> DayEngine {
    DayEngine(TodayPresenter.day(TodayFixtures.state(at: clock, edit: edit), now: TodayFixtures.at(clock), calendar: TodayFixtures.calendar))
}

/// The invented day with its own tasks, suggestions and advice taken out
/// and `records` laid in their place, so a line reads exactly what the test
/// gives it.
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

/// Every word a presentation holds, as one text: what a test looks through
/// for a form no line may take, wherever it is drawn.
private func words(_ value: some Encodable) throws -> String {
    let encoder = JSONEncoder()
    // In the order of the keys' names, so a pattern over the text holds from run to run.
    encoder.outputFormatting = [.withoutEscapingSlashes, .sortedKeys]
    return String(decoding: try encoder.encode(value), as: UTF8.self)
}

/// The pane and every page of a day, as one text.
private func everyWord(_ engine: DayEngine) throws -> String {
    var routes: [TodayRoute] = [.priorities, .projects, .plan, .suggested, .openTasks, .notWithYou, .updates]
    routes += engine.day.lists.map { .project($0.id) } + engine.day.tasks.map { .task($0.id) } + engine.todaysMeetings.map { .meeting($0.id) }
    return try ([words(engine.pane)] + routes.map { try words(engine.page($0)) }).joined(separator: "\n")
}

@Suite("One form for a moment", .timeLimit(.minutes(10)))
struct MomentTests {
    private let calendar = TodayFixtures.calendar
    private let now = TodayFixtures.at("11:30")

    @Test func aMomentIsItsDateAndItsClockTimeAndOneOfTodayIsToday() {
        func stamp(_ clock: String, day: Int = 0) -> String { Words.stamp(TodayFixtures.at(clock, day: day), now: now, calendar) }
        // Weekday, day, month, time.
        #expect(stamp("18:55", day: -1) == "Wed 18 Nov 18:55" && stamp("00:10", day: 1) == "Fri 20 Nov 00:10")
        // Today is said as today, earlier or later in it: never today's date beside a time.
        #expect(stamp("08:05") == "today 08:05" && stamp("23:59") == "today 23:59" && stamp("00:00") == "today 00:00")
        // Another year is said.
        #expect(stamp("09:05", day: -324) == "Tue 30 Dec 2025 09:05")
        // With no time it is its date, a real one, today's too: "Wed 18 Nov".
        #expect(Words.date(TodayFixtures.at("18:55", day: -1), now: now, calendar) == "Wed 18 Nov")
        #expect(Words.date(now, now: now, calendar) == "Thu 19 Nov")
        // What a check wrote in its own words has its days and months written the same way.
        #expect(Words.shortDates("Wei Zhao, since Thursday 19 November") == "Wei Zhao, since Thu 19 Nov")
    }

    @Test func noLineOfTheDayOrOfAPageSaysAWeekdayAloneWithATimeOrTodaysDateBesideOne() throws {
        // The day with where each thing starts: sessions that asked, ended and run, a thread read live, a reply
        // that may have gone, the suggested tasks and the pages behind every line.
        for name in ["reply-writing", "reply-cannot-tell"] {
            let scene = try #require(TodayFixtures.replyStates.first { $0.name == name })
            let all = try everyWord(engine(edit: scene.edit))
            // "Tue 23:08", "Thursday 11:20": a weekday and a time with no date between them.
            #expect(all.firstMatch(of: /\b(Mon|Tue|Wed|Thu|Fri|Sat|Sun)[a-z]* \d{1,2}:\d{2}/) == nil, "\(name)")
            // "Thu 19 Nov 08:05", "Thursday 19 November at 08:05": today is said as today where a time follows.
            #expect(all.firstMatch(of: /(Thu|Thursday) 19 Nov(ember)?,? (at )?\d{1,2}:\d{2}/) == nil, "\(name)")
            // When something was heard or suggested is a moment, not a day named from today.
            #expect(!all.contains("Heard on ") && !all.contains("Suggested on ") && !all.contains("Heard yesterday"))
        }
        // A session's line, what was said in a thread since, and a session that runs.
        let scene = try #require(TodayFixtures.replyStates.first { $0.name == "reply-writing" })
        let day = engine(edit: scene.edit)
        #expect(day.sessionsBack.map(\.line) == ["Finished Tue 17 Nov 23:08", "Asked you something Tue 17 Nov 12:29"])
        #expect(day.notWithYou.sessions.map(\.line) == ["Running, last active today 11:28"])
        let pilot = try #require(day.day.task("s-pilot"))
        #expect(day.reply(pilot)?.since?.lines.map(\.time) == ["Wed 18 Nov 19:20", "today 09:02"])
    }

    @Test func whenATaskIsDueIsSaidInOneSetOfWordsOnEveryLine() throws {
        let records = [
            task("today", list: "extapi", ["dueDay": "2026-11-19"]), task("at-noon", list: "extapi", ["dueAt": "2026-11-19T12:00:00Z"]),
            task("this-morning", list: "extapi", ["dueAt": "2026-11-19T09:00:00Z"]), task("wednesday", list: "extapi", ["dueDay": "2026-11-18"]),
            task("friday", list: "extapi", ["dueDay": "2026-11-20"]), task("friday-at-nine", list: "extapi", ["dueAt": "2026-11-20T09:00:00Z"]),
            task("no-day", list: "extapi"),
            // A step that is due, under a task that is not.
            task("step", list: "extapi", ["parent": .string("\(TodayKinds.task)/no-day"), "dueDay": "2026-11-20"]),
        ]
        let day = engine(edit: only(records))
        func item(_ id: String) -> TaskItem { day.day.task(id)! }
        let said = [
            "today": "Due today", "at-noon": "Due today at 12:00", "this-morning": "Was due today at 09:00", "wednesday": "Was due Wed 18 Nov",
            "friday": "Due Fri 20 Nov", "friday-at-nine": "Due Fri 20 Nov",
        ]
        guard case let .openTasks(open) = day.page(.openTasks), case let .project(project) = day.page(.project("extapi")) else {
            return #expect(Bool(false))
        }
        let rows = Dictionary(uniqueKeysWithValues: open.groups.flatMap(\.rows).map { ($0.id, $0) })
        let lines = Dictionary(uniqueKeysWithValues: (project.tasks + project.rest).map { ($0.id, $0) })
        for (id, words) in said {
            // The one producer, the page of every open task, the project's page, and the task's own page.
            #expect(day.dueWords(item(id)) == words, "\(id)")
            #expect(rows[id]?.line == words && lines[id]?.line == words, "\(id)")
            guard case let .task(page) = day.page(.task(id)) else { return #expect(Bool(false)) }
            #expect(page.line == words, "\(id)")
        }
        // Next says the same of the ones it holds, and holds none that is due on a later day.
        let next = Dictionary(uniqueKeysWithValues: day.nextEntries.compactMap { entry in entry.reason.map { (entry.task.id, $0) } })
        #expect(next == said.filter { !$0.key.hasPrefix("friday") })
        // A step's line under its task, and a project's most pressing thing.
        #expect(lines["step"]?.line == "Due Fri 20 Nov" && day.stepList(item("no-day"))?.items.first?.line == "Due Fri 20 Nov")
        #expect(day.dueWords(item("no-day")) == nil && lines["no-day"]?.line == nil)
        guard case let .projects(projects) = day.page(.projects) else { return #expect(Bool(false)) }
        #expect(projects.everything.first { $0.id == "extapi" }?.pressing == "Was due Wed 18 Nov: A task")
        // What the plan says of a task yesterday left.
        guard case let .plan(plan) = day.page(.plan) else { return #expect(Bool(false)) }
        #expect(plan.left.first { $0.id == "wednesday" }?.line == "Was due Wed 18 Nov")
    }

    @Test func aTaskStillOnItsWayToTheServerWasAddedTodayAndNeverAtThePresentMinute() throws {
        // Typed today. One has its record's own stamp; the other is still on its way, and has none.
        var stamped = task("stamped", list: "extapi")
        stamped.createdAt = TodayFixtures.stamp(TodayFixtures.at("09:12"))
        let made = task("pending", list: "extapi")
        let pending = Record(id: made.id, kind: made.kind, properties: made.properties, version: 1)
        let day = engine(edit: only([stamped, pending]) { $0.notes?.added = ["stamped", "pending"] })
        let waiting = try #require(day.day.task("pending"))
        let typed = try #require(day.day.task("stamped"))
        #expect(waiting.createdAt == .distantPast)
        #expect(day.addedWords(typed) == "You added it at 09:12" && day.addedWords(waiting) == "You added it today")
        // Next's reason, the page of every open task, a project's page and the task's own line say the same.
        let next = Dictionary(uniqueKeysWithValues: day.nextEntries.compactMap { entry in entry.reason.map { (entry.task.id, $0) } })
        #expect(next == ["stamped": "You added it at 09:12", "pending": "You added it today"])
        guard case let .openTasks(open) = day.page(.openTasks), case let .project(project) = day.page(.project("extapi")) else {
            return #expect(Bool(false))
        }
        #expect(open.groups.flatMap(\.rows).first { $0.id == "pending" }?.line == "You added it today")
        #expect(project.tasks.first { $0.id == "pending" }?.line == "You added it today" && day.reason(waiting) == "You added it today")
        let all = try everyWord(day)
        #expect(!all.contains("You added it at 11:30"))
    }

    @Test func whatWasHeardDoneCheckedOpenedAndPutOffIsSaidAsAMoment() throws {
        let day = engine { TodayFixtures.starts(&$0) }
        // Heard and suggested, as a suggestion's own line says them.
        let kenji = try #require(day.day.task("p-kenji"))
        #expect(day.origin(kenji) == "Heard Wed 18 Nov 21:37, from a message, with Kenji")
        #expect(day.askedLine(kenji).line == "Heard Wed 18 Nov 21:37, with Kenji")
        // Done: a clock time of today, as "Sent at 11:43." is, and the moment for one of another day.
        var done = try #require(day.day.task("t-lin"))
        done.status = .done
        done.completedAt = TodayFixtures.at("09:20")
        #expect(day.finishedWords(done) == "Done at 09:20")
        done.completedAt = TodayFixtures.at("16:52", day: -2)
        #expect(day.finishedWords(done) == "Done Tue 17 Nov 16:52")
        done.completedAt = nil
        #expect(day.finishedWords(done) == "Done")
        // A task moved to later: when it comes back.
        let lin = try #require(day.day.task("t-lin"))
        var moved = lin
        moved.notBefore = TodayFixtures.at("16:30")
        #expect(day.comesBack(moved) == "Comes back today at 16:30")
        moved.notBefore = TodayFixtures.at("09:00", day: 4)
        #expect(day.comesBack(moved) == "Comes back Mon 23 Nov" && day.comesBack(lin) == nil)
        // Since when the updates are read, and when a meeting's dossier was checked on another day.
        #expect(day.updatesPage.coverage?.firstMatch(of: /^Since (today|[A-Z][a-z]{2} \d{1,2} [A-Z][a-z]{2}) \d{2}:\d{2}\.$/) != nil)
    }
}

@Suite("Who waits on whom", .timeLimit(.minutes(10)))
struct WaitingWordsTests {
    /// The check of a task: someone is waiting, in its own words.
    private func waiting(_ task: String, _ words: String, _ more: [String: JSONValue] = [:], open: Bool = true) -> Record {
        TodayFixtures.advice(
            task, "task", "It was asked for.", check: ["verdict": "show", "waiting": .string(words)].merging(more) { _, new in new }, open: open)
    }

    @Test func someoneWaitingOnTheOwnerIsSaidInOneFrameAndNeverAsANameAndADateAlone() throws {
        let records = [
            task("marcus", list: "lantern", ["people": [.string(TodayFixtures.person("marcus"))]]), waiting("marcus", "Marcus Bell, since Thursday 22 October"),
            // The task names no contact: the first word of the name as it was written.
            task("ana", list: "lantern"), waiting("ana", "Ana Lima, since Monday 16 November."),
            // A name the mirror wrote as an address, two people, and words that name no person.
            task("address", list: "lantern"), waiting("address", "andrei.popescu@example.com, since Tuesday 17 November"),
            task("two", list: "lantern"), waiting("two", "Ana Lima and Ben Ortiz, since Monday 16 November"),
            task("group", list: "lantern"), waiting("group", "The pilot group, since Friday 13 November"),
            task("other", list: "lantern"), waiting("other", "two people in the launch channel"),
            // Who asked and when, written by code: said before the check's own sentence.
            task("lena", list: "lantern"),
            waiting("lena", "Lena Brandt, since Tuesday 17 November", ["asker": "Lena Brandt", "askedAt": "2026-11-17T18:55:00Z"]),
            task("suggested", list: "lantern", status: "proposed"), waiting("suggested", "Wei Zhao, since Thursday 19 November", open: false),
        ]
        let day = engine(edit: only(records))
        let said = [
            "marcus": "Marcus is waiting since Thu 22 Oct", "ana": "Ana is waiting since Mon 16 Nov", "address": "Andrei is waiting since Tue 17 Nov",
            "two": "Ana and Ben are waiting since Mon 16 Nov", "group": "The pilot group is waiting since Fri 13 Nov",
            "other": "two people in the launch channel", "lena": "Lena asked Tue 17 Nov 18:55", "suggested": "Wei is waiting since Thu 19 Nov",
        ]
        guard case let .openTasks(open) = day.page(.openTasks), case let .suggested(page) = day.page(.suggested) else { return #expect(Bool(false)) }
        let rows = Dictionary(uniqueKeysWithValues: open.groups.flatMap(\.rows).map { ($0.id, $0) })
        let next = Dictionary(uniqueKeysWithValues: day.nextEntries.compactMap { entry in entry.reason.map { (entry.task.id, $0) } })
        for (id, words) in said {
            let item = try #require(day.day.task(id))
            // The one producer; a row of Next; and its row on the page of every open task, a suggested one's too.
            #expect(day.waitingWords(item) == words, "\(id)")
            #expect(rows[id]?.line == words, "\(id)")
            if next[id] != nil { #expect(next[id] == words, "\(id)") }
        }
        // Next holds seven of them, each with the same words.
        #expect(next.count == 7 && next.values.allSatisfy { said.values.contains($0) })
        // A suggested task's row on its own page, and its opened card under what was said.
        let wei = try #require(page.items.first { $0.id == "suggested" })
        #expect(wei.asked == "Wei is waiting since Thu 19 Nov" && wei.waiting == nil)
        let (suggested, marcus, two) = (day.day.task("suggested")!, day.day.task("marcus")!, day.day.task("two")!)
        #expect(day.suggestedItem(suggested, own: true).waiting == "Wei is waiting since Thu 19 Nov")
        // A project's row names the same people the same way.
        #expect(day.waiter(marcus) == "Marcus" && day.waiter(two) == "Ana and Ben")
        guard case let .projects(projects) = day.page(.projects) else { return #expect(Bool(false)) }
        let lantern = try #require(projects.everything.first { $0.id == "lantern" })
        #expect(lantern.pressing?.hasSuffix(" waiting: A task") == true && lantern.line == "7 open, 8 waiting")
        // No line anywhere is a name, a comma and "since": that shape says nothing of who waits on whom.
        let all = try everyWord(day)
        #expect(all.firstMatch(of: /"[A-Z][A-Za-z .@]*, since [A-Z]/) == nil && !all.contains("Waiting on you:") && !all.contains("is waiting on you for it"))
    }

    @Test func theOwnerWaitingOnSomeoneIsSaidTheOtherWayRoundEverywhere() throws {
        let day = engine { TodayFixtures.starts(&$0) }
        // The owner said they are waiting on Andrei for it: its row on the page of what is not with them, its row on
        // the page of every open task, and its own card say the same words.
        let capacity = try #require(day.day.task("s-capacity"))
        let row = try #require(day.notWithYou.waiting.first { $0.id == "s-capacity" })
        #expect(row.line == "Waiting on Andrei since Wed 18 Nov" && day.holderLine(capacity) == row.line)
        #expect(day.holding(capacity)?.line == row.line)
        guard case let .openTasks(open) = day.page(.openTasks) else { return #expect(Bool(false)) }
        #expect(open.groups.flatMap(\.rows).first { $0.id == "s-capacity" }?.line == row.line)
        // Who waits on the owner for the same task is said under it the way Next says it: who asked, and when.
        #expect(row.waiting == "Lena asked Wed 18 Nov 09:48")
        // With no time on the advice, that she waits; and the check's own words where it names nobody as asking.
        let untimed = engine {
            TodayFixtures.starts(&$0)
            $0.linked.records[RecordFold.key(TodayKinds.advice, "s-capacity")]?.properties["askedAt"] = nil
            $0.linked.records[RecordFold.key(TodayKinds.task, "s-capacity")]?.properties["originAt"] = nil
        }
        #expect(untimed.notWithYou.waiting.first { $0.id == "s-capacity" }?.waiting == "Lena is waiting")
        let checked = engine {
            TodayFixtures.starts(&$0)
            $0.linked.records[RecordFold.key(TodayKinds.advice, "s-capacity")]?.properties["asker"] = nil
            $0.linked.records[RecordFold.key(TodayKinds.advice, "s-capacity")]?.properties["waiting"] = "Lena Fischer, since Wednesday 18 November"
        }
        #expect(checked.notWithYou.waiting.first { $0.id == "s-capacity" }?.waiting == "Lena is waiting since Wed 18 Nov")
        // The person waited on is not said to wait on the owner as well.
        let same = engine {
            TodayFixtures.starts(&$0)
            $0.linked.records[RecordFold.key(TodayKinds.advice, "s-capacity")]?.properties["asker"] = nil
            $0.linked.records[RecordFold.key(TodayKinds.advice, "s-capacity")]?.properties["waiting"] = "Andrei Popa, since Wednesday 18 November"
        }
        #expect(same.notWithYou.waiting.first { $0.id == "s-capacity" }?.waiting == nil)
        // Back after three quiet days, and back because something was said: both name the person the same way.
        let contract = try #require(day.day.task("s-contract"))
        #expect(day.quiet(contract) == "No answer from Ines since Sun 15 Nov")
    }

    @Test func aPersonIsNamedOneWayOnEveryRow() {
        let day = engine()
        let marcus = Person(path: TodayFixtures.person("marcus"), name: "Marcus Bell")
        // The contact's own name inside a sentence where the task names the contact; else the first word of the
        // name as it was written; and what is not written as a person's name is, as it is.
        #expect(day.rowName("Marcus Bell", among: [marcus]) == "Marcus" && day.rowName("marcus bell", among: [marcus]) == "Marcus")
        #expect(day.rowName("Ana Lima", among: []) == "Ana" && day.rowName("ana.lima@example.com", among: []) == "Ana")
        #expect(day.rowName("The pilot group", among: []) == "The pilot group" && day.rowName("two people in #launch", among: []) == "two people in #launch")
        #expect(DayEngine.names(in: "Ana Lima and Ben Ortiz") == ["Ana Lima", "Ben Ortiz"] && DayEngine.names(in: "Ana, Ben & Cy") == ["Ana", "Ben", "Cy"])
        #expect(DayEngine.waitingParts("Ana Lima, since Monday 23 November.")?.since == "Monday 23 November")
        #expect(DayEngine.waitingParts("Ana Lima") == nil && DayEngine.waitingParts(", since Monday") == nil)
    }
}

@Suite("The flag is not a reason", .timeLimit(.minutes(10)))
struct FlagReasonTests {
    @Test func aRowThatIsInNextForItsFlagAloneDrawsNoReasonAndOneWithAnotherReasonSaysIt() throws {
        let records = [
            task("flag-only", list: "extapi", flag: "high"),
            // Flagged High, and due, put off, or asked for: each says its other reason, an earlier rule's or a later one's.
            task("flag-due", list: "extapi", flag: "high", ["dueDay": "2026-11-19"]),
            task("flag-put-off", list: "extapi", flag: "high", ["deferrals": 2]),
            task("flag-waited", list: "extapi", flag: "high"),
            TodayFixtures.advice(
                "flag-waited", "task", "It was asked for.", check: ["verdict": "show", "waiting": "Ana Lima, since Monday 16 November"], open: true),
            task("put-off", list: "extapi", ["deferrals": 2]),
        ]
        let day = engine(edit: only(records))
        let entries = Dictionary(uniqueKeysWithValues: day.nextEntries.map { ($0.task.id, $0) })
        // The rule that holds first puts it there; the line never says the flag.
        #expect(entries["flag-only"]?.rule == .flagged && entries["flag-only"]?.reason == nil)
        #expect(entries["flag-due"]?.rule == .due && entries["flag-due"]?.reason == "Due today")
        #expect(entries["flag-waited"]?.rule == .waiting && entries["flag-waited"]?.reason == "Ana is waiting since Mon 16 Nov")
        #expect(entries["flag-put-off"]?.rule == .flagged && entries["flag-put-off"]?.reason == "Put off twice")
        #expect(entries["put-off"]?.rule == .putOff && entries["put-off"]?.reason == "Put off twice")
        // His High flag still leads the order, whatever the line says.
        #expect(Set(day.nextEntries.prefix(4).map(\.task.id)) == ["flag-only", "flag-due", "flag-put-off", "flag-waited"])
        // The row: its title and its project line, no reason, and the stripe that says the flag, to a screen reader too.
        let row = try #require(day.pane.next.rows.first { $0.id == "task:flag-only" }?.row)
        #expect(row.line == nil && row.project?.name == "External API reliability" && row.stripe == Stripe(.high))
        #expect(day.pane.next.rows.first { $0.id == "task:flag-put-off" }?.row.line == "Put off twice")
        // The page of every open task says no reason for it either, and no line anywhere is the flag's word.
        guard case let .openTasks(open) = day.page(.openTasks) else { return #expect(Bool(false)) }
        let rows = Dictionary(uniqueKeysWithValues: open.groups.flatMap(\.rows).map { ($0.id, $0) })
        #expect(rows["flag-only"]?.line == nil && rows["flag-only"]?.stripe.flag == .high && rows["flag-put-off"]?.line == "Put off twice")
        #expect(day.pane.next.rows.allSatisfy { $0.row.line != "High" } && open.groups.flatMap(\.rows).allSatisfy { $0.line != "High" })
    }
}

@Suite("A line that stands for items", .timeLimit(.minutes(10)))
struct CountLineTests {
    @Test func aLineThatStandsForItemsIsItsNounThenItsCountInDigits() throws {
        #expect(Words.counted("All tasks", 80) == "All tasks, 80" && Words.counted("Suggested tasks", 1) == "Suggested tasks, 1")
        // What looks done, under Next's rows; what is not with the owner and the suggested tasks, at the head of
        // the page of every open task: each line that stands for items names them and then says how many, in
        // digits. So does the door on Next's head, of every open task.
        let day = engine { state in
            TodayFixtures.settled(&state)
            TodayFixtures.starts(&state)
        }
        let pane = day.pane
        var titles: [String: String] = [:]
        for item in pane.items { if case let .line(line) = item { titles[line.id] = line.title } }
        for line in day.openTasksPage.lines { titles[line.id] = line.title }
        #expect(titles["looksdone"] == "Tasks that look done, 3" && titles["notwithyou"] == "Not with you now, 2")
        #expect(pane.next.door?.title.firstMatch(of: /^All tasks, \d+$/) != nil && titles["opentasks"] == nil)
        // In the morning, before the suggested tasks are answered, their line counts the ones to answer.
        for line in engine("08:20").openTasksPage.lines { titles[line.id] = line.title }
        #expect(titles["suggested"] == "Suggested tasks, 10")
        // No line of the day starts with its number, and none says a number with no noun.
        for (id, title) in titles { #expect(title.first?.isNumber == false, "\(id): \(title)") }
    }

    @Test func theLineThatOpensThePrioritiesNamesThemAndThenSaysHowMany() throws {
        // Seven flagged projects: the line at the head of the list of projects says what and then how many, as
        // every line that stands for items does, and never the number first.
        let line = try #require(engine(edit: TodayFixtures.heavy).prioritiesLine)
        #expect(line.title == "Priorities, 7" && line.title.first?.isNumber == false)
    }

    @Test func takingMossAnswerSaysBothForTwoAndAllFromThree() {
        #expect(DayEngine.takeWords(taking: 1, of: 1) == "Take Moss's answer")
        #expect(DayEngine.takeWords(taking: 2, of: 2) == "Take Moss's answer for both")
        #expect(
            DayEngine.takeWords(taking: 3, of: 3) == "Take Moss's answer for all 3"
                && DayEngine.takeWords(taking: 22, of: 22) == "Take Moss's answer for all 22")
        // Some have an answer already: how many it takes, of how many.
        #expect(
            DayEngine.takeWords(taking: 1, of: 2) == "Take Moss's answer for 1 of 2" && DayEngine.takeWords(taking: 3, of: 8) == "Take Moss's answer for 3 of 8"
        )
    }

    @Test func theSuggestedTasksBarSaysItsNumbersInDigitsAsItsButtonDoes() throws {
        let day = engine("08:30") { state in
            state.drafts.suggested = ["p-kenji": .task, "p-tomas": .task, "p-marcus": .dismiss, "p-ticket": .done]
        }
        let page = day.suggestedPage
        #expect(page.save.save.title == "Save 4 answers" && page.save.line == "2 are kept as tasks, 1 is closed as done and 1 is closed as not done.")
        // One of each is said in digits too, and never a word beside a digit.
        let two = engine("08:30") { $0.drafts.suggested = ["p-kenji": .task, "p-marcus": .dismiss] }.suggestedPage
        #expect(two.save.save.title == "Save 2 answers" && two.save.line == "1 is kept as a task and 1 is closed as not done.")
        let said = Set(((two.save.line ?? "") + " " + (page.save.line ?? "")).lowercased().split(whereSeparator: { !$0.isLetter }).map(String.init))
        #expect(said.isDisjoint(with: Words.numbers.map { $0.lowercased() }))
        // Every group of the page that holds something to answer says how many.
        #expect(!page.groups.isEmpty && page.groups.allSatisfy { $0.count.flatMap(Int.init) != nil })
    }
}

@Suite("A task added today says so", .timeLimit(.minutes(10)))
struct AddedTodayTests {
    @Test func aTaskMadeTodayAndPutOnTodayWasAddedAndNeverMovedToToday() throws {
        // The owner asked the assistant to add it this evening: its record was written at 20:54 and says "not before"
        // that moment. It was never on another day. It is not among the tasks typed into the field on this device.
        var asked = task("trip", name: "Look at flights and hotels for the January trip", list: "home", ["notBefore": "2026-11-19T20:54:00Z"])
        asked.createdAt = "2026-11-19T20:54:27Z"
        // Made this morning and put on today's order at its start, and one made last week and moved to today.
        var morning = task("morning", list: "home", ["notBefore": "2026-11-19T00:00:00Z"])
        morning.createdAt = "2026-11-19T09:12:00Z"
        let moved = task("moved", list: "home", day: -6, ["notBefore": "2026-11-19T00:00:00Z"])
        // Made today with no day of its own: nothing puts it on today.
        var loose = task("loose", list: "home")
        loose.createdAt = "2026-11-19T10:00:00Z"
        let day = engine("21:30", edit: only([asked, morning, moved, loose]))
        let next = Dictionary(uniqueKeysWithValues: day.nextEntries.compactMap { entry in entry.reason.map { (entry.task.id, $0) } })
        #expect(next == ["trip": "You added it at 20:54", "morning": "You added it at 09:12", "moved": "Moved to today"])
        #expect(day.nextEntries.allSatisfy { $0.rule == .planned })
        let (trip, old, bare) = (day.day.task("trip")!, day.day.task("moved")!, day.day.task("loose")!)
        #expect(day.addedToday(trip) && !day.addedToday(old) && !day.addedToday(bare))
        // The page of every open task, its project's page and its own page say the same.
        guard case let .openTasks(open) = day.page(.openTasks), case let .project(project) = day.page(.project("home")),
            case let .task(page) = day.page(.task("trip"))
        else { return #expect(Bool(false)) }
        #expect(open.groups.flatMap(\.rows).first { $0.id == "trip" }?.line == "You added it at 20:54")
        #expect(project.tasks.first { $0.id == "trip" }?.line == "You added it at 20:54" && page.line == "You added it at 20:54")
        // The close of the day does not say of it that it was not done today: it was added this evening.
        let carry = day.wrapCard.carry
        #expect(carry.first { $0.id == "trip" }?.why == "You added it at 20:54" && carry.first { $0.id == "moved" }?.why == "It was not done today")
    }
}

@Suite("A session says what its record holds", .timeLimit(.minutes(10)))
struct SessionWordsTests {
    private func session(_ id: String, _ state: String, _ more: [String: JSONValue]) -> Record {
        let properties: [String: JSONValue] = ["name": .string("Session \(id)"), "tool": "t3", "host": "arakasa", "state": .string(state)]
        return Record(id: id, kind: TodayKinds.session, properties: properties.merging(more) { _, new in new }, version: 1)
    }

    @Test func aRunningSessionSaysWhenItWasLastActiveAndOneLongQuietIsNotSaidToRun() throws {
        // Made on Monday, with a run in progress that was last active two minutes ago; made today and silent for
        // forty minutes; one whose record holds only when it was made; one that holds no time at all.
        let records = [
            session("active", "running", ["project": "studio/lantern", "startedAt": TodayFixtures.ts("23:09", day: -3), "at": TodayFixtures.ts("11:28")]),
            session("quiet", "running", ["project": "studio/lantern", "startedAt": TodayFixtures.ts("10:01"), "at": TodayFixtures.ts("10:50")]),
            session("edge", "running", ["at": TodayFixtures.ts("11:00")]),
            session("made", "running", ["startedAt": TodayFixtures.ts("09:15", day: -1)]),
            session("bare", "running", [:]),
            session("asked", "waiting", ["at": TodayFixtures.ts("10:45", day: -1), "url": "https://agents.example.com/s/asked"]),
            session("ended", "finished", ["at": TodayFixtures.ts("23:06", day: -3)]),
        ]
        let day = engine { state in for record in records { state.linked.records[RecordFold.key(record.kind, record.id)] = record } }
        let page = day.notWithYou
        let lines = Dictionary(uniqueKeysWithValues: page.sessions.map { ($0.id, $0.line) })
        // Never "Running since": the record holds when the session was made, which is not when its run began.
        #expect(lines["active"] == "Running, last active today 11:28")
        // More than thirty minutes with nothing: it is quiet, since then. Thirty exactly still runs.
        #expect(lines["quiet"] == "Quiet since today 10:50" && lines["edge"] == "Running, last active today 11:00")
        #expect(lines["made"] == "Quiet since Wed 18 Nov 09:15" && lines["bare"] == "Running")
        #expect(page.sessions.allSatisfy { !$0.line.contains("Running since") })
        // A row of Next for one that asked or ended says the same moment, in the same form.
        #expect(Set(day.sessionsBack.map(\.line)) == ["Asked you something Wed 18 Nov 10:45", "Finished Mon 16 Nov 23:06"])
        // Its name is the session's own, and its place names what runs it and where once, with no folder.
        let active = try #require(page.sessions.first { $0.id == "active" })
        #expect(active.title == "Session active" && active.place == "t3 on arakasa")
        #expect(page.sessions.first { $0.id == "bare" }?.place == "t3 on arakasa" && day.sessionsBack.allSatisfy { $0.place == "t3 on arakasa" })
        let unplaced = Record(id: "nowhere", kind: TodayKinds.session, properties: ["state": "running", "project": "app"], version: 1)
        let alone = engine { $0.linked.records[RecordFold.key(unplaced.kind, unplaced.id)] = unplaced }
        #expect(alone.notWithYou.sessions.first { $0.id == "nowhere" }?.place == nil)
    }
}

@Suite("One set of names for what is done with a suggested task", .timeLimit(.minutes(10)))
struct AnswerNameTests {
    @Test func theRowsMenuItsOpenedListAndThePageSayTheSameNames() throws {
        let day = engine("08:20")
        let pane = day.pane
        // A suggested task's row of Next: its menu behind a long press, in the order drawn, and its tick's name.
        let row = try #require(pane.next.rows.first { $0.id.hasPrefix("heard:") }?.row)
        // After its first step, where it has one, which a row of Next offers first.
        let menu = row.menu.filter { $0 != row.stepEntry }
        #expect(menu.map(\.title) == ["Done", "Won't do", "Bad suggestion", "Not mine"])
        guard case let .tick(tick) = row.trailing, case let .heard(item) = row.body else { return #expect(Bool(false)) }
        #expect(tick.title == "Done" && tick.command == menu[0].command)
        // Opened, its list: the same four names. What each writes is as it was.
        #expect(item.options.rows.map(\.name) == ["Done", "Won't do", "Not mine", "Bad suggestion"])
        #expect(item.options.rows.map(\.id) == ["done", "dismiss", "notmine", "other"])
        #expect(Set(item.options.rows.map(\.name)) == Set(menu.map(\.title)))
        // The page of every open task draws the same row: the same menu, the same tick.
        guard case let .openTasks(open) = day.page(.openTasks) else { return #expect(Bool(false)) }
        let listed = try #require(open.groups.flatMap(\.rows).first { $0.suggested })
        #expect(listed.menu.map(\.title) == menu.map(\.title) && listed.tick.title == "Done")
        // The suggested tasks' page: what Moss would do, in the same words, and every row's list, which there
        // alone starts with "Keep as a task": many are answered in one go, and it says that one was right.
        let page = day.suggestedPage
        let advised = Set(page.items.compactMap(\.advised))
        #expect(advised.isSubset(of: ["Moss: keep as a task", "Moss: done", "Moss: won't do", "Moss is not sure", "With Moss"]))
        #expect(advised.contains("Moss: done") && advised.contains("Moss: won't do"))
        #expect(page.items.filter { $0.told == nil }.allSatisfy { $0.options.rows.map(\.name) == ["Keep as a task"] + item.options.rows.map(\.name) })
        // What the owner chose, said as its option names it.
        let picks: [(SuggestedAnswer, String)] = [
            (.task, "Keep as a task"), (.done, "Done"), (.dismiss, "Won't do"), (.notMine, "Not mine"), (.other, "Bad suggestion"),
        ]
        for (answer, name) in picks {
            let picked = engine("08:20") { $0.drafts.suggested = ["p-kenji": answer] }.suggestedPage
            #expect(picked.items.first { $0.id == "p-kenji" }?.chosen == "Your answer: \(name)", "\(answer)")
        }
        // The plan's and the close's list for a task that is not done say the same word.
        guard case let .plan(plan) = day.page(.plan) else { return #expect(Bool(false)) }
        #expect(plan.left.first?.options.rows.map(\.name) == ["Today", "Tomorrow, Fri 20 Nov", "Won't do"])
        #expect(engine("21:30").wrapCard.carry.first?.options.rows.map(\.name) == ["Tomorrow, Fri 20 Nov", "Next week, Mon 23 Nov", "Won't do"])
        // No screen says an old name for any of them.
        for scene in [day, engine("08:20") { $0.drafts.suggested = ["p-kenji": .dismiss, "p-tomas": .other] }, engine("21:30")] {
            let all = try everyWord(scene)
            for old in ["Make it a task", "make it a task", "Already done", "already done", "\"Dismiss\"", "Moss: dismiss", "Drop it", "\"Other\""] {
                #expect(!all.contains(old), "\(old)")
            }
        }
    }

    @Test func anAnswersLineSaysWhatItsNameDoesNotAndNeverRepeatsIt() throws {
        let day = engine("08:20")
        func lines(_ id: String) throws -> [String: String?] {
            let item = day.suggestedItem(day.day.task(id)!, own: false)
            return Dictionary(uniqueKeysWithValues: item.options.rows.map { ($0.id, $0.line) })
        }
        // "Keep as a task" says the day it is for and its flag, where it has them, and nothing where it has neither.
        let kenji = try lines("p-kenji")
        #expect(kenji["task"] == "Flagged High." && kenji["done"] == "Closed. Nothing more is asked." && kenji["dismiss"] == "Closed as not done.")
        #expect(kenji["notmine"] == "Won't do. Kept, so Moss suggests better.")
        // "Bad suggestion" has no line: the field it opens says what to write, and a line that said it too would say it twice.
        #expect(kenji["other"] == .some(nil))
        let plain = engine("08:20") { state in
            state.linked.records[RecordFold.key(TodayKinds.task, "p-kenji")]?.properties["priority"] = "none"
        }
        let unflagged = plain.suggestedItem(plain.day.task("p-kenji")!, own: false)
        #expect(unflagged.options.rows.first?.name == "Keep as a task" && unflagged.options.rows.first?.line == nil)
        let due = engine("08:20") { state in
            state.linked.records[RecordFold.key(TodayKinds.task, "p-kenji")]?.properties["dueDay"] = "2026-11-20"
        }
        #expect(due.suggestedItem(due.day.task("p-kenji")!, own: false).options.rows.first?.line == "For Fri 20 Nov, flagged High.")
        // The field of the owner's own words: its placeholder says what to write, and its note that the words are kept.
        let writing = engine("08:20") { $0.drafts.suggested = ["p-kenji": .other] }
        let other = try #require(writing.suggestedItem(writing.day.task("p-kenji")!, own: true).other)
        #expect(other.placeholder == "What is wrong, or what to do instead" && other.note == "Kept, so Moss suggests better.")
        // How a save answered them is said by the same names.
        #expect(day.savedLine([10, 1, 2, 1]) == "Ten kept as tasks, one done, two won't do and one told to Moss.")
        #expect(day.savedLine([1, 0, 0, 0]) == "One kept as a task." && day.savedLine([0, 0, 0, 0]) == "Nothing was changed.")
    }
}

@Suite("The ask is said once on an opened task", .timeLimit(.minutes(10)))
struct AskOnceTests {
    /// The day with where each thing starts, and someone waiting for each of these, as their checks would say.
    private func started(_ edit: @escaping (inout TodayApp.State) -> Void = { _ in }) -> DayEngine {
        engine { state in
            TodayFixtures.starts(&state)
            for (task, who) in [("s-pilot", "Lena Fischer"), ("s-export", "Priya Nair"), ("s-latency", "Lena Fischer")] {
                state.linked.records[RecordFold.key(TodayKinds.advice, task)]?.properties["waiting"] = .string("\(who), since Wednesday 18 November")
            }
            edit(&state)
        }
    }

    private func row(_ day: DayEngine, _ id: String) throws -> Row {
        let entry = try #require(day.nextCandidates(with: day.nextFacts).first { $0.task.id == id })
        return day.nextRow(entry).row
    }

    @Test func aDescriptionThatSaysOnlyTheQuotedAskIsNotDrawnBesideItAndOneThatSaysMoreStays() throws {
        let quote = "Which build should we give the pilot group on Monday?"
        // The quotation's own words; the sentence the task was made with around them; and that sentence quoting a part.
        #expect(DayEngine.saysOnlyTheAsk("which build should we give the pilot group on Monday", quote))
        #expect(DayEngine.saysOnlyTheAsk("Lena asked you directly on Wednesday 18 November at 18:55: \u{201C}\(quote)\u{201D}", quote))
        #expect(DayEngine.saysOnlyTheAsk("Leo asked you on Monday: \"the pilot group on Monday\".", quote))
        // The words with no more than who and when beside them, quotation marks or none.
        #expect(DayEngine.saysOnlyTheAsk("Lena, Wednesday evening: \(quote)", quote))
        // It says more than the quotation does: it stays.
        #expect(
            !DayEngine.saysOnlyTheAsk(
                "\(quote) Legal wants 4.2 for the pilot, and the nightly has not been through the soak test since the rollback last week.", quote))
        // Other words than the quotation's, in the same frame or in a sentence of its own: it stays.
        #expect(
            !DayEngine.saysOnlyTheAsk(
                "You said to Andrei on Wednesday 18 November: \"fine. Fine.\"", "[Someone in the room] Draft the rollback: write the steps."))
        #expect(!DayEngine.saysOnlyTheAsk("Lena asked which build the pilot group gets.", quote))

        let day = started()
        // The pilot task was made with the one sentence: opened, the ask is the quotation, with who said it and when
        // on its own line, and the description is not drawn a second time. Moss's question is new, and stays.
        let pilot = day.taskCard(day.day.task("s-pilot")!)
        #expect(pilot.details == nil && pilot.reply?.ask.quote == quote && pilot.reply?.ask.line == "Lena, Wed 18 Nov 18:55")
        #expect(pilot.reply?.question == "Which build goes to the pilot: 4.2, or the nightly?")
        // The latency task's description says where the numbers were last time: it is drawn, under the quoted ask.
        let latency = day.taskCard(day.day.task("s-latency")!)
        #expect(latency.details?.contains("the dashboard that held them was retired since") == true && latency.reply?.ask.quote != nil)
        #expect(latency.reply?.ask.line == "Lena, Wed 18 Nov 13:05")
    }

    @Test func withNoQuotationTheDescriptionStaysAndWhoAndWhenAreNotSaidUnderIt() throws {
        // A check that quoted nothing. The task's description is the sentence it was made with, which names who asked
        // and when: it stays, and no line under it says who and when again.
        let described = started { state in
            state.linked.records[RecordFold.key(TodayKinds.task, "s-checklist")]?.properties["description"] =
                "Ines asked you in #launch on Wednesday 18 November at 16:40: \u{201C}Who owns the launch checklist now?\u{201D}"
        }
        let card = described.taskCard(described.day.task("s-checklist")!)
        #expect(card.reply?.ask.quote == nil && card.reply?.ask.line == nil && card.details?.hasPrefix("Ines asked you in #launch") == true)
        #expect(card.reply?.ask.links.map(\.title) == ["Slack", "Record"])
        // With no description, or one that does not say who asked, the line is the one thing that says who and when.
        let bare = started()
        #expect(bare.taskCard(bare.day.task("s-checklist")!).reply?.ask.line == "Ines, Wed 18 Nov 16:40")
        let silent = started { state in
            state.linked.records[RecordFold.key(TodayKinds.task, "s-checklist")]?.properties["description"] = "The checklist has no owner since the reorg."
        }
        let quiet = silent.taskCard(silent.day.task("s-checklist")!)
        #expect(quiet.reply?.ask.line == "Ines, Wed 18 Nov 16:40" && quiet.details == "The checklist has no owner since the reorg.")
    }

    @Test func anOpenedRowsHeadDoesNotRepeatTheReasonItsCardSays() throws {
        let day = started()
        // Who asked and when stand over the quoted ask in the card: opened, the head does not say them too.
        let pilot = try row(day, "s-pilot")
        guard case let .task(card) = pilot.body else { return #expect(Bool(false)) }
        #expect(pilot.line == "Lena asked Wed 18 Nov 18:55" && pilot.lineInCard && card.reply?.ask.line == "Lena, Wed 18 Nov 18:55")
        // The brief drawn in full says who asked and when.
        let export = try row(day, "s-export")
        guard case let .task(briefed) = export.body else { return #expect(Bool(false)) }
        #expect(export.line == "Priya asked Wed 18 Nov 15:20" && export.lineInCard && briefed.brief?.first == true)
        #expect(briefed.brief?.brief.contains("Priya asked Wed 18 Nov 15:20, in Linear:") == true)
        // A reason the card does not say stays on the opened head: when it is due, that it was put off.
        let due = engine { $0.linked.records[RecordFold.key(TodayKinds.task, "t-lin")]?.properties["dueDay"] = "2026-11-19" }
        let lin = try row(due, "t-lin")
        #expect(lin.line == "Due today" && !lin.lineInCard)
        // With no quotation in its card, who asked is said by the head alone.
        let unquoted = started { state in
            state.linked.records[RecordFold.key(TodayKinds.advice, "s-pilot")]?.properties["quote"] = nil
        }
        let plain = try row(unquoted, "s-pilot")
        guard case let .task(open) = plain.body else { return #expect(Bool(false)) }
        #expect(plain.line == "Lena asked Wed 18 Nov 18:55" && !plain.lineInCard && open.reply?.ask.line == nil)
    }

    @Test func anOpenedSuggestedTaskSaysWhoWaitsOnce() throws {
        // Wei tagged the owner this morning: the row of Next says he waits. Opened, the line over his quoted words
        // names him and when, so the head, a line of who waits and his chip do not say it three more times.
        let day = engine("08:20") { TodayFixtures.starts(&$0) }
        let wei = try row(day, "t-wei")
        guard case let .heard(item) = wei.body else { return #expect(Bool(false)) }
        #expect(wei.line == "Wei is waiting since Thu 19 Nov" && wei.lineInCard)
        #expect(item.reply?.ask.line == "Wei, today 05:09" && item.reply?.ask.quote != nil && item.waiting == nil)
        #expect(!item.chips.people.contains { $0.label == "for Wei" })
        // Where nothing is quoted, the card's own line says who waits, once, and the head does not.
        let unquoted = engine("08:20") { state in
            TodayFixtures.starts(&state)
            state.linked.records[RecordFold.key(TodayKinds.advice, "t-wei")]?.properties["quote"] = nil
        }
        let plain = try row(unquoted, "t-wei")
        guard case let .heard(bare) = plain.body else { return #expect(Bool(false)) }
        #expect(plain.lineInCard && bare.waiting == "Wei is waiting since Thu 19 Nov" && bare.reply?.ask.quote == nil)
        #expect(!bare.chips.people.contains { $0.label == "for Wei" })
    }

    @Test func mossFoundLeavesOutAPassageTheThreadAlreadyShows() throws {
        let scene = try #require(TodayFixtures.replyStates.first { $0.name == "reply-writing" })
        // What the check found for the pilot question is a passage from another channel: it is drawn.
        let found = engine(edit: scene.edit)
        let fact = "4.2 passed the soak test on Tuesday. The nightly has not been through it."
        #expect(found.reply(found.day.task("s-pilot")!)?.facts.map(\.quote) == [fact])
        // Said in the thread itself since the ask, it is under "Since then" and not said again as something found.
        let repeated = engine { state in
            scene.edit(&state)
            state.starts.replies["s-pilot"]?.shown.append(
                ThreadMessage(ts: TodayFixtures.slackTS("10:15"), at: TodayFixtures.at("10:15"), name: "Dana Whitfield", text: "FYI: \(fact)"))
        }
        let card = try #require(repeated.reply(repeated.day.task("s-pilot")!))
        #expect(card.facts.isEmpty && card.since?.lines.last?.text == "FYI: \(fact)" && card.question != nil)
    }
}

@Suite("A link is named for where it goes", .timeLimit(.minutes(10)))
struct LinkNameTests {
    @Test func everyLinkToASourceIsNamedForItAndOpenIsTheFirstStepsWordAlone() throws {
        // The day with a reply written, the updates read and unread, a meeting's dossier, a sent reply and the close.
        let writing = try #require(TodayFixtures.replyStates.first { $0.name == "reply-writing" })
        for day in [engine(edit: writing.edit), engine("12:00") { TodayFixtures.starts(&$0) }, engine("08:20"), engine("21:30") { TodayFixtures.starts(&$0) }] {
            let all = try everyWord(day)
            // No link out is titled "Open": a `SourceLink` (an id, a label, a title and an address) says where it goes.
            #expect(all.firstMatch(of: /"id":"[^"]*","label":"[^"]*","title":"Open","url"/) == nil)
            #expect(all.firstMatch(of: /"id":"[^"]*","label":"[^"]*","title":"(Slack|Record)","url"/) != nil)
            #expect(!all.contains("Check the thread"))
        }
        let day = engine(edit: writing.edit)
        let pilot = try #require(day.reply(day.day.task("s-pilot")!))
        // The ask, and a passage Moss found under a line that already says its place in words.
        #expect(pilot.ask.links.map(\.title) == ["Slack", "Record"])
        #expect(pilot.facts.first?.source == "Slack, #launch" && pilot.facts.first?.links.map(\.title) == ["Slack", "Record"])
        // An update: the line says "Slack, …" and its button says Slack too.
        let links = engine("11:30").updatesPage.rows.flatMap(\.items).flatMap(\.links)
        #expect(!links.isEmpty && links.allSatisfy { $0.title != "Open" })
        #expect(Set(links.map(\.title)).isSubset(of: ["Slack", "Gmail", "Linear", "GitHub", "Google Calendar", "Google Docs", "Record"]))
        // A reply that went: the way to the message is named for its place, on its task and in the close.
        let later = engine("12:00") { TodayFixtures.starts(&$0) }
        let sent = try #require(later.reply(later.day.task("s-thanks")!))
        #expect(sent.sentLink?.title == "Slack" && later.sentToday?.lines.first?.link?.title == "Slack")
        // A reply that may have gone: the button that reads the thread again says so, and the one that opens it opens.
        let doubt = try #require(TodayFixtures.reply("reply-doubt")?.doubt)
        #expect(doubt.check?.title == "Look again" && doubt.open?.title == "Open the thread")
        // "Open" is a row's first step, and a session's.
        let steps = Set(engine { TodayFixtures.starts(&$0) }.pane.next.rows.compactMap { $0.step?.kind == .open ? $0.step?.title : nil })
        #expect(steps == ["Open"])
        let session = try #require(engine { TodayFixtures.starts(&$0) }.sessionsBack.first)
        #expect(session.open?.title == "Open the session" && session.step?.title == "Open")
    }
}

@Suite("A step and its task are one thing in Next", .timeLimit(.minutes(10)))
struct StepAndTaskTests {
    private func step(_ id: String, name: String, of parent: String, list: String? = nil, _ extra: [String: JSONValue] = [:]) -> Record {
        task(id, name: name, list: list, extra.merging(["parent": .string("\(TodayKinds.task)/\(parent)")]) { _, new in new })
    }

    @Test func whereBothHaveAReasonThereIsOneRowTheTasksWithTheStrongerReason() throws {
        // The task is here for having been put off three times; its step is due today, which is the stronger reason.
        let day = engine(
            edit: only([
                task("above", name: "Triage the findings", list: "security", ["deferrals": 3]),
                step("below", name: "Review PR 1", of: "above", list: "security", ["dueDay": "2026-11-19"]),
                task("planned", name: "Something put off", ["deferrals": 2]),
            ]))
        // Before the two are made one, each has its reason.
        let candidates = day.nextCandidates(with: day.nextFacts)
        #expect(Set(candidates.map { "\($0.task.id) \($0.rule)" }) == ["above putOff", "below due", "planned putOff"])
        // One row, the task's: the step is not a second one.
        #expect(day.nextEntries.map(\.task.id) == ["above", "planned"])
        let entry = try #require(day.nextEntries.first)
        // It says the step's reason of the step, by its name, and stands where that reason puts it: above what is only put off.
        #expect(entry.rule == .due && entry.reason == "Review PR 1 is due today")
        let row = day.nextRow(entry)
        #expect(row.rule == .due && row.id == "task:above" && row.row.title == "Triage the findings" && row.row.line == "Review PR 1 is due today")
        // The row is the task's in every other way: its project alone on the project's line, its own tick.
        #expect(row.row.project?.name == "Security hardening" && row.row.context == nil)
        guard case let .tick(tick) = row.row.trailing else { return #expect(Bool(false)) }
        #expect(tick.command == .done("above"))
        // The pane draws that one row.
        #expect(day.pane.next.rows.map(\.id) == ["task:above", "task:planned"])
    }

    @Test func theTasksOwnReasonStandsWhereItIsAsStrongAndTheStepIsNotNamed() throws {
        // Both are due: the task says its own day. A step that is only on the plan under a task that is due: the same.
        let both = engine(
            edit: only([
                task("above", name: "Triage the findings", ["dueDay": "2026-11-18"]),
                step("below", name: "Review PR 1", of: "above", ["dueDay": "2026-11-19"]),
            ]))
        #expect(both.nextEntries.map(\.task.id) == ["above"] && both.nextEntries.first?.reason == "Was due Wed 18 Nov")
        // A task here for the owner's High flag alone says no reason (W5): with a step that is due it says the step's.
        let flagged = engine(
            edit: only([
                task("above", name: "Triage the findings", flag: "high"), step("below", name: "Review PR 1", of: "above", ["dueAt": "2026-11-19T12:00:00Z"]),
            ]))
        #expect(flagged.nextEntries.map(\.task.id) == ["above"])
        #expect(flagged.nextEntries.first?.rule == .due && flagged.nextEntries.first?.reason == "Review PR 1 is due today at 12:00")
        // Of several steps of one task the strongest reason is the one said, and a step of a step goes with its task.
        let several = engine(
            edit: only([
                task("above", name: "Triage the findings", ["deferrals": 2]),
                step("first", name: "Sort the findings", of: "above", ["dueDay": "2026-11-19"]),
                step("second", name: "Review PR 4", of: "above", ["dueDay": "2026-11-17"]),
                step("under", name: "Check the egress rule", of: "second", ["dueDay": "2026-11-19"]),
            ]))
        #expect(several.nextEntries.map(\.task.id) == ["above"] && several.nextEntries.first?.rule == .due)
        #expect(
            ["Sort the findings is due today", "Review PR 4 was due Tue 17 Nov", "Check the egress rule is due today"].contains(
                several.nextEntries.first?.reason))
    }

    @Test func everyFormOfAStepsReasonNamesTheStep() {
        func said(_ reason: String) -> String { DayEngine.stepReason(reason, of: "Review PR 1") }
        #expect(said("Due today") == "Review PR 1 is due today" && said("Due today at 12:00") == "Review PR 1 is due today at 12:00")
        #expect(said("Was due today at 09:00") == "Review PR 1 was due today at 09:00" && said("Was due Wed 18 Nov") == "Review PR 1 was due Wed 18 Nov")
        #expect(said("On today's plan") == "Review PR 1 is on today's plan" && said("Moved to today") == "Review PR 1 was moved to today")
        #expect(said("You added it at 09:12") == "You added Review PR 1 at 09:12" && said("You added it today") == "You added Review PR 1 today")
        // Words that begin with a name keep it as it is written.
        #expect(said("Dana wrote Thu 3 Dec") == "Review PR 1: Dana wrote Thu 3 Dec")
    }

    @Test func whereOnlyTheStepHasAReasonItsRowSaysItsTaskAfterItsProject() throws {
        let day = engine(
            edit: only([
                // Nothing says why the task would be in Next: its step that is due today stands there as itself.
                task("above", name: "Triage the findings and review the four lockdown PRs", list: "security"),
                step("below", name: "Review PR 1", of: "above", list: "security", ["dueDay": "2026-11-19"]),
                // A step of a task on no project.
                task("loose", name: "Renew the passport"), step("photo", name: "Book the photo", of: "loose", ["dueDay": "2026-11-19"]),
            ]))
        #expect(Set(day.nextEntries.map(\.task.id)) == ["below", "photo"])
        let row = try #require(day.pane.next.rows.first { $0.id == "task:below" }).row
        #expect(row.title == "Review PR 1" && row.line == "Due today")
        // Its task is said after its project, on the project's line, whole: "Security hardening, in Triage the…".
        #expect(row.project?.name == "Security hardening, in Triage the findings and review the four lockdown PRs")
        #expect(row.project?.id == "security" && row.project?.route == .project("security"))
        // The opened row's head says it as it did, and its card's chip is the project alone.
        #expect(row.context == "In Triage the findings and review the four lockdown PRs")
        guard case let .task(card) = row.body else { return #expect(Bool(false)) }
        #expect(card.chips.project?.name == "Security hardening")
        // On no project there is no project line: what it is a step of is its `context`.
        let photo = try #require(day.pane.next.rows.first { $0.id == "task:photo" }).row
        #expect(photo.project == nil && photo.context == "In Renew the passport" && photo.line == "Due today")
    }

    @Test func nextStillHoldsSevenAtMostEachThingOnceAndAllOpenTasksListsBoth() throws {
        // The invented day: the Vigil triage is on today's plan and its step "Review lockdown PR 1" is due today.
        for clock in ["08:20", "11:30", "14:15", "16:45"] {
            let day = engine(clock)
            let ids = day.pane.next.rows.map(\.id)
            #expect(ids.count <= DayEngine.nextLimit && Set(ids).count == ids.count, "\(clock)")
            #expect(ids.contains("task:t-vigil") && !ids.contains("task:s-pr1"), "\(clock): one row, the task's")
            #expect(day.pane.next.rows.first { $0.id == "task:t-vigil" }?.row.line == "Review lockdown PR 1 is due today", "\(clock)")
        }
        // The page of every open task lists what it did: the task, whose step stands under it on its own page, and
        // a step by itself only where its task is closed. The task's line there is what its row of Next says.
        guard case let .openTasks(open) = engine("11:30").page(.openTasks) else { return #expect(Bool(false)) }
        let listed = open.groups.flatMap(\.rows)
        #expect(listed.first { $0.id == "t-vigil" }?.line == "Review lockdown PR 1 is due today" && !listed.contains { $0.id == "s-pr1" })
        let closed = engine("11:30") { state in
            let key = RecordFold.key(TodayKinds.task, "t-vigil")
            state.linked.records[key]?.properties["status"] = "done"
        }
        guard case let .openTasks(after) = closed.page(.openTasks) else { return #expect(Bool(false)) }
        let step = try #require(after.groups.flatMap(\.rows).first { $0.id == "s-pr1" })
        #expect(step.line == "Due today" && step.context == "In Triage the Vigil findings and review the four lockdown PRs")
        // In Next that step is a row of its own then, and says its task after its project.
        let alone = try #require(closed.pane.next.rows.first { $0.id == "task:s-pr1" })
        #expect(alone.row.project?.name == "Security hardening, in Triage the Vigil findings and review the four lockdown PRs")
    }
}

@Suite("Who has waited longest", .timeLimit(.minutes(10)))
struct WaitingOrderTests {
    /// The check of a task: someone is waiting, and when they asked where `asked` says so.
    private func waiting(_ task: String, _ words: String, asked: Date? = nil, by asker: String? = nil, open: Bool = true) -> Record {
        var check: [String: JSONValue] = ["verdict": "show", "waiting": .string(words)]
        if let asked { check["askedAt"] = .string(TodayFixtures.stamp(asked)) }
        if let asker { check["asker"] = .string(asker) }
        return TodayFixtures.advice(task, "task", "It was asked for.", check: check, open: open)
    }

    @Test func openTasksStandBeforeSuggestedOnesAndOfEachTheOldestAskFirst() {
        let day = engine(
            edit: only([
                // Three open tasks someone waits on: asked Tuesday at 19:01, asked Tuesday at 18:55, and one whose
                // check names only a day, which was heard on Monday.
                task("second", flag: "medium"), waiting("second", "Marcus Bell, since Tuesday 17 November", asked: TodayFixtures.at("19:01", day: -2)),
                task("first"), waiting("first", "Marcus Bell, since Tuesday 17 November", asked: TodayFixtures.at("18:55", day: -2)),
                task("monday", day: -3), waiting("monday", "Tomas Varga, since Monday 16 November"),
                // Two suggested ones: the assistant flags the newer one High, and the older one was asked on Sunday.
                task("new", flag: "high", status: "proposed", day: 0), waiting("new", "Wei Zhao, since Thursday 19 November", open: false),
                task("old", status: "proposed", day: -1),
                waiting("old", "Ana Lima, since Sunday 15 November", asked: TodayFixtures.at("10:00", day: -4), open: false),
            ]))
        // Open before suggested, then whoever has waited longest first: no flag reorders them.
        #expect(day.nextEntries.map(\.task.id) == ["monday", "first", "second", "old", "new"])
        #expect(day.nextEntries.allSatisfy { $0.rule == .waiting })
        // The owner's own High flag still stands above every rule, and the other rules stand where they did.
        let mixed = engine(
            edit: only([
                task("waited"), waiting("waited", "Marcus Bell, since Tuesday 17 November", asked: TodayFixtures.at("18:55", day: -2)),
                task("mine", flag: "high"), waiting("mine", "Tomas Varga, since Wednesday 18 November", asked: TodayFixtures.at("09:00", day: -1)),
                task("due", ["dueDay": "2026-11-19"]), task("put-off", ["deferrals": 2]),
                task("heard", status: "proposed"),
                waiting("heard", "Ana Lima, since Sunday 15 November", asked: TodayFixtures.at("10:00", day: -4), open: false),
            ]))
        #expect(mixed.nextEntries.map { "\($0.task.id) \($0.rule)" } == ["mine waiting", "due due", "waited waiting", "heard waiting", "put-off putOff"])
    }

    @Test func theThreeSuggestionsThatStandAreTheOnesThatHaveWaitedLongest() {
        var records: [Record] = []
        for index in 1 ... 5 {
            records += [task("s\(index)", status: "proposed", day: -index), waiting("s\(index)", "Ana Lima, since Monday 16 November", open: false)]
        }
        let day = engine(edit: only(records))
        #expect(day.nextEntries.map(\.task.id) == ["s5", "s4", "s3"])
    }

    @Test func aTaskDueWithinADaySaysItsDayAndWhoWaits() {
        let day = engine(
            edit: only([
                // Due tomorrow by its day, and by its time; due the day after; due today.
                task("soon", ["dueDay": "2026-11-20"]), waiting("soon", "Tomas Varga, since Tuesday 17 November"),
                task("timed", ["dueAt": "2026-11-20T15:00:00Z"]), waiting("timed", "Ana Lima and Ben Ortiz, since Tuesday 17 November"),
                task("later", ["dueDay": "2026-11-21"]), waiting("later", "Tomas Varga, since Tuesday 17 November"),
                task("today", ["dueDay": "2026-11-19"]), waiting("today", "Tomas Varga, since Tuesday 17 November"),
                // Who asked and when, where a record says both: due tomorrow, the row says the day and who waits.
                task("asked", ["dueDay": "2026-11-20"]),
                waiting("asked", "Lena Fischer, since Wednesday 18 November", asked: TodayFixtures.at("18:55", day: -1), by: "Lena Fischer"),
                task("plain"), waiting("plain", "Lena Fischer, since Wednesday 18 November", asked: TodayFixtures.at("18:55", day: -1), by: "Lena Fischer"),
            ]))
        func reason(_ id: String) -> String? { day.nextEntries.first { $0.task.id == id }?.reason }
        func rule(_ id: String) -> NextRule? { day.nextEntries.first { $0.task.id == id }?.rule }
        #expect(reason("soon") == "Due Fri 20 Nov, Tomas is waiting" && rule("soon") == .waiting)
        #expect(reason("timed") == "Due Fri 20 Nov, Ana and Ben are waiting")
        #expect(reason("asked") == "Due Fri 20 Nov, Lena is waiting")
        // Due later than that, the row says who waits, as it did.
        #expect(reason("later") == "Tomas is waiting since Tue 17 Nov" && reason("plain") == "Lena asked Wed 18 Nov 18:55")
        // Due today it stands under rule 1 and says that, as it did.
        #expect(reason("today") == "Due today" && rule("today") == .due)
        // A suggested task that is due tomorrow says both too.
        let heard = engine(
            edit: only([
                task("heard", status: "proposed", ["dueDay": "2026-11-20"]), waiting("heard", "Tomas Varga, since Tuesday 17 November", open: false),
            ]))
        #expect(heard.nextEntries.first?.reason == "Due Fri 20 Nov, Tomas is waiting")
    }
}

@Suite("No words of the build on a screen", .timeLimit(.minutes(10)))
struct BuildWordsTests {
    private func receipt(_ id: String, _ properties: [String: JSONValue]) -> Receipt? {
        Receipt(Record(id: id, kind: TodayKinds.receipt, properties: properties, version: 1))
    }

    @Test func aSendThatWasRefusedNamesWhoRefusedItAndNeverTheProvider() throws {
        // A provider by its own name, from its package.
        #expect(SourcePages.place(ofProvider: "providers.substrate.reamde.dev/slack") == "Slack")
        #expect(SourcePages.place(ofProvider: "providers.example.org/teams") == "Teams" && SourcePages.place(ofProvider: nil) == nil)
        let target: JSONValue = ["provider": "providers.substrate.reamde.dev/slack", "channel": "D0LENA"]
        // With no words of its own the receipt says who refused it; with them, those; with neither, that it did not go.
        let bare = try #require(receipt("r1", ["state": "refused", "target": target, "at": TodayFixtures.ts("11:30")]))
        #expect(DayEngine.notSent(bare) == "Not sent. Slack refused it.")
        let said = try #require(
            receipt("r2", ["state": "refused", "target": target, "error": "Slack cannot find this conversation", "at": TodayFixtures.ts("11:30")]))
        #expect(DayEngine.notSent(said) == "Not sent. Slack cannot find this conversation.")
        let nowhere = try #require(receipt("r3", ["state": "refused", "at": TodayFixtures.ts("11:30")]))
        #expect(DayEngine.notSent(nowhere) == "Not sent.")
        // On the reply's card, whose field has its words back, and in the close.
        let scene = try #require(TodayFixtures.replyStates.first { $0.name == "reply-refused" })
        let day = engine { state in
            scene.edit(&state)
            for (key, record) in state.linked.records where record.kind == TodayKinds.receipt && record["state"]?.text == "refused" {
                state.linked.records[key]?.properties["error"] = nil
            }
            // After a relaunch: the receipt alone says what happened, with no notice of this run beside it.
            state.starts.replies[scene.task]?.notice = nil
        }
        let pilot = try #require(day.day.task(scene.task))
        #expect(day.reply(pilot)?.notice == "Not sent. Slack refused it.")
        let line = try #require(day.sentToday?.lines.first { $0.state == .notSent })
        #expect(line.status == "Not sent. Slack refused it.")
        // How it was approved is said as what the owner did.
        #expect(line.approved == "You pressed Send at 11:30")
    }

    @Test func noLineSaysAWordOfTheBuildAndTheTwoPagesHaveNoHeadParagraph() throws {
        var all = try everyWord(engine { TodayFixtures.starts(&$0) }) + everyWord(engine("08:20")) + everyWord(engine("22:15"))
        for scene in TodayFixtures.replyStates { all += try everyWord(engine(edit: scene.edit)) }
        for word in [
            "The provider", "the provider", "Your Send", "whoever suggests", "What was said stays in memory", "Each comes back by itself",
            "Not answered, a suggestion is gone",
        ] { #expect(!all.contains(word), "\(word)") }
        // The suggested tasks' page is its title, its filter and its rows; a suggestion still says when it goes, on its own row.
        guard case let .suggested(page) = engine("08:30").page(.suggested) else { return #expect(Bool(false)) }
        #expect(page.title == "Suggested tasks" && page.filter?.id == "project" && !page.groups.isEmpty)
        // "Not with you now" is its title and its two groups.
        guard case let .notWithYou(away) = engine { TodayFixtures.starts(&$0) }.page(.notWithYou) else { return #expect(Bool(false)) }
        #expect(away.title == "Not with you now" && away.count > 0)
        // A session names its tool and its host once, and no folder.
        let places = away.sessions.compactMap(\.place)
        #expect(!places.isEmpty && places.allSatisfy { !$0.contains(", in ") && !$0.contains("/") }, "\(places)")
    }
}

@Suite("A row's second line is a fragment", .timeLimit(.minutes(10)))
struct FragmentTests {
    @Test func oneSentenceLosesItsStopAndSeveralStayAsTheyWereWritten() {
        #expect(Words.fragment("5 items.") == "5 items" && Words.fragment("Done at 09:20") == "Done at 09:20")
        #expect(Words.fragment("A day late, and the vendors saw last night's errors.") == "A day late, and the vendors saw last night's errors")
        // Several sentences are prose.
        #expect(Words.fragment("It is overdue. Nothing else waits on it today.") == "It is overdue. Nothing else waits on it today.")
        #expect(Words.fragment("Is it done? Wei asked twice.") == "Is it done? Wei asked twice.")
        // Words that were cut say so, and a question stays one.
        #expect(Words.fragment("Reading\u{2026}") == "Reading\u{2026}" && Words.fragment("Which build?") == "Which build?")
        #expect(Words.fragment("Version 4.2.") == "Version 4.2" && Words.fragment("  At 07:45. ") == "At 07:45")
    }

    /// Every line under a title, wherever a presentation holds one, as "title: line".
    private func secondLines(_ value: Any, into out: inout [String]) {
        if let object = value as? [String: Any] {
            if let title = object["title"] as? String ?? object["name"] as? String {
                // A row's line and a routine's item's. An option of a list says what choosing it does, in a sentence: it
                // is no row.
                for key in ["line", "logged", "detail"] {
                    if let line = object[key] as? String, object["command"] == nil { out.append("\(title): \(line)") }
                }
                // What a task of the plan, and one carried over, says under its name. A dossier's link says why it
                // matters in a sentence of its card, and is not one of them.
                if let why = object["why"] as? String, object["ticked"] != nil || object["options"] != nil { out.append("\(title): \(why)") }
            }
            for inner in object.values { secondLines(inner, into: &out) }
        } else if let list = value as? [Any] {
            for inner in list { secondLines(inner, into: &out) }
        }
    }

    private func everySecondLine(_ engine: DayEngine) throws -> [String] {
        var out: [String] = []
        let encoder = JSONEncoder()
        var routes: [TodayRoute] = [.priorities, .projects, .plan, .suggested, .openTasks, .notWithYou, .updates]
        routes += engine.day.lists.map { .project($0.id) } + engine.day.tasks.map { .task($0.id) } + engine.todaysMeetings.map { .meeting($0.id) }
        secondLines(try JSONSerialization.jsonObject(with: encoder.encode(engine.pane)), into: &out)
        for route in routes { secondLines(try JSONSerialization.jsonObject(with: encoder.encode(engine.page(route))), into: &out) }
        secondLines(try JSONSerialization.jsonObject(with: encoder.encode(GlancePresenter.day(engine))), into: &out)
        return out
    }

    @Test func noLineUnderATitleEndsWithAFullStopOnTheDayOnAPageOrInAWidget() throws {
        var lines: Set<String> = []
        for clock in ["07:05", "08:20", "11:30", "14:15", "19:45", "22:15"] {
            lines.formUnion(try everySecondLine(engine(clock)))
            lines.formUnion(try everySecondLine(engine(clock) { TodayFixtures.starts(&$0) }))
        }
        lines.formUnion(try everySecondLine(engine("11:30", edit: TodayFixtures.heavy)))
        #expect(lines.count > 100)
        for line in lines.sorted() {
            let said = String(line.split(separator: ": ", maxSplits: 1, omittingEmptySubsequences: false).last ?? "")
            #expect(Words.fragment(said) == said, "\(line)")
        }
        // The forms the day says most.
        let said = Set(lines.map { String($0.split(separator: ": ", maxSplits: 1, omittingEmptySubsequences: false).last ?? "") })
        for form in ["5 items", "At 07:45", "Done at 09:20", "Taken at 07:33", "Due today at 12:00", "On today's plan", "19:30 to 20:00"] {
            #expect(said.contains(form), "\(form)")
        }
    }

    @Test func aRoutinesRowItsItemsAndItsFinishedRowAreFragmentsAndItsCardKeepsItsSentence() throws {
        // A group of several says how many it holds. One thing alone has nothing to say under its name: when it
        // is due is the row's time, and where no time is drawn before the name it says when there.
        let morning = engine("07:05")
        let group = try #require(morning.todaysRoutines.first { $0.occurrences.count > 1 })
        #expect(morning.row(group, state: .next).line == "\(group.occurrences.count) items")
        let alone = try #require(
            morning.todaysRoutines.first { $0.occurrences.count == 1 && morning.day.series[$0.occurrences[0].series].flatMap(morning.detail) == nil })
        let single = morning.row(alone, state: .next)
        #expect(single.line == nil && single.lineWithTime == "At \(morning.clock(alone.slot))")
        #expect(Words.fragment(single.lineWithTime ?? "") == single.lineWithTime)
        // Finished, its row of what is done is a fragment, and the sentence in its opened card keeps its stop.
        let done = engine("11:30")
        let finished = try #require(done.todaysRoutines.first { done.doneAt($0) != nil })
        let at = try #require(done.doneAt(finished))
        let earlier = done.doneRow(finished, at: at)
        #expect(earlier.line == "Taken at \(done.clock(at))" || earlier.line == "Done at \(done.clock(at))")
        guard case let .routine(card) = earlier.body else { return #expect(Bool(false)) }
        #expect(card.said == (earlier.line ?? "") + ".")
        #expect(card.items.compactMap(\.logged).allSatisfy { !$0.hasSuffix(".") })
        // A finished task: "Done at 09:20" on its row, "Done at 09:20." in its card.
        let task = try #require(done.day.tasks.first { $0.status == .done && $0.completedAt.map(done.isToday) == true })
        let stamp = try #require(task.completedAt)
        #expect(done.doneRow(task, at: stamp).line == "Done at \(done.clock(stamp))" && done.taskCard(task).said == "Done at \(done.clock(stamp)).")
        // A reply that went: "Sent at 11:43." and "Read at 11:29." are sentences in an opened card.
        let started = engine("12:00") { TodayFixtures.starts(&$0) }
        let thanks = try #require(started.day.task("s-thanks"))
        #expect(started.taskCard(thanks).reply?.sent == "Sent at 11:43.")
        #expect(TodayFixtures.reply("reply-writing")?.since?.note == "Read at 11:29.")
    }

    @Test func thePlansRowAndTheClosesRowAreFragmentsJoinedByCommas() throws {
        let before = engine("08:40")
        #expect(before.planRow(state: .next)?.line == "What is for today and how much each matters, three overlaps to choose, one left from yesterday")
        // Saved, the plan is no row: the door on Today's head is one word, and its page says the rest in sentences.
        let saved = engine("11:30")
        #expect(saved.planRow(state: .next) == nil && saved.planDoor?.title == "Plan" && saved.planPage.saved == "Plan saved at 08:44, thirteen tasks.")
        #expect(engine("11:30").wrapRow(state: .next)?.line == "What got done, what carries over, and what is first tomorrow")
        #expect(engine("22:15").wrapRow(state: .next, closing: true)?.line == "Five things carry over")
        // What yesterday left, on the plan's page: its day alone is a fragment, and its day with a reason is two sentences.
        let left = engine("08:40").day.tasks.first { $0.id == "p-vendor" }
        let vendor = try #require(left)
        #expect(engine("08:40").leftWords(of: vendor) == "Was due Wed 18 Nov. A day late, and the vendors saw last night's errors.")
    }
}

@Suite("Said once on a task's page", .timeLimit(.minutes(10)))
struct TaskPageOnceTests {
    private func page(_ engine: DayEngine, _ id: String) throws -> TaskPage {
        guard case let .task(page) = engine.page(.task(id)) else { throw CancellationError() }
        return page
    }

    @Test func aLateTasksPillGoesWhereTheLineOverItSaysItsDay() throws {
        let day = engine(
            edit: only([
                task("late", ["dueDay": "2026-11-18"]),
                task("why", ["dueDay": "2026-11-18", "priorityReason": "The vendors saw last night's errors."]),
            ]))
        // The line under the title says when it was due, so no pill says it a second time.
        let late = try page(day, "late")
        #expect(late.line == "Was due Wed 18 Nov" && late.card.chips.pills.isEmpty)
        // Where the line says why the task matters, the pill is what says it is late: with its real day, in the
        // words every line says it in, never a day named from today.
        let why = try page(day, "why")
        #expect(why.line == "The vendors saw last night's errors" && why.card.chips.pills == [Pill(.caution, "Was due Wed 18 Nov")])
        // In Next the row's reason is drawn over its card: there the day is the reason, and the pill goes on both.
        for id in ["late", "why"] {
            let entry = try #require(day.nextEntries.first { $0.task.id == id })
            let row = day.nextRow(entry).row
            guard case let .task(card) = row.body else { return #expect(Bool(false)) }
            #expect(row.line == "Was due Wed 18 Nov" && card.chips.pills.isEmpty, "\(id)")
        }
        // No pill of the day, on any page of the invented day, names a day from today.
        let all = try everyWord(engine("11:30")) + everyWord(engine("08:20"))
        #expect(!all.contains("Due yesterday") && !all.contains("\"word\":\"Due "))
    }

    @Test func aSentReplysPageSaysWhenOnceAndItsTitleEndsWithTheFilledTickThatOpensItAgain() throws {
        let later = engine("12:00") { TodayFixtures.starts(&$0) }
        let sent = try page(later, "s-thanks")
        // "Sent at 11:43." stands in its reply: "Done at 11:43" over the title would say the same moment again.
        #expect(sent.eyebrow == nil && sent.card.reply?.sent == "Sent at 11:43." && sent.card.said == nil)
        // The title's mark is the filled tick, which opens the task again; the glyph that leads it stays a task's.
        #expect(sent.glyph == .task)
        #expect(sent.tick == ButtonPresentation("Open again", glyph: .done, iconOnly: true, role: .primary, command: .reopen("s-thanks")))
        // Finished at another time than its reply went, both are said: they are two moments.
        let other = engine("16:00") { state in
            TodayFixtures.starts(&state)
            state.linked.records[RecordFold.key(TodayKinds.task, "s-thanks")]?.properties["completedAt"] = .string(
                TodayFixtures.stamp(TodayFixtures.at("15:00")))
        }
        let both = try page(other, "s-thanks")
        #expect(both.eyebrow == "Done at 15:00" && both.card.reply?.sent == "Sent at 11:43.")
        // A task finished with no reply from here says when over its title, and ends with the same tick.
        let done = engine("11:30")
        let finished = try #require(done.day.tasks.first { $0.status == .done && $0.completedAt.map(done.isToday) == true })
        let plain = try page(done, finished.id)
        #expect(plain.eyebrow == done.finishedWords(finished) && plain.tick?.command == .reopen(finished.id) && plain.tick?.role == .primary)
        #expect(plain.glyph == .task)
        // An open task's title ends with its empty tick, which finishes it: its card holds no Done of its own.
        let open = try page(done, "p-vendor")
        #expect(open.tick == ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .secondary, command: .done("p-vendor")))
        #expect(open.eyebrow == nil)
    }
}

@Suite("Small things in the lists", .timeLimit(.minutes(10)))
struct ListOrderTests {
    @Test func theLinesThatStandForMoreAreInOneOrderAndNoneStandsInToday() {
        // Under Next's rows, what looks done; at the head of the page of every open task, what is not with the
        // owner and then the suggested tasks.
        let (day, page) = (["looksdone"], ["notwithyou", "suggested"])
        var seen: Set<String> = []
        var scenes = (TodayFixtures.all + TodayFixtures.next).map { ($0.app.pane, $0.app.page(.openTasks)) }
        // A morning with what looks done, a session that runs and suggestions that wait.
        let morning = TodayFixtures.present(
            TodayFixtures.state(at: "08:20") { state in
                TodayFixtures.heavy(&state)
                TodayFixtures.starts(&state)
            }, at: "08:20")
        scenes.append((morning.pane, morning.page(.openTasks)))
        for (pane, open) in scenes {
            let ids = pane.next.lines.map(\.id)
            #expect(ids == day.filter(ids.contains), "\(ids)")
            // No such line stands anywhere else in the day: not above Next, and not in Today, which ends the day.
            #expect(!(pane.above + pane.today.items).contains { if case .line = $0 { true } else { false } })
            #expect(timeline(pane).isEmpty || pane.items.last == timeline(pane).last)
            seen.formUnion(ids)
            guard case let .openTasks(tasks) = open else { continue }
            let lines = tasks.lines.map(\.id)
            #expect(lines == page.filter(lines.contains), "\(lines)")
            seen.formUnion(lines)
        }
        #expect(seen == Set(day + page), "every line is drawn somewhere in the scenes: \(seen)")
        // Each says what it stands for and then how many, in digits.
        guard case let .openTasks(tasks) = morning.page(.openTasks) else { return #expect(Bool(false)) }
        let titles = tasks.lines.map(\.title)
        #expect(titles.last == "Suggested tasks, 10" && titles.allSatisfy { $0.firstMatch(of: /, \d+$/) != nil })
    }

    @Test func theWrapsDoneTodayIsInTheOrderItWasDone() throws {
        let wrap = engine("22:15").wrapCard
        let done = wrap.done.filter(\.done)
        #expect(done.count > 1 && done.map(\.time) == done.map(\.time).sorted(), "\(done.map(\.time))")
        // What is flagged High and still open follows what was finished.
        #expect(wrap.done.map(\.done) == wrap.done.map(\.done).sorted { $0 && !$1 })
    }

    @Test func earlierTodayHoldsNoLineOfTheUpdatesBeingRead() throws {
        for clock in ["08:30", "11:30", "22:15"] {
            let day = engine(clock)
            #expect(day.nightReadAt != nil, "what came in before the first look was read by \(clock)")
            let earlier = try #require(day.earlier)
            #expect(!earlier.lines.contains { $0.id == "night" || $0.text.contains("night") || $0.text.contains("read") }, "\(clock)")
        }
        // What the owner did there is still said: the plan saved, the suggested tasks saved.
        #expect(try #require(engine("11:30").earlier).lines.contains { $0.text == "Plan saved." })
    }

    @Test func aFilterOffersNoChoiceThatHoldsNothingAndIsNamedShowEverywhere() throws {
        func row(_ id: String, _ count: String, selected: Bool = false) -> OptionRow {
            OptionRow(id: id, name: id, selected: selected, count: count, command: .filter(.openTasks(.all)))
        }
        // One that holds nothing is not offered; the one chosen stays, whatever it holds.
        #expect(DayEngine.choices([row("all", "8", selected: true), row("closed", "0"), row("flagged", "3")]).map(\.id) == ["all", "flagged"])
        #expect(DayEngine.choices([row("all", "8"), row("closed", "0", selected: true)]).map(\.id) == ["all", "closed"])
        // Every page's filter, on every day the fixtures hold.
        var labels: Set<String> = []
        for fixture in TodayFixtures.all + TodayFixtures.next + TodayFixtures.pages {
            var doors: [Door] = []
            for route in fixture.routes + [.projects, .openTasks, .suggested] {
                switch fixture.app.page(route) {
                case let .projects(page): doors.append(page.filter)
                case let .openTasks(page): doors.append(page.filter)
                case let .project(page): doors += [page.filter].compactMap { $0 }
                case let .suggested(page): doors += [page.filter].compactMap { $0 }
                default: break
                }
            }
            for door in doors {
                labels.insert(door.label)
                // The suggested tasks' filter lists a project only where it has a suggestion, as before.
                #expect(
                    door.options.rows.allSatisfy { $0.selected || $0.count != "0" },
                    "\(fixture.name) \(door.id): \(door.options.rows.map { "\($0.name), \($0.count ?? "")" })")
            }
        }
        #expect(labels == ["Show"])
    }
}

@Suite("Earlier today counts what was finished", .timeLimit(.minutes(10)))
struct EarlierCountTests {
    @Test func theCountNamesWhatWasFinishedAndAMeetingThatEndedIsNotCounted() throws {
        // Named and counted, in digits.
        #expect(DayEngine.doneCount(tasks: 13, routines: 4, meetings: 9) == "13 tasks and 4 routines done")
        #expect(DayEngine.doneCount(tasks: 1, routines: 1, meetings: 0) == "1 task and 1 routine done")
        #expect(
            DayEngine.doneCount(tasks: 2, routines: 0, meetings: 3) == "2 tasks done"
                && DayEngine.doneCount(tasks: 0, routines: 1, meetings: 3) == "1 routine done")
        // With nothing finished it says what it lists, and never that something was done.
        #expect(
            DayEngine.doneCount(tasks: 0, routines: 0, meetings: 2) == "2 meetings" && DayEngine.doneCount(tasks: 0, routines: 0, meetings: 1) == "1 meeting")
        #expect(DayEngine.doneCount(tasks: 0, routines: 0, meetings: 0) == "nothing done yet")
        // The invented day in the evening: its count is the tasks and the routines among its rows, and the meetings
        // that ended and the small lines are listed with them and are not counted.
        let day = engine("22:15")
        let earlier = try #require(day.earlier)
        let tasks = earlier.rows.filter { $0.id.hasPrefix("task:") }.count
        let routines = earlier.rows.filter { $0.glyph == .routine && !$0.id.hasPrefix("y") }
        let meetings = earlier.entries.filter { if case .meeting = $0 { true } else { false } }.count
        #expect(tasks > 0 && !routines.isEmpty && meetings > 0 && !earlier.lines.isEmpty)
        #expect(earlier.count == DayEngine.doneCount(tasks: tasks, routines: routines.count, meetings: meetings))
        #expect(earlier.count.firstMatch(of: /^\d+ tasks? and \d+ routines? done$/) != nil, "\(earlier.count)")
        #expect(tasks + routines.count < earlier.entries.count)
    }

    @Test func aSkippedRoutineIsListedAndIsNotCountedAsDone() async throws {
        // Every routine of the morning skipped, and nothing else finished: none is said to be done.
        let skipped = engine("11:30") { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.task && record["status"]?.text == "done" {
                state.linked.records[key] = nil
            }
            for (key, record) in state.linked.records where record.kind == TodayKinds.log { state.linked.records[key]?.properties["status"] = "skipped" }
        }
        let earlier = try #require(skipped.earlier)
        let rows = earlier.rows.filter { $0.glyph == .routine && !($0.line ?? "").hasPrefix("From yesterday") }
        #expect(!rows.isEmpty && rows.allSatisfy { $0.line?.hasPrefix("Skipped at ") == true }, "\(rows.map { $0.line ?? "" })")
        // They are listed, and the line does not say a routine was done: with meetings that ended it says those.
        #expect(!earlier.count.contains("routine") && !earlier.count.hasSuffix("done"), "\(earlier.count)")
        #expect(skipped.todaysRoutines.filter { skipped.doneAt($0) != nil }.allSatisfy { !skipped.wasDone($0) })
        // Logged as taken or done, all of it, a routine is one of the things done.
        let day = engine("11:30")
        let routine = try #require(day.todaysRoutines.first { day.doneAt($0) != nil })
        let said = try #require(day.earlier).count
        #expect(day.wasDone(routine) && said.contains("routine"))
        // Done in part and skipped in part, a row is answered and is not something done.
        let group = try #require(day.todaysRoutines.first { $0.occurrences.count > 1 && day.doneAt($0) != nil })
        let part = engine("11:30") { state in
            state.linked.records[RecordFold.key(TodayKinds.log, group.occurrences[0].id)]?.properties["status"] = "skipped"
        }
        let same = try #require(part.todaysRoutines.first { $0.id == group.id })
        #expect(day.wasDone(group) && part.doneAt(same) != nil && !part.wasDone(same))
        #expect(part.doneRow(same, at: try #require(part.doneAt(same))).line?.contains("skipped") == true)
    }

    @Test func noLineLowersAName() throws {
        // A task named after a person, done yesterday's way and today's: its name keeps its capital in every line.
        let name = "Priya asked for the vendor list"
        let day = engine("11:30") { state in
            state.linked.records[RecordFold.key(TodayKinds.task, "p-vendor")]?.properties["name"] = .string(name)
            state.linked.records[RecordFold.key(TodayKinds.task, "p-kenji")]?.properties["name"] = .string(name)
        }
        // What yesterday left, answered, as a line of what is done.
        let earlier = try #require(day.earlier)
        #expect(earlier.lines.contains { $0.text == "From yesterday: \(name), moved to today." }, "\(earlier.lines.map(\.text))")
        // What was finished, on its project's page.
        let all = try everyWord(day)
        #expect(all.contains("finished: \(name).") && !all.contains("priya"))
        // Who marked a task urgent is said inside a sentence, and Moss keeps its name there.
        let moss = engine("11:40") { state in
            state.linked.records[RecordFold.key(TodayKinds.task, "inc-2")]?.properties["prioritySetBy"] = "assistant"
        }
        let urgent = try #require(moss.day.task("inc-2"))
        #expect(moss.flagDoor(urgent).value == "Set by Moss")
        #expect(engine("11:40").flagDoor(try #require(engine("11:40").day.task("inc-2"))).value == "Set by an automation")
    }

    @Test func theCloseSaysHowManyTasksWereDoneInOneLineAndListsNoneInAParagraph() throws {
        let day = engine("22:15")
        let wrap = day.wrapCard
        // One line, with the count "Earlier today" has: the tasks are its rows, and are not written out again.
        let count = day.finishedToday.count
        #expect(count > 1 && wrap.others == "\(count) tasks done today")
        let earlier = try #require(day.earlier)
        #expect(earlier.count.hasPrefix("\(count) tasks"))
        // No paragraph, no name with its capital taken, no sentence joined by ". and".
        #expect(wrap.others?.contains(":") == false && wrap.others?.contains(". and") == false && wrap.others?.hasSuffix(".") == false)
        // One task is one task, and a day with none finished has no such line.
        let one = engine(
            "22:15",
            edit: only([task("done", name: "Send Tomas the list", status: "done", ["completedAt": .string(TodayFixtures.stamp(TodayFixtures.at("15:00")))])]))
        #expect(one.wrapCard.others == "1 task done today")
        #expect(engine("22:15", edit: only([task("open")])).wrapCard.others == nil)
    }
}

@Suite("Said once, continued", .timeLimit(.minutes(10)))
struct SaidOnceMoreTests {
    @Test func aReplyUnderAMessageOfAConversationOfTwoSaysSo() {
        let place = ReplyPlace(
            provider: "providers.substrate.reamde.dev/slack", conversation: "D0LENA", ts: "1795110000.000200", thread: "1795110000.000100", kind: .direct)
        // Into a thread under the message it answers: said as that, and never as "the thread of your direct messages".
        #expect(ReplyTarget.words(place, person: "Marcus") == "To Marcus, as a reply under their message")
        #expect(ReplyTarget.words(place) == "In the direct message, as a reply under the message")
        var group = place
        group.kind = .group
        #expect(ReplyTarget.words(group) == "In the group message, as a reply under the message")
        // Beside the message, and in a channel's thread, as before.
        var beside = place
        beside.thread = nil
        #expect(ReplyTarget.words(beside, person: "Marcus") == "To Marcus, direct message")
        var channel = place
        channel.kind = .channel
        channel.name = "#launch"
        #expect(ReplyTarget.words(channel) == "In the thread in #launch")
    }

    @Test func thePlanSaysNoMessageGoesOnlyWhereOneCouldGo() throws {
        func bar(_ clock: String = "08:40", _ edit: @escaping (inout TodayApp.State) -> Void = { _ in }) throws -> String {
            guard case let .plan(page) = engine(clock, edit: edit).page(.plan) else { throw CancellationError() }
            return page.barLine
        }
        // The morning's plan has no message Moss could send: the bar says what Save keeps, and nothing of a message.
        let plain = try bar()
        #expect(plain.hasPrefix("Save ") && plain.contains("for today") && !plain.contains("message"), "\(plain)")
        // With a message it could send, the bar says whether one goes: none until one is ticked.
        let offered: (inout TodayApp.State) -> Void = { state in
            // The plan as the assistant prepared it, not saved yet, with one message it may send.
            state.linked.records[RecordFold.key(TodayKinds.plan, "d20261119")] = Record(
                id: "d20261119", kind: TodayKinds.plan,
                properties: ["day": "2026-11-19", "sends": [["id": "s1", "toName": "Tomas", "text": "Can we move the 1:1 to 15:00?"]]], version: 1)
        }
        #expect(try bar("08:40", offered).contains(" No message goes."))
        let ticked = try bar("08:40") { state in
            offered(&state)
            var draft = state.drafts.plan ?? PlanDraft()
            draft.sends["s1"] = true
            state.drafts.plan = draft
        }
        #expect(ticked.contains(" 1 message goes.") && !ticked.contains("No message"))
    }

    @Test func theCloseAndThePlanNameTomorrowAndNextWeekWithTheirDays() throws {
        // As a task's "When" names them: never a day without its date.
        let day = engine("21:30")
        let when = day.whenOptions
        #expect(when.contains { $0.name == "Tomorrow, Fri 20 Nov" } && when.contains { $0.id == "nextweek" && $0.name == "Mon 23 Nov" })
        let carry = try #require(day.wrapCard.carry.first)
        #expect(carry.options.rows.map(\.name) == ["Tomorrow, Fri 20 Nov", "Next week, Mon 23 Nov", "Won't do"])
        #expect(carry.options.rows.map(\.id) == ["tomorrow", "nextweek", "drop"])
        guard case let .plan(plan) = engine("08:40").page(.plan) else { return #expect(Bool(false)) }
        #expect(plan.left.first?.options.rows.map(\.name) == ["Today", "Tomorrow, Fri 20 Nov", "Won't do"])
    }

    @Test func aSuggestedTasksOwnPageSaysWhereItCameFromOnce() throws {
        let day = engine("08:20")
        // Stefan asked on Tuesday at 11:00, which is when the suggestion's words were heard, and it was heard with
        // Stefan: the line over the quoted ask says who and when, so no line under the title says them again.
        guard case let .task(stefan) = day.page(.task("t-stefan")) else { return #expect(Bool(false)) }
        #expect(stefan.suggestion?.reply?.ask.line == "Stefan, Tue 17 Nov 11:00" && stefan.suggestion?.reply?.ask.quote != nil)
        #expect(stefan.suggestion?.origin == "")
        // One with no quoted ask says where it came from under its title: a fragment, as every such line is.
        var plain: [String] = []
        for task in day.day.tasks where task.isProposed {
            guard case let .task(page) = day.page(.task(task.id)), let suggestion = page.suggestion, suggestion.told == nil else { continue }
            let quoted = suggestion.reply?.ask.quote != nil && suggestion.reply?.ask.line != nil
            if !quoted {
                #expect(suggestion.origin == day.origin(task) && !suggestion.origin.isEmpty && !suggestion.origin.hasSuffix("."), "\(task.id)")
                plain.append(task.id)
            }
        }
        #expect(!plain.isEmpty, "the morning holds a suggestion with no quoted ask")
        // With no quotation to stand over, who asked and when is not said a second time under that line.
        guard case let .task(farid) = day.page(.task("o-farid")) else { return #expect(Bool(false)) }
        #expect(farid.suggestion?.origin == "Heard Wed 11 Nov 10:00, from a message, with Farid")
        #expect(farid.suggestion?.reply != nil && farid.suggestion?.reply?.ask.quote == nil && farid.suggestion?.reply?.ask.line == nil)
        // On the page of the suggested tasks a row says it in its own line, as before.
        guard case let .suggested(page) = day.page(.suggested) else { return #expect(Bool(false)) }
        #expect(page.items.first { $0.id == "t-stefan" }?.asked == "Stefan is waiting since Tue 17 Nov")
    }

    @Test func anOptionHasNoLineThatRepeatsItsName() throws {
        // On every suggested task of the morning, opened: no option's line is its name said again.
        let day = engine("08:20")
        for task in day.day.tasks where task.isProposed {
            let item = day.suggestedItem(task, own: true, whole: true)
            for row in item.options.rows {
                let line = (row.line ?? "").lowercased()
                #expect(line != row.name.lowercased() + "." && line != "a task.", "\(task.id) \(row.name): \(row.line ?? "")")
            }
            // "Bad suggestion" has no line over its field: the field's own words say what to type.
            #expect(item.options.rows.first { $0.id == "other" }?.line == nil, "\(task.id)")
        }
    }
}

@Suite("No raw marks in a quotation", .timeLimit(.minutes(10)))
struct QuotationMarksTests {
    private let contact = "substrate://substrate.reamde.dev/core/contact/ilse"

    @Test func aQuotationHasNoBoldMarksNoRecordLinkAndNoChatID() {
        // The marks of bold go and the words stay.
        #expect(Words.unmarked("**Lena Fischer:** Give me one more day") == "Lena Fischer: Give me one more day")
        // Two underscores are part of names as often as they are marks, and are left as they were written.
        #expect(Words.unmarked("call `__init__` first, then my__own__name") == "call `__init__` first, then my__own__name")
        // A record link is the name it was written under, with its scheme or as a record's path.
        #expect(
            Words.unmarked("You said to [Ilse Brandt](\(contact)) on Tuesday 17 November: \u{201C}I will send it over\u{201D}")
                == "You said to Ilse Brandt on Tuesday 17 November: \u{201C}I will send it over\u{201D}")
        #expect(Words.unmarked("See [the ticket](substrate.reamde.dev/tasks/task/t1).") == "See the ticket.")
        // A page on the web keeps its address: that is what the link says.
        #expect(Words.unmarked("see [the doc](https://example.com/x)") == "see [the doc](https://example.com/x)")
        // A chat's id is the name written with it, and else nobody's: never the id.
        #expect(
            Words.unmarked("<@U012AB3CD> can you roll the pilot out? cc <@U9ZZ|priya> in <#C01AB|launch> and <#C02CD> <!here>")
                == "@someone can you roll the pilot out? cc @priya in #launch and a channel @here")
        // Words with no marks are as they were, and so is what only looks like one.
        for plain in [
            "Which build should we give the pilot group on Monday?", "a < b and c > d", "[sic]", "2 ** 3 is 8".replacingOccurrences(of: " ** ", with: " x "),
        ] {
            #expect(Words.unmarked(plain) == plain)
        }
        // Two passages are told to be the same whatever marks one of them carries.
        #expect(DayEngine.holds("You said to [Ilse Brandt](\(contact)): **I will** send it over", "you said to Ilse Brandt: I will send it over"))
        #expect(DayEngine.sameWords("<@U012AB3CD> **ship it**", "@someone ship it"))
    }

    /// The pilot's ask as its check quoted it, with the marks a chat and a suggester leave in words.
    private func marked(_ state: inout TodayApp.State) {
        TodayFixtures.starts(&state)
        let quote = "<@U012AB3CD> **Which build** should we give the [pilot group](\(contact)) on Monday?"
        state.linked.records[RecordFold.key(TodayKinds.advice, "s-pilot")]?.properties["quote"] = .string(quote)
    }

    @Test func theBriefQuotesWithoutMarksWhereItIsDrawnAndWhereItIsHandedOver() throws {
        let day = engine(edit: marked)
        let pilot = try #require(day.day.task("s-pilot"))
        let brief = try #require(day.sessionBrief(pilot))
        let line = "> @someone Which build should we give the pilot group on Monday?"
        #expect(brief.brief.contains(line) && brief.prompt.contains(line), "\(brief.brief)")
        for text in [brief.brief, brief.prompt, brief.start?.url?.removingPercentEncoding ?? ""] {
            #expect(!text.contains("**") && !text.contains("substrate://") && !text.contains("<@U") && !text.contains("]("), "\(text)")
        }
        // A task quoted by its own words, as it was written down: a suggester's Markdown.
        let written = engine { state in
            TodayFixtures.starts(&state)
            state.linked.records[RecordFold.key(TodayKinds.advice, "s-pilot")]?.properties["quote"] = nil
            state.linked.records[RecordFold.key(TodayKinds.task, "s-pilot")]?.properties["description"] = .string(
                "**Lena Fischer:** Give me one more day to try this.\nAsk [Ilse Brandt](\(contact)) for the list, see [the plan](https://example.com/plan).")
        }
        let task = try #require(written.day.task("s-pilot"))
        let own = try #require(written.sessionBrief(task))
        #expect(
            own.brief.contains("> Lena Fischer: Give me one more day to try this.\n> Ask Ilse Brandt for the list, see [the plan](https://example.com/plan)."),
            "\(own.brief)")
        #expect(!own.prompt.contains("**") && !own.prompt.contains("substrate://"))
        // The words of the brief that are not a quotation are as they were: its opening, its links, the task's name.
        #expect(
            own.brief.hasPrefix(DayEngine.briefOpening(.task)) || own.brief.hasPrefix(DayEngine.briefOpening(.asked))
                || own.brief.hasPrefix(DayEngine.briefOpening(.mine)))
        #expect(own.brief.contains("Task: \(task.name)"))
    }

    @Test func aQuotationOnACardAndAThreadsLinesHaveNoMarks() throws {
        let scene = try #require(TodayFixtures.replyStates.first { $0.name == "reply-writing" })
        let day = engine { state in
            scene.edit(&state)
            marked(&state)
            // The thread, read live, with an id of the chat's in a message.
            state.starts.replies["s-pilot"]?.shown = [
                ThreadMessage(ts: "1795110000.000300", at: TodayFixtures.at("09:02"), name: "Lena Fischer", text: "<@U012AB3CD> any news? cc <@U9ZZ|tomas>")
            ]
        }
        let pilot = try #require(day.day.task("s-pilot"))
        let reply = try #require(day.reply(pilot))
        #expect(reply.ask.quote == "@someone Which build should we give the pilot group on Monday?")
        #expect(reply.since?.lines.map(\.text) == ["@someone any news? cc @tomas"])
        #expect(reply.facts.allSatisfy { !$0.quote.contains("**") && !$0.quote.contains("<@") })
        // Nothing a view is handed for the day or a page holds a record's address inside a link, or an id of a chat.
        let all = try everyWord(day)
        #expect(!all.contains("](substrate:") && !all.contains("<@U") && all.firstMatch(of: /\]\(substrate\.reamde\.dev/) == nil)
    }
}

@Suite("Who a quotation's line names", .timeLimit(.minutes(10)))
struct SpeakerTests {
    private let origin = TodayFixtures.said("m-case")
    private let quote = "I will catch Kenji in the morning, we are in the same office"
    private let slack = "https://example.slack.com/archives/D0KENJI/p1795123456000100"

    /// A task that names Kenji, made from a direct message, whose check quoted that message: the one thing that
    /// differs from case to case is what the records say of who said it.
    /// - Parameters:
    ///   - asker: who the task's advice says asked.
    ///   - page: the message's page as it was read, with who wrote it where its record says.
    ///   - from: another record the check quoted from, and its page: a later message of the thread.
    ///   - origin: what the task was made from, where that is not the direct message: a mail.
    private func scene(
        asker: String? = nil, page: SourcePage?, description: String? = nil, quoted: Bool = true, verdict: String = "show",
        from: (path: String, page: SourcePage)? = nil, origin made: String? = nil
    ) -> DayEngine {
        let origin = made ?? origin
        var check: [String: JSONValue] = ["verdict": .string(verdict)]
        if quoted {
            check["quote"] = .string(quote)
            check["quoteFrom"] = .string(from?.path ?? origin)
        }
        if let asker { check["asker"] = .string(asker) }
        var extra: [String: JSONValue] = [
            "origin": .string(origin), "originAt": TodayFixtures.ts("21:37", day: -1), "people": [.string(TodayFixtures.person("kenji"))],
        ]
        if let description { extra["description"] = .string(description) }
        let records = [
            task("case", name: "Sync with Kenji about the stopped VMs", status: "open", extra),
            TodayFixtures.advice("case", "task", "It was said.", check: check, open: true),
        ]
        return engine(
            edit: only(records) { state in
                state.sources[origin] = page
                if let from { state.sources[from.path] = from.page }
                // Only a chat's message has a place a reply can go to.
                guard SourcePages.isChatMessage(origin) else { return }
                state.starts.places[origin] = ReplyPlace(provider: ReplyPlaces.providers[0], conversation: "D0KENJI", ts: "1795123456.000100", kind: .direct)
            })
    }

    private func page(author: String? = nil, mine: Bool? = nil) -> SourcePage {
        SourcePage(name: "Slack", url: slack, group: "Direct message", author: author, mine: mine)
    }

    private func subject(_ day: DayEngine) throws -> TaskItem { try #require(day.day.task("case")) }

    @Test func whoTheAdviceSaysAskedIsNamedAsToday() throws {
        // The advice names who asked: that name, on the line, where the reply goes and over the brief's quotation.
        let day = scene(asker: "Lena Fischer", page: page(author: "Lena Fischer", mine: false))
        let task = try subject(day)
        #expect(day.speaker(task) == .person(who: "Lena", contact: nil) && day.saidBy(task) == "Lena")
        #expect(day.reply(task)?.ask.line == "Lena, Wed 18 Nov 21:37" && day.reply(task)?.ask.quote == quote)
        #expect(day.replyTarget(task)?.words == "To Lena, direct message")
        let brief = try #require(day.sessionBrief(task))
        #expect(
            brief.brief.hasPrefix(DayEngine.briefOpening(.asked)) && brief.brief.contains("Lena asked Wed 18 Nov 21:37, in Slack, direct message:\n> \(quote)"))
        // It is the advice's word, and not the first person the task names, though the task names Kenji.
        #expect(!brief.brief.contains("Kenji asked") && !brief.brief.contains("Kenji said"))
    }

    @Test func withNoAskerTheAuthorOfTheMessageIsNamedWhereItsRecordNamesOneWhoIsNotTheOwner() throws {
        let day = scene(page: page(author: "Stefan Kovac", mine: false))
        let task = try subject(day)
        // The record says Stefan wrote it: the line says so, by the name a sentence gives a person.
        #expect(day.saidBy(task) == "Stefan")
        #expect(day.reply(task)?.ask.line == "Stefan, Wed 18 Nov 21:37")
        #expect(day.replyTarget(task)?.words == "To Stefan, direct message")
        // The brief says who said it, and does not say that anyone asked: no record says so.
        let brief = try #require(day.sessionBrief(task))
        #expect(brief.brief.hasPrefix(DayEngine.briefOpening(.task)))
        #expect(brief.brief.contains("Stefan said Wed 18 Nov 21:37, in Slack, direct message:\n> \(quote)") && brief.prompt.contains("Stefan said"))
        #expect(!brief.brief.contains("Someone asked me") && !brief.brief.contains("Kenji said"))
        // A contact the task names is named as a row names them: the task's own Kenji, where Kenji wrote it.
        let kenji = scene(page: page(author: "Kenji Mori", mine: false))
        let his = try subject(kenji)
        #expect(kenji.reply(his)?.ask.line == "Kenji, Wed 18 Nov 21:37")
        // Whether the author is the owner is not known: the record still names who wrote it.
        let unknown = scene(page: page(author: "Stefan Kovac", mine: nil))
        let other = try subject(unknown)
        #expect(unknown.reply(other)?.ask.line == "Stefan, Wed 18 Nov 21:37")
    }

    @Test func theOwnersOwnWordsSayYouSaidAndNeverAnotherPersonsName() throws {
        // The owner wrote the message the check quoted: its record says so.
        let day = scene(page: page(author: TodayFixtures.ownerName, mine: true))
        let task = try subject(day)
        #expect(day.speaker(task) == .owner && day.saidBy(task) == nil)
        let reply = try #require(day.reply(task))
        #expect(reply.ask.line == "You said Wed 18 Nov 21:37" && reply.ask.quote == quote)
        // A reply to one's own words names its conversation, and no person: who it goes to is not on record.
        #expect(day.replyTarget(task)?.words == "In the direct message" && reply.goes?.contains("Kenji") != true)
        let brief = try #require(day.sessionBrief(task))
        #expect(
            brief.brief.hasPrefix(DayEngine.briefOpening(.mine)) && brief.brief.contains("What I said, Wed 18 Nov 21:37, in Slack, direct message:\n> \(quote)")
        )
        #expect(!brief.brief.contains("Kenji asked") && !brief.brief.contains(TodayFixtures.ownerName))
        // The record names no author, and still says the owner wrote it.
        let unnamed = scene(page: page(mine: true))
        let nameless = try subject(unnamed)
        #expect(unnamed.reply(nameless)?.ask.line == "You said Wed 18 Nov 21:37")
        // The task's own record says they are the owner's: the sentence it was made with. With no page read at all.
        let framed = scene(page: nil, description: "You said on Wednesday 18 November: \u{201C}\(quote)\u{201D}")
        let sentence = try subject(framed)
        #expect(framed.speaker(sentence) == .owner && framed.reply(sentence)?.ask.line == "You said Wed 18 Nov 21:37")
        // Someone else is named as asking in the same thread: the owner's words are still the owner's, and the
        // time kept is the ask's, so the line says no time.
        let asked = scene(asker: "Lena Fischer", page: page(mine: true))
        let theirs = try subject(asked)
        #expect(asked.speaker(theirs) == .owner && asked.reply(theirs)?.ask.line == "You said this")
        // The reply is still to who the advice says asked, as before: that is a record of who it answers.
        #expect(asked.replyTarget(theirs)?.words == "To Lena, direct message")
        // The owner wrote the message, and the check quoted nothing: the line says whose it is and when, over no words.
        let bare = scene(page: page(mine: true), quoted: false)
        let unquoted = try subject(bare)
        let ask = bare.replyAsk(unquoted, bare.advice(unquoted))
        #expect(bare.speaker(unquoted) == .owner && ask.line == "You said Wed 18 Nov 21:37" && ask.quote == nil)
        // With someone named as asking and nothing quoted, the line is who asked and when, as before.
        let named = scene(asker: "Lena Fischer", page: page(mine: true), quoted: false)
        let hers = try subject(named)
        #expect(named.replyAsk(hers, named.advice(hers)).line == "Lena, Wed 18 Nov 21:37")
    }

    @Test func aQuotationsLineIsOfTheRecordQuotedAndAReplyIsToWhoWroteWhatItGoesUnder() throws {
        // Lena's message is what the task was made from, and the check quoted a later one of the thread, which Stefan
        // wrote: the words are Stefan's, and a reply goes under Lena's message.
        let later = TodayFixtures.said("m-later")
        let stefan = SourcePage(name: "Slack", url: slack + "1", group: "Direct message", author: "Stefan Kovac", mine: false)
        let day = scene(page: page(author: "Lena Fischer", mine: false), from: (later, stefan))
        let task = try subject(day)
        #expect(day.quotedPath(task) == later && day.saidBy(task) == "Stefan" && day.repliedTo(task) == "Lena")
        #expect(day.reply(task)?.ask.line == "Stefan, Wed 18 Nov 21:37" && day.replyTarget(task)?.words == "To Lena, direct message")
        // The later message is the owner's own: the line says so, and the reply is still to Lena, whose message it
        // goes under.
        let own = scene(page: page(author: "Lena Fischer", mine: false), from: (later, page(author: TodayFixtures.ownerName, mine: true)))
        let mine = try subject(own)
        #expect(own.reply(mine)?.ask.line == "You said Wed 18 Nov 21:37" && own.replyTarget(mine)?.words == "To Lena, direct message")
        // A quote that settles a task is a later message and not the ask: who wrote it is not who the task's words
        // are by. The line is of what the task was made from, and stands over no words.
        let settled = scene(page: page(author: "Lena Fischer", mine: false), verdict: "settled", from: (later, stefan))
        let done = try subject(settled)
        let ask = settled.replyAsk(done, settled.advice(done))
        #expect(settled.quotedPath(done) == origin && ask.quote == nil && ask.line == "Lena, Wed 18 Nov 21:37")
    }

    @Test func aMailsSenderIsNamedWholeUnlessTheTaskNamesThem() throws {
        let mail = TodayFixtures.mail("g-case")
        func line(_ author: String?, mine: Bool? = false) -> String? {
            let page = SourcePage(name: "Gmail", url: "https://mail.google.com/mail/u/owner@example.com/#all/18c2f0a1b2c30001", author: author, mine: mine)
            let day = scene(page: page, origin: mail)
            guard let task = day.day.task("case") else { return nil }
            // A mail has no place a reply goes to from here.
            #expect(day.replyTarget(task) == nil)
            return day.replyAsk(task, day.advice(task)).line
        }
        // A header may name a company, which has no first name: nobody is "The" or "Google".
        #expect(line("The Verge") == "The Verge, Wed 18 Nov 21:37")
        #expect(line("Google Calendar") == "Google Calendar, Wed 18 Nov 21:37")
        // A person the task does not name is named as the header has them, and an address as a name.
        #expect(line("Maya Ortiz") == "Maya Ortiz, Wed 18 Nov 21:37")
        #expect(line("maya.ortiz@example.com") == "Maya Ortiz, Wed 18 Nov 21:37")
        // The contact the task names is named as every row names them.
        #expect(line("Kenji Mori") == "Kenji, Wed 18 Nov 21:37")
        // The owner's own mail, and one whose header names nobody.
        #expect(line("Robin Vale", mine: true) == "You said Wed 18 Nov 21:37")
        #expect(line(nil) == "Wed 18 Nov 21:37")
    }

    @Test func whereNoRecordSaysWhoTheLineIsTheTimeAlone() throws {
        // No asker on the advice, and the message's page names nobody; or its page was never read.
        for known in [page(), nil] {
            let day = scene(page: known)
            let task = try subject(day)
            #expect(day.speaker(task) == .nobody && day.saidBy(task) == nil)
            // The time alone: not Kenji, the first person the task names, who is not recorded as saying anything.
            #expect(day.replyAsk(task, day.advice(task)).line == "Wed 18 Nov 21:37")
            #expect(day.replyTarget(task)?.words == "In the direct message")
            if let brief = day.sessionBrief(task) {
                #expect(
                    brief.brief.hasPrefix(DayEngine.briefOpening(.task)) && brief.brief.contains("From Slack, direct message, Wed 18 Nov 21:37:\n> \(quote)"))
                // Kenji is in the words quoted and in the task's name, and is not said to have said or asked anything.
                #expect(!brief.brief.contains("Kenji asked") && !brief.brief.contains("Kenji said") && !brief.brief.contains("Kenji,"), "\(brief.brief)")
            }
        }
        // Of today, with nobody named, the line starts with when.
        let today = engine(
            edit: only([
                task("now", name: "Tell Marco what you drink", status: "proposed", ["origin": .string(origin), "originAt": TodayFixtures.ts("00:36")]),
                TodayFixtures.advice("now", "task", "No day was said.", check: ["verdict": "show", "quote": "What do you drink?"]),
            ]))
        let now = try #require(today.day.task("now"))
        #expect(today.replyAsk(now, today.advice(now)).line == "Today 00:36")
    }

    @Test func noLineOfTheInventedDayNamesThePersonATaskOnlyNames() throws {
        // The suggestion made from the owner's own promise to catch Kenji: its record says the owner wrote it.
        let day = engine("08:30")
        guard case let .task(kenji) = day.page(.task("p-kenji")) else { return #expect(Bool(false)) }
        let reply = try #require(kenji.suggestion?.reply)
        #expect(reply.ask.line == "You said Wed 18 Nov 21:37" && reply.ask.quote == "I will catch Kenji in the morning, we are in the same office")
        // The moment is said once, by that line: no line under the title says it again.
        #expect(kenji.suggestion?.origin == "")
        // Its brief says they are the owner's words, and nobody is said to have asked.
        let task = try #require(day.day.task("p-kenji"))
        if let brief = day.sessionBrief(task) {
            #expect(brief.brief.hasPrefix(DayEngine.briefOpening(.mine)) && !brief.brief.contains("Kenji asked") && !brief.brief.contains("Kenji said"))
        }
        // The other suggestions of the morning, each by what its record says.
        func line(_ id: String) -> String? { day.day.task(id).flatMap { day.replyAsk($0, day.advice($0)).line } }
        // A person's ask, whose message names its author.
        #expect(line("t-stefan") == "Stefan, Tue 17 Nov 11:00" && line("t-wei") == "Wei, today 05:09")
        // The owner's own answers and promises.
        #expect(line("p-tomas") == "You said Wed 18 Nov 15:06" && line("p-marcus") == "You said Thu 22 Oct 17:00")
        // A message whose page was never read, and a record that names no author: the time alone.
        #expect(line("p-marco") == "Today 00:36" && line("p-ticket") == "Wed 18 Nov 20:54")
        // Nowhere in the day or on a page is a quotation's line the first person a task names where no record says
        // that person said it.
        for task in day.day.tasks where task.isOpen || task.isProposed {
            guard let first = task.people.first.flatMap(day.day.person)?.short else { continue }
            let said = day.replyAsk(task, day.advice(task)).line ?? ""
            guard said.hasPrefix(first + ",") else { continue }
            let recorded = day.asking(task)?.who == first || day.quotedPage(task)?.author.map { DayEngine.sameName($0, first) || $0.hasPrefix(first) } == true
            #expect(recorded, "\(task.id): \(said)")
        }
    }

    @Test func aPageSaysWhoWroteItsRecordAndWhetherThatIsTheOwner() throws {
        let provider = TodayFixtures.provider
        func record(_ kind: String, _ id: String, _ properties: [String: JSONValue]) -> Record {
            Record(id: id, kind: kind, properties: properties, version: 1)
        }
        let account = record("\(provider)/slack/account", "acme", ["user": .string("\(provider)/slack/user/u-me")])
        let lena = record("\(provider)/slack/user", "u-lena", ["name": "lena.f", "profile": ["realName": "Lena Fischer", "displayName": "lena"]])
        let me = record("\(provider)/slack/user", "u-me", ["realName": "Robin Vale"])
        func message(by user: String?, _ more: [String: JSONValue] = [:]) -> Record {
            var properties: [String: JSONValue] = [
                "permalink": "https://example.slack.com/archives/D0LENA/p1", "channelType": "im", "account": .string("\(provider)/slack/account/acme"),
            ]
            if let user { properties["user"] = .string("\(provider)/slack/user/\(user)") }
            return record(TodayFixtures.messageKind, "m1", properties.merging(more) { _, new in new })
        }
        let related = Dictionary(uniqueKeysWithValues: [account, lena, me].map { ("\($0.kind)/\($0.id)", $0) })
        // What is read beside a message: who wrote it and the account it was mirrored through; a direct message
        // says what it is itself, so its conversation is not read for a name.
        #expect(Set(SourcePages.related(message(by: "u-lena"))) == ["\(provider)/slack/user/u-lena", "\(provider)/slack/account/acme"])
        // Another person's message: their name as a person reads it, and not the owner's.
        let hers = try #require(SourcePages.page(of: message(by: "u-lena"), with: related))
        #expect(hers.author == "Lena Fischer" && hers.mine == false && hers.group == "Direct message")
        // The owner's own: the account's person wrote it.
        let own = try #require(SourcePages.page(of: message(by: "u-me"), with: related))
        #expect(own.author == "Robin Vale" && own.mine == true)
        // The person's record could not be read: nobody is named, and whose it is is still known.
        let unread = try #require(SourcePages.page(of: message(by: "u-lena"), with: ["\(account.kind)/\(account.id)": account]))
        #expect(unread.author == nil && unread.mine == false)
        // The account could not be read: who wrote it is named, and whether that is the owner is not known.
        let unowned = try #require(SourcePages.page(of: message(by: "u-lena"), with: ["\(lena.kind)/\(lena.id)": lena]))
        #expect(unowned.author == "Lena Fischer" && unowned.mine == nil)
        // Only a person is named. Slack says a bot's post is not one a person typed, whatever name the bot has.
        let bot = record("\(provider)/slack/user", "u-bot", ["realName": "Google Calendar", "isBot": true])
        let posted = try #require(SourcePages.page(of: message(by: "u-bot"), with: related.merging(["\(bot.kind)/\(bot.id)": bot]) { _, new in new }))
        #expect(posted.author == nil && posted.mine == false)
        // A webhook's post has no author at all, only the name it was posted under: no person, and not the owner.
        let hook = try #require(SourcePages.page(of: message(by: nil, ["username": "Deploy bot"]), with: related))
        #expect(hook.author == nil && hook.mine == false)
        #expect(SourcePages.related(message(by: nil, ["username": "Deploy bot"])) == ["\(provider)/slack/account/acme"])
        // A mail: its sender by the name its header gave, and the owner's where the account's address sent it.
        let owner = record("\(provider)/google/account", "owner", ["email": "owner@example.com"])
        func mail(from address: String, name: String? = nil) -> Record {
            var from: JSONObject = ["value": .string(address)]
            if let name { from["name"] = .string(name) }
            return record(
                TodayFixtures.mailKind, "g1",
                ["messageId": "18c2f0a1b2c30001", "account": .string("\(provider)/google/account/owner"), "from": [.object(from)]])
        }
        let with = ["\(owner.kind)/\(owner.id)": owner]
        let sent = try #require(SourcePages.page(of: mail(from: "Maya.Ortiz@example.com", name: "Maya Ortiz"), with: with))
        #expect(sent.author == "Maya Ortiz" && sent.mine == false && sent.name == "Gmail")
        #expect(SourcePages.page(of: mail(from: "Owner@Example.com"), with: with)?.mine == true)
        // What an earlier build kept reads as it was: a page with no word of who wrote it.
        let kept = try JSONDecoder().decode(SourcePage.self, from: Data(##"{"name":"Slack","url":"https://example.slack.com/x","group":"#launch"}"##.utf8))
        #expect(kept.author == nil && kept.mine == nil && kept.group == "#launch")
        // Such a message's page is read once more; an issue's, which names no author, is not.
        #expect(
            SourcePages.namesAuthor(TodayFixtures.said("m1")) && SourcePages.namesAuthor(TodayFixtures.mail("g1"))
                && !SourcePages.namesAuthor(TodayFixtures.issue("i1")))
    }
}
