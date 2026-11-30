import Foundation

#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// A recording made into text after the fact, with the owner's own key:
/// one upload to the vendor, or Soniox's file, transcription and poll.
public struct OwnKeyTranscription: Sendable {
    public var vendor: SpeechVendor
    public var key: String
    public var session: URLSession

    public init(vendor: SpeechVendor, key: String, session: URLSession = .shared) {
        self.vendor = vendor
        self.key = key
        self.session = session
    }

    public func transcribe(wav: Data, language: String?) async throws -> String {
        switch vendor {
        case .openai:
            var form = Multipart()
            form.file("file", filename: "audio.wav", type: "audio/wav", wav)
            form.field("model", vendor.batchModel)
            form.field("response_format", "json")
            if let language { form.field("language", language) }
            var request = URLRequest(url: URL(string: "https://api.openai.com/v1/audio/transcriptions")!, timeoutInterval: 300)
            request.httpMethod = "POST"
            request.setValue("Bearer \(key)", forHTTPHeaderField: "Authorization")
            request.setValue(form.contentType, forHTTPHeaderField: "Content-Type")
            request.httpBody = form.closed
            return try text(of: try await send(request), field: "text")
        case .elevenlabs:
            var form = Multipart()
            form.file("file", filename: "audio.wav", type: "audio/wav", wav)
            form.field("model_id", vendor.batchModel)
            if let language { form.field("language_code", language) }
            var request = URLRequest(url: URL(string: "https://api.elevenlabs.io/v1/speech-to-text")!, timeoutInterval: 300)
            request.httpMethod = "POST"
            request.setValue(key, forHTTPHeaderField: "xi-api-key")
            request.setValue(form.contentType, forHTTPHeaderField: "Content-Type")
            request.httpBody = form.closed
            return try text(of: try await send(request), field: "text")
        case .soniox:
            return try await soniox(wav: wav, language: language)
        }
    }

    private func soniox(wav: Data, language: String?) async throws -> String {
        let base = URL(string: "https://api.soniox.com/v1")!
        var form = Multipart()
        form.file("file", filename: "audio.wav", type: "audio/wav", wav)
        var upload = authorized(base.appending(path: "files"), method: "POST")
        upload.setValue(form.contentType, forHTTPHeaderField: "Content-Type")
        upload.httpBody = form.closed
        let file = try text(of: try await send(upload), field: "id")
        defer { forget(base.appending(path: "files/\(file)")) }
        var create = authorized(base.appending(path: "transcriptions"), method: "POST")
        var body: [String: Any] = ["file_id": file, "model": vendor.batchModel]
        if let language { body["language_hints"] = [language] }
        create.setValue("application/json", forHTTPHeaderField: "Content-Type")
        create.httpBody = try JSONSerialization.data(withJSONObject: body)
        let job = try text(of: try await send(create), field: "id")
        defer { forget(base.appending(path: "transcriptions/\(job)")) }
        // A recording is transcribed in a fraction of its length; ten
        // minutes of asking covers the longest one the library makes.
        for _ in 0 ..< 600 {
            let status = try text(of: try await send(authorized(base.appending(path: "transcriptions/\(job)"), method: "GET")), field: "status")
            if status == "completed" { break }
            if status == "error" { throw SpeechProblem("Soniox could not transcribe the recording.") }
            try await Task.sleep(for: .seconds(1))
        }
        return try text(of: try await send(authorized(base.appending(path: "transcriptions/\(job)/transcript"), method: "GET")), field: "text")
    }

    private func authorized(_ url: URL, method: String) -> URLRequest {
        var request = URLRequest(url: url, timeoutInterval: 300)
        request.httpMethod = method
        request.setValue("Bearer \(key)", forHTTPHeaderField: "Authorization")
        return request
    }

    /// Soniox keeps a file and a transcription until they are deleted.
    private func forget(_ url: URL) {
        let request = authorized(url, method: "DELETE")
        let session = session
        Task { _ = try? await session.data(for: request) }
    }

    private func send(_ request: URLRequest) async throws -> Data {
        let (data, response) = try await session.data(for: request, delegate: RefuseRedirects())
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        guard (200 ..< 300).contains(status) else { throw Self.refusal(vendor, status: status, body: data) }
        return data
    }

    private func text(of data: Data, field: String) throws -> String {
        guard let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any], let value = object[field] as? String else {
            throw SpeechProblem("\(vendor.name) answered with something other than a transcript.")
        }
        return value.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    /// A vendor's refusal in a sentence, its own words after it.
    static func refusal(_ vendor: SpeechVendor, status: Int, body: Data) -> SpeechProblem {
        let said = String(decoding: body.prefix(300), as: UTF8.self)
        let line =
            switch status {
            case 401, 403: "\(vendor.name) did not accept the API key. Check it in Settings → Voice."
            case 402: "The \(vendor.name) account has run out of credit."
            case 429: "\(vendor.name) asked to slow down. Try again in a minute."
            case 300 ..< 400: "\(vendor.name) answered with a redirect, and the key is never sent on."
            case 500...: "\(vendor.name) had a problem on its side (HTTP \(status)). Try again later."
            default: "\(vendor.name) turned the recording down (HTTP \(status))."
            }
        return SpeechProblem(said.isEmpty ? line : line + "\n" + said)
    }
}

/// A key is sent to its vendor's address alone: a redirect is never
/// followed, so it cannot carry the key anywhere else.
final class RefuseRedirects: NSObject, URLSessionTaskDelegate {
    func urlSession(
        _ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest
    ) async -> URLRequest? {
        nil
    }
}

struct Multipart {
    let boundary = "substrate-speech-\(UUID().uuidString)"
    var body = Data()

    var contentType: String { "multipart/form-data; boundary=\(boundary)" }

    mutating func field(_ name: String, _ value: String) {
        body.append(Data("--\(boundary)\r\nContent-Disposition: form-data; name=\"\(name)\"\r\n\r\n\(value)\r\n".utf8))
    }

    mutating func file(_ name: String, filename: String, type: String, _ data: Data) {
        body.append(
            Data("--\(boundary)\r\nContent-Disposition: form-data; name=\"\(name)\"; filename=\"\(filename)\"\r\nContent-Type: \(type)\r\n\r\n".utf8))
        body.append(data)
        body.append(Data("\r\n".utf8))
    }

    var closed: Data { body + Data("--\(boundary)--\r\n".utf8) }
}
