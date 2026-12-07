package providertest

// The Hubris Voice provider: receives meeting transcripts (`meeting.ready`),
// dictations (`dictation.completed`), test pings (`webhook.test`), and optional
// audio tracks (`audio`, `audio_me`, `audio_them`) POSTed to `hubrisvoice-webhook`
// and writes `providers.substrate.reamde.dev/hubrisvoice/transcript` and
// `providers.substrate.reamde.dev/hubrisvoice/dictation` records.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/api"
	"github.com/geoah/substrate/internal/substrate"
)

const (
	hvDir          = providersDir + "/hubrisvoice"
	hvPkg          = providersAuthority + "/hubrisvoice"
	hvTranscript   = hvPkg + "/transcript"
	hvDictation    = hvPkg + "/dictation"
	hvIngest       = hvPkg + "/hubrisvoiceingest"
	hvSecretRecord = hvPkg + "/signingSecret"
	hvTrigger      = "hubrisvoice-webhook"
)

func newHubrisVoice(t *testing.T) (substrate.Service, substrate.Dataset) {
	t.Helper()
	requirePython(t)
	t.Parallel()
	svc, ds := newCoreDataset(t)
	installShipped(t, ds, hvPkg)
	return svc, ds
}

func hvWebhookTrigger(t *testing.T) map[string]any {
	t.Helper()
	for _, doc := range loadDocs(t, hvDir+"/triggers.yaml") {
		if meta, _ := doc["metadata"].(map[string]any); meta["id"] == hvTrigger {
			return doc
		}
	}
	t.Fatalf("missing trigger %s in %s/triggers.yaml", hvTrigger, hvDir)
	return nil
}

func hvDoor(t *testing.T, svc substrate.Service, ds substrate.Dataset, key string) (*httptest.Server, string) {
	t.Helper()
	doc := hvWebhookTrigger(t)
	props := doc["data"].(map[string]any)["properties"].(map[string]any)
	props["enabled"] = true
	props["source"].(map[string]any)["webhook"].(map[string]any)["key"] = key
	putDataDoc(t, ds, doc)
	srv := httptest.NewServer(api.New(api.Config{Service: svc}))
	t.Cleanup(srv.Close)
	return srv, srv.URL + "/webhooks/" + ds.Repository().Authority + "/" + hvTrigger
}

func signHubrisPayload(secret, timestamp string, payloadBytes []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(payloadBytes)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hvBlobDigest(v any) string {
	m, _ := v.(map[string]any)
	d, _ := m["digest"].(string)
	return d
}

func postHVJSON(t *testing.T, url, bearer, event string, payloadBytes []byte, extraHeaders map[string]string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payloadBytes))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	req.Header.Set("X-Hubris-Webhook-Version", "1")
	if event != "" {
		req.Header.Set("X-Hubris-Event", event)
	}
	req.Header.Set("X-Hubris-Delivery", "550e8400-e29b-41d4-a716-446655440000")
	req.Header.Set("X-Hubris-Timestamp", strconv.FormatInt(time.Now().Unix(), 10))
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	res, err := ahClient.Do(req)
	if err != nil {
		t.Fatalf("post json: %v", err)
	}
	defer func() { _ = res.Body.Close() }()
	var accepted substrate.WebhookAccepted
	_ = json.NewDecoder(res.Body).Decode(&accepted)
	return res.StatusCode, accepted.Fire
}

type hvPartFile struct {
	Part        string
	Filename    string
	ContentType string
	Data        []byte
}

func postHVMultipart(t *testing.T, url, bearer, event string, payloadBytes []byte, files []hvPartFile, extraHeaders map[string]string) (int, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	// Write payload as a plain form field (no filename, text/* or omitted Content-Type)
	// so Substrate stages it in `part.value` while file parts go to the blob store.
	if err := mw.WriteField("payload", string(payloadBytes)); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		hdr := make(textproto.MIMEHeader)
		hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, f.Part, f.Filename))
		hdr.Set("Content-Type", f.ContentType)
		part, err := mw.CreatePart(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(f.Data); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	req, err := http.NewRequest(http.MethodPost, url, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	req.Header.Set("X-Hubris-Webhook-Version", "1")
	if event != "" {
		req.Header.Set("X-Hubris-Event", event)
	}
	req.Header.Set("X-Hubris-Delivery", "660e8400-e29b-41d4-a716-446655440001")
	req.Header.Set("X-Hubris-Timestamp", strconv.FormatInt(time.Now().Unix(), 10))
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	res, err := ahClient.Do(req)
	if err != nil {
		t.Fatalf("post multipart: %v", err)
	}
	defer func() { _ = res.Body.Close() }()
	var accepted substrate.WebhookAccepted
	_ = json.NewDecoder(res.Body).Decode(&accepted)
	return res.StatusCode, accepted.Fire
}

func awaitHVRun(t *testing.T, ds substrate.Dataset, fire string) *substrate.Record {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		for _, run := range listLive(t, ds, typeTriggerRun) {
			if run.Properties["fireId"] == fire {
				return run
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("trigger run for fire %s did not settle in 60s", fire)
	return nil
}

func TestHubrisVoiceTriggerRequiresKeyAndAcceptsPathOrBearer(t *testing.T) {
	svc, ds := newHubrisVoice(t)
	ctx := context.Background()

	// Shipped trigger starts disabled and keyless; enabling without a key must fail (decision 0248).
	tr, err := ds.Get(ctx, typeTrigger, hvTrigger)
	if err != nil {
		t.Fatalf("shipped trigger missing: %v", err)
	}
	if tr.Properties["enabled"] != false {
		t.Fatalf("shipped trigger enabled = %v, want false", tr.Properties["enabled"])
	}
	if _, err := ds.Patch(ctx, substrate.ActorPerson, typeTrigger, hvTrigger, substrate.PatchInput{
		Properties: map[string]any{"enabled": true},
	}); err == nil {
		t.Fatal("enabling hubrisvoice-webhook without a key succeeded, want refusal")
	}

	const key = "hv_test_key_0123456789abcdef"
	_, doorURL := hvDoor(t, svc, ds, key)

	pingBytes, err := json.Marshal(map[string]any{
		"schemaVersion": 1,
		"event":         "webhook.test",
		"deliveryId":    "11111111-1111-4111-8111-111111111111",
		"sentAt":        "2026-12-07T10:30:00Z",
		"test":          true,
		"metadata": map[string]any{
			"producer": map[string]any{"app": "Hubris Voice", "version": "0.26.0", "platform": "macOS"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Wrong key -> 404.
	if status, _ := postHVJSON(t, doorURL+"/wrong_key", "", "webhook.test", pingBytes, nil); status != http.StatusNotFound {
		t.Fatalf("wrong path key answered %d, want 404", status)
	}

	// Trailing path key -> 202, test event writes no records.
	status, fire1 := postHVJSON(t, doorURL+"/"+key, "", "webhook.test", pingBytes, nil)
	if status != http.StatusAccepted || fire1 == "" {
		t.Fatalf("trailing path key answered %d %q, want 202", status, fire1)
	}
	run1 := awaitHVRun(t, ds, fire1)
	if run1.Properties["status"] != "ok" {
		t.Fatalf("test ping run1 status = %v reason = %v", run1.Properties["status"], run1.Properties["reason"])
	}

	// Bearer token -> 202, test event writes no records.
	status, fire2 := postHVJSON(t, doorURL, key, "webhook.test", pingBytes, nil)
	if status != http.StatusAccepted || fire2 == "" {
		t.Fatalf("bearer key answered %d %q, want 202", status, fire2)
	}
	run2 := awaitHVRun(t, ds, fire2)
	if run2.Properties["status"] != "ok" {
		t.Fatalf("test ping run2 status = %v reason = %v", run2.Properties["status"], run2.Properties["reason"])
	}

	if got := countLive(t, ds, hvTranscript); got != 0 {
		t.Fatalf("test pings wrote %d transcript records", got)
	}
	if got := countLive(t, ds, hvDictation); got != 0 {
		t.Fatalf("test pings wrote %d dictation records", got)
	}
}

func TestHubrisVoiceMeetingJSONAndMultipartUpdatePreservesBlobs(t *testing.T) {
	svc, ds := newHubrisVoice(t)
	ctx := context.Background()
	const key = "hv_meeting_key_0123456789abcd"
	_, doorURL := hvDoor(t, svc, ds, key)

	meetingID := "6f1c2a8e-4b1d-4c7e-9a55-2e0f3d9b7c11"
	recordID := "hubris-meeting-" + meetingID

	// 1. JSON-only meeting.ready (no audio).
	jsonPayload, err := json.Marshal(map[string]any{
		"schemaVersion": 1,
		"event":         "meeting.ready",
		"deliveryId":    "22222222-2222-4222-8222-222222222222",
		"sentAt":        "2026-12-07T10:30:00Z",
		"item": map[string]any{
			"type":            "meeting",
			"id":              meetingID,
			"title":           "Weekly sync",
			"createdAt":       "2026-12-07T10:00:00Z",
			"endedAt":         "2026-12-07T10:28:12Z",
			"durationSeconds": 1692.0,
			"language":        "en",
		},
		"transcript": map[string]any{
			"text":     "Welcome everyone.",
			"markdown": "# Weekly sync\n\nWelcome everyone.\n",
			"segments": []any{
				map[string]any{"track": "me", "speaker": "George", "startSeconds": 4.0, "endSeconds": 8.2, "text": "Welcome everyone.", "language": "en"},
				map[string]any{"track": "them", "speaker": "Ada", "startSeconds": 9.0, "endSeconds": 14.5, "text": "Let's review the rollout.", "language": "en"},
			},
		},
		"metadata": map[string]any{
			"producer":      map[string]any{"app": "Hubris Voice", "version": "0.26.0", "platform": "macOS"},
			"transcription": map[string]any{"engine": "soniox", "model": "stt-rt-v4", "language": "en", "setupMode": "cloud"},
			"context": map[string]any{
				"callApp":         "us.zoom.xos",
				"callAudioSource": "Zoom",
				"event":           "Weekly sync",
				"eventID":         "evt-123",
				"eventStart":      "2026-12-07T10:00:00Z",
				"eventEnd":        "2026-12-07T10:30:00Z",
				"participants":    []string{"George", "Ada"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	status, fire := postHVJSON(t, doorURL+"/"+key, "", "meeting.ready", jsonPayload, nil)
	if status != http.StatusAccepted {
		t.Fatalf("meeting json status = %d", status)
	}
	run := awaitHVRun(t, ds, fire)
	if run.Properties["status"] != "ok" {
		t.Fatalf("meeting json run = %+v", run.Properties)
	}

	rec := mustGet(t, ds, hvTranscript, recordID)
	if rec.Title != "Weekly sync" {
		t.Fatalf("derived title = %q, want Weekly sync", rec.Title)
	}
	if rec.At == nil || rec.At.Format(time.RFC3339) != "2026-12-07T10:00:00Z" {
		t.Fatalf("at = %v, want 2026-12-07T10:00:00Z", rec.At)
	}
	if rec.EndsAt == nil || rec.EndsAt.Format(time.RFC3339) != "2026-12-07T10:28:12Z" {
		t.Fatalf("endsAt = %v, want 2026-12-07T10:28:12Z", rec.EndsAt)
	}
	wantText := "[00:04] **George:** Welcome everyone.\n\n[00:09] **Ada:** Let's review the rollout."
	if rec.Properties["text"] != wantText {
		t.Fatalf("text = %q, want %q", rec.Properties["text"], wantText)
	}
	if got := fmt.Sprint(rec.Properties["participants"]); !strings.Contains(got, "George") || !strings.Contains(got, "Ada") {
		t.Fatalf("participants = %v", rec.Properties["participants"])
	}

	// 2. Multipart meeting.ready with audio_me and audio_them tracks.
	meBytes := []byte("fake-m4a-me-audio-payload")
	themBytes := []byte("fake-m4a-them-audio-payload")
	mpPayload, err := json.Marshal(map[string]any{
		"schemaVersion": 1,
		"event":         "meeting.ready",
		"deliveryId":    "33333333-3333-4333-8333-333333333333",
		"sentAt":        "2026-12-07T10:31:00Z",
		"item": map[string]any{
			"type":            "meeting",
			"id":              meetingID,
			"title":           "Weekly sync",
			"createdAt":       "2026-12-07T10:00:00Z",
			"endedAt":         "2026-12-07T10:28:12Z",
			"durationSeconds": 1692.0,
		},
		"transcript": map[string]any{
			"segments": []any{
				map[string]any{"track": "me", "speaker": "George", "startSeconds": 4.0, "endSeconds": 8.2, "text": "Welcome everyone."},
				map[string]any{"track": "them", "speaker": "Ada", "startSeconds": 9.0, "endSeconds": 14.5, "text": "Let's review the rollout."},
			},
		},
		"audio": []any{
			map[string]any{"part": "audio_me", "role": "me", "filename": "audio-me.m4a", "contentType": "audio/mp4", "bytes": len(meBytes), "sha256": sha256Hex(meBytes)},
			map[string]any{"part": "audio_them", "role": "them", "filename": "audio-them.m4a", "contentType": "audio/mp4", "bytes": len(themBytes), "sha256": sha256Hex(themBytes)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	status, fire = postHVMultipart(t, doorURL+"/"+key, "", "meeting.ready", mpPayload, []hvPartFile{
		{Part: "audio_me", Filename: "audio-me.m4a", ContentType: "audio/mp4", Data: meBytes},
		{Part: "audio_them", Filename: "audio-them.m4a", ContentType: "audio/mp4", Data: themBytes},
	}, nil)
	if status != http.StatusAccepted {
		t.Fatalf("meeting multipart status = %d", status)
	}
	run = awaitHVRun(t, ds, fire)
	if run.Properties["status"] != "ok" {
		t.Fatalf("meeting multipart run = %+v", run.Properties)
	}

	rec = mustGet(t, ds, hvTranscript, recordID)
	wantMe := substrate.BlobDigestPrefix + sha256Hex(meBytes)
	wantThem := substrate.BlobDigestPrefix + sha256Hex(themBytes)
	if hvBlobDigest(rec.Properties["audioMe"]) != wantMe || hvBlobDigest(rec.Properties["audioThem"]) != wantThem {
		t.Fatalf("audio blobs = me:%v them:%v, want %s and %s", rec.Properties["audioMe"], rec.Properties["audioThem"], wantMe, wantThem)
	}

	// Verify blob bytes can be read back from the store.
	if _, gotBytes, err := ds.GetBlob(ctx, wantMe); err != nil || !bytes.Equal(gotBytes, meBytes) {
		t.Fatalf("GetBlob(audioMe) err=%v bytesMatch=%v", err, bytes.Equal(gotBytes, meBytes))
	}

	// 3. Subsequent transcript-only update (renamed speaker, no audio) updates text/participants and preserves audioMe/audioThem.
	updatePayload, err := json.Marshal(map[string]any{
		"schemaVersion": 1,
		"event":         "meeting.ready",
		"deliveryId":    "44444444-4444-4444-8444-444444444444",
		"sentAt":        "2026-12-07T10:35:00Z",
		"item": map[string]any{
			"type":      "meeting",
			"id":        meetingID,
			"title":     "Weekly rollout sync",
			"createdAt": "2026-12-07T10:00:00Z",
			"endedAt":   "2026-12-07T10:28:12Z",
		},
		"transcript": map[string]any{
			"segments": []any{
				map[string]any{"track": "me", "speaker": "George", "startSeconds": 4.0, "endSeconds": 8.2, "text": "Welcome everyone."},
				map[string]any{"track": "them", "speaker": "Ben", "startSeconds": 9.0, "endSeconds": 14.5, "text": "Let's review the rollout."},
			},
		},
		"metadata": map[string]any{
			"context": map[string]any{"participants": []string{"George", "Ben"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	status, fire = postHVJSON(t, doorURL+"/"+key, "", "meeting.ready", updatePayload, nil)
	if status != http.StatusAccepted {
		t.Fatalf("meeting update status = %d", status)
	}
	run = awaitHVRun(t, ds, fire)
	if run.Properties["status"] != "ok" {
		t.Fatalf("meeting update run = %+v", run.Properties)
	}

	rec = mustGet(t, ds, hvTranscript, recordID)
	if rec.Title != "Weekly rollout sync" {
		t.Fatalf("updated title = %q, want Weekly rollout sync", rec.Title)
	}
	if !strings.Contains(fmt.Sprint(rec.Properties["text"]), "**Ben:**") {
		t.Fatalf("updated speaker missing from text: %v", rec.Properties["text"])
	}
	if hvBlobDigest(rec.Properties["audioMe"]) != wantMe || hvBlobDigest(rec.Properties["audioThem"]) != wantThem {
		t.Fatalf("speaker update dropped audio blobs: me=%v them=%v", rec.Properties["audioMe"], rec.Properties["audioThem"])
	}
}

func TestHubrisVoiceDictationMultipartAndSigningSecret(t *testing.T) {
	svc, ds := newHubrisVoice(t)
	ctx := context.Background()
	const key = "hv_dict_key_0123456789abcdef"
	const signingSecret = "hv_hmac_secret_0123456789abcdef"
	_, doorURL := hvDoor(t, svc, ds, key)

	// Set the optional signingSecret record.
	if _, err := ds.Patch(ctx, substrate.ActorPerson, typeSecret, hvSecretRecord, substrate.PatchInput{
		Properties: map[string]any{"value": signingSecret},
	}); err != nil {
		t.Fatalf("set signingSecret: %v", err)
	}

	dictID := "0b9d4e62-7a3f-4e21-8c6b-91d5f0a2e4c3"
	wavBytes := []byte("RIFF\x24\x00\x00\x00WAVEfmt ")
	payload, err := json.Marshal(map[string]any{
		"schemaVersion": 1,
		"event":         "dictation.completed",
		"deliveryId":    "55555555-5555-4555-8555-555555555555",
		"sentAt":        "2026-12-07T11:00:00Z",
		"item": map[string]any{
			"type":            "dictation",
			"id":              dictID,
			"title":           "Reply to Jim about the release",
			"createdAt":       "2026-12-07T11:00:00Z",
			"durationSeconds": 4.2,
			"language":        "en",
		},
		"transcript": map[string]any{
			"text":     "Reply to Jim about the release tomorrow morning.",
			"markdown": "---\ntype: dictation\n---\n\nReply to Jim about the release tomorrow morning.\n",
		},
		"metadata": map[string]any{
			"producer":      map[string]any{"app": "Hubris Voice", "version": "0.26.0", "platform": "macOS"},
			"transcription": map[string]any{"engine": "fluidAudio", "model": "parakeet-tdt-0.6b-v3", "outcome": "pasted", "setupMode": "local"},
			"context":       map[string]any{"targetBundleID": "com.tinyspeck.slackmacgap"},
		},
		"audio": []any{
			map[string]any{"part": "audio", "role": "dictation", "filename": "audio.wav", "contentType": "audio/wav", "bytes": len(wavBytes), "sha256": sha256Hex(wavBytes)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	nowSec := strconv.FormatInt(time.Now().Unix(), 10)

	// 1. Bad signature must park and write nothing.
	status, badFire := postHVMultipart(t, doorURL+"/"+key, "", "dictation.completed", payload, []hvPartFile{
		{Part: "audio", Filename: "audio.wav", ContentType: "audio/wav", Data: wavBytes},
	}, map[string]string{
		"X-Hubris-Timestamp":     nowSec,
		"X-Hubris-Signature-256": "sha256=" + strings.Repeat("0", 64),
	})
	if status != http.StatusAccepted {
		t.Fatalf("bad sig status = %d", status)
	}
	badRun := awaitHVRun(t, ds, badFire)
	if badRun.Properties["status"] != "parked" {
		t.Fatalf("bad sig run = %+v, want parked", badRun.Properties)
	}
	if countLive(t, ds, hvDictation) != 0 {
		t.Fatal("bad signature still wrote dictation")
	}

	// 2. Stale timestamp must park and write nothing.
	staleSec := strconv.FormatInt(time.Now().Add(-15*time.Minute).Unix(), 10)
	status, staleFire := postHVMultipart(t, doorURL+"/"+key, "", "dictation.completed", payload, []hvPartFile{
		{Part: "audio", Filename: "audio.wav", ContentType: "audio/wav", Data: wavBytes},
	}, map[string]string{
		"X-Hubris-Timestamp":     staleSec,
		"X-Hubris-Signature-256": signHubrisPayload(signingSecret, staleSec, payload),
	})
	if status != http.StatusAccepted {
		t.Fatalf("stale sig status = %d", status)
	}
	staleRun := awaitHVRun(t, ds, staleFire)
	if staleRun.Properties["status"] != "parked" {
		t.Fatalf("stale sig run = %+v, want parked", staleRun.Properties)
	}

	// 3. Valid signature over tampered audio bytes (mismatching payload.audio[0].sha256) must park and write nothing.
	status, tamperFire := postHVMultipart(t, doorURL+"/"+key, "", "dictation.completed", payload, []hvPartFile{
		{Part: "audio", Filename: "audio.wav", ContentType: "audio/wav", Data: []byte("tampered-audio")},
	}, map[string]string{
		"X-Hubris-Timestamp":     nowSec,
		"X-Hubris-Signature-256": signHubrisPayload(signingSecret, nowSec, payload),
	})
	if status != http.StatusAccepted {
		t.Fatalf("tampered audio status = %d", status)
	}
	tamperRun := awaitHVRun(t, ds, tamperFire)
	if tamperRun.Properties["status"] != "parked" {
		t.Fatalf("tampered audio run = %+v, want parked", tamperRun.Properties)
	}

	// 4. Valid signature + matching audio digest writes dictation record and audio blob.
	status, okFire := postHVMultipart(t, doorURL+"/"+key, "", "dictation.completed", payload, []hvPartFile{
		{Part: "audio", Filename: "audio.wav", ContentType: "audio/wav", Data: wavBytes},
	}, map[string]string{
		"X-Hubris-Timestamp":     nowSec,
		"X-Hubris-Signature-256": signHubrisPayload(signingSecret, nowSec, payload),
	})
	if status != http.StatusAccepted {
		t.Fatalf("valid signed dictation status = %d", status)
	}
	okRun := awaitHVRun(t, ds, okFire)
	if okRun.Properties["status"] != "ok" {
		t.Fatalf("valid signed dictation run = %+v", okRun.Properties)
	}

	rec := mustGet(t, ds, hvDictation, "hubris-dictation-"+dictID)
	if rec.Properties["text"] != "Reply to Jim about the release tomorrow morning." {
		t.Fatalf("dictation text = %v", rec.Properties["text"])
	}
	if hvBlobDigest(rec.Properties["audio"]) != substrate.BlobDigestPrefix+sha256Hex(wavBytes) {
		t.Fatalf("dictation audio = %v", rec.Properties["audio"])
	}
	if rec.Properties["targetBundleId"] != "com.tinyspeck.slackmacgap" || rec.Properties["outcome"] != "pasted" {
		t.Fatalf("dictation metadata = %+v", rec.Properties)
	}
}
