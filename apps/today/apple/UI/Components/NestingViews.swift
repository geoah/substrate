import SubstrateUI
import SwiftUI
import TodayCore

extension PaneSizes {
    /// How far each level of a tree is drawn in: a row's mark stands this
    /// far right of the mark of the row it is inside.
    var nestStep: CGFloat { self(20) }
    /// The side of a step's tick, and of a project's tile inside another.
    var smallMark: CGFloat { self(20) }
    /// Above and below a step's words: a step of one line is a whole
    /// target tall, and so is its tick's column.
    var stepPad: CGFloat { self(12) }
}

extension Nesting {
    /// The room before a record's own row: one step a level, to the deepest.
    func inset(_ sizes: PaneSizes) -> CGFloat { CGFloat(indent) * sizes.nestStep }
}

extension EnvironmentValues {
    /// How far past the trailing edge they are given a task's steps draw
    /// their column of ticks. In the card of an opened row of the day it is
    /// what a card is inset by more than a closed row is, so a step's tick
    /// stands in the column of its task's tick, which is the column of the
    /// ticks of the rows around the card. None anywhere else.
    @Entry var tickOutset: CGFloat = 0
}

/// Folding what a record holds, by the keyboard on a Mac: the right arrow
/// shows it and the left arrow folds it, as a system list's disclosure does.
private struct FoldKeys: ViewModifier {
    var key: String
    @Environment(PaneViewState.self) private var state

    func body(content: Content) -> some View {
        content
            .onKeyPress(.rightArrow) {
                guard state.isFolded(key) else { return .ignored }
                state.fold(key, false)
                return .handled
            }
            .onKeyPress(.leftArrow) {
                guard !state.isFolded(key) else { return .ignored }
                state.fold(key, true)
                return .handled
            }
    }
}

/// The fold of what a project or a task holds, at the trailing edge of its
/// line: the arrow, down while folded and turned up while shown, in a
/// whole target of its own. It is the button; its name says what a tap does
/// ("Show steps"), its value how many. The device keeps the fold.
struct FoldArrow: View {
    var disclosure: Disclosure

    @Environment(PaneViewState.self) private var state
    @Environment(\.sizes) private var sizes

    var body: some View {
        let folded = state.isFolded(disclosure.key)
        Button {
            state.fold(disclosure.key, !folded)
        } label: {
            RowChevron(turn: folded ? .closed : .open)
                .frame(width: sizes.target, height: sizes.target)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(folded ? disclosure.show : disclosure.hide)
        .accessibilityValue(disclosure.count)
        .modifier(FoldKeys(key: disclosure.key))
    }
}

/// How many steps of a task are done, said in its line of words: "1 of 5
/// steps". The fold is the arrow at the end of the task's line.
struct StepsCount: View {
    var disclosure: Disclosure
    @Environment(\.sizes) private var sizes

    var body: some View {
        Text(disclosure.count).font(sizes.text.footnote).foregroundStyle(.inkSecond).fixedSize(horizontal: false, vertical: true)
    }
}

/// A task's steps where the task is drawn: how many are done, with the
/// fold's arrow at the trailing edge, then, unless folded, each step under
/// the task's words with its tick at the end of its line. In a card the
/// label "Steps" stands first.
struct StepsView: View {
    var steps: Steps
    /// "Steps", over them in a card or on a page; nil under a closed row.
    var label: String?
    /// Where the words of the task above them start: the steps stand there.
    var inset: CGFloat = 0

    @Environment(PaneViewState.self) private var state
    @Environment(\.tickOutset) private var outset

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .center, spacing: 8) {
                if let label { SectionLabel(label) }
                StepsCount(disclosure: steps.disclosure)
                Spacer(minLength: 0)
                // Over the steps' ticks, in their column.
                FoldArrow(disclosure: steps.disclosure).offset(x: outset)
            }
            .padding(.leading, inset)
            ForEach(steps.items.shown(folded: state.folded)) { step in
                StepLineView(step: step, inset: inset).transition(.unfold)
            }
        }
    }
}

/// One step: its words, under the words of the task above and one step in
/// for each level, which open its page; a line only where it is dated or
/// flagged; how many of its own steps are done, with their fold's arrow;
/// and at the end of the line its tick, in the column a task's row has its
/// own in (`tickOutset`), so the ticks stand in one column down a list. The tick stands in a column
/// a whole target wide and tall, and the words' button takes the rest of
/// the line, so no two targets meet. A tick counts down and can be taken
/// back, as every tick does. No line parts it from the next step.
struct StepLineView: View {
    var step: Step
    var inset: CGFloat = 0

    @Environment(PaneViewState.self) private var state
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(\.tickOutset) private var outset

    /// Crossed out: done, or finished a moment ago and not yet written.
    private var struck: Bool { step.done || state.phase("task:" + step.id) == .settled }

    /// Where its words start: under the task's words, one step in a level.
    private var start: CGFloat { inset + CGFloat(max(0, step.nesting.indent - 1)) * sizes.nestStep }

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 0) {
            Button {
                pane.open(step.opens)
            } label: {
                VStack(alignment: .leading, spacing: 1) {
                    Text(step.title)
                        .font(sizes.text.bodyStrong)
                        .foregroundStyle(struck ? AnyShapeStyle(.inkSecond) : AnyShapeStyle(.ink))
                        .strikethrough(struck)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                    if let line = step.line {
                        Text(line).font(sizes.text.footnote).foregroundStyle(.inkSecond)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    if let fold = step.nesting.disclosure { StepsCount(disclosure: fold) }
                }
                .padding(.vertical, sizes.stepPad)
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityHint("Opens its page")
            // The fold of its own steps, then its tick: each on the line's first words, in a column of its own.
            if let fold = step.nesting.disclosure { column { FoldArrow(disclosure: fold) } }
            column { PaneButton(step.tick, small: true).environment(\.tickSide, sizes.smallMark) }
        }
        .padding(.leading, start)
    }

    /// A column a whole target wide, as tall as the words' first line and
    /// the room above and below it, with a control in its middle. It is
    /// drawn `outset` past its place and takes no more room for it, so the
    /// step's words keep their width.
    private func column(@ViewBuilder _ control: () -> some View) -> some View {
        Text(verbatim: "H")
            .font(sizes.text.bodyStrong)
            .hidden()
            .frame(width: sizes.target)
            .padding(.vertical, sizes.stepPad)
            .overlay { control() }
            .offset(x: outset)
    }
}

/// "Add a step", on a task's page: a field and its Add. What is typed is
/// the view's until it is sent; then the field is empty again.
struct StepFieldView: View {
    var field: StepField

    @Environment(PaneViewState.self) private var state
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(\.colorScheme) private var scheme
    @FocusState private var focused: Bool

    private var key: String { "step:" + field.task }
    private var typed: Binding<String> { Binding(get: { state.words[key] ?? "" }, set: { state.words[key] = $0 }) }

    var body: some View {
        HStack(alignment: .center, spacing: 8) {
            TextField(field.placeholder, text: typed)
                .font(sizes.text.body)
                .textFieldStyle(.plain)
                .focused($focused)
                .writes(focused)
                .onSubmit(add)
                .padding(.horizontal, sizes(14))
                .padding(.vertical, sizes(10))
                .frame(minHeight: sizes.target)
                .background(TodayLook.bed(scheme), in: RoundedRectangle(cornerRadius: sizes.bedRadius, style: .continuous))
                .accessibilityLabel(field.placeholder)
            Button(field.add, action: add)
                .buttonStyle(.today(.secondary))
                .disabled(field.command(typed.wrappedValue) == nil)
        }
    }

    private func add() {
        guard let command = field.command(typed.wrappedValue) else { return }
        pane.send(command)
        state.words[key] = nil
    }
}

/// A row of a tree on a page, drawn in one step a level. It keeps no
/// column of its own: what a row holds folds from its own line.
struct Indented<Content: View>: View {
    @Environment(\.sizes) private var sizes
    var nesting: Nesting
    @ViewBuilder var content: () -> Content

    var body: some View {
        content().padding(.leading, nesting.inset(sizes))
    }
}
