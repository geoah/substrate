#if canImport(SwiftUI)
import SwiftUI
import Testing

@testable import SubstrateUI

/// The sizes are an iPhone Duo's, in points, without its column.
struct SidesTests {
    private let side = CGSize(width: 867, height: 620)
    private let upright = CGSize(width: 669, height: 840)

    private func fold(_ frame: CGRect, bent: Bool, in size: CGSize) -> Fold? {
        Fold(frame: frame, bent: bent, in: size)
    }

    @Test func aPhoneHeldUprightHasOneColumn() {
        #expect(Sides(size: CGSize(width: 402, height: 760), fold: nil) == nil)
        #expect(Sides(size: CGSize(width: 382, height: 600), fold: nil) == nil)
    }

    @Test func aWideScreenWithoutAFoldIsHalved() throws {
        let sides = try #require(Sides(size: CGSize(width: 1000, height: 700), fold: nil))
        #expect(sides.first.width == 500)
        #expect(sides.second.minX == 500)
    }

    @Test func onItsSideTheTwoMeetAtTheFoldFlatOrBent() throws {
        let line = CGRect(x: 455, y: 0, width: 40, height: 620)
        let flat = try #require(Sides(size: side, fold: fold(line, bent: false, in: side)))
        let bent = try #require(Sides(size: side, fold: fold(line, bent: true, in: side)))
        #expect(flat == bent)
        #expect(flat.first.maxX == 455)
        #expect(flat.second.minX == 495)
        #expect(flat.second.maxX == 867)
    }

    @Test func uprightItIsOneColumnUntilItIsBent() throws {
        let line = CGRect(x: 0, y: 400, width: 669, height: 40)
        #expect(Sides(size: upright, fold: fold(line, bent: false, in: upright)) == nil)
        let bent = try #require(Sides(size: upright, fold: fold(line, bent: true, in: upright)))
        #expect(bent.first.maxY == 400)
        #expect(bent.second.minY == 440)
        #expect(bent.second.maxY == 840)
    }

    @Test func theKeyboardTurnsNoPhoneOnItsSide() {
        #expect(Sides(size: CGSize(width: 382, height: 280), covered: 360, fold: nil) == nil)
        #expect(Sides(size: CGSize(width: 669, height: 480), covered: 360, fold: nil) == nil)
        #expect(Sides(size: CGSize(width: 594, height: 180), covered: 260, fold: nil) != nil)
    }

    @Test func aFoldAtTheEdgeIsNotOurs() {
        let half = CGSize(width: 455, height: 620)
        #expect(fold(CGRect(x: 450, y: 0, width: 20, height: 620), bent: true, in: half) == nil)
    }

    @Test func theTwoAreColumnsOnlyBesideEachOther() throws {
        let across = CGRect(x: 0, y: 400, width: 669, height: 40)
        let bent = try #require(Sides(size: upright, fold: fold(across, bent: true, in: upright)))
        #expect(!bent.areColumns)
        #expect(try #require(Sides(size: side, fold: nil)).areColumns)
    }

    @Test func aListHasItsOwnSideOnlyWhereItFits() throws {
        let closed = try #require(Sides(size: CGSize(width: 594, height: 410), fold: nil))
        #expect(closed.areColumns)
        #expect(closed.roomy == nil)
        let line = CGRect(x: 455, y: 0, width: 40, height: 620)
        #expect(try #require(Sides(size: side, fold: fold(line, bent: false, in: side))).roomy != nil)
        let across = CGRect(x: 0, y: 400, width: 669, height: 40)
        #expect(try #require(Sides(size: upright, fold: fold(across, bent: true, in: upright))).roomy != nil)
    }

    /// The menu's split view: an iPad and the open phone on its side, never the
    /// open phone upright, whose width is regular too.
    @Test func theListAndTheRecordStandSideBySideWhereBothFit() {
        #expect(AppMenuRoot<EmptyView, EmptyView>.splits(width: 867, compact: false, phone: true))
        #expect(!AppMenuRoot<EmptyView, EmptyView>.splits(width: 669, compact: false, phone: true))
        #expect(!AppMenuRoot<EmptyView, EmptyView>.splits(width: 900, compact: true, phone: true))
        #expect(AppMenuRoot<EmptyView, EmptyView>.splits(width: 678, compact: false, phone: false))
        #expect(!AppMenuRoot<EmptyView, EmptyView>.splits(width: 678, compact: true, phone: false))
    }
}
#endif
