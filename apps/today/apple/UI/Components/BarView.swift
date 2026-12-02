import SubstrateUI
import SwiftUI
import TodayCore

/// The bar on top of the day: the date, "Projects", and Settings where the
/// system gives the app no menu for it (an iPhone, an iPad). It stands on
/// the ground itself, with no surface of its own. The date is the day's
/// title: where the long one does not fit beside the buttons it is said
/// short, and at the largest text sizes it has a line to itself.
struct BarView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.words) private var words
    @Environment(\.dynamicTypeSize) private var typeSize
    var bar: BarPresentation
    /// Opens Settings; nil where the system has a menu for it.
    var openSettings: (() -> Void)?

    var body: some View {
        Group {
            if typeSize.isAccessibilitySize {
                VStack(alignment: .leading, spacing: 4) {
                    date(bar.date, wraps: true)
                    buttons
                }
            } else {
                HStack(alignment: .center, spacing: 0) {
                    ViewThatFits(in: .horizontal) {
                        date(bar.date)
                        date(bar.dateShort)
                    }
                    Spacer(minLength: 6)
                    buttons
                }
            }
        }
        // The date starts where the words of a section's label do, and what ends the bar ends where a row's
        // tick does: one edge on each side, all the way down the day.
        .padding(.leading, sizes.row.leading)
        .padding(.trailing, sizes.row.trailing + (sizes.target - sizes.tick) / 2 - (openSettings == nil ? 0 : (sizes.target - Self.circle) / 2))
        .frame(minHeight: sizes.target)
    }

    /// A small icon button's circle, inside its target.
    static let circle: CGFloat = 32

    private func date(_ text: String, wraps: Bool = false) -> some View {
        Text(text)
            .font(sizes.font(.title3, weight: .bold))
            .foregroundStyle(.ink)
            .lineLimit(wraps ? nil : 1)
            .fixedSize(horizontal: !wraps, vertical: true)
            .accessibilityAddTraits(.isHeader)
    }

    private var buttons: some View {
        HStack(spacing: 2) {
            PaneButton(bar.projects, small: true).fixedSize()
            if let openSettings {
                IconButton(Symbol.settings, label: words.settings, small: true, action: openSettings)
            }
        }
    }
}

/// The owner's priorities: one line a flagged project, under a head whose
/// edit button opens the page where they are set. Where the day folds some
/// away, the card's last line says how many ("3 more projects") and opens in place
/// to them, with the arrow of what opens in place. It changes only when
/// the owner changes it: what the assistant suggests is said on the line
/// in its hue, and takes effect only when chosen.
struct PrioritiesView: View {
    @Environment(\.sizes) private var sizes
    var priorities: PrioritiesPresentation

    @Environment(PaneViewState.self) private var state

    /// What keeps the rest open or closed.
    static let moreID = "priorities:more"

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .center, spacing: 6) {
                SectionLabel(priorities.title)
                // Its circle is as tall as the head: its target reaches into the surface's own room around it.
                PaneButton(priorities.edit, small: true).frame(width: sizes.target, height: sizes(30))
            }
            .padding(.leading, sizes.row.leading)
            // Its circle ends where a line's last word does.
            .padding(.trailing, sizes.row.trailing + (sizes.target - sizes.tick) / 2 - (sizes.target - BarView.circle) / 2)
            if let empty = priorities.empty {
                NoteText(empty).padding(.horizontal, sizes.row.leading).padding(.bottom, 8)
            } else {
                ForEach(priorities.lines) { PriorityLineView(line: $0) }
                if let more = priorities.more {
                    let open = state.isOpen(Self.moreID)
                    fold(more, open: open)
                    if open {
                        // One view that arrives (a transition on several views at once lays them out as its own).
                        VStack(alignment: .leading, spacing: 0) {
                            ForEach(priorities.rest) { PriorityLineView(line: $0) }
                        }
                        .transition(.unfold)
                    }
                }
            }
        }
        .padding(.top, 4)
        .padding(.bottom, 6)
        .glass(in: RoundedRectangle(cornerRadius: sizes.listRadius, style: .continuous))
    }

    /// The line that stands for the priorities not drawn: its words start
    /// where a project's name does, and its arrow ends where a row's does.
    private func fold(_ more: String, open: Bool) -> some View {
        Button {
            state.toggle(Self.moreID)
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: sizes.row.controlGap) {
                Text(more)
                    .font(sizes.text.bodyStrong)
                    .foregroundStyle(.inkSecond)
                    .contentTransition(.numericText())
                    .frame(maxWidth: .infinity, alignment: .leading)
                FirstLineMark(width: sizes.row.chevron, font: sizes.text.bodyStrong) { RowChevron(turn: open ? .open : .closed) }
                    .padding(.trailing, sizes.row.chevronInset)
            }
            .padding(.leading, sizes.row.leading + sizes.leadBox + sizes.lead)
            .padding(.trailing, sizes.row.trailing)
            .frame(minHeight: sizes(36))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityHint(open ? "Hides them" : "Shows them in place")
    }
}

/// One priority as one line, on the grid every line of the day stands on:
/// its stripe, its tile in the box a row's glyph has, its name, and at its
/// end what is open on it: "9 open", or "needs you" in ink where a thing
/// of Next is on it. It opens the project's page.
struct PriorityLineView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.dynamicTypeSize) private var typeSize
    var line: PriorityLine
    @Environment(\.pane) private var pane

    private var font: Font { sizes.text.bodyStrong }

    var body: some View {
        Button {
            pane.open(line.opens)
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: 0) {
                FirstLineMark(width: sizes.leadBox, font: font) { TileView(tile: line.tile, size: .row) }
                    .padding(.trailing, sizes.lead)
                name.frame(maxWidth: .infinity, alignment: .leading)
                standing.padding(.leading, 8)
            }
            .stripe(line.stripe, inset: 5, room: 10)
            .padding(.leading, 10)
            // What ends it ends where a tick's box does on a row of the day.
            .padding(.trailing, sizes.row.trailing + (sizes.target - sizes.tick) / 2)
            .frame(minHeight: sizes(36))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityValue(line.stripe.spoken)
        .accessibilityHint("Opens it")
    }

    /// The name, and after it the project it is inside, which tells two of
    /// one name apart. One line where it fits, as it does on every phone
    /// but the narrowest; a second where it does not, and never cut short
    /// of that.
    private var name: some View {
        let inside = line.context.map { Text("  " + $0).font(sizes.text.footnote).foregroundStyle(.inkSecond) } ?? Text(verbatim: "")
        return Text("\(Text(line.name).font(font).foregroundStyle(.ink))\(inside)")
            .lineLimit(typeSize.isAccessibilitySize ? 3 : 2)
            .multilineTextAlignment(.leading)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.vertical, 2)
    }

    @ViewBuilder private var standing: some View {
        if let suggestion = line.suggestion {
            HStack(spacing: 3) {
                // A project the assistant would add is marked by its outlined tile already.
                if !line.tile.suggested {
                    Image(systemName: Glyph.moss.systemName).font(sizes.font(.caption2, weight: .bold)).accessibilityHidden(true)
                }
                Text(suggestion).font(sizes.text.footnote.weight(.medium)).lineLimit(1)
            }
            .foregroundStyle(.mossWords)
            .fixedSize()
        } else if let standing = line.standing {
            Text(standing)
                .font(sizes.text.footnote.weight(line.needsYou ? .semibold : .regular))
                .foregroundStyle(line.needsYou ? AnyShapeStyle(.ink) : AnyShapeStyle(.inkSecond))
                .lineLimit(1)
                .fixedSize()
        }
    }
}
