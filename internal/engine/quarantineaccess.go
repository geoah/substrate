package engine

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"

	"github.com/geoah/substrate/internal/archive"
	"github.com/geoah/substrate/internal/substrate"
)

// QuarantineReport counts the work committed by this run.
type QuarantineReport struct {
	Repositories int
	Tokens       int
	Identities   int
}

// QuarantineAccess is deliberately database-wide. A person can open more
// than one repository, and a token can name a person an export left out,
// who may be given back by a later reset. Neither the people index nor the
// list of repositories imported at this start covers a restored dump.
//
// Each repository and each identity commits separately. On any error keep
// the server stopped and repeat the command before resetting anyone.
func (s *service) QuarantineAccess(ctx context.Context) (QuarantineReport, error) {
	var report QuarantineReport
	if s.readOnly {
		return report, ErrDirectoryReadOnly
	}
	if !s.operator || len(s.credKey) == 0 {
		return report, errors.New("substrate/engine: quarantine requires an offline operator with the credential key")
	}
	repos, err := s.listRepositories(ctx)
	if err != nil {
		return report, err
	}
	if err := s.checkQuarantineRestore(ctx, repos); err != nil {
		return report, err
	}
	for _, repo := range repos {
		ds, err := s.open(ctx, repo)
		if err != nil {
			return report, err
		}
		// With nobody exempt, the sign-out deletes every live token through
		// the changelog, including unnamed tokens and app grants.
		n, err := ds.endTokens(ctx, "", nil)
		if err != nil {
			return report, fmt.Errorf("end tokens of repository %s: %w", repo.ID, err)
		}
		report.Repositories++
		report.Tokens += n
	}
	ids, err := s.identitiesToQuarantine(ctx)
	if err != nil {
		return report, err
	}
	for _, id := range ids {
		// Keep the identity and its name reserved. Discard both fresh
		// factors so only an operator reset can give the person access.
		hash, err := hashPassword(ctx, rand.Text())
		if err != nil {
			return report, err
		}
		seed, err := NewTOTPSecret()
		if err != nil {
			return report, err
		}
		if err := s.lease.err(); err != nil {
			return report, err
		}
		if _, err := s.rewriteIdentityFactors(ctx, factorWrite{
			identity: id, passwordHash: hash, totp: totpMaterial{Secret: seed},
		}); err != nil {
			return report, fmt.Errorf("quarantine identity %s: %w", id, err)
		}
		report.Identities++
	}
	return report, s.lease.err()
}

// A normal start can defer a restore until the next start when the store
// doesn't answer. A quarantine must refuse to claim it covered that copy.
func (s *service) checkQuarantineRestore(ctx context.Context, repos []Repository) error {
	if n := s.aside.count(); n != 0 {
		return fmt.Errorf("%w: %d repositories set aside at start, resolve them before quarantine", substrate.ErrSetAside, n)
	}
	takes, err := readTakeChoices(ctx, s.maint)
	if err != nil {
		return err
	}
	if len(takes) != 0 {
		return errors.New("finish pending archive takes before quarantine")
	}
	if s.archive != nil {
		listed, err := archivedRepositories(ctx, s.archive)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrArchiveUnlisted, err)
		}
		for _, repo := range repos {
			delete(listed, repo.ID)
		}
		for _, id := range sortedKeys(listed) {
			_, _, err := restorable(listed[id])
			if !errors.Is(err, archive.ErrNotFound) && !errors.Is(err, errArchiveCovered) {
				return fmt.Errorf("repository %s has an unresolved archive, finish the restore before quarantine", id)
			}
		}
	}
	if len(repos) == 0 {
		return errors.New("no repositories to quarantine, check the recovery database and archive")
	}
	return nil
}

func (s *service) identitiesToQuarantine(ctx context.Context) ([]string, error) {
	rows, err := s.maint.QueryContext(ctx, `SELECT id FROM identities ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
