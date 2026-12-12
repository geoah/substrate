import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateScreens
import SubstrateTesting
import Testing

@testable import TodayCore

// The pages of proposal 111: the suggested tasks as rows under one Save,
// the list of projects under its filter and its search, a project's page,
// and "When" on a task. Each rule has its test.

private func present(_ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) -> TodayPresentation {
    TodayFixtures.present(TodayFixtures.state(at: clock, edit: edit), at: clock)
}

private struct NoPage: Error {}

private func suggested(_ clock: String = "08:30", edit: (inout TodayApp.State) -> Void = { _ in }) throws -> SuggestedPage {
    guard case let .suggested(page) = present(clock, edit: edit).page(.suggested) else { throw NoPage() }
    return page
}

private func projects(_ filter: ProjectsFilter? = nil, edit: @escaping (inout TodayApp.State) -> Void = { _ in }) throws -> ProjectsPage {
    let app = present("11:30") { state in
        edit(&state)
        if let filter { state.drafts.filters.projects = filter }
    }
    guard case let .projects(page) = app.page(.projects) else { throw NoPage() }
    return page
}

private func project(_ id: String, _ clock: String = "11:30", edit: (inout TodayApp.State) -> Void = { _ in }) throws -> ProjectPage {
    guard case let .project(page) = present(clock, edit: edit).page(.project(id)) else { throw NoPage() }
    return page
}

private func task(_ id: String, _ clock: String = "11:30", edit: (inout TodayApp.State) -> Void = { _ in }) throws -> TaskPage {
    guard case let .task(page) = present(clock, edit: edit).page(.task(id)) else { throw NoPage() }
    return page
}

/// A record laid into the day, or changed in it.
private func put(_ state: inout TodayApp.State, _ kind: String, _ id: String, _ properties: [String: JSONValue]) {
    let key = RecordFold.key(kind, id)
    if var record = state.linked.records[key] {
        for (name, value) in properties { record.properties[name] = value }
        state.linked.records[key] = record
    } else {
        state.linked.records[key] = Record(id: id, kind: kind, properties: properties, version: 1, createdAt: "2026-11-18T09:00:00Z")
    }
}

private func environment(_ clock: String) -> AppEnvironment {
    var environment = AppEnvironment.testing(clock: TestClock(now: TodayFixtures.at(clock)))
    environment.timeZone = TodayFixtures.zone
    return environment
}

private func load(_ harness: ControllerHarness<TodayApp>, _ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) async {
    let state = TodayFixtures.state(at: clock, edit: edit)
    await harness.deliver(.discovered(state.discovery ?? TodayFixtures.discovery))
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

private func entries(_ harness: ControllerHarness<TodayApp>) -> [OutboxEntry] {
    harness.effects.flatMap { effect -> [OutboxEntry] in
        if case let .records(.enqueue(write)) = effect { return write.entries }
        return []
    }
}

// MARK: Suggested tasks

@Suite("Suggested tasks, one row each", .timeLimit(.minutes(10)))
struct SuggestedRowsTests {
    @Test func theGroupsAreInTheOrderTheyAreAnsweredInAndTheLastIsClosed() throws {
        // Seventy suggestions hold every kind: someone waits, Moss would make a task, Moss is not sure, nothing
        // has checked, and Moss would drop.
        let page = try suggested(edit: TodayFixtures.seventy)
        #expect(
            page.groups.map(\.title) == ["Someone is waiting", "Moss would make a task", "Moss is not sure", "Not checked yet", "Moss would drop"])
        #expect(page.groups.map(\.id) == ["suggested:waiting", "suggested:task", "suggested:unsure", "suggested:unchecked", "suggested:dropped"])
        #expect(page.groups.map(\.count) == ["8", "22", "6", "20", "14"] && page.items.count == 70)
        #expect(page.groups.map(\.closed) == [false, false, false, false, true])
        // Someone who waits leads, whatever Moss makes of it: one of the eight it is not sure of.
        #expect(page.groups[0].items.filter { $0.doubt != nil }.map(\.id) == ["g-06"])
        // Within a group a flagged project's come first, in flag order.
        let lists = Dictionary(uniqueKeysWithValues: page.items.map { ($0.id, $0.chips.project?.id) })
        let order = ["euai", "extapi", "lantern", "hiring"]
        for group in page.groups {
            let ranks = group.items.map { order.firstIndex(of: lists[$0.id].flatMap { $0 } ?? "") ?? order.count }
            #expect(ranks == ranks.sorted(), "\(group.id)")
        }
        // No count stands twice: the page says none of its own, and each head says its group's once.
        #expect(page.title == "Suggested tasks")
        // Four, as a quiet morning has: only the groups that hold something are drawn, in the same order.
        let few = try suggested(edit: TodayFixtures.four)
        #expect(few.groups.map(\.title) == ["Someone is waiting", "Moss would make a task", "Moss is not sure", "Moss would drop"])
        #expect(few.groups.map(\.count) == ["1", "1", "1", "1"] && few.groups.map(\.closed) == [false, false, false, true])
        // With nothing suggested the page says so, with no filter and no group over nothing.
        let none = try suggested(edit: TodayFixtures.clearSuggested)
        #expect(none.groups.isEmpty && none.filter == nil && none.empty == "Nothing suggested is waiting for an answer.")
        #expect(none.save.save.enabled == false)
    }

    @Test func aRowSaysWhoAskedWithARealDateAndWhatMossWouldDo() throws {
        let page = try suggested(edit: TodayFixtures.four)
        let rows = Dictionary(uniqueKeysWithValues: page.items.map { ($0.id, $0) })
        // Who asked and when, as the advice says them (today 8): a name and a real date, never a day named from today.
        let lena = try #require(rows["f-lena"])
        #expect(lena.title == "Tell Lena which programme moves first" && lena.asked == "Lena, Tue 17 Nov 18:55")
        #expect(lena.advised == "Moss: keep as a task" && lena.chosen == nil)
        // The line has said who: the opened row names nobody twice. No chip for Lena, and no sentence that she waits.
        #expect(lena.chips.people.isEmpty && lena.waiting == nil && lena.chips.project?.id == "lantern")
        // What the opened row holds is all there: the quotation, the links, the five answers.
        #expect(lena.quote == "Which programme do we move first? I need to tell the reviewers on Thursday." && lena.links.map(\.title) == ["Slack", "Record"])
        #expect(lena.options.rows.map(\.name) == ["Keep as a task", "Done", "Won't do", "Not mine", "Bad suggestion"])
        // Under a head that says what Moss would do, a row does not say it again.
        #expect(rows["f-notes"]?.advised == nil && rows["f-notes"]?.asked == "Heard Wed 18 Nov 16:10")
        #expect(rows["f-adapter"]?.advised == nil && rows["f-adapter"]?.asked == "Heard Mon 16 Nov 09:30, with Oskar")
        #expect(rows["f-adapter"]?.chips.people.isEmpty == true)
        // Among what Moss would drop a row says which way: already done, or dismiss.
        #expect(rows["f-status"]?.advised == "Moss: done")
        // An advice written before today 8 names nobody in code: the row says who waits in the check's own words,
        // its day written short.
        let old = try suggested()
        #expect(old.items.first { $0.id == "t-wei" }?.asked == "Wei is waiting since Thu 19 Nov")
        // With no check at all it says when its words were said, or when it was written where its record says no more.
        let bare = try suggested(edit: TodayFixtures.crowd)
        #expect(bare.items.first { $0.id == "b-091" }?.asked == "Suggested today 07:31" && bare.items.first { $0.id == "b-091" }?.advised == nil)
        // Who asked is said as the contact is named in a sentence; someone the task does not name, by the first
        // word of the name as it was written, so every row names a person the same way.
        let other = try suggested { state in
            TodayFixtures.four(&state)
            put(&state, TodayKinds.advice, "f-notes", ["asker": "jun.park@example.com", "askedAt": "2026-11-18T16:10:00Z"])
            put(&state, TodayKinds.advice, "f-adapter", ["asker": "Oskar Lind"])
        }
        #expect(other.items.first { $0.id == "f-notes" }?.asked == "Jun, Wed 18 Nov 16:10")
        // No time of its own: when its words were said stands for it.
        #expect(other.items.first { $0.id == "f-adapter" }?.asked == "Oskar, Mon 16 Nov 09:30")
        // A date in another year says its year.
        let year = try suggested { state in
            TodayFixtures.four(&state)
            put(&state, TodayKinds.advice, "f-lena", ["askedAt": "2025-12-30T09:05:00Z"])
        }
        #expect(year.items.first { $0.id == "f-lena" }?.asked == "Lena, Tue 30 Dec 2025 09:05")
        // Where the check says someone else waits than who asked, the opened row still says so.
        let apart = try suggested { state in
            TodayFixtures.four(&state)
            put(&state, TodayKinds.advice, "f-lena", ["waiting": "Mira Solberg, since Wednesday 18 November"])
        }
        #expect(apart.items.first { $0.id == "f-lena" }?.waiting == "Mira is waiting since Wed 18 Nov")
    }

    @Test func takingMossAnswerForAllWritesNothingUntilSaveAndExactlyTheChosenOnesAfter() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
        await load(harness, "08:30", edit: TodayFixtures.seventy)
        guard case let .suggested(page) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        // The head of a group offers Moss's answer for every row it has one for. Of the eight someone waits for,
        // Moss is not sure of one, and the button says so.
        let waiting = page.groups[0]
        #expect(waiting.take?.title == "Take Moss's answer for 7 of 8")
        #expect(page.groups[1].take?.title == "Take Moss's answer for all 22")
        // Where Moss has no answer there is none to take.
        #expect(page.groups[2].take == nil && page.groups[3].take == nil)
        // The group Moss would drop offers it too, to whoever opens the group: the group is closed, and a view
        // draws nothing of a closed group.
        #expect(page.groups[4].closed && page.groups[4].take?.title == "Take Moss's answer for all 14")

        await harness.send(try #require(page.groups[1].take?.command))
        #expect(entries(harness).isEmpty, "taking Moss's answer writes nothing")
        guard case let .suggested(taken) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        // Every row of that group is chosen, and no row of another.
        #expect(taken.groups[1].items.allSatisfy { $0.options.selected?.id == "task" && $0.chosen == "Your answer: Keep as a task" })
        #expect((taken.groups[0].items + taken.groups[2].items + taken.groups[3].items + taken.groups[4].items).allSatisfy { $0.options.selected == nil })
        #expect(taken.groups[1].take == nil, "nothing is left to take")
        #expect(taken.save.save.title == "Save 22 answers" && taken.save.save.enabled && taken.save.line == "22 are kept as tasks.")
        #expect(taken.groups.map { $0.items.map(\.id) } == page.groups.map { $0.items.map(\.id) }, "a pick moves no row")

        // One of them answered another way by hand, one of another group answered, and one pick taken back.
        await harness.send(.suggest(taken.groups[1].items[0].id, .dismiss))
        await harness.send(.suggest(taken.groups[3].items[0].id, .done))
        await harness.send(.suggest(taken.groups[1].items[1].id, .task))
        guard case let .suggested(mixed) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        #expect(mixed.groups[1].items[1].options.selected == nil && mixed.groups[1].items[1].chosen == nil, "the answer picked again is taken back")
        // What is left to take is what has no answer: the one taken back.
        #expect(mixed.groups[1].take?.title == "Take Moss's answer for 1 of 22")
        #expect(mixed.save.save.title == "Save 22 answers" && mixed.save.line == "20 are kept as tasks, 1 is closed as done and 1 is closed as not done.")
        #expect(entries(harness).isEmpty)

        await harness.send(try #require(mixed.save.save.command))
        let written = entries(harness)
        // Exactly the chosen ones: twenty-two of seventy, each with the answer chosen for it.
        let chosen = Set(mixed.groups[1].items.map(\.id)).subtracting([mixed.groups[1].items[1].id]).union([mixed.groups[3].items[0].id])
        #expect(Set(written.map(\.recordID)) == chosen && written.count == 22)
        #expect(written.first { $0.recordID == mixed.groups[1].items[0].id }?.properties == ["status": "abandoned"])
        #expect(written.first { $0.recordID == mixed.groups[3].items[0].id }?.properties == ["status": "done"])
        #expect(written.filter { $0.properties == ["status": "open", "prioritySetBy": "owner"] }.count == 20)
        // What was not chosen is still there, with nothing chosen on it.
        guard case let .suggested(after) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        #expect(after.items.count == 48 && after.items.allSatisfy { $0.options.selected == nil } && after.save.save.title == "Save")
        #expect(after.groups.first { $0.id == "suggested:task" }?.items.map(\.id) == [mixed.groups[1].items[1].id])
    }

    @Test func mossAnswerForWhatItWouldDropIsTakenOnlyByTheOwnersOwnTap() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
        await load(harness, "08:30")
        guard case let .suggested(page) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        // Nothing of the group is chosen until its own button is pressed: taking Moss's answer for every other group leaves it alone.
        for group in page.groups.dropLast() { if let take = group.take?.command { await harness.send(take) } }
        guard case let .suggested(others) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        #expect(others.groups.last?.items.allSatisfy { $0.options.selected == nil && !$0.pending } == true)
        #expect(others.save.save.title == "Save 9 answers")
        // Its own button picks each row's own answer from Moss: done for what a record shows done, dismiss for the rest.
        await harness.send(try #require(others.groups.last?.take?.command))
        guard case let .suggested(taken) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        #expect(taken.groups.last?.items.map(\.options.selected?.id) == ["dismiss", "done", "dismiss"])
        #expect(taken.save.save.title == "Save 12 answers" && entries(harness).isEmpty)
    }

    @Test func theFilterByProjectIsOneListAndTheSaveWritesOnlyWhatThePageLists() async throws {
        let page = try suggested()
        let filter = try #require(page.filter)
        // One line that says what is shown, opening to one list of round rows: every project that has a suggestion,
        // the flagged ones first, then the rest by name, then what is on no project, each with how many.
        #expect(filter.label == "Show" && filter.value == "All projects" && filter.options.mark == .round)
        #expect(
            filter.options.rows.map(\.name) == [
                "All projects", "EU AI Act", "Lantern", "Hiring", "Northfield bring-up", "Security hardening", "Tally", "On no project",
            ])
        #expect(filter.options.rows.map(\.count) == ["13", "1", "2", "1", "1", "3", "1", "4"])
        #expect(filter.options.selected?.id == "all" && filter.options.rows[2].command == .filter(.suggested(project: "lantern")))
        #expect(
            filter.options.rows[1].icon
                == .tile(Tile(initials: "EU", hue: filter.options.rows[1].icon.map { if case let .tile(tile) = $0 { tile.hue } else { 0 } } ?? 0)))

        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
        await load(harness, "08:30")
        // Chosen on every project: one of Lantern's, one of Security hardening's.
        await harness.send(.suggest("t-wei", .task))
        await harness.send(.suggest("p-kenji", .done))
        await harness.send(.filter(.suggested(project: "security")))
        #expect(entries(harness).isEmpty, "a filter writes nothing")
        guard case let .suggested(narrowed) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        #expect(narrowed.filter?.value == "Security hardening" && narrowed.filter?.options.selected?.id == "security")
        // The same groups, holding that project's rows alone, and every option of the filter still there.
        #expect(narrowed.groups.map(\.title) == ["Moss would make a task", "Moss is not sure"])
        #expect(narrowed.items.map(\.id) == ["p-kenji", "p-ticket", "p-origin"] && narrowed.filter?.options.rows.count == 8)
        #expect(narrowed.groups[0].take?.title == "Take Moss's answer for 1 of 2")
        // Its Save is the page's own: the one answer chosen on what it lists, and not the one chosen on Lantern.
        #expect(narrowed.save.save.title == "Save 1 answer" && narrowed.save.save.command == .saveSuggested(["p-kenji"], words: [:]))
        await harness.send(try #require(narrowed.save.save.command))
        #expect(entries(harness).map(\.recordID) == ["p-kenji"])
        // Back on every project, Lantern's pick is still a draft, waiting for a Save.
        await harness.send(.filter(.suggested(project: nil)))
        guard case let .suggested(all) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        #expect(all.save.save.title == "Save 1 answer" && all.items.first { $0.id == "t-wei" }?.chosen == "Your answer: Keep as a task")
        // What is on no project is a choice of its own.
        await harness.send(.filter(.suggested(project: "none")))
        guard case let .suggested(none) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        #expect(none.filter?.value == "On no project" && Set(none.items.map(\.id)) == ["p-marco", "p-tomas", "o-ben", "p-casey"])
        // A project whose last suggestion is answered stays chosen, and the page says nothing waits there.
        await harness.send(.filter(.suggested(project: "euai")))
        await harness.send(.suggest("p-dataplatform", .task))
        await harness.send(.saveSuggested(["p-dataplatform"], words: [:]))
        guard case let .suggested(emptied) = await harness.presentation.page(.suggested) else { return #expect(Bool(false)) }
        #expect(emptied.filter?.value == "EU AI Act" && emptied.groups.isEmpty && emptied.empty == "Nothing suggested here is waiting for an answer.")
        #expect(emptied.filter?.options.rows.first { $0.id == "euai" }?.count == "0")
    }

    @Test func aProjectsPageOpensItsSuggestionsAsTheSuggestedPageNarrowedToIt() async throws {
        // One line on the project's page says how many are suggested and who waits.
        let lantern = try project("lantern", "08:30")
        #expect(lantern.suggested?.title == "2 suggested, Marcus and Wei are waiting")
        #expect(lantern.suggested?.opens == .suggested && lantern.suggested?.command == .filter(.suggestedFrom(project: "lantern")))
        // With nobody waiting it says how many; where Moss would drop all of them, that.
        #expect(try project("security", "08:30").suggested?.title == "3 suggested")
        #expect(try project("tally", "08:30").suggested?.title == "1 suggested, Moss would drop it")
        #expect(try project("bastion", "08:30").suggested == nil, "no line over nothing")
        // Who asked, as the advice says (today 8), is named as in a sentence.
        let applications = try project("applications") { TodayFixtures.thirty(&$0) }
        #expect(applications.suggested?.title == "3 suggested, Lena is waiting")
        // Its tap narrows the suggested page to the project and opens it: the same rows, under that page's own Save.
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
        await load(harness, "08:30")
        func shown() async throws -> SuggestedPage {
            guard case let .suggested(page) = await harness.presentation.page(.suggested) else { throw NoPage() }
            return page
        }
        await harness.send(try #require(lantern.suggested?.command))
        await harness.send(.opened(.suggested))
        let page = try await shown()
        #expect(page.filter?.value == "Lantern" && page.items.map(\.id) == ["t-wei", "p-marcus"])
        #expect(page.groups.map(\.title) == ["Someone is waiting"] && page.save.save.title == "Save")
        // The narrowing lasts that visit: opened again, from the day, the page lists every project, as the day counts them.
        await harness.send(.opened(.suggested))
        let again = try await shown()
        #expect(again.filter?.value == "All projects" && again.items.count == 13)
        // So does one chosen on the page itself: it holds while the page is open, and a fresh visit starts at every project.
        await harness.send(.filter(.suggested(project: "security")))
        #expect(try await shown().filter?.value == "Security hardening")
        await harness.send(.opened(.project("security")))
        #expect(try await shown().filter?.value == "Security hardening", "another page coming onto the screen changes nothing")
        await harness.send(.opened(.suggested))
        #expect(try await shown().filter?.value == "All projects")
    }
}

// MARK: Projects

@Suite("The list of projects", .timeLimit(.minutes(10)))
struct ProjectsListTests {
    @Test func theFilterIsOneListAndStartsAtWhatNeedsYou() async throws {
        let page = try projects()
        #expect(page.title == "Projects" && page.filter.label == "Show" && page.filter.value == "Needs you" && page.filter.options.mark == .round)
        // Five choices, of which one that holds nothing is not offered: no closed project holds open work here.
        #expect(ProjectsFilter.allCases.map(\.name) == ["Needs you", "With open tasks", "Flagged", "All", "Closed with open work"])
        #expect(page.filter.options.rows.map(\.name) == ["Needs you", "With open tasks", "Flagged", "All"])
        #expect(page.filter.options.rows.map(\.count) == ["3", "12", "7", "15"] && page.filter.options.selected?.id == "needs")
        #expect(page.filter.options.rows[3].command == .filter(.projects(.all)))
        // What needs you: something due today on two, and someone waiting on the third.
        #expect(page.lines.map(\.id) == ["extapi", "lantern", "security"] && page.empty == nil)
        // A choice is kept while the app is open, and writes nothing.
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        await harness.send(.filter(.projects(.flagged)))
        guard case let .projects(flagged) = await harness.presentation.page(.projects) else { return #expect(Bool(false)) }
        #expect(flagged.filter.value == "Flagged" && flagged.lines.count == 7 && entries(harness).isEmpty)
        // A filter that lists none says so in a sentence, under no heading.
        #expect(try projects(.closed).empty == "No closed project holds open work." && projects(.closed).lines.isEmpty)
        let quiet = try projects { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.task { state.linked.records[key]?.properties["status"] = "done" }
        }
        #expect(quiet.lines.isEmpty && quiet.empty == "No project needs you now.")
    }

    @Test func everyRowSaysHowManyAreOpenAndHowManyPeopleWaitAndItsMostPressingThing() throws {
        let page = try projects(.all)
        let rows = Dictionary(uniqueKeysWithValues: page.lines.map { ($0.id, $0) })
        // "3 open, 2 waiting": its own open tasks, a step counted with its task, and each person who waits once.
        #expect(rows["lantern"]?.line == "3 open, 2 waiting" && rows["lantern"]?.pressing == "Marcus is waiting: Send Marcus the projects list")
        // Nobody waits: how many are open, and what is due first.
        #expect(rows["extapi"]?.line == "2 open" && rows["extapi"]?.pressing == "Due today at 12:00: Read the incident write-up")
        #expect(rows["security"]?.line == "3 open" && rows["security"]?.pressing == "Due today: Review lockdown PR 1")
        // Nothing presses: the count alone. Nothing open: no line at all.
        #expect(rows["admin"]?.line == "3 open" && rows["admin"]?.pressing == nil)
        #expect(rows["northfield"]?.line == nil && rows["ghorgs"]?.line == nil)
        // A project inside another keeps one compact row, which says the same counts and no more.
        #expect(rows["kitchen"]?.compact == true && rows["kitchen"]?.line == "1 open" && rows["kitchen"]?.pressing == nil)
        // What was due longest presses hardest, with its real date; then what is due today; then who has waited longest.
        let late = try projects(.all) { state in
            put(&state, TodayKinds.task, "t-keys", ["dueDay": "2026-11-12"])
            put(&state, TodayKinds.task, "t-form", ["dueDay": "2026-11-17"])
            put(&state, TodayKinds.task, "t-passport", ["dueDay": "2026-11-19"])
        }
        #expect(late.lines.first { $0.id == "admin" }?.pressing == "Was due Thu 12 Nov: Buy security keys")
        // Something urgent is the most pressing of all: its name, under the urgent pill.
        let urgent = try projects(.all) { state in
            put(&state, TodayKinds.task, "t-incident", ["priority": "urgent", "prioritySetBy": "assistant", "priorityWas": "medium"])
        }
        let extapi = try #require(urgent.lines.first { $0.id == "extapi" })
        #expect(extapi.pill == .urgent && extapi.pressing == "Read the incident write-up")
        // A task put off until another day presses on nobody today.
        let later = try projects(.needs) {
            put(&$0, TodayKinds.task, "t-incident", ["notBefore": "2026-11-21T09:00:00Z", "dueAt": .null, "dueDay": "2026-11-21"])
        }
        #expect(later.lines.first { $0.id == "extapi" }?.pressing == "Due today: Verify the safety vendor endpoint claims")
        // With nothing open, what is suggested says why a project is listed.
        let morning = present("08:30") { $0.drafts.filters.projects = .all }
        guard case let .projects(early) = morning.page(.projects) else { return #expect(Bool(false)) }
        #expect(early.lines.first { $0.id == "northfield" }?.line == "1 suggested, 1 waiting")
        #expect(early.lines.first { $0.id == "northfield" }?.pressing == "Stefan is waiting: Reply to Stefan on the inventory, Halden and Brightwell")
    }

    @Test func aFlaggedProjectCountsAsFlaggedAtAnyDepth() throws {
        // Kitchen renovation is flagged Low, inside Home, which has no flag.
        let flagged = try projects(.flagged)
        #expect(flagged.lines.map(\.id) == ["euai", "extapi", "lantern", "security", "hiring", "ghorgs", "kitchen"])
        // Its parent is not listed, so it stands at the top, named with its path.
        let kitchen = try #require(flagged.lines.last)
        #expect(kitchen.name == "Home › Kitchen renovation" && !kitchen.compact && kitchen.nesting.under.isEmpty && kitchen.stripe.flag == .low)
        // Among all of them, the branch that holds a flag stands before the ones that hold none.
        let all = try projects(.all).lines.filter { $0.nesting.depth == 0 }.map(\.id)
        #expect(all == ["euai", "extapi", "lantern", "security", "hiring", "ghorgs", "home", "bastion", "northfield", "admin", "tally"])
        // Three deep, two flags in one branch: each stands under the nearest listed above it.
        let deep = try projects(.flagged, edit: TodayFixtures.thirty)
        let nested = Dictionary(uniqueKeysWithValues: deep.lines.map { ($0.id, $0) })
        #expect(nested["redwood"]?.nesting.depth == 0 && nested["applications"]?.nesting.under == ["project:redwood"])
        #expect(nested["onboarding"]?.nesting.under == ["project:redwood", "project:applications"] && nested["onboarding"]?.compact == true)
        #expect(nested["platform"] == nil, "a project with no flag is not among the flagged, whatever it is inside")
        // The suggested tasks order by the same priorities: a flagged project's first, at any depth.
        let page = present("08:30") { state in
            put(
                &state, TodayKinds.task, "k-tiles",
                ["name": "Pick the tiles", "status": "proposed", "list": .string("\(TodayKinds.list)/kitchen"), "priority": "none"])
            put(
                &state, TodayKinds.task, "g-seeds",
                ["name": "Order the seeds", "status": "proposed", "list": .string("\(TodayKinds.list)/garden"), "priority": "none"])
        }.page(.suggested)
        guard case let .suggested(suggested) = page else { return #expect(Bool(false)) }
        let unchecked = try #require(suggested.groups.first { $0.id == "suggested:unchecked" })
        #expect(unchecked.items.map(\.id) == ["k-tiles", "g-seeds"])
    }

    @Test func noTwoProjectsShowTheSameTwoLetters() throws {
        func lists(_ names: [String]) -> [ListItem] {
            names.enumerated().map { index, name in
                ListItem(Record(id: "l\(index)", kind: TodayKinds.list, properties: ["name": .string(name), "status": "active"], version: 1))!
            }
        }
        // Five that start with the same two letters, three of them with the same two initials.
        let alike = ["Platform", "Platform hiring", "Payments handover", "People handbook", "Planning help", "Paperwork", "Personal; Health"]
        let drawn = DayEngine.initials(lists(alike))
        #expect(Set(drawn.values).count == alike.count, "\(drawn)")
        // Each takes its natural letters where they are free: the first letters of two words, or the first two of one.
        #expect(drawn.values.contains("PH") && drawn.values.contains("PL") && drawn.values.contains("PA"))
        #expect(drawn.values.allSatisfy { $0.count == 2 && $0.first == "P" })
        // Many of one name: every one still its own, to the last letter and then a digit.
        let same = DayEngine.initials(lists(Array(repeating: "Ab", count: 12)))
        #expect(Set(same.values).count == 12 && same.values.allSatisfy { $0.count == 2 })
        // A name with no letter to spare still has a mark.
        #expect(Set(DayEngine.initials(lists(["A", "A", "A"])).values).count == 3)
        // On the thirty projects of the loaded day, open and closed: no two alike, wherever they are drawn.
        let app = present("11:30") { state in
            TodayFixtures.thirty(&state)
            state.drafts.filters.projects = .all
        }
        guard case let .projects(page) = app.page(.projects) else { return #expect(Bool(false)) }
        #expect(page.lines.count == 30 && Set(page.lines.map(\.tile.initials)).count == 30)
        let every = page.everything.map(\.tile.initials)
        #expect(every.count == 32 && Set(every).count == 32, "\(every)")
        // A project keeps its letters wherever it is named: the list, its page, a chip, the filter of the suggested tasks.
        guard case let .project(own) = app.page(.project("platformhiring")) else { return #expect(Bool(false)) }
        #expect(own.tile == page.lines.first { $0.id == "platformhiring" }?.tile)
    }

    @Test func theSearchFiltersAsTypedAcrossEveryProjectWhateverTheFilter() throws {
        let page = try projects(edit: TodayFixtures.thirty)
        // Nothing typed: what the filter lists.
        #expect(page.shown(typed: "").map(\.id) == page.lines.map(\.id) && page.shown(typed: "   ").count == page.lines.count)
        #expect(page.search.placeholder == "Search projects")
        // Typed: every project whose path holds each word, in any order, without case or accents, whatever the
        // filter lists. Each stands on its own, named with its path.
        #expect(page.shown(typed: "kit").map(\.name) == ["Home › Kitchen renovation", "Home › Kitchen renovation › Appliances"])
        #expect(page.shown(typed: "onboard REDWO").map(\.name) == ["Redwood › Applications › Onboarding flow"])
        #expect(page.shown(typed: "plat").map(\.name) == ["Platform hiring", "Redwood › Platform"])
        #expect(page.shown(typed: "kit").allSatisfy { !$0.compact && $0.nesting == .none })
        // A closed project that still holds work is found too.
        #expect(page.shown(typed: "office").map(\.id) == ["officemove"])
        // Nothing matches: the field's own sentence.
        #expect(page.shown(typed: "zzz").isEmpty && page.search.none == "No project is called that.")
        #expect(SearchField.matches("Café Zürich", typed: "zurich cafe") && !SearchField.matches("Café", typed: "tea"))
    }

    @Test func closedProjectsThatStillHoldWorkAreReachableThroughTheFilter() throws {
        let page = try projects(.closed, edit: TodayFixtures.thirty)
        // One holds two open tasks, one a suggestion: each says what it holds, and opens its own page.
        #expect(page.lines.map(\.name) == ["Office move", "Old intranet"] && page.lines.map(\.line) == ["2 open", "1 suggested"])
        #expect(page.lines.map(\.opens) == [.project("officemove"), .project("intranet")])
        #expect(page.filter.options.rows.last?.count == "2")
        // A closed project with nothing left open is in no list.
        let done = try projects(.closed) { state in
            TodayFixtures.thirty(&state)
            for id in ["om-keys", "om-post"] { put(&state, TodayKinds.task, id, ["status": "done"]) }
        }
        #expect(done.lines.map(\.id) == ["intranet"])
        // Its page is a project's page like any other, with its open tasks and their ticks.
        let own = try project("officemove") { TodayFixtures.thirty(&$0) }
        #expect(own.tasks.map(\.id) == ["om-keys", "om-post"] && own.tasks.allSatisfy { $0.tick?.command == .done($0.id) })
        // None of the other filters lists a closed project.
        for filter in [ProjectsFilter.needs, .open, .flagged, .all] {
            #expect(try !projects(filter, edit: TodayFixtures.thirty).lines.contains { ["officemove", "intranet"].contains($0.id) })
        }
    }
}

// MARK: A project

@Suite("A project's page", .timeLimit(.minutes(10)))
struct ProjectPageTests {
    @Test func aLongDescriptionIsItsOpeningWordsUntilAllOfItIsAskedFor() throws {
        let page = try project("applications") { TodayFixtures.thirty(&$0) }
        let brief = try #require(page.brief)
        let all = try #require(page.summary)
        // About 1,500 words: the button says how many, with its thousands apart, and what puts it back.
        let words = Words.wordCount(all)
        #expect(words > 1400 && words < 1700 && brief.more == "Show all, \(Words.grouped(Decimal(words))) words" && brief.less == "Show less")
        #expect(brief.more.contains(","), "\(brief.more)")
        // Its opening is one paragraph, long enough for four lines of the widest page: a view cuts it to four.
        #expect(!brief.text.contains("\n") && brief.text.count <= Words.descriptionOpeningLimit + 1 && brief.text.count > 300)
        #expect(brief.text.hasPrefix("The part of **Redwood** that people outside the team use") && brief.text.hasSuffix("\u{2026}"))
        // Markdown is drawn, never shown as written: no heading mark, no list mark, no rule, in the opening or in all of it.
        for text in [all, brief.text] {
            #expect(!text.contains("#") && !text.contains("---") && !text.split(separator: "\n").contains { $0.hasPrefix("- ") || $0.hasPrefix("* ") })
        }
        // The heading that only says the project's own name is left out: the page's title says it.
        #expect(
            !all.hasPrefix("**Applications**") && all.contains("**Where it stands**")
                && all.contains("\u{2022} An application is **never rejected by a rule alone**"))
        // A link stays a link, a box to tick is drawn as one, and a numbered line keeps its number.
        #expect(all.contains("[working notes](https://example.com/redwood/applications/notes)"))
        #expect(all.contains("\u{2610} Write down who owns each field") && all.contains("\u{2611} Remove the fields nobody could explain"))
        #expect(all.split(separator: "\n").contains { $0.hasPrefix("1. **19 November**") })

        // A short description stands whole, with no button.
        let short = try project("extapi")
        #expect(short.summary == "For 35 minutes overnight about one request in five failed. A release was rolled back and it has been steady since.")
        #expect(short.brief == nil)
        // A little over four lines of words is cut; a list of more than four lines is too, however short its lines.
        func described(_ text: String) throws -> ProjectPage { try project("tally") { put(&$0, TodayKinds.list, "tally", ["description": .string(text)]) } }
        let sentence = "The rota is settled for the month and nobody has asked to change it. "
        #expect(try described(String(repeating: sentence, count: 4)).brief == nil)
        #expect(try described(String(repeating: sentence, count: 5)).brief?.more == "Show all, 70 words")
        #expect(try described("- one\n- two\n- three\n- four").brief == nil)
        #expect(try described("- one\n- two\n- three\n- four\n- five").brief?.text == "\u{2022} one \u{2022} two \u{2022} three \u{2022} four \u{2022} five")
        // No description, or one of nothing but marks: nothing is drawn.
        #expect(try project("bastion").summary == nil && described("#  \n\n---").summary == nil)
    }

    @Test func markdownBlocksAreSaidWithWhatAParagraphCanHold() {
        let text = """
            # Tally

            Intro line one
            continues here.

            ## Next steps ##
            * first item
              goes on
            + second **bold** item
            1. numbered
            2) also numbered

            > quoted line

            ```swift
            let x = 1
            ```
            ___
            Last (source: substrate.reamde.dev/chat/message/7f3c1b1e-2f0a-4c57-9a55-0d1b6f6a2c11).
            """
        #expect(
            Words.blocks(text, under: "Tally")
                == """
                Intro line one continues here.

                **Next steps**

                \u{2022} first item goes on
                \u{2022} second **bold** item
                1. numbered
                2) also numbered

                quoted line

                `let x = 1`
                Last.
                """)
        // Without the page's title over it, the first heading stays.
        #expect(Words.blocks("# Tally\n\nText.") == "**Tally**\n\nText.")
        #expect(Words.blocks("Plain words.") == "Plain words." && Words.blocks("") == "")
        #expect(Words.wordCount("One **two** [three](https://example.com) - 4") == 4)
    }

    @Test func itsOpenTasksAreInTheOrderOfTheOwnersFlagsThenDatesTenAtFirstEachWithATick() throws {
        let page = try project("applications") { TodayFixtures.thirty(&$0) }
        // Thirty open: the first ten are listed, each with its steps, and one line says how many more.
        let top = page.tasks.filter { $0.nesting.depth == 0 }
        #expect(top.count == 10 && page.more == "20 more open" && page.rest.filter { $0.nesting.depth == 0 }.count == 20)
        #expect(page.filter?.label == "Show" && page.filter?.value == "Open" && page.filter?.options.rows.map(\.name) == ["Open", "Done", "All"])
        #expect(page.filter?.options.rows.map(\.count) == ["30", "6", "36"] && page.empty == nil)
        // High first, then Medium, Low and none; within a flag what is due first, then the oldest.
        let all = (page.tasks + page.rest).filter { $0.nesting.depth == 0 }
        #expect(
            all.map(\.stripe.flag?.rank).map { $0 ?? 3 } == Array(repeating: 0, count: 6) + Array(repeating: 1, count: 9) + Array(repeating: 2, count: 6)
                + Array(repeating: 3, count: 9))
        #expect(all.prefix(6).map(\.id) == ["a-01", "a-02", "a-11", "a-12", "a-21", "a-22"])
        // What is due leads its flag, the soonest first; then the ones with no date, the most recent first.
        #expect(all.prefix(2).map(\.line) == ["Due today", "Two applicants read the old wording as a refusal"])
        #expect(all.filter { $0.stripe.flag == .medium }.prefix(3).map(\.id) == ["a-04", "a-13", "a-03"])
        // A line says why the task matters where its record does, else when it is due, as a real date, or until
        // when it is put off; a task with neither says nothing.
        #expect(all.first { $0.id == "a-04" }?.line == "Was due Mon 16 Nov" && all.first { $0.id == "a-06" }?.line == "Due Thu 26 Nov")
        #expect(all.first { $0.id == "a-14" }?.line == "Comes back Tue 1 Dec" && all.first { $0.id == "a-03" }?.line == nil)
        // Every line ends with its tick, and no line says only that it is not for today.
        #expect((page.tasks + page.rest).allSatisfy { $0.tick != nil && $0.line?.contains("Not today") != true })
        #expect(all.allSatisfy { $0.tick?.command == .done($0.id) && $0.tick?.iconOnly == true && $0.tick?.glyph == .done })
        // A task's steps stand under it, each with a tick of its own: a done one's takes it back.
        let steps = (page.tasks + page.rest).filter { $0.nesting.under == ["task:a-20"] }
        #expect(steps.map(\.id) == ["a-20-1", "a-20-2", "a-20-3"] && steps.map(\.tick?.command) == [.reopen("a-20-1"), .done("a-20-2"), .done("a-20-3")])

        // Done tasks are not drawn among the open ones: they are behind the filter, the newest first.
        #expect(!all.contains { $0.id.hasPrefix("a-done") })
        let done = try project("applications") { state in
            TodayFixtures.thirty(&state)
            state.drafts.filters.tasks["applications"] = .done
        }
        #expect(done.filter?.value == "Done" && done.tasks.map(\.id) == (1 ... 6).map { "a-done-\($0)" } && done.more == nil)
        #expect(done.tasks.first?.line == "Done Wed 18 Nov 11:20" && done.tasks.allSatisfy { $0.done && $0.glyph == .task && $0.tick?.role == .primary })
        // All: the open ones, then the done.
        let every = try project("applications") { state in
            TodayFixtures.thirty(&state)
            state.drafts.filters.tasks["applications"] = .all
        }
        #expect(every.more == "26 more" && (every.tasks + every.rest).filter { $0.nesting.depth == 0 }.count == 36)
        #expect((every.tasks + every.rest).last?.id == "a-done-6")
        // The choice is the project's own, and choosing Open again is the same as never choosing.
        var filters = Filters()
        filters.take(.tasks(project: "applications", .done))
        filters.take(.tasks(project: "extapi", .open))
        #expect(filters.tasks == ["applications": .done])
    }

    @Test func belowItsTasksOneLineEachAndOnlyWhereThereIsSomething() throws {
        let page = try project("applications") { TodayFixtures.thirty(&$0) }
        // Where it is, above its name: the projects it is inside, as the way to the nearest.
        #expect(page.within?.title == "Redwood \u{203A}" && page.within?.opens == .project("redwood") && page.name == "Applications")
        #expect(page.more == "20 more open" && page.suggested?.title == "3 suggested, Lena is waiting" && page.inside == "2 projects inside")
        #expect(page.projects.map(\.id) == ["onboarding", "reviewtool"] && page.projects.map(\.line) == ["2 open", "1 open"])
        // The filter over its tasks is there because some are done: a project with nothing done has none to choose between.
        #expect(page.filter?.options.rows.map(\.count) == ["30", "6", "36"])
        let platform = try project("platform") { TodayFixtures.thirty(&$0) }
        #expect(platform.filter == nil && platform.tasks.count == 2 && platform.empty == nil)
        // What happened, with the day of its newest line: in one order by time, each day's date once.
        #expect(page.happened == "What happened, Thu 19 Nov")
        #expect(page.timeline.map(\.time) == ["10:05", "08:40", "17:30", "11:15", "18:55", "09:20", "14:00"])
        #expect(page.timeline.map(\.day) == ["Thu 19 Nov", nil, "Wed 18 Nov", nil, "Tue 17 Nov", nil, "Sat 14 Nov"])
        // One link a line, named for where it leads; a line written from no record has none.
        #expect(
            page.timeline.map { $0.links.map(\.title) } == [
                ["GitHub"], ["Slack, #applications"], ["Slack, #applications"], ["Gmail"], ["Slack, direct message"], ["Linear"], [],
            ])
        // Moss is one line that opens the project's conversation.
        #expect(page.moss?.title == "Ask Moss about this project" && page.moss?.chat?.scope == "project:applications")
        // Its flag is changed from the bar: the three options, its own filled.
        #expect(page.flag.word == "Medium" && page.flag.options.selected?.id == "medium" && page.flag.options.rows.map(\.id) == ["high", "medium", "low"])
        #expect(page.flag.options.rows[0].command == .setPriority(project: "applications", .high))

        // An empty project: its name, and one sentence. No filter, no heading, no line over nothing.
        let empty = try project("trip") { TodayFixtures.thirty(&$0) }
        #expect(empty.name == "Summer trip" && empty.within == nil && empty.summary == nil && empty.brief == nil)
        #expect(empty.filter == nil && empty.tasks.isEmpty && empty.rest.isEmpty && empty.more == nil && empty.empty == "No task here yet.")
        #expect(empty.suggested == nil && empty.inside == nil && empty.projects.isEmpty && empty.happened == nil && empty.timeline.isEmpty)
        // A project that is not a priority has the same control with nothing chosen, and choosing makes it one.
        #expect(empty.flag.word == "Not a priority" && empty.flag.options.selected == nil && !empty.flag.open)
        // A project with tasks, none of them open: its filter stays, and a sentence says nothing is open.
        let closed = try project("bastion") { put(&$0, TodayKinds.task, "t-henrik", ["status": "done", "completedAt": "2026-11-19T10:00:00Z"]) }
        #expect(closed.filter?.options.rows.map(\.count) == ["0", "1", "1"] && closed.tasks.isEmpty && closed.empty == "Nothing is open here.")
        // What you finished today is a line of what happened.
        #expect(closed.happened == "What happened, Thu 19 Nov" && closed.timeline.map(\.who) == ["You"])
    }

    @Test func workSessionsAreExplicitlyLinkedAndWaitingThenRunningComeFirst() throws {
        let page = try project("applications") { state in
            TodayFixtures.thirty(&state)
            let list: JSONValue = .string("\(TodayKinds.list)/applications")
            put(
                &state, TodayKinds.session, "waiting",
                [
                    "list": list, "state": "waiting", "at": TodayFixtures.ts("10:40"), "url": "https://example.com/session/waiting",
                ])
            put(&state, TodayKinds.session, "active", ["list": list, "state": "running", "at": TodayFixtures.ts("11:25")])
            put(&state, TodayKinds.session, "quiet", ["list": list, "state": "running", "at": TodayFixtures.ts("10:25")])
            put(&state, TodayKinds.session, "finished", ["list": list, "state": "finished", "at": TodayFixtures.ts("11:29")])
            put(&state, TodayKinds.session, "put-away", ["list": list, "state": "waiting", "settledAt": TodayFixtures.ts("11:29")])
            put(&state, TodayKinds.session, "same-name", ["name": "Applications", "project": "Applications", "state": "waiting"])
            put(&state, TodayKinds.session, "other-project", ["list": .string("\(TodayKinds.list)/redwood"), "state": "waiting"])
        }
        #expect(page.workSessions.map(\.id) == ["waiting", "active", "quiet", "finished"])
        #expect(
            page.workSessions.map(\.line) == [
                "Asked you something today 10:40", "Running, last active today 11:25", "Quiet since today 10:25", "Finished today 11:29",
            ])
        #expect(page.workSessions.first?.step == .open(session: "https://example.com/session/waiting"))
        #expect(page.workSessions.last?.step == nil)
        let encoded = try JSONEncoder().encode(page)
        #expect(try JSONDecoder().decode(ProjectPage.self, from: encoded).workSessions == page.workSessions)
        var legacy = try #require(JSONSerialization.jsonObject(with: encoded) as? [String: Any])
        legacy.removeValue(forKey: "workSessions")
        #expect(try JSONDecoder().decode(ProjectPage.self, from: JSONSerialization.data(withJSONObject: legacy)).workSessions.isEmpty)
    }

    @Test func coordinationRoutesDecisionsAndOnlyUsesExplicitWorkLinks() throws {
        let page = try project("applications") { state in
            TodayFixtures.thirty(&state)
            let list: JSONValue = .string("\(TodayKinds.list)/applications")
            let kind = TodayKinds.attachmentCandidates[0]
            state.discovery?.attachmentKind = kind
            for id in ["parallel", "review"] {
                put(&state, TodayKinds.task, id, ["name": .string(id), "status": "open", "list": list])
            }
            put(
                &state, TodayKinds.patchRequest, "complete",
                [
                    "target": .string("\(TodayKinds.task)/review"), "decision": "proposed", "diff": ["properties": ["status": "done"]],
                ])
            put(&state, TodayKinds.session, "a", ["state": "running", "list": list])
            put(&state, TodayKinds.session, "b", ["state": "waiting", "question": "Which date?"])
            put(&state, TodayKinds.session, "c", ["state": "waiting", "list": .string("\(TodayKinds.list)/other")])
            put(
                &state, kind, "work-parallel",
                [
                    "target": .string("\(TodayKinds.task)/parallel"), "phase": "live", "status": "ready", "badge": "Ready",
                    "links": .array(
                        ["a", "b", "c"].map { id in
                            ["id": .string(id), "kind": "session", "label": .string(id), "record": .string("\(TodayKinds.session)/\(id)")]
                        }),
                ])
        }
        #expect(page.decisions.map(\.task) == ["parallel", "review"])
        #expect(page.workSessions.map(\.id) == ["b", "a"])
        #expect(page.workSessions.first?.tasks.first?.id == "parallel")
        #expect(page.coordinationDraft?.contains("\(TodayKinds.session)/b") == true)
        #expect(page.coordinationDraft?.contains("\(TodayKinds.session)/c") == false)
        #expect(page.coordinationDraft?.contains("Which date?") == false)
    }

    @Test func projectChatKeepsItsScopeAndLinkedContextWhenRenamed() throws {
        let path = "\(TodayKinds.list)/applications"
        let kind = TodayKinds.attachmentCandidates[0]
        let page = try project("applications") { state in
            TodayFixtures.thirty(&state)
            state.discovery?.attachmentKind = kind
            put(&state, TodayKinds.list, "applications", ["name": "Renamed applications"])
            put(
                &state, kind, "project-context",
                [
                    "target": .string(path), "phase": "live", "status": "ready", "badge": "Ready", "summary": "Project notes.",
                ])
        }
        #expect(page.moss?.title == "Ask Moss about this project")
        #expect(page.moss?.chat?.scope == "project:applications")
        #expect(page.moss?.chat?.name == "Renamed applications")
        #expect(page.moss?.chat?.about == [path, "\(kind)/project-context"])
    }

    @Test func aPathIsWrittenOneWayWhereverItIsWritten() throws {
        let app = present("11:30") { state in
            TodayFixtures.thirty(&state)
            state.drafts.filters.projects = .flagged
            put(
                &state, TodayKinds.task, "k-tiles",
                ["name": "Pick the tiles", "status": "proposed", "list": .string("\(TodayKinds.list)/onboarding"), "priority": "none"])
        }
        let path = "Redwood › Applications › Onboarding flow"
        // The search, the suggested tasks' filter and a task's choice of project say the whole path.
        guard case let .projects(list) = app.page(.projects) else { return #expect(Bool(false)) }
        #expect(list.everything.contains { $0.name == path })
        guard case let .suggested(suggested) = app.page(.suggested) else { return #expect(Bool(false)) }
        #expect(suggested.filter?.options.rows.contains { $0.name == path } == true)
        // The priorities say it in the same form on two lines: the project's own name, which has the row's
        // width, and under it the projects it is inside.
        guard case let .priorities(priorities) = app.page(.priorities) else { return #expect(Bool(false)) }
        #expect(priorities.entries.contains { $0.name == "Onboarding flow" && $0.path == "In Redwood › Applications" })
        // Its own page says the same path in the same form: the projects it is inside over its name.
        guard case let .project(own) = app.page(.project("onboarding")) else { return #expect(Bool(false)) }
        #expect("\(own.within?.title ?? "") \(own.name)" == path)
        // Under its parent in a tree its own name is enough: the row above says where it is.
        #expect(list.lines.first { $0.id == "onboarding" }?.name == "Onboarding flow")
    }
}

// MARK: A task

@Suite("A task's page", .timeLimit(.minutes(10)))
struct TaskPageTests {
    private func when(_ id: String, _ clock: String = "11:30", edit: (inout TodayApp.State) -> Void = { _ in }) throws -> Door {
        try #require(try task(id, clock, edit: edit).card.doors.first { $0.id == "when" })
    }

    @Test func whenOffersRealDatesAndShowsTodayOnlyForATaskThatIsOnToday() async throws {
        // Thursday 19 November: every day after today is said with its date.
        let vendor = try when("p-vendor")
        #expect(
            vendor.options.rows.map(\.name) == [
                "Today", "The 16:30 gap", "The 18:15 gap", "The 20:30 gap", "Tonight, after 21:30", "Tomorrow, Fri 20 Nov", "Mon 23 Nov",
            ])
        #expect(
            vendor.options.rows.map(\.id) == [
                "today", "gap:20261119T163000Z", "gap:20261119T181500Z", "gap:20261119T203000Z", "tonight", "tomorrow", "nextweek",
            ])
        // On today's plan: "Today" is its choice.
        #expect(vendor.value == "Today" && vendor.options.selected?.id == "today")
        // On no day: nothing is chosen, and the line says so in place of "Today".
        let rollout = try when("t-rollout")
        #expect(rollout.options.selected == nil && rollout.value == "No day yet")
        // Due on a day ahead, it is still on no day: when it is due is its page's own line, as a date, and is said once.
        let due: (inout TodayApp.State) -> Void = { put(&$0, TodayKinds.task, "t-rollout", ["dueDay": "2026-11-27"]) }
        #expect(try when("t-rollout", edit: due).value == "No day yet")
        #expect(try task("t-rollout", edit: due).line == "Due Fri 27 Nov")
        // Moved to one of the days offered: that option. Moved to another: the day itself, as a date with its time.
        #expect(try when("t-rollout") { put(&$0, TodayKinds.task, "t-rollout", ["notBefore": "2026-11-20T00:00:00Z"]) }.value == "Tomorrow, Fri 20 Nov")
        let offsite = try when("t-offsite")
        #expect(offsite.value == "Wed 25 Nov 09:00" && offsite.options.selected?.id == "other" && offsite.options.rows.count == 8)
        // Early in the week the Friday of it is offered, by its date.
        var day = Day(now: TodayFixtures.at("11:30", day: -3), calendar: TodayFixtures.calendar)
        day.discovery = TodayFixtures.discovery
        #expect(DayEngine(day).whenOptions.map(\.name) == ["Today", "Tonight, 20:00", "Tomorrow, Tue 17 Nov", "Fri 20 Nov", "Mon 23 Nov"])
        // In another year the date says its year.
        var newYear = Day(now: TodayFixtures.at("11:30", day: 42), calendar: TodayFixtures.calendar)
        newYear.discovery = TodayFixtures.discovery
        #expect(DayEngine(newYear).whenOptions.suffix(2).map(\.name) == ["Tomorrow, Fri 1 Jan 2027", "Mon 4 Jan 2027"])

        // Choosing "Today" for a task that is on no day puts it on today, and then it is its choice.
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        await harness.send(.setWhen(task: "t-rollout", option: "today"))
        #expect(entries(harness).map(\.properties) == [["notBefore": "2026-11-19T00:00:00Z"]])
        let placed = try when("t-rollout") { put(&$0, TodayKinds.task, "t-rollout", ["notBefore": "2026-11-19T00:00:00Z"]) }
        #expect(placed.value == "Today" && placed.options.selected?.id == "today")
        // Moving it later counts as putting it off; moving it back to today does not.
        harness.clearTrace()
        await harness.send(.setWhen(task: "p-vendor", option: "tomorrow"))
        await harness.send(.setWhen(task: "p-vendor", option: "today"))
        #expect(entries(harness).map(\.properties) == [["notBefore": "2026-11-20T00:00:00Z", "deferrals": 1], ["notBefore": "2026-11-19T00:00:00Z"]])
        // Something unfinished left where it is has no day written: what held it back is cleared, as before.
        harness.clearTrace()
        await harness.send(.moveTo(task: "p-vendor", option: "today"))
        #expect(entries(harness).map(\.properties) == [["notBefore": .null]])
    }

    @Test func everyTaskOfAListEndsItsLineWithItsTick() throws {
        // On a project's page, and on a person's: a tick on each, as a row of the day has.
        let security = try project("security")
        #expect(security.tasks.allSatisfy { $0.tick != nil })
        guard case let .person(tomas) = present("11:30").page(.person(TodayFixtures.person("tomas"))) else { return #expect(Bool(false)) }
        #expect(tomas.tasks.map(\.id) == ["t-budget", "t-offsite", "p-tomas"] && tomas.tasks.allSatisfy { $0.tick?.command == .done($0.id) })
        // A line that only names a task has none: what a suggestion repeats, what a meeting holds.
        guard case let .suggested(page) = present("08:30").page(.suggested) else { return #expect(Bool(false)) }
        #expect(page.items.first { $0.id == "o-farid" }?.evidence?.task?.tick == nil)
        guard case let .meeting(meeting) = present("11:30").page(.meeting("tomas")) else { return #expect(Bool(false)) }
        #expect(!meeting.card.between.isEmpty && meeting.card.between.allSatisfy { $0.tick == nil })
        // A tick finishes as every tick does: it waits where it can be taken back.
        #expect(security.tasks.first?.tick?.command?.finishing == "task:t-vigil")
    }
}

// MARK: The scenes

@Suite("The pages' scenes", .timeLimit(.minutes(10)))
struct PageScenesTests {
    @Test func everySceneEncodesAndEveryRouteItNamesIsAPage() throws {
        #expect(TodayFixtures.pages.count == 10 && Set(TodayFixtures.pages.map(\.name)).count == 10)
        #expect(Set(TodayFixtures.pages.map(\.name)).isDisjoint(with: TodayFixtures.all.map(\.name)))
        for fixture in TodayFixtures.pages {
            _ = try JSONEncoder().encode(fixture.app)
            for route in fixture.routes {
                if case .missing = fixture.app.page(route) { #expect(Bool(false), "\(fixture.name) \(route)") }
            }
        }
    }

    @Test func everyChoiceOfThePagesIsOneRoundListWithAtMostOneChosen() throws {
        for fixture in TodayFixtures.pages + TodayFixtures.all {
            for route in fixture.routes + [.projects, .suggested] {
                var doors: [Door] = []
                switch fixture.app.page(route) {
                case let .suggested(page): doors = [page.filter].compactMap { $0 }
                case let .projects(page): doors = [page.filter]
                case let .project(page): doors = [page.filter].compactMap { $0 }
                default: break
                }
                for door in doors {
                    #expect(door.options.mark == .round && door.options.rows.filter(\.selected).count == 1, "\(fixture.name) \(route)")
                    #expect(door.value == door.options.selected?.name && door.options.rows.allSatisfy { $0.count != nil })
                }
            }
        }
    }

    @Test func nothingOnThePagesJoinsFactsWithAMiddotOrNamesADayFromToday() throws {
        var words: [String] = []
        func collect(_ value: Any) {
            if let text = value as? String {
                words.append(text)
                return
            }
            for child in Mirror(reflecting: value).children { collect(child.value) }
        }
        for fixture in TodayFixtures.pages {
            for route in fixture.routes {
                switch fixture.app.page(route) {
                case let .suggested(page):
                    collect(page.groups.map { [$0.title, $0.count ?? "", $0.take?.title ?? ""] })
                    collect(page.items.map { [$0.asked ?? "", $0.advised ?? "", $0.chosen ?? ""] })
                    collect([page.save.line ?? "", page.save.save.title])
                case let .projects(page): collect(page.lines.map { [$0.name, $0.line ?? "", $0.pressing ?? ""] })
                case let .project(page):
                    collect([
                        page.within?.title ?? "", page.more ?? "", page.suggested?.title ?? "", page.inside ?? "", page.happened ?? "", page.brief?.more ?? "",
                    ])
                    collect((page.tasks + page.rest).map { $0.line ?? "" })
                    collect(page.timeline.map { [$0.day ?? "", $0.time] })
                default: break
                }
            }
        }
        #expect(words.count > 500)
        for word in words {
            #expect(!word.contains("\u{B7}"), "\(word)")
            for day in ["yesterday", "tomorrow", "Yesterday", "Overnight"] { #expect(!word.contains(day), "\(word)") }
        }
    }
}
