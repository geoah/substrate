package engine

// The turn context (decision 0196): the block the engine sends after a
// turn's own text, the minute in the owner's zone and the records the turn
// is about. It is rendered ONCE, when the turn opens, and stored on the row
// the turn opens with (`context`, `contextRecords`); replay sends the stored
// bytes, because a cached prompt prefix holds only while every request
// repeats the first one's.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
	"github.com/geoah/substrate/internal/window"
)

const (
	// timezoneSettingID is the repository's zone: a core `setting` under the
	// llm package's prefix (decision 0076), like spendSettingID. Nothing
	// seeds it, so an absent row or an empty value is UTC.
	timezoneSettingID = "substrate.reamde.dev/llm/timezone"

	// propMsgContext and propMsgContextRecords are where a message row keeps
	// the turn context it was sent with.
	propMsgContext        = "context"
	propMsgContextRecords = "contextRecords"

	// turnContextRecordRunes caps one record's rendering: a record is what a
	// person points at, and a large one is queried, not pasted.
	turnContextRecordRunes = 4000
)

// turnContext is one rendered block and the records it names.
type turnContext struct {
	text     string
	records  []any
	effort   string
	autonomy string
}

// stamp writes the block onto a message row's properties.
func (tc turnContext) stamp(props map[string]any) {
	if tc.autonomy != "" {
		props["autonomy"] = tc.autonomy
	}
	if tc.effort != "" {
		props["effort"] = tc.effort
	}
	if tc.text != "" {
		props[propMsgContext] = tc.text
	}
	if len(tc.records) > 0 {
		props[propMsgContextRecords] = tc.records
	}
}

// turnContextEnd closes the block.
const turnContextEnd = "</turn_context>"

// answering is tc with one more entry: the turn's message answers the
// interaction in the person's own words (decision record 0327). The model
// asked the question through `ask` and was told only its id, and no
// resolution row follows a question answered this way, so the block of the
// message that answers it is where the model learns the question is closed.
// It is rendered once and stored with the row, as the rest of the block is.
func (tc turnContext) answering(interaction string) turnContext {
	entry := "answers: substrate://" + vocabulary.RecordPath(vocabulary.KindLLMInteraction, interaction) +
		"\n  This message is the person's answer to that question, in their own words instead of its options. The question is closed: read the answer from the message, and do not wait for the options or ask it again.\n"
	text, ok := strings.CutSuffix(tc.text, turnContextEnd)
	if !ok {
		text = "<turn_context>\n"
	}
	tc.text = text + entry + turnContextEnd
	return tc
}

func (tc turnContext) appendXML(block string) turnContext {
	if block == "" {
		return tc
	}
	if tc.text == "" {
		tc.text = block
		return tc
	}
	tc.text = tc.text + "\n" + block
	return tc
}

func (ds *dataset) sessionEnvironmentBlock(ctx context.Context, envID string) string {
	if envID == "" || envID == noSandbox {
		return ""
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: envID})
	if err != nil || row == nil || row.DeletedAt != nil {
		return ""
	}
	var attrs []string
	attrs = append(attrs, fmt.Sprintf("id=%q", row.ID))
	for _, pair := range []struct{ key, attr string }{
		{"label", "label"},
		{"repository", "repository"},
		{"base", "base"},
		{"directory", "directory"},
		{"runtime", "runtime"},
	} {
		if v := propString(row, pair.key); v != "" {
			attrs = append(attrs, fmt.Sprintf("%s=%q", pair.attr, v))
		}
	}
	if provider, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: propRefID(row.Props["environmentProvider"])}); err == nil && isMachine(provider) {
		attrs = append(attrs, fmt.Sprintf("machine=%q", rowLabel(provider)))
		if propString(row, "githubAccount") == "" {
			attrs = append(attrs, `pull_requests="impossible, the environment has no GitHub account"`)
		}
	}
	block := fmt.Sprintf("<session_environment %s/>", strings.Join(attrs, " ")) + variablesBlock(row)
	if propRefID(row.Props["codeRepository"]) != "" {
		repo, err := ds.liveSandboxCatalog(ctx, row)
		if err != nil || repo == nil {
			return ""
		}
		guidance := map[string]string{}
		for _, k := range []string{"setup", "instructions", "check"} {
			if text := propString(repo, k); text != "" {
				guidance[k] = text
			}
		}
		if len(guidance) > 0 {
			data, _ := json.Marshal(guidance)
			block += "\n<checkout_guidance>" + string(data) + "</checkout_guidance>"
		}
	}
	return block
}

func (ds *dataset) handoffContextBlock(ctx context.Context, sourceThreadID string) (string, error) {
	trow, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: sourceThreadID})
	if err != nil {
		return "", err
	}
	if trow == nil || trow.DeletedAt != nil || trow.Kind != typeThread {
		return "", fmt.Errorf("%w: source thread %s", substrate.ErrNotFound, sourceThreadID)
	}
	rows, err := ds.threadRows(ctx, sourceThreadID)
	if err != nil {
		return "", err
	}
	type snippet struct {
		role, text string
	}
	var msgs []snippet
	for _, r := range rows {
		role, text := r.role(), r.content()
		switch role {
		case "user", "assistant":
		case msgRoleSystem:
			// What the person said when they declined a call is theirs.
			role, text = "user", r.personWords()
		default:
			continue
		}
		if strings.TrimSpace(text) == "" {
			continue
		}
		if cut := cutRunes(text, 1200); cut != text {
			text = cut + " ...(truncated)"
		}
		msgs = append(msgs, snippet{role: role, text: text})
	}
	if len(msgs) > 12 {
		msgs = msgs[len(msgs)-12:]
	}
	var taskLines []string
	if tasks, err := ds.liveRowsOf(ctx, vocabulary.KindLLMTask); err == nil {
		for _, t := range tasks {
			if propRefID(t.Props["thread"]) != sourceThreadID {
				continue
			}
			line := fmt.Sprintf("task %s: phase=%q goal=%q", t.ID, propString(t, "phase"), propString(t, "goal"))
			if completed := propString(t, "completed"); completed != "" {
				line += fmt.Sprintf(" completed=%q", cutRunes(completed, 200))
			}
			if next := propString(t, "next"); next != "" {
				line += fmt.Sprintf(" next=%q", cutRunes(next, 200))
			}
			if evidence := propString(t, "evidence"); evidence != "" {
				line += fmt.Sprintf(" evidence=%q", cutRunes(evidence, 200))
			}
			taskLines = append(taskLines, line)
		}
		slices.Sort(taskLines)
		if len(taskLines) > 8 {
			taskLines = taskLines[:8]
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "<handoff_context source_thread=%q source_agent=%q", trow.ID, referenceID(trow.Props["agent"]))
	if subj := propString(trow, propThreadSubject); subj != "" {
		fmt.Fprintf(&b, " subject=%q", cutRunes(subj, 200))
	}
	b.WriteString(">\n")
	for _, line := range taskLines {
		if b.Len()+len(line)+1 > 15<<10 {
			break
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	for _, m := range msgs {
		entry := fmt.Sprintf("[%s]\n%s\n", m.role, m.text)
		if b.Len()+len(entry) > 16<<10-32 {
			break
		}
		b.WriteString(entry)
	}
	b.WriteString("</handoff_context>")
	return b.String(), nil
}

// loadZone resolves an IANA zone name. `Local` is refused: it names the
// server's zone, which is nobody's.
func loadZone(name string) (*time.Location, error) {
	if name == "" || name == "Local" {
		return nil, fmt.Errorf("%q is not an IANA time zone", name)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("%q is not an IANA time zone this server knows", name)
	}
	return loc, nil
}

// repositoryZone is the repository's own zone: the setting's value, or UTC
// where there is none.
func (ds *dataset) repositoryZone(ctx context.Context) *time.Location {
	return zoneOf(ds.loadRowDB(ctx, eref{Kind: kindSetting, ID: timezoneSettingID}))
}

// zoneOf reads the zone setting's row. A value the guard would refuse now
// (a zone database that lost a name) reads as UTC rather than failing every
// run.
func zoneOf(row *erow, err error) *time.Location {
	if err != nil || row == nil || row.DeletedAt != nil {
		return time.UTC
	}
	value := propString(row, propSettingValue)
	if value == "" {
		return time.UTC
	}
	loc, err := loadZone(value)
	if err != nil {
		return time.UTC
	}
	return loc
}

// guardTimezoneSetting holds a repository zone a write names to what every
// host reads the same: an empty value (UTC), or a name the IANA database
// holds, spelled as it spells it (zoneNamed), that this server loads.
func guardTimezoneSetting(value string) error {
	if value == "" {
		return nil
	}
	if value != "Local" && !zoneNamed(value) {
		return fmt.Errorf("%w: setting %s: %q is not an IANA time zone name, spelled as the IANA database spells it", substrate.ErrValidation, timezoneSettingID, value)
	}
	if _, err := loadZone(value); err != nil {
		return fmt.Errorf("%w: setting %s: %w", substrate.ErrValidation, timezoneSettingID, err)
	}
	return nil
}

// turnNow renders the clock line's value: the minute, in loc, with its
// weekday and the zone's name.
func turnNow(at time.Time, loc *time.Location) string {
	local := at.In(loc).Truncate(time.Minute)
	return fmt.Sprintf("%s (%s), %s", local.Format("2006-01-02T15:04:05-07:00"), local.Weekday(), loc.String())
}

// renderTurnContext renders the block: the clock, then each record.
func renderTurnContext(at time.Time, loc *time.Location, about []*substrate.Record) turnContext {
	var b strings.Builder
	b.WriteString("<turn_context>\nnow: ")
	b.WriteString(turnNow(at, loc))
	b.WriteString("\n")
	var records []any
	for _, r := range about {
		b.WriteString("about: substrate://")
		b.WriteString(vocabulary.RecordPath(r.Kind, r.ID))
		b.WriteString("\n  ")
		b.WriteString(renderContextRecord(r))
		b.WriteString("\n")
		records = append(records, map[string]any{"kind": r.Kind, "id": r.ID})
	}
	b.WriteString(turnContextEnd)
	return turnContext{text: b.String(), records: records}
}

// renderContextRecord is one record as compact JSON (sorted keys, so the
// same record renders the same bytes), cut at turnContextRecordRunes.
func renderContextRecord(r *substrate.Record) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(map[string]any{"kind": r.Kind, "title": r.Title, "properties": r.Properties}); err != nil {
		return "{}"
	}
	out := strings.TrimSpace(buf.String())
	if cut := cutRunes(out, turnContextRecordRunes); cut != out {
		return cut + " …(cut: query the record for the rest)"
	}
	return out
}

// chatTurnContext validates a chat turn's zone and records and renders its
// block, before the turn opens: a refusal here is the request's own 4xx.
// Each record is read under the agent's `reads` grant, and one it does not
// reach refuses the turn, so an agent never answers about a record it was
// not shown.
func (ds *dataset) chatTurnContext(ctx context.Context, ag *vocabulary.Agent, in substrate.ChatInput, at time.Time) (turnContext, error) {
	var loc *time.Location
	if in.Timezone != "" {
		l, err := loadZone(in.Timezone)
		if err != nil {
			return turnContext{}, fmt.Errorf("%w: timezone: %w", substrate.ErrValidation, err)
		}
		loc = l
	} else {
		loc = ds.repositoryZone(ctx)
	}
	if len(in.Context) > substrate.MaxChatContextRecords {
		return turnContext{}, fmt.Errorf("%w: context names %d records, and a turn is about at most %d",
			substrate.ErrValidation, len(in.Context), substrate.MaxChatContextRecords)
	}
	var about []*substrate.Record
	seen := map[string]bool{}
	for _, path := range in.Context {
		rec, err := ds.contextRecord(ctx, ag, path)
		if err != nil {
			return turnContext{}, err
		}
		if key := vocabulary.RecordPath(rec.Kind, rec.ID); !seen[key] {
			seen[key] = true
			about = append(about, rec)
		}
	}
	tc := renderTurnContext(at, loc, about)
	tc.effort = in.Effort
	tc.autonomy = in.Autonomy
	if in.HandoffFrom != "" {
		handoff, err := ds.handoffContextBlock(ctx, in.HandoffFrom)
		if err != nil {
			return turnContext{}, err
		}
		tc = tc.appendXML(handoff)
	}
	return tc, nil
}

// contextRecord reads one record a chat turn names, under the agent's grant.
// The kind is checked before the read, so a kind outside the grant is
// refused by name whether or not the record exists.
func (ds *dataset) contextRecord(ctx context.Context, ag *vocabulary.Agent, path string) (*substrate.Record, error) {
	kind, id, ok := vocabulary.SplitRecordPath(path)
	if !ok {
		return nil, fmt.Errorf("%w: context %q is not a record path, <authority>/<package>/<kind>/<id>", substrate.ErrValidation, path)
	}
	if ag.Reads == nil {
		return nil, fmt.Errorf("%w: context %s: agent %s declares no reads, so it is shown no records", substrate.ErrValidation, path, ag.Identity())
	}
	ty, err := ds.resolveType(kind)
	if err != nil {
		return nil, fmt.Errorf("%w: context %s: %w", substrate.ErrValidation, path, err)
	}
	scope, err := ds.heldScope(ctx, queryScope{kinds: ag.Reads.Kinds})
	if err != nil {
		return nil, fmt.Errorf("context %s: %w", path, err)
	}
	if !scope.allows(ty.Identity) {
		return nil, fmt.Errorf("%w: context %s: agent %s does not read %s: add it to the agent's reads, or ask another agent",
			substrate.ErrValidation, path, ag.Identity(), ty.Identity)
	}
	rec, err := ds.Get(ctx, ty.Identity, id)
	if errors.Is(err, substrate.ErrNotFound) {
		// Computed recurring occurrences have no stored row, so fall back to
		// window expansion after the agent's kind-level read check passes.
		if computed, ok := window.Occurrence(ctx, ds, ty.Identity, id); ok {
			return computed, nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("context %s: %w", path, err)
	}
	return rec, nil
}
