-- Acknowledging release notes belongs to a person across all their
-- repositories. Empty means the last release before the console showed notes.
ALTER TABLE identities ADD COLUMN IF NOT EXISTS seen_release text NOT NULL DEFAULT '';
