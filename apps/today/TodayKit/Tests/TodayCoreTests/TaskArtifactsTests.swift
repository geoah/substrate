import Foundation
import SubstrateCore
import SubstrateLocal
import Testing

@testable import TodayCore

@Suite("Task artifacts and composable actions")
struct TaskArtifactsTests {
    private static let slackOrigin = "providers.substrate.reamde.dev/slack/message/m-rollout"
    private static let prArtifact = "providers.substrate.reamde.dev/github/pullrequest/pr-42"
    private static let docArtifact = "providers.substrate.reamde.dev/google/drivefile/doc-99"

    private func makeTaskRecord(
        id: String = "t-art-1",
        name: String = "Review rollout PR",
        status: String = "open",
        origin: String? = slackOrigin,
        url: String? = nil,
        artifacts: [String] = [],
        details: String? = nil
    ) -> Record {
        var props: [String: JSONValue] = [
            "name": .string(name),
            "status": .string(status),
        ]
        if let origin { props["origin"] = .object(["ref": .string(origin)]) }
        if let url { props["url"] = .string(url) }
        if !artifacts.isEmpty {
            props["artifacts"] = .array(artifacts.map { .object(["ref": .string($0)]) })
        }
        if let details { props["description"] = .string(details) }
        return Record(id: id, kind: TodayKinds.task, properties: props, version: 1)
    }

    @Test func taskItemDecodesURLAndArtifacts() throws {
        let withArtifacts = makeTaskRecord(
            url: "https://github.com/acme/widgets/pull/42",
            artifacts: [Self.prArtifact, Self.docArtifact]
        )
        let item = try #require(TaskItem(withArtifacts))
        #expect(item.url == "https://github.com/acme/widgets/pull/42")
        #expect(item.artifacts == [Self.prArtifact, Self.docArtifact])

        let plain = try #require(TaskItem(makeTaskRecord(id: "t-plain", origin: nil)))
        #expect(plain.url == nil && plain.artifacts.isEmpty)
    }

    @Test func missingSourcesCollectsArtifactsForOpenAndProposedTasksOnly() {
        let state = TodayFixtures.state(at: "11:30") { st in
            let openRec = makeTaskRecord(id: "t-open-art", status: "open", artifacts: [Self.prArtifact])
            let propRec = makeTaskRecord(id: "t-prop-art", status: "proposed", artifacts: [Self.docArtifact])
            let doneRec = makeTaskRecord(
                id: "t-done-art", status: "done",
                artifacts: ["providers.substrate.reamde.dev/linear/issue/lin-1"]
            )
            st.linked.records[RecordFold.key(openRec.kind, openRec.id)] = openRec
            st.linked.records[RecordFold.key(propRec.kind, propRec.id)] = propRec
            st.linked.records[RecordFold.key(doneRec.kind, doneRec.id)] = doneRec
        }
        let missing = Set(TodayApp.missingSources(state))
        #expect(missing.contains(Self.prArtifact))
        #expect(missing.contains(Self.docArtifact))
        #expect(!missing.contains("providers.substrate.reamde.dev/linear/issue/lin-1"))
    }

    @Test func placeOfTaskFallsBackToHydratedArtifactAndTaskURL() throws {
        let state = TodayFixtures.state(at: "11:30") { st in
            let withHydratedArtifact = makeTaskRecord(
                id: "t-art-place",
                origin: nil,
                url: "https://example.com/fallback",
                artifacts: [Self.prArtifact]
            )
            let withURLOnly = makeTaskRecord(
                id: "t-url-place",
                origin: nil,
                url: "https://docs.google.com/document/d/doc-99/edit",
                artifacts: []
            )
            st.linked.records[RecordFold.key(withHydratedArtifact.kind, withHydratedArtifact.id)] = withHydratedArtifact
            st.linked.records[RecordFold.key(withURLOnly.kind, withURLOnly.id)] = withURLOnly
            st.sources[Self.prArtifact] = SourcePage(
                name: "GitHub",
                url: "https://github.com/acme/widgets/pull/42"
            )
        }
        let engine = DayEngine(
            TodayPresenter.day(state, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar)
        )
        let artTask = try #require(engine.day.task("t-art-place"))
        let artPlace = try #require(engine.place(of: artTask))
        #expect(artPlace.name == "GitHub" && artPlace.url == "https://github.com/acme/widgets/pull/42")

        let urlTask = try #require(engine.day.task("t-url-place"))
        let urlPlace = try #require(engine.place(of: urlTask))
        #expect(urlPlace.name == "Google Docs" && urlPlace.url == "https://docs.google.com/document/d/doc-99/edit")
    }

    @Test func composableActionsSlackOriginWithGitHubPRAndGoogleDoc() throws {
        let state = TodayFixtures.state(at: "11:30") { st in
            let prTask = makeTaskRecord(
                id: "t-slack-pr",
                name: "Review rollout fix",
                origin: Self.slackOrigin,
                url: "https://github.com/acme/widgets/pull/42",
                artifacts: [Self.prArtifact]
            )
            let docTask = makeTaskRecord(
                id: "t-slack-doc",
                name: "Read Q4 plan",
                origin: Self.slackOrigin,
                artifacts: [Self.docArtifact]
            )
            st.linked.records[RecordFold.key(prTask.kind, prTask.id)] = prTask
            st.linked.records[RecordFold.key(docTask.kind, docTask.id)] = docTask
            st.sources[Self.slackOrigin] = SourcePage(
                name: "Slack",
                url: "https://acme.slack.com/archives/C1/p1",
                group: "#eng"
            )
            st.sources[Self.prArtifact] = SourcePage(
                name: "GitHub",
                url: "https://github.com/acme/widgets/pull/42"
            )
            st.sources[Self.docArtifact] = SourcePage(
                name: "Google Docs",
                url: "https://docs.google.com/document/d/doc-99/edit"
            )
        }
        let engine = DayEngine(
            TodayPresenter.day(state, now: TodayFixtures.at("11:30"), calendar: TodayFixtures.calendar)
        )

        // 1. Slack origin + GitHub PR artifact composes BOTH Slack reply and Architect PR review actions.
        let prTask = try #require(engine.day.task("t-slack-pr"))
        let prEnriched = engine.taskEnrichment(prTask)
        let prActionIDs = Set(prEnriched.actions.map(\.id))
        #expect(prActionIDs.contains("draft-reply"))
        #expect(prActionIDs.contains("summarize-context"))
        #expect(prActionIDs.contains("review-pr"))
        #expect(prActionIDs.contains("check-ci"))
        #expect(prEnriched.related.contains { $0.kind == .githubPR && $0.url == "https://github.com/acme/widgets/pull/42" })
        let reviewAction = try #require(prEnriched.actions.first { $0.id == "review-pr" })
        guard case let .command(.runAgent(_, _, _, _, _, _, ctx)) = reviewAction.kind else {
            Issue.record("expected runAgent command")
            return
        }
        #expect(ctx.contains(prTask.path) && ctx.contains(Self.slackOrigin) && ctx.contains(Self.prArtifact))

        // 2. Slack origin + Google Doc artifact composes BOTH Slack reply and Summarize doc actions.
        let docTask = try #require(engine.day.task("t-slack-doc"))
        let docEnriched = engine.taskEnrichment(docTask)
        let docActionIDs = Set(docEnriched.actions.map(\.id))
        #expect(docActionIDs.contains("draft-reply"))
        #expect(docActionIDs.contains("summarize-doc"))
        #expect(docEnriched.related.contains { $0.kind == .googleDoc && $0.url == "https://docs.google.com/document/d/doc-99/edit" })
    }
}
