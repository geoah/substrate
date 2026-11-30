#if canImport(SwiftUI)
import SubstrateAPI
import SwiftUI

/// The owner's choice of transcription, as every app shows it: where speech
/// becomes text, which vendor, and the key where it is the owner's own.
/// Sections for a `Form`; the app puts its own language row beside them.
public struct SpeechSettingsSections: View {
    @State private var settings: SpeechSettings
    @State private var key = ""
    @State private var offers: [HostedSpeech.Offer]?
    @State private var offersProblem: String?
    @State private var keyProblem: String?
    private let store: SpeechSettingsStore
    private let keys: SpeechKeys?
    private let substrate: @Sendable () async -> SubstrateClient?

    public init(store: SpeechSettingsStore, keys: SpeechKeys?, substrate: @escaping @Sendable () async -> SubstrateClient?) {
        self.store = store
        self.keys = keys
        self.substrate = substrate
        _settings = State(initialValue: store.load())
    }

    public var body: some View {
        Section {
            Picker("Transcription", selection: $settings.source) {
                Text("On this device").tag(SpeechSource.onDevice)
                Text("Through the substrate").tag(SpeechSource.substrate)
                if keys != nil { Text("With your own key").tag(SpeechSource.ownKey) }
            }
            switch settings.source {
            case .onDevice:
                EmptyView()
            case .substrate:
                substrateRows
            case .ownKey:
                ownKeyRows
            }
        } header: {
            Text("Speech to text")
        } footer: {
            Text(footer)
        }
        .onChange(of: settings) { _, new in store.save(new) }
        .task(id: settings.source) {
            if settings.source == .substrate { await loadOffers() }
            if settings.source == .ownKey { readKey() }
        }
    }

    private var footer: String {
        switch settings.source {
        case .onDevice:
            "Apple's speech model, on this device. Nothing you say leaves it."
        case .substrate:
            "What you say goes to the vendor through your substrate, which holds the key and counts it against the site's daily allowance."
        case .ownKey:
            "What you say goes straight to \((settings.vendor ?? .openai).name) with your key, which stays in this device's Keychain."
        }
    }

    @ViewBuilder private var substrateRows: some View {
        if let offers, !offers.isEmpty {
            Picker("Service", selection: vendorBinding(offered: offers.compactMap(\.vendor))) {
                ForEach(offers.compactMap(\.vendor), id: \.self) { Text($0.name).tag($0) }
            }
            if let offer = offers.first(where: { $0.vendor == (settings.vendor ?? offers.first?.vendor) }) {
                LabeledContent("Live model", value: offer.liveModel ?? "None")
                LabeledContent("Recording model", value: offer.batchModel ?? "None")
            }
        } else if let offersProblem {
            Label(offersProblem, systemImage: "exclamationmark.triangle").foregroundStyle(.secondary)
        } else if offers != nil {
            Label("This substrate offers no transcription. Speech is turned into text on this device until it does.", systemImage: "info.circle")
                .foregroundStyle(.secondary)
        } else {
            HStack {
                Text("Asking the substrate…").foregroundStyle(.secondary)
                Spacer()
                ProgressView()
            }
        }
    }

    @ViewBuilder private var ownKeyRows: some View {
        Picker("Service", selection: vendorBinding(offered: SpeechVendor.allCases)) {
            ForEach(SpeechVendor.allCases, id: \.self) { Text($0.name).tag($0) }
        }
        let vendor = settings.vendor ?? .openai
        LabeledContent("API key") {
            SecureField(vendor.keyPlaceholder, text: $key)
                .textContentType(.password)
                .multilineTextAlignment(.trailing)
                .onSubmit(saveKey)
                .onChange(of: key) { saveKey() }
        }
        if let keyProblem {
            Label(keyProblem, systemImage: "exclamationmark.triangle").foregroundStyle(.secondary)
        }
        Link("Get a \(vendor.name) key", destination: vendor.keyPage)
    }

    private func vendorBinding(offered: [SpeechVendor]) -> Binding<SpeechVendor> {
        Binding(
            get: { settings.vendor.flatMap { offered.contains($0) ? $0 : nil } ?? offered.first ?? .openai },
            set: {
                settings.vendor = $0
                readKey()
            })
    }

    private func readKey() {
        key = keys?.key(settings.vendor ?? .openai) ?? ""
        keyProblem = nil
    }

    private func saveKey() {
        do {
            try keys?.set(key, for: settings.vendor ?? .openai)
            keyProblem = nil
        } catch {
            keyProblem = "The key could not be kept in the Keychain."
        }
    }

    private func loadOffers() async {
        offersProblem = nil
        guard let client = await substrate() else {
            offers = []
            offersProblem = "Sign in to a substrate to use its transcription."
            return
        }
        do {
            offers = try await HostedSpeech(client: client).offers()
        } catch {
            offers = []
            offersProblem = "The substrate could not be asked: \((error as? LocalizedError)?.errorDescription ?? error.localizedDescription)"
        }
    }
}
#endif
