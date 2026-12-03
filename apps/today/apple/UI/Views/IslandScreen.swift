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
    static let room: CGFloat = 84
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

/// The island: the three tabs in one capsule, the chat's button beside it,
/// on the same glass as the day's field.
struct IslandBar: View {
    let tab: IslandTab
    let pick: (IslandTab) -> Void
    let chat: (() -> Void)?

    var body: some View {
        HStack(spacing: 10) {
            HStack(spacing: 2) {
                ForEach(IslandTab.allCases) { t in
                    Button {
                        pick(t)
                    } label: {
                        VStack(spacing: 2) {
                            Image(systemName: t.symbol).font(.system(size: 17, weight: .medium))
                            Text(t.title).font(.caption2.weight(.semibold))
                        }
                        .frame(width: 78, height: 46)
                        .background(tab == t ? AnyShapeStyle(TodayLook.ink.color.opacity(0.14)) : AnyShapeStyle(.clear), in: Capsule())
                        .foregroundStyle(tab == t ? AnyShapeStyle(TodayLook.ink.color) : AnyShapeStyle(.secondary))
                        .contentShape(Capsule())
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(tab == t ? .isSelected : [])
                }
            }
            .padding(4)
            .glass(in: Capsule(), dense: true)

            if let chat {
                Button(action: chat) {
                    Image(systemName: "bubble.left.and.text.bubble.right")
                        .font(.system(size: 18, weight: .medium))
                        .foregroundStyle(TodayLook.ink.color)
                        .frame(width: 54, height: 54)
                        .contentShape(Circle())
                }
                .buttonStyle(.plain)
                .glass(in: Circle(), dense: true)
                .help("Chat with Moss")
                .accessibilityLabel("Chat with Moss")
            }
        }
        .padding(.bottom, 14)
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
