import SubstrateChatUI
import SubstrateSpeech
import SubstrateUI
import SwiftUI
import TodayCore

// Where each thing starts (proposal 111), drawn: an opened reply in every
// state its send can stand in, the brief for an agent session, the mark of
// having gone to a thing's place, who has a task, a session, and what was
// sent in the owner's name. Every word is the core's. These views lay them
// out in the order a person acts, on the card they are opened in and in no
// box of their own.

/// The system's clipboard: where the words of a reply or a brief are put
/// for another app to take.
enum Clipboard {
    @MainActor static func copy(_ text: String) {
        #if os(macOS)
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
        #else
        UIPasteboard.general.string = text
        #endif
    }
}

extension EnvironmentValues {
    /// Puts text on the clipboard. A test hands in its own, to see what
    /// was copied.
    @Entry var copyText: @MainActor @Sendable (String) -> Void = { Clipboard.copy($0) }
    /// A drawing's fixed instant: a send's countdown stands where it puts
    /// it and no clock runs. Nil in the app.
    @Entry var drawnAt: Date?
}

// MARK: Where a step is taken

/// A part of an opened task that a first step is taken in (`StartPart`),
/// drawn under a name the scroll view around it can find, with a little
/// room under it so it never stands flush against a keyboard or the
/// window's edge. It comes into view when a step asks for it
/// (`PaneViewState.sought`): at once where its page arrives with the
/// request, so the page is first seen there, and as a move where the page
/// was standing already. And while its field has the keyboard it is the
/// part its scroll view keeps in view (`ScrollPlace`).
private struct StartPlace: ViewModifier {
    /// What the part is drawn under, for the scroll view around it.
    var anchor: String
    /// The part a first step asks for, where it is one: the reply, the
    /// brief. Nil for a part nothing asks for and that is only kept in
    /// view while it is typed in.
    var part: StartPart?
    /// Its field has the keyboard.
    var typing: Bool
    /// The edge shown where the scroll view is too low for all of it.
    var edge: UnitPoint

    @Environment(PaneViewState.self) private var state: PaneViewState?
    @Environment(\.scrollPlace) private var place
    @State private var height: CGFloat = 0
    /// It has been on the screen: a request that comes now moves it.
    @State private var standing = false

    /// Under the part, inside what is brought into view.
    static let room: CGFloat = 12

    private func marked(_ height: CGFloat) -> ScrollPlace.Part {
        ScrollPlace.Part(id: anchor, height: height + Self.room, edge: edge)
    }

    func body(content: Content) -> some View {
        content
            .onGeometryChange(for: CGFloat.self) {
                $0.size.height
            } action: { new in
                height = new
                // It grew by a line with the keyboard up: the scroll view shows the new line as its content grows.
                if typing { place?.keep(marked(new)) }
            }
            // What the scroll view brings into view: the part with the room under it, as an unseen mark behind
            // it. The part's own layout is as it was, and what follows it stands where it stood.
            .background(alignment: .top) {
                Color.clear.frame(height: height + Self.room).id(anchor).accessibilityHidden(true)
            }
            .onChange(of: typing) { _, now in
                guard let place else { return }
                if now {
                    place.keep(marked(height))
                    // With no keyboard to come up (a Mac, a keyboard of keys), this is what shows it.
                    place.bring(marked(height), animation: state?.scrolls)
                } else {
                    place.release(anchor)
                }
            }
            .onDisappear { place?.release(anchor) }
            .task(id: state?.sought) {
                let arrived = !standing
                standing = true
                guard let part, let state, state.sought == part, let place else { return }
                place.bring(marked(height), animation: arrived ? nil : state.scrolls)
                state.sought = nil
            }
    }
}

extension View {
    /// Names a part of an opened task that a first step is taken in, and
    /// keeps it in view while its field has the keyboard (`StartPlace`).
    func startPlace(_ part: StartPart, typing: Bool = false, edge: UnitPoint = .bottom) -> some View {
        modifier(StartPlace(anchor: part.anchor, part: part, typing: typing, edge: edge))
    }

    /// Keeps a part of a card in view while its field has the keyboard, as
    /// the reply's is kept (`StartPlace`): the field, what is said under
    /// it and the button that saves what is typed. No first step asks for
    /// it, so it is named by itself.
    func keptInView(as anchor: String, typing: Bool) -> some View {
        modifier(StartPlace(anchor: anchor, part: nil, typing: typing, edge: .bottom))
    }
}

// MARK: The reply

/// A reply, opened, in the order the owner acts: the ask as a quotation,
/// with who said it, when, and the way to where it was said; what was said
/// in its thread since; the one question and what the assistant found for
/// it, word for word; the one field; where the words go, said once; and
/// Send, which is the countdown and the way back for ten seconds. Under
/// them the answers that are no reply. A reply that may have gone has no
/// field and no Send; one that went says so.
struct ReplyCardView: View {
    @Environment(\.sizes) private var sizes
    var card: ReplyCard

    @Environment(\.pane) private var pane
    /// The reply's field has the keyboard.
    @State private var typing = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            ReplyAskView(ask: card.ask)
            if let since = card.since { ReplySinceView(since: since, task: card.id) }
            if let doubt = card.doubt {
                ReplyDoubtView(doubt: doubt, goes: card.goes)
            } else if let sent = card.sent {
                ReplySentView(sent: sent, goes: card.goes, link: card.sentLink)
            } else {
                // What helps to write it stands over the field, and is gone with the field.
                if card.question != nil || !card.facts.isEmpty { ReplyFoundView(card: card) }
                // What a reply is written and sent with is one part of the card: the field, why the last send
                // did not go, where the words go, and Send or its countdown. While the field has the keyboard
                // all of it stays in view over the keyboard, so nobody types without seeing where the words go
                // or has to put the keyboard away to send them.
                VStack(alignment: .leading, spacing: 12) {
                    if let field = card.field { ReplyFieldView(task: card.id, field: field, typing: $typing) }
                    // What says how the reply's send stands: why the last one did not go, where the words go,
                    // and Send or its countdown with Stop. While this is on the screen the send needs no line
                    // at the bottom of the window, and has none: one Stop for one send (`showsSend`).
                    VStack(alignment: .leading, spacing: 12) {
                        if let notice = card.notice {
                            Text(notice)
                                .font(sizes.text.second.weight(.medium))
                                .foregroundStyle(.urgentWords)
                                .fixedSize(horizontal: false, vertical: true)
                                .transition(.unfold)
                        }
                        ReplySendView(card: card)
                    }
                    .showsSend(of: card.id, notice: card.notice)
                }
                .startPlace(.reply(card.id), typing: typing)
                if let answers = card.answers { ReplyAnswersView(task: card.id, answers: answers) }
            }
        }
        // Opened: its thread is read from its provider now, and a reply that may have gone is looked for there.
        .onAppear {
            if card.state != .sent { pane.send(.start(.reply(task: card.id))) }
        }
    }
}

/// The ask: who said it and when, where the row has not said so, the
/// sentence itself as a quotation, and the way to where it was said.
struct ReplyAskView: View {
    @Environment(\.sizes) private var sizes
    var ask: ReplyCard.Ask

    var body: some View {
        if ask.line != nil || ask.quote != nil || !ask.links.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                if let line = ask.line {
                    Text(line).font(sizes.text.footnote.weight(.medium)).foregroundStyle(.inkSecond)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let quote = ask.quote { QuotationView(quote) }
                if !ask.links.isEmpty { SourceLinksView(links: ask.links) }
            }
        }
    }
}

/// One message of a thread: who wrote it and when on one line, and its
/// words under them.
struct ReplyLineView: View {
    @Environment(\.sizes) private var sizes
    var line: ReplyCard.Line

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text(line.who).font(sizes.text.bodyStrong).foregroundStyle(.ink)
                Text(line.time).font(sizes.text.footnote).foregroundStyle(.inkSecond)
            }
            Text(line.text).font(sizes.text.body).foregroundStyle(.ink)
                .multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
    }
}

/// What was said in the thread since the ask, as its provider has it now,
/// and one line that says when it was read, or that it is being read.
///
/// Where the ask has no thread of its own, what was read is the whole
/// conversation since, and the card draws it up to the owner's own first
/// reply: the rest stands behind one line ("26 more in this
/// conversation"), which opens in place to it and folds it away again.
struct ReplySinceView: View {
    @Environment(\.sizes) private var sizes
    var since: ReplyCard.Since
    /// The task the reply is of: what keeps its folded lines open or closed.
    var task: String = ""

    @Environment(PaneViewState.self) private var state: PaneViewState?

    static func moreID(_ task: String) -> String { "since:" + task }

    var body: some View {
        // No label over nothing: before its first read a thread has no line and nothing to say.
        if !since.lines.isEmpty || since.note != nil {
            VStack(alignment: .leading, spacing: 6) {
                SectionLabel(since.label)
                ForEach(since.lines) { ReplyLineView(line: $0) }
                if let more = since.more {
                    OpensToList(id: Self.moreID(task), font: sizes.text.bodyStrong) {
                        Text(more).font(sizes.text.bodyStrong).foregroundStyle(.ink).multilineTextAlignment(.leading)
                            .fixedSize(horizontal: false, vertical: true)
                            .contentTransition(.numericText())
                    }
                    if state?.isOpen(Self.moreID(task)) == true {
                        // One view that arrives (a transition on several views at once lays them out as its own).
                        VStack(alignment: .leading, spacing: 6) {
                            ForEach(since.rest) { ReplyLineView(line: $0) }
                        }
                        .transition(.unfold)
                    }
                }
                if let note = since.note {
                    HStack(alignment: .center, spacing: 8) {
                        if since.reading { ProgressView().controlSize(.small) }
                        NoteText(note)
                    }
                }
            }
        }
    }
}

/// What the assistant adds to an ask, under its mark: the one question
/// being asked, and up to three passages it found, word for word, each
/// with where it is from and the way there. With no question the passages
/// stand under their own label.
struct ReplyFoundView: View {
    @Environment(\.sizes) private var sizes
    var card: ReplyCard

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Image(systemName: Glyph.moss.systemName)
                    .font(sizes.font(.footnote, weight: .semibold))
                    .foregroundStyle(.mossWords)
                    .accessibilityHidden(true)
                if let question = card.question {
                    Text(question).font(sizes.text.bodyStrong).foregroundStyle(.ink)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                } else {
                    Text(card.factsLabel).font(sizes.text.sectionLabel).foregroundStyle(.mossWords)
                }
            }
            .accessibilityElement(children: .combine)
            ForEach(card.facts) { fact in
                VStack(alignment: .leading, spacing: 2) {
                    QuotationView(fact.quote)
                    // Where it is from, and the way there, on one line where they fit. That line is taken only
                    // where both have room, so the links keep their words on it: a stack offers each side an equal
                    // share, and cut the links' words where the source's were short.
                    ViewThatFits(in: .horizontal) {
                        HStack(alignment: .center, spacing: sizes.betweenChips) {
                            source(fact)
                            Spacer(minLength: 0)
                            SourceLinksView(links: fact.links).fixedSize()
                        }
                        VStack(alignment: .leading, spacing: 0) {
                            source(fact)
                            SourceLinksView(links: fact.links)
                        }
                    }
                }
            }
        }
    }

    @ViewBuilder private func source(_ fact: ReplyCard.Fact) -> some View {
        if let source = fact.source {
            Text(source).font(sizes.text.footnote).foregroundStyle(.inkSecond).lineLimit(1)
        }
    }
}

/// The one field of a reply: what is typed is what goes. The microphone at
/// its end listens through the source chosen in Settings, as the day's own
/// field does: a tap starts and a second tap ends it, a hold listens until
/// it is let go, and what is heard joins what is typed when the listening
/// ends. Until it has, the words being heard are not the owner's yet: the
/// screen knows the field is listening (`PaneViewState.listening`), and
/// Send is not ready. What is typed is the view's while it is typed, and
/// the core is told when the field is left, so a send that is withdrawn
/// still has its words. While the words are on their way the field shows
/// them and takes none: a send that starts ends any listening, and
/// nothing heard after it is added.
struct ReplyFieldView: View {
    @Environment(\.sizes) private var sizes
    var task: String
    var field: ReplyCard.Field
    /// Told when the field takes the keyboard and when it gives it up:
    /// what stands around the field is then kept in view with it.
    var typing: Binding<Bool> = .constant(false)

    @Environment(PaneViewState.self) private var state
    @Environment(\.pane) private var pane
    @Environment(\.words) private var words
    @Environment(\.speech) private var speech
    @Environment(\.colorScheme) private var scheme
    @State private var dictation = Transcriber()
    /// The listening was begun by a hold, and ends when it is let go.
    @State private var held = false
    /// The microphone's tick ended the listening and its last words are
    /// awaited: the screen is told the listening is over with those words
    /// (`finishListening`), and not a moment before them.
    @State private var ending = false
    @FocusState private var focused: Bool

    private var typed: String { state.reply(task, kept: field.text) }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(alignment: .bottom, spacing: 2) {
                Group {
                    if field.locked {
                        Text(field.text).foregroundStyle(.ink).multilineTextAlignment(.leading).fixedSize(horizontal: false, vertical: true)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    } else if dictation.active {
                        heard
                    } else {
                        TextField(field.placeholder, text: state.replyField(task, kept: field.text), axis: .vertical)
                            .lineLimit(2 ... 8)
                            .textFieldStyle(.plain)
                            .focused($focused)
                            .writes(focused)
                            .accessibilityLabel(field.label)
                    }
                }
                .font(sizes.text.field)
                .padding(.vertical, 10)
                // Always here while the field is the owner's, in one place: a hold that starts the listening must
                // still be this view when it is let go.
                if !field.locked { microphone }
            }
            .padding(.leading, 14)
            .padding(.trailing, field.locked ? 14 : 2)
            .frame(minHeight: sizes.target)
            .background(TodayLook.bed(scheme), in: RoundedRectangle(cornerRadius: sizes.bedRadius, style: .continuous))
            if dictation.active, dictation.problem == nil, let notice = dictation.notice {
                NoteText(notice).padding(.horizontal, 6).transition(.unfold)
            }
            if let problem = dictation.problem {
                Text(problem).font(sizes.text.footnote).foregroundStyle(.urgentWords).padding(.horizontal, 6).transition(.unfold)
            }
        }
        .animation(.snappy(duration: 0.2), value: dictation.active)
        .onChange(of: focused) { _, now in
            typing.wrappedValue = now
            if !now { keep() }
        }
        // The screen knows while the field listens: Send is not ready over words that are still being heard.
        // Where the microphone's tick ended it, the screen is told with the words (`PaneViewState.heard`).
        .onChange(of: dictation.active) { _, active in
            if active || !ending { state.listens(task, active) }
        }
        // On their way, the words are the core's: it gives them back to the field if the send is taken back.
        // What the microphone was hearing is not among them, and is heard no further.
        .onChange(of: field.locked, initial: true) { _, locked in
            if locked { dictation.cancel() }
            state.locks(task, locked)
        }
        .onDisappear {
            typing.wrappedValue = false
            if dictation.active { state.listens(task, false) }
            dictation.cancel()
            keep()
        }
    }

    /// The core keeps what was typed, where it is not what it holds already.
    private func keep() {
        guard !field.locked, let text = state.words[PaneViewState.replyKey(task)], text != field.text else { return }
        pane.send(.start(.typed(task: task, text: text)))
    }

    /// What the field holds and what is being heard after it, the guess
    /// still dimmed, in the field's place while the microphone listens.
    private var heard: some View {
        let said = Transcriber.join(typed.trimmingCharacters(in: .whitespacesAndNewlines), dictation.finalized)
        let guess = dictation.volatile
        return Group {
            if said.isEmpty, guess.isEmpty {
                Text(waiting).foregroundStyle(.inkSecond)
            } else {
                Text(said) + Text(guess).foregroundStyle(.inkSecond)
            }
        }
        .multilineTextAlignment(.leading)
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityAddTraits(.updatesFrequently)
    }

    private var waiting: String {
        if case let .preparing(why) = dictation.state { return why }
        return words.listening
    }

    /// Quiet beside the card's one filled button, and filled while it
    /// listens, when a tap on it ends the listening.
    private var microphone: some View {
        let listening = dictation.active
        let symbol = listening ? (held ? "waveform" : Symbol.tick.systemName) : Symbol.dictate.systemName
        return IconFace(symbol: symbol, small: true, look: listening ? .filled : .quiet)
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

    private func micTapped() async {
        if dictation.active {
            await finishListening()
        } else {
            held = false
            await startListening()
        }
    }

    private func startListening() async {
        guard !field.locked else { return }
        focused = false
        await dictation.start(localeID: nil, using: speech)
    }

    /// What was heard joins the field; the keyboard stays down, so the
    /// microphone can be pressed again for more, or Send tapped. Where a
    /// send of the reply began while this waited for the last words, they
    /// are not added: what is on its way is what was in the field.
    private func finishListening() async {
        guard dictation.active else { return }
        ending = true
        let heard = await dictation.stop()
        ending = false
        held = false
        let joined = Transcriber.join(
            typed.trimmingCharacters(in: .whitespacesAndNewlines), heard.trimmingCharacters(in: .whitespacesAndNewlines))
        // The words and the end of the listening in one step: Send is never ready between the two.
        guard state.heard(joined, for: task) else { return }
        keep()
    }
}

/// Where a reply goes, said once, and what sends it: Send, which is never
/// drawn ready over an empty field, nor while the microphone is still
/// listening for more of it; in its place for ten seconds the countdown,
/// which a tap stops; then that it is being sent. Where no function can
/// send it, "Copy and open" puts the words on the clipboard and opens the
/// place.
struct ReplySendView: View {
    @Environment(\.sizes) private var sizes
    var card: ReplyCard

    @Environment(PaneViewState.self) private var state
    @Environment(\.pane) private var pane
    @Environment(\.copyText) private var copyText

    private var text: String { state.reply(card.id, kept: card.field?.text ?? "") }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if let goes = card.goes {
                Text(goes).font(sizes.text.second.weight(.medium)).foregroundStyle(.ink)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if let countdown = card.countdown {
                SendCountdownView(countdown: countdown)
            } else if let sending = card.sending {
                HStack(alignment: .center, spacing: 8) {
                    ProgressView().controlSize(.small)
                    Text(sending).font(sizes.text.bodyStrong).foregroundStyle(.ink)
                }
                .frame(minHeight: sizes.target)
                .accessibilityElement(children: .combine)
            } else if let send = card.send {
                PaneButton(ready(send)) { pane.send(reply: card, from: state) }
            } else if let copy = card.copy {
                // The words are on the clipboard before the place opens, and the core hears that the owner went.
                PaneButton(ready(copy.button)) { pane.copy(reply: card, from: state, to: copyText) }
                NoteText(copy.note)
            }
        }
    }

    /// The button as it stands over the field now: ready only where there
    /// are words to send, and all of them are the owner's (`PaneViewState.ready`).
    private func ready(_ button: ButtonPresentation) -> ButtonPresentation {
        var button = button
        button.enabled = button.enabled && state.ready(text, for: card.id)
        return button
    }
}

extension PaneActions {
    /// Send, on a reply: what its field holds goes, as it stands, and
    /// nothing else. Nothing goes while the field is empty, or while the
    /// microphone still listens for more of it: the words being heard are
    /// not the owner's until the listening has ended.
    @MainActor func send(reply card: ReplyCard, from state: PaneViewState) {
        let text = state.reply(card.id, kept: card.field?.text ?? "")
        guard state.ready(text, for: card.id) else { return }
        send(.start(.send(task: card.id, text: text)))
    }

    /// "Copy and open", on a reply no function can send: what its field
    /// holds is put on the clipboard, then the place opens and the core
    /// hears that the owner went. The same words Send would send, held to
    /// the same rule.
    @MainActor func copy(reply card: ReplyCard, from state: PaneViewState, to clipboard: @MainActor (String) -> Void) {
        let text = state.reply(card.id, kept: card.field?.text ?? "")
        guard let copy = card.copy, state.ready(text, for: card.id) else { return }
        self.copy(text, then: copy.button, to: clipboard)
    }
}

/// Send, for the ten seconds after its tap: the same button, reading
/// "Stop" over a fill that drains as the wait runs out, as a finish's
/// "Undo" does for its three, and beside it the seconds left in words. A
/// tap takes the send back. Nothing has gone while it is drawn, and it
/// says so: it never reads as sent. With Reduce Motion nothing drains and
/// the words count alone.
struct SendCountdownView: View {
    @Environment(\.sizes) private var sizes
    var countdown: ReplyCard.Countdown

    @Environment(PaneViewState.self) private var state
    @Environment(\.pane) private var pane
    @Environment(\.words) private var words
    @Environment(\.accessibilityReduceMotion) private var still
    @Environment(\.drawnAt) private var drawnAt
    @State private var left = 1.0

    /// A drawing's fixed instant, where it has one.
    private var instant: Date? { state.frozen ?? drawnAt }

    var body: some View {
        HStack(alignment: .center, spacing: sizes.betweenButtons) {
            Button {
                if let command = countdown.stop.command { pane.send(command) }
            } label: {
                // The word it took the place of, unseen under "Stop": the button keeps its width.
                ZStack {
                    ButtonWord(text: words.send, glyph: .send).hidden()
                    Text(countdown.stop.title)
                }
            }
            .buttonStyle(.today(.primary, left: left))
            // The word drawn is "Stop"; a screen reader is told whose reply it stops.
            .accessibilityLabel(countdown.stop.spoken)
            .accessibilityHint("Takes the send back. Nothing has gone yet.")
            TimelineView(.periodic(from: countdown.began, by: 1)) { context in
                Text(state.line(of: countdown, at: instant ?? context.date))
                    .font(sizes.text.second.weight(.medium))
                    .monospacedDigit()
                    .foregroundStyle(.ink)
                    .contentTransition(.numericText(countsDown: true))
                    // The seconds change under a screen reader's cursor: it reads them as they are, each time it is asked.
                    .accessibilityAddTraits(.updatesFrequently)
            }
        }
        .onAppear(perform: run)
    }

    /// The drain runs for what is left of the wait. A drawing stands where
    /// its fixed instant puts it, and with Reduce Motion nothing moves.
    private func run() {
        guard !still else {
            left = 1
            return
        }
        left = state.left(of: countdown, at: instant)
        guard instant == nil, left > 0 else { return }
        withAnimation(.linear(duration: state.remains(of: countdown))) { left = 0 }
    }
}

/// The answers that are no reply, under the field: one list with nothing
/// selected until the owner picks, the field "Wrong, and why" shows while
/// it is the pick, and the list's own Save, which is what writes.
struct ReplyAnswersView: View {
    @Environment(\.sizes) private var sizes
    var task: String
    var answers: ReplyCard.Answers

    @Environment(PaneViewState.self) private var state
    @Environment(\.pane) private var pane
    @Environment(\.colorScheme) private var scheme
    @FocusState private var focused: Bool

    private var key: String { PaneViewState.wrongKey(task) }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            SectionLabel(answers.label)
            OptionListView(answers.options)
            if let wrong = answers.wrong {
                VStack(alignment: .leading, spacing: 4) {
                    TextField(wrong.placeholder, text: Binding(get: { state.words[key] ?? "" }, set: { state.words[key] = $0 }), axis: .vertical)
                        .font(sizes.text.body)
                        .lineLimit(2 ... 6)
                        .textFieldStyle(.plain)
                        .focused($focused)
                        .writes(focused)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 10)
                        .frame(minHeight: sizes.target)
                        .background(TodayLook.bed(scheme), in: RoundedRectangle(cornerRadius: sizes.bedRadius, style: .continuous))
                        .accessibilityLabel(wrong.placeholder)
                    NoteText(wrong.note).padding(.horizontal, 6)
                }
                .transition(.unfold)
            }
            PaneButton(answers.save) {
                // What was typed under "Wrong, and why" goes with the Save, and is the view's no more.
                pane.send(.start(.saveAnswer(task: task, words: answers.wrong == nil ? nil : state.words[key])))
                state.words[key] = nil
            }
        }
    }
}

/// A reply that may have gone: it says so, shows the words, and says what
/// the last look at the thread found. There is no field and no second
/// Send. The thread opens from here, which the core remembers; a look can
/// be made again; and where no look can tell, the owner says whether it
/// went, once they have opened the thread from this row.
struct ReplyDoubtView: View {
    @Environment(\.sizes) private var sizes
    var doubt: ReplyCard.Doubt
    /// Where it went, if it went.
    var goes: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            VStack(alignment: .leading, spacing: 4) {
                Text(doubt.line).font(sizes.text.bodyStrong).foregroundStyle(.cautionWords)
                    .fixedSize(horizontal: false, vertical: true)
                QuotationView(doubt.text)
                if let goes { NoteText(goes) }
            }
            if let note = doubt.note {
                HStack(alignment: .center, spacing: 8) {
                    if doubt.checking { ProgressView().controlSize(.small) }
                    NoteText(note)
                }
            }
            // What the owner wrote there since, which the look could not tell from this reply.
            ForEach(doubt.unmatched) { ReplyLineView(line: $0) }
            WrapLayout(spacing: sizes.betweenButtons) {
                // It opens the thread and tells the core the owner went: their own word rests on that.
                if let open = doubt.open { PaneButton(open) }
                if let check = doubt.check { PaneButton(check).disabled(doubt.checking) }
                if doubt.ask == nil, let notGone = doubt.notGone { PaneButton(notGone) }
            }
            if let ask = doubt.ask {
                VStack(alignment: .leading, spacing: 6) {
                    Text(ask).font(sizes.text.bodyStrong).foregroundStyle(.ink)
                        .fixedSize(horizontal: false, vertical: true)
                    WrapLayout(spacing: sizes.betweenButtons) {
                        if let went = doubt.went { PaneButton(went) }
                        if let notGone = doubt.notGone { PaneButton(notGone) }
                    }
                }
            }
        }
    }
}

/// A reply that went: when, where to, and the way to the message.
struct ReplySentView: View {
    var sent: String
    var goes: String?
    var link: SourceLink?

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            SavedLine(sent)
            if let goes { NoteText(goes) }
            if let link { SourceLinksView(links: [link]) }
        }
    }
}

// MARK: The brief

/// The brief for an agent session: what the session is started with,
/// shown before anything is started, with what the owner adds to every
/// brief marked as theirs under it. "Start a session" opens a draft at the
/// host with that text in it, and "Copy the brief" puts it on the
/// clipboard and says so. Nothing runs until the owner sends it there.
///
/// It is drawn as the content of the card it stands on, in no box of its
/// own: its opening sentences as words; what the task was made from as a
/// quotation, under the line that says whose words they are; its links as
/// the buttons every link is; then what the owner adds to every brief.
/// What is handed over is the text (`SessionBrief.prompt`), which says the
/// same and holds the marks a plain text needs, a mark before each quoted
/// line and each address written out: those are not drawn as words. The
/// task's name, which the card's title says, is not said again here.
struct SessionBriefView: View {
    @Environment(\.sizes) private var sizes
    var brief: SessionBrief
    /// False behind a line that named it already.
    var labelled = true

    @Environment(\.copyText) private var copyText
    @Environment(\.pane) private var pane
    @State private var copied: Bool

    /// - Parameter copied: the line that says it was copied is drawn, for a gallery.
    init(brief: SessionBrief, labelled: Bool = true, copied: Bool = false) {
        self.brief = brief
        self.labelled = labelled
        _copied = State(initialValue: copied)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if labelled { SectionLabel(brief.label) }
            if brief.opening.isEmpty {
                // A brief that names no parts is its words, as they are.
                words(brief.brief)
            } else {
                words(brief.opening)
                if !brief.over.isEmpty || brief.quote != nil {
                    VStack(alignment: .leading, spacing: 6) {
                        ForEach(brief.over, id: \.self) { line in
                            Text(line).font(sizes.text.footnote.weight(.medium)).foregroundStyle(.inkSecond)
                                .multilineTextAlignment(.leading)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                        if let quote = brief.quote { QuotationView(quote) }
                    }
                }
                if !brief.links.isEmpty { SourceLinksView(links: brief.links) }
            }
            if let recipe = brief.recipe {
                VStack(alignment: .leading, spacing: 3) {
                    Text(recipe.label).font(sizes.text.sectionLabel).foregroundStyle(.inkSecond)
                    words(recipe.text)
                }
            }
            WrapLayout(spacing: sizes.betweenButtons) {
                if let start = brief.start { PaneButton(start) }
                PaneButton(brief.copy) {
                    pane.copy(brief.prompt, then: brief.copy, to: copyText)
                    withAnimation(.snappy(duration: 0.2)) { copied = true }
                }
            }
            if copied { SavedLine(brief.copied).transition(.unfold) }
            NoteText(brief.note)
        }
        // Where Start a session is taken: its text is read from its first line.
        .startPlace(.brief(brief.id), edge: .top)
    }

    /// Words of the brief as they are sent: every character, with no Markdown drawn.
    private func words(_ text: String) -> some View {
        Text(verbatim: text)
            .font(sizes.text.body)
            .foregroundStyle(.ink)
            .multilineTextAlignment(.leading)
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
            .textSelection(.enabled)
    }
}

/// The brief of a task whose first step it is not: one line among the
/// card's lines that opens in place to the brief.
struct SessionBriefDoor: View {
    var brief: SessionBrief
    /// What keeps this line open or closed.
    var id: String

    @Environment(PaneViewState.self) private var state
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let open = state.isOpen(id)
        VStack(alignment: .leading, spacing: 0) {
            Button {
                state.toggle(id)
            } label: {
                DoorHead(label: brief.title, open: open)
            }
            .buttonStyle(.plain)
            .accessibilityHint(open ? "Closes the brief" : "Shows the brief in place")
            if open { SessionBriefView(brief: brief, labelled: false).padding(.bottom, 10).transition(.unfold) }
        }
        .overlay(alignment: .top) { Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5) }
    }
}

// MARK: Coming back, and who has it

/// "You opened this at 11:42": the owner went to the thing's place from
/// here. One quiet line, with the arrow of a link that opens elsewhere.
struct OpenedMarkView: View {
    @Environment(\.sizes) private var sizes
    var mark: OpenedMark

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Image(systemName: Symbol.leaves.systemName).font(sizes.font(.caption, weight: .bold)).foregroundStyle(.inkSecond)
                .accessibilityHidden(true)
            Text(mark.line).font(sizes.text.footnote.weight(.medium)).foregroundStyle(.inkSecond)
                .fixedSize(horizontal: false, vertical: true)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
    }
}

/// Who has a task now, while it is not with the owner: "Waiting on Dana
/// since Thu 3 Dec", and beside it "Give it to me", which takes it back at
/// once; or the session that has it.
struct HoldingLineView: View {
    @Environment(\.sizes) private var sizes
    var line: String
    var give: ButtonPresentation?

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(alignment: .center, spacing: sizes.betweenButtons) {
                words(limit: 1)
                Spacer(minLength: 0)
                if let give { PaneButton(give, small: true) }
            }
            VStack(alignment: .leading, spacing: 2) {
                words(limit: nil)
                if let give { PaneButton(give, small: true) }
            }
        }
    }

    private func words(limit: Int?) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Image(systemName: Glyph.away.systemName).font(sizes.font(.footnote, weight: .semibold)).foregroundStyle(.inkSecond)
                .accessibilityHidden(true)
            Text(line).font(sizes.text.bodyStrong).foregroundStyle(.ink)
                .multilineTextAlignment(.leading)
                .lineLimit(limit)
                .fixedSize(horizontal: false, vertical: limit == nil)
        }
        .accessibilityElement(children: .combine)
    }
}

// MARK: A session

/// The tasks a session works on, each a line that opens the task's page.
/// A line of a list of things draws no arrow for that: it is its name,
/// after the mark of what it is.
struct HeldTasksView: View {
    @Environment(\.sizes) private var sizes
    var label: String
    var tasks: [SessionRow.Held]

    @Environment(\.pane) private var pane

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            SectionLabel(label)
            ForEach(tasks) { task in
                Button {
                    pane.open(task.page)
                } label: {
                    HStack(alignment: .firstTextBaseline, spacing: sizes.list.gap) {
                        FirstLineMark(width: MarkSize.chip.glyphBox(sizes), font: sizes.text.bodyStrong) { GlyphView(glyph: .task, size: .chip) }
                        Text(task.title).font(sizes.text.bodyStrong).foregroundStyle(.ink)
                            .multilineTextAlignment(.leading)
                            .lineLimit(2)
                            .fixedSize(horizontal: false, vertical: true)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .frame(minHeight: sizes.target)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityHint("Opens its page")
            }
        }
    }
}

/// An agent session, opened in the day: where it runs, what it asked or
/// the end of its last answer as a quotation, the tasks it works on, and
/// the button that opens it at its host.
struct SessionCardView: View {
    var card: SessionRow

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if let place = card.place { NoteText(place) }
            if let said = card.question ?? card.last { QuotationView(said) }
            if !card.tasks.isEmpty { HeldTasksView(label: card.tasksLabel, tasks: card.tasks) }
            if let open = card.open { PaneButton(open) }
        }
    }
}

// MARK: What was sent

/// "Sent from Today in your name, 2", in the close: every receipt of the
/// day, each with its words as a quotation, where it went, how it was
/// approved, how it stands, and the way to the message.
struct SentSectionView: View {
    @Environment(\.sizes) private var sizes
    var section: SentSection

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            SectionLabel(section.title)
            ForEach(section.lines) { line in
                VStack(alignment: .leading, spacing: 3) {
                    QuotationView(line.text)
                    if let goes = line.goes { NoteText(goes) }
                    NoteText(line.approved)
                    ViewThatFits(in: .horizontal) {
                        HStack(alignment: .center, spacing: sizes.betweenChips) {
                            status(line)
                            Spacer(minLength: 0)
                            // The line is taken only where both have room: the link keeps its word on it.
                            if let link = line.link { SourceLinksView(links: [link], quiet: true).fixedSize() }
                        }
                        VStack(alignment: .leading, spacing: 0) {
                            status(line)
                            if let link = line.link { SourceLinksView(links: [link], quiet: true) }
                        }
                    }
                }
            }
        }
    }

    /// How it stands. Only one that went has the tick of a thing done.
    @ViewBuilder private func status(_ line: ReceiptLine) -> some View {
        switch line.state {
        case .sent: SavedLine(line.status)
        case .doubt: Text(line.status).font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.cautionWords)
        case .notSent: Text(line.status).font(sizes.text.footnote.weight(.medium)).foregroundStyle(.urgentWords)
        case .sending: Text(line.status).font(sizes.text.footnote.weight(.medium)).foregroundStyle(.inkSecond)
        }
    }
}
