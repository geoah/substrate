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

// Updates: one part of the day for everything that came in since the owner stopped. One rule says what is new;
// a row is one project's updates, and opens to that project's new items and nothing else; the day draws three
// rows at most, in one order; the page behind the part's door holds every project.

/// An instant of the invented day, to the second.
private func at(_ clock: String, second: Int = 0, day: Int = 0) -> Date { TodayFixtures.at(clock, day: day).addingTimeInterval(TimeInterval(second)) }

/// A digest whose items are given by their instants, so one may stand at the very second of a mark or a look.
private func digest(_ key: String, needsOwner: String? = nil, _ items: [(Date, String)]) -> Record {
    let all = items.sorted { $0.0 > $1.0 }
    var properties: [String: JSONValue] = [
        "line": .string(all.first?.1 ?? ""), "since": .string(TodayFixtures.stamp(at("01:57", day: -6))), "until": TodayFixtures.ts("23:00"),
        "count": .number(Decimal(all.count)),
        "items": .array(all.map { .object(["at": .string(TodayFixtures.stamp($0.0)), "text": .string($0.1)]) }),
    ]
    if key != TodayKinds.unfiled { properties["project"] = .string("\(TodayKinds.list)/\(key)") }
    if let needsOwner {
        properties["needsOwner"] = true
        properties["needsOwnerReason"] = .string(needsOwner)
    }
    return Record(id: key, kind: TodayKinds.digest, properties: properties, version: 1)
}

/// The invented day with these digests and no other, these marks and no other, and the night read at an
/// instant or not at all. The owner stopped at 01:57 and first looked at 07:05.
private func only(
    _ digests: [Record], marks: [String: Date] = [:], read: Date? = nil, also: @escaping (inout TodayApp.State) -> Void = { _ in }
) -> (inout TodayApp.State) -> Void {
    { state in
        for (key, record) in state.linked.records where record.kind == TodayKinds.digest || record.kind == TodayKinds.reviewmark {
            state.linked.records[key] = nil
        }
        for record in digests { state.linked.records[RecordFold.key(record.kind, record.id)] = record }
        for (project, through) in marks {
            let record = Record(id: project, kind: TodayKinds.reviewmark, properties: ["through": .string(TodayFixtures.stamp(through))], version: 1)
            state.linked.records[RecordFold.key(record.kind, record.id)] = record
        }
        let preference = RecordFold.key(TodayKinds.preference, TodayKinds.preferenceID)
        state.linked.records[preference]?.properties["nightReadAt"] = read.map { .string(TodayFixtures.stamp($0)) }
        also(&state)
    }
}

private func engine(_ clock: String, _ edit: (inout TodayApp.State) -> Void = { _ in }) -> DayEngine {
    DayEngine(TodayPresenter.day(TodayFixtures.state(at: clock, edit: edit), now: TodayFixtures.at(clock), calendar: TodayFixtures.calendar))
}

/// The texts of the new items of a project, the newest first.
private func new(_ engine: DayEngine, _ key: String) -> [String] {
    engine.projectUpdates.first { $0.key == key }?.fresh.map(\.text) ?? []
}

private func page(_ engine: DayEngine) -> UpdatesPage { engine.updatesPage }

/// A task marked urgent by an automation, which the assistant holds back.
private func heldUrgent(_ id: String, _ name: String, list: String?, held clock: String, day: Int = 0) -> Record {
    TodayFixtures.task(
        id, name, list: list, flag: "urgent", created: TodayFixtures.at("09:00", day: -3),
        extra: [
            "prioritySetBy": "automation", "priorityWas": "medium", "urgentHeldAt": TodayFixtures.ts(clock, day: day),
            "urgentHeldReason": "It can wait until Friday.",
        ])
}

private func environment(_ clock: String) -> AppEnvironment {
    var environment = AppEnvironment.testing(clock: TestClock(now: TodayFixtures.at(clock)))
    environment.timeZone = TodayFixtures.zone
    return environment
}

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
    harness.effects.compactMap { effect -> LocalWrite? in
        if case let .records(.enqueue(write)) = effect { return write }
        return nil
    }
}

@Suite("Updates", .timeLimit(.minutes(10)))
struct UpdatesTests {
    // MARK: One rule for what is new

    /// Four things on one project: two before the first look (07:05), one of them marked; one at the very
    /// second of the first look; one after it.
    static let lantern = digest(
        "lantern",
        [
            (at("02:00"), "Before the mark."), (at("05:00"), "At the mark."), (at("06:30"), "After the mark, before the first look."),
            (at("07:05"), "At the first look."), (at("09:00"), "After the first look."),
        ])

    @Test func anItemIsNewWhileItIsLaterThanItsProjectsMarkAndTheNightIsNotReadEither() {
        // Nothing marked and the night not read: all of it is new.
        #expect(new(engine("11:30", only([Self.lantern])), "lantern").count == 5)
        // The night unread and the project marked through 05:00: what is later than the mark is new, and what
        // is at the mark or before it is not. The mark holds for what came in before the first look too.
        let marked = engine("11:30", only([Self.lantern], marks: ["lantern": at("05:00")]))
        #expect(new(marked, "lantern") == ["After the first look.", "At the first look.", "After the mark, before the first look."])
        // The night read and something new since: what came in before the first look is new no more, whatever
        // its project's mark, and what came in after it still is.
        let read = engine("11:30", only([Self.lantern], read: at("08:00")))
        #expect(new(read, "lantern") == ["After the first look."])
        // An item at the very moment of the first look is of what came in before it: new while the night is
        // unread, and read with the night. One a second later is not the night's.
        let later = digest("lantern", [(at("07:05"), "At the first look."), (at("07:05", second: 1), "A second after it.")])
        #expect(new(engine("11:30", only([later])), "lantern") == ["A second after it.", "At the first look."])
        #expect(new(engine("11:30", only([later], read: at("08:00"))), "lantern") == ["A second after it."])
        // The night read yesterday says nothing of today.
        #expect(new(engine("11:30", only([Self.lantern], read: at("23:00", day: -1))), "lantern").count == 5)
    }

    @Test func aProjectMarkedAMinuteAgoHoldsOnlyWhatCameInAfterTheMark() throws {
        // "Got it" at 11:29, and one thing thirty seconds later.
        let digest = digest("lantern", [(at("09:00"), "Read a minute ago."), (at("11:29", second: 30), "Just in.")])
        let day = engine("11:30", only([digest], marks: ["lantern": at("11:29")], read: at("08:00")))
        #expect(new(day, "lantern") == ["Just in."])
        // Its row is that one thing: nothing ends its name's line, and it opens to it alone.
        let row = try #require(day.updates?.rows.first)
        #expect(row.end == nil && row.items.map(\.text) == ["Just in."] && row.when == "11:29" && day.updates?.door.title == "All updates, 1")
        // An item at the very second of the mark is read.
        let at = engine("11:30", only([digest], marks: ["lantern": at("11:29", second: 30)], read: at("08:00")))
        #expect(new(at, "lantern").isEmpty && at.updates?.rows.isEmpty == true)
    }

    @Test func whatCameInIsCountedFromWhenTheOwnerStoppedToNow() {
        // He stopped at 01:57: what came in at that second or before it is not his to read again, and nothing
        // ahead of now is drawn.
        let digest = digest(
            "lantern",
            [
                (at("01:00"), "Before he stopped."), (at("01:57"), "As he stopped."), (at("01:57", second: 1), "A second after."),
                (at("11:30"), "Now."), (at("11:31"), "Not yet."),
            ])
        let day = engine("11:30", only([digest]))
        #expect(day.projectUpdates.first?.items.map(\.text) == ["Now.", "A second after."])
        // With nothing since he stopped, and nothing marked urgent that waits, the part is not drawn at all.
        let none = engine("11:30", only([TodayCoreTests.digest("lantern", [(at("01:00"), "Before he stopped.")])]))
        #expect(none.updates == nil && none.pane.updates == nil && none.updatesPage.empty == "Nothing came in since you stopped.")
        #expect(none.updatesPage.groups.isEmpty && none.updatesPage.gotIt == nil && none.updatesPage.quiet == nil)
    }

    @Test func theGroundIsThePlanningOneWhileSomethingFromBeforeTheFirstLookIsUnread() {
        // Unread: something from before the first look waits.
        #expect(engine("11:30", only([Self.lantern])).nightWaits)
        // The night read: nothing does.
        #expect(!engine("11:30", only([Self.lantern], read: at("08:00"))).nightWaits)
        // Its project marked through the first look: nothing of before it is unread, by the one rule, though
        // nobody pressed "Got it, all read".
        #expect(!engine("11:30", only([Self.lantern], marks: ["lantern": at("07:05")])).nightWaits)
        // Marked short of it: something still is.
        #expect(engine("11:30", only([Self.lantern], marks: ["lantern": at("05:00")])).nightWaits)
        // What came in after the first look is new, and is not the night's.
        let since = digest("lantern", [(at("09:00"), "After the first look.")])
        #expect(!engine("11:30", only([since])).nightWaits && new(engine("11:30", only([since])), "lantern").count == 1)
    }

    // MARK: A row

    @Test func aRowOpensToItsProjectsNewItemsAndNothingElse() throws {
        let hiring = digest(
            "hiring",
            [(at("03:00"), "The oldest."), (at("06:00"), "Read with the mark."), (at("09:15"), "The first new one."), (at("10:40"), "The newest.")])
        let other = digest("lantern", [(at("10:00"), "On another project.")])
        let day = engine("11:30", only([hiring, other], marks: ["hiring": at("06:00")]))
        let row = try #require(day.updates?.rows.first { $0.id == "hiring" })
        // The newest first, and only what is new: the first is what the closed row shows under the name.
        #expect(row.items.map(\.text) == ["The newest.", "The first new one."] && row.when == "10:40")
        #expect(row.end == .count("2 new") && row.name == "Hiring" && row.tile != nil && row.stripe.flag == .medium && !row.read)
        #expect(row.items.allSatisfy { !$0.read && $0.day == nil && $0.pill == nil && $0.marked == nil })
        // Each item is named by when it happened, so one that arrives moves the others and renames none.
        #expect(row.items.map(\.id) == ["hiring-\(Int(at("10:40").timeIntervalSince1970))", "hiring-\(Int(at("09:15").timeIntervalSince1970))"])
        #expect(row.gotIt == ButtonPresentation("Got it", role: .primary, command: .gotIt(project: "hiring")))
        #expect(row.open == ButtonPresentation("Open the project", role: .quiet, opens: .project("hiring")) && row.decision == nil)
        // On the page it is the same row.
        #expect(page(day).rows.first { $0.id == "hiring" } == row)
        // One new thing: nothing ends the name's line.
        let one = engine("11:30", only([hiring], marks: ["hiring": at("09:15")]))
        #expect(one.updates?.rows.first?.end == nil && one.updates?.rows.first?.items.map(\.text) == ["The newest."])
        // Read: the day draws no row for it. The page lists it quiet, and it opens to all of it, read, the newest first.
        let read = engine("11:30", only([hiring, other], marks: ["hiring": at("10:40")]))
        #expect(read.updates?.rows.map(\.id) == ["lantern"])
        let quiet = try #require(page(read).rows.first { $0.id == "hiring" })
        #expect(quiet.read && quiet.end == nil && quiet.gotIt == nil && quiet.open != nil && quiet.when == "10:40")
        #expect(quiet.items.map(\.text) == ["The newest.", "The first new one.", "Read with the mark."] && quiet.earlier.map(\.text) == ["The oldest."])
        #expect(quiet.items.allSatisfy(\.read) && quiet.earlier.allSatisfy(\.read))
    }

    @Test func whatIsOnNoProjectIsOneRowNamedSoWithNoTile() throws {
        let day = engine("11:30", only([digest(TodayKinds.unfiled, [(at("09:00"), "Something on no project.")])]))
        let row = try #require(day.updates?.rows.first)
        #expect(row.name == "On no project" && row.tile == nil && row.open == nil && row.stripe == .none && row.id == TodayKinds.unfiled)
        #expect(row.gotIt?.command == .gotIt(project: TodayKinds.unfiled))
    }

    @Test func anItemOfAnEarlierDaySaysItsDay() throws {
        // Back after four days: what came in is of several days, the newest first.
        let digest = digest(
            "lantern",
            [
                (at("03:00"), "Today."), (at("20:00", day: -1), "Yesterday evening."), (at("10:00", day: -1), "Yesterday morning."),
                (at("10:00", day: -2), "Two days ago."),
            ])
        let away: (inout TodayApp.State) -> Void = { $0.notes?.nightFrom = at("09:00", day: -4) }
        let row = try #require(engine("11:30", only([digest], also: away)).updates?.rows.first)
        // A time is a clock time, and the day is said where it changes down the list, which starts at today and
        // goes on through the earlier ones.
        #expect(row.items.map(\.time) == ["03:00", "20:00", "10:00"] && row.earlier.map(\.time) == ["10:00"])
        #expect(row.items.map(\.day) == [nil, "Wed 18 Nov", nil] && row.earlier.map(\.day) == ["Tue 17 Nov"] && row.when == "03:00")
        // Where the newest is of an earlier day, the closed row says its date before its time.
        let older = TodayCoreTests.digest("lantern", [(at("20:00", day: -1), "Yesterday evening."), (at("10:00", day: -2), "Two days ago.")])
        let late = try #require(engine("11:30", only([older], also: away)).updates?.rows.first)
        #expect(late.when == "Wed 18 Nov 20:00" && late.items.map(\.day) == ["Wed 18 Nov", "Tue 17 Nov"])
    }

    // MARK: Where it may be the owner's

    static let asked = "Nobody has these in the sources checked. Are they yours?"

    @Test func whereTheReasonIsASentenceOfItsOwnTheDecisionIsTheProjectsAndStandsAfterItsItems() throws {
        let items = [(at("06:00"), "Ninety findings were filed."), (at("09:00"), "Nobody has taken the findings.")]
        let day = engine("11:30", only([digest("tally", needsOwner: Self.asked, items)]))
        let row = try #require(day.updates?.rows.first)
        // The closed row is as before: the one small thing is the pill, though two are new, and the newest leads.
        #expect(row.end == .pill(Pill(.caution, "Yours?")) && row.when == "09:00")
        // The question is about all of them, and is no item's: it stands under none, after the row's items,
        // with the reason said over its options.
        let decision = try #require(row.decision)
        #expect(decision.under == nil && decision.question == Self.asked && decision.chosen == nil)
        #expect(decision.options.rows.map(\.name) == ["Take it", "Not mine"] && decision.options.selected == nil)
        // No item is listed for it: the row holds its new items and nothing else.
        #expect(row.items.map(\.text) == ["Nobody has taken the findings.", "Ninety findings were filed."] && row.items.allSatisfy { !$0.read })
        // "Take it" makes a task of the item that leads the row, and its line says which.
        #expect(decision.options.rows[0].line == "A task on Tally: Nobody has taken the findings.")
        #expect(decision.options.rows[0].command == .answerNight(project: "tally", option: "take"))
        #expect(decision.options.rows[1].line == "Nothing is made. It stays in the timeline as what happened.")
        // Where the reason is the leading item's own sentence, the decision is that item's, and no question is said.
        let same = try #require(engine("11:30", only([digest("tally", needsOwner: "nobody has taken the findings", items)])).updates?.rows.first)
        #expect(same.decision?.question == nil && same.decision?.under == same.items[0].id && same.decision?.options.rows.count == 2)
        // A digest that asks and gives no reason: the project's too, in the app's own words.
        let silent = only([digest("tally", needsOwner: Self.asked, items)]) { state in
            state.linked.records[RecordFold.key(TodayKinds.digest, "tally")]?.properties["needsOwnerReason"] = nil
        }
        let bare = try #require(engine("11:30", silent).updates?.rows.first?.decision)
        #expect(bare.under == nil && bare.question == "This may be yours.")
        // Answered: the pill goes, the choice stays filled, and the row says how many are new again.
        let answered = engine("11:30", only([digest("tally", needsOwner: Self.asked, items)]) { $0.notes?.night["tally"] = "no" })
        let after = try #require(answered.updates?.rows.first)
        #expect(after.end == .count("2 new") && after.decision?.chosen == "Chosen." && after.decision?.options.selected?.id == "no")
        // It is then no longer among what is the owner's to decide.
        #expect(page(day).groups.map(\.label) == ["Yours to decide"] && page(answered).groups.map(\.label) == ["The rest"])
    }

    /// Three things on one project. The second is what may be the owner's, and the digest's reason is that
    /// item's own sentence.
    static let findings = [
        (at("06:00"), "Ninety findings were filed."), (at("08:00"), "Nobody has taken the findings."), (at("09:00"), "A scanner was added."),
    ]

    @Test func whereTheReasonIsOneOfTheItemsTheDecisionIsThatItems() throws {
        let named = digest("tally", needsOwner: "nobody has taken the findings", Self.findings)
        let row = try #require(engine("11:30", only([named])).updates?.rows.first)
        // The closed row is as before: the pill, and the thing that leads.
        #expect(row.end == .pill(Pill(.caution, "Yours?")) && row.when == "09:00")
        #expect(row.items.map(\.text) == ["A scanner was added.", "Nobody has taken the findings.", "Ninety findings were filed."])
        // The options stand directly under the item the reason names, where it stands in the list, with no
        // question said: the item's own words are it.
        let decision = try #require(row.decision)
        #expect(decision.under == row.items[1].id && decision.question == nil && decision.options.rows.map(\.name) == ["Take it", "Not mine"])
        // "Take it" makes its task of that item, not of the one that leads the row.
        #expect(decision.options.rows[0].line == "A task on Tally: Nobody has taken the findings.")
        // Read with its project's mark while something newer is new: it is listed all the same, last and
        // dimmed, so the options have their item over them.
        let marked = engine("11:30", only([named], marks: ["tally": at("08:00")]))
        let after = try #require(marked.updates?.rows.first)
        #expect(after.items.map(\.text) == ["A scanner was added.", "Nobody has taken the findings."] && after.items.map(\.read) == [false, true])
        #expect(after.decision?.under == after.items[1].id && after.decision?.question == nil && after.end == .pill(Pill(.caution, "Yours?")))
        // It is no new item: the door does not count it, and "Got it" is the new one's.
        #expect(marked.updates?.door.title == "All updates, 1" && after.gotIt != nil && !after.read)
        // Answered, the row says how many are new, and that is one.
        let answered = engine("11:30", only([named], marks: ["tally": at("08:00")]) { $0.notes?.night["tally"] = "no" })
        #expect(answered.updates?.rows.first?.end == nil && answered.updates?.rows.first?.items.count == 2)
        // Older than what the row holds, from before the owner stopped: listed last all the same, under its day.
        let old = digest(
            "tally", needsOwner: "Nobody has taken the findings.",
            [(at("20:00", day: -1), "Nobody has taken the findings."), (at("09:00"), "A scanner was added.")])
        let older = try #require(engine("11:30", only([old])).updates?.rows.first)
        #expect(older.items.map(\.text) == ["A scanner was added.", "Nobody has taken the findings."] && older.items.map(\.day) == [nil, "Wed 18 Nov"])
        #expect(older.items[1].read && older.items[1].time == "20:00" && older.decision?.under == older.items[1].id)
        // On the page a read row holds it among its items, once, with the options under it.
        let read = engine("11:30", only([named], marks: ["tally": at("09:00")]))
        let quiet = try #require(page(read).rows.first)
        #expect(quiet.items.map(\.text) == ["A scanner was added.", "Nobody has taken the findings.", "Ninety findings were filed."])
        #expect(quiet.decision?.under == quiet.items[1].id && quiet.items.allSatisfy(\.read))
        // With nothing new the day draws no row, and none for the options alone.
        #expect(read.updates?.rows.isEmpty == true)
        // An item that is not there yet is no item's words: the reason is then a sentence of its own.
        let early = try #require(engine("07:30", only([named])).updates?.rows.first)
        #expect(early.items.map(\.text) == ["Ninety findings were filed."] && early.decision?.question == "nobody has taken the findings")
        #expect(early.decision?.under == nil)
    }

    @Test func takeItOnAnItemsDecisionMakesItsTaskOfThatItem() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30", edit: only([digest("tally", needsOwner: "Nobody has taken the findings.", Self.findings)]))
        let row = try #require(await harness.presentation.pane.updates?.rows.first)
        #expect(row.items.first?.text == "A scanner was added.", "another thing leads the row")
        await harness.send(try #require(row.decision?.options.rows.first?.command))
        let made = try #require(writes(harness).flatMap(\.entries).first { $0.kind == TodayKinds.task })
        #expect(made.properties?["name"] == "Nobody has taken the findings." && made.properties?["list"] == TodayWrites.reference("\(TodayKinds.list)/tally"))
        // Chosen, its line names the item the task was made of, and it still stands under that item.
        let after = try #require(await harness.presentation.pane.updates?.rows.first)
        #expect(after.decision?.options.selected?.line == "A task on Tally: Nobody has taken the findings." && after.decision?.under == after.items[1].id)
    }

    @Test func takeItMakesATaskOfTheItemItsLineNamesAndGoesOnNamingIt() async throws {
        let items = [(at("06:00"), "Ninety findings were filed."), (at("09:00"), "Nobody has taken the findings.")]
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30", edit: only([digest("tally", needsOwner: Self.asked, items)]))
        let row = try #require(await harness.presentation.pane.updates?.rows.first)
        await harness.send(try #require(row.decision?.options.rows.first?.command))
        let made = try #require(writes(harness).flatMap(\.entries).first { $0.kind == TodayKinds.task })
        #expect(made.properties?["name"] == "Nobody has taken the findings." && made.properties?["list"] == TodayWrites.reference("\(TodayKinds.list)/tally"))
        #expect(await harness.state.notes?.night["tally"] == "take")
        // Later a newer thing leads the row: the chosen option goes on naming what the task was made of.
        let later = items + [(at("11:00"), "A scanner was added.")]
        let day = engine(
            "11:30",
            only([digest("tally", needsOwner: Self.asked, later)]) { state in
                state.notes?.night["tally"] = "take"
                state.notes?.added.append("made")
                let task = TodayFixtures.task("made", "Nobody has taken the findings.", list: "tally", created: at("10:00"))
                state.linked.records[RecordFold.key(task.kind, task.id)] = task
            })
        let after = try #require(day.updates?.rows.first)
        #expect(after.items.first?.text == "A scanner was added." && after.decision?.question == Self.asked && after.decision?.under == nil)
        #expect(after.decision?.options.selected?.line == "A task on Tally: Nobody has taken the findings.")
    }

    // MARK: An opened row lists three, and the rest are earlier

    static let numbers = ["One.", "Two.", "Three.", "Four.", "Five.", "Six.", "Seven.", "Eight.", "Nine."]

    /// So many things on one project, an hour apart from 02:00, each named by its number: the newest is the last.
    static func things(_ count: Int = 9, on key: String = "tally", needsOwner: String? = nil) -> Record {
        digest(key, needsOwner: needsOwner, (0 ..< count).map { (at("02:00").addingTimeInterval(TimeInterval($0) * 3600), numbers[$0]) })
    }

    @Test func anOpenedRowListsThreeAndTheRestAreEarlier() throws {
        let day = engine("11:30", only([Self.things()]))
        let row = try #require(day.updates?.rows.first)
        // The newest three, the first being what the closed row shows; and the six before them, the newest first.
        #expect(row.items.map(\.text) == ["Nine.", "Eight.", "Seven."] && row.when == "10:00")
        #expect(row.earlier.map(\.text) == ["Six.", "Five.", "Four.", "Three.", "Two.", "One."] && row.earlier.allSatisfy { !$0.read })
        // One line stands for them, with the number in digits, and a screen reader hears what they are.
        #expect(row.earlierLine == "6 earlier" && row.earlierSpoken == "6 earlier updates")
        // Nothing is listed twice, and nothing is left out.
        #expect(Set((row.items + row.earlier).map(\.id)).count == 9)
        // What the row's end and the door count is all that is new, as before.
        #expect(row.end == .count("9 new") && day.updates?.door.title == "All updates, 9" && row.gotIt != nil)
        // A row with exactly three lists them all, and has no line.
        let three = try #require(engine("11:30", only([Self.things(3)])).updates?.rows.first)
        #expect(three.items.count == 3 && three.earlier.isEmpty && three.earlierLine == nil && three.earlierSpoken == nil)
        // With four, one is earlier.
        let four = try #require(engine("11:30", only([Self.things(4)])).updates?.rows.first)
        #expect(four.items.map(\.text) == ["Four.", "Three.", "Two."] && four.earlier.map(\.text) == ["One."])
        #expect(four.earlierLine == "1 earlier" && four.earlierSpoken == "1 earlier update" && four.end == .count("4 new"))
        // The same on the page: the row that is new is the day's own, and one that is read lists three of all that
        // came in on it, read, with the rest earlier.
        #expect(page(day).rows.first == row)
        let read = try #require(page(engine("11:30", only([Self.things()], marks: ["tally": at("10:00")]))).rows.first)
        #expect(read.read && read.items.map(\.text) == ["Nine.", "Eight.", "Seven."] && read.earlier.count == 6 && read.earlierLine == "6 earlier")
        #expect(read.items.allSatisfy { $0.read } && read.earlier.allSatisfy { $0.read })
        // The day is said where it changes down the whole list, the earlier ones after the three.
        let away: (inout TodayApp.State) -> Void = { $0.notes?.nightFrom = at("09:00", day: -4) }
        let days = digest(
            "tally",
            [
                (at("10:00"), "Today."), (at("09:00"), "Also today."), (at("20:00", day: -1), "Yesterday evening."),
                (at("10:00", day: -1), "Yesterday morning."), (at("10:00", day: -2), "Two days ago."),
            ])
        let long = try #require(engine("11:30", only([days], also: away)).updates?.rows.first)
        #expect(long.items.map(\.day) == [nil, nil, "Wed 18 Nov"] && long.earlier.map(\.day) == [nil, "Tue 17 Nov"])
    }

    @Test func somethingUrgentThatWaitsCountsAsOneOfTheThree() throws {
        let urgent: (inout TodayApp.State) -> Void = { state in
            let task = heldUrgent("u-tally", "Renew the signing certificate", list: "tally", held: "10:20")
            state.linked.records[RecordFold.key(task.kind, task.id)] = task
        }
        let row = try #require(engine("11:30", only([Self.things()], also: urgent)).updates?.rows.first)
        // It is still first, and with it the two newest of what came in.
        #expect(row.items.map(\.text) == ["Renew the signing certificate.", "Nine.", "Eight."] && row.items[0].pill == .urgent)
        #expect(row.earlier.count == 7 && row.earlier.first?.text == "Seven." && row.earlierLine == "7 earlier")
        // It is no new item: the row's end is its pill, and the door counts the nine.
        #expect(row.end == .pill(.urgent) && engine("11:30", only([Self.things()], also: urgent)).updates?.door.title == "All updates, 9")
        // Something marked urgent is never among the earlier ones: with four that wait, all four are listed, and
        // all that came in is earlier.
        let four: (inout TodayApp.State) -> Void = { state in
            for (index, clock) in ["10:20", "10:30", "10:40", "10:50"].enumerated() {
                let task = heldUrgent("u-\(index)", "Renew the signing certificate", list: "tally", held: clock)
                state.linked.records[RecordFold.key(task.kind, task.id)] = task
            }
        }
        let many = try #require(engine("11:30", only([Self.things()], also: four)).updates?.rows.first)
        #expect(many.items.count == 4 && many.items.allSatisfy { $0.pill == .urgent } && many.earlier.count == 9 && many.earlier.allSatisfy { $0.pill == nil })
    }

    @Test func theItemADecisionIsAboutIsListedAfterTheThreeAndNotAmongTheEarlierOnes() throws {
        // The reason names the fifth newest of nine, in its own word.
        let row = try #require(engine("11:30", only([Self.things(needsOwner: "five")])).updates?.rows.first)
        // It is listed after the three, with its options under it, and it is new: it is not dimmed.
        #expect(row.items.map(\.text) == ["Nine.", "Eight.", "Seven.", "Five."] && row.items.allSatisfy { !$0.read })
        #expect(row.decision?.under == row.items[3].id && row.decision?.question == nil)
        // It is not listed a second time among the earlier ones, which the line counts without it.
        #expect(row.earlier.map(\.text) == ["Six.", "Four.", "Three.", "Two.", "One."] && row.earlierLine == "5 earlier")
        #expect(Set((row.items + row.earlier).map(\.id)).count == 9 && row.end == .pill(Pill(.caution, "Yours?")))
        // Read with the mark while four newer ones are new: after the three all the same, dimmed, and one is earlier.
        let marked = try #require(engine("11:30", only([Self.things(needsOwner: "five")], marks: ["tally": at("06:00")])).updates?.rows.first)
        #expect(marked.items.map(\.text) == ["Nine.", "Eight.", "Seven.", "Five."] && marked.items.map(\.read) == [false, false, false, true])
        #expect(marked.decision?.under == marked.items[3].id && marked.earlier.map(\.text) == ["Six."])
        // Where it is one of the three it stands where it is, and six are earlier.
        let second = try #require(engine("11:30", only([Self.things(needsOwner: "eight")])).updates?.rows.first)
        #expect(second.items.count == 3 && second.decision?.under == second.items[1].id && second.earlier.count == 6)
        // With four things and the reason the fourth, all four are listed and there is no line.
        let last = try #require(engine("11:30", only([Self.things(4, needsOwner: "one")])).updates?.rows.first)
        #expect(last.items.map(\.text) == ["Four.", "Three.", "Two.", "One."] && last.earlier.isEmpty && last.earlierLine == nil)
        // A question that is about the project lists no item for itself: three, and six earlier.
        let projects = try #require(engine("11:30", only([Self.things(needsOwner: Self.asked)])).updates?.rows.first)
        #expect(projects.items.count == 3 && projects.earlier.count == 6 && projects.decision?.under == nil && projects.decision?.question == Self.asked)
    }

    // MARK: Something marked urgent that waits

    @Test func somethingUrgentThatWaitsIsTheFirstItemOfItsProjectsRowNewOrNot() throws {
        let tally = digest("tally", needsOwner: Self.asked, [(at("06:00"), "Ninety findings were filed."), (at("09:00"), "The newest thing.")])
        let urgent: (inout TodayApp.State) -> Void = { state in
            let task = heldUrgent("u-tally", "Renew the signing certificate", list: "tally", held: "10:20")
            state.linked.records[RecordFold.key(task.kind, task.id)] = task
        }
        let day = engine("11:30", only([tally], also: urgent))
        let row = try #require(day.updates?.rows.first)
        // The one small thing is the urgent pill, and the closed row shows the thing the opened row starts with.
        #expect(row.end == .pill(.urgent) && row.when == "10:20" && row.items.first?.text == "Renew the signing certificate.")
        let first = try #require(row.items.first)
        #expect(first.pill == .urgent && first.id == "urgent-u-tally" && !first.read)
        #expect(first.marked?.options.rows.map(\.name) == ["Take it now", "Leave it here", "Not urgent"])
        #expect(first.marked?.options.rows[1].line == "It stays in Updates with the urgent pill.")
        // Then the project's new items; and the question of whose they are stands after them all.
        #expect(row.items.dropFirst().map(\.text) == ["The newest thing.", "Ninety findings were filed."])
        #expect(row.decision?.under == nil && row.decision?.question == Self.asked)
        #expect(row.decision?.options.rows[0].line == "A task on Tally: The newest thing.")
        // With everything read the row is still drawn while the thing waits, and opens to that thing alone in the day.
        let read = engine("11:30", only([tally], marks: ["tally": at("09:00")], also: urgent))
        let waits = try #require(read.updates?.rows.first)
        #expect(waits.items.map(\.id) == ["urgent-u-tally"] && waits.end == .pill(.urgent) && waits.gotIt == nil && !waits.read)
        #expect(read.updates?.door.title == "All updates", "what waits is no new item")
        // On the page its row holds what came in as well, read.
        let whole = try #require(page(read).rows.first)
        #expect(whole.items.map(\.read) == [false, true, true] && whole.decision?.question == Self.asked && whole.decision?.under == nil)
        // On a project nothing came in on, it stands in a row of its own all the same, and the part is drawn for it.
        let alone = engine("11:30", only([], also: urgent))
        #expect(alone.updates?.rows.map(\.name) == ["Tally"] && alone.updates?.rows.first?.items.count == 1 && alone.updatesPage.empty == nil)
        #expect(alone.updatesPage.groups.map(\.label) == ["The rest"])
        // Held yesterday, over something of today: each says its day where the day changes.
        let yesterday = engine(
            "11:30",
            only([tally]) { state in
                let task = heldUrgent("u-tally", "Renew the signing certificate", list: "tally", held: "16:23", day: -1)
                state.linked.records[RecordFold.key(task.kind, task.id)] = task
            })
        let mixed = try #require(yesterday.updates?.rows.first)
        #expect(mixed.when == "Wed 18 Nov 16:23" && mixed.items.map(\.day) == ["Wed 18 Nov", "Thu 19 Nov", nil])
    }

    // MARK: Which rows the day draws, and their order

    /// Six projects with something new: one that holds something urgent that waits, one that may be the
    /// owner's, two flagged ones, and two with no flag.
    static func six(_ state: inout TodayApp.State) {
        only([
            digest("bastion", [(at("10:00"), "On Bastion.")]), digest("admin", [(at("11:00"), "On Paperwork.")]),
            digest("hiring", [(at("11:20"), "On Hiring.")]), digest("extapi", [(at("08:00"), "On the API."), (at("08:30"), "On the API again.")]),
            digest("northfield", needsOwner: asked, [(at("07:30"), "On Northfield.")]), digest("tally", [(at("07:10"), "On Tally.")]),
        ])(&state)
        let task = heldUrgent("u-tally", "Renew the signing certificate", list: "tally", held: "07:20")
        state.linked.records[RecordFold.key(task.kind, task.id)] = task
    }

    @Test func theDayDrawsThreeRowsAtMostInOneOrder() throws {
        let day = engine("11:30", Self.six)
        // Something urgent that waits; what may be the owner's and is not answered; then flagged projects in flag
        // order; then the rest, the newest first.
        #expect(
            day.projectUpdates.map(\.key) == ["tally", "northfield", "extapi", "hiring", "admin", "bastion"],
            "\(day.projectUpdates.map(\.key))")
        let part = try #require(day.pane.updates)
        #expect(part.rows.map(\.name) == ["Tally", "Northfield bring-up", "External API reliability"])
        // The door counts every new item, the ones the day draws no row for too.
        #expect(part.door == ButtonPresentation("All updates, 7", role: .quiet, opens: .updates) && part.head.title == "Updates")
        // The page has them all, in its three groups, each in the same order.
        let page = page(day)
        #expect(page.groups.map(\.label) == ["Yours to decide", "On your priorities", "The rest"])
        #expect(page.groups.map { $0.rows.map(\.id) } == [["northfield"], ["extapi", "hiring"], ["tally", "admin", "bastion"]])
        #expect(page.rows.map(\.items.count).reduce(0, +) == 8 && page.title == "Updates" && page.coverage == "Since today 01:57.")
        // The flagged projects that had nothing are said once, as before.
        #expect(page.quiet == "Five had nothing: EU AI Act, Lantern, Security hardening, GitHub orgs and Kitchen renovation.")
        #expect(page.gotIt == ButtonPresentation("Got it, all read", role: .primary, wide: true, command: .readUpdates) && page.read == nil)
        // A read project stands after the unread ones of its group, and the day never draws it.
        let some = engine("11:30") { state in
            Self.six(&state)
            let mark = Record(id: "extapi", kind: TodayKinds.reviewmark, properties: ["through": .string(TodayFixtures.stamp(at("09:00")))], version: 1)
            state.linked.records[RecordFold.key(mark.kind, mark.id)] = mark
        }
        #expect(some.pane.updates?.rows.map(\.id) == ["tally", "northfield", "hiring"] && some.pane.updates?.door.title == "All updates, 5")
        #expect(Self.ids(some, "priorities") == ["hiring", "extapi"])
    }

    static func ids(_ engine: DayEngine, _ group: String) -> [String] { engine.updatesPage.groups.first { $0.id == group }?.rows.map(\.id) ?? [] }

    @Test func withNothingNewThePartIsItsHeadAlone() throws {
        let read = engine("11:30", only([Self.lantern], marks: ["lantern": at("09:00")]))
        let part = try #require(read.pane.updates, "something came in since he stopped: the part is drawn")
        #expect(part.rows.isEmpty && part.door == ButtonPresentation("All updates", role: .quiet, opens: .updates))
        #expect(read.pane.items.allSatisfy { !$0.id.hasPrefix("update:") })
        // The page still lists it, quiet, with no "Got it, all read" over nothing new.
        #expect(page(read).rows.map(\.read) == [true] && page(read).gotIt == nil)
        // Read by its marks alone, nobody pressed "all read": no line says when.
        #expect(page(read).read == nil && page(engine("11:30", only([Self.lantern], read: at("08:27")))).read == nil)
        #expect(page(engine("11:30", only([Self.lantern], marks: ["lantern": at("09:00")], read: at("08:27")))).read == "Read at 08:27.")
        // An empty repository draws no part.
        #expect(TodayFixtures.present(TodayApp.State(), at: "11:30").pane.updates == nil)
    }

    // MARK: Its commands, and its page's route

    @Test func gotItOnARowAndAllReadWriteWhatTheyWroteBefore() async throws {
        // "Got it" on a row: its project's review mark through all its digest holds, and nothing else.
        let one = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(one, "11:30", edit: Self.six)
        await one.send(.gotIt(project: "extapi"))
        let mark = writes(one).flatMap(\.entries)
        #expect(mark.map(\.kind) == [TodayKinds.reviewmark] && mark.first?.recordID == "extapi")
        #expect(mark.first?.properties?["through"] == "2026-11-19T11:30:00Z")
        #expect(await one.presentation.pane.updates?.rows.map(\.id) == ["tally", "northfield", "hiring"])
        // "Got it, all read": the night is read, and every project that holds something new is marked. A
        // project with nothing new is not written again.
        let all = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(all, "11:30") { state in
            Self.six(&state)
            let mark = Record(id: "bastion", kind: TodayKinds.reviewmark, properties: ["through": TodayFixtures.ts("10:00")], version: 1)
            state.linked.records[RecordFold.key(mark.kind, mark.id)] = mark
        }
        await all.send(.readUpdates)
        let both = writes(all).flatMap(\.entries)
        #expect(both.filter { $0.kind == TodayKinds.preference }.map(\.properties) == [["nightReadAt": "2026-11-19T11:30:00Z"]])
        #expect(Set(both.filter { $0.kind == TodayKinds.reviewmark }.map(\.recordID)) == ["admin", "hiring", "extapi", "northfield", "tally"])
        // What waits marked urgent is no update to read: its row stays while it waits, and nothing else is new.
        let after = await all.presentation
        #expect(after.pane.updates?.rows.map(\.id) == ["tally"] && after.pane.updates?.door.title == "All updates")
        guard case let .updates(page) = after.page(.updates) else { return #expect(Bool(false)) }
        #expect(page.gotIt == nil && page.read == "Read at 11:30.")
    }

    @Test func gotItReadsNothingThatHasNotHappenedYet() async throws {
        // An item stamped after this device's clock (a server a minute ahead of it) is not drawn yet, so "Got it"
        // and "Got it, all read" leave it unread: the mark stops at now, and when its time comes it is new.
        let items = [(at("11:00"), "On Lantern."), (at("11:31"), "On Lantern, a minute from now.")]
        for command in [TodayCommand.gotIt(project: "lantern"), .readUpdates] {
            let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
            await load(harness, "11:30", edit: only([digest("lantern", items)]))
            #expect(await harness.presentation.pane.updates?.door.title == "All updates, 1")
            await harness.send(command)
            let mark = writes(harness).flatMap(\.entries).first { $0.kind == TodayKinds.reviewmark }
            #expect(mark?.recordID == "lantern" && mark?.properties?["through"] == "2026-11-19T11:30:00Z", "\(command)")
        }
        #expect(new(engine("11:32", only([digest("lantern", items)], marks: ["lantern": at("11:30")])), "lantern") == ["On Lantern, a minute from now."])
    }

    @Test func theItemADigestsQuestionIsAboutIsReadForItsPageHoweverOldItIs() {
        // A row lists that item with its options though it is older than the project's mark and than the owner's
        // stop (`asked`). Its page is read too: without it the item stands there with no source and no way out,
        // alone among the row's items.
        let (old, fresh) = (TodayFixtures.said("m-terms-asked"), TodayFixtures.said("m-terms-signed"))
        let words = "Ilse Brandt asked who signs the vendor's data terms."
        func item(_ at: Date, _ text: String, _ source: String) -> JSONValue {
            .object(["at": .string(TodayFixtures.stamp(at)), "text": .string(text), "sources": [.string(source)]])
        }
        var record = digest("northfield", needsOwner: words, [])
        record.properties["items"] = .array([item(at("09:00"), "The terms came back signed.", fresh), item(at("16:00", day: -2), words, old)])
        func wanted() -> [String] {
            var state = TodayFixtures.state(at: "11:30", edit: only([record], marks: ["northfield": at("08:00")]))
            // Every other page is read and settled: what is still wanted is this digest's.
            state.sourcesChecked = Set(state.sources.keys)
            return TodayApp.missingSources(state)
        }
        // The item after the mark is read as it was, and the one the question is about with it.
        #expect(wanted().contains(fresh) && wanted().contains(old), "\(wanted())")
        // Where the digest asks in a sentence of its own, or asks nothing, an item that old is not read.
        record.properties["needsOwnerReason"] = "Someone has to sign for the vendor."
        #expect(wanted().contains(fresh) && !wanted().contains(old), "\(wanted())")
        record.properties["needsOwner"] = false
        record.properties["needsOwnerReason"] = .string(words)
        #expect(wanted().contains(fresh) && !wanted().contains(old), "\(wanted())")
    }

    @Test func thePageHasARouteOfItsOwnAndNoLink() throws {
        #expect(try JSONDecoder().decode(TodayRoute.self, from: JSONEncoder().encode(TodayRoute.updates)) == .updates)
        // No widget's row opens it: its link is the day's.
        #expect(TodayLinks.link(.updates) == TodayLinks.link(nil))
        guard case let .updates(page) = TodayFixtures.present(TodayFixtures.state(at: "07:05"), at: "07:05").page(.updates) else {
            return #expect(Bool(false), "the page of every update")
        }
        #expect(page.rows.count == 7 && page.coverage == "Since today 01:57." && page.groups.first?.label == "Yours to decide")
        // What a widget reads of the day holds no row of updates.
        let glance = TodayFixtures.glance(at: "07:05")
        #expect(!glance.upcoming.contains { $0.id.hasPrefix("update:") } && glance.now?.id.hasPrefix("update:") != true)
    }

    @Test func everyMomentOfTheInventedDayKeepsTheRows() {
        for fixture in TodayFixtures.all + TodayFixtures.next {
            guard let part = fixture.app.pane.updates else { continue }
            #expect(part.title == "Updates" && part.rows.count <= DayEngine.updatesShown, "\(fixture.name)")
            guard case let .updates(page) = fixture.app.page(.updates) else {
                #expect(Bool(false), "\(fixture.name): the page of every update")
                continue
            }
            // The door counts the page's new items, which are what its unread rows hold, listed or earlier, what
            // waits marked urgent aside.
            let new = page.rows.filter { !$0.read }.flatMap { $0.items + $0.earlier }.filter { !$0.read && $0.pill == nil }.count
            #expect(part.door.title == (new > 0 ? "All updates, \(new)" : "All updates"), "\(fixture.name)")
            for row in part.rows {
                // A row of the day is a row of the page, and holds only what is not read, but for the one item a
                // decision stands under, which is then the last it lists.
                let read = row.items.filter(\.read)
                #expect(page.rows.contains { $0.id == row.id } && !row.read && row.earlier.allSatisfy { !$0.read }, "\(fixture.name) \(row.id)")
                #expect(read.isEmpty || (read.map(\.id) == [row.items.last?.id] && row.decision?.under == read[0].id), "\(fixture.name) \(row.id)")
                // It lists three, and a fourth only for the decision that stands under it; the rest are earlier.
                let asked = row.items.count == DayEngine.updatesListed + 1 && row.decision?.under == row.items.last?.id
                #expect(row.items.count <= DayEngine.updatesListed || asked, "\(fixture.name) \(row.id)")
                #expect(row.earlier.isEmpty || row.items.count >= DayEngine.updatesListed, "\(fixture.name) \(row.id)")
                // The one small thing: never a count of one, and the count is of all the new items, listed or earlier.
                let new = row.items.count + row.earlier.count - read.count
                if case let .count(words)? = row.end { #expect(words == "\(new) new" && new > 1, "\(fixture.name) \(row.id)") }
                // A decision that is an item's stands under an item the row lists, with no question; the project's says its reason.
                if let under = row.decision?.under { #expect(row.items.contains { $0.id == under }, "\(fixture.name) \(row.id)") }
                if let decision = row.decision { #expect((decision.under == nil) == (decision.question != nil), "\(fixture.name) \(row.id)") }
                // Nothing is listed twice.
                let all = (row.items + row.earlier).map(\.id)
                #expect(Set(all).count == all.count, "\(fixture.name) \(row.id)")
            }
            #expect(Set(page.rows.map(\.id)).count == page.rows.count, "\(fixture.name): a project is one row")
        }
    }
}
