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
    case timeline, tasks, updates
    var id: String { rawValue }
    var title: String {
        switch self {
        case .timeline: "Timeline"
        case .tasks: "Tasks"
        case .updates: "Updates"
        }
    }

    var symbol: String {
        switch self {
        case .timeline: "calendar.day.timeline.left"
        case .tasks: "checklist"
        case .updates: "tray.full"
        }
    }

    /// The page the tab is; nil for the day itself.
    var route: TodayRoute? {
        switch self {
        case .timeline: nil
        case .tasks: .openTasks
        case .updates: .updates
        }
    }

    /// The tab whose page is at the bottom of what is open.
    static func of(_ path: [TodayRoute]) -> IslandTab {
        switch path.first {
        case .openTasks: .tasks
        case .updates: .updates
        default: .timeline
        }
    }
}

extension Island {
    /// What the Timeline keeps of the day: no task, done or not (they are the Tasks tab's), so not what yesterday
    /// left, the plan, what is urgent, or "Earlier today", which counts the tasks done.
    static func keeps(_ item: PaneItem) -> Bool {
        switch item {
        case .earlier: false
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
        path.count == 1 && IslandTab.of(path) != .timeline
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

/// Which of the island's own pages stands over the tabs; nil for the tab.
@MainActor @Observable final class IslandNav {
    /// Debug: the one peek SUBSTRATE_TODAY_PEEK asks for has been made.
    @ObservationIgnored nonisolated(unsafe) static var peeked = false
    static let shared = IslandNav()
    var page: IslandPage?
    /// The Timeline at first; a debug build may be started on another (`SUBSTRATE_TODAY_TAB`).
    var tab: IslandTab = TodayDebug.value("SUBSTRATE_TODAY_TAB").flatMap(IslandTab.init(rawValue:)) ?? .timeline
    func show(_ page: IslandPage) { self.page = page }
    func toggle(_ page: IslandPage) { self.page = self.page == page ? nil : page }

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

    /// How many columns a window this wide has: one, two from 860 points, three from 1280.
    static func columns(_ width: CGFloat) -> Int { width >= 1280 ? 3 : width >= 860 ? 2 : 1 }

    /// The tabs drawn as columns: the chosen one; the Timeline and the chosen one of the other two; all three.
    static func shown(_ columns: Int, tab: IslandTab) -> [IslandTab] {
        switch columns {
        case 1: [tab]
        case 2: [.timeline, tab == .timeline ? .tasks : tab]
        default: IslandTab.allCases
        }
    }

    /// The tabs the island offers: the ones a column does not always show.
    static func offered(_ columns: Int) -> [IslandTab] {
        switch columns {
        case 1: IslandTab.allCases
        case 2: [.tasks, .updates]
        default: []
        }
    }

    /// The tab the island marks as chosen.
    static func picked(_ columns: Int, tab: IslandTab) -> IslandTab? {
        columns == 2 && tab == .timeline ? .tasks : columns >= 3 ? nil : tab
    }
}

/// The island: the three tabs in one capsule of glass, the chat's button
/// beside it in another; the chosen tab is a lens of tinted glass that
/// moves from tab to tab.
struct IslandBar: View {
    @Environment(\.sizes) private var sizes
    @Namespace private var lens
    /// The tab chosen; nil while one of the island's own pages stands.
    let tab: IslandTab?
    /// The tabs to offer: the ones the window's columns do not already show.
    var tabs: [IslandTab] = IslandTab.allCases
    var chatting = false
    let pick: (IslandTab) -> Void
    let chat: (() -> Void)?

    var body: some View {
        GlassEffectContainer(spacing: 12) {
            HStack(spacing: 12) {
                if tabs.count > 1 {
                    HStack(spacing: 0) {
                        ForEach(tabs) { t in
                            Button {
                                pick(t)
                            } label: {
                                VStack(spacing: 2) {
                                    Image(systemName: t.symbol).font(.system(size: 17 * sizes.scale, weight: .medium))
                                    Text(t.title).font(.system(size: 10.5 * sizes.scale, weight: .semibold))
                                }
                                .foregroundStyle(tab == t ? AnyShapeStyle(.ink) : AnyShapeStyle(.inkSecond))
                                .frame(width: 76 * sizes.scale, height: 48 * sizes.scale)
                                .background {
                                    if tab == t {
                                        Capsule().fill(TodayLook.ink.color.opacity(0.13)).matchedGeometryEffect(id: "lens", in: lens)
                                    }
                                }
                                .contentShape(Capsule())
                            }
                            .buttonStyle(.plain)
                            .accessibilityAddTraits(tab == t ? .isSelected : [])
                        }
                    }
                    .padding(5)
                    .glassEffect(.regular.interactive(), in: Capsule())
                    .animation(.spring(response: 0.35, dampingFraction: 0.8), value: tab)
                }

                if let chat {
                    // Moss is always there: a field-like pill that slides the conversation up.
                    Button(action: chat) {
                        HStack(spacing: 8) {
                            Image(systemName: "sparkles").font(.system(size: 16 * sizes.scale, weight: .medium))
                            Text(chatting ? "Close" : "Ask Moss").font(.system(size: 14 * sizes.scale, weight: .semibold))
                        }
                        .foregroundStyle(.ink)
                        .padding(.horizontal, 18)
                        .frame(minWidth: (tabs.count > 1 ? 120 : 260) * sizes.scale, minHeight: 58 * sizes.scale)
                        .contentShape(Capsule())
                    }
                    .buttonStyle(.plain)
                    .glassEffect(chatting ? .regular.tint(TodayLook.ink.color.opacity(0.25)).interactive() : .regular.interactive(), in: Capsule())
                    .help("Ask Moss")
                    .accessibilityAddTraits(chatting ? .isSelected : [])
                }
            }
        }
        .padding(.bottom, 14)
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

// MARK: - One pattern for the three tabs

/// A tab's head, on the ground with no card: its name, one quiet line, and
/// at most one small button. The same on Timeline, Tasks and Updates.
struct IslandHeader<Trailing: View>: View {
    @Environment(\.sizes) private var sizes
    var title: String
    var line: String?
    @ViewBuilder var trailing: () -> Trailing

    var body: some View {
        HStack(alignment: .center, spacing: 8) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(sizes.font(.title2, weight: .bold)).foregroundStyle(.ink).accessibilityAddTraits(.isHeader)
                if let line { Text(line).font(sizes.text.footnote).foregroundStyle(.inkSecond).lineLimit(1) }
            }
            Spacer(minLength: 6)
            trailing()
        }
        .padding(.leading, sizes.row.leading)
        .padding(.trailing, sizes.row.trailing + (sizes.target - sizes.tick) / 2)
        .frame(minHeight: sizes.target)
    }
}

extension IslandHeader where Trailing == EmptyView {
    init(title: String, line: String?) { self.init(title: title, line: line) { EmptyView() } }
}

/// One small chip: a filter's choice, or a line that opens a page.
struct IslandChip: View {
    @Environment(\.sizes) private var sizes
    var glyph: Glyph?
    var title: String
    var count: String?
    var selected = false
    var action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 5) {
                if let glyph { Image(systemName: glyph.systemName).font(sizes.text.footnote) }
                Text(title).font(sizes.text.footnote.weight(selected ? .semibold : .regular))
                if let count { Text(count).font(sizes.text.footnote).foregroundStyle(.inkSecond) }
            }
            .foregroundStyle(.ink)
            .padding(.horizontal, 12).padding(.vertical, 7)
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .glassEffect(selected ? .regular.tint(TodayLook.ink.color.opacity(0.22)).interactive() : .regular.interactive(), in: Capsule())
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

/// A row of chips under a tab's head, scrolled sideways where they do not fit.
struct IslandChips<Content: View>: View {
    @Environment(\.sizes) private var sizes
    @ViewBuilder var content: () -> Content
    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            GlassEffectContainer(spacing: 6) {
                HStack(spacing: 6) { content() }.padding(.horizontal, sizes.row.leading).padding(.vertical, 2)
            }
        }
    }
}

/// A group's head, folded or open: the project's tile where it is one, its
/// name, how many it holds, and the arrow of what opens in place.
struct IslandFoldHead: View {
    @Environment(\.sizes) private var sizes
    var tile: Tile?
    var title: String
    var count: Int
    var folded: Bool
    var toggle: () -> Void

    var body: some View {
        Button(action: toggle) {
            HStack(alignment: .center, spacing: sizes.gap) {
                if let tile { TileView(tile: tile, size: .row) }
                Text(title).font(sizes.font(.headline, weight: .bold)).foregroundStyle(.ink)
                    .multilineTextAlignment(.leading).fixedSize(horizontal: false, vertical: true)
                Text("\(count)").font(sizes.font(.headline)).foregroundStyle(.inkSecond)
                Spacer(minLength: 4)
                RowChevron(turn: folded ? .closed : .open).frame(width: sizes.target)
            }
            .padding(.leading, sizes.row.leading)
            .padding(.trailing, sizes.row.trailing + (sizes.target - sizes.tick) / 2 - (sizes.target - sizes.tick) / 2)
            .frame(minHeight: sizes.target)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityHint(folded ? "Shows what it holds" : "Hides what it holds")
    }
}

/// Every open task as the island's tab: the head, the filter and the two
/// pages it leads to as chips, then one folding group a project.
struct IslandTasksPage: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(PaneViewState.self) private var state
    var page: OpenTasksPage

    var body: some View {
        let count = page.groups.reduce(0) { $0 + $1.rows.count }
        VStack(alignment: .leading, spacing: sizes.gap) {
            IslandHeader(title: "Tasks", line: "\(count) open, \(page.filter.value.lowercased())")
            IslandChips {
                ForEach(page.filter.options.rows.filter { $0.count != "0" }, id: \.id) { option in
                    IslandChip(title: option.name, count: option.count, selected: option.selected) { pane.send(option.command) }
                }
                ForEach(page.lines) { line in
                    if case let .page(route) = line.opens {
                        IslandChip(glyph: line.glyph, title: line.title) { pane.open(route) }
                    }
                }
            }
            if page.groups.isEmpty, let empty = page.empty { PageText(empty, quiet: true) }
            ForEach(page.groups) { group in
                let id = "island:tasks:fold:" + group.id
                let folded = state.isOpen(id)
                VStack(alignment: .leading, spacing: sizes.gap) {
                    IslandFoldHead(tile: group.tile, title: group.name, count: group.rows.count, folded: folded) { state.toggle(id) }
                        .contextMenu { if let route = group.opens { Button("Open the project") { pane.open(route) } } }
                    if !folded {
                        VStack(alignment: .leading, spacing: 0) {
                            ForEach(group.rows) { OpenTaskRowView(row: $0) }
                        }
                        .card()
                        .transition(.opacity)
                    }
                }
                .padding(.top, sizes(6))
            }
        }
    }
}

/// Updates as the island's tab: the head with "Got it" as its one small
/// button, then one folding group of project rows each, "The rest" folded.
struct IslandUpdatesPage: View {
    @Environment(\.sizes) private var sizes
    @Environment(PaneViewState.self) private var state
    var page: UpdatesPage

    var body: some View {
        VStack(alignment: .leading, spacing: sizes.gap) {
            IslandHeader(title: "Updates", line: page.coverage ?? page.read) {
                if let gotIt = page.gotIt { PaneButton(gotIt, small: true).fixedSize() }
            }
            if let stale = page.stale { StaleNoteView(note: stale) }
            if let empty = page.empty { PageText(empty, quiet: true) }
            ForEach(page.groups) { group in
                let id = UpdatesGroupView.foldID(group.id)
                // "The rest" starts folded: a tap flips each group from how it starts.
                let folded = state.isOpen(id) != (group.id == "rest")
                VStack(alignment: .leading, spacing: sizes.gap) {
                    IslandFoldHead(tile: nil, title: group.label, count: group.rows.count, folded: folded) { state.toggle(id) }
                    if !folded { UpdatesGroupRows(group: group).transition(.opacity) }
                }
                .padding(.top, sizes(6))
            }
            if let quiet = page.quiet { NoteText(quiet).padding(.leading, sizes.row.leading).padding(.top, sizes(6)) }
        }
    }
}
