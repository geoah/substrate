import SubstrateUI
import SwiftUI
import TodayCore

extension PaneSizes.DayRow {
    /// Under a row's title, where a button a list gave the row ends the
    /// line under it ("Still open", "Give it to me"). The button is taller
    /// than its line, so this is what keeps it clear of the tick's box
    /// above it under a title of one line.
    var underTitle: CGFloat { sizes(10) }
    /// Between the lines under a title: the paragraph that says where a
    /// thing is and why it is here, and what a list says more of it.
    var lineGap: CGFloat { sizes(3) }
    /// From a project's tile to the words of the paragraph it leads.
    var tileGap: CGFloat { sizes(6) }
    /// What parts a project's name from the reason after it in one run of
    /// words, beside the space between them: room, and no mark.
    var reasonRoom: CGFloat { sizes(6) }
    /// From a time to the title after it on a row's first line: what a
    /// meeting's line has between its own (`MeetingRowView`).
    var timeGap: CGFloat { 8 }
}

/// The head of a thing in the day: its icon, its title, and what stands
/// under it. On the current item it is larger; the flag's stripe runs down
/// its leading edge.
///
/// It is the one head a task's row has wherever it is a line of a list:
/// in Next, on the page of every open task, among the suggested tasks,
/// under "Tasks that look done", on the page of what is not with the
/// owner, on a project's page and a person's. Its mark in the box every
/// row's mark stands in; its title, cut at two lines of its own, with what
/// ends the row on its first line; then one paragraph that says where it
/// is and why it is here: its project's tile, small, the project's own
/// name in ink (for a session, what runs it and where), and the reason in
/// the second ink, as one run of words beside the tile.
///
/// A routine's line of the clock has its time before its title, where a
/// meeting's line has its own (`time`): glyph, time, name, on one grid
/// down the day's list.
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
    /// More lines under it in the same words' style: who waits on the
    /// owner for a task the owner waits on someone else for.
    var more: [String] = []
    var stripe: Stripe = .none
    var size: Size = .line
    var struck = false
    /// The most lines the title runs to: two in a list, where a long name
    /// is cut. Nil draws all of it.
    var titleLimit: Int?
    /// The most lines what stands under the title runs to: the one line
    /// of a row that says no more, and the whole paragraph of a row that
    /// says where it is. Nil draws all of it, and so does an accessibility
    /// text size: the reason is the row's point, and at those sizes two
    /// lines hold few words.
    var lineLimit: Int?
    /// What the title's first line keeps room for at its end, unseen: the
    /// control that ends a row, which is laid over that room. The lines
    /// under the title run under it, the row's whole width.
    var end: AnyView?
    /// The project a task's row is on, said before its reason: its tile
    /// and its own name.
    var project: ProjectChip?
    /// What stands where a project does on a row that is on none and is
    /// somewhere all the same: what runs a session and where.
    var place: String?
    /// What the first line under the title keeps room for at its end,
    /// unseen: the one button a list gave the row ("Still open", "Give it
    /// to me", a session's Open where its line opens nothing), which the
    /// row lays over that room. Never a row's first step: a closed row has
    /// no button for that.
    var buttonRoom: AnyView?
    /// From the mark's box to the words. Nil is a row of the day's; a list
    /// on a card has its own (`PaneSizes.CardList.gap`).
    var gap: CGFloat?
    /// When the thing is due, "07:30": a routine's, on its line of the
    /// clock. It stands before the title, on its baseline, in the column
    /// the meetings' times stand in (`clock(_:_:)`), and what the row says
    /// under its name starts under it, where a meeting's second line
    /// does. At an accessibility text size it is the first line, with the
    /// row's mark on it, and the title has the whole column under it, as
    /// on a meeting's line; what ends the row still ends the title's line.
    var time: String?
    @Environment(\.sizes) private var sizes
    @Environment(\.dynamicTypeSize) private var typeSize

    /// The row says where it is, or has a button of its list's: what
    /// stands under its title is then the paragraph a task's row has.
    private var stands: Bool { project != nil || place != nil || buttonRoom != nil }

    /// The time is a line of its own over the title: at an accessibility
    /// text size, where a time beside a title leaves the title few words.
    private var timeOver: Bool { time != nil && typeSize.isAccessibilitySize }

    /// A time in the column the day's times stand in, as a meeting's line
    /// draws its own (`MeetingRowView.startText`): quieter than the title
    /// and a size smaller, in rounded digits of one width, and at least a
    /// time column wide, so the titles after the times start at one edge.
    static func clock(_ time: String, _ sizes: PaneSizes) -> some View {
        Text(time)
            .font(sizes.text.time)
            .foregroundStyle(.inkSecond)
            .fixedSize()
            .frame(minWidth: sizes.timeColumn, alignment: .leading)
    }

    var body: some View {
        // The icon stands at the middle of the first line of the words, on its baseline, whatever their size: the
        // title's, or the time's where the time is a line of its own.
        HStack(alignment: .firstTextBaseline, spacing: gap ?? sizes.lead) {
            FirstLineMark(width: iconBox, font: timeOver ? sizes.text.time : titleFont) {
                IconView(icon: icon, size: size == .lead ? .lead : .row)
            }
            VStack(alignment: .leading, spacing: 0) {
                if timeOver, let time { Self.clock(time, sizes).padding(.bottom, sizes.row.textGap) }
                HStack(alignment: .top, spacing: sizes.row.controlGap) {
                    // A time and the title share a baseline, and a title of two lines runs on under its own first
                    // word: a time is never left alone above its title.
                    HStack(alignment: .firstTextBaseline, spacing: sizes.row.timeGap) {
                        if !timeOver, let time { Self.clock(time, sizes).transition(.face) }
                        Text(title)
                            .font(titleFont)
                            .foregroundStyle(struck ? AnyShapeStyle(.inkSecond) : AnyShapeStyle(.ink))
                            .strikethrough(struck)
                            .multilineTextAlignment(.leading)
                            .lineLimit(titleLimit)
                            .fixedSize(horizontal: false, vertical: true)
                            // A title that opens breaks its lines elsewhere (two lines become three), and words that
                            // are moved one by one cross each other on the way: it changes at once, as the line under
                            // it does, and the row is seen to grow around it.
                            .contentTransition(.identity)
                            .accessibilityAddTraits(size == .line ? [] : .isHeader)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    if let end { end.hidden().accessibilityHidden(true) }
                }
                // As tall as its words, whatever room the row is offered. A stack offers each of its parts an equal
                // share of its room before it hands out what is left, and a title that took less than its words
                // need was drawn with the line under it over them (the review's A2: "Raise the build cache quota"
                // in a sheet of several parts).
                .fixedSize(horizontal: false, vertical: true)
                if let context {
                    // In a list, where the title is cut, what it is inside is one line: the open row says all of it.
                    Text(context)
                        .font(sizes.text.footnote)
                        .foregroundStyle(.inkSecond)
                        .multilineTextAlignment(.leading)
                        .lineLimit(titleLimit == nil ? nil : 1)
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(.top, plainGap)
                }
                if stands {
                    // The paragraph stands as near its title as the one line of a row that says no more: in a list
                    // of both, every reason is one distance under its title. A button's line keeps clear of the tick.
                    under.padding(.top, buttonRoom == nil ? plainGap : sizes.row.underTitle)
                } else if let line {
                    words(line).padding(.top, plainGap)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .stripe(stripe, inset: size == .lead ? 2 : 6, room: size == .lead ? 12 : 10)
        .padding(.leading, stripe.flag != nil && size == .lead ? -12 : 0)
        .accessibilityElement(children: .combine)
        .accessibilityValue(stripe.spoken)
    }

    /// Between a title and what stands under it. Where a control ends the
    /// first line, what stands under the title may run under it: a little
    /// more room keeps the words clear of the control's lower edge.
    private var plainGap: CGFloat { size == .lead ? 4 : size == .open || end == nil ? sizes.row.textGap : sizes(3) }

    /// The most lines a reason runs to: what the row asks for, and all of
    /// it at an accessibility text size.
    private var reasonLimit: Int? { typeSize.isAccessibilitySize ? nil : lineLimit }

    /// The type of what stands under a title.
    private var wordsFont: Font { size == .line ? sizes.text.second : sizes.text.body }

    private func words(_ line: String, limit: Int? = nil) -> some View {
        Text(line)
            .font(wordsFont)
            .foregroundStyle(.inkSecond)
            .multilineTextAlignment(.leading)
            .lineLimit(limit ?? reasonLimit)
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

    /// Where the thing is: its project's own name, or the place of one
    /// that is on no project (what runs a session, and where).
    private var standing: String? { project?.name ?? place }

    /// Under the title of a task's row: one paragraph that says where the
    /// thing is and why it is here. The owner, 3 December, of Next's rows:
    /// "I have the task name, and underneath it I have the project name,
    /// which takes up way too much space. Then it says 'due today'." The
    /// project's name had a line of its own, and the reason another.
    ///
    /// The project's tile, small, stands at the paragraph's leading edge,
    /// at the middle of its first line. Then the project's own name in ink
    /// and the reason in the second ink, as one run of words that wraps
    /// beside the tile: a second line starts where the first line's words
    /// do. It runs to a second line where it must and is cut after two,
    /// and is drawn whole at an accessibility text size. A session's row
    /// says what runs it and where in the project's place, with no tile; a
    /// row on no project says its reason alone, from where its title
    /// starts.
    ///
    /// A list may give the row one button of its own, at the end of the
    /// first line under the title (`buttonRoom`): "Still open", "Give it
    /// to me". The paragraph is then that one line where all of it fits
    /// uncut beside the button. Where it does not, the button ends the
    /// line that says where the row is, which is cut at its end before it
    /// would wrap beside the button, and why it is here stands under it
    /// with the row's whole width, as such a row always had it.
    @ViewBuilder private var under: some View {
        if let buttonRoom {
            VStack(alignment: .leading, spacing: sizes.row.lineGap) {
                beside(buttonRoom)
                ForEach(more, id: \.self) { words($0) }
            }
        } else {
            // The tile is as tall as one line of the words (`FirstLineMark`): at the top, it stands on their first.
            HStack(alignment: .top, spacing: sizes.row.tileGap) {
                tile
                VStack(alignment: .leading, spacing: sizes.row.lineGap) {
                    paragraph(limit: reasonLimit)
                    ForEach(more, id: \.self) { words($0) }
                }
            }
        }
    }

    /// The project's tile at a chip's size, at the middle of the first
    /// line of the words it leads. Nothing on a row that is on no project.
    @ViewBuilder private var tile: some View {
        if let project {
            FirstLineMark(width: MarkSize.chip.points(sizes), font: wordsFont) { TileView(tile: project.tile, size: .chip) }
        }
    }

    /// Where the thing is and why it is here, as one run of words: the
    /// first in ink, the second in the second ink, parted by room and no
    /// mark. A screen reader hears the two as it hears a list: "Lantern,
    /// Lena asked Wed 18 Nov 13:05".
    ///
    /// On one line where it fits. Where it must run to a second and each
    /// of the two fits a line whole, the reason is that second line: left
    /// to break where the words ran out, a moment was cut in two
    /// ("Finished Tue 17" over "Nov 23:08") and a time stood alone under
    /// its sentence. That costs no line, since the paragraph was two lines
    /// either way. Where either is longer than a line (a step's project
    /// and task, a check's sentence) the paragraph runs on as words do, in
    /// the lines it has (`held`).
    private func paragraph(limit: Int?) -> some View {
        Group {
            if let standing, let line, limit != 1 {
                ViewThatFits(in: .horizontal) {
                    words(run, limit: 1)
                    words(Text("\(Text(standing).foregroundStyle(.ink))\n\(Text(line).foregroundStyle(.inkSecond))"), limit: 2)
                    if let limit { held(standing, line, in: limit) } else { words(run, limit: nil) }
                }
            } else {
                words(run, limit: limit)
            }
        }
        // Other words are another paragraph in this one's place, as a row's one line is (`words`).
        .id(spoken)
        .transition(.face)
        .geometryGroup()
    }

    /// The paragraph in the `limit` lines a list gives it, where one line
    /// does not hold it and nor does a line each. All of it where those
    /// lines hold it, the words running on from the name's end. Else it is
    /// cut, and the reason is the last thing to be: it is the row's point,
    /// and left to run on, a long name (a step's project and its task)
    /// took every line and the row said no reason at all. So a name longer
    /// than its line is cut at that line's end and the reason has the last
    /// line, whole where it fits and cut at its end where it does not. A
    /// name that fits its line is never cut: the reason runs on from it
    /// and is cut after the last line.
    private func held(_ standing: String, _ line: String, in limit: Int) -> some View {
        let stacked = VStack(alignment: .leading, spacing: 0) {
            // Measured as nothing, so the pair is taken wherever the reason has room: the name takes what is there.
            Text(standing).font(wordsFont).foregroundStyle(.ink).lineLimit(max(limit - 1, 1))
                .frame(minWidth: 0, idealWidth: 0, maxWidth: .infinity, alignment: .leading)
            Text(line).font(wordsFont).foregroundStyle(.inkSecond).lineLimit(1)
        }
        .multilineTextAlignment(.leading)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(spoken)
        // As tall as its lines, whatever is laid in it: the arrangements are measured against those lines, and a
        // little more, so that words of exactly that many lines are never taken for more.
        return Text(verbatim: Array(repeating: "H", count: limit).joined(separator: "\n"))
            .font(wordsFont)
            .hidden()
            .accessibilityHidden(true)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.bottom, 2)
            .overlay(alignment: .topLeading) {
                ViewThatFits(in: .vertical) {
                    words(run, limit: nil)
                    ViewThatFits(in: .horizontal) {
                        // Where the reason fits a line.
                        stacked
                        // Else where the name does: measured as the name alone, drawn as the words running on.
                        Text(standing).font(wordsFont).lineLimit(1).fixedSize().hidden().accessibilityHidden(true)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .overlay(alignment: .topLeading) { words(run, limit: limit) }
                        // Else each is cut at the end of its line.
                        stacked
                    }
                }
            }
            .padding(.bottom, -2)
    }

    private func words(_ run: Text, limit: Int?) -> some View {
        run
            .font(wordsFont)
            .multilineTextAlignment(.leading)
            .lineLimit(limit)
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityLabel(spoken)
            .contentTransition(.identity)
    }

    /// The paragraph as a screen reader says it.
    private var spoken: String { [standing, line].compactMap { $0 }.joined(separator: ", ") }

    /// The run of words: what parts the two is a space made wider, which
    /// at a line's end takes no room, as a space does.
    private var run: Text {
        switch (standing, line) {
        case let (standing?, line?):
            return Text(
                "\(Text(standing).foregroundStyle(.ink))\(Text(verbatim: " ").kerning(sizes.row.reasonRoom))\(Text(line).foregroundStyle(.inkSecond))")
        case let (standing?, nil): return Text(standing).foregroundStyle(.ink)
        case let (nil, line?): return Text(line).foregroundStyle(.inkSecond)
        case (nil, nil): return Text(verbatim: "")
        }
    }

    /// The paragraph of a row whose list gave it a button, with the
    /// button's room at the end of its first line.
    private func beside(_ button: AnyView) -> some View {
        ViewThatFits(in: .horizontal) {
            // Uncut: this arrangement is taken only where every word of the paragraph has room on the button's line.
            HStack(alignment: .firstTextBaseline, spacing: 0) {
                led { paragraph(limit: 1) }
                Spacer(minLength: 0)
                button.keepsRoom().padding(.leading, sizes.row.reasonGap)
            }
            VStack(alignment: .leading, spacing: sizes.row.lineGap) {
                HStack(alignment: .firstTextBaseline, spacing: 0) {
                    if let standing { led { Text(standing).font(wordsFont).foregroundStyle(.ink).lineLimit(1) } }
                    Spacer(minLength: 0)
                    button.keepsRoom().padding(.leading, sizes.row.reasonGap)
                }
                if let line { words(line) }
            }
        }
    }

    /// Words on one line, led by the project's tile where the row is on one.
    private func led(@ViewBuilder _ words: () -> some View) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: sizes.row.tileGap) {
            tile
            words()
        }
    }

    private var titleFont: Font { Self.font(size, sizes) }

    /// The font of a head's title: what a mark beside its first line is laid out by.
    static func font(_ size: Size, _ sizes: PaneSizes) -> Font {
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

/// Where a row keeps room for the one button its list gave it, at the end
/// of the first line under its title: the row lays the button over it.
struct ButtonRoom: PreferenceKey {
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
        hidden().accessibilityHidden(true).anchorPreference(key: ButtonRoom.self, value: .bounds) { $0 }
    }

    /// Lays a control over the room kept for it inside this view, exactly
    /// where that room is, however the words around it were arranged.
    func overRoom(@ViewBuilder _ control: @escaping () -> some View) -> some View {
        overlayPreferenceValue(ButtonRoom.self) { room in
            GeometryReader { proxy in
                if let room {
                    let frame = proxy[room]
                    control().frame(width: frame.width, height: frame.height).position(x: frame.midX, y: frame.midY)
                }
            }
        }
    }
}

extension Stripe {
    /// A flag is drawn in colour alone, so VoiceOver is told its word.
    var spoken: String {
        guard let flag else { return "" }
        return suggested ? "\(flag.word) flag, suggested" : "\(flag.word) flag"
    }
}

/// The room a control takes at the end of a row's first line: a whole
/// target wide and as tall as that line, so a row with a control is as
/// tall as one without, and the control's target reaches into the row's
/// own room above and below. The control is laid over its middle, which is
/// the middle of the first line of the row's words.
struct EndRoom<Control: View>: View {
    @Environment(\.sizes) private var sizes
    /// The font of the words whose first line it ends.
    var font: Font
    @ViewBuilder var control: () -> Control

    var body: some View {
        Text(verbatim: "H").font(font).hidden().frame(width: sizes.target).overlay { control() }
    }
}

extension View {
    /// The order a screen reader goes through a task's row in: the row,
    /// the button its list gave it where it has one, its tick. They are
    /// laid over each other (the tick and the button stand outside the
    /// row's own button, so a tap and a screen reader tell them apart),
    /// and left to itself a screen reader went by where each begins: the
    /// tick, whose target reaches above the row's first line, then the
    /// button, then the row. The row is one group to it (`rowGroup`), and
    /// inside the group each part says its place.
    func heardFirst() -> some View { accessibilitySortPriority(3) }
    /// The row's one button, heard after the row and before its tick.
    func heardSecond() -> some View { accessibilitySortPriority(2) }
    /// What ends the row's first line, heard last: its tick, and beside it
    /// the button that closes an opened row.
    func heardLast() -> some View { accessibilitySortPriority(1) }
    /// One row as one group to a screen reader: the order of its parts is
    /// its own (`heardFirst`), and no row's part is heard among another's.
    func rowGroup() -> some View { accessibilityElement(children: .contain) }
}

extension PaneViewState {
    /// What a choice of a row's menu that waits to be taken back says, in
    /// the row's own line: "Won't do", "Bad suggestion", "Not mine". While
    /// it waits the row is drawn as a finished one is, crossed out with
    /// the way back in its tick's place, and nothing else says it was not
    /// ticked done. Nil where nothing waits, and where what waits is the
    /// tick itself.
    func choice(of tick: ButtonPresentation?, menu: [ButtonPresentation]) -> String? {
        guard let tick, let key = tick.command?.finishing, let waits = waiting(key), waits != tick.command else { return nil }
        return menu.first { $0.command == waits }?.title
    }
}

/// One row of the day. Closed it is a line of a list: its title, what
/// stands under it and what ends it. Opened in place, or as what cannot
/// wait, it is a card with its body under its head. It is one view in
/// both: the head stays where it is and grows, the body comes in under it,
/// and the surface changes from the list's to a card's (`PanelSurface`), so
/// a row is seen to open and to close.
///
/// A task's row, and a suggested task's, keeps what finishes it wherever
/// it is drawn: its tick ends its title's first line closed and opened, and
/// a long press offers its menu on both. Opened, the button that closes the
/// row stands beside the tick, at the card's top right.
struct RowView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.words) private var words
    var row: Row
    /// Where it stands among the closed rows around it.
    var joins = Joins()
    /// What keeps it open or closed. Nil is a row of the day's own
    /// ("row:<id>"); a list that keeps its rows under names of its own (the
    /// suggested tasks' page) gives it.
    var opens: String?
    /// One more line under a closed row's words, where its list says more
    /// of each row than the day does: what the assistant would do with a
    /// suggestion, or what the owner chose.
    var status: AnyView?

    @Environment(PaneViewState.self) private var state
    @Environment(\.pane) private var pane
    @Environment(\.selectedRow) private var selectedRow
    @Environment(\.dynamicTypeSize) private var typeSize

    private var openID: String { opens ?? "row:" + row.id }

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

    /// A thing of Next says where it is and why it is there in a paragraph
    /// of two lines at most, and in all of its words at an accessibility
    /// text size (`RowHead`): the reason is the row's point. What another
    /// row says under its name (a routine, the plan, the wrap) is said in
    /// full: it is a sentence, and a sentence is not cut.
    private var lineLimit: Int? {
        if isCard { return nil }
        switch row.body {
        case .task, .heard, .session: return 2
        default: return nil
        }
    }

    /// A row that says where it is (its project, a session's place) ends
    /// its title's line with its mark laid over the room the title keeps,
    /// a chevron as a tick is: what stands under the title then has the
    /// row's whole width.
    private var endsOverTitle: Bool { row.project != nil || row.place != nil }

    /// The tick that ends the title's first line: a closed row's, and an
    /// opened task's and suggested task's too, so opening a row never
    /// takes away what finishes it. An opened routine has its items' ticks
    /// and its own buttons in its card.
    private var tick: ButtonPresentation? {
        guard case let .tick(button) = row.trailing else { return nil }
        guard isCard else { return button }
        switch row.body {
        case .task, .heard: return button
        default: return nil
        }
    }

    /// A row with no flag keeps the stripe's room while it is a line, so
    /// every row's icon stands on one line down the list.
    private var insets: EdgeInsets {
        if isCard { return EdgeInsets(top: sizes.inset, leading: sizes.inset, bottom: sizes.inset, trailing: sizes.inset) }
        return EdgeInsets(
            top: sizes.gap, leading: row.stripe.flag == nil ? sizes.row.leading : 10, bottom: sizes.gap,
            trailing: sizes.row.trailing)
    }

    private var titleFont: Font { RowHead.font(isCard ? (lead ? .lead : .open) : .line, sizes) }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            // A closed row is its head and what ends it, and no more: its people and its steps are in its card,
            // which a tap opens. What ends it lies over the room its title's first line keeps, so the lines
            // under the title have the row's whole width.
            head
                .overlay(alignment: .topTrailing) {
                    if let time, typeSize.isAccessibilitySize {
                        // The time is a line of its own over the title, and the tick ends the title's line: the
                        // same line, unseen, keeps its room over the tick here.
                        VStack(alignment: .trailing, spacing: 0) {
                            RowHead.clock(time, sizes).hidden().accessibilityHidden(true).padding(.bottom, sizes.row.textGap)
                            ending(seen: true)
                        }
                    } else {
                        ending(seen: true)
                    }
                }
                // The row, then its tick: one group, in that order (`heardFirst`). The row's first step is no
                // button here: a tap opens the row, where the step is taken, and the row's menu offers it first.
                .rowGroup()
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
        // And never lower than what it holds: a frame with a least height alone takes less room than its lines
        // need where it is offered less, and they are then drawn over what stands under the row.
        .fixedSize(horizontal: false, vertical: true)
        .rowLine(!isCard && joins.above)
        .panel(isCard ? .card(urgent: isUrgent) : .line(joins))
        // A long press on a closed row of Next: the system's menu, with its first step and what else can be done
        // with it. Opened, the same menu is its head's.
        .rowMenu(isCard || waits ? [] : row.menu, perform: perform)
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

    /// What the row's own line says: why it is here; or, while a choice of
    /// its menu waits to be taken back, that choice, so a row closed as
    /// "Won't do" is not read as one ticked done.
    private var line: String? {
        if let choice = state.choice(of: tick, menu: row.menu) { return choice }
        // Opened, the head does not say a reason its card says again; and a routine's says when it is due under
        // its name, as it did, where its closed line has the time before the name.
        if isCard { return isUrgent || row.lineInCard ? nil : row.lineWithTime }
        return row.line
    }

    /// A routine's time, while its row is a closed line of the clock: it
    /// stands before the title, in the column the meetings' times stand
    /// in (`RowHead.clock`). An opened row is as it was.
    private var time: String? { isCard ? nil : row.time }

    /// How far past the title's edge the words under it start: by a
    /// project's tile and its gap, on a row that is on a project.
    private var wordsInset: CGFloat { row.project == nil ? 0 : MarkSize.chip.points(sizes) + sizes.row.tileGap }

    /// The same head closed and open. Closed it is a button over the whole
    /// line, which opens the row; open it is the card's title and does
    /// nothing, and a long press on it still offers the row's menu.
    private var head: some View {
        Button {
            guard !isCard, !waits else { return }
            // A row that opens a page opens it; every other opens in place.
            if case let .page(route) = row.trailing { pane.open(route) } else { state.toggle(openID) }
        } label: {
            HStack(alignment: .top, spacing: sizes.row.controlGap) {
                VStack(alignment: .leading, spacing: sizes.row.lineGap) {
                    RowHead(
                        // Closed, a step's task is said after its project on that line, and not on a line of its
                        // own as well.
                        icon: .glyph(row.glyph), title: row.title, context: isCard || row.project == nil ? row.context : nil, line: line,
                        stripe: row.stripe, size: isCard ? (lead ? .lead : .open) : .line, struck: struck, titleLimit: isCard ? nil : 2,
                        lineLimit: lineLimit, end: isCard && !ends ? nil : AnyView(ending(seen: false)),
                        // The opened row's chip names the project, and opens it: the closed row's mark steps aside.
                        project: isCard ? nil : row.project, place: isCard ? nil : row.place, time: time
                    )
                    if !isCard, let status {
                        // Under the row's words: where a project's tile leads them, from where they start beside it.
                        status.padding(.leading, sizes.leadBox + sizes.lead + (row.stripe.flag == nil ? 0 : 10) + wordsInset).transition(.face)
                    }
                }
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
        // What a long press offers is the row's own actions to a screen reader, on a row that is opened too.
        .rowActions(waits ? [] : row.menu, perform: perform)
        .accessibilityAddTraits(selectedRow == openID ? .isSelected : [])
        .heardFirst()
        // Opened, the head is no button and takes no touch: a long press on it is taken by what lies behind it,
        // which has the row's menu, and lifts the row's own line as the menu's picture. It is there only while
        // the row is open, so a closed row has one menu, its own.
        .background {
            if isCard, !waits, !row.menu.isEmpty {
                Color.clear.contentShape(Rectangle()).rowMenu(row.menu, perform: perform) { lifted }
            }
        }
    }

    /// Does what an entry of the row's menu says, as any button does
    /// (`PaneActions.perform`). The entry of the row's first step
    /// (`Row.stepEntry`) does what the step's own button did while a
    /// closed row had one. A step that leaves the app (Open) is all in its
    /// entry: its command, and its address. A step that is taken in the
    /// row (Answer, Start a session) opens the row, or, beside the page
    /// column, selects it and has its page show where the step is taken
    /// (`PaneViewState.take`). On a row that stands open already the row
    /// stays open, and the part the step is taken in is brought into view.
    private func perform(_ entry: ButtonPresentation) {
        guard let step = row.step, step.opensRow, entry == row.stepEntry else { return pane.perform(entry) }
        if let command = step.command { pane.send(command) }
        let part = row.part(of: step)
        if state.isOpen(openID) { state.seek(part) } else { state.take(part, in: openID) }
    }

    /// The row as the system lifts it over an opened row's menu: its
    /// closed line, on a card's fill.
    private var lifted: some View {
        RowHead(
            icon: .glyph(row.glyph), title: row.title, context: row.project == nil ? row.context : nil, line: row.line, stripe: row.stripe,
            struck: struck, titleLimit: 2, lineLimit: 2, project: row.project, place: row.place
        )
        .padding(sizes.inset)
        .frame(width: sizes(320), alignment: .leading)
        .background(.card)
    }

    /// Whether something ends an opened row's first line over the room
    /// its title keeps: its tick, and the button that closes it.
    private var ends: Bool { tick != nil || !lead }

    /// What ends a row's first line: its tick, and on an opened row the
    /// button that closes it beside the tick, at the card's top right.
    /// Each stands at the middle of the title's first line, as a chevron
    /// and a meeting's marks do, and its target is a whole 44 points
    /// around it, into the row's own room above and below. The head draws
    /// them unseen to keep their room (`seen` false), and the row lays the
    /// real ones over that room, beside the head's own button and not
    /// inside it.
    @ViewBuilder private func ending(seen: Bool) -> some View {
        HStack(alignment: .top, spacing: 0) {
            if let tick {
                // While a choice of the row's menu waits to be taken back, it waits here, in the tick's place.
                EndRoom(font: titleFont) { if seen { PaneButton(state.ticking(tick, menu: row.menu), small: true).heardLast() } }
            } else if !isCard, endsOverTitle, let turn = chevronTurn {
                // The arrow is part of what the row's own button opens: a tap on it falls through to the row.
                chevron(turn).padding(.leading, sizes.row.controlGap).allowsHitTesting(false)
            }
            if isCard, !lead {
                EndRoom(font: titleFont) {
                    if seen { IconButton(Symbol.closes, label: words.close, small: true) { state.toggle(openID) } }
                }
                .transition(.face)
            }
        }
    }

    private func chevron(_ turn: RowChevron.Turn) -> some View {
        FirstLineMark(width: sizes.row.chevron) { RowChevron(turn: turn) }.padding(.trailing, sizes.row.chevronInset)
    }

    /// A tap selects the row and opens nothing in place: its page stands
    /// in the page column beside the day.
    private var selects: Bool { state.selects.contains(openID) }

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

/// A task's row where it is a line of a list that is not the day's own
/// row: on the page of every open task, on the page of what is not with
/// the owner, on a project's page and a person's, and under "Tasks that
/// look done". It is Next's row (`RowHead`): its mark, its title cut at
/// two lines with its tick on the first, and under it where it is and why
/// it is here, with the one button its list gave it, where it has one, at
/// the end of that first line. A tap on its words does what its list says
/// (it opens the task's page, or the row in place); a long press offers
/// its menu; and a screen reader goes through it as the row, its button,
/// its tick.
///
/// A session's row on such a list is the same row with no tick: what runs
/// it and where stands where a task's project does.
struct TaskRowLine: View {
    /// The grid of the list it stands in.
    enum Grid {
        /// The day's own (`PaneSizes.DayRow`): a row on a list's surface on
        /// the ground, as Next's rows are.
        case day
        /// A list on a card (`PaneSizes.CardList`): the flag's stripe at
        /// the card's own edge, and what ends the row in a column a whole
        /// target wide at the card's other edge.
        case card
    }

    var grid: Grid = .card
    var icon: Icon = .glyph(.task)
    var title: String
    var context: String?
    var project: ProjectChip?
    var place: String?
    var line: String?
    /// More lines of its reason.
    var more: [String] = []
    var pill: Pill?
    /// On a tinted box, where a pill's pale fill would not show.
    var onTint = false
    var stripe: Stripe = .none
    /// Drawn finished whatever waits: a task that is done, on a list that
    /// shows such.
    var done = false
    var tick: ButtonPresentation?
    var menu: [ButtonPresentation] = []
    /// The row's one button, at the end of the line that says where it
    /// is: "Still open", "Give it to me".
    var button: ButtonPresentation?
    /// The same place, where the button is a first step: a session's Open.
    var step: FirstStep?
    /// Whether it is opened in place, on a list whose rows open so: its
    /// words are then drawn whole, and the button that closes it stands
    /// beside its tick. Nil on a list whose rows open their page.
    var open: Bool?
    /// What a screen reader is told with the row, beside its flag: that
    /// it is a suggested task.
    var value = ""
    var hint = "Opens its page"
    /// What a tap on its words does. Nil where it does nothing.
    var action: (() -> Void)?

    @Environment(\.sizes) private var sizes
    @Environment(\.words) private var words
    @Environment(\.pane) private var pane
    /// Absent where a line is drawn outside the day's screen.
    @Environment(PaneViewState.self) private var state: PaneViewState?

    /// Crossed out: done, or finished a moment ago and not yet written
    /// (`Finishing`), which a tap on its tick still takes back.
    private var struck: Bool {
        if done { return true }
        guard let key = tick?.command?.finishing else { return false }
        return state?.phase(key) == .settled
    }

    private var isOpen: Bool { open == true }

    /// Where the head's words start past its own leading edge: what
    /// stands under the head on the same edge (a pill) is drawn there.
    private var wordsStart: CGFloat { sizes.leadBox + (grid == .card ? sizes.list.gap : sizes.lead + (stripe.flag == nil ? 0 : 10)) }

    var body: some View {
        // While a choice of the row's menu waits to be taken back, the row's line says it.
        let choice = state?.choice(of: tick, menu: menu)
        Button {
            action?()
        } label: {
            VStack(alignment: .leading, spacing: 4) {
                RowHead(
                    icon: icon, title: title, context: context, line: choice ?? line, more: choice == nil ? more : [],
                    stripe: grid == .day ? stripe : .none, struck: struck, titleLimit: isOpen ? nil : 2, lineLimit: isOpen ? nil : 2,
                    end: tick == nil && !isOpen ? nil : AnyView(ending(seen: false)), project: project, place: place,
                    buttonRoom: control.map { AnyView($0) }, gap: grid == .card ? sizes.list.gap : nil)
                if let pill { PillView(pill, onTint: onTint).padding(.leading, wordsStart) }
            }
            .padding(.vertical, sizes.gap)
            .frame(maxWidth: .infinity, minHeight: sizes.target, alignment: .topLeading)
            // As tall as its lines, whatever room the row is offered: a row that took less drew its reason over
            // what stood under it (an opened row's quotation, the next row).
            .fixedSize(horizontal: false, vertical: true)
            .modifier(Edges(grid: grid, stripe: stripe))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        // A line that opens nothing is no button: it takes no touch and is not read as one.
        .allowsHitTesting(action != nil)
        .accessibilityRemoveTraits(action == nil ? .isButton : [])
        .accessibilityValue([value, grid == .card ? stripe.spoken : ""].filter { !$0.isEmpty }.joined(separator: ", "))
        .accessibilityHint(action == nil ? "" : hint)
        // What a long press offers is the row's own actions to a screen reader.
        .rowActions(menu)
        .heardFirst()
        // What ends its first line lies over the room its title keeps, beside the row's own button and not inside it.
        .overlay(alignment: .topTrailing) {
            ending(seen: true).padding(.top, sizes.gap).padding(.trailing, grid == .day ? sizes.row.trailing : 0)
        }
        .overRoom {
            if let control { control.heardSecond() }
        }
        .rowGroup()
        // A long press on a task's line: the system's menu, with what else can be done with it.
        .rowMenu(menu)
    }

    /// The row's one button, at the middle of the first line under the
    /// title. Under a tick its target hangs below it, so a touch on the
    /// tick's box is never the button's.
    private var control: AnyView? {
        if let button { return AnyView(LineEndButton(button: button, below: tick != nil)) }
        if let step { return AnyView(FirstLineControl(font: sizes.text.second) { StepButton(step: step) {} }) }
        return nil
    }

    /// What ends its first line: its tick, and while it is opened in place
    /// the button that closes it, beside the tick.
    @ViewBuilder private func ending(seen: Bool) -> some View {
        HStack(alignment: .top, spacing: 0) {
            if let tick {
                // While a choice of the line's menu waits to be taken back, it waits here, in the tick's place.
                EndRoom(font: sizes.text.rowTitle) {
                    if seen { PaneButton(state?.ticking(tick, menu: menu) ?? tick, small: true).heardLast() }
                }
            }
            if isOpen {
                EndRoom(font: sizes.text.rowTitle) {
                    if seen { IconButton(Symbol.closes, label: words.close, small: true) { action?() } }
                }
                .transition(.face)
            }
        }
    }

    /// The row's edges on its list's grid: on a card the flag's stripe
    /// runs the height of the line at the card's own edge, and a line with
    /// no flag keeps its room; on the day's grid the head draws the stripe
    /// and the row keeps the room.
    private struct Edges: ViewModifier {
        var grid: Grid
        var stripe: Stripe
        @Environment(\.sizes) private var sizes

        func body(content: Content) -> some View {
            switch grid {
            case .card:
                content.stripe(stripe, inset: 6, room: sizes.list.stripeRoom).padding(.leading, stripe.flag == nil ? sizes.list.stripeRoom : 0)
            case .day:
                content.padding(.leading, stripe.flag == nil ? sizes.row.leading : 10).padding(.trailing, sizes.row.trailing)
            }
        }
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
            // column the row's own tick has while it is closed. The row's first step is taken here, in its card.
            TaskCardView(card: card, chips: row.chips, scope: row.id).environment(\.tickOutset, sizes.inset - sizes.row.trailing)
                .environment(\.rowStep, row.step)
        case let .wrap(card): WrapCardView(card: card)
        case let .session(card): SessionCardView(card: card)
        }
    }
}
