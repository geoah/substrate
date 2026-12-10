package changelogfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"
)

// pieceLines encodes the entries for seqs first..last, one transaction per
// entry except where txns names a transaction's last seq for a seq.
func pieceLines(t *testing.T, first, last int64, txns map[int64]int64) []Line {
	t.Helper()
	var out []Line
	for seq := first; seq <= last; seq++ {
		txn := seq
		if v, ok := txns[seq]; ok {
			txn = v
		}
		line, _, err := Encode(Entry{
			Seq: seq, Txn: txn, TS: time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC),
			Actor: "api", Op: "put", Kind: "ada.example.com/tasks/task", RecordID: "r1",
			Payload: json.RawMessage(`{"created":true}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, Line{Seq: seq, Txn: txn, Bytes: line})
	}
	return out
}

func TestEncodeAndReadAPiece(t *testing.T) {
	lines := pieceLines(t, 5, 8, map[int64]int64{6: 7})
	data, err := EncodePiece(lines)
	if err != nil {
		t.Fatal(err)
	}
	var seen []int64
	if err := ReadPiece(bytes.NewReader(data), 5, 8, func(e Entry, line []byte, _ [32]byte) error {
		seen = append(seen, e.Seq)
		if !bytes.Equal(line, lines[e.Seq-5].Bytes) {
			t.Errorf("seq %d reads back as other bytes", e.Seq)
		}
		return nil
	}); err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(seen) != 4 {
		t.Fatalf("read %v", seen)
	}

	// A piece that would end inside a transaction, or hold a seq out of
	// order, is not written.
	if _, err := EncodePiece(pieceLines(t, 5, 6, map[int64]int64{6: 7})); !errors.Is(err, ErrTxnIncomplete) {
		t.Fatalf("a piece ending inside a transaction: %v", err)
	}
	backwards := append(pieceLines(t, 6, 6, nil), pieceLines(t, 5, 5, nil)...)
	if _, err := EncodePiece(backwards); err == nil {
		t.Fatal("a piece with its seqs out of order was written")
	}

	// A compacted history has gaps: a piece covers a range of seqs, and its
	// first line may come after the range's first seq.
	gap, err := EncodePiece(append(pieceLines(t, 5, 5, nil), pieceLines(t, 7, 7, nil)...))
	if err != nil {
		t.Fatalf("a piece with a gap: %v", err)
	}
	seen = nil
	if err := ReadPiece(bytes.NewReader(gap), 3, 7, func(e Entry, _ []byte, _ [32]byte) error {
		seen = append(seen, e.Seq)
		return nil
	}); err != nil || len(seen) != 2 || seen[0] != 5 || seen[1] != 7 {
		t.Fatalf("a piece of seqs 3 to 7 holding 5 and 7 read %v: %v", seen, err)
	}

	nothing := func(Entry, []byte, [32]byte) error { return nil }
	damaged := map[string][]byte{
		"cut short":              data[:len(data)-1],
		"a line missing":         data[:bytes.IndexByte(data, '\n')+1],
		"another range":          data,
		"an edited line":         bytes.Replace(data, []byte(`"r1"`), []byte(`"r2"`), 1),
		"a line too many":        append(append([]byte{}, data...), data[:bytes.IndexByte(data, '\n')+1]...),
		"a line out of place":    append(append([]byte{}, data[bytes.IndexByte(data, '\n')+1:]...), data[:bytes.IndexByte(data, '\n')+1]...),
		"a line below its range": data,
	}
	for name, b := range damaged {
		first, last := int64(5), int64(8)
		switch name {
		case "another range":
			last = 9
		case "a line below its range":
			first = 6
		}
		if err := ReadPiece(bytes.NewReader(b), first, last, nothing); !errors.Is(err, ErrPieceDamaged) {
			t.Errorf("%s: %v, want ErrPieceDamaged", name, err)
		}
	}
}

func TestVerifyPieceMatchesReadPiece(t *testing.T) {
	ts := time.Date(2026, 11, 13, 10, 0, 0, 123000, time.UTC)
	mustLine := func(e Entry) Line {
		raw, _, err := Encode(e)
		if err != nil {
			t.Fatal(err)
		}
		return Line{Seq: e.Seq, Txn: e.Txn, Bytes: raw}
	}

	// Contiguous piece with multi-line txn and every optional field (`causedBy`,
	// `onBehalfOf`, `token`, and dialect-1 `principal`), plus a non-canonical
	// pretty-printed line that forces lineChecker to fall back to Decode.
	e1 := Entry{
		Seq: 10, Txn: 11, TS: ts, Actor: "api", OnBehalfOf: "ada", Token: "tok1",
		Op: "put", Kind: "ada.example.com/tasks/task", RecordID: "r1",
		CausedBy: 9, CausedByOK: true, Payload: json.RawMessage(`{"created":true,"n":1.50}`),
	}
	e2 := Entry{
		Seq: 11, Txn: 11, TS: ts.Add(time.Second), Actor: "api", Principal: "p1", HasPrincipal: true,
		Op: "patch", Kind: "ada.example.com/tasks/task", RecordID: "r1",
		Payload: json.RawMessage(`{"z":[1,2],"a":"x"}`),
	}
	l2PrettyRaw, err := json.MarshalIndent(func() map[string]json.RawMessage {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(mustLine(e2).Bytes, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}(), "", " ")
	if err != nil {
		t.Fatal(err)
	}
	l2Pretty := bytes.ReplaceAll(l2PrettyRaw, []byte("\n"), []byte(" "))

	// Compacted piece with gaps and a regular line.
	e3 := Entry{
		Seq: 14, Txn: 14, TS: ts.Add(2 * time.Second), Actor: "system",
		Op: "compact", Kind: "ada.example.com/tasks/task", RecordID: "r2",
		Payload: json.RawMessage(`{"fold":[{"kind":"state"}]}`),
	}

	validCases := []struct {
		name        string
		first, last int64
		data        []byte
	}{
		{
			name:  "contiguous with optional fields and pretty fallback",
			first: 10, last: 11,
			data: append(append(append([]byte(nil), mustLine(e1).Bytes...), '\n'), append(l2Pretty, '\n')...),
		},
		{
			name:  "compacted with gaps",
			first: 9, last: 14,
			data: func() []byte {
				b, err := EncodePiece([]Line{mustLine(e1), mustLine(e2), mustLine(e3)})
				if err != nil {
					t.Fatal(err)
				}
				return b
			}(),
		},
	}

	type stamp struct {
		seq int64
		sum [32]byte
	}
	for _, tc := range validCases {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			var want, got []stamp
			errRead := ReadPiece(bytes.NewReader(tc.data), tc.first, tc.last, func(e Entry, _ []byte, sum [32]byte) error {
				want = append(want, stamp{seq: e.Seq, sum: sum})
				return nil
			})
			errVerify := VerifyPiece(bytes.NewReader(tc.data), tc.first, tc.last, func(seq int64, sum [32]byte) error {
				got = append(got, stamp{seq: seq, sum: sum})
				return nil
			})
			if errRead != nil || errVerify != nil {
				t.Fatalf("ReadPiece err=%v, VerifyPiece err=%v", errRead, errVerify)
			}
			if len(got) != len(want) {
				t.Fatalf("VerifyPiece saw %d lines, ReadPiece saw %d", len(got), len(want))
			}
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("line %d: VerifyPiece=%+v, ReadPiece=%+v", i, got[i], want[i])
				}
			}
		})
	}

	// Damaged cases must match ReadPiece's verdict and ErrPieceDamaged wrapping.
	base, err := EncodePiece(pieceLines(t, 5, 8, map[int64]int64{6: 7}))
	if err != nil {
		t.Fatal(err)
	}
	firstLineEnd := bytes.IndexByte(base, '\n') + 1
	badTS := restamp(t, bytes.Replace(mustLine(e1).Bytes, []byte(`"ts":"2026-11-`), []byte(`"ts":"2026-99-`), 1))
	unknownKey := restamp(t, bytes.Replace(mustLine(e1).Bytes, []byte(`,"payload":`), []byte(`,"origin":"elsewhere","payload":`), 1))

	damaged := map[string]struct {
		first, last int64
		data        []byte
	}{
		"cut short":              {5, 8, base[:len(base)-1]},
		"a line missing":         {5, 8, base[:firstLineEnd]},
		"another range":          {5, 9, base},
		"an edited line":         {5, 8, bytes.Replace(base, []byte(`"r1"`), []byte(`"r2"`), 1)},
		"a line too many":        {5, 8, append(append([]byte{}, base...), base[:firstLineEnd]...)},
		"a line out of place":    {5, 8, append(append([]byte{}, base[firstLineEnd:]...), base[:firstLineEnd]...)},
		"a line below its range": {6, 8, base},
		"malformed timestamp":    {10, 10, append(badTS, '\n')},
		"unknown key":            {10, 10, append(unknownKey, '\n')},
	}
	for name, tc := range damaged {
		t.Run("damaged/"+name, func(t *testing.T) {
			errRead := ReadPiece(bytes.NewReader(tc.data), tc.first, tc.last, nil)
			errVerify := VerifyPiece(bytes.NewReader(tc.data), tc.first, tc.last, nil)
			if errRead == nil || errVerify == nil {
				t.Fatalf("%s: ReadPiece=%v, VerifyPiece=%v; want errors", name, errRead, errVerify)
			}
			if !errors.Is(errRead, ErrPieceDamaged) || !errors.Is(errVerify, ErrPieceDamaged) {
				t.Fatalf("%s: ReadPiece=%v, VerifyPiece=%v; want ErrPieceDamaged", name, errRead, errVerify)
			}
			if errRead.Error() != errVerify.Error() {
				t.Fatalf("%s: error mismatch:\n  ReadPiece:   %v\n  VerifyPiece: %v", name, errRead, errVerify)
			}
		})
	}
}

func benchmarkPieceData(b *testing.B, count int64) []byte {
	b.Helper()
	var lines []Line
	ts := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)
	for seq := int64(1); seq <= count; seq++ {
		raw, _, err := Encode(Entry{
			Seq: seq, Txn: seq, TS: ts, Actor: "api", Op: "put",
			Kind: "ada.example.com/tasks/task", RecordID: fmt.Sprintf("rec-%d", seq),
			Payload: json.RawMessage(`{"fold":[{"kind":"record","ref":"ada.example.com/tasks/task","id":"r1","properties":{"title":"Benchmarking piece verification","status":"open","tags":["a","b","c"]}}]}`),
		})
		if err != nil {
			b.Fatal(err)
		}
		lines = append(lines, Line{Seq: seq, Txn: seq, Bytes: raw})
	}
	data, err := EncodePiece(lines)
	if err != nil {
		b.Fatal(err)
	}
	return data
}

func BenchmarkReadPiece(b *testing.B) {
	const lines = 2000
	data := benchmarkPieceData(b, lines)
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for b.Loop() {
		if err := ReadPiece(bytes.NewReader(data), 1, lines, nil); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkVerifyPiece(b *testing.B) {
	const lines = 2000
	data := benchmarkPieceData(b, lines)
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for b.Loop() {
		if err := VerifyPiece(bytes.NewReader(data), 1, lines, nil); err != nil {
			b.Fatal(err)
		}
	}
}
