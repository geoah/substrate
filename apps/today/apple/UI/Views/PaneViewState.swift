import Observation
import SwiftUI
import TodayCore

/// What the views keep to themselves: which lines are opened in place,
/// which pages are opened and which row of Next is selected, which of a
/// meeting's points to raise are ticked, which link of a meeting was said
/// to be not related a moment ago, what is typed into "Add or ask" until it
/// is sent and under "Bad suggestion" on a suggested task until its Save,
/// what was finished a moment ago and can still be taken back, whether what
/// is done is shown, and which projects and tasks have what they hold
/// folded away. None of it is a record; only the last two are kept across
/// launches.
@MainActor
@Observable
final class PaneViewState {
    var opened: Set<String> = []
    var ticked: Set<String> = []
    /// What is typed under "Bad suggestion", by the suggested task's id; and, under
    /// keys of their own (`replyKey`, `wrongKey`), what is typed into a
    /// reply's field and under "Wrong, and why".
    var words: [String: String] = [:]
    /// The mark of having gone to a task's place that each row was last
    /// opened for (`OpenedMark.at`), by the row's id: a row the owner came
    /// back to stands opened once for each time they went, and stays
    /// closed once they close it. The device keeps the last of them across
    /// launches, as the core keeps the place opened last: the system may
    /// end the app while the owner is at the place, and the row stands
    /// opened when they are back, once.
    private(set) var returnedTo: [String: Date] = [:]
    static let returnedKey = "today.returnedTo"
    /// What is typed into "Add or ask", until it is sent. The field is one
    /// field wherever it is drawn (under the day, at the bottom of a page
    /// that covers the day), so its words are kept here and not in each
    /// drawing of it: a page opened over the day shows what was typed under
    /// the day, and only one of the two is ever in the hierarchy.
    var typed = ""
    /// A field of a card or a page holds the keyboard: the day's own field,
    /// fixed at the bottom, steps aside so it does not cover what is typed.
    var writing = false
    /// The device asks for less motion: the screen says so, and what opens
    /// and closes here moves as `Motion` then says.
    var reduced = false

    /// How a panel moves when something here opens, closes or is finished.
    var motion: Animation { Motion.panel(still: reduced) }

    /// How a page or the day moves to a part of itself that was asked for:
    /// as a panel moves, and at once where the device asks for less motion.
    var scrolls: Animation? { reduced ? nil : motion }

    // MARK: The pages opened, and the row of Next that is selected

    /// The pages opened, the last on top: navigation is the views' own.
    var path: [TodayRoute] = []

    /// The rows a tap selects and does not open in place, as the day names
    /// them ("row:task:t-vendor"), in Next's order: Next's rows that have a
    /// page, while the window draws that page in a column beside the day
    /// (`Arrangement.next`, with two columns or three). None where a row
    /// opens in place, as on a phone. The screen says which they are
    /// (`selecting`).
    private(set) var selects: [String] = []

    /// The row of Next that was selected, as the day names it. It is kept
    /// while the window changes its columns and its arrangement, and while
    /// Next does not hold its row: a window that has the page column again
    /// shows the same row's page.
    var selected: String?

    /// How many times a row was selected: the screen then gives the page
    /// column back from a conversation that stands over it.
    private(set) var picked = 0

    /// The part of its page that a first step taken in a selected row
    /// asked for, until the page has brought it into view: the reply's
    /// field for Answer, the brief for Start a session. The row is in one
    /// column and its page in another, so the row says it here and the
    /// page's own part reads it.
    var sought: StartPart?

    /// The screen says which rows a tap selects, each time they change.
    func selecting(_ rows: [String]) {
        guard rows != selects else { return }
        let began = selects.isEmpty
        selects = rows
        // A row that stood open in place is what was being read: where the window gains the page column (a
        // fold opened), its page is the one that stands there.
        let reading = selected.map { opened.contains($0) } ?? false
        guard began, !reading, let open = rows.first(where: { opened.contains($0) }) else { return }
        selected = open
    }

    /// A row of Next is selected: its page stands in the page column, in
    /// the place of whatever was opened there. What a step asked for of
    /// the row selected before is asked for no more.
    func select(_ id: String) {
        sought = nil
        withAnimation(motion) {
            selected = id
            path.removeAll()
        }
        picked += 1
    }

    /// A first step that is taken in its row was chosen from the row's
    /// menu: Answer, Start a session. The row opens in place, as its own
    /// tap opens it. Where a tap selects the row instead, the step selects
    /// it too, and its page brings the part the step is taken in into view.
    func take(_ part: StartPart?, in row: String) {
        guard selects.contains(row) else { return toggle(row) }
        select(row)
        seek(part)
    }

    /// What is drawn open in place. A row a tap selects is a closed line
    /// while it is one, whatever was opened where rows open in place: that
    /// is kept, and is open again where they do.
    var inPlace: Set<String> { selects.isEmpty ? opened : opened.subtracting(selects) }

    // MARK: What is done, shown or hidden

    /// A key of its own: under the one before it ("today.showsDone") a
    /// device kept "shown" as what the day started with, and the line now
    /// starts closed on every device.
    static let showsDoneKey = "today.earlierShown"

    /// Whether "Earlier today" shows what is done. The device keeps the
    /// choice across launches, and it starts closed.
    private(set) var showsDone: Bool
    /// False for a drawing: its choice is its own and nothing is kept.
    private let keeps: Bool

    /// - Parameters:
    ///   - showsDone: a drawing's fixed choice; nil reads the one the device kept.
    ///   - folded: a drawing's folds; nil reads the ones the device kept.
    init(showsDone: Bool? = nil, folded: Set<String>? = nil) {
        keeps = showsDone == nil
        self.showsDone = showsDone ?? (UserDefaults.standard.object(forKey: Self.showsDoneKey) as? Bool ?? false)
        keepsFolds = folded == nil
        self.folded = folded ?? Set(UserDefaults.standard.stringArray(forKey: Self.foldedKey) ?? [])
        if keeps, let kept = UserDefaults.standard.dictionary(forKey: Self.returnedKey) as? [String: Double] {
            returnedTo = kept.mapValues { Date(timeIntervalSince1970: $0) }
        }
    }

    func show(done: Bool) {
        withAnimation(motion) { showsDone = done }
        if keeps { UserDefaults.standard.set(done, forKey: Self.showsDoneKey) }
    }

    // MARK: What a project or a task holds, folded away or shown

    private static let foldedKey = "today.folded"

    /// The folds the device keeps (`Disclosure.key`): what a project or a
    /// task holds is shown until it is folded away, and stays folded, on
    /// every page it is drawn on, across launches.
    private(set) var folded: Set<String>
    /// False for a drawing: its folds are its own and nothing is kept.
    private let keepsFolds: Bool

    func isFolded(_ key: String) -> Bool { folded.contains(key) }

    /// Folds what a record holds away, or shows it again.
    func fold(_ key: String, _ fold: Bool) {
        guard isFolded(key) != fold else { return }
        withAnimation(motion) {
            if fold { folded.insert(key) } else { folded.remove(key) }
        }
        if keepsFolds { UserDefaults.standard.set(folded.sorted(), forKey: Self.foldedKey) }
    }

    // MARK: Finishing, with a way back

    /// What was finished and can still be taken back (`Finishing`): the
    /// command of each waits here and is sent when its time is up.
    private(set) var finishing = Finishing()
    /// How many finishes began and how many were sent: what a haptic answers.
    private(set) var begun = 0
    private(set) var sent = 0
    /// A drawing's fixed instant: no clock runs, and a count stands where
    /// this puts it.
    var frozen: Date?

    /// What was sent a moment ago, by what it finishes: the thing stays
    /// drawn finished until the day follows (`followed`), so it is never
    /// seen open again between its command and its record.
    private var written: [String: TodayCommand] = [:]
    /// How long a thing stays drawn finished when the day does not follow.
    private static let patience: Duration = .seconds(12)
    /// What the day has followed and is moving out of its place.
    @ObservationIgnored private var leaving: Set<String> = []
    /// How long a thing takes to leave its place (`Motion`), and a little more.
    private static let leave: Duration = .milliseconds(700)

    private var deliver: @MainActor (TodayCommand) -> Void = { _ in }
    private var wake: Task<Void, Never>?
    /// Moved when a phase ends, so what reads a phase is drawn again.
    private var beat = 0

    private var now: Date { frozen ?? Date() }

    /// A command on its way from a view to the core: every command the
    /// day's screen sends goes through here (`PaneActions.send`). What
    /// finishes a thing waits where it can be taken back (`finish`); what
    /// keeps a thing takes back whatever waited to close it; what was
    /// typed under "Bad suggestion" goes with the Save it was typed above; and
    /// everything else goes at once.
    func send(_ command: TodayCommand, deliver: @escaping @MainActor (TodayCommand) -> Void) {
        // What was typed under "Bad suggestion" is the view's until its Save: it goes with that Save, and is the view's no more.
        guard case let .saveSuggested(ids, _) = command else { return finish(command, deliver: deliver) }
        let payload = words.filter { ids.contains($0.key) }
        for id in ids { words.removeValue(forKey: id) }
        deliver(.saveSuggested(ids, words: payload))
    }

    /// A control that finishes something was pressed: its command waits,
    /// and `deliver` is where it goes when its time is up. A command that
    /// finishes nothing goes at once. "Keep as a task" goes at once too,
    /// and whatever waited to close its task is taken back first
    /// (`TodayCommand.takesBack`): the choice that waited is never written
    /// over the task the owner just kept.
    func finish(_ command: TodayCommand, deliver: @escaping @MainActor (TodayCommand) -> Void) {
        self.deliver = deliver
        if let kept = command.takesBack {
            if written[kept] != nil { return }
            if finishing.command(kept) != nil { takeBack(kept) }
        }
        // What finishes nothing goes at once, and moves nothing that is drawn from what waits.
        guard command.finishing != nil else {
            if let key = command.immediateKey {
                guard written[key] == nil else { return }
                withAnimation(motion) { linger(key, command) }
            }
            return deliver(command)
        }
        // The control becomes its countdown, and the other way of finishing the thing steps back.
        guard withAnimation(motion, { finishing.begin(command, at: now) }) else { return deliver(command) }
        begun += 1
        announce(command)
        schedule()
    }

    /// A drawing's state: a finish that began at an instant, with no clock.
    func draw(_ command: TodayCommand, began: Date, at instant: Date) {
        frozen = instant
        finishing.begin(command, at: began)
    }

    /// It is taken back: nothing was written.
    func takeBack(_ key: String) {
        finishing.cancel(key)
        withAnimation(motion) { beat += 1 }
        schedule()
    }

    func isWritten(_ key: String) -> Bool {
        _ = beat
        return written[key] != nil
    }

    func phase(_ key: String) -> Finishing.Phase? {
        _ = beat
        return finishing.phase(key, at: now) ?? (written[key] == nil ? nil : .settled)
    }

    /// The command that waits for a thing: a control shows the count only
    /// for its own command, and the other way of finishing the thing waits.
    func waiting(_ key: String) -> TodayCommand? { finishing.command(key) ?? written[key] }

    /// How much of a thing's countdown is left, from 1 to 0.
    func left(_ key: String) -> Double { finishing.left(key, at: now) }

    /// A task's tick as it stands now. While another way of closing its
    /// row waits to be taken back (a choice of the row's menu), that
    /// choice stands in the tick's place under its own word: one control
    /// takes back whichever was chosen.
    func ticking(_ tick: ButtonPresentation, menu: [ButtonPresentation]) -> ButtonPresentation {
        guard let key = tick.command?.finishing, let waits = waiting(key), waits != tick.command else { return tick }
        let entry = menu.first { $0.command == waits }
        var other = tick
        other.command = waits
        other.title = entry?.title ?? tick.title
        // What a screen reader is told is the choice's as well, with its task.
        other.said = entry?.said ?? tick.said
        return other
    }

    /// The day was drawn again from its records. What was sent and is not
    /// among what can still be finished (`open`) is in the day now: it is
    /// leaving its place, and stays drawn finished while it does.
    func followed(open: Set<String>) {
        for (key, command) in written where !open.contains(key) && !leaving.contains(key) {
            leaving.insert(key)
            Task { [weak self] in
                try? await Task.sleep(for: Self.leave)
                guard let self else { return }
                self.leaving.remove(key)
                if self.written[key] == command { self.written[key] = nil }
            }
        }
    }

    /// The app is leaving the foreground, or the screen is going away:
    /// everything that waits is sent now. A finish is never lost.
    func flush() {
        wake?.cancel()
        wake = nil
        for command in finishing.flush() {
            if let key = command.finishing { linger(key, command) }
            deliver(command)
            sent += 1
        }
        beat += 1
    }

    private func schedule() {
        wake?.cancel()
        wake = nil
        guard frozen == nil, let next = finishing.next(after: now) else { return }
        wake = Task { [weak self] in
            try? await Task.sleep(for: .seconds(max(0, next.timeIntervalSinceNow) + 0.02))
            guard !Task.isCancelled else { return }
            self?.tick()
        }
    }

    /// A wait is over: what is due is sent. The clock calls it; a test calls it at an instant of its own.
    func tick() {
        let due = finishing.due(at: now)
        withAnimation(motion) { beat += 1 }
        for command in due {
            if let key = command.finishing { linger(key, command) }
            deliver(command)
            sent += 1
        }
        schedule()
    }

    /// A command just sent keeps its thing drawn finished until the day
    /// follows, or for a few seconds where it never does (the write was
    /// refused): then the thing is drawn as its records say.
    private func linger(_ key: String, _ command: TodayCommand) {
        written[key] = command
        Task { [weak self] in
            try? await Task.sleep(for: Self.patience)
            guard let self, self.written[key] == command else { return }
            withAnimation(self.motion) { self.written[key] = nil }
        }
    }

    /// A screen reader hears what the press began, and that it can be undone.
    private func announce(_ command: TodayCommand) {
        let what: String =
            switch command {
            case .log(_, false): "Skipped"
            case .notRelated: "Marked not related"
            case .row(_, .bad): "Marked a bad suggestion"
            case .row(_, .notMine): "Marked not mine"
            case .row: "Marked as won't do"
            default: "Marked done"
            }
        AccessibilityNotification.Announcement("\(what) in three seconds. The same button undoes it.").post()
    }

    // MARK: A reply, typed

    /// Where a task's reply is kept while it is typed.
    static func replyKey(_ task: String) -> String { "reply:" + task }
    /// Where what is typed under "Wrong, and why" is kept until its Save.
    static func wrongKey(_ task: String) -> String { "wrong:" + task }

    /// What stands in a task's reply field: what was typed here, else what
    /// the core kept of it (`ReplyCard.Field.text`).
    func reply(_ task: String, kept: String) -> String { words[Self.replyKey(task)] ?? kept }

    /// The reply field of a task, for a text field to write in.
    func replyField(_ task: String, kept: String) -> Binding<String> {
        Binding(get: { self.reply(task, kept: kept) }, set: { self.words[Self.replyKey(task)] = $0 })
    }

    /// Whether a reply has anything to send: Send is never drawn ready
    /// over an empty field, nor over spaces alone.
    static func sendable(_ text: String) -> Bool { !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    // MARK: A reply's field, while the microphone listens

    /// The replies whose field the microphone is listening for, by the
    /// task's id. While it listens, the field shows what is typed and
    /// what is being heard after it, and only the first is the owner's
    /// yet: what is heard joins the words when the listening ends, by the
    /// microphone's own tick. Until then Send and "Copy and open" are not
    /// ready, so what goes is exactly what the owner has finished.
    private(set) var listening: Set<String> = []
    /// The replies whose words are on their way, by the task's id: their
    /// field is locked on what goes, and takes nothing more.
    private var locked: Set<String> = []

    /// A reply's field began to listen, or stopped.
    func listens(_ task: String, _ listens: Bool) {
        guard listening.contains(task) != listens else { return }
        if listens { listening.insert(task) } else { listening.remove(task) }
    }

    /// Whether a reply is ready to go, by Send or by "Copy and open": it
    /// has words, and none of what its field shows is still being heard.
    func ready(_ text: String, for task: String) -> Bool { Self.sendable(text) && !listening.contains(task) }

    /// A reply's field was locked on the words that go, or is the
    /// owner's again. Locked, what was typed here is the core's from now
    /// (it gives the words back if the send is taken back), and any
    /// listening for the reply is over: the field's view cancels it, and
    /// nothing it hears afterwards is added (`heard`).
    func locks(_ task: String, _ locks: Bool) {
        guard locks else {
            locked.remove(task)
            return
        }
        locked.insert(task)
        words[Self.replyKey(task)] = nil
        listening.remove(task)
    }

    /// The listening ended by the microphone's tick: the field holds what
    /// was typed with what was heard after it. Not where a send of the
    /// reply began meanwhile: its words are on their way as they stood.
    /// - Returns: whether the words were taken.
    @discardableResult
    func heard(_ joined: String, for task: String) -> Bool {
        listening.remove(task)
        guard !locked.contains(task) else { return false }
        words[Self.replyKey(task)] = joined
        return true
    }

    // MARK: The replies on their way, wherever the owner is

    /// The cards on the screen that show a reply's send (why it did not
    /// go, where it goes, Send or its countdown with Stop), by the task's
    /// id. Each card names itself, so a row and its page that show the
    /// same reply are two. A card counts while that part of it is in the
    /// hierarchy, under nothing that covers it, and inside what its
    /// scroll view shows, or new there and not yet said to be outside it
    /// (`showsSend`).
    private var showing: [String: Set<UUID>] = [:]
    /// Those of them the system has said are inside what their scroll
    /// view shows.
    private var seeing: [String: Set<UUID>] = [:]
    /// Where each of those cards stands, as whoever draws it said
    /// (`CardPlace`). A card counts only while its place is on the screen
    /// (`lines`): the screen knows that the moment a tap changes it, and
    /// a card whose page was replaced is told only once its view has
    /// finished leaving, or never.
    private var placed: [UUID: CardPlace] = [:]
    /// The notice of each reply that the owner has had, by the task's id:
    /// drawn on the reply's card while that was on the screen, or put
    /// away from its line. It is not said again for that send.
    private(set) var noticed: [String: String] = [:]

    /// A card began to show a reply's send on the screen, or stopped.
    /// - Parameters:
    ///   - shown: the card shows the send. A card that has just appeared
    ///     is taken to, until the system says where it is: the send's
    ///     line is then never drawn beside its own card for a moment,
    ///     and nothing scrolls to make room for it.
    ///   - seen: the system has said that part of the card is inside what
    ///     its scroll view shows. Nil is as `shown` says.
    ///   - notice: why the reply's last send did not go, where the card
    ///     says so: seen there, the owner has had it.
    ///   - moving: the line this hides or brings is seen to leave or
    ///     arrive. False for what a card says as it first appears: a
    ///     screen first drawn with the card on it never had the line.
    func shows(
        send task: String, on card: UUID, in place: CardPlace? = nil, _ shown: Bool, seen: Bool? = nil, notice: String? = nil,
        moving: Bool = true
    ) {
        let seen = shown && (seen ?? true)
        var cards = showing[task] ?? []
        var sure = seeing[task] ?? []
        let changed = shown ? cards.insert(card).inserted : cards.remove(card) != nil
        let found = seen ? sure.insert(card).inserted : sure.remove(card) != nil
        let moved = shown && placed[card] != place
        let had = seen ? notice : nil
        // Found in view, a reply that was asked for is there: its card shows its send from here.
        let brought = seen && bringing[task] != nil
        guard changed || found || moved || brought || (had != nil && noticed[task] != had) else { return }
        withAnimation(moving ? motion : nil) {
            showing[task] = cards.isEmpty ? nil : cards
            seeing[task] = sure.isEmpty ? nil : sure
            placed[card] = shown ? place : nil
            if brought { bringing[task] = nil }
            if let had { noticed[task] = had }
        }
    }

    /// Whether a card that stands on the screen now shows a reply's send.
    /// - Parameter places: what the screen draws now; nil asks only
    ///   whether any card says so.
    func showsSend(of task: String, on places: ScreenPlaces?) -> Bool {
        guard let cards = showing[task] else { return false }
        guard let places else { return true }
        return cards.contains { card in placed[card].map { places.holds($0, open: inPlace) } ?? true }
    }

    /// The screen draws other places than it did: a card whose place is
    /// gone shows its send no more, whatever its view says or never
    /// says. A card of the same reply that comes later is another.
    func keep(on places: ScreenPlaces) {
        let gone = placed.filter { !places.holds($0.value, open: inPlace) }.map(\.key)
        guard !gone.isEmpty else { return }
        for card in gone { placed[card] = nil }
        for (task, cards) in showing {
            let left = cards.subtracting(gone)
            showing[task] = left.isEmpty ? nil : left
        }
        for (task, cards) in seeing {
            let left = cards.subtracting(gone)
            seeing[task] = left.isEmpty ? nil : left
        }
    }

    /// Whether a card on the screen shows a reply's send now.
    func showsSend(of task: String) -> Bool { showing[task] != nil }

    /// Whether the system has said that a card's part with a reply's send
    /// is inside what its scroll view shows now.
    func seesSend(of task: String) -> Bool { seeing[task] != nil }

    /// The replies the screen was asked to bring into view, by the task's
    /// id with the number of the asking: until a card of the reply is
    /// found in view, or for `bringTime` where none is.
    private var bringing: [String: Int] = [:]
    @ObservationIgnored private var asked = 0
    /// How long a reply that was asked for keeps its line away while no
    /// card of it is found in view. Its page brings it at once; were it
    /// ever not to, the send has its line again after this moment.
    static let bringTime: Duration = .seconds(1)

    /// A part of a task's page is asked to be brought into view
    /// (`sought`), by a first step taken in its row or by the line of a
    /// reply. A reply that is asked for has no line while it is brought:
    /// the page that brings it clears `sought` as it starts to scroll,
    /// before any card has said where it stands, so the asking is kept
    /// here until a card is found in view.
    func seek(_ part: StartPart?) {
        sought = part
        guard case let .reply(task)? = part else { return }
        asked += 1
        let asking = asked
        bringing[task] = asking
        Task { [weak self] in
            try? await Task.sleep(for: Self.bringTime)
            guard let self, self.bringing[task] == asking else { return }
            withAnimation(self.motion) { self.bringing[task] = nil }
        }
    }

    /// Since when each send's line has stood at the bottom of the window,
    /// as the line's own view says, by the task's id, with how many views
    /// draw it.
    private var standing: [String: (since: Date, views: Int)] = [:]
    /// How long a line has stood before the owner has seen it there.
    static let moment: TimeInterval = 0.25

    /// A send's line came onto the screen at the bottom of the window, or
    /// left it.
    func stands(line task: String, _ stands: Bool) {
        var entry = standing[task] ?? (since: Date(), views: 0)
        entry.views += stands ? 1 : -1
        standing[task] = entry.views > 0 ? entry : nil
    }

    /// Whether a view draws a send's line at the bottom of the window now.
    func lineStands(of task: String) -> Bool { standing[task] != nil }

    /// Whether a send's line has stood on the screen for more than a
    /// moment. A card that appears then does not take the line away
    /// before it is found in view: were it out of view, the line would be
    /// seen to leave and come back. With no line there, or one that is
    /// only now being drawn with the card (a screen's first drawing), the
    /// card is taken to show its send at once (`shows`).
    func lineStood(for task: String) -> Bool {
        standing[task].map { Date().timeIntervalSince($0.since) >= Self.moment } ?? false
    }

    /// The lines the screen draws of the replies on their way and of the
    /// ones that did not go (`PanePresentation.sends`): every one whose
    /// own card is not on the screen showing it, so a send is never
    /// without its Stop in view, and never has two. A line that did not
    /// go is drawn until the owner has had its notice: on its card, or by
    /// putting the line away.
    ///
    /// None for a reply the screen was asked to bring into view (`seek`):
    /// its card is what is about to be seen. Its page scrolls to the reply
    /// by the room it has, and a line still drawn at the bottom for that
    /// moment took some of it, so the reply came to rest higher than it
    /// should.
    /// - Parameters:
    ///   - covering: the lines stand on something that covers the window
    ///     (a sheet). No card under it is seen, so every send has its
    ///     line there.
    ///   - places: what the screen draws now (`ScreenPlaces`). A card
    ///     counts only while its place is among them, so a send has its
    ///     line in the very drawing in which its card's page is replaced
    ///     or its row closed. Nil counts every card that says it shows.
    func lines(of sends: [SendLine], covering: Bool = false, on places: ScreenPlaces? = nil) -> [SendLine] {
        sends.filter { line in
            if line.state == .notSent, noticed[line.id] == line.notice { return false }
            if bringing[line.id] != nil { return false }
            return covering || !showsSend(of: line.id, on: places)
        }
    }

    /// "Close", on a line that did not go: the owner has had its notice.
    func putAway(_ line: SendLine) {
        guard let notice = line.notice, noticed[line.id] != notice else { return }
        withAnimation(motion) { noticed[line.id] = notice }
    }

    /// The day was drawn again with these sends. A reply that is on its
    /// way again has no notice the owner has had: why its next send did
    /// not go is new, whatever its words. And a screen reader hears what
    /// each send did since the day was last drawn: nothing on the screen
    /// said so to it (`says`).
    /// - Parameters:
    ///   - before: the sends as the day had them until now.
    ///   - reply: the reply's card of a task as the day has it now.
    func followed(sends: [SendLine], after before: [SendLine], reply: (String) -> ReplyCard?) {
        for line in sends where line.state != .notSent && noticed[line.id] != nil { noticed[line.id] = nil }
        for words in says(of: sends, after: before, reply: reply) { AccessibilityNotification.Announcement(words).post() }
    }

    /// What a screen reader is told as the sends change: what `told`
    /// reads from the lines alone, and how a send that was with its
    /// provider ended. Such a send has no line any more, and for a moment
    /// its card does not say how it ended (its receipt is still on its
    /// way), so it is kept here and its card is asked again each time the
    /// day is drawn: that it went is said once its card says so, and that
    /// it may have gone is said once, in the card's own words.
    func says(of sends: [SendLine], after before: [SendLine], reply: (String) -> ReplyCard?) -> [String] {
        var said = Self.told(of: sends, after: before)
        for line in before where line.state == .sending && !sends.contains(where: { $0.id == line.id }) { settling[line.id] = Settling(line: line) }
        for line in sends { settling[line.id] = nil }
        for (task, waits) in settling.sorted(by: { $0.key < $1.key }) {
            guard let card = reply(task) else { continue }
            switch card.state {
            case .sent:
                said.append(Self.sent(waits.line))
                settling[task] = nil
            case .doubt:
                guard !waits.doubted, let doubt = card.doubt else { continue }
                said.append([doubt.line, waits.line.goes.map { $0 + "." }].compactMap { $0 }.joined(separator: " "))
                settling[task]?.doubted = true
            // It is the owner's to write again: a notice, where there is one, was said from its line.
            case .writing, .counting, .sending:
                settling[task] = nil
            }
        }
        return said
    }

    /// A send that left its line while with its provider, until its card
    /// says how it ended.
    private struct Settling {
        var line: SendLine
        /// That it may have gone was said.
        var doubted = false
    }

    @ObservationIgnored private var settling: [String: Settling] = [:]

    /// What a screen reader is told when the sends change, in the order
    /// the sends began: that a reply's ten seconds began, with the way
    /// back; that a send did not go, with why and where it was to go; and
    /// that one was taken back by its Stop. That one went is said once
    /// its card says so (`sent`).
    static func told(of sends: [SendLine], after before: [SendLine]) -> [String] {
        var out: [String] = []
        for line in sends {
            let was = before.first { $0.id == line.id }
            switch line.state {
            case .counting where was?.state != .counting:
                out.append(["Sending your reply in ten seconds.", line.goes.map { $0 + "." }, "Stop takes it back."].compactMap { $0 }.joined(separator: " "))
            case .notSent where was?.notice != line.notice:
                out.append([line.notice, line.goes.map { $0 + "." }].compactMap { $0 }.joined(separator: " "))
            default: break
            }
        }
        // Stop: the line of a send that was counting is gone, and nothing says why it would not have gone.
        for line in before where line.state == .counting && !sends.contains(where: { $0.id == line.id }) {
            out.append(["Your reply was taken back. Nothing was sent.", line.goes.map { $0 + "." }].compactMap { $0 }.joined(separator: " "))
        }
        return out
    }

    /// What a screen reader is told of a reply that went.
    static func sent(_ line: SendLine) -> String {
        ["Your reply was sent.", line.goes.map { $0 + "." }].compactMap { $0 }.joined(separator: " ")
    }

    /// The reply a line asked to see, until the day's screen has shown
    /// it: its task's page, with the reply brought into view. A line may
    /// stand where the day's screen is not (a sheet over the window), so
    /// it asks here and the screen follows.
    struct Wanted: Equatable {
        var task: String
        /// One more for every asking, so the same reply asked for twice is two.
        var number: Int
    }

    private(set) var wanted: Wanted?
    @ObservationIgnored private var wants = 0

    func want(reply task: String) {
        wants += 1
        wanted = Wanted(task: task, number: wants)
    }

    // MARK: A send's countdown

    /// How much of a send's ten seconds is left, from 1 to 0
    /// (`ReplyCard.Countdown`). The wait is the core's, which sends when
    /// it ends and takes the send back on a tap: the screen only draws how
    /// far it has run, by its own clock or, in a drawing, at the fixed
    /// instant.
    func left(of countdown: ReplyCard.Countdown, at instant: Date? = nil) -> Double { countdown.left(at: instant ?? now) }

    /// How long a send's countdown still runs: what its drain is animated over.
    func remains(of countdown: ReplyCard.Countdown, at instant: Date? = nil) -> TimeInterval {
        max(0, countdown.ends.timeIntervalSince(instant ?? now))
    }

    /// The line a send's countdown says now: "Sending in 7 seconds".
    func line(of countdown: ReplyCard.Countdown, at instant: Date? = nil) -> String { countdown.line(at: instant ?? now) }

    // MARK: Coming back

    /// A row whose task's place the owner went to stands opened when they
    /// are back: once for each time they went. True the first time a mark
    /// is seen for a row, which is then opened; a row closed by hand after
    /// that stays closed. Where a tap selects the row, it is selected: its
    /// page, which says when they went, stands in the page column.
    /// - Parameter moving: the mark arrived while the row was on the
    ///   screen, so the row is seen to open. False where the day is first
    ///   drawn with the mark: the row stands opened at once, with nothing
    ///   to move from.
    @discardableResult
    func cameBack(to row: String, mark: Date, moving: Bool = true) -> Bool {
        guard returnedTo[row] != mark else { return false }
        returnedTo[row] = mark
        // One place is the one opened last: the device keeps that one mark.
        if keeps { UserDefaults.standard.set([row: mark.timeIntervalSince1970], forKey: Self.returnedKey) }
        let move: Animation? = moving ? motion : nil
        if selects.contains(row) {
            // A conversation that stands over the page column stays: nothing was tapped.
            if selected != row || !path.isEmpty {
                withAnimation(move) {
                    selected = row
                    path.removeAll()
                }
            }
        } else if !opened.contains(row) {
            withAnimation(move) { _ = opened.insert(row) }
        }
        return true
    }

    func isOpen(_ id: String) -> Bool { opened.contains(id) && !selects.contains(id) }

    /// Opens what is closed and closes what is open, in place, and it is
    /// seen to move: every panel of the day opens through here. A row of
    /// Next whose page the window draws beside the day is selected instead
    /// (`selects`): its tap comes through here as every row's does.
    func toggle(_ id: String) {
        guard !selects.contains(id) else { return select(id) }
        withAnimation(motion) {
            if opened.contains(id) { opened.remove(id) } else { opened.insert(id) }
        }
    }

    /// Opens a line that holds rows of its own, or closes it, in one move:
    /// the line that says Next holds more (`PanePlace.moreID`). What it
    /// holds is drawn only while it is open, so a row opened in place
    /// behind it is closed with it. Left marked open, the row's card would
    /// count as on the screen with nothing of it drawn, a reply counting
    /// on it would have no Stop anywhere until its view said it had gone,
    /// and the row would arrive opened if it later became one of Next's
    /// own.
    /// - Parameter rows: the rows the line holds, as the day names them.
    func toggle(_ id: String, holding rows: [String]) {
        withAnimation(motion) {
            if opened.contains(id) {
                opened.remove(id)
                opened.subtract(rows)
            } else {
                opened.insert(id)
            }
        }
    }

    /// The same, and what gives way to it closes in the same move.
    func toggle(_ id: String, closing other: String?) {
        guard !selects.contains(id) else { return select(id) }
        withAnimation(motion) {
            if let other { opened.remove(other) }
            if opened.contains(id) { opened.remove(id) } else { opened.insert(id) }
        }
    }

    func open(_ id: String) -> Binding<Bool> {
        Binding(
            get: { self.isOpen(id) },
            set: { open in
                // A row a tap selects is selected by whatever opens it, and is not closed: another is selected.
                guard !self.selects.contains(id) else {
                    if open { self.select(id) }
                    return
                }
                withAnimation(self.motion) {
                    if open { self.opened.insert(id) } else { self.opened.remove(id) }
                }
            })
    }

    /// A point to raise is ticked, or the tick is taken off.
    func tick(_ id: String) {
        withAnimation(motion) {
            if ticked.contains(id) { ticked.remove(id) } else { ticked.insert(id) }
        }
    }
}

/// The part of an opened task that a first step is taken in: what the
/// step, taken from its row's menu, brings into view on the task's page,
/// and what stays in view while its field has the keyboard.
enum StartPart: Hashable, Sendable {
    /// The reply to what the task was made from: its field, where the
    /// words go and its Send. By the task's id.
    case reply(String)
    /// The brief for an agent session, with what starts one. By the
    /// task's id.
    case brief(String)

    /// What its place is drawn under, for the scroll view around it
    /// (`ScrollPlace`).
    var anchor: String {
        switch self {
        case let .reply(task): "start:reply:" + task
        case let .brief(task): "start:brief:" + task
        }
    }
}

/// The head of a row that opens in place: a button over the whole line,
/// ending with a down chevron that is up while it is open.
struct OpensInPlace<Label: View>: View {
    var id: String
    /// Said to VoiceOver with the label.
    var hint = "Opens in place"
    @ViewBuilder var label: () -> Label

    @Environment(PaneViewState.self) private var state

    var body: some View {
        Button {
            state.toggle(id)
        } label: {
            HStack(alignment: .top, spacing: 8) {
                label().frame(maxWidth: .infinity, alignment: .leading)
                RowChevron(turn: state.isOpen(id) ? .open : .closed).padding(.top, 2)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityHint(state.isOpen(id) ? "Closes" : hint)
    }
}

/// One line that says how many things it holds and opens in place to
/// them: its words, and at its trailing edge the arrow of what opens in
/// place, at the middle of the words' first line however far they run
/// (`FirstLineMark`), down while closed and turned up while open. The
/// whole line is its button, a whole target tall.
struct OpensToList<Label: View>: View {
    var id: String
    /// The font of the words, which the arrow stands beside.
    var font: Font
    @ViewBuilder var label: () -> Label

    @Environment(PaneViewState.self) private var state
    @Environment(\.sizes) private var sizes

    var body: some View {
        Button {
            state.toggle(id)
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: sizes.row.controlGap) {
                label().frame(maxWidth: .infinity, alignment: .leading)
                FirstLineMark(width: sizes.row.chevron, font: font) {
                    RowChevron(turn: state.isOpen(id) ? .open : .closed)
                }
            }
            .frame(minHeight: sizes.target)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityHint(state.isOpen(id) ? "Hides them" : "Shows them in place")
    }
}

/// A field of a card or a page while it holds the keyboard: the day's own
/// field steps aside. A scroll puts the keyboard away, as everywhere in
/// the app; a bar of its own over the keyboard would cover the field.
private struct Writes: ViewModifier {
    var focused: Bool

    @Environment(PaneViewState.self) private var state

    func body(content: Content) -> some View {
        content
            .onChange(of: focused) { _, now in withAnimation(state.motion) { state.writing = now } }
            .onDisappear { if focused { state.writing = false } }
    }
}

extension View {
    func writes(_ focused: Bool) -> some View { modifier(Writes(focused: focused)) }
}
