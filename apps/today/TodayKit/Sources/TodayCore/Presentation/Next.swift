import Foundation

// Next: what to work on, and where each thing starts (proposal 111). Its
// head, with the door to every open task. "Plan the day" first, while the
// plan is not saved. At most seven open things, each with the reason it is
// there and its first step; under them, where more things have a reason to
// be there, one line that opens in place to them; and then the line of
// what looks done, which opens in place too.

/// Why a thing is in Next. The rules run in this order: a thing is listed
/// once, under the first that holds for it, and says that rule's reason as
/// its line. A rule is added as a case here, in its place in the order,
/// and as what it says of a task in `DayEngine.says(_:of:with:)`.
public enum NextRule: Int, Codable, Hashable, Sendable, CaseIterable, Comparable {
    /// Due today, or was due: "Due today", "Was due Mon 30 Nov".
    case due = 1
    /// Someone is waiting, by the checked advice: "Lena asked Tue 1 Dec
    /// 18:55" where the advice says who asked and when, else the check's
    /// own words in one frame, "Lena is waiting since Tue 1 Dec". And a task the owner is
    /// waiting on someone for, once something was said in its thread: it
    /// is the owner's move again, "Dana wrote Thu 3 Dec".
    case waiting = 2
    /// Owed at a meeting today, by its dossier: "For your 15:00 with Tomas".
    case owed = 3
    /// A session asked the owner something, or ended unseen: "Asked you
    /// something Tue 1 Dec 12:29", "Finished Tue 1 Dec 23:08". The row is the
    /// session's own, and its button opens the session.
    case session = 4
    /// Picked in today's plan, or put on today: "On today's plan".
    case planned = 5
    /// The owner flagged it High. The row says no reason for it: its
    /// stripe is the flag, and a screen reader is told "High flag".
    case flagged = 6
    /// Put off twice or more: "Put off twice".
    case putOff = 7
    /// A task the owner is waiting on someone for is back after three
    /// quiet days: "No answer from Andrei since Mon 30 Nov".
    case quiet = 8

    public static func < (lhs: NextRule, rhs: NextRule) -> Bool { lhs.rawValue < rhs.rawValue }
}

/// The first real step of a thing, by the design's table (proposal 111).
/// `open` and `join` leave the app for the place the thing lives; `answer`
/// and `session` are taken in the opened row. A meeting's line ends with
/// its Join as a button. A row of Next draws no button for its step: a tap
/// opens the row, where the step is taken, and the row's menu offers the
/// step first (`Row.menu`). A thing with none opens to the task as it
/// always did.
public struct FirstStep: Codable, Equatable, Hashable, Sendable {
    public enum Kind: String, Codable, Hashable, Sendable {
        /// The owner's own line, sent on an explicit Send: it opens the row
        /// to the quoted ask and one field.
        case answer
        /// A brief for an agent session: it opens the row to the brief.
        case session
        /// The place it lives: a message, a pull request, a document, a
        /// mail, a session. It opens the place, and where it is a task's
        /// the app remembers the owner went.
        case open
        /// A meeting's join link.
        case join
    }

    public var kind: Kind
    /// The button's word: "Answer", "Start a session", "Open", "Join".
    public var title: String
    /// Said in full to a screen reader, where the word alone does not say
    /// where it goes: "Open in Slack".
    public var label: String
    /// The address `open` and `join` open outside the app.
    public var url: String?
    /// What a tap sends beside it: that a task's place was opened
    /// (`.start(.open(task:))`), which keeps the return point. Nil where
    /// nothing is kept.
    public var command: TodayCommand?

    public init(_ kind: Kind, title: String, label: String? = nil, url: String? = nil, command: TodayCommand? = nil) {
        self.kind = kind
        self.title = title
        self.label = label ?? title
        self.url = url
        self.command = command
    }

    public static let answer = FirstStep(.answer, title: "Answer")
    public static let session = FirstStep(.session, title: "Investigate with Moss")

    /// Open, at the page of what the thing was made from.
    public static func open(_ link: SourceLink) -> FirstStep { FirstStep(.open, title: "Open", label: link.label, url: link.url) }

    /// Open, at a task's place: the tap is remembered for the task.
    public static func open(_ place: TaskPlace, task: String) -> FirstStep {
        FirstStep(.open, title: "Open", label: "Open in \(place.name)", url: place.url, command: .start(.open(task: task)))
    }

    /// Open, at a session's own page at its host.
    public static func open(session url: String) -> FirstStep { FirstStep(.open, title: "Open", label: "Open the session", url: url) }

    /// Join, at a meeting's link.
    public static func join(_ url: String, meeting: String) -> FirstStep { FirstStep(.join, title: "Join", label: "Join \(meeting)", url: url) }

    /// Whether a tap leaves the app: the button then ends with the arrow of
    /// a link that opens elsewhere.
    public var leaves: Bool { kind == .open }

    /// Whether it is taken in the opened row: taking it opens the row.
    public var opensRow: Bool { kind == .answer || kind == .session }
}

/// Next: its head, its rows in their order, and the lines under them.
public struct NextPresentation: Codable, Equatable, Sendable {
    /// "Next": the part's name, on its head.
    public var title: String
    /// The door at the end of the name's line: "All tasks, 80", which
    /// opens the page of every open task and says how many there are, so
    /// the seven rows are never read as all of them. Nil where no task is
    /// open and no suggested one waits.
    public var door: ButtonPresentation?
    /// "Plan the day": Next's first row while today's plan is not saved,
    /// since planning is the next thing to do. It opens the plan's page.
    /// It stands on the rows' surface and is none of the seven (`rows`),
    /// nor of what is behind the line (`more`). Nil once the plan is
    /// saved, and where there is nothing to plan.
    public var plan: Row?
    /// At most seven. What is owed at a meeting that is on or about to
    /// start is not among them while it stands above that meeting
    /// (`PanePresentation.above`): a thing is listed once, and the seven
    /// are counted without it.
    public var rows: [NextRow]
    /// Said in place of the rows: "Nothing needs you now", or "Reading…"
    /// while the records are not read. Not said while something stands
    /// above a meeting for the owner, nor that nothing needs the owner
    /// while the plan's row leads: planning does.
    public var empty: String?
    /// The lines under the rows, each only where it has something. One
    /// today: what looks done, which opens in place. A line that opens a
    /// page of its own is no line of Next: what is not with the owner and
    /// the suggested tasks are reached from the page of every open task
    /// (`OpenTasksPage.lines`).
    public var lines: [DayLine]
    /// What else has a reason to be in Next and no row among `rows`:
    /// behind one line directly under the rows, which opens in place to
    /// them. Nil where Next holds everything that has a reason to be in it.
    public var more: NextMore?

    public init(
        title: String = "Next", door: ButtonPresentation? = nil, plan: Row? = nil, rows: [NextRow] = [], empty: String? = nil,
        lines: [DayLine] = [], more: NextMore? = nil
    ) {
        self.title = title
        self.door = door
        self.plan = plan
        self.rows = rows
        self.empty = empty
        self.lines = lines
        self.more = more
    }

    /// The part's head: its name, with its door. A view draws it wherever
    /// the part has a door or rows, also over what Next says in their
    /// place (`empty`): "Nothing needs you now" is said of what has a
    /// reason to be in Next, and the door still leads to every task that
    /// is open.
    public var head: PartHead { PartHead(title, door: door) }

    /// Next's own rows in the order drawn: the plan's while it leads, then
    /// the seven.
    public var listed: [Row] { (plan.map { [$0] } ?? []) + rows.map(\.row) }

    /// The rows and the lines as things of the day, in the order drawn.
    /// What `more` opens to is not among them: it is drawn only while its
    /// line is open, which is the view's to know.
    public var items: [PaneItem] { listed.map(PaneItem.row) + lines.map(PaneItem.line) }
}

/// What else needs the owner: the things that have a reason to be in Next
/// and did not get one of its seven rows, behind one line under them. The
/// line says what they are and then how many, as every line that stands
/// for items does ("More that needs you, 3"), and opens in place to them:
/// each is the row Next would hold, in Next's own order, with its project,
/// its reason and what ends it. Twenty at most, and the
/// line counts the ones it lists. What is owed at a meeting that is on or
/// about to start stands above that meeting and is not among them.
public struct NextMore: Codable, Equatable, Sendable {
    /// "More that needs you, 3".
    public var title: String
    public var rows: [NextRow]

    public init(title: String, rows: [NextRow]) {
        self.title = title
        self.rows = rows
    }
}

/// One thing in Next: an open task, a suggested one, or an agent session
/// that needs the owner. Its row is a row of the day: its title, its
/// project and the reason it is here as one paragraph under it, and what
/// ends it: a task's tick, and a suggested task's, always, so it can be
/// marked done; the arrow of what opens in place on a session. Its first
/// step is the opened row's, and the first entry of the row's menu. A
/// suggestion is led by the assistant's mark and its stripe is hollow.
public struct NextRow: Codable, Equatable, Sendable, Identifiable {
    /// The rule that put it here.
    public var rule: NextRule
    public var row: Row

    public var id: String { row.id }
    /// Its first step, where it has one.
    public var step: FirstStep? { row.step }

    public init(rule: NextRule, row: Row) {
        self.rule = rule
        self.row = row
    }
}

/// One line that stands for more than it shows, in the day or at the head
/// of a page: it opens a page, or opens in place to what it holds. Its
/// mark stands where a row's does, and its words say what and then how
/// many, once, in digits (`Words.counted`): "Tasks that look done, 3",
/// "Not with you now, 2", "Suggested tasks, 4" (the ones to answer; "Moss
/// would drop 3 suggestions" where only such wait), "Priorities, 4".
public struct DayLine: Codable, Equatable, Sendable, Identifiable {
    public enum Opens: Codable, Equatable, Sendable {
        /// A page: the line ends with an arrow right.
        case page(TodayRoute)
        /// In place, to the open tasks that look done: the line ends with
        /// an arrow down, which is up while it is open.
        case looksDone([LooksDone])
    }

    public var id: String
    /// What leads it: the assistant's mark on what it found or suggests,
    /// a task's on the open tasks.
    public var glyph: Glyph
    public var title: String
    /// What a tap does, said to a screen reader where the line has more to
    /// say of it than its arrow does: "They open as a page, one row each.
    /// Nothing changes until you save." Nil says what the arrow says.
    public var hint: String?
    public var opens: Opens

    public init(id: String, glyph: Glyph, title: String, hint: String? = nil, opens: Opens) {
        self.id = id
        self.glyph = glyph
        self.title = title
        self.hint = hint
        self.opens = opens
    }
}

/// An open task that looks done: a record shows it finished after it was
/// said. It is a task's row, as Next's are: its title, its project with
/// "Still open" at that line's end, why it looks done as its reason, and
/// its tick, which is empty and runs the countdown every tick does. It is
/// offered and never ticked for the owner. It opens in place to the line
/// the check quotes and what the check rests on, with the ways there.
public struct LooksDone: Codable, Equatable, Sendable, Identifiable {
    /// The task's id.
    public var id: String
    public var title: String
    public var stripe: Stripe
    /// The project it is on, said before why it looks done, as a row of
    /// Next says its project. Nil on no project.
    public var project: ProjectChip?
    /// Why it looks done, in the checker's sentence.
    public var reason: String?
    /// The line the check quotes, word for word: the opened row's.
    public var quote: String?
    /// What the check rests on: a task, or links to the record and to its
    /// page at the source. The opened row's.
    public var evidence: SuggestedItem.Evidence?
    /// Empty: it finishes the task, after the countdown.
    public var tick: ButtonPresentation
    /// "Still open": the owner's word that it is not done. It is then
    /// offered as done no more. Nil where the repository cannot keep the
    /// word.
    public var still: ButtonPresentation?
    /// What a long press on it offers, as every task's row does
    /// (`Row.menu`): Done and Won't do.
    public var menu: [ButtonPresentation]
    /// The task's page.
    public var opens: TodayRoute

    public init(
        id: String, title: String, stripe: Stripe = .none, project: ProjectChip? = nil, reason: String? = nil, quote: String? = nil,
        evidence: SuggestedItem.Evidence? = nil, tick: ButtonPresentation, still: ButtonPresentation? = nil, menu: [ButtonPresentation] = []
    ) {
        self.id = id
        self.title = title
        self.stripe = stripe
        self.project = project
        self.reason = reason
        self.quote = quote
        self.evidence = evidence
        self.tick = tick
        self.still = still
        self.menu = menu
        opens = .task(id)
    }
}
