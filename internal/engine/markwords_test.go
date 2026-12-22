package engine

import (
	"reflect"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

// THE MARK NAMES NO TIER (decision 0284). Nothing a history line holds,
// nothing a resync restates and nothing a read serves names a tier, a
// manager or the token behind a value: a mark is pinned, setBy, onBehalfOf,
// derivedFrom and setAt.
func TestTheMarkNamesNoTierManagerOrToken(t *testing.T) {
	for _, typ := range []reflect.Type{
		reflect.TypeFor[foldOp](), reflect.TypeFor[foldRows](), reflect.TypeFor[foldMarkRow](),
		reflect.TypeFor[substrate.Record](), reflect.TypeFor[substrate.PropertyMark](),
		reflect.TypeFor[substrate.PropertyAlternative](),
	} {
		for i := range typ.NumField() {
			key, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
			switch key {
			case "tier", "manager", "managers", "principal", "propertyMeta", "actor":
				t.Errorf("%s.%s is on the wire as %q", typ.Name(), typ.Field(i).Name, key)
			}
		}
	}
}
