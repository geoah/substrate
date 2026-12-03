import Foundation
import SubstrateCore
import TodayGlance

/// The widgets' presenter: the day as a widget draws it at an instant, made
/// from the pane the engine makes at that instant and never worked out a
/// second time, and the timeline of such days ahead, so a widget stays
/// right while the app is not running.
///
/// A routine is its group and a count here, as in a reminder: the names and
/// doses of what is in it are shown inside the app only.
public enum GlancePresenter {
    /// The most instants a timeline is made at. Each is a whole pane, which
    /// takes the engine about twelve milliseconds on a day of eighteen
    /// meetings, so this many is about a third of a second, off the main
    /// actor. It reaches the evening from the morning of such a day, and
    /// the end of tomorrow on a quiet one.
    public static let limit = 24

    // MARK: A day

    public static func day(_ state: TodayApp.State, now: Date, calendar: Calendar) -> GlanceDay {
        day(DayEngine(TodayPresenter.day(state, now: now, calendar: calendar)))
    }

    static func day(_ engine: DayEngine) -> GlanceDay {
        let pane = engine.pane
        var out = GlanceDay(at: engine.now, date: pane.bar.date, dateShort: pane.bar.dateShort)
        if let empty = pane.empty {
            out.message = empty
            return out
        }
        var done = 0
        var open: [GlanceItem] = []
        /// The tasks those rows are of, by id.
        var shown: Set<String> = []
        var meetings: [GlanceMeeting] = []

        func take(_ row: Row, leads: Bool) {
            // What is done is no thing ahead. The plan's row is one only while the plan is not saved: saved, the
            // way back into it is a door on Today's head, and no row.
            guard row.state != .done else { return }
            let item = item(row, engine)
            if leads { out.now = item } else { out.upcoming.append(item) }
            for prefix in ["task:", "urgent:"] where row.id.hasPrefix(prefix) {
                open.append(item)
                shown.insert(String(row.id.dropFirst(prefix.count)))
            }
        }

        // The day in the one order it is drawn in: what stands above the named parts, Updates, Next's rows, Today.
        for item in pane.items {
            let leads = item.id == pane.lead
            switch item {
            case let .earlier(earlier):
                // A suggestion ticked "Already done" from its row is a row of what is done, and was never a task
                // of the owner's: it is counted on neither side.
                let never = engine.day.notes.suggestedTicked ?? []
                done = earlier.rows.filter { $0.id.hasPrefix("task:") && !never.contains(String($0.id.dropFirst("task:".count))) }.count
            case let .row(row):
                take(row, leads: leads)
            case let .meeting(row):
                guard let meeting = engine.day.meeting(row.id) else { continue }
                let glance = self.meeting(row, meeting)
                meetings.append(glance)
                guard !row.off else { continue }
                if leads {
                    out.now = self.item(row, meeting)
                } else {
                    if out.next == nil, !row.live { out.next = glance }
                    out.upcoming.append(self.item(row, meeting))
                }
            // A row of updates, what the assistant asks, the lines that stand for more, what is still being read
            // and the line that says now are the app's to say: none is a thing of the day's order, and a widget
            // says the time itself.
            case .update, .unfinished, .line, .note, .now:
                continue
            }
        }
        // With nothing to act on, a widget says what Next says in its rows' place.
        if out.now == nil, out.quiet == nil { out.quiet = pane.next.empty }
        if out.now != nil { out.quiet = nil }
        // In the Meetings widget they stand in order of their start, wherever the day draws each.
        meetings.sort { ($0.start, $0.id) < ($1.start, $1.id) }
        let going = meetings.filter { !$0.off }.count
        // How the day stands is counted over every task of today, and not over the seven of them Next draws at
        // most: "3 tasks left" is true of the day. The Tasks widget's rows are Next's, and where they are more
        // than today's tasks they are what is counted: the widget lists no task it does not count.
        let ahead = engine.tasksAhead(with: shown)
        out.left = left(tasks: ahead, meetings: going)
        out.tasks = GlanceTasks(standing: done + ahead > 0 ? "\(done) of \(done + ahead) tasks done" : nil, items: open)
        // Tasks are left today and Next draws none of them (each waits for its time, or for someone): the Tasks
        // widget, which has no row to draw, does not say that none is left.
        if open.isEmpty, ahead > 0 { out.tasks.empty = noTaskNow(ahead) }
        out.meetings = GlanceMeetings(
            standing: left(tasks: 0, meetings: going), items: meetings,
            empty: engine.todaysMeetings.isEmpty ? "No meetings today." : "No more meetings today.")
        return out
    }

    /// A row of the day as one line. A routine says what a reminder says,
    /// and what was not logged yesterday says no more than that.
    static func item(_ row: Row, _ engine: DayEngine) -> GlanceItem {
        var title = row.title
        // A widget draws no time column: a routine with nothing else to say says when it is due, as it did.
        var line = row.lineWithTime
        var route: TodayRoute?
        // A row of the day is two lines: its project is its card's.
        var project = row.chips.project
        switch row.body {
        case .routine:
            if let routine = engine.todaysRoutines.first(where: { $0.id == row.id }) {
                title = engine.outsideTitle(routine)
                if routine.isDose, routine.occurrences.count < 2 { line = "1 item" }
            }
        case .yesterday:
            line = nil
        case let .urgent(card):
            line = line ?? card.text
            route = .task(card.id)
        case let .task(card):
            route = .task(card.id)
            project = project ?? card.chips.project
        case let .heard(suggested):
            route = .task(suggested.id)
            project = project ?? suggested.chips.project
        // A session's row opens the day: its own page is at its host.
        case .plan, .wrap, .session:
            break
        }
        if case let .page(page) = row.trailing { route = page }
        // Not yet read, it says so and names nothing it holds.
        if row.trailing == .waits { line = row.line }
        return GlanceItem(
            id: "row:" + row.id, glyph: GlanceGlyph(rawValue: row.glyph.rawValue) ?? .task, title: title, line: line,
            flag: row.stripe.flag.flatMap { GlanceFlag(rawValue: $0.rawValue) }, suggested: row.stripe.suggested, project: project?.name,
            link: TodayLinks.link(route))
    }

    /// A meeting as a thing of the day: its start and its end, "now" while
    /// it is on, and the count to its start where it is the next fixed
    /// point within the hour.
    static func item(_ row: MeetingRow, _ meeting: Meeting) -> GlanceItem {
        GlanceItem(
            id: "meeting:" + row.id, glyph: .meeting, title: row.title, line: row.live ? GlanceWords.now : nil, time: row.start, until: row.end,
            count: !row.live && row.until != nil ? meeting.start : nil, link: TodayLinks.link(.meeting(row.id)))
    }

    static func meeting(_ row: MeetingRow, _ meeting: Meeting) -> GlanceMeeting {
        let live = row.live && !row.off
        // The first, the last, and what stands between them of the lines that wait for one choice.
        let pair: GlanceMeeting.Pair? = row.tie.flatMap { $0.toChoose ? (!$0.second ? .first : $0.last ? .second : .middle) : nil }
        return GlanceMeeting(
            id: row.id, time: row.start, until: row.end, title: row.title, start: meeting.start, end: meeting.end,
            // The first of the lines asks: where a widget has room for one of them, it is the one it draws. Of two
            // it is one or the other; of a chain it may be more than one.
            note: live ? GlanceWords.now : pair == .first ? ((row.tie?.others.count ?? 1) > 1 ? "Choose" : "Choose one") : nil, live: live,
            off: row.off, pair: pair,
            counts: !row.off && row.until != nil, link: TodayLinks.link(.meeting(row.id)))
    }

    /// What the Tasks widget says in place of its rows where tasks are
    /// left today and Next holds none of them: "2 tasks are left today.
    /// None is in Next." It says what is known, and not why: one may
    /// wait for its time, one for someone, one may look done.
    static func noTaskNow(_ ahead: Int) -> String {
        ahead == 1 ? "1 task is left today. It is not in Next." : "\(ahead) tasks are left today. None is in Next."
    }

    /// "3 tasks and 2 meetings left".
    static func left(tasks: Int, meetings: Int) -> String? {
        var parts: [String] = []
        if tasks > 0 { parts.append("\(tasks) \(tasks == 1 ? "task" : "tasks")") }
        if meetings > 0 { parts.append("\(meetings) \(meetings == 1 ? "meeting" : "meetings")") }
        return parts.isEmpty ? nil : parts.joined(separator: " and ") + " left"
    }

    // MARK: The timeline

    /// The days from `now` on: one at `now`, then one at each turn of the
    /// day (`DayEngine.turns`) that changes what a widget draws, up to
    /// `limit` instants or the end of tomorrow. The instant the count to
    /// the next fixed point starts to be said needs no pane of its own: it
    /// is the day before it with the count on.
    /// - Parameter stop: asked between instants; true ends the timeline
    ///   where it stands, for work that was cancelled.
    public static func timeline(
        _ state: TodayApp.State, now: Date, calendar: Calendar, limit: Int = limit, stop: () -> Bool = { false }
    ) -> GlanceTimeline {
        let today = calendar.startOfDay(for: now)
        let horizon = calendar.date(byAdding: .day, value: 2, to: today) ?? today.addingTimeInterval(2 * 86400)
        var entries: [GlanceDay] = []
        var instant = now
        var until = horizon
        var made = 0
        var records = TodayPresenter.day(state, now: now, calendar: calendar)
        while true {
            // The records are read into a day once for each day the timeline reaches, and the instant moved within it.
            if CivilDay(instant, in: calendar) == records.today {
                records.now = instant
            } else {
                records = TodayPresenter.day(state, now: instant, calendar: calendar)
            }
            let engine = DayEngine(records)
            let glance = day(engine)
            made += 1
            if entries.last.map({ !$0.says(sameAs: glance) }) ?? true { entries.append(glance) }
            guard let turn = engine.turns.first, turn < horizon else { break }
            if let counting = counting(glance, engine, before: turn) { entries.append(counting) }
            if made >= limit || stop() {
                until = turn
                break
            }
            instant = turn
        }
        return GlanceTimeline(writtenAt: now, entries: entries, until: until)
    }

    /// The day with the count to the next fixed point on, from the instant
    /// the pane starts to say it, where that comes before the next turn.
    static func counting(_ glance: GlanceDay, _ engine: DayEngine, before turn: Date) -> GlanceDay? {
        guard let next = engine.nextMeeting else { return nil }
        let from = next.start.addingTimeInterval(-DayEngine.countWindow)
        guard from > engine.now, from < turn else { return nil }
        var out = glance
        out.at = from
        if out.now?.id == "meeting:" + next.id { out.now?.count = next.start }
        if let index = out.upcoming.firstIndex(where: { $0.id == "meeting:" + next.id }) { out.upcoming[index].count = next.start }
        if out.next?.id == next.id { out.next?.counts = true }
        if let index = out.meetings.items.firstIndex(where: { $0.id == next.id }) { out.meetings.items[index].counts = true }
        return out
    }
}
