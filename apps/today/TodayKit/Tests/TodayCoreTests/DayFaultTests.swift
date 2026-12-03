import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateDevice
import SubstrateLocal
import SubstrateRuntime
import SubstrateScreens
import SubstrateTesting
import Testing

@testable import TodayCore

private func engine(_ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) -> DayEngine {
    DayEngine(TodayPresenter.day(TodayFixtures.state(at: clock, edit: edit), now: TodayFixtures.at(clock), calendar: TodayFixtures.calendar))
}

private func environment(_ clock: String) -> AppEnvironment {
    var environment = AppEnvironment.testing(clock: TestClock(now: TodayFixtures.at(clock)))
    environment.timeZone = TodayFixtures.zone
    return environment
}

/// The root at a moment of the invented day, laid over through its own
/// events, with the device never asked whether it may remind.
private func load(_ harness: ControllerHarness<TodayApp>, _ clock: String, edit: (inout TodayApp.State) -> Void = { _ in }) async {
    let state = TodayFixtures.state(at: clock, edit: edit)
    await harness.deliver(.discovered(TodayFixtures.discovery))
    await harness.deliver(.records(.loaded(Array(state.linked.records.values), cursor: nil, queue: [])))
    await harness.deliver(
        .localRead(
            notes: state.notes, windows: state.windows, sources: state.sources, moss: nil, at: TodayFixtures.at(clock),
            today: CivilDay(year: 2026, month: 11, day: 19), zone: TodayFixtures.zone.identifier))
    await harness.deliver(.windowsRead(state.windows, requests: state.requests, stale: []))
    await harness.deliver(.contactsRead(Array(state.contacts.values), asked: []))
    await harness.deliver(.permission(.notAsked))
    harness.clearTrace()
}

/// The faults the review of 1 December found in the day that hold whatever
/// its order is (proposal 111, "Faults fixed whatever the design").
@Suite("What the day got wrong whatever its order", .timeLimit(.minutes(10)))
struct DayFaultTests {
    // MARK: The permission to remind

    @Test func thePermissionToRemindIsAskedOnALookAtADayWithARoutineAheadAndNeverOnATick() async throws {
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("07:05"), performsEffects: false)
        await load(harness, "07:05")
        // A tick asks for nothing: the alert covered the three seconds in which it is taken back.
        let routine = try #require(engine("07:05").todaysRoutines.first)
        await harness.send(.log(row: routine.id, done: true))
        #expect(!harness.effects.contains(.askPermission))
        // A look at a day that holds a routine still to come is where a reminder is first needed.
        harness.clearTrace()
        await harness.send(.looked)
        #expect(harness.effects.filter { $0 == .askPermission }.count == 1)
        // Once the device has answered it is not asked again, whatever the answer.
        for answer in [NotificationPermission.off, .on, .notTimeSensitive] {
            await harness.deliver(.permission(answer))
            harness.clearTrace()
            await harness.send(.foreground)
            #expect(!harness.effects.contains(.askPermission), "\(answer)")
        }
    }

    @Test func aDayWithNoRoutineAheadAsksForNoPermission() async throws {
        // Late in the evening, every routine of the three days ahead taken out of what the device read.
        let harness = ControllerHarness(TodayFixtures.app, environment: environment("23:30"), performsEffects: false)
        await load(harness, "23:30") { $0.windows.occurrences = [] }
        await harness.send(.looked)
        #expect(!harness.effects.contains(.askPermission))
    }

    // MARK: A cold open

    @Test func aRoutineWhoseLogsAreNotReadWaitsAndIsNotDrawnUnticked() throws {
        // The device kept the day's routines, and the repository's records are still being read for the first time.
        var state = TodayFixtures.state(at: "09:00")
        state.linked.link = LinkSnapshot(phase: .signedIn, server: TodayFixtures.server, online: true)
        state.linked.phase = .reading
        state.linked.cursor = nil
        for (key, record) in state.linked.records where record.kind == TodayKinds.log { state.linked.records[key] = nil }
        let cold = DayEngine(TodayPresenter.day(state, now: TodayFixtures.at("09:00"), calendar: TodayFixtures.calendar))
        #expect(!cold.day.read)
        let morning = try #require(cold.todaysRoutines.first { $0.title == "Morning medication" })
        let row = cold.row(morning, state: .next)
        #expect(row.line == "Reading\u{2026}" && row.trailing == .waits, "no tick to press before its logs are read")
        // When it is due is known before its logs are: the row stands in the day's time column while it waits.
        #expect(row.time == cold.clock(morning.slot))
        guard case let .routine(card) = row.body else { return #expect(Bool(false)) }
        #expect(card.items.isEmpty && card.done == nil && card.skip == nil)
        // Nothing of yesterday is asked after before its logs are read either.
        #expect(cold.yesterdayLeft.isEmpty)
        // Read, the same routine has its tick: logged at 07:33 in the invented day, it is done and not open.
        state.linked.phase = .following
        let read = DayEngine(TodayPresenter.day(TodayFixtures.state(at: "09:00"), now: TodayFixtures.at("09:00"), calendar: TodayFixtures.calendar))
        let logged = try #require(read.todaysRoutines.first { $0.title == "Morning medication" })
        #expect(read.day.read && read.doneAt(logged) != nil)
        // What the device kept, with a bookmark to resume from, is read: offline it would wait for ever.
        state.linked.phase = .reading
        state.linked.cursor = WatchCursor(seq: 12, generation: "g1")
        #expect(TodayPresenter.day(state, now: TodayFixtures.at("09:00"), calendar: TodayFixtures.calendar).read)
        state.linked.loaded = false
        #expect(!TodayPresenter.day(state, now: TodayFixtures.at("09:00"), calendar: TodayFixtures.calendar).read)
    }

    // MARK: Meetings that ended

    @Test func endedMeetingsStandInTheOrderTheyStarted() throws {
        // Two that started together at 15:00 end at 15:20 and 15:30; one that started at 14:40 ended at 15:00.
        let earlier = try #require(engine("16:35").earlier)
        let meetings = earlier.entries.compactMap { entry -> MeetingRow? in if case let .meeting(row) = entry { row } else { nil } }
        #expect(meetings.map(\.start) == meetings.map(\.start).sorted() && meetings.count >= 5)
        // A long meeting that started first is above a short one that started and ended inside it.
        let long = engine("16:35") { state in
            state.windows.meetings.append(TodayFixtures.event("offsite", "09:00", "12:30", "Offsite", meet: false))
            state.windows.meetings.append(TodayFixtures.event("standup-early", "09:30", "09:45", "Early standup", meet: false))
        }
        let titles = try #require(long.earlier).entries.compactMap { entry -> String? in if case let .meeting(row) = entry { row.title } else { nil } }
        let (offsite, standup) = (try #require(titles.firstIndex(of: "Offsite")), try #require(titles.firstIndex(of: "Early standup")))
        #expect(offsite < standup)
    }

    @Test func anEndedMeetingOffersNoJoinAndIsNotPreparedFor() throws {
        let day = engine("16:35")
        let ended = try #require(day.todaysMeetings.first { $0.id == "tomas" })
        #expect(ended.end <= day.now && ended.join != nil)
        let card = day.meetingCard(ended)
        #expect(card.join == nil)
        #expect(card.moss?.asks.map(\.title) == ["What is open with the people in it?"])
        // One still ahead keeps its link, and the one about to start leads with Join.
        let ahead = day.meetingCard(try #require(day.todaysMeetings.first { $0.id == "euai" }))
        #expect(ahead.join?.title == "Join link" && ahead.moss?.asks.first?.title == "Prepare me in three lines")
        let soon = engine("19:25")
        #expect(soon.meetingCard(try #require(soon.todaysMeetings.first { $0.id == "euai" })).join?.title == "Join")
    }

    // MARK: A button's glyph

    /// Every button anywhere inside a value, by reflection.
    private static func buttons(in value: Any, into out: inout [ButtonPresentation]) {
        if let button = value as? ButtonPresentation { return out.append(button) }
        for child in Mirror(reflecting: value).children { buttons(in: child.value, into: &out) }
    }

    @Test func noButtonWithAWordAsksForATickBeforeItIsPressed() {
        // A tick before a word read as a thing already done, and VoiceOver read it as selected. Only a tick's own
        // box, an icon button, carries the glyph: empty while its thing is open, filled once it is finished.
        var seen = 0
        for fixture in TodayFixtures.all {
            var found: [ButtonPresentation] = []
            Self.buttons(in: fixture.app.pane, into: &found)
            for route in fixture.routes + [.openTasks, .plan, .suggested] { Self.buttons(in: fixture.app.page(route), into: &found) }
            for button in found where !button.iconOnly { #expect(button.glyph != .done, "\(fixture.name): \(button.title)") }
            // An icon button with the tick's glyph is a tick: empty (secondary) on what is open, filled on what is done.
            for button in found where button.iconOnly && button.glyph == .done { #expect(button.role == .secondary || button.role == .primary) }
            seen += found.count
        }
        #expect(seen > 2000)
    }

    // MARK: One name for what came in

    @Test func whatCameInIsCalledUpdatesAtEveryHour() throws {
        // Nothing is read all day in this day: no mark, and the night is not read. What came in before the first
        // look was called the night until midday and "While you were away" after, over a line from 15:00 too.
        func unread(_ clock: String) -> DayEngine {
            engine(clock) { state in
                let key = RecordFold.key(TodayKinds.preference, TodayKinds.preferenceID)
                state.linked.records[key]?.properties["nightReadAt"] = nil
                for (key, record) in state.linked.records where record.kind == TodayKinds.reviewmark { state.linked.records[key] = nil }
            }
        }
        let encoder = JSONEncoder()
        for clock in ["07:05", "11:59", "12:00", "19:47"] {
            let day = unread(clock)
            let part = try #require(day.pane.updates, "\(clock)")
            #expect(part.title == "Updates" && part.door.title.hasPrefix("All updates, ") && day.updatesPage.title == "Updates", "\(clock)")
            // No word on the day or on the page calls it anything else.
            let words =
                String(decoding: try encoder.encode(day.pane), as: UTF8.self) + String(decoding: try encoder.encode(day.updatesPage), as: UTF8.self)
            for old in ["Overnight", "While you were away", "The night", "Read the night", "what is happening"] {
                #expect(!words.contains(old), "\(clock): \(old)")
            }
        }
        // The same things are counted a minute before midday and at it.
        #expect(unread("11:59").pane.updates?.door.title == unread("12:00").pane.updates?.door.title)
        // Nothing is renamed at midday, so what draws the day ahead needs no instant there: on a day with no
        // task, whose own times are turns of the day, midday is none.
        let bare = engine("11:00") { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.task { state.linked.records[key] = nil }
        }
        #expect(!bare.turns.contains(TodayFixtures.at("12:00")) && bare.turns.contains(TodayFixtures.at("14:20")))
    }
}
