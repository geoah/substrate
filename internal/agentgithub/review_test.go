package agentgithub

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestDiffLinesReconstructsRightAcrossShapes(t *testing.T) {
	t.Parallel()
	reconstruct := func(left, right []string, ops []diffOp) bool {
		var gotLeft, gotRight []string
		for _, op := range ops {
			switch op.kind {
			case ' ':
				gotLeft = append(gotLeft, op.text)
				gotRight = append(gotRight, op.text)
			case '-':
				gotLeft = append(gotLeft, op.text)
			case '+':
				gotRight = append(gotRight, op.text)
			default:
				return false
			}
		}
		return slices.Equal(gotLeft, left) && slices.Equal(gotRight, right)
	}
	lines20 := make([]string, 20)
	for i := range lines20 {
		lines20[i] = fmt.Sprintf("line-%02d", i)
	}
	cases := []struct {
		name        string
		left, right []string
	}{
		{"both empty", nil, nil},
		{"identical", []string{"a", "b"}, []string{"a", "b"}},
		{"empty to many", nil, lines20},
		{"many to empty", lines20, nil},
		{"1 vs 20", []string{"line-05"}, lines20},
		{"20 vs 1", lines20, []string{"line-05"}},
		{"single char replace", []string{"x"}, []string{"y"}},
		{"insert middle", []string{"a", "c"}, []string{"a", "b", "c"}},
		{"reorder", []string{"a", "b", "c", "d"}, []string{"c", "a", "d", "b"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ops := diffLines(tc.left, tc.right)
			if !reconstruct(tc.left, tc.right, ops) {
				t.Fatalf("failed reconstruction: left=%v right=%v ops=%+v", tc.left, tc.right, ops)
			}
		})
	}

	// Verify a 200-line file edited only at lines 5 and 150 emits two compact context-bounded hunks.
	var bigLeft, bigRight []string
	for i := range 200 {
		line := fmt.Sprintf("row-%03d", i)
		bigLeft = append(bigLeft, line)
		switch i {
		case 4:
			bigRight = append(bigRight, "row-004-edited")
		case 149:
			bigRight = append(bigRight, "row-149-edited")
		default:
			bigRight = append(bigRight, line)
		}
	}
	p := Patch{
		Repository: repository, Base: "main", SHA: baseSHA, Task: taskID, Revision: 2, Verified: true, OutputDigest: strings.Repeat("5", 64),
		Original: Files{"src/big.txt": {Data: []byte(strings.Join(bigLeft, "\n") + "\n")}},
		Files:    Files{"src/big.txt": {Data: []byte(strings.Join(bigRight, "\n") + "\n")}},
	}
	rev, err := p.Review()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(rev, "@@ ") != 2 || strings.Contains(rev, "row-080") {
		t.Fatalf("expected 2 compact hunks without distant context, got:\n%s", rev)
	}
	delta, err := p.Delta("")
	if err != nil {
		t.Fatal(err)
	}
	drev, err := delta.Review()
	if err != nil || drev != rev {
		t.Fatalf("Delta.Review() != Patch.Review(): err=%v", err)
	}
}
