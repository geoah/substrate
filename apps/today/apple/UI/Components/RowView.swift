import SubstrateUI
import SwiftUI
import TodayCore

/// The head of a thing in the day: its icon, its title, one line. On the
/// current item it is larger; the flag's stripe runs down its leading
/// edge.
struct RowHead: View {
    enum Size {
        /// A line of a list.
        case line
        /// A row opened in place.
        case open
        /// The current item.
        case lead
    }

    var icon: Icon
    var title: String
    /// What it is inside, said under the title: "In Triage the Vigil findings".
    var context: String? = nil
    var line: String?
    var stripe: Stripe = .none
    var size: Size = .line
    var struck = false
    /// The most lines the title runs to: two in a list, where a long name
    /// is cut. Nil draws all of it.
    var titleLimit: Int?
    /// The most lines the line under it runs to. Nil draws all of it.
    var lineLimit: Int?
    /// What the title's first line keeps room for at its end, unseen: the
    /// control that ends a closed row, which is laid over that room. The
    /// lines under the title run under it, the row's whole width.
    var end: AnyView?
    /// The project a closed row of Next is on, said before its reason: its
    /// tile and its own name. On one line with the reason where both fit,
    /// else on a line of its own with the reason under it.
    var project: ProjectChip?
    /// What the first line under the title keeps room for at its end,
    /// unseen: the button of a first step, which the row lays over that
    /// room. The title keeps its width, and its tick its place.
    var stepRoom: AnyView?
    /// The least room the title takes down the row, where a tick ends its
    /// first line and a button ends the line under it: under a title of
    /// one line the button keeps clear of the tick's box.
    var titleRoom: CGFloat = 0
    @Environment(\.sizes) private var sizes

    var body: some View {
        // The icon stands at the middle of the title's first line, on its baseline, whatever the title's size.
        HStack(alignment: .firstTextBaseline, spacing: sizes.lead) {
            FirstLineMark(width: iconBox, font: titleFont) {
                IconView(icon: icon, size: size == .lead ? .lead : .row)
            }
            // Where a control ends the first line, what stands under the title may run under it: a little more
            // room keeps the words clear of the control's lower edge.
            VStack(alignment: .leading, spacing: size == .lead ? 4 : stepRoom != nil ? sizes.row.stepGap : end == nil ? sizes.row.textGap : sizes(3)) {
                HStack(alignment: .top, spacing: sizes.row.controlGap) {
                    Text(title)
                        .font(titleFont)
                        .foregroundStyle(struck ? AnyShapeStyle(.inkSecond) : AnyShapeStyle(.ink))
                        .strikethrough(struck)
                        .multilineTextAlignment(.leading)
                        .lineLimit(titleLimit)
                        .fixedSize(horizontal: false, vertical: true)
                        // The same words at another size are the same words growing, not one title over another.
                        .contentTransition(.interpolate)
                        .accessibilityAddTraits(size == .line ? [] : .isHeader)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    if let end { end.hidden().accessibilityHidden(true) }
                }
                .frame(minHeight: titleRoom, alignment: .top)
                if let context {
                    // In a list, where the title is cut, what it is inside is one line: the open row says all of it.
                    Text(context)
                        .font(sizes.text.footnote)
                        .foregroundStyle(.inkSecond)
                        .multilineTextAlignment(.leading)
                        .lineLimit(titleLimit == nil ? nil : 1)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if project != nil || stepRoom != nil {
                    reason
                } else if let line {
                    words(line, limit: lineLimit)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .stripe(stripe, inset: size == .lead ? 2 : 6, room: size == .lead ? 12 : 10)
        .padding(.leading, stripe.flag != nil && size == .lead ? -12 : 0)
        .accessibilityElement(children: .combine)
        .accessibilityValue(stripe.spoken)
    }

    private func words(_ line: String, limit: Int?) -> some View {
        Text(line)
            .font(size == .line ? sizes.text.second : sizes.text.body)
            .foregroundStyle(.inkSecond)
            .multilineTextAlignment(.leading)
            .lineLimit(limit)
            .fixedSize(horizontal: false, vertical: true)
            // An open row is narrower: its line breaks elsewhere, at once, and no word is seen crossing another.
            .contentTransition(.identity)
            // Other words are another line in this one's place (`face`), at its own size from the first. The same
            // text growing by a line while the day moved was drawn about its middle for a moment on an iPhone,
            // its first line over the title: "Plan the day" on a cold open, as "one left from yesterday" arrived.
            // What comes in moves with its row (`geometryGroup`), and is not put where the row will be.
            .id(line)
            .transition(.face)
            .geometryGroup()
    }

    /// Under the title of a closed row of Next: its project, the reason it
    /// is here, and the room of its first step's button, which ends the
    /// first line under the title. One line where all of it fits. Where it
    /// does not, the project has that line, with the button at its end,
    /// and the reason stands under it with the row's whole width; with no
    /// project the reason runs on beside the button. Nothing is cut for
    /// the button: a name or a reason too long for its line runs on to the
    /// next, and where not even its longest word has room beside the
    /// button (the narrowest phone, the widest button), the button has a
    /// line of its own.
    private var reason: some View {
        ViewThatFits(in: .horizontal) {
            HStack(alignment: .firstTextBaseline, spacing: sizes.row.reasonGap) {
                if let project { ProjectMark(project: project) }
                // Uncut: this arrangement is taken only where every word of the reason has room.
                if let line { Text(line).font(sizes.text.second).foregroundStyle(.inkSecond).lineLimit(1) }
                Spacer(minLength: 0)
                room
            }
            beside
            VStack(alignment: .leading, spacing: sizes.row.stepGap) {
                if let project { ProjectMark(project: project, limit: 2) }
                if let line { words(line, limit: nil) }
                HStack(spacing: 0) {
                    Spacer(minLength: 0)
                    room
                }
            }
        }
    }

    /// The button at the end of the first line under the title, and what
    /// that line says running on beside it. It asks for no more room
    /// across than its longest word and the button take: an unseen line of
    /// just those says so, and the words themselves take what they are
    /// given.
    private var beside: some View {
        ZStack(alignment: .topLeading) {
            HStack(alignment: .firstTextBaseline, spacing: sizes.row.reasonGap) {
                if let project {
                    ProjectMark(project: ProjectChip(id: project.id, name: Self.longestWord(project.name), tile: project.tile))
                } else if let line {
                    Text(Self.longestWord(line)).font(sizes.text.second).lineLimit(1)
                }
                if let stepRoom { stepRoom }
            }
            .fixedSize()
            .hidden()
            .accessibilityHidden(true)
            Group {
                if let project {
                    VStack(alignment: .leading, spacing: sizes.row.stepGap) {
                        HStack(alignment: .firstTextBaseline, spacing: sizes.row.reasonGap) {
                            ProjectMark(project: project, limit: 3).frame(maxWidth: .infinity, alignment: .leading)
                            room
                        }
                        if let line { words(line, limit: nil) }
                    }
                } else {
                    HStack(alignment: .firstTextBaseline, spacing: sizes.row.reasonGap) {
                        if let line { words(line, limit: nil).frame(maxWidth: .infinity, alignment: .leading) }
                        room
                    }
                }
            }
            .frame(idealWidth: 0, maxWidth: .infinity, alignment: .leading)
        }
    }

    /// The longest word of a line: what must have room on one line of it.
    static func longestWord(_ text: String) -> String {
        let words = text.split(separator: " ")
        return words.max { $0.count < $1.count }.map(String.init) ?? text
    }

    @ViewBuilder private var room: some View {
        if let stepRoom { stepRoom.keepsRoom() }
    }

    private var titleFont: Font {
        switch size {
        case .line: sizes.text.rowTitle
        case .open: sizes.text.openTitle
        case .lead: sizes.text.leadTitle
        }
    }

    /// The width the icon is given: a kind's glyph is larger on the current item.
    private var iconBox: CGFloat {
        if case .glyph = icon, size == .lead { return MarkSize.lead.glyphBox(sizes) }
        return sizes.leadBox
    }
}

/// Where a closed row keeps room for its first step's button: the row lays
/// the button over it.
struct StepRoom: PreferenceKey {
    static let defaultValue: Anchor<CGRect>? = nil

    static func reduce(value: inout Anchor<CGRect>?, nextValue: () -> Anchor<CGRect>?) {
        value = value ?? nextValue()
    }
}

extension View {
    /// Drawn unseen, to keep the room a control is laid over (`overRoom`):
    /// the words around it are a button of their own, and a button inside a
    /// button is neither to a screen reader.
    func keepsRoom() -> some View {
        hidden().accessibilityHidden(true).anchorPreference(key: StepRoom.self, value: .bounds) { $0 }
    }

    /// Lays a control over the room kept for it inside this view, exactly
    /// where that room is, however the words around it were arranged.
    func overRoom(@ViewBuilder _ control: @escaping () -> some View) -> some View {
        overlayPreferenceValue(StepRoom.self) { room in
            GeometryReader { proxy in
                if let room {
                    let frame = proxy[room]
                    control().frame(width: frame.width, height: frame.height).position(x: frame.midX, y: frame.midY)
                }
            }
        }
    }
}

/// A project named on a line of words: its tile, at a chip's size, and its
/// own name. It says where a thing is and is not a control: the opened
/// row's chip is what opens the project.
struct ProjectMark: View {
    @Environment(\.sizes) private var sizes
    var project: ProjectChip
    /// The most lines its name runs to: one where it shares its line with
    /// what follows it, two where the line is its own.
    var limit = 1

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: sizes(6)) {
            FirstLineMark(width: MarkSize.chip.points(sizes), font: sizes.text.second) { TileView(tile: project.tile, size: .chip) }
            Text(project.name).font(sizes.text.second).foregroundStyle(.ink)
                .multilineTextAlignment(.leading)
                .lineLimit(limit)
                .fixedSize(horizontal: false, vertical: limit > 1)
        }
        .accessibilityElement(children: .combine)
    }
}

extension Stripe {
    /// A flag is drawn in colour alone, so VoiceOver is told its word.
    var spoken: String {
        guard let flag else { return "" }
        return suggested ? "\(flag.word) flag, suggested" : "\(flag.word) flag"
    }
}

/// One row of the day. Closed it is a line of a list, two lines of words
/// and what ends it; opened in place, or as what cannot wait, it is a card
/// with its body under its head. It is one view in both: the head stays
/// where it is and grows, the body comes in under it, and the surface
/// changes from the list's to a card's (`PanelSurface`), so a row is seen
/// to open and to close.
struct RowView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.words) private var words
    var row: Row
    /// Where it stands among the closed rows around it.
    var joins = Joins()

    @Environment(PaneViewState.self) private var state
    @Environment(\.pane) private var pane
    @Environment(\.selectedRow) private var selectedRow

    private var openID: String { "row:" + row.id }

    var isCard: Bool { row.trailing != .waits && (row.state == .now || state.isOpen(openID)) }

    private var lead: Bool { row.state == .now }

    /// What finishing the row's thing waits under while it can be taken
    /// back (`Finishing`): its tick's command says. That is the row's own
    /// name for a task and a routine; a suggested task's tick finishes its
    /// task.
    private var finishKey: String {
        if case let .tick(button) = row.trailing, let key = button.command?.finishing { return key }
        return row.id
    }

    /// Crossed out: finished today, or finished a moment ago and not yet
    /// written (`Finishing`), which a tap on its tick still takes back.
    private var struck: Bool { row.state == .done || state.phase(finishKey) == .settled }

    /// A thing of Next is two lines: its name, cut at two lines of its own
    /// where it is long, and why it is there on one. What another row says
    /// under its name (a routine, the plan, the wrap) is said in full: it
    /// is a sentence, and a sentence is not cut.
    private var lineLimit: Int? {
        if isCard { return nil }
        switch row.body {
        case .task, .heard, .session: return 1
        default: return nil
        }
    }

    /// The first step's button stands on a closed row of the day and never
    /// on one that is done.
    private var step: FirstStep? { isCard || row.state == .done ? nil : row.step }

    /// A row with a first step ends its title's line with its mark laid
    /// over the room the title keeps, a chevron as a tick is: what stands
    /// under the title then has the row's whole width, and the button ends
    /// where a tick's box does.
    private var endsOverTitle: Bool { step != nil || row.project != nil }

    /// A row with no flag keeps the stripe's room while it is a line, so
    /// every row's icon stands on one line down the list.
    private var insets: EdgeInsets {
        if isCard { return EdgeInsets(top: sizes.inset, leading: sizes.inset, bottom: sizes.inset, trailing: sizes.inset) }
        return EdgeInsets(
            top: sizes.gap, leading: row.stripe.flag == nil ? sizes.row.leading : 10, bottom: sizes.gap,
            trailing: sizes.row.trailing)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            // A closed row is its head and what ends it, and no more: its project, its people and its steps are
            // in its card, which a tap opens. What ends it lies over the room its title's first line keeps, so
            // the line under the title has the row's whole width.
            HStack(alignment: .top, spacing: isCard ? sizes.row.controlGap : 0) {
                head
                if isCard, !lead {
                    IconButton(Symbol.closes, label: words.close, small: true) { state.toggle(openID) }.transition(.face)
                }
            }
            .overlay(alignment: .topTrailing) {
                if !isCard { ending(seen: true).transition(.face) }
            }
            // The first step is a button of its own, laid over the room the first line under the title keeps
            // for it at its end and not inside the head's button: the two are told apart by a screen reader,
            // and by a tap. The head says where that room is.
            .overRoom {
                if let step { stepControl(step).transition(.face) }
            }
            if isCard {
                RowBodyView(row: row)
                    .transition(.unfold)
                    // Where a reply's card stands: in this row while it is open in place, or in the day where the
                    // row is drawn in full. It shows its send only while that holds (`CardPlace`).
                    .environment(\.cardPlace, state.isOpen(openID) ? .row(openID) : .day)
            }
        }
        .padding(insets)
        // A closed line shorter than the least height stands in the middle of it.
        .frame(minHeight: isCard ? nil : sizes.row.minimumHeight)
        .rowLine(!isCard && joins.above)
        .panel(isCard ? .card(urgent: isUrgent) : .line(joins))
        // A long press on a task's closed row, a suggested one's too: the system's menu, with what else can be
        // done with it. Opened, its card holds all of that.
        .rowMenu(isCard || waits ? [] : row.menu)
        // Back from its place: the row stands opened, once for each time the owner went. It is seen to open
        // where the mark arrives while the row is on the screen; a day first drawn with the mark has it open.
        .onChange(of: returned, initial: true) { before, mark in
            if let mark { state.cameBack(to: openID, mark: mark, moving: before != mark) }
        }
    }

    /// When the owner last went to this task's place from here, where it
    /// is the place they went to last (`OpenedMark.returned`).
    private var returned: Date? {
        guard case let .task(card) = row.body, let opened = card.opened, opened.returned, row.state == .next else { return nil }
        return opened.at
    }

    // MARK: Its head

    /// The same head closed and open. Closed it is a button over the whole
    /// line, which opens the row; open it is the card's title and does
    /// nothing.
    private var head: some View {
        Button {
            guard !isCard, !waits else { return }
            // A row that opens a page opens it; every other opens in place.
            if case let .page(route) = row.trailing { pane.open(route) } else { state.toggle(openID) }
        } label: {
            HStack(alignment: .top, spacing: sizes.row.controlGap) {
                RowHead(
                    // Opened, the head does not say a reason its card says again. Closed, a step's task is said
                    // after its project on that line, and not on a line of its own as well.
                    icon: .glyph(row.glyph), title: row.title, context: isCard || row.project == nil ? row.context : nil,
                    line: isCard && (isUrgent || row.lineInCard) ? nil : row.line,
                    stripe: row.stripe, size: isCard ? (lead ? .lead : .open) : .line, struck: struck, titleLimit: isCard ? nil : 2,
                    lineLimit: lineLimit, end: isCard ? nil : AnyView(ending(seen: false)),
                    // The opened row's chip names the project, and opens it: the closed row's mark steps aside.
                    project: isCard ? nil : row.project, stepRoom: step.map { AnyView(stepControl($0)) },
                    titleRoom: step != nil && ticks ? sizes.tick + sizes(2) : 0
                )
                .frame(maxWidth: .infinity, alignment: .leading)
                // The chevron is part of what it opens: a tap on it opens the row as a tap on its words does. It
                // stands at the middle of the title's first line, and ends where a tick's box does on another row.
                if !isCard, !endsOverTitle, let turn = chevronTurn {
                    chevron(turn).transition(.face)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .allowsHitTesting(!isCard && !waits)
        .accessibilityRemoveTraits(isCard || waits ? .isButton : [])
        .accessibilityHint(isCard || waits ? "" : (opensPage ? "Opens its page" : selects ? "Shows its page beside the day" : "Opens in place"))
        // The assistant's mark says a suggested task to the eye: a screen reader is told in words.
        .accessibilityValue(row.state == .done ? "Finished" : isSuggested ? Row.suggestedTask : "")
        // What a long press offers is the row's own actions to a screen reader.
        .rowActions(isCard || waits ? [] : row.menu)
        .accessibilityAddTraits(selectedRow == openID ? .isSelected : [])
    }

    /// What ends a closed row: its first step as a button, or its tick. It
    /// stands at the middle of the title's first line, as a chevron and a
    /// meeting's marks do, and its target is a whole 44 points around it,
    /// into the row's own room above and below. The head draws it unseen
    /// to keep its room (`seen` false), and the row lays the real one over
    /// that room, beside the head's own button and not inside it.
    @ViewBuilder private func ending(seen: Bool) -> some View {
        if case let .tick(button) = row.trailing {
            Text(verbatim: "H")
                .font(sizes.text.rowTitle)
                .hidden()
                .frame(width: sizes.target)
                // While a choice of the row's menu waits to be taken back, it waits here, in the tick's place.
                .overlay { if seen { PaneButton(state.ticking(button, menu: row.menu), small: true) } }
        } else if endsOverTitle, let turn = chevronTurn {
            // The arrow is part of what the row's own button opens: a tap on it falls through to the row.
            chevron(turn).padding(.leading, sizes.row.controlGap).allowsHitTesting(false)
        }
    }

    private func chevron(_ turn: RowChevron.Turn) -> some View {
        FirstLineMark(width: sizes.row.chevron) { RowChevron(turn: turn) }.padding(.trailing, sizes.row.chevronInset)
    }

    /// The button of a row's first step, at the middle of the first line
    /// under the title and no taller than it: the row is as tall with it
    /// as without. Under a tick its target hangs below it, so a touch on
    /// the tick's box is never the button's. A step that is taken in the
    /// row opens it, or, beside the page column, selects it and has its
    /// page show where the step is taken (`PaneViewState.take`).
    private func stepControl(_ step: FirstStep) -> some View {
        FirstLineControl(font: sizes.text.second) {
            StepButton(step: step, below: ticks, beside: selects) { state.take(row.part(of: step), in: openID) }
        }
    }

    /// A tap selects the row and opens nothing in place: its page stands
    /// in the page column beside the day.
    private var selects: Bool { state.selects.contains(openID) }

    /// The row ends with a tick: a task's, and a suggested task's.
    private var ticks: Bool {
        if case .tick = row.trailing { true } else { false }
    }

    /// The arrow a closed row ends with: down where it opens in place,
    /// right where it opens a page. A row that ends with a tick has none,
    /// and nor has one that waits to be read.
    private var chevronTurn: RowChevron.Turn? {
        switch row.trailing {
        case .tick, .waits: nil
        case .page: .page
        case .opens: .closed
        }
    }

    /// Its records are not read yet: it is drawn as a line and opens nothing.
    private var waits: Bool { row.trailing == .waits }

    private var opensPage: Bool {
        if case .page = row.trailing { true } else { false }
    }

    private var isUrgent: Bool {
        if case .urgent = row.body { true } else { false }
    }

    /// What the assistant suggests: said to VoiceOver, which the mark and the hollow stripe say to the eye.
    private var isSuggested: Bool {
        if case .heard = row.body { true } else { row.glyph == .moss }
    }
}

/// What an open row holds under its head, by what the row is.
struct RowBodyView: View {
    @Environment(\.sizes) private var sizes
    var row: Row

    var body: some View {
        switch row.body {
        case let .routine(card): RoutineCardView(card: card, scope: row.id)
        case let .yesterday(card): YesterdayCardView(card: card)
        case let .heard(item): SuggestedItemView(item: item, first: true, headed: false)
        case let .plan(card): PageRowCardView(card: card)
        case let .urgent(card): UrgentCardView(card: card, line: row.line)
        case let .task(card):
            // A card is inset further than a closed row: its steps' ticks stand out by the difference, in the
            // column the row's own tick has while it is closed.
            TaskCardView(card: card, chips: row.chips, scope: row.id).environment(\.tickOutset, sizes.inset - sizes.row.trailing)
        case let .wrap(card): WrapCardView(card: card)
        case let .session(card): SessionCardView(card: card)
        }
    }
}
