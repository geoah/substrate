#if os(macOS)
import Foundation
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// The day in the app's own look: at a phone's width, an iPad's, and a
/// Mac's, where the three tabs stand side by side, and at each moment that
/// has a ground of its own.
extension GalleryTests {
    /// A scene the core's fixtures hold, as the app's root draws it.
    private func day(_ name: String) throws -> some View {
        let scene = try #require(TodayFixtures.all.first { $0.name == name })
        return DayScreen(app: scene.app, alwaysIsland: true)
    }

    @Test func theLooksThreeTabsDraw() async throws {
        let working = try day("today-working")
        try await both("look-phone") { working }
        try await both("look-mac", size: CGSize(width: 1440, height: 900)) { working }
        try await write("look-ipad", working, size: CGSize(width: 834, height: 1194))
    }

    @Test(arguments: ["today-wake", "today-plan-row", "today-interrupt", "today-meeting", "today-wrap"])
    func theLooksGroundsDraw(_ scene: String) async throws {
        let moment = try day(scene)
        try await both("look-ground-\(scene)") { moment }
    }
}
#endif
