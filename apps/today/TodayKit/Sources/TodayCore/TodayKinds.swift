/// Every kind and trait name the app reads or writes (docs/records.md).
/// Nothing else in the code spells one. The app publishes none of them and
/// asks for `full`, so a repository may hold any part of this list: the
/// app reads only the kinds it finds (`Discovery`).
public enum TodayKinds {
    public static let authority = "substrate.reamde.dev"
    public static let packageID = "\(authority)/today"

    // Projects and tasks.
    public static let list = "\(authority)/tasks/list"
    public static let task = "\(authority)/tasks/task"

    // Routines share a series trait with medication schedules.
    public static let series = "\(authority)/routines/series"
    public static let routine = "\(authority)/routines/routine"
    public static let log = "\(authority)/routines/routinelog"
    /// What a dose is of: read for its strength, which a dose's row says.
    public static let medication = "\(authority)/health/medication"

    // The app's own.
    public static let preference = "\(packageID)/preference"
    public static let plan = "\(packageID)/plan"
    public static let advice = "\(packageID)/advice"
    public static let digest = "\(packageID)/digest"
    public static let reviewmark = "\(packageID)/reviewmark"
    public static let dossier = "\(packageID)/dossier"
    public static let returnpoint = "\(packageID)/returnpoint"
    public static let rule = "\(packageID)/rule"
    /// What the owner said was wrong with a suggestion (today 4).
    public static let correction = "\(packageID)/correction"
    /// An agent session the owner opened, as the reader on their machine
    /// writes it (today 8).
    public static let session = "\(packageID)/session"
    /// What was sent from Today in the owner's name (today 8).
    public static let receipt = "\(packageID)/receipt"

    // Core.
    public static let patchRequest = "\(authority)/core/recordpatchrequest"
    public static let contact = "\(authority)/core/contact"
    public static let kind = "\(authority)/core/kind"
    /// A function's declaration: read to learn whether a provider can post
    /// and read a thread live.
    public static let function = "\(authority)/core/function"
    public static let recurring = "\(authority)/core/recurring"
    public static let override = "\(authority)/core/override"
    public static let instruction = "\(authority)/llm/instruction"
    /// One message of a thread with the assistant: the row a question the
    /// app sent is written under, which names its thread.
    public static let thread = "\(authority)/llm/thread"
    public static let message = "\(authority)/llm/message"
    /// A tool call that waits for the owner to allow or refuse it.
    public static let approval = "\(authority)/llm/approval"
    /// A fact the assistant remembers about the owner.
    public static let memory = "\(authority)/llm/memory"
    /// An event pushed from the owner's device calendar (EventKit).
    public static let appleEvent = "providers.\(authority)/apple/event"

    /// The raw source kinds a read of what just arrived may find: a
    /// repository holds any part of this list. Raw chat firehoses
    /// (Slack, Beeper) belong in digests, never uncurated into Updates.
    public static let sourceKinds = [
        "providers.\(authority)/github/pullrequest", "providers.\(authority)/google/gmailmessage",
        "providers.\(authority)/linear/issue", "providers.\(authority)/notion/page",
    ]

    /// A grounded semantic relationship in the owner's personal knowledge graph (`mneme.rxtx.dev/memory/relation`).
    public static let memoryRelation = "mneme.rxtx.dev/memory/relation"
    /// Chief of Staff preparation brief candidates (`mneme.rxtx.dev/assistant/prep` or published `prep/prep`).
    public static let prepBriefCandidates = [
        "mneme.rxtx.dev/assistant/prep",
        "mnemosyne.reamde.dev/prep/prep",
    ]
    /// Chief of Staff project living brief candidates (`mneme.rxtx.dev/assistant/projectbrief`, etc.).
    public static let projectBriefCandidates = [
        "mneme.rxtx.dev/assistant/projectbrief",
        "mnemosyne.reamde.dev/prep/projectbrief",
        "\(authority)/today/projectbrief",
    ]
    /// Chief of Staff contextual attachment candidates (`mneme.rxtx.dev/assistant/attachment`, etc.).
    public static let attachmentCandidates = [
        "mneme.rxtx.dev/assistant/attachment",
        "mnemosyne.reamde.dev/prep/attachment",
    ]
    /// Chief of Staff automation playbook candidates (`mneme.rxtx.dev/assistant/playbook`, etc.).
    public static let playbookCandidates = [
        "mneme.rxtx.dev/assistant/playbook",
        "mnemosyne.reamde.dev/prep/playbook",
    ]
    public static let evidenceFile = "mneme.rxtx.dev/assistant/evidencefile"
    /// Core scheduled one-shot/recurring patch or agent follow-up action (`core/scheduledaction`).
    public static let scheduledAction = "\(authority)/core/scheduledaction"
    /// Provider function that submits a GitHub pull request review.
    public static let githubRefresh = "providers.\(authority)/github/githubfetchurl"
    public static let githubSubmitReview = "providers.\(authority)/github/submitreview"
    /// Provider function that posts a Slack message.
    public static let slackPostMessage = "providers.\(authority)/slack/postmessage"
    /// Function that starts a T3 Code coding session.
    public static let t3Route = "~/t3/route"
    public static let t3Start = "~/t3/start"
    /// Function that sends a follow-up message to an existing T3 Code thread.
    public static let t3Send = "~/t3/send"

    /// The assistants and specialized subagents.
    public static let investigator = "mneme.rxtx.dev/assistant/investigator"
    public static let sandbox = "~/taskwork/sandbox"
    static let sandboxAgent = "\(authority)/core/agent/\(sandbox)"
    public static let workspace = "~/taskwork/workspace"
    static let workspaceAgent = "\(authority)/core/agent/\(workspace)"
    static let mcpServer = "\(authority)/llm/mcpserver"
    static let environment = "\(authority)/llm/environment"
    static let grant = "\(authority)/llm/grant"
    static let agentTask = "\(authority)/llm/task"
    static let artifact = "\(authority)/llm/artifact"
    public static let assistant = "\(authority)/assistant/moss"
    public static let architect = "\(authority)/assistant/architect"
    public static let librarian = "\(authority)/assistant/librarian"
    public static let secretary = "\(authority)/assistant/secretary"

    /// The kinds read whole and followed through the watch, where the
    /// repository holds them; the series kinds join them once discovered.
    public static let linkable = [
        list, task, log, medication, preference, plan, advice, digest, reviewmark, dossier, returnpoint, instruction, correction, session,
        receipt, rule, memory, evidenceFile,
    ]

    /// The one preference record, and the digest and review mark that
    /// belong to no project.
    public static let preferenceID = "default"
    public static let unfiled = "unfiled"
}
