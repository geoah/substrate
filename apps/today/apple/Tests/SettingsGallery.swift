#if os(macOS)
import SubstrateScreens
import SubstrateUI
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

extension GalleryTests {
    /// Settings in its order: the server and signing out, what is this
    /// device's own (a Mac's text size and "Columns", each a list of rows
    /// with one chosen) and what the device keeps, then the assistant's
    /// instructions behind one line, closed and opened in place to all of
    /// them; then how it prepares, and the app last. And the form where
    /// the window can never have two columns, which has no "Columns".
    @Test func settingsDrawInTheirOrder() async throws {
        let moss = MossSettings(
            rows: [
                MossSettings.Row(
                    id: "a", text: "Suggest, never act. Every change is a proposal the owner accepts. Never send a message; draft it.", on: true,
                    source: "Came with a package"),
                MossSettings.Row(
                    id: "b", text: "Never estimate how long something takes or whether the day fits. Only real times.", on: false,
                    source: "Came with a package"),
                MossSettings.Row(id: "c", text: "Write to me in British English.", on: true, source: "Yours"),
            ], footer: "Moss reads these at the start of everything it does, here and in every other app. One that is off is not read.")
        let screen = SettingsPresentation(sections: [
            SettingsSection(
                id: .app("prepare"), title: "Preparing the day",
                rows: [
                    SettingsRow(id: .app("assistantPrepares"), label: "Moss prepares the day", control: .toggle(true)),
                    SettingsRow(
                        id: .app("prepareAt"), label: "The morning is prepared at",
                        control: .choice(selected: "06:30", options: ["06:00", "06:30", "07:00"].map { SettingsOption(id: $0, label: $0) })),
                ], footer: "Each morning Moss writes its advice on your suggested tasks and what to know before the day's meetings."),
            SettingsSection(
                id: .repository, title: "Repository",
                rows: [
                    SettingsRow(id: .repository(.server), label: "Server", control: .value("substrate.example.com", verbatim: true)),
                    SettingsRow(id: .repository(.repository), label: "Repository", control: .value("owner.example", verbatim: true)),
                    SettingsRow(id: .app("signout"), label: "Sign Out", control: .action(destructive: true, enabled: true)),
                ]),
            SettingsSection(
                id: .storage, title: "On this device",
                rows: [
                    SettingsRow(id: .storage(.area(.records)), label: "Saved records", control: .value("4.2 MB", verbatim: false)),
                    SettingsRow(id: .storage(.area(.outbox)), label: "Waiting to be sent", control: .value("3 changes", verbatim: false)),
                ], footer: "Saved copies are read again from your substrate when needed. Changes waiting to be sent are never cleared."),
            SettingsSection(
                id: .about, title: "About", rows: [SettingsRow(id: .about(.version), label: "Version", control: .value("0.128.0 (1)", verbatim: false))]),
        ])
        // What the device keeps is a drawing's own: no choice made on this machine is in the picture.
        let suite = "SettingsGallery-\(UUID().uuidString)"
        let device = try #require(UserDefaults(suiteName: suite))
        defer { device.removePersistentDomain(forName: suite) }
        func form(opened: Bool = false, columns: Bool = true) -> some View {
            TodaySettingsForm(
                screen: screen, moss: moss, words: ControlWords(), perform: { _ in }, send: { _ in }, edit: { _ in }, opened: opened,
                columns: columns, device: device
            ) {
                EmptyView()
            }
        }
        #expect(moss.line == "Moss's instructions, 3")
        try await both("settings-form", size: CGSize(width: 393, height: 1500)) { form() }
        try await both("settings-form-instructions-open", size: CGSize(width: 393, height: 2100)) { form(opened: true) }
        try await write("settings-form-mac", form(opened: true), size: CGSize(width: 620, height: 1900))
        // A window that can never have two columns (an iPhone's) has nothing to choose about them.
        try await write("settings-form-no-columns", form(columns: false), size: CGSize(width: 393, height: 1300))
    }
}
#endif
