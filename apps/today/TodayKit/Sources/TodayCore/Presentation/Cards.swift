import Foundation
import SubstrateCore

// What an open row, a meeting and a row of updates hold: one type per card
// the design guide draws.

// MARK: A routine

/// A routine row, open: its items (names and doses, shown only inside the
/// app), one primary button, and Skip.
public struct RoutineCard: Codable, Equatable, Hashable, Sendable {
    public struct Item: Codable, Equatable, Hashable, Sendable, Identifiable {
        /// The occurrence's id.
        public var id: String
        public var name: String
        /// "200 mg", "1 capsule"; nil for a routine that is not a dose.
        public var detail: String?
        /// "Taken at 07:33.", "Skipped."; nil while it is open.
        public var logged: String?
        /// The tick on its line, an icon button: open, it logs this one
        /// item as taken or done; filled, the item is logged and a tap
        /// takes the log back.
        public var tick: ButtonPresentation?

        public init(id: String, name: String, detail: String? = nil, logged: String? = nil, tick: ButtonPresentation? = nil) {
            self.id = id
            self.name = name
            self.detail = detail
            self.logged = logged
            self.tick = tick
        }
    }

    public var items: [Item]
    /// Logs every item still open: "All taken" for medication of more than
    /// one item and "Taken" for one, "All done" and "Done" otherwise.
    public var done: ButtonPresentation?
    /// "Skip", beside `done`: logs the items still open as skipped.
    public var skip: ButtonPresentation?
    /// "Taken at 07:33."
    public var said: String?
    /// "Not logged since Sat 17 Oct.": one plain line when nothing has been
    /// logged for long.
    public var notLogged: String?

    public init(items: [Item], done: ButtonPresentation?, skip: ButtonPresentation?, said: String? = nil, notLogged: String? = nil) {
        self.items = items
        self.done = done
        self.skip = skip
        self.said = said
        self.notLogged = notLogged
    }
}

// MARK: What yesterday left

/// What was not logged yesterday: each routine row with what it left, line
/// by line, and its option list. It acts on a tap: it has no Save. A task yesterday left is on the plan
/// page (`PlanPage.Left`).
public struct YesterdayCard: Codable, Equatable, Hashable, Sendable {
    public struct Item: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var glyph: Glyph
        public var title: String
        /// What it was and when it was due, in one sentence: the glyph
        /// already says whether it is a routine or a task.
        public var text: String?
        /// What a routine of several things left, line by line, each with a
        /// tick of its own that logs that one, or takes its log back: the
        /// ones not logged, and the ones answered today. Empty for a
        /// routine of one thing, which its title names.
        public var lines: [RoutineCard.Item]
        /// For what is still open: "Took the rest yesterday", "Skipped the
        /// rest" once a line has its own answer. With nothing open, the
        /// answer of all of it, which a tap moves.
        public var options: OptionList
        /// "Chosen at 08:19.", or "Logged at 08:19." where the lines were
        /// ticked one by one.
        public var chosen: String?
        /// The message the chosen option needs, with its own Send.
        public var ready: ReadyMessage?

        public init(
            id: String, glyph: Glyph, title: String, text: String? = nil, lines: [RoutineCard.Item] = [], options: OptionList,
            chosen: String? = nil, ready: ReadyMessage? = nil
        ) {
            self.id = id
            self.glyph = glyph
            self.title = title
            self.text = text
            self.lines = lines
            self.options = options
            self.chosen = chosen
            self.ready = ready
        }
    }

    public var items: [Item]
    /// "From a routine.", under a card that holds one thing.
    public var note: String?

    public init(items: [Item], note: String? = nil) {
        self.items = items
        self.note = note
    }
}

// MARK: Updates

/// Updates: everything that came in since the owner stopped the day before,
/// by project, with what is new marked. In the day it is one named part:
/// its head (its name, and the door to the page of all of it) over at most
/// three rows, each one project's updates, which open in place. The page
/// behind the door holds every project's (`UpdatesPage`). Nil in the day
/// where nothing came in since the owner stopped and nothing marked urgent
/// waits.
public struct UpdatesPresentation: Codable, Equatable, Sendable {
    /// "Updates".
    public var title: String
    /// The door at the end of the name's line, which opens the page of
    /// every update. It counts the new items, "All updates, 12", and is
    /// "All updates" where none is new.
    public var door: ButtonPresentation
    /// At most three, and only projects that hold something new, or
    /// something marked urgent that waits: such a project first, then the
    /// ones that may be the owner's and are not answered, then flagged
    /// projects in flag order, then the rest, the newest first. Empty
    /// where nothing is new: the part is then its head alone.
    public var rows: [UpdateRow]

    public init(title: String = "Updates", door: ButtonPresentation, rows: [UpdateRow] = []) {
        self.title = title
        self.door = door
        self.rows = rows
    }

    /// The part's head: its name, with its door.
    public var head: PartHead { PartHead(title, door: door) }

    /// The rows as things of the day, in the order drawn.
    public var items: [PaneItem] { rows.map(PaneItem.update) }
}

/// One project's updates, as one row. Closed it is the project's tile and
/// its own name, the one small thing that ends the name's line (`end`),
/// and under the name the first of `items` with when it happened before
/// its words (`when`), two lines at most: the closed row shows the thing
/// the opened row starts with. Opened in place it is the row's own card,
/// and a short one: `items`, three at most, each in full; `decision`
/// directly under the item it is about, or after them all where it is
/// about the project; one line for what came in before them, where there
/// is more (`earlier`, `earlierLine`); then `gotIt` and `open`, which are
/// so on the screen when the row opens.
public struct UpdateRow: Codable, Equatable, Sendable, Identifiable {
    /// The one small thing a closed row ends its name's line with.
    public enum End: Codable, Equatable, Hashable, Sendable {
        /// The urgent pill, where something marked urgent waits in the
        /// row; else "Yours?", where the project's updates may be the
        /// owner's to take and that is not answered.
        case pill(Pill)
        /// How many of its items are new, where more than one is: "4 new".
        case count(String)
    }

    /// The project's id (its list's), or `TodayKinds.unfiled`.
    public var id: String
    /// Nil for what is on no project.
    public var tile: Tile?
    /// The project's own name, never its path; "On no project".
    public var name: String
    public var stripe: Stripe
    /// Nil where one thing is new and nothing else is to say.
    public var end: End?
    /// When the first of `items` happened, as the closed row says it
    /// before the item's words: its clock time, "12:40", after its date
    /// where it is of an earlier day, "Wed 18 Nov 22:40".
    public var when: String
    /// Nothing in it is new and nothing marked urgent waits in it: a view
    /// draws the closed row quiet. Only the page lists such a row.
    public var read: Bool
    /// What the opened row lists, the newest first: the first three of
    /// what it holds, which is its new items and nothing else, and all of
    /// its items since the owner stopped where none is new (each then
    /// `read`). Something marked urgent that the assistant holds back is
    /// first among them, with its pill and its options, and counts as one
    /// of the three; where more than three such things wait, all of them
    /// are listed. The one item a `decision` is about is listed with it
    /// whatever its place: after the three where it is not one of them,
    /// `read` where it is read or older than what the row holds. Never
    /// empty.
    public var items: [UpdateItem]
    /// What the row holds besides `items`, the newest first: what came in
    /// before the three it lists. A view lists them under `items`, in
    /// place, once the line that stands for them is tapped
    /// (`earlierLine`), and puts the line back when the row closes. None
    /// of them is in `items`: nothing is listed twice. Empty where the row
    /// lists all it holds.
    public var earlier: [UpdateItem]
    /// Where the project's updates may be the owner's: its two options,
    /// drawn directly under the item it is about (`UpdateDecision.under`),
    /// and after the last of `items`, with its reason said, where it is
    /// about the project.
    public var decision: UpdateDecision?
    /// "Got it": this project's are read. Nil where nothing in it is new.
    public var gotIt: ButtonPresentation?
    /// "Open the project". Nil for what is on no project.
    public var open: ButtonPresentation?

    public init(
        id: String, tile: Tile?, name: String, stripe: Stripe = .none, end: End? = nil, when: String, read: Bool = false, items: [UpdateItem],
        earlier: [UpdateItem] = [], decision: UpdateDecision? = nil, gotIt: ButtonPresentation? = nil, open: ButtonPresentation? = nil
    ) {
        self.id = id
        self.tile = tile
        self.name = name
        self.stripe = stripe
        self.end = end
        self.when = when
        self.read = read
        self.items = items
        self.earlier = earlier
        self.decision = decision
        self.gotIt = gotIt
        self.open = open
    }

    /// The line that stands for `earlier` under what the row lists, until
    /// it is tapped: how many they are, in digits as the row's end counts
    /// ("9 earlier"). Nil where the row lists all it holds.
    public var earlierLine: String? { earlier.isEmpty ? nil : "\(earlier.count) earlier" }

    /// The same line as a screen reader hears it: "9 earlier updates".
    public var earlierSpoken: String? { earlier.isEmpty ? nil : earlier.count == 1 ? "1 earlier update" : "\(earlier.count) earlier updates" }
}

/// One thing that came in, in an opened row of updates: its time, all of
/// its words, where it came from, and under them the links to what it was
/// written from. Something marked urgent that the assistant holds back is
/// such an item too, with the urgent pill and its options.
public struct UpdateItem: Codable, Equatable, Sendable, Identifiable {
    public var id: String
    /// A clock time, "08:23": the day is said over the first item of each
    /// earlier day (`day`).
    public var time: String
    /// The day, as a date, on the first item of each day before today in a
    /// row's list: "Wed 18 Nov". Nil on an item of today, and on the items
    /// after the first of their day.
    public var day: String?
    public var text: String
    /// Where it came from, and what it answers: "Slack, #api-reliability.",
    /// "Slack. It answers what you asked at 09:20."
    public var source: String?
    /// Already read: a view draws it dimmed. False on a new item, and on
    /// something marked urgent that waits. True on the item listed among
    /// new ones for the decision that stands under it.
    public var read: Bool
    /// The urgent pill, on something marked urgent that waits here.
    public var pill: Pill?
    /// Something marked urgent and held back: who marked it and its options.
    public var marked: MarkedBlock?
    /// What it was written from, as buttons that leave the app: its page at
    /// the source once that is read, and the record itself.
    public var links: [SourceLink]
    /// The underlying Substrate record path when known.
    public var recordPath: String? = nil
    /// The classified record kind (Episode, Summary, Slack, Email, GitHub PR, etc.).
    public var recordKind: RecordKind = .summary
    /// Contextual action buttons for this update record.
    public var actions: [RecordAction] = []
    /// When it happened, for a list in time order; nil where only `time` is known.
    public var at: Date? = nil

    public init(
        id: String, time: String, day: String? = nil, text: String, source: String? = nil, read: Bool = false, pill: Pill? = nil,
        marked: MarkedBlock? = nil, links: [SourceLink] = [], recordPath: String? = nil, recordKind: RecordKind = .summary,
        actions: [RecordAction] = [], at: Date? = nil
    ) {
        self.at = at
        self.id = id
        self.time = time
        self.day = day
        self.text = text
        self.source = source
        self.read = read
        self.pill = pill
        self.marked = marked
        self.links = links
        self.recordPath = recordPath
        self.recordKind = recordKind
        self.actions = actions
    }
}

/// Whether a project's updates are the owner's to take: one list of two
/// options, "Take it" and "Not mine", which a tap answers at once. A
/// digest's reason for asking is either one of the project's items, in
/// that item's own sentence, or a sentence of its own: the decision is
/// then that item's, or the project's.
public struct UpdateDecision: Codable, Equatable, Hashable, Sendable {
    /// The item it is about and stands directly under (`UpdateItem.id`),
    /// wherever that stands in the row's list: the one the reason names in
    /// its own sentence, which "Take it" makes a task of. Nil where the
    /// reason is a sentence of its own: the decision is the project's, and
    /// stands after the row's items and before its buttons; "Take it" then
    /// makes a task of the item the row leads with.
    public var under: String?
    /// The reason, said over the options, where it is a sentence of its
    /// own: "Nobody has these in the sources checked. Are they yours?" Nil
    /// where it is the sentence of the item the decision stands under: it
    /// is not said twice.
    public var question: String?
    public var options: OptionList
    /// "Chosen.", once it is answered.
    public var chosen: String?

    public init(under: String?, question: String?, options: OptionList, chosen: String? = nil) {
        self.under = under
        self.question = question
        self.options = options
        self.chosen = chosen
    }
}

/// One line of a project's timeline: a time, who (in bold), what happened,
/// what was said, and where it came from. `time` is a clock time, "08:23",
/// and never a day: the day is said once, over the lines of it.
public struct TimelineLine: Codable, Equatable, Hashable, Sendable, Identifiable {
    public var id: String
    public var time: String
    public var who: String?
    public var text: String
    public var quote: String?
    public var source: Pill?
    /// The meeting or the task the line names, where it opens one.
    public var opens: TodayRoute?
    /// What the line was written from, as buttons that leave the app: its
    /// page at the source once that is read, and the record itself. None on
    /// a line written from no record. A line of a project's page has one:
    /// its page at the source, named for where that is, else the record.
    public var links: [SourceLink]
    /// The day, as a date, on the first line of each day of a list in one
    /// time order: "Thu 19 Nov". Nil on the lines after it, and where a
    /// heading over the lines says the day.
    public var day: String?

    public init(
        id: String, time: String, who: String? = nil, text: String, quote: String? = nil, source: Pill? = nil, opens: TodayRoute? = nil,
        links: [SourceLink] = [], day: String? = nil
    ) {
        self.id = id
        self.time = time
        self.who = who
        self.text = text
        self.quote = quote
        self.source = source
        self.opens = opens
        self.links = links
        self.day = day
    }
}

// MARK: Earlier today

/// What is done today, under one header with a count. The header shows or
/// hides it, and the device keeps that choice. What was finished is a row
/// (`Row.State.done`): a routine done or skipped, a task done, each with a
/// filled tick that takes it back. A meeting that ended is its own dimmed
/// row. What the owner did that is no task (the plan saved, the suggested
/// tasks saved) is a small line with its time; that the updates were read
/// is not one. All of it is in one order, by when it happened.
public struct EarlierPresentation: Codable, Equatable, Sendable {
    public enum Entry: Codable, Equatable, Sendable, Identifiable {
        case row(Row)
        case meeting(MeetingRow)
        case line(Line)

        public var id: String {
            switch self {
            case let .row(row): "row:" + row.id
            case let .meeting(meeting): "meeting:" + meeting.id
            case let .line(line): "line:" + line.id
            }
        }
    }

    public struct Line: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var time: String
        public var text: String
        /// "Open": the thing it names, where its options can be reached again.
        public var button: ButtonPresentation?

        public init(id: String, time: String, text: String, button: ButtonPresentation? = nil) {
            self.id = id
            self.time = time
            self.text = text
            self.button = button
        }
    }

    /// "Earlier today".
    public var title: String
    /// What was finished, named and counted: "13 tasks and 4 routines
    /// done". A meeting that ended is listed and not counted, and nor is
    /// a routine that was skipped.
    public var count: String
    public var entries: [Entry]

    public init(title: String = "Earlier today", count: String, entries: [Entry]) {
        self.title = title
        self.count = count
        self.entries = entries
    }

    /// The small lines alone: what is only bookkeeping.
    public var lines: [Line] {
        entries.compactMap { if case let .line(line) = $0 { line } else { nil } }
    }

    /// The finished things alone.
    public var rows: [Row] {
        entries.compactMap { if case let .row(row) = $0 { row } else { nil } }
    }
}

// MARK: Something marked urgent that waits

/// Something marked urgent that waits: who marked it, and its options. A
/// tap takes effect at once, so the assistant's option has the pill and is
/// not selected.
public struct MarkedBlock: Codable, Equatable, Hashable, Sendable, Identifiable {
    /// The task's id.
    public var id: String
    /// "A rule on Wei's message marked it urgent at 16:22."
    public var by: String?
    public var options: OptionList
    /// "Chosen at 16:40."
    public var chosen: String?

    public init(id: String, by: String?, options: OptionList, chosen: String? = nil) {
        self.id = id
        self.by = by
        self.options = options
        self.chosen = chosen
    }
}

// MARK: Suggested tasks

/// One suggested task: where it came from and its options. Above a Save
/// the assistant's option is selected and marked Suggested, and nothing
/// takes effect until the Save is pressed.
public struct SuggestedItem: Codable, Equatable, Sendable, Identifiable {
    /// How far it has faded: 0 fresh, 1 fades tomorrow, 2 fading, 3 gone
    /// tonight. A view dims by level and says `label` from level 1.
    public struct Fade: Codable, Equatable, Hashable, Sendable {
        public var level: Int
        public var label: String

        public init(level: Int, label: String) {
            self.level = level
            self.label = label
        }
    }

    /// The assistant objects, once, in place, when the owner dismisses
    /// something it thinks matters.
    public struct Objection: Codable, Equatable, Hashable, Sendable {
        /// "Moss objects, once".
        public var heading: String
        public var line: String
        public var note: String?
        public var ready: ReadyMessage?

        public init(heading: String = "Moss objects, once", line: String, note: String? = nil, ready: ReadyMessage? = nil) {
            self.heading = heading
            self.line = line
            self.note = note
            self.ready = ready
        }
    }

    /// The field "Bad suggestion" shows while it is the pick: what is typed there is
    /// the view's until the Save, which sends it with `saveSuggested`.
    public struct Other: Codable, Equatable, Hashable, Sendable {
        /// "What is wrong, or what to do instead".
        public var placeholder: String
        /// "Kept, so Moss suggests better."
        public var note: String

        public init(placeholder: String, note: String) {
            self.placeholder = placeholder
            self.note = note
        }
    }

    /// The owner answered in words: the suggestion is with the assistant
    /// and is not asked again. It is drawn with what was said and the
    /// exchange that followed, and no options.
    public struct Told: Codable, Equatable, Hashable, Sendable {
        /// "You told Moss".
        public var heading: String
        /// The owner's words.
        public var words: String
        /// The exchange about it, while this session holds one.
        public var answer: AnswerCard?

        public init(heading: String = "You told Moss", words: String, answer: AnswerCard? = nil) {
            self.heading = heading
            self.words = words
            self.answer = answer
        }
    }

    public var id: String
    public var title: String
    /// Where it came from, as the line under its name, a fragment: "Heard
    /// Wed 18 Nov 21:37, from a message, with Kenji", from when it was
    /// said; "Suggested …" where the record only says when the suggestion
    /// was written. Empty on its own page where the line over its quoted
    /// ask says the same moment: a view draws no line for it then.
    public var origin: String
    /// What was said, all of it, as Markdown.
    public var quote: String?
    /// Set in a card or a row where `quote` is long: its opening words
    /// (`Words.excerpt`), shown until it is asked for all. Nil on the
    /// task's own page, which shows all of it.
    public var brief: Brief?
    public var fade: Fade
    public var chips: Chips
    public var stripe: Stripe
    public var options: OptionList
    /// Set while "Bad suggestion" is the pick.
    public var other: Other?
    public var objection: Objection?
    /// Its own Save, where it is drawn alone: it arrived during the day, or
    /// it is on a project's or a person's page. Nil inside a group, whose
    /// Save is the group's.
    public var save: SaveRow?
    /// Whether Save would change it.
    public var pending: Bool
    /// Set where the owner answered it in words: nothing else is drawn.
    public var told: Told?
    /// Its line as a row of the suggested tasks' page: who asked and when,
    /// with a real date, "Lena, Tue 1 Dec 18:55", where its advice says who
    /// (today 8); else who is waiting and since when, in the check's own
    /// words; else when its words were said and who it is with, "Heard Wed
    /// 18 Nov 21:37, with Kenji". It names one person at most, and nothing
    /// the opened row holds names that person again.
    public var asked: String?
    /// What the assistant would do, in words, on a closed row, by the
    /// names the answers have everywhere: "Moss: keep as a task", "Moss:
    /// done", "Moss: won't do", "Moss is not sure". Nil where it was not
    /// checked, and where the head of the row's group says the same. "With
    /// Moss" on one the owner answered in words.
    public var advised: String?
    /// The owner's pick while it is a draft, on a closed row, as its
    /// option names it: "Your answer: Won't do". An opened row says it by
    /// the option filled.
    public var chosen: String?
    /// What it was made from, as buttons that leave the app: its page at
    /// the source ("Slack"), and the record itself. Empty where it was made
    /// from nothing: the owner typed it.
    public var links: [SourceLink] = []
    /// The sentence that makes it the owner's, word for word, as the
    /// assistant's check found it: drawn as a quotation. Nil where `quote`
    /// already holds those words.
    public var proof: String?
    /// Who the check says is waiting, as a row says it: "Ana is waiting
    /// since Mon 23 Nov". Nil where the row's own line, or the line over
    /// the quoted ask, names the same person already.
    public var waiting: String?
    /// Why the assistant would keep it, in its words: "You said tonight,
    /// and nothing was sent." Set where it is drawn alone, whose answers
    /// have no "Keep as a task" to say it under (`OptionRow.reason`).
    public var reason: String?
    /// "Moss is not sure: nothing since shows whether you asked." Set
    /// where the assistant's check could not tell whose the suggestion is
    /// or whether it was done: one quiet line over the options, none of
    /// which is then selected or carries the Suggested pill.
    public var doubt: String?
    /// What the assistant's advice rests on, where it would drop the
    /// suggestion: the task it is the same as, or the record that shows it
    /// done.
    public var evidence: Evidence?

    /// The reply to what it was made from, where it is drawn alone in the
    /// day or on its own page and was made from a chat message: the quoted
    /// ask, what was said since, and one field. Its other answers are the
    /// suggestion's own options, so the reply carries none.
    public var reply: ReplyCard?
    /// The brief for an agent session, where its check asks for one or it
    /// has a place: composed by the app from records.
    public var session: SessionBrief?
    /// As a row of the suggested tasks' page, which is a task's row as its
    /// row of Next is. The project it is on, said before who asked while
    /// the page lists every project; nil while the page is narrowed to one,
    /// and on no project.
    public var project: ProjectChip?
    /// Its tick there: empty, it answers the suggestion "Done" after the
    /// wait every tick has. Nil on one the owner answered in words.
    public var tick: ButtonPresentation?
    /// What a long press on its row there offers, as on its row of Next
    /// (`Row.menu`). Empty on one the owner answered in words.
    public var menu: [ButtonPresentation] = []

    /// What an advice to drop a suggestion rests on, under a label that
    /// says which: the task the suggestion repeats, as a line that opens
    /// it, or the record that settles it, as buttons that leave the app.
    public struct Evidence: Codable, Equatable, Hashable, Sendable {
        /// "You already have this as a task", "What shows it is done",
        /// "What Moss read".
        public var label: String
        public var task: TaskLine?
        public var links: [SourceLink]

        public init(label: String, task: TaskLine? = nil, links: [SourceLink] = []) {
            self.label = label
            self.task = task
            self.links = links
        }
    }

    public init(
        id: String, title: String, origin: String, quote: String? = nil, brief: Brief? = nil, fade: Fade, chips: Chips = .none,
        stripe: Stripe = .none, options: OptionList, other: Other? = nil, objection: Objection? = nil, save: SaveRow? = nil, pending: Bool,
        told: Told? = nil
    ) {
        self.id = id
        self.title = title
        self.origin = origin
        self.quote = quote
        self.brief = brief
        self.fade = fade
        self.chips = chips
        self.stripe = stripe
        self.options = options
        self.other = other
        self.objection = objection
        self.save = save
        self.pending = pending
        self.told = told
    }
}

// MARK: A row that opens a page, and an overlap

/// What a row that opens a page holds where it leads the day: "Plan the
/// day". One line and one button that opens the page. As a line of the
/// day the row itself opens the page.
public struct PageRowCard: Codable, Equatable, Hashable, Sendable {
    /// "It opens as a page, and nothing changes until you save."
    public var line: String
    /// "Open the plan".
    public var open: ButtonPresentation
    /// "Plan saved at 08:44."
    public var saved: String?

    public init(line: String, open: ButtonPresentation, saved: String? = nil) {
        self.line = line
        self.open = open
        self.saved = saved
    }
}

/// An overlap's options, wherever they are drawn. They stay; the chosen one
/// is filled; a message is sent separately.
public struct OverlapCard: Codable, Equatable, Hashable, Sendable, Identifiable {
    public var id: String
    /// "The 15:00 overlap".
    public var name: String
    /// What overlaps, in one sentence.
    public var text: String
    /// "Chosen" or "To choose".
    public var pill: Pill
    public var options: OptionList
    /// "Chosen at 08:44. No message is needed."
    public var chosen: String?
    public var ready: ReadyMessage?

    public init(id: String, name: String, text: String, pill: Pill, options: OptionList, chosen: String? = nil, ready: ReadyMessage? = nil) {
        self.id = id
        self.name = name
        self.text = text
        self.pill = pill
        self.options = options
        self.chosen = chosen
        self.ready = ready
    }
}

/// What ties a meeting's line to the lines of the meetings it shares time
/// with: two, or a chain of more, which are one choice. They stay lines of
/// the day like any other, one under the other with nothing between them.
/// While no choice is made all are marked, the last says so, and a tap on
/// any opens the options under them (`MeetingCard.overlap`); once a choice
/// is made they close, and a meeting the owner does not go to is struck
/// through.
public struct MeetingTie: Codable, Equatable, Hashable, Sendable {
    /// The overlap's id: what its lines open and close together.
    public var id: String
    /// The ids of the other meetings of the overlap, in the order drawn.
    public var others: [String]
    /// Not the first of the lines: nothing parts it from the one above.
    public var second: Bool
    /// The last of the lines: the options open under it.
    public var last: Bool
    /// No choice is made yet.
    public var toChoose: Bool
    /// "These two overlap. Choose one.", under the last while no choice
    /// is made.
    public var ask: String?
    /// Another meeting of the overlap is drawn in full, with the options
    /// in it: this line opens its own card.
    public var otherLeads: Bool

    public init(id: String, others: [String], second: Bool, last: Bool, toChoose: Bool, ask: String? = nil, otherLeads: Bool = false) {
        self.id = id
        self.others = others
        self.second = second
        self.last = last
        self.toChoose = toChoose
        self.ask = ask
        self.otherLeads = otherLeads
    }

    /// Two meetings that share time: the tie of one of them.
    public init(id: String, other: String, second: Bool, toChoose: Bool, ask: String? = nil, otherLeads: Bool = false) {
        self.init(id: id, others: [other], second: second, last: second, toChoose: toChoose, ask: ask, otherLeads: otherLeads)
    }
}

// MARK: Meetings

/// A meeting as one line: its time, title and who, whether the owner goes,
/// and its purpose where its dossier gives one. Never a task: nothing is
/// joined to a meeting but what its dossier holds. Only the next fixed
/// point says how long until it. It opens in place to `card`; the meeting
/// that leads is drawn open.
public struct MeetingRow: Codable, Equatable, Sendable, Identifiable {
    /// Set where it shares time with the meeting next to it in the day.
    public var tie: MeetingTie?
    public var id: String
    /// "14:20".
    public var start: String
    /// "14:50".
    public var end: String
    public var title: String
    /// Up to three of who is in it.
    public var people: [Badge]
    /// "Going.", "Not going.": only inside an overlap that is chosen. Said
    /// aloud; to the eye the line that is struck through says it.
    public var attendance: String?
    /// Its purpose, or nothing.
    public var line: String?
    /// "in 40 min", on the next fixed point alone and within the hour
    /// before it: hours ahead, its time says enough.
    public var until: String?
    /// Under the title of the meeting in full: "to 14:40, Google Meet, 2 people".
    public var detail: String?
    /// On now.
    public var live: Bool
    /// The meeting is, or is about to be, the current item.
    public var leads: Bool
    /// Moved or skipped: drawn struck through, with nothing under it.
    public var off: Bool
    /// It ended: a dimmed row of what is done, which still opens.
    public var ended: Bool
    public var project: ProjectChip?
    /// Its first step, as the button its closed line ends with: Join, on
    /// one that is on now or starts within ten minutes.
    public var step: FirstStep?
    public var card: MeetingCard
    /// The titles of the other meetings it shares time with, in the order
    /// drawn; empty for one that overlaps nothing. `tie` keeps the ids and
    /// what the lines of an overlap do together.
    public var overlapsWith: [String] = []

    public init(
        id: String, start: String, end: String, title: String, people: [Badge] = [], attendance: String? = nil, line: String? = nil,
        until: String? = nil, live: Bool = false, leads: Bool = false, off: Bool = false, ended: Bool = false, project: ProjectChip? = nil,
        card: MeetingCard
    ) {
        detail = (["to \(end)"] + [card.meta].compactMap { $0 }).joined(separator: ", ")
        self.id = id
        self.start = start
        self.end = end
        self.title = title
        self.people = people
        self.attendance = attendance
        self.line = line
        self.until = until
        self.live = live
        self.leads = leads
        self.off = off
        self.ended = ended
        self.project = project
        self.card = card
    }

    /// What an earlier build kept holds no overlaps.
    public init(from decoder: any Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        tie = try values.decodeIfPresent(MeetingTie.self, forKey: .tie)
        id = try values.decode(String.self, forKey: .id)
        start = try values.decode(String.self, forKey: .start)
        end = try values.decode(String.self, forKey: .end)
        title = try values.decode(String.self, forKey: .title)
        people = try values.decode([Badge].self, forKey: .people)
        attendance = try values.decodeIfPresent(String.self, forKey: .attendance)
        line = try values.decodeIfPresent(String.self, forKey: .line)
        until = try values.decodeIfPresent(String.self, forKey: .until)
        detail = try values.decodeIfPresent(String.self, forKey: .detail)
        live = try values.decode(Bool.self, forKey: .live)
        leads = try values.decode(Bool.self, forKey: .leads)
        off = try values.decode(Bool.self, forKey: .off)
        ended = try values.decode(Bool.self, forKey: .ended)
        project = try values.decodeIfPresent(ProjectChip.self, forKey: .project)
        step = try values.decodeIfPresent(FirstStep.self, forKey: .step)
        card = try values.decode(MeetingCard.self, forKey: .card)
        overlapsWith = try values.decodeIfPresent([String].self, forKey: .overlapsWith) ?? []
    }
}

/// A meeting, in full: what its dossier holds, in the order it is read
/// (docs/relevance.md). Each part is there only when it has something, and
/// a meeting with no dossier is its people and its join link.
public struct MeetingCard: Codable, Equatable, Sendable {
    /// One record that bears on the meeting, with the reason it is there.
    public struct Related: Codable, Equatable, Hashable, Sendable, Identifiable {
        /// The link's id, as its dossier names it.
        public var id: String
        /// What it is to the meeting: "Arranged here", "Previous
        /// occurrence", "Same subject", "Your task".
        public var pill: Pill
        /// "Inferred", beside the pill, where the link is a guess from
        /// timing or wording.
        public var inferred: Pill?
        /// What it is: "#launch, 8 messages", a task's name.
        public var title: String?
        /// The day its newest part was said: "Tue 17 Nov".
        public var date: String?
        /// The line that proves the relation, word for word.
        public var quote: String?
        /// One sentence: what it is and why it bears on the meeting.
        public var why: String?
        /// The button that opens it where it came from, outside the app.
        public var links: [SourceLink]
        /// The button that opens its page, where it is a task.
        public var page: ButtonPresentation?
        /// "Not related": the owner's correction, and the link leaves.
        public var remove: ButtonPresentation?

        public init(
            id: String, pill: Pill, inferred: Pill? = nil, title: String? = nil, date: String? = nil, quote: String? = nil, why: String? = nil,
            links: [SourceLink] = [], page: ButtonPresentation? = nil, remove: ButtonPresentation? = nil
        ) {
            self.id = id
            self.pill = pill
            self.inferred = inferred
            self.title = title
            self.date = date
            self.quote = quote
            self.why = why
            self.links = links
            self.page = page
            self.remove = remove
        }
    }

    /// The tasks that share a person with the meeting and nothing else:
    /// one closed line that says how many, which opens in place to them.
    public struct Held: Codable, Equatable, Hashable, Sendable {
        /// "Three other open items name someone here and are not about
        /// this meeting."
        public var line: String
        /// The ones the dossier lists. Empty where it holds only the
        /// count: the line then opens to nothing, and is drawn as words.
        public var tasks: [TaskLine]
        /// "Two more are not listed.", where there are more than it lists.
        public var more: String?

        public init(line: String, tasks: [TaskLine] = [], more: String? = nil) {
            self.line = line
            self.tasks = tasks
            self.more = more
        }
    }

    /// Where it is and how many are in it: "Google Meet, 12 people".
    public var meta: String?
    public var chips: Chips
    public var purpose: String?
    public var overlap: OverlapCard?
    /// What bears on it, the best first: three at most.
    public var related: [Related]
    /// "To raise": square tick rows the view keeps to itself.
    public var raise: [String]
    /// What the invitation itself links, one button each.
    public var invite: [SourceLink]
    /// "Open between you and Tomas", over `between`.
    public var betweenTitle: String?
    /// For a meeting with one other person: the open and suggested tasks
    /// that name them.
    public var between: [TaskLine]
    public var held: Held?
    /// "Checked at 06:42.": when the dossier was checked against its sources.
    public var checked: String?
    /// "Join", when it is on or about to start.
    public var join: ButtonPresentation?
    public var moss: MossBox?
    /// The event's own page in its calendar, as a button that leaves the app.
    public var links: [SourceLink] = []
    /// Detected meeting subtype (1:1, Interview, External, Standup, etc.).
    public var subtype: MeetingSubtype? = nil
    /// Full attendee names for display when expanded.
    public var attendeeNames: [String] = []
    /// Live fallback related records when a dossier is absent or sparse.
    public var liveRelated: [RelatedRecord] = []
    /// Contextual action buttons tailored to the meeting subtype.
    public var actions: [RecordAction] = []
    /// The label over each part.
    public var labels = MeetingLabels()

    public init(
        meta: String? = nil, chips: Chips = .none, purpose: String? = nil, overlap: OverlapCard? = nil, related: [Related] = [],
        raise: [String] = [], invite: [SourceLink] = [], betweenTitle: String? = nil, between: [TaskLine] = [], held: Held? = nil,
        checked: String? = nil, join: ButtonPresentation? = nil, moss: MossBox? = nil
    ) {
        self.meta = meta
        self.chips = chips
        self.purpose = purpose
        self.overlap = overlap
        self.related = related
        self.raise = raise
        self.invite = invite
        self.betweenTitle = betweenTitle
        self.between = between
        self.held = held
        self.checked = checked
        self.join = join
        self.moss = moss
    }
}

// MARK: Tasks

/// A task as one line of a list on a page: it opens the task's page.
public struct TaskLine: Codable, Equatable, Hashable, Sendable, Identifiable {
    public var id: String
    /// `.task`, or `.done` once finished.
    public var glyph: Glyph
    public var title: String
    /// "Today", "Comes back Fri 20 Nov", "Due Fri 20 Nov", "Done at 11:52".
    public var line: String?
    /// The urgent pill, or Suggested on one the assistant suggests for today.
    public var pill: Pill?
    public var stripe: Stripe
    /// The task it is a step of, where it is drawn on its own and not under
    /// it: "In Triage the Vigil findings".
    public var context: String?
    /// Where it stands under the task it is a step of, where it is drawn
    /// under it, and its own steps.
    public var nesting: Nesting
    public var opens: TodayRoute?
    /// The tick that ends its line, as a row of the day's does: open, it
    /// finishes the task with the countdown every tick has; filled, on one
    /// that is done, it takes that back. Nil on a line that only names a
    /// task: what a suggestion repeats, what a meeting's dossier holds.
    public var tick: ButtonPresentation?
    /// Done, on a line whose filled tick says so: its glyph stays the
    /// kind's and its title is crossed out, as a done row of the day's is.
    public var done: Bool
    /// What a long press on the line offers, where it ends with the tick
    /// of an open task: Done and Won't do, as a row of the day's does
    /// (`Row.menu`). Empty on every other line.
    public var menu: [ButtonPresentation]

    public init(
        id: String, glyph: Glyph = .task, title: String, line: String? = nil, pill: Pill? = nil, stripe: Stripe = .none, context: String? = nil,
        nesting: Nesting = .none, opens: TodayRoute?, tick: ButtonPresentation? = nil, done: Bool = false, menu: [ButtonPresentation] = []
    ) {
        self.id = id
        self.glyph = glyph
        self.title = title
        self.line = line
        self.pill = pill
        self.stripe = stripe
        self.context = context
        self.nesting = nesting
        self.opens = opens
        self.tick = tick
        self.done = done
        self.menu = menu
    }
}

/// A task, open: in the day as the current item, or as its own page. It
/// holds no button that finishes the task: its row's tick, which the
/// opened row and the page's title keep, is what does.
public struct TaskCard: Codable, Equatable, Sendable, Identifiable {
    public struct Left: Codable, Equatable, Hashable, Sendable {
        /// "Where you left it, 13:55".
        public var heading: String
        public var text: String

        public init(heading: String, text: String) {
            self.heading = heading
            self.text = text
        }
    }

    /// A lightweight knowledge-graph provenance chip explaining why a task or origin was linked.
    public struct ProvenanceChip: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var label: String
        public var rationale: String
        public var sourceLabel: String
        public var confidence: Int
        public var sources: [String]

        public init(
            id: String, label: String, rationale: String, sourceLabel: String, confidence: Int, sources: [String] = []
        ) {
            self.id = id
            self.label = label
            self.rationale = rationale
            self.sourceLabel = sourceLabel
            self.confidence = confidence
            self.sources = sources
        }
    }

    /// One schema-driven editable field rendered on a Chief of Staff preparation action card.
    public struct PrepActionField: Codable, Equatable, Hashable, Sendable, Identifiable {
        public enum Kind: Codable, Equatable, Hashable, Sendable {
            case text(multiline: Bool)
            case choice([String])
            case toggle
            case integer
            case number
            case json
        }

        public var id: String
        public var label: String
        public var description: String
        public var kind: Kind
        public var required: Bool
        public var value: JSONValue

        public init(
            id: String, label: String, description: String = "", kind: Kind = .text(multiline: false),
            required: Bool = false, value: JSONValue = .null
        ) {
            self.id = id
            self.label = label
            self.description = description
            self.kind = kind
            self.required = required
            self.value = value
        }
    }

    /// Editable, human-approved provider action rendered on a Chief of Staff preparation brief.
    public struct PrepActionCard: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var kind: String
        public var callable: String
        public var label: String
        public var summary: String
        public var fields: [PrepActionField]
        public var payload: JSONObject
        public var effect: String
        public var approval: String
        public var targetLabel: String?
        public var supported: Bool
        public var unsupportedReason: String?
        public var requiresCountdown: Bool

        public init(
            id: String, kind: String, callable: String, label: String, summary: String = "",
            fields: [PrepActionField] = [], payload: JSONObject = [:], effect: String = "none",
            approval: String = "none", targetLabel: String? = nil, supported: Bool = true,
            unsupportedReason: String? = nil, requiresCountdown: Bool = false
        ) {
            self.id = id
            self.kind = kind
            self.callable = callable
            self.label = label
            self.summary = summary
            self.fields = fields
            self.payload = payload
            self.effect = effect
            self.approval = approval
            self.targetLabel = targetLabel
            self.supported = supported
            self.unsupportedReason = unsupportedReason
            self.requiresCountdown = requiresCountdown
        }
    }

    /// Chief of Staff preparation brief card (`✨ Chief of Staff Prep`).
    public struct PrepCard: Codable, Equatable, Sendable {
        public enum State: String, Codable, Hashable, Sendable {
            case none
            case requested
            case ready
            case countdown
            case executing
            case approved
            case dismissed
            case failed
        }

        public var taskID: String
        public var prepID: String?
        public var state: State
        public var summary: String?
        public var riskLevel: String?
        public var confidence: Int?
        public var missingChecks: [String] = []
        public var sources: [SourceLink] = []
        public var actions: [PrepActionCard] = []
        public var countdownUntil: Date?
        public var pendingActionID: String?
        public var error: String?

        public init(
            taskID: String, prepID: String? = nil, state: State, summary: String? = nil, riskLevel: String? = nil,
            confidence: Int? = nil, missingChecks: [String] = [], sources: [SourceLink] = [], actions: [PrepActionCard] = [],
            countdownUntil: Date? = nil, pendingActionID: String? = nil, error: String? = nil
        ) {
            self.taskID = taskID
            self.prepID = prepID
            self.state = state
            self.summary = summary
            self.riskLevel = riskLevel
            self.confidence = confidence
            self.missingChecks = missingChecks
            self.sources = sources
            self.actions = actions
            self.countdownUntil = countdownUntil
            self.pendingActionID = pendingActionID
            self.error = error
        }
    }

    public var id: String
    public var chips: Chips
    /// Why it matters, where a record says so and the row's own line says
    /// something else: a row of Next says why it is there, and opened it
    /// says this first. Nil on the task's own page, whose line says it.
    public var why: String?
    /// The task's description, all of it, as Markdown: an open task shows
    /// what it holds, in the day as on its own page.
    public var details: String?
    public var left: Left?
    /// "Put off three times.", from the third time.
    public var deferred: String?
    /// "Marked urgent, and waiting", with who marked it and its options.
    public var markedTitle: String?
    public var marked: MarkedBlock?
    /// "Flag", "Project" (for one the owner typed), "When".
    public var doors: [Door]
    /// "Done at 11:52."
    public var said: String?
    public var moss: MossBox?
    /// What it was made from, as buttons that leave the app: its page at
    /// the source ("Slack"), and the record itself. Empty where it was made
    /// from nothing (the owner typed it), and where its reply or its brief,
    /// drawn in full, carries the same links.
    public var links: [SourceLink] = []
    /// Related records composed from the task's origin, artifacts, URL, and open steps.
    public var related: [RelatedRecord] = []
    /// Grounded knowledge-graph provenance chips explaining links (`mneme.rxtx.dev/memory/relation`).
    public var provenance: [ProvenanceChip] = []
    /// Classified origin record kind when the task came from a PR, Slack, Email, Linear, etc.
    public var closure: TaskClosureProposal?
    public var originKind: RecordKind? = nil
    /// Contextual action buttons for this task.
    public var actions: [RecordAction] = []
    /// Chief of Staff preparation brief and human-approved actions (`mneme.rxtx.dev/assistant/prep`).
    public var prep: PrepCard? = nil
    /// Scheduled actions targeting this task (`core/scheduledaction`, state == scheduled).
    public var scheduledActions: [ScheduledActionItem] = []
    /// Its steps, under the label `stepsLabel`; nil where it has none.
    public var steps: Steps?
    /// "Steps".
    public var stepsLabel = PageLabels().steps
    /// "Add a step", on its own page while it is open and the repository's
    /// tasks can hold steps.
    public var addStep: StepField?
    /// "You opened this at 11:42": the owner went to its place from the app.
    public var opened: OpenedMark?
    /// The reply to what it was made from, where it was made from a chat
    /// message or judged an answer: the quoted ask, what was said since,
    /// one field, and how its send stands (proposal 111).
    public var reply: ReplyCard?
    /// The brief for an agent session, where its check asks for one or it
    /// has a place: composed by the app from records.
    public var brief: SessionBrief?
    /// Who has it, and "Waiting on…".
    public var holding: Holding?

    public init(
        id: String, chips: Chips = .none, why: String? = nil, details: String? = nil, left: Left? = nil, deferred: String? = nil,
        markedTitle: String? = nil, marked: MarkedBlock? = nil, doors: [Door] = [], said: String? = nil, moss: MossBox? = nil
    ) {
        self.id = id
        self.chips = chips
        self.why = why
        self.details = details
        self.left = left
        self.deferred = deferred
        self.markedTitle = markedTitle
        self.marked = marked
        self.doors = doors
        self.said = said
        self.moss = moss
    }
}

// MARK: What cannot wait

/// The urgent card. Under its title: the urgent pill with who set it and
/// when, the text, who else says so, then its
/// options with none selected.
public struct UrgentCard: Codable, Equatable, Sendable, Identifiable {
    public struct Voice: Codable, Equatable, Hashable, Sendable {
        public var who: String
        public var says: String

        public init(who: String, says: String) {
            self.who = who
            self.says = says
        }
    }

    /// The task's id.
    public var id: String
    /// After the pill: "The on-call paged you at 11:38."
    public var setBy: String
    public var text: String?
    /// Who else says it cannot wait, and why.
    public var voices: [Voice]
    /// "Moss cannot be reached, so nobody has checked this."
    public var unchecked: String?
    public var options: OptionList
    public var chosen: String?
    public var ready: ReadyMessage?
    public var project: ProjectChip?
    /// "Done", on a task that was marked urgent.
    public var done: ButtonPresentation?
    public var said: String?
    public var moss: MossBox?
    /// What it was made from, as buttons that leave the app: its page at
    /// the source ("Slack"), and the record itself. Empty where it was made
    /// from nothing: the owner typed it.
    public var links: [SourceLink] = []
    /// Its steps, under the label `stepsLabel`; nil where it has none.
    public var steps: Steps?
    /// "Steps".
    public var stepsLabel = PageLabels().steps
    /// "Add a step", on its own page while it is open and the repository's
    /// tasks can hold steps.
    public var addStep: StepField?

    public init(
        id: String, setBy: String, text: String? = nil, voices: [Voice] = [], unchecked: String? = nil, options: OptionList,
        chosen: String? = nil, ready: ReadyMessage? = nil, project: ProjectChip? = nil, done: ButtonPresentation? = nil, said: String? = nil,
        moss: MossBox? = nil
    ) {
        self.id = id
        self.setBy = setBy
        self.text = text
        self.voices = voices
        self.unchecked = unchecked
        self.options = options
        self.chosen = chosen
        self.ready = ready
        self.project = project
        self.done = done
        self.said = said
        self.moss = moss
    }
}

/// The assistant, about something flagged High that will not be finished:
/// it says so and asks where it goes. The answer stays and can be changed.
public struct UnfinishedCard: Codable, Equatable, Hashable, Sendable, Identifiable {
    public var id: String
    /// "Moss, about something flagged High".
    public var heading: String
    /// "The vendor check will not be finished before Tomas at 14:20. Where
    /// does it go?"
    public var line: String
    public var left: String?
    public var options: OptionList
    public var chosen: String?
    public var project: ProjectChip?

    public init(
        id: String, heading: String = "Moss, about something flagged High", line: String, left: String? = nil, options: OptionList,
        chosen: String? = nil, project: ProjectChip? = nil
    ) {
        self.id = id
        self.heading = heading
        self.line = line
        self.left = left
        self.options = options
        self.chosen = chosen
        self.project = project
    }
}

// MARK: The end of the day

/// The wrap: a save card. Where each unfinished thing goes is a list with
/// the assistant's option selected, and one button saves them all and
/// closes the day.
public struct WrapCard: Codable, Equatable, Sendable {
    public struct Done: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var title: String
        /// "11:52", or "open".
        public var time: String
        public var done: Bool
        public var stripe: Stripe

        public init(id: String, title: String, time: String, done: Bool, stripe: Stripe = .none) {
            self.id = id
            self.title = title
            self.time = time
            self.done = done
            self.stripe = stripe
        }
    }

    public struct Carry: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var title: String
        public var why: String
        public var options: OptionList

        public init(id: String, title: String, why: String, options: OptionList) {
            self.id = id
            self.title = title
            self.why = why
            self.options = options
        }
    }

    public struct Titled: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var title: String
        public var line: String

        public init(id: String, title: String, line: String) {
            self.id = id
            self.title = title
            self.line = line
        }
    }

    /// "Done today": what was flagged High, done or still open.
    public var done: [Done]
    /// "13 tasks done today": every task finished today, counted once.
    /// They are the rows of "Earlier today", and are not written out a
    /// second time here.
    public var others: String?
    /// "Suggested tasks: twelve made tasks and one dismissed."
    public var suggested: String?
    /// "Moved earlier today".
    public var moved: [Titled]
    /// "Carries over: where does each go?"
    public var carry: [Carry]
    /// "Won't do".
    public var dismissed: [Titled]
    /// "Tomorrow": what is first.
    public var tomorrow: String?
    /// "Sent from Today in your name, 2": every receipt of the day, each
    /// with its words, where it went, how it was approved and how it
    /// stands. Nil on a day with none.
    public var sent: SentSection?
    public var save: SaveRow
    /// The label over each part.
    public var labels = WrapLabels()

    public init(
        done: [Done] = [], others: String? = nil, suggested: String? = nil, moved: [Titled] = [], carry: [Carry] = [], dismissed: [Titled] = [],
        tomorrow: String? = nil, save: SaveRow
    ) {
        self.done = done
        self.others = others
        self.suggested = suggested
        self.moved = moved
        self.carry = carry
        self.dismissed = dismissed
        self.tomorrow = tomorrow
        self.save = save
    }
}
