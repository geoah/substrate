#if os(macOS)
import AppKit
import SubstrateUI
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// A Mac's text size (`TextSize`) draws the day's screen again at the new
/// size where it stands: the pages that were opened stay open, and the
/// conversation keeps what was typed in it.
@MainActor
@Suite struct TextSizeTests {
    /// What the screen sent, and what each conversation it put on the
    /// screen drew, each time it drew.
    @MainActor final class Seen {
        var sent: [TodayCommand] = []
        /// How many conversations were put on the screen; each is numbered
        /// by it as it appears.
        var appeared = 0
        var drawn: [(conversation: Int, side: CGFloat, draft: String)] = []
        /// What the views of the screen may do, as a conversation was given it.
        var pane: PaneActions?

        var opened: [TodayRoute] {
            sent.compactMap { if case let .opened(route) = $0 { route } else { nil } }
        }

        /// What one conversation drew last.
        func last(_ conversation: Int) -> (side: CGFloat, draft: String)? {
            drawn.last { $0.conversation == conversation }.map { ($0.side, $0.draft) }
        }
    }

    /// Where the chat's own screen stands: it takes the words it was
    /// opened with, as the chat's does, and holds them as typed.
    struct Conversation: View {
        let seen: Seen
        let take: @MainActor () -> String?
        @State private var number = 0
        @State private var draft = ""
        @Environment(\.sizes) private var sizes
        @Environment(\.pane) private var pane

        var body: some View {
            let _ = seen.drawn.append((number, sizes.side, draft))
            Text(draft)
                .padding(sizes.side)
                .onAppear {
                    seen.appeared += 1
                    number = seen.appeared
                    seen.pane = pane
                    if let words = take() { draft = words }
                }
        }
    }

    /// The setting is one list of rows, one of them chosen, as "Columns"
    /// is: a tap on a row chooses its size and no other command does.
    @Test func theSettingIsOneListOfRows() {
        let words = ControlWords()
        for chosen in TextSize.allCases {
            let list = TextSize.options(chosen: chosen, words: words)
            #expect(list.mark == .round && list.rows.map(\.id) == ["largest", "larger", "standard", "smaller", "smallest"])
            #expect(
                list.rows.map(\.name) == [words.textSizeLargest, words.textSizeLarger, words.textSizeDefault, words.textSizeSmaller, words.textSizeSmallest])
            #expect(list.selected?.id == chosen.rawValue && list.rows.filter(\.selected).count == 1)
            #expect(list.rows.map { TextSize.chosen(by: $0.command) } == TextSize.allCases)
        }
        // A choice of columns is no choice of size, nor the other way round.
        #expect(TextSize.chosen(by: Arrangement.next.command) == nil && Arrangement.chosen(by: TextSize.smaller.command) == nil)
        #expect(TextSize.chosen(by: .settings(.choose(row: .app(TextSize.key), option: "unknown"))) == nil && TextSize.chosen(by: .refresh) == nil)
    }

    @Test func aNewSizeKeepsTheOpenPagesAndTheConversation() async throws {
        let working = try #require(TodayFixtures.all.first { $0.name == "today-working" })
        let first = try #require(working.routes.first { if case .project = $0 { true } else { false } })
        let second = try #require(working.routes.first { $0 != first })
        let door = try #require(working.app.pane.composer.chat)
        let suite = "TextSizeTests-\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }

        let seen = Seen()
        let screen = ChatScreen { _, take, _, _, _, _ in AnyView(Conversation(seen: seen, take: take)) }
        let day = DayScreen(app: working.app, path: [first], send: { seen.sent.append($0) })
            .testingColumnLayout()
            .environment(\.chatScreen, screen)
            .environment(\.chatColumn, true)
            .followingTextSize(in: defaults)
        _ = NSApplication.shared
        // Wide enough for three columns at every size: the day, the open page and the conversation.
        let hosting = NSHostingView(rootView: day)
        hosting.frame = CGRect(origin: .zero, size: OffscreenDrawing.mac)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = hosting
        defer { window.contentView = nil }

        try await settle(hosting) { seen.appeared == 1 && seen.pane != nil }
        // A second page is opened, and a question to the assistant is begun: a conversation of its own.
        seen.pane?.open(second)
        seen.pane?.chat?(door, "Move the dentist to")
        try await settle(hosting) { seen.last(2)?.draft == "Move the dentist to" }
        #expect(seen.opened == [first, second])
        #expect(seen.last(2)?.side == 14)

        defaults.set(TextSize.smallest.rawValue, forKey: TextSize.key)
        try await settle(hosting) { seen.last(2)?.side == 11 || seen.appeared > 2 }
        // Drawn again at the new size by the same views: no page was opened again, no conversation was made
        // again, and what was typed is still there.
        #expect(seen.appeared == 2)
        #expect(seen.opened == [first, second])
        #expect(seen.last(2)?.side == 11 && seen.last(2)?.draft == "Move the dentist to")
    }

    /// Lays the window out until `done` holds, for as long as five seconds.
    private func settle(_ hosting: NSView, until done: () -> Bool) async throws {
        for _ in 0 ..< 250 {
            hosting.layoutSubtreeIfNeeded()
            if done() { return }
            try await Task.sleep(for: .milliseconds(20))
        }
        try #require(done(), "the screen never got there")
    }
}
#endif
