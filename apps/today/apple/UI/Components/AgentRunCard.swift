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

struct AgentRunCard: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(\.colorScheme) private var scheme
    var run: AgentRunPresentation
    @State private var showSteps = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {

            header
            if !run.steps.isEmpty { lineage }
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

    private var lineage: some View {
        VStack(alignment: .leading, spacing: 6) {
            let current = run.isRunning ? run.steps.last(where: \.isRunning) : nil
            if let current, !showSteps || run.steps.count == 1 {
                stepRow(current)
            }
            if run.steps.count > 1 || current == nil {
                Button {
                    withAnimation(.snappy) { showSteps.toggle() }
                } label: {
                    HStack(spacing: 5) {
                        Image(systemName: "wrench.and.screwdriver")
                        Text(showSteps ? "Hide steps" : stepCount)
                        Image(systemName: showSteps ? "chevron.up" : "chevron.down")
                    }
                    .font(sizes.font(.caption, weight: .semibold))
                    .foregroundStyle(.inkSecond)
                }
                .buttonStyle(.plain)
                .accessibilityValue(showSteps ? "Expanded" : "Collapsed")
                if showSteps {
                    VStack(alignment: .leading, spacing: 8) {
                        ForEach(run.steps) { step in
                            stepRow(step)
                        }
                    }
                    .padding(.leading, 8)
                    .overlay(alignment: .leading) {
                        Rectangle().fill(TodayLook.line(scheme)).frame(width: 1)
                            .allowsHitTesting(false)
                    }
                }
            }
        }
    }

    private var stepCount: String {
        run.steps.count == 1 ? "1 step" : "\(run.steps.count) steps"
    }

    private func stepRow(_ step: AgentRunStep) -> some View {
        HStack(alignment: .top, spacing: 6) {
            stepStatus(step).frame(width: 16)
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Text(step.tool)
                        .font(sizes.font(.caption, weight: .semibold))
                        .foregroundStyle(.ink)
                    if let duration = step.duration {
                        Text(String(format: "%.1fs", duration))
                            .font(sizes.font(.caption2).monospacedDigit())
                            .foregroundStyle(.inkSecond)
                            .fixedSize()
                    }
                }
                if let args = step.argsSummary, !args.isEmpty {
                    Text(args)
                        .font(sizes.font(.caption2))
                        .foregroundStyle(.inkSecond)
                        .lineLimit(2)
                }
                if step.ok == false, let output = step.outputPreview, !output.isEmpty {
                    Text(output)
                        .font(sizes.font(.caption2))
                        .foregroundStyle(.urgentWords)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
    }

    @ViewBuilder private func stepStatus(_ step: AgentRunStep) -> some View {
        switch step.ok {
        case true?:
            Image(systemName: "checkmark.circle.fill")
                .foregroundStyle(.inkSecond)
                .accessibilityLabel("Succeeded")
        case false?:
            Image(systemName: "xmark.circle.fill")
                .foregroundStyle(.urgentWords)
                .accessibilityLabel("Failed")
        case nil:
            ProgressView().controlSize(.mini)
                .accessibilityLabel("Running")
        }
    }

}
