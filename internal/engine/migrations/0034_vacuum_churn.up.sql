-- A sync replaces rows in the fold and a compaction retires changelog
-- entries. Make their old pages reusable sooner, including TOAST pages,
-- even on a large installation. Keep explicit table settings and a more
-- aggressive cluster setting. TOAST inherits the table's setting unless
-- it has its own.
--
-- This changes no row and rewrites no table at boot. Returning already
-- allocated pages to the filesystem needs VACUUM FULL outside a transaction,
-- under an exclusive table lock (substratectl database reclaim).
DO $$
DECLARE
    target regclass;
BEGIN
    IF current_setting('autovacuum_vacuum_scale_factor')::numeric > 0.05 THEN
        FOR target IN
            SELECT c.oid::regclass FROM pg_class c
            JOIN pg_namespace n ON n.oid = c.relnamespace
            WHERE n.nspname = current_schema() AND c.relkind = 'r'
              AND c.relname IN ('changelog', 'records', 'property_marks', 'refs')
              AND NOT EXISTS (
                  SELECT FROM pg_options_to_table(c.reloptions)
                  WHERE option_name = 'autovacuum_vacuum_scale_factor'
              )
        LOOP
            EXECUTE format('ALTER TABLE %s SET (autovacuum_vacuum_scale_factor = 0.05)', target);
        END LOOP;
    END IF;
END $$;
