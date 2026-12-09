import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateTesting
import Testing

@testable import TodayCore

#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

@Suite
struct ProvenanceTests {
    @Test func discoveryProbesOptionalMemoryRelationsSafely() async throws {
        // Unmatched GET routes in StubTransport answer 404 (kind absent): discovery succeeds without linking `memory/relation`.
        let absent = StubTransport()
        let clientAbsent = SubstrateClient(server: try #require(TodayFixtures.server), token: "test", transport: absent)
        let dAbsent = try await TodayReads.discover(clientAbsent, now: TodayFixtures.at("09:00"))
        #expect(dAbsent.memoryRelations == false)
        #expect(!dAbsent.linked.contains(TodayKinds.memoryRelation))

        // When `mneme.rxtx.dev/memory/relation` is declared, discovery records `memoryRelations = true`
        // without adding the high-volume knowledge-graph kind to `linked`.
        let present = StubTransport()
        let encodedID = "mneme.rxtx.dev%2Fmemory%2Frelation"
        present.on(
            "GET", "/api/v1/substrate.reamde.dev/core/kind/\(encodedID)",
            json: #"{"id":"mneme.rxtx.dev/memory/relation","kind":"substrate.reamde.dev/core/kind","properties":{},"version":1}"#)
        let clientPresent = SubstrateClient(server: try #require(TodayFixtures.server), token: "test", transport: present)
        let dPresent = try await TodayReads.discover(clientPresent, now: TodayFixtures.at("09:00"))
        #expect(dPresent.memoryRelations == true)
        #expect(!dPresent.linked.contains(TodayKinds.memoryRelation))
    }

    @Test func dayFiltersInactiveRelationsAndTaskCardPopulatesProvenanceChips() {
        var day = Day(now: TodayFixtures.at("10:00"), calendar: TodayFixtures.calendar)
        let listPath = "\(TodayKinds.list)/l-sec"
        let originPath = "providers.substrate.reamde.dev/slack/conversation/c-sec"
        let taskPath = "\(TodayKinds.task)/t-audit"

        day.take([
            Record(id: "l-sec", kind: TodayKinds.list, properties: ["name": "Security", "status": "active"], version: 1),
            Record(
                id: "t-audit", kind: TodayKinds.task,
                properties: [
                    "name": "Review IAM roles",
                    "status": "open",
                    "list": .object(["ref": .string(listPath)]),
                    "origin": .object(["ref": .string(originPath)]),
                ],
                version: 1),
            Record(
                id: "rel-active-high", kind: TodayKinds.memoryRelation,
                properties: [
                    "subject": .object(["ref": .string(taskPath)]),
                    "predicate": "belongsto",
                    "object": .object(["ref": .string(listPath)]),
                    "confidence": 95,
                    "rationale": "Owner moved task into Security.",
                    "sources": .array([.object(["ref": .string(taskPath)])]),
                    "status": "active",
                    "source": "editfeedback",
                ],
                version: 1),
            Record(
                id: "rel-active-origin", kind: TodayKinds.memoryRelation,
                properties: [
                    "subject": .object(["ref": .string(originPath)]),
                    "predicate": "belongsto",
                    "object": .object(["ref": .string(listPath)]),
                    "confidence": 80,
                    "rationale": "Slack channel sec-ops is mapped to Security.",
                    "sources": .array([.object(["ref": .string(originPath)])]),
                    "status": "active",
                    "source": "reflection",
                ],
                version: 1),
            Record(
                id: "rel-rejected", kind: TodayKinds.memoryRelation,
                properties: [
                    "subject": .object(["ref": .string(taskPath)]),
                    "predicate": "belongsto",
                    "object": .object(["ref": .string(listPath)]),
                    "confidence": 99,
                    "rationale": "Rejected belief should not render.",
                    "sources": .array([.object(["ref": .string(taskPath)])]),
                    "status": "rejected",
                    "source": "reflection",
                ],
                version: 1),
        ])

        #expect(day.relations.count == 2)
        #expect(day.relations.map(\.id) == ["rel-active-high", "rel-active-origin"])

        let engine = DayEngine(day)
        let card = engine.taskCard(day.tasks[0])
        #expect(card.provenance.count == 2)
        #expect(card.provenance[0].label == "Belongs to Security")
        #expect(card.provenance[0].sourceLabel == "Your edit (95%)")
        #expect(card.provenance[1].sourceLabel == "Reflection (80%)")
        #expect(card.provenance.allSatisfy { !$0.label.contains("·") && !$0.sourceLabel.contains("·") })
    }
}
