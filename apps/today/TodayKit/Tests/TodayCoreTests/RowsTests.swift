import Foundation
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import Testing

@testable import TodayCore

// One row for a task, everywhere (the interface review's decisions on rows
// and cards): what the core says of a task's row on each list that draws
// one, so a view draws Next's row on all of them; the brief as parts a view
// draws on its card; a choice's line that says what it stands at; and what
// a direct message's "Since then" draws at once.

/// The invented day with proposal 111's records, as the app presents it.
private func app(_ clock: String = "11:30", edit: @escaping (inout TodayApp.State) -> Void = { _ in }) -> TodayPresentation {
    TodayFixtures.present(state(clock, edit: edit), at: clock)
}

private func state(_ clock: String = "11:30", edit: @escaping (inout TodayApp.State) -> Void = { _ in }) -> TodayApp.State {
    TodayFixtures.state(at: clock) { state in
        TodayFixtures.starts(&state)
        edit(&state)
    }
}

private func engine(_ clock: String = "11:30", edit: @escaping (inout TodayApp.State) -> Void = { _ in }) -> DayEngine {
    DayEngine(TodayPresenter.day(state(clock, edit: edit), now: TodayFixtures.at(clock), calendar: TodayFixtures.calendar))
}

private func emptyTick(_ id: String) -> ButtonPresentation {
    ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .secondary, command: .done(id))
}

/// A task of the invented day, which a test names by an id it holds.
private func task(_ engine: DayEngine, _ id: String) -> TaskItem { engine.day.task(id)! }

@Suite("One row for a task, everywhere", .timeLimit(.minutes(10)))
struct RowsTests {
    // MARK: A session's row

    @Test func aSessionsRowSaysWhatRunsItWhereATasksProjectStands() throws {
        let day = app()
        let engine = engine()
        // A session that asked something is a row of Next (rule 4), whatever else the day's seven hold.
        let asked = engine.nextRow(try #require(engine.sessionsNeeding.first { $0.id == "studio-b2" })).row
        #expect(asked.id == "session:studio-b2")
        // Its name; what runs it and where, once, where a task's project stands; why it is here; and its step, Open.
        #expect(asked.title == "Draft the migration plan" && asked.project == nil)
        #expect(asked.place == "Claude Code on studio")
        #expect(asked.line == "Asked you something Tue 17 Nov 12:29" && asked.step?.title == "Open")
        // It is no task: it has no tick, and ends with the arrow of what opens in place. A long press offers its
        // step and nothing that is a task's.
        #expect(asked.trailing == .opens && asked.menu.map(\.title) == ["Open the session"] && asked.stepEntry == asked.menu.first)
        // A task's row says no place: its project is where it is.
        let first = try #require(day.pane.next.rows.first { $0.row.project != nil }).row
        #expect(first.place == nil)
        #expect(day.pane.next.rows.allSatisfy { $0.row.place == nil || $0.rule == .session })
        // On the page of what is not with the owner, a session that runs says the same of itself.
        guard case let .notWithYou(page) = day.page(.notWithYou) else { return #expect(Bool(false)) }
        let running = try #require(page.sessions.first)
        #expect(running.place == "Claude Code on studio" && running.line == "Running, last active today 11:28" && running.step?.title == "Open")
    }

    // MARK: Looks done, and not with you now

    @Test func aTaskThatLooksDoneIsATasksRowWithItsProjectItsTickAndItsMenu() throws {
        let engine = DayEngine(
            TodayPresenter.day(TodayFixtures.state(at: "11:30", edit: TodayFixtures.settled), now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        let rows = engine.lookDone.map(engine.looksDoneRow)
        #expect(rows.count == 3)
        for row in rows {
            let task = try #require(engine.day.task(row.id))
            // The project it is on, as a row of Next says it: its own name, alone.
            #expect(row.project?.id == task.list && row.project?.name == engine.day.list(task.list)?.name)
            // An empty tick, which finishes it; "Still open", told with its task; and a task's menu.
            #expect(row.tick == emptyTick(row.id))
            #expect(row.still?.title == "Still open" && row.still?.said == "Still open: \(task.name)")
            #expect(row.still?.command == .start(.stillOpen(task: row.id)))
            #expect(row.menu.map(\.title) == ["Done", "Won't do"] && row.menu.first?.command == .done(row.id))
        }
        // What the opened row holds: the line the check quotes, and what it rests on.
        let quota = try #require(rows.first { $0.id == "d-quota" })
        #expect(quota.quote == "Quota is up to 2 TB as of this morning." && quota.evidence?.label == "What shows it is done")
    }

    @Test func whatAnOpenTasksCheckRestsOnIsReadForItsPageAtTheSource() {
        // "What shows it is done" links to the record's page at its source as well as to the record: the root
        // reads that page for an open task as it does for a suggestion.
        let path = TodayFixtures.said("m-quota-raised")
        var settled = TodayFixtures.state(at: "11:30", edit: TodayFixtures.settled)
        settled.sources[path] = nil
        // Every other page is read and settled: this one is what is still wanted.
        settled.sourcesChecked = Set(settled.sources.keys)
        #expect(TodayApp.missingSources(settled).contains(path))
        // Read once, it is asked for no more.
        settled.sourcesNone.insert(path)
        #expect(!TodayApp.missingSources(settled).contains(path))
        // Once read, the opened row has both ways out.
        let read = DayEngine(
            TodayPresenter.day(TodayFixtures.state(at: "11:30", edit: TodayFixtures.settled), now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        let quota = read.lookDone.first { $0.id == "d-quota" }.map(read.looksDoneRow)
        #expect(quota?.evidence?.links.map(\.title) == ["Slack", "Record"])
    }

    @Test func aTaskTheOwnerWaitsOnSomeoneForIsATasksRowWithItsTick() throws {
        guard case let .notWithYou(page) = app().page(.notWithYou) else { return #expect(Bool(false)) }
        let row = try #require(page.waiting.first { $0.id == "s-capacity" })
        // Its project, who has it, who waits on the owner for it, "Give it to me", its tick and its menu.
        #expect(row.project?.name == "Lantern" && row.line == "Waiting on Andrei since Wed 18 Nov")
        #expect(row.waiting == "Lena asked Wed 18 Nov 09:48")
        #expect(row.give?.title == "Give it to me" && row.give?.said == "Give it to me: Get the capacity numbers to Lena")
        #expect(row.tick == emptyTick("s-capacity") && row.menu.map(\.title) == ["Done", "Won't do"])
    }

    // MARK: The suggested tasks' page

    @Test func aRowOfTheSuggestedTasksPageIsASuggestedTasksRowAsInNext() throws {
        guard case let .suggested(page) = TodayFixtures.present(TodayFixtures.state(at: "08:30"), at: "08:30").page(.suggested) else {
            return #expect(Bool(false))
        }
        let engine = DayEngine(TodayPresenter.day(TodayFixtures.state(at: "08:30"), now: TodayFixtures.at("08:30"), calendar: TodayFixtures.calendar))
        #expect(!page.items.isEmpty)
        for item in page.items where item.told == nil {
            let task = try #require(engine.day.task(item.id))
            // Its tick answers it "Done", told with its task, and its menu is the five its row of Next has.
            #expect(item.tick?.command == .done(item.id) && item.tick?.said == "Done: \(task.name)")
            #expect(item.menu.map(\.title) == ["Keep as a task", "Done", "Won't do", "Bad suggestion", "Not mine"])
            // While the page lists every project, the row says which it is on.
            #expect(item.project?.id == engine.day.list(task.list)?.id)
        }
        #expect(page.items.contains { $0.project != nil })
        // The row in Next and the row here are one thing: the same tick, and the same menu after the first step a
        // row of Next offers first.
        let next = try #require(
            engine.nextThings.compactMap { thing -> Row? in
                if case let .task(entry) = thing, entry.task.isProposed { engine.nextRow(entry).row } else { nil }
            }.first)
        let same = try #require(page.items.first { "heard:" + $0.id == next.id })
        let tick = try #require(same.tick)
        #expect(next.trailing == .tick(tick) && next.menu.filter { $0 != next.stepEntry } == same.menu && next.project == same.project)
    }

    @Test func narrowedToOneProjectASuggestedRowDoesNotSayItsProject() throws {
        let all = TodayFixtures.present(TodayFixtures.state(at: "08:30"), at: "08:30")
        guard case let .suggested(page) = all.page(.suggested) else { return #expect(Bool(false)) }
        let list = try #require(page.items.compactMap(\.project).first?.id)
        let narrowed = TodayFixtures.present(TodayFixtures.state(at: "08:30") { $0.drafts.filters.suggested = list }, at: "08:30")
        guard case let .suggested(one) = narrowed.page(.suggested) else { return #expect(Bool(false)) }
        // The filter's line says the project: no row says it again.
        #expect(!one.items.isEmpty && one.items.allSatisfy { $0.project == nil })
        #expect(one.filter?.value == page.items.compactMap(\.project).first?.name)
    }

    @Test func aSuggestionAnsweredInWordsHasNeitherTickNorMenu() throws {
        // Answered in the owner's own words, it is with the assistant: nothing more is asked of it, and its row
        // offers nothing that would answer it again.
        guard case let .suggested(page) = fixture("today-suggested-told").page(.suggested) else { return #expect(Bool(false)) }
        let told = try #require(page.items.first { $0.told != nil })
        #expect(told.tick == nil && told.menu.isEmpty)
    }

    @Test func thePageSaysHowItIsAnsweredOnceAndItsBarSaysOnlyWhatSaveWillDo() throws {
        guard case let .suggested(page) = TodayFixtures.present(TodayFixtures.state(at: "08:30"), at: "08:30").page(.suggested) else {
            return #expect(Bool(false))
        }
        // With nothing chosen: the page says how to choose, and the bar is its Save alone, which cannot be pressed.
        #expect(page.hint == "Choose an answer on any row. Nothing is written until you save.")
        #expect(page.save.line == nil && page.save.save.title == "Save" && !page.save.save.enabled)
        // With an answer chosen the bar says what the Save will do, and the page still says how it works, once.
        let id = try #require(page.items.first { $0.told == nil }?.id)
        let picked = TodayFixtures.present(TodayFixtures.state(at: "08:30") { $0.drafts.suggested[id] = .task }, at: "08:30")
        guard case let .suggested(chosen) = picked.page(.suggested) else { return #expect(Bool(false)) }
        #expect(chosen.hint == page.hint && chosen.save.line == "1 is kept as a task." && chosen.save.save.title == "Save 1 answer")
        // A page that lists nothing says that, and no more.
        guard case let .suggested(none) = fixture("today-next-empty").page(.suggested) else { return #expect(Bool(false)) }
        #expect(none.groups.isEmpty && none.hint == nil && none.empty != nil)
    }

    // MARK: A task's page

    @Test func aTasksPageEndsItsTitleWithItsTickAndItsCardHasNoDone() throws {
        let day = TodayFixtures.present(TodayFixtures.state(at: "08:30"), at: "08:30")
        // A suggested task's page: the tick answers it "Done", as its row's does.
        guard case let .task(suggested) = day.page(.task("t-stefan")) else { return #expect(Bool(false)) }
        #expect(suggested.suggestion != nil && suggested.tick?.command == .done("t-stefan"))
        #expect(suggested.tick?.said == "Done: \(suggested.title)" && suggested.tick?.role == .secondary)
        // An open task's: the empty tick that finishes it.
        guard case let .task(open) = app().page(.task("s-pilot")) else { return #expect(Bool(false)) }
        #expect(open.tick == emptyTick("s-pilot"))
    }

    // MARK: The brief

    @Test func aBriefIsItsTextAndTheSameInPartsAViewDraws() throws {
        let engine = engine()
        // Someone's ask, quoted by a check, with a first step that is a session.
        let export = try #require(engine.sessionBrief(task(engine, "s-export")))
        #expect(export.first && export.opening == DayEngine.briefOpening(.asked))
        #expect(export.over == ["Priya asked Wed 18 Nov 15:20, in Linear:"])
        #expect(export.quote == "The nightly export took 41 minutes on Tuesday, up from 12. Can someone find out why?")
        #expect(export.links.map(\.title) == ["Linear", "Record"])
        // The text is the parts, in their order, with the marks a plain text needs: nothing is drawn that is
        // not handed over, and the name the card's title says is in the text alone.
        let quoted = (export.quote ?? "").split(separator: "\n", omittingEmptySubsequences: false).map { "> " + $0 }
        let text = [
            export.opening, (export.over + quoted).joined(separator: "\n"), export.links.map { "\($0.title): \($0.url)" }.joined(separator: "\n"),
            "Task: Find out why the export job slowed down",
        ].joined(separator: "\n\n")
        #expect(export.brief == text && export.prompt.hasPrefix(text))
        // The card does not draw the same links a second time under a brief drawn in full.
        #expect(engine.taskCard(task(engine, "s-export")).links.isEmpty)
        // Behind its line, the card keeps its own.
        let contract = engine.taskCard(task(engine, "s-contract"))
        #expect(contract.brief?.first == false && !contract.links.isEmpty && contract.brief?.links.map(\.url).contains(contract.links[0].url) == true)
    }

    @Test func aBriefOfTheOwnersOwnWordsSaysSoOverItsQuotation() throws {
        let engine = engine { TodayFixtures.ownWords(&$0) }
        let brief = try #require(engine.sessionBrief(task(engine, "s-numbers")))
        #expect(brief.opening == DayEngine.briefOpening(.mine))
        #expect(brief.over == ["What I said, Wed 18 Nov 17:10, in Slack, #launch:"])
        #expect(brief.quote == "I will send the load test numbers once the run is in.")
    }

    @Test func aBriefThatQuotesOnlyTheTasksNameDrawsNoQuotation() throws {
        // A task with no words of its own and nothing a check quoted: the text quotes its name, said to be the
        // task as it was written down. The card's title has said the name, so a view draws no quotation of it.
        let engine = engine { state in
            let key = RecordFold.key(TodayKinds.task, "s-contract")
            state.linked.records[key]?.properties["details"] = nil
            state.linked.records[RecordFold.key(TodayKinds.advice, "s-contract")] = nil
        }
        let task = task(engine, "s-contract")
        let brief = try #require(engine.sessionBrief(task))
        #expect(brief.brief.contains("The task as it was written down:\n> \(task.name)") && !brief.brief.contains("Task: "))
        #expect(brief.quote == nil && !brief.over.contains(DayEngine.briefWritten))
        // What says where it is from stays, where a record says.
        #expect(brief.over.allSatisfy { $0.hasSuffix(".") } && brief.opening == DayEngine.briefOpening(.task))
    }

    // MARK: A line that opens a list of choices

    @Test func waitingOnSaysWhoOrThatItIsNobody() throws {
        let engine = engine()
        // Nobody chosen and nobody suggested: the line says so, in the words a value is said in.
        let pilot = try #require(engine.holding(task(engine, "s-pilot"))?.door)
        #expect(pilot.label == "Waiting on\u{2026}" && pilot.value == "Nobody" && pilot.pills.isEmpty)
        // Who a check suggests, with the pill: nothing claims it is so.
        let latency = try #require(engine.holding(task(engine, "s-latency"))?.door)
        #expect(latency.value == "Dana" && latency.pills == [.suggested])
        // Who the owner chose.
        let capacity = try #require(engine.holding(task(engine, "s-capacity"))?.door)
        #expect(capacity.value == "Andrei" && capacity.pills.isEmpty && capacity.options.selected?.name == "Andrei Popa")
    }

    // MARK: Since then

    private func message(_ clock: String, day: Int = 0, _ name: String, _ text: String, mine: Bool = false) -> ThreadMessage {
        ThreadMessage(ts: TodayFixtures.slackTS(clock, day: day), at: TodayFixtures.at(clock, day: day), name: name, mine: mine, text: text)
    }

    @Test func aDirectMessagesSinceThenDrawsUpToTheOwnersFirstReplyAndFoldsTheRest() throws {
        // The pilot ask is a direct message with no thread: what was read is the conversation since.
        let shown = [
            message("19:20", day: -1, "Lena Fischer", "No rush tonight."), message("19:22", day: -1, "Lena Fischer", "Tomorrow is fine."),
            message("19:30", day: -1, "You", "We have a call later today.", mine: true), message("08:10", "Lena Fischer", "Lunch on Friday?"),
            message("08:11", "You", "Yes.", mine: true), message("09:02", "Lena Fischer", "Did you see the offsite notes?"),
        ]
        let engine = engine { state in
            var draft = ReplyDraft()
            draft.shown = shown
            draft.readAt = TodayFixtures.at("11:29")
            state.starts.replies["s-pilot"] = draft
        }
        let since = try #require(engine.reply(task(engine, "s-pilot"))?.since)
        // Up to and including the owner's own first reply; the rest behind one line that says how many.
        #expect(since.lines.map(\.text) == ["No rush tonight.", "Tomorrow is fine.", "We have a call later today."])
        #expect(since.rest.map(\.text) == ["Lunch on Friday?", "Yes.", "Did you see the offsite notes?"])
        #expect(since.more == "3 more in this conversation" && since.note == "Read at 11:29.")
        // A person's whole name once, then their first name, through what is drawn and what is folded.
        #expect((since.lines + since.rest).map(\.who) == ["Lena Fischer", "Lena", "You", "Lena", "You", "Lena"])
    }

    @Test func aConversationTheOwnerHasNotAnsweredInIsDrawnWhole() throws {
        // Nothing says where the ask's own exchange ends: nothing is folded away.
        let engine = engine { state in
            var draft = ReplyDraft()
            draft.shown = TodayFixtures.pilotSince
            draft.readAt = TodayFixtures.at("11:29")
            state.starts.replies["s-pilot"] = draft
        }
        let since = try #require(engine.reply(task(engine, "s-pilot"))?.since)
        #expect(since.lines.count == 2 && since.rest.isEmpty && since.more == nil)
        #expect(since.lines.map(\.who) == ["Lena Fischer", "Lena"])
    }

    @Test func aThreadIsTheAsksOwnAndIsDrawnWhole() throws {
        // The latency ask stands in a channel: its reply goes into its thread, which is about the ask alone.
        let engine = engine { state in
            var draft = ReplyDraft()
            draft.shown = [
                message("13:10", day: -1, "Dana Whitfield", "I can pull them."), message("13:12", day: -1, "You", "Thanks.", mine: true),
                message("09:40", "Dana Whitfield", "Still on it."),
            ]
            draft.readAt = TodayFixtures.at("11:29")
            state.starts.replies["s-latency"] = draft
        }
        let task = task(engine, "s-latency")
        #expect(engine.replyTarget(task)?.thread != nil)
        let since = try #require(engine.reply(task)?.since)
        #expect(since.lines.count == 3 && since.rest.isEmpty && since.more == nil)
        #expect(since.lines.map(\.who) == ["Dana Whitfield", "You", "Dana"])
    }

    // MARK: The priorities' page

    @Test func aPriorityIsNamedByItsOwnNameWithWhereItIsUnderIt() throws {
        // A flagged project inside another: its own name has the row's width, and its path is its own line.
        let nested = TodayFixtures.state(at: "11:30") { state in
            let key = RecordFold.key(TodayKinds.list, "kitchen")
            state.linked.records[key]?.properties["priority"] = "medium"
        }
        guard case let .priorities(page) = TodayFixtures.present(nested, at: "11:30").page(.priorities) else { return #expect(Bool(false)) }
        let engine = DayEngine(TodayPresenter.day(nested, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar))
        for entry in page.entries + page.suggested {
            let list = try #require(engine.day.list(entry.id))
            #expect(entry.name == list.name && entry.path == engine.within(list))
        }
        // "Remove" is the entry's own, told with its project, for a view to offer behind a long press.
        let first = try #require(page.entries.first)
        #expect(first.remove?.title == "Remove" && first.remove?.said == "Remove: \(first.name)")
        #expect(first.remove?.command == .removePriority(project: first.id))
    }

    private func fixture(_ name: String) -> TodayPresentation {
        TodayFixtures.all.first { $0.name == name }!.app
    }
}
