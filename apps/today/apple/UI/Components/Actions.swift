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
    /// The assistant is asked about one thing, from its box.
    @MainActor func ask(_ subject: MossSubject, _ text: String) { send(.ask(subject, text)) }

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
            _ door: ChatDoor, _ take: @escaping @MainActor () -> String?, _ close: (() -> Void)?, _ writes: Bool,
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
/// Mac, with each entry the core gives, in its order. An entry does what
/// its button says; one that closes the row is a finish, so it waits in
/// the row's tick's place where the same control takes it back, and
/// nothing asks to confirm. A row with no entries has no menu: a menu with
/// nothing in it is not shown. The view is one shape whatever the entries
/// are, so a row whose entries come and go (it is opened, its records are
/// read) stays the same view, and is seen to change and not to be put in
/// another's place.
///
/// On an iPhone and an iPad the system lifts the whole row where it
/// stands, under the glass of what is fixed over the scroll view. A row
/// that was cut by the field at the bottom was lifted into the field's
/// place, its second line and the field's words over each other (found on
/// a simulator on 3 December, on the last row above the field). So the
/// menu is offered only while the whole row, and a little room around it,
/// is inside the part of its scroll view that nothing fixed stands over
/// (`ClearRoom`, which the scroll view tells): a row that is cut is
/// scrolled into view first, as it is to be read. A screen reader's
/// actions (`RowActions`) are the row's wherever it stands.
private struct RowMenu: ViewModifier {
    var entries: [ButtonPresentation]
    @Environment(\.pane) private var pane
    #if os(iOS)
    @Environment(\.clearRoom) private var room
    #endif
    /// The row, with the room around it, is wholly inside what nothing
    /// fixed stands over. True where no scroll view says what that is.
    @State private var whole = true

    /// The room a lifted row needs clear of what cuts its scroll view: the
    /// system draws it a little larger than it stands.
    static let clear: CGFloat = 8

    func body(content: Content) -> some View {
        // One shape whatever the entries and wherever the row stands: no entry, and a row that is cut, are a menu
        // that produces nothing, and the system offers none for that.
        measured(content).contextMenu {
            if whole { RowMenuEntries(entries: entries, pane: pane) }
        }
    }

    /// The row, told whether it stands whole in its scroll view's clear
    /// room. Read from where it is drawn, each time it moves: a row that
    /// is cut when the screen is first drawn is known to be, with nothing
    /// scrolled.
    @ViewBuilder private func measured(_ content: Content) -> some View {
        #if os(iOS)
        let (room, clear) = (room, Self.clear)
        content.onGeometryChange(for: Bool.self) { proxy in
            guard let room else { return true }
            let frame = proxy.frame(in: .global)
            return frame.minY - clear >= room.top && frame.maxY + clear <= room.bottom
        } action: { stands in
            whole = stands
        }
        #else
        content
        #endif
    }
}

/// The same menu with what the system lifts over it drawn by the row:
/// where the menu is the long press of a part that draws nothing of its
/// own (the layer behind an opened row's head).
private struct RowMenuLifting<Lifted: View>: ViewModifier {
    var entries: [ButtonPresentation]
    @ViewBuilder var lifted: () -> Lifted
    @Environment(\.pane) private var pane

    func body(content: Content) -> some View {
        content.contextMenu {
            RowMenuEntries(entries: entries, pane: pane)
        } preview: {
            lifted()
        }
    }
}

/// The entries of a row's menu, in the order given.
private struct RowMenuEntries: View {
    var entries: [ButtonPresentation]
    var pane: PaneActions

    var body: some View {
        ForEach(entries, id: \.title) { entry in
            // The word drawn is the entry's; a screen reader is told whose it is. What takes something away is
            // drawn as the system draws such an entry.
            Button(entry.title, role: entry.role == .destructive ? .destructive : nil) { pane.perform(entry) }.said(entry.said)
        }
    }
}

#if os(iOS)
/// The part of a scroll view that nothing fixed stands over, down the
/// window: from under what is fixed at its top (the status bar, a page's
/// bar) to over what is fixed at its bottom (the field, the lines of the
/// replies on their way, a page's Save, the keyboard). What is scrolled
/// outside it is drawn under those, through their glass.
struct ClearRoom: Equatable, Sendable {
    var top: CGFloat
    var bottom: CGFloat
}

extension EnvironmentValues {
    /// The clear room of the scroll view a view stands in (`ClearRoom`),
    /// where that scroll view tells it (`tellsClearRoom`).
    @Entry var clearRoom: ClearRoom?
}

/// Tells what a scroll view holds its clear room: its own frame less what
/// its safe area keeps at the top and at the bottom, which is where every
/// bar, field and keyboard over it is counted.
private struct TellsClearRoom: ViewModifier {
    var over: CGFloat
    @State private var room: ClearRoom?

    func body(content: Content) -> some View {
        let over = over
        content
            .onGeometryChange(for: ClearRoom.self) { proxy in
                let frame = proxy.frame(in: .global)
                let insets = proxy.safeAreaInsets
                return ClearRoom(top: (frame.minY + insets.top + over).rounded(), bottom: (frame.maxY - insets.bottom).rounded())
            } action: { told in
                room = told
            }
            .environment(\.clearRoom, room)
    }
}
#endif

extension View {
    /// On a scroll view that holds rows with a menu: tells them the part
    /// of it that nothing fixed stands over (`ClearRoom`), so a row is
    /// lifted only where it stands clear (`RowMenu`).
    /// - Parameter over: what stands fixed over the scroll view's top and
    ///   is no part of its safe area: the bar's row over a page in a column.
    @ViewBuilder func tellsClearRoom(over: CGFloat = 0) -> some View {
        #if os(iOS)
        modifier(TellsClearRoom(over: over))
        #else
        self
        #endif
    }
}

/// The same entries as a screen reader's actions, on the element that
/// names the row. An action is nothing drawn: it is named in full, with
/// its task (`ButtonPresentation.spoken`), as it is read out of the row's
/// own context in the list of actions. One shape whatever the entries, as
/// the menu is.
private struct RowActions: ViewModifier {
    var entries: [ButtonPresentation]
    @Environment(\.pane) private var pane

    func body(content: Content) -> some View {
        content.accessibilityActions {
            ForEach(entries, id: \.title) { entry in
                Button(entry.spoken) { pane.perform(entry) }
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
    func rowMenu(_ entries: [ButtonPresentation]) -> some View { modifier(RowMenu(entries: entries)) }
    /// The same, with what the system lifts over the menu drawn by the row (`RowMenuLifting`).
    func rowMenu(_ entries: [ButtonPresentation], @ViewBuilder lifted: @escaping () -> some View) -> some View {
        modifier(RowMenuLifting(entries: entries, lifted: lifted))
    }
    /// Gives the row's own element the menu's entries as actions (`RowActions`).
    func rowActions(_ entries: [ButtonPresentation]) -> some View { modifier(RowActions(entries: entries)) }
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
    /// Under a line of a timeline, where there is a pair under every line.
    /// It no longer changes how a link is drawn: a link has one size.
    var quiet = false

    @Environment(\.pane) private var pane

    var body: some View {
        HStack(spacing: sizes.betweenChips) {
            ForEach(links) { link in
                Button {
                    pane.openURL(link.url)
                } label: {
                    HStack(spacing: 5) {
                        Text(link.title).lineLimit(1)
                        Image(systemName: Symbol.leaves.systemName).font(sizes.font(.caption, weight: .bold))
                    }
                }
                .buttonStyle(.today(.link))
                .accessibilityLabel(link.label)
                .transition(.face)
            }
        }
    }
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

    /// What waits is a choice of a row's menu that closes the row without
    /// finishing its task (Won't do, Bad suggestion, Not mine): its way
    /// back keeps the undo arrow, and is never drawn as a filled tick,
    /// which says done.
    private var drops: Bool {
        if case .row = button.command { true } else { false }
    }

    var body: some View {
        Group {
            if button.iconOnly {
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
        .accessibilityLabel("Undo")
        .accessibilityHint("\(button.title) in a few seconds unless you undo")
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
