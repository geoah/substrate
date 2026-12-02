import Foundation
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime

/// The invented day with where each thing starts (proposal 111) laid over
/// it: tasks made from chat messages, with what their check found; one the
/// owner said they are waiting on someone for, one whose person has been
/// quiet since, and one where the check only suggests someone; agent
/// sessions that run, wait, ended and were put away; a brief; and what was
/// sent in the owner's name. Every person and word is made up, as in the
/// day itself.
public extension TodayFixtures {
    /// A message id of the invented workspace, a little after an instant.
    public static func slackTS(_ clock: String, day offset: Int = 0, _ serial: Int = 100) -> String {
        "\(Int(at(clock, day: offset).timeIntervalSince1970)).\(String(format: "%06d", serial))"
    }

    /// Where a reply to each of the day's chat-made tasks goes.
    static var places: [String: ReplyPlace] {
        let slack = ReplyPlaces.providers[0]
        return [
            // A direct message, outside a thread: answered in the conversation.
            said("m-s-pilot"): ReplyPlace(provider: slack, conversation: "D0LENA", ts: slackTS("18:55", day: -1), kind: .direct),
            // A reply in a thread of a channel: answered in that thread.
            said("m-s-checklist"): ReplyPlace(
                provider: slack, conversation: "C0LAUNCH", ts: slackTS("16:40", day: -1), thread: slackTS("16:02", day: -1), kind: .channel,
                name: "#launch"),
            said("m-s-capacity"): ReplyPlace(provider: slack, conversation: "D0LENA", ts: slackTS("09:48", day: -1), kind: .direct),
            said("m-s-latency"): ReplyPlace(
                provider: slack, conversation: "C0LAUNCH", ts: slackTS("13:05", day: -1), thread: slackTS("13:05", day: -1), kind: .channel,
                name: "#launch"),
            said("m-s-thanks"): ReplyPlace(provider: slack, conversation: "D0LENA", ts: slackTS("11:31"), kind: .direct),
        ]
    }

    /// The records proposal 111 adds to the invented day, as they stand
    /// late in it: `starts` lays them over a moment of the day.
    public static var startRecords: [Record] {
        func open(_ id: String, _ name: String, list: String? = nil, origin: String? = nil, said: Date? = nil, quote: String? = nil) -> Record {
            var extra: [String: JSONValue] = [:]
            if let origin { extra["origin"] = .string(origin) }
            if let said { extra["originAt"] = .string(stamp(said)) }
            return task(id, name, list: list, created: said ?? at("09:00", day: -3), quote: quote, extra: extra)
        }
        // Each is the check of an open task: it writes no `answer`, and says what the task was when it read it.
        func checked(_ task: String, _ reason: String, _ more: [String: JSONValue]) -> Record {
            advice(task, "task", reason, check: ["verdict": "show"].merging(more) { _, new in new }, open: true)
        }
        // The owner's own word that they are waiting on someone for a task: a correction, said at an instant.
        func waiting(_ id: String, _ task: String, on name: String, at said: Date) -> Record {
            Record(
                id: id, kind: TodayKinds.correction,
                properties: ["subject": ["ref": .string("\(taskKind)/\(task)")], "text": .string(name), "reason": .string(Correction.waiting)],
                version: 1, createdAt: stamp(said))
        }
        func session(_ id: String, _ name: String, _ state: String, _ more: [String: JSONValue]) -> Record {
            let properties: [String: JSONValue] = ["name": .string(name), "tool": "Claude Code", "host": "studio", "state": .string(state)]
            return Record(id: id, kind: TodayKinds.session, properties: properties.merging(more) { _, new in new }, version: 1)
        }
        return [
            open(
                "s-pilot", "Tell Lena which build goes to the pilot", list: "lantern", origin: said("m-s-pilot"), said: at("18:55", day: -1),
                // The one sentence the task was made with: who asked, when, and her words.
                quote: "Lena asked you directly on Wednesday 18 November at 18:55: \u{201C}Which build should we give the pilot group on Monday?\u{201D}"),
            checked(
                "s-pilot", "Lena is waiting for your answer.",
                [
                    "step": "answer", "question": "Which build goes to the pilot: 4.2, or the nightly?",
                    "quote": "Which build should we give the pilot group on Monday?", "quoteFrom": .string(said("m-s-pilot")),
                    "asker": "Lena Fischer", "askedAt": ts("18:55", day: -1),
                    "facts": [
                        [
                            "record": .string(said("m-s-pilot-soak")),
                            "quote": "4.2 passed the soak test on Tuesday. The nightly has not been through it.",
                        ]
                    ],
                ]),
            open("s-checklist", "Confirm who owns the launch checklist", list: "lantern", origin: said("m-s-checklist"), said: at("16:40", day: -1)),
            checked("s-checklist", "Ines asked in the thread.", ["asker": "Ines Duarte", "askedAt": ts("16:40", day: -1)]),
            // Waiting on someone, by the owner's own word: the check read that the owner asked Andrei, and the
            // owner said so at 10:14 the day before.
            open("s-capacity", "Get the capacity numbers to Lena", list: "lantern", origin: said("m-s-capacity"), said: at("09:48", day: -1)),
            checked(
                "s-capacity", "You asked Andrei for them.",
                [
                    "asker": "Lena Fischer", "askedAt": ts("09:48", day: -1), "holder": "person", "holderName": "Andrei Popa", "holderWhy": "asked",
                    "holderSince": ts("10:12", day: -1), "holderQuote": "Andrei, can you send me the capacity numbers for the pilot by Thursday?",
                    "holderFrom": .string(said("m-s-capacity-ask")), "quietSince": ts("10:12", day: -1),
                ]),
            waiting("c-s-capacity", "s-capacity", on: "Andrei Popa", at: at("10:14", day: -1)),
            // Quiet for three days since the owner said so: back in Next by rule 8.
            open("s-contract", "Agree the contract wording with Ines", list: "admin", origin: mail("m-s-contract"), said: at("09:10", day: -5)),
            checked(
                "s-contract", "You asked Ines for her wording.",
                [
                    "holder": "person", "holderName": "Ines Duarte", "holderWhy": "asked", "holderSince": ts("09:30", day: -4),
                    "holderQuote": "Ines, could you send your wording for clause four?", "holderFrom": .string(mail("m-s-contract-ask")),
                    "quietSince": ts("09:30", day: -4),
                ]),
            waiting("c-s-contract", "s-contract", on: "Ines Duarte", at: at("09:32", day: -4)),
            // Only a suggestion: Dana wrote that she is on it, and the owner has said nothing. It stays in Next,
            // where Lena is waiting, and "Waiting on…" offers Dana first.
            open(
                "s-latency", "Send Lena the latency numbers", list: "lantern", origin: said("m-s-latency"), said: at("13:05", day: -1),
                // It says more than the ask does: where the numbers were last time.
                quote: "Lena asked in the launch channel for the p95 latency of the last two builds. "
                    + "Dana pulled the same numbers for the October review, and the dashboard that held them was retired since."),
            checked(
                "s-latency", "Lena is waiting, and Dana wrote that she is pulling them.",
                [
                    "asker": "Lena Fischer", "askedAt": ts("13:05", day: -1), "waiting": "Lena Fischer, since Wednesday 18 November",
                    "quote": "Can someone send me the p95 latency of the last two builds before Friday?", "quoteFrom": .string(said("m-s-latency")),
                    "holder": "person", "holderName": "Dana Whitfield", "holderWhy": "taken", "holderSince": ts("14:20", day: -1),
                    "holderQuote": "I am pulling the latency numbers now. You will have them Thursday.",
                    "holderFrom": .string(said("m-s-latency-dana")), "quietSince": ts("14:20", day: -1),
                ]),
            // Something to look up first: the check judged so, and the brief is composed from the records.
            open("s-export", "Find out why the export job slowed down", list: "extapi", origin: issue("m-s-export"), said: at("15:20", day: -1)),
            checked(
                "s-export", "It needs the job's runs read before anyone can answer.",
                [
                    "step": "check", "asker": "Priya Nair", "askedAt": ts("15:20", day: -1),
                    "quote": "The nightly export took 41 minutes on Tuesday, up from 12. Can someone find out why?",
                    "quoteFrom": .string(issue("m-s-export")),
                ]),
            // A session has it: its description names the pull request the session works on.
            open(
                "s-upload", "Fix the flaky upload test", list: "extapi",
                quote: "The fix is in https://github.com/example/app/pull/212 and still retries twice."),
            // Made from a mail: an answer the app cannot send, so its words are copied.
            open("s-auditor", "Answer the auditor about the access review", list: "security", origin: mail("m-s-auditor"), said: at("08:05")),
            checked("s-auditor", "The auditor asked you directly.", ["step": "answer", "asker": "Maya Keller", "askedAt": ts("08:05")]),
            // Answered from here at 11:43: done, with its receipt.
            task(
                "s-thanks", "Tell Lena whether Friday works", list: "lantern", status: "done", created: at("11:31"),
                extra: ["origin": .string(said("m-s-thanks")), "originAt": ts("11:31"), "completedAt": ts("11:43")]),
            Record(
                id: "r-thanks", kind: TodayKinds.receipt,
                properties: [
                    "task": .string("\(taskKind)/s-thanks"), "act": "reply", "to": "To Lena, direct message",
                    "text": "Friday works. I will send the agenda tomorrow.",
                    "target": ["provider": .string(ReplyPlaces.providers[0]), "channel": "D0LENA"], "state": "sent", "approved": "send",
                    "result": ["ts": .string(slackTS("11:43", 200))], "url": "https://example.slack.com/archives/D0LENA/p1795175000000200",
                    "at": ts("11:43"),
                ], version: 2),
            session(
                "studio-a1", "Fix the flaky upload test", "running",
                [
                    "project": "app", "startedAt": ts("11:20"), "at": ts("11:28"), "url": "https://agents.example.com/s/a1",
                    "lastLine": "Removing the second retry and running the upload suite again.",
                    "links": ["https://github.com/example/app/pull/212/files"],
                ]),
            session(
                "studio-b2", "Draft the migration plan", "waiting",
                [
                    "project": "app", "startedAt": ts("11:40", day: -2), "at": ts("12:29", day: -2), "url": "https://agents.example.com/s/b2",
                    "question": "Should the old table be kept for one release, or dropped in the same change?",
                ]),
            session(
                "studio-c3", "Audit the export job's permissions", "finished",
                [
                    "startedAt": ts("21:15", day: -2), "at": ts("23:08", day: -2), "visitedAt": ts("21:20", day: -2),
                    "url": "https://agents.example.com/s/c3", "lastLine": "Three roles hold write access they do not use.",
                ]),
            // Finished and looked at since: it brings nothing back.
            session("studio-d4", "Rename the staging buckets", "finished", ["at": ts("17:02", day: -1), "visitedAt": ts("17:30", day: -1)]),
            // Put away at its host while it still asked something: it is shown nowhere.
            session(
                "studio-z9", "Compare the two queue libraries", "waiting",
                [
                    "startedAt": ts("10:02", day: -1), "at": ts("10:40", day: -1), "settledAt": ts("11:05", day: -1),
                    "url": "https://agents.example.com/s/z9", "question": "Shall I benchmark both, or only the one you use now?",
                ]),
        ]
    }

    /// The invented day with proposal 111's records, on a repository that
    /// holds everything they need: the provider's two functions, receipts,
    /// and corrections that take "Waiting on…" and "Give it to me".
    public static func starts(_ state: inout TodayApp.State) {
        for record in startRecords { state.linked.records[RecordFold.key(record.kind, record.id)] = record }
        // Before 11:43 the reply to Lena about Friday has not been sent: its task is open and there is no receipt.
        if (state.notes?.lastLook ?? at("11:30")) < at("11:43") {
            state.linked.records[RecordFold.key(TodayKinds.receipt, "r-thanks")] = nil
            let key = RecordFold.key(taskKind, "s-thanks")
            state.linked.records[key]?.properties["status"] = "open"
            state.linked.records[key]?.properties["completedAt"] = nil
        }
        state.contacts[person("lena")] = contact("lena", "Lena Fischer")
        var discovery = state.discovery ?? discovery
        discovery.functions = ReplyPlaces.functions
        discovery.correctionWithMe = true
        discovery.correctionWaiting = true
        state.discovery = discovery
        state.starts.places = places
        state.starts.keptRead = true
        state.sources.merge(
            [
                said("m-s-pilot"): SourcePage(name: "Slack", url: "https://example.slack.com/archives/D0LENA/p1795114500000100", group: "Direct message"),
                said("m-s-pilot-soak"): SourcePage(name: "Slack", url: "https://example.slack.com/archives/C0LAUNCH/p1795020000000100", group: "#launch"),
                said("m-s-checklist"): SourcePage(
                    name: "Slack", url: "https://example.slack.com/archives/C0LAUNCH/p1795106400000100?thread_ts=1795104120.000100", group: "#launch"),
                said("m-s-capacity"): SourcePage(name: "Slack", url: "https://example.slack.com/archives/D0LENA/p1795081680000100", group: "Direct message"),
                said("m-s-capacity-ask"): SourcePage(
                    name: "Slack", url: "https://example.slack.com/archives/D0ANDREI/p1795083120000100", group: "Direct message"),
                said("m-s-latency"): SourcePage(
                    name: "Slack", url: "https://example.slack.com/archives/C0LAUNCH/p1795093500000100?thread_ts=1795093500.000100", group: "#launch"),
                said("m-s-latency-dana"): SourcePage(
                    name: "Slack", url: "https://example.slack.com/archives/C0LAUNCH/p1795098000000100?thread_ts=1795093500.000100", group: "#launch"),
                mail("m-s-contract"): SourcePage(name: "Gmail", url: "https://mail.google.com/mail/u/owner@example.com/#all/18c2f0a1b2c30044"),
                issue("m-s-export"): SourcePage(name: "Linear", url: "https://linear.app/example/issue/OPS-431"),
                mail("m-s-auditor"): SourcePage(name: "Gmail", url: "https://mail.google.com/mail/u/owner@example.com/#all/18c2f0a1b2c30051"),
                said("m-s-thanks"): SourcePage(name: "Slack", url: "https://example.slack.com/archives/D0LENA/p1795174260000100", group: "Direct message"),
            ]
        ) { _, new in new }
        let key = RecordFold.key(TodayKinds.preference, TodayKinds.preferenceID)
        var preference = state.linked.records[key] ?? Record(id: TodayKinds.preferenceID, kind: TodayKinds.preference, properties: [:], version: 1)
        preference.properties["recipe"] = "Work in a new worktree. Open a pull request, and do not merge it."
        preference.properties["sessionStart"] = "https://agents.example.com/new?prompt={prompt}"
        state.linked.records[key] = preference
    }

    /// A task made from the owner's own words, laid over the day beside
    /// `starts`: its description is the sentence its maker wrote for a
    /// promise, and its check quotes the same words. Nobody asked it of the
    /// owner, and nothing drawn of it says somebody did.
    public static func ownWords(_ state: inout TodayApp.State) {
        let words = "I will send the load test numbers once the run is in."
        let records = [
            task(
                "s-numbers", "Send Andrei the load test numbers", list: "extapi", created: at("17:10", day: -1),
                quote: "You said on Wednesday 18 November: \u{201C}\(words)\u{201D}",
                extra: ["origin": .string(said("m-s-numbers")), "originAt": ts("17:10", day: -1)]),
            advice(
                "s-numbers", "task", "You said you would send them.",
                check: ["verdict": "show", "quote": .string(words), "quoteFrom": .string(said("m-s-numbers"))], open: true),
        ]
        for record in records { state.linked.records[RecordFold.key(record.kind, record.id)] = record }
        state.sources[said("m-s-numbers")] = SourcePage(
            name: "Slack", url: "https://example.slack.com/archives/C0LAUNCH/p1795108200000100", group: "#launch")
    }

    /// What was said in the pilot thread since the ask, as a live read gave it.
    public static var pilotSince: [ThreadMessage] {
        [
            ThreadMessage(ts: slackTS("19:20", day: -1), at: at("19:20", day: -1), name: "Lena Fischer", text: "No rush tonight. Tomorrow morning is fine."),
            ThreadMessage(ts: slackTS("09:02"), at: at("09:02"), name: "Lena Fischer", text: "The pilot group asked again. Do you know yet?"),
        ]
    }

    /// The pilot reply at each state a view draws, by name: the field with
    /// what was said since, the ten seconds, past zero, a send withdrawn by
    /// a new message, one taken back because the asked message is gone,
    /// one the provider refused, one that may have gone, one looked for
    /// too soon after its post, one the thread does not hold, one a look
    /// cannot tell from what the owner wrote there since, and one the
    /// owner may settle by their own word, having opened the thread; and
    /// a mail's reply, whose words are copied. Each is the state the root
    /// would hold, so a gallery draws the engine's own card.
    public static var replyStates: [(name: String, task: String, edit: @Sendable (inout TodayApp.State) -> Void)] {
        let words = "4.2. It passed the soak test, and the nightly has not."
        let target = ReplyTarget(places[said("m-s-pilot")]!, person: "Lena")
        // Sent after the newest message the row had shown, which is where the thread ended before it went.
        let shown = slackTS("09:02")
        let sending = ReplyDraft.Sending(
            receipt: "0193a1b2-0000-7000-8000-000000000a01", target: target, text: words, since: at("11:30"), shown: shown)
        @Sendable func pilot(_ change: @escaping @Sendable (inout ReplyDraft) -> Void) -> @Sendable (inout TodayApp.State) -> Void {
            { state in
                starts(&state)
                var draft = ReplyDraft()
                draft.target = target
                draft.after = places[said("m-s-pilot")]?.ts
                draft.shown = pilotSince
                draft.readAt = at("11:29")
                draft.text = words
                change(&draft)
                state.starts.replies["s-pilot"] = draft
            }
        }
        func receipt(_ state: String, error: String? = nil) -> Record {
            var properties: [String: JSONValue] = [
                "task": .string("\(taskKind)/s-pilot"), "act": "reply", "to": .string(target.words), "text": .string(words),
                "target": target.json(after: shown), "state": .string(state), "approved": "send", "at": ts("11:30"),
            ]
            if let error { properties["error"] = .string(error) }
            return Record(id: sending.receipt, kind: TodayKinds.receipt, properties: properties, version: 2)
        }
        @Sendable func kept(_ record: Record, _ change: @escaping @Sendable (inout ReplyDraft) -> Void) -> @Sendable (inout TodayApp.State) -> Void {
            { state in
                pilot(change)(&state)
                state.linked.records[RecordFold.key(record.kind, record.id)] = record
            }
        }
        return [
            ("reply-writing", "s-pilot", pilot { _ in }),
            ("reply-counting", "s-pilot", pilot { $0.phase = .counting(sending) }),
            ("reply-sending", "s-pilot", pilot { $0.phase = .posting(sending) }),
            (
                "reply-withdrawn", "s-pilot",
                pilot {
                    $0.shown.append(ThreadMessage(ts: slackTS("11:30", 300), at: at("11:30"), name: "Lena Fischer", text: "Never mind, Tomas told me: 4.2."))
                    $0.notice = "Lena Fischer wrote since. Not sent."
                }
            ),
            (
                "reply-gone", "s-pilot",
                pilot {
                    $0.readProblem = TodayApp.askGone
                    $0.notice = TodayApp.askGone + ReplyDraft.notSent
                }
            ),
            (
                "reply-refused", "s-pilot",
                kept(receipt("refused", error: "Slack cannot find this conversation, or the token's user cannot see it.")) {
                    $0.notice = "Not sent. Slack cannot find this conversation, or the token's user cannot see it."
                }
            ),
            ("reply-doubt", "s-pilot", kept(receipt("unknown", error: "Slack did not answer in time.")) { _ in }),
            (
                "reply-still-checking", "s-pilot",
                kept(receipt("unknown", error: "Slack did not answer in time.")) {
                    $0.checkFor = sending.receipt
                    $0.settlesFrom = at("11:31")
                    $0.early = true
                }
            ),
            (
                "reply-not-found", "s-pilot",
                kept(receipt("unknown", error: "Slack did not answer in time.")) {
                    $0.checkFor = sending.receipt
                    $0.notFoundAt = at("11:33")
                }
            ),
            (
                "reply-cannot-tell", "s-pilot",
                kept(receipt("unknown", error: "Slack did not answer in time.")) {
                    $0.checkFor = sending.receipt
                    $0.settlesFrom = at("11:31")
                    $0.undecided = .cannotTell
                    $0.checkProblem = TodayApp.cannotTell
                    $0.unmatched = [ThreadMessage(ts: slackTS("11:32"), at: at("11:32"), name: "You", mine: true, text: "4.2, as agreed with Tomas.")]
                }
            ),
            (
                "reply-your-word", "s-pilot",
                kept(receipt("unknown", error: "Slack did not answer in time.")) {
                    $0.checkFor = sending.receipt
                    $0.settlesFrom = at("11:31")
                    $0.undecided = .partly
                    $0.checkProblem = TodayApp.partlyRead
                    $0.openedAt = at("11:35")
                }
            ),
            ("reply-copy", "s-auditor", { state in starts(&state) }),
        ]
    }

    /// The reply of one of `replyStates` as the engine draws it at 11:30.
    public static func reply(_ name: String) -> ReplyCard? {
        guard let scene = replyStates.first(where: { $0.name == name }) else { return nil }
        let day = TodayPresenter.day(state(at: "11:30", edit: scene.edit), now: at("11:30"), calendar: calendar)
        return day.task(scene.task).flatMap(DayEngine(day).reply)
    }
}
