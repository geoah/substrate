package machine

import (
	"encoding/base64"
	"reflect"
	"strings"
	"testing"
)

func TestVariablesTravel(t *testing.T) {
	want := []Variable{
		{Name: "PATH", Value: "/opt/tools/bin:/usr/bin"},
		{Name: "EMPTY"},
		{Name: "DOCKER_PASSWORD", Value: "p<&>\"\\ word\nnext line é", Secret: true},
	}
	header, err := EncodeVariables(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeVariables(header)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("variables = %v, %v", got, err)
	}
}

func TestVariablesKeepTheirLimits(t *testing.T) {
	many := make([]Variable, MaxVariables+1)
	for i := range many {
		many[i].Name = "V" + strings.Repeat("x", i)
	}
	if err := CheckVariables(many[:MaxVariables]); err != nil {
		t.Fatal(err)
	}
	for name, variables := range map[string][]Variable{
		"too many":     many,
		"too large":    {{Name: "BIG", Value: strings.Repeat("x", MaxVariablesBytes)}},
		"twice":        {{Name: "ONE", Value: "1"}, {Name: "ONE", Value: "2"}},
		"a NUL":        {{Name: "ONE", Value: "hidden\x00"}},
		"not UTF-8":    {{Name: "ONE", Value: "hidden\xff"}},
		"short secret": {{Name: "ONE", Value: "  abc\n", Secret: true}},
		"no name":      {{Value: "hidden"}},
		"bad name":     {{Name: "A=B", Value: "hidden"}},
		"home":         {{Name: "HOME", Value: "hidden"}},
		"the shell's":  {{Name: "UID", Value: "hidden"}},
		"getopts'":     {{Name: "OPTIND", Value: "hidden"}},
		"the worker's": {{Name: "SUBSTRATE_VARIABLE_1", Value: "hidden"}},
		"a word":       {{Name: "ONE", Value: "hiddenhiddenhid", Secret: true}},
	} {
		if _, err := EncodeVariables(variables); err == nil || strings.Contains(err.Error(), "hidden") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestSecretTexts(t *testing.T) {
	for _, value := range []string{"kettle-9", "abcdefghijklmnop"} {
		if err := CheckVariables([]Variable{{Name: "ONE", Value: value, Secret: true}}); err != nil {
			t.Errorf("%s: %v", value, err)
		}
	}
	key := strings.Repeat("Ab3/", 6)
	v := Variable{Name: "FILE", Value: "NODE_ENV=production\n" + key + "\n", Secret: true}
	got := v.SecretTexts()
	if want := []string{`NODE_ENV=production\n` + key, "NODE_ENV=production\n" + key, key}; !reflect.DeepEqual(got, want) {
		t.Fatalf("texts = %q", got)
	}
	if v.Secret = false; v.SecretTexts() != nil {
		t.Fatal("a plain value is a secret")
	}
}

func TestDecodeVariablesIsStrict(t *testing.T) {
	encode := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	for name, header := range map[string]string{
		"empty":         "",
		"not base64":    "hidden!",
		"a line break":  encode(`[{"name":"A","value":"hidden"}]`) + "\n",
		"loose bits":    "W119",
		"no variables":  encode(`[]`),
		"an object":     encode(`{"name":"A","value":"hidden"}`),
		"unknown field": encode(`[{"name":"A","value":"hidden","from":"x"}]`),
		"other case":    encode(`[{"Name":"A","value":"hidden"}]`),
		"trailing data": encode(`[{"name":"A","value":"hidden"}] []`),
		"not UTF-8":     encode("[{\"name\":\"A\",\"value\":\"hidden\xff\"}]"),
		"reserved":      encode(`[{"name":"PWD","value":"hidden"}]`),
		"too long":      encode(`[{"name":"A","value":"` + strings.Repeat("x", MaxVariablesBytes) + `"}]`),
	} {
		if got, err := DecodeVariables(header); err == nil || strings.Contains(err.Error(), "hidden") {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}
