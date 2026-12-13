import Foundation
import SubstrateCore

/// Schema metadata for one argument declared on a `substrate.reamde.dev/core/function`.
public struct FunctionArgument: Codable, Equatable, Hashable, Sendable {
    public var name: String
    public var type: String
    public var description: String
    public var required: Bool
    public var repeated: Bool
    public var enumValues: [String]

    public init(
        name: String, type: String = "string", description: String = "", required: Bool = false,
        repeated: Bool = false, enumValues: [String] = []
    ) {
        self.name = name
        self.type = type
        self.description = description
        self.required = required
        self.repeated = repeated
        self.enumValues = enumValues
    }
}

/// Discovered `substrate.reamde.dev/core/function` descriptor used to render and validate prep actions.
public struct FunctionDescriptor: Codable, Equatable, Hashable, Sendable {
    public var id: String
    public var description: String
    public var effect: String
    public var approval: String
    public var arguments: [FunctionArgument]

    public init(
        id: String, description: String = "", effect: String = "none", approval: String = "none",
        arguments: [FunctionArgument] = []
    ) {
        self.id = id
        self.description = description
        self.effect = effect
        self.approval = approval
        self.arguments = arguments
    }

    public var requiresCountdown: Bool {
        effect == "irreversible" || effect == "external" || approval == "required"
    }
}

/// What the repository holds of what the pane reads, as the server last
/// said: the fixed kinds that exist, the kinds that bind the series trait,
/// and the kinds whose records are meetings. Kept on the device, so the
/// pane opens offline over the same kinds.
public struct Discovery: Codable, Equatable, Sendable {
    /// Of `TodayKinds.linkable`, the ones the repository declares.
    public var present: [String]
    /// The kinds that bind `routines/series`.
    public var series: [String]
    /// The kinds that bind core `temporal(range)` with `recurring` or
    /// `override`: a calendar's event and its series.
    public var calendars: [String]

    /// The task kind declares what version 4 of the tasks package added
    /// (`notBefore`, `prioritySetBy` and the rest): where it does not, the
    /// app writes none of them.
    public var taskMoves: Bool
    /// The list kind declares `priority`: where it does not, no project
    /// can be flagged.
    public var listPriority: Bool
    /// The task kind declares `parent` (tasks 6): where it does not, no
    /// step can be added. Absent in what an earlier build kept, which is
    /// then asked again.
    public var taskParent: Bool?
    /// The correction kind declares `reason` and `link` (today 5): where
    /// it does not, "Not mine" and "Not related" are not offered, since
    /// their record could not be written. Absent in what an earlier build
    /// kept, which is then asked again.
    public var correctionReason: Bool?
    /// The kinds this build looked for when it asked, and when it asked:
    /// a build that reads more, or a repository given more since, asks
    /// again. Absent in what an earlier build kept.
    public var known: [String]?
    public var at: Date?
    /// The correction kind's `reason` takes `withme` (today 8): where it
    /// does not, "Give it to me" is not offered. Absent in what an earlier
    /// build kept.
    public var correctionWithMe: Bool?
    /// The correction kind's `reason` takes `waiting` (today 8): where it
    /// does not, "Waiting on…" is not offered, since the owner's word
    /// could not be written. Absent in what an earlier build kept, which
    /// is then asked again.
    public var correctionWaiting: Bool?
    /// Of the provider functions the app answers through
    /// (`ReplyPlaces.functions`), the ones the repository holds. Absent in
    /// what an earlier build kept.
    public var functions: [String]?
    /// The repository holds the device calendar's event kind
    /// (`TodayKinds.appleEvent`): its events are meetings too. Absent in
    /// what an earlier build kept, which is then asked again.
    public var appleEvents: Bool?
    /// The `today/session` kind declares `list` (today 10): where it does not,
    /// sessions cannot persist explicit project links yet. Absent in what an
    /// earlier build kept, which is then asked again.
    public var sessionList: Bool?
    /// The repository declares `mneme.rxtx.dev/memory/relation`: grounded semantic
    /// relationships that supply task provenance chips.
    public var memoryRelations: Bool?
    /// Declared Chief of Staff prep brief kind identity (`mneme.rxtx.dev/assistant/prep`, etc.), empty when absent.
    public var prepBriefKind: String?
    /// Declared Chief of Staff project brief kind identity (`mneme.rxtx.dev/assistant/projectbrief`, etc.), empty when absent.
    public var projectBriefKind: String?
    /// Declared Chief of Staff contextual attachment kind identity (`mneme.rxtx.dev/assistant/attachment`, etc.), empty when absent.
    public var attachmentKind: String?
    /// Declared Chief of Staff automation playbook kind identity (`mneme.rxtx.dev/assistant/playbook`, etc.), empty when absent.
    public var playbookKind: String?
    /// Whether `substrate.reamde.dev/core/scheduledaction` is declared by the repository.
    public var scheduledActions: Bool?
    /// Whether `providers.substrate.reamde.dev/github/submitreview` is available.
    public var githubSubmitReview: Bool?
    /// Only the providers whose agent and tool declarations matched during discovery.
    public var investigator: Bool? = false
    public var sandbox: Bool? = false
    /// The server's description of the repository scope, empty when unavailable.
    public var workspaceTarget: String? = ""
    /// Whether `~/t3/start` is available.
    public var t3Start: Bool?
    var t3Routes: [T3Route]?
    /// Whether `~/t3/send` is available.
    public var t3Send: Bool?
    /// Discovered `substrate.reamde.dev/core/function` schemas keyed by function id.
    public var actionFunctions: [String: FunctionDescriptor]?

    public init(
        present: [String] = [], series: [String] = [], calendars: [String] = [], taskMoves: Bool = true, listPriority: Bool = true,
        taskParent: Bool = true, correctionReason: Bool = true, sessionList: Bool = true, memoryRelations: Bool = false,
        prepBriefKind: String = "", projectBriefKind: String = "", attachmentKind: String = "", playbookKind: String = "",
        scheduledActions: Bool = false,
        githubSubmitReview: Bool = false, t3Start: Bool = false, t3Send: Bool = false,
        actionFunctions: [String: FunctionDescriptor]? = [:]
    ) {
        self.present = present
        self.series = series
        self.calendars = calendars
        self.taskMoves = taskMoves
        self.listPriority = listPriority
        self.taskParent = taskParent
        self.correctionReason = correctionReason
        self.sessionList = sessionList
        self.memoryRelations = memoryRelations
        self.prepBriefKind = prepBriefKind
        self.projectBriefKind = projectBriefKind
        self.attachmentKind = attachmentKind
        self.playbookKind = playbookKind
        self.scheduledActions = scheduledActions
        self.githubSubmitReview = githubSubmitReview
        self.t3Start = t3Start
        self.t3Send = t3Send
        self.actionFunctions = actionFunctions
    }

    /// Whether a step can be added to a task.
    public var steps: Bool { taskParent ?? false }

    /// Whether a correction can say why without words, and which link of
    /// a dossier it is about.
    public var reasons: Bool { holds(TodayKinds.correction) && (correctionReason ?? false) }

    /// The kinds the data link reads whole and follows.
    public var linked: [String] {
        var out = TodayKinds.linkable.filter(present.contains)
        for kind in series.sorted() where !out.contains(kind) { out.append(kind) }
        // `mneme.rxtx.dev/memory/relation` is probed (`memoryRelations`) but intentionally omitted
        // from `linked`: the knowledge graph holds 30k+ rows (exceeding `LinkedRecords.readLimit`)
        // and generates continuous write traffic that floods the watch stream.
        if let prep = prepBriefKind, !prep.isEmpty, !out.contains(prep) { out.append(prep) }
        if let projectBrief = projectBriefKind, !projectBrief.isEmpty, !out.contains(projectBrief) { out.append(projectBrief) }
        if let attachment = attachmentKind, !attachment.isEmpty, !out.contains(attachment) { out.append(attachment) }
        if let playbook = playbookKind, !playbook.isEmpty, !out.contains(playbook) { out.append(playbook) }
        if scheduledActions == true && !out.contains(TodayKinds.scheduledAction) { out.append(TodayKinds.scheduledAction) }
        return out
    }

    public func holds(_ kind: String) -> Bool {
        present.contains(kind)
            || series.contains(kind)
            || (prepBriefKind.map { !$0.isEmpty && $0 == kind } ?? false)
            || (projectBriefKind.map { !$0.isEmpty && $0 == kind } ?? false)
            || (attachmentKind.map { !$0.isEmpty && $0 == kind } ?? false)
            || (playbookKind.map { !$0.isEmpty && $0 == kind } ?? false)
            || (scheduledActions == true && kind == TodayKinds.scheduledAction)
    }

    /// Whether to ask the repository again: this build reads kinds the
    /// answer did not cover or a property it did not look for, or the
    /// answer is more than six hours old (a package may have been added
    /// since).
    public func stale(at now: Date) -> Bool {
        let maxAge: TimeInterval = (holds(TodayKinds.session) && sessionList != true) ? 60 : 6 * 3600
        return known != TodayKinds.linkable || taskParent == nil || correctionReason == nil || correctionWaiting == nil || appleEvents == nil
            || sessionList == nil || memoryRelations == nil || prepBriefKind == nil || projectBriefKind == nil
            || attachmentKind == nil || playbookKind == nil || scheduledActions == nil
            || githubSubmitReview == nil || investigator == nil || sandbox == nil || workspaceTarget == nil || t3Start == nil || t3Send == nil
            || actionFunctions == nil
            || now.timeIntervalSince(at ?? .distantPast) > maxAge
    }

    /// The values an enum property of a kind's declaration takes, however
    /// the declaration writes them: `{value, label}` each, or the bare word.
    static func values(of property: JSONValue?) -> [String] {
        (property?["values"]?.array ?? []).compactMap { $0["value"]?.text ?? $0.text }
    }

    /// Whether a kind's declaration binds core `temporal` as a range.
    static func isRange(_ definition: [String: JSONValue]) -> Bool {
        (definition["traits"]?.array ?? []).contains { ($0.text ?? "").hasPrefix("substrate.reamde.dev/core/temporal(range") }
    }
}
