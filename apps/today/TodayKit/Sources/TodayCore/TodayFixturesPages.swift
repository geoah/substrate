import Foundation
import SubstrateCore
import SubstrateLocal

// The invented day under the loads its pages are drawn and tested at: thirty
// projects, some inside others and some closed with work left; one project
// with a long description in Markdown and thirty open tasks; one with
// nothing in it; seventy suggested tasks, and four. Laid over a moment of
// `TodayFixtures`' day. Nothing here is a record of anyone: every person,
// project and sentence is made up.

public extension TodayFixtures {
    // MARK: People

    /// The people the loads name, beside the day's own.
    internal static let colleagues: [String: String] = [
        "lena": "Lena Fischer", "andrei": "Andrei Popescu", "mira": "Mira Solberg", "jonas": "Jonas Brandt", "priya": "Priya Nair",
        "sofia": "Sofia Marin", "daniel": "Daniel Okoye", "hana": "Hana Kimura", "oskar": "Oskar Lind", "elif": "Elif Demir",
    ]

    internal static func put(_ record: Record, into state: inout TodayApp.State) {
        state.linked.records[RecordFold.key(record.kind, record.id)] = record
    }

    internal static func meet(_ state: inout TodayApp.State) {
        for (id, name) in colleagues {
            let record = contact(id, name)
            state.contacts["\(record.kind)/\(record.id)"] = record
        }
    }

    // MARK: Thirty projects

    /// Fifteen more projects beside the day's fifteen: one three deep, with
    /// a flag two levels down; five whose names start with the same two
    /// letters; and two closed ones that still hold work. Each with a few
    /// open tasks, some dated, some with someone waiting.
    static func thirty(_ state: inout TodayApp.State) {
        meet(&state)
        let lists: [Record] = [
            list("redwood", "Redwood", "high", summary: "The assistant programme: what it reads, what it may write, and who reviews it."),
            list("applications", "Applications", "medium", summary: applicationsDescription, parent: "redwood"),
            list("onboarding", "Onboarding flow", "low", parent: "applications"), list("reviewtool", "Review tooling", parent: "applications"),
            list("platform", "Platform", parent: "redwood"), list("platformhiring", "Platform hiring", "medium"),
            list("payments", "Payments handover"), list("people", "People handbook"), list("planning", "Planning help"),
            list("research", "Research notes"), list("release", "Release train", "low"), list("retro", "Retro actions"),
            list("council", "Customer council"), list("costs", "Cost review"), list("trip", "Summer trip"),
        ]
        for record in lists { put(record, into: &state) }
        // Closed, and each still holds something: one two open tasks, one a suggestion.
        for (id, name) in [("officemove", "Office move"), ("intranet", "Old intranet")] {
            var record = list(id, name)
            record.properties["status"] = "done"
            put(record, into: &state)
        }
        let early = at("10:00", day: -9)
        let tasks: [Record] = [
            task("r-charter", "Sign off the programme charter", list: "redwood", flag: "high", created: early, extra: ["dueDay": "2026-11-17"]),
            task("r-budget", "Send the budget line to finance", list: "redwood", flag: "medium", people: ["andrei"], created: early),
            task("r-readers", "Name the two readers for the pilot", list: "redwood", created: at("09:00", day: -3)),
            task("pl-oncall", "Agree the on-call rota for the pilot", list: "platform", flag: "medium", created: early, extra: ["dueDay": "2026-11-19"]),
            task("pl-quota", "Raise the quota for the test tenant", list: "platform", created: early),
            task("ph-panel", "Book the interview panel", list: "platformhiring", flag: "high", people: ["mira"], created: early),
            task("ph-brief", "Write the brief for the recruiter", list: "platformhiring", created: early),
            task("pay-notes", "Read the handover notes", list: "payments", created: early),
            task("pe-leave", "Check the leave policy wording", list: "people", created: early),
            task("pn-offsite", "Pick the offsite dates", list: "planning", flag: "low", created: early, extra: ["dueDay": "2026-11-24"]),
            task("rs-papers", "Read the three papers Jonas sent", list: "research", people: ["jonas"], created: early),
            task("rl-notes", "Write the release notes", list: "release", flag: "medium", created: early, extra: ["dueDay": "2026-11-20"]),
            task("rl-freeze", "Announce the freeze", list: "release", created: early),
            task("rt-owners", "Give each retro action an owner", list: "retro", created: early),
            task("cc-agenda", "Send the council agenda", list: "council", flag: "medium", people: ["priya"], created: early),
            task("cc-venue", "Confirm the room for the council", list: "council", created: early),
            task("co-cloud", "Go through the cloud bill", list: "costs", created: early),
            task("ob-copy", "Review the first-run copy", list: "onboarding", flag: "low", created: early),
            task("ob-flow", "Walk through the flow with Hana", list: "onboarding", people: ["hana"], created: early),
            task("rv-queue", "Empty the review queue", list: "reviewtool", created: early),
            task("om-keys", "Hand back the old office keys", list: "officemove", created: early),
            task("om-post", "Redirect the post", list: "officemove", created: early),
        ]
        for record in tasks { put(record, into: &state) }
        // Two people wait: one asked for an open task, as its check found (today 8 says who and when in code).
        put(
            advice(
                "r-budget", "task", "Andrei asked for it before the finance close.",
                check: [
                    "verdict": "show", "quote": "Can you send me the budget line before Friday's close?", "quoteFrom": .string(said("m-r-budget")),
                    "waiting": "Andrei Popescu, since Monday 16 November", "asker": "Andrei Popescu", "askedAt": ts("16:42", day: -3),
                ], open: true), into: &state)
        put(
            advice(
                "cc-agenda", "task", "Priya needs it to book the room.",
                check: [
                    "verdict": "show", "quote": "I need the agenda to book the right room.", "quoteFrom": .string(said("m-cc-agenda")),
                    "waiting": "Priya Nair, since Wednesday 18 November", "asker": "Priya Nair", "askedAt": ts("09:15", day: -1),
                ], open: true), into: &state)
        // A suggestion on a closed project: it is reachable through "Closed with open work".
        put(
            task(
                "in-archive", "Archive the old intranet pages", list: "intranet", status: "proposed", created: at("11:00", day: -2),
                quote: "Someone should archive the old pages before the domain lapses.", extra: ["originAt": ts("10:56", day: -2)]), into: &state)
        applications(&state)
    }

    // MARK: A project with a long description and thirty tasks

    /// About 1,500 words of Markdown, as a project that has run for a year
    /// holds them: a heading that says its own name, sections, lists, bold
    /// words, a link, a box to tick and a rule.
    static var applicationsDescription: String {
        var out: [String] = [
            "# Applications", "",
            "The part of **Redwood** that people outside the team use: the forms, the review queue and the letters that go out. "
                + "It began as a spreadsheet in January and is now three services and a queue.",
            "", "## Where it stands", "",
            "The intake form is live for two of the five programmes. The review queue holds about forty applications a week, and a "
                + "reviewer clears one in eleven minutes on a good day. Letters are still written by hand from a template, which is the "
                + "slowest part of the whole path and the one people complain about most.",
            "",
            "The work this quarter is to move the last three programmes onto the form, and to stop writing letters by hand. Both depend "
                + "on the review tooling, which is its own project under this one. See the [working notes](https://example.com/redwood/applications/notes) "
                + "for the weekly state.",
            "", "## What we agreed", "",
            "- An application is **never rejected by a rule alone**: a person reads every one that a rule would turn down.",
            "- A reviewer sees the applicant's own words first, and the scores only after writing a first line.",
            "- Nothing is sent to an applicant without a named person having read it.",
            "- The form asks for nothing we do not use. Each field has an owner, and a field with no owner is removed at the next review.",
            "- [ ] Write down who owns each field",
            "- [x] Remove the fields nobody could explain",
            "", "---", "", "## Decisions, newest first", "",
        ]
        let topics = [
            "the second reader", "the letter template", "the queue's order", "the appeal window", "the reviewer rota", "the scoring sheet",
            "the intake form", "the reminder mails", "the translation of the form", "the archive after two years", "the shared inbox",
            "the weekly numbers",
        ]
        let reasons = [
            "since the first reader misses about one application in fifteen, and a second pair of eyes costs less than an appeal",
            "because two applicants read the old wording as a refusal when it was a request for one more document",
            "so that an application that has waited longest is read first, whatever programme it is for",
            "after the council asked for a longer one, and nobody could say what the shorter one protected",
            "since three people cannot cover a week in which one of them is away, and that week comes every month",
            "because the old sheet rewarded long answers, and the best applications of the spring were short",
        ]
        for index in 0 ..< 26 {
            let day = 19 - index * 9
            let date = calendar.date(byAdding: .day, value: day - 19, to: at("12:00")) ?? at("12:00")
            out.append(
                "\(index + 1). **\(Words.dayMonth(date, calendar))**, on \(topics[index % topics.count]): we changed it, \(reasons[index % reasons.count]). "
                    + "\(["Lena", "Andrei", "Mira", "Jonas"][index % 4]) wrote it up, and it holds until the next review.")
        }
        out += ["", "## Open questions", ""]
        let questions = [
            "Who reads an application when both readers know the applicant?", "Does a late document reopen a closed application, or start a new one?",
            "May a reviewer see what the first reader wrote before writing their own line?", "How long do we keep the words of someone we turned down?",
            "Is the form the same for a programme with ten places as for one with two hundred?", "Who answers the shared inbox in August?",
            "What do we say to someone who applies to all five programmes at once?", "Which of the scores does anyone look at after the decision?",
        ]
        out += questions.map { "- \($0) Nobody has an answer that the other two agree with, and it comes up about once a month." }
        out += [
            "", "## People", "",
            "Lena Fischer runs the queue. Andrei Popescu owns the form and the letters. Mira Solberg reads appeals. Jonas Brandt keeps the "
                + "numbers and tells us on Mondays how last week went. Decisions are made at the Tuesday review and written down here the same day.",
        ]
        return out.joined(separator: "\n")
    }

    /// Thirty open tasks on Applications, flagged and dated every way, two
    /// with steps; six done; three suggestions, one with someone waiting;
    /// and four days of what happened, from a channel, a tracker and mail.
    internal static func applications(_ state: inout TodayApp.State) {
        let names = [
            "Move the grants programme onto the form", "Write the letter for a deferred decision", "Agree the order of the review queue",
            "Fix the reminder mail that goes out twice", "Ask legal how long refused applications are kept", "Draft the second reader's guide",
            "Check the form in a screen reader", "Count how many applications each reviewer read in October",
            "Reply to the council about the appeal window, and say what the shorter window was there to protect in the first place",
            "Remove the fields nobody could explain", "Set up the shared inbox rota for August", "Translate the form into Portuguese",
            "Archive the applications from 2024", "Write down who owns each field", "Test the form with a slow connection",
            "Send Jonas the queue numbers", "Decide what a reviewer sees first", "Tidy the template folder", "Book the Tuesday review room until March",
            "Read the three appeals from last week", "Add the fellowship programme", "Write the note for new reviewers", "Close the spring cohort",
            "Find out why two letters went to the wrong address", "List the programmes still on the spreadsheet", "Agree the wording of a refusal",
            "Make the scoring sheet shorter", "Ask Hana to review the first-run copy", "Plan the January intake", "Retire the old spreadsheet",
        ]
        let flags = ["high", "high", "medium", "medium", "medium", "low", "low", "none", "none", "none"]
        for (index, name) in names.enumerated() {
            var extra: [String: JSONValue] = [:]
            // A few are due: one was due on Monday, two are due today, some later in the month.
            if index == 3 { extra["dueDay"] = "2026-11-16" }
            if index == 0 || index == 8 { extra["dueDay"] = "2026-11-19" }
            if index % 7 == 5 { extra["dueDay"] = .string(String(format: "2026-11-%02d", 21 + index % 8)) }
            if index == 13 { extra["notBefore"] = ts("09:00", day: 12) }
            put(
                task(
                    String(format: "a-%02d", index + 1), name, list: "applications", flag: flags[index % flags.count],
                    people: index == 15 ? ["jonas"] : index == 27 ? ["hana"] : [], created: at("09:00", day: -(2 + index)),
                    why: index == 1 ? "Two applicants read the old wording as a refusal." : nil, extra: extra), into: &state)
        }
        for (index, name) in ["Collect the open appeals", "Read each with the first reader's notes", "Write a line on each"].enumerated() {
            put(
                task(
                    "a-20-\(index + 1)", name, list: "applications", created: at("09:10", day: -4),
                    extra: [
                        "parent": .string("\(taskKind)/a-20"), "position": .string(String(index + 1)),
                        "status": index == 0 ? "done" : "open", "completedAt": index == 0 ? ts("15:00", day: -1) : .null,
                    ]), into: &state)
        }
        for index in 1 ... 6 {
            put(
                task(
                    "a-done-\(index)",
                    [
                        "Send the October numbers", "Fix the broken link in the form", "Thank the spring reviewers", "Close the pilot survey",
                        "Move the template to the shared drive", "Answer the auditor's two questions",
                    ][index - 1], list: "applications", status: "done",
                    created: at("09:00", day: -20), extra: ["completedAt": ts("1\(index):20", day: -index)]), into: &state)
        }
        // One is waited for by the person who asked; one Moss would make a task; one it would drop.
        let suggested: [(String, String, String, [String: JSONValue])] = [
            (
                "a-s-lena", "Tell Lena which programme moves first", "task",
                [
                    "verdict": "show", "quote": "Which programme do we move first? I need to tell the reviewers on Thursday.",
                    "quoteFrom": .string(said("m-a-s-lena")), "waiting": "Lena Fischer, since Tuesday 17 November", "asker": "Lena Fischer",
                    "askedAt": ts("18:55", day: -2),
                ]
            ), ("a-s-rooms", "Ask facilities about the review room", "task", ["verdict": "show"]),
            ("a-s-old", "Reply about the 2024 archive", "dismiss", ["verdict": "drop"]),
        ]
        for (id, name, answer, check) in suggested {
            put(
                task(
                    id, name, list: "applications", status: "proposed", people: id == "a-s-lena" ? ["lena"] : [], created: at("19:00", day: -2),
                    extra: ["originAt": ts("18:55", day: -2), "origin": .string(said("m-\(id)"))]), into: &state)
            put(advice(id, answer, "As the thread reads.", check: check), into: &state)
        }
        put(
            digest(
                "applications", line: "Lena posted the queue numbers for the week.",
                [
                    ("08:40", "Lena posted the queue numbers for the week: 41 in, 38 read.", said("m-app-numbers")),
                    ("10:05", "Andrei merged the fix for the reminder mail that went out twice.", pull("pr-app-311")),
                ],
                before: [
                    (1, "17:30", "Mira asked whether a late document reopens a closed application.", said("m-app-late")),
                    (1, "11:15", "The council wrote about the appeal window.", mail("g-app-council")),
                    (2, "18:55", "Lena asked which programme moves onto the form first.", said("m-a-s-lena")),
                    (2, "09:20", "A ticket asks for the form in Portuguese.", issue("app-207")),
                    (5, "14:00", "The Tuesday review agreed the order of the queue.", nil),
                ]), into: &state)
        let channel = "https://example.slack.com/archives/C0APPLY/p"
        for (id, group) in [("m-app-numbers", "#applications"), ("m-app-late", "#applications"), ("m-a-s-lena", "Direct message")] {
            state.sources[said(id)] = SourcePage(
                name: "Slack", url: channel + String(id.utf8.reduce(1_700_000) { ($0 &* 31 &+ Int($1)) % 1_000_000_000 }), group: group)
        }
        state.sources[pull("pr-app-311")] = SourcePage(name: "GitHub", url: "https://github.com/example/applications/pull/311")
        state.sources[mail("g-app-council")] = SourcePage(name: "Gmail", url: "https://mail.google.com/mail/u/owner@example.com/#all/18c2f0a1b2c3aa01")
        state.sources[issue("app-207")] = SourcePage(name: "Linear", url: "https://linear.app/example/issue/APP-207")
    }

    // MARK: Seventy suggestions, and four

    /// The day's own suggestions and what was advised on them, taken out:
    /// what a load puts in their place is all there is.
    internal static func clearSuggested(_ state: inout TodayApp.State) {
        let proposed = Set(state.linked.records.values.filter { $0.kind == taskKind && $0["status"]?.text == "proposed" }.map(\.id))
        for id in proposed {
            state.linked.records[RecordFold.key(taskKind, id)] = nil
            state.linked.records[RecordFold.key(TodayKinds.advice, id)] = nil
        }
    }

    /// One suggested task of a load, with what its check found.
    internal static func suggest(
        _ id: String, _ name: String, list: String? = nil, with person: String? = nil, said clock: String, day: Int, quote: String? = nil,
        check: [String: JSONValue]?, answer: String = "task", reason: String = "As the thread reads.", into state: inout TodayApp.State
    ) {
        put(
            task(
                id, name, list: list, flag: "none", status: "proposed", people: person.map { [$0] } ?? [], created: at(clock, day: day).addingTimeInterval(180),
                quote: quote, extra: ["originAt": ts(clock, day: day), "origin": .string(said("m-\(id)"))]), into: &state)
        if let check { put(advice(id, answer, reason, check: check), into: &state) }
        state.sources[said("m-\(id)")] = SourcePage(
            name: "Slack", url: "https://example.slack.com/archives/C0EXAMPLE/p\(id.utf8.reduce(1_700_000) { ($0 &* 31 &+ Int($1)) % 1_000_000_000 })",
            group: person == nil ? "#general" : "Direct message")
    }

    /// Seventy suggestions in place of the day's thirteen: eight someone
    /// waits for, each with who asked and when; twenty-two Moss would make
    /// tasks; six it is not sure of; twenty nothing has checked; fourteen
    /// it would drop. Over nine projects and none.
    static func seventy(_ state: inout TodayApp.State) {
        meet(&state)
        clearSuggested(&state)
        let lists = ["extapi", "euai", "lantern", "hiring", "security", "northfield", "bastion", "tally", "home", nil]
        let people = ["lena", "andrei", "mira", "jonas", "priya", "sofia", "daniel", "hana", "oskar", "elif"]
        let asks = [
            "Send the numbers for the review", "Reply about the room booking", "Confirm the date of the handover", "Look at the draft before it goes out",
            "Say whether the old dashboard can go", "Answer the question about the on-call swap", "Share the notes from the vendor call",
            "Approve the order for the test devices", "Tell the team which week you are away",
            "Read the long thread about the rollout and say which of the three plans you would back, and why the other two fall short",
            "Pick a slot for the interview debrief", "Check the wording of the announcement", "Find the contract for the old licence",
            "Return the borrowed adapter", "Write two lines for the newsletter", "Add your part to the planning doc", "Review the access request",
            "Decide who covers Friday", "Forward the invoice", "Update the status page text", "Say yes or no to the workshop", "Send the photo for the badge",
        ]
        var count = 0
        func next() -> (id: String, name: String, list: String?, person: String) {
            defer { count += 1 }
            return (String(format: "g-%02d", count + 1), asks[count % asks.count], lists[count % lists.count], people[count % people.count])
        }
        // Someone is waiting: who asked and when, as code wrote them.
        for index in 0 ..< 8 {
            let item = next()
            let name = colleagues[item.person] ?? "Someone"
            let asked = at(String(format: "%02d:%02d", 9 + index, 7 * index % 60), day: -(index % 5))
            var check: [String: JSONValue] = [
                "verdict": "show", "quote": .string("Could you \(Words.low(item.name))?"), "quoteFrom": .string(said("m-\(item.id)")),
                "waiting": .string("\(name), since \(Words.longDate(asked, calendar))"), "asker": .string(name), "askedAt": .string(stamp(asked)),
            ]
            if index == 5 {
                check["verdict"] = "unsure"
                check["unsureWhy"] = "undecided"
            }
            suggest(
                item.id, item.name, list: item.list, with: item.person, said: clock(asked), day: -(index % 5),
                quote: index == 2 ? "Can you confirm the date? I have to tell the others by Thursday." : nil, check: check,
                reason: "\(name.split(separator: " ")[0]) asked, and nothing since answers it.", into: &state)
        }
        // Moss would make a task: some with who asked, some with only what the record says.
        for index in 0 ..< 22 {
            let item = next()
            var check: [String: JSONValue] = ["verdict": "show", "quote": .string("I will \(Words.low(item.name)).")]
            if index % 3 == 0 {
                check["asker"] = .string(colleagues[item.person] ?? "Someone")
                check["askedAt"] = ts("14:\(10 + index)", day: -(1 + index % 6))
            }
            suggest(
                item.id, item.name, list: item.list, with: index % 4 == 3 ? nil : item.person, said: "14:\(10 + index)", day: -(1 + index % 6),
                check: check, reason: "You said you would.", into: &state)
        }
        for index in 0 ..< 6 {
            let item = next()
            suggest(
                item.id, item.name, list: item.list, with: item.person, said: "11:0\(index)", day: -(2 + index),
                check: ["verdict": "unsure", "unsureWhy": "undecided"],
                reason: "Nothing since shows whether you did.", into: &state)
        }
        for index in 0 ..< 20 {
            let item = next()
            suggest(
                item.id, item.name, list: item.list, with: index % 2 == 0 ? item.person : nil, said: "08:\(10 + index)", day: -(index % 4), check: nil,
                into: &state)
        }
        for index in 0 ..< 14 {
            let item = next()
            let verdict = ["settled", "drop", "drop", "settled"][index % 4]
            suggest(
                item.id, item.name, list: item.list, with: item.person, said: "16:\(10 + index)", day: -(3 + index % 5), check: ["verdict": .string(verdict)],
                answer: verdict == "settled" ? "done" : "dismiss",
                reason: verdict == "settled" ? "A later message in the thread shows it done." : "It was said to the room, and asks nothing of you.",
                into: &state)
        }
    }

    internal static func clock(_ date: Date) -> String { Words.clock(date, calendar) }

    /// Four suggestions, as a morning after a week of answering leaves:
    /// one Lena waits for, one Moss would make a task, one it is not sure
    /// of, and one it would drop.
    static func four(_ state: inout TodayApp.State) {
        meet(&state)
        clearSuggested(&state)
        suggest(
            "f-lena", "Tell Lena which programme moves first", list: "lantern", with: "lena", said: "18:55", day: -2,
            quote: "Which programme do we move first? I need to tell the reviewers on Thursday.",
            check: [
                "verdict": "show", "quote": "Which programme do we move first? I need to tell the reviewers on Thursday.",
                "quoteFrom": .string(said("m-f-lena")), "waiting": "Lena Fischer, since Tuesday 17 November", "asker": "Lena Fischer",
                "askedAt": ts("18:55", day: -2),
            ], reason: "Lena asked on Tuesday, and Thursday is today.", into: &state)
        suggest(
            "f-notes", "Send the notes from the vendor call", list: "extapi", said: "16:10", day: -1, quote: "I will send the notes round tonight.",
            check: ["verdict": "show", "quote": "I will send the notes round tonight.", "quoteFrom": .string(said("m-f-notes"))],
            reason: "You said tonight, and nothing was sent.", into: &state)
        suggest(
            "f-adapter", "Return the borrowed adapter", with: "oskar", said: "09:30", day: -3, check: ["verdict": "unsure", "unsureWhy": "undecided"],
            reason: "Oskar thanked you on Wednesday, which may mean it is back.", into: &state)
        suggest(
            "f-status", "Update the status page text", list: "extapi", said: "04:10", day: 0, check: ["verdict": "settled"], answer: "done",
            reason: "The on-call changed it at 04:20.", into: &state)
    }

    // MARK: The scenes

    /// The pages under load, one named scene each, with the routes worth
    /// drawing from it. Beside `all`: a gallery and a debug build draw both.
    static var pages: [Fixture] {
        [
            fixture("today-pages-suggested-many", at: "08:30", routes: [.suggested], edit: seventy),
            // The same with answers chosen: Moss's taken for everyone who waits, two answered by hand, and one in the owner's words.
            fixture("today-pages-suggested-chosen", at: "08:30", routes: [.suggested]) { state in
                seventy(&state)
                for index in 1 ... 8 where index != 6 { state.drafts.suggested[String(format: "g-%02d", index)] = .task }
                state.drafts.suggested["g-09"] = .dismiss
                state.drafts.suggested["g-11"] = .other
            },
            fixture("today-pages-suggested-few", at: "08:30", routes: [.suggested], edit: four),
            // The suggested tasks narrowed to one project, as a project's page opens them.
            fixture("today-pages-suggested-project", at: "08:30", routes: [.suggested]) { state in
                seventy(&state)
                state.drafts.filters.suggested = "lantern"
            },
            fixture(
                "today-pages-projects", at: "11:30",
                routes: [.projects, .project("applications"), .project("redwood"), .project("trip"), .project("officemove"), .task("a-09"), .task("a-13")],
                edit: thirty),
        ]
            + ProjectsFilter.allCases.filter { $0 != .needs }.map { filter in
                fixture("today-pages-projects-\(filter.rawValue)", at: "11:30", routes: [.projects]) { state in
                    thirty(&state)
                    state.drafts.filters.projects = filter
                }
            }
            + [
                // A project's done tasks, and all of them, behind its filter.
                fixture("today-pages-project-done", at: "11:30", routes: [.project("applications")]) { state in
                    thirty(&state)
                    state.drafts.filters.tasks["applications"] = .done
                }
            ]
    }
}
