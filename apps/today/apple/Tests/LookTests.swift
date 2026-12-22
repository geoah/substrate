#if os(macOS)
import SubstrateUI
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// What the design guide's marks are held to as values: a flag's stripe
/// reads on every surface it is drawn on, an arrow says what a tap does,
/// and no button shows a tick before it is pressed.
@MainActor
@Suite struct LookTests {
    private typealias Surface = (name: String, fill: UInt32)

    /// The grounds in one appearance, where each is strongest, at its
    /// middle and at its foot. The closing ground is dark in both, and what
    /// stands on it is drawn dark with it.
    private static func grounds(dark: Bool) -> [Surface] {
        Ground.allCases.filter { dark || $0 != .closing }.flatMap { ground -> [Surface] in
            let shades = ground.shades(dark: dark)
            return [("top", shades.top), ("middle", shades.middle), ("bottom", shades.bottom)]
                .map { (name: "the \($0.0) of the \(ground.rawValue) ground", fill: $0.1) }
        }
    }

    /// What lies on a ground and holds rows: a card, a quiet fill, and a
    /// list of closed lines on every ground.
    private static func sheets(dark: Bool) -> [Surface] {
        [("a card", TodayLook.card), ("a quiet fill", TodayLook.fillQuiet)].map { (name: $0.0, fill: dark ? $0.1.dark : $0.1.light) }
            + grounds(dark: dark).map {
                (name: "a list at " + $0.name, fill: DesignTokens.blend(0xFFFFFF, over: $0.fill, opacity: TodayLook.softOpacity(dark: dark)))
            }
    }

    /// Each colour reads at `least` or more on each of `surfaces`.
    private static func read(_ colours: [(String, TodayLook.Colour)], at least: Double, dark: Bool, on surfaces: [Surface]) {
        for (word, colour) in colours {
            for surface in surfaces {
                let contrast = DesignTokens.contrast(dark ? colour.dark : colour.light, surface.fill)
                #expect(contrast >= least, "\(word) on \(surface.name), \(dark ? "dark" : "light"): \(contrast)")
            }
        }
    }

    /// Words read at 4.5:1 and marks at 3:1 wherever they are drawn, in both
    /// appearances: the inks and the green on the bare ground too, a tint's
    /// words on what lies on it and on their own fill.
    @Test func everyWordAndMarkReadsWhereItIsDrawn() {
        for dark in [false, true] {
            let sheets = Self.sheets(dark: dark)
            let everywhere = sheets + Self.grounds(dark: dark)
            Self.read([("Ink", TodayLook.ink), ("Second ink", TodayLook.inkSecond)], at: 4.5, dark: dark, on: everywhere)
            Self.read([("Quiet ink", TodayLook.inkQuiet), ("What acts", TodayLook.action), ("Moss", TodayLook.moss)], at: 3, dark: dark, on: everywhere)
            Self.read(
                [("Moss's words", TodayLook.mossWords), ("Urgent words", TodayLook.urgentWords), ("Caution", TodayLook.cautionWords)], at: 4.5,
                dark: dark, on: sheets)
            Self.read([("Urgent", TodayLook.urgent)], at: 3, dark: dark, on: sheets)
            for (fill, words) in [
                (TodayLook.action, [("A button's words", TodayLook.onAction)]), (TodayLook.ink, [("A project's letters", TodayLook.onInk)]),
                (TodayLook.mossFill, [("Moss's words", TodayLook.mossWords), ("Ink", TodayLook.ink), ("Second ink", TodayLook.inkSecond)]),
                (TodayLook.urgentFill, [("Urgent words", TodayLook.urgentWords), ("Ink", TodayLook.ink), ("Second ink", TodayLook.inkSecond)]),
                (TodayLook.cautionFill, [("Caution", TodayLook.cautionWords), ("Ink", TodayLook.ink)]),
            ] {
                Self.read(words, at: 4.5, dark: dark, on: [(name: "its own fill", fill: dark ? fill.dark : fill.light)])
            }
        }
    }

    /// What is chosen in the bar is told from what is not by its lightness,
    /// not by its hue alone, and a pill that is not chosen keeps its shape
    /// on the bare ground: its fill or its edge is apart from it.
    @Test func whatIsChosenIsToldFromWhatIsNot() {
        for dark in [false, true] {
            func shade(_ colour: TodayLook.Colour) -> UInt32 { dark ? colour.dark : colour.light }
            #expect(DesignTokens.contrast(shade(TodayLook.ink), shade(TodayLook.inkSecond)) >= 1.7)
            for ground in Self.grounds(dark: dark) {
                let shape = max(
                    DesignTokens.contrast(shade(TodayLook.fillQuiet), ground.fill), DesignTokens.contrast(shade(TodayLook.edge), ground.fill))
                #expect(shape >= 1.1, "An unchosen pill on \(ground.name), \(dark ? "dark" : "light"): \(shape)")
            }
        }
    }

    /// A flag is its stripe's colour and nothing else, so the colour must
    /// read by itself: at 3:1 or more on a card and on a list of closed
    /// lines over every ground, in both appearances. Medium was 2.1:1 and
    /// Low 1.9:1 on a white card.
    @Test func everyFlagsStripeReadsAtThreeToOneOnEverySurfaceItIsDrawnOn() {
        let flags: [(String, TodayLook.Colour)] = [("High", TodayLook.flagHigh), ("Medium", TodayLook.flagMedium), ("Low", TodayLook.flagLow)]
        for dark in [false, true] {
            Self.read(flags, at: 3, dark: dark, on: Self.sheets(dark: dark))
            // The three still differ in lightness: High the darkest of them in light, the brightest in dark.
            let light = flags.map { DesignTokens.luminance(dark ? $0.1.dark : $0.1.light) }
            #expect(dark ? light[0] > light[1] && light[1] > light[2] : light[0] < light[1] && light[1] < light[2])
        }
    }

    /// A heading is set in Newsreader where it has every character, and
    /// whole in the system's serif where it has not, so no line changes
    /// face in the middle.
    @Test func aHeadingIsOneFaceFromItsStartToItsEnd() {
        for words in ["Today", "Review Wei's refactor, PR 4188", "Café: “naïve” – £20 + 3…", "Beacon & Lantern\nweekly"] {
            #expect(DisplayFace.draws(words), "\(words)")
        }
        for words in ["Σήμερα", "Book the ταβέρνα", "Сегодня", "今日", "Athens → London", "Ship it 🚀"] { #expect(!DisplayFace.draws(words), "\(words)") }
    }

    /// Down opens in place and turns up while open; right opens a page.
    @Test func anArrowSaysWhatATapDoes() {
        #expect(Symbol.opens.systemName == "chevron.down" && Symbol.closes.systemName == "chevron.up" && Symbol.page.systemName == "chevron.right")
    }

    /// A button with a word draws no tick before it: what is finished is
    /// said by a tick's box, filled, and by the line that follows a Save.
    @Test func noButtonShowsATickBeforeItIsPressed() {
        #expect(ButtonPresentation("Done", glyph: .done, role: .primary).wordGlyph == nil)
        #expect(ButtonPresentation("Join", glyph: .join, role: .primary).wordGlyph == .join)
        // No button of the invented day's panes asks for one either.
        for fixture in TodayFixtures.all {
            var buttons: [ButtonPresentation] = []
            Self.collect(fixture.app.pane, into: &buttons)
            for button in buttons where !button.iconOnly { #expect(button.glyph != .done, "\(fixture.name): \(button.title)") }
        }
    }

    /// Every button anywhere inside a value, by reflection.
    static func collect(_ value: Any, into out: inout [ButtonPresentation]) {
        if let button = value as? ButtonPresentation { return out.append(button) }
        let mirror = Mirror(reflecting: value)
        for child in mirror.children { collect(child.value, into: &out) }
    }
}
#endif
