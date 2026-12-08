import SwiftUI
import TodayCore

/// The control marks the pane draws itself: a control's glyph acts only
/// inside a button's shape, or as the chevron of a row.
enum Symbol: String, Sendable {
    case back = "chevron.backward"
    /// Opens a page: after a button's word, and at the end of a line that opens one.
    case page = "chevron.right"
    /// What opens or folds in place, while it is closed: `RowChevron` turns it up while open.
    case opens = "chevron.down"
    /// Open in place: closes it.
    case closes = "chevron.up"
    case flag = "flag"
    case dismiss = "xmark"
    case settings = "gearshape"
    case tick = "checkmark"
    case thumbsUp = "hand.thumbsup"
    case thumbsDown = "hand.thumbsdown"
    /// Takes a finish back while it counts down.
    case undo = "arrow.uturn.backward"
    case add = "plus"
    case edit = "pencil"
    case dictate = "mic"
    case send = "arrow.up"
    /// Opens the day's conversation with the assistant.
    case chat = "bubble.left.and.text.bubble.right"
    /// Leaves the app: a page at its source, a record in a browser.
    case leaves = "arrow.up.right"
    /// Before the words of a field that narrows a list as it is typed in.
    case search = "magnifyingglass"

    var systemName: String { rawValue }
}

extension Glyph {
    /// The SF Symbol the kit names for it (`KindGlyphSpec`, `DesignTokens.Control`).
    var systemName: String {
        switch self {
        // Not a check in a circle: a task's row ends with a real tick, and
        // its kind's mark must not read as a second one.
        case .task: "list.clipboard"
        case .meeting: "calendar"
        case .routine: "repeat"
        case .night: "moon"
        case .moss: "sparkles"
        case .urgent: "flame"
        case .plan: "checklist"
        case .done: "checkmark"
        case .edit: "pencil"
        case .add: "plus"
        case .dictate: "mic"
        case .send: "arrow.up"
        case .join: "video"
        case .document: "doc.text"
        case .link: "arrow.up.right"
        case .clock: "clock"
        case .session: "terminal"
        case .away: "hourglass"
        }
    }
}

/// Where a tile, a badge or a glyph is drawn, which sets its size.
enum MarkSize {
    /// Inside a chip, and beside a meeting's title: 20 points.
    case chip
    /// Leading a row: 26 points.
    case row
    /// On the current item: a glyph is 24 points there.
    case lead
    /// Beside a page's title: 34 points.
    case page

    /// A tile's or a badge's side.
    func points(_ sizes: PaneSizes) -> CGFloat { sizes(basePoints) }

    private var basePoints: CGFloat {
        switch self {
        case .chip: 20
        case .row, .lead: 26
        case .page: 34
        }
    }

    func letters(_ sizes: PaneSizes) -> CGFloat { sizes(baseLetters) }

    private var baseLetters: CGFloat {
        switch self {
        case .chip: 9
        case .row, .lead: 11
        case .page: 14
        }
    }

    /// A tile's corners: barely rounded, so it never reads as a circle.
    func corner(_ sizes: PaneSizes) -> CGFloat { sizes(baseCorner) }

    private var baseCorner: CGFloat {
        switch self {
        case .chip: 3
        case .row, .lead: 4
        case .page: 5
        }
    }

    /// A glyph's size inside its box.
    func glyph(_ sizes: PaneSizes) -> CGFloat { sizes(baseGlyph) }

    private var baseGlyph: CGFloat {
        switch self {
        case .chip: 14
        case .row: 20
        case .lead: 24
        case .page: 26
        }
    }

    /// The box a bare glyph is drawn in: a tile's or a badge's side, or a
    /// little more than the glyph where the glyph is larger.
    func glyphBox(_ sizes: PaneSizes) -> CGFloat { max(glyph(sizes) + 4, points(sizes)) }
}

/// A kind's glyph in the box rows line up on: bare, with no fill and no
/// shape behind it, so it is never mistaken for a tile or a badge. The
/// urgent flame is in the urgent red; every other kind is in ink.
struct GlyphView: View {
    var glyph: Glyph
    var size: MarkSize = .row
    @Environment(\.sizes) private var sizes

    var body: some View {
        Image(systemName: glyph.systemName)
            .font(.system(size: size.glyph(sizes), weight: .regular))
            .foregroundStyle(tint)
            .frame(width: size.glyphBox(sizes), height: size.glyphBox(sizes))
            .accessibilityHidden(true)
    }

    private var tint: Color { glyph == .urgent ? .urgent : .ink }
}

/// A mark beside a row's words: a kind's glyph, a badge, a chevron. It
/// stands at the middle of the first line of those words, at every text
/// size and however many lines the words run to. An unseen letter in the
/// words' font gives that line's place and its baseline, so the mark sits
/// on one baseline with the words in a stack aligned on the first text
/// baseline, and in a stack aligned at the top it is as tall as one line of
/// them. The mark itself is laid over it and takes no room of its own
/// beyond `width` and `minHeight`. Only for marks that say nothing to
/// VoiceOver: a control goes beside the words, not in here.
struct FirstLineMark<Mark: View>: View {
    @Environment(\.sizes) private var sizes
    var width: CGFloat
    /// The least room it takes down the row: a glyph's box, so a line of
    /// one row of words is as tall as its glyph.
    var minHeight: CGFloat = 0
    /// The font of the words it stands beside; nil is a row's title's.
    var font: Font?
    @ViewBuilder var mark: () -> Mark

    var body: some View {
        Text(verbatim: "H")
            .font(font ?? sizes.text.rowTitle)
            .fixedSize()
            .hidden()
            .frame(width: width)
            .frame(minHeight: minHeight)
            .alignmentGuide(.firstTextBaseline) { $0[.firstTextBaseline] }
            .overlay { mark() }
            .accessibilityHidden(true)
    }
}

/// A control that ends a line and is as wide as its word: a meeting's
/// Join, a button a list gives its rows. It stands at the middle of the
/// first line of the row's words, as a tick's box does. An unseen letter
/// in the words' font gives that line's height, and the control is laid
/// on its middle with no height of its own: a row with a button is as
/// tall as one without, and the button's target reaches into the row's
/// own room above and below.
struct FirstLineControl<Control: View>: View {
    @Environment(\.sizes) private var sizes
    /// The least room it takes down the row, where the row's first line is
    /// as tall as a glyph's box.
    var minHeight: CGFloat = 0
    /// The font of the words it stands beside; nil is a row's title's.
    var font: Font?
    @ViewBuilder var control: () -> Control

    var body: some View {
        ZStack {
            Text(verbatim: "H").font(font ?? sizes.text.rowTitle).fixedSize().hidden().accessibilityHidden(true)
            // The control's own words are never the stack's first baseline: the unseen letter's is.
            control().fixedSize().frame(height: 0).alignmentGuide(.firstTextBaseline) { _ in .greatestFiniteMagnitude }
        }
        .frame(minHeight: minHeight)
        .alignmentGuide(.firstTextBaseline) { $0[.firstTextBaseline] }
        // Its edge is where a tick's box ends, so buttons, ticks and arrows end one column down the list.
        .padding(.trailing, (sizes.target - sizes.tick) / 2)
    }
}

/// The arrow at the trailing edge of a line, which says what a tap does:
/// down for what opens or folds in place, turned up while it is open, and
/// right for a line that opens a page. In the second ink. No other arrow
/// is drawn anywhere, and nothing moves up or down by hand.
struct RowChevron: View {
    enum Turn {
        /// Opens in place: down.
        case closed
        /// Open in place: up, and a tap closes it.
        case open
        /// Opens a page: right.
        case page
    }

    var turn: Turn
    @Environment(\.sizes) private var sizes

    var body: some View {
        Image(systemName: (turn == .page ? Symbol.page : Symbol.opens).systemName)
            .font(sizes.font(.footnote, weight: .semibold))
            .foregroundStyle(.inkSecond)
            // The same arrow turned over as its panel opens, not one arrow put in the place of another.
            .rotationEffect(.degrees(turn == .open ? 180 : 0))
            .frame(width: sizes(20), height: sizes(20))
            .accessibilityHidden(true)
    }
}
