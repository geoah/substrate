import Foundation
import SubstrateCore

// The plan: a page, and a draft until it is saved. What yesterday left,
// then everything on the table today, grouped by project. What the
// assistant suggests for today starts ticked; a message is never ticked in
// advance. A suggested task is not on it: those are answered on their own
// page, and the plan has a door to it.

extension DayEngine {
    /// The tasks yesterday left: due before today, still open, and not
    /// moved to today or later since. Each is answered on the plan page.
    var leftTasks: [TaskItem] {
        day.tasks.filter { task in
            guard task.isOpen, !hidden(task), let due = task.dueDay, due < day.today else { return false }
            return (task.notBefore ?? .distantPast) < day.startOfToday
        }
    }

    /// Everything that could be for today: every open task not hidden past
    /// today, but the ones yesterday left, which have their own section,
    /// and the steps of a task, which are planned with it.
    var candidates: [TaskItem] {
        let left = Set(leftTasks.map(\.id))
        return day.tasks.filter { $0.isOpen && !hidden($0) && !left.contains($0.id) && !isStep($0) }
    }

    /// A task put on today: moved to it, carried to it by yesterday's
    /// wrap, or added for it by the assistant when the owner asked
    /// (`notBefore` within today).
    func placedToday(_ task: TaskItem) -> Bool { task.notBefore.map(isToday) ?? false }

    /// Whether the assistant suggests a thing for today. What was put on
    /// today always is. Then, where the assistant prepared the day
    /// (`today/plan.picked` with no `savedAt`), that; else what is due,
    /// what is flagged High and what is urgent.
    func suggestedForToday(_ task: TaskItem) -> Bool {
        if placedToday(task) { return true }
        if let plan = day.plan, plan.savedAt == nil, plan.preparedAt != nil { return plan.picked.contains(task.path) }
        if task.urgent || task.shownFlag == .high { return true }
        if let due = task.dueDay, due <= day.today { return true }
        if let due = task.dueAt, due < day.startOfTomorrow { return true }
        return day.notes.added.contains(task.id)
    }

    /// Whether a thing is ticked on the plan page: the owner's draft, else
    /// what was saved and what was put on today since, else what the
    /// assistant suggests.
    func ticked(_ task: TaskItem) -> Bool {
        if let pick = day.drafts.plan?.picked[task.id] { return pick }
        if planSaved { return (day.plan?.picked.contains(task.path) ?? false) || placedToday(task) }
        return suggestedForToday(task)
    }

    /// Where a task yesterday left goes, as the draft has it.
    func leftChoice(_ task: TaskItem) -> String? { day.drafts.plan?.left[task.id] }

    /// What Save keeps for today: what is ticked, and what yesterday left
    /// that the owner chose to do today.
    var pickedForToday: [TaskItem] { candidates.filter(ticked) + leftTasks.filter { leftChoice($0) == "today" } }

    /// An option that puts a task on a later day, named with that day as
    /// a task's "When" names it: "Tomorrow, Fri 20 Nov", "Next week, Mon 23
    /// Nov". Next week is the day the close writes for it: the Monday
    /// after, or tomorrow where that is the same day.
    func dayNamed(_ option: (id: String, name: String, line: String)) -> String {
        switch option.id {
        case "tomorrow": "\(option.name), \(dated(day.startOfTomorrow))"
        case "nextweek": "\(option.name), \(dated(whenOptions.first { $0.id == "nextweek" }?.notBefore ?? day.startOfTomorrow))"
        default: option.name
        }
    }

    static let leftOptions: [(id: String, name: String, line: String)] = [
        ("today", "Today", "It goes into today's order."), ("tomorrow", "Tomorrow", "It leaves today and comes back tomorrow."),
        ("drop", DayEngine.wontDoWords, "Closed as not done."),
    ]

    /// What a task yesterday left says under its name: when it was due,
    /// as a real date, and why it matters where its record says. One of
    /// them is a fragment, as a row's line is ("Was due Fri 13 Nov"); the
    /// day and a reason together are two sentences.
    func leftWords(of task: TaskItem) -> String {
        guard let reason = task.reason else { return dueWords(task) ?? "" }
        return dueWords(task).map { Words.dot($0) + " " + reason } ?? Words.fragment(reason)
    }

    func leftItem(_ task: TaskItem) -> PlanPage.Left {
        let chosen = leftChoice(task)
        return PlanPage.Left(
            // When it was due, as a real date, and why it matters where its record says.
            id: task.id, title: task.name, line: leftWords(of: task),
            // Its line says when it was due: its chips are its project and its people.
            chips: Chips(project: chip(task.list), people: people(task)), stripe: stripe(task),
            options: OptionList(
                .round,
                DayEngine.leftOptions.map { option in
                    OptionRow(
                        id: option.id, name: dayNamed(option), line: option.line, selected: chosen == option.id,
                        command: .planLeft(task.id, option: option.id))
                }))
    }

    /// The flag an item of the plan shows: the owner's pick in the draft,
    /// else the one the assistant suggests on it (an open request, which
    /// starts selected above the Save), else its own.
    func planFlag(_ task: TaskItem) -> Flag? { day.drafts.plan?.flags[task.id] ?? flagSuggestion(task.path)?.flag ?? task.shownFlag }

    func planItem(_ task: TaskItem) -> PlanPage.Item {
        let own = day.drafts.plan?.flags[task.id]
        let flag = planFlag(task)
        let request = flagSuggestion(task.path)
        // Above the Save, the flag it has is the one selected until the owner picks another.
        let control = FlagControl(
            stripe: Stripe(flag, suggested: own == nil && request != nil), word: flag?.word ?? "No flag yet",
            options: flagOptions(selected: flag, suggested: request?.flag, reason: request?.reason) { .planFlag(task.id, $0) })
        return PlanPage.Item(
            id: task.id, title: task.name, why: why(task), ticked: ticked(task), suggested: !planSaved && suggestedForToday(task), flag: control)
    }

    var planPage: PlanPage {
        let all = candidates
        let priorityIDs = priorities.map(\.id)
        let otherIDs = Set(all.compactMap(\.list)).subtracting(priorityIDs)
        let others = day.lists.filter { otherIDs.contains($0.id) }
        func group(_ list: ListItem?) -> PlanPage.Group {
            let mine = all.filter { $0.list == list?.id }.sorted { (rank(planFlag($0)), $0.createdAt) < (rank(planFlag($1)), $1.createdAt) }
            let items = mine.map(planItem)
            let first = items.filter(\.suggested)
            let rest = items.filter { !$0.suggested }
            let count = items.filter(\.ticked).count
            let meetings = todaysMeetings.filter { $0.end > now }.filter { meeting in
                !Set(tasks(of: meeting).compactMap(\.list)).isDisjoint(with: [list?.id].compactMap { $0 })
            }
            let restTicked = rest.filter(\.ticked).count
            return PlanPage.Group(
                id: list?.id ?? "none", tile: list.map { tile($0) }, name: list.map(pathName) ?? "On no project",
                count: count > 0 ? "\(count) today" : first.isEmpty ? "nothing today" : "\(first.count) suggested", stripe: Stripe(list?.flag),
                opens: list.map { .project($0.id) },
                meetings: meetings.isEmpty ? nil : "Meetings today: \(Words.list(meetings.map { "\($0.title) at \(clock($0.start))" })).",
                items: first, moreTitle: rest.isEmpty ? nil : "Not suggested for today (\(rest.count))" + (restTicked > 0 ? ", \(restTicked) ticked" : ""),
                more: rest, empty: items.isEmpty ? "Nothing of yours to pick here." : nil)
        }
        var groups = priorities.map { group($0) } + others.map { group($0) }
        if all.contains(where: { $0.list == nil || day.list($0.list) == nil }) { groups.append(group(nil)) }

        let left = leftTasks
        let waiting = proposed.count
        let picked = pickedForToday
        let high = picked.filter { planFlag($0) == .high }.count
        let overlaps = overlaps.filter { ($0.meetings.map(\.end).max() ?? .distantPast) > now }
        let planOverlaps = overlaps.map { overlap in
            PlanPage.Overlap(
                id: overlap.id, name: name(overlap), text: text(overlap),
                options: options(overlap, selected: day.drafts.plan?.overlaps[overlap.id] ?? overlap.chosen) { .planOverlap(overlap.id, option: $0) })
        }
        let openOverlaps = overlaps.filter { (day.drafts.plan?.overlaps[$0.id] ?? $0.chosen) == nil }.count
        let sends = (day.plan?.sends ?? []).filter { $0.sentAt == nil }
        let sent = (day.plan?.sends ?? []).filter { $0.sentAt != nil }
        let sendRows = sends.map { send in
            OptionRow(
                id: send.id, name: "To \(send.toName ?? send.to.flatMap(day.person)?.short ?? "someone")",
                selected: day.drafts.plan?.sends[send.id] ?? false, quote: send.text, command: .planSend(send.id))
        }
        let going = sendRows.filter(\.selected).count
        let empty = priorities.filter { list in list.flag == .high && !picked.contains { $0.list == list.id } }
        // Saved, and nothing changed since: the bar says what the plan holds, and there is nothing to save.
        let unchanged = day.plan?.savedAt != nil && day.drafts.plan == nil
        // Where each thing yesterday left goes is part of what Save writes.
        let moved = left.filter { ["tomorrow", "drop"].contains(leftChoice($0) ?? "") }.count
        var bar =
            picked.isEmpty
            ? "Nothing is ticked for today." : "\(unchanged ? "\(picked.count)" : "Save \(picked.count)") for today, \(high) of them High."
        if !picked.isEmpty {
            // What goes out is said where something could: with no message to send, none is said not to go.
            if going > 0 {
                bar += " \(going) \(going == 1 ? "message goes" : "messages go")."
            } else if !sendRows.isEmpty {
                bar += " No message goes."
            }
            if openOverlaps > 0 { bar += " \(openOverlaps) \(openOverlaps == 1 ? "overlap is" : "overlaps are") left to choose later." }
        }
        if moved > 0 { bar += " \(Words.num(moved)) from yesterday \(moved == 1 ? "leaves" : "leave") today." }
        let asked = left.filter { leftChoice($0) == nil }.count
        return PlanPage(
            opening: shape, leftTitle: left.isEmpty ? nil : "Left from yesterday", left: left.map(leftItem),
            suggested: suggestedCount { "\($0 == 1 ? "waits" : "wait") for an answer, on a page of their own" },
            suggestedOpen: waiting == 0 ? nil : ButtonPresentation("Open the suggested tasks", role: .secondary, opens: .suggested),
            groups: groups, overlapsTitle: planOverlaps.isEmpty ? nil : "The \(Words.low(Words.things(planOverlaps.count, "overlap")))",
            overlaps: planOverlaps, sendsTitle: sendRows.isEmpty ? nil : "What Moss may send when you save",
            sendsHint: sendRows.isEmpty ? nil : "Moss sends only what you tick. Nothing is ticked for you.", sends: OptionList(.square, sendRows),
            sent: sent.map { "To \($0.toName ?? "someone"). Sent at \(clock($0.sentAt ?? now))." },
            note: picked.isEmpty || empty.isEmpty ? nil : empty.map { "\($0.name) is flagged High and has nothing ticked for today." }.joined(separator: " "),
            barLine: bar + (asked > 0 ? " \(Words.num(asked)) from yesterday \(asked == 1 ? "has" : "have") no answer yet." : ""),
            save: ButtonPresentation(
                "Save the plan", role: .primary, wide: true, enabled: (!picked.isEmpty || moved > 0) && !unchanged, command: .planSave),
            reset: day.drafts.plan == nil ? nil : ButtonPresentation("Reset", role: .quiet, command: .planReset),
            saved: planSavedLine,
            empty: all.isEmpty && left.isEmpty ? "Nothing is on the table today." : nil)
    }

    /// "Plan saved at 08:44, thirteen tasks.": said on the plan's page once
    /// the plan is saved. It says when, and how much the plan was saved
    /// with, which the plan's row in the day said until that row gave way
    /// to the door on Today's head; the bar under it says what is still
    /// open of it. Nil until the plan is saved.
    var planSavedLine: String? {
        guard let saved = day.plan?.savedAt else { return nil }
        let count = day.plan?.picked.count ?? 0
        return "Plan saved at \(clock(saved)), \(count == 0 ? "no task" : Words.low(Words.things(count, "task")))."
    }

    /// "one left from yesterday", for the plan's row in the day, whose
    /// line is a fragment: its parts are joined by commas and it ends
    /// with no stop.
    var leftLine: String? {
        let left = leftTasks.count
        return left == 0 ? nil : "\(Words.low(Words.num(left))) left from yesterday"
    }

    /// "Plan the day", in the day before the plan is saved: Next's first
    /// row, which opens the plan's page. It says what there is to plan
    /// under its name: the overlaps still to choose, and what yesterday
    /// left. Nil once the plan is saved, when the way back is the door on
    /// Today's head (`planDoor`), and where there is nothing to plan.
    func planRow(state: Row.State) -> Row? {
        guard !planSaved, !candidates.isEmpty || !overlaps.isEmpty || !leftTasks.isEmpty else { return nil }
        let open = overlaps.filter { $0.chosen == nil }.count
        let parts = ["What is for today and how much each matters", open > 0 ? "\(Words.low(Words.things(open, "overlap"))) to choose" : nil, leftLine]
        return Row(
            id: "plan", glyph: .plan, title: "Plan the day", line: parts.compactMap { $0 }.joined(separator: ", "), state: state, trailing: .page(.plan),
            body: .plan(
                PageRowCard(
                    line: "It opens as a page, and nothing changes until you save.",
                    open: ButtonPresentation("Open the plan", role: .primary, wide: true, opens: .plan))))
    }

    /// "Plan", the door on Today's head once today's plan is saved: the
    /// way back into the plan. It opens the plan's page, which says when
    /// the plan was saved and what it holds, so the plan can be changed.
    /// Nil until the plan is saved: "Plan the day" leads Next until then,
    /// since planning comes before working.
    var planDoor: ButtonPresentation? {
        guard planSaved else { return nil }
        return ButtonPresentation(DayEngine.planDoorTitle, role: .quiet, opens: .plan, said: DayEngine.planDoorSaid)
    }

    /// The door's word: the part's name already says whose plan it is.
    static let planDoorTitle = "Plan"
    /// What a screen reader is told in its place, which is heard without
    /// the head beside it: the name of the page it opens.
    static let planDoorSaid = "Today's plan"

    // MARK: The end of the day

    /// What carries over: today's tasks still open.
    var carrying: [TaskItem] { todaysTasks.filter { !$0.urgent } }

    static let carryOptions: [(id: String, name: String, line: String)] = [
        ("tomorrow", "Tomorrow", "It carries to tomorrow."), ("nextweek", "Next week", "It leaves this week and comes back on Monday."),
        ("drop", DayEngine.wontDoWords, "Closed as not done."),
    ]

    var wrapCard: WrapCard {
        let doneToday = day.tasks.filter { $0.status == .done && ($0.completedAt.map(isToday) ?? false) }
        // What was finished in the order it was finished, then what is flagged High and still open.
        let high =
            doneToday.filter { $0.flag == .high }.sorted { ($0.completedAt ?? .distantPast, $0.id) < ($1.completedAt ?? .distantPast, $1.id) }
            + carrying.filter { $0.shownFlag == .high }
        let finished = finishedToday.count
        let saved = day.plan?.wrapSavedAt
        let carry = carrying.map { task -> WrapCard.Carry in
            let pick = day.drafts.carry[task.id] ?? day.notes.carried[task.id] ?? "tomorrow"
            return WrapCard.Carry(
                id: task.id, title: task.name, why: why(task) ?? "It was not done today",
                options: OptionList(
                    .round,
                    DayEngine.carryOptions.map { option in
                        OptionRow(
                            id: option.id, name: dayNamed(option), line: option.line, selected: pick == option.id, suggested: option.id == "tomorrow",
                            command: .carry(task: task.id, option: option.id))
                    }))
        }
        // The suggested tasks are answered on their own page, which the page of every open task has the way to
        // and counts them on: the wrap lists none of them and says no count of them.
        let first = day.tasks.filter {
            $0.isOpen
                && ($0.dueDay == day.today.adding(days: 1, in: calendar)
                    || ($0.notBefore.map { $0 >= day.startOfTomorrow && $0 < day.startOfTomorrow.addingTimeInterval(86400) } ?? false))
        }
        let meetingsTomorrow = day.meetings.filter { $0.start >= day.startOfTomorrow && $0.start < day.startOfTomorrow.addingTimeInterval(86400) }.sorted {
            $0.start < $1.start
        }
        var tomorrow: [String] = []
        if let meeting = meetingsTomorrow.first { tomorrow.append("\(meeting.title) at \(clock(meeting.start))") }
        tomorrow += first.prefix(3).map(\.name)
        var card = WrapCard(
            done: high.map { task in
                WrapCard.Done(
                    id: task.id, title: task.name, time: task.completedAt.map(clock) ?? "open", done: task.status == .done, stripe: Stripe(task.shownFlag))
            },
            // One line for every task done today, by its count: each is a row of "Earlier today", which lists them.
            others: finished == 0 ? nil : "\(finished) \(finished == 1 ? "task" : "tasks") done today",
            suggested: day.notes.suggestedSavedAt == nil ? nil : savedLine(day.notes.suggestedSaved),
            carry: carry,
            tomorrow: tomorrow.isEmpty ? nil : "First tomorrow: \(Words.list(tomorrow)).",
            save: SaveRow(
                button: saved == nil || !day.drafts.carry.isEmpty
                    ? ButtonPresentation(
                        carry.isEmpty ? "Close the day" : "Save and close the day", role: .primary, wide: true, command: .saveWrap)
                    : nil,
                saved: saved.map { "Day closed at \(clock($0))." }))
        // What was sent from Today in the owner's name today, each with how it was approved and how it stands.
        card.sent = sentToday
        return card
    }

    /// How the day stands as it closes: what carries over. What is done
    /// is counted once on the screen, by "Earlier today".
    var wrapLine: String {
        let carry = carrying.count
        return carry > 0 ? "\(Words.num(carry)) \(carry == 1 ? "thing carries" : "things carry") over" : "Nothing carries over"
    }

    /// - Parameter closing: the day is closing, so the row says how it stands.
    func wrapRow(state: Row.State, closing: Bool = false) -> Row? {
        guard day.plan?.wrapSavedAt == nil else { return nil }
        return Row(
            id: "wrap", glyph: .night, title: "Close the day",
            line: closing ? wrapLine : "What got done, what carries over, and what is first tomorrow", state: state, body: .wrap(wrapCard))
    }
}
