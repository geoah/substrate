import SubstrateUI
import SwiftUI
import TodayCore

// The page of every update: a card that names the page and says since when
// it holds, then one row a project on the ground, in groups, as the day's
// own rows of updates are, and a last card with what is said of them all.

/// Updates, as a page: everything that came in since the owner stopped the
/// day before. A row is the day's own row of updates (`UpdateRowView`) and
/// opens in place the same way; one with nothing new is drawn quiet, and
/// opens to its items, dimmed. The projects that had nothing and "Got it,
/// all read" stand at the bottom.
struct UpdatesPageView: View {
    @Environment(\.sizes) private var sizes
    var page: UpdatesPage

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            PageTitle(title: page.title)
            if let coverage = page.coverage { PageText(coverage, quiet: true) }
            if let stale = page.stale { StaleNoteView(note: stale) }
            if let empty = page.empty { PageText(empty, quiet: true) }
        }
        .card()
        ForEach(page.groups) { UpdatesGroupView(group: $0) }
        if page.quiet != nil || page.gotIt != nil || page.read != nil {
            VStack(alignment: .leading, spacing: 12) {
                if let quiet = page.quiet { NoteText(quiet) }
                if let gotIt = page.gotIt { PaneButton(gotIt) }
                if let read = page.read { SavedLine(read) }
            }
            .card()
            .padding(.top, sizes(6))
        }
    }
}

/// One group of the page: its label, drawn as the head of a named part of
/// the day is (`PartHeadView`), so it stands over its rows as "Updates"
/// does in the day, and its rows. Closed rows that follow each other are
/// one list; an opened row stands out of it as a card, and the rows around
/// it close ranks.
struct UpdatesGroupView: View {
    @Environment(\.sizes) private var sizes
    var group: UpdatesPage.Group

    @Environment(PaneViewState.self) private var state

    /// What keeps a row of the page open or closed.
    static func openID(_ id: String) -> String { "updates:row:" + id }

    /// What flips a group from how it stands at first: open, but "The rest" (no priority of the owner's) folded.
    static func foldID(_ id: String) -> String { "updates:fold:" + id }
    private var folded: Bool { state.isOpen(Self.foldID(group.id)) != (group.id == "rest") }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button {
                state.toggle(Self.foldID(group.id))
            } label: {
                HStack(spacing: 8) {
                    PartHeadView(head: PartHead(group.label))
                    if folded { Text("\(group.rows.count)").font(sizes.text.rowTitle).foregroundStyle(.inkSecond) }
                    Spacer(minLength: 4)
                    RowChevron(turn: folded ? .closed : .open).frame(width: sizes.target)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .padding(.bottom, folded ? 0 : sizes.gap)
            if !folded {
                let joins = joins
                ForEach(Array(group.rows.enumerated()), id: \.element.id) { index, row in
                    UpdateRowView(row: row, joins: joins[index], opens: Self.openID(row.id))
                        .padding(.top, joins[index].above || index == 0 ? 0 : sizes.gap)
                }
                .transition(.opacity)
            }
        }
        .padding(.top, sizes(6))
    }

    private var joins: [Joins] {
        let closed = group.rows.map { !state.isOpen(Self.openID($0.id)) }
        return closed.indices.map { index in
            guard closed[index] else { return Joins() }
            return Joins(above: index > 0 && closed[index - 1], below: index + 1 < closed.count && closed[index + 1])
        }
    }
}

/// A group's rows alone, as the day's rows of updates are joined: what the island's Updates tab folds.
struct UpdatesGroupRows: View {
    @Environment(\.sizes) private var sizes
    var group: UpdatesPage.Group
    @Environment(PaneViewState.self) private var state

    var body: some View {
        let closed = group.rows.map { !state.isOpen(UpdatesGroupView.openID($0.id)) }
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(group.rows.enumerated()), id: \.element.id) { index, row in
                let joins = closed[index] ? Joins(above: index > 0 && closed[index - 1], below: index + 1 < closed.count && closed[index + 1]) : Joins()
                UpdateRowView(row: row, joins: joins, opens: UpdatesGroupView.openID(row.id))
                    .padding(.top, joins.above || index == 0 ? 0 : sizes.gap)
            }
        }
    }
}
