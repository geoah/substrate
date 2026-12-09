import SubstrateAPI
import SubstrateCore
import SubstrateUI
import SwiftUI
import TodayCore

// MARK: - Canonical Visual Grammar: Actions vs Record Links vs External Links & Cited Markdown

/// Command button for executable actions ("Refresh", "Run now", "Ask Moss", "Start T3", "Copy").
/// Uses an 8pt rounded-rectangle silhouette so executable actions read clearly apart from
/// Capsule record pills and rectangular external-link chips.
struct IslandActionButton: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme

    var symbol: String? = nil
    var label: String
    var prominent: Bool = false
    var busy: Bool = false
    var disabled: Bool = false
    var action: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 8, style: .continuous)
        let fg: Color = prominent ? Color.onAction : .ink
        let bg: Color =
            prominent
            ? Color.action
            : TodayLook.ink.color.opacity(scheme == .dark ? 0.14 : 0.08)
        Button(action: action) {
            HStack(spacing: 5) {
                if busy {
                    ProgressView().controlSize(.mini)
                } else if let symbol {
                    Image(systemName: symbol)
                        .font(sizes.font(.caption2, weight: .semibold))
                }
                Text(label)
                    .font(sizes.font(.caption2, weight: .semibold))
                    .lineLimit(1)
            }
            .foregroundStyle(fg)
            .padding(.horizontal, 10)
            .padding(.vertical, 5)
            .background(bg, in: shape)
            .overlay {
                if !prominent {
                    shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.75)
                }
            }
            .contentShape(shape)
        }
        .buttonStyle(.plain)
        .disabled(disabled || busy)
        .opacity((disabled && !busy) ? 0.45 : 1)
    }
}

/// Capsule link for Substrate records, matching `RecordPillStyle` (`KindGlyph` + record name)
/// with an optional `[N]` citation badge. Opens in-app when a route exists or Console otherwise.
struct IslandRecordLinkPill: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(IslandNav.self) private var envNav: IslandNav?

    var index: Int? = nil
    var path: String
    var title: String
    var url: String? = nil
    var sourceTab: IslandTab = .now

    var body: some View {
        let reference = RecordReference(path: path)
        Button {
            if let reference {
                switch reference.kind {
                case TodayKinds.task:
                    if let envNav { envNav.openDetail(.route(.task(reference.recordID)), from: sourceTab) } else { pane.open(.task(reference.recordID)) }
                    return
                case TodayKinds.list:
                    if let envNav { envNav.openDetail(.route(.project(reference.recordID)), from: sourceTab) } else { pane.open(.project(reference.recordID)) }
                    return
                case TodayKinds.contact:
                    if let envNav { envNav.openDetail(.route(.person(reference.recordID)), from: sourceTab) } else { pane.open(.person(reference.recordID)) }
                    return
                default:
                    if reference.kind == TodayKinds.appleEvent || reference.kind.contains("/calendarevent") {
                        if let envNav {
                            envNav.openDetail(.route(.meeting(reference.recordID)), from: sourceTab)
                        } else {
                            pane.open(.meeting(reference.recordID))
                        }
                        return
                    }
                }
            }
            if let url, !url.isEmpty {
                pane.openURL(url)
            } else {
                islandOpenBriefTarget(path: path, url: url, nav: envNav, pane: pane)
            }
        } label: {
            HStack(spacing: RecordPillStyle.spacing) {
                if let index {
                    Text("[\(index)]")
                        .font(sizes.font(.caption2, weight: .bold).monospacedDigit())
                        .foregroundStyle(.inkSecond)
                }
                if let reference {
                    KindGlyph(kind: reference.kind, size: RecordPillStyle.tile)
                } else {
                    Image(systemName: "doc.text")
                        .font(sizes.font(.caption2, weight: .semibold))
                        .foregroundStyle(.inkSecond)
                }
                Text(title)
                    .font(sizes.font(.caption2, weight: .medium))
                    .foregroundStyle(.ink)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
            .padding(.leading, index == nil ? RecordPillStyle.leading : 7)
            .padding(.trailing, RecordPillStyle.trailing)
            .padding(.vertical, RecordPillStyle.vertical)
            .background(TodayLook.fillQuiet.color, in: Capsule())
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .help(title)
    }
}

/// Rectangular accent-tinted link for destinations outside Today (GitHub PRs, Ashby, Slack,
/// LinkedIn, Docs, Google Calendar). Always carries the `arrow.up.right.square` external mark.
struct IslandExternalLinkChip: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme

    var index: Int? = nil
    var label: String
    var symbol: String = "globe"
    var subtitle: String? = nil
    var disabled: Bool = false
    var action: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 6, style: .continuous)
        Button(action: action) {
            HStack(spacing: 5) {
                if let index {
                    Text("[\(index)]")
                        .font(sizes.font(.caption2, weight: .bold).monospacedDigit())
                        .foregroundStyle(Color.accentColor)
                }
                Image(systemName: symbol)
                    .font(sizes.font(.caption2, weight: .semibold))
                    .foregroundStyle(Color.accentColor)
                Text(label)
                    .font(sizes.font(.caption2, weight: .medium))
                    .foregroundStyle(.ink)
                    .lineLimit(1)
                    .truncationMode(.middle)
                Image(systemName: "arrow.up.right.square")
                    .font(sizes.font(.caption2, weight: .medium))
                    .foregroundStyle(Color.accentColor)
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 4)
            .background(Color.accentColor.opacity(scheme == .dark ? 0.14 : 0.08), in: shape)
            .overlay(shape.strokeBorder(Color.accentColor.opacity(0.28), lineWidth: 0.75))
            .contentShape(shape)
        }
        .buttonStyle(.plain)
        .disabled(disabled)
        .opacity(disabled ? 0.45 : 1)
        .help(subtitle ?? label)
        .accessibilityHint("Opens in browser")
    }
}

/// Renders Markdown prose with inline `[1] [2]` citation markers turned into interactive links
/// bound to `citations`, opening internal records or external URLs without browser hops.
struct IslandCitedMarkdownText: View {
    @Environment(\.pane) private var pane
    @Environment(IslandNav.self) private var envNav: IslandNav?

    var text: String
    var citations: [ProjectBrief.Citation] = []

    var body: some View {
        let byIndex = Dictionary(citations.map { ($0.index, $0) }, uniquingKeysWith: { first, _ in first })
        let rendered = Self.linkingCitations(in: text, indices: Set(byIndex.keys))
        RecordMarkdownText(rendered)
            .environment(
                \.openURL,
                OpenURLAction { url in
                    if url.host == "substrate.invalid",
                        url.pathComponents.count >= 3,
                        url.pathComponents[1] == "cite",
                        let index = Int(url.pathComponents[2]),
                        let citation = byIndex[index]
                    {
                        islandOpenBriefTarget(path: citation.path, url: citation.url, nav: envNav, pane: pane)
                        return .handled
                    }
                    pane.openURL(url.absoluteString)
                    return .handled
                }
            )
    }

    static func linkingCitations(in markdown: String, indices: Set<Int>) -> String {
        guard !indices.isEmpty else { return markdown }
        guard let regex = try? NSRegularExpression(pattern: #"\[(\d+)\](?!\()"#) else { return markdown }
        let nsRange = NSRange(markdown.startIndex ..< markdown.endIndex, in: markdown)
        let matches = regex.matches(in: markdown, range: nsRange)
        guard !matches.isEmpty else { return markdown }
        var out = markdown
        for match in matches.reversed() {
            guard match.numberOfRanges >= 2,
                let fullRange = Range(match.range(at: 0), in: out),
                let numRange = Range(match.range(at: 1), in: out),
                let idx = Int(out[numRange]),
                indices.contains(idx)
            else { continue }
            out.replaceSubrange(fullRange, with: "[\\[\(idx)\\]](https://substrate.invalid/cite/\(idx))")
        }
        return out
    }
}

/// One resolved entry inside `IslandCitationsDisclosure`, normalizing citations, attachment links,
/// and source record paths into one vertical reference list.
struct IslandReferenceItem: Identifiable, Hashable {
    var id: String
    var index: Int?
    var title: String
    var symbol: String
    var path: String?
    var url: String?
    var subtitle: String?

    static func build(citations: [ProjectBrief.Citation], links: [ContextAttachment.Link] = [], sources: [String] = []) -> [Self] {
        var items: [Self] = []
        var seenTargets: Set<String> = []
        func targetKey(path: String?, url: String?) -> String? {
            if let path, !path.isEmpty { return "p:\(path)" }
            if let url, !url.isEmpty { return "u:\(url)" }
            return nil
        }
        for citation in citations.sorted(by: { $0.index < $1.index }) {
            let key = targetKey(path: citation.path, url: citation.url) ?? "c:\(citation.index):\(citation.title)"
            guard seenTargets.insert(key).inserted else { continue }
            let symbol = symbolFor(kindHint: citation.kind, path: citation.path, url: citation.url)
            items.append(
                Self(
                    id: "cite:\(citation.id)",
                    index: citation.index,
                    title: citation.title,
                    symbol: symbol,
                    path: citation.path,
                    url: citation.url
                )
            )
        }
        for link in links {
            if let key = targetKey(path: link.record, url: link.url), !seenTargets.insert(key).inserted { continue }
            items.append(
                Self(
                    id: "link:\(link.id)",
                    index: nil,
                    title: link.label,
                    symbol: link.kind == .other ? symbolFor(kindHint: nil, path: link.record, url: link.url) : link.kind.symbol,
                    path: link.record,
                    url: link.url,
                    subtitle: link.subtitle
                )
            )
        }
        for path in sources where !path.isEmpty {
            guard seenTargets.insert("p:\(path)").inserted else { continue }
            let ref = RecordReference(path: path)
            items.append(
                Self(
                    id: "src:\(path)",
                    index: nil,
                    title: ref?.recordID ?? path,
                    symbol: symbolFor(kindHint: nil, path: path, url: nil),
                    path: path,
                    url: nil
                )
            )
        }
        return items
    }

    static func symbolFor(kindHint: String?, path: String?, url: String?) -> String {
        if let hint = kindHint?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(), !hint.isEmpty {
            switch hint {
            case "pr", "pullrequest": return "arrow.triangle.pull"
            case "gmail", "email": return "envelope"
            case "slack", "thread": return "bubble.left.and.bubble.right"
            case "linear", "task": return "checkmark.circle"
            case "ashby": return "person.badge.shield.checkmark"
            case "linkedin": return "person.crop.square"
            case "calendar", "meeting", "event": return "calendar"
            case "notion", "doc": return "doc.text"
            default: break
            }
        }
        if let url = url?.lowercased() {
            if url.contains("github.com") && url.contains("/pull/") { return "arrow.triangle.pull" }
            if url.contains("ashbyhq.com") { return "person.badge.shield.checkmark" }
            if url.contains("linkedin.com") { return "person.crop.square" }
            if url.contains("slack.com") { return "bubble.left.and.bubble.right" }
            if url.contains("linear.app") { return "checklist" }
            if url.contains("notion.so") { return "doc.text" }
            if url.contains("mail.google.com") { return "envelope" }
        }
        if let path, let ref = RecordReference(path: path) {
            return KindGlyphSpec(kind: ref.kind).symbol
        }
        return "globe"
    }
}

/// Canonical collapsible "References (N)" vertical list used across project briefs,
/// daily briefs, and task/meeting context panels. Substrate records render as `IslandRecordLinkPill`
/// and external destinations render as `IslandExternalLinkChip`, one per line.
struct IslandCitationsDisclosure: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane

    var citations: [ProjectBrief.Citation] = []
    var links: [ContextAttachment.Link] = []
    var sources: [String] = []
    var sourceTab: IslandTab = .now
    var title: String = "References"
    var defaultOpen: Bool = false

    @State private var isOpen: Bool

    init(
        citations: [ProjectBrief.Citation] = [],
        links: [ContextAttachment.Link] = [],
        sources: [String] = [],
        sourceTab: IslandTab = .now,
        title: String = "References",
        defaultOpen: Bool = false
    ) {
        self.citations = citations
        self.links = links
        self.sources = sources
        self.sourceTab = sourceTab
        self.title = title
        self.defaultOpen = defaultOpen
        _isOpen = State(initialValue: defaultOpen)
    }

    var body: some View {
        let items = IslandReferenceItem.build(citations: citations, links: links, sources: sources)
        if !items.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                Button {
                    withAnimation(Island.motion) { isOpen.toggle() }
                } label: {
                    HStack(spacing: 5) {
                        Image(systemName: "chevron.right")
                            .font(.system(size: 9, weight: .bold))
                            .rotationEffect(.degrees(isOpen ? 90 : 0))
                        Text("\(title) (\(items.count))")
                            .font(sizes.font(.caption, weight: .semibold))
                    }
                    .foregroundStyle(.inkSecond)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                if isOpen {
                    VStack(alignment: .leading, spacing: 6) {
                        ForEach(items) { item in
                            if let path = item.path, !path.isEmpty, RecordReference(path: path) != nil {
                                IslandRecordLinkPill(
                                    index: item.index,
                                    path: path,
                                    title: item.title,
                                    url: item.url,
                                    sourceTab: sourceTab
                                )
                            } else {
                                IslandExternalLinkChip(
                                    index: item.index,
                                    label: item.title,
                                    symbol: item.symbol,
                                    subtitle: item.subtitle ?? item.url,
                                    disabled: (item.url ?? "").isEmpty && (item.path ?? "").isEmpty
                                ) {
                                    if let url = item.url, !url.isEmpty {
                                        pane.openURL(url)
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}
