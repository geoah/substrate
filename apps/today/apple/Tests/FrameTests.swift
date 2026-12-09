#if os(macOS)
import AppKit
import SubstrateUI
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// The frame of the day's screen: "Add or ask" is one field wherever the
/// owner is. A page that covers the day has the field and the day under it
/// has none; what is typed is the same words in both; and while a
/// conversation's card is open beside the day, its own field is the one
/// field to the assistant.
///
/// A drawing has no accessibility tree to read. What a screen reader finds
/// of a field is the system's own text field behind it, which is a view of
/// the window, so these count those.
@MainActor
@Suite struct FrameTests {
    /// What the screen handed its views, and the conversation it put up.
    @MainActor final class Seen {
        var state: PaneViewState?
        var pane: PaneActions?
        /// How many conversations are on the screen now.
        var conversations = 0
        /// Closes the conversation that is on the screen.
        var close: (() -> Void)?
    }

    /// Drawn above the bar, inside the day's first column: it reads what a
    /// row of the day reads.
    struct Probe: View {
        let seen: Seen
        @Environment(PaneViewState.self) private var state
        @Environment(\.pane) private var pane

        var body: some View {
            Color.clear.frame(height: 0)
                .onAppear {
                    seen.state = state
                    seen.pane = pane
                }
        }
    }

    /// The day's screen in a window, in the arrangement that leads with
    /// Next, with a stand-in where the chat's own screen is.
    private func window(_ app: TodayPresentation, seen: Seen, size: CGSize) -> (NSWindow, NSView) {
        let screen = ChatScreen { _, _, _, close, _, _ in
            AnyView(
                Color.clear
                    .onAppear {
                        seen.conversations += 1
                        seen.close = close
                    }
                    .onDisappear { seen.conversations -= 1 })
        }
        let day = DayScreen(app: app) { Probe(seen: seen) }.testingColumnLayout()
            .environment(\.chatScreen, screen)
            .environment(\.chatColumn, true)
            .environment(\.arrangement, .next)
            .environment(\.drawsGlass, false)
        _ = NSApplication.shared
        let hosting = NSHostingView(rootView: day)
        hosting.frame = CGRect(origin: .zero, size: size)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = hosting
        return (window, hosting)
    }

    /// Lays the window out until `done` holds, for as long as five seconds.
    private func settle(_ hosting: NSView, sourceLocation: SourceLocation = #_sourceLocation, until done: () -> Bool) async throws {
        for _ in 0 ..< 250 {
            hosting.layoutSubtreeIfNeeded()
            if done() { return }
            try await Task.sleep(for: .milliseconds(20))
        }
        try #require(done(), "the screen never got there", sourceLocation: sourceLocation)
    }

    /// The text fields under a view that say `placeholder` while they are
    /// empty: each is what a screen reader finds as one field.
    private func fields(in view: NSView, saying placeholder: String) -> [NSTextField] {
        var out: [NSTextField] = []
        if let field = view as? NSTextField, field.isEditable,
            field.placeholderString == placeholder || field.placeholderAttributedString?.string == placeholder
        {
            out.append(field)
        }
        for child in view.subviews { out += fields(in: child, saying: placeholder) }
        return out
    }

    /// On one column a page covers the day. The page has the field, and
    /// the day under it has none: one "Add or ask" is in the window, never
    /// two (found on a simulator on 3 December, in the accessibility tree
    /// of a phone). And it is one field: what was typed under the day is
    /// in the page's, and back.
    @Test func aPageOverTheDayLeavesOneFieldAndItHoldsTheSameWords() async throws {
        let app = try #require(TodayFixtures.all.first { $0.name == "today-next-full" }).app
        let placeholder = app.pane.composer.placeholder
        let seen = Seen()
        let (window, hosting) = window(app, seen: seen, size: OffscreenDrawing.phone)
        defer { window.contentView = nil }
        try await settle(hosting) { seen.state != nil && fields(in: hosting, saying: placeholder).count == 1 }
        let state = try #require(seen.state)

        // Something is typed under the day.
        state.typed = "Ask Ines about the wording"
        try await settle(hosting) { fields(in: hosting, saying: placeholder).first?.stringValue == "Ask Ines about the wording" }

        // A page is opened over the day: once it has arrived, the window holds one field, the page's, with the
        // words that were typed.
        seen.pane?.open(.openTasks)
        #expect(state.path == [.openTasks])
        try await Task.sleep(for: .milliseconds(900))
        try await settle(hosting) { fields(in: hosting, saying: placeholder).count == 1 }
        #expect(fields(in: hosting, saying: placeholder).map(\.stringValue) == ["Ask Ines about the wording"])

        // More is typed on the page, and the page is left: the day's field has all of it.
        state.typed = "Ask Ines about the wording of clause four"
        state.path = []
        try await Task.sleep(for: .milliseconds(900))
        try await settle(hosting) { fields(in: hosting, saying: placeholder).count == 1 }
        #expect(fields(in: hosting, saying: placeholder).map(\.stringValue) == ["Ask Ines about the wording of clause four"])
    }

    /// Beside the day a conversation opens as a card over the last column,
    /// with the chat's own field in it. While it is open the day's "Add or
    /// ask" steps aside, so there is one field to the assistant on the
    /// screen; closed, the day's is back with what was typed in it.
    @Test(arguments: [CGSize(width: 1180, height: 820), CGSize(width: 820, height: 1180)])
    func theDaysFieldStepsAsideWhileAConversationsCardIsOpen(size: CGSize) async throws {
        let app = try #require(TodayFixtures.all.first { $0.name == "today-next-full" }).app
        let door = try #require(app.pane.composer.chat)
        let placeholder = app.pane.composer.placeholder
        let seen = Seen()
        let (window, hosting) = window(app, seen: seen, size: size)
        defer { window.contentView = nil }
        try await settle(hosting) { seen.pane?.chat != nil && fields(in: hosting, saying: placeholder).count == 1 }
        let state = try #require(seen.state)
        state.typed = "Half a thought"

        seen.pane?.chat?(door, nil)
        try await settle(hosting) { seen.conversations == 1 }
        try await Task.sleep(for: .milliseconds(900))
        try await settle(hosting) { fields(in: hosting, saying: placeholder).isEmpty }

        // Done gives the column back, and the field under the day.
        let close = try #require(seen.close)
        close()
        try await Task.sleep(for: .milliseconds(900))
        try await settle(hosting) { fields(in: hosting, saying: placeholder).count == 1 }
        #expect(fields(in: hosting, saying: placeholder).map(\.stringValue) == ["Half a thought"])
    }
}
#endif
