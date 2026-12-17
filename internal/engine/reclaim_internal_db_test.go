package engine

import (
	"errors"
	"testing"

	"github.com/geoah/substrate/internal/testdb"
)

func TestVacuumMigrationPreservesTableSettingsAndReclaimRequiresTheSameRelease(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := rawDBOf(t, testdb.NewSchema(t))
	if err := ensureRoles(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := migrateThrough(ctx, db, 33); err != nil {
		t.Fatal(err)
	}
	for _, apply := range []bool{false, true} {
		if _, err := ReclaimDatabase(ctx, db, "", apply, nil); !errors.Is(err, ErrDatabaseOlder) {
			t.Fatalf("reclaim with a pending migration (apply=%v): %v", apply, err)
		}
	}
	if _, err := db.ExecContext(ctx, `ALTER TABLE refs SET (autovacuum_vacuum_scale_factor = 0.01)`); err != nil {
		t.Fatal(err)
	}
	if err := migrateThrough(ctx, db, 34); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"changelog", "records", "property_marks", "refs"} {
		var ok bool
		if err := db.QueryRowContext(ctx, `
			WITH base AS (SELECT current_setting('autovacuum_vacuum_scale_factor')::numeric AS factor)
			SELECT coalesce((
				SELECT option_value::numeric FROM pg_class, pg_options_to_table(reloptions)
				WHERE oid = $1::text::regclass AND option_name = 'autovacuum_vacuum_scale_factor'
			), factor) = CASE WHEN $1::text = 'refs' THEN 0.01 ELSE least(factor, 0.05) END FROM base`, table).Scan(&ok); err != nil || !ok {
			t.Fatalf("unexpected vacuum scale factor on %s: %v", table, err)
		}
	}
	// An unrelated refs in front of this migrated database must never
	// inherit its migration version or be rewritten under its leases.
	var migrated string
	if err := db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&migrated); err != nil {
		t.Fatal(err)
	}
	other := rawDBOf(t, testdb.NewSchema(t))
	var first string
	if err := other.QueryRowContext(ctx, "SELECT current_schema()").Scan(&first); err != nil {
		t.Fatal(err)
	}
	if _, err := other.ExecContext(ctx, "CREATE TABLE refs (id int)"); err != nil {
		t.Fatal(err)
	}
	mixed := rawDBOf(t, testdb.WithSearchPath(testdb.DSN(t), first+","+migrated))
	for _, apply := range []bool{false, true} {
		if _, err := ReclaimDatabase(ctx, mixed, "refs", apply, nil); !errors.Is(err, ErrDatabaseOlder) {
			t.Fatalf("reclaim across schemas (apply=%v): %v", apply, err)
		}
	}
}
