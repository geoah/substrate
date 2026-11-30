import SubstrateUI
import SwiftUI
import TodayCore

/// The strip on top of the day: the owner's standing priorities, the
/// projects flagged, in flag order, in two columns. It changes only when
/// the owner changes it; what the assistant suggests is said on the entry
/// and takes effect only when chosen.
struct StripView: View {
    @Environment(\.sizes) private var sizes
    var strip: StripPresentation

    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            if typeSize.isAccessibilitySize {
                tallHeader
            } else {
                ViewThatFits(in: .horizontal) {
                    header(date: strip.date, stacked: false)
                    header(date: strip.dateShort, stacked: false)
                    header(date: strip.date, stacked: true)
                    tallHeader
                }
            }
            if let empty = strip.empty {
                NoteText(empty).padding(.horizontal, 8).padding(.bottom, 8)
            } else {
                LazyVGrid(columns: columns, alignment: .leading, spacing: 0) {
                    ForEach(strip.entries) { StripEntryView(entry: $0) }
                }
            }
        }
        .padding(.horizontal, 6)
        .padding(.top, 4)
        .padding(.bottom, 6)
        .glass(in: RoundedRectangle(cornerRadius: sizes.listRadius, style: .continuous))
    }

    /// Two columns on a phone; one when the text is set very large, so a
    /// project's name still has room.
    private var columns: [GridItem] {
        let column = GridItem(.flexible(), spacing: 2, alignment: .topLeading)
        return typeSize.isAccessibilitySize ? [column] : [column, column]
    }

    /// The header where the text is set very large, or nothing else fits:
    /// the title and the date, each on its own line and free to wrap, and
    /// the two buttons under them.
    private var tallHeader: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(strip.title).font(sizes.font(.headline, weight: .bold)).foregroundStyle(.ink)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityAddTraits(.isHeader)
            Text(strip.date).font(sizes.font(.footnote, weight: .medium)).foregroundStyle(.inkSecond)
                .fixedSize(horizontal: false, vertical: true)
            HStack(spacing: 6) {
                PaneButton(strip.allProjects, small: true)
                PaneButton(strip.edit, small: true)
                Spacer(minLength: 0)
            }
        }
        .padding(.leading, 8)
        .padding(.top, 6)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// The title and the date, then the strip's two buttons. Where the
    /// date does not fit beside the title it goes under it.
    private func header(date: String, stacked: Bool) -> some View {
        HStack(alignment: .center, spacing: 6) {
            let title = Text(strip.title).font(sizes.font(.headline, weight: .bold)).foregroundStyle(.ink).lineLimit(1)
                .accessibilityAddTraits(.isHeader)
            let day = Text(date).font(sizes.font(.footnote, weight: .medium)).foregroundStyle(.inkSecond).lineLimit(1)
            Group {
                if stacked {
                    VStack(alignment: .leading, spacing: 0) {
                        title
                        day
                    }
                } else {
                    HStack(alignment: .firstTextBaseline, spacing: 7) {
                        title
                        day
                    }
                }
            }
            .padding(.leading, 8)
            .fixedSize()
            Spacer(minLength: 2)
            PaneButton(strip.allProjects, small: true).fixedSize()
            PaneButton(strip.edit, small: true)
        }
        .frame(minHeight: sizes.target)
    }
}

/// One priority: its stripe, its tile, its name, and under the name how
/// today stands on it, or what the assistant suggests in its hue. It opens
/// the project's page.
struct StripEntryView: View {
    @Environment(\.sizes) private var sizes
    var entry: StripEntry
    @Environment(\.pane) private var pane

    var body: some View {
        Button {
            pane.open(entry.opens)
        } label: {
            HStack(alignment: .center, spacing: 7) {
                TileView(tile: entry.tile, size: .row)
                VStack(alignment: .leading, spacing: 1) {
                    Text(entry.name)
                        .font(sizes.text.stripEntry)
                        .foregroundStyle(.ink)
                        .lineLimit(2)
                        .multilineTextAlignment(.leading)
                    // The project it is inside, in full: it is what tells two of one name apart.
                    if let context = entry.context {
                        Text(context).font(sizes.text.stripSecond).foregroundStyle(.inkSecond).multilineTextAlignment(.leading)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    if let suggestion = entry.suggestion {
                        HStack(spacing: 2) {
                            if !entry.tile.suggested {
                                Image(systemName: Glyph.moss.systemName).font(.system(size: sizes(9), weight: .bold))
                            }
                            Text(suggestion).font(sizes.text.stripSecond).lineLimit(2).multilineTextAlignment(.leading)
                        }
                        .foregroundStyle(.mossWords)
                    } else if let line = entry.line {
                        // Two lines, as the name has: at a large text size "Nothing for today" does not fit a column on one.
                        Text(line).font(sizes.text.stripSecond).foregroundStyle(.inkSecond).lineLimit(2).multilineTextAlignment(.leading)
                    }
                }
                Spacer(minLength: 0)
            }
            .padding(.leading, 6)
            .padding(.vertical, 3)
            .stripe(entry.stripe, inset: 6, room: 8)
            .padding(.leading, 2)
            .frame(maxWidth: .infinity, minHeight: sizes.target, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityHint("Opens it")
    }
}
