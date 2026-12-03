import SubstrateUI
import SwiftUI
import TodayCore

// The suggested tasks' page: a card that names the page and holds its
// filter, then one row a suggestion on the ground, in groups, as the
// day's rows are, and one Save fixed at the bottom.

/// The suggested tasks, as a page. A row opens in place to what it holds;
/// nothing is chosen until the owner chooses, and the page's one Save
/// writes exactly what was chosen.
struct SuggestedPageView: View {
    var page: SuggestedPage

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            PageTitle(icon: .glyph(.moss), title: page.title)
            // How the page is answered, said once, here: the bar at its bottom says only what its Save will do.
            if let hint = page.hint { PageText(hint, quiet: true) }
            if let filter = page.filter { FilterDoor(door: filter, id: Self.filterID) }
            if let empty = page.empty { PageText(empty, quiet: true) }
        }
        .card()
        ForEach(page.groups) { SuggestedGroupView(group: $0) }
    }

    /// What keeps the filter's list open or closed.
    static let filterID = "door:suggested:project"
}

/// One group of suggestions: its head, which says what the group is and
/// how many it holds, the button that takes the assistant's answer for
/// all of them, and its rows. The group the assistant would drop is closed
/// until its head is pressed, and draws nothing under it until then. The
/// head stands on the grid of the rows under it, as "Next" does over its
/// rows in the day: its words start where a row's glyph does, and what
/// ends it (its count, its arrow) ends where a row's arrow does.
struct SuggestedGroupView: View {
    @Environment(\.sizes) private var sizes
    var group: SuggestedPage.Group

    @Environment(PaneViewState.self) private var state

    private var shown: Bool { !group.closed || state.isOpen(group.id) }

    /// From the list's edge to the head's words, and from what ends the head to the list's other edge.
    private var edges: EdgeInsets {
        EdgeInsets(top: 0, leading: sizes.row.leading, bottom: 0, trailing: sizes.row.trailing + sizes.row.chevronInset)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if group.closed {
                OpensToList(id: group.id, font: sizes.font(.headline, weight: .bold)) { head }
                    .padding(edges)
            } else {
                head.padding(edges).frame(minHeight: sizes.target)
            }
            if shown {
                // One view that arrives (a transition on several views at once lays them out as its own).
                VStack(alignment: .leading, spacing: 0) {
                    if let take = group.take {
                        PaneButton(take, small: true).padding(edges).padding(.bottom, sizes.gap)
                    }
                    let joins = joins
                    ForEach(Array(group.items.enumerated()), id: \.element.id) { index, item in
                        SuggestedRowView(item: item, joins: joins[index])
                            .padding(.top, joins[index].above || index == 0 ? 0 : sizes.gap)
                    }
                }
                .transition(.unfold)
            }
        }
        .padding(.top, 6)
    }

    private var head: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(group.title).font(sizes.font(.headline, weight: .bold)).foregroundStyle(.ink).multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityAddTraits(.isHeader)
            Spacer(minLength: 4)
            // How many it holds, on every head: one group never shows a count while the next shows none.
            if let count = group.count {
                Text(count).font(sizes.text.footnote.weight(.medium).monospacedDigit()).foregroundStyle(.inkSecond).fixedSize()
            }
        }
        .accessibilityElement(children: .combine)
    }

    /// Closed rows that follow each other are one list; an opened row
    /// stands out of it as a card, and the rows around it close ranks.
    private var joins: [Joins] {
        let closed = group.items.map { !state.isOpen(SuggestedRowView.openID($0.id)) }
        return closed.indices.map { index in
            guard closed[index] else { return Joins() }
            return Joins(above: index > 0 && closed[index - 1], below: index + 1 < closed.count && closed[index + 1])
        }
    }
}

/// One suggestion as a row of the page. It is a suggested task's row, as
/// its row of Next is, and is drawn by the same view (`RowView`): the
/// assistant's mark where a task's glyph stands, its name, its project
/// while the page lists every project, who asked and when, its tick in
/// the tick's column, which answers it "Done" after the wait every tick
/// has, and its menu behind a long press. Under them it says what the
/// assistant would do, or what the owner chose. A tap on its words opens
/// it in place to what it holds (what was said, what the advice rests on,
/// the links, the five answers and the field under "Bad suggestion"); the
/// head stays where it is with its tick, and the button that closes the
/// row stands beside it.
///
/// One the owner answered in words has neither tick nor menu: it is
/// answered, and ends with the arrow of what opens in place.
struct SuggestedRowView: View {
    @Environment(\.sizes) private var sizes
    var item: SuggestedItem
    var joins = Joins()

    static func openID(_ id: String) -> String { "suggested:row:" + id }

    /// The suggestion as a row of the day draws one.
    private var row: Row {
        Row(
            id: "suggested:" + item.id, glyph: .moss, title: item.title, line: item.asked, stripe: item.stripe, state: .next,
            trailing: item.tick.map(Row.Trailing.tick) ?? .opens, body: .heard(item), project: item.project, menu: item.menu)
    }

    var body: some View {
        RowView(row: row, joins: joins, opens: Self.openID(item.id), status: status.map { AnyView($0) })
    }

    /// Closed, what the owner chose, or what Moss would do: opened, the options say both.
    private var status: (some View)? {
        let text: Text? =
            if let chosen = item.chosen {
                Text(chosen).font(sizes.text.second.weight(.semibold)).foregroundStyle(.ink)
            } else if let advised = item.advised {
                Text(advised).font(sizes.text.second.weight(.medium)).foregroundStyle(.mossWords)
            } else {
                nil
            }
        return text.map { $0.multilineTextAlignment(.leading).fixedSize(horizontal: false, vertical: true) }
    }
}

/// A page's Save, fixed at its bottom in place of the field: one line that
/// says what it will do, then the button, which says how many answers it
/// writes. It steps aside while a field of the page holds the keyboard.
struct SaveBarView: View {
    @Environment(\.sizes) private var sizes
    var bar: SaveBar

    @Environment(PaneViewState.self) private var state

    var body: some View {
        if !state.writing {
            VStack(alignment: .leading, spacing: 8) {
                if let line = bar.line {
                    Text(line).font(sizes.text.second).foregroundStyle(.ink)
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(.horizontal, 12)
                        .contentTransition(.identity)
                }
                PaneButton(bar.save)
            }
            .padding(8)
            .padding(.top, 4)
            .glass(in: RoundedRectangle(cornerRadius: 30, style: .continuous), dense: true)
            .padding(.horizontal, sizes.side - 2)
            .padding(.bottom, 6)
            .transition(.opacity)
        }
    }
}
