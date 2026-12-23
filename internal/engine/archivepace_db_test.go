package engine

import (
	"runtime"
	"testing"
)

// A server counts its own cores (archivepace.go archiveYieldAt).
func TestAServerPausesItsArchivePassesByItsCores(t *testing.T) {
	t.Parallel()
	ds := openCoreDataset(t)
	if got, want := ds.svc.archiveYieldAt, archiveYieldAt(runtime.GOMAXPROCS(0)); got != want {
		t.Fatalf("%d invocations in flight pause a pass, want %d", got, want)
	}
}
