import SubstrateUI
import SwiftUI
import TodayCore

struct TaskClosureView: View {
    @Environment(\.sizes) private var sizes
    var proposal: TaskClosureProposal

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Label("Moss suggests closing this task", systemImage: "checkmark.circle").font(sizes.text.bodyStrong)
            if let reason = proposal.reason { RecordMarkdownText(reason).font(sizes.text.body).foregroundStyle(.ink) }
            WrapLayout(spacing: 8) {
                PaneButton(proposal.accept, small: true)
                PaneButton(proposal.reject, small: true)
            }
        }
        .padding(12)
        .islandCard()
    }
}

/// Actions can wrap independently of source links on narrow windows.
struct RecordActionBar: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    var actions: [RecordAction]
    var links: [SourceLink] = []
    var openPage: TodayRoute?

    var body: some View {
        if !actions.isEmpty || !links.isEmpty || openPage != nil {
            WrapLayout(spacing: sizes.betweenChips) {
                ForEach(actions) { action in
                    switch action.kind {
                    case let .command(command):
                        Button {
                            pane.send(command)
                        } label: {
                            Label(action.title, systemImage: action.symbol)
                        }
                        .buttonStyle(.today(.small))
                    case let .askMoss(door):
                        Button {
                            pane.chat?(door, nil)
                        } label: {
                            Label(action.title, systemImage: action.symbol)
                        }
                        .buttonStyle(.today(.small))
                        .disabled(pane.chat == nil)
                    }
                }
                if let openPage {
                    Button {
                        pane.open(openPage)
                    } label: {
                        ButtonWord(text: "Open page", opensPage: true)
                    }
                    .buttonStyle(.today(.small))
                }
                ForEach(links) { SourceLinkButton(link: $0) }
            }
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
