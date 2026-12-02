import SubstrateUI
import SwiftUI
import TodayCore

// What ends a row of Next, and the lines of the day that stand for more
// than they show: what looks done, every open task, what is done today and
// the suggested tasks.

/// The first step of a thing, as the one button its closed line ends with.
/// Open leaves the app for the place the thing lives, and says so with the
/// arrow of a link that opens elsewhere; Join opens a meeting's link, and
/// is filled, being what the moment asks for; Answer and Start a session
/// open the row, where the step is taken.
struct StepButton: View {
    @Environment(\.sizes) private var sizes
    var step: FirstStep
    /// It stands under a tick: its target hangs below it and leaves the
    /// room over it to the tick.
    var below = false
    /// The row's page stands beside the day: a step taken in the row is
    /// taken on that page, and a screen reader is told so.
    var beside = false
    /// Opens the row the button ends, for a step that is taken inside it.
    var open: () -> Void

    @Environment(\.pane) private var pane

    var body: some View {
        Button(action: act) {
            HStack(spacing: 5) {
                Text(step.title).lineLimit(1)
                if step.leaves {
                    Image(systemName: Symbol.leaves.systemName).font(sizes.font(.caption, weight: .bold)).accessibilityHidden(true)
                }
            }
        }
        .buttonStyle(TodayButtonStyle(kind: step.kind == .join ? .stepPrimary : .step, hangs: below))
        .accessibilityLabel(step.label)
        .accessibilityHint(step.opensRow ? (beside ? "Shows it on its page, beside the day" : "Opens it in place") : "")
    }

    private func act() {
        if let command = step.command { pane.send(command) }
        if step.opensRow {
            open()
        } else if let url = step.url {
            pane.openURL(url)
        }
    }
}

/// The face of a line that stands for more, on the grid every line of the
/// day stands on: its mark in the box a row's glyph has, its words, and at
/// its end the arrow of what a tap does, where a row's arrow is.
struct LineFace: View {
    @Environment(\.sizes) private var sizes
    var glyph: Glyph
    var title: String
    var turn: RowChevron.Turn
    /// False for a line that says something already read.
    var strong = true

    var body: some View {
        let font = strong ? sizes.text.bodyStrong : sizes.text.body
        HStack(alignment: .firstTextBaseline, spacing: 0) {
            FirstLineMark(width: sizes.leadBox, font: font) { GlyphView(glyph: glyph, size: .row) }
                .padding(.trailing, sizes.lead)
            Text(title)
                .font(font)
                .foregroundStyle(.ink)
                .multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
                // A count that changes is the same line counting, not one line over another.
                .contentTransition(.numericText())
                .frame(maxWidth: .infinity, alignment: .leading)
            FirstLineMark(width: sizes.row.chevron, font: font) { RowChevron(turn: turn) }
                .padding(.leading, sizes.row.controlGap)
                .padding(.trailing, sizes.row.chevronInset)
        }
        .padding(.leading, sizes.row.leading)
        .padding(.trailing, sizes.row.trailing)
        .padding(.vertical, sizes.gap)
        .frame(minHeight: sizes.target)
        .contentShape(Rectangle())
    }
}

/// One line of the day that stands for more than it shows. One that opens
/// a page ends with the arrow right. What looks done opens in place, its
/// arrow down and up while open, to the tasks a check found finished: each
/// with why, the line the check quotes, what it rests on, and an empty
/// tick. Lines that follow each other share a surface, as rows do.
struct DayLineView: View {
    @Environment(\.sizes) private var sizes
    var line: DayLine
    var joins = Joins()

    @Environment(PaneViewState.self) private var state
    @Environment(\.pane) private var pane

    private var openID: String { "line:" + line.id }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            switch line.opens {
            case let .page(route):
                Button {
                    pane.open(route)
                } label: {
                    LineFace(glyph: line.glyph, title: line.title, turn: .page)
                }
                .buttonStyle(.plain)
                .accessibilityHint(line.hint ?? "Opens its page")
            case let .looksDone(rows):
                let open = state.isOpen(openID)
                Button {
                    state.toggle(openID)
                } label: {
                    LineFace(glyph: line.glyph, title: line.title, turn: open ? .open : .closed)
                }
                .buttonStyle(.plain)
                .accessibilityHint(open ? "Hides them" : "Shows them in place")
                if open {
                    // One view that arrives (a transition on several views at once lays them out as its own).
                    VStack(alignment: .leading, spacing: 0) {
                        ForEach(rows) { LooksDoneRowView(row: $0).rowLine() }
                    }
                    .transition(.unfold)
                }
            }
        }
        .rowLine(joins.above)
        .panel(.line(joins))
    }
}

/// An open task that looks done, under the line that counts them: its
/// head as a row of the day has it, why it looks done as its line, the
/// line the check quotes, what the check rests on, and its two answers.
/// The empty tick, where a row's is, finishes it, after the countdown
/// every tick has; "Still open", a button under what the check rests on,
/// says it is not done, and it is then offered as done no more. A tap on
/// its words opens the task.
struct LooksDoneRowView: View {
    @Environment(\.sizes) private var sizes
    var row: LooksDone

    @Environment(PaneViewState.self) private var state
    @Environment(\.pane) private var pane

    /// Where its words start: past the glyph, and the stripe's room.
    private var textStart: CGFloat { sizes.leadBox + sizes.lead + (row.stripe.flag == nil ? 0 : 10) }

    var body: some View {
        HStack(alignment: .top, spacing: sizes.row.controlGap) {
            VStack(alignment: .leading, spacing: 6) {
                Button {
                    pane.open(row.opens)
                } label: {
                    RowHead(
                        icon: .glyph(.task), title: row.title, line: row.reason, stripe: row.stripe,
                        struck: state.phase("task:" + row.id) == .settled, titleLimit: 2
                    )
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityHint("Opens its page")
                if let quote = row.quote { QuotationView(quote).padding(.leading, textStart) }
                if let evidence = row.evidence { SuggestedEvidenceView(evidence: evidence).padding(.leading, textStart) }
                if let still = row.still { PaneButton(still, small: true).padding(.leading, textStart) }
            }
            Text(verbatim: "H")
                .font(sizes.text.rowTitle)
                .hidden()
                .frame(width: sizes.target)
                .overlay { PaneButton(row.tick, small: true) }
        }
        .padding(.leading, row.stripe.flag == nil ? sizes.row.leading : 10)
        .padding(.trailing, sizes.row.trailing)
        .padding(.vertical, sizes.gap)
    }
}
