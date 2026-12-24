package engine

// THE VARIABLES OF AN ENVIRONMENT (decision record 0361). A person gives an
// environment variables, each with a plain value or one of the owner's
// secrets. They travel to the worker in a header of the calls that run
// commands, and the commands alone see them. The model learns their names.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	propEnvironmentVariables = "variables"
	propVariablesBinding     = "variablesBinding"
)

var (
	errVariablesConversation = errors.New("open this sandbox in the conversation first: its commands have environment variables")
	errVariablesReview       = errors.New("this did not run, because the secrets of the environment's variables were saved for another machine, worker or repository, before the machine was confirmed, or before a request changed what runs with them. Ask the owner to open the environment and save its variables again. Reading and editing the draft still work")
	errTokenReview           = errors.New("the SSH key or token for the repository of this environment cannot be used, or was saved for another machine or repository, before the machine was confirmed, or before a request changed the branch, the folder or where commands run. Ask the owner to open the environment and save it again")
	errVariablesUnusable     = errors.New("the environment's variables cannot be used")
	errVariablesDestination  = errors.New("review the sandbox's connection before its environment variables are sent there")
	errVariablesWorker       = errors.New("this sandbox has environment variables, and its worker does not take them yet. Tell the owner to update the worker and then to refresh its connection")
)

// guardEnvironmentVariables holds a write of the variables to a person's own
// hand: whoever chooses a secret here decides which commands can read it.
func (t *txn) guardEnvironmentVariables(written any) error {
	if !t.personalAgentDecision() {
		return fmt.Errorf("%w: only a person sets an environment's variables", substrate.ErrForbidden)
	}
	var variables []machine.Variable
	for _, row := range objectRows(written) {
		name, _ := row["name"].(string)
		value, plain := row["value"].(string)
		from := row["from"]
		if plain == (from != nil) {
			return fmt.Errorf("%w: variable %q needs either a value or a secret", substrate.ErrValidation, name)
		}
		if ref, _, ok := splitReferenceValue(from); from != nil && (!ok || ref.Kind != kindSecret || !isOwnersSecret(ref.ID)) {
			return fmt.Errorf("%w: variable %q takes one of the owner's own secrets", substrate.ErrValidation, name)
		}
		if from != nil {
			var err error
			if value, err = t.ds.openSavedSecret(t.ctx, t.tx, from); err != nil {
				return fmt.Errorf("%w: variable %q: %w", substrate.ErrValidation, name, err)
			}
		}
		variables = append(variables, machine.Variable{Name: name, Value: value, Secret: from != nil})
	}
	if err := machine.CheckVariables(variables); err != nil {
		return fmt.Errorf("%w: %w", substrate.ErrValidation, err)
	}
	return nil
}

// guardVariablesDestination refuses to change where an environment's secrets
// go, unless the write saves its variables too.
func guardVariablesDestination(sp *applySpec, prop func(string) any) error {
	if _, saved := sp.props[propEnvironmentVariables]; saved || sp.existing == nil || !hasSecretVariables(sp.existing) {
		return nil
	}
	for _, k := range checkoutDestination {
		if !jsonEqual(prop(k), sp.existing.Props[k]) {
			return fmt.Errorf("%w: save the environment's variables together with a change of its %s, because their secrets go there", substrate.ErrForbidden, k)
		}
	}
	return nil
}

// stampVariablesBinding keeps which connection a person saved the variables
// for. It has the value of the connection's grantBinding.
func (t *txn) stampVariablesBinding(sp *applySpec, row *erow, accepted []string, deleted map[string]bool) ([]string, error) {
	// The same variables said again in a request are no person's choice.
	if _, saved := sp.props[propEnvironmentVariables]; !saved || !t.choosesSecrets() {
		return accepted, nil
	}
	binding := ""
	if hasSecretVariables(row) {
		server, err := t.loadRow(eref{Kind: vocabulary.KindLLMMCPServer, ID: row.ID}, false)
		if err != nil {
			return nil, err
		}
		onMachine, err := t.ds.machinePinOn(t.ctx, t.tx, row)
		if err != nil {
			return nil, err
		}
		binding = variablesDestination(server, onMachine)
	}
	if binding == propString(row, propVariablesBinding) {
		return accepted, nil
	}
	if binding == "" {
		delete(row.Props, propVariablesBinding)
		deleted[propVariablesBinding] = true
	} else {
		row.Props[propVariablesBinding] = binding
	}
	return append(accepted, propVariablesBinding), nil
}

// variablesDestination identifies where the secrets of a connection's
// environment go. The connection of a machine keeps one address whatever the
// machine behind it is, so there it is the machine's own pin.
func variablesDestination(server *erow, onMachine string) string {
	if server == nil || server.DeletedAt != nil {
		return ""
	}
	if machine.IsURL(propString(server, "url")) {
		return onMachine
	}
	return propString(server, "grantBinding")
}

// plainVariables are the variables that hold no secret.
func plainVariables(env *erow) []machine.Variable {
	var plain []machine.Variable
	for _, row := range objectRows(env.Props[propEnvironmentVariables]) {
		if row["from"] == nil {
			var v machine.Variable
			v.Name, _ = row["name"].(string)
			v.Value, _ = row["value"].(string)
			plain = append(plain, v)
		}
	}
	return plain
}

func hasSecretVariables(env *erow) bool {
	return slices.ContainsFunc(objectRows(env.Props[propEnvironmentVariables]), func(row map[string]any) bool { return row["from"] != nil })
}

// variableNames lists the variables of an environment.
func variableNames(env *erow) []string {
	var names []string
	for _, row := range objectRows(env.Props[propEnvironmentVariables]) {
		if name, _ := row["name"].(string); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// variablesByKind lists the names of the variables with a plain value and of
// those with a secret one.
func variablesByKind(env *erow) (plain, secret []string) {
	if env == nil {
		return nil, nil
	}
	for _, row := range objectRows(env.Props[propEnvironmentVariables]) {
		name, _ := row["name"].(string)
		if row["from"] != nil {
			secret = append(secret, name)
		} else {
			plain = append(plain, name)
		}
	}
	return plain, secret
}

// variablesBlock tells a model which variables its commands have.
func variablesBlock(env *erow) string {
	names := variableNames(env)
	if len(names) == 0 {
		return ""
	}
	return "\n<environment_variables names=" + strconv.Quote(strings.Join(names, " ")) + ">" +
		"The commands of this sandbox have these variables. Use them by name. A secret value is never shown to you: its name in square brackets stands in its place. Never write one into a file of the draft.</environment_variables>"
}

// environmentVariables reads the variables of an environment and opens the
// secrets that they name, for a call or a preparation that is about to run.
func (ds *dataset) environmentVariables(ctx context.Context, env *erow) ([]machine.Variable, error) {
	server, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: env.ID})
	if err != nil {
		return nil, err
	}
	return ds.variablesFor(ctx, env, server)
}

// variablesFor is environmentVariables for a connection that is already read.
// No secret is opened for another one than the variables were saved for.
func (ds *dataset) variablesFor(ctx context.Context, env, server *erow) ([]machine.Variable, error) {
	return ds.variablesOn(ctx, ds.db, env, server)
}

// variablesOn is variablesFor read through q, the pool or the caller's
// transaction.
func (ds *dataset) variablesOn(ctx context.Context, q dbx, env, server *erow) ([]machine.Variable, error) {
	if hasSecretVariables(env) {
		onMachine, err := ds.machinePinOn(ctx, q, env)
		if err != nil {
			return nil, err
		}
		if binding := variablesDestination(server, onMachine); binding == "" || binding != propString(env, propVariablesBinding) {
			return nil, errVariablesReview
		}
	}
	var variables []machine.Variable
	for _, row := range objectRows(env.Props[propEnvironmentVariables]) {
		var v machine.Variable
		v.Name, _ = row["name"].(string)
		v.Value, _ = row["value"].(string)
		if from := row["from"]; from != nil {
			value, err := ds.openSavedSecret(ctx, q, from)
			if err != nil {
				return nil, fmt.Errorf("the environment variable %s has no value: %w", v.Name, err)
			}
			v.Value, v.Secret = value, true
		}
		variables = append(variables, v)
	}
	if err := machine.CheckVariables(variables); err != nil {
		return nil, fmt.Errorf("%w: %w", errVariablesUnusable, err)
	}
	return variables, nil
}

// takesPrivately tells whether what is sent to a connection reaches the
// reviewed worker alone: over HTTPS with the worker's own token, or over the
// authenticated link of a machine.
func takesPrivately(server *erow) bool {
	url := propString(server, "url")
	return propString(server, "grantBinding") != "" && mcp.NormalizeTransport(propString(server, "transport")) == mcp.TransportStreamableHTTP &&
		(machine.IsURL(url) || strings.HasPrefix(url, "https://") && mcpAuthType(server) == "bearer")
}

// configureVariables adds the environment's variables to a call whose tool
// takes them. A command that would run without them fails instead: its result
// would mislead.
func (l *agentLoop) configureVariables(ctx context.Context, server *erow, tool *resolvedMCPTool, cfg *mcp.ClientConfig) error {
	runs := tool.remoteName == "workspace_exec" || tool.remoteName == "workspace_check"
	if !runs && !tool.takesVariables {
		return nil
	}
	env, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: server.ID})
	if err != nil || env == nil || env.DeletedAt != nil || env.Props["enabled"] != true {
		return errVariablesDestination
	}
	if len(variableNames(env)) == 0 {
		return nil
	}
	if !tool.takesVariables {
		return errVariablesWorker
	}
	if l.in.environment != env.ID {
		return errVariablesConversation
	}
	work := ""
	if machine.IsURL(propString(server, "url")) {
		if env, work, err = l.ds.machineWork(ctx, env); err != nil {
			return errVariablesDestination
		}
	}
	// On a machine the owner has one thing to do, which a check of the
	// destination does not name.
	if slices.Contains(anyStrings(env.Props["needs"]), needsVariables) {
		if _, err := l.ds.variablesFor(ctx, env, server); errors.Is(err, errVariablesReview) {
			return err
		} else if err != nil {
			return fmt.Errorf("this did not run: %w. Ask the owner to open the environment and save its variables again", err)
		}
	}
	if err := reviewToken(env); err != nil {
		return err
	}
	onMachine, err := l.ds.machinePin(ctx, env)
	if err != nil {
		return errVariablesDestination
	}
	if _, err = l.ds.liveSandboxCatalog(ctx, env); err != nil || !matchesWorker(env, server) || !takesPrivately(server) ||
		l.in.environmentBinding != sandboxDestination(env, server, onMachine) {
		return errVariablesDestination
	}
	variables, err := l.ds.variablesFor(ctx, env, server)
	if err != nil {
		return err
	}
	header, err := machine.EncodeVariables(variables)
	if err != nil {
		return err
	}
	if cfg.ToolHeaders == nil {
		cfg.ToolHeaders = map[string]map[string]string{}
	}
	if cfg.ToolHeaders[tool.remoteName] == nil {
		cfg.ToolHeaders[tool.remoteName] = map[string]string{}
	}
	cfg.ToolHeaders[tool.remoteName][machine.VariablesHeader] = header
	if work != "" && slices.ContainsFunc(variables, func(v machine.Variable) bool { return v.Secret }) {
		cfg.ToolHeaders[tool.remoteName][machine.WorkHeader] = work
	}
	cfg.Secrets = append(cfg.Secrets, header)
	for _, v := range variables {
		cfg.Secrets = append(cfg.Secrets, v.SecretTexts()...)
	}
	return nil
}

// reviewToken refuses what would use a checkout token that a person has to
// save again.
func reviewToken(env *erow) error {
	if slices.Contains(anyStrings(env.Props["needs"]), needsToken) {
		return errTokenReview
	}
	return nil
}

// keepVariablesIn refuses a publication that shows a secret value, before a
// card would. The worker holds the same line for the files themselves.
func (l *agentLoop) keepVariablesIn(ctx context.Context, environment string, args map[string]any, review string) error {
	env, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: environment})
	if err != nil {
		return errors.New("the sandbox's environment cannot be read")
	}
	if env == nil || env.DeletedAt != nil || len(variableNames(env)) == 0 {
		return nil
	}
	variables, err := l.ds.environmentVariables(ctx, env)
	if err != nil {
		return err
	}
	var words []string
	for _, arg := range args {
		if text, ok := arg.(string); ok {
			words = append(words, text)
		}
	}
	files := reviewedFiles(review)
	// A path that the repository already has shows nothing new.
	for _, v := range variables {
		for _, text := range v.SecretTexts() {
			if slices.ContainsFunc(words, func(w string) bool { return strings.Contains(w, text) }) {
				return fmt.Errorf("the title or the body holds the secret value of %s. Take it out: a pull request would show it", v.Name)
			}
			for i, f := range files {
				if !f.existed && strings.Contains(f.path, text) {
					return fmt.Errorf("the name of file %d of the draft holds the secret value of %s. Rename it: a pull request would show it", i+1, v.Name)
				}
			}
		}
	}
	for i, f := range files {
		before, after := f.before.String(), f.after.String()
		for _, v := range variables {
			for _, text := range v.SecretTexts() {
				if strings.Contains(after, text) && !strings.Contains(before, text) {
					name := f.path
					if strings.Contains(name, text) {
						name = fmt.Sprintf("file %d of the draft", i+1)
					}
					return fmt.Errorf("%s holds the secret value of %s. Take it out: a pull request would show it", name, v.Name)
				}
			}
		}
	}
	return nil
}

type reviewedFile struct {
	path          string
	existed       bool
	before, after strings.Builder
}

// reviewedFiles reads the files of a review (agentgithub.Delta.Review), which
// quotes every path and line.
func reviewedFiles(review string) []*reviewedFile {
	var files []*reviewedFile
	for line := range strings.Lines(review) {
		line = strings.TrimSuffix(line, "\n")
		if name, ok := strings.CutPrefix(line, "File "); ok {
			if quoted, err := strconv.QuotedPrefix(name); err == nil {
				path, _ := strconv.Unquote(quoted)
				files = append(files, &reviewedFile{path: path, existed: !strings.HasPrefix(name[len(quoted):], " (absent ")})
			}
			continue
		}
		if len(line) < 2 || len(files) == 0 || !strings.ContainsRune("+- ", rune(line[0])) {
			continue
		}
		text, err := strconv.Unquote(line[2:])
		if err != nil {
			continue
		}
		f := files[len(files)-1]
		if line[0] != '-' {
			f.after.WriteString(text + "\n")
		}
		if line[0] != '+' {
			f.before.WriteString(text + "\n")
		}
	}
	return files
}
