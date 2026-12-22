import Foundation
import SubstrateScreens
import TodayCore

/// Presentation values made by hand from the mock-up's invented day, for
/// drawing the views before, and beside, the core's own fixtures: every
/// name, message and dose here is made up. They hold the states the design
/// guide draws that one day at one time does not reach.
enum HandScenes {
    // MARK: Marks

    static func tile(_ initials: String, suggested: Bool = false) -> Tile { Tile(initials: initials, hue: 210, suggested: suggested) }
    static func badge(_ initials: String) -> Badge { Badge(initials: initials, hue: 200) }
    static func project(_ id: String, _ name: String, _ initials: String) -> ProjectChip {
        ProjectChip(id: id, name: name, tile: tile(initials))
    }
    static let security = project("security", "Security hardening", "SH")
    static let lantern = project("lantern", "Lantern", "LA")
    static let bastion = project("bastion", "Bastion", "BA")

    static func option(
        _ id: String, _ name: String, _ line: String? = nil, selected: Bool = false, suggested: Bool = false, reason: String? = nil,
        stripe: Stripe? = nil, icon: Icon? = nil
    ) -> OptionRow {
        OptionRow(
            id: id, name: name, line: line, selected: selected, suggested: suggested, reason: reason, stripe: stripe, icon: icon,
            command: .refresh)
    }

    static func flags(chosen: Flag?, suggested: Flag? = nil, reason: String? = nil) -> OptionList {
        OptionList(
            .round,
            Flag.allCases.map { flag in
                option(
                    flag.rawValue, flag.word, "After what is flagged above it.", selected: chosen == flag, suggested: suggested == flag,
                    reason: suggested == flag ? reason : nil, stripe: Stripe(flag))
            })
    }

    static func flagControl(_ flag: Flag?, suggested: Flag? = nil, open: Bool = false) -> FlagControl {
        FlagControl(
            stripe: Stripe(suggested ?? flag, suggested: suggested != nil && flag == nil), word: flag?.word ?? "No flag yet",
            options: flags(chosen: flag, suggested: suggested, reason: "The review is due before Monday."),
            notes: open ? ["The order follows when you close this."] : [], open: open)
    }

    // MARK: The bar and the priorities

    static let bar = BarPresentation(date: "Thursday 19 November", dateShort: "Thu 19 Nov")

    /// The line at the head of the list of projects that opens the
    /// priorities, as the core makes it: how many projects are flagged
    /// after its name, and the assistant's mark where it suggests a change.
    static func prioritiesLine(_ flagged: Int, suggests: Bool = false) -> DayLine {
        DayLine(
            id: "priorities", glyph: suggests ? .moss : .edit, title: flagged > 0 ? "Priorities, \(flagged)" : "Priorities",
            hint: suggests ? "Moss suggests a change. It opens the page where they are set, and nothing changes until you choose." : nil,
            opens: .page(.priorities))
    }

    // MARK: Parts of the day

    // MARK: Updates

    /// One thing that came in, as an opened row of updates lists it.
    static func update(
        _ id: String, _ time: String, _ text: String, source: String? = "Slack, #security-ops.", read: Bool = false, day: String? = nil,
        links: [SourceLink] = HandScenes.links
    ) -> UpdateItem {
        UpdateItem(id: id, time: time, day: day, text: text, source: source, read: read, links: links)
    }

    /// One project's updates as a row: its first item is what the closed row shows.
    static func updateRow(
        _ id: String, _ initials: String?, _ name: String, flag: Flag? = nil, end: UpdateRow.End? = nil, when: String? = nil, read: Bool = false,
        items all: [UpdateItem], decision: UpdateDecision? = nil
    ) -> UpdateRow {
        // As the core lists them: three, then the item a decision stands under where it is not one of them, and
        // the rest earlier.
        var items = Array(all.prefix(3))
        var earlier = Array(all.dropFirst(3))
        if let under = decision?.under, let index = earlier.firstIndex(where: { $0.id == under }) { items.append(earlier.remove(at: index)) }
        return UpdateRow(
            id: id, tile: initials.map { tile($0) }, name: name, stripe: Stripe(flag), end: end, when: when ?? all[0].time, read: read,
            items: items, earlier: earlier, decision: decision,
            gotIt: read || all.allSatisfy({ $0.pill != nil }) ? nil : ButtonPresentation("Got it", role: .primary, command: .gotIt(project: id)),
            open: initials == nil ? nil : ButtonPresentation("Open the project", role: .quiet, opens: .project(id)))
    }

    /// Whether a project's updates are the owner's to take. Under an item and with no question it is that
    /// item's own: the digest's reason is the item's sentence. Under none it is the project's, with its
    /// reason said, and stands after the row's items.
    static func whose(
        _ item: String?, project: String, on name: String, taking text: String, chosen: String? = nil
    ) -> UpdateDecision {
        UpdateDecision(
            under: item, question: item == nil ? "Nobody has these in the sources checked. Are they yours?" : nil,
            options: OptionList(
                .round,
                [
                    OptionRow(
                        id: "take", name: "Take it", line: "A task on \(name): \(text)", selected: chosen == "take",
                        command: .answerNight(project: project, option: "take")),
                    OptionRow(
                        id: "no", name: "Not mine", line: "Nothing is made. It stays in the timeline as what happened.", selected: chosen == "no",
                        command: .answerNight(project: project, option: "no")),
                ]), chosen: chosen == nil ? nil : "Chosen.")
    }

    static let vigilFiled = "Vigil filed over 90 cluster findings in one minute. None is triaged in the sources checked."

    /// Security hardening: three new things, and they may be the owner's.
    static func securityUpdates(name: String = "Security hardening", chosen: String? = nil) -> UpdateRow {
        updateRow(
            "security", "SH", name, flag: .high, end: chosen == nil ? .pill(Pill(.caution, "Yours?")) : .count("3 new"),
            items: [
                update(
                    "s3", "11:12", "Kenji replied: the VMs can stay stopped until Monday.",
                    source: "Slack, direct message. It answers what you asked at 09:20."),
                update("s2", "09:34", "Ned closed nine of the 26 noisy alert tickets.", source: "Linear.", links: [links[1]]),
                update("s1", "02:03", vigilFiled),
            ],
            decision: whose(nil, project: "security", on: name, taking: "Kenji replied: the VMs can stay stopped until Monday.", chosen: chosen))
    }

    static let drainList = "Northfield asked for a list of nodes to be drained for a cable swap."

    /// Northfield bring-up: one new thing, and a question that is an older item's own sentence. That item is
    /// read, and is listed last all the same, dimmed, with the options under it.
    static func northfieldUpdates(chosen: String? = nil) -> UpdateRow {
        updateRow(
            "northfield", "NB", "Northfield bring-up", end: chosen == nil ? .pill(Pill(.caution, "Yours?")) : nil,
            items: [
                update("n2", "10:40", "Stefan asked when the cable swap can start.", source: "Slack, #northfield."),
                update("n1", "04:17", drainList, source: "Slack, #northfield.", read: true),
            ],
            decision: whose("n1", project: "northfield", on: "Northfield bring-up", taking: drainList, chosen: chosen))
    }

    /// External API reliability: four new things overnight, the newest first.
    static let apiUpdates = updateRow(
        "api", "EA", "External API reliability", flag: .high, end: .count("4 new"),
        items: [
            update("a4", "04:05", "The on-call posted a first note: the cause is not known yet. Write-up by noon.", source: "Slack, #api-reliability."),
            update("a3", "03:47", "Rolled back. Errors back to normal.", source: "Slack, #api-alerts."),
            update("a2", "03:12", "The error rate rose to about one request in five. The alert fired.", source: "Slack, #api-alerts."),
            // Not read yet: the place alone, and the record as its one link.
            update("a1", "02:50", "A release went out.", source: "GitHub.", links: [links[1]]),
        ])

    /// External API reliability on a busy day: nine things, of which an opened row lists three and says
    /// "6 earlier". New, or read as the page lists it. With a question it is the fifth of them the question
    /// is about: that one is listed after the three with its options, and five are earlier.
    static func busyUpdates(read: Bool = false, asked: Bool = false) -> UpdateRow {
        let said: [(String, String, String, String)] = [
            ("b9", "11:20", "Wes posted the cause of both incidents: one config flag.", "Slack, #api-reliability."),
            ("b8", "10:45", "The write-up for last night's incident is posted.", "Slack, #api-reliability."),
            ("b7", "09:30", "The safety vendor published its endpoint claims.", "Slack, #api-reliability."),
            ("b6", "08:15", "A ticket asks for a second alert on the error rate.", "Linear."),
            ("b5", "07:40", "The vendor review was booked for Thursday 26 November.", "Google Calendar."),
            ("b4", "04:05", "The on-call posted a first note: the cause is not known yet. Write-up by noon.", "Slack, #api-reliability."),
            ("b3", "03:47", "Rolled back. Errors back to normal.", "Slack, #api-alerts."),
            ("b2", "03:12", "The error rate rose to about one request in five. The alert fired.", "Slack, #api-alerts."),
            ("b1", "02:50", "A release went out.", "GitHub."),
        ]
        return updateRow(
            "api", "EA", "External API reliability", flag: .high, end: read ? nil : asked ? .pill(Pill(.caution, "Yours?")) : .count("9 new"),
            read: read, items: said.map { update($0.0, $0.1, $0.2, source: $0.3, read: read, links: $0.3.hasPrefix("Slack") ? links : [links[1]]) },
            decision: asked ? whose("b5", project: "api", on: "External API reliability", taking: said[4].2) : nil)
    }

    /// What is on no project: one new thing, written from no record.
    static let unfiledUpdates = updateRow(
        "unfiled", nil, "On no project",
        items: [update("u1", "09:50", "The dentist confirmed Thursday at 08:30.", source: "Mail.", links: [])])

    /// Lantern, with something marked urgent that the assistant holds back: the first item of its row.
    static let lanternUrgent = updateRow(
        "lantern", "LA", "Lantern", flag: .high, end: .pill(.urgent), when: "16:23",
        items: [
            UpdateItem(
                id: "urgent-t-wei", time: "16:23", text: "Review the backend refactor before Wei goes away.",
                source: "Moss thinks it can wait. It is due on Friday and there is a gap today at 16:30.", pill: .urgent,
                marked: MarkedBlock(
                    id: "t-wei", by: "An automation marked it urgent at 16:22.",
                    options: OptionList(
                        .round,
                        [
                            option("take", "Take it now", "It becomes what cannot wait, and stands above everything else of the day."),
                            option("leave", "Leave it here", "It stays in Updates with the urgent pill.", suggested: true),
                            option("not", "Not urgent", "The urgent pill comes off and it is flagged Medium again."),
                        ]))),
            update("l2", "16:12", "Marcus thanked you for the list and asked one follow-up question.", source: "Slack, #lantern-dev."),
            update("l1", "09:10", "Callum accepted Friday at 16:30. The 17:20 slot is free.", source: "Google Calendar."),
        ])

    /// Hiring, read: what the page lists quiet, and opens to dimmed. Its older items are of the day before.
    static let hiringRead = updateRow(
        "hiring", "HI", "Hiring", flag: .medium, read: true,
        items: [
            update("h2", "10:15", "Grant's CV was updated before tonight's interview.", source: "Gmail.", read: true, links: [links[1]]),
            update("h1", "22:30", "Noor questioned one interview role as unapproved.", source: "Slack, #hiring-loop.", read: true, day: "Wed 18 Nov"),
        ])

    /// Updates as a part of the day: three rows, one that may be the owner's, one with several new things
    /// and one on no project; with something marked urgent that waits, its project's row first.
    static func updates(marked: Bool = false, long: Bool = false) -> UpdatesPresentation {
        let security = securityUpdates(name: long ? "Customer onboarding and partner integrations" : "Security hardening")
        return UpdatesPresentation(
            door: ButtonPresentation(marked ? "All updates, 10" : "All updates, 8", role: .quiet, opens: .updates),
            rows: marked ? [lanternUrgent, security, apiUpdates] : [security, apiUpdates, unfiledUpdates])
    }

    /// Everything was read: the part is its head alone.
    static let updatesRead = UpdatesPresentation(door: ButtonPresentation("All updates", role: .quiet, opens: .updates))

    /// The page of every update: the three groups, a source that has not synced, a project that is read, the
    /// ones that had nothing, and "Got it, all read".
    static let updatesPage = UpdatesPage(
        coverage: "Since Wed 18 Nov 18:40.", stale: StaleNote("The chat bridge has not synced since Mon 16 Nov."),
        groups: [
            UpdatesPage.Group(id: "mine", label: "Yours to decide", rows: [securityUpdates(), northfieldUpdates()]),
            UpdatesPage.Group(id: "priorities", label: "On your priorities", rows: [lanternUrgent, apiUpdates, hiringRead]),
            UpdatesPage.Group(id: "rest", label: "The rest", rows: [unfiledUpdates]),
        ],
        quiet: "Three had nothing: EU AI Act, Tally and Home.",
        gotIt: ButtonPresentation("Got it, all read", role: .primary, wide: true, command: .readUpdates))

    /// The same page once all of it is read.
    static let updatesPageRead = UpdatesPage(
        coverage: "Since Wed 18 Nov 18:40.",
        groups: [UpdatesPage.Group(id: "priorities", label: "On your priorities", rows: [hiringRead])], read: "Read at 08:27.")

    /// A thing finished today, as "Earlier today" holds it: closed, crossed
    /// out, with a filled tick that takes it back.
    static func doneRow(_ id: String, _ glyph: Glyph, _ title: String, _ line: String, flag: Flag? = nil) -> Row {
        Row(
            id: id, glyph: glyph, title: title, line: line, stripe: Stripe(flag), state: .done,
            trailing: .tick(
                ButtonPresentation(
                    glyph == .task ? "Open again" : "Take it back", glyph: .done, iconOnly: true, role: .primary,
                    command: glyph == .task ? .reopen(id) : .unlogRow(id))),
            body: glyph == .task ? .task(TaskCard(id: id, said: line)) : .routine(RoutineCard(items: [], done: nil, skip: nil, said: line)))
    }

    static let earlier = EarlierPresentation(
        count: "1 task and 1 routine done",
        entries: [
            .row(doneRow("r-morning", .routine, "Morning medication", "Taken at 07:33")),
            .row(doneRow("r-skin", .routine, "Morning skincare", "Skipped at 07:40")),
            .line(
                EarlierPresentation.Line(
                    id: "e2", time: "08:38", text: "Thirteen suggested tasks answered.", button: ButtonPresentation("Open", role: .quiet, command: .refresh)
                )),
            .row(doneRow("t-vendor", .task, "Verify the safety vendor endpoint claims", "Done at 10:40", flag: .high)),
        ])

    static func moss(_ about: String, asks: [String], exchanges: [AnswerCard] = []) -> MossBox {
        MossBox(
            subject: .task("t-vigil"), title: "Ask Moss about \(about)",
            asks: asks.map { ButtonPresentation($0, command: .ask(.task("t-vigil"), $0)) }, exchanges: exchanges,
            placeholder: "Ask or tell Moss about \(about)")
    }

    static let whenDoor = Door(
        id: "when", label: "When", value: "Today, where it is",
        options: OptionList(
            .round,
            [
                option("today", "Today, where it is", selected: true), option("gap", "The 16:30 gap", "After Henrik."),
                option("tonight", "Tonight, 20:30"), option("friday", "Fri 20 Nov", suggested: true, reason: "Friday is free until 14:00."),
                option("next", "Mon 23 Nov"),
            ]))

    static func flagDoor(_ flag: Flag?) -> Door {
        Door(id: "flag", label: "Flag", value: flag?.word ?? "No flag yet", stripe: Stripe(flag), options: flags(chosen: flag))
    }

    /// What a task was made from, as its two buttons: the place it was said, and the record.
    static let links = [
        SourceLink(id: "source", title: "Slack", label: "Open in Slack", url: "https://example.slack.com/archives/C0EXAMPLE/p1700000000000100"),
        SourceLink(id: "record", title: "Record", label: "Open the record in Substrate", url: "https://substrate.example.com/data/example/message/m1"),
    ]

    static let vigilCard: TaskCard = {
        var card = TaskCard(
            id: "t-vigil", chips: Chips(project: security), doors: [flagDoor(.high), whenDoor],
            moss: moss("the Vigil triage", asks: ["Who else could take this?"]))
        card.links = links
        return card
    }()

    static func taskRow(_ id: String, _ title: String, _ line: String?, flag: Flag?, state: Row.State, chips: Chips = .none, suggested: Bool = false) -> Row {
        // A suggested task is a task's row with the assistant's mark for its glyph: its tick answers it "Done".
        Row(
            id: id, glyph: suggested ? .moss : .task, title: title, line: line, stripe: Stripe(flag, suggested: suggested), state: state,
            trailing: .tick(
                ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .secondary, command: .done(id))),
            body: .task(
                TaskCard(
                    id: id, chips: chips, doors: [flagDoor(flag), whenDoor],
                    moss: moss("this task", asks: ["Who else could take this?"]))))
    }

    static func meeting(
        _ id: String, _ start: String, _ end: String, _ title: String, people: [String], line: String?, until: String? = nil,
        leads: Bool = false, attendance: String? = nil, project: ProjectChip? = nil, off: Bool = false
    ) -> MeetingRow {
        MeetingRow(
            id: id, start: start, end: end, title: title, people: people.map(badge), attendance: attendance, line: line, until: until,
            leads: leads, off: off, project: project,
            card: MeetingCard(
                meta: "One to one, Google Meet, 20 min",
                chips: Chips(project: project, people: [PersonChip(id: "tomas", label: title, badge: badge(people.first ?? "TV"))]),
                purpose: "Weekly 1:1. Tomas has asked twice for this slot to stop clashing with two other meetings.",
                related: related(id),
                raise: ["Tomas sent core PR 4127 with no words. It reads as a review request.", "The vendor tooling thread."],
                invite: [
                    SourceLink(id: "i0", title: "1:1 notes", label: "Open 1:1 notes", url: "https://docs.example.com/notes"),
                    SourceLink(
                        id: "i1", title: "Scale test results, second run", label: "Open Scale test results, second run", url: "https://docs.example.com/scale"),
                ],
                betweenTitle: "Open between you and Tomas",
                between: [
                    TaskLine(
                        id: "t-clash", title: "Fix the 1:1 clash with Tomas", line: "A suggestion, not answered yet", pill: .suggested,
                        stripe: Stripe(.medium, suggested: true), opens: .task("t-clash")),
                    TaskLine(id: "t-pr", title: "Review core PR 4127", line: "Today", opens: .task("t-pr")),
                ],
                held: held,
                checked: "Checked at 06:42.",
                join: leads ? ButtonPresentation("Join", glyph: .join, role: .primary, url: "https://example.com/meet") : nil,
                moss: MossBox(
                    subject: .meeting(id), title: "Moss, about \(title)",
                    asks: [ButtonPresentation("What is open with \(title)?", command: .ask(.meeting(id), "What is open?"))],
                    placeholder: "Ask or tell Moss about this meeting")))
    }

    /// What bears on a meeting: where it was arranged, an earlier one that
    /// is a guess, and a task, each with "Not related".
    static func related(_ meeting: String) -> [MeetingCard.Related] {
        func remove(_ link: String) -> ButtonPresentation {
            ButtonPresentation("Not related", role: .quiet, command: .notRelated(meeting: meeting, link: link))
        }
        return [
            MeetingCard.Related(
                id: "l-arranged", pill: Pill(.neutral, "Arranged here"), title: "Direct messages with Tomas Varga", date: "Wed 18 Nov",
                quote: "Can this slot stop clashing with the other two? It is the second time I ask.",
                why: "Tomas asked for this slot to move, and you answered that you were fixing it.",
                links: [SourceLink(id: "source", title: "Slack", label: "Open in Slack", url: "https://example.slack.com/archives/D0/p1")],
                remove: remove("l-arranged")),
            MeetingCard.Related(
                id: "l-previous", pill: Pill(.neutral, "Previous occurrence"), inferred: Pill(.caution, "Inferred"), title: "Tomas, a transcript",
                date: "Thu 12 Nov", quote: "Let us pick the vendor tooling thread up together next week.",
                why: "The last 1:1 ended on a thread the two of you meant to pick up.",
                links: [SourceLink(id: "record", title: "Record", label: "Open the record in Substrate", url: "https://substrate.example.com/data/x")],
                remove: remove("l-previous")),
            MeetingCard.Related(
                id: "l-task", pill: Pill(.neutral, "Your task"), title: "Fix the 1:1 clash with Tomas", date: "Wed 18 Nov",
                why: "You said you would fix the clash before this meeting.",
                page: ButtonPresentation("Open the task", role: .quiet, opens: .task("t-clash")), remove: remove("l-task")),
        ]
    }

    /// What only names someone in a meeting: one closed line, which opens to them.
    static let held = MeetingCard.Held(
        line: "Four other open items name someone here and are not about this meeting.",
        tasks: [
            TaskLine(id: "t-offsite", title: "Send Tomas the offsite dates", line: "Comes back Wed 25 Nov", opens: .task("t-offsite")),
            TaskLine(id: "t-budget", title: "Go through the tooling budget with Tomas", line: "Comes back Mon 30 Nov", opens: .task("t-budget")),
        ], more: "Two more are not listed.")

    static let overlapCard = OverlapCard(
        id: "o-1500", name: "The 15:00 overlap", text: "Henrik and Karim both start at 15:00.", pill: Pill(.neutral, "Chosen"),
        options: OptionList(
            .round,
            [
                option(
                    "henrik", "Henrik at 15:00, and ask Karim for 16:30", "A message to Karim, asking for 16:30, which is free on your calendar.",
                    selected: true, suggested: true, reason: "Henrik's proposal is waiting for your view."),
                option("karim", "Karim at 15:00, and ask Henrik for 16:30"), option("both", "Both: Henrik until 15:20, then Karim"),
            ]),
        chosen: "Chosen at 08:44.",
        ready: ReadyMessage(
            id: "m-karim", heading: "Sent to Karim", text: "Karim, could we move today's 1:1 to 16:30? I have a clash at 15:00.", send: nil,
            note: "Sent at 08:44. No answer yet, so both are still at 15:00.", sent: true))

    /// Two meetings that share time, as the two tied lines of the day:
    /// chosen (the second is struck through), or still to choose.
    static func tied(toChoose: Bool = false) -> [PaneItem] {
        var card = overlapCard
        if toChoose {
            card.pill = Pill(.caution, "To choose")
            card.options.rows = card.options.rows.map { row in
                var row = row
                row.selected = false
                return row
            }
            card.chosen = nil
            card.ready = nil
        }
        var first = meeting(
            "henrik", "15:00", "15:30", "Henrik", people: ["HA"], line: toChoose ? nil : "Weekly 1:1. Henrik will want your view on the proposal.",
            attendance: toChoose ? nil : "Going.", project: toChoose ? nil : bastion)
        var second = meeting("karim", "15:00", "15:30", "Karim", people: ["KS"], line: nil, attendance: toChoose ? nil : "Not going.", off: !toChoose)
        first.card.overlap = card
        second.card.overlap = card
        first.tie = MeetingTie(id: "o-1500", other: "karim", second: false, toChoose: toChoose)
        second.tie = MeetingTie(id: "o-1500", other: "henrik", second: true, toChoose: toChoose, ask: toChoose ? "These two overlap. Choose one." : nil)
        return [.meeting(first), .meeting(second)]
    }

    // MARK: Scenes

    /// The door on Next's head, as the core makes it: every open task, and how many there are.
    static func door(_ open: Int) -> ButtonPresentation { ButtonPresentation("All tasks, \(open)", role: .quiet, opens: .openTasks) }

    /// The door on Today's head once the plan is saved, as the core makes it: the way back into the plan.
    static let planDoor = ButtonPresentation("Plan", role: .quiet, opens: .plan, said: "Today's plan")

    /// A hand-made day, in its parts, in the order drawn: what stands
    /// above the named parts, Updates, Next with its lines, and Today's
    /// lines (what yesterday left, what is done today, then the timeline).
    /// - Parameters:
    ///   - updates: what came in, as its part; nil is a day on which
    ///     nothing did, and no part.
    ///   - plan: "Plan the day", Next's first row while the plan is not
    ///     saved. Without it the plan is saved, and Today's head has the
    ///     door to it.
    ///   - open: how many tasks are open, which the door on Next's head
    ///     says; nil is a day with none, and no door.
    static func pane(
        _ ground: Ground, above: [PaneItem] = [], updates: UpdatesPresentation? = nil, plan: Row? = nil, next: [NextRow] = [],
        empty: String? = nil, lines: [DayLine] = [], today: [PaneItem] = [], answer: AnswerCard? = nil, open: Int? = 80
    ) -> PanePresentation {
        PanePresentation(
            bar: bar, above: above, next: NextPresentation(door: open.map(door), plan: plan, rows: next, empty: empty, lines: lines),
            today: TodayPart(door: plan == nil ? planDoor : nil, items: today), ground: ground, answer: answer, updates: updates)
    }

    /// A thing of Next: a task's row whose line is why it is there, with
    /// the project it is on and its first step, which a closed row draws
    /// no button for.
    static func next(_ rule: NextRule, _ row: Row, step: FirstStep? = nil, project: ProjectChip? = nil) -> NextRow {
        var row = row
        if let step { row.step = step }
        row.project = project
        return NextRow(rule: rule, row: row)
    }

    /// What a long press on a suggested task's row offers, as the core says it.
    static func suggestedMenu(_ id: String, _ title: String) -> [ButtonPresentation] {
        let entries: [(String, TodayCommand)] = [
            ("Done", .done(id)), ("Won't do", .row(task: id, .wontDo)), ("Bad suggestion", .row(task: id, .bad)),
            ("Not mine", .row(task: id, .notMine)),
        ]
        return entries.map { ButtonPresentation($0.0, role: .quiet, command: $0.1, said: "\($0.0): \(title)") }
    }

    /// What a long press on an open task's row offers.
    static func taskMenu(_ id: String, _ title: String) -> [ButtonPresentation] {
        [("Done", TodayCommand.done(id)), ("Won't do", .row(task: id, .wontDo))].map {
            ButtonPresentation($0.0, role: .quiet, command: $0.1, said: "\($0.0): \(title)")
        }
    }

    /// 11:30: work in hand.
    static func focus(marked: Bool = false, answer: AnswerCard? = nil) -> PanePresentation {
        pane(
            .working,
            updates: updates(marked: marked),
            next: [
                next(
                    .due,
                    Row(
                        id: "t-vigil", glyph: .task, title: "Triage the Vigil findings and review the four lockdown PRs", line: "Was due Wed 18 Nov",
                        stripe: Stripe(.high), state: .next,
                        trailing: .tick(ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .secondary, command: .done("t-vigil"))),
                        body: .task(vigilCard))),
                next(
                    .planned,
                    taskRow("t-it", "File the IT ticket for the stopped VMs", "On today's plan", flag: .high, state: .next, chips: Chips(project: security))),
                next(
                    .waiting,
                    taskRow(
                        "t-marcus", "Go through Marcus's list of alert gaps", "Marcus is waiting since Tue 17 Nov", flag: .medium, state: .next,
                        chips: Chips(project: lantern, people: [PersonChip(id: "marcus", label: "for Marcus", badge: badge("MB"))]), suggested: true),
                    step: .open(links[0])),
            ],
            lines: [looksDoneLine],
            today: [
                .earlier(earlier),
                .row(
                    Row(
                        id: "r-walk", glyph: .routine, title: "Walk", line: "20 minutes, after lunch", state: .next,
                        trailing: .tick(ButtonPresentation("Done", glyph: .done, iconOnly: true, command: .log(row: "r-walk", done: true))),
                        body: .routine(
                            RoutineCard(
                                items: [], done: ButtonPresentation("Done", role: .primary, wide: true, command: .log(row: "r-walk", done: true)),
                                skip: ButtonPresentation("Skip", role: .quiet, command: .log(row: "r-walk", done: false)))),
                        time: "13:30")),
                .meeting(
                    meeting(
                        "tomas", "14:20", "14:40", "Tomas", people: ["TV"],
                        line: "Weekly 1:1. Tomas has asked twice for this slot to stop clashing with two other meetings.")),
                .meeting(meeting("viktor", "14:40", "15:00", "Viktor", people: ["VL"], line: "Weekly 1:1", project: lantern)),
            ] + tied() + [
                .meeting(meeting("cloud", "21:00", "21:30", "Cloud standup", people: ["CR", "MB", "WZ"], line: "Moved to Friday", off: true)),
                .row(
                    Row(
                        id: "wrap", glyph: .night, title: "Close the day", line: "What got done, what carries over, and what is first tomorrow",
                        state: .next, body: .wrap(wrap))),
            ],
            answer: answer)
    }

    /// One item of a medication group, open with its tick or taken.
    static func dose(_ id: String, _ name: String, _ detail: String, taken: String? = nil) -> RoutineCard.Item {
        RoutineCard.Item(
            id: id, name: name, detail: detail, logged: taken.map { "Taken at \($0)." },
            tick: taken == nil
                ? ButtonPresentation("Taken", glyph: .done, iconOnly: true, role: .secondary, command: .logOccurrence(id, done: true))
                : ButtonPresentation("Undo", glyph: .done, iconOnly: true, role: .primary, command: .unlog(id)))
    }

    /// The morning's group of medication: a line of Today's timeline at
    /// its time, which opens to its items.
    static let morningRoutine = Row(
        id: "r-morning", glyph: .routine, title: "Morning medication", line: "5 items", state: .next,
        trailing: .tick(ButtonPresentation("All taken", glyph: .done, iconOnly: true, role: .secondary, command: .log(row: "r-morning", done: true))),
        body: .routine(
            RoutineCard(
                items: [
                    dose("o1", "Vitamin D", "1,000 IU", taken: "07:02"), dose("o2", "Magnesium", "200 mg"),
                    dose("o3", "Omega-3", "1 capsule"), dose("o4", "Zinc", "15 mg"), dose("o5", "Probiotic", "1 capsule"),
                ],
                done: ButtonPresentation("All taken", role: .primary, wide: true, command: .log(row: "r-morning", done: true)),
                skip: ButtonPresentation("Skip", role: .quiet, command: .log(row: "r-morning", done: false)),
                notLogged: "Not logged since Sat 17 Oct.")),
        time: "07:30")

    /// 07:05: waking. The plan is not saved yet, so its row leads Next.
    static let wake = pane(
        .waking,
        updates: updates(),
        plan: planTheDay,
        next: [
            next(
                .due,
                taskRow(
                    "t-vendor", "Verify the safety vendor endpoint claims", "Was due Wed 18 Nov", flag: .high, state: .next, chips: Chips(project: security))),
            // Here for its flag alone: its stripe says so, and it has no reason line.
            next(.flagged, taskRow("t-vigil", "Triage the Vigil findings and review the four lockdown PRs", nil, flag: .high, state: .next)),
        ],
        today: [
            .row(
                Row(
                    id: "y-b12", glyph: .routine, title: "Not logged yesterday", line: "Vitamin B12", state: .next,
                    body: .yesterday(
                        YesterdayCard(
                            items: [
                                YesterdayCard.Item(
                                    id: "y-b12", glyph: .routine, title: "Vitamin B12", text: "It was due yesterday at 07:30. Not logged.",
                                    options: OptionList(
                                        .round,
                                        [
                                            option("took", "Took it yesterday", "Logged for yesterday."),
                                            option("skipped", "Skipped", "Logged as skipped."),
                                        ]))
                            ])))),
            .row(morningRoutine),
            .row(
                Row(
                    id: "r-skin", glyph: .routine, title: "Skincare", line: "5 steps", state: .next,
                    trailing: .tick(ButtonPresentation("Done", glyph: .done, iconOnly: true, command: .log(row: "r-skin", done: true))),
                    body: .routine(
                        RoutineCard(
                            items: [
                                RoutineCard.Item(id: "s1", name: "Cleanser", logged: "Done at 07:31"), RoutineCard.Item(id: "s2", name: "Toner"),
                                RoutineCard.Item(id: "s3", name: "Sunscreen", detail: "SPF 50"),
                            ],
                            done: ButtonPresentation("Done", role: .primary, wide: true, command: .log(row: "r-skin", done: true)),
                            skip: ButtonPresentation("Skip", role: .quiet, command: .log(row: "r-skin", done: false)))),
                    time: "07:35")),
            .meeting(meeting("physio", "08:00", "08:30", "Physiotherapy call", people: ["DW"], line: "The booking came with no agenda", until: "in 55 min")),
        ])

    /// - Parameter project: nil inside a project's group, whose header names it.
    static func suggestedItem(
        _ id: String, _ title: String, origin: String, quote: String?, fade: Int = 0, pick: SuggestedAnswer = .task, own: Bool = false,
        objection: Bool = false, project: ProjectChip? = security, people: [PersonChip] = [], proof: String? = nil, waiting: String? = nil
    ) -> SuggestedItem {
        var item = suggestedItem(
            id, title, origin: origin, quote: quote, fade: fade, pick: pick, own: own, objection: objection, project: project, people: people)
        // Drawn alone it has no "Keep as a task" to say why under, and says it by itself.
        if own { item.reason = "You said in the morning." }
        item.proof = proof
        item.waiting = waiting
        return item
    }

    static func suggestedItem(
        _ id: String, _ title: String, origin: String, quote: String?, fade: Int, pick: SuggestedAnswer, own: Bool, objection: Bool,
        project: ProjectChip?, people: [PersonChip]
    ) -> SuggestedItem {
        // Drawn alone it has no "Keep as a task", which is the pick where none is said: nothing is chosen there then.
        let chosen = !own || pick != .task
        let kept = option(
            "task", "Keep as a task", "For today, flagged High.", selected: pick == .task, suggested: true, reason: "You said in the morning.")
        return SuggestedItem(
            id: id, title: title, origin: origin, quote: quote,
            fade: SuggestedItem.Fade(
                level: fade,
                label: fade == 0 ? "" : fade == 1 ? "Starts to fade tomorrow." : "Over a week with nothing new. It is gone tonight unless you answer."),
            chips: Chips(project: project, people: people),
            options: OptionList(
                .round,
                (own ? [] : [kept]) + [
                    option("done", "Done", "Closed. Nothing more is asked.", selected: pick == .done),
                    option("dismiss", "Won't do", "Closed as not done.", selected: pick == .dismiss),
                    option("notmine", "Not mine", "Won't do. Kept, so Moss suggests better.", selected: pick == .notMine),
                    option("other", "Bad suggestion", selected: pick == .other),
                ]),
            other: pick == .other
                ? SuggestedItem.Other(placeholder: "What is wrong, or what to do instead", note: "Kept, so Moss suggests better.")
                : nil,
            objection: objection
                ? SuggestedItem.Objection(line: "Marcus asked twice, and the list is on the agenda at 17:40.", note: "Moss says this once and leaves it.")
                : nil,
            save: own
                ? SaveRow(button: ButtonPresentation("Save", role: .primary, enabled: chosen, command: .saveSuggested([id], words: [:]))) : nil,
            pending: chosen)
    }

    /// A suggestion the owner answered in words, with the exchange that followed.
    static func toldItem(_ id: String, _ title: String, origin: String, words: String, answer: String?) -> SuggestedItem {
        SuggestedItem(
            id: id, title: title, origin: origin, fade: SuggestedItem.Fade(level: 0, label: ""), options: .empty, pending: false,
            told: SuggestedItem.Told(
                words: words,
                answer: AnswerCard(
                    id: "x-" + id, heading: "You said to Moss", question: words, text: answer ?? "", state: answer == nil ? .waiting : .done,
                    button: ButtonPresentation(answer == nil ? "Stop" : "Close", role: .quiet))))
    }

    /// A suggestion the assistant would drop: its option carries the
    /// Suggested pill and its reason, and no option is selected until the
    /// owner picks one (`pick`). What the reason rests on is under its
    /// chips.
    static func droppedItem(
        _ id: String, _ title: String, origin: String, answer: String, reason: String, evidence: SuggestedItem.Evidence?, project: ProjectChip?,
        pick: String? = nil
    ) -> SuggestedItem {
        var item = suggestedItem(id, title, origin: origin, quote: nil, project: project)
        item.options.rows = item.options.rows.map { row in
            var row = row
            row.selected = row.id == pick
            row.suggested = row.id == answer
            row.reason = row.id == answer ? reason : nil
            return row
        }
        item.evidence = evidence
        item.pending = pick != nil
        return item
    }

    /// A suggestion the assistant's check could not place: no option is
    /// selected or marked, and its reason is one quiet line of doubt.
    static let unsureItem: SuggestedItem = {
        var item = suggestedItem(
            "p-encryption", "Ask about the encryption question", origin: "Heard Tue 17 Nov 22:29, from a message.", quote: "I will ask, though")
        item.options.rows = item.options.rows.map { row in
            var row = row
            row.selected = false
            row.suggested = false
            row.reason = nil
            return row
        }
        item.doubt = "Moss is not sure: You said you would ask, and nothing since shows whether you did."
        item.pending = false
        return item
    }()

    /// A suggestion as a row of its page: nothing selected until the
    /// owner chooses (`pick`), with the row's own lines.
    static func row(_ item: SuggestedItem, asked: String, advised: String? = nil, pick: String? = nil) -> SuggestedItem {
        var item = item
        let names = ["task": "Keep as a task", "done": "Done", "dismiss": "Won't do", "notmine": "Not mine", "other": "Bad suggestion"]
        item.options.rows = item.options.rows.map { row in
            var row = row
            row.selected = row.id == pick
            return row
        }
        item.other = pick == "other" ? item.other : nil
        item.pending = pick != nil
        item.save = nil
        item.asked = asked
        item.advised = advised
        item.chosen = pick.flatMap { names[$0] }.map { "Your answer: \($0)" }
        // As the core makes a row of the page: a suggested task's row, with its project, its tick and its menu.
        item.project = item.chips.project
        if item.told == nil {
            item.tick = ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .secondary, command: .done(item.id), said: "Done: \(item.title)")
            item.menu = suggestedMenu(item.id, item.title)
        }
        return item
    }

    /// What the assistant would drop, as the page's last group: one a task
    /// already is, one a later message shows done, and one that is not the
    /// owner's, which the owner answered their own way.
    static let dropped = SuggestedPage.Group(
        id: "suggested:dropped", title: "Moss would drop", count: "3", closed: true,
        take: ButtonPresentation("Take Moss's answer for 2 of 3", role: .secondary, command: .suggestAdvised(["d-farid", "d-casey"])),
        items: [
            row(
                droppedItem(
                    "d-farid", "Answer Farid's question on PR 31", origin: "Heard Wed 11 Nov 10:00, from a message, with Farid.", answer: "dismiss",
                    reason: "It is the reply you already have as a task: the contributor on PR 31 is Farid.",
                    evidence: SuggestedItem.Evidence(
                        label: "You already have this as a task",
                        task: TaskLine(
                            id: "t-contrib", title: "Reply to a contributor on PR 31", line: "Today", stripe: Stripe(.low), opens: .task("t-contrib"))),
                    project: project("tally", "Tally", "TA")), asked: "Heard Wed 11 Nov 10:00, with Farid", advised: "Moss: won't do"),
            row(
                droppedItem(
                    "d-casey", "Answer Casey about renaming the account", origin: "Heard Wed 18 Nov 15:10, from a mail, with Casey.", answer: "done",
                    reason: "Marco finished the rename at 00:42 and told Casey.",
                    evidence: SuggestedItem.Evidence(
                        label: "What shows it is done",
                        links: [
                            SourceLink(id: "source", title: "Slack", label: "Open in Slack", url: "https://example.slack.com/archives/D0/p2"),
                            SourceLink(id: "record", title: "Record", label: "Open the record in Substrate", url: "https://substrate.example.com/data/y"),
                        ]), project: nil), asked: "Casey, Wed 18 Nov 15:10", advised: "Moss: done"),
            row(
                droppedItem(
                    "d-standup", "Join the platform standup", origin: "Heard Mon 16 Nov 09:02, from a transcript.", answer: "dismiss",
                    reason: "It was said to the room, and the standup is on your calendar already.", evidence: nil, project: security),
                asked: "Heard Mon 16 Nov 09:02", advised: "Moss: won't do", pick: "notmine"),
        ])

    /// The suggested tasks' page: someone is waiting for two, Moss would
    /// make a task of two more, one of them answered in the owner's words,
    /// and what it would drop is the last group, closed.
    static let suggestedPage = SuggestedPage(
        filter: Door(
            id: "project", label: "Show", value: "All projects",
            options: OptionList(
                .round,
                [
                    OptionRow(id: "all", name: "All projects", selected: true, count: "7", command: .filter(.suggested(project: nil))),
                    OptionRow(
                        id: "security", name: "Security hardening", icon: .tile(tile("SH")), count: "4", command: .filter(.suggested(project: "security"))),
                    OptionRow(id: "tally", name: "Tally", icon: .tile(tile("TA")), count: "1", command: .filter(.suggested(project: "tally"))),
                    OptionRow(id: "none", name: "On no project", count: "2", command: .filter(.suggested(project: "none"))),
                ])),
        hint: "Choose an answer on any row. Nothing is written until you save.",
        groups: [
            SuggestedPage.Group(
                id: "suggested:waiting", title: "Someone is waiting", count: "2",
                take: ButtonPresentation("Take Moss's answer for both", role: .secondary, command: .suggestAdvised(["p-marcus", "p-ticket"])),
                items: [
                    row(
                        suggestedItem(
                            "p-marcus", "Go through Marcus's list", origin: "Suggested Thu 22 Oct 17:00, with Marcus.", quote: "I will go over these tomorrow",
                            fade: 3, objection: true, project: nil), asked: "Marcus, Thu 22 Oct 16:00", advised: "Moss: keep as a task", pick: "dismiss"),
                    row(
                        suggestedItem(
                            "p-ticket", "File the IT ticket about permissions", origin: "Heard Wed 18 Nov 20:54, from a transcript.", quote: nil,
                            pick: .other, proof: "Let me file a ticket and talk to IT to see what is going on.",
                            waiting: "Hao is waiting since Wed 18 Nov"), asked: "Lena, Wed 18 Nov 20:54",
                        advised: "Moss: keep as a task"),
                ]),
            SuggestedPage.Group(
                id: "suggested:task", title: "Moss would make a task", count: "1",
                take: ButtonPresentation("Take Moss's answer", role: .secondary, command: .suggestAdvised(["p-kenji"])),
                items: [
                    row(
                        suggestedItem(
                            "p-kenji", "Sync with Kenji about the stopped VMs", origin: "Heard Wed 18 Nov 21:37, from a message, with Kenji.",
                            quote: "I will catch **Kenji** in the morning, we are in the same office"), asked: "Heard Wed 18 Nov 21:37, with Kenji"),
                    {
                        var told = toldItem(
                            "p-origin", "Ask about the encryption question", origin: "Heard Tue 17 Nov 22:29, from a message.",
                            words: "Henrik answered this in the review. Close it, and stop making tasks from that thread.",
                            answer: "I dismissed it. Henrik's answer is in the review notes from Wednesday.")
                        told.asked = "Heard Tue 17 Nov 22:29"
                        told.advised = "With Moss"
                        return told
                    }(),
                ]),
            SuggestedPage.Group(
                id: "suggested:unsure", title: "Moss is not sure", count: "1", items: [row(unsureItem, asked: "Heard Tue 17 Nov 22:29")]),
            dropped,
        ],
        save: SaveBar(
            line: "2 are closed as not done.",
            save: ButtonPresentation("Save 2 answers", role: .primary, wide: true, command: .saveSuggested(["p-marcus", "d-standup"], words: [:]))))

    /// "Plan the day", as it leads Next while the plan is not saved.
    static let planTheDay = Row(
        id: "plan", glyph: .plan, title: "Plan the day", line: "What is for today and how much each matters, one left from yesterday",
        state: .next, trailing: .page(.plan),
        body: .plan(
            PageRowCard(
                line: "It opens as a page, and nothing changes until you save.",
                open: ButtonPresentation("Open the plan", role: .primary, wide: true, opens: .plan))))

    /// 08:30: the plan is not saved yet, so its row leads Next, and the suggested tasks wait on a page of their own.
    static let gate = pane(
        .planning,
        plan: planTheDay,
        next: [
            next(
                .due,
                taskRow(
                    "t-vendor", "Verify the safety vendor endpoint claims", "Was due Wed 18 Nov", flag: .high, state: .next, chips: Chips(project: security))),
            next(
                .waiting,
                taskRow(
                    "t-marcus", "Go through Marcus's list of alert gaps", "Marcus is waiting since Tue 17 Nov", flag: .medium, state: .next,
                    chips: Chips(project: lantern), suggested: true), step: .open(links[0])),
        ],
        today: [.earlier(EarlierPresentation(count: "5 tasks and 2 routines done", entries: []))])

    static func urgent(unchecked: Bool = false, chosen: Bool = false) -> UrgentCard {
        UrgentCard(
            id: "t-api", setBy: unchecked ? "A rule on the on-call tool marked it at 11:38." : "The on-call paged you at 11:38.",
            text: "Since 11:31 about one request in ten fails. The on-call has it, and asks whether to roll back this morning's release.",
            voices: unchecked ? [] : [UrgentCard.Voice(who: "Moss", says: "It is an incident on External API reliability, which is flagged High.")],
            unchecked: unchecked ? "Moss cannot be reached, so nobody has checked this." : nil,
            options: OptionList(
                .round,
                [
                    option("rollback", "Roll it back", "A message to the on-call. Nothing is sent until you press Send.", selected: chosen),
                    option("hold", "Hold, and let the on-call decide"), option("join", "Join the incident call"), option("not", "Not urgent"),
                ]),
            chosen: chosen ? "Chosen at 11:41." : nil,
            ready: chosen
                ? ReadyMessage(
                    id: "m-oncall", heading: "Ready to send to the on-call", text: "Roll back this morning's release. I am on the call in five minutes.",
                    send: ButtonPresentation("Send", glyph: .send, role: .primary, command: .send("m-oncall")), note: "Nothing is sent until you press Send.")
                : nil)
    }

    /// 11:40: something cannot wait, and stands above everything else of the day.
    static func interrupt(unchecked: Bool = false, chosen: Bool = false) -> PanePresentation {
        pane(
            .urgent,
            above: [
                .row(
                    Row(
                        id: "t-api", glyph: .urgent, title: "External API is failing again", state: .now,
                        body: .urgent(urgent(unchecked: unchecked, chosen: chosen))))
            ],
            updates: updates(),
            next: [
                next(
                    .due,
                    taskRow(
                        "t-vigil", "Triage the Vigil findings and review the four lockdown PRs", "Was due Wed 18 Nov", flag: .high, state: .next,
                        chips: Chips(project: security))),
                next(
                    .planned,
                    taskRow("t-it", "File the IT ticket for the stopped VMs", "On today's plan", flag: .high, state: .next, chips: Chips(project: security))),
            ],
            today: [.earlier(earlier)])
    }

    /// 14:12: a meeting is about to start, and stands above Next with Join, with what is owed at it directly
    /// above it.
    static let premeet: PanePresentation = {
        var tomas = meeting("tomas", "14:20", "14:40", "Tomas", people: ["TV"], line: nil, until: "in 8 min")
        tomas.step = .join("https://example.com/meet", meeting: "Tomas")
        return pane(
            .meeting,
            above: [
                // Owed at the meeting: the row Next would have held, directly above the meeting's line.
                .row(
                    taskRow(
                        "t-budget", "Bring the tooling budget numbers", "For your 14:20 with Tomas", flag: .medium, state: .next,
                        chips: Chips(project: lantern))),
                .meeting(tomas),
            ],
            updates: UpdatesPresentation(
                door: ButtonPresentation("All updates, 1", role: .quiet, opens: .updates),
                rows: [
                    updateRow(
                        "eu", "EU", "EU AI Act", flag: .high,
                        items: [update("e1", "13:05", "Two more people accepted your 19:30 call. Eight are coming.", source: "Google Calendar.")])
                ]),
            next: [
                next(
                    .due,
                    taskRow(
                        "t-vigil", "Triage the Vigil findings and review the four lockdown PRs", "Was due Wed 18 Nov", flag: .high, state: .next,
                        chips: Chips(project: security)))
            ],
            today: [
                .earlier(EarlierPresentation(count: "12 tasks and 3 routines done", entries: [])),
                .unfinished(
                    UnfinishedCard(
                        id: "u1", line: "The Vigil triage will not be finished before Viktor at 14:40. Where does it go?",
                        left: "Where you left it, 13:55: findings sorted to OPS-2041. PR 3 of 4 is half read.",
                        options: OptionList(
                            .round,
                            [
                                option("gap", "The 16:30 gap", "After Henrik.", suggested: true, reason: "It is the first gap long enough to finish the PRs."),
                                option("tonight", "Tonight, 20:30"), option("friday", "Friday morning"),
                            ]),
                        project: security)),
                .meeting(meeting("viktor", "14:40", "15:00", "Viktor", people: ["VL"], line: "Weekly 1:1", project: lantern)),
            ])
    }()

    static let wrap = WrapCard(
        done: [
            WrapCard.Done(id: "d1", title: "Verify the safety vendor endpoint claims", time: "10:40", done: true, stripe: Stripe(.high)),
            WrapCard.Done(id: "d2", title: "Triage the Vigil findings", time: "open", done: false, stripe: Stripe(.high)),
        ],
        others: "6 tasks done today",
        suggested: "Twelve kept as tasks and one won't do.",
        moved: [WrapCard.Titled(id: "m1", title: "Read the incident write-up", line: "To the 16:30 gap, at 14:05")],
        carry: [
            WrapCard.Carry(
                id: "c1", title: "Triage the Vigil findings and review the four lockdown PRs", why: "Two of four PRs are read",
                options: OptionList(
                    .round,
                    [
                        option(
                            "tomorrow", "Tomorrow, Fri 20 Nov", "It carries to tomorrow.", selected: true, suggested: true,
                            reason: "Friday is free until 14:00."),
                        option("nextweek", "Next week, Mon 23 Nov", "It leaves this week and comes back on Monday."),
                        option("drop", "Won't do", "Closed as not done."),
                    ]))
        ],
        dismissed: [WrapCard.Titled(id: "x1", title: "Go through Marcus's list", line: "Won't do, at 08:38")],
        tomorrow: "Presentation interview at 14:00. All hands at 17:00.",
        save: SaveRow(button: ButtonPresentation("Save and close the day", role: .primary, wide: true, command: .saveWrap)))

    /// 22:15: the day closing. The wrap is Today's last line.
    static let closing = pane(
        .closing,
        empty: "Nothing needs you now",
        today: [
            .earlier(EarlierPresentation(count: "13 tasks and 4 routines done", entries: [])),
            .row(
                Row(
                    id: "wrap", glyph: .night, title: "Close the day", line: "Two things carry over", state: .next, body: .wrap(wrap))),
        ])

    // MARK: Pages

    static let priorities = PrioritiesPage(
        note: "Yours to set, as many as you like, each with a flag. Moss suggests a change when it sees a reason, and nothing changes until you choose.",
        suggestedTitle: "Moss suggests adding",
        suggested: [
            PriorityEntry(
                id: "security", tile: tile("SH", suggested: true), name: "Security hardening", line: "Four tasks today, one cannot wait long",
                flag: flagControl(nil, suggested: .high, open: true), opens: .project("security"))
        ],
        entries: [
            PriorityEntry(
                id: "api", tile: tile("EA"), name: "External API reliability", line: "0 of 2 done", flag: flagControl(.high),
                remove: ButtonPresentation("Remove", role: .destructive, command: .removePriority(project: "api")), opens: .project("api")),
            PriorityEntry(
                id: "eu", tile: tile("EU"), name: "EU AI Act", line: "0 of 1 done", flag: flagControl(.high),
                remove: ButtonPresentation("Remove", role: .destructive, command: .removePriority(project: "eu")), opens: .project("eu")),
            PriorityEntry(
                id: "hiring", tile: tile("HI"), name: "Hiring", line: "0 of 1 done", flag: flagControl(.medium),
                remove: ButtonPresentation("Remove", role: .destructive, command: .removePriority(project: "hiring")), opens: .project("hiring")),
            PriorityEntry(
                id: "github", tile: tile("GH"), name: "GitHub orgs", line: "Nothing for today", flag: flagControl(.low),
                remove: ButtonPresentation("Remove", role: .destructive, command: .removePriority(project: "github")), opens: .project("github")),
        ],
        add: OptionList(
            .square,
            [
                option("home", "Home", "Two parcels coming", icon: .tile(tile("HO"))),
                option("paper", "Paperwork", "12 open, none dated", icon: .tile(tile("PA"))),
                option("tally", "Tally", "Fix in app review", icon: .tile(tile("TA"))),
            ]))

    static let projects = ProjectsPage(
        priorities: prioritiesLine(4, suggests: true),
        filter: Door(
            id: "show", label: "Show", value: "Needs you",
            options: OptionList(
                .round,
                [
                    OptionRow(id: "needs", name: "Needs you", selected: true, count: "3", command: .filter(.projects(.needs))),
                    OptionRow(id: "open", name: "With open tasks", count: "9", command: .filter(.projects(.open))),
                    OptionRow(id: "flagged", name: "Flagged", count: "6", command: .filter(.projects(.flagged))),
                    OptionRow(id: "all", name: "All", count: "14", command: .filter(.projects(.all))),
                    OptionRow(id: "closed", name: "Closed with open work", count: "1", command: .filter(.projects(.closed))),
                ])),
        lines: [
            ProjectLine(
                id: "api", tile: tile("EA"), name: "External API reliability", line: "2 open", pressing: "External API is failing again", pill: .urgent,
                stripe: Stripe(.high)),
            ProjectLine(
                id: "security", tile: tile("SH"), name: "Security hardening", line: "9 open, 1 waiting",
                pressing: "Kenji is waiting: Sync about the stopped VMs",
                stripe: Stripe(.high),
                nesting: Nesting(
                    disclosure: Disclosure(
                        key: "project:security", count: "One project inside", show: "Show projects inside", hide: "Hide projects inside", short: "1"))),
            ProjectLine(
                id: "lockdown", tile: tile("CL"), name: "Cluster lockdown", line: "1 open", nesting: Nesting(under: ["project:security"]), compact: true),
            ProjectLine(
                id: "hiring", tile: tile("HI"), name: "Hiring", line: "3 open", pressing: "Was due Mon 16 Nov: Enter your score for Lin",
                stripe: Stripe(.medium)),
        ])

    static let projectPage = ProjectPage(
        id: "api", tile: tile("EA"), name: "External API reliability", flag: flagControl(.high),
        summary: "For 35 minutes overnight about one request in five failed. A release was rolled back and it has been steady since.",
        filter: Door(
            id: "tasks", label: "Show", value: "Open",
            options: OptionList(
                .round,
                [
                    OptionRow(id: "open", name: "Open", selected: true, count: "3", command: .filter(.tasks(project: "api", .open))),
                    OptionRow(id: "done", name: "Done", count: "1", command: .filter(.tasks(project: "api", .done))),
                    OptionRow(id: "all", name: "All", count: "4", command: .filter(.tasks(project: "api", .all))),
                ])),
        tasks: [
            TaskLine(
                id: "t-api", title: "External API is failing again", line: "The on-call paged you at 11:38", pill: .urgent, opens: .task("t-api"),
                tick: ButtonPresentation("Done", glyph: .done, iconOnly: true, command: .done("t-api"))),
            TaskLine(
                id: "t1", title: "Read the incident write-up", line: "Due today at 12:00", stripe: Stripe(.medium), opens: .task("t1"),
                tick: ButtonPresentation("Done", glyph: .done, iconOnly: true, command: .done("t1"))),
            TaskLine(
                id: "t2", title: "Book the reliability call with Imran", line: "Due Fri 20 Nov", opens: .task("t2"),
                tick: ButtonPresentation("Done", glyph: .done, iconOnly: true, command: .done("t2"))),
        ],
        suggested: ButtonPresentation("1 suggested, Patrick is waiting", role: .quiet, command: .filter(.suggestedFrom(project: "api")), opens: .suggested),
        happened: "What happened, Thu 19 Nov",
        timeline: [
            TimelineLine(
                id: "l1", time: "03:47", who: "The on-call", text: "rolled back the 02:50 release and it recovered.",
                links: [SourceLink(id: "source", title: "Slack, #api-alerts", label: "Open in Slack", url: links[0].url)], day: "Thu 19 Nov"),
            TimelineLine(
                id: "l2", time: "03:12", text: "About one request in five began to fail.",
                links: [SourceLink(id: "source", title: "Slack, #api-alerts", label: "Open in Slack", url: links[0].url)]),
            // Not read yet: the record as its one link.
            TimelineLine(id: "l4", time: "02:50", text: "A release went out.", links: [links[1]]),
            // Written from no record: no link under it.
            TimelineLine(id: "l6", time: "10:40", who: "You", text: "finished: verify the vendor claims.", day: "Wed 18 Nov"),
            TimelineLine(
                id: "l5", time: "09:40",
                text: "The vendors were told a release was planned for the night, and two of them asked for the window in writing.",
                links: [SourceLink(id: "source", title: "Gmail", label: "Open in Gmail", url: "https://mail.google.com/mail/u/owner@example.com/#all/18c2")]),
        ],
        moss: MossBox(subject: .project("api"), title: "Ask Moss about this project", placeholder: "Ask or tell Moss about this project"))

    static let personPage = PersonPage(
        id: "tomas", badge: badge("TV"), name: "Tomas Varga", sees: "You see Tomas at 14:20.", tasksTitle: "Tasks with Tomas",
        tasks: [TaskLine(id: "t-clash", title: "Fix the 1:1 clash with Tomas", line: "Today", stripe: Stripe(.medium), opens: .task("t-clash"))],
        suggested: [suggestedItem("p-pr", "Review core PR 4127", origin: "Heard Wed 18 Nov 15:06, from a pull request, with Tomas.", quote: nil, own: true)],
        meetings: [MeetingLine(id: "tomas", title: "Tomas", line: "14:20 to 14:40, in 2 h 50")],
        moss: MossBox(
            subject: .person("tomas"), title: "Ask Moss about Tomas",
            asks: [ButtonPresentation("What is open with Tomas?", command: .ask(.person("tomas"), "open"))],
            exchanges: [
                AnswerCard(
                    id: "a1", heading: "You asked", question: "What is open with Tomas?",
                    text:
                        "Three things. Tomas asked whether your 1:1 could stop clashing with two other meetings, and you said you were fixing it. Tomas sent core PR 4127 with no words, which reads as a review request.",
                    state: .done, sources: ["What you said, Wed 18 Nov 15:06", "core PR 4127"])
            ], placeholder: "Ask or tell Moss about Tomas"))

    static let meetingPage = MeetingPage(
        id: "tomas", eyebrow: "14:20 to 14:40, in 2 h 50", title: "Tomas",
        card: meeting("tomas", "14:20", "14:40", "Tomas", people: ["TV"], line: nil).card)

    static let taskPage = TaskPage(
        id: "t-vigil", title: "Triage the Vigil findings and review the four lockdown PRs",
        line: "Over 90 findings with no owner in the sources checked, and the 20:00 sync will ask", stripe: Stripe(.high),
        // An open task's title ends with its tick, as the core makes its page.
        tick: ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .secondary, command: .done("t-vigil"), said: "Done: Triage the Vigil findings"),
        card: {
            var card = TaskCard(
                id: "t-vigil", chips: Chips(project: security), details: "“I will go over these tomorrow”, Tue 17 Nov 20:26",
                left: TaskCard.Left(heading: "Where you left it, 13:55", text: "Findings sorted to OPS-2041. PR 3 of 4 is half read."),
                deferred: "Put off three times.", doors: [flagDoor(.high), whenDoor],
                moss: moss("the Vigil triage", asks: ["Who else could take this?"]))
            card.links = links
            return card
        }())

    static func planItem(_ id: String, _ title: String, why: String, flag: Flag, ticked: Bool = true, suggested: Bool = true) -> PlanPage.Item {
        PlanPage.Item(id: id, title: title, why: why, line: "This morning", ticked: ticked, suggested: suggested, flag: flagControl(nil, suggested: flag))
    }

    static let planPage = PlanPage(
        title: "Today's plan", opening: "Free until Tomas at 14:20, then meetings until 21:30, with gaps at 16:30 and 20:30.",
        leftTitle: "Left from yesterday",
        left: [
            PlanPage.Left(
                id: "l1", title: "Reply to Stefan on the inventory", line: "Was due Wed 18 Nov. Halden and Brightwell is Friday at 20:00.",
                chips: Chips(project: lantern, people: [PersonChip(id: "stefan", label: "for Stefan", badge: badge("SK"))]), stripe: Stripe(.high),
                options: OptionList(
                    .round,
                    [
                        option("today", "Today", "It goes into today's order.", selected: true),
                        option("tomorrow", "Tomorrow, Fri 20 Nov", "It leaves today and comes back tomorrow."),
                        option("drop", "Won't do", "Closed as not done."),
                    ])),
            PlanPage.Left(
                id: "l2", title: "Book the follow-up visit", line: "Was due Tue 17 Nov",
                options: OptionList(
                    .round,
                    [
                        option("today", "Today", "It goes into today's order."),
                        option("tomorrow", "Tomorrow, Fri 20 Nov", "It leaves today and comes back tomorrow."),
                        option("drop", "Won't do", "Closed as not done."),
                    ])),
        ],
        suggested: "Thirteen suggested tasks wait for an answer, on a page of their own.",
        suggestedOpen: ButtonPresentation("Open the suggested tasks", role: .secondary, opens: .suggested),
        groups: [
            PlanPage.Group(
                id: "api", tile: tile("EA"), name: "External API reliability", count: "2 today", stripe: Stripe(.high), opens: .project("api"),
                items: [
                    planItem("c1", "Verify the safety vendor endpoint claims", why: "A day late, and the vendors saw last night's errors", flag: .high),
                    planItem("c2", "Read the incident write-up", why: "Reading. It is due by noon.", flag: .medium),
                ]),
            PlanPage.Group(
                id: "eu", tile: tile("EU"), name: "EU AI Act", count: "1 today", stripe: Stripe(.high), opens: .project("eu"),
                meetings: "Meetings today: EU AI Act, Sprout, checkpoints at 19:30.",
                items: [planItem("c3", "Find the docs for the data platform meeting", why: "Your own call is at 19:30", flag: .high)],
                moreTitle: "Not suggested for today (2)",
                more: [planItem("c4", "Read the guidance update", why: "Nothing waits on it", flag: .low, ticked: false, suggested: false)]),
        ],
        overlapsTitle: "The four overlaps",
        overlaps: [PlanPage.Overlap(id: "o-1500", name: "The 15:00 overlap", text: "Henrik and Karim both start at 15:00.", options: overlapCard.options)],
        sendsTitle: "What Moss may send when you save", sendsHint: "Moss sends only what you tick. Nothing is ticked for you.",
        sends: OptionList(
            .square,
            [
                OptionRow(
                    id: "s1", name: "To Karim, for the 15:00 overlap", quote: "Karim, could we move today's 1:1 to 16:30? I have a clash at 15:00.",
                    command: .planSend("s1"))
            ]),
        note: "Lantern is flagged High and has nothing ticked for today.", barLine: "Save 13 for today, 6 of them High. No message goes.",
        save: ButtonPresentation("Save the plan", role: .primary, wide: true, command: .planSave),
        reset: nil)

    static let pages: [TodayRoute: PagePresentation] = [
        .priorities: .priorities(priorities), .projects: .projects(projects), .project("api"): .project(projectPage),
        .person("tomas"): .person(personPage), .meeting("tomas"): .meeting(meetingPage), .task("t-vigil"): .task(taskPage),
        .plan: .plan(planPage), .suggested: .suggested(suggestedPage), .openTasks: .openTasks(openTasksPage), .updates: .updates(updatesPage),
    ]

    static func app(_ pane: PanePresentation) -> TodayPresentation {
        TodayPresentation(
            pane: pane, pages: PageSource(fixed: pages), storage: SettingsPresenter.storage([], budget: nil),
            about: AboutPresentation.present(appName: "Mneme", version: "0.1.0 (1)", channel: nil, offered: nil, privacyPolicy: nil))
    }
}
