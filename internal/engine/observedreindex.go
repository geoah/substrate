package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/geoah/substrate/internal/substrate"
)

// ReindexReport is what `repository reindex` queued.
type ReindexReport struct {
	Repository string   `json:"repository"`
	Kinds      []string `json:"kinds"`
	Records    int64    `json:"records"`
}

// ReindexObserved queues the background re-derivation of a repository's
// observed index: every row of every kind that binds core's `observed` and
// holds a row, in index_reprojections, the work list a vocabulary change and
// a rules change use. It is the operator's repair short of a rebuild, for an
// index a fault left behind its records; it writes no changelog entry and
// re-derives no row itself. Aggregate reads over those kinds are refused as
// unavailable until the pass has finished (checkObservedReady). The pass
// starts in this process, and an open of the repository resumes it where a
// close stopped it. With `only`, it queues the kinds that `only` names (within).
func (s *service) ReindexObserved(ctx context.Context, repository string, only ...string) (ReindexReport, error) {
	return s.reindex(ctx, repository, "observed", indexReprojection{observed: indexFilter{moved: true, every: true}}, (*txn).observedKindsHoldingRows, only)
}

// ReindexReferences is the same repair for the refs index: every row of every
// kind that declares a reference. Until the pass has finished a kind, a filter
// on its references is answered from the rows' own properties (refsPending),
// so it is slow and never wrong; a `referencing` filter reads refs alone and
// misses what the pass has not reached.
func (s *service) ReindexReferences(ctx context.Context, repository string, only ...string) (ReindexReport, error) {
	return s.reindex(ctx, repository, "reference", indexReprojection{refs: indexFilter{moved: true, every: true}}, (*txn).referringKindsHoldingRows, only)
}

// reindex queues `owed` for each kind that kindsOf answers and `only` names.
func (s *service) reindex(ctx context.Context, repository, index string, owed indexReprojection, kindsOf func(*txn) ([]string, error), only []string) (ReindexReport, error) {
	if s.readOnly {
		return ReindexReport{}, ErrDirectoryReadOnly
	}
	repo, err := s.repositoryByKey(ctx, repository)
	if err != nil {
		return ReindexReport{}, err
	}
	ds, err := s.open(ctx, repo)
	if err != nil {
		return ReindexReport{}, err
	}
	report := ReindexReport{Repository: repo.ID}
	err = ds.inRawTx(ctx, func(t *txn) error {
		kinds, err := kindsOf(t)
		if err != nil {
			return err
		}
		if kinds, err = within(kinds, only); err != nil {
			return err
		}
		requests := make([]indexReprojection, len(kinds))
		for i, kind := range kinds {
			requests[i] = owed
			requests[i].kind = kind
		}
		if err := t.requestReprojections(requests); err != nil {
			return err
		}
		report.Kinds = kinds
		return t.row(`SELECT count(*) FROM records WHERE kind = ANY($1::text[])`, kinds).Scan(&report.Records)
	})
	if err != nil {
		return report, fmt.Errorf("substrate/engine: repository %s: queue the %s index re-derivation: %w", repo.ID, index, err)
	}
	if len(report.Kinds) > 0 {
		ds.kickIndexReprojection()
	}
	return report, nil
}

// within keeps the kinds that `only` names: a kind by its own name, or every
// kind below a package or a publisher. Without `only` it keeps them all. A name
// that fits none of them is refused, so a misspelled one queues nothing.
func within(kinds, only []string) ([]string, error) {
	if len(only) == 0 {
		return kinds, nil
	}
	var out []string
	fits := make([]bool, len(only))
	for _, kind := range kinds {
		named := false
		for i, name := range only {
			if kind == name || strings.HasPrefix(kind, strings.TrimSuffix(name, "/")+"/") {
				fits[i], named = true, true
			}
		}
		if named {
			out = append(out, kind)
		}
	}
	if i := slices.Index(fits, false); i >= 0 {
		return nil, fmt.Errorf("%w: no kind to queue is named %q or below it", substrate.ErrValidation, only[i])
	}
	return out, nil
}

// referringKindsHoldingRows is every published kind with a site the refs index
// is derived from that holds a row, sorted.
func (t *txn) referringKindsHoldingRows() ([]string, error) {
	var declared []string
	for _, ty := range t.ds.registry().Kinds() {
		if declaresReference(ty) {
			declared = append(declared, ty.Identity)
		}
	}
	rows, err := t.query(`
		SELECT k FROM unnest($1::text[]) k
		WHERE EXISTS (SELECT 1 FROM records r WHERE r.kind = k)
		ORDER BY k`, declared)
	if err != nil {
		return nil, err
	}
	var out []string
	for rows.Next() {
		var kind string
		if err := rows.Scan(&kind); err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, kind)
	}
	return out, finishRows(rows)
}
