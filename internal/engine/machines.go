package engine

import (
	"crypto/sha256"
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
	for _, name := range []string{"connect", "ssh", "enabled"} {
		if !jsonEqual(prop(name), was.Props[name]) {
			return fmt.Errorf("%w: only a person says which machine this is and turns it on, not a request or a program", substrate.ErrForbidden)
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
		clear("status", "statusDetail", "offeredHostKey")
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
		name := propString(row, "label")
		if name == "" {
			name = row.ID
		}
		names = append(names, fmt.Sprintf("%q", name))
	}
	return names, err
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
	if repo == nil || repo.DeletedAt != nil {
		return true, fmt.Errorf("%w: choose the code repository that this environment prepares", substrate.ErrValidation)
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
	for _, name := range []string{"repository", "base", "directory"} {
		sp.props[name] = repo.Props[name]
	}
	label, _ := prop("label").(string)
	return true, t.keepMachineConnection(sp.id, label)
}

func guardMachineSettings(prop func(string) any, runtime string) error {
	image, _ := prop("image").(string)
	if image != "" && runtime != string(machine.RuntimeDocker) {
		return fmt.Errorf("%w: only environments in Docker have an image", substrate.ErrValidation)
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
// the connection leads to another machine (unbindCheckouts) or the repository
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
	case writes || writesFrom:
		sp.props["checkoutBinding"] = propString(server, "grantBinding")
	default:
		// Nobody but this function says what a token is bound to here.
		delete(sp.props, "checkoutBinding")
		for _, name := range []string{"environmentProvider", "codeRepository"} {
			if sp.existing != nil && !jsonEqual(prop(name), sp.existing.Props[name]) {
				return fmt.Errorf("%w: remove or replace the checkout credential before changing this destination", substrate.ErrForbidden)
			}
		}
	}
	return nil
}

// unbindCheckouts keeps the checkout tokens on a machine from the one that is
// there now, until a person saves them again. Their variables' secrets are
// bound to the machine's pin and need no such word.
func (t *txn) unbindCheckouts(provider string) error {
	envs, err := t.machineEnvironments("environmentProvider", provider)
	if err != nil {
		return err
	}
	for _, env := range envs {
		if propString(env, "checkoutBinding") == "" {
			continue
		}
		if err := t.noteMachine(env, map[string]any{"checkoutBinding": nil}); err != nil {
			return err
		}
	}
	return nil
}

// noteMachine writes what the engine itself keeps on a record of a machine or
// of an environment there.
func (t *txn) noteMachine(row *erow, props map[string]any) error {
	was := t.exempt
	t.exempt = exemptMachine
	defer func() { t.exempt = was }()
	return t.asActor(substrate.ActorSystem, func() error {
		_, err := t.patch(row.ref(), substrate.PatchInput{Properties: props})
		return err
	})
}

// guardMachineDelete keeps a machine for as long as something runs there.
func (t *txn) guardMachineDelete(kind string, row *erow) error {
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
	default:
		return nil
	}
	if t.exempts(kind) {
		return nil
	}
	t.afterCommit = append(t.afterCommit, t.ds.machines.changed)
	if kind == vocabulary.KindLLMEnvironment {
		if row.DeletedAt == nil {
			return nil
		}
		server, err := t.loadRow(eref{Kind: vocabulary.KindLLMMCPServer, ID: row.ID}, false)
		if err != nil || server == nil || server.DeletedAt != nil || !machine.IsURL(propString(server, "url")) {
			return err
		}
		_, err = t.softDelete(server.ref())
		return err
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
	for _, env := range envs {
		provider, err := t.loadRow(eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: propRefID(env.Props["environmentProvider"])}, false)
		if err != nil {
			return err
		}
		if !isMachine(provider) {
			continue
		}
		change := map[string]any{}
		for _, name := range []string{"repository", "base", "directory"} {
			if !jsonEqual(env.Props[name], row.Props[name]) {
				change[name] = row.Props[name]
			}
		}
		if len(change) == 0 {
			continue
		}
		// What another checkout holds runs with these secrets. A person saves
		// them for it again, and the repository's record can change meanwhile.
		change["checkoutBinding"], change[propVariablesBinding] = nil, nil
		if err := t.noteMachine(env, change); err != nil {
			return fmt.Errorf("environment %s: %w", env.ID, err)
		}
	}
	return nil
}

// settleMachine carries a change of a machine to its environments.
func (t *txn) settleMachine(before, row *erow) error {
	if row.DeletedAt != nil || !isMachine(row) {
		return nil
	}
	if before != nil && pinOfMachine(before) != pinOfMachine(row) {
		if err := t.unbindCheckouts(row.ID); err != nil {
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
	for _, name := range []string{"status", "statusDetail", "statusAt", "commit"} {
		delete(settings, name)
	}
	raw, _ := json.Marshal(settings)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}
