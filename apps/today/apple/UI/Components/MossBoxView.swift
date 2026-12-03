import SubstrateUI
import SwiftUI
import TodayCore

/// The assistant, about one thing: one line that opens the thing's
/// conversation in the chat's own screen, with nothing sent ("Ask Moss
/// about this task"). It is a line of its card, as the lines that open a
/// page are (`PageDoor`): its words in ink, and at its trailing edge the
/// arrow right, the whole line its button and a whole target tall. It is
/// no pill and has no hue of its own: a card has one filled button at
/// most, and this is not it. What is asked and answered is the
/// conversation's: it is drawn there, once, and not in a box here as well.
/// Where the app has no such screen (a drawing, a fixture) it opens
/// nothing.
struct MossBoxView: View {
    @Environment(\.sizes) private var sizes
    var box: MossBox

    @Environment(\.pane) private var pane

    var body: some View {
        Button {
            if let chat = pane.chat, let door = box.chat { chat(door, nil) }
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: sizes.row.controlGap) {
                Text(box.title)
                    .font(sizes.text.bodyStrong)
                    .foregroundStyle(.ink)
                    .multilineTextAlignment(.leading)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                FirstLineMark(width: sizes.row.chevron, font: sizes.text.bodyStrong) { RowChevron(turn: .page) }
            }
            .frame(minHeight: sizes.target)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityHint("Opens the conversation")
    }
}

/// One exchange with the assistant: what was asked, and its answer as it
/// arrives, with what it was answered from.
struct AnswerCardView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.words) private var words
    var answer: AnswerCard
    /// Inside the assistant's box: on its fill, with no surface of its own.
    var inBox = false
    /// Opens the conversation the exchange is part of, where the card
    /// stands over the field and the app has the chat's own screen.
    var conversation: (() -> Void)?

    @Environment(\.colorScheme) private var scheme

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("\(Text(answer.heading + ": ").foregroundStyle(.inkSecond))\(Text(answer.question).foregroundStyle(.ink))")
                .font(sizes.text.footnote.weight(.semibold))
                // The owner's words open the card and the answer is its
                // body: a long message is cut, since they just wrote it.
                .lineLimit(3)
                .fixedSize(horizontal: false, vertical: true)
            switch answer.state {
            case .waiting:
                ProgressView().controlSize(.small).frame(minHeight: 22)
            case .writing, .done:
                RecordMarkdownText(answer.text).font(sizes.text.body).foregroundStyle(.ink)
            case .failed:
                Text(answer.text).font(sizes.text.body).foregroundStyle(.urgentWords)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if !answer.sources.isEmpty {
                WrapLayout(spacing: sizes.betweenChips) {
                    ForEach(answer.sources, id: \.self) { PillView(Pill(.neutral, $0)) }
                }
            }
            if answer.button != nil || answer.keep != nil || conversation != nil {
                // On two lines where the three do not fit on one, at a large text size or in a narrow column.
                WrapLayout(spacing: 8) {
                    if let keep = answer.keep { PaneButton(keep, onTint: inBox, small: true) }
                    if let conversation {
                        Button(action: conversation) { ButtonWord(text: words.conversation) }.buttonStyle(.today(.small))
                    }
                    if let button = answer.button { PaneButton(button, onTint: inBox, small: true) }
                }
            }
        }
        .padding(.top, inBox ? 10 : 0)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .top) {
            if inBox { Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5) }
        }
    }
}
