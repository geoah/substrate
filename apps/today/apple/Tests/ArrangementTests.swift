#if os(macOS)
import AppKit
import CoreGraphics
import SubstrateUI
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// The two arrangements of a wide window (`Arrangement`): which one a
/// device draws, the columns of the one that leads with Next and how they
/// share the window (`NextColumns`), what its page column holds
/// (`PageColumn`), and how a row of Next is selected (`PaneViewState`).
@MainActor
@Suite struct ArrangementTests {
    // MARK: The choice

    /// A device that never chose draws Next, a page and the clock; what it
    /// chose is kept; and a value this build does not know reads as none.
    @Test func aDeviceThatNeverChoseLeadsWithNext() throws {
        let suite = "ArrangementTests-\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        #expect(Arrangement.standard == .next)
        #expect(Arrangement.kept(in: defaults) == .next)
        defaults.set(Arrangement.day.rawValue, forKey: Arrangement.key)
        #expect(Arrangement.kept(in: defaults) == .day)
        defaults.set("a later build's", forKey: Arrangement.key)
        #expect(Arrangement.kept(in: defaults) == .next)
        #expect(Arrangement.key == "TodayArrangement" && Arrangement.allCases == [.next, .day])
    }

    /// A drawing that names no arrangement draws the day, a page and the
    /// conversation, as every drawing did before there was a choice.
    @Test func aDrawingThatNamesNoneDrawsTheDayAPageAndTheConversation() {
        #expect(EnvironmentValues().arrangement == .day)
        #expect(EnvironmentValues().selectedRow == nil)
    }

    /// The setting is one list of rows, one of them chosen, each with what
    /// choosing it means; a tap on a row chooses its arrangement and no
    /// other command does.
    @Test func theSettingIsOneListOfRows() {
        let words = ArrangementWords()
        for chosen in Arrangement.allCases {
            let list = Arrangement.options(chosen: chosen, words: words)
            #expect(list.mark == .round && list.rows.map(\.id) == ["next", "day"])
            #expect(list.rows.map(\.name) == [words.next, words.day] && list.rows.map(\.line) == [words.nextLine, words.dayLine])
            #expect(list.selected?.id == chosen.rawValue && list.rows.filter(\.selected).count == 1)
            #expect(list.rows.map { Arrangement.chosen(by: $0.command) } == [.next, .day])
        }
        #expect(Arrangement.chosen(by: .settings(.choose(row: .app("prepareAt"), option: "next"))) == nil)
        #expect(Arrangement.chosen(by: .settings(.choose(row: .app(Arrangement.key), option: "neither"))) == nil)
        #expect(Arrangement.chosen(by: .refresh) == nil)
        #expect(!words.title.isEmpty && !words.footer.isEmpty && words.next != words.day)
    }

    // MARK: The columns

    /// The windows the app is used in, in points, with the columns the
    /// arrangement that leads with Next has in each: the widths at which
    /// columns appear are the other arrangement's.
    @Test(arguments: [
        // An iPhone, upright; the largest on its side is too low for three, and has the page beside the day.
        (CGSize(width: 402, height: 874), NextColumns.one),
        (CGSize(width: 956, height: 440), .two),
        (CGSize(width: 874, height: 402), .one),
        // An iPhone Duo: closed, opened flat, and opened and turned upright.
        (CGSize(width: 466, height: 678), .one),
        (CGSize(width: 951, height: 669), .two),
        (CGSize(width: 669, height: 951), .two),
        // iPads upright: the mini, the 11-inch and the 13-inch.
        (CGSize(width: 744, height: 1133), .two),
        (CGSize(width: 834, height: 1210), .two),
        (CGSize(width: 1032, height: 1376), .two),
        // iPads on their side.
        (CGSize(width: 1133, height: 744), .three),
        (CGSize(width: 1210, height: 834), .three),
        (CGSize(width: 1376, height: 1032), .three),
        // An iPad's window drawn narrow beside another app.
        (CGSize(width: 507, height: 1032), .one),
    ])
    func aWindowHasTheColumnsItHasRoomFor(size: CGSize, columns: NextColumns) {
        #expect(NextColumns.fit(width: size.width, height: size.height, sizes: PaneSizes()) == columns)
    }

    /// Two columns from 660 points and three from 1,100, as before; and a
    /// window under 500 points high has the day and the page from 900, and
    /// never three.
    @Test func theWidthsAtWhichColumnsAppearDoNotChange() {
        let sizes = PaneSizes()
        #expect(NextColumns.fit(width: 659, height: 900, sizes: sizes) == .one)
        #expect(NextColumns.fit(width: 660, height: 900, sizes: sizes) == .two)
        #expect(NextColumns.fit(width: 1099, height: 900, sizes: sizes) == .two)
        #expect(NextColumns.fit(width: 1100, height: 900, sizes: sizes) == .three)
        #expect(NextColumns.fit(width: 899, height: 499, sizes: sizes) == .one)
        #expect(NextColumns.fit(width: 900, height: 499, sizes: sizes) == .two)
        #expect(NextColumns.fit(width: 1600, height: 499, sizes: sizes) == .two)
        #expect(NextColumns.fit(width: 1600, height: 500, sizes: sizes) == .three)
        // Every window has as many columns as the other arrangement has where there is a conversation to show.
        for width in stride(from: CGFloat(300), through: 2000, by: 7) {
            for height in [CGFloat(402), 499, 500, 820, 1376] {
                let other = DayColumns.fit(width: width, height: height, chat: true, sizes: sizes)
                let count = other == .one ? NextColumns.one : other == .all ? .three : .two
                #expect(NextColumns.fit(width: width, height: height, sizes: sizes) == count, "\(width) by \(height)")
            }
        }
    }

    /// A Mac window, at each text size (`TextSize`): the window the app
    /// opens at has three columns, and a smaller size has them in a
    /// narrower window.
    @Test(arguments: [
        (CGSize(width: 1180, height: 820), TextSize.standard, NextColumns.three),
        (CGSize(width: 1000, height: 760), .standard, .two),
        (CGSize(width: 1000, height: 760), .smaller, .three),
        (CGSize(width: 900, height: 760), .smallest, .three),
        (CGSize(width: 600, height: 760), .standard, .one),
        (CGSize(width: 600, height: 760), .smaller, .two),
    ])
    func aMacWindowHasMoreColumnsAtASmallerSize(size: CGSize, text: TextSize, columns: NextColumns) {
        #expect(NextColumns.fit(width: size.width, height: size.height, sizes: PaneSizes(scale: text.scale)) == columns)
    }

    /// The columns fill the window between them, none is narrower than a
    /// small iPhone, the day is never the narrower of two, and of three
    /// Next and the page are as wide as each other and the clock no wider.
    @Test(arguments: [402.0, 660, 669, 744, 834, 951, 1032, 1099, 1100, 1133, 1180, 1210, 1376, 1600, 1728, 1740])
    func theColumnsShareTheWindow(width: Double) {
        let width = CGFloat(width)
        let sizes = PaneSizes()
        let columns = NextColumns.fit(width: width, height: 900, sizes: sizes)
        let widths = columns.widths(in: width, sizes: sizes)
        #expect(abs(widths.total - width) < 0.001)
        switch columns {
        case .one:
            #expect(widths == NextColumns.Widths(first: width) && widths.last == 0)
        case .two:
            #expect(widths.clock == 0 && widths.page >= 320 && widths.first >= 340 && widths.first >= widths.page && widths.last == widths.page)
            // The page has what the conversation has in the other arrangement.
            #expect(widths.page == DayColumns.chat.chatWidth(in: width, sizes: sizes))
        case .three:
            #expect(widths.clock >= 320 && widths.page >= 340 && widths.first == widths.page && widths.clock <= widths.page)
            #expect(widths.last == widths.clock)
        }
    }

    /// In a window wider than the three columns at their widest, they keep
    /// those widths and what is left stands around them.
    @Test func aVeryWideWindowKeepsTheColumnsReadable() {
        let sizes = PaneSizes()
        let widths = NextColumns.three.widths(in: 2560, sizes: sizes)
        #expect(widths == NextColumns.Widths(first: 640, page: 640, clock: 460) && widths.total == 1740)
        // At a smaller text size the columns are narrower with everything in them.
        let smaller = PaneSizes(scale: TextSize.smallest.scale)
        #expect(NextColumns.three.widths(in: 2560, sizes: smaller) == NextColumns.Widths(first: 512, page: 512, clock: 368))
        #expect(abs(NextColumns.three.widths(in: 900, sizes: smaller).total - 900) < 0.001)
    }

    // MARK: The page column

    static let entries = [
        PageColumn.Entry(id: "row:task:a", route: .task("a")), PageColumn.Entry(id: "row:task:b", route: .task("b")),
        PageColumn.Entry(id: "row:task:c", route: .task("c")),
    ]

    /// The opened page, whatever it is; else the page of the row that was
    /// selected; else the page of Next's first row; else the projects.
    @Test func thePageColumnHoldsWhatWasOpenedThenWhatIsSelectedThenTheFirstRow() {
        let entries = Self.entries
        // Nothing opened and nothing selected: the first row of Next, which is drawn as selected.
        #expect(PageColumn.of(path: [], selected: nil, entries: entries) == PageColumn(route: .task("a"), row: "row:task:a"))
        // A row was selected: its page, with nowhere to go back to.
        #expect(PageColumn.of(path: [], selected: "row:task:b", entries: entries) == PageColumn(route: .task("b"), back: false, row: "row:task:b"))
        // A page was opened over it: that page, with the way back, and no row is drawn as selected.
        let opened = PageColumn.of(path: [.project("extapi")], selected: "row:task:b", entries: entries)
        #expect(opened == PageColumn(route: .project("extapi"), back: true, row: nil))
        // The last page opened is the one that stands there.
        #expect(PageColumn.of(path: [.projects, .openTasks], selected: nil, entries: entries).route == .openTasks)
        // An opened page that is a row's own (a link to a task of Next): that row is drawn as selected.
        #expect(PageColumn.of(path: [.task("c")], selected: "row:task:b", entries: entries) == PageColumn(route: .task("c"), back: true, row: "row:task:c"))
        // The selected row left Next: the first row's page, until it is back.
        #expect(PageColumn.of(path: [], selected: "row:task:gone", entries: entries).row == "row:task:a")
        // Next holds nothing with a page: the list of projects, and no row.
        #expect(PageColumn.of(path: [], selected: "row:task:b", entries: []) == PageColumn())
        #expect(PageColumn().route == nil && !PageColumn().back)
    }

    /// Next's rows that have a page, in its order: a task's and a suggested
    /// task's are its own, and one whose records are not read has none.
    @Test func theRowsOfNextThatHaveAPage() throws {
        let h = HandScenes.self
        let entries = PageColumn.entries(of: h.full.next)
        #expect(entries.map(\.id) == h.nextRows.map { "row:" + $0.id })
        #expect(entries.map(\.route) == h.nextRows.map { TodayRoute.task($0.id) })
        // The lines under Next are no rows of it.
        #expect(!entries.contains { $0.id.hasPrefix("line:") })
        #expect(PageColumn.entries(of: h.quiet.next).isEmpty)
        // A row whose records are not read opens nothing, and a row that opens a page has that page.
        var waiting = h.nextRows[0]
        waiting.row.trailing = .waits
        var plan = h.nextRows[1]
        plan.row.trailing = .page(.plan)
        let mixed = PageColumn.entries(of: NextPresentation(rows: [waiting, plan]))
        #expect(mixed == [PageColumn.Entry(id: "row:" + plan.id, route: .plan)])
        // A routine is no thing with a page.
        #expect(h.morningRoutine.page == nil && h.planRow.page == .plan)
        // The core's own day: every row of a full Next has its task's page.
        let full = try #require(TodayFixtures.all.first { $0.name == "today-next-full" }).app
        let rows = PageColumn.entries(of: full.pane.next)
        #expect(rows.count == full.pane.next.rows.count && rows.count == 7)
        for entry in rows {
            guard case let .task(page) = full.page(entry.route) else {
                Issue.record("\(entry.id) has no task's page")
                continue
            }
            // A task's row, or a suggested task's, each named for the task whose page it is.
            #expect(entry.id == "row:task:" + page.id || entry.id == "row:heard:" + page.id)
        }
    }

    // MARK: Selecting a row

    /// Where the window draws the page beside the day, a tap on a row of
    /// Next selects it and opens nothing in place; every other line opens
    /// in place as it always did.
    @Test func aTapOnARowOfNextSelectsItWhereItsPageStandsBesideTheDay() {
        let state = PaneViewState(showsDone: false, folded: [])
        state.selecting(Self.entries.map(\.id))
        state.path = [.projects]
        state.toggle("row:task:b")
        #expect(state.selected == "row:task:b" && state.opened.isEmpty && !state.isOpen("row:task:b"))
        // Its page has the page column: whatever was opened there gives way.
        #expect(state.path.isEmpty && state.picked == 1)
        // The row's own button comes the same way (a step that is taken in the row), and selects it.
        state.toggle("row:task:c", closing: nil)
        #expect(state.selected == "row:task:c" && state.opened.isEmpty && state.picked == 2)
        // A tap on the row that is selected is one more: a conversation over its page gives the column back.
        state.toggle("row:task:c")
        #expect(state.selected == "row:task:c" && state.picked == 3)
        // What opens a row through its binding selects it too, and closing it there closes nothing.
        let bound = state.open("row:task:a")
        #expect(!bound.wrappedValue)
        bound.wrappedValue = true
        #expect(state.selected == "row:task:a" && state.opened.isEmpty && state.picked == 4 && !bound.wrappedValue)
        bound.wrappedValue = false
        #expect(state.selected == "row:task:a" && state.picked == 4)
        state.toggle("row:task:c")
        // A meeting, a line that stands for more and a door open in place, as before.
        let door = state.open("door:page:a:flag")
        door.wrappedValue = true
        #expect(door.wrappedValue && state.opened == ["door:page:a:flag"])
        door.wrappedValue = false
        state.toggle("meeting:tomas")
        state.toggle("line:looksdone")
        #expect(state.opened == ["meeting:tomas", "line:looksdone"] && state.isOpen("meeting:tomas") && state.selected == "row:task:c")
        state.toggle("meeting:tomas", closing: "line:looksdone")
        #expect(state.opened.isEmpty && state.picked == 5)
    }

    /// In one column a row opens in place as it does on a phone, and what
    /// was selected is neither drawn nor forgotten.
    @Test func inOneColumnARowOpensInPlace() {
        let state = PaneViewState(showsDone: false, folded: [])
        state.toggle("row:task:b")
        #expect(state.opened == ["row:task:b"] && state.isOpen("row:task:b") && state.selected == nil && state.picked == 0)
        state.toggle("row:task:b")
        #expect(state.opened.isEmpty)
    }

    /// What is selected is kept while the window changes its columns: from
    /// three to two, down to one where a row opens in place, and back.
    @Test func whatIsSelectedIsKeptThroughEveryChangeOfColumns() {
        let rows = Self.entries.map(\.id)
        let state = PaneViewState(showsDone: false, folded: [])
        state.selecting(rows)
        state.toggle("row:task:b")
        // Between three columns and two the rows a tap selects are the same, and nothing changes.
        state.selecting(rows)
        #expect(state.selected == "row:task:b")
        #expect(PageColumn.of(path: state.path, selected: state.selected, entries: Self.entries).row == "row:task:b")
        // One column: a row opens in place there, and the selection waits.
        state.selecting([])
        #expect(state.selected == "row:task:b" && state.selects.isEmpty)
        state.toggle("line:looksdone")
        #expect(state.selected == "row:task:b" && state.opened == ["line:looksdone"])
        // The page column is back: the same row's page stands in it.
        state.selecting(rows)
        #expect(state.selected == "row:task:b" && state.inPlace == ["line:looksdone"])
        #expect(PageColumn.of(path: state.path, selected: state.selected, entries: Self.entries).route == .task("b"))
        // Next changed under it (a row was finished): the selection holds while its row is there.
        state.selecting(["row:task:b", "row:task:c"])
        #expect(state.selected == "row:task:b")
    }

    /// A row that stood open in place is what was being read: where the
    /// window gains the page column, its page stands there, and the row is
    /// a closed line. It is open in place again where the window loses it.
    @Test func aRowOpenInPlaceIsTheOneSelectedWhenTheWindowGainsThePageColumn() {
        let rows = Self.entries.map(\.id)
        let state = PaneViewState(showsDone: false, folded: [])
        state.toggle("row:task:c")
        state.toggle("meeting:tomas")
        state.selecting(rows)
        #expect(state.selected == "row:task:c" && state.picked == 0)
        #expect(!state.isOpen("row:task:c") && state.isOpen("meeting:tomas") && state.inPlace == ["meeting:tomas"])
        // Another row is selected beside the day; in one column again, the row that was open in place is.
        state.toggle("row:task:a")
        state.selecting([])
        #expect(state.selected == "row:task:a" && state.isOpen("row:task:c") && state.inPlace == ["row:task:c", "meeting:tomas"])
        // The window gains the column again: what is open in place is what is read, not what was selected before.
        state.selecting(rows)
        #expect(state.selected == "row:task:c")
        // With nothing open in place, what was selected stays.
        let kept = PaneViewState(showsDone: false, folded: [])
        kept.selected = "row:task:b"
        kept.selecting(rows)
        #expect(kept.selected == "row:task:b")
        // And a row open in place that is the selected one already is left as it is.
        let same = PaneViewState(showsDone: false, folded: [])
        same.opened = ["row:task:a", "row:task:b"]
        same.selected = "row:task:b"
        same.selecting(rows)
        #expect(same.selected == "row:task:b")
    }

    /// The lines of the day are joined by what is drawn open in place: a
    /// row that is selected is a closed line among the others.
    @Test func aSelectedRowIsAClosedLineOfItsList() {
        let pane = HandScenes.full
        let rows = PageColumn.entries(of: pane.next).map(\.id)
        let state = PaneViewState(showsDone: false, folded: [])
        state.opened = ["row:n-lena"]
        // In one column the opened row stands alone, as a card.
        #expect(PaneSlot.slots(of: pane.next.items, open: state.inPlace)[1].joins == Joins())
        // Beside the page column it is a line of the list, joined to the rows around it.
        state.selecting(rows)
        #expect(PaneSlot.slots(of: pane.next.items, open: state.inPlace)[1].joins == Joins(above: true, below: true))
        #expect(state.selected == "row:n-lena")
    }

    // MARK: The screen

    /// What the screen did, and what its first column drew.
    @MainActor final class Seen {
        var sent: [TodayCommand] = []
        var state: PaneViewState?
        var pane: PaneActions?
        /// The row drawn as selected, each time the first column drew.
        var selected: [String?] = []
        /// How many conversations were put on the screen.
        var conversations = 0
        /// How many of them could be closed.
        var closable = 0

        var opened: [TodayRoute] {
            sent.compactMap { if case let .opened(route) = $0 { route } else { nil } }
        }
    }

    /// Drawn above the bar, inside the day's first column: it reads what a
    /// row of the day reads.
    struct Probe: View {
        let seen: Seen
        @Environment(PaneViewState.self) private var state
        @Environment(\.pane) private var pane
        @Environment(\.selectedRow) private var selectedRow

        var body: some View {
            let _ = seen.selected.append(selectedRow)
            Color.clear.frame(height: 0)
                .onAppear {
                    seen.state = state
                    seen.pane = pane
                }
        }
    }

    /// The day's screen in a window, in the arrangement kept in `defaults`.
    private func window(_ app: TodayPresentation, seen: Seen, defaults: UserDefaults, size: CGSize) -> (NSWindow, NSView) {
        let screen = ChatScreen { _, _, close, _, _ in
            AnyView(
                Color.clear.onAppear {
                    seen.conversations += 1
                    if close != nil { seen.closable += 1 }
                })
        }
        let day = DayScreen(app: app, send: { seen.sent.append($0) }) { Probe(seen: seen) }
            .environment(\.chatScreen, screen)
            .environment(\.chatColumn, true)
            .followingArrangement(in: defaults)
        _ = NSApplication.shared
        let hosting = NSHostingView(rootView: day)
        hosting.frame = CGRect(origin: .zero, size: size)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = hosting
        return (window, hosting)
    }

    /// Lays the window out until `done` holds, for as long as five seconds.
    private func settle(_ hosting: NSView, until done: () -> Bool) async throws {
        for _ in 0 ..< 250 {
            hosting.layoutSubtreeIfNeeded()
            if done() { return }
            try await Task.sleep(for: .milliseconds(20))
        }
        try #require(done(), "the screen never got there")
    }

    /// The screen as a whole: the first row's page stands beside the day
    /// until a row is selected; what is selected survives a window that
    /// goes from three columns to two, to one and back, and a change of
    /// arrangement and back; and in the other arrangement, and in one
    /// column, a row opens in place.
    @Test func whatIsSelectedSurvivesTheWindowAndTheArrangementChanging() async throws {
        let app = try #require(TodayFixtures.all.first { $0.name == "today-next-full" }).app
        let rows = PageColumn.entries(of: app.pane.next)
        let third = try #require(rows.dropFirst(2).first)
        let suite = "ArrangementTests-\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }

        let seen = Seen()
        // Three columns, in the arrangement a device that never chose draws.
        let (window, hosting) = window(app, seen: seen, defaults: defaults, size: CGSize(width: 1180, height: 820))
        defer { window.contentView = nil }
        try await settle(hosting) { seen.state?.selects == rows.map(\.id) }
        let state = try #require(seen.state)
        // Nothing was selected: the first row's page stands in the page column, the row is drawn as selected, and
        // the core is told which page is on the screen. No conversation is drawn until one is asked for.
        try await settle(hosting) { seen.selected.last == rows[0].id && seen.opened == [rows[0].route] }
        #expect(state.selected == nil && seen.conversations == 0)

        // A tap on the third row selects it: nothing opens in place.
        state.toggle(third.id)
        try await settle(hosting) { seen.selected.last == third.id && seen.opened.last == third.route }
        #expect(state.opened.isEmpty && state.selected == third.id)

        // A page is opened from the day: it has the page column, with the way back, and no row is selected.
        seen.pane?.open(.openTasks)
        try await settle(hosting) { seen.selected.last == .some(nil) && seen.opened.last == .openTasks }
        #expect(state.path == [.openTasks] && state.selected == third.id)
        // Selecting the row again gives its page the column.
        state.toggle(third.id)
        try await settle(hosting) { seen.selected.last == third.id && state.path.isEmpty }

        // Two columns (an iPad turned upright): the same row is selected.
        hosting.setFrameSize(CGSize(width: 820, height: 1180))
        window.setContentSize(hosting.frame.size)
        try await settle(hosting) { seen.selected.last == third.id && state.selects == rows.map(\.id) }
        #expect(state.selected == third.id)

        // One column: nothing is drawn as selected, and a row opens in place.
        hosting.setFrameSize(CGSize(width: 500, height: 1180))
        window.setContentSize(hosting.frame.size)
        try await settle(hosting) { state.selects.isEmpty && seen.selected.last == .some(nil) }
        state.toggle(rows[1].id)
        #expect(state.opened == [rows[1].id] && state.selected == third.id)
        state.toggle(rows[1].id)

        // Three columns again: the row that was selected is.
        hosting.setFrameSize(CGSize(width: 1180, height: 820))
        window.setContentSize(hosting.frame.size)
        try await settle(hosting) { seen.selected.last == third.id && state.selects == rows.map(\.id) }

        // The other arrangement is chosen in Settings: a row opens in place there, nothing is drawn as selected,
        // and the day's conversation has its column.
        defaults.set(Arrangement.day.rawValue, forKey: Arrangement.key)
        try await settle(hosting) { state.selects.isEmpty && seen.selected.last == .some(nil) && seen.conversations == 1 }
        state.toggle(rows[0].id)
        #expect(state.opened == [rows[0].id] && state.selected == third.id)
        state.toggle(rows[0].id)

        // And back: what was selected is selected.
        defaults.set(Arrangement.next.rawValue, forKey: Arrangement.key)
        try await settle(hosting) { seen.selected.last == third.id && state.selects == rows.map(\.id) }
        #expect(state.selected == third.id && state.opened.isEmpty)
    }

    /// In one column the two arrangements are one: the day alone, a row
    /// opened in place, a page over the day. Each is drawn in both and the
    /// pictures are the same, point for point.
    @Test func inOneColumnTheTwoArrangementsDrawTheSameDay() async throws {
        let app = try #require(TodayFixtures.all.first { $0.name == "today-next-full" }).app
        let row = try #require(PageColumn.entries(of: app.pane.next).dropFirst().first)
        let phone = CGSize(width: 393, height: 1400)
        let scenes: [(path: [TodayRoute], opened: Set<String>, selected: String?)] = [
            ([], [], nil), ([], [row.id], nil), ([.openTasks], [], nil),
            // What was selected in a wider window is not drawn in one column.
            ([], [], row.id),
        ]
        for scene in scenes {
            var pictures: [Data] = []
            for arrangement in Arrangement.allCases {
                let day = DayScreen(app: app, path: scene.path, opened: scene.opened, showsDone: false, selected: scene.selected)
                    .environment(\.drawsGlass, false)
                    .environment(\.arrangement, arrangement)
                pictures.append(try await OffscreenDrawing.png(day, size: phone))
            }
            #expect(pictures[0] == pictures[1], "\(scene.path) \(scene.opened)")
        }
        // And nothing selected is the same picture as something selected: the fourth scene is the first.
        let plain = try await OffscreenDrawing.png(
            DayScreen(app: app, showsDone: false).environment(\.drawsGlass, false).environment(\.arrangement, .next), size: phone)
        let selected = try await OffscreenDrawing.png(
            DayScreen(app: app, showsDone: false, selected: row.id).environment(\.drawsGlass, false).environment(\.arrangement, .next), size: phone)
        #expect(plain == selected)
    }

    /// Every column's first card stands at one height: the day's first card
    /// under its bar, the page's card, the clock's first line and a
    /// conversation's card, whether the page has a way back or not and
    /// whether Next holds anything. Measured in the picture itself, so a
    /// page that changes what stands above its card is found here.
    @Test func everyColumnsFirstCardStandsAtOneHeight() async throws {
        let full = try #require(TodayFixtures.all.first { $0.name == "today-next-full" }).app
        let quiet = try #require(TodayFixtures.all.first { $0.name == "today-next-empty" }).app
        let door = try #require(full.pane.composer.chat)
        let sizes = PaneSizes()
        // Under a bar of one line: the column's top, the bar's row, and the gap to the first card.
        let line = sizes.columnTop + sizes.target + sizes.gap
        let stand = ChatScreen { _, _, _, _, _ in AnyView(Color.white) }
        let scenes: [(name: String, app: TodayPresentation, path: [TodayRoute], asking: ChatDoor?)] = [
            ("a row's page", full, [], nil), ("a page with its way back", full, [.openTasks], nil), ("a conversation", full, [], door),
            ("the projects", quiet, [], nil),
        ]
        for window in [CGSize(width: 1180, height: 820), CGSize(width: 820, height: 1180)] {
            let columns = NextColumns.fit(width: window.width, height: window.height, sizes: sizes)
            let widths = columns.widths(in: window.width, sizes: sizes)
            for scene in scenes {
                let day = DayScreen(app: scene.app, path: scene.path, showsDone: false, asking: scene.asking)
                    .environment(\.drawsGlass, false)
                    .environment(\.chatScreen, stand)
                    .environment(\.chatColumn, true)
                    .environment(\.arrangement, .next)
                let picture = try Picture(try await OffscreenDrawing.png(day, size: window), width: window.width)
                // The day's first card, under the bar's row; then each column beside it, from the window's top.
                let first = try #require(picture.edge(at: widths.first * 0.3, from: sizes.columnTop + sizes.target + 1))
                #expect(abs(first - line) <= 0.5, "\(scene.name), \(columns): the day's first card at \(first)")
                var centres = [widths.first + widths.page / 2]
                if columns == .three { centres.append(widths.first + widths.page + widths.clock / 2) }
                for centre in centres {
                    let top = try #require(picture.edge(at: centre, from: 0))
                    #expect(abs(top - first) <= 0.5, "\(scene.name), \(columns): a column's first card at \(top), the day's at \(first)")
                }
            }
        }
    }

    /// A drawn picture, read back: where down a line of it the first hard
    /// edge is, which a card's top is and a shadow is not.
    struct Picture {
        let rep: NSBitmapImageRep
        /// Pixels a point.
        let scale: CGFloat

        struct Unreadable: Error {}

        init(_ png: Data, width: CGFloat) throws {
            guard let rep = NSBitmapImageRep(data: png) else { throw Unreadable() }
            self.rep = rep
            scale = CGFloat(rep.pixelsWide) / width
        }

        private func shade(_ x: Int, _ y: Int) -> [CGFloat] {
            guard let colour = rep.colorAt(x: x, y: y)?.usingColorSpace(.deviceRGB) else { return [0, 0, 0] }
            return [colour.redComponent, colour.greenComponent, colour.blueComponent]
        }

        /// The first point down the line at `x`, from `from`, where one row
        /// of the picture differs from the row above it by more than a
        /// shadow or a ground's gradient does.
        func edge(at x: CGFloat, from: CGFloat) -> CGFloat? {
            let column = Int(x * scale)
            var above = shade(column, Int(from * scale))
            for row in Int(from * scale) + 1 ..< rep.pixelsHigh {
                let here = shade(column, row)
                if zip(above, here).contains(where: { abs($0 - $1) > 10.0 / 255 }) { return CGFloat(row) / scale }
                above = here
            }
            return nil
        }
    }

    /// A conversation is no column where the day leads with Next: one that
    /// is asked for opens over the last column and can be closed. Over the
    /// page column (the last of two) it gives the column back to a row
    /// that is selected and to a page that is opened; over the clock (the
    /// last of three) it stays, since the page column is free.
    @Test func aConversationOpensOverTheLastColumnAndGivesItBack() async throws {
        let app = try #require(TodayFixtures.all.first { $0.name == "today-next-full" }).app
        let rows = PageColumn.entries(of: app.pane.next)
        let door = try #require(app.pane.composer.chat)
        let suite = "ArrangementTests-\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }

        let seen = Seen()
        let (window, hosting) = window(app, seen: seen, defaults: defaults, size: CGSize(width: 820, height: 1180))
        defer { window.contentView = nil }
        try await settle(hosting) { seen.state?.selects == rows.map(\.id) && seen.pane?.chat != nil }
        let state = try #require(seen.state)
        #expect(seen.conversations == 0)

        // Two columns: the conversation stands over the page column, with Done.
        seen.pane?.chat?(door, nil)
        try await settle(hosting) { seen.conversations == 1 }
        #expect(seen.closable == 1)
        // A row is selected: its page has the column, so the conversation is closed. Asked for again, it is
        // another screen.
        state.toggle(rows[1].id)
        try await settle(hosting) { seen.selected.last == rows[1].id }
        seen.pane?.chat?(door, nil)
        try await settle(hosting) { seen.conversations == 2 }
        // A page is opened: the same. The conversation asked for after it is a third.
        seen.pane?.open(.openTasks)
        try await settle(hosting) { state.path == [.openTasks] }
        seen.pane?.chat?(door, nil)
        try await settle(hosting) { seen.conversations == 3 }

        // Three columns: the conversation that is open stays as it is, now over the clock.
        hosting.setFrameSize(CGSize(width: 1180, height: 820))
        window.setContentSize(hosting.frame.size)
        try await settle(hosting) { state.selects == rows.map(\.id) }
        // A row is selected and a page opened beside it: neither closes it, so asking for nothing new, no
        // fourth conversation is put on the screen.
        state.toggle(rows[2].id)
        try await settle(hosting) { seen.selected.last == rows[2].id }
        seen.pane?.open(.projects)
        try await settle(hosting) { state.path == [.projects] }
        try await Task.sleep(for: .milliseconds(100))
        hosting.layoutSubtreeIfNeeded()
        #expect(seen.conversations == 3 && seen.closable == 3)
    }
}
#endif
