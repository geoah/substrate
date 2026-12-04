import SwiftUI
import TodayCore

/// The record a wide window shows beside the tabs: the third column of a Mac, the right column of an iPad. A task
/// or a meeting is drawn as the island draws it; every other page is the page it always was. Nothing selected is a
/// calm line on the ground that says how to select something, and where the palette is.
struct IslandInspector: View {
    @Environment(\.sizes) private var sizes
    @Environment(IslandNav.self) private var nav
    var app: TodayPresentation
    var route: TodayRoute?
    var close: () -> Void

    var body: some View {
        Group {
            if let route {
                detail(route)
                    .id(route)
                    .transition(.opacity)
            } else {
                empty
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .animation(Island.motion, value: route)
    }

    // MARK: Nothing selected

    private var empty: some View {
        VStack(spacing: sizes.gap) {
            Image(systemName: "sidebar.right").font(.system(size: 28 * sizes.scale, weight: .light)).foregroundStyle(.inkQuiet)
            Text("Select a task, meeting, update, or approval to inspect it")
                .font(sizes.text.body).foregroundStyle(.inkSecond).multilineTextAlignment(.center)
                .fixedSize(horizontal: false, vertical: true)
            Button {
                nav.commandPaletteOpen = true
            } label: {
                Label("Search and capture", systemImage: "magnifyingglass").font(sizes.text.footnote.weight(.semibold))
                    .foregroundStyle(.ink)
                    .padding(.horizontal, 12).padding(.vertical, 7)
                    .contentShape(Capsule())
            }
            .buttonStyle(.plain)
            .glassEffect(.regular.interactive(), in: Capsule())
            #if os(macOS)
            .help("Search, add or ask (⌘K)")
            #endif
        }
        .padding(sizes.side * 2)
        .frame(maxWidth: 360)
    }

    // MARK: A record

    @ViewBuilder private func detail(_ route: TodayRoute) -> some View {
        let page = app.page(route)
        VStack(spacing: 0) {
            bar(route)
            switch (route, page) {
            case let (.task(id), .task(task)):
                scrolling {
                    IslandTaskPage(page: task, back: nil, runs: app.runs.filter { $0.subject == .task(id) })
                }
            case let (.meeting(id), .meeting(meeting)):
                scrolling {
                    IslandMeetingPage(page: meeting, back: nil, runs: app.runs.filter { $0.subject == .meeting(id) })
                }
            default:
                // The other pages scroll by themselves; the bar above is their way out.
                PageView(page: page, back: nil) { EmptyView() }
            }
        }
        .environment(\.cardPlace, .page(route))
    }

    private func scrolling<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: sizes.gap * 1.5) { content() }
                .padding(.horizontal, sizes.side)
                .padding(.top, sizes.gap)
                .frame(maxWidth: 760)
                .frame(maxWidth: .infinity)
        }
        .contentMargins(.bottom, Island.room, for: .scrollContent)
    }

    private func bar(_ route: TodayRoute) -> some View {
        HStack(spacing: sizes.gap) {
            Text(Self.label(route)).font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.inkSecond).lineLimit(1)
            Spacer(minLength: 4)
            Button(action: close) {
                Image(systemName: "xmark").font(sizes.text.footnote.weight(.bold)).foregroundStyle(.ink)
                    .frame(width: 32, height: 32).contentShape(Circle())
            }
            .buttonStyle(.plain)
            .glassEffect(.regular.interactive(), in: Circle())
            .accessibilityLabel("Close")
        }
        .padding(.horizontal, sizes.side)
        .padding(.top, sizes.columnTop)
        .padding(.bottom, 4)
    }

    /// What kind of record a route is, as the bar's quiet label says.
    static func label(_ route: TodayRoute) -> String {
        switch route {
        case .task: "Task"
        case .meeting: "Meeting"
        case .project: "Project"
        case .projects: "Projects"
        case .person: "Person"
        case .plan: "Plan"
        case .suggested: "Suggested tasks"
        case .priorities: "Priorities"
        case .notWithYou: "Not with you"
        case .openTasks: "Open tasks"
        case .updates: "Updates"
        }
    }
}
