import SwiftUI
import TodayCore

#if os(macOS)
import AppKit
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
    case now, tasks, updates, moss
    var id: String { rawValue }
    var title: String {
        switch self {
        case .now: "Now"
        case .tasks: "Tasks"
        case .updates: "Updates"
        case .moss: "Moss"
        }
    }

    var symbol: String {
        switch self {
        case .now: "sun.horizon"
        case .tasks: "checklist"
        case .updates: "tray.full"
        case .moss: "sparkles"
        }
    }

    /// The page the tab is; nil for the day itself and for Moss.
    var route: TodayRoute? {
        switch self {
        case .now: nil
        case .tasks: .openTasks
        case .updates: .updates
        case .moss: nil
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

/// A page of the island's that is no tab: the conversation, Settings.
enum IslandPage: Equatable { case chat, settings }

/// What opens in the bottom sliding detail panel over any tab.
enum IslandDetail: Equatable, Identifiable {
    case route(TodayRoute)
    case approval(ApprovalPresentation)
    case session(AgentSession)
    case update(IslandUpdateEntry)

    var id: String {
        switch self {
        case let .route(route): "route:\(route)"
        case let .approval(approval): approval.id
        case let .session(session): "session:\(session.id)"
        case let .update(entry): "update:\(entry.id)"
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
    /// Detail sheet navigation stack (`IslandDetailPanel`).
    var detailStack: [IslandDetail] = []
    /// The active detail item presented in the bottom sliding panel.
    var detail: IslandDetail? { detailStack.last }
    /// The route at the top of the detail stack, when inspecting a `TodayRoute`.
    var selectedRoute: TodayRoute? {
        if case let .route(route) = detail { route } else { nil }
    }
    var commandPaletteOpen = false
    /// ⌘F asked for the search: the tab that has one takes the keyboard and puts this down.
    var searchRequested = false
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

    func openDetail(_ item: IslandDetail) {
        withAnimation(Island.motion) { detailStack = [item] }
    }

    func pushDetail(_ item: IslandDetail) {
        withAnimation(Island.motion) {
            if detailStack.last != item { detailStack.append(item) }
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

    /// Single-column centered canvas across iPhone, iPad and Mac; records slide up from the bottom.
    static func columns(_ width: CGFloat) -> Int { 1 }

    /// Only the active tab is drawn in the single centered column.
    static func shown(_ columns: Int, tab: IslandTab) -> [IslandTab] { [tab] }

    /// All four tabs remain in the floating glass island bar across every width.
    static func offered(_ columns: Int) -> [IslandTab] { [.now, .tasks, .updates, .moss] }

    /// The tab marked active in the floating island bar.
    static func picked(_ columns: Int, tab: IslandTab) -> IslandTab? { tab }
}

/// The island: the tabs in one capsule of glass, the palette's ⌘K beside it and the chat's button beside that, each
/// in another; the chosen tab is a lens of tinted glass that moves from tab to tab. Four tabs and both buttons fit an
/// iPhone's width at the largest text size: the tabs share what is left and shrink their words before they overflow.
struct IslandBar: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Namespace private var lens
    /// The tab chosen; nil while one of the island's own pages stands.
    let tab: IslandTab?
    /// The tabs to offer: the ones the window's columns do not already show.
    var tabs: [IslandTab] = IslandTab.allCases
    /// What waits for a yes or no in Moss, as a mark on its tab.
    var mossBadge = 0
    var chatting = false
    var paletteOpen = false
    let pick: (IslandTab) -> Void
    let openPalette: () -> Void
    let chat: (() -> Void)?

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
        GlassEffectContainer(spacing: 10) {
            HStack(spacing: 10) {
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
                if let chat { chatButton(chat) }
            }
            .padding(.horizontal, 12)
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
                    .overlay(alignment: .topTrailing) {
                        if t == .moss, mossBadge > 0 { badge.offset(x: 9, y: -6) }
                    }
                Text(t.title).font(.system(size: 10.5 * scale, weight: .semibold)).lineLimit(1).minimumScaleFactor(0.8)
            }
            .foregroundStyle(chosen ? AnyShapeStyle(.ink) : AnyShapeStyle(.inkSecond))
            .padding(.horizontal, 4)
            .frame(minWidth: 48, maxWidth: 68 * scale, minHeight: 48 * scale)
            .background {
                if chosen {
                    Capsule().fill(TodayLook.ink.color.opacity(0.13)).matchedGeometryEffect(id: "lens", in: lens)
                }
            }
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(t == .moss && mossBadge > 0 ? "\(t.title), \(mossBadge) waiting" : t.title)
        .accessibilityAddTraits(chosen ? .isSelected : [])
    }

    private var badge: some View {
        Text(mossBadge > 9 ? "9+" : "\(mossBadge)")
            .font(.system(size: 9, weight: .bold)).foregroundStyle(.white)
            .padding(.horizontal, 4).frame(minWidth: 15, minHeight: 15)
            .background(Color.red, in: Capsule())
            .accessibilityHidden(true)
    }

    /// Search and capture: "⌘K" where there is a keyboard and room, a magnifier otherwise.
    private var paletteButton: some View {
        Button(action: openPalette) {
            HStack(spacing: 5) {
                Image(systemName: "magnifyingglass").font(.system(size: 16 * scale, weight: .medium))
                if roomy { Text("⌘K").font(.system(size: 13 * scale, weight: .semibold)) }
            }
            .foregroundStyle(.ink)
            .padding(.horizontal, roomy ? 14 : 0)
            .frame(minWidth: 48, minHeight: 48 * scale)
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .glassEffect(paletteOpen ? .regular.tint(TodayLook.ink.color.opacity(0.25)).interactive() : .regular.interactive(), in: Capsule())
        .help("Search and add (⌘K)")
        .accessibilityLabel("Search, add or ask")
        .accessibilityAddTraits(paletteOpen ? .isSelected : [])
    }

    /// Moss is always there: a round button that slides the conversation up.
    private func chatButton(_ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: chatting ? "chevron.down" : "bubble.left.fill").font(.system(size: 16 * scale, weight: .medium))
                .foregroundStyle(.ink)
                .frame(width: 48, height: 48 * scale)
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .glassEffect(chatting ? .regular.tint(TodayLook.ink.color.opacity(0.25)).interactive() : .regular.interactive(), in: Circle())
        .help("Ask Moss")
        .accessibilityLabel(chatting ? "Close the conversation" : "Ask Moss")
        .accessibilityAddTraits(chatting ? .isSelected : [])
    }
}

/// The conversation as a panel that slides up from the bottom over what is
/// on the screen, which stays where it was: what it is about at its top,
/// a way to slide it down, and the chat's own screen under them.
struct IslandChatPanel<Conversation: View>: View {
    @Environment(\.sizes) private var sizes
    var about: String?
    var close: () -> Void
    @ViewBuilder var conversation: () -> Conversation
    @State private var drag: CGFloat = 0

    var body: some View {
        GeometryReader { proxy in
            VStack(spacing: 0) {
                VStack(spacing: 8) {
                    Capsule().fill(.inkQuiet).frame(width: 36, height: 5).padding(.top, 8)
                    HStack(spacing: 8) {
                        Image(systemName: "sparkles").foregroundStyle(.ink)
                        Text("Moss").font(sizes.font(.headline, weight: .bold)).foregroundStyle(.ink)
                        if let about {
                            Text(about).font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.ink).lineLimit(1)
                                .padding(.horizontal, 10).padding(.vertical, 4)
                                .background(TodayLook.ink.color.opacity(0.14), in: Capsule())
                        }
                        Spacer(minLength: 4)
                        Button(action: close) {
                            Image(systemName: "chevron.down").font(sizes.text.body.weight(.semibold)).foregroundStyle(.ink)
                                .frame(width: 32, height: 32).contentShape(Circle())
                        }
                        .buttonStyle(.plain)
                        .glassEffect(.regular.interactive(), in: Circle())
                        .accessibilityLabel("Close the conversation")
                    }
                    .padding(.horizontal, 16)
                }
                .padding(.bottom, 6)
                .contentShape(Rectangle())
                .gesture(
                    DragGesture()
                        .onChanged { drag = max(0, $0.translation.height) }
                        .onEnded { value in
                            if value.translation.height > 120 { close() }
                            withAnimation(Island.motion) { drag = 0 }
                        })
                conversation()
            }
            .frame(maxWidth: 720)
            .frame(height: min(proxy.size.height * 0.72, max(420, proxy.size.height - 80)))
            .background(.card.opacity(0.92), in: UnevenRoundedRectangle(topLeadingRadius: 28, topTrailingRadius: 28, style: .continuous))
            .glassEffect(.regular, in: UnevenRoundedRectangle(topLeadingRadius: 28, topTrailingRadius: 28, style: .continuous))
            .shadow(color: .black.opacity(0.25), radius: 24, y: -4)
            .offset(y: drag)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottom)
        }
        .ignoresSafeArea(.container, edges: .bottom)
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
