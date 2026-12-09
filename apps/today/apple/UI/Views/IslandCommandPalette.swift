import SwiftUI
import TodayCore

/// Unified bottom-anchored `⌘K` Command (`search` + `add`) surface rendered inside `IslandSheetFrame`.
/// - `.search`: bottom-up results (best match directly above the bottom search field, capped at 8),
///   `↑`/`↓` keyboard highlight navigation, `↩` to open highlighted match (or quick-create task),
///   and stable `+ Task` / `✨ Moss` quick actions anchored beside the bottom field when non-empty.
/// - `.add`: compact project selector row pushing `.projectPicker(.single)` + bottom task title field & `+ Add`.
struct IslandCommandPalette: View {
    @Environment(IslandNav.self) private var envNav: IslandNav?
    @Environment(\.pane) private var pane
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    @Environment(\.islandAskMoss) private var islandAskMoss

    var app: TodayPresentation
    var mode: IslandCommandMode = .search
    @Binding var query: String
    @Binding var projectID: String?
    var inputFocused: FocusState<Bool>.Binding
    var canGoBack = false
    var presentation: IslandSheetPresentation = .popup
    var availableHeight: CGFloat? = nil
    var askMoss: (String) -> Void
    var openSettings: (() -> Void)?
    var back: (() -> Void)? = nil
    var close: () -> Void

    @State private var highlightedIndex = 0

    private static let searchResultLimit = 8
    private static let recentLimit = 5

    private var trimmed: String { query.trimmingCharacters(in: .whitespacesAndNewlines) }

    private struct Entry: Identifiable {
        var id: String
        var symbol: String
        var title: String
        var note: String
        var subtitle: String? = nil
        var mossTint: Bool = false
        var action: @MainActor () -> Void
    }

    private var matches: [IslandCommandItem] {
        let all = app.island.commands
        guard !trimmed.isEmpty else { return Array(all.prefix(Self.recentLimit)) }
        return Array(
            all.filter { item in
                item.title.localizedCaseInsensitiveContains(trimmed)
                    || (item.subtitle?.localizedCaseInsensitiveContains(trimmed) ?? false)
            }
            .prefix(Self.searchResultLimit)
        )
    }

    private var quickEntries: [Entry] {
        var items: [Entry] = [
            Entry(
                id: "quick:priorities",
                symbol: "exclamationmark.2",
                title: "Project priorities",
                note: "Open"
            ) {
                envNav?.openDetail(.route(.priorities))
            },
            Entry(
                id: "quick:playbooks",
                symbol: "wand.and.stars",
                title: "Automations & playbooks",
                note: app.island.playbooks.isEmpty ? "Open" : "\(app.island.playbooks.count)"
            ) {
                envNav?.openDetail(.playbooks)
            },
        ]
        if let islandAskMoss {
            items.append(
                Entry(
                    id: "quick:moss",
                    symbol: "sparkles",
                    title: "Chat with Moss",
                    note: "Open",
                    mossTint: true
                ) {
                    islandAskMoss()
                }
            )
        }
        if let openSettings {
            items.append(
                Entry(
                    id: "quick:settings",
                    symbol: Symbol.settings.systemName,
                    title: "Settings",
                    note: "Open"
                ) {
                    close()
                    openSettings()
                }
            )
        }
        return items
    }

    /// Ordered closest-to-input first (`0` sits directly above the bottom field).
    private var entries: [Entry] {
        let recordEntries = matches.map { item in
            Entry(
                id: "cmd:" + item.id,
                symbol: Self.symbol(item.kind),
                title: item.title,
                note: Self.label(item.kind),
                subtitle: item.subtitle
            ) {
                choose(item)
            }
        }
        if trimmed.isEmpty {
            return quickEntries + recordEntries
        }
        return recordEntries
    }

    var body: some View {
        let currentEntries = entries
        let activeIndex = currentEntries.isEmpty ? 0 : min(highlightedIndex, currentEntries.count - 1)

        IslandSheetFrame(
            eyebrow: mode == .add ? "New task" : "Command",
            title: mode == .add ? "Add task" : "Search or ask",
            subtitle: nil,
            canGoBack: canGoBack,
            presentation: presentation,
            bodyMode: .fitted(anchor: .bottom),
            availableHeight: availableHeight,
            hasBottom: true,
            back: back,
            close: close,
            lead: {
                IslandTypeBadge(
                    symbol: mode == .add ? "plus" : "magnifyingglass",
                    tone: mode == .add ? .accent : .neutral,
                    size: 32
                )
            },
            headerTrailing: { EmptyView() },
            headerAction: { EmptyView() },
            bodyContent: {
                switch mode {
                case .add:
                    addTaskBody
                case .search:
                    searchBody(entries: currentEntries, activeIndex: activeIndex)
                }
            },
            bottomContent: {
                switch mode {
                case .add:
                    addBottomBar
                case .search:
                    searchBottomBar(entries: currentEntries, activeIndex: activeIndex)
                }
            }
        )
        .onChange(of: query) { _, _ in
            highlightedIndex = 0
        }
        .onChange(of: mode) { _, _ in
            highlightedIndex = 0
        }
    }

    // MARK: - Search Mode Body & Bottom Input

    @ViewBuilder private func searchBody(entries: [Entry], activeIndex: Int) -> some View {
        let quickCount = trimmed.isEmpty ? quickEntries.count : 0
        let indexed = Array(entries.enumerated())

        if entries.isEmpty {
            Text(trimmed.isEmpty ? "No recent items yet." : "No matching tasks, meetings, updates, or projects.")
                .font(sizes.text.footnote)
                .foregroundStyle(.inkSecond)
                .padding(.horizontal, 18)
                .padding(.vertical, 16)
                .frame(maxWidth: .infinity, alignment: .leading)
        } else {
            VStack(alignment: .leading, spacing: 2) {
                if trimmed.isEmpty {
                    let recentSlice = indexed.dropFirst(quickCount).reversed()
                    if !recentSlice.isEmpty {
                        sectionCaption("Recent")
                        ForEach(Array(recentSlice), id: \.element.id) { idx, entry in
                            paletteRow(entry, highlighted: idx == activeIndex)
                        }
                    }
                    let quickSlice = indexed.prefix(quickCount).reversed()
                    if !quickSlice.isEmpty {
                        sectionCaption("Quick actions")
                            .padding(.top, recentSlice.isEmpty ? 0 : 6)
                        ForEach(Array(quickSlice), id: \.element.id) { idx, entry in
                            paletteRow(entry, highlighted: idx == activeIndex)
                        }
                    }
                } else {
                    sectionCaption("Results")
                    ForEach(Array(indexed.reversed()), id: \.element.id) { idx, entry in
                        paletteRow(entry, highlighted: idx == activeIndex)
                    }
                }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 10)
        }
    }

    private func sectionCaption(_ title: String) -> some View {
        Text(title.uppercased())
            .font(sizes.font(.caption2, weight: .semibold))
            .foregroundStyle(.inkSecond)
            .padding(.horizontal, 8)
            .padding(.top, 2)
            .padding(.bottom, 2)
    }

    private func paletteRow(_ entry: Entry, highlighted: Bool) -> some View {
        let rowShape = RoundedRectangle(cornerRadius: TodayLook.Radius.control, style: .continuous)
        return Button(action: entry.action) {
            HStack(alignment: .center, spacing: 10) {
                Image(systemName: entry.symbol)
                    .font(sizes.text.footnote.weight(.semibold))
                    .foregroundStyle(entry.mossTint ? AnyShapeStyle(.mossWords) : AnyShapeStyle(.inkSecond))
                    .frame(width: 22)
                VStack(alignment: .leading, spacing: 2) {
                    Text(entry.title)
                        .font(sizes.text.rowTitle)
                        .foregroundStyle(.ink)
                        .lineLimit(2)
                        .multilineTextAlignment(.leading)
                    if let subtitle = entry.subtitle, !subtitle.isEmpty {
                        Text(subtitle)
                            .font(sizes.text.footnote)
                            .foregroundStyle(.inkSecond)
                            .lineLimit(1)
                    }
                }
                Spacer(minLength: 8)
                if highlighted {
                    Image(systemName: "return")
                        .font(sizes.font(.caption2, weight: .semibold))
                        .foregroundStyle(.inkQuiet)
                }
                Text(entry.note)
                    .font(sizes.font(.caption, weight: .semibold))
                    .foregroundStyle(entry.mossTint ? .mossWords : .inkSecond)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 3)
                    .background(
                        entry.mossTint ? TodayLook.mossFill.color : TodayLook.ink.color.opacity(0.08),
                        in: Capsule()
                    )
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 7)
            .frame(minHeight: 40)
            .background(
                highlighted ? TodayLook.ink.color.opacity(scheme == .dark ? 0.12 : 0.07) : Color.clear,
                in: rowShape
            )
            .contentShape(rowShape)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(highlighted ? .isSelected : [])
    }

    private func searchBottomBar(entries: [Entry], activeIndex: Int) -> some View {
        HStack(spacing: 8) {
            HStack(spacing: 8) {
                Image(systemName: "magnifyingglass")
                    .font(sizes.font(.footnote, weight: .medium))
                    .foregroundStyle(.inkSecond)
                    .accessibilityHidden(true)
                TextField("Search tasks, meetings, updates\u{2026}", text: $query)
                    .textFieldStyle(.plain)
                    .font(sizes.text.body)
                    .foregroundStyle(.ink)
                    .focused(inputFocused)
                    .onSubmit {
                        if !entries.isEmpty {
                            entries[activeIndex].action()
                        } else if !trimmed.isEmpty {
                            addTaskAndClose()
                        }
                    }
                if !query.isEmpty {
                    Button {
                        query = ""
                        inputFocused.wrappedValue = true
                    } label: {
                        Image(systemName: "xmark.circle.fill")
                            .font(sizes.font(.footnote))
                            .foregroundStyle(.inkQuiet)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Clear")
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .background(
                TodayLook.bed(scheme),
                in: RoundedRectangle(cornerRadius: TodayLook.Radius.control, style: .continuous)
            )

            if !trimmed.isEmpty {
                Button {
                    addTaskAndClose()
                } label: {
                    Label("Task", systemImage: "plus")
                        .font(sizes.font(.caption, weight: .semibold))
                        .foregroundStyle(.onAction)
                        .padding(.horizontal, 10)
                        .frame(height: 32)
                        .background(TodayLook.action.color, in: Capsule())
                        .contentShape(Capsule())
                }
                .buttonStyle(.plain)
                .help("Add task \"\(trimmed)\"")

                Button {
                    let words = trimmed
                    close()
                    askMoss(words)
                } label: {
                    HStack(spacing: 4) {
                        Text("✨")
                            .font(sizes.font(.caption2))
                        Text("Moss")
                            .font(sizes.font(.caption, weight: .semibold))
                            .foregroundStyle(.mossWords)
                    }
                    .padding(.horizontal, 10)
                    .frame(height: 32)
                    .background(TodayLook.mossFill.color, in: Capsule())
                    .overlay(Capsule().strokeBorder(TodayLook.moss.color.opacity(0.32), lineWidth: 0.5))
                    .contentShape(Capsule())
                }
                .buttonStyle(.plain)
                .help("Ask Moss \"\(trimmed)\"")
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .onKeyPress(.upArrow) {
            guard !entries.isEmpty else { return .ignored }
            if highlightedIndex < entries.count - 1 {
                highlightedIndex += 1
            }
            return .handled
        }
        .onKeyPress(.downArrow) {
            guard !entries.isEmpty else { return .ignored }
            if highlightedIndex > 0 {
                highlightedIndex -= 1
            }
            return .handled
        }
    }

    // MARK: - Add Mode Body & Bottom Input

    private var selectedProjectOption: IslandProjectOption? {
        guard let projectID else { return nil }
        return app.island.assignableProjectTree.first { $0.id == projectID }
            ?? app.island.projectTree.first { $0.id == projectID }
    }

    private var addTaskBody: some View {
        let project = selectedProjectOption
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
        let assignable = app.island.assignableProjectTree
        return VStack(alignment: .leading, spacing: 10) {
            Button {
                envNav?.presentProjectPicker(
                    IslandProjectPickerRequest(
                        title: "Choose project",
                        eyebrow: "New task",
                        itemTitle: trimmed.isEmpty ? nil : trimmed,
                        projectTree: assignable,
                        selectedID: projectID,
                        allowRemove: true,
                        removeLabel: "Unlinked"
                    ) { chosen in
                        projectID = chosen
                    },
                    push: true
                )
            } label: {
                HStack(spacing: 10) {
                    if let project, let tile = project.tile {
                        TileView(tile: tile, size: .chip)
                    } else {
                        Image(systemName: "folder")
                            .font(sizes.text.footnote.weight(.medium))
                            .foregroundStyle(.inkSecond)
                            .frame(width: 20, height: 20)
                    }

                    VStack(alignment: .leading, spacing: 1) {
                        Text("Project")
                            .font(sizes.font(.caption))
                            .foregroundStyle(.inkSecond)
                        Text(project.map { IslandProjectOption.short($0.name) } ?? "Unlinked")
                            .font(sizes.text.footnote.weight(.semibold))
                            .foregroundStyle(project == nil ? .inkSecond : .ink)
                            .lineLimit(1)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)

                    Text(project == nil ? "Choose" : "Change")
                        .font(sizes.font(.caption, weight: .semibold))
                        .foregroundStyle(.inkSecond)
                    Image(systemName: "chevron.right")
                        .font(sizes.font(.caption2, weight: .bold))
                        .foregroundStyle(.inkQuiet)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 10)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(TodayLook.fillQuiet.color.opacity(0.65), in: shape)
                .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
                .contentShape(shape)
            }
            .buttonStyle(.plain)
            .disabled(assignable.isEmpty)
            .opacity(assignable.isEmpty ? 0.5 : 1)
        }
        .padding(.horizontal, 18)
        .padding(.vertical, 14)
    }

    private var addBottomBar: some View {
        HStack(spacing: 8) {
            HStack(spacing: 8) {
                Image(systemName: "checklist")
                    .font(sizes.font(.footnote, weight: .medium))
                    .foregroundStyle(.inkSecond)
                    .accessibilityHidden(true)
                TextField("Task title\u{2026}", text: $query)
                    .textFieldStyle(.plain)
                    .font(sizes.text.body)
                    .foregroundStyle(.ink)
                    .focused(inputFocused)
                    .onSubmit(addTaskFromAddMode)
                if !query.isEmpty {
                    Button {
                        query = ""
                        inputFocused.wrappedValue = true
                    } label: {
                        Image(systemName: "xmark.circle.fill")
                            .font(sizes.font(.footnote))
                            .foregroundStyle(.inkQuiet)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Clear")
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .background(
                TodayLook.bed(scheme),
                in: RoundedRectangle(cornerRadius: TodayLook.Radius.control, style: .continuous)
            )

            Button("Add", action: addTaskFromAddMode)
                .buttonStyle(.today(.small))
                .disabled(trimmed.isEmpty)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
    }

    // MARK: - Actions

    private func addTaskAndClose() {
        let title = trimmed
        guard !title.isEmpty else { return }
        close()
        pane.send(.addTaskInProject(title: title, listID: envNav?.selectedProject))
    }

    private func addTaskFromAddMode() {
        let title = trimmed
        guard !title.isEmpty else { return }
        let targetProjectID = projectID
        close()
        pane.send(.addTaskInProject(title: title, listID: targetProjectID))
    }

    private func choose(_ item: IslandCommandItem) {
        if let route = item.route {
            envNav?.openDetail(.route(route))
        } else if item.kind == .approval, let approval = app.island.moss.approvals.first(where: { $0.id == item.id }) {
            envNav?.openDetail(.approval(approval))
        } else if item.kind == .session, item.id.hasPrefix("session:"),
            let session = app.island.sessions.first(where: { "session:" + $0.id == item.id })
        {
            envNav?.openDetail(.session(session))
        } else if item.kind == .approval {
            close()
            envNav?.tab = .now
        } else if let url = item.url {
            close()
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
