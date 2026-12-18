import Foundation

/// Navigation, popup, download, and native bridge origin rules for the Apple Console `WKWebView`.
enum ConsoleNavigationPolicy {
    enum NavigationDecision: Equatable {
        case allow
        case download
        case openExternally
        case cancel
    }

    /// Whether `url` is the bundled console origin (`substrate://console/...`) with no userinfo or port.
    static func isBundledAppURL(_ url: URL) -> Bool {
        url.scheme?.lowercased() == ConsoleSchemeHandler.scheme
            && url.host?.lowercased() == ConsoleSchemeHandler.host
            && url.port == nil
            && url.user == nil
            && url.password == nil
    }

    /// Whether a WebKit `WKSecurityOrigin` matches the bundled console (`substrate://console:0`).
    static func isBundledOrigin(protocol proto: String, host: String, port: Int) -> Bool {
        proto.lowercased() == ConsoleSchemeHandler.scheme
            && host.lowercased() == ConsoleSchemeHandler.host
            && port == 0
    }

    /// Whether `url` may be handed to the OS browser or mail handler.
    static func isAllowedExternalURL(_ url: URL) -> Bool {
        switch url.scheme?.lowercased() {
        case "https", "http":
            guard let host = url.host, !host.isEmpty else { return false }
            return true
        case "mailto":
            guard let components = URLComponents(url: url, resolvingAgainstBaseURL: false) else { return false }
            return !components.path.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        default:
            return false
        }
    }

    static func isBlankPopupURL(_ url: URL) -> Bool {
        url.absoluteString.lowercased() == "about:blank"
    }

    static func isAllowedDownloadURL(_ url: URL) -> Bool {
        isBundledAppURL(url) || url.scheme?.lowercased() == "blob"
    }

    static func decideMainNavigation(
        url: URL,
        isMainFrame: Bool,
        shouldPerformDownload: Bool,
        sourceIsBundled: Bool
    ) -> NavigationDecision {
        if shouldPerformDownload {
            return (sourceIsBundled && isAllowedDownloadURL(url)) ? .download : .cancel
        }
        if isMainFrame && isBundledAppURL(url) {
            return .allow
        }
        if isAllowedExternalURL(url) {
            return .openExternally
        }
        return .cancel
    }

    static func decidePopupNavigation(url: URL) -> NavigationDecision {
        if isBlankPopupURL(url) {
            return .allow
        }
        if isAllowedExternalURL(url) {
            return .openExternally
        }
        return .cancel
    }

    static func decideNewWindow(url: URL?, sourceIsBundled: Bool) -> NavigationDecision {
        guard sourceIsBundled else { return .cancel }
        if let url {
            if isAllowedExternalURL(url) {
                return .openExternally
            }
            if isBlankPopupURL(url) {
                return .allow
            }
            return .cancel
        }
        return .allow
    }

    static func decideResponse(
        url: URL?,
        isMainWebView: Bool,
        canShowMIMEType: Bool
    ) -> NavigationDecision {
        guard let url else { return .cancel }
        if !isMainWebView {
            return isBlankPopupURL(url) ? .allow : .cancel
        }
        if canShowMIMEType {
            return isBundledAppURL(url) ? .allow : .cancel
        }
        return isAllowedDownloadURL(url) ? .download : .cancel
    }
}
