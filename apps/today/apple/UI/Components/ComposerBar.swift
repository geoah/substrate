import SubstrateChatUI
import SubstrateSpeech
import SubstrateUI
import SwiftUI
import TodayCore

/// "Add or ask": the one field, fixed at the bottom of the day and of every
/// page. What is typed goes to the assistant, which adds a task where the
/// words are one and answers where they ask, and it is answered in place,
/// on a card over the field: the day stays where it is. The conversation's
/// own screen opens when it is asked for, from that card or from the
/// button before the field, never because something was sent. It holds
/// what was said from the field under everything said earlier in the day.
///
/// The microphone listens through the source chosen in Settings (the
/// device, the substrate or the owner's own key), with the keyboard down: a tap
/// starts and a second tap ends it, a hold listens until it is let go. What
/// is heard goes into the field, and Send beside the microphone sends it, so
/// a thing can be said, said again and sent without the keyboard.
struct ComposerBar: View {
    @Environment(\.sizes) private var sizes
    var composer: ComposerPresentation
    var answer: AnswerCard?

    @Environment(\.pane) private var pane
    @Environment(\.words) private var words
    @Environment(\.speech) private var speech
    @State private var text = ""
    @State private var dictation = Transcriber()
    /// The listening was begun by a hold, and ends when it is let go.
    @State private var held = false
    @FocusState private var focused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let answer {
                ScrollView {
                    AnswerCardView(answer: answer, conversation: conversation)
                }
                .scrollBounceBehavior(.basedOnSize)
                .frame(maxHeight: 260)
                .fixedSize(horizontal: false, vertical: true)
                .padding(14)
                .glass(in: RoundedRectangle(cornerRadius: sizes.listRadius, style: .continuous), dense: true)
                .transition(.arrive)
            }
            if dictation.active, dictation.problem == nil, let notice = dictation.notice {
                Text(notice).font(sizes.text.footnote).foregroundStyle(.secondary)
                    .padding(.horizontal, 14)
                    .transition(.unfold)
            }
            if let notKept = dictation.problem ?? composer.notKept {
                Text(notKept).font(sizes.text.footnote).foregroundStyle(.urgentWords)
                    .padding(.horizontal, 14)
                    .transition(.unfold)
            }
            HStack(spacing: 2) {
                if let chat = pane.chat, let door = composer.chat {
                    IconButton(Symbol.chat, label: words.chat) {
                        focused = false
                        chat(door, nil)
                    }
                } else {
                    IconButton(Symbol.add, label: words.add, action: submit)
                }
                if dictation.active {
                    heard
                } else {
                    TextField(composer.placeholder, text: $text, axis: .vertical)
                        .font(sizes.text.field)
                        .lineLimit(1 ... 4)
                        .textFieldStyle(.plain)
                        .focused($focused)
                        .onSubmit(submit)
                        .submitLabel(.done)
                        .frame(minHeight: sizes.target)
                }
                // Always here, in one place: a hold that starts the
                // listening must still be this view when it is let go.
                microphone
                if !trimmed.isEmpty, !dictation.active {
                    IconButton(Symbol.send, label: words.send, look: .filled, action: submit)
                        .transition(.opacity)
                }
            }
            .padding(.horizontal, 5)
            .frame(minHeight: 54)
            .glass(in: Capsule(), dense: true)
        }
        .padding(.horizontal, sizes.side - 2)
        .padding(.bottom, 6)
        .animation(.snappy(duration: 0.2), value: dictation.active)
        .animation(.snappy(duration: 0.2), value: trimmed.isEmpty)
        .onDisappear { dictation.cancel() }
    }

    /// What the field holds and what is being heard after it, the guess
    /// still dimmed, in the field's place while the microphone listens.
    private var heard: some View {
        let before = trimmed
        let said = Transcriber.join(before, dictation.finalized)
        let guess = dictation.volatile
        return Group {
            if said.isEmpty, guess.isEmpty {
                Text(waiting).foregroundStyle(.inkSecond)
            } else {
                Text(said) + Text(guess).foregroundStyle(.inkSecond)
            }
        }
        .font(sizes.text.field)
        .lineLimit(1 ... 4)
        .frame(maxWidth: .infinity, minHeight: sizes.target, alignment: .leading)
        .accessibilityAddTraits(.updatesFrequently)
    }

    private var waiting: String {
        if case let .preparing(why) = dictation.state { return why }
        return words.listening
    }

    /// Filled while it is the bar's one action (the field is empty) and
    /// while it listens; beside Send it is quiet. Listening, a tap ends it.
    private var microphone: some View {
        let listening = dictation.active
        let symbol = listening ? (held ? "waveform" : Symbol.tick.systemName) : Symbol.dictate.systemName
        let look: IconButton.Look = listening || trimmed.isEmpty ? .filled : .quiet
        return IconFace(symbol: symbol, look: look)
            .symbolEffect(.variableColor.iterative, isActive: listening && held)
            .tapOrHold(
                holds: !listening,
                tap: { Task { await micTapped() } },
                holdBegan: {
                    held = true
                    Task { await startListening() }
                },
                holdEnded: { Task { await finishListening() } }
            )
            .accessibilityLabel(listening ? words.doneListening : words.dictate)
            .accessibilityHint(listening ? "" : words.holdToTalk)
    }

    private var trimmed: String { text.trimmingCharacters(in: .whitespacesAndNewlines) }

    private func micTapped() async {
        if dictation.active {
            await finishListening()
        } else {
            held = false
            await startListening()
        }
    }

    private func startListening() async {
        focused = false
        await dictation.start(localeID: nil, using: speech)
    }

    /// What was heard joins the field; the keyboard stays down, so the
    /// microphone can be pressed again for more, or Send tapped.
    private func finishListening() async {
        guard dictation.active else { return }
        let heard = await dictation.stop()
        held = false
        text = Transcriber.join(trimmed, heard.trimmingCharacters(in: .whitespacesAndNewlines))
    }

    /// Opens the day's conversation with nothing sent, where the app has
    /// the chat's own screen: what the answer's card offers.
    private var conversation: (() -> Void)? {
        guard let chat = pane.chat, let door = composer.chat else { return nil }
        return {
            focused = false
            chat(door, nil)
        }
    }

    private func submit() {
        guard !trimmed.isEmpty else {
            focused = true
            return
        }
        // What is typed is asked from the core and answered in place: no screen opens over the day for it.
        pane.send(.addOrAsk(trimmed))
        text = ""
        focused = false
    }
}
