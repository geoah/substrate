import SubstrateUI
import SwiftUI
import TodayCore

/// The pane: the day, from top to bottom. The bar, then the day's four
/// parts (`PaneSection`): what stands above Next, Next with its lines,
/// what stands below it, and the clock. On one column they follow each
/// other in one list of places (`PaneSectionsView`), so a thing that moves
/// from one part to another is seen to move: the plan's row from the head
/// of Next to below it as the plan is saved, what is owed at a meeting
/// from Next to above that meeting as it comes near. The field is fixed at the
/// bottom by whoever holds the pane.
///
/// A window that gives Next and the clock a column each draws the pane
/// twice, each with the parts its column holds (`sections`), and each
/// scrolls by itself: the first with the bar and every part but the
/// clock, the clock's without the bar. What is done today then heads the
/// clock's column (`earlier`).
struct PaneView<Header: View>: View {
    @Environment(\.sizes) private var sizes
    var pane: PanePresentation
    /// The parts of the day this column holds, in the order drawn.
    var sections: [PaneSection] = PaneSection.allCases
    /// Where "Earlier today" stands among them.
    var earlier = EarlierPlace.day
    /// Whether the bar stands on top, with what is said above it and what
    /// is said of a repository with nothing in it. False for the clock in
    /// a column of its own: the day has one bar, in its first column.
    var bar = true
    /// Without the bar: the room the first column's bar takes with what
    /// stands above it, left at the top, so this column's first line stands
    /// beside the first card under that bar. It scrolls away with the
    /// column, as the bar does with its own.
    var lead: CGFloat = 0
    /// Opens Settings, where the system gives the app no menu for it: a
    /// button at the end of the bar.
    var openSettings: (() -> Void)?
    /// Told how tall the bar is with what stands above it, each time that
    /// changes: what a column beside this one leaves at its top (`lead`).
    var barRoom: ((CGFloat) -> Void)?
    /// What stands in the way of the link, said above the bar.
    @ViewBuilder var header: () -> Header

    @Environment(PaneViewState.self) private var state

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: sizes.gap) {
                    if bar {
                        // One block, so its height can be told: laid out as the same lines would be in the column itself.
                        VStack(alignment: .leading, spacing: sizes.gap) {
                            header()
                            BarView(bar: pane.bar, openSettings: openSettings)
                            if let empty = pane.empty {
                                Text(empty).font(sizes.text.body).foregroundStyle(.inkSecond)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                                    .card()
                                    .transition(.arrive)
                            }
                        }
                        .onGeometryChange(for: CGFloat.self) {
                            $0.size.height
                        } action: {
                            barRoom?($0)
                        }
                    }
                    PaneSectionsView(pane: pane, sections: sections, earlier: earlier)
                }
                .padding(.horizontal, sizes.side)
                .padding(.top, sizes.columnTop + (bar ? 0 : lead))
                .padding(.bottom, 16)
            }
            .scrollDismissesKeyboard(.interactively)
            // A reply written in an opened row stays in view over the keyboard (`ScrollPlace`).
            .scrollPlace(proxy)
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
    init(
        pane: PanePresentation, sections: [PaneSection] = PaneSection.allCases, earlier: EarlierPlace = .day, bar: Bool = true, lead: CGFloat = 0
    ) {
        self.init(pane: pane, sections: sections, earlier: earlier, bar: bar, lead: lead) { EmptyView() }
    }
}

/// A named part of the day. One column draws all four in this order: the
/// day leads with Next, so little stands above it. A window with the room
/// may give Next and the clock a column each: it draws `PaneSectionsView`
/// twice, with the parts each column holds, and nothing is made again for
/// it.
enum PaneSection: String, CaseIterable, Sendable {
    /// What stands above Next: the night and what is done today ("Earlier
    /// today"), one closed line each; what cannot wait; a meeting that is
    /// on or about to start, with what is owed at it directly above it;
    /// what is happening.
    case above
    /// Next, under its head: "Plan the day" while the plan is not saved,
    /// its rows, and the lines under them.
    case next
    /// What stands below Next: what yesterday left, and "Today's plan"
    /// once it is saved.
    case below
    /// The clock: meetings, routines, the wrap. The day's last part.
    case clock

    /// The parts the first column holds where the clock has a column of
    /// its own: the same order without the clock's part.
    static let besideTheClock: [PaneSection] = allCases.filter { $0 != .clock }
}

/// Where what is done today ("Earlier today") stands among the parts a
/// column draws. It is the day's first line under the bar, after the
/// night's, and the day has it there, in what stands above Next. Where the
/// clock has a column of its own, what is done belongs with the clock: it
/// heads that column, and the first column draws the day without it.
enum EarlierPlace: Sendable {
    /// Where the day has it: one column, and the day whole beside a page.
    case day
    /// At the head of this column, before its first part: the clock's.
    case heads
    /// In another column, which it heads: not drawn in this one.
    case elsewhere
}

extension PanePresentation {
    /// The things a part of the day holds, in the order they are drawn.
    func items(in section: PaneSection) -> [PaneItem] {
        switch section {
        case .above: above
        case .next: next.items
        case .below: below
        case .clock: clock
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
        let slots = PaneSlot.slots(of: items, open: state.inPlace, showsDone: state.showsDone)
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

/// One place down a column of the day: a thing of the day, the head of a
/// named part, what Next says in its rows' place, or the line under its
/// rows that says it holds more.
struct PanePlace: Identifiable {
    enum Kind {
        case slot(PaneSlot)
        /// A part's head: its name, "Next", and its door, "All tasks, 80".
        /// Drawn wherever the part has a door or rows.
        case head(PartHead)
        /// Said in a part's place when it holds nothing: "Nothing needs you now".
        case quiet(String)
        /// The line under Next's rows that says what else needs the owner
        /// and opens in place to it: "More that needs you, 3".
        case more(NextMore, Joins)
    }

    var id: String
    var kind: Kind
    /// It follows the line above it on one surface, so nothing parts them.
    var joined = false

    /// What keeps the line of what else needs the owner open or closed.
    static let moreID = "next:more"

    /// The places of the parts named, in their order. The lines of one run
    /// join within a part and never across two.
    /// - Parameter earlier: where what is done today stands among them.
    static func places(
        of pane: PanePresentation, in sections: [PaneSection], earlier: EarlierPlace = .day, open: Set<String>, showsDone: Bool
    ) -> [PanePlace] {
        var out: [PanePlace] = []
        // At the head of a column it is a part of its own: it joins nothing under it.
        if earlier == .heads {
            for slot in PaneSlot.slots(of: pane.above.filter(\.isEarlier), open: open, showsDone: showsDone) {
                out.append(PanePlace(id: slot.id, kind: .slot(slot)))
            }
        }
        for section in sections {
            if section == .next {
                out += next(pane.next, open: open, showsDone: showsDone)
                continue
            }
            // Only the day itself has what is done among what stands above Next.
            let items = earlier == .day ? pane.items(in: section) : pane.items(in: section).filter { !$0.isEarlier }
            for slot in PaneSlot.slots(of: items, open: open, showsDone: showsDone) {
                out.append(PanePlace(id: slot.id, kind: .slot(slot), joined: slot.joins.above))
            }
        }
        return out
    }

    /// Next's places: its head; its rows, the plan's first while it leads;
    /// where more things have a reason to be in Next than it has rows, the
    /// line that says so, with the rows that line opens to while it is
    /// open; what Next says in its rows' place; and then the lines under
    /// them.
    ///
    /// The head is there wherever Next has a door or rows: the door to
    /// every open task stands over what Next says in its rows' place too,
    /// and a part with neither draws no name over nothing. The line that
    /// says Next holds more is one of Next's own list. It joins the row
    /// over it, and what it opens to follows it on the same surface, in
    /// Next's order: Next reads on. So the runs are worked out over all of
    /// them at once. What Next says in its rows' place is words on the
    /// ground, and joins nothing.
    private static func next(_ next: NextPresentation, open: Set<String>, showsDone: Bool) -> [PanePlace] {
        /// One place of Next's list, before it is known which of them join.
        enum Piece {
            case item(PaneItem)
            case more(NextMore)
            case quiet(String)
        }
        var pieces = next.listed.map { Piece.item(.row($0)) }
        if let more = next.more {
            pieces.append(.more(more))
            if open.contains(moreID) { pieces += more.rows.map { .item(.row($0.row)) } }
        }
        if let empty = next.empty { pieces.append(.quiet(empty)) }
        pieces += next.lines.map { .item(.line($0)) }
        let joins = PaneRun.joins(
            pieces.map { piece in
                switch piece {
                case let .item(item): PaneRun.of(item, open: open, showsDone: showsDone)
                case .more: .rows
                case .quiet: nil
                }
            })
        var out: [PanePlace] = []
        if next.door != nil || !next.listed.isEmpty || next.more != nil { out.append(PanePlace(id: "next:head", kind: .head(next.head))) }
        for (piece, joins) in zip(pieces, joins) {
            switch piece {
            case let .item(item): out.append(PanePlace(id: item.id, kind: .slot(PaneSlot(item: item, joins: joins)), joined: joins.above))
            case let .more(more): out.append(PanePlace(id: moreID, kind: .more(more, joins), joined: joins.above))
            case let .quiet(words): out.append(PanePlace(id: "next:empty", kind: .quiet(words)))
            }
        }
        return out
    }
}

extension PaneItem {
    /// What is done today: "Earlier today".
    var isEarlier: Bool {
        if case .earlier = self { true } else { false }
    }
}

/// The parts of the day named, from top to bottom in one column, one
/// place each, whatever each is drawn as: what is finished leaves, the
/// next takes its place, and the rest closes up (`Motion`).
struct PaneSectionsView: View {
    @Environment(\.sizes) private var sizes
    var pane: PanePresentation
    var sections: [PaneSection] = PaneSection.allCases
    /// Where "Earlier today" stands among them.
    var earlier = EarlierPlace.day

    @Environment(PaneViewState.self) private var state
    /// The fill of the selected row is one thing down the column: it moves
    /// to the row selected next, as an option list's does.
    @Namespace private var selection

    var body: some View {
        let places = PanePlace.places(of: pane, in: sections, earlier: earlier, open: state.inPlace, showsDone: state.showsDone)
        VStack(alignment: .leading, spacing: 0) {
            ForEach(places) { place in
                PanePlaceView(place: place, selection: selection)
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
        if case .head = place.kind { return sizes.gap + sizes(6) }
        return sizes.gap
    }
}

struct PanePlaceView: View {
    @Environment(\.sizes) private var sizes
    var place: PanePlace
    /// Where the fill of the selected row is one thing, down a column.
    var selection: Namespace.ID?

    var body: some View {
        switch place.kind {
        case let .slot(slot): PaneSlotView(slot: slot, selection: selection)
        case let .head(head): PartHeadView(head: head)
        case let .quiet(text):
            Text(text)
                .font(sizes.text.body)
                .foregroundStyle(.inkSecond)
                .multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.leading, sizes.row.leading)
                .padding(.vertical, sizes.gap)
                .frame(maxWidth: .infinity, alignment: .leading)
        case let .more(more, joins): MoreLineView(more: more, joins: joins)
        }
    }
}

/// The head of a named part of the day (`PartHead`), on the ground itself
/// with no surface of its own: the part's name where the words of the bar's
/// date start, and at the line's end the part's one door, where the bar's
/// own button ends. Every named part of the day is headed by this view, so
/// a name with a door and one without stand on one line down the day: the
/// head is as tall as its door's face either way.
struct PartHeadView: View {
    @Environment(\.sizes) private var sizes
    var head: PartHead

    var body: some View {
        HStack(alignment: .center, spacing: sizes.gap) {
            Text(head.title)
                .font(sizes.font(.headline, weight: .bold))
                .foregroundStyle(.ink)
                .multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityAddTraits(.isHeader)
                .frame(maxWidth: .infinity, alignment: .leading)
            // The door keeps its words whole: a name is short, and gives way first.
            if let door = head.door { PaneButton(door, small: true).fixedSize() }
        }
        .padding(.leading, sizes.row.leading)
        // The door ends where a row's tick does, as the bar's last word does.
        .padding(.trailing, sizes.row.trailing + (sizes.target - sizes.tick) / 2)
        .frame(minHeight: sizes(28))
    }
}

/// The line under Next's rows that says Next holds more: what else has a
/// reason to be there, counted ("More that needs you, 3"). It is a line of
/// Next's own list, on the rows' surface: its words start where a row's
/// title does, and its arrow, of what opens in place, ends where a row's
/// tick does. A tap opens it in place to those things, each the row Next
/// would hold, which follow it on the same surface in Next's order, and
/// closes it again (`PanePlace.moreID`), with any row that was opened in
/// place behind it: what it holds is on the screen only while it is open.
struct MoreLineView: View {
    @Environment(\.sizes) private var sizes
    var more: NextMore
    var joins = Joins()

    @Environment(PaneViewState.self) private var state

    var body: some View {
        let open = state.isOpen(PanePlace.moreID)
        let font = sizes.text.bodyStrong
        Button {
            // What it holds is on the screen only while it is open: a row opened there is closed with it.
            state.toggle(PanePlace.moreID, holding: more.rows.map { PaneItem.row($0.row).id })
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: 0) {
                Text(more.title)
                    .font(font)
                    .foregroundStyle(.ink)
                    .multilineTextAlignment(.leading)
                    .fixedSize(horizontal: false, vertical: true)
                    // A count that changes is the same line counting, not one line over another.
                    .contentTransition(.numericText())
                    .frame(maxWidth: .infinity, alignment: .leading)
                FirstLineMark(width: sizes.row.chevron, font: font) { RowChevron(turn: open ? .open : .closed) }
                    .padding(.leading, sizes.row.controlGap)
                    .padding(.trailing, sizes.row.chevronInset)
            }
            .padding(.leading, sizes.row.leading + sizes.leadBox + sizes.lead)
            .padding(.trailing, sizes.row.trailing)
            .padding(.vertical, sizes.gap)
            .frame(minHeight: sizes.target)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityHint(open ? "Hides them" : "Shows them in place")
        .rowLine(joins.above)
        .panel(.line(joins))
    }
}

struct PaneSlotView: View {
    var slot: PaneSlot
    /// Where the fill of the selected row is one thing, down a column.
    var selection: Namespace.ID?

    /// The row whose page stands beside the day, where the window draws
    /// one (`PageColumn.row`; in the other arrangement, the row of the
    /// page that was opened beside the day).
    @Environment(\.selectedRow) private var selectedRow
    @Environment(PaneViewState.self) private var state

    var body: some View {
        switch slot.item {
        case let .night(night): NightView(night: night)
        case let .earlier(earlier): EarlierView(earlier: earlier, joins: slot.joins)
        case let .happening(happening): HappeningView(happening: happening)
        // A row that stands open in place is a card, which is what is being read: only a closed line is drawn
        // as selected.
        case let .row(row): RowView(row: row, joins: slot.joins).selectedLine(slot.id == selectedRow && !state.isOpen(slot.id), in: selection)
        case let .meeting(meeting): MeetingRowView(meeting: meeting, joins: slot.joins)
        case let .unfinished(card): UnfinishedCardView(card: card)
        case let .line(line): DayLineView(line: line, joins: slot.joins)
        case let .note(note): NoteLineView(note: note)
        }
    }
}

/// A closed line that is selected: a quiet fill inside its surface and an
/// outline round it, in ink alone and no second colour, with the room
/// around them an option list's chosen row has. The fill is drawn behind
/// the line's own surface, which is white over the ground at
/// `TodayLook.softOpacity`, so that surface veils it and nothing lies over
/// the line's words and controls: as much more of the ink as the surface
/// covers. The fill alone was two shades from the lines around it, and
/// read as no selection; the outline is what says it, one point wide,
/// over the surface and clear of everything the line holds. The row itself
/// says that it is selected (`EnvironmentValues.selectedRow`).
struct SelectedLine: ViewModifier {
    var selected: Bool
    /// Where the fill and the outline are one thing that moves to the
    /// line selected next.
    var space: Namespace.ID?

    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme

    /// From the surface's edge to the fill, and to the outline.
    static let inset: CGFloat = 4

    /// How much the fill darkens its line in light mode, and lightens it in
    /// dark: enough to be told from the lines around it on every ground,
    /// and no more.
    static func strength(dark: Bool) -> Double { dark ? 0.09 : 0.065 }

    /// How much of the ink the outline is: 3:1 or more against the line's
    /// own surface, with its fill and without, on every ground. Ink over a
    /// dark surface stands out further than ink over a light one, so dark
    /// mode takes less of it.
    static func outline(dark: Bool) -> Double { dark ? 0.5 : 0.6 }

    func body(content: Content) -> some View {
        let shape = RoundedRectangle(cornerRadius: sizes.listRadius - Self.inset, style: .continuous)
        content
            .background {
                if selected {
                    let dark = scheme == .dark
                    let veiled = max(0.2, 1 - TodayLook.softOpacity(dark: dark))
                    let fill = shape.fill(TodayLook.ink.color.opacity(min(1, Self.strength(dark: dark) / veiled)))
                        .padding(Self.inset)
                        .accessibilityHidden(true)
                    if let space { fill.matchedGeometryEffect(id: "selected", in: space) } else { fill }
                }
            }
            .overlay {
                if selected {
                    let line = shape.strokeBorder(TodayLook.ink.color.opacity(Self.outline(dark: scheme == .dark)), lineWidth: 1)
                        .padding(Self.inset)
                        .allowsHitTesting(false)
                        .accessibilityHidden(true)
                    if let space { line.matchedGeometryEffect(id: "selected:outline", in: space) } else { line }
                }
            }
    }
}

extension View {
    /// Draws a closed line as selected, or as it is (`SelectedLine`).
    func selectedLine(_ selected: Bool, in space: Namespace.ID? = nil) -> some View {
        modifier(SelectedLine(selected: selected, space: space))
    }
}
