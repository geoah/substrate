import SubstrateKit
import SwiftUI
import WebKit

#if os(macOS)
import AppKit
#else
import UIKit
#endif

/// One window's console: the web view, pointed at one server, and everything
/// the page needs from outside it. Links leave for the system browser, a
/// download lands as a file, and the page reaches the shell through the
/// `substrateShell` message handler (`web/console/src/lib/shell.ts`).
@MainActor
final class ConsoleController: NSObject, ObservableObject {
    let server: URL
    let webView: WKWebView
    @Published private(set) var title = "Substrate"
    @Published private(set) var canGoBack = false
    @Published private(set) var canGoForward = false
    /// The server picker is up over this window's console.
    @Published var picking = false
    /// What the page's Check for updates asks for; the window wires it to the
    /// app's one updater.
    var checkForUpdates: (() -> Void)?
    /// The page said the app's sign-in holding this token id ended; the
    /// window hands it to the app's sessions.
    var signedOut: ((String?) -> Void)?
    /// The page renamed the repository the sign-in holding this token id
    /// opens; the window hands the new name to the app's sessions.
    var renamed: ((String?, String) -> Void)?

    private let schemeHandler: ConsoleSchemeHandler
    private var session: Session?
    private var observations: [NSKeyValueObservation] = []
    /// Windows the page opened (`window.open`), held until they navigate
    /// somewhere the system browser should show instead.
    private var popups: [WKWebView] = []
    private var downloads: [WKDownload: URL] = [:]
    var externalOpener: ((URL) -> Void)?
    #if DEBUG
    private var driver: DebugDriver?
    #endif

    /// `session` is the app's sign-in to `server`, which the page reads from
    /// the origin-gated `substrateShell` bridge and keeps none of; nil where
    /// the console's own page signs in.
    init(server: URL, session: Session?) {
        self.server = server
        self.session = session
        schemeHandler = ConsoleSchemeHandler(server: server)

        let config = WKWebViewConfiguration()
        config.websiteDataStore = ServerStore.dataStore(for: server)
        config.setURLSchemeHandler(schemeHandler, forURLScheme: ConsoleSchemeHandler.scheme)
        #if os(iOS)
        config.allowsInlineMediaPlayback = true
        config.dataDetectorTypes = []
        #endif
        let content = WKUserContentController()
        config.userContentController = content

        webView = WKWebView(frame: .zero, configuration: config)
        #if DEBUG
        webView.isInspectable = true
        #endif
        #if os(macOS)
        webView.allowsMagnification = true
        webView.setValue(false, forKey: "drawsBackground")
        #else
        webView.isOpaque = false
        webView.backgroundColor = .systemBackground
        webView.scrollView.backgroundColor = .systemBackground
        webView.allowsBackForwardNavigationGestures = true
        #endif
        super.init()

        content.addScriptMessageHandler(WeakReplyMessageHandler(self), contentWorld: .page, name: "substrateShell")
        webView.navigationDelegate = self
        webView.uiDelegate = self
        observations = [
            webView.observe(\.title) { [weak self] view, _ in
                MainActor.assumeIsolated { self?.title = view.title.flatMap { $0.isEmpty ? nil : $0 } ?? "Substrate" }
            },
            webView.observe(\.canGoBack) { [weak self] view, _ in
                MainActor.assumeIsolated { self?.canGoBack = view.canGoBack }
            },
            webView.observe(\.canGoForward) { [weak self] view, _ in
                MainActor.assumeIsolated { self?.canGoForward = view.canGoForward }
            },
        ]
        webView.load(URLRequest(url: ConsoleSchemeHandler.start))
        #if DEBUG
        driver = DebugDriver(webView: webView)
        #endif
    }

    func tearDown() {
        #if DEBUG
        driver?.stop()
        #endif
        observations.removeAll()
        webView.configuration.userContentController.removeScriptMessageHandler(forName: "substrateShell", contentWorld: .page)
        webView.stopLoading()
        schemeHandler.invalidate()
    }

    /// What the bundled console reads from the origin-gated native shell bridge.
    static func shellInfo(server: URL, session: Session?) -> [String: Any] {
        #if os(macOS)
        let platform = "macos"
        #else
        let platform = "ios"
        #endif
        let build = BuildInfo.current
        var info: [String: Any] = [
            "platform": platform,
            "server": server.absoluteString.trimmingCharacters(in: ["/"]),
            "version": build.version,
            "updates": build.updates != nil,
            "appStore": build.fromAppStore,
        ]
        if let policy = build.privacyPolicy { info["privacyPolicy"] = policy }
        // The app's sign-in, which the page reads (`shellSession` in
        // web/console/src/lib/shell.ts) and never stores.
        if let session, let tokenID = session.tokenID {
            info["session"] = ["secret": session.secret, "repository": session.repository, "tokenId": tokenID]
        }
        return info
    }

    // MARK: commands

    func reload() { webView.reload() }
    func goBack() { webView.goBack() }
    func goForward() { webView.goForward() }
    func goHome() { webView.load(URLRequest(url: ConsoleSchemeHandler.start)) }

    #if os(macOS)
    func zoom(by step: Double?) {
        webView.pageZoom = step.map { min(3, max(0.5, webView.pageZoom + $0)) } ?? 1
    }
    #endif

    func openExternally(_ url: URL) {
        guard ConsoleNavigationPolicy.isAllowedExternalURL(url) else { return }
        if let externalOpener {
            externalOpener(url)
            return
        }
        #if os(macOS)
        NSWorkspace.shared.open(url)
        #else
        UIApplication.shared.open(url)
        #endif
    }

    private static func isBundledFrame(_ frame: WKFrameInfo) -> Bool {
        guard frame.isMainFrame,
            ConsoleNavigationPolicy.isBundledOrigin(
                protocol: frame.securityOrigin.protocol,
                host: frame.securityOrigin.host,
                port: frame.securityOrigin.port),
            let url = frame.request.url
        else { return false }
        return ConsoleNavigationPolicy.isBundledAppURL(url)
    }

    fileprivate func received(_ message: WKScriptMessage) -> (Any?, String?) {
        guard message.webView === webView, Self.isBundledFrame(message.frameInfo) else {
            return (nil, "forbidden")
        }
        guard let body = message.body as? [String: Any], let type = body["type"] as? String else {
            return (nil, nil)
        }
        switch type {
        case "bootstrap":
            return (Self.shellInfo(server: server, session: session), nil)
        case "changeServer":
            picking = true
        case "checkForUpdates":
            checkForUpdates?()
        case "signedOut":
            signedOut?(body["tokenId"] as? String)
        case "renamed":
            if let repository = body["repository"] as? String { renamed?(body["tokenId"] as? String, repository) }
        default:
            break
        }
        return (nil, nil)
    }

    /// The sign-in the page reads at its next load, after the app changed it
    /// in place, as a rename does: the origin-gated bridge answers with it.
    /// The page in front keeps what it already read.
    func updateSession(_ session: Session) {
        self.session = session
    }
}

// MARK: navigation

extension ConsoleController: WKNavigationDelegate {
    func webView(
        _ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
        preferences: WKWebpagePreferences
    ) async -> (WKNavigationActionPolicy, WKWebpagePreferences) {
        guard let url = action.request.url else { return (.cancel, preferences) }
        if webView !== self.webView {
            // A window the page opened: whatever it is sent to is the system
            // browser's to show (the OAuth consent page, above all).
            switch ConsoleNavigationPolicy.decidePopupNavigation(url: url) {
            case .allow:
                return (.allow, preferences)
            case .openExternally:
                openExternally(url)
                popups.removeAll { $0 === webView }
                return (.cancel, preferences)
            case .download, .cancel:
                popups.removeAll { $0 === webView }
                return (.cancel, preferences)
            }
        }
        let isMainFrame = action.targetFrame?.isMainFrame ?? false
        let sourceIsBundled = Self.isBundledFrame(action.sourceFrame)
        switch ConsoleNavigationPolicy.decideMainNavigation(
            url: url,
            isMainFrame: isMainFrame,
            shouldPerformDownload: action.shouldPerformDownload,
            sourceIsBundled: sourceIsBundled)
        {
        case .allow:
            return (.allow, preferences)
        case .download:
            return (.download, preferences)
        case .openExternally:
            openExternally(url)
            return (.cancel, preferences)
        case .cancel:
            return (.cancel, preferences)
        }
    }

    func webView(
        _ webView: WKWebView, decidePolicyFor response: WKNavigationResponse
    ) async -> WKNavigationResponsePolicy {
        switch ConsoleNavigationPolicy.decideResponse(
            url: response.response.url,
            isMainWebView: webView === self.webView,
            canShowMIMEType: response.canShowMIMEType)
        {
        case .allow:
            return .allow
        case .download:
            return .download
        case .openExternally, .cancel:
            return .cancel
        }
    }

    func webView(_ webView: WKWebView, navigationAction: WKNavigationAction, didBecome download: WKDownload) {
        download.delegate = self
    }

    func webView(_ webView: WKWebView, navigationResponse: WKNavigationResponse, didBecome download: WKDownload) {
        download.delegate = self
    }

    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
        webView.reload()
    }
}

// MARK: windows the page opens

extension ConsoleController: WKUIDelegate {
    func webView(
        _ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration,
        for action: WKNavigationAction, windowFeatures: WKWindowFeatures
    ) -> WKWebView? {
        guard webView === self.webView else { return nil }
        let sourceIsBundled = Self.isBundledFrame(action.sourceFrame)
        switch ConsoleNavigationPolicy.decideNewWindow(url: action.request.url, sourceIsBundled: sourceIsBundled) {
        case .openExternally:
            if let url = action.request.url { openExternally(url) }
            return nil
        case .allow:
            // `window.open("about:blank")` from a click, navigated once its
            // address is known: the page gets a real window to hold, and the
            // address goes to the browser when it arrives.
            let popup = WKWebView(frame: .zero, configuration: configuration)
            popup.navigationDelegate = self
            popup.uiDelegate = self
            popups.append(popup)
            return popup
        case .download, .cancel:
            return nil
        }
    }

    func webViewDidClose(_ webView: WKWebView) {
        popups.removeAll { $0 === webView }
    }
}

// MARK: downloads

extension ConsoleController: WKDownloadDelegate {
    func download(
        _ download: WKDownload, decideDestinationUsing response: URLResponse, suggestedFilename: String
    ) async -> URL? {
        #if os(macOS)
        let folder = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask)[0]
        #else
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try? FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        #endif
        let destination = Self.unused(folder.appendingPathComponent(suggestedFilename))
        downloads[download] = destination
        return destination
    }

    func downloadDidFinish(_ download: WKDownload) {
        guard let file = downloads.removeValue(forKey: download) else { return }
        #if os(macOS)
        NSWorkspace.shared.activateFileViewerSelecting([file])
        #else
        let share = UIActivityViewController(activityItems: [file], applicationActivities: nil)
        share.popoverPresentationController?.sourceView = webView
        share.popoverPresentationController?.sourceRect = CGRect(
            x: webView.bounds.midX, y: webView.bounds.midY, width: 0, height: 0)
        var top = webView.window?.rootViewController
        while let presented = top?.presentedViewController { top = presented }
        top?.present(share, animated: true)
        #endif
    }

    func download(_ download: WKDownload, didFailWithError error: any Error, resumeData: Data?) {
        downloads.removeValue(forKey: download)
    }

    private static func unused(_ file: URL) -> URL {
        var candidate = file
        var n = 1
        let stem = file.deletingPathExtension().lastPathComponent
        let ext = file.pathExtension
        while FileManager.default.fileExists(atPath: candidate.path) {
            n += 1
            let name = ext.isEmpty ? "\(stem) \(n)" : "\(stem) \(n).\(ext)"
            candidate = file.deletingLastPathComponent().appendingPathComponent(name)
        }
        return candidate
    }
}

/// The content controller holds its handlers strongly; this keeps it from
/// holding the controller that owns the web view that owns it.
private final class WeakReplyMessageHandler: NSObject, WKScriptMessageHandlerWithReply {
    weak var target: ConsoleController?
    init(_ target: ConsoleController) { self.target = target }

    func userContentController(
        _ controller: WKUserContentController,
        didReceive message: WKScriptMessage,
        replyHandler: @MainActor @escaping (Any?, String?) -> Void
    ) {
        MainActor.assumeIsolated {
            guard let target else {
                replyHandler(nil, "closed")
                return
            }
            let (value, error) = target.received(message)
            replyHandler(value, error)
        }
    }
}
