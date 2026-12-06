import SubstrateUI
import SwiftUI
import TodayCore

/// Opens the record's conversation without sending a message.
struct MossBoxView: View {
    @Environment(\.pane) private var pane
    var box: MossBox

    var body: some View {
        Button {
            if let door = box.chat { pane.chat?(door, nil) }
        } label: {
            Label(box.title, systemImage: "sparkles")
        }
        .buttonStyle(.today(.small))
        .disabled(box.chat == nil || pane.chat == nil)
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
