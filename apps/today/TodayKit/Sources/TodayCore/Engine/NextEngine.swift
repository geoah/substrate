import Foundation
import SubstrateCore

// Next: what to work on (proposal 111). Which open things are in it, why,
// and in what order, as pure functions of the day: nothing here reads a
// clock or draws anything, so a test pins each rule by value.
//
// The order is the owner's High flag first, then the rule, then the
// tie-breaks. His flags are his words and a rule is the assistant's
// reading, so the flag wins.

extension DayEngine {
    /// The most things Next holds, and the most of them that are suggestions.
    static let nextLimit = 7
    static let nextSuggestions = 3
    /// From how many times a task was put off Next says so.
    static let putOffFrom = 2

    /// One thing in Next: a task, open or suggested, the first rule that
    /// holds for it, and what that rule says as the row's reason.
    struct NextEntry: Equatable {
        var task: TaskItem
        var rule: NextRule
        var reason: String
    }

    /// What the rules read of the day beside the task itself, worked out
    /// once for all of them.
    struct NextFacts {
        /// The saved plan's picks, as paths.
        var picked: Set<String> = []
        /// The tasks typed into the field today.
        var added: Set<String> = []
        /// The lists of the projects the owner flagged.
        var flagged: Set<String> = []
        /// The meeting of today each task is owed at, by the task's id: the
        /// earliest still ahead whose dossier ties the task to it.
        var owed: [String: Meeting] = [:]
    }

    var nextFacts: NextFacts {
        var facts = NextFacts(
            picked: Set(planSaved ? day.plan?.picked ?? [] : []), added: Set(day.notes.added), flagged: Set(priorities.map(\.id)))
        for meeting in todaysMeetings where meeting.end > now && attends(meeting) != false {
            for task in tasks(of: meeting) where facts.owed[task.id] == nil { facts.owed[task.id] = meeting }
        }
        return facts
    }

    // MARK: The rules

    /// A day as a row says it, never a day named from today: "Mon 30 Nov",
    /// with its year where that is not this one.
    func dated(_ date: Date) -> String { Words.date(date, now: now, calendar) }

    /// A meeting after its time in a reason: " with Tomas" where it is
    /// with one other person, else its own title.
    func named(_ meeting: Meeting) -> String {
        let who = people(meeting)
        guard who.count == 1 else { return ", \(meeting.title)" }
        return " with \(who[0].person?.short ?? who[0].name.split(separator: " ").first.map(String.init) ?? who[0].name)"
    }

    /// Whether the High flag a task has is the owner's own: set by him, on
    /// a task he took on. While its flag list is open, the flag it had
    /// when the list was opened, so a row does not move under a tap.
    func ownHigh(_ task: TaskItem) -> Bool {
        task.isOpen && !task.urgent && task.setBy == .owner && orderFlag(task) == .high
    }

    /// What a rule says of a task: its reason line where the rule holds
    /// for it, nil where it does not. A new rule is a case of `NextRule`
    /// and its branch here.
    func says(_ rule: NextRule, of task: TaskItem, with facts: NextFacts) -> String? {
        switch rule {
        case .due:
            if let at = task.dueAt, at < day.startOfTomorrow {
                guard isToday(at) else { return "Was due \(dated(at))" }
                return at > now ? "Due today at \(clock(at))" : "Was due today at \(clock(at))"
            }
            guard let due = task.dueDay, due <= day.today else { return nil }
            return due == day.today ? "Due today" : "Was due \(dated(due.start(in: calendar, hour: 12)))"
        case .waiting:
            // By the checked advice: a check that read the source found someone waiting, and found the task the owner's.
            guard let advice = day.advice[task.id], advice.checkedAt != nil, advice.verdict == .show, let waiting = advice.waiting else { return nil }
            // Who asked and when are a name and a time that code wrote (today 8): said where the advice has both,
            // before the check's own sentence.
            if let asking = asking(task), let at = asking.at { return "\(asking.who) asked \(Words.stamp(at, now: now, calendar))" }
            return DayEngine.waits(waiting)
        case .owed:
            return facts.owed[task.id].map { "For your \(clock($0.start))\(named($0))" }
        case .planned:
            if facts.picked.contains(task.path) { return "On today's plan" }
            // A task still on its way to the server has no stamp of its own yet.
            if facts.added.contains(task.id) { return "You added it at \(clock(task.createdAt == .distantPast ? now : task.createdAt))" }
            if let moved = task.notBefore, isToday(moved), moved <= now { return "Moved to today" }
            return nil
        case .flagged:
            return ownHigh(task) ? "High" : nil
        case .putOff:
            guard task.deferrals >= DayEngine.putOffFrom else { return nil }
            return task.deferrals == 2 ? "Put off twice" : "Put off \(Words.low(Words.num(task.deferrals))) times"
        // Rule 4, a session that asked something or finished unseen, and rule 8, someone waited on who has
        // been quiet for three days: what they read (sessions, who holds a task) is not in the day yet.
        case .session, .quiet:
            return nil
        }
    }

    /// Who is waiting, as a row's one line where the advice does not say
    /// who asked and when: the check's own words, "Ana Lima, since Monday
    /// 23 November", with the day written as a row writes one, "Ana Lima,
    /// since Mon 23 Nov", so a narrow row has room for both. Only what
    /// follows "since" is shortened: a name is left as it is. Words in
    /// another shape are said as they are.
    static func waits(_ waiting: String) -> String {
        guard let since = waiting.range(of: ", since ", options: .backwards) else { return waiting }
        return waiting[..<since.upperBound] + Words.shortDates(String(waiting[since.upperBound...]))
    }

    /// The rules a thing may stand in Next under. An open task: any. A
    /// step stands as itself only when it is due or was put on today
    /// itself; otherwise it is reached through its task. A suggestion: only
    /// where someone is waiting.
    func nextRules(for task: TaskItem) -> [NextRule] {
        if task.isProposed { return [.waiting] }
        if isStep(task) { return [.due, .planned] }
        return NextRule.allCases
    }

    /// The rule a task stands under and what it says: the first, in the
    /// rules' order, that holds for it. Nil: nothing says why it would be
    /// in Next, so it is not.
    func nextReason(_ task: TaskItem, with facts: NextFacts) -> (rule: NextRule, reason: String)? {
        for rule in nextRules(for: task) {
            if let reason = says(rule, of: task, with: facts) { return (rule, reason) }
        }
        return nil
    }

    /// Whether a task the owner took on is with someone else now: a person
    /// he asked and waits on, or a running session. Such a task is not in
    /// Next until rule 4 or 8 brings it back. Nothing says so yet: who
    /// holds a task is another part of the build, and its test goes here.
    func heldElsewhere(_ task: TaskItem) -> Bool { false }

    /// Whether a thing may be in Next at all, whatever its rule: an open
    /// task that is the owner's to act on now, or a suggestion still to
    /// answer that the assistant would keep.
    func nextCandidate(_ task: TaskItem) -> Bool {
        if task.isProposed { return correction(of: task) == nil && !drops(task) }
        // What cannot wait interrupts above Next, or waits in what is happening: it is listed once, there. What
        // looks done is offered as done under Next, not as something to work on.
        guard task.isOpen, !task.urgent, !looksDone(task), !heldElsewhere(task) else { return false }
        // Hidden until its time, later today or on another day, it is not for now.
        return (task.notBefore ?? .distantPast) <= now
    }

    // MARK: The order

    /// Where a thing stands in Next, least first: the owner's High flag,
    /// then its rule, then a flagged project's before the rest, then its
    /// own flag (Medium before Low before none), then the most recent.
    func nextOrder(_ entry: NextEntry, with facts: NextFacts) -> (Int, Int, Int, Int, Double, String) {
        let task = entry.task
        return (
            ownHigh(task) ? 0 : 1, entry.rule.rawValue, task.list.map(facts.flagged.contains) == true ? 0 : 1,
            // A suggestion's flag is what the assistant suggests, not a flag of the owner's.
            task.isProposed ? 3 : rank(orderFlag(task)), -heard(task).timeIntervalSince1970, task.id
        )
    }

    /// Every thing a rule puts in Next, in its order, before the limits.
    func nextCandidates(with facts: NextFacts) -> [NextEntry] {
        var entries: [NextEntry] = []
        for task in day.tasks where nextCandidate(task) {
            guard let found = nextReason(task, with: facts) else { continue }
            entries.append(NextEntry(task: task, rule: found.rule, reason: found.reason))
        }
        return entries.sorted { nextOrder($0, with: facts) < nextOrder($1, with: facts) }
    }

    /// Next: at most seven, at most three of them suggestions, each thing
    /// once. It may hold fewer, and may be empty.
    var nextEntries: [NextEntry] {
        var out: [NextEntry] = []
        var suggestions = 0
        for entry in nextCandidates(with: nextFacts) {
            if entry.task.isProposed {
                guard suggestions < DayEngine.nextSuggestions else { continue }
                suggestions += 1
            }
            out.append(entry)
            if out.count == DayEngine.nextLimit { break }
        }
        return out
    }

    // MARK: A row

    /// The first step of a task, as the button its row ends with: Open,
    /// at the page of what it was made from, where that page is read. A
    /// task made from nothing, or from a record with no page, has none.
    func firstStep(_ task: TaskItem) -> FirstStep? {
        day.links(for: task.origin).first { $0.id == "source" }.map(FirstStep.open)
    }

    /// A thing of Next as its row: its title, the reason it is here as its
    /// one line, and what ends it: its first step, else an open task's
    /// tick, else the arrow of what opens in place. It opens to the task
    /// as a row of the day does, and a suggestion to its answers.
    func nextRow(_ entry: NextEntry) -> NextRow {
        let task = entry.task
        let step = firstStep(task)
        if task.isProposed {
            var row = heardRow(task, state: .next)
            row.line = entry.reason
            // What the assistant suggests is led by its mark, and its stripe is hollow. Its project, its people and its
            // pill are its card's: a closed row is two lines.
            row.glyph = .moss
            row.chips = .none
            if let step { row.trailing = .step(step) }
            return NextRow(rule: entry.rule, row: row)
        }
        var row = taskRow(task, state: .next)
        row.line = entry.reason
        // Why it matters, where its record says so, is said first on the opened row: the closed one says why it is here.
        if case var .task(card) = row.body, let why = task.reason {
            card.why = why
            row.body = .task(card)
        }
        if let step { row.trailing = .step(step) }
        return NextRow(rule: entry.rule, row: row)
    }

    // MARK: What looks done

    /// Whether an open task looks done: a check of it against its source
    /// found a record that settles it. The check must be no older than the
    /// task's last change: advice written while it was still a suggestion,
    /// which the owner then made a task, was answered by that.
    func looksDone(_ task: TaskItem) -> Bool {
        guard task.isOpen, !task.urgent, let advice = day.advice[task.id], advice.verdict == .settled, let checked = advice.checkedAt else {
            return false
        }
        return checked >= task.updatedAt
    }

    /// The open tasks that look done, the most recent first.
    var lookDone: [TaskItem] {
        day.tasks.filter(looksDone).sorted { (heard($1), $1.id) < (heard($0), $0.id) }
    }

    /// One of them as its row: what it is, why it looks done, the line
    /// the check quotes, what the check rests on, and an empty tick. It is
    /// offered: nothing is ticked for the owner.
    func looksDoneRow(_ task: TaskItem) -> LooksDone {
        let advice = day.advice[task.id]
        return LooksDone(
            id: task.id, title: task.name, stripe: stripe(task), reason: advice?.reason.flatMap(Advice.kept).map(Words.dot), quote: advice?.quote,
            evidence: advice.flatMap(evidence),
            tick: ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .secondary, command: .done(task.id)))
    }

    /// "3 look done": one line under Next, which opens in place to them.
    /// Nil where none does.
    var looksDoneLine: DayLine? {
        let tasks = lookDone
        guard !tasks.isEmpty else { return nil }
        return DayLine(
            id: "looksdone", glyph: .moss, title: "\(tasks.count) \(tasks.count == 1 ? "looks" : "look") done",
            opens: .looksDone(tasks.map(looksDoneRow)))
    }
}
