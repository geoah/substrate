import Foundation
import SubstrateCore
import SubstrateLocal

/// The writes the pane makes, each in the shape docs/records.md gives it,
/// through the kit's `RecordWrites`, so every one goes to the outbox and is
/// sent when the app reconnects. A create never names a state: a state
/// moves by a patch that follows the create in its batch. A record whose
/// id is fixed by what it is about (a log, the plan, a review mark, the
/// preference) is created when the device has not read it and changed when
/// it has, so two devices that write it meet at one record.
struct TodayWrites {
    let writes: RecordWrites
    let day: Day

    init(day: Day, mint: @escaping () -> UUID) {
        writes = RecordWrites(mint: mint)
        self.day = day
    }

    static func stamp(_ date: Date) -> JSONValue { .string(Timestamp.format(date, precision: .seconds)) }
    static func reference(_ path: String) -> JSONValue { .string(path) }

    func version(_ kind: String, _ id: String) -> Int? { day.versions["\(kind)/\(id)"] }

    /// A record under a fixed id: changed where the device holds it, else
    /// created with `created` and then changed.
    func upsert(_ kind: String, _ id: String, created: JSONObject, change: JSONObject) -> LocalWrite {
        if let version = version(kind, id) { return writes.change(kind, id, properties: change, version: version) }
        let create = writes.create(kind, id, properties: created)
        return LocalWrite(entries: create.entries + writes.change(kind, id, properties: change, version: nil).entries)
    }

    // MARK: Routines

    /// The log of one occurrence: its id is the occurrence's, so a tick
    /// made twice is one record.
    func log(_ occurrence: Occurrence, done: Bool) -> LocalWrite {
        let status: JSONObject = ["status": .string(done ? "done" : "skipped")]
        if let version = version(TodayKinds.log, occurrence.id) {
            return writes.change(TodayKinds.log, occurrence.id, properties: status, version: version)
        }
        let create = writes.create(
            TodayKinds.log, occurrence.id,
            properties: [
                "series": Self.reference(occurrence.series), "scheduledAt": Self.stamp(occurrence.slot), "at": Self.stamp(day.now),
            ])
        // `done` is the initial state: only a skip moves it.
        guard !done else { return create }
        return LocalWrite(entries: create.entries + writes.change(TodayKinds.log, occurrence.id, properties: status, version: nil).entries)
    }

    /// A log taken back is purged, not kept as deleted. Its id is its
    /// occurrence's, and the server refuses a create over a record it
    /// keeps (a version conflict, which reads as the create's own earlier
    /// try): ticked again after a delete, the occurrence would show as
    /// logged for a moment and then stand open again. The purge takes the
    /// place of the record's writes still waiting, as a delete does.
    func unlog(_ id: String) -> LocalWrite {
        let batch = LocalWrite.batch(TodayKinds.log, id)
        let purge = OutboxEntry(
            id: writes.mint(), method: .purge, kind: TodayKinds.log, recordID: id, guarded: version(TodayKinds.log, id) != nil, batch: batch)
        return LocalWrite(entries: [purge], replacing: batch)
    }

    // MARK: Tasks

    func change(_ task: TaskItem, _ properties: JSONObject) -> LocalWrite {
        writes.change(TodayKinds.task, task.id, properties: properties, version: task.version)
    }

    /// What makes a suggestion the owner's task: it is open, and a flag the
    /// assistant gave it is theirs. With no such mark there is no flag to
    /// take over, and nothing says the owner set one.
    private func taken(_ task: TaskItem) -> JSONObject {
        var out: JSONObject = ["status": "open"]
        if day.discovery.taskMoves, task.setBy != .owner { out["prioritySetBy"] = "owner" }
        return out
    }

    /// A change of what a task says. A suggestion is the owner's task once
    /// they change it, in the same write: nothing asks them to keep it
    /// first.
    private func edit(_ task: TaskItem, _ properties: JSONObject) -> LocalWrite {
        guard task.isProposed else { return change(task, properties) }
        var out = taken(task)
        for (key, value) in properties { out[key] = value }
        return change(task, out)
    }

    /// The flag write: High, Medium, Low or none, never urgent, always as
    /// the owner's, with everything urgent left behind cleared.
    func flagProperties(_ flag: Flag?) -> JSONObject {
        var out: JSONObject = ["priority": .string(flag?.rawValue ?? "none")]
        guard day.discovery.taskMoves else { return out }
        out["prioritySetBy"] = "owner"
        for key in ["priorityReason", "priorityWas", "urgentCheckedAt", "urgentHeldAt", "urgentHeldReason"] { out[key] = .null }
        return out
    }

    func flag(_ task: TaskItem, _ flag: Flag?) -> LocalWrite { edit(task, flagProperties(flag)) }

    /// "Not urgent": the flag it had comes back.
    func notUrgent(_ task: TaskItem) -> LocalWrite { flag(task, task.was) }

    /// "When": `notBefore`, and one more deferral when it moved later. A
    /// suggestion put off is still a suggestion when it comes back; put on
    /// today, it is the owner's task.
    func move(_ task: TaskItem, to moment: Date?) -> LocalWrite {
        guard day.discovery.taskMoves else { return LocalWrite(entries: []) }
        var out: JSONObject = ["notBefore": moment.map(Self.stamp) ?? .null]
        if let moment, moment > max(task.notBefore ?? .distantPast, day.now) { out["deferrals"] = .number(Decimal(task.deferrals + 1)) }
        guard let moment, moment <= day.now else { return change(task, out) }
        return edit(task, out)
    }

    /// The project a task is on.
    /// - Parameter own: the owner chose it for this task. False for a step
    ///   that moves with its task: one that is only suggested stays so.
    func project(_ task: TaskItem, _ list: String?, own: Bool = true) -> LocalWrite {
        let properties: JSONObject = ["list": list.map { Self.reference("\(TodayKinds.list)/\($0)") } ?? .null]
        return own ? edit(task, properties) : change(task, properties)
    }

    func status(_ task: TaskItem, _ status: TaskItem.Status) -> LocalWrite { change(task, ["status": .string(status.rawValue)]) }

    /// A suggested task's answer: a task, already done, or dismissed. The
    /// owner's own words change nothing on the task: they are a record of
    /// their own (`correction`).
    func answer(_ task: TaskItem, _ answer: SuggestedAnswer) -> LocalWrite {
        switch answer {
        case .task: return change(task, taken(task))
        case .done: return status(task, .done)
        case .dismiss, .notMine: return status(task, .abandoned)
        case .other: return LocalWrite(entries: [])
        }
    }

    /// What the owner said was wrong with something suggested, or what to
    /// do instead: a record of its own under an id the app mints, so
    /// whoever suggests things reads it later.
    /// - Parameters:
    ///   - subject: the path of the record corrected: a suggested task, or
    ///     a meeting's dossier.
    ///   - text: the owner's words, or the option's own where none were typed.
    ///   - reason: what it says without words (`notrelated`, `notmine`).
    ///   - link: for `notrelated`, the id of the dossier's link.
    func correction(subject: String, _ text: String, reason: String? = nil, link: String? = nil, id: String) -> LocalWrite {
        var properties: JSONObject = ["subject": .object(["ref": .string(subject)]), "text": .string(text)]
        if let reason { properties["reason"] = .string(reason) }
        if let link { properties["link"] = .string(link) }
        return writes.create(TodayKinds.correction, id, properties: properties)
    }

    /// A write to a task and to what it reaches (`DayEngine.reached`) as
    /// one write in the task's batch, the steps first: the outbox keeps it
    /// in one save and sends a batch in order, holding the rest of it
    /// behind a write it refused, so the task is never closed, or moved,
    /// while a step it reaches is left as it was.
    func together(_ task: TaskItem, steps: [LocalWrite], then own: LocalWrite) -> LocalWrite {
        let batch = LocalWrite.batch(TodayKinds.task, task.id)
        var entries = steps.flatMap(\.entries) + own.entries
        for index in entries.indices { entries[index].batch = batch }
        return LocalWrite(entries: entries)
    }

    /// A task closed, done or dropped, with its open steps.
    func close(_ task: TaskItem, _ status: TaskItem.Status, steps: [TaskItem]) -> LocalWrite {
        together(task, steps: steps.map { self.status($0, status) }, then: self.status(task, status))
    }

    /// A task typed into the field: a task at once, with no flag.
    func add(_ name: String, id: String) -> LocalWrite { writes.create(TodayKinds.task, id, properties: ["name": .string(name)]) }

    /// A step of a task: a task under it (`parent`), in its list, after
    /// the steps it has where they stand in an order (`position`).
    func step(_ name: String, of task: TaskItem, id: String, after: Decimal?) -> LocalWrite {
        var properties: JSONObject = ["name": .string(name), "parent": Self.reference(task.path)]
        if let list = task.list { properties["list"] = Self.reference("\(TodayKinds.list)/\(list)") }
        if let after { properties["position"] = .string("\(after + 1)") }
        return writes.create(TodayKinds.task, id, properties: properties)
    }

    // MARK: Projects

    func priority(_ list: ListItem, _ flag: Flag?) -> LocalWrite {
        guard day.discovery.listPriority else { return LocalWrite(entries: []) }
        return writes.change(TodayKinds.list, list.id, properties: ["priority": .string(flag?.rawValue ?? "none")], version: list.version)
    }

    // MARK: What the assistant suggests on a record that exists

    private func currentTargetVersion(of suggestion: Suggestion) -> Int? {
        if let reference = RecordReference(path: suggestion.target) {
            switch reference.kind {
            case TodayKinds.task:
                if let version = day.task(reference.recordID)?.version { return version }
            case TodayKinds.list:
                if let version = day.list(reference.recordID)?.version { return version }
            default:
                break
            }
        }
        return day.versions[suggestion.target]
    }

    /// Accepting or rejecting a request, on the version the owner saw. An
    /// accepted flag is taken as the owner's: the adjusted diff says so, and a
    /// target that moved since propose gets its current `ifVersion`.
    func decide(_ suggestion: Suggestion, accept: Bool) -> LocalWrite {
        var out: JSONObject = ["decision": .string(accept ? "accepted" : "rejected")]
        if accept {
            let targetVersion = currentTargetVersion(of: suggestion)
            let isTaskFlag = suggestion.flag != nil && suggestion.target.hasPrefix(TodayKinds.task + "/")
            let staleTarget = targetVersion != nil && suggestion.targetVersion != nil && targetVersion != suggestion.targetVersion
            if isTaskFlag || staleTarget {
                var properties = suggestion.properties
                if isTaskFlag, let flag = suggestion.flag {
                    for (key, value) in flagProperties(flag) { properties[key] = value }
                }
                var adjusted: JSONObject = ["properties": .object(properties)]
                if let targetVersion, staleTarget {
                    adjusted["ifVersion"] = .number(JSONNumber(targetVersion))
                }
                out["adjustedDiff"] = .object(adjusted)
            }
        }
        return writes.edit(TodayKinds.patchRequest, suggestion.id, properties: out, seen: suggestion.version)
    }

    /// A tool call allowed or refused, on the version the owner saw. The
    /// owner's two transitions are `approved` and `denied`; running, done
    /// and failed are the engine's.
    func decide(_ approval: ApprovalItem, approve: Bool) -> LocalWrite {
        writes.edit(TodayKinds.approval, approval.id, properties: ["state": .string(approve ? "approved" : "denied")], seen: approval.version)
    }

    /// An attention rule turned on or off, on the version the owner saw.
    func rule(_ rule: RuleItem, enabled: Bool) -> LocalWrite {
        writes.edit(TodayKinds.rule, rule.id, properties: ["enabled": .bool(enabled)], seen: rule.version)
    }

    /// A remembered fact turned on or off, on the version the owner saw.
    func memory(_ memory: MemoryItem, active: Bool) -> LocalWrite {
        writes.edit(TodayKinds.memory, memory.id, properties: ["active": .bool(active)], seen: memory.version)
    }

    /// A task typed into a project's field: a task at once, with no flag, in
    /// the project where one is named.
    func add(_ name: String, in list: String?, id: String) -> LocalWrite {
        var properties: JSONObject = ["name": .string(name)]
        if let list, !list.isEmpty, list != OpenTasksPage.noProject, list != TodayKinds.unfiled {
            properties["list"] = Self.reference("\(TodayKinds.list)/\(list)")
        }
        return writes.create(TodayKinds.task, id, properties: properties)
    }

    /// Marks an agent/coding session settled from Today so it leaves Needs You
    /// and stays put away across reloads.
    func settleSession(_ session: AgentSession) -> LocalWrite {
        let stamp = Self.stamp(day.now)
        return writes.change(
            TodayKinds.session, session.id, properties: ["settledAt": stamp, "visitedAt": stamp], version: version(TodayKinds.session, session.id))
    }

    /// Links or clears the explicit project (`list` reference) on an agent session.
    func sessionProject(_ session: AgentSession, _ list: String?) -> LocalWrite {
        guard day.discovery.sessionList ?? false else { return LocalWrite(entries: []) }
        let value: JSONValue = list.map { Self.reference("\(TodayKinds.list)/\($0)") } ?? .null
        return writes.change(
            TodayKinds.session, session.id, properties: ["list": value], version: version(TodayKinds.session, session.id))
    }

    // MARK: The plan, the marks and the preference

    func plan(_ change: JSONObject) -> LocalWrite {
        upsert(TodayKinds.plan, PlanRecord.id(day.today), created: ["day": .string(day.today.description)], change: change)
    }

    /// One overlap's choice, kept beside the others the plan holds.
    func overlaps(replacing overlap: DayEngine.Overlap, chosen: String, kept: [PlanRecord.Overlap]) -> JSONValue {
        let paths = overlap.meetings.map(\.path)
        var out = kept.filter { Set($0.events) != Set(paths) }
        out.append(PlanRecord.Overlap(events: paths, chosen: chosen, at: day.now))
        return Self.encode(out)
    }

    static func encode(_ overlaps: [PlanRecord.Overlap]) -> JSONValue {
        .array(
            overlaps.map { overlap in
                var value: JSONObject = ["events": .array(overlap.events.map(JSONValue.string))]
                if let chosen = overlap.chosen { value["chosen"] = .string(chosen) }
                if let at = overlap.at { value["at"] = stamp(at) }
                return .object(value)
            })
    }

    static func encode(_ sends: [PlanRecord.Send]) -> JSONValue {
        .array(
            sends.map { send in
                var value: JSONObject = ["id": .string(send.id), "text": .string(send.text), "ticked": .bool(send.ticked)]
                if let to = send.to { value["to"] = .string(to) }
                if let name = send.toName { value["toName"] = .string(name) }
                if let at = send.sentAt { value["sentAt"] = stamp(at) }
                return .object(value)
            })
    }

    func mark(_ key: String, through: Date) -> LocalWrite {
        var created: JSONObject = [:]
        if key != TodayKinds.unfiled { created["project"] = Self.reference("\(TodayKinds.list)/\(key)") }
        created["through"] = Self.stamp(through)
        if version(TodayKinds.reviewmark, key) == nil { return writes.create(TodayKinds.reviewmark, key, properties: created) }
        return writes.change(TodayKinds.reviewmark, key, properties: ["through": Self.stamp(through)], version: version(TodayKinds.reviewmark, key))
    }

    /// One of the assistant's standing instructions, changed on the version
    /// the owner saw: another hand's change in between is not written over.
    func instruction(_ instruction: Instruction, _ change: JSONObject) -> LocalWrite {
        writes.edit(TodayKinds.instruction, instruction.id, properties: change, seen: instruction.version)
    }

    func preference(_ change: JSONObject) -> LocalWrite {
        upsert(TodayKinds.preference, TodayKinds.preferenceID, created: [:], change: change)
    }

    // MARK: Chief of Staff Prep (proposal 113 L3.3)

    func requestPrep(kind: String, task: TaskItem) -> LocalWrite {
        upsert(
            kind,
            "prep-\(task.id)",
            created: [
                "task": Self.reference(task.path),
                "mode": "ondemand",
                "status": "requested",
            ],
            change: [
                "status": "requested",
                "mode": "ondemand",
                "error": .null,
                "decidedAt": .null,
            ])
    }

    func approvePrep(kind: String, id: String, version: Int, edits: [String: JSONObject], at: Date) -> LocalWrite {
        var change: JSONObject = [
            "status": "approved",
            "decidedAt": Self.stamp(at),
        ]
        var ownerEdits: JSONObject = [:]
        for (actionID, diff) in edits where !diff.isEmpty {
            ownerEdits[actionID] = .object(diff)
        }
        if !ownerEdits.isEmpty { change["ownerEdits"] = .object(ownerEdits) }
        return writes.change(kind, id, properties: change, version: version)
    }

    func dismissPrep(_ brief: PrepBrief, at: Date) -> LocalWrite {
        writes.change(brief.kind, brief.id, properties: ["status": "dismissed", "decidedAt": Self.stamp(at)], version: brief.version)
    }

    // MARK: Living Project Briefs & Scheduled Actions

    func refreshProjectBrief(kind: String, projectID: String, existing: ProjectBrief?) -> LocalWrite {
        var created: JSONObject = ["status": "requested"]
        if projectID != "emergent" {
            created["project"] = Self.reference("\(TodayKinds.list)/\(projectID)")
        }
        let change: JSONObject = ["status": "requested"]
        if let existing {
            return writes.change(kind, existing.id, properties: change, version: existing.version)
        }
        return upsert(kind, projectID, created: created, change: change)
    }

    func cancelScheduledAction(id: String, version: Int) -> LocalWrite {
        writes.edit(TodayKinds.scheduledAction, id, properties: ["state": "canceled"], seen: version)
    }

    func toggleScheduledAction(id: String, version: Int, enabled: Bool) -> LocalWrite {
        writes.edit(TodayKinds.scheduledAction, id, properties: ["enabled": .bool(enabled)], seen: version)
    }

    func runAttachment(kind: String, id: String, version: Int) -> LocalWrite {
        writes.change(kind, id, properties: ["status": "requested", "updatedAt": Self.stamp(day.now)], version: version)
    }

    func skipAttachment(kind: String, id: String, version: Int) -> LocalWrite {
        writes.change(kind, id, properties: ["status": "skipped", "updatedAt": Self.stamp(day.now)], version: version)
    }

    func togglePlaybook(kind: String, id: String, version: Int, enabled: Bool) -> LocalWrite {
        writes.edit(kind, id, properties: ["enabled": .bool(enabled)], seen: version)
    }
}
