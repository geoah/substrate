import SubstrateUI
import SwiftUI
import TodayCore

/// Every open task, as a page: a field that narrows them as it is typed
/// in, the filter as one line that opens its list in place, and the tasks
/// grouped by project. A project's head opens the project; a task's words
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

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let route = group.opens {
                Button {
                    pane.open(route)
                } label: {
                    head.contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityValue(group.stripe.spoken)
                .accessibilityHint("Opens its page")
            } else {
                head.accessibilityAddTraits(.isHeader)
            }
            ForEach(group.rows) { OpenTaskRowView(row: $0) }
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
            Spacer(minLength: 4)
            // It opens a page: the arrow right, in the column a task's tick is in.
            if group.opens != nil { RowChevron(turn: .page).frame(width: sizes.target) }
        }
        .stripe(group.stripe, inset: 4, room: sizes.list.stripeRoom)
        .padding(.leading, group.stripe.flag == nil ? sizes.list.stripeRoom : 0)
        .frame(minHeight: sizes.target)
    }
}

/// One open task on the page: its name, cut at two lines, one line of why
/// or when where there is either, and its tick at the middle of the name's
/// first line. Its flag's stripe is at the card's edge, where its
/// project's is, and its words start where its project's name does. A
/// suggested task is the same line with the assistant's mark before its
/// words, in the column its project's tile has. A long press on either
/// opens its menu.
struct OpenTaskRowView: View {
    @Environment(\.sizes) private var sizes
    var row: OpenTasksPage.Row

    @Environment(PaneViewState.self) private var state
    @Environment(\.pane) private var pane

    /// Finished a moment ago and not yet written: crossed out, and a tap on its tick still takes it back.
    private var struck: Bool { state.phase("task:" + row.id) == .settled }

    var body: some View {
        HStack(alignment: .top, spacing: sizes.row.controlGap) {
            Button {
                pane.open(row.opens)
            } label: {
                VStack(alignment: .leading, spacing: sizes.row.textGap) {
                    Text(row.title)
                        .font(sizes.text.bodyStrong)
                        .foregroundStyle(struck ? AnyShapeStyle(.inkSecond) : AnyShapeStyle(.ink))
                        .strikethrough(struck)
                        .lineLimit(2)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                    if let context = row.context {
                        Text(context).font(sizes.text.footnote).foregroundStyle(.inkSecond).lineLimit(1)
                    }
                    if let line = row.line {
                        Text(line).font(sizes.text.footnote).foregroundStyle(.inkSecond).lineLimit(1)
                    }
                    if let pill = row.pill { PillView(pill).padding(.top, 3) }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityValue([row.suggested ? Row.suggestedTask : "", row.stripe.spoken].filter { !$0.isEmpty }.joined(separator: ", "))
            .accessibilityHint("Opens its page")
            .rowActions(row.menu)
            Text(verbatim: "H")
                .font(sizes.text.bodyStrong)
                .hidden()
                .frame(width: sizes.target)
                // While a choice of the line's menu waits to be taken back, it waits here, in the tick's place.
                .overlay { PaneButton(state.ticking(row.tick, menu: row.menu), small: true) }
        }
        .padding(.leading, sizes.leadBox + sizes.list.gap)
        // The assistant's mark, at the middle of the name's first line, where a task's line keeps the room empty.
        .overlay(alignment: .topLeading) {
            if row.suggested {
                Text(verbatim: "H")
                    .font(sizes.text.bodyStrong)
                    .hidden()
                    .frame(width: sizes.leadBox)
                    .overlay { GlyphView(glyph: .moss, size: .row) }
                    .accessibilityHidden(true)
            }
        }
        .padding(.vertical, sizes.gap)
        .stripe(row.stripe, inset: 6, room: sizes.list.stripeRoom)
        .padding(.leading, row.stripe.flag == nil ? sizes.list.stripeRoom : 0)
        .frame(minHeight: sizes.target)
        .rowLine()
        .rowMenu(row.menu)
    }
}
