#if canImport(SwiftUI)
import Foundation
import SubstrateAPI
import SubstrateAuth
import SubstrateDeviceApple
import SwiftUI

extension SpeechConfiguration {
    /// An app's configuration: its settings in its defaults, the owner's
    /// keys in its Keychain under `<bundle id>.speech`, and the substrate of
    /// the session `sessions` holds.
    public static func app(_ appName: String, sessions: SessionStore) -> SpeechConfiguration {
        let store = SpeechSettingsStore()
        return SpeechConfiguration(
            appName: appName, settings: { store.load() }, keys: .app(),
            substrate: { await sessions.load().map { SubstrateClient(server: $0.server, token: $0.secret) } })
    }

    /// The name the system shows for this app, for the sentences that name it.
    public static var bundleAppName: String {
        Bundle.main.object(forInfoDictionaryKey: "CFBundleDisplayName") as? String
            ?? Bundle.main.object(forInfoDictionaryKey: "CFBundleName") as? String ?? "This app"
    }
}

extension SpeechKeys {
    /// The app's own Keychain items for the owner's vendor keys.
    public static func app() -> SpeechKeys {
        SpeechKeys(storage: KeychainStorage(service: (Bundle.main.bundleIdentifier ?? "dev.reamde.substrate") + ".speech"))
    }
}

extension EnvironmentValues {
    /// Where a view's speech becomes text: the device's model unless the
    /// app says otherwise at its root.
    @Entry public var speech: SpeechConfiguration = .onDevice(appName: SpeechConfiguration.bundleAppName)
}
#endif
