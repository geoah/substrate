import SubstrateUI
import SwiftUI
import TodayCore

/// The assistant, about one thing: what it can be asked here as buttons,
/// the exchanges so far, and a field with a send button. The box is in the
/// assistant's hue and nothing else on the card is. It prepares and waits:
/// nothing leaves until the owner presses Send. Where the app has the
/// chat's own screen, what is asked here opens the thing's conversation
/// there with those words sent, and the button before the field opens it
/// with nothing sent; what was answered in place before stays drawn here.
struct MossBoxView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.words) private var words
    var box: MossBox

    @Environment(\.pane) private var pane
    @State private var text = ""
    @FocusState private var focused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: sizes.gap) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Image(systemName: Glyph.moss.systemName).font(sizes.font(.subheadline, weight: .semibold))
                    .accessibilityHidden(true)
                Text(box.title).font(sizes.text.button).multilineTextAlignment(.leading)
            }
            .foregroundStyle(.mossWords)
            if !box.asks.isEmpty {
                WrapLayout(spacing: sizes.betweenButtons) {
                    ForEach(box.asks, id: \.self) { ask in
                        PaneButton(ask, onTint: true, instead: sending.map { chat in { chat(ask.title) } })
                    }
                }
            }
            ForEach(box.exchanges) { AnswerCardView(answer: $0, inBox: true) }
            if let unreachable = box.unreachable {
                NoteText(unreachable)
            } else {
                HStack(spacing: 6) {
                    if let chat = pane.chat, let door = box.chat {
                        IconButton(Symbol.chat, label: words.conversation) {
                            focused = false
                            chat(door, nil)
                        }
                    }
                    TextField(box.placeholder, text: $text, axis: .vertical)
                        .font(sizes.text.body)
                        .lineLimit(1 ... 4)
                        .textFieldStyle(.plain)
                        .focused($focused)
                        .writes(focused)
                        .onSubmit(send)
                        .submitLabel(.send)
                        .padding(.leading, pane.chat != nil && box.chat != nil ? 0 : 14)
                        .frame(minHeight: sizes.target)
                    IconButton(Symbol.send, label: words.send, look: .filled, action: send)
                }
                .background(.card, in: Capsule())
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background {
            let shape = RoundedRectangle(cornerRadius: 20, style: .continuous)
            shape.fill(.mossFill).overlay(shape.strokeBorder(TodayLook.moss.color.opacity(0.35), lineWidth: 1))
        }
    }

    private func send() {
        let asked = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !asked.isEmpty else {
            focused = true
            return
        }
        if let sending { sending(asked) } else { pane.ask(box.subject, asked) }
        text = ""
        focused = false
    }

    /// Sends words into the thing's conversation in the chat's screen,
    /// where the app has that screen and the assistant can be reached;
    /// nil where they are asked from the core and answered in place.
    private var sending: ((String) -> Void)? {
        guard let chat = pane.chat, let door = box.chat, door.sends else { return nil }
        return { words in chat(door, words) }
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
