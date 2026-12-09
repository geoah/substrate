import SubstrateUI
import SwiftUI
import TodayCore

/// Moss configuration sheet (standing instructions, attention rules, and memory),
/// opened from the floating day-chat header's sliders button and also mirrored in
/// Settings so no nested tabs are needed.
struct IslandMossSettingsView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(IslandNav.self) private var envNav: IslandNav?

    var app: TodayPresentation

    @State private var editingInstruction: MossSettings.Row?

    private var moss: IslandMossPresentation { app.island.moss }

    var body: some View {
        VStack(alignment: .leading, spacing: sizes.gap * 1.25) {
            if let envNav {
                let count = app.island.playbooks.count
                IslandSection(id: "moss:playbooks", title: "Automations", count: countLabel(count), startsFolded: false) {
                    IslandRow(
                        title: "Playbooks & automations",
                        line: count == 0 ? "Configure triggered prep & draft workflows" : "\(count) playbook\(count == 1 ? "" : "s") configured",
                        tap: .page,
                        action: { envNav.pushDetail(.playbooks) },
                        lead: {
                            IslandTypeBadge(symbol: "wand.and.stars", tone: .moss, sparkle: true)
                        },
                        accessory: { EmptyView() }
                    )
                    .islandCard()
                }
            }
            instructionsSection
            rulesSection
            memorySection
        }
    }

    private var instructionsSection: some View {
        let rows = app.moss.rows
        return IslandSection(
            id: "moss:instructions",
            title: app.moss.title,
            count: countLabel(rows.count),
            startsFolded: false
        ) {
            if rows.isEmpty {
                emptyCard(app.moss.empty ?? "No standing instructions yet.")
            } else {
                IslandList(items: rows) { instruction in
                    IslandRow(
                        title: instruction.text,
                        line: [instruction.source, instruction.on ? nil : "Off"].compactMap { $0 }.joined(separator: " · "),
                        lines: 3,
                        tap: .page,
                        dim: !instruction.on,
                        action: { editingInstruction = instruction }
                    ) {
                        IslandTypeBadge(symbol: "text.alignleft", tone: instruction.on ? .moss : .neutral)
                    } accessory: {
                        IslandRowActionButton(symbol: "pencil", label: "Edit instruction", role: .secondary) {
                            editingInstruction = instruction
                        }
                        Toggle(
                            app.moss.on,
                            isOn: Binding(
                                get: { instruction.on },
                                set: { pane.send(.instruction(instruction.id, on: $0)) }
                            )
                        )
                        .labelsHidden()
                        .toggleStyle(.switch)
                        .controlSize(.small)
                    }
                }
            }
        }
        .sheet(item: $editingInstruction) { row in
            InstructionEditor(moss: app.moss, row: row) { text in
                pane.send(.rewriteInstruction(row.id, text: text))
            }
        }
    }

    private var rulesSection: some View {
        IslandSection(
            id: "moss:rules",
            title: "Attention rules",
            count: countLabel(moss.rules.count),
            startsFolded: moss.rules.isEmpty
        ) {
            if moss.rules.isEmpty {
                emptyCard("No attention rules.")
            } else {
                IslandList(items: moss.rules) { rule in
                    let line = [rule.effect, rule.scope, rule.match]
                        .compactMap { $0 }
                        .filter { !$0.isEmpty }
                        .joined(separator: " · ")
                    IslandRow(
                        title: rule.text,
                        line: line,
                        lines: 3,
                        tap: .none,
                        dim: !rule.enabled
                    ) {
                        IslandTypeBadge(symbol: ruleSymbol(rule.effect), tone: rule.enabled ? ruleTone(rule.effect) : .neutral)
                    } accessory: {
                        Toggle(
                            rule.text,
                            isOn: Binding(
                                get: { rule.enabled },
                                set: { _ in pane.perform(rule.toggle) }
                            )
                        )
                        .labelsHidden()
                        .toggleStyle(.switch)
                        .controlSize(.small)
                    }
                }
            }
        }
    }

    private var memorySection: some View {
        IslandSection(
            id: "moss:memory",
            title: "Memory",
            count: countLabel(moss.memories.count),
            startsFolded: moss.memories.isEmpty
        ) {
            if moss.memories.isEmpty {
                emptyCard("No memories yet.")
            } else {
                IslandList(items: moss.memories) { memory in
                    IslandRow(
                        title: memory.text,
                        line: [memory.source, memory.active ? nil : "Forgotten"].compactMap { $0 }.joined(separator: " · "),
                        lines: 3,
                        tap: .none,
                        dim: !memory.active
                    ) {
                        IslandTypeBadge(symbol: "brain", tone: memory.active ? .moss : .neutral)
                    } accessory: {
                        Toggle(
                            memory.text,
                            isOn: Binding(
                                get: { memory.active },
                                set: { _ in pane.perform(memory.toggle) }
                            )
                        )
                        .labelsHidden()
                        .toggleStyle(.switch)
                        .controlSize(.small)
                    }
                }
            }
        }
    }

    private func ruleSymbol(_ effect: String) -> String {
        switch effect.lowercased() {
        case "urgent": "flame.fill"
        case "raise": "arrow.up.circle.fill"
        case "hold": "pause.circle.fill"
        case "skip": "eye.slash"
        case "briefing": "newspaper"
        case "include": "plus.circle"
        default: "line.3.horizontal.decrease.circle"
        }
    }

    private func ruleTone(_ effect: String) -> IslandTypeBadge.Tone {
        switch effect.lowercased() {
        case "urgent": .urgent
        case "raise": .caution
        case "hold", "skip": .neutral
        default: .moss
        }
    }

    private func countLabel(_ count: Int) -> String? { count > 0 ? "\(count)" : nil }

    private func emptyCard(_ text: String) -> some View {
        Text(text)
            .font(sizes.text.body)
            .foregroundStyle(.inkSecond)
            .padding(12)
            .islandCard()
    }
}
