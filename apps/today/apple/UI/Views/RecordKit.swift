import SubstrateUI
import SwiftUI
import TodayCore

// Reusable record UI components: typed badges, uniform action button bar,
// compact related records list, and inline background agent run status cards.

/// A subtle, uniform capsule badge identifying a record's semantic kind
/// (GitHub PR, Slack, Email, Episode, Summary, Linear, Notion, etc.).
struct RecordKindBadge: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    var kind: RecordKind

    var body: some View {
        HStack(spacing: 4) {
            Image(systemName: kind.symbol).font(sizes.font(.caption2, weight: .semibold))
            Text(kind.label).font(sizes.font(.caption2, weight: .semibold)).lineLimit(1)
        }
        .foregroundStyle(foreground)
        .padding(.horizontal, 7)
        .padding(.vertical, 3)
        .background(fill, in: Capsule())
    }

    private var foreground: Color {
        switch kind {
        case .githubPR, .githubIssue, .linearIssue: .cautionWords
        case .suggestedTask, .agentRun: .ink
        default: .inkSecond
        }
    }

    private var fill: Color {
        switch kind {
        case .githubPR, .githubIssue, .linearIssue: .cautionFill
        case .suggestedTask, .agentRun: TodayLook.ink.color.opacity(scheme == .dark ? 0.18 : 0.10)
        default: TodayLook.ink.color.opacity(scheme == .dark ? 0.11 : 0.06)
        }
    }
}

/// A subtle capsule badge for a calendar event's detected subtype (1:1,
/// Interview, External, Standup, Focus).
struct MeetingSubtypeBadge: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    var subtype: MeetingSubtype

    var body: some View {
        HStack(spacing: 4) {
            Image(systemName: subtype.symbol).font(sizes.font(.caption2, weight: .semibold))
            Text(subtype.label).font(sizes.font(.caption2, weight: .semibold)).lineLimit(1)
        }
        .foregroundStyle(subtype == .interview || subtype == .external ? Color.cautionWords : Color.inkSecond)
        .padding(.horizontal, 7)
        .padding(.vertical, 3)
        .background(
            (subtype == .interview || subtype == .external
                ? Color.cautionFill
                : TodayLook.ink.color.opacity(scheme == .dark ? 0.11 : 0.06)),
            in: Capsule())
    }
}

/// A uniform wrapping bar of capsule action buttons for any expanded record:
/// contextual agent triggers, external source links, optional page opener,
/// and "Ask Moss". Every action is a real capsule button; never a bare text row.
struct RecordActionBar: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    var actions: [RecordAction]
    var links: [SourceLink] = []
    var openPage: TodayRoute? = nil

    var body: some View {
        if !actions.isEmpty || !links.isEmpty || openPage != nil {
            WrapLayout(spacing: 8) {
                ForEach(actions) { action in
                    actionButton(action)
                }
                if let openPage {
                    Button {
                        pane.open(openPage)
                    } label: {
                        HStack(spacing: 5) {
                            Text("Open page").lineLimit(1)
                            Image(systemName: "chevron.right").font(sizes.font(.caption2, weight: .bold))
                        }
                        .font(sizes.text.footnote.weight(.semibold))
                        .foregroundStyle(.ink)
                        .padding(.horizontal, 11)
                        .padding(.vertical, 6)
                        .contentShape(Capsule())
                    }
                    .buttonStyle(.plain)
                    .glassEffect(.regular.interactive(), in: Capsule())
                    .fixedSize()
                }
                ForEach(links) { link in
                    Button {
                        pane.openURL(link.url)
                    } label: {
                        HStack(spacing: 5) {
                            Text(link.title).lineLimit(1)
                            Image(systemName: Symbol.leaves.systemName).font(sizes.font(.caption2, weight: .bold))
                        }
                        .font(sizes.text.footnote.weight(.semibold))
                        .foregroundStyle(.inkSecond)
                        .padding(.horizontal, 11)
                        .padding(.vertical, 6)
                        .contentShape(Capsule())
                    }
                    .buttonStyle(.plain)
                    .glassEffect(.regular.interactive(), in: Capsule())
                    .fixedSize()
                    .accessibilityLabel(link.label)
                }
            }
        }
    }

    private func actionButton(_ action: RecordAction) -> some View {
        Button {
            perform(action)
        } label: {
            Label(action.title, systemImage: action.symbol)
                .font(sizes.text.footnote.weight(.semibold))
                .foregroundStyle(action.primary ? AnyShapeStyle(.onAction) : AnyShapeStyle(.ink))
                .lineLimit(1)
                .padding(.horizontal, 11)
                .padding(.vertical, 6)
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .background {
            if action.primary { Capsule().fill(.action) }
        }
        .glassEffect(action.primary ? .identity : .regular.interactive(), in: Capsule())
        .fixedSize()
    }

    private func perform(_ action: RecordAction) {
        switch action.kind {
        case let .backgroundRun(agent, agentName, title, subject, prompt, context):
            pane.send(
                .runAgent(
                    agent: agent, agentName: agentName, title: title, actionTitle: action.title, subject: subject, prompt: prompt, context: context))
        case let .askMoss(door):
            pane.chat?(door, nil)
        case let .command(command):
            pane.send(command)
        case let .link(url):
            pane.openURL(url)
        }
    }
}

/// Compact list of typed related records inside an expanded card (e.g., open
/// tasks with a meeting attendee, source PRs/threads, or sub-steps).
struct RelatedRecordsView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(\.colorScheme) private var scheme
    var heading: String = "Related records"
    var records: [RelatedRecord]

    var body: some View {
        if !records.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                Text(heading)
                    .font(sizes.font(.caption, weight: .semibold))
                    .foregroundStyle(.inkSecond)
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(Array(records.enumerated()), id: \.element.id) { index, item in
                        if index > 0 {
                            Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5).padding(.leading, 26)
                        }
                        relatedRow(item)
                    }
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 4)
                .background(
                    TodayLook.ink.color.opacity(scheme == .dark ? 0.08 : 0.045),
                    in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            }
        }
    }

    private func relatedRow(_ item: RelatedRecord) -> some View {
        let canTap = item.opens != nil || item.url != nil
        return Button {
            if let route = item.opens {
                pane.open(route)
            } else if let url = item.url {
                pane.openURL(url)
            }
        } label: {
            HStack(alignment: .center, spacing: 8) {
                Image(systemName: item.kind.symbol)
                    .font(sizes.font(.caption, weight: .semibold))
                    .foregroundStyle(.inkSecond)
                    .frame(width: 18)
                VStack(alignment: .leading, spacing: 1) {
                    Text(item.title)
                        .font(sizes.text.footnote.weight(.medium))
                        .foregroundStyle(.ink)
                        .lineLimit(2)
                        .multilineTextAlignment(.leading)
                    if let subtitle = item.subtitle, !subtitle.isEmpty {
                        Text(subtitle)
                            .font(sizes.font(.caption2))
                            .foregroundStyle(.inkSecond)
                            .lineLimit(1)
                    }
                }
                Spacer(minLength: 4)
                if item.opens != nil {
                    Image(systemName: "chevron.right").font(sizes.font(.caption2, weight: .semibold)).foregroundStyle(.inkQuiet)
                } else if item.url != nil {
                    Image(systemName: Symbol.leaves.systemName).font(sizes.font(.caption2, weight: .semibold)).foregroundStyle(.inkQuiet)
                }
            }
            .padding(.vertical, 7)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!canTap)
    }
}

/// Inline status & result card for background agent runs attached to a specific
/// record (meeting, task, or update). Mirrors OpenClaw/Muse execution cards.
struct InlineAgentRunsView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(\.colorScheme) private var scheme
    var runs: [AgentRunPresentation]

    var body: some View {
        if !runs.isEmpty {
            VStack(alignment: .leading, spacing: 8) {
                ForEach(runs) { run in
                    VStack(alignment: .leading, spacing: 8) {
                        Text(run.title).font(sizes.text.footnote.weight(.semibold))
                        runHeader(run)
                        if !run.text.isEmpty {
                            RecordMarkdownText(run.text)
                                .font(sizes.text.footnote)
                                .foregroundStyle(run.state == .failed ? AnyShapeStyle(.urgentWords) : AnyShapeStyle(.ink))
                                .lineLimit(run.isRunning ? 10 : 6)
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                        WrapLayout(spacing: 8) {
                            if let chat = run.chat, pane.chat != nil {
                                Button {
                                    pane.chat?(chat, nil)
                                } label: {
                                    Label("Open thread", systemImage: "bubble.left.and.sparkles")
                                        .font(sizes.font(.caption, weight: .semibold))
                                        .foregroundStyle(.ink)
                                        .padding(.horizontal, 10)
                                        .padding(.vertical, 5)
                                        .contentShape(Capsule())
                                }
                                .buttonStyle(.plain)
                                .glassEffect(.regular.interactive(), in: Capsule())
                            }
                            if let stop = run.stop {
                                IslandAction(button: stop)
                            }
                            if let close = run.close {
                                IslandAction(button: close)
                            }
                        }
                    }
                    .padding(10)
                    .background(
                        TodayLook.ink.color.opacity(scheme == .dark ? 0.10 : 0.05),
                        in: RoundedRectangle(cornerRadius: 10, style: .continuous)
                    )
                    .overlay(
                        RoundedRectangle(cornerRadius: 10, style: .continuous)
                            .strokeBorder(TodayLook.ink.color.opacity(run.isRunning ? 0.25 : 0.10), lineWidth: 0.75))
                }
            }
        }
    }

    private func runHeader(_ run: AgentRunPresentation) -> some View {
        HStack(spacing: 6) {
            if run.isRunning {
                ProgressView().controlSize(.mini)
            } else {
                Image(systemName: run.state == .failed ? "exclamationmark.triangle.fill" : "checkmark.circle.fill")
                    .font(sizes.font(.caption, weight: .semibold))
                    .foregroundStyle(run.state == .failed ? Color.urgentWords : Color.ink)
            }
            Text(run.agentName)
                .font(sizes.font(.caption, weight: .bold))
                .foregroundStyle(.ink)
            Text("· \(run.actionTitle)")
                .font(sizes.font(.caption))
                .foregroundStyle(.inkSecond)
                .lineLimit(1)
            Spacer(minLength: 4)
            Text(run.stoppedByOwner == true ? "Stopped" : statusWord(run.state))
                .font(sizes.font(.caption2, weight: .semibold))
                .foregroundStyle(run.state == .failed ? Color.urgentWords : Color.inkSecond)
        }
    }

    private func statusWord(_ state: AnswerCard.State) -> String {
        switch state {
        case .waiting: "Starting…"
        case .writing: "Running…"
        case .done: "Ready"
        case .failed: "Failed"
        }
    }
}
