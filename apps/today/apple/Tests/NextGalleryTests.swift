#if os(macOS)
import AppKit
import SubstrateUI
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// The day that leads with Next (proposal 111), drawn by the views the app
/// draws it with: at an iPhone's size, an iPad's upright and on its side,
/// and a Mac's, in light and in dark. They are tests of `GalleryTests`, in
/// a file of their own, so `mise run apps:gallery` writes their pictures
/// with the rest.
extension GalleryTests {
    private var gallery: GalleryTests { self }

    /// Each size the day is looked at.
    static let nextSizes: [(name: String, size: CGSize)] = [
        ("phone", OffscreenDrawing.phone), ("ipad-upright", CGSize(width: 820, height: 1180)), ("ipad-side", CGSize(width: 1180, height: 820)),
        ("mac", OffscreenDrawing.mac),
    ]

    static func fixture(_ name: String) throws -> TodayPresentation {
        try #require(TodayFixtures.all.first { $0.name == name }).app
    }

    /// The core's own day at the moments the design draws: a full Next
    /// over eighty open tasks, an empty one, a morning before the plan, a
    /// meeting about to start, the evening, and the page of every open
    /// task.
    @Test func theDayThatLeadsWithNextDrawsAtEverySize() async throws {
        let scenes: [(name: String, app: TodayPresentation, path: [TodayRoute])] = [
            ("full", try Self.fixture("today-next-full"), []), ("empty", try Self.fixture("today-next-empty"), []),
            ("morning", try Self.fixture("today-catchup"), []), ("premeet", try Self.fixture("today-premeet"), []),
            ("evening", try Self.fixture("today-evening"), []), ("tasks", try Self.fixture("today-next-full"), [.openTasks]),
        ]
        for scene in scenes {
            for (name, size) in Self.nextSizes {
                try await gallery.both("next-\(scene.name)-\(name)", size: size) { DayScreen(app: scene.app, path: scene.path) }
            }
        }
    }

    /// The morning that had the most above Next before the day led with
    /// it: nothing of what came in read, something done, what yesterday
    /// left still to answer, the plan not saved. At an iPhone's size
    /// Updates stands over Next with its three rows, and "Plan the day"
    /// leads Next's rows; what yesterday left and what is done are Today's
    /// first lines.
    @Test func theHeaviestMorningLeadsWithNextOnAPhone() async throws {
        let app = Self.heaviestMorning()
        #expect(app.pane.above.isEmpty && app.pane.updates?.rows.count == 3 && app.pane.next.plan?.title == "Plan the day")
        #expect(Array(app.pane.today.items.map(\.id).prefix(2)) == ["row:yesterday", "earlier"] && app.pane.next.rows.count == 7)
        try await gallery.both("next-heaviest-morning-phone", size: OffscreenDrawing.phone) { DayScreen(app: app) }
        try await gallery.write("next-long-heaviest-morning", DayScreen(app: app), size: CGSize(width: 393, height: 2900))
    }

    /// 08:20 on the invented day, with yesterday's routine never answered.
    static func heaviestMorning() -> TodayPresentation {
        TodayFixtures.present(
            TodayFixtures.state(at: "08:20") { state in
                for (key, record) in state.linked.records where record.kind == TodayKinds.log && record.id.hasPrefix("b12_") {
                    state.linked.records[key] = nil
                }
            }, at: "08:20")
    }

    /// The same moments drawn long at an iPhone's width, so what is below
    /// the fold is seen: the whole day, and the whole page.
    @Test func theDayThatLeadsWithNextBelowTheFold() async throws {
        let full = try Self.fixture("today-next-full")
        let long = CGSize(width: 393, height: 2900)
        try await gallery.both("next-long-full", size: long) { DayScreen(app: full) }
        try await gallery.both("next-long-full-looks-done", size: CGSize(width: 393, height: 3500)) { DayScreen(app: full, opened: ["line:looksdone"]) }
        try await gallery.write("next-long-full-row-open", DayScreen(app: full, opened: ["row:task:p-marcus"]), size: CGSize(width: 393, height: 3800))
        // A row with steps, opened: each step ends with its tick, in the column the ticks of the rows around it stand in.
        try await gallery.both("next-long-full-steps-open", size: CGSize(width: 393, height: 3800)) {
            DayScreen(app: full, opened: ["row:task:t-vigil"], folded: [])
        }
        try await gallery.write("next-long-full-earlier", DayScreen(app: full, showsDone: true), size: CGSize(width: 393, height: 4400))
        let empty = try Self.fixture("today-next-empty")
        try await gallery.both("next-long-empty", size: long) { DayScreen(app: empty) }
        try await gallery.write("next-long-morning", DayScreen(app: try Self.fixture("today-catchup")), size: long)
        try await gallery.write("next-long-wake", DayScreen(app: try Self.fixture("today-wake")), size: long)
        try await gallery.write("next-long-premeet", DayScreen(app: try Self.fixture("today-premeet")), size: long)
        try await gallery.write("next-long-meeting", DayScreen(app: try Self.fixture("today-meeting")), size: long)
        try await gallery.write("next-long-interrupt", DayScreen(app: try Self.fixture("today-interrupt")), size: long)
        let evening = try Self.fixture("today-evening")
        try await gallery.both("next-long-evening", size: long) { DayScreen(app: evening) }
        try await gallery.write("next-long-wrap", DayScreen(app: try Self.fixture("today-wrap")), size: long)
        // A cold open: nothing is known to be open or done, and the day says so in a word.
        var cold = TodayFixtures.state(at: "07:05")
        cold.linked.phase = .reading
        cold.linked.cursor = nil
        cold.linked.records = cold.linked.records.filter { $0.value.kind != TodayKinds.log && $0.value.kind != TodayKinds.task }
        try await gallery.write("next-long-cold-open", DayScreen(app: TodayFixtures.present(cold, at: "07:05")), size: long)
        // A meeting an overlap of four left to choose, with the options open under the four lines.
        let unchosen = TodayFixtures.present(
            TodayFixtures.state(at: "16:35") { state in
                let key = "\(TodayKinds.plan)/d20261119"
                guard let overlaps = state.linked.records[key]?.properties["overlaps"]?.array else { return }
                state.linked.records[key]?.properties["overlaps"] = .array(overlaps.filter { ($0["events"]?.array?.count ?? 0) != 4 })
            }, at: "16:35")
        try await gallery.both("next-long-chain", size: long) { DayScreen(app: unchosen) }
        try await gallery.write(
            "next-long-chain-open", DayScreen(app: unchosen, opened: ["overlap:ov-standup+callum+weekly+marcus"]), size: CGSize(width: 393, height: 3300))
    }

    /// Every open task: the whole page, narrowed to who is waiting, with
    /// its filter's list open, with something typed in its field, and with
    /// nothing that matches; at the narrowest phone and at a large text
    /// size; and the quiet day's three.
    @Test func thePageOfEveryOpenTaskDraws() async throws {
        let full = try Self.fixture("today-next-full")
        let tall = CGSize(width: 393, height: 6600)
        try await gallery.both("next-tasks-long", size: tall) { DayScreen(app: full, path: [.openTasks]) }
        try await gallery.write(
            "next-tasks-filter-open", DayScreen(app: full, path: [.openTasks], opened: [OpenTasksPageView.filterID]), size: OffscreenDrawing.phone)
        let waiting = try Self.fixture("today-next-waiting")
        try await gallery.both("next-tasks-waiting", size: CGSize(width: 393, height: 1200)) { DayScreen(app: waiting, path: [.openTasks]) }
        try await gallery.write("next-tasks-empty-day", DayScreen(app: try Self.fixture("today-next-empty"), path: [.openTasks]), size: OffscreenDrawing.phone)
        try await gallery.write("next-tasks-narrow", DayScreen(app: full, path: [.openTasks]), size: CGSize(width: 320, height: 2400))
        try await gallery.write(
            "next-tasks-large-text", DayScreen(app: full, path: [.openTasks]).environment(\.dynamicTypeSize, .accessibility2),
            size: CGSize(width: 393, height: 3200))
        guard case let .openTasks(page) = full.page(.openTasks) else { return }
        for (name, typed) in [("typed", "northfield"), ("no-match", "zebra crossing")] {
            try await gallery.both("next-tasks-\(name)", size: CGSize(width: 393, height: 700)) {
                Standing { OpenTasksPageView(page: page, typed: typed) }
            }
        }
    }

    /// The hand-made day: a row for each way a row of Next ends, the lines
    /// under it closed and open, a chain of three meetings to choose and
    /// chosen, and a day with nothing in Next. At an iPhone's size, the
    /// narrowest phone, a large text size, an iPad and a Mac.
    @Test func eachWayARowEndsAndEachLineDraws() async throws {
        let h = HandScenes.self
        let long = CGSize(width: 393, height: 2500)
        try await gallery.both("next-hand-full", size: long) { DayScreen(app: h.app(h.full)) }
        try await gallery.both("next-hand-full-looks-done", size: CGSize(width: 393, height: 3100)) {
            DayScreen(app: h.app(h.full), opened: ["line:looksdone"])
        }
        try await gallery.write("next-hand-full-chain-open", DayScreen(app: h.app(h.full), opened: ["overlap:o-1700"]), size: long)
        try await gallery.write("next-hand-full-narrow", DayScreen(app: h.app(h.full)), size: CGSize(width: 320, height: 2700))
        try await gallery.write(
            "next-hand-full-large-text", DayScreen(app: h.app(h.full)).environment(\.dynamicTypeSize, .accessibility2),
            size: CGSize(width: 393, height: 2600))
        for (name, size) in Self.nextSizes.dropFirst() {
            try await gallery.both("next-hand-full-\(name)", size: size) { DayScreen(app: h.app(h.full)) }
        }
        try await gallery.both("next-hand-quiet") { DayScreen(app: h.app(h.quiet)) }
        try await gallery.both("next-hand-tasks", size: CGSize(width: 393, height: 1900)) { DayScreen(app: h.app(h.full), path: [.openTasks]) }
        // The sheet of its parts, each alone under a caption, in a picture as tall as what the sheet holds.
        let sheet = CGSize(width: 393, height: 3200)
        let holds = NSHostingView(rootView: NextSheet().fixedSize(horizontal: false, vertical: true).frame(width: sheet.width)).fittingSize.height
        #expect(holds > 2000 && holds <= sheet.height, "the sheet holds \(holds) points, its picture \(sheet.height)")
        try await gallery.both("guide-next", size: sheet) { NextSheet() }
        // The answer to what was typed, in place over the field, with the way to the conversation.
        let asked = AnswerCard(
            id: "a1", heading: "You said to Moss", question: "Order the SSD caddies before Friday",
            text: "Added as a task on Lantern, due Friday 20 November.", state: .done,
            button: ButtonPresentation("Close", role: .quiet, command: .closeAnswer("a1")))
        // The day has a conversation, and the app the chat's own screen: the card offers the way to it, and the
        // button before the field opens it.
        var answered = h.pane(.working, above: h.full.above, next: h.nextRows, lines: h.full.next.lines, answer: asked)
        answered.composer.chat = ChatDoor(scope: "day:2026-11-19", agent: TodayKinds.assistant, name: "Thursday 19 November", sends: true)
        try await gallery.both("next-hand-answer") {
            DayScreen(app: h.app(answered))
                .environment(\.chatScreen, ChatScreen { _, _, _, _, _ in AnyView(EmptyView()) })
                .environment(\.chatColumn, false)
        }
    }

    /// A view of a page drawn by itself on the day's ground, with the
    /// state a page's views read.
    struct Standing<Content: View>: View {
        @Environment(\.sizes) private var sizes
        @ViewBuilder var content: () -> Content
        @State private var state = PaneViewState(showsDone: false)

        var body: some View {
            ZStack(alignment: .top) {
                GroundView(ground: .working)
                VStack(alignment: .leading, spacing: 12, content: content).card().padding(sizes.side)
            }
            .environment(state)
        }
    }

    /// The parts of Next, each alone with its states under a short
    /// caption, as the design guide's sheets draw the other components.
    struct NextSheet: View {
        private let h = HandScenes.self

        var body: some View {
            ComponentSheets.Sheet {
                ComponentSheets.Case(
                    caption: "A row of Next: its title and its tick, where it is with its first step at that line's end, and why it is here",
                    carded: false
                ) {
                    PaneItemsView(items: h.nextRows.map { .row($0.row) })
                }
                ComponentSheets.Case(caption: "A session's row stands on a task's grid, and has no tick", carded: false) {
                    PaneItemsView(items: [.row(h.nextRows[1].row), .row(h.sessionRow.row)])
                }
                ComponentSheets.Case(caption: "Next's head: its name, and the door to every open task, which says how many", carded: false) {
                    PartHeadView(head: PartHead("Next", door: h.door(80)))
                }
                ComponentSheets.Case(caption: "The line under Next's rows, closed: what a tap does is the arrow at its end", carded: false) {
                    PaneItemsView(items: [.line(h.looksDoneLine)])
                }
                ComponentSheets.Case(caption: "What looks done, open: each a task's row, with \"Still open\" on its project's line", carded: false) {
                    PaneItemsView(items: [.line(h.looksDoneLine)]).environment(ComponentSheets.opened("line:looksdone"))
                }
                ComponentSheets.Case(caption: "One of them opened in place: the line quoted and what it rests on, with its tick kept", carded: false) {
                    PaneItemsView(items: [.line(h.looksDoneLine)])
                        .environment(ComponentSheets.opened("line:looksdone", LooksDoneRowView.openID("d-quota")))
                }
                ComponentSheets.Case(caption: "The first lines of the page of every open task: each opens a page of its own") {
                    PageLines(lines: [h.notWithYouLine, h.suggestedLine])
                }
                ComponentSheets.Case(caption: "A meeting about to start ends with Join", carded: false) {
                    PaneItemsView(items: [.meeting(joining)])
                }
                ComponentSheets.Case(caption: "Three meetings that overlap in a chain: one band, one choice", carded: false) {
                    PaneItemsView(items: h.chain(toChoose: true))
                }
                ComponentSheets.Case(caption: "A tap on any opens the options under the three", carded: false) {
                    PaneItemsView(items: h.chain(toChoose: true)).environment(ComponentSheets.opened("overlap:o-1700"))
                }
                ComponentSheets.Case(caption: "Chosen: the one not gone to is struck through", carded: false) {
                    PaneItemsView(items: h.chain(toChoose: false))
                }
            }
        }

        private var joining: MeetingRow {
            var row = h.meeting("tomas", "14:20", "14:40", "Tomas", people: ["TV"], line: "Weekly 1:1", until: "in 8 min")
            row.step = .join("https://example.com/meet", meeting: "Tomas")
            return row
        }
    }
}
#endif
