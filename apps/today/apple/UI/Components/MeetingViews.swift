import SubstrateUI
import SwiftUI
import TodayCore

/// A meeting. As a line: its time, title and who, one line, its project;
/// only the next fixed point says how long until it, in the hour before.
/// One that is on or about to start ends with Join, its first step, where
/// it has a link. Opened in place it is a card with what to know before
/// it. The line and the card are two faces on one surface
/// (`PanelSurface`): one fades as the other comes, and the surface grows
/// from the list's to a card's.
///
/// Meetings that share time, two or a chain of more, are such lines, tied
/// (`MeetingTie`): nothing is drawn between them. While no choice is made
/// one band marks them all and the last asks for one; a tap on any opens
/// the options under them, and they close by themselves once one is
/// chosen. The ones the owner does not go to are then struck through, and
/// a tap on one of those opens the options again.
struct MeetingRowView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.words) private var words
    var meeting: MeetingRow
    /// Where it stands among the closed meetings around it.
    var joins = Joins()

    @Environment(PaneViewState.self) private var state
    @Environment(\.dynamicTypeSize) private var textSize

    private var openID: String { "meeting:" + meeting.id }
    var isCard: Bool { !meeting.off && (meeting.leads || state.isOpen(openID)) }

    private var tie: MeetingTie? { meeting.tie }
    private var choiceID: String? { tie.map { "overlap:" + $0.id } }
    /// The tied meetings are all lines: the choice between them opens
    /// under them. Where one of them is drawn in full, that card has the
    /// options.
    private var paired: Bool {
        guard let tie else { return false }
        return !tie.otherLeads && !meeting.leads && !tie.others.contains { state.isOpen("meeting:" + $0) } && !state.isOpen(openID)
    }
    /// A tap opens the choice, not the meeting: while none is made, and on
    /// the one the owner does not go to.
    private var opensChoice: Bool { paired && (tie?.toChoose == true || meeting.off) }
    private var choosing: Bool { paired && choiceID.map(state.isOpen) == true }

    var body: some View {
        // No stack of their own around the two faces: a ZStack around a tall one lays out what it holds a line short.
        Group {
            if isCard {
                card.padding(sizes.inset).transition(.face)
            } else {
                line.transition(.face)
            }
        }
        // The line moves as one thing. Its faces stand inside a transition, and without this the words of
        // a line that is carried down by what opens above it take a shorter way than its glyph, its
        // badges and its surface, and run ahead of their own line for a moment.
        .geometryGroup()
        // Nothing parts two lines that are tied.
        .rowLine(!isCard && joins.above && tie?.second != true)
        .panel(isCard ? .card() : .line(joins))
        .onChange(of: meeting.card.overlap?.options.selected?.id) { _, chosen in
            // One was chosen: it is seen filled, then the options close.
            guard tie?.last == true, chosen != nil, let choiceID, state.isOpen(choiceID) else { return }
            Task { @MainActor in
                try? await Task.sleep(for: .milliseconds(550))
                if state.isOpen(choiceID) { state.toggle(choiceID) }
            }
        }
    }

    /// The first step the line ends with: Join, on a meeting the owner
    /// goes to that is on or about to start.
    private var step: FirstStep? { meeting.off ? nil : meeting.step }

    /// The button of the first step, at the middle of the line's first row
    /// as a tick is on a row of the day.
    private func stepControl(_ step: FirstStep) -> some View {
        FirstLineControl(minHeight: sizes.leadBox) { StepButton(step: step) { state.toggle(openID, closing: choiceID) } }
    }

    private var line: some View {
        VStack(alignment: .leading, spacing: 0) {
            Group {
                if meeting.off, !opensChoice {
                    lineBody
                } else {
                    // The label holds the line's own room above and below, so the whole line is its target.
                    Button(action: tap) {
                        lineBody.contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityHint(
                        opensChoice ? (choosing ? "Closes the choice between them" : "Opens the choice between them") : "Opens in place")
                }
            }
            // A meeting that ended is a dimmed row of what is done; it still opens.
            .opacity(meeting.ended ? 0.6 : 1)
            // The first step is a button of its own, laid over the room the first row keeps for it and not
            // inside the line's button, so what the line says under its first row has its whole width.
            .overlay(alignment: .topTrailing) {
                if let step {
                    stepControl(step)
                        .padding(.top, tie?.second == true ? sizes.row.tieGap : sizes.gap)
                        .padding(.trailing, sizes.row.trailing)
                        .transition(.face)
                }
            }
            if choosing, tie?.last == true, let overlap = meeting.card.overlap {
                VStack(alignment: .leading, spacing: 8) {
                    OptionListView(overlap.options)
                    if let chosen = overlap.chosen { SavedLine(chosen) }
                    if let ready = overlap.ready { ReadyMessageView(message: ready) }
                }
                .padding(.horizontal, 14)
                .padding(.bottom, 14)
                .transition(.unfold)
            }
        }
        .background { band }
    }

    /// What marks tied lines while no choice is made: one band behind all
    /// of them, and behind the options once they are open. Its corners are
    /// round on the first line and on the last.
    @ViewBuilder private var band: some View {
        if let tie {
            let (top, bottom): (CGFloat, CGFloat) = (tie.second ? 0 : 16, tie.last ? 16 : 0)
            UnevenRoundedRectangle(
                topLeadingRadius: top, bottomLeadingRadius: bottom, bottomTrailingRadius: bottom, topTrailingRadius: top, style: .continuous
            )
            .fill(.cautionFill)
            .padding(.horizontal, 6)
            .padding(.top, tie.second ? 0 : 5)
            .padding(.bottom, tie.last ? 5 : 0)
            .opacity(tie.toChoose && paired ? 1 : 0)
        }
    }

    private func tap() {
        if opensChoice, let choiceID {
            state.toggle(choiceID)
        } else {
            // Opened in full, it holds the options itself: the ones under the two close.
            state.toggle(openID, closing: choiceID)
        }
    }

    /// The closed line, on the grid every line of the day stands on
    /// (`PaneSizes.DayRow`): the glyph's box, the words, and the chevron
    /// that ends the line. The time, the title and how long until it share
    /// one baseline; the glyph, the badges and the chevron stand at the
    /// middle of the title's first line (`FirstLineMark`), however far the
    /// title runs. A line of one row of words stands in the middle of the
    /// least height, with the same room above it as below. A line of more
    /// stands as a row's does (`RowHead`): its first line as tall as its
    /// words and as far under the line's top, and what it says under that
    /// as far under it, so a routine between two meetings stands in its
    /// line as they do in theirs.
    private var lineBody: some View {
        VStack(alignment: .leading, spacing: 0) {
            if textSize.isAccessibilitySize {
                // At the largest text sizes the time is the first line, and the title has the whole column under it.
                header(font: sizes.text.time) { startText }
                indented(gap: sizes.row.textGap) { nameText }
                below
            } else {
                ViewThatFits(in: .horizontal) {
                    // All of it on one line, where it fits.
                    header {
                        HStack(alignment: .firstTextBaseline, spacing: 8) {
                            startText
                            nameText.fixedSize()
                            if !meeting.people.isEmpty { peopleMarks }
                            if let remaining {
                                Spacer(minLength: 0)
                                untilText(remaining).fixedSize()
                            }
                        }
                    }
                    // Else the title keeps its place beside the time and runs on under its own first
                    // word, and who and how long stand under it: a time is never left alone above its title.
                    VStack(alignment: .leading, spacing: 0) {
                        header {
                            HStack(alignment: .firstTextBaseline, spacing: 8) {
                                startText
                                nameText
                            }
                        }
                        below
                    }
                }
            }
            if let ask = tie?.ask, paired {
                indented {
                    Text(ask).font(sizes.text.second.weight(.medium)).foregroundStyle(.cautionWords)
                }
            }
            if !meeting.off {
                if let line = meeting.line {
                    indented {
                        Text(line).font(sizes.text.second).foregroundStyle(.inkSecond)
                    }
                }
                if let project = meeting.project {
                    indented(gap: sizes.row.controlGap) {
                        ProjectChipView(chip: project).allowsHitTesting(false)
                    }
                }
            }
        }
        .multilineTextAlignment(.leading)
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.leading, sizes.row.leading)
        .padding(.trailing, sizes.row.trailing)
        // Tied lines stand closer to each other than to the lines around them.
        .padding(.top, tie?.second == true ? sizes.row.tieGap : sizes.gap)
        // The line that asks stands clear of the band's lower edge.
        .padding(.bottom, bottomInset)
        // In the middle of the least height: a line of one row of words has as much room above it as below.
        .frame(minHeight: tie == nil ? sizes.row.minimumHeight : sizes.target)
        // Said as one thing, whichever way it is laid out and whether or not it opens: on the line itself,
        // never on what holds it, where a value would stop the line moving as one thing (`geometryGroup`).
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(spoken)
    }

    /// The line as VoiceOver says it: what it shows, in the order it shows
    /// it, with who is in it by the initials the badges show and whether
    /// the owner goes, which the struck title says to the eye.
    private var spoken: String {
        let people = meeting.people.prefix(3).map(\.initials).joined(separator: ", ")
        let parts: [String?] = [
            meeting.start, meeting.title, people.isEmpty ? nil : "With " + people, remaining, paired ? tie?.ask : nil,
            meeting.off ? nil : meeting.line, meeting.off ? nil : meeting.project?.name, meeting.attendance,
        ]
        return parts.compactMap { $0 }.joined(separator: ". ")
    }

    private var bottomInset: CGFloat {
        if let tie, !tie.last { return sizes.row.tieGap }
        return sizes.gap + (tie?.ask != nil && paired ? sizes.row.askClearance : 0)
    }

    /// The first line: the glyph, what `content` says, and the chevron's
    /// room, which is kept where the line has no chevron so every line's
    /// words end at the same place.
    private func header<Content: View>(font: Font? = nil, @ViewBuilder content: () -> Content) -> some View {
        let font = font ?? sizes.text.rowTitle
        return HStack(alignment: .firstTextBaseline, spacing: 0) {
            // As tall as the words beside it, as a row's glyph is: the glyph's box reaches into the room above
            // and below the first line, and a line of two stands as a row of two does.
            FirstLineMark(width: sizes.leadBox, font: font) {
                GlyphView(glyph: .meeting, size: .row)
            }
            .padding(.trailing, sizes.lead)
            content().frame(maxWidth: .infinity, alignment: .leading)
            // A line that ends with its first step has no arrow: the button is what ends it, and the first
            // row keeps its room, unseen.
            if let step {
                stepControl(step).hidden().accessibilityHidden(true).padding(.leading, sizes.row.controlGap)
            } else {
                FirstLineMark(width: sizes.row.chevron, font: font) {
                    // The lines that wait for a choice open as one thing, with one chevron: at the top right of
                    // their band, where every row's is.
                    if opensChoice ? (tie?.second != true || !(tie?.toChoose ?? false)) : !meeting.off {
                        RowChevron(turn: choosing && opensChoice ? .open : .closed)
                    }
                }
                .padding(.leading, sizes.row.controlGap)
                .padding(.trailing, sizes.row.chevronInset)
            }
        }
    }

    /// Under the first line, from where its words begin.
    private func indented<Content: View>(gap: CGFloat? = nil, @ViewBuilder content: () -> Content) -> some View {
        content()
            .fixedSize(horizontal: false, vertical: true)
            .padding(.leading, sizes.leadBox + sizes.lead)
            .padding(.top, gap ?? underTitle)
    }

    /// Between the first line and what the line says under it: what a
    /// row keeps under its title where something ends its first line (a
    /// tick there, the arrow here), so the two kinds of line are spaced
    /// alike down one list.
    private var underTitle: CGFloat { sizes(3) }

    /// Who is in it and how long until it, where they do not fit beside the title.
    @ViewBuilder private var below: some View {
        if !meeting.people.isEmpty {
            indented(gap: sizes.row.controlGap) { peopleMarks }
        }
        if let remaining {
            indented { untilText(remaining) }
        }
    }

    /// The time is quieter than the title and a size smaller, in its own
    /// rounded digits of one width (the guide's Time), on the title's
    /// baseline: a column of times down the list, not a second title.
    private var startText: some View {
        Text(meeting.start)
            .font(sizes.text.time)
            .foregroundStyle(.inkSecond)
            .fixedSize()
            .frame(minWidth: sizes.timeColumn, alignment: .leading)
    }

    private var nameText: some View {
        Text(meeting.title)
            .font(sizes.text.rowTitle)
            .foregroundStyle(meeting.off ? AnyShapeStyle(.inkSecond) : AnyShapeStyle(.ink))
            .strikethrough(meeting.off)
            .fixedSize(horizontal: false, vertical: true)
    }

    /// How long until it; a meeting the owner does not go to says none.
    private var remaining: String? { meeting.off ? nil : meeting.until }

    private func untilText(_ value: String) -> some View {
        Text(value).font(sizes.text.button).foregroundStyle(.ink)
    }

    private var peopleMarks: some View {
        HStack(alignment: .firstTextBaseline, spacing: sizes.row.badgeGap) {
            ForEach(Array(meeting.people.prefix(3).enumerated()), id: \.offset) { _, badge in
                FirstLineMark(width: MarkSize.chip.points(sizes)) { BadgeView(badge: badge, size: .chip) }
            }
        }
    }

    private var card: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(alignment: .top, spacing: sizes.lead) {
                GlyphView(glyph: .meeting, size: meeting.leads ? .lead : .row).padding(.top, meeting.leads ? 3 : 0)
                VStack(alignment: .leading, spacing: 2) {
                    ViewThatFits(in: .horizontal) {
                        HStack(alignment: .firstTextBaseline, spacing: 8) {
                            title
                            Spacer(minLength: 8)
                            until
                        }
                        VStack(alignment: .leading, spacing: 2) {
                            title
                            until
                        }
                    }
                    if let detail = meeting.detail {
                        Text(detail)
                            .font(sizes.text.second)
                            .foregroundStyle(.inkSecond)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if !meeting.leads {
                    IconButton(Symbol.closes, label: words.close, small: true) {
                        state.toggle(openID)
                    }
                }
            }
            MeetingCardView(card: meeting.card, scope: meeting.id)
        }
    }

    private var title: some View {
        Text(meeting.start + " " + meeting.title)
            .font(meeting.leads ? sizes.text.leadTitle : sizes.text.openTitle)
            .foregroundStyle(.ink)
            .multilineTextAlignment(.leading)
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityAddTraits(.isHeader)
    }

    @ViewBuilder private var until: some View {
        if let until = meeting.until {
            Text(until).font(sizes.text.button).foregroundStyle(meeting.live ? AnyShapeStyle(.urgentWords) : AnyShapeStyle(.ink)).fixedSize()
        }
    }
}

/// A meeting, in full: what its dossier holds, in the order it is read
/// (docs/relevance.md). Its purpose; each record that bears on it, with
/// the line that proves it, why, the way to it and "Not related"; what to
/// raise; what the invitation links; what is open between the owner and
/// the one other person; one closed line for what only names someone in
/// it; and when all of it was checked, as the quietest line. A meeting
/// with no dossier is its people and its join link.
struct MeetingCardView: View {
    @Environment(\.sizes) private var sizes
    var card: MeetingCard
    /// What keeps this card's ticked points and open lines apart from another's.
    var scope: String
    /// When false, the parent (`RecordActionBar`) draws links and Moss actions.
    var showFooter = true

    @Environment(PaneViewState.self) private var state

    private var heldID: String { "held:" + scope }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            ChipsView(chips: card.chips)
            if let purpose = card.purpose {
                Text(purpose).font(sizes.font(.callout)).foregroundStyle(.ink).fixedSize(horizontal: false, vertical: true)
            }
            if let overlap = card.overlap { OverlapCardView(card: overlap) }
            if !card.related.isEmpty {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(Array(card.related.enumerated()), id: \.element.id) { index, link in
                        // One that is not related leaves, and the ones under it close up.
                        RelatedLinkView(link: link, first: index == 0, last: index == card.related.count - 1).transition(.unfold)
                    }
                }
            }
            if !card.raise.isEmpty {
                section(card.labels.raise) {
                    ForEach(Array(card.raise.enumerated()), id: \.offset) { _, point in
                        // Kept by its words: a point that leaves with its link takes no other point's tick.
                        let id = "raise:\(scope):\(point)"
                        Button {
                            state.tick(id)
                        } label: {
                            HStack(alignment: .top, spacing: sizes.gap) {
                                OptionMark(mark: .square, selected: state.ticked.contains(id))
                                Text(point)
                                    .font(sizes.text.body)
                                    .foregroundStyle(state.ticked.contains(id) ? AnyShapeStyle(.inkSecond) : AnyShapeStyle(.ink))
                                    .multilineTextAlignment(.leading)
                                    .fixedSize(horizontal: false, vertical: true)
                                Spacer(minLength: 0)
                            }
                            .frame(minHeight: sizes.target, alignment: .center)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityAddTraits(state.ticked.contains(id) ? .isSelected : [])
                    }
                }
            }
            if !card.invite.isEmpty {
                section(card.labels.invite) { LinkButtons(links: card.invite) }
            }
            if !card.between.isEmpty {
                section(card.betweenTitle) { TaskLines(lines: card.between) }
            }
            if let held = card.held { heldLine(held) }
            if let join = card.join { PaneButton(join) }
            if showFooter, !card.links.isEmpty { SourceLinksView(links: card.links) }
            if let checked = card.checked { NoteText(checked) }
            if showFooter, let moss = card.moss { MossBoxView(box: moss) }
        }
    }

    /// What only names someone in the meeting: one line that says how
    /// many, closed until it is asked for, which opens in place to them.
    /// Where the dossier holds the count alone it is words, with nothing
    /// to open.
    @ViewBuilder private func heldLine(_ held: MeetingCard.Held) -> some View {
        if held.tasks.isEmpty {
            Text(held.line).font(sizes.text.second).foregroundStyle(.inkSecond).fixedSize(horizontal: false, vertical: true)
        } else {
            VStack(alignment: .leading, spacing: 6) {
                OpensToList(id: heldID, font: sizes.text.second) {
                    Text(held.line).font(sizes.text.second).foregroundStyle(.inkSecond).multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if state.isOpen(heldID) {
                    VStack(alignment: .leading, spacing: 6) {
                        TaskLines(lines: held.tasks)
                        if let more = held.more { NoteText(more).padding(.horizontal, 6) }
                    }
                    .transition(.unfold)
                }
            }
        }
    }

    private func section(_ label: String?, @ViewBuilder content: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            if let label { SectionLabel(label) }
            content()
        }
    }
}

/// One record that bears on a meeting: the pill of what it is to the
/// meeting, with "Inferred" beside it where it is a guess; what it is and
/// the day it was said; the line that proves it, as a quotation; why it
/// matters; and two buttons, the way to it and "Not related". A hairline
/// parts it from the one above: it is a part of the card, not a panel in it.
///
/// "Not related" is taken back, not confirmed, as a finish is
/// (`Finishing`): it counts down as "Undo", then the link is drawn dimmed
/// where it stands, and only then is the owner's correction written and
/// the link gone.
struct RelatedLinkView: View {
    @Environment(\.sizes) private var sizes
    var link: MeetingCard.Related
    var first = true
    /// Nothing of its kind follows it: what stands under it keeps the card's own room.
    var last = true

    @Environment(PaneViewState.self) private var state

    /// It was said to be not related a moment ago, and can still be taken back.
    private var leaving: Bool {
        guard let key = link.remove?.command?.finishing else { return false }
        return state.phase(key) == .settled
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            VStack(alignment: .leading, spacing: 6) {
                WrapLayout(spacing: sizes.betweenChips) {
                    PillView(link.pill)
                    if let inferred = link.inferred { PillView(inferred) }
                }
                if link.title != nil || link.date != nil {
                    // What it is, then the day it was said, as one run of words: either may be long.
                    Text(
                        "\(Text(link.title ?? "").font(sizes.text.bodyStrong).foregroundStyle(.ink))\(Text(date).font(sizes.text.second).foregroundStyle(.inkSecond))"
                    )
                    .multilineTextAlignment(.leading)
                    .fixedSize(horizontal: false, vertical: true)
                }
                if let quote = link.quote { QuotationView(quote) }
                if let why = link.why {
                    Text(why).font(sizes.text.body).foregroundStyle(.ink).fixedSize(horizontal: false, vertical: true)
                }
            }
            .opacity(leaving ? 0.4 : 1)
            .accessibilityElement(children: .combine)
            ViewThatFits(in: .horizontal) {
                HStack(spacing: sizes.betweenButtons) {
                    opens
                    Spacer(minLength: 0)
                    remove
                }
                VStack(alignment: .leading, spacing: 4) {
                    opens
                    remove
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.top, first ? 0 : 12)
        .padding(.bottom, last ? 0 : 12)
        .overlay(alignment: .top) {
            if !first { Hairline() }
        }
    }

    /// ", Tue 17 Nov" after a title, or the date alone.
    private var date: String {
        guard let date = link.date else { return "" }
        return link.title == nil ? date : ", " + date
    }

    /// The way to it: where it came from, outside the app, or its page.
    @ViewBuilder private var opens: some View {
        if !link.links.isEmpty { SourceLinksView(links: link.links) }
        if let page = link.page { PaneButton(page, small: true) }
    }

    @ViewBuilder private var remove: some View {
        if let remove = link.remove { PaneButton(remove, small: true) }
    }
}

/// Words someone said, word for word: a rule down their leading edge and
/// quotation marks around them, every line of them.
struct QuotationView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    var text: String

    init(_ text: String) { self.text = text }

    /// The words without marks of their own: the view draws one pair.
    private var words: String {
        text.trimmingCharacters(in: CharacterSet(charactersIn: "\"\u{201C}\u{201D}").union(.whitespacesAndNewlines))
    }

    var body: some View {
        Text("\u{201C}\(words)\u{201D}")
            .font(sizes.text.second)
            .foregroundStyle(.inkSecond)
            .multilineTextAlignment(.leading)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.leading, sizes(12))
            .frame(maxWidth: .infinity, alignment: .leading)
            .overlay(alignment: .leading) {
                RoundedRectangle(cornerRadius: 1.5, style: .continuous)
                    .fill(TodayLook.ink.color.opacity(scheme == .dark ? 0.34 : 0.22))
                    .frame(width: 3)
            }
            .accessibilityLabel("Quote: \(words)")
    }
}

/// The line that says now (`NowLine`), in Today's timeline: one thin rule
/// across the column with the time on it, on the ground between two
/// surfaces. Above it stands what was due before now and is still open,
/// under it what comes after now. Its time stands in the column the
/// meetings' times stand in, in the same digits, and in ink: of the times
/// down the list it is the one that is the present. The rule starts and
/// ends where a list's hairlines do. Nothing in it acts, and a screen
/// reader hears it as one thing, "Now, 13:04". As the minute changes the
/// same line counts on where it stands.
struct NowLineView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    var now: NowLine

    /// Where a list's hairline starts and ends, from its surface's edges (`RowLine`).
    static let inset: CGFloat = 8
    /// How much of the ink the rule is: a thin line that is plainly a
    /// line on the ground, and quieter than the time on it.
    static func strength(dark: Bool) -> Double { dark ? 0.55 : 0.5 }

    var body: some View {
        let gap = sizes(6)
        HStack(alignment: .center, spacing: gap) {
            // As far as the column of times, where a meeting's time starts.
            rule.frame(width: max(0, sizes.row.leading + sizes.leadBox + sizes.lead - Self.inset - gap))
            Text(now.time)
                .font(sizes.text.time)
                .foregroundStyle(.ink)
                .fixedSize()
                // The same line counting on, not one time over another.
                .contentTransition(.numericText())
            rule
        }
        .padding(.horizontal, Self.inset)
        .frame(maxWidth: .infinity)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(now.said)
    }

    private var rule: some View {
        Rectangle().fill(Color.ink.opacity(Self.strength(dark: scheme == .dark))).frame(height: 1)
    }
}

/// The hairline between two parts of a card, from edge to edge of its words.
struct Hairline: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
    }
}

/// Links that leave the app, one button each, wrapping where the width
/// runs out: what an invitation links, by the name it gives each. A name
/// longer than the row breaks inside its button and is never cut.
struct LinkButtons: View {
    @Environment(\.sizes) private var sizes
    var links: [SourceLink]

    @Environment(\.pane) private var pane

    var body: some View {
        WrapLayout(spacing: sizes.betweenChips) {
            ForEach(links) { link in
                Button {
                    pane.openURL(link.url)
                } label: {
                    HStack(spacing: 5) {
                        Text(link.title).multilineTextAlignment(.leading)
                        Image(systemName: Symbol.leaves.systemName).font(sizes.font(.caption, weight: .bold))
                    }
                }
                .buttonStyle(.today(.small))
                .accessibilityLabel(link.label)
            }
        }
    }
}
