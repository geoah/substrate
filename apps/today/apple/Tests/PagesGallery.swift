#if os(macOS)
import SubstrateScreens
import SubstrateUI
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// The pages under the loads they must hold (`TodayFixtures.pages`): the
/// suggested tasks with seventy to answer and with four, the list of
/// projects with thirty and each of its filters, a project with a long
/// description and thirty tasks, an empty one, and a task's page. Each at
/// an iPhone's size, an iPad's and a Mac's, in light and in dark, and drawn
/// long at the iPhone's width, so what is below the first screen is seen
/// too.
extension GalleryTests {
    static let pageScenes = Dictionary(uniqueKeysWithValues: TodayFixtures.pages.map { ($0.name, $0.app) })

    static func pages(_ name: String) throws -> TodayPresentation {
        try #require(pageScenes["today-pages-" + name])
    }

    /// One page, as the day's screen draws it over its route.
    struct PageDrawing {
        var app: TodayPresentation
        var route: TodayRoute
        var opened: Set<String> = []
        var folded: Set<String> = []

        @MainActor var screen: some View { DayScreen(app: app, path: [route], opened: opened, folded: folded) }
    }

    /// The first screen of a page on an iPhone, and the whole of it drawn
    /// `long`, both in light and in dark.
    func phone(_ name: String, _ page: PageDrawing, long: CGFloat) async throws {
        try await both("pages-\(name)") { page.screen }
        try await both("pages-long-\(name)", size: CGSize(width: Self.phone.width, height: long)) { page.screen }
    }

    /// The same beside the day on an iPad and on a Mac, in light and in
    /// dark, and the whole of it drawn `long` at their width.
    func wide(_ name: String, _ page: PageDrawing, long: CGFloat) async throws {
        try await both("pages-ipad-\(name)", size: Self.pad) { page.screen }
        try await both("pages-mac-\(name)", size: OffscreenDrawing.mac) { page.screen }
        try await write("pages-wide-long-\(name)", page.screen, size: CGSize(width: Self.pad.width, height: long))
    }

    // MARK: The suggested tasks

    /// Seventy suggestions: a row each in the groups they are answered
    /// in, the last group closed, and one Save fixed at the bottom. Then a
    /// row opened in place, the last group opened, the filter opened, the
    /// page narrowed to a project, and answers chosen.
    @Test func theSuggestedTasksDrawWithSeventy() async throws {
        let many = PageDrawing(app: try Self.pages("suggested-many"), route: .suggested)
        try await phone("suggested-many", many, long: 6400)
        try await wide("suggested-many", many, long: 5600)
        // Two rows opened in place: one someone waits for, and one Moss is not sure of, with what it rests on.
        var open = many
        open.opened = [SuggestedRowView.openID("g-02"), SuggestedRowView.openID("g-31")]
        try await both("pages-long-suggested-many-rows-open", size: CGSize(width: 393, height: 7400)) { open.screen }
        try await write("pages-ipad-suggested-many-rows-open", open.screen, size: CGSize(width: Self.pad.width, height: 1500))
        // What Moss would drop, opened: its rows, and the button that takes its answer for them.
        var dropped = many
        dropped.opened = ["suggested:dropped", SuggestedRowView.openID("g-58")]
        try await both("pages-long-suggested-many-dropped-open", size: CGSize(width: 393, height: 8200)) { dropped.screen }
        // The filter, opened in place as one list.
        var filter = many
        filter.opened = [SuggestedPageView.filterID]
        try await both("pages-suggested-many-filter", size: CGSize(width: 393, height: 1500)) { filter.screen }
        try await write("pages-ipad-suggested-many-filter", filter.screen, size: CGSize(width: Self.pad.width, height: 1500))
        // Narrowed to one project, as a project's page opens it.
        let narrowed = PageDrawing(app: try Self.pages("suggested-project"), route: .suggested)
        try await both("pages-long-suggested-project", size: CGSize(width: 393, height: 2400)) { narrowed.screen }
        // Answers chosen: each said on its row, and the Save says how many it writes.
        let chosen = PageDrawing(app: try Self.pages("suggested-chosen"), route: .suggested)
        try await phone("suggested-chosen", chosen, long: 3200)
        try await both("pages-ipad-suggested-chosen", size: Self.pad) { chosen.screen }
        // At the narrowest phone and at a large text size, no word of a row is cut.
        try await write("pages-narrow-suggested-many", open.screen, size: CGSize(width: 320, height: 3000))
        try await write(
            "pages-large-text-suggested-many", open.screen.environment(\.dynamicTypeSize, .accessibility2), size: CGSize(width: 393, height: 4200))
    }

    /// Four suggestions: the same page with little on it, closed and
    /// with every row opened.
    @Test func theSuggestedTasksDrawWithFour() async throws {
        let few = PageDrawing(app: try Self.pages("suggested-few"), route: .suggested)
        try await phone("suggested-few", few, long: 1500)
        try await wide("suggested-few", few, long: 1500)
        var open = few
        open.opened = Set(["f-lena", "f-notes", "f-adapter", "f-status"].map(SuggestedRowView.openID))
        try await both("pages-long-suggested-few-open", size: CGSize(width: 393, height: 4200)) { open.screen }
        try await write("pages-ipad-suggested-few-open", open.screen, size: CGSize(width: Self.pad.width, height: 3200))
    }

    // MARK: Projects

    /// Thirty projects, some inside others: what needs the owner first,
    /// then each filter, the filter's list opened, a branch folded, and
    /// what is typed in the search field narrowing the list.
    @Test func theProjectsDrawWithThirty() async throws {
        let needs = PageDrawing(app: try Self.pages("projects"), route: .projects)
        try await phone("projects", needs, long: 2200)
        try await wide("projects", needs, long: 2200)
        var filter = needs
        filter.opened = [ProjectsPageView.filterID]
        try await both("pages-projects-filter", size: CGSize(width: 393, height: 1500)) { filter.screen }
        for name in ["open", "flagged", "all", "closed"] {
            let page = PageDrawing(app: try Self.pages("projects-\(name)"), route: .projects)
            try await both("pages-long-projects-\(name)", size: CGSize(width: 393, height: 3400)) { page.screen }
            try await write("pages-wide-long-projects-\(name)", page.screen, size: CGSize(width: Self.pad.width, height: 3000))
        }
        var all = PageDrawing(app: try Self.pages("projects-all"), route: .projects)
        try await write("pages-narrow-projects-all", all.screen, size: CGSize(width: 320, height: 3600))
        try await write(
            "pages-large-text-projects-all", all.screen.environment(\.dynamicTypeSize, .accessibility2), size: CGSize(width: 393, height: 6400))
        // A branch folded away: how many it holds is said beside its arrow.
        all.folded = ["project:reflection"]
        try await both("pages-long-projects-all-folded", size: CGSize(width: 393, height: 3000)) { all.screen }
        // What is typed narrows the list, whatever the filter: the page's own view, with its words typed.
        guard case let .projects(page) = all.app.page(.projects) else {
            Issue.record("The projects' page is not the list of projects")
            return
        }
        for (name, typed) in [("re", "re"), ("words", "plan help"), ("none", "zebra")] {
            try await both("pages-projects-search-\(name)", size: CGSize(width: 393, height: 1500)) {
                ComponentSheets.Sheet {
                    VStack(alignment: .leading, spacing: 12) { ProjectsPageView(page: page, typed: typed) }.card()
                }
            }
        }
    }

    // MARK: A project

    /// A project with a description of 1,500 words and thirty open tasks:
    /// its page closed, the description opened, each line under the tasks
    /// opened, its flag's options, its filter, and what is done. Then one
    /// that holds projects, an empty one, and a closed one with open work.
    @Test func aProjectDrawsWithALongDescriptionAndThirtyTasks() async throws {
        let app = try Self.pages("projects")
        let id = "applications"
        let project = PageDrawing(app: app, route: .project(id))
        try await phone("project-long", project, long: 2400)
        try await wide("project-long", project, long: 2000)
        // "Show all" opens the whole description in place.
        var described = project
        described.opened = ["summary:" + id]
        try await both("pages-long-project-long-described", size: CGSize(width: 393, height: 9000)) { described.screen }
        try await write("pages-wide-long-project-long-described", described.screen, size: CGSize(width: Self.pad.width, height: 7000))
        // Each line under the tasks opened in place: the tasks past the first ten, the projects inside, what happened.
        var lines = project
        lines.opened = ["project:more:" + id, "project:inside:" + id, "project:happened:" + id]
        try await both("pages-long-project-long-lines-open", size: CGSize(width: 393, height: 5600)) { lines.screen }
        try await write("pages-wide-long-project-long-lines-open", lines.screen, size: CGSize(width: Self.pad.width, height: 4600))
        // The flag's three options, opened from the bar, and the tasks' filter opened in place.
        var flag = project
        flag.opened = [ProjectPageView.flagID(id)]
        try await both("pages-project-long-flag", size: CGSize(width: 393, height: 1300)) { flag.screen }
        var filter = project
        filter.opened = ["door:project:\(id):tasks"]
        try await both("pages-project-long-filter", size: CGSize(width: 393, height: 1500)) { filter.screen }
        let done = PageDrawing(app: try Self.pages("project-done"), route: .project(id))
        try await both("pages-long-project-long-done", size: CGSize(width: 393, height: 2000)) { done.screen }
        try await write("pages-narrow-project-long", lines.screen, size: CGSize(width: 320, height: 6400))
        try await write(
            "pages-large-text-project-long", project.screen.environment(\.dynamicTypeSize, .accessibility2), size: CGSize(width: 393, height: 5200))
        // A project that holds projects, with them opened.
        var holds = PageDrawing(app: app, route: .project("reflection"))
        try await phone("project-holds", holds, long: 1600)
        holds.opened = ["project:inside:reflection", "project:happened:reflection"]
        try await both("pages-long-project-holds-open", size: CGSize(width: 393, height: 2200)) { holds.screen }
        // An empty project draws its name and one sentence, and no heading over nothing.
        let empty = PageDrawing(app: app, route: .project("trip"))
        try await phone("project-empty", empty, long: 1000)
        try await wide("project-empty", empty, long: 1000)
        // A closed project that still holds open tasks.
        let closed = PageDrawing(app: app, route: .project("officemove"))
        try await both("pages-long-project-closed", size: CGSize(width: 393, height: 1200)) { closed.screen }
        // A project a meeting of today is tied to by a task of it: one line, closed and opened in place.
        var meets = PageDrawing(app: try Self.fixture("today-working"), route: .project("euai"))
        try await both("pages-long-project-meetings", size: CGSize(width: 393, height: 1300)) { meets.screen }
        meets.opened = [ProjectPageView.meetingsID("euai")]
        try await both("pages-long-project-meetings-open", size: CGSize(width: 393, height: 1300)) { meets.screen }
    }

    // MARK: A task, a person, a meeting

    /// A task's page: one that is on today, with "When" closed and opened
    /// to real dates, and one with no day yet. And a person's page and a
    /// meeting's, where the assistant is one line that opens its
    /// conversation.
    @Test func aTasksPageDrawsWithRealDates() async throws {
        let app = try Self.pages("projects")
        let today = PageDrawing(app: app, route: .task("a-09"))
        try await phone("task-today", today, long: 1500)
        try await wide("task-today", today, long: 1500)
        var when = today
        when.opened = ["door:page:a-09:when"]
        try await both("pages-long-task-today-when", size: CGSize(width: 393, height: 2000)) { when.screen }
        try await write("pages-ipad-task-today-when", when.screen, size: CGSize(width: Self.pad.width, height: 1700))
        var later = PageDrawing(app: app, route: .task("a-13"))
        try await both("pages-long-task-no-day", size: CGSize(width: 393, height: 1500)) { later.screen }
        later.opened = ["door:page:a-13:when"]
        try await both("pages-long-task-no-day-when", size: CGSize(width: 393, height: 2000)) { later.screen }
        // A task with steps: each step's tick ends its line, under its task's.
        let steps = PageDrawing(app: app, route: .task("a-20"))
        try await both("pages-long-task-steps", size: CGSize(width: 393, height: 1900)) { steps.screen }
        guard let working = TodayFixtures.all.first(where: { $0.name == "today-working" }) else { return }
        for route in working.routes {
            switch route {
            case .person, .meeting:
                let page = PageDrawing(app: working.app, route: route)
                try await both("pages-long-\(Self.slug(route))", size: CGSize(width: 393, height: 2000)) { page.screen }
            default: continue
            }
        }
    }
}
#endif
