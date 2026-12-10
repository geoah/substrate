package changelogfile

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
)

// A PIECE is a run of changelog lines the archive holds as one object: whole
// transactions, seqs in order, written once and never changed (decision
// 0262). Its name (PieceObjectName) says what it covers and which pass put
// it, and the manifest lists the pieces it selects in order (Manifest.Chain).
// It covers the seqs from its first to its last and holds every line the
// history holds among them: a compacted history has gaps (decision 0296), so
// its first line may come after its first seq and a line may come more than
// one after the one before it. Its last line is its last seq.

// pieceDigits is how many digits each seq of a piece's name has: the same
// fifteen a segment's name has.
const pieceDigits = 15

// Piece is one piece of a chain: the seqs it covers and its key.
type Piece struct {
	First, Last int64
	Key         string
}

// EncodePiece renders lines as one piece: each line and its newline. The
// lines must be in seq order and end a transaction, which is what lets a
// reader hold the piece to its name.
func EncodePiece(lines []Line) ([]byte, error) {
	if len(lines) == 0 {
		return nil, errors.New("changelogfile: a piece holds at least one line")
	}
	var buf bytes.Buffer
	var frame txnFrame
	var prevSeq int64
	for i, l := range lines {
		if i > 0 && l.Seq <= prevSeq {
			return nil, fmt.Errorf("changelogfile: seq %d follows %d in a piece", l.Seq, prevSeq)
		}
		if _, err := frame.next(l.Seq, l.Txn); err != nil {
			return nil, err
		}
		buf.Write(l.Bytes)
		buf.WriteByte('\n')
		prevSeq = l.Seq
	}
	if frame.open != 0 {
		return nil, ErrTxnIncomplete
	}
	return buf.Bytes(), nil
}

// ErrPieceDamaged is returned by ReadPiece for a piece that is not the run of
// lines its name says: a line that does not verify, a seq out of order or
// outside the name's, a transaction left open, or a last line that is not
// the name's last.
var ErrPieceDamaged = errors.New("changelogfile: the piece is not the lines its name covers")

// ReadPiece reads the piece covering first to last, verifying every line's
// checksum and its place, and hands each entry to fn with its canonical line
// and checksum. A piece is checked whole: fn has seen every line before
// ReadPiece reports that the piece ended short.
func ReadPiece(r io.Reader, first, last int64, fn func(e Entry, line []byte, sum [32]byte) error) error {
	var e Entry
	var curLine []byte
	var sum [32]byte
	return walkPiece(r, first, last, func(line []byte) (int64, int64, error) {
		var err error
		e, sum, err = Decode(line)
		if err != nil {
			return 0, 0, err
		}
		curLine = line
		return e.Seq, e.Txn, nil
	}, func() error {
		if fn == nil {
			return nil
		}
		return fn(e, curLine, sum)
	})
}

// VerifyPiece reads the piece covering first to last, verifying every line's
// checksum and its place without decoding canonical JSON lines, and hands each
// verified seq and checksum to fn. A piece is checked whole: fn has seen every
// line before VerifyPiece reports that the piece ended short.
func VerifyPiece(r io.Reader, first, last int64, fn func(seq int64, sum [32]byte) error) error {
	lc := newLineChecker()
	var seq int64
	var sum [32]byte
	return walkPiece(r, first, last, func(line []byte) (int64, int64, error) {
		var txn int64
		var err error
		seq, txn, sum, err = lc.check(line)
		return seq, txn, err
	}, func() error {
		if fn == nil {
			return nil
		}
		return fn(seq, sum)
	})
}

func walkPiece(r io.Reader, first, last int64, decode func(line []byte) (seq, txn int64, err error), emit func() error) error {
	br := bufio.NewReaderSize(r, 1<<20)
	var frame txnFrame
	prev := first - 1
	for {
		line, err := readLine(br)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		seq, txn, err := decode(line)
		if err != nil {
			return fmt.Errorf("%w: the line after seq %d: %w", ErrPieceDamaged, prev, err)
		}
		if seq <= prev || seq > last {
			return fmt.Errorf("%w: seq %d after %d, in a piece of %d to %d", ErrPieceDamaged, seq, prev, first, last)
		}
		if _, err := frame.next(seq, txn); err != nil {
			return fmt.Errorf("%w: %w", ErrPieceDamaged, err)
		}
		if err := emit(); err != nil {
			return err
		}
		prev = seq
	}
	if prev != last || frame.open != 0 {
		return fmt.Errorf("%w: it ends at seq %d, its name says %d", ErrPieceDamaged, prev, last)
	}
	return nil
}

// readLine reads one newline-terminated line, without its newline, refusing
// one longer than MaxLineBytes and a last line with no newline: a piece is
// written whole, so a line cut short is damage, not a tail to cut.
func readLine(br *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		chunk, err := br.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > MaxLineBytes {
			return nil, fmt.Errorf("%w: a line is longer than %d bytes", ErrPieceDamaged, MaxLineBytes)
		}
		switch {
		case err == nil:
			return line[:len(line)-1], nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF) && len(line) == 0:
			return nil, io.EOF
		case errors.Is(err, io.EOF):
			return nil, fmt.Errorf("%w: the last line has no newline", ErrPieceDamaged)
		default:
			return nil, err
		}
	}
}
