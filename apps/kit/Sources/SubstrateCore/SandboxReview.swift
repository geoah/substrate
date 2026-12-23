import Foundation

/// The calls an app may not answer for its person, neither approve nor decline:
/// their card leads to the server's own page, where the person is signed in.
public enum SandboxReview {
    /// A sandbox call. The server takes its answer from a personal sign-in alone.
    public static func required(_ approval: Record) -> Bool {
        approval["mcp"]?["sandbox"]?.bool == true
    }

    /// Whether an app holding `grants` must send its person to the server to
    /// answer `approval`; nil grants are a personal sign-in's. The server takes
    /// an ordinary call's answer from an app whose `agents:` scope reaches the
    /// chat. `full` names no agent, and full access alone answers no call.
    public static func required(_ approval: Record, holding grants: Grants?) -> Bool {
        required(approval) || grants?.full == true
    }

    /// The conversation's page in the console, built from the signed-in server
    /// and never from the tool's arguments.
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
