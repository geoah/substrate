package catalog

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/authority"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// RefreshResult records one publisher check, including a lapsed publisher.
type RefreshResult struct {
	ID      string
	Outcome string
	Reason  string
}

// Refresh checks every document-published package, one at a time.
func (c *Catalog) Refresh(ctx context.Context, ds substrate.Dataset) ([]RefreshResult, error) {
	statuses, err := ds.BundleStatusesUncounted(ctx)
	if err != nil {
		return nil, err
	}
	var out []RefreshResult
	for _, st := range statuses {
		if !st.Installed {
			continue
		}
		row, err := ds.Get(ctx, vocabulary.PackageCore+"/package", st.ID)
		if err != nil {
			return out, err
		}
		if mstr(row.Properties, "publishedFrom") == "" {
			continue
		}
		result, err := c.RefreshPackage(ctx, ds, st.ID)
		if err != nil {
			result = RefreshResult{ID: st.ID, Outcome: "upgrade-needs-review", Reason: err.Error()}
		}
		out = append(out, result)
	}
	return out, nil
}

// RefreshPackage takes the newest unheld additive release, leaving other
// changes for the owner's existing upgrade door.
func (c *Catalog) RefreshPackage(ctx context.Context, ds substrate.Dataset, id string) (RefreshResult, error) {
	result := RefreshResult{ID: id, Outcome: "current"}
	row, err := ds.Get(ctx, vocabulary.PackageCore+"/package", id)
	if errors.Is(err, substrate.ErrNotFound) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	if mstr(row.Properties, "publishedFrom") == "" {
		return result, nil
	}
	// The binary wins for every package it ships (decision 0212), on a
	// refresh as on an install: a package a later binary ships is never
	// upgraded from a document again.
	if c.ships(id) {
		result.Outcome = "upgrade-needs-review"
		result.Reason = id + " now ships with this server; its catalog offers the shipped version"
		return result, nil
	}
	source, err := c.reader.Read(ctx, mstr(row.Properties, "authority"), true)
	if err != nil {
		return result, err
	}
	// The record now names another document than the package came from: a
	// publisher that moved its files, or a DNS answer that should not be
	// followed unseen. Nothing upgrades by itself until the owner looks.
	if from := mstr(row.Properties, "publishedFrom"); source.DocURL != from {
		result.Outcome = "upgrade-needs-review"
		result.Reason = fmt.Sprintf("the publisher's document moved from %s to %s", from, source.DocURL)
		return result, nil
	}
	held := mversion(row.Properties, "shippedVersion")
	versions := listedVersions(source, id)
	for _, v := range versions {
		if int64(v.Version) <= held {
			break
		}
		// A version written for a newer dialect is not this server's to
		// install; the newest it can read is the upgrade (decision 0268).
		if !readableVersion(v) {
			continue
		}
		b, err := c.readClosure(ctx, id, source, v)
		if errors.Is(err, ErrNewerDialect) {
			continue
		}
		if err != nil {
			return result, err
		}
		plan, err := c.publishedUpgrade(ctx, b, ds)
		if err != nil {
			return result, err
		}
		if len(plan.Holders) > 0 {
			result.Outcome = "upgrade-needs-review"
			result.Reason = "connected app builds hold back this release"
			continue
		}
		if plan.ReviewRequired || len(plan.Blockers) > 0 {
			result.Outcome = "upgrade-needs-review"
			result.Reason = "the publisher's changes need your review"
			if n := len(plan.RetentionShortens); n > 0 {
				first := plan.RetentionShortens[0]
				result.Reason = fmt.Sprintf("it keeps the history of %d kind(s) for less time, %s from %s to %s first; the publisher's changes need your review",
					n, first.Kind, first.From, first.To)
			}
			// What blocks the release is its reason, in the install's own
			// words: a requirement written against a function interface this
			// server does not run says so here too (decision record 0265).
			if len(plan.Blockers) > 0 {
				result.Reason = strings.Join(plan.Blockers, "; ")
			}
			return result, nil
		}
		if _, err := c.installed(ctx, b, ds, nil); err != nil {
			return result, err
		}
		result.Outcome = "upgraded"
		return result, nil
	}
	return result, nil
}

func listedVersions(source authority.Source, id string) []authority.AuthorityPackageVersion {
	_, name := vocabulary.SplitPackageRef(id)
	for _, p := range source.Document.Packages {
		if p.Package == name {
			vs := append([]authority.AuthorityPackageVersion(nil), p.Versions...)
			sort.Slice(vs, func(i, j int) bool { return vs[i].Version > vs[j].Version })
			return vs
		}
	}
	return nil
}

func (c *Catalog) heldClosure(ctx context.Context, b *Bundle, ds substrate.Dataset) (*Bundle, error) {
	row, err := ds.Get(ctx, vocabulary.PackageCore+"/package", b.ID)
	if err != nil {
		return nil, err
	}
	if mstr(row.Properties, "publishedFrom") == "" {
		return nil, fmt.Errorf("%s is not following its publisher", b.ID)
	}
	source, err := c.reader.Read(ctx, b.Authority, false)
	if err != nil {
		return nil, err
	}
	held := mversion(row.Properties, "shippedVersion")
	for _, v := range listedVersions(source, b.ID) {
		if int64(v.Version) != held {
			continue
		}
		if !strings.EqualFold(v.SHA256, mstr(row.Properties, "publishedDigest")) {
			return nil, fmt.Errorf("the publisher changed the digest of held version %d", held)
		}
		return c.readClosure(ctx, b.ID, source, v)
	}
	return nil, fmt.Errorf("the publisher no longer lists held version %d", held)
}

func (c *Catalog) publishedUpgrade(ctx context.Context, b *Bundle, ds substrate.Dataset) (*substrate.BundleUpgrade, error) {
	plan, err := c.planUpgrade(ctx, b, ds)
	if err != nil {
		return nil, err
	}
	plan.CandidateVersion = b.Version
	plan.CandidateDigest = b.origin.SHA256
	// A rename is refused whatever the repository holds; the preview names
	// it once, where the engine's own dry run did not.
	for _, refusal := range b.RenameRefusals() {
		if !slices.Contains(plan.Blockers, refusal) {
			plan.Blockers = append(plan.Blockers, refusal)
		}
	}
	old, err := c.heldClosure(ctx, b, ds)
	if err != nil {
		plan.Blockers = append(plan.Blockers, err.Error())
		plan.ReviewRequired = true
		return plan, nil
	}
	narrows, additive := CompareClosures(old, b)
	// Code whose reach grows past the held closure's waits for the owner
	// (decision 0215), whatever else the comparison concludes, and so does
	// history kept for less time, which the plan compares by each kind's
	// effective retention (decision 0282). Execution-surface expansion
	// (network hosts, bundle inputs/inject, Python modules, OAuth2) also
	// always requires owner review.
	plan.ReviewRequired = !additive || len(ReachGrows(old.Reach(), b.Reach())) > 0 || ExecutionSurfaceGrows(old, b) || len(plan.RetentionShortens) > 0
	// A kind the held version published is not the publisher's to remove:
	// no review takes such a release (installed refuses it).
	for _, kind := range RemovedKinds(old, b) {
		plan.Blockers = append(plan.Blockers, removedKindRefusal(b, kind))
		plan.ReviewRequired = true
	}
	if narrows {
		tokens, err := ds.Tokens(ctx)
		if err != nil {
			return nil, err
		}
		plan.Holders = BuildHolders(tokens, b.ID, b.Version, time.Now())
		for _, holder := range plan.Holders {
			checked := "no check-in recorded"
			if holder.CheckedAt != nil {
				checked = "last checked " + holder.CheckedAt.Format(time.RFC3339)
			}
			plan.Blockers = append(plan.Blockers, fmt.Sprintf("%s (%s), build %q, asks for version %d; %s", holder.ClientName, holder.ClientID, holder.SoftwareVersion, holder.Floor, checked))
		}
	}
	return plan, nil
}

// removedKindRefusal says why a release that drops a published kind is not
// taken.
func removedKindRefusal(b *Bundle, kind string) string {
	return fmt.Sprintf("version %d removes %s, a kind the publisher published; a published kind stays declared (deprecated: true), so this release is not taken", b.Version, kind)
}

// BuildHolders names only live builds that explicitly recorded a lower floor.
func BuildHolders(tokens []substrate.TokenInfo, id string, candidate int64, now time.Time) []substrate.BundleUpgradeHolder {
	var out []substrate.BundleUpgradeHolder
	for _, t := range tokens {
		floor, ok := t.AppPackages[id]
		if !ok || floor >= candidate || (t.ExpiresAt != nil && !t.ExpiresAt.After(now)) {
			continue
		}
		out = append(out, substrate.BundleUpgradeHolder{ClientName: t.ClientName, ClientID: t.ClientID, SoftwareVersion: t.AppSoftwareVersion, CheckedAt: t.AppCheckedAt, Floor: floor})
	}
	return out
}

// CompareClosures distinguishes removal from additive vocabulary. Unknown
// changes conservatively need review; execution declarations must be identical.
func CompareClosures(old, next *Bundle) (narrows, additive bool) {
	additive = true
	before := closureMembers(old)
	after := closureMembers(next)
	addedKinds := map[string]bool{}
	for key, doc := range after {
		if _, ok := before[key]; ok {
			continue
		}
		if mstr(doc, "kind") != vocabulary.PackageCore+"/kind" {
			additive = false
			continue
		}
		// A new kind that names another in movedFrom is a rename, which a
		// published package may not make (decision 0269): never additive,
		// whether or not a repository holds the kind it names.
		if mstr(mmap(doc, "data"), "movedFrom") != "" {
			additive = false
			continue
		}
		if id := docID(doc); id != "" {
			addedKinds[id] = true
		}
	}
	for key, doc := range before {
		candidate, ok := after[key]
		if !ok {
			narrows = true
			additive = false
			continue
		}
		if removes(doc, candidate) {
			narrows = true
		}
		if reflect.DeepEqual(doc, candidate) {
			continue
		}
		if !sameEnvelopeExceptData(doc, candidate) {
			additive = false
			continue
		}
		oldData := mmap(doc, "data")
		nextData := mmap(candidate, "data")
		switch mstr(doc, "kind") {
		case vocabulary.PackageCore + "/bundle":
			if !safeBundleAddition(oldData, nextData, addedKinds) {
				additive = false
			}
		case vocabulary.PackageCore + "/package":
			if !safePackageAddition(oldData, nextData) {
				additive = false
			}
		case vocabulary.PackageCore + "/kind":
			if !safeKindAddition(oldData, nextData) {
				additive = false
			}
		default:
			additive = false
		}
	}
	return narrows, additive && !narrows
}

func closureMembers(b *Bundle) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, d := range append(append([]map[string]any{}, b.vocabularyDocs...), b.dataDocs...) {
		copyDoc := map[string]any{}
		for k, v := range d {
			copyDoc[k] = v
		}
		// A retention is compared apart, by what each kind keeps rather than
		// by its spelling or by where it is stated (the plan's
		// RetentionShortens): a key added, changed or removed is no change of
		// its own, and history kept for less time needs review however it
		// came about.
		data := map[string]any{}
		for k, v := range mmap(d, "data") {
			if k != "version" && k != "retention" {
				data[k] = v
			}
		}
		copyDoc["data"] = data
		out[mstr(d, "kind")+"\x00"+docID(d)] = copyDoc
	}
	return out
}

// removes detects vanished names and values recursively, including enum entries
// and machine states. Scalar edits need review but are not removal by themselves.
func removes(old, next any) bool {
	switch a := old.(type) {
	case map[string]any:
		b, ok := next.(map[string]any)
		if !ok {
			return true
		}
		for k, v := range a {
			n, exists := b[k]
			if !exists {
				return true
			}
			if removes(v, n) {
				return true
			}
		}
	case []any:
		b, ok := next.([]any)
		if !ok {
			return true
		}
		for _, v := range a {
			found := false
			for _, n := range b {
				if reflect.DeepEqual(v, n) {
					found = true
					break
				}
			}
			if !found {
				return true
			}
		}
	}
	return false
}

func sameEnvelopeExceptData(old, next map[string]any) bool {
	for k, ov := range old {
		if k == "data" {
			continue
		}
		nv, ok := next[k]
		if !ok || !reflect.DeepEqual(ov, nv) {
			return false
		}
	}
	for k := range next {
		if k == "data" {
			continue
		}
		if _, ok := old[k]; !ok {
			return false
		}
	}
	return true
}

// safeBundleAddition requires exact structural equality across every field of
// core/bundle except `installs`, where only entries matching newly added
// non-renamed core/kind documents are permitted. Any edit/addition to modules,
// inputs, oauth2, requires, requiresAtLeast, description, or unknown keys
// requires owner review.
func safeBundleAddition(oldData, nextData map[string]any, addedKinds map[string]bool) bool {
	if oldData == nil || nextData == nil {
		return false
	}
	for k, ov := range oldData {
		if k == "installs" {
			continue
		}
		nv, ok := nextData[k]
		if !ok || !reflect.DeepEqual(ov, nv) {
			return false
		}
	}
	for k, nv := range nextData {
		if k == "installs" {
			ov := oldData["installs"]
			if !safeBundleInstallsAddition(ov, nv, addedKinds) {
				return false
			}
			continue
		}
		if _, ok := oldData[k]; !ok {
			return false
		}
	}
	if _, hasOld := oldData["installs"]; hasOld {
		if _, hasNext := nextData["installs"]; !hasNext {
			return false
		}
	}
	return true
}

func safeBundleInstallsAddition(oldVal, nextVal any, addedKinds map[string]bool) bool {
	var oldList []any
	if oldVal != nil {
		var ok bool
		oldList, ok = oldVal.([]any)
		if !ok {
			return false
		}
	}
	nextList, ok := nextVal.([]any)
	if !ok {
		return false
	}
	oldSet := map[string]bool{}
	for _, v := range oldList {
		s, ok := v.(string)
		if !ok {
			return false
		}
		oldSet[s] = true
	}
	nextSet := map[string]bool{}
	for _, v := range nextList {
		s, ok := v.(string)
		if !ok {
			return false
		}
		nextSet[s] = true
		if !oldSet[s] && !addedKinds[s] {
			return false
		}
	}
	for s := range oldSet {
		if !nextSet[s] {
			return false
		}
	}
	return true
}

// safePackageAddition permits only adding an optional description where none
// was previously declared on core/package (`version` and `retention` are
// stripped before comparison in closureMembers).
func safePackageAddition(oldData, nextData map[string]any) bool {
	if oldData == nil || nextData == nil {
		return false
	}
	for k, ov := range oldData {
		nv, ok := nextData[k]
		if !ok || !reflect.DeepEqual(ov, nv) {
			return false
		}
	}
	for k, nv := range nextData {
		if _, ok := oldData[k]; ok {
			continue
		}
		if k != "description" {
			return false
		}
		if _, ok := nv.(string); !ok {
			return false
		}
	}
	return true
}

// safeKindAddition permits only adding description/label where absent, or
// additive property changes on core/kind.
func safeKindAddition(oldData, nextData map[string]any) bool {
	if oldData == nil || nextData == nil {
		return false
	}
	for k, ov := range oldData {
		nv, ok := nextData[k]
		if !ok {
			return false
		}
		if reflect.DeepEqual(ov, nv) {
			continue
		}
		if k != "properties" || !safePropertiesAddition(ov, nv) {
			return false
		}
	}
	for k, nv := range nextData {
		if _, ok := oldData[k]; ok {
			continue
		}
		switch k {
		case "description":
			if _, ok := nv.(string); !ok {
				return false
			}
		case "label":
			if !safeLabel(nv) {
				return false
			}
		case "properties":
			if !safePropertiesAddition(nil, nv) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func safeLabel(v any) bool {
	m, ok := v.(map[string]any)
	if !ok || len(m) == 0 {
		return false
	}
	for k, val := range m {
		if k != "singular" && k != "plural" {
			return false
		}
		if _, ok := val.(string); !ok {
			return false
		}
	}
	return true
}

func safePropertiesAddition(oldVal, nextVal any) bool {
	oldMap := map[string]any{}
	if oldVal != nil {
		var ok bool
		oldMap, ok = oldVal.(map[string]any)
		if !ok {
			return false
		}
	}
	nextMap, ok := nextVal.(map[string]any)
	if !ok {
		return false
	}
	for k, ov := range oldMap {
		nv, ok := nextMap[k]
		if !ok {
			return false
		}
		if reflect.DeepEqual(ov, nv) {
			continue
		}
		if !safePropertyAddition(ov, nv) {
			return false
		}
	}
	for k, nv := range nextMap {
		if _, ok := oldMap[k]; ok {
			continue
		}
		if !safeNewProperty(nv) {
			return false
		}
	}
	return true
}

func safePropertyAddition(oldVal, nextVal any) bool {
	oldProp, okOld := oldVal.(map[string]any)
	nextProp, okNext := nextVal.(map[string]any)
	if !okOld || !okNext {
		return false
	}
	for k, ov := range oldProp {
		nv, ok := nextProp[k]
		if !ok {
			return false
		}
		if reflect.DeepEqual(ov, nv) {
			continue
		}
		switch k {
		case "values":
			if !safeEnumValuesAddition(ov, nv) {
				return false
			}
		case "fields":
			if !safePropertiesAddition(ov, nv) {
				return false
			}
		case "properties":
			if !safeLinkPropertiesAddition(ov, nv) {
				return false
			}
		case "states":
			if !safeStringSliceAddition(ov, nv) {
				return false
			}
		default:
			return false
		}
	}
	for k, nv := range nextProp {
		if _, ok := oldProp[k]; ok {
			continue
		}
		switch k {
		case "description", "displayName", "inverseDescription":
			if _, ok := nv.(string); !ok {
				return false
			}
		case "deprecated":
			if nv != true {
				return false
			}
		case "fields":
			if mstr(oldProp, "type") != "object" || !safePropertiesAddition(nil, nv) {
				return false
			}
		case "properties":
			if mstr(oldProp, "type") != "reference" || !safeLinkPropertiesAddition(nil, nv) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

var allowedNewPropertyKeys = map[string]bool{
	"type":               true,
	"base":               true,
	"description":        true,
	"displayName":        true,
	"deprecated":         true,
	"repeated":           true,
	"keyed":              true,
	"keyPattern":         true,
	"fts":                true,
	"embed":              true,
	"unit":               true,
	"units":              true,
	"comparator":         true,
	"delta":              true,
	"mediaTypes":         true,
	"min":                true,
	"max":                true,
	"pattern":            true,
	"kind":               true,
	"trait":              true,
	"inverse":            true,
	"inverseDescription": true,
	"subject":            true,
}

func safeNewProperty(v any) bool {
	prop, ok := v.(map[string]any)
	if !ok {
		return false
	}
	for k, val := range prop {
		switch {
		case allowedNewPropertyKeys[k]:
		case k == "required":
			if val != false {
				return false
			}
		case k == "values":
			if !safeEnumValues(val) {
				return false
			}
		case k == "fields":
			if !safePropertiesAddition(nil, val) {
				return false
			}
		case k == "properties":
			if !safeLinkPropertiesAddition(nil, val) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func safeLinkPropertiesAddition(oldVal, nextVal any) bool {
	oldMap := map[string]any{}
	if oldVal != nil {
		var ok bool
		oldMap, ok = oldVal.(map[string]any)
		if !ok {
			return false
		}
	}
	nextMap, ok := nextVal.(map[string]any)
	if !ok {
		return false
	}
	for k, ov := range oldMap {
		nv, ok := nextMap[k]
		if !ok {
			return false
		}
		if reflect.DeepEqual(ov, nv) {
			continue
		}
		if !safeLinkPropertyAddition(ov, nv) {
			return false
		}
	}
	for k, nv := range nextMap {
		if _, ok := oldMap[k]; ok {
			continue
		}
		if !safeNewLinkProperty(nv) {
			return false
		}
	}
	return true
}

func safeLinkPropertyAddition(oldVal, nextVal any) bool {
	oldProp, okOld := oldVal.(map[string]any)
	nextProp, okNext := nextVal.(map[string]any)
	if !okOld || !okNext {
		return false
	}
	for k, ov := range oldProp {
		nv, ok := nextProp[k]
		if !ok {
			return false
		}
		if reflect.DeepEqual(ov, nv) {
			continue
		}
		if k != "values" || !safeEnumValuesAddition(ov, nv) {
			return false
		}
	}
	for k, nv := range nextProp {
		if _, ok := oldProp[k]; ok {
			continue
		}
		switch k {
		case "description", "displayName":
			if _, ok := nv.(string); !ok {
				return false
			}
		case "deprecated":
			if nv != true {
				return false
			}
		default:
			return false
		}
	}
	return true
}

var allowedNewLinkPropertyKeys = map[string]bool{
	"type":        true,
	"description": true,
	"displayName": true,
	"deprecated":  true,
	"unit":        true,
	"units":       true,
	"comparator":  true,
	"delta":       true,
	"min":         true,
	"max":         true,
	"pattern":     true,
}

func safeNewLinkProperty(v any) bool {
	prop, ok := v.(map[string]any)
	if !ok {
		return false
	}
	for k, val := range prop {
		switch {
		case allowedNewLinkPropertyKeys[k]:
		case k == "required":
			if val != false {
				return false
			}
		case k == "values":
			if !safeEnumValues(val) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func safeEnumValuesAddition(oldVal, nextVal any) bool {
	oldList, okOld := oldVal.([]any)
	nextList, okNext := nextVal.([]any)
	if !okOld || !okNext {
		return false
	}
	for _, ov := range oldList {
		if !sliceContainsDeep(nextList, ov) {
			return false
		}
	}
	for _, nv := range nextList {
		if sliceContainsDeep(oldList, nv) {
			continue
		}
		if !safeEnumValueEntry(nv) {
			return false
		}
	}
	return true
}

func safeEnumValues(v any) bool {
	list, ok := v.([]any)
	if !ok {
		return false
	}
	for _, item := range list {
		if !safeEnumValueEntry(item) {
			return false
		}
	}
	return true
}

func safeEnumValueEntry(v any) bool {
	switch x := v.(type) {
	case string:
		return true
	case map[string]any:
		val, hasVal := x["value"]
		if !hasVal {
			return false
		}
		if _, ok := val.(string); !ok {
			return false
		}
		for k, fv := range x {
			switch k {
			case "value":
			case "label":
				if _, ok := fv.(string); !ok {
					return false
				}
			case "deprecated":
				if _, ok := fv.(bool); !ok {
					return false
				}
			default:
				return false
			}
		}
		return true
	default:
		return false
	}
}

func safeStringSliceAddition(oldVal, nextVal any) bool {
	oldList, okOld := oldVal.([]any)
	nextList, okNext := nextVal.([]any)
	if !okOld || !okNext {
		return false
	}
	for _, v := range nextList {
		if _, ok := v.(string); !ok {
			return false
		}
	}
	for _, ov := range oldList {
		if _, ok := ov.(string); !ok {
			return false
		}
		if !sliceContainsDeep(nextList, ov) {
			return false
		}
	}
	return true
}

func sliceContainsDeep(list []any, target any) bool {
	for _, item := range list {
		if reflect.DeepEqual(item, target) {
			return true
		}
	}
	return false
}
