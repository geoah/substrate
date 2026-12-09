import Foundation
import SubstrateCore

/// The order of the day, and every rule of the design, as pure functions of
/// a `Day`: nothing here reads a clock, a device or the network, so a test
/// pins each rule by value and a fixture is the engine run at a fixed
/// instant.
public struct DayEngine: Sendable {
    public let day: Day
    /// Each project's initials, by the list's id: no two alike.
    let initials: [String: String]
    /// Every list under the list it names (`parent`), the closed ones too:
    /// what a project's path is read from.
    let lists: Tree
    /// The open projects as the pages draw them: each under the nearest
    /// open project above it, siblings in flag order and then by name.
    let projects: Tree
    /// Every task under the task it is a step of, siblings by `position`.
    let steps: Tree

    public init(_ day: Day) {
        self.day = day
        initials = DayEngine.initials(day.lists)
        lists = Tree(day.lists.map { ($0.id, $0.parent) })
        projects = DayEngine.projects(day.lists, lists: lists)
        steps = DayEngine.steps(day.tasks)
    }

    /// The initials each project is drawn by. Two projects never share
    /// them: the flagged ones choose first, in flag order, then the rest by
    /// name, and one whose initials are taken is drawn by two letters of
    /// its own that no project before it took (`Words.letters`).
    static func initials(_ lists: [ListItem]) -> [String: String] {
        let order = lists.sorted {
            (!$0.active ? 1 : 0, $0.flag?.rank ?? 3, $0.name.lowercased(), $0.id) < (!$1.active ? 1 : 0, $1.flag?.rank ?? 3, $1.name.lowercased(), $1.id)
        }
        var taken: Set<String> = []
        var out: [String: String] = [:]
        for list in order {
            let mine = Words.letters(list.name, taken: taken)
            taken.insert(mine)
            out[list.id] = mine
        }
        return out
    }

    var now: Date { day.now }
    var calendar: Calendar { day.calendar }

    // MARK: Marks

    func tile(_ list: ListItem, suggested: Bool = false) -> Tile {
        Tile(initials: initials[list.id] ?? Words.initials(list.name, last: false), hue: Words.hue(list.id), suggested: suggested)
    }

    func chip(_ listID: String?, suggested: Bool = false) -> ProjectChip? {
        guard let list = day.list(listID) else { return nil }
        return ProjectChip(id: list.id, name: list.name, tile: tile(list, suggested: suggested), suggested: suggested)
    }

    func clock(_ date: Date) -> String { Words.clock(date, calendar) }

    func isToday(_ date: Date) -> Bool { date >= day.startOfToday && date < day.startOfTomorrow }

    /// The people a task involves, as chips: "for Tomas".
    func people(_ task: TaskItem) -> [PersonChip] {
        task.people.compactMap { path in day.person(path).map { PersonChip(id: $0.path, label: "for \($0.short)", badge: $0.badge) } }
    }

    // MARK: Suggestions on what exists

    /// The open request that suggests a flag for a record.
    func flagSuggestion(_ path: String) -> Suggestion? { day.suggestions.first { $0.target == path && $0.flag != nil } }

    /// The open request that suggests a project for a task.
    func listSuggestion(_ path: String) -> Suggestion? { day.suggestions.first { $0.target == path && $0.list != nil } }

    // MARK: Flags

    static let flagLines: [Flag: String] = [
        .high: "First in the order of the day.", .medium: "After what is flagged High.", .low: "Last, after what is flagged Medium.",
    ]
    static let priorityLines: [Flag: String] = [
        .high: "First in Updates, and in what Moss suggests.", .medium: "After what is flagged High.",
        .low: "Last, after what is flagged Medium.",
    ]
    static let urgentRule =
        "Urgent is above High. Only Moss, an automation or the API can set it. You can take it off, and you cannot put it on."

    /// The three options of a flag. `selected` is drawn filled; `suggested`
    /// carries the pill and `reason`. Urgent is never one of them.
    func flagOptions(
        selected: Flag?, suggested: Flag?, reason: String?, lines: [Flag: String] = DayEngine.flagLines, command: (Flag) -> TodayCommand
    ) -> OptionList {
        OptionList(
            .round,
            Flag.allCases.map { flag in
                OptionRow(
                    id: flag.rawValue, name: flag.word, line: lines[flag], selected: selected == flag, suggested: suggested == flag,
                    reason: suggested == flag ? reason : nil, stripe: Stripe(flag), command: command(flag))
            })
    }

    /// The flag a task is ordered by: while its flag list is open, the one
    /// it had when the list was opened.
    func orderFlag(_ task: TaskItem) -> Flag? {
        if day.drafts.heldNone.contains(task.id) { return nil }
        return day.drafts.held[task.id] ?? task.shownFlag
    }

    func rank(_ flag: Flag?) -> Int { flag?.rank ?? 3 }

    /// A task's stripe: its flag, hollow while it is only what the
    /// assistant suggests (a suggested task's, or an open request's).
    func stripe(_ task: TaskItem) -> Stripe {
        if let flag = task.shownFlag { return Stripe(flag, suggested: task.isProposed) }
        if let suggested = flagSuggestion(task.path)?.flag { return Stripe(suggested, suggested: true) }
        return .none
    }

    func flagControl(_ task: TaskItem) -> FlagControl {
        let suggestion = flagSuggestion(task.path)
        var notes: [String] = []
        if task.urgent { notes.append(DayEngine.urgentRule + " Choosing a flag here takes urgent off.") }
        if day.drafts.held[task.id] != nil || day.drafts.heldNone.contains(task.id) { notes.append("The order follows when you close this.") }
        let own = task.urgent || task.isProposed ? nil : task.flag
        return FlagControl(
            stripe: stripe(task), word: task.urgent ? "Urgent" : task.shownFlag?.word ?? "No flag yet",
            options: flagOptions(selected: own, suggested: suggestion?.flag ?? (task.isProposed ? task.flag : nil), reason: suggestion?.reason) {
                .setFlag(task: task.id, $0)
            }, notes: notes)
    }

    // MARK: The priorities

    /// The projects the owner has flagged, in flag order, then by name.
    var priorities: [ListItem] {
        day.lists.filter { $0.active && $0.flag != nil }.sorted { (rank($0.flag), $0.name.lowercased()) < (rank($1.flag), $1.name.lowercased()) }
    }

    /// A project's place among the priorities, for sorting; unflagged last.
    func priorityOrder(_ listID: String?) -> Int { priorities.firstIndex { $0.id == listID } ?? Int.max }

    // MARK: Which tasks are today's

    /// Whether the plan of today was saved.
    var planSaved: Bool { day.plan?.savedAt != nil }

    /// A task hidden until later: its `notBefore` is after today.
    func hidden(_ task: TaskItem) -> Bool { (task.notBefore ?? .distantPast) >= day.startOfTomorrow }

    /// The tasks in the order of the day: what the saved plan ticked, what
    /// is due today, what the owner typed today, what was moved to today,
    /// and anything urgent. Before a plan is saved, what is due and what was
    /// typed.
    var todaysTasks: [TaskItem] {
        let picked = Set(planSaved ? day.plan?.picked ?? [] : [])
        let added = Set(day.notes.added)
        return day.tasks.filter { task in
            guard task.isOpen, !hidden(task) else { return false }
            if picked.contains(task.path) || added.contains(task.id) || task.urgent { return true }
            if let due = task.dueDay, due == day.today { return true }
            if let due = task.dueAt, isToday(due) { return true }
            if let moved = task.notBefore, isToday(moved) { return true }
            return false
        }
    }

    /// How many tasks are still to do today, as a widget says how the day
    /// stands ("3 tasks left", "2 of 6 tasks done"): the tasks in the order
    /// of the day and what cannot wait, each once. It is counted over the
    /// day, as it was before the day led with Next, and never over the
    /// rows Next draws, which are seven at most. But never fewer than the
    /// tasks Next shows (`shown`), so a widget lists no task that it does
    /// not count: before the plan is saved Next can hold more tasks than
    /// today has, flagged ones that are not due today. An open task alone:
    /// a suggested task is no task of the owner's until it is made one.
    func tasksAhead(with shown: Set<String> = []) -> Int {
        max(Set(todaysTasks.map(\.id)).union(interrupting.map(\.id)).count, shown.count)
    }

    /// The suggested tasks still waiting for an answer. One the owner
    /// answered in words is with the assistant, and is not asked again.
    var proposed: [TaskItem] { day.tasks.filter { $0.isProposed && correction(of: $0) == nil } }

    /// Whether the assistant would drop a suggestion: its check found it a
    /// task already, done, or not the owner's (`Advice.drops`).
    func drops(_ task: TaskItem) -> Bool { advice(task)?.drops ?? false }

    /// The suggestions to answer: the ones waiting that the assistant
    /// would not drop.
    var toAnswer: [TaskItem] { proposed.filter { !drops($0) } }

    /// The ones waiting that the assistant would drop: one closed group at
    /// the end of their page, each with every option still there.
    var wouldDrop: [TaskItem] { proposed.filter(drops) }

    // MARK: Urgent

    enum UrgentState: Equatable {
        /// It interrupts.
        case checked
        /// It waits in Updates, in its project's row.
        case held
        /// Nobody checked it: it waits, then interrupts.
        case unchecked(interrupts: Bool)
    }

    func urgentState(_ task: TaskItem) -> UrgentState? {
        guard task.urgent, task.isOpen else { return nil }
        if day.notes.urgentTaken[task.id] != nil { return .checked }
        if day.notes.urgentLeft[task.id] != nil { return .held }
        if task.setBy == .assistant || task.setBy == .owner || task.checkedAt != nil { return .checked }
        if task.heldAt != nil { return .held }
        return .unchecked(interrupts: now.timeIntervalSince(task.updatedAt) >= day.preference.urgentWait)
    }

    /// The urgent things that lead the pane now.
    var interrupting: [TaskItem] {
        day.tasks.filter { task in
            switch urgentState(task) {
            case .checked?, .unchecked(interrupts: true)?: true
            default: false
            }
        }.sorted { $0.updatedAt < $1.updatedAt }
    }

    /// The urgent things that wait in Updates, each in its project's row.
    var waitingUrgent: [TaskItem] {
        day.tasks.filter { task in
            switch urgentState(task) {
            case .held?, .unchecked(interrupts: false)?: true
            default: false
            }
        }
    }

    /// The next instant the pane changes without a record changing: a
    /// minute boundary while something counts down, or the moment an
    /// unchecked urgent mark starts to interrupt.
    public var nextChange: Date {
        var next = calendar.date(byAdding: .minute, value: 1, to: calendar.date(bySetting: .second, value: 0, of: now) ?? now) ?? now.addingTimeInterval(60)
        if next <= now { next = now.addingTimeInterval(60) }
        for task in day.tasks {
            if case .unchecked(interrupts: false)? = urgentState(task) {
                next = min(next, task.updatedAt.addingTimeInterval(day.preference.urgentWait))
            }
        }
        for action in upcomingScheduledActions(includeDisabled: true) where action.runAt > now && action.runAt < .distantFuture {
            next = min(next, action.runAt)
        }
        return next
    }

    // MARK: Chief of Staff Project Briefs, Scheduled Actions & Clashes

    /// Living project brief for a list, if present.
    public func projectBrief(for list: ListItem) -> ProjectBrief? {
        day.projectBrief(for: list.id)
    }

    /// Emergent project brief (`id == "emergent"`), if present.
    public func emergentBrief() -> ProjectBrief? {
        day.emergentProjectBrief
    }

    /// Scheduled actions bound to a task (`subject == task.path`, matching all or pending states).
    public func scheduledActions(for task: TaskItem, onlyScheduled: Bool = false) -> [ScheduledActionItem] {
        let matching = day.scheduledActions(for: task.path)
        return onlyScheduled ? matching.filter { $0.state == .scheduled } : matching
    }

    /// Upcoming scheduled actions across the workspace, earliest `runAt` first.
    public func upcomingScheduledActions(includeDisabled: Bool = false) -> [ScheduledActionItem] {
        day.scheduledActions.filter { action in
            action.isScheduledOrRunning && (includeDisabled || action.enabled)
        }
    }

    /// Overlapping meetings in today's schedule.
    public func calendarClashes() -> [(first: Meeting, second: Meeting, start: Date, end: Date)] {
        let timed = todaysMeetings
        guard timed.count > 1 else { return [] }
        var out: [(first: Meeting, second: Meeting, start: Date, end: Date)] = []
        for i in timed.indices {
            for j in timed.index(after: i) ..< timed.endIndex {
                let first = timed[i]
                let second = timed[j]
                guard DayEngine.shareTime(first, second) else { continue }
                let overlapStart = max(first.start, second.start)
                let overlapEnd = min(first.end, second.end)
                out.append((first: first, second: second, start: overlapStart, end: overlapEnd))
            }
        }
        return out
    }
}
