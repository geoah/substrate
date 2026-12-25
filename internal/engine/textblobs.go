package engine

// A PICTURE OR A FILE IN MARKDOWN TEXT (decision record 0369).
//
// A `markdown` value names a stored blob by the blob's record address,
// `substrate://substrate.reamde.dev/core/blob/<digest>`: a picture is
// `![alt](<address>)`, a file `[name](<address>)`. The address is all the
// engine reads. It does not parse Markdown, so an address inside a code block
// counts too, which can only keep bytes a reader would have lost.
//
// Each blob a value names is a row of the refs index (refs.go deriveRefs),
// at the value's own address with `ord` counting the blobs in it. That is
// what the collector, an app token's blob read and `filter.referencing` look
// at. A `blobref` property is not in the index: its own checks read `props`.
//
// A blob nobody stored is not refused, as a `blobref` naming one is: the text
// is prose the writer may have brought from elsewhere, and a paragraph whose
// picture is gone must still save.

import (
	"regexp"
	"slices"

	"github.com/geoah/substrate/internal/vocabulary"
)

// reTextBlob is a blob's record address in text; its first group is the
// digest.
var reTextBlob = regexp.MustCompile(regexp.QuoteMeta("substrate://"+kindBlob+"/") + `(blob-sha256-[0-9a-f]{64})`)

// textBlobs lists the digests of the blobs text names, each once, in the
// order it first names them.
func textBlobs(text string) []string {
	var out []string
	for _, m := range reTextBlob.FindAllStringSubmatch(text, -1) {
		if !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

// derivesRefs reports whether a declaration has a site the refs index is
// derived from anywhere inside it: a reference, or a `markdown` value, whose
// text may name blobs. It is wider than holdsReference, which the write path
// asks for a pointer to normalize and check.
func derivesRefs(p *vocabulary.Property) bool {
	if p.Datatype == vocabulary.DatatypeReference || p.Datatype == vocabulary.DatatypeMarkdown {
		return true
	}
	for _, f := range p.Fields {
		if derivesRefs(f) {
			return true
		}
	}
	return false
}
