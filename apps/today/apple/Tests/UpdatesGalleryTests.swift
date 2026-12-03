#if os(macOS)
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateScreens
import SubstrateUI
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// Updates, the part of the day for everything that came in since the
/// owner stopped, drawn by the views the app draws it with: the part under
/// its head with its three rows, a row opened in place as its own card, the
/// part with nothing new, and the page of every update; on a phone in
/// light and in dark, at the narrowest phone and at an accessibility text
/// size, and in the first column of three. From hand-made scenes
/// (`updates-…`) and from the core's own day (`updates-core-…`). They are
/// tests of `GalleryTests`, in a file of their own, so `mise run
/// apps:gallery` writes their pictures with the rest.
extension GalleryTests {
    private var gallery: GalleryTests { self }

    private static let narrow: CGFloat = 320

    /// The hand-made working day with another part of updates in it.
    private static func day(_ updates: UpdatesPresentation?, marked: Bool = false) -> TodayPresentation {
        var pane = HandScenes.focus(marked: marked)
        if !marked { pane.updates = updates }
        return HandScenes.app(pane)
    }

    /// The part under its head: three rows, one that may be the owner's,
    /// one with several new things and one on no project, which keeps the
    /// tile's room; the same with a project's name too long for its line;
    /// and with nothing new, its head alone.
    @Test func updatesDrawAsOneNamedPartOfTheDay() async throws {
        let app = Self.day(HandScenes.updates())
        try await gallery.both("updates-part") { DayScreen(app: app, showsDone: false) }
        let long = Self.day(HandScenes.updates(long: true))
        try await gallery.both("updates-part-long-name") { DayScreen(app: long, showsDone: false) }
        try await gallery.both("updates-part-head-alone") { DayScreen(app: Self.day(HandScenes.updatesRead), showsDone: false) }
        // With something marked urgent that waits: its project's row first, and the urgent pill the one thing its line ends with.
        try await gallery.both("updates-part-urgent") { DayScreen(app: Self.day(nil, marked: true), showsDone: false) }
        // At the narrowest phone a name gives way to what ends its line; at a large text size nothing is cut.
        let narrow = CGSize(width: Self.narrow, height: 900)
        try await gallery.write("updates-part-narrow", DayScreen(app: app, showsDone: false), size: narrow)
        try await gallery.write("updates-part-long-name-narrow", DayScreen(app: long, showsDone: false), size: narrow)
        try await gallery.both("updates-part-large-text", size: CGSize(width: 393, height: 2000)) {
            DayScreen(app: long, showsDone: false).environment(\.dynamicTypeSize, .accessibility2)
        }
    }

    /// A row opened in place: its own card on the row's place, with the
    /// project's new items and no other's and their links, the question of
    /// whose they are after them where it is about them all and under its
    /// item where it is one of them, then "Got it" and "Open the project".
    /// And a row that holds something marked urgent that waits.
    @Test func aRowOfUpdatesOpensInPlaceAsItsOwnCard() async throws {
        let app = Self.day(HandScenes.updates())
        let tall = CGSize(width: 393, height: 1500)
        try await gallery.both("updates-row-open", size: tall) { DayScreen(app: app, opened: ["update:security"], showsDone: false) }
        // The second row opened: the first stays a line over it, and the third a line under it.
        try await gallery.write("updates-row-open-second", DayScreen(app: app, opened: ["update:api"], showsDone: false), size: tall)
        try await gallery.write("updates-row-open-no-project", DayScreen(app: app, opened: ["update:unfiled"], showsDone: false), size: tall)
        // Answered: the choice stays, filled.
        var answered = HandScenes.updates()
        answered.rows[0] = HandScenes.securityUpdates(chosen: "no")
        try await gallery.write("updates-row-open-answered", DayScreen(app: Self.day(answered), opened: ["update:security"], showsDone: false), size: tall)
        // Where the question is one of the project's items, in that item's own sentence: the options under that
        // item and no question said. Here it is read, and listed last all the same, dimmed, under a new one.
        var asked = HandScenes.updates()
        asked.rows = [HandScenes.securityUpdates(), HandScenes.northfieldUpdates(), HandScenes.apiUpdates]
        try await gallery.both("updates-row-open-its-item", size: tall) { DayScreen(app: Self.day(asked), opened: ["update:northfield"], showsDone: false) }
        var chosen = asked
        chosen.rows[1] = HandScenes.northfieldUpdates(chosen: "take")
        try await gallery.write(
            "updates-row-open-its-item-taken", DayScreen(app: Self.day(chosen), opened: ["update:northfield"], showsDone: false), size: tall)
        // Something marked urgent that the assistant holds back: the first item of its project's row.
        try await gallery.both("updates-row-open-urgent", size: tall) {
            DayScreen(app: Self.day(nil, marked: true), opened: ["update:lantern"], showsDone: false)
        }
        let long = Self.day(HandScenes.updates(long: true))
        try await gallery.write(
            "updates-row-open-narrow", DayScreen(app: long, opened: ["update:security"], showsDone: false), size: CGSize(width: Self.narrow, height: 1700))
        try await gallery.both("updates-row-open-large-text", size: CGSize(width: 393, height: 3400)) {
            DayScreen(app: long, opened: ["update:security"], showsDone: false).environment(\.dynamicTypeSize, .accessibility2)
        }
    }

    /// The page behind the part's door: since when it holds and a source
    /// that has not synced, the three groups, a project that is read drawn
    /// quiet, the projects that had nothing and "Got it, all read"; rows
    /// opened, one whose question is one of its items, and a read row
    /// opened to its items, dimmed; and the page once all of it is read.
    @Test func thePageOfEveryUpdateDraws() async throws {
        let app = Self.day(HandScenes.updates())
        let tall = CGSize(width: 393, height: 1500)
        try await gallery.both("updates-page") { DayScreen(app: app, path: [.updates]) }
        try await gallery.both("updates-page-long", size: tall) { DayScreen(app: app, path: [.updates]) }
        let open = Set(["security", "northfield", "hiring"].map(UpdatesGroupView.openID))
        try await gallery.both("updates-page-open", size: CGSize(width: 393, height: 2900)) { DayScreen(app: app, path: [.updates], opened: open) }
        try await gallery.write(
            "updates-page-open-urgent", DayScreen(app: app, path: [.updates], opened: [UpdatesGroupView.openID("lantern")]),
            size: CGSize(width: 393, height: 2100))
        // All of it read: no button over nothing new, and the line that says when.
        var pages = HandScenes.pages
        pages[.updates] = .updates(HandScenes.updatesPageRead)
        var read = app
        read.pages = PageSource(fixed: pages)
        read.pane.updates = HandScenes.updatesRead
        try await gallery.both("updates-page-read") { DayScreen(app: read, path: [.updates], opened: [UpdatesGroupView.openID("hiring")]) }
        try await gallery.write(
            "updates-page-narrow", DayScreen(app: app, path: [.updates], opened: open), size: CGSize(width: Self.narrow, height: 3400))
        try await gallery.both("updates-page-large-text", size: CGSize(width: 393, height: 6600)) {
            DayScreen(app: app, path: [.updates], opened: open).environment(\.dynamicTypeSize, .accessibility2)
        }
    }

    /// The same part in a wide window: in the first column of three, after
    /// what stands above, with a row opened in place there, and the page
    /// of every update where every page opens; in two columns; and in the
    /// other arrangement, where the day is whole.
    @Test func updatesDrawInTheFirstColumnOfAWideWindow() async throws {
        let app = Self.day(HandScenes.updates())
        let side = CGSize(width: 1376, height: 1032)
        let upright = CGSize(width: 820, height: 1180)
        try await gallery.both("updates-columns-three", size: side) { arranged(.next, app) }
        try await gallery.both("updates-columns-three-row-open", size: side) { arranged(.next, app, opened: ["update:security"]) }
        try await gallery.both("updates-columns-three-page", size: side) {
            arranged(.next, app, path: [.updates], opened: [UpdatesGroupView.openID("security")])
        }
        try await gallery.write("updates-columns-three-mac", arranged(.next, app, opened: ["update:api"]), size: OffscreenDrawing.mac)
        try await gallery.both("updates-columns-two", size: upright) { arranged(.next, app, opened: ["update:security"]) }
        try await gallery.write("updates-columns-two-page", arranged(.next, app, path: [.updates]), size: upright)
        try await gallery.write("updates-columns-day-three", arranged(.day, app, path: [.updates], opened: ["update:security"]), size: side)
        try await gallery.write("updates-columns-three-urgent", arranged(.next, Self.day(nil, marked: true), opened: ["update:lantern"]), size: side)
    }

    /// From the core's own day: on waking, with nothing read, and with the
    /// two rows that may be the owner's opened, one whose question is one
    /// of its items and one whose question is about the project; at work,
    /// with a row opened; in the afternoon, with something marked urgent
    /// that waits; just after all of it was read, the part's head alone;
    /// and the page of every update, unread and at work.
    @Test func updatesDrawFromTheCoresOwnDay() async throws {
        func app(_ clock: String) -> TodayPresentation { TodayFixtures.present(TodayFixtures.state(at: clock), at: clock) }
        let tall = CGSize(width: 393, height: 1700)
        try await gallery.both("updates-core-waking") { DayScreen(app: app("07:05"), showsDone: false) }
        try await gallery.both("updates-core-waking-open", size: CGSize(width: 393, height: 2000)) {
            DayScreen(app: app("07:05"), opened: ["update:northfield", "update:security"], showsDone: false)
        }
        try await gallery.both("updates-core-working", size: tall) { DayScreen(app: app("11:30"), opened: ["update:security"], showsDone: false) }
        try await gallery.both("updates-core-urgent", size: tall) { DayScreen(app: app("16:35"), opened: ["update:lantern"], showsDone: false) }
        try await gallery.write("updates-core-read", DayScreen(app: app("08:30"), showsDone: false), size: OffscreenDrawing.phone)
        let rows = Set(["northfield", "security", "extapi", TodayKinds.unfiled].map(UpdatesGroupView.openID))
        try await gallery.both("updates-core-page-waking", size: CGSize(width: 393, height: 3500)) {
            DayScreen(app: app("07:05"), path: [.updates], opened: rows)
        }
        try await gallery.write(
            "updates-core-page-working", DayScreen(app: app("11:30"), path: [.updates], opened: rows), size: CGSize(width: 393, height: 3900))
        try await gallery.write("updates-core-page-read", DayScreen(app: app("08:30"), path: [.updates]), size: CGSize(width: 393, height: 1700))
        try await gallery.both("updates-core-columns-three", size: CGSize(width: 1376, height: 1032)) {
            arranged(.next, app("11:30"), opened: ["update:security"])
        }
    }
}
#endif
