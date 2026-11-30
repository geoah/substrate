import Foundation
import SubstrateAPI

/// The substrate's speech routes: what its operator offers, a transcript of
/// a recording, and a short-lived credential for one live session. The
/// vendor's key never leaves the server.
public struct HostedSpeech: Sendable {
    public var client: SubstrateClient

    public init(client: SubstrateClient) {
        self.client = client
    }

    /// One vendor the operator offers.
    public struct Offer: Codable, Equatable, Sendable {
        public var id: String
        public var batchModel: String?
        public var liveModel: String?
        public var maxLiveSeconds: Int?

        public var vendor: SpeechVendor? { SpeechVendor(rawValue: id) }
    }

    struct Offers: Codable {
        var providers: [Offer]
    }

    /// A live session's credential: the vendor's socket and the token that
    /// opens it, good once and briefly.
    public struct Session: Codable, Equatable, Sendable {
        public var provider: String
        public var model: String
        public var url: String
        public var token: String
        public var expiresAt: String?
        public var maxSeconds: Int?
        public var sampleRate: Int?

        func socketURL() throws -> URL {
            guard let url = URL(string: url), url.scheme == "wss" else {
                throw SpeechProblem("The substrate named a speech address that is not a secure socket.")
            }
            return url
        }
    }

    public struct Transcript: Codable, Equatable, Sendable {
        public var text: String
        public var provider: String?
        public var model: String?
        public var seconds: Double?
    }

    /// The vendors the operator offers; none where it offers none, or the
    /// server is older than the route.
    public func offers() async throws -> [Offer] {
        let response = try await client.send("GET", "api/v1/speech", accept: [404], timeout: SubstrateClient.Timeout.quick)
        if response.status == 404 { return [] }
        return try response.decode(Offers.self).providers
    }

    public func session(_ vendor: SpeechVendor, language: String?) async throws -> Session {
        var body: [String: String] = ["provider": vendor.rawValue]
        if let language { body["language"] = language }
        return try await client.send("POST", "api/v1/speech/sessions", body: .encoding(body), timeout: SubstrateClient.Timeout.quick)
            .decode(Session.self)
    }

    /// A transcript of a WAV recording, through the operator's `vendor`.
    public func transcribe(wav: Data, vendor: SpeechVendor, language: String?) async throws -> Transcript {
        var query = [("provider", vendor.rawValue)]
        if let language { query.append(("language", language)) }
        return try await client.send(
            "POST", "api/v1/speech/transcriptions", query: query, body: .bytes(wav, contentType: "audio/wav"),
            timeout: SubstrateClient.Timeout.serverWork
        ).decode(Transcript.self)
    }
}

/// Why speech could not start or went wrong, in a sentence a person reads.
public struct SpeechProblem: LocalizedError, Equatable, Sendable {
    public let text: String
    public init(_ text: String) { self.text = text }
    public var errorDescription: String? { text }
}
