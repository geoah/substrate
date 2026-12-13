import Foundation
import SubstrateAPI
import SubstrateCore

/// What the window reads returned, kept on the device so the pane draws
/// offline: the occurrences of every series from yesterday to seven days
/// ahead, the meetings from two days ago through seven days ahead, and the
/// calendars those meetings name, which say whose each is.
public struct Windows: Codable, Equatable, Sendable {
    public var occurrences: [Record] = []
    public var meetings: [Record] = []
    /// Every record of the kinds the meetings' `calendar` references name.
    public var calendars: [Record] = []
    /// The connected account's own address reference, keyed by account path.
    public var accountAddresses: [String: String] = [:]
    /// Recent Moss chat threads (`llm/thread`), for previews and cross-device linking.
    public var chatThreads: [Record] = []
    public var sandboxResults: [String: SandboxResult] = [:]
    /// Cross-device scope -> threadID bindings resolved from deterministic opening messages.
    public var openingBindings: [String: String] = [:]
    public var readAt: Date?

    public init() {}

    /// What an earlier build kept holds no calendars: it is read as it is.
    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        occurrences = try container.decodeIfPresent([Record].self, forKey: .occurrences) ?? []
        meetings = try container.decodeIfPresent([Record].self, forKey: .meetings) ?? []
        calendars = try container.decodeIfPresent([Record].self, forKey: .calendars) ?? []
        accountAddresses = try container.decodeIfPresent([String: String].self, forKey: .accountAddresses) ?? [:]
        chatThreads = try container.decodeIfPresent([Record].self, forKey: .chatThreads) ?? []
        sandboxResults = try container.decodeIfPresent([String: SandboxResult].self, forKey: .sandboxResults) ?? [:]
        openingBindings = try container.decodeIfPresent([String: String].self, forKey: .openingBindings) ?? [:]
        readAt = try container.decodeIfPresent(Date.self, forKey: .readAt)
    }

    /// The meetings on the owner's own calendars: the only ones drawn.
    public var ownMeetings: [Record] {
        let byPath = Dictionary(calendars.map { ("\($0.kind)/\($0.id)", $0) }, uniquingKeysWith: { first, _ in first })
        return meetings.filter { Meeting.isOwn($0, calendars: byPath, accountAddresses: accountAddresses) }
    }
}

/// The reads the pane makes beside the linked kinds: what the repository
/// holds, the two window reads, the open requests, the sync status and a
/// contact by reference.
enum TodayReads {
    /// Whether the repository declares a kind: its declaration is read.
    static func declaration(_ client: SubstrateClient, _ kind: String) async throws -> Record? {
        try await client.record(TodayKinds.kind, kind)
    }

    /// A private draft requires the exact per-agent grant. Legacy workers only run scripts.
    static func worker(_ mode: SandboxProvider, _ client: SubstrateClient) async -> Record? {
        guard let agent = try? await client.record("\(TodayKinds.authority)/core/agent", mode.agentID),
            let id = mode.connection(agent),
            let server = try? await client.record(TodayKinds.mcpServer, id), server.id == id,
            mode.connected(server)
        else { return nil }
        guard server["requireGrant"]?.bool == true else { return mode == .script ? agent : nil }
        let query = ListQuery(
            kinds: [TodayKinds.grant],
            properties: [
                "agent": ["eq": .string(mode.agentID)], "provider": ["eq": .string(id)],
            ], first: 2)
        guard let environment = try? await client.record(TodayKinds.environment, id),
            let grants = try? await client.list(query).records,
            mode.granted(server, environment, grants)
        else { return nil }
        return agent
    }

    static func discover(_ client: SubstrateClient, now: Date) async throws -> Discovery {
        var found = Discovery()
        found.known = TodayKinds.linkable
        found.at = now
        found.correctionWaiting = false
        try await withThrowingTaskGroup(of: (String, Record?).self) { group in
            for kind in TodayKinds.linkable {
                group.addTask { (kind, try await declaration(client, kind)) }
            }
            for try await (kind, record) in group {
                guard let record else { continue }
                found.present.append(kind)
                let properties = record["properties"]?.object ?? [:]
                if kind == TodayKinds.task {
                    found.taskMoves = properties["notBefore"] != nil
                    found.taskParent = properties["parent"] != nil
                }
                if kind == TodayKinds.list { found.listPriority = properties["priority"] != nil }
                if kind == TodayKinds.correction {
                    found.correctionReason = properties["reason"] != nil && properties["link"] != nil
                    let reasons = Discovery.values(of: properties["reason"])
                    found.correctionWithMe = reasons.contains(Correction.withMe)
                    found.correctionWaiting = reasons.contains(Correction.waiting)
                }
                if kind == TodayKinds.session { found.sessionList = properties["list"] != nil }
            }
        }
        found.present.sort()
        // The device calendar's events: few repositories hold the kind.
        // Only the server's own not-found, or a refusal to read it, says the repository does not hold it.
        do {
            found.appleEvents = try await declaration(client, TodayKinds.appleEvent) != nil
        } catch is InsufficientScope {
            found.appleEvents = false
        } catch let error as ServerError where error.status == 403 {
            found.appleEvents = false
        }
        do {
            found.memoryRelations = try await declaration(client, TodayKinds.memoryRelation) != nil
        } catch is InsufficientScope {
            found.memoryRelations = false
        } catch let error as ServerError where error.status == 403 {
            found.memoryRelations = false
        }
        func probeCandidates(_ candidates: [String]) async throws -> String {
            for candidate in candidates {
                do {
                    if try await declaration(client, candidate) != nil {
                        return candidate
                    }
                } catch is InsufficientScope {
                    continue
                } catch let error as ServerError where error.status == 403 || error.status == 404 {
                    continue
                }
            }
            return ""
        }
        found.prepBriefKind = try await probeCandidates(TodayKinds.prepBriefCandidates)
        found.projectBriefKind = try await probeCandidates(TodayKinds.projectBriefCandidates)
        found.attachmentKind = try await probeCandidates(TodayKinds.attachmentCandidates)
        found.playbookKind = try await probeCandidates(TodayKinds.playbookCandidates)
        do {
            found.scheduledActions = try await declaration(client, TodayKinds.scheduledAction) != nil
        } catch is InsufficientScope {
            found.scheduledActions = false
        } catch let error as ServerError where error.status == 403 || error.status == 404 {
            found.scheduledActions = false
        }
        var descriptors: [String: FunctionDescriptor] = [:]
        do {
            let fnRecords = try await client.listAll(ListQuery(kinds: [TodayKinds.function], first: 200), limit: 500).records
            for record in fnRecords where record.deletedAt == nil {
                guard let descriptor = Self.functionDescriptor(from: record) else { continue }
                descriptors[record.id] = descriptor
            }
        } catch is InsufficientScope {
            descriptors = [:]
        } catch let error as ServerError where error.status == 403 || error.status == 404 {
            descriptors = [:]
        }
        func probeFunction(_ fnID: String) async throws -> Bool {
            if descriptors[fnID] != nil { return true }
            do {
                if let record = try await client.record(TodayKinds.function, fnID) {
                    if let descriptor = Self.functionDescriptor(from: record) {
                        descriptors[fnID] = descriptor
                    }
                    return true
                }
                return false
            } catch is InsufficientScope {
                return false
            } catch let error as ServerError where error.status == 403 || error.status == 404 {
                return false
            }
        }
        // This provider is optional. Do not send a private investigation to a different agent.
        if found.attachmentKind?.isEmpty == false,
            let investigator = try? await client.record("\(TodayKinds.authority)/core/agent", TodayKinds.investigator)
        {
            // Older repositories still declare the LiteLLM alias. Match the exact pair the server chose.
            let provider = investigator["provider"]?.referencePath
            let model = investigator["model"]?.text
            let direct = provider == "\(TodayKinds.authority)/llm/provider/reflection" && model == "Beam-1.0-501B-A23B"
            let legacy = provider == "\(TodayKinds.authority)/llm/provider/litellm" && model == "reflection/Beam-1.0-501B-A23B"
            found.investigator =
                (direct || legacy)
                && investigator["hiddenFromChat"]?.bool != true
                && investigator["permissions"]?["writes"]?.array?.isEmpty != false
                && investigator["toolsFrom"]?.array?.isEmpty != false
                && investigator["tools"]?.array?.count == 1
                && investigator["tools"]?.array?.first?["function"]?.referencePath == "\(TodayKinds.function)/\(TodayKinds.authority)/core/query"
        }
        async let scripts = worker(.script, client)
        async let drafts = worker(.workspace, client)
        found.sandbox = await scripts != nil
        let target = await drafts?["description"]?.text?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        found.workspaceTarget = target.count <= 180 && !target.contains(where: { $0.isNewline }) ? target : ""
        found.githubSubmitReview = try await probeFunction(TodayKinds.githubSubmitReview)
        found.t3Start = try await probeFunction(TodayKinds.t3Start)
        if found.t3Start == true, try await probeCandidates([TodayKinds.t3Route]) != "" {
            // A missing or malformed binding must not silently select a different machine.
            let record = try? await client.record(TodayKinds.t3Route, "default")
            found.t3Routes = record?["profiles"]?.array?.compactMap(T3Route.init) ?? []
        }
        found.t3Send = try await probeFunction(TodayKinds.t3Send)
        found.actionFunctions = descriptors
        if !found.present.contains(TodayKinds.task) {
            found.taskMoves = false
            found.taskParent = false
        }
        if !found.present.contains(TodayKinds.list) { found.listPriority = false }
        if !found.present.contains(TodayKinds.correction) { found.correctionReason = false }
        if !found.present.contains(TodayKinds.session) { found.sessionList = false }
        // A trait the repository does not hold answers 404: no series then.
        found.series = ((try? await client.implementors(of: TodayKinds.series)) ?? []).map(\.identity).sorted()
        var calendars: Set<String> = []
        for trait in [TodayKinds.recurring, TodayKinds.override] {
            for kind in (try? await client.implementors(of: trait)) ?? [] where Discovery.isRange(kind.definition) { calendars.insert(kind.identity) }
        }
        found.calendars = calendars.sorted()
        // The provider functions a reply goes through. Only the server's own not-found says the repository does
        // not hold one, which the read answers as no record. Any other failure fails the whole of this, as a
        // declaration's failed read does: it is then asked again, and one lost connection is never kept for six
        // hours as "this repository cannot send", which would make every Send a "Copy and open".
        var functions: [String] = []
        for function in ReplyPlaces.functions where try await client.record(TodayKinds.function, function) != nil { functions.append(function) }
        found.functions = functions
        return found
    }

    /// A window read: `at` bounded on both ends, ordered by it, every page.
    static func window(
        _ client: SubstrateClient, filter: JSONObject, from: Date, to: Date, limit: Int = 2000, property: String = "at"
    ) async throws -> [Record] {
        var filter = filter
        filter["properties"] = .object([property: .object(["gte": TodayWrites.stamp(from), "lt": TodayWrites.stamp(to)])])
        var out: [Record] = []
        var after: String?
        repeat {
            var query = [("first", "500"), ("filter", JSONValue.object(filter).jsonText), ("orderBy", property)]
            if let after { query.append(("after", after)) }
            let page = try await client.send("GET", "api/v1/records", query: query).decode(RecordPage.self)
            out += page.records
            after = page.records.isEmpty ? nil : page.cursor
        } while after != nil && out.count < limit
        return out
    }

    static func windows(_ client: SubstrateClient, discovery: Discovery, now: Date, calendar: Calendar) async throws -> Windows {
        let today = calendar.startOfDay(for: now)
        func day(_ offset: Int) -> Date { calendar.date(byAdding: .day, value: offset, to: today) ?? today.addingTimeInterval(Double(offset) * 86400) }
        var out = Windows()
        if !discovery.series.isEmpty {
            out.occurrences = try await window(client, filter: ["implements": .string(TodayKinds.series)], from: day(-1), to: day(8))
        }
        if !discovery.calendars.isEmpty {
            out.meetings = try await window(client, filter: ["kinds": .array(discovery.calendars.map(JSONValue.string))], from: day(-2), to: day(8))
        }
        // The device calendar's events (EventKit), where the repository holds them: read beside the others and
        // kept with them. A repository that refuses the read says no events, and the others stand.
        if discovery.appleEvents == true {
            do {
                out.meetings += try await window(
                    client, filter: ["kinds": .array([.string(TodayKinds.appleEvent)])], from: day(-2), to: day(8), property: "startDate")
            } catch is InsufficientScope {
            } catch let error as ServerError where error.status == 403 || error.status == 404 {
            }
        }
        if !out.meetings.isEmpty {
            out.calendars = try await calendars(client, of: out.meetings)
            let accounts = Set(
                out.calendars.compactMap { calendar in
                    calendar["dataOwner"]?.referencePath == nil ? nil : calendar["account"]?.referencePath
                })
            for path in accounts {
                guard let account = RecordReference(path: path) else { continue }
                do {
                    let record = try await client.record(account.kind, account.recordID)
                    out.accountAddresses[path] = record?["address"]?.referencePath
                } catch is InsufficientScope {
                    continue
                } catch let error as ServerError where error.status == 403 {
                    continue
                }
            }
        }
        if !discovery.present.isEmpty || !discovery.calendars.isEmpty {
            let chatContext = await Self.chatContext(client, meetings: out.meetings, now: now, calendar: calendar)
            out.chatThreads = chatContext.threads
            out.openingBindings = chatContext.bindings
            out.sandboxResults = await sandboxResults(client, threads: chatContext.threads)
        }
        out.readAt = now
        return out
    }

    /// Reads recent Moss chat threads and deterministic opening message bindings (`today:task:<id>`,
    /// `today:meeting:<id>`, `today:day:<date>`) so existing agent conversations appear as child rows
    /// and open without duplicating seed drafts across devices. Tolerates missing kinds or scopes.
    static func chatContext(
        _ client: SubstrateClient, meetings: [Record], now: Date, calendar: Calendar
    ) async -> (threads: [Record], bindings: [String: String]) {
        async let recentThreadsTask: [Record] = {
            let query = ListQuery(
                kinds: [TodayKinds.thread],
                properties: ["agent": ["eq": .string(TodayKinds.assistant)]],
                first: 50,
                orderBy: "updatedAt:desc"
            )
            return ((try? await client.list(query).records) ?? []).filter {
                $0.deletedAt == nil && $0["mode"]?.text == "chat"
            }
        }()

        async let openTaskIDsTask: [String] = {
            let query = ListQuery(
                kinds: [TodayKinds.task],
                properties: ["status": ["in": ["open", "proposed"]]],
                first: 200
            )
            return (try? await client.list(query).records.map(\.id)) ?? []
        }()

        var recentThreads = await recentThreadsTask
        let openTaskIDs = await openTaskIDsTask

        var scopes: [String] = []
        var seenScopes: Set<String> = []
        func addScope(_ scope: String) {
            if seenScopes.insert(scope).inserted { scopes.append(scope) }
        }
        addScope(MossSubject.day.scope(on: CivilDay(now, in: calendar)))
        for id in openTaskIDs where !id.isEmpty {
            addScope("task:\(id)")
            for mode in SandboxProvider.allCases { addScope("\(mode.rawValue):\(id)") }
        }
        for meeting in meetings where !meeting.id.isEmpty { addScope("meeting:\(meeting.id)") }

        var openingToScope: [String: String] = [:]
        var openingIDs: [String] = []
        for scope in scopes {
            if let openingID = ChatDoor.opening(scope) {
                openingToScope[openingID] = scope
                openingIDs.append(openingID)
            }
        }

        var bindings: [String: String] = [:]
        if !openingIDs.isEmpty {
            for start in stride(from: 0, to: openingIDs.count, by: 100) {
                let batch = Array(openingIDs[start ..< min(start + 100, openingIDs.count)])
                let messages = (try? await client.list(ListQuery(kinds: [TodayKinds.message], ids: batch, first: 100)).records) ?? []
                for message in messages where message.deletedAt == nil {
                    guard let scope = openingToScope[message.id],
                        let threadID = message["thread"]?.referenceID, !threadID.isEmpty
                    else { continue }
                    bindings[scope] = threadID
                }
            }
        }

        let knownThreadIDs = Set(recentThreads.map(\.id))
        let missingThreadIDs = Array(Set(bindings.values).subtracting(knownThreadIDs)).sorted()
        if !missingThreadIDs.isEmpty {
            for start in stride(from: 0, to: missingThreadIDs.count, by: 100) {
                let batch = Array(missingThreadIDs[start ..< min(start + 100, missingThreadIDs.count)])
                let extra = (try? await client.list(ListQuery(kinds: [TodayKinds.thread], ids: batch, first: 100)).records) ?? []
                recentThreads += extra.filter { $0.deletedAt == nil }
            }
        }

        let workerIDs = Dictionary(
            recentThreads.compactMap { thread -> (String, SandboxProvider)? in
                guard thread["mode"]?.text == "chat",
                    let worker = SandboxProvider.allCases.first(where: { $0.agentPath == thread["agent"]?.referencePath })
                else { return nil }
                return (thread.id, worker)
            }, uniquingKeysWith: { first, _ in first })
        bindings = bindings.filter { scope, id in
            SandboxProvider.allCases.first { scope.hasPrefix($0.rawValue + ":") } == workerIDs[id]
        }
        return (recentThreads, bindings)
    }

    /// Older workers only have chat. Never substitute a different run's output for a missing receipt.
    static func sandboxResults(_ client: SubstrateClient, threads: [Record]) async -> [String: SandboxResult] {
        let agents = Dictionary(
            threads.compactMap { row -> (String, String)? in
                guard row.deletedAt == nil, let path = row["agent"]?.referencePath,
                    SandboxProvider.allCases.contains(where: { $0.agentPath == path })
                else { return nil }
                return (row.id, path)
            }, uniquingKeysWith: { first, _ in first })
        guard !agents.isEmpty else { return [:] }
        let query = ListQuery(
            kinds: [TodayKinds.agentTask],
            properties: [
                "thread": ["in": .array(agents.keys.sorted().map(JSONValue.string))], "operation": ["in": ["run_script", "workspace_open"]],
            ], first: 100, orderBy: "updatedAt:desc")
        guard let records = try? await client.list(query).records else { return [:] }
        var newest: [String: Record] = [:]
        for record in records where record.deletedAt == nil {
            guard let id = record["thread"]?.referenceID, let agent = agents[id], agent == record["agent"]?.referencePath, newest[id] == nil else { continue }
            newest[id] = record
        }
        let results = newest.values.compactMap { $0["result"]?.referenceID }
        var artifacts: [Record] = []
        if !results.isEmpty {
            artifacts = (try? await client.list(ListQuery(kinds: [TodayKinds.artifact], ids: results, first: 100)).records) ?? []
        }
        return newest.compactMapValues { run in
            SandboxResult(run: run, artifact: artifacts.first { $0.id == run["result"]?.referenceID })
        }
    }

    /// The calendars the meetings name in their `calendar` reference, every
    /// record of those kinds: whose a calendar is decides whether its events
    /// are drawn (`Meeting.isOwn`). A read that fails fails the window read,
    /// so the meetings kept are never without their calendars.
    static func calendars(_ client: SubstrateClient, of meetings: [Record]) async throws -> [Record] {
        let kinds = Set(meetings.compactMap { $0["calendar"]?.referencePath }.compactMap { RecordReference(path: $0)?.kind }).sorted()
        guard !kinds.isEmpty else { return [] }
        return try await client.listAll(ListQuery(kinds: kinds, first: 200), limit: 1000).records
    }

    /// The open requests: what the assistant suggests on records that exist.
    static func requests(_ client: SubstrateClient) async -> [Record] {
        let query = ListQuery(kinds: [TodayKinds.patchRequest], properties: ["decision": ["eq": "proposed"]], first: 200)
        return (try? await client.list(query).records) ?? []
    }

    /// The tool calls that wait for the owner (`llm/approval`, pending): read
    /// tolerantly, since a repository may not hold the kind or the app may not
    /// read it (403, 404), which says nothing waits.
    static func approvals(_ client: SubstrateClient) async -> [Record] {
        let query = ListQuery(kinds: [TodayKinds.approval], properties: ["state": ["eq": "pending"]], first: 100)
        return (try? await client.list(query).records) ?? []
    }

    /// What the connected sources delivered in the last 72 hours, newest
    /// first and at most 25 in all, read best-effort from whichever of the
    /// raw source kinds the repository holds: a kind that is missing or that
    /// the app may not read (403, 404) adds nothing.
    static func recentSourceRecords(_ client: SubstrateClient, now: Date) async -> [Record] {
        let limit = 25
        let since = now.addingTimeInterval(-72 * 3600)
        let found = await withTaskGroup(of: [Record].self) { group in
            for kind in TodayKinds.sourceKinds {
                group.addTask {
                    let query = ListQuery(kinds: [kind], first: limit, orderBy: "updatedAt:desc")
                    return ((try? await client.list(query).records) ?? []).filter { $0.deletedAt == nil && $0.updatedDate >= since }
                }
            }
            var seen: Set<String> = []
            var all: [Record] = []
            for await records in group {
                for record in records where seen.insert("\(record.kind)/\(record.id)").inserted {
                    all.append(record)
                }
            }
            return all
        }
        let sorted = found.sorted { ($0.updatedDate, $1.id) > ($1.updatedDate, $0.id) }
        return Array(sorted.prefix(limit))
    }

    /// The sources that have not synced, read tolerantly: a status this
    /// build cannot read says nothing is stale.
    static func stale(_ client: SubstrateClient) async -> [StaleSource] {
        guard let response = try? await client.send("GET", "api/v1/sync/status"), let value = try? JSONValue(data: response.data) else { return [] }
        let items = value["items"]?.array ?? value["records"]?.array ?? value.array ?? []
        return items.compactMap { item -> StaleSource? in
            let properties = item["properties"] ?? item
            // Any of the fields a status may be spelled in: a source that is failing says so in one of them.
            let states = [
                properties["status"], properties["state"], item["status"], properties["health"], item["health"], properties["tokenStatus"], item["tokenStatus"],
            ]
            .compactMap { $0?.text?.lowercased() }
            guard states.contains(where: StaleSource.broken.contains) else { return nil }
            let kind = item["kind"]?.text ?? properties["kind"]?.text ?? ""
            let name = properties["name"]?.text ?? properties["label"]?.text ?? kindDisplayName(kind)
            let since = (properties["lastSyncedAt"]?.text ?? properties["syncedAt"]?.text ?? properties["lastSuccessAt"]?.text).flatMap(Timestamp.parse)
            return StaleSource(name: name.isEmpty ? "A source" : name, since: since)
        }
    }

    /// The page at its source of each record named: read, with what is
    /// read beside it (`SourcePages.related`): what a page is composed from
    /// where the record names none, a Slack message's conversation, for
    /// the channel's name, and who wrote a message and whose account it
    /// came through, for whose words it holds. A record that is gone, or
    /// that the app may not read, names no page; a read that fails
    /// otherwise is asked again later. A record beside it that the app may
    /// not read is left out, so a message keeps its page where its
    /// channel's name, or its author's, cannot be read.
    static func sources(_ client: SubstrateClient, _ paths: [String]) async -> (found: [String: SourcePage], none: [String], failed: [String]) {
        enum Read: Sendable {
            case record(Record)
            case none
            case failed
        }
        func read(_ paths: some Sequence<String>) async -> [String: Read] {
            await withTaskGroup(of: (String, Read).self) { group in
                for path in paths {
                    group.addTask {
                        guard let reference = RecordReference(path: path) else { return (path, .none) }
                        do {
                            return (path, try await client.record(reference.kind, reference.recordID).map(Read.record) ?? .none)
                        } catch let error as ServerError where error.status == 403 {
                            return (path, .none)
                        } catch is InsufficientScope {
                            return (path, .none)
                        } catch {
                            return (path, .failed)
                        }
                    }
                }
                var out: [String: Read] = [:]
                for await (path, answer) in group { out[path] = answer }
                return out
            }
        }
        let records = await read(Set(paths))
        // What is read beside them, each once: eight messages of one channel read its conversation one time.
        var beside: Set<String> = []
        for case let .record(record) in records.values { beside.formUnion(SourcePages.related(record)) }
        let related = await read(beside)
        var out: (found: [String: SourcePage], none: [String], failed: [String]) = ([:], [], [])
        for path in paths {
            guard case let .record(record)? = records[path] else {
                if case .failed? = records[path] { out.failed.append(path) } else { out.none.append(path) }
                continue
            }
            var with: [String: Record] = [:]
            var failed = false
            for other in SourcePages.related(record) {
                switch related[other] {
                case let .record(record)?: with[other] = record
                case .failed?: failed = true
                default: break
                }
            }
            if failed {
                out.failed.append(path)
            } else if let page = SourcePages.page(of: record, with: with) {
                out.found[path] = page
            } else {
                out.none.append(path)
            }
        }
        return out
    }

    static func functionDescriptor(from record: Record) -> FunctionDescriptor? {
        guard !record.id.isEmpty, record.deletedAt == nil else { return nil }
        let args: [FunctionArgument] = (record["arguments"]?.array ?? []).compactMap { raw in
            guard let name = raw["name"]?.text else { return nil }
            let values = (raw["values"]?.array ?? []).compactMap { $0["value"]?.text ?? $0.text }
            return FunctionArgument(
                name: name,
                type: (raw["type"]?.text ?? "string").lowercased(),
                description: raw["description"]?.text ?? "",
                required: raw["required"]?.bool ?? false,
                repeated: raw["repeated"]?.bool ?? false,
                enumValues: values
            )
        }
        return FunctionDescriptor(
            id: record.id,
            description: record["description"]?.text ?? "",
            effect: (record["effect"]?.text ?? "none").lowercased(),
            approval: (record["approval"]?.text ?? "none").lowercased(),
            arguments: args
        )
    }

    static func contacts(_ client: SubstrateClient, _ paths: [String]) async -> [Record] {
        var out: [Record] = []
        for path in paths {
            guard let reference = RecordReference(path: path), let record = try? await client.record(reference.kind, reference.recordID) else { continue }
            out.append(record)
        }
        return out
    }
}
