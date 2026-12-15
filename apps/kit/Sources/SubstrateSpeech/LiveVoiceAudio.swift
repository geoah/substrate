import Foundation

#if canImport(AVFoundation)
@preconcurrency import AVFoundation

public final class LiveVoiceAudioEngine: @unchecked Sendable {
    private let lock = NSLock()
    private let engine = AVAudioEngine()
    private let playerNode = AVAudioPlayerNode()
    private let playbackFormat = AVAudioFormat(
        commonFormat: .pcmFormatFloat32,
        sampleRate: 24000,
        channels: 1,
        interleaved: false
    )!

    private var onCapturePCM: (@Sendable (Data) -> Void)?
    private var onLevels: (@Sendable (Float, Bool) -> Void)?
    private var muted = false
    private var running = false
    private var currentEpoch: UInt32 = 1
    private var onPlaybackDrained: (@Sendable (UInt32) -> Void)?
    private var pendingBuffers = 0
    private var playbackStart: Int64?

    public var hasPendingAudio: Bool {
        lock.lock()
        defer { lock.unlock() }
        return pendingBuffers > 0
    }

    public init() {}

    public func start(
        onCapturePCM: @escaping @Sendable (Data) -> Void,
        onLevels: @escaping @Sendable (Float, Bool) -> Void,
        onPlaybackDrained: @escaping @Sendable (UInt32) -> Void = { _ in }
    ) throws {
        lock.lock()
        if running {
            lock.unlock()
            return
        }
        self.onCapturePCM = onCapturePCM
        self.onLevels = onLevels
        self.onPlaybackDrained = onPlaybackDrained
        self.pendingBuffers = 0
        lock.unlock()

        #if os(iOS)
        let session = AVAudioSession.sharedInstance()
        try session.setCategory(.playAndRecord, mode: .voiceChat, options: [.defaultToSpeaker, .allowBluetoothHFP])
        try session.setActive(true)
        #endif

        engine.attach(playerNode)
        engine.connect(playerNode, to: engine.mainMixerNode, format: playbackFormat)

        let inputNode = engine.inputNode
        // Suppress speaker echo before measuring speech over playback.
        try? inputNode.setVoiceProcessingEnabled(true)

        let naturalFormat = inputNode.outputFormat(forBus: 0)
        let targetFormat = AudioFan.pcm16(16000)
        let fan = AudioFan { [weak self] level in
            guard let self else { return }
            self.notifyCaptureLevel(level)
        }
        try fan.add(from: naturalFormat, to: targetFormat) { [weak self] buffer in
            guard let self else { return }
            let pcm = AudioFan.bytes(buffer)
            self.forwardCapturedPCM(pcm)
        }

        inputNode.removeTap(onBus: 0)
        inputNode.installTap(onBus: 0, bufferSize: 1024, format: naturalFormat, block: fan.tap())

        engine.prepare()
        try engine.start()
        playerNode.play()

        lock.lock()
        running = true
        lock.unlock()
    }

    public func setMuted(_ muted: Bool) {
        lock.lock()
        self.muted = muted
        lock.unlock()
    }

    public func enqueuePCM16(_ pcm16Data: Data, epoch: UInt32) {
        guard pcm16Data.count >= 2 else { return }
        lock.lock()
        let active = running
        let allow = epoch >= currentEpoch
        if epoch > currentEpoch {
            currentEpoch = epoch
        }
        lock.unlock()
        guard active, allow else { return }

        let sampleCount = pcm16Data.count / 2
        guard
            let buffer = AVAudioPCMBuffer(
                pcmFormat: playbackFormat,
                frameCapacity: AVAudioFrameCount(sampleCount)
            )
        else {
            return
        }
        buffer.frameLength = AVAudioFrameCount(sampleCount)
        guard let dst = buffer.floatChannelData?[0] else { return }

        pcm16Data.withUnsafeBytes { raw in
            let src = raw.bindMemory(to: Int16.self)
            var energy: Float = 0
            for i in 0 ..< sampleCount {
                let sample = Float(Int16(littleEndian: src[i])) / 32768.0
                dst[i] = sample
                energy += sample * sample
            }
            let rms = (energy / Float(max(1, sampleCount))).squareRoot()
            let level = min(1.0, rms * 3.5)
            let now = playerSampleTime()
            lock.lock()
            let cb = onLevels
            if pendingBuffers == 0 { playbackStart = now }
            pendingBuffers += 1
            lock.unlock()
            cb?(level, true)
        }

        playerNode.scheduleBuffer(buffer, completionCallbackType: .dataPlayedBack) { [weak self] _ in
            guard let self else { return }
            self.lock.lock()
            let current = self.currentEpoch == epoch
            if current { self.pendingBuffers = max(0, self.pendingBuffers - 1) }
            let drained = current && self.pendingBuffers == 0 ? self.onPlaybackDrained : nil
            self.lock.unlock()
            drained?(epoch)
        }
    }

    public func flushPlayback(nextEpoch: UInt32) -> Int {
        let played = playedMs()
        lock.lock()
        if nextEpoch > currentEpoch {
            currentEpoch = nextEpoch
        }
        pendingBuffers = 0
        playbackStart = nil
        lock.unlock()

        playerNode.stop()
        if engine.isRunning {
            playerNode.play()
        }
        return played
    }

    private func playerSampleTime() -> Int64? {
        guard let time = playerNode.lastRenderTime else { return nil }
        return playerNode.playerTime(forNodeTime: time)?.sampleTime
    }

    public func playedMs() -> Int {
        lock.lock()
        let start = playbackStart
        lock.unlock()
        guard let start, let now = playerSampleTime() else { return 0 }
        return Int(max(0, now - start) * 1000 / 24000)
    }

    public func stop() {
        lock.lock()
        let wasRunning = running
        running = false
        onCapturePCM = nil
        onLevels = nil
        onPlaybackDrained = nil
        pendingBuffers = 0
        playbackStart = nil
        lock.unlock()

        guard wasRunning else { return }
        engine.inputNode.removeTap(onBus: 0)
        playerNode.stop()
        engine.stop()
        #if os(iOS)
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
        #endif
    }

    private nonisolated func forwardCapturedPCM(_ data: Data) {
        lock.lock()
        let isMuted = muted
        let cb = onCapturePCM
        lock.unlock()
        if !isMuted, !data.isEmpty {
            cb?(data)
        }
    }

    private nonisolated func notifyCaptureLevel(_ level: Float) {
        lock.lock()
        let isMuted = muted
        let cb = onLevels
        lock.unlock()
        cb?(isMuted ? 0 : level, false)
    }
}
#endif
