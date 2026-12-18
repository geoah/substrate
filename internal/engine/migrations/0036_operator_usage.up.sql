-- A reservation's tokens, like its cents, start at the estimate and settle
-- to reported usage. Earlier releases recorded only the cents.
ALTER TABLE operator_spend_reservations
    ADD COLUMN IF NOT EXISTS tokens bigint NOT NULL DEFAULT 0 CHECK (tokens >= 0);

-- Anonymous totals survive repository deletion. The row for a UTC day also
-- serializes admission: the insert updates it inside the reservation's own
-- transaction, which can still refuse the call and roll both writes back.
CREATE TABLE IF NOT EXISTS operator_usage_days (
    day       date PRIMARY KEY,
    cents     numeric NOT NULL,
    requests  bigint NOT NULL,
    tokens    numeric NOT NULL
);

DO $$
DECLARE
    sch text := current_schema();
BEGIN
    -- Only the trigger writes the totals. A scoped connection can compare
    -- them with the limits without reading another repository's ledger.
    EXECUTE format('REVOKE ALL ON TABLE %I.operator_usage_days FROM PUBLIC', sch);
    IF to_regrole('substrate_app') IS NOT NULL THEN
        EXECUTE format('REVOKE ALL ON TABLE %I.operator_usage_days FROM substrate_app', sch);
        EXECUTE format('GRANT SELECT ON TABLE %I.operator_usage_days TO substrate_app', sch);
    END IF;

    EXECUTE format($fn$
        CREATE OR REPLACE FUNCTION %1$I.account_operator_usage() RETURNS trigger
        LANGUAGE plpgsql SECURITY DEFINER
        SET search_path = pg_catalog, pg_temp
        AS $body$
        DECLARE
            opened date := (NEW.opened_at AT TIME ZONE 'UTC')::date;
        BEGIN
            IF TG_OP = 'INSERT' THEN
                INSERT INTO %1$I.operator_usage_days AS d (day, cents, requests, tokens)
                VALUES (opened, NEW.ceiling_cents, 1, NEW.tokens)
                ON CONFLICT (day) DO UPDATE SET
                    cents = d.cents + excluded.cents,
                    requests = d.requests + 1,
                    tokens = d.tokens + excluded.tokens;
                DELETE FROM %1$I.operator_usage_days WHERE day < opened - 2;
            ELSIF OLD.settled_at IS NULL AND NEW.settled_at IS NOT NULL
                  AND (NEW.settled_cents <> OLD.ceiling_cents OR NEW.tokens <> OLD.tokens) THEN
                UPDATE %1$I.operator_usage_days
                   SET cents = cents + NEW.settled_cents - OLD.ceiling_cents,
                       tokens = tokens + NEW.tokens - OLD.tokens
                 WHERE day = opened;
            END IF;
            RETURN NULL;
        END
        $body$
    $fn$, sch);
    EXECUTE format('REVOKE ALL ON FUNCTION %I.account_operator_usage() FROM PUBLIC', sch);
    EXECUTE format('CREATE OR REPLACE TRIGGER account_operator_usage
        AFTER INSERT OR UPDATE OF settled_at ON %1$I.operator_spend_reservations
        FOR EACH ROW EXECUTE FUNCTION %1$I.account_operator_usage()', sch);

    IF to_regrole('substrate_maint') IS NOT NULL THEN
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE %I.operator_usage_days TO substrate_maint', sch);
        IF has_schema_privilege('substrate_maint', sch, 'CREATE') THEN
            EXECUTE format('ALTER FUNCTION %I.account_operator_usage() OWNER TO substrate_maint', sch);
        ELSE
            EXECUTE format('GRANT CREATE ON SCHEMA %I TO substrate_maint', sch);
            EXECUTE format('ALTER FUNCTION %I.account_operator_usage() OWNER TO substrate_maint', sch);
            EXECUTE format('REVOKE CREATE ON SCHEMA %I FROM substrate_maint', sch);
        END IF;
        -- The migration's own role need not bypass forced row security.
        SET LOCAL ROLE substrate_maint;
    END IF;

    INSERT INTO operator_usage_days (day, cents, requests, tokens)
    SELECT (opened_at AT TIME ZONE 'UTC')::date, sum(coalesce(settled_cents, ceiling_cents)), count(*), sum(tokens)
      FROM operator_spend_reservations
     WHERE opened_at >= date_trunc('day', now(), 'UTC') - interval '48 hours'
     GROUP BY 1
    ON CONFLICT (day) DO NOTHING;
    RESET ROLE;
END $$;
