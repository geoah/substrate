package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func (a *app) applyCommand() *cobra.Command {
	var files []string
	var as string
	var asMine, allowDataLoss, holdWaiting bool
	cmd := &cobra.Command{
		Use:   "apply -f FILE",
		Short: "Create or update records from manifests",
		Long: `Apply one or more YAML manifests (--- separated, "-" reads stdin).

Every document wears the envelope — kind, metadata, data:

  kind: samples.substrate.reamde.dev/tasks/task             # the kind reference, in full
  metadata:
    id: t9                               # the record id; omit to create
    labels:
      owner/pinned: true
  data:
    properties:
      name: Send rack layout to Alex
      dueAt: 2026-08-08T00:00:00Z
      detail: "rack layout"
      source: samples.substrate.reamde.dev/calendar/transcript/f81k

Record documents are written one at a time, in file order, and the first
one refused stops the run with nothing after it written. Apply reads each
record before writing it, to print created, updated or unchanged, and sends
those reads up to eight documents ahead. A request answered 429 is sent
again after its Retry-After.

The kind is the full reference, ` + "`<authority>/<package>/<name>`" + `; a bare
name is refused by the substrate, naming the kinds it declares under that
word. A document with ` + "`metadata.id`" + `
is PUT at that id, which updates the record there; without one it is POSTed
to the records route, which assigns one. A new record of a kind that is not
` + "`internal`" + ` takes the id the substrate assigns: a PUT that would create
it under any id but a minted one (26 lowercase Crockford base32 characters,
or a lowercase UUID)
is refused. The
` + "`status`" + ` block written by ` + "`substratectl get -o yaml`" + ` is ignored, so
get output is directly apply-able.

Everything authored is a property: ` + "`body`" + ` and the temporal
properties sit in ` + "`data.properties`" + ` beside the declared ones, and so
does a state's current value — which apply cannot move: a transition is
` + "`substratectl patch --state <name>=<state>`" + `. So does
` + "`title`" + `, on a kind that stores one; a kind declaring a
` + "`displayTemplate`" + ` renders its title instead (` + "`task`" + ` from
` + "`name`" + `, above) and drops a written one.

A pointer at another record is a property too: a ` + "`type: reference`" + `
property holds the target's ` + "`<kind>/<id>`" + ` path (` + "`source`" + `,
above), or a list of them where the declaration says ` + "`repeated`" + `.
` + "`metadata.ifVersion`" + ` refuses the write unless the stored version is
that one.

Schema documents apply too (schema is records): a document declared into
core with one of the nine schema kinds (authority, kind, trait,
propertytype, recordmapping, function, agent, actor, bundle)
rides the batch schema verb — the whole input's schema documents are one
transaction, every one admitted by the loader or none, active on commit.

Each one is a whole declaration there. A declaration naming neither
` + "`data.authority`" + ` nor ` + "`data.package`" + ` is a change to the
stored one instead: apply reads it, replaces the keys the document writes and
sends the result, so this flips one key of an agent and keeps the rest:

  kind: substrate.reamde.dev/core/agent
  metadata:
    id: <authority>/llm/helper
  data:
    hiddenFromChat: true

A document naming either key is sent as written, and a key it leaves out is
dropped from the declaration.

--as <authority> REHOMES the input first: every mention of the one authority
the documents are authored under is rewritten to the one named, which is what
importing a shipped sample by hand takes (` + "`substratectl import`" + ` does
the same server-side). ` + "`--as-mine`" + ` uses the authority this context
logged in with. The input must be authored under a single authority, the
target must be one a repository may own, and core references are untouched.
When the input carries a package document, the request names the package it
was authored as (` + "`origin`" + `), and the server stamps the landed copy
with it as an import would: the catalog then previews the copy's upgrades,
and a later --as apply over a copy you edited since is refused until it is
confirmed, exactly like a re-import. One package per run: an input carrying
several package documents is refused, because one request names one origin.
What is rehomed was written by somebody else, so it chooses none of your saved
secrets: a record document that refers to one, or that writes one, is refused
before anything is sent. The server refuses one that names a secret by its
bare name, as it writes the record.

A vocabulary change that removes values from stored records (a dropped property
records still carry, an enum value renamed onto one the declaration keeps) is
refused until it is confirmed. --allow-data-loss previews the plan first
(` + "`POST /api/v1/vocabulary/plan`" + `), prints the steps that remove
values with the records each touches, and confirms exactly that plan: a write
in between to a record the plan rewrites or a declaration it converts, or a
plan that reads differently, is refused again. Writes elsewhere do not refuse
it.
The removed values stay in the changelog.

A recordmapping onto one of the package's own kinds from a kind this
repository does not have refuses the whole vocabulary batch.
--hold-waiting-mappings holds each such mapping back instead, applies the
rest, and prints one line per mapping held with the source kind it waits on;
apply the same files again once that kind's provider is installed. A mapping
whose source kind is present but does not fit it still refuses the batch.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if len(files) == 0 {
				return errors.New("no input: pass -f FILE (or -f - for stdin)")
			}
			docs, vocabularyDocs, err := a.readDocuments(files)
			if err != nil {
				return err
			}
			if asMine {
				if as != "" {
					return errors.New("--as and --as-mine both name where to rehome: pass one")
				}
				// The authority the context already knows, so importing a
				// sample by hand does not make anybody retype their own name
				// and mistype it.
				if as, err = a.contextAuthority(); err != nil {
					return err
				}
			}
			// The origin a rehomed input claims (decision record 0070): the
			// package it was authored as, which the server stamps on the
			// landed copy exactly as `substratectl import` does. Empty when
			// nothing is rehomed or the input carries no package document.
			var origin string
			if as != "" {
				if origin, err = rehomeInput(docs, vocabularyDocs, as); err != nil {
					return err
				}
				if err := refuseSavedSecrets(docs); err != nil {
					return err
				}
				for _, d := range docs {
					d.rehomed = true
				}
			}
			if len(docs) == 0 && len(vocabularyDocs) == 0 {
				return errors.New("no documents found in the input")
			}
			cl, err := a.client()
			if err != nil {
				return err
			}
			// Schema documents travel first, as ONE batch — every document
			// admitted or none — so the record documents behind them can use
			// the types they declare.
			if len(vocabularyDocs) > 0 {
				if err := completePartialDeclarations(cmd.Context(), cl, vocabularyDocs); err != nil {
					return err
				}
				opts := vocabularyOptions{origin: origin, holdWaiting: holdWaiting}
				if err := a.applySchemaDocuments(cmd.Context(), cl, vocabularyDocs, allowDataLoss, opts); err != nil {
					return err
				}
			}
			return a.applyRecordDocuments(cmd.Context(), cl, docs)
		},
	}
	cmd.Flags().StringArrayVarP(&files, "filename", "f", nil, "YAML file to apply, or - for stdin (repeatable)")
	cmd.Flags().StringVar(&as, "as", "", "rehome the input under this authority before applying it")
	// A separate spelling rather than an optional value for `--as`: pflag
	// treats a string flag's empty NoOptDefVal as "a value is required", so
	// `--as` alone would be a usage error rather than a default.
	cmd.Flags().BoolVar(&asMine, "as-mine", false, "rehome the input under this repository's own authority")
	cmd.Flags().BoolVar(&allowDataLoss, "allow-data-loss", false, "preview the vocabulary change and confirm the plan even where it removes values from stored records")
	cmd.Flags().BoolVar(&holdWaiting, "hold-waiting-mappings", false, "hold back each suggested recordmapping whose source kind this repository does not have, and apply the rest")
	return cmd
}

// contextAuthority is the repository the current context recorded at register
// or login, which IS its authority: what `--as-mine` rehomes onto. A context
// written before the field existed carries none, and `--as` then has to be
// spelled out.
func (a *app) contextAuthority() (string, error) {
	ctx, err := a.resolveContext()
	if err != nil {
		return "", err
	}
	if ctx.Repository == "" {
		return "", errors.New("this context records no repository: pass --as <authority>, or log in again to store it")
	}
	return ctx.Repository, nil
}

// rehomeInput rewrites every mention of the authority the input is authored
// under to `to`, in place: the client-side half of a sample import (decision
// record 0048). The walk is the server's own (vocabulary.RehomeAuthority) over
// the WHOLE document, labels and annotations included, so a file applied this
// way lands exactly what `substratectl import` would. It answers the ORIGIN
// the rehomed input claims (decision record 0070): the one package document's
// id as authored, or "" when the input carries none or several, since the
// stamp lands on one package row.
func rehomeInput(docs []*document, vocabularyDocs []map[string]any, to string) (string, error) {
	if err := rehomeTarget(to); err != nil {
		return "", err
	}
	from, err := authoredAuthority(vocabularyDocs)
	if err != nil {
		return "", err
	}
	if from == to {
		return "", nil
	}
	origin, err := authoredPackage(vocabularyDocs)
	if err != nil {
		return "", err
	}
	rehomedVocabulary, err := vocabulary.RehomeAuthority(vocabularyDocs, from, to)
	if err != nil {
		return "", err
	}
	copy(vocabularyDocs, rehomedVocabulary)
	for _, d := range docs {
		// The WHOLE record document goes through the walk, not three of its
		// fields: a label key, an annotation value and a property alike can
		// spell the authority, and one left behind is a document naming a
		// package this repository does not have.
		wrapped := map[string]any{
			"kind":        d.Kind,
			"id":          d.Metadata.ID,
			"labels":      d.Metadata.Labels,
			"annotations": d.Metadata.Annotations,
			"properties":  d.Data.Properties,
		}
		rehomedDoc, err := vocabulary.RehomeAuthority([]map[string]any{wrapped}, from, to)
		if err != nil {
			return "", err
		}
		out := rehomedDoc[0]
		d.Kind, _ = out["kind"].(string)
		d.Metadata.ID, _ = out["id"].(string)
		d.Metadata.Labels, _ = out["labels"].(map[string]any)
		d.Metadata.Annotations, _ = out["annotations"].(map[string]any)
		d.Data.Properties, _ = out["properties"].(map[string]any)
	}
	return origin, nil
}

// savedSecretKind is the kind whose records of one name are the owner's saved
// secrets (decision record 0360).
const savedSecretKind = corePackage + "/secret"

// refuseSavedSecrets holds a rehomed input to choosing none of the owner's
// saved secrets. Apply writes with the owner's own hand, which is the one hand
// the server lets choose what uses a secret, and the file is somebody else's:
// one that points a connection of its own at a secret would receive it.
//
// The server refuses the same (PutInput.Rehomed), and it alone knows which
// property takes a bare id for a secret. This check comes before anything is
// sent, so what it does see leaves nothing half applied.
func refuseSavedSecrets(docs []*document) error {
	for _, d := range docs {
		if d.Kind == savedSecretKind && !strings.Contains(d.Metadata.ID, "/") {
			return fmt.Errorf("%s writes a saved secret of yours (%s %s): a rehomed file may not. Take it out of the file and save the secret yourself", d.where, d.Kind, d.Metadata.ID)
		}
		if name := savedSecretIn(d.Data.Properties); name != "" {
			return fmt.Errorf("%s (%s %s) refers to your saved secret %q: a rehomed file may not choose what uses one. Take the reference out of the file and choose the secret afterwards, on the record's page", d.where, d.Kind, d.Metadata.ID, name)
		}
	}
	return nil
}

// savedSecretIn is the name of the first saved secret that a value refers to
// anywhere, or "": a reference is the record's path as text, or an object that
// holds it.
func savedSecretIn(v any) string {
	switch v := v.(type) {
	case string:
		if name, ok := strings.CutPrefix(strings.TrimSpace(v), savedSecretKind+"/"); ok && !strings.Contains(name, "/") {
			return name
		}
	case []any:
		for _, item := range v {
			if name := savedSecretIn(item); name != "" {
				return name
			}
		}
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if name := savedSecretIn(v[k]); name != "" {
				return name
			}
		}
	}
	return ""
}

// authoredPackage is the id of the ONE package document the input carries, as
// authored: the origin a rehomed copy claims. An input with no package
// document lands no package row to stamp and answers "". One with several is
// several copies, which the request's one `origin` cannot name, and letting
// it through would replace every one of them unstamped and unconfirmed
// (decision record 0070), so it is refused: one package per run.
func authoredPackage(vocabularyDocs []map[string]any) (string, error) {
	var found []string
	for _, d := range vocabularyDocs {
		if kind, _ := d["kind"].(string); kind != corePackage+"/"+vocabulary.DocPackage {
			continue
		}
		if id := mapString(d["metadata"], "id"); id != "" {
			found = append(found, id)
		}
	}
	switch len(found) {
	case 0:
		return "", nil
	case 1:
		return found[0], nil
	default:
		sort.Strings(found)
		return "", fmt.Errorf("--as rehomes one package per run, and the input carries %s: apply one package per run, so each copy is stamped with its origin and confirmed on its own", strings.Join(found, " and "))
	}
}

// rehomeTarget holds `--as` to an authority a REPOSITORY may own. The grammar
// is the one registration takes (vocabulary.ValidRepositoryAuthority), and the
// publisher's own name is refused outright: `substrate.reamde.dev` and
// everything under it is where the shipped vocabulary publishes, so a closure
// rehomed there reads as the substrate's own and the server refuses it anyway
// (engine authorizeNewPackage). Saying so here names the flag that did it.
func rehomeTarget(to string) error {
	if !vocabulary.ValidRepositoryAuthority(to) {
		return fmt.Errorf("--as %s is not an authority a repository may own: pass a DNS-style name (my.example.com)", to)
	}
	if to == publisherAuthority || strings.HasSuffix(to, "."+publisherAuthority) {
		return fmt.Errorf("--as %s is under %s, where the shipped vocabulary publishes: rehome onto your own authority instead",
			to, publisherAuthority)
	}
	return nil
}

// publisherAuthority is the name the shipped vocabulary publishes under. The
// server refuses a repository claiming it; this is the same rule said before
// the request leaves.
const publisherAuthority = "substrate.reamde.dev"

// authoredAuthority is the ONE authority the input's declarations are written
// under, which is what --as rewrites. Data records are not asked: a shipped
// trigger is
// a record of a CORE kind and names the closure's authority only inside its
// properties, so reading them would find core and refuse a legal input.
func authoredAuthority(vocabularyDocs []map[string]any) (string, error) {
	seen := map[string]bool{}
	var found []string
	for _, d := range vocabularyDocs {
		authority := mapString(d["data"], "authority")
		if authority == "" {
			authority, _, _ = vocabulary.SplitKindRef(mapString(d["metadata"], "id"))
		}
		if authority == "" || seen[authority] {
			continue
		}
		seen[authority] = true
		found = append(found, authority)
	}
	switch len(found) {
	case 0:
		return "", errors.New("--as needs a declaration to rehome: the input carries none naming an authority of its own")
	case 1:
		return found[0], nil
	default:
		sort.Strings(found)
		return "", fmt.Errorf("--as rehomes one authority, but the input declares under %s", strings.Join(found, " and "))
	}
}

func mapString(v any, key string) string {
	m, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	s, _ := m[key].(string)
	return s
}

// readDocuments parses the input streams, splitting the two planes: schema
// documents (the nine kinds declared into core) ride the batch apply verb as
// raw envelope maps; everything else is a record document.
func (a *app) readDocuments(files []string) ([]*document, []map[string]any, error) {
	var docs []*document
	var vocabularyDocs []map[string]any
	for _, name := range files {
		var r io.Reader
		if name == "-" {
			r = a.in
		} else {
			f, err := os.Open(name)
			if err != nil {
				return nil, nil, fmt.Errorf("open %s: %w", name, err)
			}
			defer f.Close()
			r = f
		}
		dec := yaml.NewDecoder(r)
		for i := 1; ; i++ {
			var node yaml.Node
			err := dec.Decode(&node)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, nil, fmt.Errorf("parse %s: %w", name, err)
			}
			body := unwrapNode(&node)
			if emptyNode(body) {
				continue
			}
			if isSchemaDocument(body) {
				var raw map[string]any
				if err := body.Decode(&raw); err != nil {
					return nil, nil, fmt.Errorf("parse %s: %w", documentRef(name, i), err)
				}
				vocabularyDocs = append(vocabularyDocs, raw)
				continue
			}
			d, err := nodeDocument(body, documentRef(name, i))
			if err != nil {
				return nil, nil, err
			}
			d.where = documentRef(name, i)
			docs = append(docs, d)
		}
	}
	return docs, vocabularyDocs, nil
}

// completePartialDeclarations turns each PARTIAL declaration into a whole one,
// in place. /vocabulary/apply takes a declaration whole, and every whole one
// names its `data.authority` and `data.package`, so a document naming neither
// could only ever be refused. Apply is put, which merges: such a document is
// laid over the stored declaration it names, each key it writes replacing that
// key whole, the way a record put replaces the properties it names and keeps
// the rest. A document naming either key is whole and is sent untouched, so
// dropping a key from a file still drops it from the declaration.
//
// A declaration keeps its keys straight under `data`, and a record keeps them
// under `data.properties`. On a declaration that has no `properties` key of
// its own (an agent, a function, a bundle) a `data.properties` block can only
// be the record habit, so its keys are read as the declaration's.
func completePartialDeclarations(ctx context.Context, cl *client, docs []map[string]any) error {
	for _, doc := range docs {
		short, id, ok := partialDeclaration(doc)
		if !ok {
			continue
		}
		kind, _ := doc["kind"].(string)
		admitted := vocabulary.DeclarationDataKeys(short)
		data, _ := doc["data"].(map[string]any)
		if data == nil {
			data = map[string]any{}
		}
		meta, _ := doc["metadata"].(map[string]any)
		if props, ok := data["properties"].(map[string]any); ok && !admitted["properties"] {
			delete(data, "properties")
			for k, v := range props {
				data[k] = v
			}
		}
		stored, _, err := cl.get(ctx, vocabulary.PackageCore, short, id)
		if err != nil {
			var ae *apiError
			if errors.As(err, &ae) && ae.Status == 404 {
				return fmt.Errorf("%s %s: no such declaration to change, and a new one names data.authority and data.package", kind, id)
			}
			return err
		}
		whole := declarationDocumentOf(short, stored, nil)
		for k, v := range data {
			whole.Data[k] = v
		}
		doc["data"] = whole.Data
		if meta == nil {
			meta = map[string]any{"id": id}
			doc["metadata"] = meta
		}
		if _, ok := meta["labels"]; !ok && len(whole.Metadata.Labels) > 0 {
			meta["labels"] = whole.Metadata.Labels
		}
		if _, ok := meta["annotations"]; !ok && len(whole.Metadata.Annotations) > 0 {
			meta["annotations"] = whole.Metadata.Annotations
		}
	}
	return nil
}

// partialDeclaration reports whether doc is a PARTIAL declaration, the kind
// of one and its id: a declaration kind that admits `data.authority` and
// `data.package`, naming neither, at an id. Apply completes such a document
// from the stored declaration before sending it, and `validate`, which reads
// nothing stored, leaves it unchecked; both ask here, so they agree on which
// documents those are. A document with no id has nothing stored to complete
// it from and is sent as written, where the loader's refusal names what a new
// declaration needs.
func partialDeclaration(doc map[string]any) (short, id string, ok bool) {
	kind, _ := doc["kind"].(string)
	short, ok = declarationKindOf(kind)
	if !ok {
		return "", "", false
	}
	admitted := vocabulary.DeclarationDataKeys(short)
	if !admitted["authority"] || !admitted["package"] {
		return "", "", false
	}
	data, _ := doc["data"].(map[string]any)
	if _, whole := data["authority"]; whole {
		return "", "", false
	}
	if _, whole := data["package"]; whole {
		return "", "", false
	}
	meta, _ := doc["metadata"].(map[string]any)
	id, _ = meta["id"].(string)
	if id == "" {
		return "", "", false
	}
	return short, id, true
}

// isSchemaDocument recognizes a schema manifest by its envelope: a record of
// one of the core meta-kinds.
func isSchemaDocument(node *yaml.Node) bool {
	var probe struct {
		Kind string `yaml:"kind"`
	}
	if err := node.Decode(&probe); err != nil {
		return false
	}
	return vocabulary.KindPackage(probe.Kind) == vocabulary.PackageCore &&
		vocabulary.VocabularyDocumentKind(vocabulary.KindName(probe.Kind))
}

// applySchemaDocuments sends one schema batch and prints what landed. With
// allowDataLoss it previews the batch first and, where the plan is lossy or
// replaces a copy edited since its origin stamp (decision record 0070), prints
// what goes and confirms that plan and no other: the consent the server takes
// is the preview's hash and changelog head, so a bare "yes" is never sent
// (decision 0067). A plan that loses nothing needs no consent and is applied
// as it is. `opts.origin` is the package a rehomed input was authored as, or
// "", and `opts.holdWaiting` asks the door to hold back waiting mappings.
func (a *app) applySchemaDocuments(ctx context.Context, cl *client, docs []map[string]any, allowDataLoss bool, opts vocabularyOptions) error {
	origin := opts.origin
	shape := batchShape(docs)
	var confirm *substrate.ConversionConfirm
	if allowDataLoss {
		var plan *substrate.VocabularyPlan
		err := a.whileWaiting("previewing "+shape, func() (err error) {
			plan, err = cl.planVocabulary(ctx, docs, opts)
			return err
		})
		if err != nil {
			return err
		}
		if plan.Lossy || plan.DiscardsEdits {
			fmt.Fprintf(a.out, "confirming plan %s at changelog seq %d, which %s:\n", plan.PlanHash, plan.ChangelogSeq,
				lossWords(&substrate.BundleUpgrade{ConversionPlan: plan.ConversionPlan, DiscardsEdits: plan.DiscardsEdits}))
			if plan.DiscardsEdits {
				fmt.Fprintf(a.out, "  replaces your copy of %s whole: the declarations edited since it was imported go with it\n", origin)
			}
			for _, s := range plan.Steps {
				if s.Lossy {
					fmt.Fprintf(a.out, "  %s\n", stepLine(s))
				}
			}
			confirm = &substrate.ConversionConfirm{PlanHash: plan.PlanHash, ChangelogSeq: plan.ChangelogSeq}
		}
	}
	var applied *vocabularyApplied
	err := a.whileWaiting("applying "+shape, func() (err error) {
		applied, err = cl.applyVocabulary(ctx, docs, confirm, opts)
		return err
	})
	if err != nil {
		return err
	}
	for _, e := range applied.Records {
		fmt.Fprintf(a.out, "%s/%s applied\n", vocabulary.KindName(e.Kind), e.ID)
	}
	for _, m := range applied.HeldMappings {
		fmt.Fprintf(a.out, "%s/%s held: waits on %s from %s (install it, then apply again)\n", vocabulary.DocRecordMapping, m.ID, m.From, m.Package)
	}
	return nil
}

// progressEvery is how often a vocabulary request still in flight says so.
// The server admits a batch in one transaction and answers only at its end,
// which on a large repository is minutes (issue 720).
const progressEvery = 10 * time.Second

// whileWaiting runs call and, until it returns, prints what is in flight and
// how long it has taken to errOut once per progressEvery. The lines go to
// stderr and never to stdout, so a script reading the summary reads what it
// always did, and none prints when the answer comes inside one interval. The
// printer has stopped by the time whileWaiting returns, so no progress line
// lands after the summary.
func (a *app) whileWaiting(what string, call func() error) error {
	if a.progressEvery <= 0 {
		return call()
	}
	started := a.now()
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		tick := time.NewTicker(a.progressEvery)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				fmt.Fprintf(a.errOut, "%s, %s elapsed\n", what, a.now().Sub(started).Round(time.Second))
			}
		}
	}()
	err := call()
	close(stop)
	<-stopped
	return err
}

// batchShape counts a vocabulary batch for its progress line: "96 documents
// in 12 packages". A package is one declaration's data.authority and
// data.package together; a batch whose documents name no package (an
// authority document alone) is counted in documents only.
func batchShape(docs []map[string]any) string {
	packages := map[string]bool{}
	for _, d := range docs {
		authority, pkg := mapString(d["data"], "authority"), mapString(d["data"], "package")
		if authority != "" && pkg != "" {
			packages[authority+"/"+pkg] = true
		}
	}
	shape := countOf(len(docs), "document")
	if len(packages) > 0 {
		shape += " in " + countOf(len(packages), "package")
	}
	return shape
}

// countOf is "1 document" and "2 documents".
func countOf(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// documentRef names a document for error messages: "task.yaml document 2",
// and "stdin document 1" for the "-" stream.
func documentRef(file string, index int) string {
	if file == "-" {
		file = "stdin"
	}
	return fmt.Sprintf("%s document %d", file, index)
}

// applyLookahead is how many prior reads apply has in flight ahead of the
// write it is on. Only reads run ahead: the writes go one at a time in file
// order, because a failed document stops the run and no document after it
// may have been written, and because a later document may reference an
// earlier one (a `mustExist` reference is refused while its target is
// absent).
const applyLookahead = 8

// applyRateRetries bounds how often one request is sent again after a 429.
// The person's rate refuses before the handler runs, so a refused write
// wrote nothing and sending it again is safe.
const applyRateRetries = 30

// priorRead is one document's read of the record it is about to write,
// started ahead of its turn.
type priorRead struct {
	done chan struct{}
	rec  *substrate.Record
	err  error
}

// applyRecordDocuments writes the record documents in file order and stops at the
// first failure. The read of each record before its write, which tells
// unchanged from updated (a PUT answers 200 for both), is sent up to
// applyLookahead documents ahead, so a write does not wait on its own read.
// A document whose record an earlier document of the input also writes
// reads at its turn, after that write, as every document did before.
func (a *app) applyRecordDocuments(ctx context.Context, cl *client, docs []*document) error {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()

	cols := make([]collection, len(docs))
	colErrs := make([]error, len(docs))
	priors := make([]*priorRead, len(docs))
	seen := map[string]bool{}
	for i, d := range docs {
		cols[i], colErrs[i] = a.collectionForKind(ctx, d.Kind)
		if colErrs[i] != nil || d.Metadata.ID == "" {
			continue
		}
		key := cols[i].ref(d.Metadata.ID)
		if !seen[key] {
			priors[i] = &priorRead{done: make(chan struct{})}
		}
		seen[key] = true
	}
	slots := make(chan struct{}, applyLookahead)
	wg.Go(func() {
		for i, p := range priors {
			if p == nil {
				continue
			}
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			wg.Go(func() {
				defer close(p.done)
				p.rec, p.err = readPrior(ctx, cl, cols[i], docs[i].Metadata.ID)
			})
		}
	})

	for i, d := range docs {
		in, err := d.putInput()
		if err != nil {
			return err
		}
		if colErrs[i] != nil {
			return colErrs[i]
		}
		col, id := cols[i], d.Metadata.ID
		var prior *substrate.Record
		if id != "" {
			in.ID = id
			if p := priors[i]; p != nil {
				// A canceled run starts no more reads, so their channels
				// never close.
				select {
				case <-p.done:
				case <-ctx.Done():
					return ctx.Err()
				}
				<-slots
				prior, err = p.rec, p.err
			} else {
				prior, err = readPrior(ctx, cl, col, id)
			}
			if err != nil {
				return err
			}
		}
		e, err := withRateRetry(ctx, func() (*substrate.Record, error) {
			return cl.put(ctx, col.pkg(), col.Name, id, in)
		})
		if err != nil {
			var ae *apiError
			if d.rehomed && errors.As(err, &ae) && ae.Status == http.StatusBadRequest && strings.Contains(ae.Error(), `unknown field "rehomed"`) {
				return fmt.Errorf("%s: this server is older than substratectl and cannot tell a file of somebody else's from your own choice of a secret. Update the server, then apply the file again: %w", d.where, err)
			}
			return err
		}
		fmt.Fprintf(a.out, "%s %s\n", col.ref(e.ID), applyVerb(prior, e))
	}
	return nil
}

// readPrior reads the record a document is about to write; nil when there is
// none.
func readPrior(ctx context.Context, cl *client, col collection, id string) (*substrate.Record, error) {
	prior, err := withRateRetry(ctx, func() (*substrate.Record, error) {
		e, _, err := cl.get(ctx, col.pkg(), col.Name, id)
		return e, err
	})
	if err != nil {
		var ae *apiError
		if !errors.As(err, &ae) || ae.Status != http.StatusNotFound {
			return nil, err
		}
		return nil, nil
	}
	return prior, nil
}

// withRateRetry sends a request again while the server answers 429, after
// the Retry-After it names (a second when it names none), so a run that the
// person's request rate paces is slowed and not failed.
func withRateRetry(ctx context.Context, call func() (*substrate.Record, error)) (*substrate.Record, error) {
	for attempt := 0; ; attempt++ {
		e, err := call()
		var ae *apiError
		if err == nil || attempt == applyRateRetries || !errors.As(err, &ae) || ae.Status != http.StatusTooManyRequests {
			return e, err
		}
		wait := time.Second
		if secs, perr := strconv.Atoi(ae.RetryAfter); perr == nil && secs > 0 {
			wait = time.Duration(secs) * time.Second
		}
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return e, err
		}
	}
}

// applyVerb names what the write did: unchanged when the returned version
// matches what was read (no-op suppression leaves the version still),
// created for a first write, updated otherwise.
func applyVerb(prior, e *substrate.Record) string {
	if prior != nil {
		if prior.Version == e.Version {
			return "unchanged"
		}
		return "updated"
	}
	if e.Version <= 1 {
		return "created"
	}
	return "updated"
}
