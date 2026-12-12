import Foundation
import SubstrateAPI
import SubstrateCore

#if canImport(CryptoKit)
import CryptoKit
#endif

/// A device selection cannot follow the inspector to another revision or repository.
public struct EvidenceTarget: Codable, Hashable, Sendable {
    public let task: String
    public let version: Int
    public let server: URL
    public let repository: String
    var path: String { TodayKinds.task + "/" + task }
}

/// Bytes are transient. A serialized command, event or app state cannot replay a private upload.
public struct EvidenceImage: Codable, Hashable, Sendable, Identifiable {
    public let id: UUID
    public let capturedAt: Date?
    public private(set) var png: Data?
    public static let limit = 12 * 1024 * 1024
    enum CodingKeys: String, CodingKey { case id, capturedAt }

    public init?(png: Data, capturedAt: Date? = nil) {
        guard png.count <= Self.limit, png.starts(with: [137, 80, 78, 71, 13, 10, 26, 10]) else { return nil }
        id = UUID()
        self.png = png
        self.capturedAt = capturedAt
    }

    func matches(_ digest: String) -> Bool {
        guard let png else { return false }
        #if canImport(CryptoKit)
        return digest == "blob-sha256-" + SHA256.hash(data: png).map { String(format: "%02x", $0) }.joined()
        #else
        return digest.range(of: #"^blob-sha256-[a-f0-9]{64}$"#, options: .regularExpression) != nil
        #endif
    }
}

public struct EvidenceFile: Codable, Hashable, Sendable, Identifiable {
    public let id: String
    let task: String
    public let version: Int
    public let capturedAt: Date?
    public let attachedAt: Date
    let digest: String

    init?(_ record: Record) {
        guard record.kind == TodayKinds.evidenceFile, record.deletedAt == nil,
            let path = record["task"]?.referencePath, let ref = RecordReference(path: path), ref.kind == TodayKinds.task,
            let version = record["taskVersion"]?.int, version > 0,
            let file = record["image"], let digest = file["digest"]?.text ?? file.text,
            digest.range(of: #"^blob-sha256-[a-f0-9]{64}$"#, options: .regularExpression) != nil,
            (file["status"]?.text ?? "stored") == "stored", (file["mediaType"]?.text ?? "image/png") == "image/png",
            (file["size"]?.int ?? 0) <= EvidenceImage.limit
        else { return nil }
        id = record.id
        task = ref.recordID
        self.version = version
        self.digest = digest
        attachedAt = record.createdDate
        capturedAt = record["origin"]?.text == "window" ? record["capturedAt"]?.text.flatMap(Timestamp.parse) : nil
    }
}

public enum EvidenceOperation: Codable, Hashable, Sendable {
    case attach(EvidenceImage)
    case view(EvidenceFile)
}

public enum EvidenceStatus: Codable, Equatable, Sendable {
    case busy
    case saved
    case preview(EvidenceImage)
    case failed(String)
}

public struct EvidenceTransfer: Codable, Equatable, Sendable {
    let target: EvidenceTarget
    let request: UUID
    let status: EvidenceStatus
}

extension DayEngine {
    func evidenceTarget(_ task: TaskItem) -> EvidenceTarget? {
        guard day.discovery.holds(TodayKinds.evidenceFile), day.reachable,
            task.version > 0, task.isOpen || task.isProposed, let server = day.server, let repository = day.evidenceRepository
        else { return nil }
        return EvidenceTarget(task: task.id, version: task.version, server: server, repository: repository)
    }
}

extension EvidenceTarget {
    private func current(_ client: SubstrateClient) async throws -> Bool {
        guard let row = try await client.record(TodayKinds.task, task), row.id == task, row.kind == TodayKinds.task,
            row.version == version, let status = row["status"]?.text
        else { return false }
        return status == "open" || status == "proposed"
    }

    func perform(_ operation: EvidenceOperation, client: SubstrateClient) async -> EvidenceStatus {
        let changed = EvidenceStatus.failed("The task changed. Reopen it before attaching an image.")
        let unavailable = EvidenceStatus.failed("Couldn’t verify this image. Refresh the task and try again.")
        guard server == client.server else { return changed }
        do {
            switch operation {
            case let .attach(image):
                guard let png = image.png, try await current(client) else { return changed }
                let blob = try await client.putBlob(png, mediaType: "image/png")
                guard blob.size == png.count, image.matches(blob.digest) else { return unavailable }
                // No outbox. A failed second check leaves only an unreferenced blob for collection.
                guard try await current(client) else { return changed }
                let id = "image-" + image.id.uuidString.lowercased()
                var properties: [String: JSONValue] = [
                    "task": .string(path), "taskVersion": .number(Decimal(version)), "image": .string(blob.digest),
                    "origin": image.capturedAt == nil ? "imported" : "window",
                ]
                if let date = image.capturedAt { properties["capturedAt"] = .string(Timestamp.format(date)) }
                let result: Record
                do {
                    result = try await client.put(TodayKinds.evidenceFile, id, properties: properties, ifVersion: 0)
                } catch {
                    // A previous attempt may have landed before the connection was lost.
                    guard let existing = try await client.record(TodayKinds.evidenceFile, id) else { throw error }
                    result = existing
                }
                guard let file = EvidenceFile(result), file.id == id, file.task == task, file.version == version, file.digest == blob.digest else {
                    return unavailable
                }
                return .saved
            case let .view(file):
                guard file.task == task, let row = try await client.record(TodayKinds.evidenceFile, file.id), EvidenceFile(row) == file else {
                    return unavailable
                }
                let request = try client.request("GET", "api/v1/blobs/" + file.digest, accept: "image/png")
                let data = try await client.send(request).data
                guard let image = EvidenceImage(png: data, capturedAt: file.capturedAt), image.matches(file.digest) else { return unavailable }
                return .preview(image)
            }
        } catch {
            return .failed("Couldn’t confirm the image. Check your connection and reopen the task.")
        }
    }
}
