import Foundation
import SubstrateCore
import SubstrateScreens

/// A page. Navigation is the views': a view keeps a path of these and asks
/// the presentation for each (`TodayPresentation.page(_:)`). One level: a
/// page opened from a page takes its place, and back returns.
public enum TodayRoute: Codable, Hashable, Sendable {
    /// The priorities, where a project's flag is set, added or removed.
    case priorities
    /// Every project, under a filter and a search field.
    case projects
    /// One project, by its list's id.
    case project(String)
    /// One person, by the contact's id.
    case person(String)
    /// One meeting, by the occurrence's id.
    case meeting(String)
    /// One task, or one suggested task, by its id.
    case task(String)
    /// The plan of the day.
    case plan
    /// The suggested tasks, one row each.
    case suggested
    /// Every open task, grouped by project.
    case openTasks
    /// What is not with the owner now: the tasks they are waiting on
    /// someone for, and the sessions that run (proposal 111).
    case notWithYou
    /// Updates: everything that came in since the owner stopped the day
    /// before, by project.
    case updates
}

/// What the assistant is asked about: the thing its box sits under. The
/// record goes with the question as the turn's context.
public enum MossSubject: Codable, Hashable, Sendable {
    case task(String)
    case project(String)
    case person(String)
    case meeting(String)
    case update(String)
    /// The day itself: a question typed into "Add or ask".
    case day
}

public extension MossSubject {
    /// What a conversation with the assistant is kept under. A thing has
    /// one conversation for as long as it lives, so a question about a
    /// task a week later follows what was said before; the day has one a
    /// day, in the owner's time zone.
    func scope(on day: CivilDay) -> String {
        switch self {
        case let .task(id): "task:" + id
        case let .project(id): "project:" + id
        case let .person(path): "person:" + path
        case let .meeting(id): "meeting:" + id
        case let .update(id): "update:" + id
        case .day: "day:" + day.description
        }
    }
}

/// The answers a suggested task has, always: the three the assistant may
/// advise, that it is not the owner's, and the owner's own words.
public enum SuggestedAnswer: String, Codable, Hashable, Sendable, CaseIterable {
    /// Keep as a task.
    case task
    /// Done.
    case done
    /// Won't do.
    case dismiss
    /// Not mine: dismissed as "Won't do" does, and kept as a
    /// `today/correction` that says it was never the owner's to do.
    /// Offered only where the repository's corrections can say why.
    case notMine = "notmine"
    /// Bad suggestion: the owner says what is wrong, or what to do
    /// instead, in a field of its own. Offered only where the repository
    /// keeps such words (`today/correction`). With nothing typed it is
    /// what the row's menu writes under the same name: dismissed, and the
    /// fixed words kept.
    case other

    /// The three the assistant may advise. It never advises the owner's words.
    public static let advised: [SuggestedAnswer] = [.task, .done, .dismiss]

    /// Where a save counts it in the day's notes: made a task, already
    /// done, dismissed, told to the assistant. "Not mine" is a dismissal.
    public var counted: Int {
        switch self {
        case .task: 0
        case .done: 1
        case .dismiss, .notMine: 2
        case .other: 3
        }
    }
}

/// What a long press on a task's row offers beside Done, which is the
/// tick's own command (`TodayCommand.row`). An open task has `wontDo`
/// alone; a suggested task has all of them.
public enum RowAnswer: String, Codable, Hashable, Sendable, CaseIterable {
    /// "Keep as a task": a suggested task becomes an open one, as its
    /// answer "Keep as a task" makes it, and no longer fades. At once.
    case keep
    /// "Won't do": an open task is dropped with its open steps, as the
    /// plan's "Won't do" drops one; a suggested task is dismissed, as its
    /// answer "Won't do" does.
    case wontDo = "wontdo"
    /// "Bad suggestion": dismissed, and kept as a `today/correction` that
    /// says so, for whoever suggests tasks. Nothing is asked of the
    /// assistant.
    case bad
    /// "Not mine": dismissed, and kept as a correction that says it was
    /// never the owner's to do.
    case notMine = "notmine"
}

/// What the owner may choose on something urgent. Urgent is never the
/// owner's to put on, only to take off.
public enum UrgentChoice: String, Codable, Hashable, Sendable, CaseIterable {
    /// It becomes what cannot wait: it leads, and the current task waits.
    case takeNow
    /// It stays in Updates with the urgent pill.
    case leave
    /// The urgent pill comes off and the flag it had comes back.
    case notUrgent
}

/// Everything a view can ask for. A view sends one of these and draws the
/// presentation that follows; it decides nothing itself.
///
/// Three kinds of command, by what the design says of the control:
/// - **A choice that takes effect at once** (a flag, "When", a project,
///   what was not logged yesterday, something urgent, a priority): the
///   write is made when the command arrives.
/// - **A draft above a Save** (`suggest`, the `plan…` commands, `carry`):
///   nothing is written until the card's Save (`saveSuggested`, `planSave`,
///   `saveWrap`).
/// - **An action** (`done`, `log`, `send`, `gotIt`, `readUpdates`).
public enum TodayCommand: Codable, Equatable, Hashable, Sendable {
    // MARK: Routines

    /// Every open occurrence of a routine row (a group and its slot, or one
    /// series) is logged: `done` true is Taken or Done, false is Skip.
    case log(row: String, done: Bool)
    /// One occurrence of a group, by its id (`<series id>_<slot>`).
    case logOccurrence(String, done: Bool)
    /// A log is taken back: the occurrence is open again.
    case unlog(String)
    /// Every log of a routine row is taken back: the row is open again.
    case unlogRow(String)
    /// Later, from a notification: the row's reminder comes again in an hour.
    case later(row: String)

    // MARK: What was not logged yesterday (a choice, at once)

    /// One routine row yesterday left with nothing logged, and the option
    /// chosen for it (`took`, `skipped`). A task yesterday left is answered
    /// on the plan page (`planLeft`).
    case answerYesterday(item: String, option: String)

    // MARK: Updates (actions)

    /// "Got it, all read", on the page of every update: the night is read,
    /// as `readNight` writes it, and every project that holds something
    /// new has its review mark moved, as its own "Got it" moves it.
    case readUpdates
    /// The night is read: what came in before today's first look is new
    /// no more. It writes that and nothing else. No view sends it alone:
    /// "Got it, all read" is `readUpdates`.
    case readNight
    /// "Got it" on a row of updates: one project's. It moves the
    /// project's review mark and nothing else. Nil is every project that
    /// holds something new since today's first look, which no view sends.
    case gotIt(project: String?)
    /// Whether a project's updates are the owner's to take: an option of
    /// its row's one question, "take" or "no".
    case answerNight(project: String, option: String)

    // MARK: Suggested tasks (a draft, then Save)

    /// The owner's pick for one suggested task. Nothing takes effect. The
    /// answer picked again takes the pick back: none is chosen for the owner.
    case suggest(String, SuggestedAnswer)
    /// "Take Moss's answer for all 12" ("for both" of two): the assistant's answer is picked
    /// for each of these that has no pick yet. A draft like any pick:
    /// nothing is written.
    case suggestAdvised([String])
    case decideTaskClosure(task: String, request: String, version: Int, accept: Bool)
    /// Save: the bar at the bottom of the suggested tasks' page, which
    /// names exactly the ones an answer was chosen for, or the button
    /// under one drawn alone. Nothing it does not name is answered.
    /// `words` is what was typed under "Bad suggestion", by task: the view's until
    /// now, as every typed text is.
    case saveSuggested([String], words: [String: String])

    // MARK: The plan (a draft, then Save)

    /// A tick row of the plan page is toggled.
    case planPick(String)
    /// A flag chosen on the plan page: written to its task on Save.
    case planFlag(String, Flag)
    /// An overlap's option, on the plan page.
    case planOverlap(String, option: String)
    /// A message row is ticked or unticked. Never ticked in advance.
    case planSend(String)
    /// Where a task yesterday left goes (`today`, `tomorrow`, `drop`), on
    /// the plan page; the option chosen again takes the choice back.
    case planLeft(String, option: String)
    /// The draft is dropped: the page shows what the assistant suggests again.
    case planReset
    /// Save the plan.
    case planSave

    // MARK: An overlap, outside the plan (a choice, at once)

    case decideOverlap(String, option: String)

    // MARK: What a meeting's dossier links (an action)

    /// "Not related", on one link of a meeting's dossier: the meeting's
    /// id and the link's. It writes the owner's correction, and the link
    /// leaves the card. It waits where it can be taken back, as a finish
    /// does (`finishing`): once written it is not taken back.
    case notRelated(meeting: String, link: String)

    // MARK: A task (choices, at once; and its one action)

    /// High, Medium or Low. On something urgent, choosing a flag takes
    /// urgent off. Choosing the flag the assistant suggests accepts its
    /// request; choosing another rejects it.
    case setFlag(task: String, Flag)
    /// A flag list was closed: the order of the day follows the flags now.
    case settleFlags
    /// "When": one option of the task's list.
    case setWhen(task: String, option: String)
    /// The task's project: a list's id, or nil for none.
    case setProject(task: String, project: String?)
    /// Done. A task with steps still open closes them with it, under the
    /// same way back. On a suggested task it is the answer "Done".
    case done(String)
    /// A choice of a task's row's menu, by the task's id: Keep as a task,
    /// Won't do, Bad suggestion, Not mine. Every one but the first closes
    /// the row, so a view lets it wait as a finish waits (`finishing`).
    case row(task: String, RowAnswer)
    /// A finished task is open again. Its steps stay as they are.
    case reopen(String)
    /// A step added to a task, on its page: a task under it, in its list.
    case addStep(task: String, name: String)
    /// Where an unfinished thing flagged High goes, when the assistant asks.
    case moveTo(task: String, option: String)

    // MARK: Urgent (a choice, at once)

    case urgent(task: String, UrgentChoice)

    // MARK: Priorities (choices, at once)

    /// A project's flag, on the priorities page or its own page.
    case setPriority(project: String, Flag)
    /// A project joins the priorities, or leaves them when it is there
    /// (the square rows of "Add a project").
    case togglePriority(project: String)
    /// Remove, on the priorities page.
    case removePriority(project: String)

    // MARK: The end of the day (a draft, then Save)

    /// Where one unfinished thing goes: an option of its list.
    case carry(task: String, option: String)
    /// Save and close the day.
    case saveWrap

    // MARK: Add or ask, and the assistant

    /// What was typed or dictated into the field. All of it goes to the
    /// assistant, which adds a task where the words are one and answers
    /// where they ask.
    case addOrAsk(String)
    /// A task typed into a project's field in Tasks: a task at once, in that
    /// project (the list's id) where one is named.
    case addTaskInProject(title: String, listID: String?)
    /// The words of an exchange about the day that the assistant could not
    /// take become a task at once, so they are not lost: by the exchange's
    /// id. Its card says so.
    case addUnanswered(String)
    /// A question or an instruction about one thing, from its box.
    case ask(MossSubject, String)
    /// Dispatch a contextual background agent run (Moss or a specialized
    /// subagent like Architect, Librarian, Secretary) on a record.
    indirect case runAgent(agent: String, agentName: String, title: String, actionTitle: String, subject: MossSubject, prompt: String, context: [String])
    /// The chat's screen says the thread a conversation is in (`ChatDoor`):
    /// kept under its scope, so whatever is asked there next, from that
    /// screen or from a box, continues it.
    case chatThread(scope: String, thread: String)
    /// The answer in place is closed.
    case closeAnswer(String)
    /// The answer still being written is stopped.
    case stopAnswer
    case stopRun(String)

    // MARK: Messages

    /// Send, under a message that is ready: the message's id.
    case send(String)

    // MARK: Settings (choices, at once)

    // Keep the launch payload out of every button on a task page.
    indirect case startWork(WorkOffer, prompt: String, after: String? = nil)
    case taskEvidence(EvidenceTarget, EvidenceOperation)
    case clearEvidence(EvidenceTarget)
    case submitTaskReview(TaskReview, approve: Bool, body: String)
    case decideDeployment(DeploymentDecision, approve: Bool)
    /// A tool call waiting for the owner is allowed or refused (an
    /// `llm/approval`, by its id), at once.
    case decideApproval(id: String, approve: Bool)
    /// A change the assistant suggests on a record that exists is accepted
    /// or turned down, on the version the owner saw: the request's id.
    case decideRequest(id: String, version: Int, accept: Bool)
    /// An attention rule (`today/rule`, by its id) is turned on or off.
    case toggleRule(String)
    /// A fact the assistant remembers (`llm/memory`, by its id) is turned on
    /// or off.
    case toggleMemory(String)
    /// Marks an agent/coding session (`today/session`) settled from Today so
    /// it leaves Needs You.
    case settleSession(id: String)
    /// Links or clears the explicit project (`list` ref) on a `today/session`.
    case setSessionProject(session: String, project: String?)
    /// One of the assistant's standing instructions is turned on or off.
    case instruction(String, on: Bool)
    /// Its text is rewritten.
    case rewriteInstruction(String, text: String)
    /// A row of the app's own settings: when the assistant prepares, and
    /// how long an urgent mark nobody checked waits.
    case settings(SettingsCommand)
    /// One of the two fields about a session's brief was left with other
    /// words in it: what is added to every brief, or where a session
    /// starts. Written to the preference; empty clears it.
    case setBrief(BriefSetting, String)

    // MARK: A page's filter (a choice, at once)

    /// What a page's list is narrowed to: the suggested tasks' project,
    /// which projects are listed, which of a project's tasks, which open
    /// tasks. It writes nothing.
    case filter(PageFilter)

    // MARK: The app

    /// The owner looked: the app came forward or the pane was opened.
    case looked
    /// A page is on the screen: sent once each time one appears. It writes
    /// nothing. A project's page has the records its timeline was written
    /// from read for their links, a few at a time.
    case opened(TodayRoute)
    case refresh
    /// The app came to the front: what the system may have changed is read
    /// again.
    case foreground
    /// The app is no longer in front: every send not yet with the provider
    /// is taken back, its words kept. The owner pressed Send and went
    /// away, and a system that goes on running the app would let the ten
    /// seconds end and the reply go with nobody there to stop it. Sent by
    /// the shell where it reads that the app left the front; coming back
    /// (`foreground`) sends nothing again by itself.
    case leftFront
    case clearSaved
    /// The updater found a newer build, or none.
    case offered(String?)
    case dismissProblem
    /// Notifications were allowed or refused when the app asked.
    case notificationsAsked

    // MARK: Where each thing starts (proposal 111)

    /// A reply and its send, a place opened, a task taken back: each thing
    /// a person can do there is a `StartCommand` (Presentation/StartCards.swift).
    case start(StartCommand)

    // MARK: Chief of Staff Prep (proposal 113 L3.3)

    /// Request an on-demand Chief of Staff preparation brief for an open task.
    case requestPrep(task: String)
    /// Execute one human-approved action drafted on a preparation brief.
    case executePrepAction(task: String, prepID: String, actionID: String, payload: JSONObject)
    /// Execute all supported actions drafted on a preparation brief (`Approve All`).
    case executeAllPrepActions(task: String, prepID: String, payloads: [String: JSONObject])
    /// Cancel a pending 10-second countdown for a Chief of Staff action execution.
    case cancelPrepAction(task: String)
    /// Dismiss a preparation brief without executing any external writes.
    case dismissPrep(task: String, prepID: String)

    // MARK: Living Project Briefs, Scheduled Actions & T3 Coding Sessions

    /// Request a fresh living brief (`mneme.rxtx.dev/assistant/projectbrief`, `status: "requested"`).
    case refreshProjectBrief(project: String)
    /// Cancel a scheduled action (`core/scheduledaction`, `state: "canceled"`).
    case cancelScheduledAction(id: String, version: Int)
    /// Enable or pause a scheduled action (`core/scheduledaction`, `enabled`).
    case toggleScheduledAction(id: String, version: Int, enabled: Bool)
    /// Start a new T3 Code coding session (`~/t3/start`).
    case startT3Session(project: String, prompt: String, taskID: String? = nil, listID: String? = nil)
    /// Send a follow-up message into an existing T3 Code thread (`~/t3/send`).
    case sendT3Message(threadID: String, prompt: String, taskID: String? = nil, listID: String? = nil)
    /// Request immediate execution of a contextual attachment (`mneme.rxtx.dev/assistant/attachment`, `status: "requested"`).
    case runAttachment(id: String, version: Int)
    /// Skip a contextual attachment (`mneme.rxtx.dev/assistant/attachment`, `status: "skipped"`).
    case skipAttachment(id: String, version: Int)
    /// Enable or pause an automation playbook (`mneme.rxtx.dev/assistant/playbook`, `enabled`).
    case togglePlaybook(id: String, version: Int, enabled: Bool)
    /// Invoke a callable function declared by a contextual attachment action (`callfunction`).
    case callAttachmentFunction(attachmentID: String, actionID: String, callable: String, label: String, input: JSONObject)
}
