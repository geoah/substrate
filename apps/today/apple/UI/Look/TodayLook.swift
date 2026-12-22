import SubstrateUI
import SwiftUI

/// The design guide's values (proposal 098, `docs/design-guide.md`), on the
/// kit's tokens where the kit has one and as the guide's own where it has
/// none: warm paper and ink, one green for what acts and what is chosen,
/// vermilion for what needs attention, the three flag colours and the six
/// grounds. Mneme's desktop app draws with the same values. Nothing else in
/// the app names a colour, a size or a font. Words read at 4.5:1 on their
/// fill in both appearances, marks at 3:1, and the three flags are apart in
/// lightness as well as hue (`LookTests`).
enum TodayLook {
    typealias Colour = DesignTokens.Colour

    // MARK: Colour

    /// Text, a project's tile.
    static let ink = Colour(light: 0x282521, dark: 0xF3EFE8)
    /// Second lines, kind glyphs, neutral pills, section labels and times:
    /// quiet words that still read at 4.5:1 on a card and on every ground.
    static let inkSecond = Colour(light: 0x5E574F, dark: 0xBCB5AA)
    /// Marks alone: chevrons, an empty option's ring. Never words.
    static let inkQuiet = Colour(light: 0x7E756B, dark: 0x9A9287)
    /// Paper: a card, a sheet, a control that scrolls.
    static let card = Colour(light: 0xFFFDFA, dark: 0x242320)
    /// Letters on ink: the initials of a project's tile.
    static let onInk = Colour(light: 0xFFFDFA, dark: 0x201F1D)
    /// Secondary buttons, chips, neutral pills.
    static let fillQuiet = Colour(light: 0xF6F3ED, dark: 0x302E2A)
    /// What acts and what is chosen: the primary button, a ticked box, the
    /// mark of a chosen option.
    static let action = Colour(light: 0x225847, dark: 0xA2D7BC)
    static let onAction = Colour(light: 0xFFFFFF, dark: 0x0F1F18)

    /// The assistant's hue: the outline of its box and of what it suggests.
    /// It is the green of what acts, always beside the sparkles, and what it
    /// only suggests is never filled with it.
    static let moss = Colour(light: 0x225847, dark: 0xA2D7BC)
    static let mossWords = Colour(light: 0x225847, dark: 0xB8EBD0)
    static let mossFill = Colour(light: 0xE1EBE3, dark: 0x244033)

    /// What needs attention now.
    static let urgent = Colour(light: 0xD63E18, dark: 0xFF8259)
    static let urgentWords = Colour(light: 0xA34420, dark: 0xFFA37A)
    static let urgentFill = Colour(light: 0xFBE9E1, dark: 0x43261D)

    static let cautionWords = Colour(light: 0x77521A, dark: 0xF5CF87)
    static let cautionFill = Colour(light: 0xF8EFDA, dark: 0x3E321B)

    /// The three flags. A flag is its stripe's colour and nothing else, so
    /// each reads at 3:1 or more on every surface a stripe is drawn on, in
    /// both appearances: a card, and a list of closed lines on any ground
    /// (`LookTests`). Medium was 2.1:1 and Low 1.9:1 on a white card. They
    /// differ in hue first, and still in lightness: in light mode High is
    /// the darkest and Low the palest; on a dark card the order turns, High
    /// the brightest and Low the dimmest.
    static let flagHigh = Colour(light: 0xD63E18, dark: 0xFF8259)
    static let flagMedium = Colour(light: 0xB26B00, dark: 0xCC922D)
    static let flagLow = Colour(light: 0x748399, dark: 0x8D9AA8)

    /// A surface over the ground that is not a card: a list of rows, a
    /// closed line. White over the ground, at `softOpacity`.
    static func soft(_ scheme: ColorScheme) -> Color { Color.white.opacity(softOpacity(dark: scheme == .dark)) }
    static func softOpacity(dark: Bool) -> Double { dark ? 0.07 : 0.55 }
    /// The strip and the bar at the bottom, where glass is not drawn.
    static func glass(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(red: 48 / 255, green: 46 / 255, blue: 42 / 255).opacity(0.78) : Color.white.opacity(0.74)
    }
    /// The line between two rows of a surface, and the edge of a sheet.
    static let rule = Colour(light: 0xE6E0D7, dark: 0x403C37)
    static func line(_ scheme: ColorScheme) -> Color { Color(hex: scheme == .dark ? rule.dark : rule.light) }
    /// The edge of a card or a control that lies on the ground.
    static let edge = Colour(light: 0xDDD6CC, dark: 0x403C37)
    /// The bed of an option list.
    static func bed(_ scheme: ColorScheme) -> Color { scheme == .dark ? Color.white.opacity(0.07) : ink.color.opacity(0.06) }

    // MARK: Sizes

    /// What stays one width at every scale: a flag's stripe, and a tick's
    /// ring. Every other size is the pane's at the scale it is drawn at
    /// (`PaneSizes`).
    static let stripeWidth: CGFloat = 4
    static let tickRing: CGFloat = 2

    /// Canonical corner radii shared across all `Island` cards, controls, badges, and sheets.
    enum Radius {
        static let micro: CGFloat = 4
        static let control: CGFloat = 8
        static let card: CGFloat = 12
        static let sheet: CGFloat = 16
    }

    /// A style's size at the default text size on an iPhone.
    static func points(_ style: Font.TextStyle) -> CGFloat {
        switch style {
        case .largeTitle: 34
        case .title: 28
        case .title2: 22
        case .title3: 20
        case .headline, .body: 17
        case .callout: 16
        case .subheadline: 15
        case .footnote: 13
        case .caption: 12
        case .caption2: 11
        @unknown default: 17
        }
    }
}

/// The pane's sizes and its type at the scale it is drawn at: 1 on an
/// iPhone and an iPad, whose text size is the system's, and the Mac's
/// `TextSize` there. A view reads them from its environment (`sizes`),
/// never from a value of its own or a global, so a new size draws it again
/// where it stands, with what is open in it and what is typed in it kept.
struct PaneSizes: Equatable, Sendable {
    /// What every size is multiplied by.
    var scale: CGFloat = 1

    /// A size of the pane at this scale, to the half point.
    func callAsFunction(_ points: CGFloat) -> CGFloat { scale == 1 ? points : (points * scale * 2).rounded() / 2 }

    /// From the edge of the screen to a card.
    var side: CGFloat { self(14) }
    /// From the top of a column's room to its first card, in every column
    /// alike: the day, the projects beside it, the conversation. Where the
    /// window has no status bar above (an iPhone Duo's panels) it is the
    /// room from the window's own edge, so it is no less than `side`.
    var columnTop: CGFloat { self(16) }
    /// From a card's edge to what is in it.
    var inset: CGFloat { self(DesignTokens.Spacing.content.points) }
    /// Between one card and the next, and above and below a row's text.
    var gap: CGFloat { self(DesignTokens.Spacing.row.points) }
    /// Between a glyph, tile or badge and the text beside it.
    var lead: CGFloat { self(DesignTokens.Spacing.group.points) }
    var betweenButtons: CGFloat { self(DesignTokens.Spacing.medium.points) }
    var betweenChips: CGFloat { self(DesignTokens.Spacing.small.points) }

    var cardRadius: CGFloat { self(26) }
    var listRadius: CGFloat { self(22) }
    var bedRadius: CGFloat { self(DesignTokens.Radius.card.points) }
    var optionRadius: CGFloat { self(12) }
    var chipRadius: CGFloat { self(9) }

    var target: CGFloat { self(DesignTokens.touchTarget) }
    /// The box a kind glyph, a tile or a badge leads a row in.
    var leadBox: CGFloat { self(26) }
    /// The least room a clock time takes before a line's words.
    var timeColumn: CGFloat { self(44) }
    var optionMark: CGFloat { self(22) }
    /// A tick's box, in its 44 point target: its side, its corners, and
    /// from its edge to the ring that says how much of a routine is logged.
    var tick: CGFloat { self(26) }
    var tickCorner: CGFloat { self(8) }
    var tickInset: CGFloat { self(6.5) }
    /// The widest the pane's one column is drawn, on a wide screen.
    var column: CGFloat { self(560) }

    var row: DayRow { DayRow(sizes: self) }

    /// The grid every closed line of the day stands on, so a task, a
    /// routine and a meeting line up down the list: the glyph's box, then
    /// the words, then what ends the line (a tick or a chevron), which
    /// ends at the same place on every line.
    struct DayRow {
        let sizes: PaneSizes

        /// From the surface's edge to the glyph's box, on a line with no flag.
        var leading: CGFloat { sizes(20) }
        /// From a tick's target to the surface's edge.
        var trailing: CGFloat { sizes.betweenButtons }
        /// The room a chevron stands in.
        var chevron: CGFloat { sizes(20) }
        /// From a chevron's room to the line's trailing inset: with it a
        /// down chevron ends where a tick's ring does, 16 points from the
        /// surface's edge, and the words of a line with a chevron run
        /// further than those of a line with a tick.
        var chevronInset: CGFloat { sizes(4) }
        /// The least a closed line is tall. A shorter one stands in the middle of it.
        var minimumHeight: CGFloat { sizes(56) }
        /// Between the words and a control or a row of marks under or beside them.
        let controlGap: CGFloat = 4
        /// Between a title and the line under it.
        let textGap: CGFloat = 1
        /// Between what a row says under its title and the button a list
        /// gave the row at that line's end: wide enough to part them with
        /// no mark between.
        var reasonGap: CGFloat { sizes(10) }
        let badgeGap: CGFloat = 3
        /// Two tied meetings stand this close to each other.
        var tieGap: CGFloat { sizes(5) }
        /// What the line that asks for a choice keeps clear of its band's lower edge.
        var askClearance: CGFloat { sizes.betweenChips }
    }

    var list: CardList { CardList(sizes: self) }

    /// The grid a list stands on where it is drawn on a card (a page's, an
    /// opened row's, a meeting's), which gives it no surface of its own: a
    /// flag's stripe at the card's own edge, then the box of what leads a
    /// line (a project's tile, a task's glyph), then its words, and what
    /// ends it (a tick, an arrow) in a column a whole target wide at the
    /// card's other edge. Every such list stands on it, so a project's
    /// tasks on its page start and end where the tasks of the page of every
    /// open task do.
    struct CardList {
        let sizes: PaneSizes

        /// The room a flag's stripe takes, kept by a line with no flag.
        var stripeRoom: CGFloat { sizes(10) }
        /// From the box of what leads a line to its words.
        var gap: CGFloat { sizes(8) }
        /// Where a line's words start, from the card's own edge.
        var words: CGFloat { stripeRoom + sizes.leadBox + gap }
    }

    // MARK: Type

    /// A Dynamic Type style, so text grows with the text size. A Mac has no
    /// text size of its own and its styles are a desktop's, far smaller:
    /// there the pane is drawn at the sizes an iPhone draws by default, so
    /// it is one design on every screen.
    func font(_ style: Font.TextStyle, weight: Font.Weight = .regular, design: Font.Design = .default) -> Font {
        #if os(macOS)
        Font.system(size: TodayLook.points(style) * scale, weight: weight, design: design)
        #else
        Font.system(style, design: design, weight: weight)
        #endif
    }

    var text: Fonts { Fonts(sizes: self) }

    /// A heading's font at `points` on an iPhone at the default text size,
    /// growing as `style` does: Newsreader, or the system's serif where the
    /// words have letters Newsreader has not (`DisplayFace`).
    func display(_ words: String, _ points: CGFloat, as style: Font.TextStyle) -> Font {
        guard DisplayFace.draws(words) else { return font(style, weight: .semibold, design: .serif) }
        #if os(macOS)
        return Font.custom(DisplayFace.name, fixedSize: points * scale)
        #else
        return Font.custom(DisplayFace.name, size: points, relativeTo: style)
        #endif
    }

    /// What a run of text is in the pane, each a Dynamic Type style so it
    /// grows with the text size.
    struct Fonts {
        let sizes: PaneSizes

        /// A tab's name, and a page's title.
        func pageTitle(_ words: String) -> Font { sizes.display(words, 32, as: .title) }
        /// The title of a sheet: what is open in it.
        func sheetTitle(_ words: String) -> Font { sizes.display(words, 24, as: .title2) }
        var leadTitle: Font { sizes.font(.title2, weight: .bold) }
        var openTitle: Font { sizes.font(.title3, weight: .semibold) }
        var rowTitle: Font { sizes.font(.callout, weight: .semibold) }
        var body: Font { sizes.font(.subheadline) }
        var bodyStrong: Font { sizes.font(.subheadline, weight: .medium) }
        var second: Font { sizes.font(.subheadline) }
        var footnote: Font { sizes.font(.footnote) }
        var sectionLabel: Font { sizes.font(.footnote, weight: .semibold) }
        var button: Font { sizes.font(.subheadline, weight: .semibold) }
        var wideButton: Font { sizes.font(.headline, weight: .semibold) }
        var pill: Font { sizes.font(.caption, weight: .semibold) }
        var time: Font { sizes.font(.subheadline, weight: .semibold, design: .rounded).monospacedDigit() }
        var stripEntry: Font { sizes.font(.footnote, weight: .semibold) }
        var stripSecond: Font { sizes.font(.caption, weight: .medium) }
        var option: Font { sizes.font(.subheadline, weight: .medium) }
        var optionChosen: Font { sizes.font(.subheadline, weight: .semibold) }
        var field: Font { sizes.font(.body) }
    }
}

extension EnvironmentValues {
    /// The sizes the pane is drawn at: the Mac's `TextSize` where the app
    /// sets one (`followingTextSize`), else an iPhone's.
    @Entry var sizes = PaneSizes()
}

extension ShapeStyle where Self == Color {
    static var ink: Color { TodayLook.ink.color }
    static var inkSecond: Color { TodayLook.inkSecond.color }
    static var inkQuiet: Color { TodayLook.inkQuiet.color }
    static var card: Color { TodayLook.card.color }
    static var onInk: Color { TodayLook.onInk.color }
    static var edge: Color { TodayLook.edge.color }
    static var fillQuiet: Color { TodayLook.fillQuiet.color }
    static var action: Color { TodayLook.action.color }
    static var onAction: Color { TodayLook.onAction.color }
    static var moss: Color { TodayLook.moss.color }
    static var mossWords: Color { TodayLook.mossWords.color }
    static var mossFill: Color { TodayLook.mossFill.color }
    static var urgent: Color { TodayLook.urgent.color }
    static var urgentWords: Color { TodayLook.urgentWords.color }
    static var urgentFill: Color { TodayLook.urgentFill.color }
    static var cautionWords: Color { TodayLook.cautionWords.color }
    static var cautionFill: Color { TodayLook.cautionFill.color }
}

/// A card's shadow: soft under a card on a ground. A surface that is a card
/// only while it is open keeps the shadow and draws it clear while closed
/// (`shown`), so it comes and goes with the card.
struct CardShadow: ViewModifier {
    @Environment(\.colorScheme) private var scheme
    var small = false
    var shown = true

    func body(content: Content) -> some View {
        content
            .shadow(color: .black.opacity(shown ? (scheme == .dark ? 0.30 : 0.04) : 0), radius: shown ? 0.5 : 0, y: shown ? 1 : 0)
            .shadow(
                color: .black.opacity(shown ? (scheme == .dark ? 0.36 : (small ? 0.07 : 0.10)) : 0), radius: shown ? (small ? 7 : 14) : 0,
                y: shown ? (small ? 4 : 10) : 0)
    }
}

extension View {
    func cardShadow(small: Bool = false, shown: Bool = true) -> some View { modifier(CardShadow(small: small, shown: shown)) }
}
