// Package applet names the constants frozen repository migration 4 records on
// legacy applet rows (repomigration_0004_name_applet_runtimes.go). The A2UI
// applet runtime itself has been removed; Substrate Apps replace it.
package applet

// Kind is the legacy applet kind's reference.
const Kind = "substrate.reamde.dev/applets/applet"

// RuntimeA2UI is the runtime string frozen migration 4 writes onto legacy
// applet records whose runtime property was unset.
const RuntimeA2UI = "a2ui"
