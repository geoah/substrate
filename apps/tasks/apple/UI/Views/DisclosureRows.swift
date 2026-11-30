import SwiftUI

/// A row and the rows drawn under it, as the presenter's flat rows nest by
/// their depth.
struct RowNode<Row: Identifiable>: Identifiable {
    let row: Row
    var children: [RowNode]

    var id: Row.ID { row.id }

    /// `rows` in drawn order, each under the nearest row before it that sits
    /// one shallower: the presenter's tree again, with what it left out
    /// under a hidden row left out here too.
    static func nodes(_ rows: [Row], depth: (Row) -> Int) -> [RowNode] {
        var index = rows.startIndex
        func take(at level: Int) -> [RowNode] {
            var out: [RowNode] = []
            while index < rows.endIndex, depth(rows[index]) >= level {
                var node = RowNode(row: rows[index], children: [])
                index += 1
                node.children = take(at: max(level, depth(node.row)) + 1)
                out.append(node)
            }
            return out
        }
        return take(at: 0)
    }
}

/// Rows nested the way the system nests them: a row with rows under it is a
/// `DisclosureGroup`, so the chevron, its turn, the indent of what it holds
/// and its expanded state for VoiceOver are the list's own. Whether it is
/// open is the presentation's, and a change of it is sent back. Each row's
/// siblings may be dragged among themselves.
struct DisclosureRows<Row: Identifiable, Content: View>: View {
    let nodes: [RowNode<Row>]
    let expanded: (Row) -> Bool?
    let setExpanded: (Row, Bool) -> Void
    /// A drag among one row's siblings: their ids, and the move as `onMove`
    /// gives it.
    var move: (([Row.ID], IndexSet, Int) -> Void)?
    @ViewBuilder let content: (Row) -> Content

    var body: some View {
        ForEach(nodes) { node in
            if let isExpanded = expanded(node.row) {
                DisclosureGroup(isExpanded: Binding(get: { isExpanded }, set: { setExpanded(node.row, $0) })) {
                    DisclosureRows(nodes: node.children, expanded: expanded, setExpanded: setExpanded, move: move, content: content)
                } label: {
                    content(node.row)
                }
            } else {
                content(node.row)
            }
        }
        .onMove(perform: move.map { move in { from, to in move(nodes.map(\.id), from, to) } })
    }
}
