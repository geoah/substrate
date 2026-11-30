import Foundation
import SubstrateCore
import SubstrateDevice
import SubstrateRuntime
import SubstrateScreens

/// The root's presenter: every screen of the app from the state, the
/// editors' presentations, the instant, the locale and the time zone. It
/// writes every word the screens show; the new screens' words are the
/// contract's (apps/tasks/contract/README.md, "Words").
public enum TasksPresenter {
    /// What joins the names of a group and the groups it is inside, or a
    /// task and the tasks it is a step of: "Work › Launch".
    public static let pathSeparator = " › "
    /// The deepest a row is indented: one deeper is drawn at this indent, so
    /// a deep tree still fits a phone.
    public static let maxIndent = 3

    public static func present(_ input: PresenterInput<TasksApp>, app: TasksApp) -> TasksPresentation {
        let state = input.state
        let calendar = input.calendar
        let model = app.model(state, calendar: calendar)
        let today = CivilDay(input.now, in: calendar)
        let words = Words(now: input.now, calendar: calendar, locale: input.locale, model: model, state: state)
        // Monotonic in both parts: a new record, setting or selection, and
        // a new minute (an hour passing makes a timed task late).
        let revision = state.revision + Int(input.now.timeIntervalSince1970 / 60)
        let badge = model.lateOrUrgentCount(now: input.now, today: today)

        let plan = Reminders.plan(
            model, settings: state.settings, permission: state.permission, now: input.now, calendar: calendar,
            locale: input.locale)
        let midnight = today.adding(days: 1, in: calendar).start(in: calendar)
        let nextDue = model.tasks.values.compactMap { $0.isOpen ? $0.due?.instant : nil }.filter { $0 > input.now }.min()
        let open = state.openTask.flatMap { model.tasks[$0] }
        var notices = app.linked.notice(state.linked).map { [$0] } ?? []
        if notices.isEmpty, let line = app.settingsLinked.notice(state.settingsLinked) { notices.append(line) }

        return TasksPresentation(
            menu: TasksMenu.present(selected: state.section, needsYou: badge),
            sidebar: sidebar(state, model: model, words: words, badge: badge),
            list: state.selection.flatMap { $0 == .suggestions ? nil : list($0, state: state, model: model, today: today, words: words, revision: revision) },
            queue: state.selection == .suggestions ? queue(state: state, model: model, words: words, revision: revision) : nil,
            detail: open.flatMap { $0.isSuggestion ? nil : detail($0, state: state, model: model, words: words) },
            suggestion: open.flatMap { $0.isSuggestion ? suggestion($0, state: state, model: model, words: words) : nil },
            choice: state.choice.flatMap { choice($0, model: model) },
            editors: input.children,
            confirmation: state.confirmation.flatMap { confirmation($0, model: model) },
            settings: TasksSettings.sections(
                state.settings, permission: state.permission, scheduled: state.scheduled?.count ?? 0,
                device: app.device, locale: input.locale, collectionsOn: model.enabled.count),
            storage: SettingsPresenter.storage(state.usage ?? [], budget: nil),
            about: AboutPresentation.present(
                appName: TasksApp.appName, version: app.build.version, channel: app.build.channel,
                offered: state.offered, privacyPolicy: app.build.privacyPolicy),
            collections: collections(model),
            collection: state.settingsPage.flatMap { page in
                if case let .collection(kind) = page { model.collection(kind).map { collection($0, model: model) } } else { nil }
            },
            settingsPage: state.settingsPage,
            approval: state.approval.map { approval($0, model: model) },
            notices: notices,
            problem: state.problem.map { ProblemPresentation(title: "A change was not kept", message: $0) }
                ?? state.refusal.map { ProblemPresentation(title: "Can't add a task", message: $0) },
            reminders: plan,
            nextChange: [midnight, nextDue].compactMap { $0 }.min())
    }

    // MARK: The lists column

    static func sidebar(_ state: TasksState, model: TasksModel, words: Words, badge: Int) -> SidebarPresentation {
        let suggestions = model.suggestions.count
        let undated = model.tasks(in: .noDate).count
        let fixed = [
            SidebarRow(
                id: "needs", selection: .needsYou, title: "Needs you", symbol: "needs", open: badge, openWords: openWords(badge),
                pinned: false, actions: []),
            SidebarRow(
                id: "suggestions", selection: .suggestions, title: "Suggestions", symbol: "suggestion", open: suggestions,
                openWords: suggestionWords(suggestions), pinned: false, actions: []),
            SidebarRow(
                id: "nodate", selection: .noDate, title: "No date", symbol: "nodate", open: undated, openWords: openWords(undated),
                pinned: false, actions: []),
        ]
        let pins = Set(model.pins)
        // Every group's open tasks, counted in one pass over the tasks.
        var open: [String: Int] = [:]
        for task in model.tasks.values where task.isOpen {
            if case let .record(path)? = task.group { open[path, default: 0] += 1 }
        }
        let pinned = model.pins.compactMap { model.groups[$0] }.map { group in
            groupRow(group, model: model, open: open[group.id] ?? 0, pinned: true, detailed: true, title: trail(group.id, model: model))
        }
        var sections: [GroupSection] = []
        for kind in groupKinds(model) {
            let collections = model.enabled.filter { $0.group?.kind == kind }
            let groups = model.groups.values.filter { $0.kind == kind }
            // A list inside another stays in its tree, the one place it is
            // drawn by its own name: a top-level group holding open tasks,
            // itself or in any group inside it, is drawn with every group
            // inside it, and the rest wait behind "more", each a tree too.
            let busyRoots = Set(groups.filter { (open[$0.id] ?? 0) > 0 }.map { model.ancestors(of: $0.id).last ?? $0.id })
            let quietGroups = groups.filter { !busyRoots.contains(model.ancestors(of: $0.id).last ?? $0.id) }
            let quietIDs = Set(quietGroups.map(\.id))
            func tree(_ groups: [TaskGroup]) -> [SidebarRow] {
                model.groupTree(groups, of: kind, collapsed: state.collapsed).map { entry in
                    groupRow(
                        entry.item, model: model, open: open[entry.item.id] ?? 0, pinned: pins.contains(entry.item.id), detailed: false,
                        entry: entry)
                }
            }
            var busy = tree(groups.filter { !quietIDs.contains($0.id) })
            let quiet = tree(quietGroups)
            // Search names each group with where it sits.
            let flat = model.groupTree(groups, of: kind).map { entry in
                groupRow(
                    entry.item, model: model, open: open[entry.item.id] ?? 0, pinned: pins.contains(entry.item.id), detailed: false,
                    title: trail(entry.item.id, model: model))
            }
            var loose: [SidebarRow] = []
            for collection in collections {
                let reference = collection.group?.label ?? ""
                let none = model.tasks(in: .ungrouped(collection.kind)).filter(\.isOpen).count
                if none > 0 {
                    loose.append(
                        SidebarRow(
                            id: "none:\(collection.kind)", selection: .ungrouped(collection.kind), title: "No \(reference)",
                            detail: "Tasks with no \(reference)", symbol: "inbox", open: none, openWords: openWords(none),
                            pinned: false, actions: []))
                }
                let missing = model.tasks(in: .missing(collection.kind)).filter(\.isOpen).count
                if missing > 0 {
                    loose.append(
                        SidebarRow(
                            id: "missing:\(collection.kind)", selection: .missing(collection.kind), title: "Missing",
                            detail: "Tasks whose \(reference) is gone or out of reach", symbol: "missing", open: missing,
                            openWords: openWords(missing), pinned: false, actions: []))
                }
            }
            busy += loose
            let declaration = model.declarations[kind]
            let plural = declaration?.pluralLabel ?? kindDisplayPlural(kind)
            let busiest = 5
            sections.append(
                GroupSection(
                    id: kind, title: plural, reference: kind, rows: busy, quiet: quiet,
                    more: quietGroups.isEmpty ? nil : "\(quietGroups.count) more with nothing open", searchable: flat + loose,
                    busiest: busiest,
                    all: groups.count > busiest ? "All \(groups.count) \(plural.lowercased())…" : nil, reorders: kind == TasksKinds.list))
        }
        let ungrouped = model.enabled.filter { $0.group == nil }.map { collection in
            let open = model.tasks(in: .collection(collection.kind)).filter(\.isOpen).count
            return SidebarRow(
                id: "collection:\(collection.kind)", selection: .collection(collection.kind), title: collection.label,
                detail: collection.kind, symbol: "list", open: open, openWords: openWords(open), pinned: false, actions: [])
        }
        let ownLists = model.collection(TasksKinds.task).map { $0.enabled && $0.group?.kind == TasksKinds.list } ?? false
        let labels = sections.map { $0.title.lowercased() }
        return SidebarPresentation(
            title: "Lists", fixed: fixed, search: labels.isEmpty ? "Search" : "Search \(joinWords(labels))", pinnedTitle: "Pinned",
            pinned: pinned, sections: sections, ungroupedTitle: "Collections", ungrouped: ungrouped, newList: "New List",
            noLists: ownLists && model.arrangedLists.isEmpty ? "No lists yet. Add one to sort your tasks." : nil, selected: state.selection,
            naming: ListNamingWords(
                newTitle: "New List", renameTitle: "Rename List", field: "Name", message: "A task list's name, such as Groceries or Home.",
                add: "Add", rename: "Rename", cancel: "Cancel"))
    }

    /// What the question naming a new list inside `group` says.
    static func insideNote(_ group: TaskGroup) -> String {
        "It goes inside “\(group.name.isEmpty ? "Untitled" : group.name)”."
    }

    /// A disclosure's state, for a screen reader.
    static func disclosureState(_ expanded: Bool?) -> String? {
        expanded.map { $0 ? "Expanded" : "Collapsed" }
    }

    /// The group kinds of the collections that are on, in their order.
    static func groupKinds(_ model: TasksModel) -> [String] {
        var out: [String] = []
        for kind in model.enabled.compactMap(\.group?.kind) where !out.contains(kind) { out.append(kind) }
        return out
    }

    /// A group's row: drawn in its tree where `entry` places it, else on
    /// its own, titled `title` (its name with the groups it is inside, where
    /// it sits on its own and that says where).
    static func groupRow(
        _ group: TaskGroup, model: TasksModel, open: Int, pinned: Bool, detailed: Bool, entry: TreeEntry<TaskGroup>? = nil,
        title: String? = nil
    ) -> SidebarRow {
        let own = group.kind == TasksKinds.list
        let kindLabel = model.declarations[group.kind]?.label ?? kindDisplayName(group.kind)
        let status = shownStatus(group)
        let detail: String? = if detailed { [kindLabel, status].compactMap { $0 }.joined(separator: " · ") } else { status }
        let depth = entry?.depth ?? 0
        let expanded = entry.flatMap { $0.hasChildren ? $0.expanded : nil }
        return SidebarRow(
            id: group.id, selection: .group(group.id), title: title ?? (group.name.isEmpty ? "Untitled" : group.name), detail: detail,
            symbol: own ? "list" : "group", open: open, openWords: openWords(open), pinned: pinned,
            actions: own ? [ActionButton("Rename…", .rename(group.recordID)), ActionButton("Delete…", .delete(group.recordID))] : [],
            name: group.name.isEmpty ? "Untitled" : group.name, listID: own ? group.recordID : nil, parent: entry?.under, depth: depth,
            indent: min(depth, maxIndent), expanded: expanded, disclosure: expanded.map { $0 ? "Hide lists inside" : "Show lists inside" },
            disclosureState: disclosureState(expanded), newListInside: own ? "New List Inside…" : nil, insideNote: own ? insideNote(group) : nil)
    }

    /// A group's status where it says something: not where it stands open,
    /// as every list at work does ("Active").
    static func shownStatus(_ group: TaskGroup) -> String? {
        group.standing == .open ? nil : group.status
    }

    /// A group's or a task's name with what it is inside: "Work › Launch".
    static func trail(_ path: String, model: TasksModel) -> String {
        model.trail(of: path).joined(separator: pathSeparator)
    }

    static func openWords(_ n: Int) -> String { n == 1 ? "1 open task" : "\(n) open tasks" }
    static func suggestionWords(_ n: Int) -> String { n == 1 ? "1 suggestion" : "\(n) suggestions" }

    /// The suggestions as one row, counted, where there are any.
    static func queueRow(_ count: Int) -> CountedRow? {
        guard count > 0 else { return nil }
        return CountedRow(
            title: suggestionWords(count), detail: "Tasks waiting for you to accept or dismiss", count: count, selection: .suggestions)
    }

    // MARK: A list's tasks

    static var menu: TaskMenuWords {
        TaskMenuWords(
            complete: "Mark as Done", abandon: "Won't Do", reopen: "Reopen", edit: "Edit", priority: TaskField.priority.label,
            priorities: priorities, move: "Move to List", delete: "Delete Task", swipeDelete: "Delete", accept: "Accept",
            dismiss: "Dismiss", undo: "Undo")
    }

    static func list(_ selection: ListSelection, state: TasksState, model: TasksModel, today: CivilDay, words: Words, revision: Int)
        -> ListPresentation
    {
        if selection == .needsYou { return needsYou(state: state, model: model, today: today, words: words, revision: revision) }
        let order = TasksSettings.order(state.settings)
        let showsClosed = TasksSettings.showsCompleted(state.settings)
        let tasks = model.tasks(in: selection).filter { !$0.isSuggestion }
        // A list draws its tasks as a tree, each section its own: a step
        // under its task where that is in the same section. No date is no
        // list, and draws each on its own.
        let tree = selection != .noDate
        let latest = { (items: [TaskItem]) in
            items.sorted { ($0.completedAt ?? .distantPast, $0.id) > ($1.completedAt ?? .distantPast, $1.id) }
        }
        let open: [TreeEntry<TaskItem>]
        let closed: [TreeEntry<TaskItem>]
        if tree {
            open = model.taskTree(tasks.filter(\.isOpen), order: order, collapsed: state.collapsed)
            closed = TasksModel.forest(tasks.filter(\.isClosed), id: \.id, parent: { model.parents[$0.id] }, collapsed: state.collapsed, sort: latest)
        } else {
            open = order.sorted(tasks.filter(\.isOpen), in: words.calendar).map(flat)
            closed = latest(tasks.filter(\.isClosed)).map(flat)
        }
        var title: String
        var detail: String?
        var context: String?
        var newListInside: String?
        var insideNote: String?
        var inside: EditorChoice?
        var actions: [ActionButton<ListAction>] = []
        var pin: ActionButton<PinAction>?
        var queue: CountedRow?
        // A row names its collection where this list mixes collections.
        var mixed = Set(tasks.map(\.kind)).count > 1
        // A task is added here where the collection new tasks go to holds
        // what is shown; one that takes none says why when asked.
        let target = model.newTasksTarget
        var adds = false
        switch selection {
        case let .group(path):
            let group = model.groups[path]
            title = group.map { $0.name.isEmpty ? "Untitled" : $0.name } ?? "List"
            let kindLabel = group.flatMap { model.declarations[$0.kind]?.label } ?? group.map { kindDisplayName($0.kind) }
            detail = [kindLabel, group.flatMap(shownStatus)].compactMap { $0 }.joined(separator: " · ")
            if let group, group.kind == TasksKinds.list {
                actions = [ActionButton("Rename List…", .rename(group.recordID)), ActionButton("Delete List…", .delete(group.recordID))]
                newListInside = "New List Inside…"
                insideNote = Self.insideNote(group)
                // By the record's id, as the list commands name a list.
                let options = model.listTree.filter { !model.isWithin($0.group.id, path) }.map { entry in
                    EditorOption(id: entry.group.recordID, title: trail(entry.group.id, model: model))
                }
                inside = EditorChoice(
                    label: "Inside", selected: model.parents[path].flatMap { model.groups[$0]?.recordID } ?? "",
                    options: [EditorOption(id: "", title: "Top Level")] + options)
            }
            if let up = model.parents[path] { context = "in \(trail(up, model: model))" }
            adds = group != nil && group?.kind == target?.group?.kind
            if group != nil { pin = model.preference.pins.contains(path) ? ActionButton("Unpin", .unpin(path)) : ActionButton("Pin", .pin(path)) }
            queue = queueRow(model.tasks(in: selection).filter(\.isSuggestion).count)
        case let .ungrouped(kind):
            let collection = model.collection(kind)
            let reference = collection?.group?.label ?? "list"
            title = "No \(reference)"
            detail = collection.map { _ in "Tasks with no \(reference)" }
            adds = kind == target?.kind
            mixed = false
        case let .missing(kind):
            let reference = model.collection(kind)?.group?.label ?? "list"
            title = "Missing"
            detail = "Tasks whose \(reference) is gone or out of reach"
            mixed = false
        case let .collection(kind):
            title = model.collection(kind)?.label ?? kindDisplayPlural(kind)
            detail = kind
            adds = kind == target?.kind
            mixed = false
        case .noDate:
            title = "No date"
            detail = "Open tasks with no due date"
        case .needsYou, .suggestions:
            title = "Needs you"
        }

        let empty: EmptyPresentation? =
            if !open.isEmpty { nil } else {
                selection == .inbox
                    ? EmptyPresentation(title: "No tasks", message: "Tasks in no list show here. Tap + to add one.")
                    : EmptyPresentation(title: "No open tasks", message: adds ? "Tap + to add a task." : "Nothing here is open.")
            }
        let count = tasks.filter(\.isOpen).count
        let openRows = open.enumerated().map { index, entry in
            row(
                entry.item, state: state, words: words, mixed: mixed, grouped: !isGroup(selection), entry: tree ? entry : nil,
                above: tree ? open[..<index].last { $0.under == entry.under && $0.depth == entry.depth }?.item : nil)
        }
        let late = openRows.filter { $0.due?.tone == .overdue }.count
        let summary = ListSummary(
            headline: isGroup(selection) ? "\(count) open" : count == 0 ? "All done" : "\(count) to do", detail: detail,
            overdue: late == 0 ? nil : "\(late) overdue")
        let reorders =
            order == .manual && open.allSatisfy { model.collection($0.item.kind)?.order != nil && model.collection($0.item.kind)?.writable == true }
        return ListPresentation(
            selection: selection, title: title, summary: summary, chips: [], queue: queue, bands: [], clear: nil, noDate: nil,
            open: KeyedList(openRows, revision: revision), openTitle: "To Do",
            closed: KeyedList(
                showsClosed
                    ? closed.map { row($0.item, state: state, words: words, mixed: mixed, grouped: !isGroup(selection), entry: tree ? $0 : nil) }
                    : [], revision: revision),
            closedTitle: "Done",
            showsClosed: showsClosed, toggleClosed: showsClosed ? "Hide Completed" : "Show Completed",
            quickAdd: adds ? (isGroup(selection) ? "Add a task to \(title)" : "Add a task") : nil, newTask: "New Task",
            reorders: reorders, orderNote: order == .due ? "Sorted by due date" : nil, empty: empty, actions: actions, pin: pin,
            context: context, newListInside: newListInside, insideNote: insideNote, inside: inside, rowMenu: menu)
    }

    /// A task drawn on its own, at the top, as a column that is no list
    /// draws it.
    static func flat(_ task: TaskItem) -> TreeEntry<TaskItem> {
        TreeEntry(item: task, depth: 0, under: nil, hasChildren: false, expanded: true)
    }

    static func isGroup(_ selection: ListSelection) -> Bool {
        if case .group = selection { true } else { false }
    }

    // MARK: Needs you

    /// Every open task across the collections in its band: what is late or
    /// urgent, with the decisions on its row; what is coming this week; the
    /// rest under Later; the undated counted on one row, and the
    /// suggestions on another. The chips narrow it to a pinned group.
    static func needsYou(state: TasksState, model: TasksModel, today: CivilDay, words: Words, revision: Int) -> ListPresentation {
        let banded = model.banded(filter: state.filter, now: words.now, today: today).filter { $0.band != .noDate }
        let undated = model.banded(filter: state.filter, now: words.now, today: today).filter { $0.band == .noDate }.count
        let rows = banded.map { row($0.task, state: state, words: words, mixed: true, grouped: true, band: $0.band, today: today) }
        let bands = [TaskBand.lateOrUrgent, .comingUp, .later].compactMap { band -> BandHeading? in
            let count = banded.filter { $0.band == band }.count
            guard count > 0 else { return nil }
            return BandHeading(band: band, title: bandTitle(band), count: count)
        }
        var chips = [FilterChip(id: "all", title: "All", count: nil, selection: nil, selected: state.filter == nil)]
        for path in model.pins {
            guard let group = model.groups[path] else { continue }
            chips.append(
                FilterChip(
                    id: path, title: group.name.isEmpty ? "Untitled" : group.name,
                    count: model.tasks(in: .group(path)).filter(\.isOpen).count, selection: .group(path), selected: state.filter == .group(path)))
        }
        let suggestions = state.filter.map { filter in model.tasks(in: filter).filter(\.isSuggestion).count } ?? model.suggestions.count
        let needing = bands.first?.band == .lateOrUrgent
        let empty: EmptyPresentation? =
            if !rows.isEmpty || undated > 0 || suggestions > 0 { nil } else if state.filter == nil {
                EmptyPresentation(title: "All clear", message: "Nothing is open. Tap + to add a task.")
            } else {
                EmptyPresentation(title: "All clear", message: "Nothing is open here. Choose All to see everything.")
            }
        let summary = ListSummary(
            headline: needing ? "\(bands[0].count) need you" : "Nothing needs you", detail: dayTitle(today, words: words), overdue: nil)
        let target = model.newTasksTarget
        let narrowed = state.filter.flatMap { filter -> String? in
            guard case let .group(path) = filter, RecordReference(path: path)?.kind == target?.group?.kind else { return nil }
            return model.groups[path]?.name
        }
        let adds = target != nil
        return ListPresentation(
            selection: .needsYou, title: "Needs you", summary: summary, chips: chips.count > 1 ? chips : [], queue: queueRow(suggestions),
            bands: bands, clear: !rows.isEmpty && !needing ? "Nothing needs you right now." : nil,
            noDate: undated > 0 ? CountedRow(title: "No date", detail: "Open tasks with no due date", count: undated, selection: .noDate) : nil,
            open: KeyedList(rows, revision: revision), openTitle: "To Do", closed: KeyedList([], revision: revision), closedTitle: "Done",
            showsClosed: false, toggleClosed: "Show Completed",
            quickAdd: adds ? narrowed.map { "Add a task for today to \($0)" } ?? "Add a task for today" : nil, newTask: "New Task",
            reorders: false, orderNote: nil, empty: empty, actions: [], pin: nil, rowMenu: menu)
    }

    static func bandTitle(_ band: TaskBand) -> String {
        switch band {
        case .lateOrUrgent: "Late or urgent"
        case .comingUp: "Coming up"
        case .later: "Later"
        case .noDate: "No date"
        }
    }

    /// The days to move a task that waits on one to: today where it is
    /// late, tomorrow, a week on, or the editor.
    static func reschedule(_ task: TaskItem, today: CivilDay, words: Words) -> RescheduleMenu? {
        guard let collection = words.model.collection(task.kind), collection.writable,
            collection.dueDay != nil || (collection.due != nil && task.due?.instant != nil)
        else { return nil }
        let week = today.adding(days: 7, in: words.calendar)
        var options: [ActionButton<Reschedule>] = []
        if task.due.map({ $0.day != today }) ?? true { options.append(ActionButton("Today", .today)) }
        options.append(ActionButton("Tomorrow", .tomorrow))
        options.append(ActionButton(DueWords.dayWords(week, today: today, calendar: words.calendar, locale: words.locale), .nextWeek))
        if task.kind == TasksKinds.task { options.append(ActionButton("Pick a Day…", .pickDay)) }
        return RescheduleMenu(title: task.due == nil ? "Pick a Day" : "Move", options: options)
    }

    /// What a decision in its window says on its row.
    static func pendingWords(_ decision: TaskDecision) -> String {
        switch decision {
        case .accept: "Accepted"
        case .dismiss: "Dismissed"
        case .complete: "Done"
        case .wontDo: "Won't do"
        case .reopen: "Open"
        }
    }

    /// A task's row. Where `entry` places it in a list's tree it is drawn
    /// there, with its disclosure, and `above` is its sibling drawn above
    /// it, which Indent makes it a step of; elsewhere it is drawn on its
    /// own, its parent named as its context.
    static func row(
        _ task: TaskItem, state: TasksState, words: Words, mixed: Bool, grouped: Bool, band: TaskBand? = nil, today: CivilDay? = nil,
        entry: TreeEntry<TaskItem>? = nil, above: TaskItem? = nil
    ) -> TaskRow {
        var drawn = plainRow(task, state: state, words: words, mixed: mixed, grouped: grouped, band: band, today: today)
        let model = words.model
        let parent = model.parents[task.id]
        let depth = entry?.depth ?? 0
        let expanded = entry.flatMap { $0.hasChildren ? $0.expanded : nil }
        drawn.depth = depth
        drawn.indent = min(depth, maxIndent)
        drawn.expanded = expanded
        drawn.disclosure = expanded.map { $0 ? "Hide steps" : "Show steps" }
        drawn.disclosureState = disclosureState(expanded)
        // How far its steps are, beside the control that shows or hides
        // them, whether they are shown or not.
        if let steps = model.steps(of: task.id) { drawn.steps = "\(steps.closed) of \(steps.of)" }
        if let parent, entry?.under != parent { drawn.context = "in \(model.tasks[parent].map { $0.name.isEmpty ? "Untitled task" : $0.name } ?? "")" }
        // What moves it among tasks: a new step of it, and in a list's tree
        // a step of the task above it, or out of the one it is under.
        if let collection = model.collection(task.kind), collection.writable, collection.parent != nil, task.isOpen,
            state.pending[task.id] == nil
        {
            if collection.takesNew { drawn.stepActions.append(ActionButton("Add Step", .addStep)) }
            if entry != nil, let above, above.kind == task.kind { drawn.stepActions.append(ActionButton("Indent Task", .indent)) }
            if entry != nil, parent != nil { drawn.stepActions.append(ActionButton("Outdent Task", .outdent)) }
        }
        // Read aloud after its title: what it is a step of, and how far its
        // steps are where they are not shown.
        var spoken = [drawn.spoken]
        if let context = drawn.context { spoken.append(context) }
        if let steps = drawn.steps { spoken.append("\(steps) steps done") }
        drawn.spoken = spoken.joined(separator: ", ")
        return drawn
    }

    static func plainRow(
        _ task: TaskItem, state: TasksState, words: Words, mixed: Bool, grouped: Bool, band: TaskBand? = nil, today: CivilDay? = nil
    ) -> TaskRow {
        let pending = state.pending[task.id]
        let collection = words.model.collection(task.kind)
        var due = task.due.map { words.due($0) }
        // On Needs you a late task says how late, not when it was due: the
        // day is in the decision its row offers.
        if band == .lateOrUrgent, let late = task.due, let today, due?.tone == .overdue {
            due = DueBadge(text: words.late(late, today: today), tone: .overdue)
        }
        if band == .lateOrUrgent, task.due == nil, task.pressing, let label = task.priorityValue.flatMap({ words.priorityLabel($0, task) }) {
            due = nil
            return finish(
                task, state: state, words: words, mixed: mixed, grouped: grouped, band: band, today: today, due: due,
                priority: PriorityBadge(text: "\(label), no date", priority: task.priority), pending: pending, collection: collection)
        }
        let priority =
            task.priority == .none || task.priorityValue == nil
            ? nil : PriorityBadge(text: task.priorityValue.flatMap { words.priorityLabel($0, task) } ?? task.priority.words, priority: task.priority)
        return finish(
            task, state: state, words: words, mixed: mixed, grouped: grouped, band: band, today: today, due: due, priority: priority,
            pending: pending, collection: collection)
    }

    private static func finish(
        _ task: TaskItem, state: TasksState, words: Words, mixed: Bool, grouped: Bool, band: TaskBand?, today: CivilDay?, due: DueBadge?,
        priority: PriorityBadge?, pending: PendingDecision?, collection: TaskCollection?
    ) -> TaskRow {
        let listName = grouped ? words.groupWords(task) : nil
        let collectionName = mixed && words.model.mixed && !task.isSuggestion ? collection?.label : nil
        let title = task.name.isEmpty ? "Untitled task" : task.name
        let written =
            task.isSuggestion ? [collection?.label, task.createdAt.map { words.ago($0, short: true) }].compactMap { $0 }.joined(separator: " · ") : nil
        let viewOnly = task.isSuggestion && collection?.viewOnly == true ? "View only" : nil
        let parked = state.linked.queue.first { $0.parked && $0.kind == task.kind && $0.recordID == task.recordID }
        let refused = parked.map { $0.conflict ? "Change refused: it changed on another device" : "Change refused" }
        var spoken = [title]
        if let pending {
            spoken.append("\(pendingWords(pending.decision).lowercased()), tap to undo")
        } else if task.isClosed {
            spoken.append(words.model.label(of: task.status ?? "", for: task))
        }
        // A suggestion says so once, in its page's words.
        if task.isSuggestion {
            let page = ["Suggestion in \(collection?.label ?? kindDisplayPlural(task.kind))", task.createdAt.map { "written \(words.ago($0, short: false))" }]
            spoken.append(page.compactMap { $0 }.joined(separator: " · "))
        }
        if let viewOnly { spoken.append(viewOnly) }
        if let refused { spoken.append(refused) }
        if let due { spoken.append(due.tone == .overdue && band == .lateOrUrgent ? due.text : "due \(due.text)") }
        if let priority { spoken.append("priority \(priority.text)") }
        if let listName { spoken.append("in \(listName)") }
        if let collectionName { spoken.append("from \(collectionName)") }
        if task.notes != nil { spoken.append("has notes") }
        let deciding = band == .lateOrUrgent && pending == nil
        var decisions: [ActionButton<TaskAction>] = []
        if task.isSuggestion, pending == nil {
            if !task.actions.dismiss.isEmpty { decisions.append(ActionButton("Dismiss", .dismiss)) }
            if !task.actions.accept.isEmpty { decisions.append(ActionButton("Accept", .accept)) }
        } else if deciding, !task.actions.wontDo.isEmpty {
            decisions.append(ActionButton("Won't Do", .abandon))
        }
        let toggle: String? =
            if pending != nil { "Undo" } else if task.isOpen, !task.actions.complete.isEmpty {
                "Mark as Done"
            } else if task.isClosed,
                !task.actions.reopen.isEmpty
            { "Reopen" } else { nil }
        return TaskRow(
            id: task.id, title: title, standing: task.standing, suggestion: task.isSuggestion, pending: pending != nil,
            pendingWords: pending.map { pendingWords($0.decision) }, toggle: toggle, written: written, viewOnly: viewOnly, refused: refused, due: due,
            priority: priority,
            listName: listName, collection: collectionName, band: band,
            reschedule: deciding && !task.isSuggestion ? today.flatMap { reschedule(task, today: $0, words: words) } : nil,
            decisions: decisions, picked: task.isSuggestion ? state.picked.map { $0.contains(task.id) } : nil,
            editable: task.kind == TasksKinds.task && collection?.writable == true, hasNotes: task.notes != nil,
            notes: task.notes.map(preview), spoken: spoken.joined(separator: ", "))
    }

    /// Today's date as Needs you's summary says it: "Thursday, 5 November".
    static func dayTitle(_ day: CivilDay, words: Words) -> String {
        let formatter = DateFormatter()
        formatter.locale = words.locale
        formatter.timeZone = words.calendar.timeZone
        formatter.setLocalizedDateFormatFromTemplate("EEEEdMMMM")
        return formatter.string(from: day.start(in: words.calendar, hour: 12))
    }

    /// The records a reference property's value names: one, or a list.
    static func references(_ value: JSONValue) -> [RecordReference] {
        if let one = RecordReference(value) { return [one] }
        return value.array?.compactMap { RecordReference($0) } ?? []
    }

    /// Notes as a row shows them: their words on one line, Markdown's marks
    /// gone, at most 160 characters, ending in "…" where they go on.
    static func preview(_ notes: String) -> String {
        let words = plainMarkdown(notes).split(whereSeparator: \.isWhitespace).joined(separator: " ")
        return words.count > 160 ? String(words.prefix(159)) + "…" : words
    }

    // MARK: The suggestions

    static func queue(state: TasksState, model: TasksModel, words: Words, revision: Int) -> QueuePresentation {
        let rows = model.suggestions.map { row($0, state: state, words: words, mixed: model.mixed, grouped: true) }
        let picked = state.picked?.filter { model.tasks[$0]?.isSuggestion == true }.count ?? 0
        return QueuePresentation(
            title: "Suggestions", intro: "Accept one to put it on your list, or dismiss it.", rows: KeyedList(rows, revision: revision),
            select: state.picked == nil ? "Select" : "Cancel", picking: state.picked != nil,
            picked: state.picked.map { _ in "\(picked) selected" }, acceptPicked: picked > 0 ? "Accept" : nil,
            dismissPicked: picked > 0 ? "Dismiss" : nil,
            empty: rows.isEmpty ? EmptyPresentation(title: "No suggestions", message: "Suggested tasks show here until you accept or dismiss them.") : nil)
    }

    static func suggestion(_ task: TaskItem, state: TasksState, model: TasksModel, words: Words) -> SuggestionPresentation {
        let collection = model.collection(task.kind)
        let edits = state.edits[task.id] ?? JSONObject()
        let pending = state.pending[task.id]
        let written = task.createdAt.map { words.ago($0, short: false) }
        var fields: [DetailField] = []
        if let collection, collection.writable {
            fields = editableFields(task, collection: collection, edits: edits, model: model, words: words)
        }
        let suggestions = model.suggestions
        let place = suggestions.firstIndex { $0.id == task.id }.map { "\($0 + 1) of \(suggestions.count)" }
        var actions: [ActionButton<TaskAction>] = []
        if pending != nil {
            actions = [ActionButton("Undo", .undo)]
        } else {
            if !task.actions.dismiss.isEmpty { actions.append(ActionButton("Dismiss", .dismiss)) }
            if !task.actions.accept.isEmpty { actions.append(ActionButton("Accept", .accept)) }
        }
        return SuggestionPresentation(
            id: task.id,
            header: ["Suggestion in \(collection?.label ?? kindDisplayPlural(task.kind))", written.map { "written \($0)" }].compactMap { $0 }
                .joined(separator: " · "),
            title: task.name.isEmpty ? "Untitled task" : task.name, fields: fields,
            description: description(task, collection: collection), detailsTitle: "Details",
            details: details(task, collection: collection, model: model, state: state), place: place, pending: pending != nil,
            pendingWords: pending.map { pendingWords($0.decision) }, actions: actions,
            approval: collection.flatMap { $0.viewOnly ? changeLine($0) : nil })
    }

    /// The line that asks to change a view-only collection.
    static func changeLine(_ collection: TaskCollection) -> ApprovalLine {
        ApprovalLine(
            message: "Substrate Tasks needs your approval to change your \(collection.label).", approve: "Approve",
            collection: collection.kind, group: nil, scopes: ["write:\(collection.kind)"])
    }

    /// The line that asks to read the group kind a collection is grouped
    /// by, where the grant does not read it.
    static func readLine(_ collection: TaskCollection, model: TasksModel) -> ApprovalLine? {
        guard let chosen = collection.chosenGroup, !model.grant.reads(chosen.kind) else { return nil }
        let groups = model.declarations[chosen.kind]?.pluralLabel ?? kindDisplayPlural(chosen.kind)
        return ApprovalLine(
            message: "Substrate Tasks needs your approval to read your \(groups.lowercasedFirst).", approve: "Approve",
            collection: collection.kind, group: chosen.kind, scopes: ["read:\(chosen.kind)"])
    }

    /// The readings a suggestion's page sets before it is accepted, each as
    /// the record holds it with the owner's edits over it.
    static func editableFields(
        _ task: TaskItem, collection: TaskCollection, edits: JSONObject, model: TasksModel, words: Words
    ) -> [DetailField] {
        var fields: [DetailField] = []
        let record = words.state.records[task.id]
        let value = { (name: String) in edits[name] ?? record?.properties[name] }
        if let group = collection.group {
            let current = RecordReference(value(group.property) ?? .null)?.path ?? ""
            let groups = model.groupTree(model.groups.values.filter { $0.kind == group.kind }, of: group.kind)
            let options =
                [EditorOption(id: "", title: "No \(group.label)")]
                + groups.map { EditorOption(id: $0.item.id, title: trail($0.item.id, model: model)) }
            fields.append(
                DetailField(
                    field: .list, label: propertyLabel(group.property),
                    value: options.first { $0.id == current }?.title ?? "Missing",
                    choice: EditorChoice(label: propertyLabel(group.property), selected: current, options: options), property: group.property))
        }
        if let dueDay = collection.dueDay {
            let today = CivilDay(words.now, in: words.calendar)
            let days = [today, today.adding(days: 1, in: words.calendar), today.adding(days: 7, in: words.calendar)]
            let current = value(dueDay)?.text ?? ""
            var options = [EditorOption(id: "", title: "None")]
            options += days.map { EditorOption(id: $0.description, title: DueWords.dayWords($0, today: today, calendar: words.calendar, locale: words.locale)) }
            if !current.isEmpty, !options.contains(where: { $0.id == current }), let day = CivilDay(current) {
                options.append(EditorOption(id: current, title: DueWords.dayWords(day, today: today, calendar: words.calendar, locale: words.locale)))
            }
            fields.append(
                DetailField(
                    field: .due, label: TaskField.due.label, value: options.first { $0.id == current }?.title ?? "None",
                    choice: EditorChoice(label: TaskField.due.label, selected: current, options: options), property: dueDay))
        }
        if let priority = collection.priority {
            let current = value(priority)?.text ?? ""
            var options = collection.priorities.map { EditorOption(id: $0, title: collection.declaration.label(of: $0, in: priority)) }
            if !collection.priorities.contains("none") { options.insert(EditorOption(id: "", title: "None"), at: 0) }
            fields.append(
                DetailField(
                    field: .priority, label: TaskField.priority.label, value: options.first { $0.id == current }?.title ?? "None",
                    choice: EditorChoice(label: TaskField.priority.label, selected: current, options: options), property: priority))
        }
        return fields
    }

    static func description(_ task: TaskItem, collection: TaskCollection?) -> DetailFact? {
        guard let notes = task.notes, let property = collection?.notes else { return nil }
        return DetailFact(id: property, label: propertyLabel(property), value: notes, note: nil)
    }

    /// Every property the readings do not show, read only under its label,
    /// then the collection by its label with its full reference.
    static func details(_ task: TaskItem, collection: TaskCollection?, model: TasksModel, state: TasksState) -> [DetailFact] {
        guard let collection, let record = state.records[task.id] else { return [] }
        let shown = Set(
            [
                collection.title, collection.due, collection.dueDay, collection.priority, collection.order, collection.group?.property,
                collection.notes, collection.link, collection.status.property, "title",
            ].compactMap { $0 })
        var out: [DetailFact] = []
        for name in collection.declaration.propertyNames where !shown.contains(name) {
            guard let value = record.properties[name], value != .null else { continue }
            if let stamps = task.status.map({ collection.declaration.stamps(into: $0, of: collection.status.property) }), stamps.contains(name) {
                continue
            }
            let words: String
            var records: [String] = []
            let references = collection.declaration.type(of: name) == "reference" ? Self.references(value) : []
            if !references.isEmpty {
                // Each by its name where the app holds it, else by its kind:
                // the pill reads the rest where the app may, and opens it in
                // the console where it may not.
                records = references.map(\.path)
                let declared = collection.declaration.property(name)?["kind"]?.text
                words = references.map { reference in
                    // A kind the grant does not read is never named by what
                    // the app may hold of it: by its kind alone.
                    let target = declared.flatMap { $0 == "any" ? nil : $0 } ?? reference.kind
                    guard model.grant.reads(target) else { return kindDisplayName(reference.kind) }
                    let held = model.groups[reference.path]?.name ?? state.records[reference.path].flatMap { recordTitle(.object(JSONObject($0.properties))) }
                    return held ?? fallbackName(reference)
                }.joined(separator: ", ")
            } else if collection.declaration.type(of: name) == "enum" || collection.declaration.type(of: name) == "state", let text = value.text {
                words = collection.declaration.label(of: text, in: name)
            } else {
                words = valueWords(value)
            }
            out.append(DetailFact(id: name, label: propertyLabel(name), value: words, note: nil, records: records))
        }
        out.append(DetailFact(id: "collection", label: "Collection", value: collection.label, note: collection.kind))
        return out
    }

    static func choice(_ choice: DecisionChoice, model: TasksModel) -> ChoicePresentation? {
        guard let task = model.tasks[choice.task] else { return nil }
        let title =
            switch choice.decision {
            case .accept: "Accept as"
            case .reopen: "Reopen as"
            case .dismiss: "Dismiss as"
            case .complete: "Done as"
            case .wontDo: "Won't do as"
            }
        return ChoicePresentation(
            task: choice.task, decision: choice.decision, title: title,
            options: choice.values.map { EditorOption(id: $0, title: model.label(of: $0, for: task)) }, cancel: "Cancel")
    }

    // MARK: The open task

    static func detail(_ task: TaskItem, state: TasksState, model: TasksModel, words: Words) -> TaskDetailPresentation {
        let pending = state.pending[task.id]
        let collection = model.collection(task.kind)
        let own = task.kind == TasksKinds.task && collection?.writable == true
        let status = pending.map { "\(pendingWords($0.decision)), tap Undo to take it back" } ?? model.label(of: task.status ?? "", for: task)
        var fields = [DetailField(field: .status, label: TaskField.status.label, value: status)]
        if let group = collection?.group {
            let label = propertyLabel(group.property)
            // Named as its choice names it: with the groups it is inside.
            let held: String? = if case let .record(path)? = task.group, model.groups[path] != nil { trail(path, model: model) } else { nil }
            let name = held ?? words.groupWords(task) ?? "No \(group.label)"
            if own, group.kind == TasksKinds.list {
                let lists =
                    [EditorOption(id: "", title: InboxWords.title)]
                    + model.listTree.map { EditorOption(id: $0.group.recordID, title: trail($0.group.id, model: model)) }
                fields.append(
                    DetailField(
                        field: .list, label: label, value: name, choice: EditorChoice(label: label, selected: task.list ?? "", options: lists)))
            } else {
                fields.append(DetailField(field: .list, label: label, value: name))
            }
        }
        // A step names the task it is a step of, under the editor's label;
        // the editor changes it.
        if let parent = model.parents[task.id] {
            fields.append(DetailField(field: .parent, label: TaskField.parent.label, value: trail(parent, model: model)))
        }
        if let due = task.due {
            let badge = words.due(due)
            fields.append(
                DetailField(
                    field: .due, label: TaskField.due.label, value: DueWords.full(due, calendar: words.calendar, locale: words.locale),
                    // A task that is done or dropped is late no more.
                    tone: task.standing == .open ? badge.tone : nil))
        } else if collection?.due != nil || collection?.dueDay != nil {
            fields.append(DetailField(field: .due, label: TaskField.due.label, value: "No due date"))
        }
        if let priority = collection?.priority {
            let value = task.priorityValue.map { collection?.declaration.label(of: $0, in: priority) ?? $0 } ?? "None"
            fields.append(
                DetailField(
                    field: .priority, label: TaskField.priority.label, value: value,
                    choice: own ? EditorChoice(label: TaskField.priority.label, selected: task.priority.rawValue, options: priorities) : nil))
        }
        if let notes = task.notes {
            fields.append(
                DetailField(field: .notes, label: own ? TaskField.notes.label : collection?.notes.map(propertyLabel) ?? TaskField.notes.label, value: notes))
        }
        if let url = task.url { fields.append(DetailField(field: .link, label: TaskField.link.label, value: url, url: url)) }
        if task.standing == .done, let completed = task.completedAt {
            fields.append(
                DetailField(
                    field: .completed, label: TaskField.completed.label,
                    value: DueWords.full(.at(completed, in: words.calendar), calendar: words.calendar, locale: words.locale)))
        }
        var actions: [ActionButton<TaskAction>] = []
        if pending != nil {
            actions = [ActionButton("Undo", .undo)]
        } else {
            if !task.actions.complete.isEmpty { actions.append(ActionButton("Mark as Done", .complete)) }
            if !task.actions.wontDo.isEmpty { actions.append(ActionButton("Won't Do", .abandon)) }
            if !task.actions.reopen.isEmpty { actions.append(ActionButton("Reopen", .reopen)) }
            if !task.actions.accept.isEmpty { actions.append(ActionButton("Accept", .accept)) }
        }
        if own { actions.append(ActionButton("Delete Task", .delete)) }
        var stepActions: [ActionButton<StepAction>] = []
        if let collection, collection.writable, collection.parent != nil, task.isOpen, pending == nil {
            if collection.takesNew { stepActions.append(ActionButton("Add Step", .addStep)) }
            if model.parents[task.id] != nil { stepActions.append(ActionButton("Outdent Task", .outdent)) }
        }
        return TaskDetailPresentation(
            id: task.id, title: task.name.isEmpty ? "Untitled task" : task.name, standing: task.standing, pending: pending != nil,
            fields: fields, detailsTitle: "Details", details: own ? [] : details(task, collection: collection, model: model, state: state),
            actions: actions, stepActions: stepActions, edit: collection?.writable == true && collection?.title != nil ? "Edit" : nil,
            approval: collection.flatMap { $0.viewOnly ? changeLine($0) : nil })
    }

    /// Every priority of the app's own kind, as the detail and the editor
    /// choose among them.
    static var priorities: [EditorOption] {
        TaskPriority.allCases.map { EditorOption(id: $0.rawValue, title: $0.words) }
    }

    // MARK: Settings → Collections

    static func collections(_ model: TasksModel) -> CollectionsPresentation {
        let rows = model.collections.map { collection -> CollectionRow in
            var meta: [String] = []
            if collection.viewOnly { meta.append("View only") }
            if collection.enabled {
                let tasks = model.tasks.values.filter { $0.kind == collection.kind }
                meta.append("\(tasks.filter(\.isOpen).count) open")
                let suggested = tasks.filter(\.isSuggestion).count
                if suggested > 0 { meta.append("\(suggested) suggested") }
                if let group = collection.group { meta.append("grouped by \(group.label)") }
            }
            return CollectionRow(
                id: collection.kind, title: collection.label, reference: collection.kind,
                meta: meta.isEmpty ? nil : meta.joined(separator: " · "), on: collection.enabled, viewOnly: collection.viewOnly)
        }
        let targets = model.enabled.filter(\.takesNew)
        let selected = model.newTasks?.kind ?? model.preference.newTasks ?? TasksKinds.task
        return CollectionsPresentation(
            title: "Collections",
            intro: "Every collection of yours with a done state. Turn one on to see its tasks here; Substrate Tasks then asks to change them.",
            showTitle: "Show tasks from", rows: rows,
            footer: "Turning a collection off only hides it here. Its tasks stay where they are.", newTasksTitle: "Save new tasks to",
            newTasks: EditorChoice(label: "New tasks", selected: selected, options: targets.map { EditorOption(id: $0.kind, title: $0.label) }))
    }

    static func collection(_ collection: TaskCollection, model: TasksModel) -> CollectionPresentation {
        var groups = collection.allReferences.map { reference in
            GroupChoice(
                id: reference.property, title: propertyLabel(reference.property), detail: reference.kind,
                selected: collection.chosenGroup == reference)
        }
        groups.append(GroupChoice(id: "", title: "Nothing", detail: "One list of every task", selected: collection.chosenGroup == nil))
        let status = collection.status
        let open = status.values.filter { status.standing(of: $0) == .open }
        let values = { (list: [String]) in list.isEmpty ? "None" : list.joined(separator: ", ") }
        let field = { (label: String, property: String?) in LabeledValue(label, property ?? "None", verbatim: property != nil) }
        return CollectionPresentation(
            kind: collection.kind, title: collection.label, reference: collection.kind, groupTitle: "Group by", groups: groups,
            statesTitle: "How its states read",
            states: [
                LabeledValue("Suggestion", values(status.proposed), verbatim: true), LabeledValue("Open", values(open), verbatim: true),
                LabeledValue("Done", values(status.done), verbatim: true), LabeledValue("Dropped", values(status.dropped), verbatim: true),
            ],
            fieldsTitle: "Fields the app shows",
            fields: [
                field("Title", collection.title), field("Due", collection.due), field("Due day", collection.dueDay),
                field("Priority", collection.priority), field("Order", collection.order),
            ],
            approval: collection.viewOnly ? changeLine(collection) : readLine(collection, model: model))
    }

    static func approval(_ ask: ApprovalAsk, model: TasksModel) -> ApprovalPresentation {
        let name = model.collection(ask.collection)?.label ?? kindDisplayPlural(ask.collection)
        // A grouping asks to read the group kind; turning a collection on, to change it.
        let message: String
        let refused: String
        if let group = ask.group {
            let groups = model.declarations[group]?.pluralLabel ?? kindDisplayPlural(group)
            message = "Substrate Tasks needs your approval to read your \(groups.lowercasedFirst)."
            refused = "Not approved. \(name) stays ungrouped."
        } else {
            message = "Substrate Tasks needs your approval to change your \(name)."
            refused = "Not approved. \(name) stays view only."
        }
        return ApprovalPresentation(
            collection: ask.collection, message: message, scopes: ask.scopes,
            approve: "Approve", cancel: "Cancel", refused: ask.refused ? refused : nil,
            waiting: ask.answered && !ask.refused)
    }

    // MARK: Questions

    static func confirmation(_ confirmation: Confirmation, model: TasksModel) -> ConfirmationPresentation<Confirmation>? {
        switch confirmation {
        case let .deleteList(id):
            let path = ListSelection.list(id).listPath
            guard let list = model.groups[path] else { return nil }
            // Every task the server's cascade reaches: the list's own, and
            // every step under them, wherever it sits.
            let gone = model.deletedWith(list: path)
            let count = gone.count
            let steps = gone.filter { $0.parent != nil }.count
            let name = list.name.isEmpty ? "this list" : "“\(list.name)”"
            // No promise of a restore: the server's next sweep, within
            // minutes, purges the list and the tasks it owns, and no
            // console page brings a deleted record back.
            var message =
                switch (count, steps) {
                case (0, _): "The list has no tasks."
                case (1, _): "Its 1 task is deleted with it."
                case (_, 0): "Its \(count) tasks are deleted with it."
                default: "Its \(count) tasks, \(steps == 1 ? "1 step" : "\(steps) steps") among them, are deleted with it."
                }
            // The lists inside it are kept, one level up.
            let inside = model.groups.values.filter { $0.kind == list.kind && $0.parent == path }.count
            if inside > 0 {
                let lists = inside == 1 ? "Its 1 list moves" : "Its \(inside) lists move"
                let to = model.parents[path].flatMap { model.groups[$0] }.map { "up to “\($0.name)”" } ?? "to the top level"
                message += " \(lists) \(to)."
            }
            return ConfirmationPresentation(
                question: confirmation, title: "Delete \(name)?", message: message,
                confirm: count == 0 ? "Delete List" : count == 1 ? "Delete List and 1 Task" : "Delete List and \(count) Tasks",
                cancel: "Cancel")
        case let .deleteTask(path):
            guard let task = model.tasks[path] else { return nil }
            // What the server's cascade reaches, by each record's own
            // parent: a loop the tree breaks is counted too.
            let count = model.cascade(of: path).count
            guard count > 0 else { return nil }
            let name = task.name.isEmpty ? "this task" : "“\(task.name)”"
            return ConfirmationPresentation(
                question: confirmation, title: count == 1 ? "Delete \(name) and its step?" : "Delete \(name) and its \(count) steps?",
                message: count == 1 ? "Its 1 step is deleted with it." : "Its \(count) steps are deleted with it, wherever they are.",
                confirm: count == 1 ? "Delete Task and 1 Step" : "Delete Task and \(count) Steps", cancel: "Cancel")
        }
    }

    /// What words are made from.
    struct Words {
        var now: Date
        var calendar: Calendar
        var locale: Locale
        var model: TasksModel
        var state: TasksState

        func due(_ due: Due) -> DueBadge {
            let words = DueWords.words(due, now: now, calendar: calendar, locale: locale)
            return DueBadge(text: words.text, tone: words.tone)
        }

        /// How late a task is: "3 days late", or for one due at a time
        /// earlier today, "Late since 3:00 PM".
        func late(_ due: Due, today: CivilDay) -> String {
            let days = calendar.dateComponents([.day], from: due.day.start(in: calendar), to: today.start(in: calendar)).day ?? 0
            if days >= 1 { return days == 1 ? "1 day late" : "\(days) days late" }
            if let instant = due.instant { return "Late since \(DueWords.time(instant, calendar: calendar, locale: locale))" }
            return "Late"
        }

        /// The group a task is in, as a row names it: its name, "No list",
        /// "Missing", or "Out of reach"; nil where its collection groups by
        /// nothing.
        func groupWords(_ task: TaskItem) -> String? {
            switch task.group {
            case let .record(path)?: model.groups[path]?.name
            case .none?: "No \(model.collection(task.kind)?.group?.label ?? "list")"
            case .missing?: "Missing"
            // Grouped by a kind the grant does not read: out of reach until
            // the owner approves reading it.
            case nil: model.collection(task.kind)?.chosenGroup.map { _ in "Out of reach" }
            }
        }

        func priorityLabel(_ value: String, _ task: TaskItem) -> String? {
            guard let collection = model.collection(task.kind), let priority = collection.priority else { return nil }
            return collection.declaration.label(of: value, in: priority)
        }

        /// How long ago a suggestion was written: "2h ago" on its row, "2
        /// hours ago" on its page; "yesterday", then the day.
        func ago(_ date: Date, short: Bool) -> String {
            let seconds = max(0, now.timeIntervalSince(date))
            let minutes = Int(seconds / 60)
            let hours = minutes / 60
            if minutes < 1 { return "just now" }
            if minutes < 60 { return short ? "\(minutes)m ago" : minutes == 1 ? "1 minute ago" : "\(minutes) minutes ago" }
            if hours < 24, CivilDay(date, in: calendar) == CivilDay(now, in: calendar) || hours < 12 {
                return short ? "\(hours)h ago" : hours == 1 ? "1 hour ago" : "\(hours) hours ago"
            }
            let today = CivilDay(now, in: calendar)
            let day = CivilDay(date, in: calendar)
            if day == today.adding(days: -1, in: calendar) { return "yesterday" }
            return DueWords.dayWords(day, today: today, calendar: calendar, locale: locale)
        }
    }
}
