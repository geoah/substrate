package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func providerConnections(raw any) []string {
	values, _ := raw.([]any)
	ids := make([]string, 0, len(values))
	for _, v := range values {
		ids = append(ids, propRefID(v))
	}
	return ids
}

func guardCatalogLabel(prop func(string) any) error {
	label, _ := prop("label").(string)
	if strings.TrimSpace(label) == "" || utf8.RuneCountInString(label) > 160 {
		return fmt.Errorf("%w: choose a name of up to 160 characters", substrate.ErrValidation)
	}
	return nil
}

func guardCodeRepository(prop func(string) any) error {
	if err := guardCatalogLabel(prop); err != nil {
		return err
	}
	repo, _ := prop("repository").(string)
	base, _ := prop("base").(string)
	dir, _ := prop("directory").(string)
	if err := agentgithub.ValidateProject(repo, base); err != nil {
		return fmt.Errorf("%w: %w", substrate.ErrValidation, err)
	}
	if !agentgithub.ValidEditableScope(dir) {
		return fmt.Errorf("%w: choose a valid editable directory or a dot", substrate.ErrValidation)
	}
	for _, k := range []string{"instructions", "setup", "check"} {
		text, _ := prop(k).(string)
		if utf8.RuneCountInString(text) > 2048 {
			return fmt.Errorf("%w: %s exceeds 2048 characters", substrate.ErrValidation, k)
		}
	}
	for _, k := range []string{"setupCommand", "startCommand", "checkCommand"} {
		text, _ := prop(k).(string)
		if len(text) > maxMachineCommand || strings.ContainsRune(text, 0) {
			return fmt.Errorf("%w: %s exceeds %d bytes", substrate.ErrValidation, k, maxMachineCommand)
		}
	}
	return nil
}

func (t *txn) guardEnvironmentProvider(sp *applySpec, prop func(string) any) error {
	if err := guardCatalogLabel(prop); err != nil {
		return err
	}
	if is, err := t.guardMachine(sp, prop); err != nil || is {
		return err
	}
	ids := providerConnections(prop("connections"))
	if len(ids) == 0 || len(ids) > 100 {
		return fmt.Errorf("%w: choose one to 100 sandbox connections", substrate.ErrValidation)
	}
	for i, id := range ids {
		if id == "" || slices.Contains(ids[:i], id) {
			return fmt.Errorf("%w: choose distinct sandbox connections", substrate.ErrValidation)
		}
		row, err := t.loadRow(eref{Kind: vocabulary.KindLLMMCPServer, ID: id}, false)
		if err != nil {
			return err
		}
		if row == nil || row.DeletedAt != nil || propString(row, "preset") != "sandbox" || machine.IsURL(propString(row, "url")) {
			return fmt.Errorf("%w: providers can only use sandbox connections", substrate.ErrValidation)
		}
		// Enrolling an existing endpoint must close the unmanaged path even
		// before its first environment and tool grants have been created.
		if row.Props["requireGrant"] != true {
			if _, err = t.patch(row.ref(), substrate.PatchInput{Properties: map[string]any{"requireGrant": true}}); err != nil {
				return err
			}
		}
	}
	return nil
}

// The existing environment fields are the reviewed checkout and runtime
// snapshot consumed by clients and approvals. Changing a reusable profile
// cannot silently redirect any of its environments to a different target.
func checkSandboxCatalog(prop func(string) any, load func(eref) (*erow, error), active bool) (*erow, error) {
	pid := propRefID(prop("environmentProvider"))
	rid := propRefID(prop("codeRepository"))
	if pid == "" {
		if rid != "" {
			return nil, fmt.Errorf("%w: choose an environment provider for this checkout", substrate.ErrValidation)
		}
		return nil, nil
	}
	provider, err := load(eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: pid})
	if err != nil {
		return nil, err
	}
	if provider == nil || provider.DeletedAt != nil ||
		!isMachine(provider) && (!slices.Contains(providerConnections(provider.Props["connections"]), propRefID(prop("provider"))) || provider.Props["runtime"] != prop("runtime")) {
		return nil, fmt.Errorf("%w: review the provider, runtime and worker connection", substrate.ErrValidation)
	}
	if active && provider.Props["enabled"] != true {
		return nil, fmt.Errorf("%w: the environment provider is paused", substrate.ErrForbidden)
	}
	if rid == "" {
		for _, key := range []string{"repository", "base", "directory", "githubAccount"} {
			if v, _ := prop(key).(string); v != "" {
				return nil, fmt.Errorf("%w: select a code repository for these settings", substrate.ErrValidation)
			}
		}
		return nil, nil
	}
	repo, err := load(eref{Kind: vocabulary.KindLLMCodeRepository, ID: rid})
	if err != nil {
		return nil, err
	}
	if repo == nil || repo.DeletedAt != nil || repo.Props["repository"] != prop("repository") || repo.Props["base"] != prop("base") || repo.Props["directory"] != prop("directory") {
		return nil, fmt.Errorf("%w: review the current code repository, branch and directory", substrate.ErrValidation)
	}
	return repo, nil
}

func (t *txn) checkEnvironmentProfiles(prop func(string) any, onMachine bool) (*erow, error) {
	return checkSandboxCatalog(prop, func(ref eref) (*erow, error) {
		row, err := t.loadRow(ref, false)
		if err == nil && onMachine && ref.Kind == vocabulary.KindLLMCodeRepository && (row == nil || row.DeletedAt != nil) {
			// fillMachineEnvironment has let the environment keep the checkout of
			// a record that is gone.
			row = &erow{Kind: ref.Kind, ID: ref.ID, Props: map[string]any{}}
			for _, name := range checkoutNames {
				row.Props[name] = prop(name)
			}
		}
		return row, err
	}, prop("enabled") == true)
}

func (ds *dataset) liveSandboxCatalog(ctx context.Context, env *erow) (*erow, error) {
	return checkSandboxCatalog(func(key string) any { return env.Props[key] }, func(ref eref) (*erow, error) {
		if err := ds.heldReads(ctx, ref.Kind); err != nil {
			return nil, err
		}
		return ds.loadRowDB(ctx, ref)
	}, true)
}

// Ignore a paused or stale entry at discovery, while still reporting a
// storage failure. Explicit admission returns the original error.
func (ds *dataset) sandboxCatalogAvailable(ctx context.Context, env *erow) (bool, error) {
	_, err := ds.liveSandboxCatalog(ctx, env)
	if errors.Is(err, substrate.ErrValidation) || errors.Is(err, substrate.ErrForbidden) || errors.Is(err, substrate.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}
