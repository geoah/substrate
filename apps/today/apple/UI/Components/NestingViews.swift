import SubstrateUI
import SwiftUI
import TodayCore

extension PaneSizes {
    /// How far each level of a tree is drawn in: a row's mark stands this
    /// far right of the mark of the row it is inside.
    var nestStep: CGFloat { self(20) }
    /// The side of a step's tick, and of a project's tile inside another.
    var smallMark: CGFloat { self(20) }
}

extension Nesting {
    /// The room before a record's own row: one step a level, to the deepest.
    func inset(_ sizes: PaneSizes) -> CGFloat { CGFloat(indent) * sizes.nestStep }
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

/// The system's disclosure chevron, small and in the second ink: right
/// while what a record holds is folded away, turned down while it is shown,
/// turning as it moves.
struct DisclosureMark: View {
    var folded: Bool
    @Environment(\.sizes) private var sizes

    var body: some View {
        Image(systemName: Symbol.page.systemName)
            .font(sizes.font(.footnote, weight: .semibold))
            .foregroundStyle(.inkSecond)
            .rotationEffect(.degrees(folded ? 0 : 90))
            .accessibilityHidden(true)
    }
}

/// A task's steps folded away or shown, in the task's own line of words:
/// the chevron and how many are done, "› 1 of 5 steps". It takes no room
/// of its own: its whole target is its shape's. Its name says what a tap
/// does ("Show steps"), its value how many. The device keeps the fold.
struct FoldButton: View {
    var disclosure: Disclosure

    @Environment(PaneViewState.self) private var state
    @Environment(\.sizes) private var sizes

    var body: some View {
        let folded = state.isFolded(disclosure.key)
        Button {
            state.fold(disclosure.key, !folded)
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: 4) {
                DisclosureMark(folded: folded)
                Text(disclosure.count)
                    .font(sizes.text.footnote)
                    .foregroundStyle(.inkSecond)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .touchTarget()
        }
        .buttonStyle(.plain)
        .accessibilityLabel(folded ? disclosure.show : disclosure.hide)
        .accessibilityValue(disclosure.count)
        .modifier(FoldKeys(key: disclosure.key))
    }
}

/// The projects inside a project folded away or shown, at the end of its
/// line: how many and the chevron, "2 ⌄". Its name says what a tap does
/// ("Show projects inside"), its value how many. The device keeps the fold.
struct FoldToggle: View {
    var disclosure: Disclosure

    @Environment(PaneViewState.self) private var state
    @Environment(\.sizes) private var sizes

    var body: some View {
        let folded = state.isFolded(disclosure.key)
        Button {
            state.fold(disclosure.key, !folded)
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: 3) {
                Text(disclosure.short ?? disclosure.count).font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.inkSecond)
                DisclosureMark(folded: folded)
            }
            .fixedSize()
            .touchTarget()
        }
        .buttonStyle(.plain)
        .accessibilityLabel(folded ? disclosure.show : disclosure.hide)
        .accessibilityValue(disclosure.count)
        .modifier(FoldKeys(key: disclosure.key))
    }
}

/// A task's steps where the task is drawn: the fold with how many are
/// done, then, unless folded, each step on a low line of its own with its
/// tick under the task's words. In a card the label "Steps" stands before
/// the fold.
struct StepsView: View {
    var steps: Steps
    /// "Steps", over them in a card or on a page; nil under a closed row.
    var label: String?
    /// Where the words of the task above them start: the steps stand there.
    var inset: CGFloat = 0

    @Environment(PaneViewState.self) private var state

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                if let label { SectionLabel(label) }
                FoldButton(disclosure: steps.disclosure)
                Spacer(minLength: 0)
            }
            .padding(.leading, inset)
            .padding(.bottom, 2)
            ForEach(steps.items.shown(folded: state.folded)) { step in
                StepLineView(step: step, inset: inset).transition(.unfold)
            }
        }
    }
}

/// One step, low: its tick first, under the words of the task above, then
/// its words, which open its page, a line only where it is dated or
/// flagged, and the fold of its own steps. A tick counts down and can be
/// taken back, as every tick does. No line parts it from the next step.
struct StepLineView: View {
    var step: Step
    var inset: CGFloat = 0

    @Environment(PaneViewState.self) private var state
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane

    /// Crossed out: done, or finished a moment ago and not yet written.
    private var struck: Bool { step.done || state.phase("task:" + step.id) == .settled }

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: sizes(8)) {
            // The tick stands on the first line of the words, as a row's does.
            Text(verbatim: "H")
                .font(sizes.text.bodyStrong)
                .hidden()
                .frame(width: sizes.smallMark)
                .overlay { PaneButton(step.tick, small: true).environment(\.tickSide, sizes.smallMark) }
            VStack(alignment: .leading, spacing: 1) {
                Button {
                    pane.open(step.opens)
                } label: {
                    Text(step.title)
                        .font(sizes.text.bodyStrong)
                        .foregroundStyle(struck ? AnyShapeStyle(.inkSecond) : AnyShapeStyle(.ink))
                        .strikethrough(struck)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityHint("Opens its page")
                if let line = step.line {
                    Text(line).font(sizes.text.footnote).foregroundStyle(.inkSecond)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let fold = step.nesting.disclosure { FoldButton(disclosure: fold) }
            }
        }
        .padding(.leading, inset + CGFloat(max(0, step.nesting.indent - 1)) * sizes.nestStep)
        .padding(.vertical, sizes(7))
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
