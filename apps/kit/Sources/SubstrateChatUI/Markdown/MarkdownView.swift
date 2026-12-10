#if canImport(SwiftUI)
import SubstrateAPI
import SubstrateAuth
import SubstrateChatCore
import SubstrateCore
import SubstrateRuntime
import SubstrateUI
import SwiftUI

/// Parsed rows, memoized by text, for the texts a view parses itself.
@MainActor
enum MarkdownCache {
    private static var rows: [String: [MarkdownRow]] = [:]
    static var inlines: [String: InlineLine] = [:]
    /// The records each text names by a bare path (`RecordPaths.bare`).
    static var bare: [String: [RecordReference]] = [:]
    private static var order: [String] = []

    static func parse(_ text: String) -> [MarkdownRow] {
        if let hit = rows[text] { return hit }
        let parsed = Markdown.rows(text, open: false)
        rows[text] = parsed
        order.append(text)
        if order.count > 400 { rows[order.removeFirst()] = nil }
        return parsed
    }
}

enum MarkdownSegment<Item> {
    case prose([MarkdownBlock])
    case block(Item)
}

func markdownSegments<Item>(from items: [Item], block: (Item) -> MarkdownBlock) -> [MarkdownSegment<Item>] {
    var out: [MarkdownSegment<Item>] = []
    var current: [MarkdownBlock] = []
    func flush() {
        if !current.isEmpty {
            out.append(.prose(current))
            current.removeAll(keepingCapacity: true)
        }
    }
    for item in items {
        let candidate = block(item)
        if isFlowableMarkdownBlock(candidate) {
            current.append(candidate)
        } else {
            flush()
            out.append(.block(item))
        }
    }
    flush()
    return out
}

func isFlowableMarkdownBlock(_ block: MarkdownBlock) -> Bool {
    switch block {
    case .paragraph, .heading:
        return true
    case let .list(_, _, items):
        return items.allSatisfy { item in
            item.blocks.allSatisfy(isFlowableMarkdownBlock)
        }
    case .code, .quote, .table, .rule:
        return false
    }
}

/// Markdown as SwiftUI views: a reply's rows, parsed where its presentation
/// was made, or a text parsed here once and kept (a summary, a sub-agent's
/// answer under its call), which is never one being written. What a link in
/// it opens is the transcript's to say (`replyLinks()`), set once above it.
///
/// Contiguous flowable blocks (paragraphs, headings, and plain/nested lists)
/// coalesce into one combined `Text` so drag-selection with `.textSelection(.enabled)`
/// crosses lines and blocks seamlessly without opening a modal sheet.
struct MarkdownView: View {
    @Environment(\.missingRecords) private var envMissing
    @Environment(\.recordDirectory) private var directory
    private let text: String
    private let rows: ArraySlice<MarkdownRow>?
    /// The `kind/id` paths the engine found no record for: their links read
    /// as their text alone.
    private let missing: Set<String>

    init(text: String, missing: Set<String> = []) {
        self.text = text
        rows = nil
        self.missing = missing
    }

    init(rows: ArraySlice<MarkdownRow>, missing: Set<String> = []) {
        text = ""
        self.rows = rows
        self.missing = missing
    }

    var body: some View {
        let _ = Meter.shared.count(.body, "Markdown")
        let rows = rows.map(Array.init) ?? MarkdownCache.parse(text)
        let activeMissing = missing.isEmpty ? envMissing : missing
        let segments = markdownSegments(from: rows, block: \.block)
        // By position: non-flowable blocks keep their scroll/view identity across
        // flushes, while contiguous prose blocks share one selectable `Text`.
        VStack(alignment: .leading, spacing: ChatSpace.blocks) {
            ForEach(Array(segments.enumerated()), id: \.offset) { _, segment in
                switch segment {
                case let .prose(blocks):
                    proseLine(blocks, missing: activeMissing, directory: directory)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity, alignment: .leading)
                case let .block(row):
                    BlockView(block: row.block, code: row.code[...])
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .environment(\.missingRecords, activeMissing)
    }
}

/// What a link in a reply opens: a record in the app, a console page on the
/// signed-in server, anything else where the system opens it. Set once for
/// a transcript and never where a reply is drawn: an action is a closure,
/// which nothing can compare, so a view that set one at each of its draws
/// had every text under it read its environment and resolve again.
private struct ReplyLinks: ViewModifier {
    /// The host whose session names the server a console page opens on;
    /// none where a reply is drawn outside a chat (a gallery's picture).
    @Environment(ChatHost.self) private var host: ChatHost?
    @Environment(\.openRecord) private var openRecord
    @Environment(\.openURL) private var openURL

    func body(content: Content) -> some View {
        content.environment(
            \.openURL,
            OpenURLAction { url in
                guard let reference = linkedRecord(url) else {
                    if let path = consolePath(url) {
                        if let server = host?.sessions.load()?.server, let page = ServerAddress.page(server, path: path) {
                            openURL(page)
                        }
                    } else {
                        openURL(url)
                    }
                    return .handled
                }
                openRecord?(reference)
                return .handled
            })
    }
}

extension View {
    /// The links of every reply drawn under this view open as a reply's do.
    func replyLinks() -> some View { modifier(ReplyLinks()) }
}

extension EnvironmentValues {
    /// The paths a reply links that name no record (`MarkdownView.missing`).
    @Entry var missingRecords: Set<String> = []
}

/// A console page a reply links by its path alone (`[Books](/applets/books)`,
/// as the console's own chat draws it): it opens on the signed-in server.
func consolePath(_ url: URL) -> String? {
    guard url.scheme == nil, url.host == nil else { return nil }
    let path = url.relativeString
    guard path.hasPrefix("/"), !path.hasPrefix("//"), !path.contains("\\") else { return nil }
    return path
}

/// Inline Markdown as text, with links limited to http, https, mailto,
/// console paths and record links, each that leaves the app marked; memoized, since every
/// visible paragraph asks again on each redraw.
@MainActor
func inline(_ text: String, missing: Set<String> = [], directory: RecordDirectory? = nil) -> InlineLine {
    // A record named by its bare path is a link to it, named by its title
    // once the directory has read it: a model writes `~/trips/trip/<id>` as
    // often as the link it was asked for.
    let bare = bareRecords(text)
    let resolved = bare.isEmpty ? text : RecordPaths.linking(text) { directory?.title(for: $0) ?? fallbackName($0) }
    let key = missing.isEmpty ? resolved : resolved + "\u{0}" + missing.sorted().joined(separator: "\u{0}")
    if let hit = MarkdownCache.inlines[key] { return hit }
    let out = Meter.shared.time(.inline) {
        var occurrence = 0
        let pieces = inlinePieces(parseInline(resolved, missing: missing))
        let hasPills = pieces.contains { if case .record = $0 { true } else { false } }
        return InlineLine(text: marked(pieces, nextOccurrence: &occurrence), pills: hasPills, bare: bare)
    }
    MarkdownCache.inlines[key] = out
    if MarkdownCache.inlines.count > 2000 { MarkdownCache.inlines.removeAll(keepingCapacity: true) }
    return out
}

/// Coalesces contiguous flowable Markdown blocks into a single SwiftUI `Text`
/// so inline selection works across paragraphs, headings, and lists while
/// preserving formatting, links, external marks, and `RecordPillText` pills.
@MainActor
private func proseLine(
    _ blocks: [MarkdownBlock], missing: Set<String> = [], directory: RecordDirectory? = nil
) -> InlineLine {
    if blocks.count == 1, case let .paragraph(text) = blocks[0] {
        return inline(text, missing: missing, directory: directory)
    }
    var occurrence = 0
    var hasPills = false
    var bare: [RecordReference] = []
    var seenBare = Set<String>()
    let combined = renderFlowableBlocks(
        blocks,
        missing: missing,
        directory: directory,
        occurrence: &occurrence,
        hasPills: &hasPills,
        bare: &bare,
        seenBare: &seenBare
    )
    return InlineLine(text: combined, pills: hasPills, bare: bare)
}

@MainActor
private func inlineTextFragment(
    _ raw: String,
    missing: Set<String>,
    directory: RecordDirectory?,
    occurrence: inout Int,
    hasPills: inout Bool,
    bare: inout [RecordReference],
    seenBare: inout Set<String>
) -> Text {
    let foundBare = bareRecords(raw)
    for ref in foundBare where seenBare.insert(ref.path).inserted {
        bare.append(ref)
    }
    let resolved = foundBare.isEmpty ? raw : RecordPaths.linking(raw) { directory?.title(for: $0) ?? fallbackName($0) }
    let pieces = inlinePieces(parseInline(resolved, missing: missing))
    if pieces.contains(where: { if case .record = $0 { true } else { false } }) {
        hasPills = true
    }
    return marked(pieces, nextOccurrence: &occurrence)
}

@MainActor
private func joinTexts(_ parts: [Text], separator: Text) -> Text {
    guard let first = parts.first else { return Text(verbatim: "") }
    return parts.dropFirst().reduce(first) { combined, next in
        Text("\(combined)\(separator)\(next)")
    }
}

@MainActor
private func renderFlowableBlocks(
    _ blocks: [MarkdownBlock],
    missing: Set<String>,
    directory: RecordDirectory?,
    occurrence: inout Int,
    hasPills: inout Bool,
    bare: inout [RecordReference],
    seenBare: inout Set<String>
) -> Text {
    let parts: [Text] = blocks.map { block in
        switch block {
        case let .paragraph(text):
            return inlineTextFragment(
                text, missing: missing, directory: directory, occurrence: &occurrence, hasPills: &hasPills, bare: &bare, seenBare: &seenBare
            )
        case let .heading(level, text):
            return inlineTextFragment(
                text, missing: missing, directory: directory, occurrence: &occurrence, hasPills: &hasPills, bare: &bare, seenBare: &seenBare
            )
            .font(ChatType.heading(level: level))
        case let .list(ordered, start, items):
            return renderFlowableList(
                ordered: ordered,
                start: start,
                items: items,
                depth: 0,
                missing: missing,
                directory: directory,
                occurrence: &occurrence,
                hasPills: &hasPills,
                bare: &bare,
                seenBare: &seenBare
            )
        case .code, .quote, .table, .rule:
            return Text(verbatim: "")
        }
    }
    let blockBreak = Text("\n\(Text("\n").font(ChatType.small))")
    return joinTexts(parts, separator: blockBreak)
}

@MainActor
private func renderFlowableList(
    ordered: Bool,
    start: Int,
    items: [MarkdownListItem],
    depth: Int,
    missing: Set<String>,
    directory: RecordDirectory?,
    occurrence: inout Int,
    hasPills: inout Bool,
    bare: inout [RecordReference],
    seenBare: inout Set<String>
) -> Text {
    let indent = String(repeating: "   ", count: depth)
    let lineBreak = Text("\n")
    let renderedItems: [Text] = items.enumerated().map { index, item in
        let marker: Text
        if let checked = item.checked {
            marker = Text(checked ? "☑ " : "☐ ").ink(checked ? .accent : .quiet, on: .page, .card)
        } else if ordered {
            marker = Text(verbatim: listNumber(start + index, among: start + items.count - 1) + " ")
                .monospacedDigit()
                .ink(.quiet, on: .page, .card)
        } else {
            marker = Text("• ").ink(.quiet, on: .page, .card)
        }

        let itemHeader = Text("\(Text(verbatim: indent))\(marker)")
        guard !item.blocks.isEmpty else { return itemHeader }

        var parts: [Text] = []
        let childIndent = indent + "  "
        for (at, child) in item.blocks.enumerated() {
            switch child {
            case let .paragraph(text):
                let body = inlineTextFragment(
                    text, missing: missing, directory: directory, occurrence: &occurrence, hasPills: &hasPills, bare: &bare, seenBare: &seenBare
                )
                if at == 0 {
                    parts.append(Text("\(itemHeader)\(body)"))
                } else {
                    parts.append(Text("\(Text(verbatim: childIndent))\(body)"))
                }
            case let .heading(level, text):
                let heading = inlineTextFragment(
                    text, missing: missing, directory: directory, occurrence: &occurrence, hasPills: &hasPills, bare: &bare, seenBare: &seenBare
                )
                .font(ChatType.heading(level: level))
                if at == 0 {
                    parts.append(Text("\(itemHeader)\(heading)"))
                } else {
                    parts.append(Text("\(Text(verbatim: childIndent))\(heading)"))
                }
            case let .list(subOrdered, subStart, subItems):
                if at == 0 { parts.append(itemHeader) }
                parts.append(
                    renderFlowableList(
                        ordered: subOrdered,
                        start: subStart,
                        items: subItems,
                        depth: depth + 1,
                        missing: missing,
                        directory: directory,
                        occurrence: &occurrence,
                        hasPills: &hasPills,
                        bare: &bare,
                        seenBare: &seenBare
                    )
                )
            case .code, .quote, .table, .rule:
                break
            }
        }
        return joinTexts(parts, separator: lineBreak)
    }
    return joinTexts(renderedItems, separator: lineBreak)
}

private func listNumber(_ number: Int, among last: Int) -> String {
    let digits = String(number)
    return String(repeating: "\u{2007}", count: max(0, String(last).count - digits.count)) + digits + "."
}

/// A line of inline Markdown as it is drawn. A record a line links is the
/// kit's pill, drawn behind its words by a renderer of the text's own
/// (`recordPillText()`), and only a line that holds one is drawn through
/// it: a text with a renderer is laid out and drawn by the slower way, and
/// most lines of most replies link no record.
struct InlineLine: View {
    let text: Text
    let pills: Bool
    /// The records the line names by a bare path, read for their titles.
    var bare: [RecordReference] = []

    var body: some View {
        if pills {
            text.recordPillText().modifier(ResolvesRecords(records: bare))
        } else {
            text
        }
    }
}

/// The records a text names by a bare path, memoized: most texts name none.
@MainActor
private func bareRecords(_ text: String) -> [RecordReference] {
    guard text.contains("/") else { return [] }
    if let hit = MarkdownCache.bare[text] { return hit }
    let found = RecordPaths.bare(in: text)
    MarkdownCache.bare[text] = found
    if MarkdownCache.bare.count > 2000 { MarkdownCache.bare.removeAll(keepingCapacity: true) }
    return found
}

/// Reads each record for its title, where the directory has not.
private struct ResolvesRecords: ViewModifier {
    @Environment(\.recordDirectory) private var directory
    let records: [RecordReference]

    func body(content: Content) -> some View {
        if records.isEmpty {
            content
        } else {
            content.task(id: records) {
                for record in records where directory?.title(for: record) == nil {
                    await directory?.resolve(record)
                }
            }
        }
    }
}

/// A line of inline text, cut where a link that leaves the app ends (its
/// mark goes there) and around each record a link names (its pill).
enum InlinePiece: Equatable {
    case text(AttributedString)
    case leaves
    /// A link to a record, and the link's own words: the pill's name.
    case record(RecordReference, AttributedString)
}

/// The pieces of a line: a record's link is its pill, and any other link
/// leaves the app, its mark following the last run it covers.
func inlinePieces(_ text: AttributedString) -> [InlinePiece] {
    var pieces: [InlinePiece] = []
    var pending = AttributedString()
    var leaving: URL?
    var record: (reference: RecordReference, link: URL)?
    func flush() {
        if !pending.characters.isEmpty { pieces.append(.text(pending)) }
        pending = AttributedString()
    }
    for run in text.runs {
        let named = run.link.flatMap(linkedRecord)
        let leaves = named == nil ? run.link : nil
        if leaving != nil, leaves != leaving {
            flush()
            pieces.append(.leaves)
        }
        if let current = record, run.link != current.link {
            pending.link = nil
            pieces.append(.record(current.reference, pending))
            pending = AttributedString()
            record = nil
        }
        if let named, let link = run.link, record == nil {
            flush()
            record = (named, link)
        }
        pending.append(text[run.range])
        leaving = leaves
    }
    if let current = record {
        pending.link = nil
        pieces.append(.record(current.reference, pending))
    } else {
        flush()
    }
    if leaving != nil { pieces.append(.leaves) }
    return pieces
}

/// The line as one text: each mark kept beside its link by a no-break
/// space, each record as its pill.
func marked(_ text: AttributedString) -> Text {
    var occurrence = 0
    return marked(inlinePieces(text), nextOccurrence: &occurrence)
}

func marked(_ pieces: [InlinePiece]) -> Text {
    var occurrence = 0
    return marked(pieces, nextOccurrence: &occurrence)
}

func marked(_ pieces: [InlinePiece], nextOccurrence occurrence: inout Int) -> Text {
    if pieces.count == 1, case let .text(only) = pieces[0] { return Text(only) }
    guard !pieces.isEmpty else { return Text(verbatim: "") }
    return pieces.reduce(Text(verbatim: "")) { line, piece in
        switch piece {
        case let .text(part):
            return Text("\(line)\(part)")
        case .leaves:
            return Text("\(line)\u{00A0}\(ExternalMark.text)")
        case let .record(reference, name):
            // Its place across the text tells each pill from another of the same record beside it.
            let pill = RecordPillText.text(reference, name: name, link: URL(string: "substrate://" + reference.path), occurrence: occurrence)
            occurrence += 1
            return Text("\(line)\(pill)")
        }
    }
}

func parseInline(_ text: String, missing: Set<String> = []) -> AttributedString {
    var out =
        (try? AttributedString(
            markdown: text,
            options: .init(
                allowsExtendedAttributes: false, interpretedSyntax: .inlineOnlyPreservingWhitespace,
                failurePolicy: .returnPartiallyParsedIfPossible)))
        ?? AttributedString(text)
    for run in out.runs {
        if let link = run.link {
            if let record = linkedRecord(link) {
                // A record link opens the record in the app; one the engine
                // found no record for is the model's invention, shown as text.
                if missing.contains(record.path) {
                    out[run.range].link = nil
                } else {
                    out[run.range].link = URL(string: "substrate://" + record.path)
                }
            } else if consolePath(link) == nil, !["http", "https", "mailto"].contains(link.scheme?.lowercased() ?? "") {
                out[run.range].link = nil
            }
        }
        if run.inlinePresentationIntent?.contains(.code) == true {
            out[run.range].font = ChatType.inlineCode
            out[run.range].backgroundColor = ChatColours.inlineCodeStyle
        }
    }
    return out
}

private struct BlockView: View {
    @Environment(\.missingRecords) private var missing
    @Environment(\.recordDirectory) private var directory
    let block: MarkdownBlock
    /// The colours of the code blocks in this block, in the order they
    /// stand (`MarkdownRow.code`).
    let code: ArraySlice<CodeHighlight>

    /// The colours of the code in each of `blocks`, which stand one after
    /// another in this block from `start` of its own.
    private func colours(_ blocks: [MarkdownBlock], from start: Int) -> [ArraySlice<CodeHighlight>] {
        var at = start
        return blocks.map { block in
            let end = min(at + block.codeCount, code.endIndex)
            defer { at = end }
            return code[min(at, end) ..< end]
        }
    }

    /// The colours of the code in each block of a segmented quote, pairing each
    /// child index with its slice.
    private func quoteCodeSlices(_ blocks: [MarkdownBlock], from start: Int) -> [ArraySlice<CodeHighlight>] {
        colours(blocks, from: start)
    }

    var body: some View {
        let _ = Meter.shared.count(.body, "MarkdownBlock")
        switch block {
        case let .paragraph(text):
            inline(text, missing: missing, directory: directory)
                .fixedSize(horizontal: false, vertical: true)
        case let .heading(level, text):
            inline(text, missing: missing, directory: directory)
                .font(ChatType.heading(level: level))
                .padding(.top, level <= 2 ? ChatSpace.lines : ChatSpace.pair)
                .accessibilityAddTraits(.isHeader)
        case let .code(language, text, _):
            CodeBlockView(language: language, text: text, code: code.first)
        case let .quote(blocks):
            let indexed = Array(blocks.enumerated())
            let slices = quoteCodeSlices(blocks, from: code.startIndex)
            let segments = markdownSegments(from: indexed, block: \.element)
            HStack(alignment: .top, spacing: ChatSpace.indent - ChatLine.rail) {
                Capsule()
                    .fill(ChatColours.railStyle)
                    .frame(width: ChatLine.rail)
                VStack(alignment: .leading, spacing: ChatSpace.parts) {
                    ForEach(Array(segments.enumerated()), id: \.offset) { _, segment in
                        switch segment {
                        case let .prose(proseBlocks):
                            proseLine(proseBlocks, missing: missing, directory: directory)
                                .fixedSize(horizontal: false, vertical: true)
                        case let .block(item):
                            BlockView(block: item.element, code: slices[item.offset])
                        }
                    }
                }
                // Quoted words are quiet, and still read: the system's
                // secondary label is 3.4:1 on a white page.
                .ink(.quiet, on: .page, .card)
                .keepsToItsWidth()
            }
        case let .list(ordered, start, items):
            // Each item's code follows the code of the items before it.
            let starts = items.reduce(into: [code.startIndex]) { starts, item in
                starts.append((starts.last ?? 0) + item.blocks.reduce(0) { $0 + $1.codeCount })
            }
            VStack(alignment: .leading, spacing: ChatSpace.lines) {
                ForEach(Array(items.enumerated()), id: \.offset) { index, item in
                    HStack(alignment: .firstTextBaseline, spacing: ChatSpace.beside) {
                        if let checked = item.checked {
                            Image(systemName: checked ? "checkmark.square.fill" : "square")
                                .ink(checked ? .accent : .quiet, on: .page, .card)
                        } else if ordered {
                            // Every number as wide as the list's last, by
                            // figure spaces before it and digits of one
                            // width, so the items start in one column at
                            // any text size, however many there are.
                            Text(verbatim: listNumber(start + index, among: start + items.count - 1))
                                .monospacedDigit()
                                .ink(.quiet, on: .page, .card)
                                .accessibilityLabel("\(start + index).")
                        } else {
                            Text("•").ink(.quiet, on: .page, .card)
                        }
                        let colours = colours(item.blocks, from: starts[index])
                        VStack(alignment: .leading, spacing: ChatSpace.lines) {
                            ForEach(Array(item.blocks.enumerated()), id: \.offset) { at, block in BlockView(block: block, code: colours[at]) }
                        }
                    }
                }
            }
            // Said once for the list, not at each item.
            .keepsToItsWidth()
        case let .table(header, alignments, rows):
            TableBlockView(header: header, alignments: alignments, rows: rows)
        case .rule:
            Divider().padding(.vertical, ChatSpace.mark)
        }
    }
}
#endif
