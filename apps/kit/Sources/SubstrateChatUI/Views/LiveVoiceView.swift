#if canImport(SwiftUI)
import SubstrateChatCore
import SubstrateSpeech
import SwiftUI

struct LiveVoiceView: View {
    let server: URL
    let token: String
    let agent: String
    let agentName: String
    let initialThreadId: String?

    @Environment(\.dismiss) private var dismiss
    @State private var session = LiveVoiceSession()
    @State private var draft = ""

    var body: some View {
        VStack(spacing: ChatSpace.turns) {
            header
            Spacer(minLength: ChatSpace.items)
            orb
            statusOverlays
            transcriptBox
            controls
        }
        .padding(ChatSpace.inset)
        #if os(macOS)
        .frame(minWidth: ChatSize.voiceSheet.width, minHeight: ChatSize.voiceSheet.height)
        #endif
        .task {
            await session.start(
                server: server,
                token: token,
                agent: agent,
                threadId: initialThreadId
            )
        }
        .onDisappear {
            session.stop()
        }
    }

    private var header: some View {
        HStack {
            VStack(alignment: .leading, spacing: ChatSpace.pair) {
                Text(agentName)
                    .font(ChatType.heading)
                if !session.threadId.isEmpty {
                    Text(session.resumed ? "Daily chat thread · \(session.threadId)" : "Thread · \(session.threadId)")
                        .font(ChatType.caption)
                        .ink(.quiet, on: .page)
                        .lineLimit(1)
                }
            }
            Spacer()
            Button("Done") {
                session.stop()
                dismiss()
            }
            .buttonStyle(.bordered)
        }
    }

    private var orb: some View {
        TimelineView(.animation) { context in
            let motion = ChatMotion.voiceOrbTransform(
                time: context.date.timeIntervalSinceReferenceDate,
                level: session.audioLevel,
                muted: session.isMuted,
                spinning: session.phase == .thinking || session.phase == .working
            )

            VStack(spacing: ChatSpace.parts) {
                Button {
                    if session.phase == .speaking {
                        session.bargeIn()
                    }
                } label: {
                    ZStack {
                        Circle()
                            .fill(ChatColours.voiceOrbHaloGradient(for: session.phase))
                            .frame(width: ChatSize.voiceOrb.halo, height: ChatSize.voiceOrb.halo)
                            .blur(radius: ChatSize.voiceOrb.blur)
                            .scaleEffect(motion.halo)

                        Circle()
                            .fill(ChatColours.voiceOrbGradient(for: session.phase))
                            .frame(width: ChatSize.voiceOrb.sphere, height: ChatSize.voiceOrb.sphere)
                            .rotationEffect(.degrees(motion.rotation))
                            .scaleEffect(motion.breathe)
                            .shadow(
                                color: ChatColours.voiceOrbShadowColor(for: session.phase),
                                radius: ChatSize.voiceOrb.shadow
                            )

                        Circle()
                            .fill(ChatColours.voiceOrbCoreStyle)
                            .frame(width: ChatSize.voiceOrb.core, height: ChatSize.voiceOrb.core)
                            .scaleEffect(motion.breathe)
                    }
                }
                .buttonStyle(.plain)
                .accessibilityLabel(session.phase == .speaking ? "Interrupt speaker" : session.phase.label)

                Text(session.isMuted && session.phase == .listening ? "Muted" : session.phase.label)
                    .font(ChatType.detail)
                    .ink(.quiet, on: .page)
            }
        }
    }

    @ViewBuilder private var statusOverlays: some View {
        if let err = session.errorMessage {
            Text(err)
                .font(ChatType.caption)
                .ink(.tone(.critical), on: .card)
                .padding(.horizontal, ChatSpace.inset)
                .padding(.vertical, ChatSpace.items)
                .background(ChatColours.cardStyle(.critical), in: RoundedRectangle(cornerRadius: ChatRadius.card))
        }

        if let summary = session.mossSummary {
            HStack(spacing: ChatSpace.words) {
                Image(systemName: "sparkles")
                Text("Moss is working: \(summary)")
            }
            .font(ChatType.noteStrong)
            .ink(.tone(.caution), on: .badge)
            .padding(.horizontal, ChatSpace.inset)
            .padding(.vertical, ChatSpace.lines)
            .background(ChatColours.badgeStyle(.caution), in: Capsule())
        }

        ForEach(session.pendingApprovals) { appr in
            VStack(alignment: .leading, spacing: ChatSpace.items) {
                Text(appr.summary)
                    .font(ChatType.heading)
                HStack {
                    Button {
                        session.decideApproval(appr, approve: true)
                    } label: {
                        Label("Approve", systemImage: "checkmark")
                    }
                    .buttonStyle(.borderedProminent)
                    .tint(ChatColours.voiceApproveFill)

                    Button {
                        session.decideApproval(appr, approve: false)
                    } label: {
                        Label("Deny", systemImage: "xmark")
                    }
                    .buttonStyle(.bordered)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(ChatSpace.inset)
            .background(ChatColours.cardStyle(.caution), in: RoundedRectangle(cornerRadius: ChatRadius.card))
        }
    }

    private var transcriptBox: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: ChatSpace.items) {
                    if session.transcript.isEmpty {
                        Text("Speak naturally — live captions appear here.")
                            .font(ChatType.caption)
                            .ink(.quiet, on: .box)
                            .frame(maxWidth: .infinity, alignment: .center)
                            .padding(.vertical, ChatSpace.turns)
                    } else {
                        ForEach(session.transcript) { entry in
                            transcriptRow(entry)
                                .id(entry.id)
                        }
                    }
                }
                .padding(ChatSpace.inset)
            }
            .frame(maxHeight: ChatSize.voiceTranscriptMax)
            .background(ChatColours.boxStyle, in: RoundedRectangle(cornerRadius: ChatRadius.card))
            .onChange(of: session.transcript.count) { _, _ in
                if let last = session.transcript.last {
                    ChatMotion.animate(.place) { proxy.scrollTo(last.id, anchor: .bottom) }
                }
            }
        }
    }

    @ViewBuilder private func transcriptRow(_ entry: LiveVoiceTranscriptEntry) -> some View {
        HStack {
            if entry.role == .user { Spacer(minLength: ChatSize.bubbleGutter) }
            transcriptText(entry)
                .padding(.horizontal, ChatSpace.inset)
                .padding(.vertical, ChatSpace.items)
                .background(
                    entry.role == .user ? ChatColours.bubbleStyle : ChatColours.cardStyle(nil),
                    in: RoundedRectangle(cornerRadius: entry.role == .user ? ChatRadius.bubble : ChatRadius.card)
                )
            if entry.role != .user { Spacer(minLength: ChatSize.bubbleGutter) }
        }
    }

    @ViewBuilder private func transcriptText(_ entry: LiveVoiceTranscriptEntry) -> some View {
        let message = entry.text + (entry.interrupted ? " (interrupted)" : "")
        if entry.role == .system {
            Text(message)
                .font(ChatType.caption)
                .ink(.quiet, on: .box)
        } else {
            Text(message)
                .font(ChatType.body)
        }
    }

    private var controls: some View {
        VStack(spacing: ChatSpace.parts) {
            HStack(spacing: ChatSpace.words) {
                TextField("Type a silent note…", text: $draft)
                    .textFieldStyle(.roundedBorder)
                    .onSubmit { sendDraft() }
                Button {
                    sendDraft()
                } label: {
                    Image(systemName: "arrow.up.circle.fill")
                        .font(ChatType.title)
                }
                .buttonStyle(.plain)
                .disabled(draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }

            HStack(spacing: ChatSpace.apart) {
                Button {
                    session.toggleMute()
                } label: {
                    Image(systemName: session.isMuted ? "mic.slash.fill" : "mic.fill")
                        .font(ChatType.heading)
                        .frame(width: ChatSize.voiceControl.button, height: ChatSize.voiceControl.button)
                }
                .buttonStyle(.bordered)
                .clipShape(Circle())
                .tint(session.isMuted ? ChatColours.destructiveFill.color : ChatColours.accentFill.color)
                .accessibilityLabel(session.isMuted ? "Unmute" : "Mute")

                if session.phase == .speaking {
                    Button {
                        session.bargeIn()
                    } label: {
                        Text("Interrupt")
                            .padding(.horizontal, ChatSpace.words)
                    }
                    .buttonStyle(.bordered)
                    .clipShape(Capsule())
                }

                Button {
                    session.stop()
                    dismiss()
                } label: {
                    Image(systemName: "phone.down.fill")
                        .font(ChatType.heading)
                        .ink(.onFill, on: .fill)
                        .frame(width: ChatSize.voiceControl.endWidth, height: ChatSize.voiceControl.button)
                }
                .buttonStyle(.borderedProminent)
                .tint(ChatColours.destructiveFill.color)
                .clipShape(Capsule())
                .accessibilityLabel("End Voice Session")
            }
        }
    }

    private func sendDraft() {
        let trimmed = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        session.sendText(trimmed)
        draft = ""
    }
}
#endif
