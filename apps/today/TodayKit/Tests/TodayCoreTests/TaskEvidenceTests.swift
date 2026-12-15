import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateDevice
import SubstrateRuntime
import SubstrateScreens
import SubstrateTesting
import Testing

@testable import TodayCore

#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

private let pixel = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
private let digest = "blob-sha256-431ced6916a2a21a156e38701afe55bbd7f88969fbbfc56d7fe099d47f265460"
private let taskPath = "/api/v1/" + TodayKinds.task + "/sample"
private let row = #"{"kind":"substrate.reamde.dev/tasks/task","id":"sample","version":2,"properties":{"name":"Collect image","status":"open"}}"#

private struct ImageServer: HTTPTransport {
    let stub: StubTransport
    func data(for request: URLRequest) async throws -> (Data, HTTPURLResponse) {
        let (data, response) = try await stub.data(for: request)
        if request.url?.path == "/api/v1/blobs/" + digest, let png = Data(base64Encoded: pixel) { return (png, response) }
        return (data, response)
    }
}

@Suite("Evidence on task revisions")
struct TaskEvidenceTests {
    @Test(arguments: [false, true])
    func attachmentAndPreview(captured: Bool) async throws {
        let transport = StubTransport()
        let server = try #require(TodayFixtures.server)
        let client = SubstrateClient(server: server, token: "sample", transport: ImageServer(stub: transport))
        let target = EvidenceTarget(task: "sample", version: 2, server: server, repository: "sample")
        let png = try #require(Data(base64Encoded: pixel))
        let image = try #require(EvidenceImage(png: png, capturedAt: captured ? TodayFixtures.at("11:30") : nil))
        let id = "image-" + image.id.uuidString.lowercased()
        let url = "/api/v1/mneme.rxtx.dev/assistant/evidencefile/" + id
        let output = """
            {"kind":"mneme.rxtx.dev/assistant/evidencefile","id":"\(id)","version":1,"properties":{
                "task":{"ref":"substrate.reamde.dev/tasks/task/sample"},"taskVersion":2,"origin":"\(captured ? "window" : "imported")",
                "capturedAt":"2026-01-01T12:30:00Z","image":{"digest":"\(digest)","size":68,"status":"stored","mediaType":"image/png"}}}
            """
        transport.on("GET", taskPath, json: row)
        transport.on("PUT", "/api/v1/blobs", json: #"{"digest":"\#(digest)","size":68}"#)
        transport.on("PUT", url, json: output)
        transport.on("GET", url, json: output)
        transport.on("GET", "/api/v1/blobs/" + digest)
        #expect(await target.perform(.attach(image), client: client) == .saved)
        let body = try JSONValue(data: #require(transport.sent("PUT", url).first?.httpBody))
        #expect(body["ifVersion"]?.int == 0)
        #expect(body["properties"]?["taskVersion"] == 2 && body["properties"]?["image"]?.text == digest)
        #expect(body["properties"]?["task"] == "substrate.reamde.dev/tasks/task/sample")
        #expect((body["properties"]?["capturedAt"] != nil) == captured)
        #expect(transport.sent("GET", taskPath).count == 2 && transport.sent("PUT", "/api/v1/blobs").first?.httpBody == png)
        // The create succeeded but the reply was lost. Reuse its ID and verify the existing revision.
        transport.replace("PUT", url, status: 409)
        #expect(await target.perform(.attach(image), client: client) == .saved)
        let record = try JSONDecoder().decode(Record.self, from: Data(output.utf8))
        let file = try #require(EvidenceFile(record))
        #expect((file.capturedAt != nil) == captured)
        let result = await target.perform(.view(file), client: client)
        guard case let .preview(loaded) = result else {
            Issue.record("Image unavailable")
            return
        }
        #expect(loaded.png == png)
        #expect(transport.requests.allSatisfy { $0.value(forHTTPHeaderField: "Authorization") == "Bearer sample" })
        #expect(transport.requests.allSatisfy { $0.httpMethod == "GET" || $0.url?.path == url || $0.url?.path == "/api/v1/blobs" })
        transport.replace("GET", url, json: output.replacingOccurrences(of: "/sample", with: "/other"))
        guard case .failed = await target.perform(.view(file), client: client) else {
            Issue.record("Cross-task image")
            return
        }
        #expect(transport.sent("GET", "/api/v1/blobs/" + digest).count == 1)
    }

    @Test(arguments: [false, true])
    func changedTask(afterUpload: Bool) async throws {
        let stub = StubTransport()
        let server = try #require(TodayFixtures.server)
        let client = SubstrateClient(server: server, token: "sample", transport: stub)
        let target = EvidenceTarget(task: "sample", version: 2, server: server, repository: "sample")
        let data = try #require(Data(base64Encoded: pixel))
        let image = try #require(EvidenceImage(png: data))
        if afterUpload { stub.on("GET", taskPath, json: row) }
        stub.on("GET", taskPath, json: row.replacingOccurrences(of: "open", with: "done"))
        stub.on("PUT", "/api/v1/blobs", json: #"{"digest":"\#(digest)","size":68}"#)
        guard case .failed = await target.perform(.attach(image), client: client) else {
            Issue.record("Attached to changed task")
            return
        }
        #expect(stub.requests.filter { $0.httpMethod == "PUT" }.count == (afterUpload ? 1 : 0))
        #expect(EvidenceImage(png: Data("wrong".utf8)) == nil)
        let encoded = try JSONEncoder().encode(image)
        #expect(!String(decoding: encoded, as: UTF8.self).contains("iVBOR"))
        let replay = try JSONDecoder().decode(EvidenceImage.self, from: encoded)
        #expect(replay.png == nil)
        #expect(stub.requests.count == (afterUpload ? 3 : 1))
    }

    @Test func commandsStayWithTheTaskAndRepository() async throws {
        let clock = TestClock(now: TodayFixtures.at("11:30"))
        let harness = ControllerHarness(TodayFixtures.app, clock: clock, environment: AppEnvironment.testing(clock: clock), performsEffects: false)
        await startLoad(harness, "11:30") { state in
            state.discovery = TodayCore.Discovery(present: TodayKinds.linkable)
            state.linked.records[TodayKinds.task + "/sample"] = Record(
                id: "sample", kind: TodayKinds.task, properties: ["name": "Collect image", "status": "proposed"], version: 2)
        }
        await harness.deliver(.records(.linked(LinkSnapshot(phase: .signedIn, server: TodayFixtures.server, repository: "sample", online: true))))
        let app = await harness.presentation
        let target = try #require(app.island.taskContexts["sample"]?.evidenceTarget)
        let data = try #require(Data(base64Encoded: pixel))
        let image = try #require(EvidenceImage(png: data))
        harness.clearTrace()
        let stale = EvidenceTarget(task: "sample", version: 1, server: target.server, repository: target.repository)
        let other = EvidenceTarget(task: "sample", version: 2, server: target.server, repository: "other")
        for candidate in [other, stale, target, target] { await harness.send(.taskEvidence(candidate, .attach(image))) }
        let transfers = harness.effects.compactMap { effect -> UUID? in
            if case let .transferEvidence(_, _, id) = effect { return id }
            return nil
        }
        #expect(transfers.count == 1)
        #expect(startWrites(harness).isEmpty)
        await harness.send(.clearEvidence(target))
        await harness.deliver(.evidenceReturned(try #require(transfers.first), .preview(image)))
        #expect(await harness.state.evidence == nil)
    }
}
