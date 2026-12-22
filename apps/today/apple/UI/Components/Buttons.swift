import SubstrateUI
import SwiftUI
import TodayCore

/// Anything that does something: a capsule with a word, and a target of at
/// least 44 points. There are no bare words that act, and a choice is
/// never a button.
///
/// A button is one of three, and a card never shows a fourth look:
///
/// - **primary**: filled in green. What the card is for (Send, Start a
///   session, Join, Save), and one on a card at most;
/// - **secondary**: tinted. Everything else that acts;
/// - **link**: tinted and low, its word followed by the arrow of a link
///   that opens elsewhere: a way out to a source, in one size wherever one
///   is drawn.
///
/// Its face is one of two heights: a whole target (44 points) where it
/// stands by itself, and low (28) where it ends a line of words or stands
/// among them, with the same whole target around it. The cases below are
/// those three in the places they stand: none adds a look.
struct TodayButtonStyle: ButtonStyle {
    enum Kind {
        /// Primary: Send, Start a session, Open the session.
        case primary
        /// Primary, across the card: the one action of a save card or the
        /// plan's row.
        case wide
        /// Secondary: Got it, Copy the brief, Open the thread, Not now.
        case secondary
        /// Secondary on a tinted box, where the quiet fill would not show:
        /// what the assistant can do, inside its box.
        case onTint
        /// Secondary beside the primary across a card: Skip.
        case beside
        /// Secondary and low: All projects, Show all, Take Moss's answer.
        case small
        /// Secondary and low, at the end of a line of words: the first
        /// step that ends a row of Next, "Still open", "Give it to me".
        /// What stands under the row's title runs under it untouched.
        case step
        /// Primary and low: Join, where it ends a meeting's line.
        case stepPrimary
        /// A link out to a source: Slack, Gmail, Record.
        case link
        /// Secondary, its word in the urgent red: Remove.
        case destructive
    }

    var kind: Kind = .secondary
    /// The button is a countdown and the way back: how much of the wait is
    /// left, from 1 to 0. It keeps its size and is drawn as a quiet fill
    /// with a darker one draining out of it, so its word reads on both.
    /// Nil for a button that is not counting.
    var left: Double?
    /// The button stands under another control (a row's tick): its target
    /// is a whole one still, hung below its shape, so a touch on the
    /// control over it is never this button's.
    var hangs = false
    @Environment(\.isEnabled) private var enabled
    @Environment(\.colorScheme) private var scheme
    @Environment(\.sizes) private var sizes

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(sizes.text.button)
            .multilineTextAlignment(.center)
            .foregroundStyle(left == nil ? words : .ink)
            .padding(.horizontal, sizes(low ? 12 : 16))
            .padding(.vertical, sizes(low ? 4 : 6))
            .frame(maxWidth: kind == .wide ? .infinity : nil, minHeight: low ? sizes(28) : sizes.target)
            .background {
                if let left { drain(left) } else { fill }
            }
            .opacity(enabled ? (configuration.isPressed ? 0.7 : 1) : 0.35)
            .contentShape(HangingTarget(hangs: hangs))
    }

    /// The countdown: the quiet fill, and over it a darker one whose
    /// trailing edge runs back to the start as the wait runs out.
    private func drain(_ left: Double) -> some View {
        let ink = TodayLook.ink.color
        return Capsule().fill(ink.opacity(scheme == .dark ? 0.12 : 0.07))
            .overlay {
                Capsule().fill(ink.opacity(scheme == .dark ? 0.30 : 0.20))
                    .mask(alignment: .leading) { Rectangle().scaleEffect(x: max(0, min(1, left)), anchor: .leading) }
            }
    }

    /// A low face: where the button ends a line of words or stands among them.
    private var low: Bool {
        switch kind {
        case .small, .step, .stepPrimary, .link: true
        default: false
        }
    }

    /// Filled in green: the card's one primary button.
    private var filled: Bool { kind == .primary || kind == .wide || kind == .stepPrimary }

    private var words: Color { filled ? .onAction : kind == .destructive ? .urgentWords : .ink }

    @ViewBuilder private var fill: some View {
        let shape = Capsule()
        if filled {
            shape.fill(.action)
        } else if kind == .onTint {
            shape.fill(.card).shadow(color: .black.opacity(0.08), radius: 1, y: 0.5)
        } else {
            shape.fill(TodayLook.ink.color.opacity(scheme == .dark ? 0.12 : 0.07))
        }
    }
}

/// A button's target: a whole one around its shape (`TouchTarget`), or,
/// where it hangs under another control, a whole one that begins a little
/// over its shape and reaches down.
struct HangingTarget: Shape {
    var hangs: Bool
    /// How far over its shape a hanging target reaches.
    static let over: CGFloat = 2

    func path(in rect: CGRect) -> Path {
        guard hangs else { return TouchTarget().path(in: rect) }
        let least = DesignTokens.touchTarget
        let wide = rect.insetBy(dx: min(0, (rect.width - least) / 2), dy: 0)
        return Path(CGRect(x: wide.minX, y: rect.minY - Self.over, width: wide.width, height: max(rect.height + Self.over, least)))
    }
}

extension ButtonStyle where Self == TodayButtonStyle {
    static func today(_ kind: TodayButtonStyle.Kind) -> TodayButtonStyle { TodayButtonStyle(kind: kind) }
    static func today(_ kind: TodayButtonStyle.Kind, left: Double) -> TodayButtonStyle { TodayButtonStyle(kind: kind, left: left) }
}

/// A button's word with the glyph of what it does before it, or the right
/// chevron after it when it opens a page. The arrow of a link that opens
/// elsewhere stands after the word, as it does on every other button that
/// leaves the app ("Open", a source's name).
struct ButtonWord: View {
    @Environment(\.sizes) private var sizes
    var text: String
    var glyph: Glyph?
    var opensPage = false

    var body: some View {
        HStack(spacing: 6) {
            if let glyph, glyph != .link { Image(systemName: glyph.systemName).font(sizes.font(.footnote, weight: .bold)) }
            Text(text)
            if glyph == .link { Image(systemName: Symbol.leaves.systemName).font(sizes.font(.caption, weight: .bold)).accessibilityHidden(true) }
            if opensPage { Image(systemName: Symbol.page.systemName).font(sizes.font(.caption, weight: .bold)) }
        }
    }
}

/// A tick: what finishes a thing from its row or its line, and what says
/// whether it is finished. It is a box, as a thing to tick off has, and
/// never a ring, which is the mark of one option among several. While the
/// thing is open the box is empty, so it is never read as done. Finished,
/// it is filled in green with the tick in it, and a tap takes the finish
/// back. A routine with some of its items logged has a small ring in its
/// box, drawn as far round as it is logged. The mark is 26 points in a 44
/// point target.
struct TickButton: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.tickSide) private var side
    /// What a tap does, for VoiceOver: the mark has no word of its own.
    var label: String
    var done: Bool
    /// How much of an open thing is logged, above 0 and below 1.
    var part: Double?
    var action: () -> Void

    @Environment(\.isEnabled) private var enabled

    var body: some View {
        Button(action: action) {
            if side != nil {
                // Smaller, its box stands in the room it is given, a whole target that is its alone.
                TickMark(done: done, part: part)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .contentShape(Rectangle())
            } else {
                TickMark(done: done, part: part)
                    .frame(minWidth: sizes.target, minHeight: sizes.target)
                    .contentShape(Rectangle())
            }
        }
        .buttonStyle(.plain)
        .opacity(enabled ? 1 : 0.35)
        .accessibilityLabel(label)
        // The row beside it says how many are logged; reached by itself, the tick says how much.
        .accessibilityValue(done ? "" : part.map { "\($0.formatted(.percent.precision(.fractionLength(0)))) logged" } ?? "")
        .accessibilityAddTraits(done ? .isSelected : [])
    }
}

/// The mark of a tick (`TickButton`): an empty box, a box with how much is
/// logged drawn in it, or a filled box with the tick.
struct TickMark: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.tickSide) private var tickSide
    var done: Bool
    var part: Double?

    /// The box every state of a tick is drawn in, the countdown's too, at
    /// `side` where it is drawn smaller.
    static func box(_ sizes: PaneSizes, side: CGFloat? = nil) -> RoundedRectangle {
        RoundedRectangle(cornerRadius: side.map { sizes.tickCorner * $0 / sizes.tick } ?? sizes.tickCorner, style: .continuous)
    }

    private var side: CGFloat { tickSide ?? sizes.tick }

    var body: some View {
        ZStack {
            if done {
                Self.box(sizes, side: tickSide).fill(.action)
                Image(systemName: Symbol.tick.systemName)
                    .font(.system(size: sizes(13) * side / sizes.tick, weight: .bold))
                    .foregroundStyle(.onAction)
            } else {
                Self.box(sizes, side: tickSide).strokeBorder(.inkSecond, lineWidth: TodayLook.tickRing)
                if let part {
                    // How much is logged: a ring inside the box, from the top, clockwise, over its own faint track.
                    Circle().stroke(TodayLook.ink.color.opacity(0.16), lineWidth: 2.5).padding(sizes.tickInset)
                    Circle().trim(from: 0, to: max(0, min(1, part)))
                        .stroke(.ink, style: StrokeStyle(lineWidth: 2.5, lineCap: .round))
                        .rotationEffect(.degrees(-90))
                        .padding(sizes.tickInset)
                }
            }
        }
        .frame(width: side, height: side)
        .accessibilityHidden(true)
    }
}

/// One glyph in a circle, 36 points or 32, with a 44 point target: an icon
/// acts only inside a shape.
struct IconButton: View {
    enum Look {
        /// Tinted: edit, back, add, close, the flag control.
        case quiet
        /// Filled in green: dictate, send.
        case filled
        /// Open: the flag control while its list is shown.
        case pressed
    }

    var symbol: String
    /// What it does, for VoiceOver: the icon has no word of its own.
    var label: String
    var small = false
    var look: Look = .quiet
    var action: () -> Void

    @Environment(\.isEnabled) private var enabled

    var body: some View {
        Button(action: action) {
            IconFace(symbol: symbol, small: small, look: look)
        }
        .buttonStyle(.plain)
        .opacity(enabled ? 1 : 0.35)
        .accessibilityLabel(label)
    }

    init(_ symbol: Symbol, label: String, small: Bool = false, look: Look = .quiet, action: @escaping () -> Void) {
        self.init(systemName: symbol.systemName, label: label, small: small, look: look, action: action)
    }

    init(_ glyph: Glyph, label: String, small: Bool = false, look: Look = .quiet, action: @escaping () -> Void) {
        self.init(systemName: glyph.systemName, label: label, small: small, look: look, action: action)
    }

    init(systemName: String, label: String, small: Bool = false, look: Look = .quiet, action: @escaping () -> Void) {
        symbol = systemName
        self.label = label
        self.small = small
        self.look = look
        self.action = action
    }
}

/// An icon button's face (`IconButton`), for a control that takes more than
/// a tap: the glyph in its circle, inside a 44 point target.
struct IconFace: View {
    @Environment(\.sizes) private var sizes
    var symbol: String
    var small = false
    var look: IconButton.Look = .quiet

    @Environment(\.colorScheme) private var scheme

    var body: some View {
        Image(systemName: symbol)
            .font(.system(size: small ? 14 : 16, weight: .semibold))
            .foregroundStyle(look == .filled ? AnyShapeStyle(.onAction) : AnyShapeStyle(.ink))
            .frame(width: side, height: side)
            .background(Circle().fill(fill))
            .frame(minWidth: sizes.target, minHeight: sizes.target)
            .contentShape(Rectangle())
    }

    private var side: CGFloat { small ? 32 : 36 }

    private var fill: Color {
        switch look {
        case .quiet: TodayLook.ink.color.opacity(scheme == .dark ? 0.12 : 0.07)
        case .filled: .action
        case .pressed: TodayLook.ink.color.opacity(scheme == .dark ? 0.24 : 0.16)
        }
    }
}
