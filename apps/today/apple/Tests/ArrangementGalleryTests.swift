#if os(macOS)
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
    func arranged(
        _ arrangement: Arrangement, _ app: TodayPresentation, path: [TodayRoute] = [], opened: Set<String> = [], selected: String? = nil,
        asking: ChatDoor? = nil
    ) -> some View {
        DayScreen(app: app, path: path, opened: opened, showsDone: false, selected: selected, asking: asking)
            .environment(\.chatScreen, arrangement == .next ? Self.conversationOverAColumn : Self.conversationStandIn)
            .environment(\.chatColumn, true)
            .environment(\.arrangement, arrangement)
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
        let meeting = app.pane.clock.compactMap { item -> String? in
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
