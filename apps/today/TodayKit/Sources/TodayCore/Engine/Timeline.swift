import Foundation
import SubstrateCore

// The shape of the day: free stretches and runs of meetings, in order. A
// stretch has no header and no name on the screen; how long until the next
// fixed point is on that meeting's own row.

extension DayEngine {
    struct Run: Equatable {
        var from: Date
        var to: Date
        var meetings: [Meeting]
    }

    enum Phase: Equatable {
        case past, now, later
    }

    struct Stretch: Equatable {
        var index: Int
        var from: Date
        var to: Date
        var phase: Phase
        /// A fixed point is this close: the meeting leads and the rows wait.
        var near: Bool
        var next: Run?
    }

    /// How close a fixed point is when it leads and the rows wait.
    static let nearWindow: TimeInterval = 10 * 60
    /// How long before the next fixed point its count is said: hours ahead,
    /// its time says enough.
    static let countWindow: TimeInterval = 60 * 60
    /// How long before its slot a routine is first among the rows.
    static let routineWindow: TimeInterval = 60 * 60
    /// The hour the evening starts, when the wrap is a row of the day, and
    /// the hour the day is closing, when it leads what is left.
    static let eveningHour = 18
    static let closingHour = 21

    /// Today's meetings, in order of their start.
    var todaysMeetings: [Meeting] {
        day.meetings.filter { $0.start < day.startOfTomorrow && $0.end > day.startOfToday }.sorted { ($0.start, $0.id) < ($1.start, $1.id) }
    }

    /// Meetings less than a quarter of an hour apart are one run.
    var runs: [Run] {
        var out: [Run] = []
        for meeting in todaysMeetings {
            if var last = out.last, meeting.start.timeIntervalSince(last.to) < 15 * 60 {
                last.meetings.append(meeting)
                last.to = max(last.to, meeting.end)
                out[out.count - 1] = last
            } else {
                out.append(Run(from: meeting.start, to: meeting.end, meetings: [meeting]))
            }
        }
        return out
    }

    func phase(_ from: Date, _ to: Date) -> Phase { to <= now ? .past : from <= now ? .now : .later }

    /// The free stretches: before the first run, between runs, and after
    /// the last one until the day ends. Always one more than the runs.
    var stretches: [Stretch] {
        let runs = runs
        var out: [Stretch] = []
        var cursor = day.startOfToday
        for (index, run) in runs.enumerated() {
            let phase = phase(cursor, run.from)
            out.append(
                Stretch(
                    index: index, from: cursor, to: run.from, phase: phase,
                    near: phase == .now && run.from.timeIntervalSince(now) <= DayEngine.nearWindow, next: run))
            cursor = run.to
        }
        out.append(Stretch(index: runs.count, from: cursor, to: day.startOfTomorrow, phase: phase(cursor, day.startOfTomorrow), near: false, next: nil))
        return out
    }

    /// The stretch open rows are placed in when theirs has passed: the
    /// current one, or the one after the run the owner is in.
    var currentStretch: Int {
        let stretches = stretches
        if let current = stretches.first(where: { $0.phase == .now }) { return current.index }
        return stretches.first { $0.phase == .later }?.index ?? max(0, stretches.count - 1)
    }

    /// The stretch a moment falls in: its own, or the next when it is
    /// inside a run; never one that has passed.
    func stretch(at moment: Date) -> Int {
        let stretches = stretches
        let own = stretches.first { moment < $0.to }?.index ?? stretches.count - 1
        return max(own, currentStretch)
    }

    /// The instants after now, up to the end of today, at which the order
    /// of the day changes with no record changing and no count of minutes
    /// moving: a run of meetings comes near, a meeting starts or ends, a
    /// routine comes within its hour, a task moved to a time reaches it,
    /// something marked urgent that nobody checked starts to interrupt, the
    /// night stops being called the night at midday, the evening and the
    /// closing of the day begin, and the day ends. In order, each once. What draws the day ahead of time, a widget's
    /// timeline, is made at these and at no instant between them.
    var turns: [Date] {
        var out: Set<Date> = [day.startOfTomorrow]
        for run in runs { out.insert(run.from.addingTimeInterval(-DayEngine.nearWindow)) }
        for meeting in todaysMeetings { out.formUnion([meeting.start, meeting.end]) }
        for routine in todaysRoutines where doneAt(routine) == nil { out.insert(routine.slot.addingTimeInterval(-DayEngine.routineWindow)) }
        for task in day.tasks {
            if let moved = task.notBefore { out.insert(moved) }
            if case .unchecked(interrupts: false)? = urgentState(task) { out.insert(task.updatedAt.addingTimeInterval(day.preference.urgentWait)) }
        }
        for hour in [DayEngine.middayHour, DayEngine.eveningHour, DayEngine.closingHour] {
            if let at = calendar.date(bySettingHour: hour, minute: 0, second: 0, of: now) { out.insert(at) }
        }
        return out.filter { $0 > now && $0 <= day.startOfTomorrow }.sorted()
    }

    // MARK: Overlaps

    struct Overlap: Equatable {
        var id: String
        var meetings: [Meeting]
        /// The owner's choice: a meeting's path, or "both".
        var chosen: String?
        var chosenAt: Date?

        var first: Date { meetings.map(\.start).min() ?? .distantPast }
    }

    /// Meetings that share time, in pairs: each meeting with the next one
    /// that starts before it ends, and each meeting in one pair at most.
    /// Two that only touch do not overlap.
    var overlaps: [Overlap] {
        let meetings = todaysMeetings
        var paired: Set<String> = []
        var out: [Overlap] = []
        for (index, first) in meetings.enumerated() where !paired.contains(first.id) {
            guard let second = meetings[(index + 1)...].first(where: { !paired.contains($0.id) && $0.start < first.end && first.start < $0.end }) else {
                continue
            }
            paired.formUnion([first.id, second.id])
            let paths = [first.path, second.path]
            let record = day.plan?.overlaps.first { Set($0.events) == Set(paths) }
            out.append(Overlap(id: "ov-\(first.id)+\(second.id)", meetings: [first, second], chosen: record?.chosen, chosenAt: record?.at))
        }
        return out
    }

    func overlap(of meeting: Meeting) -> Overlap? { overlaps.first { $0.meetings.contains { $0.id == meeting.id } } }

    /// "The 15:00 overlap".
    func name(_ overlap: Overlap) -> String { "The \(clock(overlap.meetings.map(\.start).max() ?? overlap.first)) overlap" }

    func text(_ overlap: Overlap) -> String {
        let parts = overlap.meetings.map { "\($0.title) at \(clock($0.start))" }
        return Words.list(parts) + " share time."
    }

    /// An overlap's options: each meeting, and both where one starts after
    /// the other. `selected` is the owner's choice, or a draft's above the
    /// plan's Save. The assistant has no option here: nothing in the
    /// records says which it would choose.
    func options(_ overlap: Overlap, selected: String?, command: (String) -> TodayCommand) -> OptionList {
        var rows = overlap.meetings.map { meeting in
            let others = overlap.meetings.filter { $0.id != meeting.id }.map(\.title)
            return OptionRow(
                id: meeting.path, name: meeting.title, line: "You go to \(meeting.title). \(Words.list(others)) \(others.count == 1 ? "is" : "are") left.",
                selected: selected == meeting.path, command: command(meeting.path))
        }
        if overlap.meetings.count == 2, overlap.meetings[0].start < overlap.meetings[1].start {
            let (first, second) = (overlap.meetings[0], overlap.meetings[1])
            rows.append(
                OptionRow(
                    id: "both", name: "Both: \(first.title) until \(clock(second.start)), then \(second.title)",
                    line: "No message. \(second.title) starts when you leave \(first.title).", selected: selected == "both",
                    command: command("both")))
        }
        return OptionList(.round, rows)
    }

    func card(_ overlap: Overlap) -> OverlapCard {
        OverlapCard(
            id: overlap.id, name: name(overlap), text: text(overlap),
            pill: overlap.chosen == nil ? Pill(.caution, "To choose") : Pill(.neutral, "Chosen"),
            options: options(overlap, selected: overlap.chosen) { .decideOverlap(overlap.id, option: $0) },
            chosen: overlap.chosen.flatMap { _ in overlap.chosenAt.map { "Chosen at \(clock($0)). No message is needed." } })
    }

    /// Whether the owner goes to a meeting of an overlap that is chosen.
    func attends(_ meeting: Meeting) -> Bool? {
        guard let overlap = overlap(of: meeting), let chosen = overlap.chosen else { return nil }
        return chosen == "both" || chosen == meeting.path
    }

    // MARK: Meetings

    /// The next fixed point: the first meeting that has not started.
    var nextMeeting: Meeting? { todaysMeetings.first { $0.start > now && attends($0) != false } }

    func people(_ meeting: Meeting) -> [(name: String, person: Person?)] {
        meeting.people.compactMap { attendee in
            if let path = attendee.contact, let person = day.person(path) { return (person.name, person) }
            guard !attendee.name.isEmpty else { return nil }
            // An attendee named as a contact the day already holds is that contact.
            let known = day.people.values.first { $0.name.caseInsensitiveCompare(attendee.name) == .orderedSame }
            return (attendee.name, known)
        }
    }

    func badge(name: String, person: Person?) -> Badge {
        person?.badge ?? Badge(initials: Words.initials(name, last: true), hue: Words.hue(name.lowercased()))
    }

    /// The tasks a meeting's dossier ties to it: the ones its links name
    /// as the owner's task for it, and the ones open between the owner and
    /// the one other person in it. Nothing else reaches a meeting: the app
    /// joins no task to one by who is in it (docs/relevance.md). What only
    /// shares a person (`held`) is not about the meeting, and is not here.
    /// Nor is one that was finished or given up since the dossier was written.
    func tasks(of meeting: Meeting) -> [TaskItem] {
        guard let dossier = day.dossier(meeting) else { return [] }
        let gone = day.unrelated[dossier.path] ?? []
        var seen: Set<String> = []
        return (dossier.links.filter { !gone.contains($0.id) }.compactMap(\.task) + dossier.between).compactMap { id in
            seen.insert(id).inserted ? day.task(id) : nil
        }.filter { $0.isOpen || $0.isProposed }
    }

    /// A dossier's purpose as it is drawn: none where the link it rests on
    /// is one the owner said is not related, since what it said went with it.
    func purpose(of dossier: Dossier?) -> String? {
        guard let dossier, let purpose = dossier.purpose else { return nil }
        if let from = dossier.purposeFrom, (day.unrelated[dossier.path] ?? []).contains(from) { return nil }
        return purpose
    }

    /// What the owner's corrections say without words: the same on every
    /// record they are kept in.
    static let notRelatedWords = "Not related"
    static let notMineWords = "Not mine"

    /// Whether a correction can say why without words (today 5): where it
    /// cannot, "Not related" and "Not mine" are not offered.
    var keepsReasons: Bool { day.discovery.reasons }

    func taskLine(_ task: TaskItem) -> TaskLine {
        let line: String
        switch task.status {
        case .done: line = doneLine(task)
        case .abandoned: line = "Dropped."
        case .proposed: line = "A suggestion, not answered yet."
        case .open:
            if todaysTasks.contains(where: { $0.id == task.id }) {
                line = "Today."
            } else if let moved = task.notBefore, moved > now {
                line = "\(Words.cap(Words.day(moved, now: now, calendar)))."
            } else if let due = task.dueDay {
                line = "Due \(Words.day(due.start(in: calendar, hour: 12), now: now, calendar))."
            } else {
                line = "Not today."
            }
        }
        let pill: Pill? = task.urgent && task.isOpen ? .urgent : task.isProposed ? .suggested : nil
        return TaskLine(
            id: task.id, glyph: task.status == .done ? .done : .task, title: task.name, line: line, pill: pill, stripe: stripe(task),
            context: stepContext(task), opens: .task(task.id))
    }

    /// The day a record's newest part was said, as a date: "Tuesday 17
    /// November", never a day named from today.
    func said(_ at: Date) -> String { Words.longDate(at, calendar) }

    /// One link of a dossier as the card draws it: what it is to the
    /// meeting, what it is, the line that proves it, why it matters, the
    /// way to it, and "Not related".
    func related(_ link: Dossier.Link, of meeting: Meeting) -> MeetingCard.Related {
        var out = MeetingCard.Related(
            id: link.id, pill: Pill(.neutral, link.label), inferred: link.inferred ? Pill(.caution, "Inferred") : nil, title: link.title,
            date: link.at.map(said), quote: link.quote, why: link.why)
        if let task = link.task.flatMap(day.task) {
            // A task is opened as a task: its page, in the app.
            out.title = link.title ?? task.name
            out.page = ButtonPresentation("Open the task", role: .quiet, opens: .task(task.id))
        } else if let address = link.url, let url = URL(string: address), url.scheme?.lowercased().hasPrefix("http") == true {
            let name = SourcePages.name(of: url)
            out.links = [SourceLink(id: "source", title: name, label: "Open in \(name)", url: address)]
        } else {
            // No page of its own in the record: found as a task's origin is, by the record quoted and else by its
            // thread's opener, and where neither names a page, the record itself.
            let own = day.links(for: link.record)
            let page = own.first { $0.id == "source" } ?? day.links(for: link.thread).first { $0.id == "source" }
            out.links = [page ?? own.first].compactMap { $0 }
        }
        if keepsReasons {
            out.remove = ButtonPresentation(DayEngine.notRelatedWords, role: .quiet, command: .notRelated(meeting: meeting.id, link: link.id))
        }
        return out
    }

    func meetingCard(_ meeting: Meeting) -> MeetingCard {
        let dossier = day.dossier(meeting)
        let who = people(meeting)
        let over = meeting.end <= now
        let soon = meeting.start.timeIntervalSince(now) <= 10 * 60 && !over
        var meta: [String] = []
        if let place = meeting.place { meta.append(place) }
        if meeting.count > 1 { meta.append("\(meeting.count) people") }
        let chips = Chips(
            people: who.compactMap { entry in entry.person.map { PersonChip(id: $0.path, label: $0.short, badge: $0.badge) } })
        var card = MeetingCard(
            meta: meta.isEmpty ? nil : Words.cap(meta.joined(separator: ", ")), chips: chips, purpose: purpose(of: dossier),
            overlap: overlap(of: meeting).map(card),
            // A meeting that ended is joined no more, and is not prepared for: hours after it, its card led with both.
            join: over
                ? nil
                : meeting.join.flatMap { url in
                    soon
                        ? ButtonPresentation("Join", glyph: .join, role: .primary, wide: true, url: url)
                        : ButtonPresentation("Join link", glyph: .join, role: .quiet, url: url)
                },
            moss: mossBox(
                .meeting(meeting.id), about: meeting.title, named: meeting.title,
                asks: (over ? [] : ["Prepare me in three lines"]) + ["What is open with the people in it?"]))
        if let page = meeting.page, let url = URL(string: page), url.scheme?.hasPrefix("http") == true {
            let name = SourcePages.name(of: url)
            card.links = [SourceLink(id: "source", title: name, label: "Open in \(name)", url: page)]
        }
        guard let dossier else { return card }
        // What the owner said is not related has left the card, and what was to be raised from it with it.
        let gone = day.unrelated[dossier.path] ?? []
        card.related = dossier.links.filter { !gone.contains($0.id) }.map { related($0, of: meeting) }
        let rests = Dictionary(dossier.raiseFrom.map { ($0.text, $0.link) }, uniquingKeysWith: { first, _ in first })
        card.raise = dossier.raise.filter { text in
            guard let link = rests[text] ?? nil else { return true }
            return !gone.contains(link)
        }
        card.invite = dossier.invite.enumerated().map { index, link in
            SourceLink(id: "invite\(index)", title: link.title, label: "Open \(link.title)", url: link.url)
        }
        func lines(_ ids: [String]) -> [TaskLine] { ids.compactMap(day.task).filter { $0.isOpen || $0.isProposed }.map(taskLine) }
        card.between = lines(dossier.between)
        if !card.between.isEmpty {
            let other = who.count == 1 ? who[0].person?.short ?? who[0].name.split(separator: " ").first.map(String.init) ?? who[0].name : nil
            card.betweenTitle = "Open between you and \(other ?? "the people in it")"
        }
        let held = lines(dossier.held)
        // How many there are is the dossier's to say: it lists twelve at most.
        let count = max(dossier.heldCount, held.count)
        if count > 0 {
            let rest = count - held.count
            card.held = MeetingCard.Held(
                line: "\(Words.things(count, "other open item")) \(count == 1 ? "names" : "name") someone here and "
                    + "\(count == 1 ? "is" : "are") not about this meeting.",
                tasks: held,
                more: !held.isEmpty && rest > 0 ? "\(Words.num(rest)) more \(rest == 1 ? "is" : "are") not listed." : nil)
        }
        if let checked = dossier.checkedAt {
            card.checked = isToday(checked) ? "Checked at \(clock(checked))." : "Checked \(Words.when(checked, now: now, calendar))."
        }
        return card
    }

    /// - Parameter tie: set where the meeting it shares time with is drawn
    ///   next to it.
    func meetingRow(_ meeting: Meeting, leads: Bool, tie: MeetingTie? = nil) -> MeetingRow {
        let who = people(meeting)
        let attends = attends(meeting)
        // Its purpose, or nothing: never a task.
        var line = purpose(of: day.dossier(meeting))
        // Hours ahead the time says enough: the count is for the hour before.
        let isNext = nextMeeting?.id == meeting.id && meeting.start.timeIntervalSince(now) <= DayEngine.countWindow
        // While the two wait for a choice they are their times and titles, and one line that asks.
        if tie?.toChoose == true { line = nil }
        var row = MeetingRow(
            id: meeting.id, start: clock(meeting.start), end: clock(meeting.end), title: meeting.title,
            people: who.prefix(3).map { badge(name: $0.name, person: $0.person) },
            attendance: attends.map { $0 ? "Going." : "Not going." }, line: attends == false ? nil : line,
            until: isNext ? Words.until(meeting.start, now: now) : nil, live: meeting.start <= now && meeting.end > now, leads: leads,
            off: attends == false, card: meetingCard(meeting))
        row.tie = tie
        return row
    }

    /// The shape of the day in real times, for the plan's opening line.
    var shape: String? {
        let coming = runs.filter { $0.to > now }
        guard let first = coming.first else { return todaysMeetings.isEmpty ? "No meetings today." : "No more meetings today." }
        let last = coming[coming.count - 1]
        var text = first.from <= now ? "In meetings now" : "Free until \(first.meetings[0].title) at \(clock(first.from))"
        text += coming.count == 1 && first.from > now ? ", which ends at \(clock(last.to))" : ", then meetings until \(clock(last.to))"
        let gaps = zip(coming, coming.dropFirst()).map { clock($0.0.to) }
        if !gaps.isEmpty { text += ", with \(gaps.count == 1 ? "a gap" : "gaps") at \(Words.list(gaps))" }
        return text + "."
    }
}
