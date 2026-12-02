import Foundation
import SubstrateCore
import SubstrateLocal

// The invented day as Next draws it (proposal 111): three open tasks a
// check found done, a heavy day of eighty open tasks, most with no date,
// and a quiet one where nothing needs the owner. Every name is made up.

public extension TodayFixtures {
    // MARK: What looks done

    /// Three open tasks a check of them as open tasks found finished: one a
    /// message in a chat settles, with the line it quotes; one a mail
    /// settles; and one with the checker's sentence alone.
    public static func settled(_ state: inout TodayApp.State) {
        let records = [
            task(
                "d-quota", "Raise the build cache quota", list: "extapi", flag: "medium", created: at("10:00", day: -6),
                quote: "Asked in the infrastructure channel: the cache fills every Friday and the nightly builds stop."),
            task("d-invite", "Send Ilse the offsite invitation", flag: "low", created: at("15:20", day: -4)),
            task("d-rota", "Swap Friday's on-call shift with Dmitri", list: "security", created: at("09:40", day: -3)),
            advice(
                "d-quota", "done", "Petra raised the quota on Tue 17 Nov and said so in the channel",
                check: ["verdict": "settled", "quote": "Quota is up to 2 TB as of this morning.", "evidence": .string(said("m-quota-raised"))],
                open: true),
            advice(
                "d-invite", "done", "The invitation went out from your account on Mon 16 Nov",
                check: ["verdict": "settled", "evidence": .string(mail("m-offsite"))], open: true),
            advice("d-rota", "done", "The rota has shown Dmitri on Fri 20 Nov since Wed 18 Nov", check: ["verdict": "settled"], open: true),
        ]
        for record in records { state.linked.records[RecordFold.key(record.kind, record.id)] = record }
        state.sources[said("m-quota-raised")] = SourcePage(name: "Slack", url: "https://example.slack.com/archives/C0EXAMPLE/p1700000001")
        state.sources[mail("m-offsite")] = SourcePage(name: "Gmail", url: "https://mail.google.com/mail/u/owner@example.com/#all/18c2f0a1b2c3d4e6")
    }

    // MARK: A heavy day

    /// What a heavy day adds, as one line each: its id, its name, its
    /// project, and what little it says of itself. Most say nothing: no
    /// date, no flag, nobody waiting.
    private struct Heavy {
        var id: String
        var name: String
        var list: String?
        var flag = "none"
        var extra: [String: JSONValue] = [:]

        init(_ id: String, _ name: String, _ list: String? = nil, flag: String = "none", extra: [String: JSONValue] = [:]) {
            self.id = id
            self.name = name
            self.list = list
            self.flag = flag
            self.extra = extra
        }
    }

    private static var heavyTasks: [Heavy] {
        [
            Heavy("h-runbook", "Write the rollback runbook for the gateway", "extapi"),
            Heavy("h-canary", "Add a canary to the release pipeline", "extapi", flag: "medium"),
            Heavy("h-credits", "Chase the vendor for the incident credits", "extapi", extra: ["dueDay": "2026-11-16"]),
            Heavy("h-retries", "Review the retry budget on the edge proxies", "extapi"),
            Heavy(
                "h-ingrid", "Reply to Ingrid about the status page wording", "extapi",
                extra: ["origin": .string(origin("h-ingrid")), "originAt": ts("17:05", day: -3)]),
            Heavy("h-checklist", "Read the draft conformity checklist", "euai"),
            Heavy("h-register", "List the models in scope for the register", "euai", flag: "medium"),
            Heavy("h-custody", "Ask legal who signs the custody record", "euai", flag: "high"),
            Heavy("h-summary", "File the September training data summary", "euai"),
            Heavy("h-dryrun", "Book the room for the audit dry run", "euai", extra: ["dueDay": "2026-11-24"]),
            Heavy("h-onboarding", "Rewrite the Lantern onboarding page", "lantern"),
            Heavy("h-staging", "Decide the name of the staging cluster", "lantern"),
            Heavy("h-thanks", "Thank the Lantern beta testers", "lantern", extra: ["deferrals": 2]),
            Heavy("h-numbers", "Collect the Lantern launch numbers", "lantern", flag: "low"),
            Heavy("h-exercise", "Write the take-home exercise for the platform role", "hiring"),
            Heavy("h-writeups", "Send feedback on the two candidate write-ups", "hiring", extra: ["dueDay": "2026-11-19"]),
            Heavy("h-rota", "Update the interview rota for December", "hiring"),
            Heavy("h-bands", "Ask Renata for the salary bands", "hiring"),
            Heavy("h-members", "Remove the departed members from the org", "ghorgs"),
            Heavy("h-reviews", "Turn on required reviews for the infrastructure repositories", "ghorgs"),
            Heavy("h-keys", "Rotate the deploy keys on the build hosts", "security"),
            Heavy("h-egress", "Review the egress allow-list", "security"),
            Heavy("h-tabletop", "Write up the tabletop exercise", "security"),
            Heavy("h-badges", "Check the badge reader logs for October", "security", extra: ["deferrals": 4]),
            Heavy("h-rack", "Order the second rack for Northfield", "northfield"),
            Heavy("h-panel", "Label the Northfield patch panel", "northfield"),
            Heavy("h-power", "Confirm the Northfield power budget", "northfield"),
            Heavy("h-bastion", "Retire the old bastion host", "bastion"),
            Heavy("h-coldlogs", "Move the bastion audit logs to cold storage", "bastion"),
            Heavy("h-rounding", "Fix the rounding in the Tally export", "tally"),
            Heavy("h-costcentre", "Add the cost centre column to Tally", "tally"),
            Heavy("h-sweep", "Book the chimney sweep", "home"),
            Heavy("h-bulb", "Replace the hallway bulb", "home"),
            Heavy("h-tiles", "Choose the splashback tiles", "kitchen"),
            Heavy("h-hood", "Measure for the extractor hood", "kitchen"),
            Heavy("h-fig", "Prune the fig tree", "garden"),
            Heavy("h-compost", "Order compost for the raised beds", "garden", extra: ["notBefore": ts("09:00", day: 4)]),
            Heavy("h-insurance", "Renew the car insurance", "admin", extra: ["dueDay": "2026-11-30"]),
            Heavy("h-dental", "File the dental receipts", "admin"),
            Heavy("h-will", "Update the will", "admin"),
            Heavy("h-gym", "Cancel the unused gym membership", "admin", extra: ["deferrals": 2]),
            Heavy("h-officekeys", "Return the spare office keys", "officemove"),
            Heavy("h-expenses", "Claim the moving expenses", "officemove"),
            Heavy("h-laptop", "Back up the old laptop"),
            Heavy("h-present", "Buy a birthday present for Linnea", extra: ["dueDay": "2026-11-21"]),
            Heavy("h-library", "Return the library books", extra: ["dueDay": "2026-11-13"]),
            Heavy("h-dentist", "Find a dentist nearer the office"),
            Heavy("h-photos", "Sort the camera roll"),
            Heavy("h-article", "Read the article Joao sent about build caches and why every team ends up writing its own"),
            Heavy("h-trial", "Cancel the trial of the notes app", extra: ["notBefore": ts("16:30")]),
        ]
    }

    /// A heavy day laid over a moment of the invented one: fifty more open
    /// tasks on its projects, on a project that is closed and on none,
    /// most of them with no date, and the three that look done. At 11:30
    /// that is eighty open tasks.
    static func heavy(_ state: inout TodayApp.State) {
        settled(&state)
        var closed = list("officemove", "Office move")
        closed.properties["status"] = "done"
        state.linked.records[RecordFold.key(closed.kind, closed.id)] = closed
        for (index, entry) in heavyTasks.enumerated() {
            // Taken on over the last six weeks, a few a day.
            let record = task(entry.id, entry.name, list: entry.list, flag: entry.flag, created: at("09:00", day: -(index % 41 + 2)), extra: entry.extra)
            state.linked.records[RecordFold.key(record.kind, record.id)] = record
        }
        // One of them has someone waiting, by a check that read where it was said, and wrote who asked and when
        // (today 8). The day's own waiting tasks were checked before that, and say the check's words.
        let waiting = advice(
            "h-ingrid", "task", "Ingrid asked twice and the page goes out on Fri 20 Nov",
            check: [
                "verdict": "show", "quote": "Can you look at the wording before it goes out? I would rather not guess.",
                "quoteFrom": .string(origin("h-ingrid")),
                "waiting": "Ingrid Solheim, since Monday 16 November", "asker": "Ingrid Solheim", "askedAt": ts("17:05", day: -3),
            ], open: true)
        state.linked.records[RecordFold.key(waiting.kind, waiting.id)] = waiting
        for (path, page) in sources(["h-ingrid"]) { state.sources[path] = page }
    }

    // MARK: A quiet day

    /// A day where nothing needs the owner: what was open is closed, no
    /// suggestion waits, and three tasks are open that no rule names, with
    /// no date, no flag and nobody waiting.
    static func quiet(_ state: inout TodayApp.State) {
        for (key, record) in state.linked.records where record.kind == taskKind {
            switch record["status"]?.text {
            case "open": state.linked.records[key]?.properties["status"] = "done"
            case "proposed": state.linked.records[key]?.properties["status"] = "abandoned"
            default: continue
            }
        }
        state.notes?.added = []
        let records = [
            task("q-photos", "Sort the camera roll", created: at("09:00", day: -12)),
            task("q-fig", "Prune the fig tree", list: "garden", created: at("09:00", day: -9)),
            task("q-bands", "Ask Renata for the salary bands", list: "hiring", created: at("09:00", day: -5)),
        ]
        for record in records { state.linked.records[RecordFold.key(record.kind, record.id)] = record }
    }

    // MARK: The scenes

    /// The moments of the day that lead with Next, beside `all`: a full
    /// Next over a heavy day, with the page of every open task and that
    /// page narrowed to who is waiting; and an empty one.
    static var next: [Fixture] {
        [
            fixture("today-next-full", at: "11:30", routes: [.openTasks], edit: heavy),
            fixture("today-next-waiting", at: "11:30", routes: [.openTasks]) { state in
                heavy(&state)
                state.drafts.filters.openTasks = .waiting
            },
            fixture("today-next-empty", at: "11:30", routes: [.openTasks], edit: quiet),
        ]
    }
}
