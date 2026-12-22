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
    static let blurBackdropKey = "today.island.blurBackdrop"
    static let room: CGFloat = 96
}

enum IslandTab: String, CaseIterable, Identifiable {
    case now, tasks, updates
    var id: String { rawValue }
    var title: String {
        switch self {
        case .now: "Today"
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

/// What the Tasks tab lists: open & suggested tasks, suggested only, or tasks waiting on someone.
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
    case project, horizon, priority, flat
    var id: String { rawValue }
    var title: String {
        switch self {
        case .project: "Project"
        case .horizon: "Horizon"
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

private struct InsideIslandSheetKey: EnvironmentKey {
    static let defaultValue = false
}

private struct IslandPresentationKey: EnvironmentKey {
    static let defaultValue: TodayPresentation? = nil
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

    /// True while rendering inside an `IslandSheetFrame` so nested record/picker/chat triggers push rather than replace.
    var insideIslandSheet: Bool {
        get { self[InsideIslandSheetKey.self] }
        set { self[InsideIslandSheetKey.self] = newValue }
    }

    /// Current Island presentation snapshot used to validate target routes before opening `"Not here"`.
    var islandPresentation: TodayPresentation? {
        get { self[IslandPresentationKey.self] }
        set { self[IslandPresentationKey.self] = newValue }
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

/// Input mode of the bottom-anchored command sheet.
enum IslandCommandMode: String, Equatable {
    case search
    case add
}

/// Container presentation style for `IslandSheetFrame`.
enum IslandSheetPresentation: Equatable {
    case popup
    case nativeSheet
}

/// Body sizing behavior inside `IslandSheetFrame`.
enum IslandSheetBodyMode: Equatable {
    case fitted(anchor: UnitPoint = .top)
    case filled
}

/// Outside-tap behavior on macOS and regular iPadOS popups.
enum IslandSheetDismissal: Equatable {
    case persistent
    case transient
}

/// What opens in the bottom sliding detail panel over any tab.
enum IslandDetail: Equatable, Identifiable {
    case route(TodayRoute)
    case attachment(ContextAttachment)
    case approval(ApprovalPresentation)
    case session(AgentSession)
    case update(IslandUpdateEntry)
    case run(AgentRunPresentation)
    case mossSettings
    case playbooks

    var id: String {
        switch self {
        case let .route(route): "route:\(route)"
        case let .attachment(attachment): "attachment:\(attachment.id)"
        case let .approval(approval): approval.id
        case let .session(session): "session:\(session.id)"
        case let .update(entry): "update:\(entry.id)"
        case let .run(run): "run:\(run.id)"
        case .mossSettings: "moss-settings"
        case .playbooks: "playbooks"
        }
    }
}

/// Canonical 5-route transient sheet stack inside `IslandSheetFrame`.
enum IslandSheetRoute: Identifiable, Equatable {
    case detail(IslandDetail)
    case chat(id: UUID)
    case command(IslandCommandMode)
    case filters
    case projectPicker(IslandProjectPickerRequest)

    var id: String {
        switch self {
        case let .detail(detail): "detail:\(detail.id)"
        case let .chat(id): "chat:\(id.uuidString)"
        case let .command(mode): "command:\(mode.rawValue)"
        case .filters: "filters"
        case let .projectPicker(request): "picker:\(request.id.uuidString)"
        }
    }

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.id == rhs.id
    }

    var dismissal: IslandSheetDismissal {
        .transient
    }

    var prefersLargeDetent: Bool {
        switch self {
        case .chat, .command, .projectPicker: true
        case .detail, .filters: false
        }
    }

    var autoFocusesInput: Bool {
        switch self {
        case .command:
            true
        case .projectPicker:
            #if os(macOS)
            true
            #else
            false
            #endif
        case .detail, .chat, .filters:
            false
        }
    }
}

/// Unified priority filter across Now, Tasks, and Updates.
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

    func matches(flag projectOrItemFlag: Flag?, isUrgent: Bool = false) -> Bool {
        switch self {
        case .urgent: isUrgent
        case .high: !isUrgent && projectOrItemFlag == .high
        case .medium: !isUrgent && projectOrItemFlag == .medium
        case .low: !isUrgent && projectOrItemFlag == .low
        }
    }
}

/// How an active project filter combines with an active priority filter.
enum IslandPriorityCombineMode: String, CaseIterable, Hashable, Identifiable {
    /// Show everything in the selected projects/scope PLUS matching priority items from other projects.
    case either
    /// Narrow to only matching priority items inside the selected projects/scope.
    case both

    var id: String { rawValue }

    var title: String {
        switch self {
        case .either: "Projects + Priority"
        case .both: "Only matching"
        }
    }

    var shortLabel: String {
        switch self {
        case .either: "+ or"
        case .both: "and"
        }
    }
}

/// What one window of the island has open: the tab, the unified transient
/// sheet stack, filter state, and drafts. Each window holds its own (`DayScreen`).
@MainActor @Observable final class IslandNav {
    static let focusStorageKey = "island.focus.state"

    private struct IslandFocusSnapshot: Codable, Equatable {
        var selectedProjects: [String]
        var sourceFilter: String?
        var tasksMode: String
        var tasksGroupBy: String
        var tasksFlagFilters: [String]
        var priorityCombineMode: String
        var includeProjectPriority: Bool
        var updatesGroupBy: String
        var updatesUnreadOnly: Bool
    }

    @ObservationIgnored private let storage: UserDefaults?
    @ObservationIgnored private var isHydrating = false

    #if DEBUG
    /// The one peek SUBSTRATE_TODAY_PEEK asks for has been made.
    static var peeked = false
    #endif
    /// Now at first; a debug build may be started on another (`SUBSTRATE_TODAY_TAB`).
    var tab: IslandTab = .now
    /// Leading visible page in the horizontal multi-page strip (`Now`, `Tasks`, `Updates`).
    var leadingTab: IslandTab = .now
    /// Unified `IslandSheet` navigation stack (`IslandSheetFrame`).
    var sheetStack: [IslandSheetRoute] = []
    /// Top transient sheet route currently shown, if any.
    var sheet: IslandSheetRoute? { sheetStack.last }
    /// The active detail item when the top sheet route is `.detail`.
    var detail: IslandDetail? {
        if case let .detail(detail) = sheet { detail } else { nil }
    }
    /// The route at the top of the sheet stack when inspecting a `TodayRoute`.
    var selectedRoute: TodayRoute? {
        if case let .route(route) = detail { route } else { nil }
    }
    /// Hoisted draft query for `.command` (`⌘K` search or add task) preserved across push/pop.
    var commandQuery = ""
    /// Selected project for `.command(.add)` preserved across pushing `.projectPicker`.
    var commandProjectID: String? = nil
    /// Hoisted search query for `.projectPicker`.
    var projectSearchQuery = ""
    /// Whether any `.command` sheet is currently open at the top of the stack.
    var isCommandOpen: Bool {
        if case .command = sheet { true } else { false }
    }
    /// Whether a `.chat` route currently lives in the sheet stack (visible or under pushed settings).
    var isChatActive: Bool {
        sheetStack.contains {
            if case .chat = $0 { true } else { false }
        }
    }
    var isFiltersOpen: Bool { sheet == .filters }

    /// Multi-select project focus shared across Needs you, Tasks, and Updates; empty means follow `scope`.
    var selectedProjects: Set<String> = [] { didSet { persistFocus() } }
    /// Single-project convenience accessor preserved for row shortcuts and tests.
    var selectedProject: String? {
        get { selectedProjects.count == 1 ? selectedProjects.first : nil }
        set { selectedProjects = newValue.map { [IslandProjectOption.key($0)] } ?? [] }
    }
    /// Global record-origin source filter shared across Needs you, Tasks, and Updates.
    var sourceFilter: RecordKind? { didSet { persistFocus() } }
    var tasksMode: IslandTasksMode = .open { didSet { persistFocus() } }
    var tasksGroupBy: IslandTasksGrouping = .project { didSet { persistFocus() } }
    var tasksFlagFilters: Set<IslandTaskFlagFilter> = [] { didSet { persistFocus() } }
    /// How project selection combines with priority filters (`either` = union by default, `both` = intersection).
    var priorityCombineMode: IslandPriorityCombineMode = .either { didSet { persistFocus() } }
    /// When filtering by priority with Projects = All, also include items whose project carries a matching priority.
    var includeProjectPriority: Bool = true { didSet { persistFocus() } }
    var updatesGroupBy: IslandUpdatesGrouping = .project { didSet { persistFocus() } }
    var updatesUnreadOnly = false { didSet { persistFocus() } }

    init(storage: UserDefaults? = nil) {
        self.storage = storage
        #if DEBUG
        if let name = TodayDebug.value("SUBSTRATE_TODAY_TAB") {
            let initial = name == "timeline" ? .now : IslandTab(rawValue: name) ?? .now
            tab = initial
            leadingTab = initial
        }
        #endif
        if let storage,
            let data = storage.data(forKey: Self.focusStorageKey),
            let saved = try? JSONDecoder().decode(IslandFocusSnapshot.self, from: data)
        {
            isHydrating = true
            selectedProjects = Set(saved.selectedProjects.map(IslandProjectOption.key))
            sourceFilter = saved.sourceFilter.flatMap(RecordKind.init(rawValue:))
            tasksMode = IslandTasksMode(rawValue: saved.tasksMode) ?? .open
            tasksGroupBy = IslandTasksGrouping(rawValue: saved.tasksGroupBy) ?? .project
            tasksFlagFilters = Set(saved.tasksFlagFilters.compactMap(IslandTaskFlagFilter.init(rawValue:)))
            priorityCombineMode = IslandPriorityCombineMode(rawValue: saved.priorityCombineMode) ?? .either
            includeProjectPriority = saved.includeProjectPriority
            updatesGroupBy = IslandUpdatesGrouping(rawValue: saved.updatesGroupBy) ?? .project
            updatesUnreadOnly = saved.updatesUnreadOnly
            isHydrating = false
        }
    }

    private func persistFocus() {
        guard !isHydrating, let storage else { return }
        let snapshot = IslandFocusSnapshot(
            selectedProjects: selectedProjects.sorted(),
            sourceFilter: sourceFilter?.rawValue,
            tasksMode: tasksMode.rawValue,
            tasksGroupBy: tasksGroupBy.rawValue,
            tasksFlagFilters: tasksFlagFilters.map(\.rawValue).sorted(),
            priorityCombineMode: priorityCombineMode.rawValue,
            includeProjectPriority: includeProjectPriority,
            updatesGroupBy: updatesGroupBy.rawValue,
            updatesUnreadOnly: updatesUnreadOnly
        )
        if let data = try? JSONEncoder().encode(snapshot) {
            storage.set(data, forKey: Self.focusStorageKey)
        }
    }

    func selectProject(_ id: String?) { selectedProject = id }
    func clearProject() { selectedProjects.removeAll() }

    func openSheet(_ route: IslandSheetRoute, from sourceTab: IslandTab? = nil) {
        withAnimation(Island.motion) {
            if let sourceTab { tab = sourceTab }
            if case .projectPicker = route { projectSearchQuery = "" }
            sheetStack = [route]
        }
    }

    func pushSheet(_ route: IslandSheetRoute) {
        withAnimation(Island.motion) {
            guard sheetStack.last != route else { return }
            if case .projectPicker = route { projectSearchQuery = "" }
            sheetStack.append(route)
        }
    }

    func popSheet() {
        withAnimation(Island.motion) {
            guard !sheetStack.isEmpty else { return }
            let popped = sheetStack.removeLast()
            if case .projectPicker = popped { projectSearchQuery = "" }
        }
    }

    func closeSheet() {
        withAnimation(Island.motion) {
            sheetStack.removeAll()
            commandQuery = ""
            projectSearchQuery = ""
        }
    }

    func openDetail(_ item: IslandDetail, from sourceTab: IslandTab? = nil) {
        openSheet(.detail(item), from: sourceTab)
    }

    func pushDetail(_ item: IslandDetail) {
        pushSheet(.detail(item))
    }

    func openCommand(mode: IslandCommandMode = .search, projectID: String? = nil) {
        if mode == .search, sheet == .command(.search) {
            closeSheet()
            return
        }
        withAnimation(Island.motion) {
            commandQuery = ""
            commandProjectID = projectID
            sheetStack = [.command(mode)]
        }
    }

    func openFilters() {
        if sheet == .filters {
            closeSheet()
        } else {
            openSheet(.filters)
        }
    }

    func presentProjectPicker(_ request: IslandProjectPickerRequest, push: Bool = false) {
        if push {
            pushSheet(.projectPicker(request))
        } else {
            openSheet(.projectPicker(request))
        }
    }

    /// Universal Esc handler: clear non-empty input query → else pop stack → else close sheet.
    @discardableResult
    func handleEscape() -> Bool {
        if case .command = sheet, !commandQuery.isEmpty {
            commandQuery = ""
            return true
        }
        if case .projectPicker = sheet, !projectSearchQuery.isEmpty {
            projectSearchQuery = ""
            return true
        }
        if sheetStack.count > 1 {
            popSheet()
            return true
        }
        if !sheetStack.isEmpty {
            closeSheet()
            return true
        }
        return false
    }

    /// A record in the detail sheet; nil closes it.
    func inspect(_ route: TodayRoute?) {
        if let route { openDetail(.route(route)) } else { closeSheet() }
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

    /// Adaptive 1/2/3/4 columns across iPhone, iPad, and Mac (`820pt` -> 2, `1160pt` -> 3, `1520pt` -> 4).
    static func columns(_ width: CGFloat) -> Int {
        width >= 1520 ? 4 : width >= 1160 ? 3 : width >= 820 ? 2 : 1
    }

    /// Number of pages from `[Now, Tasks, Updates]` simultaneously visible in the horizontal strip.
    static func visibleTabColumns(for columns: Int) -> Int {
        min(IslandTab.allCases.count, max(1, columns))
    }

    /// Clamps a leading page so the horizontal strip never overscrolls past `Updates`.
    static func clampLeading(_ tab: IslandTab, visible: Int) -> IslandTab {
        let all = IslandTab.allCases
        let index = all.firstIndex(of: tab) ?? 0
        let maxLeading = max(0, all.count - max(1, visible))
        return all[min(index, maxLeading)]
    }

    /// Target leading page to bring `tab` into view with minimal movement (stays put if already visible).
    static func targetLeadingTab(for tab: IslandTab, current: IslandTab, visible: Int) -> IslandTab {
        let all = IslandTab.allCases
        let visibleCount = min(all.count, max(1, visible))
        let maxLeading = max(0, all.count - visibleCount)
        let currentIdx = min(all.firstIndex(of: current) ?? 0, maxLeading)
        let targetIdx = all.firstIndex(of: tab) ?? 0
        if targetIdx < currentIdx {
            return all[targetIdx]
        }
        if targetIdx >= currentIdx + visibleCount {
            return all[min(maxLeading, targetIdx - visibleCount + 1)]
        }
        return all[currentIdx]
    }

    /// Inclusive index range in `IslandTab.allCases` currently visible in the horizontal strip.
    static func visibleRange(leading: IslandTab, visible: Int) -> ClosedRange<Int> {
        let all = IslandTab.allCases
        let visibleCount = min(all.count, max(1, visible))
        let start = all.firstIndex(of: clampLeading(leading, visible: visibleCount)) ?? 0
        let end = min(all.count - 1, start + visibleCount - 1)
        return start ... end
    }

    /// Concrete tabs visible in the horizontal strip for a given leading page and visible column count.
    static func visibleTabs(leading: IslandTab, visible: Int) -> [IslandTab] {
        let all = IslandTab.allCases
        return visibleRange(leading: leading, visible: visible).map { all[$0] }
    }

    /// Tabs offered in `IslandBar`: all 3 whenever fewer than 3 pages are visible; empty when all 3 fit at once.
    static func offered(visibleTabColumns: Int) -> [IslandTab] {
        visibleTabColumns >= IslandTab.allCases.count ? [] : IslandTab.allCases
    }
}

/// The island: the tabs in one capsule of glass with global filters, the ⌘K search pill,
/// and the floating Moss chat button beside it. When multiple pages are visible in the
/// horizontal strip, a single sliding capsule spans the active page range.
struct IslandBar: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.horizontalSizeClass) private var sizeClass
    /// The tab chosen; nil while one of the island's own pages stands.
    let tab: IslandTab?
    /// Range of visible tab indices covered by the sliding glass lens (overrides `tab` when set).
    var activeRange: ClosedRange<Int>? = nil
    /// The tabs to offer: empty when all 3 columns fit simultaneously.
    var tabs: [IslandTab] = IslandTab.allCases
    var chatOpen = false
    var paletteOpen = false
    var filtersOpen = false
    var activeFilterCount = 0
    var compactPalette = false
    let pick: (IslandTab) -> Void
    let openPalette: () -> Void
    var openFilters: (() -> Void)? = nil
    var openChat: (() -> Void)? = nil

    /// A fixed size drawn at the text size's scale, but never past what an iPhone has room for.
    private var scale: CGFloat { min(sizes.scale, 1.15) }
    private var roomy: Bool {
        #if os(macOS)
        sizeClass != .compact
        #else
        sizeClass == .regular
        #endif
    }

    private var compactChrome: Bool { (!roomy || compactPalette) && openFilters != nil }

    private var tabButtonWidth: CGFloat {
        (roomy && !compactPalette ? 62 : (openFilters != nil ? 48 : 54)) * scale
    }

    private var resolvedRange: ClosedRange<Int>? {
        if let activeRange { return activeRange }
        guard let tab, let idx = tabs.firstIndex(of: tab) else { return nil }
        return idx ... idx
    }

    var body: some View {
        GlassEffectContainer(spacing: compactChrome ? 6 : 8) {
            HStack(spacing: compactChrome ? 6 : 8) {
                if tabs.count > 1 {
                    let buttonWidth = tabButtonWidth
                    HStack(spacing: 0) {
                        ForEach(tabs) { t in tabButton(t, width: buttonWidth) }
                    }
                    .background(alignment: .leading) {
                        if let range = resolvedRange, !tabs.isEmpty {
                            let lower = max(0, min(range.lowerBound, tabs.count - 1))
                            let upper = max(lower, min(range.upperBound, tabs.count - 1))
                            let span = CGFloat(upper - lower + 1)
                            Capsule()
                                .fill(TodayLook.action.color.opacity(0.14))
                                .frame(width: buttonWidth * span, height: 48 * scale)
                                .offset(x: buttonWidth * CGFloat(lower))
                        }
                    }
                    .padding(4)
                    .glassEffect(.regular.interactive(), in: Capsule())
                    .animation(.spring(response: 0.35, dampingFraction: 0.82), value: resolvedRange)
                    .layoutPriority(1)
                }
                if let openFilters {
                    filtersButton(openFilters)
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

    private func isTabHighlighted(_ t: IslandTab) -> Bool {
        guard let idx = tabs.firstIndex(of: t), let range = resolvedRange else { return false }
        return range.contains(idx)
    }

    private func tabButton(_ t: IslandTab, width: CGFloat) -> some View {
        let chosen = isTabHighlighted(t)
        return Button {
            pick(t)
        } label: {
            VStack(spacing: 2) {
                Image(systemName: t.symbol).font(.system(size: 17 * scale, weight: .medium))
                Text(t.title).font(.system(size: 10.5 * scale, weight: .semibold)).lineLimit(1).minimumScaleFactor(0.8)
            }
            .foregroundStyle(chosen ? AnyShapeStyle(.action) : AnyShapeStyle(.inkSecond))
            .padding(.horizontal, 4)
            .frame(width: width, height: 48 * scale)
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(t.title)
        .accessibilityAddTraits(chosen ? .isSelected : [])
    }

    /// Global focus drawer toggle (`⌘F`) with active focus count badge.
    private func filtersButton(_ action: @escaping () -> Void) -> some View {
        let active = filtersOpen || activeFilterCount > 0
        let buttonWidth: CGFloat = compactChrome ? 44 * scale : 48 * scale
        return Button(action: action) {
            HStack(spacing: 4) {
                Image(systemName: "scope")
                    .font(.system(size: 15.5 * scale, weight: .semibold))
                if activeFilterCount > 0 {
                    Text("\(activeFilterCount)")
                        .font(.system(size: 12 * scale, weight: .bold).monospacedDigit())
                }
            }
            .foregroundStyle(active ? .action : .inkSecond)
            .padding(.horizontal, activeFilterCount > 0 ? 11 * scale : 0)
            .frame(minWidth: buttonWidth, minHeight: 48 * scale)
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .glassEffect(
            active ? .regular.tint(TodayLook.action.color.opacity(0.25)).interactive() : .regular.interactive(),
            in: Capsule()
        )
        .help("Focus (⌘F)")
        .accessibilityLabel("Focus")
        .accessibilityAddTraits(active ? .isSelected : [])
    }

    /// Search and capture: "⌘K" where there is a keyboard and room, a magnifier otherwise.
    private var paletteButton: some View {
        let showsShortcut = roomy && !compactPalette
        let minWidth: CGFloat = compactChrome ? 44 * scale : 48 * scale
        return Button(action: openPalette) {
            HStack(spacing: 5) {
                Image(systemName: "magnifyingglass").font(.system(size: 16 * scale, weight: .medium))
                if showsShortcut { Text("⌘K").font(.system(size: 13 * scale, weight: .semibold)) }
            }
            .foregroundStyle(.ink)
            .padding(.horizontal, showsShortcut ? 14 : 0)
            .frame(minWidth: minWidth, minHeight: 48 * scale)
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .glassEffect(paletteOpen ? .regular.tint(TodayLook.action.color.opacity(0.25)).interactive() : .regular.interactive(), in: Capsule())
        .help("Search and add (⌘K)")
        .accessibilityLabel("Search, add or ask")
        .accessibilityAddTraits(paletteOpen ? .isSelected : [])
    }

    /// Always-present floating Moss button (tap or swipe up on the bar) for Today's persistent chat.
    private func chatButton(_ action: @escaping () -> Void) -> some View {
        let minWidth: CGFloat = compactChrome ? 44 * scale : 48 * scale
        return Button(action: action) {
            Image(systemName: "sparkles")
                .font(.system(size: 16 * scale, weight: .semibold))
                .foregroundStyle(chatOpen ? AnyShapeStyle(.ink) : AnyShapeStyle(.mossWords))
                .frame(minWidth: minWidth, minHeight: 48 * scale)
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

/// Item displayed inside `IslandSheetIconMenu`.
enum IslandSheetMenuItem {
    case action(title: String, action: () -> Void)
    case divider
}

/// Unified 30pt circular Liquid Glass chrome button used inside `IslandSheetFrame` headers (`←`, `⚙`, `✕`).
struct IslandSheetIconButton: View {
    @Environment(\.sizes) private var sizes
    var symbol: String
    var label: String
    var tooltip: String? = nil
    var action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(sizes.font(.caption, weight: .bold))
                .foregroundStyle(.ink)
                .frame(width: 30, height: 30)
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .glassEffect(.regular.interactive(), in: Circle())
        .help(tooltip ?? label)
        .accessibilityLabel(label)
    }
}

/// Unified 30pt circular Liquid Glass menu trigger inside `IslandSheetFrame` headers.
/// On macOS, SwiftUI `Menu` does not render `.glassEffect(..., in: Circle())`, so
/// `IslandSheetIconButton` triggers a native `NSMenu` popup anchored below it.
struct IslandSheetIconMenu: View {
    @Environment(\.sizes) private var sizes
    var symbol: String
    var label: String
    var tooltip: String? = nil
    var items: [IslandSheetMenuItem]

    #if os(macOS)
    @State private var anchor = IslandMenuAnchor()
    #endif

    var body: some View {
        #if os(macOS)
        IslandSheetIconButton(symbol: symbol, label: label, tooltip: tooltip ?? label) {
            anchor.present(items)
        }
        .background(IslandMenuAnchorView(anchor: anchor))
        #else
        Menu {
            ForEach(Array(items.enumerated()), id: \.offset) { _, item in
                switch item {
                case .divider:
                    Divider()
                case let .action(title, action):
                    Button(title, action: action)
                }
            }
        } label: {
            Image(systemName: symbol)
                .font(sizes.font(.caption, weight: .bold))
                .foregroundStyle(.ink)
                .frame(width: 30, height: 30)
                .contentShape(Circle())
        }
        .menuStyle(.borderlessButton)
        .menuIndicator(.hidden)
        .fixedSize()
        .glassEffect(.regular.interactive(), in: Circle())
        .help(tooltip ?? label)
        .accessibilityLabel(label)
        #endif
    }
}

#if os(macOS)
@MainActor
private final class IslandMenuTarget: NSObject {
    private let action: () -> Void

    init(action: @escaping () -> Void) {
        self.action = action
    }

    @objc func invoke(_ sender: Any?) {
        action()
    }
}

@MainActor
private final class IslandMenuAnchor {
    weak var view: NSView?
    private var retainedTargets: [IslandMenuTarget] = []

    func present(_ items: [IslandSheetMenuItem]) {
        guard let view else { return }
        let menu = NSMenu()
        var targets: [IslandMenuTarget] = []
        for item in items {
            switch item {
            case .divider:
                menu.addItem(.separator())
            case let .action(title, action):
                let target = IslandMenuTarget(action: action)
                targets.append(target)
                let menuItem = NSMenuItem(title: title, action: #selector(IslandMenuTarget.invoke(_:)), keyEquivalent: "")
                menuItem.target = target
                menu.addItem(menuItem)
            }
        }
        retainedTargets = targets
        menu.popUp(positioning: nil, at: NSPoint(x: 0, y: view.bounds.height + 4), in: view)
    }
}

private final class FlippedMenuAnchorNSView: NSView {
    override var isFlipped: Bool { true }
}

private struct IslandMenuAnchorView: NSViewRepresentable {
    let anchor: IslandMenuAnchor

    func makeNSView(context: Context) -> NSView {
        let view = FlippedMenuAnchorNSView()
        anchor.view = view
        return view
    }

    func updateNSView(_ nsView: NSView, context: Context) {
        anchor.view = nsView
    }
}
#endif

/// Shared shell for every transient surface in Today (`detail`, `chat`, `command`, `filters`, `projectPicker`).
/// Renders as a content-hugging (`.fitted`) or fixed-height (`.filled`) 16pt floating popup above `IslandBar`
/// on macOS/regular iPadOS, and inside one system modal sheet (`.nativeSheet`) on compact iOS.
struct IslandSheetFrame<Lead: View, HeaderTrailing: View, HeaderAction: View, TopContent: View, BodyContent: View, BottomContent: View>: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    @Environment(\.windowHeight) private var windowHeight

    var eyebrow: String
    var title: String
    var subtitle: String? = nil
    var canGoBack = false
    var presentation: IslandSheetPresentation = .popup
    var bodyMode: IslandSheetBodyMode = .fitted()
    var availableHeight: CGFloat? = nil
    var hasTop = false
    var hasBottom = false
    var back: (() -> Void)? = nil
    var close: () -> Void
    @ViewBuilder var lead: () -> Lead
    @ViewBuilder var headerTrailing: () -> HeaderTrailing
    @ViewBuilder var headerAction: () -> HeaderAction
    @ViewBuilder var topContent: () -> TopContent
    @ViewBuilder var bodyContent: () -> BodyContent
    @ViewBuilder var bottomContent: () -> BottomContent

    @State private var fittedContentHeight: CGFloat? = nil

    private var containerHeight: CGFloat {
        availableHeight ?? windowHeight ?? 760
    }

    private var maxPopupHeight: CGFloat {
        max(260, min(600, containerHeight * 0.72, containerHeight - 120))
    }

    private var filledPopupHeight: CGFloat {
        max(280, min(580, containerHeight * 0.68, containerHeight - 120))
    }

    private var maxBodyHeight: CGFloat {
        let chrome: CGFloat = 104 + (hasTop ? 56 : 0) + (hasBottom ? 56 : 0)
        return max(120, maxPopupHeight - chrome)
    }

    var body: some View {
        let base = VStack(spacing: 0) {
            header
            if hasTop {
                hairline
                topContent()
            }
            hairline
            bodyRegion
            if hasBottom {
                hairline
                bottomContent()
            }
        }
        .environment(\.insideIslandSheet, true)

        switch presentation {
        case .popup:
            let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.sheet, style: .continuous)
            base
                .frame(maxWidth: 540)
                .modifier(PopupHeightModifier(height: bodyMode == .filled ? filledPopupHeight : nil))
                .background(TodayLook.card.color, in: shape)
                .clipShape(shape)
                .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.75))
                .shadow(color: .black.opacity(scheme == .dark ? 0.42 : 0.16), radius: 22, y: 8)

        case .nativeSheet:
            base
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(TodayLook.card.color.ignoresSafeArea())
        }
    }

    private var hairline: some View {
        Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
    }

    private var header: some View {
        let trimmedEyebrow = eyebrow.trimmingCharacters(in: .whitespacesAndNewlines)
        return VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                if canGoBack, let back {
                    IslandSheetIconButton(symbol: "chevron.left", label: "Back", action: back)
                }

                if !trimmedEyebrow.isEmpty {
                    Text(trimmedEyebrow.uppercased())
                        .font(sizes.font(.caption, weight: .semibold))
                        .foregroundStyle(.inkSecond)
                        .lineLimit(1)
                }

                Spacer(minLength: 4)

                GlassEffectContainer(spacing: 8) {
                    HStack(spacing: 8) {
                        headerAction()

                        IslandSheetIconButton(symbol: "xmark", label: "Close", action: close)
                    }
                }
            }

            HStack(alignment: .top, spacing: 12) {
                lead()
                VStack(alignment: .leading, spacing: 2) {
                    Text(title)
                        .font(sizes.text.sheetTitle(title))
                        .foregroundStyle(.ink)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                    if let subtitle, !subtitle.isEmpty {
                        Text(subtitle)
                            .font(sizes.text.footnote)
                            .foregroundStyle(.inkSecond)
                            .multilineTextAlignment(.leading)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                .frame(maxWidth: .infinity, minHeight: 32, alignment: .leading)

                headerTrailing()
            }
        }
        .padding(.top, presentation == .nativeSheet ? 18 : 14)
        .padding(.horizontal, 18)
        .padding(.bottom, 12)
    }

    @ViewBuilder private var bodyRegion: some View {
        switch (presentation, bodyMode) {
        case let (.popup, .fitted(anchor)):
            let resolvedHeight = fittedContentHeight.map { min($0, maxBodyHeight) }
            ScrollView {
                bodyContent()
                    .frame(maxWidth: .infinity, alignment: .topLeading)
                    .onGeometryChange(for: CGFloat.self) {
                        $0.size.height
                    } action: { height in
                        if abs((fittedContentHeight ?? -1) - height) > 0.5 {
                            fittedContentHeight = height
                        }
                    }
            }
            .scrollBounceBehavior(.basedOnSize)
            .defaultScrollAnchor(anchor)
            .frame(maxWidth: .infinity, idealHeight: resolvedHeight, maxHeight: resolvedHeight ?? maxBodyHeight, alignment: .top)

        case (.popup, .filled), (.nativeSheet, .filled):
            bodyContent()
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)

        case let (.nativeSheet, .fitted(anchor)):
            ScrollView {
                bodyContent()
                    .frame(maxWidth: .infinity, alignment: .topLeading)
            }
            .defaultScrollAnchor(anchor)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
    }
}

extension IslandSheetFrame where TopContent == EmptyView {
    init(
        eyebrow: String,
        title: String,
        subtitle: String? = nil,
        canGoBack: Bool = false,
        presentation: IslandSheetPresentation = .popup,
        bodyMode: IslandSheetBodyMode = .fitted(),
        availableHeight: CGFloat? = nil,
        hasBottom: Bool = false,
        back: (() -> Void)? = nil,
        close: @escaping () -> Void,
        @ViewBuilder lead: @escaping () -> Lead,
        @ViewBuilder headerTrailing: @escaping () -> HeaderTrailing,
        @ViewBuilder headerAction: @escaping () -> HeaderAction,
        @ViewBuilder bodyContent: @escaping () -> BodyContent,
        @ViewBuilder bottomContent: @escaping () -> BottomContent
    ) {
        self.init(
            eyebrow: eyebrow,
            title: title,
            subtitle: subtitle,
            canGoBack: canGoBack,
            presentation: presentation,
            bodyMode: bodyMode,
            availableHeight: availableHeight,
            hasTop: false,
            hasBottom: hasBottom,
            back: back,
            close: close,
            lead: lead,
            headerTrailing: headerTrailing,
            headerAction: headerAction,
            topContent: { EmptyView() },
            bodyContent: bodyContent,
            bottomContent: bottomContent
        )
    }
}

private struct PopupHeightModifier: ViewModifier {
    var height: CGFloat?

    func body(content: Content) -> some View {
        if let height {
            content.frame(height: height)
        } else {
            content
        }
    }
}

/// Persistent day-chat or record-scoped conversation panel presented via `IslandSheetFrame`
/// (with `← Back` stack support when pushed from a record detail, and `⚙` Moss settings push).
struct IslandChatPanel<Conversation: View>: View {
    @Environment(\.sizes) private var sizes
    var about: String?
    var agent: String = TodayKinds.assistant
    var subtitle: String? = nil
    var canGoBack = false
    var presentation: IslandSheetPresentation = .popup
    var availableHeight: CGFloat? = nil
    var onOpenSettings: (() -> Void)? = nil
    var back: (() -> Void)? = nil
    var close: () -> Void
    @ViewBuilder var conversation: () -> Conversation
    #if os(iOS)
    @State private var keyboardVisible = false
    #endif

    private var eyebrow: String {
        if agent == TodayKinds.workspace { return "MNEME PATCH" }
        if agent == TodayKinds.sandbox { return "MNEME SANDBOX" }
        if agent == TodayKinds.investigator { return "INVESTIGATE WITH MNEME" }
        return about == nil ? "MOSS" : "CHAT WITH MOSS"
    }

    var body: some View {
        IslandSheetFrame(
            eyebrow: eyebrow,
            title: about ?? "Today's chat",
            subtitle: subtitle,
            canGoBack: canGoBack,
            presentation: presentation,
            bodyMode: .filled,
            availableHeight: availableHeight,
            hasBottom: false,
            back: back,
            close: close,
            lead: {
                IslandTypeBadge(
                    symbol: agent == TodayKinds.workspace
                        ? LinkedAgentThread.Provider.workspace.symbol : (agent == TodayKinds.sandbox ? "shippingbox" : "sparkles"), tone: .moss, size: 32)
            },
            headerTrailing: { EmptyView() },
            headerAction: {
                if let onOpenSettings {
                    IslandSheetIconButton(
                        symbol: "slider.horizontal.3",
                        label: "Configure Moss",
                        tooltip: "Configure Moss",
                        action: onOpenSettings
                    )
                }
            },
            bodyContent: {
                conversation()
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    #if os(iOS)
                .padding(.bottom, presentation == .nativeSheet && !keyboardVisible ? 8 : 0)
                    #endif
            },
            bottomContent: { EmptyView() }
        )
        #if os(iOS)
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { _ in
            withAnimation(.easeOut(duration: 0.25)) { keyboardVisible = true }
        }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillHideNotification)) { _ in
            withAnimation(.easeOut(duration: 0.25)) { keyboardVisible = false }
        }
        #endif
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
