import SwiftUI
import TodayCore

// The island's components (proposal 112). Every tab and page is made of
// these, and nothing else draws a row, a group or a head:
//
// - `IslandHeader`: a tab's or a page's head on the ground.
// - `IslandProjectsPanel`: the projects, important or all, as the filter.
// - `IslandSection`: a group whose head folds it, and only its head.
// - `IslandList`: rows on one card, hairlines between rows and never above the first.
// - `IslandRow`: one row; its end says what a tap does (`RowTap`).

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
struct IslandRow<Lead: View, Accessory: View, Opened: View>: View {
    @Environment(\.sizes) private var sizes
    var title: String
    var line: String?
    var activity: String?
    var preview: String?
    var lines = 2
    var tap: RowTap
    var open = false
    var dim = false
    var action: () -> Void = {}
    @ViewBuilder var lead: () -> Lead
    @ViewBuilder var accessory: () -> Accessory
    @ViewBuilder var opened: () -> Opened

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .center, spacing: 0) {
                Button(action: action) {
                    HStack(alignment: .center, spacing: sizes.gap) {
                        lead().frame(width: sizes.leadBox)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(title).font(sizes.text.rowTitle).foregroundStyle(.ink).lineLimit(open ? nil : lines)
                                .multilineTextAlignment(.leading).fixedSize(horizontal: false, vertical: true)
                            if let line, !line.isEmpty {
                                Text(line).font(sizes.text.footnote).foregroundStyle(.inkSecond).lineLimit(2)
                                    .multilineTextAlignment(.leading)
                            }
                            if let activity, !open {
                                Label(activity, systemImage: "sparkles")
                                    .font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.inkSecond)
                                    .multilineTextAlignment(.leading)
                                if let text = preview?.split(whereSeparator: \.isNewline).first {
                                    let snippet = String(text.prefix(240))
                                    let parsed = try? AttributedString(markdown: snippet, options: .init(interpretedSyntax: .inlineOnly))
                                    Text(parsed.map { String($0.characters) } ?? snippet)
                                        .font(sizes.text.footnote).foregroundStyle(.ink).lineLimit(2).multilineTextAlignment(.leading)
                                }
                            }
                        }
                        Spacer(minLength: 4)
                        mark
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(tap == .none)
                accessory()
            }
            .padding(.vertical, 10)
            .opacity(dim ? 0.55 : 1)
            if open {
                opened().padding(.bottom, 12).transition(Island.reveal)
            }
        }
        .padding(.horizontal, 12)
        .clipped()
        .accessibilityHint(hint)
    }

    @ViewBuilder private var mark: some View {
        switch tap {
        case .none: EmptyView()
        case .page: Image(systemName: "chevron.right").font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.inkQuiet)
        case .expand:
            Image(systemName: "chevron.down").font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.inkQuiet)
                .rotationEffect(.degrees(open ? 180 : 0))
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
        title: String, line: String?, activity: String? = nil, preview: String? = nil, lines: Int = 2, tap: RowTap, open: Bool = false, dim: Bool = false,
        action: @escaping () -> Void = {},
        @ViewBuilder lead: @escaping () -> Lead, @ViewBuilder opened: @escaping () -> Opened
    ) {
        self.init(
            title: title, line: line, activity: activity, preview: preview, lines: lines, tap: tap, open: open, dim: dim, action: action, lead: lead,
            accessory: { EmptyView() }, opened: opened)
    }
}

extension IslandRow where Opened == EmptyView {
    init(
        title: String, line: String?, lines: Int = 2, tap: RowTap, dim: Bool = false, action: @escaping () -> Void = {},
        @ViewBuilder lead: @escaping () -> Lead, @ViewBuilder accessory: @escaping () -> Accessory
    ) {
        self.init(title: title, line: line, lines: lines, tap: tap, dim: dim, action: action, lead: lead, accessory: accessory, opened: { EmptyView() })
    }
}

/// Rows on one card: a hairline between two rows, none above the first.
struct IslandList<Item: Identifiable, Row: View>: View {
    @Environment(\.sizes) private var sizes
    var items: [Item]
    @ViewBuilder var row: (Item) -> Row

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(items.enumerated()), id: \.element.id) { index, item in
                if index > 0 {
                    Rectangle().fill(.inkQuiet.opacity(0.35)).frame(height: 0.5).padding(.leading, 12 + sizes.leadBox + sizes.gap)
                }
                row(item)
            }
        }
        .islandCard()
    }
}

extension View {
    /// The one card every list and panel stands on.
    func islandCard() -> some View { modifier(IslandCard()) }
}

struct IslandCard: ViewModifier {
    @Environment(\.sizes) private var sizes
    func body(content: Content) -> some View {
        content
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(.card, in: RoundedRectangle(cornerRadius: sizes.cardRadius, style: .continuous))
            .cardShadow()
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

    private var folded: Bool { IslandNav.shared.isOpen("island:fold:" + id) != startsFolded }

    var body: some View {
        VStack(alignment: .leading, spacing: sizes.gap) {
            HStack(spacing: 8) {
                Button {
                    IslandNav.shared.flip("island:fold:" + id)
                } label: {
                    HStack(alignment: .center, spacing: sizes.gap) {
                        if let tile { TileView(tile: tile, size: .row) }
                        Text(title).font(sizes.font(.headline, weight: .bold)).foregroundStyle(.ink).lineLimit(1)
                        if let count { Text(count).font(sizes.font(.headline)).foregroundStyle(.inkSecond) }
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
            .padding(.horizontal, 12)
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

/// One project as the panel and the tabs see it.
struct IslandProject: Identifiable, Equatable {
    var id: String
    /// Its own name, without the projects above it: "EU AI Act compliance".
    var name: String
    var tile: Tile?
    var important: Bool
    /// How the count is said: "3 tasks", "2 new".
    var counted: String

    static func key(_ id: String) -> String { id == OpenTasksPage.noProject ? TodayKinds.unfiled : id }

    static func options(tasks: OpenTasksPage, updates: UpdatesPage, tab: IslandTab, feed: IslandUpdateFeed? = nil) -> [Self] {
        var options: [Self] = []
        var seen: Set<String> = []
        let groups = tasks.everything
        let rows = updates.groups.flatMap(\.rows)
        for group in groups {
            let id = key(group.id)
            guard seen.insert(id).inserted else { continue }
            options.append(
                Self(
                    id: id, name: short(group.name), tile: group.tile, important: group.stripe.flag != nil,
                    counted: tab == .tasks ? "\(group.rows.count) open" : "Nothing new"))
        }
        let indices = Dictionary(uniqueKeysWithValues: options.indices.map { (options[$0].id, $0) })
        for row in rows {
            let id = key(row.id)
            let count = (row.items + row.earlier).filter { !$0.read }.count
            let line = count == 0 ? "Nothing new" : "\(count) new"
            if let index = indices[id] {
                if tab == .updates { options[index].counted = line }
            } else if seen.insert(id).inserted {
                options.append(
                    Self(
                        id: id, name: short(row.name), tile: row.tile, important: row.stripe.flag != nil,
                        counted: tab == .tasks ? "0 open" : line))
            }
        }
        for group in feed?.groups ?? [] {
            let count = group.entries.reduce(0) { $0 + $1.runs.count }
            guard count > 0 else { continue }
            let activity = count == 1 ? "1 agent update" : "\(count) agent updates"
            if let index = options.firstIndex(where: { $0.id == group.id }) {
                if tab == .updates { options[index].counted = options[index].counted == "Nothing new" ? activity : options[index].counted + " · " + activity }
            } else {
                options.append(
                    Self(id: group.id, name: short(group.name), tile: group.tile, important: group.important, counted: tab == .updates ? activity : "0 open"))
            }
        }
        return options
    }

    /// "Reflection › Security › EU AI Act compliance" as its own name.
    static func short(_ name: String) -> String {
        name.components(separatedBy: " › ").last ?? name
    }
}

/// Which projects a tab shows: the important ones (flagged), or all.
enum IslandScope: String, CaseIterable { case important, all }

/// The projects, as a summary and the tab's filter: important or all, and
/// an optional selection shared by Tasks and Updates.
struct IslandProjectsPanel: View {
    @Environment(\.sizes) private var sizes
    var projects: [IslandProject]
    @Binding var scope: IslandScope
    @Binding var picked: Set<String>

    var body: some View {
        let shown = scope == .important ? projects.filter(\.important) : projects
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 6) {
                Text("Filter projects").font(sizes.font(.headline, weight: .bold)).foregroundStyle(.ink)
                Spacer(minLength: 4)
                GlassEffectContainer(spacing: 4) {
                    HStack(spacing: 4) {
                        scopeChip(.important, "Important")
                        scopeChip(.all, "All")
                    }
                }
            }
            Text("Applies to Tasks and Updates.").font(sizes.text.footnote).foregroundStyle(.inkSecond)
            if shown.isEmpty {
                Text(scope == .important ? "No project is flagged. Flag one on its page." : "No projects.")
                    .font(sizes.text.footnote).foregroundStyle(.inkSecond)
            } else {
                LazyVGrid(columns: [GridItem(.adaptive(minimum: 150 * sizes.scale), spacing: 8)], alignment: .leading, spacing: 8) {
                    ForEach(shown) { cell($0) }
                }
            }
        }
        .padding(12)
        .islandCard()
    }

    private func scopeChip(_ value: IslandScope, _ title: String) -> some View {
        Button {
            withAnimation(.snappy) {
                scope = value
                picked.removeAll()
            }
        } label: {
            Text(title).font(sizes.text.footnote.weight(scope == value ? .semibold : .regular)).foregroundStyle(.ink)
                .padding(.horizontal, 10).padding(.vertical, 5).contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .glassEffect(scope == value ? .regular.tint(TodayLook.ink.color.opacity(0.22)).interactive() : .regular.interactive(), in: Capsule())
    }

    private func cell(_ project: IslandProject) -> some View {
        let on = picked.contains(project.id)
        return Button {
            withAnimation(.snappy) {
                if on { picked.remove(project.id) } else { picked.insert(project.id) }
            }
        } label: {
            HStack(spacing: 8) {
                if let tile = project.tile { TileView(tile: tile, size: .row) }
                VStack(alignment: .leading, spacing: 1) {
                    Text(project.name).font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.ink).lineLimit(1)
                    Text(project.counted).font(sizes.text.footnote).foregroundStyle(.inkSecond).lineLimit(1)
                }
                Spacer(minLength: 0)
                if on { Image(systemName: "checkmark").accessibilityHidden(true) }
            }
            .padding(8)
            .background(
                on ? AnyShapeStyle(TodayLook.ink.color.opacity(0.14)) : AnyShapeStyle(.inkQuiet.opacity(0.10)),
                in: RoundedRectangle(cornerRadius: 10, style: .continuous)
            )
            .overlay(RoundedRectangle(cornerRadius: 10, style: .continuous).strokeBorder(on ? TodayLook.ink.color.opacity(0.5) : .clear, lineWidth: 1))
            .contentShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(on ? .isSelected : [])
        .accessibilityHint(on ? "Remove from the filter for Tasks and Updates" : "Select for Tasks and Updates")
    }
}

/// A head's quiet line and title for every tab: the tab's name, one line.
struct IslandHeader<Trailing: View>: View {
    @Environment(\.sizes) private var sizes
    var title: String
    var line: String?
    @ViewBuilder var trailing: () -> Trailing

    var body: some View {
        HStack(alignment: .center, spacing: 8) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(sizes.text.pageTitle).foregroundStyle(.ink).accessibilityAddTraits(.isHeader)
                if let line { Text(line).font(sizes.text.body).foregroundStyle(.inkSecond).lineLimit(1) }
            }
            Spacer(minLength: 6)
            trailing()
        }
        .padding(.horizontal, 12)
    }
}

extension IslandHeader where Trailing == EmptyView {
    init(title: String, line: String?) { self.init(title: title, line: line) { EmptyView() } }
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
                    HStack(spacing: 4) {
                        if back != nil { Image(systemName: "chevron.left").font(sizes.text.footnote.weight(.bold)) }
                        Text(place ?? words.back).font(sizes.text.footnote.weight(.semibold)).lineLimit(1)
                    }
                    .foregroundStyle(.inkSecond)
                    .padding(.horizontal, 10).padding(.vertical, 5).contentShape(Capsule())
                }
                .buttonStyle(.plain)
                .glassEffect(.regular.interactive(), in: Capsule())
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
                    Text(title).font(sizes.font(.title3, weight: .bold)).foregroundStyle(.ink)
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
