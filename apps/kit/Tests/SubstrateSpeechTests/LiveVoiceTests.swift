import Foundation
import Testing

@testable import SubstrateSpeech

@Suite("LiveVoice")
struct LiveVoiceTests {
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

        session.bargeIn()
        #expect(session.epoch == 2)
        #expect(!session.handleBinaryFrame(ep1))

        let ep2 = LiveVoiceBinaryFrame(codec: .pcm16, epoch: 2, payload: Data([5, 6, 7, 8])).encode()
        #expect(session.handleBinaryFrame(ep2))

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
}
