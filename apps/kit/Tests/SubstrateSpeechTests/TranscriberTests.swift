#if canImport(Speech)
import Foundation
import Testing

@testable import SubstrateSpeech

@Suite("Transcriber")
@MainActor
struct TranscriberTests {
    // Without the refusal the start asks the system for the microphone, which nobody answers here.
    @Test("A microphone the app records with is left to it: the start says why and hears nothing", .timeLimit(.minutes(1)))
    func microphoneTaken() async {
        var configuration = SpeechConfiguration.onDevice(appName: "Field Notes")
        configuration.microphoneTaken = { "The microphone is recording your meeting." }
        let transcriber = Transcriber()
        await transcriber.start(localeID: nil, using: configuration)
        #expect(transcriber.state == .idle && transcriber.running == nil)
        #expect(transcriber.problem == "The microphone is recording your meeting.")
        #expect(await transcriber.stop().isEmpty)
    }
}
#endif
