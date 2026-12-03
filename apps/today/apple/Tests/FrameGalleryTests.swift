#if os(macOS)
import SubstrateUI
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// The frame of the day in the states the other galleries do not reach:
/// the line that says Next holds more, closed and opened, in one column
/// and beside the page column; and the one field to the assistant. They
/// are tests of `GalleryTests`, in a file of their own, so
/// `mise run apps:gallery` writes their pictures with the rest.
extension GalleryTests {
    /// Next where more things have a reason to be in it than it has rows.
    /// The morning of the invented day has three behind its line, a
    /// suggested task and two the owner took on; the full day has twelve.
    ///
    /// Closed, the line stands directly under the seventh row on the rows'
    /// own surface, and the lines that stand for more follow apart from
    /// it. Opened, what it holds are rows of the same list. Beside the
    /// page column a row behind the line is selected as any row of Next
    /// is, with its page beside it; in the other arrangement it opens in
    /// place.
    @Test func theLineThatSaysNextHoldsMoreDraws() async throws {
        let morning = try Self.fixture("today-catchup")
        let full = try Self.fixture("today-next-full")
        let more = try #require(morning.pane.next.more)
        #expect(more.title == "More that needs you, 3" && full.pane.next.more?.rows.count == 12)
        let behind = "row:" + (try #require(more.rows.last)).row.id
        let open: Set<String> = [PanePlace.moreID]

        // One column, drawn long so the whole of Next is seen.
        let long = CGSize(width: 393, height: 1800)
        try await both("frame-more-phone", size: long) { DayScreen(app: morning) }
        try await both("frame-more-phone-open", size: CGSize(width: 393, height: 2100)) { DayScreen(app: morning, opened: open) }
        try await write("frame-more-phone-open-row", DayScreen(app: morning, opened: open.union([behind])), size: CGSize(width: 393, height: 2600))
        try await write("frame-more-phone-full-open", DayScreen(app: full, opened: open), size: CGSize(width: 393, height: 3000))
        try await write("frame-more-narrow-open", DayScreen(app: morning, opened: open), size: CGSize(width: 320, height: 2300))
        try await write(
            "frame-more-large-text-open", DayScreen(app: morning, opened: open).environment(\.dynamicTypeSize, .accessibility2),
            size: CGSize(width: 393, height: 3600))

        // Beside the page column, drawn taller, down to what is behind the line.
        for (name, size) in Self.arrangementSizes {
            let tall = CGSize(width: size.width, height: size.height + 700)
            try await write("frame-more-\(name)", arranged(.next, morning), size: tall)
            try await both("frame-more-\(name)-selected", size: tall) { arranged(.next, morning, opened: open, selected: behind) }
        }
        let side = CGSize(width: 1180, height: 1520)
        try await both("frame-more-day-ipad-side-open", size: side) { arranged(.day, morning, opened: open) }
        try await write("frame-more-day-ipad-side-page", arranged(.day, morning, path: [.task("t-passport")], opened: open), size: side)
    }

    /// The field to the assistant at each size, with the control that
    /// leads it: the conversation's, on every device, whether or not the
    /// drawing has a conversation's screen to open. And the default
    /// arrangement with the conversation's card open, where the day's own
    /// field has stepped aside and the card's is the one field.
    @Test func theOneFieldToTheAssistantDraws() async throws {
        let app = Self.startDay()
        let door = try #require(app.pane.composer.chat)
        // No conversation's screen in the drawing, as a phone's gallery has none.
        try await both("frame-field-phone", size: OffscreenDrawing.phone) { DayScreen(app: app) }
        try await write("frame-field-phone-page", DayScreen(app: app, path: [.openTasks]), size: OffscreenDrawing.phone)
        for (name, size) in Self.arrangementSizes {
            try await write("frame-field-\(name)", arranged(.next, app), size: size)
            try await both("frame-field-\(name)-conversation", size: size) { arranged(.next, app, asking: door) }
        }
    }
}
#endif
