#if canImport(AVFoundation)
import AVFoundation
import Foundation
import Testing

@testable import SubstrateSpeech

/// The microphone's audio arrives on the audio engine's own thread. In Swift
/// 6 mode a block written in main-actor code and handed to a call is taken
/// for main-actor code, and the run time stops the app when it runs
/// anywhere else. So the tap's block is made in no actor (`AudioFan.tap`),
/// and this calls it as the engine does: from a thread that is not the main
/// one. Were the block the main actor's, the test would not fail, it would
/// end the run.
@Suite struct AudioFanTests {
    @Test func theMicrophonesBlockRunsOnAThreadOfItsOwnAndFeedsEveryConsumer() async throws {
        let natural = try #require(AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: 48_000, channels: 1, interleaved: false))
        let buffer = try #require(AVAudioPCMBuffer(pcmFormat: natural, frameCapacity: 4800))
        buffer.frameLength = 4800
        let heard = Heard()
        let fan = AudioFan { heard.level($0) }
        try fan.add(from: natural, to: natural) { _ in heard.took("same") }
        try fan.add(from: natural, to: AudioFan.pcm16(16_000)) { heard.bytes(AudioFan.bytes($0).count) }
        nonisolated(unsafe) let tap = fan.tap()
        nonisolated(unsafe) let given = buffer
        let onMain = await withCheckedContinuation { (done: CheckedContinuation<Bool, Never>) in
            Thread.detachNewThread {
                tap(given, AVAudioTime(hostTime: 0))
                done.resume(returning: Thread.isMainThread)
            }
        }
        #expect(!onMain)
        #expect(heard.state.took == ["same"])
        // A tenth of a second at 16 kHz, 16-bit: about 3200 bytes, give or
        // take the converter's priming.
        #expect(heard.state.bytes > 2000)
        #expect(heard.state.levels == [0])
    }
}

private final class Heard: @unchecked Sendable {
    struct State {
        var took: [String] = []
        var bytes = 0
        var levels: [Float] = []
    }

    private let lock = NSLock()
    private var kept = State()

    func took(_ what: String) { lock.withLock { kept.took.append(what) } }
    func bytes(_ n: Int) { lock.withLock { kept.bytes += n } }
    func level(_ l: Float) { lock.withLock { kept.levels.append(l) } }
    var state: State { lock.withLock { kept } }
}
#endif
