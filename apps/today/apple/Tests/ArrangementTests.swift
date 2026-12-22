#if os(macOS)
import AppKit
import CoreGraphics
import SubstrateUI
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

// These fixtures exercise the column layout even when the app opens in island mode.
@MainActor
extension View {
    func testingColumnLayout() -> some View { defaultAppStorage(ColumnTestDefaults.store) }
}

@MainActor
private enum ColumnTestDefaults {
    static let store: UserDefaults = {
        let defaults = UserDefaults(suiteName: "SubstrateTodayTests.ColumnLayout")!
        defaults.set(false, forKey: Island.key)
        return defaults
    }()
}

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
        // It names the parts as the day's own heads do: Today, and no clock.
        #expect(words.next == "Next, a page, Today" && words.nextLine.contains("Today has a column of its own"))
        #expect(!(words.next + words.nextLine + words.day + words.dayLine).contains("clock"))
    }

    /// "Columns" is drawn only where the window can have two columns, held
    /// as it is or turned on its side: on an iPad, and on an iPhone Duo
    /// while it is open. An iPhone never has two, on its side either, and
    /// has nothing to choose.
    @Test func columnsAreChosenOnlyWhereTheWindowCanHaveTwo() {
        /// A window `width` by `height` whose safe edges take `top` and
        /// `bottom` from its height: the room the day has in it as it is
        /// held, and once it is turned.
        func applies(_ width: CGFloat, _ height: CGFloat, top: CGFloat = 24, bottom: CGFloat = 20) -> Bool {
            Arrangement.applies(held: CGSize(width: width, height: height), turned: CGSize(width: height - top - bottom, height: width))
        }
        // iPhones, upright: turned, the largest is 860 points between its safe edges and 440 high, short of two.
        #expect(!applies(393, 852, top: 59, bottom: 34) && !applies(402, 874, top: 62, bottom: 34) && !applies(440, 956, top: 62, bottom: 34))
        // And on their side, as they are held then.
        #expect(!Arrangement.applies(held: CGSize(width: 832, height: 440), turned: CGSize(width: 419, height: 956)))
        // An iPhone Duo: closed it has one column whichever way; opened it has two, flat and upright.
        #expect(!applies(466, 678, top: 59, bottom: 34))
        #expect(applies(951, 669) && applies(669, 951))
        // iPads, upright and on their side.
        #expect(applies(744, 1133) && applies(834, 1210) && applies(1032, 1376) && applies(1210, 834) && applies(1376, 1032))
        // An iPad's window drawn narrow beside another app has one column, and two once it is turned.
        #expect(applies(507, 1032))
        // A drawing, and a Mac, say nothing and have the setting.
        #expect(EnvironmentValues().columnsApply)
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
    /// Next and the page are as wide as each other and Today no wider.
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
            #expect(widths.today == 0 && widths.page >= 320 && widths.first >= 340 && widths.first >= widths.page && widths.last == widths.page)
            // The page has what the conversation has in the other arrangement.
            #expect(widths.page == DayColumns.chat.chatWidth(in: width, sizes: sizes))
        case .three:
            #expect(widths.today >= 320 && widths.page >= 340 && widths.first == widths.page && widths.today <= widths.page)
            #expect(widths.last == widths.today)
        }
    }

    /// In a window wider than the three columns at their widest, they keep
    /// those widths and what is left stands around them.
    @Test func aVeryWideWindowKeepsTheColumnsReadable() {
        let sizes = PaneSizes()
        let widths = NextColumns.three.widths(in: 2560, sizes: sizes)
        #expect(widths == NextColumns.Widths(first: 640, page: 640, today: 460) && widths.total == 1740)
        // At a smaller text size the columns are narrower with everything in them.
        let smaller = PaneSizes(scale: TextSize.smallest.scale)
        #expect(NextColumns.three.widths(in: 2560, sizes: smaller) == NextColumns.Widths(first: 512, page: 512, today: 368))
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
        #expect(h.morningRoutine.page == nil && h.planTheDay.page == .plan)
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
        let screen = ChatScreen { _, _, _, close, _, _ in
            AnyView(
                Color.clear.onAppear {
                    seen.conversations += 1
                    if close != nil { seen.closable += 1 }
                })
        }
        let day = DayScreen(app: app, send: { seen.sent.append($0) }) { Probe(seen: seen) }.testingColumnLayout()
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
    private func settle(_ hosting: NSView, sourceLocation: SourceLocation = #_sourceLocation, until done: () -> Bool) async throws {
        for _ in 0 ..< 250 {
            hosting.layoutSubtreeIfNeeded()
            if done() { return }
            try await Task.sleep(for: .milliseconds(20))
        }
        try #require(done(), "the screen never got there", sourceLocation: sourceLocation)
    }

    /// The screen as a whole: the first row's page stands beside the day
    /// until a row is selected; what is selected survives a window that
    /// goes from three columns to two, to one and back, and a change of
    /// arrangement and back; and in the other arrangement, and in one
    /// column, a row opens in place.
    @Test func whatIsSelectedSurvivesTheWindowAndTheArrangementChanging() async throws {
        let app = try #require(TodayFixtures.all.first { $0.name == "today-next-full" }).app
        let rows = PageColumn.entries(of: app.pane.next)
        // Every row a tap selects beside the page column: Next's own, and what the line under them opens to.
        let selectable = PageColumn.entries(of: app.pane).map(\.id)
        #expect(selectable.count > rows.count && Array(selectable.prefix(rows.count)) == rows.map(\.id))
        let third = try #require(rows.dropFirst(2).first)
        let suite = "ArrangementTests-\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }

        let seen = Seen()
        // Three columns, in the arrangement a device that never chose draws.
        let (window, hosting) = window(app, seen: seen, defaults: defaults, size: CGSize(width: 1180, height: 820))
        defer { window.contentView = nil }
        try await settle(hosting) { seen.state?.selects == selectable }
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
        try await settle(hosting) { seen.selected.last == third.id && state.selects == selectable }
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
        try await settle(hosting) { seen.selected.last == third.id && state.selects == selectable }

        // The other arrangement is chosen in Settings: a row opens in place there, nothing is drawn as selected,
        // and the day's conversation has its column.
        defaults.set(Arrangement.day.rawValue, forKey: Arrangement.key)
        try await settle(hosting) { state.selects.isEmpty && seen.selected.last == .some(nil) && seen.conversations == 1 }
        state.toggle(rows[0].id)
        #expect(state.opened == [rows[0].id] && state.selected == third.id)
        state.toggle(rows[0].id)

        // And back: what was selected is selected.
        defaults.set(Arrangement.next.rawValue, forKey: Arrangement.key)
        try await settle(hosting) { seen.selected.last == third.id && state.selects == selectable }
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
                let day = DayScreen(app: app, path: scene.path, opened: scene.opened, showsDone: false, selected: scene.selected).testingColumnLayout()
                    .environment(\.drawsGlass, false)
                    .environment(\.arrangement, arrangement)
                pictures.append(try await OffscreenDrawing.png(day, size: phone))
            }
            #expect(pictures[0] == pictures[1], "\(scene.path) \(scene.opened)")
        }
        // And nothing selected is the same picture as something selected: the fourth scene is the first.
        let plain = try await OffscreenDrawing.png(
            DayScreen(app: app, showsDone: false).testingColumnLayout().environment(\.drawsGlass, false).environment(\.arrangement, .next), size: phone)
        let selected = try await OffscreenDrawing.png(
            DayScreen(app: app, showsDone: false, selected: row.id).testingColumnLayout().environment(\.drawsGlass, false).environment(\.arrangement, .next),
            size: phone)
        #expect(plain == selected)
    }

    /// Under the bar's row every column begins at one height, in both
    /// arrangements, whatever begins it: a card (what cannot wait, a
    /// page's card, a conversation's), or a named part's head, which has
    /// no surface, with its first line one head lower. So the head that
    /// leads the first column (Updates', or Next's where nothing came in)
    /// and Today's head in the last of three stand on one line, and so do
    /// their first lines; a page's card begins on the heads' line. Whether
    /// the page has a way back, a control of its own in its bar (a
    /// project's flag) or neither, and whether Next holds anything. On an
    /// iPad on its side and upright, and in a Mac's window. Measured in
    /// the picture itself, so a page or a part that changes what stands
    /// above its first line is found here.
    @Test func underTheBarsRowEveryColumnBeginsAtOneHeight() async throws {
        let full = try #require(TodayFixtures.all.first { $0.name == "today-next-full" }).app
        let quiet = try #require(TodayFixtures.all.first { $0.name == "today-next-empty" }).app
        // Something cannot wait: a card begins the first column, and no head.
        let urgent = try #require(TodayFixtures.all.first { $0.name == "today-interrupt" }).app
        let door = try #require(full.pane.composer.chat)
        let sizes = PaneSizes()
        // Under a bar of one line: the column's top, the bar's row, and the gap under it. Every column begins here.
        let line = sizes.columnTop + sizes.target + sizes.gap
        // A part's head, and the gap between it and the part's first line.
        let head = sizes(28) + sizes.gap
        let stand = ChatScreen { _, _, _, _, _, _ in AnyView(Color.white) }
        let scenes: [(name: String, app: TodayPresentation, path: [TodayRoute], asking: ChatDoor?)] = [
            ("a row's page", full, [], nil), ("a page with its way back", full, [.openTasks], nil),
            ("a page with a control in its bar", full, [.project("extapi")], nil), ("a conversation", full, [], door),
            ("the projects", quiet, [], nil), ("something that cannot wait", urgent, [], nil),
        ]
        var measured = 0
        var heads = (first: 0, today: 0, cards: 0)
        for arrangement in Arrangement.allCases {
            for window in [CGSize(width: 1180, height: 820), CGSize(width: 820, height: 1180), OffscreenDrawing.mac] {
                for scene in scenes {
                    // Where each column stands, and whether the first of them is the day or a page over it.
                    let columns = Self.columns(arrangement, in: window, paged: !scene.path.isEmpty, sizes: sizes)
                    let day = DayScreen(app: scene.app, path: scene.path, showsDone: false, asking: scene.asking).testingColumnLayout()
                        .environment(\.drawsGlass, false)
                        .environment(\.chatScreen, stand)
                        .environment(\.chatColumn, true)
                        .environment(\.arrangement, arrangement)
                    let picture = try Picture(try await OffscreenDrawing.png(day, size: window), width: window.width)
                    let said = "\(arrangement), \(Int(window.width)) by \(Int(window.height)), \(scene.name)"
                    // The first column: the day under its bar's row, or a page over the day, from the window's top.
                    let first = try #require(picture.edge(at: columns.first, from: columns.dayCovered ? 0 : sizes.columnTop + sizes.target + 1))
                    let leads = Self.headLeads(arrangement, in: window, scene.app.pane, covered: columns.dayCovered, sizes: sizes)
                    #expect(abs(first - line - (leads ? head : 0)) <= 0.5, "\(said): the first column's first surface at \(first)")
                    if leads { heads.first += 1 } else { heads.cards += 1 }
                    for centre in columns.others {
                        let top = try #require(picture.edge(at: centre, from: 0))
                        // Today's column begins with Today's head, unless a conversation's card stands over it.
                        let today =
                            centre == columns.today && scene.asking == nil
                            && !PanePlace.places(of: scene.app.pane, in: [.today], open: [], showsDone: false).isEmpty
                        #expect(abs(top - line - (today ? head : 0)) <= 0.5, "\(said): a column's first surface at \(top), the first column's at \(first)")
                        if today { heads.today += 1 }
                        measured += 1
                    }
                }
            }
        }
        // Every scene has a column beside its first, at every size; and each way a column begins was measured.
        #expect(measured >= Arrangement.allCases.count * 3 * scenes.count)
        #expect(heads.first > 0 && heads.today > 0 && heads.cards > 0, "\(heads)")
    }

    /// Whether the first column's first place is a named part's head, and
    /// no surface: wherever nothing stands above the named parts, so
    /// Updates, or Next where nothing came in, begins the day.
    static func headLeads(_ arrangement: Arrangement, in window: CGSize, _ pane: PanePresentation, covered: Bool, sizes: PaneSizes) -> Bool {
        guard !covered else { return false }
        let three = arrangement == .next && NextColumns.fit(width: window.width, height: window.height, sizes: sizes) == .three
        let places = PanePlace.places(of: pane, in: three ? PaneSection.besideToday : PaneSection.allCases, open: [], showsDone: false)
        return places.first?.isHead == true
    }

    /// Where to measure each column of a window: a line down the first
    /// column that crosses its first card and nothing of its bar, and one
    /// down the middle of each column beside it; and which of those is
    /// Today's, the last of three where the day leads with Next.
    /// - Parameter paged: a page is open, which in the other arrangement
    ///   covers the day where the day has only the conversation beside it.
    static func columns(
        _ arrangement: Arrangement, in window: CGSize, paged: Bool, sizes: PaneSizes
    ) -> (first: CGFloat, dayCovered: Bool, others: [CGFloat], today: CGFloat?) {
        switch arrangement {
        case .next:
            let columns = NextColumns.fit(width: window.width, height: window.height, sizes: sizes)
            let widths = columns.widths(in: window.width, sizes: sizes)
            var others = [widths.first + widths.page / 2]
            let today = columns == .three ? widths.first + widths.page + widths.today / 2 : nil
            if let today { others.append(today) }
            return (widths.first * 0.3, false, others, today)
        case .day:
            let columns = DayColumns.fit(width: window.width, height: window.height, chat: true, sizes: sizes)
            let chat = columns.chatWidth(in: window.width, sizes: sizes)
            let side = columns.sideWidth(in: window.width - chat, sizes: sizes)
            let day = window.width - chat - side
            var others = [window.width - chat / 2]
            if columns == .all { others.insert(day + side / 2, at: 0) }
            // Beside the conversation alone a page covers the day, and its own card is the first column's.
            let covered = paged && columns == .chat
            return (covered ? day * 0.5 : day * 0.3, covered, others, nil)
        }
    }

    /// The row whose page stands beside the day is outlined as well as
    /// filled: a line one point wide, 3:1 or more against the row's own
    /// surface, in light and in dark, on every ground. The fill alone was two shades from
    /// the rows around it. It is drawn on the row that is selected and on
    /// no other, in both arrangements: in the other one, on the row whose
    /// page was opened beside the day.
    @Test func theSelectedRowIsOutlinedInBothAppearancesAndBothArrangements() async throws {
        let app = try #require(TodayFixtures.all.first { $0.name == "today-next-full" }).app
        let rows = PageColumn.entries(of: app.pane.next)
        let (first, third) = (try #require(rows.first), try #require(rows.dropFirst(2).first))
        let size = CGSize(width: 1180, height: 820)
        let sizes = PaneSizes()
        // Down the left side of the outline: the row's surface starts a side's width in, and the outline its inset further.
        let x = sizes.side + SelectedLine.inset + 0.5
        func outlined(
            _ arrangement: Arrangement, _ app: TodayPresentation = app, path: [TodayRoute] = [], selected: String? = nil, scheme: ColorScheme
        ) async throws -> ClosedRange<CGFloat>? {
            let day = DayScreen(app: app, path: path, showsDone: false, selected: selected).testingColumnLayout()
                .environment(\.drawsGlass, false)
                .environment(\.chatScreen, ChatScreen { _, _, _, _, _, _ in AnyView(Color.white) })
                .environment(\.chatColumn, true)
                .environment(\.arrangement, arrangement)
            let picture = try Picture(try await OffscreenDrawing.png(day, size: size, scheme: scheme), width: size.width)
            // Against the row's own surface just outside it: the room between the surface's edge and the outline,
            // which holds neither a flag's stripe nor a hairline.
            return picture.run(at: x, against: x - 3, contrast: 3)
        }
        for scheme in [ColorScheme.light, .dark] {
            // With nothing selected the first row's page stands in the page column, and that row is outlined.
            let none = try #require(try await outlined(.next, scheme: scheme), "no row is outlined, \(scheme)")
            let picked = try #require(try await outlined(.next, selected: third.id, scheme: scheme), "the selected row is not outlined, \(scheme)")
            // The straight part of the outline's side is most of a row's height, and one row is outlined at a time.
            #expect(none.upperBound - none.lowerBound >= 20 && picked.upperBound - picked.lowerBound >= 20, "\(scheme)")
            #expect(picked.lowerBound > none.upperBound + sizes.row.minimumHeight, "a row stands between the first and the third, \(scheme)")
            // In the other arrangement a row opens in place and none is selected, until a row's own page is opened
            // beside the day: that row is outlined then.
            #expect(try await outlined(.day, scheme: scheme) == nil, "\(scheme)")
            let beside = try #require(try await outlined(.day, path: [first.route], scheme: scheme), "\(scheme)")
            #expect(beside.upperBound - beside.lowerBound >= 20, "\(scheme)")
        }
        // On every ground the day has, the outline stands out as far from the row's surface.
        for ground in Ground.allCases where ground != app.pane.ground {
            var grounded = app
            grounded.pane.ground = ground
            for scheme in [ColorScheme.light, .dark] {
                let line = try #require(try await outlined(.next, grounded, scheme: scheme), "no row is outlined on \(ground), \(scheme)")
                #expect(line.upperBound - line.lowerBound >= 20, "\(ground), \(scheme)")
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

        /// How bright a point is, as contrast is reckoned (WCAG): from its
        /// sRGB values, which the reckoning is written for. The device's own
        /// space has another curve, and a mid grey reads lighter in it.
        private func luminance(_ x: Int, _ y: Int) -> CGFloat {
            guard let colour = rep.colorAt(x: x, y: y)?.usingColorSpace(.sRGB) else { return 0 }
            let linear = [colour.redComponent, colour.greenComponent, colour.blueComponent].map {
                $0 <= 0.03928 ? $0 / 12.92 : pow(($0 + 0.055) / 1.055, 2.4)
            }
            return 0.2126 * linear[0] + 0.7152 * linear[1] + 0.0722 * linear[2]
        }

        /// The longest run of points down the line at `x` that stand out
        /// from the points beside them at `other` by `contrast` to one or
        /// more: a line drawn down the picture there. Nil where there is
        /// none.
        func run(at x: CGFloat, against other: CGFloat, contrast: CGFloat) -> ClosedRange<CGFloat>? {
            let (column, beside) = (Int(x * scale), Int(other * scale))
            var best: ClosedRange<Int>?
            var start: Int?
            for row in 0 ... rep.pixelsHigh {
                let stands: Bool = {
                    guard row < rep.pixelsHigh else { return false }
                    let (a, b) = (luminance(column, row), luminance(beside, row))
                    return (max(a, b) + 0.05) / (min(a, b) + 0.05) >= contrast
                }()
                if stands {
                    start = start ?? row
                } else if let from = start {
                    if best.map({ $0.count < row - from }) ?? true { best = from ... (row - 1) }
                    start = nil
                }
            }
            return best.map { CGFloat($0.lowerBound) / scale ... CGFloat($0.upperBound) / scale }
        }

        /// The first point down the line at `x`, from `from`, where a
        /// surface begins: a row lighter than the row above it by more than
        /// a ground's gradient makes it, or of another colour altogether,
        /// as the urgent card's outline is. A shadow only darkens, and the
        /// last of it above a card's fine edge by more than a gradient
        /// does, so a row that is a little darker begins nothing.
        func edge(at x: CGFloat, from: CGFloat) -> CGFloat? {
            let column = Int(x * scale)
            var above = shade(column, Int(from * scale))
            for row in Int(from * scale) + 1 ..< rep.pixelsHigh {
                let here = shade(column, row)
                if zip(here, above).contains(where: { $0 - $1 > 10.0 / 255 || $1 - $0 > 40.0 / 255 }) { return CGFloat(row) / scale }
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
        let selectable = PageColumn.entries(of: app.pane).map(\.id)
        let door = try #require(app.pane.composer.chat)
        let suite = "ArrangementTests-\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }

        let seen = Seen()
        let (window, hosting) = window(app, seen: seen, defaults: defaults, size: CGSize(width: 820, height: 1180))
        defer { window.contentView = nil }
        try await settle(hosting) { seen.state?.selects == selectable && seen.pane?.chat != nil }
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

        // Three columns: the conversation that is open stays as it is, now over Today.
        hosting.setFrameSize(CGSize(width: 1180, height: 820))
        window.setContentSize(hosting.frame.size)
        try await settle(hosting) { state.selects == selectable }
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

    // MARK: Where each thing starts, beside the page column

    /// The page of a task holds what its opened row holds: the reply with
    /// its field and its Send, the brief, "Waiting on…", that the owner
    /// went to its place, its steps, its lines and Done. What differs is
    /// said in another place and never dropped: why it matters is the
    /// page's own line under its title, and who asked is under the quoted
    /// ask where the row's reason said it. A page alone adds a step.
    @Test func theTasksPageHoldsEverythingItsOpenedRowHolds() throws {
        var rows = 0
        var scenes = TodayFixtures.replyStates.map { GalleryTests.startDay("11:30", $0.edit) }
        scenes.append(GalleryTests.startDay())
        for app in scenes {
            for entry in app.pane.next.rows {
                guard case let .task(onRow) = entry.row.body else { continue }
                let route = try #require(entry.row.page)
                #expect(route == .task(onRow.id))
                guard case let .task(page) = app.page(route) else {
                    Issue.record("\(entry.row.id) has no task's page")
                    continue
                }
                var row = onRow
                var card = page.card
                // Said on the page by its line, and under the ask where the row's own reason said who asked.
                if let why = row.why { #expect(page.line == why) }
                row.why = nil
                card.why = nil
                if row.reply?.ask.line == nil { card.reply?.ask.line = nil }
                card.addStep = nil
                #expect(row == card, "\(entry.row.id)")
                rows += 1
            }
        }
        #expect(rows >= 30)
        // Each state of a reply is the same card in the row and on the page: its field, where it goes, its Send
        // or Stop, why a send was taken back, and what a reply that may have gone offers.
        for scene in TodayFixtures.replyStates {
            let app = GalleryTests.startDay("11:30", scene.edit)
            let row = try #require(app.pane.next.rows.first { $0.row.id == "task:" + scene.task })
            guard case let .task(onRow) = row.row.body, case let .task(page) = app.page(.task(scene.task)) else {
                Issue.record("\(scene.name) is no task of Next")
                continue
            }
            var inRow = try #require(onRow.reply)
            var onPage = try #require(page.card.reply)
            inRow.ask.line = nil
            onPage.ask.line = nil
            #expect(inRow == onPage, "\(scene.name)")
        }
    }

    /// A session's row has no page: it is no row a tap selects, it opens
    /// in place in its own column, and the page column holds the page of
    /// the first row of Next that has one, whatever stands before it.
    @Test func aSessionsRowHasNoPageAndOpensInPlace() throws {
        let app = GalleryTests.startDay()
        let entries = PageColumn.entries(of: app.pane.next)
        let sessions = app.pane.next.rows.filter { if case .session = $0.row.body { true } else { false } }
        let tasks = app.pane.next.rows.filter { if case .task = $0.row.body { true } else { false } }
        #expect(sessions.count == 2 && !tasks.isEmpty && entries.count == app.pane.next.rows.count - sessions.count)
        for session in sessions {
            #expect(session.row.page == nil && !entries.contains { $0.id == "row:" + session.row.id })
        }
        // A session leads Next: the page column skips it for the first row with a page, which is drawn as selected.
        let led = PageColumn.entries(of: NextPresentation(rows: sessions + tasks))
        let column = PageColumn.of(path: [], selected: nil, entries: led)
        #expect(column == PageColumn(route: .task(String(tasks[0].row.id.dropFirst("task:".count))), row: "row:" + tasks[0].row.id))
        // What was selected names a session's row, which nothing selects: it counts as none.
        #expect(PageColumn.of(path: [], selected: "row:" + sessions[0].row.id, entries: led) == column)
        // Next holds sessions alone: the list of projects.
        #expect(PageColumn.of(path: [], selected: nil, entries: PageColumn.entries(of: NextPresentation(rows: sessions))) == PageColumn())
        // Beside the page column a tap on a session's row opens it in place, and selects nothing.
        let state = PaneViewState(showsDone: false, folded: [])
        state.selecting(entries.map(\.id))
        let row = "row:" + sessions[0].row.id
        state.toggle(row)
        #expect(state.isOpen(row) && state.inPlace == [row] && state.selected == nil && state.picked == 0)
        // Its own button opens its place and is taken in no row.
        #expect(sessions.allSatisfy { $0.row.step?.kind == .open && $0.row.part(of: $0.row.step!) == nil })
        state.toggle(row)
        #expect(state.opened.isEmpty)
    }

    /// A row's first step, from its menu, beside the page column: Answer
    /// and Start a session select the row and ask its page for where the
    /// step is taken; Open is taken outside the app and asks for nothing.
    /// In one column the same entry opens the row in place.
    @Test func aStepTakenInARowSelectsItAndAsksItsPageForWhereItIsTaken() throws {
        let app = GalleryTests.startDay()
        func row(_ task: String) throws -> Row { try #require(app.pane.next.rows.first { $0.row.id == "task:" + task }).row }
        let (pilot, export, contract) = (try row("s-pilot"), try row("s-export"), try row("s-contract"))
        let (answer, session, open) = (try #require(pilot.step), try #require(export.step), try #require(contract.step))
        #expect(answer.kind == .answer && pilot.part(of: answer) == .reply("s-pilot"))
        #expect(session.kind == .session && export.part(of: session) == .brief("s-export"))
        #expect(open.kind == .open && contract.part(of: open) == nil)
        #expect(StartPart.reply("a").anchor != StartPart.brief("a").anchor && StartPart.reply("a").anchor != StartPart.reply("b").anchor)

        let rows = PageColumn.entries(of: app.pane.next).map(\.id)
        let state = PaneViewState(showsDone: false, folded: [])
        state.selecting(rows)
        state.path = [.openTasks]
        state.take(.reply("s-pilot"), in: "row:task:s-pilot")
        #expect(state.selected == "row:task:s-pilot" && state.sought == .reply("s-pilot") && state.opened.isEmpty)
        #expect(state.path.isEmpty && state.picked == 1)
        // Its page brings the field into view and the request is spent; pressed again, it is asked again.
        state.sought = nil
        state.take(.reply("s-pilot"), in: "row:task:s-pilot")
        #expect(state.sought == .reply("s-pilot") && state.picked == 2)
        // A tap on another row's words selects it and asks for nothing of the row before.
        state.toggle("row:task:s-export")
        #expect(state.selected == "row:task:s-export" && state.sought == nil)
        state.take(.brief("s-export"), in: "row:task:s-export")
        #expect(state.sought == .brief("s-export"))
        // In one column the step opens its row in place, and nothing is asked of a page.
        state.selecting([])
        state.take(.reply("s-pilot"), in: "row:task:s-pilot")
        #expect(state.isOpen("row:task:s-pilot") && state.selected == "row:task:s-export" && state.picked == 4)
        let phone = PaneViewState(showsDone: false, folded: [])
        phone.take(.reply("s-pilot"), in: "row:task:s-pilot")
        #expect(phone.opened == ["row:task:s-pilot"] && phone.sought == nil && phone.selected == nil)
    }

    /// The joined day beside the page column, on a morning of the core's
    /// own day: nothing of what came in is read, and the plan is not
    /// saved. A row of updates stands over Next and selects nothing: it
    /// opens in place. "Plan the day" leads Next and is the first row a
    /// tap selects, so the plan stands in the column while nothing is
    /// selected. And a row's first step, which is no button of the closed
    /// row, is the first entry of its menu: taken there, it selects the
    /// row and asks its page for where the step is taken.
    @Test func besideThePageColumnThePlanLeadsWhatATapSelectsAndARowOfUpdatesSelectsNothing() throws {
        let pane = TodayFixtures.present(TodayFixtures.state(at: "08:20") { TodayFixtures.starts(&$0) }, at: "08:20").pane
        let updates = try #require(pane.updates?.items.map(\.id))
        #expect(!updates.isEmpty && updates.allSatisfy { $0.hasPrefix("update:") } && pane.next.plan?.id == "plan")
        // The rows of the things to work on: the plan's first, then Next's own. No row of updates is one.
        #expect(pane.nextRows.first?.id == "plan" && Array(pane.nextRows.dropFirst().prefix(pane.next.rows.count).map(\.id)) == pane.next.rows.map(\.id))
        let entries = PageColumn.entries(of: pane)
        #expect(entries.first == PageColumn.Entry(id: "row:plan", route: .plan) && !entries.contains { $0.id.hasPrefix("update") })
        #expect(PageColumn.of(path: [], selected: nil, entries: entries) == PageColumn(route: .plan, row: "row:plan"))
        // A tap on a row of updates opens it in place and selects nothing: the plan keeps the column.
        let state = PaneViewState(showsDone: false, folded: [])
        state.selecting(entries.map(\.id))
        state.toggle(updates[0])
        #expect(state.isOpen(updates[0]) && state.selected == nil && state.picked == 0)
        #expect(PageColumn.of(path: state.path, selected: state.selected, entries: entries).route == .plan)
        // A tap on a task's row selects it, and the row of updates stays open where it is.
        let task = try #require(entries.dropFirst().first)
        state.toggle(task.id)
        #expect(state.selected == task.id && !state.isOpen(task.id) && state.isOpen(updates[0]) && state.picked == 1)
        #expect(PageColumn.of(path: state.path, selected: state.selected, entries: entries) == PageColumn(route: task.route, row: task.id))
        // A step that is taken in its row: the menu's first entry, in the step's words, with nothing of its own
        // to send or to open. A view opens the row for it, which beside the page column selects it.
        let stepped = try #require(pane.next.rows.map(\.row).first { row in row.step.map { row.part(of: $0) != nil } ?? false })
        let step = try #require(stepped.step)
        let part = try #require(stepped.part(of: step))
        #expect(stepped.stepEntry == stepped.menu.first && stepped.stepEntry?.spoken == step.label && stepped.stepEntry?.url == nil)
        state.take(part, in: "row:" + stepped.id)
        #expect(state.selected == "row:" + stepped.id && state.sought == part && state.isOpen(updates[0]))
        #expect(PageColumn.of(path: state.path, selected: state.selected, entries: entries).row == "row:" + stepped.id)
    }

    /// The row the owner came back to stands opened: beside the page
    /// column that is its page, so the row is selected, once for each time
    /// they went, and what was opened over it gives way.
    @Test func theRowTheOwnerCameBackToIsSelectedBesideThePageColumn() {
        let state = PaneViewState(showsDone: false, folded: [])
        state.selecting(Self.entries.map(\.id))
        state.toggle("row:task:a")
        state.path = [.openTasks]
        let went = Date(timeIntervalSince1970: 1_800_000_000)
        #expect(state.cameBack(to: "row:task:b", mark: went))
        #expect(state.selected == "row:task:b" && state.path.isEmpty && state.opened.isEmpty)
        // Nothing was tapped: a conversation over the page column stays as it is.
        #expect(state.picked == 1)
        // The day is drawn again with the same mark: another row selected since stays selected.
        state.toggle("row:task:c")
        #expect(!state.cameBack(to: "row:task:b", mark: went) && state.selected == "row:task:c")
        // Gone to again, it is selected again.
        #expect(state.cameBack(to: "row:task:b", mark: went.addingTimeInterval(600)) && state.selected == "row:task:b")
        // A row the mark came for before the window said which rows a tap selects: open in place, it is the one
        // selected when it does.
        let early = PaneViewState(showsDone: false, folded: [])
        #expect(early.cameBack(to: "row:task:c", mark: went) && early.opened == ["row:task:c"])
        early.selecting(Self.entries.map(\.id))
        #expect(early.selected == "row:task:c" && !early.isOpen("row:task:c"))
    }

    /// What is done today is Today's own line: under Today's head in one
    /// column and beside a page, and in Today's own column where it has
    /// one. Nothing has to say where it stands: the first column is the
    /// day's order without Today and ends with Next, the way back into the
    /// saved plan is on Today's head wherever Today stands, and the two
    /// columns hold every place of the day once. "Reading the calendar…"
    /// follows what is done wherever Today stands.
    @Test func whatIsDoneIsTodaysOwnLineWhereverTodayStands() throws {
        func ids(_ pane: PanePresentation, _ sections: [PaneSection]) -> [String] {
            PanePlace.places(of: pane, in: sections, open: [], showsDone: false).map(\.id)
        }
        let pane = GalleryTests.startDay().pane
        let day = ids(pane, PaneSection.allCases)
        let earlier = try #require(day.firstIndex(of: "earlier"))
        #expect(day.filter { $0 == "earlier" }.count == 1 && day[earlier - 1] == "today:head")
        let first = ids(pane, PaneSection.besideToday)
        let today = ids(pane, [.today])
        #expect(!first.contains("earlier") && Array(today.prefix(2)) == ["today:head", "earlier"] && today.filter { $0 == "earlier" }.count == 1)
        // The first column ends with the last place of Next, and the saved plan is no place of either: the way
        // back into it is the door on the head of Today's column.
        #expect(first.last == ids(pane, [.next]).last && !day.contains("row:plan") && pane.today.door?.opens == .plan)
        guard case let .head(head)? = PanePlace.places(of: pane, in: [.today], open: [], showsDone: false).first?.kind else {
            return #expect(Bool(false), "Today's column begins with its head")
        }
        #expect(head == PartHead("Today", door: pane.today.door))
        // The two columns are the day's places, each once and in the day's own order.
        #expect(first + today == day && Set(day).count == day.count)
        // The head of Today's column is the part's own, and what is done follows it, opened or closed.
        for shown in [false, true] {
            let places = PanePlace.places(of: pane, in: [.today], open: [], showsDone: shown)
            #expect(places.first?.isHead == true && places.dropFirst().first?.id == "earlier" && places.dropFirst().first?.joined == false)
        }
        // With something unread from before the first look: Updates stays in the first column, under its head,
        // and what is done is Today's, in Today's column.
        let waking = GalleryTests.startDay("08:00").pane
        let beside = ids(waking, PaneSection.besideToday)
        // Under what stands above the named parts (a meeting that is on, at 08:00) and over Next.
        let updates = try #require(beside.firstIndex(of: "updates:head"))
        #expect(
            beside.prefix(updates).allSatisfy { $0.hasPrefix("meeting:") || $0.hasPrefix("row:") } && ids(waking, PaneSection.allCases).contains("updates:head")
        )
        #expect(beside.filter { $0.hasPrefix("update:") }.count == waking.updates?.rows.count && !beside.contains("earlier"))
        #expect(try #require(beside.firstIndex(of: "next:head")) == updates + 1 + (waking.updates?.rows.count ?? 0))
        #expect(Array(ids(waking, [.today]).prefix(2)) == ["today:head", "earlier"] && !ids(waking, [.today]).contains { $0.hasPrefix("update") })
        // While the calendar is read Today says so under what is done, in its own column and in the day's.
        let reading = GalleryTests.startDay { state in
            TodayFixtures.starts(&state)
            state.windows.meetings = []
            state.windows.readAt = nil
        }.pane
        let note = "note:calendar"
        #expect(Array(reading.today.items.map(\.id).prefix(2)) == ["earlier", note])
        #expect(Array(ids(reading, [.today]).prefix(3)) == ["today:head", "earlier", note])
        let whole = ids(reading, PaneSection.allCases)
        #expect(whole.firstIndex(of: "today:head") == whole.count - reading.today.items.count - 1, "Today is the day's last part")
        // A day with nothing done yet: Today begins with what it says of the calendar.
        var none = reading
        none.today.items.removeAll { $0.id == "earlier" }
        #expect(Array(ids(none, [.today]).prefix(2)) == ["today:head", note])
        // A Today that holds nothing is its head alone while the plan is saved, since the door is the way back
        // into the plan; with no door either its column draws nothing.
        none.today.items = []
        #expect(ids(none, [.today]) == (none.today.door == nil ? [] : ["today:head"]))
        none.today.door = nil
        #expect(ids(none, [.today]).isEmpty && !ids(none, PaneSection.allCases).contains("today:head"))
    }

    // MARK: The screen, with where each thing starts

    /// The day's screen in a window, in the arrangement that leads with
    /// Next. Nothing it is asked to open leaves the test.
    private func startWindow(_ app: TodayPresentation, seen: Seen, size: CGSize) -> (NSWindow, NSView) {
        let day = DayScreen(app: app, send: { seen.sent.append($0) }) { Probe(seen: seen) }.testingColumnLayout()
            .environment(\.chatColumn, true)
            .environment(\.arrangement, .next)
            .environment(\.openURL, OpenURLAction { _ in .handled })
        _ = NSApplication.shared
        let hosting = NSHostingView(rootView: day)
        hosting.frame = CGRect(origin: .zero, size: size)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = hosting
        return (window, hosting)
    }

    /// Every scroll view under a view, each with where it stands in it.
    private func scrollViews(in view: NSView, of root: NSView) -> [(frame: CGRect, view: NSScrollView)] {
        var out: [(CGRect, NSScrollView)] = []
        if let scroll = view as? NSScrollView { out.append((scroll.convert(scroll.bounds, to: root), scroll)) }
        for child in view.subviews { out += scrollViews(in: child, of: root) }
        return out
    }

    /// How far the scroll view of the column at `x` is scrolled.
    private func scrolled(_ hosting: NSView, at x: CGFloat) -> CGFloat? {
        scrollViews(in: hosting, of: hosting).first { $0.frame.minX <= x && x <= $0.frame.maxX }.map { $0.view.contentView.bounds.origin.y }
    }

    /// Answer, chosen from the menu of a row beside the page column, in a
    /// window too low for the page: the row is selected and its page stands scrolled
    /// to where the reply is written, with the request spent. A tap on the
    /// row's words shows the same page from its top.
    @Test func answerBringsTheRepliesFieldIntoViewOnItsPage() async throws {
        let writing = try #require(TodayFixtures.replyStates.first { $0.name == "reply-writing" })
        let app = GalleryTests.startDay("11:30", writing.edit)
        let rows = PageColumn.entries(of: app.pane.next)
        let size = CGSize(width: 1180, height: 560)
        let sizes = PaneSizes()
        let widths = NextColumns.fit(width: size.width, height: size.height, sizes: sizes).widths(in: size.width, sizes: sizes)
        let page = widths.first + widths.page / 2

        let seen = Seen()
        let (window, hosting) = startWindow(app, seen: seen, size: size)
        defer { window.contentView = nil }
        try await settle(hosting) { seen.state?.selects == rows.map(\.id) }
        let state = try #require(seen.state)
        // The first row's page, from its top.
        try await settle(hosting) { seen.selected.last == rows[0].id && scrolled(hosting, at: page) != nil }
        let top = try #require(scrolled(hosting, at: page))

        // A tap on the row's words: its page from the top, as every page arrives.
        state.toggle("row:task:s-pilot")
        try await settle(hosting) { seen.selected.last == "row:task:s-pilot" && seen.opened.last == .task("s-pilot") }
        try await Task.sleep(for: .milliseconds(300))
        hosting.layoutSubtreeIfNeeded()
        #expect(scrolled(hosting, at: page) == top && state.sought == nil)

        // Answer on the same row, its page standing there already: the page moves to the field.
        // The move is a panel's in the app; a window nobody sees draws no move, so this one asks for less motion,
        // where the page is at the field at once.
        state.reduced = true
        let day = try #require(scrolled(hosting, at: widths.first / 2))
        state.take(.reply("s-pilot"), in: "row:task:s-pilot")
        try await settle(hosting) { state.sought == nil && (scrolled(hosting, at: page) ?? top) > top + 100 }

        // Answer on a row whose page is not the one standing there: the page arrives at the field.
        state.toggle(rows[0].id)
        try await settle(hosting) { seen.selected.last == rows[0].id && scrolled(hosting, at: page) == top }
        state.take(.reply("s-pilot"), in: "row:task:s-pilot")
        try await settle(hosting) { seen.selected.last == "row:task:s-pilot" && state.sought == nil && (scrolled(hosting, at: page) ?? top) > top + 100 }
        // The day's own column did not move for it.
        #expect(scrolled(hosting, at: widths.first / 2) == day)
    }
}
#endif
