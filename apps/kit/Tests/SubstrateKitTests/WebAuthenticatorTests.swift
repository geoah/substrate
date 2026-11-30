#if canImport(AuthenticationServices)
import AuthenticationServices
import Foundation
import Testing

@testable import SubstrateDeviceApple

/// ASWebAuthenticationSession calls its completion handler on a queue of its
/// own. A handler that Swift takes for main-actor code stops the app there
/// (Substrate Today 0.126.1-pre on macOS, signing in), so each handler is
/// called here from a thread that is not the main one.
@Suite(.timeLimit(.minutes(1))) struct WebAuthenticatorHandlers {
    @Test func aClaimedCallbackComesBackFromAnotherThread() async throws {
        let gate = ResumeGate<URL>()
        nonisolated(unsafe) let handler = WebAuthenticator.callbackReturned(gate)
        let sent = URL(string: "https://example.test/callback?code=1")!
        let got = try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<URL, Error>) in
            gate.set(continuation)
            Thread.detachNewThread { handler(sent, nil) }
        }
        #expect(got == sent)
    }

    @Test func aClosedSheetIsACancelFromAnotherThread() async {
        let gate = ResumeGate<[String: String]>()
        nonisolated(unsafe) let handler = WebAuthenticator.sheetClosed(gate)
        let closed = ASWebAuthenticationSessionError(.canceledLogin)
        await #expect(throws: WebAuthenticator.Cancelled.self) {
            try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<[String: String], Error>) in
                gate.set(continuation)
                Thread.detachNewThread { handler(nil, closed) }
            }
        }
    }
}
#endif
