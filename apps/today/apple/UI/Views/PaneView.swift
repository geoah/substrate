import SubstrateUI
import SwiftUI
import TodayCore

/// The pane: the day, from top to bottom. The bar, then the day's parts
/// (`PaneSection`): what stands above the named parts, Updates, Next with
/// its lines, and Today. On one column they follow each other in one list
/// of places (`PaneSectionsView`), so a thing that moves from one part to
/// another is seen to move: what is owed at a meeting from Next to above
/// that meeting as it comes near, a meeting from Today to above Next. The
/// field is fixed at the bottom by whoever holds the pane.
///
/// A window that gives Next and Today a column each draws the pane twice,
/// each with the parts its column holds (`sections`), and each scrolls by
/// itself: the first with the bar and every part but Today, Today's
/// without the bar.
struct PaneView<Header: View>: View {
    @Environment(\.sizes) private var sizes
    var pane: PanePresentation
    /// The parts of the day this column holds, in the order drawn.
    var sections: [PaneSection] = PaneSection.allCases
    /// Whether the bar stands on top, with what is said above it and what
    /// is said of a repository with nothing in it. False for Today in a
    /// column of its own: the day has one bar, in its first column.
    var bar = true
    /// Without the bar: the room the first column's bar takes, with what
    /// stands above it and the gap under it. This column leaves that room
    /// over its first place, so it begins where the first column's parts
    /// begin under the bar: its head stands level with the head that leads
    /// the first column, and its first line level with that part's. The
    /// room scrolls away with the column, as the bar does with its own.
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
    @Environment(\.islandOpenSettings) private var islandOpenSettings
    @AppStorage(Island.key) private var island = true

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: sizes.gap) {
                    if bar {
                        // One block, so its height can be told: laid out as the same lines would be in the column itself.
                        VStack(alignment: .leading, spacing: sizes.gap) {
                            header()
                            if island {
                                // The island's Now head when legacy PaneView is drawn in island mode.
                                IslandHeader(title: "Now", line: pane.bar.date) {
                                    PaneButton(pane.bar.projects, small: true).fixedSize()
                                    if let open = openSettings ?? islandOpenSettings {
                                        IconButton(Symbol.settings, label: "Settings", small: true, action: open)
                                    }
                                }
                            } else {
                                BarView(bar: pane.bar, openSettings: openSettings)
                            }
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
                    // Without the bar, the column leaves the bar's room over its first place.
                    PaneSectionsView(pane: pane, sections: sections, lead: bar ? 0 : lead)
                }
                .padding(.horizontal, sizes.side)
                .padding(.top, sizes.columnTop)
                .padding(.bottom, 16)
            }
            .scrollDismissesKeyboard(.interactively)
            .contentMargins(.bottom, island ? Island.room : 0, for: .scrollContent)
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
    init(pane: PanePresentation, sections: [PaneSection] = PaneSection.allCases, bar: Bool = true, lead: CGFloat = 0) {
        self.init(pane: pane, sections: sections, bar: bar, lead: lead) { EmptyView() }
    }
}

/// A part of the day. One column draws all of them in this order: little
/// stands above the three that have a name. A window with the room may
/// give Next and Today a column each: it draws `PaneSectionsView` twice,
/// with the parts each column holds, and nothing is made again for it.
enum PaneSection: String, CaseIterable, Sendable {
    /// What stands above the named parts, and has no name: what cannot
    /// wait; and a meeting that is on or about to start, with what is owed
    /// at it directly above it.
    case above
    /// Updates, under its head: one row a project, three at most.
    case updates
    /// Next, under its head: "Plan the day" while the plan is not saved,
    /// its rows, and the lines under them.
    case next
    /// Today, under its head, which has the way back into the plan once
    /// it is saved: what yesterday left, what is done today ("Earlier
    /// today"), then the timeline, the routines still to log and the
    /// meetings in time order, and the wrap. The day's last part.
    case today

    /// The parts the first column holds where Today has a column of its
    /// own: the same order without Today.
    static let besideToday: [PaneSection] = allCases.filter { $0 != .today }
}

extension PanePresentation {
    /// The things a part of the day holds, in the order they are drawn.
    func items(in section: PaneSection) -> [PaneItem] {
        switch section {
        case .above: above
        case .updates: updates?.items ?? []
        case .next: next.items
        case .today: today.items
        }
    }
}

/// The run of closed lines a thing of the day belongs to: lines of one run
/// that follow each other share a surface and a hairline, as a list does.
///
/// Under the head of a named part every closed line is of the part's one
/// list (`list`), whatever it is a line of: in Updates a row a project;
/// in Next the rows, the line
/// that says it holds more and the line of what looks done; in Today what
/// yesterday left, what is done, the routines, the meetings and the close
/// of the day, so a routine's line that follows a meeting's shares its
/// surface and its hairline. The list is broken only by what is a card of
/// its own: a row or a meeting opened in place, what is done while it is
/// shown, a card that asks where something goes, and the line that says
/// now, which stands on the ground between what is before it and what is
/// after. Where no head names a part (what stands above Next, what is
/// done once it is shown) the lines of one kind are a list and two kinds
/// are two.
enum PaneRun: Equatable {
    /// A named part's one list.
    case list
    case rows
    case meetings
    /// The small lines of what is done.
    case lines
    /// The lines that stand for more, where no head names their part:
    /// what looks done, what is done.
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
    /// - Parameters:
    ///   - showsDone: what is done is shown under its line, which then
    ///     stands by itself.
    ///   - named: the item stands under the head of a named part, where
    ///     every closed line is of the part's one list.
    static func of(_ item: PaneItem, open: Set<String>, showsDone: Bool = false, named: Bool = false) -> PaneRun? {
        let run: PaneRun? =
            switch item {
            case let .row(row) where row.trailing == .waits || !(row.state == .now || open.contains("row:" + row.id)): .rows
            // A project's updates, closed: opened in place the row is its own card.
            case .update where !open.contains(item.id): .rows
            case let .meeting(meeting) where meeting.off || !(meeting.leads || open.contains("meeting:" + meeting.id)): .meetings
            case .line: .stands
            case .earlier where !showsDone: .stands
            // One quiet line ("Reading the calendar…") is a line of its part's list, and words on the ground elsewhere.
            case .note where named: .list
            default: nil
            }
        return named && run != nil ? .list : run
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
    /// The run it is drawn in; nil for a thing drawn by itself.
    var run: PaneRun?

    var id: String { item.id }

    /// - Parameter named: the items are a named part's, under its head:
    ///   its closed lines are one list (`PaneRun.list`).
    static func slots(of items: [PaneItem], open: Set<String>, showsDone: Bool = false, named: Bool = false) -> [PaneSlot] {
        let runs = items.map { PaneRun.of($0, open: open, showsDone: showsDone, named: named) }
        return zip(items, zip(PaneRun.joins(runs), runs)).map { PaneSlot(item: $0, joins: $1.0, run: $1.1) }
    }
}

/// Things of the day in the order given, one place each, as a part of the
/// day draws its own: a sheet of the design guide, a run of rows.
struct PaneItemsView: View {
    @Environment(\.sizes) private var sizes
    var items: [PaneItem]
    /// They are drawn as a named part draws its own under its head: one list.
    var named = false

    @Environment(PaneViewState.self) private var state

    var body: some View {
        let slots = PaneSlot.slots(of: items, open: state.inPlace, showsDone: state.showsDone, named: named)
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
        /// A part's head: its name and its door. "Updates" and "All
        /// updates, 12"; "Next" and "All tasks, 80"; "Today", and "Plan"
        /// once the plan is saved. Drawn wherever the part has a door or
        /// holds anything.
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
    /// join within a part and never across two. Under the head of a named
    /// part the closed lines are one list; above the named parts, where
    /// nothing is named, a task's row and a meeting's line are lines of
    /// two kinds.
    static func places(of pane: PanePresentation, in sections: [PaneSection], open: Set<String>, showsDone: Bool) -> [PanePlace] {
        var out: [PanePlace] = []
        /// A named part's own places under its head: its closed lines are one list.
        func listed(_ items: [PaneItem]) {
            for slot in PaneSlot.slots(of: items, open: open, showsDone: showsDone, named: true) {
                out.append(PanePlace(id: slot.id, kind: .slot(slot), joined: slot.joins.above))
            }
        }
        for section in sections {
            switch section {
            case .above:
                for slot in PaneSlot.slots(of: pane.above, open: open, showsDone: showsDone) {
                    out.append(PanePlace(id: slot.id, kind: .slot(slot), joined: slot.joins.above))
                }
            case .updates:
                // Updates is headed while it is drawn at all, over its rows and over none: its door is the way to
                // everything that came in, new or read.
                guard let updates = pane.updates else { continue }
                out.append(PanePlace(id: "updates:head", kind: .head(updates.head)))
                listed(updates.items)
            case .next:
                out += next(pane.next, open: open, showsDone: showsDone)
            case .today:
                // A named part is headed wherever it has a door or holds anything: the way back into the plan
                // stands over a Today that holds nothing too, and no name is drawn over nothing.
                if pane.today.door != nil || !pane.today.items.isEmpty { out.append(PanePlace(id: "today:head", kind: .head(pane.today.head))) }
                listed(pane.today.items)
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
    /// and a part with neither draws no name over nothing. Everything
    /// under the head is Next's one list, on one surface: the line that
    /// says Next holds more joins the row over it, what it opens to
    /// follows it in Next's order, and the line of what looks done ends
    /// the list. So the runs are worked out over all of them at once.
    /// What Next says in its rows' place is words on the ground, and joins
    /// nothing; a row opened in place is a card of its own.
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
        let runs: [PaneRun?] = pieces.map { piece in
            switch piece {
            case let .item(item): PaneRun.of(item, open: open, showsDone: showsDone, named: true)
            case .more: .list
            case .quiet: nil
            }
        }
        var out: [PanePlace] = []
        if next.door != nil || !next.listed.isEmpty || next.more != nil { out.append(PanePlace(id: "next:head", kind: .head(next.head))) }
        for (piece, (joins, run)) in zip(pieces, zip(PaneRun.joins(runs), runs)) {
            switch piece {
            case let .item(item): out.append(PanePlace(id: item.id, kind: .slot(PaneSlot(item: item, joins: joins, run: run)), joined: joins.above))
            case let .more(more): out.append(PanePlace(id: moreID, kind: .more(more, joins), joined: joins.above))
            case let .quiet(words): out.append(PanePlace(id: "next:empty", kind: .quiet(words)))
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
    /// The room over the column's first place: none where the bar stands
    /// over the parts, and the room the day's bar takes in the first
    /// column where this column has no bar of its own (Today's, the last
    /// of three). So under the bar's row every column begins at one
    /// height, whatever begins it: a card, or a named part's head with
    /// its first line one head lower.
    var lead: CGFloat = 0

    @Environment(PaneViewState.self) private var state
    /// The fill of the selected row is one thing down the column: it moves
    /// to the row selected next, as an option list's does.
    @Namespace private var selection

    var body: some View {
        let places = PanePlace.places(of: pane, in: sections, open: state.inPlace, showsDone: state.showsDone)
        VStack(alignment: .leading, spacing: 0) {
            ForEach(places) { place in
                let first = place.id == places.first?.id
                PanePlaceView(place: place, selection: selection)
                    .padding(.top, top(place, first: first))
                    .id(place.id)
                    .transition(.arrive)
            }
        }
    }

    /// The room above a place: the column's lead over its first, none
    /// between two lines of one surface, and a little more above a part's
    /// name.
    private func top(_ place: PanePlace, first: Bool) -> CGFloat {
        if first { return lead }
        if place.joined { return 0 }
        if place.isHead { return sizes.gap + sizes(6) }
        return sizes.gap
    }
}

extension PanePlace {
    /// It is the head of a named part.
    var isHead: Bool {
        if case .head = kind { true } else { false }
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
    @Environment(\.sizes) private var sizes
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
        case let .update(row): UpdateRowView(row: row, joins: slot.joins)
        case let .earlier(earlier): EarlierView(earlier: earlier, joins: slot.joins)
        // A row that stands open in place is a card, which is what is being read: only a closed line is drawn
        // as selected.
        case let .row(row): RowView(row: row, joins: slot.joins).selectedLine(slot.id == selectedRow && !state.isOpen(slot.id), in: selection)
        case let .meeting(meeting): MeetingRowView(meeting: meeting, joins: slot.joins)
        case let .unfinished(card): UnfinishedCardView(card: card)
        case let .line(line): DayLineView(line: line, joins: slot.joins)
        case let .note(note):
            if slot.run == .list {
                // A line of its part's list: on the list's surface, as tall as a line, its words where a line's
                // title starts.
                NoteLineView(note: note)
                    .padding(.leading, sizes.leadBox + sizes.lead)
                    .frame(minHeight: sizes.target)
                    .rowLine(slot.joins.above)
                    .panel(.line(slot.joins))
            } else {
                NoteLineView(note: note)
            }
        case let .now(now): NowLineView(now: now)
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
