import SubstrateCore
import SubstrateScreens

/// Chat's own settings: the assistants, then its sections as rows (Chats,
/// Notifications, Voice, Storage), beside the kit's Repository, Status and
/// About.
public struct ChatSettingsPresentation: Codable, Equatable, Sendable {
    public var assistants: AssistantsSection
    /// The owner's memories and instructions.
    public var guidance: GuidanceSection
    public var sections: [SettingsSection]
    /// Notifications are off for the app: the system's settings turn them on.
    public var notificationsDenied: Bool
    public var voiceLocale: String?
    public var micTap: MicAction = .dictate
    public var micHold: MicAction = .talk
    /// The default assistant's live voice; nil where the server has no
    /// live voice, or it is not one of the agents a session may talk to.
    public var liveVoice: LiveVoiceSection?
}

/// Settings → Live Voice: the model and the voice the default assistant
/// speaks with in a live session, saved for the whole repository.
public struct LiveVoiceSection: Codable, Equatable, Sendable {
    public var title: String
    /// "Assistant", and the agent's name.
    public var agent: LabeledValue
    public var modelLabel: String
    /// `<provider>/<model>`, always one of `models`' options.
    public var modelChoice: String
    /// The ready providers' models, a group each.
    public var models: [LiveVoiceModelGroup]
    public var voiceLabel: String
    /// Empty for the provider's default; always one of `voices`.
    public var voiceChoice: String
    public var voices: [SettingsOption]
    /// The pickers take a choice: read, and no write out.
    public var enabled: Bool
    /// Why they take none now: "Loading…", "Saving…".
    public var status: String?
    /// The read that failed, with Try Again.
    public var problem: FailurePresentation?
    /// The write that did not go through.
    public var saveProblem: String?
    public var footer: String
}

/// One provider's live models, each labelled with the provider.
public struct LiveVoiceModelGroup: Codable, Equatable, Sendable, Identifiable {
    /// The provider row's id.
    public var id: String
    public var title: String
    public var options: [SettingsOption]
}

public struct AssistantsSection: Codable, Equatable, Sendable {
    public var title: String
    public var footer: String
    public var defaultLabel: String
    /// The default for new chats, by id; empty for the last one chatted with.
    public var defaultChoice: String
    public var defaultOptions: [SettingsOption]
    public var rows: [AssistantRow]
    /// "No agent can chat yet.", "Loading…"
    public var empty: String?
    public var background: [AgentChoice]
    public var backgroundTitle: String
    public var backgroundFooter: String
}

public struct AssistantRow: Codable, Equatable, Sendable, Identifiable {
    public var id: String
    public var name: String
    public var description: String?
    /// What it runs on: "Provider" and "Model", where the agent names them,
    /// or those of the model a new chat takes, for an agent on `runsOn`.
    public var runsOn: [LabeledValue]
    public var offered: Bool
    /// The provider without a key, by id and name.
    public var keyless: KeylessProvider?
}

public struct KeylessProvider: Codable, Hashable, Sendable, Identifiable {
    public var id: String
    public var name: String
    public var action: String
}

/// Settings → Assistant: what the owner's assistants know about them and how
/// they should work, each list a screen of its own.
public struct GuidanceSection: Codable, Equatable, Sendable {
    public var title: String
    public var footer: String
    public var memories: GuidanceList
    public var instructions: GuidanceList
    /// Said until the first read lands.
    public var loading: String?
    /// Why the last read did not land, with Try Again.
    public var problem: FailurePresentation?
}

public struct GuidanceList: Codable, Equatable, Sendable {
    public var title: String
    /// How many there are, and how many are on: "3 of 4 on".
    public var count: String
    public var footer: String
    public var empty: String
    public var rows: [GuidanceRow]
    /// The editor's title: "Edit Memory".
    public var editTitle: String
    /// What a delete asks first, and why switching off may be better.
    public var deleteQuestion: String
    public var deleteMessage: String
}

/// One memory or instruction: its words, whether the agents read it, and its
/// facts, each labelled.
public struct GuidanceRow: Codable, Equatable, Sendable, Identifiable {
    public var id: String { reference.path }
    public var reference: RecordReference
    public var text: String
    public var active: Bool
    /// "For" the agent an instruction is for, "Added by" where it came from.
    public var facts: [LabeledValue]
    /// A write is out for it: it takes no other until that one lands.
    public var busy: Bool
    public var problem: String?
}
