import SubstrateUI
import SwiftUI
import TodayCore

/// The pane: the day, from top to bottom. The bar, then the day's four
/// parts (`PaneSection`): what stands above Next, Next with its lines, the
/// clock, and what is below. On one column they follow each other in one
/// list of places (`PaneSectionsView`), so a thing that moves from one
/// part to another is seen to move. The field is fixed at the bottom by
/// whoever holds the pane.
struct PaneView<Header: View>: View {
    @Environment(\.sizes) private var sizes
    var pane: PanePresentation
    /// Opens Settings, where the system gives the app no menu for it: a
    /// button at the end of the bar.
    var openSettings: (() -> Void)?
    /// What stands in the way of the link, said above the bar.
    @ViewBuilder var header: () -> Header

    @Environment(PaneViewState.self) private var state

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: sizes.gap) {
                    header()
                    BarView(bar: pane.bar, openSettings: openSettings)
                    if let empty = pane.empty {
                        Text(empty).font(sizes.text.body).foregroundStyle(.inkSecond)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .card()
                            .transition(.arrive)
                    }
                    PaneSectionsView(pane: pane)
                }
                .padding(.horizontal, sizes.side)
                .padding(.top, sizes.columnTop)
                .padding(.bottom, 16)
            }
            .scrollDismissesKeyboard(.interactively)
            .onChange(of: pane.composer.added) { _, added in
                // The task the field just made, where Next holds it: the day scrolls to its row.
                guard let row = added.map({ "row:" + $0 }), pane.items.contains(where: { $0.id == row }) else { return }
                // After this update is laid out: a row drawn in the same
                // update has no place to scroll to yet.
                Task { @MainActor in withAnimation(state.motion) { proxy.scrollTo(row, anchor: .center) } }
            }
        }
    }
}

extension PaneView where Header == EmptyView {
    init(pane: PanePresentation) {
        self.init(pane: pane) { EmptyView() }
    }
}

/// A named part of the day. One column draws all four in this order. A
/// window with the room may give Next and the clock a column each: it
/// draws `PaneSectionsView` twice, with the parts each column holds, and
/// nothing is made again for it.
enum PaneSection: String, CaseIterable, Sendable {
    /// What stands above Next: the night, what cannot wait, the
    /// priorities, a meeting about to start, what yesterday left, the
    /// plan's row, what is happening.
    case above
    /// Next, under its name, and the lines under it.
    case next
    /// The clock: meetings, routines, the wrap.
    case clock
    /// What is done, closed, and the suggested tasks.
    case below
}

extension PanePresentation {
    /// The things a part of the day holds, in the order they are drawn.
    func items(in section: PaneSection) -> [PaneItem] {
        switch section {
        case .above: above
        case .next: next.items
        case .clock: clock
        case .below: below
        }
    }
}

/// The run of closed lines a thing of the day belongs to: lines of one run
/// that follow each other share a surface and a hairline, as a list does.
enum PaneRun: Equatable {
    case rows
    case meetings
    /// The small lines of what is done.
    case lines
    /// The lines that stand for more: what looks done, every open task,
    /// what is done, the suggested tasks.
    case stands

    /// Each thing's place in its run, from what each is: nil for a thing
    /// drawn by itself, which joins nothing.
    static func joins(_ runs: [PaneRun?]) -> [Joins] {
        runs.indices.map { index in
            guard let run = runs[index] else { return Joins() }
            return Joins(above: index > 0 && runs[index - 1] == run, below: index + 1 < runs.count && runs[index + 1] == run)
        }
    }

    /// The run an item is drawn in while it is closed.
    /// - Parameter showsDone: what is done is shown under its line, which
    ///   then stands by itself.
    static func of(_ item: PaneItem, open: Set<String>, showsDone: Bool = false) -> PaneRun? {
        switch item {
        case let .row(row) where row.trailing == .waits || !(row.state == .now || open.contains("row:" + row.id)): .rows
        case let .meeting(meeting) where meeting.off || !(meeting.leads || open.contains("meeting:" + meeting.id)): .meetings
        case .line: .stands
        case .earlier where !showsDone: .stands
        default: nil
        }
    }
}

/// One thing of the day as it is drawn: the item, and where it stands
/// among the closed lines around it. Every item has a place of its own in
/// the day and keeps it, opened or closed: a list of closed rows is the
/// look of rows that follow each other, not a view that holds them. So a
/// row that opens or closes is the same thing changing, and is seen to
/// change.
struct PaneSlot: Identifiable {
    var item: PaneItem
    var joins = Joins()

    var id: String { item.id }

    static func slots(of items: [PaneItem], open: Set<String>, showsDone: Bool = false) -> [PaneSlot] {
        let joins = PaneRun.joins(items.map { PaneRun.of($0, open: open, showsDone: showsDone) })
        return zip(items, joins).map { PaneSlot(item: $0, joins: $1) }
    }
}

/// Things of the day in the order given, one place each, as a part of the
/// day draws its own: a sheet of the design guide, a run of rows.
struct PaneItemsView: View {
    @Environment(\.sizes) private var sizes
    var items: [PaneItem]

    @Environment(PaneViewState.self) private var state

    var body: some View {
        let slots = PaneSlot.slots(of: items, open: state.opened, showsDone: state.showsDone)
        VStack(alignment: .leading, spacing: 0) {
            ForEach(slots) { slot in
                PaneSlotView(slot: slot)
                    .padding(.top, slot.joins.above || slot.id == slots.first?.id ? 0 : sizes.gap)
                    .id(slot.id)
                    .transition(.arrive)
            }
        }
    }
}

/// One place down a column of the day: a thing of the day, the name over
/// Next's rows, or what Next says in their place.
struct PanePlace: Identifiable {
    enum Kind {
        case slot(PaneSlot)
        /// A part's name over its rows: "Next". Not drawn over none.
        case label(String)
        /// Said in a part's place when it holds nothing: "Nothing needs you now".
        case quiet(String)
    }

    var id: String
    var kind: Kind
    /// It follows the line above it on one surface, so nothing parts them.
    var joined = false

    /// The places of the parts named, in their order. The lines of one run
    /// join within a part and never across two.
    static func places(of pane: PanePresentation, in sections: [PaneSection], open: Set<String>, showsDone: Bool) -> [PanePlace] {
        var out: [PanePlace] = []
        for section in sections {
            if section == .next {
                // No empty part draws a name: over rows the name, over none what it says in their place.
                if let empty = pane.next.empty {
                    out.append(PanePlace(id: "next:empty", kind: .quiet(empty)))
                } else if !pane.next.rows.isEmpty {
                    out.append(PanePlace(id: "next:label", kind: .label(pane.next.title)))
                }
            }
            for slot in PaneSlot.slots(of: pane.items(in: section), open: open, showsDone: showsDone) {
                out.append(PanePlace(id: slot.id, kind: .slot(slot), joined: slot.joins.above))
            }
        }
        return out
    }
}

/// The parts of the day named, from top to bottom in one column, one
/// place each, whatever each is drawn as: what is finished leaves, the
/// next takes its place, and the rest closes up (`Motion`).
struct PaneSectionsView: View {
    @Environment(\.sizes) private var sizes
    var pane: PanePresentation
    var sections: [PaneSection] = PaneSection.allCases

    @Environment(PaneViewState.self) private var state

    var body: some View {
        let places = PanePlace.places(of: pane, in: sections, open: state.opened, showsDone: state.showsDone)
        VStack(alignment: .leading, spacing: 0) {
            ForEach(places) { place in
                PanePlaceView(place: place)
                    .padding(.top, top(place, first: place.id == places.first?.id))
                    .id(place.id)
                    .transition(.arrive)
            }
        }
    }

    /// The room above a place: none on the first and between two lines of
    /// one surface, a little more above a part's name.
    private func top(_ place: PanePlace, first: Bool) -> CGFloat {
        if first || place.joined { return 0 }
        if case .label = place.kind { return sizes.gap + sizes(6) }
        return sizes.gap
    }
}

struct PanePlaceView: View {
    @Environment(\.sizes) private var sizes
    var place: PanePlace

    var body: some View {
        switch place.kind {
        case let .slot(slot): PaneSlotView(slot: slot)
        case let .label(text):
            Text(text)
                .font(sizes.font(.headline, weight: .bold))
                .foregroundStyle(.ink)
                .padding(.leading, sizes.row.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityAddTraits(.isHeader)
        case let .quiet(text):
            Text(text)
                .font(sizes.text.body)
                .foregroundStyle(.inkSecond)
                .multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.leading, sizes.row.leading)
                .padding(.vertical, sizes.gap)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

struct PaneSlotView: View {
    var slot: PaneSlot

    var body: some View {
        switch slot.item {
        case let .night(night): NightView(night: night)
        case let .priorities(priorities): PrioritiesView(priorities: priorities)
        case let .earlier(earlier): EarlierView(earlier: earlier, joins: slot.joins)
        case let .happening(happening): HappeningView(happening: happening)
        case let .row(row): RowView(row: row, joins: slot.joins)
        case let .meeting(meeting): MeetingRowView(meeting: meeting, joins: slot.joins)
        case let .unfinished(card): UnfinishedCardView(card: card)
        case let .line(line): DayLineView(line: line, joins: slot.joins)
        case let .note(note): NoteLineView(note: note)
        }
    }
}
