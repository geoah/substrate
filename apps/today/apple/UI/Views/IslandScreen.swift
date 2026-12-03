import SwiftUI
import TodayCore
#if os(macOS)
import AppKit
#endif

// A quick prototype (the island): the day as three tabs, Timeline, Tasks and
// Updates, on a floating island with the chat's button beside it. Drawn from
// `IslandPresentation`, with no house style yet: the layout is what is judged.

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
}

struct IslandScreen: View {
    let app: TodayPresentation
    @State private var tab: IslandTab = .timeline
    @State private var chatOpen = false
    @State private var width: CGFloat = 0

    private var island: IslandPresentation { app.island ?? IslandPresentation() }
    private var wide: Bool { width >= 1000 }

    var body: some View {
        HStack(spacing: 0) {
            ZStack(alignment: .bottom) {
                content
                    .frame(maxWidth: wide ? 760 : 640)
                    .frame(maxWidth: .infinity)
                bar.padding(.bottom, 16)
            }
            if chatOpen && wide {
                Divider()
                chat.frame(width: 380)
            }
        }
        .background(Color(white: 0.5, opacity: 0.0001))
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .sheet(isPresented: Binding(get: { chatOpen && !wide }, set: { if !$0 { chatOpen = false } })) {
            chat.frame(minWidth: 360, minHeight: 520)
        }
        #if os(macOS)
        .toolbar {
            ToolbarItem(placement: .primaryAction) { IslandSizes() }
        }
        #endif
    }

    @ViewBuilder private var content: some View {
        switch tab {
        case .timeline: IslandTimeline(entries: island.timeline, projects: island.projects)
        case .tasks: IslandTasks(tasks: island.tasks, projects: island.projects)
        case .updates: IslandUpdates(updates: island.updates, projects: island.projects)
        }
    }

    /// The island: the three tabs in one capsule, the chat's button beside it.
    private var bar: some View {
        HStack(spacing: 10) {
            HStack(spacing: 2) {
                ForEach(IslandTab.allCases) { t in
                    Button {
                        tab = t
                    } label: {
                        VStack(spacing: 2) {
                            Image(systemName: t.symbol).font(.system(size: 16, weight: .medium))
                            Text(t.title).font(.caption2.weight(.medium))
                        }
                        .frame(width: 76, height: 46)
                        .background(tab == t ? AnyShapeStyle(.tint.opacity(0.18)) : AnyShapeStyle(.clear), in: Capsule())
                        .foregroundStyle(tab == t ? AnyShapeStyle(.tint) : AnyShapeStyle(.secondary))
                        .contentShape(Capsule())
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(4)
            .background(.regularMaterial, in: Capsule())
            .overlay(Capsule().strokeBorder(.separator, lineWidth: 0.5))
            .shadow(color: .black.opacity(0.18), radius: 12, y: 4)

            Button {
                chatOpen.toggle()
            } label: {
                Image(systemName: chatOpen ? "xmark" : "bubble.left.and.text.bubble.right")
                    .font(.system(size: 18, weight: .medium))
                    .frame(width: 54, height: 54)
                    .background(.regularMaterial, in: Circle())
                    .overlay(Circle().strokeBorder(.separator, lineWidth: 0.5))
                    .shadow(color: .black.opacity(0.18), radius: 12, y: 4)
                    .contentShape(Circle())
            }
            .buttonStyle(.plain)
            .help("Chat with Moss")
        }
    }

    @Environment(\.chatScreen) private var chatScreen

    @ViewBuilder private var chat: some View {
        if let chatScreen, let door = app.pane.composer.chat {
            NavigationStack {
                chatScreen.make(door, { nil }, { chatOpen = false }, true) { _ in }
            }
        } else {
            VStack(spacing: 8) {
                Image(systemName: "bubble.left.and.text.bubble.right").font(.largeTitle).foregroundStyle(.secondary)
                Text("Chat with Moss").font(.headline)
                Text("The conversation opens here.").foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }
}

// MARK: - Timeline

struct IslandTimeline: View {
    let entries: [IslandEntry]
    let projects: [IslandProject]
    @State private var open: Set<String> = []
    @State private var showEarlier = false

    @ViewBuilder private func rows(_ list: [IslandEntry], now: Date) -> some View {
        ForEach(list) { entry in
            IslandEntryRow(entry: entry, project: projects.first { $0.id == entry.project }, now: now, open: open.contains(entry.id)) {
                withAnimation(.snappy) { toggle(entry.id) }
            }
            Divider().padding(.leading, 76)
        }
    }

    var body: some View {
        TimelineView(.everyMinute) { context in
            let now = context.date
            ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        IslandHeader(title: now.formatted(.dateTime.weekday(.wide).day().month(.wide)), subtitle: summary(now))
                        let earlier = entries.filter { $0.done || ($0.end ?? $0.start) <= now }
                        let ahead = entries.filter { !($0.done || ($0.end ?? $0.start) <= now) }
                        if !earlier.isEmpty {
                            Button {
                                withAnimation(.snappy) { showEarlier.toggle() }
                            } label: {
                                HStack(spacing: 8) {
                                    Image(systemName: "chevron.right").font(.caption.weight(.semibold)).rotationEffect(.degrees(showEarlier ? 90 : 0))
                                    Text("Earlier today, \(earlier.count)").font(.subheadline.weight(.semibold))
                                    Text("\(earlier.filter(\.done).count) done").font(.subheadline).foregroundStyle(.secondary)
                                    Spacer()
                                }
                                .padding(.vertical, 10).contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            if showEarlier { rows(earlier, now: now) }
                        }
                        nowLine(now)
                        rows(ahead, now: now)
                        if entries.isEmpty { IslandEmpty(text: "Nothing on the day yet.") }
                    }
                    .padding(.horizontal, 16)
                    .padding(.bottom, 110)
            }
        }
    }

    private func toggle(_ id: String) {
        if open.contains(id) { open.remove(id) } else { open.insert(id) }
    }

    private func summary(_ now: Date) -> String {
        let meetings = entries.filter { $0.kind == .meeting && !$0.done }.count
        let routines = entries.filter { $0.kind == .routine && !$0.done }.count
        return "\(meetings) meetings ahead, \(routines) routines open"
    }

    private func nowLine(_ now: Date) -> some View {
        HStack(spacing: 8) {
            Text(now, format: .dateTime.hour().minute()).font(.caption.weight(.semibold).monospacedDigit()).foregroundStyle(.red)
                .frame(width: 60, alignment: .trailing)
            Circle().fill(.red).frame(width: 8, height: 8)
            Rectangle().fill(.red).frame(height: 1.5)
        }
        .padding(.vertical, 6)
    }
}

struct IslandEntryRow: View {
    let entry: IslandEntry
    let project: IslandProject?
    let now: Date
    let open: Bool
    let tap: () -> Void
    @Environment(\.openURL) private var openURL

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button(action: tap) { closed }.buttonStyle(.plain)
            if open { opened.padding(.leading, 76).padding(.bottom, 14).transition(.opacity) }
        }
        .opacity(entry.done && !open ? 0.55 : 1)
    }

    private var closed: some View {
        HStack(alignment: .top, spacing: 12) {
            VStack(alignment: .trailing, spacing: 2) {
                Text(entry.start, format: .dateTime.hour().minute()).font(.callout.weight(.medium).monospacedDigit())
                if let end = entry.end {
                    Text(end, format: .dateTime.hour().minute()).font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                }
            }
            .frame(width: 52, alignment: .trailing)
            IslandKindIcon(kind: entry.kind, done: entry.done)
            VStack(alignment: .leading, spacing: 4) {
                Text(entry.title).font(.body.weight(.medium)).strikethrough(entry.done && entry.kind != .meeting)
                    .multilineTextAlignment(.leading)
                HStack(spacing: 8) {
                    if !entry.people.isEmpty { IslandFaces(people: entry.people) }
                    if let line = subline { Text(line).font(.caption).foregroundStyle(.secondary).lineLimit(1) }
                }
            }
            Spacer(minLength: 8)
            if let join = entry.join, !entry.done, let url = URL(string: join), soon {
                Button("Join") { openURL(url) }.buttonStyle(.borderedProminent).controlSize(.small)
            }
            if !entry.related.isEmpty {
                Label("\(entry.related.count)", systemImage: "link").font(.caption).foregroundStyle(.secondary).labelStyle(.titleAndIcon)
            }
            Image(systemName: "chevron.down").font(.caption.weight(.semibold)).foregroundStyle(.tertiary)
                .rotationEffect(.degrees(open ? 180 : 0))
        }
        .padding(.vertical, 10)
        .contentShape(Rectangle())
    }

    private var soon: Bool { entry.start.timeIntervalSince(now) < 15 * 60 && (entry.end ?? entry.start) > now }

    private var subline: String? {
        switch entry.kind {
        case .meeting:
            var parts: [String] = []
            if let end = entry.end { parts.append(Self.duration(end.timeIntervalSince(entry.start))) }
            if let place = entry.place, !place.isEmpty { parts.append(place) }
            return parts.isEmpty ? nil : parts.joined(separator: ", ")
        case .routine: return nil
        case .task: return project?.name ?? (entry.done ? "Done" : "Due")
        }
    }

    static func duration(_ seconds: TimeInterval) -> String {
        let m = Int(seconds / 60)
        return m < 60 ? "\(m) min" : m % 60 == 0 ? "\(m / 60) h" : "\(m / 60) h \(m % 60) min"
    }

    @ViewBuilder private var opened: some View {
        VStack(alignment: .leading, spacing: 14) {
            if let about = entry.about { Text(about).font(.callout) }
            IslandFacts(rows: facts)
            if !entry.people.isEmpty {
                IslandSection(title: "People, \(entry.people.count)") {
                    IslandFlow(spacing: 6) {
                        ForEach(entry.people, id: \.self) { p in
                            HStack(spacing: 6) {
                                IslandFace(person: p, size: 22)
                                Text(p.name).font(.callout)
                            }
                            .padding(.trailing, 8).padding(3)
                            .background(.quaternary.opacity(0.6), in: Capsule())
                        }
                    }
                }
            }
            related(.transcript, "Transcript")
            related(.task, entry.done ? "Tasks from this meeting" : "Tasks for this meeting")
            related(.suggestion, "Suggested")
            related(.context, "Related")
            if entry.kind == .meeting, entry.related.isEmpty {
                Text(entry.done ? "No transcript or tasks came from this meeting." : "Nothing related yet.")
                    .font(.callout).foregroundStyle(.secondary)
            }
            HStack(spacing: 8) {
                if let join = entry.join, let url = URL(string: join), !entry.done {
                    Button { openURL(url) } label: { Label("Join", systemImage: "video") }.buttonStyle(.borderedProminent)
                }
                if let page = entry.page, let url = URL(string: page) {
                    Button { openURL(url) } label: { Label("Open in Calendar", systemImage: "calendar") }.buttonStyle(.bordered)
                }
                if entry.kind == .routine && !entry.done {
                    Button {} label: { Label("Done", systemImage: "checkmark") }.buttonStyle(.bordered)
                    Button {} label: { Label("Skip", systemImage: "forward") }.buttonStyle(.bordered)
                }
            }
            .controlSize(.regular)
        }
        .padding(14)
        .background(.quaternary.opacity(0.35), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
    }

    private var facts: [(String, String)] {
        var rows: [(String, String)] = []
        let day = entry.start.formatted(.dateTime.weekday(.wide).day().month(.wide))
        if let end = entry.end {
            rows.append(("When", "\(day), \(entry.start.formatted(.dateTime.hour().minute()))–\(end.formatted(.dateTime.hour().minute())) (\(Self.duration(end.timeIntervalSince(entry.start))))"))
        } else {
            rows.append(("When", "\(day), \(entry.start.formatted(.dateTime.hour().minute()))"))
        }
        if let place = entry.place, !place.isEmpty { rows.append(("Where", place)) }
        if let project { rows.append(("Project", project.name)) }
        return rows
    }

    @ViewBuilder private func related(_ kind: IslandRelated.Kind, _ title: String) -> some View {
        let items = entry.related.filter { $0.kind == kind }
        if !items.isEmpty {
            IslandSection(title: "\(title), \(items.count)") {
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(items) { IslandRelatedRow(item: $0) }
                }
            }
        }
    }
}

struct IslandRelatedRow: View {
    let item: IslandRelated
    @Environment(\.openURL) private var openURL

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: symbol).foregroundStyle(tint).frame(width: 20)
            VStack(alignment: .leading, spacing: 2) {
                Text(item.title).font(.callout.weight(.medium)).strikethrough(item.done)
                if let detail = item.detail { Text(detail).font(.caption).foregroundStyle(.secondary).lineLimit(3) }
            }
            Spacer(minLength: 6)
            if let at = item.at { Text(at, format: .dateTime.hour().minute()).font(.caption.monospacedDigit()).foregroundStyle(.secondary) }
            if let url = item.url.flatMap(URL.init(string:)) {
                Button { openURL(url) } label: { Image(systemName: "arrow.up.right.square") }.buttonStyle(.borderless).help("Open")
            }
        }
        .padding(8)
        .background(.background.opacity(0.6), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
    }

    private var symbol: String {
        switch item.kind {
        case .transcript: "waveform"
        case .task: item.done ? "checkmark.circle.fill" : "circle"
        case .suggestion: "sparkles"
        case .context: "text.bubble"
        }
    }

    private var tint: Color {
        switch item.kind {
        case .transcript: .purple
        case .task: .green
        case .suggestion: .orange
        case .context: .blue
        }
    }
}

// MARK: - Tasks

struct IslandTasks: View {
    let tasks: [IslandTask]
    let projects: [IslandProject]
    @State private var filter: String?
    @State private var open: Set<String> = []

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 0, pinnedViews: [.sectionHeaders]) {
                IslandHeader(title: "Tasks", subtitle: "\(shown.count) open")
                IslandChips(projects: projects.filter { $0.tasks > 0 }, count: \.tasks, total: tasks.count, filter: $filter)
                    .padding(.bottom, 8)
                ForEach(groups, id: \.0) { key, items in
                    Section {
                        ForEach(items) { task in
                            IslandTaskRow(task: task, project: nil, open: open.contains(task.id)) {
                                withAnimation(.snappy) { if open.contains(task.id) { open.remove(task.id) } else { open.insert(task.id) } }
                            }
                            Divider().padding(.leading, 36)
                        }
                    } header: {
                        if filter == nil, let project = projects.first(where: { $0.id == key }) {
                            HStack(spacing: 8) {
                                IslandTile(project: project, size: 20)
                                Text(project.name).font(.subheadline.weight(.semibold))
                                Text("\(items.count)").font(.subheadline).foregroundStyle(.secondary)
                                Spacer()
                            }
                            .padding(.vertical, 8)
                            .background(.background)
                        }
                    }
                }
                if shown.isEmpty { IslandEmpty(text: "No open tasks here.") }
            }
            .padding(.horizontal, 16)
            .padding(.bottom, 110)
        }
    }

    private var shown: [IslandTask] { tasks.filter { filter == nil || $0.project == filter } }

    private var groups: [(String, [IslandTask])] {
        let order = projects.map(\.id)
        let grouped = Dictionary(grouping: shown) { $0.project ?? "" }
        return grouped.sorted { (order.firstIndex(of: $0.key) ?? .max) < (order.firstIndex(of: $1.key) ?? .max) }
    }
}

struct IslandTaskRow: View {
    let task: IslandTask
    let project: IslandProject?
    let open: Bool
    let tap: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button(action: tap) {
                HStack(alignment: .top, spacing: 12) {
                    Image(systemName: task.suggested ? "sparkles" : "circle").font(.system(size: 18))
                        .foregroundStyle(task.suggested ? AnyShapeStyle(.orange) : AnyShapeStyle(.secondary)).frame(width: 24)
                    VStack(alignment: .leading, spacing: 3) {
                        Text(task.title).font(.body).multilineTextAlignment(.leading)
                        HStack(spacing: 8) {
                            if task.urgent { IslandPill(text: "Urgent", color: .red) }
                            if let flag = task.flag { IslandPill(text: flag.word, color: flag == .high ? .orange : flag == .medium ? .yellow : .gray) }
                            if let due = task.due {
                                Label(due.formatted(.dateTime.weekday(.abbreviated).hour().minute()), systemImage: "clock").font(.caption).foregroundStyle(.secondary)
                            } else if let day = task.dueDay {
                                Label(day, systemImage: "calendar").font(.caption).foregroundStyle(.secondary)
                            }
                            if !task.people.isEmpty { IslandFaces(people: task.people) }
                        }
                    }
                    Spacer(minLength: 6)
                    Image(systemName: "chevron.down").font(.caption.weight(.semibold)).foregroundStyle(.tertiary)
                        .rotationEffect(.degrees(open ? 180 : 0))
                }
                .padding(.vertical, 10)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            if open {
                VStack(alignment: .leading, spacing: 10) {
                    if let reason = task.reason { Text(reason).font(.callout) }
                    if let details = task.details, !details.isEmpty { Text(details).font(.callout).foregroundStyle(.secondary) }
                    IslandFacts(rows: [("Created", task.created.formatted(.dateTime.weekday(.wide).day().month().hour().minute()))])
                    if let source = task.source {
                        IslandSection(title: "From") { IslandRelatedRow(item: source) }
                    }
                    HStack {
                        Button {} label: { Label("Done", systemImage: "checkmark") }.buttonStyle(.borderedProminent)
                        Button {} label: { Label("Later", systemImage: "clock.arrow.circlepath") }.buttonStyle(.bordered)
                        Button {} label: { Label("Ask Moss", systemImage: "bubble.left") }.buttonStyle(.bordered)
                    }
                }
                .padding(14)
                .background(.quaternary.opacity(0.35), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                .padding(.leading, 36).padding(.bottom, 12)
            }
        }
    }
}

// MARK: - Updates

struct IslandUpdates: View {
    let updates: [IslandUpdate]
    let projects: [IslandProject]
    @State private var filter: String?
    @State private var byProject = true

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                IslandHeader(title: "Updates", subtitle: "\(shown.filter(\.fresh).count) new")
                Picker("", selection: $byProject) {
                    Text("By project").tag(true)
                    Text("Timeline").tag(false)
                }
                .pickerStyle(.segmented).labelsHidden().frame(maxWidth: 260).padding(.bottom, 8)
                IslandChips(projects: projects.filter { $0.updates > 0 }, count: \.updates, total: updates.count, filter: $filter)
                    .padding(.bottom, 8)
                if byProject && filter == nil {
                    ForEach(groups, id: \.0) { key, items in
                        if let project = projects.first(where: { $0.id == key }) {
                            HStack(spacing: 8) {
                                IslandTile(project: project, size: 22)
                                Text(project.name).font(.headline)
                                let fresh = items.filter(\.fresh).count
                                if fresh > 0 { IslandPill(text: "\(fresh) new", color: .blue) }
                                Spacer()
                            }
                            .padding(.top, 14).padding(.bottom, 4)
                        }
                        ForEach(items.prefix(4)) { IslandUpdateRow(update: $0, project: nil) }
                        if items.count > 4 {
                            Button("\(items.count - 4) more") { filter = key }.buttonStyle(.borderless).font(.callout).padding(.leading, 20).padding(.vertical, 4)
                        }
                    }
                } else {
                    ForEach(shown) { u in
                        IslandUpdateRow(update: u, project: projects.first { $0.id == u.project })
                    }
                }
                if shown.isEmpty { IslandEmpty(text: "No updates.") }
            }
            .padding(.horizontal, 16)
            .padding(.bottom, 110)
        }
    }

    private var shown: [IslandUpdate] { updates.filter { filter == nil || $0.project == filter } }

    private var groups: [(String, [IslandUpdate])] {
        Dictionary(grouping: shown, by: \.project).sorted { ($0.value.first?.at ?? .distantPast) > ($1.value.first?.at ?? .distantPast) }
    }
}

struct IslandUpdateRow: View {
    let update: IslandUpdate
    let project: IslandProject?

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Circle().fill(update.fresh ? Color.blue : Color.clear).frame(width: 8, height: 8).padding(.top, 6)
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 6) {
                    if let project {
                        IslandTile(project: project, size: 16)
                        Text(project.name).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                    }
                    Text(update.at, format: .relative(presentation: .named)).font(.caption).foregroundStyle(.secondary)
                }
                Text(update.text).font(.callout)
                if !update.people.isEmpty || !update.sources.isEmpty {
                    HStack(spacing: 8) {
                        if !update.people.isEmpty { IslandFaces(people: update.people) }
                        ForEach(update.sources.prefix(3)) { s in
                            if let url = s.url.flatMap(URL.init(string:)) {
                                Link(destination: url) { Label(s.title, systemImage: "arrow.up.right").font(.caption) }
                            } else {
                                Text(s.title).font(.caption).foregroundStyle(.tertiary)
                            }
                        }
                    }
                }
            }
        }
        .padding(.vertical, 8)
    }
}

// MARK: - Pieces

struct IslandHeader: View {
    let title: String
    let subtitle: String
    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title).font(.largeTitle.weight(.bold))
            Text(subtitle).font(.subheadline).foregroundStyle(.secondary)
        }
        .padding(.top, 20).padding(.bottom, 12)
    }
}

struct IslandEmpty: View {
    let text: String
    var body: some View { Text(text).foregroundStyle(.secondary).frame(maxWidth: .infinity).padding(.vertical, 40) }
}

struct IslandKindIcon: View {
    let kind: IslandEntry.Kind
    let done: Bool
    var body: some View {
        let (symbol, color): (String, Color) =
            switch kind {
            case .meeting: ("video.fill", .blue)
            case .routine: (done ? "checkmark.circle.fill" : "repeat.circle", .teal)
            case .task: (done ? "checkmark.circle.fill" : "circle", .green)
            }
        Image(systemName: symbol).font(.system(size: 14, weight: .semibold)).foregroundStyle(color)
            .frame(width: 28, height: 28).background(color.opacity(0.14), in: RoundedRectangle(cornerRadius: 7, style: .continuous))
    }
}

struct IslandFace: View {
    let person: IslandPerson
    var size: CGFloat = 20
    var body: some View {
        Text(person.initials).font(.system(size: size * 0.42, weight: .semibold)).foregroundStyle(.white)
            .frame(width: size, height: size).background(Color(hue: Double(person.hue) / 360, saturation: 0.5, brightness: 0.7), in: Circle())
            .help(person.name)
    }
}

struct IslandFaces: View {
    let people: [IslandPerson]
    var body: some View {
        HStack(spacing: -5) {
            ForEach(people.prefix(4), id: \.self) { IslandFace(person: $0).overlay(Circle().strokeBorder(.background, lineWidth: 1.5)) }
            if people.count > 4 { Text("+\(people.count - 4)").font(.caption2).foregroundStyle(.secondary).padding(.leading, 8) }
        }
    }
}

struct IslandTile: View {
    let project: IslandProject
    var size: CGFloat = 20
    var body: some View {
        Text(String(project.name.prefix(1)).uppercased()).font(.system(size: size * 0.55, weight: .bold)).foregroundStyle(.white)
            .frame(width: size, height: size)
            .background(Color(hue: Double(project.hue) / 360, saturation: 0.55, brightness: 0.75), in: RoundedRectangle(cornerRadius: size * 0.25, style: .continuous))
    }
}

struct IslandPill: View {
    let text: String
    let color: Color
    var body: some View {
        Text(text).font(.caption2.weight(.semibold)).padding(.horizontal, 7).padding(.vertical, 2)
            .background(color.opacity(0.18), in: Capsule()).foregroundStyle(color)
    }
}

struct IslandFacts: View {
    let rows: [(String, String)]
    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            ForEach(rows, id: \.0) { label, value in
                VStack(alignment: .leading, spacing: 1) {
                    Text(label).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                    Text(value).font(.callout)
                }
            }
        }
    }
}

struct IslandSection<Content: View>: View {
    let title: String
    @ViewBuilder let content: Content
    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(title).font(.caption.weight(.semibold)).foregroundStyle(.secondary).textCase(.uppercase)
            content
        }
    }
}

struct IslandChips: View {
    let projects: [IslandProject]
    let count: KeyPath<IslandProject, Int>
    let total: Int
    @Binding var filter: String?

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                chip(nil, "All", total)
                ForEach(projects) { chip($0.id, $0.name, $0[keyPath: count], project: $0) }
            }
        }
    }

    private func chip(_ id: String?, _ name: String, _ n: Int, project: IslandProject? = nil) -> some View {
        Button {
            filter = id
        } label: {
            HStack(spacing: 5) {
                if let project { IslandTile(project: project, size: 14) }
                Text(name).font(.callout)
                Text("\(n)").font(.caption).foregroundStyle(.secondary)
            }
            .padding(.horizontal, 10).padding(.vertical, 5)
            .background(filter == id ? AnyShapeStyle(.tint.opacity(0.2)) : AnyShapeStyle(.quaternary.opacity(0.5)), in: Capsule())
        }
        .buttonStyle(.plain)
    }
}

/// A simple wrapping row.
struct IslandFlow: Layout {
    var spacing: CGFloat = 6
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? .infinity
        var x: CGFloat = 0, y: CGFloat = 0, line: CGFloat = 0, widest: CGFloat = 0
        for s in subviews {
            let size = s.sizeThatFits(.unspecified)
            if x > 0, x + size.width > width { x = 0; y += line + spacing; line = 0 }
            x += size.width + spacing
            line = max(line, size.height)
            widest = max(widest, x)
        }
        return CGSize(width: min(widest, width), height: y + line)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var x = bounds.minX, y = bounds.minY, line: CGFloat = 0
        for s in subviews {
            let size = s.sizeThatFits(.unspecified)
            if x > bounds.minX, x + size.width > bounds.maxX { x = bounds.minX; y += line + spacing; line = 0 }
            s.place(at: CGPoint(x: x, y: y), proposal: .unspecified)
            x += size.width + spacing
            line = max(line, size.height)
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
