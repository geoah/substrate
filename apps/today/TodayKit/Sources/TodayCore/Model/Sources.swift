import Foundation
import SubstrateCore

/// Where a record can be read in full at the place it came from: a message
/// in Slack, a mail in Gmail, an issue in Linear. A task says what it was
/// made from (`origin`); this is that record's own page.
public struct SourcePage: Codable, Equatable, Hashable, Sendable {
    /// The place, as a button names it: "Slack", "Gmail", "Linear".
    public var name: String
    public var url: String
    /// What the source is inside its place: a Slack message's channel as
    /// "#name", or "Direct message", "Group message". Nil where a place has
    /// no such part, and in what an earlier build kept.
    public var group: String?
    /// The person who wrote the record at its source, by the name the
    /// source has for them: a Slack message's author, a mail's sender. It
    /// is what says whose words a quotation of the record is. Nil where the
    /// record names no person (an issue, a bot's or a webhook's post),
    /// where their name could not be read, and in what an earlier build
    /// kept.
    public var author: String?
    /// Whether the owner wrote it: its author is the person the account it
    /// was mirrored through belongs to. A post with no author is not the
    /// owner's. Nil where the records do not say whose account it is.
    public var mine: Bool?

    public init(name: String, url: String, group: String? = nil, author: String? = nil, mine: Bool? = nil) {
        self.name = name
        self.url = url
        self.group = group
        self.author = author
        self.mine = mine
    }
}

/// What a button that leaves the app opens: a record's page at its source,
/// or the record itself in the server's console.
public struct SourceLink: Codable, Equatable, Hashable, Sendable, Identifiable {
    public var id: String
    /// The word on the button: "Slack", "Record".
    public var title: String
    /// What it does, said in full: "Open in Slack".
    public var label: String
    public var url: String

    public init(id: String, title: String, label: String, url: String) {
        self.id = id
        self.title = title
        self.label = label
        self.url = url
    }
}

/// How a record's page at its source is found. No kind declares which of
/// its addresses is that page, so it is found by the names the providers
/// use, and a Gmail message's is composed as the provider itself does.
public enum SourcePages {
    /// The properties a record names its own page in, in the order they are
    /// tried: GitHub's `url` is its API's, so `htmlUrl` is first.
    static let properties = ["permalink", "htmlUrl", "htmlLink", "webViewLink", "externalUrl", "url", "publicUrl"]

    /// The records read beside a record for its page: a Gmail message's
    /// thread and account, which its page is composed from where it names
    /// none, and a Slack message's conversation, which holds the channel's
    /// name. A direct message says what it is itself. And what says who
    /// wrote it and whether that is the owner: a Slack message's author
    /// and the account it was mirrored through, a mail's account.
    public static func related(_ record: Record) -> [String] {
        if isSlackMessage(record.kind) {
            var out = [record["user"]?.referencePath, record["account"]?.referencePath].compactMap { $0 }
            if directGroup(record["channelType"]?.text) == nil, let channel = record["channel"]?.referencePath { out.append(channel) }
            return out
        }
        guard isMail(record.kind) else { return [] }
        let account = [record["account"]?.referencePath].compactMap { $0 }
        return named(record) == nil ? [record["thread"]?.referencePath].compactMap { $0 } + account : account
    }

    /// The record's page at its source, or nil where it has none: a chat
    /// that has no address, a record nobody mirrored from anywhere.
    public static func page(of record: Record, with related: [String: Record] = [:]) -> SourcePage? {
        let by = author(of: record, with: related)
        if let url = named(record) {
            return SourcePage(
                name: name(of: url), url: url.absoluteString, group: isSlackMessage(record.kind) ? slackGroup(record, with: related) : nil,
                author: by.name, mine: by.mine)
        }
        guard isMail(record.kind) else { return nil }
        // Gmail opens a conversation at `/mail/u/<account>/#all/<thread>`. Without the account's
        // address the link would open in whichever account the browser has first, and find nothing.
        let account = record["account"]?.referencePath.flatMap { related[$0] }
        guard let address = account.flatMap(address), let who = address.addingPercentEncoding(withAllowedCharacters: mailAccount) else { return nil }
        let thread = record["thread"]?.referencePath.flatMap { related[$0] }?["threadId"]?.text ?? record["threadId"]?.text ?? record["messageId"]?.text
        guard let thread, !thread.isEmpty, thread.allSatisfy({ $0.isLetter || $0.isNumber }) else { return nil }
        return SourcePage(name: "Gmail", url: "https://mail.google.com/mail/u/\(who)/#all/\(thread)", author: by.name, mine: by.mine)
    }

    /// The person who wrote a record at its source, and whether that is the
    /// owner, as far as the records say. A Slack message names its author
    /// as a reference at the mirrored person, whose own record has their
    /// name and Slack's word of whether a person typed it (`isBot`): a
    /// bot's post, and a webhook's, which has only the name it was posted
    /// under, name no person. The account a message was mirrored through
    /// names the person the token belongs to: the owner. A mail's `from`
    /// holds its sender, and its account the owner's address. Any other
    /// record names nobody here.
    static func author(of record: Record, with related: [String: Record]) -> (name: String?, mine: Bool?) {
        func kept(_ names: [String?]) -> String? {
            names.lazy.compactMap { $0?.trimmingCharacters(in: .whitespacesAndNewlines) }.first { !$0.isEmpty }
        }
        let account = record["account"]?.referencePath.flatMap { related[$0] }
        if isSlackMessage(record.kind) {
            let user = record["user"]?.referencePath
            let person = user.flatMap { related[$0] }
            // Only a person is named, by the name others read them by: their real name, else the name they show,
            // else their handle. What a bot or an app posted is nobody's words.
            let typed = person.map { $0["isBot"]?.bool != true && $0["isAppUser"]?.bool != true } ?? false
            let name =
                typed
                ? kept([person?["profile"]?["realName"]?.text, person?["realName"]?.text, person?["profile"]?["displayName"]?.text, person?["name"]?.text])
                : nil
            // The owner's where its author is the account's person, so a post with no author is not the owner's.
            return (name, account?["user"]?.referencePath.map { $0 == user })
        }
        if record.kind.hasSuffix("/google/gmailmessage") {
            let from = record["from"]?.array?.first
            let sender = from?["value"]?.text?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            let own = account.flatMap(address)?.lowercased()
            let mine: Bool? = if let sender, !sender.isEmpty, let own { sender == own } else { nil }
            return (kept([from?["name"]?.text, from?["value"]?.text]), mine)
        }
        return (nil, nil)
    }

    /// Whether a record of this kind says who wrote it: one kept without
    /// that, by an earlier build, is read once more.
    static func namesAuthor(_ path: String) -> Bool {
        RecordReference(path: path).map { isSlackMessage($0.kind) || $0.kind.hasSuffix("/google/gmailmessage") } ?? false
    }

    /// The address a record names as its own page: the first of
    /// `properties` that holds a web address which is not an API's.
    static func named(_ record: Record) -> URL? {
        for property in properties {
            guard let text = record[property]?.text, let url = URL(string: text), let scheme = url.scheme?.lowercased(), let host = url.host else {
                continue
            }
            guard scheme == "https" || scheme == "http", !host.lowercased().hasPrefix("api.") else { continue }
            return url
        }
        return nil
    }

    static func isMail(_ kind: String) -> Bool { kind.hasSuffix("/google/gmailmessage") || kind.hasSuffix("/google/gmailthread") }

    static func isSlackMessage(_ kind: String) -> Bool { kind.hasSuffix("/slack/message") }

    /// Whether a record is a chat's message: its author is a person of its
    /// workspace, where a mail's sender may be a company.
    static func isChatMessage(_ path: String) -> Bool { RecordReference(path: path).map { isSlackMessage($0.kind) } ?? false }

    /// Whether a record's page says what it is inside its place: a Slack
    /// message's does, so one kept without it is read once more.
    static func namesGroup(_ path: String) -> Bool { isChatMessage(path) }

    /// A conversation that is no channel, by Slack's own word for its type.
    private static func directGroup(_ type: String?) -> String? {
        switch type?.lowercased() {
        case "im": "Direct message"
        case "mpim": "Group message"
        default: nil
        }
    }

    /// What a Slack message's conversation is called: a channel by its
    /// name, "#name"; a direct message and a group one by what they are,
    /// since Slack gives the first no name and the second a made-up one. A
    /// channel whose name is not known has none.
    static func slackGroup(_ record: Record, with related: [String: Record]) -> String? {
        let conversation = record["channel"]?.referencePath.flatMap { related[$0] }
        if let direct = directGroup(record["channelType"]?.text) ?? directGroup(conversation?["channelType"]?.text) { return direct }
        if conversation?["isIm"]?.bool == true { return "Direct message" }
        if conversation?["isMpim"]?.bool == true { return "Group message" }
        guard let name = conversation?["name"]?.text?.trimmingCharacters(in: .whitespacesAndNewlines), !name.isEmpty else { return nil }
        return name.hasPrefix("#") ? name : "#" + name
    }

    private static func address(_ account: Record) -> String? {
        let text = account["email"]?.text ?? account["email"]?["value"]?.text ?? account["email"]?["address"]?.text
        return text.flatMap { $0.contains("@") ? $0 : nil }
    }

    private static let mailAccount = CharacterSet(charactersIn: "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-._~@")

    /// What a place is called, from its address: the names of the places
    /// the providers mirror, else the host itself.
    public static func name(of url: URL) -> String {
        let host = (url.host ?? "").lowercased()
        func under(_ domain: String) -> Bool { host == domain || host.hasSuffix("." + domain) }
        if under("slack.com") { return "Slack" }
        if host == "mail.google.com" { return "Gmail" }
        if host == "docs.google.com" { return "Google Docs" }
        if host == "drive.google.com" { return "Google Drive" }
        if host == "meet.google.com" { return "Google Meet" }
        if host == "calendar.google.com" || (under("google.com") && url.path.hasPrefix("/calendar")) { return "Google Calendar" }
        if under("linear.app") { return "Linear" }
        if under("github.com") { return "GitHub" }
        if under("notion.so") || under("notion.site") { return "Notion" }
        return host.hasPrefix("www.") ? String(host.dropFirst(4)) : host
    }

    /// The place a record is mirrored from, known from its kind alone, so
    /// before anything is read: Slack, Gmail, Google Calendar, Linear,
    /// GitHub, Notion. Nil for a kind that says no one place: a file in a
    /// drive is a document or a sheet, and its address says which.
    public static func place(ofKind kind: String) -> String? {
        let parts = kind.split(separator: "/")
        guard parts.count >= 2 else { return nil }
        let name = parts[parts.count - 1]
        switch parts[parts.count - 2] {
        case "slack", "slacklive": return "Slack"
        case "linear": return "Linear"
        case "github": return "GitHub"
        case "notion": return "Notion"
        case "google":
            if name.hasPrefix("gmail") || name.hasSuffix("mail") { return "Gmail" }
            if name.hasPrefix("calendar") { return "Google Calendar" }
            return nil
        default: return nil
        }
    }

    /// A provider by its own name, from its package: "Slack" for
    /// `providers.substrate.reamde.dev/slack`. A line says who refused or
    /// answered by that name, never "the provider". One the app has no
    /// name for is its package's own last word.
    public static func place(ofProvider package: String?) -> String? {
        guard let last = package?.split(separator: "/").last.map(String.init), !last.isEmpty else { return nil }
        switch last.lowercased() {
        case "slack", "slacklive": return "Slack"
        case "linear": return "Linear"
        case "github": return "GitHub"
        case "notion": return "Notion"
        case "google": return "Google"
        default: return last.prefix(1).uppercased() + last.dropFirst()
        }
    }

    /// Where something written from a record came from, as a line says it:
    /// the place, from the record's kind or else from its page once read,
    /// then what it is inside the place once that is read. "Slack",
    /// "Slack, #api-reliability", "Slack, direct message", "Gmail".
    public static func label(for path: String?, page: SourcePage?) -> String? {
        guard let path, let place = RecordReference(path: path).flatMap({ place(ofKind: $0.kind) }) ?? page?.name else { return nil }
        guard let group = page?.group, !group.isEmpty else { return place }
        return "\(place), \(group.hasPrefix("#") ? group : Words.low(group))"
    }

    /// The record's own page in the server's console (`/data/<kind>/<id>`),
    /// which a browser opens: everything the record holds.
    public static func console(_ server: URL?, path: String) -> String? {
        guard let server, let reference = RecordReference(path: path) else { return nil }
        let id = reference.recordID.addingPercentEncoding(withAllowedCharacters: unreserved) ?? reference.recordID
        return ServerAddress.page(server, path: "/data/\(reference.kind)/\(id)")?.absoluteString
    }

    private static let unreserved = CharacterSet(charactersIn: "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-._~")

    /// The buttons for something made from a record: its page at the
    /// source, where one is known, then the record itself. A link is named
    /// for where it goes, wherever it is drawn: "Slack", "Gmail", "Linear",
    /// "GitHub", "Record". Never "Open", which is the word of a row's first
    /// step alone: under a line that already says its place in words, the
    /// button still says where a tap leads.
    public static func links(for path: String?, page: SourcePage?, server: URL?) -> [SourceLink] {
        guard let path else { return [] }
        var out: [SourceLink] = []
        if let page {
            out.append(SourceLink(id: "source", title: page.name, label: "Open in \(page.name)", url: page.url))
        }
        if let console = console(server, path: path) {
            out.append(SourceLink(id: "record", title: "Record", label: "Open the record in Substrate", url: console))
        }
        return out
    }
}
