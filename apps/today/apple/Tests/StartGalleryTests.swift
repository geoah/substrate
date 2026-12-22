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
/// project and its tick, and no button for its first step; the reply in every state its send
/// can stand in; the brief; the mark of having gone to a thing's place;
/// "Waiting on…"; what is not with the owner; a session; what looks done;
/// the close; and the two fields of Settings. Each at an iPhone's size, an
/// iPad's upright and on its side, and a Mac's, in light and in dark. They
/// are tests of `GalleryTests`, in a file of their own, so `mise run
/// apps:gallery` writes their pictures with the rest.
extension GalleryTests {
    private var gallery: GalleryTests { self }

    /// The tasks proposal 111's fixture adds to the invented day.
    /// And the one made from the owner's own words, where a scene lays it over the day (`TodayFixtures.ownWords`).
    static let startTasks = Set(TodayFixtures.startRecords.filter { $0.kind == TodayKinds.task }.map(\.id)).union(["s-numbers"])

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
    /// with its tick on its first line, and has no button for its first
    /// step: a tap opens the row, where the step is taken. A session's
    /// row has no tick. Each row says its project before its reason, on
    /// one line where both fit and on two where they do not. "Earlier
    /// today" is Today's first line, whatever of Updates is read.
    @Test func aRowOfNextSaysItsProjectAndEndsWithItsTick() async throws {
        let day = Self.startDay()
        try await everySize("start-day", height: 1700, wide: 500) { DayScreen(app: day) }
        try await gallery.write("start-day-narrow", DayScreen(app: day), size: CGSize(width: 320, height: 1700))
        try await gallery.write(
            "start-day-large-text", DayScreen(app: day).environment(\.dynamicTypeSize, .accessibility2), size: CGSize(width: 393, height: 2600))
        // The full day at the same moment: seven tasks, each with its project and its tick.
        let full = TodayFixtures.present(TodayFixtures.state(at: "11:30") { TodayFixtures.starts(&$0) }, at: "11:30")
        try await everySize("start-day-full", height: 1700, wide: 500) { DayScreen(app: full) }
        // With nothing of what came in read yet: Updates stands over Next, three rows under its head.
        try await gallery.both("start-day-updates", size: CGSize(width: 393, height: 1300)) { DayScreen(app: Self.startDay("07:05")) }
        // What is done, shown in place under its line.
        try await gallery.write("start-day-earlier-open", DayScreen(app: day, showsDone: true), size: CGSize(width: 393, height: 2200))
    }

    /// A suggested task's row (the owner, 2 December: "why can I not
    /// complete this? what is this", then "on the row just have a sparkles
    /// icon and consider this a task"). In Next it is a task's row with
    /// the assistant's mark where a task's glyph stands, and its tick on the
    /// tick's column. The tick while it
    /// counts and once it has; a choice of its menu waiting in the tick's
    /// place, as "Won't do" does; the row opened in place to its
    /// answers; and the same task as a row of what is done, once its tick
    /// is written. At each size, at the narrowest phone, and beside the
    /// page column. The menu itself is the system's and is drawn by no
    /// picture: a long press opens it on a device.
    @Test func aSuggestedTasksRowIsATasksRowWithTheAssistantsMark() async throws {
        let morning = TodayFixtures.present(TodayFixtures.state(at: "08:20"), at: "08:20")
        let row = try #require(morning.pane.next.rows.first { $0.id == "heard:t-stefan" })
        // Its menu: its first step, then the four things done with a suggested task.
        #expect(row.row.glyph == .moss && row.row.stepEntry == row.row.menu.first && row.row.menu.count == 5)
        try await everySize("start-suggested-row", height: 1500, wide: 300) { DayScreen(app: morning, showsDone: false) }
        try await gallery.write("start-suggested-row-narrow", DayScreen(app: morning, showsDone: false), size: CGSize(width: 320, height: 1600))
        try await gallery.write(
            "start-suggested-row-large-text", DayScreen(app: morning, showsDone: false).environment(\.dynamicTypeSize, .accessibility2),
            size: CGSize(width: 393, height: 2600))
        // Its tick, pressed: the count that the same control takes back, and the row drawn finished where it stands.
        // And "Won't do", chosen from its menu: it waits in the tick's place, with the way back and no filled tick.
        let began = Date(timeIntervalSince1970: 1_800_000_000)
        for (name, command) in [("ticked", TodayCommand.done("t-stefan")), ("wont-do", .row(task: "t-stefan", .wontDo))] {
            for (phase, after) in [("counting", 1.2), ("counted", 4.0)] {
                try await gallery.write(
                    "start-suggested-row-\(name)-\(phase)",
                    DayScreen(app: morning, showsDone: false, finishing: ([command], began, began.addingTimeInterval(after))),
                    size: CGSize(width: 393, height: 1500))
            }
        }
        // Tapped, it opens in place to what was said and its answers.
        try await gallery.both("start-suggested-row-open", size: CGSize(width: 393, height: 2300)) {
            DayScreen(app: morning, opened: ["row:heard:t-stefan"], showsDone: false)
        }
        // Its tick written: it left Next, and is a row of what is done today, whose filled tick opens it again.
        let ticked = TodayFixtures.state(at: "08:22") { state in
            state.linked.records[RecordFold.key(TodayKinds.task, "t-stefan")]?.properties["status"] = "done"
            state.linked.records[RecordFold.key(TodayKinds.task, "t-stefan")]?.properties["completedAt"] = .string(
                TodayFixtures.stamp(TodayFixtures.at("08:21")))
        }
        try await gallery.both("start-suggested-row-done", size: CGSize(width: 393, height: 1900)) {
            DayScreen(app: TodayFixtures.present(ticked, at: "08:22"), showsDone: true)
        }
        // Beside the page column: the row selected, with its page.
        for (name, size) in [("duo", CGSize(width: 669, height: 951)), ("ipad-side", CGSize(width: 1180, height: 820))] {
            try await gallery.both("start-suggested-row-columns-\(name)", size: size) {
                DayScreen(app: morning, showsDone: false, selected: "row:heard:t-stefan").environment(\.arrangement, .next)
            }
        }
    }

    /// The page of every open task with the suggested tasks that wait for
    /// an answer: each in its project's group after the group's open
    /// tasks, a task's line with the assistant's mark before its words and
    /// its tick at its end. The page from its top at each size and drawn
    /// to its end; narrowed to "Suggested"; its filter opened, which
    /// counts them; one ticked and one closed from its menu, each waiting
    /// in its tick's place; and at the narrowest phone.
    @Test func thePageOfEveryOpenTaskListsTheSuggestedTasks() async throws {
        let morning = TodayFixtures.present(TodayFixtures.state(at: "08:30"), at: "08:30")
        guard case let .openTasks(page) = morning.page(.openTasks) else { return #expect(Bool(false)) }
        let suggested = page.groups.flatMap(\.rows).filter(\.suggested)
        #expect(suggested.count == 10)
        try await everySize("start-suggested-open-tasks", height: 1500, wide: 300) { DayScreen(app: morning, path: [.openTasks]) }
        try await gallery.both("start-suggested-open-tasks-long", size: CGSize(width: 393, height: 3800)) {
            DayScreen(app: morning, path: [.openTasks])
        }
        try await gallery.write(
            "start-suggested-open-tasks-ipad-long", DayScreen(app: morning, path: [.openTasks]), size: CGSize(width: 820, height: 3800))
        try await gallery.write(
            "start-suggested-open-tasks-narrow", DayScreen(app: morning, path: [.openTasks]), size: CGSize(width: 320, height: 4200))
        try await gallery.both("start-suggested-open-tasks-filter-open", size: CGSize(width: 393, height: 1500)) {
            DayScreen(app: morning, path: [.openTasks], opened: [OpenTasksPageView.filterID])
        }
        let narrowed = TodayFixtures.present(TodayFixtures.state(at: "08:30") { $0.drafts.filters.openTasks = .suggested }, at: "08:30")
        try await gallery.both("start-suggested-open-tasks-narrowed", size: CGSize(width: 393, height: 2200)) {
            DayScreen(app: narrowed, path: [.openTasks])
        }
        // One ticked, and one closed from its menu as "Won't do": each waits in its tick's place.
        let (first, second) = (try #require(suggested.first), try #require(suggested.dropFirst().first))
        let began = Date(timeIntervalSince1970: 1_800_000_000)
        for (phase, after) in [("counting", 1.2), ("counted", 4.0)] {
            try await gallery.write(
                "start-suggested-open-tasks-finishing-\(phase)",
                DayScreen(
                    app: narrowed, path: [.openTasks],
                    finishing: ([.done(first.id), .row(task: second.id, .wontDo)], began, began.addingTimeInterval(after))),
                size: CGSize(width: 393, height: 2200))
        }
    }

    /// The Tasks tab. A choice of a row's menu waits in its tick's place,
    /// and the row says which it was, as a row of the day does; "Won't do"
    /// on a suggestion waits in its thumbs-down. A suggestion that was put
    /// off stands among the others with when it comes back, and its
    /// project's head does not count it.
    @Test func whatARowsMenuChoseIsTakenBackInTheTasksTab() async throws {
        let day = TodayFixtures.state(at: "08:20") { state in
            state.linked.records["\(TodayKinds.task)/p-ticket"]?.properties["notBefore"] = .string(
                TodayFixtures.stamp(TodayFixtures.at("00:00", day: 1)))
        }
        let app = TodayFixtures.present(day, at: "08:20")
        let page = try #require(app.island.tasksPage)
        let nav = IslandNav()
        nav.selectedProjects = ["security"]
        let began = Date(timeIntervalSince1970: 1_800_000_000)
        for (phase, after) in [("counting", 1.2), ("counted", 4.0)] {
            let state = PaneViewState(showsDone: false)
            for command: TodayCommand in [.row(task: "t-proxy", .wontDo), .row(task: "p-kenji", .bad), .row(task: "p-origin", .wontDo)] {
                state.draw(command, began: began, at: began.addingTimeInterval(after))
            }
            try await gallery.both("start-tasks-tab-\(phase)", size: CGSize(width: 393, height: 760)) {
                VStack(alignment: .leading, spacing: 14) {
                    IslandTasksTab(app: app, page: page, projects: app.island.taskProjects, scope: .constant(.all))
                }
                .padding(16)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                .environment(state).environment(nav)
            }
        }
    }

    /// While the day's meetings have not been read, Today says so in one
    /// quiet line of its list, under what is done; once they are, the line
    /// is gone and they stand where it stood, on the same surface.
    @Test func todaySaysTheCalendarIsBeingRead() async throws {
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
        // A task made from the owner's own words: its brief says they said it, and that nobody asked.
        let own = Self.startDay {
            TodayFixtures.starts(&$0)
            TodayFixtures.ownWords(&$0)
        }
        try await gallery.both("start-brief-own-words", size: CGSize(width: 393, height: 1900)) {
            DayScreen(app: own, path: [.task("s-numbers")], opened: ["door:page:s-numbers:brief"])
        }
        // A brief without extra instructions can still be copied or sent to Moss.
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
    /// with nobody looking: rows of Next with no tick, each opened in place
    /// to what it asked or said last and the button that opens the session.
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

    @Test func updatesShowTheSourceAndItsAgentResultTogether() async throws {
        var state = TodayFixtures.state(at: "11:30")
        state.exchanges = [
            Exchange(
                id: "review-check", subject: .task("t-keys"), scope: "task:t-keys:run:review-check",
                question: "Check the order", text: "The supplier confirmed the order. **No further review is needed.**",
                state: .done, at: TodayFixtures.at("11:28"), title: "Check the order", actionTitle: "Summarize thread")
        ]
        let app = TodayFixtures.present(state, at: "11:30")
        guard case let .updates(page) = app.page(.updates), case let .openTasks(tasks) = app.page(.openTasks) else {
            Issue.record("Missing pages")
            return
        }
        let feed = IslandUpdateFeed(page: page, runs: app.runs)
        let group = try #require(feed.groups.first { $0.entries.contains { !$0.runs.isEmpty } })
        let nav = IslandNav()
        nav.selectedProject = group.id
        nav.opened.insert("island:update:agent:task:t-keys")
        let projects = IslandProjectOption.options(tasks: tasks, updates: page, tab: .updates, feed: feed)
        try await gallery.write(
            "updates-agent-result",
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    IslandUpdatesTab(page: page, feed: feed, projects: projects, scope: .constant(.all))
                }.padding()
            }.environment(PaneViewState(showsDone: false)).environment(nav), size: CGSize(width: 560, height: 1200))
    }

    @Test func taskPageDrawsMarkdownAndAnActionableClosure() async throws {
        let state = TodayFixtures.state(at: "08:40") { state in
            state.requests.append(
                Record(
                    id: "gallery-closure", kind: TodayKinds.patchRequest,
                    properties: [
                        "target": .string("\(TodayKinds.task)/t-keys"), "decision": "proposed",
                        "diff": ["properties": ["status": "done"]], "rationale": "The linked review is complete.",
                    ]))
        }
        guard case var .task(page) = TodayFixtures.present(state, at: "08:40").page(.task("t-keys")) else {
            Issue.record("Missing task page")
            return
        }
        page.card.originKind = .githubPR
        page.card.details = "## Review notes\n\n- Read the **change**.\n- Check the [review](https://example.org/review).\n\n```swift\nlet complete = true\n```"
        #expect(page.card.closure != nil)
        try await gallery.write(
            "task-page-markdown-closure",
            VStack(alignment: .leading, spacing: 8) {
                IslandTaskPage(page: page)
            }.padding().environment(PaneViewState(showsDone: false)), size: CGSize(width: 500, height: 1180))
    }

    // MARK: Settings

    /// The optional instructions in "Preparing the day", filled and empty.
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
        #expect(TodayFixtures.present(kept, at: "11:30").briefs?.fields.map(\.label) == ["Added to every brief"])
        for (name, size) in [("phone", CGSize(width: 393, height: 900)), ("ipad", CGSize(width: 820, height: 900)), ("mac", CGSize(width: 620, height: 800))] {
            try await gallery.both("settings-brief-fields-\(name)", size: size) { form(kept) }
            try await gallery.both("settings-brief-fields-empty-\(name)", size: size) { form(none) }
        }
    }
}
#endif
