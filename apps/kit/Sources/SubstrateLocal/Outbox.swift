import Foundation
import SubstrateAPI
import SubstrateCore

/// The writes waiting for the server, kept in the repository's folder so a
/// write made offline survives a relaunch, and sent in order when the server
/// answers. The file also keeps, for the repository, the version each record
/// was last written or read at, which is how an app tells a record it wrote
/// (and the server since deleted) from one it never sent.
///
/// The actor is reentrant at every network call, so the queue may change
/// while a write is in flight: an entry is found again by its id after each
/// call, never by its position, and `reset` moves a generation the flush
/// checks before it touches anything.
///
/// The file is never written over writes nobody read. At open there is one
/// of three: no file, an empty queue; a file that does not decode, or of an
/// older format no upgrade reads, set aside (`unreadable`) and an empty
/// queue; or a file the device could not read (a lock, an I/O error),
/// which stays where it is (`unavailable`). The queue then holds nothing
/// and refuses every change, each of which reads the file again first, as
/// a flush does, until a read succeeds; only `reset`, which forgets the
/// queue anyway, keeps the file aside instead.
///
/// The file is written whole, with the version of every record in it. An app
/// that follows the watch all day names a `pace`: the versions of what it
/// reads then wait that long at most, or until the queue changes, which is
/// always written at once. A version the file lacks after a crash is seen
/// again as the watch reads on, and a guarded write that asserts an older one
/// until then meets a conflict, reads the version and goes again.
public actor Outbox {
    /// The file's `format`. Workouts' outbox wrote this one with each batch
    /// under `session`, which an entry still reads and writes. A file at an
    /// older format is read through the app's `OutboxUpgrade`, or set aside
    /// where the app gives none; one with no `format` is format 1.
    public static let fileFormat = 2

    struct File: Codable {
        var format = Outbox.fileFormat
        var entries: [OutboxEntry] = []
        /// The version each record was last written or read at.
        var versions: [String: Int] = [:]
        /// The app's own writes that landed, per record: the version each
        /// one asserted and the version it made, and for one that asserted
        /// none, the version last seen where it made the next. An edit made
        /// on a version the app itself then moved is sent at the end of that
        /// chain; anything another writer did breaks it, so the edit meets a
        /// conflict instead of writing over it.
        var chains: [String: [String: Int]] = [:]

        init() {}

        enum CodingKeys: String, CodingKey { case format, entries, versions, chains }

        init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            format = try c.decodeIfPresent(Int.self, forKey: .format) ?? 1
            guard format <= Outbox.fileFormat else {
                throw DecodingError.dataCorruptedError(forKey: .format, in: c, debugDescription: "outbox format \(format)")
            }
            entries = try c.decodeIfPresent([OutboxEntry].self, forKey: .entries) ?? []
            versions = try c.decodeIfPresent([String: Int].self, forKey: .versions) ?? [:]
            chains = try c.decodeIfPresent([String: [String: Int]].self, forKey: .chains) ?? [:]
        }

        /// How many of a record's own writes its chain keeps: an edit made
        /// on a version older than those meets a conflict.
        static let chainLimit = 32

        /// Notes that one of the app's own writes moved the record from
        /// `asserted` to `made`.
        mutating func moved(_ key: String, from asserted: Int, to made: Int) {
            var chain = chains[key] ?? [:]
            chain[String(asserted)] = made
            while chain.count > Self.chainLimit, let oldest = chain.keys.min(by: { (Int($0) ?? 0) < (Int($1) ?? 0) }) {
                chain[oldest] = nil
            }
            chains[key] = chain
        }

        /// The version an edit made on `base` asserts: `base`, moved along
        /// the app's own writes since.
        func asserted(_ key: String, from base: Int) -> Int {
            var version = base
            var seen = Set<Int>()
            while let next = chains[key]?[String(version)], seen.insert(version).inserted {
                version = next
            }
            return version
        }
    }

    public let folder: RepositoryFolder
    public let name: String
    public let area: FolderArea
    /// How long the versions of records read may wait to be written; zero
    /// writes them at once.
    public let pace: Duration
    /// How the wait passes; a test replaces it so nothing sleeps.
    private let pause: @Sendable (Duration) async throws -> Void
    /// The write of versions that waits for its moment.
    private var waiting: Task<Void, Never>?
    private let upgrade: OutboxUpgrade?
    private var file: File
    private var flushing = false
    /// Moved by `reset`: a flush that finds it moved after a call stops.
    private var generation = 0
    /// The entry whose write is on the network.
    private var inFlight: OutboxEntry?
    /// When the flush last saved after a landed write, and whether a landed
    /// write since is kept in memory only.
    private var lastLandedSave: ContinuousClock.Instant?
    private var landedUnsaved = false
    public private(set) var state: OutboxState = .idle
    /// The file that was there at open and could not be read, set aside.
    public private(set) var unreadable: SetAsideFile?
    /// Why the file there could not be read, until a read again succeeds:
    /// every change is refused meanwhile, since one saved would replace the
    /// writes the file holds.
    public private(set) var unavailable: String?
    /// Why the last save failed, until one succeeds.
    public private(set) var saveProblem: String?
    /// Moved by every change the app makes to the queue, never by a flush.
    private var revision = 0
    /// The writes the server took since the outbox opened, the latest
    /// `landedLimit` of them, oldest first.
    private var landedIDs: [UUID] = []
    private var watchers: [Int: AsyncStream<OutboxSummary>.Continuation] = [:]
    private var nextWatcher = 0

    /// - Parameter upgrade: how a file an older build of the app wrote is
    ///   read; without one, such a file is set aside like any other it
    ///   cannot read.
    public init(
        folder: RepositoryFolder, name: String = "outbox.json", area: FolderArea = .outbox, now: Date = Date(),
        upgrade: OutboxUpgrade? = nil, pace: Duration = .zero,
        pause: @escaping @Sendable (Duration) async throws -> Void = { try await Task.sleep(for: $0) }
    ) {
        self.folder = folder
        self.name = name
        self.area = area
        self.upgrade = upgrade
        self.pace = pace
        self.pause = pause
        do {
            let opened = try Self.open(folder, name: name, area: area, at: now, upgrade: upgrade)
            file = opened.file
            unreadable = opened.aside
        } catch {
            file = File()
            unavailable = Self.unavailable(error)
        }
    }

    /// The queue the file holds: an empty one where there is no file, or
    /// where it does not decode or no upgrade reads its format, which is set
    /// aside; one upgraded is written back once at this format, so the next
    /// open reads it as is. Throws where the file is there and could not be
    /// read, or could not be set aside: it stays where it is.
    private static func open(
        _ folder: RepositoryFolder, name: String, area: FolderArea, at now: Date, upgrade: OutboxUpgrade?
    ) throws -> (file: File, aside: SetAsideFile?) {
        let loaded = try folder.load(File.self, from: name, in: area, at: now)
        guard var file = loaded.value else { return (File(), loaded.aside) }
        guard file.format < Outbox.fileFormat else { return (file, nil) }
        guard let upgrade else { return (File(), try folder.setAside(name, in: area, at: now)) }
        upgrade.apply(to: &file)
        try? write(file, to: folder, name: name, area: area)
        return (file, nil)
    }

    private static func unavailable(_ error: any Error) -> String {
        "The changes waiting on this device could not be read, so none is changed until they can be: \(error.localizedDescription)"
    }

    /// Reads the file again where it could not be read: the queue it holds
    /// becomes the queue, and a flush starts on it. Answers whether the
    /// queue can be changed now.
    @discardableResult
    public func readAgain(at now: Date = Date()) -> Bool {
        guard unavailable != nil else { return true }
        do {
            let opened = try Self.open(folder, name: name, area: area, at: now, upgrade: upgrade)
            file = opened.file
            unreadable = opened.aside ?? unreadable
            unavailable = nil
            revision += 1
        } catch {
            unavailable = Self.unavailable(error)
        }
        announce()
        return unavailable == nil
    }

    public var entries: [OutboxEntry] { file.entries }

    /// How many landed writes `landed` remembers: more than a reader that
    /// follows `changes()` misses between two reads.
    public static let landedLimit = 1024

    /// The writes the server took since the outbox opened, by id. A reader
    /// that saw an entry leave the queue tells a landed write, which it lays
    /// over the server's copy until it reads the record again, from one
    /// discarded, dropped as stale or reset away, which it does not.
    public var landed: Set<UUID> { Set(landedIDs) }

    /// How many looks were taken at any outbox since the app started: one
    /// count for all of them, so an order never starts again when another
    /// outbox takes this one's place (a sign-in).
    private static let looks = LookCount()

    /// The queue and the landed writes as they stand now, read together,
    /// with the order of this look: greater than every look before it.
    public func report() -> OutboxReport {
        OutboxReport(entries: file.entries, landed: Set(landedIDs), order: Self.looks.next())
    }

    /// The entries the server refused, waiting for the owner.
    public var parked: [OutboxEntry] { file.entries.filter(\.parked) }

    /// The version a record was last written or read at, nil when this
    /// repository was never seen to hold it.
    public func version(of kind: String, _ id: String) -> Int? { file.versions["\(kind)/\(id)"] }

    public var versions: [String: Int] { file.versions }

    // MARK: Following

    /// Where the queue stands now.
    public var summary: OutboxSummary {
        OutboxSummary(
            state: state, waiting: file.entries.count, parked: file.entries.filter(\.parked), sendable: sendable,
            flushing: flushing, revision: revision, saveProblem: saveProblem, unreadable: unreadable, unavailable: unavailable)
    }

    /// The summary now, then again each time the queue, its last flush or a
    /// save changes, until the reader stops. A slow reader gets the newest.
    public func changes() -> AsyncStream<OutboxSummary> {
        let (stream, continuation) = AsyncStream<OutboxSummary>.makeStream(bufferingPolicy: .bufferingNewest(1))
        nextWatcher += 1
        let id = nextWatcher
        watchers[id] = continuation
        continuation.yield(summary)
        continuation.onTermination = { [weak self] _ in
            Task { await self?.stopWatching(id) }
        }
        return stream
    }

    private func stopWatching(_ id: Int) {
        watchers[id] = nil
    }

    private func announce() {
        guard !watchers.isEmpty else { return }
        let now = summary
        for continuation in watchers.values { continuation.yield(now) }
    }

    /// The entries a flush would try now: not parked, and not behind a
    /// parked write of their batch or of their record (`Holds`).
    private var sendable: Int {
        var holds = Holds()
        var count = 0
        for entry in file.entries {
            if holds.holds(entry) || entry.parked {
                holds.hold(entry)
                continue
            }
            count += 1
        }
        return count
    }

    /// What a write waits behind, in queue order. A batch waits behind a
    /// write of it that is parked or held. A write in a batch also waits
    /// behind an earlier one of the same record, in any batch, that is
    /// parked or held, and then holds the rest of its own batch: one write
    /// that reaches several records (a task closed with its steps, in the
    /// task's batch) never goes past a step's own parked write, and a
    /// step's later write never goes past it. A write outside any batch
    /// keeps to itself, as a guarded edit always has.
    private struct Holds {
        var batches = Set<String>()
        var records = Set<String>()

        func holds(_ entry: OutboxEntry) -> Bool {
            guard let batch = entry.batch else { return false }
            return batches.contains(batch) || records.contains(entry.key)
        }

        mutating func hold(_ entry: OutboxEntry) {
            guard let batch = entry.batch else { return }
            batches.insert(batch)
            records.insert(entry.key)
        }
    }

    // MARK: Queueing

    /// Queues the writes, kept on disk before it returns; on a failed save,
    /// or a file that still cannot be read, nothing is queued and the error
    /// says why.
    public func enqueue(_ entries: [OutboxEntry]) throws {
        try change { $0.entries += entries }
    }

    /// Records the versions the server answered for records read rather than
    /// written, as `kind/id`: written at once, or at the outbox's `pace`.
    /// Versions it holds already write nothing, unless the last save failed.
    public func saw(_ seen: [String: Int]) throws {
        guard !seen.isEmpty else { return }
        guard readAgain() else { throw OutboxNotSaved(reason: unavailable ?? "") }
        let news = seen.filter { file.versions[$0.key] != $0.value }
        guard !news.isEmpty || saveProblem != nil else { return }
        guard pace > .zero else {
            return try change(queues: false) { $0.versions.merge(news) { _, new in new } }
        }
        file.versions.merge(news) { _, new in new }
        saveSoon()
    }

    /// Writes the versions that still wait, now: the app leaves the front,
    /// and the system may end it there without a word.
    public func saveVersions() {
        guard waiting != nil else { return }
        waiting?.cancel()
        waiting = nil
        let problem = saveProblem
        try? save()
        if saveProblem != problem { announce() }
    }

    /// The first version sets the moment of the write, and a later one does
    /// not move it.
    private func saveSoon() {
        guard waiting == nil else { return }
        waiting = Task { [pace, pause] in
            guard (try? await pause(pace)) != nil, !Task.isCancelled else { return }
            saveVersions()
        }
    }

    /// Forgets a record this repository no longer holds.
    public func forget(_ kind: String, _ id: String) throws {
        try change(queues: false) { $0.versions["\(kind)/\(id)"] = nil }
    }

    /// A batch given up before it was sent (a session discarded): its
    /// waiting writes dropped and, when the server holds `purge`'s record or
    /// may once a write in flight lands, the purge queued, in one save.
    /// Answers whether the purge was queued.
    @discardableResult
    public func discard(batch: String, purge: OutboxEntry) throws -> Bool {
        let held = file.versions[purge.key] != nil || inFlight?.batch == batch
        try change { file in
            file.entries.removeAll { $0.batch == batch }
            if held { file.entries.append(purge) }
        }
        return held
    }

    /// Drops a batch's waiting writes and queues `purge` in one save: a
    /// batch deleted on the device whatever the server holds.
    public func purge(batch: String, with purge: OutboxEntry) throws {
        try change { file in
            file.entries.removeAll { $0.batch == batch }
            file.entries.append(purge)
        }
    }

    /// A record outside any batch deleted on the device: any write of it
    /// still waiting dropped and its purge queued, in one save.
    public func delete(_ purge: OutboxEntry) throws {
        try change { file in
            file.entries.removeAll { $0.batch == nil && $0.key == purge.key }
            file.entries.append(purge)
        }
    }

    /// The records outside any batch whose purge waits, as `kind/id`: what
    /// a read of them leaves out until the purge lands.
    public var waitingDeletes: Set<String> {
        Set(file.entries.filter { $0.method == .purge && $0.batch == nil }.map(\.key))
    }

    /// Takes back a record's purge that has not gone yet (it was added back
    /// before its delete reached the server).
    public func withdrawDelete(_ kind: String, _ id: String) throws {
        let key = "\(kind)/\(id)"
        try change(queues: false) { file in
            file.entries.removeAll { $0.method == .purge && $0.batch == nil && $0.key == key && $0.id != inFlight?.id }
        }
    }

    /// Returns once no purge of the record is on the wire, or after `limit`:
    /// a purge already sent cannot be taken back, so what follows it waits
    /// for it to land.
    public func settle(_ kind: String, _ id: String, limit: Duration = .seconds(30)) async {
        let key = "\(kind)/\(id)"
        let clock = ContinuousClock()
        let deadline = clock.now + limit
        while inFlight?.key == key, inFlight?.method == .purge, clock.now < deadline {
            try? await Task.sleep(nanoseconds: 50_000_000)
        }
    }

    /// A guarded edit (an entry with `baseVersion`), kept on disk before it
    /// returns. The last write of the same record outside any batch, when it
    /// is a guarded edit or create still waiting (not on the wire, not
    /// parked), takes this one on top, so edits made offline go as one write
    /// under the first one's version and a create never sent takes the
    /// edit into its body. Anything else (a parked conflict or refusal, a
    /// Keep My Edit going without a version, a create sent before, which
    /// may have landed) is left alone, and the edit queues behind it under
    /// its own version.
    public func edit(_ entry: OutboxEntry) throws {
        guard let patch = entry.properties, !patch.isEmpty else { return }
        try change { file in
            if let index = file.entries.lastIndex(where: { $0.batch == nil && $0.key == entry.key }),
                file.entries[index].id != inFlight?.id, !file.entries[index].parked, !file.entries[index].sent,
                file.entries[index].baseVersion != nil, file.entries[index].method != .purge, file.entries[index].method != .delete
            {
                var merged = file.entries[index].properties ?? JSONObject()
                for (key, value) in patch {
                    if file.entries[index].method == .put, value == .null { merged[key] = nil } else { merged[key] = value }
                }
                file.entries[index].properties = merged
                return
            }
            file.entries.append(entry)
        }
    }

    /// The records of `kind` outside any batch whose writes wait, by id, as
    /// what they will set. A parked write is not laid over: during a
    /// conflict the record shows as the server holds it, which Use Theirs
    /// keeps.
    public func waiting(kind: String) -> [String: WaitingWrite] {
        var out: [String: WaitingWrite] = [:]
        for entry in file.entries where entry.batch == nil && entry.kind == kind && !entry.parked {
            switch entry.method {
            case .purge, .delete:
                out[entry.recordID] = nil
            case .put, .patch:
                var current = out[entry.recordID] ?? WaitingWrite(creates: entry.method == .put, properties: JSONObject())
                for (key, value) in entry.properties ?? JSONObject() {
                    current.properties[key] = value
                }
                out[entry.recordID] = current
            }
        }
        return out
    }

    // MARK: The owner's answers

    /// The owner's answer to a conflicting edit: `keepMine` sends it again
    /// without a version, so the properties it changed replace the server's
    /// and the rest stay as the other writer left them; otherwise it is
    /// dropped and the server's record stands.
    public func resolve(_ id: UUID, keepMine: Bool) throws {
        try change { file in
            guard let index = file.entries.firstIndex(where: { $0.id == id }) else { return }
            if keepMine {
                file.entries[index].baseVersion = nil
                file.entries[index].guarded = false
                file.entries[index].conflict = false
                file.entries[index].parked = false
                file.entries[index].lastError = nil
            } else {
                file.entries.remove(at: index)
            }
        }
    }

    /// Sends a parked write again at the next flush.
    public func retry(_ id: UUID) throws {
        try change { file in
            guard let index = file.entries.firstIndex(where: { $0.id == id }) else { return }
            file.entries[index].parked = false
        }
    }

    /// Gives up a parked write and, when it belongs to a batch, every write
    /// of that batch still waiting behind it.
    public func discard(_ id: UUID) throws {
        try change { file in
            guard let entry = file.entries.first(where: { $0.id == id }) else { return }
            if let batch = entry.batch {
                file.entries.removeAll { $0.batch == batch }
            } else {
                file.entries.removeAll { $0.id == id }
            }
        }
    }

    /// Forgets everything: another repository's data in this folder. A
    /// flush in progress stops at its next step without writing. A file
    /// that still cannot be read is set aside first, never written over;
    /// one that cannot be set aside either stays, and the reset throws.
    public func reset() throws {
        if !readAgain() {
            do {
                unreadable = try folder.setAside(name, in: area)
                unavailable = nil
            } catch {
                throw OutboxNotSaved(reason: unavailable ?? error.localizedDescription)
            }
        }
        generation += 1
        state = .idle
        try change { $0 = File() }
    }

    // MARK: Sending

    /// Sends what waits, in order. A write the server refuses for itself is
    /// parked with its words and holds back the rest of its batch; the
    /// network, a busy server or the token stop the run, and nothing is lost.
    /// Writes queued while it runs are sent in the same run.
    @discardableResult
    public func flush(_ writer: any RecordWriter) async -> OutboxState {
        guard !flushing, readAgain() else { return state }
        flushing = true
        announce()
        defer {
            flushing = false
            inFlight = nil
            if landedUnsaved { try? save() }
            announce()
        }
        let run = generation
        var tried = Set<UUID>()
        var refusal: String?
        while let entry = next(skipping: tried) {
            tried.insert(entry.id)
            if entry.method == .put, entry.baseVersion != nil, entry.batch == nil, !entry.sent {
                // Kept on disk before it goes: `edit` folds an edit into a
                // create outside any batch that never went, and one folded
                // into a create whose answer was lost would be counted as
                // landed with it.
                commit { file in
                    guard let index = file.entries.firstIndex(where: { $0.id == entry.id }) else { return }
                    file.entries[index].sent = true
                }
            }
            inFlight = entry
            let outcome: Result<Landed, any Error>
            do {
                outcome = .success(try await send(entry, writer, run: run))
            } catch {
                outcome = .failure(await overtaken(entry, error, writer, run: run))
            }
            inFlight = nil
            guard run == generation else { return state }
            switch outcome {
            case let .success(landed):
                commit(replayable: entry.method == .put) { file in
                    if entry.method == .purge || entry.method == .delete {
                        file.versions[entry.key] = nil
                        file.chains[entry.key] = nil
                    } else if let made = landed.made {
                        if let base = entry.baseVersion {
                            // A create asserted 0 itself; an edit, the end of the chain.
                            let asserted = entry.method == .put ? base : file.asserted(entry.key, from: base)
                            file.moved(entry.key, from: asserted, to: made)
                        } else if let seen = file.versions[entry.key], made == seen + 1 {
                            // Nothing else wrote the record between the
                            // version last seen and this write, so an edit
                            // made on that one goes on this one's.
                            file.moved(entry.key, from: seen, to: made)
                        }
                        file.versions[entry.key] = landed.now ?? made
                    }
                    file.entries.removeAll { $0.id == entry.id }
                }
                landedIDs.append(entry.id)
                if landedIDs.count > Self.landedLimit { landedIDs.removeFirst(landedIDs.count - Self.landedLimit) }
            case let .failure(error):
                switch Self.classify(error) {
                case .drop:
                    commit { $0.entries.removeAll { $0.id == entry.id } }
                case let .stop(stopped):
                    state = stopped
                    return stopped
                case let .hold(words):
                    commit { file in
                        guard let index = file.entries.firstIndex(where: { $0.id == entry.id }) else { return }
                        file.entries[index].attempts += 1
                        file.entries[index].lastError = words
                    }
                case let .park(words), let .conflict(words):
                    let conflict = Self.classify(error) == .conflict(words)
                    commit { file in
                        guard let index = file.entries.firstIndex(where: { $0.id == entry.id }) else { return }
                        file.entries[index].attempts += 1
                        file.entries[index].lastError = words
                        file.entries[index].parked = true
                        file.entries[index].conflict = conflict
                    }
                    refusal = words
                }
            }
        }
        if refusal == nil, let parked = file.entries.first(where: \.parked) { refusal = parked.lastError ?? "" }
        state = refusal.map(OutboxState.refused) ?? .sent
        return state
    }

    /// The first entry not tried in this run that nothing parked or earlier
    /// holds back (`Holds`).
    private func next(skipping tried: Set<UUID>) -> OutboxEntry? {
        var holds = Holds()
        for entry in file.entries {
            // A write tried and still here was refused or parked: the rest of its batch, and its record's later
            // writes, wait.
            if holds.holds(entry) || entry.parked || tried.contains(entry.id) {
                holds.hold(entry)
                continue
            }
            return entry
        }
        return nil
    }

    /// The version the server creates every record at.
    private static let createdVersion = 1

    /// What a write that landed leaves: the version it made, which the chain
    /// moves a later edit's base along, and the version the record is at
    /// now where that is another, read since.
    private struct Landed {
        var made: Int?
        var now: Int?

        init(_ made: Int?, now: Int? = nil) {
            self.made = made
            self.now = now
        }
    }

    /// One write, answering what it left on the server. The versions it reads
    /// on the way are kept only while the run is current.
    private func send(_ entry: OutboxEntry, _ writer: any RecordWriter, run: Int) async throws -> Landed {
        let properties = entry.properties ?? JSONObject()
        switch entry.method {
        case .put where entry.baseVersion != nil:
            // A create at an id the device chose, refused if one is there.
            do {
                return Landed(
                    try await writer.write("PUT", entry.kind, entry.recordID, properties: properties, ifVersion: entry.baseVersion ?? 0))
            } catch let error as ServerError where error.status == 409 && error.code == "conflict" {
                // The row there is this create's earlier try, its answer
                // lost: the create landed. Sent again, its properties would
                // land over whatever another device wrote since, so the row
                // is read instead. The create made the version every record
                // is created at, so an edit queued on it is sent on that one
                // and parks if the record moved since. A row deleted since
                // leaves the record's later writes to park on its 404.
                return Landed(Self.createdVersion, now: try await writer.version(entry.kind, entry.recordID))
            }
        case .put:
            return Landed(try await writer.write("PUT", entry.kind, entry.recordID, properties: properties, ifVersion: nil))
        case .patch where entry.baseVersion != nil:
            // The owner's edit, on what they saw: never merged over.
            let version = file.asserted(entry.key, from: entry.baseVersion ?? 0)
            do {
                return Landed(try await writer.write("PATCH", entry.kind, entry.recordID, properties: properties, ifVersion: version))
            } catch let error as ServerError where error.status == 409 {
                throw EditConflict(kind: entry.kind, id: entry.recordID, server: error.text)
            }
        case .patch:
            do {
                let version = entry.guarded ? try await knownVersion(entry, writer, run: run) : nil
                return Landed(try await writer.write("PATCH", entry.kind, entry.recordID, properties: properties, ifVersion: version))
            } catch let error as ServerError where error.status == 409 && entry.guarded {
                // Somebody wrote it since: read it, and send the change again
                // on top, once.
                let version = try await writer.version(entry.kind, entry.recordID)
                return Landed(try await writer.write("PATCH", entry.kind, entry.recordID, properties: properties, ifVersion: version))
            }
        case .purge:
            do {
                try await writer.purge(entry.kind, entry.recordID, ifVersion: entry.guarded ? file.versions[entry.key] : nil)
            } catch let error as ServerError where error.status == 409 {
                try await writer.purge(entry.kind, entry.recordID, ifVersion: nil)
            }
            return Landed(nil)
        case .delete:
            do {
                try await writer.delete(entry.kind, entry.recordID, ifVersion: entry.guarded ? file.versions[entry.key] : nil)
            } catch let error as ServerError where error.status == 409 {
                try await writer.delete(entry.kind, entry.recordID, ifVersion: nil)
            }
            return Landed(nil)
        }
    }

    /// A write the record has moved past: a newer delivery of it landed
    /// first, and this one is stale.
    private struct Overtaken: Error {}

    /// The failure a run classifies: a refusal at the write's `revision` is
    /// `Overtaken` where the stored record holds a later one (decision 0162),
    /// and the read's own failure where it could not be read. The envelope
    /// says only `validation`, so the stored revision is read and compared,
    /// never the server's words.
    private func overtaken(_ entry: OutboxEntry, _ error: any Error, _ writer: any RecordWriter, run: Int) async -> any Error {
        guard run == generation, let server = error as? ServerError, server.code == "validation",
            server.problemDetails.contains(where: { $0.path == "props.revision" }),
            let mine = entry.properties?["revision"]?.decimal
        else { return error }
        do {
            guard let stored = try await writer.stored(entry.kind, entry.recordID)?.properties["revision"]?.decimal, stored > mine
            else { return error }
            return Overtaken()
        } catch {
            return error
        }
    }

    private func knownVersion(_ entry: OutboxEntry, _ writer: any RecordWriter, run: Int) async throws -> Int? {
        if let known = file.versions[entry.key] { return known }
        guard let version = try await writer.version(entry.kind, entry.recordID) else {
            // The record is gone: a guarded patch of nothing is refused, and
            // parked for the owner.
            throw ServerError(status: 404, code: "not_found", message: "\(entry.kind)/\(entry.recordID) is not on your substrate any more.")
        }
        if run == generation { commit { $0.versions[entry.key] = version } }
        return version
    }

    enum Verdict: Equatable {
        case drop
        /// Parked for the owner to choose: the record changed on the server
        /// since the version an edit was made on.
        case conflict(String)
        case stop(OutboxState)
        /// Left queued, its batch held for the rest of the run.
        case hold(String)
        case park(String)
    }

    /// What a failed write means for the run.
    static func classify(_ error: any Error) -> Verdict {
        switch error {
        case is Overtaken:
            return .drop
        case is SessionExpired:
            return .stop(.signedOut)
        case is InsufficientScope:
            return .stop(.needsApproval)
        case let conflict as EditConflict:
            return .conflict(conflict.localizedDescription)
        case let server as ServerError:
            if server.status == 429 || server.status >= 500 { return .stop(.offline(server.text)) }
            // Moved again since the read: it waits for the next run.
            if server.status == 409 { return .hold(server.text) }
            return .park(server.text)
        case let transport as TransportError where (transport.status ?? 500) >= 500 || transport.status == nil:
            return .stop(.offline(transport.text))
        case let url as URLError:
            return .stop(.offline(url.localizedDescription))
        default:
            return .park(error.localizedDescription)
        }
    }

    // MARK: Saving

    /// A change the caller asked for: saved before it returns, and undone in
    /// memory when the save fails, so the queue never claims what the disk
    /// does not hold. One that `queues` moves the revision a reader starts
    /// a flush on. Refused while the file cannot be read.
    private func change(queues: Bool = true, _ edit: (inout File) -> Void) throws {
        guard readAgain() else { throw OutboxNotSaved(reason: unavailable ?? "") }
        let before = file
        edit(&file)
        do {
            try save()
        } catch {
            file = before
            announce()
            throw OutboxNotSaved(reason: error.localizedDescription)
        }
        syncRefusalState()
        if queues { revision += 1 }
        announce()
    }

    private func syncRefusalState() {
        if case .refused = state, file.entries.first(where: \.parked) == nil {
            state = file.entries.isEmpty ? .sent : .idle
        }
    }

    /// A change the flush makes after the server answered: kept in memory
    /// whatever the disk says, since the server holds it now, and saved
    /// again with the next change. A failed save is reported in
    /// `saveProblem`; at worst a write is sent again after a relaunch, which
    /// every write here survives.
    ///
    /// A landed write that is safe to send again (a PUT, which merges or,
    /// as a create, meets its own row and reads it) is saved at most once a
    /// second and when the flush ends: every save rewrites the whole queue,
    /// and an import queues thousands of them.
    private func commit(replayable: Bool = false, _ edit: (inout File) -> Void) {
        edit(&file)
        let now = ContinuousClock.now
        if replayable, let last = lastLandedSave, now - last < .seconds(1) {
            landedUnsaved = true
            return
        }
        lastLandedSave = now
        try? save()
        announce()
    }

    private func save() throws {
        // The queue in memory is not the file's while the file cannot be
        // read: nothing saves it over the file.
        if let unavailable { throw OutboxNotSaved(reason: unavailable) }
        do {
            try Self.write(file, to: folder, name: name, area: area)
            saveProblem = nil
            landedUnsaved = false
            waiting?.cancel()
            waiting = nil
        } catch {
            saveProblem = error.localizedDescription
            throw error
        }
    }

    private static func write(_ file: File, to folder: RepositoryFolder, name: String, area: FolderArea) throws {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.withoutEscapingSlashes, .sortedKeys]
        try folder.write(encoder.encode(file), to: name, in: area)
    }
}
