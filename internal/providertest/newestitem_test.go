package providertest

import (
	"path/filepath"
	"testing"

	"github.com/geoah/substrate/internal/vocabulary"
)

// Every shipped kind that binds `sync` declares `newestItemAt`: the trait
// cannot ask for it (decision 0923), and an account without it looks healthy
// however long ago its source stopped.
func TestEverySyncedAccountSaysWhenItsNewestItemIsFrom(t *testing.T) {
	bundles, err := filepath.Glob(providersDir + "/*/bundle.yaml")
	if err != nil {
		t.Fatalf("list the provider bundles: %v", err)
	}
	synced := 0
	for _, path := range bundles {
		dir := filepath.Dir(path)
		identity := providersAuthority + "/" + filepath.Base(dir)
		for _, ty := range bundleRegistry(t, dir).Kinds() {
			if ty.Package != identity || !ty.Implements(vocabulary.TraitSyncCore) {
				continue
			}
			synced++
			if p, ok := ty.Prop("newestItemAt"); !ok || p.Datatype != vocabulary.DatatypeDatetime {
				t.Errorf("%s binds sync and declares no newestItemAt datetime", ty.Identity)
			}
		}
	}
	if synced == 0 {
		t.Fatal("no shipped kind binds sync")
	}
}
