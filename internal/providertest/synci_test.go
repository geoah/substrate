package providertest

import (
	"slices"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	synciDir     = providersDir + "/synci"
	synciPackage = providersAuthority + "/synci"
	bankingPkg   = vocabulary.AuthorityPublisher + "/banking"

	synciConfigKind     = synciPackage + "/config"
	synciAccountKind    = synciPackage + "/account"
	synciConnectionKind = synciPackage + "/connection"
	synciFinAccountKind = synciPackage + "/financialaccount"
	synciBalanceKind    = synciPackage + "/balance"
	synciTxnKind        = synciPackage + "/transaction"

	bankingInstKind    = bankingPkg + "/institution"
	bankingAccountKind = bankingPkg + "/account"
	bankingBalanceKind = bankingPkg + "/balance"
	bankingTxnKind     = bankingPkg + "/transaction"
)

func TestSynciProviderAdmitsSchema(t *testing.T) {
	t.Parallel()
	reg := bundleRegistry(t, synciDir)

	b, ok := reg.BundleOf(synciPackage)
	if !ok {
		t.Fatalf("bundle %s missing from registry", synciPackage)
	}
	if !slices.Contains(b.Requires, bankingPkg) {
		t.Fatalf("%s requires = %v, want %s", synciPackage, b.Requires, bankingPkg)
	}
	conn, ok := b.Inputs["connector"]
	if !ok || conn.Kind != synciConfigKind || conn.Inject != vocabulary.BundleInputInjectFunctions {
		t.Fatalf("connector input = %+v, want kind %s injected to functions", conn, synciConfigKind)
	}
	if src := b.Modules["synci_api.py"]; src == "" {
		t.Fatal("bundle modules[synci_api.py] is empty")
	}

	settingsDocs := loadDocs(t, synciDir+"/settings.yaml")
	if len(settingsDocs) != 1 {
		t.Fatalf("settings.yaml doc count = %d, want 1", len(settingsDocs))
	}
	sDoc := settingsDocs[0]
	if got := sDoc["kind"]; got != typeSecret {
		t.Fatalf("settings.yaml kind = %v, want %s", got, typeSecret)
	}
	if meta, _ := sDoc["metadata"].(map[string]any); meta["id"] != synciPackage+"/webhookSecret" {
		t.Fatalf("settings.yaml metadata.id = %v, want %s/webhookSecret", meta["id"], synciPackage)
	}
	if sProps, _ := sDoc["data"].(map[string]any)["properties"].(map[string]any); sProps["required"] != false {
		t.Fatalf("webhookSecret required = %v, want false", sProps["required"])
	}

	triggers := map[string]map[string]any{}
	for _, doc := range loadDocs(t, synciDir+"/triggers.yaml") {
		if doc["kind"] != typeTrigger {
			continue
		}
		meta, _ := doc["metadata"].(map[string]any)
		id, _ := meta["id"].(string)
		if id != "" {
			triggers[id] = doc
		}
	}
	for _, id := range []string{
		"synci-on-connect",
		"synci-on-request",
		"synci-scheduled",
		"synci-webhook",
		"synci-to-banking",
	} {
		if _, ok := triggers[id]; !ok {
			t.Fatalf("trigger %s missing from triggers.yaml", id)
		}
	}

	whProps, _ := triggers["synci-webhook"]["data"].(map[string]any)["properties"].(map[string]any)
	whSrc, _ := whProps["source"].(map[string]any)
	wh, _ := whSrc["webhook"].(map[string]any)
	sig, _ := wh["signature"].(map[string]any)
	if sig["algorithm"] != "hmac-sha256" ||
		sig["signatureHeader"] != "X-Synci-Signature" ||
		sig["encoding"] != "hex" ||
		sig["message"] != "{body}" ||
		sig["secret"] != typeSecret+"/"+synciPackage+"/webhookSecret" {
		t.Fatalf("synci-webhook signature = %+v", sig)
	}

	adaptProps, _ := triggers["synci-to-banking"]["data"].(map[string]any)["properties"].(map[string]any)
	adaptSrc, _ := adaptProps["source"].(map[string]any)
	adaptRec, _ := adaptSrc["record"].(map[string]any)
	if adaptRec["fromStart"] != true {
		t.Fatalf("synci-to-banking fromStart = %v, want true", adaptRec["fromStart"])
	}
	for _, kind := range []string{synciConnectionKind, synciFinAccountKind, synciBalanceKind, synciTxnKind} {
		rawKinds, _ := adaptRec["kinds"].([]any)
		var kinds []string
		for _, k := range rawKinds {
			if s, ok := k.(string); ok {
				kinds = append(kinds, s)
			}
		}
		if !slices.Contains(kinds, kind) {
			t.Fatalf("synci-to-banking kinds = %v, want %s", kinds, kind)
		}
	}

	for _, kindID := range []string{
		bankingInstKind, bankingAccountKind, bankingBalanceKind, bankingTxnKind,
		synciConfigKind, synciAccountKind, synciConnectionKind, synciFinAccountKind, synciBalanceKind, synciTxnKind,
	} {
		mustKind(t, reg, kindID)
	}
	for _, fnName := range []string{"synciportal", "syncisync", "synciwebhook", "adaptsynci"} {
		if _, err := reg.ResolveFunction(synciPackage + "/" + fnName); err != nil {
			t.Fatalf("function %s/%s did not resolve: %v", synciPackage, fnName, err)
		}
	}

	bankAcct := mustKind(t, reg, bankingAccountKind)
	for _, pName := range []string{"availableBalance", "bookedBalance"} {
		if p, ok := bankAcct.Prop(pName); !ok || p.Datatype != vocabulary.DatatypeMoney {
			t.Fatalf("banking/account.%s = %+v, want money", pName, p)
		}
	}

	bankBal := mustKind(t, reg, bankingBalanceKind)
	if _, ok := bankBal.Binding(vocabulary.TraitTemporalCore); !ok {
		t.Fatal("banking/balance must bind temporal")
	}
	if _, ok := bankBal.Binding(vocabulary.TraitRevisedCore); !ok {
		t.Fatal("banking/balance must bind revised")
	}

	bankTxn := mustKind(t, reg, bankingTxnKind)
	if p, ok := bankTxn.Prop("amount"); !ok || p.Datatype != vocabulary.DatatypeMoney {
		t.Fatalf("banking/transaction.amount = %+v, want money", p)
	}
	if fx, ok := bankTxn.Prop("currencyExchange"); !ok || fx.Fields["exchangeRate"] == nil || fx.Fields["exchangeRate"].Datatype != vocabulary.DatatypeDecimal {
		t.Fatalf("banking/transaction.currencyExchange.exchangeRate missing or not decimal: %+v", fx)
	}

	synciAcct := mustKind(t, reg, synciAccountKind)
	for _, pName := range []string{"webhookRequestedAt", "webhookAck"} {
		p, ok := synciAcct.Prop(pName)
		if !ok || !p.WrittenBy(substrate.ActorTypeFunction) || p.WrittenBy(substrate.ActorTypePerson) {
			t.Fatalf("synci/account.%s writers = %+v, want function-writable and not person-writable", pName, p)
		}
	}
}
