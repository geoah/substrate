#if os(macOS)
import AppKit
import Foundation
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateUI
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// A send follows the owner inside the app. What the screen keeps for it:
/// which replies a card on the screen is showing, which notices the owner
/// has had, and from them the lines it draws at the bottom of the window.
/// A reply that counted on after its card left the screen had no Stop in
/// view, and went out with nothing said. The send itself is the core's,
/// tested there; here it is when its line is drawn, and that a card on the
/// screen is told from one that is not.
@MainActor
@Suite struct SendLineTests {
    private static let pilot = "s-pilot"
    private static let checklist = "s-checklist"

    /// The pilot reply's line in each state, and a second reply's.
    private func line(_ state: SendLine.State, of task: String = pilot, notice: String? = nil) -> SendLine {
        let began = Date(timeIntervalSince1970: 1_800_000_000)
        return SendLine(
            id: task, title: "A task", state: state, goes: task == Self.pilot ? "To Lena, direct message" : "In the thread in #launch",
            said: "Your reply",
            countdown: state == .counting
                ? ReplyCard.Countdown(
                    began: began, ends: began.addingTimeInterval(10), line: "Sending in 10 seconds",
                    stop: ButtonPresentation("Stop", role: .quiet, command: .start(.stop(task: task)))) : nil,
            sending: state == .sending ? "Sending\u{2026}" : nil, notice: notice,
            open: state == .notSent ? ButtonPresentation("Open the reply", role: .secondary, opens: .task(task)) : nil,
            close: state == .notSent ? ButtonPresentation("Close", role: .quiet) : nil)
    }

    // MARK: What the screen keeps

    @Test func aSendHasItsLineWheneverNoCardOnTheScreenShowsItAndNeverBesideOne() {
        let state = PaneViewState(showsDone: false)
        let counting = line(.counting)
        let sending = line(.sending, of: Self.checklist)
        // Nothing on the screen shows either: both have their line, in the order given.
        #expect(state.lines(of: [counting, sending]) == [counting, sending])
        // The pilot reply's card comes on the screen: its countdown is there, so its line is not. One Stop.
        let row = UUID()
        state.shows(send: Self.pilot, on: row, true)
        #expect(state.showsSend(of: Self.pilot) && state.lines(of: [counting, sending]) == [sending])
        // Its page shows it too, beside the day: the row's card scrolled away leaves the page's, and still no line.
        let page = UUID()
        state.shows(send: Self.pilot, on: page, true)
        state.shows(send: Self.pilot, on: row, false)
        #expect(state.lines(of: [counting, sending]) == [sending])
        // The last card that showed it left the screen (another row was tapped, a page was opened): the line is there.
        state.shows(send: Self.pilot, on: page, false)
        #expect(!state.showsSend(of: Self.pilot) && state.lines(of: [counting, sending]) == [counting, sending])
        // Said twice by one card, or taken away twice, it is one card still.
        state.shows(send: Self.pilot, on: row, true)
        state.shows(send: Self.pilot, on: row, true)
        state.shows(send: Self.pilot, on: row, false)
        #expect(!state.showsSend(of: Self.pilot))
        state.shows(send: Self.pilot, on: row, false)
        #expect(state.lines(of: [counting]) == [counting])
        // Past zero it is the same: "Sending…" is on the card, or on the line.
        state.shows(send: Self.checklist, on: row, true)
        #expect(state.lines(of: [counting, sending]) == [counting])
    }

    /// A reply the screen was asked to bring into view has no line: its
    /// card is what is about to be seen. A line still drawn for that
    /// moment took room from the page as it scrolled to the reply, which
    /// then came to rest higher than it should (seen in the pictures of a
    /// reply over a keyboard, which no longer matched the ones before).
    /// The page clears the asking as it starts to scroll, before any card
    /// has said where it stands, so the screen keeps it until a card of
    /// the reply is found in view.
    @Test func aReplyThatWasAskedForHasNoLineUntilItsCardIsFoundInView() async throws {
        let state = PaneViewState(showsDone: false)
        let counting = line(.counting)
        let sending = line(.sending, of: Self.checklist)
        state.seek(.reply(Self.pilot))
        #expect(state.sought == .reply(Self.pilot))
        #expect(state.lines(of: [counting, sending]) == [sending] && state.lines(of: [counting, sending], covering: true) == [sending])
        // The page starts to scroll and clears the asking; a card that is out of view until the scroll lands says so.
        state.sought = nil
        let card = UUID()
        state.shows(send: Self.pilot, on: card, true, seen: false)
        state.shows(send: Self.pilot, on: card, false)
        #expect(state.lines(of: [counting, sending]) == [sending], "no line while the reply is brought")
        // Found in view: its card shows the send from here, and the line is the card's to give back.
        state.shows(send: Self.pilot, on: card, true, seen: true)
        #expect(state.lines(of: [counting, sending]) == [sending])
        state.shows(send: Self.pilot, on: card, false)
        #expect(state.lines(of: [counting, sending]) == [counting, sending])
        // A brief that is asked for is no reply's.
        state.seek(.brief(Self.pilot))
        #expect(state.lines(of: [counting, sending]) == [counting, sending])
        // Asked for and never found in view (its page has no such reply): the send has its line again after a moment.
        let lost = PaneViewState(showsDone: false)
        lost.seek(.reply(Self.pilot))
        #expect(lost.lines(of: [counting]).isEmpty)
        try await Task.sleep(for: PaneViewState.bringTime + .milliseconds(400))
        #expect(lost.lines(of: [counting]) == [counting])
    }

    /// A line that has stood on the screen for a moment is what the owner
    /// sees: a card that appears then leaves it there until the card is
    /// found in view. A line that is only now being drawn is not.
    @Test func aLineHasStoodOnceItHasBeenOnTheScreenForAMoment() async throws {
        let state = PaneViewState(showsDone: false)
        #expect(!state.lineStood(for: Self.pilot))
        state.stands(line: Self.pilot, true)
        #expect(state.lineStands(of: Self.pilot) && !state.lineStood(for: Self.pilot), "drawn this moment, with the card")
        try await Task.sleep(for: .milliseconds(Int(PaneViewState.moment * 1000) + 150))
        #expect(state.lineStood(for: Self.pilot) && !state.lineStood(for: Self.checklist))
        // Drawn in a second place too (a page that covers the day has it at its own bottom) and gone from the first.
        state.stands(line: Self.pilot, true)
        state.stands(line: Self.pilot, false)
        #expect(state.lineStood(for: Self.pilot))
        state.stands(line: Self.pilot, false)
        #expect(!state.lineStood(for: Self.pilot) && !state.lineStands(of: Self.pilot))
    }

    // MARK: A card counts only while its place is on the screen

    /// Found on a simulator on 3 December. On an iPad on its side a reply
    /// was sent from its task's page in the page column, and a second
    /// later another row of Next was tapped: the page column showed the
    /// other task, no line stood anywhere, and the reply went out at zero
    /// with no Stop on the screen. The line waited for the card's view to
    /// say that it was gone, which a view replaced in its column says
    /// only once it has finished leaving, and on that system never.
    ///
    /// So a card counts only while its place is on the screen, which the
    /// screen knows from what it keeps the moment a tap changes it. With
    /// a send counting, the line shows in every state where the task's
    /// own card is not what the screen shows, and hides only while it is:
    /// here with the card's view saying nothing at all after the tap.
    @Test func aSendsLineHidesOnlyWhileItsOwnCardIsWhatTheScreenShows() throws {
        let entries = PageColumn.entries(of: GalleryTests.startDay().pane.next)
        // A task that is no row of Next: its page is opened by a link, a line or a chip.
        let task = Self.checklist
        let own = TodayRoute.task(task)
        let counting = line(.counting, of: task)
        #expect(entries.count >= 2 && !entries.contains { $0.route == own })

        /// Where the day leads with Next and the window has the page column, in three columns and in two: the
        /// task's page stands in that column and its card said it shows the send; then `change`, and nothing
        /// more from the card.
        func beside(with rows: [PageColumn.Entry]? = nil, _ change: (PaneViewState, UUID) -> Void) -> [SendLine] {
            let rows = rows ?? entries
            let state = PaneViewState(showsDone: false)
            state.selecting(rows.map(\.id))
            state.path = [own]
            let card = UUID()
            state.shows(send: task, on: card, in: .page(own), true, seen: true)
            #expect(state.lines(of: [counting], on: .of(.next, one: false, path: state.path, selected: state.selected, entries: rows)).isEmpty)
            change(state, card)
            return state.lines(of: [counting], on: .of(.next, one: false, path: state.path, selected: state.selected, entries: rows))
        }
        #expect(beside { _, _ in }.isEmpty, "its own page is what the page column shows")
        #expect(beside { state, _ in state.select(entries[0].id) } == [counting], "another row of Next is selected")
        #expect(beside { state, _ in state.select(entries[1].id) } == [counting], "any other row")
        #expect(beside { state, _ in state.path.append(.projects) } == [counting], "the projects are opened")
        #expect(beside { state, _ in state.path.append(.meeting("tomas")) } == [counting], "a meeting's page")
        #expect(beside { state, _ in state.path.append(.openTasks) } == [counting], "a line's page")
        #expect(beside { state, _ in state.path = [.task(Self.pilot)] } == [counting], "another task's page")
        #expect(beside { state, _ in state.path.removeAll() } == [counting], "the way back: the first row's page")
        #expect(beside(with: []) { state, _ in state.path.removeAll() } == [counting], "nothing in that column but the projects")
        // A conversation over the page column covers the card, which says so at once (`covered`); and the screen
        // draws no page there, whatever the card says.
        #expect(beside { state, card in state.shows(send: task, on: card, in: .page(own), false) } == [counting])
        let talking = PaneViewState(showsDone: false)
        talking.path = [own]
        talking.shows(send: task, on: UUID(), in: .page(own), true, seen: true)
        var under = ScreenPlaces.of(.next, one: false, path: talking.path, selected: nil, entries: entries)
        #expect(talking.lines(of: [counting], on: under).isEmpty)
        under.pages = []
        #expect(talking.lines(of: [counting], on: under) == [counting], "a conversation's card stands over the page column")
        // The reply of a row of Next, on its page as the selected row's: another row is selected.
        let selected = PaneViewState(showsDone: false)
        let pilot = line(.counting)
        let pilotRow = try #require(entries.first { $0.route == .task(Self.pilot) })
        let otherRow = try #require(entries.first { $0.route != .task(Self.pilot) })
        selected.selecting(entries.map(\.id))
        selected.select(pilotRow.id)
        selected.shows(send: Self.pilot, on: UUID(), in: .page(.task(Self.pilot)), true, seen: true)
        func shown() -> [SendLine] {
            selected.lines(of: [pilot], on: .of(.next, one: false, path: selected.path, selected: selected.selected, entries: entries))
        }
        #expect(shown().isEmpty, "the selected row's page shows its reply")
        selected.select(otherRow.id)
        #expect(shown() == [pilot], "another row is selected")
        selected.select(pilotRow.id)
        #expect(shown().isEmpty, "selected again, with its card still saying so")
        selected.path.append(.projects)
        #expect(shown() == [pilot], "the projects are opened over it")
        selected.path.removeAll()
        #expect(shown().isEmpty)
        // Selected again, its page is back: the card that left says nothing, and a card that is there says so.
        #expect(
            beside { state, card in
                state.select(entries[0].id)
                state.keep(on: .of(.next, one: false, path: state.path, selected: state.selected, entries: entries))
                state.path = [own]
            } == [counting], "a card that left is forgotten: the page that is back has not spoken yet")
        #expect(
            beside { state, _ in
                state.select(entries[0].id)
                state.path = [own]
                state.shows(send: task, on: UUID(), in: .page(own), true, seen: true)
            }.isEmpty)

        /// One column for the day and a page, in either arrangement: the task's page covers the day.
        func over(_ arrangement: Arrangement, _ change: (PaneViewState) -> Void) -> [SendLine] {
            let state = PaneViewState(showsDone: false)
            state.path = [own]
            state.shows(send: task, on: UUID(), in: .page(own), true, seen: true)
            #expect(state.lines(of: [counting], on: .of(arrangement, one: true, path: state.path, selected: nil, entries: entries)).isEmpty)
            change(state)
            return state.lines(of: [counting], on: .of(arrangement, one: true, path: state.path, selected: nil, entries: entries))
        }
        for arrangement in [Arrangement.next, .day] {
            #expect(over(arrangement) { _ in }.isEmpty)
            #expect(over(arrangement) { $0.path.removeAll() } == [counting], "back to the day")
            #expect(over(arrangement) { $0.path.append(.openTasks) } == [counting], "a page opened from its page")
            #expect(over(arrangement) { $0.path = [.projects] } == [counting])
            #expect(over(arrangement) { $0.path = [.task(Self.pilot)] } == [counting])
        }

        // A phone, and a row of Next opened in place: its card stands in the row.
        let row = "row:task:" + Self.pilot
        let state = PaneViewState(showsDone: false)
        state.opened = [row]
        state.shows(send: Self.pilot, on: UUID(), in: .row(row), true, seen: true)
        func phone() -> [SendLine] { state.lines(of: [pilot], on: .of(.next, one: true, path: state.path, selected: state.selected, entries: entries)) }
        #expect(phone().isEmpty, "the row is open, and its card in view")
        // A page is pushed over the day.
        state.path = [.openTasks]
        #expect(phone() == [pilot])
        // Back: the day is as it was, with its row open.
        state.path = []
        #expect(phone().isEmpty)
        // The row is closed.
        state.toggle(row)
        #expect(phone() == [pilot])
        // Opened again, the card that was there is another's view: it is forgotten once its place has gone.
        state.keep(on: .of(.next, one: true, path: [], selected: nil, entries: entries))
        state.toggle(row)
        #expect(phone() == [pilot] && !state.showsSend(of: Self.pilot))
        // A card the day draws in full (what cannot wait) stands in the day, and is covered with it.
        let full = PaneViewState(showsDone: false)
        full.shows(send: Self.pilot, on: UUID(), in: .day, true, seen: true)
        #expect(full.lines(of: [pilot], on: ScreenPlaces(day: true)).isEmpty)
        #expect(full.lines(of: [pilot], on: ScreenPlaces(day: false, pages: [.plan])) == [pilot])
        // A card that names no place counts for as long as it says so, as before.
        let unplaced = PaneViewState(showsDone: false)
        unplaced.shows(send: Self.pilot, on: UUID(), true, seen: true)
        #expect(unplaced.lines(of: [pilot], on: ScreenPlaces(day: false)).isEmpty)
    }

    /// A row behind the line that says Next holds more is on the screen
    /// only while that line is open. A reply counted on such a row's card,
    /// the line was closed, and the row stayed marked open: its card still
    /// counted as on the screen, so the send had no line, and no Stop
    /// anywhere, until the card's view said it had gone. The screen says
    /// it in the drawing that closes the line, and the row is closed with
    /// the line, so it is a closed line where it is drawn next.
    @Test func aRowBehindTheLineThatSaysNextHoldsMoreIsOnTheScreenOnlyWhileThatLineIsOpen() {
        let task = Self.checklist
        let row = "row:task:" + task
        let counting = line(.counting, of: task)
        let state = PaneViewState(showsDone: false)
        func lines() -> [SendLine] {
            state.lines(of: [counting], on: .of(.next, one: true, path: state.path, selected: state.selected, entries: [], behind: [row]))
        }
        // The line is opened, a row behind it is opened in place, and the reply on its card counts: one Stop, the card's.
        state.toggle(PanePlace.moreID, holding: [row])
        state.toggle(row)
        state.shows(send: task, on: UUID(), in: .row(row), true, seen: true)
        #expect(state.isOpen(PanePlace.moreID) && state.isOpen(row) && lines().isEmpty)
        // The line is closed, as its tap closes it. With no word from the card's view the send has its line.
        state.toggle(PanePlace.moreID, holding: [row])
        #expect(!state.isOpen(PanePlace.moreID))
        #expect(lines() == [counting], "nothing behind a closed line is on the screen")
        // The row was closed with its line: opened again the line shows it closed, and it does not arrive
        // opened where it later is one of Next's seven.
        #expect(!state.isOpen(row) && !state.inPlace.contains(row))
        state.toggle(PanePlace.moreID, holding: [row])
        #expect(state.isOpen(PanePlace.moreID) && !state.isOpen(row))

        // The screen's places say it by themselves too. A row that stood open among Next's seven with its reply
        // counting goes behind the line, which is closed (another thing took its row): nothing of it is drawn.
        let moved = PaneViewState(showsDone: false)
        moved.toggle(row)
        moved.shows(send: task, on: UUID(), in: .row(row), true, seen: true)
        let among = ScreenPlaces.of(.next, one: true, path: [], selected: nil, entries: [])
        let behind = ScreenPlaces.of(.next, one: true, path: [], selected: nil, entries: [], behind: [row])
        #expect(moved.lines(of: [counting], on: among).isEmpty, "one of the seven, opened in place: its card shows the send")
        #expect(moved.lines(of: [counting], on: behind) == [counting], "behind the closed line it is not drawn")
        #expect(among.holds(.row(row), open: moved.inPlace) && !behind.holds(.row(row), open: moved.inPlace))
        // The screen forgets a card whose place is gone, as for every place: one that comes later is another.
        moved.keep(on: behind)
        #expect(!moved.showsSend(of: task, on: nil))
        // Any other row's card is as it was: only what is behind the line waits on the line.
        #expect(behind.holds(.row("row:task:" + Self.pilot), open: ["row:task:" + Self.pilot]))
        #expect(behind.holds(.row(row), open: [row, PanePlace.moreID]) && !behind.holds(.row(row), open: [PanePlace.moreID]))
    }

    /// The same on a screen that is drawn, with the real card saying
    /// where it stands: the reply's page in the page column in three
    /// columns and in two, and on a phone a row opened in place and a
    /// page over the day. The moment the screen's own state changes,
    /// before anything is drawn again and before any view has said
    /// anything, the send has its line; and then the line is drawn.
    @Test func theMomentASendsCardLeavesTheScreenTheSendHasItsLine() async throws {
        let task = Self.checklist
        let own = TodayRoute.task(task)
        let app = GalleryTests.startDay("11:30") { state in
            TodayFixtures.starts(&state)
            let thread = ReplyTarget(
                provider: ReplyPlaces.providers[0], channel: "C0LAUNCH", thread: TodayFixtures.slackTS("16:02", day: -1),
                words: "In the thread in #launch")
            var draft = ReplyDraft()
            draft.phase = .counting(
                ReplyDraft.Sending(receipt: "0193a1b2-0000-7000-8000-000000000a02", target: thread, text: "Ines owns it.", since: TodayFixtures.at("11:30")))
            state.starts.replies[task] = draft
        }
        let entries = PageColumn.entries(of: app.pane.next)
        let other = try #require(entries.first)
        #expect(app.pane.sends.map(\.id) == [task] && !entries.contains { $0.route == own })

        for (columns, size) in [("three columns", CGSize(width: 1180, height: 820)), ("two columns", CGSize(width: 820, height: 1180))] {
            let ways: [(String, (PaneViewState) -> Void)] = [
                ("another row of Next is tapped", { $0.select(other.id) }),
                ("the projects are opened", { $0.path.append(.projects) }),
                ("the page's way back is taken", { $0.path.removeAll() }),
            ]
            for (way, leave) in ways {
                let screen = Hosted(app, .next, size: size) { $0.path = [own] }
                func lines() -> [String] {
                    let places = ScreenPlaces.of(.next, one: false, path: screen.state.path, selected: screen.state.selected, entries: entries)
                    return screen.state.lines(of: app.pane.sends, on: places).map(\.id)
                }
                try await screen.until("the page's card shows the send, \(columns)") { screen.state.seesSend(of: task) }
                #expect(lines().isEmpty && !screen.state.lineStands(of: task), "\(columns): the reply's own card is in the page column")
                leave(screen.state)
                #expect(lines() == [task], "\(columns), \(way): the line stands at once")
                try await screen.until("the line is drawn, \(columns), \(way)") { screen.state.lineStands(of: task) }
                screen.close()
            }
        }

        // A phone: the reply's page covers the day, and is left by its way back.
        let tall = CGSize(width: 393, height: 2700)
        let page = Hosted(app, .next, size: tall) { $0.path = [own] }
        func over() -> [String] {
            page.state.lines(of: app.pane.sends, on: .of(.next, one: true, path: page.state.path, selected: nil, entries: entries)).map(\.id)
        }
        try await page.until("the page's card shows the send, on a phone") { page.state.seesSend(of: task) }
        #expect(over().isEmpty)
        page.state.path.removeAll()
        #expect(over() == [task], "back to the day: the line stands at once")
        try await page.until("the line is drawn over the day's field") { page.state.lineStands(of: task) }
        page.close()

        // A phone: a row of Next opened in place, its reply counting, and a page pushed over the day.
        let counting = try #require(TodayFixtures.replyStates.first { $0.name == "reply-counting" })
        let day = GalleryTests.startDay("11:30", counting.edit)
        let row = Hosted(day, .next, size: tall) { $0.opened = [Self.row] }
        func pushed() -> [String] {
            row.state.lines(of: day.pane.sends, on: .of(.next, one: true, path: row.state.path, selected: nil, entries: entries)).map(\.id)
        }
        try await row.until("the opened row's card shows the send") { row.state.seesSend(of: Self.pilot) }
        #expect(pushed().isEmpty)
        row.state.path = [.openTasks]
        #expect(pushed() == [Self.pilot], "a page over the day: the line stands at once")
        try await row.until("the line is drawn over the page's field") { row.state.lineStands(of: Self.pilot) }
        row.close()

        // A phone: the same reply counting on a row behind the line that says Next holds more, opened in place
        // there; and the line is closed, as its tap closes it.
        let crowded = Self.crowded(counting.edit)
        let behind = crowded.pane.behindTheLine
        #expect(behind.contains(Self.row) && !crowded.pane.next.rows.contains { "row:" + $0.id == Self.row })
        let more = Hosted(crowded, .next, size: tall) { $0.opened = [PanePlace.moreID, Self.row] }
        func closed() -> [String] {
            let places = ScreenPlaces.of(.next, one: true, path: more.state.path, selected: nil, entries: entries, behind: behind)
            return more.state.lines(of: crowded.pane.sends, on: places).map(\.id)
        }
        try await more.until("the card of the row behind the line shows the send") { more.state.seesSend(of: Self.pilot) }
        #expect(closed().isEmpty)
        more.state.toggle(PanePlace.moreID, holding: Array(behind))
        #expect(closed() == [Self.pilot], "the line is closed: the send's line stands at once")
        #expect(!more.state.isOpen(Self.row), "and the row is closed with it")
        try await more.until("the line is drawn over the day's field") { more.state.lineStands(of: Self.pilot) }
        more.close()
    }

    /// The day where each thing starts with seven more tasks due today:
    /// they are Next's seven, and the tasks someone asked about are behind
    /// the line that says Next holds more.
    private static func crowded(_ edit: @escaping (inout TodayApp.State) -> Void) -> TodayPresentation {
        let due = (1 ... 7).map { "x-due-\($0)" }
        let state = TodayFixtures.state(at: "11:30") { state in
            edit(&state)
            for id in due {
                state.linked.records[RecordFold.key(TodayKinds.task, id)] = Record(
                    id: id, kind: TodayKinds.task,
                    properties: ["name": .string("Due today, \(id)"), "priority": "none", "status": "open", "dueDay": "2026-11-19"], version: 1)
            }
            let kept = GalleryTests.startTasks.union(due)
            for (key, record) in state.linked.records
            where record.kind == TodayKinds.task && record["status"]?.text == "open" && !kept.contains(record.id) {
                state.linked.records[key] = nil
            }
            // Someone is waiting for the reply's task, as its check would say: it has a reason to be in Next.
            state.linked.records[RecordFold.key(TodayKinds.advice, pilot)]?.properties["waiting"] = "Lena Fischer, since Wednesday 18 November"
        }
        return TodayFixtures.present(state, at: "11:30")
    }

    /// The day's screen kept on a window of the test's own, far off every
    /// screen, while the test changes what the screen keeps as a tap
    /// does. The cards on it tell the test's state where they stand.
    @MainActor private final class Hosted {
        let state = PaneViewState(showsDone: false)
        private let window: NSWindow

        init(_ app: TodayPresentation, _ arrangement: Arrangement, size: CGSize, _ set: (PaneViewState) -> Void) {
            set(state)
            let view = DayScreen(app: app, screen: state).testingColumnLayout()
                .environment(\.chatScreen, GalleryTests.conversationOverAColumn)
                .environment(\.chatColumn, true)
                .environment(\.arrangement, arrangement)
                .environment(\.drawsGlass, false)
                .environment(\.drawnAt, TodayFixtures.at("11:30").addingTimeInterval(3))
                .frame(width: size.width, height: size.height)
            let hosting = NSHostingView(rootView: view)
            hosting.frame = CGRect(origin: .zero, size: size)
            window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = hosting
            hosting.layoutSubtreeIfNeeded()
        }

        /// Waits while the screen draws, until something holds: up to four seconds.
        func until(_ what: String, _ holds: () -> Bool) async throws {
            for _ in 0 ..< 200 where !holds() { try await Task.sleep(for: .milliseconds(20)) }
            #expect(holds(), "never: \(what)")
        }

        func close() {
            window.orderOut(nil)
            window.contentView = nil
        }
    }

    @Test func onASheetEverySendHasItsLineWhateverTheCardsUnderItShow() {
        let state = PaneViewState(showsDone: false)
        let counting = line(.counting)
        state.shows(send: Self.pilot, on: UUID(), true)
        // The window draws none: its card shows the countdown. A sheet over the window covers that card.
        #expect(state.lines(of: [counting]).isEmpty && state.lines(of: [counting], covering: true) == [counting])
    }

    /// The system says where a card stands a moment after the card
    /// appears. For that moment the card is taken to show its send: taken
    /// not to, the line was drawn beside its own card, a second Stop, and
    /// the page scrolled to make room for it (seen in the pictures of a
    /// reply over a keyboard, which came out scrolled further than they
    /// were). Why a send did not go is the owner's only once the card is
    /// found in view.
    @Test func aCardThatHasJustAppearedIsTakenToShowItsSendUntilTheSystemSaysWhereItIs() {
        let wrote = "Marcus Bell wrote since. Not sent."
        let state = PaneViewState(showsDone: false)
        let counting = line(.counting)
        let card = UUID()
        // It appeared, and nothing is known of where it stands: no line beside it.
        state.shows(send: Self.pilot, on: card, true, seen: false)
        #expect(state.showsSend(of: Self.pilot) && !state.seesSend(of: Self.pilot) && state.lines(of: [counting]).isEmpty)
        // It is in view: nothing changes for the line.
        state.shows(send: Self.pilot, on: card, true, seen: true)
        #expect(state.seesSend(of: Self.pilot) && state.lines(of: [counting]).isEmpty)
        // It is below the fold after all: the line has the send.
        state.shows(send: Self.pilot, on: card, false)
        #expect(!state.showsSend(of: Self.pilot) && !state.seesSend(of: Self.pilot) && state.lines(of: [counting]) == [counting])
        // A card that says why a send did not go and is not yet found in view: no line for that moment, and
        // the owner has not had the notice.
        let notSent = line(.notSent, notice: wrote)
        state.shows(send: Self.pilot, on: card, true, seen: false, notice: wrote)
        #expect(state.noticed.isEmpty && state.lines(of: [notSent]).isEmpty)
        // Found below the fold, the line says it; found in view, the owner has had it there.
        state.shows(send: Self.pilot, on: card, false, notice: wrote)
        #expect(state.noticed.isEmpty && state.lines(of: [notSent]) == [notSent])
        state.shows(send: Self.pilot, on: card, true, seen: true, notice: wrote)
        #expect(state.noticed == [Self.pilot: wrote] && state.lines(of: [notSent]).isEmpty)
    }

    @Test func aSendThatDidNotGoIsSaidUntilTheOwnerHasHadItOnItsCardOrPutItAway() {
        let wrote = "Marcus Bell wrote since. Not sent."
        let away = "You left the app. Not sent."
        var state = PaneViewState(showsDone: false)
        var notSent = line(.notSent, notice: wrote)
        // No card on the screen says it: the line does, in the window and on a sheet.
        #expect(state.lines(of: [notSent]) == [notSent] && state.lines(of: [notSent], covering: true) == [notSent] && state.noticed.isEmpty)
        // Put away: it is not said again, anywhere, though the reply's card still says it.
        state.putAway(notSent)
        #expect(state.noticed == [Self.pilot: wrote] && state.lines(of: [notSent]).isEmpty && state.lines(of: [notSent], covering: true).isEmpty)

        // Drawn on its card while that is on the screen: the owner has had it there, and the line is not drawn.
        state = PaneViewState(showsDone: false)
        let card = UUID()
        state.shows(send: Self.pilot, on: card, true, notice: wrote)
        #expect(state.noticed == [Self.pilot: wrote] && state.lines(of: [notSent]).isEmpty)
        // The card leaves the screen: the notice was had, and is not said again for that send.
        state.shows(send: Self.pilot, on: card, false)
        #expect(state.lines(of: [notSent]).isEmpty && state.lines(of: [notSent], covering: true).isEmpty)

        // The notice arrives while the card is on the screen: the card says so as it draws it.
        state = PaneViewState(showsDone: false)
        state.shows(send: Self.pilot, on: card, true)
        #expect(state.noticed.isEmpty && state.lines(of: [notSent]).isEmpty, "the card is on the screen: no line, even before it says so")
        state.shows(send: Self.pilot, on: card, true, notice: wrote)
        #expect(state.noticed == [Self.pilot: wrote])
        // A card that is not on the screen shows the notice to nobody.
        state = PaneViewState(showsDone: false)
        state.shows(send: Self.pilot, on: card, false, notice: wrote)
        #expect(state.noticed.isEmpty && state.lines(of: [notSent]) == [notSent])

        // The reply is sent again, and that send does not go either, for the same reason or another: it is new.
        state.putAway(notSent)
        state.followed(sends: [line(.counting)], after: [notSent]) { _ in nil }
        #expect(state.noticed.isEmpty)
        #expect(state.lines(of: [notSent]) == [notSent], "the same words, of another send")
        notSent.notice = away
        state.putAway(line(.notSent, notice: wrote))
        #expect(state.lines(of: [notSent]) == [notSent], "other words are another notice")
        // A line on its way is not put away: it is stopped, or it goes.
        state.putAway(line(.counting))
        #expect(state.noticed == [Self.pilot: wrote] && state.lines(of: [line(.counting)]).count == 1)
    }

    @Test func aLineAsksTheScreenForItsReplyAndEachAskingIsItsOwn() {
        let state = PaneViewState(showsDone: false)
        #expect(state.wanted == nil)
        state.want(reply: Self.pilot)
        let first = state.wanted
        #expect(first?.task == Self.pilot)
        state.want(reply: Self.pilot)
        #expect(state.wanted?.task == Self.pilot && state.wanted != first, "asked for twice, it is shown twice")
    }

    /// What a screen reader is told of a send as it moves: that the ten
    /// seconds began, that it was taken back, that it did not go and why,
    /// and that it went. It was told nothing: the countdown and the notice
    /// were only drawn.
    @Test func aScreenReaderHearsWhatASendDid() {
        let counting = line(.counting)
        let sending = line(.sending)
        let notSent = line(.notSent, notice: "Lena Fischer wrote since. Not sent.")
        // Send was pressed.
        #expect(PaneViewState.told(of: [counting], after: []) == ["Sending your reply in ten seconds. To Lena, direct message. Stop takes it back."])
        // Nothing changed, the seconds pass, and zero comes: nothing more is said while it is on its way.
        #expect(PaneViewState.told(of: [counting], after: [counting]).isEmpty && PaneViewState.told(of: [sending], after: [counting]).isEmpty)
        // Stop.
        #expect(PaneViewState.told(of: [], after: [counting]) == ["Your reply was taken back. Nothing was sent. To Lena, direct message."])
        // It did not go, from the ten seconds or from past them: why, and where it was to go. Said once.
        for before in [counting, sending] {
            #expect(PaneViewState.told(of: [notSent], after: [before]) == ["Lena Fischer wrote since. Not sent. To Lena, direct message."])
        }
        #expect(PaneViewState.told(of: [notSent], after: [notSent]).isEmpty)
        // Sent again after that, its ten seconds are said again; and the same words of a later send are a new notice.
        #expect(PaneViewState.told(of: [counting], after: [notSent]).count == 1)
        // A second reply's send is its own.
        #expect(PaneViewState.told(of: [sending, line(.counting, of: Self.checklist)], after: [sending]).count == 1)
        // It went: said once its card says so, and not on the line's leaving alone, since for a moment before
        // that the card still waits for its receipt.
        #expect(PaneViewState.told(of: [], after: [sending]).isEmpty)
        #expect(PaneViewState.sent(sending) == "Your reply was sent. To Lena, direct message.")
    }

    /// How a send ended is said from its card, each time the day is drawn
    /// again, until the card says: once that it went, and once that it
    /// may have gone.
    @Test func aSendThatWasWithItsProviderIsSaidOnceItsCardSaysHowItEnded() {
        let sending = line(.sending)
        func card(_ state: ReplyCard.State, doubt: ReplyCard.Doubt? = nil) -> ReplyCard {
            ReplyCard(id: Self.pilot, state: state, ask: ReplyCard.Ask(), doubt: doubt)
        }
        // Its line is gone, and its task's page has no reply yet: the receipt is still on its way. Nothing is said.
        var state = PaneViewState(showsDone: false)
        #expect(state.says(of: [], after: [sending]) { _ in nil }.isEmpty)
        #expect(state.says(of: [], after: []) { _ in nil }.isEmpty)
        // The card says it went: said, once.
        #expect(state.says(of: [], after: []) { _ in card(.sent) } == ["Your reply was sent. To Lena, direct message."])
        #expect(state.says(of: [], after: []) { _ in card(.sent) }.isEmpty)
        // Nobody knows whether it went: the card's own words, once; and then how it ends.
        state = PaneViewState(showsDone: false)
        let doubt = ReplyCard.Doubt(line: "This may have gone.", text: "4.2.")
        #expect(state.says(of: [], after: [sending]) { _ in card(.doubt, doubt: doubt) } == ["This may have gone. To Lena, direct message."])
        #expect(state.says(of: [], after: []) { _ in card(.doubt, doubt: doubt) }.isEmpty)
        #expect(state.says(of: [], after: []) { _ in card(.sent) } == ["Your reply was sent. To Lena, direct message."])
        // It did not go, and its words are the field's again: its notice was said from its line, and nothing more is.
        state = PaneViewState(showsDone: false)
        let notSent = line(.notSent, notice: "Not sent. The channel is archived.")
        #expect(state.says(of: [notSent], after: [sending]) { _ in card(.writing) } == ["Not sent. The channel is archived. To Lena, direct message."])
        #expect(state.says(of: [notSent], after: [notSent]) { _ in card(.sent) }.isEmpty, "it is no send that waits to be heard of")
        // A send that is on its way again is its own: what was kept of the one before is dropped.
        state = PaneViewState(showsDone: false)
        #expect(state.says(of: [], after: [sending]) { _ in nil }.isEmpty)
        #expect(state.says(of: [line(.counting)], after: []) { _ in card(.counting) }.count == 1)
        #expect(state.says(of: [], after: [line(.counting)]) { _ in card(.sent) } == ["Your reply was taken back. Nothing was sent. To Lena, direct message."])
    }

    // MARK: A card on the screen, true to the eye

    /// What a drawing of the day's screen told the test's own state while
    /// it was drawn. An offscreen drawing takes its views down as it ends,
    /// and a card that leaves says it shows nothing, as it must: read
    /// afterwards, the state says of every drawing that no card shows the
    /// send. So a view of the test's own, drawn with the screen, keeps
    /// what was said. Each drawing is one scene in which nothing changes:
    /// a card that is in view is found there once and stays, and a line
    /// that has no place in the scene is drawn at no moment of it, the
    /// first drawing included.
    @MainActor private final class Told {
        /// The system said a card's part with the pilot reply's send is in view.
        var seen = false
        /// A view drew the pilot reply's line at the bottom of the window.
        var drawn = false
    }

    private struct Reads: View {
        var state: PaneViewState
        var told: Told

        var body: some View {
            let sees = state.seesSend(of: SendLineTests.pilot)
            let draws = state.lineStands(of: SendLineTests.pilot)
            Color.clear
                .onChange(of: [sees, draws], initial: true) { _, now in
                    if now[0] { told.seen = true }
                    if now[1] { told.drawn = true }
                }
        }
    }

    /// The day's screen drawn with a state of the test's own, so the test
    /// reads what the views told it. The pilot reply counts in every one.
    private func drawn(
        _ size: CGSize, arrangement: Arrangement = .day, _ set: (PaneViewState) -> Void = { _ in }, asking: ChatDoor? = nil
    ) async throws -> Told {
        let counting = try #require(TodayFixtures.replyStates.first { $0.name == "reply-counting" })
        let app = GalleryTests.startDay("11:30", counting.edit)
        #expect(app.pane.sends.map(\.id) == [Self.pilot] && app.pane.sends.first?.state == .counting)
        let state = PaneViewState(showsDone: false)
        set(state)
        let told = Told()
        let view = DayScreen(app: app, asking: asking, screen: state).testingColumnLayout()
            .background { Reads(state: state, told: told) }
            .environment(\.chatScreen, GalleryTests.conversationOverAColumn)
            .environment(\.chatColumn, true)
            .environment(\.arrangement, arrangement)
            .environment(\.drawsGlass, false)
            .environment(\.drawnAt, TodayFixtures.at("11:30").addingTimeInterval(3))
        _ = try await OffscreenDrawing.png(view, size: size)
        return told
    }

    private static let row = "row:task:s-pilot"
    private static let phone = CGSize(width: 393, height: 2700)

    @Test func theCardOfAnOpenedRowShowsItsSendWhileItIsInViewAndNotBelowTheFold() async throws {
        // The row is opened and all of its card is in view: the countdown is on the card, and no line is drawn.
        var told = try await drawn(Self.phone) { $0.opened = [Self.row] }
        #expect(told.seen && !told.drawn)
        // The same row in a window too short for its card: the countdown is below the fold, and the line has it.
        told = try await drawn(CGSize(width: 393, height: 560)) { $0.opened = [Self.row] }
        #expect(!told.seen && told.drawn)
        // The row is closed: no card is in the hierarchy at all.
        told = try await drawn(Self.phone)
        #expect(!told.seen && told.drawn)
    }

    @Test func aCardUnderAPageIsNotOnTheScreen() async throws {
        // One column, and a page was opened over the day: the day is kept alive under it with its row still open.
        var told = try await drawn(Self.phone) {
            $0.opened = [Self.row]
            $0.path = [.openTasks]
        }
        #expect(!told.seen && told.drawn)
        // The task's own page over the day shows the reply: the countdown is on the screen there.
        told = try await drawn(Self.phone) { $0.path = [.task(Self.pilot)] }
        #expect(told.seen && !told.drawn)
    }

    /// A page that arrives with its reply asked for stands too low for
    /// the reply at first, and scrolls to it: the reply's line is drawn at
    /// no moment of that, so the page has all of its room as it scrolls.
    @Test func aPageThatIsBroughtToItsReplyNeverDrawsThatRepliesLine() async throws {
        let short = CGSize(width: 393, height: 480)
        let told = try await drawn(short) {
            $0.path = [.task(Self.pilot)]
            $0.seek(.reply(Self.pilot))
        }
        #expect(told.seen && !told.drawn)
        // The same window with nothing asked for: the reply is below the fold, and the line has its send.
        let below = try await drawn(short) { $0.path = [.task(Self.pilot)] }
        #expect(!below.seen && below.drawn)
    }

    /// The other arrangement, the day with a page beside it: the reply's
    /// page there shows the send, and another page in its place does not.
    @Test func besideTheDayTheSendIsShownByTheRepliesOwnPage() async throws {
        let side = CGSize(width: 1180, height: 1600)
        var told = try await drawn(side) { $0.path = [.task(Self.pilot)] }
        #expect(told.seen && !told.drawn)
        told = try await drawn(side) { $0.path = [.openTasks] }
        #expect(!told.seen && told.drawn)
    }

    @Test func besideThePageColumnTheSendIsShownByThePageOfTheSelectedRowAlone() async throws {
        let side = CGSize(width: 1180, height: 1600)
        // The reply's row is selected: its page, in the page column, shows the countdown.
        var told = try await drawn(side, arrangement: .next) { $0.selected = Self.row }
        #expect(told.seen && !told.drawn)
        // Another row of Next is tapped while it counts: the page column holds that row's page.
        told = try await drawn(side, arrangement: .next) { $0.selected = "row:task:s-export" }
        #expect(!told.seen && told.drawn)
        // A page is opened in the page column over the selected row's.
        told = try await drawn(side, arrangement: .next) {
            $0.selected = Self.row
            $0.path = [.openTasks]
        }
        #expect(!told.seen && told.drawn)
        // A conversation stands over the page column, the last of two: the page under it is covered.
        let counting = try #require(TodayFixtures.replyStates.first { $0.name == "reply-counting" })
        let door = try #require(GalleryTests.startDay("11:30", counting.edit).pane.composer.chat)
        told = try await drawn(CGSize(width: 820, height: 1600), arrangement: .next, { $0.selected = Self.row }, asking: door)
        #expect(!told.seen && told.drawn)
        // With no conversation over it, the same window shows the page and its countdown.
        told = try await drawn(CGSize(width: 820, height: 1600), arrangement: .next) { $0.selected = Self.row }
        #expect(told.seen && !told.drawn)
    }

    /// A notice drawn on the reply's card while that is on the screen is
    /// one the owner has had: the views say so as they draw it.
    @Test func aNoticeDrawnOnItsCardOnTheScreenIsOneTheOwnerHasHad() async throws {
        let withdrawn = try #require(TodayFixtures.replyStates.first { $0.name == "reply-withdrawn" })
        let app = GalleryTests.startDay("11:30", withdrawn.edit)
        let line = try #require(app.pane.sends.first)
        #expect(line.state == .notSent && line.notice == "Lena Fischer wrote since. Not sent.")
        func draw(_ set: (PaneViewState) -> Void) async throws -> PaneViewState {
            let state = PaneViewState(showsDone: false)
            set(state)
            _ = try await OffscreenDrawing.png(DayScreen(app: app, screen: state).testingColumnLayout().environment(\.drawsGlass, false), size: Self.phone)
            return state
        }
        // The row is open: the card says why the send did not go, and the line does not say it too.
        var state = try await draw { $0.opened = [Self.row] }
        #expect(state.noticed == [Self.pilot: "Lena Fischer wrote since. Not sent."] && state.lines(of: app.pane.sends).isEmpty)
        // The row is closed: nothing on the screen says it, so the line does, until it is put away.
        state = try await draw { _ in }
        #expect(state.noticed.isEmpty && state.lines(of: app.pane.sends) == [line])
        state.putAway(line)
        #expect(state.lines(of: app.pane.sends).isEmpty)
    }
}
#endif
