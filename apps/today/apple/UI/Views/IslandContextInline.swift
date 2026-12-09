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
    @Environment(IslandNav.self) private var envNav: IslandNav?

    var links: [ContextAttachment.Link]
    var sourceTab: IslandTab = .now

    var body: some View {
        if !links.isEmpty {
            WrapLayout(spacing: 6) {
                ForEach(links) { link in
                    let targetRoute = route(for: link)
                    let urlText = link.url?.trimmingCharacters(in: .whitespacesAndNewlines)
                    let enabled = targetRoute != nil || (urlText != nil && urlText?.isEmpty == false)
                    Button {
                        if let urlText, !urlText.isEmpty {
                            pane.openURL(urlText)
                        } else if let targetRoute {
                            if let envNav {
                                envNav.openDetail(.route(targetRoute), from: sourceTab)
                            } else {
                                pane.open(targetRoute)
                            }
                        }
                    } label: {
                        HStack(spacing: 5) {
                            Image(systemName: link.kind.symbol)
                                .font(sizes.font(.caption2, weight: .semibold))
                            Text(link.label)
                                .font(sizes.font(.caption2, weight: .medium))
                                .lineLimit(1)
                            if urlText != nil && urlText?.isEmpty == false {
                                Image(systemName: "arrow.up.right")
                                    .font(.system(size: 9, weight: .semibold))
                                    .foregroundStyle(.inkQuiet)
                            }
                        }
                        .foregroundStyle(.ink)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 4)
                        .background(TodayLook.fillQuiet.color, in: Capsule())
                    }
                    .buttonStyle(.plain)
                    .disabled(!enabled)
                    .help(link.subtitle ?? link.label)
                }
            }
        }
    }

    private func route(for link: ContextAttachment.Link) -> TodayRoute? {
        guard let record = link.record, let ref = RecordReference(path: record) else { return nil }
        switch ref.kind {
        case TodayKinds.task: return .task(ref.recordID)
        case TodayKinds.list: return .project(ref.recordID)
        case TodayKinds.contact: return .person(ref.recordID)
        default: return nil
        }
    }
}

/// Expandable markdown section (`ContextAttachment.Section`) with optional 1-click clipboard copy.
struct IslandContextSectionView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.copyText) private var copyText
    @Environment(\.colorScheme) private var scheme

    var section: ContextAttachment.Section
    @State private var isOpen: Bool
    @State private var copied = false

    init(section: ContextAttachment.Section) {
        self.section = section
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
                RecordMarkdownText(section.body)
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
    var defaultProject: String? = nil
    var primaryTaskID: String? = nil
    var primaryListID: String? = nil

    @State private var copiedID: String? = nil
    @State private var triggeredID: String? = nil

    var body: some View {
        let runnable = queuedAttachments.filter { $0.isActionableQueue }
        if !runnable.isEmpty || !actions.isEmpty {
            WrapLayout(spacing: 6) {
                ForEach(runnable) { attachment in
                    if attachment.status == .queued || attachment.status == .waiting || attachment.status == .error {
                        actionPill(
                            id: "run:\(attachment.id)",
                            symbol: "play.fill",
                            label: runnable.count > 1 ? "Run \(attachment.badge ?? attachment.title)" : "Run now",
                            prominent: true
                        ) {
                            pane.send(.runAttachment(id: attachment.id, version: attachment.version))
                        }
                        actionPill(
                            id: "skip:\(attachment.id)",
                            symbol: "forward.end",
                            label: "Skip",
                            prominent: false
                        ) {
                            pane.send(.skipAttachment(id: attachment.id, version: attachment.version))
                        }
                    }
                }

                ForEach(actions) { action in
                    let isCopied = copiedID == action.id
                    let isTriggered = triggeredID == action.id
                    let label = isCopied ? "Copied" : (isTriggered ? "Started" : action.label)
                    let prominent = action.kind == .t3send || action.kind == .draftreply || action.requiresApproval
                    actionPill(
                        id: action.id,
                        symbol: isCopied || isTriggered ? "checkmark" : action.kind.symbol,
                        label: label,
                        prominent: prominent
                    ) {
                        execute(action)
                    }
                    .help(action.summary ?? action.label)
                }
            }
        }
    }

    private func actionPill(
        id: String,
        symbol: String,
        label: String,
        prominent: Bool,
        action: @escaping @MainActor () -> Void
    ) -> some View {
        Button(action: action) {
            HStack(spacing: 4) {
                Image(systemName: symbol)
                    .font(sizes.font(.caption2, weight: .semibold))
                Text(label)
                    .font(sizes.font(.caption2, weight: .medium))
                    .lineLimit(1)
            }
            .foregroundStyle(prominent ? Color.onAction : .ink)
            .padding(.horizontal, 9)
            .padding(.vertical, 5)
            .background(prominent ? AnyShapeStyle(Color.action) : AnyShapeStyle(TodayLook.fillQuiet.color), in: Capsule())
        }
        .buttonStyle(.plain)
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
            let about = [recordPath].compactMap { $0 }.filter { !$0.isEmpty }
            let baseDoor = app.pane.composer.chat
            let door = ChatDoor(
                scope: defaultScope,
                agent: baseDoor?.agent ?? TodayKinds.assistant,
                thread: nil,
                name: title,
                sends: true,
                about: about
            )
            let fallbackPrompt =
                action.kind == .draftreply
                ? "Draft a reply regarding \"\(title)\"."
                : "Help with \"\(title)\"."
            let prompt = [action.prompt ?? fallbackPrompt, action.summary].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: "\n\n")
            pane.openChatDraft(door, prompt: prompt)
        case .t3start:
            let project = action.payload?["project"]?.text ?? defaultProject ?? "default"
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
        VStack(alignment: .leading, spacing: 10) {
            if let links = context?.links, !links.isEmpty {
                IslandContextLinksStrip(links: links, sourceTab: .now)
            }

            let summary = context?.summary ?? meeting.card.purpose
            if let summary, !summary.isEmpty {
                RecordMarkdownText(summary)
                    .font(sizes.text.footnote)
                    .foregroundStyle(.ink)
                    .fixedSize(horizontal: false, vertical: true)
            }

            if let sections = context?.sections, !sections.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(sections) { section in
                        IslandContextSectionView(section: section)
                    }
                }
            }

            if let error = context?.attachments.compactMap(\.error).first(where: { !$0.isEmpty }) {
                Text(error)
                    .font(sizes.font(.caption))
                    .foregroundStyle(.urgentWords)
            }

            IslandContextActionsBar(
                app: app,
                actions: context?.actions ?? [],
                queuedAttachments: context?.attachments ?? [],
                recordPath: nil,
                title: meeting.title,
                defaultScope: "meeting:\(meeting.id)"
            )
        }
    }
}
