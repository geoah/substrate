package substrate

// PutInput is the one create/upsert mutation's input. ID is the writer's own
// key — supply it and the put is a primary-key upsert, which is what makes a
// re-sync free; omit it and the server assigns a random one. A type some
// mapping points at is always server-assigned, so an id there is refused
// .
type PutInput struct {
	// Kind is omitted when empty: a REST body never needs it, the collection
	// path names the kind and the handler overwrites whatever the body said.
	Kind string `json:"kind,omitempty"`
	ID   string `json:"id,omitempty"`

	// Properties carries everything authored — `title`, `body` and the
	// temporal properties among the declared ones. A state property may name
	// only the state creations are born into; transitions happen through
	// Patch.
	Properties  map[string]any `json:"properties,omitempty"`
	Labels      map[string]any `json:"labels,omitempty"`
	Annotations map[string]any `json:"annotations,omitempty"`

	IfVersion *int64 `json:"ifVersion,omitempty"`

	// Rehomed says that the record comes from a file somebody else wrote, which
	// the caller applies under a name of their own (`substratectl apply --as`).
	// The write is the caller's, and it chooses none of their saved secrets
	// (decision 0360).
	Rehomed bool `json:"rehomed,omitempty"`
}

// PatchInput mutates in place. Maps merge key-wise (a null value deletes
// the key); nil fields are untouched. A state property named in Properties
// is a machine transition; anyone may perform any declared
// transition.
type PatchInput struct {
	Properties  map[string]any `json:"properties,omitempty"`
	Labels      map[string]any `json:"labels,omitempty"`
	Annotations map[string]any `json:"annotations,omitempty"`

	AddFinalizers    []string `json:"addFinalizers,omitempty"`
	RemoveFinalizers []string `json:"removeFinalizers,omitempty"`

	IfVersion *int64 `json:"ifVersion,omitempty"`
}

// DeleteInput is a delete's options. IfVersion holds the tombstone to the
// version the caller read: a record edited since fails the whole delete with
// ErrConflict and stays live, as a put or patch under IfVersion would. Nil
// checks nothing. A delete addressed through a former id compares the
// canonical record, because that is the row the tombstone lands on.
//
// Purge collects the record now instead of at the sweep: the tombstone lands
// if the record was live, then the row is hard-deleted as the garbage
// collector would, so the next put at the id creates a fresh record that
// resolves its subject again when the put leaves the subject slot out
// (decision 0122). A record a finalizer holds is
// refused with ErrConflict and nothing changes. A purge addressed through a
// former id is refused with ErrConflict naming the canonical id, and a
// declaration record is refused with ErrValidation.
type DeleteInput struct {
	IfVersion *int64 `json:"ifVersion,omitempty"`
	Purge     bool   `json:"purge,omitempty"`
}

// MergeInput names the two records a merge joins: identity is the (kind, id)
// pair, so the one kind travels beside both ids. WinnerVersion and
// LoserVersion each hold one participant to the version the caller read;
// either alone is a precondition on that record only, and a mismatch fails
// the whole merge with ErrConflict before anything moves.
type MergeInput struct {
	Kind   string `json:"kind"`
	Winner string `json:"winner"`
	Loser  string `json:"loser"`

	WinnerVersion *int64 `json:"winnerVersion,omitempty"`
	LoserVersion  *int64 `json:"loserVersion,omitempty"`
}

// SecretMove names a value that a record holds in a secret property, and the
// secret of the owner's that takes it over. Header picks one of a
// connection's secret headers, which one property holds together.
type SecretMove struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Property string `json:"property"`
	Header   string `json:"header,omitempty"`

	Secret      string `json:"secret"`
	DisplayName string `json:"displayName,omitempty"`
}

// SSHKeyCreate names the secret of the owner's that a new key pair makes.
type SSHKeyCreate struct {
	Secret      string `json:"secret"`
	DisplayName string `json:"displayName,omitempty"`
}

// SplitInput names the recordmerge record a split reverses. IfVersion holds
// the split to that record's version, not the pair's: the winner and the
// loser change with every edit after the merge, and a split reverts the merge
// alone, leaving those edits where they are.
type SplitInput struct {
	Merge string `json:"merge"`

	IfVersion *int64 `json:"ifVersion,omitempty"`
}
