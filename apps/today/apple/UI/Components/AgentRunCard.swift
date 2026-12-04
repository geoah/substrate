import SubstrateUI
import SwiftUI
import TodayCore

/// Run details sit beneath the source in Updates and on its original row.
struct InlineAgentRunsView: View {
    var runs: [AgentRunPresentation]

    var body: some View {
        if !runs.isEmpty {
            VStack(alignment: .leading, spacing: 8) {
                ForEach(runs) { AgentRunCard(run: $0) }
            }
        }
    }
}

private struct AgentRunCard: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(\.colorScheme) private var scheme
    var run: AgentRunPresentation

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {

            header
            if !run.text.isEmpty {
                RecordMarkdownText(run.text)
                    .font(sizes.text.footnote)
                    .foregroundStyle(run.state == .failed ? AnyShapeStyle(.urgentWords) : AnyShapeStyle(.ink))
                    .lineLimit(nil)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            WrapLayout(spacing: 8) {
                if let chat = run.chat, pane.chat != nil {
                    Button {
                        pane.chat?(chat, nil)
                    } label: {
                        Label("Open thread", systemImage: "bubble.left")
                    }
                    .buttonStyle(.today(.small))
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

    private var header: some View {
        HStack(spacing: 6) {
            if run.isRunning {
                ProgressView().controlSize(.mini)
            } else if run.stoppedByOwner == true {
                Image(systemName: "stop.circle").foregroundStyle(.inkSecond)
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
            Text(run.at, style: .time).font(sizes.font(.caption2)).foregroundStyle(.inkSecond)
            Text(run.statusLabel)
                .font(sizes.font(.caption2, weight: .semibold))
                .foregroundStyle(run.state == .failed ? Color.urgentWords : Color.inkSecond)
        }
    }

}
