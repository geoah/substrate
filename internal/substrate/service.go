package substrate

import (
	"context"
	"time"
)

// Service is the process-wide handle: schema files loaded, database
// connected, the shared schema migrated. One per process.
//
// The two doors that carry no bearer token are on it beside the rest: the
// OAuth callback and webhook ingress authenticate themselves and resolve the
// repository, so neither can be reached through a dataset.
type Service interface {
	// Repositories lists every repository the substrate holds. It is the
	// control-plane read the background loops enumerate through; there is no
	// control-plane repository and no operator dataset.
	Repositories(ctx context.Context) ([]RepositoryInfo, error)

	// FlushIndexes moves the entries the store holds pending for its shared
	// indexes into them, and answers how many pages there were. A server
	// calls it every few seconds, so that a write seldom has to while the
	// repository's other writes wait for it.
	FlushIndexes(ctx context.Context) (int64, error)

	// SkipIdleTick reports whether a dispatcher's tick need not run its
	// passes over the repository, by its id (Dataset.ProcessWorkspaceWatches,
	// ProcessScheduledActions and DispatchTriggers), because none could find
	// anything due before the next tick, every from now. It asks the store
	// nothing, and where it is unsure it answers false. A true answer stands
	// in for the passes: the caller asks once per tick and runs none.
	SkipIdleTick(repository string, every time.Duration) bool

	// Dataset opens a repository's dataset by its id, the authority.
	Dataset(ctx context.Context, repository string) (Dataset, error)

	// CreateRepository creates a repository and its control-plane row under
	// the authority it owns, seeded and open. Registration goes through it;
	// nothing else should, since a repository with no credential has no way
	// in.
	CreateRepository(ctx context.Context, repository string) (RepositoryInfo, error)

	// --- the door ---
	//
	// TOTPPolicy reports the verification the service actually performs.
	// A second factor may be enabled without being required of every person.
	TOTPPolicy() (enabled, required bool)

	// Registration is two calls and one write. BeginRegistration issues a
	// TOTP enrollment for an identity and creates NOTHING; Register takes it
	// back with one code and a password, and only then does anything durable
	// exist: the identity, its repository, and the first token. An abandoned
	// registration leaves no row, no seed and no record. The HTTP layer
	// applies the closed or invite gate to both calls.
	BeginRegistration(ctx context.Context, identity string) (TOTPEnrollment, error)
	Register(ctx context.Context, in RegisterInput) (RegisterResult, error)

	// Login verifies an identity's password and TOTP, picks the repository
	// it opens, and MINTS A TOKEN RECORD there, returning its secret exactly
	// once (ruling RB-5: sessions ARE token records; there is no session
	// concept beside them). A person in several repositories who names none
	// is refused with RepositoryRequiredError, listing them.
	Login(ctx context.Context, in LoginInput) (MintedToken, error)

	// Identity is the person behind an identity id: the name they sign in
	// with, whether they have a second factor, and the repositories they may
	// open.
	Identity(ctx context.Context, id string) (IdentityInfo, error)

	// SeenRelease is the last server release whose notes this person
	// acknowledged. AcknowledgeRelease only moves it forward.
	SeenRelease(ctx context.Context, id string) (string, error)
	AcknowledgeRelease(ctx context.Context, id, version string) error

	// ChangePassword and the TOTP re-enrollment pair carry the
	// password-factor rule: each takes BOTH current factors in
	// its input, so a leaked bearer token can never rotate the account it
	// stole. BeginTOTPReenrollment verifies the current factors and issues a
	// candidate seed without writing; ReenrollTOTP verifies the current
	// factors AND one code from the candidate before the swap.
	// ChangePassword returns the number of tokens ended when the server
	// requires a sign out everywhere on password change, nil otherwise.
	ChangePassword(ctx context.Context, in LoginInput, newPassword string) (*int, error)
	BeginTOTPReenrollment(ctx context.Context, in LoginInput) (TOTPEnrollment, error)
	ReenrollTOTP(ctx context.Context, in LoginInput, newSecret, newCode string) error

	// DeleteRepository takes both current factors, like the credential
	// changes, and erases the repository whole: every record, token, file
	// and the control-plane row. Nothing survives it, so the name is free to
	// register again.
	DeleteRepository(ctx context.Context, in LoginInput) error

	// RenameRepository takes both current factors, like DeleteRepository,
	// and gives the repository the name newName. The name it had stays one
	// of its names for 90 days (decision record 0287): it resolves to the
	// repository on every door and no registration or rename elsewhere takes
	// it. Nothing stored under `~` moves; the id, the keys and the webhook
	// address by id do not change.
	RenameRepository(ctx context.Context, in LoginInput, newName string) (RepositoryNames, error)

	// SignOutEverywhere takes both current factors, like the credential
	// changes, and ends every token the person holds, answering how many:
	// every sign-in, every token minted from one, every assistant's and
	// every app's. With newPassword set, the password changes first, under
	// the same verification.
	SignOutEverywhere(ctx context.Context, in LoginInput, newPassword string) (int, error)

	// Authenticate resolves a bearer secret to its dataset and token: one
	// SHA-256 lookup ACROSS repositories, which is what scopes the request to
	// the repository holding the matching token record.
	Authenticate(ctx context.Context, tokenSecret string) (Dataset, TokenInfo, error)

	// RevokeToken deletes only the token matching the secret, including a
	// retired grant. A nonempty clientID must match its approved app. Unknown
	// secrets and client mismatches succeed without revealing a token exists.
	RevokeToken(ctx context.Context, tokenSecret, clientID string) error

	// --- the doors that carry no bearer ---
	//
	// ReviewOAuth exchanges a browser-bound code for a pending grant and
	// returns its one-use review id. Only Dataset.OAuthConsent can activate it.
	ReviewOAuth(ctx context.Context, state, code string) (string, error)
	// RepositoryIDOf is the id of the repository a name or an id names now,
	// a former name in its hold included (decision record 0287), and
	// ErrNotFound for none. It is how a door that takes a name turns it into
	// an id once; past it, nothing is compared by name.
	RepositoryIDOf(ctx context.Context, nameOrID string) (string, error)
	// PublishedReleases lists the releases a repository publishes under an
	// authority, and PublishedClosure is one release's closure, byte for
	// byte (decision record 0291). Both read the repository by its id
	// without opening it, so a public read of a repository that publishes
	// nothing opens nothing, and both answer ErrNotFound for a repository
	// that is not served.
	PublishedReleases(ctx context.Context, repository, authority string) ([]Release, error)
	PublishedClosure(ctx context.Context, repository, pkg string, version int64) ([]byte, error)
	// ReceiveWebhook is public webhook ingress. The request carries no
	// bearer: the path names the repository, which the door has resolved to
	// its id (RepositoryIDOf), and the trigger, and the trigger's own key,
	// when it declares one, is the credential, unless ctx carries the
	// WithWebhookGrant mark for that repository id and trigger, which stands
	// in for it. Returns the fire id the delivery runs under;
	// every refusal that must not distinguish "no such trigger" from "wrong
	// key" or "disabled" is ErrNotFound.
	ReceiveWebhook(ctx context.Context, authority, trigger, key string, req WebhookRequest) (string, error)
	// CheckWebhook runs ReceiveWebhook's checks without a request and
	// answers the same ErrNotFound for every refusal. The door asks it before
	// it holds a delivery slot or reads a body, so a request for no such
	// webhook costs neither; ReceiveWebhook checks again. It answers the
	// inline bytes the trigger admits, which the door reads the body under,
	// and whether the request's signature is its only credential.
	CheckWebhook(ctx context.Context, authority, trigger, key string) (WebhookTarget, error)

	// InstanceID is this server's instance id, minted at its first boot and
	// kept for good. GET /.well-known/substrate/server.json serves it, so a
	// server reading a domain's `_substrate` record can check that the
	// `server=` origin it names reaches this server (decision 0208). It is a
	// consistency check, not authentication: a proxy relays it.
	InstanceID() string

	Close() error
}
