import Foundation

#if canImport(AVFoundation)
@preconcurrency import AVFoundation

/// The microphone's buffers made into what a consumer reads, on the tap's
/// own thread: converted once per consumer, each with its own converter,
/// which is not safe to share across formats.
final class AudioFan: @unchecked Sendable {
    struct Output {
        let converter: AVAudioConverter?
        let format: AVAudioFormat
        let take: (AVAudioPCMBuffer) -> Void
    }

    private var outputs: [Output] = []
    private let level: @Sendable (Float) -> Void

    init(level: @escaping @Sendable (Float) -> Void) {
        self.level = level
    }

    /// Adds a consumer of `format`; nil when the microphone's audio cannot
    /// be made into it.
    func add(from natural: AVAudioFormat, to format: AVAudioFormat, take: @escaping (AVAudioPCMBuffer) -> Void) throws {
        if natural == format {
            outputs.append(Output(converter: nil, format: format, take: take))
            return
        }
        // A pair the converter cannot bridge would feed audio in a format
        // nobody asked for.
        guard let converter = AVAudioConverter(from: natural, to: format) else {
            throw SpeechProblem("This microphone's audio can't be turned into what the speech model reads.")
        }
        outputs.append(Output(converter: converter, format: format, take: take))
    }

    /// The block the engine calls with each buffer, on a thread of its own.
    /// Made here, in no actor: a block written in main-actor code is taken
    /// for main-actor code, and the run time stops the app when it runs
    /// anywhere else.
    nonisolated func tap() -> AVAudioNodeTapBlock {
        { [self] buffer, _ in
            let heard = Self.level(buffer)
            for output in outputs {
                if let converted = Self.convert(buffer, with: output.converter, to: output.format) { output.take(converted) }
            }
            level(heard)
        }
    }

    nonisolated static func level(_ buffer: AVAudioPCMBuffer) -> Float {
        guard let data = buffer.floatChannelData?[0], buffer.frameLength > 0 else { return 0 }
        var sum: Float = 0
        let n = Int(buffer.frameLength)
        for i in 0 ..< n { sum += data[i] * data[i] }
        let rms = (sum / Float(n)).squareRoot()
        // About -50 dB is silence and -10 dB loud speech.
        let db = 20 * log10(max(rms, 0.000_01))
        return max(0, min(1, (db + 50) / 40))
    }

    nonisolated static func convert(_ buffer: AVAudioPCMBuffer, with converter: AVAudioConverter?, to format: AVAudioFormat) -> AVAudioPCMBuffer? {
        guard let converter else { return buffer }
        let ratio = format.sampleRate / buffer.format.sampleRate
        let capacity = AVAudioFrameCount((Double(buffer.frameLength) * ratio).rounded(.up)) + 16
        guard let out = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: capacity) else { return nil }
        nonisolated(unsafe) var consumed = false
        var error: NSError?
        converter.convert(to: out, error: &error) { _, status in
            if consumed {
                status.pointee = .noDataNow
                return nil
            }
            consumed = true
            status.pointee = .haveData
            return buffer
        }
        return error == nil && out.frameLength > 0 ? out : nil
    }

    /// 16-bit PCM, mono, at `rate`: what every vendor reads and a WAV holds.
    static func pcm16(_ rate: Double) -> AVAudioFormat {
        AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: rate, channels: 1, interleaved: true)!
    }

    static func bytes(_ buffer: AVAudioPCMBuffer) -> Data {
        guard let samples = buffer.int16ChannelData?[0] else { return Data() }
        return Data(bytes: samples, count: Int(buffer.frameLength) * 2)
    }
}

/// What the microphone heard, kept as 16-bit PCM for a recording.
final class PCMRecording: @unchecked Sendable {
    private let lock = NSLock()
    private var data = Data()
    let rate: Double

    init(rate: Double) {
        self.rate = rate
    }

    func append(_ bytes: Data) {
        lock.lock()
        data.append(bytes)
        lock.unlock()
    }

    var wav: Data {
        lock.lock()
        defer { lock.unlock() }
        return WAV.encode(pcm16: data, rate: Int(rate))
    }
}
#endif

/// A RIFF WAVE file of 16-bit PCM, mono: what a recording is sent as.
public enum WAV {
    public static func encode(pcm16 samples: Data, rate: Int) -> Data {
        var out = Data()
        func word(_ v: UInt32) { withUnsafeBytes(of: v.littleEndian) { out.append(contentsOf: $0) } }
        func half(_ v: UInt16) { withUnsafeBytes(of: v.littleEndian) { out.append(contentsOf: $0) } }
        out.append(Data("RIFF".utf8))
        word(UInt32(36 + samples.count))
        out.append(Data("WAVEfmt ".utf8))
        word(16)
        half(1)
        half(1)
        word(UInt32(rate))
        word(UInt32(rate * 2))
        half(2)
        half(16)
        out.append(Data("data".utf8))
        word(UInt32(samples.count))
        out.append(samples)
        return out
    }

    /// The length of a WAV `encode` wrote, in seconds.
    public static func seconds(_ wav: Data, rate: Int) -> Double {
        Double(max(0, wav.count - 44)) / Double(rate * 2)
    }
}
