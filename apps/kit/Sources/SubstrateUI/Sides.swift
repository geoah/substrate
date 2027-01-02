#if canImport(SwiftUI)
import SwiftUI

/// The two sides of a screen wide enough to have them. An iPhone Duo's fold is
/// the line between them, so nothing is ever on it.
public struct Sides: Equatable, Sendable {
    public var first: CGRect
    public var second: CGRect

    /// Nil where one column is right: a phone held upright, an iPhone Duo
    /// closed or open upright, and half of a screen shared with another app.
    public init?(_ proxy: GeometryProxy) {
        self.init(size: proxy.size, covered: proxy.safeAreaInsets.bottom, fold: proxy.fold)
    }

    /// One beside the other, not above it.
    public var areColumns: Bool { second.minX > 0 }

    /// The same, or nil where a side is narrower than a phone's own list: an
    /// iPhone Duo closed on its side has 297 points for each.
    public var roomy: Sides? { areColumns && min(first.width, second.width) < 340 ? nil : self }

    /// `covered` is what the keyboard takes from the height: a phone held
    /// upright is still upright with it up.
    init?(size: CGSize, covered: CGFloat = 0, fold: Fold?) {
        if let fold, fold.bent, !fold.runsDown {
            // Half open like a laptop: one above the other.
            first = CGRect(x: 0, y: 0, width: size.width, height: fold.frame.minY)
            second = CGRect(
                x: 0, y: fold.frame.maxY, width: size.width, height: size.height - fold.frame.maxY)
            return
        }
        guard size.width >= 700 || size.width > size.height + covered else { return nil }
        // Lying flat the two still meet at the fold, so bending it moves nothing.
        let middle =
            fold.flatMap { $0.runsDown ? $0.frame : nil }
            ?? CGRect(x: size.width / 2, y: 0, width: 0, height: size.height)
        first = CGRect(x: 0, y: 0, width: middle.minX, height: size.height)
        second = CGRect(x: middle.maxX, y: 0, width: size.width - middle.maxX, height: size.height)
    }
}

/// Lays the first view over the whole, or the two on their sides. One layout
/// for both, so a list keeps its place while the phone opens and closes.
public struct SidesLayout: Layout {
    public var sides: Sides?

    public init(sides: Sides?) { self.sides = sides }

    public func sizeThatFits(
        proposal: ProposedViewSize, subviews: Subviews, cache: inout ()
    ) -> CGSize {
        proposal.replacingUnspecifiedDimensions()
    }

    public func placeSubviews(
        in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()
    ) {
        let rooms = sides.map { [$0.first, $0.second] } ?? [CGRect(origin: .zero, size: bounds.size)]
        for (view, room) in zip(subviews, rooms) {
            view.place(
                at: CGPoint(x: bounds.minX + room.minX, y: bounds.minY + room.minY),
                proposal: ProposedViewSize(room.size))
        }
    }
}

/// An open iPhone Duo's fold where it runs through the middle of a view, in the
/// view's coordinates.
struct Fold: Equatable {
    var frame: CGRect
    /// The phone is half open.
    var bent: Bool
    /// From the top to the foot, with a side to its left and its right.
    var runsDown: Bool { frame.height > frame.width }

    /// Nil where the fold is near an edge: another app has the other half, or
    /// the view is on one side already.
    init?(frame: CGRect, bent: Bool, in size: CGSize) {
        self.frame = frame
        self.bent = bent
        let middle =
            frame.height > frame.width
            ? frame.midX / max(1, size.width) : frame.midY / max(1, size.height)
        guard (0.25 ... 0.75).contains(middle) else { return nil }
    }
}

extension GeometryProxy {
    /// The band the fold of a phone half open on its side takes down the view:
    /// a split view's columns meet in its middle and keep their content off it.
    /// Nil lying flat and on every other screen.
    public var bentFold: CGRect? { fold.flatMap { $0.bent && $0.runsDown ? $0.frame : nil } }

    /// Nil on every other screen.
    fileprivate var fold: Fold? {
        #if os(iOS)
        guard #available(iOS 27.1, *),
            let region = reservedRegions(kind: .division, options: .includeInactive).first
        else { return nil }
        return Fold(frame: region.frame, bent: region.isActive, in: size)
        #else
        return nil
        #endif
    }
}
#endif
