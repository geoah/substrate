import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateTesting
import Testing

@testable import TodayCore

// A project inside a project and a task's steps (tasks 6), as the invented
// day holds them: Home holds Kitchen renovation (flagged Low) and Garden,
// Kitchen renovation holds Appliances, and Security hardening holds Cluster
// lockdown. The Vigil triage has five steps, one done yesterday, one due
// today and one with a step of its own; the passport renewal has three.

private func present(_ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) -> TodayPresentation {
    TodayFixtures.present(TodayFixtures.state(at: clock, edit: edit), at: clock)
}

private func engine(_ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) -> DayEngine {
    DayEngine(TodayPresenter.day(TodayFixtures.state(at: clock, edit: edit), now: TodayFixtures.at(clock), calendar: TodayFixtures.calendar))
}

private func rows(_ pane: PanePresentation) -> [Row] {
    pane.items.compactMap { if case let .row(row) = $0 { row } else { nil } }
}

/// The priorities, as their page lists them.
private func priorityEntries(_ app: TodayPresentation) -> [PriorityEntry] {
    if case let .priorities(page) = app.page(.priorities) { page.entries } else { [] }
}

/// A task or a list laid into the day, or changed in it.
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
    await harness.deliver(.permission(.on))
    harness.clearTrace()
}

private func entries(_ harness: ControllerHarness<TodayApp>) -> [OutboxEntry] {
    harness.effects.flatMap { effect -> [OutboxEntry] in
        if case let .records(.enqueue(write)) = effect { return write.entries }
        return []
    }
}

/// The writes the root sent to the outbox, each as it was saved.
private func saved(_ harness: ControllerHarness<TodayApp>) -> [LocalWrite] {
    harness.effects.compactMap { effect -> LocalWrite? in
        if case let .records(.enqueue(write)) = effect { return write }
        return nil
    }
}

/// Two tasks of Bastion that name each other as their parent, as two
/// devices' moves crossing leave them: the tree draws `c-two` under `c-one`.
private func ring(_ state: inout TodayApp.State) {
    let list = JSONValue.string("\(TodayKinds.list)/bastion")
    put(&state, TodayKinds.task, "c-one", ["name": "One", "status": "open", "list": list, "parent": .string("\(TodayKinds.task)/c-two")])
    put(&state, TodayKinds.task, "c-two", ["name": "Two", "status": "open", "list": list, "parent": .string("\(TodayKinds.task)/c-one")])
}

@Suite("A record under another of its kind", .timeLimit(.minutes(10)))
struct TreeTests {
    @Test func aTreeKeepsTheOrderItWasGivenAndAMissingParentReadsAsNone() {
        let tree = Tree([("a", nil), ("b", "a"), ("c", "gone"), ("d", "b"), ("e", "a"), ("f", "f")])
        #expect(tree.roots == ["a", "c", "f"], "a parent that is not there, and a record its own parent, read as none")
        #expect(tree.children["a"] == ["b", "e"] && tree.children["b"] == ["d"])
        #expect(tree.ancestors(of: "d") == ["b", "a"] && tree.descendants(of: "a") == ["b", "d", "e"])
        #expect(tree.branch("a").map(\.id) == ["a", "b", "d", "e"] && tree.branch("a").map(\.depth) == [0, 1, 2, 1])
    }

    @Test func aCycleIsBrokenAtItsLowestIdAndEveryRecordStandsOnce() {
        // Two devices' moves crossed: m under k and k under m, and x hangs off the cycle.
        let two = Tree([("m", "k"), ("k", "m"), ("x", "m")])
        #expect(two.roots == ["k"] && two.children["k"] == ["m"] && two.children["m"] == ["x"])
        // Three in a ring, given in another order: the lowest id is still the one at the top.
        let three = Tree([("q", "p"), ("r", "q"), ("p", "r"), ("s", nil)])
        #expect(three.roots == ["p", "s"] && three.descendants(of: "p") == ["q", "r"])
        for tree in [two, three] {
            let drawn = tree.roots.flatMap { tree.branch($0).map(\.id) }
            #expect(drawn.count == Set(drawn).count && Set(drawn).count == tree.parents.count + tree.roots.count)
        }
    }

    @Test func aDeepRecordKeepsTheDeepestIndent() {
        let deep = Nesting(under: ["task:a", "task:b", "task:c", "task:d", "task:e", "task:f"])
        #expect(deep.depth == 6 && deep.indent == Nesting.deepest && Nesting(under: ["task:a"]).indent == 1 && Nesting.none.indent == 0)
        #expect(deep.shown(folded: []) && !deep.shown(folded: ["task:c"]) && deep.shown(folded: ["task:z"]))
    }
}

@Suite("Projects inside projects", .timeLimit(.minutes(10)))
struct ProjectTreeTests {
    @Test func theProjectsPageIsATreeAndEachProjectStandsOnce() throws {
        guard case let .projects(page) = present("11:30", edit: { $0.drafts.filters.projects = .all }).page(.projects) else {
            return #expect(Bool(false))
        }
        // The flagged ones first, in flag order, then the rest by name, each followed by what is inside it. A flag
        // counts wherever in a branch it is: Home, with a flagged project inside it, stands before the rest.
        #expect(
            page.lines.map(\.id) == [
                "euai", "extapi", "lantern", "security", "lockdown", "hiring", "ghorgs", "home", "kitchen", "appliances", "garden", "bastion",
                "northfield", "admin", "tally",
            ])
        let all = page.lines
        #expect(Set(all.map(\.id)).count == all.count)
        let home = try #require(all.first { $0.id == "home" })
        #expect(home.nesting.under.isEmpty)
        #expect(
            home.nesting.disclosure
                == Disclosure(
                    key: "project:home", count: "Two projects inside", show: "Show projects inside", hide: "Hide projects inside", short: "2"))
        // A project at the top keeps its row, and says how many of its tasks are open, or nothing where none is.
        #expect(!home.compact && home.line == "1 open")
        #expect(all.first { $0.id == "northfield" }.map { $0.line == nil && !$0.compact } == true)
        // A flagged project inside one with no flag stands under it, with its stripe: first among its siblings.
        // A project inside another is one compact line: its name and what it holds open, nothing under it.
        let kitchen = try #require(all.first { $0.id == "kitchen" })
        #expect(kitchen.nesting.under == ["project:home"] && kitchen.stripe.flag == .low && kitchen.nesting.disclosure?.short == "1")
        #expect(kitchen.compact && kitchen.line == "1 open" && kitchen.pressing == nil && kitchen.name == "Kitchen renovation")
        let lockdown = try #require(all.first { $0.id == "lockdown" })
        #expect(lockdown.compact && lockdown.line == "1 open")
        let appliances = try #require(all.first { $0.id == "appliances" })
        #expect(appliances.nesting.under == ["project:home", "project:kitchen"] && appliances.nesting.disclosure == nil)
        // Folded, what is inside is not drawn, at any depth.
        let others = Array(page.lines.drop { $0.id != "home" })
        #expect(others.shown(folded: ["project:home"]).map(\.id) == ["home", "bastion", "northfield", "admin", "tally"])
        #expect(others.shown(folded: ["project:kitchen"]).map(\.id) == ["home", "kitchen", "garden", "bastion", "northfield", "admin", "tally"])
    }

    @Test func aClosedProjectIsNotDrawnAndWhatIsInsideItStandsWhereItWould() throws {
        let page = present("11:30") { state in
            state.drafts.filters.projects = .all
            // Home is closed; a project names a parent that is gone; two name each other.
            put(&state, TodayKinds.list, "home", ["status": "done"])
            put(&state, TodayKinds.list, "orphan", ["name": "Orphan", "status": "active", "parent": .string("\(TodayKinds.list)/gone")])
            put(&state, TodayKinds.list, "ring-b", ["name": "Ring B", "status": "active", "parent": .string("\(TodayKinds.list)/ring-a")])
            put(&state, TodayKinds.list, "ring-a", ["name": "Ring A", "status": "active", "parent": .string("\(TodayKinds.list)/ring-b")])
        }.page(.projects)
        guard case let .projects(projects) = page else { return #expect(Bool(false)) }
        // Kitchen renovation, flagged, is at the top now, with what is inside it; Garden is at the top by its name.
        #expect(
            projects.lines.map(\.id) == [
                "euai", "extapi", "lantern", "security", "lockdown", "hiring", "ghorgs", "kitchen", "appliances", "bastion", "garden", "northfield",
                "orphan", "admin", "ring-a", "ring-b", "tally",
            ])
        #expect(projects.lines.first { $0.id == "ring-b" }?.nesting.under == ["project:ring-a"])
        let kitchen = try #require(projects.lines.first { $0.id == "kitchen" })
        // At the top of the list, its name says where it is: the projects it is inside, the closed one too.
        #expect(kitchen.nesting.under == [] && kitchen.name == "Home › Kitchen renovation")
        #expect(projects.lines.first { $0.id == "garden" }?.name == "Home › Garden")
        // The closed project itself is among the closed ones that still hold open work, and opens its page.
        guard case let .projects(closed) = present("11:30", edit: { put(&$0, TodayKinds.list, "home", ["status": "done"]) }).page(.projects) else {
            return #expect(Bool(false))
        }
        #expect(closed.filter.options.rows.last?.name == "Closed with open work" && closed.filter.options.rows.last?.count == "1")
        // Among the priorities it is named by its own name, as every project is there, with where it is under it.
        let entries = priorityEntries(present("11:30") { put(&$0, TodayKinds.list, "home", ["status": "done"]) })
        #expect(entries.first { $0.id == "kitchen" }?.name == "Kitchen renovation" && entries.first { $0.id == "kitchen" }?.path == "In Home")
    }

    @Test func aProjectsPageHoldsTheProjectsInsideItWithTheirOpenTasks() throws {
        guard case let .project(home) = present("11:30").page(.project("home")) else { return #expect(Bool(false)) }
        #expect(home.projects.map(\.id) == ["kitchen", "appliances", "garden"] && home.inside == "2 projects inside")
        // One compact line each, which says how many of its tasks are open where any is.
        #expect(home.projects.allSatisfy { $0.compact && $0.pressing == nil })
        #expect(home.projects.map(\.line) == ["1 open", "1 open", nil])
        #expect(home.projects.map(\.nesting.under) == [[], ["project:kitchen"], []])
        #expect(home.projects.allSatisfy { $0.opens == .project($0.id) })
        guard case let .project(appliances) = present("11:30").page(.project("appliances")) else { return #expect(Bool(false)) }
        #expect(appliances.projects.isEmpty && appliances.inside == nil)
    }

    @Test func aNestedProjectIsNamedWithItsPathWhereItStandsAlone() throws {
        let app = present("11:30") { state in
            // A suggestion on a project inside another, and a task typed today with no project.
            put(
                &state, TodayKinds.task, "p-tiles",
                ["name": "Pick the tiles", "status": "proposed", "list": .string("\(TodayKinds.list)/kitchen"), "priority": "none"])
            put(&state, TodayKinds.task, "m-typed", ["name": "Call the plumber", "status": "open", "priority": "none"])
            state.notes?.added.append("m-typed")
        }
        // Among the priorities its name is its own alone: the path is not said after it there, but under it.
        let kitchen = try #require(priorityEntries(app).first { $0.id == "kitchen" })
        #expect(kitchen.name == "Kitchen renovation" && kitchen.path == "In Home")
        #expect(priorityEntries(app).first { $0.id == "security" }?.path == nil)
        // The suggested tasks' filter names it with its path, and so does its own page, above its name.
        guard case let .suggested(suggested) = app.page(.suggested) else { return #expect(Bool(false)) }
        #expect(suggested.filter?.options.rows.first { $0.id == "kitchen" }?.name == "Home › Kitchen renovation")
        guard case let .project(own) = app.page(.project("appliances")) else { return #expect(Bool(false)) }
        #expect(own.within?.title == "Home › Kitchen renovation ›" && own.within?.opens == .project("kitchen") && own.name == "Appliances")
        guard case let .plan(plan) = app.page(.plan) else { return #expect(Bool(false)) }
        #expect(plan.groups.first { $0.id == "appliances" }?.name == "Home › Kitchen renovation › Appliances")
        // Choosing a task's project: the projects as a tree, each with its path.
        guard case let .task(typed) = app.page(.task("m-typed")) else { return #expect(Bool(false)) }
        let door = try #require(typed.card.doors.first { $0.id == "project" })
        let names: [String] = door.options.rows.map(\.name)
        let home = try #require(names.firstIndex(of: "Home"))
        #expect(Array(names[home ... home + 3]) == ["Home", "Home › Kitchen renovation", "Home › Kitchen renovation › Appliances", "Home › Garden"])
        #expect(names.firstIndex(of: "Security hardening").map { names[$0 + 1] } == "Security hardening › Cluster lockdown")
    }
}

@Suite("A task's steps", .timeLimit(.minutes(10)))
struct StepTests {
    static let vigil = "Triage the Vigil findings and review the four lockdown PRs"

    @Test func aTaskWithStepsSaysHowManyAreDoneAndHoldsThemInOrder() throws {
        let row = try #require(rows(present("11:30").pane).first { $0.id == "task:t-vigil" })
        let steps = try #require(row.steps)
        #expect(steps.disclosure == Disclosure(key: "task:t-vigil", count: "1 of 5 steps", show: "Show steps", hide: "Hide steps"))
        // In their positions, each followed by its own.
        #expect(steps.items.map(\.id) == ["s-sort", "s-pr1", "s-pr2", "s-pr3", "s-pr4", "s-egress"])
        #expect(steps.items.map(\.nesting.depth) == [1, 1, 1, 1, 1, 2])
        #expect(steps.items.last?.nesting.under == ["task:t-vigil", "task:s-pr4"])
        #expect(steps.items.first { $0.id == "s-pr4" }?.nesting.disclosure?.count == "0 of 1 step")
        // Each has its tick: open, it finishes the step with the countdown every tick has; done, it takes that back.
        let sort = steps.items[0]
        // A done step is crossed out, which says enough: no line under it.
        #expect(sort.done && sort.tick.command == .reopen("s-sort") && sort.tick.role == .primary && sort.line == nil)
        let first = steps.items[1]
        #expect(!first.done && first.tick.command == .done("s-pr1") && first.tick.command?.finishing == "task:s-pr1" && first.line == "Due today")
        #expect(first.opens == .task("s-pr1"))
        // Folded, none is drawn; with one step folded, what is under it is not.
        #expect(steps.items.shown(folded: ["task:s-pr4"]).map(\.id) == ["s-sort", "s-pr1", "s-pr2", "s-pr3", "s-pr4"])
        #expect(steps.items.shown(folded: ["task:t-vigil"]).isEmpty)
        // A task with no steps has none to say.
        #expect(rows(present("11:30").pane).first { $0.id == "task:p-vendor" }?.steps == nil)
    }

    @Test func aStepAndItsTaskAreOneRowOfTheDay() throws {
        // The step that is due today and its task both have a reason to be in Next: there is one row, the task's,
        // and it says the stronger of the two reasons, the step's, of the step by its name.
        let day = rows(present("11:30").pane)
        let vigil = try #require(day.first { $0.id == "task:t-vigil" })
        #expect(vigil.title == Self.vigil && vigil.line == "Review lockdown PR 1 is due today" && vigil.context == nil)
        #expect(vigil.project?.name == "Security hardening")
        #expect(!day.contains { $0.id == "task:s-pr1" }, "the same work is not listed twice")
        // The tick is the task's, and the step is still a step of it on its opened row.
        guard case let .tick(tick) = vigil.trailing else { return #expect(Bool(false)) }
        #expect(tick.command == .done("t-vigil") && vigil.steps?.items.contains { $0.id == "s-pr1" && $0.line == "Due today" } == true)
        // A step is planned with its task: the plan does not offer it on its own.
        #expect(!engine("08:30").candidates.contains { $0.id == "s-pr1" })
    }

    @Test func aStepWhoseTaskIsNotInTheDayIsItselfAndSaysItsTaskAfterItsProject() throws {
        // The task was moved to later today, so it is not in Next: its step that is due today is, as itself.
        let alone = rows(present("11:30") { put(&$0, TodayKinds.task, "t-vigil", ["notBefore": "2026-11-19T16:00:00Z"]) }.pane)
        #expect(!alone.contains { $0.id == "task:t-vigil" })
        let row = try #require(alone.first { $0.id == "task:s-pr1" })
        #expect(row.title == "Review lockdown PR 1" && row.line == "Due today")
        // Its task is said after its project, on the project's line, in full: the closed row has no line of its own
        // for it, where it was cut. The opened row's head says it (`context`).
        #expect(row.project?.name == "Security hardening, in \(Self.vigil)" && row.project?.id == "security")
        #expect(row.context == "In \(Self.vigil)")
    }

    @Test func aDroppedOrSuggestedStepIsNotOne() {
        let engine = engine("11:30") { state in
            put(&state, TodayKinds.task, "s-pr2", ["status": "abandoned"])
            put(&state, TodayKinds.task, "s-pr3", ["status": "proposed"])
        }
        let vigil = engine.day.task("t-vigil")!
        #expect(engine.stepsCount(vigil) == "1 of 3 steps" && engine.stepsOf(vigil).map(\.id) == ["s-sort", "s-pr1", "s-pr4"])
    }

    @Test func aStepsCycleIsDrawnOnce() throws {
        guard
            case let .project(page) = present(
                "11:30",
                edit: { state in
                    put(
                        &state, TodayKinds.task, "c-one",
                        ["name": "One", "status": "open", "list": .string("\(TodayKinds.list)/bastion"), "parent": .string("\(TodayKinds.task)/c-two")])
                    put(
                        &state, TodayKinds.task, "c-two",
                        ["name": "Two", "status": "open", "list": .string("\(TodayKinds.list)/bastion"), "parent": .string("\(TodayKinds.task)/c-one")])
                }
            ).page(.project("bastion"))
        else { return #expect(Bool(false)) }
        let lines: [TaskLine] = page.tasks
        let ring: [String] = lines.map(\.id).filter { $0 == "c-one" || $0 == "c-two" }
        #expect(ring == ["c-one", "c-two"])
        #expect(lines.first { $0.id == "c-two" }?.nesting.under == ["task:c-one"])
    }

    @Test func aProjectsPageDrawsEachTaskWithItsStepsUnderIt() throws {
        guard case let .project(security) = present("11:30").page(.project("security")) else { return #expect(Bool(false)) }
        #expect(security.tasks.map(\.id) == ["t-vigil", "s-sort", "s-pr1", "s-pr2", "s-pr3", "s-pr4", "s-egress", "p-ticket", "p-origin"])
        let vigil = try #require(security.tasks.first)
        #expect(vigil.nesting.disclosure?.count == "1 of 5 steps" && vigil.nesting.under.isEmpty)
        // Under its task a step says nothing of it: where it stands says so.
        #expect(security.tasks.allSatisfy { $0.context == nil })
        // A done step is crossed out by its filled tick: no second tick leads its line.
        #expect(security.tasks.first { $0.id == "s-sort" }?.done == true && security.tasks.first { $0.id == "s-egress" }?.nesting.depth == 2)
        // A step says only what dates it or flags it: PR 1 is due today; the done one and the rest say nothing.
        #expect(security.tasks.filter { $0.nesting.depth > 0 }.map(\.line) == [nil, "Due today", nil, nil, nil, nil])
        // Every line ends with its tick, a step's too: open, it finishes it; filled, on one that is done, it takes that back.
        #expect(security.tasks.allSatisfy { $0.tick != nil })
        #expect(security.tasks.first { $0.id == "s-sort" }?.tick?.command == .reopen("s-sort") && vigil.tick?.command == .done("t-vigil"))
        // A task that is on no day says nothing of it: no line only says so.
        guard case let .project(admin) = present("11:30").page(.project("admin")) else { return #expect(Bool(false)) }
        let passport = try #require(admin.tasks.firstIndex { $0.id == "t-passport" })
        #expect(admin.tasks[passport + 1 ... passport + 3].map(\.id) == ["s-photo", "s-oldpassport", "s-appointment"])
        #expect(admin.tasks.allSatisfy { $0.line?.contains("Not today") != true })
        // On its own, a step says its task.
        guard
            case let .person(patrick) = present("11:30", edit: { put(&$0, TodayKinds.task, "s-pr2", ["people": [.string(TodayFixtures.person("patrick"))]]) })
                .page(.person(TodayFixtures.person("patrick")))
        else { return #expect(Bool(false)) }
        #expect(patrick.tasks.map(\.id) == ["t-vigil", "s-pr2"])
        #expect(patrick.tasks.map(\.context) == [nil, "In \(Self.vigil)"] && patrick.tasks.allSatisfy { $0.nesting == .none })
    }

    @Test func aTasksPageListsItsStepsAndAddsOne() throws {
        guard case let .task(page) = present("11:30").page(.task("t-vigil")) else { return #expect(Bool(false)) }
        #expect(page.card.steps?.disclosure.count == "1 of 5 steps" && page.card.stepsLabel == "Steps")
        #expect(page.card.addStep == StepField(task: "t-vigil") && page.card.addStep?.placeholder == "Add a step" && page.within == nil)
        #expect(page.card.addStep?.command("  Check the alerts ") == .addStep(task: "t-vigil", name: "Check the alerts"))
        #expect(page.card.addStep?.command("   ") == nil)
        // A step's page says the task it is a step of, and opens it.
        guard case let .task(egress) = present("11:30").page(.task("s-egress")) else { return #expect(Bool(false)) }
        #expect(egress.within?.title == "In Review lockdown PR 4" && egress.within?.opens == .task("s-pr4"))
        // A task that is done adds none; nor does one where the repository's tasks hold no steps.
        guard case let .task(sort) = present("11:30").page(.task("s-sort")) else { return #expect(Bool(false)) }
        #expect(sort.card.addStep == nil)
        guard
            case let .task(old) = present("11:30", edit: { $0.discovery = TodayCore.Discovery(present: TodayKinds.linkable.sorted(), taskParent: false) })
                .page(.task("t-vigil"))
        else { return #expect(Bool(false)) }
        #expect(old.card.addStep == nil && old.card.steps != nil)
    }

    @Test func aStepFinishedWithItsTaskIsInItsTasksRowOfWhatIsDone() throws {
        let pane = present("11:30") { state in
            for id in ["t-vigil", "s-pr1", "s-pr2", "s-pr3", "s-pr4", "s-egress"] {
                put(&state, TodayKinds.task, id, ["status": "done", "completedAt": .string("2026-11-19T11:20:00Z")])
            }
            // One finished on its own while its task is still open: a row of its own, saying its task.
            put(&state, TodayKinds.task, "s-oldpassport", ["status": "done", "completedAt": .string("2026-11-19T10:00:00Z")])
        }.pane
        guard case let .earlier(earlier) = try #require(pane.items.first { $0.id == "earlier" }) else { return #expect(Bool(false)) }
        let done = earlier.entries.compactMap { entry -> Row? in if case let .row(row) = entry { row } else { nil } }
        #expect(done.contains { $0.id == "task:t-vigil" && $0.steps?.disclosure.count == "5 of 5 steps" })
        #expect(!done.contains { ["task:s-pr1", "task:s-pr2", "task:s-egress"].contains($0.id) })
        #expect(done.first { $0.id == "task:s-oldpassport" }?.context == "In Renew the passport")
    }
}

@Suite("What a step writes", .timeLimit(.minutes(10)))
struct StepWriteTests {
    @Test func aTaskFinishedClosesItsOpenStepsWithItAndOpenedAgainOpensNone() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30") { state in
            // A suggested step is left as it is.
            put(
                &state, TodayKinds.task, "s-maybe",
                [
                    "name": "Maybe a fifth PR", "status": "proposed", "parent": .string("\(TodayKinds.task)/t-vigil"),
                    "list": .string("\(TodayKinds.list)/security"),
                ])
        }
        await harness.send(.done("t-vigil"))
        let written = entries(harness)
        #expect(Set(written.map(\.recordID)) == ["t-vigil", "s-pr1", "s-pr2", "s-pr3", "s-pr4", "s-egress"])
        #expect(written.allSatisfy { $0.properties == ["status": "done"] })
        #expect(Set((await harness.state.notes?.doneAt ?? [:]).keys).isSuperset(of: ["t-vigil", "s-pr1", "s-egress"]))
        harness.clearTrace()
        await harness.send(.reopen("t-vigil"))
        #expect(entries(harness).map(\.recordID) == ["t-vigil"] && entries(harness).first?.properties == ["status": "open"])
    }

    @Test func aStepFinishedAloneWritesOnlyItself() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        await harness.send(.done("s-pr4"))
        #expect(Set(entries(harness).map(\.recordID)) == ["s-pr4", "s-egress"])
        harness.clearTrace()
        await harness.send(.done("s-pr2"))
        #expect(entries(harness).map(\.recordID) == ["s-pr2"])
    }

    @Test func aStepIsATaskUnderItsTaskInItsList() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        await harness.send(.addStep(task: "t-vigil", name: " Check the second alert "))
        let created = try #require(entries(harness).first)
        #expect(entries(harness).count == 1 && created.kind == TodayKinds.task && created.method == .put)
        #expect(created.properties?["name"] == "Check the second alert")
        #expect(created.properties?["parent"] == .string("\(TodayKinds.task)/t-vigil"))
        #expect(created.properties?["list"] == .string("\(TodayKinds.list)/security"))
        // After the steps it has: they stand at 1 to 5.
        #expect(created.properties?["position"] == "6")
        #expect(created.properties?["status"] == nil, "a create never names a state")
        // Words that are only space add nothing; nor does a repository whose tasks hold no steps.
        harness.clearTrace()
        await harness.send(.addStep(task: "t-vigil", name: "   "))
        #expect(entries(harness).isEmpty)
        let old = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(old, "11:30") { $0.discovery = TodayCore.Discovery(present: TodayKinds.linkable.sorted(), taskParent: false) }
        await old.send(.addStep(task: "t-vigil", name: "Check the second alert"))
        #expect(entries(old).isEmpty)
    }

    @Test func aTaskMovedToAnotherProjectTakesItsStepsWithIt() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        await harness.send(.setProject(task: "t-vigil", project: "lockdown"))
        let written = entries(harness)
        #expect(Set(written.map(\.recordID)) == ["t-vigil", "s-sort", "s-pr1", "s-pr2", "s-pr3", "s-pr4", "s-egress"])
        #expect(written.allSatisfy { $0.properties == ["list": .string("\(TodayKinds.list)/lockdown")] })
    }

    @Test func aTaskDroppedOnTheWrapDropsItsOpenSteps() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("22:15"), performsEffects: false)
        await load(harness, "22:15")
        await harness.send(.carry(task: "t-vigil", option: "drop"))
        await harness.send(.saveWrap)
        let written = entries(harness).filter { $0.kind == TodayKinds.task }
        let dropped = written.filter { $0.properties == ["status": "abandoned"] }.map(\.recordID)
        #expect(Set(dropped) == ["t-vigil", "s-pr1", "s-pr2", "s-pr3", "s-pr4", "s-egress"])
        // The step that was on today goes with its task, and is not carried to tomorrow as well.
        #expect(!written.contains { $0.recordID == "s-pr1" && $0.properties?["notBefore"] != nil })
    }

    @Test func aTaskClosedWithItsStepsIsOneWriteInItsBatchTheStepsFirst() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        await harness.send(.done("t-vigil"))
        let writes = saved(harness).filter { $0.entries.contains { $0.kind == TodayKinds.task } }
        #expect(writes.count == 1, "one save: an interruption leaves all of it or none")
        let entries = try #require(writes.first).entries
        #expect(entries.allSatisfy { $0.batch == LocalWrite.batch(TodayKinds.task, "t-vigil") })
        // The deepest first, the task last: a step the server refuses holds the task's close behind it.
        #expect(entries.map(\.recordID) == ["s-pr1", "s-pr2", "s-pr3", "s-egress", "s-pr4", "t-vigil"])
    }

    @Test func aSuggestionAnsweredDoneOrDismissedClosesItsOpenStepsInItsOwnWrite() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
        await load(harness, "08:30") { state in
            put(&state, TodayKinds.task, "s-sync", ["name": "Book a room", "status": "open", "parent": .string("\(TodayKinds.task)/p-kenji")])
        }
        await harness.send(.suggest("p-kenji", .dismiss))
        await harness.send(.saveSuggested(["p-kenji"], words: [:]))
        let write = try #require(saved(harness).first { $0.entries.contains { $0.recordID == "p-kenji" } })
        #expect(write.entries.map(\.recordID) == ["s-sync", "p-kenji"])
        #expect(write.entries.allSatisfy { $0.properties == ["status": "abandoned"] && $0.batch == LocalWrite.batch(TodayKinds.task, "p-kenji") })
    }

    @Test func aTaskMovedToAnotherProjectIsOneWriteWithItsSteps() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        await harness.send(.setProject(task: "t-vigil", project: "lockdown"))
        let writes = saved(harness)
        #expect(writes.count == 1 && writes[0].entries.last?.recordID == "t-vigil" && writes[0].entries.count == 7)
        #expect(writes[0].entries.allSatisfy { $0.batch == LocalWrite.batch(TodayKinds.task, "t-vigil") })
    }

    @Test func whatAWriteReachesFollowsEachTasksOwnParentAroundACycle() async throws {
        // Drawn, `c-two` is under `c-one`; written, either reaches the other.
        let engine = engine("11:30", edit: ring)
        let one = try #require(engine.day.task("c-one"))
        let two = try #require(engine.day.task("c-two"))
        #expect(engine.steps.parents["c-two"] == "c-one" && engine.steps.parents["c-one"] == nil)
        #expect(engine.reached(two).map(\.id) == ["c-one"] && engine.reached(one).map(\.id) == ["c-two"])
        for (closed, other) in [("c-two", "c-one"), ("c-one", "c-two")] {
            let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
            await load(harness, "11:30", edit: ring)
            await harness.send(.done(closed))
            #expect(entries(harness).map(\.recordID) == [other, closed], "closing \(closed)")
            harness.clearTrace()
            await harness.send(.setProject(task: closed, project: "tally"))
            #expect(entries(harness).map(\.recordID) == [other, closed], "moving \(closed)")
        }
    }

    @Test func aStepDroppedWithItsTaskIsWrittenOnce() async throws {
        // On the wrap, the step on today and its task are both dropped: the task's write closes the step, once.
        let wrap = ControllerHarness(TodayFixtures.app, environment: environment("22:15"), performsEffects: false)
        await load(wrap, "22:15")
        await wrap.send(.carry(task: "s-pr1", option: "drop"))
        await wrap.send(.carry(task: "t-vigil", option: "drop"))
        await wrap.send(.saveWrap)
        let dropped = entries(wrap).filter { $0.properties == ["status": "abandoned"] }.map(\.recordID)
        #expect(dropped.sorted() == ["s-egress", "s-pr1", "s-pr2", "s-pr3", "s-pr4", "t-vigil"])
        // On the plan, a task yesterday left and its step, both dropped.
        let plan = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
        await load(plan, "08:30") { state in
            for id in ["s-oldpassport", "t-passport"] { put(&state, TodayKinds.task, id, ["dueDay": "2026-11-18"]) }
        }
        await plan.send(.planLeft("s-oldpassport", option: "drop"))
        await plan.send(.planLeft("t-passport", option: "drop"))
        await plan.send(.planSave)
        let closed = entries(plan).filter { $0.properties == ["status": "abandoned"] }.map(\.recordID)
        #expect(closed.sorted() == ["s-appointment", "s-oldpassport", "t-passport"])
    }

    @Test func whatIsDroppedTogetherIsOneWriteOfItsTopMostTaskInEitherOrder() async throws {
        // The step yesterday left comes before its task, then after it: either way the task's write closes both.
        for stepFirst in [true, false] {
            let plan = ControllerHarness(TodayFixtures.app, environment: environment("08:30"), performsEffects: false)
            await load(plan, "08:30") { state in
                for id in ["s-oldpassport", "t-passport"] { put(&state, TodayKinds.task, id, ["dueDay": "2026-11-18"]) }
                let key = RecordFold.key(TodayKinds.task, "s-oldpassport")
                state.linked.records[key]?.createdAt = stepFirst ? "2026-09-01T09:00:00Z" : "2026-11-19T09:00:00Z"
            }
            let engine = DayEngine(TodayPresenter.day(await plan.state, now: TodayFixtures.at("08:30"), calendar: TodayFixtures.calendar))
            #expect(engine.leftTasks.map(\.id).filter { ["s-oldpassport", "t-passport"].contains($0) }.first == (stepFirst ? "s-oldpassport" : "t-passport"))
            await plan.send(.planLeft("s-oldpassport", option: "drop"))
            await plan.send(.planLeft("t-passport", option: "drop"))
            await plan.send(.planSave)
            let closes = saved(plan).filter { $0.entries.contains { $0.properties == ["status": "abandoned"] } }
            #expect(closes.count == 1, "step first: \(stepFirst)")
            #expect(Set(closes.first?.entries.map(\.recordID) ?? []) == ["s-oldpassport", "s-appointment", "t-passport"])
            #expect(closes.first?.entries.last?.recordID == "t-passport")
            #expect(closes.first?.entries.allSatisfy { $0.batch == LocalWrite.batch(TodayKinds.task, "t-passport") } == true)
        }
        // On the wrap, the step on today and its task dropped, in either order: one write, the task's.
        for stepFirst in [true, false] {
            let wrap = ControllerHarness(TodayFixtures.app, environment: environment("22:15"), performsEffects: false)
            await load(wrap, "22:15") { state in
                let key = RecordFold.key(TodayKinds.task, "s-pr1")
                state.linked.records[key]?.properties["priority"] = stepFirst ? "high" : "none"
            }
            await wrap.send(.carry(task: "s-pr1", option: "drop"))
            await wrap.send(.carry(task: "t-vigil", option: "drop"))
            await wrap.send(.saveWrap)
            let closes = saved(wrap).filter { $0.entries.contains { $0.properties == ["status": "abandoned"] } }
            #expect(closes.count == 1 && closes.first?.entries.last?.recordID == "t-vigil", "step first: \(stepFirst)")
            #expect(closes.first?.entries.contains { $0.recordID == "s-pr1" } == true)
        }
    }

    /// The close goes through a real outbox: a step the server refuses parks,
    /// and the task's close waits behind it; a step's own write parked
    /// earlier holds the close too.
    @Test func aTasksCloseWaitsInTheOutboxBehindARefusedStep() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("11:30"), performsEffects: false)
        await load(harness, "11:30")
        await harness.send(.done("t-vigil"))
        let close = try #require(saved(harness).first)
        func flushed(refusing step: String, first: [OutboxEntry] = []) async throws -> [String] {
            let server = ScriptedServer()
            server.answer(
                "PATCH", "/api/v1/\(TodayKinds.task)/\(step)", 422,
                #"{"error":{"code":"validation","message":"substrate: validation failed","problems":["props.status: not allowed"]}}"#)
            server.on { _ in (200, #"{"id":"x","kind":"k","properties":{},"version":2}"#) }
            var client = SubstrateClient(server: URL(string: "http://localhost:8080")!, token: "substrate_tok_test", transport: server)
            client.pause = { _ in }
            let outbox = Outbox(folder: try RepositoryFolder(root: temporaryFolder("today")))
            if !first.isEmpty {
                try await outbox.enqueue(first)
                _ = await outbox.flush(client)
            }
            try await outbox.enqueue(close.entries)
            _ = await outbox.flush(client)
            return server.methodsAndPaths.filter { $0.hasPrefix("PATCH") }.compactMap { $0.split(separator: "/").last.map(String.init) }
        }
        // The server refuses a step's close: the task's close never goes.
        let refused = try await flushed(refusing: "s-pr3")
        #expect(refused.contains("s-pr3") && !refused.contains("t-vigil"))
        // A step's own rename, refused earlier and parked in its own batch: the close waits behind it, the task's too.
        let rename = OutboxEntry(
            method: .patch, kind: TodayKinds.task, recordID: "s-egress", properties: ["name": "Ask Patrick"],
            batch: LocalWrite.batch(TodayKinds.task, "s-egress"))
        let parked = try await flushed(refusing: "s-egress", first: [rename])
        #expect(parked.filter { $0 == "s-egress" }.count == 1, "only the rename was tried")
        #expect(!parked.contains("t-vigil") && !parked.contains("s-pr4"))
    }

    @Test func howTodayStandsOnEachProjectIsCountedInOnePass() {
        for clock in ["08:30", "11:30"] {
            let engine = engine(clock)
            let standings = engine.standings()
            for list in engine.day.lists {
                let mine = engine.day.tasks.filter { $0.list == list.id }
                let done = mine.filter { $0.status == .done && ($0.completedAt.map(engine.isToday) ?? false) }.count
                let total = engine.todaysTasks.filter { $0.list == list.id }.count + done
                #expect(standings[list.id, default: .init()].total == total && standings[list.id, default: .init()].done == done, "\(list.id) at \(clock)")
            }
        }
    }

    @Test func whatAnEarlierBuildKeptOfTheRepositoryIsAskedAgain() throws {
        let kept = try JSONDecoder().decode(
            TodayCore.Discovery.self,
            from: Data(#"{"present":[],"series":[],"calendars":[],"taskMoves":true,"listPriority":true,"known":[],"at":0}"#.utf8))
        #expect(kept.taskParent == nil && !kept.steps)
        var fresh = kept
        fresh.known = TodayKinds.linkable
        fresh.at = Date()
        #expect(fresh.stale(at: Date()))
        fresh.taskParent = true
        // What a correction can say (today 5) was not looked for either.
        #expect(fresh.stale(at: Date()) && fresh.correctionReason == nil && !fresh.reasons)
        fresh.correctionReason = true
        // Nor whether one can say the owner is waiting on someone (today 8).
        #expect(fresh.stale(at: Date()) && fresh.correctionWaiting == nil)
        fresh.correctionWaiting = false
        // Nor whether the repository holds the device calendar's events.
        #expect(fresh.stale(at: Date()) && fresh.appleEvents == nil)
        fresh.appleEvents = false
        // Nor whether sessions can store an explicit project (`list` ref, today 10).
        #expect(fresh.stale(at: Date()) && fresh.sessionList == nil)
        fresh.sessionList = false
        // Nor whether the optional mneme knowledge-graph relation kind is declared.
        #expect(fresh.stale(at: Date()) && fresh.memoryRelations == nil)
        fresh.memoryRelations = false
        // Nor whether Chief of Staff prep brief or GitHub review function were probed.
        #expect(fresh.stale(at: Date()) && fresh.prepBriefKind == nil)
        fresh.prepBriefKind = ""
        #expect(fresh.stale(at: Date()) && fresh.projectBriefKind == nil)
        fresh.projectBriefKind = ""
        #expect(fresh.stale(at: Date()) && fresh.attachmentKind == nil)
        fresh.attachmentKind = ""
        #expect(fresh.stale(at: Date()) && fresh.playbookKind == nil)
        fresh.playbookKind = ""
        #expect(fresh.stale(at: Date()) && fresh.scheduledActions == nil)
        fresh.scheduledActions = false
        #expect(fresh.stale(at: Date()) && fresh.githubSubmitReview == nil)
        fresh.githubSubmitReview = false
        #expect(fresh.stale(at: Date()) && fresh.t3Start == nil)
        fresh.t3Start = false
        #expect(fresh.stale(at: Date()) && fresh.t3Send == nil)
        fresh.t3Send = false
        #expect(fresh.stale(at: Date()) && fresh.actionFunctions == nil)
        fresh.actionFunctions = [:]
        #expect(fresh.stale(at: Date()) && fresh.investigator == nil)
        fresh.investigator = false
        #expect(fresh.stale(at: Date()) && fresh.sandbox == nil)
        fresh.sandbox = false
        #expect(fresh.stale(at: Date()) && fresh.workspaceTarget == nil)
        fresh.workspaceTarget = ""
        #expect(!fresh.stale(at: Date()) && fresh.steps)
    }
}
