import SubstrateUI
import SwiftUI
import TodayCore

/// Every open task, as a page: the lines that open the two lists the day
/// does not draw (what is not with the owner now, the suggested tasks), a
/// field that narrows the tasks as it is typed in, the filter as one line
/// that opens its list in place, and the tasks grouped by project. A project's head opens the project; a task's words
/// open the task, and its tick finishes it, after the countdown every tick
/// has. While something is typed the list is every open task that matches,
/// whatever the filter, so the filter steps aside. What is typed is the
/// view's alone: nothing is sent for it.
struct OpenTasksPageView: View {
    var page: OpenTasksPage

    @State private var typed: String

    /// What keeps the filter's list open or closed.
    static let filterID = "door:opentasks:show"

    /// - Parameter typed: what stands in the field at first, for a drawing.
    init(page: OpenTasksPage, typed: String = "") {
        self.page = page
        _typed = State(initialValue: typed)
    }

    private var searching: Bool { !typed.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    var body: some View {
        PageTitle(icon: .glyph(.task), title: page.title)
        // The page's first lines, over its field: each stands for a page of its own.
        if !page.lines.isEmpty { PageLines(lines: page.lines) }
        SearchFieldView(field: page.search, text: $typed)
        if !searching { FilterDoor(door: page.filter, id: Self.filterID) }
        let groups = page.shown(typed: typed)
        if groups.isEmpty {
            if let words = searching ? page.search.none : page.empty { PageText(words, quiet: true) }
        } else {
            ForEach(groups) { OpenTasksGroupView(group: $0).transition(.arrive) }
        }
    }
}

/// One project's open tasks: its head, which opens the project, and its
/// tasks under it, parted by hairlines, on the page's own card and in no
/// bed of their own. Every line of the page stands on the grid of a list
/// on a card (`PaneSizes.CardList`): a flag's stripe at the card's edge,
/// the project's tile after it, and every name, a project's and a task's,
/// on one edge after the tile's room. The tasks on no project have a head
/// that opens nothing.
struct OpenTasksGroupView: View {
    @Environment(\.sizes) private var sizes
    var group: OpenTasksPage.Group
    @Environment(\.pane) private var pane
    @Environment(PaneViewState.self) private var state

    /// What keeps a project's tasks folded: a project's group is open until its head is tapped.
    static func foldID(_ id: String) -> String { "opentasks:fold:" + id }
    private var folded: Bool { state.isOpen(Self.foldID(group.id)) }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            // The head folds the project's tasks in place; its page is in the head's menu.
            Button {
                state.toggle(Self.foldID(group.id))
            } label: {
                head.contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityValue(group.stripe.spoken)
            .accessibilityHint(folded ? "Shows its tasks" : "Hides its tasks")
            .contextMenu {
                if let route = group.opens { Button("Open the project") { pane.open(route) } }
            }
            if !folded {
                ForEach(group.rows) { OpenTaskRowView(row: $0) }.transition(.opacity)
            }
        }
    }

    private var head: some View {
        HStack(alignment: .center, spacing: 0) {
            // The tile's room is kept where there is no tile, so every name starts on one edge.
            ZStack {
                if let tile = group.tile { TileView(tile: tile, size: .row) }
            }
            .frame(width: sizes.leadBox)
            .padding(.trailing, sizes.list.gap)
            Text(group.name).font(sizes.text.rowTitle).foregroundStyle(.ink).multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
            if let pill = group.pill { PillView(pill).padding(.leading, 8) }
            if folded { Text("\(group.rows.count)").font(sizes.text.rowTitle).foregroundStyle(.inkSecond).padding(.leading, 8) }
            Spacer(minLength: 4)
            // It folds in place: down while folded, up while open, in the column a task's tick is in.
            RowChevron(turn: folded ? .closed : .open).frame(width: sizes.target)
        }
        .stripe(group.stripe, inset: 4, room: sizes.list.stripeRoom)
        .padding(.leading, group.stripe.flag == nil ? sizes.list.stripeRoom : 0)
        .frame(minHeight: sizes.target)
    }
}

/// One open task on the page. It is a task's row, as Next's are
/// (`TaskRowLine`): the task's mark (the assistant's on a suggested one),
/// its name, cut at two lines, in a row's own type; one line of why or
/// when where there is either, two lines at most; and its tick at the
/// middle of the name's first line. Its project is its group's head, so
/// the row does not say it again. Its flag's stripe is at the card's edge,
/// where its project's is, and its words start where its project's name
/// does. A long press opens its menu.
struct OpenTaskRowView: View {
    var row: OpenTasksPage.Row

    @Environment(\.pane) private var pane

    var body: some View {
        TaskRowLine(
            icon: .glyph(row.suggested ? .moss : .task), title: row.title, context: row.context, line: row.line, pill: row.pill,
            stripe: row.stripe, tick: row.tick, menu: row.menu, value: row.suggested ? Row.suggestedTask : ""
        ) {
            pane.open(row.opens)
        }
        .rowLine()
    }
}
