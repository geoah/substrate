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

    /// "Plan the day" leads Next while today's plan is not saved: Next's
    /// first row, on the rows' surface, and none of the seven. On the
    /// morning that had the most above Next, on a phone in light and in
    /// dark, at the narrowest phone and at a large text size; in two
    /// columns and in three, where the plan stands in the page column
    /// while nothing is selected; and on a cold open, where Next still
    /// says it is reading under the plan's row.
    @Test func planTheDayLeadsNextWhileThePlanIsNotSaved() async throws {
        let morning = Self.heaviestMorning()
        #expect(morning.pane.next.plan?.title == "Plan the day" && morning.pane.next.rows.count == 7)
        #expect(!morning.pane.above.contains { $0.id == "row:plan" } && morning.pane.items.filter { $0.id == "row:plan" }.count == 1)
        try await gallery.both("parts-plan-leads-phone") { DayScreen(app: morning) }
        try await gallery.write("parts-plan-leads-narrow", DayScreen(app: morning), size: CGSize(width: 320, height: 852))
        try await gallery.write(
            "parts-plan-leads-large-text", DayScreen(app: morning).environment(\.dynamicTypeSize, .accessibility2), size: CGSize(width: 393, height: 1500))
        for (name, size) in Self.nextSizes.dropFirst() {
            try await gallery.both("parts-plan-leads-\(name)", size: size) { DayScreen(app: morning).environment(\.arrangement, .next) }
        }
        var cold = TodayFixtures.state(at: "07:05")
        cold.linked.phase = .reading
        cold.linked.cursor = nil
        cold.linked.records = cold.linked.records.filter { $0.value.kind != TodayKinds.log && $0.value.kind != TodayKinds.task }
        try await gallery.write("parts-plan-leads-cold-open", DayScreen(app: TodayFixtures.present(cold, at: "07:05")))
    }

    /// A morning of the heavy day on which a task waits on someone, a
    /// session runs and ten suggested tasks wait for an answer.
    static func morningWithBothLines() -> TodayPresentation {
        TodayFixtures.present(
            TodayFixtures.state(at: "08:20") { state in
                TodayFixtures.heavy(&state)
                TodayFixtures.starts(&state)
            }, at: "08:20")
    }

    /// "Not with you now" and "Suggested tasks" are no lines of the day:
    /// they are the first lines of the page of every open task, over its
    /// field, each opening its own page. On a phone in light and in dark,
    /// the whole page drawn long, at the narrowest phone and at a large
    /// text size; in the page column of a wide window; and the page of a
    /// day that has neither, which starts as it did.
    @Test func thePageOfEveryOpenTaskLeadsWithItsTwoLines() async throws {
        let morning = Self.morningWithBothLines()
        guard case let .openTasks(page) = morning.page(.openTasks) else { return #expect(Bool(false), "the page of every open task") }
        #expect(page.lines.map(\.id) == ["notwithyou", "suggested"] && morning.pane.next.lines.allSatisfy { $0.id == "looksdone" })
        try await gallery.both("parts-tasks-lines-phone") { DayScreen(app: morning, path: [.openTasks]) }
        try await gallery.write("parts-tasks-lines-long", DayScreen(app: morning, path: [.openTasks]), size: CGSize(width: 393, height: 2400))
        try await gallery.write("parts-tasks-lines-narrow", DayScreen(app: morning, path: [.openTasks]), size: CGSize(width: 320, height: 852))
        try await gallery.write(
            "parts-tasks-lines-large-text", DayScreen(app: morning, path: [.openTasks]).environment(\.dynamicTypeSize, .accessibility2),
            size: CGSize(width: 393, height: 1500))
        for (name, size) in Self.nextSizes.dropFirst() {
            try await gallery.both("parts-tasks-lines-\(name)", size: size) {
                DayScreen(app: morning, path: [.openTasks]).environment(\.arrangement, .next)
            }
        }
        // Neither has anything: the page starts with its field, as before.
        let plain = try Self.fixture("today-next-full")
        guard case let .openTasks(bare) = plain.page(.openTasks) else { return #expect(Bool(false)) }
        #expect(bare.lines.isEmpty)
        try await gallery.write("parts-tasks-no-lines-phone", DayScreen(app: plain, path: [.openTasks]))
        // The day itself, with neither line under Next.
        try await gallery.both("parts-tasks-lines-day-phone", size: CGSize(width: 393, height: 1900)) { DayScreen(app: morning) }
    }
}
#endif
