#if os(macOS)
import Foundation
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// What the screen keeps of a finish until it is sent, and of whether what
/// is done is shown. The waits themselves are `Finishing`'s, tested in the
/// core; here it is what the screen does around them.
@MainActor
@Suite struct FinishingStateTests {
    @MainActor final class Sent {
        var commands: [TodayCommand] = []
    }

    @Test func aFinishWaitsIsTakenBackOrIsSentWhenTheScreenLeaves() {
        let state = PaneViewState(showsDone: true)
        let sent = Sent()
        // A command that finishes nothing goes at once.
        state.finish(.reopen("a")) { sent.commands.append($0) }
        #expect(sent.commands == [.reopen("a")] && state.begun == 0)
        // One that finishes something waits, as a countdown, and nothing is sent.
        state.finish(.done("a")) { sent.commands.append($0) }
        #expect(sent.commands.count == 1 && state.begun == 1 && state.waiting("task:a") == .done("a") && state.phase("task:a") == .counting)
        // Taken back, it is never sent, even when the screen leaves.
        state.takeBack("task:a")
        state.flush()
        #expect(sent.commands.count == 1 && state.waiting("task:a") == nil && state.sent == 0)
        // An item ticked, then its whole row: leaving sends both at once, the item first,
        // and keeps both written in settled linger until the day follows.
        state.finish(.logOccurrence("o1", done: true)) { sent.commands.append($0) }
        state.finish(.log(row: "r", done: true)) { sent.commands.append($0) }
        state.flush()
        #expect(sent.commands.dropFirst() == [.logOccurrence("o1", done: true), .log(row: "r", done: true)] && state.sent == 2)
        #expect(state.isWritten("r") && state.isWritten("o1"))
        #expect(state.phase("r") == .settled && state.phase("o1") == .settled)
        state.followed(open: [])
    }

    /// A finish is sent before its record is in the day: between the two
    /// the thing stays drawn finished, and it leaves its place that way.
    /// Were it drawn from its records in between, it would be seen open
    /// again for a moment before it moved.
    @Test func whatWasSentStaysDrawnFinishedUntilTheDayHasFollowedAndItHasLeft() async throws {
        let began = Date(timeIntervalSince1970: 1_800_000_000)
        let state = PaneViewState(showsDone: true)
        let sent = Sent()
        state.frozen = began
        state.finish(.log(row: "meds", done: true)) { sent.commands.append($0) }
        state.frozen = began.addingTimeInterval(Finishing.countdown + Finishing.settle + 0.1)
        state.tick()
        #expect(sent.commands == [.log(row: "meds", done: true)] && state.sent == 1)
        #expect(state.phase("meds") == .settled && state.waiting("meds") == .log(row: "meds", done: true))
        // The day is drawn again and the row is still open in it: another change came first.
        state.followed(open: ["meds", "task:a"])
        #expect(state.phase("meds") == .settled)
        // Its record is in the day: it leaves its place still drawn finished, and then is the day's alone.
        state.followed(open: ["task:a"])
        #expect(state.phase("meds") == .settled)
        try await Task.sleep(for: .milliseconds(1100))
        #expect(state.phase("meds") == nil && state.waiting("meds") == nil)
    }

    /// A priority chosen on a suggestion is written at once, as on any
    /// task, and leaves what waits to close it as it is: it is still drawn
    /// as its countdown, and one tap still takes it back.
    @Test func whatIsChosenOnATaskGoesAtOnceAndLeavesWhatWaitsToCloseIt() throws {
        let morning = TodayFixtures.present(TodayFixtures.state(at: "08:20"), at: "08:20")
        let row = try #require(morning.pane.next.rows.first { $0.id == "heard:t-stefan" }).row
        let entry = try #require(row.menu.first { $0.title == "Won't do" })
        let began = Date(timeIntervalSince1970: 1_800_000_000)
        let state = PaneViewState(showsDone: false)
        let sent = Sent()
        // The day's screen hands its views these: every command goes through what the screen keeps.
        let actions = PaneActions(send: { command in state.send(command) { sent.commands.append($0) } })
        state.frozen = began
        actions.perform(entry)
        state.frozen = began.addingTimeInterval(1)
        actions.send(.setFlag(task: "t-stefan", .high))
        #expect(sent.commands == [.setFlag(task: "t-stefan", .high)])
        #expect(state.waiting("task:t-stefan") == .row(task: "t-stefan", .wontDo) && state.phase("task:t-stefan") == .counting)
        state.takeBack("task:t-stefan")
        state.flush()
        #expect(sent.commands == [.setFlag(task: "t-stefan", .high)] && state.sent == 0)
    }

    /// A choice of a row's menu that closes the row waits where the row's
    /// tick is, under the choice's own word, and the control drawn there
    /// is its way back: taken, nothing is ever written. Each step is what a
    /// view does: the menu's entry goes through the screen's actions, the
    /// row hands its tick to its button through `ticking`, the button
    /// draws the way back for the command that waits under that tick's
    /// key (`PaneButton`), and its tap is `takeBack` with the same key
    /// (`FinishingControl`).
    @Test func aMenuChoiceWaitsInTheTicksPlaceAndItsWayBackWritesNothing() throws {
        let morning = TodayFixtures.present(TodayFixtures.state(at: "08:20"), at: "08:20")
        let row = try #require(morning.pane.next.rows.first { $0.id == "heard:t-stefan" }).row
        guard case let .tick(tick) = row.trailing else {
            Issue.record("the row ends with its tick")
            return
        }
        let began = Date(timeIntervalSince1970: 1_800_000_000)
        for closing in ["Won't do", "Bad suggestion", "Not mine"] {
            let entry = try #require(row.menu.first { $0.title == closing })
            let state = PaneViewState(showsDone: false)
            let sent = Sent()
            let actions = PaneActions(send: { command in state.send(command) { sent.commands.append($0) } })
            state.frozen = began
            // With nothing waiting the row's button is its own tick.
            #expect(state.ticking(tick, menu: row.menu) == tick)
            actions.perform(entry)
            // The choice stands in the tick's place: its own command, under its own word, and nothing is sent.
            let standing = state.ticking(tick, menu: row.menu)
            #expect(standing.command == entry.command && standing.title == closing && sent.commands.isEmpty, "\(closing) waits in the tick's place")
            // The button drawn there is the way back: the command that waits under its key is its own.
            let key = try #require(standing.command?.finishing)
            #expect(key == tick.command?.finishing && state.waiting(key) == standing.command && state.phase(key) == .counting)
            // Two seconds in, its tap.
            state.frozen = began.addingTimeInterval(2)
            state.takeBack(key)
            #expect(state.ticking(tick, menu: row.menu) == tick, "the tick is the row's own again after \(closing)")
            #expect(state.waiting(key) == nil && state.phase(key) == nil)
            // The wait's time comes, and the screen is left: nothing was written.
            state.frozen = began.addingTimeInterval(Finishing.countdown + Finishing.settle + 1)
            state.tick()
            state.flush()
            #expect(sent.commands.isEmpty && state.sent == 0, "\(closing), taken back, is never written")
        }
        // A row with a button of its own for "Won't do" (the Tasks tab's thumbs-down) keeps that choice there: its tick
        // waits as it is, and shows the way back for the other two.
        let thumb = OpenTasksPage.Row.suggestedButtons(taskID: "t-stefan", title: "Reply to Stefan").dismiss
        for closing in ["Won't do", "Bad suggestion", "Not mine"] {
            let entry = try #require(row.menu.first { $0.title == closing })
            let state = PaneViewState(showsDone: false)
            state.draw(try #require(entry.command), began: began, at: began.addingTimeInterval(1))
            let standing = state.ticking(tick, menu: row.menu, besides: thumb)
            #expect((standing == tick) == (closing == "Won't do") && (state.waiting("task:t-stefan") == thumb.command) == (closing == "Won't do"))
            #expect(standing.command == (closing == "Won't do" ? tick.command : entry.command), "\(closing)")
            // Written, it is drawn as what closed the row, and never as a tick.
            #expect(state.ticking(tick, menu: row.menu).glyph != .done, "\(closing)")
        }
        // Left alone, the same choice is written when its time is up: the way back is what kept it from the day.
        let entry = try #require(row.menu.first { $0.title == "Won't do" })
        let state = PaneViewState(showsDone: false)
        let sent = Sent()
        state.frozen = began
        PaneActions(send: { command in state.send(command) { sent.commands.append($0) } }).perform(entry)
        state.frozen = began.addingTimeInterval(Finishing.countdown + Finishing.settle + 1)
        state.tick()
        #expect(sent.commands == [.row(task: "t-stefan", .wontDo)] && state.sent == 1)
    }

    /// What was typed under "Other" goes with the Save it was typed above,
    /// as before every command went through what the screen keeps.
    @Test func whatWasTypedUnderOtherGoesWithItsSave() {
        let state = PaneViewState(showsDone: false)
        let sent = Sent()
        state.words = ["a": "It was Maya's to do.", "b": "Not this week."]
        state.send(.saveSuggested(["a"], words: [:])) { sent.commands.append($0) }
        #expect(sent.commands == [.saveSuggested(["a"], words: ["a": "It was Maya's to do."])])
        #expect(state.words == ["b": "Not this week."])
    }

    @Test func aDrawingStandsWhereItsInstantPutsIt() {
        let began = Date(timeIntervalSince1970: 1_800_000_000)
        let state = PaneViewState(showsDone: false)
        state.draw(.done("a"), began: began, at: began.addingTimeInterval(1.5))
        #expect(state.phase("task:a") == .counting && state.left("task:a") == 0.5)
        state.draw(.done("a"), began: began, at: began.addingTimeInterval(4))
        #expect(state.phase("task:a") == .settled && state.left("task:a") == 0)
        // A drawing's choice of what is shown is its own.
        #expect(!state.showsDone)
        state.show(done: true)
        #expect(state.showsDone)
    }

    @Test func suggestedRowDismissStartsCountdownRingAllowsUndoAndDeliversAfterTimer() {
        let buttons = OpenTasksPage.Row.suggestedButtons(taskID: "p-euai", title: "Review AI Act conformity draft")
        let began = Date(timeIntervalSince1970: 1_800_000_000)
        let state = PaneViewState(showsDone: false)
        let sent = Sent()
        let actions = PaneActions(send: { command in state.send(command) { sent.commands.append($0) } })

        // First tap starts the countdown instead of dismissing immediately.
        state.frozen = began
        actions.perform(buttons.dismiss)
        #expect(sent.commands.isEmpty)
        #expect(state.waiting("task:p-euai") == .row(task: "p-euai", .wontDo))
        #expect(state.phase("task:p-euai") == .counting)
        #expect(state.left("task:p-euai") == 1)

        // Halfway through countdown: ring drains proportionally and Undo cancels before write.
        state.frozen = began.addingTimeInterval(Finishing.countdown / 2)
        #expect(state.phase("task:p-euai") == .counting)
        #expect(abs(state.left("task:p-euai") - 0.5) < 0.001)
        state.takeBack("task:p-euai")
        #expect(state.waiting("task:p-euai") == nil && state.phase("task:p-euai") == nil)

        state.frozen = began.addingTimeInterval(Finishing.countdown + Finishing.settle + 1)
        state.tick()
        #expect(sent.commands.isEmpty && state.sent == 0)

        // Letting a new countdown finish delivers `.row(task: ..., .wontDo)` only when timer completes.
        state.frozen = began
        actions.perform(buttons.dismiss)
        state.frozen = began.addingTimeInterval(Finishing.countdown + 0.5)
        state.tick()
        #expect(state.phase("task:p-euai") == .settled && sent.commands.isEmpty)

        state.frozen = began.addingTimeInterval(Finishing.countdown + Finishing.settle + 0.1)
        state.tick()
        #expect(sent.commands == [.row(task: "p-euai", .wontDo)] && state.sent == 1)
    }

    @Test func flushPreservesWrittenLingerUntilDayFollows() async throws {
        let state = PaneViewState(showsDone: false)
        let sent = Sent()
        state.finish(.done("t-rent")) { sent.commands.append($0) }
        #expect(state.phase("task:t-rent") == .counting && sent.commands.isEmpty)

        // Switching windows flushes the pending finish immediately and keeps it drawn settled.
        state.flush()
        #expect(sent.commands == [.done("t-rent")] && state.sent == 1)
        #expect(state.isWritten("task:t-rent") && state.phase("task:t-rent") == .settled)
        #expect(state.waiting("task:t-rent") == .done("t-rent"))

        // While the task is still in the open set, linger stays active.
        state.followed(open: ["task:t-rent"])
        #expect(state.isWritten("task:t-rent"))

        // Once the task leaves openTaskIDs, linger clears after the leave transition.
        state.followed(open: [])
        try await Task.sleep(for: .milliseconds(900))
        #expect(!state.isWritten("task:t-rent") && state.waiting("task:t-rent") == nil)
    }

    @Test func immediateActionsTrackOptimisticStatePreventDuplicatesAndClearWhenFollowed() async throws {
        let state = PaneViewState(showsDone: false)
        let sent = Sent()

        // Patch approval sets `request:` key and blocks sibling accept/reject while in flight.
        let accept = TodayCommand.decideRequest(id: "r1", version: 2, accept: true)
        let reject = TodayCommand.decideRequest(id: "r1", version: 2, accept: false)
        state.finish(accept) { sent.commands.append($0) }
        state.finish(reject) { sent.commands.append($0) }
        #expect(sent.commands == [accept])
        #expect(state.isWritten("request:r1") && state.waiting("request:r1") == accept)

        // Tool approval sets `approval:` key cleanly.
        let approve = TodayCommand.decideApproval(id: "a1", approve: true)
        state.finish(approve) { sent.commands.append($0) }
        #expect(state.isWritten("approval:a1") && state.waiting("approval:a1") == approve)

        // Once items disappear from stillOpen, immediate optimistic keys clear.
        state.followed(open: ["request:r1"])
        #expect(state.isWritten("request:r1"))
        state.followed(open: [])
        try await Task.sleep(for: .milliseconds(900))
        #expect(!state.isWritten("request:r1") && !state.isWritten("approval:a1"))
    }
}
#endif
