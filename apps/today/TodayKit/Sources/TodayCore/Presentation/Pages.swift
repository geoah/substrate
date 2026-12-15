import Foundation

/// A page: a bar with only the back button (and at most one icon button at
/// the right), and under it, once, the icon of the thing and its title.
/// Nothing opens a panel inside a panel.
public enum PagePresentation: Codable, Equatable, Sendable {
    case priorities(PrioritiesPage)
    case projects(ProjectsPage)
    case project(ProjectPage)
    case person(PersonPage)
    case meeting(MeetingPage)
    case task(TaskPage)
    case plan(PlanPage)
    case suggested(SuggestedPage)
    case openTasks(OpenTasksPage)
    /// The thing the route names is not in the repository any more.
    case missing(MissingPage)
    /// "Not with you now" (Presentation/StartCards.swift).
    case notWithYou(NotWithYouPage)
    /// Everything that came in since the owner stopped, by project.
    case updates(UpdatesPage)
}

public struct MissingPage: Codable, Equatable, Hashable, Sendable {
    public var title: String
    public var line: String

    public init(title: String = "Not here", line: String = "This is no longer in your records.") {
        self.title = title
        self.line = line
    }
}

// MARK: Updates

/// Updates, as a page: everything that came in since the owner stopped the
/// day before, one row a project, in three groups, behind the door of the
/// day's part ("All updates, 12"). A row is the day's own row of updates
/// (`UpdateRow`) and opens in place the same way; one with nothing new is
/// drawn quiet, and opens to its items, read.
public struct UpdatesPage: Codable, Equatable, Sendable {
    public struct Group: Codable, Equatable, Sendable, Identifiable {
        public var id: String
        /// "Yours to decide", "On your priorities", "The rest".
        public var label: String
        /// What holds something new first, as the day orders its rows;
        /// then what is read.
        public var rows: [UpdateRow]

        public init(id: String, label: String, rows: [UpdateRow]) {
            self.id = id
            self.label = label
            self.rows = rows
        }
    }

    /// Living status, deltas (PRs, threads, sessions, activity feed, ready attachments),
    /// and proposals (suggested new tasks & patch requests) for one project, surfaced in Updates.
    public struct ProjectStatus: Codable, Equatable, Sendable, Identifiable {
        public struct Proposal: Codable, Equatable, Sendable, Identifiable {
            public enum Kind: String, Codable, Hashable, Sendable {
                case suggestedTask, patchRequest
            }

            public var id: String
            public var kind: Kind
            public var title: String
            public var subtitle: String?
            public var badge: String?
            public var recordPath: String?
            public var projectID: String?
            public var originKind: RecordKind?
            public var suggestedTask: OpenTasksPage.Row?
            public var patchApproval: ApprovalPresentation?
            public var primaryAction: ButtonPresentation?
            public var secondaryAction: ButtonPresentation?

            public init(
                id: String,
                kind: Kind,
                title: String,
                subtitle: String? = nil,
                badge: String? = nil,
                recordPath: String? = nil,
                projectID: String? = nil,
                originKind: RecordKind? = nil,
                suggestedTask: OpenTasksPage.Row? = nil,
                patchApproval: ApprovalPresentation? = nil,
                primaryAction: ButtonPresentation? = nil,
                secondaryAction: ButtonPresentation? = nil
            ) {
                self.id = id
                self.kind = kind
                self.title = title
                self.subtitle = subtitle
                self.badge = badge
                self.recordPath = recordPath
                self.projectID = projectID
                self.originKind = originKind
                self.suggestedTask = suggestedTask
                self.patchApproval = patchApproval
                self.primaryAction = primaryAction
                self.secondaryAction = secondaryAction
            }
        }

        public struct Delta: Codable, Equatable, Sendable, Identifiable {
            public enum Kind: String, Codable, Hashable, Sendable {
                case pr, thread, session, briefSession, activity, attachment
            }

            public var id: String
            public var kind: Kind
            public var title: String
            public var subtitle: String?
            public var badge: String?
            public var timestamp: Date?
            public var url: String?
            public var recordPath: String?
            public var waitingOnMe: Bool = false
            public var pr: ProjectBrief.LinkedPR?
            public var thread: ProjectBrief.LinkedThread?
            public var session: AgentSession?
            public var briefSession: ProjectBrief.LinkedSessionRef?
            public var feedItem: UpdateItem?
            public var attachment: ContextAttachment?

            public init(
                id: String,
                kind: Kind,
                title: String,
                subtitle: String? = nil,
                badge: String? = nil,
                timestamp: Date? = nil,
                url: String? = nil,
                recordPath: String? = nil,
                waitingOnMe: Bool = false,
                pr: ProjectBrief.LinkedPR? = nil,
                thread: ProjectBrief.LinkedThread? = nil,
                session: AgentSession? = nil,
                briefSession: ProjectBrief.LinkedSessionRef? = nil,
                feedItem: UpdateItem? = nil,
                attachment: ContextAttachment? = nil
            ) {
                self.id = id
                self.kind = kind
                self.title = title
                self.subtitle = subtitle
                self.badge = badge
                self.timestamp = timestamp
                self.url = url
                self.recordPath = recordPath
                self.waitingOnMe = waitingOnMe
                self.pr = pr
                self.thread = thread
                self.session = session
                self.briefSession = briefSession
                self.feedItem = feedItem
                self.attachment = attachment
            }
        }

        public var id: String
        public var name: String
        public var path: String?
        public var tile: Tile?
        public var stripe: Stripe
        public var flag: Flag?
        public var active: Bool
        public var opens: TodayRoute?
        public var brief: ProjectBrief?
        public var refreshBrief: ButtonPresentation?
        public var openPRs: [ProjectBrief.LinkedPR] = []
        public var activeThreads: [ProjectBrief.LinkedThread] = []
        public var sessions: [AgentSession] = []
        public var briefSessions: [ProjectBrief.LinkedSessionRef] = []
        /// Deprecated duplicate open-task list (kept empty so Col 2 owns open tasks).
        public var openTasks: [OpenTasksPage.Row] = []
        /// Count of non-suggested open tasks belonging to this project (drives Col 2 filter chip).
        public var openTaskCount: Int = 0
        /// Suggested new tasks and reconciler patch suggestions targeting this project.
        public var proposals: [Proposal] = []
        /// Structured "What changed" deltas for this project.
        public var deltas: [Delta] = []
        public var feedItems: [UpdateItem] = []
        public var readyAttachments: [ContextAttachment] = []

        public var distinctSessionCount: Int {
            let existing = Set(sessions.map(\.id))
            return sessions.count + briefSessions.filter { !existing.contains($0.id) }.count
        }

        public var openItemCount: Int {
            if !deltas.isEmpty { return deltas.count }
            return openPRs.count + activeThreads.count + distinctSessionCount + feedItems.count + readyAttachments.count + openTasks.count
        }

        public var hasContent: Bool {
            brief != nil || openItemCount > 0 || !proposals.isEmpty || openTaskCount > 0
        }

        public init(
            id: String, name: String, path: String? = nil, tile: Tile? = nil, stripe: Stripe = .none, flag: Flag? = nil,
            active: Bool = true, opens: TodayRoute? = nil, brief: ProjectBrief? = nil, refreshBrief: ButtonPresentation? = nil,
            openPRs: [ProjectBrief.LinkedPR] = [], activeThreads: [ProjectBrief.LinkedThread] = [],
            sessions: [AgentSession] = [], briefSessions: [ProjectBrief.LinkedSessionRef] = [],
            openTasks: [OpenTasksPage.Row] = [],
            openTaskCount: Int = 0,
            proposals: [Proposal] = [],
            deltas: [Delta] = [],
            feedItems: [UpdateItem] = [],
            readyAttachments: [ContextAttachment] = []
        ) {
            self.id = id
            self.name = name
            self.path = path
            self.tile = tile
            self.stripe = stripe
            self.flag = flag
            self.active = active
            self.opens = opens
            self.brief = brief
            self.refreshBrief = refreshBrief
            self.openPRs = openPRs
            self.activeThreads = activeThreads
            self.sessions = sessions
            self.briefSessions = briefSessions
            self.openTasks = openTasks
            self.openTaskCount = openTaskCount
            self.proposals = proposals
            self.deltas = deltas
            self.feedItems = feedItems
            self.readyAttachments = readyAttachments
        }

        public init(from decoder: any Decoder) throws {
            let values = try decoder.container(keyedBy: CodingKeys.self)
            id = try values.decode(String.self, forKey: .id)
            name = try values.decode(String.self, forKey: .name)
            path = try values.decodeIfPresent(String.self, forKey: .path)
            tile = try values.decodeIfPresent(Tile.self, forKey: .tile)
            stripe = try values.decodeIfPresent(Stripe.self, forKey: .stripe) ?? .none
            flag = try values.decodeIfPresent(Flag.self, forKey: .flag)
            active = try values.decodeIfPresent(Bool.self, forKey: .active) ?? true
            opens = try values.decodeIfPresent(TodayRoute.self, forKey: .opens)
            brief = try values.decodeIfPresent(ProjectBrief.self, forKey: .brief)
            refreshBrief = try values.decodeIfPresent(ButtonPresentation.self, forKey: .refreshBrief)
            openPRs = try values.decodeIfPresent([ProjectBrief.LinkedPR].self, forKey: .openPRs) ?? []
            activeThreads = try values.decodeIfPresent([ProjectBrief.LinkedThread].self, forKey: .activeThreads) ?? []
            sessions = try values.decodeIfPresent([AgentSession].self, forKey: .sessions) ?? []
            briefSessions = try values.decodeIfPresent([ProjectBrief.LinkedSessionRef].self, forKey: .briefSessions) ?? []
            openTasks = try values.decodeIfPresent([OpenTasksPage.Row].self, forKey: .openTasks) ?? []
            openTaskCount = try values.decodeIfPresent(Int.self, forKey: .openTaskCount) ?? 0
            proposals = try values.decodeIfPresent([Proposal].self, forKey: .proposals) ?? []
            deltas = try values.decodeIfPresent([Delta].self, forKey: .deltas) ?? []
            feedItems = try values.decodeIfPresent([UpdateItem].self, forKey: .feedItems) ?? []
            readyAttachments = try values.decodeIfPresent([ContextAttachment].self, forKey: .readyAttachments) ?? []
        }
    }

    /// "Updates".
    public var title: String
    /// Since when, in one sentence: "Since Tue 1 Dec 18:40."
    public var coverage: String?
    /// A source that has not synced.
    public var stale: StaleNote?
    public var groups: [Group]
    /// Living briefs and deltas/proposals per project (populated independently of digest recency).
    public var projectStatuses: [ProjectStatus] = []
    /// Emergent unfiled fires brief (`mneme.rxtx.dev/assistant/projectbrief`, `id == "emergent"`), surfaced in Updates.
    public var emergentBrief: ProjectBrief? = nil
    /// Suggested tasks and reconciler patch suggestions without an assigned project.
    public var unfiledProposals: [ProjectStatus.Proposal] = []
    /// "Three had nothing: Hiring, Tally and Home."
    public var quiet: String?
    /// "Got it, all read", while something is new.
    public var gotIt: ButtonPresentation?
    /// "Read at 08:27.", once all of it was read today and nothing is new.
    public var read: String?
    /// Nothing came in: said in place of the groups.
    public var empty: String?

    public init(
        title: String = "Updates", coverage: String? = nil, stale: StaleNote? = nil, groups: [Group] = [],
        projectStatuses: [ProjectStatus] = [], emergentBrief: ProjectBrief? = nil,
        unfiledProposals: [ProjectStatus.Proposal] = [],
        quiet: String? = nil, gotIt: ButtonPresentation? = nil, read: String? = nil, empty: String? = nil
    ) {
        self.title = title
        self.coverage = coverage
        self.stale = stale
        self.groups = groups
        self.projectStatuses = projectStatuses
        self.emergentBrief = emergentBrief
        self.unfiledProposals = unfiledProposals
        self.quiet = quiet
        self.gotIt = gotIt
        self.read = read
        self.empty = empty
    }

    public init(from decoder: any Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        title = try values.decodeIfPresent(String.self, forKey: .title) ?? "Updates"
        coverage = try values.decodeIfPresent(String.self, forKey: .coverage)
        stale = try values.decodeIfPresent(StaleNote.self, forKey: .stale)
        groups = try values.decodeIfPresent([Group].self, forKey: .groups) ?? []
        projectStatuses = try values.decodeIfPresent([ProjectStatus].self, forKey: .projectStatuses) ?? []
        emergentBrief = try values.decodeIfPresent(ProjectBrief.self, forKey: .emergentBrief)
        unfiledProposals = try values.decodeIfPresent([ProjectStatus.Proposal].self, forKey: .unfiledProposals) ?? []
        quiet = try values.decodeIfPresent(String.self, forKey: .quiet)
        gotIt = try values.decodeIfPresent(ButtonPresentation.self, forKey: .gotIt)
        read = try values.decodeIfPresent(String.self, forKey: .read)
        empty = try values.decodeIfPresent(String.self, forKey: .empty)
    }

    /// Every row of the page, in the order drawn.
    public var rows: [UpdateRow] { groups.flatMap(\.rows) }
}

// MARK: Priorities

/// The priorities as a page. Only a project is a priority. A flag opens its
/// three options under the entry, and a change applies at once, so what the
/// assistant suggests has the pill and is not selected.
public struct PrioritiesPage: Codable, Equatable, Sendable {
    /// "Priorities".
    public var title: String
    /// "Yours to set, as many as you like, each with a flag. …"
    public var note: String
    /// "Moss suggests adding": projects not on the list, outlined, each
    /// with its three options open.
    public var suggestedTitle: String?
    public var suggested: [PriorityEntry]
    /// "Your priorities".
    public var entriesTitle: String
    public var entries: [PriorityEntry]
    /// "Add a project": square rows, one for each project not on the list.
    public var addTitle: String
    public var add: OptionList
    /// "Every project is on your list."
    public var addEmpty: String?

    public init(
        title: String = "Priorities", note: String, suggestedTitle: String? = nil, suggested: [PriorityEntry] = [],
        entriesTitle: String = "Your priorities", entries: [PriorityEntry], addTitle: String = "Add a project", add: OptionList,
        addEmpty: String? = nil
    ) {
        self.title = title
        self.note = note
        self.suggestedTitle = suggestedTitle
        self.suggested = suggested
        self.entriesTitle = entriesTitle
        self.entries = entries
        self.addTitle = addTitle
        self.add = add
        self.addEmpty = addEmpty
    }
}

/// One priority on its page: tile, name, where it is, how today stands,
/// and its flag control. No project is on the page twice: a flag the
/// assistant suggests for a project already listed is its own entry's open
/// list.
public struct PriorityEntry: Codable, Equatable, Hashable, Sendable, Identifiable {
    public var id: String
    public var tile: Tile
    /// The project's own name, which has the row's width.
    public var name: String
    /// The projects it is inside, said under its name in small type: "In
    /// Home › Kitchen renovation". Nil for a project at the top.
    public var path: String?
    public var line: String?
    public var flag: FlagControl
    /// "Remove". A control used rarely is not on every row: a view offers
    /// it behind the row's long press, and with the flag's options while
    /// they are open.
    public var remove: ButtonPresentation?
    public var opens: TodayRoute?

    public init(
        id: String, tile: Tile, name: String, path: String? = nil, line: String? = nil, flag: FlagControl, remove: ButtonPresentation? = nil,
        opens: TodayRoute? = nil
    ) {
        self.id = id
        self.tile = tile
        self.name = name
        self.path = path
        self.line = line
        self.flag = flag
        self.remove = remove
        self.opens = opens
    }
}

// MARK: Projects

/// The projects, as one list under a filter and a search field. The filter
/// says which are listed (the ones that need the owner, the ones with open
/// tasks, the flagged ones, all of them, the closed ones that still hold
/// work); what it lists is a tree, a project inside another under it as
/// one compact row. A project stands once, in its place. One whose project
/// above it is not listed stands at the top, named with its path. Personal
/// or work, with no areas. Its first line is the way to the priorities:
/// the day draws none of them, and they are set on a page of their own.
public struct ProjectsPage: Codable, Equatable, Sendable {
    /// "Projects".
    public var title: String
    /// "Priorities, 4": the page's first line, over its field, which
    /// opens the page where the priorities are set. It names them and
    /// then says how many projects are flagged, and "Priorities" alone
    /// where none is. Where the assistant suggests a change of flag it is
    /// led by the assistant's mark (`Glyph.moss`), and its `hint` says so
    /// to a screen reader. Nil in a repository with no project to flag.
    public var priorities: DayLine?
    /// "Show": Needs you, With open tasks, Flagged, All, Closed with open
    /// work, each with how many it lists. It opens in place.
    public var filter: Door
    /// The field that narrows the list as it is typed in.
    public var search: SearchField
    /// What the filter lists, as a tree, in the order drawn: the flagged
    /// ones first in flag order, wherever in a branch the flag is, then the
    /// rest by name.
    public var lines: [ProjectLine]
    /// Every project the page can reach, open or closed with work left,
    /// each on its own and named with its path: what the search looks
    /// through, whatever the filter.
    public var everything: [ProjectLine]
    /// Said in place of the list where the filter lists none: "No project
    /// needs you now."
    public var empty: String?

    public init(
        title: String = "Projects", priorities: DayLine? = nil, filter: Door,
        search: SearchField = SearchField(placeholder: "Search projects", none: "No project is called that."), lines: [ProjectLine],
        everything: [ProjectLine] = [], empty: String? = nil
    ) {
        self.title = title
        self.priorities = priorities
        self.filter = filter
        self.search = search
        self.lines = lines
        self.everything = everything
        self.empty = empty
    }

    /// The lines drawn for what is typed in the search field: the filter's
    /// own while nothing is typed, else every project whose path holds each
    /// word typed, whatever the filter.
    public func shown(typed: String) -> [ProjectLine] {
        let typed = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        return typed.isEmpty ? lines : everything.filter { SearchField.matches($0.name, typed: typed) }
    }
}

/// How today stands on a project in a few characters: "0/1", said "0 of 1
/// done".
public struct Tally: Codable, Equatable, Hashable, Sendable {
    public var shown: String
    public var said: String

    public init(shown: String, said: String) {
        self.shown = shown
        self.said = said
    }
}

/// A project as a row that opens its page.
public struct ProjectLine: Codable, Equatable, Hashable, Sendable, Identifiable {
    public var id: String
    public var tile: Tile
    /// Its name; with the projects it is inside, "Home › Kitchen
    /// renovation", where it stands at the top of a list that does not
    /// hold them.
    public var name: String
    /// How many of its tasks are open and how many people wait: "9 open, 1
    /// waiting". Nil where it holds nothing open.
    public var line: String?
    /// Its most pressing open thing, in one line, where it has one: "Lena
    /// is waiting: Send the projects list", "Was due Mon 30 Nov: Verify
    /// the vendor claims". What is urgent is its name alone: the pill says
    /// why.
    public var pressing: String?
    public var pill: Pill?
    public var stripe: Stripe
    /// Where it stands in the tree, and the projects inside it.
    public var nesting: Nesting
    /// One line, as a project inside another stands: a small tile, its
    /// name and `line`, with nothing under it.
    public var compact: Bool
    public var opens: TodayRoute

    public init(
        id: String, tile: Tile, name: String, line: String? = nil, pressing: String? = nil, pill: Pill? = nil, stripe: Stripe = .none,
        nesting: Nesting = .none, compact: Bool = false
    ) {
        self.id = id
        self.tile = tile
        self.name = name
        self.line = line
        self.pressing = pressing
        self.pill = pill
        self.stripe = stripe
        self.nesting = nesting
        self.compact = compact
        opens = .project(id)
    }
}

// MARK: A project

/// A project's page: where it is, its name, what it says of itself, and
/// its open tasks. Under them one line each for what else it holds, and
/// only where it holds it: the tasks past the first ten, its meetings
/// today, its suggestions, the projects inside it, what happened on it,
/// and the assistant.
public struct ProjectPage: Codable, Equatable, Sendable, Identifiable {
    public var id: String
    public var tile: Tile
    public var name: String
    /// The projects it is inside, above its name, as a quiet button that
    /// opens the nearest: "Redwood ›", "Redwood › Platform ›". With
    /// the name under it, it reads as the path. Nil for a project at the top.
    public var within: ButtonPresentation?
    /// Its flag, changed from the page's bar: the three options, with none
    /// selected where it is not a priority. Its list is open while the
    /// assistant suggests another.
    public var flag: FlagControl
    /// What the list says of itself, as Markdown a view renders: all of it.
    public var summary: String?
    /// Set where `summary` is long: its opening words as one paragraph,
    /// which a view cuts to four lines, and the words of the button that
    /// shows all of it in place, "Show all, 1,526 words".
    public var brief: Brief?
    /// "Tasks": Open, Done, All, each with how many. Nil for a project
    /// that holds no task at all.
    public var filter: Door?
    /// The first ten of what the filter lists, each with its steps under
    /// it and a tick at the end of its line: the open ones in the order of
    /// the owner's flags, then by when they are due.
    public var tasks: [TaskLine]
    /// The ones past the first ten, which `more` opens in place.
    public var rest: [TaskLine]
    /// "6 more open".
    public var more: String?
    /// Said in place of the tasks where the filter lists none: "Nothing is
    /// open here." A sentence, under no heading.
    public var empty: String?
    /// "2 meetings today": the meetings still ahead today that a task of
    /// the project is tied to by its dossier. It opens in place to
    /// `coming`.
    public var meetings: String?
    /// Those meetings in order of their start, each a line that opens its
    /// page.
    public var coming: [MeetingLine]
    /// "1 suggested, Lena is waiting": the suggested tasks' page, narrowed
    /// to this project.
    public var suggested: ButtonPresentation?
    /// "3 projects inside", which opens in place to `projects`.
    public var inside: String?
    /// The projects under it, as a tree of compact rows, each with what it
    /// holds open. Each opens its own page.
    public var projects: [ProjectLine]
    /// "What happened, Thu 19 Nov": the day of its newest line. It opens in
    /// place to `timeline`.
    public var happened: String?
    /// What happened on it, the newest first, in one order by time: each
    /// day's first line says the day (`TimelineLine.day`), and a line
    /// written from a record has one link out to it.
    public var timeline: [TimelineLine]
    /// "Ask Moss about this project": one line that opens its conversation.
    public var moss: MossBox?
    /// Chief of Staff living project brief (`mneme.rxtx.dev/assistant/projectbrief`), if available.
    public var livingBrief: ProjectBrief? = nil
    /// Button that requests a refresh of the living project brief.
    public var refreshBrief: ButtonPresentation? = nil
    /// Open PRs curated for this project.
    public var openPRs: [ProjectBrief.LinkedPR] = []
    /// Active Slack/email/chat threads waiting on attention.
    public var activeThreads: [ProjectBrief.LinkedThread] = []
    /// Key docs & trackers linked to the project.
    public var keyDocs: [ProjectBrief.LinkedDoc] = []
    /// Calendar clashes impacting this project's meetings.
    public var clashes: [ProjectBrief.CalendarClash] = []
    /// Sessions explicitly linked to this project and still visible at their host.
    public var workSessions: [SessionRow]
    public struct Decision: Codable, Equatable, Sendable, Identifiable {
        public var id: String
        public var task: String
        public var title: String
        public var detail: String
    }
    public var decisions: [Decision] = []
    public var coordinationDraft: String?

    public init(
        id: String, tile: Tile, name: String, within: ButtonPresentation? = nil, flag: FlagControl, summary: String? = nil, brief: Brief? = nil,
        filter: Door? = nil, tasks: [TaskLine] = [], rest: [TaskLine] = [], more: String? = nil, empty: String? = nil,
        meetings: String? = nil, coming: [MeetingLine] = [], suggested: ButtonPresentation? = nil, inside: String? = nil,
        projects: [ProjectLine] = [], happened: String? = nil, timeline: [TimelineLine] = [], moss: MossBox? = nil,
        livingBrief: ProjectBrief? = nil, refreshBrief: ButtonPresentation? = nil,
        openPRs: [ProjectBrief.LinkedPR] = [], activeThreads: [ProjectBrief.LinkedThread] = [],
        keyDocs: [ProjectBrief.LinkedDoc] = [], clashes: [ProjectBrief.CalendarClash] = [], workSessions: [SessionRow] = []
    ) {
        self.id = id
        self.tile = tile
        self.name = name
        self.within = within
        self.flag = flag
        self.summary = summary
        self.brief = brief
        self.filter = filter
        self.tasks = tasks
        self.rest = rest
        self.more = more
        self.empty = empty
        self.meetings = meetings
        self.coming = coming
        self.suggested = suggested
        self.inside = inside
        self.projects = projects
        self.happened = happened
        self.timeline = timeline
        self.moss = moss
        self.livingBrief = livingBrief
        self.refreshBrief = refreshBrief
        self.openPRs = openPRs
        self.activeThreads = activeThreads
        self.keyDocs = keyDocs
        self.clashes = clashes
        self.workSessions = workSessions
    }

    public init(from decoder: any Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        id = try values.decode(String.self, forKey: .id)
        tile = try values.decode(Tile.self, forKey: .tile)
        name = try values.decode(String.self, forKey: .name)
        within = try values.decodeIfPresent(ButtonPresentation.self, forKey: .within)
        flag = try values.decode(FlagControl.self, forKey: .flag)
        summary = try values.decodeIfPresent(String.self, forKey: .summary)
        brief = try values.decodeIfPresent(Brief.self, forKey: .brief)
        filter = try values.decodeIfPresent(Door.self, forKey: .filter)
        tasks = try values.decodeIfPresent([TaskLine].self, forKey: .tasks) ?? []
        rest = try values.decodeIfPresent([TaskLine].self, forKey: .rest) ?? []
        more = try values.decodeIfPresent(String.self, forKey: .more)
        empty = try values.decodeIfPresent(String.self, forKey: .empty)
        meetings = try values.decodeIfPresent(String.self, forKey: .meetings)
        coming = try values.decodeIfPresent([MeetingLine].self, forKey: .coming) ?? []
        suggested = try values.decodeIfPresent(ButtonPresentation.self, forKey: .suggested)
        inside = try values.decodeIfPresent(String.self, forKey: .inside)
        projects = try values.decodeIfPresent([ProjectLine].self, forKey: .projects) ?? []
        happened = try values.decodeIfPresent(String.self, forKey: .happened)
        timeline = try values.decodeIfPresent([TimelineLine].self, forKey: .timeline) ?? []
        moss = try values.decodeIfPresent(MossBox.self, forKey: .moss)
        livingBrief = try values.decodeIfPresent(ProjectBrief.self, forKey: .livingBrief)
        refreshBrief = try values.decodeIfPresent(ButtonPresentation.self, forKey: .refreshBrief)
        openPRs = try values.decodeIfPresent([ProjectBrief.LinkedPR].self, forKey: .openPRs) ?? []
        activeThreads = try values.decodeIfPresent([ProjectBrief.LinkedThread].self, forKey: .activeThreads) ?? []
        keyDocs = try values.decodeIfPresent([ProjectBrief.LinkedDoc].self, forKey: .keyDocs) ?? []
        clashes = try values.decodeIfPresent([ProjectBrief.CalendarClash].self, forKey: .clashes) ?? []
        decisions = try values.decodeIfPresent([Decision].self, forKey: .decisions) ?? []
        coordinationDraft = try values.decodeIfPresent(String.self, forKey: .coordinationDraft)
        workSessions = try values.decodeIfPresent([SessionRow].self, forKey: .workSessions) ?? []
    }
}

/// A meeting as a row that opens its page.
public struct MeetingLine: Codable, Equatable, Hashable, Sendable, Identifiable {
    public var id: String
    public var title: String
    /// "14:20 to 14:50.", "14:20 to 14:50, on now."
    public var line: String
    public var opens: TodayRoute

    public init(id: String, title: String, line: String) {
        self.id = id
        self.title = title
        self.line = line
        opens = .meeting(id)
    }
}

// MARK: A person

/// A person's page: the tasks that involve the person, the suggestions,
/// and when the owner sees the person. A person has no flag.
public struct PersonPage: Codable, Equatable, Sendable, Identifiable {
    public var id: String
    public var badge: Badge
    public var name: String
    /// "You see Tomas at 14:20."
    public var sees: String?
    /// "Tasks with Tomas".
    public var tasksTitle: String
    public var tasks: [TaskLine]
    public var tasksEmpty: String?
    public var suggested: [SuggestedItem]
    public var meetings: [MeetingLine]
    public var moss: MossBox?
    /// The label over each part.
    public var labels = PageLabels()

    public init(
        id: String, badge: Badge, name: String, sees: String? = nil, tasksTitle: String, tasks: [TaskLine] = [], tasksEmpty: String? = nil,
        suggested: [SuggestedItem] = [], meetings: [MeetingLine] = [], moss: MossBox? = nil
    ) {
        self.id = id
        self.badge = badge
        self.name = name
        self.sees = sees
        self.tasksTitle = tasksTitle
        self.tasks = tasks
        self.tasksEmpty = tasksEmpty
        self.suggested = suggested
        self.meetings = meetings
        self.moss = moss
    }
}

// MARK: A meeting and a task

public struct MeetingPage: Codable, Equatable, Sendable, Identifiable {
    public var id: String
    /// Above the title, because it is information: "14:20 to 14:50, in 2 h 40".
    public var eyebrow: String
    public var title: String
    public var card: MeetingCard
    /// The underlying Substrate record path when known.
    public var recordPath: String? = nil

    public init(id: String, eyebrow: String, title: String, card: MeetingCard, recordPath: String? = nil) {
        self.id = id
        self.eyebrow = eyebrow
        self.title = title
        self.card = card
        self.recordPath = recordPath
    }
}

public struct TaskPage: Codable, Equatable, Sendable, Identifiable {
    public var id: String
    /// "Done at 11:52", when it is, unless its reply says the same of when
    /// it was sent ("Sent at 11:43."); "Won't do" on one given up.
    public var eyebrow: String?
    /// The mark that leads its title: a task's. A finished one says so by
    /// its `tick`.
    public var glyph: Glyph
    public var title: String
    /// Why it matters, or when it is due: a fragment, as a row's line is.
    public var line: String?
    public var stripe: Stripe
    /// The tick that ends its title, as it ends its row: empty on an open
    /// task, which it finishes after the countdown every tick has, and on
    /// a suggested one, which it answers "Done"; filled on a finished
    /// task, which it opens again. Nil on one given up, and on a
    /// suggestion the owner answered in words.
    public var tick: ButtonPresentation?
    /// The task it is a step of, as a quiet button that opens that task's
    /// page: "In Triage the Vigil findings". Nil for a task of its own.
    public var within: ButtonPresentation?
    public var card: TaskCard
    /// A suggested task not answered yet: its three options and its Save,
    /// in place of the card's doors.
    public var suggestion: SuggestedItem?

    public init(
        id: String, eyebrow: String? = nil, glyph: Glyph = .task, title: String, line: String? = nil, stripe: Stripe = .none,
        tick: ButtonPresentation? = nil, within: ButtonPresentation? = nil, card: TaskCard, suggestion: SuggestedItem? = nil
    ) {
        self.id = id
        self.eyebrow = eyebrow
        self.glyph = glyph
        self.title = title
        self.line = line
        self.stripe = stripe
        self.tick = tick
        self.within = within
        self.card = card
        self.suggestion = suggestion
    }
}

// MARK: The suggested tasks

/// The suggested tasks, as a page: one row a suggestion, in groups by what
/// the assistant's check found, in the order they are answered in. Someone
/// is waiting; Moss would make a task; Moss is not sure; Not checked yet;
/// and last what Moss would drop, closed until it is opened. A row opens
/// in place to its options. Nothing is chosen for the owner: a row is
/// answered by choosing, or a group's head takes the assistant's answer
/// for every row of it, and the one bar at the bottom of the page writes
/// exactly what was chosen.
public struct SuggestedPage: Codable, Equatable, Sendable {
    public struct Group: Codable, Equatable, Sendable, Identifiable {
        /// What the view keeps open or closed: "suggested:waiting",
        /// "suggested:task", "suggested:unsure", "suggested:unchecked",
        /// "suggested:dropped".
        public var id: String
        /// "Someone is waiting", "Moss would make a task", "Moss is not
        /// sure", "Not checked yet", "Moss would drop".
        public var title: String
        /// How many of it wait for an answer: "12". Nil where every row of
        /// it is with the assistant.
        public var count: String?
        /// It starts closed and opens in place: what the assistant would
        /// drop. No row of it is drawn, and nothing of it is offered,
        /// until it is opened.
        public var closed: Bool
        /// "Take Moss's answer for all 12", "for both" of two: picks the assistant's answer
        /// on every row of the group that has none chosen, and writes
        /// nothing. Nil where the assistant has no answer for any row left.
        public var take: ButtonPresentation?
        /// The rows: a flagged project's first, in flag order, then the
        /// newest first. One answered in words stays where it stood, with
        /// what was said and no options.
        public var items: [SuggestedItem]

        public init(id: String, title: String, count: String? = nil, closed: Bool = false, take: ButtonPresentation? = nil, items: [SuggestedItem]) {
            self.id = id
            self.title = title
            self.count = count
            self.closed = closed
            self.take = take
            self.items = items
        }
    }

    public var title: String
    /// "Show": all of the projects, or one, each with how many it has. It
    /// opens in place. Nil where nothing is suggested.
    public var filter: Door?
    /// How the page is answered, said once, in the page and not in its
    /// bar: "Choose an answer on any row. Nothing is written until you
    /// save." Nil where the page lists nothing.
    public var hint: String?
    public var groups: [Group]
    /// The bar fixed at the bottom: "Save 13 answers", for the rows of the
    /// page an answer was chosen for, and no others.
    public var save: SaveBar
    /// "Nothing suggested is waiting for an answer."
    public var empty: String?

    public init(title: String = "Suggested tasks", filter: Door? = nil, hint: String? = nil, groups: [Group], save: SaveBar, empty: String? = nil) {
        self.title = title
        self.filter = filter
        self.hint = hint
        self.groups = groups
        self.save = save
        self.empty = empty
    }

    /// Every row of the page, in the order drawn.
    public var items: [SuggestedItem] { groups.flatMap(\.items) }
}

// MARK: The plan

/// The plan, as a page: what yesterday left, then everything on the table
/// today, grouped by project. A draft until it is saved, and saving keeps
/// only what was ticked.
public struct PlanPage: Codable, Equatable, Sendable {
    /// One task yesterday left: due before today and still open. Its own
    /// list, with nothing selected until the owner chooses, and the plan's
    /// Save writes the choice.
    public struct Left: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var title: String
        /// "It was due yesterday.", and why it matters where a record says.
        public var line: String?
        public var chips: Chips
        public var stripe: Stripe
        /// Today, Tomorrow, Won't do.
        public var options: OptionList

        public init(id: String, title: String, line: String? = nil, chips: Chips = .none, stripe: Stripe = .none, options: OptionList) {
            self.id = id
            self.title = title
            self.line = line
            self.chips = chips
            self.stripe = stripe
            self.options = options
        }
    }

    /// One thing that could be for today: a square to tick, its reason and
    /// its flag. What the assistant suggests for today starts ticked and is
    /// marked Suggested. Nothing moves on a tick.
    public struct Item: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var title: String
        public var why: String?
        /// "This morning.", or "Otherwise: Friday morning."
        public var line: String?
        public var ticked: Bool
        /// The assistant suggests it for today.
        public var suggested: Bool
        public var flag: FlagControl
        public var toggle: TodayCommand

        public init(id: String, title: String, why: String? = nil, line: String? = nil, ticked: Bool, suggested: Bool, flag: FlagControl) {
            self.id = id
            self.title = title
            self.why = why
            self.line = line
            self.ticked = ticked
            self.suggested = suggested
            self.flag = flag
            toggle = .planPick(id)
        }
    }

    public struct Group: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var tile: Tile?
        public var name: String
        /// "2 today", "1 suggested", "nothing today".
        public var count: String
        public var stripe: Stripe
        public var opens: TodayRoute?
        /// "Meetings today: Lantern standup at 17:00."
        public var meetings: String?
        /// What the assistant suggests for today.
        public var items: [Item]
        /// "Not suggested for today (3), 1 ticked": the rest, folded.
        public var moreTitle: String?
        public var more: [Item]
        /// "Nothing of yours to pick here."
        public var empty: String?

        public init(
            id: String, tile: Tile?, name: String, count: String, stripe: Stripe = .none, opens: TodayRoute? = nil, meetings: String? = nil,
            items: [Item], moreTitle: String? = nil, more: [Item] = [], empty: String? = nil
        ) {
            self.id = id
            self.tile = tile
            self.name = name
            self.count = count
            self.stripe = stripe
            self.opens = opens
            self.meetings = meetings
            self.items = items
            self.moreTitle = moreTitle
            self.more = more
            self.empty = empty
        }
    }

    public struct Overlap: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var name: String
        public var text: String
        public var options: OptionList

        public init(id: String, name: String, text: String, options: OptionList) {
            self.id = id
            self.name = name
            self.text = text
            self.options = options
        }
    }

    /// "Today's plan": the page names its noun, and the row in the day says what to do.
    public var title: String
    /// The shape of the day in real times: "Free until Tomas at 14:20, then
    /// meetings until 21:30, with gaps at 16:30 and 20:30."
    public var opening: String?
    /// "What Moss suggests for today is ticked. Untick what you do not
    /// want. Nothing changes until you save."
    public var hint: String
    /// "Your priorities stand as you set them. They change on their own page."
    public var prioritiesLine: String
    /// "Left from yesterday": the first section, where anything was left.
    public var leftTitle: String?
    public var left: [Left]
    /// "Twelve suggested tasks wait for an answer.", and the door to their
    /// page: the plan does not list them a second time.
    public var suggested: String?
    public var suggestedOpen: ButtonPresentation?
    public var groups: [Group]
    /// "The four overlaps".
    public var overlapsTitle: String?
    public var overlaps: [Overlap]
    /// "What Moss may send when you save".
    public var sendsTitle: String?
    /// "Moss sends only what you tick. Nothing is ticked for you."
    public var sendsHint: String?
    /// Square rows, none ticked in advance.
    public var sends: OptionList
    /// What went with an earlier save: "To Karim, for the 15:00 overlap.
    /// Sent at 08:44."
    public var sent: [String]
    /// "Moss notes": a project flagged High with nothing ticked for today.
    public var note: String?
    /// The bar in place of the field: its line says exactly what Save does.
    public var barLine: String
    public var save: ButtonPresentation
    /// "Reset", while the draft differs from what the assistant suggests.
    public var reset: ButtonPresentation?
    /// "Plan saved at 08:44, thirteen tasks.": when, and how much it was
    /// saved with.
    public var saved: String?
    /// Nothing is on the table.
    public var empty: String?

    public init(
        title: String = "Today's plan", opening: String? = nil,
        hint: String = "What Moss suggests for today is ticked. Untick what you do not want. Nothing changes until you save.",
        prioritiesLine: String = "Your priorities stand as you set them. They change on their own page.", leftTitle: String? = nil,
        left: [Left] = [], suggested: String? = nil, suggestedOpen: ButtonPresentation? = nil, groups: [Group],
        overlapsTitle: String? = nil, overlaps: [Overlap] = [], sendsTitle: String? = nil, sendsHint: String? = nil,
        sends: OptionList = OptionList(.square, []), sent: [String] = [], note: String? = nil, barLine: String, save: ButtonPresentation,
        reset: ButtonPresentation? = nil, saved: String? = nil, empty: String? = nil
    ) {
        self.title = title
        self.opening = opening
        self.hint = hint
        self.prioritiesLine = prioritiesLine
        self.leftTitle = leftTitle
        self.left = left
        self.suggested = suggested
        self.suggestedOpen = suggestedOpen
        self.groups = groups
        self.overlapsTitle = overlapsTitle
        self.overlaps = overlaps
        self.sendsTitle = sendsTitle
        self.sendsHint = sendsHint
        self.sends = sends
        self.sent = sent
        self.note = note
        self.barLine = barLine
        self.save = save
        self.reset = reset
        self.saved = saved
        self.empty = empty
    }
}
