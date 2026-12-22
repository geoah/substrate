import Foundation
import Testing

@testable import SubstrateSpeech

@Suite("LiveVoice")
struct LiveVoiceTests {
    @Test("Interrupt only on sustained microphone audio during playback")
    func sustainedSpeech() {
        var detector = LiveVoiceInterruption()
        func detect(_ input: Data, duringPlayback: Bool) -> Bool { detector.detect(input, duringPlayback: duringPlayback) }
        let speech = Data(repeating: 0x10, count: 640)
        let quiet = Data(repeating: 0x01, count: 640)
        for _ in 0 ..< 6 { #expect(!detect(speech, duringPlayback: false)) }
        #expect(!detect(speech, duringPlayback: true))
        #expect(!detect(quiet, duringPlayback: true))
        for _ in 0 ..< 3 { #expect(!detect(speech, duringPlayback: true)) }
        #expect(detect(speech, duringPlayback: true))
    }

    @Test("Binary frame encode and decode roundtrip")
    func binaryFrameRoundTrip() throws {
        let payload = Data([0x10, 0x20, 0x30, 0x40])
        let wire = LiveVoiceBinaryFrame(codec: .pcm16, epoch: 0x0102_0304, payload: payload).encode()
        #expect(wire.count == 9)
        #expect(wire[0] == LiveVoiceCodec.pcm16.rawValue)
        #expect(wire[1] == 0x01)
        #expect(wire[4] == 0x04)

        let decoded = try LiveVoiceBinaryFrame.decode(wire)
        #expect(decoded.codec == .pcm16)
        #expect(decoded.epoch == 0x0102_0304)
        #expect(decoded.payload == payload)
    }

    @Test("Malformed binary frames throw")
    func malformedFrames() throws {
        #expect(throws: LiveVoiceFrameError.tooShort(2)) {
            _ = try LiveVoiceBinaryFrame.decode(Data([1, 2]))
        }
        #expect(throws: LiveVoiceFrameError.unknownCodec(0x99)) {
            _ = try LiveVoiceBinaryFrame.decode(Data([0x99, 0, 0, 0, 1]))
        }
    }

    @Test("WebSocket URL escapes agent slashes and preserveswss")
    func webSocketURLBuilder() throws {
        let url = liveVoiceWebSocketURL(
            server: URL(string: "https://home.example.com")!,
            agentIdentity: "substrate.reamde.dev/assistant/moss",
            ticket: "tok-1"
        )
        #expect(
            url?.absoluteString == "wss://home.example.com/api/v1/substrate.reamde.dev/core/agent/substrate.reamde.dev%2Fassistant%2Fmoss/voice?ticket=tok-1")
    }

    @Test("A microphone the app records with is left to it: the session says why and connects to nothing")
    @MainActor
    func microphoneTaken() async throws {
        let session = LiveVoiceSession()
        session.microphoneTaken = { "The microphone is recording your meeting." }
        await session.start(server: URL(string: "https://home.example.com")!, token: "t", agent: "substrate.reamde.dev/assistant/moss")
        #expect(session.phase == .error && !session.active)
        #expect(session.errorMessage == "The microphone is recording your meeting.")
    }

    @Test("Session epoch fence drops stale frames and tracks state transitions")
    @MainActor
    func sessionStateAndEpochFence() throws {
        let session = LiveVoiceSession()
        session.handleServerEvent(
            .sessionReady(
                sessionId: "s1",
                threadId: "th-1",
                agent: "substrate.reamde.dev/assistant/moss",
                voice: "Aoede",
                codec: "pcm16",
                resumed: true
            ))
        #expect(session.phase == .listening)
        #expect(session.threadId == "th-1")
        #expect(session.resumed)

        let ep1 = LiveVoiceBinaryFrame(codec: .pcm16, epoch: 1, payload: Data([1, 2, 3, 4])).encode()
        #expect(session.handleBinaryFrame(ep1))

        session.handleServerEvent(.transcriptAssistant(text: "Unheard", isFinal: false, interrupted: false, spokenMs: nil, messageId: nil))
        session.bargeIn()
        #expect(session.epoch == 2)
        session.handleServerEvent(.turnInterrupted(epoch: 2, playedMs: 0))
        #expect(session.liveAssistantText.isEmpty && session.transcript.isEmpty)
        #expect(!session.handleBinaryFrame(ep1))
        let stale = Data(#"{"type":"transcript.assistant","text":"old","epoch":1}"#.utf8)
        #expect(LiveVoiceServerEvent.parse(stale, minimumEpoch: session.epoch) == .ignored)

        let ep2 = LiveVoiceBinaryFrame(codec: .pcm16, epoch: 2, payload: Data([5, 6, 7, 8])).encode()
        #expect(session.handleBinaryFrame(ep2))
        session.playbackFinished(epoch: 1)
        #expect(session.phase == .speaking)
        session.playbackFinished(epoch: 2)

        session.handleServerEvent(.mossWorking(summary: "Checking tasks"))
        #expect(session.phase == .working)
        session.handleServerEvent(
            .approvalPending(
                LiveVoicePendingApproval(
                    id: "appr-1",
                    kind: "substrate.reamde.dev/llm/approval",
                    version: 1,
                    threadId: "th-1",
                    summary: "Send email?"
                )))
        #expect(session.phase == .approval)
        #expect(session.pendingApprovals.count == 1)

        session.handleServerEvent(
            .approvalResolved(
                kind: "substrate.reamde.dev/llm/approval",
                id: "appr-1",
                via: "voice",
                to: "approved"
            ))
        #expect(session.pendingApprovals.isEmpty)
        #expect(session.phase == .working)
    }

    @Test("Inline streaming fields track active turns, silent text, and reset cleanly on next turn and stop")
    @MainActor
    func inlineStreamingStateTransitions() throws {
        let session = LiveVoiceSession()
        #expect(!session.active)

        session.handleServerEvent(
            .sessionReady(
                sessionId: "s1",
                threadId: "th-1",
                agent: "substrate.reamde.dev/assistant/moss",
                voice: "Aoede",
                codec: "pcm16",
                resumed: false
            ))
        #expect(session.active)
        #expect(session.boundThreadId == "th-1")

        session.handleServerEvent(.transcriptUser(text: "Check my", isFinal: false, messageId: nil))
        #expect(session.liveUserText == "Check my")
        #expect(!session.liveUserFinal)

        session.handleServerEvent(.transcriptUser(text: "Check my schedule", isFinal: true, messageId: "msg-u1"))
        #expect(session.liveUserFinal)
        #expect(session.liveUserMessageId == "msg-u1")
        #expect(session.phase == .thinking)

        session.handleServerEvent(.mossWorking(summary: "Checking schedule"))
        session.handleServerEvent(.mossProgress(tool: "query", state: "started"))
        #expect(session.mossActiveTool == "query")
        session.handleServerEvent(.mossProgress(tool: "query", state: "finished"))
        #expect(session.mossActiveTool == nil)
        session.handleServerEvent(.mossDone(status: "ok"))
        #expect(session.mossSummary == nil)

        session.handleServerEvent(.transcriptAssistant(text: "You have two meetings.", isFinal: false, interrupted: false, spokenMs: nil, messageId: nil))
        #expect(session.phase != .speaking)
        let audio = LiveVoiceBinaryFrame(codec: .pcm16, epoch: 1, payload: Data([1, 2])).encode()
        #expect(session.handleBinaryFrame(audio))
        #expect(session.phase == .speaking)
        #expect(session.liveAssistantText == "You have two meetings.")
        #expect(!session.liveAssistantFinal)

        session.handleServerEvent(.transcriptAssistant(text: "You have two meetings.", isFinal: true, interrupted: false, spokenMs: 900, messageId: "msg-a1"))
        #expect(session.liveAssistantMessageId == "msg-a1")

        session.handleServerEvent(.turnComplete(epoch: 1))
        #expect(session.phase == .speaking)
        session.playbackFinished(epoch: 1)
        #expect(session.liveAssistantFinal)
        #expect(session.phase == .listening)

        // Starting the next spoken turn clears the completed assistant provisional text and ids.
        session.handleServerEvent(.transcriptUser(text: "Thanks", isFinal: false, messageId: nil))
        #expect(session.liveUserText == "Thanks")
        #expect(session.liveUserMessageId == nil)
        #expect(session.liveAssistantText.isEmpty)
        #expect(session.liveAssistantMessageId == nil)
        #expect(!session.liveAssistantFinal)

        // Silent typed note sets user turn and clears assistant provisional text.
        session.sendText("Follow up tomorrow")
        let optimisticCount = session.transcript.count
        session.handleServerEvent(.transcriptUser(text: "Follow up tomorrow", isFinal: true, messageId: "typed"))
        #expect(session.transcript.count == optimisticCount)
        #expect(session.liveUserText == "Follow up tomorrow")
        #expect(session.liveUserFinal)
        #expect(session.liveAssistantText.isEmpty)

        session.stop()
        #expect(!session.active)
        #expect(session.boundThreadId == nil)
        #expect(session.liveUserText.isEmpty)
        #expect(session.liveUserMessageId == nil)
        #expect(session.liveAssistantText.isEmpty)
        #expect(session.liveAssistantMessageId == nil)
        #expect(session.mossActiveTool == nil)
    }

    @Test("Committed speech and manual stop request the saved thread, even after starting a new chat")
    @MainActor
    func refreshTranscript() {
        let session = LiveVoiceSession()
        var reads: [String] = []
        session.onTranscriptChange = { reads.append($0) }
        session.handleServerEvent(.sessionReady(sessionId: "s", threadId: "thread", agent: "moss", voice: "Aoede", codec: "pcm16", resumed: false))
        session.handleServerEvent(.transcriptUser(text: "Okay", isFinal: false, messageId: nil))
        #expect(reads.isEmpty)
        session.handleServerEvent(.transcriptUser(text: "Okay, thanks.", isFinal: true, messageId: "u"))
        session.handleServerEvent(.transcriptAssistant(text: "Bye!", isFinal: true, interrupted: false, spokenMs: 500, messageId: "a"))
        #expect(reads == ["thread", "thread"])
        session.stop()
        session.stop()
        #expect(reads == ["thread", "thread", "thread"])
    }

    @Test("A server goodbye stops input immediately and plays the remaining audio once")
    @MainActor
    func goodbye() {
        let session = LiveVoiceSession()
        var reads: [String] = []
        session.onTranscriptChange = { reads.append($0) }
        session.handleServerEvent(.sessionReady(sessionId: "s", threadId: "thread", agent: "moss", voice: "Aoede", codec: "pcm16", resumed: true))
        #expect(session.handleBinaryFrame(LiveVoiceBinaryFrame(codec: .pcm16, epoch: 1, payload: Data([1, 2])).encode()))
        session.handleServerEvent(.turnComplete(epoch: 1))
        session.handleServerEvent(.parse(Data(#"{"type":"session.ended"}"#.utf8)))
        session.toggleMute()
        #expect(session.isMuted && !session.canSendText && session.phase == .speaking)
        session.playbackFinished(epoch: 1)
        #expect(!session.active && session.errorMessage == nil)
        #expect(reads == ["thread"])
    }

    @Test("Simultaneous lookups, cancellation and speech permission are session scoped")
    @MainActor
    func concurrentWork() {
        let session = LiveVoiceSession()
        func receive(_ frame: String) {
            session.handleServerEvent(.parse(Data(frame.utf8)))
        }
        #expect(!session.sendText("Keep this draft"))
        receive(#"{"type":"session.ready","sessionId":"s","threadId":"t","proactive":true}"#)
        #expect(session.allowsProactiveSpeech && !session.proactiveSpeech)
        receive(#"{"type":"proactive.prompt","summary":"Another conversation has an update."}"#)
        #expect(session.notice == "Another conversation has an update." && session.transcript.isEmpty)
        session.dismissNotice()
        #expect(session.notice == nil)
        receive(#"{"type":"error","message":"No transcript available."}"#)
        #expect(session.notice == "No transcript available." && session.active)
        receive(#"{"type":"session.preferences","proactiveSpeech":true}"#)
        #expect(session.proactiveSpeech)
        receive(#"{"type":"moss.working","callId":"p","summary":"Looking for recipes"}"#)
        receive(#"{"type":"moss.progress","state":"started","callId":"p","toolCallId":"a","tool":"query"}"#)
        receive(#"{"type":"moss.progress","state":"started","callId":"p","toolCallId":"b","tool":"query"}"#)
        receive(#"{"type":"moss.progress","state":"finished","callId":"p","toolCallId":"b","tool":"query"}"#)
        #expect(session.activeTools.map(\.toolCallId) == ["a"])
        receive(#"{"type":"moss.progress","state":"started","callId":"c","toolCallId":"c","tool":"neighborhood"}"#)
        #expect(session.handoffs.count == 1 && session.activeTools.count == 2)
        receive(#"{"type":"tool.cancel","callIds":["p"]}"#)
        receive(#"{"type":"moss.done","callId":"p"}"#)
        #expect(session.phase == .working && session.mossActiveTool == "neighborhood")
        receive(#"{"type":"moss.progress","state":"finished","callId":"c","toolCallId":"c","tool":"neighborhood"}"#)
        #expect(session.phase == .listening && session.activeTools.isEmpty)
        session.stop()
        #expect(!session.proactiveSpeech && !session.allowsProactiveSpeech)
    }

    @Test("Session metadata parses provider/wire/model and empty hearing clears do not wipe finalized captions")
    @MainActor
    func emptyHearingAndSonioxMetadata() {
        let session = LiveVoiceSession()
        let ready =
            #"{"type":"session.ready","sessionId":"s1","threadId":"th-1","agent":"moss","provider":"soniox","wire":"sonioxomnio","model":"omnio-v1","voice":"Emma","codec":"pcm16"}"#
        session.handleServerEvent(.parse(Data(ready.utf8)))
        #expect(session.provider == "soniox")
        #expect(session.wire == "sonioxomnio")
        #expect(session.model == "omnio-v1")

        // Provisional user hearing cleared before finalization removes the draft entry.
        session.handleServerEvent(.transcriptUser(text: "uh", isFinal: false, messageId: nil))
        #expect(session.liveUserText == "uh")
        #expect(session.transcript.count == 1)
        session.handleServerEvent(.transcriptUser(text: "", isFinal: false, messageId: nil))
        #expect(session.liveUserText.isEmpty)
        #expect(session.transcript.isEmpty)

        // Trailing empty hearing after a finalized turn preserves both user and assistant captions.
        session.handleServerEvent(.transcriptUser(text: "Hey, how are you?", isFinal: true, messageId: "u1"))
        session.handleServerEvent(.transcriptAssistant(text: "I'm well, thanks.", isFinal: true, interrupted: false, spokenMs: 800, messageId: "a1"))
        session.handleServerEvent(.transcriptUser(text: "", isFinal: false, messageId: nil))
        #expect(session.liveUserText == "Hey, how are you?")
        #expect(session.liveUserFinal)
        #expect(session.liveAssistantText == "I'm well, thanks.")
        #expect(session.liveAssistantFinal)
        #expect(session.transcript.count == 2)

        session.stop()
        #expect(session.provider == nil)
        #expect(session.wire == nil)
        #expect(session.model == nil)
    }
}
