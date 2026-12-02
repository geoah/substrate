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

/// Where each thing starts (proposal 111), drawn by the views the app
/// draws it with, from the core's own invented day: a row of Next with its
/// project, its tick and its first step; the reply in every state its send
/// can stand in; the brief; the mark of having gone to a thing's place;
/// "Waiting on…"; what is not with the owner; a session; what looks done;
/// the close; and the two fields of Settings. Each at an iPhone's size, an
/// iPad's upright and on its side, and a Mac's, in light and in dark. They
/// are tests of `GalleryTests`, in a file of their own, so `mise run
/// apps:gallery` writes their pictures with the rest.
extension GalleryTests {
    private var gallery: GalleryTests { self }

    /// The tasks proposal 111's fixture adds to the invented day.
    static let startTasks = Set(TodayFixtures.startRecords.filter { $0.kind == TodayKinds.task }.map(\.id))

    /// The invented day at a moment with proposal 111's records, and of
    /// its open tasks only theirs: Next then holds each way a thing
    /// starts, and not the seven tasks the full day puts before them.
    static func startDay(_ clock: String = "11:30", _ edit: (inout TodayApp.State) -> Void = { TodayFixtures.starts(&$0) }) -> TodayPresentation {
        let state = TodayFixtures.state(at: clock) { state in
            edit(&state)
            for (key, record) in state.linked.records
            where record.kind == TodayKinds.task && record["status"]?.text == "open" && !startTasks.contains(record.id) {
                state.linked.records[key] = nil
            }
            // Someone is waiting for each of these, as their checks would say: they are in Next by rule 2.
            for (task, who) in [("s-pilot", "Lena Fischer"), ("s-export", "Priya Nair"), ("s-auditor", "Maya Keller")] {
                state.linked.records[RecordFold.key(TodayKinds.advice, task)]?.properties["waiting"] = .string("\(who), since Wednesday 18 November")
            }
        }
        return TodayFixtures.present(state, at: clock)
    }

    /// A scene at each size the day is looked at, in light and in dark.
    /// - Parameters:
    ///   - height: the phone's, where the scene runs below a phone's
    ///     screen: an opened row is drawn to its end.
    ///   - wide: what the wider sizes are drawn taller by, likewise.
    func everySize(_ name: String, height: CGFloat = OffscreenDrawing.phone.height, wide: CGFloat = 0, _ view: () -> some View) async throws {
        for (suffix, size) in Self.nextSizes {
            // Each of the wider sizes keeps its own shape: an iPad on its side and a Mac are one width.
            let tall = suffix == "phone" ? height : size.height + wide
            try await gallery.both("\(name)-\(suffix)", size: CGSize(width: size.width, height: tall), view)
        }
    }

    // MARK: A row of Next

    /// The day with each way a thing starts in Next. A task's row ends
    /// with its tick on its first line, and its first step is a button at
    /// the end of its reason's line; a session's row has no tick. Each row
    /// says its project before its reason, on one line where both fit and
    /// on two where they do not. "Earlier today" is the day's first line
    /// under the bar, after the night's where there is one.
    @Test func aRowOfNextSaysItsProjectAndEndsWithItsTickAndItsFirstStep() async throws {
        let day = Self.startDay()
        try await everySize("start-day", height: 1700, wide: 500) { DayScreen(app: day) }
        try await gallery.write("start-day-narrow", DayScreen(app: day), size: CGSize(width: 320, height: 1700))
        try await gallery.write(
            "start-day-large-text", DayScreen(app: day).environment(\.dynamicTypeSize, .accessibility2), size: CGSize(width: 393, height: 2600))
        // The full day at the same moment: seven tasks, each with its project and its tick.
        let full = TodayFixtures.present(TodayFixtures.state(at: "11:30") { TodayFixtures.starts(&$0) }, at: "11:30")
        try await everySize("start-day-full", height: 1700, wide: 500) { DayScreen(app: full) }
        // With the night's line: what is done stands under it, before the priorities.
        try await gallery.both("start-day-night", size: CGSize(width: 393, height: 1300)) { DayScreen(app: Self.startDay("07:05")) }
        // What is done, shown in place under its line.
        try await gallery.write("start-day-earlier-open", DayScreen(app: day, showsDone: true), size: CGSize(width: 393, height: 2200))
    }

    /// While the day's meetings have not been read, the clock says so in
    /// one quiet line; once they are, the line is gone and they stand
    /// where it stood.
    @Test func theClockSaysTheCalendarIsBeingRead() async throws {
        let reading = Self.startDay { state in
            TodayFixtures.starts(&state)
            state.windows.meetings = []
            state.windows.readAt = nil
        }
        try await everySize("start-reading-calendar", height: 1500, wide: 400) { DayScreen(app: reading) }
    }

    // MARK: The reply

    /// The reply in every state the core's fixture names, in its opened
    /// row and on its task's page: the field with what was said since, the
    /// ten seconds, past zero, a send withdrawn by a new message, one
    /// taken back because the asked message is gone, one the provider
    /// refused, one that may have gone, one looked for too soon, one the
    /// thread does not hold, one a look cannot tell, one the owner may
    /// settle by their own word, and a mail's reply, whose words are
    /// copied.
    @Test func everyStateOfAReplyDrawsInItsRowAndOnItsPage() async throws {
        // Three seconds into the ten: the countdown stands where a drawing's instant puts it.
        let instant = TodayFixtures.at("11:30").addingTimeInterval(3)
        for scene in TodayFixtures.replyStates {
            let app = Self.startDay("11:30", scene.edit)
            try await everySize("start-\(scene.name)-row", height: 2700, wide: 1300) {
                DayScreen(app: app, opened: ["row:task:\(scene.task)"]).environment(\.drawnAt, instant)
            }
            try await everySize("start-\(scene.name)-page", height: 1900, wide: 900) {
                DayScreen(app: app, path: [.task(scene.task)]).environment(\.drawnAt, instant)
            }
        }
    }

    /// A reply that went: its task is finished, and its page says when it
    /// was sent, where to, and the way to the message; in the day it is a
    /// row of what is done, which opens to the same.
    @Test func aReplyThatWentSaysSoOnItsFinishedTask() async throws {
        let noon = Self.startDay("12:00")
        try await everySize("start-reply-sent-page", height: 1100, wide: 200) { DayScreen(app: noon, path: [.task("s-thanks")]) }
        try await gallery.both("start-reply-sent-earlier", size: CGSize(width: 393, height: 2600)) {
            DayScreen(app: noon, opened: ["row:task:s-thanks"], showsDone: true)
        }
    }

    /// The reply at a phone's width with the keyboard's height taken off:
    /// the page of its task, and the field with its Send alone, which is
    /// what stands over the keyboard while it is typed.
    @Test func theReplyDrawsInAShortFrame() async throws {
        let short = CGSize(width: 393, height: 516)
        let writing = try #require(TodayFixtures.replyStates.first { $0.name == "reply-writing" })
        let app = Self.startDay("11:30", writing.edit)
        try await gallery.both("start-reply-writing-short-page", size: short) { DayScreen(app: app, path: [.task("s-pilot")]) }
        let card = try #require(TodayFixtures.reply("reply-writing"))
        var empty = card
        empty.field?.text = ""
        // From the field down, as it stands over a keyboard: with words, and with none, where Send is not ready.
        for (name, card) in [("typed", card), ("empty", empty)] {
            try await gallery.both("start-reply-writing-short-\(name)", size: short) {
                Standing {
                    if let field = card.field { ReplyFieldView(task: card.id, field: field) }
                    ReplySendView(card: card)
                    if let answers = card.answers { ReplyAnswersView(task: card.id, answers: answers) }
                }
            }
        }
        // The narrowest phone, the whole reply: nothing is cut.
        try await gallery.write("start-reply-writing-narrow", DayScreen(app: app, path: [.task("s-pilot")]), size: CGSize(width: 320, height: 1900))
        try await gallery.write(
            "start-reply-writing-large-text", DayScreen(app: app, path: [.task("s-pilot")]).environment(\.dynamicTypeSize, .accessibility2),
            size: CGSize(width: 393, height: 3200))
    }

    /// The reply while its field has the keyboard: a frame as short as
    /// the room a phone has above its keyboard, with the page brought to
    /// where the field's keyboard brings it. The field with two lines of
    /// words, where they go and Send are all in the frame, on the task's
    /// page and in its opened row; and so are the countdown with its Stop,
    /// and the line that says why a send was taken back. A Mac has no
    /// keyboard to draw: the frame is short by its height.
    @Test func theReplyStaysInViewOverTheKeyboard() async throws {
        let over = CGSize(width: 393, height: 480)
        let instant = TodayFixtures.at("11:30").addingTimeInterval(3)
        for name in ["reply-writing", "reply-counting", "reply-withdrawn"] {
            let scene = try #require(TodayFixtures.replyStates.first { $0.name == name })
            let app = Self.startDay("11:30", scene.edit)
            try await gallery.both("start-\(name)-keyboard-page", size: over) {
                DayScreen(app: app, path: [.task("s-pilot")], seeking: .reply("s-pilot"), writing: true).environment(\.drawnAt, instant)
            }
            try await gallery.write(
                "start-\(name)-keyboard-row",
                DayScreen(app: app, opened: ["row:task:s-pilot"], seeking: .reply("s-pilot"), writing: true).environment(\.drawnAt, instant),
                size: over)
        }
    }

    /// "Instead of a reply": one picked, and "Wrong, and why" with its field.
    @Test func theAnswersThatAreNoReplyDraw() async throws {
        for (name, answer) in [("not-now", ReplyAnswer.notNow), ("wrong", .wrong)] {
            let app = Self.startDay { state in
                TodayFixtures.starts(&state)
                var draft = ReplyDraft()
                draft.shown = TodayFixtures.pilotSince
                draft.readAt = TodayFixtures.at("11:29")
                draft.answer = answer
                state.starts.replies["s-pilot"] = draft
            }
            try await everySize("start-reply-answer-\(name)", height: 1900, wide: 900) { DayScreen(app: app, path: [.task("s-pilot")]) }
        }
    }

    // MARK: The brief

    /// The brief, made by the app from records: in full where a session is
    /// the task's first step, in its opened row and on its page; behind
    /// its one line on a task that has a place and another first step;
    /// with no address to start a session at; and once it was copied.
    @Test func theBriefForASessionDraws() async throws {
        let day = Self.startDay()
        try await everySize("start-brief-row", height: 2500, wide: 1100) { DayScreen(app: day, opened: ["row:task:s-export"]) }
        try await everySize("start-brief-page", height: 1500, wide: 600) { DayScreen(app: day, path: [.task("s-export")]) }
        // Any task with a place: the brief stands behind its line, closed and opened.
        try await gallery.both("start-brief-door-closed", size: CGSize(width: 393, height: 1500)) { DayScreen(app: day, path: [.task("s-contract")]) }
        try await everySize("start-brief-door-open", height: 1900, wide: 800) {
            DayScreen(app: day, path: [.task("s-contract")], opened: ["door:page:s-contract:brief"])
        }
        // The owner keeps no address for a new session, and no words of their own: the brief is copied.
        let bare = Self.startDay { state in
            TodayFixtures.starts(&state)
            let key = RecordFold.key(TodayKinds.preference, TodayKinds.preferenceID)
            state.linked.records[key]?.properties["recipe"] = nil
            state.linked.records[key]?.properties["sessionStart"] = nil
        }
        try await gallery.both("start-brief-no-address", size: CGSize(width: 393, height: 1500)) { DayScreen(app: bare, path: [.task("s-export")]) }
        guard case let .task(page) = day.page(.task("s-export")), let brief = page.card.brief else { return #expect(Bool(false), "the brief") }
        try await gallery.both("start-brief-copied", size: CGSize(width: 393, height: 900)) { Standing { SessionBriefView(brief: brief, copied: true) } }
        try await gallery.write("start-brief-narrow", DayScreen(app: day, path: [.task("s-export")]), size: CGSize(width: 320, height: 1700))
    }

    // MARK: Coming back, and who has it

    /// "You opened this at 11:42": the row the owner came back to stands
    /// opened, with the mark and its tick.
    @Test func theRowTheOwnerCameBackToDraws() async throws {
        let back = Self.startDay("11:50") { state in
            TodayFixtures.starts(&state)
            let went = TodayFixtures.at("11:42")
            state.linked.records[RecordFold.key(TodayKinds.returnpoint, "s-contract")] = Record(
                id: "s-contract", kind: TodayKinds.returnpoint,
                properties: ["record": .string("\(TodayKinds.task)/s-contract"), "mark": "viewed", "at": .string(TodayFixtures.stamp(went))], version: 1)
            state.starts.opened = StartsState.Opened(task: "s-contract", at: went)
        }
        // Nothing is opened by the drawing: the row opens itself for the mark. A drawing keeps no mark on the device.
        try await everySize("start-opened-mark", height: 1900, wide: 700) { DayScreen(app: back, showsDone: false) }
        try await gallery.both("start-opened-mark-page", size: CGSize(width: 393, height: 1300)) { DayScreen(app: back, path: [.task("s-contract")]) }
    }

    /// "Waiting on…": with who the check suggests first, under the
    /// Suggested pill with the quoted line; with the people of the thread
    /// and nobody suggested; and on a task the owner is waiting on someone
    /// for, which says so with "Give it to me".
    @Test func waitingOnSomeoneDraws() async throws {
        let day = Self.startDay()
        try await everySize("start-waiting-suggested", height: 2700, wide: 1300) {
            DayScreen(app: day, opened: ["row:task:s-latency", "door:task:s-latency:waiting"])
        }
        try await gallery.both("start-waiting-suggested-closed", size: CGSize(width: 393, height: 2300)) {
            DayScreen(app: day, opened: ["row:task:s-latency"])
        }
        // Nobody is suggested: who asked, and who wrote in the thread the reply shows.
        let thread = Self.startDay { state in
            TodayFixtures.starts(&state)
            var draft = ReplyDraft()
            draft.shown =
                TodayFixtures.pilotSince + [
                    ThreadMessage(
                        ts: TodayFixtures.slackTS("09:30"), at: TodayFixtures.at("09:30"), name: "Tomas Varga", text: "I can ask the pilot group.")
                ]
            draft.readAt = TodayFixtures.at("11:29")
            state.starts.replies["s-pilot"] = draft
        }
        try await everySize("start-waiting-people", height: 2000, wide: 900) {
            DayScreen(app: thread, path: [.task("s-pilot")], opened: ["door:page:s-pilot:waiting"])
        }
        // The owner said so: the task says who and since when, and offers the way back.
        try await everySize("start-waiting-on", height: 1500, wide: 500) { DayScreen(app: day, path: [.task("s-capacity")]) }
        try await gallery.both("start-waiting-on-list", size: CGSize(width: 393, height: 1700)) {
            DayScreen(app: day, path: [.task("s-capacity")], opened: ["door:page:s-capacity:waiting"])
        }
    }

    /// "Not with you now": the line under Next, and the page behind it
    /// with its two groups; and the page of every open task, which says
    /// who has a task on its row.
    @Test func whatIsNotWithTheOwnerDraws() async throws {
        // Two that wait on someone, one of them flagged, and a session with a task of another name.
        let day = Self.startDay { state in
            TodayFixtures.starts(&state)
            state.linked.records[RecordFold.key(TodayKinds.correction, "c-s-latency")] = Record(
                id: "c-s-latency", kind: TodayKinds.correction,
                properties: ["subject": ["ref": .string("\(TodayKinds.task)/s-latency")], "text": "Dana Whitfield", "reason": "waiting"],
                version: 1, createdAt: TodayFixtures.stamp(TodayFixtures.at("10:05")))
            state.linked.records[RecordFold.key(TodayKinds.task, "s-latency")]?.properties["priority"] = "high"
            state.linked.records[RecordFold.key(TodayKinds.session, "studio-a1")]?.properties["name"] = "Remove the second retry"
        }
        try await everySize("start-not-with-you", height: 1300, wide: 200) { DayScreen(app: day, path: [.notWithYou]) }
        try await gallery.write("start-not-with-you-narrow", DayScreen(app: day, path: [.notWithYou]), size: CGSize(width: 320, height: 1400))
        try await gallery.both("start-not-with-you-open-tasks", size: CGSize(width: 393, height: 1700)) { DayScreen(app: day, path: [.openTasks]) }
        // Nothing is away: the page says so.
        let none = Self.startDay { state in
            TodayFixtures.starts(&state)
            for (key, record) in state.linked.records where record.kind == TodayKinds.correction || record.kind == TodayKinds.session {
                state.linked.records[key] = nil
            }
        }
        try await gallery.write("start-not-with-you-empty", DayScreen(app: none, path: [.notWithYou]), size: OffscreenDrawing.phone)
    }

    /// A session that asked the owner something, and one that finished
    /// with nobody looking: rows of Next with no tick, whose button opens
    /// the session; closed, and each opened in place.
    @Test func aSessionIsARowOfNext() async throws {
        let day = Self.startDay()
        try await everySize("start-session-asked-open", height: 1900, wide: 700) { DayScreen(app: day, opened: ["row:session:studio-b2"]) }
        try await gallery.both("start-session-finished-open", size: CGSize(width: 393, height: 1900)) {
            DayScreen(app: day, opened: ["row:session:studio-c3"])
        }
    }

    // MARK: Looks done, and the close

    /// What looks done, opened: each row with its empty tick and "Still
    /// open", a button with its word.
    @Test func whatLooksDoneOffersStillOpen() async throws {
        let settled = TodayFixtures.present(TodayFixtures.state(at: "11:30", edit: TodayFixtures.settled), at: "11:30")
        try await everySize("start-looks-done-still-open", height: 2600, wide: 1300) { DayScreen(app: settled, opened: ["line:looksdone"]) }
        try await gallery.write(
            "start-looks-done-still-open-narrow", DayScreen(app: settled, opened: ["line:looksdone"]), size: CGSize(width: 320, height: 2800))
    }

    /// The close, with what was sent from Today in the owner's name: one
    /// that went, and one that may have gone.
    @Test func theCloseSaysWhatWasSentInTheOwnersName() async throws {
        let doubt = try #require(TodayFixtures.replyStates.first { $0.name == "reply-doubt" })
        let evening = Self.startDay("22:15", doubt.edit)
        try await everySize("start-close-sent", height: 3000, wide: 1900) { DayScreen(app: evening, opened: ["row:wrap"]) }
    }

    // MARK: Settings

    /// "Preparing the day" with the two fields about a session's brief:
    /// what the owner adds to every brief, several lines, and where a
    /// session starts, one line that says it holds `{prompt}`. Filled, and
    /// with nothing kept.
    @Test func settingsHoldWhatGoesWithASessionsBrief() async throws {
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
        // What the device keeps is a drawing's own: no choice made on this machine is in the picture.
        let suite = "SettingsGallery-\(UUID().uuidString)"
        let device = try #require(UserDefaults(suiteName: suite))
        defer { device.removePersistentDomain(forName: suite) }
        func form(_ state: TodayApp.State) -> some View {
            TodaySettingsForm(
                screen: screen, moss: nil, briefs: TodayFixtures.present(state, at: "11:30").briefs, words: ControlWords(), perform: { _ in },
                send: { _ in }, edit: { _ in }, device: device
            ) {
                EmptyView()
            }
        }
        let kept = TodayFixtures.state(at: "11:30") { TodayFixtures.starts(&$0) }
        let none = TodayFixtures.state(at: "11:30")
        #expect(TodayFixtures.present(kept, at: "11:30").briefs?.fields.map(\.label) == ["Added to every brief", "Where a session starts"])
        for (name, size) in [("phone", CGSize(width: 393, height: 900)), ("ipad", CGSize(width: 820, height: 900)), ("mac", CGSize(width: 620, height: 800))] {
            try await gallery.both("settings-brief-fields-\(name)", size: size) { form(kept) }
            try await gallery.both("settings-brief-fields-empty-\(name)", size: size) { form(none) }
        }
    }
}
#endif
