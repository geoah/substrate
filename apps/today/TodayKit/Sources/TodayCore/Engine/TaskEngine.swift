import Foundation
import SubstrateCore

// A task in the day, something urgent, "When", and the assistant's box.

extension DayEngine {
    // MARK: When

    struct WhenOption: Equatable {
        var id: String
        var name: String
        var line: String
        /// What it writes to `notBefore`; nil clears it.
        var notBefore: Date?
    }

    /// Where a task can go: today, the real gaps between today's
    /// meetings, tonight, and the days after as real dates ("Tomorrow, Fri
    /// 20 Nov", "Mon 23 Nov"). No option says how long anything takes, and
    /// none names a day without its date.
    var whenOptions: [WhenOption] {
        // Today puts it in today's order, whatever put it elsewhere.
        var out = [WhenOption(id: "today", name: "Today", line: "It is in today's order.", notBefore: day.startOfToday)]
        let later = stretches.filter { $0.phase == .later }
        for stretch in later {
            if stretch.next == nil {
                out.append(
                    WhenOption(
                        id: "tonight", name: "Tonight, after \(clock(stretch.from))", line: "It moves to after the last meeting.",
                        notBefore: stretch.from))
            } else {
                out.append(
                    WhenOption(
                        id: "gap:" + Occurrence.stamp(stretch.from), name: "The \(clock(stretch.from)) gap",
                        line: "It moves to the gap at \(clock(stretch.from)).", notBefore: stretch.from))
            }
        }
        if later.isEmpty, let evening = calendar.date(bySettingHour: 20, minute: 0, second: 0, of: now), evening > now {
            out.append(WhenOption(id: "tonight", name: "Tonight, 20:00", line: "It leaves the order until 20:00.", notBefore: evening))
        }
        func date(_ at: Date) -> String { Words.date(at, now: now, calendar) }
        out.append(
            WhenOption(
                id: "tomorrow", name: "Tomorrow, \(date(day.startOfTomorrow))", line: "It is in tomorrow's order.", notBefore: day.startOfTomorrow))
        let weekday = calendar.component(.weekday, from: now)  // 1 is Sunday
        if (2 ... 4).contains(weekday), let friday = calendar.date(byAdding: .day, value: 6 - weekday, to: day.startOfToday) {
            out.append(WhenOption(id: "friday", name: date(friday), line: "It comes back that day.", notBefore: friday))
        }
        let toMonday = (9 - weekday) % 7 == 0 ? 7 : (9 - weekday) % 7
        if let monday = calendar.date(byAdding: .day, value: toMonday, to: day.startOfToday), toMonday > 1 {
            out.append(WhenOption(id: "nextweek", name: date(monday), line: "It comes back that day.", notBefore: monday))
        }
        return out
    }

    /// The option a task stands at: where it was moved to, else today for
    /// one that is on today. A task that is on no day stands at none.
    func whenSelected(_ task: TaskItem) -> String? {
        if let moved = task.notBefore, moved > now { return whenOptions.first { $0.notBefore == moved }?.id ?? "other" }
        return todaysTasks.contains { $0.id == task.id } ? "today" : nil
    }

    /// What moving a task there does, as its option says it. A suggestion
    /// put on today is the owner's task from then on; one put off is out
    /// of sight until its day and is still a suggestion when it is back.
    private func whenLine(_ option: WhenOption, for task: TaskItem) -> String {
        guard task.isProposed else { return option.line }
        return option.id == "today" ? "It becomes a task for today." : "It is suggested again then."
    }

    func whenDoor(_ task: TaskItem) -> Door {
        let selected = whenSelected(task)
        var rows = whenOptions.map { option in
            OptionRow(
                id: option.id, name: option.name, line: whenLine(option, for: task), selected: option.id == selected,
                command: .setWhen(task: task.id, option: option.id))
        }
        if selected == "other", let moved = task.notBefore {
            rows.append(
                OptionRow(
                    id: "other", name: Words.cap(dateTime(moved)), line: "It is hidden until then.", selected: true,
                    command: .setWhen(task: task.id, option: "other")))
        }
        // With nothing chosen the line says so: when it is due is the task's own line, and is not said again here.
        return Door(
            id: "when", label: "When", value: rows.first { $0.selected }?.name ?? "No day yet", options: OptionList(.round, rows),
            notes: task.deferrals >= 3 ? ["Put off \(Words.low(Words.num(task.deferrals))) times."] : [])
    }

    // MARK: A task's doors

    func flagDoor(_ task: TaskItem) -> Door {
        let control = flagControl(task)
        var pills: [Pill] = []
        var value = control.word
        if task.urgent {
            pills.append(.urgent)
            // Inside the sentence: "an automation", "the API", "you, in another app", and Moss by its name.
            value = "Set by \(task.setBy == .assistant ? setter(task) : Words.low(setter(task)))"
        } else if control.stripe.suggested {
            pills.append(.suggested)
        }
        return Door(
            id: "flag", label: "Flag", value: value, stripe: task.urgent ? nil : control.stripe, pills: pills, options: control.options, notes: control.notes)
    }

    /// The project door: available on every open task, and on a suggested
    /// one, so the owner can link or reassign a project directly from the
    /// task detail panel.
    func projectDoor(_ task: TaskItem) -> Door? {
        guard task.isOpen || task.isProposed else { return nil }
        let suggestion = listSuggestion(task.path)
        let lists = projects.roots.flatMap { projects.branch($0).map(\.id) }.compactMap(day.list)
        guard !lists.isEmpty else { return nil }
        let rows = lists.map { list in
            OptionRow(
                id: list.id, name: pathName(list), line: task.list == list.id ? "This task is on it." : nil, selected: task.list == list.id,
                suggested: task.list == nil && suggestion?.list == list.id, reason: suggestion?.list == list.id ? suggestion?.reason : nil,
                icon: .tile(tile(list)), command: .setProject(task: task.id, project: list.id))
        }
        let current = day.list(task.list)
        let suggested = current == nil ? day.list(suggestion?.list) : nil
        return Door(
            id: "project", label: "Project", value: (current ?? suggested).map(pathName) ?? "None yet",
            icon: (current ?? suggested).map { .tile(tile($0, suggested: current == nil)) }, pills: suggested == nil ? [] : [.suggested],
            options: OptionList(.round, rows))
    }

    // MARK: The assistant's box

    /// - Parameters:
    ///   - label: how the thing is named after "about": a project's, a
    ///     person's or a meeting's own name, "this task" for a task.
    ///   - name: what the thing's conversation is called in the chat list:
    ///     its own name, a task's title.
    func mossBox(_ subject: MossSubject, about label: String, named name: String, asks: [String]) -> MossBox {
        let scope = subject.scope(on: day.today)
        // One line that opens the thing's conversation: a thing with a name of its own is asked about by it.
        let line =
            switch subject {
            case .task: TaskInlineContext.mossThreadTitle
            case .project: "Ask Moss about this project"
            case .meeting: "Ask Moss about this meeting"
            case .person: "Ask Moss about \(label)"
            case .update: "Ask Moss about this update"
            case .day: "Ask Moss"
            }
        return MossBox(
            subject: subject, title: line,
            asks: day.reachable ? asks.map { ButtonPresentation($0, glyph: .moss, role: .secondary, command: .ask(subject, $0)) } : [],
            exchanges: day.exchanges.filter { $0.subject == subject && $0.actionTitle.isEmpty }.map(answerCard), placeholder: "Ask or tell Moss about \(label)",
            unreachable: day.reachable ? nil : "Moss cannot be reached right now.",
            chat: ChatDoor(
                scope: scope, agent: TodayKinds.assistant, thread: day.threads[scope]?.thread, name: name, sends: day.reachable,
                about: Assistant.context(subject, day: day), lead: Assistant.lead(subject, day: day)))
    }

    func answerCard(_ exchange: Exchange) -> AnswerCard {
        let button: ButtonPresentation? =
            switch exchange.state {
            case .waiting, .writing: ButtonPresentation("Stop", role: .quiet, command: .stopAnswer)
            case .done, .failed: ButtonPresentation("Close", role: .quiet, command: .closeAnswer(exchange.id))
            }
        // Words about the day that could not be sent are kept as a task
        // where the owner says so: the field is where a task is added too.
        let keep: ButtonPresentation? =
            exchange.state == .failed && exchange.subject == .day
            ? ButtonPresentation("Add as a task", role: .secondary, command: .addUnanswered(exchange.id)) : nil
        return AnswerCard(
            id: exchange.id, heading: exchange.question.hasSuffix("?") ? "You asked Moss" : "You said to Moss", question: exchange.question,
            text: exchange.text, state: exchange.state, button: button, keep: keep)
    }

    // MARK: A task, open

    /// Who set urgent, as the start of a sentence.
    func setter(_ task: TaskItem) -> String {
        switch task.setBy {
        case .assistant: "Moss"
        case .automation: "An automation"
        case .api: "The API"
        case .owner: "You, in another app"
        }
    }

    /// - Parameter reasonSaid: the line above the block already says why the
    ///   assistant thinks it can wait, so its option does not say it again.
    func markedBlock(_ task: TaskItem, reasonSaid: Bool = false) -> MarkedBlock {
        let unchecked = task.heldAt == nil && task.checkedAt == nil
        let chosen = day.notes.urgentLeft[task.id]
        var rows = [
            OptionRow(
                id: "takeNow", name: "Take it now",
                line: "It becomes what cannot wait, and stands above everything else of the day.",
                command: .urgent(task: task.id, .takeNow)),
            OptionRow(
                id: "leave", name: "Leave it here", line: "It stays in Updates with the urgent pill.",
                selected: chosen != nil, suggested: !unchecked && day.reachable, reason: unchecked || reasonSaid ? nil : task.heldReason,
                command: .urgent(task: task.id, .leave)),
        ]
        rows.append(
            OptionRow(
                id: "notUrgent", name: "Not urgent",
                line: "The urgent pill comes off" + (task.was.map { " and it is flagged \($0.word) again" } ?? "") + ".",
                command: .urgent(task: task.id, .notUrgent)))
        return MarkedBlock(
            id: task.id, by: "\(setter(task)) marked it urgent at \(clock(task.updatedAt)).", options: OptionList(.round, rows),
            chosen: chosen.map { "Chosen at \(clock($0))." })
    }

    func taskChips(_ task: TaskItem, withProject: Bool = true) -> Chips {
        var pills: [Pill] = []
        if task.urgent, task.isOpen {
            pills.append(.urgent)
            pills.append(Pill(.neutral, setter(task)))
        }
        // A late task says so, with its real day, in the words every line says it in: "Was due Tue 1 Dec".
        if let due = task.dueDay, due < day.today, task.isOpen, let late = dueWords(task) { pills.append(Pill(.caution, late)) }
        if let moved = task.notBefore, moved > now, isToday(moved) { pills.append(Pill(.neutral, "Moved: \(clock(moved))")) }
        var project = withProject ? chip(task.list) : nil
        if project == nil, withProject, let suggested = listSuggestion(task.path)?.list {
            project = chip(suggested, suggested: true)
            if project != nil { pills.append(.suggested) }
        }
        return Chips(project: project, people: people(task), pills: pills)
    }

    /// Why a task matters now, where a record says so: its reason, when it
    /// was typed, when it is due, each in the words every line says it in
    /// (`addedWords`, `dueWords`).
    func reason(_ task: TaskItem) -> String? {
        // A row's line is a fragment: one sentence of the record's is said without its stop.
        if let reason = task.reason { return Words.fragment(reason) }
        if addedToday(task) { return addedWords(task) }
        return dueWords(task)
    }

    /// A task's one line in a row: why it matters now, else the opening
    /// words of its description.
    func why(_ task: TaskItem) -> String? { reason(task) ?? opening(task).map(Words.fragment) }

    /// A task's line where it has no reason to give: the opening words of
    /// its description.
    func opening(_ task: TaskItem) -> String? {
        reason(task) == nil ? task.details.map { Words.excerpt(Words.plain($0), limit: Words.lineExcerptLimit) } : nil
    }

    /// A task's description as an open task shows it: all of it, as
    /// Markdown, with a chat's ids said as names (`Words.named`).
    func details(_ task: TaskItem) -> String? {
        task.details.map(Words.prose).map(Words.named).flatMap { $0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? nil : $0 }
    }

    /// A task, open. It holds all of its description.
    func taskCard(_ task: TaskItem) -> TaskCard {
        var doors: [Door] = []
        // A suggested task has the same ones: changing its flag or its project makes it the owner's.
        if task.isOpen || task.isProposed {
            doors.append(flagDoor(task))
            if let project = projectDoor(task) { doors.append(project) }
            doors.append(whenDoor(task))
        }
        let left = day.returns[task.path].map { TaskCard.Left(heading: "Where you left it, \(clock($0.at))", text: $0.text) }
        let held = urgentState(task) == .held || urgentState(task) == .unchecked(interrupts: false)
        var card = TaskCard(
            id: task.id, chips: taskChips(task), details: details(task), left: left,
            deferred: task.deferrals >= 3 ? "Put off \(Words.low(Words.num(task.deferrals))) times." : nil,
            markedTitle: held ? "Marked urgent, and waiting" : nil, marked: held ? markedBlock(task) : nil, doors: doors,
            said: task.status == .done ? Words.dot(finishedWords(task)) : nil,
            moss: mossBox(.task(task.id), about: "this task", named: task.name, asks: ["Break it into steps", "Who else could take this?"]))
        card.links = day.links(for: task.origin)
        card.steps = stepList(task)
        let enriched = taskEnrichment(task, moss: card.moss)
        card.originKind = enriched.originKind
        card.related = enriched.related
        card.provenance = provenanceChips(for: task)
        card.actions = enriched.actions
        card.closure = closureProposal(for: task)
        card.prep = prepCard(for: task)
        card.scheduledActions = scheduledActions(for: task, onlyScheduled: true)
        // Where it starts (proposal 111). A suggestion's are its own item's: its card is not what its row draws.
        if !task.isProposed { start(&card, task) }
        return card
    }

    /// Chief of Staff preparation brief card and pull-first request CTA (`mneme.rxtx.dev/assistant/prep`).
    func prepCard(for task: TaskItem) -> TaskCard.PrepCard? {
        let hasAddon = !(day.discovery.prepBriefKind ?? "").isEmpty
        guard let brief = day.preps[task.path] else {
            guard hasAddon, task.isOpen || task.isProposed else { return nil }
            return TaskCard.PrepCard(taskID: task.id, state: .none)
        }

        let activeRun = day.prepRuns[task.id]
        let state: TaskCard.PrepCard.State
        var countdownUntil: Date?
        var pendingActionID: String?
        var error = brief.error

        if let activeRun {
            switch activeRun.phase {
            case let .counting(until):
                state = .countdown
                countdownUntil = until
                pendingActionID = activeRun.actionID
            case .executing:
                state = .executing
                pendingActionID = activeRun.actionID
            case let .failed(words):
                state = .failed
                error = words
                pendingActionID = activeRun.actionID
            }
        } else {
            switch brief.status {
            case .requested: state = .requested
            case .ready: state = .ready
            case .approved: state = .approved
            case .dismissed: state = .dismissed
            case .failed: state = .failed
            }
        }

        var sourceLinks: [SourceLink] = []
        var seenURLs = Set<String>()
        for path in brief.sources {
            for link in day.links(for: path) where seenURLs.insert(link.url).inserted {
                sourceLinks.append(link)
            }
        }

        let actionCards: [TaskCard.PrepActionCard] = brief.actions.map { action in
            let descriptor = day.discovery.actionFunctions?[action.callable]
            let supported = descriptor != nil
            let unsupportedReason = supported ? nil : "Function \(action.callable) is not installed in this repository."
            let effect = descriptor?.effect ?? "none"
            let approval = descriptor?.approval ?? "none"
            let requiresCountdown = descriptor?.requiresCountdown ?? false

            var effectivePayload = action.payload
            if let edits = activeRun?.edits[action.id] {
                for (key, val) in edits { effectivePayload[key] = val }
            }

            let fields = Self.prepFields(for: action, payload: effectivePayload, descriptor: descriptor)
            let targetLabel = Self.prepTargetLabel(callable: action.callable, payload: effectivePayload)

            return TaskCard.PrepActionCard(
                id: action.id,
                kind: action.kind,
                callable: action.callable,
                label: action.label,
                summary: action.summary,
                fields: fields,
                payload: effectivePayload,
                effect: effect,
                approval: approval,
                targetLabel: targetLabel,
                supported: supported,
                unsupportedReason: unsupportedReason,
                requiresCountdown: requiresCountdown
            )
        }

        return TaskCard.PrepCard(
            taskID: task.id,
            prepID: brief.id,
            state: state,
            summary: brief.summary.isEmpty ? nil : brief.summary,
            riskLevel: brief.riskLevel,
            confidence: brief.confidence,
            missingChecks: brief.missingChecks,
            sources: sourceLinks,
            actions: actionCards,
            countdownUntil: countdownUntil,
            pendingActionID: pendingActionID,
            error: error
        )
    }

    /// Up to three provenance chips from active `memory/relation` records matching the task or its origin.
    func provenanceChips(for task: TaskItem) -> [TaskCard.ProvenanceChip] {
        guard !day.relations.isEmpty else { return [] }
        let matchedPaths = [task.path] + (task.origin.map { [$0] } ?? [])
        var seenIDs = Set<String>()
        var picked: [MemoryRelation] = []
        for path in matchedPaths {
            for rel in relationsByPath[path] ?? [] where seenIDs.insert(rel.id).inserted {
                picked.append(rel)
                if picked.count >= 3 { break }
            }
            if picked.count >= 3 { break }
        }
        return picked.map { rel in
            let outgoing = matchedPaths.contains(rel.subject)
            let otherPath = outgoing ? rel.object : rel.subject
            let otherLabel = entityLabel(for: otherPath)
            let label: String
            if otherLabel.isEmpty {
                label = rel.predicateLabel
            } else if outgoing {
                label = "\(rel.predicateLabel) \(otherLabel)"
            } else {
                label = "\(otherLabel) \(rel.predicateLabel.lowercased())"
            }
            return TaskCard.ProvenanceChip(
                id: rel.id,
                label: label,
                rationale: rel.rationale,
                sourceLabel: "\(rel.sourceLabel) (\(rel.confidence)%)",
                confidence: rel.confidence,
                sources: rel.sources
            )
        }
    }

    private func entityLabel(for path: String) -> String {
        if let list = day.lists.first(where: { $0.path == path }) { return list.name }
        if let person = day.people[path] { return person.name }
        if let linkedTask = day.tasks.first(where: { $0.path == path }) { return linkedTask.name }
        return path.split(separator: "/").last.map(String.init) ?? ""
    }

    /// Whether two texts say the same words, whatever their marks and case.
    static func sameWords(_ a: String, _ b: String) -> Bool { Words.flat(a) == Words.flat(b) }

    /// Where an open task starts, laid into its card: that the owner went
    /// to its place, the reply to what it was made from, the brief for a
    /// session, and who has it. A finished task keeps the reply it was
    /// answered with, which says it was sent.
    func start(_ card: inout TaskCard, _ task: TaskItem) {
        card.reply = reply(task)
        // The quoted ask carries the way to where it was said: the card's one action does not say it again, on an
        // open task or on one answered from here. Nor is the ask said twice: a description that says only what
        // the quotation says, its words or the sentence the task was made with around them, is not drawn beside
        // it. One that says more stays.
        if let reply = card.reply {
            card.links = []
            if let quote = reply.ask.quote, let details = task.details, DayEngine.saysOnlyTheAsk(details, quote) { card.details = nil }
        }
        guard task.isOpen else { return }
        card.opened = opened(task)
        card.brief = sessionBrief(task)
        card.holding = holding(task)
        // A brief drawn in full has the links to the task's source and its record among its own: the card does
        // not draw them a second time under it.
        if card.brief?.first == true { card.links = [] }
        // One filled button on a card: the reply's. A brief that is not the first step is tinted already.
        if card.reply?.leads == true, card.brief?.start?.role == .primary { card.brief?.start?.role = .secondary }
    }

    /// A task as a row: two lines, its name and one line, and its tick.
    /// Its project, its people and its state words are its card's (a row
    /// of ninety points held a third line of chips).
    func taskRow(_ task: TaskItem, state: Row.State) -> Row {
        let line = reason(task)
        return Row(
            id: "task:" + task.id, glyph: .task, title: task.name, context: stepContext(task), line: line, stripe: stripe(task),
            state: state, trailing: .tick(ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .secondary, command: .done(task.id))),
            body: .task(DayEngine.saidOnce(taskCard(task), under: line)), menu: rowMenu(task))
    }

    /// A task's card under a line that says when it was due: the pill
    /// that says the same day goes, so it is said once.
    static func saidOnce(_ card: TaskCard, under line: String?) -> TaskCard {
        guard let line else { return card }
        var card = card
        card.chips.pills.removeAll { $0.kind == .caution && $0.word == line }
        return card
    }

    // MARK: A row's menu

    /// The words of a row's menu.
    static let keepWords = "Keep as a task"
    static let doneWords = "Done"
    static let wontDoWords = "Won't do"
    static let badSuggestionWords = "Bad suggestion"

    /// What a long press on a task's row offers, in the order drawn. An
    /// open task: Done, as its tick, and Won't do, which drops it. A
    /// suggested task: the same two, Bad suggestion where the repository
    /// keeps the owner's corrections, and Not mine where they can say why.
    /// Nothing keeps it: it is a task as it stands, and its flag, its
    /// project and "today" make it the owner's. Nothing for a task that is closed. Each entry
    /// names its task to a screen reader (`ButtonPresentation.said`): the
    /// menu's words alone do not say which row they are of. A row of Next
    /// offers its first step before these (`stepEntry`).
    func rowMenu(_ task: TaskItem) -> [ButtonPresentation] {
        func entry(_ title: String, _ command: TodayCommand) -> ButtonPresentation {
            ButtonPresentation(title, role: .quiet, command: command, said: DayEngine.said(title, of: task.name))
        }
        let done = entry(DayEngine.doneWords, .done(task.id))
        let wontDo = entry(DayEngine.wontDoWords, .row(task: task.id, .wontDo))
        guard task.isProposed else { return task.isOpen ? [done, wontDo] : [] }
        var out = [done, wontDo]
        if keepsCorrections { out.append(entry(DayEngine.badSuggestionWords, .row(task: task.id, .bad))) }
        if keepsReasons { out.append(entry(DayEngine.notMineWords, .row(task: task.id, .notMine))) }
        return out
    }

    /// The tick of a suggested task's row: empty, it answers the
    /// suggestion "Done", after the wait every tick has.
    /// A screen reader is told which suggestion ("Done: Book the
    /// room"): the row's own button names it, and the tick is a control
    /// of its own.
    func suggestedTick(_ task: TaskItem) -> ButtonPresentation {
        let title = DayEngine.doneWords
        return ButtonPresentation(
            title, glyph: .done, iconOnly: true, role: .secondary, command: .done(task.id), said: DayEngine.said(title, of: task.name))
    }

    /// A control's word with the name of the task it is of, as a screen
    /// reader is told it: "Won't do: Renew the vendor contract". The word
    /// alone where the task has no name.
    static func said(_ word: String, of name: String) -> String {
        let name = name.trimmingCharacters(in: .whitespacesAndNewlines)
        return name.isEmpty ? word : "\(word): \(name)"
    }

    /// The word alone of what `said(_:of:)` wrote with a task's name:
    /// "Answer Lena" of "Answer Lena: Tell Lena which build goes to the
    /// pilot". What was said without the name is its word already.
    static func word(in said: String, of name: String) -> String {
        let name = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !name.isEmpty, said.hasSuffix(": " + name) else { return said }
        return String(said.dropLast(name.count + 2))
    }

    /// A row's first step as the first entry of its menu, in the step's
    /// own words: "Answer Lena", "Start a session", "Open in Slack", "Open
    /// the session". A closed row draws no button for its step: a tap on
    /// the row opens it, where the step is taken, and a long press offers
    /// the step first. A screen reader is told the step with its task, as
    /// it was told the button (`FirstStep.label`).
    ///
    /// The entry does what the button did. A step that leaves the app
    /// (Open) sends the step's command and opens its address, as any
    /// button does. One that is taken in the row (Answer, Start a session)
    /// carries neither: a view opens the row for it (`Row.stepEntry`).
    /// - Parameter name: the name of the task the step is of, which its
    ///   label ends with; empty for a session's own step.
    static func stepEntry(_ step: FirstStep, of name: String = "") -> ButtonPresentation {
        let words = word(in: step.label, of: name)
        return ButtonPresentation(
            words, role: .quiet, command: step.opensRow ? nil : step.command, url: step.opensRow ? nil : step.url,
            said: words == step.label ? nil : step.label)
    }

    /// A task done today, as a row of what is done: crossed out, with when,
    /// and a filled tick that opens it again.
    func doneRow(_ task: TaskItem, at: Date) -> Row {
        Row(
            id: "task:" + task.id, glyph: .task, title: task.name, context: stepContext(task), line: "Done at \(clock(at))", stripe: stripe(task),
            state: .done,
            trailing: .tick(ButtonPresentation("Open again", glyph: .done, iconOnly: true, role: .primary, command: .reopen(task.id))),
            body: .task(taskCard(task)))
    }

    // MARK: What cannot wait

    func urgentCard(_ task: TaskItem) -> UrgentCard {
        let unchecked = task.setBy != .assistant && task.setBy != .owner && task.checkedAt == nil && day.notes.urgentTaken[task.id] == nil
        var voices: [UrgentCard.Voice] = []
        if task.setBy != .assistant, task.checkedAt != nil { voices.append(.init(who: "Moss", says: "agrees it cannot wait.")) }
        if let taken = day.notes.urgentTaken[task.id] { voices.append(.init(who: "You", says: "took it at \(clock(taken)).")) }
        let rows = [
            OptionRow(
                id: "leave", name: "Not now", line: "It waits in Updates with the urgent pill.",
                command: .urgent(task: task.id, .leave)),
            OptionRow(
                id: "notUrgent", name: "Not urgent",
                line: "The urgent pill comes off" + (task.was.map { " and it is flagged \($0.word) again" } ?? "") + ".",
                command: .urgent(task: task.id, .notUrgent)),
        ]
        var card = UrgentCard(
            id: task.id, setBy: "\(setter(task)) marked it urgent at \(clock(task.updatedAt)).",
            text: task.reason ?? task.details.map { Words.excerpt($0) }, voices: voices,
            unchecked: unchecked ? (day.reachable ? "Nobody has checked this yet." : "Moss cannot be reached, so nobody has checked this.") : nil,
            // It stands above the day and takes nothing's place: Next is where it was.
            options: OptionList(.round, rows), project: chip(task.list),
            done: ButtonPresentation("Done", role: .primary, command: .done(task.id)),
            moss: day.reachable
                ? mossBox(.task(task.id), about: "this task", named: task.name, asks: ["What do I need to know?", "Who else could take this?"]) : nil)
        card.links = day.links(for: task.origin)
        return card
    }

    func urgentRow(_ task: TaskItem) -> Row {
        Row(
            id: "urgent:" + task.id, glyph: .urgent, title: task.name, line: nil, stripe: Stripe(task.was), state: .now,
            body: .urgent(urgentCard(task)))
    }

    // MARK: Schema-driven prep actions

    private static let multilineFieldNames: Set<String> = [
        "body", "text", "prompt", "description", "comment", "message", "content", "summary",
    ]

    private static func prepFields(
        for action: PrepAction, payload: JSONObject, descriptor: FunctionDescriptor?
    ) -> [TaskCard.PrepActionField] {
        if let args = descriptor?.arguments, !args.isEmpty {
            return args.map { arg in
                let rawValue = payload[arg.name]
                let kind: TaskCard.PrepActionField.Kind
                let effectiveValue: JSONValue
                if !arg.enumValues.isEmpty {
                    kind = .choice(arg.enumValues)
                    if let rawValue, rawValue != .null {
                        effectiveValue = rawValue
                    } else if arg.required, let first = arg.enumValues.first {
                        effectiveValue = .string(first)
                    } else {
                        effectiveValue = .null
                    }
                } else if arg.repeated || ["json", "object", "array"].contains(arg.type) {
                    kind = .json
                    effectiveValue = rawValue ?? .null
                } else if arg.type == "bool" || arg.type == "boolean" {
                    kind = .toggle
                    effectiveValue = .bool(rawValue?.bool ?? false)
                } else if arg.type == "int" || arg.type == "integer" {
                    kind = .integer
                    effectiveValue = rawValue ?? .null
                } else if arg.type == "float" || arg.type == "number" || arg.type == "double" {
                    kind = .number
                    effectiveValue = rawValue ?? .null
                } else {
                    let current = rawValue?.stringValue ?? ""
                    let multiline =
                        current.contains("\n") || current.count > 60
                        || multilineFieldNames.contains(arg.name.lowercased())
                    kind = .text(multiline: multiline)
                    effectiveValue = rawValue ?? .string("")
                }
                return TaskCard.PrepActionField(
                    id: arg.name,
                    label: humanizedFieldLabel(arg.name),
                    description: arg.description,
                    kind: kind,
                    required: arg.required,
                    value: effectiveValue
                )
            }
        }

        return payload.keys.sorted().map { key in
            let val = payload[key] ?? .null
            let kind: TaskCard.PrepActionField.Kind
            switch val {
            case .bool: kind = .toggle
            case .number: kind = val.int != nil ? .integer : .number
            case .array, .object: kind = .json
            default:
                let str = val.stringValue ?? ""
                kind = .text(multiline: str.contains("\n") || str.count > 60 || multilineFieldNames.contains(key.lowercased()))
            }
            return TaskCard.PrepActionField(id: key, label: humanizedFieldLabel(key), kind: kind, required: false, value: val)
        }
    }

    private static func prepTargetLabel(callable: String, payload: JSONObject) -> String? {
        if let repo = payload["repository"]?.text {
            if let num = payload["number"]?.int { return "\(repo) #\(num)" }
            return repo
        }
        for key in ["project", "channel", "chat", "event", "summary", "to", "subject"] {
            if let val = payload[key]?.text { return val }
        }
        return callable.isEmpty ? nil : callable
    }

    private static func humanizedFieldLabel(_ name: String) -> String {
        var words: [String] = []
        var current = ""
        for ch in name {
            if ch == "_" || ch == "-" {
                if !current.isEmpty {
                    words.append(current)
                    current = ""
                }
            } else if ch.isUppercase && !current.isEmpty && current.last?.isLowercase == true {
                words.append(current)
                current = String(ch)
            } else {
                current.append(ch)
            }
        }
        if !current.isEmpty { words.append(current) }
        guard let first = words.first else { return name }
        let rest = words.dropFirst().map { $0.lowercased() }
        return ([first.prefix(1).uppercased() + first.dropFirst().lowercased()] + rest).joined(separator: " ")
    }
}
