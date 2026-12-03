#if os(macOS)
import Foundation
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// What the screen keeps of where a thing starts (proposal 111): how far a
/// send's ten seconds have run, what is typed into a reply until it is
/// sent, and which row the owner came back to. The send itself, its wait
/// and its way back are the core's, tested there; here it is what the
/// screen draws them from.
@MainActor
@Suite struct StartStateTests {
    final class Sent {
        var commands: [TodayCommand] = []
    }

    private func countdown(_ began: Date) -> ReplyCard.Countdown {
        ReplyCard.Countdown(
            began: began, ends: began.addingTimeInterval(10), line: "Sending in 10 seconds",
            stop: ButtonPresentation("Stop", role: .quiet, command: .start(.stop(task: "a"))))
    }

    /// The countdown every finish has is the screen's own, three seconds
    /// long. A send's is the core's, ten seconds long: the screen draws it
    /// the same way, from the instants the core gives.
    @Test func aSendsCountdownIsDrawnFromTheCoresTenSecondsAsAFinishIsFromItsThree() {
        let began = Date(timeIntervalSince1970: 1_800_000_000)
        let countdown = countdown(began)
        let state = PaneViewState(showsDone: false)
        // At an instant handed in: whole at its beginning, and seven tenths left three seconds in.
        #expect(state.left(of: countdown, at: began) == 1 && state.remains(of: countdown, at: began) == 10)
        #expect(state.line(of: countdown, at: began) == "Sending in 10 seconds")
        let three = began.addingTimeInterval(3)
        #expect(state.left(of: countdown, at: three) == 0.7 && state.remains(of: countdown, at: three) == 7)
        #expect(state.line(of: countdown, at: three) == "Sending in 7 seconds")
        // The last second is said as one, and is still not zero: nothing has gone.
        #expect(state.line(of: countdown, at: began.addingTimeInterval(9.2)) == "Sending in 1 second")
        #expect(state.left(of: countdown, at: began.addingTimeInterval(9.2)) > 0)
        // A drawing stands where its fixed instant puts it, as a finish's does.
        state.frozen = began.addingTimeInterval(4)
        #expect(state.left(of: countdown) == 0.6 && state.remains(of: countdown) == 6 && state.line(of: countdown) == "Sending in 6 seconds")
        // Past its end nothing is left and nothing counts below zero.
        state.frozen = began.addingTimeInterval(12)
        #expect(state.left(of: countdown) == 0 && state.remains(of: countdown) == 0 && state.line(of: countdown) == "Sending\u{2026}")
        // A clock a little behind the core's draws it whole, and never more than whole.
        state.frozen = began.addingTimeInterval(-2)
        #expect(state.left(of: countdown) == 1 && state.line(of: countdown) == "Sending in 10 seconds")
        // The same drawing holds both countdowns at once, each from its own beginning.
        state.draw(.done("b"), began: began, at: began.addingTimeInterval(1.5))
        #expect(state.left("task:b") == 0.5 && state.left(of: countdown) == 0.85)
    }

    /// The wait of a send is the core's: the screen holds no command of it
    /// back, so leaving the screen sends nothing by itself, and Stop is a
    /// command like any other.
    @Test func aSendAndItsStopGoToTheCoreAtOnceAndTheScreenKeepsNothingOfThem() {
        let state = PaneViewState(showsDone: false)
        let sent = Sent()
        for command in [TodayCommand.start(.send(task: "a", text: "Friday works.")), .start(.stop(task: "a"))] {
            #expect(command.finishing == nil)
            state.finish(command) { sent.commands.append($0) }
        }
        #expect(sent.commands == [.start(.send(task: "a", text: "Friday works.")), .start(.stop(task: "a"))])
        #expect(state.begun == 0 && state.waiting("task:a") == nil && state.phase("task:a") == nil)
        state.flush()
        #expect(sent.commands.count == 2 && state.sent == 0)
        // The stop button the core hands the screen carries the command that takes the send back.
        #expect(countdown(Date()).stop.command == .start(.stop(task: "a")))
    }

    /// What a view did, as a test reads it back.
    @MainActor final class Done {
        var sent: [TodayCommand] = []
        var pages: [TodayRoute] = []
        var addresses: [String] = []
        var copied: [String] = []
        /// The order things were done in, by a word each.
        var order: [String] = []
    }

    private func actions(_ done: Done) -> PaneActions {
        PaneActions(
            send: { command in
                done.sent.append(command)
                done.order.append("send")
            },
            open: { route in
                done.pages.append(route)
                done.order.append("page")
            },
            openURL: { address in
                done.addresses.append(address)
                done.order.append("address")
            })
    }

    /// "Open the thread", on a reply that may have gone, is one button
    /// that does two things: the thread opens, and the core is told the
    /// owner went, which their own word about the reply then rests on. A
    /// view that only opened the address would never be offered "It went".
    @Test func openTheThreadOpensItsAddressAndTellsTheCoreTheOwnerWent() throws {
        let doubt = try #require(TodayFixtures.reply("reply-cannot-tell")?.doubt)
        let open = try #require(doubt.open)
        #expect(open.title == "Open the thread" && open.url != nil && open.command == .start(.open(task: "s-pilot")))
        let done = Done()
        actions(done).perform(open)
        #expect(done.sent == [.start(.open(task: "s-pilot"))])
        #expect(done.addresses == ["https://example.slack.com/archives/D0LENA/p1795114500000100"] && done.pages.isEmpty)
        // The other buttons of a reply in doubt send their one command and open nothing.
        done.sent = []
        done.addresses = []
        let word = try #require(TodayFixtures.reply("reply-your-word")?.doubt)
        for button in [word.went, word.notGone, doubt.check].compactMap({ $0 }) { actions(done).perform(button) }
        #expect(done.sent == [.start(.went(task: "s-pilot")), .start(.didNotGo(task: "s-pilot")), .start(.check(task: "s-pilot"))])
        #expect(done.addresses.isEmpty)
    }

    /// "Copy and open": what the reply's field holds is put on the
    /// clipboard before the place opens, and the core hears that the owner
    /// went. Send sends the same: what the field holds, and nothing a test
    /// or a view hands it beside the field. "Copy the brief" copies and
    /// opens nothing.
    @Test func copyAndOpenCopiesWhatTheFieldHoldsAndSendSendsIt() throws {
        let card = try #require(TodayFixtures.reply("reply-copy"))
        let copy = try #require(card.copy)
        #expect(copy.button.title == "Copy and open" && card.send == nil && card.id == "s-auditor")
        let state = PaneViewState(showsDone: false)
        let done = Done()
        let clipboard: @MainActor (String) -> Void = { text in
            done.copied.append(text)
            done.order.append("copy")
        }
        // Nothing is typed yet: there is nothing to copy, and the place stays closed.
        #expect(card.field?.text == "")
        actions(done).copy(reply: card, from: state, to: clipboard)
        #expect(done.copied.isEmpty && done.sent.isEmpty && done.addresses.isEmpty)
        // The owner types into the field, through the binding the field's own view writes in.
        let field = state.replyField(card.id, kept: card.field?.text ?? "")
        field.wrappedValue = "The review is attached."
        actions(done).copy(reply: card, from: state, to: clipboard)
        #expect(done.copied == ["The review is attached."] && done.sent == [.start(.open(task: "s-auditor"))])
        #expect(done.addresses == ["https://mail.google.com/mail/u/owner@example.com/#all/18c2f0a1b2c30051"])
        #expect(done.order.first == "copy" && done.order.count == 3)
        // Typed over, the field's words now are what is copied: never the ones it held a moment before.
        field.wrappedValue = "The review is attached, signed."
        actions(done).copy(reply: card, from: state, to: clipboard)
        #expect(done.copied.last == "The review is attached, signed.")

        // Send, on a reply that can be sent from here. With nothing typed on this screen the field holds what
        // the core kept of it, and that is what goes.
        let writing = try #require(TodayFixtures.reply("reply-writing"))
        let kept = try #require(writing.field?.text)
        #expect(writing.send != nil && writing.copy == nil && !kept.isEmpty)
        let sent = Done()
        actions(sent).send(reply: writing, from: state)
        #expect(sent.sent == [.start(.send(task: "s-pilot", text: kept))])
        // Typed here, the field's words go, as they stand.
        state.replyField(writing.id, kept: kept).wrappedValue = "4.2. The nightly has not passed."
        actions(sent).send(reply: writing, from: state)
        #expect(sent.sent.last == .start(.send(task: "s-pilot", text: "4.2. The nightly has not passed.")) && sent.sent.count == 2)
        #expect(sent.copied.isEmpty && sent.addresses.isEmpty, "Send copies nothing and opens nothing")
        // Emptied, nothing goes: Send is not ready over nothing.
        state.replyField(writing.id, kept: kept).wrappedValue = "  "
        actions(sent).send(reply: writing, from: state)
        #expect(sent.sent.count == 2)

        // A brief's copy has no command and no address: it copies, and nothing else happens.
        let brief = SessionBrief(id: "a", brief: "Look into it.", prompt: "Look into it.\n\nChange nothing.", note: "")
        let quiet = Done()
        actions(quiet).copy(brief.prompt, then: brief.copy) { quiet.copied.append($0) }
        #expect(quiet.copied == ["Look into it.\n\nChange nothing."] && quiet.sent.isEmpty && quiet.addresses.isEmpty && quiet.pages.isEmpty)
    }

    @Test func aReplyIsTheScreensWhileItIsTypedAndSendIsNeverReadyOverNothing() {
        let state = PaneViewState(showsDone: false)
        // Nothing typed here yet: the field starts with what the core kept, as after a send that was withdrawn.
        #expect(state.reply("a", kept: "") == "" && state.reply("a", kept: "4.2, as agreed.") == "4.2, as agreed.")
        // Typed, it is the screen's own, under the task it answers.
        let field = state.replyField("a", kept: "4.2, as agreed.")
        field.wrappedValue = "4.2. It passed the soak test."
        #expect(state.reply("a", kept: "4.2, as agreed.") == "4.2. It passed the soak test." && field.wrappedValue == "4.2. It passed the soak test.")
        #expect(state.words[PaneViewState.replyKey("a")] == "4.2. It passed the soak test." && state.reply("b", kept: "") == "")
        // Emptied by hand it stays empty: what the core kept does not come back over it.
        field.wrappedValue = ""
        #expect(state.reply("a", kept: "4.2, as agreed.") == "")
        // Send is ready only over words. What is typed under "Wrong, and why" has a key of its own.
        #expect(!PaneViewState.sendable("") && !PaneViewState.sendable("  \n ") && PaneViewState.sendable(" ok "))
        #expect(PaneViewState.wrongKey("a") != PaneViewState.replyKey("a"))
    }

    /// The field shows what is typed and, while the microphone listens,
    /// what is being heard after it. Send read the typed words alone: with
    /// "Friday" typed and "works for me" being heard, a tap on Send sent
    /// "Friday". What goes is what the owner has finished, so Send is not
    /// ready until the microphone's own tick has ended the listening.
    @Test func sendIsNotReadyWhileTheMicrophoneListensAndThenSendsWhatTheFieldHolds() throws {
        let card = try #require(TodayFixtures.reply("reply-writing"))
        #expect(card.id == "s-pilot" && card.send != nil)
        let state = PaneViewState(showsDone: false)
        let done = Done()
        let pane = actions(done)
        // "Friday" is typed, and is ready to go as it stands.
        state.replyField("s-pilot", kept: "").wrappedValue = "Friday"
        #expect(state.ready("Friday", for: "s-pilot"))
        // The microphone is tapped, and hears more. Send is not ready, as over an empty field, and a tap on it
        // sends nothing: not the typed words alone, and not words that may still change.
        state.listens("s-pilot", true)
        #expect(!state.ready("Friday", for: "s-pilot") && state.listening == ["s-pilot"])
        pane.send(reply: card, from: state)
        #expect(done.sent.isEmpty)
        // Another reply's field is its own.
        #expect(state.ready("Yes.", for: "s-auditor"))
        // The microphone's tick ends the listening: what was heard joins what was typed, and that is what goes.
        #expect(state.heard("Friday works for me", for: "s-pilot"))
        #expect(state.listening.isEmpty && state.reply("s-pilot", kept: "") == "Friday works for me")
        #expect(state.ready(state.reply("s-pilot", kept: ""), for: "s-pilot"))
        pane.send(reply: card, from: state)
        #expect(done.sent == [.start(.send(task: "s-pilot", text: "Friday works for me"))])
        // Listening that ended with nothing heard, over an empty field: still nothing to send.
        state.replyField("s-pilot", kept: "").wrappedValue = ""
        state.listens("s-pilot", true)
        state.heard("", for: "s-pilot")
        pane.send(reply: card, from: state)
        #expect(done.sent.count == 1 && !state.ready("", for: "s-pilot"))
    }

    /// "Copy and open" copies what Send would send, and waits for the
    /// microphone as Send does: the place does not open over words that
    /// are still being heard.
    @Test func copyAndOpenWaitsForTheMicrophoneAsSendDoes() throws {
        let card = try #require(TodayFixtures.reply("reply-copy"))
        let state = PaneViewState(showsDone: false)
        let done = Done()
        state.replyField("s-auditor", kept: "").wrappedValue = "The review"
        state.listens("s-auditor", true)
        actions(done).copy(reply: card, from: state) { done.copied.append($0) }
        #expect(done.copied.isEmpty && done.sent.isEmpty && done.addresses.isEmpty, "nothing is copied, and the place stays closed")
        state.heard("The review is attached.", for: "s-auditor")
        actions(done).copy(reply: card, from: state) { done.copied.append($0) }
        #expect(done.copied == ["The review is attached."] && done.sent == [.start(.open(task: "s-auditor"))] && done.addresses.count == 1)
    }

    /// A send that starts while the microphone listens ends the listening:
    /// the field is locked on the words that go, and what the microphone
    /// hears after that is not added to them, nor to the field once a Stop
    /// gives it back. The dictation used to run on under the locked field
    /// and come back after a Stop.
    @Test func aSendThatStartsEndsTheListeningAndNothingHeardAfterItIsAdded() {
        let state = PaneViewState(showsDone: false)
        let key = PaneViewState.replyKey("s-pilot")
        state.replyField("s-pilot", kept: "").wrappedValue = "Friday"
        state.listens("s-pilot", true)
        // The reply's send began (from its other card, say): its field is locked on "Friday".
        state.locks("s-pilot", true)
        #expect(state.listening.isEmpty && state.words[key] == nil, "the words are the core's while they are on their way")
        // The microphone's last words arrive a moment later: they are not taken.
        #expect(!state.heard("Friday works for me", for: "s-pilot"))
        #expect(state.words[key] == nil && state.reply("s-pilot", kept: "Friday") == "Friday")
        // Stop: the field is the owner's again, with the words that were on their way and no more.
        state.locks("s-pilot", false)
        #expect(state.reply("s-pilot", kept: "Friday") == "Friday" && state.ready("Friday", for: "s-pilot"))
        // From there the microphone is listened to as before.
        state.listens("s-pilot", true)
        #expect(state.heard("Friday works", for: "s-pilot") && state.reply("s-pilot", kept: "Friday") == "Friday works")
    }

    @Test func aRowTheOwnerCameBackToStandsOpenedOnceForEachTimeTheyWent() {
        let state = PaneViewState(showsDone: false)
        let first = Date(timeIntervalSince1970: 1_800_000_000)
        // Back from its place: the row is opened.
        #expect(state.cameBack(to: "row:task:a", mark: first) && state.isOpen("row:task:a"))
        // Closed by hand, it stays closed while the mark is the same one: the day is drawn again and again.
        state.toggle("row:task:a")
        #expect(!state.cameBack(to: "row:task:a", mark: first) && !state.isOpen("row:task:a"))
        // Gone to again, it stands opened again; one already open stays open.
        let second = first.addingTimeInterval(600)
        #expect(state.cameBack(to: "row:task:a", mark: second) && state.isOpen("row:task:a"))
        #expect(state.cameBack(to: "row:task:a", mark: second.addingTimeInterval(60)) && state.isOpen("row:task:a"))
        // Another row's mark is its own.
        #expect(!state.isOpen("row:task:b") && state.returnedTo["row:task:b"] == nil)
        // A drawing keeps none of it on the device.
        #expect(state.returnedTo["row:task:a"] == second.addingTimeInterval(60))
    }
}
#endif
