import Foundation
import SubstrateCore
import SubstrateRuntime
import Testing

@testable import SubstrateChatCore

/// A chat with the helper whose last turn ended as `status` says.
private func ended(_ id: String, _ subject: String, _ status: String, _ reason: String? = nil) -> String {
    let reason = reason.map { #","reason":"\#($0)""# } ?? ""
    return
        #"{"id":"\#(id)","kind":"substrate.reamde.dev/llm/thread","version":3,"createdAt":"2026-10-31T10:00:00Z","updatedAt":"2026-10-31T10:00:05Z","properties":{"mode":"chat","status":"\#(status)","subject":"\#(subject)"\#(reason),"agent":{"ref":"substrate.reamde.dev/core/agent/x.example.com/pkg/helper"},"finishedAt":"2026-10-31T10:00:05Z"}}"#
}

private func page(_ threads: String...) -> String {
    #"{"head":10,"generation":"g","records":[\#(threads.joined(separator: ","))]}"#
}

/// The routes of one chat, t1, whose last turn ended as `status` says: the
/// list's row and the thread's own read agree.
private func routes(_ status: String, _ reason: String? = nil) -> [ChatServer.Route] {
    let thread = ended("t1", "Reading list", status, reason)
    return [.init(method: "GET", path: "/llm/thread/t1", answer: .json(200, thread))] + baseRoutes(threads: page(thread), status: status)
}

@Suite("A chat whose last turn didn't finish", .timeLimit(.minutes(10)))
struct UnfinishedTurns {
    @Test func itSaysWhyInWordsAndNothingForOneThatFinished() {
        func card(_ status: String, _ reason: String?) -> FailurePresentation? {
            let thread = ChatThread(
                record: Record(id: "t1", kind: Kinds.thread, properties: ["status": .string(status), "reason": reason.map(JSONValue.string) ?? .null]))
            var context = FailurePresenter.Context()
            context.agent = "Moss"
            return thread.runFailure.map { FailurePresenter.present($0, context) }
        }
        let restart = card("stopped", "stopped: the server shut down during the turn")
        #expect(restart?.sentence == "The server restarted while Moss was working." && restart?.tone == .warn)
        #expect(restart?.button?.title == "Try Again")
        let stopped = card("stopped", "stopped by api")
        #expect(stopped?.sentence == "Moss was stopped before it finished." && stopped?.tone == .quiet && stopped?.button?.title == "Continue")
        #expect(card("overbudget", "max turns reached (8)")?.note == "It used all 8 of its turns.")
        #expect(card("overbudget", "max tool calls reached (32)")?.note == "It used all 32 of its tool calls.")
        #expect(card("overbudget", "deadline exceeded after a last turn")?.note == "It ran out of time.")
        // A reason the app does not know is the server's, under Details.
        let unknown = card("overbudget", "a new cap (3)")
        #expect(unknown?.sentence == "Moss ran out of room before finishing." && unknown?.note == nil)
        #expect(unknown?.details == FailureDetails(title: "Details", label: "The server said", text: "a new cap (3)"))
        #expect(card("overbudget", nil)?.button?.title == "Continue")
        let failed = card("error", "llm: overloaded\nstack…")
        #expect(failed?.sentence == "Moss couldn't finish this reply." && failed?.tone == .bad && failed?.button?.title == "Try Again")
        #expect(card("error", nil)?.details == nil)
        for status in ["ok", "running", ""] {
            #expect(card(status, nil) == nil)
            #expect(unfinishedTone(status: status, reason: nil) == nil)
        }
    }

    @Test func theListMarksItByHowItEnded() async throws {
        let threads = page(
            ended("t1", "Cut by a restart", "stopped", "stopped: the server shut down during the turn"),
            ended("t2", "Stopped by me", "stopped", "stopped by api"), ended("t3", "Out of turns", "overbudget", "max turns reached (8)"),
            ended("t4", "Broke", "error", "llm: overloaded"), ended("t5", "Fine", "ok"))
        let rig = ChatRig(baseRoutes(threads: threads))
        try await rig.signIn()
        let rows = await rig.harness.presentation.list.sections.flatMap(\.rows)
        let marks = Dictionary(uniqueKeysWithValues: rows.map { ($0.title, $0.unfinished) })
        #expect(marks["Cut by a restart"] == ThreadRow.Unfinished(tone: .warn, words: "Didn’t finish"))
        #expect(marks["Stopped by me"] == ThreadRow.Unfinished(tone: .quiet, words: "Stopped"))
        #expect(marks["Out of turns"] == ThreadRow.Unfinished(tone: .warn, words: "Didn’t finish"))
        #expect(marks["Broke"] == ThreadRow.Unfinished(tone: .bad, words: "Failed"))
        #expect(marks["Fine"] == .some(nil))
    }

    @Test func itSaysWhyAndContinuesLeavingTheDraftAlone() async throws {
        let rig = ChatRig(
            routes("stopped", "stopped: the server shut down during the turn")
                + [.init(method: "POST", path: "/continue", answer: .stream(replyStream, holdAfter: 2))])
        try await rig.signIn(agents: 3)
        await rig.harness.send(.show(thread: "t1", scene: "s"))
        let key = try #require(await rig.harness.state.scenes["s"]?.current)
        try await rig.harness.until { _ in await rig.turns(key) == ["Hi", "Hello"] }
        let card = try #require(await rig.card(key))
        #expect(card.sentence == "The server restarted while Helper was working.")
        #expect(card.button == FailureButton(title: "Try Again", action: .resume))

        let revision = await rig.conversation(key)?.composer.draftRevision
        try await rig.send(.draft("half a thought"), to: key)
        try await rig.send(.continueTurn, to: key)
        try await rig.harness.until { _ in rig.server.count("/continue") == 1 }
        // No message of the person's is written, and the half-typed one stays.
        #expect(rig.server.count("/chat") == 0)
        #expect(await rig.turns(key).contains("Continue where you left off.") == false)
        #expect(await rig.live(key)?.draft == "half a thought")
        #expect(await rig.conversation(key)?.composer.draftRevision == revision)
        // The turn it started is running: the card is gone.
        try await rig.harness.until { _ in await rig.card(key) == nil }

        rig.server.route("GET", "/llm/thread/t1", .json(200, threadJSON(version: 4)))
        rig.server.release()
        try await rig.harness.until { _ in await rig.live(key)?.settles == 1 }
        #expect(await rig.card(key) == nil)
        #expect(await rig.live(key)?.draft == "half a thought")
    }

    @Test func itSaysNothingOfATurnThatFinished() async throws {
        let rig = ChatRig(routes("ok"))
        try await rig.signIn()
        await rig.harness.send(.show(thread: "t1", scene: "s"))
        let key = try #require(await rig.harness.state.scenes["s"]?.current)
        try await rig.harness.until { _ in await rig.turns(key) == ["Hi", "Hello"] }
        #expect(await rig.conversation(key)?.failures == ScreenFailures())
    }

    @Test func continueWaitsOnWhatHoldsTheComposer() async throws {
        let rig = ChatRig(routes("stopped", "stopped by api"))
        try await rig.signIn()
        await rig.harness.send(.show(thread: "t1", scene: "s"))
        let key = try #require(await rig.harness.state.scenes["s"]?.current)
        try await rig.harness.until { _ in await rig.turns(key) == ["Hi", "Hello"] }
        await rig.runtime.linkChanged(
            LinkSnapshot(phase: .signedIn, server: origin, repository: repository, tokenID: HeldPush.tokenID, online: false))
        try await rig.harness.until { _ in await rig.card(key)?.button?.blocked == "Offline" }
        #expect(await rig.card(key)?.sentence == "Helper was stopped before it finished.")
        #expect(await rig.card(key)?.button?.enabled(at: Date()) == false)
        try await rig.send(.continueTurn, to: key)
        await rig.harness.settle()
        #expect(rig.server.count("/chat") == 0 && rig.server.count("/continue") == 0)
    }

    /// A chat whose run settled as `status` and `cause` say, and the row its
    /// work goes on from, written at `wrote`. The rig's clock stands at
    /// 09:00 on 3 November.
    /// `wait` is what the provider asked for, `job` when a job of the chat
    /// ended since, `paused` until when that run waits at a spend cap.
    private func goesOn(
        _ status: String, _ cause: String, settled: String, wrote: String, wait: Int = 0, job: String? = nil, paused: String? = nil
    ) -> ChatRig {
        let thread = thread(status, cause, settled: settled, wait: wait, paused: paused)
        let row = #"{"event":"workContinued","reason":"\#(cause)","next":"Do the open steps of the plan.","openSteps":2}"#
        let rows = page(
            [
                messageRow("m1", "user", "Hi", turn: 0), messageRow("m2", "assistant", "Hello", turn: 1),
                messageRow("m3", "system", row, turn: 2, createdAt: wrote),
            ] + (job.map { [messageRow("m4", "system", #"{"event":"toolCompleted","status":"done"}"#, turn: 3, createdAt: $0)] } ?? []))
        return ChatRig(
            [
                .init(method: "GET", path: "/llm/thread/t1", answer: .json(200, thread)),
                .init(method: "GET", path: "/api/v1/records", query: "llm/message", answer: .json(200, rows)),
            ] + baseRoutes(threads: page(thread), status: status))
    }

    /// That chat's thread, as its row says it settled.
    private func thread(_ status: String, _ cause: String, settled: String, wait: Int = 0, paused: String? = nil) -> String {
        let held = paused.map { #","paused":{"limitKind":"agent_cap","retryAt":"\#($0)","reason":"spend cap reached"}"# } ?? ""
        return ended("t1", "Reading list", status)
            .replacingOccurrences(
                of: #""finishedAt":"2026-10-31T10:00:05Z""#,
                with: #""finishedAt":"\#(settled)","cause":"\#(cause)","retryAfter":\#(wait)\#(held)"#)
    }

    /// The chat on screen, and the words of its system turn.
    private func shown(_ rig: ChatRig) async throws -> (key: ChildKey, words: String) {
        try await rig.signIn()
        await rig.harness.send(.show(thread: "t1", scene: "s"))
        let key = try #require(await rig.harness.state.scenes["s"]?.current)
        try await rig.harness.until { _ in await rig.turns(key) == ["Hi", "Hello", ""] }
        guard case let .system(words)? = await rig.conversation(key)?.turns.last?.body else { return (key, "") }
        return (key, words)
    }

    /// The chat on screen, once its rows are.
    private func opened(_ rig: ChatRig) async throws -> ChildKey {
        try await rig.signIn()
        await rig.harness.send(.show(thread: "t1", scene: "s"))
        let key = try #require(await rig.harness.state.scenes["s"]?.current)
        try await rig.harness.until { _ in await rig.turns(key).starts(with: ["Hi", "Hello", ""]) }
        return key
    }

    @Test func workThatGoesOnByItselfOffersNothingToPress() async throws {
        let limit = goesOn("overbudget", "turn_limit", settled: "2026-11-03T08:59:00Z", wrote: "2026-11-03T08:59:00.000001Z")
        let reached = try await shown(limit)
        #expect(reached.words == "This run reached its limit. Helper goes on by itself with 2 steps left.")
        #expect(await limit.card(reached.key) == nil)
        // A run that has not started by then may never: the chat offers to go
        // on, whatever ended the last one.
        try await limit.harness.until(advancing: 60) { _ in await limit.card(reached.key) != nil }
        #expect(await limit.card(reached.key)?.button?.action == .resume)
        let restart = goesOn("stopped", "shutdown", settled: "2026-11-03T08:59:00Z", wrote: "2026-11-03T08:59:00.000001Z")
        let (key, words) = try await shown(restart)
        #expect(words == "The server restarted during this run. Helper goes on by itself with 2 steps left.")
        #expect(await restart.card(key) == nil)
        try await restart.harness.until(advancing: 60) { _ in await restart.card(key) != nil }
        #expect(await restart.card(key)?.button?.action == .resume)
    }

    @Test func theNextRunIsAwaitedWhileItIsDue() async throws {
        let wrote = "2026-11-03T08:50:00.000001Z"
        // Nine minutes past a limit: whoever opens the chat can go on.
        let late = goesOn("overbudget", "turn_limit", settled: "2026-11-03T08:50:00Z", wrote: wrote)
        #expect(await late.card(try await opened(late))?.button?.action == .resume)
        // A provider that asked for ten minutes moves when the run is due.
        let waits = goesOn("error", "provider_rate_limited", settled: "2026-11-03T08:50:00Z", wrote: wrote, wait: 600)
        #expect(await waits.card(try await opened(waits)) == nil)
        // A job that ended since does not take the run's place.
        let job = goesOn(
            "overbudget", "turn_limit", settled: "2026-11-03T08:59:00Z", wrote: "2026-11-03T08:59:00.000001Z", job: "2026-11-03T08:59:10Z")
        #expect(await job.card(try await opened(job)) == nil)
        // Stopped between the two runs: there is something to press.
        for settled in ["2026-11-03T08:59:05Z", "2026-11-03T08:59:00Z"] {
            let stopped = goesOn("stopped", "requested", settled: settled, wrote: "2026-11-03T08:59:00.000001Z")
            #expect(await stopped.card(try await opened(stopped))?.button == FailureButton(title: "Continue", action: .resume))
        }
    }

    @Test func aRunWhoseWorkGoesOnIsFollowedToItsNextRun() async throws {
        let over =
            #"{"kind":"done","result":{"reply":"","thread":"t1","status":"overbudget","cause":"turn_limit","reason":"max turns reached (16)","continues":true}}"#
        let rig = ChatRig(
            baseRoutes() + [
                .init(method: "POST", path: "/chat", answer: .stream([replyStream[0], replyStream[1], over])),
                .init(method: "GET", path: "/events", answer: .stream([replyStream[0], #"{"kind":"delta","text":"the rest","turn":3}"#], holdAfter: 2)),
            ])
        try await rig.signIn(agents: 5)
        let key = try await rig.newChat()
        rig.server.route("GET", "/llm/thread/t1", .json(200, threadJSON(version: 4, status: "running")))
        try await rig.send(.draft("Hi"), to: key)
        try await rig.send(.send, to: key)
        try await rig.harness.until { _ in await rig.turns(key).last == "the rest" }
        #expect(rig.server.count("/events") == 1)
        #expect(await rig.live(key)?.phase == .streaming)
        #expect(await rig.live(key)?.turnFailure == nil)
        #expect(await rig.card(key) == nil)
    }

    @Test func workThatGoesOnByItselfCanBeStoppedBetweenTwoRuns() async throws {
        let rig = goesOn("overbudget", "turn_limit", settled: "2026-11-03T08:59:00Z", wrote: "2026-11-03T08:59:00.000001Z")
        rig.server.route("POST", "/stop", .json(200, "{}"))
        rig.server.hold("/stop")
        let key = try await opened(rig)
        var screen = try #require(await rig.conversation(key))
        #expect(screen.stops && !screen.streaming && !screen.stopping && screen.composer.canSend)
        #expect(await rig.harness.presentation.stoppable == [key])

        try await rig.send(.stop, to: key)
        try await rig.harness.until { _ in await rig.conversation(key)?.stopping == true }
        #expect(await rig.conversation(key)?.composer.status == ComposerStatus(kind: .stopping, words: "Stopping…"))
        try await rig.harness.until { _ in rig.server.count("/stop") == 1 }

        // Nothing streams to say it: the thread says that it was stopped.
        rig.server.route("GET", "/llm/thread/t1", .json(200, thread("stopped", "requested", settled: "2026-11-03T08:59:30Z")))
        rig.server.letGo("/stop")
        try await rig.harness.until { _ in await rig.card(key) != nil }
        #expect(await rig.card(key)?.sentence == "Helper was stopped before it finished.")
        #expect(await rig.card(key)?.button == FailureButton(title: "Continue", action: .resume))
        screen = try #require(await rig.conversation(key))
        #expect(!screen.stops && !screen.stopping && screen.composer.status == nil)
        #expect(await rig.harness.presentation.stoppable.isEmpty)
        #expect(rig.server.count("/stop") == 1)
    }

    @Test func aStopThatFailsBetweenTwoRunsSaysThatTheWorkGoesOn() async throws {
        let rig = goesOn("overbudget", "turn_limit", settled: "2026-11-03T08:59:00Z", wrote: "2026-11-03T08:59:00.000001Z")
        rig.server.route("POST", "/stop", .json(500, #"{"error":{"code":"internal","message":"the stop could not be written"}}"#))
        let key = try await opened(rig)
        try await rig.send(.stop, to: key)
        try await rig.harness.until { _ in await rig.strip(key) != nil }
        #expect(await rig.strip(key)?.sentence == "Couldn't stop Helper. It still goes on by itself.")
        #expect(await rig.strip(key)?.button == FailureButton(title: "Try Again", action: .stop))
        let screen = try #require(await rig.conversation(key))
        #expect(screen.stops && !screen.stopping)
        // The run had ended, and none was to come: the chat is read again.
        rig.server.route("POST", "/stop", .json(409, #"{"error":{"code":"conflict","message":"no turn is running"}}"#))
        rig.server.route("GET", "/llm/thread/t1", .json(200, thread("ok", "", settled: "2026-11-03T08:59:30Z")))
        try await rig.send(.stop, to: key)
        try await rig.harness.until { _ in await rig.conversation(key)?.stops == false }
        #expect(await rig.strip(key) == nil)
        #expect(await rig.card(key) == nil)
        #expect(rig.server.count("/stop") == 2)
    }

    @Test func aChatWhoseNextRunWaitsAtASpendCapSaysSoAndCanBeStopped() async throws {
        for (status, cause) in [("overbudget", "turn_limit"), ("stopped", "shutdown"), ("ok", "")] {
            let rig = goesOn(
                status, cause, settled: "2026-11-03T08:59:00Z", wrote: "2026-11-03T08:59:00.000001Z", paused: "2026-11-03T09:20:00Z")
            let key = try await opened(rig)
            @Sendable func note() async -> String? { await rig.card(key)?.note?.replacingOccurrences(of: "\u{202F}", with: " ") }
            let waits =
                "Helper has reached its daily spend cap. Helper goes on by itself around 9:20 AM, or a few minutes after you raise the cap."
            #expect(await rig.card(key)?.sentence == "This chat is paused.", "\(status)")
            #expect(await note() == waits, "\(status)")
            #expect(await rig.card(key)?.button?.title == "Change the Cap", "\(status)")
            #expect(await rig.card(key)?.resume == nil, "\(status)")
            let screen = try #require(await rig.conversation(key))
            #expect(screen.stops && !screen.streaming && screen.composer.canSend, "\(status)")
            #expect(await rig.harness.presentation.stoppable == [key], "\(status)")
            let rows = await rig.harness.presentation.list.sections.flatMap(\.rows)
            #expect(rows.map(\.unfinished) == [ThreadRow.Unfinished(tone: .warn, words: "Paused")], "\(status)")

            // It is not given up after the minutes that a run gets which is
            // due, and its words follow the time.
            try await rig.harness.until(advancing: 60) { _ in await note() != waits }
            #expect(rig.clock.now >= Timestamp.parse("2026-11-03T09:20:00Z")!, "\(status)")
            #expect(await rig.card(key)?.sentence == "This chat is paused.", "\(status)")
            #expect(await note() == "Helper goes on by itself within a few minutes.", "\(status)")
            #expect(await rig.card(key)?.button == nil, "\(status)")
        }
    }

    @Test func aPausedChatIsNotTriedAgainWhenItsProvidersWaitIsOver() {
        func facts(paused: Bool) -> ThreadFacts {
            var properties: [String: JSONValue] = [
                "status": .string("error"), "cause": .string("provider_rate_limited"), "retryAfter": .number(JSONNumber(60)),
                "finishedAt": .string("2026-11-03T08:59:00Z"),
            ]
            if paused { properties["paused"] = .object(["limitKind": .string("repository_cap")]) }
            return ThreadFacts(ChatThread(record: Record(id: "t1", kind: Kinds.thread, properties: properties)))
        }
        #expect(facts(paused: false).retryAt == Timestamp.parse("2026-11-03T09:00:00Z"))
        #expect(facts(paused: true).retryAt == nil)
    }

    /// The next run can start while the stop is on its way: an attach would
    /// take the request back, so the answer is waited for and the thread read
    /// after it.
    @Test func aStopIsAnsweredBeforeTheNextRunIsFollowed() throws {
        let running = ThreadFacts(version: 5, status: "running", agent: "x.example.com/pkg/helper")
        let conversation = Conversation(
            key: ChildKey("c"), seed: .init(thread: "t1", agent: nil, draft: "", listen: false), facts: running, online: true, keyless: nil,
            newestTurn: 2, visible: true, pollNudge: 0, resumeNudge: 0, continues: true, agents: 19, sendsIDs: true)
        let record = try JSONDecoder().decode(Record.self, from: Data(threadJSON(version: 5, status: "running").utf8))
        for phase in [ConversationState.Phase.idle, .handingOver] {
            var state = conversation.initialState
            state.phase = phase
            state = try conversation.apply(.init(.stopAsked), to: state)
            #expect(state.stopping && state.asks == [.stop(thread: "t1")], "\(phase)")
            state = try conversation.apply(.init(phase == .idle ? .threadMoved(running) : .handedOver(thread: record, rows: [])), to: state)
            #expect(state.stopping && state.phase == .idle && state.asks.isEmpty, "\(phase)")
            state = try conversation.apply(.init(.stopped), to: state)
            #expect(state.phase == .handingOver && !state.stopping && state.asks == [.handover(thread: "t1")], "\(phase)")
            state = try conversation.apply(.init(.handedOver(thread: record, rows: [])), to: state)
            #expect(state.phase == .streaming, "\(phase)")
        }
    }

    @Test func aFailureIsSaidOnceInOnePlace() async throws {
        let rig = ChatRig(routes("error", "llm: overloaded"))
        try await rig.signIn()
        await rig.harness.send(.show(thread: "t1", scene: "s"))
        let key = try #require(await rig.harness.state.scenes["s"]?.current)
        try await rig.harness.until { _ in await rig.turns(key) == ["Hi", "Hello"] }
        let screen = try #require(await rig.conversation(key))
        #expect(screen.failures.turns.count == 1 && screen.failures.strip == nil)
        #expect(screen.failures.turns[screen.turns.last?.id ?? ""]?.sentence == "Helper couldn't finish this reply.")
        #expect(screen.status.isEmpty)
    }
}
