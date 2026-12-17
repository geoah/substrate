package commands

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	// The engine's Postgres driver. substratectl's operator hat opens the same
	// database the server does, so it registers the same `pgx` driver name —
	// once, because a Go package initializes once however many times it is
	// imported.
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/geoah/substrate/internal/blobbytes"
	"github.com/geoah/substrate/internal/config"
	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// THE OPERATOR HAT — on the box, through the database, never over HTTP.
//
// There is no admin user; the operator acts through `substratectl` on the box.
// So these commands take a DSN rather than a token: nothing reachable from the
// network resets an account or rebuilds a fold, and there is no privileged
// HTTP surface for a leaked token to find.
//
// THE REGISTRY IS DELIBERATELY EMPTY. The engine opens with the shipped
// vocabulary tree so that CREATING a repository seeds it and OPENING one
// appends whatever a newer binary added. substratectl does neither: it opens with an
// empty registry, which makes the boot-time upgrade a no-op by construction
// (engine/seed.go: no shipped authorities, nothing to write). An operator
// command must not quietly re-vocabulary somebody's repository because substratectl
// was built from a different commit than the server — the server's own boot is
// where that belongs. Every repository still reads its own kinds from its own
// rows, which is where they live.

// dsnEnv names the environment the server reads its database from
// (internal/config: DATABASE_URL). substratectl reads the same variable so that an
// operator on the box needs no second configuration.
const dsnEnv = "DATABASE_URL"

// dataRootEnv names the data root the server keeps every repository's
// directory under (internal/config: SUBSTRATE_DATA_ROOT).
const dataRootEnv = "SUBSTRATE_DATA_ROOT"

// credentialKeyEnv seals the sealed store. `user reset` WRITES sealed material,
// so substratectl must hold the same key the server runs with or the new rows land
// unsealed — readable, but not protected.
const credentialKeyEnv = "SUBSTRATE_CREDENTIAL_KEY"

// dsn resolves the operator database URL. Absent, every operator command
// refuses before it touches anything.
func (a *app) dsn() (string, error) {
	if a.dsnFlag != "" {
		return a.dsnFlag, nil
	}
	if v := firstEnv(dsnEnv, "SUBSTRATE_DATABASE_URL"); v != "" {
		return v, nil
	}
	return "", fmt.Errorf("no database URL: pass --dsn or set %s — the operator commands act on the box's Postgres directly, never over HTTP", dsnEnv)
}

// openEngineReadOnly opens the engine BESIDE a running server
// (engine.WithDirectoryReadOnly): no schema or repository migration, no boot
// check, no changelog writer, every changelog write refused. It is what
// `repository verify` and `reembed` ride, because both must be safe against a
// live server and neither appends to a repository. A substratectl whose
// migrations differ from the database's refuses: newer, because applying them
// would close the running server's rollback (engine.ErrDatabaseOlder); older,
// as the server's boot refuses (engine.ErrDatabaseNewer). Whatever credential
// key the environment holds is used; its absence is not fatal here, since
// nothing sealed is written.
func (a *app) openEngineReadOnly(ctx context.Context) (engine.Operator, error) {
	return a.openEngineWithKey(ctx, os.Getenv(credentialKeyEnv), true)
}

// openEngineExclusive opens the engine the way the server does, as the data
// root's one writer: the boot check runs and a dataset opens a changelog
// writer. It is for a command that rewrites a repository (rebuild) and it
// REFUSES beside a running server, because the server's writer holds the
// repository's lock (engine.ErrChangelogLocked). The credential key is
// optional: a rebuild re-links sealed material and never opens it.
func (a *app) openEngineExclusive(ctx context.Context) (engine.Operator, error) {
	return a.openEngineWithKey(ctx, os.Getenv(credentialKeyEnv), false)
}

// openEngineWrite requires the server key before opening as a writer.
// Opening can migrate the database even if the command would later fail
// to unseal a repository.
func (a *app) openEngineWrite(ctx context.Context, extra ...engine.Option) (engine.Operator, error) {
	credKey := os.Getenv(credentialKeyEnv)
	if credKey == "" {
		return nil, fmt.Errorf(
			"refusing: set %s to the key the server runs with; this command opens sealed material under it",
			credentialKeyEnv)
	}
	return a.openEngineWithKey(ctx, credKey, false, extra...)
}

// openEngineSignIn opens the substrate engine for the write that touches no
// repository, a person's sign-in (user reset, decision 0274): beside a
// running server, as openEngineReadOnly does, since no directory is written.
// The credential key is REQUIRED, with no escape: the new password hash and
// seed are sealed under it, and a keyless engine would seal them under a
// plain-marked wrap the server later accepts. The refusal is here, before a
// password is typed, rather than at the write.
func (a *app) openEngineSignIn(ctx context.Context) (engine.Operator, error) {
	credKey := os.Getenv(credentialKeyEnv)
	if credKey == "" {
		return nil, fmt.Errorf(
			"refusing to reset: set %s to the key the server runs with. The reset seals the new factors under it, and without the key they would land under a plain-marked wrap",
			credentialKeyEnv)
	}
	return a.openEngineWithKey(ctx, credKey, true)
}

// openEngineWithKey is the shared opener the three hats route through.
func (a *app) openEngineWithKey(ctx context.Context, credKey string, readOnly bool, extra ...engine.Option) (engine.Operator, error) {
	// A present key must be key material of the right shape, or the engine
	// refuses to open under it. Report that here, before the DSN, rather than
	// wrapped in an open error. An absent key is the read hat's keyless case
	// (rebuild), left to the engine.
	if credKey != "" {
		if err := config.ValidateCredentialKey(credKey); err != nil {
			return nil, err
		}
	}
	dsn, err := a.dsn()
	if err != nil {
		return nil, err
	}
	// The data root the server runs with, from the same variable: every
	// repository's files live under it, and the engine refuses to open
	// without one.
	data, err := config.LoadData()
	if err != nil {
		return nil, err
	}
	// The blob store the server runs with, off the same data root:
	// `repository verify` reads every stored blob's bytes.
	store, err := blobbytes.NewFS(data.Root)
	if err != nil {
		return nil, err
	}
	// The archive the server writes, from the same variables: `repository
	// verify` holds it to the table, and a command that opens as the
	// repositories' writer restores from it as the server's boot does. An
	// operator process runs no archive pass.
	archived, err := config.LoadArchive()
	if err != nil {
		return nil, err
	}
	archiveStore, err := archived.Store(data.Root)
	if err != nil {
		return nil, err
	}
	// The engine logs its boot at info; an operator command's output is its
	// own report, so only warnings and worse reach stderr, plus the progress
	// lines a long walk (verify, rebuild) prints every thirty
	// seconds, which are what tells the person waiting that it is moving.
	log := slog.New(operatorHandler{slog.NewTextHandler(a.errOut, &slog.HandlerOptions{Level: slog.LevelInfo})})
	opts := []engine.Option{
		engine.WithRegistry(vocabulary.NewRegistry()),
		engine.WithDataRoot(data.Root),
		engine.WithCredentialKey(credKey),
		engine.WithBlobStore(store),
		engine.WithLogger(log),
	}
	opts = append(opts, engine.WithArchive(archiveStore))
	opts = append(opts, extra...)
	// The repositories the operator accepted restoring without their secrets,
	// read as the server reads them: a command that opens as the writer
	// restores and takes archives as the server's start does, and a listing
	// the server honors must not be refused here.
	listed, err := config.LoadImportWithoutSecrets()
	if err != nil {
		return nil, err
	}
	if len(listed) > 0 {
		opts = append(opts, engine.WithImportWithoutSecrets(listed...))
	}
	if readOnly {
		opts = append(opts, engine.WithDirectoryReadOnly())
	}
	svc, err := engine.OpenOperator(ctx, dsn, opts...)
	if err != nil {
		return nil, lockHint(fmt.Errorf("open the substrate database: %w", err))
	}
	return svc, nil
}

// operatorHandler passes warnings and worse and the engine's progress lines
// (engine.IsProgress), and drops the rest of its info: the boot check and
// the directory outcome, which an operator command's own report covers.
type operatorHandler struct{ slog.Handler }

func (h operatorHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level < slog.LevelWarn && !engine.IsProgress(r) {
		return nil
	}
	return h.Handler.Handle(ctx, r)
}

func (h operatorHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return operatorHandler{h.Handler.WithAttrs(attrs)}
}

func (h operatorHandler) WithGroup(name string) slog.Handler {
	return operatorHandler{h.Handler.WithGroup(name)}
}

// lockHint says what a writer-lease refusal means to the person at the
// terminal: the server is running, and this command needs it stopped, while
// the read-only commands do not. The database's writer lease
// (engine.ErrRepositoryHasAnotherWriter) is the one exclusion left.
func lockHint(err error) error {
	if err == nil || !errors.Is(err, engine.ErrRepositoryHasAnotherWriter) {
		return err
	}
	return fmt.Errorf("%w\n(a server is running against this database: `repository inspect` and `repository verify` run beside it; `repository rebuild` and `repository rotate-generation` need it stopped first)", err)
}

// controlPlane opens a plain connection for the ONE control-plane table
// (`repositories`). It carries no repository setting and needs none: the table
// is outside row level security by design — it is the ledger that says which
// repositories exist.
func (a *app) controlPlane() (*sql.DB, error) {
	dsn, err := a.dsn()
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("open the substrate database: %w", err)
	}
	return db, nil
}

// repositoryRow is the control plane, whole: the user IS this row.
type repositoryRow struct {
	ID        string
	Authority string
	CreatedAt time.Time
	// DEKKeyID names the host key the repository's DEK is wrapped under, and
	// is empty under no key. PlainWrap says the wrap is plain-marked, written
	// by a keyless host, so no key protects it (decision record 0059).
	DEKKeyID  string
	HasDEK    bool
	PlainWrap bool
	// ArchivedSeq, ArchivedAt and ArchiveStore are the mark the server's
	// last archive pass left on the row (decision 0262): the seq its archive
	// holds every line up to, when, and in which store. ArchivedAt is zero
	// before the first pass. ArchiveMissing is how many blobs the records at
	// that seq hold whose bytes the archive lacks, because the server had
	// lost them.
	ArchivedSeq    int64
	ArchivedAt     time.Time
	ArchiveStore   string
	ArchiveMissing int
}

// repositoryRowColumns is the column list scanRepositoryRow reads, in order.
// The wrap's first byte is its framing; 112 is 'p', the plain marker.
const repositoryRowColumns = `id, authority, created_at, dek_key_id,
	dek IS NOT NULL, dek IS NOT NULL AND get_byte(dek, 0) = 112,
	archived_seq, archived_at, archive_store, archive_missing`

func scanRepositoryRow(scan func(dest ...any) error) (repositoryRow, error) {
	var r repositoryRow
	var keyID, store sql.NullString
	var archivedAt sql.NullTime
	if err := scan(&r.ID, &r.Authority, &r.CreatedAt, &keyID, &r.HasDEK, &r.PlainWrap,
		&r.ArchivedSeq, &archivedAt, &store, &r.ArchiveMissing); err != nil {
		return repositoryRow{}, err
	}
	r.DEKKeyID, r.ArchiveStore = keyID.String, store.String
	if archivedAt.Valid {
		r.ArchivedAt = archivedAt.Time.UTC()
	}
	r.CreatedAt = r.CreatedAt.UTC()
	return r, nil
}

func listRepositoryRows(ctx context.Context, db *sql.DB) ([]repositoryRow, error) {
	rows, err := db.QueryContext(ctx,
		`SELECT `+repositoryRowColumns+` FROM repositories ORDER BY created_at, id`)
	if err != nil {
		return nil, controlPlaneError(err)
	}
	defer func() { _ = rows.Close() }()
	var out []repositoryRow
	for rows.Next() {
		r, err := scanRepositoryRow(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// repositorySignIns are the names of the people who may open each repository,
// by repository id.
func repositorySignIns(ctx context.Context, db *sql.DB) (map[string][]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT l.repository_id, i.name FROM identity_repositories l
		JOIN identities i ON i.id = l.identity ORDER BY i.name`)
	if err != nil {
		return nil, controlPlaneError(err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]string{}
	for rows.Next() {
		var repository, name string
		if err := rows.Scan(&repository, &name); err != nil {
			return nil, err
		}
		out[repository] = append(out[repository], name)
	}
	return out, rows.Err()
}

// repositoryRowByID finds a repository by its id or by a name it answers to,
// current or former (engine.RepositoryIDByName), which never look alike: an
// id holds no dot (decision 0261).
func repositoryRowByID(ctx context.Context, db *sql.DB, repository string) (repositoryRow, error) {
	id := repository
	if !vocabulary.ValidRepositoryID(repository) {
		var err error
		if id, err = engine.RepositoryIDByName(ctx, db, repository); errors.Is(err, substrate.ErrNotFound) {
			return repositoryRow{}, fmt.Errorf("no repository %q on this substrate", repository)
		} else if err != nil {
			return repositoryRow{}, controlPlaneError(err)
		}
	}
	r, err := scanRepositoryRow(db.QueryRowContext(ctx,
		`SELECT `+repositoryRowColumns+` FROM repositories WHERE id = $1`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return repositoryRow{}, fmt.Errorf("no repository %q on this substrate", repository)
	}
	if err != nil {
		return repositoryRow{}, controlPlaneError(err)
	}
	return r, nil
}

// describeKeys renders what the row records about the repository's keys
// (decision record 0059): the host key its DEK is wrapped under. Every sealed
// payload is under that DEK, so there is nothing else to say about the store.
func describeKeys(r repositoryRow) string {
	switch {
	case !r.HasDEK:
		return "NO DEK: nothing can open this repository's sealed store"
	case r.PlainWrap:
		return "PLAIN wrap, written by a keyless host: no key protects the DEK"
	case r.DEKKeyID != "":
		return "wrapped under host key " + r.DEKKeyID
	}
	return "wrapped under an unnamed host key"
}

// controlPlaneError names the one failure an operator will actually hit: a DSN
// pointing at a database no substrate has ever opened.
func controlPlaneError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w\n(if this database has never run a substrate, there is no control-plane table to read)", err)
}

// openScoped opens a pool pinned to one repository, exactly as a dataset's is:
// the connection carries the repository setting the row level security
// policies key on, and it ASSUMES substrate_app — because FORCE ROW LEVEL
// SECURITY does not bind a SUPERUSER, and an operator's DSN is very often
// exactly that. Without the role, `repository inspect` on a superuser DSN would
// silently count every repository's rows and report them as one user's.
//
// So this REFUSES rather than silently summing: it requires the role and
// confirms the connection actually assumes it (and is not a superuser slipping
// past). An isolated read that cannot be isolated is an error, not a warning.
func (a *app) openScoped(ctx context.Context, repository string) (*sql.DB, error) {
	dsn, err := a.dsn()
	if err != nil {
		return nil, err
	}
	scoped, err := engine.OpenScopedDB(dsn, repository, engine.RoleApp)
	if err != nil {
		return nil, err
	}
	if err := assertScopedAppPrincipal(ctx, scoped); err != nil {
		_ = scoped.Close()
		return nil, fmt.Errorf(
			"cannot assume the %s role for an isolated read (%w)\ninspect must not sum every repository as the DSN's own user — ensure the substrate roles exist and this DSN may SET ROLE %s",
			engine.RoleApp, err, engine.RoleApp)
	}
	return scoped, nil
}

// assertScopedAppPrincipal confirms the scoped connection runs as substrate_app
// and is not a superuser, so the row level security policies actually bind it.
func assertScopedAppPrincipal(ctx context.Context, db *sql.DB) error {
	var user, isSuper string
	if err := db.QueryRowContext(ctx,
		`SELECT current_user, current_setting('is_superuser')`).Scan(&user, &isSuper); err != nil {
		return err
	}
	if user != engine.RoleApp {
		return fmt.Errorf("effective principal is %q, not %s", user, engine.RoleApp)
	}
	if isSuper == "on" {
		return fmt.Errorf("effective principal %q is a superuser", user)
	}
	return nil
}
