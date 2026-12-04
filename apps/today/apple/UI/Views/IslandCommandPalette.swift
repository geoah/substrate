import SwiftUI
import TodayCore

/// ⌘K: one field to find a task, meeting, project, update or approval and jump to it, to add a task with what was
/// typed, or to ask Moss. With nothing typed it is the way to the tabs and to Settings.
struct IslandCommandPalette: View {
    @Environment(IslandNav.self) private var nav
    @Environment(\.pane) private var pane
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    @Environment(\.islandAskMoss) private var islandAskMoss
    var app: TodayPresentation
    var askMoss: (String) -> Void
    var openSettings: (() -> Void)?
    var close: () -> Void

    @State private var query = ""
    @FocusState private var focused: Bool

    private static let limit = 15
    private var trimmed: String { query.trimmingCharacters(in: .whitespacesAndNewlines) }

    /// What the words match, in the order the engine listed them: the text is in the title or the line under it.
    private var matches: [IslandCommandItem] {
        let all = app.island.commands
        guard !trimmed.isEmpty else { return Array(all.prefix(5)) }
        return Array(
            all.filter { item in
                item.title.localizedCaseInsensitiveContains(trimmed) || (item.subtitle?.localizedCaseInsensitiveContains(trimmed) ?? false)
            }.prefix(Self.limit))
    }

    var body: some View {
        ZStack(alignment: .top) {
            Color.black.opacity(0.28)
                .ignoresSafeArea()
                .contentShape(Rectangle())
                .onTapGesture(perform: close)
                .accessibilityHidden(true)
            card
                .padding(.horizontal, sizes.side)
                .padding(.top, 72)
        }
        .background {
            // Esc closes it, as a tap outside does.
            Button("Close", action: close).keyboardShortcut(.escape, modifiers: [])
                .frame(width: 0, height: 0).opacity(0).accessibilityHidden(true)
        }
        .transition(.opacity)
        .task { focused = true }
    }

    private var card: some View {
        let shape = RoundedRectangle(cornerRadius: 22, style: .continuous)
        return VStack(alignment: .leading, spacing: 0) {
            field
            Rectangle().fill(TodayLook.line(scheme)).frame(height: 1)
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    quick
                    results
                }
                .padding(.vertical, 6)
            }
            .frame(maxHeight: 420)
        }
        .frame(maxWidth: 560)
        .background(.card.opacity(0.94), in: shape)
        .glassEffect(.regular, in: shape)
        .shadow(color: .black.opacity(0.25), radius: 24, y: 8)
    }

    private var field: some View {
        HStack(spacing: 10) {
            Image(systemName: "magnifyingglass").foregroundStyle(.inkSecond)
            TextField("Search tasks, meetings, updates… or type to add/ask", text: $query)
                .textFieldStyle(.plain)
                .font(sizes.text.body)
                .foregroundStyle(.ink)
                .focused($focused)
                .onSubmit(submit)
            if !query.isEmpty {
                Button {
                    query = ""
                    focused = true
                } label: {
                    Image(systemName: "xmark.circle.fill").foregroundStyle(.inkQuiet)
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Clear")
            }
        }
        .padding(.horizontal, 16)
        .frame(minHeight: 54 * min(sizes.scale, 1.3))
    }

    // MARK: Quick actions

    @ViewBuilder private var quick: some View {
        if trimmed.isEmpty {
            ForEach([IslandTab.now, .tasks, .updates]) { tab in
                paletteRow(symbol: tab.symbol, title: tab.title, note: "Go to") {
                    close()
                    nav.page = nil
                    nav.tab = tab
                }
            }
            if let islandAskMoss {
                paletteRow(symbol: "sparkles", title: "Chat with Moss", note: "Open", tint: true) {
                    close()
                    islandAskMoss()
                }
            }
            if let openSettings {
                paletteRow(symbol: Symbol.settings.systemName, title: "Settings", note: "Open") {
                    close()
                    openSettings()
                }
            }
        } else {
            paletteRow(symbol: "plus.circle", title: "Add task \u{201C}\(trimmed)\u{201D}", note: "Add", tint: true) { addTask() }
            paletteRow(symbol: "sparkles", title: "Ask Moss \u{201C}\(trimmed)\u{201D}", note: "Ask", tint: true) {
                let words = trimmed
                close()
                askMoss(words)
            }
        }
    }

    // MARK: Results

    @ViewBuilder private var results: some View {
        let found = matches
        if !found.isEmpty {
            Text(trimmed.isEmpty ? "Recent" : "Jump to")
                .font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.inkSecond)
                .padding(.horizontal, 16).padding(.top, 10).padding(.bottom, 4)
            ForEach(found) { item in
                paletteRow(symbol: Self.symbol(item.kind), title: item.title, note: Self.label(item.kind), line: item.subtitle) { choose(item) }
            }
        }
    }

    private func paletteRow(
        symbol: String, title: String, note: String, line: String? = nil, tint: Bool = false, action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            HStack(alignment: .center, spacing: 12) {
                Image(systemName: symbol).font(sizes.text.body).foregroundStyle(tint ? AnyShapeStyle(.ink) : AnyShapeStyle(.inkSecond))
                    .frame(width: 24)
                VStack(alignment: .leading, spacing: 2) {
                    Text(title).font(sizes.text.rowTitle).foregroundStyle(.ink).lineLimit(2).multilineTextAlignment(.leading)
                    if let line, !line.isEmpty {
                        Text(line).font(sizes.text.footnote).foregroundStyle(.inkSecond).lineLimit(1)
                    }
                }
                Spacer(minLength: 8)
                Text(note).font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.inkSecond)
                    .padding(.horizontal, 8).padding(.vertical, 3)
                    .background(TodayLook.ink.color.opacity(0.08), in: Capsule())
            }
            .padding(.horizontal, 16).padding(.vertical, 8)
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    // MARK: What a choice does

    /// Return: the first thing found, else the words as a task.
    private func submit() {
        if let first = matches.first, !trimmed.isEmpty { choose(first) } else if !trimmed.isEmpty { addTask() }
    }

    private func addTask() {
        let title = trimmed
        close()
        pane.send(.addTaskInProject(title: title, listID: nav.selectedProject))
    }

    private func choose(_ item: IslandCommandItem) {
        close()
        if let route = item.route {
            pane.open(route)
        } else if item.kind == .approval, let approval = app.island.moss.approvals.first(where: { $0.id == item.id }) {
            nav.openDetail(.approval(approval))
        } else if item.kind == .session, item.id.hasPrefix("session:"),
            let session = app.island.sessions.first(where: { "session:" + $0.id == item.id })
        {
            nav.openDetail(.session(session))
        } else if item.kind == .approval {
            nav.page = nil
            nav.tab = .now
        } else if let url = item.url {
            pane.openURL(url)
        }
    }

    private static func symbol(_ kind: IslandCommandItem.Kind) -> String {
        switch kind {
        case .task: "checklist"
        case .meeting: "calendar"
        case .project: "folder"
        case .update: "tray.full"
        case .approval: "checkmark.seal"
        case .session: "terminal"
        }
    }

    private static func label(_ kind: IslandCommandItem.Kind) -> String {
        switch kind {
        case .task: "Task"
        case .meeting: "Meeting"
        case .project: "Project"
        case .update: "Update"
        case .approval: "Approval"
        case .session: "Session"
        }
    }
}
