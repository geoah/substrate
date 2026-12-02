import SubstrateUI
import SwiftUI
import TodayCore

/// Tasks as a list of rows that open their pages, each task's steps under
/// it: what a folded one holds is not drawn.
struct TaskLines: View {
    var lines: [TaskLine]

    @Environment(PaneViewState.self) private var state

    var body: some View {
        RowList {
            let shown = lines.shown(folded: state.folded)
            // One grid down the list: where any task has a flag, every line keeps the stripe's room.
            let flagged = lines.contains { $0.stripe.flag != nil }
            ForEach(Array(shown.enumerated()), id: \.element.id) { index, line in
                TaskLineView(line: line, first: index == 0, gutter: flagged).transition(.unfold)
            }
        }
    }
}

/// The head of a line of a list: the icon of what it is at the middle of
/// its title's first line, the title, and one line under it. In a list a
/// long title is two lines at most, and so is the line under it: the
/// thing's own page shows all of both. The line's flag is its row's to
/// draw, down its whole height.
struct ListHead: View {
    var icon: Icon
    var title: String
    /// What it is inside, said under the title: "In Triage the Vigil findings".
    var context: String?
    var line: String?
    var struck = false
    @Environment(\.sizes) private var sizes

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: sizes.lead) {
            FirstLineMark(width: sizes.leadBox) { IconView(icon: icon, size: .row) }
            VStack(alignment: .leading, spacing: sizes.row.textGap) {
                Text(title)
                    .font(sizes.text.rowTitle)
                    .foregroundStyle(struck ? AnyShapeStyle(.inkSecond) : AnyShapeStyle(.ink))
                    .strikethrough(struck)
                    .multilineTextAlignment(.leading)
                    .lineLimit(2)
                    .fixedSize(horizontal: false, vertical: true)
                if let context {
                    Text(context).font(sizes.text.footnote).foregroundStyle(.inkSecond).multilineTextAlignment(.leading).lineLimit(2)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let line {
                    Text(line).font(sizes.text.second).foregroundStyle(.inkSecond).multilineTextAlignment(.leading).lineLimit(2)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .accessibilityElement(children: .combine)
    }
}

/// A task as one line of a list on a page: a tap on its words opens its
/// page, and its tick ends its line, at the middle of the title's first
/// line, as a row of the day's does. A task with steps says how many are
/// done under its words, with their fold's arrow under its tick. A step is
/// one low line under its task's words, one step in for each level: its
/// title, a line only where it is dated or flagged, and its own tick in
/// the same column. No hairline parts it from the next step. A line that
/// only names a task (what a suggestion repeats, what a meeting holds) has
/// no tick.
struct TaskLineView: View {
    @Environment(\.sizes) private var sizes
    var line: TaskLine
    var first = true
    /// On a tinted box, where a pill's pale fill would not show.
    var onTint = false
    /// Its list holds a task with a flag: every line then keeps the
    /// stripe's room, so the glyphs stand on one line down the list and a
    /// step's words under its task's.
    var gutter = false
    @Environment(\.pane) private var pane
    /// Absent where a line is drawn outside the day's screen.
    @Environment(PaneViewState.self) private var state: PaneViewState?

    /// From the list's edge to the icon's box, and to what ends the line.
    private var leading: CGFloat { sizes(10) }

    /// The stripe's room, kept by a line with no flag where the list has one.
    private var room: CGFloat { gutter || line.stripe.flag != nil ? Self.stripeRoom : 0 }

    private static let stripeRoom: CGFloat = 10

    /// Where its words start: past the stripe's room and the glyph.
    private var words: CGFloat { room + sizes.leadBox + sizes.lead }

    /// Crossed out: done, or finished a moment ago and not yet written.
    private var struck: Bool { line.done || line.glyph == .done || state?.phase("task:" + line.id) == .settled }

    private var isStep: Bool { line.nesting.depth > 0 }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .top, spacing: 0) {
                Button(action: open) {
                    if isStep { step } else { task }
                }
                .buttonStyle(.plain)
                .disabled(line.opens == nil)
                .accessibilityHint(line.opens == nil ? "" : "Opens its page")
                // A step's own steps fold from its line; a task's fold from the line under its words.
                if isStep, let fold = line.nesting.disclosure { column(sizes.text.bodyStrong, pad: sizes.stepPad) { FoldArrow(disclosure: fold) } }
                if let tick = line.tick {
                    if isStep {
                        column(sizes.text.bodyStrong, pad: sizes.stepPad) { PaneButton(tick, small: true).environment(\.tickSide, sizes.smallMark) }
                    } else {
                        column(sizes.text.rowTitle, pad: sizes.gap) { PaneButton(tick, small: true) }
                    }
                }
            }
            if !isStep, let fold = line.nesting.disclosure {
                // How many steps are done, and their fold's arrow under the task's tick.
                HStack(alignment: .center, spacing: 0) {
                    StepsCount(disclosure: fold).padding(.leading, leading + words)
                    Spacer(minLength: 0)
                    FoldArrow(disclosure: fold)
                }
                .padding(.top, -sizes.gap)
            }
        }
        .padding(.trailing, line.tick == nil && line.nesting.disclosure == nil ? leading : sizes(2))
        .rowLine(!first && !isStep)
    }

    private func open() {
        if let route = line.opens { pane.open(route) }
    }

    /// A column a whole target wide, with a control at the middle of the
    /// first line of the words beside it.
    private func column(_ font: Font, pad: CGFloat, @ViewBuilder _ control: () -> some View) -> some View {
        Text(verbatim: "H")
            .font(font)
            .hidden()
            .frame(width: sizes.target)
            .padding(.vertical, pad)
            .overlay { control() }
    }

    private var task: some View {
        VStack(alignment: .leading, spacing: 4) {
            ListHead(icon: .glyph(line.glyph), title: line.title, context: line.context, line: line.line, struck: struck)
                .accessibilityValue(line.stripe.spoken)
            if let pill = line.pill {
                PillView(pill, onTint: onTint).padding(.leading, sizes.leadBox + sizes.lead)
            }
        }
        .padding(.vertical, sizes.gap)
        .frame(maxWidth: .infinity, minHeight: sizes.target, alignment: .topLeading)
        // The flag's stripe runs the height of the line, so the task of one line has a stripe and not a dot;
        // a line with no flag keeps the stripe's room where its list has one.
        .stripe(line.stripe, inset: 8, room: Self.stripeRoom)
        .padding(.leading, leading + (line.stripe.flag == nil ? room : 0))
        .contentShape(Rectangle())
    }

    /// A step's words stand under its task's, one step in for each level past the first.
    private var step: some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(line.title)
                .font(sizes.text.bodyStrong)
                .foregroundStyle(struck ? AnyShapeStyle(.inkSecond) : AnyShapeStyle(.ink))
                .strikethrough(struck)
                .multilineTextAlignment(.leading)
                .lineLimit(2)
                .fixedSize(horizontal: false, vertical: true)
            if let text = line.line {
                Text(text).font(sizes.text.footnote).foregroundStyle(.inkSecond).fixedSize(horizontal: false, vertical: true)
            }
            if let fold = line.nesting.disclosure { StepsCount(disclosure: fold) }
        }
        .padding(.leading, leading + words + CGFloat(line.nesting.indent - 1) * sizes.nestStep)
        // A step of one line is a whole target tall, and its tick's column with it.
        .padding(.vertical, sizes.stepPad)
        .frame(maxWidth: .infinity, alignment: .topLeading)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}
