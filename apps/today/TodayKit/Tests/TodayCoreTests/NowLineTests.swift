import Foundation
import SubstrateCore
import Testing

@testable import TodayCore

// The line that says now, in Today's timeline: it stands between the last thing that is still open and was due
// before now and the first thing that comes after now, and only where there is one of each.

/// The invented day at a moment, with some of today's routines never logged.
private func pane(_ clock: String, unlogged: [String] = [], edit: (inout TodayApp.State) -> Void = { _ in }) -> PanePresentation {
    TodayFixtures.present(
        TodayFixtures.state(at: clock) { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.log {
                if unlogged.contains(where: { record.id.hasPrefix($0 + "_20261119") }) { state.linked.records[key] = nil }
            }
            edit(&state)
        }, at: clock
    ).pane
}

/// What each thing of Today is, in a word, with a routine's name and a meeting's id: an order read at a glance.
private func said(_ pane: PanePresentation) -> [String] {
    pane.today.items.map { item in
        switch item {
        case let .row(row):
            if case .routine = row.body { row.title } else { item.id }
        default: item.id
        }
    }
}

private func now(_ pane: PanePresentation) -> NowLine? {
    for case let .now(line) in pane.today.items { return line }
    return nil
}

@Suite("The line that says now", .timeLimit(.minutes(10)))
struct NowLineTests {
    @Test func itStandsBetweenWhatIsOpenBeforeNowAndTheFirstThingAfter() throws {
        // 10:40, and the morning's meditation was never logged: it was due at 07:45 and is still open, and the
        // first meeting is at 14:20. The line stands between the two, and says the time as it is said everywhere.
        let morning = pane("10:40", unlogged: ["meditate"])
        #expect(Array(said(morning).prefix(4)) == ["earlier", "Meditate", "now", "meeting:tomas"])
        #expect(now(morning) == NowLine(time: "10:40", said: "Now, 10:40"))
        // It is one thing of Today, and of no other part.
        #expect(morning.items.filter { $0.id == "now" }.count == 1 && !(morning.above + morning.next.items).contains { $0.id == "now" })
        // Two things open before now: it stands after both, in the order of their times.
        let both = pane("10:40", unlogged: ["skin", "meditate"])
        #expect(Array(said(both).prefix(5)) == ["earlier", "Skincare", "Meditate", "now", "meeting:tomas"])
    }

    @Test func itIsNotDrawnWhereNothingOpenIsBeforeNow() throws {
        // The same morning with every routine logged: nothing open is before now, and the timeline starts with the
        // first meeting.
        let logged = pane("10:40")
        #expect(now(logged) == nil && Array(said(logged).prefix(2)) == ["earlier", "meeting:tomas"])
        // On waking the morning's routines are still ahead: due at 07:30 and later, at 07:05.
        let waking = pane("07:05")
        #expect(now(waking) == nil && said(waking).contains("Morning medication"))
        // A routine is before now from the minute after the one it is due in, and not while that minute runs:
        // the evening's medication, due at 19:30 and logged at 20:31.
        #expect(now(pane("19:29")) == nil && now(pane("19:30")) == nil)
        #expect(now(pane("19:31")) == NowLine(time: "19:31", said: "Now, 19:31"))
    }

    @Test func itIsNotDrawnWhereNothingComesAfterNow() throws {
        // 22:15: the evening's two routines were due and are open, and nothing comes after them but the close of
        // the day, which has no time of its own. No line parts them from it.
        let late = pane("22:15")
        #expect(now(late) == nil && Array(said(late).suffix(3)) == ["Evening skincare", "Read twenty pages", "row:wrap"])
        // At 21:50 one of them was due and the other is still ahead: the line stands between the two.
        let between = pane("21:50")
        let order = said(between)
        let at = try #require(order.firstIndex(of: "now"))
        #expect(order[at - 1] == "Evening skincare" && order[at + 1] == "Read twenty pages" && now(between)?.time == "21:50")
    }

    @Test func aMeetingThatIsOnStandsAboveNextAndIsNeverBeforeIt() throws {
        // 14:25: the 1:1 that started at 14:20 is on, so it stands above Next. In Today the line stands directly
        // after the routine of the morning, and the first thing after it is the next meeting.
        let pane = pane("14:25", unlogged: ["meditate"])
        #expect(pane.above.contains { $0.id == "meeting:tomas" } && !pane.today.items.contains { $0.id == "meeting:tomas" })
        #expect(Array(said(pane).prefix(4)) == ["earlier", "Meditate", "now", "meeting:viktor"])
    }

    @Test func aCardThatAsksWhereSomethingGoesStaysDirectlyAboveItsMeeting() throws {
        // 14:00: the next meeting is twenty minutes away, and the assistant asks where what it cuts short goes.
        // Its cards stand directly above that meeting, and the line that says now above them.
        let pane = pane("14:00", unlogged: ["meditate"])
        let order = said(pane)
        let at = try #require(order.firstIndex(of: "now"))
        let meeting = try #require(order.firstIndex(of: "meeting:tomas"))
        let cards = order[(at + 1) ..< meeting]
        #expect(order[at - 1] == "Meditate" && !cards.isEmpty && cards.allSatisfy { $0.hasPrefix("unfinished:") })
    }

    @Test func itMovesDownTheListAsARoutinesTimePasses() throws {
        // One thing with one id at every moment, so a view sees it move and does not swap it. Before the evening's
        // medication is due the line stands above it; once its minute has passed, below it.
        let before = pane("19:29", unlogged: ["meditate"])
        let after = pane("19:31", unlogged: ["meditate"])
        let first = said(before)
        let second = said(after)
        #expect(first.firstIndex(of: "now").map { first[$0 - 1] } == "Meditate" && first.firstIndex(of: "now").map { first[$0 + 1] } == "Evening medication")
        #expect(second.firstIndex(of: "now").map { second[$0 - 1] } == "Evening medication")
        #expect(before.today.items.first { $0.id == "now" } != nil && after.today.items.filter { $0.id == "now" }.count == 1)
        // The minute changes and nothing else does: the same line, in the same place, with the next time.
        let later = pane("10:41", unlogged: ["meditate"])
        #expect(said(later) == said(pane("10:40", unlogged: ["meditate"])) && now(later)?.time == "10:41")
    }

    @Test func aColdOpenDrawsNone() throws {
        // Until the logs are read a routine says "Reading…" and is not known to be open: nothing is said to be
        // before now.
        var cold = TodayFixtures.state(at: "10:40")
        cold.linked.phase = .reading
        cold.linked.cursor = nil
        cold.linked.records = cold.linked.records.filter { $0.value.kind != TodayKinds.log }
        let pane = TodayFixtures.present(cold, at: "10:40").pane
        #expect(now(pane) == nil && pane.today.items.contains { if case let .row(row) = $0 { row.line == DayEngine.reading } else { false } })
    }

    @Test func aWidgetSaysNothingOfIt() throws {
        // The line is the app's to draw: it is no thing ahead. A widget says the routine that is due, which leads
        // the day as its reminder says it, and what follows it is the day's rows and meetings and no line.
        let state = TodayFixtures.state(at: "10:40") { state in
            for (key, record) in state.linked.records where record.kind == TodayKinds.log && record.id.hasPrefix("meditate_20261119") {
                state.linked.records[key] = nil
            }
        }
        let day = GlancePresenter.day(state, now: TodayFixtures.at("10:40"), calendar: TodayFixtures.calendar)
        let pane = TodayFixtures.present(state, at: "10:40").pane
        #expect(pane.today.items.contains { $0.id == "now" } && day.now?.title == "Meditate")
        #expect(!day.upcoming.contains { $0.id == "now" } && day.now?.id != "now")
        let ahead = pane.items.filter { item in
            switch item {
            case .row: item.id != pane.lead
            case let .meeting(meeting): !meeting.off
            default: false
            }
        }
        #expect(day.upcoming.map(\.id) == ahead.map(\.id))
    }
}
