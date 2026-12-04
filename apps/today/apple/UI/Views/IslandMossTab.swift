import SubstrateUI
import SwiftUI
import TodayCore

struct IslandMossTab: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.islandOpenSettings) private var openSettings
    @Environment(\.islandAskMoss) private var askMoss

    var app: TodayPresentation

    private var moss: IslandMossPresentation { app.island.moss }

    private var statusSummary: String {
        let running = moss.runs.count(where: \.isRunning) + moss.sessions.count { $0.state == .running }
        let parts: [String?] = [
            moss.approvals.isEmpty ? nil : "\(moss.approvals.count) waiting",
            running == 0 ? nil : "\(running) running",
        ]
        let summary = parts.compactMap(\.self).joined(separator: ", ")
        return summary.isEmpty ? "Quiet" : summary
    }

    var body: some View {
        IslandHeader(title: "Moss", line: statusSummary) {
            HStack(spacing: 6) {
                if let askMoss {
                    Button(action: askMoss) { Label("Ask Moss", systemImage: "sparkles") }
                        .buttonStyle(.today(.small))
                }
                if let openSettings {
                    IconButton(.settings, label: "Settings", small: true, action: openSettings)
                }
            }
        }
        approvals
        runsAndSessions
        attentionRules
        memory
        instructions
    }

    private var approvals: some View {
        IslandSection(id: "moss:approvals", title: "Approvals", count: countLabel(moss.approvals.count)) {
            if moss.approvals.isEmpty {
                emptyCard("Nothing waiting for approval.")
            } else {
                ForEach(moss.approvals) { IslandApprovalCard(approval: $0) }
            }
        }
    }

    private var runsAndSessions: some View {
        IslandSection(id: "moss:runs", title: "Runs & sessions", count: countLabel(moss.runs.count + moss.sessions.count)) {
            if moss.runs.isEmpty && moss.sessions.isEmpty {
                emptyCard("No recent runs or sessions.")
            } else {
                ForEach(moss.runs) { AgentRunCard(run: $0) }
                ForEach(moss.sessions) { IslandSessionCard(session: $0) }
            }
        }
    }

    private var attentionRules: some View {
        IslandSection(
            id: "moss:rules", title: "Attention rules", count: countLabel(moss.rules.count), startsFolded: !moss.approvals.isEmpty
        ) {
            if moss.rules.isEmpty {
                emptyCard("No attention rules.")
            } else {
                IslandList(items: moss.rules) { rule in
                    preferenceRow(rule.text, active: rule.enabled, toggle: rule.toggle) {
                        PillView(Pill(.neutral, rule.scope))
                        if let match = rule.match, !match.isEmpty {
                            Text(match).font(sizes.text.footnote).foregroundStyle(.inkSecond)
                        }
                        PillView(Pill(.neutral, rule.effect))
                    }
                }
            }
        }
    }

    private var memory: some View {
        IslandSection(
            id: "moss:memory", title: "Memory", count: countLabel(moss.memories.count), startsFolded: !moss.approvals.isEmpty
        ) {
            if moss.memories.isEmpty {
                emptyCard("No memories.")
            } else {
                IslandList(items: moss.memories) { memory in
                    preferenceRow(memory.text, active: memory.active, toggle: memory.toggle) {
                        PillView(Pill(.neutral, memory.source))
                    }
                }
            }
        }
    }

    @ViewBuilder private var instructions: some View {
        let rows = app.moss.rows
        if !rows.isEmpty {
            IslandSection(
                id: "moss:instructions", title: "Standing instructions", count: "\(rows.count)", startsFolded: !moss.approvals.isEmpty
            ) {
                if let openSettings {
                    Button("Settings", action: openSettings).buttonStyle(.today(.small))
                }
            } content: {
                IslandList(items: rows) { instruction in
                    preferenceRow(instruction.text, active: instruction.on) {
                        PillView(Pill(.neutral, instruction.source))
                        if !instruction.on { PillView(Pill(.neutral, app.moss.off)) }
                    }
                }
            }
        }
    }

    private func preferenceRow<Metadata: View>(
        _ text: String, active: Bool, toggle: ButtonPresentation? = nil, @ViewBuilder metadata: () -> Metadata
    ) -> some View {
        HStack(alignment: .center, spacing: 8) {
            VStack(alignment: .leading, spacing: 4) {
                Text(text)
                    .font(sizes.text.body)
                    .foregroundStyle(active ? AnyShapeStyle(.ink) : AnyShapeStyle(.inkSecond))
                    .fixedSize(horizontal: false, vertical: true)
                WrapLayout(spacing: sizes.betweenChips) { metadata() }
            }
            .opacity(active ? 1 : 0.65)
            .frame(maxWidth: .infinity, alignment: .leading)
            if let toggle { IslandAction(button: toggle) }
        }
        .padding(12)
    }

    private func countLabel(_ count: Int) -> String? { count > 0 ? "\(count)" : nil }

    private func emptyCard(_ text: String) -> some View {
        Text(text).font(sizes.text.body).foregroundStyle(.inkSecond).padding(12).islandCard()
    }
}

/// The decision controls are shared by the compact Now card and the full approval in Moss.
struct IslandApprovalCard: View {
    @Environment(\.sizes) private var sizes
    var approval: ApprovalPresentation
    var compact = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if compact {
                Text(approval.title)
                    .font(sizes.text.bodyStrong)
                    .foregroundStyle(.ink)
                    .fixedSize(horizontal: false, vertical: true)
            } else {
                details
            }
            WrapLayout(spacing: sizes.betweenButtons) {
                PaneButton(affirmative, small: true)
                PaneButton(approval.no, small: true)
            }
        }
        .padding(12)
        .islandCard()
    }

    private var affirmative: ButtonPresentation {
        var button = approval.yes
        if compact, case .toolCall = approval { button.title = "Approve" }
        return button
    }

    @ViewBuilder private var details: some View {
        switch approval {
        case let .toolCall(_, _, tool, callable, agentName, arguments, writes, createdAt, _, _):
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text(agentName).font(sizes.text.bodyStrong).foregroundStyle(.ink)
                Spacer(minLength: 0)
                Text(createdAt, style: .relative).font(sizes.text.footnote).foregroundStyle(.inkSecond)
            }
            Text(tool)
                .font(sizes.font(.caption, weight: .bold).monospaced())
                .foregroundStyle(.ink)
                .padding(.horizontal, 8)
                .padding(.vertical, 4)
                .background(Color.inkQuiet.opacity(0.12), in: RoundedRectangle(cornerRadius: 6))
            if let callable, !callable.isEmpty, callable != tool {
                Text(callable).font(sizes.text.footnote).foregroundStyle(.inkSecond).textSelection(.enabled)
            }
            if let arguments, !arguments.isEmpty {
                Text(arguments)
                    .font(sizes.font(.caption).monospaced())
                    .foregroundStyle(.inkSecond)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
                    .padding(8)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Color.inkQuiet.opacity(0.10), in: RoundedRectangle(cornerRadius: 6))
            }
            if !writes.isEmpty {
                WrapLayout(spacing: sizes.betweenChips) {
                    ForEach(Array(writes.enumerated()), id: \.offset) { _, write in
                        PillView(Pill(.caution, write))
                    }
                }
            }
        case let .patch(_, _, _, targetTitle, summary, rationale, _, _, _):
            PillView(Pill(.suggested, summary))
            Text(targetTitle)
                .font(sizes.text.bodyStrong)
                .foregroundStyle(.ink)
                .fixedSize(horizontal: false, vertical: true)
            if let rationale, !rationale.isEmpty {
                RecordMarkdownText(rationale).font(sizes.text.footnote).foregroundStyle(.inkSecond)
            }
        }
    }
}

/// Sessions share the same context and Open action in Now and Moss.
struct IslandSessionCard: View {
    @Environment(\.pane) private var pane
    @Environment(\.sizes) private var sizes

    var session: AgentSession
    var needsAttention = false

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(session.name)
                .font(sizes.text.bodyStrong)
                .foregroundStyle(.ink)
                .fixedSize(horizontal: false, vertical: true)
            WrapLayout(spacing: sizes.betweenChips) {
                PillView(status)
                if let tool = session.tool { PillView(Pill(.neutral, tool)) }
                if let host = session.host { PillView(Pill(.neutral, host)) }
            }
            if let detail = session.question ?? session.lastLine {
                Text(detail).font(sizes.text.footnote).foregroundStyle(.inkSecond)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if let url = session.url {
                Button {
                    pane.openURL(url)
                } label: {
                    Label("Open", systemImage: "arrow.up.right")
                }
                .buttonStyle(.today(.small))
                .accessibilityLabel("Open \(session.name)")
            }
        }
        .padding(12)
        .islandCard()
    }

    private var status: Pill {
        if needsAttention, session.state != .waiting {
            return Pill(session.state == .failed ? .urgent : .caution, "Needs review")
        }
        return switch session.state {
        case .waiting: Pill(.caution, "Waiting")
        case .running: Pill(.neutral, "Running")
        case .failed: Pill(.urgent, "Failed")
        case .finished: Pill(.neutral, "Finished")
        }
    }
}
