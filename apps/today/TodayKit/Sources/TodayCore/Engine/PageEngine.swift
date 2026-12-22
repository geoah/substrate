import Foundation
import SubstrateCore

// The pages: the priorities, the list of projects, a project, a person, a
// meeting, a task, the plan, the suggested tasks and every open task. Each
// is made on demand from the day. The page of every update is made with
// the day's own rows of updates (Engine/Since.swift).

extension DayEngine: PageMaking {
    public func page(_ route: TodayRoute) -> PagePresentation {
        switch route {
        case .priorities: return .priorities(prioritiesPage)
        case .projects: return .projects(projectsPage)
        case .plan: return .plan(planPage)
        case .suggested: return .suggested(suggestedPage)
        case .openTasks: return .openTasks(openTasksPage)
        case let .project(id): return day.list(id).map { .project(projectPage($0)) } ?? .missing(MissingPage())
        case let .person(id): return day.person(id).map { .person(personPage($0)) } ?? .missing(MissingPage())
        case let .meeting(id): return day.meeting(id).map { .meeting(meetingPage($0)) } ?? .missing(MissingPage())
        case let .task(id): return day.task(id).map { .task(taskPage($0)) } ?? .missing(MissingPage())
        case .notWithYou: return .notWithYou(notWithYou)
        case .updates: return .updates(updatesPage)
        }
    }

    // MARK: Priorities

    func priorityControl(_ list: ListItem) -> FlagControl {
        let suggestion = flagSuggestion(list.path)
        let changes = suggestion?.flag != nil && suggestion?.flag != list.flag
        return FlagControl(
            stripe: list.flag == nil ? Stripe(suggestion?.flag, suggested: true) : Stripe(list.flag), word: list.flag?.word ?? "Not a priority",
            options: flagOptions(
                selected: list.flag, suggested: changes ? suggestion?.flag : nil, reason: suggestion?.reason, lines: DayEngine.priorityLines
            ) { .setPriority(project: list.id, $0) }, open: changes)
    }

    var prioritiesPage: PrioritiesPage {
        let standings = standings()
        let adds = day.lists.filter { $0.active && $0.flag == nil && flagSuggestion($0.path)?.flag != nil }
        let rest = day.lists.filter { list in list.active && list.flag == nil && !adds.contains { $0.id == list.id } }
        return PrioritiesPage(
            note: "Yours to set, as many as you like, each with a flag. Moss suggests a change when it sees a reason, and nothing changes until you choose.",
            suggestedTitle: adds.isEmpty ? nil : "Moss suggests adding",
            // The list is flat: a project inside another says where it is under its own name, which has the
            // row's width, and not before it on one line that ran to five.
            suggested: adds.map {
                PriorityEntry(
                    id: $0.id, tile: tile($0, suggested: true), name: $0.name, path: within($0), flag: priorityControl($0), opens: .project($0.id))
            },
            entries: priorities.map { list in
                PriorityEntry(
                    id: list.id, tile: tile(list), name: list.name, path: within(list), line: stand(list, in: standings),
                    flag: priorityControl(list),
                    remove: ButtonPresentation(
                        "Remove", role: .destructive, command: .removePriority(project: list.id), said: DayEngine.said("Remove", of: list.name)),
                    opens: .project(list.id))
            },
            add: OptionList(
                .square,
                rest.map { list in
                    OptionRow(
                        id: list.id, name: pathName(list), line: stand(list, in: standings), icon: .tile(tile(list)),
                        command: .togglePriority(project: list.id))
                }), addEmpty: rest.isEmpty ? (day.lists.isEmpty ? "No projects yet." : "Every project is on your list.") : nil)
    }

    // MARK: Projects

    /// What a page of projects reads of each, counted in one pass over the
    /// tasks: how many of its own tasks are open, who waits, its most
    /// pressing open thing, and what is suggested on it.
    struct ProjectFacts {
        /// One open thing of a project and why it presses, lowest first.
        struct Pressing {
            /// 0 urgent, 1 was due, 2 due today, 3 someone is waiting.
            var rank: Int
            /// The earliest first within a rank: what was due longest, who
            /// has waited longest.
            var at: Date
            var line: String
        }

        /// The open tasks of its own, by the list's id: a step is its task's.
        var open: [String: Int] = [:]
        /// Who waits on it, each once, in the order found.
        var waiting: [String: [String]] = [:]
        var pressing: [String: Pressing] = [:]
        /// The lists that hold something urgent and open.
        var urgent: Set<String> = []
        /// The suggestions on it that wait for an answer, and the ones
        /// among them the assistant would drop.
        var suggested: [String: Int] = [:]
        var dropping: [String: Int] = [:]
    }

    func projectFacts() -> ProjectFacts {
        var facts = ProjectFacts()
        func press(_ list: String, _ rank: Int, _ at: Date, _ line: String) {
            if let held = facts.pressing[list], (held.rank, held.at) <= (rank, at) { return }
            facts.pressing[list] = ProjectFacts.Pressing(rank: rank, at: at, line: line)
        }
        func waits(_ task: TaskItem, on list: String) {
            let who = waiters(task)
            guard !who.isEmpty else { return }
            for name in who where !(facts.waiting[list] ?? []).contains(name) { facts.waiting[list, default: []].append(name) }
            press(list, 3, askedAt(task) ?? task.createdAt, "\(Words.list(who)) \(who.count == 1 ? "is" : "are") waiting: \(task.name)")
        }
        for task in day.tasks {
            guard let list = task.list, day.list(list) != nil else { continue }
            if task.isProposed {
                guard correction(of: task) == nil, !putOff(task) else { continue }
                facts.suggested[list, default: 0] += 1
                if drops(task) { facts.dropping[list, default: 0] += 1 } else { waits(task, on: list) }
                continue
            }
            guard task.isOpen else { continue }
            if !isStep(task) { facts.open[list, default: 0] += 1 }
            // What is put off until another day presses on nobody today.
            guard !hidden(task) else { continue }
            if task.urgent {
                facts.urgent.insert(list)
                press(list, 0, task.updatedAt, task.name)
            }
            // When it is due, in the words a row of Next says it in.
            let due = dueWords(task) ?? "Due"
            if let day = task.dueDay, day < self.day.today {
                press(list, 1, day.start(in: calendar, hour: 12), "\(due): \(task.name)")
            } else if let at = task.dueAt, isToday(at) {
                press(list, 2, at, "\(due): \(task.name)")
            } else if task.dueDay == day.today {
                press(list, 2, day.startOfTomorrow, "\(due): \(task.name)")
            }
            waits(task, on: list)
        }
        return facts
    }

    /// "9 open, 1 waiting": how many of a project's own tasks are open and
    /// how many people wait on it. With nothing open, what is suggested on
    /// it. Nil where it holds none of them.
    func counts(_ list: ListItem, in facts: ProjectFacts) -> String? {
        let (open, waiting, suggested) = (facts.open[list.id] ?? 0, facts.waiting[list.id]?.count ?? 0, facts.suggested[list.id] ?? 0)
        var parts: [String] = []
        if open > 0 { parts.append("\(open) open") } else if suggested > 0 { parts.append("\(suggested) suggested") }
        if waiting > 0 { parts.append("\(waiting) waiting") }
        return parts.isEmpty ? nil : parts.joined(separator: ", ")
    }

    /// A project as a row that opens its page: its name, how many of its
    /// tasks are open and how many people wait, and its most pressing open
    /// thing where it has one. A compact one, as a project inside another
    /// stands, is one line: its name and the counts.
    /// - Parameter path: it stands where the projects it is inside are not
    ///   drawn, so its name says them.
    func projectLine(_ list: ListItem, nesting: Nesting = .none, compact: Bool = false, path: Bool = false, facts: ProjectFacts? = nil) -> ProjectLine {
        let facts = facts ?? projectFacts()
        return ProjectLine(
            id: list.id, tile: tile(list), name: path ? pathName(list) : list.name, line: counts(list, in: facts),
            pressing: compact ? nil : facts.pressing[list.id]?.line, pill: facts.urgent.contains(list.id) ? .urgent : nil, stripe: Stripe(list.flag),
            nesting: nesting, compact: compact)
    }

    /// The filter of the list of projects, as the device holds it: the
    /// ones that need the owner until another is chosen.
    var projectsFilter: ProjectsFilter { day.drafts.filters.projects ?? .needs }

    /// The projects a filter lists.
    func listed(_ filter: ProjectsFilter, in facts: ProjectFacts) -> [ListItem] {
        switch filter {
        case .needs: day.lists.filter { $0.active && facts.pressing[$0.id] != nil }
        case .open: day.lists.filter { $0.active && (facts.open[$0.id] ?? 0) > 0 }
        case .flagged: day.lists.filter { $0.active && $0.flag != nil }
        case .all: day.lists.filter(\.active)
        case .closed: day.lists.filter { !$0.active && ((facts.open[$0.id] ?? 0) > 0 || (facts.suggested[$0.id] ?? 0) > 0) }
        }
    }

    /// Some projects as the lines of a tree: each under the nearest of them
    /// above it, and one with none of them above it at the top, named with
    /// its path where it is inside a project that is not listed. The
    /// flagged ones first, in flag order, then the rest by name: at the
    /// top a project counts by the best flag in its branch, so a flag
    /// counts wherever in the tree it is.
    func projectTree(_ listed: [ListItem], facts: ProjectFacts) -> [ProjectLine] {
        let ordered = listed.sorted { (rank($0.flag), $0.name.lowercased(), $0.id) < (rank($1.flag), $1.name.lowercased(), $1.id) }
        let shown = Set(ordered.map(\.id))
        let tree = Tree(ordered.map { list in (list.id, lists.ancestors(of: list.id).first(where: shown.contains)) })
        func best(_ id: String) -> Int { ([id] + tree.descendants(of: id)).compactMap { day.list($0) }.map { rank($0.flag) }.min() ?? 3 }
        let roots = tree.roots.compactMap(day.list).sorted { (best($0.id), $0.name.lowercased(), $0.id) < (best($1.id), $1.name.lowercased(), $1.id) }
        return roots.flatMap { root in
            tree.branch(root.id).compactMap { id, depth -> ProjectLine? in
                guard let list = day.list(id) else { return nil }
                let inside = tree.children[id]?.count ?? 0
                let fold =
                    inside == 0
                    ? nil
                    : Disclosure(
                        key: "project:" + id, count: Words.things(inside, "project") + " inside", show: "Show projects inside",
                        hide: "Hide projects inside", short: String(inside))
                return projectLine(
                    list, nesting: Nesting(under: tree.ancestors(of: id).reversed().map { "project:" + $0 }, disclosure: fold), compact: depth > 0,
                    path: depth == 0, facts: facts)
            }
        }
    }

    /// What a screen reader is told of the line that opens the priorities
    /// while the assistant suggests a change there: the eye has the
    /// assistant's mark for it.
    static let prioritiesSuggestedHint = "Moss suggests a change. It opens the page where they are set, and nothing changes until you choose."

    /// "Priorities, 4": the first line of the list of projects, which
    /// opens the page where the priorities are set. The day draws none of
    /// them: they are looked up, not worked from. It names them and then
    /// says how many projects are flagged, as every line that stands for
    /// items does, and "Priorities" alone where none is. Where the
    /// assistant suggests a change of flag (another flag for a flagged
    /// project, or a flag for one that has none) the line is led by the
    /// assistant's mark, and nothing changes until the owner chooses on
    /// that page. Nil in a repository with no project to flag.
    var prioritiesLine: DayLine? {
        guard !day.lists.isEmpty else { return nil }
        let flagged = priorities.count
        let suggests = day.lists.contains { list in
            guard list.active, let flag = flagSuggestion(list.path)?.flag else { return false }
            return flag != list.flag
        }
        return DayLine(
            id: "priorities", glyph: suggests ? .moss : .edit, title: flagged > 0 ? Words.counted("Priorities", flagged) : "Priorities",
            hint: suggests ? DayEngine.prioritiesSuggestedHint : nil, opens: .page(.priorities))
    }

    /// The projects under a filter and a search field: what the filter
    /// lists as a tree, and every project on its own for the search.
    var projectsPage: ProjectsPage {
        let facts = projectFacts()
        let chosen = projectsFilter
        let rows = DayEngine.choices(
            ProjectsFilter.allCases.map { filter in
                OptionRow(
                    id: filter.rawValue, name: filter.name, selected: filter == chosen, count: String(listed(filter, in: facts).count),
                    command: .filter(.projects(filter)))
            })
        let shown = listed(chosen, in: facts)
        let reach = listed(.all, in: facts) + listed(.closed, in: facts)
        let empty: String? =
            day.lists.isEmpty
            ? "No projects yet."
            : shown.isEmpty
                ? [
                    ProjectsFilter.needs: "No project needs you now.", .open: "No project has an open task.", .flagged: "No project is flagged.",
                    .all: "No project is open.", .closed: "No closed project holds open work.",
                ][chosen] : nil
        return ProjectsPage(
            priorities: prioritiesLine, filter: Door(id: "show", label: "Show", value: chosen.name, options: OptionList(.round, rows)),
            lines: projectTree(shown, facts: facts),
            everything: reach.map { projectLine($0, path: true, facts: facts) }.sorted { ($0.name.lowercased(), $0.id) < ($1.name.lowercased(), $1.id) },
            empty: empty)
    }

    // MARK: A project

    /// How many of a project's tasks its page lists before the rest are
    /// asked for.
    static let projectTasksShown = 10

    /// The filter of a project's tasks, as the device holds it: the open
    /// ones until another is chosen.
    func tasksFilter(_ list: ListItem) -> TasksFilter { day.drafts.filters.tasks[list.id] ?? .open }

    /// When a task is due, for the order of a project's list: its time,
    /// else its day, else never.
    func dueDate(_ task: TaskItem) -> Date { task.dueAt ?? task.dueDay?.start(in: calendar) ?? .distantFuture }

    /// A task's one line on a page: why it matters where its record says,
    /// else when it is due, with a real date, or until when it is put off
    /// (`moved`: left out on the task's own page, where "When" says it).
    /// Nil where it has none of them.
    func pageLine(_ task: TaskItem, moved shown: Bool = true) -> String? {
        switch task.status {
        case .done: return finishedWords(task)
        case .abandoned: return DayEngine.wontDoWords
        case .proposed: return (shown ? comesBack(task) : nil) ?? "A suggestion, not answered yet"
        case .open: break
        }
        if let reason = task.reason { return Words.fragment(reason) }
        if addedToday(task) { return addedWords(task) }
        // When it is due, in the words a row of Next says it in; else when it comes back.
        return dueWords(task) ?? (shown ? comesBack(task) : nil)
    }

    /// The tick that ends a task's line: open, it finishes the task;
    /// filled, on one that is done, it takes that back.
    func tick(_ task: TaskItem) -> ButtonPresentation? {
        switch task.status {
        case .open: ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .secondary, command: .done(task.id))
        case .done: ButtonPresentation("Open again", glyph: .done, iconOnly: true, role: .primary, command: .reopen(task.id))
        case .proposed, .abandoned: nil
        }
    }

    /// A task with its steps under it, as lines of a project's page, each
    /// with its tick. A step's line says only what dates it or flags it.
    func pageBranch(_ task: TaskItem) -> [TaskLine] {
        taskBranch(task).map { line in
            var line = line
            guard let step = day.task(line.id) else { return line }
            line.line = line.nesting.depth == 0 || dated(step) ? pageLine(step) : nil
            line.tick = tick(step)
            line.menu = rowMenu(step)
            // Its filled tick says it is done: the mark that leads its line stays a task's, and is not a second tick.
            if line.tick != nil, line.glyph == .done {
                line.glyph = .task
                line.done = true
            }
            return line
        }
    }

    /// A project's description as its page draws it: as Markdown the
    /// kit's text reads, and for a long one its opening words and the
    /// button that shows all of it, "Show all, 1,526 words".
    func description(_ list: ListItem) -> (text: String, brief: Brief?)? {
        guard let summary = list.summary else { return nil }
        let text = Words.blocks(summary, under: list.name)
        guard !text.isEmpty else { return nil }
        let lines = text.split(separator: "\n").count
        guard Words.letters(text) > Words.descriptionWholeLimit || lines > Words.descriptionWholeLines else { return (text, nil) }
        return (
            text,
            Brief(
                text: Words.excerpt(text, limit: Words.descriptionOpeningLimit),
                more: "Show all, \(Words.grouped(Decimal(Words.wordCount(text)))) words")
        )
    }

    private func coordinate(_ page: inout ProjectPage, list: ListItem, tasks: [TaskItem]) {
        let active = tasks.filter { ($0.isOpen || $0.isProposed) && ($0.notBefore ?? .distantPast) <= now }
            .sorted { $0.id < $1.id }
        var linked: [String: [TaskItem]] = [:]
        for task in active {
            guard let card = workCard(task, in: attachments(forTarget: task.path)), card.status == .ready else { continue }
            for path in Set(card.links.compactMap(\.record)) where path.hasPrefix(TodayKinds.session + "/") {
                linked[path, default: []].append(task)
            }
        }
        let mine = sessions.filter { session in
            if let project = session.list { return project == list.id }
            return linked[session.path] != nil
        }
        var blockers: [String: [String]] = [:]
        var context: [String] = []
        for session in mine where session.state != .finished {
            let targets = linked[session.path] ?? []
            for task in targets where session.state == .running || session.state == .waiting {
                blockers[task.id, default: []].append(session.name)
            }
            let paths = targets.map(\.path).joined(separator: ", ")
            context.append("\(session.path) (\(session.state.rawValue)) \(paths)")
        }
        for task in active {
            if let proposal = closureRequest(for: task) {
                guard proposal.targetVersion == nil || proposal.targetVersion == task.version else { continue }
                page.decisions.append(
                    .init(
                        id: proposal.id, task: task.id, title: task.name,
                        detail: proposal.closingStatus == "done" ? "Review proposed completion" : "Review proposed closure"))
            } else if let names = blockers[task.id], names.count > 1 {
                page.decisions.append(
                    .init(
                        id: "overlap:" + task.id, task: task.id, title: task.name,
                        detail: "Choose which session to continue. " + names.sorted().joined(separator: ", ")))
            }
        }
        let decisions = page.decisions.prefix(8).map { TodayKinds.task + "/" + $0.task }
        let scope = (decisions + context.sorted().prefix(12)).joined(separator: "\n")
        page.coordinationDraft = """
            Check \(list.path) and its current tasks and sessions. Show me questions, failures and proposals first. For overlapping work, ask me which session to continue. Suggest changes for review and cite the evidence. Never start, message or close anything without approval.
            \(scope)
            """.trimmingCharacters(in: .whitespacesAndNewlines)

        func rank(_ state: AgentSession.State) -> Int {
            switch state {
            case .waiting: 0
            case .running: 1
            case .finished, .failed: 2
            }
        }
        page.workSessions =
            mine
            .sorted {
                let firstRank = rank($0.state)
                let secondRank = rank($1.state)
                if firstRank != secondRank { return firstRank < secondRank }
                return ($0.lastActive ?? .distantPast, $0.id) > ($1.lastActive ?? .distantPast, $1.id)
            }
            .map { session in
                var row = sessionRow(session)
                row.tasks = (linked[session.path] ?? []).map { .init(id: $0.id, title: $0.name) }
                return row
            }
    }

    func projectPage(_ list: ListItem) -> ProjectPage {
        let facts = projectFacts()
        let mine = day.tasks.filter { $0.list == list.id }
        // Its own tasks, each with its steps under it: a step stands under its task, whatever list it names.
        let own = mine.filter { !isStep($0) }
        // The owner's flags first, then when each is due, then the most recent; what is urgent is not the
        // owner's to set, and leads.
        let open = own.filter(\.isOpen).sorted {
            ($0.urgent ? 0 : 1, rank($0.shownFlag), dueDate($0), $1.createdAt, $0.id) < (
                $1.urgent ? 0 : 1, rank($1.shownFlag), dueDate($1), $0.createdAt, $1.id
            )
        }
        let done = own.filter { $0.status == .done }.sorted {
            ($1.completedAt ?? $1.updatedAt, $1.id) < ($0.completedAt ?? $0.updatedAt, $0.id)
        }
        let chosen = tasksFilter(list)
        let sizes: [TasksFilter: Int] = [.open: open.count, .done: done.count, .all: open.count + done.count]
        let shown: [TaskItem] =
            switch chosen {
            case .open: open
            case .done: done
            case .all: open + done
            }
        let first = Array(shown.prefix(DayEngine.projectTasksShown))
        let later = Array(shown.dropFirst(DayEngine.projectTasksShown))
        let noun = [TasksFilter.open: " open", .done: " done", .all: ""][chosen] ?? ""
        // With nothing done there is nothing to filter: the list is its open tasks, and no line says so.
        let filter: Door? =
            done.isEmpty && chosen == .open
            ? nil
            : Door(
                id: "tasks", label: "Show", value: chosen.name,
                options: OptionList(
                    .round,
                    DayEngine.choices(
                        TasksFilter.allCases.map { filter in
                            OptionRow(
                                id: filter.rawValue, name: filter.name, selected: filter == chosen, count: String(sizes[filter] ?? 0),
                                command: .filter(.tasks(project: list.id, filter)))
                        })))
        let empty: String? =
            !shown.isEmpty ? nil : filter == nil ? "No task here yet." : chosen == .done ? "Nothing is done here yet." : "Nothing is open here."
        let described = description(list)
        let above = lists.parents[list.id].flatMap(day.list)
        let inside = (projects.children[list.id] ?? []).compactMap(day.list)
        let timeline = timeline(list, done: mine.filter { $0.status == .done && ($0.completedAt.map(isToday) ?? false) })
        // The meetings still ahead today that a task of the project is tied to by its dossier: no meeting is
        // joined to a project by who is in it.
        let coming = todaysMeetings.filter { meeting in meeting.end > now && tasks(of: meeting).contains { $0.list == list.id } }
        let livingBrief = projectBrief(for: list)
        let hasProjectBriefAddon = !(day.discovery.projectBriefKind ?? "").isEmpty || livingBrief != nil
        let refreshBrief: ButtonPresentation? =
            hasProjectBriefAddon
            ? ButtonPresentation(
                livingBrief?.status == .requested ? "Refreshing…" : "Refresh brief",
                glyph: .moss, role: .quiet, command: .refreshProjectBrief(project: list.id))
            : nil
        let comingIDs = Set(coming.map(\.id))
        var projectClashes = livingBrief?.clashes ?? []
        for clash in calendarClashes() where comingIDs.contains(clash.first.id) || comingIDs.contains(clash.second.id) {
            let entry = ProjectBrief.CalendarClash(
                title: clash.first.title, withTitle: clash.second.title,
                start: clash.start, end: clash.end, path: clash.first.path, withPath: clash.second.path)
            if !projectClashes.contains(where: { $0.title == entry.title && $0.withTitle == entry.withTitle && $0.start == entry.start }) {
                projectClashes.append(entry)
            }
        }
        var page = ProjectPage(
            id: list.id, tile: tile(list), name: list.name,
            within: above.map { ButtonPresentation(pathName($0) + " \u{203A}", role: .quiet, opens: .project($0.id)) }, flag: priorityControl(list),
            summary: described?.text, brief: described?.brief, filter: filter, tasks: first.flatMap(pageBranch), rest: later.flatMap(pageBranch),
            more: later.isEmpty ? nil : "\(later.count) more\(noun)", empty: empty,
            meetings: coming.isEmpty ? nil : "\(coming.count) \(coming.count == 1 ? "meeting" : "meetings") today",
            coming: coming.map(meetingLine), suggested: suggestedDoor(list, facts: facts),
            inside: inside.isEmpty ? nil : "\(inside.count) \(inside.count == 1 ? "project" : "projects") inside",
            projects: inside.flatMap { projectBranch($0, under: list.id, facts: facts, compact: true) },
            happened: timeline.first?.day.map { "What happened, \($0)" }, timeline: timeline,
            moss: mossBox(.project(list.id), about: list.name, named: list.name, asks: ["What should I do next here?", "What changed this week?"]),
            livingBrief: livingBrief, refreshBrief: refreshBrief,
            openPRs: livingBrief?.openPRs ?? [], activeThreads: livingBrief?.activeThreads ?? [],
            keyDocs: livingBrief?.keyDocs ?? [], clashes: projectClashes)
        coordinate(&page, list: list, tasks: mine)
        return page
    }

    /// A meeting of today as a line that opens its page: its name, and
    /// when it is, in real times.
    func meetingLine(_ meeting: Meeting) -> MeetingLine {
        MeetingLine(
            id: meeting.id, title: meeting.title, line: "\(clock(meeting.start)) to \(clock(meeting.end))" + (meeting.start <= now ? ", on now" : ""))
    }

    /// "1 suggested, Lena is waiting": the suggested tasks of one project,
    /// as the line of its page that opens their page narrowed to it. Nil
    /// where none waits for an answer.
    func suggestedDoor(_ list: ListItem, facts: ProjectFacts) -> ButtonPresentation? {
        let suggested = facts.suggested[list.id] ?? 0
        guard suggested > 0 else { return nil }
        let dropping = facts.dropping[list.id] ?? 0
        let waiting = facts.waiting[list.id] ?? []
        var words = "\(suggested) suggested"
        // Who waits on its open tasks is said on those: here, who waits on what is suggested.
        let asking = toAnswer.filter { $0.list == list.id }.flatMap(waiters)
        let who = waiting.filter(asking.contains)
        if who.count == 1 {
            words += ", \(who[0]) is waiting"
        } else if who.count == 2 {
            words += ", \(who[0]) and \(who[1]) are waiting"
        } else if who.count > 2 {
            words += ", \(who.count) people are waiting"
        } else if dropping == suggested {
            words += ", Moss would drop \(suggested == 1 ? "it" : "them")"
        }
        return ButtonPresentation(words, role: .quiet, command: .filter(.suggestedFrom(project: list.id)), opens: .suggested)
    }

    // MARK: What happened on a project

    /// What happened on a project, the newest first, in one order by time.
    /// The first line of each day says the day as a date, and a line
    /// written from a record has one link: its page at the source, named
    /// for where that is ("Slack, #api-reliability"), else the record.
    func timeline(_ list: ListItem, done: [TaskItem]) -> [TimelineLine] {
        var entries: [(at: Date, line: TimelineLine)] = []
        // A line is named by when it happened, so it keeps its place when a newer one arrives above it.
        var taken: Set<String> = []
        for item in day.digests.first(where: { $0.key == list.id })?.items ?? [] where item.at <= now {
            var id = "d-\(Int(item.at.timeIntervalSince1970))"
            while !taken.insert(id).inserted { id += "+" }
            var line = line(item, id: id)
            line.links = link(to: origin(item))
            entries.append((item.at, line))
        }
        for task in done {
            guard let at = task.completedAt else { continue }
            entries.append((at, TimelineLine(id: "t-" + task.id, time: clock(at), who: "You", text: "finished: \(task.name).")))
        }
        entries.sort { ($0.at, $0.line.id) > ($1.at, $1.line.id) }
        var last: Date?
        return entries.map { entry in
            var line = entry.line
            let start = calendar.startOfDay(for: entry.at)
            if start != last { line.day = Words.date(entry.at, now: now, calendar) }
            last = start
            return line
        }
    }

    /// The one link of a line written from a record: its page at the
    /// source, titled with where that is, else the record itself.
    func link(to path: String?) -> [SourceLink] {
        let links = day.links(for: path)
        guard var page = links.first(where: { $0.id == "source" }) else { return Array(links.prefix(1)) }
        if let place = day.source(of: path) { page.title = place }
        return [page]
    }

    // MARK: A person

    func personPage(_ person: Person) -> PersonPage {
        let mine = day.tasks.filter { $0.people.contains(person.path) }
        let meetings = todaysMeetings.filter { meeting in meeting.end > now && people(meeting).contains { $0.person?.path == person.path } }
        let open = mine.filter(\.isOpen)
        return PersonPage(
            id: person.path, badge: person.badge, name: person.name, sees: meetings.first.map { "You see \(person.short) at \(clock($0.start))." },
            tasksTitle: "Tasks with \(person.short)",
            // Each ends with its tick, and says why it matters or when it is due, as on a project's page.
            tasks: open.map { task in
                var line = taskLine(task)
                line.line = pageLine(task)
                line.tick = tick(task)
                line.menu = rowMenu(task)
                return line
            }, tasksEmpty: open.isEmpty ? "No open task involves \(person.short)." : nil,
            // One the owner put off is not asked about before it is back.
            suggested: mine.filter { $0.isProposed && !putOff($0) }.compactMap(listedSuggestion), meetings: meetings.map(meetingLine),
            moss: mossBox(
                .person(person.path), about: person.short, named: person.short,
                asks: ["What is open between us?", "Draft a message to \(person.short)"]))
    }

    // MARK: A meeting and a task

    func meetingPage(_ meeting: Meeting) -> MeetingPage {
        let when: String =
            if meeting.end <= now {
                isToday(meeting.start) ? "over" : "\(dated(meeting.start)), over"
            } else if meeting.start <= now {
                "now"
            } else if isToday(meeting.start) {
                Words.until(meeting.start, now: now)
            } else {
                dated(meeting.start)
            }
        return MeetingPage(
            id: meeting.id, eyebrow: "\(clock(meeting.start)) to \(clock(meeting.end)), \(when)", title: meeting.title, card: meetingCard(meeting),
            recordPath: meeting.path)
    }

    func taskPage(_ task: TaskItem) -> TaskPage {
        var eyebrow: String?
        if task.status == .done { eyebrow = finishedWords(task) }
        if task.status == .abandoned { eyebrow = DayEngine.wontDoWords }
        let line = task.isOpen ? pageLine(task, moved: false) : reason(task)
        // The line under the title says when it was due: the pill that says the same day goes.
        var card = DayEngine.saidOnce(taskCard(task), under: line)
        // The line above the title already says when it was done.
        if task.status == .done { card.said = nil }
        // Answered from here, its reply says when it was sent, which is when it was done: said once, by the reply.
        if task.status == .done, let done = task.completedAt, let sent = day.starts.receipts(of: task.id).last(where: { $0.state == .sent }),
            card.reply?.sent != nil, clock(sent.at) == clock(done), calendar.isDate(sent.at, inSameDayAs: done)
        {
            eyebrow = nil
        }
        let told = task.isProposed ? toldItem(task, alone: true) : nil
        // What was said about the suggestion is drawn with its answer once: not again in the box under it.
        if let answered = told?.told?.answer { card.moss?.exchanges.removeAll { $0.id == answered.id } }
        var suggestion = task.isProposed ? told ?? start(suggestedItem(task, own: true, whole: true), task) : nil
        // When it was said is said once. The line over its quoted ask says who said it and when: where that is
        // the moment its words were heard, no line under the title says the moment again. Who it is with is its
        // chip's, and where it is from its links'.
        if let ask = suggestion?.reply?.ask, ask.quote != nil, ask.line != nil, let at = askedAt(task),
            task.originAt.map({ dateTime($0) == dateTime(at) }) ?? true
        {
            suggestion?.origin = ""
        }
        // A step is added where the repository's tasks can hold one, to a task still open or suggested.
        if task.isOpen || task.isProposed, told == nil, day.discovery.steps, day.discovery.holds(TodayKinds.task) { card.addStep = StepField(task: task.id) }
        return TaskPage(
            // An open task's day is said as its date here, as on its project's page; the day's rows name the day.
            // A finished task's mark is its filled tick, which opens it again: the glyph that leads its title stays a
            // task's, and is no second tick.
            id: task.id, eyebrow: eyebrow, glyph: .task, title: task.name, line: line, stripe: stripe(task),
            // Its title ends with its tick, as its row does: empty while it is open, where it finishes the task
            // (a suggested task's answers it "Done"); filled once it is done, where it opens it again.
            tick: task.isProposed ? (told == nil ? suggestedTick(task) : nil) : tick(task),
            within: parent(of: task).map { ButtonPresentation("In \($0.name)", role: .quiet, opens: .task($0.id)) }, card: card,
            suggestion: suggestion)
    }
}
