import SubstrateCore
import SubstrateUI
import SwiftUI
import TodayCore

/// Automation playbooks management sheet (`mneme.rxtx.dev/assistant/playbook`), opened from the top bar, Settings, or ⌘K.
struct IslandPlaybooksSheet: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(\.colorScheme) private var scheme

    var app: TodayPresentation

    private var playbooks: [Playbook] { app.island.playbooks }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 8) {
                Text(playbooks.isEmpty ? "No playbooks configured yet." : "\(playbooks.count) playbook\(playbooks.count == 1 ? "" : "s")")
                    .font(sizes.text.footnote)
                    .foregroundStyle(.inkSecond)
                Spacer(minLength: 4)
                Button {
                    openMossDraft(
                        title: "New automation playbook",
                        about: [],
                        prompt:
                            "Help me create a new mneme.rxtx.dev/assistant/playbook automation. Ask me what trigger (calendar, record, or schedule), autonomy (prepare, propose, or auto), tools, and instructions to use."
                    )
                } label: {
                    HStack(spacing: 5) {
                        Image(systemName: "plus")
                            .font(sizes.font(.caption2, weight: .bold))
                        Text("New automation")
                            .font(sizes.font(.caption, weight: .semibold))
                    }
                    .foregroundStyle(Color.onAction)
                    .padding(.horizontal, 10)
                    .padding(.vertical, 6)
                    .background(Color.action, in: Capsule())
                }
                .buttonStyle(.plain)
            }

            if playbooks.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    Text(
                        "Playbooks let Moss automatically prepare briefings, interview scorecards, draft replies, and follow-up actions ahead of calendar events or record updates."
                    )
                    .font(sizes.text.footnote)
                    .foregroundStyle(.inkSecond)
                    .fixedSize(horizontal: false, vertical: true)
                }
                .padding(14)
                .frame(maxWidth: .infinity, alignment: .leading)
                .islandCard()
            } else {
                ForEach(playbooks) { playbook in
                    PlaybookCardView(playbook: playbook) {
                        openMossDraft(
                            title: playbook.title,
                            about: [playbook.path],
                            prompt: "Edit automation playbook \"\(playbook.title)\" (\(playbook.path)). Current instructions:\n\n\(playbook.instructions)"
                        )
                    }
                }
            }
        }
    }

    private func openMossDraft(title: String, about: [String], prompt: String) {
        let baseDoor = app.pane.composer.chat
        let door = ChatDoor(
            scope: "playbooks:\(UUID().uuidString.lowercased())",
            agent: baseDoor?.agent ?? TodayKinds.assistant,
            thread: nil,
            name: title,
            sends: true,
            about: about
        )
        pane.openChatDraft(door, prompt: prompt)
    }
}

private struct PlaybookCardView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(\.colorScheme) private var scheme

    var playbook: Playbook
    var onEditWithMoss: () -> Void

    @State private var instructionsExpanded = false

    private var autonomyTone: InlineBadge.Tone {
        switch playbook.autonomy {
        case .prepare: .neutral
        case .propose: .warning
        case .auto: .ok
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .center, spacing: 8) {
                IslandTypeBadge(
                    symbol: "wand.and.stars",
                    tone: playbook.enabled ? .moss : .neutral
                )

                VStack(alignment: .leading, spacing: 2) {
                    Text(playbook.title)
                        .font(sizes.text.rowTitle)
                        .foregroundStyle(playbook.enabled ? .ink : .inkSecond)
                        .lineLimit(2)
                    HStack(spacing: 5) {
                        IslandInlinePillView(text: playbook.autonomy.label, tone: autonomyTone)
                        IslandInlinePillView(text: playbook.triggerKind.label, tone: .neutral)
                        IslandInlinePillView(text: playbook.attachesTo.rawValue.capitalized, tone: .neutral)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)

                Toggle(
                    playbook.title,
                    isOn: Binding(
                        get: { playbook.enabled },
                        set: { enabled in
                            pane.send(.togglePlaybook(id: playbook.id, version: playbook.version, enabled: enabled))
                        }
                    )
                )
                .labelsHidden()
                .toggleStyle(.switch)
                .controlSize(.small)
            }

            if let matcher = playbook.matcherSummary, !matcher.isEmpty {
                Text(matcher)
                    .font(sizes.font(.caption))
                    .foregroundStyle(.inkSecond)
                    .lineLimit(2)
            }

            if !playbook.tools.isEmpty {
                WrapLayout(spacing: 5) {
                    ForEach(playbook.tools, id: \.self) { tool in
                        Text(tool)
                            .font(sizes.font(.caption2, weight: .medium))
                            .foregroundStyle(.inkSecond)
                            .padding(.horizontal, 7)
                            .padding(.vertical, 3)
                            .background(TodayLook.fillQuiet.color, in: Capsule())
                    }
                }
            }

            if let summary = playbook.lastRunSummary, !summary.isEmpty {
                let meta = [
                    playbook.runCount > 0 ? "\(playbook.runCount) run\(playbook.runCount == 1 ? "" : "s")" : nil,
                    playbook.lastRunAt?.formatted(date: .abbreviated, time: .shortened),
                ].compactMap { $0 }.joined(separator: " · ")
                VStack(alignment: .leading, spacing: 2) {
                    if !meta.isEmpty {
                        Text(meta)
                            .font(sizes.font(.caption2, weight: .semibold))
                            .foregroundStyle(.inkSecond)
                    }
                    Text(summary)
                        .font(sizes.font(.caption))
                        .foregroundStyle(.inkSecond)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }

            if !playbook.instructions.isEmpty {
                Button {
                    withAnimation(Island.motion) { instructionsExpanded.toggle() }
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: "chevron.right")
                            .font(.system(size: 9, weight: .bold))
                            .rotationEffect(.degrees(instructionsExpanded ? 90 : 0))
                        Text(instructionsExpanded ? "Hide instructions" : "Show instructions")
                            .font(sizes.font(.caption2, weight: .semibold))
                    }
                    .foregroundStyle(.inkSecond)
                }
                .buttonStyle(.plain)

                if instructionsExpanded {
                    RecordMarkdownText(playbook.instructions)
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

            HStack {
                Spacer()
                Button(action: onEditWithMoss) {
                    HStack(spacing: 4) {
                        Image(systemName: "sparkles")
                            .font(sizes.font(.caption2, weight: .semibold))
                        Text("Edit with Moss")
                            .font(sizes.font(.caption2, weight: .semibold))
                    }
                    .foregroundStyle(.mossWords)
                    .padding(.horizontal, 9)
                    .padding(.vertical, 5)
                    .background(TodayLook.mossFill.color.opacity(0.6), in: Capsule())
                }
                .buttonStyle(.plain)
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .islandCard()
    }
}
