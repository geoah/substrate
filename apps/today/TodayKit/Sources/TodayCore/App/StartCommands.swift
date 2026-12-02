import Foundation
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateScreens

/// What each command of this part means, as events. A reply's send writes
/// nothing here: Send only starts the ten seconds, and what goes out after
/// them is the effects' (`StartEffects`). Opening a place and "Give it to
/// me" take effect at once, through the outbox.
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
            // One that may have gone is looked for as the row opens.
            if signedIn, online, Self.doubts(state).contains(where: { $0.task == id && $0.target != nil }) { out.append(.start(.checking(task: id))) }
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
                    "An earlier reply may have gone. Check the thread before you send another."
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
            guard signedIn, online, Self.doubts(state).contains(where: { $0.task == id && $0.target != nil }) else { break }
            out.append(.start(.checking(task: id)))
        case let .didNotGo(id):
            guard let doubt = Self.doubts(state).first(where: { $0.task == id }) else { break }
            // The owner's to say only once this device read the thread for this receipt, whole and late enough,
            // and it did not hold it. Where the thread cannot be read, nothing here can say it did not go.
            guard let draft = state.starts.replies[id], draft.checkFor == doubt.receipt.id, draft.notFoundAt != nil else { break }
            // And only of one in `unknown`: a receipt still `sending` may be another device's, going out now.
            guard doubt.receipt.state == .unknown, let refused = Self.settle(doubt.receipt.id, StartWrites.refused("You said it did not go."), in: state)
            else { break }
            wrote(StartWrites.minted(refused, writes.writes.mint))
            out.append(.start(.notGone(task: id, receipt: doubt.receipt.id, text: doubt.receipt.text)))
        case let .open(id):
            guard let task = day.task(id) else { break }
            out.append(.start(.placeOpened(task: id, at: now)))
            wrote(viewed(task, day: day, writes: writes, now: now))
        case let .giveToMe(id):
            guard let task = day.task(id), engine.keepsWithMe, engine.personHold(task) != nil else { break }
            wrote(writes.correction(subject: task.path, DayEngine.withMeWords, reason: Correction.withMe, id: writes.writes.newID()))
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
