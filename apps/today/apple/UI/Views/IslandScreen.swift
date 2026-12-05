import SwiftUI
import TodayCore

#if os(macOS)
import AppKit
#elseif canImport(UIKit)
import UIKit
#endif

// A quick prototype (proposal 112, the island): the day's screen as three
// tabs on a floating island, with the chat's button beside it. The tabs are
// the screen's own: Timeline is the day's Today part, Tasks and Updates are
// the pages of every open task and of updates. DayScreen draws them.

/// Whether the island stands in place of the day's field.
enum Island {
    static let key = "today.island"
    static let room: CGFloat = 96
}

enum IslandTab: String, CaseIterable, Identifiable {
    case now, tasks, updates
    var id: String { rawValue }
    var title: String {
        switch self {
        case .now: "Now"
        case .tasks: "Tasks"
        case .updates: "Updates"
        }
    }

    var symbol: String {
        switch self {
        case .now: "sun.horizon"
        case .tasks: "checklist"
        case .updates: "tray.full"
        }
    }

    /// The page the tab is; nil for the day itself.
    var route: TodayRoute? {
        switch self {
        case .now: nil
        case .tasks: .openTasks
        case .updates: .updates
        }
    }

    /// The tab whose page is at the bottom of what is open.
    static func of(_ path: [TodayRoute]) -> IslandTab {
        switch path.first {
        case .openTasks: .tasks
        case .updates: .updates
        default: .now
        }
    }
}

/// What the Tasks tab lists: the open tasks, the suggested ones that wait for an answer, or the ones waiting on someone.
enum IslandTasksMode: String, CaseIterable, Identifiable {
    case open, suggested, waiting
    var id: String { rawValue }
    var title: String {
        switch self {
        case .open: "Open"
        case .suggested: "Suggested"
        case .waiting: "Waiting"
        }
    }
}

/// How the Tasks tab groups what it lists.
enum IslandTasksGrouping: String, CaseIterable, Identifiable {
    case project, priority, flat
    var id: String { rawValue }
    var title: String {
        switch self {
        case .project: "Project"
        case .priority: "Priority"
        case .flat: "Flat"
        }
    }
}

/// How the Updates tab groups its feed.
enum IslandUpdatesGrouping: String, CaseIterable, Identifiable {
    case time, project
    var id: String { rawValue }
    var title: String {
        switch self {
        case .time: "Time"
        case .project: "Project"
        }
    }
}

// MARK: - What the screen tells the views under it

private struct IslandOpenSettingsKey: EnvironmentKey {
    nonisolated(unsafe) static let defaultValue: (() -> Void)? = nil
}

private struct IslandAskMossKey: EnvironmentKey {
    nonisolated(unsafe) static let defaultValue: (() -> Void)? = nil
}

private struct IslandColumnsKey: EnvironmentKey {
    static let defaultValue = 1
}

extension EnvironmentValues {
    /// Opens Settings, where the screen has a way to; nil in a drawing.
    var islandOpenSettings: (() -> Void)? {
        get { self[IslandOpenSettingsKey.self] }
        set { self[IslandOpenSettingsKey.self] = newValue }
    }

    /// Opens the day's conversation with Moss; nil where the app has no chat.
    var islandAskMoss: (() -> Void)? {
        get { self[IslandAskMossKey.self] }
        set { self[IslandAskMossKey.self] = newValue }
    }

    /// How many columns the window has (`Island.columns`).
    var islandColumns: Int {
        get { self[IslandColumnsKey.self] }
        set { self[IslandColumnsKey.self] = newValue }
    }
}

extension Island {
    /// What the Timeline keeps of the day: no task, done or not (they are the Tasks tab's), so not what yesterday
    /// left, the plan, what is urgent, or "Earlier today", which counts the tasks done.
    static func keeps(_ item: PaneItem) -> Bool {
        switch item {
        case .earlier, .unfinished: false
        case let .row(row):
            switch row.body {
            case .task, .heard, .urgent, .yesterday, .plan: false
            default: true
            }
        default: true
        }
    }

    /// The tab whose page this is, at the bottom of what is open: drawn with no way back, since the island is it.
    static func root(_ path: [TodayRoute]) -> Bool {
        path.count == 1 && IslandTab.of(path) != .now
    }
}

extension PanePresentation {
    /// The day as the island's Timeline draws it.
    var timeline: PanePresentation {
        var pane = self
        pane.above = above.filter(Island.keeps)
        pane.today.items = today.items.filter(Island.keeps)
        return pane
    }
}

/// A page of the island's that is no tab: Settings.
enum IslandPage: Equatable { case settings }

/// What opens in the bottom sliding detail panel over any tab.
enum IslandDetail: Equatable, Identifiable {
    case route(TodayRoute)
    case approval(ApprovalPresentation)
    case session(AgentSession)
    case update(IslandUpdateEntry)
    case run(AgentRunPresentation)
    case mossSettings

    var id: String {
        switch self {
        case let .route(route): "route:\(route)"
        case let .approval(approval): approval.id
        case let .session(session): "session:\(session.id)"
        case let .update(entry): "update:\(entry.id)"
        case let .run(run): "run:\(run.id)"
        case .mossSettings: "moss-settings"
        }
    }
}

/// Priority/flag filter on the Island Tasks tab.
enum IslandTaskFlagFilter: String, CaseIterable, Hashable, Identifiable {
    case urgent, high, medium, low

    var id: String { rawValue }

    var title: String {
        switch self {
        case .urgent: "Urgent"
        case .high: "High"
        case .medium: "Medium"
        case .low: "Low"
        }
    }

    var flag: Flag? {
        switch self {
        case .high: .high
        case .medium: .medium
        case .low: .low
        case .urgent: nil
        }
    }
}

/// What one window of the island has open: the tab, the page over it, the
/// bottom detail sheet stack, the palette, and the Tasks and Updates tabs'
/// filters. Each window holds its own (`DayScreen`).
@MainActor @Observable final class IslandNav {
    #if DEBUG
    /// The one peek SUBSTRATE_TODAY_PEEK asks for has been made.
    static var peeked = false
    #endif
    /// Kept for the tests that read it; the screens use the one in their environment.
    static let shared = IslandNav()
    var page: IslandPage?
    /// Now at first; a debug build may be started on another (`SUBSTRATE_TODAY_TAB`).
    var tab: IslandTab = .now
    /// Secondary workspace tab shown beside Now in 3-column mode when a right panel is open.
    var workspaceTab: IslandTab = .tasks
    /// Detail sheet navigation stack (`IslandDetailPanel`).
    var detailStack: [IslandDetail] = []
    /// Incremented whenever the user focuses/opens a detail record so docked chat steps aside on re-taps too.
    var detailFocusCount = 0
    /// The active detail item presented in the bottom sliding panel or right column.
    var detail: IslandDetail? { detailStack.last }
    /// The route at the top of the detail stack, when inspecting a `TodayRoute`.
    var selectedRoute: TodayRoute? {
        if case let .route(route) = detail { route } else { nil }
    }
    var projectPicker: IslandProjectPickerRequest?
    var commandPaletteOpen = false
    /// ⌘F asked for search in a specific tab: only that tab opens its filter search and clears this.
    var searchRequestedTab: IslandTab?
    /// Multi-select project filter shared by Tasks and Updates; empty means follow `scope`.
    var selectedProjects: Set<String> = []
    /// Single-project convenience accessor preserved for row shortcuts and tests.
    var selectedProject: String? {
        get { selectedProjects.count == 1 ? selectedProjects.first : nil }
        set { selectedProjects = newValue.map { [IslandProjectOption.key($0)] } ?? [] }
    }
    var tasksMode: IslandTasksMode = .open
    var tasksGroupBy: IslandTasksGrouping = .project
    var tasksSourceFilter: RecordKind?
    var tasksFlagFilters: Set<IslandTaskFlagFilter> = []
    var tasksFiltersOpen = false
    var updatesGroupBy: IslandUpdatesGrouping = .project
    var updatesSourceFilter: RecordKind?
    var updatesUnreadOnly = false
    var updatesFiltersOpen = false

    init() {
        #if DEBUG
        if let name = TodayDebug.value("SUBSTRATE_TODAY_TAB") {
            tab = name == "timeline" ? .now : IslandTab(rawValue: name) ?? .now
        }
        #endif
    }

    func show(_ page: IslandPage) { self.page = page }
    func toggle(_ page: IslandPage) { self.page = self.page == page ? nil : page }

    func selectProject(_ id: String?) { selectedProject = id }
    func clearProject() { selectedProjects.removeAll() }
    func presentProjectPicker(_ request: IslandProjectPickerRequest) { projectPicker = request }

    func openDetail(_ item: IslandDetail, from sourceTab: IslandTab? = nil) {
        withAnimation(Island.motion) {
            if let sourceTab {
                tab = sourceTab
                if sourceTab == .tasks || sourceTab == .updates {
                    workspaceTab = sourceTab
                }
            }
            detailStack = [item]
            detailFocusCount += 1
        }
    }

    func pushDetail(_ item: IslandDetail) {
        withAnimation(Island.motion) {
            if detailStack.last != item { detailStack.append(item) }
            detailFocusCount += 1
        }
    }

    func popDetail() {
        withAnimation(Island.motion) {
            if !detailStack.isEmpty { detailStack.removeLast() }
        }
    }

    func closeDetail() {
        withAnimation(Island.motion) { detailStack.removeAll() }
    }

    /// A record in the detail sheet; nil closes it.
    func inspect(_ route: TodayRoute?) {
        if let route { openDetail(.route(route)) } else { closeDetail() }
    }

    /// What is open in place, by id: rows and folded sections. The island's own, not the day's
    /// (`PaneViewState`), whose opening also selects rows and moves the scroll.
    var opened: Set<String> = []
    func isOpen(_ id: String) -> Bool { opened.contains(id) }
    func flip(_ id: String) {
        withAnimation(Island.motion) {
            if opened.contains(id) { opened.remove(id) } else { opened.insert(id) }
        }
    }
}

extension Island {
    /// The one motion of what opens and folds in place: short, and with no bounce.
    static let motion = Animation.snappy(duration: 0.24)
    /// What opens in place comes in after the room for it is made, and leaves at once: nothing is drawn twice
    /// while the rows around it move.
    @MainActor static var reveal: AnyTransition { .asymmetric(insertion: .opacity.animation(.easeOut(duration: 0.16).delay(0.1)), removal: .identity) }

    /// Adaptive 1/2/3 columns across iPhone, iPad, and Mac (`820pt` -> 2, `1160pt` -> 3).
    static func columns(_ width: CGFloat) -> Int { width >= 1160 ? 3 : width >= 820 ? 2 : 1 }

    /// Secondary companion tab shown in 2-column mode when no inspector or chat occupies the right column.
    static func companion(for tab: IslandTab) -> IslandTab {
        switch tab {
        case .now: .tasks
        case .tasks: .updates
        case .updates: .now
        }
    }

    /// Tabs drawn side by side across the active columns.
    static func shown(
        _ columns: Int, tab: IslandTab, workspace: IslandTab = .tasks, rightPanelOpen: Bool = false
    ) -> [IslandTab] {
        switch columns {
        case 3...:
            if rightPanelOpen {
                return [.now, workspace == .updates ? .updates : .tasks]
            }
            return [.now, .tasks, .updates]
        case 2:
            return rightPanelOpen ? [tab] : [tab, companion(for: tab)]
        default:
            return [tab]
        }
    }

    /// Tabs offered inside the floating `IslandBar`: hidden in 3 columns when all 3 tabs are visible,
    /// narrowed to `[Tasks, Updates]` in 3 columns when a right panel is open beside Now, and all 3 otherwise.
    static func offered(_ columns: Int, rightPanelOpen: Bool = false) -> [IslandTab] {
        switch columns {
        case 3...:
            return rightPanelOpen ? [.tasks, .updates] : []
        default:
            return [.now, .tasks, .updates]
        }
    }

    /// The tab marked active in the floating `IslandBar`.
    static func picked(
        _ columns: Int, tab: IslandTab, workspace: IslandTab = .tasks, rightPanelOpen: Bool = false
    ) -> IslandTab? {
        switch columns {
        case 3...:
            guard rightPanelOpen else { return nil }
            return workspace == .updates ? .updates : .tasks
        default:
            return tab
        }
    }
}

/// The island: the tabs in one capsule of glass with the ⌘K search pill and the
/// floating Moss chat button beside it. Three tabs, ⌘K, and Chat fit an iPhone's
/// width at the largest text size; swiping up on the bar also opens Today's chat.
struct IslandBar: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Namespace private var lens
    /// The tab chosen; nil while one of the island's own pages stands.
    let tab: IslandTab?
    /// The tabs to offer: the ones the window's columns do not already show.
    var tabs: [IslandTab] = IslandTab.allCases
    var chatOpen = false
    var paletteOpen = false
    var compactPalette = false
    let pick: (IslandTab) -> Void
    let openPalette: () -> Void
    var openChat: (() -> Void)? = nil

    /// A fixed size drawn at the text size's scale, but never past what an iPhone has room for.
    private var scale: CGFloat { min(sizes.scale, 1.15) }
    private var roomy: Bool {
        #if os(macOS)
        true
        #else
        sizeClass == .regular
        #endif
    }

    var body: some View {
        GlassEffectContainer(spacing: 8) {
            HStack(spacing: 8) {
                if tabs.count > 1 {
                    HStack(spacing: 0) {
                        ForEach(tabs) { t in tabButton(t) }
                    }
                    .padding(4)
                    .glassEffect(.regular.interactive(), in: Capsule())
                    .animation(.spring(response: 0.35, dampingFraction: 0.8), value: tab)
                    .layoutPriority(1)
                }
                paletteButton
                if let openChat {
                    chatButton(openChat)
                }
            }
            .padding(.horizontal, 12)
            .simultaneousGesture(
                DragGesture(minimumDistance: 16)
                    .onEnded { value in
                        if value.translation.height < -24, abs(value.translation.height) > abs(value.translation.width) {
                            openChat?()
                        }
                    }
            )
        }
        .padding(.bottom, 14)
    }

    private func tabButton(_ t: IslandTab) -> some View {
        let chosen = tab == t
        return Button {
            pick(t)
        } label: {
            VStack(spacing: 2) {
                Image(systemName: t.symbol).font(.system(size: 17 * scale, weight: .medium))
                Text(t.title).font(.system(size: 10.5 * scale, weight: .semibold)).lineLimit(1).minimumScaleFactor(0.8)
            }
            .foregroundStyle(chosen ? AnyShapeStyle(.ink) : AnyShapeStyle(.inkSecond))
            .padding(.horizontal, 4)
            .frame(minWidth: 48, maxWidth: 64 * scale, minHeight: 48 * scale)
            .background {
                if chosen {
                    Capsule().fill(TodayLook.ink.color.opacity(0.13)).matchedGeometryEffect(id: "lens", in: lens)
                }
            }
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(t.title)
        .accessibilityAddTraits(chosen ? .isSelected : [])
    }

    /// Search and capture: "⌘K" where there is a keyboard and room, a magnifier otherwise.
    private var paletteButton: some View {
        let showsShortcut = roomy && !compactPalette
        return Button(action: openPalette) {
            HStack(spacing: 5) {
                Image(systemName: "magnifyingglass").font(.system(size: 16 * scale, weight: .medium))
                if showsShortcut { Text("⌘K").font(.system(size: 13 * scale, weight: .semibold)) }
            }
            .foregroundStyle(.ink)
            .padding(.horizontal, showsShortcut ? 14 : 0)
            .frame(minWidth: 48, minHeight: 48 * scale)
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .glassEffect(paletteOpen ? .regular.tint(TodayLook.ink.color.opacity(0.25)).interactive() : .regular.interactive(), in: Capsule())
        .help("Search and add (⌘K)")
        .accessibilityLabel("Search, add or ask")
        .accessibilityAddTraits(paletteOpen ? .isSelected : [])
    }

    /// Always-present floating Moss button (tap or swipe up on the bar) for Today's persistent chat.
    private func chatButton(_ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: "sparkles")
                .font(.system(size: 16 * scale, weight: .semibold))
                .foregroundStyle(chatOpen ? AnyShapeStyle(.ink) : AnyShapeStyle(.mossWords))
                .frame(minWidth: 48, minHeight: 48 * scale)
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .glassEffect(
            chatOpen ? .regular.tint(TodayLook.moss.color.opacity(0.30)).interactive() : .regular.interactive(),
            in: Circle()
        )
        .help("Chat with Moss")
        .accessibilityLabel("Chat with Moss")
        .accessibilityAddTraits(chatOpen ? .isSelected : [])
    }
}

/// Presentation container for `IslandChatPanel`: 1-column bottom overlay, native iOS `.sheet`,
/// or a docked right-hand column in 2- and 3-column layouts on macOS and iPadOS.
enum IslandChatPresentation: Equatable { case overlay, sheet, column }

/// Persistent day-chat or record-scoped conversation panel sliding up from the
/// bottom when opened, matching `IslandDetailPanel` styling with a single
/// header and no inner navigation bar chrome.
struct IslandChatPanel<Conversation: View>: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    @Environment(\.windowHeight) private var windowHeight
    var about: String?
    var subtitle: String? = nil
    var presentation: IslandChatPresentation = .overlay
    var onOpenSettings: (() -> Void)? = nil
    var close: () -> Void
    @ViewBuilder var conversation: () -> Conversation
    @State private var drag: CGFloat = 0
    #if os(iOS)
    @State private var keyboardVisible = false
    #endif

    init(
        about: String?,
        subtitle: String? = nil,
        presentation: IslandChatPresentation = .overlay,
        onOpenSettings: (() -> Void)? = nil,
        close: @escaping () -> Void,
        @ViewBuilder conversation: @escaping () -> Conversation
    ) {
        self.about = about
        self.subtitle = subtitle
        self.presentation = presentation
        self.onOpenSettings = onOpenSettings
        self.close = close
        self.conversation = conversation
    }

    init(
        about: String?,
        subtitle: String? = nil,
        presentedInSheet: Bool,
        onOpenSettings: (() -> Void)? = nil,
        close: @escaping () -> Void,
        @ViewBuilder conversation: @escaping () -> Conversation
    ) {
        self.init(
            about: about,
            subtitle: subtitle,
            presentation: presentedInSheet ? .sheet : .overlay,
            onOpenSettings: onOpenSettings,
            close: close,
            conversation: conversation
        )
    }

    private var panelHeight: CGFloat {
        let available = windowHeight ?? 760
        return max(320, min(available * 0.80, max(460, available - 72)))
    }

    @ViewBuilder private func chatHeader(showsGrabber: Bool, topPadding: CGFloat = 18) -> some View {
        let header = VStack(spacing: 10) {
            if showsGrabber {
                HStack {
                    Spacer()
                    Capsule().fill(.inkQuiet.opacity(0.55)).frame(width: 36, height: 4)
                    Spacer()
                }
                .padding(.top, 8)
            }

            HStack(spacing: 10) {
                IslandTypeBadge(symbol: "sparkles", tone: .moss, size: 32)
                VStack(alignment: .leading, spacing: 2) {
                    Text(about == nil ? "MOSS" : "CHAT WITH MOSS")
                        .font(sizes.font(.caption2, weight: .semibold))
                        .foregroundStyle(.inkSecond)
                        .lineLimit(1)
                    Text(about ?? "Today's chat")
                        .font(sizes.font(.headline, weight: .bold))
                        .foregroundStyle(.ink)
                        .lineLimit(1)
                    if let subtitle, !subtitle.isEmpty {
                        Text(subtitle)
                            .font(sizes.font(.caption))
                            .foregroundStyle(.inkSecond)
                            .lineLimit(1)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)

                if let onOpenSettings {
                    Button(action: onOpenSettings) {
                        Image(systemName: "slider.horizontal.3")
                            .font(sizes.font(.caption, weight: .bold))
                            .foregroundStyle(.ink)
                            .frame(width: 30, height: 30)
                            .contentShape(Circle())
                    }
                    .buttonStyle(.plain)
                    .glassEffect(.regular.interactive(), in: Circle())
                    .help("Configure Moss")
                    .accessibilityLabel("Configure Moss")
                }

                Button(action: close) {
                    Image(systemName: "xmark")
                        .font(sizes.font(.caption, weight: .bold))
                        .foregroundStyle(.ink)
                        .frame(width: 30, height: 30)
                        .contentShape(Circle())
                }
                .buttonStyle(.plain)
                .glassEffect(.regular.interactive(), in: Circle())
                .accessibilityLabel("Close the conversation")
            }
            .padding(.top, showsGrabber ? 0 : topPadding)
            .padding(.horizontal, 18)
            .padding(.bottom, 10)
        }

        if showsGrabber {
            header
                .contentShape(Rectangle())
                .gesture(
                    DragGesture()
                        .onChanged { drag = max(0, $0.translation.height) }
                        .onEnded { value in
                            if value.translation.height > 120 { close() }
                            withAnimation(Island.motion) { drag = 0 }
                        })
        } else {
            header
        }
    }

    var body: some View {
        switch presentation {
        case .sheet:
            VStack(spacing: 0) {
                chatHeader(showsGrabber: false, topPadding: 18)
                Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
                conversation()
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    #if os(iOS)
                .padding(.bottom, keyboardVisible ? 0 : 8)
                    #endif
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(TodayLook.card.color.ignoresSafeArea())
            #if os(iOS)
            .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { _ in
                withAnimation(.easeOut(duration: 0.25)) { keyboardVisible = true }
            }
            .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillHideNotification)) { _ in
                withAnimation(.easeOut(duration: 0.25)) { keyboardVisible = false }
            }
            #endif

        case .column:
            VStack(spacing: 0) {
                chatHeader(showsGrabber: false, topPadding: sizes.columnTop)
                Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
                conversation()
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(TodayLook.card.color.ignoresSafeArea())

        case .overlay:
            #if os(macOS)
            let shape = RoundedRectangle(cornerRadius: 24, style: .continuous)
            #else
            let shape = UnevenRoundedRectangle(topLeadingRadius: 26, topTrailingRadius: 26, style: .continuous)
            #endif

            VStack(spacing: 0) {
                chatHeader(showsGrabber: true)
                Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
                conversation()
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            .frame(maxWidth: 680)
            #if os(macOS)
            .frame(height: panelHeight)
            .background(.card.opacity(0.96), in: shape)
            .glassEffect(.regular, in: shape)
            .clipShape(shape)
            .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
            .shadow(color: .black.opacity(0.22), radius: 26, y: 6)
            .offset(y: drag)
            .padding(.horizontal, 16)
            .padding(.bottom, 16)
            #else
            .frame(maxHeight: panelHeight)
            .background {
                shape.fill(TodayLook.card.color.opacity(0.96))
                .ignoresSafeArea(edges: .bottom)
            }
            .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
            .shadow(color: .black.opacity(0.22), radius: 26, y: 6)
            .offset(y: drag)
            #endif
        }
    }
}

#if os(macOS)
/// The menu bar's Size menu: ⌘1 iPhone, ⌘2 iPad portrait, ⌘3 iPad landscape.
public struct IslandSizeCommands: Commands {
    public init() {}
    public var body: some Commands {
        CommandMenu("Size") {
            ForEach(IslandSizes.sizes, id: \.0) { name, size, key in
                Button("\(name), \(Int(size.width)) × \(Int(size.height))") { IslandSizes.resize(size) }.keyboardShortcut(key, modifiers: .command)
            }
        }
    }
}

/// The window at an iPhone's, an iPad's held upright and an iPad's turned size: ⌘1, ⌘2, ⌘3.
struct IslandSizes: View {
    static let sizes: [(String, CGSize, KeyEquivalent)] = [
        ("iPhone", CGSize(width: 402, height: 874), "1"),
        ("iPad portrait", CGSize(width: 834, height: 1194), "2"),
        ("iPad landscape", CGSize(width: 1194, height: 834), "3"),
    ]

    var body: some View {
        Menu {
            ForEach(Self.sizes, id: \.0) { name, size, key in
                Button("\(name), \(Int(size.width)) × \(Int(size.height))") { Self.resize(size) }
            }
        } label: {
            Label("Size", systemImage: "rectangle.3.group")
        }
        .help("Window size: ⌘1 iPhone, ⌘2 iPad portrait, ⌘3 iPad landscape")
    }

    static func resize(_ size: CGSize) {
        guard let window = NSApp.keyWindow ?? NSApp.windows.first(where: \.isVisible) else { return }
        let content = NSRect(origin: .zero, size: size)
        var frame = window.frameRect(forContentRect: content)
        let screen = window.screen?.visibleFrame ?? .zero
        frame.size.height = min(frame.height, screen.height)
        frame.origin.x = window.frame.minX
        frame.origin.y = max(screen.minY, window.frame.maxY - frame.height)
        window.setFrame(frame, display: true, animate: true)
    }
}
#endif
