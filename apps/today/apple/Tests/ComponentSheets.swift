#if os(macOS)
import SwiftUI
import TodayCore

@testable import SubstrateTodayUI

/// The design guide's seventeen components, each alone with every state
/// under a short caption, drawn by the views the screens are made of: what
/// `round8/order.html?guide=<id>` is to the mock-up.
@MainActor
enum ComponentSheets {
    /// Each component's id in the guide, and the height its sheet needs.
    static let all: [(String, CGFloat)] = [
        ("tile", 420), ("badge", 380), ("glyph", 420), ("stripe", 520), ("pill", 420), ("button", 1060), ("options", 2100), ("row", 2600),
        ("card", 2500), ("priorities", 560), ("updates", 5400), ("urgent", 2100), ("save", 2500), ("bar", 760), ("moss", 760), ("page", 1500),
        ("ground", 900), ("finish", 2300), ("relevance", 4500),
    ]

    @ViewBuilder static func sheet(_ name: String) -> some View {
        Sheet {
            switch name {
            case "tile": tile
            case "badge": badge
            case "glyph": glyph
            case "stripe": stripe
            case "pill": pill
            case "button": button
            case "options": options
            case "row": row
            case "card": card
            case "priorities": priorities
            case "updates": updates
            case "urgent": urgent
            case "save": save
            case "bar": bar
            case "moss": moss
            case "page": page
            case "finish": finish
            case "relevance": relevance
            default: ground
            }
        }
    }

    struct Sheet<Content: View>: View {
        @Environment(\.sizes) private var sizes
        @ViewBuilder var content: () -> Content
        @State private var state = PaneViewState(showsDone: true)

        var body: some View {
            ZStack(alignment: .top) {
                GroundView(ground: .working)
                VStack(alignment: .leading, spacing: 14, content: content)
                    .padding(sizes.side)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            }
            .environment(state)
        }
    }

    struct Case<Content: View>: View {
        var caption: String
        var carded = true
        @ViewBuilder var content: () -> Content

        var body: some View {
            VStack(alignment: .leading, spacing: 6) {
                // A caption keeps its lines: a sheet's stack offers each case an equal share of its room first,
                // and one that took less was cut at one line.
                Text(caption).font(.system(.caption, weight: .semibold)).foregroundStyle(.inkSecond)
                    .fixedSize(horizontal: false, vertical: true)
                if carded { content().card() } else { content() }
            }
        }
    }

    static let h = HandScenes.self

    /// A fixed state of what is being finished: what was pressed, and how
    /// long ago, with no clock running. And whether what is done is shown.
    struct Finishes<Content: View>: View {
        @State private var state: PaneViewState
        private var content: () -> Content

        init(_ commands: [TodayCommand] = [], after seconds: TimeInterval = 0, showsDone: Bool = true, @ViewBuilder content: @escaping () -> Content) {
            let state = PaneViewState(showsDone: showsDone)
            let began = Date(timeIntervalSince1970: 1_800_000_000)
            for command in commands { state.draw(command, began: began, at: began.addingTimeInterval(seconds)) }
            _state = State(initialValue: state)
            self.content = content
        }

        var body: some View { content().environment(state) }
    }

    static func finishing(_ id: String, _ title: String, flag: Flag? = nil) -> Row {
        Row(
            id: "task:" + id, glyph: .task, title: title, stripe: Stripe(flag), state: .next,
            trailing: .tick(ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .secondary, command: .done(id))),
            body: .task(TaskCard(id: id, chips: Chips(project: h.lantern))))
    }

    static let doses = RoutineCard(
        items: [
            RoutineCard.Item(
                id: "d1", name: "Magnesium", detail: "200 mg",
                tick: ButtonPresentation("Taken", glyph: .done, iconOnly: true, role: .secondary, command: .logOccurrence("d1", done: true))),
            RoutineCard.Item(
                id: "d2", name: "Vitamin D", detail: "1,000 IU",
                tick: ButtonPresentation("Taken", glyph: .done, iconOnly: true, role: .secondary, command: .logOccurrence("d2", done: true))),
        ],
        done: ButtonPresentation("All taken", role: .primary, wide: true, command: .log(row: "meds", done: true)),
        skip: ButtonPresentation("Skip", role: .quiet, command: .log(row: "meds", done: false)))

    /// What belongs on a meeting and on a suggestion (docs/relevance.md):
    /// a link of a meeting's dossier in each of its states, the line that
    /// opens to what only names someone, and what the assistant would drop.
    static var relevance: some View {
        let links = h.related("tomas")
        let held = MeetingCard(held: h.held)
        return Group {
            Case(caption: "A link: what it is to the meeting, what it is and its date, the line that proves it, why, and two buttons") {
                RelatedLinkView(link: links[0])
            }
            Case(caption: "Inferred: a guess from timing or wording says so beside its pill") { RelatedLinkView(link: links[1]) }
            Case(caption: "A task: no quote, and it opens its page") { RelatedLinkView(link: links[2]) }
            Case(caption: "Not related, counting: the button is the way back, and nothing is written yet") {
                Finishes([.notRelated(meeting: "tomas", link: "l-arranged")], after: 1.2) { RelatedLinkView(link: links[0]) }
            }
            Case(caption: "Counted: dimmed where it stands, and a tap still takes it back") {
                Finishes([.notRelated(meeting: "tomas", link: "l-arranged")], after: 4) { RelatedLinkView(link: links[0]) }
            }
            Case(caption: "What the invitation links: one button a link") {
                SourceLinksView(links: h.meeting("tomas", "", "", "Tomas", people: ["TV"], line: nil).card.invite)
            }
            Case(caption: "What only names someone here: one closed line") { MeetingCardView(card: held, scope: "sheet") }
            Case(caption: "Opened in place") { MeetingCardView(card: held, scope: "sheet").environment(opened("held:sheet")) }
            Case(caption: "What Moss would drop: the last group of the page, closed", carded: false) { SuggestedGroupView(group: h.dropped) }
            Case(caption: "Opened in place: a row each, none chosen until you choose, and one opened to Moss's option marked Suggested", carded: false) {
                SuggestedGroupView(group: h.dropped).environment(opened(h.dropped.id, SuggestedRowView.openID("d-farid")))
            }
            Case(caption: "Moss is not sure: no option selected or marked, and its reason as one quiet line") {
                SuggestedItemView(item: h.unsureItem, first: true)
            }
            Case(caption: "A suggestion to keep, alone on its page: the sentence that makes it yours, as a quotation, and who is waiting") {
                SuggestedItemView(item: h.suggestedPage.groups[0].items[1], first: true)
            }
        }
    }

    /// Finishing a thing with a way back, and what is done kept in the day.
    static var finish: some View {
        Group {
            Case(caption: "A task's closed row ends with its tick; its flag is the stripe alone", carded: false) {
                PaneItemsView(items: [.row(finishing("f1", "Test the drive caddies", flag: .high)), .row(finishing("f2", "Renew the passport"))])
            }
            Case(caption: "Pressed: for three seconds the tick is a ring that drains around the undo arrow", carded: false) {
                Finishes([.done("f1")], after: 1.2) {
                    PaneItemsView(items: [.row(finishing("f1", "Test the drive caddies", flag: .high)), .row(finishing("f2", "Renew the passport"))])
                }
            }
            Case(caption: "Counted down: crossed out with its tick filled for two more seconds, and still taken back by a tap", carded: false) {
                Finishes([.done("f1")], after: 4) {
                    PaneItemsView(items: [.row(finishing("f1", "Test the drive caddies", flag: .high)), .row(finishing("f2", "Renew the passport"))])
                }
            }
            Case(caption: "A button with a word, pressed: it reads Undo and its fill drains; the other way waits") {
                Finishes([.log(row: "meds", done: true)], after: 1.2) { RoutineCardView(card: doses, scope: "meds") }
            }
            Case(caption: "The same, counted down: every item is crossed out") {
                Finishes([.log(row: "meds", done: true)], after: 4) { RoutineCardView(card: doses, scope: "meds") }
            }
            Case(caption: "One item ticked by itself, counting, and Skip pressed after it") {
                Finishes([.logOccurrence("d1", done: true), .log(row: "meds", done: false)], after: 0.9) { RoutineCardView(card: doses, scope: "meds") }
            }
            Case(caption: "Earlier today, as it starts: one closed line that says how many", carded: false) {
                Finishes(showsDone: false) { EarlierView(earlier: h.earlier) }
            }
            Case(caption: "Earlier today, shown: what was finished is a closed row whose filled tick takes it back", carded: false) {
                Finishes(showsDone: true) { EarlierView(earlier: h.earlier) }
            }
        }
    }

    static var tile: some View {
        Group {
            Case(caption: "Chip, row and page") {
                HStack(spacing: 16) {
                    TileView(tile: h.tile("EA"), size: .chip)
                    TileView(tile: h.tile("EA"), size: .row)
                    TileView(tile: h.tile("EA"), size: .page)
                }
            }
            Case(caption: "Suggested: outlined") { TileView(tile: h.tile("SH", suggested: true), size: .row) }
            Case(caption: "Named: the chip") { ProjectChipView(chip: h.security) }
        }
    }

    static var badge: some View {
        Group {
            Case(caption: "Chip, row and page") {
                HStack(spacing: 16) {
                    BadgeView(badge: h.badge("TV"), size: .chip)
                    BadgeView(badge: h.badge("TV"), size: .row)
                    BadgeView(badge: h.badge("TV"), size: .page)
                }
            }
            Case(caption: "Named: the chip") { PersonChipView(chip: PersonChip(id: "tomas", label: "for Tomas", badge: h.badge("TV"))) }
        }
    }

    static var glyph: some View {
        Group {
            Case(caption: "Kinds") {
                HStack(spacing: 12) {
                    ForEach([Glyph.task, .meeting, .routine, .night, .moss, .urgent, .plan], id: \.self) { GlyphView(glyph: $0) }
                }
            }
            Case(caption: "On what cannot wait, which is drawn in full") {
                HStack(spacing: 12) { ForEach([Glyph.task, .meeting, .routine], id: \.self) { GlyphView(glyph: $0, size: .lead) } }
            }
            Case(caption: "The arrow at the end of a line: opens in place, open, opens a page") {
                HStack(spacing: 16) {
                    RowChevron(turn: .closed)
                    RowChevron(turn: .open)
                    RowChevron(turn: .page)
                }
            }
        }
    }

    static var stripe: some View {
        Group {
            ForEach(Flag.allCases, id: \.self) { flag in
                Case(caption: flag.word) {
                    RowHead(icon: .glyph(.task), title: "File the IT ticket", line: "Kenji needs it before Monday", stripe: Stripe(flag))
                }
            }
            Case(caption: "Suggested: hollow") {
                RowHead(icon: .glyph(.task), title: "File the IT ticket", line: "Kenji needs it before Monday", stripe: Stripe(.high, suggested: true))
            }
            Case(caption: "None: no stripe") { RowHead(icon: .glyph(.task), title: "File the IT ticket", line: "Kenji needs it before Monday") }
        }
    }

    static var pill: some View {
        Group {
            Case(caption: "Neutral") {
                HStack {
                    PillView(Pill(.neutral, "Saved"))
                    PillView(Pill(.neutral, "Chosen"))
                    PillView(.new)
                }
            }
            Case(caption: "Suggested, urgent, stale, caution") {
                HStack {
                    PillView(.suggested)
                    PillView(.urgent)
                    PillView(.stale)
                    PillView(Pill(.caution, "To choose"))
                }
            }
        }
    }

    static var button: some View {
        Group {
            Case(caption: "Primary") { PaneButton(ButtonPresentation("Done", role: .primary)) }
            Case(caption: "A card's action, with what the thing was made from beside it: links that leave the app") {
                ActionRow(action: ButtonPresentation("Done", role: .primary), links: h.links)
            }
            Case(caption: "Wide") { PaneButton(ButtonPresentation("Save 13 answers", role: .primary, wide: true)) }
            Case(caption: "Secondary: tinted. What the core calls quiet is drawn the same, a card has no fourth look") {
                HStack {
                    PaneButton(ButtonPresentation("Got it"))
                    PaneButton(ButtonPresentation("Not now", role: .quiet))
                }
            }
            Case(caption: "A link: the arrow of what leaves the app, in one size wherever it is drawn") { SourceLinksView(links: h.links) }
            Case(caption: "Low, where a button ends a line of words, and one that opens a page") {
                HStack {
                    PaneButton(ButtonPresentation("Open", role: .quiet), small: true)
                    PaneButton(ButtonPresentation("All projects", role: .quiet, opens: .projects), small: true)
                }
            }
            Case(caption: "Destructive") { PaneButton(ButtonPresentation("Remove", role: .destructive)) }
            Case(caption: "Icons") {
                HStack {
                    IconButton(Symbol.edit, label: "Edit", small: true) {}
                    IconButton(Symbol.back, label: "Back") {}
                    IconButton(Symbol.add, label: "Add") {}
                    IconButton(Symbol.dictate, label: "Dictate", look: .filled) {}
                    IconButton(Symbol.flag, label: "Flag", small: true) {}
                    IconButton(Symbol.flag, label: "Flag", small: true, look: .pressed) {}
                }
            }
            Case(caption: "Disabled") { PaneButton(ButtonPresentation("Save 0 answers", role: .primary, wide: true, enabled: false)) }
        }
    }

    static var options: some View {
        Group {
            Case(caption: "Default: above a Save, what Moss would choose starts selected") {
                OptionListView(h.suggestedItem("a", "", origin: "", quote: nil).options)
            }
            Case(caption: "Changed: you picked another; the pill stays") {
                OptionListView(h.suggestedItem("a", "", origin: "", quote: nil, pick: .dismiss).options)
            }
            Case(caption: "Suggested: a tap takes effect at once, nothing is selected") {
                OptionListView(h.flags(chosen: nil, suggested: .high, reason: "The review is due before Monday."))
            }
            Case(caption: "Chosen: what you chose") { OptionListView(h.flags(chosen: .medium)) }
            Case(caption: "Several: square marks, nothing ticked for you") { OptionListView(h.planPage.sends) }
            Case(caption: "Under chips that fit one line") {
                VStack(alignment: .leading, spacing: 8) {
                    ChipsView(chips: Chips(project: h.lantern, people: [person("callum", "for Callum", "CA")]))
                    OptionListView(h.flags(chosen: nil))
                }
            }
            Case(caption: "Under chips that wrap to a second line") {
                VStack(alignment: .leading, spacing: 8) {
                    ChipsView(
                        chips: Chips(
                            project: h.security,
                            people: [person("tomas", "for Tomas", "TV"), person("maya", "for Maya", "MA"), person("kenji", "for Kenji", "KE")]))
                    OptionListView(h.flags(chosen: nil))
                }
            }
        }
    }

    static func person(_ id: String, _ label: String, _ initials: String) -> PersonChip {
        PersonChip(id: id, label: label, badge: h.badge(initials))
    }

    static var row: some View {
        Group {
            Case(caption: "Task, routine", carded: false) {
                PaneItemsView(items: [
                    .row(
                        h.taskRow(
                            "t1", "File the IT ticket for the stopped VMs", "Kenji needs it before Monday.", flag: .high, state: .next,
                            chips: Chips(project: h.security))),
                    .row(
                        Row(
                            id: "r", glyph: .routine, title: "Skincare", line: "5 steps", state: .next,
                            trailing: .tick(ButtonPresentation("Done", glyph: .done, iconOnly: true)),
                            body: .routine(RoutineCard(items: [], done: nil, skip: nil)))),
                ])
            }
            Case(caption: "A task with no line is its name alone: its project and its people are in its card", carded: false) {
                PaneItemsView(items: [
                    .row(bare("t2", "Test the drive caddies", chips: Chips(project: h.lantern))),
                    .row(bare("t3", "Tidy up the hardware shelf", chips: Chips(project: h.lantern, people: [person("maya", "for Maya", "MA")]))),
                    .row(bare("t4", "Renew the passport")),
                ])
            }
            Case(caption: "Meeting: the next fixed point says how long until it, in the hour before", carded: false) {
                PaneItemsView(items: [
                    .meeting(
                        h.meeting("m1", "14:20", "14:40", "Tomas", people: ["TV"], line: "Weekly 1:1. Tomas asked for this slot to move.", until: "in 40 min")),
                    .meeting(h.meeting("m2", "14:40", "15:00", "Viktor", people: ["VL"], line: "Weekly 1:1", project: h.lantern)),
                ])
            }
            Case(caption: "The line that says now: above it what was due and is still open, under it what comes after", carded: false) {
                PaneItemsView(
                    items: [
                        .row(
                            Row(
                                id: "r-late", glyph: .routine, title: "Meditate", state: .next,
                                trailing: .tick(ButtonPresentation("Done", glyph: .done, iconOnly: true)),
                                body: .routine(RoutineCard(items: [], done: nil, skip: nil)), time: "07:45")),
                        .now(NowLine(time: "13:04", said: "Now, 13:04")),
                        .meeting(h.meeting("m3", "14:20", "14:40", "Tomas", people: ["TV"], line: nil)),
                        .meeting(h.meeting("m4", "14:40", "15:00", "Viktor", people: ["VL"], line: nil)),
                    ], named: true)
            }
            Case(caption: "A routine among meetings: its time stands in their column, and what it holds under it", carded: false) {
                PaneItemsView(
                    items: [
                        .row(h.morningRoutine),
                        .meeting(h.meeting("m3", "08:00", "08:30", "Physiotherapy call", people: ["DW"], line: "The booking came with no agenda")),
                    ], named: true)
            }
            Case(caption: "Two meetings that share time: two lines, tied, and marked while no choice is made", carded: false) {
                PaneItemsView(items: [.meeting(h.meeting("m2", "14:40", "15:00", "Viktor", people: ["VL"], line: nil))] + h.tied(toChoose: true))
            }
            Case(caption: "A tap on either opens the options under the two", carded: false) {
                PaneItemsView(items: h.tied(toChoose: true)).environment(opened("overlap:o-1500"))
            }
            Case(caption: "Chosen: the options close, and the one not gone to is struck through", carded: false) {
                PaneItemsView(items: h.tied())
            }
            Case(caption: "Page: a row that opens a page") {
                TaskLines(lines: [TaskLine(id: "t", title: "Read the incident write-up", line: "Today", stripe: Stripe(.medium), opens: .task("t"))])
            }
            Case(caption: "Page, in the day: the plan, while it is not saved", carded: false) { PaneItemsView(items: [.row(h.planTheDay)]) }
            Case(caption: "Lines that open in place: a project's updates, and what is done today", carded: false) {
                VStack(spacing: 8) {
                    UpdateRowView(row: h.apiUpdates)
                    EarlierView(earlier: h.earlier)
                }
            }
        }
    }

    /// A task's row with a title and no line.
    static func bare(_ id: String, _ title: String, chips: Chips = .none) -> Row {
        var row = h.taskRow(id, title, "", flag: nil, state: .next, chips: chips)
        row.line = nil
        return row
    }

    static var card: some View {
        Group {
            Case(caption: "A task opened in place: why it matters first, then what its card holds", carded: false) {
                RowView(
                    row: Row(
                        id: "t-vigil", glyph: .task, title: "Triage the Vigil findings and review the four lockdown PRs", line: "Was due Wed 18 Nov",
                        stripe: Stripe(.high), state: .next,
                        trailing: .tick(ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .secondary, command: .done("t-vigil"))),
                        body: .task(h.vigilCard))
                )
                .environment(opened("row:t-vigil"))
            }
            Case(caption: "A task with a description, closed: its name and why it is in Next", carded: false) {
                RowView(row: described())
            }
            Case(caption: "The same task opened: all of its description", carded: false) {
                RowView(row: described()).environment(opened("row:task:t-ledger"))
            }
            Case(caption: "A routine of several: each item has its tick, and Skip stands beside the button for the rest", carded: false) {
                RowView(
                    row: Row(
                        id: "r-evening", glyph: .routine, title: "Evening medication", line: "1 of 3 logged", state: .next,
                        body: .routine(
                            RoutineCard(
                                items: [
                                    h.dose("e1", "Magnesium", "200 mg", taken: "21:02"), h.dose("e2", "Zinc", "15 mg"),
                                    h.dose("e3", "Probiotic", "1 capsule"),
                                ],
                                done: ButtonPresentation("All taken", role: .primary, wide: true, command: .log(row: "r-evening", done: true)),
                                skip: ButtonPresentation("Skip", role: .quiet, command: .log(row: "r-evening", done: false)),
                                notLogged: "Not logged since Sat 17 Oct.")))
                )
                .environment(opened("row:r-evening"))
            }
        }
    }

    static let ledger = """
        Asked in the finance channel whether the October ledger was checked against the bank export, and you said you would look before the quarter closes.

        The working notes list **four accounts** that did not match, two of them by less than a euro, and one with no export at all for the second week.

        Start with the one that has no export: [the export page](https://example.com/exports) shows who ran the others.
        """

    /// A task whose description is longer than a line: its row says why it
    /// is in Next, and its card holds all of the description.
    static func described() -> Row {
        var card = TaskCard(
            id: "t-ledger", chips: Chips(project: h.lantern), why: "The quarter closes on Friday.", details: ledger,
            doors: [h.flagDoor(.medium), h.whenDoor],
            moss: h.moss("this task", asks: ["Break it into steps"]))
        card.links = h.links
        return Row(
            id: "task:t-ledger", glyph: .task, title: "Check the October ledger against the bank export", line: "Due today",
            stripe: Stripe(.medium), state: .next,
            trailing: .tick(ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .secondary, command: .done("t-ledger"))),
            body: .task(card))
    }

    /// The view's own state with one thing open in place.
    static func opened(_ ids: String...) -> PaneViewState {
        let state = PaneViewState()
        state.opened = Set(ids)
        return state
    }

    static var priorities: some View {
        Group {
            Case(caption: "The bar: the date, Projects, and Settings where the system has no menu for it", carded: false) {
                BarView(bar: h.bar, openSettings: {})
            }
            Case(caption: "The priorities are no card of the day: one line at the head of the list of projects opens their page") {
                PageLines(lines: [h.prioritiesLine(4)])
            }
            Case(caption: "Moss suggests a change of flag: its mark leads the line") {
                PageLines(lines: [h.prioritiesLine(4, suggests: true)])
            }
            Case(caption: "No project is flagged") {
                PageLines(lines: [h.prioritiesLine(0)])
            }
        }
    }

    /// Updates: the part's head over its rows, a row closed with each thing
    /// that may end its name's line, and a row opened in place.
    static var updates: some View {
        Group {
            Case(caption: "The part: its head, whose door counts what is new, over three rows at most", carded: false) { part(h.updates()) }
            Case(caption: "A long name is cut at its end; what is on no project keeps the tile's room", carded: false) {
                part(h.updates(long: true))
            }
            Case(caption: "Nothing new: its head alone", carded: false) { part(h.updatesRead) }
            Case(
                caption: "Opened in place: the row's own card, its new items, the question that is about them all after them, then what is done with them",
                carded: false
            ) {
                UpdateRowView(row: h.securityUpdates()).environment(opened("update:security"))
            }
            Case(caption: "Answered: the choice stays, filled, and the row says how many are new", carded: false) {
                UpdateRowView(row: h.securityUpdates(chosen: "no")).environment(opened("update:security"))
            }
            Case(caption: "Where the question is one of its items: the options under that item, listed last and dimmed though it is read", carded: false) {
                UpdateRowView(row: h.northfieldUpdates()).environment(opened("update:northfield"))
            }
            Case(caption: "A busy row opened: three of nine, and one line for the six before them, over the buttons", carded: false) {
                UpdateRowView(row: h.busyUpdates()).environment(opened("update:api"))
            }
            Case(caption: "The line tapped: the earlier ones where it stood, and the line gone until the row is closed", carded: false) {
                UpdateRowView(row: h.busyUpdates()).environment(opened("update:api", UpdateRowView.earlierID("update:api")))
            }
            Case(caption: "Something marked urgent that waits: the first item of its project's row, closed and opened", carded: false) {
                VStack(spacing: 8) {
                    UpdateRowView(row: h.lanternUrgent)
                    UpdateRowView(row: h.lanternUrgent).environment(opened("update:lantern"))
                }
            }
            Case(caption: "Read, as the page lists it: quiet, and opened to its items, dimmed", carded: false) {
                VStack(spacing: 8) {
                    UpdateRowView(row: h.hiringRead)
                    UpdateRowView(row: h.hiringRead).environment(opened("update:hiring"))
                }
            }
        }
    }

    /// The part as the day draws it: its head, then its rows on one surface.
    static func part(_ updates: UpdatesPresentation) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            PartHeadView(head: updates.head)
            if !updates.rows.isEmpty { PaneItemsView(items: updates.items) }
        }
    }

    static func urgentRow(_ card: UrgentCard) -> some View {
        RowView(row: Row(id: card.id, glyph: .urgent, title: "External API is failing again", state: .now, body: .urgent(card)))
    }

    static var urgent: some View {
        Group {
            Case(caption: "Open", carded: false) { urgentRow(h.urgent()) }
            Case(caption: "Chosen: its message is ready, with its own Send", carded: false) { urgentRow(h.urgent(chosen: true)) }
            Case(caption: "Unchecked: nobody has checked it", carded: false) { urgentRow(h.urgent(unchecked: true)) }
        }
    }

    static var save: some View {
        Group {
            Case(caption: "Suggestions someone waits for: a row each, what you chose said on its row, nothing in effect", carded: false) {
                SuggestedGroupView(group: h.suggestedPage.groups[0])
            }
            Case(caption: "A row opened in place to its answers, and one answered in words", carded: false) {
                SuggestedGroupView(group: h.suggestedPage.groups[1])
                    .environment(opened(SuggestedRowView.openID("p-kenji"), SuggestedRowView.openID("p-origin")))
            }
            Case(caption: "The page's one Save, fixed at its bottom: what it will do, and how many answers it writes", carded: false) {
                SaveBarView(bar: h.suggestedPage.save)
            }
            Case(caption: "A task yesterday left, on the plan page: nothing chosen until you choose") {
                PlanLeftView(left: h.planPage.left[1])
            }
            Case(caption: "Saved: one line") {
                SaveRowView(row: SaveRow(button: nil, saved: "Saved at 08:38. Twelve made tasks and one dismissed."))
            }
        }
    }

    static var bar: some View {
        Group {
            Case(caption: "Empty", carded: false) { ComposerBar(composer: ComposerPresentation()) }
            Case(caption: "Not kept", carded: false) {
                ComposerBar(composer: ComposerPresentation(notKept: "This iPhone could not keep the change: the disk is full."))
            }
            Case(caption: "An answer, in place over the field", carded: false) {
                ComposerBar(
                    composer: ComposerPresentation(),
                    answer: AnswerCard(
                        id: "a", heading: "You asked Moss", question: "What can I drop this afternoon?", text: "Four slots are double-booked.", state: .done,
                        button: ButtonPresentation("Close", role: .quiet)))
            }
            Case(caption: "Words the assistant could not take, kept as a task", carded: false) {
                ComposerBar(
                    composer: ComposerPresentation(),
                    answer: AnswerCard(
                        id: "b", heading: "You said to Moss", question: "Order the SSD caddies",
                        text: "Moss could not be reached. This iPhone is offline.", state: .failed,
                        button: ButtonPresentation("Close", role: .quiet), keep: ButtonPresentation("Add as a task", role: .secondary)))
            }
        }
    }

    static var moss: some View {
        Group {
            Case(caption: "One line that opens the thing's conversation: a task's") { MossBoxView(box: h.moss("this task", asks: [])) }
            Case(caption: "A person's, by name") { MossBoxView(box: h.personPage.moss!) }
        }
    }

    static var page: some View {
        Group {
            Case(caption: "Project") {
                PageTitle(icon: .tile(h.tile("EA")), title: "External API reliability", stripe: Stripe(.high)) {
                    IconButton(Symbol.flag, label: "Flag", small: true) {}
                }
            }
            Case(caption: "Person") { PageTitle(icon: .badge(h.badge("TV")), title: "Tomas Varga") }
            Case(caption: "Meeting") { PageTitle(eyebrow: "14:20 to 14:40, in 2 h 50", icon: .glyph(.meeting), title: "Tomas") }
            Case(caption: "Task: its title ends with its tick, at the middle of the title's first line") {
                PageTitle(icon: .glyph(.task), title: h.taskPage.title, stripe: h.taskPage.stripe) {
                    if let tick = h.taskPage.tick { EndRoom(font: PaneSizes().text.pageTitle(h.taskPage.title)) { PaneButton(tick, small: true) } }
                }
            }
        }
    }

    static var ground: some View {
        VStack(spacing: 8) {
            ForEach(Ground.allCases, id: \.self) { ground in
                ZStack(alignment: .topLeading) {
                    GroundSwatch(ground: ground)
                    Text(ground.rawValue.capitalized)
                        .font(.system(.caption, weight: .semibold))
                        .foregroundStyle(ground == .closing ? Color.white : TodayLook.ink.color)
                        .padding(10)
                }
                .frame(height: 120)
                .clipShape(RoundedRectangle(cornerRadius: 18, style: .continuous))
            }
        }
    }

    struct GroundSwatch: View {
        var ground: Ground
        @Environment(\.colorScheme) private var scheme

        var body: some View { LinearGradient(stops: ground.stops(scheme), startPoint: .top, endPoint: .bottom) }
    }
}
#endif
