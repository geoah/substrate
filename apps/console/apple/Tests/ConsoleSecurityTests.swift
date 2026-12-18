import Foundation
import SubstrateAuth
import Testing
import WebKit

@testable import Substrate

@Suite struct ConsoleNavigationPolicyTests {
    @Test func mainNavigationAllowsOnlyBundledMainFrame() {
        #expect(
            ConsoleNavigationPolicy.decideMainNavigation(
                url: URL(string: "substrate://console/")!,
                isMainFrame: true,
                shouldPerformDownload: false,
                sourceIsBundled: true) == .allow)
        #expect(
            ConsoleNavigationPolicy.decideMainNavigation(
                url: URL(string: "substrate://console/settings")!,
                isMainFrame: true,
                shouldPerformDownload: false,
                sourceIsBundled: false) == .allow)

        for blocked in [
            "substrate://evil/",
            "substrate://console:8080/",
            "substrate://user@console/",
            "data:text/html,<script>alert(1)</script>",
            "javascript:alert(1)",
            "blob:substrate://console/123",
            "file:///etc/passwd",
            "about:blank",
            "about:srcdoc",
            "smb://evil/share",
            "tel:123",
            "itms-services://?action=download-manifest",
            "https://",
            "mailto:",
        ] {
            #expect(
                ConsoleNavigationPolicy.decideMainNavigation(
                    url: URL(string: blocked)!,
                    isMainFrame: true,
                    shouldPerformDownload: false,
                    sourceIsBundled: true) == .cancel,
                "\(blocked)")
        }

        // Bundled URL must not load in a subframe.
        #expect(
            ConsoleNavigationPolicy.decideMainNavigation(
                url: URL(string: "substrate://console/")!,
                isMainFrame: false,
                shouldPerformDownload: false,
                sourceIsBundled: true) == .cancel)

        for external in [
            "https://example.com/docs",
            "http://localhost:8080/healthz",
            "mailto:ada@example.com",
        ] {
            #expect(
                ConsoleNavigationPolicy.decideMainNavigation(
                    url: URL(string: external)!,
                    isMainFrame: true,
                    shouldPerformDownload: false,
                    sourceIsBundled: true) == .openExternally,
                "\(external)")
        }
    }

    @Test func downloadNavigationRequiresBundledSourceAndSafeScheme() {
        #expect(
            ConsoleNavigationPolicy.decideMainNavigation(
                url: URL(string: "blob:substrate://console/123")!,
                isMainFrame: true,
                shouldPerformDownload: true,
                sourceIsBundled: true) == .download)
        #expect(
            ConsoleNavigationPolicy.decideMainNavigation(
                url: URL(string: "substrate://console/api/v1/export")!,
                isMainFrame: true,
                shouldPerformDownload: true,
                sourceIsBundled: true) == .download)
        #expect(
            ConsoleNavigationPolicy.decideMainNavigation(
                url: URL(string: "blob:substrate://console/123")!,
                isMainFrame: true,
                shouldPerformDownload: true,
                sourceIsBundled: false) == .cancel)
        for unsafe in [
            "data:text/html,hi",
            "file:///etc/passwd",
            "https://example.com/a",
        ] {
            #expect(
                ConsoleNavigationPolicy.decideMainNavigation(
                    url: URL(string: unsafe)!,
                    isMainFrame: true,
                    shouldPerformDownload: true,
                    sourceIsBundled: true) == .cancel,
                "\(unsafe)")
        }
    }

    @Test func newWindowAndPopupPoliciesRejectNonExternalOrDataSchemes() {
        #expect(ConsoleNavigationPolicy.decideNewWindow(url: nil, sourceIsBundled: true) == .allow)
        #expect(ConsoleNavigationPolicy.decideNewWindow(url: URL(string: "about:blank")!, sourceIsBundled: true) == .allow)
        #expect(
            ConsoleNavigationPolicy.decideNewWindow(
                url: URL(string: "https://accounts.example.com/oauth")!,
                sourceIsBundled: true) == .openExternally)
        #expect(
            ConsoleNavigationPolicy.decideNewWindow(
                url: URL(string: "http://localhost:8080/login")!,
                sourceIsBundled: true) == .openExternally)
        #expect(
            ConsoleNavigationPolicy.decideNewWindow(
                url: URL(string: "mailto:ada@example.com")!,
                sourceIsBundled: true) == .openExternally)

        for blocked in [
            "data:text/html,x",
            "javascript:alert(1)",
            "blob:substrate://console/1",
            "file:///etc/passwd",
            "smb://evil/share",
            "substrate://console/",
        ] {
            #expect(
                ConsoleNavigationPolicy.decideNewWindow(
                    url: URL(string: blocked)!,
                    sourceIsBundled: true) == .cancel,
                "\(blocked)")
            #expect(
                ConsoleNavigationPolicy.decidePopupNavigation(url: URL(string: blocked)!) == .cancel,
                "\(blocked)")
        }

        #expect(ConsoleNavigationPolicy.decideNewWindow(url: URL(string: "about:blank")!, sourceIsBundled: false) == .cancel)
        #expect(ConsoleNavigationPolicy.decideNewWindow(url: URL(string: "https://example.com")!, sourceIsBundled: false) == .cancel)
        #expect(ConsoleNavigationPolicy.decidePopupNavigation(url: URL(string: "about:blank")!) == .allow)
        #expect(
            ConsoleNavigationPolicy.decidePopupNavigation(url: URL(string: "https://accounts.example.com/oauth")!) == .openExternally)
        #expect(ConsoleNavigationPolicy.decidePopupNavigation(url: URL(string: "http://localhost:8080/auth")!) == .openExternally)
        #expect(ConsoleNavigationPolicy.decidePopupNavigation(url: URL(string: "mailto:ada@example.com")!) == .openExternally)
    }

    @Test func bundledOriginAndResponsePolicies() {
        #expect(ConsoleNavigationPolicy.isBundledOrigin(protocol: "substrate", host: "console", port: 0))
        #expect(ConsoleNavigationPolicy.isBundledOrigin(protocol: "SUBSTRATE", host: "CONSOLE", port: 0))
        #expect(!ConsoleNavigationPolicy.isBundledOrigin(protocol: "data", host: "", port: 0))
        #expect(!ConsoleNavigationPolicy.isBundledOrigin(protocol: "https", host: "console", port: 443))
        #expect(!ConsoleNavigationPolicy.isBundledOrigin(protocol: "substrate", host: "evil", port: 0))
        #expect(!ConsoleNavigationPolicy.isBundledOrigin(protocol: "substrate", host: "console", port: 80))

        #expect(
            ConsoleNavigationPolicy.decideResponse(
                url: URL(string: "substrate://console/index.html")!,
                isMainWebView: true,
                canShowMIMEType: true) == .allow)
        #expect(
            ConsoleNavigationPolicy.decideResponse(
                url: URL(string: "data:text/html,hi")!,
                isMainWebView: true,
                canShowMIMEType: true) == .cancel)
        #expect(
            ConsoleNavigationPolicy.decideResponse(
                url: URL(string: "substrate://console/api/v1/export")!,
                isMainWebView: true,
                canShowMIMEType: false) == .download)
        #expect(
            ConsoleNavigationPolicy.decideResponse(
                url: URL(string: "data:application/octet-stream,hi")!,
                isMainWebView: true,
                canShowMIMEType: false) == .cancel)
        #expect(
            ConsoleNavigationPolicy.decideResponse(
                url: URL(string: "about:blank")!,
                isMainWebView: false,
                canShowMIMEType: true) == .allow)
        #expect(
            ConsoleNavigationPolicy.decideResponse(
                url: URL(string: "data:text/html,hi")!,
                isMainWebView: false,
                canShowMIMEType: true) == .cancel)
    }
}

@MainActor @Suite struct ConsoleControllerSecurityTests {
    private static func makeSession() -> Session {
        Session(
            server: URL(string: "https://substrate.example.com")!,
            repository: "ada.example.com",
            secret: "substrate_tok_secret",
            tokenID: "tok-1")
    }

    @Test func doesNotInjectUserScriptsAndGatesExternalOpener() {
        let controller = ConsoleController(server: URL(string: "https://substrate.example.com")!, session: Self.makeSession())
        defer { controller.tearDown() }

        #expect(controller.webView.configuration.userContentController.userScripts.isEmpty)
        controller.updateSession(Self.makeSession())
        #expect(controller.webView.configuration.userContentController.userScripts.isEmpty)

        var opened: [URL] = []
        controller.externalOpener = { opened.append($0) }

        for candidate in [
            "https://example.com/a",
            "http://localhost:8080/b",
            "mailto:ada@example.com",
            "file:///etc/passwd",
            "data:text/html,hi",
            "javascript:alert(1)",
            "smb://evil/share",
            "tel:5551234",
        ] {
            controller.openExternally(URL(string: candidate)!)
        }

        #expect(
            opened == [
                URL(string: "https://example.com/a")!,
                URL(string: "http://localhost:8080/b")!,
                URL(string: "mailto:ada@example.com")!,
            ])
    }

    @Test(.timeLimit(.minutes(1))) func liveWebViewBootstrapsFromOriginGatedBridgeAndBlocksDataNavigation() async throws {
        let controller = ConsoleController(server: URL(string: "https://substrate.example.com")!, session: Self.makeSession())
        defer { controller.tearDown() }

        let deadline = Date().addingTimeInterval(15)
        while (controller.webView.url?.scheme != "substrate" || controller.webView.isLoading) && Date() < deadline {
            try await Task.sleep(for: .milliseconds(50))
        }
        #expect(controller.webView.url?.scheme == "substrate")
        #expect(controller.webView.url?.host == "console")

        let noGlobalScript = try await controller.webView.callAsyncJavaScript(
            "return typeof window.substrateShell === 'undefined';",
            contentWorld: .page)
        #expect((noGlobalScript as? Bool) == true)

        let secret = try await controller.webView.callAsyncJavaScript(
            "const info = await window.webkit.messageHandlers.substrateShell.postMessage({ type: 'bootstrap' }); return info?.session?.secret ?? null;",
            contentWorld: .page)
        #expect((secret as? String) == "substrate_tok_secret")

        var opened: [URL] = []
        controller.externalOpener = { opened.append($0) }

        controller.webView.load(URLRequest(url: URL(string: "data:text/html,<script>window.__pwned=1</script>")!))
        try await Task.sleep(for: .milliseconds(250))
        #expect(controller.webView.url?.scheme == "substrate")
        #expect(controller.webView.url?.host == "console")
        #expect(opened.isEmpty)

        controller.webView.load(URLRequest(url: URL(string: "https://example.com/outside")!))
        let extDeadline = Date().addingTimeInterval(5)
        while opened.isEmpty && Date() < extDeadline {
            try await Task.sleep(for: .milliseconds(50))
        }
        #expect(opened == [URL(string: "https://example.com/outside")!])
        #expect(controller.webView.url?.scheme == "substrate")
    }
}
