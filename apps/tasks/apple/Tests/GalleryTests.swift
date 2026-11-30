#if os(macOS)
import AppKit
import SubstrateRuntime
import SubstrateScreens
import SubstrateUI
import SwiftUI
import TasksCore
import Testing
@testable import SubstrateTasksUI

/// Substrate Tasks' screens drawn from TasksKit's fixtures by the views the
/// app draws them with: each fixture must have its view, and with
/// SUBSTRATE_GALLERY naming a folder (`mise run apps:gallery`), each
/// is written there as a PNG at an iPhone's size, and the split layout
/// in a Mac window, in light mode (the kit's `OffscreenDrawing`). Steps and
/// lists inside lists are drawn besides at the narrowest phone's width, in
/// dark mode, and split at an iPad's size and in a Mac window, light and
/// dark. A system dialog (the delete questions) has no offscreen drawing;
/// its words are held by TasksKit's tests.
@MainActor
@Suite struct GalleryTests {
    var link: LinkPresentation<TasksPresentation>? {
        for fixture in ScreenFixtures.all where fixture.name == "status-up-to-date" {
            if case let .status(status) = fixture.presentation {
                return LinkPresentation(
                    snapshot: LinkSnapshot(phase: .signedIn, repository: "ada.example.com", online: true),
                    repository: nil, banner: nil, ended: nil, status: status, signOutProblem: nil, app: nil)
            }
        }
        return nil
    }

    func view(_ fixture: TasksFixtures.Fixture, link: LinkPresentation<TasksPresentation>) -> AnyView? {
        let app = fixture.app
        switch fixture.screen {
        case .sidebar:
            return AnyView(NavigationStack { SidebarView(sidebar: app.sidebar, link: link, app: app, select: { _ in }) })
        case .list:
            // At a phone's size: the tab bar holds the +, as on a phone.
            return app.list.map { list in
                AnyView(NavigationStack { TaskListView(list: list, app: app, link: link) }.environment(\.addsFromTabBar, true))
            }
        case .detail:
            return app.detail.map { detail in AnyView(NavigationStack { TaskDetailView(detail: detail) }) }
        case let .editor(key):
            return app.editors[key].map { AnyView(TaskEditorView(key: key, editor: $0)) }
        case .confirmation:
            return nil
        case let .settings(settings):
            return AnyView(NavigationStack { SettingsScreen(settings) { _ in }.navigationTitle("Settings") })
        case .queue:
            return app.queue.map { queue in AnyView(NavigationStack { SuggestionsView(queue: queue, app: app, link: link) }) }
        case .suggestion:
            return app.suggestion.map { suggestion in AnyView(NavigationStack { SuggestionView(suggestion: suggestion) }) }
        case .choice:
            // The system's sheet: drawn over the suggestions it is asked from.
            return app.queue.map { queue in AnyView(NavigationStack { SuggestionsView(queue: queue, app: app, link: link) }) }
        case .collections:
            return AnyView(NavigationStack { CollectionsView(collections: app.collections, approval: app.approval) })
        case .collection:
            return app.collection.map { collection in AnyView(NavigationStack { CollectionView(collection: collection, approval: app.approval) }) }
        case .approval:
            return AnyView(NavigationStack { CollectionsView(collections: app.collections, approval: app.approval) })
        }
    }

    @Test func everyFixtureHasItsView() throws {
        let link = try #require(link)
        for fixture in TasksFixtures.all {
            if case .confirmation = fixture.screen { continue }
            #expect(view(fixture, link: link) != nil, "\(fixture.name) has no view")
        }
    }

    @Test(.enabled(if: ProcessInfo.processInfo.environment["SUBSTRATE_GALLERY"] != nil))
    func everyFixtureDraws() async throws {
        let directory = URL(fileURLWithPath: ProcessInfo.processInfo.environment["SUBSTRATE_GALLERY"] ?? NSTemporaryDirectory())
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        let link = try #require(link)
        let shell = TasksShell(drawing: Tasks.configuration)
        for fixture in TasksFixtures.all {
            guard let view = view(fixture, link: link) else { continue }
            try await OffscreenDrawing.png(view.environment(shell)).write(to: directory.appendingPathComponent("\(fixture.name).png"))
        }
        // The Mac's and the iPad's layout: the sidebar, a list and the open
        // task side by side, in a Mac window with its toolbar.
        let wide = ["tasks-detail", "tasks-needs-you", "tasks-suggestion", "tasks-group"]
        for fixture in TasksFixtures.all where wide.contains(fixture.name) {
            try await OffscreenDrawing.png(SplitRoot(link: link, app: fixture.app).environment(shell), size: OffscreenDrawing.mac, frame: .window)
                .write(to: directory.appendingPathComponent("\(fixture.name)-wide.png"))
        }
        // Steps and lists inside lists, where an indent or a name is
        // likeliest to be cut: the narrowest phone, and dark mode.
        // The editor keeps a Mac sheet's width, so it is not drawn narrower.
        let nested = [
            "tasks-steps", "tasks-steps-collapsed", "tasks-sidebar", "tasks-sidebar-collapsed", "tasks-detail-step", "tasks-list-inside",
            "tasks-needs-you", "tasks-new-step",
        ]
        for fixture in TasksFixtures.all where nested.contains(fixture.name) {
            guard let view = view(fixture, link: link) else { continue }
            if fixture.name != "tasks-new-step" {
                try await OffscreenDrawing.png(view.environment(shell), size: Self.narrowest)
                    .write(to: directory.appendingPathComponent("\(fixture.name)-320.png"))
            }
            try await OffscreenDrawing.png(view.environment(shell), scheme: .dark)
                .write(to: directory.appendingPathComponent("\(fixture.name)-dark.png"))
        }
        // Split: the lists, a list's steps and the open step, at an iPad's
        // size and in a Mac window.
        let split = ["tasks-steps", "tasks-steps-collapsed", "tasks-sidebar-collapsed", "tasks-detail-step"]
        for fixture in TasksFixtures.all where split.contains(fixture.name) {
            let root = SplitRoot(link: link, app: fixture.app).environment(shell)
            try await OffscreenDrawing.png(root, size: Self.ipad).write(to: directory.appendingPathComponent("\(fixture.name)-ipad.png"))
            try await OffscreenDrawing.png(root, size: OffscreenDrawing.mac, frame: .window)
                .write(to: directory.appendingPathComponent("\(fixture.name)-mac.png"))
            try await OffscreenDrawing.png(root, size: OffscreenDrawing.mac, frame: .window, scheme: .dark)
                .write(to: directory.appendingPathComponent("\(fixture.name)-mac-dark.png"))
        }
    }

    /// The narrowest phone a row must fit, in points.
    static let narrowest = CGSize(width: 320, height: 760)
    /// An 11-inch iPad in landscape, in points.
    static let ipad = CGSize(width: 1180, height: 820)
}
#endif
