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
    /// A flag is its stripe's colour and nothing else, so the colour must
    /// read by itself: at 3:1 or more on a card and on a list of closed
    /// lines over every ground, in both appearances. Medium was 2.1:1 and
    /// Low 1.9:1 on a white card.
    @Test func everyFlagsStripeReadsAtThreeToOneOnEverySurfaceItIsDrawnOn() {
        let flags: [(String, TodayLook.Colour)] = [("High", TodayLook.flagHigh), ("Medium", TodayLook.flagMedium), ("Low", TodayLook.flagLow)]
        for dark in [false, true] {
            var surfaces: [(String, UInt32)] = [("a card", dark ? TodayLook.card.dark : TodayLook.card.light)]
            // The closing ground is dark in both appearances, and what stands on it is drawn dark with it.
            for ground in Ground.allCases where dark || ground != .closing {
                let shades = ground.shades(dark: dark)
                for (place, shade) in [("top", shades.top), ("middle", shades.middle), ("bottom", shades.bottom)] {
                    let list = DesignTokens.blend(0xFFFFFF, over: shade, opacity: TodayLook.softOpacity(dark: dark))
                    surfaces.append(("a list at the \(place) of the \(ground.rawValue) ground", list))
                }
            }
            for (word, colour) in flags {
                for (surface, fill) in surfaces {
                    let contrast = DesignTokens.contrast(dark ? colour.dark : colour.light, fill)
                    #expect(contrast >= 3, "\(word) on \(surface), \(dark ? "dark" : "light"): \(contrast)")
                }
            }
            // The three still differ in lightness: High the darkest of them in light, the brightest in dark.
            let light = flags.map { DesignTokens.luminance(dark ? $0.1.dark : $0.1.light) }
            #expect(dark ? light[0] > light[1] && light[1] > light[2] : light[0] < light[1] && light[1] < light[2])
        }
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
