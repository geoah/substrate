#if os(macOS)
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateUI
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// The two arrangements of a wide window (`Arrangement`), drawn by the
/// views the app draws them with: an iPhone Duo opened and held upright,
/// an iPad upright and on its side, and a Mac, in light and in dark; with
/// nothing selected, with a row selected, and with a conversation open.
/// They are tests of `GalleryTests`, in a file of their own, so
/// `mise run apps:gallery` writes their pictures with the rest.
///
/// In the app a conversation is the chat's own screen; a drawing has a
/// stand-in for it, which says so. What is drawn is where the conversation
/// stands and how its card sits beside the others.
extension GalleryTests {
    /// The windows the arrangements are looked at in. The first two have
    /// two columns, the last two three.
    static let arrangementSizes: [(name: String, size: CGSize)] = [
        ("duo", CGSize(width: 669, height: 951)), ("ipad-upright", CGSize(width: 820, height: 1180)),
        ("ipad-side", CGSize(width: 1180, height: 820)), ("mac", OffscreenDrawing.mac),
    ]

    /// What stands where the chat's own screen does in the app, where the
    /// conversation opens over the last column: its name, and what it is.
    static let conversationOverAColumn = ChatScreen { door, _, close, _, _ in
        AnyView(
            VStack(spacing: 8) {
                Text(door.name).font(.headline)
                Text("The conversation, in the chat's own screen").font(.subheadline).foregroundStyle(.secondary)
                if close != nil { Text("Done gives the column back").font(.footnote).foregroundStyle(.secondary) }
            }
            .multilineTextAlignment(.center)
            .padding()
            .frame(maxWidth: .infinity, maxHeight: .infinity))
    }

    /// The day's screen in one arrangement, as the app's root hands it one.
    /// - Parameters:
    ///   - showsDone: whether "Earlier today" is drawn open.
    ///   - seeking: the part of the selected row's page that its first
    ///     step asked for: the page is drawn as the step brings it.
    func arranged(
        _ arrangement: Arrangement, _ app: TodayPresentation, path: [TodayRoute] = [], opened: Set<String> = [], selected: String? = nil,
        asking: ChatDoor? = nil, showsDone: Bool = false, seeking: StartPart? = nil
    ) -> some View {
        DayScreen(app: app, path: path, opened: opened, showsDone: showsDone, selected: selected, asking: asking, seeking: seeking)
            .environment(\.chatScreen, arrangement == .next ? Self.conversationOverAColumn : Self.conversationStandIn)
            .environment(\.chatColumn, true)
            .environment(\.arrangement, arrangement)
    }

    /// Where each thing starts, beside the page column: the day whose rows
    /// say their project, end with their tick and have their first step as
    /// a button, at each size the arrangements are looked at, in light and
    /// in dark. A task's row selected by its Answer, with the reply on its
    /// page brought to where it is written; the same reply three seconds
    /// into its ten; the day's conversation over the last column; "Earlier
    /// today" opened, at the head of the clock's column where the clock
    /// has one and as the day's first line where it has not; and the other
    /// arrangement once, with the same row opened in place.
    @Test func whereEachThingStartsDrawsBesideThePageColumn() async throws {
        let writing = try #require(TodayFixtures.replyStates.first { $0.name == "reply-writing" })
        let counting = try #require(TodayFixtures.replyStates.first { $0.name == "reply-counting" })
        let app = Self.startDay("11:30", writing.edit)
        let sending = Self.startDay("11:30", counting.edit)
        let row = "row:task:s-pilot"
        // Three seconds into the ten: the countdown stands where a drawing's instant puts it.
        let instant = TodayFixtures.at("11:30").addingTimeInterval(3)
        let door = try #require(app.pane.composer.chat)
        for (name, size) in Self.arrangementSizes {
            try await both("arrangement-start-\(name)-reply", size: size) { arranged(.next, app, selected: row, seeking: .reply("s-pilot")) }
            try await both("arrangement-start-\(name)-counting", size: size) {
                arranged(.next, sending, selected: row, seeking: .reply("s-pilot")).environment(\.drawnAt, instant)
            }
            try await both("arrangement-start-\(name)-conversation", size: size) { arranged(.next, app, selected: row, asking: door) }
            try await both("arrangement-start-\(name)-earlier", size: size) { arranged(.next, app, selected: row, showsDone: true) }
            try await both("arrangement-start-\(name)-day", size: size) { arranged(.day, app, opened: [row]) }
        }
    }

    /// The same day in the states the five above do not reach. A row
    /// selected by its tap, its page from the top; Start a session, with
    /// the brief brought into view; a session's row, which has no page and
    /// opens in place in its own column; the row the owner came back to,
    /// selected, with when they went on its page; the pages a line of the
    /// day opens, in the page column with the way back; a reply that may
    /// have gone and a mail's, whose words are copied; and the clock while
    /// the calendar is read.
    @Test func whereEachThingStartsBesideThePageColumnInItsOtherStates() async throws {
        let day = Self.startDay()
        let side = CGSize(width: 1180, height: 820)
        let duo = CGSize(width: 669, height: 951)
        for (name, size) in [("ipad-side", side), ("duo", duo)] {
            try await write("arrangement-start-\(name)-selected", arranged(.next, day, selected: "row:task:s-pilot"), size: size)
            try await both("arrangement-start-\(name)-brief", size: size) {
                arranged(.next, day, selected: "row:task:s-export", seeking: .brief("s-export"))
            }
            // Drawn taller, down to the session's row: it stands after the tasks someone waits for.
            try await both("arrangement-start-\(name)-session-open", size: CGSize(width: size.width, height: size.height + 900)) {
                arranged(.next, day, opened: ["row:session:studio-b2"])
            }
            try await write("arrangement-start-\(name)-not-with-you", arranged(.next, day, path: [.notWithYou]), size: size)
            try await write("arrangement-start-\(name)-suggested", arranged(.next, day, path: [.suggested]), size: size)
            try await write("arrangement-start-\(name)-open-tasks", arranged(.next, day, path: [.openTasks]), size: size)
            try await write("arrangement-start-\(name)-project", arranged(.next, day, path: [.project("extapi")]), size: size)
        }
        // The owner went to a task's place and is back: its row is selected, and its page says when they went.
        let back = Self.startDay("11:50") { state in
            TodayFixtures.starts(&state)
            let went = TodayFixtures.at("11:42")
            state.linked.records[RecordFold.key(TodayKinds.returnpoint, "s-contract")] = Record(
                id: "s-contract", kind: TodayKinds.returnpoint,
                properties: ["record": .string("\(TodayKinds.task)/s-contract"), "mark": "viewed", "at": .string(TodayFixtures.stamp(went))], version: 1)
            state.starts.opened = StartsState.Opened(task: "s-contract", at: went)
        }
        try await both("arrangement-start-ipad-side-came-back", size: side) { arranged(.next, back) }
        try await write("arrangement-start-duo-came-back", arranged(.next, back), size: duo)
        // A reply that may have gone, and a mail's reply, which is copied: each on its page as in its row.
        for name in ["reply-doubt", "reply-your-word", "reply-withdrawn"] {
            let scene = try #require(TodayFixtures.replyStates.first { $0.name == name })
            try await write(
                "arrangement-start-ipad-side-\(name)", arranged(.next, Self.startDay("11:30", scene.edit), selected: "row:task:s-pilot"), size: side)
        }
        try await write("arrangement-start-ipad-side-reply-copy", arranged(.next, day, selected: "row:task:s-auditor"), size: side)
        // A window too low for the page: Answer brings the field, where the words go and Send into view, where a
        // tap on the row's words shows the page from its top.
        let writing = try #require(TodayFixtures.replyStates.first { $0.name == "reply-writing" })
        let typed = Self.startDay("11:30", writing.edit)
        let low = CGSize(width: 1180, height: 560)
        try await both("arrangement-start-low-answer", size: low) { arranged(.next, typed, selected: "row:task:s-pilot", seeking: .reply("s-pilot")) }
        try await write("arrangement-start-low-tapped", arranged(.next, typed, selected: "row:task:s-pilot"), size: low)
        try await write(
            "arrangement-start-low-brief", arranged(.next, day, selected: "row:task:s-export", seeking: .brief("s-export")), size: low)
        // The calendar is still being read: Today says so under what is done, in its own column and in the day's.
        let reading = Self.startDay { state in
            TodayFixtures.starts(&state)
            state.windows.meetings = []
            state.windows.readAt = nil
        }
        try await both("arrangement-start-ipad-side-reading-calendar", size: side) { arranged(.next, reading) }
        try await write("arrangement-start-duo-reading-calendar", arranged(.next, reading), size: CGSize(width: 669, height: 1500))
        // Each column to its end, with what is done opened.
        try await write(
            "arrangement-start-long-three", arranged(.next, day, selected: "row:task:s-pilot", showsDone: true), size: CGSize(width: 1180, height: 2600))
        try await write(
            "arrangement-start-long-two", arranged(.next, day, selected: "row:task:s-pilot", showsDone: true), size: CGSize(width: 820, height: 3200))
    }

    /// Next, a page, the clock: a full Next over a heavy day. With nothing
    /// selected the page of Next's first row stands in the page column;
    /// with its second row selected, that row's; and with the day's
    /// conversation asked for, its card over the last column.
    @Test func nextAPageAndTheClockDrawAtEverySize() async throws {
        let app = try Self.fixture("today-next-full")
        let rows = PageColumn.entries(of: app.pane.next)
        let second = try #require(rows.dropFirst().first)
        let door = try #require(app.pane.composer.chat)
        for (name, size) in Self.arrangementSizes {
            try await both("arrangement-next-\(name)", size: size) { arranged(.next, app) }
            try await both("arrangement-next-\(name)-selected", size: size) { arranged(.next, app, selected: second.id) }
            try await both("arrangement-next-\(name)-conversation", size: size) { arranged(.next, app, selected: second.id, asking: door) }
        }
    }

    /// The same arrangement in the states the three above do not reach: a
    /// page opened over the selected row's, with the way back; a day where
    /// Next holds nothing, and the projects stand in the page column; a
    /// meeting about to start, the evening, and the close of the day on
    /// its dark ground; the
    /// columns drawn long, so what is below the fold of each is seen; the
    /// windows between the four sizes; and one column, where a row opens
    /// in place as on a phone.
    @Test func nextAPageAndTheClockInTheirOtherStates() async throws {
        let app = try Self.fixture("today-next-full")
        let rows = PageColumn.entries(of: app.pane.next)
        let second = try #require(rows.dropFirst().first)
        let side = CGSize(width: 1180, height: 820)
        let duo = CGSize(width: 669, height: 951)
        // A page that was opened has the page column, with the way back to what stood there.
        try await both("arrangement-next-ipad-side-opened", size: side) { arranged(.next, app, path: [.openTasks], selected: second.id) }
        try await write("arrangement-next-ipad-side-project", arranged(.next, app, path: [.project("extapi")]), size: side)
        try await write("arrangement-next-duo-opened", arranged(.next, app, path: [.openTasks], selected: second.id), size: duo)
        // What opens in place still does, in its own column: a meeting on the clock, what looks done under Next.
        let meeting = app.pane.today.items.compactMap { item -> String? in
            if case let .meeting(row) = item, !row.off, row.tie == nil { "meeting:" + row.id } else { nil }
        }.first
        try await write(
            "arrangement-next-ipad-side-in-place", arranged(.next, app, opened: Set(["line:looksdone"] + (meeting.map { [$0] } ?? []))),
            size: CGSize(width: 1180, height: 1500))
        // Nothing in Next: the projects stand in the page column.
        let quiet = try Self.fixture("today-next-empty")
        try await both("arrangement-next-ipad-side-empty", size: side) { arranged(.next, quiet) }
        try await write("arrangement-next-duo-empty", arranged(.next, quiet), size: duo)
        // A meeting about to start stands above Next with Join, in the first column, and one that is near on
        // the evening's clock. And the close of the day, on the closing ground, where every card is dark
        // whatever the system's mode: the columns, a row selected, a page with its way back, and a conversation
        // over the clock.
        let premeet = try Self.fixture("today-premeet")
        try await write("arrangement-next-ipad-side-premeet", arranged(.next, premeet), size: side)
        try await write("arrangement-next-duo-premeet", arranged(.next, premeet), size: duo)
        try await write("arrangement-next-ipad-side-evening", arranged(.next, try Self.fixture("today-evening")), size: side)
        let closing = try Self.fixture("today-wrap")
        let later = PageColumn.entries(of: closing.pane.next).dropFirst().first?.id
        try await write("arrangement-next-ipad-side-closing", arranged(.next, closing, selected: later), size: side)
        try await write("arrangement-next-duo-closing", arranged(.next, closing, selected: later), size: duo)
        try await write("arrangement-next-ipad-side-closing-opened", arranged(.next, closing, path: [.openTasks]), size: side)
        if let door = closing.pane.composer.chat {
            try await write("arrangement-next-ipad-side-closing-conversation", arranged(.next, closing, asking: door), size: side)
        }
        // Each column to its end.
        try await both("arrangement-next-long-three", size: CGSize(width: 1180, height: 2300)) { arranged(.next, app, selected: second.id) }
        try await write("arrangement-next-long-two", arranged(.next, app, selected: second.id), size: CGSize(width: 820, height: 3000))
        // The windows between: a Duo opened flat, an iPad mini on its side, a 13-inch iPad both ways, an iPhone
        // on its side (too low for three, so the day and the page), and a Mac window wider than the columns.
        let between: [(String, CGSize)] = [
            ("duo-flat", CGSize(width: 951, height: 669)), ("ipad-mini-side", CGSize(width: 1133, height: 744)),
            ("ipad-13-upright", CGSize(width: 1032, height: 1376)), ("ipad-13-side", CGSize(width: 1376, height: 1032)),
            ("phone-side", CGSize(width: 956, height: 440)), ("mac-wide", CGSize(width: 1920, height: 1000)),
        ]
        for (name, size) in between {
            try await write("arrangement-next-\(name)", arranged(.next, app, selected: second.id), size: size)
        }
        let door = try #require(app.pane.composer.chat)
        try await write("arrangement-next-mac-wide-conversation", arranged(.next, app, asking: door), size: CGSize(width: 1920, height: 1000))
        // A Mac drawing the day smaller has three columns in a narrower window.
        try await write(
            "arrangement-next-mac-smallest", arranged(.next, app, selected: second.id).environment(\.sizes, PaneSizes(scale: TextSize.smallest.scale)),
            size: CGSize(width: 900, height: 760))
        // One column: the day alone, and a row opens in place.
        try await write("arrangement-next-phone", arranged(.next, app), size: CGSize(width: 393, height: 1500))
        try await write("arrangement-next-phone-row-open", arranged(.next, app, opened: [second.id]), size: CGSize(width: 393, height: 2300))
        try await write("arrangement-next-duo-closed", arranged(.next, app, selected: second.id), size: CGSize(width: 466, height: 678))
    }

    /// The day, a page, the conversation: what the app drew before there
    /// was a choice, at the same sizes. A row opens in place there, and a
    /// thing's conversation takes the place of the day's in its column.
    @Test func theDayAPageAndTheConversationDrawAtEverySize() async throws {
        let app = try Self.fixture("today-next-full")
        let rows = PageColumn.entries(of: app.pane.next)
        let third = try #require(rows.dropFirst(2).first)
        let thing = ChatDoor(scope: "task:example", agent: TodayKinds.assistant, name: try #require(app.pane.next.rows.dropFirst(2).first).row.title)
        for (name, size) in Self.arrangementSizes {
            try await both("arrangement-day-\(name)", size: size) { arranged(.day, app) }
            try await both("arrangement-day-\(name)-row-open", size: size) { arranged(.day, app, opened: [third.id]) }
            try await both("arrangement-day-\(name)-conversation", size: size) { arranged(.day, app, asking: thing) }
        }
    }

    /// The setting in Settings: one list of rows under its heading, with
    /// each arrangement chosen. Drawn on the Mac, as every picture is, so
    /// it is a Mac's form: at a phone's width, and at the width of the
    /// Settings window.
    @Test func theArrangementSettingDraws() async throws {
        let suite = "ArrangementGallery-\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        for chosen in Arrangement.allCases {
            defaults.set(chosen.rawValue, forKey: Arrangement.key)
            try await both("arrangement-setting-\(chosen.rawValue)", size: CGSize(width: 393, height: 380)) {
                Form { ArrangementSection(store: defaults) }.formStyle(.grouped)
            }
            try await write(
                "arrangement-setting-\(chosen.rawValue)-mac", Form { ArrangementSection(store: defaults) }.formStyle(.grouped),
                size: CGSize(width: 520, height: 320))
        }
    }
}
#endif
