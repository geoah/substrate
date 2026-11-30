import Foundation
import SubstrateDevice

/// The owner's own vendor keys, one item per vendor in a secure store (the
/// Keychain, on an Apple device). A key is read only to open a connection
/// to its own vendor and is never sent anywhere else, the substrate
/// included.
public struct SpeechKeys: Sendable {
    let storage: any ImmediateSessionStorage

    public init(storage: any ImmediateSessionStorage) {
        self.storage = storage
    }

    public func key(_ vendor: SpeechVendor) -> String? {
        guard case .found(let data) = storage.read(account: vendor.rawValue) else { return nil }
        let key = String(decoding: data, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
        return key.isEmpty ? nil : key
    }

    /// Keeps `key` for `vendor`; an empty one removes it.
    public func set(_ key: String, for vendor: SpeechVendor) throws {
        let trimmed = key.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty {
            try storage.delete(account: vendor.rawValue)
        } else {
            try storage.write(Data(trimmed.utf8), account: vendor.rawValue)
        }
    }
}
