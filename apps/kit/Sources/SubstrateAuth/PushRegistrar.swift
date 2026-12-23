import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateDevice

#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// An install's registration with its publisher's push relay, kept in the
/// secure store beside the session: for one sign-in (its token's id), the
/// registration the server confirmed, the attempts it may hold, and the
/// generations of earlier ones still accepted. Nothing in it is a secret the
/// relay or the server lacks; it is kept beside the session so it goes where
/// the session goes.
public struct PushState: Codable, Equatable, Sendable {
    /// One registration: what was sent to the relay, what it sealed, and
    /// when.
    public struct Registration: Codable, Equatable, Sendable {
        /// Picked at random for this registration: every push of it carries
        /// it back, so a push meant for another opens and offers nothing.
        public var generation: String
        public var relay: String
        /// The public half of the key the server signs this sign-in's pushes
        /// with, as the server answered it.
        public var publicKey: String
        /// Apple's token for the install.
        public var deviceToken: String
        public var environment: PushEnvironment
        public var notifies: [String]
        public var registeredAt: Date
        /// What the relay sealed for it, once it answered: the device record's
        /// `pushKey`, so a put whose answer was lost is made again with the
        /// same key.
        public var pushKey: String?

        public init(
            generation: String, relay: String, publicKey: String, deviceToken: String, environment: PushEnvironment, notifies: [String],
            registeredAt: Date, pushKey: String? = nil
        ) {
            self.generation = generation
            self.relay = relay
            self.publicKey = publicKey
            self.deviceToken = deviceToken
            self.environment = environment
            self.notifies = notifies
            self.registeredAt = registeredAt
            self.pushKey = pushKey
        }
    }

    /// A generation of an earlier registration of this sign-in, accepted
    /// until `until`: an event id lives 24 hours, so a push sent under it may
    /// still be delivered, tapped or acted on that long.
    public struct Retired: Codable, Equatable, Sendable {
        public var generation: String
        public var until: Date

        public init(generation: String, until: Date) {
            self.generation = generation
            self.until = until
        }
    }

    /// How long a replaced or given-up generation stays accepted: the life
    /// of an event id.
    public static let retirement: TimeInterval = 24 * 3600
    /// How long after it was sent a put may still land on the server: a
    /// request the server accepted commits within its lifetime. A delete is
    /// final only once it was sent this long after the last put.
    public static let putLifetime: TimeInterval = 120
    /// How far a put's saved time may fall short of its true send: the time
    /// is taken just before the request goes out, and saved first, and the
    /// put is sent only where that save ended within this.
    public static let sendSkew: TimeInterval = 1
    /// How many recent puts are kept, one per registration.
    static let recentPuts = 8

    /// Until when a put stamped `at` may still land.
    static func landsBy(_ at: Date) -> Date { at.addingTimeInterval(putLifetime + sendSkew) }
    /// How many unconfirmed attempts are kept: an older one goes to
    /// `previous`.
    static let attempts = 4

    /// The sign-in the registrations are for: its device record is named by
    /// this token's id.
    public var tokenID: String
    /// The registration whose put the server answered.
    public var current: Registration?
    /// Attempts made since, oldest first. One with a `pushKey` was put, or
    /// was about to be, and the server may hold it with the answer lost: its
    /// generation is accepted and the install counts as registered until a
    /// later put or a delete is confirmed.
    public var pending: [Registration]
    public var previous: [Retired]
    /// One put of this sign-in's device record: whose, and when it was sent.
    public struct Put: Codable, Equatable, Sendable {
        public var generation: String
        public var at: Date

        public init(generation: String, at: Date) {
            self.generation = generation
            self.at = at
        }
    }

    /// The puts sent less than `putLifetime` ago, any of which may still
    /// land: each saved before it is sent, so one whose answer was lost is
    /// known.
    public var puts: [Put]
    /// A registration given up whose delete may not be final: a put sent
    /// less than `putLifetime` before it may still land and make the record
    /// again. Then it is deleted again on a sync from this time on.
    public var deleteAgainAt: Date?
    /// The current registration, answered, may not be settled: an earlier
    /// registration's put, sent less than `putLifetime` before its own, may
    /// still land after it and leave the record holding the earlier key.
    /// Then it is put again, the same key and generation, on a sync from
    /// this time on.
    public var putAgainAt: Date?

    public init(
        tokenID: String, current: Registration? = nil, pending: [Registration] = [], previous: [Retired] = [], puts: [Put] = [],
        deleteAgainAt: Date? = nil, putAgainAt: Date? = nil
    ) {
        self.tokenID = tokenID
        self.current = current
        self.pending = pending
        self.previous = previous
        self.puts = puts
        self.deleteAgainAt = deleteAgainAt
        self.putAgainAt = putAgainAt
    }

    /// When the last put was sent, of any registration.
    var lastPutAt: Date? { puts.map(\.at).max() }

    /// The puts that can no longer land are dropped.
    mutating func prunePuts(at now: Date) {
        puts.removeAll { now >= Self.landsBy($0.at) }
    }

    /// A put of `made` about to be sent at `now`: one entry per registration,
    /// its time the latest, and at most `recentPuts` of them, the newest.
    mutating func sending(_ made: Registration, at now: Date) {
        prunePuts(at: now)
        puts.removeAll { $0.generation == made.generation }
        puts.append(Put(generation: made.generation, at: now))
        puts = Array(puts.sorted { $0.at < $1.at }.suffix(Self.recentPuts))
    }

    /// `made`'s put, sent at `sent`, was answered: settled unless another
    /// registration's put went out less than `putLifetime` before it, in
    /// which case it is put again once that one can no longer land.
    mutating func answered(_ made: Registration, sent: Date) {
        let earlier = puts.filter { $0.generation != made.generation && $0.at <= sent }.map(\.at).max()
        putAgainAt = earlier.map(Self.landsBy).flatMap { $0 > sent ? $0 : nil }
    }

    /// The server pushes, or may push, to this install. Not while a
    /// registration given up is only retiring: the app then posts its own
    /// notifications, and a late put may bring a push beside one for a
    /// moment.
    public var held: Bool { current != nil || pending.contains { $0.pushKey != nil } }

    /// The registration the server holds or may hold, the newest attempt
    /// first.
    public var latest: Registration? { pending.last { $0.pushKey != nil } ?? current }

    /// Whether a push's generation is one of this sign-in's registrations, or
    /// one retired less than a day ago.
    public func accepts(_ generation: String, at now: Date) -> Bool {
        guard !generation.isEmpty else { return false }
        if current?.generation == generation || pending.contains(where: { $0.generation == generation }) { return true }
        return previous.contains { $0.generation == generation && $0.until > now }
    }

    /// Every registration made so far retired, each for a day, and none held.
    mutating func retireAll(at now: Date) {
        let until = now.addingTimeInterval(Self.retirement)
        previous += ([current].compactMap { $0 } + pending).map { Retired(generation: $0.generation, until: until) }
        current = nil
        pending = []
        prune(at: now)
    }

    /// `made` is what the server holds now: what it replaced is retired.
    mutating func confirm(_ made: Registration, at now: Date) {
        let until = now.addingTimeInterval(Self.retirement)
        previous += ([current].compactMap { $0 } + pending).filter { $0.generation != made.generation }
            .map { Retired(generation: $0.generation, until: until) }
        current = made
        pending = []
        prune(at: now)
    }

    mutating func prune(at now: Date) {
        previous.removeAll { $0.until <= now }
        while pending.count > Self.attempts {
            let oldest = pending.removeFirst()
            previous.append(Retired(generation: oldest.generation, until: now.addingTimeInterval(Self.retirement)))
        }
    }
}

extension PushState {
    /// A state an earlier build saved: the puts it does not name are none.
    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        self.init(
            tokenID: try container.decode(String.self, forKey: .tokenID),
            current: try container.decodeIfPresent(Registration.self, forKey: .current),
            pending: try container.decode([Registration].self, forKey: .pending),
            previous: try container.decode([Retired].self, forKey: .previous),
            puts: try container.decodeIfPresent([Put].self, forKey: .puts) ?? [],
            deleteAgainAt: try container.decodeIfPresent(Date.self, forKey: .deleteAgainAt),
            putAgainAt: try container.decodeIfPresent(Date.self, forKey: .putAgainAt))
    }
}

/// Whether a push belongs to the sign-in in use.
public enum PushVerdict: Sendable, Equatable {
    /// Its generation is one of this sign-in's registrations.
    case accepted
    /// It is another sign-in's, a signed-out one's, or one this install no
    /// longer accepts.
    case refused
    /// The Keychain could not be read (before the first unlock after a
    /// restart): nothing can be said either way.
    case unknown
}

/// What a push's generation is to this install, with what it may then do,
/// from one read of the session and of the state: the client and the
/// repository are those of the very session that accepted it, so nothing a
/// push asks for is sent with a session read after a switch.
public struct PushAcceptance: Sendable {
    public var verdict: PushVerdict
    /// The accepting session's client; nil unless `accepted`.
    public var client: SubstrateClient?
    /// The accepting session's repository, as `Session.identity` names it;
    /// nil unless `accepted`.
    public var identity: String?
    /// What the accepting session holds; nil for a personal sign-in's, and
    /// unless `accepted`.
    public var grants: Grants?

    public init(_ verdict: PushVerdict, client: SubstrateClient? = nil, identity: String? = nil, grants: Grants? = nil) {
        self.verdict = verdict
        self.client = verdict == .accepted ? client : nil
        self.identity = verdict == .accepted ? identity : nil
        self.grants = verdict == .accepted ? grants : nil
    }
}

/// What the app's engine knows of its pushes, read without the network.
public struct PushFacts: Codable, Equatable, Sendable {
    /// Where the last attempt to register stands.
    public enum Standing: String, Codable, Sendable, CaseIterable {
        /// Registered: the server pushes to this install.
        case registered
        /// The server does not list the `push` feature.
        case notListed = "not_listed"
        /// The person turned both notification switches off.
        case switchedOff = "switched_off"
        /// The person has not allowed notifications.
        case notPermitted = "not_permitted"
        /// The build is not entitled to pushes (a local build, or the Mac).
        case notEntitled = "not_entitled"
        /// No relay: the build names none, the sign-in is no verified app's
        /// (a password sign-in), or the publisher's document names none.
        case noRelay = "no_relay"
        /// The operator turned push off.
        case off
        /// The build, the publisher's document and the server name
        /// different relays.
        case unmatched
        /// The relay or the server refused the registration for good.
        case refused
        /// Something could not be read or written now; the next launch or
        /// background refresh tries again.
        case unavailable
        /// Not asked yet in this launch.
        case unknown
        /// The Keychain could not be read (before the first unlock after a
        /// restart): nothing was changed, and nothing can be said of what
        /// is held. The app keeps what it last knew.
        case unreadable
    }

    public var standing: Standing
    /// A registration is held: the server may push to this install, so the
    /// app posts no notification of its own for what a push says.
    public var held: Bool
    public var environment: PushEnvironment?
    /// When the registration in use was made.
    public var since: Date?
    /// Apple's token, in a `development` build alone, so the relay's
    /// operator can send it one test push. Never in a diagnostics file.
    public var deviceToken: String?

    public init(standing: Standing, held: Bool = false, environment: PushEnvironment? = nil, since: Date? = nil, deviceToken: String? = nil) {
        self.standing = standing
        self.held = held
        self.environment = environment
        self.since = since
        self.deviceToken = deviceToken
    }
}

/// What the person and the server want, as the app last said it
/// (`PushRegistrar.want`): read by each attempt when it runs, never when it
/// was queued, so an attempt queued earlier does what a fresh one would.
struct PushWish: Sendable {
    /// The server lists the `push` feature.
    var listed: Bool
    /// The events the person wants pushed (`replies`, `requests`); none is
    /// both switches off.
    var notifies: [String]
    /// Whether the person allows notifications, asked when the attempt runs.
    var permitted: @Sendable () async -> Bool
}

/// A wish and a permission at once, for tests.
struct PushAsk: Equatable, Sendable {
    var listed: Bool
    var notifies: [String]
    var permitted: Bool
}

/// Registers an install with its publisher's relay and keeps its device
/// record, for the session in a store: the kit's half of pushes, which an
/// app runs at launch, at each background refresh and when its switches or
/// its permission change (`sync`), at sign-out (`signOut`), and when a
/// notification is opened or acted on (`acceptance(of:)`).
///
/// It registers only where three name the same relay: the build
/// (`buildRelay`, stamped at release), the publisher's authority document at
/// the origin of the app's client id, and the server, which answers the
/// relay it will send this token's pushes to. A mismatch, or a document or
/// a server that says there is none, gives up a registration it holds.
public struct PushRegistrar: Sendable {
    public let sessions: SessionStore
    public let device: (any PushRegistration)?
    public let transport: any HTTPTransport
    /// The relay the build names; nil or `none` for a build that registers
    /// nowhere.
    public let buildRelay: String?
    /// The app's own client id: the publisher's document lists the app by
    /// it.
    public let clientID: String
    public let now: @Sendable () -> Date
    public let generation: @Sendable () -> String
    /// Shared by every copy of this value: the attempts in flight, and the
    /// sign-ins being signed out.
    let control = PushControl()

    /// How long a registration is used before it is made again: well inside
    /// the relay's 90 days, and how installs move to a new seal key.
    public static let renewal: TimeInterval = 30 * 24 * 3600

    public init(
        sessions: SessionStore, device: (any PushRegistration)?, transport: any HTTPTransport = URLSessionTransport.push,
        buildRelay: String?, clientID: String, now: @escaping @Sendable () -> Date = { Date() },
        generation: (@Sendable () -> String)? = nil
    ) {
        self.sessions = sessions
        self.device = device
        self.transport = transport
        self.buildRelay = buildRelay
        self.clientID = clientID
        self.now = now
        self.generation = generation ?? { randomBase64URL(bytes: 16) }
    }

    /// Where the state is kept, beside the session.
    public var account: String { sessions.account + ".push" }

    // MARK: Reading

    /// The state as kept; nil where none is, or it could not be read.
    public func state() async -> PushState? {
        guard case let .found(state) = await stored() else { return nil }
        return state
    }

    /// The state as kept, telling an item that is not there (or that no
    /// longer decodes, which is as good as none) from a Keychain that could
    /// not answer, which says nothing of what is there.
    enum Stored {
        case found(PushState)
        case missing
        case failed
    }

    func stored() async -> Stored {
        switch await sessions.data(account: account) {
        case let .found(data): (try? JSONDecoder().decode(PushState.self, from: data)).map(Stored.found) ?? .missing
        case .missing: .missing
        case .failed: .failed
        }
    }

    /// What is kept, for the engine, without the network.
    public func facts() async -> PushFacts {
        let session: Session
        switch await sessions.read() {
        case let .found(found): session = found
        case .missing: return PushFacts(standing: .unknown)
        case .failed: return PushFacts(standing: .unreadable)
        }
        switch await stored() {
        case let .found(state) where state.tokenID == session.tokenID && state.held: return facts(.registered, state)
        case .failed: return PushFacts(standing: .unreadable)
        case .found, .missing: return PushFacts(standing: .unknown)
        }
    }

    /// Whether a push's generation belongs to the sign-in in use: its
    /// current registration, an attempt the server may hold, or one retired
    /// less than a day ago. A push for an earlier registration of this
    /// install (another server, another sign-in, one signed out) opens
    /// nothing, fetches nothing and offers no action. Where the Keychain
    /// cannot be read (before the first unlock) it is `unknown`, which is not
    /// another sign-in's.
    ///
    /// The session and the state are each read once, and an accepted push
    /// carries the client and the repository of that same session: a write
    /// it asks for goes with them or not at all, never with a session read
    /// again later, which may be another sign-in's.
    public func acceptance(of generation: String) async -> PushAcceptance {
        let session: Session
        switch await sessions.read() {
        case let .found(found): session = found
        case .missing: return PushAcceptance(.refused)
        case .failed: return PushAcceptance(.unknown)
        }
        switch await stored() {
        case let .found(state):
            guard state.tokenID == session.tokenID, !control.isLeaving(session.tokenID), state.accepts(generation, at: now()) else {
                return PushAcceptance(.refused)
            }
            return PushAcceptance(
                .accepted, client: SubstrateClient(session, transport: transport), identity: session.identity, grants: session.grants)
        case .missing: return PushAcceptance(.refused)
        case .failed: return PushAcceptance(.unknown)
        }
    }

    public func verdict(_ generation: String) async -> PushVerdict { await acceptance(of: generation).verdict }

    public func accepts(_ generation: String) async -> Bool { await verdict(generation) == .accepted }

    // MARK: Registering

    /// What is wanted from now on: the app says it whenever it changes (a
    /// switch, the permission, the server's document), before it asks for a
    /// sync. Every attempt reads the newest when it runs.
    public func want(listed: Bool, notifies: [String], permitted: @escaping @Sendable () async -> Bool) {
        control.want(PushWish(listed: listed, notifies: notifies, permitted: permitted))
    }

    /// Brings the server and the Keychain into line with what is wanted
    /// when the attempt runs (`want`), for the sign-in of `tokenID`, and
    /// answers where it stands. The caller names the sign-in it asks for as
    /// it asks, never later: run once another is in use, the attempt does
    /// nothing; and it saves and puts nothing for one being signed out. The
    /// attempt is queued behind the registrar's other work and runs to its
    /// end, whether or not its caller still waits.
    public func sync(tokenID: String?) async -> PushFacts {
        await control.enqueue { await register(for: tokenID) }.value
    }

    /// `want` and `sync` at once, for the sign-in kept now, for tests.
    func sync(_ ask: PushAsk) async -> PushFacts {
        want(listed: ask.listed, notifies: ask.notifies, permitted: { ask.permitted })
        guard case let .found(session) = await sessions.read() else { return await sync(tokenID: nil) }
        return await sync(tokenID: session.tokenID)
    }

    /// The client the registrar's own requests go with: each ends within the
    /// transport's limit, and a busy server is not waited out, so an attempt
    /// always ends.
    private func pushClient(_ session: Session) -> SubstrateClient {
        var client = SubstrateClient(session, transport: transport)
        client.pause = { _ in throw URLError(.timedOut) }
        return client
    }

    private func register(for bound: String?) async -> PushFacts {
        let session: Session
        switch await sessions.read() {
        case let .found(found): session = found
        case .missing:
            // Nobody is signed in: what is kept is no sign-in's any more.
            if bound == nil { try? await clear() }
            return PushFacts(standing: .unknown)
        case .failed: return PushFacts(standing: .unreadable)
        }
        // Queued for another sign-in than the one in use now: nothing is
        // done for this one with what was meant for that.
        guard session.tokenID == bound, !control.isLeaving(session.tokenID), let wish = control.wanted else {
            return PushFacts(standing: .unknown)
        }
        let client = pushClient(session)
        // A Keychain that cannot answer is no absent registration: nothing
        // is made over what it may hold.
        var state: PushState?
        switch await stored() {
        case let .found(found): state = found
        case .missing: state = nil
        case .failed: return PushFacts(standing: .unreadable)
        }
        // Another sign-in's registration: its device goes with its token.
        if let held = state, held.tokenID != session.tokenID {
            try? await clear()
            state = nil
        }
        guard wish.listed else { return await giveUp(.notListed, state, client) }
        guard !wish.notifies.isEmpty else { return await giveUp(.switchedOff, state, client) }
        guard await wish.permitted() else { return await giveUp(.notPermitted, state, client) }
        guard let device, let environment = device.environment() else { return await giveUp(.notEntitled, state, client) }
        guard let build = buildRelay, build != "none", PushRelay.endpoint(build, path: PushRelay.pushPath) != nil,
            let tokenID = session.tokenID, session.isApp
        else { return await giveUp(.noRelay, state, client) }

        let key: PushKey
        do {
            guard let published = try await PushRelay.published(clientID: clientID, transport: transport) else {
                return await giveUp(.noRelay, state, client)
            }
            switch try await client.pushKey() {
            case let .success(answer): key = answer
            case .failure(.noRelay): return await giveUp(.noRelay, state, client)
            case .failure(.off): return await giveUp(.off, state, client)
            }
            guard PushRelay.same(build, published), PushRelay.same(build, key.relay) else { return await giveUp(.unmatched, state, client) }
        } catch is SessionExpired {
            return await giveUp(.unavailable, state, client)
        } catch {
            return facts(.unavailable, state)
        }

        let deviceToken: String
        do {
            deviceToken = try await device.deviceToken()
        } catch {
            return facts(.unavailable, state)
        }
        let notifies = wish.notifies.sorted()
        func wanted(_ made: PushState.Registration) -> Bool {
            !Self.due(made, relay: build, publicKey: key.publicKey, deviceToken: deviceToken, environment: environment, notifies: notifies, now: now())
        }
        var next = state ?? PushState(tokenID: tokenID)

        // An attempt the server may hold, and still the one wanted: put again
        // with the key it was sealed, which lands the same record whether or
        // not the first put did.
        if let attempt = next.pending.last(where: { $0.pushKey != nil }), wanted(attempt) {
            return await put(attempt, &next, device: device, client: client)
        }
        // The confirmed one, still wanted, with nothing newer the server may
        // hold. Not settled while an earlier registration's put may still
        // land over it: put again, the same key and generation, once that
        // one no longer can. Its record may be gone (deleted by the server
        // after the relay refused a push, or by hand): then it is made again.
        if let current = next.current, !next.pending.contains(where: { $0.pushKey != nil }), wanted(current) {
            if let again = next.putAgainAt {
                guard now() >= again else { return facts(.registered, next) }
                return await put(current, &next, device: device, client: client)
            }
            do {
                if try await client.record(SubstrateClient.deviceKind, tokenID) != nil { return facts(.registered, next) }
            } catch {
                return facts(.registered, next)
            }
        }

        var made = PushState.Registration(
            generation: generation(), relay: build, publicKey: key.publicKey, deviceToken: deviceToken, environment: environment,
            notifies: notifies, registeredAt: now())
        next.pending.append(made)
        // What `held` is read from on every way out: the state last saved,
        // never an attempt only this run holds.
        guard await save(next, for: tokenID) else { return facts(.unavailable, state) }
        let saved = next
        do {
            made.pushKey = try await PushRelay.register(
                PushRelay.RegisterRequest(
                    platform: "apns", token: deviceToken, topic: device.topic, environment: environment.rawValue, publicKey: key.publicKey,
                    generation: made.generation),
                relay: build, transport: transport)
        } catch let refusal as PushRelay.Refusal where refusal.stops {
            return await giveUp(.refused, next, client)
        } catch {
            // It never reached the server: only it goes, and every earlier
            // attempt the server may hold stays accepted.
            next.pending.removeAll { $0.generation == made.generation }
            return facts(.unavailable, await save(next, for: tokenID) ? next : saved)
        }
        next.pending[next.pending.count - 1] = made
        // No put is sent for a key the Keychain did not keep.
        guard await save(next, for: tokenID) else { return facts(.unavailable, saved) }
        return await put(made, &next, device: device, client: client)
    }

    /// The device record put with `made`'s key, and `made` current once the
    /// server answers. A put that may have landed leaves it held. When it was
    /// sent is saved before it is sent: a delete is final only once a put can
    /// no longer land after it, and an answered put is settled only once no
    /// earlier registration's put can (`PushState.answered`).
    private func put(
        _ made: PushState.Registration, _ next: inout PushState, device: any PushRegistration, client: SubstrateClient
    ) async -> PushFacts {
        guard let pushKey = made.pushKey else { return facts(.unavailable, next) }
        // A sign-out under way: no put is started for it. One already sent
        // ends before the sign-out's delete starts, which is queued after.
        guard !control.isLeaving(next.tokenID) else { return PushFacts(standing: .unknown) }
        let unsent = next
        guard let sent = await stamp(made, &next) else { return facts(.unavailable, unsent) }
        do {
            try await client.putDevice(tokenID: next.tokenID, name: device.deviceName, platform: device.platform, pushKey: pushKey, notifies: made.notifies)
        } catch let refused as ServerError where refused.isPermanent {
            return await giveUp(.refused, next, client)
        } catch {
            return facts(.unavailable, next)
        }
        let before = next
        next.confirm(made, at: now())
        next.answered(made, sent: sent)
        // The record is this registration's now: nothing is left to delete.
        next.deleteAgainAt = nil
        guard await save(next, for: next.tokenID) else { return facts(.unavailable, before) }
        return facts(.registered, next)
    }

    /// Saves a put of `made` as sent now and answers its time, once the save
    /// is done and that time is still the time of sending (within
    /// `PushState.sendSkew`): a save that took longer is made again with a
    /// new time, so the two-minute rules count from the true send. A save
    /// that fails, or keeps ending late, sends nothing: nil.
    private func stamp(_ made: PushState.Registration, _ next: inout PushState) async -> Date? {
        for _ in 0 ..< 3 {
            var stamped = next
            let at = now()
            stamped.sending(made, at: at)
            guard await save(stamped, for: stamped.tokenID) else { return nil }
            next = stamped
            if now().timeIntervalSince(at) <= PushState.sendSkew { return at }
        }
        return nil
    }

    /// Whether a registration is made again: Apple's token, the relay, the
    /// public key, the environment or the switches changed, or it is 30 days
    /// old. A device record that is gone is the other reason, which `sync`
    /// reads from the server.
    public static func due(
        _ current: PushState.Registration, relay: String, publicKey: String, deviceToken: String, environment: PushEnvironment,
        notifies: [String], now: Date
    ) -> Bool {
        current.deviceToken != deviceToken || !PushRelay.same(current.relay, relay) || current.publicKey != publicKey
            || current.environment != environment || current.notifies.sorted() != notifies.sorted()
            || now.timeIntervalSince(current.registeredAt) >= renewal
    }

    // MARK: Giving up

    /// Signing out: the sign-in is marked as leaving, so no attempt saves or
    /// puts for it from now on, and its forgetting is queued behind the work
    /// in flight, which is not stopped: the device record deleted while the
    /// token may still delete it, then every registration of the sign-in
    /// forgotten, the current, the pending and the retired alike, so every
    /// push already delivered or still queued for it no longer matches. The
    /// sign-out waits for that at most `PushControl.signOutBound`, then
    /// returns, and the forgetting runs when its turn comes; nothing queued
    /// before it runs after it.
    ///
    /// The caller revokes the token after this (`LinkController.signOut`),
    /// and the server deletes a token's device with it. That covers what no
    /// order here can: a delete that fails, one that runs after the
    /// revocation, and a put whose answer the app gave up on that lands on
    /// the server after the delete. Once the revocation goes through no
    /// device is left; where it fails the token is still live, and so is a
    /// device it put.
    public func signOut(_ session: Session) async {
        control.leave(session.tokenID)
        // What was wanted was this sign-in's: the next says its own.
        control.forgetWish()
        let forgetting = control.enqueue { await forget(session) }
        _ = await PushControl.within(control.signOutBound) { await forgetting.value }
    }

    /// What a sign-out leaves to the queue, for its own sign-in alone: the
    /// device deleted and every registration retired, as a switch-off gives
    /// them up (`giveUp`), never another sign-in's. The state is kept, a
    /// delete that may not be final with it: should the app end before the
    /// session is removed, the next launch finishes the retirement. It goes
    /// once the session is (`retired`). Where the sign-out failed meanwhile
    /// (`signOutFailed`), nothing: the person is still signed in.
    private func forget(_ session: Session) async {
        guard control.isLeaving(session.tokenID), let tokenID = session.tokenID,
            case let .found(state) = await stored(), state.tokenID == tokenID
        else { return }
        _ = await retire(state, pushClient(session), leaving: true)
    }

    /// The session the sign-out was for is removed and its token revoked:
    /// the state kept for it goes, once its delete was final. One that was
    /// not stays, never to be put again; the next sign-in's first attempt
    /// forgets it, and the server deleted the device with the token.
    public func retired(_ session: Session) async {
        guard let tokenID = session.tokenID else { return }
        let forgetting = control.enqueue {
            guard case let .found(state) = await stored(), state.tokenID == tokenID, !state.held, state.deleteAgainAt == nil else { return }
            try? await clear()
        }
        _ = await PushControl.within(control.signOutBound) { await forgetting.value }
    }

    /// The sign-out did not go through (the session could not be removed):
    /// the person is still signed in, so attempts may start and save again
    /// for the sign-in, and the next one registers it anew.
    public func signOutFailed(_ session: Session) {
        control.stay(session.tokenID)
    }

    /// Stops using a registration: its device record deleted, then each
    /// generation retired for a day. Where the delete could not be made now
    /// the registration stays held, since the server may still push to it,
    /// and the next attempt deletes it. A delete sent less than
    /// `PushState.putLifetime` after the last put is not final, since that put
    /// may still land and make the record again: the state is kept retiring,
    /// and a sync from `deleteAgainAt` on deletes again. What it answers is
    /// what was saved: where the retirement could not be saved, the stored
    /// state, still held, and the next sync deletes again.
    private func giveUp(_ standing: PushFacts.Standing, _ state: PushState?, _ client: SubstrateClient) async -> PushFacts {
        guard let stored = state else { return PushFacts(standing: standing) }
        return facts(standing, await retire(stored, client))
    }

    /// The device record deleted and every registration of `stored` retired,
    /// answering the state saved: the retired one, or, where the delete could
    /// not be made now or the retirement not saved, `stored`. A delete sent
    /// before the last put can no longer land is not final: `deleteAgainAt`
    /// says when to delete again.
    ///
    /// - Parameter leaving: a sign-out's, which saves for its sign-in though
    ///   no attempt may any more, and forgets every generation: nothing of a
    ///   sign-in signed out is accepted again.
    private func retire(_ stored: PushState, _ client: SubstrateClient, leaving: Bool = false) async -> PushState {
        var next = stored
        let retiring = !stored.held && stored.deleteAgainAt != nil
        let early = retiring && stored.deleteAgainAt.map { now() < $0 } == true
        if stored.held || (retiring && !early) {
            let sent = now()
            do {
                try await client.delete(SubstrateClient.deviceKind, stored.tokenID)
                if let last = stored.lastPutAt, sent < PushState.landsBy(last) {
                    next.deleteAgainAt = PushState.landsBy(last)
                } else {
                    next.deleteAgainAt = nil
                }
            } catch is SessionExpired {
                // The token is gone, and its device with it.
                next.deleteAgainAt = nil
            } catch {
                return stored
            }
        }
        next.retireAll(at: now())
        // Nothing current is left to put again.
        next.putAgainAt = nil
        if leaving { next.previous = [] }
        guard next != stored else { return stored }
        guard await save(next, for: next.tokenID, leaving: leaving) else { return stored }
        return next
    }

    private func facts(_ standing: PushFacts.Standing, _ state: PushState?) -> PushFacts {
        guard let state, state.held, let latest = state.latest else { return PushFacts(standing: standing) }
        return PushFacts(
            standing: standing, held: true, environment: latest.environment, since: latest.registeredAt,
            deviceToken: latest.environment == .development ? latest.deviceToken : nil)
    }

    /// Saves unless the sign-in is being signed out, but for the sign-out's
    /// own retirement (`leaving`): a save of an attempt after the sign-out
    /// retired the registrations would bring one back. The puts that can no
    /// longer land are dropped first, whatever is saved.
    private func save(_ state: PushState, for tokenID: String, leaving: Bool = false) async -> Bool {
        var state = state
        state.prunePuts(at: now())
        guard leaving || !control.isLeaving(tokenID), let data = try? JSONEncoder().encode(state) else { return false }
        do {
            try await sessions.write(data, account: account)
            return true
        } catch {
            return false
        }
    }

    private func clear() async throws {
        try await sessions.delete(account: account)
    }
}

/// The registrar's work on the server and in the Keychain, what is wanted
/// of it, and the sign-ins being signed out: shared by every copy of one
/// registrar.
///
/// Every attempt and every sign-out's forgetting runs on one queue, in the
/// order it was queued, each to its end: nothing is cancelled or overtaken,
/// and a caller that stops waiting does not stop the work. What bounds a
/// wait is each request's own limit (`URLSessionTransport.push`), so the
/// work before always ends and the queue moves on. An attempt carries no
/// wish of its own: it reads `wanted` when it runs.
final class PushControl: @unchecked Sendable {
    /// How long a sign-out waits for its turn before it returns, leaving
    /// its delete to run when the work before it ends.
    static let signOutWait: Duration = .seconds(7)

    private let lock = NSLock()
    private var tail: Task<Void, Never>?
    private var leaving: Set<String> = []
    private var wish: PushWish?
    private var bound = PushControl.signOutWait

    var signOutBound: Duration {
        get { lock.withLock { bound } }
        set { lock.withLock { bound = newValue } }
    }

    /// Queues `operation` after everything queued before it; it runs to its
    /// end whoever waits for it.
    func enqueue<T: Sendable>(_ operation: @escaping @Sendable () async -> T) -> Task<T, Never> {
        lock.withLock {
            let previous = tail
            let task = Task<T, Never> {
                await previous?.value
                return await operation()
            }
            tail = Task { _ = await task.value }
            return task
        }
    }

    func want(_ wish: PushWish) { lock.withLock { self.wish = wish } }

    /// What is wanted now; nil before the app has said, and after a
    /// sign-out until the next sign-in says its own.
    var wanted: PushWish? { lock.withLock { wish } }

    func forgetWish() { lock.withLock { wish = nil } }

    /// The sign-in of `tokenID` is being signed out: no attempt queued or
    /// still to come saves or puts for it. One under way is not stopped; the
    /// sign-out's delete is queued after it.
    func leave(_ tokenID: String?) {
        guard let tokenID else { return }
        _ = lock.withLock { leaving.insert(tokenID) }
    }

    /// A sign-out of `tokenID` failed: it is no longer leaving.
    func stay(_ tokenID: String?) {
        guard let tokenID else { return }
        _ = lock.withLock { leaving.remove(tokenID) }
    }

    func isLeaving(_ tokenID: String?) -> Bool {
        guard let tokenID else { return false }
        return lock.withLock { leaving.contains(tokenID) }
    }

    /// Waits for `work` at most `limit`: true where it finished in time.
    /// The work is not stopped at the limit; only the wait is.
    static func within(_ limit: Duration, _ work: @escaping @Sendable () async -> Void) async -> Bool {
        await Deadline.race(until: .now + limit, or: false) {
            await work()
            return true
        }
    }
}
