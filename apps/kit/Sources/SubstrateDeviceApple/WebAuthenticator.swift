#if canImport(AuthenticationServices)
import AuthenticationServices
import Foundation
import SubstrateCore
import SubstrateDevice
#if os(macOS)
import AppKit
#else
import UIKit
#endif

/// Where the owner signs in and approves. On macOS, their default browser:
/// the authentication sheet there is a bare web view fastened to the app's
/// window, with no address bar to tell it from the app and no password
/// manager extension. On iOS, the system's Safari sheet, which names the
/// site and fills passwords, since an app the person switched away from is
/// suspended and its loopback port with it. Either way the receiver takes
/// the redirect, never the sheet or the browser.
///
/// A release that claims an https redirect (`AppManifest.claimedRedirect`)
/// signs in through the session on both platforms instead: the system hands
/// the callback on the claimed host and path to this app alone, because the
/// host's association file names it, and on macOS the session opens the
/// default browser where it supports callback matching and Safari where it
/// does not.
@MainActor
public final class WebAuthenticator: BrowserSignIn {
    public typealias Cancelled = SignInCancelled

    /// A scheme the sheet waits on and nothing ever opens: the redirect is a
    /// loopback URL the receiver takes.
    private let callbackScheme: String
    /// The session holds its provider weakly; this keeps it for the run.
    private var anchor: Anchor?
    /// The receivers `prepare` started, by the redirect each listens on.
    private var receivers: [String: LoopbackReceiver] = [:]

    /// Whether the sign-in leaves the app for the default browser, so a
    /// screen waiting on it offers its own Cancel: there is no sheet to close.
    public static var opensBrowser: Bool {
        #if os(macOS)
        true
        #else
        false
        #endif
    }

    public init(callbackScheme: String? = nil) {
        self.callbackScheme = callbackScheme ?? Bundle.main.bundleIdentifier?.lowercased() ?? "dev.reamde.substrate"
    }

    public func prepare(_ route: SignInRoute) async throws -> SignInRedirect {
        switch route {
        case let .claimed(redirect):
            return SignInRedirect(route: route, uri: redirect.absoluteString)
        case let .loopback(appName, path):
            let receiver = try await LoopbackReceiver.start(appName: appName, path: path)
            receivers[receiver.redirect] = receiver
            return SignInRedirect(route: route, uri: receiver.redirect)
        }
    }

    public func open(_ page: URL, for redirect: SignInRedirect) async throws -> SignInAnswer {
        do {
            switch redirect.route {
            case let .claimed(claimed):
                return try await .callback(run(page, claimed: claimed))
            case .loopback:
                guard let receiver = receivers[redirect.uri] else {
                    throw TransportError(text: "The sign-in was not ready to come back. Try again.")
                }
                return try await .callback(run(page, receiver: receiver))
            }
        } catch is Cancelled {
            return .cancelled
        }
    }

    public func finish(_ redirect: SignInRedirect) {
        receivers.removeValue(forKey: redirect.uri)?.stop()
    }

    public func run(_ url: URL, receiver: LoopbackReceiver) async throws -> [String: String] {
        #if os(macOS)
        guard NSWorkspace.shared.open(url) else { throw TransportError(text: "Your browser couldn't open the sign-in page.") }
        // Cancelling the task is the only way out: a closed tab never comes back.
        let query = try await receiver.next()
        NSApplication.shared.activate()
        return query
        #else
        guard let window = Self.window() else { throw TransportError(text: "The sign-in sheet couldn't open: no window is showing.") }
        let anchor = Anchor(window)
        self.anchor = anchor
        defer { self.anchor = nil }
        let gate = ResumeGate<[String: String]>()
        return try await withCheckedThrowingContinuation { continuation in
            gate.set(continuation)
            // The person closed the sheet, or the receiver's close below.
            let session = ASWebAuthenticationSession(
                url: url, callback: .customScheme(callbackScheme), completionHandler: Self.sheetClosed(gate))
            session.presentationContextProvider = anchor
            session.prefersEphemeralWebBrowserSession = false
            let waiter = Task {
                do {
                    let query = try await receiver.next()
                    gate.resume(.success(query))
                } catch {
                    gate.resume(.failure(error))
                }
                session.cancel()
            }
            if !session.start() {
                waiter.cancel()
                gate.resume(.failure(TransportError(text: "The sign-in sheet couldn't open.")))
            }
        }
        #endif
    }

    /// Runs the sign-in at `url` and answers the query of the callback on
    /// `redirect`, which the system delivers only to the app its host's
    /// association file names. Cancelling the task closes the session.
    public func run(_ url: URL, claimed redirect: URL) async throws -> [String: String] {
        guard let host = redirect.host(percentEncoded: false) else { throw TransportError(text: "The sign-in redirect has no host.") }
        let path = redirect.path(percentEncoded: false)
        guard let window = Self.window() else { throw TransportError(text: "The sign-in sheet couldn't open: no window is showing.") }
        let anchor = Anchor(window)
        self.anchor = anchor
        defer { self.anchor = nil }
        let gate = ResumeGate<URL>()
        let holder = SessionHolder()
        let returned = try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<URL, Error>) in
                gate.set(continuation)
                let session = ASWebAuthenticationSession(
                    url: url, callback: .https(host: host, path: path), completionHandler: Self.callbackReturned(gate))
                session.presentationContextProvider = anchor
                session.prefersEphemeralWebBrowserSession = false
                holder.session = session
                if Task.isCancelled {
                    gate.resume(.failure(CancellationError()))
                } else if !session.start() {
                    gate.resume(.failure(TransportError(text: "The sign-in sheet couldn't open.")))
                }
            }
        } onCancel: {
            gate.resume(.failure(CancellationError()))
            Task { @MainActor in holder.session?.cancel() }
        }
        holder.session = nil
        #if os(macOS)
        NSApplication.shared.activate()
        #endif
        return try Self.query(returned, redirect: redirect)
    }

    /// What the session calls when its sheet closes. The system calls it on a
    /// queue of its own, not the main one, and its type is not Sendable, so a
    /// closure written inline in this main-actor class would be taken for
    /// main-actor code and stop the app (Swift 6's executor check) when the
    /// session ends. Built here, outside the actor, it carries no such check.
    nonisolated static func sheetClosed(_ gate: ResumeGate<[String: String]>) -> ASWebAuthenticationSession.CompletionHandler {
        { _, error in gate.resume(.failure(ended(error))) }
    }

    /// What the session calls with the callback on a claimed redirect, off
    /// the main queue as `sheetClosed`'s is.
    nonisolated static func callbackReturned(_ gate: ResumeGate<URL>) -> ASWebAuthenticationSession.CompletionHandler {
        { callback, error in
            if let callback {
                gate.resume(.success(callback))
            } else {
                gate.resume(.failure(ended(error)))
            }
        }
    }

    /// A session that ended without a callback: closed by the person (or by
    /// this class) is a cancel, anything else the error it gave.
    nonisolated static func ended(_ error: Error?) -> Error {
        error.map { ($0 as? ASWebAuthenticationSessionError)?.code == .canceledLogin ? Cancelled() : $0 } ?? Cancelled()
    }

    /// The query of a callback on the claimed redirect. The system matches
    /// the host and path before it calls back; this holds the URL to them
    /// again, so a query is never read from anywhere else.
    nonisolated static func query(_ callback: URL, redirect: URL) throws -> [String: String] {
        guard callback.scheme?.lowercased() == "https",
            callback.host(percentEncoded: false)?.lowercased() == redirect.host(percentEncoded: false)?.lowercased(),
            callback.port == redirect.port,
            callback.path(percentEncoded: false) == redirect.path(percentEncoded: false)
        else { throw OAuthRefusal(code: "invalid_request", text: "The sign-in came back to another address. Try again.") }
        var query: [String: String] = [:]
        for item in URLComponents(url: callback, resolvingAgainstBaseURL: false)?.queryItems ?? [] {
            query[item.name] = item.value ?? ""
        }
        return query
    }

    /// The window the sheet shows over: the key one, else any.
    static func window() -> ASPresentationAnchor? {
        #if os(macOS)
        NSApplication.shared.keyWindow ?? NSApplication.shared.windows.first
        #else
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        return scenes.flatMap(\.windows).first(where: \.isKeyWindow) ?? scenes.first.map { UIWindow(windowScene: $0) }
        #endif
    }

    @MainActor
    private final class Anchor: NSObject, ASWebAuthenticationPresentationContextProviding {
        let window: ASPresentationAnchor

        init(_ window: ASPresentationAnchor) {
            self.window = window
        }

        func presentationAnchor(for session: ASWebAuthenticationSession) -> ASPresentationAnchor { window }
    }
}

/// The session a cancellation handler closes, set and read on the main actor.
private final class SessionHolder: @unchecked Sendable {
    var session: ASWebAuthenticationSession?
}

/// A continuation resumed by whichever of its racers gets there first.
final class ResumeGate<T: Sendable>: @unchecked Sendable {
    private let lock = NSLock()
    private var continuation: CheckedContinuation<T, Error>?

    func set(_ c: CheckedContinuation<T, Error>) {
        lock.lock()
        continuation = c
        lock.unlock()
    }

    func resume(_ result: Result<T, Error>) {
        lock.lock()
        let c = continuation
        continuation = nil
        lock.unlock()
        c?.resume(with: result)
    }
}
#endif
