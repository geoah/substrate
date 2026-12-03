import Foundation
import SubstrateCore

// The pane: the bar, then the day in its parts, each in the order it is
// drawn. What stands above the named parts; Next with its lines; Today,
// the day's timeline. On one column they follow each other; a wider
// window may put Next and Today side by side, and needs nothing made
// again for it.

extension DayEngine {
    // MARK: How today stands on a project

    /// How today stands on a project: what is on today, how much of it is
    /// done, and, before the plan is saved, how many are suggested for it.
    struct Standing: Equatable {
        var done = 0
        var total = 0
        var suggested = 0
    }

    /// How today stands on every project, counted in one pass over the
    /// tasks: a page of projects reads each from here, not by filtering
    /// every task for each one.
    func standings() -> [String: Standing] {
        var out: [String: Standing] = [:]
        for task in todaysTasks {
            if let list = task.list { out[list, default: Standing()].total += 1 }
        }
        for task in day.tasks where task.status == .done && (task.completedAt.map(isToday) ?? false) {
            guard let list = task.list else { continue }
            out[list, default: Standing()].done += 1
            out[list, default: Standing()].total += 1
        }
        if !planSaved {
            for task in day.tasks where task.isOpen && !hidden(task) && !isStep(task) && suggestedForToday(task) {
                if let list = task.list { out[list, default: Standing()].suggested += 1 }
            }
        }
        return out
    }

    static let nothingToday = "Nothing for today"

    /// How today stands on a project, in a few words.
    func stand(_ list: ListItem, in standings: [String: Standing]? = nil) -> String {
        let standing = (standings ?? self.standings())[list.id] ?? Standing()
        if standing.total > 0 { return "\(standing.done) of \(standing.total) done" }
        if !planSaved, standing.suggested > 0 { return "\(standing.suggested) suggested" }
        return DayEngine.nothingToday
    }

    /// How today stands on a project in a few characters: "0/1". Nil where
    /// nothing is on today.
    func tally(_ list: ListItem, in standings: [String: Standing]) -> Tally? {
        guard let standing = standings[list.id], standing.total > 0 else { return nil }
        return Tally(shown: "\(standing.done)/\(standing.total)", said: "\(standing.done) of \(standing.total) done")
    }

    // MARK: The bar

    var bar: BarPresentation { BarPresentation(date: Words.longDate(now, calendar), dateShort: Words.shortDate(now, calendar)) }

    // MARK: Today's timeline

    /// When a task is needed, among tasks of one flag: its time, else the
    /// start of its day when that is today or past, else never.
    func due(_ task: TaskItem) -> Date {
        if let at = task.dueAt { return at }
        if let day = task.dueDay, day <= self.day.today { return day.start(in: calendar) }
        return .distantFuture
    }

    /// Whether a meeting is on now or starts within ten minutes.
    func isNear(_ meeting: Meeting) -> Bool { meeting.end > now && meeting.start.timeIntervalSince(now) <= DayEngine.nearWindow }

    /// The meetings of today that have not ended, each as its line, tied
    /// to the ones it shares time with, in two parts: the ones that stand
    /// above Next, on now or starting within ten minutes, each ending with
    /// Join where it has a link; and the rest, for Today's timeline. Meetings that
    /// share time stay together: the whole of an overlap stands above Next
    /// once one of its meetings the owner may go to is that near.
    var meetingLines: (above: [MeetingRow], clock: [(at: Date, row: MeetingRow)]) {
        var above: [MeetingRow] = []
        var clock: [(at: Date, row: MeetingRow)] = []
        var seen: Set<String> = []
        for meeting in todaysMeetings where meeting.end > now {
            let overlap = overlap(of: meeting)
            if let overlap {
                guard seen.insert(overlap.id).inserted else { continue }
            }
            let members = overlap.map { $0.meetings.filter { $0.end > now } } ?? [meeting]
            let near = members.contains { isNear($0) && attends($0) != false }
            for (index, member) in members.enumerated() {
                var tie: MeetingTie?
                if let overlap, members.count > 1 {
                    let last = index == members.count - 1
                    tie = MeetingTie(
                        id: overlap.id, others: members.filter { $0.id != member.id }.map(\.id), second: index > 0, last: last,
                        toChoose: overlap.chosen == nil, ask: overlap.chosen == nil && last ? ask(members.count) : nil)
                }
                var row = meetingRow(member, leads: false, tie: tie)
                if near {
                    // The first step of a meeting that is on or about to start: its link, where the owner goes to it.
                    if isNear(member), attends(member) != false, let url = member.join { row.step = .join(url, meeting: member.title) }
                    above.append(row)
                } else {
                    clock.append((member.start, row))
                }
            }
        }
        return (above, clock)
    }

    /// "These two overlap. Choose one.", under the last of the lines that share time.
    func ask(_ count: Int) -> String {
        count == 2 ? "These two overlap. Choose one." : "These \(Words.low(Words.num(count))) overlap. Choose which you go to."
    }

    /// The timeline of Today: the rest of today's meetings and the
    /// routines still to log, each at its time, in one order; the line
    /// that says now, where something open is before it and something
    /// comes after it; directly above the next meeting what the assistant
    /// asks about something flagged High that the meeting cuts short; and
    /// the wrap at the close. While the day's meetings are not read it
    /// says so first.
    func clock(meetings: [(at: Date, row: MeetingRow)], next: [NextEntry], interrupted: Bool) -> [PaneItem] {
        var timed: [(at: Date, order: Int, item: PaneItem)] = meetings.enumerated().map { ($1.at, $0, .meeting($1.row)) }
        // Until the day's meetings are read the timeline says so, first: an empty one would say there are none.
        if !day.meetingsRead { timed.append((.distantPast, -2, .note(NoteLine(id: DayEngine.calendarNote, text: DayEngine.readingCalendar)))) }
        // A routine stands at the time it is due, until it is logged: none is out of reach before or after its time.
        let open = todaysRoutines.filter { doneAt($0) == nil }
        for routine in open { timed.append((routine.slot, -1, .row(row(routine, state: .next)))) }
        // In time order; at one instant a routine before a meeting, and meetings as they were given, so the
        // lines of an overlap stay together.
        let sorted = timed.enumerated().sorted { ($0.element.at, $0.element.order, $0.offset) < ($1.element.at, $1.element.order, $1.offset) }
        var out = sorted.map(\.element.item)
        // The line that says now, before the first thing that comes after it.
        if let line = nowLine(open: open), let at = sorted.firstIndex(where: { $0.element.at >= minute }) { out.insert(.now(line), at: at) }
        if !interrupted, let asked = unfinished(of: next) {
            // What it asks stands with the meeting it names, wherever the routines before that meeting stand.
            let at = out.firstIndex { $0.id == "meeting:" + asked.before } ?? 0
            out.insert(contentsOf: asked.cards.map(PaneItem.unfinished), at: at)
        }
        if let wrap = wrapRow(after: !out.isEmpty) { out.append(.row(wrap)) }
        return out
    }

    /// The minute that is running, from its first second: a thing is
    /// before now once the minute it was due in is over, and not while
    /// that minute runs, when a line that says the same time would stand
    /// under it.
    var minute: Date { calendar.dateInterval(of: .minute, for: now)?.start ?? now }

    /// The line that says now, where Today's timeline has one: something
    /// that is still open was due before now, so the line says why it
    /// stands there. A routine not logged is such a thing, once its logs
    /// are read; a meeting never is, since one that is on stands above
    /// Next, and one the owner does not go to is not open. Nil where
    /// nothing open is before now. Where nothing in the timeline comes
    /// after now, whoever places the line draws none: the close of the day
    /// has no time of its own, and no line parts what is late from it.
    /// - Parameter open: today's routines that are not logged.
    func nowLine(open: [RoutineRow]) -> NowLine? {
        guard day.read, open.contains(where: { $0.slot < minute }) else { return nil }
        let time = clock(now)
        return NowLine(time: time, said: "\(DayEngine.nowWord), \(time)")
    }

    /// What a screen reader hears before the time of the line that says now.
    static let nowWord = "Now"

    /// The day is closing: the evening is over and no meeting is left.
    var closing: Bool {
        guard let at = calendar.date(bySettingHour: DayEngine.closingHour, minute: 0, second: 0, of: now), now >= at else { return false }
        return !todaysMeetings.contains { $0.end > now && attends($0) != false }
    }

    /// The wrap, as the last line of Today, all day and until the day is
    /// closed: the last thing ahead. Before the evening it is never the
    /// one thing of a timeline with nothing else on it. Once the day is
    /// closing it says how it stands.
    /// - Parameter others: the timeline holds something else.
    func wrapRow(after others: Bool) -> Row? {
        let evening = calendar.date(bySettingHour: DayEngine.eveningHour, minute: 0, second: 0, of: now).map { now >= $0 } ?? false
        guard others || evening else { return nil }
        return wrapRow(state: .next, closing: closing)
    }

    // MARK: The pane

    public var pane: PanePresentation {
        let urgent = interrupting
        let lines = meetingLines
        // Everything Next's rules hold, in its three places: what is owed at a meeting that stands above Next,
        // which stands above that meeting; Next's rows; and what is behind the line under them.
        let parts = nextParts(above: lines.above)
        let things = parts.rows
        // The tasks to work on now, wherever each is drawn: what Today's timeline reads.
        let next = DayEngine.tasks(of: parts.things)
        var above: [PaneItem] = []

        // 2. The night: one closed line, only while it holds something unread.
        if nightWaits { above.append(.night(night(leads: false))) }
        // 3. What cannot wait, above everything else of the day. Then a meeting that is on now or starts within ten
        // minutes, with Join, and directly above it what is owed at it: what must happen before a meeting stands
        // above that meeting.
        above += urgent.map { .row(urgentRow($0)) }
        // Listed once: what stands above its meeting is no row of Next, and none of what is behind its line.
        let moved = Set(parts.owed.values.joined().map(\.task.id))
        for line in lines.above {
            above += (parts.owed[line.id] ?? []).map { .row(nextRow($0).row) }
            above.append(.meeting(line))
        }
        // 4. What is happening, directly above the next thing to act on.
        if let happening { above.append(.happening(happening)) }

        // 5 and 6. Next, under its head with the door to every open task. "Plan the day" is its first row while
        // today's plan is not saved: planning is the next thing to do. It is none of the seven. Under its rows,
        // what opens in place.
        let plan = planRow(state: .next)
        let rows = things.map(nextRow)
        // Nothing needs the owner only where nothing stands above a meeting for it either.
        let quiet = rows.isEmpty && moved.isEmpty
        // And where the plan's row leads, planning does: Next then says only that it is still reading.
        let said = !day.read ? DayEngine.reading : plan == nil ? DayEngine.nothingNeedsYou : nil
        // What else has a reason to be in Next, behind one line under its rows, which counts what it lists. What
        // stands above its meeting was taken out before the rows were counted, so it is none of these either.
        let more = parts.more.isEmpty ? nil : NextMore(title: Words.counted(DayEngine.moreTitle, parts.more.count), rows: parts.more.map(nextRow))
        let nextPart = NextPresentation(
            // The door on its head says how many tasks are open in all, and opens their page.
            door: openTasksDoor, plan: plan, rows: rows, empty: quiet ? said : nil,
            // Under its rows, only what opens in place: the line that says Next holds more, and what looks done.
            // What is not with the owner and the suggested tasks are lists of their own, reached from the page of
            // every open task.
            lines: [looksDoneLine].compactMap { $0 }, more: more)

        // 7. Today, the day's last part: nothing stands between Next and it. On its head, the way back into the
        // plan once it is saved. First what yesterday left, while it is unanswered; then what is done today and
        // the meetings that ended, one closed line; then the timeline, which ends with the wrap. The priorities
        // are no thing of the day: the list of projects has the way to them.
        let yesterday = yesterdayRow(yesterdayLeft, state: .next)
        let timeline = clock(meetings: lines.clock, next: next, interrupted: !urgent.isEmpty)
        var today: [PaneItem] = []
        if let yesterday { today.append(.row(yesterday)) }
        if let earlier { today.append(.earlier(earlier)) }
        today += timeline

        // What the moment is, and what leads it, which a widget says first: what cannot wait, a meeting that is on or
        // about to start, a routine that is due, as a reminder says it, and else the first thing to act on in the
        // order drawn: the plan while it is not saved, the first of Next, what yesterday left.
        let going = lines.above.first { !$0.off }
        let soon = todaysRoutines.first { doneAt($0) == nil && $0.slot <= now.addingTimeInterval(DayEngine.routineWindow) && day.read }
        var lead: String?
        var ground = Ground.working
        if let first = urgent.first {
            lead = "row:urgent:" + first.id
            ground = .urgent
        } else if let going {
            lead = "meeting:" + going.id
            ground = .meeting
        } else {
            lead = (soon.map { row($0, state: .next) } ?? plan ?? rows.first?.row ?? yesterday).map { "row:" + $0.id }
            if closing, day.plan?.wrapSavedAt == nil {
                ground = .closing
            } else if soon != nil || yesterday != nil {
                ground = .waking
            } else if nightWaits || plan != nil {
                ground = .planning
            } else if day.plan?.wrapSavedAt != nil {
                ground = .closing
            }
        }

        let asked = day.exchanges.last { $0.subject == .day }
        let nothing = day.discovery.present.isEmpty && day.discovery.series.isEmpty
        // The task the field just made, where the day draws its row: in Next, or above the meeting it is owed at.
        let drawn = Set(rows.map(\.row.id)).union(moved.map { "task:" + $0 })
        return PanePresentation(
            bar: bar, above: nothing ? [] : above, next: nothing ? NextPresentation() : nextPart,
            today: TodayPart(door: nothing ? nil : planDoor, items: nothing ? timeline : today), ground: ground,
            // Named once its row is drawn, and only where the day holds it: the write reaches the records a moment
            // after the note of it, and a view scrolls when this changes.
            composer: ComposerPresentation(
                added: day.notes.added.last.map { "task:" + $0 }.flatMap { id in drawn.contains(id) ? id : nil }, chat: dayChat),
            answer: asked.map(answerCard), lead: lead,
            empty: nothing ? "Nothing to draw a day from yet. Add the tasks, routines and today packages to this repository." : nil,
            sends: sendLines)
    }

    /// What is owed at a meeting that stands above Next, of the tasks
    /// given (everything Next's rules hold, `nextParts`): by the id of the
    /// meeting's line each stands directly above, in the order given,
    /// which is Next's. A thing is owed at the earliest meeting still
    /// ahead whose dossier ties it to that meeting (`NextFacts.owed`),
    /// whatever rule it stands in Next under: someone waiting on it is as
    /// much a reason to do it before the meeting. Meetings that share
    /// time are lines tied to each other, so what is owed at any of them
    /// stands above the first of their lines and none parts the others.
    /// Empty where no meeting is that near, which is most of the day.
    func owed(of next: [NextEntry], at meetings: [MeetingRow]) -> [String: [NextEntry]] {
        guard !meetings.isEmpty, !next.isEmpty else { return [:] }
        let facts = nextFacts.owed
        // The line each meeting's things stand above: its own, or the first of the lines it is tied to.
        var heads: [String: String] = [:]
        var first: [String: String] = [:]
        for meeting in meetings {
            guard let tie = meeting.tie else {
                heads[meeting.id] = meeting.id
                continue
            }
            if first[tie.id] == nil { first[tie.id] = meeting.id }
            heads[meeting.id] = first[tie.id]
        }
        var out: [String: [NextEntry]] = [:]
        for entry in next {
            guard let meeting = facts[entry.task.id], let head = heads[meeting.id] else { continue }
            out[head, default: []].append(entry)
        }
        return out
    }

    /// Said in place of Next's rows when nothing is in it.
    static let nothingNeedsYou = "Nothing needs you now"

    /// Today's one quiet line while the day's meetings are not read yet,
    /// as a routine says "Reading…" until its logs are.
    static let readingCalendar = "Reading the calendar\u{2026}"
    static let calendarNote = "calendar"

    /// The day's conversation: one thread a day in the owner's time zone,
    /// named for the day.
    var dayChat: ChatDoor {
        let scope = MossSubject.day.scope(on: day.today)
        return ChatDoor(
            scope: scope, agent: TodayKinds.assistant, thread: day.threads[scope]?.thread, name: Words.longDate(now, calendar), sends: day.reachable)
    }

    /// Something flagged High that is on today and in Next, which the next
    /// meeting cuts short: the assistant says so and asks where it goes.
    /// Only in a free stretch whose next meeting is within half an hour
    /// and not yet about to start, never from inside a meeting, and at
    /// most two.
    /// - Returns: the cards and the id of the meeting they name; nil where
    ///   nothing is asked.
    func unfinished(of next: [NextEntry]) -> (cards: [UnfinishedCard], before: String)? {
        guard let stretch = stretches.first(where: { $0.phase == .now }), !stretch.near, let run = stretch.next,
            run.from.timeIntervalSince(now) <= 30 * 60, let meeting = run.meetings.first
        else { return nil }
        // What was moved into this stretch was placed here on purpose.
        let today = Set(todaysTasks.map(\.id))
        let late = next.map(\.task).filter { task in
            task.isOpen && today.contains(task.id) && orderFlag(task) == .high && (task.notBefore ?? .distantPast) < stretch.from
        }.prefix(2)
        guard !late.isEmpty else { return nil }
        let options = whenOptions.filter { $0.id != "today" }
        let cards = late.map { task -> UnfinishedCard in
            let selected = whenSelected(task)
            var rows = options.map { option in
                OptionRow(
                    id: option.id, name: option.name, line: option.line, selected: selected == option.id, command: .moveTo(task: task.id, option: option.id))
            }
            rows.append(
                OptionRow(
                    id: "today", name: "Leave it where it is", line: "It stays open where it is. The evening asks again.",
                    command: .moveTo(task: task.id, option: "today")))
            return UnfinishedCard(
                id: task.id,
                // A name and the owner's own note are written as they are: neither is lowered to fit the sentence.
                line: "\(Words.cap(task.name)) will not be finished before \(meeting.title) at \(clock(meeting.start)). Where does it go?",
                left: day.returns[task.path].map { "Left at \(clock($0.at)): \($0.text)" }, options: OptionList(.round, rows),
                project: chip(task.list))
        }
        return (cards, meeting.id)
    }
}
