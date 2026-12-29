package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/archive"
	"github.com/geoah/substrate/internal/changelogfile"
)

// chainOf writes the seqs 1 to last as pieces of the given sizes and returns
// the archive that holds them.
func chainOf(t *testing.T, sizes ...int) *archiveSource {
	t.Helper()
	store, err := archive.NewDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src := &archiveSource{store: store, sums: map[string]string{}}
	seq := int64(0)
	for i, size := range sizes {
		var lines []changelogfile.Line
		first := seq + 1
		for range size {
			seq++
			line, _, err := changelogfile.Encode(changelogfile.Entry{
				Seq: seq, Txn: seq, TS: time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC),
				Actor: "api", Op: "put", Kind: "ada.example.com/tasks/task", RecordID: "r1",
				Payload: json.RawMessage(`{"created":true}`),
			})
			if err != nil {
				t.Fatal(err)
			}
			lines = append(lines, changelogfile.Line{Seq: seq, Txn: seq, Bytes: line})
		}
		data, err := changelogfile.EncodePiece(lines)
		if err != nil {
			t.Fatal(err)
		}
		key := fmt.Sprintf("piece-%d", i)
		if err := store.Put(context.Background(), key, bytes.NewReader(data), int64(len(data))); err != nil {
			t.Fatal(err)
		}
		src.sums[key] = changelogfile.SumText(sha256.Sum256(data))
		src.chain = append(src.chain, changelogfile.Piece{First: first, Last: seq, Key: key})
	}
	return src
}

// TestABatchRunsAcrossPieces holds the size of an import's batches to what
// was asked for: the archiver wrote these pieces, some with one line, as
// often as it ran, and that says nothing about the size of a transaction.
func TestABatchRunsAcrossPieces(t *testing.T) {
	src := chainOf(t, 3, 1, 1, 6, 2)
	for _, c := range []struct {
		after int64
		n     int
		want  []int
	}{
		{after: 0, n: 5, want: []int{5, 5, 3}},
		{after: 0, n: 100, want: []int{13}},
		{after: 0, n: 1, want: []int{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1}},
		{after: 4, n: 4, want: []int{4, 4, 1}},
		{after: 13, n: 4},
	} {
		var sizes []int
		next := c.after + 1
		cur, err := src.Cursor(context.Background(), c.after)
		if err != nil {
			t.Fatal(err)
		}
		for {
			entries, err := cur.Next(c.n)
			if err != nil {
				t.Fatalf("after %d, %d at a time: %v", c.after, c.n, err)
			}
			if len(entries) == 0 {
				break
			}
			for _, e := range entries {
				if e.Seq != next {
					t.Fatalf("after %d, %d at a time: seq %d where %d comes next", c.after, c.n, e.Seq, next)
				}
				next++
			}
			sizes = append(sizes, len(entries))
		}
		if !slices.Equal(sizes, c.want) {
			t.Errorf("after %d, %d at a time: batches of %v, want %v", c.after, c.n, sizes, c.want)
		}
	}
}

func TestABatchStopsAtADamagedPiece(t *testing.T) {
	src := chainOf(t, 2, 2, 2)
	src.sums["piece-1"] = "another sum"
	cur, err := src.Cursor(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if entries, err := cur.Next(2); err != nil || len(entries) != 2 {
		t.Fatalf("the piece before the damaged one: %d lines, %v", len(entries), err)
	}
	if _, err := cur.Next(2); !errors.Is(err, ErrChangelogDiverged) {
		t.Fatalf("a piece with another sum: %v, want ErrChangelogDiverged", err)
	}
}
