import SubstrateScreens
import SubstrateUI
import SwiftUI
import TodayCore

#if os(macOS)
import AppKit
#elseif canImport(UIKit)
import UIKit
#endif

/// The app's whole screen from one presentation: the pane on its ground,
/// the page a route names in its place, and the field fixed at the bottom.
/// A window with the room draws more beside the day, in the arrangement
/// the device chose (`Arrangement`). Either the conversation with the
/// assistant in a column of its own, and with more room still the
/// projects, or the open page, between the two (`DayColumns`). Or the page
/// of what is selected in Next beside the day, and with more room still
/// Next, that page and Today side by side (`NextColumns`). Navigation
/// is the screen's own: a path of routes, one level deep in what it shows,
/// with back returning to where it was.
struct DayScreen<Notices: View>: View {
    var app: TodayPresentation
    /// What a view may do. A drawing's go nowhere.
    var send: @MainActor @Sendable (TodayCommand) -> Void
    var openSettings: (() -> Void)?
    @ViewBuilder var notices: () -> Notices

    /// What the views keep to themselves, the pages opened among it.
    @State private var state: PaneViewState
    /// What this window's island has open: its tab, the record beside it, the palette, the focus. One a window.
    @State private var nav: IslandNav
    /// How many columns the island has now (`Island.columns`), for what a tap opens (`actions`).
    @State private var currentColumns = 1
    /// How many pages from the horizontal strip (`Now`, `Tasks`, `Updates`) fit beside any docked panel.
    @State private var currentVisibleTabColumns = 1
    /// Scroll position binding for the horizontal `[Now, Tasks, Updates]` pager strip.
    @State private var scrollPosition = ScrollPosition(id: IslandTab.now)
    /// Target page during a programmatic tab scroll so intermediate pages don't fight the lens.
    @State private var programmaticScrollTarget: IslandTab?
    /// Single focus owner shared across bottom text fields inside `IslandSheetFrame`.
    @FocusState private var sheetInputFocused: Bool
    #if os(iOS)
    @State private var compactSheetDetent: PresentationDetent = .medium
    #endif
    @AppStorage("island.tasks.scope") private var projectScope: IslandScope = .all
    @AppStorage(Island.blurBackdropKey) private var blurPanelBackdrop = true
    @Environment(\.colorScheme) private var system
    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.accessibilityReduceMotion) private var reduced
    /// The links the app was opened with; none where a gallery draws.
    @Environment(OpenedLinks.self) private var links: OpenedLinks?
    /// The chat's own screen; none where a gallery draws.
    @Environment(\.chatScreen) private var chatScreen
    @Environment(\.chatColumn) private var chatColumn
    /// What a wide window draws beside the day.
    @Environment(\.arrangement) private var arrangement
    @Environment(\.sizes) private var sizes
    /// Whether the app is still fetching data in the background.
    private let isSyncing: Bool
    /// Whether the app always uses the Island UI (`RootView`); legacy tests default to reading `Island.key`.
    private let alwaysIsland: Bool
    /// Legacy defaults storage toggle preserved only for older multi-column layout tests.
    @AppStorage(Island.key) private var island = true
    private var usesIsland: Bool { alwaysIsland || island }
    /// The conversation that was asked for: over the day as a sheet where
    /// the day has the window to itself; in the conversation's column where
    /// there is one, in place of the day's own until it is closed; and as a
    /// card over the last column where the arrangement leads with Next.
    @State private var asking: Asking?
    /// A conversation that was asked for has a place beside the day (a
    /// column of its own, or the last column it stands over), so no sheet
    /// stands over the day.
    @State private var chatBeside = false
    /// A conversation that was asked for stands over the page column: the
    /// last of two, where the arrangement leads with Next.
    @State private var chatOverPage = false
    /// The conversation's card is on the screen (`chatCard`): one was asked
    /// for where it has a card, and nothing stands in the way of making
    /// the card's navigation stack (`card`).
    @State private var carded: Bool
    #if os(iOS)
    /// The keyboard is up, or on its way down.
    @State private var keyboardUp = false
    /// A conversation's card waits for the keyboard to have gone.
    @State private var cardWaits = false
    #endif
    /// How tall the day's bar is with what stands above it, as it was laid
    /// out: in a window with more than one column, every column's first
    /// card stands under that much room, in both arrangements. Nil until
    /// the bar is laid out.
    @State private var barRoom: CGFloat?
    /// Whoever holds the screen put something over the whole window, and
    /// says so: Settings' sheet.
    @Environment(\.covered) private var under
    /// The screen has been drawn once: the cards on it have said which
    /// sends they show (`sendLines`).
    @State private var settled = false
    /// The lines of the replies on their way are seen to arrive and to
    /// leave: from the drawing after the one in which the screen settled.
    @State private var linesMove = false
    /// How tall the day's own field stands at its bottom, with what is
    /// said over it: the room the day keeps there while a page covers it
    /// and its field is not drawn (`day`).
    @State private var fieldRoom: CGFloat = 0

    /// A conversation opened from the field or from a thing's box: which,
    /// and the words to send as it opens, until they are sent.
    private struct Asking: Identifiable {
        let id = UUID()
        var door: ChatDoor
        var message: String?
        var autoSend: Bool
        /// It was opened with no words to send: to write in.
        let writes: Bool

        init(door: ChatDoor, message: String?, autoSend: Bool = true) {
            self.door = door
            self.message = message
            self.autoSend = autoSend
            writes = message == nil || !autoSend
        }
    }

    /// - Parameters:
    ///   - path: the pages open at first, for a gallery that draws one.
    ///   - opened: what is opened in place at first, likewise.
    ///   - showsDone: whether what is done is shown, for a gallery; nil is
    ///     the choice the device kept.
    ///   - folded: what is folded away, for a gallery; nil is what the
    ///     device kept.
    ///   - finishing: finishes that began at an instant, drawn at another
    ///     with no clock running, for a gallery.
    ///   - selected: the row of Next that is selected at first, as the day
    ///     names it ("row:task:t-vendor"), for a gallery.
    ///   - asking: the conversation open at first, for a gallery.
    ///   - seeking: the part of a page that a first step asked for, for a
    ///     gallery: the page is drawn with that part brought into view.
    ///   - writing: a field of a card holds the keyboard, for a gallery:
    ///     the day's own field has stepped aside.
    ///   - screen: what the views keep to themselves, where whoever holds
    ///     the screen keeps it: the app's root does, so a sheet it puts
    ///     over the window (Settings) says the same of a send as the
    ///     screen under it. Nil makes the screen's own, from the
    ///     parameters before this one, which a given one leaves unread.
    init(
        app: TodayPresentation, path: [TodayRoute] = [], opened: Set<String> = [], showsDone: Bool? = nil, folded: Set<String>? = nil,
        finishing: (commands: [TodayCommand], began: Date, at: Date)? = nil, selected: String? = nil, asking: ChatDoor? = nil,
        seeking: StartPart? = nil, writing: Bool = false, screen: PaneViewState? = nil, alwaysIsland: Bool = false,
        isSyncing: Bool = false, focusStore: UserDefaults? = nil,
        send: @escaping @MainActor @Sendable (TodayCommand) -> Void = { _ in }, openSettings: (() -> Void)? = nil,
        @ViewBuilder notices: @escaping () -> Notices
    ) {
        self.app = app
        self.alwaysIsland = alwaysIsland
        self.isSyncing = isSyncing
        self.send = send
        self.openSettings = openSettings
        self.notices = notices
        let state = screen ?? PaneViewState(showsDone: showsDone, folded: folded)
        if screen == nil {
            state.path = path
            state.opened = opened
            state.selected = selected
            state.seek(seeking)
            state.writing = writing
            if let finishing {
                for command in finishing.commands { state.draw(command, began: finishing.began, at: finishing.at) }
            }
        }
        _state = State(initialValue: state)
        _nav = State(initialValue: IslandNav(storage: focusStore))
        _asking = State(initialValue: asking.map { Asking(door: $0, message: nil) })
        // A screen first drawn with a conversation open has its card from its first drawing.
        _carded = State(initialValue: asking != nil)
    }

    var body: some View {
        let core = usesIsland ? islandGeometryBody() : legacyGeometryBody()
        return applyDayModifiers(to: core)
    }

    private func islandGeometryBody() -> AnyView {
        AnyView(
            GeometryReader { proxy in
                islandGeometryContent(
                    width: proxy.size.width,
                    availableHeight: proxy.size.height,
                    windowHeight: proxy.size.height + proxy.safeAreaInsets.top + proxy.safeAreaInsets.bottom
                )
            }
        )
    }

    private func islandGeometryContent(width: CGFloat, availableHeight: CGFloat, windowHeight: CGFloat) -> AnyView {
        let islandMetrics = IslandLayoutMetrics(width: width)
        let hasPopup = !usesCompactNativeSheet && nav.sheet != nil
        let stack = AnyView(
            ZStack {
                // One ground under every column: the conversation stands on it as a card, as a page does, and
                // the window is one place from edge to edge.
                GroundView(ground: app.pane.ground)
                islandContent(metrics: islandMetrics)
                    .blur(radius: hasPopup && blurPanelBackdrop ? 7 : 0)
                    .allowsHitTesting(!hasPopup)
                    .animation(reduced ? .easeOut(duration: 0.15) : .easeInOut(duration: 0.2), value: hasPopup && blurPanelBackdrop)
            }
            .overlay(alignment: .bottom) {
                islandBottomOverlay(metrics: islandMetrics, availableHeight: availableHeight)
            }
        )
        return applyIslandGeometryModifiers(to: stack, metrics: islandMetrics, windowHeight: windowHeight)
    }

    private func applyIslandGeometryModifiers(to base: AnyView, metrics: IslandLayoutMetrics, windowHeight: CGFloat) -> AnyView {
        let environmentStep = AnyView(
            base
                .environment(\.islandColumns, metrics.columns)
                .onChange(of: metrics.columns, initial: true) { _, count in currentColumns = count }
                .onChange(of: metrics.visibleTabColumns, initial: true) { _, newVisible in
                    currentVisibleTabColumns = newVisible
                    let target = Island.targetLeadingTab(for: nav.tab, current: nav.leadingTab, visible: newVisible)
                    let hadPosition = scrollPosition.viewID(type: IslandTab.self) != nil
                    scrollToTab(target, animated: hadPosition)
                }
                // Light or dark is the ground's to say, for every column and overlay sheet: cards and sheets stay dark
                // on the closing ground whatever the system's mode.
                .environment(\.colorScheme, app.pane.ground.scheme(in: system))
                // The ground spans the window's whole height: what is fixed over the day draws it as it lies there.
                .environment(\.windowHeight, windowHeight)
        )
        let shortcutStep = AnyView(
            environmentStep
                .background { islandShortcuts }
                #if os(macOS)
            .modifier(IslandEscapeMonitor(active: nav.sheet != nil) { nav.handleEscape() })
                #endif
        )
        return AnyView(
            shortcutStep
                // Under a conversation's or compact Island sheet nothing of the window is seen: a reply's card
                // shows its send to nobody while the sheet hosts `SendLinesOver`.
                .covered(sheetAsking.wrappedValue != nil || compactSheetPresented.wrappedValue)
                // Every card of the first drawing has appeared, and said which send it shows.
                .onAppear {
                    settled = true
                    if let asking, nav.sheetStack.isEmpty {
                        nav.openSheet(.chat(id: asking.id))
                    }
                }
                .onChange(of: settled) { _, _ in linesMove = true }
                .onChange(of: nav.selectedRoute) { _, route in
                    if let route { send(.opened(route)) }
                }
        )
    }

    private func legacyGeometryBody() -> AnyView {
        let page = state.path.last.map { app.page($0) }
        // The rows of the things to work on that have a page: what the page column holds where the arrangement
        // leads with Next, whatever the window's columns, and in the other one the row whose page stands beside
        // the day.
        let rows = PageColumn.entries(of: app.pane)
        let entries = arrangement == .next ? rows : []
        let column = arrangement == .next ? PageColumn.of(path: state.path, selected: state.selected, entries: entries) : PageColumn()
        let beside = column.route.map { app.page($0) }
        // The room the day's bar takes above what stands under it: every column beside the day begins under as
        // much, in both arrangements. Until the bar is laid out, the room a bar of one line takes.
        let lead = (barRoom ?? sizes.target) + sizes.gap
        let core = AnyView(
            GeometryReader { proxy in
                legacyGeometryContent(
                    width: proxy.size.width,
                    windowHeight: proxy.size.height + proxy.safeAreaInsets.top + proxy.safeAreaInsets.bottom,
                    lead: lead, page: page, rows: rows, entries: entries, column: column, beside: beside
                )
            }
        )
        return applyLegacyAnimation(to: core, page: page, beside: beside)
    }

    private func applyLegacyAnimation(to base: AnyView, page: PagePresentation?, beside: PagePresentation?) -> AnyView {
        // In legacy mode, what the day changes by itself moves as what a tap changes does (`Motion`).
        AnyView(
            base.animation(
                app.writing ? nil : Motion.panel(still: reduced),
                value: Drawn(pane: app.pane, page: page, beside: beside, notices: app.notices)
            )
        )
    }

    private func legacyGeometryContent(
        width: CGFloat, windowHeight: CGFloat, lead: CGFloat,
        page: PagePresentation?, rows: [PageColumn.Entry], entries: [PageColumn.Entry], column: PageColumn, beside: PagePresentation?
    ) -> AnyView {
        let islandMetrics = IslandLayoutMetrics(width: width)
        let columns = DayColumns.fit(width: width, height: windowHeight, chat: dayDoor != nil, sizes: sizes)
        let wide = NextColumns.fit(width: width, height: windowHeight, sizes: sizes)
        let stands = standing(columns: columns, wide: wide, column: column, entries: entries)
        // A conversation that was asked for has a card where the arrangement leads with Next and the window
        // has more than one column.
        let wantsCard = arrangement == .next && wide != .one && chatHasCard && asking != nil
        let content = legacyArrangementContent(
            width: width, windowHeight: windowHeight, lead: lead,
            columns: columns, wide: wide, page: page, rows: rows, column: column, beside: beside
        )
        let stack = AnyView(
            ZStack {
                // One ground under every column: the conversation stands on it as a card, as a page does, and
                // the window is one place from edge to edge.
                GroundView(ground: app.pane.ground)
                content
            }
        )
        return applyLegacyGeometryModifiers(
            to: stack, metrics: islandMetrics, windowHeight: windowHeight, stands: stands, wantsCard: wantsCard
        )
    }

    private func legacyArrangementContent(
        width: CGFloat, windowHeight: CGFloat, lead: CGFloat,
        columns: DayColumns, wide: NextColumns,
        page: PagePresentation?, rows: [PageColumn.Entry], column: PageColumn, beside: PagePresentation?
    ) -> AnyView {
        switch arrangement {
        case .day:
            let chatWidth = columns.chatWidth(in: width, sizes: sizes)
            let pageBeside = columns == .beside || columns == .all
            return AnyView(
                HStack(spacing: 0) {
                    layout(
                        page, beside: pageBeside,
                        side: columns == .all ? columns.sideWidth(in: width - chatWidth, sizes: sizes) : nil,
                        // The conversation's column has the chat's own field: the day needs none under it.
                        field: !columns.showsChat,
                        // With a column beside it, whatever stands in one stands under the bar's room.
                        lead: columns == .one ? nil : lead,
                        // The row whose page stands beside the day is drawn as selected.
                        selected: pageBeside ? rows.first { $0.route == state.path.last }?.id : nil
                    )
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    // The day's ink is its tint; the conversation beside it keeps the chat's own.
                    .tint(TodayLook.ink.color)
                    if columns.showsChat, let dayDoor {
                        chatColumn(day: dayDoor, lead: lead).frame(width: chatWidth)
                    }
                }
                // The room the system's window controls take is every column's, so their first cards stay on
                // one line. One column leaves it by itself, above the day alone: a page's bar stands beside them.
                .safeAreaInset(edge: .top, spacing: 0) {
                    if columns != .one { WindowControlsRoom() }
                }
            )
        case .next:
            return parts(wide, in: CGSize(width: width, height: windowHeight), lead: lead, page: page, column: column, beside: beside)
        }
    }

    private func applyLegacyGeometryModifiers(
        to base: AnyView, metrics: IslandLayoutMetrics, windowHeight: CGFloat, stands: Standing, wantsCard: Bool
    ) -> AnyView {
        let environmentStep = AnyView(
            base
                .environment(\.islandColumns, metrics.columns)
                .onChange(of: metrics.columns, initial: true) { _, count in currentColumns = count }
                .onChange(of: metrics.visibleTabColumns, initial: true) { _, newVisible in
                    currentVisibleTabColumns = newVisible
                    let target = Island.targetLeadingTab(for: nav.tab, current: nav.leadingTab, visible: newVisible)
                    let hadPosition = scrollPosition.viewID(type: IslandTab.self) != nil
                    scrollToTab(target, animated: hadPosition)
                }
                // Light or dark is the ground's to say, for every column and overlay sheet: cards and sheets stay dark
                // on the closing ground whatever the system's mode.
                .environment(\.colorScheme, app.pane.ground.scheme(in: system))
                // The ground spans the window's whole height: what is fixed over the day draws it as it lies there.
                .environment(\.windowHeight, windowHeight)
                // Under a conversation's or compact Island sheet nothing of the window is seen: a reply's card
                // shows its send to nobody while the sheet hosts `SendLinesOver`.
                .covered(sheetAsking.wrappedValue != nil || compactSheetPresented.wrappedValue)
        )
        return AnyView(
            environmentStep
                .onChange(of: stands, initial: true) { _, stands in
                    chatBeside = stands.chatBeside
                    chatOverPage = stands.chatOverPage
                    state.selecting(stands.selects)
                }
                .onChange(of: wantsCard, initial: true) { _, wanted in card(wanted) }
                // Every card of the first drawing has appeared, and said which send it shows.
                .onAppear {
                    settled = true
                }
                .onChange(of: settled) { _, _ in linesMove = true }
                // A page is on the screen: the core is told, since a project's page has what its timeline was written from read.
                .onChange(of: stands.onScreen, initial: true) { _, route in
                    if let route { send(.opened(route)) }
                }
        )
    }

    private func applyDayModifiers(to base: AnyView) -> AnyView {
        let step1 = applyPresentationObservers(to: base)
        let step2 = applyNavigationObservers(to: step1)
        let step3 = applyKeyboardAndEnvironment(to: step2)
        let step4 = applyLifecycleAndSheets(to: step3)
        return applyDebugChatTask(to: step4)
    }

    private func applyPresentationObservers(to base: AnyView) -> AnyView {
        AnyView(
            base
                .onChange(of: reduced, initial: true) { _, reduced in state.reduced = reduced }
                // What was just sent is in the day now: it is drawn from its records again. And what the replies on
                // their way did since is followed: a screen reader hears it.
                .onChange(of: app.pane) { before, pane in
                    state.followed(open: stillOpen(pane))
                    state.followed(sends: pane.sends, after: before.sends, reply: reply(of:))
                }
                // A task the island's Tasks tab ticked leaves the open ones in its own drawing, which is not the pane's.
                // Proposed tasks accepted with thumbs-up leave `proposedTaskIDs`, and patch/tool approvals leave `moss.approvals`.
                .onChange(of: app.island.openTaskIDs) { _, _ in
                    state.followed(open: stillOpen(app.pane))
                }
                .onChange(of: app.island.proposedTaskIDs) { _, _ in
                    state.followed(open: stillOpen(app.pane))
                }
                .onChange(of: app.island.moss.approvals) { _, _ in
                    state.followed(open: stillOpen(app.pane))
                }
                // Keep `asking` synchronized when the sheet stack replaces or closes `.chat`.
                .onChange(of: nav.sheetStack) { _, stack in
                    if usesIsland, let current = asking, !stack.contains(.chat(id: current.id)) {
                        asking = nil
                    }
                }
        )
    }

    private func applyNavigationObservers(to base: AnyView) -> AnyView {
        AnyView(
            base
                // A tab chosen from anywhere scrolls the horizontal strip cleanly without covering tabs.
                .onChange(of: nav.tab) { _, newTab in
                    if !state.path.isEmpty { state.path = [] }
                    let target = Island.targetLeadingTab(for: newTab, current: nav.leadingTab, visible: currentVisibleTabColumns)
                    if programmaticScrollTarget != target,
                        nav.leadingTab != target || scrollPosition.viewID(type: IslandTab.self) != target
                    {
                        scrollToTab(target, animated: true)
                    }
                }
                // Horizontal swipe/scroll across the strip updates `nav.leadingTab` and keeps the sliding lens in sync.
                .onChange(of: scrollPosition.viewID(type: IslandTab.self)) { _, newScrolled in
                    guard let scrolled = newScrolled else { return }
                    if let pending = programmaticScrollTarget {
                        if scrolled == pending { programmaticScrollTarget = nil }
                        return
                    }
                    let clamped = Island.clampLeading(scrolled, visible: currentVisibleTabColumns)
                    if clamped != scrolled {
                        scrollToTab(clamped, animated: true)
                    }
                    if nav.leadingTab != clamped {
                        nav.leadingTab = clamped
                    }
                    if !Island.visibleTabs(leading: clamped, visible: currentVisibleTabColumns).contains(nav.tab) {
                        nav.tab = clamped
                    }
                }
                // A line of a reply that did not go asked for it, from here or from a sheet over the window.
                .onChange(of: state.wanted) { _, wanted in
                    if let wanted { show(reply: wanted.task) }
                }
                // A row of Next was selected: its page has the page column, and a conversation that stood over that
                // column gives it back.
                .onChange(of: state.picked) { _, _ in
                    if chatOverPage { asking = nil }
                }
        )
    }

    private func applyKeyboardAndEnvironment(to base: AnyView) -> AnyView {
        #if os(iOS)
        let keyboardStep = AnyView(
            base
                // The keyboard, for the conversation's card, which is made once it has gone (`card`).
                .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { _ in keyboardUp = true }
                .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardDidHideNotification)) { _ in
                    keyboardUp = false
                    if cardWaits {
                        cardWaits = false
                        carded = true
                    }
                }
        )
        #else
        let keyboardStep = base
        #endif
        return AnyView(
            keyboardStep
                .environment(state)
                .environment(nav)
                .environment(\.islandOpenSettings, openSettings)
                .environment(\.islandAskMoss, chatScreen == nil ? nil : islandAsk)
                .environment(\.islandPresentation, app)
                .environment(\.pane, actions)
                .environment(\.words, app.words)
                .environment(\.ground, app.pane.ground)
        )
    }

    private func applyLifecycleAndSheets(to base: AnyView) -> AnyView {
        let lifecycleStep = AnyView(
            base
                // A finish waits a few seconds so it can be taken back; leaving
                // the app or the screen sends what waits, so none is lost.
                .onChange(of: scenePhase) { _, phase in
                    if phase != .active { state.flush() }
                }
                .onDisappear { state.flush() }
                // A link the app was opened with: in island mode open in the unified sheet without covering tabs.
                .onChange(of: links?.waiting, initial: true) { _, waiting in
                    guard waiting != nil, let link = links?.take() else { return }
                    if usesIsland {
                        if let route = link.route {
                            actions.open(route)
                        } else {
                            nav.closeSheet()
                        }
                        return
                    }
                    if chatOverPage { asking = nil }
                    withAnimation(state.motion) { state.path = link.route.map { [$0] } ?? [] }
                }
                .sensoryFeedback(.impact(weight: .light), trigger: state.begun)
                .sensoryFeedback(.success, trigger: state.sent)
        )
        #if os(iOS)
        let compactSheetStep = AnyView(
            lifecycleStep
                // Compact iOS (< 820pt): every transient route runs inside one system modal sheet over static tabs.
                .sheet(isPresented: compactSheetPresented) {
                    if let route = nav.sheet {
                        AnyView(
                            islandSheetView(route: route, presentation: .nativeSheet, availableHeight: nil)
                                .safeAreaInset(edge: .bottom, spacing: 0) {
                                    SendLinesOver(sends: app.pane.sends, state: state, actions: actions, words: app.words)
                                }
                                .presentationDetents([.medium, .large], selection: $compactSheetDetent)
                                .presentationBackground(TodayLook.card.color)
                                .presentationDragIndicator(.visible)
                                .preferredColorScheme(app.pane.ground.sheetScheme)
                                .environment(\.colorScheme, app.pane.ground.scheme(in: system))
                                .environment(state)
                                .environment(nav)
                                .environment(\.pane, actions)
                                .environment(\.sizes, sizes)
                                .environment(\.words, app.words)
                                .environment(\.ground, app.pane.ground)
                                .environment(\.islandAskMoss, chatScreen == nil ? nil : islandAsk)
                                .environment(\.islandOpenSettings, openSettings)
                                .environment(\.islandPresentation, app)
                                .environment(\.insideIslandSheet, true)
                        )
                    }
                }
                .onChange(of: nav.sheet?.id, initial: true) { _, _ in
                    if let route = nav.sheet {
                        compactSheetDetent = route.prefersLargeDetent ? .large : .medium
                    }
                }
        )
        #else
        let compactSheetStep = lifecycleStep
        #endif
        return AnyView(
            compactSheetStep
                // Legacy non-island modal chat sheet.
                .sheet(item: sheetAsking) { asking in
                    AnyView(
                        NavigationStack {
                            conversation(asking.door, request: asking.id, closes: true, writes: true)
                        }
                        // The sheet covers the window: a send that counts under it has its line here, with its Stop.
                        .safeAreaInset(edge: .bottom, spacing: 0) {
                            SendLinesOver(sends: app.pane.sends, state: state, actions: actions, words: app.words)
                        }
                        #if os(macOS)
                        .frame(minWidth: 520, idealWidth: 640, minHeight: 560, idealHeight: 760)
                        #else
                        // Light or dark as the ground under it says, as the conversation's card beside the day is: a bright
                        // sheet over the closing ground was the one white thing on the screen.
                        .preferredColorScheme(app.pane.ground.sheetScheme)
                        #endif
                    )
                }
        )
    }

    private func applyDebugChatTask(to base: AnyView) -> AnyView {
        #if DEBUG
        // A debug build asked to open on the day's conversation, so its
        // screen can be looked at with nothing pressed (`TodayDebug`).
        return AnyView(
            base.task {
                guard TodayDebug.value("SUBSTRATE_TODAY_CHAT") != nil else { return }
                // The day is read after the screen appears: wait for its conversation, a few seconds at most.
                for _ in 0 ..< 40 where app.pane.composer.chat == nil { try? await Task.sleep(for: .milliseconds(250)) }
                guard asking == nil, let door = app.pane.composer.chat else { return }
                chat?(door, nil)
            }
        )
        #else
        return base
        #endif
    }

    private var actions: PaneActions {
        paneActions(pushInsideSheet: false)
    }

    private var islandSheetActions: PaneActions {
        paneActions(pushInsideSheet: true)
    }

    private func paneActions(pushInsideSheet: Bool) -> PaneActions {
        let openURL = openURL
        let state = state
        let chatHandler: (@MainActor @Sendable (ChatDoor, String?) -> Void)? =
            if chatScreen != nil {
                { door, message in
                    if usesIsland {
                        openIslandChat(door: door, message: message, autoSend: true, push: pushInsideSheet)
                    } else {
                        state.flush()
                        asking = Asking(door: door, message: message)
                    }
                }
            } else {
                nil
            }
        let draftChatHandler: (@MainActor @Sendable (ChatDoor, String) -> Void)? =
            if chatScreen != nil {
                { door, prompt in
                    if usesIsland {
                        openIslandChat(door: door, message: prompt, autoSend: false, push: pushInsideSheet)
                    } else {
                        state.flush()
                        asking = Asking(door: door, message: prompt, autoSend: false)
                    }
                }
            } else {
                nil
            }
        return PaneActions(
            // Every command goes through what the screen keeps: what finishes a thing waits there where it can be
            // taken back, and what keeps a thing takes back what waited to close it (`PaneViewState.send`).
            send: { command in state.send(command, deliver: send) },
            open: { route in
                // The page that was asked for has the page column: a conversation that stood over it gives it back.
                if chatOverPage { asking = nil }
                // Another page is asked for: what a step asked to see of the one before is asked for no more.
                state.sought = nil
                if usesIsland {
                    switch route {
                    case .openTasks:
                        if !pushInsideSheet { pickTab(.tasks) } else { nav.pushDetail(.route(route)) }
                    case .updates:
                        if !pushInsideSheet { pickTab(.updates) } else { nav.pushDetail(.route(route)) }
                    default:
                        if pushInsideSheet {
                            nav.pushDetail(.route(route))
                        } else {
                            nav.openDetail(.route(route))
                        }
                    }
                    return
                }
                guard state.path.last != route else { return }
                withAnimation(state.motion) { state.path.append(route) }
            },
            openURL: { address in
                if let url = URL(string: address) { openURL(url) }
            },
            chat: chatHandler,
            draftChat: draftChatHandler)
    }

    /// Opens a conversation over the day, replacing or pushing onto the unified `IslandSheet` stack.
    private var chat: (@MainActor @Sendable (ChatDoor, String?) -> Void)? {
        guard chatScreen != nil else { return nil }
        let state = state
        return { door, message in
            if usesIsland {
                openIslandChat(door: door, message: message, push: false)
            } else {
                state.flush()
                asking = Asking(door: door, message: message)
            }
        }
    }

    private func openIslandChat(door: ChatDoor, message: String?, autoSend: Bool = true, push: Bool) {
        state.flush()
        let request = Asking(door: door, message: message, autoSend: autoSend)
        asking = request
        if push {
            nav.pushSheet(.chat(id: request.id))
        } else {
            nav.openSheet(.chat(id: request.id))
        }
    }

    /// A tab's own page has no way back: the island is the way to the others.
    private var tabBack: (() -> Void)? {
        if usesIsland && Island.root(state.path) { return nil }
        return { back() }
    }

    /// A page comes from the side; a tab's page fades in, as the tabs are side by side.
    private var pageMove: AnyTransition {
        reduced || (usesIsland && Island.root(state.path)) ? .opacity : .move(edge: .trailing).combined(with: .opacity)
    }

    private struct IslandLayoutMetrics {
        var columns: Int
        var visibleTabColumns: Int
        var tabAreaWidth: CGFloat
        var pageWidth: CGFloat

        init(width: CGFloat) {
            columns = Island.columns(width)
            visibleTabColumns = Island.visibleTabColumns(for: columns)
            tabAreaWidth = width
            pageWidth = max(1, width / CGFloat(visibleTabColumns))
        }
    }

    /// Adaptive 1/2/3/4-column horizontal-strip Island layout across iPhone, iPad, and Mac.
    private func islandContent(metrics: IslandLayoutMetrics) -> AnyView {
        AnyView(
            VStack(spacing: 0) {
                VStack(spacing: 0) {
                    WindowControlsRoom(showsBackground: false)
                    // Empty while nothing is said: horizontal room only, so it takes no height.
                    notices().padding(.horizontal, sizes.side)
                    IslandGlobalActiveFilterBar(app: app, scope: $projectScope)
                }
                .frame(maxWidth: .infinity)
                .background { IslandTopBackdrop() }
                .zIndex(1)
                islandTabPager(metrics: metrics)
                    .zIndex(0)
            }
        )
    }

    private func islandTabPager(metrics: IslandLayoutMetrics) -> AnyView {
        AnyView(
            GeometryReader { pagerProxy in
                let pageHeight = max(1, pagerProxy.size.height)
                ScrollView(.horizontal, showsIndicators: false) {
                    LazyHStack(spacing: 0) {
                        ForEach(Array(IslandTab.allCases.enumerated()), id: \.element) { index, tab in
                            IslandPagerPage(
                                app: app,
                                tab: tab,
                                scope: $projectScope,
                                isSyncing: isSyncing || app.island.isSyncing
                            )
                            .frame(width: metrics.pageWidth, height: pageHeight)
                            .overlay(alignment: .leading) {
                                if metrics.visibleTabColumns > 1, index > 0 {
                                    IslandHairline()
                                        .opacity(tab == nav.leadingTab ? 0 : 1)
                                }
                            }
                            .id(tab)
                        }
                    }
                    .scrollTargetLayout()
                }
                .scrollBounceBehavior(.basedOnSize, axes: .vertical)
                .scrollTargetBehavior(.viewAligned)
                .scrollPosition($scrollPosition, anchor: .leading)
                .scrollDisabled(metrics.visibleTabColumns >= IslandTab.allCases.count)
                .onScrollPhaseChange { _, phase in
                    if phase == .interacting || phase == .idle {
                        programmaticScrollTarget = nil
                    }
                }
            }
            .clipped()
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        )
    }

    /// ⌘K, ⌘N, ⌘F and Esc from a hardware keyboard.
    @ViewBuilder private var islandShortcuts: some View {
        ZStack {
            Button("Search and add") { nav.openCommand(mode: .search) }
                .keyboardShortcut("k", modifiers: .command)
            Button("New task") {
                let projectID = nav.selectedProject.flatMap { $0 == TodayKinds.unfiled || $0 == OpenTasksPage.noProject ? nil : $0 }
                nav.openCommand(mode: .add, projectID: projectID)
            }
            .keyboardShortcut("n", modifiers: .command)
            Button("Focus") {
                nav.openFilters()
            }
            .keyboardShortcut("f", modifiers: .command)
            if nav.sheet != nil {
                Button("Close") { _ = nav.handleEscape() }
                    .keyboardShortcut(.escape, modifiers: [])
            }
        }
        .frame(width: 0, height: 0).opacity(0).accessibilityHidden(true)
    }

    /// What can still be finished, as a finish names it (`TodayCommand.finishing`,
    /// `immediateKey`): the day's own, open tasks, suggested tasks, and pending approvals/requests.
    private func stillOpen(_ pane: PanePresentation) -> Set<String> {
        Self.stillOpen(pane: pane, island: app.island)
    }

    static func stillOpen(pane: PanePresentation, island: IslandPresentation) -> Set<String> {
        var open = pane.unfinished
        open.formUnion(island.openTaskIDs.map { "task:" + $0 })
        open.formUnion(island.proposedTaskIDs.map { "suggested:" + $0 })
        open.formUnion(island.proposedTaskIDs.map { "task:" + $0 })
        for approval in island.moss.approvals {
            switch approval {
            case let .patch(id, _, _, _, _, _, _, _, _):
                open.insert("request:" + id)
            case let .toolCall(id, _, _, _, _, _, _, _, _, _):
                open.insert("approval:" + id)
            }
        }
        for group in island.tasksPage?.everything ?? [] {
            for row in group.rows {
                if let key = row.closure?.accept.command?.immediateKey { open.insert(key) }
                for step in row.steps {
                    if let key = step.closure?.accept.command?.immediateKey { open.insert(key) }
                }
            }
        }
        return open
    }

    /// Persistent day chat or record-scoped conversation rendered inside `IslandSheetFrame` with stack push/pop.
    private func islandChat(
        _ asking: Asking,
        canGoBack: Bool,
        presentation: IslandSheetPresentation,
        availableHeight: CGFloat?
    ) -> AnyView {
        let isDay = asking.door.scope.hasPrefix("day:")
        let about: String? = isDay ? nil : asking.door.name
        let subtitle: String? = isDay ? app.pane.bar.date : nil
        let openMossSettings: (() -> Void)? =
            isDay
            ? { nav.pushSheet(.detail(.mossSettings)) }
            : nil
        return AnyView(
            IslandChatPanel(
                about: about,
                agent: asking.door.agent,
                subtitle: asking.door.agent == TodayKinds.workspace
                    ? "Private patch · Review before testing"
                    : (asking.door.agent == TodayKinds.sandbox ? "Offline scripts · Review before running" : subtitle),
                canGoBack: canGoBack,
                presentation: presentation,
                availableHeight: availableHeight,
                onOpenSettings: openMossSettings,
                back: { nav.popSheet() },
                close: { nav.closeSheet() }
            ) {
                conversation(asking.door, request: asking.id, closes: false, writes: true)
                    .id(asking.id)
            }
        )
    }

    private func islandSheetBranch(
        route: IslandSheetRoute,
        presentation: IslandSheetPresentation,
        availableHeight: CGFloat?
    ) -> AnyView {
        switch route {
        case let .detail(detail):
            return AnyView(
                IslandDetailPanel(
                    app: app,
                    detail: detail,
                    canGoBack: nav.sheetStack.count > 1,
                    presentation: presentation,
                    availableHeight: availableHeight,
                    back: { nav.popSheet() },
                    close: { nav.closeSheet() }
                )
            )

        case .chat:
            return AnyView(EmptyView())

        case let .command(mode):
            return AnyView(
                IslandCommandPalette(
                    app: app,
                    mode: mode,
                    query: $nav.commandQuery,
                    projectID: $nav.commandProjectID,
                    inputFocused: $sheetInputFocused,
                    canGoBack: nav.sheetStack.count > 1,
                    presentation: presentation,
                    availableHeight: availableHeight,
                    askMoss: askMossAbout,
                    openSettings: openSettings,
                    back: { nav.popSheet() },
                    close: { nav.closeSheet() }
                )
            )

        case .filters:
            return AnyView(
                IslandFiltersSheet(
                    app: app,
                    scope: $projectScope,
                    canGoBack: nav.sheetStack.count > 1,
                    presentation: presentation,
                    availableHeight: availableHeight,
                    back: { nav.popSheet() },
                    close: { nav.closeSheet() }
                )
            )

        case let .projectPicker(request):
            return AnyView(
                IslandProjectPickerView(
                    request: request,
                    query: $nav.projectSearchQuery,
                    inputFocused: $sheetInputFocused,
                    canGoBack: nav.sheetStack.count > 1,
                    presentation: presentation,
                    availableHeight: availableHeight,
                    back: { nav.popSheet() },
                    close: { nav.closeSheet() }
                )
            )
        }
    }

    private func islandSheetView(
        route: IslandSheetRoute,
        presentation: IslandSheetPresentation,
        availableHeight: CGFloat?
    ) -> AnyView {
        let chatIsTop: Bool = {
            if case let .chat(id) = route, asking?.id == id { return true }
            return false
        }()
        let keepChatMounted = asking.map { nav.sheetStack.contains(.chat(id: $0.id)) } ?? false

        return AnyView(
            ZStack(alignment: .bottom) {
                if keepChatMounted, let asking {
                    let chatCanGoBack = (nav.sheetStack.firstIndex(of: .chat(id: asking.id)) ?? 0) > 0
                    islandChat(
                        asking,
                        canGoBack: chatCanGoBack,
                        presentation: presentation,
                        availableHeight: availableHeight
                    )
                    .opacity(chatIsTop ? 1 : 0)
                    .allowsHitTesting(chatIsTop)
                    .accessibilityHidden(!chatIsTop)
                }

                islandSheetBranch(
                    route: route,
                    presentation: presentation,
                    availableHeight: availableHeight
                )
            }
            .environment(\.pane, islandSheetActions)
            .environment(\.insideIslandSheet, true)
            .task(id: route.id) {
                sheetInputFocused = route.autoFocusesInput
            }
        )
    }

    private func islandBottomOverlay(metrics: IslandLayoutMetrics, availableHeight: CGFloat) -> AnyView {
        let popupRoute = usesCompactNativeSheet ? nil : nav.sheet
        let scheme = app.pane.ground.scheme(in: system)
        let globalFilter = IslandGlobalFilterModel(app: app, nav: nav, scope: projectScope)
        let sheetTransition: AnyTransition =
            reduced
            ? .opacity
            : .asymmetric(
                insertion: .scale(scale: 0.78, anchor: .bottom)
                    .combined(with: .offset(y: 24))
                    .combined(with: .opacity),
                removal: .scale(scale: 0.86, anchor: .bottom)
                    .combined(with: .offset(y: 16))
                    .combined(with: .opacity)
            )

        return AnyView(
            ZStack(alignment: .bottom) {
                if popupRoute != nil {
                    (blurPanelBackdrop ? Color.black.opacity(scheme == .dark ? 0.28 : 0.14) : Color.clear)
                        .ignoresSafeArea()
                        .contentShape(Rectangle())
                        .onTapGesture {
                            if nav.sheetStack.count > 1 {
                                nav.popSheet()
                            } else {
                                nav.closeSheet()
                            }
                        }
                        .transition(.opacity)
                        .accessibilityHidden(true)
                }

                VStack(spacing: 10) {
                    if let popupRoute {
                        islandSheetView(route: popupRoute, presentation: .popup, availableHeight: availableHeight)
                            .padding(.horizontal, 12)
                            .transition(sheetTransition)
                    }

                    VStack(spacing: 0) {
                        // A reply on its way has its line, with its Stop, above the island whatever tab is shown.
                        SendLinesOver(sends: app.pane.sends, state: state, actions: actions, words: app.words)
                        IslandBar(
                            tab: nav.tab,
                            activeRange: Island.visibleRange(leading: nav.leadingTab, visible: metrics.visibleTabColumns),
                            tabs: Island.offered(visibleTabColumns: metrics.visibleTabColumns),
                            chatOpen: nav.isChatActive,
                            paletteOpen: nav.isCommandOpen,
                            filtersOpen: nav.isFiltersOpen,
                            activeFilterCount: globalFilter.activeCount,
                            compactPalette: metrics.tabAreaWidth < 430,
                            pick: pickTab,
                            openPalette: { nav.openCommand(mode: .search) },
                            openFilters: { nav.openFilters() },
                            openChat: chatScreen != nil ? { toggleDayChat() } : nil
                        )
                    }
                }
                .frame(maxWidth: .infinity)
            }
            .onKeyPress(.escape) {
                nav.handleEscape() ? .handled : .ignored
            }
            .animation(reduced ? .easeOut(duration: 0.15) : .spring(response: 0.34, dampingFraction: 0.84), value: popupRoute?.id)
        )
    }

    private func toggleDayChat() {
        if nav.isChatActive {
            nav.closeSheet()
        } else if let door = app.pane.composer.chat {
            openIslandChat(door: door, message: nil, push: false)
        }
    }

    /// Opens Today's persistent Moss chat panel when "Ask Moss" is triggered without a specific record door.
    private var islandAsk: () -> Void {
        {
            if let door = app.pane.composer.chat {
                openIslandChat(door: door, message: nil, push: false)
            }
        }
    }

    /// The palette's "Ask Moss": the conversation opens with the words sent as it does; where the app has no chat the
    /// words go to the assistant from the core.
    private func askMossAbout(_ words: String) {
        if let door = app.pane.composer.chat, chatScreen != nil {
            openIslandChat(door: door, message: words, push: false)
        } else {
            actions.ask(.day, words)
        }
    }

    /// A tab of the island: scrolls the horizontal strip when needed without moving static columns for details.
    private func pickTab(_ tab: IslandTab) {
        if chatOverPage { asking = nil }
        #if os(iOS)
        if currentColumns == 1 && !nav.sheetStack.isEmpty {
            nav.closeSheet()
        }
        #endif
        if !state.path.isEmpty { state.path = [] }
        let target = Island.targetLeadingTab(for: tab, current: nav.leadingTab, visible: currentVisibleTabColumns)
        if nav.tab != tab { nav.tab = tab }
        scrollToTab(target, animated: true)
    }

    private func scrollToTab(_ target: IslandTab, animated: Bool) {
        if nav.leadingTab != target {
            nav.leadingTab = target
        }
        guard scrollPosition.viewID(type: IslandTab.self) != target else { return }
        if animated && !reduced {
            programmaticScrollTarget = target
            withAnimation(.snappy(duration: 0.30)) {
                scrollPosition.scrollTo(id: target, anchor: .leading)
            }
        } else {
            programmaticScrollTarget = nil
            scrollPosition.scrollTo(id: target, anchor: .leading)
        }
    }

    private func back() {
        guard !state.path.isEmpty else { return }
        withAnimation(state.motion) { _ = state.path.removeLast() }
    }

    // MARK: The replies on their way

    /// The replies on their way that no card on the screen shows, and the
    /// ones that did not go and the owner has not had yet
    /// (`PaneViewState.lines`): fixed at the bottom of the window's first
    /// column, over the field where there is one, as the assistant's
    /// answer arrives over it. There is one such place: the day's own
    /// bottom, or that of the page that covers the day. On the ground's
    /// own colour, as everything fixed there stands.
    ///
    /// None while a sheet stands over the window: the sheet has every
    /// line at its own bottom (`SendLinesOver`), and a second one behind
    /// it, where the window shows round a sheet, would be a second Stop
    /// that cannot be pressed.
    ///
    /// And in the screen's first drawing, none for a send whose reply's
    /// card may be on the screen (`mayShow`). A card says that it shows
    /// its send as it appears, which is after that drawing: the line
    /// would be drawn beside its own card until the next one, a second
    /// Stop for a moment. From the second drawing on the cards have
    /// spoken, and a line that is drawn then for the first time stands
    /// there at once, as one drawn in the first would.
    ///
    /// A card counts only while its place is on the screen (`places`):
    /// the page it is on is the one drawn, the row it is in is open. So a
    /// send has its line in the very drawing in which a tap takes its
    /// card away (another row selected, a page opened or left, the row
    /// closed), and not once the card's view has finished leaving.
    /// - Parameters:
    ///   - one: the window has one column for the day and a page.
    ///   - pageCovered: a conversation's card stands over the page column.
    @ViewBuilder private func sendLines(one: Bool, pageCovered: Bool = false) -> some View {
        let places = places(one: one, pageCovered: pageCovered)
        let lines = sheeted ? [] : state.lines(of: app.pane.sends, on: places).filter { settled || !mayShow(reply: $0.id) }
        Group {
            if !lines.isEmpty {
                SendLinesView(lines: lines, moves: linesMove).groundUnder().transition(linesMove ? .arrive : .identity)
            }
        }
        // A card whose place has left the screen is forgotten: one of the same reply that comes later is another.
        .onChange(of: Standing.Held(places: places, open: state.inPlace), initial: true) { _, held in state.keep(on: held.places) }
    }

    /// What of the screen is drawn now, where a reply's card may stand. A
    /// page under a conversation's card is not: the card covers it.
    private func places(one: Bool, pageCovered: Bool) -> ScreenPlaces {
        // Every row a tap selects, as the screen's body has them: what is owed above a meeting, Next's own, and
        // what the line under them opens to.
        var places = ScreenPlaces.of(
            arrangement, one: one, path: state.path, selected: state.selected, entries: PageColumn.entries(of: app.pane),
            // What is behind the line that says Next holds more is drawn only while that line is open.
            behind: app.pane.behindTheLine)
        if pageCovered { places.pages = [] }
        return places
    }

    /// Whether this screen may be drawing the reply's card of a task: a
    /// row of the task is open in place, or the task's page is on the
    /// screen. Not whether the card is in view or under something, which
    /// only the card can say.
    private func mayShow(reply task: String) -> Bool {
        // A row behind the line that says Next holds more is drawn only while that line is open.
        let behind = state.isOpen(PanePlace.moreID) ? [] : app.pane.behindTheLine
        if ["row:task:" + task, "row:heard:" + task].contains(where: { state.inPlace.contains($0) && !behind.contains($0) }) { return true }
        if state.path.last == .task(task) { return true }
        guard arrangement == .next else { return false }
        return PageColumn.of(path: state.path, selected: state.selected, entries: PageColumn.entries(of: app.pane)).route == .task(task)
    }

    /// A sheet stands over the window: the conversation's, compact Island sheet, or the one
    /// whoever holds the screen put up.
    private var sheeted: Bool { under || sheetAsking.wrappedValue != nil || compactSheetPresented.wrappedValue }

    /// The reply's card of a task as the day has it now: on its page,
    /// whether or not any view draws it.
    private func reply(of task: String) -> ReplyCard? {
        guard case let .task(page) = app.page(.task(task)) else { return nil }
        return page.card.reply ?? page.suggestion?.reply
    }

    /// A line of a reply that did not go asked for it: its task's page,
    /// with the reply's field, why it did not go and its Send brought
    /// into view. Where the task is a row of Next beside the page column,
    /// the row is selected, as its Answer selects it; elsewhere the page
    /// is opened. A conversation that stands over the window, or over the
    /// page column, gives way first.
    private func show(reply task: String) {
        if asking != nil, !chatBeside || chatOverPage { asking = nil }
        if let row = ["row:task:" + task, "row:heard:" + task].first(where: state.selects.contains) {
            state.take(.reply(task), in: row)
        } else {
            actions.open(.task(task))
            // After the page was asked for: asking for a page drops what was asked to be seen of the one before.
            // Only where the page has the reply to bring into view: a task closed since has none, and nothing
            // would answer the asking.
            if let card = reply(of: task), card.doubt == nil, card.sent == nil { state.seek(.reply(task)) }
        }
    }

    // MARK: What the window's columns decide

    /// What follows from the columns the window has, beside what is drawn
    /// in them: the screen keeps each where a tap can read it.
    private struct Standing: Equatable {
        /// What a reply's card may stand on now: the places drawn, and
        /// the rows open in place.
        struct Held: Equatable {
            var places: ScreenPlaces
            var open: Set<String>
        }

        /// A conversation that was asked for has a place beside the day.
        var chatBeside = false
        /// That place is over the page column.
        var chatOverPage = false
        /// The rows of the things to work on a tap selects, as the day
        /// names them: Next's, and what is owed above a meeting.
        var selects: [String] = []
        /// The page on the screen, which the core is told of.
        var onScreen: TodayRoute?
    }

    private func standing(columns: DayColumns, wide: NextColumns, column: PageColumn, entries: [PageColumn.Entry]) -> Standing {
        switch arrangement {
        case .day:
            return Standing(chatBeside: columns.showsChat, onScreen: state.path.last)
        case .next:
            guard wide != .one else { return Standing(onScreen: state.path.last) }
            return Standing(
                chatBeside: chatHasCard, chatOverPage: chatHasCard && wide == .two, selects: entries.map(\.id), onScreen: column.route)
        }
    }

    // MARK: The conversation

    /// The day's own conversation, which the conversation's column shows
    /// while nothing else was asked for. Nil where the screen has no chat
    /// (a drawing, a fixture): the columns then are the day and a page alone.
    private var dayDoor: ChatDoor? {
        chatColumn && chatScreen != nil ? app.pane.composer.chat : nil
    }

    /// Whether a conversation that is asked for may stand over the last
    /// column, where the arrangement leads with Next and the window has
    /// more than one.
    private var chatHasCard: Bool { chatColumn && chatScreen != nil }

    private var usesCompactNativeSheet: Bool {
        #if os(iOS)
        usesIsland && currentColumns == 1
        #else
        false
        #endif
    }

    private var compactSheetPresented: Binding<Bool> {
        Binding(
            get: { usesCompactNativeSheet && nav.sheet != nil },
            set: { presented in
                if !presented, usesCompactNativeSheet {
                    nav.closeSheet()
                }
            }
        )
    }

    private var usesNativeChatSheet: Bool {
        !chatBeside && !usesIsland
    }

    /// What the sheet shows: what was asked for, while the conversation has
    /// no place beside the day. A swipe down asks for it no more. Where the
    /// sheet closes because the conversation got such a place (the window
    /// grew, an iPhone Duo was opened), what was asked for stays, and that
    /// place shows it.
    private var sheetAsking: Binding<Asking?> {
        Binding(
            get: { usesNativeChatSheet ? asking : nil },
            set: { shown in
                guard shown == nil, usesNativeChatSheet else { return }
                asking = nil
            })
    }

    /// The chat's own screen for a conversation. The words it was asked
    /// with are the request's: the screen takes them when it has the
    /// conversation to send to, and they are then held here no longer, so a
    /// screen made for the same request again (a sheet that became a
    /// column) sends nothing. Closing it closes that request alone.
    ///
    /// - Parameters:
    ///   - request: what was asked for (`Asking.id`); nil for the day's own
    ///     conversation in its column, which nothing asked for.
    ///   - closes: whether the screen has a Done.
    ///   - writes: whether a conversation with nothing in it yet takes the
    ///     keyboard (`ChatScreen.make`).
    @ViewBuilder private func conversation(_ door: ChatDoor, request: UUID?, closes: Bool, writes: Bool) -> some View {
        if let chatScreen {
            chatScreen.make(
                door, { take(request) }, { takeDraft(request) },
                closes
                    ? {
                        if asking?.id == request { asking = nil }
                    } : nil,
                writes
            ) { thread in
                send(.chatThread(scope: door.scope, thread: thread))
            }
        }
    }

    /// The words a request was made with, once, when auto-sending.
    private func take(_ request: UUID?) -> String? {
        guard let request, var asked = asking, asked.id == request, asked.autoSend, let message = asked.message else { return nil }
        asked.message = nil
        asking = asked
        return message
    }

    /// Draft words handed into the composer without auto-sending.
    private func takeDraft(_ request: UUID?) -> String? {
        guard let request, var asked = asking, asked.id == request, !asked.autoSend, let draft = asked.message else { return nil }
        asked.message = nil
        asking = asked
        return draft
    }

    /// The conversation in a column of its own, beside the day: the day's,
    /// or the one a thing's box opened, which Done closes back to the
    /// day's. Its card stands where the day's first card does, under the
    /// room the day's bar takes (`lead`).
    private func chatColumn(day: ChatDoor, lead: CGFloat) -> AnyView {
        // What was asked for of the day's own conversation is the day's conversation: nothing to close back to.
        let thing = asking.flatMap { $0.door.scope == day.scope ? nil : $0 }
        let card = RoundedRectangle(cornerRadius: sizes.cardRadius, style: .continuous)
        // The column's one navigation stack, for as long as the column is there: a conversation takes another's
        // place inside it. A stack made with each conversation, while the keyboard a question was typed on was
        // leaving, kept the keyboard's room, and the chat's field stood half way up the column.
        return AnyView(
            NavigationStack {
                conversation(thing?.door ?? day, request: asking?.id, closes: thing != nil, writes: asking?.writes ?? false)
                    // A conversation that was asked for is a screen of its own, so its words are sent as it opens; the
                    // day's is the day's own, and tomorrow's is another.
                    .id(asking?.id.uuidString ?? day.scope)
                    #if os(iOS)
                // The stack's own fill is the card's, not the system's page.
                .containerBackground(TodayLook.card.color, for: .navigation)
                    #endif
            }
            // A card on the day's ground, as a page beside the day is: the same fill, corners and shadow, its top
            // where the day's first card and a page's are, and the same room from the window's edges. A panel of
            // the system's page colour from edge to edge, parted from the day by a line, read as another app's.
            .background(.card)
            .clipShape(card)
            .cardShadow()
            .padding(.top, sizes.columnTop + lead)
            .padding([.horizontal, .bottom], sizes.side)
            // To the window's own bottom edge, as the day's ground goes: the room a keyboard takes is still kept.
            .ignoresSafeArea(.container, edges: .bottom)
        )
    }

    /// The conversation that was asked for, as a card over the last column
    /// where the arrangement leads with Next: the card a page beside the
    /// day is, with its fill, corners and shadow, its top where every
    /// column's first card is, and the same room from the window's edges
    /// and from the column beside it. Done gives the column back.
    ///
    /// It is on the screen only while a conversation is open. Kept there
    /// closed, as it was at first so that its navigation stack was never
    /// made as a conversation opened, the stack was in the accessibility
    /// tree with nothing of it drawn: an element named "Toolbar" as large
    /// as the card's place, over the page column of an iPad held upright
    /// and over the last column on its side (found on a simulator on 3
    /// December), which told a tool that everything in that column was
    /// covered. Hiding the stack's own views from a screen reader did not
    /// take the element away, so there is no stack while nothing is asked
    /// for. What keeping it was for is kept another way (`card`): the
    /// stack is not made while a keyboard is leaving.
    ///
    /// While a conversation is open it is one view over whichever column
    /// is the last, so a window that goes between two columns and three
    /// keeps the conversation as it is, and one conversation takes
    /// another's place inside the same stack.
    ///
    /// - Parameters:
    ///   - asking: the conversation that was asked for.
    ///   - lead: the room the day's bar takes above its first card.
    private func chatCard(_ asking: Asking, lead: CGFloat) -> AnyView {
        let card = RoundedRectangle(cornerRadius: sizes.cardRadius, style: .continuous)
        return AnyView(
            erasing: NavigationStack {
                // What was asked for is a screen of its own, so its words are sent as it opens.
                conversation(asking.door, request: asking.id, closes: true, writes: asking.writes)
                    .id(asking.id)
                    #if os(iOS)
                // The stack's own fill is the card's, not the system's page.
                .containerBackground(TodayLook.card.color, for: .navigation)
                    #endif
            }
            .background(.card)
            .clipShape(card)
            .cardShadow()
            .padding(.top, sizes.columnTop + lead)
            .padding([.horizontal, .bottom], sizes.side)
            // To the window's own bottom edge, as the day's ground goes: the room a keyboard takes is still kept.
            .ignoresSafeArea(.container, edges: .bottom))
    }

    /// Puts the conversation's card on the screen, or takes it off.
    ///
    /// The card's navigation stack is made with the card, and one made
    /// while a keyboard was leaving kept the keyboard's room after it had
    /// gone: the chat's field then stood half way up the card. So where a
    /// conversation is asked for with the keyboard up (the glyph before
    /// "Add or ask", tapped while the field holds the keyboard), the card
    /// comes once the keyboard has gone, which the system says
    /// (`keyboardDidHideNotification`). Were it never to say so, the card
    /// comes after a moment all the same.
    private func card(_ wanted: Bool) {
        #if os(iOS)
        cardWaits = wanted && !carded && keyboardUp
        guard !cardWaits else {
            Task { @MainActor in
                try? await Task.sleep(for: Self.keyboardPatience)
                guard cardWaits else { return }
                cardWaits = false
                carded = true
            }
            return
        }
        #endif
        carded = wanted
    }

    #if os(iOS)
    /// How long a conversation's card waits for a keyboard that does not
    /// say it has gone: longer than a keyboard takes to leave.
    private static var keyboardPatience: Duration { .milliseconds(700) }
    #endif

    // MARK: Next, a page, Today

    /// The arrangement that leads with Next (`Arrangement.next`).
    ///
    /// The first column is the day in one view whatever the columns: the
    /// whole day in one column and in two, so it keeps its place (how far
    /// it is scrolled, what is open in it) through a fold, and the same
    /// order without Today in three (Next with what stands above it),
    /// where Today has the last column and scrolls by itself. The field
    /// stays under the first column, and
    /// steps aside while a conversation's card is open, whose own field is
    /// then the one field to the assistant. The page column holds what
    /// `PageColumn` says; a page covers the day only where the day has the
    /// window to itself, as on a phone.
    ///
    /// Under the bar's row every column begins at one height, whatever
    /// begins it: the day's parts stand under its bar, so the page's
    /// card, Today's head and a conversation's card stand under as much
    /// room (`barRoom`), and the three share one top line whatever is said
    /// above the bar. A named part's head has no surface, so the first
    /// line of a column that a head begins (Updates' or Next's in the
    /// first, Today's in the last) stands one head lower than a card that
    /// begins a column. That room is the bar's row in each column: the
    /// page column has the way back in it where a page was opened, and
    /// Today's column has nothing in it.
    ///
    /// - Parameters:
    ///   - window: the window's width, and its whole height, which the
    ///     ground spans.
    ///   - lead: the room the day's bar takes above its first card.
    ///   - page: the page that was opened, which covers the day in one column.
    ///   - beside: the page the page column holds; nil is the list of projects.
    private func parts(
        _ columns: NextColumns, in window: CGSize, lead: CGFloat, page: PagePresentation?, column: PageColumn, beside: PagePresentation?
    ) -> AnyView {
        let width = window.width
        let widths = columns.widths(in: width, sizes: sizes)
        let covered = columns == .one && page != nil
        // The conversation that was asked for stands over the last column, which is not drawn under it.
        let talking = columns != .one && chatHasCard && asking != nil && carded
        // A column's cards cast their shadows into the gutter beside it (`shadowRoom`); one column has none.
        let gutter = columns == .one ? 0 : sizes.side
        return AnyView(
            ZStack {
                ZStack {
                    HStack(alignment: .top, spacing: 0) {
                        day(
                            // While a conversation's card is open its own field is the one field to the assistant: the
                            // day's steps aside, and is back when the card is closed.
                            field: !talking, sections: columns == .three ? PaneSection.besideToday : PaneSection.allCases, controls: false,
                            shadowRoom: gutter, covered: covered, one: columns == .one, pageCovered: talking && columns == .two
                        )
                        .frame(minWidth: columns == .one ? nil : widths.first, maxWidth: columns == .one ? .infinity : widths.first)
                        .opacity(covered ? 0 : 1)
                        .allowsHitTesting(!covered)
                        .accessibilityHidden(covered)
                        .covered(covered)
                        // The row whose page stands in the page column is drawn as selected.
                        .environment(\.selectedRow, columns == .one ? nil : column.row)
                        if columns != .one {
                            pageColumn(column, page: beside, lead: lead, shadowRoom: gutter)
                                .frame(width: widths.page)
                                .givingWay(talking && columns == .two)
                        }
                        if columns == .three {
                            todayColumn(lead: lead, shadowRoom: gutter)
                                .frame(width: widths.today)
                                .givingWay(talking)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .center)
                    // The day's ink is its tint; a conversation over the last column keeps the chat's own.
                    .tint(TodayLook.ink.color)
                    if columns != .one, chatHasCard, carded, let asking {
                        chatCard(asking, lead: lead)
                            .frame(width: widths.last)
                            // Where the columns stand in the middle of a window wider than they are, over the last of them.
                            .padding(.trailing, max(0, (width - widths.total) / 2))
                            .frame(maxWidth: .infinity, alignment: .trailing)
                            // It comes over its column and gives it back, as the column under it fades and comes back.
                            .transition(.opacity)
                    }
                }
                // The room the system's window controls take is every column's, so their first cards stay on one line.
                .safeAreaInset(edge: .top, spacing: 0) { WindowControlsRoom() }
                if columns == .one, let route = state.path.last, let page {
                    PageView(page: page, back: back) { field }
                        .id(route)
                        .transition(reduced ? .opacity : .move(edge: .trailing).combined(with: .opacity))
                        .tint(TodayLook.ink.color)
                        .zIndex(1)
                        // The page covers the day: the replies on their way stand over its field, or its Save.
                        .environment(\.overField, AnyView(sendLines(one: true)))
                        .environment(\.cardPlace, .page(route))
                }
            }
            // The card comes over its column and gives it back as a panel of the day opens and closes.
            .animation(state.motion, value: asking?.id)
            .animation(state.motion, value: carded)
        )
    }

    /// The page column: the page that was opened, with the way back to
    /// what stood there; else the page of the row of Next that is selected,
    /// or of its first row, which has nowhere to go back to; else the list
    /// of projects. One page fades as the next comes.
    ///
    /// The page's card stands where every column's first card does,
    /// whatever its bar holds: the way back and the page's one control (a
    /// project's flag) stand in the bar's row above it, on the line the
    /// day's date is on (`PageScaffold`, `inColumn`).
    private func pageColumn(_ column: PageColumn, page: PagePresentation?, lead: CGFloat, shadowRoom: CGFloat) -> AnyView {
        // A page that was opened has the way back to what stood there; a row's own page has nowhere to go back to.
        let way: (() -> Void)? = column.back ? { back() } : nil
        return AnyView(
            ZStack(alignment: .top) {
                if let route = column.route, let page {
                    side(for: page, back: way).id(route).transition(.opacity).environment(\.cardPlace, .page(route))
                } else {
                    side(for: app.page(.projects), back: nil).transition(.opacity)
                }
            }
            .inColumn(lead: lead)
            .shadowRoom(shadowRoom))
    }

    /// Today in a column of its own, the last of three: the part as one
    /// column draws it, what yesterday left and what is done today first,
    /// then the timeline. It has no bar and no field, which are the first
    /// column's. It begins under the bar's row, where every column
    /// begins: its head level with the head that leads the first column,
    /// and its first line one head lower.
    private func todayColumn(lead: CGFloat, shadowRoom: CGFloat) -> AnyView {
        AnyView(PaneView(pane: app.pane, sections: [.today], bar: false, lead: lead).edgeFade(.top).shadowRoom(shadowRoom))
    }

    // MARK: The day and its page

    /// The day, and the page a route names: over the day where the window
    /// has one column for the two, beside it where it has a column each,
    /// the list of projects standing there while no page is open.
    ///
    /// The day is one view in every arrangement, so it keeps its place (how
    /// far it is scrolled, what is open in it) when the window changes its
    /// columns: a fold opened or closed, a device turned, a window resized.
    ///
    /// Over the day, a page comes in from the trailing edge and leaves the
    /// way it came; with Reduce Motion it fades in its place. The day stays
    /// where it is under the page and fades as the page covers it, so the
    /// screen is never empty between the two, and going back is to where
    /// the day was scrolled.
    ///
    /// - Parameters:
    ///   - beside: the page has a column of its own beside the day.
    ///   - side: that column's width where the conversation has the third
    ///     column and the day has the rest; nil where the two have the
    ///     window to themselves and stand in its middle.
    ///   - field: whether the field stands under the day and under a page
    ///     over it. Where the conversation has a column, its own field is
    ///     the one field.
    ///   - lead: the room the day's bar takes above its first card, where
    ///     the window has more than one column: a page stands its card
    ///     under as much, beside the day and beside the conversation
    ///     alike. Nil where the day has the window to itself.
    ///   - selected: the row of the day whose page stands beside it.
    private func layout(
        _ page: PagePresentation?, beside: Bool, side width: CGFloat?, field shown: Bool, lead: CGFloat?, selected: String?
    ) -> AnyView {
        let covered = !beside && page != nil
        let centred = beside && width == nil
        return AnyView(
            ZStack {
                HStack(alignment: .top, spacing: 0) {
                    // The room the system's window controls take is left above every column where there are several.
                    day(field: shown, controls: lead == nil, covered: covered, one: !beside)
                        .frame(minWidth: centred ? 420 : nil, idealWidth: centred ? 640 : nil, maxWidth: centred ? 700 : .infinity)
                        .opacity(covered ? 0 : 1)
                        .allowsHitTesting(!covered)
                        .accessibilityHidden(covered)
                        .covered(covered)
                        .environment(\.selectedRow, selected)
                    if beside {
                        // One page fades as the next comes, beside the day.
                        ZStack(alignment: .top) {
                            if let route = state.path.last, let page {
                                side(for: page, back: tabBack).id(route).transition(.opacity).environment(\.cardPlace, .page(route))
                            } else {
                                side(for: app.page(.projects), back: nil).transition(.opacity)
                            }
                        }
                        .inColumn(lead: lead)
                        .frame(minWidth: width ?? 340, idealWidth: width ?? 420, maxWidth: width ?? 520)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .center)
                if !beside, let route = state.path.last, let page {
                    AnyView(
                        Group {
                            // A page with nothing fixed at its bottom is told so by its type: an empty one would still be given a fade.
                            if usesIsland {
                                PageView(page: page, back: tabBack) { EmptyView() }
                            } else if shown {
                                PageView(page: page, back: back) { field }
                            } else {
                                PageView(page: page, back: back) { EmptyView() }
                            }
                        }
                        // Beside the conversation's column the page's card stands where that card does.
                        .inColumn(lead: lead)
                        .id(route)
                        .transition(pageMove)
                        .zIndex(1)
                        // The page covers the day: the replies on their way stand over its field, or its Save.
                        .environment(\.overField, AnyView(sendLines(one: true)))
                        .environment(\.cardPlace, .page(route))
                    )
                }
            }
        )
    }

    /// - Parameters:
    ///   - sections: the parts of the day the column holds: all of them but
    ///     where Next and Today have a column each.
    ///   - controls: whether the day leaves the room the system's window
    ///     controls take; false where whoever holds it leaves that room for
    ///     every column.
    ///   - shadowRoom: how far into the gutters the day's cards cast their
    ///     shadows (`shadowRoom`); none where the day has no column beside it
    ///     that is a card's neighbour.
    ///   - covered: a page covers the day: the replies on their way are
    ///     said at that page's bottom, and not here under it, and the
    ///     page's field is the one field.
    ///   - one: the window has one column for the day and a page.
    ///   - pageCovered: a conversation's card stands over the page column.
    // The day, its page column, Today's column and the conversation's card are each type-erased: their
    // concrete view types together outgrew a device's main-thread stack (iPad, three columns, a Release build),
    // which the simulator's larger stack never shows.
    private func day(
        field shown: Bool, sections: [PaneSection] = PaneSection.allCases, controls: Bool = true, shadowRoom: CGFloat = 0,
        covered: Bool = false, one: Bool = true, pageCovered: Bool = false
    ) -> AnyView {
        // The columns beside the day stand under the bar's room, in both arrangements.
        return AnyView(
            erasing: PaneView(
                pane: usesIsland ? app.pane.timeline : app.pane, sections: usesIsland ? sections.filter { $0 == .above || $0 == .today } : sections,
                openSettings: openSettings, barRoom: { measured($0) }, header: notices
            )
            // Before the field: it keeps the column's own width.
            .shadowRoom(shadowRoom)
            // Over the day's own field, and so placed before it: the nearer to the day, the higher.
            .safeAreaInset(edge: .bottom, spacing: 0) {
                if !covered { sendLines(one: one, pageCovered: pageCovered) }
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                if usesIsland {
                    // The day scrolls on under the island (`contentMargins` in PaneView).
                } else if shown {
                    if covered {
                        // The page over the day has the one field. The day's own is not kept under it: it was
                        // found by a screen reader there, a second "Add or ask" with its microphone and its
                        // conversation. Its room is kept, so the day stands where it was scrolled.
                        Color.clear.frame(height: fieldRoom).accessibilityHidden(true)
                    } else {
                        field.onGeometryChange(for: CGFloat.self) { proxy in
                            proxy.size.height
                        } action: { height in
                            fieldRoom = height
                        }
                    }
                }
            }
            .safeAreaInset(edge: .top, spacing: 0) {
                if controls { WindowControlsRoom() }
            }
            .edgeFade(.top))
    }

    /// The bar was laid out at a height. The first is taken as it is; a
    /// later one (something is said above the bar, or no longer) moves the
    /// columns beside the day as the day itself moves.
    private func measured(_ height: CGFloat) {
        guard barRoom != height else { return }
        if barRoom == nil { barRoom = height } else { withAnimation(state.motion) { barRoom = height } }
    }

    @ViewBuilder private var field: some View {
        // Above the keyboard it would lie over the field being typed in.
        if !state.writing { ComposerBar(composer: app.pane.composer, answer: app.pane.answer).edgeFade(.bottom).transition(.opacity) }
    }

    /// A page beside the day: the same page, without a field of its own.
    /// With no page open it is the list of projects, which has nowhere to
    /// go back to and so no bar: its own first line is the way to the
    /// priorities.
    private func side(for page: PagePresentation, back: (() -> Void)?) -> some View {
        PageView(page: page, back: back) { EmptyView() }
    }
}

extension View {
    /// Room for a column's shadows past its edges. A column is a scroll
    /// view, which cuts what it holds at its bounds: a card's shadow then
    /// stops half way across the gutter, as a straight line down the
    /// window. With this the scroll view reaches `room` further on both
    /// sides, as far as the cards of the column beside it, and its safe
    /// area keeps what it holds where it was.
    fileprivate func shadowRoom(_ room: CGFloat) -> some View {
        safeAreaPadding(.horizontal, room).padding(.horizontal, -room)
    }

    /// A column while a conversation stands over it: it is not drawn, so
    /// nothing of it shows past the card's edges, and nothing in it is
    /// touched or read out. It keeps its place, and is there when the
    /// conversation is closed.
    fileprivate func givingWay(_ covered: Bool) -> some View {
        opacity(covered ? 0 : 1).allowsHitTesting(!covered).accessibilityHidden(covered).covered(covered)
    }
}

extension PanePresentation {
    /// The rows behind the line that says Next holds more, as the day
    /// names them ("row:task:t-vendor"). They are on the screen only while
    /// that line is open (`ScreenPlaces.behind`), and a row opened there
    /// is closed with the line (`PaneViewState.toggle(_:holding:)`).
    var behindTheLine: Set<String> { Set(next.more?.rows.map { PaneItem.row($0.row).id } ?? []) }

    /// What in the day can still be finished, as a finish names it
    /// (`TodayCommand.finishing`): every row that is not done, each item
    /// of a routine that is not logged, each step not done of a task, each
    /// link a meeting's card still holds, each task that looks done and is
    /// offered under Next, and each row behind the line that says Next
    /// holds more.
    var unfinished: Set<String> {
        var out: Set<String> = []
        for line in next.lines {
            if case let .looksDone(rows) = line.opens { out.formUnion(rows.compactMap { $0.tick.command?.finishing }) }
        }
        for case let .meeting(meeting) in items {
            out.formUnion(meeting.card.related.compactMap { $0.remove?.command?.finishing })
        }
        // The rows of the day, and the ones the line under Next opens to: each can be ticked where it is drawn.
        let rows = items.compactMap { item -> Row? in if case let .row(row) = item { row } else { nil } } + (next.more?.rows.map(\.row) ?? [])
        for row in rows where row.state != .done {
            out.insert(row.id)
            // A suggested task's tick finishes its task, which the row's own name does not say.
            if case let .tick(button) = row.trailing, let key = button.command?.finishing { out.insert(key) }
            if case let .routine(card) = row.body {
                for item in card.items where item.logged == nil { out.insert(item.id) }
            }
            for step in row.steps?.items ?? [] where !step.done { out.insert("task:" + step.id) }
        }
        return out
    }
}

/// What is on the screen from the day's records: when it changes, what
/// changed is seen to move (`Motion`).
private struct Drawn: Equatable {
    var pane: PanePresentation
    var page: PagePresentation?
    /// The page in the page column, where the arrangement leads with Next.
    var beside: PagePresentation?
    var notices: [NoticeLine]
}

/// Top chrome backdrop covering the status bar / window controls and notices solidly in `ground.top`,
/// then softening below with `EdgeFade.reach` so scrolled rows never bleed behind top banners.
private struct IslandTopBackdrop: View {
    @Environment(\.ground) private var ground
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let colour = ground.top(scheme)
        VStack(spacing: 0) {
            colour
            LinearGradient(colors: [colour, colour.opacity(0)], startPoint: .top, endPoint: .bottom)
                .frame(height: EdgeFade.reach)
        }
        .padding(.bottom, -EdgeFade.reach)
        .ignoresSafeArea(edges: .top)
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}

/// One static tab page inside the horizontal Island strip.
private struct IslandPagerPage: View {
    var app: TodayPresentation
    var tab: IslandTab
    @Binding var scope: IslandScope
    var isSyncing = false

    var body: some View {
        IslandTabsView(app: app, tab: tab, scope: $scope, isSyncing: isSyncing, addsWindowControlsRoom: false, addsTopEdgeFade: false)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

/// A line between two of the island's columns: the ground's own, not a card's edge.
private struct IslandHairline: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        Rectangle().fill(TodayLook.line(scheme)).frame(width: 1).frame(maxHeight: .infinity).ignoresSafeArea(.container, edges: .vertical)
    }
}

#if os(macOS)
/// Local Escape-key monitor so Esc closes/pops the active Island panel even when AppKit
/// text controls (`TextField`/`TextEditor`) hold first responder.
private struct IslandEscapeMonitor: ViewModifier {
    var active: Bool
    var onEscape: @MainActor @Sendable () -> Bool

    @Environment(\.controlActiveState) private var controlActiveState
    @State private var monitor: Any?

    private var shouldMonitor: Bool { active && controlActiveState == .key }

    func body(content: Content) -> some View {
        content
            .onAppear { syncMonitor() }
            .onChange(of: shouldMonitor) { _, _ in syncMonitor() }
            .onDisappear { removeMonitor() }
    }

    private func syncMonitor() {
        guard shouldMonitor else {
            removeMonitor()
            return
        }
        guard monitor == nil else { return }
        let handle = onEscape
        monitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { event in
            let mods = event.modifierFlags.intersection([.command, .option, .control])
            guard event.keyCode == 53, mods.isEmpty else { return event }
            let consumed = MainActor.assumeIsolated {
                guard NSApp.modalWindow == nil else { return false }
                return handle()
            }
            return consumed ? nil : event
        }
    }

    private func removeMonitor() {
        if let monitor {
            NSEvent.removeMonitor(monitor)
            self.monitor = nil
        }
    }
}
#endif

extension DayScreen where Notices == EmptyView {
    init(
        app: TodayPresentation, path: [TodayRoute] = [], opened: Set<String> = [], showsDone: Bool? = nil, folded: Set<String>? = nil,
        finishing: (commands: [TodayCommand], began: Date, at: Date)? = nil, selected: String? = nil, asking: ChatDoor? = nil,
        seeking: StartPart? = nil, writing: Bool = false, screen: PaneViewState? = nil, alwaysIsland: Bool = false,
        isSyncing: Bool = false, focusStore: UserDefaults? = nil,
        send: @escaping @MainActor @Sendable (TodayCommand) -> Void = { _ in }, openSettings: (() -> Void)? = nil
    ) {
        self.init(
            app: app, path: path, opened: opened, showsDone: showsDone, folded: folded, finishing: finishing, selected: selected, asking: asking,
            seeking: seeking, writing: writing, screen: screen, alwaysIsland: alwaysIsland, isSyncing: isSyncing, focusStore: focusStore, send: send,
            openSettings: openSettings
        ) {
            EmptyView()
        }
    }
}
