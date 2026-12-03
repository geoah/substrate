import SubstrateUI
import SwiftUI
import TodayCore

// The parts of the day that are no task's row: a row of updates, earlier
// today, and the quiet lines between; and a line of a project's timeline.

/// One line of a project's timeline: a time, who in bold, what happened,
/// what was said, and where it came from. Where it names a meeting or a
/// task it opens that page. What it was written from is a row of small
/// links under its words, in the words' column.
struct TimelineLineView: View {
    @Environment(\.sizes) private var sizes
    var line: TimelineLine
    @Environment(\.pane) private var pane

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let route = line.opens {
                Button {
                    pane.open(route)
                } label: {
                    HStack(alignment: .top, spacing: 6) {
                        content
                    }
                    .frame(minHeight: sizes.target, alignment: .top)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityHint("Opens its page")
            } else {
                content
            }
            if !line.links.isEmpty { UnderTime(time: line.time) { SourceLinksView(links: line.links, quiet: true) } }
        }
    }

    private var content: some View {
        HStack(alignment: .firstTextBaseline, spacing: sizes.gap) {
            Text(line.time).font(sizes.text.time).foregroundStyle(.inkSecond)
                .frame(minWidth: sizes.timeColumn, alignment: .leading)
            VStack(alignment: .leading, spacing: 3) {
                Text("\(Text(line.who.map { $0 + " " } ?? "").fontWeight(.semibold))\(Text(line.text))")
                    .font(sizes.text.body)
                    .foregroundStyle(.ink)
                    .multilineTextAlignment(.leading)
                    .fixedSize(horizontal: false, vertical: true)
                if let quote = line.quote {
                    Text(quote).font(sizes.text.second).italic().foregroundStyle(.inkSecond)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let source = line.source { PillView(source) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .accessibilityElement(children: .combine)
    }
}

/// What stands under a timed line's words, in the words' column: the room
/// the time takes is kept by the time itself, drawn unseen, so the two
/// stay on one edge at every text size.
struct UnderTime<Content: View>: View {
    @Environment(\.sizes) private var sizes
    var time: String
    @ViewBuilder var content: () -> Content

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: sizes.gap) {
            Text(time).font(sizes.text.time).frame(minWidth: sizes.timeColumn).hidden().accessibilityHidden(true)
            content().frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

// MARK: Updates

/// One project's updates: a row of the part named Updates, and of its page.
///
/// Closed it is a line of its list, on the grid every line of the day
/// stands on: the project's tile in the box a row's glyph has, its own name
/// on one line, cut at its end, and at that line's end the one small thing
/// (`UpdateRow.End`: a pill, else how many are new) and the arrow of what
/// opens in place, where a row's is. Under the name stands the first thing
/// the row holds, with when it happened before its words, two lines at most
/// and all of them at an accessibility text size: the closed row shows the
/// thing the opened row starts with.
///
/// Opened, it is the row's own card, as a task's row opens: the same head,
/// which stays where it is and grows, with the button that closes the row
/// at the card's top right; under it that project's items and no other's,
/// three at most; the options of whose they are directly under the item
/// they are about, or after all the items, with the reason said over them,
/// where they are about the project; then "Got it" and "Open the project".
/// It is one surface that changes from the list's to a card's
/// (`PanelSurface`), so the row is seen to open and to close, and nothing
/// is put under the line as a second panel.
///
/// Where the row holds more than it lists, one line under what is listed
/// says how many ("9 earlier"), with the arrow of what opens in place. A
/// tap lists them where the line stood, and the line is gone: there is no
/// way to fold them again but to close the row, which forgets that they
/// were shown (`earlierID`), so a row opens short every time.
struct UpdateRowView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.words) private var words
    @Environment(\.dynamicTypeSize) private var typeSize
    var row: UpdateRow
    /// Where it stands among the closed rows around it.
    var joins = Joins()
    /// What keeps it open or closed. Nil is a row of the day's own
    /// ("update:<project>"); the page keeps its rows under names of its
    /// own, so a row opened in the day is not opened on the page beside it.
    var opens: String?

    @Environment(PaneViewState.self) private var state
    @Environment(\.pane) private var pane

    private var openID: String { opens ?? PaneItem.update(row).id }

    private var isCard: Bool { state.isOpen(openID) }

    /// What keeps a row's earlier items listed while the row is open, by
    /// what keeps the row open: the day's row and the page's keep their
    /// own.
    static func earlierID(_ open: String) -> String { open + ":earlier" }

    /// Opens a row that is closed and closes one that is open, in one move,
    /// and either way its earlier items are listed no more: the row opens
    /// short every time, with the line that stands for them.
    static func flip(_ open: String, in state: PaneViewState) { state.toggle(open, closing: earlierID(open)) }

    /// What an opened row lists under its name: the three it lists, and
    /// under them its earlier ones once their line was tapped.
    static func listed(_ row: UpdateRow, open: String, in state: PaneViewState) -> [UpdateItem] {
        row.items + (state.isOpen(earlierID(open)) ? row.earlier : [])
    }

    /// The line that stands for the earlier ones, while they are not listed.
    static func line(_ row: UpdateRow, open: String, in state: PaneViewState) -> String? {
        state.isOpen(earlierID(open)) ? nil : row.earlierLine
    }

    private var titleFont: Font { RowHead.font(isCard ? .open : .line, sizes) }

    /// The room the flag's stripe takes, which a row with no flag keeps
    /// while it is a line, so every row's tile stands on one line down the
    /// list.
    private var stripeRoom: CGFloat { row.stripe.flag == nil ? 0 : 10 }

    private var insets: EdgeInsets {
        if isCard { return EdgeInsets(top: sizes.inset, leading: sizes.inset, bottom: sizes.inset, trailing: sizes.inset) }
        return EdgeInsets(top: sizes.gap, leading: row.stripe.flag == nil ? sizes.row.leading : 10, bottom: sizes.gap, trailing: sizes.row.trailing)
    }

    /// Where the row's words start past the head's own leading edge: what
    /// an opened row holds stands under the project's name, on its edge.
    private var wordsStart: CGFloat { stripeRoom + sizes.leadBox + sizes.lead }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            // The button that closes an opened row is laid over the room its name keeps, beside the head's own
            // button and not inside it.
            head.overlay(alignment: .topTrailing) {
                if isCard {
                    EndRoom(font: titleFont) { IconButton(Symbol.closes, label: words.close, small: true) { Self.flip(openID, in: state) } }
                        .transition(.face)
                }
            }
            if isCard {
                opened.padding(.leading, wordsStart).transition(.unfold)
            }
        }
        .padding(insets)
        // A closed line shorter than the least height stands in the middle of it, and never lower than what it holds.
        .frame(minHeight: isCard ? nil : sizes.row.minimumHeight)
        .fixedSize(horizontal: false, vertical: true)
        .rowLine(!isCard && joins.above)
        .panel(isCard ? .card() : .line(joins))
    }

    // MARK: Its head

    /// The same head closed and open. Closed it is a button over the whole
    /// line, which opens the row; open it is the card's title and does
    /// nothing.
    private var head: some View {
        Button {
            guard !isCard else { return }
            Self.flip(openID, in: state)
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: sizes.lead) {
                // The tile's box is kept where there is none (what is on no project), so every name starts on one edge.
                FirstLineMark(width: sizes.leadBox, font: titleFont) {
                    if let tile = row.tile { TileView(tile: tile, size: .row) }
                }
                VStack(alignment: .leading, spacing: 0) {
                    HStack(alignment: .firstTextBaseline, spacing: sizes.row.controlGap) {
                        Text(row.name)
                            .font(titleFont)
                            .foregroundStyle(row.read ? AnyShapeStyle(.inkSecond) : AnyShapeStyle(.ink))
                            .multilineTextAlignment(.leading)
                            // One line, cut at its end: what ends the line keeps its place. At an accessibility
                            // text size one line holds few letters, and the name has two.
                            .lineLimit(isCard ? nil : stacks ? 2 : 1)
                            .fixedSize(horizontal: false, vertical: true)
                            // An open row is narrower and its name larger: it changes at once, and the row is seen to grow around it.
                            .contentTransition(.identity)
                            .accessibilityAddTraits(isCard ? .isHeader : [])
                            .frame(maxWidth: .infinity, alignment: .leading)
                        if isCard {
                            EndRoom(font: titleFont) {}.hidden().accessibilityHidden(true)
                        } else {
                            if !stacks, let end = row.end { FirstLineWord(font: titleFont) { endMark(end) }.padding(.leading, sizes.row.controlGap) }
                            // The arrow is part of what the row's button opens, and ends where a tick's box does on another row.
                            FirstLineMark(width: sizes.row.chevron, font: titleFont) { RowChevron(turn: .closed) }
                                .padding(.trailing, sizes.row.chevronInset)
                                .transition(.face)
                        }
                    }
                    .fixedSize(horizontal: false, vertical: true)
                    if !isCard {
                        // At an accessibility text size the one small thing has a line of its own, under the name.
                        if stacks, let end = row.end { endMark(end).padding(.top, sizes(4)) }
                        if let lead = row.items.first { leadLine(lead).padding(.top, sizes(3)) }
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            // Opened, the head is the name's line alone: the stripe runs the height of that line, beside the tile.
            .stripe(row.stripe, inset: isCard ? 2 : 6, room: 10)
            .contentShape(Rectangle())
            .accessibilityElement(children: .combine)
            .accessibilityValue(row.stripe.spoken)
        }
        .buttonStyle(.plain)
        .allowsHitTesting(!isCard)
        .accessibilityRemoveTraits(isCard ? .isButton : [])
        .accessibilityHint(isCard ? "" : "Opens in place")
    }

    /// At an accessibility text size the name's line holds the name and
    /// the arrow alone.
    private var stacks: Bool { typeSize.isAccessibilitySize }

    /// The one small thing that ends the name's line: a pill, or how many
    /// are new in quiet words.
    @ViewBuilder private func endMark(_ end: UpdateRow.End) -> some View {
        switch end {
        case let .pill(pill): PillView(pill)
        case let .count(count):
            Text(count).font(sizes.text.footnote.weight(.medium).monospacedDigit()).foregroundStyle(.inkSecond).lineLimit(1)
                // A count that changes is the same line counting, not one line over another.
                .contentTransition(.numericText())
        }
    }

    /// The first thing the row holds, as the closed row says it: when it
    /// happened, then its own words, two lines at most and all of them at
    /// an accessibility text size.
    private func leadLine(_ item: UpdateItem) -> some View {
        UpdateWords(when: row.when, text: item.text, read: row.read)
            .lineLimit(typeSize.isAccessibilitySize ? nil : 2)
            .fixedSize(horizontal: false, vertical: true)
            // Another thing leading the row is another line in this one's place (`face`), at its own size from the
            // first, and what comes in moves with its row (`geometryGroup`).
            .id(item.id)
            .transition(.face)
            .geometryGroup()
    }

    // MARK: Opened

    /// What the opened row holds, under its name: the items it lists, the
    /// newest first, three at most; the decision of whose they are,
    /// directly under the item it is about; one line for the earlier ones,
    /// or those themselves once it was tapped; the decision that is the
    /// project's, after them all; then what is done with them.
    private var opened: some View {
        // One view that arrives, with the spacing of the list it is: a transition on several views at once lays them out as its own.
        VStack(alignment: .leading, spacing: sizes(14)) {
            ForEach(row.items) { item($0) }
            if let line = Self.line(row, open: openID, in: state) {
                // The line is a whole target tall, and its words stand where an item's do.
                OpensToList(id: Self.earlierID(openID), font: sizes.text.bodyStrong) {
                    Text(line).font(sizes.text.bodyStrong).foregroundStyle(.ink).multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .accessibilityLabel(row.earlierSpoken ?? line)
                .transition(.face)
            } else if !row.earlier.isEmpty {
                // They are listed where their line stood, as one list that unfolds from it.
                VStack(alignment: .leading, spacing: sizes(14)) {
                    ForEach(row.earlier) { item($0) }
                }
                .transition(.unfold)
            }
            // A decision that is the project's, and no item's, is read after the things it is about: it stands
            // after the last of them and before what is done with them.
            if let decision = row.decision, !row.items.contains(where: { $0.id == decision.under }) {
                UpdateDecisionView(decision: decision)
            }
            if row.gotIt != nil || row.open != nil {
                WrapLayout(spacing: sizes.betweenButtons) {
                    // Read, the row closes: in the day it then leaves, and on the page it stays, quiet.
                    if let gotIt = row.gotIt {
                        PaneButton(gotIt) {
                            pane.perform(gotIt)
                            Self.flip(openID, in: state)
                        }
                    }
                    if let open = row.open { PaneButton(open) }
                }
            }
        }
    }

    /// One thing the row lists, with the decision that is about it under it.
    private func item(_ item: UpdateItem) -> some View {
        VStack(alignment: .leading, spacing: sizes(10)) {
            UpdateItemView(item: item)
            if let decision = row.decision, decision.under == item.id { UpdateDecisionView(decision: decision) }
        }
    }
}

/// When a thing happened and then its own words, as one run of text: the
/// time in the type every time has, the words in the body's. What is read
/// is drawn in the second ink.
struct UpdateWords: View {
    @Environment(\.sizes) private var sizes
    var when: String
    var text: String
    var read = false

    var body: some View {
        let ink: Color = read ? .inkSecond : .ink
        Text("\(Text(when).font(sizes.text.time).foregroundStyle(read ? Color.inkSecond : Color.ink)) \(Text(text).font(sizes.text.body).foregroundStyle(ink))")
            .multilineTextAlignment(.leading)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// A small thing as wide as its own words (a pill, a count) at the middle
/// of the first line of the words it stands beside, with no height of its
/// own: a line with one is as tall as a line without. An unseen letter in
/// the words' font gives that line's place and its baseline.
struct FirstLineWord<Content: View>: View {
    var font: Font
    @ViewBuilder var content: () -> Content

    var body: some View {
        ZStack {
            Text(verbatim: "H").font(font).fixedSize().hidden().accessibilityHidden(true)
            // Its own words are never the stack's first baseline: the unseen letter's is.
            content().fixedSize().frame(height: 0).alignmentGuide(.firstTextBaseline) { _ in .greatestFiniteMagnitude }
        }
        .alignmentGuide(.firstTextBaseline) { $0[.firstTextBaseline] }
    }
}

/// One thing that came in, in an opened row of updates: its time and all
/// of its words, where it came from, and under them the links to what it
/// was written from. The first of an earlier day says the day over it.
/// What is read is dimmed. Something marked urgent that the assistant
/// holds back carries the urgent pill, and its options under it.
struct UpdateItemView: View {
    @Environment(\.sizes) private var sizes
    var item: UpdateItem

    var body: some View {
        VStack(alignment: .leading, spacing: sizes(6)) {
            VStack(alignment: .leading, spacing: sizes(3)) {
                if let day = item.day {
                    Text(day).font(sizes.text.sectionLabel).foregroundStyle(.inkSecond)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .accessibilityAddTraits(.isHeader)
                }
                if let pill = item.pill { PillView(pill) }
                UpdateWords(when: item.time, text: item.text, read: item.read).fixedSize(horizontal: false, vertical: true)
                if let source = item.source {
                    Text(source).font(sizes.text.footnote).foregroundStyle(.inkSecond)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .accessibilityElement(children: .combine)
            if !item.links.isEmpty { SourceLinksView(links: item.links, quiet: true) }
            if let marked = item.marked { MarkedBlockView(block: marked) }
        }
    }
}

/// Whether a project's updates are the owner's to take: the one list of
/// its two options, and over it the reason, where that is a sentence of
/// its own and not the words of the item the list stands under. A tap
/// answers at once, and the choice stays, filled.
struct UpdateDecisionView: View {
    @Environment(\.sizes) private var sizes
    var decision: UpdateDecision

    var body: some View {
        VStack(alignment: .leading, spacing: sizes(6)) {
            if let question = decision.question {
                Text(question).font(sizes.text.bodyStrong).foregroundStyle(.ink)
                    .multilineTextAlignment(.leading)
                    .fixedSize(horizontal: false, vertical: true)
            }
            OptionListView(decision.options)
            if let chosen = decision.chosen { SavedLine(chosen) }
        }
    }
}

/// What is done today, as one line that says how many: "Earlier today, 13
/// tasks and 4 routines done". It starts closed; the line shows or hides what is done, and the
/// device keeps the choice. Shown, what was finished is a closed row,
/// crossed out, with a filled tick that takes it back; a meeting that
/// ended is a dimmed row; the rest are small lines with a time. All in one
/// order, by when it happened. What is done unfolds from under the line,
/// and the day below moves to make room.
struct EarlierView: View {
    @Environment(\.sizes) private var sizes
    var earlier: EarlierPresentation
    /// Where the closed line stands among the lines around it.
    var joins = Joins()

    @Environment(PaneViewState.self) private var state

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button {
                state.show(done: !state.showsDone)
            } label: {
                LineFace(glyph: .clock, title: "\(earlier.title), \(earlier.count)", turn: state.showsDone ? .open : .closed)
            }
            .buttonStyle(.plain)
            .accessibilityHint(state.showsDone ? "Hides what is done" : "Shows what is done")
            .rowLine(joins.above)
            .panel(.line(joins))
            if state.showsDone {
                ForEach(EarlierSlot.slots(of: earlier.entries, open: state.opened)) { slot in
                    EarlierSlotView(slot: slot)
                        .padding(.top, slot.joins.above ? 0 : sizes.gap)
                        .transition(.unfold)
                }
            }
        }
    }
}

/// What is done as it is drawn: one place for each row, each meeting and
/// each small line, in the day's own way (`PaneSlot`): closed rows that
/// follow each other read as one list, meetings as another, and each run
/// of small lines as one of its own.
struct EarlierSlot: Identifiable {
    enum Kind {
        case pane(PaneSlot)
        case line(EarlierPresentation.Line)
    }

    var id: String
    var kind: Kind
    var joins: Joins

    static func slots(of entries: [EarlierPresentation.Entry], open: Set<String>) -> [EarlierSlot] {
        let runs: [PaneRun?] = entries.map { entry in
            switch entry {
            case let .row(row): PaneRun.of(.row(row), open: open)
            case let .meeting(meeting): PaneRun.of(.meeting(meeting), open: open)
            case .line: .lines
            }
        }
        return zip(entries, PaneRun.joins(runs)).map { entry, joins in
            switch entry {
            case let .row(row): EarlierSlot(id: "done:" + entry.id, kind: .pane(PaneSlot(item: .row(row), joins: joins)), joins: joins)
            case let .meeting(meeting):
                EarlierSlot(id: "done:" + entry.id, kind: .pane(PaneSlot(item: .meeting(meeting), joins: joins)), joins: joins)
            case let .line(line): EarlierSlot(id: entry.id, kind: .line(line), joins: joins)
            }
        }
    }
}

/// One thing that is done, in its place.
struct EarlierSlotView: View {
    var slot: EarlierSlot

    var body: some View {
        switch slot.kind {
        case let .pane(pane): PaneSlotView(slot: pane)
        case let .line(line): EarlierLineView(line: line, joins: slot.joins)
        }
    }
}

/// One small line of what is done: a time, what happened, and a way to
/// open it where there is one. Lines that follow each other share a
/// surface.
struct EarlierLineView: View {
    @Environment(\.sizes) private var sizes
    var line: EarlierPresentation.Line
    var joins = Joins()

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: sizes.gap) {
            Text(line.time).font(sizes.text.time).foregroundStyle(.inkSecond)
                .frame(minWidth: sizes.timeColumn, alignment: .leading)
            Text(line.text).font(sizes.text.second).foregroundStyle(.inkSecond)
                .multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
            if let button = line.button { PaneButton(button, small: true) }
        }
        .padding(.vertical, 5)
        .padding(.horizontal, 12)
        .padding(.top, joins.above ? 0 : 6)
        .padding(.bottom, joins.below ? 0 : 6)
        .panel(.line(joins), radius: 18)
    }
}

/// One quiet line of the day, with a way back to what it names where it
/// has one: what is still being read ("Reading the calendar…"). It stands
/// on the day's own grid, where what Next says in its rows' place does.
struct NoteLineView: View {
    @Environment(\.sizes) private var sizes
    var note: NoteLine

    var body: some View {
        HStack(alignment: .center, spacing: 8) {
            Text(note.text).font(sizes.text.body).foregroundStyle(.inkSecond)
                .multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
            if let button = note.button { PaneButton(button, small: true) }
        }
        .padding(.leading, sizes.row.leading)
        .padding(.trailing, sizes.row.trailing)
        .padding(.vertical, note.button == nil ? sizes.gap : 0)
        .frame(minHeight: note.button == nil ? 0 : sizes.target)
    }
}
