package substrate

import (
	"context"
	"time"

	"github.com/geoah/substrate/internal/bridge"
)

// Dataset is one repository's fully isolated dataset: every operation the
// HTTP layer, the console and the background loops reach for, from the five
// mutations and the reads to vocabulary apply, triggers, functions, agents,
// bundles and blobs. Implementations are safe for concurrent use.
//
// It is ONE interface, not a core plus optional extensions a consumer
// type-asserts: a verb declared here is a verb every implementation owes,
// the engine's dataset and the API's scoped and assistant wrappers. A
// consumer calls the method; no endpoint has a "this deployment cannot"
// branch to take.
//
// The interface is this module's own seam and promises nothing outside it:
// the package is internal, so a method moves whenever every implementation
// moves with it. What a client builds on is the routes served from here, and
// discovery lists them as features, each with its stability
// (internal/api/features.go).
type Dataset interface {
	Repository() RepositoryInfo

	// --- kind registry (builtin + installed) ---
	Kinds(ctx context.Context) ([]KindInfo, error)
	// KindByRef resolves a kind REFERENCE, in full
	// ("samples.substrate.reamde.dev/tasks/task"). A bare "task" is refused
	// as ErrValidation naming every identity carrying the word, and an
	// unknown full reference is ErrNotFound (decision record 0101). A REST collection segment IS the kind name, so
	// the segments a request addresses spell the reference this resolves, with
	// nothing to look up in between (decision 0033).
	KindByRef(ctx context.Context, ref string) (KindInfo, error)
	// KindRetentions answers how long each declared kind's history is kept
	// in the repository: declared, overridden and in effect (decision 0282).
	KindRetentions(ctx context.Context) ([]KindRetention, error)

	// --- units (decision 0186) ---
	// Units answers the repository's unit and conversion records as one
	// graph at one revision, read in one snapshot, with the shipped records
	// the last seed skipped.
	Units(ctx context.Context) (UnitTable, error)
	// ConvertUnit converts one value through the repository's graph. A unit
	// the graph does not hold, or two units nothing joins, is ErrValidation.
	ConvertUnit(ctx context.Context, in UnitConvert) (UnitConversion, error)

	// --- the five mutations ---
	// Record identity is the FULL (type, id) pair: every
	// addressed mutation names the type beside the id — a bare id names
	// nothing. `typ` is the kind's full identity, exactly like PutInput.Kind;
	// a bare name is refused (decision record 0101).
	Put(ctx context.Context, actor Actor, in PutInput) (*Record, error)
	Patch(ctx context.Context, actor Actor, typ, id string, in PatchInput) (*Record, error)
	// Delete tombstones one record. The input carries the optional version
	// precondition; a zero DeleteInput is an unconditional delete.
	Delete(ctx context.Context, actor Actor, typ, id string, in DeleteInput) (*Record, error)
	// Merge/Split return the command-as-record record
	// (substrate.reamde.dev/core/recordmerge / substrate.reamde.dev/core/recordsplit); creating the
	// record performs the operation. Merge joins two records of ONE type, the
	// one MergeInput.Kind names. Each input carries its optional version
	// preconditions; a zero one is unconditional.
	Merge(ctx context.Context, actor Actor, in MergeInput) (*Record, error)
	Split(ctx context.Context, actor Actor, in SplitInput) (*Record, error)
	// MoveSecret makes a value a record holds one of the owner's secrets and
	// leaves the record a reference to it; CreateSSHKey makes a key pair whose
	// private half is one. Both are a person's alone and answer the secret's
	// record, which carries no value (decision 0360).
	MoveSecret(ctx context.Context, actor Actor, in SecretMove) (*Record, error)
	CreateSSHKey(ctx context.Context, actor Actor, in SSHKeyCreate) (*Record, error)
	// Pin keeps each named property's current value: sync leaves it alone
	// until it is released. Release hands each named property back to sync,
	// which picks its value among the live offers. Both are recorded in
	// history, both work on a required property, and both answer the record
	// with its marks (decision 0284).
	Pin(ctx context.Context, actor Actor, typ, id string, in MarkInput) (*Record, error)
	Release(ctx context.Context, actor Actor, typ, id string, in MarkInput) (*Record, error)
	// Forget erases a live record's history but its current state, or
	// finishes an erasure that waits (decision 0304): the owner's alone.
	Forget(ctx context.Context, actor Actor, typ, id string, in ForgetInput) (*Erasure, error)

	// --- reads ---
	// Get returns the full record by its (type, id) identity: properties,
	// labels, annotations and machine states. A reference property carries the
	// records this one points at; what points BACK through a recordmapping's
	// subject slot rides beside it as LinkedFrom, and the general reverse read
	// is a List under Filter.Referencing. A former id resolves within the type,
	// and LinkedFrom counts pointers written under one.
	Get(ctx context.Context, typ, id string) (*Record, error)
	List(ctx context.Context, q Query) (*Page, error)
	// Window is the engine's half of a window read (occurrence.go): the rows
	// after a key, every candidate series and the overrides claiming slots in
	// the window, read on one snapshot. internal/window expands and merges;
	// the engine holds no expander.
	Window(ctx context.Context, q WindowQuery) (*WindowPage, error)
	// Aggregate is the aggregate read (aggregate.go, decision 0161): the
	// observed index or a declared number of the filtered kinds, reduced
	// into buckets on one snapshot. Every refusal (two selectors, a reducer
	// the form does not take, a unit no linear conversion reaches, a request over
	// budget) is an ErrValidation naming what it refuses, before any index
	// row is read.
	Aggregate(ctx context.Context, q AggregateQuery) (*AggregateResult, error)
	Search(ctx context.Context, in SearchInput) (SearchResult, error)
	// Passages searches only the visible text supplied by the caller.
	Passages(ctx context.Context, q string, records []*Record, started time.Time) (map[string][]Passage, bool, error)
	Neighborhood(ctx context.Context, in NeighborhoodInput) (NeighborhoodResult, error)
	Changes(ctx context.Context, after int64, f ChangeFilter, limit int) ([]Change, error)
	// Head is the changelog's highest committed seq and its history
	// generation, the pair a `from` cursor is held to before it resumes.
	Head(ctx context.Context) (ChangelogHead, error)
	// WatchSignal delivers a coalesced head-change signal: each value is the
	// highest committed changelog seq known when the signal fired, coalesced
	// over a short window (~300ms) so a burst of writes wakes a consumer once.
	// It is a hint to refetch Changes from your cursor, never a delivery of
	// the changes themselves, and it is level-triggered — a consumer that
	// missed intermediate values still catches up from its cursor. The
	// channel closes when ctx ends. This is the SEMANTIC contract; how the
	// signal is fanned out across replicas is an implementation detail, not
	// promised here.
	WatchSignal(ctx context.Context) <-chan int64

	// --- tokens (RECORDS in this repository; the secret is hashed) ---
	// MintToken writes one token record and returns its secret, shown
	// exactly once. ExpiresAt is optional; nil lives until the record is
	// deleted. Scopes nil is a full-access token, the only kind every door
	// but the app authorization flow mints. Revoking is deleting the
	// record — through these endpoints or the ordinary record delete, which
	// is the same write either way.
	MintToken(ctx context.Context, in MintTokenInput) (TokenInfo, string, error)
	Tokens(ctx context.Context) ([]TokenInfo, error)
	// PersonRoles are the roles the person a request acts for holds in this
	// repository, read on each request (decision 0275): none for a person
	// whose actor is gone or disabled.
	PersonRoles(ctx context.Context) ([]RoleRules, error)

	// --- background loops and the operator's re-embed ---
	// RunGC performs one owner-reference mark-and-collect sweep for
	// records tombstoned with no remaining finalizers; returns the records
	// it purged plus the blobs it collected.
	RunGC(ctx context.Context) (int, error)
	// ProcessEmbedQueue drains up to batch pending embed items through the
	// repository's own embeddings provider. A repository that names none
	// drains nothing and returns 0.
	ProcessEmbedQueue(ctx context.Context, batch int) (int, error)
	// Reembed enqueues every embeddable property whose stored vectors did not
	// come from the repository's currently resolved embeddings provider and
	// model. Its one caller is the operator's `substratectl repository
	// reembed`, over the DSN; no HTTP route reaches it. It buys nothing
	// itself: the queue is the work, and the drain is what pays for it, so an
	// interrupted re-embed resumes on the next pass.
	// all enqueues every embeddable property regardless of what produced its
	// vectors, which is the answer to a gateway swapped behind an unchanged
	// provider row and model name.
	Reembed(ctx context.Context, all bool) (ReembedReport, error)

	// --- the changefeed's backward page and per-row trigger stance ---
	ChangesBefore(ctx context.Context, before int64, f ChangeFilter, limit int) ([]Change, error)
	ChangeTriggers(ctx context.Context, changes []Change) (map[int64][]ChangeTrigger, error)

	// --- vocabulary (kinds, traits and property types are records) ---
	// ApplyVocabularyDocuments admits a batch in ONE transaction: every
	// document or none, activation on commit. A batch whose conversion plan is
	// lossy is refused here, under ErrLossyConversion; it takes the confirmed
	// form below.
	ApplyVocabularyDocuments(ctx context.Context, actor Actor, docs []map[string]any) ([]*Record, error)
	// TakeOverPackage stops following a document publisher, or makes a package an app declared under its `declare:`
	// scope the owner's (decision 0205): its row's declaredBy becomes actor,
	// so the owner's doors write its declarations again. confirm repeats the
	// package identity; only the owner's own hand may take one; nothing but
	// the row's declaredBy moves.
	TakeOverPackage(ctx context.Context, actor Actor, pkg, confirm string) (*Record, error)
	// PlanVocabularyApply stages the batch read-only and answers what admitting
	// it would refuse and what it would rewrite.
	PlanVocabularyApply(ctx context.Context, actor Actor, docs []map[string]any) (VocabularyPlan, error)
	// PlanVocabularyApplyWith is the preview of ApplyVocabularyDocumentsWith:
	// the same batch under the same decisions (the Origin a rehomed sample
	// claims; a Confirm is ignored, a preview has nothing to consent to), so
	// the hash it answers is the one the confirmed apply recomputes.
	PlanVocabularyApplyWith(ctx context.Context, actor Actor, docs []map[string]any, opts VocabularyApply) (VocabularyPlan, error)
	// ApplyVocabularyDocumentsWith carries the caller's decisions, the
	// confirmation a lossy plan needs among them (decision 0067).
	ApplyVocabularyDocumentsWith(ctx context.Context, actor Actor, docs []map[string]any, opts VocabularyApply) ([]*Record, error)
	// PlanShippedUpgrade previews the boot upgrade: one entry per shipped
	// package this repository holds as shipped vocabulary. It writes nothing.
	PlanShippedUpgrade(ctx context.Context) ([]ShippedUpgrade, error)
	// DeclarationProgress is what the server does about the repository's
	// declarations now: the apply under way, whom it waits for, and the
	// indexes still to be built.
	DeclarationProgress(ctx context.Context) (DeclarationProgress, error)

	// --- triggers and callables ---
	// The trigger verbs: status is computed, a replay is a cursor reset, a run
	// is one synthesized delivery, a wake is an immediate scan, and
	// CallFunction is the callable invocation API (`mode: call`).
	TriggerStatuses(ctx context.Context) ([]TriggerStatus, error)
	// SyncStatuses is the synchronization read over every record of a kind
	// binding the core `sync` trait: the trait's properties joined with the
	// record triggers on its kind (decision 0085). Computed, like a trigger's.
	SyncStatuses(ctx context.Context) ([]SyncStatus, error)
	ReplayTrigger(ctx context.Context, id string, from int64) error
	RunTrigger(ctx context.Context, id, recordKind, recordID string) (int, error)
	WakeTrigger(ctx context.Context, id string) (int, error)
	TriggerFailures(ctx context.Context, id string) ([]TriggerFailure, error)
	RetryTriggerFailure(ctx context.Context, id string, failureID int64) (int, error)
	// ForgetTriggerFailure drops one parked delivery without running it: the
	// row an operator has judged stale, whose callable or record may be long
	// gone, and which a retry therefore cannot clear.
	ForgetTriggerFailure(ctx context.Context, id string, failureID int64) error
	// CallFunction takes the caller's actor for the call run a networked
	// function writes; the function's effects carry the function's own.
	CallFunction(ctx context.Context, caller Actor, name string, args any) (any, int, error)
	// DispatchTriggers is the dispatcher pass the service loop drives: each
	// enabled record trigger drains its changelog backlog, and beside them
	// each enabled schedule trigger fires its due occurrences, looking again
	// until the record triggers are done; every trigger runs for at most a
	// bounded share of the pass. The triggers of agents run behind the pass,
	// which does not wait for them, and work until ctx ends. Nothing reachable
	// from the network calls it.
	DispatchTriggers(ctx context.Context) (int, error)
	// DispatchRecordTriggers is the pass a commit asks the service for: the
	// record triggers of DispatchTriggers without what its ticks pace. It
	// and DispatchTriggers never run at once for one repository.
	DispatchRecordTriggers(ctx context.Context) (int, error)
	// ProcessTriggers is the same pass with the agents in it, for a caller
	// that waits for their work.
	ProcessTriggers(ctx context.Context) (int, error)

	// --- agents ---
	// CallAgent is the call API's agent half; ChatAgent is the same loop with a
	// live client attached.
	CallAgent(ctx context.Context, name string, input any) (*AgentResult, error)
	//
	// A chat turn runs detached from its client: ChatAgent streams it
	// through emit and returns ctx.Err() when the client leaves first, and
	// the turn runs on to its own settle.
	ChatAgent(ctx context.Context, actor Actor, name string, in ChatInput, emit func(AgentEvent)) (*AgentResult, error)
	// AttachAgentTurn streams the running detached turn of threadID through
	// emit, replay then live, and returns its settled result.
	// ErrNoRunningTurn when no turn this process streams runs on the thread;
	// ErrNotFound when the thread does not exist; ctx.Err() when the client
	// left first.
	AttachAgentTurn(ctx context.Context, threadID string, emit func(AgentEvent)) (*AgentResult, error)
	// ContinueAgentTurn runs a continuation of threadID with no user message
	// (decision 0312): the stored rows are the whole context, and the turn
	// streams through emit as a chat turn does. ErrThreadBusy while a turn
	// runs on the thread, ErrNothingToContinue when its last turn finished,
	// ErrNotFound when the thread does not exist.
	ContinueAgentTurn(ctx context.Context, actor Actor, threadID string, emit func(AgentEvent)) (*AgentResult, error)
	// StopAgentTurn cancels the running detached turn of threadID on behalf
	// of actor and returns its settled result. ErrNoRunningTurn and
	// ErrNotFound as above.
	StopAgentTurn(ctx context.Context, actor Actor, threadID string) (*AgentResult, error)
	// SweepResolutions is the resume-recovery pass the service loop drives:
	// settled threads whose newest resolution row postdates their settlement
	// get their dropped continuation back, after a `running` thread whose
	// lease expired with no live loop behind it settles to `error`.
	SweepResolutions(ctx context.Context) (int, error)

	// --- bundles ---
	// The bundle lifecycle: status is computed; disable/enable and uninstall
	// are reversible runtime state; purge tombstones the owned package's data
	// through the finalizer flow; StartOAuth begins the host connect flow for
	// one account record, named by its record path
	// `<authority>/<package>/<kind>/<id>` and by nothing shorter (record 0102).
	BundleStatuses(ctx context.Context) ([]BundleStatus, error)
	// BundleStatusesUncounted is BundleStatuses without the two fields read
	// off the live data rows: Accounts and LiveRecords are zero. Counting
	// them reads every live row of every installed kind, so the catalog,
	// which needs only what is installed, at which version and from where,
	// reads this instead and costs the same at any record count (issue
	// #1086).
	BundleStatusesUncounted(ctx context.Context) ([]BundleStatus, error)
	BundleStatus(ctx context.Context, id string) (BundleStatus, error)
	// BundlePackage resolves the package a bundle owns (from the live registry
	// or stored rows) for the lifecycle scope gate.
	BundlePackage(ctx context.Context, id string) (string, error)
	DisableBundle(ctx context.Context, id string) error
	EnableBundle(ctx context.Context, id string) error
	// BindBundleInput points a bundle's input at a chosen record (empty record
	// clears the choice), the explicit step of input resolution.
	BindBundleInput(ctx context.Context, id, input, record string) error
	UninstallBundle(ctx context.Context, id string) error
	PurgeBundle(ctx context.Context, id string) (int, error)
	StartOAuth(ctx context.Context, actor Actor, record string) (string, error)
	OAuthConsent(ctx context.Context, id, action string) (OAuthConsent, error)
	TypesImplementing(ctx context.Context, trait string) ([]KindInfo, error)
	// InstallBundleClosure admits the vocabulary closure AND the shipped
	// delivery wiring as ONE repository transaction, so a data-document failure
	// rolls the vocabulary apply back with it.
	InstallBundleClosure(ctx context.Context, actor Actor, vocabularyDocs []map[string]any, dataDocs []PutInput, opts BundleInstall) ([]*Record, error)
	// PlanBundleUpgrade is the read-only preview beside InstallBundleClosure:
	// what installing the shipped closure over the stored declarations would
	// move, the guard lines the install would refuse it on, and the conversion
	// plan it would run.
	PlanBundleUpgrade(ctx context.Context, vocabularyDocs []map[string]any) (BundleUpgrade, error)
	// The OAuth upkeep passes the service loop drives: refresh keeps stored
	// tokens fresh, the finalizer pass revokes and releases deleted accounts
	// ahead of GC.
	RefreshOAuthTokens(ctx context.Context) (int, error)
	ProcessOAuthFinalizers(ctx context.Context) (int, error)
	// Remote MCP server discovery and OAuth start (internal/engine/mcp*.go).
	RefreshMCPServer(ctx context.Context, actor Actor, id string) (*MCPServerRefresh, error)
	RefreshMCPServers(ctx context.Context) (int, error)
	StartMCPOAuth(ctx context.Context, actor Actor, id string) (MCPOAuthStart, error)
	// Machines that environments run on (internal/engine/machine*.go).
	//
	// KeepMachines keeps the links to the repository's machines up from the
	// first call on, and settles them with the records at each.
	KeepMachines(ctx context.Context) error
	// NewMachineToken makes the token that a machine's agent connects with,
	// and ends the one before and its link.
	NewMachineToken(ctx context.Context, actor Actor, provider string) (string, error)
	// CheckMachineToken refuses a token that connects no machine here now:
	// ErrAuth for one that is not a machine's, ErrUnavailable for one that is
	// paused, ErrConflict while another agent answers on its link.
	CheckMachineToken(ctx context.Context, token string) error
	// AcceptMachine takes over the link that an agent opened with token. It
	// closes the link where it answers an error.
	AcceptMachine(ctx context.Context, token string, link MachineLink) error
	// ConnectMachine tries a machine now and answers with how it stands.
	ConnectMachine(ctx context.Context, actor Actor, provider string) (*MachineStatus, error)
	// PrepareEnvironment prepares an environment on a machine anew.
	PrepareEnvironment(ctx context.Context, actor Actor, id string) (*EnvironmentStatus, error)
	// ProcessScheduledActions runs one pass over the due scheduledaction
	// records: it makes their changes and starts their agents, whose runs may
	// outlast it. It answers how many of both.
	ProcessScheduledActions(ctx context.Context) (int, error)
	// CloseAgentWorkspace discards one idle draft at the task version the
	// owner reviewed, preserving its thread and saved results.
	CloseAgentWorkspace(ctx context.Context, actor Actor, taskID string, ifVersion int64) error
	// ProcessWorkspaceWatches starts a background poll of each due or canceled
	// workspace watch, and answers how many it started.
	ProcessWorkspaceWatches(ctx context.Context) (int, error)
	// CheckWorkspaceWatch reports whether watchID names an active workspace
	// watch accepting completion callbacks, without opening its secret.
	CheckWorkspaceWatch(ctx context.Context, watchID string) error
	// TriggerWorkspaceWatch validates a signed sandbox completion webhook and wakes its watch.
	TriggerWorkspaceWatch(ctx context.Context, watchID, timestamp, signature string, body []byte) error
	// External agent bridges (internal/engine/agentbridge.go).
	NewBridgeToken(ctx context.Context, actor Actor, bridgeID string) (string, error)
	CheckBridgeToken(ctx context.Context, token string) (string, error)
	AcceptBridge(ctx context.Context, token string, conn bridge.Conn) error
	SyncBridgeCatalog(ctx context.Context, bridgeID string, payload bridge.CatalogPayload) error
	SyncBridgeData(ctx context.Context, bridgeID string, payload bridge.SyncPayload) (bridge.SyncResult, error)
	PushBridgeEvents(ctx context.Context, bridgeID string, payload bridge.EventsPayload) error

	// --- blobs ---
	// The content-addressed byte store, repository-scoped: store bytes
	// (deriving the digest, minting the blob manifest) and stream them back by
	// digest.
	PutBlob(ctx context.Context, actor Actor, up BlobUpload, data []byte, wantDigest string) (*BlobInfo, error)
	GetBlob(ctx context.Context, digest string) (*BlobInfo, []byte, error)
	// StatBlob is GetBlob's manifest without the bytes: a not-found unless
	// the bytes are stored, read without touching them.
	StatBlob(ctx context.Context, digest string) (*BlobInfo, error)

	// --- the owner's recovery export ---
	// Export is the repository's directory as of one committed point, streamed
	// as a tar in the layout a data root has and the format an operator's
	// `repository snapshot` writes (decision 0069). The bearer token is the
	// whole credential, because a token already reads every record and every
	// blob the stream carries, and the sealed files in it are ciphertext under
	// a key the stream does not hold.
	//
	// Export pins the committed point and returns the export that streams
	// it. Pinning is short and serializes with the repository's writes; the
	// streaming does not, so writes go on while a client downloads and the
	// stream stays the point it pinned. The context is the stream's too: a
	// caller that goes away ends it.
	Export(ctx context.Context) (Export, error)

	// --- domain verification (decision 0208) ---
	// PlanPublish answers what publishing one of the repository's own
	// packages under an authority would do, and what refuses it now,
	// writing nothing; Publish does it, the caller having read the
	// authority's proof (decision record 0289). ReleasePackage answers the
	// next release of a package the repository publishes, and writes it
	// when in.Confirm says so. Releases lists the
	// releases under an authority, every one when it is empty, and
	// ReleaseClosure is one release's closure, byte for byte (decision
	// record 0291).
	PlanPublish(ctx context.Context, actor Actor, in PublishInput) (PublishPlan, error)
	Publish(ctx context.Context, actor Actor, in PublishInput) (PublishPlan, error)
	ReleasePackage(ctx context.Context, actor Actor, in ReleaseInput) (ReleasePlan, error)
	Releases(ctx context.Context, authority string) ([]Release, error)
	ReleaseClosure(ctx context.Context, pkg string, version int64) ([]byte, error)

	// DomainState reads the pending proof and the verified stamp off the
	// repository record.
	DomainState(ctx context.Context) (DomainState, error)
	// StartDomainVerification answers the pending proof, minting one when
	// none is pending, so a second start never invalidates a record the owner
	// already published.
	StartDomainVerification(ctx context.Context) (DomainState, error)
	// MarkDomainVerified stamps `domainVerifiedAt` on the repository record
	// and spends the pending proof, which must still be proof, the one the
	// caller checked in DNS: a proof another check spent, or one minted
	// since, answers ErrConflict. An empty proof is a name the caller
	// verified without a record, and spends whatever is pending.
	MarkDomainVerified(ctx context.Context, proof string) (time.Time, error)

	// --- app builds (decision 0213) ---
	// RecordAppBuild records, on the request's own app token
	// (PrincipalFrom), what its build said at a set up check: the floor of
	// each package it needs, its software version, and the time. A token
	// with no app behind it records nothing.
	RecordAppBuild(ctx context.Context, packages map[string]int64, softwareVersion string) error
	// CompleteAppAddon removes a waiting approval after the catalog installs
	// its package. Repeating it or completing a revoked token is a no-op.
	CompleteAppAddon(ctx context.Context, tokenID, packageID string) error

	// --- operator defaults (decision 0235) ---
	// OperatorDefaults answers each slot the repository spends a key through
	// that the operator could fill (its llm/provider rows and its embeddings
	// provider), each resolved by the same reads dispatch and the embed drain
	// use, and today's allowance. On a deployment with no operator defaults
	// file Operator is nil, every item's source is own or none, and no item
	// says the operator offers it.
	OperatorDefaults(ctx context.Context) (OperatorDefaults, error)

	// --- speech the operator pays for (docs/speech.md) ---
	// SpeechProviders answers the speech vendors the operator's file pays
	// for, empty on a deployment with none.
	SpeechProviders(ctx context.Context) (SpeechProviders, error)
	// Transcribe turns one WAV recording into text on provider's batch
	// model, charged to the allowance at the recording's length. language
	// is a BCP 47 tag or empty. A provider the operator does not pay for is
	// ErrNotFound, audio that is not 16-bit PCM WAV ErrValidation, and a
	// day past the allowance ErrAllowance.
	Transcribe(ctx context.Context, provider, language string, wav []byte) (*Transcription, error)
	// OpenSpeechSession mints a live session on provider's live model,
	// charged to the allowance at its longest. A provider the operator pays
	// for with no live model is ErrValidation.
	OpenSpeechSession(ctx context.Context, in SpeechSessionInput) (*SpeechSession, error)

	// --- the models each row offers (decision 0242) ---
	// ModelOffers answers, for each live llm/provider row, the model ids it
	// can run priced: the operator's list where the operator serves the row,
	// else the models its own pricing entries name and its llm/model records
	// price. App approval offers a provider input only a row that prices a
	// model of each of its agents.
	ModelOffers(ctx context.Context) (map[string][]string, error)

	// --- live bidirectional voice ---
	// VoiceCapabilities lists every voice-enabled agent and whether its live
	// provider credential resolves.
	VoiceCapabilities(ctx context.Context) (VoiceCapabilities, error)
	// OpenVoiceSession opens a full-duplex live voice session on agentName
	// using a standard chat thread.
	OpenVoiceSession(ctx context.Context, actor Actor, agentName string, req VoiceSessionRequest) (VoiceSession, error)
	// SubscribeVoiceControl streams asynchronous voice alerts (pending
	// approvals, interactions, background completions) for an idle client or
	// hardware endpoint until the returned cancel func is called or ctx ends.
	SubscribeVoiceControl(ctx context.Context, actor Actor, deviceID string) (<-chan VoiceControlEvent, func(), error)
}

// ReembedReport is what one Reembed enqueued: the pair every vector will name
// once the queue drains, and how many properties are waiting.
type ReembedReport struct {
	// Provider is the llm/provider row id and Model the model it names.
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// Enqueued counts the (record, property) pairs now waiting, including any
	// that were already queued.
	Enqueued int `json:"enqueued"`
	// All reports whether the scan ignored the stored provenance.
	All bool `json:"all"`
}
