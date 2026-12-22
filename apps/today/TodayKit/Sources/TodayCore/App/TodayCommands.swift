import Foundation
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateScreens

/// What each command means, as events: the writes it makes (through the
/// outbox), the draft it changes, the note the device keeps. A choice that
/// takes effect at once writes here; a draft above a Save writes nothing
/// until its Save.
public extension TodayApp {
    func events(for command: TodayCommand, in context: Enrichment<TodayApp>) -> [Event] {
        let state = context.state
        let calendar = Self.calendar(context.environment.timeZone, context.environment.locale)
        let now = context.now
        let day = TodayPresenter.day(state, now: now, calendar: calendar)
        let engine = DayEngine(day)
        let writes = TodayWrites(day: day, mint: { context.mint() })
        // The day's notes: today's as the device holds them, else a new day's.
        var notes = state.notes?.day == day.today ? day.notes : Self.rolled(state.notes, at: now, today: day.today)
        var drafts = state.drafts
        var out: [Event] = []

        /// A write goes to the outbox only where the repository holds its kind
        /// or the client already holds records of that kind.
        func wrote(_ write: LocalWrite) {
            let entries = write.entries.filter { entry in
                entry.kind == TodayKinds.patchRequest
                    || entry.kind == TodayKinds.approval
                    || day.discovery.holds(entry.kind)
                    || day.attachments.contains(where: { $0.kind == entry.kind })
                    || day.playbooks.contains(where: { $0.kind == entry.kind })
            }
            guard !entries.isEmpty else { return }
            out.append(.records(.wrote(LocalWrite(entries: entries, replacing: write.replacing))))
        }

        /// What the assistant suggested for a record, taken or turned down
        /// by what the owner chose.
        func settle(_ suggestion: Suggestion?, accept: Bool) {
            guard let suggestion else { return }
            wrote(writes.decide(suggestion, accept: accept))
            out.append(.decided([suggestion.id]))
        }

        /// A request answered by its own buttons, as it stands. Accepted,
        /// one that moves or closes a task takes the task's steps along in
        /// the same write, as the owner's own move and tick do.
        func decide(_ request: Suggestion?, accept: Bool) {
            guard let request else { return }
            var steps: [LocalWrite] = []
            let target = RecordReference(path: request.target)
            guard accept, target?.kind == TodayKinds.task, let task = target.flatMap({ day.task($0.recordID) }) else {
                return settle(request, accept: accept)
            }
            if let list = request.list {
                steps = engine.reached(task).filter { $0.list != list }.map { writes.project($0, list, own: false) }
            } else if let status = request.closingStatus.flatMap(TaskItem.Status.init) {
                steps = engine.openSteps(task).map { writes.status($0, status) }
            }
            guard !steps.isEmpty else { return settle(request, accept: true) }
            wrote(writes.together(task, steps: steps, then: writes.decide(request, accept: true)))
            out.append(.decided([request.id]))
        }

        func ask(_ subject: MossSubject, _ text: String) {
            let question = text.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !question.isEmpty else { return }
            let exchange = Exchange(
                id: context.mint().uuidString.lowercased(), subject: subject, scope: subject.scope(on: day.today), question: question, at: now)
            out.append(.asked(exchange, message: Assistant.message(subject, question, day: day), context: Assistant.context(subject, day: day)))
        }

        /// Words as a task at once: one name on one line, where the
        /// assistant would have kept their lines.
        func add(_ text: String, in list: String? = nil) {
            let typed = text.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
                .joined(separator: " ")
            guard !typed.isEmpty else { return }
            let id = writes.writes.newID()
            wrote(list == nil ? writes.add(Words.cap(typed), id: id) : writes.add(Words.cap(typed), in: list, id: id))
            notes.added.append(id)
        }

        /// Each suggested task that the owner chose an answer for is written
        /// with it; one with none is left as it is. "Bad suggestion" with
        /// words typed is written as the owner's words (`today/correction`)
        /// and they go to the assistant about that task; with none typed it
        /// is what the row's menu writes under that name, the task
        /// dismissed and the fixed words kept.
        /// "Not mine" dismisses the task and keeps a correction that says so.
        func answer(_ tasks: [TaskItem], words: [String: String]) {
            var counts = notes.suggestedSaved
            while counts.count < 4 { counts.append(0) }
            // A Save with nothing answered under it changes nothing, and is no save of the page.
            guard tasks.contains(where: { engine.pick($0) != nil }) else { return }
            for task in tasks {
                guard let answer = engine.pick(task) else { continue }
                var counted = answer.counted
                if answer == .other {
                    guard engine.keepsCorrections else { continue }
                    let said = (words[task.id] ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
                    if said.isEmpty {
                        // Nothing typed: the suggestion is bad, and that is all there is to say. As the menu's
                        // "Bad suggestion": dismissed with its open steps, and the fixed words kept for whoever
                        // suggests tasks. Nothing is asked of the assistant.
                        let steps = engine.openSteps(task).map { writes.status($0, .abandoned) }
                        wrote(steps.isEmpty ? writes.answer(task, .dismiss) : writes.together(task, steps: steps, then: writes.answer(task, .dismiss)))
                        wrote(
                            writes.correction(
                                subject: task.path, DayEngine.badSuggestionWords, reason: engine.keepsReasons ? Correction.other : nil,
                                id: writes.writes.newID()))
                        counted = SuggestedAnswer.dismiss.counted
                    } else {
                        wrote(writes.correction(subject: task.path, said, id: writes.writes.newID()))
                        ask(.task(task.id), said)
                    }
                } else {
                    // Closed, it closes its open steps with it, in the same write.
                    let steps = answer == .task ? [] : engine.openSteps(task).map { writes.status($0, answer == .done ? .done : .abandoned) }
                    wrote(steps.isEmpty ? writes.answer(task, answer) : writes.together(task, steps: steps, then: writes.answer(task, answer)))
                    if answer == .done { notes.suggestedDone = (notes.suggestedDone ?? []).union([task.id]) }
                    if answer == .notMine, engine.keepsReasons {
                        wrote(
                            writes.correction(
                                subject: task.path, DayEngine.notMineWords, reason: Correction.notMine, id: writes.writes.newID()))
                    }
                }
                counts[counted] += 1
                drafts.suggested[task.id] = nil
            }
            notes.suggestedSaved = counts
        }

        /// A task closed, done or dropped, and its steps still open with
        /// it, in one write. A suggested step is left as it is. Returns
        /// the steps it closed.
        /// - Parameter closed: what this command closed already: each is
        ///   written once.
        @discardableResult
        func close(_ task: TaskItem, _ status: TaskItem.Status, closed: Set<String> = []) -> [TaskItem] {
            let steps = engine.openSteps(task).filter { !closed.contains($0.id) }
            wrote(writes.close(task, status, steps: steps))
            return steps
        }

        /// Tasks dropped together, in whatever order they come: each one
        /// that none of the others reaches (the lowest id of a loop) is
        /// closed with all its open steps in one write, so a step's refusal
        /// holds its task's close. Answers every task closed.
        func drop(_ tasks: [TaskItem]) -> Set<String> {
            var reached: [String: Set<String>] = [:]
            for task in tasks { reached[task.id] = Set(engine.reached(task).map(\.id)) }
            let tops = tasks.filter { task in
                !tasks.contains { other in
                    other.id != task.id && reached[other.id]?.contains(task.id) == true
                        && !(reached[task.id]?.contains(other.id) == true && task.id < other.id)
                }
            }
            var closed: Set<String> = []
            for task in tops where closed.insert(task.id).inserted {
                closed.formUnion(close(task, .abandoned, closed: closed).map(\.id))
            }
            return closed
        }

        func move(_ task: TaskItem, option: String) {
            guard let choice = engine.whenOptions.first(where: { $0.id == option }) else { return }
            wrote(writes.move(task, to: choice.notBefore))
        }

        /// "Got it": a project's review mark moves through the latest of
        /// these items that has happened, and through the digest's own
        /// reach where that is later and not ahead of now. Never
        /// backwards, and never ahead of now: an item stamped after this
        /// device's clock is not drawn yet (`updateItems`), so it is not
        /// read either.
        func mark(_ digest: Digest, through items: [Digest.Item]) {
            guard let latest = items.lazy.map(\.at).filter({ $0 <= now }).max() else { return }
            let through = max(latest, min(digest.until ?? latest, now))
            guard through > (day.marks[digest.key] ?? .distantPast) else { return }
            wrote(writes.mark(digest.key, through: through))
        }

        switch command {
        // MARK: Routines
        case let .log(row, done):
            guard let routine = engine.routine(row) else { break }
            // The permission to remind is not asked for here: its alert covered the seconds in which a tick is taken back.
            for occurrence in engine.open(routine) { wrote(writes.log(occurrence, done: done)) }
        case let .logOccurrence(id, done):
            guard let occurrence = day.occurrences.first(where: { $0.id == id }) else { break }
            wrote(writes.log(occurrence, done: done))
        case let .unlog(id):
            wrote(writes.unlog(id))
            // A line of yesterday's taken back is open again: the row's answer is no longer whole.
            if let row = engine.yesterdaysRow(of: id) {
                notes.yesterday["y-" + row.id] = nil
                notes.yesterdayAt["y-" + row.id] = nil
            }
        case let .unlogRow(row):
            guard let routine = engine.routine(row) else { break }
            for occurrence in routine.occurrences where day.logs[occurrence.id] != nil { wrote(writes.unlog(occurrence.id)) }
        case let .later(row):
            guard let routine = engine.routine(row) else { break }
            let count = engine.open(routine).count
            out.append(
                .later(
                    ReminderPlan(
                        id: "today.later." + row, title: routine.isDose && !routine.title.lowercased().contains("medic") ? "Medication" : routine.title,
                        body: count == 1 ? "1 item" : "\(count) items", fireAt: now.addingTimeInterval(3600), row: row)))

        // MARK: What was not logged yesterday
        case let .answerYesterday(item, option):
            guard let left = engine.yesterdayLeft.first(where: { $0.id == item }), left.answered != option, case let .routine(routine) = left.kind
            else { break }
            // An answer logs what is still open, and leaves a line ticked by itself as it is. With nothing open the
            // choice moves: every log yesterday's row was answered with today is changed.
            let open = engine.open(routine)
            for occurrence in open.isEmpty ? engine.late(routine) : open { wrote(writes.log(occurrence, done: option == "took")) }
            notes.yesterday[item] = option
            // The first answer's time stays: it is what "Chosen at" says, and what finds its logs.
            if notes.yesterdayAt[item] == nil { notes.yesterdayAt[item] = now }

        // MARK: Updates
        case .readUpdates:
            // "Got it, all read": the night is read, and every project that holds something new is marked as its
            // own "Got it" marks it.
            wrote(writes.preference(["nightReadAt": TodayWrites.stamp(now)]))
            for digest in day.digests where engine.updateItems(digest).contains(where: { engine.isNew($0, in: digest) }) {
                mark(digest, through: digest.items)
            }
        case .readNight:
            wrote(writes.preference(["nightReadAt": TodayWrites.stamp(now)]))
        case let .gotIt(project):
            for digest in day.digests where project == nil || digest.key == project {
                // With no project named: what is new since today's first look.
                mark(
                    digest,
                    through: project == nil ? engine.updateItems(digest).filter { $0.at > engine.wokeAt && engine.isNew($0, in: digest) } : digest.items)
            }
        case let .answerNight(project, option):
            notes.night[project] = option
            // The task is the thing the option's line named: the item the digest's reason names, and the one the
            // project's row leads with where it names none.
            if option == "take", let digest = day.digests.first(where: { $0.key == project }),
                let text = engine.takes(digest).map(DayEngine.taskName) ?? digest.line.map({ String($0.prefix(140)) })
            {
                var properties: JSONObject = ["name": .string(text)]
                if let list = day.list(project) { properties["list"] = TodayWrites.reference(list.path) }
                let id = context.mint().uuidString.lowercased()
                wrote(writes.writes.create(TodayKinds.task, id, properties: properties))
                notes.added.append(id)
            }

        // MARK: Suggested tasks
        case let .suggest(id, answer):
            // The answer picked again takes the pick back: nothing is chosen for the owner.
            drafts.suggested[id] = drafts.suggested[id] == answer ? nil : answer
        case let .decideTaskClosure(id, request, version, accept):
            if let task = day.task(id), let pending = engine.closureRequest(for: task), pending.id == request, pending.version == version {
                decide(pending, accept: accept)
            }

        case let .suggestAdvised(ids):
            // Moss's answer becomes the pick of each that has none. A draft: nothing is written until Save.
            for task in engine.proposed where ids.contains(task.id) && engine.pick(task) == nil {
                if let answer = engine.advised(task) { drafts.suggested[task.id] = answer }
            }
        case let .saveSuggested(ids, words):
            let before = notes.suggestedSaved
            answer(engine.proposed.filter { ids.contains($0.id) }, words: words)
            // From here a new suggestion is a row of its own, while few wait.
            if notes.suggestedSaved != before { notes.suggestedSavedAt = now }

        // MARK: A page's filter
        case let .filter(choice):
            drafts.filters.take(choice)

        // MARK: The plan
        case let .planPick(id):
            guard let task = day.task(id) else { break }
            var plan = drafts.plan ?? PlanDraft()
            plan.picked[id] = !engine.ticked(task)
            drafts.plan = plan
        case let .planFlag(id, flag):
            var plan = drafts.plan ?? PlanDraft()
            plan.flags[id] = flag
            drafts.plan = plan
        case let .planOverlap(id, option):
            var plan = drafts.plan ?? PlanDraft()
            plan.overlaps[id] = option
            drafts.plan = plan
        case let .planSend(id):
            var plan = drafts.plan ?? PlanDraft()
            plan.sends[id] = !(plan.sends[id] ?? false)
            drafts.plan = plan
        case let .planLeft(id, option):
            guard engine.leftTasks.contains(where: { $0.id == id }), DayEngine.leftOptions.contains(where: { $0.id == option }) else { break }
            var plan = drafts.plan ?? PlanDraft()
            // The option chosen again takes the choice back: none is chosen for the owner.
            plan.left[id] = plan.left[id] == option ? nil : option
            drafts.plan = plan
        case .planReset:
            drafts.plan = nil
        case .planSave:
            let picked = engine.pickedForToday
            let left = engine.leftTasks.filter { engine.leftChoice($0) != nil }
            guard !picked.isEmpty || !left.isEmpty else { break }
            // Where each thing yesterday left goes: today, tomorrow, or closed as not done. What is dropped is
            // closed first, each top-most task with its steps in one write, whatever order they come in.
            _ = drop(left.filter { engine.leftChoice($0) == "drop" })
            for task in left {
                guard let option = engine.leftChoice(task) else { continue }
                var change: JSONObject = [:]
                switch option {
                case "today":
                    change["dueDay"] = .string(day.today.description)
                    if day.discovery.taskMoves, task.notBefore != nil { change["notBefore"] = .null }
                case "tomorrow":
                    change["dueDay"] = .string(day.today.adding(days: 1, in: calendar).description)
                    if day.discovery.taskMoves {
                        change["notBefore"] = TodayWrites.stamp(day.startOfTomorrow)
                        change["deferrals"] = .number(Decimal(task.deferrals + 1))
                    }
                default: break
                }
                if !change.isEmpty { wrote(writes.change(task, change)) }
                notes.yesterday[DayEngine.leftID(task)] = option
                notes.yesterdayAt[DayEngine.leftID(task)] = now
            }
            // What was put on today and is unticked leaves today: its place is taken back.
            for task in engine.candidates where engine.placedToday(task) && !engine.ticked(task) { wrote(writes.move(task, to: nil)) }
            // A flag the assistant suggests on a task that exists starts
            // selected: it is taken where its task is ticked and the owner
            // picked no other, and turned down where the owner picked another.
            for task in engine.candidates {
                guard let suggestion = engine.flagSuggestion(task.path), let suggested = suggestion.flag else { continue }
                if let pick = drafts.plan?.flags[task.id] {
                    settle(suggestion, accept: pick == suggested)
                } else if engine.ticked(task) {
                    settle(suggestion, accept: true)
                    wrote(writes.flag(task, suggested))
                }
            }
            for (id, flag) in (drafts.plan?.flags ?? [:]).sorted(by: { $0.key < $1.key }) {
                guard let task = day.task(id), flag != task.shownFlag || task.isProposed else { continue }
                wrote(writes.flag(task, flag))
            }
            var overlaps = day.plan?.overlaps ?? []
            for overlap in engine.overlaps {
                guard let chosen = drafts.plan?.overlaps[overlap.id] else { continue }
                let paths = overlap.meetings.map(\.path)
                overlaps.removeAll { Set($0.events) == Set(paths) }
                overlaps.append(PlanRecord.Overlap(events: paths, chosen: chosen, at: now))
            }
            // A message goes only if its row was ticked: the assistant is
            // asked to send it, and nothing else is.
            var sends = day.plan?.sends ?? []
            for index in sends.indices where sends[index].sentAt == nil {
                sends[index].ticked = drafts.plan?.sends[sends[index].id] ?? false
                if sends[index].ticked {
                    let name = sends[index].toName ?? sends[index].to.flatMap(day.person)?.name ?? "the person it is for"
                    ask(.day, "Send this message to \(name), as I ticked it in today's plan: \(sends[index].text)")
                }
            }
            var change: JSONObject = [
                "picked": .array(picked.map { TodayWrites.reference($0.path) }), "savedAt": TodayWrites.stamp(now),
                "overlaps": TodayWrites.encode(overlaps),
            ]
            if !sends.isEmpty { change["sends"] = TodayWrites.encode(sends) }
            wrote(writes.plan(change))
            drafts.plan = nil

        // MARK: An overlap, outside the plan
        case let .decideOverlap(id, option):
            guard let overlap = engine.overlaps.first(where: { $0.id == id }) else { break }
            wrote(writes.plan(["overlaps": writes.overlaps(replacing: overlap, chosen: option, kept: day.plan?.overlaps ?? [])]))

        // MARK: What a meeting's dossier links
        case let .notRelated(meetingID, linkID):
            // The owner's correction of the dossier names the link: it leaves the card, and is not offered again.
            guard engine.keepsReasons, let meeting = day.meeting(meetingID), let dossier = day.dossier(meeting),
                dossier.links.contains(where: { $0.id == linkID }), day.unrelated[dossier.path]?.contains(linkID) != true
            else { break }
            wrote(
                writes.correction(
                    subject: dossier.path, DayEngine.notRelatedWords, reason: Correction.notRelated, link: linkID, id: writes.writes.newID()))

        // MARK: A task
        case let .setFlag(id, flag):
            guard let task = day.task(id) else { break }
            // The order follows the flag only once its list is closed.
            if drafts.held[id] == nil, !drafts.heldNone.contains(id) {
                if let had = task.shownFlag { drafts.held[id] = had } else { drafts.heldNone.insert(id) }
            }
            let suggestion = engine.flagSuggestion(task.path)
            settle(suggestion, accept: suggestion?.flag == flag)
            wrote(writes.flag(task, flag))
            drafts.suggested[id] = nil
            notes.urgentTaken[id] = nil
            notes.urgentLeft[id] = nil
        case .settleFlags:
            drafts.held = [:]
            drafts.heldNone = []
        case let .setWhen(id, option):
            guard let task = day.task(id) else { break }
            move(task, option: option)
            // Answered with a day, on the suggested tasks' page it has no answer left to save.
            drafts.suggested[id] = nil
        case let .moveTo(id, option):
            guard let task = day.task(id) else { break }
            // Left where it is, nothing holds it back and no day is written: only "When" puts a task on today.
            if option == "today" { wrote(writes.move(task, to: nil)) } else { move(task, option: option) }
        case let .setProject(id, project):
            guard let task = day.task(id) else { break }
            let suggestion = engine.listSuggestion(task.path)
            settle(suggestion, accept: suggestion?.list == project)
            // A step sits in its task's list: its steps move with it, one patch each, in the task's write.
            let steps = engine.reached(task).filter { $0.list != project }.map { writes.project($0, project, own: false) }
            wrote(writes.together(task, steps: steps, then: writes.project(task, project)))
            drafts.suggested[id] = nil
        case let .done(id):
            // Only what is still open, or still suggested, is finished. The command comes seconds after its tap
            // (`Finishing`): a suggestion that faded on the server meanwhile is abandoned there, and a write over
            // it would bring it back as done today; a second tick of a task that is done would write it again.
            guard let task = day.task(id), task.isOpen || task.isProposed else { break }
            // A suggested task ticked in Next is answered "Done" by this: the same write, the task done
            // with its open steps. It was finished from its row, so it is a row of what is done today, and an
            // answer picked for it on the suggested tasks' page is a pick no more.
            let steps = close(task, .done)
            for done in [task] + steps { notes.doneAt = (notes.doneAt ?? [:]).merging([done.id: now]) { _, new in new } }
            if task.isProposed {
                drafts.suggested[id] = nil
                // It was never a task of the owner's: a widget's count of the day's tasks leaves it out.
                notes.suggestedTicked = (notes.suggestedTicked ?? []).union([id])
            }
        case let .row(id, answer):
            // As Done: a choice of the row's menu reaches only a task that is still open or still suggested.
            guard let task = day.task(id), task.isOpen || task.isProposed else { break }
            // A suggested task is dismissed as its answer "Won't do" dismisses it: abandoned, its open steps with it
            // in the same write. An answer picked for it on the suggested tasks' page is a pick no more. An open
            // task is dropped as the plan's "Won't do" drops one, with its open steps.
            func dismiss() {
                guard task.isProposed else {
                    _ = drop([task])
                    return
                }
                let steps = engine.openSteps(task).map { writes.status($0, .abandoned) }
                wrote(steps.isEmpty ? writes.answer(task, .dismiss) : writes.together(task, steps: steps, then: writes.answer(task, .dismiss)))
                drafts.suggested[id] = nil
            }
            switch answer {
            case .wontDo:
                dismiss()
            // The other two are offered on a suggestion alone. One that was changed while its choice counted down
            // (a flag, a project) is an open task by now: the choice was not taken back, so it stands.
            case .bad:
                // Kept for whoever suggests tasks, so the same suggestion is not made again. Nothing is asked of
                // the assistant: it is no question, and the owner said all there is to say.
                guard engine.keepsCorrections else { break }
                dismiss()
                wrote(
                    writes.correction(
                        subject: task.path, DayEngine.badSuggestionWords, reason: engine.keepsReasons ? Correction.other : nil,
                        id: writes.writes.newID()))
            case .notMine:
                guard engine.keepsReasons else { break }
                dismiss()
                wrote(writes.correction(subject: task.path, DayEngine.notMineWords, reason: Correction.notMine, id: writes.writes.newID()))
            }
        case let .reopen(id):
            guard let task = day.task(id) else { break }
            // Its steps stay as they are: what was closed with it is opened one by one.
            wrote(writes.status(task, .open))
            notes.doneAt?[id] = nil
            // A suggestion that was ticked done and is opened again is an open task from here.
            notes.suggestedTicked?.remove(id)
        case let .addStep(id, name):
            let typed = name.trimmingCharacters(in: .whitespacesAndNewlines)
            guard let task = day.task(id), !typed.isEmpty, day.discovery.steps else { break }
            let after = engine.steps.children[id]?.compactMap { day.task($0)?.position }.max()
            let step = writes.step(typed, of: task, id: writes.writes.newID(), after: after)
            // A suggestion the owner breaks into steps is their task.
            wrote(task.isProposed ? writes.together(task, steps: [step], then: writes.answer(task, .task)) : step)
            drafts.suggested[id] = nil

        // MARK: Urgent
        case let .urgent(id, choice):
            guard let task = day.task(id), task.urgent else { break }
            switch choice {
            case .takeNow:
                notes.urgentTaken[id] = now
                notes.urgentLeft[id] = nil
            case .leave:
                notes.urgentLeft[id] = now
                notes.urgentTaken[id] = nil
            case .notUrgent:
                wrote(writes.notUrgent(task))
                notes.urgentTaken[id] = nil
                notes.urgentLeft[id] = nil
            }

        // MARK: Priorities
        case let .setPriority(id, flag):
            guard let list = day.list(id) else { break }
            let suggestion = engine.flagSuggestion(list.path)
            settle(suggestion, accept: suggestion?.flag == flag)
            wrote(writes.priority(list, flag))
        case let .togglePriority(id):
            guard let list = day.list(id) else { break }
            let suggestion = engine.flagSuggestion(list.path)
            if list.flag == nil {
                settle(suggestion, accept: suggestion != nil)
                wrote(writes.priority(list, suggestion?.flag ?? .medium))
            } else {
                settle(suggestion, accept: false)
                wrote(writes.priority(list, nil))
            }
        case let .removePriority(id):
            guard let list = day.list(id) else { break }
            settle(engine.flagSuggestion(list.path), accept: false)
            wrote(writes.priority(list, nil))

        // MARK: The end of the day
        case let .carry(id, option):
            drafts.carry[id] = option
        case .saveWrap:
            var moves: [JSONValue] = []
            func chosen(_ task: TaskItem) -> String { drafts.carry[task.id] ?? notes.carried[task.id] ?? "tomorrow" }
            // What is dropped closes its open steps with it, whatever was chosen for a step: each is written once,
            // in its top-most task's write, and none is carried to tomorrow as well.
            let dropped = drop(engine.carrying.filter { chosen($0) == "drop" })
            for task in engine.carrying {
                let pick = dropped.contains(task.id) ? "drop" : chosen(task)
                switch pick {
                case "drop":
                    moves.append(.object(["task": .string(task.path), "to": "dropped"]))
                case "nextweek":
                    let monday = engine.whenOptions.first { $0.id == "nextweek" }?.notBefore ?? day.startOfTomorrow
                    wrote(writes.move(task, to: monday))
                    moves.append(.object(["task": .string(task.path), "to": .string(CivilDay(monday, in: calendar).description)]))
                default:
                    wrote(writes.move(task, to: day.startOfTomorrow))
                    moves.append(.object(["task": .string(task.path), "to": .string(day.today.adding(days: 1, in: calendar).description)]))
                }
                notes.carried[task.id] = pick
            }
            wrote(writes.plan(["wrapSavedAt": TodayWrites.stamp(now), "moves": .array(moves)]))
            drafts.carry = [:]

        // MARK: Add or ask
        case let .addOrAsk(text):
            ask(.day, text)
        case let .addUnanswered(id):
            guard let exchange = day.exchanges.first(where: { $0.id == id && $0.subject == .day && $0.state == .failed }) else { break }
            add(exchange.question)
            out.append(.kept(id))
        case let .ask(subject, text):
            ask(subject, text)
        case let .runAgent(agent, agentName, title, actionTitle, subject, prompt, extraContext):
            let question = prompt.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !question.isEmpty else { break }
            let runID = context.mint().uuidString.lowercased()
            let scope = subject.scope(on: day.today) + ":run:" + runID
            var exchange = Exchange(
                id: runID, subject: subject, scope: scope, question: question, at: now, agent: agent,
                agentName: agentName, title: title, actionTitle: actionTitle)
            exchange.origin = engine.runOrigin(subject, title: title)
            let records = Array(Set(Assistant.context(subject, day: day) + extraContext)).sorted()
            out.append(.asked(exchange, message: Assistant.message(subject, question, day: day), context: records))
        case let .chatThread(scope, thread):
            guard !scope.isEmpty, !thread.isEmpty, state.threads[scope]?.thread != thread else { break }
            out.append(.threadKept(scope: scope, thread: thread, at: now))
        case let .closeAnswer(id):
            out.append(.answerClosed(id))
        case let .stopRun(id):
            if let exchange = day.exchanges.first(where: { $0.id == id && ($0.state == .waiting || $0.state == .writing) }), let thread = exchange.thread {
                out.append(.stopRequested(id, thread: thread))
            }
        case .stopAnswer:
            out.append(.stopped)
        case let .send(id):
            notes.sent[id] = now

        // MARK: Settings
        case let .taskEvidence(target, operation):
            guard let task = day.task(target.task), engine.evidenceTarget(task) == target,
                state.evidence?.target != target || state.evidence?.status != .busy
            else { break }
            switch operation {
            case let .attach(image):
                guard image.png != nil else { break }
            case let .view(file):
                guard day.evidenceFiles[target.task]?.contains(file) == true else { break }
            }
            out.append(.evidenceRequested(target, operation, context.mint()))
        case let .clearEvidence(target):
            if state.evidence?.target == target { out.append(.evidenceCleared) }
        case let .submitTaskReview(review, approve, body):
            guard state.linked.link?.signedIn == true, let task = day.task(review.task),
                engine.reviewTarget(task) == review, let payload = review.submission(approve: approve, body: body),
                state.reviews?[review.id] != .posting, state.reviews?[review.id] != .submitted
            else { break }
            let key = T3Dispatch.deterministicKey(
                callable: TodayKinds.githubSubmitReview, primary: review.id, secondary: approve ? "approve" : "comment", tertiary: nil, prompt: body)
            out.append(.postingReview(review, payload, key))
        case let .decideDeployment(decision, approve):
            guard state.linked.link?.signedIn == true, let task = day.task(decision.task),
                engine.deployments(for: task).contains(decision), let approval = day.approvals.first(where: { $0.id == decision.id })
            else { break }
            wrote(writes.decide(approval, approve: approve))
            out.append(.approvalsDecided([approval.id]))
        case let .decideApproval(id, approve):
            guard let approval = day.approvals.first(where: { $0.id == id }), approval.isPending, !approval.needsPersonalReview else { break }
            wrote(writes.decide(approval, approve: approve))
            out.append(.approvalsDecided([approval.id]))
        case let .decideRequest(id, version, accept):
            decide(day.suggestions.first { $0.id == id && $0.version == version }, accept: accept)
        case let .toggleRule(id):
            guard let rule = day.rules.first(where: { $0.id == id }) else { break }
            wrote(writes.rule(rule, enabled: !rule.enabled))
        case let .toggleMemory(id):
            guard let memory = day.memories.first(where: { $0.id == id }) else { break }
            wrote(writes.memory(memory, active: !memory.active))
        case let .settleSession(id):
            guard let session = day.starts.sessions.first(where: { $0.id == id }), !session.putAway else { break }
            wrote(writes.settleSession(session))
        case let .setSessionProject(id, project):
            guard let session = day.starts.sessions.first(where: { $0.id == id }) else { break }
            wrote(writes.sessionProject(session, project))
        case let .addTaskInProject(title, listID):
            add(title, in: listID)
        case let .instruction(id, on):
            guard let instruction = day.instructions.first(where: { $0.id == id }), instruction.active != on else { break }
            wrote(writes.instruction(instruction, ["active": .bool(on)]))
        case let .rewriteInstruction(id, text):
            let words = text.trimmingCharacters(in: .whitespacesAndNewlines)
            guard let instruction = day.instructions.first(where: { $0.id == id }), !words.isEmpty, words != instruction.text else { break }
            wrote(writes.instruction(instruction, ["text": .string(words)]))
        case let .settings(row):
            if let change = TodaySettings.change(row) { wrote(writes.preference(change)) }
        case let .setBrief(setting, text):
            if let change = TodaySettings.change(setting, text, in: day) { wrote(writes.preference(change)) }

        // MARK: The app
        case .looked, .foreground:
            if command == .foreground { out.append(.records(.foregrounded)) }
            out.append(.looked(at: now, today: day.today, zone: context.environment.timeZone.identifier))
            // Where a reminder is first needed, the device is asked whether it may remind: on a look at a day that
            // holds a routine still to come, never on a tap.
            if state.permission == .notAsked, !engine.reminders.isEmpty { out.append(.permissionWanted) }
            // The last look is kept in the repository too, no more often
            // than every five minutes: the assistant prepares nothing until
            // the preference exists, and reads the owner's time zone there.
            let zone = context.environment.timeZone.identifier
            if state.notesRead, day.discovery.holds(TodayKinds.preference),
                !day.preference.exists || day.preference.timezone != zone || now.timeIntervalSince(day.preference.lastActiveAt ?? .distantPast) > 300
            {
                wrote(writes.preference(["lastActiveAt": TodayWrites.stamp(now), "timezone": .string(zone)]))
            }
        case .leftFront:
            // Said only where a send can still be taken back: leaving with nothing on its way changes nothing.
            if state.starts.replies.values.contains(where: { $0.phase.withdrawable != nil }) { out.append(.start(.leftFront)) }
            if state.prepRuns.values.contains(where: {
                if case .counting = $0.phase { return true }
                return false
            }) {
                out.append(.prepLeftFront)
            }
        case let .opened(route):
            // The suggested tasks' page is on the screen: a narrowing lasts the visit it was made for.
            if route == .suggested { drafts.filters.arrive() }
            out.append(.pageOpened(route))
        case .refresh:
            out.append(.records(.refreshAsked))
        case .clearSaved:
            out.append(.records(.clearAsked))
        case let .offered(version):
            out.append(.offered(version))
        case .dismissProblem:
            out.append(.problemDismissed)
        case .notificationsAsked:
            out.append(.permissionWanted)

        // MARK: Where each thing starts
        case let .start(command):
            out += events(for: command, state: state, day: day, engine: engine, writes: writes, now: now)

        // MARK: Chief of Staff Prep
        case let .requestPrep(taskID):
            guard let prepKind = day.discovery.prepBriefKind, !prepKind.isEmpty, let task = day.task(taskID) else { break }
            wrote(writes.requestPrep(kind: prepKind, task: task))
        case let .executePrepAction(taskID, prepID, actionID, payload):
            startPrepExecution(
                taskID: taskID, prepID: prepID, onlyActionID: actionID, payloads: [actionID: payload],
                day: day, state: state, writes: writes, now: now, out: &out)
        case let .executeAllPrepActions(taskID, prepID, payloads):
            startPrepExecution(
                taskID: taskID, prepID: prepID, onlyActionID: nil, payloads: payloads,
                day: day, state: state, writes: writes, now: now, out: &out)
        case let .cancelPrepAction(taskID):
            if state.prepRuns[taskID] != nil { out.append(.prepCancelled(task: taskID)) }
        case let .dismissPrep(taskID, prepID):
            guard let task = day.task(taskID), let brief = day.preps[task.path], brief.id == prepID else { break }
            out.append(.prepCancelled(task: taskID))
            wrote(writes.dismissPrep(brief, at: now))

        // MARK: Living Project Briefs, Scheduled Actions & T3 Coding Sessions
        case let .refreshProjectBrief(project):
            let existing = day.projectBrief(for: project) ?? (project.lowercased() == "emergent" ? day.emergentProjectBrief : nil)
            let briefKind = (day.discovery.projectBriefKind?.isEmpty == false ? day.discovery.projectBriefKind : nil) ?? existing?.kind
            guard let briefKind, !briefKind.isEmpty else { break }
            wrote(writes.refreshProjectBrief(kind: briefKind, projectID: existing?.id ?? project, existing: existing))
        case let .cancelScheduledAction(id, version):
            guard day.discovery.scheduledActions == true || day.scheduledActions.contains(where: { $0.id == id }) else { break }
            wrote(writes.cancelScheduledAction(id: id, version: version))
        case let .toggleScheduledAction(id, version, enabled):
            guard day.discovery.scheduledActions == true || day.scheduledActions.contains(where: { $0.id == id }) else { break }
            wrote(writes.toggleScheduledAction(id: id, version: version, enabled: enabled))
        case let .startWork(offer, prompt, previous):
            let brief = prompt.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !brief.isEmpty, brief.utf8.count <= 16000,
                let task = day.task(offer.task),
                let candidate = engine.taskInlineContext(for: task, sessions: engine.sessions).offers.first(where: { $0 == offer }),
                case let .session(project) = candidate.destination
            else {
                out.append(.t3Dispatched(id: offer.id, error: "The task or its available agents changed. Review it again before sending."))
                break
            }
            if let delivery = state.deliveries?[task.id], delivery.version == task.version {
                guard delivery.queued, delivery.dispatch == previous else { break }
            } else if previous != nil {
                break
            }
            var input: JSONObject = ["project": .string(project), "prompt": .string(brief)]
            if let environment = candidate.environmentID { input["environmentId"] = .string(environment) }
            dispatchT3(
                callable: TodayKinds.t3Start, label: offer.label, baseInput: input,
                primaryKey: project + ":" + (previous ?? writes.writes.newID()),
                prompt: brief, taskID: task.id, listID: task.list, day: day, state: state, out: &out, workVersion: task.version)
        case let .startT3Session(project, prompt, taskID, listID):
            let trimmedPrompt = prompt.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !trimmedPrompt.isEmpty,
                day.discovery.t3Start == true || day.discovery.actionFunctions?[TodayKinds.t3Start] != nil
            else { break }
            dispatchT3(
                callable: TodayKinds.t3Start, label: "Start T3 session",
                baseInput: ["project": .string(project), "prompt": .string(trimmedPrompt)],
                primaryKey: project, prompt: trimmedPrompt, taskID: taskID, listID: listID,
                day: day, state: state, out: &out)
        case let .sendT3Message(threadID, prompt, taskID, listID):
            let trimmedPrompt = prompt.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !trimmedPrompt.isEmpty, !threadID.isEmpty, day.discovery.t3Send == true else { break }
            let declaredArgs = Set(day.discovery.actionFunctions?[TodayKinds.t3Send]?.arguments.map(\.name) ?? [])
            let threadKey = ["thread_id", "threadId", "threadID", "thread"].first(where: { declaredArgs.contains($0) }) ?? "threadId"
            let promptKey = ["prompt", "message", "text"].first(where: { declaredArgs.contains($0) }) ?? "prompt"
            guard var input = T3Provider.routing(thread: threadID, sessions: engine.sessions, arguments: declaredArgs) else {
                out.append(.t3Dispatched(id: threadID, error: "Couldn’t confirm the T3 environment. Open the session to follow up."))
                break
            }
            input[threadKey] = .string(threadID)
            input[promptKey] = .string(trimmedPrompt)
            let recipient = input["environmentId"]?.text.map { $0 + "/" + threadID } ?? threadID
            dispatchT3(
                callable: TodayKinds.t3Send, label: "Follow up in T3",
                baseInput: input,
                primaryKey: recipient, prompt: trimmedPrompt, taskID: taskID, listID: listID,
                day: day, state: state, out: &out)
        case let .runAttachment(id, version):
            let existing = day.attachments.first { $0.id == id }
            let kind = existing?.kind ?? (day.discovery.attachmentKind?.isEmpty == false ? day.discovery.attachmentKind : nil)
            guard let kind, !kind.isEmpty, day.discovery.holds(kind) || existing != nil else { break }
            wrote(writes.runAttachment(kind: kind, id: id, version: existing?.version ?? version))
        case let .skipAttachment(id, version):
            let existing = day.attachments.first { $0.id == id }
            let kind = existing?.kind ?? (day.discovery.attachmentKind?.isEmpty == false ? day.discovery.attachmentKind : nil)
            guard let kind, !kind.isEmpty, day.discovery.holds(kind) || existing != nil else { break }
            wrote(writes.skipAttachment(kind: kind, id: id, version: existing?.version ?? version))
        case let .togglePlaybook(id, version, enabled):
            let existing = day.playbooks.first { $0.id == id }
            let kind = (day.discovery.playbookKind?.isEmpty == false ? day.discovery.playbookKind : nil) ?? existing?.kind
            guard let kind, !kind.isEmpty, day.discovery.holds(kind) || existing != nil else { break }
            wrote(writes.togglePlaybook(kind: kind, id: id, version: existing?.version ?? version, enabled: enabled))
        case let .callAttachmentFunction(attachmentID, actionID, callable, label, input):
            guard !callable.isEmpty else { break }
            guard state.linked.link?.signedIn == true else {
                out.append(.t3Dispatched(id: "\(attachmentID):\(actionID)", error: "You are signed out. Nothing was sent."))
                break
            }
            guard state.linked.link?.online != false else {
                out.append(.t3Dispatched(id: "\(attachmentID):\(actionID)", error: "You are offline. Nothing was sent."))
                break
            }
            let key = T3Dispatch.deterministicKey(
                callable: callable, primary: attachmentID, secondary: actionID, tertiary: nil, prompt: label)
            let dispatch = T3Dispatch(
                id: key, callable: callable, input: input, fallbackInput: nil,
                idempotencyKey: key, label: label)
            out.append(.t3Dispatching(dispatch))
        }

        if drafts != state.drafts { out.append(.drafted(drafts)) }
        if notes != state.notes, notes != Self.rolled(state.notes, at: now, today: day.today) || state.notes?.day != day.today {
            out.append(.noted(notes))
        }
        return out
    }

    private func startPrepExecution(
        taskID: String, prepID: String, onlyActionID: String?, payloads: [String: JSONObject],
        day: Day, state: State, writes: TodayWrites, now: Date, out: inout [Event]
    ) {
        let signedIn = state.linked.link?.signedIn == true
        let online = state.linked.link?.online != false
        guard let task = day.task(taskID), let brief = day.preps[task.path], brief.id == prepID else { return }
        if let active = state.prepRuns[taskID] {
            if case .counting = active.phase { return }
            if case .executing = active.phase { return }
        }
        let selected = onlyActionID.map { id in brief.actions.filter { $0.id == id } } ?? brief.actions
        guard !selected.isEmpty else { return }

        let runID = writes.writes.newID()
        func fail(_ message: String, edits: [String: JSONObject] = [:]) {
            let run = PrepRunDraft(
                runID: runID, prepID: brief.id, prepKind: brief.kind, prepVersion: brief.version,
                taskID: taskID, actionID: onlyActionID, phase: .failed(message), steps: [], edits: edits)
            out.append(.prepStarting(run))
        }

        guard signedIn else {
            fail("You are signed out. Nothing was sent.")
            return
        }
        guard online else {
            fail("You are offline. Nothing was sent.")
            return
        }

        var steps: [PrepExecutionStep] = []
        var diffByAction: [String: JSONObject] = [:]
        var needsCountdown = false

        for action in selected {
            guard let descriptor = day.discovery.actionFunctions?[action.callable] else {
                fail("Function \(action.callable) is not installed in this repository.")
                return
            }
            var merged = action.payload
            if let override = payloads[action.id] {
                for (key, value) in override {
                    if case let .string(text) = value,
                        text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
                        descriptor.arguments.first(where: { $0.name == key })?.required != true
                    {
                        merged[key] = nil
                    } else if case .null = value {
                        merged[key] = nil
                    } else {
                        merged[key] = value
                    }
                }
            }

            if let validationError = Self.validatePrepPayload(merged, against: descriptor) {
                fail(validationError)
                return
            }

            var diff = JSONObject()
            for (key, value) in merged {
                if action.payload[key] != value { diff[key] = value }
            }
            for (key, oldValue) in action.payload where merged[key] == nil && oldValue != .null {
                diff[key] = .null
            }
            if !diff.isEmpty { diffByAction[action.id] = diff }

            if descriptor.requiresCountdown { needsCountdown = true }
            steps.append(
                PrepExecutionStep(
                    actionID: action.id, label: action.label, callable: action.callable, payload: merged, idempotencyKey: writes.writes.newID()))
        }

        if needsCountdown {
            let run = PrepRunDraft(
                runID: runID, prepID: brief.id, prepKind: brief.kind, prepVersion: brief.version,
                taskID: taskID, actionID: onlyActionID, phase: .counting(until: now.addingTimeInterval(ReplyDraft.countdown)),
                steps: steps, edits: diffByAction)
            out.append(.prepCounting(run))
        } else {
            let run = PrepRunDraft(
                runID: runID, prepID: brief.id, prepKind: brief.kind, prepVersion: brief.version,
                taskID: taskID, actionID: onlyActionID, phase: .executing,
                steps: steps, edits: diffByAction)
            out.append(.prepStarting(run))
        }
    }

    private static func validatePrepPayload(_ payload: JSONObject, against descriptor: FunctionDescriptor) -> String? {
        for arg in descriptor.arguments {
            let val = payload[arg.name]
            let present: Bool =
                switch val {
                case nil, .some(.null): false
                case let .some(.string(text)): !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                case let .some(.array(items)): !items.isEmpty
                default: true
                }
            if arg.required && !present { return "\(arg.name) is required." }
            if !arg.enumValues.isEmpty, case let .some(.string(text)) = val,
                !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
                !arg.enumValues.contains(text)
            {
                return "Invalid choice '\(text)' for \(arg.name)."
            }
        }
        return nil
    }

    private func dispatchT3(
        callable: String,
        label: String,
        baseInput: JSONObject,
        primaryKey: String,
        prompt: String,
        taskID: String?,
        listID: String?,
        day: Day,
        state: State,
        out: inout [Event], workVersion: Int? = nil
    ) {
        let key = T3Dispatch.deterministicKey(
            callable: callable, primary: primaryKey, secondary: taskID, tertiary: listID, prompt: prompt)
        guard state.linked.link?.signedIn == true else {
            out.append(.t3Dispatched(id: key, error: "You are signed out. Nothing was sent."))
            return
        }
        guard state.linked.link?.online != false else {
            out.append(.t3Dispatched(id: key, error: "You are offline. Nothing was sent."))
            return
        }
        let descriptor = day.discovery.actionFunctions?[callable]
        let declaredArgs = Set(descriptor?.arguments.map(\.name) ?? [])
        let normTask = taskID.flatMap { $0.isEmpty ? nil : ($0.contains("/") ? $0 : "\(TodayKinds.task)/\($0)") }
        let normList = listID.flatMap { $0.isEmpty ? nil : ($0.contains("/") ? $0 : "\(TodayKinds.list)/\($0)") }

        var input = baseInput
        var fallback: JSONObject?
        if descriptor != nil && !declaredArgs.isEmpty {
            if let normTask, declaredArgs.contains("task") { input["task"] = .string(normTask) }
            if let normList, declaredArgs.contains("list") { input["list"] = .string(normList) }
        } else {
            if let normTask { input["task"] = .string(normTask) }
            if let normList { input["list"] = .string(normList) }
            if input != baseInput { fallback = baseInput }
        }

        var dispatch = T3Dispatch(
            id: key, callable: callable, input: input, fallbackInput: fallback,
            idempotencyKey: key, label: label, taskID: taskID, listID: listID)
        dispatch.workVersion = workVersion
        out.append(.t3Dispatching(dispatch))
    }
}
