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

    /// The instants after now, up to the end of today, at which the day
    /// changes with no record changing and no count of minutes moving: a
    /// meeting comes near, starts or ends, a routine comes within its hour,
    /// a task moved to a time reaches it, a task due at a time passes it,
    /// something marked urgent that nobody checked starts to interrupt, the
    /// evening and the closing of the day begin, and the day ends. In
    /// order, each once. What draws the day ahead of time, a widget's
    /// timeline, is made at these and at no instant between them.
    var turns: [Date] {
        var out: Set<Date> = [day.startOfTomorrow]
        // A meeting comes near, and stands above Next from then.
        for meeting in todaysMeetings {
            out.formUnion([meeting.start, meeting.end, meeting.start.addingTimeInterval(-DayEngine.nearWindow)])
        }
        for routine in todaysRoutines where doneAt(routine) == nil { out.insert(routine.slot.addingTimeInterval(-DayEngine.routineWindow)) }
        for task in day.tasks {
            if let moved = task.notBefore { out.insert(moved) }
            // What is due at a time today was due once that time has passed.
            if let due = task.dueAt { out.insert(due) }
            if case .unchecked(interrupts: false)? = urgentState(task) { out.insert(task.updatedAt.addingTimeInterval(day.preference.urgentWait)) }
        }
        for hour in [DayEngine.eveningHour, DayEngine.closingHour] {
            if let at = calendar.date(bySettingHour: hour, minute: 0, second: 0, of: now) { out.insert(at) }
        }
        return out.filter { $0 > now && $0 <= day.startOfTomorrow }.sorted()
    }

    // MARK: Overlaps

    struct Overlap: Equatable {
        var id: String
        /// The meetings that share time, in order of their start: two, or
        /// a chain of more.
        var meetings: [Meeting]
        /// The owner's choice, as the option's id (`optionID`): the paths
        /// of the meetings he goes to, or "both".
        var chosen: String?
        var chosenAt: Date?

        var first: Date { meetings.map(\.start).min() ?? .distantPast }

        /// The paths of the meetings a choice goes to: every one for
        /// "both", else the ones the option names.
        func going(_ choice: String) -> Set<String> {
            choice == Overlap.both ? Set(meetings.map(\.path)) : Set(choice.split(separator: Overlap.separator).map(String.init))
        }

        /// The option that leaves one meeting early for the other, where
        /// two overlap and one starts after the other.
        static let both = "both"
        /// What parts the paths in an option of several meetings: no
        /// record's path holds it.
        static let separator: Character = "+"

        /// The id of the option that goes to `meetings`: its one path, as
        /// the plan has always kept a choice, or its paths joined.
        static func optionID(_ meetings: [Meeting]) -> String { meetings.map(\.path).joined(separator: String(separator)) }
    }

    static func shareTime(_ a: Meeting, _ b: Meeting) -> Bool { a.start < b.end && b.start < a.end }

    /// Meetings that share time, each group one choice: a meeting with the
    /// ones it overlaps and the ones those overlap, so four that overlap
    /// in a row are one overlap and not two pairs to choose between. Two
    /// that only touch do not overlap.
    var overlaps: [Overlap] {
        var groups: [[Meeting]] = []
        var end = Date.distantPast
        // In order of their start, a meeting joins the group before it while it starts before that group ends.
        for meeting in todaysMeetings {
            if !groups.isEmpty, meeting.start < end {
                groups[groups.count - 1].append(meeting)
                end = max(end, meeting.end)
            } else {
                groups.append([meeting])
                end = meeting.end
            }
        }
        return groups.filter { $0.count > 1 }.map { meetings in
            let paths = Set(meetings.map(\.path))
            let record = day.plan?.overlaps.first { Set($0.events) == paths }
            return Overlap(id: "ov-" + meetings.map(\.id).joined(separator: "+"), meetings: meetings, chosen: record?.chosen, chosenAt: record?.at)
        }
    }

    func overlap(of meeting: Meeting) -> Overlap? { overlaps.first { $0.meetings.contains { $0.id == meeting.id } } }

    /// "The 15:00 overlap": named for the moment two of its meetings
    /// first share, the start of the second.
    func name(_ overlap: Overlap) -> String { "The \(clock(overlap.meetings.count > 1 ? overlap.meetings[1].start : overlap.first)) overlap" }

    func text(_ overlap: Overlap) -> String {
        let parts = overlap.meetings.map { "\($0.title) at \(clock($0.start))" }
        return Words.list(parts) + " share time."
    }

    /// The most meetings of one overlap whose ways through are worked
    /// out: past it each meeting alone is an option.
    static let waysLimit = 10

    /// The ways through an overlap: every set of its meetings no two of
    /// which share time, and to which no other of them could be added. For
    /// two it is each alone; for four in a row it is the first with the
    /// third, the first with the fourth, and the second with the fourth.
    static func ways(through meetings: [Meeting]) -> [[Meeting]] {
        guard meetings.count <= waysLimit else { return meetings.map { [$0] } }
        var out: [[Meeting]] = []
        func extend(_ chosen: [Meeting], from index: Int) {
            guard index < meetings.count else {
                let whole = !meetings.contains { meeting in !chosen.contains { $0.id == meeting.id || shareTime($0, meeting) } }
                if whole, !chosen.isEmpty { out.append(chosen) }
                return
            }
            if !chosen.contains(where: { shareTime($0, meetings[index]) }) { extend(chosen + [meetings[index]], from: index + 1) }
            extend(chosen, from: index + 1)
        }
        extend([], from: 0)
        return out
    }

    /// An overlap's options, one list for the whole of it: each way
    /// through it, and for two where one starts after the other, both.
    /// `selected` is the owner's choice, or a draft's above the plan's
    /// Save. The assistant has no option here: nothing in the records says
    /// which it would choose.
    func options(_ overlap: Overlap, selected: String?, command: (String) -> TodayCommand) -> OptionList {
        var rows = DayEngine.ways(through: overlap.meetings).map { way in
            let others = overlap.meetings.filter { meeting in !way.contains { $0.id == meeting.id } }.map(\.title)
            let id = Overlap.optionID(way)
            return OptionRow(
                id: id, name: way.count == 1 ? way[0].title : way.map(\.title).joined(separator: ", then "),
                line: "You go to \(Words.list(way.map(\.title))). \(Words.list(others)) \(others.count == 1 ? "is" : "are") left.",
                selected: selected == id, command: command(id))
        }
        if overlap.meetings.count == 2, overlap.meetings[0].start < overlap.meetings[1].start {
            let (first, second) = (overlap.meetings[0], overlap.meetings[1])
            rows.append(
                OptionRow(
                    id: Overlap.both, name: "Both: \(first.title) until \(clock(second.start)), then \(second.title)",
                    line: "No message. \(second.title) starts when you leave \(first.title).", selected: selected == Overlap.both,
                    command: command(Overlap.both)))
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
        return overlap.going(chosen).contains(meeting.path)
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
            seen.insert(id).inserted ? tasksByID[id] : nil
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
        case .done: line = finishedWords(task)
        case .abandoned: line = DayEngine.wontDoWords
        case .proposed: line = comesBack(task) ?? "A suggestion, not answered yet"
        case .open:
            // On today, else when it comes back or is due, as a real date and in the words every line says it in.
            line = todaysTasks.contains(where: { $0.id == task.id }) ? "Today" : comesBack(task) ?? dueWords(task) ?? "Not today"
        }
        let pill: Pill? = task.urgent && task.isOpen ? .urgent : task.isProposed ? .suggested : nil
        return TaskLine(
            id: task.id, glyph: task.status == .done ? .done : .task, title: task.name, line: line, pill: pill, stripe: stripe(task),
            context: stepContext(task), opens: .task(task.id))
    }

    /// The day a record's newest part was said, as a row says a date:
    /// "Tue 17 Nov", never a day named from today.
    func said(_ at: Date) -> String { dated(at) }

    /// One link of a dossier as the card draws it: what it is to the
    /// meeting, what it is, the line that proves it, why it matters, the
    /// way to it, and "Not related".
    func related(_ link: Dossier.Link, of meeting: Meeting) -> MeetingCard.Related {
        var out = MeetingCard.Related(
            id: link.id, pill: Pill(.neutral, link.label), inferred: link.inferred ? Pill(.caution, "Inferred") : nil, title: link.title,
            date: link.at.map(said), quote: link.quote.map(Words.unmarked), why: link.why)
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
        let enriched = meetingEnrichment(meeting, who: who, dossier: dossier, moss: card.moss)
        card.subtype = enriched.subtype
        card.attendeeNames = enriched.attendeeNames
        card.liveRelated = enriched.liveRelated
        card.actions = enriched.actions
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
            card.checked = isToday(checked) ? "Checked at \(clock(checked))." : "Checked \(dateTime(checked))."
        }
        return card
    }

    /// - Parameter tie: set where the meetings it shares time with are
    ///   drawn next to it.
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
            attendance: attends.map { $0 ? "Going." : "Not going." }, line: attends == false ? nil : line.map(Words.fragment),
            until: isNext ? Words.until(meeting.start, now: now) : nil, live: meeting.start <= now && meeting.end > now, leads: leads,
            off: attends == false, card: meetingCard(meeting))
        row.tie = tie
        // The titles of the others it shares time with, for the line that says what it overlaps.
        row.overlapsWith = overlap(of: meeting)?.meetings.filter { $0.id != meeting.id }.map(\.title) ?? []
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
