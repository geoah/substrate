import Foundation
import SubstrateCore
import Testing

@testable import SubstrateChatCore

/// The words of a system turn a scheduled action wrote into the chat.
private func words(_ env: String) -> String? {
    let turn = Turn(id: "s1", role: .system, content: env)
    guard case let .system(text) = TurnPresenter.present(turn, agent: nil, live: false, decided: [], titles: [:]).body else { return nil }
    return text
}

@Suite("What a schedule said to the chat")
struct ScheduleNotices {
    @Test func aFollowupIsNamedByItsLabelAndWhatItAsked() {
        let env =
            #"{"event":"scheduledFollowup","scheduledAction":"substrate.reamde.dev/core/scheduledaction/s1","label":"dinner","prompt":"Is dinner decided?","run":1}"#
        #expect(words(env) == "\u{201C}dinner\u{201D} came back to this chat: Is dinner decided?")
        #expect(scheduleNotice(Turn(id: "s1", role: .system, content: env))?.followup == true)
    }

    @Test(arguments: [
        (#""ok":true"#, "\u{201C}dinner\u{201D} finished"),
        (#""ok":false,"error":"the chat has been deleted""#, "\u{201C}dinner\u{201D} didn\u{2019}t finish: the chat has been deleted"),
        (#""ok":false"#, "\u{201C}dinner\u{201D} didn\u{2019}t finish"),
    ])
    func theEndOfARunSaysWhetherItWorked(_ said: String, _ line: String) {
        #expect(words(#"{"event":"scheduledActionCompleted","label":"dinner","state":"done",\#(said)}"#) == line)
    }

    @Test func noOtherTurnIsOne() {
        #expect(scheduleNotice(Turn(id: "u", role: .user, content: #"{"event":"scheduledFollowup","label":"x"}"#)) == nil)
        #expect(scheduleNotice(Turn(id: "s", role: .system, content: #"{"event":"workContinued"}"#)) == nil)
        #expect(scheduleNotice(Turn(id: "s", role: .system, content: "plain words")) == nil)
    }
}
