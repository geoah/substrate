import Foundation

/// Sandbox decisions require a personal session, including for apps with full access.
/// Build the review link from the signed-in server, never from the tool's arguments.
public enum SandboxReview {
    public static func required(_ approval: Record) -> Bool {
        approval["mcp"]?["sandbox"]?.bool == true
    }

    public static func url(server: URL?, thread: String?) -> URL? {
        guard let server, var parts = URLComponents(url: server, resolvingAgainstBaseURL: false),
            parts.host != nil, parts.scheme == "https" || parts.scheme == "http", parts.user == nil, parts.password == nil
        else { return nil }
        parts.path = "/agents"
        parts.fragment = nil
        parts.queryItems = thread.flatMap { $0.isEmpty ? nil : [URLQueryItem(name: "thread", value: $0)] }
        return parts.url
    }
}
