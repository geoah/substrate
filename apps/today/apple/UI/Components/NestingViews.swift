import SubstrateUI
import SwiftUI
import TodayCore

extension PaneSizes {
    /// The column a tree's disclosure chevron stands in, before a row's
    /// mark, and how far each level is drawn in: one column, so a row's
    /// chevron stands under the mark of the row it is inside, as the
    /// system's own lists of folders draw it.
    var disclosureColumn: CGFloat { self(24) }
}

extension Nesting {
    /// The room before a record's own row: one column a level, to the deepest.
    func inset(_ sizes: PaneSizes) -> CGFloat { CGFloat(indent) * sizes.disclosureColumn }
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

/// The system's disclosure chevron: right while what a record holds is
/// folded away, turned down while it is shown, turning as it moves. It is
/// drawn in the ink, as the day's controls are.
struct DisclosureMark: View {
    var folded: Bool
    @Environment(\.sizes) private var sizes

    var body: some View {
        Image(systemName: Symbol.page.systemName)
            .font(sizes.font(.subheadline, weight: .semibold))
            .foregroundStyle(.ink)
            .rotationEffect(.degrees(folded ? 0 : 90))
            .accessibilityHidden(true)
    }
}

/// A tree's disclosure on a page, in its own column before a row's mark
/// and on the row's first line, as the system's lists of folders have it.
/// Its name says what a tap does ("Show projects inside"), its value how
/// many it holds. The device keeps the fold.
struct DisclosureChevron: View {
    var disclosure: Disclosure
    /// The font of the title beside it, whose first line it stands on.
    var font: Font?

    @Environment(PaneViewState.self) private var state
    @Environment(\.sizes) private var sizes

    var body: some View {
        let folded = state.isFolded(disclosure.key)
        Button {
            state.fold(disclosure.key, !folded)
        } label: {
            FirstLineMark(width: sizes.disclosureColumn, font: font) { DisclosureMark(folded: folded) }
                .contentShape(Rectangle())
                .touchTargetHeight()
        }
        .buttonStyle(.plain)
        .accessibilityLabel(folded ? disclosure.show : disclosure.hide)
        .accessibilityValue(disclosure.count)
        .modifier(FoldKeys(key: disclosure.key))
    }
}

/// A task's steps folded away or shown, under its words: the disclosure
/// chevron, then how many of them are done ("1 of 5 steps"). Its name says
/// what a tap does ("Show steps"). The device keeps the fold.
struct FoldButton: View {
    var disclosure: Disclosure

    @Environment(PaneViewState.self) private var state
    @Environment(\.sizes) private var sizes

    var body: some View {
        let folded = state.isFolded(disclosure.key)
        Button {
            state.fold(disclosure.key, !folded)
        } label: {
            HStack(alignment: .center, spacing: 6) {
                DisclosureMark(folded: folded).frame(width: sizes(14))
                Text(disclosure.count)
                    .font(sizes.text.second)
                    .foregroundStyle(.inkSecond)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .contentShape(Rectangle())
            .touchTargetHeight()
        }
        .buttonStyle(.plain)
        .accessibilityLabel(folded ? disclosure.show : disclosure.hide)
        .accessibilityValue(disclosure.count)
        .modifier(FoldKeys(key: disclosure.key))
    }
}

/// A task's steps where the task is drawn: the fold with how many are
/// done, then, unless folded, each step with its tick. In a card the
/// label "Steps" stands before the fold.
struct StepsView: View {
    var steps: Steps
    /// "Steps", over them in a card or on a page; nil under a closed row.
    var label: String?
    /// Where the words of the task above them start: the steps stand there.
    var inset: CGFloat = 0

    @Environment(PaneViewState.self) private var state

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(alignment: .center, spacing: 8) {
                if let label { SectionLabel(label) }
                FoldButton(disclosure: steps.disclosure)
                Spacer(minLength: 0)
            }
            .padding(.leading, inset)
            ForEach(steps.items.shown(folded: state.folded)) { step in
                StepLineView(step: step, inset: inset).transition(.unfold)
            }
        }
    }
}

/// One step: its words, which open its page, the line under them and the
/// fold of its own steps, then its tick, which stands where a row's does.
/// A tick counts down and can be taken back, as every tick does.
struct StepLineView: View {
    var step: Step
    var inset: CGFloat = 0

    @Environment(PaneViewState.self) private var state
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane

    /// Crossed out: done, or finished a moment ago and not yet written.
    private var struck: Bool { step.done || state.phase("task:" + step.id) == .settled }

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: sizes.row.controlGap) {
            VStack(alignment: .leading, spacing: 2) {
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
            .padding(.leading, inset + CGFloat(max(0, step.nesting.indent - 1)) * sizes.disclosureColumn)
            .frame(maxWidth: .infinity, alignment: .leading)
            Text(verbatim: "H")
                .font(sizes.text.bodyStrong)
                .hidden()
                .frame(width: sizes.target)
                .overlay { PaneButton(step.tick, small: true) }
        }
        // Each tick has its own room: ticks one under another are never within each other's reach.
        .padding(.vertical, sizes(9))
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

/// A row of a tree on a page: drawn in one column a level, with the
/// disclosure chevron of what it holds in its own column before the row's
/// mark. Where the list has a tree in it every row keeps that column, so
/// the marks of one level stand on one edge.
struct OutlineRow<Content: View>: View {
    @Environment(\.sizes) private var sizes
    var nesting: Nesting
    /// The list holds a tree: its rows keep the chevron's column.
    var outlined: Bool
    /// Above the row's words, inside it: the chevron stands on their first line.
    var top: CGFloat
    /// The font of the row's title.
    var font: Font?
    @ViewBuilder var content: () -> Content

    var body: some View {
        HStack(alignment: .top, spacing: 0) {
            if outlined {
                Group {
                    if let fold = nesting.disclosure {
                        DisclosureChevron(disclosure: fold, font: font)
                    } else {
                        Color.clear.frame(width: sizes.disclosureColumn, height: 1)
                    }
                }
                .padding(.top, top)
            }
            content()
        }
        .padding(.leading, nesting.inset(sizes))
    }
}

extension Array where Element == ProjectLine {
    /// Whether a list of projects holds a tree.
    var outlined: Bool { contains { $0.nesting.disclosure != nil || $0.nesting.depth > 0 } }
}

extension Array where Element == TaskLine {
    /// Whether a list of tasks holds a tree.
    var outlined: Bool { contains { $0.nesting.disclosure != nil || $0.nesting.depth > 0 } }
}
