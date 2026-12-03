import Foundation
import TodayCore

/// Hand-made values for what leads the day (proposal 111): the lines under
/// Next, a row for each way a row ends, meetings that overlap in a chain,
/// and the page of every open task. Every name is made up.
extension HandScenes {
    // MARK: The lines that stand for more

    static func emptyTick(_ id: String) -> ButtonPresentation {
        ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .secondary, command: .done(id))
    }

    /// Three open tasks a check found finished: one with the line it quotes
    /// and the two places to open, one a mail settles, one with the
    /// checker's sentence alone.
    static func stillOpen(_ id: String) -> ButtonPresentation {
        ButtonPresentation("Still open", role: .quiet, command: .start(.stillOpen(task: id)))
    }

    static let looksDone: [LooksDone] = [
        LooksDone(
            id: "d-quota", title: "Raise the build cache quota", stripe: Stripe(.medium), project: lantern,
            reason: "Petra raised the quota on Tue 17 Nov and said so in the channel", quote: "Quota is up to 2 TB as of this morning.",
            evidence: SuggestedItem.Evidence(label: "What shows it is done", links: links), tick: emptyTick("d-quota"), still: stillOpen("d-quota"),
            menu: taskMenu("d-quota", "Raise the build cache quota")),
        LooksDone(
            id: "d-invite", title: "Send Ilse the offsite invitation", reason: "The invitation went out from your account on Mon 16 Nov",
            evidence: SuggestedItem.Evidence(label: "What shows it is done", links: [links[1]]), tick: emptyTick("d-invite"),
            still: stillOpen("d-invite"), menu: taskMenu("d-invite", "Send Ilse the offsite invitation")),
        LooksDone(
            id: "d-rota", title: "Swap Friday's on-call shift with Dmitri", stripe: Stripe(.low), project: security,
            reason: "The rota has shown Dmitri on Fri 20 Nov since Wed 18 Nov", tick: emptyTick("d-rota"), still: stillOpen("d-rota"),
            menu: taskMenu("d-rota", "Swap Friday's on-call shift with Dmitri")),
    ]

    /// A session that ended with nobody looking, as a row of Next: it
    /// stands on the grid a task's row does, with what runs it and where
    /// on the line a task's project has.
    static let sessionRow = NextRow(
        rule: .session,
        row: Row(
            id: "session:h-audit", glyph: .session, title: "Audit the export job's permissions", line: "Finished Tue 17 Nov 23:08", state: .next,
            trailing: .opens,
            body: .session(
                SessionRow(
                    id: "h-audit", title: "Audit the export job's permissions", line: "Finished Tue 17 Nov 23:08", place: "Claude Code on studio",
                    last: "Three roles hold write access they do not use.", needsYou: true,
                    open: ButtonPresentation("Open the session", glyph: .link, role: .primary, url: "https://agents.example.com/s/audit"),
                    step: .open(session: "https://agents.example.com/s/audit"))),
            step: .open(session: "https://agents.example.com/s/audit"), place: "Claude Code on studio"))

    static let looksDoneLine = DayLine(id: "looksdone", glyph: .moss, title: "Tasks that look done, 3", opens: .looksDone(looksDone))
    static let openTasksLine = DayLine(id: "opentasks", glyph: .task, title: "All open tasks, 80", opens: .page(.openTasks))
    static let suggestedLine = DayLine(id: "suggested", glyph: .moss, title: "Suggested tasks, 4", opens: .page(.suggested))

    // MARK: Next

    static let reliability = project("api", "External API reliability", "EA")

    /// Seven rows, one for each kind of row, in Next's order: a task with
    /// no first step, one to answer, a suggestion someone waits for (after
    /// the open task someone waits for), one on no project whose step is
    /// Open, one for a session on a project with a long name, a long name
    /// cut at two lines, and a plain task with no flag and no project.
    static let nextRows: [NextRow] = [
        next(
            .due,
            taskRow("n-vendor", "Verify the safety vendor endpoint claims", "Was due Mon 16 Nov", flag: .high, state: .next, chips: Chips(project: security)),
            project: security),
        next(
            .waiting,
            taskRow("n-lena", "Tell Lena which of the two launch dates holds", "Lena asked Tue 17 Nov 18:55", flag: .high, state: .next), step: .answer,
            project: lantern),
        next(
            .waiting,
            taskRow("n-wei", "Review Wei's refactor, PR 4188", "Wei is waiting since Thu 19 Nov", flag: .medium, state: .next, suggested: true),
            step: .open(links[0]), project: lantern),
        next(
            .owed, taskRow("n-budget", "Bring the tooling budget numbers", "For your 14:20 with Tomas", flag: .medium, state: .next),
            step: .open(links[0])),
        next(
            .waiting,
            taskRow("n-export", "Find out why the nightly export doubled in size", "Priya asked Tue 17 Nov 12:29", flag: .medium, state: .next),
            step: .session, project: reliability),
        next(
            .planned,
            taskRow(
                "n-writeup",
                "Write up what the three vendors said about the rate limits and send it to everyone who was on the call on Friday afternoon",
                "On today's plan", flag: .low, state: .next), project: bastion),
        next(.putOff, taskRow("n-passport", "Renew the passport", "Put off three times", flag: nil, state: .next)),
    ]

    /// Three meetings that overlap in a chain, as three tied lines: to
    /// choose, or chosen with the middle one struck through.
    static func chain(toChoose: Bool) -> [PaneItem] {
        var card = OverlapCard(
            id: "o-1700", name: "The 17:20 overlap", text: "Lantern standup at 17:00, Callum at 17:20 and Marcus at 17:40 share time.",
            pill: toChoose ? Pill(.caution, "To choose") : Pill(.neutral, "Chosen"),
            options: OptionList(
                .round,
                [
                    option("standup+marcus", "Lantern standup, then Marcus", "You go to Lantern standup and Marcus. Callum is left.", selected: !toChoose),
                    option("callum", "Callum", "You go to Callum. Lantern standup and Marcus are left."),
                ]))
        card.chosen = toChoose ? nil : "Chosen at 08:44. No message is needed."
        let ids = ["standup", "callum", "marcus"]
        var rows = [
            meeting("standup", "17:00", "17:30", "Lantern standup", people: ["CR", "MB", "WZ"], line: nil),
            meeting("callum", "17:20", "17:40", "Callum", people: ["CR"], line: nil, off: !toChoose),
            meeting("marcus", "17:40", "18:00", "Marcus", people: ["MB"], line: nil),
        ]
        for index in rows.indices {
            rows[index].card.overlap = card
            rows[index].tie = MeetingTie(
                id: "o-1700", others: ids.filter { $0 != rows[index].id }, second: index > 0, last: index == rows.count - 1, toChoose: toChoose,
                ask: toChoose && index == rows.count - 1 ? "These three overlap. Choose which you go to." : nil)
        }
        return rows.map(PaneItem.meeting)
    }

    /// A day with a full Next: seven rows, the lines under them, and a
    /// clock with a chain still to choose.
    static let full = pane(
        .working,
        above: [.earlier(earlier), .happening(happening())],
        next: nextRows, lines: [looksDoneLine, openTasksLine, suggestedLine],
        below: [.priorities(priorities(suggesting: false)), .row(planRow)],
        clock: [
            .meeting(
                meeting(
                    "tomas", "14:20", "14:40", "Tomas", people: ["TV"],
                    line: "Weekly 1:1. Tomas has asked twice for this slot to stop clashing with two other meetings."))
        ] + chain(toChoose: true) + [
            .row(
                Row(
                    id: "r-evening", glyph: .routine, title: "Evening medication", line: "4 items", state: .next,
                    trailing: .tick(emptyTick("r-evening")), body: .routine(RoutineCard(items: [], done: nil, skip: nil)), time: "21:00"))
        ])

    /// A day where nothing needs the owner: no name over an empty Next, and
    /// one line for the three tasks that are open.
    static let quiet = pane(
        .working,
        above: [.earlier(EarlierPresentation(count: "6 tasks and 2 routines done", entries: []))], empty: "Nothing needs you now",
        lines: [DayLine(id: "opentasks", glyph: .task, title: "All open tasks, 3", opens: .page(.openTasks))],
        below: [.priorities(prioritiesAtRest)],
        clock: [.meeting(meeting("viktor", "14:40", "15:00", "Viktor", people: ["VL"], line: "Weekly 1:1", project: lantern))])

    // MARK: Every open task

    static func openRow(_ id: String, _ title: String, _ line: String? = nil, flag: Flag? = nil, pill: Pill? = nil, context: String? = nil) -> OpenTasksPage.Row
    {
        OpenTasksPage.Row(id: id, title: title, line: line, context: context, pill: pill, stripe: Stripe(flag), tick: emptyTick(id))
    }

    static func openFilter(_ chosen: OpenTasksFilter) -> Door {
        let counts: [OpenTasksFilter: String] = [.all: "12", .waiting: "1", .flagged: "6", .none: "3", .closed: "1"]
        return Door(
            id: "show", label: "Show", value: chosen.name,
            options: OptionList(
                .round,
                OpenTasksFilter.allCases.map { filter in
                    OptionRow(
                        id: filter.rawValue, name: filter.name, selected: filter == chosen, count: counts[filter],
                        command: .filter(.openTasks(filter)))
                }))
    }

    static let openTasksPage = OpenTasksPage(
        filter: openFilter(.all),
        groups: [
            OpenTasksPage.Group(
                id: "api", tile: tile("EA"), name: "External API reliability", stripe: Stripe(.high), opens: .project("api"),
                rows: [
                    openRow("o1", "Verify the safety vendor endpoint claims", "Was due Mon 16 Nov", flag: .high),
                    openRow("o2", "Reply to Ingrid about the status page wording", "Ingrid asked Mon 16 Nov 17:05"),
                    openRow("o3", "Write the rollback runbook for the gateway"), openRow("o4", "Add a canary to the release pipeline", flag: .medium),
                ]),
            OpenTasksPage.Group(
                id: "kitchen", tile: tile("KR"), name: "Home › Kitchen renovation", stripe: Stripe(.low), opens: .project("kitchen"),
                rows: [openRow("o5", "Choose the splashback tiles"), openRow("o6", "Measure for the extractor hood", "Due Tue 24 Nov")]),
            OpenTasksPage.Group(
                id: "bastion", tile: tile("BA"), name: "Bastion", opens: .project("bastion"),
                rows: [
                    openRow(
                        "o7", "Read Henrik's Bastion proposal and write down what would have to change before it could be rolled out", "On today's plan",
                        flag: .medium),
                    openRow("o8", "Retire the old bastion host", "Comes back Mon 23 Nov"),
                ]),
            OpenTasksPage.Group(
                id: OpenTasksPage.noProject, tile: nil, name: "On no project",
                rows: [
                    openRow("o9", "Return the library books", "Was due Fri 13 Nov"), openRow("o10", "Sort the camera roll"),
                    openRow("o11", "Scan page two", context: "In Renew the passport"),
                ]),
            OpenTasksPage.Group(
                id: "move", tile: tile("OM"), name: "Office move", pill: Pill(.neutral, "Closed"), opens: .project("move"),
                rows: [openRow("o12", "Return the spare office keys")]),
        ])
}
