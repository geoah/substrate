package engine

import (
	"context"

	"github.com/geoah/substrate/internal/substrate"
)

// Operator is the engine as substratectl holds it: the service plus the
// operator hat's methods. Those methods are off substrate.Service on purpose,
// so nothing reachable from the network can call them; only OpenOperator
// hands them out. The assertion below fails the build if *service drifts from
// a signature substratectl calls.
type Operator interface {
	substrate.Service
	// ResetUser replaces an identity's password and TOTP seed, or gives a
	// repository no identity may open one, named createAs (auth.go).
	ResetUser(ctx context.Context, name, newPassword, createAs string) (substrate.TOTPEnrollment, error)
	// QuarantineAccess invalidates all sign-ins and tokens on an offline
	// recovery copy, before the operator resets any one person.
	QuarantineAccess(ctx context.Context) (QuarantineReport, error)
	// AddPerson lets an identity open a repository, holding roles: a person
	// actor of theirs there, then the server's index of it (people.go). On
	// the network an admin writes the actor (admindoor.go).
	AddPerson(ctx context.Context, identityName, repository string, roles ...string) error
	// SetPersonRoles replaces the roles a person of a repository holds, and
	// refuses to leave the repository without an admin (people.go), as an
	// admin's patch of the actor does on the network.
	SetPersonRoles(ctx context.Context, identityName, repository string, roles ...string) error
	// PutRole writes a role the repository holds beside the three that
	// ship, its rules' wheres among them (rolewhere.go), as an admin's put
	// of the role record does on the network.
	PutRole(ctx context.Context, repository, id, name, description string, rules []substrate.RoleRule) error
	// RebuildRepository replays a repository's changelog into its fold
	// (rebuild.go).
	RebuildRepository(ctx context.Context, repository string) (RebuildReport, error)
	// CompactionStatus is where a repository's compaction stands
	// (compactpass.go).
	CompactionStatus(ctx context.Context, repository string) (CompactionStatus, error)
	// HistoryByKind measures a repository's history by kind (compactpass.go).
	HistoryByKind(ctx context.Context, repository string) ([]HistoryKind, error)
	// ApplyRetention skips pacing and the overall deadline. Pending
	// erasures still get their usual 30 seconds before kind compaction.
	ApplyRetention(ctx context.Context, repository string) (CompactionPassReport, error)
	// CompactRepository replaces each record's history up to a seq with one
	// state entry (compact.go).
	CompactRepository(ctx context.Context, repository string, upTo int64) (CompactReport, error)
	// VerifyRepository checks a repository's files against its fold
	// (verify.go).
	VerifyRepository(ctx context.Context, repository string) (VerifyReport, error)
	// VerifyRepositoryWith is VerifyRepository with its options
	// (verify.go).
	VerifyRepositoryWith(ctx context.Context, repository string, opts VerifyOptions) (VerifyReport, error)
	// RotateHistoryGeneration mints a new history generation
	// (historygeneration.go).
	RotateHistoryGeneration(ctx context.Context, repository string) (RotateReport, error)
	// ReindexObserved queues the background re-derivation of a repository's
	// observed index, of the kinds `only` names or of all (observedreindex.go).
	ReindexObserved(ctx context.Context, repository string, only ...string) (ReindexReport, error)
	// ReindexReferences is the same for the index a filter on a reference, and
	// a read of what points at a record, is answered from.
	ReindexReferences(ctx context.Context, repository string, only ...string) (ReindexReport, error)
	// ArchiveReport, ResolveArchive, RemoveArchive and ImportArchive are the
	// operator's hand in the archive (archiveops.go).
	ArchiveReport(ctx context.Context, repository string) (ArchiveReport, error)
	ResolveArchive(ctx context.Context, repository string, keepDatabase bool) (ArchiveResolution, error)
	RemoveArchive(ctx context.Context, repository, archiveID string) (int, error)
	ImportArchive(ctx context.Context, repository, archiveID, name string) (Repository, error)
}

var _ Operator = (*service)(nil)
