import Foundation

/// Where speech becomes text.
public enum SpeechSource: String, Codable, Sendable, CaseIterable {
    /// Apple's speech model, on this device: nothing leaves it.
    case onDevice
    /// A vendor the substrate's operator pays for, through the substrate:
    /// the vendor's key stays on the server.
    case substrate
    /// A vendor, with the owner's own key, kept in this device's Keychain.
    case ownKey
}

/// A speech-to-text service the library speaks to, live and in batch.
public enum SpeechVendor: String, Codable, Sendable, CaseIterable {
    case openai
    case elevenlabs
    case soniox

    public var name: String {
        switch self {
        case .openai: "OpenAI"
        case .elevenlabs: "ElevenLabs"
        case .soniox: "Soniox"
        }
    }

    /// The models an own key runs, live and in batch. The substrate names
    /// its own (`HostedSpeech.Offer`).
    public var liveModel: String {
        switch self {
        case .openai: "gpt-4o-transcribe"
        case .elevenlabs: "scribe_v2_realtime"
        case .soniox: "stt-rt-v5"
        }
    }

    public var batchModel: String {
        switch self {
        case .openai: "gpt-4o-transcribe"
        case .elevenlabs: "scribe_v2"
        case .soniox: "stt-async-v5"
        }
    }

    /// Where an owner gets a key, shown beside the field.
    public var keyPage: URL {
        switch self {
        case .openai: URL(string: "https://platform.openai.com/api-keys")!
        case .elevenlabs: URL(string: "https://elevenlabs.io/app/settings/api-keys")!
        case .soniox: URL(string: "https://console.soniox.com")!
        }
    }

    /// What a key looks like, as the field's placeholder.
    public var keyPlaceholder: String {
        switch self {
        case .openai: "sk-…"
        case .elevenlabs: "sk_…"
        case .soniox: "Soniox API key"
        }
    }
}

/// The owner's choice of source and vendor, one per app. The language stays
/// the app's own setting, passed to each start.
public struct SpeechSettings: Codable, Equatable, Sendable {
    public var source: SpeechSource = .onDevice
    /// The vendor for `substrate` and `ownKey`; nil takes the first one the
    /// source offers.
    public var vendor: SpeechVendor?

    public init(source: SpeechSource = .onDevice, vendor: SpeechVendor? = nil) {
        self.source = source
        self.vendor = vendor
    }
}

/// The settings in the app's defaults, under one key.
public struct SpeechSettingsStore: Sendable {
    let suite: String?
    let key: String

    public init(suite: String? = nil, key: String = "speech.settings") {
        self.suite = suite
        self.key = key
    }

    private var defaults: UserDefaults { suite.flatMap(UserDefaults.init(suiteName:)) ?? .standard }

    public func load() -> SpeechSettings {
        guard let data = defaults.data(forKey: key), let settings = try? JSONDecoder().decode(SpeechSettings.self, from: data) else {
            return SpeechSettings()
        }
        return settings
    }

    public func save(_ settings: SpeechSettings) {
        guard let data = try? JSONEncoder().encode(settings) else { return }
        defaults.set(data, forKey: key)
    }
}
