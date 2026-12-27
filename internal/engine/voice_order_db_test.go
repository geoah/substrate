package engine

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/llm/live"
	"github.com/geoah/substrate/internal/substrate"
)

// A person talks over a reply, types during it and is transcribed late. The
// thread is read as a conversation, so a row must never stand before the one
// it followed, and no half sentence may stand for a whole one.
func TestVoiceTurnsAreSavedInTheOrderTheyWereSpoken(t *testing.T) {
	const soniox, gemini = substrate.VoiceWireSonioxOmnio, substrate.VoiceWireGeminiLive
	type step any
	type typed string
	type closes struct{}
	hears := func(text string) step {
		return live.Event{Kind: live.EventInputTranscript, Text: text, Replace: true}
	}
	heard := func(text string) step {
		return live.Event{Kind: live.EventInputTranscript, Text: text, Replace: true, Final: true}
	}
	delta := func(text string) step { return live.Event{Kind: live.EventInputTranscript, Text: text} }
	says := func(text string) step { return live.Event{Kind: live.EventOutputTranscript, Text: text} }
	sound := live.Event{Kind: live.EventAudioOut, PCM: make([]byte, 48000), SampleRate: 24000}
	cut := live.Event{Kind: live.EventInterrupted, PlayedMs: 1000, HasPlayedMs: true}
	ends := live.Event{Kind: live.EventTurnComplete}
	tool := live.Event{Kind: live.EventToolCall, Calls: []live.ToolCall{{ID: "c", Name: "no_such_tool"}}}

	for _, tc := range []struct {
		name, wire string
		steps      []step
		want       []string
	}{
		{
			"an interruption follows the reply it cuts, whole", soniox,
			[]step{
				heard("Lunch?"), says("At one."), sound, hears("Uh,"), cut, ends,
				hears("Uh, make it"), heard("Uh, make it two."), says("Two it is."), sound, ends,
			},
			[]string{"user: Lunch?", "assistant: At one.", "user: Uh, make it two.", "assistant: Two it is."},
		},
		{
			"words finished during a reply follow it", soniox,
			[]step{heard("Lunch?"), says("At one."), sound, heard("And dinner?"), ends, says("At eight."), sound, ends},
			[]string{"user: Lunch?", "assistant: At one.", "user: And dinner?", "assistant: At eight."},
		},
		{
			"words begun as a reply ends stay whole", soniox,
			[]step{heard("Lunch?"), says("At one."), sound, hears("And"), ends, heard("And dinner?"), says("At eight."), sound, ends},
			[]string{"user: Lunch?", "assistant: At one.", "user: And dinner?", "assistant: At eight."},
		},
		{
			"a typed message follows the reply it cuts", soniox,
			[]step{heard("Lunch?"), says("At one."), sound, typed("At two"), cut, ends, says("Two it is."), sound, ends},
			[]string{"user: Lunch?", "assistant: At one.", "user: At two", "assistant: Two it is."},
		},
		{
			"words over an announcement nobody asked for follow it", soniox,
			[]step{says("The build is done."), sound, heard("Thanks."), ends},
			[]string{"assistant: The build is done.", "user: Thanks."},
		},
		{
			"a question transcribed after its answer began still comes first", gemini,
			[]step{says("At one."), sound, delta("Lunch"), delta("?"), ends},
			[]string{"user: Lunch?", "assistant: At one."},
		},
		{
			"an interruption without a final transcript stays whole", gemini,
			[]step{
				delta("Lunch?"), tool, says("At one."), sound, delta("No, "), cut, ends,
				delta("two."), says("Two it is."), sound, ends,
			},
			[]string{"user: Lunch?", "assistant: At one.", "user: No, two.", "assistant: Two it is."},
		},
		{
			"work asked for over a reply starts from the whole question", gemini,
			[]step{delta("Lunch?"), tool, says("At one."), sound, delta("And dinner?"), tool, says(" At eight."), sound, ends},
			[]string{"user: Lunch?", "user: And dinner?", "assistant: At one. At eight."},
		},
		{
			"a call that ends during a reply loses nothing", soniox,
			[]step{heard("Lunch?"), says("At one."), sound, heard("And dinner?"), hears("Or"), closes{}},
			[]string{"user: Lunch?", "assistant: At one.", "user: And dinner?", "user: Or"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var up *fakeLiveSession
			ds := openInternalDataset(t, WithLLMProviderSeed(true), WithRecordSeed(true), WithTestLiveDialer(func(_ context.Context, cfg live.Config) (live.Session, error) {
				up = newFakeLiveSession(cfg)
				return up, nil
			}))
			ctx := context.Background()
			mustPatchInternal(t, ds, typeProvider, "gemini", map[string]any{"apiKey": "test-gemini"})
			sess, err := ds.OpenVoiceSession(ctx, substrate.ActorPerson, mossID, substrate.VoiceSessionRequest{})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = sess.Close() }()
			sess.(*voiceSession).vcfg.wire = tc.wire

			for _, s := range tc.steps {
				switch s := s.(type) {
				case live.Event:
					up.push(s)
				case typed:
					// It has to arrive while the session is in the state above.
					settleVoice(t, up, sess)
					if err := sess.SendControl(map[string]any{"type": "text", "text": string(s)}); err != nil {
						t.Fatal(err)
					}
				case closes:
					settleVoice(t, up, sess)
					_ = sess.Close()
				}
			}
			want := len(tc.want)
			var got []string
			for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(20 * time.Millisecond) {
				rows, err := ds.threadRows(ctx, sess.Ready().ThreadID)
				if err != nil {
					t.Fatal(err)
				}
				got = got[:0]
				for _, r := range rows {
					if role, _ := r.props["role"].(string); (role == "user" || role == "assistant") && r.content() != "" {
						got = append(got, role+": "+r.content())
					}
				}
				if len(got) >= want || time.Now().After(deadline) {
					break
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("saved\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(tc.want, "\n  "))
			}
		})
	}
}

// settleVoice waits until the session has handled everything pushed so far.
func settleVoice(t *testing.T, up *fakeLiveSession, sess substrate.VoiceSession) {
	t.Helper()
	const mark = "settled"
	up.push(live.Event{Kind: live.EventError, Err: errVoiceSettled})
	readClientEventsUntil(t, sess.Events(), 3*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "error" && ev["message"] == mark
	})
}

type voiceSettled struct{}

func (voiceSettled) Error() string { return "settled" }

var errVoiceSettled = voiceSettled{}

// Words that wait for the reply stay on the page while more are heard.
func TestVoiceCaptionKeepsTheTurnsThatWait(t *testing.T) {
	vs := &voiceSession{held: []voiceTurn{{text: "And dinner?", modality: "voice"}, {text: "typed", modality: "text"}}}
	if got := vs.captionLocked(); got != "And dinner?" {
		t.Fatalf("with nothing more heard: %q", got)
	}
	vs.userTranscript.WriteString("Or")
	if got := vs.captionLocked(); got != "And dinner? Or" {
		t.Fatalf("with more heard: %q", got)
	}
}
