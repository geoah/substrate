package engine

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// How an environment provider is reached. The last two are machines, which
// run Substrate's agent.
const (
	connectWorker = "worker"
	connectAgent  = "agent"
	connectSSH    = "ssh"
)

const (
	machineWaiting   = "waiting"
	machineConfirm   = "confirm"
	machineConnected = "connected"
	machineError     = "error"

	environmentUnreachable = "unreachable"

	maxMachineCommand = 16 << 10
)

func isMachine(provider *erow) bool {
	if provider == nil || provider.DeletedAt != nil {
		return false
	}
	connect := propString(provider, "connect")
	return connect == connectAgent || connect == connectSSH
}

var (
	machineHost    = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,251}[A-Za-z0-9])?$`)
	machineUser    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,63}$`)
	machineHostKey = regexp.MustCompile(`^[a-z0-9][a-z0-9@.-]{0,63} ([A-Za-z0-9+/]+={0,2})$`)
	machinePackage = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9@/+._:=~-]{0,127}$`)
	machineImage   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@-]{0,511}$`)
)

func machineSSH(v any) map[string]any {
	ssh, _ := v.(map[string]any)
	return ssh
}

func sshText(ssh map[string]any, field string) string {
	text, _ := ssh[field].(string)
	return text
}

func sshPort(ssh map[string]any) int {
	if port := intFrom(ssh["port"]); port > 0 {
		return port
	}
	return 22
}

// guardMachine holds a provider to one way of reaching it, and reports
// whether that is as a machine.
func (t *txn) guardMachine(sp *applySpec, prop func(string) any) (bool, error) {
	connect, _ := prop("connect").(string)
	is := connect == connectAgent || connect == connectSSH
	if sp.existing != nil && sp.existing.DeletedAt == nil && isMachine(sp.existing) != is {
		if names, err := t.environmentsOf("environmentProvider", sp.id); err != nil {
			return is, err
		} else if len(names) > 0 {
			return is, fmt.Errorf("%w: %s uses this provider. Remove it before you change between a machine and a worker address", substrate.ErrConflict, strings.Join(names, ", "))
		}
	}
	if err := t.guardMachineHand(sp, prop, is); err != nil {
		return is, err
	}
	ssh := machineSSH(prop("ssh"))
	if connect != connectSSH && ssh != nil {
		return is, fmt.Errorf("%w: only a provider that is reached over SSH has SSH settings", substrate.ErrValidation)
	}
	if !is {
		if prop("runtime") == string(machine.RuntimeHost) {
			return is, fmt.Errorf("%w: commands can only run directly on a machine that is connected with an agent or over SSH", substrate.ErrValidation)
		}
		return is, nil
	}
	if len(providerConnections(prop("connections"))) > 0 {
		return is, fmt.Errorf("%w: a machine has no worker connections. Each of its environments gets its own", substrate.ErrValidation)
	}
	if connect == connectAgent {
		return is, nil
	}
	return is, guardMachineSSH(sp, ssh)
}

// guardMachineHand holds which machine a provider is, and whether it is used,
// to a person's own hand. A change request is chosen by whoever proposed it,
// also when a person accepts it.
func (t *txn) guardMachineHand(sp *applySpec, prop func(string) any, is bool) error {
	if t.choosesSecrets() || t.systemDecides() || t.movingRecords {
		return nil
	}
	was := &erow{Props: map[string]any{}}
	if sp.existing != nil && !sp.resurrect {
		was = sp.existing
	}
	if !is && !isMachine(was) {
		return nil
	}
	for _, name := range []string{"connect", "ssh", "agentSubstrate", "enabled"} {
		if !jsonEqual(prop(name), was.Props[name]) {
			return fmt.Errorf("%w: only a person says which machine or cluster this is and turns it on, not a request or a program", substrate.ErrForbidden)
		}
	}
	return nil
}

func guardMachineSSH(sp *applySpec, ssh map[string]any) error {
	host := sshText(ssh, "host")
	if _, err := netip.ParseAddr(host); err != nil && !machineHost.MatchString(host) {
		return fmt.Errorf("%w: enter the machine's name or address without a user or port", substrate.ErrValidation)
	}
	user := sshText(ssh, "user")
	if !machineUser.MatchString(user) {
		return fmt.Errorf("%w: enter the user that Substrate signs in as", substrate.ErrValidation)
	}
	if user == "root" {
		return fmt.Errorf("%w: choose an ordinary user, not root: the agent and its commands have that user's rights", substrate.ErrValidation)
	}
	if key := propRefID(ssh["key"]); key == "" || strings.Contains(key, "/") {
		return fmt.Errorf("%w: choose one of your own secrets as the SSH key", substrate.ErrValidation)
	}
	written, writes := sp.props["ssh"].(map[string]any)
	if !writes {
		return nil
	}
	key, named := written["hostKey"]
	if !named && sp.existing != nil && !sp.resurrect {
		// A write that leaves the machine's address alone and says nothing of
		// its key does not take back what the owner confirmed.
		old := machineSSH(sp.existing.Props["ssh"])
		if sshText(old, "host") == host && sshPort(old) == sshPort(ssh) && sshText(old, "hostKey") != "" {
			written["hostKey"] = sshText(old, "hostKey")
		}
		return nil
	}
	text, _ := key.(string)
	if text == "" {
		delete(written, "hostKey")
		return nil
	}
	match := machineHostKey.FindStringSubmatch(text)
	if match == nil || len(text) < 40 || len(text) > 8192 {
		return fmt.Errorf("%w: a host key is its type and its base64 text", substrate.ErrValidation)
	}
	if _, err := base64.StdEncoding.DecodeString(match[1]); err != nil {
		return fmt.Errorf("%w: a host key is its type and its base64 text", substrate.ErrValidation)
	}
	return nil
}

// stampMachine takes back what the engine knew of a machine when its owner
// changes how it is reached. It runs after the owner's own values were held to
// their writers, for these are the engine's.
func (t *txn) stampMachine(sp *applySpec, before, row *erow, accepted []string, deleted map[string]bool) []string {
	if t.exempts(sp.ty.Identity) {
		return accepted
	}
	clear := func(names ...string) {
		for _, name := range names {
			if _, ok := row.Props[name]; ok {
				delete(row.Props, name)
				deleted[name] = true
				accepted = append(accepted, name)
			}
		}
	}
	known := before != nil && !sp.resurrect
	old, next := map[string]any{}, machineSSH(row.Props["ssh"])
	if known {
		old = machineSSH(before.Props["ssh"])
	}
	moved := !known || propString(before, "connect") != propString(row, "connect") ||
		sshText(old, "host") != sshText(next, "host") || sshPort(old) != sshPort(next) || sshText(old, "user") != sshText(next, "user")
	if moved {
		clear("machine", "lastSeen", "tokenHash")
	}
	if !isMachine(row) {
		clear("status", "statusDetail", "offeredHostKey", "removing")
		return accepted
	}
	if moved || !jsonEqual(old, next) || before.Props["enabled"] != row.Props["enabled"] {
		clear("statusDetail", "offeredHostKey")
		if row.Props["status"] != machineWaiting {
			row.Props["status"] = machineWaiting
			accepted = append(accepted, "status")
		}
	}
	return accepted
}

// environmentsOf are the names of the live environments that point at a
// record through property.
func (t *txn) environmentsOf(property, id string) ([]string, error) {
	rows, err := t.machineEnvironments(property, id)
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		names = append(names, environmentName(row))
	}
	return names, err
}

func environmentName(env *erow) string {
	return fmt.Sprintf("%q", cmp.Or(propString(env, "label"), env.ID))
}

func (t *txn) machineEnvironments(property, id string) ([]*erow, error) {
	rows, err := t.ds.liveRowsOn(t.ctx, t.tx, vocabulary.KindLLMEnvironment)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(rows, func(row *erow) bool { return propRefID(row.Props[property]) != id }), nil
}

// fillMachineEnvironment completes an environment whose provider is a machine
// from that provider and its repository record, and gives it its connection. It
// reports whether the environment is such a one.
func (t *txn) fillMachineEnvironment(sp *applySpec, prop func(string) any) (bool, error) {
	provider, err := t.loadRow(eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: propRefID(prop("environmentProvider"))}, false)
	if err != nil || !isMachine(provider) {
		return false, err
	}
	repo, err := t.loadRow(eref{Kind: vocabulary.KindLLMCodeRepository, ID: propRefID(prop("codeRepository"))}, false)
	if err != nil {
		return true, err
	}
	kept := sp.existing != nil && !sp.resurrect
	var checkout map[string]any
	switch {
	case repo != nil && repo.DeletedAt == nil:
		checkout = repo.Props
	case kept && propString(sp.existing, "repository") != "" && jsonEqual(prop("codeRepository"), sp.existing.Props["codeRepository"]):
		// The repository's record is gone, and the environment goes on with
		// what it has.
		checkout = sp.existing.Props
	default:
		return true, fmt.Errorf("%w: choose the code repository that this environment prepares", substrate.ErrValidation)
	}
	if kept && jsonEqual(prop("environmentProvider"), sp.existing.Props["environmentProvider"]) && anotherCheckout(sp.existing.Props, checkout) {
		if err := t.guardOpenDrafts([]*erow{sp.existing}, checkout); err != nil {
			return true, err
		}
	}
	if sp.props == nil {
		sp.props = map[string]any{}
	}
	// A machine can offer more than one place to run commands in. Whoever
	// chose a container for them must never find them on the machine itself, so
	// the provider's is only for an environment that names none.
	runtime, _ := prop("runtime").(string)
	if runtime == "" {
		runtime = propString(provider, "runtime")
		sp.props["runtime"] = runtime
	}
	if err := guardMachineSettings(prop, runtime); err != nil {
		return true, err
	}
	if prop("lifecycle") == nil {
		sp.props["lifecycle"] = "ondemand"
	}
	sp.props["provider"] = referenceValueOf(vocabulary.RecordPath(vocabulary.KindLLMMCPServer, sp.id))
	for _, name := range checkoutNames {
		sp.props[name] = checkout[name]
	}
	label, _ := prop("label").(string)
	return true, t.keepMachineConnection(sp.id, label)
}

func guardMachineSettings(prop func(string) any, runtime string) error {
	image, _ := prop("image").(string)
	if image != "" && runtime == string(machine.RuntimeHost) {
		return fmt.Errorf("%w: an environment that runs directly on the machine has no image", substrate.ErrValidation)
	}
	if image != "" && !machineImage.MatchString(image) {
		return fmt.Errorf("%w: enter the image as its registry shows it, for example debian:13", substrate.ErrValidation)
	}
	packages := anyStrings(prop("packages"))
	if len(packages) > 100 {
		return fmt.Errorf("%w: name up to 100 packages", substrate.ErrValidation)
	}
	for _, name := range packages {
		// APT removes a package that is named with a dash at the end. Only a
		// machine's own package manager can have names with a path or an @.
		if !machinePackage.MatchString(name) || strings.HasSuffix(name, "-") ||
			runtime != string(machine.RuntimeHost) && strings.ContainsAny(name, "@/") {
			return fmt.Errorf("%w: %q is not the name of a package", substrate.ErrValidation, name)
		}
	}
	return nil
}

// machineConnectionProps are the settings of the connection of an environment
// on a machine. Its owner may change the rest, such as its policy.
func machineConnectionProps(id string) map[string]any {
	return map[string]any{
		"url": machine.URL(id), "preset": "sandbox", "requireGrant": true,
		"transport": mcp.TransportStreamableHTTP, "auth": map[string]any{"type": "none"},
	}
}

// keepMachineConnection makes the environment's connection, or brings back
// what it needs of one that is there.
func (t *txn) keepMachineConnection(id, label string) error {
	ref := eref{Kind: vocabulary.KindLLMMCPServer, ID: id}
	row, err := t.loadRow(ref, false)
	if err != nil {
		return err
	}
	props := machineConnectionProps(id)
	props["label"] = label
	if row == nil || row.DeletedAt != nil {
		props["enabled"] = true
		props["toolPrefix"] = "sandbox"
		// Every tool still needs a grant, and those that run or publish
		// something need the owner's word as on any sandbox.
		props["policy"] = map[string]any{
			"mode": mcpPolicyReadwrite, "trustReadOnlyHint": false, "allowedTools": []any{"sandbox_info"},
			"maxResultBytes": 1 << 20, "timeoutSeconds": 180,
		}
		_, err = t.put(substrate.PutInput{Kind: ref.Kind, ID: id, Properties: props})
		return err
	}
	if propString(row, "preset") != "sandbox" {
		return fmt.Errorf("%w: a connection has the id %s already. Choose another for the environment", substrate.ErrConflict, id)
	}
	for name, value := range props {
		if jsonEqual(row.Props[name], value) {
			delete(props, name)
		}
	}
	if len(props) == 0 {
		return nil
	}
	_, err = t.patch(ref, substrate.PatchInput{Properties: props})
	return err
}

// guardMachineConnection keeps the connection of an environment on a machine
// what its environment made it. A connection at such an address is no other's.
func (t *txn) guardMachineConnection(sp *applySpec, prop func(string) any) error {
	raw, _ := prop("url").(string)
	if sp.existing != nil && !sp.resurrect && machine.IsURL(propString(sp.existing, "url")) && !machine.IsURL(raw) {
		env, err := t.loadRow(eref{Kind: vocabulary.KindLLMEnvironment, ID: sp.id}, false)
		if err != nil {
			return err
		}
		if env != nil && env.DeletedAt == nil {
			return fmt.Errorf("%w: this connection belongs to an environment on a machine, which decides its address", substrate.ErrForbidden)
		}
	}
	if !machine.IsURL(raw) {
		return nil
	}
	auth, _ := prop("auth").(map[string]any)
	kind, _ := auth["type"].(string)
	transport, _ := prop("transport").(string)
	if raw != machine.URL(sp.id) || prop("preset") != "sandbox" || prop("requireGrant") != true ||
		(kind != "" && kind != "none") || mcp.NormalizeTransport(transport) != mcp.TransportStreamableHTTP {
		return fmt.Errorf("%w: the connection of an environment on a machine has its own address and no credential", substrate.ErrForbidden)
	}
	return nil
}

// guardMachineCheckout binds a checkout token to the environment's own
// connection when a person saves it. The engine takes the binding back where
// the connection leads to another machine (unbindMachine) or the repository
// is another one. An owner who changes either in the environment gives the
// token again.
func (t *txn) guardMachineCheckout(sp *applySpec, prop func(string) any, server *erow) error {
	if t.movingSecret {
		return nil
	}
	token, writes := sp.props["checkoutToken"]
	from, writesFrom := sp.props["checkoutTokenFrom"]
	raw, _ := token.(string)
	if from != nil {
		var err error
		if raw, err = t.ds.openSavedSecret(t.ctx, t.tx, from); err != nil {
			return err
		}
	}
	if (token != nil || from != nil) && !validCheckoutToken(raw) {
		return fmt.Errorf("%w: supply a valid checkout token", substrate.ErrValidation)
	}
	switch {
	case prop("checkoutToken") == nil && prop("checkoutTokenFrom") == nil:
		sp.props["checkoutBinding"] = nil
	case (writes || writesFrom) && t.choosesSecrets():
		sp.props["checkoutBinding"] = propString(server, "grantBinding")
	default:
		// Nobody but this function says what a token is bound to here, and it
		// takes only a person's own word for that, also for the same token.
		delete(sp.props, "checkoutBinding")
		for _, name := range []string{"environmentProvider", "codeRepository"} {
			if sp.existing != nil && !jsonEqual(prop(name), sp.existing.Props[name]) {
				return fmt.Errorf("%w: remove or replace the checkout credential before changing this destination", substrate.ErrForbidden)
			}
		}
	}
	return nil
}

// unbindMachine keeps the secrets of a machine's environments from the machine
// or cluster that is there now, until a person saves them again. The variables'
// are bound to the machine's pin: with the first one back they are good again.
// A checkout token goes to the machine alone, whatever its cluster is.
func (t *txn) unbindMachine(before, row *erow) error {
	envs, err := t.machineEnvironments("environmentProvider", row.ID)
	if err != nil {
		return err
	}
	another := pinOfMachine(before, "") != pinOfMachine(row, "")
	for _, env := range envs {
		runtime := propString(env, "runtime")
		if !holdsSecret(env, "checkoutToken") && !hasSecretVariables(env) || !another && pinOfMachine(before, runtime) == pinOfMachine(row, runtime) {
			continue
		}
		note := map[string]any{}
		if another {
			delete(env.Props, "checkoutBinding")
			note["checkoutBinding"] = nil
		}
		if note["needs"], err = t.ds.environmentNeeds(t.ctx, t.tx, env); err != nil {
			return err
		}
		if err := t.noteMachine(env, note); err != nil {
			return err
		}
	}
	return nil
}

// ranBy is what a repository's record says that runs in its environments, with
// their variables.
func ranBy(repo *erow) [3]string {
	if repo == nil {
		return [3]string{}
	}
	return [3]string{propString(repo, "setupCommand"), propString(repo, "startCommand"), propString(repo, "checkCommand")}
}

// ranIn is what an environment on a machine says of what its commands run in.
func ranIn(env *erow) []any {
	return []any{propString(env, "runtime"), propString(env, "image"), anyStrings(env.Props["packages"]), env.Props["network"] == true}
}

// unbindProposed takes back what binds the secrets of an environment on a
// machine when a request changes what its commands run in, which was chosen by
// whoever proposed it. No command gets the checkout token, but on the machine
// itself one can reach the agent that holds it.
func (t *txn) unbindProposed(before, row *erow, accepted []string, deleted map[string]bool) ([]string, error) {
	if before == nil || t.choosesSecrets() || jsonEqual(ranIn(before), ranIn(row)) {
		return accepted, nil
	}
	provider, err := t.loadRow(eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: propRefID(row.Props["environmentProvider"])}, false)
	if err != nil || !isMachine(provider) {
		return accepted, err
	}
	bindings := []string{propVariablesBinding}
	if host := string(machine.RuntimeHost); propString(row, "runtime") == host && propString(before, "runtime") != host {
		bindings = append(bindings, "checkoutBinding")
	}
	for _, name := range bindings {
		if row.Props[name] != nil {
			delete(row.Props, name)
			deleted[name] = true
			accepted = append(accepted, name)
		}
	}
	return accepted, nil
}

const (
	needsVariables = "variables"
	needsToken     = "token"
)

// What an environment's statusDetail says for each of its needs.
const (
	saveVariablesAgain = "The secrets of its variables were not sent. They were saved for another machine or repository, before the machine was confirmed, or before a request changed what runs with them. Save its variables again."
	saveTokenAgain     = "The token for its repository was not sent. It was saved for another machine or repository, before the machine was confirmed, or before a request changed the branch, the folder or where commands run. Save the token again."
)

// environmentNeeds is what a person has to save again before commands run in
// an environment on a machine, nil for nothing.
func (ds *dataset) environmentNeeds(ctx context.Context, q dbx, env *erow) (any, error) {
	provider, err := ds.loadRowOn(ctx, q, eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: propRefID(env.Props["environmentProvider"])})
	if err != nil || !isMachine(provider) {
		return nil, err
	}
	server, err := ds.loadRowOn(ctx, q, eref{Kind: vocabulary.KindLLMMCPServer, ID: env.ID})
	if err != nil {
		return nil, err
	}
	var needs []any
	if hasSecretVariables(env) {
		if _, err := ds.variablesOn(ctx, q, env, server); lacksSecret(err) {
			needs = append(needs, needsVariables)
		} else if err != nil {
			return nil, err
		}
	}
	if holdsSecret(env, "checkoutToken") {
		bound := propString(env, "checkoutBinding") != "" && server != nil && propString(env, "checkoutBinding") == propString(server, "grantBinding")
		if from := env.Props["checkoutTokenFrom"]; bound && from != nil {
			token, err := ds.openSavedSecret(ctx, q, from)
			if err != nil && !lacksSecret(err) {
				return nil, err
			}
			bound = err == nil && validCheckoutToken(token)
		}
		if !bound {
			needs = append(needs, needsToken)
		}
	}
	if needs == nil {
		return nil, nil
	}
	return needs, nil
}

// lacksSecret tells what a person settles by saving again from a failure.
func lacksSecret(err error) bool {
	return errors.Is(err, errVariablesReview) || errors.Is(err, errVariablesUnusable) || errors.Is(err, errSavedSecret)
}

// stampNeeds keeps needs what the record's other properties make it, whoever
// writes them. What is settled leaves statusDetail in the same write.
func (t *txn) stampNeeds(row *erow, accepted []string, deleted map[string]bool) ([]string, error) {
	needs, err := t.ds.environmentNeeds(t.ctx, t.tx, row)
	if err != nil {
		return nil, err
	}
	set := func(name string, value any) {
		old, has := row.Props[name]
		if value == nil && !has || has && jsonEqual(old, value) {
			return
		}
		if value == nil {
			delete(row.Props, name)
			deleted[name] = true
		} else {
			row.Props[name] = value
			delete(deleted, name)
		}
		if !slices.Contains(accepted, name) {
			accepted = append(accepted, name)
		}
	}
	set("needs", needs)
	left, _ := needs.([]any)
	detail := propString(row, "statusDetail")
	for need, says := range map[string]string{needsVariables: saveVariablesAgain, needsToken: saveTokenAgain} {
		if !slices.Contains(left, any(need)) {
			detail = strings.TrimSpace(strings.Replace(detail, says, "", 1))
		}
	}
	if detail == "" {
		set("statusDetail", nil)
	} else {
		set("statusDetail", detail)
	}
	return accepted, nil
}

// noteMachine writes what the engine itself keeps on a record of a machine, of
// an environment there or of a grant on one.
func (t *txn) noteMachine(row *erow, props map[string]any) error {
	was := t.exempt
	t.exempt = exemptMachine
	defer func() { t.exempt = was }()
	return t.asActor(substrate.ActorSystem, func() error {
		_, err := t.patch(row.ref(), substrate.PatchInput{Properties: props})
		return err
	})
}

// checkoutNames are what an environment on a machine takes from its
// repository's record. A draft stands on them.
var checkoutNames = []string{"repository", "base", "directory"}

func anotherCheckout(a, b map[string]any) bool {
	return slices.ContainsFunc(checkoutNames, func(name string) bool { return !jsonEqual(a[name], b[name]) })
}

// openDrafts are the drafts that the machines of envs still have, as far as
// the records say: each llm/task record with the id of its environment.
func (t *txn) openDrafts(envs []*erow) (map[string]string, error) {
	if len(envs) == 0 {
		return nil, nil
	}
	paths := make([]string, 0, len(envs))
	for _, env := range envs {
		paths = append(paths, vocabulary.RecordPath(env.Kind, env.ID))
	}
	b := &builder{}
	rows, err := t.tx.QueryContext(t.ctx, `
		SELECT d.id, `+referencePathSQL("w.props", "environment")+`, d.props->>'expiresAt'
		FROM records w JOIN records d ON `+referencePathSQL("d.props", "workspace")+` = w.kind || '/' || w.id
		WHERE w.kind = `+b.arg(vocabulary.KindLLMWorkspace)+` AND w.deleted_at IS NULL
			AND `+referencePathSQL("w.props", "environment")+` = ANY(`+b.textArray(paths)+`)
			AND d.kind = `+b.arg(vocabulary.KindLLMTask)+` AND d.deleted_at IS NULL
			AND d.props->>'operation' = 'workspace_open'
			AND NOT d.props->>'phase' = ANY(`+b.textArray([]string{draftClosed, draftMerged})+`)`, b.args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	open := map[string]string{}
	for rows.Next() {
		var draft, env string
		var expires sql.NullString
		if err := rows.Scan(&draft, &env, &expires); err != nil {
			return nil, err
		}
		// A draft that nobody knows the end of must not hold its owner up.
		if end, ok := parseWatchTime(expires.String); ok && t.now.Before(end) {
			open[draft] = strings.TrimPrefix(env, vocabulary.KindLLMEnvironment+"/")
		}
	}
	return open, rows.Err()
}

// guardOpenDrafts keeps the checkout of envs while drafts stand on it. Their
// machine would refuse another one and leave the environment without work. One
// that the machine still has, as the connection's tools say, is what the drafts
// began with, and putting it back is the way on after such a refusal.
func (t *txn) guardOpenDrafts(envs []*erow, checkout map[string]any) error {
	var moves []*erow
	for _, env := range envs {
		server, err := t.loadRow(eref{Kind: vocabulary.KindLLMMCPServer, ID: env.ID}, false)
		if err != nil {
			return err
		}
		if server != nil {
			if had, _ := checkoutDescriptor(server); had != nil && !anotherCheckout(had, checkout) {
				continue
			}
		}
		moves = append(moves, env)
	}
	envs = moves
	open, err := t.openDrafts(envs)
	if err != nil || len(open) == 0 {
		return err
	}
	held := map[string]bool{}
	for _, env := range open {
		held[env] = true
	}
	var names []string
	for _, env := range envs {
		if held[env.ID] {
			names = append(names, environmentName(env))
		}
	}
	return fmt.Errorf("%w: drafts are open in %s, and they need the repository, branch and directory that they began with. Publish what you need of them and close them before you make this change. If the machine is gone for good, remove the environment instead: that ends its drafts",
		substrate.ErrGuard, strings.Join(names, ", "))
}

// endDrafts records that the drafts of an environment ended with its folder.
func (t *txn) endDrafts(env *erow) error {
	open, err := t.openDrafts([]*erow{env})
	if err != nil {
		return err
	}
	was := t.exempt
	t.exempt = exemptConversation
	defer func() { t.exempt = was }()
	return t.asActor(substrate.ActorSystem, func() error {
		for _, draft := range slices.Sorted(maps.Keys(open)) {
			if _, err := t.patch(eref{Kind: vocabulary.KindLLMTask, ID: draft}, substrate.PatchInput{Properties: map[string]any{"phase": draftClosed}}); err != nil {
				return err
			}
		}
		return nil
	})
}

// guardMachineDelete keeps a machine for as long as something runs there, and
// a connection for as long as its environment on a machine needs it.
func (t *txn) guardMachineDelete(kind string, row *erow) error {
	if kind == vocabulary.KindLLMMCPServer && machine.IsURL(propString(row, "url")) {
		env, err := t.loadRow(eref{Kind: vocabulary.KindLLMEnvironment, ID: row.ID}, false)
		if err != nil || env == nil || env.DeletedAt != nil {
			return err
		}
		return fmt.Errorf("%w: this connection belongs to the environment %s on a machine. Remove or pause the environment instead", substrate.ErrForbidden, environmentName(env))
	}
	if kind != vocabulary.KindLLMEnvironmentProvider || !isMachine(row) {
		return nil
	}
	names, err := t.environmentsOf("environmentProvider", row.ID)
	if err != nil || len(names) == 0 {
		return err
	}
	return fmt.Errorf("%w: remove the environments on this machine first: %s", substrate.ErrConflict, strings.Join(names, ", "))
}

// settleMachineRecords carries a stored change to what follows from it: a
// repository's checkout to its environments, a removed environment to its
// connection, and all of them to the machine.
func (t *txn) settleMachineRecords(kind string, before, row *erow) error {
	switch kind {
	case vocabulary.KindLLMEnvironmentProvider, vocabulary.KindLLMCodeRepository, vocabulary.KindLLMEnvironment:
	case kindSecret:
		if isOwnersSecret(row.ID) {
			t.afterCommit = append(t.afterCommit, t.ds.machines.changed)
		}
		return nil
	default:
		return nil
	}
	if t.exempts(kind) {
		return nil
	}
	if last := cmp.Or(before, row); kind == vocabulary.KindLLMEnvironmentProvider && !isMachine(row) {
		// Before the pass, which would end the link at once.
		t.afterCommit = append(t.afterCommit, func() { t.ds.machines.leave(row.ID, anyStrings(last.Props["removing"])) })
	}
	t.afterCommit = append(t.afterCommit, t.ds.machines.changed)
	if kind == vocabulary.KindLLMEnvironment {
		if err := t.leaveMachine(before, row); err != nil {
			return err
		}
		if row.DeletedAt == nil {
			// The machine asks for a new check for the same reasons.
			if before != nil && (!jsonEqual(ranIn(before)[:3], ranIn(row)[:3]) || !jsonEqual(before.Props["codeRepository"], row.Props["codeRepository"])) {
				if err := t.uncheckDrafts(row); err != nil {
					return err
				}
			}
			return t.askOnMachine(before, row)
		}
		server, err := t.loadRow(eref{Kind: vocabulary.KindLLMMCPServer, ID: row.ID}, false)
		if err != nil || server == nil || server.DeletedAt != nil || !machine.IsURL(propString(server, "url")) {
			return err
		}
		if _, err = t.softDelete(server.ref()); err != nil {
			return err
		}
		return t.endGrants(row.ID)
	}
	if kind == vocabulary.KindLLMEnvironmentProvider {
		return t.settleMachine(before, row)
	}
	if row.DeletedAt != nil {
		return nil
	}
	envs, err := t.machineEnvironments("codeRepository", row.ID)
	if err != nil {
		return err
	}
	// Another branch or folder and other commands keep the secrets only where a
	// person's own hand chose them: in an accepted request it is the proposer's
	// code that gets them. No command gets the checkout token.
	keeps := t.choosesSecrets()
	proposed := !keeps && ranBy(before) != ranBy(row)
	var changed, unbound, recheck []*erow
	for _, env := range envs {
		provider, err := t.loadRow(eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: propRefID(env.Props["environmentProvider"])}, false)
		if err != nil {
			return err
		}
		if isMachine(provider) && ranBy(before) != ranBy(row) {
			recheck = append(recheck, env)
		}
		switch {
		case !isMachine(provider):
		case anotherCheckout(env.Props, row.Props):
			changed = append(changed, env)
		case proposed && env.Props[propVariablesBinding] != nil:
			unbound = append(unbound, env)
		}
	}
	if err := t.guardOpenDrafts(changed, row.Props); err != nil {
		return err
	}
	if err := t.uncheckDrafts(recheck...); err != nil {
		return err
	}
	for _, env := range changed {
		change := map[string]any{}
		for _, name := range checkoutNames {
			if !jsonEqual(env.Props[name], row.Props[name]) {
				change[name] = row.Props[name]
			}
		}
		if _, another := change["repository"]; another || !keeps {
			change["checkoutBinding"], change[propVariablesBinding] = nil, nil
		}
		if err := t.noteMachine(env, change); err != nil {
			return fmt.Errorf("environment %s: %w", env.ID, err)
		}
	}
	for _, env := range unbound {
		if err := t.noteMachine(env, map[string]any{propVariablesBinding: nil}); err != nil {
			return fmt.Errorf("environment %s: %w", env.ID, err)
		}
	}
	return nil
}

// endGrants removes what the owner let agents do in an environment that is
// removed. None of them would hold for another one with the same id.
func (t *txn) endGrants(env string) error {
	grants, err := t.ds.liveRowsOn(t.ctx, t.tx, vocabulary.KindLLMGrant)
	if err != nil {
		return err
	}
	for _, grant := range grants {
		if propRefID(grant.Props["provider"]) != env {
			continue
		}
		if _, err := t.softDelete(grant.ref()); err != nil {
			return fmt.Errorf("grant %s: %w", grant.ID, err)
		}
	}
	return nil
}

// askOnMachine takes back what may run without a question in an environment
// whose commands now run on the machine itself. The owner allowed it for a
// container. A person's own hand can keep it, as they choose both. The grant's
// binding stays as it is, so that this renews none.
func (t *txn) askOnMachine(before, row *erow) error {
	host := func(env *erow) bool {
		return env != nil && env.DeletedAt == nil && propString(env, "runtime") == string(machine.RuntimeHost)
	}
	if !host(row) || host(before) || t.choosesSecrets() {
		return nil
	}
	grants, err := t.ds.liveRowsOn(t.ctx, t.tx, vocabulary.KindLLMGrant)
	if err != nil {
		return err
	}
	for _, grant := range grants {
		if propRefID(grant.Props["provider"]) != row.ID {
			continue
		}
		had := anyStrings(grant.Props["automatic"])
		left := slices.DeleteFunc(slices.Clone(had), func(name string) bool {
			return name == "workspace_open" || name == "workspace_check" || name == "workspace_exec"
		})
		if len(left) == len(had) {
			continue
		}
		if err := t.noteMachine(grant, map[string]any{"automatic": listOrNil(left)}); err != nil {
			return fmt.Errorf("grant %s: %w", grant.ID, err)
		}
	}
	return nil
}

// leaveMachine keeps on a machine's record which environments were taken off
// it and wait to be removed there, and ends their drafts. Nothing else is
// removed from a machine: what no record names can be another server's.
func (t *txn) leaveMachine(before, row *erow) error {
	provider := func(env *erow) string {
		if env == nil || env.DeletedAt != nil {
			return ""
		}
		return propRefID(env.Props["environmentProvider"])
	}
	now, was := provider(row), provider(before)
	if row.DeletedAt != nil {
		was = propRefID(row.Props["environmentProvider"])
	}
	note := func(id string, waits bool) error {
		if id == "" {
			return nil
		}
		on, err := t.loadRow(eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: id}, false)
		if err != nil || !isMachine(on) {
			return err
		}
		if waits {
			if err := t.endDrafts(row); err != nil {
				return err
			}
			// A machine that never answered was never asked for anything.
			waits = propString(on, "lastSeen") != "" || propString(cmp.Or(before, row), "status") != ""
		}
		waiting := anyStrings(on.Props["removing"])
		if slices.Contains(waiting, row.ID) == waits {
			return nil
		}
		if waits {
			waiting = append(waiting, row.ID)
		} else {
			waiting = slices.DeleteFunc(waiting, func(id string) bool { return id == row.ID })
		}
		return t.noteMachine(on, map[string]any{"removing": listOrNil(waiting)})
	}
	if was != now {
		if err := note(was, true); err != nil {
			return err
		}
	}
	return note(now, false)
}

func listOrNil(names []string) any {
	if len(names) == 0 {
		return nil
	}
	return anyList(names)
}

// settleMachine carries a change of a machine to its environments.
func (t *txn) settleMachine(before, row *erow) error {
	if row.DeletedAt != nil || !isMachine(row) {
		return nil
	}
	if before != nil {
		if err := t.unbindMachine(before, row); err != nil {
			return err
		}
	}
	if row.Props["enabled"] == true {
		return nil
	}
	// Nothing looks after them until the machine is on again.
	envs, err := t.machineEnvironments("environmentProvider", row.ID)
	if err != nil {
		return err
	}
	for _, env := range envs {
		if status := propString(env, "status"); status == "" || status == environmentUnreachable {
			continue
		}
		if err := t.noteMachine(env, map[string]any{"status": environmentUnreachable, "statusDetail": nil, "statusAt": t.now.Format(time.RFC3339Nano)}); err != nil {
			return err
		}
	}
	return nil
}

// ownersText shortens an agent's words to what a record keeps.
func ownersText(s string, limit int) string {
	s = strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "")
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	runes := []rune(s)
	return "…" + string(runes[len(runes)-limit+1:])
}

var errMachineAway = errors.New("the machine is not connected")

// machineEnvironmentDigest names an environment on a machine by its settings.
// Its version also counts the engine's notes of how it stands, which change
// nothing that an owner approved.
func machineEnvironmentDigest(env *erow) string {
	settings := maps.Clone(env.Props)
	for _, name := range []string{"status", "statusDetail", "statusAt", "needs", "commit"} {
		delete(settings, name)
	}
	raw, _ := json.Marshal(settings)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}
