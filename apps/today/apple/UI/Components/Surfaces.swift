import SwiftUI
import TodayCore

#if os(iOS)
import UIKit
#endif

extension Ground {
    /// The ground as a soft gradient, from its colour at the top down to
    /// paper (charcoal in dark mode). Work is paper itself, a shade deeper at
    /// the top, and every other moment tints it. The closing ground is dark
    /// in both modes.
    func stops(_ scheme: ColorScheme) -> [Gradient.Stop] {
        let (top, middle, bottom, at) = shades(dark: scheme == .dark)
        return [
            .init(color: Color(hex: top), location: 0), .init(color: Color(hex: middle), location: at),
            .init(color: Color(hex: bottom), location: 1),
        ]
    }

    /// The ground's three colours from its top down, and where the middle
    /// one stands.
    func shades(dark: Bool) -> (top: UInt32, middle: UInt32, bottom: UInt32, at: Double) {
        switch (self, dark) {
        case (.closing, _): (0x3A2A2E, 0x262021, 0x191817, 0.50)
        case (.waking, true): (0x443127, 0x2B2520, 0x1A1918, 0.45)
        case (.planning, true): (0x433820, 0x2A261E, 0x1A1918, 0.45)
        case (.working, true): (0x33302B, 0x272522, 0x1A1918, 0.45)
        case (.meeting, true): (0x3A2C35, 0x28232A, 0x1A1918, 0.42)
        case (.urgent, true): (0x52291E, 0x301F1A, 0x1A1918, 0.45)
        case (.waking, false): (0xF6DCC6, 0xF9ECDF, 0xFFFDFA, 0.45)
        case (.planning, false): (0xF3E0B8, 0xF8EED6, 0xFFFDFA, 0.45)
        case (.working, false): (0xECE4D7, 0xF5F0E7, 0xFFFDFA, 0.45)
        case (.meeting, false): (0xE4D3DC, 0xF0E6EA, 0xFFFDFA, 0.42)
        case (.urgent, false): (0xF7CFC0, 0xFAE4DB, 0xFFFDFA, 0.45)
        }
    }

    /// The scheme everything on this ground is drawn in: cards are dark on
    /// the closing ground whatever the system's mode.
    func scheme(in system: ColorScheme) -> ColorScheme { self == .closing ? .dark : system }

    /// The scheme a sheet over this ground asks for, so it is light or
    /// dark as the day under it is: dark on the closing ground, and the
    /// system's own (nil) on every other.
    var sheetScheme: ColorScheme? { self == .closing ? .dark : nil }
}

extension Color {
    init(hex: UInt32) {
        self.init(
            .sRGB, red: Double((hex >> 16) & 0xFF) / 255, green: Double((hex >> 8) & 0xFF) / 255, blue: Double(hex & 0xFF) / 255, opacity: 1)
    }
}

/// The colour behind the pane and every page: what the moment is. It is
/// never the only sign of a moment: the card on it says the same.
struct GroundView: View {
    var ground: Ground
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        LinearGradient(stops: ground.stops(scheme), startPoint: .top, endPoint: .bottom)
            .ignoresSafeArea()
    }
}

extension Ground {
    /// The ground's colour at the top of the screen, and at its bottom.
    func top(_ scheme: ColorScheme) -> Color { stops(scheme).first?.color ?? .clear }
    func bottom(_ scheme: ColorScheme) -> Color { stops(scheme).last?.color ?? .clear }
}

/// A clean edge where the day scrolls under the status bar or under what is
/// fixed at the bottom: the ground's own colour, whole at the screen's edge
/// and fading out toward the content. Without it the lines scrolling past
/// collide with the clock, and read as garbled glass under the field.
struct EdgeFade: ViewModifier {
    enum Edge {
        case top
        case bottom
    }

    var edge: Edge
    /// How far the colour takes to fade out, past the bar it covers.
    static let reach: CGFloat = 18
    @Environment(\.ground) private var ground
    @Environment(\.colorScheme) private var scheme

    func body(content: Content) -> some View {
        switch edge {
        case .top:
            // Over the content: whole under the status bar, gone a little below it.
            content.overlay(alignment: .top) {
                GeometryReader { proxy in
                    let inset = proxy.safeAreaInsets.top
                    let colour = ground.top(scheme)
                    LinearGradient(
                        stops: [
                            .init(color: colour, location: 0), .init(color: colour, location: inset / (inset + Self.reach)),
                            .init(color: colour.opacity(0), location: 1),
                        ], startPoint: .top, endPoint: .bottom
                    )
                    .frame(height: inset + Self.reach)
                    .offset(y: -inset)
                }
                .allowsHitTesting(false)
                .accessibilityHidden(true)
            }
        case .bottom:
            // Behind what is fixed there: whole under it and down to the screen's edge, fading in just above it.
            content.background {
                let colour = ground.bottom(scheme)
                LinearGradient(
                    stops: [
                        .init(color: colour.opacity(0), location: 0), .init(color: colour, location: 0.3), .init(color: colour, location: 1),
                    ], startPoint: .top, endPoint: .bottom
                )
                .padding(.top, -Self.reach)
                .ignoresSafeArea(edges: .bottom)
                .allowsHitTesting(false)
                .accessibilityHidden(true)
            }
        }
    }
}

extension View {
    func edgeFade(_ edge: EdgeFade.Edge) -> some View { modifier(EdgeFade(edge: edge)) }
}

/// Room at the top of the day for the controls the system draws in the top
/// leading corner of an iPad's window, which would sit over the bar's
/// date. The system says where they are only to a view laid out in that
/// corner: a line there is narrowed by them, and that is how the day knows
/// to start under them. Nothing on an iPhone, or with the window filling
/// the screen.
struct WindowControlsRoom: View {
    var showsBackground = true
    @State private var whole: CGFloat = 0
    @State private var clear: CGFloat = 0
    /// The controls' height, with the gap the system leaves above them.
    private static let room: CGFloat = 30

    var body: some View {
        #if os(iOS)
        if UIDevice.current.userInterfaceIdiom == .phone {
            EmptyView()
        } else {
            let needsRoom = clear > 0 && clear < whole - 1
            Color.clear
                .frame(maxWidth: .infinity)
                .frame(height: needsRoom ? Self.room : 0)
                .onGeometryChange(for: CGFloat.self) {
                    $0.size.width
                } action: {
                    whole = $0
                }
                .overlay(alignment: .top) {
                    Color.clear
                        .frame(maxWidth: .infinity)
                        .frame(height: 1)
                        .onGeometryChange(for: CGFloat.self) {
                            $0.size.width
                        } action: {
                            clear = $0
                        }
                        .containerCornerOffset(.leading, sizeToFit: true)
                }
                .groundBar(showsBackground && needsRoom)
                .allowsHitTesting(false)
                .accessibilityHidden(true)
        }
        #else
        Color.clear.frame(height: 0)
        #endif
    }
}

/// What is fixed at the top stands on the ground itself: what scrolls
/// under it fades into the ground's colour, so nothing shows through it.
struct GroundBar: ViewModifier {
    var shown = true
    @Environment(\.ground) private var ground
    @Environment(\.colorScheme) private var scheme

    func body(content: Content) -> some View {
        content.background {
            if shown {
                let colour = ground.top(scheme)
                LinearGradient(
                    stops: [.init(color: colour, location: 0), .init(color: colour, location: 0.82), .init(color: colour.opacity(0), location: 1)],
                    startPoint: .top, endPoint: .bottom
                )
                .padding(.bottom, -EdgeFade.reach)
                .ignoresSafeArea(edges: .top)
                .allowsHitTesting(false)
            }
        }
    }
}

extension View {
    func groundBar(_ shown: Bool = true) -> some View { modifier(GroundBar(shown: shown)) }
}

/// A card: paper on every ground (dark on the closing one), rounded, with
/// its inset, a fine edge and a soft shadow.
struct CardSurface: ViewModifier {
    /// The urgent card: its fill and outline are the urgent red's.
    var urgent = false
    @Environment(\.colorScheme) private var scheme
    @Environment(\.sizes) private var sizes

    func body(content: Content) -> some View {
        let shape = RoundedRectangle(cornerRadius: sizes.cardRadius, style: .continuous)
        content
            .padding(sizes.inset)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background {
                if urgent {
                    shape.fill(.urgentFill).overlay(shape.strokeBorder(.urgent, lineWidth: 1.5))
                } else {
                    shape.fill(.card).overlay(shape.strokeBorder(.edge, lineWidth: 1))
                }
            }
            .cardShadow()
    }
}

/// A surface over the ground that is not a card: a list of rows, a closed
/// line.
struct SoftSurface: ViewModifier {
    /// Its corners; nil is a list's (`PaneSizes.listRadius`).
    var radius: CGFloat?
    @Environment(\.colorScheme) private var scheme
    @Environment(\.sizes) private var sizes

    func body(content: Content) -> some View {
        content
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(TodayLook.soft(scheme), in: RoundedRectangle(cornerRadius: radius ?? sizes.listRadius, style: .continuous))
    }
}

/// Where a closed line stands among the lines it shares a surface with: a
/// run of closed rows reads as one list, square where two of them meet.
struct Joins: Equatable, Sendable {
    /// A line of the same run stands directly above it.
    var above = false
    var below = false
}

/// The surface of a thing of the day that is a line while it is closed and
/// a card while it is open. It is one surface whose shape, fill and shadow
/// change, so opening and closing are seen to happen and nothing is put in
/// the place of something else. It does not cut what it holds: what opens
/// under a head waits until the surface has grown over it (`Motion.under`).
/// The shadow is the surface's own, so nothing on a card casts one.
struct PanelSurface: ViewModifier {
    enum Kind: Equatable {
        /// Closed: the soft surface of a list, square where it joins the
        /// line above or the line below.
        case line(Joins)
        /// Open: a card on the ground. The urgent card's fill and outline
        /// are the urgent red's.
        case card(urgent: Bool = false)
    }

    var kind: Kind
    /// A closed line's corners where it joins nothing; nil is a list's
    /// (`PaneSizes.listRadius`).
    var radius: CGFloat?
    @Environment(\.colorScheme) private var scheme
    @Environment(\.sizes) private var sizes

    func body(content: Content) -> some View {
        let shape = UnevenRoundedRectangle(cornerRadii: radii, style: .continuous)
        content
            .frame(maxWidth: .infinity, alignment: .topLeading)
            .background {
                shape.fill(fill)
                    .cardShadow(shown: isCard)
                    .overlay(shape.strokeBorder(Color.urgent.opacity(kind == .card(urgent: true) ? 1 : 0), lineWidth: 1.5))
            }
    }

    private var isCard: Bool {
        if case .card = kind { true } else { false }
    }

    private var radii: RectangleCornerRadii {
        switch kind {
        case .card:
            return RectangleCornerRadii(
                topLeading: sizes.cardRadius, bottomLeading: sizes.cardRadius, bottomTrailing: sizes.cardRadius,
                topTrailing: sizes.cardRadius)
        case let .line(joins):
            let radius = radius ?? sizes.listRadius
            let top = joins.above ? 0 : radius
            let bottom = joins.below ? 0 : radius
            return RectangleCornerRadii(topLeading: top, bottomLeading: bottom, bottomTrailing: bottom, topTrailing: top)
        }
    }

    private var fill: Color {
        switch kind {
        case .card(urgent: true): .urgentFill
        case .card: .card
        case .line: TodayLook.soft(scheme)
        }
    }
}

/// The control layer: the priorities on top of the day and the field at
/// its bottom. Glass where the system draws it, a translucent fill where it
/// cannot (a gallery's offscreen window).
struct GlassSurface<S: InsettableShape>: ViewModifier {
    var shape: S
    /// The field, which what scrolls under must not show through.
    var dense = false
    @Environment(\.colorScheme) private var scheme
    @Environment(\.drawsGlass) private var drawsGlass

    func body(content: Content) -> some View {
        if drawsGlass {
            content.glassEffect(.regular, in: shape)
        } else {
            content
                .background(TodayLook.glass(scheme).opacity(dense ? 1.28 : 1), in: shape)
                .overlay(shape.strokeBorder(Color.white.opacity(scheme == .dark ? 0.12 : 0.85), lineWidth: 0.5))
                .cardShadow()
        }
    }
}

extension View {
    func card(urgent: Bool = false) -> some View { modifier(CardSurface(urgent: urgent)) }
    func soft(radius: CGFloat? = nil) -> some View { modifier(SoftSurface(radius: radius)) }
    func glass(in shape: some InsettableShape, dense: Bool = false) -> some View { modifier(GlassSurface(shape: shape, dense: dense)) }
    /// A line while closed, a card while open, on one surface (`PanelSurface`).
    func panel(_ kind: PanelSurface.Kind, radius: CGFloat? = nil) -> some View {
        modifier(PanelSurface(kind: kind, radius: radius))
    }

    /// The hairline between two rows of a list.
    func rowLine(_ show: Bool = true) -> some View { modifier(RowLine(show: show)) }
}

struct RowLine: ViewModifier {
    var show: Bool
    @Environment(\.colorScheme) private var scheme

    func body(content: Content) -> some View {
        content.overlay(alignment: .top) {
            if show { Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5).padding(.horizontal, 8) }
        }
    }
}

/// A section's label on a page: plain words above a group of rows.
struct SectionLabel: View {
    @Environment(\.sizes) private var sizes
    var text: String

    init(_ text: String) { self.text = text }

    var body: some View {
        Text(text)
            .font(sizes.text.sectionLabel)
            .foregroundStyle(.inkSecond)
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityAddTraits(.isHeader)
    }
}
