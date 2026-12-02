import SubstrateUI
import SwiftUI
import TodayCore

/// The head of a thing in the day: its icon, its title, one line. On the
/// current item it is larger; the flag's stripe runs down its leading
/// edge.
struct RowHead: View {
    enum Size {
        /// A line of a list.
        case line
        /// A row opened in place.
        case open
        /// The current item.
        case lead
    }

    var icon: Icon
    var title: String
    /// What it is inside, said under the title: "In Triage the Vigil findings".
    var context: String? = nil
    var line: String?
    var stripe: Stripe = .none
    var size: Size = .line
    var struck = false
    /// The most lines the title runs to: two in a list, where a long name
    /// is cut. Nil draws all of it.
    var titleLimit: Int?
    /// The most lines the line under it runs to. Nil draws all of it.
    var lineLimit: Int?
    /// What the title's first line keeps room for at its end, unseen: the
    /// control that ends a closed row, which is laid over that room. The
    /// lines under the title run under it, the row's whole width.
    var end: AnyView?
    @Environment(\.sizes) private var sizes

    var body: some View {
        // The icon stands at the middle of the title's first line, on its baseline, whatever the title's size.
        HStack(alignment: .firstTextBaseline, spacing: sizes.lead) {
            FirstLineMark(width: iconBox, font: titleFont) {
                IconView(icon: icon, size: size == .lead ? .lead : .row)
            }
            // Where a control ends the first line, what stands under the title may run under it: a little more
            // room keeps the words clear of the control's lower edge.
            VStack(alignment: .leading, spacing: size == .lead ? 4 : end == nil ? sizes.row.textGap : sizes(3)) {
                HStack(alignment: .top, spacing: sizes.row.controlGap) {
                    Text(title)
                        .font(titleFont)
                        .foregroundStyle(struck ? AnyShapeStyle(.inkSecond) : AnyShapeStyle(.ink))
                        .strikethrough(struck)
                        .multilineTextAlignment(.leading)
                        .lineLimit(titleLimit)
                        .fixedSize(horizontal: false, vertical: true)
                        // The same words at another size are the same words growing, not one title over another.
                        .contentTransition(.interpolate)
                        .accessibilityAddTraits(size == .line ? [] : .isHeader)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    if let end { end.hidden().accessibilityHidden(true) }
                }
                if let context {
                    // In a list, where the title is cut, what it is inside is one line: the open row says all of it.
                    Text(context)
                        .font(sizes.text.footnote)
                        .foregroundStyle(.inkSecond)
                        .multilineTextAlignment(.leading)
                        .lineLimit(titleLimit == nil ? nil : 1)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let line {
                    Text(line)
                        .font(size == .line ? sizes.text.second : sizes.text.body)
                        .foregroundStyle(.inkSecond)
                        .multilineTextAlignment(.leading)
                        .lineLimit(lineLimit)
                        .fixedSize(horizontal: false, vertical: true)
                        // An open row is narrower: its line breaks elsewhere, at once, and no word is seen crossing another.
                        .contentTransition(.identity)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .stripe(stripe, inset: size == .lead ? 2 : 6, room: size == .lead ? 12 : 10)
        .padding(.leading, stripe.flag != nil && size == .lead ? -12 : 0)
        .accessibilityElement(children: .combine)
        .accessibilityValue(stripe.spoken)
    }

    private var titleFont: Font {
        switch size {
        case .line: sizes.text.rowTitle
        case .open: sizes.text.openTitle
        case .lead: sizes.text.leadTitle
        }
    }

    /// The width the icon is given: a kind's glyph is larger on the current item.
    private var iconBox: CGFloat {
        if case .glyph = icon, size == .lead { return MarkSize.lead.glyphBox(sizes) }
        return sizes.leadBox
    }
}

extension Stripe {
    /// A flag is drawn in colour alone, so VoiceOver is told its word.
    var spoken: String {
        guard let flag else { return "" }
        return suggested ? "\(flag.word) flag, suggested" : "\(flag.word) flag"
    }
}

/// One row of the day. Closed it is a line of a list, two lines of words
/// and what ends it; opened in place, or as what cannot wait, it is a card
/// with its body under its head. It is one view in both: the head stays
/// where it is and grows, the body comes in under it, and the surface
/// changes from the list's to a card's (`PanelSurface`), so a row is seen
/// to open and to close.
struct RowView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.words) private var words
    var row: Row
    /// Where it stands among the closed rows around it.
    var joins = Joins()

    @Environment(PaneViewState.self) private var state
    @Environment(\.pane) private var pane
    @Environment(\.selectedRow) private var selectedRow

    private var openID: String { "row:" + row.id }

    var isCard: Bool { row.trailing != .waits && (row.state == .now || state.isOpen(openID)) }

    private var lead: Bool { row.state == .now }

    /// Crossed out: finished today, or finished a moment ago and not yet
    /// written (`Finishing`), which a tap on its tick still takes back.
    private var struck: Bool { row.state == .done || state.phase(row.id) == .settled }

    /// A thing of Next is two lines: its name, cut at two lines of its own
    /// where it is long, and why it is there on one. What another row says
    /// under its name (a routine, the plan, the wrap) is said in full: it
    /// is a sentence, and a sentence is not cut.
    private var lineLimit: Int? {
        if isCard { return nil }
        switch row.body {
        case .task, .heard: return 1
        default: return nil
        }
    }

    /// A row with no flag keeps the stripe's room while it is a line, so
    /// every row's icon stands on one line down the list.
    private var insets: EdgeInsets {
        if isCard { return EdgeInsets(top: sizes.inset, leading: sizes.inset, bottom: sizes.inset, trailing: sizes.inset) }
        return EdgeInsets(
            top: sizes.gap, leading: row.stripe.flag == nil ? sizes.row.leading : 10, bottom: sizes.gap,
            trailing: sizes.row.trailing)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            // A closed row is its head and what ends it, and no more: its project, its people and its steps are
            // in its card, which a tap opens. What ends it lies over the room its title's first line keeps, so
            // the line under the title has the row's whole width.
            HStack(alignment: .top, spacing: isCard ? sizes.row.controlGap : 0) {
                head
                if isCard, !lead {
                    IconButton(Symbol.closes, label: words.close, small: true) { state.toggle(openID) }.transition(.face)
                }
            }
            .overlay(alignment: .topTrailing) {
                if !isCard { ending(seen: true).transition(.face) }
            }
            if isCard { RowBodyView(row: row).transition(.unfold) }
        }
        .padding(insets)
        // A closed line shorter than the least height stands in the middle of it.
        .frame(minHeight: isCard ? nil : sizes.row.minimumHeight)
        .rowLine(!isCard && joins.above)
        .panel(isCard ? .card(urgent: isUrgent) : .line(joins))
    }

    // MARK: Its head

    /// The same head closed and open. Closed it is a button over the whole
    /// line, which opens the row; open it is the card's title and does
    /// nothing.
    private var head: some View {
        Button {
            guard !isCard, !waits else { return }
            // A row that opens a page opens it; every other opens in place.
            if case let .page(route) = row.trailing { pane.open(route) } else { state.toggle(openID) }
        } label: {
            HStack(alignment: .top, spacing: sizes.row.controlGap) {
                RowHead(
                    icon: .glyph(row.glyph), title: row.title, context: row.context, line: isCard && isUrgent ? nil : row.line,
                    stripe: row.stripe, size: isCard ? (lead ? .lead : .open) : .line, struck: struck, titleLimit: isCard ? nil : 2,
                    lineLimit: lineLimit, end: isCard ? nil : AnyView(ending(seen: false))
                )
                .frame(maxWidth: .infinity, alignment: .leading)
                // The chevron is part of what it opens: a tap on it opens the row as a tap on its words does. It
                // stands at the middle of the title's first line, and ends where a tick's box does on another row.
                if !isCard, let turn = chevronTurn {
                    FirstLineMark(width: sizes.row.chevron) { RowChevron(turn: turn) }
                        .padding(.trailing, sizes.row.chevronInset)
                        .transition(.face)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .allowsHitTesting(!isCard && !waits)
        .accessibilityRemoveTraits(isCard || waits ? .isButton : [])
        .accessibilityHint(isCard || waits ? "" : (opensPage ? "Opens its page" : "Opens in place"))
        .accessibilityValue(row.state == .done ? "Finished" : isSuggested ? "Suggested" : "")
        .accessibilityAddTraits(selectedRow == openID ? .isSelected : [])
    }

    /// What ends a closed row: its first step as a button, or its tick. It
    /// stands at the middle of the title's first line, as a chevron and a
    /// meeting's marks do, and its target is a whole 44 points around it,
    /// into the row's own room above and below. The head draws it unseen
    /// to keep its room (`seen` false), and the row lays the real one over
    /// that room, beside the head's own button and not inside it.
    @ViewBuilder private func ending(seen: Bool) -> some View {
        if case let .tick(button) = row.trailing {
            Text(verbatim: "H")
                .font(sizes.text.rowTitle)
                .hidden()
                .frame(width: sizes.target)
                .overlay { if seen { PaneButton(button, small: true) } }
        } else if case let .step(step) = row.trailing {
            FirstLineControl { StepButton(step: step) { state.toggle(openID) } }
        }
    }

    /// The arrow a closed row ends with: down where it opens in place,
    /// right where it opens a page. A row that ends with a tick or with a
    /// button has none, and nor has one that waits to be read.
    private var chevronTurn: RowChevron.Turn? {
        switch row.trailing {
        case .tick, .step, .waits: nil
        case .page: .page
        case .opens: .closed
        }
    }

    /// Its records are not read yet: it is drawn as a line and opens nothing.
    private var waits: Bool { row.trailing == .waits }

    private var opensPage: Bool {
        if case .page = row.trailing { true } else { false }
    }

    private var isUrgent: Bool {
        if case .urgent = row.body { true } else { false }
    }

    /// What the assistant suggests: said to VoiceOver, which the mark and the hollow stripe say to the eye.
    private var isSuggested: Bool {
        if case .heard = row.body { true } else { false }
    }
}

/// What an open row holds under its head, by what the row is.
struct RowBodyView: View {
    var row: Row

    var body: some View {
        switch row.body {
        case let .routine(card): RoutineCardView(card: card, scope: row.id)
        case let .yesterday(card): YesterdayCardView(card: card)
        case let .heard(item): SuggestedItemView(item: item, first: true, headed: false)
        case let .plan(card): PageRowCardView(card: card)
        case let .urgent(card): UrgentCardView(card: card, line: row.line)
        case let .task(card): TaskCardView(card: card, chips: row.chips, scope: row.id)
        case let .wrap(card): WrapCardView(card: card)
        }
    }
}

/// A task as one line of a list on a page: a tap opens its page. A task
/// with steps says how many are done under its words, and their fold's
/// arrow ends its line. A step is one low line under its task, drawn in
/// one step a level: a small glyph, its title, and a line only where it is
/// dated or flagged; no hairline parts it from the next step.
struct TaskLineView: View {
    @Environment(\.sizes) private var sizes
    var line: TaskLine
    var first = true
    /// On a tinted box, where a pill's pale fill would not show.
    var onTint = false
    @Environment(\.pane) private var pane

    /// Where its words start: past the glyph, and the stripe's room.
    private var words: CGFloat { sizes.leadBox + sizes.lead + (line.stripe.flag == nil ? 0 : 10) }

    var body: some View {
        Indented(nesting: line.nesting) {
            HStack(alignment: .top, spacing: 0) {
                Button(action: open) {
                    if line.nesting.depth > 0 { step } else { task }
                }
                .buttonStyle(.plain)
                .disabled(line.opens == nil)
                .accessibilityHint(line.opens == nil ? "" : "Opens its page")
                if let fold = line.nesting.disclosure { FoldArrow(disclosure: fold) }
            }
        }
        .rowLine(!first && line.nesting.depth == 0)
    }

    private func open() {
        if let route = line.opens { pane.open(route) }
    }

    private var task: some View {
        VStack(alignment: .leading, spacing: 4) {
            RowHead(icon: .glyph(line.glyph), title: line.title, context: line.context, line: line.line, stripe: line.stripe)
            if let fold = line.nesting.disclosure { StepsCount(disclosure: fold).padding(.leading, words) }
            if let pill = line.pill {
                PillView(pill, onTint: onTint).padding(.leading, words)
            }
        }
        .padding(.leading, 10)
        .padding(.trailing, line.nesting.disclosure == nil ? 10 : 0)
        .padding(.vertical, sizes.gap)
        .frame(maxWidth: .infinity, minHeight: sizes.target, alignment: .topLeading)
        .contentShape(Rectangle())
    }

    private var step: some View {
        HStack(alignment: .firstTextBaseline, spacing: sizes(8)) {
            FirstLineMark(width: sizes.smallMark, font: sizes.text.bodyStrong) { IconView(icon: .glyph(line.glyph), size: .chip) }
            VStack(alignment: .leading, spacing: 1) {
                Text(line.title)
                    .font(sizes.text.bodyStrong)
                    .foregroundStyle(line.glyph == .done ? AnyShapeStyle(.inkSecond) : AnyShapeStyle(.ink))
                    .multilineTextAlignment(.leading)
                    .fixedSize(horizontal: false, vertical: true)
                if let text = line.line {
                    Text(text).font(sizes.text.footnote).foregroundStyle(.inkSecond).fixedSize(horizontal: false, vertical: true)
                }
                if let fold = line.nesting.disclosure { StepsCount(disclosure: fold) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.leading, 10)
        .padding(.trailing, line.nesting.disclosure == nil ? 10 : 0)
        .padding(.vertical, sizes(7))
        // A step is a whole target tall.
        .frame(minHeight: sizes.target)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}

/// A list of rows on a card or a page: a quiet bed with a hairline between
/// its rows.
struct RowList<Content: View>: View {
    @ViewBuilder var content: () -> Content
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        VStack(spacing: 0, content: content)
            .background(
                TodayLook.ink.color.opacity(scheme == .dark ? 0.10 : 0.045),
                in: RoundedRectangle(cornerRadius: 18, style: .continuous))
    }
}
