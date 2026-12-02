import Foundation
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateScreens

/// What each command of this part means, as events. A reply's send writes
/// nothing here: Send only starts the ten seconds, and what goes out after
/// them is the effects' (`StartEffects`). Opening a place, "Waiting on…"
/// and "Give it to me" take effect at once, through the outbox.
extension TodayApp {
    func events(for command: StartCommand, state: State, day: Day, engine: DayEngine, writes: TodayWrites, now: Date) -> [Event] {
        let signedIn = state.linked.link?.signedIn == true
        let online = state.linked.link?.online != false
        var out: [Event] = []
        func wrote(_ write: LocalWrite) {
            if !write.entries.isEmpty, write.entries.allSatisfy({ day.discovery.holds($0.kind) }) { out.append(.records(.wrote(write))) }
        }
        switch command {
        case let .reply(id):
            guard let task = day.task(id), task.isOpen || task.isProposed else { break }
            let target = engine.sendTarget(task)
            out.append(.start(.replyOpened(task: id, target: target, after: engine.replyPlace(task)?.ts, reads: signedIn && online)))
            // One that may have gone is looked for as the row opens, where a look can still read its thread.
            if signedIn, online, Self.doubts(state).contains(where: { $0.task == id && Self.looksAgain($0, state) }) {
                out.append(.start(.checking(task: id)))
            }
        case let .typed(id, text):
            guard day.task(id) != nil else { break }
            out.append(.start(.typed(task: id, text: text)))
        case let .send(id, text):
            guard let task = day.task(id), task.isOpen || task.isProposed else { break }
            let draft = state.starts.replies[id] ?? ReplyDraft()
            // One send at a time: a second press while one is on its way is the first.
            guard draft.phase == .writing else { break }
            let words = (text ?? draft.text).trimmingCharacters(in: .whitespacesAndNewlines)
            let target = engine.sendTarget(task)
            let refusal: String? =
                if words.isEmpty {
                    "There is nothing to send yet."
                } else if engine.doubt(task) != nil {
                    "An earlier reply may have gone. Look at the thread before you send another."
                } else if !signedIn {
                    "You are signed out. Not sent."
                } else if target == nil {
                    "This cannot be sent from here. Copy it and open the place."
                } else if !online {
                    // Nothing is queued for later: a reply goes now, to the thread as it stands now, or not at all.
                    "You are offline. Not sent, and nothing is queued."
                } else {
                    nil
                }
            guard refusal == nil, let target else {
                out.append(.start(.notSent(task: id, text: text, words: refusal ?? "Not sent.")))
                break
            }
            // How far the owner had read when they pressed: the newest message the row had shown, else the ask itself.
            let shown = ([engine.replyPlace(task)?.ts] + draft.shown.map(\.ts)).compactMap { $0 }.max(by: ReplyDraft.older)
            out.append(
                .start(.counting(task: id, ReplyDraft.Sending(receipt: writes.writes.newID(), target: target, text: words, since: now, shown: shown))))
        case let .stop(id):
            out.append(.start(.stopped(task: id)))
        case let .check(id):
            guard signedIn, online, Self.doubts(state).contains(where: { $0.task == id && Self.looksAgain($0, state) }) else { break }
            out.append(.start(.checking(task: id)))
        case let .didNotGo(id):
            guard let doubt = Self.doubts(state).first(where: { $0.task == id }), let draft = state.starts.replies[id] else { break }
            // The owner's to say once this device read the thread for this receipt, whole and late enough, and it
            // did not hold it; or, where no look can settle it, once they opened the thread from the row and
            // looked themselves (`ReplyDraft.ownWord`). Never on anything less.
            let missed = draft.checkFor == doubt.receipt.id && draft.notFoundAt != nil
            guard missed || draft.ownWord(for: doubt.receipt, reads: doubt.target != nil) else { break }
            // And only of one in `unknown`: a receipt still `sending` may be another device's, going out now.
            guard doubt.receipt.state == .unknown, let refused = Self.settle(doubt.receipt.id, StartWrites.refused(Receipt.saidNotGone), in: state)
            else { break }
            wrote(StartWrites.minted(refused, writes.writes.mint))
            out.append(.start(.notGone(task: id, receipt: doubt.receipt.id, text: doubt.receipt.text)))
        case let .went(id):
            // Only as the owner's own word after looking: where no look can settle it, and the thread was opened
            // from the row late enough for the reply to have been there.
            guard let doubt = Self.doubts(state).first(where: { $0.task == id }), let draft = state.starts.replies[id],
                draft.ownWord(for: doubt.receipt, reads: doubt.target != nil), Self.settle(doubt.receipt.id, StartWrites.saidWent(), in: state) != nil
            else { break }
            out.append(.start(.saidWent(task: id, receipt: doubt.receipt.id, at: now)))
        case let .open(id):
            guard let task = day.task(id) else { break }
            out.append(.start(.placeOpened(task: id, at: now)))
            wrote(viewed(task, day: day, writes: writes, now: now))
        case let .waitOn(id, name):
            // The owner's own word, at once: the correction's text is the person's name exactly as the thread or
            // the advice has it, so whoever reads it can tell when that person answers, and its own stamp is since
            // when. Never a name that was not offered: none is typed.
            guard let task = day.task(id), task.isOpen, engine.keepsWaiting, engine.waitingPeople(task).contains(name) else { break }
            wrote(writes.correction(subject: task.path, name, reason: Correction.waiting, id: writes.writes.newID()))
        case let .giveToMe(id):
            guard let task = day.task(id), engine.keepsWithMe, engine.personHold(task) != nil else { break }
            wrote(writes.correction(subject: task.path, DayEngine.withMeWords, reason: Correction.withMe, id: writes.writes.newID()))
        case let .stillOpen(id):
            // The owner's word that a task offered as done is not: a correction, and from now it is not offered.
            guard let task = day.task(id), engine.keepsReasons, engine.looksDone(task) else { break }
            wrote(writes.correction(subject: task.path, DayEngine.stillOpenWords, reason: Correction.stillOpen, id: writes.writes.newID()))
        case let .answer(id, answer):
            guard let task = day.task(id), task.isOpen || task.isProposed else { break }
            out.append(.start(.answerPicked(task: id, answer.flatMap { engine.replyAnswers(task).contains($0) ? $0 : nil })))
        case let .saveAnswer(id, words):
            let draft = state.starts.replies[id] ?? ReplyDraft()
            // Only while the field is the owner's: with a send on its way, or a reply that may have gone, the list is not there.
            guard let task = day.task(id), task.isOpen || task.isProposed, draft.phase == .writing, engine.doubt(task) == nil else { break }
            guard let answer = draft.answer, engine.replyAnswers(task).contains(answer) else { break }
            switch answer {
            case .notNow:
                // As "When" moves it to tomorrow, with one more deferral.
                guard let tomorrow = engine.whenOptions.first(where: { $0.id == "tomorrow" }) else { break }
                wrote(writes.move(task, to: tomorrow.notBefore))
            case .notMine:
                if task.isProposed {
                    // As "Not mine" on the suggested tasks' page: dismissed, its open steps with it.
                    let steps = engine.openSteps(task).map { writes.status($0, .abandoned) }
                    wrote(steps.isEmpty ? writes.answer(task, .notMine) : writes.together(task, steps: steps, then: writes.answer(task, .notMine)))
                } else {
                    wrote(writes.close(task, .abandoned, steps: engine.openSteps(task)))
                }
                if engine.keepsReasons {
                    wrote(writes.correction(subject: task.path, DayEngine.notMineWords, reason: Correction.notMine, id: writes.writes.newID()))
                }
            case .wrong:
                // As "Bad suggestion" on a suggestion: the words are a record of their own, and go to the assistant about
                // this task. With no words nothing is written, and the pick stays.
                let said = (words ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
                guard !said.isEmpty else { return out }
                wrote(writes.correction(subject: task.path, said, id: writes.writes.newID()))
                let subject = MossSubject.task(id)
                let exchange = Exchange(id: writes.writes.newID(), subject: subject, scope: subject.scope(on: day.today), question: said, at: now)
                out.append(.asked(exchange, message: Assistant.message(subject, said, day: day), context: Assistant.context(subject, day: day)))
            }
            out.append(.start(.answerPicked(task: id, nil)))
        }
        return out
    }

    /// The return point that says the owner looked at a task's place: one
    /// record a task, under the task's own id. A note there is the owner's
    /// words and is never written over, so where the device holds none
    /// this is a create alone, which the server refuses over a row it
    /// already keeps, and where it holds a mark it is changed on the
    /// version seen, which is refused if anything changed it since.
    func viewed(_ task: TaskItem, day: Day, writes: TodayWrites, now: Date) -> LocalWrite {
        let at = TodayWrites.stamp(now)
        switch day.starts.marks[task.id] {
        case nil:
            return writes.writes.create(
                TodayKinds.returnpoint, task.id, properties: ["record": TodayWrites.reference(task.path), "mark": "viewed", "at": at])
        case "note"?:
            return LocalWrite(entries: [])
        default:
            return writes.writes.edit(
                TodayKinds.returnpoint, task.id, properties: ["mark": "viewed", "at": at], seen: writes.version(TodayKinds.returnpoint, task.id))
        }
    }
}
