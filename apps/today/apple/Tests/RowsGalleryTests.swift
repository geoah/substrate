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
/// rows and cards), drawn from the core's own invented day: a row of each
/// kind in Next, with the paragraph that says where it is and why it is
/// here, on the lists that draw the same tasks, opened, counting down and
/// closed from its menu; a long project name, a row on no project, a
/// routine's line with its time among the meetings' lines, an opened row
/// with its tick, the suggested tasks' page with a row closed, opened and
/// answered from its tick and its menu, what looks done and what is not
/// with the owner under long names, a wide row, and a direct message's
/// "Since then". They are tests of `GalleryTests`, in a file of their own,
/// so `mise run apps:gallery` writes their pictures with the rest.
extension GalleryTests {
    private var gallery: GalleryTests { self }

    /// A name long enough to need cutting on a phone, and a task's name
    /// that runs to more than two lines.
    static let longProject = "Customer onboarding and partner integrations"
    static let longTask = "Agree with the three regional leads which of the onboarding steps can be dropped before the partner integrations go live in January"

    /// The day where each thing starts, with Lantern under a long name.
    static func longNames(_ clock: String = "11:30", _ more: @escaping (inout TodayApp.State) -> Void = { _ in }) -> TodayPresentation {
        startDay(clock) { state in
            TodayFixtures.starts(&state)
            state.linked.records[RecordFold.key(TodayKinds.list, "lantern")]?.properties["name"] = .string(longProject)
            state.linked.records[RecordFold.key(TodayKinds.task, "s-capacity")]?.properties["name"] = .string(longTask)
            more(&state)
        }
    }

    /// A reason longer than a line, as a check's own words are.
    static let longReason = "The regional leads asked twice this week and cannot plan the partner launch until they hear which steps stay"

    /// The day with a row of each kind in Next, seven of them: a task with
    /// a short title on a project; one with a long title on a project with
    /// a long name and a long reason, whose first step is a session; one
    /// on no project; a step of a task, which says its task after its
    /// project; a session that asked something; a suggested task; and one
    /// the owner flagged High, whose first step is to answer.
    static func kinds(_ clock: String = "11:30") -> TodayPresentation {
        let kept: Set<String> = ["s-latency", "s-export", "s-pilot", "s-pr1", "t-vigil", "r-books"]
        let state = TodayFixtures.state(at: clock) { state in
            TodayFixtures.starts(&state)
            func edit(_ kind: String, _ id: String, _ change: (inout Record) -> Void) {
                let key = RecordFold.key(kind, id)
                guard var record = state.linked.records[key] else { return }
                change(&record)
                state.linked.records[key] = record
            }
            // A suggested task someone waits for: one the morning's answers made a task is a suggestion again.
            edit(TodayKinds.task, "p-marcus") { $0.properties["status"] = "proposed" }
            // On no project, and due today.
            let made = TodayFixtures.stamp(TodayFixtures.at("09:00", day: -3))
            state.linked.records[RecordFold.key(TodayKinds.task, "r-books")] = Record(
                id: "r-books", kind: TodayKinds.task,
                properties: ["name": "Return the library books", "priority": "none", "status": "open", "dueDay": "2026-11-19"], version: 1,
                createdAt: made, updatedAt: made)
            for (key, record) in state.linked.records
            where record.kind == TodayKinds.task && record["status"]?.text == "open" && !kept.contains(record.id) {
                state.linked.records[key] = nil
            }
            // A long title on a project with a long name, and a reason in a check's own words.
            edit(TodayKinds.list, "extapi") { $0.properties["name"] = .string(longProject) }
            edit(TodayKinds.task, "s-export") { $0.properties["name"] = .string(longTask) }
            edit(TodayKinds.advice, "s-export") { advice in
                advice.properties["waiting"] = .string(longReason)
                advice.properties["asker"] = nil
                advice.properties["askedAt"] = nil
            }
            // Flagged High by the owner, with someone waiting for the answer.
            edit(TodayKinds.task, "s-pilot") { $0.properties["priority"] = "high" }
            edit(TodayKinds.advice, "s-pilot") { $0.properties["waiting"] = "Lena Fischer, since Wednesday 18 November" }
            // The step's task comes back tomorrow, so the step that is due today stands in Next as itself.
            edit(TodayKinds.task, "t-vigil") { task in
                task.properties["name"] = "Triage the Vigil findings"
                task.properties["notBefore"] = .string(TodayFixtures.stamp(TodayFixtures.at("09:00", day: 1)))
            }
            // One session, which asked something: the one that finished unseen is gone.
            state.linked.records[RecordFold.key(TodayKinds.session, "studio-c3")] = nil
        }
        return TodayFixtures.present(state, at: clock)
    }

    /// The row of a task on every list (the owner, 3 December, of Next:
    /// "I have the task name, and underneath it I have the project name,
    /// which takes up way too much space. Then it says 'due today'"). Next
    /// with a row of each kind: under each title one paragraph, the
    /// project's tile, its name and the reason, which runs to a second line
    /// where it must; no button for a first step on any closed row. At
    /// each size, at the narrowest phone, at a large text size and beside
    /// the page column. A row opened for each step that is taken in it,
    /// so the step's button is seen in the card. The same tasks on the
    /// page of every open task and on their project's page, where the
    /// project is the list's head and the row is its title and its line.
    /// And a tick counting down, a row closed as "Won't do", and what is
    /// done today, crossed out.
    @Test func theRowOfATaskSaysWhereItIsAndWhyInOneParagraph() async throws {
        let day = Self.kinds()
        let rows = day.pane.next.rows.map(\.row)
        #expect(rows.count == 7, "\(rows.map(\.id))")
        #expect(rows.contains { $0.project?.name == "Lantern" && $0.stripe.flag == nil && $0.glyph == .task })
        #expect(rows.contains { $0.project?.name == Self.longProject && $0.title == Self.longTask && $0.line == Self.longReason })
        #expect(rows.contains { $0.project == nil && $0.place == nil && $0.line == "Due today" })
        #expect(rows.contains { $0.project?.name == "Security hardening, in Triage the Vigil findings" })
        #expect(rows.contains { $0.place != nil && $0.trailing == .opens })
        #expect(rows.contains { $0.glyph == .moss && $0.stripe.suggested })
        #expect(rows.contains { $0.stripe.flag == .high && !$0.stripe.suggested && $0.step?.kind == .answer })
        // No closed row has a button for its step: the step is the first entry of its menu.
        #expect(rows.filter { $0.step != nil }.count >= 4 && rows.allSatisfy { $0.step == nil || $0.stepEntry == $0.menu.first })

        try await everySize("rows-kinds", height: 1500, wide: 300) { DayScreen(app: day, showsDone: false) }
        try await gallery.write("rows-kinds-narrow", DayScreen(app: day, showsDone: false), size: CGSize(width: 320, height: 1700))
        try await gallery.both("rows-kinds-large-text", size: CGSize(width: 393, height: 1900)) {
            DayScreen(app: day, showsDone: false).environment(\.dynamicTypeSize, .accessibility2)
        }
        // Beside the page column: two columns on an iPhone Duo held upright, three on an iPad on its side.
        for (name, size) in [("duo", CGSize(width: 669, height: 951)), ("ipad-side", CGSize(width: 1180, height: 820))] {
            try await gallery.both("rows-kinds-columns-\(name)", size: size) {
                DayScreen(app: day, showsDone: false).environment(\.arrangement, .next)
            }
        }
        // Opened, a row holds its first step: the brief with "Start a session", and the reply with its Send.
        try await gallery.both("rows-kinds-open-session", size: CGSize(width: 393, height: 2600)) {
            DayScreen(app: day, opened: ["row:task:s-export"], showsDone: false)
        }
        try await gallery.both("rows-kinds-open-answer", size: CGSize(width: 393, height: 2600)) {
            DayScreen(app: day, opened: ["row:task:s-pilot"], showsDone: false)
        }
        // The same tasks where a list has its project for its head: the row is its title, its line and its tick.
        try await gallery.both("rows-kinds-open-tasks", size: CGSize(width: 393, height: 1700)) { DayScreen(app: day, path: [.openTasks]) }
        try await gallery.both("rows-kinds-project", size: CGSize(width: 393, height: 1500)) { DayScreen(app: day, path: [.project("lantern")]) }
        // A tick counting down and counted, a row closed as "Won't do" from its menu, whose paragraph says the
        // choice where its reason stood, and what is done today, crossed out under "Earlier today".
        let began = Date(timeIntervalSince1970: 1_800_000_000)
        for (phase, after) in [("counting", 1.2), ("counted", 4.0)] {
            try await gallery.both("rows-kinds-finishing-\(phase)", size: CGSize(width: 393, height: 2200)) {
                DayScreen(
                    app: day, showsDone: true,
                    finishing: ([.done("s-latency"), .row(task: "s-pilot", .wontDo)], began, began.addingTimeInterval(after)))
            }
        }
    }

    /// A project's name too long for a line under a task's title is cut
    /// at that line's end, and the reason has the second line whole, on a
    /// phone, at the narrowest phone, and in a column of a phone's width.
    /// At an accessibility text size the name runs on and nothing is cut.
    /// On a row wide enough the project and the reason are one line.
    @Test func aLongProjectNameIsCutAndItsReasonKeepsItsLine() async throws {
        let day = Self.longNames()
        #expect(day.pane.next.rows.contains { $0.row.project?.name == Self.longProject })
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

    /// The day's one column of times: a routine's line of Today has
    /// its time where the meetings' lines have theirs, and what it holds
    /// under its name's line; a routine of one thing is its time and its
    /// name. Opened, a routine is as it was. At a large text size the time
    /// stands over the name, and the tick still ends the name's line.
    @Test func aRoutinesLineHasItsTimeInTheMeetingsTimeColumn() async throws {
        let clock = Self.startDay().pane.today.items
        func routine(_ index: Int) -> Row? {
            if case let .row(row) = clock[index], row.time != nil { row } else { nil }
        }
        func isMeeting(_ index: Int) -> Bool {
            if case .meeting = clock[index] { true } else { false }
        }
        // A group of several between two meetings, and one thing alone under a meeting.
        let among = try #require(clock.indices.dropFirst().dropLast().first { routine($0)?.line != nil && isMeeting($0 - 1) && isMeeting($0 + 1) })
        let single = try #require(clock.indices.dropFirst().first { index in routine(index).map { $0.line == nil } == true && isMeeting(index - 1) })
        let (group, alone) = (try #require(routine(among)), try #require(routine(single)))
        // The same row before its logs are read: it waits, at its time.
        var waiting = alone
        waiting.id += ":unread"
        waiting.line = "Reading\u{2026}"
        waiting.trailing = .waits
        let sheet = RoutineTimes(
            among: Array(clock[(among - 1) ... (among + 1)]), after: Array(clock[(single - 1) ... single]), group: group.id, alone: alone.id,
            waiting: waiting)
        try await everySize("rows-routine-times", height: 1700, wide: 700) { sheet }
        try await gallery.write("rows-routine-times-narrow", sheet, size: CGSize(width: 320, height: 1900))
        try await gallery.both("rows-routine-times-large-text", size: CGSize(width: 393, height: 2000)) {
            sheet.environment(\.dynamicTypeSize, .accessibility2)
        }
    }

    /// A routine's line among the lines of Today, closed and opened, each
    /// case under a short caption. They are drawn as Today draws its own:
    /// one list, so the routine shares the meetings' surface.
    struct RoutineTimes: View {
        var among: [PaneItem]
        var after: [PaneItem]
        var group: String
        var alone: String
        var waiting: Row

        var body: some View {
            ComponentSheets.Sheet {
                ComponentSheets.Case(caption: "A routine among meetings: its time stands in their column, and what it holds under it", carded: false) {
                    PaneItemsView(items: among, named: true)
                }
                ComponentSheets.Case(caption: "A routine of one thing is its time and its name", carded: false) {
                    PaneItemsView(items: after, named: true)
                }
                ComponentSheets.Case(caption: "Opened, it is as it was: it says when it is due under its name", carded: false) {
                    PaneItemsView(items: after, named: true).environment(ComponentSheets.opened("row:" + alone))
                }
                ComponentSheets.Case(caption: "Opened, a group of several lists what it holds", carded: false) {
                    PaneItemsView(items: among, named: true).environment(ComponentSheets.opened("row:" + group))
                }
                ComponentSheets.Case(caption: "Not read yet: it waits, at its time", carded: false) {
                    PaneItemsView(items: [.row(waiting)])
                }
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
