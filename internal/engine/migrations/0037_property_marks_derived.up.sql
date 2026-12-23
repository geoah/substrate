-- The records with a value that came from any of the given records: their
-- marks name one of them as a source. Read through an index of the marks that
-- name a source.
--
-- A permanent delete asks it of the record it erases, to find each record that
-- holds a copy of its values (internal/engine/erase.go copiesOf), while the
-- repository's changelog lock is held. Row level security keeps an index from
-- answering: `?|` on jsonb is not leakproof, so under the policy the planner
-- may not evaluate it before the policy's repository qual, nor look at the
-- statistics that say how few marks name a source. The read went through
-- every mark of the repository while every other writer waited, for seconds
-- on tens of millions of marks, where one in thousands names a source.
--
-- The index holds those alone. The function is SECURITY DEFINER and owned by
-- substrate_maint (BYPASSRLS), like records_containing (migration 0012), and
-- applies the policy's own predicate, `repository =
-- current_setting('substrate.repository', true)`, so it answers exactly the
-- rows the policy would have: an unscoped session matches nothing. It names
-- the index's condition, without which the planner may not read the index. It
-- returns identities only, in no order; the caller orders them.
--
-- Plain, not CONCURRENTLY: the runner applies each migration inside a
-- transaction, where CONCURRENTLY is refused. The build reads the table once.
CREATE INDEX IF NOT EXISTS property_marks_derived_idx
    ON property_marks USING gin (derived_from)
    WHERE derived_from <> '[]'::jsonb;

DO $$
DECLARE
    sch text := current_schema();
BEGIN
    EXECUTE format($fn$
        CREATE OR REPLACE FUNCTION %1$I.records_derived_from(sources text[])
        RETURNS TABLE (record_kind text, record_id text)
        LANGUAGE sql STABLE SECURITY DEFINER
        SET search_path = %1$I, pg_temp
        AS $body$
            SELECT DISTINCT m.record_kind, m.record_id FROM %1$I.property_marks m
            WHERE m.repository = current_setting('substrate.repository', true)
              AND m.derived_from <> '[]'::jsonb AND m.derived_from ?| $1
        $body$
    $fn$, sch);
    EXECUTE format('REVOKE ALL ON FUNCTION %I.records_derived_from(text[]) FROM PUBLIC', sch);
    IF to_regrole('substrate_maint') IS NOT NULL THEN
        -- A new owner must hold CREATE on the schema at the moment of the
        -- change; maint is lent it for the one statement.
        IF has_schema_privilege('substrate_maint', sch, 'CREATE') THEN
            EXECUTE format('ALTER FUNCTION %I.records_derived_from(text[]) OWNER TO substrate_maint', sch);
        ELSE
            EXECUTE format('GRANT CREATE ON SCHEMA %I TO substrate_maint', sch);
            EXECUTE format('ALTER FUNCTION %I.records_derived_from(text[]) OWNER TO substrate_maint', sch);
            EXECUTE format('REVOKE CREATE ON SCHEMA %I FROM substrate_maint', sch);
        END IF;
    END IF;
    IF to_regrole('substrate_app') IS NOT NULL THEN
        EXECUTE format('GRANT EXECUTE ON FUNCTION %I.records_derived_from(text[]) TO substrate_app', sch);
    END IF;
END $$;
