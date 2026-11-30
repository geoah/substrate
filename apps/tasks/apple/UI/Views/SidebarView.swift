import SubstrateCore
import SubstrateRuntime
import SubstrateScreens
import SubstrateUI
import SwiftUI
import TasksCore

/// The lists column. On a phone (Lists): search, the pinned groups, then a
/// section per group kind, headed by its label with its full reference
/// under it, listing the groups with open tasks, the tasks in no group,
/// those whose group is gone, and how many more hold nothing open. With the
/// App menu (iPad, Mac) it opens with Needs you, Suggestions and No date,
/// shows each kind's busiest groups with "All N…", and ends in Settings.
/// The app's own task lists are dragged to reorder among the lists beside
/// them. A list inside another is one line indented under it, with no
/// hairline among them, and a list with lists inside ends in its count and
/// the chevron that shows or hides them.
struct SidebarView: View {
    @Environment(TasksShell.self) private var shell
    @ScaledMetric(relativeTo: .body) private var indentStep = 20
    @ScaledMetric(relativeTo: .body) private var nestedIcon = 20
    @ScaledMetric(relativeTo: .footnote) private var chevronWidth = 14
    let sidebar: SidebarPresentation
    let link: LinkPresentation<TasksPresentation>
    let app: TasksPresentation
    var menu: AppMenuPresentation?
    let select: (ListSelection) -> Void
    @State private var naming: ListNaming?
    @State private var search = ""
    @State private var opened: Set<String> = []

    enum Item: Hashable {
        case list(ListSelection)
        case settings
    }

    var body: some View {
        List(selection: menu == nil ? nil : selection) {
            if menu != nil {
                Section {
                    ForEach(sidebar.fixed) { row in rowView(row) }
                }
            }
            if !sidebar.pinned.isEmpty, matching(sidebar.pinned).count > 0 {
                Section(sidebar.pinnedTitle) {
                    ForEach(matching(sidebar.pinned)) { row in rowView(row) }
                }
            }
            ForEach(sidebar.sections) { section in
                Section {
                    let shown = rows(of: section)
                    let joined = Set(zip(shown, shown.dropFirst()).filter { search.isEmpty && $0.1.depth > 0 }.map(\.0.id))
                    ForEach(shown) { row in
                        let inside = search.isEmpty && row.depth > 0
                        sectionRow(row, nested: search.isEmpty)
                            .listRowSeparator(inside ? .hidden : .automatic, edges: .top)
                            .listRowSeparator(joined.contains(row.id) ? .hidden : .automatic, edges: .bottom)
                            // One line, as tight as a 44-point target allows.
                            .listRowInsets(.vertical, inside ? 4 : nil)
                    }
                    .onMove(perform: section.reorders ? { from, to in reorder(shown, from, to) } : nil)
                    if menu != nil, let all = section.all, !opened.contains(section.id), search.isEmpty {
                        Button(all) { opened.insert(section.id) }
                            .foregroundStyle(.secondary)
                    } else if menu == nil, let more = section.more, !opened.contains(section.id), search.isEmpty {
                        Button {
                            opened.insert(section.id)
                        } label: {
                            HStack {
                                Text(more).foregroundStyle(.secondary)
                                Spacer()
                                Image(systemName: "chevron.down").font(.footnote.weight(.semibold)).foregroundStyle(Color.secondary.opacity(0.6))
                            }
                        }
                    }
                    if section.reorders, let noLists = sidebar.noLists {
                        Text(noLists).font(.footnote).foregroundStyle(.secondary)
                    }
                } header: {
                    VStack(alignment: .leading, spacing: 1) {
                        Text(section.title)
                        ReferenceText(reference: section.reference).textCase(nil)
                    }
                }
            }
            if !matching(sidebar.ungrouped).isEmpty {
                Section(sidebar.ungroupedTitle) {
                    ForEach(matching(sidebar.ungrouped)) { row in rowView(row) }
                }
            }
            if let settings = menu?.sections.first(where: { $0.id == TasksMenu.settings }) {
                Section {
                    Label(settings.title, systemImage: TasksSymbols.symbol(settings.symbol))
                        .tag(Item.settings)
                }
            }
        }
        .navigationTitle(sidebar.title)
        .searching($search, prompt: sidebar.search, if: menu == nil)
        .safeAreaInset(edge: .top) {
            Notices(link: link, app: app)
                .padding(.horizontal)
        }
        .scrollContentBackground(menu == nil ? .hidden : .automatic)
        .background { if menu == nil { TasksSymbols.screen } }
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button {
                    naming = ListNaming(id: nil, name: "")
                } label: {
                    Label(sidebar.newList, systemImage: "folder.badge.plus")
                }
            }
        }
        .refreshable { shell.send(.refresh) }
        .listNaming($naming, words: sidebar.naming)
        // A list inside another is one line of 44 points, under the
        // system's taller default.
        .environment(\.defaultMinListRowHeight, 44)
        .onKeyPress(keys: [.leftArrow, .rightArrow]) { press in disclose(right: press.key == .rightArrow) }
    }

    /// Right shows the lists inside the chosen list and Left hides them, as
    /// a keyboard does in an outline.
    private func disclose(right: Bool) -> KeyPress.Result {
        guard case let .group(path)? = sidebar.selected,
            let row = sidebar.sections.flatMap(\.rows).first(where: { $0.id == path }), let expanded = row.expanded, expanded != right
        else { return .ignored }
        shell.send(.setExpanded(path, right))
        return .handled
    }

    /// A section's rows as this column shows them: what search matches,
    /// every group named with what it is inside; else, wide, the busiest
    /// until "All" is chosen; on a phone, those with open tasks, and the
    /// rest once "more" is.
    private func rows(of section: GroupSection) -> [SidebarRow] {
        if !search.isEmpty { return matching(section.searchable) }
        let open = opened.contains(section.id)
        if menu != nil { return open ? section.rows + section.quiet : Array(section.rows.prefix(section.busiest)) }
        return open ? section.rows + section.quiet : section.rows
    }

    private func matching(_ rows: [SidebarRow]) -> [SidebarRow] {
        let query = search.trimmingCharacters(in: .whitespaces)
        guard !query.isEmpty else { return rows }
        return rows.filter { $0.title.localizedCaseInsensitiveContains(query) }
    }

    /// A list dropped among the rows beside it, under the same list: after
    /// those of them that are lists above where it landed.
    private func reorder(_ siblings: [SidebarRow], _ from: IndexSet, _ to: Int) {
        guard let source = from.first, let id = siblings[source].listID else { return }
        let above = siblings.indices.filter { $0 != source && $0 < to && siblings[$0].listID != nil && siblings[$0].parent == siblings[source].parent }
        shell.send(.reorderList(id, to: above.count))
    }

    /// A group's row in its section, with its menu: indented under the list
    /// it sits in while the section draws its tree; search names each by
    /// its path at the top level.
    private func sectionRow(_ row: SidebarRow, nested: Bool) -> some View {
        rowView(row, nested: nested).contextMenu {
            if let inside = row.newListInside, let id = row.listID {
                Button(inside, systemImage: "folder.badge.plus") {
                    naming = ListNaming(id: nil, name: "", inside: id, note: row.insideNote)
                }
            }
            actions(row.actions, of: row)
        }
    }

    private var selection: Binding<Item?> {
        Binding(
            get: {
                if menu?.selected == TasksMenu.settings { return .settings }
                return sidebar.selected.map(Item.list)
            },
            set: { item in
                switch item {
                case .settings?: shell.send(.select(section: TasksMenu.settings))
                case let .list(selection)?:
                    shell.send(.select(section: selection == .needsYou ? TasksMenu.needsYou : TasksMenu.lists))
                    select(selection)
                case nil: break
                }
            })
    }

    @ViewBuilder
    private func rowView(_ row: SidebarRow, nested: Bool = false) -> some View {
        // A list inside another is one line: a smaller icon, its name, and
        // its status beside the name where it says something.
        let inside = nested && row.depth > 0
        let label = Label {
            VStack(alignment: .leading, spacing: 1) {
                if inside, let detail = row.detail, !detail.isEmpty {
                    Text("\(Text(row.title).foregroundStyle(Color.primary))  \(Text(detail).font(.footnote).foregroundStyle(Color.secondary))")
                } else {
                    Text(row.title).foregroundStyle(Color.primary)
                }
                if !inside, let detail = row.detail, !detail.isEmpty {
                    if KindReference(detail) != nil {
                        ReferenceText(reference: detail)
                    } else {
                        // The secondary colour itself: a button would tint
                        // the secondary style.
                        Text(detail).font(.caption).foregroundStyle(Color.secondary)
                    }
                }
            }
        } icon: {
            Image(systemName: TasksSymbols.symbol(row.symbol))
                .font(inside ? .system(size: nestedIcon * 0.65) : nil)
                .foregroundStyle(Color.brandAccent)
        }
        .padding(.leading, nested ? CGFloat(row.indent) * min(indentStep, 28) : 0)
        // The hairline under lists inside another starts at that list's
        // name, where the label's own would start at theirs.
        .alignmentGuide(.listRowSeparatorLeading) { $0[.listRowSeparatorLeading] - (inside ? CGFloat(row.indent) * min(indentStep, 28) : 0) }
        if menu == nil {
            let folds = nested && row.expanded != nil
            // A button tints what it holds, so the count is drawn here,
            // grey, rather than as the row's badge.
            let main = Button {
                select(row.selection)
            } label: {
                HStack {
                    label
                    Spacer()
                    if row.pinned { Image(systemName: "pin").font(.caption).foregroundStyle(.secondary) }
                    if !folds {
                        if row.open > 0 { Text(row.open, format: .number).foregroundStyle(Color.secondary) }
                        Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(Color.secondary.opacity(0.6))
                    }
                }
                .contentShape(.rect)
            }
            .accessibilityValue(row.openWords)
            if let expanded = row.expanded, folds {
                // Two controls in one row: each takes only its own taps.
                HStack(spacing: 4) {
                    main.buttonStyle(.plain)
                    fold(row, expanded)
                }
            } else {
                main
            }
        } else {
            HStack(spacing: 4) {
                // One element, the selectable row, so VoiceOver selects it as
                // a tap does.
                label
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .accessibilityElement(children: .combine)
                    .accessibilityValue(row.openWords)
                    .accessibilityAddTraits(.isButton)
                if nested, let expanded = row.expanded { fold(row, expanded) }
            }
            .badge(nested && row.expanded != nil ? 0 : row.open)
            .tag(Item.list(row.selection))
        }
    }

    /// A list's count with the chevron that shows or hides the lists inside
    /// it, "3 ⌄", in the accent where a plain row's chevron is grey.
    private func fold(_ row: SidebarRow, _ expanded: Bool) -> some View {
        Button {
            shell.send(.setExpanded(row.id, !expanded))
        } label: {
            HStack(spacing: 6) {
                if row.open > 0 { Text(row.open, format: .number).foregroundStyle(Color.secondary) }
                Image(systemName: expanded ? "chevron.down" : "chevron.right")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color.brandAccent)
                    .frame(width: chevronWidth)
            }
            .frame(minWidth: 44, alignment: .trailing)
            // Its taps reach the row's height without making the row taller.
            .padding(.vertical, 12)
            .contentShape(.rect)
            .padding(.vertical, -12)
        }
        .buttonStyle(.borderless)
        .accessibilityLabel(row.disclosure ?? "")
        .accessibilityValue(row.disclosureState ?? "")
    }

    @ViewBuilder
    private func actions(_ actions: [ActionButton<ListAction>], of row: SidebarRow) -> some View {
        ForEach(actions, id: \.self) { action in
            switch action.action {
            case let .rename(id):
                Button(action.title) { naming = ListNaming(id: id, name: row.name ?? row.title) }
            case let .delete(id):
                Button(action.title, role: .destructive) { shell.send(.deleteList(id)) }
            }
        }
    }
}

extension View {
    /// Search on a phone's Lists; the wide sidebar shows each kind's
    /// busiest groups and "All N…" instead.
    @ViewBuilder
    func searching(_ text: Binding<String>, prompt: String, if on: Bool) -> some View {
        if on { searchable(text: text, prompt: prompt) } else { self }
    }
}

/// A full reference on a line of its own: the secondary colour, and a line
/// broken only after a `/`.
struct ReferenceText: View {
    let reference: String

    var body: some View {
        Text(reference.replacingOccurrences(of: "/", with: "/\u{200B}"))
            .font(.caption2.monospaced())
            .foregroundStyle(Color.secondary)
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityLabel(reference)
    }
}

/// A list being named: a new one, inside the list `inside` names where it
/// names one, or one renamed. What is typed is the field's until it is sent.
struct ListNaming: Identifiable, Equatable {
    var id: String?
    var name: String
    var inside: String?
    /// What the question says of where a new list inside another goes.
    var note: String?
}

extension View {
    func listNaming(_ naming: Binding<ListNaming?>, words: ListNamingWords) -> some View {
        modifier(ListNamingAlert(naming: naming, words: words))
    }
}

/// The question that names a list, in the presentation's words.
private struct ListNamingAlert: ViewModifier {
    @Environment(TasksShell.self) private var shell
    @Binding var naming: ListNaming?
    let words: ListNamingWords

    func body(content: Content) -> some View {
        content.alert(
            naming?.id == nil ? words.newTitle : words.renameTitle, isPresented: Binding(get: { naming != nil }, set: { if !$0 { naming = nil } })
        ) {
            TextField(words.field, text: Binding(get: { naming?.name ?? "" }, set: { naming?.name = $0 }))
            Button(words.cancel, role: .cancel) { naming = nil }
            Button(naming?.id == nil ? words.add : words.rename) {
                guard let naming else { return }
                if let id = naming.id {
                    shell.send(.renameList(id, to: naming.name))
                } else if let inside = naming.inside {
                    shell.send(.createListInside(inside, name: naming.name))
                } else {
                    shell.send(.createList(naming.name))
                }
                self.naming = nil
            }
        } message: {
            Text(naming?.note ?? words.message)
        }
    }
}
