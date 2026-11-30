import Foundation
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateScreens
import SubstrateTesting
import Testing

@testable import TasksCore

/// Steps under tasks and lists inside lists, as the app draws and writes
/// them (apps/tasks/contract/README.md, "Nesting"); the readings and the
/// writes every platform shares are the contract's cases.
@Suite("Steps and lists inside lists", .timeLimit(.minutes(10)))
struct NestingTests {
    func loaded(_ records: [Record], selection: ListSelection? = .inbox) async throws -> (Rig, ControllerHarness<TasksApp>) {
        let rig = try Rig()
        let harness = rig.harness(performsEffects: false)
        await harness.deliver(.records(.loaded(records, cursor: nil, queue: [])))
        await harness.deliver(.settingsRead(SettingsValues(), usage: []))
        await harness.deliver(.permission(.on))
        await harness.deliver(.shown(selection))
        harness.clearTrace()
        return (rig, harness)
    }

    func writes(_ harness: ControllerHarness<TasksApp>) -> [LocalWrite] {
        harness.effects.compactMap { effect -> LocalWrite? in
            if case let .records(.enqueue(write)) = effect { return write }
            return nil
        }
    }

    func enqueued(_ harness: ControllerHarness<TasksApp>) -> [OutboxEntry] { writes(harness).flatMap(\.entries) }

    func l(_ id: String) -> String { ListSelection.list(id).listPath }

    /// A trip planned in Home: three steps, one of them done and one with a
    /// step of its own, beside a task of its own.
    static var trip: [Record] {
        [
            listRecord("home", "Home", position: "1"), listRecord("work", "Work", position: "2"),
            taskRecord("trip", "Plan the trip", list: "home", position: "1"),
            taskRecord("flights", "Book flights", list: "home", position: "1", parent: "trip"),
            taskRecord("compare", "Compare prices", list: "home", position: "1", parent: "flights"),
            taskRecord("hotel", "Book the hotel", list: "home", position: "2", status: "done", parent: "trip"),
            taskRecord("pack", "Pack", list: "home", position: "3", dueDay: "2026-11-03", parent: "trip"),
            taskRecord("plants", "Water the plants", list: "home", position: "2"),
            taskRecord("desk", "Clear the desk", list: "work", position: "3"),
        ]
    }

    @Test func aListDrawsStepsUnderTheirTaskAndHidesThemWhereTheOwnerSaysSo() async throws {
        let (_, harness) = try await loaded(Self.trip, selection: .list("home"))
        var rows = try #require(await harness.presentation.list?.open.rows)
        #expect(rows.map(\.title) == ["Plan the trip", "Book flights", "Compare prices", "Pack", "Water the plants"])
        #expect(rows.map(\.depth) == [0, 1, 2, 1, 0])
        #expect(rows.map(\.indent) == [0, 1, 2, 1, 0])
        #expect(rows.map(\.expanded) == [true, true, nil, nil, nil])
        #expect(rows.map(\.disclosure) == ["Hide steps", "Hide steps", nil, nil, nil])
        #expect(rows.map(\.disclosureState) == ["Expanded", "Expanded", nil, nil, nil])
        // How far each task's steps are, shown or hidden.
        #expect(rows.map(\.steps) == ["1 of 3", "0 of 1", nil, nil, nil])
        #expect(rows.allSatisfy { $0.context == nil })
        // A new step anywhere; Indent where a sibling is drawn above, and
        // Outdent where it is a step.
        #expect(
            rows.map { $0.stepActions.map(\.action) } == [
                [.addStep], [.addStep, .outdent], [.addStep, .outdent], [.addStep, .indent, .outdent], [.addStep, .indent],
            ])
        #expect(rows.first?.stepActions.map(\.title) == ["Add Step"])
        #expect(rows[3].stepActions.map(\.title) == ["Add Step", "Indent Task", "Outdent Task"])

        await harness.send(.setExpanded(t("trip"), false))
        #expect(harness.effects.contains(.saveCollapsed([t("trip")])))
        rows = try #require(await harness.presentation.list?.open.rows)
        #expect(rows.map(\.title) == ["Plan the trip", "Water the plants"])
        #expect(rows[0].expanded == false)
        #expect(rows[0].disclosure == "Show steps")
        // Hidden, its steps say how far they are: one of three, the
        // suggestion under it aside.
        #expect(rows[0].steps == "1 of 3")
        #expect(rows[0].spoken == "Plan the trip, 1 of 3 steps done")
        await harness.send(.setExpanded(t("trip"), false))
        #expect(harness.effects.filter { if case .saveCollapsed = $0 { true } else { false } }.count == 1)
        await harness.send(.setExpanded(t("trip"), true))
        #expect(await harness.presentation.list?.open.rows.count == 5)

        // The done step is drawn on its own in Done, its task named.
        await harness.send(.settings(.toggle(row: .app(TasksSettings.showCompleted), on: true)))
        let closed = try #require(await harness.presentation.list?.closed.rows)
        #expect(closed.map(\.title) == ["Book the hotel"])
        #expect(closed[0].context == "in Plan the trip")
        #expect(closed[0].depth == 0)
        #expect(closed[0].stepActions.isEmpty)
    }

    @Test func aDeepTreeIsIndentedNoDeeperThanThreeSteps() async throws {
        let records =
            [listRecord("home", "Home")]
            + (0 ..< 7).map { depth in
                taskRecord("d\(depth)", "Depth \(depth)", list: "home", position: "1", parent: depth == 0 ? nil : "d\(depth - 1)")
            }
        let (_, harness) = try await loaded(records, selection: .list("home"))
        let rows = try #require(await harness.presentation.list?.open.rows)
        #expect(rows.map(\.depth) == [0, 1, 2, 3, 4, 5, 6])
        #expect(rows.map(\.indent) == [0, 1, 2, 3, 3, 3, 3])
    }

    @Test func aStepIsNamedWithItsTaskWhereTheColumnIsNoList() async throws {
        let (_, harness) = try await loaded(Self.trip, selection: .needsYou)
        let row = try #require(await harness.presentation.list?.open.rows.first { $0.title == "Pack" })
        #expect(row.depth == 0)
        #expect(row.expanded == nil)
        #expect(row.context == "in Plan the trip")
        #expect(row.listName == "Home")
        #expect(row.stepActions.map(\.action) == [.addStep])
        #expect(row.spoken.hasSuffix(", in Home, in Plan the trip"))
    }

    @Test func closingATaskClosesItsOpenStepsInOneWriteUnderOneUndo() async throws {
        let (_, harness) = try await loaded(Self.trip, selection: .list("home"))
        await harness.send(.complete(t("trip")))
        await harness.send(.undo(t("trip")))
        #expect(enqueued(harness).isEmpty)
        await harness.send(.complete(t("trip")))
        let write = try #require(await harness.state.pending[t("trip")]?.write)
        #expect(enqueued(harness).isEmpty)
        await harness.deliver(.records(.wrote(write)))
        let entries = enqueued(harness)
        // The task, then each open step depth first; the done one is left.
        #expect(entries.map(\.recordID) == ["trip", "flights", "compare", "pack"])
        #expect(entries.allSatisfy { $0.properties == ["status": "done"] && $0.baseVersion == 1 })
        #expect(writes(harness).count == 1)
        // Reopening it reopens none of them.
        await harness.deliver(.records(.changed(t("trip"), taskRecord("trip", "Plan the trip", list: "home", status: "done", version: 2))))
        await harness.send(.reopen(t("trip")))
        #expect(enqueued(harness).last?.recordID == "trip")
        #expect(enqueued(harness).count == 5)
    }

    @Test func addStepOpensTheEditorUnderTheTaskInItsList() async throws {
        let (_, harness) = try await loaded(Self.trip, selection: .list("home"))
        await harness.send(.addStep(t("trip")))
        let (key, editor) = try #require(await harness.presentation.editors.first)
        #expect(editor.title == "New Task")
        #expect(editor.list?.selected == l("home"))
        let parent = try #require(editor.parent)
        #expect(parent.label == "Parent")
        #expect(parent.selected == t("trip"))
        // The open tasks of the list, each named with what it is a step of.
        #expect(
            parent.options.map(\.title) == [
                "None", "Plan the trip", "Plan the trip › Book flights", "Plan the trip › Book flights › Compare prices", "Plan the trip › Pack",
                "Water the plants",
            ])
        try await harness.runtime.send(TaskEditor.Command.setName("Renew the passport"), to: [key])
        try await harness.runtime.send(TaskEditor.Command.save, to: [key])
        let entry = try #require(enqueued(harness).last)
        #expect(entry.method == .put)
        #expect(entry.properties == ["name": "Renew the passport", "list": .string(l("home")), "parent": .string(t("trip")), "position": "4"])
        // A step of a done task is offered no step of its own.
        await harness.send(.addStep(t("hotel")))
        #expect(await harness.presentation.editors.count == 1)
    }

    @Test func theEditorsParentIsNeverTheTaskOrAStepUnderItAndAnotherListLeavesIt() async throws {
        let (_, harness) = try await loaded(Self.trip, selection: .list("home"))
        await harness.send(.edit(t("flights")))
        let (key, editor) = try #require(await harness.presentation.editors.first)
        #expect(editor.parent?.selected == t("trip"))
        #expect(editor.parent?.options.map(\.title) == ["None", "Plan the trip", "Plan the trip › Pack", "Water the plants"])
        #expect(editor.labels[.parent] == "Parent")
        // Moved to another list, it is a task of its own there.
        try await harness.runtime.send(TaskEditor.Command.setList(l("work")), to: [key])
        let moved = try #require(await harness.presentation.editors[key])
        #expect(moved.parent?.selected == "")
        #expect(moved.parent?.options.map(\.title) == ["None", "Clear the desk"])
        try await harness.runtime.send(TaskEditor.Command.save, to: [key])
        let entries = enqueued(harness)
        #expect(entries.map(\.recordID) == ["flights", "compare"])
        #expect(entries[0].properties == ["list": .string(l("work")), "parent": .null, "position": "4"])
        #expect(entries[0].baseVersion == 1)
        #expect(entries[1].properties == ["list": .string(l("work"))])
    }

    @Test func aStepsPageNamesItsTaskAndOffersAStepAndAWayOut() async throws {
        let (_, harness) = try await loaded(Self.trip, selection: .list("home"))
        await harness.send(.open(task: t("compare")))
        let detail = try #require(await harness.presentation.detail)
        let parent = try #require(detail.fields.first { $0.field == .parent })
        #expect(parent.label == "Parent")
        #expect(parent.value == "Plan the trip › Book flights")
        #expect(parent.choice == nil)
        #expect(detail.stepActions.map(\.title) == ["Add Step", "Outdent Task"])
    }

    @Test func movingATaskTakesItsStepsAlong() async throws {
        let (_, harness) = try await loaded(Self.trip, selection: .list("home"))
        await harness.send(.move(t("trip"), toList: "work"))
        let entries = enqueued(harness)
        #expect(entries.map(\.recordID) == ["trip", "flights", "compare", "hotel", "pack"])
        #expect(entries[0].properties == ["list": .string(l("work")), "position": "4"])
        #expect(entries.dropFirst().allSatisfy { $0.properties == ["list": .string(l("work"))] })
        #expect(writes(harness).count == 1)
        await harness.send(.show(.list("work")))
        #expect(
            await harness.presentation.list?.open.rows.map(\.title) == ["Clear the desk", "Plan the trip", "Book flights", "Compare prices", "Pack"])
    }

    @Test func indentMakesATaskAStepOfTheOneAboveAndOutdentPutsItAfterItsTask() async throws {
        let (_, harness) = try await loaded(Self.trip, selection: .list("home"))
        await harness.send(.indent(t("trip")))
        await harness.send(.outdent(t("trip")))
        #expect(enqueued(harness).isEmpty)
        // Out of Plan the trip, right after it, before Water the plants.
        await harness.send(.outdent(t("pack")))
        let out = try #require(enqueued(harness).last)
        #expect(out.recordID == "pack")
        #expect(out.properties == ["parent": .null, "position": "1.5"])
        // Drawn under Pack now, Water the plants becomes its step.
        await harness.send(.indent(t("plants")))
        #expect(enqueued(harness).last?.properties == ["parent": .string(t("pack")), "position": "1"])
        #expect(await harness.presentation.list?.open.rows.map(\.depth) == [0, 1, 2, 0, 1])
    }

    @Test func aDraggedStepMovesAmongItsSiblingsAlone() async throws {
        let (_, harness) = try await loaded(Self.trip, selection: .list("home"))
        // Dropped second among the rows drawn, it goes before Book flights,
        // under the same task.
        await harness.send(.reorderTask(t("pack"), to: 1))
        let entry = try #require(enqueued(harness).last)
        #expect(entry.recordID == "pack")
        #expect(entry.properties == ["position": "0"])
        #expect(
            await harness.presentation.list?.open.rows.map(\.title) == ["Plan the trip", "Pack", "Book flights", "Compare prices", "Water the plants"])
    }

    /// Work holds Launch, which holds tasks, and Archive, which holds none;
    /// Home holds tasks of its own.
    static var lists: [Record] {
        [
            listRecord("work", "Work", position: "1"), listRecord("launch", "Launch", position: "1", parent: "work"),
            listRecord("archive", "Archive", position: "2", parent: "work"), listRecord("home", "Home", position: "2"),
            taskRecord("brief", "Write the brief", list: "launch"), taskRecord("sink", "Fix the sink", list: "home"),
        ]
    }

    @Test func theSidebarDrawsListsInsideListsAndNamesOneOnItsOwnByItsPath() async throws {
        let (_, harness) = try await loaded(Self.lists, selection: nil)
        var section = try #require(await harness.presentation.sidebar.sections.first)
        // Archive holds nothing open and stays under Work all the same: a
        // list inside another is drawn in its tree, and nowhere else.
        #expect(section.rows.map(\.title) == ["Work", "Launch", "Archive", "Home"])
        #expect(section.rows.map(\.depth) == [0, 1, 1, 0])
        #expect(section.rows.map(\.open) == [0, 1, 0, 1])
        #expect(section.rows.map(\.expanded) == [true, nil, nil, nil])
        #expect(section.rows[0].disclosure == "Hide lists inside")
        #expect(section.rows.map(\.disclosureState) == ["Expanded", nil, nil, nil])
        #expect(section.rows.map(\.listID) == ["work", "launch", "archive", "home"])
        #expect(section.rows[0].insideNote == "It goes inside “Work”.")
        // A row titled with where it sits keeps its own name for a rename.
        let archive = try #require(section.searchable.first { $0.listID == "archive" })
        #expect([archive.title, archive.name] == ["Work › Archive", "Archive"])
        let naming = await harness.presentation.sidebar.naming
        #expect(
            [naming.newTitle, naming.renameTitle, naming.field, naming.message, naming.add, naming.rename, naming.cancel] == [
                "New List", "Rename List", "Name", "A task list's name, such as Groceries or Home.", "Add", "Rename", "Cancel",
            ])
        #expect(section.rows.map(\.parent) == [nil, l("work"), l("work"), nil])
        #expect(section.rows.allSatisfy { $0.newListInside == "New List Inside…" })
        #expect(section.quiet.isEmpty)
        #expect(section.more == nil)
        #expect(section.searchable.map(\.title) == ["Work", "Work › Launch", "Work › Archive", "Home"])

        await harness.send(.setExpanded(l("work"), false))
        section = try #require(await harness.presentation.sidebar.sections.first)
        #expect(section.rows.map(\.title) == ["Work", "Home"])
        #expect(section.rows[0].disclosure == "Show lists inside")
        #expect(section.rows[0].disclosureState == "Collapsed")
        // Search finds what is hidden.
        #expect(section.searchable.count == 4)

        await harness.send(.pin(l("launch")))
        #expect(await harness.presentation.sidebar.pinned.map(\.title) == ["Work › Launch"])
    }

    @Test func aListWithNothingOpenAnywhereInsideWaitsBehindMoreAsItsOwnTree() async throws {
        let records =
            Self.lists + [
                listRecord("old", "Old", position: "3"), listRecord("older", "Older", position: "1", parent: "old"),
            ]
        let (_, harness) = try await loaded(records, selection: nil)
        var section = try #require(await harness.presentation.sidebar.sections.first)
        #expect(section.rows.map(\.title) == ["Work", "Launch", "Archive", "Home"])
        #expect(section.quiet.map(\.title) == ["Old", "Older"])
        #expect(section.quiet.map(\.depth) == [0, 1])
        #expect(section.quiet.map(\.expanded) == [true, nil])
        #expect(section.more == "2 more with nothing open")

        await harness.send(.setExpanded(l("old"), false))
        section = try #require(await harness.presentation.sidebar.sections.first)
        #expect(section.quiet.map(\.title) == ["Old"])
        #expect(section.more == "2 more with nothing open")
    }

    @Test func aGroupSaysItsStatusOnlyWhereItIsNotOpen() {
        let active = TaskGroup(recordID: "a", name: "A", status: "Active", standing: .open)
        let held = TaskGroup(recordID: "h", name: "H", status: "On hold", standing: .proposed)
        let shipped = TaskGroup(recordID: "s", name: "S", status: "Shipped", standing: .done)
        #expect([active, held, shipped].map(TasksPresenter.shownStatus) == [nil, "On hold", "Shipped"])
    }

    @Test func aListsPageSaysWhereItSitsAndWhereItCanMove() async throws {
        let (_, harness) = try await loaded(Self.lists, selection: .list("launch"))
        await harness.send(.open(task: t("brief")))
        #expect(await harness.presentation.detail?.fields.first { $0.field == .list }?.value == "Work › Launch")
        let list = try #require(await harness.presentation.list)
        #expect(list.context == "in Work")
        #expect(list.newListInside == "New List Inside…")
        #expect(list.insideNote == "It goes inside “Launch”.")
        let inside = try #require(list.inside)
        #expect(inside.label == "Inside")
        // Each by its record's id, as moveList names a list.
        #expect(inside.selected == "work")
        #expect(inside.options.map(\.id) == ["", "work", "archive", "home"])
        #expect(inside.options.map(\.title) == ["Top Level", "Work", "Work › Archive", "Home"])

        await harness.send(.moveList("work", under: "launch"))
        #expect(enqueued(harness).isEmpty)
        // Among the lists inside Work alone.
        await harness.send(.reorderList("archive", to: 0))
        #expect(enqueued(harness).last?.recordID == "archive")
        #expect(enqueued(harness).last?.properties == ["position": "0"])
        await harness.send(.moveList("archive", under: "home"))
        #expect(enqueued(harness).last?.properties == ["parent": .string(l("home")), "position": "1"])
    }

    @Test func aNewListInsideAListGoesUnderItAndShowsIt() async throws {
        let (_, harness) = try await loaded(Self.lists, selection: nil)
        await harness.send(.setExpanded(l("work"), false))
        await harness.send(.createListInside("work", name: "Q3"))
        let entry = try #require(enqueued(harness).last)
        #expect(entry.method == .put)
        #expect(entry.properties == ["name": "Q3", "position": "3", "parent": .string(l("work"))])
        let state = await harness.state
        #expect(!state.collapsed.contains(l("work")))
        #expect(state.selection == .group(l(entry.recordID)))
    }

    @Test func deletingAListMovesTheListsInsideItUpFirst() async throws {
        let (_, harness) = try await loaded(Self.lists + [listRecord("week", "Launch week", parent: "launch")], selection: .list("work"))
        await harness.send(.deleteList("launch"))
        #expect(await harness.presentation.confirmation?.message == "Its 1 task is deleted with it. Its 1 list moves up to “Work”.")
        await harness.send(.dismissConfirmation)
        await harness.send(.deleteList("work"))
        #expect(await harness.presentation.confirmation?.message == "The list has no tasks. Its 2 lists move to the top level.")
        await harness.send(.confirm)
        // In the list's batch: the first move replaces what waits for the
        // list, the other move and the delete follow, which the outbox
        // holds back behind a refused move.
        let made = writes(harness)
        #expect(made.count == 2)
        #expect(made[0].replacing == l("work"))
        #expect(made[0].entries.map(\.recordID) == ["launch"])
        #expect(made[1].replacing == nil)
        let entries = made.flatMap(\.entries)
        #expect(entries.map(\.recordID) == ["launch", "archive", "work"])
        #expect(entries.map(\.method) == [.patch, .patch, .delete])
        #expect(entries.prefix(2).allSatisfy { $0.properties == ["parent": .null] })
        #expect(entries.allSatisfy { $0.batch == l("work") })
    }

    @Test func aListsDeleteReplacesAnEditOfItStillWaiting() async throws {
        let rig = try Rig()
        let (_, harness) = try await loaded(Self.lists, selection: .list("work"))
        await harness.send(.renameList("work", to: "Office"))
        let rename = try #require(writes(harness).first)
        #expect(rename.entries.first?.batch == l("work"))
        await harness.send(.deleteList("work"))
        await harness.send(.confirm)
        // Laid over on the device, the rename is gone and the delete stands.
        #expect(await harness.state.linked.queue.map(\.method) == [.patch, .patch, .delete])
        #expect(await harness.state.linked.queue.map(\.recordID) == ["launch", "archive", "work"])
        // In the outbox, the rename is dropped before anything is sent.
        try await rig.outbox.enqueue(rename.entries)
        try await enqueue(writes(harness).dropFirst(), into: rig.outbox)
        #expect(await rig.outbox.entries.map(\.recordID) == ["launch", "archive", "work"])
    }

    @Test func aListsDeleteWaitsWhileAListInsideItHoldsARefusedChange() async throws {
        let (_, harness) = try await loaded(Self.lists, selection: .list("work"))
        await harness.send(.renameList("launch", to: "Launch day"))
        let rename = try #require(writes(harness).first)
        var parked = rename.entries
        parked[0].parked = true
        await harness.deliver(.records(.enqueued(Set(parked.map(\.id)), queue: parked, landed: [])))
        await harness.send(.deleteList("work"))
        await harness.send(.confirm)
        // Nothing more is written, and the owner is told why.
        #expect(writes(harness).count == 1)
        let problem = try #require(await harness.presentation.problem)
        #expect(problem.message == "“Work” was not deleted: a change to “Launch” waits on you in Status.")
    }

    /// Writes into an outbox as the link's records hand them over: a
    /// replacing write's first entry replaces its batch.
    func enqueue(_ made: some Sequence<LocalWrite>, into outbox: Outbox) async throws {
        for write in made {
            if let batch = write.replacing, let first = write.entries.first {
                try await outbox.purge(batch: batch, with: first)
            } else {
                try await outbox.enqueue(write.entries)
            }
        }
    }

    @Test func aRefusedMoveOfAListInsideHoldsTheDeleteBack() async throws {
        let rig = try Rig()
        let (_, harness) = try await loaded(Self.lists, selection: .list("work"))
        await harness.send(.deleteList("work"))
        await harness.send(.confirm)
        try await enqueue(writes(harness), into: rig.outbox)
        // The server refuses the first move: nothing after it in the batch
        // is sent, the delete least of all.
        rig.server.on { $0.method == "PATCH" ? (422, #"{"error":{"code":"validation","message":"refused"}}"#) : nil }
        rig.server.on { $0.method == "GET" ? (200, json(listRecord("launch", "Launch", parent: "work"))) : nil }
        _ = await rig.outbox.flush(rig.client)
        #expect(rig.server.sent.filter { $0.method == "PATCH" }.count == 1)
        #expect(!rig.server.sent.contains { $0.method == "DELETE" })
        #expect(await rig.outbox.entries.map(\.method) == [.patch, .patch, .delete])
    }

    @Test func aParentReferenceThatDoesNotCascadeTakesNothingWithIt() throws {
        // The contract's other kinds: a job's `epic` declares no cascade, so
        // deleting a job with steps takes none of them and asks nothing.
        let jobs = try ContractTests.Case("nesting-other-kinds.json").model
        let epic = "ada.example.com/work/job/j1"
        #expect(jobs.children[epic]?.isEmpty == false)
        #expect(jobs.cascade(of: epic).isEmpty)
        #expect(TasksPresenter.confirmation(.deleteTask(path: epic), model: jobs) == nil)
        // The app's own task's does.
        let own = try ContractTests.Case("nesting.json").model
        #expect(own.cascade(of: t("t1")).map(\.recordID).sorted() == ["t2", "t3", "t4", "t5", "t6"])
    }

    @Test func aDeleteCountsWhatTheCascadeReachesByEachRecordsOwnParent() async throws {
        // Two tasks that name each other: the tree draws b under a, yet
        // deleting b takes a with it on the server.
        let (_, harness) = try await loaded(
            [listRecord("home", "Home"), taskRecord("a", "A", list: "home", parent: "b"), taskRecord("b", "B", list: "home", parent: "a")],
            selection: .list("home"))
        #expect(await harness.presentation.list?.open.rows.map(\.depth) == [0, 1])
        await harness.send(.deleteTask(t("b")))
        #expect(await harness.presentation.confirmation?.title == "Delete “B” and its step?")
        await harness.send(.dismissConfirmation)
        await harness.send(.deleteList("home"))
        #expect(await harness.presentation.confirmation?.message == "Its 2 tasks, 2 steps among them, are deleted with it.")
    }

    @Test func aDeletedTasksStepsGoWithItWhileADeletedListsListsStay() async throws {
        let (_, harness) = try await loaded(Self.trip, selection: .list("home"))
        await harness.send(.deleteTask(t("trip")))
        await harness.send(.confirm)
        // The delete waits in the outbox; its steps are not shown as tasks
        // of their own meanwhile.
        #expect(await harness.presentation.list?.open.rows.map(\.title) == ["Water the plants"])
        let model = TasksModel(
            declarations: try TasksPackage.bundled().declarations,
            records: [
                listRecord("work", "Work"), listRecord("launch", "Launch", parent: "work"),
                taskRecord("trip", "Plan the trip", list: "work"), taskRecord("pack", "Pack", list: "work", parent: "trip"),
                taskRecord("bag", "Buy a bag", list: "work", parent: "pack"),
            ].map { record in
                var record = record
                if ["work", "trip"].contains(record.id) { record.deletedAt = "2026-11-03T09:00:00Z" }
                return record
            }, grant: Grants(TasksManifest.scopes), calendar: calendar)
        #expect(model.tasks.isEmpty)
        #expect(model.groups.keys.sorted() == [l("launch")])
        #expect(model.parents[l("launch")] == nil)
    }

    @Test func deletingATaskWithStepsAsksFirstAndWritesOneDelete() async throws {
        let (_, harness) = try await loaded(Self.trip, selection: .list("home"))
        await harness.send(.deleteTask(t("plants")))
        #expect(writes(harness).map { $0.entries.map(\.recordID) } == [["plants"]])
        await harness.send(.open(task: t("trip")))
        await harness.send(.deleteTask(t("trip")))
        #expect(writes(harness).count == 1)
        let asked = try #require(await harness.presentation.confirmation)
        #expect(asked.title == "Delete “Plan the trip” and its 4 steps?")
        #expect(asked.message == "Its 4 steps are deleted with it, wherever they are.")
        #expect(asked.confirm == "Delete Task and 4 Steps")
        #expect(asked.cancel == "Cancel")
        await harness.send(.deleteTask(t("flights")))
        #expect(await harness.presentation.confirmation?.title == "Delete “Book flights” and its step?")
        #expect(await harness.presentation.confirmation?.message == "Its 1 step is deleted with it.")
        await harness.send(.deleteTask(t("trip")))
        await harness.send(.confirm)
        // The server's cascade takes the steps: the app deletes the task alone.
        let made = writes(harness)
        #expect(made.count == 2)
        #expect(made[1].entries.map(\.method) == [.delete])
        #expect(made[1].entries.map(\.recordID) == ["trip"])
        let presented = await harness.presentation
        #expect(presented.confirmation == nil)
        #expect(presented.detail == nil)
    }

    @Test func aListsDeleteCountsEveryTaskItsCascadeReachesWhereverItSits() async throws {
        let visa = taskRecord("visa", "Check the visa", list: "work", position: "9", parent: "trip")
        let (_, harness) = try await loaded(Self.trip + [visa], selection: .list("home"))
        await harness.send(.deleteList("home"))
        let home = try #require(await harness.presentation.confirmation)
        #expect(home.message == "Its 7 tasks, 5 steps among them, are deleted with it.")
        #expect(home.confirm == "Delete List and 7 Tasks")
        await harness.send(.dismissConfirmation)
        // A step drawn in Home whose own list is Work goes with Work.
        await harness.send(.deleteList("work"))
        #expect(await harness.presentation.confirmation?.message == "Its 2 tasks, 1 step among them, are deleted with it.")
    }

    @Test func aParentDeletedWhileTheEditorWasOpenIsNotWritten() async throws {
        let (_, harness) = try await loaded(Self.trip, selection: .list("home"))
        await harness.send(.addStep(t("pack")))
        let (key, _) = try #require(await harness.presentation.editors.first)
        try await harness.runtime.send(TaskEditor.Command.setName("Buy a bag"), to: [key])
        await harness.deliver(.records(.changed(t("pack"), nil)))
        try await harness.runtime.send(TaskEditor.Command.save, to: [key])
        let entry = try #require(enqueued(harness).last)
        #expect(entry.method == .put)
        #expect(entry.properties?["parent"] == nil)
        #expect(entry.properties?["list"] == .string(l("home")))
    }

    @Test func aStepsCreateReachesTheServerAfterItsParents() async throws {
        let rig = try Rig()
        let network = Network()
        rig.server.on { _ in network.online ? nil : (-1, "") }
        rig.server.answer("GET", "/api/v1/records", 200, page([listRecord("home", "Home", position: "1")]))
        rig.server.on { $0.method == "GET" && $0.path == "/api/v1/changes" ? (200, #"{"bookmark":7,"generation":"g1"}"#) : nil }
        rig.server.on { $0.method == "PUT" ? (200, json(taskRecord("x", "X"))) : nil }
        let harness = rig.harness()
        await harness.runtime.linkChanged(signedIn)
        try await harness.until { await $0.state.linked.phase == .following }
        await harness.send(.show(.list("home")))
        // Both made offline: the step of a task the server has not seen.
        network.online = false
        await harness.send(.quickAdd("Plan the trip"))
        let parent = try #require(await harness.presentation.list?.open.rows.first?.id)
        await harness.send(.addStep(parent))
        let (key, _) = try #require(await harness.presentation.editors.first)
        try await harness.runtime.send(TaskEditor.Command.setName("Pack"), to: [key])
        try await harness.runtime.send(TaskEditor.Command.save, to: [key])
        try await harness.until { _ in await rig.outbox.entries.count == 2 }
        let queued = await rig.outbox.entries
        #expect(queued.map(\.method) == [.put, .put])
        #expect(t(queued[0].recordID) == parent)
        #expect(queued[1].properties?["parent"] == .string(parent))
        network.online = true
        _ = await rig.outbox.flush(rig.client)
        try await harness.until { _ in rig.server.sent.filter { $0.method == "PUT" }.count >= 2 }
        let puts = rig.server.sent.filter { $0.method == "PUT" }.map(\.path)
        #expect(Array(puts.prefix(2)) == [path(TasksKinds.task, queued[0].recordID), path(TasksKinds.task, queued[1].recordID)])
    }

    @Test func whatTheOwnerHidIsKeptOnTheDevice() async throws {
        let rig = try Rig()
        let harness = rig.harness()
        await harness.send(.setExpanded(t("trip"), false))
        try await harness.until { _ in (try? rig.folder.read(TasksApp.collapsedFile.name, in: .root)) != nil }
        let again = ControllerHarness(rig.app, clock: rig.clock, environment: rig.environment)
        try await again.until { await $0.state.collapsed == [t("trip")] }
    }

    @Test func theGalleryShowsStepsAndListsInside() throws {
        let fixtures = Dictionary(uniqueKeysWithValues: TasksFixtures.all.map { ($0.name, $0.app) })
        let steps = try #require(fixtures["tasks-steps"]?.list?.open.rows)
        #expect(steps.map(\.title) == ["Plan the trip", "Find a hotel near the old town", "Compare the reviews", "Pack", "Renew the travel insurance"])
        #expect(steps.map(\.depth) == [0, 1, 2, 1, 0])
        let collapsed = try #require(fixtures["tasks-steps-collapsed"]?.list?.open.rows)
        #expect(collapsed.map(\.title) == ["Plan the trip", "Renew the travel insurance"])
        #expect(collapsed[0].steps == "1 of 3")
        #expect(collapsed[0].expanded == false)
        let sidebar = try #require(fixtures["tasks-sidebar"]?.sidebar.sections.first)
        #expect(sidebar.rows.map(\.title) == ["Groceries", "Home", "Trip to Lisbon", "Work", "Product launch", "Hiring", "No list"])
        #expect(sidebar.quiet.isEmpty)
        let folded = try #require(fixtures["tasks-sidebar-collapsed"]?.sidebar.sections.first)
        #expect(folded.rows.map(\.title) == ["Groceries", "Home", "Trip to Lisbon", "Work", "No list"])
        #expect(fixtures["tasks-detail-step"]?.detail?.fields.first { $0.field == .parent }?.value == "Plan the trip")
        #expect(fixtures["tasks-new-step"]?.editors.first?.value.parent?.selected == t("trip"))
        #expect(fixtures["tasks-list-inside"]?.list?.context == "in Work")
        #expect(
            fixtures["tasks-delete-list-inside"]?.confirmation?.message == "The list has no tasks. Its 2 lists move to the top level.")
        #expect(fixtures["tasks-delete-task-steps"]?.confirmation?.title == "Delete “Plan the trip” and its 4 steps?")
    }

    @Test func aLoopIsDrawnOnceFromItsLowestID() throws {
        let tasks = [
            TaskItem(recordID: "b", name: "B", parent: t("a")), TaskItem(recordID: "a", name: "A", parent: t("c")),
            TaskItem(recordID: "c", name: "C", parent: t("b")), TaskItem(recordID: "d", name: "D", parent: t("b")),
        ]
        let model = TasksModel(tasks: Dictionary(uniqueKeysWithValues: tasks.map { ($0.id, $0) }))
        #expect(model.parents == [t("b"): t("a"), t("c"): t("b"), t("d"): t("b")])
        let drawn = model.taskTree(tasks, order: .manual)
        #expect(drawn.map(\.item.recordID) == ["a", "b", "c", "d"])
        #expect(drawn.map(\.depth) == [0, 1, 2, 2])
    }
}
