import SubstrateUI
import SwiftUI
import TodayCore

/// Tasks as a list of rows that open their pages, each task's steps under
/// it: what a folded one holds is not drawn. The list stands on the card it
/// is drawn on, parted by hairlines, with no surface of its own: a panel
/// inside a card is one more box to read. Its lines are on the grid of
/// every list on a card (`PaneSizes.CardList`).
struct TaskLines: View {
    var lines: [TaskLine]

    @Environment(PaneViewState.self) private var state

    var body: some View {
        VStack(spacing: 0) {
            let shown = lines.shown(folded: state.folded)
            ForEach(Array(shown.enumerated()), id: \.element.id) { index, line in
                TaskLineView(line: line, first: index == 0).transition(.unfold)
            }
        }
    }
}

/// The head of a line of a list on a card: the icon of what it is at the
/// middle of its title's first line, the title, and one line under it. In
/// a list a long title is two lines at most, and so is the line under it:
/// the thing's own page shows all of both. It is a row's own head
/// (`RowHead`) on the grid of a list on a card. The line's flag is its
/// row's to draw, down its whole height.
struct ListHead: View {
    var icon: Icon
    var title: String
    /// What it is inside, said under the title: "In Triage the Vigil findings".
    var context: String?
    var line: String?
    var struck = false
    @Environment(\.sizes) private var sizes

    var body: some View {
        RowHead(icon: icon, title: title, context: context, line: line, struck: struck, titleLimit: 2, lineLimit: 2, gap: sizes.list.gap)
    }
}

/// A task as one line of a list on a card. It is a task's row, as Next's
/// are (`TaskRowLine`): a tap on its words opens its page, and its tick
/// ends its line, at the middle of the title's first line. Its flag's
/// stripe is at the card's own edge and its words start where every
/// list's on a card do (`PaneSizes.CardList`). A task with steps says how
/// many are done under its words, with their fold's arrow under its tick.
/// A step is one low line under its task's words, one step in for each
/// level: its title, a line only where it is dated or flagged, and its own
/// tick in its task's column. No hairline parts it from the next step. A
/// line that only names a task (what a suggestion repeats, what a meeting
/// holds) has no tick.
struct TaskLineView: View {
    @Environment(\.sizes) private var sizes
    var line: TaskLine
    var first = true
    /// On a tinted box, where a pill's pale fill would not show.
    var onTint = false
    @Environment(\.pane) private var pane
    /// Absent where a line is drawn outside the day's screen.
    @Environment(PaneViewState.self) private var state: PaneViewState?

    /// Crossed out: done, or finished a moment ago and not yet written.
    private var struck: Bool { line.done || line.glyph == .done || state?.phase("task:" + line.id) == .settled }

    private var isStep: Bool { line.nesting.depth > 0 }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if isStep {
                HStack(alignment: .top, spacing: 0) {
                    Button(action: open) {
                        step
                    }
                    .buttonStyle(.plain)
                    .disabled(line.opens == nil)
                    .accessibilityHint(line.opens == nil ? "" : "Opens its page")
                    .rowActions(line.menu)
                    .heardFirst()
                    // A step's own steps fold from its line; a task's fold from the line under its words.
                    if let fold = line.nesting.disclosure { column(sizes.text.bodyStrong, pad: sizes.stepPad) { FoldArrow(disclosure: fold) } }
                    if let tick = line.tick {
                        // While a choice of the line's menu waits to be taken back, it waits here, in the tick's place.
                        let tick = state?.ticking(tick, menu: line.menu) ?? tick
                        column(sizes.text.bodyStrong, pad: sizes.stepPad) {
                            PaneButton(tick, small: true).environment(\.tickSide, sizes.smallMark).heardLast()
                        }
                    }
                }
                // The step, then its tick, to a screen reader.
                .rowGroup()
                // A long press on an open step's line: the system's menu, with Done and Won't do.
                .rowMenu(line.menu)
            } else {
                TaskRowLine(
                    icon: .glyph(line.glyph), title: line.title, context: line.context, line: line.line, pill: line.pill, onTint: onTint,
                    stripe: line.stripe, done: line.done || line.glyph == .done, tick: line.tick, menu: line.menu,
                    action: line.opens.map { route in { pane.open(route) } })
            }
            if !isStep, let fold = line.nesting.disclosure {
                // How many steps are done, and their fold's arrow under the task's tick.
                HStack(alignment: .center, spacing: 0) {
                    StepsCount(disclosure: fold).padding(.leading, sizes.list.words)
                    Spacer(minLength: 0)
                    FoldArrow(disclosure: fold)
                }
                .padding(.top, -sizes.gap)
            }
        }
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
        .padding(.leading, sizes.list.words + CGFloat(line.nesting.indent - 1) * sizes.nestStep)
        // A step of one line is a whole target tall, and its tick's column with it.
        .padding(.vertical, sizes.stepPad)
        .frame(maxWidth: .infinity, alignment: .topLeading)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}
