import SubstrateCore
import SubstrateUI
import SwiftUI
import TodayCore

/// Presentation style for `IslandDetailPanel`: 1-column iPhone bottom sliding overlay,
/// Island-expanding `.popup` on macOS/iPadOS, or an explicit `.column`.
enum IslandPanelPresentation: Equatable { case overlay, popup, column }

/// Bottom-sliding or column-docked Liquid Glass panel used across every tab whenever the user taps
/// a task, meeting, approval, agent session, or linked record (`project`, `person`, etc.).
///
/// Layout invariants:
/// 1. Content-hugging dynamic height in overlay mode; full-height scrolling in column mode.
/// 2. One unified header (compact eyebrow + back/close controls, record badge, real title, trailing primary action).
/// 3. Strict provenance: every shown item is either linked to a real record (`›` / `↗`) or clearly marked with `✨`.
/// 4. Three clear sections — Top-level info, Related records, Actions — plus a pinned `✨ Chat with Moss` footer.
struct IslandDetailPanel: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(\.colorScheme) private var scheme
    @Environment(\.windowHeight) private var windowHeight
    @Environment(\.islandAskMoss) private var islandAskMoss
    @Environment(IslandNav.self) private var envNav: IslandNav?
    @Environment(PaneViewState.self) private var envState: PaneViewState?

    var app: TodayPresentation
    var detail: IslandDetail
    var canGoBack = false
    var presentation: IslandPanelPresentation = .overlay
    var back: () -> Void = {}
    var close: () -> Void

    @State private var drag: CGFloat = 0
    @State private var headerHeight: CGFloat = 92
    @State private var bodyHeight: CGFloat?
    @State private var footerHeight: CGFloat = 56
    @State private var showsOverlapOptions = false
    @State private var fallbackState = PaneViewState()

    private var state: PaneViewState { envState ?? fallbackState }

    private var showsFooter: Bool {
        if case .mossSettings = detail { false } else { true }
    }

    private var maxPanelHeight: CGFloat {
        let available = windowHeight ?? 760
        if presentation == .popup {
            return max(260, min(600, available * 0.70, available - 120))
        }
        return max(260, min(available * 0.82, available - 64))
    }

    private var maxBodyHeight: CGFloat {
        max(120, maxPanelHeight - headerHeight - (showsFooter ? footerHeight + 1 : 0) - 1)
    }

    private var resolvedBodyHeight: CGFloat {
        min(max(bodyHeight ?? 200, 44), maxBodyHeight)
    }

    var body: some View {
        switch presentation {
        case .column:
            VStack(spacing: 0) {
                header
                hairline
                content
                if showsFooter {
                    hairline
                    footer
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(TodayLook.card.color.ignoresSafeArea())
            .environment(state)
            .onChange(of: detail.id) { _, _ in
                bodyHeight = nil
                showsOverlapOptions = false
            }

        case .popup:
            let shape = RoundedRectangle(cornerRadius: 16, style: .continuous)
            VStack(spacing: 0) {
                header
                    .onGeometryChange(for: CGFloat.self) {
                        $0.size.height
                    } action: {
                        headerHeight = $0
                    }
                hairline
                content
                if showsFooter {
                    hairline
                    footer
                        .onGeometryChange(for: CGFloat.self) {
                            $0.size.height
                        } action: {
                            footerHeight = $0
                        }
                }
            }
            .frame(maxWidth: 540)
            .background(TodayLook.card.color, in: shape)
            .clipShape(shape)
            .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.75))
            .shadow(color: .black.opacity(scheme == .dark ? 0.42 : 0.16), radius: 22, y: 8)
            .environment(state)
            .onChange(of: detail.id) { _, _ in
                bodyHeight = nil
                showsOverlapOptions = false
            }

        case .overlay:
            #if os(macOS)
            let shape = RoundedRectangle(cornerRadius: 16, style: .continuous)
            #else
            let shape = UnevenRoundedRectangle(topLeadingRadius: 26, topTrailingRadius: 26, style: .continuous)
            #endif

            VStack(spacing: 0) {
                header
                    .contentShape(Rectangle())
                    .onGeometryChange(for: CGFloat.self) {
                        $0.size.height
                    } action: {
                        headerHeight = $0
                    }
                    .gesture(
                        DragGesture()
                            .onChanged { drag = max(0, $0.translation.height) }
                            .onEnded { value in
                                if value.translation.height > 100 { close() }
                                withAnimation(Island.motion) { drag = 0 }
                            })
                hairline
                content
                if showsFooter {
                    hairline
                    footer
                        .onGeometryChange(for: CGFloat.self) {
                            $0.size.height
                        } action: {
                            footerHeight = $0
                        }
                }
            }
            .frame(maxWidth: 680)
            .background(.card.opacity(0.96), in: shape)
            .glassEffect(.regular, in: shape)
            .clipShape(shape)
            .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
            .shadow(color: .black.opacity(0.22), radius: 26, y: 6)
            .offset(y: drag)
            #if os(macOS)
            .padding(.horizontal, 16)
            .padding(.bottom, 16)
            #else
            .ignoresSafeArea(.container, edges: .bottom)
            #endif
            .environment(state)
            .onChange(of: detail.id) { _, _ in
                bodyHeight = nil
                showsOverlapOptions = false
            }
        }
    }

    private var hairline: some View {
        Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
    }

    // MARK: - Unified Single Header

    private var header: some View {
        let info = resolvedHeader
        return VStack(alignment: .leading, spacing: 10) {
            if presentation == .overlay {
                HStack {
                    Spacer()
                    Capsule().fill(.inkQuiet.opacity(0.55)).frame(width: 36, height: 4)
                    Spacer()
                }
                .padding(.top, 8)
            }

            HStack(spacing: 8) {
                if canGoBack {
                    Button(action: back) {
                        IslandGlassPill(title: "Back") {
                            Image(systemName: "chevron.left")
                                .font(sizes.font(.caption2, weight: .bold))
                                .foregroundStyle(.ink)
                        }
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Back")
                }

                Text(info.eyebrow.uppercased())
                    .font(sizes.font(.caption, weight: .semibold))
                    .foregroundStyle(.inkSecond)
                    .lineLimit(1)

                Spacer(minLength: 4)

                Button(action: close) {
                    Image(systemName: "xmark")
                        .font(sizes.font(.caption, weight: .bold))
                        .foregroundStyle(.ink)
                        .frame(width: 30, height: 30)
                        .contentShape(Circle())
                }
                .buttonStyle(.plain)
                .glassEffect(.regular.interactive(), in: Circle())
                .accessibilityLabel("Close")
            }

            HStack(alignment: .center, spacing: 12) {
                info.lead
                VStack(alignment: .leading, spacing: 3) {
                    Text(info.title)
                        .font(sizes.font(.title3, weight: .bold))
                        .foregroundStyle(.ink)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                    if let subtitle = info.subtitle, !subtitle.isEmpty {
                        Text(subtitle)
                            .font(sizes.text.footnote)
                            .foregroundStyle(.inkSecond)
                            .multilineTextAlignment(.leading)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)

                info.trailing
            }
            .padding(.bottom, 12)
        }
        .padding(.top, presentation == .column ? sizes.columnTop : (presentation == .popup ? 14 : 0))
        .padding(.horizontal, 18)
    }

    private struct HeaderInfo {
        var eyebrow: String
        var title: String
        var subtitle: String?
        var lead: AnyView
        var trailing: AnyView
    }

    private var resolvedHeader: HeaderInfo {
        switch detail {
        case let .route(route):
            let page = app.page(route)
            switch (route, page) {
            case let (.task, .task(task)):
                let symbol = task.card.originKind.flatMap { $0 != .record && $0 != .summary ? $0.symbol : nil } ?? "checkmark.circle"
                let urgent = task.card.chips.pills.contains { $0.kind == .urgent }
                let tone: IslandTypeBadge.Tone = task.suggestion != nil ? .moss : (urgent ? .urgent : .neutral)
                let eyebrow = task.eyebrow.map { "Task · \($0)" } ?? (task.suggestion != nil ? "✨ Suggested task" : "Task")
                return HeaderInfo(
                    eyebrow: eyebrow,
                    title: task.title,
                    subtitle: task.line,
                    lead: AnyView(IslandTypeBadge(symbol: symbol, tone: tone, size: 36, sparkle: task.suggestion != nil)),
                    trailing: AnyView(
                        Group {
                            if let tick = task.tick { PaneButton(tick, small: true) }
                        }))

            case let (.meeting, .meeting(meeting)):
                let subtype = meeting.card.subtype
                let kindLabel = (subtype != nil && subtype != .team) ? subtype!.label : "Meeting"
                let eyebrow = meeting.eyebrow.isEmpty ? kindLabel : "\(kindLabel) · \(meeting.eyebrow)"
                let tone: IslandTypeBadge.Tone = meeting.card.overlap != nil ? .caution : .neutral
                var compactJoin = meeting.card.join
                compactJoin?.wide = false
                return HeaderInfo(
                    eyebrow: eyebrow,
                    title: meeting.title,
                    subtitle: meeting.card.meta,
                    lead: AnyView(IslandTypeBadge(symbol: subtype?.symbol ?? "calendar", tone: tone, size: 36)),
                    trailing: AnyView(
                        Group {
                            if let join = compactJoin {
                                PaneButton(join, small: true)
                            }
                        }))

            case let (.project, .project(project)):
                return HeaderInfo(
                    eyebrow: "Project",
                    title: project.name,
                    subtitle: nil,
                    lead: AnyView(TileView(tile: project.tile, size: .page)),
                    trailing: AnyView(EmptyView()))

            case let (.priorities, .priorities(priorities)):
                return HeaderInfo(
                    eyebrow: "Projects",
                    title: "Project priorities",
                    subtitle: priorities.entries.isEmpty ? "No flagged projects yet" : "\(priorities.entries.count) flagged",
                    lead: AnyView(IslandTypeBadge(symbol: "flag.fill", tone: .caution, size: 36)),
                    trailing: AnyView(EmptyView()))

            case let (.person, .person(person)):
                return HeaderInfo(
                    eyebrow: "Person",
                    title: person.name,
                    subtitle: person.sees,
                    lead: AnyView(BadgeView(badge: person.badge, size: .page)),
                    trailing: AnyView(EmptyView()))

            default:
                let meta = routeMeta(route)
                return HeaderInfo(
                    eyebrow: "Record",
                    title: meta.title,
                    subtitle: nil,
                    lead: AnyView(IslandTypeBadge(symbol: meta.symbol, tone: meta.tone, size: 36)),
                    trailing: AnyView(EmptyView()))
            }

        case let .approval(approval):
            switch approval {
            case let .toolCall(_, _, tool, callable, agentName, _, _, createdAt, _, _):
                let detailLine = [callable ?? tool, createdAt.formatted(date: .omitted, time: .shortened)]
                    .joined(separator: " · ")
                return HeaderInfo(
                    eyebrow: "Approval · \(agentName)",
                    title: approval.title,
                    subtitle: detailLine,
                    lead: AnyView(IslandTypeBadge(symbol: "hand.raised.fill", tone: .caution, size: 36, sparkle: true)),
                    trailing: AnyView(EmptyView()))
            case let .patch(_, _, targetPath, targetTitle, summary, _, _, _, _):
                return HeaderInfo(
                    eyebrow: "✨ Suggested change",
                    title: targetTitle,
                    subtitle: summary,
                    lead: AnyView(IslandTypeBadge(symbol: approvalTargetSymbol(targetPath), tone: .moss, size: 36, sparkle: true)),
                    trailing: AnyView(EmptyView()))
            }

        case let .session(rawSession):
            let session = liveSession(rawSession)
            let eyebrow =
                switch session.state {
                case .failed: "Agent session · Failed"
                case .waiting: "Agent session · Waiting"
                case .running: "Agent session · Running"
                case .finished: "Agent session · Finished"
                }
            let symbol = session.state == .failed ? "exclamationmark.triangle.fill" : "terminal.fill"
            let tone: IslandTypeBadge.Tone = session.state == .failed ? .urgent : (session.state == .waiting ? .caution : .neutral)
            let subtitle = [session.project, session.tool, session.host].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
            return HeaderInfo(
                eyebrow: eyebrow,
                title: session.name,
                subtitle: subtitle.isEmpty ? nil : subtitle,
                lead: AnyView(IslandTypeBadge(symbol: symbol, tone: tone, size: 36)),
                trailing: AnyView(
                    Group {
                        if !session.putAway {
                            PaneButton(
                                ButtonPresentation(
                                    "Mark session done",
                                    glyph: .done,
                                    iconOnly: true,
                                    role: .quiet,
                                    command: .settleSession(id: session.id),
                                    said: "Mark \(session.name) done"
                                ),
                                small: true,
                                instead: {
                                    pane.send(.settleSession(id: session.id))
                                    close()
                                }
                            )
                        }
                    }))

        case let .update(raw):
            let entry = liveUpdate(raw)
            let item = entry.item
            let projectShort = entry.projectID == TodayKinds.unfiled ? nil : entry.projectName.map(IslandProjectOption.short)
            let eyebrow = [projectShort, item.recordKind.label].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
            let cleanSource = IslandUpdateEntry.sourceDetail(kindLabel: item.recordKind.label, source: item.source)
            let timestamp = [item.day, item.time].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " ")
            let subtitle = [cleanSource, timestamp].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
            return HeaderInfo(
                eyebrow: eyebrow.isEmpty ? "Update" : eyebrow,
                title: item.text,
                subtitle: subtitle.isEmpty ? nil : subtitle,
                lead: AnyView(IslandTypeBadge(symbol: item.recordKind.symbol, tone: updateBadgeTone(entry), size: 36)),
                trailing: AnyView(EmptyView()))

        case let .run(rawRun):
            let run = liveRun(rawRun)
            let symbol: String
            let tone: IslandTypeBadge.Tone
            if run.stoppedByOwner == true {
                symbol = "stop.circle"
                tone = .neutral
            } else if run.state == .failed {
                symbol = "exclamationmark.triangle.fill"
                tone = .urgent
            } else {
                symbol = "sparkles"
                tone = .moss
            }
            let subtitle = [run.agentName, run.actionTitle, run.statusLabel]
                .filter { !$0.isEmpty }
                .joined(separator: " · ")
            return HeaderInfo(
                eyebrow: "Agent run",
                title: run.title.isEmpty ? run.actionTitle : run.title,
                subtitle: subtitle.isEmpty ? nil : subtitle,
                lead: AnyView(IslandTypeBadge(symbol: symbol, tone: tone, size: 36)),
                trailing: AnyView(EmptyView()))

        case .mossSettings:
            return HeaderInfo(
                eyebrow: "Moss",
                title: "Configure Moss",
                subtitle: "Instructions, attention rules, and memory",
                lead: AnyView(IslandTypeBadge(symbol: "slider.horizontal.3", tone: .moss, size: 36, sparkle: true)),
                trailing: AnyView(EmptyView()))
        }
    }

    private func approvalTargetSymbol(_ targetPath: String) -> String {
        guard let reference = RecordReference(path: targetPath) else { return "doc" }
        switch reference.kind {
        case TodayKinds.task:
            if case let .task(task) = app.page(.task(reference.recordID)),
                let kind = task.card.originKind,
                kind != .record && kind != .summary
            {
                return kind.symbol
            }
            return "checkmark.circle"
        case TodayKinds.list:
            return "folder.fill"
        default:
            return "doc"
        }
    }

    private func routeMeta(_ route: TodayRoute) -> (symbol: String, tone: IslandTypeBadge.Tone, title: String) {
        switch route {
        case .task: ("checkmark.circle", .neutral, "Task")
        case .meeting: ("calendar", .neutral, "Meeting")
        case .project: ("folder", .neutral, "Project")
        case .projects: ("folder.badge.gearshape", .neutral, "Projects")
        case .person: ("person.crop.circle", .neutral, "Person")
        case .plan: ("sun.horizon", .neutral, "Today's plan")
        case .suggested: ("wand.and.stars", .moss, "Suggested tasks")
        case .priorities: ("flag", .caution, "Priorities")
        case .notWithYou: ("clock.arrow.circlepath", .neutral, "Not with you")
        case .openTasks: ("checklist", .neutral, "Open tasks")
        case .updates: ("tray.full", .neutral, "Updates")
        }
    }

    // MARK: - Body Content

    @ViewBuilder private var content: some View {
        switch detail {
        case let .route(route):
            routeView(route)
        case let .approval(approval):
            measuredScroll { approvalDetail(approval) }
        case let .session(rawSession):
            measuredScroll { sessionDetail(liveSession(rawSession)) }
        case let .update(raw):
            measuredScroll { updateDetail(liveUpdate(raw)) }
        case let .run(rawRun):
            measuredScroll { runDetail(liveRun(rawRun)) }
        case .mossSettings:
            measuredScroll { IslandMossSettingsView(app: app) }
        }
    }

    @ViewBuilder private func routeView(_ route: TodayRoute) -> some View {
        let page = app.page(route)
        Group {
            switch (route, page) {
            case let (.task(id), .task(task)):
                measuredScroll {
                    taskDetail(task, runs: app.runs.filter { $0.subject == .task(id) })
                }
            case let (.meeting(id), .meeting(meeting)):
                measuredScroll {
                    meetingDetail(meeting, runs: app.runs.filter { $0.subject == .meeting(id) })
                }
            case let (.project(id), .project(project)):
                measuredScroll {
                    projectDetail(project, id: id)
                }
            case let (.priorities, .priorities(priorities)):
                measuredScroll {
                    prioritiesDetail(priorities)
                }
            case let (.person, .person(person)):
                measuredScroll {
                    PersonPageView(page: person, head: false, showMoss: false)
                }
            default:
                if presentation == .column {
                    PageView(page: page, back: nil) { EmptyView() }
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    PageView(page: page, back: nil) { EmptyView() }
                        .frame(height: min(maxBodyHeight, 520))
                }
            }
        }
        .environment(\.cardPlace, .page(route))
    }

    @ViewBuilder private func measuredScroll<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        if presentation == .column {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    content()
                }
                .padding(.horizontal, 18)
                .padding(.vertical, 16)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .id(detail.id)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    content()
                }
                .padding(.horizontal, 18)
                .padding(.vertical, 16)
                .frame(maxWidth: .infinity, alignment: .leading)
                .onGeometryChange(for: CGFloat.self) {
                    $0.size.height
                } action: { newHeight in
                    if abs((bodyHeight ?? -1) - newHeight) > 1 {
                        bodyHeight = newHeight
                    }
                }
            }
            .id(detail.id)
            .frame(height: resolvedBodyHeight)
        }
    }

    @ViewBuilder private func prioritiesDetail(_ priorities: PrioritiesPage) -> some View {
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        let activeTree =
            app.island.activeProjectTree.isEmpty
            ? app.island.projectTree.filter { $0.active && $0.id != TodayKinds.unfiled }
            : app.island.activeProjectTree

        VStack(alignment: .leading, spacing: 16) {
            Text(priorities.note)
                .font(sizes.text.footnote)
                .foregroundStyle(.inkSecond)
                .fixedSize(horizontal: false, vertical: true)

            if !priorities.suggested.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading(priorities.suggestedTitle ?? "Moss suggests adding")
                    VStack(alignment: .leading, spacing: 0) {
                        ForEach(Array(priorities.suggested.enumerated()), id: \.element.id) { index, entry in
                            if index > 0 {
                                Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5).padding(.leading, 44)
                            }
                            IslandPriorityRow(entry: entry)
                        }
                    }
                    .background(
                        TodayLook.mossFill.color.opacity(scheme == .dark ? 0.55 : 0.45),
                        in: shape
                    )
                    .clipShape(shape)
                    .overlay(shape.strokeBorder(TodayLook.moss.color.opacity(0.28), lineWidth: 0.5))
                }
            }

            VStack(alignment: .leading, spacing: 8) {
                sectionHeading("Flagged projects")
                VStack(alignment: .leading, spacing: 0) {
                    if priorities.entries.isEmpty {
                        Text("No flagged projects yet.")
                            .font(sizes.text.footnote)
                            .foregroundStyle(.inkSecond)
                            .padding(12)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    } else {
                        ForEach(Array(priorities.entries.enumerated()), id: \.element.id) { index, entry in
                            if index > 0 {
                                Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5).padding(.leading, 44)
                            }
                            IslandPriorityRow(entry: entry)
                        }
                    }
                }
                .background(
                    TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.72 : 0.75),
                    in: shape
                )
                .clipShape(shape)
                .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
            }

            VStack(alignment: .leading, spacing: 8) {
                sectionHeading(priorities.addTitle)
                VStack(alignment: .leading, spacing: 0) {
                    if activeTree.isEmpty {
                        Text(priorities.addEmpty ?? "No projects yet.")
                            .font(sizes.text.footnote)
                            .foregroundStyle(.inkSecond)
                            .padding(6)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    } else {
                        IslandProjectTreeList(
                            projectTree: activeTree,
                            checkState: { option, _ in option.flag != nil ? .on : .off },
                            onToggle: { option, _ in
                                withAnimation(.snappy) {
                                    pane.send(.togglePriority(project: option.id))
                                }
                            },
                            maxScrollHeight: nil,
                            emptyText: priorities.addEmpty ?? "No projects yet."
                        )
                    }
                }
                .padding(10)
                .background(
                    TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.72 : 0.75),
                    in: shape
                )
                .clipShape(shape)
                .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
            }
        }
    }

    // MARK: - Meeting Detail (1. Info, 2. Related records, 3. Actions)

    private func meetingDetail(_ page: MeetingPage, runs: [AgentRunPresentation]) -> some View {
        let card = page.card
        let relatedRows = meetingRelatedRows(card)
        let heldRows = (card.held?.tasks ?? []).compactMap(taskRowToDetailRow)
        let nonChatActions = nonChatActions(card.actions)
        let overlaps = timelineOverlaps(for: page.id)

        return VStack(alignment: .leading, spacing: 16) {
            // 1. Top-level record info + ✨ Moss summary
            if !card.chips.isEmpty || (!card.attendeeNames.isEmpty && card.chips.people.isEmpty) || card.overlap != nil
                || card.purpose != nil || !card.raise.isEmpty
            {
                VStack(alignment: .leading, spacing: 12) {
                    ChipsView(chips: card.chips)
                    if !card.attendeeNames.isEmpty && card.attendeeNames.count > card.chips.people.count {
                        Label(card.attendeeNames.joined(separator: ", "), systemImage: "person.2")
                            .font(sizes.text.footnote)
                            .foregroundStyle(.inkSecond)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    if let overlap = card.overlap {
                        overlapSection(overlap, overlapsWith: overlaps)
                    }
                    if card.purpose != nil || !card.raise.isEmpty {
                        agentCallout(title: "✨ Moss summary") {
                            VStack(alignment: .leading, spacing: 10) {
                                if let purpose = card.purpose {
                                    Text(purpose)
                                        .font(sizes.text.body)
                                        .foregroundStyle(.ink)
                                        .fixedSize(horizontal: false, vertical: true)
                                }
                                if !card.raise.isEmpty {
                                    VStack(alignment: .leading, spacing: 6) {
                                        Text("✨ Suggested talking points")
                                            .font(sizes.font(.caption, weight: .semibold))
                                            .foregroundStyle(.mossWords)
                                        ForEach(Array(card.raise.enumerated()), id: \.offset) { _, point in
                                            let id = "raise:page:\(page.id):\(point)"
                                            Button {
                                                state.tick(id)
                                            } label: {
                                                HStack(alignment: .top, spacing: sizes.gap) {
                                                    OptionMark(mark: .square, selected: state.ticked.contains(id))
                                                    Text(point)
                                                        .font(sizes.text.body)
                                                        .foregroundStyle(state.ticked.contains(id) ? AnyShapeStyle(.inkSecond) : AnyShapeStyle(.ink))
                                                        .multilineTextAlignment(.leading)
                                                        .fixedSize(horizontal: false, vertical: true)
                                                    Spacer(minLength: 0)
                                                }
                                                .frame(minHeight: 32, alignment: .center)
                                                .contentShape(Rectangle())
                                            }
                                            .buttonStyle(.plain)
                                            .accessibilityAddTraits(state.ticked.contains(id) ? .isSelected : [])
                                        }
                                    }
                                }
                                if let checked = card.checked {
                                    Text("✨ \(checked)")
                                        .font(sizes.font(.caption))
                                        .foregroundStyle(.inkSecond)
                                }
                            }
                        }
                    }
                }
            }

            // 2. Related records
            if !relatedRows.isEmpty || !heldRows.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Related records")
                    if !relatedRows.isEmpty {
                        detailRecordList(relatedRows)
                    }
                    if let held = card.held, !heldRows.isEmpty {
                        DisclosureGroup("\(held.line) (\(heldRows.count))") {
                            VStack(alignment: .leading, spacing: 8) {
                                detailRecordList(heldRows)
                                if let more = held.more {
                                    Text("✨ \(more)")
                                        .font(sizes.font(.caption))
                                        .foregroundStyle(.inkSecond)
                                }
                            }
                            .padding(.top, 6)
                        }
                        .font(sizes.text.footnote.weight(.medium))
                        .foregroundStyle(.inkSecond)
                    }
                }
            }

            if !runs.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("✨ Agent activity")
                    InlineAgentRunsView(runs: runs)
                }
            }

            // 3. Actions
            if !nonChatActions.isEmpty || !card.links.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Actions")
                    RecordActionBar(actions: nonChatActions, links: card.links)
                }
            }
        }
    }

    private func timelineOverlaps(for meetingID: String) -> [String] {
        for item in app.island.now.timeline {
            if case let .meeting(row) = item, row.id == meetingID {
                return row.overlapsWith
            }
        }
        return []
    }

    private func overlapSection(_ overlap: OverlapCard, overlapsWith: [String]) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Label(
                overlapsWith.isEmpty ? overlap.text : "Overlaps with " + overlapsWith.joined(separator: ", "),
                systemImage: "rectangle.on.rectangle"
            )
            .font(sizes.text.footnote.weight(.medium))
            .foregroundStyle(.cautionWords)
            .fixedSize(horizontal: false, vertical: true)
            if !overlap.options.rows.isEmpty {
                DisclosureGroup("Attendance options", isExpanded: $showsOverlapOptions) {
                    OverlapCardView(card: overlap, titled: false)
                        .padding(.top, 6)
                }
                .font(sizes.text.footnote)
                .foregroundStyle(.inkSecond)
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.cautionFill.opacity(0.45), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .strokeBorder(TodayLook.cautionWords.color.opacity(0.22), lineWidth: 0.5))
    }

    // MARK: - Task Detail (1. Info, 2. Related records, 3. Actions)

    private func taskDetail(_ page: TaskPage, runs: [AgentRunPresentation]) -> some View {
        let card = page.card
        let scope = "page:" + page.id
        let flagDoor = "door:\(scope):flag"
        let linkRows = taskRelatedRows(taskID: page.id, card: card, suggestion: page.suggestion)
        let nonChatActions = nonChatActions(card.actions)
        let inlineDoors = card.doors.filter { $0.id != "project" }
        let hasInlineControls = !inlineDoors.isEmpty || card.holding?.door != nil || card.brief?.first == false
        let projectChip = page.suggestion?.chips.project ?? card.chips.project
        let assignedProjectID: String? = (projectChip?.suggested == false) ? projectChip?.id : nil

        return VStack(alignment: .leading, spacing: 16) {
            // 1. Top-level record info
            VStack(alignment: .leading, spacing: 12) {
                if let within = page.within {
                    WithinLink(button: within)
                }
                if let closure = card.closure {
                    closureCallout(closure)
                }
                detailProjectRow(
                    itemTitle: page.title,
                    linkedProject: projectChip,
                    selectedID: assignedProjectID
                ) { projectID in
                    pane.send(.setProject(task: page.id, project: projectID))
                }
                if let suggestion = page.suggestion {
                    suggestionBody(suggestion)
                } else {
                    ChipsView(chips: card.chips)
                    if let opened = card.opened { OpenedMarkView(mark: opened) }
                    if let line = card.holding?.line { HoldingLineView(line: line, give: card.holding?.give) }
                    if let deferred = card.deferred {
                        Text(deferred)
                            .font(sizes.text.second.weight(.medium))
                            .foregroundStyle(.cautionWords)
                    }
                    if let details = card.details {
                        DetailsText(details)
                    }
                    if let left = card.left {
                        VStack(alignment: .leading, spacing: 3) {
                            SectionLabel(left.heading)
                            Text(left.text)
                                .font(sizes.text.body)
                                .foregroundStyle(.ink)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                    if let why = card.why {
                        agentCallout(title: "✨ Why this matters") {
                            Text(why)
                                .font(sizes.text.body)
                                .foregroundStyle(.ink)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                    if let marked = card.marked {
                        MarkedBlockView(block: marked, title: card.markedTitle)
                    }
                    if let reply = card.reply {
                        ReplyCardView(card: reply)
                    }
                    if let brief = card.brief, brief.first {
                        agentCallout(title: "✨ \(brief.label)") {
                            SessionBriefView(brief: brief, labelled: false)
                        }
                    }
                    if hasInlineControls {
                        VStack(spacing: 0) {
                            ForEach(inlineDoors) { door in
                                DoorView(door: door, open: state.open("door:\(scope):\(door.id)"))
                            }
                            if let door = card.holding?.door {
                                FilterDoor(door: door, id: "door:\(scope):\(door.id)")
                            }
                            if let brief = card.brief, !brief.first {
                                SessionBriefDoor(brief: brief, id: "door:\(scope):brief")
                            }
                        }
                        .padding(.horizontal, 12)
                        .background(
                            TodayLook.fillQuiet.color.opacity(0.65),
                            in: RoundedRectangle(cornerRadius: 14, style: .continuous)
                        )
                        .overlay(
                            RoundedRectangle(cornerRadius: 14, style: .continuous)
                                .strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
                    }
                    if let said = card.said {
                        SavedLine(said)
                    }
                }
            }

            // 2. Related records (steps + origin/source links + evidence)
            if card.steps != nil || card.addStep != nil || !linkRows.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Related records")
                    if card.steps != nil || card.addStep != nil {
                        VStack(alignment: .leading, spacing: 10) {
                            if let steps = card.steps {
                                StepsView(steps: steps, label: card.stepsLabel)
                            }
                            if let field = card.addStep {
                                if card.steps == nil { SectionLabel(card.stepsLabel) }
                                StepFieldView(field: field)
                            }
                        }
                        .padding(12)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(
                            TodayLook.fillQuiet.color.opacity(0.65),
                            in: RoundedRectangle(cornerRadius: 14, style: .continuous)
                        )
                        .overlay(
                            RoundedRectangle(cornerRadius: 14, style: .continuous)
                                .strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
                    }
                    if !linkRows.isEmpty {
                        detailRecordList(linkRows)
                    }
                }
            }

            if !runs.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("✨ Agent activity")
                    InlineAgentRunsView(runs: runs)
                }
            }

            // 3. Actions
            if !nonChatActions.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Actions")
                    RecordActionBar(actions: nonChatActions)
                }
            }
        }
        .onChange(of: state.isOpen(flagDoor)) { _, open in
            if !open { pane.send(.settleFlags) }
        }
        .onDisappear {
            if state.isOpen(flagDoor) { pane.send(.settleFlags) }
        }
    }

    private func closureCallout(_ closure: TaskClosureProposal) -> some View {
        agentCallout(title: "✨ Moss suggests closing this task") {
            VStack(alignment: .leading, spacing: 8) {
                if let reason = closure.reason, !reason.isEmpty {
                    RecordMarkdownText(reason)
                        .font(sizes.text.body)
                        .foregroundStyle(.ink)
                }
                WrapLayout(spacing: 8) {
                    PaneButton(closure.accept, small: true)
                    PaneButton(closure.reject, small: true)
                }
            }
        }
    }

    private func suggestionBody(_ suggestion: SuggestedItem) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            if !suggestion.origin.isEmpty {
                Text(suggestion.links.isEmpty ? "✨ \(suggestion.origin)" : suggestion.origin)
                    .font(sizes.text.footnote)
                    .foregroundStyle(.inkSecond)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if let quote = suggestion.quote {
                QuoteText(quote, whole: true)
            }
            SuggestedProofView(item: suggestion)
            if let told = suggestion.told {
                ChipsView(chips: suggestion.chips)
                SuggestedToldView(told: told)
            } else {
                agentCallout(title: "✨ Moss suggestion") {
                    VStack(alignment: .leading, spacing: 10) {
                        SuggestedStartView(item: suggestion)
                        SuggestedAnswersView(item: suggestion)
                    }
                }
            }
        }
    }

    // MARK: - Approval Detail (1. Info, 2. Related records, 3. Actions)

    private func approvalDetail(_ approval: ApprovalPresentation) -> some View {
        let related = approvalRelatedRows(approval)
        return VStack(alignment: .leading, spacing: 16) {
            // 1. Top-level record info
            VStack(alignment: .leading, spacing: 10) {
                switch approval {
                case let .toolCall(id, _, tool, callable, agentName, arguments, writes, createdAt, _, _):
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Text(agentName).font(sizes.text.bodyStrong).foregroundStyle(.ink)
                        Spacer(minLength: 0)
                        Text(createdAt, style: .relative).font(sizes.text.footnote).foregroundStyle(.inkSecond)
                    }
                    Text(tool)
                        .font(sizes.font(.callout, weight: .bold).monospaced())
                        .foregroundStyle(.ink)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 5)
                        .background(TodayLook.fillQuiet.color, in: RoundedRectangle(cornerRadius: 8))
                    if let callable, !callable.isEmpty, callable != tool {
                        Text(callable).font(sizes.text.footnote).foregroundStyle(.inkSecond).textSelection(.enabled)
                    }
                    if let arguments, !arguments.isEmpty {
                        Text(arguments)
                            .font(sizes.font(.caption).monospaced())
                            .foregroundStyle(.ink)
                            .fixedSize(horizontal: false, vertical: true)
                            .textSelection(.enabled)
                            .padding(10)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(TodayLook.fillQuiet.color, in: RoundedRectangle(cornerRadius: 10))
                    }
                    if !writes.isEmpty {
                        WrapLayout(spacing: sizes.betweenChips) {
                            ForEach(Array(writes.enumerated()), id: \.offset) { _, write in
                                PillView(Pill(.caution, write))
                            }
                        }
                    }
                    Text("\(TodayKinds.approval)/\(id)")
                        .font(sizes.font(.caption).monospaced())
                        .foregroundStyle(.inkQuiet)
                        .textSelection(.enabled)

                case let .patch(_, _, targetPath, _, summary, rationale, _, _, _):
                    PillView(Pill(.suggested, summary))
                    if let rationale, !rationale.isEmpty {
                        agentCallout(title: "✨ Moss rationale") {
                            RecordMarkdownText(rationale)
                                .font(sizes.text.body)
                                .foregroundStyle(.ink)
                        }
                    }
                    Text(targetPath)
                        .font(sizes.font(.caption).monospaced())
                        .foregroundStyle(.inkQuiet)
                        .textSelection(.enabled)
                }
            }

            // 2. Related records
            if !related.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Related records")
                    detailRecordList(related)
                }
            }

            // 3. Actions
            VStack(alignment: .leading, spacing: 8) {
                sectionHeading("Actions")
                HStack(spacing: 10) {
                    decideButton(approval.yes, primary: true)
                    decideButton(approval.no, primary: false)
                }
            }
        }
    }

    private func decideButton(_ button: ButtonPresentation, primary: Bool) -> some View {
        Button(button.title) {
            pane.perform(button)
            close()
        }
        .buttonStyle(.today(primary ? .primary : .secondary))
        .disabled(!button.enabled)
    }

    // MARK: - Session Detail (1. Info, 2. Related records, 3. Actions)

    private func liveSession(_ session: AgentSession) -> AgentSession {
        app.island.sessions.first { $0.id == session.id }
            ?? app.island.moss.sessions.first { $0.id == session.id }
            ?? app.island.now.sessions.first { $0.id == session.id }
            ?? app.island.now.runningSessions.first { $0.id == session.id }
            ?? session
    }

    private func sessionDetail(_ session: AgentSession) -> some View {
        let linkedProject = app.island.sessionProjects[session.id]
        let heldTasks = app.island.sessionTasks[session.id] ?? []
        let related = sessionRelatedRows(session, linkedProject: linkedProject, heldTasks: heldTasks)
        let showsRawRepo: String? = {
            guard let repo = session.project?.trimmingCharacters(in: .whitespacesAndNewlines), !repo.isEmpty else { return nil }
            if let linkedProject {
                let full = linkedProject.name.lowercased()
                let short = IslandProjectOption.short(linkedProject.name).lowercased()
                let lower = repo.lowercased()
                if lower == full || lower == short { return nil }
            }
            return repo
        }()
        return VStack(alignment: .leading, spacing: 16) {
            // 1. Top-level record info
            VStack(alignment: .leading, spacing: 12) {
                WrapLayout(spacing: sizes.betweenChips) {
                    PillView(sessionPill(session))
                    if let showsRawRepo { PillView(Pill(.neutral, showsRawRepo), symbol: "folder") }
                    if let tool = session.tool { PillView(Pill(.neutral, tool), symbol: "cpu") }
                    if let host = session.host { PillView(Pill(.neutral, host), symbol: "desktopcomputer") }
                }

                detailProjectRow(
                    itemTitle: session.name,
                    linkedProject: linkedProject,
                    selectedID: session.list,
                    enabled: app.island.canSetSessionProject,
                    disabledNote: app.island.canSetSessionProject
                        ? nil
                        : "Waiting for server upgrade (today v10) before session projects can be saved."
                ) { projectID in
                    pane.send(.setSessionProject(session: session.id, project: projectID))
                }

                if let question = session.question, !question.isEmpty {
                    agentCallout(title: "✨ Waiting for your answer") {
                        Text(question)
                            .font(sizes.text.body)
                            .foregroundStyle(.ink)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }

                if let last = session.lastLine, !last.isEmpty, last != session.question {
                    agentCallout(title: "✨ Latest agent output") {
                        Text(last)
                            .font(sizes.text.body)
                            .foregroundStyle(.inkSecond)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }

                Text(session.path)
                    .font(sizes.font(.caption).monospaced())
                    .foregroundStyle(.inkQuiet)
                    .textSelection(.enabled)
            }

            // 2. Related records
            if !related.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Related records")
                    detailRecordList(related)
                }
            }

            // 3. Actions
            if session.url != nil || !session.putAway {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Actions")
                    WrapLayout(spacing: 10) {
                        if let url = session.url {
                            Button {
                                pane.openURL(url)
                            } label: {
                                Label("Open in T3", systemImage: "arrow.up.right")
                            }
                            .buttonStyle(.today(.primary))
                        }
                        if !session.putAway {
                            Button("Mark done") {
                                pane.send(.settleSession(id: session.id))
                                close()
                            }
                            .buttonStyle(.today(session.url == nil ? .primary : .secondary))
                        }
                    }
                }
            }
        }
    }

    private func detailProjectRow(
        itemTitle: String,
        linkedProject: ProjectChip?,
        selectedID: String?,
        enabled: Bool = true,
        disabledNote: String? = nil,
        onSelect: @escaping (String?) -> Void
    ) -> some View {
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        let projectTree = app.island.assignableProjectTree
        let disabled = !enabled || projectTree.isEmpty
        let actionTitle = selectedID == nil ? "Assign project" : "Change project"
        let currentTitle = linkedProject.map { ($0.suggested ? "✨ " : "") + IslandProjectOption.short($0.name) } ?? "No project"

        return VStack(alignment: .leading, spacing: 6) {
            Button {
                (envNav ?? IslandNav.shared).presentProjectPicker(
                    IslandProjectPickerRequest(
                        title: actionTitle,
                        itemTitle: itemTitle,
                        projectTree: projectTree,
                        selectedID: selectedID,
                        select: onSelect
                    )
                )
            } label: {
                HStack(spacing: 10) {
                    if let linkedProject {
                        TileView(tile: linkedProject.tile, size: .chip)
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
                        Text(currentTitle)
                            .font(sizes.text.footnote.weight(.semibold))
                            .foregroundStyle(linkedProject == nil ? .inkSecond : .ink)
                            .lineLimit(1)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)

                    Text(actionTitle)
                        .font(sizes.font(.caption, weight: .semibold))
                        .foregroundStyle(.ink)
                        .fixedSize()
                        .padding(.horizontal, 10)
                        .padding(.vertical, 6)
                        .background(
                            TodayLook.card.color.opacity(scheme == .dark ? 0.60 : 0.90),
                            in: Capsule()
                        )
                        .overlay(Capsule().strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 10)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(TodayLook.fillQuiet.color.opacity(0.65), in: shape)
                .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
                .contentShape(shape)
            }
            .buttonStyle(.plain)
            .disabled(disabled)
            .opacity(disabled ? 0.55 : 1)

            if let disabledNote, !disabledNote.isEmpty {
                Text(disabledNote)
                    .font(sizes.font(.caption))
                    .foregroundStyle(.inkSecond)
                    .padding(.horizontal, 4)
            }
        }
    }

    private func sessionPill(_ session: AgentSession) -> Pill {
        switch session.state {
        case .waiting: Pill(.caution, "Waiting for you")
        case .failed: Pill(.urgent, "Failed")
        case .running: Pill(.neutral, "Running")
        case .finished: Pill(.neutral, "Finished")
        }
    }

    // MARK: - Pinned "✨ Chat with Moss" Footer

    private var footer: some View {
        let door = resolvedChatDoor
        let canChat = (door != nil && pane.chat != nil) || islandAskMoss != nil
        return HStack {
            Button {
                if let door, let chat = pane.chat {
                    chat(door, nil)
                } else if let islandAskMoss {
                    islandAskMoss()
                }
            } label: {
                HStack(spacing: 8) {
                    Text("✨")
                        .font(sizes.text.body)
                    Text("Chat with Moss")
                        .font(sizes.text.button)
                        .foregroundStyle(.mossWords)
                    Spacer(minLength: 4)
                    Image(systemName: "bubble.left.fill")
                        .font(sizes.font(.footnote, weight: .semibold))
                        .foregroundStyle(.mossWords)
                }
                .padding(.horizontal, 16)
                .frame(maxWidth: .infinity, minHeight: 40)
                .background(
                    TodayLook.mossFill.color.opacity(scheme == .dark ? 0.85 : 0.72),
                    in: Capsule()
                )
                .overlay(Capsule().strokeBorder(TodayLook.moss.color.opacity(0.32), lineWidth: 0.5))
                .contentShape(Capsule())
            }
            .buttonStyle(.plain)
            .disabled(!canChat)
            .opacity(canChat ? 1 : 0.45)
        }
        .padding(.horizontal, 18)
        .padding(.top, 10)
        #if os(macOS)
        .padding(.bottom, 12)
        #else
        .padding(.bottom, presentation == .column ? 12 : 18)
        #endif
    }

    private var resolvedChatDoor: ChatDoor? {
        switch detail {
        case let .route(route):
            let page = app.page(route)
            switch (route, page) {
            case let (.meeting(id), .meeting(meeting)):
                if let door = meeting.card.moss?.chat { return door }
                for action in meeting.card.actions {
                    if case let .askMoss(door) = action.kind { return door }
                }
                return ChatDoor(
                    scope: "meeting:\(id)",
                    agent: TodayKinds.assistant,
                    name: meeting.title,
                    sends: true,
                    lead: "Meeting: \(meeting.title) (\(meeting.eyebrow))")
            case let (.task(id), .task(task)):
                if let door = task.card.moss?.chat { return door }
                for action in task.card.actions {
                    if case let .askMoss(door) = action.kind { return door }
                }
                return ChatDoor(
                    scope: "task:\(id)",
                    agent: TodayKinds.assistant,
                    name: task.title,
                    sends: true,
                    about: ["\(TodayKinds.task)/\(id)"])
            case let (.project(id), .project(project)):
                return project.moss?.chat
                    ?? ChatDoor(
                        scope: "project:\(id)",
                        agent: TodayKinds.assistant,
                        name: project.name,
                        sends: true,
                        about: ["\(TodayKinds.list)/\(id)"])
            case let (.person(id), .person(person)):
                return person.moss?.chat
                    ?? ChatDoor(
                        scope: "person:\(id)",
                        agent: TodayKinds.assistant,
                        name: person.name,
                        sends: true,
                        about: ["\(TodayKinds.contact)/\(id)"])
            default:
                return app.pane.composer.chat
            }
        case let .session(rawSession):
            let session = liveSession(rawSession)
            return ChatDoor(
                scope: "session:\(session.id)",
                agent: TodayKinds.assistant,
                name: session.name,
                sends: true,
                about: [session.path])
        case let .approval(approval):
            let about: [String] =
                switch approval {
                case let .toolCall(id, _, _, _, _, _, _, _, _, _): ["\(TodayKinds.approval)/\(id)"]
                case let .patch(_, _, targetPath, _, _, _, _, _, _): [targetPath]
                }
            return ChatDoor(
                scope: approval.id,
                agent: TodayKinds.assistant,
                name: approval.title,
                sends: true,
                about: about)
        case let .update(raw):
            let entry = liveUpdate(raw)
            for action in entry.item.actions {
                if case let .askMoss(door) = action.kind { return door }
            }
            return ChatDoor(
                scope: "update:\(entry.id)",
                agent: TodayKinds.assistant,
                name: entry.item.text,
                sends: true,
                about: entry.item.recordPath.map { [$0] } ?? [])
        case let .run(rawRun):
            return liveRun(rawRun).chat
        case .mossSettings:
            return nil
        }
    }

    // MARK: - Helpers & Provenance Building Blocks

    private func nonChatActions(_ actions: [RecordAction]) -> [RecordAction] {
        actions.filter {
            if case .askMoss = $0.kind { return false }
            return true
        }
    }

    private func sectionHeading(_ title: String) -> some View {
        Text(title.uppercased())
            .font(sizes.font(.caption, weight: .semibold))
            .foregroundStyle(.inkSecond)
            .padding(.horizontal, 2)
    }

    private func agentCallout<Content: View>(title: String, @ViewBuilder content: () -> Content) -> some View {
        let labeledTitle = title.hasPrefix("✨") ? title : "✨ " + title
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        return VStack(alignment: .leading, spacing: 8) {
            Text(labeledTitle)
                .font(sizes.font(.caption, weight: .semibold))
                .foregroundStyle(.mossWords)
            content()
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(TodayLook.mossFill.color.opacity(scheme == .dark ? 0.60 : 0.55), in: shape)
        .overlay(shape.strokeBorder(TodayLook.moss.color.opacity(0.28), lineWidth: 0.5))
    }

    // MARK: - Unified Related Record List

    private struct DetailRecordRow: Identifiable {
        var id: String
        var symbol: String
        var tone: IslandTypeBadge.Tone = .neutral
        var title: String
        var typeLabel: String
        var subtitle: String?
        var quote: String?
        var agentNote: String?
        var isInferred = false
        var detail: IslandDetail? = nil
        var route: TodayRoute?
        var url: String?
        var extraLinks: [SourceLink] = []
        var tick: ButtonPresentation?
        var remove: ButtonPresentation?
    }

    private func detailRecordList(_ rows: [DetailRecordRow]) -> some View {
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        return VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(rows.enumerated()), id: \.element.id) { index, item in
                if index > 0 {
                    Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5).padding(.leading, 48)
                }
                detailRecordRow(item)
            }
        }
        .background(TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.72 : 0.75), in: shape)
        .clipShape(shape)
        .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
    }

    private func detailRecordRow(_ item: DetailRecordRow) -> some View {
        let canTap = item.detail != nil || item.route != nil || item.url != nil
        let unlinkedSparkle = !canTap && !item.isInferred
        let removeEntries = [item.remove].compactMap { $0 }

        return VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .top, spacing: 10) {
                Button {
                    if let detail = item.detail {
                        (envNav ?? IslandNav.shared).pushDetail(detail)
                    } else if let route = item.route {
                        pane.open(route)
                    } else if let url = item.url {
                        pane.openURL(url)
                    }
                } label: {
                    HStack(alignment: .top, spacing: 10) {
                        IslandTypeBadge(symbol: item.symbol, tone: item.tone, size: 28)
                        VStack(alignment: .leading, spacing: 3) {
                            HStack(spacing: 6) {
                                Text(unlinkedSparkle ? "✨ \(item.typeLabel)" : item.typeLabel)
                                    .font(sizes.font(.caption2, weight: .semibold))
                                    .foregroundStyle(unlinkedSparkle ? .mossWords : .inkSecond)
                                if item.isInferred {
                                    Text("✨ Inferred")
                                        .font(sizes.font(.caption2, weight: .semibold))
                                        .foregroundStyle(.mossWords)
                                }
                                if let subtitle = item.subtitle, !subtitle.isEmpty {
                                    Text("· \(subtitle)")
                                        .font(sizes.font(.caption2))
                                        .foregroundStyle(.inkSecond)
                                        .lineLimit(1)
                                }
                            }

                            Text(item.title)
                                .font(sizes.text.footnote.weight(.semibold))
                                .foregroundStyle(.ink)
                                .multilineTextAlignment(.leading)
                                .fixedSize(horizontal: false, vertical: true)

                            if let quote = item.quote, !quote.isEmpty {
                                QuotationView(quote)
                                    .padding(.top, 2)
                            }

                            if let agentNote = item.agentNote, !agentNote.isEmpty {
                                Text(agentNote.hasPrefix("✨") ? agentNote : "✨ \(agentNote)")
                                    .font(sizes.font(.caption))
                                    .foregroundStyle(.mossWords)
                                    .multilineTextAlignment(.leading)
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)

                        if item.detail != nil || item.route != nil {
                            Image(systemName: "chevron.right")
                                .font(sizes.font(.caption, weight: .semibold))
                                .foregroundStyle(.inkQuiet)
                                .padding(.top, 6)
                        } else if item.url != nil {
                            Image(systemName: Symbol.leaves.systemName)
                                .font(sizes.font(.caption, weight: .semibold))
                                .foregroundStyle(.inkQuiet)
                                .padding(.top, 6)
                        }
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(!canTap)

                if let tick = item.tick {
                    PaneButton(tick, small: true)
                }
            }

            if !item.extraLinks.isEmpty {
                WrapLayout(spacing: 6) {
                    ForEach(item.extraLinks) { SourceLinkButton(link: $0) }
                }
                .padding(.leading, 38)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
        .rowMenu(removeEntries)
    }

    // MARK: - Record Row Converters

    private func meetingRelatedRows(_ card: MeetingCard) -> [DetailRecordRow] {
        var rows: [DetailRecordRow] = []
        var seenRoutes = Set<TodayRoute>()
        var seenURLs = Set<String>()

        for link in card.related {
            let route = link.page?.opens
            let primaryURL = route == nil ? link.links.first?.url : nil
            let extraLinks = route != nil ? link.links : Array(link.links.dropFirst())
            if let route { seenRoutes.insert(route) }
            if let primaryURL { seenURLs.insert(primaryURL) }
            for extra in extraLinks { seenURLs.insert(extra.url) }

            let kind = route != nil ? RecordKind.task : RecordKind.classify(source: link.pill.word, links: link.links, text: link.title)
            let subtitleParts = [link.date, link.pill.word].compactMap { $0 }.filter { !$0.isEmpty }
            rows.append(
                DetailRecordRow(
                    id: "rel:" + link.id,
                    symbol: kind.symbol,
                    tone: link.inferred != nil ? .moss : .neutral,
                    title: link.title ?? link.links.first?.title ?? link.pill.word,
                    typeLabel: kind.label,
                    subtitle: subtitleParts.isEmpty ? nil : subtitleParts.joined(separator: " · "),
                    quote: link.quote,
                    agentNote: link.why,
                    isInferred: link.inferred != nil,
                    route: route,
                    url: primaryURL,
                    extraLinks: extraLinks,
                    remove: link.remove))
        }

        for task in card.between {
            if let route = task.opens, !seenRoutes.insert(route).inserted { continue }
            let subtitle = [card.betweenTitle, task.line].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
            rows.append(
                DetailRecordRow(
                    id: "between:" + task.id,
                    symbol: RecordKind.task.symbol,
                    tone: task.pill?.kind == .urgent ? .urgent : .neutral,
                    title: task.title,
                    typeLabel: "Task",
                    subtitle: subtitle.isEmpty ? nil : subtitle,
                    route: task.opens,
                    tick: task.tick))
        }

        for item in card.liveRelated {
            if let route = item.opens, !seenRoutes.insert(route).inserted { continue }
            if let url = item.url, !seenURLs.insert(url).inserted { continue }
            rows.append(
                DetailRecordRow(
                    id: "live:" + item.id,
                    symbol: item.kind.symbol,
                    tone: item.kind == .agentRun ? .moss : .neutral,
                    title: item.title,
                    typeLabel: item.kind.label,
                    subtitle: item.subtitle,
                    isInferred: item.kind == .agentRun,
                    route: item.opens,
                    url: item.url))
        }

        for link in card.invite {
            guard seenURLs.insert(link.url).inserted else { continue }
            rows.append(
                DetailRecordRow(
                    id: "invite:" + link.id,
                    symbol: "link",
                    tone: .neutral,
                    title: link.title,
                    typeLabel: "Invite link",
                    subtitle: link.label,
                    url: link.url))
        }

        return rows
    }

    private func taskRowToDetailRow(_ task: TaskLine) -> DetailRecordRow? {
        DetailRecordRow(
            id: "held:" + task.id,
            symbol: RecordKind.task.symbol,
            tone: task.pill?.kind == .urgent ? .urgent : .neutral,
            title: task.title,
            typeLabel: "Task",
            subtitle: task.line,
            route: task.opens,
            tick: task.tick)
    }

    private func taskRelatedRows(taskID: String, card: TaskCard, suggestion: SuggestedItem?) -> [DetailRecordRow] {
        var rows: [DetailRecordRow] = []
        var seenRoutes = Set<TodayRoute>()
        var seenURLs = Set<String>()

        func appendSourceLinks(_ links: [SourceLink], kindHint: RecordKind?, prefix: String) {
            for link in links {
                guard seenURLs.insert(link.url).inserted else { continue }
                let kind = kindHint ?? RecordKind.classify(links: [link], text: link.title)
                rows.append(
                    DetailRecordRow(
                        id: "\(prefix):\(link.id)",
                        symbol: kind.symbol,
                        tone: .neutral,
                        title: link.title,
                        typeLabel: kind.label,
                        subtitle: link.label == link.title ? nil : link.label,
                        url: link.url))
            }
        }

        appendSourceLinks(card.links, kindHint: card.originKind, prefix: "task-link")
        if let suggestion {
            appendSourceLinks(suggestion.links, kindHint: nil, prefix: "suggestion-link")
            if let evidence = suggestion.evidence {
                if let task = evidence.task, let route = task.opens, seenRoutes.insert(route).inserted {
                    rows.append(
                        DetailRecordRow(
                            id: "evidence-task:" + task.id,
                            symbol: RecordKind.task.symbol,
                            tone: .neutral,
                            title: task.title,
                            typeLabel: "Task",
                            subtitle: evidence.label,
                            route: route,
                            tick: task.tick))
                }
                appendSourceLinks(evidence.links, kindHint: nil, prefix: "evidence-link")
            }
        }
        let linkedSessions = app.island.sessions.filter { session in
            (app.island.sessionTasks[session.id] ?? []).contains { $0.id == taskID }
        }
        for session in linkedSessions {
            rows.append(sessionDetailRow(session))
        }
        return rows
    }

    @ViewBuilder private func projectDetail(_ project: ProjectPage, id: String) -> some View {
        let sessions = app.island.sessions.filter { app.island.sessionProjects[$0.id]?.id == id }
        VStack(alignment: .leading, spacing: 16) {
            ProjectPageView(page: project, head: false, showMoss: false)
            if !sessions.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Coding sessions")
                    detailRecordList(sessions.map { sessionDetailRow($0, inferred: app.island.sessionProjects[$0.id]?.suggested ?? false) })
                }
            }
        }
    }

    private func sessionDetailRow(_ session: AgentSession, inferred: Bool = false) -> DetailRecordRow {
        let statusWord: String =
            switch session.state {
            case .waiting: "Waiting for you"
            case .running: "Running"
            case .failed: "Failed"
            case .finished: "Finished"
            }
        let subtitle = [statusWord, session.tool, session.question ?? session.lastLine]
            .compactMap { $0 }
            .filter { !$0.isEmpty }
            .joined(separator: " · ")
        let tone: IslandTypeBadge.Tone =
            switch session.state {
            case .failed: .urgent
            case .waiting: .caution
            case .running, .finished: .neutral
            }
        return DetailRecordRow(
            id: "session-link:" + session.id,
            symbol: session.state == .failed ? "exclamationmark.triangle.fill" : "terminal.fill",
            tone: tone,
            title: session.name,
            typeLabel: "Coding session",
            subtitle: subtitle,
            isInferred: inferred,
            detail: .session(session))
    }

    // MARK: - Run Detail (1. Info, 2. Related records, 3. Actions)

    private func liveRun(_ raw: AgentRunPresentation) -> AgentRunPresentation {
        app.island.moss.runs.first { $0.id == raw.id }
            ?? app.runs.first { $0.id == raw.id }
            ?? raw
    }

    @ViewBuilder private func runDetail(_ run: AgentRunPresentation) -> some View {
        let related = runRelatedRows(run)
        VStack(alignment: .leading, spacing: 16) {
            // 1. Top-level run info, steps, and Markdown output
            VStack(alignment: .leading, spacing: 12) {
                WrapLayout(spacing: sizes.betweenChips) {
                    PillView(runPill(run))
                    PillView(Pill(.neutral, run.agentName), symbol: "sparkles")
                    PillView(Pill(.neutral, run.at.formatted(date: .abbreviated, time: .shortened)), symbol: "clock")
                }

                if !run.steps.isEmpty {
                    runStepsCard(run.steps)
                }

                if let closure = run.closure {
                    closureCallout(closure)
                }

                if !run.text.isEmpty {
                    agentCallout(title: "✨ \(run.agentName) output") {
                        RecordMarkdownText(run.text)
                            .font(sizes.text.body)
                            .foregroundStyle(run.state == .failed ? AnyShapeStyle(.urgentWords) : AnyShapeStyle(.ink))
                    }
                } else if run.isRunning {
                    agentCallout(title: "✨ \(run.agentName) is working") {
                        HStack(spacing: 8) {
                            ProgressView().controlSize(.small)
                            Text(run.statusLabel)
                                .font(sizes.text.footnote)
                                .foregroundStyle(.inkSecond)
                        }
                    }
                }
            }

            // 2. Related records
            if !related.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Related records")
                    detailRecordList(related)
                }
            }

            // 3. Actions
            if run.stop != nil || run.close != nil {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Actions")
                    WrapLayout(spacing: 10) {
                        if let stop = run.stop {
                            Button(stop.title) {
                                pane.perform(stop)
                            }
                            .buttonStyle(.today(.secondary))
                            .disabled(!stop.enabled)
                        }
                        if let closeButton = run.close {
                            Button(closeButton.title) {
                                pane.perform(closeButton)
                                close()
                            }
                            .buttonStyle(.today(.secondary))
                            .disabled(!closeButton.enabled)
                        }
                    }
                }
            }
        }
    }

    private func runPill(_ run: AgentRunPresentation) -> Pill {
        if run.stoppedByOwner == true { return Pill(.neutral, run.statusLabel) }
        return switch run.state {
        case .waiting, .writing: Pill(.caution, run.statusLabel)
        case .failed: Pill(.urgent, run.statusLabel)
        case .done: Pill(.neutral, run.statusLabel)
        }
    }

    private func runStepsCard(_ steps: [AgentRunStep]) -> some View {
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        return VStack(alignment: .leading, spacing: 10) {
            Text(steps.count == 1 ? "1 tool step" : "\(steps.count) tool steps")
                .font(sizes.font(.caption, weight: .semibold))
                .foregroundStyle(.inkSecond)

            ForEach(steps) { step in
                HStack(alignment: .top, spacing: 8) {
                    Group {
                        switch step.ok {
                        case true?:
                            Image(systemName: "checkmark.circle.fill")
                                .foregroundStyle(.inkSecond)
                        case false?:
                            Image(systemName: "xmark.circle.fill")
                                .foregroundStyle(.urgentWords)
                        case nil:
                            ProgressView().controlSize(.mini)
                        }
                    }
                    .frame(width: 16, height: 18)

                    VStack(alignment: .leading, spacing: 2) {
                        HStack(alignment: .firstTextBaseline, spacing: 6) {
                            Text(step.tool)
                                .font(sizes.font(.caption, weight: .semibold))
                                .foregroundStyle(.ink)
                            if let duration = step.duration {
                                Text(String(format: "%.1fs", duration))
                                    .font(sizes.font(.caption2).monospacedDigit())
                                    .foregroundStyle(.inkSecond)
                            }
                        }
                        if let args = step.argsSummary, !args.isEmpty {
                            Text(args)
                                .font(sizes.font(.caption2))
                                .foregroundStyle(.inkSecond)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                        if step.ok == false, let output = step.outputPreview, !output.isEmpty {
                            Text(output)
                                .font(sizes.font(.caption2))
                                .foregroundStyle(.urgentWords)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(TodayLook.fillQuiet.color.opacity(0.65), in: shape)
        .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
    }

    private func runRelatedRows(_ run: AgentRunPresentation) -> [DetailRecordRow] {
        var rows: [DetailRecordRow] = []
        var seenURLs = Set<String>()
        if let origin = run.origin {
            if let route = origin.opens {
                let title = origin.title.isEmpty ? run.title : origin.title
                rows.append(
                    DetailRecordRow(
                        id: "run-origin:" + run.id,
                        symbol: origin.kind.symbol,
                        tone: .neutral,
                        title: title,
                        typeLabel: origin.kind.label,
                        subtitle: origin.source,
                        route: route))
            }
            if !origin.projectID.isEmpty, origin.projectID != TodayKinds.unfiled {
                let shortName = IslandProjectOption.short(origin.projectName)
                let projectName = shortName.isEmpty ? origin.projectID : shortName
                rows.append(
                    DetailRecordRow(
                        id: "run-project:" + origin.projectID,
                        symbol: "folder",
                        tone: .accent,
                        title: projectName,
                        typeLabel: "Project",
                        route: .project(origin.projectID)))
            }
            for link in origin.links {
                guard seenURLs.insert(link.url).inserted else { continue }
                let kind = RecordKind.classify(links: [link], text: link.title)
                rows.append(
                    DetailRecordRow(
                        id: "run-link:\(link.id)",
                        symbol: kind.symbol,
                        tone: .neutral,
                        title: link.title,
                        typeLabel: kind.label,
                        subtitle: link.label == link.title ? nil : link.label,
                        url: link.url))
            }
        }
        return rows
    }

    private func sessionRelatedRows(_ session: AgentSession, linkedProject: ProjectChip?, heldTasks: [TaskLine]) -> [DetailRecordRow] {
        var rows: [DetailRecordRow] = []
        if let chip = linkedProject {
            let option = app.island.taskProjects.first { $0.id == chip.id }
            rows.append(
                DetailRecordRow(
                    id: "session-project:" + chip.id,
                    symbol: "folder",
                    tone: chip.suggested ? .moss : .accent,
                    title: chip.name,
                    typeLabel: "Project",
                    subtitle: option?.counted.isEmpty == false ? option?.counted : nil,
                    isInferred: chip.suggested,
                    route: chip.route))
        }
        for task in heldTasks {
            if let row = taskRowToDetailRow(task) {
                rows.append(row)
            }
        }
        for link in session.links {
            let dummy = SourceLink(id: link, title: link, label: link, url: link)
            let kind = RecordKind.classify(links: [dummy], text: link)
            rows.append(
                DetailRecordRow(
                    id: "session-link:" + link,
                    symbol: kind.symbol,
                    tone: .neutral,
                    title: link,
                    typeLabel: kind.label,
                    url: link))
        }
        return rows
    }

    private func approvalRelatedRows(_ approval: ApprovalPresentation) -> [DetailRecordRow] {
        guard case let .patch(_, _, targetPath, targetTitle, _, _, _, _, _) = approval,
            let ref = RecordReference(path: targetPath)
        else { return [] }

        switch ref.kind {
        case TodayKinds.task:
            return [
                DetailRecordRow(
                    id: "approval-target:" + targetPath,
                    symbol: RecordKind.task.symbol,
                    tone: .neutral,
                    title: targetTitle,
                    typeLabel: "Task",
                    subtitle: targetPath,
                    route: .task(ref.recordID))
            ]
        case TodayKinds.list:
            return [
                DetailRecordRow(
                    id: "approval-target:" + targetPath,
                    symbol: "folder",
                    tone: .accent,
                    title: targetTitle,
                    typeLabel: "Project",
                    subtitle: targetPath,
                    route: .project(ref.recordID))
            ]
        default:
            return []
        }
    }

    // MARK: - Update Detail (1. Info, 2. Related records, 3. Actions)

    private func liveUpdate(_ raw: IslandUpdateEntry) -> IslandUpdateEntry {
        app.island.updates.entries.first { $0.id == raw.id } ?? raw
    }

    private func updateBadgeTone(_ entry: IslandUpdateEntry) -> IslandTypeBadge.Tone {
        if entry.item.pill != nil { return .urgent }
        if entry.isUnread { return .accent }
        return .neutral
    }

    @ViewBuilder private func updateDetail(_ entry: IslandUpdateEntry) -> some View {
        let item = entry.item
        let related = updateRelatedRows(entry)
        let nonChat = nonChatActions(item.actions)

        VStack(alignment: .leading, spacing: 16) {
            // 1. Top-level record info
            VStack(alignment: .leading, spacing: 12) {
                if entry.projectID != TodayKinds.unfiled {
                    let key = IslandProjectOption.key(entry.projectID)
                    let projectOption = app.island.updateProjects.first { $0.id == key }
                    let projectLabel = entry.projectName.map(IslandProjectOption.short) ?? projectOption?.name ?? key
                    let tile = entry.projectTile ?? projectOption?.tile
                    let shape = RoundedRectangle(cornerRadius: 12, style: .continuous)
                    Button {
                        pane.open(.project(key))
                    } label: {
                        HStack(spacing: 8) {
                            if let tile {
                                TileView(tile: tile, size: .chip)
                            } else {
                                Image(systemName: "folder")
                                    .font(sizes.font(.caption, weight: .semibold))
                                    .foregroundStyle(.inkSecond)
                            }
                            Text(projectLabel)
                                .font(sizes.text.footnote.weight(.semibold))
                                .foregroundStyle(.ink)
                                .lineLimit(1)
                            Spacer(minLength: 4)
                            Image(systemName: "chevron.right")
                                .font(sizes.font(.caption2, weight: .semibold))
                                .foregroundStyle(.inkQuiet)
                        }
                        .padding(.horizontal, 12)
                        .padding(.vertical, 9)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(TodayLook.fillQuiet.color.opacity(0.65), in: shape)
                        .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
                        .contentShape(shape)
                    }
                    .buttonStyle(.plain)
                }

                if let pill = item.pill {
                    PillView(pill)
                }
                if let marked = item.marked {
                    MarkedBlockView(block: marked)
                }
                if let detail = entry.origin?.detail, !detail.isEmpty, detail != item.source {
                    RecordMarkdownText(detail).font(sizes.text.body)
                }
                if let closure = entry.runs.first?.closure {
                    closureCallout(closure)
                }
                if !entry.runs.isEmpty {
                    let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
                    InlineAgentRunsView(runs: entry.runs)
                        .padding(12)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(TodayLook.fillQuiet.color.opacity(0.65), in: shape)
                        .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
                }
                if let path = item.recordPath, !path.isEmpty {
                    Text(path)
                        .font(sizes.font(.caption).monospaced())
                        .foregroundStyle(.inkQuiet)
                        .textSelection(.enabled)
                }
            }

            // 2. Related records
            if !related.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Related records")
                    detailRecordList(related)
                }
            }

            // 3. Actions
            if !nonChat.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Actions")
                    WrapLayout(spacing: 8) {
                        ForEach(nonChat) { action in
                            if case let .command(command) = action.kind {
                                Button {
                                    pane.send(command)
                                } label: {
                                    Label(action.title, systemImage: action.symbol)
                                }
                                .buttonStyle(.today(.secondary))
                            }
                        }
                    }
                }
            }
        }
    }

    private func updateRelatedRows(_ entry: IslandUpdateEntry) -> [DetailRecordRow] {
        var rows: [DetailRecordRow] = []
        var seenURLs = Set<String>()
        if let origin = entry.origin, let route = origin.opens {
            let title = origin.title.isEmpty ? entry.item.text : origin.title
            rows.append(
                DetailRecordRow(
                    id: "origin-route:" + entry.id,
                    symbol: origin.kind.symbol,
                    tone: .neutral,
                    title: title,
                    typeLabel: origin.kind.label,
                    subtitle: origin.source,
                    route: route))
        }
        for link in entry.item.links {
            guard seenURLs.insert(link.url).inserted else { continue }
            let kind = RecordKind.classify(links: [link], text: link.title)
            rows.append(
                DetailRecordRow(
                    id: "update-link:\(link.id)",
                    symbol: kind.symbol,
                    tone: .neutral,
                    title: link.title,
                    typeLabel: kind.label,
                    subtitle: link.label == link.title ? nil : link.label,
                    url: link.url))
        }
        return rows
    }
}

/// Priority project row inside `IslandDetailPanel`'s Project priorities view, aligned with
/// Island list cards (`StripeView` leading gutter, inline 1-tap `IslandFilterPill` flag choices,
/// and unified square trailing remove action).
private struct IslandPriorityRow: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    var entry: PriorityEntry

    private var subtitle: String? {
        let joined = [entry.path, entry.line].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
        return joined.isEmpty ? nil : joined
    }

    private var suggestionReason: String? {
        entry.flag.options.rows.first(where: { $0.suggested && !($0.reason ?? "").isEmpty })?.reason
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .center, spacing: 8) {
                Button {
                    if let route = entry.opens { pane.open(route) }
                } label: {
                    HStack(alignment: .center, spacing: 8) {
                        TileView(tile: entry.tile, size: .chip)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(entry.name)
                                .font(sizes.text.footnote.weight(.semibold))
                                .foregroundStyle(.ink)
                                .lineLimit(1)
                            if let subtitle {
                                Text(subtitle)
                                    .font(sizes.font(.caption))
                                    .foregroundStyle(.inkSecond)
                                    .lineLimit(2)
                                    .multilineTextAlignment(.leading)
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(entry.opens == nil)

                Spacer(minLength: 4)
                if let remove = entry.remove {
                    IslandRowActionButton(
                        symbol: Symbol.dismiss.systemName,
                        label: "Remove from priorities",
                        tooltip: "Remove priority",
                        role: .secondary
                    ) {
                        pane.perform(remove)
                    }
                }
            }

            if let reason = suggestionReason {
                Text(reason.hasPrefix("✨") ? reason : "✨ \(reason)")
                    .font(sizes.font(.caption))
                    .foregroundStyle(.mossWords)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.leading, 28)
            }

            WrapLayout(spacing: 6) {
                ForEach(Flag.allCases, id: \.self) { flag in
                    let option = entry.flag.options.rows.first { $0.id == flag.rawValue }
                    let active = option?.selected ?? false
                    let suggested = (option?.suggested ?? false) && !active
                    IslandFilterPill(title: suggested ? "✨ \(flag.word)" : flag.word, active: active) {
                        IslandFlagSwatch(flag: flag, active: active)
                    } action: {
                        withAnimation(.snappy) {
                            pane.send(option?.command ?? .setPriority(project: entry.id, flag))
                        }
                    }
                }
            }
            .padding(.leading, 28)
        }
        .padding(.leading, 16)
        .padding(.trailing, 10)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .leading) {
            StripeView(stripe: entry.flag.stripe)
                .padding(.leading, 5)
                .padding(.vertical, 10)
        }
        .rowMenu([entry.remove].compactMap { $0 })
    }
}

/// Backwards-compatible wrapper for tests and call sites expecting `IslandInspector`.
struct IslandInspector: View {
    var app: TodayPresentation
    var route: TodayRoute?
    var close: () -> Void

    var body: some View {
        if let route {
            IslandDetailPanel(app: app, detail: .route(route), close: close)
        }
    }
}
