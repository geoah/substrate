import Foundation

// Where each thing starts (proposal 111), as values a view draws: an opened
// reply with its send, the brief for an agent session, who has a task, the
// sessions, and what was sent in the owner's name. Every word is here, and
// a view decides nothing.

/// What a person can do where a thing starts. Each is a `TodayCommand`
/// (`.start(…)`), and the buttons below already carry theirs.
public enum StartCommand: Codable, Equatable, Hashable, Sendable {
    // MARK: Answer

    /// A task's reply was opened: the thread it goes to is read from its
    /// provider now, and a reply that may have gone is looked for there.
    case reply(task: String)
    /// What is typed into "Your reply". A view may send it as the owner
    /// types or keep the field to itself until Send: it is kept on the
    /// device either way, so a withdrawn send still has its words.
    case typed(task: String, text: String)
    /// Send: ten seconds begin, and nothing goes out before they end.
    /// `text` is the field as it stands where the view kept it to itself;
    /// nil sends what `typed` last said.
    case send(task: String, text: String? = nil)
    /// The same button while it counts: the send is taken back.
    case stop(task: String)
    /// A reply that may have gone is looked for in its thread again.
    case check(task: String)
    /// "It did not go": a reply that may have gone, and that the thread
    /// does not hold, is settled as not sent and the field comes back.
    /// Where no look can settle it, it is the owner's own word, taken once
    /// they opened the thread from the row.
    case didNotGo(task: String)
    /// "It went": a reply that may have gone, which no look at the thread
    /// can settle, is settled as sent by the owner's own word, and its
    /// task is finished. Taken only once they opened the thread from the
    /// row.
    case went(task: String)

    // MARK: Open, and coming back

    /// The task's place was opened outside the app: that is remembered.
    case open(task: String)

    // MARK: Not with you now

    /// "Give it to me": a task someone else has is the owner's again, at
    /// once, and the checker is told.
    case giveToMe(task: String)

    // MARK: The other answers under a reply's field

    /// One of the other answers was picked, or with nil none is: a pick
    /// writes nothing until its Save.
    case answer(task: String, ReplyAnswer?)
    /// Save, under the other answers: what was picked is done. `words` is
    /// what was typed under "Wrong, and why", which is the view's until
    /// then.
    case saveAnswer(task: String, words: String? = nil)
}

/// What the owner can say of an ask in place of a reply, under the
/// reply's field.
public enum ReplyAnswer: String, Codable, Hashable, Sendable, CaseIterable {
    /// Not now: an open task moves to tomorrow, as "When" moves it.
    case notNow
    /// Not mine: a suggestion is dismissed and an open task dropped, and a
    /// correction says so for whoever suggests tasks.
    case notMine
    /// Wrong, and why: the owner's words, kept as a correction on the task
    /// and sent to the assistant with it, as "Other" on a suggestion is.
    case wrong
}

/// The first real step of a task, by the design's table: what the button
/// that ends its row does.
public enum FirstStep: String, Codable, Hashable, Sendable {
    /// Opens the row to the quoted ask and one field.
    case answer
    /// Opens the row to the brief for an agent session.
    case session
    /// Opens the task's place, and remembers the owner went.
    case open
    /// The row opens to the task as it always did.
    case none
}

/// A task's place outside the app: a pull request, a document, a mail, a
/// thread.
public struct TaskPlace: Codable, Equatable, Hashable, Sendable {
    /// The place, as a button names it: "Slack", "GitHub".
    public var name: String
    public var url: String

    public init(name: String, url: String) {
        self.name = name
        self.url = url
    }
}

/// A reply, opened: the ask as a quotation, what was said since, what the
/// checker found, one field, where it goes and how its send stands.
public struct ReplyCard: Codable, Equatable, Hashable, Sendable, Identifiable {
    public enum State: String, Codable, Hashable, Sendable {
        /// The field is the owner's.
        case writing
        /// Send was pressed: `countdown` is drawn and its button stops it.
        case counting
        /// Past zero: the thread is read, the receipt kept, the message posted.
        case sending
        /// A reply may have gone: there is no field and no Send.
        case doubt
        /// It went.
        case sent
    }

    /// The ask, quoted, with who said it, when, and the way to it.
    public struct Ask: Codable, Equatable, Hashable, Sendable {
        public var quote: String
        /// "Lena, Tue 1 Dec 18:55".
        public var line: String?
        public var links: [SourceLink]

        public init(quote: String, line: String? = nil, links: [SourceLink] = []) {
            self.quote = quote
            self.line = line
            self.links = links
        }
    }

    /// One message said in the thread since the ask.
    public struct Line: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        /// "Lena", or "You".
        public var who: String
        /// "Tue 12:29".
        public var time: String
        public var text: String
        public var mine: Bool

        public init(id: String, who: String, time: String, text: String, mine: Bool = false) {
            self.id = id
            self.who = who
            self.time = time
            self.text = text
            self.mine = mine
        }
    }

    /// What was said in the thread since the ask, read from its provider.
    public struct Since: Codable, Equatable, Hashable, Sendable {
        public var label: String
        public var lines: [Line]
        /// "Reading the thread…", "Nothing was said since.", "Could not
        /// read the thread just now.", or when it was read.
        public var note: String?
        public var reading: Bool

        public init(label: String = "Since then", lines: [Line] = [], note: String? = nil, reading: Bool = false) {
            self.label = label
            self.lines = lines
            self.note = note
            self.reading = reading
        }
    }

    /// A passage the checker found, word for word, with where it is from.
    public struct Fact: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var quote: String
        /// "Slack, #launch".
        public var source: String?
        public var links: [SourceLink]

        public init(id: String, quote: String, source: String? = nil, links: [SourceLink] = []) {
            self.id = id
            self.quote = quote
            self.source = source
            self.links = links
        }
    }

    /// The one field. What is typed goes as it is typed.
    public struct Field: Codable, Equatable, Hashable, Sendable {
        public var label: String
        /// What the core keeps of it: the field starts with these words.
        public var text: String
        public var placeholder: String
        /// The words are on their way as they stand: the field is not typed in.
        public var locked: Bool

        public init(label: String = "Your reply", text: String = "", placeholder: String = "Write your reply", locked: Bool = false) {
            self.label = label
            self.text = text
            self.placeholder = placeholder
            self.locked = locked
        }
    }

    /// The ten seconds between Send and anything going out. A value with
    /// no clock: the view draws how much of `began` to `ends` is left.
    public struct Countdown: Codable, Equatable, Hashable, Sendable {
        public var began: Date
        public var ends: Date
        /// "Sending in 10 seconds".
        public var line: String
        public var stop: ButtonPresentation

        public init(began: Date, ends: Date, line: String, stop: ButtonPresentation) {
            self.began = began
            self.ends = ends
            self.line = line
            self.stop = stop
        }
    }

    /// Where no function can send it: the words go to the clipboard and
    /// the place opens. The core holds no clipboard, so the view copies
    /// `text` (or its own field) and then acts on `button`, which opens the
    /// place and has the core remember that the owner went.
    public struct CopyAndOpen: Codable, Equatable, Hashable, Sendable {
        public var button: ButtonPresentation
        public var text: String
        public var note: String

        public init(button: ButtonPresentation, text: String, note: String) {
            self.button = button
            self.text = text
            self.note = note
        }
    }

    /// The other answers, under the field: one list of round rows with
    /// nothing selected until the owner picks, and one Save. A row's
    /// command picks it; nothing is written before the Save.
    public struct Answers: Codable, Equatable, Hashable, Sendable {
        /// The field "Wrong, and why" shows while it is the pick: what is
        /// typed there is the view's until the Save, which sends it as
        /// `.start(.saveAnswer(task:words:))`.
        public struct Wrong: Codable, Equatable, Hashable, Sendable {
            /// "What is wrong, or what to do instead".
            public var placeholder: String
            /// "Kept for whoever suggests tasks, and sent to Moss with this one."
            public var note: String

            public init(placeholder: String, note: String) {
                self.placeholder = placeholder
                self.note = note
            }
        }

        /// "Instead of a reply".
        public var label: String
        public var options: OptionList
        /// Set while "Wrong, and why" is the pick.
        public var wrong: Wrong?
        /// "Save": enabled once something is picked.
        public var save: ButtonPresentation

        public init(label: String = "Instead of a reply", options: OptionList, wrong: Wrong? = nil, save: ButtonPresentation) {
            self.label = label
            self.options = options
            self.wrong = wrong
            self.save = save
        }
    }

    /// A reply that may have gone.
    public struct Doubt: Codable, Equatable, Hashable, Sendable {
        /// "This may have gone."
        public var line: String
        /// The words that may have gone.
        public var text: String
        /// Why nobody knows, and what the last look at the thread found.
        public var note: String?
        /// The thread, to look: the same address `open` opens. A view
        /// draws `open`, which also tells the core that the owner went.
        public var link: SourceLink?
        public var checking: Bool
        public var check: ButtonPresentation?
        /// "It did not go". Offered once the thread was read and does not
        /// hold it; and, where no look can settle the reply, beside `went`
        /// as the owner's own word.
        public var notGone: ButtonPresentation?
        /// What the owner wrote there since that the look could not tell
        /// from this reply by its words, the oldest first: drawn under
        /// `note` as `Since` draws its lines, so the owner sees what the
        /// app saw. Empty otherwise.
        public var unmatched: [Line]
        /// "Open the thread": a view opens its `url` and sends its
        /// command, as it acts on `CopyAndOpen.button`. Where no look can
        /// settle the reply it is the way forward: the two answers are
        /// offered only once the owner opened the thread by it.
        public var open: ButtonPresentation?
        /// "You opened the thread at 11:46. Did your reply go?", over
        /// `went` and `notGone` where both are the owner's own word.
        public var ask: String?
        /// "It went": the owner's own word, where no look can settle the
        /// reply and they opened the thread from this row.
        public var went: ButtonPresentation?

        public init(
            line: String, text: String, note: String? = nil, link: SourceLink? = nil, checking: Bool = false, check: ButtonPresentation? = nil,
            notGone: ButtonPresentation? = nil, unmatched: [Line] = [], open: ButtonPresentation? = nil, ask: String? = nil,
            went: ButtonPresentation? = nil
        ) {
            self.line = line
            self.text = text
            self.note = note
            self.link = link
            self.checking = checking
            self.check = check
            self.notGone = notGone
            self.unmatched = unmatched
            self.open = open
            self.ask = ask
            self.went = went
        }
    }

    /// The task's id.
    public var id: String
    public var state: State
    public var ask: Ask
    /// The one question the owner is being asked, where the checker wrote one.
    public var question: String?
    /// Nil where the thread cannot be read from its provider.
    public var since: Since?
    public var facts: [Fact]
    /// Nil while a reply may have gone.
    public var field: Field?
    /// "To Lena, direct message". Nil where it cannot be sent from here.
    public var goes: String?
    public var send: ButtonPresentation?
    public var countdown: Countdown?
    /// "Sending…", past zero.
    public var sending: String?
    public var copy: CopyAndOpen?
    /// Why the last send did not go, in place.
    public var notice: String?
    public var doubt: Doubt?
    /// "Sent at 11:43.", and the way to the message.
    public var sent: String?
    public var sentLink: SourceLink?
    /// Not now, Not mine, Wrong and why: there while the field is the
    /// owner's, and nil where the repository can keep none of them.
    public var answers: Answers?

    public init(
        id: String, state: State = .writing, ask: Ask, question: String? = nil, since: Since? = nil, facts: [Fact] = [], field: Field? = nil,
        goes: String? = nil, send: ButtonPresentation? = nil, countdown: Countdown? = nil, sending: String? = nil, copy: CopyAndOpen? = nil,
        notice: String? = nil, doubt: Doubt? = nil, sent: String? = nil, sentLink: SourceLink? = nil, answers: Answers? = nil
    ) {
        self.id = id
        self.state = state
        self.ask = ask
        self.question = question
        self.since = since
        self.facts = facts
        self.field = field
        self.goes = goes
        self.send = send
        self.countdown = countdown
        self.sending = sending
        self.copy = copy
        self.notice = notice
        self.doubt = doubt
        self.sent = sent
        self.sentLink = sentLink
        self.answers = answers
    }
}

/// The brief for an agent session, opened: what the checker wrote, what
/// the owner adds to every brief, and the two ways to use it. Nothing runs
/// until the owner sends it at the host.
public struct SessionBrief: Codable, Equatable, Hashable, Sendable, Identifiable {
    /// The owner's own words added to every brief.
    public struct Recipe: Codable, Equatable, Hashable, Sendable {
        public var label: String
        public var text: String

        public init(label: String = "Added to every brief", text: String) {
            self.label = label
            self.text = text
        }
    }

    /// The task's id.
    public var id: String
    public var label: String
    public var brief: String
    public var recipe: Recipe?
    /// The brief and the recipe as one text: what "Copy the brief" copies,
    /// and what the session starts with.
    public var prompt: String
    /// "Start a session": opens the host's new-session address with the
    /// prompt in it. Nil where the owner keeps no such address.
    public var start: ButtonPresentation?
    /// "Copy the brief": the view copies `prompt`.
    public var copy: ButtonPresentation
    public var note: String

    public init(
        id: String, label: String = "Brief", brief: String, recipe: Recipe? = nil, prompt: String, start: ButtonPresentation? = nil,
        copy: ButtonPresentation = ButtonPresentation("Copy the brief", role: .quiet), note: String
    ) {
        self.id = id
        self.label = label
        self.brief = brief
        self.recipe = recipe
        self.prompt = prompt
        self.start = start
        self.copy = copy
        self.note = note
    }
}

/// That the owner went to a task's place from the app.
public struct OpenedMark: Codable, Equatable, Hashable, Sendable {
    /// "You opened this at 11:42".
    public var line: String
    public var at: Date
    /// It is the place opened last from this device: back in the app, its
    /// row stands opened.
    public var returned: Bool

    public init(line: String, at: Date, returned: Bool = false) {
        self.line = line
        self.at = at
        self.returned = returned
    }
}

/// One agent session, wherever it is drawn: in Next when it asked
/// something or ended unseen, and on the page of what is not with the
/// owner while it runs.
public struct SessionRow: Codable, Equatable, Hashable, Sendable, Identifiable {
    /// A task the session works on.
    public struct Held: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var title: String
        public var page: TodayRoute

        public init(id: String, title: String) {
            self.id = id
            self.title = title
            page = .task(id)
        }
    }

    public var id: String
    public var title: String
    /// "Asked you something Tue 12:29", "Finished Tue 23:08", "Running
    /// since Tue 11:20".
    public var line: String
    /// "Claude Code on studio, in substrate".
    public var place: String?
    /// What it asked, while it waits.
    public var question: String?
    /// The end of its last answer.
    public var last: String?
    /// It asked something, or it ended and nobody looked.
    public var needsYou: Bool
    public var tasks: [Held]
    /// "Open the session": its own page at the host.
    public var open: ButtonPresentation?

    public init(
        id: String, title: String, line: String, place: String? = nil, question: String? = nil, last: String? = nil, needsYou: Bool = false,
        tasks: [Held] = [], open: ButtonPresentation? = nil
    ) {
        self.id = id
        self.title = title
        self.line = line
        self.place = place
        self.question = question
        self.last = last
        self.needsYou = needsYou
        self.tasks = tasks
        self.open = open
    }
}

/// A task the owner is waiting on someone for.
public struct WaitingRow: Codable, Equatable, Hashable, Sendable, Identifiable {
    /// The task's id.
    public var id: String
    public var title: String
    public var page: TodayRoute
    public var stripe: Stripe
    /// "Andrei, since Mon 30 Nov".
    public var line: String
    /// The owner's asking line, word for word, and the way to it.
    public var quote: String?
    public var links: [SourceLink]
    /// "Lena is waiting on you for it."
    public var waiting: String?
    /// "Give it to me". Nil where the repository cannot keep the answer.
    public var give: ButtonPresentation?

    public init(
        id: String, title: String, stripe: Stripe = .none, line: String, quote: String? = nil, links: [SourceLink] = [], waiting: String? = nil,
        give: ButtonPresentation? = nil
    ) {
        self.id = id
        self.title = title
        page = .task(id)
        self.stripe = stripe
        self.line = line
        self.quote = quote
        self.links = links
        self.waiting = waiting
        self.give = give
    }
}

/// "Not with you now": where a thing is while nobody needs the owner. Not
/// a list to work through: each one comes back by itself.
public struct NotWithYouPage: Codable, Equatable, Hashable, Sendable {
    public var title: String
    /// How each comes back, in one sentence.
    public var note: String
    public var waitingLabel: String
    public var waiting: [WaitingRow]
    public var sessionsLabel: String
    public var sessions: [SessionRow]
    /// Said where both groups are empty.
    public var empty: String?

    public init(
        title: String = "Not with you now", note: String, waitingLabel: String = "Waiting on someone", waiting: [WaitingRow] = [],
        sessionsLabel: String = "In a session", sessions: [SessionRow] = [], empty: String? = nil
    ) {
        self.title = title
        self.note = note
        self.waitingLabel = waitingLabel
        self.waiting = waiting
        self.sessionsLabel = sessionsLabel
        self.sessions = sessions
        self.empty = empty
    }

    /// How many things it holds: the number its line in the day says.
    public var count: Int { waiting.count + sessions.count }
}

/// One thing sent from Today in the owner's name, as the close lists it.
public struct ReceiptLine: Codable, Equatable, Hashable, Sendable, Identifiable {
    public enum State: String, Codable, Hashable, Sendable {
        case sent
        /// It may have gone.
        case doubt
        case notSent
        /// It is on its way now.
        case sending
    }

    public var id: String
    public var text: String
    /// "To Lena, direct message".
    public var goes: String?
    /// "Your Send, 11:43".
    public var approved: String
    public var state: State
    /// "Sent.", "This may have gone.", "Not sent: …".
    public var status: String
    /// The message, or for one in doubt its thread.
    public var link: SourceLink?
    /// The task it answered, while that is still there.
    public var page: TodayRoute?

    public init(
        id: String, text: String, goes: String? = nil, approved: String, state: State, status: String, link: SourceLink? = nil, page: TodayRoute? = nil
    ) {
        self.id = id
        self.text = text
        self.goes = goes
        self.approved = approved
        self.state = state
        self.status = status
        self.link = link
        self.page = page
    }
}

/// "Sent from Today in your name, 2": every receipt of the day.
public struct SentSection: Codable, Equatable, Hashable, Sendable {
    public var title: String
    public var lines: [ReceiptLine]

    public init(title: String, lines: [ReceiptLine]) {
        self.title = title
        self.lines = lines
    }
}
