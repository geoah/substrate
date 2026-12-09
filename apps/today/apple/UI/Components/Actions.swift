import SubstrateUI
import SwiftUI
import TodayCore

/// What a view of the pane can do: send a command, open a page, open an
/// address outside the app. Views decide nothing themselves; a drawing has
/// actions that go nowhere.
struct PaneActions: Sendable {
    var send: @MainActor @Sendable (TodayCommand) -> Void = { _ in }
    var open: @MainActor @Sendable (TodayRoute) -> Void = { _ in }
    var openURL: @MainActor @Sendable (String) -> Void = { _ in }
    /// Opens a conversation in the chat's own screen, sending the words
    /// given once it is open. Nil where there is no such screen (a drawing,
    /// a fixture): what is typed then goes to the assistant from the core,
    /// and is answered in place.
    var chat: (@MainActor @Sendable (ChatDoor, String?) -> Void)?
    /// Opens a conversation with pre-populated draft text in the composer without auto-sending.
    var draftChat: (@MainActor @Sendable (ChatDoor, String) -> Void)?
    /// The assistant is asked about one thing, from its box.
    @MainActor func ask(_ subject: MossSubject, _ text: String) { send(.ask(subject, text)) }

    /// Opens Moss chat pre-loaded with draft prompt text (falling back to `chat` when `draftChat` is unset).
    @MainActor func openChatDraft(_ door: ChatDoor, prompt: String) {
        if let draftChat {
            draftChat(door, prompt)
        } else {
            chat?(door, prompt)
        }
    }

    /// Does what a button says, all of it: sends its command, opens its
    /// page, opens its address. One button may say two: "Open the thread",
    /// on a reply that may have gone, opens the thread and tells the core
    /// the owner went, which their own word about the reply then rests on.
    @MainActor func perform(_ button: ButtonPresentation) {
        if let command = button.command { send(command) }
        if let route = button.opens { open(route) }
        if let url = button.url { openURL(url) }
    }

    /// "Copy and open", and "Copy the brief": the words go to the
    /// clipboard first, then the button does what it says.
    @MainActor func copy(_ text: String, then button: ButtonPresentation, to clipboard: @MainActor (String) -> Void) {
        clipboard(text)
        perform(button)
    }
}

/// What draws a conversation with the assistant: the chat's own screen,
/// which the app's shell hands in. A drawing has none. The screen has a bar
/// and no navigation stack of its own: the day's screen puts it in one.
struct ChatScreen {
    /// - Parameters:
    ///   - door: the conversation, and its thread where it has one.
    ///   - take: asked once the conversation is there to send to, for the
    ///     words to send as it opens. They are handed over once: a screen
    ///     made for the same conversation afterwards (the window changed
    ///     its columns) is given none, so nothing is said twice.
    ///   - close: closes the screen; nil where it is a column of the day's
    ///     screen showing the day's own conversation, which is never closed.
    ///   - writes: the screen was opened to write in, so the field of a
    ///     conversation with nothing in it yet takes the keyboard. False
    ///     for a column nothing opened (the day's conversation, there each
    ///     time the app is) and for one a question opened, whose answer is
    ///     what is read: the keyboard stays off the day beside it.
    ///   - bound: the thread the conversation is in, once it has one.
    var make:
        @MainActor (
            _ door: ChatDoor,
            _ take: @escaping @MainActor () -> String?,
            _ takeDraft: @escaping @MainActor () -> String?,
            _ close: (() -> Void)?,
            _ writes: Bool,
            _ bound: @escaping (String) -> Void
        ) -> AnyView
}

extension EnvironmentValues {
    @Entry var pane = PaneActions()
    /// False where glass cannot be drawn (a gallery's offscreen window): the
    /// strip and the field are then a translucent fill.
    @Entry var drawsGlass = true
    /// What each icon button is called, from the presentation.
    @Entry var words = ControlWords()
    /// A tick's side where it is drawn smaller than a row's: a step's.
    /// Its target stays a whole one, by its shape (`touchTarget`).
    @Entry var tickSide: CGFloat?
    /// The ground the screen stands on, so an edge can fade into it.
    @Entry var ground = Ground.working
    /// The chat's own screen, where the app has one.
    @Entry var chatScreen: ChatScreen?
    /// Whether a conversation may stand in a column of its own beside the
    /// day, where the window has the room (`DayColumns`). A drawing of the
    /// columns sets it, so they can be drawn on a Mac.
    @Entry var chatColumn = DayColumns.chatHasColumn
}

/// A button as the core presents it: its role's shape, its glyph before
/// the word, a right chevron after it when it opens a page. A tap sends its
/// command, opens its page, or opens its address.
struct PaneButton: View {
    var button: ButtonPresentation
    /// Inside a tinted box, where the quiet fill would not show.
    var onTint = false
    /// Lower, with the same target: the bar's Projects, a line's Open.
    var small = false
    /// A button that stands beside a wide one, at its height: Skip.
    var beside = false

    /// What a tap does in place of the button's own command, where the
    /// view has another way to do the same thing: a question the chat's
    /// screen is opened with.
    var instead: (() -> Void)?

    @Environment(\.pane) private var pane
    /// Absent where a button is drawn outside the day's screen.
    @Environment(PaneViewState.self) private var state: PaneViewState?
    @State private var asking = false

    init(_ button: ButtonPresentation, onTint: Bool = false, small: Bool = false, beside: Bool = false, instead: (() -> Void)? = nil) {
        self.button = button
        self.onTint = onTint
        self.small = small
        self.beside = beside
        self.instead = instead
    }

    var body: some View {
        // A control that finishes something does not act at once: after its
        // tap it is a countdown and the way back, for its own command only.
        // The other way of finishing the same thing waits meanwhile.
        if let key = button.command?.finishing, let state, let waiting = state.waiting(key) {
            if waiting == button.command {
                FinishingControl(button: button, key: key, kind: kind, small: small)
            } else {
                plain.disabled(true)
            }
        } else if let key = button.command?.immediateKey, let state, let pending = state.waiting(key) {
            if pending == button.command {
                if button.iconOnly, let glyph = button.glyph {
                    IconButton(glyph, label: button.spoken, small: small, look: .filled, action: {})
                        .disabled(true)
                } else {
                    plain.disabled(true)
                }
            } else {
                plain.disabled(true)
            }
        } else {
            plain.disabled(!button.enabled)
        }
    }

    @ViewBuilder private var plain: some View {
        if button.iconOnly, button.glyph == .done {
            // A tick is no icon in a tinted circle: empty while its thing is open, filled once it is finished.
            TickButton(label: button.spoken, done: button.role == .primary, part: button.part, action: act)
        } else if button.iconOnly, let glyph = button.glyph {
            IconButton(glyph, label: button.spoken, small: small, look: button.role == .primary ? .filled : .quiet, action: act)
        } else {
            Button(action: act) {
                ButtonWord(text: button.title, glyph: button.wordGlyph, opensPage: button.opens != nil)
            }
            .buttonStyle(.today(kind))
            .said(button.said)
        }
    }

    /// One of three looks (`TodayButtonStyle`): the core's `quiet` is a
    /// secondary button as its `secondary` is, since a card has no fourth.
    private var kind: TodayButtonStyle.Kind {
        switch button.role {
        case .primary: button.wide ? .wide : .primary
        case .secondary, .quiet: small ? .small : (onTint ? .onTint : (beside ? .beside : .secondary))
        case .destructive: .destructive
        }
    }

    private func act() {
        if let instead { return instead() }
        pane.perform(button)
    }
}

/// The menu behind a long press on a task's row, wherever it is drawn (a
/// row of the day, a line of the page of every open task, a line of a
/// project's page): the system's own menu, which a right click opens on a
/// Mac, with each entry the core gives, in its order. A row of Next offers
/// its first step first, in the step's own words ("Answer Lena", "Start a
/// session", "Open in Slack"): a closed row has no button for it. An entry
/// does what its button says; one that closes the row is a finish, so it
/// waits in the row's tick's place where the same control takes it back,
/// and nothing asks to confirm. Where the row has more to do for an entry
/// than the entry says (a first step that is taken in the row opens the
/// row), the row says what (`perform`). A row with no entries has no menu:
/// a menu with nothing in it is not shown. The view is one shape whatever
/// the entries are, so a row whose entries come and go (it is opened, its
/// records are read) stays the same view, and is seen to change and not to
/// be put in another's place.
///
/// A row with entries is offered them wherever it stands, also where the
/// field at the bottom cuts it. The system then lifts it where it stands,
/// over the field's place, its second line and the field's words over each
/// other (found on a simulator on 3 December). Withholding the menu from a
/// row that is cut was tried and taken out: with no menu the system does
/// not take the long press, so the press fell through to the row's own
/// button and opened its page on release, which is worse than a row lifted
/// at the edge. A press that is taken where no menu is shown has to be
/// built and proved on a device.
private struct RowMenu: ViewModifier {
    var entries: [ButtonPresentation]
    /// What acting on an entry does, where the row says so. Nil does what
    /// the entry says (`PaneActions.perform`).
    var perform: (@MainActor (ButtonPresentation) -> Void)?
    @Environment(\.pane) private var pane

    func body(content: Content) -> some View {
        // One shape whatever the entries: none is a menu that produces nothing, and the system offers none for that.
        content.contextMenu {
            RowMenuEntries(entries: entries, perform: perform ?? { pane.perform($0) })
        }
    }
}

/// The same menu with what the system lifts over it drawn by the row:
/// where the menu is the long press of a part that draws nothing of its
/// own (the layer behind an opened row's head).
private struct RowMenuLifting<Lifted: View>: ViewModifier {
    var entries: [ButtonPresentation]
    var perform: (@MainActor (ButtonPresentation) -> Void)?
    @ViewBuilder var lifted: () -> Lifted
    @Environment(\.pane) private var pane

    func body(content: Content) -> some View {
        content.contextMenu {
            RowMenuEntries(entries: entries, perform: perform ?? { pane.perform($0) })
        } preview: {
            lifted()
        }
    }
}

/// The entries of a row's menu, in the order given.
private struct RowMenuEntries: View {
    var entries: [ButtonPresentation]
    var perform: @MainActor (ButtonPresentation) -> Void

    var body: some View {
        ForEach(entries, id: \.title) { entry in
            // The word drawn is the entry's; a screen reader is told whose it is. What takes something away is
            // drawn as the system draws such an entry.
            Button(entry.title, role: entry.role == .destructive ? .destructive : nil) { perform(entry) }.said(entry.said)
        }
    }
}

/// The same entries as a screen reader's actions, on the element that
/// names the row. An action is nothing drawn: it is named in full, with
/// its task (`ButtonPresentation.spoken`), as it is read out of the row's
/// own context in the list of actions. One shape whatever the entries, as
/// the menu is.
private struct RowActions: ViewModifier {
    var entries: [ButtonPresentation]
    var perform: (@MainActor (ButtonPresentation) -> Void)?
    @Environment(\.pane) private var pane

    func body(content: Content) -> some View {
        content.accessibilityActions {
            ForEach(entries, id: \.title) { entry in
                Button(entry.spoken) { (perform ?? { pane.perform($0) })(entry) }
            }
        }
    }
}

extension View {
    /// Names a control to a screen reader where its presentation says more
    /// than the word drawn (`ButtonPresentation.said`): whose Stop it is,
    /// which task a menu's entry is of. Where it says no more, the control
    /// is named by what it draws, as before.
    @ViewBuilder func said(_ said: String?) -> some View {
        if let said { accessibilityLabel(said) } else { self }
    }

    /// Gives a task's row its menu behind a long press (`RowMenu`).
    /// - Parameter perform: what acting on an entry does, where the row
    ///   has more to do for one than the entry says; nil does what each
    ///   entry says.
    func rowMenu(_ entries: [ButtonPresentation], perform: (@MainActor (ButtonPresentation) -> Void)? = nil) -> some View {
        modifier(RowMenu(entries: entries, perform: perform))
    }
    /// The same, with what the system lifts over the menu drawn by the row (`RowMenuLifting`).
    func rowMenu(
        _ entries: [ButtonPresentation], perform: (@MainActor (ButtonPresentation) -> Void)? = nil, @ViewBuilder lifted: @escaping () -> some View
    ) -> some View {
        modifier(RowMenuLifting(entries: entries, perform: perform, lifted: lifted))
    }
    /// Gives the row's own element the menu's entries as actions (`RowActions`).
    func rowActions(_ entries: [ButtonPresentation], perform: (@MainActor (ButtonPresentation) -> Void)? = nil) -> some View {
        modifier(RowActions(entries: entries, perform: perform))
    }
}

extension ButtonPresentation {
    /// The glyph before a button's word. Never the tick: a button that
    /// showed one before it was pressed read as a thing already done, and
    /// VoiceOver read it as selected. What says a thing is finished is its
    /// tick's box, filled, and the line that follows a Save.
    var wordGlyph: Glyph? { glyph == .done ? nil : glyph }
}

/// What something was made from, as buttons that leave the app: the place
/// it came from by its name, and the record itself. Each ends with the
/// arrow of a link that opens elsewhere, and says in full where it goes.
/// A link is one size wherever it is drawn (`TodayButtonStyle.Kind.link`):
/// under a card's words, under a passage the assistant quoted, and under a
/// line of a timeline.
struct SourceLinksView: View {
    @Environment(\.sizes) private var sizes
    var links: [SourceLink]
    var body: some View {
        WrapLayout(spacing: sizes.betweenChips) {
            ForEach(links) { SourceLinkButton(link: $0) }
        }
    }
}

struct SourceLinkButton: View {
    var link: SourceLink
    @Environment(\.pane) private var pane
    @Environment(\.rowStep) private var step

    var body: some View {
        Button {
            if let step, step.leaves, step.url == link.url, let command = step.command { pane.send(command) }
            pane.openURL(link.url)
        } label: {
            ButtonWord(text: link.title, glyph: .link)
        }
        .buttonStyle(.today(.link))
        .accessibilityLabel(link.label)
        .transition(.face)
    }
}

extension EnvironmentValues {
    /// The first step of the row a card is opened in, where the row has
    /// one. A closed row has no button for its step, so the opened row is
    /// where a step is taken: Answer in the reply, Start a session in the
    /// brief, and Open by the card's own link to the step's place, which
    /// then does what the step does: it opens the place and tells the core
    /// the owner went, so the row stands opened when they are back
    /// (`SourceLinksView`, `TaskCardView`). Nil outside an opened row.
    @Entry var rowStep: FirstStep?
}

/// A card's one action with what it was made from beside it: "Done" and
/// then the links, on one line where they fit and on two where they do not.
struct ActionRow: View {
    @Environment(\.sizes) private var sizes
    var action: ButtonPresentation?
    var links: [SourceLink]

    var body: some View {
        if let action, !links.isEmpty {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: sizes.betweenButtons) {
                    PaneButton(action)
                    Spacer(minLength: 0)
                    // The line is taken only where both have room: the links keep their words on it, where a
                    // stack's equal shares would cut them beside a short button.
                    SourceLinksView(links: links).fixedSize()
                }
                VStack(alignment: .leading, spacing: 8) {
                    PaneButton(action)
                    SourceLinksView(links: links)
                }
            }
        } else if let action {
            PaneButton(action)
        } else if !links.isEmpty {
            SourceLinksView(links: links)
        }
    }
}

/// A control that finishes something, after its tap and until its command
/// is sent (`Finishing`). While it counts, a tick's box has its outline
/// draining around the undo arrow and a button with a word reads "Undo"
/// over a fill that drains; a tap takes the finish back. When the count is
/// over the tick is filled and the button stays "Undo" a moment longer:
/// nothing is written until then, so a tap still takes it back. With
/// Reduce Motion nothing drains, and the state lasts as long.
struct FinishingControl: View {
    @Environment(\.sizes) private var sizes
    var button: ButtonPresentation
    var key: String
    var kind: TodayButtonStyle.Kind
    var small = false

    @Environment(PaneViewState.self) private var state
    @Environment(\.accessibilityReduceMotion) private var still
    @Environment(\.colorScheme) private var scheme
    @Environment(\.tickSide) private var tickSide
    @State private var left = 1.0

    private var phase: Finishing.Phase { state.phase(key) ?? .settled }
    private var alreadySent: Bool { state.isWritten(key) }

    /// What waits is a choice of a row's menu that closes the row without
    /// finishing its task (Won't do, Bad suggestion, Not mine): its way
    /// back keeps the undo arrow, and is never drawn as a filled tick,
    /// which says done.
    private var drops: Bool {
        if case .row = button.command { true } else { false }
    }

    var body: some View {
        Group {
            if alreadySent {
                sentControl
            } else if button.iconOnly {
                if phase == .counting || drops { ring } else { TickButton(label: "Undo", done: true, action: back) }
            } else {
                Button(action: back) {
                    // The word it stands for, unseen under "Undo": the button keeps its width.
                    ZStack {
                        ButtonWord(text: button.title, glyph: button.wordGlyph).hidden()
                        HStack(spacing: 6) {
                            Image(systemName: Symbol.undo.systemName).font(sizes.font(.footnote, weight: .bold))
                            Text("Undo")
                        }
                    }
                }
                .buttonStyle(.today(kind, left: phase == .counting ? left : 0))
            }
        }
        .onAppear(perform: run)
        .onChange(of: phase) { _, now in
            if now == .settled { left = 0 }
        }
        .accessibilityLabel(alreadySent ? button.spoken : "Undo")
        .accessibilityHint(alreadySent ? "" : "\(button.title) in a few seconds unless you undo")
    }

    /// Non-interactive settled visual shown once the command has been delivered
    /// while the next `DayEngine` presentation catches up.
    @ViewBuilder private var sentControl: some View {
        if button.iconOnly {
            let side = tickSide ?? sizes.tick
            let mark = Group {
                if drops {
                    ZStack {
                        TickMark.box(sizes, side: tickSide).fill(TodayLook.ink.color.opacity(scheme == .dark ? 0.14 : 0.08))
                        Image(systemName: button.glyph?.systemName ?? Symbol.thumbsDown.systemName)
                            .font(.system(size: sizes(12) * side / sizes.tick, weight: .bold))
                            .foregroundStyle(.inkSecond)
                    }
                    .frame(width: side, height: side)
                } else {
                    TickMark(done: true)
                }
            }
            .opacity(0.65)
            .allowsHitTesting(false)
            if tickSide != nil {
                mark.frame(maxWidth: .infinity, maxHeight: .infinity).contentShape(Rectangle())
            } else {
                mark.frame(minWidth: sizes.target, minHeight: sizes.target).contentShape(Rectangle())
            }
        } else {
            Button {
            } label: {
                ButtonWord(text: button.title, glyph: button.wordGlyph, opensPage: button.opens != nil)
            }
            .buttonStyle(.today(kind, left: 0))
            .disabled(true)
        }
    }

    /// The tick while it counts: the undo arrow in the tick's box, and the
    /// box's outline draining around it. It is the tick's own box, so the
    /// mark stays where it is from empty through the count to filled.
    private var ring: some View {
        let ink = TodayLook.ink.color
        let side = tickSide ?? sizes.tick
        return Button(action: back) {
            let mark = ZStack {
                TickMark.box(sizes, side: tickSide).fill(ink.opacity(scheme == .dark ? 0.12 : 0.07))
                TickMark.box(sizes, side: tickSide).inset(by: 1.25).trim(from: 0, to: max(0, min(1, left)))
                    .stroke(ink, style: StrokeStyle(lineWidth: 2.5, lineCap: .round))
                Image(systemName: Symbol.undo.systemName)
                    .font(.system(size: sizes(12) * side / sizes.tick, weight: .bold))
                    .foregroundStyle(.ink)
            }
            .frame(width: side, height: side)
            if tickSide != nil {
                mark.frame(maxWidth: .infinity, maxHeight: .infinity).contentShape(Rectangle())
            } else {
                mark.frame(minWidth: sizes.target, minHeight: sizes.target).contentShape(Rectangle())
            }
        }
        .buttonStyle(.plain)
    }

    private func back() { state.takeBack(key) }

    /// The drain runs for what is left of the wait. A drawing stands where
    /// its fixed instant puts it, and with Reduce Motion nothing moves.
    private func run() {
        guard phase == .counting else {
            left = 0
            return
        }
        let remains = state.left(key)
        if still {
            left = 1
            return
        }
        left = remains
        guard state.frozen == nil else { return }
        withAnimation(.linear(duration: remains * Finishing.countdown)) { left = 0 }
    }
}

/// A project named as a chip: its tile and its name. It opens the
/// project's page, so it is a button with a whole target.
struct ProjectChipView: View {
    @Environment(\.sizes) private var sizes
    var chip: ProjectChip
    @Environment(\.pane) private var pane

    var body: some View {
        Button {
            pane.open(chip.route)
        } label: {
            HStack(spacing: 6) {
                TileView(tile: chip.tile, size: .chip)
                Text(chip.name)
                    .font(sizes.text.button)
                    .foregroundStyle(.inkSecond)
                    .lineLimit(1)
                if chip.suggested { PillView(.suggested) }
            }
            .padding(.leading, 4)
            .padding(.trailing, 9)
            .frame(minHeight: 28)
            .background(TodayLook.ink.color.opacity(0.06), in: RoundedRectangle(cornerRadius: sizes.chipRadius, style: .continuous))
            .touchTargetHeight()
        }
        .buttonStyle(.plain)
        .accessibilityLabel(chip.name)
    }
}

/// A person named as a chip: the badge and what the chip says. It opens
/// the person's page.
struct PersonChipView: View {
    @Environment(\.sizes) private var sizes
    var chip: PersonChip
    @Environment(\.pane) private var pane

    var body: some View {
        Button {
            pane.open(chip.route)
        } label: {
            HStack(spacing: 6) {
                BadgeView(badge: chip.badge, size: .chip)
                Text(chip.label)
                    .font(sizes.text.button)
                    .foregroundStyle(.inkSecond)
                    .lineLimit(1)
            }
            .padding(.leading, 4)
            .padding(.trailing, 9)
            .frame(minHeight: 28)
            .background(TodayLook.ink.color.opacity(0.06), in: RoundedRectangle(cornerRadius: sizes.chipRadius, style: .continuous))
            .touchTargetHeight()
        }
        .buttonStyle(.plain)
        .accessibilityLabel(chip.label)
    }
}

/// The chips under a title: its project, who it is for, and its state
/// words, wrapping where the width runs out.
struct ChipsView: View {
    @Environment(\.sizes) private var sizes
    var chips: Chips

    var body: some View {
        if !chips.isEmpty {
            WrapLayout(spacing: sizes.betweenChips) {
                if let project = chips.project { ProjectChipView(chip: project) }
                ForEach(chips.people) { PersonChipView(chip: $0) }
                ForEach(chips.pills, id: \.self) { PillView($0).frame(minHeight: 28) }
            }
        }
    }
}

extension View {
    /// A control drawn lower than a target is still touched in a whole one.
    func touchTargetHeight() -> some View {
        contentShape(TouchTarget())
    }
}
