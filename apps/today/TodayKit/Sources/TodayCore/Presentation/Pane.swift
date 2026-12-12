import Foundation

/// The pane: the day, from top to bottom. The bar, then its parts, each
/// in the order it is drawn: what stands above the named parts, which has
/// no name; Updates; Next; and Today. Nothing stands between them. A
/// named part is drawn under its head (`PartHead`), and the three are
/// drawn the same way. Only what cannot wait stands above the named
/// parts, what came in is Updates', and everything that has its time in
/// the day is Today's. On one column the parts follow each other
/// (`items`); a window with the room may draw Next and Today side by
/// side, and reads the parts for it. Then the field, and over it what is
/// said wherever the owner is: the assistant's answer, and the replies on
/// their way (`sends`).
public struct PanePresentation: Codable, Equatable, Sendable {
    /// The bar: the date and "Projects". A view puts Settings at its end
    /// where the system gives the app no menu for it.
    public var bar: BarPresentation
    /// What stands above the named parts, and nothing else does: what
    /// cannot wait; and a meeting that is on or starts within ten minutes,
    /// with what is owed at it directly above it, as the rows Next would
    /// have held.
    public var above: [PaneItem]
    /// Updates: everything that came in since the owner stopped the day
    /// before, by project, as a named part of its own between what stands
    /// above and Next: its head and at most three rows. Nil where nothing
    /// came in and nothing marked urgent waits.
    public var updates: UpdatesPresentation?
    /// Next: "Plan the day" first, while today's plan is not saved; at
    /// most seven things to work on, each with why; where more have a
    /// reason to be there, one line that opens in place to them; and the
    /// line of what looks done. What is owed at a
    /// meeting that is on or about to start is not among its rows: it
    /// stands above that meeting (`above`), and is listed once.
    public var next: NextPresentation
    /// Today, the day's last part: its timeline (`TodayPart`), and on its
    /// head the way back into today's plan once that is saved. The
    /// priorities are no thing of the day: the list of projects has the
    /// way to them (`ProjectsPage.priorities`).
    public var today: TodayPart
    public var ground: Ground
    public var composer: ComposerPresentation
    /// The answer to what was typed into the field, in place over it.
    public var answer: AnswerCard?
    /// The replies on their way and the ones whose last send did not go,
    /// in the order the sends began: what a view says at the bottom of
    /// the window of a send whose own card is not on the screen
    /// (`SendLine`). Empty on most days, at most moments.
    public var sends: [SendLine]
    /// The id of what leads the day, which a widget says first: what
    /// cannot wait, else a meeting that is on or about to start, else a
    /// routine that is due, else the first thing to act on in the order
    /// drawn. Nothing but what cannot wait is drawn in full for it.
    public var lead: String?
    /// Said once when nothing is in the repository to draw a day from.
    public var empty: String?

    public init(
        bar: BarPresentation, above: [PaneItem] = [], next: NextPresentation = NextPresentation(), today: TodayPart = TodayPart(),
        ground: Ground, composer: ComposerPresentation = ComposerPresentation(), answer: AnswerCard? = nil, lead: String? = nil,
        empty: String? = nil, sends: [SendLine] = [], updates: UpdatesPresentation? = nil
    ) {
        self.bar = bar
        self.above = above
        self.updates = updates
        self.next = next
        self.today = today
        self.ground = ground
        self.composer = composer
        self.answer = answer
        self.sends = sends
        self.lead = lead
        self.empty = empty
    }

    /// Every thing of the day in the one order it is drawn in on one
    /// column: what stands above the named parts, the rows of Updates,
    /// Next's rows and its lines, Today's lines.
    public var items: [PaneItem] { above + (updates?.items ?? []) + next.items + today.items }

    /// The rows of the things to work on, in the order drawn, wherever
    /// each stands: what is owed at a meeting that is on or about to
    /// start, which stands above that meeting; then Next's own, the plan's
    /// first while it leads (`NextPresentation.listed`); then what the
    /// line under them opens to (`NextPresentation.more`). A window that
    /// shows a row's page beside the day selects among these: the plan's
    /// row has the plan's page, as every row that opens a page has that
    /// page. Above Next no other row is a task's or a suggested one's
    /// that opens where it stands: what cannot wait is drawn in full
    /// (`Row.State.now`).
    public var nextRows: [Row] {
        let owed = above.compactMap { item -> Row? in
            guard case let .row(row) = item, row.state == .next else { return nil }
            switch row.body {
            case .task, .heard: return row
            default: return nil
            }
        }
        return owed + next.listed + (next.more?.rows.map(\.row) ?? [])
    }
}

/// One thing of the day.
public enum PaneItem: Codable, Equatable, Sendable, Identifiable {
    /// One project's updates, a row of the part named Updates: it opens in
    /// place to that project's new items.
    case update(UpdateRow)
    /// What is done, folded into one line with a count.
    case earlier(EarlierPresentation)
    /// A row: a thing of Next, a routine, what was not logged yesterday,
    /// the plan, something urgent, the wrap. A line that opens in place,
    /// or opens a page where `trailing` says so. What cannot wait
    /// (`state == .now`) is drawn in full.
    case row(Row)
    /// A meeting on its own line. Meetings that share time are lines tied
    /// to each other (`MeetingRow.tie`).
    case meeting(MeetingRow)
    /// The assistant asks where something flagged High goes when the next
    /// meeting cuts it short.
    case unfinished(UnfinishedCard)
    /// One line that stands for more: it opens a page, or opens in place.
    case line(DayLine)
    /// One quiet line.
    case note(NoteLine)
    /// The line that says now, in Today's timeline: between what is still
    /// open and was due before now and what comes after now.
    case now(NowLine)

    public var id: String {
        switch self {
        case let .update(row): "update:" + row.id
        case .earlier: "earlier"
        case let .row(row): "row:" + row.id
        case let .meeting(meeting): "meeting:" + meeting.id
        case let .unfinished(card): "unfinished:" + card.id
        case let .line(line): "line:" + line.id
        case let .note(note): "note:" + note.id
        case .now: "now"
        }
    }
}

/// The line that says now, in Today's timeline: one thin line across the
/// list, with the time on it. It stands between the last thing that is
/// still open and was due before now (a routine of the morning that was
/// never logged) and the first thing that comes after now, and so says why
/// what stands above it is there: it is before now, and open. It is drawn
/// only where something open is before it and something is after it. It
/// is one thing of the day under one id: as the minute changes its time
/// counts on where it stands, and as a routine's time passes it moves down
/// the list.
public struct NowLine: Codable, Equatable, Hashable, Sendable {
    /// The time as it is said everywhere: "13:04".
    public var time: String
    /// What a screen reader hears: "Now, 13:04".
    public var said: String

    public init(time: String, said: String) {
        self.time = time
        self.said = said
    }
}

public struct NoteLine: Codable, Equatable, Hashable, Sendable, Identifiable {
    public var id: String
    public var text: String
    /// A way back to what the line names: "Open".
    public var button: ButtonPresentation?

    public init(id: String, text: String, button: ButtonPresentation? = nil) {
        self.id = id
        self.text = text
        self.button = button
    }
}

/// Today: the day's last named part, and its timeline. On its head, once
/// today's plan is saved, the way back into the plan (`door`). Under its
/// head, in the order drawn: what yesterday left, while it is unanswered ("Not
/// logged yesterday"); what is done today, one closed line that opens in
/// place ("Earlier today, 13 tasks and 4 routines done"); "Reading the
/// calendar…" while the day's meetings are not read; then everything
/// still open in time order, the routines not logged at the time each is
/// due and the rest of today's meetings, each its own line, with what the
/// assistant asks about something a meeting cuts short directly above
/// that meeting, and the line that says now between what was due before
/// now and what comes after it (`NowLine`); and "Close the day", the
/// day's last line.
public struct TodayPart: Codable, Equatable, Sendable {
    /// "Today": the part's name, on its head.
    public var title: String
    /// The door on its head, "Plan": it opens the page of today's plan,
    /// which says when it was saved and what it holds, so the plan can be
    /// changed. Nil until the plan is saved: "Plan the day" leads Next
    /// until then (`NextPresentation.plan`).
    public var door: ButtonPresentation?
    /// Its lines, in the order drawn.
    public var items: [PaneItem]

    public init(title: String = "Today", door: ButtonPresentation? = nil, items: [PaneItem] = []) {
        self.title = title
        self.door = door
        self.items = items
    }

    /// The part's head: its name and its door. A view draws it wherever
    /// the part has a door or holds anything, and no name over nothing.
    public var head: PartHead { PartHead(title, door: door) }
}

/// The head of a named part of the day ("Next", "Today"): its name, and at
/// the end of the name's line the one door to all the part holds, a
/// button that opens a page ("All tasks, 80"). Every part that has a name
/// has this head and no other, so the parts of the day are told apart in
/// one way; a part with no list elsewhere has no door.
public struct PartHead: Codable, Equatable, Hashable, Sendable {
    /// The part's name: a noun, said once.
    public var title: String
    /// The door at the line's end: a button with `opens` set. Nil where
    /// the part has no list elsewhere.
    public var door: ButtonPresentation?

    public init(_ title: String, door: ButtonPresentation? = nil) {
        self.title = title
        self.door = door
    }
}

// MARK: The bar

/// The bar on top of the day: the date, and "Projects".
public struct BarPresentation: Codable, Equatable, Hashable, Sendable {
    /// "Thursday 19 November", and "Thu 19 Nov" where that does not fit.
    public var date: String
    public var dateShort: String
    /// "Projects", which opens the list of projects.
    public var projects: ButtonPresentation

    public init(
        date: String, dateShort: String, projects: ButtonPresentation = ButtonPresentation("Projects", role: .quiet, opens: .projects)
    ) {
        self.date = date
        self.dateShort = dateShort
        self.projects = projects
    }
}

// MARK: Rows

/// One row of the day. Closed it is its glyph and its title, cut at two
/// lines of its own, one line under it, and what ends it (`trailing`). A
/// routine's row of Today has when it is due before its title
/// (`time`). A thing of Next says its project before that line
/// (`project`), the two as one paragraph that may run to a second line.
/// Its first step (`step`) is no button on the closed row: a tap opens the
/// row, where the step is taken, and the row's menu offers it first. A
/// suggested task is a task's row with the assistant's mark for its glyph.
/// Its people and its state words are in its card. Open, the same head
/// with `body` under it. A row whose `state` is `.now` is drawn open and
/// larger, with no close button. A task's row, a suggested one's too, has
/// a menu behind a long press (`menu`).
public struct Row: Codable, Equatable, Sendable, Identifiable {
    public enum State: String, Codable, Hashable, Sendable {
        /// Drawn in full without being asked: what cannot wait.
        case now
        /// A line of the day, which opens where it stands.
        case next
        /// Finished today, done or skipped: a closed row of what is done
        /// ("Earlier today"), crossed out, whose filled tick takes it back.
        case done
    }

    /// What ends a closed row.
    public enum Trailing: Codable, Equatable, Hashable, Sendable {
        /// A task, a suggested task of Next or a routine: the tick icon
        /// button. Open, it finishes the thing (a view counts down first,
        /// `Finishing`); filled, on a row that is done, it takes that back
        /// at once. A suggested task's answers it "Done". A task's
        /// flag is not here: it is changed from the opened row.
        case tick(ButtonPresentation)
        /// It opens a page: a right chevron, and a tap on the row opens it.
        case page(TodayRoute)
        /// Everything else opens in place: a down chevron.
        case opens
        /// Nothing ends it and a tap opens nothing: a routine whose logs
        /// are not read yet, which is not known to be open.
        case waits
    }

    public var id: String
    public var glyph: Glyph
    public var title: String
    /// A step of a task that is drawn on its own: the task it is a step of,
    /// "In Triage the Vigil findings". A closed row that names its
    /// project says it after the project, on that line (`project`), and a
    /// view does not draw it a second time on a line of its own.
    public var context: String?
    /// Why it matters now, or what it holds: one line, a fragment. On a
    /// row that says its project it follows the project's name, in one
    /// paragraph.
    public var line: String?
    /// The row's card says `line` again once it is opened: who asked and
    /// when stand over the quoted ask, in the brief drawn in full, or in
    /// the card's own line of who waits. A view then draws the opened
    /// row's head without the line, so the reason is said once.
    public var lineInCard: Bool
    public var stripe: Stripe
    public var state: State
    public var chips: Chips
    public var trailing: Trailing
    public var body: RowBody
    /// The project a thing of Next is on, said on its closed row before
    /// its reason: its tile and its own name, never its path. Nil on no
    /// project, and only there. A step that stands as itself says the task
    /// it is a step of after the name: "Security hardening, in Triage the
    /// Vigil findings".
    public var project: ProjectChip?
    /// The first step of a thing of Next: where it starts. A closed row
    /// draws no button for it (a tap opens the row, and the button and the
    /// project's name cost every row a line): the opened row holds the
    /// step as its own worded button, and `menu` offers it first. It is
    /// never what ends the row: a task's row keeps its tick on its first
    /// line, so it can always be marked done.
    public var step: FirstStep?
    /// What a long press on the row offers, as the system's own menu (a
    /// right click on a Mac, a screen reader's actions): each entry's word
    /// and what it does, in the order drawn. First the row's first step,
    /// where it has one, in the step's own words ("Answer Lena", "Start a
    /// session", "Open in Slack": `stepEntry`). Then a task's Done and
    /// Won't do; a suggested task's Keep as a task, Done, Won't do, Bad
    /// suggestion, and Not mine where the repository keeps that word. A
    /// session's row offers its step alone. Empty on every other row that
    /// is no task's: a routine's, the plan's, the wrap's.
    public var menu: [ButtonPresentation]
    /// What stands where a task's project stands on a row that is on no
    /// project and is somewhere all the same: a session's row says what
    /// runs it and where, "Claude Code on studio". Nil on every task's row.
    public var place: String?
    /// When a routine is due, "07:30", written as a meeting's line writes
    /// its start. A closed row draws it before its title, in the column
    /// the day's times stand in, so a routine among meetings stands on
    /// their grid: glyph, time, name. Set on a routine's row of Today.
    /// Nil on every other row, and on a routine's row where there are no
    /// times: what is done today, what was not logged yesterday.
    public var time: String?

    public init(
        id: String, glyph: Glyph, title: String, context: String? = nil, line: String? = nil, stripe: Stripe = .none, state: State,
        chips: Chips = .none, trailing: Trailing = .opens, body: RowBody, project: ProjectChip? = nil, step: FirstStep? = nil,
        menu: [ButtonPresentation] = [], lineInCard: Bool = false, place: String? = nil, time: String? = nil
    ) {
        self.id = id
        self.glyph = glyph
        self.title = title
        self.context = context
        self.line = line
        self.stripe = stripe
        self.state = state
        self.chips = chips
        self.trailing = trailing
        self.body = body
        self.project = project
        self.step = step
        self.menu = menu
        self.lineInCard = lineInCard
        self.place = place
        self.time = time
    }
}

public extension Row {
    /// What a screen reader is told a suggested task's row is, where the
    /// eye has the assistant's mark for its glyph: "Suggested task".
    static let suggestedTask = "Suggested task"

    /// A task's steps, which a closed row unfolds under its head.
    var steps: Steps? {
        if case let .task(card) = body { card.steps } else { nil }
    }

    /// What the row says under its name where its time is not drawn
    /// before the name: an opened routine's head, a widget's line. A
    /// routine that says nothing else there says when it is due, "At
    /// 07:30", as its closed row did while the day had no time column.
    var lineWithTime: String? { line ?? time.map { "At \($0)" } }

    /// The entry of the row's menu that takes its first step, where the
    /// menu has one: the entry a screen reader is told as the step is
    /// (`FirstStep.label`). A view acts on every entry as on any button,
    /// and on this one as the step's own button did: a step that is taken
    /// in the row (`FirstStep.opensRow`) opens the row.
    var stepEntry: ButtonPresentation? {
        guard let step else { return nil }
        return menu.first { $0.spoken == step.label }
    }
}

/// What an open row holds under its head, by what the row is.
/// Keep the expanded card off the stack when lists copy and reorder their rows.
public indirect enum RowBody: Codable, Equatable, Sendable {
    /// A routine, or a group of them at one time.
    case routine(RoutineCard)
    /// What was not logged yesterday: each routine with its option list,
    /// acting on a tap.
    case yesterday(YesterdayCard)
    /// A suggested task someone is waiting on, in Next, with its own Save.
    case heard(SuggestedItem)
    /// "Plan the day": one row that opens the plan as a page.
    case plan(PageRowCard)
    /// What cannot wait.
    case urgent(UrgentCard)
    /// A task.
    case task(TaskCard)
    /// The end of the day: a save card.
    case wrap(WrapCard)
    /// An agent session that asked the owner something, or ended with
    /// nobody looking: a row of Next (rule 4).
    case session(SessionRow)
}

// MARK: The field

/// "Add or ask", fixed at the bottom of the day and of every page. What is
/// typed is the view's until it is sent with `TodayCommand.addOrAsk`, and
/// all of it goes to the assistant.
public struct ComposerPresentation: Codable, Equatable, Hashable, Sendable {
    /// "Add or ask".
    public var placeholder: String
    /// Why the last add was not kept on this device, said beside the field.
    public var notKept: String?
    /// The row of the task the last add made, by its `RowPresentation.id`:
    /// a view scrolls to it.
    public var added: String?
    /// The day's conversation with the assistant, where the app draws it
    /// with the chat's own screen: what is sent from the field is said
    /// there, under everything said earlier in the day.
    public var chat: ChatDoor?

    public init(placeholder: String = "Add or ask", notKept: String? = nil, added: String? = nil, chat: ChatDoor? = nil) {
        self.placeholder = placeholder
        self.notKept = notKept
        self.added = added
        self.chat = chat
    }
}

/// A conversation with the assistant as the chat's own screen opens it:
/// who it is with, the thread it is in once it has one, and what it is
/// called. The day has one conversation a day, so everything asked from the
/// field during a day is one thread, read from its start whenever it is
/// opened; a task, a project, a person and a meeting each have one for as
/// long as they live, opened from the assistant's box on their page. The
/// screen says the thread it opened or found with `TodayCommand.chatThread`,
/// and the device keeps it under the scope.
public struct ChatDoor: Codable, Equatable, Hashable, Sendable {
    /// What the conversation is kept under: "day:2026-11-19".
    public var scope: String
    /// The assistant's id.
    public var agent: String
    /// The thread it is in; nil until the first message opens one.
    public var thread: String?
    /// What a new thread is named, so the chat list says which day it was:
    /// "Thursday 19 November".
    public var name: String
    /// What is typed in the field is sent there. False while the assistant
    /// cannot be reached (the device is offline, or the last question did
    /// not get through): what is typed is then asked from the core and
    /// answered in place, where the words can be kept as a task, so
    /// nothing typed is stuck unsent in a screen. The door still opens
    /// what was said.
    public var sends: Bool
    /// The records the conversation is about, as paths: a thing's own
    /// record, which goes with every message sent in it so the assistant
    /// reads the thing as it is now. None for the day.
    public var about: [String]
    /// Words put before what is sent through the door, for a thing with no
    /// record to go with the message: a meeting's name and time.
    public var lead: String?
    /// Allows an explicitly opened brief to be added to an existing chat draft.
    public var appendsDraft: Bool? = nil

    public init(
        scope: String, agent: String, thread: String? = nil, name: String, sends: Bool = true, about: [String] = [], lead: String? = nil
    ) {
        self.scope = scope
        self.agent = agent
        self.thread = thread
        self.name = name
        self.sends = sends
        self.about = about
        self.lead = lead
    }

    /// The id the conversation's opening message is sent under: the same
    /// on every device, since it is made from the scope alone. The server
    /// writes that message's row under it and the row names its thread, so
    /// a device that kept no thread for the scope (another device of the
    /// owner's, or this one after it forgot) finds the conversation by
    /// reading one row. Nil where the scope makes no legal record id; the
    /// conversation is then the device's own, as every one was before.
    public var opening: String? { Self.opening(scope) }

    public static func opening(_ scope: String) -> String? {
        let id = "today:" + scope
        // A record id: letters, digits and . _ ~ : @ / -, at most 128.
        let legal =
            id.utf8.count <= 128
            && id.unicodeScalars.allSatisfy { scalar in
                scalar.isASCII && (scalar.properties.isAlphabetic || ("0" ... "9").contains(scalar) || "._~:@/-".unicodeScalars.contains(scalar))
            }
        return legal && !scope.isEmpty ? id : nil
    }
}

/// One exchange with the assistant: what was asked, and its answer as it
/// arrives.
public struct AnswerCard: Codable, Equatable, Hashable, Sendable, Identifiable {
    public enum State: String, Codable, Hashable, Sendable {
        /// Sent, nothing back yet.
        case waiting
        /// The answer is arriving.
        case writing
        case done
        /// It could not be asked or answered; `text` says why, in place.
        case failed
    }

    public var id: String
    /// "You asked Moss", "You said".
    public var heading: String
    public var question: String
    /// The answer so far.
    public var text: String
    public var state: State
    /// What it was answered from, where the answer names records.
    public var sources: [String]
    /// "Close", once it is done or failed; "Stop" while it is written.
    public var button: ButtonPresentation?
    /// "Add as a task": what keeps the words where the assistant could not
    /// take them, on an exchange about the day that failed.
    public var keep: ButtonPresentation?

    public init(
        id: String, heading: String, question: String, text: String, state: State, sources: [String] = [], button: ButtonPresentation? = nil,
        keep: ButtonPresentation? = nil
    ) {
        self.id = id
        self.heading = heading
        self.question = question
        self.text = text
        self.state = state
        self.sources = sources
        self.button = button
        self.keep = keep
    }
}

/// The assistant's box, about one thing: what it can be asked here as
/// buttons, the exchanges so far, and a field with a send button. It
/// prepares and waits: a draft is shown and nothing leaves until Send.
public struct MossBox: Codable, Equatable, Hashable, Sendable {
    public var subject: MossSubject
    /// "Moss, about the vendor check".
    public var title: String
    /// What it can do here: each a secondary button that asks it.
    public var asks: [ButtonPresentation]
    public var exchanges: [AnswerCard]
    /// "Ask or tell Moss about the vendor check".
    public var placeholder: String
    /// Said in place of the field when it cannot be reached.
    public var unreachable: String?
    /// The thing's conversation as the chat's own screen opens it: where
    /// the app has that screen, what is asked here is sent there, under
    /// everything said about the thing before.
    public var chat: ChatDoor?

    public init(
        subject: MossSubject, title: String, asks: [ButtonPresentation] = [], exchanges: [AnswerCard] = [], placeholder: String,
        unreachable: String? = nil, chat: ChatDoor? = nil
    ) {
        self.subject = subject
        self.title = title
        self.asks = asks
        self.exchanges = exchanges
        self.placeholder = placeholder
        self.unreachable = unreachable
        self.chat = chat
    }
}
