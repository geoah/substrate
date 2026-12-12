import SubstrateUI
import SwiftUI
import TodayCore

// The list of projects, under its search field and its filter, and a
// project's page.

// MARK: Projects

/// The projects: the line that opens the priorities, a field that narrows
/// the list as it is typed in, the filter that says which are listed, and
/// the list, a tree whose folded branches are not drawn. While something
/// is typed the list is every project that matches, whatever the filter,
/// so the filter steps aside.
struct ProjectsPageView: View {
    var page: ProjectsPage

    /// What is typed is the view's: the page says which lines it matches.
    @State private var typed: String

    /// - Parameter typed: what the field holds at first, for a gallery.
    init(page: ProjectsPage, typed: String = "") {
        self.page = page
        _typed = State(initialValue: typed)
    }

    private var searching: Bool { !typed.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    var body: some View {
        PageTitle(title: page.title)
        // The way to the priorities, which the day does not draw: the page's first line, over its field.
        if let priorities = page.priorities { PageLines(lines: [priorities]) }
        SearchFieldView(field: page.search, text: $typed)
        if !searching { FilterDoor(door: page.filter, id: Self.filterID) }
        let shown = page.shown(typed: typed)
        if shown.isEmpty {
            if let words = searching ? page.search.none : page.empty { PageText(words, quiet: true) }
        } else {
            ProjectLines(lines: shown)
        }
    }

    /// What keeps the filter's list open or closed.
    static let filterID = "door:projects:show"
}

/// The field over a list that narrows it as it is typed in, on every page
/// that has one: the glass of what narrows a list before its words, and the
/// way to empty it at its end while it holds something.
struct SearchFieldView: View {
    var field: SearchField
    @Binding var text: String

    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    @Environment(\.words) private var words
    @FocusState private var focused: Bool

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: Symbol.search.systemName).font(sizes.font(.subheadline, weight: .semibold)).foregroundStyle(.inkSecond)
                .accessibilityHidden(true)
            TextField(field.placeholder, text: $text)
                .font(sizes.text.body)
                .textFieldStyle(.plain)
                .focused($focused)
                .writes(focused)
                .submitLabel(.search)
                .autocorrectionDisabled()
                #if os(iOS)
            .textInputAutocapitalization(.never)
                #endif
                .accessibilityLabel(field.placeholder)
            if !text.isEmpty {
                IconButton(Symbol.dismiss, label: words.clear, small: true) { text = "" }.transition(.opacity)
            }
        }
        .padding(.leading, sizes(14))
        .padding(.trailing, text.isEmpty ? sizes(14) : 0)
        .frame(minHeight: sizes.target)
        .background(TodayLook.bed(scheme), in: RoundedRectangle(cornerRadius: sizes.bedRadius, style: .continuous))
    }
}

/// Projects as a tree of rows that open their pages: what a folded one
/// holds is not drawn.
struct ProjectLines: View {
    var lines: [ProjectLine]

    @Environment(PaneViewState.self) private var state

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            let shown = lines.shown(folded: state.folded)
            // Where a project inside another folds, every such row keeps the arrow's room, so their counts end on one line.
            let folds = shown.contains { $0.compact && $0.nesting.disclosure != nil }
            ForEach(Array(shown.enumerated()), id: \.element.id) { index, line in
                ProjectLineView(line: line, first: index == 0, folds: folds)
            }
        }
    }
}

/// A project as a row whose tap opens its page. One at the top of the list
/// is its full row, on the grid of every list on a card
/// (`PaneSizes.CardList`): its tile, its name, how many of its tasks are
/// open and how many people wait, and its most pressing open thing where
/// it has one. One inside another is one low line, drawn in one step a
/// level: a small tile, its name and the same counts. A project that holds
/// projects ends its line with their fold's arrow, and how many beside it
/// while they are folded away; only the line above a project at the top
/// parts it from the one before.
struct ProjectLineView: View {
    @Environment(\.sizes) private var sizes
    var line: ProjectLine
    var first = true
    /// Its list holds a compact row with a fold: a compact row with none
    /// then keeps the arrow's room, so the counts end on one line.
    var folds = false
    @Environment(\.pane) private var pane
    @Environment(PaneViewState.self) private var state

    /// The room of a flag's stripe, kept by a row with no flag, so the
    /// tiles stand on one line down the list.
    private func kept(_ room: CGFloat) -> CGFloat { line.stripe.flag == nil ? room : 0 }

    var body: some View {
        Indented(nesting: line.nesting) {
            HStack(alignment: line.compact ? .center : .top, spacing: 6) {
                Button {
                    pane.open(line.opens)
                } label: {
                    if line.compact { compact } else { full }
                }
                .buttonStyle(.plain)
                .accessibilityValue(line.stripe.spoken)
                .accessibilityHint("Opens its page")
                // The fold of the projects inside it ends its line, how many said beside its arrow while they are folded.
                if let fold = line.nesting.disclosure {
                    if state.isFolded(fold.key), let short = fold.short {
                        Text(short).font(sizes.text.footnote.monospacedDigit()).foregroundStyle(.inkSecond).accessibilityHidden(true)
                            .padding(.top, line.compact ? 0 : sizes.gap + 2)
                    }
                    FoldArrow(disclosure: fold)
                } else if folds, line.compact {
                    Color.clear.frame(width: sizes.target, height: 1).accessibilityHidden(true)
                }
            }
        }
        .rowLine(!first && !line.compact)
    }

    private var full: some View {
        HStack(alignment: .firstTextBaseline, spacing: sizes.list.gap) {
            FirstLineMark(width: sizes.leadBox) { TileView(tile: line.tile, size: .row) }
            VStack(alignment: .leading, spacing: 2) {
                Text(line.name).font(sizes.text.rowTitle).foregroundStyle(.ink).multilineTextAlignment(.leading)
                    .fixedSize(horizontal: false, vertical: true)
                if let pill = line.pill { PillView(pill) }
                if let text = line.line {
                    Text(text).font(sizes.text.second).foregroundStyle(.inkSecond).multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let pressing = line.pressing {
                    Text(pressing).font(sizes.text.second).foregroundStyle(.ink).multilineTextAlignment(.leading).lineLimit(2)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .stripe(line.stripe, inset: 2, room: sizes.list.stripeRoom)
        .padding(.leading, kept(sizes.list.stripeRoom))
        .padding(.vertical, sizes.gap)
        .frame(minHeight: sizes.target, alignment: .top)
        .contentShape(Rectangle())
    }

    /// Its name, and its counts at the trailing edge of the name's first
    /// line, whatever the name's length: a name too long for the line runs
    /// on under its own first word, beside nothing, and the counts stay
    /// where every row's are, so they are read down one edge of the list.
    /// Only where a word of the name is wider than the room the counts
    /// leave it, as on the narrowest phone two levels in, the name has the
    /// row and the counts stand under it at the same edge: no word is
    /// broken to keep a count beside it.
    private var compact: some View {
        ViewThatFits(in: .horizontal) {
            compactLine(countsBeside: true)
            compactLine(countsBeside: false)
        }
        .stripe(line.stripe, inset: 4, room: sizes(8))
        .padding(.leading, kept(sizes(8)))
        .padding(.vertical, sizes(7))
        // One line, a whole target tall.
        .frame(minHeight: sizes.target)
        .contentShape(Rectangle())
    }

    private func compactLine(countsBeside: Bool) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: sizes(8)) {
            FirstLineMark(width: sizes.smallMark, font: sizes.text.bodyStrong) { TileView(tile: line.tile, size: .chip) }
            VStack(alignment: .leading, spacing: 1) {
                if countsBeside {
                    // Offered this arrangement, the name asks for the room of its widest word and takes what there is.
                    VStack(alignment: .leading, spacing: 0) {
                        name.frame(idealWidth: 0, maxWidth: .infinity, alignment: .leading)
                        widestWord
                    }
                } else {
                    name
                }
                if let pill = line.pill { PillView(pill) }
                if !countsBeside { counts.frame(maxWidth: .infinity, alignment: .trailing) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if countsBeside { counts }
        }
    }

    /// The room the name's widest word takes on one line, and nothing drawn.
    private var widestWord: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(line.name.split(whereSeparator: \.isWhitespace).enumerated()), id: \.offset) { _, word in
                Text(word).font(sizes.text.bodyStrong).lineLimit(1).fixedSize().frame(height: 0)
            }
        }
        .hidden()
        .accessibilityHidden(true)
    }

    private var name: some View {
        Text(line.name).font(sizes.text.bodyStrong).foregroundStyle(.ink).multilineTextAlignment(.leading)
            .fixedSize(horizontal: false, vertical: true)
    }

    @ViewBuilder private var counts: some View {
        if let text = line.line {
            Text(text).font(sizes.text.footnote.monospacedDigit()).foregroundStyle(.inkSecond).lineLimit(1).fixedSize()
        }
    }
}

// MARK: A project

/// A project's flag, in its page's bar: the flag's button, pressed while
/// its three options are open at the top of the page, where it sends the
/// page.
struct ProjectFlagButton: View {
    var page: ProjectPage
    /// Scrolls the page to its top, where the options open.
    var top: () -> Void

    @Environment(PaneViewState.self) private var state

    var body: some View {
        let id = ProjectPageView.flagID(page.id)
        IconButton(
            Symbol.flag, label: "Flag: \(page.flag.word). Show the three options", look: state.isOpen(id) || page.flag.open ? .pressed : .quiet
        ) {
            state.toggle(id)
            top()
        }
        .accessibilityValue(page.flag.stripe.spoken)
    }
}

struct ProjectDecisions: View {
    let page: ProjectPage
    @Environment(\.pane) private var pane
    @Environment(\.sizes) private var sizes

    var body: some View {
        if !page.decisions.isEmpty {
            VStack(alignment: .leading, spacing: 8) {
                Text("Needs your decision").font(sizes.text.rowTitle)
                ForEach(page.decisions) { decision in
                    Button {
                        pane.open(.task(decision.task))
                    } label: {
                        HStack(spacing: 10) {
                            Image(systemName: "checklist").foregroundStyle(.inkSecond)
                            VStack(alignment: .leading, spacing: 3) {
                                Text(decision.title).font(sizes.text.rowTitle).foregroundStyle(.ink)
                                Text(decision.detail).font(sizes.text.footnote).foregroundStyle(.inkSecond)
                            }
                            Spacer(minLength: 4)
                            Image(systemName: "chevron.right").foregroundStyle(.inkQuiet)
                        }.contentShape(Rectangle())
                    }.buttonStyle(.plain)
                }
            }
        }
    }
}

/// A project's page: where it is, its name, what it says of itself, and
/// its tasks under their filter. Then one line each for what else it
/// holds, and only where it holds it: the tasks past the first ten, its
/// work sessions, meetings today, suggestions, the projects inside it, and
/// what happened on it. A line that opens in place ends with the
/// arrow of what does, and the one that opens a page with the arrow right.
/// Nothing is headed that holds nothing, and no list has a panel of its
/// own: each stands on the page's card.
struct ProjectPageView: View {
    var page: ProjectPage
    var head = true
    var showMoss = true
    /// An embedding can opt in when it has no session list of its own.
    var showWorkSessions: Bool? = nil

    @Environment(PaneViewState.self) private var state
    @Environment(\.sizes) private var sizes

    static func flagID(_ id: String) -> String { "project:" + id }
    private var moreID: String { "project:more:" + page.id }
    private var sessionsID: String { "project:sessions:" + page.id }
    static func meetingsID(_ id: String) -> String { "project:meetings:" + id }
    private var insideID: String { "project:inside:" + page.id }
    private var happenedID: String { "project:happened:" + page.id }

    var body: some View {
        if head {
            VStack(alignment: .leading, spacing: 0) {
                // The projects it is inside, above its name, and the way to the nearest.
                if let within = page.within { WithinLink(button: within) }
                PageTitle(icon: .tile(page.tile), title: page.name, stripe: page.flag.stripe)
            }
        } else if let within = page.within {
            WithinLink(button: within)
        }
        if state.isOpen(Self.flagID(page.id)) || page.flag.open { FlagOptionsView(control: page.flag).transition(.unfold) }
        if let summary = page.summary {
            Folded(brief: page.brief, id: "summary:" + page.id) { all in
                ProjectDescription(text: all ? summary : page.brief?.text ?? summary, cut: !all && page.brief != nil)
            }
        }
        if showMoss, let moss = page.moss { MossBoxView(box: moss) }
        if head { ProjectDecisions(page: page) }
        if let filter = page.filter { FilterDoor(door: filter, id: "door:project:\(page.id):tasks") }
        if !page.tasks.isEmpty { TaskLines(lines: page.tasks) }
        if let empty = page.empty { PageText(empty, quiet: true) }
        if hasLines {
            VStack(alignment: .leading, spacing: 0) {
                if let more = page.more {
                    PageFold(id: moreID, text: more) { TaskLines(lines: page.rest) }
                }
                if hasWorkSessions {
                    PageFold(id: sessionsID, text: "Work sessions (\(page.workSessions.count))") {
                        ForEach(Array(page.workSessions.enumerated()), id: \.element.id) { index, row in
                            SessionLineView(row: row, first: index == 0)
                        }
                    }
                }
                if let meetings = page.meetings {
                    PageFold(id: Self.meetingsID(page.id), text: meetings) { MeetingLines(lines: page.coming) }
                }
                if let suggested = page.suggested { PageDoor(button: suggested) }
                if let inside = page.inside {
                    PageFold(id: insideID, text: inside) { ProjectLines(lines: page.projects) }
                }
                if let happened = page.happened {
                    PageFold(id: happenedID, text: happened) { HappenedView(lines: page.timeline) }
                }
            }
            .overlay(alignment: .bottom) { PageHairline() }
        }
    }

    private var hasWorkSessions: Bool { (showWorkSessions ?? head) && !page.workSessions.isEmpty }

    private var hasLines: Bool {
        page.more != nil || hasWorkSessions || page.meetings != nil || page.suggested != nil || page.inside != nil || page.happened != nil
    }
}

/// A project's description, as Markdown: emphasis as emphasis, a link as a
/// link that opens, a record it names as that record's pill. Its opening
/// words are four lines at most, whatever the width and the text size.
struct ProjectDescription: View {
    @Environment(\.sizes) private var sizes
    var text: String
    var cut: Bool

    var body: some View {
        RecordMarkdownText(text)
            .font(sizes.text.body)
            .foregroundStyle(.ink)
            .multilineTextAlignment(.leading)
            .lineLimit(cut ? 4 : nil)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// The hairline that parts one line of a page from the next.
struct PageHairline: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
    }
}

/// One line of a page that opens in place to what it counts: its words,
/// and at its trailing edge the arrow of what opens in place. What it
/// holds is drawn under it.
struct PageFold<Content: View>: View {
    var id: String
    var text: String
    @ViewBuilder var content: () -> Content

    @Environment(PaneViewState.self) private var state
    @Environment(\.sizes) private var sizes

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            OpensToList(id: id, font: sizes.text.bodyStrong) {
                Text(text).font(sizes.text.bodyStrong).foregroundStyle(.ink).multilineTextAlignment(.leading)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if state.isOpen(id) {
                // One view that arrives, with room under it before the next line.
                VStack(alignment: .leading, spacing: 0, content: content).padding(.bottom, sizes.gap).transition(.unfold)
            }
        }
        .overlay(alignment: .top) { PageHairline() }
    }
}

/// The lines at a page's head that stand for another page: the way to the
/// priorities over the list of projects, and what is not with the owner
/// and the suggested tasks over every open task. Each is a line that stands for
/// more (`DayLine`: its mark, its words, which say what and then how many,
/// and the arrow right), drawn on the page's own card with no surface of
/// its own, on the grid of a list on a card (`PaneSizes.CardList`): its
/// mark in the box a project's tile has, its words where a project's name
/// starts, and its arrow in the column a task's tick is in. A hairline
/// parts two of them.
struct PageLines: View {
    var lines: [DayLine]

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(lines.enumerated()), id: \.element.id) { index, line in
                PageLineView(line: line).rowLine(index > 0)
            }
        }
    }
}

/// One line at a page's head that opens another page (`PageLines`). The
/// whole line is its button, a whole target tall. A line that opens in
/// place is none of a page's head, and draws nothing here.
struct PageLineView: View {
    var line: DayLine

    @Environment(\.pane) private var pane
    @Environment(\.sizes) private var sizes

    var body: some View {
        if case let .page(route) = line.opens {
            let font = sizes.text.bodyStrong
            Button {
                pane.open(route)
            } label: {
                HStack(alignment: .firstTextBaseline, spacing: 0) {
                    FirstLineMark(width: sizes.leadBox, font: font) { GlyphView(glyph: line.glyph, size: .row) }
                        .padding(.trailing, sizes.list.gap)
                    Text(line.title)
                        .font(font)
                        .foregroundStyle(.ink)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                        // A count that changes is the same line counting, not one line over another.
                        .contentTransition(.numericText())
                        .frame(maxWidth: .infinity, alignment: .leading)
                    FirstLineMark(width: sizes.target, font: font) { RowChevron(turn: .page) }
                }
                .padding(.leading, sizes.list.stripeRoom)
                .padding(.vertical, sizes.gap)
                .frame(minHeight: sizes.target)
                // Never lower than its words, whatever room it is offered.
                .fixedSize(horizontal: false, vertical: true)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityHint(line.hint ?? "Opens its page")
        }
    }
}

/// One line of a page that opens another page: its words, and at its
/// trailing edge the arrow right, in the column where the lines that open
/// in place beside it have theirs. The whole line is its button, a whole
/// target tall.
struct PageDoor: View {
    var button: ButtonPresentation

    @Environment(\.pane) private var pane
    @Environment(\.sizes) private var sizes

    var body: some View {
        Button {
            if let command = button.command { pane.send(command) }
            if let route = button.opens { pane.open(route) }
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: sizes.row.controlGap) {
                Text(button.title).font(sizes.text.bodyStrong).foregroundStyle(.ink).multilineTextAlignment(.leading)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                FirstLineMark(width: sizes.row.chevron, font: sizes.text.bodyStrong) { RowChevron(turn: .page) }
            }
            .frame(minHeight: sizes.target)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityHint("Opens its page")
        .overlay(alignment: .top) { PageHairline() }
    }
}

/// What happened on a project, the newest first, in one order by time: the
/// first line of each day says the day, as a date, and every line has its
/// clock time, with its one link under its words. The newest day is said
/// by the line that opens the list ("What happened, Thu 19 Nov"), which
/// stands directly over its lines, so it is not said a second time.
struct HappenedView: View {
    @Environment(\.sizes) private var sizes
    var lines: [TimelineLine]

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(lines.enumerated()), id: \.element.id) { index, line in
                if index > 0, let day = line.day {
                    Text(day).font(sizes.text.sectionLabel).foregroundStyle(.inkSecond)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.top, 14)
                        .accessibilityAddTraits(.isHeader)
                }
                TimelineLineView(line: line).padding(.top, index == 0 ? 0 : 6)
            }
        }
    }
}
