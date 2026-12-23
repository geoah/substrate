import SubstrateAPI
import SubstrateCore
import SubstrateLocal
import SubstrateScreens

/// Chat's own settings, in its words; the kit's sections (Repository,
/// Status, About) are drawn beside them from the link's presentation.
extension ChatApp {
    func settings(_ state: State) -> ChatSettingsPresentation {
        let all = state.agentList
        let defaults = defaultOffered(all)
        let chat = all.filter(\.chatCapable).sorted { $0.name < $1.name }
        let background = all.filter { !$0.chatCapable }.sorted { $0.name < $1.name }
        let rows = chat.map { agent -> AssistantRow in
            // What a new chat runs on: an agent on `runsOn` reads as the
            // entry one would take (decision record 0242).
            let providerID = state.providerID(of: agent)
            let provider = providerID.flatMap { state.providers[$0] }.map(Provider.init(record:))
            return AssistantRow(
                id: agent.id, name: agent.name, description: agent.description,
                runsOn: [
                    (provider?.name ?? providerID.map(providerName)).map { LabeledValue("Provider", $0) },
                    state.model(of: agent).map { LabeledValue("Model", $0, verbatim: true) },
                ].compactMap { $0 },
                offered: state.preferences.offers(agent, defaults: defaults),
                keyless: state.keyless(agent.id).map { KeylessProvider(id: $0.id, name: $0.name, action: "No API key: Add") })
        }
        let assistants = AssistantsSection(
            title: "Assistants",
            footer:
                "The assistants switched on are offered for new chats, in the app and to the Action Button. New primary agents are switched on when they appear.",
            defaultLabel: "Default for new chats", defaultChoice: state.preferences.defaultAgent ?? "",
            defaultOptions: [SettingsOption(id: "", label: "The last one I chatted with")]
                + state.offered.map { SettingsOption(id: $0.id, label: $0.name) },
            rows: rows, empty: chat.isEmpty ? (state.loaded ? "No agent can chat yet." : "Loading…") : nil,
            background: background.map(Self.choice), backgroundTitle: "Works for other agents",
            backgroundFooter: "These agents only take work from other agents, so they are not offered for chats.")
        let prefs = state.preferences
        let reach = Self.reach(state, platform: platform)
        let denied = state.permission == .off
        // Not asked yet, or the app's offer was put off: asked from here.
        let unasked = state.permission == .notAsked
        var sections = [
            SettingsSection(
                id: .app("chats"), title: "Chats",
                rows: [
                    SettingsRow(id: .app("showAutomated"), label: "Show automated runs", control: .toggle(prefs.showAutomated)),
                    SettingsRow(id: .app("expandThinking"), label: "Expand thinking", control: .toggle(prefs.expandThinking)),
                    SettingsRow(id: .app("wrapCode"), label: "Wrap long lines of code", control: .toggle(prefs.wrapCode)),
                    SettingsRow(id: .app("technicalDetails"), label: "Technical details", control: .toggle(prefs.technicalDetails)),
                ], footer: "Automated runs are the ones a trigger, a schedule or a webhook started. Technical details show each chat's id, status and cost."),
            SettingsSection(
                id: .app("notifications"), title: "Notifications",
                rows: [
                    SettingsRow(id: .app("notifyReplies"), label: "Replies", control: .toggle(prefs.notifyReplies)),
                    SettingsRow(id: .app("notifyAttention"), label: "Questions and suggestions", control: .toggle(prefs.notifyAttention)),
                ]
                    + (denied
                        ? [
                            SettingsRow(
                                id: .app("allowNotifications"), label: "Allow Notifications in Settings",
                                control: .action(destructive: false, enabled: true))
                        ] : [])
                    + (unasked
                        ? [
                            SettingsRow(
                                id: .app("askNotifications"), label: "Turn On Notifications",
                                control: .action(destructive: false, enabled: true))
                        ] : []),
                footer: denied
                    ? "Notifications are off for Substrate Chat. " + reach
                    : unasked ? "Substrate Chat has not asked to notify you yet. " + reach : reach),
        ]
        if state.session != nil {
            sections.append(SettingsPresenter.storage(state.usage, budget: ChatStorage.budget))
            sections.append(
                SettingsSection(
                    id: .app("diagnostics"), title: "Diagnostics",
                    rows: [SettingsRow(id: .app("shareDiagnostics"), label: "Share Diagnostics", control: .action(destructive: false, enabled: true))],
                    footer: DiagnosticsReport.promise + " You see all of it before you share it."))
        }
        return ChatSettingsPresentation(
            assistants: assistants, guidance: guidance(state), sections: sections, notificationsDenied: denied,
            voiceLocale: prefs.voiceLocale, micTap: prefs.micTap, micHold: prefs.micHold, liveVoice: liveVoice(state))
    }

    /// The default assistant's live voice, or nil where there is none to
    /// choose: no live voice on the server, no assistant, or one a live
    /// session does not talk to.
    func liveVoice(_ state: State) -> LiveVoiceSection? {
        guard state.session != nil, state.voiceListed, let agent = state.defaultAgent else { return nil }
        let held = state.liveVoice
        let footer = "For live conversations with \(agent.name), the default for new chats. Your choice applies on every device signed in here."
        var section = LiveVoiceSection(
            title: "Live Voice", agent: LabeledValue("Assistant", agent.name), modelLabel: "Live Model", modelChoice: "", models: [],
            voiceLabel: "Live Voice", voiceChoice: "", voices: [], enabled: false, status: nil, problem: nil,
            saveProblem: held.failed.map { FailurePresenter.line($0) }, footer: footer)
        guard held.read, let shown = state.liveVoiceShown(agent.id) else {
            if held.read { return nil }
            // Nothing read yet: the pickers hold one line saying why.
            let status = held.problem == nil ? "Loading…" : "Not available"
            section.models = [LiveVoiceModelGroup(id: "", title: "", options: [SettingsOption(id: "", label: status)])]
            section.voices = [SettingsOption(id: "", label: status)]
            section.status = held.problem == nil ? "Loading the live voice settings…" : nil
            section.problem = held.problem.map { problem in
                var context = FailurePresenter.Context()
                context.busy = held.reading
                return FailurePresenter.present(problem, context)
            }
            return section
        }
        let providers = held.capabilities?.providers ?? []
        section.models = Self.liveModels(providers, shown: shown)
        section.modelChoice = "\(shown.provider)/\(shown.model)"
        section.voices = Self.liveVoices(providers.first { $0.id == shown.provider }, shown: shown)
        section.voiceChoice = shown.voice
        section.enabled = held.pending == nil
        section.status = held.pending == nil ? nil : "Saving…"
        return section
    }

    /// The ready providers' models, a group each, and the one shown where
    /// none of them lists it.
    static func liveModels(_ providers: [VoiceProviderCapability], shown: LiveVoiceShown) -> [LiveVoiceModelGroup] {
        func label(_ provider: String) -> String { providers.first { $0.id == provider }?.label ?? provider }
        var groups = providers.filter(\.ready).map { provider in
            let models = provider.models.isEmpty ? provider.defaultModel.map { [$0] } ?? [] : provider.models
            return LiveVoiceModelGroup(
                id: provider.id, title: provider.label,
                options: models.map { SettingsOption(id: "\(provider.id)/\($0)", label: "\(provider.label) · \($0)") })
        }
        let current = "\(shown.provider)/\(shown.model)"
        if !groups.contains(where: { $0.options.contains { $0.id == current } }) {
            let option = SettingsOption(id: current, label: "\(label(shown.provider)) · \(shown.model)")
            if let at = groups.firstIndex(where: { $0.id == shown.provider }) {
                groups[at].options.append(option)
            } else {
                groups.append(LiveVoiceModelGroup(id: shown.provider, title: label(shown.provider), options: [option]))
            }
        }
        return groups
    }

    /// The provider's default first, then its voices, and the one shown
    /// where it does not list it.
    static func liveVoices(_ provider: VoiceProviderCapability?, shown: LiveVoiceShown) -> [SettingsOption] {
        let first = SettingsOption(id: "", label: provider?.defaultVoice.map { "Default (\($0))" } ?? "Default")
        var voices = (provider?.voices ?? []).filter { !$0.isEmpty }.map { SettingsOption(id: $0, label: $0) }
        if !shown.voice.isEmpty, !voices.contains(where: { $0.id == shown.voice }) {
            voices.append(SettingsOption(id: shown.voice, label: shown.voice))
        }
        return [first] + voices
    }

    /// How a reply or a question reaches the person while the app is not
    /// open: through pushes where the install holds a registration, and
    /// why not where it does not and the person could change that.
    static func reach(_ state: State, platform: ChatPlatform) -> String {
        let local =
            platform == .ios
            ? "a reply notifies when the app sees it settle while it is open, or when iOS lets it check in the background."
            : "replies and questions notify while the app is open."
        guard platform == .ios else { return "Your server has no push here: " + local }
        if state.pushHeld {
            return "Replies and questions reach this device from your server even while Substrate Chat is closed. "
                + "A server only your home network or a VPN reaches can't be asked what they say from elsewhere, so there they show without it."
        }
        switch state.push?.standing {
        case .noRelay? where state.session?.scopes == nil:
            return "This sign-in doesn't notify a closed app: it has no access of Substrate Chat's own. "
                + "Move to app access, where your server offers it, and it will. Until then " + local
        case .off?:
            return "Your server's operator turned push off: " + local
        default:
            break
        }
        return state.pushListed ? "Your server can't push to this device now: " + local : "Your server has no push: " + local
    }

    /// The owner's memories and instructions, in the words the console's
    /// Assistant group uses for them.
    func guidance(_ state: State) -> GuidanceSection {
        let held = state.guidance
        func row(_ record: Record) -> GuidanceRow {
            let reference = RecordReference(kind: record.kind, id: record.id)
            var facts: [LabeledValue] = []
            if let path = record["agent"]?.referencePath {
                let prefix = "\(Kinds.agent)/"
                let agent = path.hasPrefix(prefix) ? String(path.dropFirst(prefix.count)) : path
                facts.append(LabeledValue("For", state.agent(agent)?.name ?? agentName(agent)))
            }
            switch record["source"]?.string {
            case "agent": facts.append(LabeledValue("Added by", "an assistant, accepted by you"))
            case "import": facts.append(LabeledValue("Added by", "an import"))
            default: facts.append(LabeledValue("Added by", "you"))
            }
            return GuidanceRow(
                reference: reference, text: record["text"]?.string ?? "", active: record["active"]?.bool != false, facts: facts,
                busy: held.busy.contains(reference.path), problem: held.failed[reference.path].map { FailurePresenter.line($0) })
        }
        func count(_ rows: [GuidanceRow]) -> String {
            let on = rows.count { $0.active }
            if rows.isEmpty { return "None" }
            return on == rows.count ? "\(rows.count)" : "\(on) of \(rows.count) on"
        }
        let memories = held.memories.map(row)
        let instructions = held.instructions.map(row)
        return GuidanceSection(
            title: "Assistant", footer: "What your assistants know about you, and how you asked them to work.",
            memories: GuidanceList(
                title: "Memories", count: count(memories),
                footer:
                    "Facts you keep for your assistants. One that keeps memories reads the ones switched on at the start of every chat.",
                empty: "No memories yet. Tell your assistant something about yourself to remember.", rows: memories,
                editTitle: "Edit Memory", deleteQuestion: "Delete this memory?",
                deleteMessage: "Your assistants stop reading it. To keep it without using it, switch it off instead."),
            instructions: GuidanceList(
                title: "Instructions", count: count(instructions),
                footer:
                    "How you asked each assistant to work. It reads its instructions that are switched on at the start of every chat, after its own.",
                empty: "No instructions yet. Ask your assistant to work differently, and it suggests one for you to accept.",
                rows: instructions, editTitle: "Edit Instruction", deleteQuestion: "Delete this instruction?",
                deleteMessage: "Its assistant stops reading it. To keep it without using it, switch it off instead."),
            loading: held.read ? nil : (held.problem == nil ? "Loading…" : nil),
            problem: held.problem.map { problem in
                var context = FailurePresenter.Context()
                context.busy = held.reading
                return FailurePresenter.present(problem, context)
            })
    }
}
