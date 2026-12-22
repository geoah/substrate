#if os(macOS)
import AppKit
import Foundation
import SubstrateChatCore
import SubstrateKit
import SwiftUI
import Testing

@testable import SubstrateChat
@testable import SubstrateChatUI

/// Live Voice in a conversation that another app shows (`ChatSessions`). That
/// app may run on in the background with an open microphone, and has no other
/// place that says so, so the voice ends with the views of its conversation.
@MainActor
@Suite(.serialized) struct EmbeddedVoiceTests {
    static let thread = "t-reply"
    static let other = "t-short"

    /// The fixture's chat inside another app, with Live Voice in `thread`,
    /// which each of `scenes` shows.
    func talking(shownBy scenes: [String]) async throws -> ChatSessions {
        let server = FixtureServer(reply: "")
        server.rows(Self.thread, page: ChatFixtures.transcript(Self.thread, rows: 2))
        let sessions = ChatSessions(host: ChatHost(.fixture(server)))
        for scene in scenes { try await show(Self.thread, in: scene, sessions) }
        talk(sessions)
        return sessions
    }

    func talk(_ sessions: ChatSessions) {
        sessions.host.liveVoice.handleServerEvent(
            .sessionReady(sessionId: "s", threadId: Self.thread, agent: ChatFixtures.agent, voice: "Aoede", codec: "pcm16", resumed: true))
    }

    func show(_ thread: String, in scene: String, _ sessions: ChatSessions) async throws {
        let host = sessions.host
        host.send(.sceneAppeared(scene: scene, restoring: nil))
        try await until { host.chats?.list.loading == false ? true : nil }
        host.send(.show(thread: thread, scene: scene))
        try await until { host.chats?.scenes[scene]?.thread == thread ? true : nil }
    }

    func leave(_ scene: String, _ sessions: ChatSessions) {
        sessions.host.send(.sceneGone(scene: scene))
        sessions.left(after: .milliseconds(100))
    }

    @Test func liveVoiceEndsWithTheLastViewOfItsConversation() async throws {
        let sessions = try await talking(shownBy: ["sheet", "column"])
        try await show(Self.other, in: "another", sessions)
        for scene in ["another", "sheet"] {
            leave(scene, sessions)
            try await Task.sleep(for: .milliseconds(300))
            #expect(sessions.host.liveVoice.active, "\(scene) was not its last view")
        }
        leave("column", sessions)
        try await until { sessions.host.liveVoice.active ? nil : true }
    }

    @Test func liveVoiceGoesOnInAViewMadeAnew() async throws {
        let sessions = try await talking(shownBy: ["sheet"])
        sessions.host.send(.sceneGone(scene: "sheet"))
        sessions.left(after: .milliseconds(500))
        try await show(Self.thread, in: "column", sessions)
        try await Task.sleep(for: .milliseconds(800))
        #expect(sessions.host.liveVoice.active)
    }

    @Test func liveVoiceEndsInTheBackgroundAndNotOnTheWayThere() async throws {
        let sessions = try await talking(shownBy: ["sheet"])
        sessions.phase(.inactive)
        #expect(sessions.host.liveVoice.active)
        sessions.phase(.background)
        #expect(!sessions.host.liveVoice.active)
    }

    /// The conversation's view itself, taken off its window.
    @Test func theConversationsViewSaysThatItLeft() async throws {
        let sessions = try await talking(shownBy: [])
        let shown = Shown()
        _ = NSApplication.shared
        let hosting = NSHostingView(rootView: Page(sessions: sessions, shown: shown))
        hosting.frame = CGRect(origin: .zero, size: OffscreenDrawing.phone)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = hosting
        defer { window.contentView = nil }
        try await until {
            hosting.layoutSubtreeIfNeeded()
            return sessions.host.chats?.scenes.values.contains { $0.thread == Self.thread } == true ? true : nil
        }
        #expect(sessions.host.liveVoice.active)
        shown.on = false
        try await until {
            hosting.layoutSubtreeIfNeeded()
            return sessions.host.liveVoice.active ? nil : true
        }
    }

    @MainActor @Observable final class Shown { var on = true }

    struct Page: View {
        let sessions: ChatSessions
        let shown: Shown

        var body: some View {
            if shown.on { ChatSessionView(sessions, thread: EmbeddedVoiceTests.thread, agent: ChatFixtures.agent) }
        }
    }

    @discardableResult
    func until<T>(_ read: () -> T?) async throws -> T {
        for _ in 0 ..< 600 {
            if let value = read() { return value }
            try await Task.sleep(for: .milliseconds(50))
        }
        throw NotReached()
    }

    struct NotReached: Error {}
}
#endif
