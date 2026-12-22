#if canImport(SwiftUI)
import SwiftUI
import SubstrateAPI
import SubstrateCore
import SubstrateChatCore

/// Prose a record holds, as Markdown blocks with inline formatting. Each
/// record it links, or names by a bare path, as the record's pill
/// (`RecordPillText`), named by its title once read. A tap on a pill opens
/// the record where a `recordViewer` is above; any other link opens where
/// the system opens it.
public struct RecordMarkdownText: View {
    @Environment(\.recordDirectory) private var directory
    @Environment(\.openRecord) private var openRecord
    @Environment(\.openURL) private var parentOpenURL
    let markdown: String

    public init(_ markdown: String) {
        self.markdown = markdown
    }

    public var body: some View {
        let named = RecordPaths.bare(in: markdown)
        RecordMarkdownBlocks(blocks: Markdown.parse(markdown))
            .environment(
                \.openURL,
                OpenURLAction { url in
                    guard let reference = RecordReference(link: url) else {
                        parentOpenURL(url)
                        return .handled
                    }
                    openRecord?(reference, title: directory?.title(for: reference))
                    return .handled
                }
            )
            .task(id: named) {
                for reference in named where directory?.title(for: reference) == nil {
                    await directory?.resolve(reference)
                }
            }
    }

    /// One paragraph as text: each record link its pill, any other link
    /// kept where it is safe to open (http, https, mailto).
    static func line(_ paragraph: String) -> Text {
        let parsed =
            (try? AttributedString(
                markdown: paragraph,
                options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace, failurePolicy: .returnPartiallyParsedIfPossible)))
            ?? AttributedString(paragraph)
        var out = Text(verbatim: "")
        var pending = AttributedString()
        var occurrence = 0
        var record: (reference: RecordReference, link: URL, name: AttributedString)?
        func flushRecord() {
            guard let current = record else { return }
            out = Text("\(out)\(RecordPillText.text(current.reference, name: current.name, link: current.link, occurrence: occurrence))")
            occurrence += 1
            record = nil
        }
        for run in parsed.runs {
            var piece = AttributedString(parsed[run.range])
            if let link = run.link, let reference = RecordReference(link: link) {
                if let current = record, current.link == link {
                    record?.name.append(piece)
                    continue
                }
                flushRecord()
                if !pending.characters.isEmpty {
                    out = Text("\(out)\(pending)")
                    pending = AttributedString()
                }
                piece.link = nil
                let target = URL(string: "substrate://\(reference.kind)/\(reference.recordID)") ?? link
                record = (reference, target, piece)
                continue
            }
            flushRecord()
            if let link = run.link {
                if ["http", "https", "mailto"].contains(link.scheme?.lowercased() ?? "") {
                    // An app's accent can be as dark as its words, so a link has a line under it.
                    piece.underlineStyle = .single
                } else {
                    piece.link = nil
                }
            }
            pending.append(piece)
        }
        flushRecord()
        if !pending.characters.isEmpty { out = Text("\(out)\(pending)") }
        return out
    }
}

private struct RecordMarkdownBlocks: View {
    @Environment(\.recordDirectory) private var directory
    var blocks: [MarkdownBlock]

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(Array(blocks.enumerated()), id: \.offset) { _, block in
                content(block)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func inline(_ text: String) -> some View {
        let linked = RecordPaths.linking(text) { directory?.title(for: $0) ?? fallbackName($0) }
        return RecordMarkdownText.line(linked).recordPillText().fixedSize(horizontal: false, vertical: true)
    }

    @ViewBuilder private func content(_ block: MarkdownBlock) -> some View {
        switch block {
        case let .paragraph(text): inline(text)
        case let .heading(level, text):
            inline(text).font(level <= 2 ? .headline : .subheadline).fontWeight(.semibold).accessibilityAddTraits(.isHeader)
        case let .code(_, text, _):
            ScrollView(.horizontal) { Text(verbatim: text).font(.system(.body, design: .monospaced)).textSelection(.enabled).padding(8) }
                .background(.quaternary, in: RoundedRectangle(cornerRadius: 6))
        case let .quote(children):
            HStack(alignment: .top, spacing: 8) {
                RoundedRectangle(cornerRadius: 2).fill(.secondary).frame(width: 3)
                RecordMarkdownBlocks(blocks: children)
            }
        case let .list(ordered, start, items):
            VStack(alignment: .leading, spacing: 4) {
                ForEach(Array(items.enumerated()), id: \.offset) { index, item in
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        if let checked = item.checked {
                            Image(systemName: checked ? "checkmark.square" : "square").accessibilityLabel(checked ? "Checked" : "Unchecked")
                        } else {
                            Text(verbatim: ordered ? "\(start + index)." : "•")
                        }
                        RecordMarkdownBlocks(blocks: item.blocks)
                    }
                }
            }
        case let .table(header, _, rows):
            ScrollView(.horizontal) {
                Grid(alignment: .leading, horizontalSpacing: 12, verticalSpacing: 4) {
                    GridRow { ForEach(Array(header.enumerated()), id: \.offset) { _, cell in inline(cell).fontWeight(.semibold) } }
                    ForEach(Array(rows.enumerated()), id: \.offset) { _, cells in
                        GridRow { ForEach(Array(cells.enumerated()), id: \.offset) { _, cell in inline(cell) } }
                    }
                }
            }
        case .rule: Divider()
        }
    }
}
#endif
