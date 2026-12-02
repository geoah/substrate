import SubstrateUI
import SwiftUI
import TodayCore

// The suggested tasks' page: a card that says what the page is and holds
// its filter, then one row a suggestion on the ground, in groups, as the
// day's rows are, and one Save fixed at the bottom.

/// The suggested tasks, as a page. A row opens in place to what it holds;
/// nothing is chosen until the owner chooses, and the page's one Save
/// writes exactly what was chosen.
struct SuggestedPageView: View {
    var page: SuggestedPage

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            PageTitle(icon: .glyph(.moss), title: page.title)
            NoteText(page.rule)
            if let filter = page.filter { FilterDoor(door: filter, id: Self.filterID) }
            if let empty = page.empty { PageText(empty, quiet: true) }
        }
        .card()
        ForEach(page.groups) { SuggestedGroupView(group: $0) }
    }

    /// What keeps the filter's list open or closed.
    static let filterID = "door:suggested:project"
}

/// One group of suggestions: its head, which says what the group is, and
/// how many it holds where neither its button nor a single row says so,
/// the button that takes the assistant's answer for all of them, and its
/// rows. The group the assistant would drop is closed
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
            // How many it holds, where nothing under the head says so: not the button, and not one row alone.
            if let count = group.count, !(shown && (group.take != nil || group.items.count < 2)) {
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

/// One suggestion as a row: its name, who asked and when, and what the
/// assistant would do or what the owner chose. It opens in place to what
/// it holds (what was said, what the advice rests on, the links, the five
/// answers and the field under "Other"), and the head stays where it is.
/// It is one view closed and open, on one surface, as a row of the day is.
struct SuggestedRowView: View {
    @Environment(\.sizes) private var sizes
    var item: SuggestedItem
    var joins = Joins()

    @Environment(PaneViewState.self) private var state

    static func openID(_ id: String) -> String { "suggested:row:" + id }

    private var isOpen: Bool { state.isOpen(Self.openID(item.id)) }

    /// A row with no flag keeps the stripe's room while it is a line, so
    /// every row's icon stands on one line down the list.
    private var insets: EdgeInsets {
        if isOpen { return EdgeInsets(top: sizes.inset, leading: sizes.inset, bottom: sizes.inset, trailing: sizes.inset) }
        return EdgeInsets(top: sizes.gap, leading: item.stripe.flag == nil ? sizes.row.leading : 10, bottom: sizes.gap, trailing: sizes.row.trailing)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            head
            // What the opened row holds, under its head: the head has said its name and who asked.
            if isOpen { SuggestedItemView(item: item, first: true, headed: false).transition(.unfold) }
        }
        .padding(insets)
        .frame(minHeight: isOpen ? nil : sizes.row.minimumHeight)
        .rowLine(!isOpen && joins.above)
        .panel(isOpen ? .card() : .line(joins))
    }

    /// The same head closed and open: a button over the whole line, which
    /// opens the row and closes it, ending with the arrow of what opens in
    /// place.
    private var head: some View {
        Button {
            state.toggle(Self.openID(item.id))
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: sizes.row.controlGap) {
                HStack(alignment: .firstTextBaseline, spacing: sizes.lead) {
                    FirstLineMark(width: sizes.leadBox, font: titleFont) { GlyphView(glyph: .task) }
                    VStack(alignment: .leading, spacing: sizes.row.textGap) {
                        Text(item.title)
                            .font(titleFont)
                            .foregroundStyle(.ink)
                            .multilineTextAlignment(.leading)
                            // A long name is two lines in the list, and whole once its row is opened.
                            .lineLimit(isOpen ? nil : 2)
                            .fixedSize(horizontal: false, vertical: true)
                            .contentTransition(.interpolate)
                            .accessibilityAddTraits(isOpen ? .isHeader : [])
                        if let asked = item.asked {
                            Text(asked).font(sizes.text.second).foregroundStyle(.inkSecond).multilineTextAlignment(.leading)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                        // Closed, what the owner chose, or what Moss would do: opened, the options say both.
                        if !isOpen { status.transition(.face) }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .stripe(item.stripe, inset: 6, room: 10)
                FirstLineMark(width: sizes.row.chevron, font: titleFont) { RowChevron(turn: isOpen ? .open : .closed) }
                    .padding(.trailing, isOpen ? 0 : sizes.row.chevronInset)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityValue(item.stripe.spoken)
        .accessibilityHint(isOpen ? "Closes" : "Opens in place")
    }

    private var titleFont: Font { isOpen ? sizes.text.openTitle : sizes.text.rowTitle }

    @ViewBuilder private var status: some View {
        if let chosen = item.chosen {
            Text(chosen).font(sizes.text.second.weight(.semibold)).foregroundStyle(.ink).multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
        } else if let advised = item.advised {
            Text(advised).font(sizes.text.second.weight(.medium)).foregroundStyle(.mossWords).multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
        }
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
