import SwiftUI
import TodayCore

/// How large a Mac draws the pane. An iPhone and an iPad follow the
/// system's text size; a Mac has none, and draws the day at an iPhone's
/// default sizes, which on a desktop read large. Each size here scales the
/// type and the room around it alike (`PaneSizes`), so the day keeps
/// its proportions and only takes less of the window. It is the device's
/// own choice, kept in its defaults, not the repository's.
public enum TextSize: String, CaseIterable, Identifiable, Sendable {
    case largest, larger, standard, smaller, smallest

    public var id: String { rawValue }

    /// The defaults key the choice is kept under.
    public static let key = "TodayTextSize"

    /// What the pane's sizes are multiplied by.
    public var scale: CGFloat {
        switch self {
        case .largest: 1.3
        case .larger: 1.15
        case .standard: 1
        case .smaller: 0.9
        case .smallest: 0.8
        }
    }

    public func label(_ words: ControlWords) -> String {
        switch self {
        case .largest: words.textSizeLargest
        case .larger: words.textSizeLarger
        case .standard: words.textSizeDefault
        case .smaller: words.textSizeSmaller
        case .smallest: words.textSizeSmallest
        }
    }

    /// The size kept on this device, Default where none is.
    public static var current: TextSize {
        get { UserDefaults.standard.string(forKey: key).flatMap(TextSize.init(rawValue:)) ?? .standard }
        set { UserDefaults.standard.set(newValue.rawValue, forKey: key) }
    }

    /// The next size up, or down; nil at either end.
    public var bigger: TextSize? { Self.allCases.firstIndex(of: self).flatMap { $0 > 0 ? Self.allCases[$0 - 1] : nil } }
    public var smaller: TextSize? {
        Self.allCases.firstIndex(of: self).flatMap { $0 + 1 < Self.allCases.count ? Self.allCases[$0 + 1] : nil }
    }
}

#if os(macOS)
extension View {
    /// Draws the pane at the text size kept in `store` (`TextSize`), as
    /// the sizes in the environment every view of it reads, so a new size
    /// draws each view again where it stands: the page that is open, the
    /// conversation and what is typed in it are kept.
    func followingTextSize(in store: UserDefaults = .standard) -> some View {
        modifier(FollowsTextSize(store: store))
    }
}

private struct FollowsTextSize: ViewModifier {
    @AppStorage private var textSize: String

    init(store: UserDefaults) {
        _textSize = AppStorage(wrappedValue: TextSize.standard.rawValue, TextSize.key, store: store)
    }

    func body(content: Content) -> some View {
        content.environment(\.sizes, PaneSizes(scale: (TextSize(rawValue: textSize) ?? .standard).scale))
    }
}
#endif
