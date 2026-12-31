-- When each token was last used (engine/tokenuse.go), so an owner can tell a
-- token nothing uses any more from one that something does. One row per live
-- token: recorded_from is when this database began to record the token's use,
-- last_used_at is the last use noted since, null while there is none, and
-- since_mint says the row was written by the mint itself. A token from before
-- this table, or from a restored archive, gets its row at the repository's next
-- open with since_mint false: it may have been used before anybody looked, so
-- it is never said to be unused. The two instants cannot tell that apart, for
-- they may come from the clocks of two servers.
--
-- NOT A FOLD TABLE: authentication is a read and must not append to the
-- changelog, so nothing in the history says what a row holds. A rebuild keeps
-- the rows and an archive does not carry them.
CREATE TABLE IF NOT EXISTS token_uses (
    repository    text        COLLATE "C" NOT NULL DEFAULT current_setting('substrate.repository'),
    token_id      text        COLLATE "C" NOT NULL,
    recorded_from timestamptz NOT NULL,
    last_used_at  timestamptz,
    since_mint    boolean     NOT NULL DEFAULT false,
    PRIMARY KEY (repository, token_id)
);
ALTER TABLE token_uses ENABLE ROW LEVEL SECURITY;
ALTER TABLE token_uses FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS token_uses_repository ON token_uses;
CREATE POLICY token_uses_repository ON token_uses FOR ALL
    USING (repository = current_setting('substrate.repository', true))
    WITH CHECK (repository = current_setting('substrate.repository', true));

DO $$
DECLARE
    sch text := current_schema();
BEGIN
    IF to_regrole('substrate_app') IS NOT NULL THEN
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE %I.token_uses TO substrate_app', sch);
    END IF;
    IF to_regrole('substrate_maint') IS NOT NULL THEN
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE %I.token_uses TO substrate_maint', sch);
    END IF;
END $$;
