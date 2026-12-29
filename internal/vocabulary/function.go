package vocabulary

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/cel-go/cel"

	"github.com/geoah/substrate/internal/substrate"
)

// A function is the seventh manifest kind: a pure reusable CALLABLE — a named
// piece of real code, inline Python source on the manifest (`runtime:`
// + `source:`) — with a model-facing `description`, optional `arguments:` and
// `returns:` shapes, and a `permissions:` grant (reads, writes, call, agents,
// network, mutations). A function has NO subscription:
// what fires it is a `trigger` data record (substrate.reamde.dev/core), which
// owns the cursor, retries, parking and replay. The body executes in the
// shared runner child process (functions/runner) and returns effects the
// engine applies plus an output value for callers; CEL survives ONLY as the
// trigger's `when:` guard dialect — load-compiled, read-free.

// The inline runtime: Python source, exec'd into the body's own runner process
// at registration.
const (
	RuntimePython = "python"
	// RuntimeHost is the second runtime, and the one with no body: the ENGINE is
	// the implementation. A host function's declaration is its whole
	// card — the description, `arguments:` and `returns:` — and it never reaches
	// the child-process runner. It is admissible ONLY in a builtin build
	// (BuildPackages' SourceBuiltin), because the engine can only implement
	// what the engine ships: a bundle or an owner declaring one would name a
	// body nothing has.
	RuntimeHost = "host"
)

// FunctionRuntimes lists the runtimes in the order the errors name them.
var FunctionRuntimes = []string{RuntimePython, RuntimeHost}

var functionRuntimes = map[string]bool{
	RuntimePython: true, RuntimeHost: true,
}

// retiredFunctionRuntimes are the runtimes the enum has SPENT, each naming what
// a body writes instead. A retired value is refused by its retirement rather
// than by a bare "not in the enum", because the two are different facts: an
// author who wrote `go` did not typo, they named a runtime that is gone. The
// `function` kind lists the same values under `retired:`, which is what refuses
// them on a stored declaration (decision record 0055);
// retiredruntime_test.go holds the two spellings equal.
var retiredFunctionRuntimes = map[string]string{
	"go": "write the body in python",
}

// The nine host functions the engine implements, by identity. They are ordinary
// function records — seeded, browsable, pickable as agent tools by reference —
// and these constants are what the dispatch switch and the grant checks key on.
const (
	// The declared effect classes and confirmation floors: the author's
	// objective facts the policy layer reads.
	FunctionEffectRead         = "read"
	FunctionEffectWrite        = "write"
	FunctionEffectExternal     = "external"
	FunctionEffectIrreversible = "irreversible"
	FunctionConfirmPolicy      = "policy"
	FunctionConfirmAlways      = "always"
	// FunctionApprovalRequired is `approval: required`: an agent's call of the
	// function waits for the owner's approval before its body runs (decision
	// record 0254). Absent is no approval.
	FunctionApprovalRequired = "required"

	HostFunctionQuery      = PackageCore + "/query"
	HostFunctionPropose    = PackageCore + "/propose"
	HostFunctionWrite      = PackageCore + "/write"
	HostFunctionAsk        = PackageCore + "/ask"
	HostFunctionWait       = PackageCore + "/wait"
	HostFunctionThreadTask = PackageCore + "/threadtask"
	// HostFunctionVocabulary is the one host function that writes
	// declarations: a batch of them, through the apply door's admission.
	HostFunctionVocabulary = PackageCore + "/vocabulary"
	// HostFunctionEdit reads one text property by line and changes it by
	// exact replacement.
	HostFunctionEdit = PackageCore + "/edit"
	// HostFunctionNeighborhood returns a 1- or 2-hop temporally filtered subgraph
	// around explicit seeds or a bounded search query.
	HostFunctionNeighborhood = PackageCore + "/neighborhood"
	// HostFunctionSchedule schedules a future or recurring patch or agent
	// follow-up on the agent's behalf within its own grants.
	HostFunctionSchedule = PackageCore + "/schedule"

	// The two ways an agent's call of a function runs: holding the loop until
	// it returns, or as a background job the loop does not wait for (decision
	// record 0200). Absent is foreground.
	FunctionExecutionForeground = "foreground"
	FunctionExecutionBackground = "background"
)

// The capability-gated identity mutations (`permissions.mutations`). The
// ordinary effects (put, patch, delete) are granted by `permissions.writes`
// alone; merge and split need this explicit grant.
const (
	MutationMerge = "merge"
	MutationSplit = "split"
)

var functionMutations = map[string]bool{MutationMerge: true, MutationSplit: true}

// The op vocabulary a trigger's `source.record.ops` declares. The dispatcher
// maps changelog ops onto these three: a put whose payload says `created` is
// a create, delete (and gc) is a delete, everything else is an update.
const (
	FunctionOpCreate = "create"
	FunctionOpUpdate = "update"
	FunctionOpDelete = "delete"
)

var functionOps = map[string]bool{
	FunctionOpCreate: true, FunctionOpUpdate: true, FunctionOpDelete: true,
}

// ValidFunctionOp reports whether op is one of create/update/delete — the
// vocabulary trigger sources declare.
func ValidFunctionOp(op string) bool { return functionOps[op] }

// Function is one parsed function: the callable and nothing more.
type Function struct {
	Name string
	// Package is the identity of the package that declares it.
	Package string
	// Description is model-facing and REQUIRED: the function is its own tool
	// card.
	Description string
	// Effect is the author's declared effect class — read, write, external or
	// irreversible — an objective fact the policy layer reads, never a grant.
	Effect string
	// Confirmation is the declared floor: "always" means the function's
	// effects are NEVER auto-applied, whatever any policy or judge says;
	// "policy" (and absent) leaves the owner's policies to decide. Floors
	// only tighten.
	Confirmation string
	// Approval is the declared hold on the CALL rather than its effects:
	// "required" means an agent's call does not run until the owner approves
	// it, in the conversation the call came from; empty means it runs at
	// once. Where Confirmation holds what a body returned, this holds the
	// body itself, which is the only hold a call that writes nothing here
	// (a send) can have.
	Approval string
	// Runtime names the body's language; Source is the inline body itself.
	// Python's entrypoint is `main(input, host)`. On RuntimeHost there is no
	// body at all: Source is empty and the engine is the implementation.
	Runtime string
	Source  string
	// Timeout bounds one inline invocation's wall clock, declared as the
	// `duration` datatype (an ISO 8601 string, PT30S); a timeout rides the
	// normal retries then parks. The datatype declares no min or max, so the
	// loader enforces the above-zero floor and the MaxRunTimeout cap.
	Timeout time.Duration
	// Input and Output are the optional shape schemas CheckValue validates
	// against: call-mode arguments are held to Input, a declared Output checks
	// the returned value. Each is COMPILED from the flat `arguments:`/`returns:`
	// list the declaration carries, so the schema is one level of named arguments
	// and every model-facing card is valid by construction.
	Input  map[string]any
	Output map[string]any
	// Caps is the capability envelope every function carries.
	Caps FunctionCaps
	// Stream is the sync stream the function keeps: the key its body writes
	// under the account's `syncStreams`. The sync status read marks only that
	// stream erroring when a delivery of the function parks; empty (a
	// function keeping several streams, or none) marks the account alone.
	Stream string
	// Offer is non-nil when the function offers itself to agents (record
	// 0198): an agent whose `toolsFrom` matches its identity takes it as a
	// tool without naming it under `tools:`.
	Offer *FunctionOffer
	// Execution is how an agent's call of the function runs: "background"
	// makes every call a job the loop does not wait for, "foreground" (and
	// absent) holds the loop until it returns. A trigger, a direct call and a
	// host Call run the function the same way whatever it says.
	Execution string
	// Line is how a call of the function reads to a person, nil when the
	// function declares none and its calls read as its name (record 0381).
	Line *Line

	// Definition is the declaration's own data map, exactly as authored — what
	// the row stores as its properties (engine/vocabularywrite.go
	// authorityDeclarations). The retired `definition` blob is a different thing
	// and has no spelling left: this is the document, not a wrapper around it.
	Definition map[string]any
}

// FunctionOffer is `data.offer` parsed. The function's own description and
// arguments are the card; the offer adds only the tool name, which is the
// declared one or derived from the identity, and is valid either way.
type FunctionOffer struct {
	ToolName string
}

// FunctionCaps is the capability envelope: what the body's effects may address,
// what its host reads may touch, which functions and agents it may Call, what
// network it declares, and which identity mutations it is granted.
type FunctionCaps struct {
	// Emit is the allowlist of full type identities the effects may address.
	Emit []string
	// Reads is the host read capability; nil means the function declared no
	// reads and every host read call trips.
	Reads *FunctionReads
	// Call is the allowlist of function identities the body's host Call may
	// invoke; empty means every sub-call trips.
	Call []string
	// Agents is the allowlist of agent identities the body's host Call may
	// run (record 0121). An identity sits on at most one of Call and Agents,
	// so the list that holds it is what says which callable a Call means.
	Agents []string
	// Network declares destinations. Binary-shipped code retains the public
	// destination policy; outside code admits only exact DNS hosts and wildcard
	// suffixes and reaches them through a hostname-checking proxy (0220).
	Network []string
	// Mutations grants the capability-gated effects: merge, split.
	Mutations []string
}

// AllowsMutation reports whether the envelope grants a gated mutation.
func (c FunctionCaps) AllowsMutation(m string) bool {
	for _, v := range c.Mutations {
		if v == m {
			return true
		}
	}
	return false
}

// AllowsCall reports whether the envelope grants a sub-call to a function.
func (c FunctionCaps) AllowsCall(ident string) bool {
	for _, v := range c.Call {
		if v == ident {
			return true
		}
	}
	return false
}

// FunctionReads is the read capability: the allowlist of types the body's
// Get/List/Search may touch, and the per-invocation budget — declared for
// review, enforced host-side per call.
type FunctionReads struct {
	Kinds []string
	Calls int
	Rows  int
}

// The inline-source bounds: the loader refuses a manifest outside them, so a
// manifest that loaded always registers.
const (
	SourceMaxBytes = 256 << 10
	// DefaultRunTimeout is the inline body's wall clock when `timeout` is
	// absent; MaxRunTimeout is the cap the loader refuses a longer one against,
	// standing in for the `min`/`max` the `duration` datatype does not declare.
	DefaultRunTimeout = 5 * time.Second
	MaxRunTimeout     = 60 * time.Second
	DefaultReadCalls  = 16
	MaxReadCalls      = 1000
	DefaultReadRows   = 500
	MaxReadRows       = 10000
)

// Identity is "<authority>/<package>/<name>".
func (f *Function) Identity() string { return f.Package + "/" + f.Name }

// IsHost reports whether the engine is this function's body. Every runner path
// asks before it reaches for a spec: there is nothing to compile, register,
// warm or reconcile, and the caller's own grants are what scope the call.
func (f *Function) IsHost() bool { return f.Runtime == RuntimeHost }

// Background reports whether an agent's call of the function runs as a job.
func (f *Function) Background() bool { return f.Execution == FunctionExecutionBackground }

// Actor is the function's own writing hand: `function:<authority>:<name>`,
// the actor its effects are attributed to and the one trigger self-exclusion
// keys on.
//
// It carries the DECLARING AUTHORITY, not the local name alone. Under a bare
// name, two authorities declaring a function of one name would write under
// one actor, and each one's trigger would drop the other's writes silently
// as its own echo (record 0025). The colon is the separator because
// `<actor>/<name>` metadata keys reserve the slash.
func (f *Function) Actor() string {
	authority, pkg := SplitPackageRef(f.Package)
	return string(substrate.FunctionActor(authority, pkg, f.Name))
}

// MatchTypeGlob matches one trigger `source.record.kinds` pattern against a
// kind reference: `*` matches every kind, `<authority>/*` every kind that
// authority publishes, anything else is an exact reference.
func MatchTypeGlob(pat, ident string) bool {
	switch {
	case pat == "*":
		return true
	case strings.HasSuffix(pat, "/*"):
		return strings.HasPrefix(ident, pat[:len(pat)-1])
	default:
		return pat == ident
	}
}

// ValidTypeGlob accepts the trigger-source spellings: `*`, `<authority>/*`,
// `<authority>/<package>/*`, or a kind reference — qualified, or the bare name
// of a kind in the declaring package.
func ValidTypeGlob(pat string) bool {
	switch {
	case pat == "*":
		return true
	case strings.HasSuffix(pat, "/*"):
		// Two globs, both prefixes of a kind reference: a whole AUTHORITY
		// ("providers.substrate.reamde.dev/*") or one PACKAGE inside it
		// ("providers.substrate.reamde.dev/google/*").
		head := pat[:len(pat)-2]
		if authority, pkg := SplitPackageRef(head); authority != "" {
			return ValidKindAuthority(authority) && ValidPackage(pkg)
		}
		return ValidKindAuthority(head)
	case strings.Contains(pat, "*"):
		return false
	default:
		authority, pkg, name := SplitKindRef(pat)
		if authority != "" && (!ValidKindAuthority(authority) || !ValidPackage(pkg)) {
			return false
		}
		return ValidName(name)
	}
}

// --- kind grants (decision record 0080) ---------------------------------------

// AuthKinds are the three core kinds a GLOB never reaches. They hold the
// repository's own auth material, so `*` means "everything the owner has",
// not "everything, including the keys to the substrate". An entry that spells
// one out still grants it: the carve-out is on the glob, not on the kind. The
// exception is a `writes` entry naming one of ownerOnlyKinds, which the loader
// refuses.
var AuthKinds = map[string]bool{
	CoreKind("token"):      true,
	CoreKind("credential"): true,
	CoreKind("secret"):     true,
}

// ownerOnlyKinds are the auth kinds a `permissions.writes` entry may not name
// even spelled out, each with the reason its refusal gives. The engine refuses
// every non-internal put and patch of both and a token delete below the
// owner tier (engine/write.go softDeleteIf), so such a grant could only ever
// revoke the owner's sign-in or promise a write nothing honors. `secret` is
// absent on purpose: it is a bundle's own configuration, which the owner
// fills through the ordinary surface.
var ownerOnlyKinds = map[string]string{
	CoreKind("token"):      "tokens are the owner's alone, and no function or agent may revoke or write one",
	CoreKind("credential"): "the login credential is the owner's alone, and only the auth endpoints write it",
}

// writesEntryProblem is grantEntryProblem for a `permissions.writes` entry:
// the grammar, then the owner-only kinds. Reads are not held to the second
// half: a read of a token shows its label and a digest, never the secret.
func writesEntryProblem(entry string) string {
	if problem := grantEntryProblem(entry); problem != "" {
		return problem
	}
	if why, owned := ownerOnlyKinds[entry]; owned {
		return "is refused: " + why
	}
	return ""
}

// IsTypeGlob reports whether a grant entry is a pattern rather than one kind.
func IsTypeGlob(pat string) bool { return pat == "*" || strings.HasSuffix(pat, "/*") }

// GrantMatches is the gate every kind grant is read through — an agent's or a
// function's `permissions.writes` and `permissions.reads.kinds` alike. It is
// MatchTypeGlob plus the auth carve-out, and it is deliberately separate from
// the trigger selector's matcher: a selector matching an auth kind only costs
// a dispatch, where a grant matching one costs the substrate its keys.
func GrantMatches(pat, ident string) bool {
	if IsTypeGlob(pat) && AuthKinds[ident] {
		return false
	}
	return MatchTypeGlob(pat, ident)
}

// GrantSubsumes reports whether every kind `outer` grants, `inner` grants too.
// The patterns form a prefix lattice (`*` over `<authority>/*` over
// `<authority>/<package>/*` over one reference), which is what lets an emit
// ceiling be intersected without enumerating the registry: see
// effectiveEmit in internal/engine.
func GrantSubsumes(outer, inner string) bool {
	switch {
	case outer == inner:
		return true
	case outer == "*":
		// `*` covers every pattern EXCEPT one naming an auth kind outright,
		// which it deliberately does not reach.
		return !AuthKinds[inner]
	case strings.HasSuffix(outer, "/*"):
		if AuthKinds[inner] {
			return false
		}
		return strings.HasPrefix(inner, outer[:len(outer)-1])
	default:
		return false
	}
}

// grantEntryProblem holds one `writes` or `reads.kinds` entry to the grammar:
// the trigger selector's globs, or a kind reference. It returns "" when the
// entry is admissible.
func grantEntryProblem(entry string) string {
	if IsTypeGlob(entry) {
		if !ValidTypeGlob(entry) {
			return "is not a kind glob: `*`, `<authority>/*` or `<authority>/<package>/*`"
		}
		return ""
	}
	if strings.Contains(entry, "*") {
		return "is not a kind glob: a `*` stands alone or ends the pattern"
	}
	if !ValidKindReference(entry) {
		return "is not a kind, bare or authority-qualified"
	}
	return ""
}

// --- the when-guard CEL contract ----------------------------------------------

// The bindings a trigger's `when:` guard sees, all read-only: the triggering
// change, the record's CURRENT state (null after delete), and the repository.
// Declared here so triggers compile against exactly what the engine binds.
var (
	celEnvOnce sync.Once
	celEnvVal  *cel.Env
	celEnvErr  error
)

// FunctionCELEnv is the one environment `when:` guards compile and evaluate
// in. CEL is the guard dialect and nothing more: a body is Python.
func FunctionCELEnv() (*cel.Env, error) {
	celEnvOnce.Do(func() {
		celEnvVal, celEnvErr = cel.NewEnv(
			cel.Variable("change", cel.MapType(cel.StringType, cel.DynType)),
			// record is null after a delete, so it stays dyn.
			cel.Variable("record", cel.DynType),
			cel.Variable("repository", cel.MapType(cel.StringType, cel.DynType)),
		)
	})
	return celEnvVal, celEnvErr
}

// Runaway-evaluation bounds: a guard is one bounded computation, never a loop
// the host waits on.
const (
	celInterruptFrequency = 128
	celCostLimit          = 1_000_000
)

// CompileWhen parses and checks one guard against the declared bindings.
// The guard returns a boolean; dyn satisfies it, since most map accesses
// erase static types. The engine compiles a trigger's `when:` through this
// at write admission and again (cached) at dispatch.
func CompileWhen(src string) (cel.Program, error) {
	env, err := FunctionCELEnv()
	if err != nil {
		return nil, err
	}
	ast, iss := env.Compile(src)
	if iss != nil && iss.Err() != nil {
		return nil, iss.Err()
	}
	if out := ast.OutputType().String(); out != "dyn" && out != "bool" {
		return nil, fmt.Errorf("must return a boolean, returns %s", out)
	}
	return env.Program(ast,
		cel.InterruptCheckFrequency(celInterruptFrequency),
		cel.CostLimit(celCostLimit),
	)
}

// --- the flat argument dialect -------------------------------------------------

// The argument types `arguments:`/`returns:` declare. `int` and `float` are two
// words for one wire number, kept apart because the declaration is also
// documentation; `enum` is a string closed over its `values`; `json` is the
// named escape hatch for a value whose shape the function does not own.
const (
	ArgumentString = "string"
	ArgumentInt    = "int"
	ArgumentFloat  = "float"
	ArgumentBool   = "bool"
	ArgumentEnum   = "enum"
	ArgumentJSON   = "json"
)

// ArgumentTypes lists the argument types in the order the errors name them.
var ArgumentTypes = []string{
	ArgumentString, ArgumentInt, ArgumentFloat, ArgumentBool, ArgumentEnum, ArgumentJSON,
}

// argumentSchemaTypes maps each argument type onto the shape dialect's own
// type — the compiled schema is what CheckValue and the model-facing tool card
// read, so a flat declaration cannot produce a schema either of them refuses.
//
// `json` maps to the EMPTY string, which compiles to a schema with no `type` key
// at all: that is JSON Schema's own spelling of "any value", and the compiled
// schema is handed to a provider verbatim as the tool card. A literal
// `{type: any}` was neither — no validator admits it — so the escape hatch used
// to compile to a card a strict provider refuses.
var argumentSchemaTypes = map[string]string{
	ArgumentString: "string",
	ArgumentInt:    "number",
	ArgumentFloat:  "number",
	ArgumentBool:   "boolean",
	ArgumentEnum:   "string",
	ArgumentJSON:   "",
}

// functionArgKeys is one argument's closed key set.
var functionArgKeys = map[string]bool{
	"name": true, "type": true, "repeated": true, "required": true,
	"description": true, "values": true,
}

// parseArguments compiles a flat argument list into the object schema the
// engine holds calls to. The list is the authored form and the compiled schema
// is what every consumer reads: one level of named arguments, so a function's
// card is valid by construction and CheckValue never walks a recursion.
func (l *loader) parseArguments(where string, v any) map[string]any {
	list, ok := v.([]any)
	if !ok {
		l.errf("%s: a LIST of named arguments ({name, type}) — the shape is flat", where)
		return nil
	}
	props := map[string]any{}
	var required []any
	for i, av := range list {
		awhere := fmt.Sprintf("%s[%d]", where, i)
		ad := asMapOrNil(av)
		if ad == nil {
			l.errf("%s: an argument is a {name, type} map, got %T", awhere, av)
			return nil
		}
		l.checkKeys(awhere, ad, functionArgKeys)
		name := mstr(ad, "name")
		if !ValidCamel(name) {
			l.errf("%s.name: %q must be %s", awhere, name, camelRule)
			return nil
		}
		if _, dup := props[name]; dup {
			l.errf("%s.name: %q is declared twice", awhere, name)
			return nil
		}
		ty := mstr(ad, "type")
		schemaType, known := argumentSchemaTypes[ty]
		if !known {
			l.errf("%s.type: %q — one of %s", awhere, ty, strings.Join(ArgumentTypes, ", "))
			return nil
		}
		leaf := map[string]any{}
		if schemaType != "" {
			leaf["type"] = schemaType
		}
		values, hasValues := ad["values"]
		switch {
		case ty == ArgumentEnum && !hasValues:
			l.errf("%s: type enum declares its values — an enum without them is a string", awhere)
			return nil
		case ty != ArgumentEnum && hasValues:
			l.errf("%s: values belongs to type enum, not %s", awhere, ty)
			return nil
		case hasValues:
			enum := l.parseArgumentValues(awhere, values)
			if enum == nil {
				return nil
			}
			leaf["enum"] = enum
		}
		schema := leaf
		if mbool(ad, "repeated") {
			schema = map[string]any{"type": "array", "items": leaf}
		}
		// The description belongs to the argument, so it rides the outer schema:
		// a repeated argument is described once, not once per item.
		if desc := l.parseDescription(awhere, ad); desc != "" {
			schema["description"] = desc
		}
		props[name] = schema
		if mbool(ad, "required") {
			required = append(required, name)
		}
	}
	out := map[string]any{"type": "object", "properties": props}
	// An absent `required` is an object with no required argument, which is not
	// the same document as one listing none: the compiled schema carries the key
	// only when something is required.
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

// parseArgumentValues reads an enum argument's admitted values. They are wire
// values a model echoes back verbatim, not declared names, so the casing rule
// every declared name holds to does not apply — only that each is a non-empty
// string, which is what the compiled `string` type promises.
func (l *loader) parseArgumentValues(where string, v any) []any {
	list, ok := v.([]any)
	if !ok || len(list) == 0 {
		l.errf("%s.values: a non-empty LIST of the values the argument admits", where)
		return nil
	}
	out := make([]any, 0, len(list))
	for i, ev := range list {
		s, ok := ev.(string)
		if !ok || s == "" {
			l.errf("%s.values[%d]: %v — a non-empty string", where, i, ev)
			return nil
		}
		out = append(out, s)
	}
	return out
}

// parseFunctionIO reads one side of a function's IO: the named argument list, or
// nothing at all, which is a side the function does not constrain.
func (l *loader) parseFunctionIO(where string, data map[string]any, key string) (map[string]any, bool) {
	raw, declared := data[key]
	if !declared {
		return nil, true
	}
	schema := l.parseArguments(where+": data."+key, raw)
	return schema, schema != nil
}

// CheckValue holds one value to a declared input/output schema: shape only.
// Objects refuse undeclared keys — the schema is the contract, not a hint.
func CheckValue(schema map[string]any, v any) error {
	return checkValue("", schema, v)
}

func checkValue(path string, schema map[string]any, v any) error {
	at := func() string {
		if path == "" {
			return "value"
		}
		return path
	}
	ty, _ := schema["type"].(string)
	// No type is no constraint — the flat dialect's `json` argument, whose value
	// shape the function does not own. It is spelled as the ABSENCE of a type
	// because the same map is the model-facing card, and JSON Schema says "any
	// value" by saying nothing.
	if ty == "" {
		return nil
	}
	switch ty {
	case "object":
		m, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: expected an object, got %T", at(), v)
		}
		// Key PRESENCE closes the object: `properties: {}` declares "no
		// properties" and refuses every key; only a schema with NO
		// properties key at all is the bare open object.
		propsRaw, hasProps := schema["properties"]
		props, _ := propsRaw.(map[string]any)
		for _, nv := range mslice(schema, "required") {
			name := fmt.Sprint(nv)
			if _, has := m[name]; !has {
				return fmt.Errorf("%s: missing required property %q", at(), name)
			}
		}
		for _, k := range sortedKeys(m) {
			sub, declared := props[k].(map[string]any)
			if !declared {
				if !hasProps {
					continue // a bare object schema constrains shape only
				}
				return fmt.Errorf("%s: unknown property %q", at(), k)
			}
			if err := checkValue(path+"."+k, sub, m[k]); err != nil {
				return err
			}
		}
		return nil
	case "array":
		items, ok := v.([]any)
		if !ok {
			return fmt.Errorf("%s: expected an array, got %T", at(), v)
		}
		sub, has := schema["items"].(map[string]any)
		if !has {
			return nil
		}
		for i, it := range items {
			if err := checkValue(fmt.Sprintf("%s[%d]", path, i), sub, it); err != nil {
				return err
			}
		}
		return nil
	case "string":
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("%s: expected a string, got %T", at(), v)
		}
		// An `enum` argument compiles to a string closed over its `values`
		// (parseArguments), and every path that checks input reads this one
		// schema: the call API, host calls, agent tools and trigger writes.
		if enum, closed := schema["enum"].([]any); closed {
			allowed := make([]string, 0, len(enum))
			for _, ev := range enum {
				if ev == s {
					return nil
				}
				allowed = append(allowed, fmt.Sprint(ev))
			}
			return fmt.Errorf("%s: %q is not one of the allowed values: %s", at(), s, strings.Join(allowed, ", "))
		}
		return nil
	case "number":
		switch v.(type) {
		case float64, float32, int, int64:
			return nil
		}
		return fmt.Errorf("%s: expected a number, got %T", at(), v)
	case "boolean":
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("%s: expected a boolean, got %T", at(), v)
		}
		return nil
	default:
		return fmt.Errorf("%s: schema declares no usable type", at())
	}
}

// --- the loader's half -------------------------------------------------------

var functionDataKeys = map[string]bool{
	"authority": true, "package": true, "description": true, "runtime": true, "source": true,
	"timeout": true,
	// The IO shapes are `data`'s own; the grant is ONE key beside them, holding
	// the six of functionPermissionKeys.
	"arguments": true, "returns": true, "permissions": true,
	// The author's OBJECTIVE facts for the policy layer: what class of effect
	// the body has, and a confirmation floor no policy or judge loosens.
	"effect": true, "confirmation": true,
	// Whether an agent's call waits for the owner's approval before it runs.
	"approval": true,
	// The sync stream the function keeps, read by the sync status alone.
	"stream": true,
	// Whether the function offers itself to agents, and under what tool name.
	"offer": true,
	// Whether an agent's call of it runs as a background job.
	"execution": true,
	// How a call of it reads to a person, as one line in three forms.
	"line": true,
}

// functionLineKeys is `data.line`'s key set (line.go reads the value).
var functionLineKeys = map[string]bool{"icon": true, "action": true, "doing": true, "done": true}

// functionOfferKeys is `data.offer`'s key set: `agents` is the audience, the
// one there is, named so that a second audience is a new key rather than a
// new meaning of this one.
var functionOfferKeys = map[string]bool{"agents": true, "name": true}

// deletedFunctionKeys are the removed keys, each naming what replaced it.
// Nothing translates a row written that way and no shim admits one: a store
// that carries any of these keys is refused at open.
var deletedFunctionKeys = map[string]string{
	"run":          "runtime + source — the CEL and wasm run arms are removed; CEL survives only as the trigger's when: guard",
	"on":           "a trigger record (substrate.reamde.dev/core) — the subscription lives on the trigger, the function is a pure callable",
	"when":         "trigger source.record.when — the guard lives on the trigger record",
	"coalesce":     "trigger source.record.coalesce — coalescing lives on the trigger record",
	"capabilities": "permissions: the grant is one object, and its keys are reads, writes, call, agents, network and mutations",
	"input":        "arguments — a flat LIST of named arguments ({name, type}), so the tool card is valid by construction",
	"output":       "returns — the same flat list on the result side",
	"emit":         "permissions.writes: the grants group under `permissions:`, and the permission to write is named for writing",
	"reads":        "permissions.reads: the grants group under `permissions:`",
	"call":         "permissions.call: the grants group under `permissions:`",
	"network":      "permissions.network: the grants group under `permissions:`",
	"mutations":    "permissions.mutations: the grants group under `permissions:`",
}

// functionPermissionKeys is the grant object's six keys. The sorted order of
// the set is the order the loader reads them in, so a document with two
// problems reports the same one on every run.
var functionPermissionKeys = map[string]bool{
	"reads": true, "writes": true, "call": true, "agents": true, "network": true, "mutations": true,
}

var functionReadsKeys = map[string]bool{"kinds": true, "budgets": true}

var functionBudgetKeys = map[string]bool{"calls": true, "rows": true}

// parseFunction parses one function document. Emit, reads and call targets
// resolve against the registry in Finalize/Install, like a reference pin.
func (l *loader) parseFunction(d Document) *Function {
	g := l.pkg
	where := DocFunction + " " + d.ID
	for k := range d.Data {
		if replacement, gone := deletedFunctionKeys[k]; gone {
			l.errf("%s: key %q is deleted — %s", where, k, replacement)
			return nil
		}
	}
	l.checkKeys(where, d.Data, functionDataKeys)
	if _, has := d.Data["after"]; has {
		l.errf("%s: data.after is reserved and unimplemented — order is never implied, and nothing declares a dependency yet", where)
		return nil
	}
	local, ok := l.localName(where, d.ID, g.Identity)
	if !ok {
		return nil
	}
	fn := &Function{
		Name: local, Package: g.Identity,
		Description: l.parseDescriptionMax(where+": data", d.Data, maxCallableDescription),
		Definition:  d.Data,
	}
	if fn.Description == "" {
		l.errf("%s: data.description is required — the function is its own tool card", where)
		return nil
	}

	fn.Runtime = mstr(d.Data, "runtime")
	if spent, retired := retiredFunctionRuntimes[fn.Runtime]; retired {
		l.errf("%s: data.runtime: %q is retired; %s", where, fn.Runtime, spent)
		return nil
	}
	if !functionRuntimes[fn.Runtime] {
		l.errf("%s: data.runtime: %q — one of %s", where, fn.Runtime, strings.Join(FunctionRuntimes, ", "))
		return nil
	}
	fn.Effect = mstr(d.Data, "effect")
	switch fn.Effect {
	case "", FunctionEffectRead, FunctionEffectWrite, FunctionEffectExternal, FunctionEffectIrreversible:
	default:
		l.errf("%s: data.effect: %q — read, write, external or irreversible", where, fn.Effect)
		return nil
	}
	fn.Confirmation = mstr(d.Data, "confirmation")
	switch fn.Confirmation {
	case "", FunctionConfirmPolicy, FunctionConfirmAlways:
	default:
		l.errf("%s: data.confirmation: %q — \"policy\" (the default) or \"always\"", where, fn.Confirmation)
		return nil
	}
	fn.Approval = mstr(d.Data, "approval")
	switch fn.Approval {
	case "", FunctionApprovalRequired:
	default:
		l.errf("%s: data.approval: %q — \"required\", or absent for none", where, fn.Approval)
		return nil
	}
	if fn.Approval != "" && fn.Runtime == RuntimeHost {
		// The built-ins are the loop's own machinery: approving a query or an
		// ask would be a second door onto what the policy door already holds.
		l.errf("%s: data.approval: a host function runs as the loop's machinery and is never held for approval", where)
		return nil
	}
	if raw, declared := d.Data["stream"]; declared {
		stream, isString := raw.(string)
		if !isString || strings.TrimSpace(stream) == "" {
			l.errf("%s: data.stream: a non-empty string, the key the function's code writes under syncStreams", where)
			return nil
		}
		fn.Stream = stream
	}
	fn.Execution = mstr(d.Data, "execution")
	switch fn.Execution {
	case "", FunctionExecutionForeground, FunctionExecutionBackground:
	default:
		l.errf("%s: data.execution: %q — \"foreground\" (the default) or \"background\"", where, fn.Execution)
		return nil
	}
	if !l.parseFunctionBody(where, d.Data, fn) {
		return nil
	}
	if fn.Input, ok = l.parseFunctionIO(where, d.Data, "arguments"); !ok {
		return nil
	}
	if fn.Output, ok = l.parseFunctionIO(where, d.Data, "returns"); !ok {
		return nil
	}
	if !l.parseFunctionLine(where, d.Data, fn) {
		return nil
	}
	if fn = l.parseFunctionCaps(where, d.Data, fn); fn == nil {
		return nil
	}
	if !l.parseFunctionOffer(where, d.Data, fn) {
		return nil
	}
	return fn
}

// parseFunctionLine reads `data.line` (record 0381) and holds its placeholders
// to the arguments the function declares, so a line that loaded never has a
// hole. An argument has no secret mark: which ones a line shows is the
// author's choice.
func (l *loader) parseFunctionLine(where string, data map[string]any, fn *Function) bool {
	raw, declared := data["line"]
	if !declared {
		return true
	}
	if keys, isMap := raw.(map[string]any); isMap {
		l.checkKeys(where+": data.line", keys, functionLineKeys)
	}
	line, err := ParseLine(raw)
	if err == nil {
		err = line.Check(fn.Input)
	}
	if err != nil {
		l.errf("%s: data.line: %v", where, err)
		return false
	}
	fn.Line = line
	return true
}

// parseFunctionOffer reads `data.offer` (record 0198). An offer is refused on
// a host function, whose dispatch is the loop's own and is named under
// `tools:` alone, and on a function that does not declare its `effect`: an
// owner allows offered functions by pattern, so what each one does to the
// repository is declared where the console and the policy door can read it.
func (l *loader) parseFunctionOffer(where string, data map[string]any, fn *Function) bool {
	raw, declared := data["offer"]
	if !declared {
		return true
	}
	offer, isMap := raw.(map[string]any)
	if !isMap {
		l.errf("%s: data.offer: a map, {agents: true, name}", where)
		return false
	}
	l.checkKeys(where+": data.offer", offer, functionOfferKeys)
	agents, isBool := offer["agents"].(bool)
	if !isBool {
		l.errf("%s: data.offer.agents: true or false, the audience the function is offered to", where)
		return false
	}
	if !agents {
		return true
	}
	if fn.IsHost() {
		l.errf("%s: data.offer: a host function is named under an agent's tools, never offered", where)
		return false
	}
	if fn.Effect == "" {
		l.errf("%s: data.offer: an offered function declares its effect (read, write, external or irreversible)", where)
		return false
	}
	name, named := offer["name"].(string)
	if _, declaredName := offer["name"]; declaredName && !named {
		l.errf("%s: data.offer.name: a string, the tool name", where)
		return false
	}
	if !named {
		name = OfferedToolName(fn.Package, fn.Name)
	}
	if !reToolName.MatchString(name) {
		if named {
			l.errf("%s: data.offer.name: %q — letters, digits, _ and -, at most 64", where, name)
		} else {
			l.errf("%s: data.offer: the derived tool name %q is over 64 characters — name the tool in data.offer.name", where, name)
		}
		return false
	}
	fn.Offer = &FunctionOffer{ToolName: name}
	return true
}

// OfferedToolName derives an offered function's tool name from its package
// and local name, `<package>_<name>`: both are one word in the tool-name
// alphabet, so the derivation is total and stable, and the package keeps
// two packages' `today` apart. Two authorities shipping one package name
// collide, and the run keeps the first by identity (record 0198).
func OfferedToolName(pkg, name string) string {
	_, local := SplitPackageRef(pkg)
	if local == "" {
		local = pkg
	}
	return local + "_" + name
}

// parseFunctionBody reads what the runtime implies about the body: an inline
// runtime carries one, bounded and timed, and `host` carries none at all.
//
// The host arm refuses three things rather than ignoring them, because each one
// would look obeyed: a `source` (the engine is the body, so nothing would ever
// run what was written), a `timeout` (nothing supervises an in-process
// built-in on the loop's own clock), and the whole declaration when the build is
// not the shipped one — a bundle or an owner cannot hand the engine an
// implementation, so a `host` runtime from any other source names a body that
// does not exist.
func (l *loader) parseFunctionBody(where string, data map[string]any, fn *Function) bool {
	if fn.IsHost() {
		if l.source != SourceBuiltin {
			l.errf("%s: data.runtime: host is the ENGINE's own implementation and only a shipped declaration may name one — an installed function declares its body (%s)",
				where, RuntimePython)
			return false
		}
		if _, declared := data["source"]; declared {
			l.errf("%s: data.source: a host function has no inline body — the engine is the implementation, and the declaration is its card", where)
			return false
		}
		if _, declared := data["timeout"]; declared {
			l.errf("%s: data.timeout: a host function runs in process under its caller's budgets — there is no child invocation to bound", where)
			return false
		}
		if fn.Background() {
			l.errf("%s: data.execution: a host function runs inside the calling loop and writes under its grants — it cannot run as a background job", where)
			return false
		}
		return true
	}
	fn.Source = mstr(data, "source")
	if strings.TrimSpace(fn.Source) == "" {
		l.errf("%s: data.source is required — the inline %s body", where, fn.Runtime)
		return false
	}
	if len(fn.Source) > SourceMaxBytes {
		l.errf("%s: data.source is %d bytes — the inline cap is %d", where, len(fn.Source), SourceMaxBytes)
		return false
	}
	var ok bool
	if fn.Timeout, ok = l.boundedDuration(where+": data.timeout", data, "timeout",
		DefaultRunTimeout, MaxRunTimeout); !ok {
		return false
	}
	return true
}

// parseFunctionCaps reads the capability envelope out of `permissions:`.
// `writes` is OPTIONAL, and an absent one is a function that writes nothing: a
// pure function returns its output and stages no effect, which the emit gate
// then refuses every effect against. Requiring it taught authors to declare a
// kind they never write to.
//
// ONE object holds all six, because a bare `emit:` beside `returns:` said
// nothing about being a permission and read as the output shape. The
// `capabilities:` wrapper and the five hoisted spellings are deleted keys
// (deletedFunctionKeys), so a refusal names `data.permissions.<key>` and there
// is one place to look.
func (l *loader) parseFunctionCaps(where string, data map[string]any, fn *Function) *Function {
	perms, ok := l.permissionsObject(where, data, functionPermissionKeys)
	if !ok {
		return nil
	}
	if _, isMap := perms["writes"].(map[string]any); isMap {
		l.errf("%s: data.permissions.writes: a LIST of full type identities", where)
		return nil
	}
	for i, t := range ReferentIDs(mslice(perms, "writes"), CoreKind(DocKind)) {
		if problem := writesEntryProblem(t); problem != "" {
			l.errf("%s: data.permissions.writes[%d]: %q %s", where, i, t, problem)
			continue
		}
		fn.Caps.Emit = append(fn.Caps.Emit, t)
	}
	for i, ident := range ReferentIDs(mslice(perms, "call"), CoreKind(DocFunction)) {
		if !Qualified(ident) || strings.Contains(ident, "*") {
			l.errf("%s: data.permissions.call[%d]: %q is not a full function identity; call names them, no globs", where, i, ident)
			continue
		}
		fn.Caps.Call = append(fn.Caps.Call, ident)
	}
	for i, ident := range ReferentIDs(mslice(perms, "agents"), CoreKind(DocAgent)) {
		if !Qualified(ident) || strings.Contains(ident, "*") {
			l.errf("%s: data.permissions.agents[%d]: %q is not a full agent identity; agents names them, no globs", where, i, ident)
			continue
		}
		if slices.Contains(fn.Caps.Call, ident) {
			l.errf("%s: data.permissions.agents[%d]: %q is also under data.permissions.call; a host Call names one callable, so grant it under one of the two", where, i, ident)
			continue
		}
		fn.Caps.Agents = append(fn.Caps.Agents, ident)
	}
	for i, nv := range mslice(perms, "network") {
		entry := fmt.Sprint(nv)
		if problem := networkEntryProblem(entry); problem != "" {
			l.errf("%s: data.permissions.network[%d]: %q %s", where, i, entry, problem)
			continue
		}
		fn.Caps.Network = append(fn.Caps.Network, entry)
	}
	for i, mv := range mslice(perms, "mutations") {
		m := fmt.Sprint(mv)
		if !functionMutations[m] {
			l.errf("%s: data.permissions.mutations[%d]: %q is not one of merge, split, the gated mutations; put/patch/delete ride permissions.writes alone", where, i, m)
			continue
		}
		fn.Caps.Mutations = append(fn.Caps.Mutations, m)
	}
	if !l.parseReads(where, perms, fn) {
		return nil
	}
	return fn
}

// hostLabel matches one RFC 1123 hostname label: a letter or digit, then up to
// 62 more letters, digits or hyphens, not ending in a hyphen. A network entry's
// host is one or more of these joined by dots.
var hostLabel = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

// networkEntryProblem holds a `permissions.network` entry to the grammar's
// SHAPE and returns a description of the first violation, or "" when the entry
// is well formed. An entry is a bare destination: a `host`, a `host:port`, or a
// CIDR, where host is a DNS hostname or an IP literal, and it carries no scheme,
// path or query. A leading *. also names a DNS suffix (0220).
//
// The grammar validates shape, not reachability. Whether a declared destination
// can be reached is the runtime egress confinement's decision (0035), which
// depends on the deployment: `SUBSTRATE_SANDBOX_EGRESS_ALLOW` lets an operator
// permit a private destination (a loopback provider, #241). So a private or
// loopback address is a well-formed entry accepted here, and the confinement
// decides at connect whether it answers
// (0038-a-network-entry-is-a-bare-host-or-cidr-destination).
func networkEntryProblem(entry string) string {
	if strings.HasPrefix(entry, "*.") {
		entry = strings.TrimPrefix(entry, "*.")
		if !strings.Contains(entry, ".") || strings.ContainsAny(entry, ":/") {
			return "wildcard must name a DNS suffix"
		}
	}
	switch {
	case entry == "":
		return "is empty"
	case strings.Contains(entry, "*"):
		return "carries a glob: egress is filtered by resolved destination, so name the host, not a pattern"
	case strings.Contains(entry, "://"):
		return "is a URL: an entry is a host or CIDR, so drop the scheme"
	}
	// A `/` that is not a scheme is a CIDR or a stray path. netip settles it: a
	// prefix parses, a path does not.
	if strings.Contains(entry, "/") {
		if _, err := netip.ParsePrefix(entry); err != nil {
			return "is neither a host, a host:port nor a CIDR"
		}
		return ""
	}
	host := entry
	// SplitHostPort needs a port to succeed, so a bare host stays whole and only a
	// host:port is split. A bracketed IPv6 with a port (`[::1]:443`) splits here too.
	if h, portStr, err := net.SplitHostPort(entry); err == nil {
		host = h
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return "has a port outside 1..65535"
		}
	} else if strings.HasPrefix(entry, "[") && strings.HasSuffix(entry, "]") {
		// A bracketed IPv6 with no port (`[2606:4700::1111]`) is what an author
		// copies from a URL host. SplitHostPort refuses it (no port), so unwrap
		// the brackets before the address parse.
		host = entry[1 : len(entry)-1]
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return ""
	}
	// A rooted DNS name (`example.com.`) is legitimate, so drop the one trailing
	// dot before the per-label check. A raw non-ASCII host is refused: punycode
	// (`xn--…`) is the accepted form, so the label check stays ASCII.
	host = strings.TrimSuffix(host, ".")
	for _, label := range strings.Split(host, ".") {
		if !hostLabel.MatchString(label) {
			return "is not a hostname, an IP literal or a CIDR"
		}
	}
	return ""
}

// permissionsObject reads the `permissions:` grant off a declaration's data,
// held to the key set its kind admits. An absent one is the empty grant, which
// is what a declaration that asks for nothing means; a value that is not an
// object refuses, since a list of words would name grants nothing enforces.
func (l *loader) permissionsObject(where string, data map[string]any, keys map[string]bool) (map[string]any, bool) {
	raw, declared := data["permissions"]
	if !declared {
		return map[string]any{}, true
	}
	perms := asMapOrNil(raw)
	if perms == nil {
		l.errf("%s: data.permissions: an OBJECT of grants (%s), got %T", where, strings.Join(sortedKeys(mapOfAny(keys)), ", "), raw)
		return nil, false
	}
	l.checkKeys(where+": data.permissions", perms, keys)
	return perms, true
}

// parseReads reads the optional read capability off a grant. Both callers carry
// it at `data.permissions.reads` (a function's and an agent's are the same
// shape), so the path a refusal names is that one, spelled here.
func (l *loader) parseReads(where string, perms map[string]any, fn *Function) bool {
	const path = "data.permissions.reads"
	rv, has := perms["reads"]
	if !has {
		return true
	}
	r := asMap(rv)
	l.checkKeys(where+": "+path, r, functionReadsKeys)
	reads := &FunctionReads{}
	for i, t := range ReferentIDs(mslice(r, "kinds"), CoreKind(DocKind)) {
		if problem := grantEntryProblem(t); problem != "" {
			l.errf("%s: %s.kinds[%d]: %q %s", where, path, i, t, problem)
			continue
		}
		reads.Kinds = append(reads.Kinds, t)
	}
	if len(reads.Kinds) == 0 {
		l.errf("%s: %s.kinds is required and non-empty — the allowlist the host holds every read to", where, path)
		return false
	}
	budgets := mmap(r, "budgets")
	l.checkKeys(where+": "+path+".budgets", budgets, functionBudgetKeys)
	var ok bool
	if reads.Calls, ok = l.boundedInt(where+": "+path+".budgets.calls", budgets, "calls",
		DefaultReadCalls, MaxReadCalls); !ok {
		return false
	}
	if reads.Rows, ok = l.boundedInt(where+": "+path+".budgets.rows", budgets, "rows",
		DefaultReadRows, MaxReadRows); !ok {
		return false
	}
	fn.Caps.Reads = reads
	return true
}

// boundedDuration reads an optional `duration` value (an ISO 8601 string) with
// a default and a cap. The datatype declares no min or max, so the above-zero
// floor and the ceiling live here, exactly where the retyped property's old
// int `min`/`max` were honored.
func (l *loader) boundedDuration(where string, m map[string]any, key string, def, limit time.Duration) (time.Duration, bool) {
	v, has := m[key]
	if !has {
		return def, true
	}
	s, isStr := v.(string)
	if !isStr {
		l.errf("%s: %v — an ISO 8601 duration (PT30S, P2DT3H)", where, v)
		return 0, false
	}
	d, err := ParseISODuration(s)
	if err != nil {
		l.errf("%s: %v", where, err)
		return 0, false
	}
	if d <= 0 || d > limit {
		l.errf("%s: %s — a duration above zero and at most %s", where, s, FormatISODuration(limit))
		return 0, false
	}
	// The runner enforces the timeout in whole milliseconds (its Spec carries
	// ms), so a sub-millisecond fraction would truncate: a value under 1ms to
	// zero, which the runner reads as "unset" and replaces with the default.
	// Refuse it here so the stored timeout is exactly what runs, the same
	// millisecond floor the old int `min: 1` gave.
	if d%time.Millisecond != 0 {
		l.errf("%s: %s has sub-millisecond precision; the run timeout is enforced in whole milliseconds", where, s)
		return 0, false
	}
	return d, true
}

// boundedInt reads an optional positive integer with a default and a cap.
func (l *loader) boundedInt(where string, m map[string]any, key string, def, limit int) (int, bool) {
	return l.boundedIntFrom(where, m, key, def, 1, limit)
}

// boundedIntFrom is boundedInt with its own floor, for a count where zero is
// a meaning rather than a mistake.
func (l *loader) boundedIntFrom(where string, m map[string]any, key string, def, floor, limit int) (int, bool) {
	v, has := m[key]
	if !has {
		return def, true
	}
	f, isNum := mfloat(m, key)
	if !isNum || f != float64(int(f)) || int(f) < floor || int(f) > limit {
		l.errf("%s: %v — an integer between %d and %d", where, v, floor, limit)
		return 0, false
	}
	return int(f), true
}

// resolveFunction validates a function against the loaded registry: every
// written kind and read kind must exist, and every call target must be a
// registered function (same-batch installs count — resolution runs over the
// whole candidate).
//
// It also CANONICALIZES the two kind allowlists to identities, so a
// declaration written in the bare spelling and one written qualified become
// the same allowlist. Every gate downstream — the emit check on an effect, the
// runner's reads check on a host call — resolves the name it is handed and
// compares identities, so resolving the allowlist here is what makes the two
// spellings one kind rather than two.
func (r *Registry) resolveFunction(f *Function) []string {
	var problems []string
	where := DocFunction + " " + f.Identity()
	for i, t := range f.Caps.Emit {
		// A glob resolves to nothing on purpose (record 0080): its whole job
		// is to cover kinds this registry does not hold yet.
		if IsTypeGlob(t) {
			continue
		}
		w := where + ": data.permissions.writes"
		if !Qualified(t) {
			problems = append(problems, bareNameProblem(w, "kind allowlist entry", t, r.kindsNamed(t)))
			continue
		}
		ty, ok := r.ByIdentity(t)
		if !ok {
			problems = append(problems, fmt.Sprintf("%s: unknown type %q", w, t))
			continue
		}
		f.Caps.Emit[i] = ty.Identity
	}
	if f.Caps.Reads != nil {
		for i, t := range f.Caps.Reads.Kinds {
			if IsTypeGlob(t) {
				continue
			}
			w := where + ": data.permissions.reads.kinds"
			if !Qualified(t) {
				problems = append(problems, bareNameProblem(w, "kind allowlist entry", t, r.kindsNamed(t)))
				continue
			}
			ty, ok := r.ByIdentity(t)
			if !ok {
				problems = append(problems, fmt.Sprintf("%s: unknown type %q", w, t))
				continue
			}
			f.Caps.Reads.Kinds[i] = ty.Identity
		}
	}
	for _, ident := range f.Caps.Call {
		target, err := r.ResolveFunction(ident)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: data.permissions.call: unknown function %q", where, ident))
			continue
		}
		// A host function runs under the GRANTS OF ITS CALLER, and a function body
		// has none to lend: its own envelope is what bounds its effects, and the
		// built-ins are bounded by an agent's reads and emit instead. So a body
		// cannot sub-call one, and the refusal names where the tool does work.
		if target.IsHost() {
			problems = append(problems, fmt.Sprintf(
				"%s: data.permissions.call: %q is a host function: the engine runs it under a CALLER's grants and a function body has none to lend, so carry it as an agent tool instead",
				where, ident))
		}
	}
	for _, ident := range f.Caps.Agents {
		if _, err := r.ResolveAgent(ident); err != nil {
			problems = append(problems, fmt.Sprintf("%s: data.permissions.agents: unknown agent %q", where, ident))
		}
	}
	return problems
}

// --- registry lookups ----------------------------------------------------

// Functions lists every loaded function, ordered by identity.
func (r *Registry) Functions() []*Function {
	var out []*Function
	for _, g := range r.PackageList() {
		for _, n := range g.FunctionOrder {
			out = append(out, g.Functions[n])
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Identity() < out[j].Identity() })
	return out
}

// ResolveFunction looks a function up by its full identity. A bare name is
// refused naming every function the repository declares under the word, the
// host built-ins included (decision record 0101): a callable IS its
// authority, package and name, on a trigger, in an agent's tools, in a
// `permissions.call` grant and on the call route alike.
func (r *Registry) ResolveFunction(nameOrIdentity string) (*Function, error) {
	nameOrIdentity = r.Localize(nameOrIdentity)
	var names []string
	for _, f := range r.Functions() {
		if f.Identity() == nameOrIdentity {
			return f, nil
		}
		if f.Name == nameOrIdentity {
			names = append(names, f.Identity())
		}
	}
	if !Qualified(nameOrIdentity) {
		sort.Strings(names)
		return nil, errors.New(bareNameProblem("", "function", nameOrIdentity, names))
	}
	return nil, fmt.Errorf("unknown function %q", nameOrIdentity)
}

// RequiresApproval reports whether an agent's call of the function waits for
// the owner's approval before its body runs (decision record 0254).
func (fn *Function) RequiresApproval() bool {
	return fn.Approval == FunctionApprovalRequired
}
