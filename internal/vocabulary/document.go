package vocabulary

import (
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// The manifest envelope. Every schema resource — an authority, a package, a
// kind, a trait, a custom property type, an actor — is one document in a `---`
// separated stream, and every document wears the same four keys. The unit is
// the document, not the file: any .yaml under the schema tree may hold any
// documents, and the loader buckets them by the PACKAGE they declare into
// (`data.authority` and `data.package`).

// AuthorityPublisher is the authority the substrate's own vocabulary publishes
// under, and PackageCore the package its meta-kinds live in: a schema manifest
// is itself a record of a core kind, whatever package the document describes.
// A repository may never claim an authority under the publisher's
// (engine.validRepositoryAuthority), so nothing a user declares can be
// mistaken for shipped vocabulary.
//
// PackageLLM is the second package the binary seeds (record 0077): the agent
// loop's own data, out of core so core is not everything. It is seeded, so
// nothing keys on its NAME — the seed, the boot upgrade, the
// declaration-write refusal all read `source: builtin`.
//
// PackageConsole is the third (record 0166): what the console shows, as
// records, so a sample's kinds are presented from data and no console code
// names them.
//
// PackageObservations is the fourth (record 0192): the measured-data kinds
// every repository and every provider names the same way. Unlike the other
// three it is the owner's data rather than the substrate's state, so its kinds
// keep their own purpose and their records merge.
const (
	AuthorityPublisher  = "substrate.reamde.dev"
	PackageCore         = AuthorityPublisher + "/core"
	PackageLLM          = AuthorityPublisher + "/llm"
	PackageConsole      = AuthorityPublisher + "/console"
	PackageObservations = AuthorityPublisher + "/observations"
	// PackageAssistant is the fifth (record 0241): the owner's assistant,
	// agents the binary ships and upgrades, which the owner shapes through
	// instructions rather than edits.
	PackageAssistant = AuthorityPublisher + "/assistant"
)

// SeededPackage reports whether a package is one the binary seeds.
func SeededPackage(name string) bool {
	return name == PackageCore || name == PackageLLM || name == PackageConsole || name == PackageObservations || name == PackageAssistant
}

// SubstrateStatePackage reports whether a seeded package holds the
// substrate's own state (core, llm, console), as against the owner's
// data.
func SubstrateStatePackage(name string) bool {
	return name == PackageCore || name == PackageLLM || name == PackageConsole
}

// KindContact is the owner's contacts: a person, a business, a group or a bot
// (decision record 0231).
const KindContact = PackageCore + "/contact"

// KindDevice is one install of an app that takes pushes, named by the token
// it signed in with and deleted with it.
const KindDevice = PackageCore + "/device"

// KindLLMMemory is the facts an owner keeps for their agents (record 0197).
const KindLLMMemory = PackageLLM + "/memory"

// KindLLMInstruction is the owner's standing instructions to one agent,
// read into its system prompt (record 0241).
const KindLLMInstruction = PackageLLM + "/instruction"

// KindLLMAgentOverride holds a repository's settings for one agent.
const KindLLMAgentOverride = PackageLLM + "/agentoverride"

// KindLLMAgentBudget is the owner's override of one agent's budgets, each
// limit it sets replacing the declared one (record 0314).
const KindLLMAgentBudget = PackageLLM + "/agentbudget"

// KindLLMAgentModel names a repository preference for new agent threads.
const KindLLMAgentModel = PackageLLM + "/agentmodel"

// KindLLMAgentVoice is the owner's override of one agent's live voice settings.
const KindLLMAgentVoice = PackageLLM + "/agentvoice"

// Execution settings and the work a conversation performs with them.
const (
	KindLLMCodeRepository      = PackageLLM + "/coderepository"
	KindLLMEnvironmentProvider = PackageLLM + "/environmentprovider"
	KindLLMEnvironment         = PackageLLM + "/environment"
	KindLLMGrant               = PackageLLM + "/grant"
	KindLLMWorkspace           = PackageLLM + "/workspace"
	KindLLMTask                = PackageLLM + "/task"
	KindLLMArtifact            = PackageLLM + "/artifact"
	KindLLMWatch               = PackageLLM + "/watch"
	KindLLMAgentBridge         = PackageLLM + "/agentbridge"
	KindLLMAgentTarget         = PackageLLM + "/agenttarget"
)

// SeededOwnerData reports whether a kind of a substrate-state package holds
// the owner's own data, so its records are listed, edited and merged like any
// of the owner's: the generic merge admits them (engine merge.go) and the
// console lists them under the purpose they declare. The console's
// SEEDED_OWNER_DATA_KINDS (web/console/src/lib/core-kinds.ts) is this list.
func SeededOwnerData(kind string) bool {
	return kind == KindContact || kind == KindLLMMemory || kind == KindLLMInstruction
}

// The manifest document kinds — the local names under PackageCore. The
// envelope carries the full reference ("substrate.reamde.dev/core/kind"), so a
// manifest names its own kind exactly as any other record does.
const (
	DocAuthority     = "authority"
	DocPackage       = "package"
	DocKind          = "kind"
	DocTrait         = "trait"
	DocPropertyType  = "propertytype"
	DocRecordMapping = "recordmapping"
	DocFunction      = "function"
	DocAgent         = "agent"
	DocBundle        = "bundle"
	// DocActor is the actor kind's local name. An actor is a record the
	// engine writes for everything that acts (decision 0270), not a document
	// a package declares, so it is no schema kind.
	DocActor = "actor"
)

var schemaDocumentKinds = map[string]bool{
	DocAuthority: true, DocPackage: true, DocKind: true, DocTrait: true,
	DocPropertyType: true, DocRecordMapping: true, DocFunction: true,
	DocAgent: true, DocBundle: true,
}

// VocabularyDocumentKind reports whether a local name is one of the schema kinds —
// the documents the loader admits and the batch apply verb carries.
func VocabularyDocumentKind(short string) bool { return schemaDocumentKinds[short] }

// DeclaredAuthority is the authority a schema document declares INTO:
// `data.authority` for every kind but the authority header, whose own id is
// the authority.
func (d Document) DeclaredAuthority() string {
	if d.Kind == DocAuthority {
		return d.ID
	}
	return mstr(d.Data, "authority")
}

// DeclaredPackage is the GROUP a schema document belongs to, and the key
// everything downstream buckets, versions, owns and quarantines by
// (decision 0047): "<authority>/<package>" for a member declaration and for
// the package header, whose own id is exactly that; the bare authority for an
// authority header, which owns no members. A document naming no authority, or
// a member naming no package, answers "" and is refused by name at the door
// that asked.
func (d Document) DeclaredPackage() string {
	switch d.Kind {
	case DocAuthority, DocPackage:
		return d.ID
	}
	authority, pkg := mstr(d.Data, "authority"), mstr(d.Data, "package")
	if authority == "" || pkg == "" {
		return ""
	}
	return PackageRef(authority, pkg)
}

var envelopeKeys = map[string]bool{
	"kind": true, "metadata": true, "data": true,
	// status is server-set and ignored on input, so `get -o yaml` output is
	// directly apply-able.
	"status": true,
}

// deletedEnvelopeKeys name their replacement: a document carrying one is
// refused with the key that took its job, never quietly ignored.
var deletedEnvelopeKeys = map[string]string{
	"apiVersion": "kind (the version left the envelope)",
	"group":      "kind (one kind reference names the authority and the name)",
	"type":       "kind",
	"spec":       "data",
}

var metadataKeys = map[string]bool{"id": true, "labels": true, "annotations": true}

// Document is one manifest: the envelope, parsed.
type Document struct {
	// Kind is the LOCAL name of the envelope's kind reference — "kind"
	// for `kind: substrate.reamde.dev/core/kind`. A manifest document is always
	// a core kind; the authority being DECLARED INTO is `data.authority`.
	Kind string
	// ID is metadata.id: the resource's identity.
	ID          string
	Labels      map[string]string
	Annotations map[string]string
	Data        map[string]any

	// needs is the highest dialect a key of the envelope or of metadata
	// arrived in, and needsKey that key: read here, before the loader, and
	// counted toward the package the document builds (noteDocument).
	needs    int64
	needsKey string
}

// noteEnvelope counts key k of set toward what the document needs.
func (d *Document) noteEnvelope(set map[string]bool, k string) {
	if at := introducedAt(set, k); at > d.needs || (at > 0 && at == d.needs && k < d.needsKey) {
		d.needs, d.needsKey = at, k
	}
}

// ParseStream splits a `---` separated YAML stream into envelope-validated
// documents.
func ParseStream(data []byte) ([]Document, error) {
	var out []Document
	var problems []string
	chunks, err := splitDocuments(data)
	if err != nil {
		return nil, err
	}
	for _, chunk := range chunks {
		text := trimBlankEdges(chunk)
		var raw map[string]any
		if err := yaml.Unmarshal([]byte(text), &raw); err != nil {
			problems = append(problems, fmt.Sprintf("parse yaml: %v", err))
			continue
		}
		if len(raw) == 0 {
			// A comment-only or empty document carries nothing to load.
			continue
		}
		doc, errs := documentFrom(raw)
		problems = append(problems, errs...)
		if len(errs) == 0 {
			out = append(out, doc)
		}
	}
	if len(problems) > 0 {
		return nil, validationError(problems)
	}
	return out, nil
}

// ShippedRecord is one data record a tree ships beside its declarations: a
// document whose kind is not one of core's meta-kinds.
type ShippedRecord struct {
	Kind       string
	ID         string
	Properties map[string]any

	// needs is the highest dialect a key of the record arrived in, and
	// needsKey that key: what the header of the record's kind's package may
	// not state less than (LoadShipped), the shipped record's keys being
	// read here and not by the loader.
	needs    int64
	needsKey string
}

// IsDeclarationRef reports whether a document's kind reference names one of
// core's meta-kinds, which makes the document a declaration. Every other
// document is a data record, the split the catalog and the version check
// read a bundle's directory with.
func IsDeclarationRef(ref string) bool {
	return KindPackage(ref) == PackageCore && VocabularyDocumentKind(KindName(ref))
}

// ParseShipped splits a tree's stream into its declarations, each held to the
// manifest envelope as ParseStream holds it, and the data records beside
// them. A record is a full kind reference, an id, and its properties under
// `data.properties`, and nothing else: a key the seed would not write is
// refused rather than dropped.
func ParseShipped(data []byte) ([]Document, []ShippedRecord, error) {
	chunks, err := splitDocuments(data)
	if err != nil {
		return nil, nil, err
	}
	var docs []Document
	var records []ShippedRecord
	var problems []string
	for _, chunk := range chunks {
		var raw map[string]any
		if err := yaml.Unmarshal([]byte(trimBlankEdges(chunk)), &raw); err != nil {
			problems = append(problems, fmt.Sprintf("parse yaml: %v", err))
			continue
		}
		if len(raw) == 0 {
			continue
		}
		ref := mstr(raw, "kind")
		// An actor document is refused as the manifest it once was, not
		// admitted as a record: the substrate writes every actor record.
		if authority, _, _ := SplitKindRef(ref); authority == "" || IsDeclarationRef(ref) || ref == CoreKind(DocActor) {
			doc, errs := documentFrom(raw)
			problems = append(problems, errs...)
			if len(errs) == 0 {
				docs = append(docs, doc)
			}
			continue
		}
		rec, errs := shippedRecordFrom(ref, raw)
		problems = append(problems, errs...)
		if len(errs) == 0 {
			records = append(records, rec)
		}
	}
	if len(problems) > 0 {
		return nil, nil, validationError(problems)
	}
	return docs, records, nil
}

// shippedRecordKeys, shippedRecordMetadataKeys and shippedRecordDataKeys
// are a shipped record's closed key sets: its kind, its id and its
// properties, and nothing else.
var (
	shippedRecordKeys         = map[string]bool{"kind": true, "metadata": true, "data": true}
	shippedRecordMetadataKeys = map[string]bool{"id": true}
	shippedRecordDataKeys     = map[string]bool{"properties": true}
)

func shippedRecordFrom(ref string, raw map[string]any) (ShippedRecord, []string) {
	var problems []string
	errf := func(format string, args ...any) {
		problems = append(problems, fmt.Sprintf(format, args...))
	}
	authority, pkg, name := SplitKindRef(ref)
	if !ValidKindAuthority(authority) || !ValidPackage(pkg) || !ValidPackage(name) {
		errf("record: kind %q must be a kind reference, <authority>/<package>/<name>", ref)
	}
	var needs int64
	var needsKey string
	note := func(set map[string]bool, k string) {
		if at := introducedAt(set, k); at > needs || (at > 0 && at == needs && k < needsKey) {
			needs, needsKey = at, k
		}
	}
	for k := range raw {
		if !shippedRecordKeys[k] {
			errf("record %s: unknown key %q (a shipped record is kind, metadata.id and data.properties)", ref, k)
		}
		note(shippedRecordKeys, k)
	}
	meta := mmap(raw, "metadata")
	for k := range meta {
		if !shippedRecordMetadataKeys[k] {
			errf("record %s: metadata: unknown key %q (a shipped record carries its id alone)", ref, k)
		}
		note(shippedRecordMetadataKeys, k)
	}
	id := mstr(meta, "id")
	if !ValidID(id) {
		errf("record %s: metadata.id %q is not a record id", ref, id)
	}
	data := mmap(raw, "data")
	for k := range data {
		if !shippedRecordDataKeys[k] {
			errf("record %s %s: data: unknown key %q (properties go under data.properties)", ref, id, k)
		}
		note(shippedRecordDataKeys, k)
	}
	props := mmap(data, "properties")
	if len(props) == 0 {
		errf("record %s %s: data.properties is required", ref, id)
	}
	return ShippedRecord{Kind: ref, ID: id, Properties: props, needs: needs, needsKey: needsKey}, problems
}

// DocumentFromMap turns one already-decoded manifest (a stored declaration
// row's properties are one) into a Document.
func DocumentFromMap(raw map[string]any) (Document, error) {
	doc, problems := documentFrom(raw)
	if len(problems) > 0 {
		return Document{}, validationError(problems)
	}
	return doc, nil
}

func documentFrom(raw map[string]any) (Document, []string) {
	var problems []string
	errf := func(format string, args ...any) {
		problems = append(problems, fmt.Sprintf(format, args...))
	}
	ref := mstr(raw, "kind")
	authority, pkg, local := SplitKindRef(ref)
	d := Document{
		Kind: local,
		Data: mmap(raw, "data"),
	}
	for k := range raw {
		if envelopeKeys[k] {
			d.noteEnvelope(envelopeKeys, k)
			continue
		}
		if replacement, deleted := deletedEnvelopeKeys[k]; deleted {
			errf("manifest: key %q is deleted — use %s", k, replacement)
			continue
		}
		errf("manifest: unknown key %q (the envelope is kind/metadata/data/status)", k)
	}
	switch {
	case ref == "":
		errf("manifest: kind is required — a kind reference like %q", CoreKind(DocKind))
	case authority+"/"+pkg != PackageCore:
		errf("manifest: kind %q: schema manifests are records of the %s kinds", ref, PackageCore)
	case local == DocActor:
		errf("manifest: kind %q: an actor is a record the substrate writes for everything that acts, and a package declares none — drop the document", ref)
	case !schemaDocumentKinds[local]:
		errf("manifest: unknown kind %q", ref)
	}
	meta := mmap(raw, "metadata")
	for k := range meta {
		if metadataKeys[k] {
			d.noteEnvelope(metadataKeys, k)
			continue
		}
		if k == "name" {
			errf("%s: metadata.name is deleted — use metadata.id", d.Kind)
			continue
		}
		errf("%s: metadata: unknown key %q", d.Kind, k)
	}
	d.ID = mstr(meta, "id")
	if d.ID == "" {
		errf("%s: metadata.id is required", d.Kind)
	}
	d.Labels = metaStrings(meta, "labels", d.Kind, &problems)
	d.Annotations = metaStrings(meta, "annotations", d.Kind, &problems)
	if _, ok := raw["data"]; !ok {
		errf("%s %s: data is required", d.Kind, d.ID)
	}
	return d, problems
}

// metaStrings reads a labels/annotations block: namespaced keys, string
// values.
func metaStrings(meta map[string]any, key, typ string, problems *[]string) map[string]string {
	raw := mmap(meta, key)
	if len(raw) == 0 {
		return nil
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		if problem := MetaKeyProblem(k); problem != "" {
			*problems = append(*problems, fmt.Sprintf("%s: metadata.%s: %s", typ, key, problem))
			continue
		}
		out[k] = fmt.Sprint(v)
	}
	return out
}

// splitDocuments cuts a stream on its `---` separators: a document's block is
// every line between two of them, leading comments included.
func splitDocuments(data []byte) ([]string, error) {
	lines := splitLines(data)
	var docs []string
	var cur []string
	for i, l := range lines {
		t := strings.TrimRight(l, " \t")
		if t == "---" {
			docs = append(docs, strings.Join(cur, "\n"))
			cur = nil
			continue
		}
		if strings.HasPrefix(t, "--- ") {
			// YAML permits content on the separator line, but the line-based
			// splitter cannot cut it into a document of its own, so refusing it
			// keeps the loader fail-loud instead of silently dropping a
			// manifest.
			return nil, fmt.Errorf("line %d: a `---` separator must stand alone; move %q to the next line", i+1, strings.TrimPrefix(t, "--- "))
		}
		cur = append(cur, t)
	}
	return append(docs, strings.Join(cur, "\n")), nil
}

// trimBlankEdges drops blank lines at both ends of a document, keeping the
// comments that say what the manifest is FOR.
func trimBlankEdges(s string) string {
	lines := strings.Split(s, "\n")
	start, end := 0, len(lines)
	for start < end && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	for end > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	return strings.Join(lines[start:end], "\n")
}

// splitLines splits on newlines, tolerating CRLF and a missing final newline.
func splitLines(data []byte) []string {
	s := strings.ReplaceAll(string(data), "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	return strings.Split(s, "\n")
}

// PackageManifest renders a package document — the closure header a run-time
// install builds in code, with the constructors below.
func PackageManifest(pkg string, version int64) map[string]any {
	if version == 0 {
		version = DefaultVersion
	}
	authority, name := SplitPackageRef(pkg)
	return map[string]any{
		"kind":     CoreKind(DocPackage),
		"metadata": map[string]any{"id": pkg},
		"data": map[string]any{
			"authority": authority, "package": name, "version": version,
		},
	}
}

// KindManifest renders a kind document: the identity, the authority and the
// package are derived from the package identity and the names block, so a
// caller cannot spell them inconsistently.
func KindManifest(pkg string, names, data map[string]any) map[string]any {
	authority, name := SplitPackageRef(pkg)
	full := map[string]any{"authority": authority, "package": name, "names": names}
	for _, k := range sortedKeys(data) {
		full[k] = data[k]
	}
	return map[string]any{
		"kind":     CoreKind(DocKind),
		"metadata": map[string]any{"id": pkg + "/" + fmt.Sprint(names["singular"])},
		"data":     full,
	}
}

// MappingManifest renders a recordmapping document: the identity
// derives from the name and the authority so a caller cannot spell them
// inconsistently. data carries from/to/property and the optional match and map.
func MappingManifest(pkg, name string, data map[string]any) map[string]any {
	authority, pkgName := SplitPackageRef(pkg)
	full := map[string]any{"authority": authority, "package": pkgName}
	for _, k := range sortedKeys(data) {
		full[k] = data[k]
	}
	return map[string]any{
		"kind":     CoreKind(DocRecordMapping),
		"metadata": map[string]any{"id": pkg + "/" + name},
		"data":     full,
	}
}

// FunctionManifest renders a function document: the
// identity derives from the name and the authority so a caller cannot spell them
// inconsistently. data carries description/runtime/source/capabilities and
// the optional input/output schemas — never a subscription, which lives on
// trigger records.
func FunctionManifest(pkg, name string, data map[string]any) map[string]any {
	authority, pkgName := SplitPackageRef(pkg)
	full := map[string]any{"authority": authority, "package": pkgName}
	for _, k := range sortedKeys(data) {
		full[k] = data[k]
	}
	return map[string]any{
		"kind":     CoreKind(DocFunction),
		"metadata": map[string]any{"id": pkg + "/" + name},
		"data":     full,
	}
}

// BundleManifest renders a bundle document: its id IS the package it is named
// for, so a caller cannot spell the two inconsistently. data carries
// description/inputs/installs.
func BundleManifest(pkg string, data map[string]any) map[string]any {
	authority, name := SplitPackageRef(pkg)
	full := map[string]any{"authority": authority, "package": name}
	for _, k := range sortedKeys(data) {
		full[k] = data[k]
	}
	return map[string]any{
		"kind":     CoreKind(DocBundle),
		"metadata": map[string]any{"id": pkg},
		"data":     full,
	}
}

func sortedKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
