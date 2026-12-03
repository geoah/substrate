import SubstrateUI
import SwiftUI
import TodayCore

/// The bar on top of the day: the date, "Projects", and Settings where the
/// system gives the app no menu for it (an iPhone, an iPad). It stands on
/// the ground itself, with no surface of its own. The date is the day's
/// title: where the long one does not fit beside the buttons it is said
/// short, and at the largest text sizes it has a line to itself.
struct BarView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.words) private var words
    @Environment(\.dynamicTypeSize) private var typeSize
    var bar: BarPresentation
    /// Opens Settings; nil where the system has a menu for it.
    var openSettings: (() -> Void)?

    var body: some View {
        Group {
            if typeSize.isAccessibilitySize {
                VStack(alignment: .leading, spacing: 4) {
                    date(bar.date, wraps: true)
                    buttons
                }
            } else {
                HStack(alignment: .center, spacing: 0) {
                    ViewThatFits(in: .horizontal) {
                        date(bar.date)
                        date(bar.dateShort)
                    }
                    Spacer(minLength: 6)
                    buttons
                }
            }
        }
        // The date starts where the words of a section's label do, and what ends the bar ends where a row's
        // tick does: one edge on each side, all the way down the day.
        .padding(.leading, sizes.row.leading)
        .padding(.trailing, sizes.row.trailing + (sizes.target - sizes.tick) / 2 - (openSettings == nil ? 0 : (sizes.target - Self.circle) / 2))
        .frame(minHeight: sizes.target)
    }

    /// A small icon button's circle, inside its target.
    static let circle: CGFloat = 32

    private func date(_ text: String, wraps: Bool = false) -> some View {
        Text(text)
            .font(sizes.font(.title3, weight: .bold))
            .foregroundStyle(.ink)
            .lineLimit(wraps ? nil : 1)
            .fixedSize(horizontal: !wraps, vertical: true)
            .accessibilityAddTraits(.isHeader)
    }

    private var buttons: some View {
        HStack(spacing: 2) {
            PaneButton(bar.projects, small: true).fixedSize()
            if let openSettings {
                IconButton(Symbol.settings, label: words.settings, small: true, action: openSettings)
            }
        }
    }
}
