import Foundation
import SubstrateTesting
import Testing

@testable import SubstrateSpeech

/// Each vendor's live protocol read without a socket: the messages it
/// sends, as each vendor's documentation shows them, into guesses and
/// final words.
struct VendorWireTests {
    private func events(_ parser: WireParser, _ messages: [String]) -> [SpeechEvent] {
        messages.flatMap { parser.events(Data($0.utf8)) }
    }

    @Test func openAIDeltasGrowOneGuessAndTheTurnLandsWhole() {
        let got = events(
            LiveWire.openAIParser(),
            [
                #"{"type":"session.created"}"#,
                #"{"type":"conversation.item.input_audio_transcription.delta","item_id":"a","delta":"Buy"}"#,
                #"{"type":"conversation.item.input_audio_transcription.delta","item_id":"a","delta":" milk"}"#,
                #"{"type":"conversation.item.input_audio_transcription.delta","item_id":"b","delta":" Then"}"#,
                #"{"type":"conversation.item.input_audio_transcription.completed","item_id":"a","transcript":" Buy milk. "}"#,
                #"{"type":"conversation.item.input_audio_transcription.completed","item_id":"b","transcript":"Then bread."}"#,
            ])
        #expect(
            got == [
                .guess("Buy"), .guess("Buy milk"), .guess("Buy milk Then"), .final("Buy milk."), .guess("Then"), .final("Then bread."),
                .guess(""),
            ])
    }

    @Test func openAIAnEmptyCommitAtTheEndIsNoFailure() {
        let got = events(
            LiveWire.openAIParser(),
            [
                #"{"type":"error","error":{"code":"input_audio_buffer_commit_empty","message":"buffer too small"}}"#,
                #"{"type":"error","error":{"code":"invalid_api_key","message":"Incorrect API key"}}"#,
            ])
        #expect(got == [.failed("Incorrect API key")])
    }

    @Test func elevenLabsPartialsAreGuessesAndCommitsAreFinal() {
        let got = events(
            LiveWire.elevenLabsParser(),
            [
                #"{"message_type":"session_started","session_id":"abc","config":{}}"#,
                #"{"message_type":"partial_transcript","text":"hello wor"}"#,
                #"{"message_type":"committed_transcript","text":"Hello world."}"#,
                #"{"message_type":"auth_error","error":"Invalid token"}"#,
            ])
        #expect(got == [.guess("hello wor"), .final("Hello world."), .failed("Invalid token")])
    }

    @Test func sonioxFinalTokensLandAndTheRestIsTheGuess() {
        let got = events(
            LiveWire.sonioxParser(),
            [
                #"{"tokens":[{"text":"Hel","is_final":true},{"text":"lo","is_final":true},{"text":" wor","is_final":false}]}"#,
                #"{"tokens":[{"text":" world","is_final":true},{"text":"<end>","is_final":true}]}"#,
                #"{"tokens":[],"finished":true}"#,
            ])
        #expect(got == [.final("Hello"), .guess("wor"), .final("world"), .guess(""), .finished])
    }

    @Test func sonioxAnErrorEndsTheSession() {
        let got = events(LiveWire.sonioxParser(), [#"{"error_code":401,"error_message":"Invalid API key."}"#])
        #expect(got == [.failed("Invalid API key.")])
    }

    @Test func anOwnKeyGoesToItsVendorAloneAndAMintedTokenOpensTheServersAddress() throws {
        let own = try LiveWire.make(.ownKey("sk-own"), vendor: .openai, language: "el")
        #expect(own.request.url?.host() == "api.openai.com")
        #expect(own.request.value(forHTTPHeaderField: "Authorization") == "Bearer sk-own")
        #expect(own.sampleRate == 24000)
        guard case .text(let opening) = own.opening.first else {
            Issue.record("no session.update")
            return
        }
        #expect(opening.contains(#""language":"el""#))

        let session = HostedSpeech.Session(
            provider: "elevenlabs", model: "scribe_v2_realtime",
            url: "wss://api.elevenlabs.io/v1/speech-to-text/realtime?model_id=scribe_v2_realtime&token=sutkn_1", token: "sutkn_1")
        let minted = try LiveWire.make(.minted(session), vendor: .elevenlabs, language: nil)
        #expect(minted.request.url?.absoluteString == session.url)
        #expect(minted.request.value(forHTTPHeaderField: "xi-api-key") == nil)

        let soniox = try LiveWire.make(
            .minted(.init(provider: "soniox", model: "stt-rt-v5", url: "wss://stt-rt.soniox.com/transcribe-websocket", token: "temp")),
            vendor: .soniox, language: "en")
        guard case .text(let configuration) = soniox.opening.first else {
            Issue.record("no configuration")
            return
        }
        #expect(!configuration.contains("temp"))
        #expect(soniox.request.value(forHTTPHeaderField: "Authorization") == "Bearer temp")
        #expect(configuration.contains(#""language_hints":["en"]"#))
        #expect(soniox.closing == [.text("")])
    }

    @Test func aSessionAddressThatIsNotASecureSocketIsRefused() {
        let session = HostedSpeech.Session(provider: "soniox", model: "m", url: "http://example.com/socket", token: "t")
        #expect(throws: SpeechProblem.self) { try LiveWire.make(.minted(session), vendor: .soniox, language: nil) }
    }

    @Test func aMintedOpenAISessionIsRefusedForItsLackOfABound() {
        let session = HostedSpeech.Session(
            provider: "openai", model: "gpt-4o-transcribe", url: "wss://api.openai.com/v1/realtime?intent=transcription", token: "ek_1")
        #expect(throws: SpeechProblem.self) { try LiveWire.make(.minted(session), vendor: .openai, language: nil) }
    }

    @Test func aWAVHoldsItsSamplesAndSaysItsLength() {
        let wav = WAV.encode(pcm16: Data(count: 32000), rate: 16000)
        #expect(wav.count == 44 + 32000)
        #expect(String(decoding: wav.prefix(4), as: UTF8.self) == "RIFF")
        #expect(WAV.seconds(wav, rate: 16000) == 1)
    }

    @Test func keysAreKeptPerVendorAndAnEmptyOneIsRemoved() throws {
        let keys = SpeechKeys(storage: MemoryStorage())
        try keys.set("  sk-1 \n", for: .openai)
        #expect(keys.key(.openai) == "sk-1")
        #expect(keys.key(.soniox) == nil)
        try keys.set("", for: .openai)
        #expect(keys.key(.openai) == nil)
    }

    @Test func settingsRoundTripTheirDefaults() {
        let store = SpeechSettingsStore(suite: "speech-tests-\(UUID().uuidString)")
        #expect(store.load() == SpeechSettings())
        store.save(SpeechSettings(source: .substrate, vendor: .soniox))
        #expect(store.load() == SpeechSettings(source: .substrate, vendor: .soniox))
    }

    @Test func aRefusalSaysWhatToDo() {
        #expect(OwnKeyTranscription.refusal(.soniox, status: 401, body: Data()).text.hasPrefix("Soniox did not accept the API key"))
        #expect(OwnKeyTranscription.refusal(.openai, status: 302, body: Data()).text.contains("never sent on"))
    }
}
