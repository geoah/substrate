import SwiftUI
import TodayCore

// The island's components (proposal 112). Every tab and page is made of
// these, and nothing else draws a row, a group or a head:
//
// - `IslandHeader`: a tab's or a page's head on the ground.
// - `IslandProjectMenu`: the one compact project filter of Tasks and Updates.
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

    @Environment(IslandNav.self) private var envNav: IslandNav?
    private var nav: IslandNav { envNav ?? IslandNav.shared }
    private var folded: Bool { nav.isOpen("island:fold:" + id) != startsFolded }

    var body: some View {
        VStack(alignment: .leading, spacing: sizes.gap) {
            HStack(spacing: 8) {
                Button {
                    nav.flip("island:fold:" + id)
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

/// Which projects a tab shows when none is picked.
enum IslandScope: String, CaseIterable {
    case important, all, noProject, closed

    var label: String {
        switch self {
        case .important: "Important projects"
        case .all: "All projects"
        case .noProject: "On no project"
        case .closed: "Closed projects"
        }
    }
}

/// The one project filter of Tasks and Updates, as a compact menu: the scope
/// ("Important projects") or the project picked, with a one-tap clear.
struct IslandProjectMenu: View {
    @Environment(\.sizes) private var sizes
    var projects: [IslandProjectOption]
    var tab: IslandProjectTab
    @Binding var scope: IslandScope
    @Binding var selectedProject: String?
    var browseAll: () -> Void

    private var picked: IslandProjectOption? {
        guard let id = selectedProject else { return nil }
        return projects.first { $0.id == id }
    }

    var body: some View {
        HStack(spacing: 6) {
            Menu {
                menuItems
            } label: {
                pill
            }
            .buttonStyle(.plain)
            .menuIndicator(.hidden)
            .fixedSize()
            if selectedProject != nil {
                Button {
                    withAnimation(.snappy) { selectedProject = nil }
                } label: {
                    Image(systemName: "xmark").font(sizes.text.footnote.weight(.bold)).foregroundStyle(.inkSecond)
                        .padding(8).contentShape(Circle())
                }
                .buttonStyle(.plain)
                .glassEffect(.regular.interactive(), in: Circle())
                .accessibilityLabel("Clear project filter")
            }
        }
    }

    @ViewBuilder private var pill: some View {
        HStack(spacing: 6) {
            if let picked {
                if let tile = picked.tile { TileView(tile: tile, size: .row) }
                Text(picked.name).font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.ink).lineLimit(1)
            } else if selectedProject != nil {
                Text("Project").font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.ink)
            } else {
                Text(scope.label).font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.ink).lineLimit(1)
            }
            Image(systemName: "chevron.down").font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.inkQuiet)
        }
        .padding(.horizontal, 10).padding(.vertical, 6)
        .contentShape(Capsule())
        .glassEffect(
            selectedProject != nil ? .regular.tint(TodayLook.ink.color.opacity(0.22)).interactive() : .regular.interactive(), in: Capsule())
    }

    @ViewBuilder private var menuItems: some View {
        let ranked = projects.filter { $0.id != TodayKinds.unfiled && $0.active }
        let flagged = ranked.filter(\.important)
        let others = ranked.filter { !$0.important }
        Button {
            choose(nil, .important)
        } label: {
            check("Important projects", selectedProject == nil && scope == .important)
        }
        Button {
            choose(nil, .all)
        } label: {
            check("All projects", selectedProject == nil && scope == .all)
        }
        if !ranked.isEmpty {
            Divider()
            ForEach(flagged + others) { project in
                Button {
                    choose(project.id, scope)
                } label: {
                    check(project.counted.isEmpty ? project.name : "\(project.name), \(project.counted)", selectedProject == project.id)
                }
            }
        }
        Divider()
        Button {
            choose(nil, .noProject)
        } label: {
            check("On no project", selectedProject == nil && scope == .noProject)
        }
        if projects.contains(where: { !$0.active }) {
            Button {
                choose(nil, .closed)
            } label: {
                check("Closed with open work", selectedProject == nil && scope == .closed)
            }
        }
        Divider()
        Button("Browse all projects\u{2026}", action: browseAll)
    }

    @ViewBuilder private func check(_ title: String, _ on: Bool) -> some View {
        if on { Label(title, systemImage: "checkmark") } else { Text(title) }
    }

    private func choose(_ project: String?, _ value: IslandScope) {
        withAnimation(.snappy) {
            selectedProject = project
            scope = value
        }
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
