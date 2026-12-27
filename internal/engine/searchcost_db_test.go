package engine

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

// A search sends the same statements for one hit as for a page of them.
func TestSearchReadsItsHitsInOnePage(t *testing.T) {
	t.Parallel()
	log := &queryLog{}
	ds := openInternalDataset(t, WithTestQueryTracer(log))
	putScoreTask(t, ds, fid("one"), "walrus", "")
	for i := range 20 {
		putScoreTask(t, ds, fid(fmt.Sprint("many", i)), "ostrich", "")
	}
	holdStatistics(ds)
	sent := func(q string, hits int) int {
		log.take()
		res, err := ds.Search(context.Background(), substrate.SearchInput{Q: q, Mode: substrate.SearchLexical})
		if err != nil || len(res.Hits) != hits {
			t.Fatalf("%s: %d hits, %v, want %d", q, len(res.Hits), err, hits)
		}
		return len(log.take())
	}
	if one, many := sent("walrus", 1), sent("ostrich", 20); one != many {
		t.Fatalf("one hit took %d statements and 20 took %d", one, many)
	}
}

// holdStatistics gives ds fresh statistics, so no background read runs.
func holdStatistics(ds *dataset) {
	st := searchStats{n: 5000, avg: [4]float64{2, 2, 5, 0}, at: time.Now()}
	ds.statsCache.mu.Lock()
	defer ds.statsCache.mu.Unlock()
	ds.statsCache.s = st
}

// A record deleted after it was ranked is left out of the page.
func TestLoadLiveRecordsLeavesOutTheDeleted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openInternalDataset(t)
	putScoreTask(t, ds, fid("kept"), "walrus", "")
	putScoreTask(t, ds, fid("gone"), "walrus", "")
	if _, err := ds.Delete(ctx, substrate.ActorPerson, scoreTaskKind, fid("gone"), substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	kept, gone := eref{Kind: scoreTaskKind, ID: fid("kept")}, eref{Kind: scoreTaskKind, ID: fid("gone")}
	got, err := ds.loadLiveRecords(ctx, []eref{gone, kept, {Kind: scoreTaskKind, ID: fid("never")}})
	if err != nil || len(got) != 1 || got[kept] == nil {
		t.Fatalf("records = %v, %v, want the live one", got, err)
	}
}
