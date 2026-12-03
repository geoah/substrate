#if os(macOS)
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateUI
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// One row for a task, everywhere (the interface review's decisions on
/// rows and cards), drawn from the core's own invented day: a long project
/// name beside a button, a row on no project, an opened row with its tick,
/// the suggested tasks' page with a row closed, opened and answered from
/// its tick and its menu, what looks done and what is not with the owner
/// under long names, a wide row, and a direct message's "Since then". They
/// are tests of `GalleryTests`, in a file of their own, so `mise run
/// apps:gallery` writes their pictures with the rest.
extension GalleryTests {
    private var gallery: GalleryTests { self }

    /// A name long enough to need cutting on a phone, and a task's name
    /// that runs to more than two lines.
    static let longProject = "Customer onboarding and partner integrations"
    static let longTask = "Agree with the three regional leads which of the onboarding steps can be dropped before the partner integrations go live in January"

    /// The day where each thing starts, with Lantern under a long name:
    /// its rows end their project's line with Answer and Open.
    static func longNames(_ clock: String = "11:30", _ more: @escaping (inout TodayApp.State) -> Void = { _ in }) -> TodayPresentation {
        startDay(clock) { state in
            TodayFixtures.starts(&state)
            state.linked.records[RecordFold.key(TodayKinds.list, "lantern")]?.properties["name"] = .string(longProject)
            state.linked.records[RecordFold.key(TodayKinds.task, "s-capacity")]?.properties["name"] = .string(longTask)
            more(&state)
        }
    }

    /// A project's name too long for its line is cut at its end where a
    /// button ends that line, and never wrapped beside the button: on a
    /// phone, at the narrowest phone, and in a column of a phone's width.
    /// On a row wide enough the project, the reason and the button share
    /// one line where they fit, and are the same two lines where they do
    /// not.
    @Test func aLongProjectNameIsCutBeforeItWrapsBesideAButton() async throws {
        let day = Self.longNames()
        #expect(day.pane.next.rows.contains { $0.row.project?.name == Self.longProject && $0.row.step != nil })
        try await everySize("rows-long-project", height: 1700, wide: 500) { DayScreen(app: day, showsDone: false) }
        try await gallery.write("rows-long-project-narrow", DayScreen(app: day, showsDone: false), size: CGSize(width: 320, height: 1900))
        try await gallery.write(
            "rows-long-project-large-text", DayScreen(app: day, showsDone: false).environment(\.dynamicTypeSize, .accessibility2),
            size: CGSize(width: 393, height: 2800))
        // Beside the page column: a column of a phone's width on an iPad on its side, and a wide one on a Mac.
        for (name, size) in [
            ("ipad-side", CGSize(width: 1180, height: 820)), ("ipad-13-side", CGSize(width: 1376, height: 1032)),
            ("mac-wide", CGSize(width: 1800, height: 1000)),
        ] {
            try await gallery.both("rows-long-project-columns-\(name)", size: size) {
                DayScreen(app: day, showsDone: false).environment(\.arrangement, .next)
            }
        }
    }

    /// An opened row keeps what finishes it: its tick ends its title's
    /// first line, with the button that closes the row beside it, and no
    /// "Done" stands at the card's foot. The tick while it counts, on the
    /// opened row; and the task's own page, whose title ends with the same
    /// tick.
    @Test func anOpenedRowKeepsItsTick() async throws {
        let day = Self.startDay()
        try await everySize("rows-opened-row", height: 2300, wide: 900) { DayScreen(app: day, opened: ["row:task:s-contract"], showsDone: false) }
        let began = Date(timeIntervalSince1970: 1_800_000_000)
        for (phase, after) in [("counting", 1.2), ("counted", 4.0)] {
            try await gallery.write(
                "rows-opened-row-ticked-\(phase)",
                DayScreen(
                    app: day, opened: ["row:task:s-contract"], showsDone: false, finishing: ([.done("s-contract")], began, began.addingTimeInterval(after))),
                size: CGSize(width: 393, height: 2300))
        }
        try await everySize("rows-task-page", height: 1500, wide: 500) { DayScreen(app: day, path: [.task("s-contract")]) }
        try await gallery.write(
            "rows-task-page-ticked-counting",
            DayScreen(app: day, path: [.task("s-contract")], finishing: ([.done("s-contract")], began, began.addingTimeInterval(1.2))),
            size: CGSize(width: 393, height: 1500))
    }

    /// The suggested tasks' page with a suggestion's row closed and opened:
    /// the assistant's mark, its project while every project is listed, its
    /// tick, and opened its tick with the button that closes it. One ticked
    /// and one closed from its menu, each waiting in its tick's place, the
    /// second saying which choice waits. Narrowed to one project, the rows
    /// do not say it again.
    @Test func theSuggestedTasksPageDrawsASuggestionAsATasksRow() async throws {
        let morning = TodayFixtures.present(TodayFixtures.state(at: "08:30"), at: "08:30")
        guard case let .suggested(page) = morning.page(.suggested) else { return #expect(Bool(false)) }
        let first = try #require(page.items.first { $0.tick != nil })
        let second = try #require(page.items.dropFirst().first { $0.tick != nil })
        try await everySize("rows-suggested-page", height: 2600, wide: 1200) { DayScreen(app: morning, path: [.suggested]) }
        try await everySize("rows-suggested-page-row-open", height: 3400, wide: 1800) {
            DayScreen(app: morning, path: [.suggested], opened: [SuggestedRowView.openID(first.id)])
        }
        let began = Date(timeIntervalSince1970: 1_800_000_000)
        for (phase, after) in [("counting", 1.2), ("counted", 4.0)] {
            try await gallery.write(
                "rows-suggested-page-finishing-\(phase)",
                DayScreen(
                    app: morning, path: [.suggested],
                    finishing: ([.done(first.id), .row(task: second.id, .wontDo)], began, began.addingTimeInterval(after))),
                size: CGSize(width: 393, height: 2600))
        }
        let list = try #require(page.items.compactMap(\.project).first?.id)
        let narrowed = TodayFixtures.present(TodayFixtures.state(at: "08:30") { $0.drafts.filters.suggested = list }, at: "08:30")
        try await gallery.both("rows-suggested-page-narrowed", size: CGSize(width: 393, height: 1500)) { DayScreen(app: narrowed, path: [.suggested]) }
        try await gallery.write("rows-suggested-page-narrow", DayScreen(app: morning, path: [.suggested]), size: CGSize(width: 320, height: 3000))
    }

    /// What looks done and what is not with the owner, under long names:
    /// each a task's row, with its project's line cut before "Still open"
    /// and "Give it to me". What looks done opened in place: all of its
    /// title and of why, the line quoted, and what shows it with both ways
    /// out.
    @Test func whatLooksDoneAndWhatIsNotWithTheOwnerDrawUnderLongNames() async throws {
        let settled = TodayFixtures.present(
            TodayFixtures.state(at: "11:30") { state in
                TodayFixtures.settled(&state)
                for (key, record) in state.linked.records where record.kind == TodayKinds.task && record.id == "d-quota" {
                    state.linked.records[key]?.properties["name"] = .string(Self.longTask)
                    if let list = record["list"]?.referenceID {
                        state.linked.records[RecordFold.key(TodayKinds.list, list)]?.properties["name"] = .string(Self.longProject)
                    }
                }
            }, at: "11:30")
        try await everySize("rows-looks-done-long", height: 2600, wide: 1300) { DayScreen(app: settled, opened: ["line:looksdone"], showsDone: false) }
        try await everySize("rows-looks-done-long-open", height: 2900, wide: 1500) {
            DayScreen(app: settled, opened: ["line:looksdone", LooksDoneRowView.openID("d-quota")], showsDone: false)
        }
        try await gallery.write(
            "rows-looks-done-long-narrow", DayScreen(app: settled, opened: ["line:looksdone", LooksDoneRowView.openID("d-quota")], showsDone: false),
            size: CGSize(width: 320, height: 3200))
        let away = Self.longNames()
        try await everySize("rows-not-with-you-long", height: 1300, wide: 200) { DayScreen(app: away, path: [.notWithYou]) }
        try await gallery.write("rows-not-with-you-long-narrow", DayScreen(app: away, path: [.notWithYou]), size: CGSize(width: 320, height: 1500))
    }

    /// A direct message's "Since then": what was said up to the owner's
    /// own first reply, and the rest behind one line, closed and opened.
    @Test func aDirectMessagesSinceThenFoldsWhatFollowsTheOwnersReply() async throws {
        func said(_ clock: String, day: Int = 0, _ text: String, mine: Bool = false) -> ThreadMessage {
            ThreadMessage(
                ts: TodayFixtures.slackTS(clock, day: day), at: TodayFixtures.at(clock, day: day), name: mine ? "You" : "Lena Fischer", mine: mine, text: text)
        }
        let app = Self.startDay { state in
            TodayFixtures.starts(&state)
            var draft = ReplyDraft()
            draft.shown = [
                said("19:20", day: -1, "No rush tonight. Tomorrow morning is fine."),
                said("19:31", day: -1, "I will know after the soak test. We have a call later today.", mine: true),
                said("19:40", day: -1, "Good. Unrelated: are you in on Friday?"), said("19:41", day: -1, "Yes, all day.", mine: true),
                said("08:15", "Lunch then? The place by the canal."), said("08:20", "Noon works.", mine: true),
                said("09:02", "The pilot group asked again. Do you know yet?"),
            ]
            draft.readAt = TodayFixtures.at("11:29")
            state.starts.replies["s-pilot"] = draft
        }
        try await everySize("rows-since-folded", height: 1900, wide: 900) { DayScreen(app: app, path: [.task("s-pilot")]) }
        try await gallery.both("rows-since-open", size: CGSize(width: 393, height: 2300)) {
            DayScreen(app: app, path: [.task("s-pilot")], opened: [ReplySinceView.moreID("s-pilot")])
        }
    }

    /// "Bad suggestion", picked on a suggested task's opened row: its
    /// field, what is said under it and its Save are one part of the card.
    @Test func theFieldUnderBadSuggestionStandsWithItsSave() async throws {
        let picked = TodayFixtures.present(TodayFixtures.state(at: "08:20") { $0.drafts.suggested["t-stefan"] = .other }, at: "08:20")
        try await gallery.both("rows-bad-suggestion-row", size: CGSize(width: 393, height: 2500)) {
            DayScreen(app: picked, opened: ["row:heard:t-stefan"], showsDone: false)
        }
        try await gallery.write("rows-bad-suggestion-page", DayScreen(app: picked, path: [.task("t-stefan")]), size: CGSize(width: 393, height: 1900))
    }

    /// The priorities' page with a project inside others: its own name with
    /// the row's width, where it is under it, and no "Remove" on any row.
    /// And the list of projects with a long name inside another: its count
    /// stays at the end of the name's first line.
    @Test func thePrioritiesAndTheProjectsKeepTheirNamesWidth() async throws {
        let nested = TodayFixtures.state(at: "11:30") { state in
            state.linked.records[RecordFold.key(TodayKinds.list, "appliances")]?.properties["priority"] = "high"
            state.linked.records[RecordFold.key(TodayKinds.list, "appliances")]?.properties["name"] = .string(Self.longProject)
            state.drafts.filters.projects = .all
        }
        let app = TodayFixtures.present(nested, at: "11:30")
        try await gallery.both("rows-priorities-paths", size: CGSize(width: 393, height: 1700)) { DayScreen(app: app, path: [.priorities]) }
        try await gallery.write(
            "rows-priorities-flag-open", DayScreen(app: app, path: [.priorities], opened: ["priority:appliances"]), size: CGSize(width: 393, height: 2000))
        try await gallery.write("rows-priorities-narrow", DayScreen(app: app, path: [.priorities]), size: CGSize(width: 320, height: 1900))
        try await gallery.both("rows-projects-long-name", size: CGSize(width: 393, height: 1900)) { DayScreen(app: app, path: [.projects], folded: []) }
        try await gallery.write("rows-projects-long-name-narrow", DayScreen(app: app, path: [.projects], folded: []), size: CGSize(width: 320, height: 2100))
    }
}
#endif
