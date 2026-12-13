import SubstrateCore
import SubstrateUI
import SwiftUI
import TodayCore

// Shared inline contextual disclosure views & action dispatchers used by Col 1 (meetings),
// Col 2 (tasks), and Col 3 (attachment deltas). Keeps markdown sections, clipboard copy feedback,
// typed links, and executable action execution consistent with zero duplication.

/// Helper mapping `InlineBadge.Tone` into `IslandProjectMetaBadge` styling across context pills.
struct IslandInlinePillView: View {
    @Environment(\.sizes) private var sizes
    var text: String
    var tone: InlineBadge.Tone = .neutral

    var body: some View {
        let fg: Color =
            switch tone {
            case .ok: .mossWords
            case .warning: .cautionWords
            case .attention: .urgentWords
            case .neutral: .inkSecond
            }
        let bg: Color =
            switch tone {
            case .ok: TodayLook.mossFill.color.opacity(0.6)
            case .warning: TodayLook.cautionFill.color.opacity(0.6)
            case .attention: TodayLook.urgentFill.color.opacity(0.6)
            case .neutral: TodayLook.fillQuiet.color
            }
        Text(text)
            .font(sizes.font(.caption2, weight: .semibold))
            .foregroundStyle(fg)
            .padding(.horizontal, 7)
            .padding(.vertical, 3)
            .background(bg, in: Capsule())
            .lineLimit(1)
    }
}

/// Horizontal/wrapping strip of typed links (`ContextAttachment.Link`) with instant URL/record navigation.
struct IslandContextLinksStrip: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(\.islandPresentation) private var envApp
    @Environment(\.insideIslandSheet) private var insideIslandSheet
    @Environment(IslandNav.self) private var envNav: IslandNav?

    var links: [ContextAttachment.Link]
    var sourceTab: IslandTab = .now

    var body: some View {
        if !links.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                ForEach(links) { link in
                    let targetRoute = islandRoute(forRecordPath: link.record)
                    let urlText = link.url?.trimmingCharacters(in: .whitespacesAndNewlines)
                    let hasURL = urlText != nil && urlText?.isEmpty == false
                    if let record = link.record, !record.isEmpty, RecordReference(path: record) != nil {
                        IslandRecordLinkPill(
                            path: record,
                            title: link.label,
                            url: link.url,
                            sourceTab: sourceTab
                        )
                    } else {
                        IslandExternalLinkChip(
                            label: link.label,
                            symbol: link.kind.symbol,
                            subtitle: link.subtitle ?? urlText,
                            disabled: !hasURL && targetRoute == nil
                        ) {
                            islandDetailOrFallback(
                                forPath: link.record,
                                url: urlText,
                                app: envApp,
                                nav: envNav,
                                pane: pane,
                                sourceTab: sourceTab,
                                push: insideIslandSheet
                            )
                        }
                    }
                }
            }
        }
    }
}

/// Expandable markdown section (`ContextAttachment.Section`) with optional 1-click clipboard copy.
struct IslandContextSectionView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.copyText) private var copyText
    @Environment(\.colorScheme) private var scheme

    var section: ContextAttachment.Section
    var citations: [ProjectBrief.Citation] = []
    @State private var isOpen: Bool
    @State private var copied = false

    init(section: ContextAttachment.Section, citations: [ProjectBrief.Citation] = []) {
        self.section = section
        self.citations = citations
        _isOpen = State(initialValue: section.defaultOpen)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Button {
                    withAnimation(Island.motion) { isOpen.toggle() }
                } label: {
                    HStack(spacing: 5) {
                        Image(systemName: "chevron.right")
                            .font(.system(size: 9, weight: .bold))
                            .rotationEffect(.degrees(isOpen ? 90 : 0))
                            .foregroundStyle(.inkSecond)
                        Text(section.title)
                            .font(sizes.font(.caption, weight: .semibold))
                            .foregroundStyle(.ink)
                            .lineLimit(1)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                Spacer(minLength: 4)

                if section.copyable && !section.body.isEmpty {
                    Button {
                        copyText(section.body)
                        copied = true
                        Task {
                            try? await Task.sleep(for: .seconds(1.5))
                            copied = false
                        }
                    } label: {
                        HStack(spacing: 3) {
                            Image(systemName: copied ? "checkmark" : "doc.on.doc")
                                .font(.system(size: 10, weight: .semibold))
                            Text(copied ? "Copied" : "Copy")
                                .font(sizes.font(.caption2, weight: .medium))
                        }
                        .foregroundStyle(copied ? .mossWords : .inkSecond)
                        .padding(.horizontal, 7)
                        .padding(.vertical, 3)
                        .background(TodayLook.fillQuiet.color, in: Capsule())
                    }
                    .buttonStyle(.plain)
                }
            }

            if isOpen && !section.body.isEmpty {
                IslandCitedMarkdownText(text: section.body, citations: citations)
                    .font(sizes.text.footnote)
                    .foregroundStyle(.ink)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(8)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(
                        TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.5 : 0.7),
                        in: RoundedRectangle(cornerRadius: TodayLook.Radius.control, style: .continuous)
                    )
            }
        }
    }
}

/// Executable actions row for contextual attachments, meetings, and tasks.
struct IslandContextActionsBar: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(\.copyText) private var copyText

    var app: TodayPresentation
    var actions: [ContextAttachment.Action]
    var queuedAttachments: [ContextAttachment] = []
    var recordPath: String?
    var title: String
    var defaultScope: String
    var primaryTaskID: String? = nil
    var primaryListID: String? = nil
    var existingMossThread: String? = nil

    @State private var copiedID: String? = nil
    @State private var triggeredID: String? = nil

    var body: some View {
        let runnable = queuedAttachments.filter { $0.isActionableQueue }
        let task = primaryTaskID.flatMap { app.island.taskContexts[$0] }
        let moss = task?.mossThreadAction
        let otherActions = actions.filter { $0.id != moss?.id }
        if let task, moss != nil || !task.threadOffers.isEmpty {
            TaskThreadControls(context: task, openMoss: moss.map { action in { execute(action) } })
                .id(task.id)
        }
        if !runnable.isEmpty || !otherActions.isEmpty {
            WrapLayout(spacing: 6) {
                ForEach(runnable) { attachment in
                    if attachment.status == .queued || attachment.status == .waiting || attachment.status == .error {
                        IslandActionButton(
                            symbol: "play.fill",
                            label: runnable.count > 1 ? "Run \(attachment.badge ?? attachment.title)" : "Run now",
                            prominent: true
                        ) {
                            pane.send(.runAttachment(id: attachment.id, version: attachment.version))
                        }
                        IslandActionButton(
                            symbol: "forward.end",
                            label: "Skip",
                            prominent: false
                        ) {
                            pane.send(.skipAttachment(id: attachment.id, version: attachment.version))
                        }
                    }
                }

                ForEach(otherActions.filter { ($0.id != "work-reply" && $0.id != "work-evidence") || investigation($0) != nil }) { action in
                    if action.kind == .openurl {
                        let isPR = action.url?.contains("/pull/") == true
                        IslandExternalLinkChip(
                            label: action.displayLabel,
                            symbol: isPR ? "arrow.triangle.pull" : "globe",
                            subtitle: action.summary ?? action.url ?? action.displayLabel,
                            disabled: (action.url ?? "").isEmpty
                        ) {
                            execute(action)
                        }
                    } else {
                        let isCopied = copiedID == action.id
                        let isTriggered = triggeredID == action.id
                        let label = isCopied ? "Copied" : (isTriggered ? "Started" : action.displayLabel)
                        let prominent = action.kind == .t3send || action.kind == .draftreply || action.requiresApproval
                        IslandActionButton(
                            symbol: isCopied || isTriggered ? "checkmark" : action.kind.symbol,
                            label: label,
                            prominent: prominent
                        ) {
                            execute(action)
                        }
                        .help(action.summary ?? action.displayLabel)
                    }
                }
            }
        }
    }

    private func investigation(_ action: ContextAttachment.Action) -> ChatDoor? {
        guard pane.draftChat != nil, let target = recordPath, target.hasPrefix(TodayKinds.task + "/"),
            let context = app.island.taskContexts[String(target.dropFirst(TodayKinds.task.count + 1))]
        else { return nil }
        for offer in context.offers where offer.version == action.payload?["taskVersion"]?.int {
            if case let .conversation(door) = offer.destination, door.agent == TodayKinds.investigator { return door }
        }
        return nil
    }

    private func execute(_ action: ContextAttachment.Action) {
        switch action.kind {
        case .copytext:
            let payload = action.copyText ?? action.summary ?? action.prompt ?? ""
            guard !payload.isEmpty else { return }
            copyText(payload)
            copiedID = action.id
            Task {
                try? await Task.sleep(for: .seconds(1.5))
                copiedID = nil
            }
        case .openurl:
            if let url = action.url, !url.isEmpty {
                pane.openURL(url)
            }
        case .mnemechat, .draftreply:
            let attachmentPaths = queuedAttachments.filter { $0.status != .skipped }.map(\.path)
            var about: [String] = []
            var seen: Set<String> = []
            for candidate in [recordPath].compactMap({ $0 }) + attachmentPaths {
                let path = candidate.trimmingCharacters(in: .whitespacesAndNewlines)
                guard !path.isEmpty, seen.insert(path).inserted else { continue }
                about.append(path)
                if about.count >= 8 { break }
            }
            if action.id == "work-reply" || action.id == "work-evidence" {
                guard let target = recordPath, target.hasPrefix(TodayKinds.task + "/"),
                    let prompt = action.prompt, let draftChat = pane.draftChat
                else { return }
                let task = String(target.dropFirst(TodayKinds.task.count + 1))
                guard let card = app.island.taskContexts[task]?.attachments.first,
                    card.target == target, card.id == "work-" + task, card.phase == .live, card.status == .ready,
                    card.actions.contains(action)
                else { return }
                guard let door = investigation(action) else { return }
                draftChat(door, prompt)
                return
            }
            let baseDoor = app.pane.composer.chat
            let existingThread = existingMossThread.flatMap { $0.isEmpty ? nil : $0 }
            let door = ChatDoor(
                scope: defaultScope,
                agent: baseDoor?.agent ?? TodayKinds.assistant,
                thread: existingThread,
                name: title,
                sends: true,
                about: about
            )
            if action.kind == .mnemechat, existingThread != nil, let openChat = pane.chat {
                openChat(door, nil)
                return
            }
            let fallbackPrompt =
                action.kind == .draftreply
                ? "Draft a reply regarding \"\(title)\"."
                : "Help with \"\(title)\"."
            let prompt = [action.prompt ?? fallbackPrompt, action.summary].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: "\n\n")
            pane.openChatDraft(door, prompt: prompt)
        case .t3start:
            guard let project = action.payload?["project"]?.text, !project.isEmpty else { return }
            let prompt = action.prompt ?? action.payload?["prompt"]?.text ?? title
            let taskID = action.payload?["taskId"]?.text ?? primaryTaskID
            let listID = action.payload?["listId"]?.text ?? primaryListID
            pane.send(.startT3Session(project: project, prompt: prompt, taskID: taskID, listID: listID))
            markTriggered(action.id)
        case .t3send:
            let threadID = action.payload?["threadId"]?.text ?? action.payload?["threadID"]?.text ?? action.payload?["thread_id"]?.text ?? ""
            if !threadID.isEmpty {
                let prompt = action.prompt ?? action.payload?["prompt"]?.text ?? "Continue on \(title)"
                let taskID = action.payload?["taskId"]?.text ?? primaryTaskID
                let listID = action.payload?["listId"]?.text ?? primaryListID
                pane.send(.sendT3Message(threadID: threadID, prompt: prompt, taskID: taskID, listID: listID))
                markTriggered(action.id)
            } else if let url = action.url, !url.isEmpty {
                pane.openURL(url)
            }
        case .callfunction:
            if let callable = action.callable, !callable.isEmpty {
                pane.send(
                    .callAttachmentFunction(
                        attachmentID: recordPath ?? defaultScope,
                        actionID: action.id,
                        callable: callable,
                        label: action.label,
                        input: action.payload ?? JSONObject()
                    )
                )
                markTriggered(action.id)
            }
        }
    }

    private func markTriggered(_ id: String) {
        triggeredID = id
        Task {
            try? await Task.sleep(for: .seconds(1.5))
            triggeredID = nil
        }
    }
}

/// Complete inline disclosure body rendered under an expanded Meeting row in Col 1 (`Today`).
struct IslandMeetingInlineBody: View {
    @Environment(\.sizes) private var sizes

    var app: TodayPresentation
    var meeting: MeetingRow
    var context: MeetingInlineContext?

    var body: some View {
        let citations = context?.attachments.flatMap(\.citations) ?? []
        let existingMossThread = context?.conversations.first(where: { $0.provider == LinkedAgentThread.Provider.moss })?.chatDoor?.thread

        VStack(alignment: .leading, spacing: 10) {
            let summary = context?.summary ?? meeting.card.purpose
            if let summary, !summary.isEmpty {
                IslandCitedMarkdownText(text: summary, citations: citations)
                    .font(sizes.text.footnote)
                    .foregroundStyle(.ink)
                    .fixedSize(horizontal: false, vertical: true)
            }

            if !citations.isEmpty || !(context?.links.isEmpty ?? true) {
                IslandCitationsDisclosure(citations: citations, links: context?.links ?? [], sourceTab: .now)
            }

            if let sections = context?.sections, !sections.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(sections) { section in
                        IslandContextSectionView(section: section, citations: citations)
                    }
                }
            }

            if let error = context?.attachments.compactMap(\.error).first(where: { !$0.isEmpty }) {
                Text(error)
                    .font(sizes.font(.caption))
                    .foregroundStyle(.urgentWords)
            }

            let meetingRecordPath =
                meeting.card.moss?.chat?.about.first
                ?? context?.conversations.first(where: { $0.provider == LinkedAgentThread.Provider.moss })?.chatDoor?.about.first
            IslandContextActionsBar(
                app: app,
                actions: context?.actions ?? [],
                queuedAttachments: context?.attachments ?? [],
                recordPath: meetingRecordPath,
                title: meeting.title,
                defaultScope: "meeting:\(meeting.id)",
                existingMossThread: existingMossThread
            )
        }
    }
}
