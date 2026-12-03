#if os(macOS)
import AppKit
import SubstrateUI
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// The day in its named parts (the third round of the product review), and
/// the pages that took what left the day, drawn by the views the app draws
/// them with. They are tests of `GalleryTests`, in a file of their own, so
/// `mise run apps:gallery` writes their pictures with the rest (`parts-…`).
extension GalleryTests {
    private var gallery: GalleryTests { self }

    /// The priorities are no card of the day: the list of projects has the
    /// way to them as its first line, over its field. With nothing
    /// suggested, and in the morning, where the assistant suggests a change
    /// of flag and its mark leads the line; on a phone in light and in
    /// dark, at the narrowest phone and at a large text size; and beside
    /// the day in a wide window, where no page is open.
    @Test func theListOfProjectsLeadsWithTheWayToThePriorities() async throws {
        let working = try Self.fixture("today-working")
        let morning = try Self.fixture("today-catchup")
        guard case let .projects(plain) = working.page(.projects), case let .projects(suggested) = morning.page(.projects) else {
            return #expect(Bool(false), "the list of projects")
        }
        #expect(plain.priorities?.title == "Priorities, 7" && plain.priorities?.glyph == .edit)
        #expect(suggested.priorities?.title == "Priorities, 6" && suggested.priorities?.glyph == .moss)
        try await gallery.both("parts-projects-phone") { DayScreen(app: working, path: [.projects]) }
        try await gallery.both("parts-projects-suggested-phone") { DayScreen(app: morning, path: [.projects]) }
        try await gallery.write("parts-projects-narrow", DayScreen(app: working, path: [.projects]), size: CGSize(width: 320, height: 852))
        try await gallery.write(
            "parts-projects-large-text", DayScreen(app: morning, path: [.projects]).environment(\.dynamicTypeSize, .accessibility2),
            size: CGSize(width: 393, height: 1500))
        // Beside the day, where nothing is open: the list of projects stands in the column, its first line with it.
        for (name, size) in Self.nextSizes.dropFirst(2) {
            try await gallery.both("parts-projects-beside-\(name)", size: size) { DayScreen(app: working) }
        }
    }

    /// Next's head: its name, and at the end of the name's line the door
    /// to every open task, which says how many there are. Over seven rows
    /// of eighty, and over "Nothing needs you now" on a quiet day, where
    /// three tasks are open that no rule names; on a phone in light and
    /// in dark, at the narrowest phone and at a large text size.
    @Test func nextsHeadHasTheDoorToEveryOpenTask() async throws {
        let full = try Self.fixture("today-next-full")
        let quiet = try Self.fixture("today-next-empty")
        #expect(full.pane.next.door?.title == "All tasks, 80" && quiet.pane.next.door?.title == "All tasks, 3")
        #expect(quiet.pane.next.rows.isEmpty && quiet.pane.next.empty == "Nothing needs you now")
        try await gallery.both("parts-next-head-phone") { DayScreen(app: full) }
        try await gallery.both("parts-next-head-quiet-phone") { DayScreen(app: quiet) }
        try await gallery.write("parts-next-head-narrow", DayScreen(app: full), size: CGSize(width: 320, height: 852))
        try await gallery.write(
            "parts-next-head-large-text", DayScreen(app: full).environment(\.dynamicTypeSize, .accessibility2), size: CGSize(width: 393, height: 1500))
    }
}
#endif
