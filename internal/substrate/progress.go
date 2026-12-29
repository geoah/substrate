package substrate

import "time"

// DeclarationProgress is what the server does about a repository's
// declarations right now: the apply under way, and the indexes that are still
// to be built for the kinds the repository declares. An apply never waits for
// an index, so either is there without the other.
type DeclarationProgress struct {
	// Apply is the vocabulary batch the repository runs, absent while none
	// does. One runs at a time: a batch that waits its turn reads the one
	// ahead of it here.
	Apply *ApplyProgress `json:"apply,omitempty"`
	// Indexes is absent when nothing is to be built and nothing failed.
	Indexes *IndexProgress `json:"indexes,omitempty"`
}

// ApplyProgress is where a vocabulary batch stands.
type ApplyProgress struct {
	// Step says what the batch does, for a person to read.
	Step      string    `json:"step"`
	StartedAt time.Time `json:"startedAt"`
	// WaitingFor is the transaction the batch waits for, absent while it
	// waits for none.
	WaitingFor *SessionWait `json:"waitingFor,omitempty"`
}

// IndexProgress is the indexes the server still builds for a repository's
// declarations. A read answers the same without them, slower.
type IndexProgress struct {
	// Pending is how many indexes this repository's records are worth and
	// the database lacks, counted when asked and without those in Failed, and
	// Kinds which kinds those are for.
	Pending int      `json:"pending"`
	Kinds   []string `json:"kinds,omitempty"`
	// Building is the index the server builds now, absent between two.
	Building *IndexBuild `json:"building,omitempty"`
	// Failed is the indexes of this repository's kinds the server could not
	// build. Reads go on without them, and so do the other indexes.
	Failed []IndexFailure `json:"failed,omitempty"`
}

// IndexFailure is an index the server could not build.
type IndexFailure struct {
	Kind string `json:"kind"`
	// Properties is what the index is on, as the declaration spells it.
	Properties string `json:"properties"`
	Reason     string `json:"reason"`
	// RetryAt is when the server tries again, absent for a declaration it
	// can never build.
	RetryAt *time.Time `json:"retryAt,omitempty"`
}

// IndexBuild is one index being built. The server builds for all its
// repositories one index at a time, so Number and Of count them all, and Kind
// is absent where the index is for a kind this repository does not declare.
type IndexBuild struct {
	Kind       string       `json:"kind,omitempty"`
	Number     int          `json:"number"`
	Of         int          `json:"of"`
	StartedAt  time.Time    `json:"startedAt"`
	WaitingFor *SessionWait `json:"waitingFor,omitempty"`
}

// SessionWait is a transaction in the database that something waits for.
type SessionWait struct {
	// Application is the name its connection gave the database, and what sort
	// of process it is where it gave none.
	Application string `json:"application"`
	// Since is when it began, absent where the server may not see that.
	Since *time.Time `json:"since,omitempty"`
	// Writes says it has written; else it only reads.
	Writes bool `json:"writes,omitempty"`
}
