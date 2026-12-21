package engine

// THE ADMIN'S DOOR TO PEOPLE AND ROLES (decision 0343). A person is a
// `core/actor` record of type `person` and a role a `core/role` record; an
// admin writes both through the record surface, as anything else is
// written, and nobody else writes either. The generic write path refuses
// the two kinds (forbidSystemKind), so a person's put, patch or delete of
// one comes here instead: the hand must hold `admin`, read inside the
// write's transaction, and the write keeps every rule the operator's door
// keeps (AddPerson, SetPersonRoles, PutRole): a role a person holds exists,
// the last admin keeps the role, a role's wheres answer to its kinds
// (guardRoleWrite), and the server's index of the people follows their
// actors (people.go), the index row written after the actor and taken out
// before it.
//
// A PERSON WITHOUT A SIGN-IN is an actor that names no identity the server
// holds: the engine mints its `identity`, a `prs-` id that no sign-in,
// index or reset takes for an identity. They reach the repository by a token
// an admin mints for them (POST /tokens with `person`), which authenticates
// while their actor is live (tokenByHash, mayOpen). Taking them out ends
// those tokens in the same transaction.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// adminDoor reports whether a write of kind by actor is the admin's door:
// a person writing a role or an actor. Installed code, an app and the
// engine's own hands go the generic way, which refuses both kinds.
func (ds *dataset) adminDoor(ctx context.Context, actor substrate.Actor, kind string) (*vocabulary.Kind, bool) {
	if !substrate.IsPerson(substrate.CanonicalActor(actor)) {
		return nil, false
	}
	// A person's own request only: an assistant or an app acting with the
	// person's hand writes neither kind, as before this door.
	if _, scoped := substrate.ScopesFrom(ctx); scoped || substrate.IsAssistant(ctx) {
		return nil, false
	}
	ty, err := ds.resolveType(kind)
	if err != nil || (ty.Identity != kindRole && ty.Identity != kindActor) {
		return nil, false
	}
	return ty, true
}

// asAdmin runs fn in a write transaction of the person behind actor, after
// reading in it that they hold `admin`. The write is the engine's own
// (internal), since both kinds are; the person is its hand, so the history
// says who did it.
func (ds *dataset) asAdmin(ctx context.Context, actor substrate.Actor, why string, fn func(t *txn, admin substrate.Actor) error) error {
	admin := ds.personActorFor(ctx, actor)
	return ds.inTx(ctx, admin, true, func(t *txn) error {
		roles, err := t.rolesOf(admin)
		if err != nil {
			return err
		}
		if !roles.Admin() {
			return fmt.Errorf("%w: %w: %s", substrate.ErrForbidden, substrate.ErrNotPermitted, why)
		}
		return fn(t, admin)
	})
}

// adminHolds is asAdmin's check read before a transaction, for a step that
// must not run for anyone else ahead of it.
func (ds *dataset) adminHolds(ctx context.Context, actor substrate.Actor) error {
	roles, err := ds.rolesIn(ctx, ds.db, ds.personActorFor(ctx, actor))
	if err != nil {
		return err
	}
	if !roles.Admin() {
		return fmt.Errorf("%w: %w: %s", substrate.ErrForbidden, substrate.ErrNotPermitted, whyPerson)
	}
	return nil
}

const (
	whyRole   = "only an admin writes a role"
	whyPerson = "only an admin adds a person or changes one"
)

// These writes run outside the record replay store. Refuse the key before
// any change to the people index or the repository, as for declarations.
func refuseKeyOnAdminWrite(ctx context.Context) error {
	if substrate.IdempotencyKeyFrom(ctx) != "" {
		return fmt.Errorf("%w: a write of a person or role does not take an Idempotency-Key", substrate.ErrValidation)
	}
	return nil
}

// putByAdmin is the admin's put of a role or a person actor.
func (ds *dataset) putByAdmin(ctx context.Context, actor substrate.Actor, ty *vocabulary.Kind, in substrate.PutInput) (*substrate.Record, error) {
	if err := refuseKeyOnAdminWrite(ctx); err != nil {
		return nil, err
	}
	if len(in.Labels) > 0 || len(in.Annotations) > 0 {
		return nil, fmt.Errorf("%w: a %s is written by its properties alone", substrate.ErrValidation, ty.Name)
	}
	if ty.Identity == kindRole {
		return ds.writeRoleByAdmin(ctx, actor, in.ID, substrate.PatchInput{Properties: in.Properties, IfVersion: in.IfVersion}, false)
	}
	if in.IfVersion != nil && *in.IfVersion != 0 {
		return nil, fmt.Errorf("%w: a person actor is created without a previous version", substrate.ErrValidation)
	}
	return ds.addPersonByAdmin(ctx, actor, in)
}

// patchByAdmin is the admin's patch of a role or a person actor.
func (ds *dataset) patchByAdmin(ctx context.Context, actor substrate.Actor, ty *vocabulary.Kind, id string, in substrate.PatchInput) (*substrate.Record, error) {
	if err := refuseKeyOnAdminWrite(ctx); err != nil {
		return nil, err
	}
	if len(in.Labels) > 0 || len(in.Annotations) > 0 || len(in.AddFinalizers) > 0 || len(in.RemoveFinalizers) > 0 {
		return nil, fmt.Errorf("%w: a %s is patched by its properties alone", substrate.ErrValidation, ty.Name)
	}
	if ty.Identity == kindRole {
		return ds.writeRoleByAdmin(ctx, actor, id, substrate.PatchInput{Properties: in.Properties, IfVersion: in.IfVersion}, true)
	}
	if in.IfVersion != nil {
		return nil, fmt.Errorf("%w: a person's actor is changed without ifVersion", substrate.ErrValidation)
	}
	return ds.changePersonByAdmin(ctx, actor, id, in.Properties)
}

// deleteByAdmin is the admin's delete of a role. An actor is never
// deleted, so an old write still links it: a person is taken out by
// disabling theirs.
func (ds *dataset) deleteByAdmin(ctx context.Context, actor substrate.Actor, ty *vocabulary.Kind, id string) (*substrate.Record, error) {
	if err := refuseKeyOnAdminWrite(ctx); err != nil {
		return nil, err
	}
	if ty.Identity == kindActor {
		return nil, fmt.Errorf("%w: an actor is never deleted: take a person out by setting `disabled` on theirs", substrate.ErrForbidden)
	}
	if shippedRole(id) {
		return nil, fmt.Errorf("%w: %s ships with the substrate and is the engine's to write", substrate.ErrForbidden, id)
	}
	var out *substrate.Record
	err := ds.asAdmin(ctx, actor, whyRole, func(t *txn, _ substrate.Actor) error {
		var held bool
		if err := t.row(`SELECT EXISTS (SELECT 1 FROM records WHERE kind = $1 AND deleted_at IS NULL
			AND COALESCE(props->>'disabled', 'false') <> 'true'
			AND props->'roles' @> jsonb_build_array(jsonb_build_object('ref', $2::text)))`,
			kindActor, vocabulary.RecordPath(kindRole, id)).Scan(&held); err != nil {
			return err
		}
		if held {
			return fmt.Errorf("%w: a person holds the role %s: take it from them first", substrate.ErrConflict, id)
		}
		var err error
		out, err = t.softDeleteIf(eref{Kind: kindRole, ID: id}, nil)
		return err
	})
	return out, err
}

func shippedRole(id string) bool {
	return slices.ContainsFunc(scope.ShippedRoles, func(r scope.ShippedRole) bool { return r.ID == id })
}

// writeRoleByAdmin writes a role beside the three that ship: a put, or a
// patch of the properties named.
func (ds *dataset) writeRoleByAdmin(ctx context.Context, actor substrate.Actor, id string, in substrate.PatchInput, patch bool) (*substrate.Record, error) {
	if shippedRole(id) {
		return nil, fmt.Errorf("%w: %s ships with the substrate and is the engine's to write", substrate.ErrForbidden, id)
	}
	var out *substrate.Record
	err := ds.asAdmin(ctx, actor, whyRole, func(t *txn, _ substrate.Actor) error {
		var err error
		if patch {
			out, err = t.patch(eref{Kind: kindRole, ID: id}, in)
		} else {
			out, err = t.put(substrate.PutInput{Kind: kindRole, ID: id, Properties: in.Properties, IfVersion: in.IfVersion})
		}
		return err
	})
	return out, err
}

// personWrite is what an admin's write of a person actor may set.
type personWrite struct {
	name     string
	identity string
	roles    []string
	hasRoles bool
	disabled bool
}

// readPersonWrite reads the properties an admin writes on a person actor:
// on an addition `type`, `name`, `identity` and `roles`; on a change `name`,
// `roles` and `disabled`. Anything else is refused, not dropped.
func readPersonWrite(props map[string]any, adding bool) (personWrite, error) {
	var w personWrite
	for key, v := range props {
		switch key {
		case "type":
			if !adding || v != substrate.ActorTypePerson {
				return w, fmt.Errorf("%w: an admin writes actors of type person, and never changes an actor's type", substrate.ErrValidation)
			}
		case "name":
			s, ok := v.(string)
			if !ok || strings.TrimSpace(s) == "" {
				return w, fmt.Errorf("%w: a person's name is a string", substrate.ErrValidation)
			}
			w.name = s
		case "identity":
			s, ok := v.(string)
			if !adding || !ok || s == "" {
				return w, fmt.Errorf("%w: `identity` is the sign-in a person is added with, and never changes", substrate.ErrValidation)
			}
			w.identity = s
		case "roles":
			ids, err := roleIDsOf(v)
			if err != nil {
				return w, err
			}
			w.roles, w.hasRoles = ids, true
		case "disabled":
			if adding || v != true {
				return w, fmt.Errorf("%w: a person is taken out with `disabled: true`, and nothing puts them back", substrate.ErrValidation)
			}
			w.disabled = true
		default:
			return w, fmt.Errorf("%w: an admin does not write a person actor's %q", substrate.ErrValidation, key)
		}
	}
	if adding && !w.hasRoles {
		return w, fmt.Errorf("%w: a person is added holding at least one role", substrate.ErrValidation)
	}
	if w.hasRoles && len(w.roles) == 0 {
		return w, fmt.Errorf("%w: a person holds at least one role; take them out with `disabled` instead", substrate.ErrValidation)
	}
	return w, nil
}

// roleIDsOf reads `roles` as written: role ids, or references to roles.
func roleIDsOf(v any) ([]string, error) {
	list, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("%w: `roles` is a list of roles", substrate.ErrValidation)
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		id := ""
		switch x := item.(type) {
		case string:
			id = strings.TrimPrefix(x, kindRole+"/")
		case map[string]any:
			ref, _ := x["ref"].(string)
			id, _ = strings.CutPrefix(ref, kindRole+"/")
			if id == ref {
				id = ""
			}
		}
		if id == "" || strings.Contains(id, "/") {
			return nil, fmt.Errorf("%w: `roles` names a role by its id or a reference to it", substrate.ErrValidation)
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

// addPersonByAdmin adds a person: one with a sign-in the server holds,
// named by that sign-in's name or id, or, naming none, a person without a
// sign-in, whose identity the engine mints. The actor's id is the engine's,
// derived from the person as every person actor's is.
func (ds *dataset) addPersonByAdmin(ctx context.Context, actor substrate.Actor, in substrate.PutInput) (*substrate.Record, error) {
	if in.ID != "" {
		return nil, fmt.Errorf("%w: a person actor's id is the engine's: add a person without one", substrate.ErrValidation)
	}
	w, err := readPersonWrite(in.Properties, true)
	if err != nil {
		return nil, err
	}
	// Only an admin learns whether a sign-in exists; the transaction reads
	// it again.
	if err := ds.adminHolds(ctx, actor); err != nil {
		return nil, err
	}
	svc := ds.svc
	identity, name, held := "", w.name, false
	if w.identity != "" {
		row, err := svc.identityByID(ctx, svc.maint, w.identity)
		if errors.Is(err, substrate.ErrNotFound) {
			row, err = svc.identityByName(ctx, svc.maint, w.identity)
		}
		if errors.Is(err, substrate.ErrNotFound) {
			return nil, fmt.Errorf("%w: nobody signs in as %s here", substrate.ErrNotFound, w.identity)
		}
		if err != nil {
			return nil, err
		}
		identity, held = row.ID, true
		if name == "" {
			name = row.Name
		}
	} else {
		if svc.requireTOTP {
			return nil, fmt.Errorf("%w: this server requires a second factor of every person, so it adds nobody without a sign-in", substrate.ErrValidation)
		}
		if name == "" {
			return nil, fmt.Errorf("%w: a person without a sign-in is added with a name", substrate.ErrValidation)
		}
		if identity, err = vocabulary.NewLocalPersonID(); err != nil {
			return nil, err
		}
	}
	key := substrate.PersonActor(identity)
	err = ds.asAdmin(ctx, actor, whyPerson, func(t *txn, admin substrate.Actor) error {
		actors, err := personActorsOf(t.ctx, t.tx, ds.info.ID)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(actors, func(a personActor) bool { return a.identity == identity }) {
			return fmt.Errorf("%w: %s is already a person of this repository", substrate.ErrConflict, name)
		}
		if err := t.namePersonActorBy(key, identity, name, admin); err != nil {
			return err
		}
		return t.setPersonRolesBy(key, w.roles, admin)
	})
	if held {
		if errors.Is(err, substrate.ErrWriteInDoubt) {
			svc.indexPersonInDoubt(key, identity, ds.info.ID, func() {})
			return nil, err
		}
		if err != nil {
			return nil, err
		}
		if err := svc.indexPerson(identity, ds.info.ID); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	return ds.Get(ctx, kindActor, actorID(key))
}

// changePersonByAdmin changes a person: their name, the roles they hold, or
// takes them out (`disabled: true`), which never leaves the repository
// without an admin and never takes out its first person. A person with a
// sign-in leaves the index before their actor is disabled, and is put back
// if the write does not land; a person without one loses their tokens in
// the same transaction.
func (ds *dataset) changePersonByAdmin(ctx context.Context, actor substrate.Actor, id string, props map[string]any) (*substrate.Record, error) {
	w, err := readPersonWrite(props, false)
	if err != nil {
		return nil, err
	}
	row, err := ds.personRow(ctx, id)
	if err != nil {
		return nil, err
	}
	key, identity := row.key, row.identity
	held := identity != "" && !vocabulary.ValidLocalPersonID(identity)
	if w.disabled {
		if key == substrate.ActorPerson {
			return nil, fmt.Errorf("%w: the repository's first person is not taken out; delete the repository instead", substrate.ErrConflict)
		}
		// Never ahead of the actors: the index row goes first, and only for
		// an admin's request, so nobody else can shut a person out even for
		// a moment. The transaction reads both again.
		if err := ds.adminHolds(ctx, actor); err != nil {
			return nil, err
		}
		if held {
			if err := ds.svc.unlinkPeople(ctx, ds.info.ID, []string{identity}); err != nil {
				return nil, err
			}
		}
	}
	err = ds.asAdmin(ctx, actor, whyPerson, func(t *txn, admin substrate.Actor) error {
		if w.hasRoles {
			if err := t.setPersonRolesBy(key, w.roles, admin); err != nil {
				return err
			}
		}
		change := map[string]any{}
		if w.name != "" {
			change["name"] = w.name
		}
		if w.disabled {
			roles, err := t.rolesOf(key)
			if err != nil {
				return err
			}
			if roles.Admin() {
				others, err := t.adminsBut(key)
				if err != nil {
					return err
				}
				if others == 0 {
					return fmt.Errorf("%w: the repository's last admin stays: give the role to another person first", substrate.ErrConflict)
				}
			}
			change["disabled"] = true
			if !held {
				if err := t.endTokensOf(identity); err != nil {
					return err
				}
			}
		}
		if len(change) == 0 {
			return nil
		}
		delete(t.roles, key)
		return t.asActor(admin, func() error {
			_, err := t.patch(eref{Kind: kindActor, ID: actorID(key)}, substrate.PatchInput{Properties: change})
			return err
		})
	})
	if err != nil && w.disabled && held {
		// The actor may still name them: the index follows what landed.
		ds.svc.indexPersonInDoubt(key, identity, ds.info.ID, func() {})
	}
	if err != nil {
		return nil, err
	}
	return ds.Get(ctx, kindActor, actorID(key))
}

// personRowOf is a live person actor an admin changes.
type personRowOf struct {
	key      substrate.Actor
	identity string
}

// personRow reads the live, enabled person actor id names.
func (ds *dataset) personRow(ctx context.Context, id string) (personRowOf, error) {
	actors, err := personActorsOf(ctx, ds.db, ds.info.ID)
	if err != nil {
		return personRowOf{}, err
	}
	for _, a := range actors {
		if actorID(a.key) == id {
			return personRowOf{key: a.key, identity: a.identity}, nil
		}
	}
	return personRowOf{}, fmt.Errorf("%w: no person of this repository has the actor %s", substrate.ErrNotFound, id)
}

// endTokensOf revokes, in the transaction, every token that acts for
// identity, as their deletes: a person without a sign-in taken out keeps no
// way in, and the token cache follows the deletes as it follows any revoke.
func (t *txn) endTokensOf(identity string) error {
	rows, err := t.query(`SELECT id FROM records WHERE kind = $1 AND deleted_at IS NULL AND props->>'identity' = $2 ORDER BY id`,
		kindToken, identity)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := t.softDeleteIf(eref{Kind: kindToken, ID: id}, nil); err != nil {
			return err
		}
	}
	return nil
}

// mintForPerson checks an admin's mint of a token for another person, read
// in the mint's transaction: the token asking is a person's full token
// (row, acting for minter) whose person holds `admin`, and the person named
// is a live person of the repository without a sign-in, whose identity the
// token then names. A person with a sign-in mints their own.
func (t *txn) mintForPerson(row *erow, minter, person string) (string, error) {
	if row.Props["scopes"] != nil {
		return "", fmt.Errorf("%w: %w: an app's token mints no token for a person", substrate.ErrForbidden, substrate.ErrNotPermitted)
	}
	if t.ds.svc.requireTOTP {
		return "", fmt.Errorf("%w: this server requires a second factor of every person, so it mints no token for a person without a sign-in", substrate.ErrValidation)
	}
	admin := t.ds.personActorFor(substrate.WithIdentity(t.ctx, minter), substrate.ActorPerson)
	roles, err := t.rolesOf(admin)
	if err != nil {
		return "", err
	}
	if !roles.Admin() {
		return "", fmt.Errorf("%w: %w: only an admin mints a token for another person", substrate.ErrForbidden, substrate.ErrNotPermitted)
	}
	actors, err := personActorsOf(t.ctx, t.tx, t.ds.info.ID)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(actors, func(a personActor) bool { return actorID(a.key) == person })
	if i < 0 {
		return "", fmt.Errorf("%w: no person of this repository has the actor %s", substrate.ErrNotFound, person)
	}
	if !vocabulary.ValidLocalPersonID(actors[i].identity) {
		return "", fmt.Errorf("%w: %s signs in, and mints their own tokens", substrate.ErrValidation, actors[i].name)
	}
	return actors[i].identity, nil
}
