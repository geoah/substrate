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
    /// The most things the line under Next's rows opens to ("More that
    /// needs you, 3"): what has a reason to be in Next and no row there.
    static let moreLimit = 20
    static let moreTitle = "More that needs you"
    /// From how many times a task was put off Next says so.
    static let putOffFrom = 2
    /// How old an unflagged waiting, overdue, put-off or quiet task may be before
    /// it is demoted behind fresh and flagged items in Next.
    static let staleAfter: TimeInterval = 7 * 24 * 60 * 60

    /// One thing in Next: a task, open or suggested, the first rule that
    /// holds for it, and what that rule says as the row's reason. Nil for
    /// one that is here only because the owner flagged it High: its
    /// stripe says so, and a flag is no reason to write out.
    struct NextEntry: Equatable {
        var task: TaskItem
        var rule: NextRule
        var reason: String?
    }

    /// What the rules read of the day beside the task itself, worked out
    /// once for all of them.
    struct NextFacts {
        /// The saved plan's picks, as paths.
        var picked: Set<String> = []
        /// The lists of the projects the owner flagged.
        var flagged: Set<String> = []
        /// The meeting of today each task is owed at, by the task's id: the
        /// earliest still ahead whose dossier ties the task to it.
        var owed: [String: Meeting] = [:]
    }

    var nextFacts: NextFacts {
        var facts = NextFacts(
            picked: Set(planSaved ? day.plan?.picked ?? [] : []), flagged: Set(priorities.map(\.id)))
        for meeting in todaysMeetings where meeting.end > now && attends(meeting) != false {
            for task in tasks(of: meeting) where facts.owed[task.id] == nil { facts.owed[task.id] = meeting }
        }
        return facts
    }

    // MARK: The rules

    /// A day as a row says it, never a day named from today: "Mon 30 Nov",
    /// with its year where that is not this one.
    func dated(_ date: Date) -> String { Words.date(date, now: now, calendar) }

    /// When a task is due, in the one set of words every line says it in,
    /// Next's reason, a project's page, a step, the plan: "Due today at
    /// 12:00", and "Was due today at 12:00" once that has passed; "Due
    /// today"; "Was due Mon 30 Nov"; "Due Fri 20 Nov". Nil for a task that
    /// is due on no day.
    func dueWords(_ task: TaskItem) -> String? {
        if let at = task.dueAt, at < day.startOfTomorrow {
            guard isToday(at) else { return "Was due \(dated(at))" }
            return at > now ? "Due today at \(clock(at))" : "Was due today at \(clock(at))"
        }
        if let due = task.dueDay {
            if due == day.today { return "Due today" }
            return (due < day.today ? "Was due " : "Due ") + dated(due.start(in: calendar, hour: 12))
        }
        return task.dueAt.map { "Due \(dated($0))" }
    }

    /// Whether a task was added today: typed into the field here, or made
    /// today and put on today as it was made, whoever wrote its record
    /// for the owner (the assistant, asked to add it). Such a task was
    /// never on another day, so nothing says it was moved to this one.
    func addedToday(_ task: TaskItem) -> Bool {
        if day.notes.added.contains(task.id) { return true }
        return isToday(task.createdAt) && placedToday(task)
    }

    /// That a task was added today, and when: "You added it at 09:12". One
    /// still on its way to the server has no stamp of its own yet, and
    /// says "You added it today": never the present minute as the time of
    /// something that happened before it.
    func addedWords(_ task: TaskItem) -> String {
        task.createdAt == .distantPast ? "You added it today" : "You added it at \(clock(task.createdAt))"
    }

    /// When a task that was moved to later comes back: "Comes back today
    /// at 16:30", "Comes back Thu 3 Dec". Nil for one that is not hidden.
    func comesBack(_ task: TaskItem) -> String? {
        guard let moved = task.notBefore, moved > now else { return nil }
        return isToday(moved) ? "Comes back today at \(clock(moved))" : "Comes back \(dated(moved))"
    }

    /// When a task was finished: "Done at 11:52" for one of today, a clock
    /// time as "Sent at 11:43." is; else the moment, "Done Tue 17 Nov
    /// 11:52"; "Done" where its record does not say when.
    func finishedWords(_ task: TaskItem) -> String {
        guard let at = task.completedAt else { return "Done" }
        return isToday(at) ? "Done at \(clock(at))" : "Done \(dateTime(at))"
    }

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
            // Due today, or was due: one that is due on a later day is not here for that.
            // A suggestion stands here only once a check has confirmed it is the owner's and still open.
            if task.isProposed {
                guard let advice = advice(task), advice.checkedAt != nil, advice.verdict == .show else { return nil }
            }
            let reached = (task.dueAt.map { $0 < day.startOfTomorrow } ?? false) || (task.dueDay.map { $0 <= day.today } ?? false)
            return reached ? dueWords(task) : nil
        case .waiting:
            // A task the owner is waiting on someone for, in whose thread something was said since: it is the
            // owner's move again, and its row says who wrote ("Dana wrote Thu 3 Dec").
            if let news = news(task) { return news }
            // By the checked advice: a check that read the source found someone waiting, and found the task the
            // owner's. An open task's is the check that read it as an open task (`advice(_:)`).
            guard let advice = advice(task), advice.checkedAt != nil, advice.verdict == .show, advice.waiting != nil else { return nil }
            return dueAndWaiting(task) ?? waitingWords(task)
        case .owed:
            return facts.owed[task.id].map { "For your \(clock($0.start))\(named($0))" }
        case .planned:
            if facts.picked.contains(task.path) { return "On today's plan" }
            if addedToday(task) { return addedWords(task) }
            // Moved here from another day: one made today was never anywhere else.
            if let moved = task.notBefore, isToday(moved), moved <= now { return "Moved to today" }
            return nil
        // Rule 6 holds for a task the owner flagged High. Its words are never a row's line (`nextReason`): the
        // flag is drawn as the stripe, and said to a screen reader as the stripe is.
        case .flagged:
            return ownHigh(task) ? Flag.high.word : nil
        case .putOff:
            guard task.deferrals >= DayEngine.putOffFrom else { return nil }
            return task.deferrals == 2 ? "Put off twice" : "Put off \(Words.low(Words.num(task.deferrals))) times"
        // Rule 4 is a session's own: it asked the owner something, or ended unseen. No task stands under it.
        case .session:
            return nil
        // Rule 8: the owner is waiting on someone for it, and three days passed with nothing said.
        case .quiet:
            return quiet(task)
        }
    }

    /// Who waits on the owner for a task, as every line says it: its row
    /// of Next and of the page of every open task, a suggested task's row,
    /// its opened card, and under it on the page of what is not with the
    /// owner. Who asked and when where the task's advice has both, a name
    /// and a time that code wrote (today 8): "Lena asked Wed 18 Nov
    /// 18:55". Else the check's own words in the one frame they are said
    /// in (`waits`): "Marcus is waiting since Thu 22 Oct". Nil where the
    /// advice says nobody waits.
    func waitingWords(_ task: TaskItem) -> String? {
        guard let waiting = advice(task)?.waiting else { return nil }
        if let asking = asking(task), let at = asking.at { return "\(asking.who) asked \(dateTime(at))" }
        return waits(waiting, among: task.people.compactMap(day.person))
    }

    /// Whether a task is due within a day and not yet: tomorrow, by its
    /// day or its time. One that is due today, or was due, stands under
    /// rule 1 and says that.
    func dueWithinADay(_ task: TaskItem) -> Bool {
        let tomorrow = day.today.adding(days: 1, in: calendar)
        if let at = task.dueAt { return at >= day.startOfTomorrow && at < tomorrow.adding(days: 1, in: calendar).start(in: calendar) }
        return task.dueDay == tomorrow
    }

    /// Rule 2's reason for a task that is due within a day as well: both,
    /// the day first, since that is the nearer fact, "Due Fri 20 Nov, Tomas
    /// is waiting". Nil for a task that is not due that soon.
    func dueAndWaiting(_ task: TaskItem) -> String? {
        guard dueWithinADay(task), let due = dueWords(task) else { return nil }
        let who = waiters(task).map { $0 == "Someone" ? "someone" : $0 }
        guard !who.isEmpty else { return nil }
        return "\(due), \(Words.list(who)) \(who.count == 1 ? "is" : "are") waiting"
    }

    /// Who a check's sentence says is waiting, and since when in its own
    /// words: "Ana Lima, since Monday 23 November" is "Ana Lima" and
    /// "Monday 23 November". Nil for words in another shape.
    static func waitingParts(_ waiting: String) -> (name: String, since: String)? {
        guard let cut = waiting.range(of: ", since ", options: .backwards) else { return nil }
        let name = waiting[..<cut.lowerBound].trimmingCharacters(in: .whitespaces)
        var since = waiting[cut.upperBound...].trimmingCharacters(in: .whitespaces)
        while since.hasSuffix(".") { since.removeLast() }
        return name.isEmpty || since.isEmpty ? nil : (name, since)
    }

    /// Someone waits on the owner, in one frame wherever a check's words
    /// say so: "Marcus is waiting since Thu 22 Oct", "Ana and Ben are
    /// waiting since Mon 23 Nov". The check wrote who and since when
    /// ("Marcus Bell, since Thursday 22 October"): each person is named as
    /// a row names them (`rowName`), and the day is written as every line
    /// writes one. Never "Name, since date" alone, which reads as either
    /// of them waiting on the other. Words in another shape are the
    /// check's own and are said as they are, their days written short.
    func waits(_ waiting: String, among people: [Person] = []) -> String {
        guard let parts = DayEngine.waitingParts(waiting) else { return Words.shortDates(waiting) }
        let names = DayEngine.names(in: parts.name).map { rowName($0, among: people) }
        return "\(Words.list(names)) \(names.count == 1 ? "is" : "are") waiting since \(Words.shortDates(parts.since))"
    }

    /// The rules a thing may stand in Next under. An open task: any. A
    /// step stands as itself only when it is due or was put on today
    /// itself; otherwise it is reached through its task. A suggestion: only
    /// when a check confirmed it is due or someone is waiting.
    func nextRules(for task: TaskItem) -> [NextRule] {
        if task.isProposed { return [.due, .waiting] }
        if isStep(task) { return [.due, .planned] }
        return NextRule.allCases
    }

    /// The rule a task stands under and what it says: the first, in the
    /// rules' order, that holds for it. Nil: nothing says why it would be
    /// in Next, so it is not.
    ///
    /// A task the owner is waiting on someone for, once it is back, says
    /// why it is back whatever rule it stands under ("Dana wrote Thu 3
    /// Dec", "No answer from Dana since Mon 30 Nov"): the owner put it
    /// away by their own word, and that is what changed since. One that
    /// is back because something was said stands where someone waiting
    /// does (rule 2): the thread waits on the owner. One that is back
    /// after three quiet days stands under rule 8.
    ///
    /// The flag is not a reason. A task that is here by the owner's High
    /// flag (rule 6) says what else holds for it, a later rule's words
    /// ("Put off twice"), and where nothing else does it says nothing: its
    /// stripe says why it is here. One an earlier rule names says that
    /// rule's reason, flagged or not.
    func nextReason(_ task: TaskItem, with facts: NextFacts) -> (rule: NextRule, reason: String?)? {
        let back = back(task)
        let rules = nextRules(for: task)
        for (index, rule) in rules.enumerated() {
            guard let words = says(rule, of: task, with: facts) else { continue }
            guard rule == .flagged else { return (rule, back ?? words) }
            let other = rules[(index + 1)...].lazy.compactMap { says($0, of: task, with: facts) }.first
            return (rule, back ?? other)
        }
        return nil
    }

    /// Whether a task the owner took on is with someone else now: a person
    /// the owner said they are waiting on, or a session that works on it.
    /// Such a task is not in Next until rule 8 brings it back, or, for a
    /// session's, until the session hands it back; a session that needs
    /// the owner is its own row, by rule 4.
    func heldElsewhere(_ task: TaskItem) -> Bool { away(task) }

    /// Whether a thing may be in Next at all, whatever its rule: an open
    /// task that is the owner's to act on now, or a suggestion still to
    /// answer that the assistant would keep and the owner did not put off.
    func nextCandidate(_ task: TaskItem) -> Bool {
        if task.isProposed { return correction(of: task) == nil && !drops(task) && !putOff(task) }
        // What cannot wait interrupts above Next, or waits in Updates: it is listed once, there. What
        // looks done is offered as done under Next, not as something to work on.
        guard task.isOpen, !task.urgent, !looksDone(task), !heldElsewhere(task) else { return false }
        // Hidden until its time, later today or on another day, it is not for now.
        return !putOff(task)
    }

    // MARK: The order

    /// Whether an entry holds an older task with no priority flag of the
    /// owner's: after `staleAfter` days such a task is demoted behind fresh
    /// and flagged items so old waiting/overdue tasks cannot crowd out today's.
    func isStaleUnflagged(_ entry: NextEntry) -> Bool {
        let task = entry.task
        if task.isOpen && orderFlag(task) != nil { return false }
        switch entry.rule {
        case .waiting:
            return now.timeIntervalSince(waitingSince(task)) > Self.staleAfter
        case .due:
            if let at = task.dueAt { return now.timeIntervalSince(at) > Self.staleAfter }
            if let due = task.dueDay { return due < day.today.adding(days: -7, in: calendar) }
            return false
        case .putOff, .quiet:
            return now.timeIntervalSince(heard(task)) > Self.staleAfter
        case .owed, .planned, .flagged, .session:
            return false
        }
    }

    /// Where a thing stands in Next, least first: fresh or priority-flagged
    /// items before stale unflagged ones, then the owner's High flag, then its
    /// rule, then the tasks the owner took on before the ones only suggested,
    /// then a flagged project's before the rest, then its own flag (Medium
    /// before Low before none), then the most recent.
    ///
    /// Where someone is waiting (rule 2) the order is theirs and not the
    /// flags': the tasks the owner took on before the ones only suggested,
    /// and of fresh ones, whoever has waited longest first (`waitingSince`);
    /// demoted stale unflagged ones sort most recent first so newer asks
    /// surface ahead of multi-month leftovers.
    func nextOrder(_ entry: NextEntry, with facts: NextFacts) -> (Int, Int, Int, Int, Double, String) {
        let task = entry.task
        let stale = isStaleUnflagged(entry)
        // Own High flag is always fresh (`!stale`): 0 = own High, 1 = fresh/flagged, 2 = stale unflagged.
        let lead = stale ? 2 : (ownHigh(task) ? 0 : 1)
        if entry.rule == .waiting {
            let since = waitingSince(task).timeIntervalSince1970
            return (lead, entry.rule.rawValue, task.isProposed ? 1 : 0, 0, stale ? -since : since, task.id)
        }
        return (
            lead, entry.rule.rawValue,
            (task.isProposed ? 2 : 0) + (task.list.map(facts.flagged.contains) == true ? 0 : 1),
            // A suggestion's flag is what the assistant suggests, not a flag of the owner's.
            task.isProposed ? 3 : rank(orderFlag(task)), -heard(task).timeIntervalSince1970, task.id
        )
    }

    /// Since when someone has waited on the owner for a task, which is
    /// what orders the rows of rule 2: when they asked, where a record
    /// says so, else when it was said or heard. For a task that is back
    /// because something was said in its thread, when that was said: its
    /// row names that day, and the thread waits on the owner since then.
    func waitingSince(_ task: TaskItem) -> Date { newsAt(task) ?? askedAt(task) ?? heard(task) }

    /// A step and its task are one thing in Next. Where a step would stand
    /// there and a task it is under stands there too, there is one row,
    /// the task's, with the stronger of the two reasons: where that is the
    /// step's, the row says it of the step by name ("Review lockdown PR 1
    /// is due today"). A step whose task does not stand there is a row of
    /// its own, as before.
    func merged(_ entries: [NextEntry]) -> [NextEntry] {
        var kept = Dictionary(entries.map { ($0.task.id, $0) }, uniquingKeysWith: { first, _ in first })
        var gone: Set<String> = []
        // In Next's order, so of several steps of one task the first to stand there is the one named.
        for entry in entries where isStep(entry.task) {
            // The task it is under, the topmost one that stands in Next: a step of a step goes with it.
            guard let above = steps.ancestors(of: entry.task.id).last(where: { kept[$0] != nil }), var target = kept[above] else { continue }
            gone.insert(entry.task.id)
            if entry.rule < target.rule, let reason = entry.reason {
                target.rule = entry.rule
                target.reason = DayEngine.stepReason(reason, of: entry.task.name)
                kept[above] = target
            }
        }
        return entries.compactMap { gone.contains($0.task.id) ? nil : kept[$0.task.id] }
    }

    /// A step's reason said on its task's row, where the row would else
    /// say it of the task: "Due today" is "Review lockdown PR 1 is due
    /// today", "On today's plan" is "Review lockdown PR 1 is on today's
    /// plan", and "You added it at 09:12" names the step where "it" stood.
    static func stepReason(_ reason: String, of step: String) -> String {
        for (said, verb) in [("Due ", "is due "), ("Was due ", "was due "), ("On ", "is on "), ("Moved ", "was moved ")] where reason.hasPrefix(said) {
            return "\(step) \(verb)\(reason.dropFirst(said.count))"
        }
        if let it = reason.range(of: " it ") { return reason.replacingCharacters(in: it, with: " \(step) ") }
        // Words that begin with a name ("Dana wrote Thu 3 Dec") stay as they are written.
        return "\(step): \(reason)"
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

    /// One thing of Next: a task, open or suggested, or a session that
    /// needs the owner (rule 4).
    enum NextThing: Equatable {
        case task(NextEntry)
        case session(AgentSession)
    }

    /// Whether an unsettled waiting/unseen session is older than `staleAfter`.
    func isStale(_ session: AgentSession) -> Bool {
        guard let at = session.lastActive else { return false }
        return now.timeIntervalSince(at) > Self.staleAfter
    }

    /// Where a session stands in Next, as a task's `nextOrder`: it carries
    /// no flag of the owner's and is on no project, so it stands by its
    /// rule, the one that did something last first (or demoted after
    /// `staleAfter`).
    func nextOrder(_ session: AgentSession) -> (Int, Int, Int, Int, Double, String) {
        let lead = isStale(session) ? 2 : 1
        return (lead, NextRule.session.rawValue, 1, 3, -(session.lastActive ?? .distantPast).timeIntervalSince1970, session.id)
    }

    /// Every thing a rule puts in Next, each once, tasks and the sessions
    /// that need the owner in one order, before any limit: a step and its
    /// task as one.
    func nextOrdered(with facts: NextFacts) -> [NextThing] {
        var ordered: [(key: (Int, Int, Int, Int, Double, String), thing: NextThing)] = merged(nextCandidates(with: facts)).map {
            (nextOrder($0, with: facts), .task($0))
        }
        ordered += sessionsNeeding.map { (nextOrder($0), .session($0)) }
        ordered.sort { $0.key < $1.key }
        return ordered.map(\.thing)
    }

    /// What a thing that was left out of Next's seven may take a row from
    /// (`split`).
    enum RowClaim {
        /// It has no claim: it stands where Next's order puts it.
        case none
        /// A task the saved plan picked for today. A suggested task gives
        /// its row to it; and where the plan picked seven tasks or fewer,
        /// so does the last thing with no claim.
        case planned
        /// A session that asked the owner something. A suggested task
        /// gives its row to it, and where none is left the last thing with
        /// no claim of its own does.
        case always
    }

    /// The claim a thing has on a row of Next, whatever else has a reason
    /// to be there. The owner's real day, 2 December: two newer checks
    /// landed, and a session's question and the one task of the saved
    /// plan fell out of Next with nothing said.
    ///
    /// A session that asked something is in no other list of the day, and
    /// there are never many: it always has a row. A task the saved plan
    /// picked (it, or a step of it that its row speaks for) is what the
    /// owner said today is for (`split` says how far its claim goes).
    func rowClaim(_ thing: NextThing, with facts: NextFacts) -> RowClaim {
        switch thing {
        case let .session(session):
            return session.state == .waiting && !isStale(session) ? .always : .none
        case let .task(entry):
            guard !entry.task.isProposed, !facts.picked.isEmpty else { return .none }
            let picked = facts.picked.contains(entry.task.path) || reached(entry.task).contains { $0.isOpen && facts.picked.contains($0.path) }
            return picked ? .planned : .none
        }
    }

    /// Next's rows, and what else has a reason to be in Next and no row
    /// there, each in Next's own order.
    ///
    /// The rows are the first seven, at most three of them suggestions.
    /// Then what has a claim on a row (`rowClaim`) and was left out takes
    /// the place of what gives way: a suggested task first, the last of
    /// them, and then the last thing that has no claim.
    ///
    /// A session that asked has its row whatever the day holds. A task
    /// of the plan takes a row with no claim too where the plan picked
    /// seven tasks or fewer, which is no more than Next has rows. No
    /// claim takes a row from another: a plan of three, or of seven by
    /// itself, has every open task of its own in Next, and a plan of
    /// seven beside a session that asked has six, the seventh behind the
    /// line. A plan that picked more is no list Next can hold, and Next
    /// is no second list of it (its page is): its tasks then take a
    /// suggested task's row and no row of a task the owner took on, so a
    /// plan of thirteen does not put every task someone waits for, and
    /// every answer that is owed, behind the line on the day the owner
    /// planned most. It is the plan as it was saved that is counted, so
    /// what Next holds does not turn over as the plan's tasks are ticked.
    /// What finds nothing to give way waits behind the line with the rest.
    ///
    /// The rest is listed behind one line, twenty at most
    /// (`moreLimit`). A task past the twentieth is still on the page of
    /// every open task; a session is in no other list, so where there are
    /// more than twenty it is a task that is left out.
    func split(_ ordered: [NextThing], with facts: NextFacts) -> (rows: [NextThing], more: [NextThing]) {
        func suggested(_ index: Int) -> Bool {
            if case let .task(entry) = ordered[index] { entry.task.isProposed } else { false }
        }
        var rows: [Int] = []
        var suggestions = 0
        for index in ordered.indices where rows.count < DayEngine.nextLimit {
            if suggested(index) {
                guard suggestions < DayEngine.nextSuggestions else { continue }
                suggestions += 1
            }
            rows.append(index)
        }
        let claims = ordered.map { rowClaim($0, with: facts) }
        // The tasks of a plan no longer than Next may take a row with no claim, as a session that asked does.
        let held = facts.picked.count <= DayEngine.nextLimit
        for index in ordered.indices where claims[index] != .none && !rows.contains(index) {
            let unclaimed = claims[index] == .always || held ? rows.last(where: { claims[$0] == .none }) : nil
            guard let out = rows.last(where: suggested) ?? unclaimed else { continue }
            rows.removeAll { $0 == out }
            rows.append(index)
        }
        rows.sort()
        let shown = Set(rows)
        var rest = ordered.indices.filter { !shown.contains($0) }
        if rest.count > DayEngine.moreLimit {
            let sessions = rest.filter { if case .session = ordered[$0] { true } else { false } }.prefix(DayEngine.moreLimit)
            let tasks = rest.filter { !sessions.contains($0) }.prefix(DayEngine.moreLimit - sessions.count)
            rest = (sessions + tasks).sorted()
        }
        return (rows.map { ordered[$0] }, rest.map { ordered[$0] })
    }

    /// Everything Next's rules hold, in the three places the day draws it.
    struct NextParts {
        /// What is owed at a meeting that stands above Next, by the id of
        /// the meeting's line it stands directly above, each in Next's
        /// order (`owed(of:at:)`). It is no row of Next and none of what
        /// is behind the line.
        var owed: [String: [NextEntry]] = [:]
        /// Next's rows: seven at most.
        var rows: [NextThing] = []
        /// What else has a reason to be in Next, behind the line under its
        /// rows: twenty at most.
        var more: [NextThing] = []
        /// The things to work on now, wherever the day draws each, in
        /// Next's order: what stands above its meeting, and Next's rows.
        var things: [NextThing] = []
    }

    /// Next beside the meetings that stand above it (`meetingLines.above`:
    /// on now, or about to start).
    ///
    /// What is owed at one of those meetings stands above that meeting. It
    /// is found among everything the rules hold, not among Next's seven,
    /// and taken out before the rows are counted: a task owed at a meeting
    /// in eight minutes stands above it though seven things outrank it,
    /// no claim on a row (`rowClaim`) takes its place there, it costs Next
    /// no row, and it is never behind the line. Next's rows and what is
    /// behind the line are the split of the rest (`split`).
    func nextParts(above meetings: [MeetingRow]) -> NextParts {
        let facts = nextFacts
        let ordered = nextOrdered(with: facts)
        let owed = owed(of: DayEngine.tasks(of: ordered), at: meetings)
        let moved = Set(owed.values.joined().map(\.task.id))
        func stands(_ thing: NextThing) -> Bool {
            if case let .task(entry) = thing { moved.contains(entry.task.id) } else { false }
        }
        let (rows, more) = split(moved.isEmpty ? ordered : ordered.filter { !stands($0) }, with: facts)
        return NextParts(owed: owed, rows: rows, more: more, things: moved.isEmpty ? rows : ordered.filter { stands($0) || rows.contains($0) })
    }

    /// Next as it is drawn: its rows, and what the line under them opens
    /// to (`nextParts`).
    var nextSplit: (rows: [NextThing], more: [NextThing]) {
        let parts = nextParts(above: meetingLines.above)
        return (parts.rows, parts.more)
    }

    /// The things to work on now, in Next's order, each once, tasks and
    /// the sessions that need the owner alike: Next's rows (at most seven,
    /// at most three of them suggestions), and with them what is owed at a
    /// meeting that stands above Next, which is drawn above that meeting
    /// and is no row of Next. It may hold fewer, and may be empty.
    var nextThings: [NextThing] { nextParts(above: meetingLines.above).things }

    /// The tasks among them, in the same order: what the assistant's
    /// question about something flagged High reads.
    var nextEntries: [NextEntry] { DayEngine.tasks(of: nextThings) }

    static func tasks(of things: [NextThing]) -> [NextEntry] {
        things.compactMap { if case let .task(entry) = $0 { entry } else { nil } }
    }

    // MARK: A row

    /// The project a row of Next says before its reason: the task's own,
    /// by its own name, always. A reason that happens to hold the
    /// project's name does not stand for it: "the Lantern standup" in a
    /// reason is a meeting, and not the project Lantern. Nil on no project.
    func rowProject(_ task: TaskItem) -> ProjectChip? { chip(task.list) }

    /// A thing of Next as its row: its title, its project and the reason
    /// it is here, and what ends it: its tick, always. An open task's
    /// finishes the task. A suggested task is a task's row in every way
    /// but its glyph, the assistant's mark: its tick answers it "Done". It
    /// opens to the task as a row of the day does, and a suggestion to its
    /// quotation and its five answers. Its first step is no button on the
    /// closed row: the opened row holds it, and a long press offers it
    /// first, before the rest (`stepEntry`, `rowMenu`).
    func nextRow(_ entry: NextEntry) -> NextRow {
        let task = entry.task
        var row: Row
        // Opened, the row's card may say its reason again: then the head does not (`Row.lineInCard`).
        var said = false
        if task.isProposed {
            row = heardRow(task, state: .next)
            // What the assistant suggests is led by its mark, where a task's glyph stands, and its stripe is
            // hollow: the mark is all that says it is a suggested one. Its people and its pill are its card's.
            row.glyph = .moss
            row.chips = .none
            // Finished from its row as a task is. The tick answers it "Done": the task goes to done with
            // its open steps, which is what that answer writes on the suggested tasks' page, after the wait every
            // tick has. It is then a row of what is done today.
            row.trailing = .tick(suggestedTick(task))
            row.menu = rowMenu(task)
            if case var .heard(item) = row.body {
                // Who waits is said once in the opened row: by the line over the quoted ask, else by the card's
                // own line of who waits, and never by the chip of the same person as well.
                let asked = item.reply.map { $0.ask.quote != nil && $0.ask.line != nil } ?? false
                said = entry.rule == .waiting && (asked || item.waiting != nil)
                if said, let person = askedLine(task).person { item.chips.people.removeAll { $0.id == person } }
                row.body = .heard(item)
            }
        } else {
            row = taskRow(task, state: .next)
            if case var .task(card) = row.body {
                // Why it matters, where its record says so, is said first on the opened row: the closed one says why it is here.
                if let why = task.reason { card.why = why }
                // The row's reason is drawn over the card: a pill that says the same day is not drawn under it.
                card = DayEngine.saidOnce(card, under: entry.reason)
                row.body = .task(card)
                // Who asked and when: over the quoted ask, or in the brief where that is drawn in full.
                let asked = card.reply.map { $0.ask.quote != nil && $0.ask.line != nil } ?? false
                let briefed = entry.reason.map { reason in card.brief.map { $0.first && $0.brief.contains(reason) } ?? false } ?? false
                said = (entry.rule == .waiting && asked) || briefed
            }
        }
        row.line = entry.reason
        row.lineInCard = said && entry.reason != nil
        row.project = rowProject(task)
        // A step that stands as itself says the task it is a step of after its project, in the row's paragraph:
        // "Security hardening, in Triage the Vigil findings". It is not a line of its own on the closed row, where
        // it was cut. With no project, and on the opened row, it is the row's `context`.
        if let above = parent(of: task), let project = row.project {
            row.project = ProjectChip(id: project.id, name: "\(project.name), in \(above.name)", tile: project.tile, suggested: project.suggested)
        }
        row.step = firstStep(task)
        // The closed row draws no button for its step: a long press offers it first, in the step's own words.
        if let step = row.step { row.menu.insert(DayEngine.stepEntry(step, of: task.name), at: 0) }
        return NextRow(rule: entry.rule, row: row)
    }

    /// A session that needs the owner, as a row of Next, on the grid a
    /// task's row stands on: its name; what runs it and where, once, where
    /// a task's project stands ("Claude Code on studio"); and why it is
    /// here ("Asked you something Tue 1 Dec 12:29", "Finished Tue 1 Dec
    /// 23:08"). It is no task and has no tick: it opens in place to what
    /// it asked, the end of its last answer, the tasks it has and the
    /// button that opens its own page at its host. A long press offers
    /// that step alone ("Open the session"): a session has no other entry.
    func nextRow(_ session: AgentSession) -> NextRow {
        let card = sessionRow(session)
        return NextRow(
            rule: .session,
            row: Row(
                id: "session:" + session.id, glyph: .session, title: session.name, line: card.line, state: .next, trailing: .opens,
                body: .session(card), step: card.step, menu: card.step.map { [DayEngine.stepEntry($0)] } ?? [], place: card.place))
    }

    func nextRow(_ thing: NextThing) -> NextRow {
        switch thing {
        case let .task(entry): nextRow(entry)
        case let .session(session): nextRow(session)
        }
    }

    // MARK: What looks done

    /// Whether an open task looks done: a check that read it as an open
    /// task found a record that settles it. Advice written while it was
    /// still a suggestion, which the owner then made a task, was answered
    /// by that and is not read (`advice(_:)`): a suggestion is settled on
    /// grounds a task the owner took on is not (someone else's message, a
    /// meeting booked since).
    ///
    /// Nor while the owner said it is still open after that check
    /// (`Correction.stillOpen`): only a later check offers it again.
    func looksDone(_ task: TaskItem) -> Bool {
        guard task.isOpen, !task.urgent, let advice = advice(task), advice.verdict == .settled, let checked = advice.checkedAt else { return false }
        if let said = day.starts.stillOpen[task.path], said > checked { return false }
        return true
    }

    /// What "Still open" writes as the correction's words.
    static let stillOpenWords = "Still open"

    /// The open tasks that look done and are with the owner, the most
    /// recent first. One that is with someone else now (a person the owner
    /// said they are waiting on, a session that works on it) is listed
    /// where that is said, on "Not with you now" or under its session's
    /// row, and not here as well: Next keeps such a task out by the same
    /// word (`heldElsewhere`). It is offered as done once it is back.
    var lookDone: [TaskItem] {
        day.tasks.filter { looksDone($0) && !heldElsewhere($0) }.sorted { (heard($1), $1.id) < (heard($0), $0.id) }
    }

    /// One of them as its row: what it is, the project it is on, why it
    /// looks done, the line the check quotes, what the check rests on, an
    /// empty tick and a task's menu. It is offered: nothing is ticked for
    /// the owner.
    func looksDoneRow(_ task: TaskItem) -> LooksDone {
        let advice = advice(task)
        return LooksDone(
            // Why it looks done is the row's line under its name: a fragment, as every such line is.
            id: task.id, title: task.name, stripe: stripe(task), project: rowProject(task),
            reason: advice?.reason.flatMap(Advice.kept).map(Words.fragment),
            quote: advice?.quote.map(Words.unmarked),
            evidence: advice.flatMap(evidence),
            tick: ButtonPresentation(DayEngine.doneWords, glyph: .done, iconOnly: true, role: .secondary, command: .done(task.id)),
            still: keepsReasons
                ? ButtonPresentation(
                    DayEngine.stillOpenWords, role: .quiet, command: .start(.stillOpen(task: task.id)),
                    said: DayEngine.said(DayEngine.stillOpenWords, of: task.name)) : nil,
            menu: rowMenu(task))
    }

    /// "Tasks that look done, 3": one line under Next, which opens in
    /// place to them. It names its noun, as every line that stands for
    /// items does. Nil where none does.
    var looksDoneLine: DayLine? {
        let tasks = lookDone
        guard !tasks.isEmpty else { return nil }
        return DayLine(id: "looksdone", glyph: .moss, title: Words.counted("Tasks that look done", tasks.count), opens: .looksDone(tasks.map(looksDoneRow)))
    }
}
