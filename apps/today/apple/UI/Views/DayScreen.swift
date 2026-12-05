import SubstrateScreens
import SubstrateUI
import SwiftUI
import TodayCore

#if canImport(UIKit)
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
    /// What this window's island has open: its tab, the record beside it, the palette, the filters. One a window.
    @State private var nav = IslandNav()
    /// How many columns the island has now (`Island.columns`), for what a tap opens (`actions`).
    @State private var currentColumns = 1
    /// How many pages from the horizontal strip (`Now`, `Tasks`, `Updates`) fit beside any docked panel.
    @State private var currentVisibleTabColumns = 1
    /// Scroll position binding for the horizontal `[Now, Tasks, Updates]` pager strip.
    @State private var scrollPosition = ScrollPosition(id: IslandTab.now)
    /// Target page during a programmatic tab scroll so intermediate pages don't fight the lens.
    @State private var programmaticScrollTarget: IslandTab?
    @AppStorage("island.tasks.scope") private var projectScope: IslandScope = .all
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
        /// It was opened with no words to send: to write in.
        let writes: Bool

        init(door: ChatDoor, message: String?) {
            self.door = door
            self.message = message
            writes = message == nil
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
        send: @escaping @MainActor @Sendable (TodayCommand) -> Void = { _ in }, openSettings: (() -> Void)? = nil,
        @ViewBuilder notices: @escaping () -> Notices
    ) {
        self.app = app
        self.alwaysIsland = alwaysIsland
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
        _asking = State(initialValue: asking.map { Asking(door: $0, message: nil) })
        // A screen first drawn with a conversation open has its card from its first drawing.
        _carded = State(initialValue: asking != nil)
    }

    var body: some View {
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
        GeometryReader { proxy in
            // The window's whole height: under a keyboard the room left is lower, and the columns must stay as they are.
            let height = proxy.size.height + proxy.safeAreaInsets.top + proxy.safeAreaInsets.bottom
            let islandMetrics = IslandLayoutMetrics(width: proxy.size.width, asking: asking != nil, detail: nav.detail != nil)
            let columns = DayColumns.fit(width: proxy.size.width, height: height, chat: dayDoor != nil && !usesIsland, sizes: sizes)
            let wide = NextColumns.fit(width: proxy.size.width, height: height, sizes: sizes)
            let stands = standing(columns: columns, wide: wide, column: column, entries: entries)
            // A conversation that was asked for has a card where the arrangement leads with Next and the window
            // has more than one column.
            let wantsCard = arrangement == .next && wide != .one && chatHasCard && asking != nil
            ZStack {
                // One ground under every column: the conversation stands on it as a card, as a page does, and
                // the window is one place from edge to edge.
                GroundView(ground: app.pane.ground)
                if usesIsland {
                    islandContent(page, metrics: islandMetrics)
                } else {
                    switch arrangement {
                    case .day:
                        let chatWidth = columns.chatWidth(in: proxy.size.width, sizes: sizes)
                        let pageBeside = columns == .beside || columns == .all
                        HStack(spacing: 0) {
                            layout(
                                page, beside: pageBeside,
                                side: columns == .all ? columns.sideWidth(in: proxy.size.width - chatWidth, sizes: sizes) : nil,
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
                    case .next:
                        parts(wide, in: CGSize(width: proxy.size.width, height: height), lead: lead, page: page, column: column, beside: beside)
                    }
                }
                if usesIsland, let over = nav.page {
                    islandPage(over).transition(.opacity).zIndex(2)
                }
            }
            .environment(\.islandColumns, islandMetrics.columns)
            .onChange(of: islandMetrics.columns, initial: true) { _, count in currentColumns = count }
            .onChange(of: islandMetrics.visibleTabColumns, initial: true) { _, newVisible in
                currentVisibleTabColumns = newVisible
                let target = Island.targetLeadingTab(for: nav.tab, current: nav.leadingTab, visible: newVisible)
                let hadPosition = scrollPosition.viewID(type: IslandTab.self) != nil
                scrollToTab(target, animated: hadPosition)
            }
            // Light or dark is the ground's to say, for every column: a card is dark on the closing ground
            // whatever the system's mode, the conversation's card with the rest.
            .environment(\.colorScheme, app.pane.ground.scheme(in: system))
            // The ground spans the window's whole height: what is fixed over the day draws it as it lies there.
            .environment(\.windowHeight, height)
            .sheet(item: Binding(get: { nav.projectPicker }, set: { nav.projectPicker = $0 })) { request in
                IslandProjectPickerSheet(request: request) {
                    nav.projectPicker = nil
                }
                #if os(macOS)
                .frame(minWidth: 360, idealWidth: 420, maxWidth: 480, minHeight: 380, idealHeight: 500)
                #else
                .preferredColorScheme(app.pane.ground.sheetScheme)
                .presentationBackground(TodayLook.card.color)
                .presentationDragIndicator(.visible)
                #endif
            }
            .overlay(alignment: .bottom) {
                if usesIsland {
                    islandBottomOverlay(metrics: islandMetrics)
                }
            }
            .overlay {
                if usesIsland, nav.commandPaletteOpen {
                    IslandCommandPalette(
                        app: app, askMoss: askMossAbout, openSettings: openSettings,
                        close: { withAnimation(Island.motion) { nav.commandPaletteOpen = false } }
                    )
                    // An overlay stands outside the ground's scheme, which is the one the palette is drawn in.
                    .environment(\.colorScheme, app.pane.ground.scheme(in: system))
                    .zIndex(3)
                }
            }
            .background { if usesIsland { islandShortcuts } }
            // Under a conversation's sheet nothing of the window is seen: a reply's card there shows its send
            // to nobody, and the sheet has the send's line.
            .covered(sheetAsking.wrappedValue != nil)
            .onChange(of: stands, initial: true) { _, stands in
                chatBeside = stands.chatBeside
                chatOverPage = stands.chatOverPage
                state.selecting(stands.selects)
            }
            .onChange(of: wantsCard, initial: true) { _, wanted in card(wanted) }
            // Every card of the first drawing has appeared, and said which send it shows.
            .onAppear { settled = true }
            .onChange(of: settled) { _, _ in linesMove = true }
            // A page is on the screen: the core is told, since a project's page has what its timeline was written from read.
            .onChange(of: stands.onScreen, initial: true) { _, route in
                if let route { send(.opened(route)) }
            }
        }
        // What the day changes by itself moves as what a tap changes does (`Motion`): the current item is
        // finished and the next takes its place, an answer arrives over the field, a row of updates is
        // read. While an answer is being written the day changes with every word, and is drawn at once.
        .animation(app.writing ? nil : Motion.panel(still: reduced), value: Drawn(pane: app.pane, page: page, beside: beside, notices: app.notices))
        .onChange(of: reduced, initial: true) { _, reduced in state.reduced = reduced }
        // What was just sent is in the day now: it is drawn from its records again. And what the replies on
        // their way did since is followed: a screen reader hears it.
        .onChange(of: app.pane) { before, pane in
            state.followed(open: stillOpen(pane))
            state.followed(sends: pane.sends, after: before.sends, reply: reply(of:))
        }
        // A task the island's Tasks tab ticked leaves the open ones in its own drawing, which is not the pane's.
        .onChange(of: app.island.openTaskIDs) { _, _ in
            state.followed(open: stillOpen(app.pane))
        }
        // A tab chosen from anywhere (the palette) stands in place of whatever page was open.
        .onChange(of: nav.tab) { _, newTab in
            if !state.path.isEmpty { state.path = [] }
            if nav.page != nil { nav.page = nil }
            let target = Island.targetLeadingTab(for: newTab, current: nav.leadingTab, visible: currentVisibleTabColumns)
            if programmaticScrollTarget != target,
                nav.leadingTab != target || scrollPosition.viewID(type: IslandTab.self) != target
            {
                scrollToTab(target, animated: true)
            }
        }
        // Selecting a record while chat is docked in multi-column mode replaces docked chat with the inspector,
        // and scrolls the horizontal strip if needed so the source tab stays visible beside the right column.
        .onChange(of: nav.detailFocusCount) { _, _ in
            if currentColumns >= 2, nav.detail != nil, asking != nil {
                withAnimation(Island.motion) { asking = nil }
            }
            let rightOpen = currentColumns >= 2 && (nav.detail != nil || asking != nil)
            let nextVisible = Island.visibleTabColumns(for: currentColumns, rightPanelOpen: rightOpen)
            let target = Island.targetLeadingTab(for: nav.tab, current: nav.leadingTab, visible: nextVisible)
            if nav.leadingTab != target || scrollPosition.viewID(type: IslandTab.self) != target {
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
        #if os(iOS)
        // The keyboard, for the conversation's card, which is made once it has gone (`card`).
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { _ in keyboardUp = true }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardDidHideNotification)) { _ in
            keyboardUp = false
            if cardWaits {
                cardWaits = false
                carded = true
            }
        }
        #endif
        .environment(state)
        .environment(nav)
        .environment(\.islandOpenSettings, openSettings)
        .environment(\.islandAskMoss, chatScreen == nil ? nil : islandAsk)
        .environment(\.pane, actions)
        .environment(\.words, app.words)
        .environment(\.ground, app.pane.ground)
        // A finish waits a few seconds so it can be taken back; leaving
        // the app or the screen sends what waits, so none is lost.
        .onChange(of: scenePhase) { _, phase in
            if phase != .active { state.flush() }
        }
        .onDisappear { state.flush() }
        // A link the app was opened with: its page takes the place of whatever was open, and the day's own closes it.
        .onChange(of: links?.waiting, initial: true) { _, waiting in
            guard waiting != nil, let link = links?.take() else { return }
            if chatOverPage { asking = nil }
            withAnimation(state.motion) { state.path = link.route.map { [$0] } ?? [] }
        }
        .sensoryFeedback(.impact(weight: .light), trigger: state.begun)
        .sensoryFeedback(.success, trigger: state.sent)
        // The chat's screen is its own: it stands over the day in the app's
        // tint, not the day's ink, so it is attached outside them. Where
        // the conversation has a place beside the day there is no sheet:
        // that place shows what was asked for.
        .sheet(item: sheetAsking) { asking in
            if usesIsland {
                islandChat(asking, presentation: .sheet)
                    // The sheet covers the window: a send that counts under it has its line here, with its Stop.
                    .safeAreaInset(edge: .bottom, spacing: 0) {
                        SendLinesOver(sends: app.pane.sends, state: state, actions: actions, words: app.words)
                    }
                    #if os(macOS)
                .frame(minWidth: 520, idealWidth: 640, minHeight: 560, idealHeight: 760)
                    #else
                .preferredColorScheme(app.pane.ground.sheetScheme)
                .presentationBackground(TodayLook.card.color)
                .presentationDragIndicator(.visible)
                    #endif
            } else {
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
            }
        }
        #if DEBUG
        // A debug build asked to open on the day's conversation, so its
        // screen can be looked at with nothing pressed (`TodayDebug`).
        .task {
            guard TodayDebug.value("SUBSTRATE_TODAY_CHAT") != nil else { return }
            // The day is read after the screen appears: wait for its conversation, a few seconds at most.
            for _ in 0 ..< 40 where app.pane.composer.chat == nil { try? await Task.sleep(for: .milliseconds(250)) }
            guard asking == nil, let door = app.pane.composer.chat else { return }
            chat?(door, nil)
        }
        #endif
    }

    private var actions: PaneActions {
        let openURL = openURL
        let state = state
        return PaneActions(
            // Every command goes through what the screen keeps: what finishes a thing waits there where it can be
            // taken back, and what keeps a thing takes back what waited to close it (`PaneViewState.send`).
            send: { command in state.send(command, deliver: send) },
            open: { route in
                // The page that was asked for has the page column: a conversation that stood over it gives it back.
                if chatOverPage { asking = nil }
                // Another page is asked for: what a step asked to see of the one before is asked for no more.
                state.sought = nil
                // In island mode every record opens in the detail panel (docked right column on iPad/Mac, sliding sheet on phone); tab routes switch tabs.
                if usesIsland {
                    switch route {
                    case .openTasks:
                        pickTab(.tasks)
                    case .updates:
                        pickTab(.updates)
                    default:
                        nav.page = nil
                        if nav.detail != nil {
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
            chat: chat)
    }

    /// Opens a conversation over the day in `IslandChatPanel`, where the app
    /// has the chat's screen.
    private var chat: (@MainActor @Sendable (ChatDoor, String?) -> Void)? {
        guard chatScreen != nil else { return nil }
        let state = state
        return { door, message in
            state.flush()
            asking = Asking(door: door, message: message)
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
        var hasDockedChat: Bool
        var hasDockedDetail: Bool
        var hasRightPanel: Bool
        var visibleTabColumns: Int
        var tabAreaWidth: CGFloat
        var pageWidth: CGFloat

        init(width: CGFloat, asking: Bool, detail: Bool) {
            columns = Island.columns(width)
            hasDockedChat = columns >= 2 && asking
            hasDockedDetail = columns >= 2 && !hasDockedChat && detail
            hasRightPanel = hasDockedChat || hasDockedDetail
            visibleTabColumns = Island.visibleTabColumns(for: columns, rightPanelOpen: hasRightPanel)
            if hasRightPanel {
                let slotWidth = max(1, (width - 1) / CGFloat(visibleTabColumns + 1))
                tabAreaWidth = slotWidth * CGFloat(visibleTabColumns)
                pageWidth = slotWidth
            } else {
                tabAreaWidth = width
                pageWidth = max(1, width / CGFloat(visibleTabColumns))
            }
        }
    }

    /// Adaptive 1/2/3/4-column horizontal-strip Island layout across iPhone, iPad, and Mac.
    @ViewBuilder private func islandContent(_ page: PagePresentation?, metrics: IslandLayoutMetrics) -> some View {
        VStack(spacing: 0) {
            VStack(spacing: 0) {
                WindowControlsRoom(showsBackground: false)
                // Empty while nothing is said: horizontal room only, so it takes no height.
                notices().padding(.horizontal, sizes.side)
            }
            .frame(maxWidth: .infinity)
            .background { IslandTopBackdrop() }
            .zIndex(1)
            HStack(alignment: .top, spacing: 0) {
                islandTabPager(metrics: metrics, page: page)
                if metrics.hasRightPanel {
                    IslandHairline()
                    islandRightColumn(hasDockedChat: metrics.hasDockedChat)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            }
            .zIndex(0)
        }
    }

    @ViewBuilder private func islandTabPager(metrics: IslandLayoutMetrics, page: PagePresentation?) -> some View {
        GeometryReader { pagerProxy in
            let pageHeight = max(1, pagerProxy.size.height)
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 0) {
                    ForEach(Array(IslandTab.allCases.enumerated()), id: \.element) { index, tab in
                        let isCovered = !state.path.isEmpty && tab == nav.tab
                        IslandPagerPage(
                            app: app,
                            tab: tab,
                            scope: $projectScope,
                            coveredRoute: isCovered ? state.path.last : nil,
                            coveredPage: isCovered ? page : nil,
                            reduced: reduced,
                            back: back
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
        .frame(width: metrics.hasRightPanel ? metrics.tabAreaWidth : nil)
        .frame(maxWidth: metrics.hasRightPanel ? nil : .infinity, maxHeight: .infinity)
    }

    @ViewBuilder private func islandRightColumn(hasDockedChat: Bool) -> some View {
        if hasDockedChat, let asking {
            islandChat(asking, presentation: .column)
        } else if let detail = nav.detail {
            IslandDetailPanel(
                app: app, detail: detail, canGoBack: nav.detailStack.count > 1, presentation: .column,
                back: { nav.popDetail() }, close: { nav.closeDetail() }
            )
        }
    }

    /// ⌘K, ⌘F and Esc, from a hardware keyboard: buttons with no size, since a shortcut needs a control to stand on.
    @ViewBuilder private var islandShortcuts: some View {
        let escapes = !nav.commandPaletteOpen && (asking != nil || nav.detail != nil || nav.page != nil)
        ZStack {
            Button("Search and add") { withAnimation(Island.motion) { nav.commandPaletteOpen.toggle() } }
                .keyboardShortcut("k", modifiers: .command)
            Button("Find") {
                let visibleTabs = Island.visibleTabs(leading: nav.leadingTab, visible: currentVisibleTabColumns)
                if visibleTabs == [.now] {
                    withAnimation(Island.motion) { nav.commandPaletteOpen = true }
                } else if visibleTabs.contains(.tasks) && !visibleTabs.contains(.updates) {
                    nav.searchRequestedTab = .tasks
                } else if visibleTabs.contains(.updates) && !visibleTabs.contains(.tasks) {
                    nav.searchRequestedTab = .updates
                } else {
                    nav.searchRequestedTab = nav.tab == .updates ? .updates : .tasks
                }
            }
            .keyboardShortcut("f", modifiers: .command)
            // While the palette stands it has its own Esc: two would be one too many.
            if escapes {
                Button("Close") { escape() }.keyboardShortcut(.escape, modifiers: [])
            }
        }
        .frame(width: 0, height: 0).opacity(0).accessibilityHidden(true)
    }

    /// Esc closes one thing: the conversation, else the top detail panel, else a page of the island's.
    private func escape() {
        if asking != nil {
            withAnimation(Island.motion) { asking = nil }
        } else if nav.detailStack.count > 1 {
            nav.popDetail()
        } else if nav.detail != nil {
            nav.closeDetail()
        } else if nav.page != nil {
            withAnimation(Island.motion) { nav.page = nil }
        }
    }

    /// What can still be finished, as a finish names it (`TodayCommand.finishing`, "task:" and the id): the day's
    /// own, and every open task the island's tabs list, whichever tab ticked it.
    private func stillOpen(_ pane: PanePresentation) -> Set<String> {
        pane.unfinished.union(app.island.openTaskIDs.map { "task:" + $0 })
    }

    /// Persistent day chat or record-scoped conversation sliding up from the bottom, presented in a sheet, or docked in a right column.
    private func islandChat(_ asking: Asking, presentation: IslandChatPresentation = .overlay) -> AnyView {
        let isDay = asking.door.scope.hasPrefix("day:")
        let about: String? = isDay ? nil : asking.door.name
        let subtitle: String? = isDay ? app.pane.bar.date : nil
        let openMossSettings: (() -> Void)? =
            isDay
            ? {
                withAnimation(Island.motion) {
                    self.asking = nil
                    nav.openDetail(.mossSettings)
                }
            }
            : nil
        return AnyView(
            erasing: IslandChatPanel(
                about: about,
                subtitle: subtitle,
                presentation: presentation,
                onOpenSettings: openMossSettings,
                close: { withAnimation(Island.motion) { self.asking = nil } }
            ) {
                conversation(asking.door, request: asking.id, closes: false, writes: true)
                    .id(asking.id)
            })
    }

    @ViewBuilder private func islandBottomOverlay(metrics: IslandLayoutMetrics) -> some View {
        let showsModalDetail = metrics.columns == 1 && nav.detail != nil
        let showsOverlayChat = metrics.columns == 1 && asking != nil && !usesNativeChatSheet
        ZStack(alignment: .bottom) {
            HStack(spacing: 0) {
                VStack(spacing: 0) {
                    // A reply on its way has its line, with its Stop, above the island whatever tab is shown.
                    SendLinesOver(sends: app.pane.sends, state: state, actions: actions, words: app.words)
                    IslandBar(
                        tab: nav.page == nil ? nav.tab : nil,
                        activeRange: nav.page == nil ? Island.visibleRange(leading: nav.leadingTab, visible: metrics.visibleTabColumns) : nil,
                        tabs: Island.offered(visibleTabColumns: metrics.visibleTabColumns),
                        chatOpen: asking != nil,
                        paletteOpen: nav.commandPaletteOpen,
                        compactPalette: metrics.tabAreaWidth < 430,
                        pick: pickTab,
                        openPalette: { withAnimation(Island.motion) { nav.commandPaletteOpen.toggle() } },
                        openChat: chatScreen != nil ? { toggleDayChat() } : nil
                    )
                }
                .frame(width: metrics.hasRightPanel ? metrics.tabAreaWidth : nil)
                .frame(maxWidth: metrics.hasRightPanel ? nil : .infinity)
                if metrics.hasRightPanel {
                    Spacer(minLength: 0)
                }
            }
            if showsModalDetail || showsOverlayChat {
                Color.black.opacity(0.32)
                    .ignoresSafeArea()
                    .contentShape(Rectangle())
                    .onTapGesture {
                        if showsOverlayChat {
                            withAnimation(Island.motion) { self.asking = nil }
                        } else {
                            nav.closeDetail()
                        }
                    }
                    .transition(.opacity)
                    .zIndex(1)
                    .accessibilityHidden(true)
            }
            if showsModalDetail, let detail = nav.detail {
                IslandDetailPanel(
                    app: app, detail: detail, canGoBack: nav.detailStack.count > 1,
                    back: { nav.popDetail() }, close: { nav.closeDetail() }
                )
                .transition(.move(edge: .bottom))
                .zIndex(2)
            }
            if showsOverlayChat, let asking {
                islandChat(asking, presentation: .overlay)
                    .transition(.move(edge: .bottom))
                    .zIndex(3)
            }
        }
        .animation(.easeOut(duration: 0.22), value: showsModalDetail || showsOverlayChat)
        .animation(.snappy(duration: 0.28), value: nav.detail?.id)
        .animation(.snappy(duration: 0.28), value: asking?.id)
    }

    private func toggleDayChat() {
        if asking != nil {
            withAnimation(Island.motion) { asking = nil }
        } else if let door = app.pane.composer.chat, let chat {
            chat(door, nil)
        }
    }

    /// Settings, as a page of the island's in place of the tabs' content: on the day's ground, its column
    /// no wider than a page's, ending above the island.
    @ViewBuilder private func islandPage(_ over: IslandPage) -> some View {
        ZStack {
            GroundView(ground: app.pane.ground)
            Group {
                switch over {
                case .settings:
                    VStack(alignment: .leading, spacing: 0) {
                        // Done and Esc: Settings is never a page with no way out.
                        IslandHeader(title: "Settings", line: nil) {
                            Button("Done") { withAnimation(Island.motion) { nav.page = nil } }
                                .keyboardShortcut(.escape, modifiers: [])
                                .fixedSize()
                        }
                        .padding(.horizontal, sizes.side).padding(.top, sizes.columnTop)
                        SettingsView().scrollContentBackground(.hidden)
                    }
                }
            }
            .frame(maxWidth: 760)
            .safeAreaInset(edge: .bottom, spacing: 0) { Color.clear.frame(height: Island.room) }
        }
    }

    /// Opens Today's persistent Moss chat panel when "Ask Moss" is triggered without a specific record door.
    private var islandAsk: () -> Void {
        {
            if let door = app.pane.composer.chat, let chat { chat(door, nil) }
        }
    }

    /// The palette's "Ask Moss": the conversation opens with the words sent as it does; where the app has no chat the
    /// words go to the assistant from the core.
    private func askMossAbout(_ words: String) {
        if let door = app.pane.composer.chat, let chat {
            chat(door, words)
        } else {
            actions.ask(.day, words)
        }
    }

    /// A tab of the island: scrolls the horizontal strip when needed and preserves multi-column docked panels.
    private func pickTab(_ tab: IslandTab) {
        if chatOverPage { asking = nil }
        if nav.page != nil { nav.page = nil }
        if currentColumns == 1 && !nav.detailStack.isEmpty {
            nav.detailStack.removeAll()
        }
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

    /// A sheet stands over the window: the conversation's, or the one
    /// whoever holds the screen put up.
    private var sheeted: Bool { under || sheetAsking.wrappedValue != nil }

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

    private var usesNativeChatSheet: Bool {
        #if os(iOS)
        !chatBeside && (!usesIsland || currentColumns == 1)
        #else
        !chatBeside && !usesIsland
        #endif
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
                guard shown == nil, !chatBeside else { return }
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
                door, { take(request) },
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

    /// The words a request was made with, once: they are the conversation's from here.
    private func take(_ request: UUID?) -> String? {
        guard let request, var asked = asking, asked.id == request, let message = asked.message else { return nil }
        asked.message = nil
        asking = asked
        return message
    }

    /// The conversation in a column of its own, beside the day: the day's,
    /// or the one a thing's box opened, which Done closes back to the
    /// day's. Its card stands where the day's first card does, under the
    /// room the day's bar takes (`lead`).
    private func chatColumn(day: ChatDoor, lead: CGFloat) -> some View {
        // What was asked for of the day's own conversation is the day's conversation: nothing to close back to.
        let thing = asking.flatMap { $0.door.scope == day.scope ? nil : $0 }
        let card = RoundedRectangle(cornerRadius: sizes.cardRadius, style: .continuous)
        // The column's one navigation stack, for as long as the column is there: a conversation takes another's
        // place inside it. A stack made with each conversation, while the keyboard a question was typed on was
        // leaving, kept the keyboard's room, and the chat's field stood half way up the column.
        return NavigationStack {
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
    ) -> some View {
        let width = window.width
        let widths = columns.widths(in: width, sizes: sizes)
        let covered = columns == .one && page != nil
        // The conversation that was asked for stands over the last column, which is not drawn under it.
        let talking = columns != .one && chatHasCard && asking != nil && carded
        // A column's cards cast their shadows into the gutter beside it (`shadowRoom`); one column has none.
        let gutter = columns == .one ? 0 : sizes.side
        return ZStack {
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
    ) -> some View {
        let covered = !beside && page != nil
        let centred = beside && width == nil
        return ZStack {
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
            }
        }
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

/// One tab page inside the horizontal Island strip, without `AnyView` type erasure or per-page top chrome.
private struct IslandPagerPage: View {
    var app: TodayPresentation
    var tab: IslandTab
    @Binding var scope: IslandScope
    var coveredRoute: TodayRoute?
    var coveredPage: PagePresentation?
    var reduced: Bool
    var back: () -> Void

    var body: some View {
        let covered = coveredRoute != nil && coveredPage != nil
        ZStack {
            IslandTabsView(app: app, tab: tab, scope: $scope, addsWindowControlsRoom: false, addsTopEdgeFade: false)
                .opacity(covered ? 0 : 1)
                .allowsHitTesting(!covered)
            if let route = coveredRoute, let page = coveredPage {
                PageView(page: page, back: back) { EmptyView() }
                    .frame(maxWidth: 760)
                    .frame(maxWidth: .infinity)
                    .id(route)
                    .transition(reduced ? .opacity : .move(edge: .trailing).combined(with: .opacity))
                    .zIndex(1)
                    .environment(\.cardPlace, .page(route))
            }
        }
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

extension DayScreen where Notices == EmptyView {
    init(
        app: TodayPresentation, path: [TodayRoute] = [], opened: Set<String> = [], showsDone: Bool? = nil, folded: Set<String>? = nil,
        finishing: (commands: [TodayCommand], began: Date, at: Date)? = nil, selected: String? = nil, asking: ChatDoor? = nil,
        seeking: StartPart? = nil, writing: Bool = false, screen: PaneViewState? = nil, alwaysIsland: Bool = false,
        send: @escaping @MainActor @Sendable (TodayCommand) -> Void = { _ in }, openSettings: (() -> Void)? = nil
    ) {
        self.init(
            app: app, path: path, opened: opened, showsDone: showsDone, folded: folded, finishing: finishing, selected: selected, asking: asking,
            seeking: seeking, writing: writing, screen: screen, alwaysIsland: alwaysIsland, send: send, openSettings: openSettings
        ) {
            EmptyView()
        }
    }
}
