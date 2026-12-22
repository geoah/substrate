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

    // Precomputed O(1) lookup indices built once per DayEngine instance.
    let listsByID: [String: ListItem]
    let tasksByID: [String: TaskItem]
    let activeLists: [ListItem]
    /// The projects the owner has flagged, in flag order, then by name.
    let priorities: [ListItem]
    let priorityOrderByListID: [String: Int]
    let relationsByPath: [String: [MemoryRelation]]
    let closureSuggestionsByTarget: [String: Suggestion]
    let flagSuggestionsByTarget: [String: Suggestion]
    let listSuggestionsByTarget: [String: Suggestion]
    let scheduledActionsBySubjectKey: [String: [ScheduledActionItem]]
    let attachmentsByTargetKey: [String: [ContextAttachment]]
    let projectBriefsByListID: [String: ProjectBrief]
    let taskPlaceKeysByID: [String: Set<String>]
    let sessionPlaceKeysByID: [String: Set<String>]
    let tasksBySessionID: [String: [TaskItem]]
    let holdingSessionByTaskID: [String: AgentSession]
    let nonPutAwaySessionsByTaskID: [String: [AgentSession]]
    let sessionProjectByID: [String: ProjectChip]
    let activeSessionsByListID: [String: [AgentSession]]

    public init(_ day: Day) {
        self.day = day
        let builtInitials = DayEngine.initials(day.lists)
        initials = builtInitials
        lists = Tree(day.lists.map { ($0.id, $0.parent) })
        projects = DayEngine.projects(day.lists, lists: lists)
        steps = DayEngine.steps(day.tasks)

        let listsMap = Dictionary(day.lists.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        listsByID = listsMap
        tasksByID = Dictionary(day.tasks.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })

        let active = day.lists.filter(\.active)
        activeLists = active
        let priorityLists = active.filter { $0.flag != nil }.sorted {
            (($0.flag?.rank ?? 3), $0.name.lowercased()) < (($1.flag?.rank ?? 3), $1.name.lowercased())
        }
        priorities = priorityLists
        priorityOrderByListID = Dictionary(
            priorityLists.enumerated().map { ($0.element.id, $0.offset) },
            uniquingKeysWith: { first, _ in first }
        )

        var relsByPath: [String: [MemoryRelation]] = [:]
        for rel in day.relations {
            relsByPath[rel.subject, default: []].append(rel)
            if rel.object != rel.subject {
                relsByPath[rel.object, default: []].append(rel)
            }
        }
        relationsByPath = relsByPath

        var flagSugs: [String: Suggestion] = [:]
        var listSugs: [String: Suggestion] = [:]
        var closures: [String: Suggestion] = [:]
        for sug in day.suggestions {
            if sug.closingStatus != nil, closures[sug.target] == nil { closures[sug.target] = sug }
            if sug.flag != nil, flagSugs[sug.target] == nil { flagSugs[sug.target] = sug }
            if sug.list != nil, listSugs[sug.target] == nil { listSugs[sug.target] = sug }
        }
        closureSuggestionsByTarget = closures
        flagSuggestionsByTarget = flagSugs
        listSuggestionsByTarget = listSugs

        var actionsByKey: [String: [ScheduledActionItem]] = [:]
        for action in day.scheduledActions {
            guard let subject = action.subject, !subject.isEmpty else { continue }
            let key = RecordReference(path: subject)?.recordID ?? subject
            actionsByKey[key, default: []].append(action)
        }
        scheduledActionsBySubjectKey = actionsByKey

        var attachByKey: [String: [ContextAttachment]] = [:]
        for attachment in day.attachments {
            guard let target = attachment.target, !target.isEmpty else { continue }
            let key = RecordReference(path: target)?.recordID ?? target
            attachByKey[key, default: []].append(attachment)
        }
        attachmentsByTargetKey = attachByKey

        var briefsByList: [String: ProjectBrief] = [:]
        for brief in day.projectBriefs.values {
            guard let project = brief.project else { continue }
            let refID = RecordReference(path: project)?.recordID
            if briefsByList[project] == nil { briefsByList[project] = brief }
            if let refID, briefsByList[refID] == nil { briefsByList[refID] = brief }
        }
        for (id, brief) in day.projectBriefs {
            briefsByList[id] = brief
        }
        projectBriefsByListID = briefsByList

        var tKeys: [String: Set<String>] = [:]
        var openByPlace: [String: [Int]] = [:]
        var holdingByPlace: [String: [Int]] = [:]
        for (idx, task) in day.tasks.enumerated() where task.isOpen || task.isProposed {
            let keys = DayEngine.placeKeys(of: task, in: day)
            tKeys[task.id] = keys
            guard !keys.isEmpty else { continue }
            for key in keys {
                holdingByPlace[key, default: []].append(idx)
                if task.isOpen {
                    openByPlace[key, default: []].append(idx)
                }
            }
        }
        taskPlaceKeysByID = tKeys

        var sKeys: [String: Set<String>] = [:]
        for session in day.starts.sessions {
            sKeys[session.id] = Set(session.links.compactMap(DayEngine.placeKey))
        }
        sessionPlaceKeysByID = sKeys

        var tBySession: [String: [TaskItem]] = [:]
        var holdingByTask: [String: AgentSession] = [:]
        var nonPutAwayByTask: [String: [AgentSession]] = [:]
        for session in day.starts.sessions where session.holds {
            guard let keys = sKeys[session.id], !keys.isEmpty else { continue }
            var openIdxSet: Set<Int> = []
            var holdIdxSet: Set<Int> = []
            for key in keys {
                if let matchedOpen = openByPlace[key] { openIdxSet.formUnion(matchedOpen) }
                if let matchedHold = holdingByPlace[key] { holdIdxSet.formUnion(matchedHold) }
            }
            if !openIdxSet.isEmpty {
                let orderedTasks = openIdxSet.sorted().map { day.tasks[$0] }
                tBySession[session.id] = orderedTasks
                if !session.putAway {
                    for task in orderedTasks {
                        nonPutAwayByTask[task.id, default: []].append(session)
                    }
                }
            }
            for idx in holdIdxSet {
                let task = day.tasks[idx]
                if let current = holdingByTask[task.id] {
                    if (current.lastActive ?? .distantPast, current.id) < (session.lastActive ?? .distantPast, session.id) {
                        holdingByTask[task.id] = session
                    }
                } else {
                    holdingByTask[task.id] = session
                }
            }
        }
        tasksBySessionID = tBySession
        holdingSessionByTaskID = holdingByTask
        nonPutAwaySessionsByTaskID = nonPutAwayByTask

        func makeChip(_ list: ListItem, suggested: Bool) -> ProjectChip {
            let tile = Tile(
                initials: builtInitials[list.id] ?? Words.initials(list.name, last: false),
                hue: Words.hue(list.id),
                suggested: suggested
            )
            return ProjectChip(id: list.id, name: list.name, tile: tile, suggested: suggested)
        }
        let activeMeta: [(list: ListItem, trimmedLowerName: String, lowerSummary: String?)] = active.map { list in
            let trimmedName = list.name.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            let lowerSummary = (list.summary?.isEmpty == false) ? list.summary!.lowercased() : nil
            return (list: list, trimmedLowerName: trimmedName, lowerSummary: lowerSummary)
        }
        var regexBySlug: [String: NSRegularExpression] = [:]
        var sProj: [String: ProjectChip] = [:]
        var activeByList: [String: [AgentSession]] = [:]
        for session in day.starts.sessions {
            let resolvedChip: ProjectChip? = {
                if let id = session.list, let explicit = listsMap[id] {
                    return makeChip(explicit, suggested: false)
                }
                if let taskList = (tBySession[session.id] ?? []).first(where: { $0.list != nil })?.list,
                    let linked = listsMap[taskList]
                {
                    return makeChip(linked, suggested: false)
                }
                guard let project = session.project?.trimmingCharacters(in: .whitespacesAndNewlines),
                    !project.isEmpty
                else { return nil }
                let raw = project.lowercased()
                guard raw != "no project" else { return nil }
                let slug = raw.split(separator: "/").last.map(String.init) ?? raw

                if let exact = activeMeta.first(where: { $0.trimmedLowerName == raw || $0.trimmedLowerName == slug }) {
                    return makeChip(exact.list, suggested: true)
                }

                let regex: NSRegularExpression?
                if slug.count >= 4 {
                    if let cached = regexBySlug[slug] {
                        regex = cached
                    } else {
                        let pattern = "(?<![a-z0-9])" + NSRegularExpression.escapedPattern(for: slug) + "(?![a-z0-9])"
                        let compiled = try? NSRegularExpression(pattern: pattern)
                        regexBySlug[slug] = compiled
                        regex = compiled
                    }
                } else {
                    regex = nil
                }

                if let mentioned = activeMeta.first(where: { entry in
                    guard let summary = entry.lowerSummary else { return false }
                    if summary.contains(raw) { return true }
                    guard let regex else { return false }
                    let range = NSRange(summary.startIndex ..< summary.endIndex, in: summary)
                    return regex.firstMatch(in: summary, range: range) != nil
                }) {
                    return makeChip(mentioned.list, suggested: true)
                }
                return nil
            }()
            if let resolvedChip { sProj[session.id] = resolvedChip }
            if !session.putAway && session.state != .finished {
                if let chipID = resolvedChip?.id {
                    activeByList[chipID, default: []].append(session)
                    if let explicit = session.list, explicit != chipID {
                        activeByList[explicit, default: []].append(session)
                    }
                } else if let explicit = session.list {
                    activeByList[explicit, default: []].append(session)
                }
            }
        }
        sessionProjectByID = sProj
        activeSessionsByListID = activeByList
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
        guard let list = listID.flatMap({ listsByID[$0] }) else { return nil }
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
    func flagSuggestion(_ path: String) -> Suggestion? { flagSuggestionsByTarget[path] }

    /// The open request that suggests a project for a task.
    func listSuggestion(_ path: String) -> Suggestion? { listSuggestionsByTarget[path] }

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

    /// A project's place among the priorities, for sorting; unflagged last.
    func priorityOrder(_ listID: String?) -> Int { listID.flatMap { priorityOrderByListID[$0] } ?? Int.max }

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

    /// Whether the owner put a task off to a time that has not come.
    func putOff(_ task: TaskItem) -> Bool { (task.notBefore ?? .distantPast) > now }

    /// The ones that are asked about now: a suggestion the owner put off
    /// is not asked about before it is back.
    var asked: [TaskItem] { proposed.filter { !putOff($0) } }

    /// Whether the assistant would drop a suggestion: its check found it a
    /// task already, done, or not the owner's (`Advice.drops`).
    func drops(_ task: TaskItem) -> Bool { advice(task)?.drops ?? false }

    /// The suggestions to answer: the ones waiting that the assistant
    /// would not drop.
    var toAnswer: [TaskItem] { asked.filter { !drops($0) } }

    /// The ones waiting that the assistant would drop: one closed group at
    /// the end of their page, each with every option still there.
    var wouldDrop: [TaskItem] { asked.filter(drops) }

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
        projectBriefsByListID[list.id]
    }

    /// Emergent project brief (`id == "emergent"`), if present.
    public func emergentBrief() -> ProjectBrief? {
        day.emergentProjectBrief
    }

    /// Scheduled actions bound to a task (`subject == task.path`, matching all or pending states).
    public func scheduledActions(for task: TaskItem, onlyScheduled: Bool = false) -> [ScheduledActionItem] {
        let subjectPath = task.path
        let subjectID = RecordReference(path: subjectPath)?.recordID ?? subjectPath
        let candidates = scheduledActionsBySubjectKey[subjectID] ?? []
        let matching = candidates.filter { action in
            guard let subject = action.subject, !subject.isEmpty else { return false }
            if subject == subjectPath { return true }
            if let refID = RecordReference(path: subject)?.recordID, refID == subjectID, subjectPath.hasSuffix("/\(subjectID)") { return true }
            return subject == subjectID
        }
        return onlyScheduled ? matching.filter { $0.state == .scheduled } : matching
    }

    /// Contextual attachments targeting a record path (`~/tasks/task/<id>`, `~/tasks/list/<id>`, etc.).
    func attachments(forTarget path: String) -> [ContextAttachment] {
        let targetID = RecordReference(path: path)?.recordID ?? path
        let candidates = attachmentsByTargetKey[targetID] ?? []
        return candidates.filter { attachment in
            guard let target = attachment.target, !target.isEmpty else { return false }
            if target == path { return true }
            if let refID = RecordReference(path: target)?.recordID, refID == targetID, path.hasSuffix("/\(targetID)") { return true }
            return target == targetID
        }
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
