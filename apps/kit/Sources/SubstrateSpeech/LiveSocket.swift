import Foundation

#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// One live session with a vendor over a WebSocket: the opening frames,
/// then audio as it comes, then the closing frames; what the vendor says
/// arrives as `events`. Audio sent before the socket opens waits in order.
final class LiveSocket: @unchecked Sendable {
    let wire: LiveWire
    let events: AsyncStream<SpeechEvent>
    private let continuation: AsyncStream<SpeechEvent>.Continuation
    private let audio: AsyncStream<Data>
    private let audioInput: AsyncStream<Data>.Continuation
    private let session: URLSession
    private let task: URLSessionWebSocketTask
    private var sender: Task<Void, Never>?
    private var receiver: Task<Void, Never>?

    init(_ wire: LiveWire) {
        self.wire = wire
        (events, continuation) = AsyncStream<SpeechEvent>.makeStream()
        (audio, audioInput) = AsyncStream<Data>.makeStream()
        session = URLSession(configuration: .ephemeral)
        var request = wire.request
        request.timeoutInterval = 15
        task = session.webSocketTask(with: request)
    }

    func open() {
        task.resume()
        let parser = wire.parser()
        receiver = Task { [task, continuation] in
            while !Task.isCancelled {
                do {
                    let message = try await task.receive()
                    let data: Data
                    switch message {
                    case .string(let text): data = Data(text.utf8)
                    case .data(let bytes): data = bytes
                    @unknown default: continue
                    }
                    for event in parser.events(data) {
                        continuation.yield(event)
                        if case .finished = event { continuation.finish() }
                    }
                } catch {
                    if !Task.isCancelled {
                        continuation.yield(.failed(Self.sentence(error, task: task, vendor: wire.vendor)))
                    }
                    continuation.finish()
                    return
                }
            }
        }
        sender = Task { [task, audio, wire] in
            do {
                for frame in wire.opening { try await task.send(Self.message(frame)) }
                for await chunk in audio { try await task.send(Self.message(wire.audio(chunk))) }
                for frame in wire.closing { try await task.send(Self.message(frame)) }
            } catch {}
        }
    }

    /// Called on the microphone's thread.
    func send(_ chunk: Data) {
        audioInput.yield(chunk)
    }

    /// Ends the input: the closing frames go after the last audio. It waits
    /// for every queued frame to be sent, as long as a stalled socket takes,
    /// so a caller that must answer bounds it and `close`s at its deadline.
    func endInput() async {
        audioInput.finish()
        await sender?.value
    }

    func close() {
        audioInput.finish()
        sender?.cancel()
        receiver?.cancel()
        task.cancel(with: .normalClosure, reason: nil)
        session.invalidateAndCancel()
        continuation.finish()
    }

    private static func message(_ frame: WireFrame) -> URLSessionWebSocketTask.Message {
        switch frame {
        case .text(let text): .string(text)
        case .binary(let data): .data(data)
        }
    }

    /// Why the socket ended, in a sentence: the vendor's refusal of the
    /// handshake by its status, else the connection's own reason.
    static func sentence(_ error: Error, task: URLSessionWebSocketTask, vendor: SpeechVendor) -> String {
        if let response = task.response as? HTTPURLResponse, response.statusCode >= 300 {
            return OwnKeyTranscription.refusal(vendor, status: response.statusCode, body: Data()).text
        }
        if let reason = task.closeReason, let text = String(data: reason, encoding: .utf8), !text.isEmpty {
            return "\(vendor.name) ended the session: \(text)"
        }
        return "The connection to \(vendor.name) was lost: \(error.localizedDescription)"
    }
}
