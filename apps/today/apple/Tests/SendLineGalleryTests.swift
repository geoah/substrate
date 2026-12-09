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

/// A send follows the owner inside the app: the line of a reply on its
/// way, or of one that did not go, drawn wherever its own card is not on
/// the screen. In each state on a phone; in three columns and in two; on a
/// page that covers the day, over that page's field and over a Save; over
/// a keyboard's frame; with two sends at once and with three; and on the
/// two sheets. They are tests of `GalleryTests`, in a file of their own,
/// so `mise run apps:gallery` writes their pictures with the rest.
///
/// A picture where the reply's own card is on the screen has no line: the
/// pictures of the reply in its row and on its page (`start-reply-…`,
/// `arrangement-start-…`) are those, and draw one Stop.
extension GalleryTests {
    /// Three seconds into the ten: a countdown stands where a drawing's
    /// instant puts it.
    private static let threeIn = TodayFixtures.at("11:30").addingTimeInterval(3)

    /// The day where each thing starts, with the pilot reply in one of the
    /// states the core's fixture names: counting, past zero, taken back.
    static func sending(_ name: String) throws -> TodayPresentation {
        let scene = try #require(TodayFixtures.replyStates.first { $0.name == name })
        return startDay("11:30", scene.edit)
    }

    /// The same day with a second reply on its way, which began four
    /// seconds before the pilot's and is past its zero; and, where asked,
    /// a third that did not go.
    static func sendingTwo(third: Bool = false) throws -> TodayPresentation {
        let counting = try #require(TodayFixtures.replyStates.first { $0.name == "reply-counting" })
        return startDay("11:30") { state in
            counting.edit(&state)
            let thread = ReplyTarget(
                provider: ReplyPlaces.providers[0], channel: "C0LAUNCH", thread: TodayFixtures.slackTS("16:02", day: -1),
                words: "In the thread in #launch")
            var checklist = ReplyDraft()
            checklist.phase = .posting(
                ReplyDraft.Sending(
                    receipt: "0193a1b2-0000-7000-8000-000000000a02", target: thread, text: "Ines owns it.",
                    since: TodayFixtures.at("11:30").addingTimeInterval(-11)))
            state.starts.replies["s-checklist"] = checklist
            guard third else { return }
            var latency = ReplyDraft()
            latency.target = thread
            latency.text = "Dana is pulling them."
            latency.notice = "Dana Whitfield wrote since. Not sent."
            latency.began = TodayFixtures.at("11:30").addingTimeInterval(5)
            state.starts.replies["s-latency"] = latency
        }
    }

    private func counted(_ view: some View) -> some View { view.environment(\.drawnAt, Self.threeIn) }

    /// The line in each state at a phone's size, in light and in dark: the
    /// day with every row closed, so no card says what the line says.
    @Test func aSendThatLeftItsCardHasItsLineOverTheField() async throws {
        for (name, scene) in [("counting", "reply-counting"), ("sending", "reply-sending"), ("not-sent", "reply-withdrawn")] {
            let app = try Self.sending(scene)
            #expect(app.pane.sends.count == 1)
            try await both("send-line-\(name)-phone") { counted(DayScreen(app: app)) }
            try await write("send-line-\(name)-narrow", counted(DayScreen(app: app)), size: CGSize(width: 320, height: 700))
            try await write(
                "send-line-\(name)-large-text", counted(DayScreen(app: app)).environment(\.dynamicTypeSize, .accessibility2),
                size: CGSize(width: 393, height: 1100))
        }
        // Two sends at once, the one that began first above the other; and three, the last of them one that did not go.
        let two = try Self.sendingTwo()
        #expect(two.pane.sends.map(\.id) == ["s-checklist", "s-pilot"] && two.pane.sends.map(\.state) == [.sending, .counting])
        try await both("send-line-two-phone") { counted(DayScreen(app: two)) }
        let three = try Self.sendingTwo(third: true)
        #expect(three.pane.sends.map(\.state) == [.sending, .counting, .notSent])
        try await both("send-line-three-phone") { counted(DayScreen(app: three)) }
        try await write("send-line-three-narrow", counted(DayScreen(app: three)), size: CGSize(width: 320, height: 900))
    }

    /// The same beside the page column, where a tap on another row of
    /// Next takes the reply's page off the screen: the line stands over
    /// the field of the first column. In three columns and in two, at the
    /// sizes the arrangements are looked at, and in the other arrangement.
    @Test func aSendThatLeftItsCardHasItsLineInColumns() async throws {
        let other = "row:task:s-export"
        for (name, scene) in [("counting", "reply-counting"), ("sending", "reply-sending"), ("not-sent", "reply-withdrawn")] {
            let app = try Self.sending(scene)
            for (size, frame) in Self.arrangementSizes {
                try await both("send-line-\(name)-\(size)", size: frame) { counted(arranged(.next, app, selected: other)) }
            }
        }
        let two = try Self.sendingTwo()
        let side = CGSize(width: 1180, height: 820)
        try await both("send-line-two-ipad-side", size: side) { counted(arranged(.next, two, selected: other)) }
        try await both("send-line-two-ipad-upright", size: CGSize(width: 820, height: 1180)) { counted(arranged(.next, two, selected: other)) }
        // A page opened in the page column over the reply's page, and a conversation over the last column: the
        // reply's card is not on the screen in either, and the line is.
        let counting = try Self.sending("reply-counting")
        try await write(
            "send-line-counting-ipad-side-page-opened", counted(arranged(.next, counting, path: [.openTasks], selected: "row:task:s-pilot")), size: side)
        let door = try #require(counting.pane.composer.chat)
        try await write(
            "send-line-counting-ipad-upright-conversation", counted(arranged(.next, counting, selected: "row:task:s-pilot", asking: door)),
            size: CGSize(width: 820, height: 1180))
        // The other arrangement: the day, a page and the conversation. The day's column has no field of its
        // own there, and the line stands at its bottom.
        try await both("send-line-counting-day-ipad-side", size: side) { counted(arranged(.day, counting)) }
        try await write("send-line-not-sent-day-ipad-side", arranged(.day, try Self.sending("reply-withdrawn")), size: side)
    }

    /// On one column a page covers the day: the line stands at that
    /// page's bottom, over its field, and over its Save where the page has
    /// one. And while a field of a card has the keyboard, in a frame as
    /// short as a phone has above its keyboard: the day's own field has
    /// stepped aside, the line stands over the keyboard's edge, and what
    /// is typed stays in view above it.
    @Test func aSendThatLeftItsCardHasItsLineOnAPageAndOverAKeyboard() async throws {
        let counting = try Self.sending("reply-counting")
        let notSent = try Self.sending("reply-withdrawn")
        for (name, route) in [("open-tasks", TodayRoute.openTasks), ("suggested", .suggested), ("plan", .plan), ("task", .task("s-export"))] {
            try await both("send-line-counting-page-\(name)") { counted(DayScreen(app: counting, path: [route])) }
        }
        try await both("send-line-not-sent-page-open-tasks") { DayScreen(app: notSent, path: [.openTasks]) }
        // Another reply is being written, on its task's page, while the pilot's counts.
        let over = CGSize(width: 393, height: 480)
        try await both("send-line-counting-keyboard-page", size: over) {
            counted(DayScreen(app: counting, path: [.task("s-checklist")], seeking: .reply("s-checklist"), writing: true))
        }
        try await write(
            "send-line-counting-keyboard-row",
            counted(DayScreen(app: counting, opened: ["row:task:s-auditor"], seeking: .reply("s-auditor"), writing: true)), size: over)
        try await write(
            "send-line-two-keyboard-page",
            counted(DayScreen(app: try Self.sendingTwo(), path: [.task("s-latency")], seeking: .reply("s-latency"), writing: true)), size: over)
    }

    /// The two sheets cover the window, so each has the line at its
    /// bottom: Settings' form, and the conversation, where a stand-in says
    /// where the chat's own screen is.
    @Test func aSheetOverTheWindowHasTheLineAtItsBottom() async throws {
        let screen = SettingsPresentation(sections: [
            SettingsSection(
                id: .app(TodaySettings.prepareSection), title: "Preparing the day",
                rows: [
                    SettingsRow(id: .app("assistantPrepares"), label: "Moss prepares the day", control: .toggle(true)),
                    SettingsRow(
                        id: .app("prepareAt"), label: "The morning is prepared at",
                        control: .choice(selected: "06:30", options: ["06:00", "06:30", "07:00"].map { SettingsOption(id: $0, label: $0) })),
                ], footer: "Each morning Moss writes its advice on your suggested tasks and what to know before the day's meetings.")
        ])
        let suite = "SendLineGallery-\(UUID().uuidString)"
        let device = try #require(UserDefaults(suiteName: suite))
        defer { device.removePersistentDomain(forName: suite) }
        func settings(_ app: TodayPresentation) -> some View {
            NavigationStack {
                TodaySettingsForm(
                    screen: screen, moss: nil, briefs: app.briefs, words: ControlWords(), perform: { _ in }, send: { _ in }, edit: { _ in },
                    device: device
                ) {
                    EmptyView()
                }
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                SendLinesOver(sends: app.pane.sends, state: PaneViewState(showsDone: false), actions: PaneActions(), words: app.words)
            }
        }
        func conversation(_ app: TodayPresentation) -> some View {
            let door = ChatDoor(scope: "day:2026-11-19", agent: TodayKinds.assistant, name: "Thursday 19 November")
            return NavigationStack {
                Self.conversationStandIn.make(door, { nil }, { nil }, {}, true) { _ in }
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                SendLinesOver(sends: app.pane.sends, state: PaneViewState(showsDone: false), actions: PaneActions(), words: app.words)
            }
        }
        for (name, scene) in [("counting", "reply-counting"), ("sending", "reply-sending"), ("not-sent", "reply-withdrawn")] {
            let app = try Self.sending(scene)
            try await both("send-line-\(name)-settings-sheet", size: CGSize(width: 393, height: 760)) { counted(settings(app)) }
            try await both("send-line-\(name)-conversation-sheet", size: CGSize(width: 393, height: 760)) { counted(conversation(app)) }
        }
        try await write("send-line-two-settings-sheet", counted(settings(try Self.sendingTwo())), size: CGSize(width: 393, height: 760))
    }
}
#endif
