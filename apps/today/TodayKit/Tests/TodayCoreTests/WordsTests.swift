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
    encoder.outputFormatting = [.withoutEscapingSlashes]
    return String(decoding: try encoder.encode(value), as: UTF8.self)
}

/// The pane and every page of a day, as one text.
private func everyWord(_ engine: DayEngine) throws -> String {
    var routes: [TodayRoute] = [.priorities, .projects, .plan, .suggested, .openTasks, .notWithYou]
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
        #expect(day.notWithYou.sessions.map(\.line) == ["Running since today 11:20"])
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
        let next = Dictionary(uniqueKeysWithValues: day.nextEntries.map { ($0.task.id, $0.reason) })
        #expect(next == said.filter { !$0.key.hasPrefix("friday") })
        // A step's line under its task, and a project's most pressing thing.
        #expect(lines["step"]?.line == "Due Fri 20 Nov" && day.stepList(item("no-day"))?.items.first?.line == "Due Fri 20 Nov")
        #expect(day.dueWords(item("no-day")) == nil && lines["no-day"]?.line == nil)
        guard case let .projects(projects) = day.page(.projects) else { return #expect(Bool(false)) }
        #expect(projects.everything.first { $0.id == "extapi" }?.pressing == "Was due Wed 18 Nov: A task")
        // What the plan says of a task yesterday left.
        guard case let .plan(plan) = day.page(.plan) else { return #expect(Bool(false)) }
        #expect(plan.left.first { $0.id == "wednesday" }?.line == "Was due Wed 18 Nov.")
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
        let next = Dictionary(uniqueKeysWithValues: day.nextEntries.map { ($0.task.id, $0.reason) })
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
        #expect(day.origin(kenji) == "Heard Wed 18 Nov 21:37, from a message, with Kenji.")
        #expect(day.askedLine(kenji).line == "Heard Wed 18 Nov 21:37, with Kenji")
        // Done: a clock time of today, as "Sent at 11:43." is, and the moment for one of another day.
        var done = try #require(day.day.task("t-lin"))
        done.status = .done
        done.completedAt = TodayFixtures.at("09:20")
        #expect(day.doneWords(done) == "Done at 09:20")
        done.completedAt = TodayFixtures.at("16:52", day: -2)
        #expect(day.doneWords(done) == "Done Tue 17 Nov 16:52")
        done.completedAt = nil
        #expect(day.doneWords(done) == "Done")
        // A task moved to later: when it comes back.
        let lin = try #require(day.day.task("t-lin"))
        var moved = lin
        moved.notBefore = TodayFixtures.at("16:30")
        #expect(day.comesBack(moved) == "Comes back today at 16:30")
        moved.notBefore = TodayFixtures.at("09:00", day: 4)
        #expect(day.comesBack(moved) == "Comes back Mon 23 Nov" && day.comesBack(lin) == nil)
        // Since when the night is read, and when a meeting's dossier was checked on another day.
        #expect(day.night(leads: false).coverage?.firstMatch(of: /^Since (today|[A-Z][a-z]{2} \d{1,2} [A-Z][a-z]{2}) \d{2}:\d{2}\.$/) != nil)
    }
}
