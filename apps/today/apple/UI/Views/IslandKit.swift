import SubstrateCore
import SubstrateUI
import SwiftUI
import TodayCore

// The island's components (proposal 112). Every tab and page is made of
// these, and nothing else draws a row, a group or a head:
//
/// - `IslandHeader`: a tab's or a page's head on the ground.
/// - `IslandControlPill`: canonical solid 28pt capsule pill/chip shared across scrolling tab bars.
/// - `IslandProjectTreeList` & `IslandProjectPickerView`: nested single/multi project selector.
/// - `IslandSection`: a group whose head folds it, and only its head.
/// - `IslandList`: rows on one card, hairlines between rows and never above the first.
/// - `IslandRow`: one row; its end says what a tap does (`RowTap`).

/// What a tap on a row does, drawn at its end the same way on every row.
enum RowTap: Equatable {
    /// Nothing: no mark, and the row is no button.
    case none
    /// Opens a page: an arrow right.
    case page
    /// Opens in place: an arrow down, up while open.
    case expand
    /// Opens the source outside the app: an arrow up and right.
    case link
}

/// One row. A lead mark in a fixed box, a title and one quiet line, an
/// accessory of its own (a tick, Join), and the mark of what a tap does.
/// Opened in place, what it holds stands under it on the same card, and a
/// tap on the row's head closes it again.
struct IslandTypeBadge: View {
    enum Tone {
        case neutral, accent, caution, urgent, moss
    }

    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    var symbol: String
    var tone: Tone = .neutral
    var size: CGFloat = 32
    var sparkle = false

    var body: some View {
        let radius = (size * 0.28).rounded()
        let shape = RoundedRectangle(cornerRadius: radius, style: .continuous)
        Image(systemName: symbol)
            .font(.system(size: (size * 0.44) * min(sizes.scale, 1.25), weight: .semibold))
            .foregroundStyle(foreground)
            .frame(width: size, height: size)
            .background(background, in: shape)
            .overlay(shape.strokeBorder(foreground.opacity(scheme == .dark ? 0.22 : 0.12), lineWidth: 0.5))
            .overlay(alignment: .topTrailing) {
                if sparkle {
                    Image(systemName: "sparkles")
                        .font(.system(size: max(8, size * 0.28), weight: .bold))
                        .foregroundStyle(.mossWords)
                        .padding(2)
                        .background(TodayLook.mossFill.color, in: Circle())
                        .overlay(Circle().strokeBorder(TodayLook.moss.color.opacity(0.45), lineWidth: 0.5))
                        .offset(x: 4, y: -4)
                }
            }
            .accessibilityHidden(true)
    }

    private var foreground: Color {
        switch tone {
        case .neutral: .inkSecond
        case .accent: .ink
        case .caution: .cautionWords
        case .urgent: .urgentWords
        case .moss: .mossWords
        }
    }

    private var background: Color {
        switch tone {
        case .neutral: TodayLook.fillQuiet.color
        case .accent: TodayLook.ink.color.opacity(scheme == .dark ? 0.16 : 0.08)
        case .caution: TodayLook.cautionFill.color
        case .urgent: TodayLook.urgentFill.color
        case .moss: TodayLook.mossFill.color
        }
    }
}

/// Shared circular solid icon control used across scrolling tab headers (Liquid Glass never scrolls).
struct IslandIconButton: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    var symbol: String
    var label: String
    var on = false
    var disabled = false
    var action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(sizes.font(.callout, weight: .medium))
                .foregroundStyle(on ? .onAction : .inkSecond)
                .frame(width: 32, height: 32)
                .background(on ? TodayLook.action.color : TodayLook.card.color, in: Circle())
                .overlay {
                    if !on {
                        Circle().strokeBorder(TodayLook.line(scheme), lineWidth: 0.5)
                    }
                }
                .contentShape(Circle())
                .opacity(disabled ? 0.38 : 1)
        }
        .buttonStyle(.plain)
        .disabled(disabled)
        .accessibilityLabel(label)
        .accessibilityAddTraits(on ? .isSelected : [])
    }
}

extension IslandPresentation {
    /// Active projects in nested DFS tree order for single-select project assignment screens.
    var assignableProjectTree: [IslandProjectOption] {
        if !activeProjectTree.isEmpty { return activeProjectTree }
        let filtered = projectTree.filter { $0.active && $0.id != TodayKinds.unfiled }
        if !filtered.isEmpty { return filtered }
        return activeProjects.map {
            IslandProjectOption(id: $0.id, name: $0.name, tile: $0.tile, active: true, opens: $0.route)
        }
    }
}

/// Selection mode for `IslandProjectPickerRequest`: single project assignment or multi-select filtering.
enum IslandProjectPickerMode {
    case single(selectedID: String?, allowRemove: Bool = true, removeLabel: String = "Remove project", onSelect: (String?) -> Void)
    case multi(
        selected: @MainActor () -> Set<String>,
        countForOption: (@MainActor (IslandProjectOption, [String: IslandProjectOption], [String: [String]]) -> Int)? = nil,
        onToggle: @MainActor (Set<String>) -> Void
    )
}

/// Request payload presenting the reusable nested project selection sheet inside `IslandSheetFrame`.
struct IslandProjectPickerRequest: Identifiable, Equatable {
    let id: UUID
    var title: String
    var eyebrow: String?
    var itemTitle: String?
    var projectTree: [IslandProjectOption]
    var mode: IslandProjectPickerMode

    var selectedID: String? {
        if case let .single(selectedID, _, _, _) = mode { selectedID } else { nil }
    }

    init(
        id: UUID = UUID(),
        title: String,
        eyebrow: String? = nil,
        itemTitle: String? = nil,
        projectTree: [IslandProjectOption],
        mode: IslandProjectPickerMode
    ) {
        self.id = id
        self.title = title
        self.eyebrow = eyebrow
        self.itemTitle = itemTitle
        self.projectTree = projectTree
        self.mode = mode
    }

    init(
        title: String,
        eyebrow: String? = nil,
        itemTitle: String? = nil,
        projectTree: [IslandProjectOption],
        selectedID: String?,
        allowRemove: Bool = true,
        removeLabel: String = "Remove project",
        select: @escaping (String?) -> Void
    ) {
        self.init(
            title: title,
            eyebrow: eyebrow,
            itemTitle: itemTitle,
            projectTree: projectTree,
            mode: .single(selectedID: selectedID, allowRemove: allowRemove, removeLabel: removeLabel, onSelect: select)
        )
    }

    func select(_ projectID: String?) {
        if case let .single(_, _, _, onSelect) = mode {
            onSelect(projectID)
        }
    }

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.id == rhs.id
    }
}

/// Project picker configuration for a row, context menu, or detail button.
struct IslandRowProjectPicker {
    var itemTitle: String?
    var projectTree: [IslandProjectOption]
    var selectedID: String?
    var enabled = true
    var disabledReason: String?
    var select: (String?) -> Void

    init(
        itemTitle: String? = nil,
        projectTree: [IslandProjectOption],
        selectedID: String?,
        enabled: Bool = true,
        disabledReason: String? = nil,
        select: @escaping (String?) -> Void
    ) {
        self.itemTitle = itemTitle
        self.projectTree = projectTree
        self.selectedID = selectedID
        self.enabled = enabled
        self.disabledReason = disabledReason
        self.select = select
    }

    init(
        itemTitle: String? = nil,
        projects: [ProjectChip],
        selectedID: String?,
        enabled: Bool = true,
        disabledReason: String? = nil,
        select: @escaping (String?) -> Void
    ) {
        self.init(
            itemTitle: itemTitle,
            projectTree: projects.map {
                IslandProjectOption(id: $0.id, name: $0.name, tile: $0.tile, active: true, opens: $0.route)
            },
            selectedID: selectedID,
            enabled: enabled,
            disabledReason: disabledReason,
            select: select
        )
    }

    func makeRequest(isAssigned: Bool) -> IslandProjectPickerRequest {
        IslandProjectPickerRequest(
            title: isAssigned ? "Change project" : "Assign project",
            itemTitle: itemTitle,
            projectTree: projectTree,
            selectedID: selectedID,
            select: select
        )
    }
}

/// Shared geometry and spacing for trailing icon-only row actions (matching `TickMark`).
enum IslandRowActionMetrics {
    static func slotWidth(_ sizes: PaneSizes) -> CGFloat { sizes.tick + sizes(6) }

    static func slotHeight(_ sizes: PaneSizes) -> CGFloat {
        #if os(macOS)
        sizes(36)
        #else
        sizes.target
        #endif
    }

    static func spacing(_ sizes: PaneSizes) -> CGFloat { sizes(2) }
}

/// Visual prominence for a trailing icon-only row button.
enum IslandRowActionRole {
    case primary
    case secondary
}

/// Unified icon-only row action matching `TickButton`'s rounded-square geometry.
struct IslandRowActionButton: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    @Environment(\.pane) private var pane
    @Environment(PaneViewState.self) private var state: PaneViewState?

    var symbol: String
    var title: String
    var spokenLabel: String
    var role: IslandRowActionRole = .secondary
    var enabled = true
    var button: ButtonPresentation?
    var action: (() -> Void)?

    #if os(macOS)
    @State private var hovering = false
    #else
    private let hovering = false
    #endif

    init(
        symbol: String,
        label: String,
        tooltip: String? = nil,
        role: IslandRowActionRole = .secondary,
        enabled: Bool = true,
        action: @escaping () -> Void
    ) {
        self.symbol = symbol
        self.title = tooltip ?? label
        self.spokenLabel = label
        self.role = role
        self.enabled = enabled
        self.button = nil
        self.action = action
    }

    init(button: ButtonPresentation, symbol: String? = nil, role: IslandRowActionRole? = nil) {
        self.symbol = symbol ?? button.glyph?.systemName ?? Symbol.tick.systemName
        self.title = button.title
        self.spokenLabel = button.spoken
        self.role = role ?? (button.role == .primary ? .primary : .secondary)
        self.enabled = button.enabled
        self.button = button
        self.action = nil
    }

    var body: some View {
        if let button, let key = button.command?.finishing, let state, let waiting = state.waiting(key) {
            if waiting == button.command {
                let control = ButtonPresentation(
                    button.title,
                    glyph: button.glyph,
                    iconOnly: true,
                    role: role == .primary ? .primary : .secondary,
                    command: button.command,
                    said: spokenLabel
                )
                FinishingControl(
                    button: control,
                    key: key,
                    kind: role == .primary ? .primary : .secondary,
                    small: true
                )
                .environment(\.tickSide, sizes.tick)
                .frame(width: IslandRowActionMetrics.slotWidth(sizes), height: IslandRowActionMetrics.slotHeight(sizes))
                .help(state.isWritten(key) ? title : "Undo \(title.lowercased())")
            } else {
                plainButton.disabled(true)
            }
        } else if let button, let key = button.command?.immediateKey, let state, let pending = state.waiting(key) {
            if pending == button.command {
                confirmedButton
            } else {
                plainButton.disabled(true)
            }
        } else {
            plainButton
        }
    }

    private var confirmedButton: some View {
        let box = TickMark.box(sizes)
        return Image(systemName: role == .primary ? Symbol.tick.systemName : symbol)
            .font(.system(size: sizes(role == .primary ? 12.5 : 12), weight: .bold))
            .foregroundStyle(role == .primary ? .onAction : .inkSecond)
            .frame(width: sizes.tick, height: sizes.tick)
            .background(role == .primary ? Color.action : TodayLook.fillQuiet.color, in: box)
            .overlay {
                if role == .secondary {
                    box.strokeBorder(TodayLook.inkQuiet.color.opacity(0.45), lineWidth: 1.5)
                }
            }
            .frame(width: IslandRowActionMetrics.slotWidth(sizes), height: IslandRowActionMetrics.slotHeight(sizes))
            .opacity(0.55)
            .allowsHitTesting(false)
            .accessibilityLabel(spokenLabel)
    }

    private var plainButton: some View {
        let box = TickMark.box(sizes)
        return Button {
            if let action {
                action()
            } else if let button {
                pane.perform(button)
            }
        } label: {
            Image(systemName: symbol)
                .font(.system(size: sizes(role == .primary ? 12.5 : 12), weight: .bold))
                .foregroundStyle(role == .primary ? .onAction : (hovering ? .ink : .inkSecond))
                .frame(width: sizes.tick, height: sizes.tick)
                .background(fill, in: box)
                .overlay {
                    if role == .secondary {
                        box.strokeBorder(borderColor, lineWidth: 1.5)
                    }
                }
                .frame(width: IslandRowActionMetrics.slotWidth(sizes), height: IslandRowActionMetrics.slotHeight(sizes))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!enabled)
        .opacity(enabled ? (role == .primary && hovering ? 0.86 : 1) : 0.35)
        #if os(macOS)
        .onHover { hovering = $0 }
        #endif
        .help(title)
        .accessibilityLabel(spokenLabel)
    }

    private var fill: Color {
        switch role {
        case .primary:
            .action
        case .secondary:
            hovering ? TodayLook.ink.color.opacity(scheme == .dark ? 0.14 : 0.08) : TodayLook.fillQuiet.color
        }
    }

    private var borderColor: Color {
        hovering ? TodayLook.inkSecond.color : TodayLook.inkQuiet.color.opacity(0.55)
    }
}

/// Wraps `PaneButton` tick inside the unified row action slot so countdown/undo stays aligned.
struct IslandRowTick: View {
    @Environment(\.sizes) private var sizes
    var button: ButtonPresentation

    var body: some View {
        PaneButton(button)
            .environment(\.tickSide, sizes.tick)
            .frame(width: IslandRowActionMetrics.slotWidth(sizes), height: IslandRowActionMetrics.slotHeight(sizes))
            .help(button.title)
    }
}

/// Dashed rounded-square `+` button matching `TickButton` geometry on unlinked rows.
struct IslandAssignProjectButton: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    @Environment(\.insideIslandSheet) private var insideSheet
    @Environment(IslandNav.self) private var envNav: IslandNav?
    var picker: IslandRowProjectPicker
    #if os(macOS)
    @State private var hovering = false
    #else
    private let hovering = false
    #endif

    private var canPick: Bool {
        picker.enabled && !picker.projectTree.isEmpty
    }

    var body: some View {
        let box = TickMark.box(sizes)
        Button {
            guard canPick else { return }
            envNav?.presentProjectPicker(
                picker.makeRequest(isAssigned: picker.selectedID != nil),
                push: insideSheet
            )
        } label: {
            Image(systemName: "plus")
                .font(.system(size: sizes(12), weight: .bold))
                .foregroundStyle(hovering && canPick ? .ink : .inkSecond)
                .frame(width: sizes.tick, height: sizes.tick)
                .background(
                    hovering && canPick ? TodayLook.ink.color.opacity(scheme == .dark ? 0.14 : 0.08) : Color.clear,
                    in: box
                )
                .overlay(
                    box.strokeBorder(
                        TodayLook.inkQuiet.color.opacity(hovering && canPick ? 0.95 : 0.70),
                        style: StrokeStyle(lineWidth: 1.5, dash: [3.5, 2.5])
                    )
                )
                .frame(width: IslandRowActionMetrics.slotWidth(sizes), height: IslandRowActionMetrics.slotHeight(sizes))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!canPick)
        .opacity(canPick ? 1 : 0.45)
        #if os(macOS)
        .onHover { hovering = $0 }
        #endif
        .help(picker.disabledReason ?? "Assign project")
        .accessibilityLabel("Assign project")
    }
}

private struct IslandRowContextMenu: ViewModifier {
    @Environment(\.pane) private var pane
    @Environment(\.insideIslandSheet) private var insideSheet
    @Environment(IslandNav.self) private var envNav: IslandNav?
    var chip: ProjectChip?
    var picker: IslandRowProjectPicker?
    var actions: [ButtonPresentation]
    var currentFlag: Flag?
    var onSetFlag: ((Flag) -> Void)?

    func body(content: Content) -> some View {
        if picker == nil && actions.isEmpty && onSetFlag == nil {
            content
        } else {
            content.contextMenu {
                if let picker {
                    if picker.enabled && !picker.projectTree.isEmpty {
                        Button {
                            envNav?.presentProjectPicker(
                                picker.makeRequest(isAssigned: chip != nil || picker.selectedID != nil),
                                push: insideSheet
                            )
                        } label: {
                            Label(chip == nil ? "Assign project\u{2026}" : "Change project\u{2026}", systemImage: "folder")
                        }
                        if picker.selectedID != nil {
                            Button("Remove project") {
                                picker.select(nil)
                            }
                        }
                    } else if let reason = picker.disabledReason {
                        Button(reason) {}
                            .disabled(true)
                    }
                }
                if let onSetFlag {
                    if picker != nil {
                        Divider()
                    }
                    Menu("Priority") {
                        ForEach(Flag.allCases, id: \.self) { flag in
                            Button {
                                onSetFlag(flag)
                            } label: {
                                if currentFlag == flag {
                                    Label(flag.word, systemImage: "checkmark")
                                } else {
                                    Text(flag.word)
                                }
                            }
                        }
                    }
                }
                if (picker != nil || onSetFlag != nil) && !actions.isEmpty {
                    Divider()
                }
                ForEach(actions, id: \.title) { entry in
                    Button(entry.title, role: entry.role == .destructive ? .destructive : nil) {
                        pane.perform(entry)
                    }
                    .said(entry.said)
                }
            }
        }
    }
}

extension View {
    /// Context menu for assigning, changing, or removing a row's project, flag, and row actions.
    func islandProjectContextMenu(
        chip: ProjectChip?,
        picker: IslandRowProjectPicker?,
        actions: [ButtonPresentation] = [],
        currentFlag: Flag? = nil,
        onSetFlag: ((Flag) -> Void)? = nil
    ) -> some View {
        modifier(
            IslandRowContextMenu(
                chip: chip, picker: picker, actions: actions, currentFlag: currentFlag, onSetFlag: onSetFlag
            )
        )
    }
}

/// One pending Moss suggested change rendered flush beneath its parent task or project row.
struct IslandNestedSuggestionRow: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme

    var approval: ApprovalPresentation
    var onInspect: (() -> Void)? = nil

    #if os(macOS)
    @State private var hovering = false
    #else
    private let hovering = false
    #endif

    private var leadWidth: CGFloat { max(sizes.leadBox, 32) }

    private var details: (summary: String, rationale: String?) {
        switch approval {
        case let .patch(_, _, _, _, summary, rationale, _, _, _):
            (summary, rationale)
        case let .toolCall(_, _, tool, callable, _, argumentsSummary, _, _, _, _):
            (callable ?? tool, argumentsSummary)
        }
    }

    var body: some View {
        let info = details
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .center, spacing: 0) {
                Button {
                    onInspect?()
                } label: {
                    HStack(alignment: .center, spacing: 12) {
                        HStack(spacing: 5) {
                            Capsule()
                                .fill(TodayLook.moss.color.opacity(0.7))
                                .frame(width: 2, height: 18)
                            Image(systemName: "sparkles")
                                .font(.system(size: 11 * min(sizes.scale, 1.2), weight: .semibold))
                                .foregroundStyle(.mossWords)
                        }
                        .frame(width: leadWidth, alignment: .trailing)

                        VStack(alignment: .leading, spacing: 2) {
                            Text(info.summary)
                                .font(sizes.text.footnote.weight(.semibold))
                                .foregroundStyle(.mossWords)
                                .lineLimit(2)
                                .multilineTextAlignment(.leading)
                            if let rationale = info.rationale, !rationale.isEmpty {
                                Text(rationale)
                                    .font(sizes.text.footnote)
                                    .foregroundStyle(.inkSecond)
                                    .lineLimit(2)
                                    .multilineTextAlignment(.leading)
                            }
                        }

                        Spacer(minLength: 4)
                        if onInspect != nil {
                            Image(systemName: "chevron.right")
                                .font(sizes.text.footnote.weight(.semibold))
                                .foregroundStyle(.inkQuiet)
                        }
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(onInspect == nil)

                HStack(spacing: IslandRowActionMetrics.spacing(sizes)) {
                    let isPatch: Bool = if case .patch = approval { true } else { false }
                    if approval.no != approval.yes {
                        IslandRowActionButton(
                            button: approval.no,
                            symbol: (isPatch ? Symbol.thumbsDown : Symbol.dismiss).systemName,
                            role: .secondary
                        )
                    }
                    IslandRowActionButton(
                        button: approval.yes,
                        symbol: approval.yes.command == nil ? "arrow.up.right.square" : (isPatch ? Symbol.thumbsUp : Symbol.tick).systemName,
                        role: .primary
                    )
                }
                .padding(.leading, 8)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 8)
            .background(
                TodayLook.mossFill.color.opacity(
                    hovering && onInspect != nil ? (scheme == .dark ? 0.55 : 0.48) : (scheme == .dark ? 0.30 : 0.24)),
                in: Rectangle()
            )
            #if os(macOS)
            .onHover { hovering = $0 }
            #endif
        }
    }
}

/// A task's current work has one destination per row. Project-wide activity
/// and finished sessions stay out of the task list.
enum TaskOpenItem: Identifiable {
    case pullRequest(ContextAttachment.Link)
    case session(AgentSession)
    case chat(LinkedAgentThread)

    var id: String {
        switch self {
        case let .pullRequest(link): "pr:" + (link.record ?? link.url ?? link.id)
        case let .session(session): "session:" + session.id
        case let .chat(thread): "chat:" + thread.id
        }
    }

    var needsAttention: Bool {
        switch self {
        case .pullRequest: false
        case let .session(session): session.state == .waiting || session.state == .failed
        case let .chat(thread): ["waiting", "needs_review", "failed", "error"].contains(thread.status?.lowercased() ?? "")
        }
    }

    static func items(_ context: TaskInlineContext?) -> [Self] {
        guard let context else { return [] }
        var items = context.openPullRequests.map(Self.pullRequest)
        for session in context.sessions where session.holds || session.blocksOwner { items.append(.session(session)) }
        for chat in context.conversations where chat.chatDoor?.thread != nil {
            let status = chat.status?.lowercased() ?? ""
            guard !["closed", "archived", "settled", "done", "finished", "completed", "cancelled", "canceled"].contains(status) else { continue }
            items.append(.chat(chat))
        }
        var seen = Set<String>()
        return items.filter { seen.insert($0.id).inserted }.sorted { $0.needsAttention && !$1.needsAttention }
    }
}

struct TaskWorkRows: View {
    @Environment(\.sizes) private var sizes
    let items: [TaskOpenItem]
    let taskID: String
    let listID: String?
    let canSend: Bool
    @State private var expanded = false

    var body: some View {
        let limit = max(3, items.filter(\.needsAttention).count)
        VStack(alignment: .leading, spacing: 0) {
            ForEach(items.prefix(expanded ? items.count : limit)) { item in
                TaskWorkRow(item: item, taskID: taskID, listID: listID, canSend: canSend)
            }
            if items.count > limit {
                Button(expanded ? "Show less" : "Show \(items.count - limit) more") { expanded.toggle() }
                    .buttonStyle(.plain).font(sizes.text.footnote).foregroundStyle(.link)
                    .padding(.leading, 10).padding(.vertical, 6)
            }
        }
        .padding(.leading, 10)
        .overlay(alignment: .leading) {
            RoundedRectangle(cornerRadius: 1).fill(TodayLook.ink.color.opacity(0.15)).frame(width: 2)
        }
    }
}

private struct TaskWorkRow: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(\.insideIslandSheet) private var insideSheet
    @Environment(\.islandPresentation) private var app
    @Environment(IslandNav.self) private var nav: IslandNav?
    let item: TaskOpenItem
    let taskID: String
    let listID: String?
    let canSend: Bool
    @State private var writing = false
    @State private var draft = ""

    var body: some View {
        switch item {
        case let .pullRequest(link):
            row(symbol: "arrow.triangle.pull", label: "PR", title: link.label, status: "Open", external: link.url?.isEmpty == false) {
                if let url = link.url, !url.isEmpty {
                    pane.openURL(url)
                } else {
                    islandDetailOrFallback(forPath: link.record, url: nil, app: app, nav: nav, pane: pane, sourceTab: .tasks, push: insideSheet)
                }
            }
        case let .session(session):
            let status = session.state == .waiting ? "Needs you" : session.state.rawValue.capitalized
            HStack(alignment: .top, spacing: 6) {
                row(
                    symbol: "terminal", label: session.isT3Session ? "T3" : session.tool ?? "Session", title: session.name,
                    status: status, question: item.needsAttention ? session.question ?? session.lastLine : nil, external: session.url != nil
                ) {
                    if let url = session.url {
                        pane.openURL(url)
                    } else if insideSheet {
                        nav?.pushDetail(.session(session))
                    } else {
                        nav?.openDetail(.session(session), from: .tasks)
                    }
                }
                if canSend, session.resolvedThreadID != nil {
                    Button {
                        writing.toggle()
                    } label: {
                        Image(systemName: "arrowshape.turn.up.left").font(sizes.text.footnote).frame(minWidth: 26, minHeight: 28)
                    }
                    .foregroundStyle(.inkSecond).buttonStyle(.plain)
                    .help("Follow up in T3").accessibilityLabel("Follow up in \(session.name)")
                }
            }
            if writing, canSend, let thread = session.resolvedThreadID {
                TextField("Message \(session.name)…", text: $draft, axis: .vertical)
                    .textFieldStyle(.roundedBorder).lineLimit(2 ... 6)
                HStack {
                    Button("Send follow-up") {
                        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
                        guard !text.isEmpty else { return }
                        pane.send(.sendT3Message(threadID: thread, prompt: text, taskID: taskID, listID: listID))
                        writing = false
                        draft = ""
                    }
                    .disabled(draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || draft.utf8.count > 16000)
                    Button("Cancel") {
                        writing = false
                        draft = ""
                    }
                }.buttonStyle(.today(.small)).padding(.vertical, 6)
            }
        case let .chat(thread):
            let state = thread.status?.lowercased() ?? ""
            let status =
                ["failed", "error"].contains(state)
                ? "Failed" : item.needsAttention ? "Needs you" : ["running", "writing", "working"].contains(state) ? "Running" : "Open"
            row(
                symbol: thread.provider.symbol, label: thread.provider.label, title: thread.title, status: status,
                question: item.needsAttention ? thread.preview : nil, external: false
            ) {
                if let door = thread.chatDoor { pane.chat?(door, nil) }
            }
            .disabled(pane.chat == nil)
        }
    }

    private func row(symbol: String, label: String, title: String, status: String, question: String? = nil, external: Bool, action: @escaping () -> Void)
        -> some View
    {
        Button(action: action) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Image(systemName: symbol).frame(width: 16).accessibilityHidden(true)
                    Text(label).font(sizes.font(.caption, weight: .semibold)).lineLimit(1).layoutPriority(1)
                    Text(title).font(sizes.text.footnote.weight(.medium)).foregroundStyle(.ink)
                        .multilineTextAlignment(.leading).lineLimit(2).fixedSize(horizontal: false, vertical: true)
                    Spacer(minLength: 0)
                    Text(status).font(sizes.font(.caption, weight: .medium)).fixedSize()
                        .foregroundStyle(item.needsAttention ? AnyShapeStyle(.cautionWords) : AnyShapeStyle(.inkSecond))
                    Image(systemName: external ? "arrow.up.right" : "chevron.right")
                        .font(sizes.font(.caption2, weight: .medium)).accessibilityHidden(true)
                }
                if let question, !question.isEmpty {
                    Text(stripInlineMarkdown(question)).lineLimit(2).padding(.leading, 22).multilineTextAlignment(.leading)
                }
            }
            .font(sizes.text.footnote).foregroundStyle(.inkSecond)
            .padding(.vertical, 5)
            .frame(maxWidth: .infinity, minHeight: sizes(30), alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(title)
        .accessibilityIdentifier(item.id)
    }
}

struct IslandNestedConversationRow: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    @Environment(\.pane) private var pane

    var conversation: LinkedAgentThread

    #if os(macOS)
    @State private var hovering = false
    #else
    private let hovering = false
    #endif

    private var leadWidth: CGFloat { max(sizes.leadBox, 32) }

    var body: some View {
        let accent: Color =
            switch conversation.provider {
            case .moss: .mossWords
            case .sandbox, .workspace, .t3, .other: .accentColor
            }
        let stripe: Color =
            switch conversation.provider {
            case .moss: TodayLook.moss.color.opacity(0.7)
            case .sandbox, .workspace, .t3, .other: Color.accentColor.opacity(0.6)
            }
        let trailingSymbol = conversation.chatDoor != nil ? "chevron.right" : "arrow.up.right.square"

        VStack(alignment: .leading, spacing: 0) {
            Button {
                if let door = conversation.chatDoor {
                    pane.chat?(door, nil)
                } else if let url = conversation.url, !url.isEmpty {
                    pane.openURL(url)
                }
            } label: {
                HStack(alignment: .center, spacing: 12) {
                    HStack(spacing: 5) {
                        Capsule()
                            .fill(stripe)
                            .frame(width: 2, height: 18)
                        Image(systemName: conversation.provider.symbol)
                            .font(.system(size: 11 * min(sizes.scale, 1.2), weight: .semibold))
                            .foregroundStyle(accent)
                    }
                    .frame(width: leadWidth, alignment: .trailing)

                    VStack(alignment: .leading, spacing: 2) {
                        HStack(spacing: 5) {
                            Text(conversation.provider.label)
                                .font(sizes.font(.caption2, weight: .bold))
                                .foregroundStyle(accent)
                            if conversation.title.caseInsensitiveCompare(conversation.provider.label) != .orderedSame {
                                Text(conversation.title)
                                    .font(sizes.text.footnote.weight(.medium))
                                    .foregroundStyle(.ink)
                                    .lineLimit(1)
                            }
                        }
                        if let preview = conversation.preview, !preview.isEmpty {
                            Text(stripInlineMarkdown(preview))
                                .font(sizes.text.footnote)
                                .foregroundStyle(.inkSecond)
                                .lineLimit(2)
                                .multilineTextAlignment(.leading)
                        }
                    }

                    Spacer(minLength: 4)

                    Image(systemName: trailingSymbol)
                        .font(sizes.text.footnote.weight(.semibold))
                        .foregroundStyle(.inkQuiet)
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 8)
                .background(
                    hovering
                        ? TodayLook.ink.color.opacity(0.035)
                        : TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.35 : 0.45),
                    in: Rectangle()
                )
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(conversation.chatDoor == nil && (conversation.url ?? "").isEmpty)
            #if os(macOS)
            .onHover { hovering = $0 }
            #endif
        }
    }
}

struct IslandRow<Lead: View, Accessory: View, Opened: View>: View {
    @Environment(\.sizes) private var sizes
    var title: String
    var line: String?
    var cautionLine: String? = nil
    var stripe: Stripe = .none
    var assignProject: IslandRowProjectPicker? = nil
    var activity: String?
    var preview: String?
    var lines = 2
    var tap: RowTap
    var open = false
    var dim = false
    var indentLevel = 0
    var badges: [InlineBadge] = []
    var horizonBadge: Horizon? = nil
    var subtaskCount = 0
    var subtasksExpanded = false
    var onToggleSubtasks: (() -> Void)? = nil
    var suggestions: [ApprovalPresentation] = []
    var onInspectSuggestion: ((ApprovalPresentation) -> Void)? = nil
    var conversations: [LinkedAgentThread] = []
    var taskWork: TaskWorkRows? = nil
    var action: () -> Void = {}
    @ViewBuilder var lead: () -> Lead
    @ViewBuilder var accessory: () -> Accessory
    @ViewBuilder var opened: () -> Opened

    #if os(macOS)
    @State private var hovering = false
    #else
    private let hovering = false
    #endif

    private var leadWidth: CGFloat { max(sizes.leadBox, 32) }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            VStack(alignment: .leading, spacing: 0) {
                Group {
                    if hasTrailing {
                        // The title takes the row's whole width; under it, what the
                        // row says and its tags stack on the left, and the buttons sit
                        // on the right, centred on those lines, so no line is squeezed.
                        HStack(alignment: .top, spacing: 12) {
                            Button(action: action) { lead().frame(width: leadWidth, height: leadWidth) }
                                .buttonStyle(.plain)
                                .disabled(tap == .none)
                                .accessibilityHidden(true)
                            VStack(alignment: .leading, spacing: 4) {
                                Button(action: action) {
                                    titleText.frame(maxWidth: .infinity, alignment: .leading).contentShape(Rectangle())
                                }
                                .buttonStyle(.plain)
                                .disabled(tap == .none)

                                HStack(alignment: .center, spacing: 8) {
                                    Button(action: action) {
                                        VStack(alignment: .leading, spacing: 4) {
                                            secondaryLines
                                            if horizonBadge != nil || !badges.isEmpty {
                                                IslandRowInlineMetaView(horizon: horizonBadge, badges: badges)
                                            }
                                        }
                                        .frame(maxWidth: .infinity, alignment: .leading)
                                        .contentShape(Rectangle())
                                    }
                                    .buttonStyle(.plain)
                                    .disabled(tap == .none)
                                    subtaskPill
                                    HStack(spacing: IslandRowActionMetrics.spacing(sizes)) {
                                        trailingActions
                                    }
                                }
                            }
                        }
                    } else {
                        Button(action: action) {
                            HStack(alignment: .center, spacing: 12) {
                                lead().frame(width: leadWidth, height: leadWidth)
                                VStack(alignment: .leading, spacing: 3) {
                                    words
                                    if horizonBadge != nil || !badges.isEmpty {
                                        IslandRowInlineMetaView(horizon: horizonBadge, badges: badges)
                                            .padding(.top, 2)
                                    }
                                }
                                Spacer(minLength: 4)
                                subtaskPill
                                mark
                            }
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(tap == .none)
                    }
                }
                .padding(.vertical, 12)
                .opacity(dim ? 0.55 : 1)
                if let taskWork {
                    taskWork.padding(.leading, leadWidth + 12).padding(.bottom, 10)
                }
                if open {
                    opened().padding(.bottom, 12).transition(Island.reveal)
                }
            }
            .padding(.leading, 16 + CGFloat(min(indentLevel, 3)) * 14)
            .padding(.trailing, 16)
            .background(hovering && tap != .none ? TodayLook.ink.color.opacity(0.035) : Color.clear, in: Rectangle())
            #if os(macOS)
            .onHover { hovering = $0 }
            #endif

            if !suggestions.isEmpty {
                ForEach(suggestions) { suggestion in
                    IslandNestedSuggestionRow(
                        approval: suggestion,
                        onInspect: onInspectSuggestion.map { inspect in { inspect(suggestion) } }
                    )
                }
            }

            if !conversations.isEmpty {
                ForEach(conversations) { conversation in
                    IslandNestedConversationRow(conversation: conversation)
                }
            }
        }
        .overlay(alignment: .leading) {
            StripeView(stripe: stripe)
                .padding(.leading, 5)
                .padding(.vertical, 10)
        }
        .clipped()
        .accessibilityHint(hint)
    }

    private var hasTrailing: Bool { assignProject != nil || Accessory.self != EmptyView.self }

    /// The title and the lines under it: what the row says.
    @ViewBuilder private var words: some View {
        VStack(alignment: .leading, spacing: 3) {
            titleText
            secondaryLines
        }
    }

    private var titleText: some View {
        Text(title).font(sizes.text.rowTitle).foregroundStyle(.ink).lineLimit(open ? nil : lines)
            .multilineTextAlignment(.leading).fixedSize(horizontal: false, vertical: true)
    }

    /// What the row says under its title: its line, a caution, the assistant's activity.
    @ViewBuilder private var secondaryLines: some View {
        if let line, !line.isEmpty {
            Text(line).font(sizes.text.footnote).foregroundStyle(.inkSecond).lineLimit(2)
                .multilineTextAlignment(.leading)
        }
        if let cautionLine, !cautionLine.isEmpty {
            Text(cautionLine).font(sizes.text.footnote.weight(.medium)).foregroundStyle(.cautionWords).lineLimit(1)
                .multilineTextAlignment(.leading)
        }
        if let activity, !open {
            Label(activity, systemImage: "sparkles")
                .font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.inkSecond)
                .multilineTextAlignment(.leading)
            if let text = preview?.split(whereSeparator: \.isNewline).first {
                let snippet = stripInlineMarkdown(String(text.prefix(240)))
                Text(snippet)
                    .font(sizes.text.footnote).foregroundStyle(.ink).lineLimit(2).multilineTextAlignment(.leading)
            }
        }
    }

    @ViewBuilder private var subtaskPill: some View {
        if subtaskCount > 0, let onToggleSubtasks {
            Button(action: onToggleSubtasks) {
                HStack(spacing: 3) {
                    Text("\(subtaskCount)")
                        .font(sizes.font(.caption2, weight: .semibold).monospacedDigit())
                    Image(systemName: "chevron.right")
                        .font(sizes.font(.caption2, weight: .bold))
                        .rotationEffect(.degrees(subtasksExpanded ? 90 : 0))
                }
                .foregroundStyle(.inkSecond)
                .padding(.horizontal, 7)
                .padding(.vertical, 3)
                .background(TodayLook.fillQuiet.color, in: Capsule())
                .contentShape(Capsule())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(subtasksExpanded ? "Hide \(subtaskCount) subtasks" : "Show \(subtaskCount) subtasks")
        }
    }

    @ViewBuilder private var trailingActions: some View {
        if let assignProject {
            IslandAssignProjectButton(picker: assignProject)
        }
        accessory()
    }

    @ViewBuilder private var mark: some View {
        switch tap {
        case .none: EmptyView()
        case .page: Image(systemName: "chevron.right").font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.inkQuiet)
        // A row that opens in place says so by opening; no arrow takes its room.
        case .expand: EmptyView()
        case .link: Image(systemName: "arrow.up.right").font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.inkQuiet)
        }
    }

    private var hint: String {
        switch tap {
        case .none: ""
        case .page: "Opens its page"
        case .expand: open ? "Closes it" : "Opens it here"
        case .link: "Opens its source"
        }
    }
}

extension IslandRow where Accessory == EmptyView {
    init(
        title: String, line: String?, cautionLine: String? = nil, stripe: Stripe = .none, assignProject: IslandRowProjectPicker? = nil,
        activity: String? = nil, preview: String? = nil, lines: Int = 2, tap: RowTap,
        open: Bool = false, dim: Bool = false, suggestions: [ApprovalPresentation] = [],
        onInspectSuggestion: ((ApprovalPresentation) -> Void)? = nil,
        conversations: [LinkedAgentThread] = [],
        action: @escaping () -> Void = {},
        @ViewBuilder lead: @escaping () -> Lead, @ViewBuilder opened: @escaping () -> Opened
    ) {
        self.init(
            title: title, line: line, cautionLine: cautionLine, stripe: stripe, assignProject: assignProject,
            activity: activity, preview: preview, lines: lines, tap: tap, open: open, dim: dim,
            suggestions: suggestions, onInspectSuggestion: onInspectSuggestion,
            conversations: conversations, action: action,
            lead: lead, accessory: { EmptyView() }, opened: opened)
    }
}

extension IslandRow where Opened == EmptyView {
    init(
        title: String, line: String?, cautionLine: String? = nil, stripe: Stripe = .none, assignProject: IslandRowProjectPicker? = nil,
        activity: String? = nil, preview: String? = nil, lines: Int = 2, tap: RowTap, dim: Bool = false,
        indentLevel: Int = 0, badges: [InlineBadge] = [], horizonBadge: Horizon? = nil,
        subtaskCount: Int = 0, subtasksExpanded: Bool = false, onToggleSubtasks: (() -> Void)? = nil,
        suggestions: [ApprovalPresentation] = [], onInspectSuggestion: ((ApprovalPresentation) -> Void)? = nil,
        conversations: [LinkedAgentThread] = [],
        action: @escaping () -> Void = {}, @ViewBuilder lead: @escaping () -> Lead, @ViewBuilder accessory: @escaping () -> Accessory
    ) {
        self.init(
            title: title, line: line, cautionLine: cautionLine, stripe: stripe, assignProject: assignProject,
            activity: activity, preview: preview, lines: lines, tap: tap, dim: dim,
            indentLevel: indentLevel, badges: badges, horizonBadge: horizonBadge,
            subtaskCount: subtaskCount, subtasksExpanded: subtasksExpanded, onToggleSubtasks: onToggleSubtasks,
            suggestions: suggestions, onInspectSuggestion: onInspectSuggestion,
            conversations: conversations, action: action, lead: lead,
            accessory: accessory, opened: { EmptyView() })
    }
}

private struct IslandRowInlineMetaView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    var horizon: Horizon?
    var badges: [InlineBadge]

    var body: some View {
        WrapLayout(spacing: 4) {
            if let horizon {
                chip(
                    label: horizon.title,
                    symbol: nil,
                    foreground: horizon == .today ? .cautionWords : .inkSecond,
                    background: horizon == .today ? TodayLook.cautionFill.color : TodayLook.fillQuiet.color
                )
            }
            ForEach(badges) { badge in
                let colors = badgeColors(badge.tone)
                let label = badge.detail.map { "\($0.isEmpty ? badge.label : "\(badge.label) · \($0)")" } ?? badge.label
                chip(label: label, symbol: badgeSymbol(badge.kind), foreground: colors.fg, background: colors.bg)
            }
        }
    }

    private func chip(label: String, symbol: String?, foreground: Color, background: Color) -> some View {
        HStack(spacing: 3) {
            if let symbol {
                Image(systemName: symbol)
                    .font(sizes.font(.caption2, weight: .semibold))
            }
            Text(label)
                .font(sizes.font(.caption2, weight: .medium))
                .lineLimit(1)
        }
        .foregroundStyle(foreground)
        .padding(.horizontal, 6)
        .padding(.vertical, 2)
        .background(background.opacity(scheme == .dark ? 0.85 : 0.9), in: Capsule())
    }

    private func badgeSymbol(_ kind: InlineBadge.Kind) -> String {
        switch kind {
        case .pr: "arrow.triangle.pull"
        case .session: "terminal"
        case .scheduled: "clock.arrow.circlepath"
        case .slack: "bubble.left"
        case .info: "info.circle"
        }
    }

    private func badgeColors(_ tone: InlineBadge.Tone) -> (fg: Color, bg: Color) {
        switch tone {
        case .neutral: (.inkSecond, TodayLook.fillQuiet.color)
        case .ok: (.ink, TodayLook.fillQuiet.color)
        case .warning: (.urgentWords, TodayLook.urgentFill.color)
        case .attention: (.cautionWords, TodayLook.cautionFill.color)
        }
    }
}

/// The line between two rows on a card: the card's whole width, one device
/// pixel tall. A row above it is snapped to whole pixels (`pixelSnapped()`),
/// so the line never straddles two pixels and fades away, as half-point lines
/// at fractional offsets did on every other row.
struct IslandRowSeparator: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.displayScale) private var displayScale

    var body: some View {
        Rectangle()
            .fill(TodayLook.line(scheme))
            .frame(maxWidth: .infinity)
            .frame(height: 1 / max(displayScale, 1))
            .accessibilityHidden(true)
    }
}

/// Rounds a view's height up to whole device pixels, so what is stacked under
/// it (a separator, the next row) starts on a pixel boundary.
private struct PixelSnap: Layout {
    var scale: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let child = subviews.first else { return .zero }
        let size = child.sizeThatFits(proposal)
        let s = max(scale, 1)
        return CGSize(width: size.width, height: (size.height * s).rounded(.up) / s)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, anchor: .topLeading, proposal: ProposedViewSize(width: bounds.width, height: nil))
    }
}

private struct PixelSnapped: ViewModifier {
    @Environment(\.displayScale) private var displayScale
    func body(content: Content) -> some View { PixelSnap(scale: displayScale) { content } }
}

extension View {
    /// See `PixelSnap`.
    func pixelSnapped() -> some View { modifier(PixelSnapped()) }
}

/// Rows on one card: a hairline between two rows, none above the first.
struct IslandList<Item: Identifiable, Row: View>: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    var items: [Item]
    @ViewBuilder var row: (Item) -> Row

    var body: some View {
        let firstID = items.first?.id
        LazyVStack(alignment: .leading, spacing: 0) {
            ForEach(items) { item in
                if item.id != firstID {
                    IslandRowSeparator()
                }
                row(item).pixelSnapped()
            }
        }
        .islandCard()
    }
}

func stripInlineMarkdown(_ raw: String) -> String {
    guard raw.contains("`") || raw.contains("*") || raw.contains("[") || raw.contains("~") else {
        return raw
    }
    var out = raw
    var cursor = out.startIndex
    while cursor < out.endIndex, let open = out[cursor...].firstIndex(of: "[") {
        guard let close = out[open...].firstIndex(of: "]") else { break }
        let afterClose = out.index(after: close)
        if afterClose < out.endIndex, out[afterClose] == "(",
            let closeParen = out[afterClose...].firstIndex(of: ")")
        {
            let label = String(out[out.index(after: open) ..< close])
            out.replaceSubrange(open ... closeParen, with: label)
            cursor = out.index(open, offsetBy: label.count)
        } else {
            cursor = afterClose
        }
    }
    out = out.replacingOccurrences(of: "**", with: "")
    out = out.replacingOccurrences(of: "~~", with: "")
    out = out.replacingOccurrences(of: "`", with: "")
    return out
}

/// Reusable project bucket used across tabs to group items on one card.
struct IslandProjectGroup<Item: Identifiable>: Identifiable {
    var id: String
    var name: String
    var tile: Tile?
    var route: TodayRoute?
    var suggested = false
    var stripe: Stripe = .none
    var items: [Item]

    static func group(
        _ items: [Item],
        projectOrder: [ProjectChip] = [],
        preserveItemOrder: Bool = true,
        unlinkedTitle: String = "Unlinked",
        unlinkedFirst: Bool = false,
        project: (Item) -> ProjectChip?
    ) -> [IslandProjectGroup<Item>] {
        var order: [String] = []
        var buckets: [String: IslandProjectGroup<Item>] = [:]

        for item in items {
            let chip = project(item)
            let key = chip?.id ?? TodayKinds.unfiled
            if var existing = buckets[key] {
                if let chip, !chip.suggested {
                    existing.suggested = false
                    existing.tile = chip.tile
                }
                existing.items.append(item)
                buckets[key] = existing
            } else {
                order.append(key)
                buckets[key] = IslandProjectGroup(
                    id: key,
                    name: chip.map { IslandProjectOption.short($0.name) } ?? unlinkedTitle,
                    tile: chip?.tile,
                    route: chip?.route,
                    suggested: chip?.suggested ?? false,
                    items: [item]
                )
            }
        }

        if preserveItemOrder {
            return order.compactMap { buckets[$0] }
        }

        var result: [IslandProjectGroup<Item>] = []
        var used = Set<String>()
        if unlinkedFirst, let unlinked = buckets[TodayKinds.unfiled] {
            result.append(unlinked)
            used.insert(TodayKinds.unfiled)
        }
        for chip in projectOrder {
            if let bucket = buckets[chip.id], used.insert(chip.id).inserted {
                result.append(bucket)
            }
        }
        for key in order where key != TodayKinds.unfiled && used.insert(key).inserted {
            if let bucket = buckets[key] { result.append(bucket) }
        }
        if !unlinkedFirst, let unlinked = buckets[TodayKinds.unfiled], used.insert(TodayKinds.unfiled).inserted {
            result.append(unlinked)
        }
        return result
    }
}

/// Project-grouped card list: slim project sub-headers with black rounded-square monogram tiles (`TileView`).
struct IslandGroupedList<Item: Identifiable, GroupTrailing: View, Row: View>: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    var groups: [IslandProjectGroup<Item>]
    @ViewBuilder var groupTrailing: (IslandProjectGroup<Item>) -> GroupTrailing
    @ViewBuilder var row: (Item) -> Row

    var body: some View {
        LazyVStack(alignment: .leading, spacing: sizes.gap) {
            ForEach(groups) { group in
                VStack(alignment: .leading, spacing: 0) {
                    IslandGroupHeader(group: group, trailing: groupTrailing)
                    LazyVStack(alignment: .leading, spacing: 0) {
                        ForEach(group.items) { item in
                            IslandRowSeparator()
                            row(item).pixelSnapped()
                        }
                    }
                }
                .islandCard()
            }
        }
    }
}

private struct IslandGroupHeader<Item: Identifiable, Trailing: View>: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(\.colorScheme) private var scheme
    var group: IslandProjectGroup<Item>
    @ViewBuilder var trailing: (IslandProjectGroup<Item>) -> Trailing
    #if os(macOS)
    @State private var hovering = false
    #else
    private let hovering = false
    #endif

    private var headerOpacity: Double {
        let base = scheme == .dark ? 0.55 : 0.72
        guard group.route != nil, hovering else { return base }
        return scheme == .dark ? 0.78 : 0.96
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.micro, style: .continuous)
        HStack(spacing: 8) {
            Group {
                if let route = group.route {
                    Button {
                        pane.open(route)
                    } label: {
                        headerTitle(shape: shape)
                    }
                    .buttonStyle(.plain)
                } else {
                    headerTitle(shape: shape)
                }
            }
            Spacer(minLength: 6)
            trailing(group)
            Text("\(group.items.count)")
                .font(sizes.font(.caption, weight: .semibold))
                .foregroundStyle(.inkSecond)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .leading) {
            StripeView(stripe: group.stripe)
                .padding(.leading, 5)
                .padding(.vertical, 7)
        }
        .background(TodayLook.fillQuiet.color.opacity(headerOpacity), in: Rectangle())
        #if os(macOS)
        .onHover { hovering = $0 }
        #endif
    }

    private func headerTitle(shape: RoundedRectangle) -> some View {
        HStack(spacing: 8) {
            if let tile = group.tile {
                TileView(tile: tile, size: .chip)
            } else {
                Image(systemName: "plus")
                    .font(sizes.font(.caption2, weight: .bold))
                    .foregroundStyle(.inkSecond)
                    .frame(width: 20, height: 20)
                    .overlay(
                        shape.strokeBorder(TodayLook.line(scheme), style: StrokeStyle(lineWidth: 1, dash: [3, 2]))
                    )
                    .accessibilityHidden(true)
            }
            Text(group.suggested ? "✨ \(group.name)" : group.name)
                .font(sizes.text.footnote.weight(.bold))
                .foregroundStyle(group.suggested ? .mossWords : .ink)
                .lineLimit(1)
        }
        .contentShape(Rectangle())
    }
}

extension IslandGroupedList where GroupTrailing == EmptyView {
    init(groups: [IslandProjectGroup<Item>], @ViewBuilder row: @escaping (Item) -> Row) {
        self.init(groups: groups, groupTrailing: { _ in EmptyView() }, row: row)
    }
}

extension View {
    /// The one card every list and panel stands on.
    func islandCard() -> some View { modifier(IslandCard()) }
}

struct IslandCard: ViewModifier {
    @Environment(\.colorScheme) private var scheme
    func body(content: Content) -> some View {
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
        content
            .frame(maxWidth: .infinity, alignment: .leading)
            .clipShape(shape)
            .background {
                shape.fill(.card)
                    .shadow(color: .black.opacity(scheme == .dark ? 0.18 : 0.04), radius: 3, y: 1)
            }
            .overlay(shape.strokeBorder(.edge, lineWidth: 1))
    }
}

/// A group: its head folds it, and a tap on the head again opens it. The
/// project's tile where it is a project's, its name, its count, at most
/// one small button, and the arrow of what opens in place.
struct IslandSection<Trailing: View, Content: View>: View {
    @Environment(\.sizes) private var sizes
    var id: String
    var tile: Tile?
    var title: String
    var count: String?
    /// Folded until its head is tapped, where true.
    var startsFolded = false
    @ViewBuilder var trailing: () -> Trailing
    @ViewBuilder var content: () -> Content

    @Environment(IslandNav.self) private var envNav: IslandNav?
    @State private var localFolded = false
    private var folded: Bool {
        if let envNav {
            return envNav.isOpen("island:fold:" + id) != startsFolded
        }
        return localFolded != startsFolded
    }

    var body: some View {
        VStack(alignment: .leading, spacing: sizes.gap) {
            HStack(spacing: 8) {
                Button {
                    if let envNav {
                        envNav.flip("island:fold:" + id)
                    } else {
                        withAnimation(Island.motion) { localFolded.toggle() }
                    }
                } label: {
                    HStack(alignment: .center, spacing: sizes.gap) {
                        if let tile { TileView(tile: tile, size: .row) }
                        Text(title).font(sizes.font(.headline, weight: .bold)).foregroundStyle(.ink).lineLimit(1)
                        if let count { Text(count).font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.inkSecond) }
                        Spacer(minLength: 4)
                        Image(systemName: "chevron.down").font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.inkQuiet)
                            .rotationEffect(.degrees(folded ? 0 : 180))
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityHint(folded ? "Shows what it holds" : "Hides what it holds")
                trailing()
            }
            .padding(.horizontal, 6)
            .frame(minHeight: sizes.target)
            if !folded { content().transition(Island.reveal) }
        }
    }
}

extension IslandSection where Trailing == EmptyView {
    init(id: String, tile: Tile? = nil, title: String, count: String? = nil, startsFolded: Bool = false, @ViewBuilder content: @escaping () -> Content) {
        self.init(id: id, tile: tile, title: title, count: count, startsFolded: startsFolded, trailing: { EmptyView() }, content: content)
    }
}

// MARK: - Projects

/// Which projects a tab shows when none is picked.
enum IslandScope: String, CaseIterable {
    case important, all, noProject, closed

    var label: String {
        switch self {
        case .important: "Priority projects"
        case .all: "All projects"
        case .noProject: "Unlinked"
        case .closed: "Closed projects"
        }
    }

    var shortLabel: String {
        switch self {
        case .important: "Priority projects"
        case .all: "All"
        case .noProject: "Unlinked"
        case .closed: "Closed"
        }
    }

    var symbol: String {
        switch self {
        case .important: "exclamationmark.2"
        case .all: "folder"
        case .noProject: "plus.square.dashed"
        case .closed: "archivebox"
        }
    }
}

/// Canonical capsule dimensions shared by every Island bar pill, removable filter chip,
/// filter toggle pill, and compact menu capsule (`28pt` at default scale, matching
/// `TodayButtonStyle.small`).
enum IslandPillMetrics {
    static func height(_ sizes: PaneSizes) -> CGFloat { sizes(28) }
    static func horizontalPadding(_ sizes: PaneSizes) -> CGFloat { sizes(11) }
    static func spacing(_ sizes: PaneSizes) -> CGFloat { sizes(6) }
}

/// Solid 28pt capsule pill primitive shared across scrolling filter bars and removable filter chips
/// (matching `IslandPillMetrics` without applying Liquid Glass to scrolling content).
struct IslandControlPill<Lead: View, Trail: View>: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    var title: String
    var count: Int? = nil
    var highlighted = false
    var quiet = false
    @ViewBuilder var lead: () -> Lead
    @ViewBuilder var trail: () -> Trail

    var body: some View {
        HStack(spacing: IslandPillMetrics.spacing(sizes)) {
            lead()
            Text(title)
                .font(sizes.text.footnote.weight(.semibold))
                .foregroundStyle(highlighted ? .onAction : (quiet ? .inkSecond : .ink))
                .lineLimit(1)
            if let count, count > 0 {
                Text("\(count)")
                    .font(sizes.font(.caption2, weight: .semibold).monospacedDigit())
                    .foregroundStyle(highlighted ? Color.onAction.opacity(0.84) : TodayLook.inkSecond.color)
            }
            trail()
        }
        .padding(.horizontal, IslandPillMetrics.horizontalPadding(sizes))
        .frame(height: IslandPillMetrics.height(sizes))
        .background(highlighted ? TodayLook.action.color : TodayLook.card.color, in: Capsule())
        .overlay {
            if !highlighted {
                Capsule().strokeBorder(TodayLook.line(scheme), lineWidth: 0.5)
            }
        }
        .contentShape(Capsule())
    }
}

extension IslandControlPill where Lead == EmptyView, Trail == EmptyView {
    init(title: String, count: Int? = nil, highlighted: Bool = false, quiet: Bool = false) {
        self.init(title: title, count: count, highlighted: highlighted, quiet: quiet, lead: { EmptyView() }, trail: { EmptyView() })
    }
}

extension IslandControlPill where Trail == EmptyView {
    init(
        title: String,
        count: Int? = nil,
        highlighted: Bool = false,
        quiet: Bool = false,
        @ViewBuilder lead: @escaping () -> Lead
    ) {
        self.init(title: title, count: count, highlighted: highlighted, quiet: quiet, lead: lead, trail: { EmptyView() })
    }
}

/// Floating Liquid Glass capsule surface reserved for non-scrolling chrome (`IslandDetailHeader`).
struct IslandGlassPill<Lead: View, Trail: View>: View {
    @Environment(\.sizes) private var sizes
    var title: String
    var highlighted = false
    var quiet = false
    @ViewBuilder var lead: () -> Lead
    @ViewBuilder var trail: () -> Trail

    var body: some View {
        HStack(spacing: IslandPillMetrics.spacing(sizes)) {
            lead()
            Text(title)
                .font(sizes.text.footnote.weight(.semibold))
                .foregroundStyle(quiet ? .inkSecond : .ink)
                .lineLimit(1)
            trail()
        }
        .padding(.horizontal, IslandPillMetrics.horizontalPadding(sizes))
        .frame(height: IslandPillMetrics.height(sizes))
        .contentShape(Capsule())
        .glassEffect(
            highlighted
                ? .regular.tint(TodayLook.ink.color.opacity(0.22)).interactive()
                : .regular.interactive(),
            in: Capsule()
        )
    }
}

extension IslandGlassPill where Lead == EmptyView, Trail == EmptyView {
    init(title: String, highlighted: Bool = false, quiet: Bool = false) {
        self.init(title: title, highlighted: highlighted, quiet: quiet, lead: { EmptyView() }, trail: { EmptyView() })
    }
}

extension IslandGlassPill where Trail == EmptyView {
    init(title: String, highlighted: Bool = false, quiet: Bool = false, @ViewBuilder lead: @escaping () -> Lead) {
        self.init(title: title, highlighted: highlighted, quiet: quiet, lead: lead, trail: { EmptyView() })
    }
}

/// Solid removable capsule chip built on `IslandControlPill` so active filter chips match pill height and typography.
struct IslandFilterChip<Lead: View>: View {
    @Environment(\.sizes) private var sizes
    var title: String
    @ViewBuilder var lead: () -> Lead
    var remove: () -> Void

    var body: some View {
        Button(action: remove) {
            IslandControlPill(title: title) {
                lead()
            } trail: {
                Image(systemName: "xmark")
                    .font(sizes.font(.caption2, weight: .bold))
                    .foregroundStyle(.inkSecond)
            }
        }
        .buttonStyle(.plain)
        .accessibilityLabel(title)
        .accessibilityHint("Removes this filter")
    }
}

extension IslandFilterChip where Lead == EmptyView {
    init(title: String, remove: @escaping () -> Void) {
        self.init(title: title, lead: { EmptyView() }, remove: remove)
    }
}

/// A compact removable project chip representing a single project or a whole selected subtree.
struct IslandCompactProjectChip: Identifiable {
    var id: String
    var title: String
    var tile: Tile?
    var removedIDs: Set<String>
}

/// Shared parent-to-children lookup, subtree walk, and chip compaction for the nested project tree.
enum IslandProjectTreeHelper {
    static func childrenByParent(in options: [IslandProjectOption]) -> [String: [String]] {
        var map: [String: [String]] = [:]
        for option in options {
            if let parentID = option.parentID {
                map[parentID, default: []].append(option.id)
            }
        }
        return map
    }

    static func descendants(of id: String, children: [String: [String]]) -> [String] {
        var out: [String] = []
        var stack = Array((children[id] ?? []).reversed())
        var seen = Set<String>([id])
        while let next = stack.popLast() {
            guard seen.insert(next).inserted else { continue }
            out.append(next)
            if let kids = children[next] {
                stack.append(contentsOf: kids.reversed())
            }
        }
        return out
    }

    static func compactSelectedChips(
        selected: Set<String>,
        tree: [IslandProjectOption],
        fallback: [IslandProjectOption],
        children: [String: [String]]
    ) -> [IslandCompactProjectChip] {
        var covered = Set<String>()
        var chips: [IslandCompactProjectChip] = []
        for option in tree {
            guard selected.contains(option.id), !covered.contains(option.id) else { continue }
            let desc = descendants(of: option.id, children: children)
            if desc.isEmpty || desc.allSatisfy({ selected.contains($0) }) {
                let removed = Set([option.id] + desc)
                covered.formUnion(removed)
                chips.append(IslandCompactProjectChip(id: option.id, title: option.name, tile: option.tile, removedIDs: removed))
            } else {
                covered.insert(option.id)
                chips.append(IslandCompactProjectChip(id: option.id, title: option.name, tile: option.tile, removedIDs: [option.id]))
            }
        }
        let treeIDs = Set(tree.map(\.id))
        for id in selected.subtracting(treeIDs).sorted() {
            let option = fallback.first { $0.id == id }
            let label = option?.name ?? (id == TodayKinds.unfiled ? "Unlinked" : id)
            chips.append(IslandCompactProjectChip(id: id, title: label, tile: option?.tile, removedIDs: [id]))
        }
        return chips
    }
}

/// Compact color swatch shared by task flag filter pills/chips and project priority rows.
struct IslandFlagSwatch: View {
    private enum Kind {
        case urgent
        case flag(Flag)
    }

    private var kind: Kind
    private var active: Bool

    init(flag: Flag, active: Bool = false) {
        self.kind = .flag(flag)
        self.active = active
    }

    init(filter: IslandTaskFlagFilter, active: Bool = false) {
        if let flag = filter.flag {
            self.kind = .flag(flag)
        } else {
            self.kind = .urgent
        }
        self.active = active
    }

    var body: some View {
        switch kind {
        case .urgent:
            Circle()
                .fill(active ? Color.onAction : TodayLook.urgent.color)
                .frame(width: 7, height: 7)
        case let .flag(flag):
            Capsule()
                .fill(active ? Color.onAction : flag.color)
                .frame(width: 4, height: 11)
        }
    }
}

/// Compact capsule toggle pill used across the inline filter panel and priorities rows.
struct IslandFilterPill<Lead: View>: View {
    @Environment(\.sizes) private var sizes
    var title: String
    var count: Int? = nil
    var active: Bool
    @ViewBuilder var lead: () -> Lead
    var action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 5) {
                lead()
                Text(title)
                    .font(sizes.font(.caption, weight: .semibold))
                    .lineLimit(1)
                if let count, count > 0 {
                    Text("\(count)")
                        .font(sizes.font(.caption2, weight: .medium).monospacedDigit())
                        .foregroundStyle(active ? Color.onAction.opacity(0.82) : TodayLook.inkSecond.color)
                }
            }
            .foregroundStyle(active ? .onAction : .ink)
            .padding(.horizontal, sizes(10))
            .frame(height: IslandPillMetrics.height(sizes))
            .background(active ? Color.action : TodayLook.fillQuiet.color, in: Capsule())
            .overlay { if !active { Capsule().strokeBorder(.edge, lineWidth: 1) } }
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(active ? .isSelected : [])
    }
}

extension IslandFilterPill where Lead == EmptyView {
    init(title: String, count: Int? = nil, active: Bool, action: @escaping () -> Void) {
        self.init(title: title, count: count, active: active, lead: { EmptyView() }, action: action)
    }
}

enum IslandProjectCheckState { case off, mixed, on }

enum IslandProjectSelectionStyle { case checkbox, checkmark }

/// Reusable nested project tree list with folding chevrons, leading priority stripes,
/// optional task counts, and tri-state checkboxes or single-select checkmarks.
/// Search filtering is driven externally by the parent sheet's bottom input (`query`).
struct IslandProjectTreeList: View {
    @Environment(\.sizes) private var sizes

    var projectTree: [IslandProjectOption]
    var selectionStyle: IslandProjectSelectionStyle = .checkbox
    var query: String = ""
    var countForOption: (IslandProjectOption, [String: IslandProjectOption], [String: [String]]) -> Int = { option, _, _ in
        option.openCount + option.suggestedCount
    }
    var checkState: (IslandProjectOption, [String: [String]]) -> IslandProjectCheckState
    var onToggle: (IslandProjectOption, [String: [String]]) -> Void
    var emptyText: String = "No projects yet."

    @State private var foldedBranches: Set<String> = []

    private var trimmedQuery: String { query.trimmingCharacters(in: .whitespacesAndNewlines) }

    private func hasFoldedAncestor(_ option: IslandProjectOption, byID: [String: IslandProjectOption]) -> Bool {
        var cursor = option.parentID
        var visited = Set<String>()
        while let current = cursor, visited.insert(current).inserted {
            if foldedBranches.contains(current) { return true }
            cursor = byID[current]?.parentID
        }
        return false
    }

    private func visibleOptions(byID: [String: IslandProjectOption]) -> [IslandProjectOption] {
        if !trimmedQuery.isEmpty {
            return projectTree.filter { option in
                SearchField.matches(option.name, typed: trimmedQuery)
                    || (option.path.map { SearchField.matches($0, typed: trimmedQuery) } ?? false)
            }
        }
        return projectTree.filter { !hasFoldedAncestor($0, byID: byID) }
    }

    var body: some View {
        let byID = Dictionary(projectTree.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        let children = IslandProjectTreeHelper.childrenByParent(in: projectTree)
        let shown = visibleOptions(byID: byID)
        let hasTreeChildren = trimmedQuery.isEmpty && shown.contains { !(children[$0.id] ?? []).isEmpty }

        if shown.isEmpty {
            Text(trimmedQuery.isEmpty ? emptyText : "No matching projects.")
                .font(sizes.text.footnote)
                .foregroundStyle(.inkSecond)
                .padding(.vertical, 6)
                .padding(.horizontal, 4)
                .frame(maxWidth: .infinity, alignment: .leading)
        } else {
            VStack(alignment: .leading, spacing: 2) {
                ForEach(shown) { option in
                    let kids = children[option.id] ?? []
                    IslandProjectTreeRow(
                        option: option,
                        hasChildren: !kids.isEmpty,
                        isSearching: !trimmedQuery.isEmpty,
                        reserveChevronRoom: hasTreeChildren,
                        isFolded: foldedBranches.contains(option.id),
                        taskCount: countForOption(option, byID, children),
                        checkState: checkState(option, children),
                        selectionStyle: selectionStyle,
                        onToggleFold: {
                            withAnimation(.snappy) {
                                if foldedBranches.contains(option.id) {
                                    foldedBranches.remove(option.id)
                                } else {
                                    foldedBranches.insert(option.id)
                                }
                            }
                        },
                        onToggleSelect: {
                            onToggle(option, children)
                        }
                    )
                }
            }
        }
    }
}

/// Unified nested project selection sheet rendered inside `IslandSheetFrame` for both
/// single-select assignment/creation and multi-select filtering (`Filters` -> `Choose projects`).
struct IslandProjectPickerView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme

    var request: IslandProjectPickerRequest
    @Binding var query: String
    var inputFocused: FocusState<Bool>.Binding
    var canGoBack = false
    var presentation: IslandSheetPresentation = .popup
    var availableHeight: CGFloat? = nil
    var back: (() -> Void)? = nil
    var close: () -> Void

    private var currentMultiSelection: Set<String> {
        if case let .multi(selected, _, _) = request.mode { selected() } else { [] }
    }

    private var headerSubtitle: String? {
        switch request.mode {
        case .single:
            return request.itemTitle
        case .multi:
            let count = currentMultiSelection.count
            return count == 0 ? request.itemTitle : "\(count) selected"
        }
    }

    private func finishSelection() {
        if canGoBack, let back {
            back()
        } else {
            close()
        }
    }

    private func multiSubtreeCount(
        custom: (@MainActor (IslandProjectOption, [String: IslandProjectOption], [String: [String]]) -> Int)?
    ) -> (IslandProjectOption, [String: IslandProjectOption], [String: [String]]) -> Int {
        { option, byID, children in
            if let custom {
                return custom(option, byID, children)
            }
            let kids = children[option.id] ?? []
            if kids.isEmpty {
                return option.openCount + option.suggestedCount
            }
            let ids = [option.id] + IslandProjectTreeHelper.descendants(of: option.id, children: children)
            return ids.reduce(0) { sum, id in
                guard let item = byID[id] else { return sum }
                return sum + item.openCount + item.suggestedCount
            }
        }
    }

    private func multiCheckState(for id: String, children: [String: [String]], selected: Set<String>) -> IslandProjectCheckState {
        let selectedSelf = selected.contains(id)
        let desc = IslandProjectTreeHelper.descendants(of: id, children: children)
        if desc.isEmpty {
            return selectedSelf ? .on : .off
        }
        let allChildrenSelected = desc.allSatisfy { selected.contains($0) }
        if selectedSelf && allChildrenSelected {
            return .on
        }
        if selectedSelf || desc.contains(where: { selected.contains($0) }) {
            return .mixed
        }
        return .off
    }

    private var resolvedEyebrow: String {
        if let custom = request.eyebrow {
            return custom
        }
        return request.title.localizedCaseInsensitiveContains("project") ? "" : "Projects"
    }

    private var isMultiMode: Bool {
        if case .multi = request.mode { return true }
        return false
    }

    var body: some View {
        let trimmed = query.trimmingCharacters(in: .whitespacesAndNewlines)
        IslandSheetFrame(
            eyebrow: resolvedEyebrow,
            title: request.title,
            subtitle: headerSubtitle,
            canGoBack: canGoBack,
            presentation: presentation,
            bodyMode: .fitted(anchor: .top),
            availableHeight: availableHeight,
            hasTop: true,
            hasBottom: isMultiMode,
            back: back,
            close: close,
            lead: {
                IslandTypeBadge(symbol: "folder", tone: .accent, size: 32)
            },
            headerTrailing: {
                if case let .multi(_, _, onToggle) = request.mode, !currentMultiSelection.isEmpty {
                    Button("Clear") {
                        withAnimation(Island.motion) {
                            onToggle([])
                        }
                    }
                    .buttonStyle(.plain)
                    .font(sizes.text.footnote.weight(.semibold))
                    .foregroundStyle(.inkSecond)
                }
            },
            headerAction: { EmptyView() },
            topContent: {
                HStack(spacing: 8) {
                    Image(systemName: "magnifyingglass")
                        .font(sizes.font(.footnote, weight: .medium))
                        .foregroundStyle(.inkQuiet)
                        .accessibilityHidden(true)
                    TextField("Search projects\u{2026}", text: $query)
                        .textFieldStyle(.plain)
                        .font(sizes.text.body)
                        .focused(inputFocused)
                        .autocorrectionDisabled()
                        #if os(iOS)
                    .textInputAutocapitalization(.never)
                        #endif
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
                        .accessibilityLabel("Clear project search")
                    }
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(
                    TodayLook.bed(scheme),
                    in: RoundedRectangle(cornerRadius: TodayLook.Radius.control, style: .continuous)
                )
                .padding(.horizontal, 16)
                .padding(.vertical, 10)
            },
            bodyContent: {
                VStack(alignment: .leading, spacing: 6) {
                    if case let .single(selectedID, allowRemove, removeLabel, onSelect) = request.mode,
                        allowRemove, selectedID != nil, trimmed.isEmpty
                    {
                        Button {
                            onSelect(nil)
                            finishSelection()
                        } label: {
                            HStack(spacing: 8) {
                                Image(systemName: "folder.badge.minus")
                                    .font(sizes.text.footnote.weight(.semibold))
                                    .foregroundStyle(.inkSecond)
                                    .frame(width: 20, height: 20)
                                Text(removeLabel)
                                    .font(sizes.text.footnote.weight(.semibold))
                                    .foregroundStyle(.ink)
                                Spacer(minLength: 4)
                            }
                            .padding(.horizontal, 12)
                            .padding(.vertical, 8)
                            .background(
                                TodayLook.fillQuiet.color.opacity(0.65),
                                in: RoundedRectangle(cornerRadius: TodayLook.Radius.control, style: .continuous)
                            )
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }

                    switch request.mode {
                    case let .single(selectedID, _, _, onSelect):
                        IslandProjectTreeList(
                            projectTree: request.projectTree,
                            selectionStyle: .checkmark,
                            query: query,
                            checkState: { option, _ in option.id == selectedID ? .on : .off },
                            onToggle: { option, _ in
                                onSelect(option.id)
                                finishSelection()
                            },
                            emptyText: "No active projects yet."
                        )

                    case let .multi(selected, customCount, onToggle):
                        let current = selected()
                        IslandProjectTreeList(
                            projectTree: request.projectTree,
                            selectionStyle: .checkbox,
                            query: query,
                            countForOption: multiSubtreeCount(custom: customCount),
                            checkState: { option, children in
                                multiCheckState(for: option.id, children: children, selected: current)
                            },
                            onToggle: { option, children in
                                let ids = [option.id] + IslandProjectTreeHelper.descendants(of: option.id, children: children)
                                var updated = current
                                if multiCheckState(for: option.id, children: children, selected: current) == .on {
                                    updated.subtract(ids)
                                } else {
                                    updated.formUnion(ids)
                                }
                                withAnimation(Island.motion) {
                                    onToggle(updated)
                                }
                            },
                            emptyText: "No projects yet."
                        )
                    }
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .frame(maxWidth: .infinity, alignment: .topLeading)
            },
            bottomContent: {
                if case .multi = request.mode {
                    HStack(spacing: 10) {
                        if !currentMultiSelection.isEmpty {
                            Text("\(currentMultiSelection.count) selected")
                                .font(sizes.text.footnote)
                                .foregroundStyle(.inkSecond)
                        }
                        Spacer(minLength: 8)
                        Button("Done") {
                            finishSelection()
                        }
                        .buttonStyle(.today(.small))
                    }
                    .padding(.horizontal, 16)
                    .padding(.vertical, 10)
                }
            }
        )
    }
}

private struct IslandProjectTreeRow: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme

    var option: IslandProjectOption
    var hasChildren: Bool
    var isSearching: Bool
    var reserveChevronRoom: Bool
    var isFolded: Bool
    var taskCount: Int
    var checkState: IslandProjectCheckState
    var selectionStyle: IslandProjectSelectionStyle = .checkbox
    var onToggleFold: () -> Void
    var onToggleSelect: () -> Void

    #if os(macOS)
    @State private var hovering = false
    #else
    private let hovering = false
    #endif

    private var indent: CGFloat {
        isSearching ? 0 : CGFloat(min(option.depth, 4)) * 16
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.micro, style: .continuous)
        HStack(spacing: 4) {
            if !isSearching && hasChildren {
                Button(action: onToggleFold) {
                    Image(systemName: "chevron.right")
                        .font(.system(size: 9, weight: .bold))
                        .foregroundStyle(.inkQuiet)
                        .rotationEffect(.degrees(isFolded ? 0 : 90))
                        .frame(width: 16, height: 24)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(isFolded ? "Show child projects" : "Hide child projects")
            } else if !isSearching && reserveChevronRoom {
                Color.clear
                    .frame(width: 16, height: 24)
                    .accessibilityHidden(true)
            }

            Button(action: onToggleSelect) {
                HStack(spacing: 8) {
                    if let tile = option.tile {
                        TileView(tile: tile, size: .chip)
                    } else {
                        Image(systemName: "plus")
                            .font(sizes.font(.caption2, weight: .bold))
                            .foregroundStyle(.inkSecond)
                            .frame(width: 20, height: 20)
                            .overlay(
                                shape.strokeBorder(TodayLook.line(scheme), style: StrokeStyle(lineWidth: 1, dash: [3, 2]))
                            )
                            .accessibilityHidden(true)
                    }
                    VStack(alignment: .leading, spacing: 1) {
                        Text(option.name)
                            .font(sizes.text.footnote.weight(option.depth == 0 ? .semibold : .medium))
                            .foregroundStyle(.ink)
                            .lineLimit(1)
                        if isSearching, let path = option.path, !path.isEmpty {
                            Text(path)
                                .font(sizes.font(.caption2))
                                .foregroundStyle(.inkSecond)
                                .lineLimit(1)
                        }
                    }
                    Spacer(minLength: 6)
                    if !option.active && option.id != TodayKinds.unfiled {
                        Text("Closed")
                            .font(sizes.font(.caption2, weight: .semibold))
                            .foregroundStyle(.inkSecond)
                    }
                    if taskCount > 0 {
                        Text("\(taskCount)")
                            .font(sizes.font(.caption, weight: .medium).monospacedDigit())
                            .foregroundStyle(.inkSecond)
                    }
                    selectionIndicator
                }
                .padding(.vertical, 6)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(option.name)
            .accessibilityAddTraits(checkState == .on ? .isSelected : [])
        }
        .padding(.leading, 12 + indent)
        .padding(.trailing, 8)
        .overlay(alignment: .leading) {
            if let flag = option.flag {
                StripeView(stripe: Stripe(flag))
                    .padding(.leading, 4)
                    .padding(.vertical, 6)
            }
        }
        .background(
            checkState == .on
                ? TodayLook.ink.color.opacity(scheme == .dark ? 0.10 : 0.05)
                : (hovering ? TodayLook.fillQuiet.color.opacity(0.85) : Color.clear),
            in: RoundedRectangle(cornerRadius: 8, style: .continuous)
        )
        #if os(macOS)
        .onHover { hovering = $0 }
        #endif
    }

    @ViewBuilder private var selectionIndicator: some View {
        switch selectionStyle {
        case .checkbox:
            checkBox
        case .checkmark:
            if checkState == .on {
                Image(systemName: "checkmark")
                    .font(.system(size: 13, weight: .bold))
                    .foregroundStyle(.action)
                    .frame(width: 18, height: 18)
                    .accessibilityHidden(true)
            } else {
                Color.clear
                    .frame(width: 18, height: 18)
                    .accessibilityHidden(true)
            }
        }
    }

    private var checkBox: some View {
        let box = RoundedRectangle(cornerRadius: 5, style: .continuous)
        return ZStack {
            switch checkState {
            case .off:
                box.strokeBorder(TodayLook.inkQuiet.color.opacity(0.45), lineWidth: 1.25)
            case .mixed:
                box.fill(Color.action.opacity(0.75))
                Image(systemName: "minus")
                    .font(.system(size: 9, weight: .bold))
                    .foregroundStyle(.onAction)
            case .on:
                box.fill(Color.action)
                Image(systemName: "checkmark")
                    .font(.system(size: 9, weight: .bold))
                    .foregroundStyle(.onAction)
            }
        }
        .frame(width: 18, height: 18)
        .accessibilityHidden(true)
    }
}

/// A head's quiet line and title for every tab: the tab's name, one line.
struct IslandHeader<Trailing: View>: View {
    @Environment(\.sizes) private var sizes
    var title: String
    var line: String?
    var isSyncing = false
    @ViewBuilder var trailing: () -> Trailing

    var body: some View {
        HStack(alignment: .center, spacing: 8) {
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(title)
                        .font(sizes.text.pageTitle(title))
                        .foregroundStyle(.ink)
                        .lineLimit(1)
                        .accessibilityAddTraits(.isHeader)
                    if isSyncing, line == nil {
                        ProgressView().controlSize(.mini)
                    }
                }
                HStack(spacing: 6) {
                    Text(line ?? " ")
                        .font(sizes.text.body)
                        .foregroundStyle(.inkSecond)
                        .lineLimit(1)
                        .opacity(line == nil ? 0 : 1)
                        .accessibilityHidden(line == nil)
                    if isSyncing, line != nil {
                        ProgressView().controlSize(.mini)
                    }
                }
            }
            Spacer(minLength: 6)
            trailing()
        }
        .frame(minHeight: sizes(52), alignment: .center)
        .padding(.horizontal, 12)
    }
}

extension IslandHeader where Trailing == EmptyView {
    init(title: String, line: String?, isSyncing: Bool = false) {
        self.init(title: title, line: line, isSyncing: isSyncing) { EmptyView() }
    }
}

/// A compact command in a section header or an activity card.
struct IslandAction: View {
    @Environment(\.pane) private var pane
    var button: ButtonPresentation

    var body: some View {
        Button(button.title) { pane.perform(button) }
            .buttonStyle(.today(.small))
            .disabled(!button.enabled)
    }
}

/// A record page's head, on the ground and scrolling with the page: a way
/// back that reads as where the record sits ("‹ External API"), the
/// record's title at a size a page's title takes beside the tabs' heads,
/// its quiet line, and its one control at the end of the title's first line.
struct IslandDetailHeader<Trailing: View>: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.words) private var words
    var back: (() -> Void)?
    var place: String?
    var symbol: String?
    var glyph: Glyph?
    var title: String
    var line: String?
    @ViewBuilder var trailing: () -> Trailing

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if back != nil || place != nil {
                Button {
                    back?()
                } label: {
                    IslandGlassPill(title: place ?? words.back, quiet: true) {
                        if back != nil {
                            Image(systemName: "chevron.left")
                                .font(sizes.font(.caption2, weight: .bold))
                                .foregroundStyle(.inkSecond)
                        }
                    }
                }
                .buttonStyle(.plain)
                .disabled(back == nil)
                .accessibilityLabel(words.back)
            }
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                if let symbol {
                    Image(systemName: symbol).font(sizes.font(.headline, weight: .semibold)).foregroundStyle(.inkSecond).accessibilityHidden(true)
                } else if let glyph {
                    GlyphView(glyph: glyph)
                }
                VStack(alignment: .leading, spacing: 4) {
                    Text(title).font(sizes.text.sheetTitle(title)).foregroundStyle(.ink)
                        .fixedSize(horizontal: false, vertical: true).accessibilityAddTraits(.isHeader)
                    if let line, !line.isEmpty {
                        Text(line).font(sizes.text.footnote).foregroundStyle(.inkSecond).fixedSize(horizontal: false, vertical: true)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                trailing()
            }
            .padding(.horizontal, 4)
        }
        .padding(.horizontal, 8)
    }
}

// MARK: - Shared Brief, PR, Thread & Task Row Helpers

/// Maps a Substrate record path (`~/tasks/task/<id>`, `providers.../calendarevent/<id>`, etc.)
/// to its in-app `TodayRoute` when one exists.
func islandRoute(forRecordPath path: String?) -> TodayRoute? {
    guard let path, let ref = RecordReference(path: path) else { return nil }
    switch ref.kind {
    case TodayKinds.task: return .task(ref.recordID)
    case TodayKinds.list: return .project(ref.recordID)
    case TodayKinds.contact: return .person(ref.recordID)
    default:
        if ref.kind == TodayKinds.appleEvent || ref.kind.contains("/calendarevent") {
            return .meeting(ref.recordID)
        }
        return nil
    }
}

/// Returns `false` when `app` explicitly resolves `route` to `.missing` ("Not here").
func islandHasPage(_ route: TodayRoute, in app: TodayPresentation?) -> Bool {
    guard let app else { return true }
    if case .missing = app.page(route) { return false }
    return true
}

/// Picks the highest-priority `ContextAttachment` targeting `recordID` or `path` when the
/// underlying record itself is outside the loaded window.
func islandBestAttachment(matchingRecordID recordID: String, path: String?, in app: TodayPresentation) -> ContextAttachment? {
    let statusRank: [ContextAttachment.Status: Int] = [
        .ready: 0, .running: 1, .requested: 2, .waiting: 3, .queued: 4, .error: 5, .skipped: 6,
    ]
    let phaseRank: [ContextAttachment.Phase: Int] = [
        .pre: 0, .post: 1, .live: 2, .brief: 3, .digest: 4,
    ]
    let normalizedID = path.flatMap { RecordReference(path: $0)?.recordID } ?? recordID
    let matches = app.island.attachments.filter { attachment in
        guard let target = attachment.target, !target.isEmpty else { return false }
        if let path, target == path { return true }
        if target == normalizedID { return true }
        return RecordReference(path: target)?.recordID == normalizedID
    }
    return matches.min { lhs, rhs in
        let l = (statusRank[lhs.status] ?? 9, phaseRank[lhs.phase] ?? 9, -(lhs.updatedAt?.timeIntervalSince1970 ?? 0), lhs.id)
        let r = (statusRank[rhs.status] ?? 9, phaseRank[rhs.phase] ?? 9, -(rhs.updatedAt?.timeIntervalSince1970 ?? 0), rhs.id)
        return l < r
    }
}

/// Opens an in-app record detail when loaded, otherwise falls back to a matching
/// `ContextAttachment` detail panel, `url`, or Substrate Console — never `"Not here"`.
@MainActor
func islandDetailOrFallback(
    forPath path: String?,
    url: String?,
    app: TodayPresentation?,
    nav: IslandNav?,
    pane: PaneActions,
    sourceTab: IslandTab = .now,
    push: Bool = false,
    allowAttachmentFallback: Bool = true
) {
    @MainActor func present(_ detail: IslandDetail) {
        guard let nav else {
            if case let .route(route) = detail { pane.open(route) }
            return
        }
        if push {
            nav.pushDetail(detail)
        } else {
            nav.openDetail(detail, from: sourceTab)
        }
    }

    if let path, let ref = RecordReference(path: path), let mappedRoute = islandRoute(forRecordPath: path) {
        if islandHasPage(mappedRoute, in: app) {
            present(.route(mappedRoute))
            return
        }
        if allowAttachmentFallback,
            let app,
            nav != nil,
            let attachment = islandBestAttachment(matchingRecordID: ref.recordID, path: path, in: app)
        {
            present(.attachment(attachment))
            return
        }
        if let url, !url.isEmpty {
            pane.openURL(url)
            return
        }
        if let consoleURL = SourcePages.console(app?.server, path: path) {
            pane.openURL(consoleURL)
            return
        }
        return
    }
    if let url, !url.isEmpty {
        pane.openURL(url)
    } else if let path, !path.isEmpty, let consoleURL = SourcePages.console(app?.server, path: path) {
        pane.openURL(consoleURL)
    }
}

@MainActor
func islandOpenBriefTarget(path: String?, url: String?, app: TodayPresentation? = nil, nav: IslandNav?, pane: PaneActions) {
    islandDetailOrFallback(forPath: path, url: url, app: app, nav: nav, pane: pane, push: true)
}

func islandPRTone(_ pr: ProjectBrief.LinkedPR) -> IslandTypeBadge.Tone {
    let checks = (pr.checks ?? "").lowercased()
    let review = (pr.reviewState ?? "").lowercased()
    if checks.contains("fail") || review.contains("changes") { return .urgent }
    if checks.contains("pend") || review.contains("review") { return .caution }
    return .neutral
}

func islandBriefBandTone(_ band: String?) -> InlineBadge.Tone {
    switch ProjectBrief.normalizedBand(band) {
    case .blocked: .warning
    case .needsYou: .attention
    case .onTrack: .ok
    case .quiet, .custom, nil: .neutral
    }
}

struct IslandProjectMetaBadge: View {
    @Environment(\.sizes) private var sizes
    var text: String
    var tone: InlineBadge.Tone = .neutral

    var body: some View {
        let fg: Color =
            switch tone {
            case .warning: .urgentWords
            case .attention: .cautionWords
            case .ok: .ink
            case .neutral: .inkSecond
            }
        let bg: Color =
            switch tone {
            case .warning: TodayLook.urgentFill.color
            case .attention: TodayLook.cautionFill.color
            case .ok, .neutral: TodayLook.fillQuiet.color
            }
        Text(text)
            .font(sizes.font(.caption2, weight: .semibold))
            .foregroundStyle(fg)
            .lineLimit(1)
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            .background(bg, in: Capsule())
    }
}

/// Shared Living Status Brief block (`stateWord`, Markdown `summary`, `NEXT MOVE`, clickable `[1]` citations).
struct IslandLivingBriefContent: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(IslandNav.self) private var envNav: IslandNav?

    var brief: ProjectBrief
    var refreshButton: ButtonPresentation? = nil
    var showUpdatedAndRefresh = true
    var showNextMove = true

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if brief.stateWord != nil || brief.stateBand != nil || brief.status == .requested || brief.status == .error {
                HStack(alignment: .center, spacing: 6) {
                    if let bandLabel = brief.stateWord ?? ProjectBrief.bandDisplayLabel(brief.stateBand), !bandLabel.isEmpty {
                        let pillKind: Pill.Kind =
                            switch ProjectBrief.normalizedBand(brief.stateBand) {
                            case .blocked: .urgent
                            case .needsYou: .caution
                            case .onTrack, .quiet, .custom, nil: .neutral
                            }
                        PillView(Pill(pillKind, bandLabel))
                    }
                    if brief.status == .requested {
                        HStack(spacing: 4) {
                            ProgressView().controlSize(.mini)
                            Text("Refreshing\u{2026}")
                                .font(sizes.font(.caption))
                                .foregroundStyle(.inkSecond)
                        }
                    } else if brief.status == .error {
                        Text("Brief refresh failed")
                            .font(sizes.font(.caption, weight: .medium))
                            .foregroundStyle(.urgentWords)
                    }
                    Spacer(minLength: 4)
                }
            }

            if let summary = brief.summary, !summary.isEmpty {
                IslandCitedMarkdownText(text: summary, citations: brief.citations)
                    .font(sizes.text.body)
                    .foregroundStyle(.ink)
                    .fixedSize(horizontal: false, vertical: true)
            }

            if showNextMove, let nextMove = brief.nextMove, !nextMove.isEmpty {
                VStack(alignment: .leading, spacing: 3) {
                    Text("NEXT MOVE")
                        .font(sizes.font(.caption2, weight: .semibold))
                        .foregroundStyle(.cautionWords)
                    Text(nextMove)
                        .font(sizes.text.footnote.weight(.medium))
                        .foregroundStyle(.ink)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .padding(8)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(
                    TodayLook.cautionFill.color.opacity(0.45),
                    in: RoundedRectangle(cornerRadius: TodayLook.Radius.control, style: .continuous)
                )
            }

            if !brief.citations.isEmpty {
                IslandCitationsDisclosure(citations: brief.citations, sources: brief.sources)
            }

            if showUpdatedAndRefresh && (brief.updatedAt != nil || refreshButton != nil) {
                HStack(alignment: .center, spacing: 8) {
                    if let updated = brief.updatedAt {
                        Text("Updated \(updated.formatted(date: .abbreviated, time: .shortened))")
                            .font(sizes.font(.caption))
                            .foregroundStyle(.inkSecond)
                    }
                    Spacer(minLength: 4)
                    if let refreshButton {
                        let isRefreshing = brief.status == .requested
                        IslandActionButton(
                            symbol: isRefreshing ? nil : "arrow.clockwise",
                            label: isRefreshing ? "Refreshing\u{2026}" : refreshButton.title,
                            busy: isRefreshing
                        ) {
                            pane.perform(refreshButton)
                        }
                    }
                }
            }
        }
    }
}

/// Shared Open PR row (supports both owner and non-owner pull requests).
struct IslandLinkedPRRow: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    var pr: ProjectBrief.LinkedPR
    var padding: CGFloat = 12

    var body: some View {
        Button {
            if let url = pr.url, !url.isEmpty { pane.openURL(url) }
        } label: {
            HStack(alignment: .center, spacing: 10) {
                IslandTypeBadge(symbol: "arrow.triangle.pull", tone: islandPRTone(pr), size: 28)
                VStack(alignment: .leading, spacing: 3) {
                    Text(pr.title)
                        .font(sizes.text.rowTitle)
                        .foregroundStyle(.ink)
                        .lineLimit(2)
                        .multilineTextAlignment(.leading)
                    let meta = [
                        pr.repo,
                        pr.number.map { "#\($0)" },
                        pr.author,
                        pr.checks,
                        pr.reviewState,
                    ].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
                    if !meta.isEmpty {
                        Text(meta)
                            .font(sizes.text.footnote)
                            .foregroundStyle(.inkSecond)
                            .lineLimit(1)
                    }
                }
                Spacer(minLength: 4)
                if let url = pr.url, !url.isEmpty {
                    Image(systemName: "arrow.up.right")
                        .font(sizes.font(.caption2, weight: .semibold))
                        .foregroundStyle(.inkQuiet)
                }
            }
            .padding(padding)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(pr.url == nil || pr.url?.isEmpty == true)
    }
}

/// Shared active Slack/discussion thread row.
struct IslandLinkedThreadRow: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    var thread: ProjectBrief.LinkedThread
    var padding: CGFloat = 12
    var showWaitingBadge = true

    var body: some View {
        Button {
            if let url = thread.url, !url.isEmpty { pane.openURL(url) }
        } label: {
            HStack(alignment: .center, spacing: 10) {
                IslandTypeBadge(symbol: "bubble.left.fill", tone: (showWaitingBadge && thread.waitingOnMe) ? .caution : .neutral, size: 28)
                VStack(alignment: .leading, spacing: 3) {
                    HStack(spacing: 6) {
                        Text(thread.title)
                            .font(sizes.text.rowTitle)
                            .foregroundStyle(.ink)
                            .lineLimit(1)
                        if showWaitingBadge && thread.waitingOnMe {
                            PillView(Pill(.caution, "Waiting on you"))
                        }
                    }
                    let line = [thread.channel, thread.author, thread.summary].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
                    if !line.isEmpty {
                        Text(line)
                            .font(sizes.text.footnote)
                            .foregroundStyle(.inkSecond)
                            .lineLimit(2)
                            .multilineTextAlignment(.leading)
                    }
                }
                Spacer(minLength: 4)
                if let url = thread.url, !url.isEmpty {
                    Image(systemName: "arrow.up.right")
                        .font(sizes.font(.caption2, weight: .semibold))
                        .foregroundStyle(.inkQuiet)
                }
            }
            .padding(padding)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(thread.url == nil || thread.url?.isEmpty == true)
    }
}

/// Trailing accessory for an `OpenTasksPage.Row`. A suggested task is a task
/// that can be done as it is: thumbs-down (with countdown/undo) to dismiss it,
/// its source, and the tick, which finishes it without accepting it first.
/// An open task has its source and its tick. While a choice of the row's
/// menu waits to be taken back, its way back stands in the tick's place, as
/// on a row of the day; "Won't do" on a suggestion waits in its thumbs-down.
struct IslandTaskRowAccessory: View {
    @Environment(\.pane) private var pane
    @Environment(PaneViewState.self) private var state: PaneViewState?
    var row: OpenTasksPage.Row

    private var dismiss: ButtonPresentation? {
        row.suggested ? OpenTasksPage.Row.suggestedButtons(taskID: row.id, title: row.title).dismiss : nil
    }

    var body: some View {
        if let dismiss {
            IslandRowActionButton(button: dismiss, symbol: Symbol.thumbsDown.systemName, role: .secondary)
        }
        if let link = row.links.first {
            IslandRowActionButton(symbol: Symbol.leaves.systemName, label: "Open in \(link.title)", role: .secondary) {
                pane.openURL(link.url)
            }
        }
        IslandRowTick(button: state?.ticking(row.tick, menu: row.menu, besides: dismiss) ?? row.tick)
    }
}
