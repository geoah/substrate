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

    /// "Waiting on…": the owner says they are waiting on this person for
    /// the task. It takes effect at once: the task leaves Next until
    /// something is said in its thread, or three quiet days pass.
    case waitOn(task: String, name: String)
    /// "Give it to me": a task the owner is waiting on someone for is the
    /// owner's again, at once.
    case giveToMe(task: String)

    // MARK: Looks done

    /// "Still open": a task offered as done is not, by the owner's word.
    /// It is offered as done no more, until a later check finds it so.
    case stillOpen(task: String)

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
    /// and sent to the assistant with it, as "Bad suggestion" on a suggestion is.
    case wrong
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
        /// The sentence that makes it the owner's, word for word, as a
        /// check found it in the message. Nil where no check quoted one: a
        /// task's own description is its maker's words and is never drawn
        /// as what someone said.
        public var quote: String?
        /// "Lena, Tue 1 Dec 18:55". Nil where the row's own line says so
        /// already.
        public var line: String?
        public var links: [SourceLink]

        public init(quote: String? = nil, line: String? = nil, links: [SourceLink] = []) {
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
        /// "Tue 1 Dec 12:29", "today 09:02".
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
    ///
    /// Where the ask has no thread of its own the read is of the whole
    /// conversation since, most of it about other things. The card then
    /// draws what was said up to and including the owner's own first
    /// reply (`lines`), and the rest (`rest`) stands behind one line that
    /// opens in place (`more`, "26 more in this conversation").
    public struct Since: Codable, Equatable, Hashable, Sendable {
        public var label: String
        /// What is drawn at once, the oldest first. A person is written by
        /// their whole name the first time and by their first name after.
        public var lines: [Line]
        /// What stands behind `more`, in the same order. Empty where
        /// everything is drawn at once.
        public var rest: [Line]
        /// "26 more in this conversation": the line that opens in place
        /// to `rest`. Nil where there is none.
        public var more: String?
        /// "Reading the thread…", "Nothing was said since.", "Could not
        /// read the thread just now.", or when it was read.
        public var note: String?
        public var reading: Bool

        public init(
            label: String = "Since then", lines: [Line] = [], rest: [Line] = [], more: String? = nil, note: String? = nil, reading: Bool = false
        ) {
            self.label = label
            self.lines = lines
            self.rest = rest
            self.more = more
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

        /// How much of the wait is left at an instant, from 1 to 0.
        public func left(at now: Date) -> Double {
            let whole = ends.timeIntervalSince(began)
            guard whole > 0 else { return 0 }
            return max(0, min(1, ends.timeIntervalSince(now) / whole))
        }

        /// The line at an instant, counting down by the second: "Sending
        /// in 7 seconds", "Sending in 1 second", and at zero "Sending…".
        public func line(at now: Date) -> String {
            let seconds = Int(max(0, min(ends.timeIntervalSince(began), ends.timeIntervalSince(now))).rounded(.up))
            return seconds == 0 ? "Sending\u{2026}" : "Sending in \(seconds) \(seconds == 1 ? "second" : "seconds")"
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
            /// "Kept, so Moss suggests better."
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
    /// Said over the facts where no question stands over them: "Moss found".
    public var factsLabel: String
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
        notice: String? = nil, doubt: Doubt? = nil, sent: String? = nil, sentLink: SourceLink? = nil, answers: Answers? = nil,
        factsLabel: String = "Moss found"
    ) {
        self.id = id
        self.state = state
        self.ask = ask
        self.question = question
        self.since = since
        self.facts = facts
        self.factsLabel = factsLabel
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

    /// Whether the card's one filled button is the reply's: Send, the
    /// countdown that stands in its place, or "Copy and open".
    public var leads: Bool { send != nil || countdown != nil || copy != nil }
}

/// One reply on its way, or one whose last send did not go, as the screen
/// says it wherever the owner is in the app. A send follows the owner:
/// pressing Send was their decision and its ten seconds are a way back, as
/// a mail's "Undo send" is, so a tap on another row takes nothing back, and
/// the way back does not leave the screen with the reply's card. A view
/// draws a line of this at the bottom of the window whenever that reply's
/// own card is not on the screen showing it, and never beside the card:
/// one Stop for one send on one screen.
///
/// The pane holds one for every reply past its Send and not yet answered
/// by its provider, and one for every reply whose last send did not go, in
/// the order the sends began (`PanePresentation.sends`). A reply that went
/// has none: its task is finished, as a tick finishes one.
public struct SendLine: Codable, Equatable, Hashable, Sendable, Identifiable {
    public enum State: String, Codable, Hashable, Sendable {
        /// The ten seconds: `countdown` is drawn, and its button stops it.
        case counting
        /// Past zero: the receipt is kept, the thread read, the message
        /// posted. No tap takes it back any more.
        case sending
        /// It did not go: `notice` says why, and the words are in the
        /// reply's field again.
        case notSent
    }

    /// The task's id.
    public var id: String
    /// The task's name. It is not drawn: where the reply goes says which
    /// it is. A screen reader is told it (`said`).
    public var title: String
    public var state: State
    /// "To Leo, direct message": where it goes, or where it was to go.
    public var goes: String?
    /// What a screen reader is told the line is of: where the reply goes
    /// and the task it answers.
    public var said: String
    /// The ten seconds, with their Stop: the reply's own (`ReplyCard.countdown`).
    public var countdown: ReplyCard.Countdown?
    /// "Sending…", past zero.
    public var sending: String?
    /// "Marcus Bell wrote since. Not sent."
    public var notice: String?
    /// "Open the reply": on a line that did not go, the way to the task's
    /// page (`opens`), where a view brings the reply into view. Nil where
    /// the task is no longer there.
    public var open: ButtonPresentation?
    /// "Close": puts a line that did not go away without opening it. It
    /// sends nothing: the notice stays on the reply's card, and a view
    /// remembers that the owner has had it.
    public var close: ButtonPresentation?

    public init(
        id: String, title: String, state: State, goes: String? = nil, said: String = "", countdown: ReplyCard.Countdown? = nil,
        sending: String? = nil, notice: String? = nil, open: ButtonPresentation? = nil, close: ButtonPresentation? = nil
    ) {
        self.id = id
        self.title = title
        self.state = state
        self.goes = goes
        self.said = said
        self.countdown = countdown
        self.sending = sending
        self.notice = notice
        self.open = open
        self.close = close
    }

    /// The task's page, where the reply is.
    public var page: TodayRoute { .task(id) }
}

/// The brief for an agent session on a task: what the session is started
/// with, composed by the app from records and never written by a model.
/// Two opening sentences: what is below and what to do with it, which says
/// that someone asked only where a record names who and that the words are
/// the owner's only where a record says so, then one fixed sentence that
/// says to change nothing. Then what the task was made from as a
/// quotation, under whose words they are, when and where; the links to its
/// source and its record; the task's name; then what the owner adds to
/// every brief. A view shows all of it before anything is started. Nothing
/// runs until the owner sends it at the host.
///
/// It is one text (`brief`, and `prompt` with the recipe), which is what
/// is copied and handed over, and the same in parts for a view to draw on
/// the card it stands on: `opening`, the lines `over` the quotation, the
/// words quoted (`quote`) and the `links`. A view draws the parts and
/// never the text: the marks a plain text needs ("> " before a quoted
/// line, an address written out) are not drawn as words, and the task's
/// name, which the card's title says, is not said again.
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
    /// "Brief for a session": the one line it stands behind where it is
    /// not the task's first step, which opens in place to the rest.
    public var title: String
    /// It is the task's first step (the check judged that something must
    /// be looked up first): drawn in full in the opened row. Else it
    /// stands behind `title`, closed until it is opened.
    public var first: Bool
    public var label: String
    /// The composed text, without the recipe.
    public var brief: String
    /// Its opening sentences, as the text has them: what is below, what to
    /// do with it, and that nothing is to be changed.
    public var opening: String
    /// The lines over the quotation, as the text has them: whose words
    /// they are, when and where ("Priya asked Wed 18 Nov 15:20, in
    /// Linear:"). Empty where nothing is drawn as a quotation and no
    /// record says where the task is from.
    public var over: [String]
    /// What the task was made from, the words alone: a view draws them as
    /// a quotation. Nil where the text quotes only the task's own name,
    /// which the card's title has said.
    public var quote: String?
    /// The links the text writes out, each a button that leaves the app:
    /// the task's page at its source, its record, and the place its
    /// description names where it has no page.
    public var links: [SourceLink]
    public var recipe: Recipe?
    /// The brief and the recipe as one text: what "Copy the brief" copies,
    /// and what the session starts with.
    public var prompt: String
    /// "Start a session": opens the host's new-session address with the
    /// prompt in it. Nil where the owner keeps no such address.
    public var start: ButtonPresentation?
    /// "Copy the brief": the view copies `prompt`.
    public var copy: ButtonPresentation
    /// Said once it was copied: "Copied."
    public var copied: String
    public var note: String

    public init(
        id: String, title: String = "Brief for a session", first: Bool = false, label: String = "Brief", brief: String, opening: String = "",
        over: [String] = [], quote: String? = nil, links: [SourceLink] = [], recipe: Recipe? = nil,
        prompt: String, start: ButtonPresentation? = nil, copy: ButtonPresentation = ButtonPresentation("Copy the brief", role: .quiet),
        copied: String = "Copied.", note: String
    ) {
        self.id = id
        self.title = title
        self.first = first
        self.label = label
        self.brief = brief
        self.opening = opening
        self.over = over
        self.quote = quote
        self.links = links
        self.recipe = recipe
        self.prompt = prompt
        self.start = start
        self.copy = copy
        self.copied = copied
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
    /// "Asked you something Tue 1 Dec 12:29", "Finished Tue 1 Dec 23:08",
    /// "Running, last active today 11:28", "Quiet since today 10:40".
    public var line: String
    /// What runs it and where, once: "Claude Code on studio".
    public var place: String?
    /// What it asked, while it waits.
    public var question: String?
    /// The end of its last answer.
    public var last: String?
    /// It asked something, or it ended and nobody looked.
    public var needsYou: Bool
    /// Said over the tasks it works on: "Tasks".
    public var tasksLabel: String
    public var tasks: [Held]
    /// "Open the session": its own page at the host.
    public var open: ButtonPresentation?
    /// The same as the button a line ends with, where the line is the
    /// session's own and its name is said already: "Open".
    public var step: FirstStep?

    public init(
        id: String, title: String, line: String, place: String? = nil, question: String? = nil, last: String? = nil, needsYou: Bool = false,
        tasksLabel: String = "Tasks", tasks: [Held] = [], open: ButtonPresentation? = nil, step: FirstStep? = nil
    ) {
        self.id = id
        self.title = title
        self.line = line
        self.place = place
        self.question = question
        self.last = last
        self.needsYou = needsYou
        self.tasksLabel = tasksLabel
        self.tasks = tasks
        self.open = open
        self.step = step
    }
}

/// Who has an open task, and the way to change it, as its opened row and
/// its page draw it. A task is with a person by the owner's own word
/// alone: a tap on a row of `door` says it, at once, and `give` takes it
/// back, at once.
public struct Holding: Codable, Equatable, Hashable, Sendable {
    /// "Waiting on Dana since Thu 3 Dec", while the owner's word stands;
    /// "In a session: Fix the flaky upload test", while a session has it.
    /// Nil while the task is the owner's.
    public var line: String?
    /// "Give it to me", beside `line`, where the owner is waiting on
    /// someone and the repository can keep the answer.
    public var give: ButtonPresentation?
    /// "Waiting on…": one list of round rows, the people of the task's
    /// thread and who asked, each by name, never the owner. Who the check
    /// suggests is first, with the Suggested pill, who wrote the line the
    /// reading rests on and when (`OptionRow.line`), and that line
    /// (`quote`). Nobody is selected for the owner: the row drawn filled is
    /// who the owner chose. Nil where there is nobody to offer, and where
    /// the repository cannot keep the word.
    public var door: Door?

    public init(line: String? = nil, give: ButtonPresentation? = nil, door: Door? = nil) {
        self.line = line
        self.give = give
        self.door = door
    }
}

/// A task the owner is waiting on someone for, as a row of the page of
/// what is not with them. It is a task's row, as Next's are: its title,
/// its project with "Give it to me" at that line's end, who has it as its
/// reason, and its tick: a task that is with someone else can still be
/// marked done.
public struct WaitingRow: Codable, Equatable, Hashable, Sendable, Identifiable {
    /// The task's id.
    public var id: String
    public var title: String
    public var page: TodayRoute
    public var stripe: Stripe
    /// The project it is on, said before who has it, as a row of Next
    /// says its project. Nil on no project.
    public var project: ProjectChip?
    /// Who the owner waits on, and since when the owner said so: "Waiting
    /// on Dana since Thu 3 Dec", as the task's own row and card say it.
    public var line: String
    /// Who waits on the owner for it, in the words a row of Next says it
    /// in: "Lena asked Wed 18 Nov 09:48", "Lena is waiting since Wed 18
    /// Nov". A second line of its reason. Nil where nobody is said to, or
    /// only the person waited on.
    public var waiting: String?
    /// "Give it to me". Nil where the repository cannot keep the answer.
    public var give: ButtonPresentation?
    /// Empty: it finishes the task, after the countdown every tick has.
    public var tick: ButtonPresentation?
    /// What a long press on it offers, as every task's row does
    /// (`Row.menu`): Done and Won't do.
    public var menu: [ButtonPresentation]

    public init(
        id: String, title: String, stripe: Stripe = .none, project: ProjectChip? = nil, line: String, waiting: String? = nil,
        give: ButtonPresentation? = nil, tick: ButtonPresentation? = nil, menu: [ButtonPresentation] = []
    ) {
        self.id = id
        self.title = title
        page = .task(id)
        self.stripe = stripe
        self.project = project
        self.line = line
        self.waiting = waiting
        self.give = give
        self.tick = tick
        self.menu = menu
    }
}

/// "Not with you now": where a thing is while nobody needs the owner. Not
/// a list to work through: each one comes back by itself.
public struct NotWithYouPage: Codable, Equatable, Hashable, Sendable {
    public var title: String
    public var waitingLabel: String
    public var waiting: [WaitingRow]
    public var sessionsLabel: String
    public var sessions: [SessionRow]
    /// Said where both groups are empty.
    public var empty: String?

    public init(
        title: String = "Not with you now", waitingLabel: String = "Waiting on someone", waiting: [WaitingRow] = [],
        sessionsLabel: String = "In a session", sessions: [SessionRow] = [], empty: String? = nil
    ) {
        self.title = title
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
    /// "You pressed Send at 11:43".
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
