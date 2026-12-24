package engine

// THE OWNER'S SECRETS (decision record 0360). A core `secret` whose id is one
// name belongs to no package: it is the owner's own, and other records use it
// by reference. Beside a secret property `X` a kind may declare `XFrom`, a
// reference pinned at core/secret. Where `XFrom` is set the value is the
// referenced secret's, read at every use, and `X` is empty.
//
// A reference decides where a secret is sent, so only a person's own hand
// chooses one. Installed code that could would point a connection of its own
// at somebody's secret and receive it.
//
// The write is where that is refused. A package also declares what its stored
// text means, so the choice itself is kept: the property's mark names the
// secret a person chose (marks.go DerivedFrom), and a reference of a package's
// kind opens nothing without it.

import (
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	// secretFromSuffix makes the name of a secret property's reference.
	secretFromSuffix = "From"

	propSecretValueFrom = propSettingValue + secretFromSuffix
	propSecretPublicKey = "publicKey"

	propMCPSecretHeaders     = "authSecretHeaders"
	propMCPSecretHeadersFrom = "secretHeadersFrom"
)

// savedSecretName is what the two routes that make a secret of the owner's
// name it. An older record of one name may be spelled otherwise and is the
// owner's all the same (isOwnersSecret).
var savedSecretName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// isOwnersSecret reports whether a core/secret id belongs to no package.
func isOwnersSecret(id string) bool { return id != "" && !strings.Contains(id, "/") }

// errSavedSecret marks a saved secret that gives no value: it is gone, or it
// holds none. No retry repairs either.
var errSavedSecret = errors.New("saved secret unavailable")

// secretFromProp is the name of the reference beside ty's secret property
// name, or "" where the kind declares none. An unpinned reference is none:
// the guard holds only what it knows to name a secret.
func secretFromProp(ty *vocabulary.Kind, name string) string {
	if ty == nil {
		return ""
	}
	p, ok := ty.Prop(name)
	if !ok || !p.Secret() || p.Repeated || p.Keyed {
		return ""
	}
	from, ok := ty.Prop(name + secretFromSuffix)
	if !ok || !pinnedAtSecret(from) || from.Repeated || from.Keyed {
		return ""
	}
	return from.Name
}

func pinnedAtSecret(p *vocabulary.Property) bool {
	return p.Datatype == vocabulary.DatatypeReference && p.To == kindSecret
}

// holdsSecret reports whether a secret property has a value of its own or one
// of the owner's secrets, without opening either.
func holdsSecret(row *erow, name string) bool {
	return propString(row, name) != "" || referencePathOf(row.Props[name+secretFromSuffix]) != ""
}

// valueRefOf is the stored form of a record's secret property, the sealed
// reference: the record's own, or that of the secret its `XFrom` names. It
// changes when either is given another value.
func (ds *dataset) valueRefOf(ctx context.Context, q dbx, row *erow, name string) (string, error) {
	if from := row.Props[name+secretFromSuffix]; from != nil {
		if ty, _ := ds.registry().ByIdentity(row.Kind); secretFromProp(ty, name) != "" {
			if ty.Source != vocabulary.SourceBuiltin {
				if err := checkSecretChosen(ctx, q, row, name+secretFromSuffix); err != nil {
					return "", err
				}
			}
			return ds.savedSealedRef(ctx, q, from)
		}
	}
	return propString(row, name), nil
}

// checkSecretChosen holds a stored reference to a person having chosen that
// secret there.
func checkSecretChosen(ctx context.Context, q dbx, row *erow, name string) error {
	path := referencePathOf(row.Props[name])
	var m mark
	err := q.QueryRowContext(ctx, `
		SELECT set_by, derived_from FROM property_marks
		WHERE record_kind = $1 AND record_id = $2 AND property = $3`, row.Kind, row.ID, name).Scan(&m.SetBy, pathList{&m.DerivedFrom})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if slices.Contains(chosenSecrets(m), path) {
		return nil
	}
	return fmt.Errorf("%w: %w: nobody chose %s for %s: clear the property and choose the secret again",
		substrate.ErrValidation, errSavedSecret, path, name)
}

// savedSealedRef is the sealed reference of the secret a stored reference
// names. The refusals name the secret and never what it holds.
func (ds *dataset) savedSealedRef(ctx context.Context, q dbx, from any) (string, error) {
	ref, _, ok := splitReferenceValue(from)
	if !ok || ref.Kind != kindSecret || !isOwnersSecret(ref.ID) {
		return "", fmt.Errorf("%w: %w: the reference names no secret of the owner's", substrate.ErrValidation, errSavedSecret)
	}
	row, err := ds.loadRowOn(ctx, q, ref)
	if err != nil {
		return "", err
	}
	if row == nil || row.DeletedAt != nil {
		return "", fmt.Errorf("%w: %w: secret %q no longer exists", substrate.ErrValidation, errSavedSecret, ref.ID)
	}
	stored := propString(row, propSettingValue)
	if stored == "" {
		return "", fmt.Errorf("%w: %w: secret %q has no value", substrate.ErrValidation, errSavedSecret, ref.ID)
	}
	return stored, nil
}

// openSecretProp opens a record's secret property, whether the record holds
// the value itself or its `XFrom` names one of the owner's secrets. It is ""
// where the record has neither.
func (ds *dataset) openSecretProp(ctx context.Context, row *erow, name string) (string, error) {
	return ds.openSecretPropOn(ctx, ds.db, row, name)
}

// openSecretPropOn is openSecretProp read through q, the pool or the caller's
// transaction.
func (ds *dataset) openSecretPropOn(ctx context.Context, q dbx, row *erow, name string) (string, error) {
	stored, err := ds.valueRefOf(ctx, q, row, name)
	if err != nil {
		return "", err
	}
	value, err := ds.openSecretValueOn(ctx, q, stored)
	return value, namedSecretError(row.Props[name+secretFromSuffix], err)
}

// namedSecretError says which of the owner's secrets did not open.
func namedSecretError(from any, err error) error {
	ref, _, ok := splitReferenceValue(from)
	if err == nil || !ok {
		return err
	}
	return fmt.Errorf("secret %q: %w", ref.ID, err)
}

// openSavedSecret opens the secret of the owner's that a stored reference
// names. It is for a reference that stands on its own rather than beside a
// secret property. The caller gives the value to its scrubber.
func (ds *dataset) openSavedSecret(ctx context.Context, q dbx, from any) (string, error) {
	stored, err := ds.savedSealedRef(ctx, q, from)
	if err != nil {
		return "", err
	}
	value, err := ds.openSecretValueOn(ctx, q, stored)
	return value, namedSecretError(from, err)
}

// --- who may choose a secret ---------------------------------------------------

// choosesSecrets reports whether this write may make a secret of the owner's,
// change one, or say what uses one: a person's own hand alone. An accepted
// change request is written by the person who accepts it and chosen by
// whoever proposed it. What a mapping carries is written by the engine, which
// is no person, and carriesSecrets leaves it out too. A rehomed record is
// written by the person who applies somebody else's file.
func (t *txn) choosesSecrets() bool {
	return !t.materializing && !t.rehomed && t.personalAgentDecision()
}

// refuseChoice is the refusal of a write that may not choose a secret.
func (t *txn) refuseChoice(where string) error {
	if t.rehomed {
		return fmt.Errorf("%w: %s: a rehomed record names or writes no saved secret: take it out of the file and choose the secret afterwards", substrate.ErrForbidden, where)
	}
	return fmt.Errorf("%w: %s: only a person chooses what uses a saved secret", substrate.ErrForbidden, where)
}

// refuseOwnersSecret holds a write or a delete of one of the owner's secrets
// to a person's own hand. The engine's own pass carries what is stored.
func (t *txn) refuseOwnersSecret(ref eref) error {
	if ref.Kind != kindSecret || !isOwnersSecret(ref.ID) || t.choosesSecrets() || t.systemDecides() {
		return nil
	}
	if t.rehomed {
		return t.refuseChoice(vocabulary.RecordPath(kindSecret, ref.ID))
	}
	return fmt.Errorf("%w: secret %q is the owner's own: only a person writes or deletes it", substrate.ErrForbidden, ref.ID)
}

// settleSavedSecrets keeps a secret property and its reference apart, so that
// writing one clears the other, and holds every reference to a secret of the
// owner's to the hand that may choose it.
func (t *txn) settleSavedSecrets(sp *applySpec) error {
	if err := t.refuseOwnersSecret(sp.ref()); err != nil {
		return err
	}
	if sp.ty.Identity == kindSecret && isOwnersSecret(sp.id) && sp.props[propSecretValueFrom] != nil {
		return fmt.Errorf("%w: secret %q is the owner's own and holds its value itself: valueFrom is for a package's secret",
			substrate.ErrValidation, sp.id)
	}
	stored := func(name string) any {
		if sp.existing == nil {
			return nil
		}
		return sp.existing.Props[name]
	}
	// A checkout credential is cleared together with the connection it was
	// reviewed for, however the environment holds it.
	if v, named := sp.props["checkoutBinding"]; sp.ty.Identity == vocabulary.KindLLMEnvironment && named && v == nil {
		for name, other := range map[string]string{"checkoutToken": "checkoutTokenFrom", "checkoutTokenFrom": "checkoutToken"} {
			v, named := sp.props[name]
			if _, both := sp.props[other]; named && v == nil && !both && stored(other) != nil {
				sp.props[other] = nil
			}
		}
	}
	for _, name := range sp.ty.PropOrder {
		from := secretFromProp(sp.ty, name)
		if from == "" {
			continue
		}
		value, _ := sp.props[name].(string)
		switch {
		case sp.props[from] != nil && value != "":
			return fmt.Errorf("%w: %s.%s: give a value or a saved secret, not both", substrate.ErrValidation, sp.ty.Identity, name)
		case sp.props[from] != nil && stored(name) != nil:
			sp.props[name] = nil
		case value != "" && stored(from) != nil:
			sp.props[from] = nil
		}
	}
	if err := t.settleHeaderReferences(sp); err != nil {
		return err
	}
	for _, name := range sortedKeys(sp.props) {
		p, ok := sp.ty.Prop(name)
		// Saying the stored reference again is no choice, except in a rehomed
		// record: the rest of such a write may say where the secret goes.
		if !ok || !holdsReference(p) || !t.rehomed && jsonEqual(stored(name), sp.props[name]) {
			continue
		}
		uses := ownersSecretsIn(sp.ty, p, sp.props[name], nil)
		for _, use := range uses {
			if err := t.admitSecretUse(sp.ty, name, use); err != nil {
				return err
			}
		}
		if len(uses) == 0 && !spendsSecret(sp.ty, p, stored(name)) {
			continue
		}
		if !t.choosesSecrets() && !t.carriesSecrets() {
			return t.refuseChoice(sp.ty.Identity + "." + name)
		}
		if err := t.keepChoice(sp, name, stored(name), uses); err != nil {
			return err
		}
	}
	return nil
}

// carriesSecrets reports whether this write is the engine's own, which moves
// what is stored and chooses nothing.
func (t *txn) carriesSecrets() bool {
	return t.systemDecides() || t.movingRecords || len(t.repointing) > 0
}

// keepChoice puts the secrets a person chose in the mark of the property that
// refers to them. A secret that the property held before, as a reference or as
// a text, is chosen only where the mark says so already: a person who writes a
// whole record back repeats what a package may have put there, and so does the
// engine. A reference that no kind reads a value through is no choice of a
// secret.
func (t *txn) keepChoice(sp *applySpec, name string, held any, uses []secretUse) error {
	marks, err := t.marksOf(sp.ref())
	if err != nil {
		return err
	}
	before := chosenSecrets(marks[name])
	var chosen []string
	for _, use := range uses {
		path := vocabulary.RecordPath(kindSecret, use.id)
		if use.pinned && (slices.Contains(before, path) || t.choosesSecrets() && !saysSecret(held, use.id)) {
			chosen = append(chosen, path)
		}
	}
	if len(chosen) == 0 {
		return nil
	}
	if sp.chosen == nil {
		sp.chosen = map[string][]string{}
	}
	slices.Sort(chosen)
	sp.chosen[name] = slices.Compact(chosen)
	return nil
}

// chosenSecrets are the owner's secrets that a mark names as chosen. A mark
// without a hand is a mapping's, and names the records its value came from.
func chosenSecrets(m mark) []string {
	if m.SetBy == "" {
		return nil
	}
	var out []string
	for _, path := range m.DerivedFrom {
		if ref, _, ok := splitReferenceValue(path); ok && ref.Kind == kindSecret && isOwnersSecret(ref.ID) {
			out = append(out, path)
		}
	}
	return out
}

// withChosenSecrets is the sources a recompute gives a mark it leaves
// standing, and beside them the secrets chosen there, which no source offers.
func withChosenSecrets(m mark, sources []string) []string {
	chosen := chosenSecrets(m)
	if len(chosen) == 0 {
		return sources
	}
	out := append(slices.Clone(sources), chosen...)
	slices.Sort(out)
	return slices.Compact(out)
}

// saysSecret reports whether a stored value holds the secret's path or its
// bare id anywhere. A write completes a bare id to the path, so a text of
// either spelling, stored before the property was a reference, comes back as
// that reference when somebody repeats it.
func saysSecret(v any, id string) bool {
	switch v := v.(type) {
	case string:
		return v == id || v == vocabulary.RecordPath(kindSecret, id)
	case []any:
		return slices.ContainsFunc(v, func(item any) bool { return saysSecret(item, id) })
	case map[string]any:
		for _, item := range v {
			if saysSecret(item, id) {
				return true
			}
		}
	}
	return false
}

// admitSigningSecret is the rule for a trigger, which names its signing
// secret in its source, as text: a new or another secret of the owner's is a
// person's to choose.
func (t *txn) admitSigningSecret(sp *applySpec, before *erow, tr *trigger) error {
	if tr.WebhookSignature == nil || !isOwnersSecret(tr.WebhookSignature.SecretRecord) || t.choosesSecrets() || t.carriesSecrets() {
		return nil
	}
	if before != nil && !sp.resurrect && !t.rehomed {
		if was, err := parseTrigger(before.ID, before.Props); err == nil && was.WebhookSignature != nil &&
			was.WebhookSignature.SecretRecord == tr.WebhookSignature.SecretRecord {
			return nil
		}
	}
	return t.refuseChoice("trigger: source.webhook.signature.secret")
}

// secretUse is one reference to a core/secret, and whether its site is
// declared for one.
type secretUse struct {
	id     string
	pinned bool
}

// spendsSecret reports whether a value of p refers to a secret in one of the
// ways ownersSecretsIn collects.
func spendsSecret(ty *vocabulary.Kind, p *vocabulary.Property, v any) bool {
	return len(ownersSecretsIn(ty, p, v, nil)) > 0
}

// ownersSecretsIn collects the references in one value of p that spend a
// secret: every one at a site pinned at core/secret, and in a kind that is
// not the substrate's own also one at any other site. Such a kind may pin the
// site later, and what a package wrote there before would then be a choice.
// The substrate's own unpinned references (a change request's target, a
// message's attachment) name a record and never spend it.
func ownersSecretsIn(ty *vocabulary.Kind, p *vocabulary.Property, v any, out []secretUse) []secretUse {
	if v == nil {
		return out
	}
	one := func(v any) {
		if p.Datatype != vocabulary.DatatypeReference {
			m, _ := v.(map[string]any)
			for _, name := range sortedKeys(m) {
				if f, ok := p.Fields[name]; ok && holdsReference(f) {
					out = ownersSecretsIn(ty, f, m[name], out)
				}
			}
			return
		}
		ref, _, ok := splitReferenceValue(v)
		if !ok || ref.Kind != kindSecret {
			return
		}
		if pinnedAtSecret(p) || ty.Source != vocabulary.SourceBuiltin && isOwnersSecret(ref.ID) {
			out = append(out, secretUse{id: ref.ID, pinned: pinnedAtSecret(p)})
		}
	}
	switch {
	case p.Keyed:
		m, _ := v.(map[string]any)
		for _, key := range sortedKeys(m) {
			one(m[key])
		}
	case p.Repeated:
		for _, item := range mcpAnySlice(v) {
			one(item)
		}
	default:
		one(v)
	}
	return out
}

// admitSecretUse holds a reference that a value is read through to a live
// secret of the owner's: a package's own secret is read by that package
// alone, and one that takes its value from another would make a chain.
func (t *txn) admitSecretUse(ty *vocabulary.Kind, name string, use secretUse) error {
	if !use.pinned {
		return nil
	}
	if !isOwnersSecret(use.id) {
		return fmt.Errorf("%w: %s.%s: secret %q belongs to a package: choose one of your own", substrate.ErrValidation, ty.Identity, name, use.id)
	}
	row, err := t.loadRow(eref{Kind: kindSecret, ID: use.id}, false)
	if err != nil {
		return err
	}
	if row == nil || row.DeletedAt != nil {
		return fmt.Errorf("%w: %s.%s: secret %q does not exist", substrate.ErrValidation, ty.Identity, name, use.id)
	}
	return nil
}

// settleHeaderReferences is the pairing for a connection's secret headers,
// which are one sealed JSON map beside a list of references: a value written
// for a header takes the place of its reference. dropReplacedHeaders is the
// other direction.
func (t *txn) settleHeaderReferences(sp *applySpec) error {
	if sp.ty.Identity != vocabulary.KindLLMMCPServer {
		return nil
	}
	written, named := sp.props[propMCPSecretHeadersFrom]
	if named {
		seen := map[string]bool{}
		for _, name := range secretHeaderNames(written) {
			if seen[name] {
				return fmt.Errorf("%w: %s: header %q is named twice", substrate.ErrValidation, propMCPSecretHeadersFrom, name)
			}
			seen[name] = true
		}
		return nil
	}
	raw, _ := sp.props[propMCPSecretHeaders].(string)
	if sp.existing == nil || raw == "" {
		return nil
	}
	var values map[string]string
	if json.Unmarshal([]byte(raw), &values) != nil {
		return nil // A carried reference, or a value the dial refuses.
	}
	given := map[string]bool{}
	for name, value := range values {
		given[http.CanonicalHeaderKey(name)] = value != ""
	}
	all := objectRows(sp.existing.Props[propMCPSecretHeadersFrom])
	var kept []any
	for _, item := range all {
		name, _ := item["name"].(string)
		if !given[http.CanonicalHeaderKey(name)] {
			kept = append(kept, item)
		}
	}
	switch {
	case len(kept) == len(all):
	case len(kept) == 0:
		sp.props[propMCPSecretHeadersFrom] = nil
	default:
		sp.props[propMCPSecretHeadersFrom] = kept
	}
	return nil
}

func secretHeaderNames(v any) []string {
	var out []string
	for _, item := range objectRows(v) {
		name, _ := item["name"].(string)
		out = append(out, http.CanonicalHeaderKey(name))
	}
	return out
}

// dropReplacedHeaders removes a header from the sealed map of a connection
// once a reference gives its value. It runs on the row that lands, after a
// connection that moved has lost what it may not carry there.
func (t *txn) dropReplacedHeaders(row *erow, accepted []string, deleted map[string]bool) ([]string, error) {
	stored := propString(row, propMCPSecretHeaders)
	names := secretHeaderNames(row.Props[propMCPSecretHeadersFrom])
	if stored == "" || len(names) == 0 || !slices.Contains(accepted, propMCPSecretHeadersFrom) {
		return accepted, nil
	}
	raw, err := t.ds.openSecretValueOn(t.ctx, t.tx, stored)
	if err != nil {
		return nil, fmt.Errorf("substrate/engine: open stored secret %s: %w", propMCPSecretHeaders, err)
	}
	var values map[string]string
	if json.Unmarshal([]byte(raw), &values) != nil {
		return accepted, nil
	}
	before := len(values)
	for name := range values {
		if slices.Contains(names, http.CanonicalHeaderKey(name)) {
			delete(values, name)
		}
	}
	if len(values) == before {
		return accepted, nil
	}
	if len(values) == 0 {
		delete(row.Props, propMCPSecretHeaders)
		deleted[propMCPSecretHeaders] = true
	} else {
		rest, err := json.Marshal(values)
		if err != nil {
			return nil, err
		}
		if row.Props[propMCPSecretHeaders], err = t.storeSecretValue(row.ref(), string(rest)); err != nil {
			return nil, err
		}
	}
	if _, err := t.exec(`DELETE FROM sealed WHERE ref = $1`, stored); err != nil {
		return nil, err
	}
	if !slices.Contains(accepted, propMCPSecretHeaders) {
		accepted = append(accepted, propMCPSecretHeaders)
	}
	return accepted, nil
}

// settlePublicKey keeps a secret's public key beside the private key it
// belongs to: a new pair brings its own, and any other value has none.
func (t *txn) settlePublicKey(row *erow, accepted []string, deleted map[string]bool) []string {
	if t.publicKey != "" {
		row.Props[propSecretPublicKey] = t.publicKey
		return append(accepted, propSecretPublicKey)
	}
	if row.Props[propSecretPublicKey] == nil ||
		!slices.Contains(accepted, propSettingValue) && !slices.Contains(accepted, propSecretValueFrom) {
		return accepted
	}
	delete(row.Props, propSecretPublicKey)
	deleted[propSecretPublicKey] = true
	return append(accepted, propSecretPublicKey)
}

// refuseSecretInUse refuses the delete of a secret that live records use,
// and names them. A package's purge takes its own secrets with the rest.
func (t *txn) refuseSecretInUse(ref eref) error {
	if ref.Kind != kindSecret || t.internal {
		return nil
	}
	rows, err := t.query(`
		SELECT DISTINCT r.src_kind, r.src FROM refs r
		JOIN records x ON x.kind = r.src_kind AND x.id = r.src
		WHERE r.dst_kind = $1 AND r.dst = $2 AND x.deleted_at IS NULL ORDER BY 1, 2`, ref.Kind, ref.ID)
	if err != nil {
		return err
	}
	var from []eref
	for rows.Next() {
		var r eref
		if err := rows.Scan(&r.Kind, &r.ID); err != nil {
			_ = rows.Close()
			return err
		}
		from = append(from, r)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	var users []string
	add := func(row *erow) {
		name := vocabulary.RecordPath(row.Kind, row.ID)
		if row.Title != "" && row.Title != row.ID {
			name = fmt.Sprintf("%s (%s)", row.Title, name)
		}
		users = append(users, name)
	}
	for _, r := range from {
		row, err := t.loadRow(r, false)
		if err != nil {
			return err
		}
		ty, ok := t.declarations().ByIdentity(r.Kind)
		if row == nil || !ok {
			continue
		}
		for _, name := range ty.PropOrder {
			p := ty.Props[name]
			if holdsReference(p) && slices.ContainsFunc(ownersSecretsIn(ty, p, row.Props[name], nil), func(u secretUse) bool {
				return u.pinned && u.id == ref.ID
			}) {
				add(row)
				break
			}
		}
	}
	// A trigger names its signing secret in its source, as text.
	triggers, err := t.ds.liveRowsOn(t.ctx, t.tx, typeTrigger)
	if err != nil {
		return err
	}
	for _, row := range triggers {
		if tr, err := parseTrigger(row.ID, row.Props); err == nil && tr.WebhookSignature != nil && tr.WebhookSignature.SecretRecord == ref.ID {
			add(row)
		}
	}
	if len(users) == 0 {
		return nil
	}
	return fmt.Errorf("%w: secret %q is in use by %s: choose another secret there first",
		substrate.ErrConflict, ref.ID, strings.Join(users, ", "))
}

// --- making one ----------------------------------------------------------------

func checkSavedSecretName(id string) error {
	if !savedSecretName.MatchString(id) {
		return fmt.Errorf("%w: secret: a name of 1 to 63 lowercase letters, digits and dashes that starts with a letter or a digit", substrate.ErrValidation)
	}
	return nil
}

// refuseSecretMaking is the hand both routes below are held to before they
// read anything.
func (t *txn) refuseSecretMaking() error {
	if !t.choosesSecrets() {
		return fmt.Errorf("%w: only a person makes a saved secret", substrate.ErrForbidden)
	}
	return nil
}

// putSavedSecret writes one of the owner's secrets, which must not exist.
func (t *txn) putSavedSecret(id, value, displayName string) (*substrate.Record, error) {
	props := map[string]any{propSettingValue: value}
	if displayName != "" {
		props[propSettingDisplayName] = displayName
	}
	return t.put(substrate.PutInput{Kind: kindSecret, ID: id, Properties: props})
}

// MoveSecret makes a value that a record holds one of the owner's secrets,
// and leaves the record a reference to it. The value and where it goes stay
// the same, so consent given to a connection stands.
func (ds *dataset) MoveSecret(ctx context.Context, actor substrate.Actor, in substrate.SecretMove) (*substrate.Record, error) {
	if err := checkSavedSecretName(in.Secret); err != nil {
		return nil, err
	}
	var out *substrate.Record
	err := ds.inTx(ctx, actor, false, func(t *txn) error {
		if err := t.lockRegistryDepShared(); err != nil {
			return err
		}
		if err := t.refuseSecretMaking(); err != nil {
			return err
		}
		ty, err := t.resolveType(in.Kind)
		if err != nil {
			return err
		}
		ref, err := t.lockCanonical(eref{Kind: ty.Identity, ID: in.ID})
		if err != nil {
			return err
		}
		row, err := t.loadRow(ref, true)
		if err != nil {
			return err
		}
		if err := t.hideUnmatched(ty, ref, row); err != nil {
			return err
		}
		if row == nil || row.DeletedAt != nil {
			return fmt.Errorf("%w: record %s", substrate.ErrNotFound, in.ID)
		}
		value, update, err := t.secretToMove(ty, row, in)
		if err != nil {
			return err
		}
		saved, err := t.loadRow(eref{Kind: kindSecret, ID: in.Secret}, true)
		if err != nil {
			return err
		}
		if saved != nil && saved.DeletedAt == nil {
			held, err := ds.openSecretValueOn(ctx, t.tx, propString(saved, propSettingValue))
			if err != nil {
				return fmt.Errorf("secret %q: %w", in.Secret, err)
			}
			if subtle.ConstantTimeCompare([]byte(held), []byte(value)) != 1 {
				return fmt.Errorf("%w: secret %q exists and holds another value: choose another name", substrate.ErrConflict, in.Secret)
			}
		} else if _, err := t.putSavedSecret(in.Secret, value, in.DisplayName); err != nil {
			return err
		}
		t.movingSecret = true
		_, err = t.patch(ref, substrate.PatchInput{Properties: update})
		t.movingSecret = false
		if err != nil {
			return err
		}
		out, err = t.recordOf(eref{Kind: kindSecret, ID: in.Secret})
		return err
	})
	return out, err
}

// secretToMove opens what in names and answers it with the change that puts a
// reference in its place.
func (t *txn) secretToMove(ty *vocabulary.Kind, row *erow, in substrate.SecretMove) (string, map[string]any, error) {
	path := vocabulary.RecordPath(kindSecret, in.Secret)
	where := vocabulary.RecordPath(row.Kind, row.ID) + " " + in.Property
	stored := propString(row, in.Property)
	headers := ty.Identity == vocabulary.KindLLMMCPServer && in.Property == propMCPSecretHeaders
	from := secretFromProp(ty, in.Property)
	switch {
	case headers && in.Header == "":
		return "", nil, fmt.Errorf("%w: header: say which header of %s to move", substrate.ErrValidation, where)
	case !headers && in.Header != "":
		return "", nil, fmt.Errorf("%w: header is for %s of a connection", substrate.ErrValidation, propMCPSecretHeaders)
	case !headers && from == "":
		return "", nil, fmt.Errorf("%w: property: %s.%s does not take a saved secret", substrate.ErrValidation, ty.Identity, in.Property)
	}
	value, err := t.ds.openSecretValueOn(t.ctx, t.tx, stored)
	if err != nil {
		return "", nil, fmt.Errorf("%s: %w", where, err)
	}
	if !headers {
		if value == "" {
			return "", nil, fmt.Errorf("%w: %s holds no value to move", substrate.ErrValidation, where)
		}
		return value, map[string]any{from: path}, nil
	}
	var values map[string]string
	if value != "" && json.Unmarshal([]byte(value), &values) != nil {
		return "", nil, fmt.Errorf("%w: %s is not a map of headers", substrate.ErrValidation, where)
	}
	for name, value := range values {
		if value == "" || http.CanonicalHeaderKey(name) != http.CanonicalHeaderKey(in.Header) {
			continue
		}
		list := slices.Clone(mcpAnySlice(row.Props[propMCPSecretHeadersFrom]))
		return value, map[string]any{propMCPSecretHeadersFrom: append(list, map[string]any{"name": name, "secret": path})}, nil
	}
	return "", nil, fmt.Errorf("%w: %s holds no value for header %q", substrate.ErrValidation, where, in.Header)
}

// CreateSSHKey makes an ed25519 key pair whose private half is one of the
// owner's secrets. The private half is in no answer: the record carries the
// public one, as a line for authorized_keys.
func (ds *dataset) CreateSSHKey(ctx context.Context, actor substrate.Actor, in substrate.SSHKeyCreate) (*substrate.Record, error) {
	if err := checkSavedSecretName(in.Secret); err != nil {
		return nil, err
	}
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		return nil, err
	}
	comment := "substrate-" + in.Secret
	block, err := ssh.MarshalPrivateKey(private, comment)
	if err != nil {
		return nil, err
	}
	line, err := ssh.NewPublicKey(public)
	if err != nil {
		return nil, err
	}
	var out *substrate.Record
	err = ds.inTx(ctx, actor, false, func(t *txn) error {
		if err := t.lockRegistryDepShared(); err != nil {
			return err
		}
		if err := t.refuseSecretMaking(); err != nil {
			return err
		}
		saved, err := t.loadRow(eref{Kind: kindSecret, ID: in.Secret}, true)
		if err != nil {
			return err
		}
		if saved != nil && saved.DeletedAt == nil {
			return fmt.Errorf("%w: secret %q exists: choose another name", substrate.ErrConflict, in.Secret)
		}
		t.publicKey = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(line))) + " " + comment
		out, err = t.putSavedSecret(in.Secret, string(pem.EncodeToMemory(block)), in.DisplayName)
		t.publicKey = ""
		return err
	})
	return out, err
}
