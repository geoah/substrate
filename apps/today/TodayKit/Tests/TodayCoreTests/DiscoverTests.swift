import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateTesting
import Testing

@testable import TodayCore

#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

// What the repository holds, as the app asks a server for it
// (`TodayReads.discover`), against a scripted one: which of the provider's
// functions it finds, and what a lookup that fails means.

private func path(_ function: String) -> String {
    "/api/v1/substrate.reamde.dev/core/function/providers.substrate.reamde.dev%2Fslack%2F\(function)"
}

private func held(_ function: String) -> String {
    #"{"id":"providers.substrate.reamde.dev/slack/\#(function)","kind":"substrate.reamde.dev/core/function","properties":{},"version":1}"#
}

@Suite("What the repository holds, as the server says")
struct DiscoverTests {
    private static let post = "providers.substrate.reamde.dev/slack/postmessage"
    private static let read = "providers.substrate.reamde.dev/slack/readmessages"

    private func discover(_ stub: StubTransport) async throws -> TodayCore.Discovery {
        let client = SubstrateClient(server: try #require(TodayFixtures.server), token: "t", transport: stub)
        return try await TodayReads.discover(client, now: TodayFixtures.at("11:30"))
    }

    /// The two functions a reply goes through are looked for by name, and
    /// only the server's own not-found says one is not there.
    @Test func aFunctionIsAbsentOnlyWhereTheServerSaysItIsNotFound() async throws {
        #expect(ReplyPlaces.functions == [Self.post, Self.read])
        // Both are held: a reply can be sent through the provider.
        let both = StubTransport()
        both.on("GET", path("postmessage"), json: held("postmessage")).on("GET", path("readmessages"), json: held("readmessages"))
        #expect(try await discover(both).functions == [Self.post, Self.read])
        #expect(both.sent("GET", path("postmessage")).count == 1 && both.sent("GET", path("readmessages")).count == 1)
        // One answers 404, which every route of the scripted server does unless told otherwise: it is absent, and
        // that is an answer, kept as one.
        let one = StubTransport()
        one.on("GET", path("postmessage"), json: held("postmessage"))
        #expect(try await discover(one).functions == [Self.post])
        #expect(try await discover(StubTransport()).functions == [])
        // One the owner deleted reads as absent too.
        let deleted = StubTransport()
        deleted.on("GET", path("postmessage"), json: held("postmessage"))
        deleted.on(
            "GET", path("readmessages"),
            json: #"{"id":"x","kind":"substrate.reamde.dev/core/function","properties":{},"version":2,"deletedAt":"2026-11-18T09:00:00Z"}"#)
        #expect(try await discover(deleted).functions == [Self.post])
    }

    /// A lookup that fails for any other reason says nothing of what the
    /// repository holds. Taken as "the function is not there", one lost
    /// connection was kept for six hours, and every Send of the day was a
    /// "Copy and open". It fails the whole of the asking instead, as a
    /// declaration's failed read does, so the answer kept before stands
    /// and the repository is asked again.
    @Test func aLookupThatFailsFailsTheAskingAndIsNeverReadAsNoFunction() async throws {
        // The connection is lost on the second lookup.
        let lost = StubTransport()
        lost.on("GET", path("postmessage"), json: held("postmessage"))
        lost.fail("GET", path("readmessages"), with: URLError(.networkConnectionLost))
        await #expect(throws: URLError.self) { _ = try await discover(lost) }
        // On the first, likewise: it times out.
        let slow = StubTransport()
        slow.fail("GET", path("postmessage"), with: URLError(.timedOut))
        slow.on("GET", path("readmessages"), json: held("readmessages"))
        await #expect(throws: URLError.self) { _ = try await discover(slow) }
        // The server answers an error of its own.
        let broken = StubTransport()
        broken.on("GET", path("postmessage"), json: held("postmessage"))
        broken.on("GET", path("readmessages"), status: 500, json: #"{"error":{"code":"internal","message":"The server failed."}}"#)
        await #expect(throws: (any Error).self) { _ = try await discover(broken) }

        // The root keeps what it knew: a failed asking moves nothing it holds, and says why.
        let harness = ControllerHarness(TodayFixtures.app, environment: startEnvironment("11:30"), performsEffects: false)
        await startLoad(harness, "11:30")
        let before = try #require(await harness.state.discovery)
        #expect(before.functions == [Self.post, Self.read])
        await harness.deliver(.discoveryFailed("Substrate Today could not reach the server."))
        let after = await harness.state
        #expect(after.discovery == before && after.discoveryProblem == "Substrate Today could not reach the server.")
        // Send is still Send on a task made from a chat message.
        let day = TodayPresenter.day(after, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar)
        let reply = try #require(day.task("s-pilot").flatMap(DayEngine(day).reply))
        #expect(reply.send?.title == "Send" && reply.copy == nil)
    }

    @Test func paginatedFunctionSchemasLoadEffectApprovalAndArgumentsAndIgnore403or404() async throws {
        let paged = StubTransport()
        paged.on(
            "GET", "/api/v1/records",
            json: #"""
                {
                  "records": [
                    {
                      "id": "~/t3/start",
                      "kind": "substrate.reamde.dev/core/function",
                      "properties": {
                        "description": "Start a coding session.",
                        "effect": "external",
                        "approval": "required",
                        "source": "def main(): pass",
                        "arguments": [
                          {"name": "project", "type": "enum", "required": true, "values": [{"value": "substrate", "label": "Substrate"}, {"value": "rxtx.dev", "label": "rxtx.dev"}]},
                          {"name": "prompt", "type": "string", "required": true, "description": "Task brief"}
                        ]
                      },
                      "version": 3
                    },
                    {
                      "id": "providers.substrate.reamde.dev/google/createevent",
                      "kind": "substrate.reamde.dev/core/function",
                      "properties": {
                        "description": "Create calendar event",
                        "effect": "irreversible",
                        "approval": "required",
                        "arguments": [
                          {"name": "summary", "type": "string", "required": true},
                          {"name": "meet", "type": "bool"},
                          {"name": "notify", "type": "enum", "values": ["all", "none"]}
                        ]
                      },
                      "version": 1
                    },
                    {
                      "id": "deleted/fn",
                      "kind": "substrate.reamde.dev/core/function",
                      "properties": {"effect": "external"},
                      "version": 2,
                      "deletedAt": "2026-12-01T00:00:00Z"
                    }
                  ]
                }
                """#
        )
        let dPaged = try await discover(paged)
        #expect(dPaged.actionFunctions?.count == 2)
        let t3 = try #require(dPaged.actionFunctions?["~/t3/start"])
        #expect(t3.effect == "external" && t3.approval == "required" && t3.requiresCountdown)
        #expect(t3.arguments.map(\.name) == ["project", "prompt"])
        #expect(t3.arguments[0].enumValues == ["substrate", "rxtx.dev"] && t3.arguments[0].required)
        let gcal = try #require(dPaged.actionFunctions?["providers.substrate.reamde.dev/google/createevent"])
        #expect(gcal.effect == "irreversible" && gcal.requiresCountdown)
        #expect(gcal.arguments.first { $0.name == "meet" }?.type == "bool")
        #expect(gcal.arguments.first { $0.name == "notify" }?.enumValues == ["all", "none"])

        let forbidden = StubTransport()
        forbidden.on("GET", "/api/v1/records", status: 403, json: #"{"error":{"code":"forbidden","message":"Insufficient scope"}}"#)
        let dForbidden = try await discover(forbidden)
        #expect(dForbidden.actionFunctions == [:])
    }
}
