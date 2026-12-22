package engine

// A PAGE OF A SYNC STATES A PERSON AGAIN WITH EACH OF THEIR MESSAGES, and
// holds the changelog lock while it runs. The person is computed again only
// once something a recompute reads has moved (mapping.go recompute), and a
// value is looked up on other people only where the answer can change what
// the recompute does (withheldElsewhere). Every case here ends where the same
// writes in a transaction each would.

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/engine/enginetest"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	rosterPackage = "roster.test.dev/roster"
	// rosterSync is a package's hand: its direct writes pin nothing.
	rosterSync = substrate.Actor("connector:rostersync")

	kindMember = rosterPackage + "/member"
	kindCard   = rosterPackage + "/card"
	kindBadge  = rosterPackage + "/badge"
	// kindNotice is named by no mapping.
	kindNotice = rosterPackage + "/notice"

	// readsSources and readsHolders are in the statements that find a
	// target's sources, and another target holding a value.
	readsSources = "FROM refs r JOIN records x ON x.kind = r.src_kind"
	readsHolders = "records_containing"
)

// roster is a repository with one kind of person, the cards address books keep
// of them, and the badges that name them by address and copy nothing. Every
// card here is Ada's; Bob is somebody the owner wrote down, with no card.
type roster struct {
	*dataset
	log      *queryLog
	ada, bob eref
}

// rosterDocuments is the package, its badges mapped or not.
func rosterDocuments(badges bool) []map[string]any {
	slot := map[string]any{"type": "reference", "kind": kindMember, "mustExist": true, "subject": true}
	docs := []map[string]any{
		vocabulary.PackageManifest(rosterPackage, 0),
		vocabulary.KindManifest(rosterPackage, map[string]any{"singular": "member"}, map[string]any{
			"displayTemplate": "{name}",
			"properties": map[string]any{
				"name":      map[string]any{"type": "string"},
				"emails":    map[string]any{"type": "email", "repeated": true},
				"nicknames": map[string]any{"type": "string", "repeated": true},
			},
		}),
		vocabulary.KindManifest(rosterPackage, map[string]any{"singular": "card"}, map[string]any{
			"displayTemplate": "{name}",
			"properties": map[string]any{
				"name":      map[string]any{"type": "string"},
				"emails":    map[string]any{"type": "email", "repeated": true},
				"nicknames": map[string]any{"type": "string", "repeated": true},
				"member":    slot,
			},
		}),
		vocabulary.KindManifest(rosterPackage, map[string]any{"singular": "badge"}, map[string]any{
			"displayTemplate": "{email}",
			"properties": map[string]any{
				"email":  map[string]any{"type": "email"},
				"member": slot,
			},
		}),
		vocabulary.KindManifest(rosterPackage, map[string]any{"singular": "notice"}, map[string]any{
			"displayTemplate": "{text}",
			"properties":      map[string]any{"text": map[string]any{"type": "string"}},
		}),
		vocabulary.MappingManifest(rosterPackage, "cardmember", map[string]any{
			"from": kindCard, "to": kindMember, "property": "member",
			"match": []any{
				map[string]any{"from": "emails", "to": "emails"},
				map[string]any{"from": "name", "to": "name"},
				map[string]any{"from": "nicknames", "to": "nicknames"},
			},
			"map": map[string]any{
				"name":      map[string]any{"path": "name"},
				"emails":    map[string]any{"path": "emails", "merge": "union"},
				"nicknames": map[string]any{"path": "nicknames"},
			},
		}),
	}
	if badges {
		docs = append(docs, vocabulary.MappingManifest(rosterPackage, "badgemember", map[string]any{
			"from": kindBadge, "to": kindMember, "property": "member",
			"match": []any{map[string]any{"from": "email", "to": "emails"}},
		}))
	}
	return docs
}

func newRoster(t *testing.T) roster {
	t.Helper()
	r := roster{log: &queryLog{}}
	r.dataset = openCoreDataset(t, WithTestQueryTracer(r.log))
	r.declare(t, false)
	member := func(actor substrate.Actor, props map[string]any) eref {
		rec, err := r.Put(context.Background(), actor, substrate.PutInput{Kind: kindMember, Properties: props})
		if err != nil {
			t.Fatalf("put a member: %v", err)
		}
		return eref{Kind: kindMember, ID: rec.ID}
	}
	r.ada = member(rosterSync, nil)
	r.bob = member(substrate.ActorPerson, map[string]any{
		"name": "Bob", "emails": []any{"bob@example.com"}, "nicknames": []any{"bobby"},
	})
	return r
}

func (r roster) declare(t *testing.T, badges bool) {
	t.Helper()
	if err := enginetest.Install(context.Background(), r.dataset, substrate.ActorPerson, enginetest.Manifest{
		Name: "roster", Authority: rosterPackage, Manifests: rosterDocuments(badges),
	}); err != nil {
		t.Fatalf("install the roster: %v", err)
	}
}

// card is what one address book's card says.
func card(name string, emails, nicknames []any) map[string]any {
	return map[string]any{"name": name, "emails": emails, "nicknames": nicknames}
}

// states is the step of a page that writes one of Ada's cards.
func (r roster) states(id string, card map[string]any) func(*txn) error {
	props := map[string]any{"member": r.ada.ID}
	maps.Copy(props, card)
	return writes(kindCard, id, props)
}

// writes is the step of a page that writes one record.
func writes(kind, id string, props map[string]any) func(*txn) error {
	return func(tx *txn) error {
		_, err := tx.put(substrate.PutInput{Kind: kind, ID: fid(id), Properties: props})
		return err
	}
}

// page runs one page of the sync: its steps in one transaction.
func (r roster) page(t *testing.T, steps ...func(*txn) error) {
	t.Helper()
	if err := r.inTx(context.Background(), rosterSync, false, func(tx *txn) error {
		for i, step := range steps {
			if err := step(tx); err != nil {
				return fmt.Errorf("step %d: %w", i, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("page: %v", err)
	}
}

// sent counts the statements holding marker that run sent.
func (r roster) sent(marker string, run func()) int {
	r.log.take()
	run()
	n := 0
	for _, q := range r.log.take() {
		if strings.Contains(q.sql, marker) {
			n++
		}
	}
	return n
}

// settledAda reads Ada and holds the repository to a rebuild, which derives
// the offers and the orphan marks from the records alone.
func (r roster) settledAda(t *testing.T) *substrate.Record {
	t.Helper()
	rebuildsIntoTheLiveFold(t, r.dataset, "of the page")
	rec, err := r.Get(context.Background(), kindMember, r.ada.ID)
	if err != nil {
		t.Fatalf("get Ada: %v", err)
	}
	return rec
}

func wantValue(t *testing.T, rec *substrate.Record, property string, want any) {
	t.Helper()
	if got := rec.Properties[property]; !reflect.DeepEqual(got, want) {
		t.Fatalf("%s = %v, want %v", property, got, want)
	}
}

// wantFrom holds a property to the cards its mark names.
func wantFrom(t *testing.T, rec *substrate.Record, property string, cards ...string) {
	t.Helper()
	var want, got []string
	for _, c := range cards {
		want = append(want, vocabulary.RecordPath(kindCard, fid(c)))
	}
	slices.Sort(want)
	for _, l := range rec.Marks[property].DerivedFrom {
		got = append(got, l.Ref)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%s comes from %v, want %v", property, got, want)
	}
}

func TestAPageComputesAPersonItStatesAgainOnce(t *testing.T) {
	t.Parallel()
	r := newRoster(t)
	ada := card("Ada", []any{"ada@example.com"}, nil)
	r.page(t, r.states("book", ada))

	once := r.sent(readsSources, func() { r.page(t, r.states("book", ada)) })
	if once == 0 {
		t.Fatal("a card that is stated again reads no source, so the count proves nothing")
	}
	// Each notice is a new record of a kind no mapping names.
	often := r.sent(readsSources, func() {
		r.page(t,
			r.states("book", ada), writes(kindNotice, "n1", map[string]any{"text": "one"}),
			r.states("book", ada), writes(kindNotice, "n2", map[string]any{"text": "two"}),
			r.states("book", ada))
	})
	if often != once {
		t.Fatalf("three statements of one card read the sources %d times, one reads them %d times", often, once)
	}
}

// What moves between two statements of a card is seen by the second.
func TestAPageComputesAPersonAgainOnceSomethingMoved(t *testing.T) {
	t.Parallel()
	// Ada's card lists an address Bob holds, so she does not hold it.
	ada := card("Ada", []any{"ada@example.com", "bob@example.com"}, nil)
	both := []any{"ada@example.com", "bob@example.com"}
	for _, tc := range []struct {
		name string
		move func(roster, *txn) error
		// restated is whether the page states the card again after the move:
		// a merge and a release compute the member themselves.
		restated bool
		want     map[string]any
	}{
		{"the other member gives the address up", func(r roster, tx *txn) error {
			_, err := tx.patch(r.bob, substrate.PatchInput{Properties: map[string]any{"emails": nil}})
			return err
		}, true, map[string]any{"name": "Ada the Great", "emails": both}},
		{"the other member is deleted", func(r roster, tx *txn) error {
			return tx.applyEffect(effect{Action: effectDelete, Type: kindMember, ID: r.bob.ID})
		}, true, map[string]any{"name": "Ada the Great", "emails": both}},
		{"the other member is merged into her", func(r roster, tx *txn) error {
			return tx.applyEffect(effect{Action: effectMerge, Type: kindMember, ID: r.ada.ID, Loser: r.bob.ID})
		}, false, map[string]any{"name": "Ada the Great", "emails": both}},
		{"her name is released", func(r roster, tx *txn) error {
			_, err := tx.markAction(actionRelease, kindMember, r.ada.ID, substrate.MarkInput{Properties: []string{"name"}})
			return err
		}, false, map[string]any{"name": "Ada", "emails": []any{"ada@example.com"}}},
		{"another card of hers changes", func(r roster, tx *txn) error {
			return r.states("other", card("Ada", []any{"new@example.com"}, nil))(tx)
		}, false, map[string]any{"name": "Ada the Great", "emails": []any{"new@example.com", "ada@example.com"}}},
		// The line's end takes the pin out with the value (fold.go
		// settleTakenOut), after a recompute that yielded to it.
		{"a line ends that took her name out", func(r roster, tx *txn) error {
			if _, err := tx.fold(foldOp{Kind: foldRecord, Ref: kindMember, ID: r.ada.ID, Delta: &rowDelta{Del: []string{"name"}}}); err != nil {
				return err
			}
			if err := tx.recompute(r.ada); err != nil {
				return err
			}
			return tx.appendChange(tx.actor, substrate.OpPatch, r.ada.ID, kindMember, map[string]any{})
		}, true, map[string]any{"name": "Ada", "emails": []any{"ada@example.com"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newRoster(t)
			r.page(t, r.states("other", card("Ada", nil, nil)))
			r.page(t, r.states("book", ada))
			if _, err := r.Patch(context.Background(), substrate.ActorPerson, kindMember, r.ada.ID,
				substrate.PatchInput{Properties: map[string]any{"name": "Ada the Great"}}); err != nil {
				t.Fatal(err)
			}
			steps := []func(*txn) error{
				r.states("book", ada), r.states("book", ada),
				func(tx *txn) error { return tc.move(r, tx) },
			}
			if tc.restated {
				steps = append(steps, r.states("book", ada))
			}
			r.page(t, steps...)
			rec := r.settledAda(t)
			for _, property := range sortedKeys(tc.want) {
				wantValue(t, rec, property, tc.want[property])
			}
		})
	}
}

// A vocabulary apply clears a kind's offers and derives them again by a
// recompute of each record, and none of that is an effect: a member the
// backfill already computed is computed again.
func TestAVocabularyApplyComputesAPersonItsBackfillComputed(t *testing.T) {
	t.Parallel()
	r := newRoster(t)
	r.page(t, r.states("book", card("Ada", []any{"ada@example.com"}, nil)))
	r.page(t, writes(kindBadge, "badge", map[string]any{"email": "ada@example.com"}))
	r.page(t, writes(kindBadge, "spare", map[string]any{"email": "ada@example.com"}))

	offers := func() (n int) {
		if err := r.db.QueryRowContext(context.Background(),
			`SELECT count(*) FROM property_offers WHERE record_kind = $1 AND record_id = $2`, r.ada.Kind, r.ada.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := offers()
	r.declare(t, true)
	if after := offers(); before == 0 || after != before {
		t.Fatalf("Ada has %d offers after the apply and had %d", after, before)
	}
	r.settledAda(t)
}

// What counts as a move: every effect but a value or a mark of a kind no
// mapping names. A unit is one, which a mapping's where may compare by.
func TestWhatMovesAPersonForAPage(t *testing.T) {
	t.Parallel()
	r := newRoster(t)
	for _, tc := range []struct {
		op   foldOp
		want bool
	}{
		{foldOp{Kind: foldRecord, Ref: kindNotice}, false},
		{foldOp{Kind: foldMark, Ref: kindNotice}, false},
		{foldOp{Kind: foldUnmark, Ref: kindNotice}, false},
		{foldOp{Kind: foldRecord, Ref: kindCard}, true},
		{foldOp{Kind: foldRecord, Ref: kindMember}, true},
		{foldOp{Kind: foldMark, Ref: kindMember}, true},
		{foldOp{Kind: foldUnmark, Ref: kindMember}, true},
		{foldOp{Kind: foldRecord, Ref: vocabulary.KindUnit}, true},
		{foldOp{Kind: foldRecord, Ref: vocabulary.KindConversion}, true},
		{foldOp{Kind: foldTombstone, Ref: kindNotice}, true},
		{foldOp{Kind: foldPurge, Ref: kindNotice}, true},
		{foldOp{Kind: foldFormerID, Ref: kindNotice}, true},
		{foldOp{Kind: foldResync, Ref: kindNotice}, true},
	} {
		tx := &txn{ds: r.dataset, recomputed: map[eref]txnStand{r.ada: {}}}
		if tx.countMove(tc.op); (tx.moves > 0) != tc.want {
			t.Errorf("%s of %s moved %v, want %v", tc.op.Kind, tc.op.Ref, tx.moves > 0, tc.want)
		}
	}
}

// A value is looked up only where the answer decides, and what is decided is
// what a look at every value would decide.
func TestARecomputeAsksOnlyWhatDecides(t *testing.T) {
	t.Parallel()
	hers, his := []any{"ada@example.com"}, []any{"bob@example.com"}
	first := card("Ada", hers, []any{"ace"})
	second := card("Ada E.", hers, []any{"countess"})
	ace, bobby := []any{"ace"}, []any{"ace", "bobby"}
	for _, tc := range []struct {
		name string
		// latest is what the card written last says.
		latest map[string]any
		// pin is the property the owner keeps as the sync left it.
		pin   string
		asked int
		// property has the value and comes from the cards named.
		property string
		value    any
		from     []string
	}{
		// "countess" is asked about in every case: a list's item.
		{name: "the newest name is held", latest: card("A. Example", nil, ace), asked: 1, property: "name", value: "A. Example", from: []string{"latest"}},
		{name: "another member holds the newest name", latest: card("Bob", nil, ace), asked: 2, property: "name", value: "Ada E.", from: []string{"second"}},
		{name: "two cards offer the name", latest: card("Ada", nil, ace), asked: 1, property: "name", value: "Ada", from: []string{"first", "latest"}},
		{name: "a pinned name", latest: card("Bob", nil, ace), pin: "name", asked: 1, property: "name", value: "Ada E.", from: []string{"second"}},
		{name: "another member holds an address", latest: card("Ada", his, ace), asked: 2, property: "emails", value: hers, from: []string{"first", "second"}},
		{name: "pinned addresses", latest: card("Ada", his, ace), pin: "emails", asked: 1, property: "emails", value: hers, from: []string{"first", "second"}},
		{name: "another member holds a nickname", latest: card("Ada", nil, bobby), asked: 2, property: "nicknames", value: ace, from: []string{"first", "latest"}},
		{name: "pinned nicknames", latest: card("Ada", nil, bobby), pin: "nicknames", asked: 2, property: "nicknames", value: ace, from: []string{"first", "latest"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newRoster(t)
			r.page(t, r.states("first", first))
			r.page(t, r.states("second", second))
			r.page(t, r.states("latest", tc.latest))
			if tc.pin != "" {
				if _, err := r.Pin(context.Background(), substrate.ActorPerson, kindMember, r.ada.ID,
					substrate.MarkInput{Properties: []string{tc.pin}}); err != nil {
					t.Fatal(err)
				}
			}
			if got := r.sent(readsHolders, func() { r.page(t, r.states("first", first)) }); got != tc.asked {
				t.Errorf("the recompute asked who holds a value %d times, want %d", got, tc.asked)
			}
			rec := r.settledAda(t)
			wantValue(t, rec, tc.property, tc.value)
			wantFrom(t, rec, tc.property, tc.from...)
		})
	}
}
