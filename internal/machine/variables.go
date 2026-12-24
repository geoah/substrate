package machine

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/strictjson"
)

const (
	// MaxVariables is how many variables an environment can have.
	MaxVariables = 64
	// MaxVariablesBytes limits them together, as the JSON that is sent.
	MaxVariablesBytes = 32 << 10
	// minSecret is how many characters a secret value has at least, and
	// minSecretWord how many when all are letters. A shorter one is likely to
	// stand in ordinary text, which would be hidden and refused with it.
	minSecret     = 8
	minSecretWord = 16
)

var variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

// workerVariables are set for every command by the worker, its container or
// the shell, which would ignore a value from outside.
var workerVariables = []string{
	"HOME", "PWD", "OLDPWD", "USER", "LOGNAME", "SHELL", "TMPDIR",
	"_", "IFS", "OPTIND", "PPID", "UID", "EUID", "SHELLOPTS", "BASHOPTS", "BASH_VERSINFO",
}

// workerPrefix begins the names that the worker uses for itself.
const workerPrefix = "SUBSTRATE_"

// CheckVariableName says why an environment cannot set a variable.
func CheckVariableName(name string) error {
	switch {
	case !variableName.MatchString(name):
		return errors.New("a variable's name starts with a letter or an underscore and has only letters, digits and underscores, 128 at most")
	case slices.Contains(workerVariables, name) || strings.HasPrefix(name, workerPrefix):
		return fmt.Errorf("%s is set by the sandbox itself", name)
	}
	return nil
}

// EncodeVariables writes variables as the value of VariablesHeader.
func EncodeVariables(variables []Variable) (string, error) {
	raw, err := checkVariables(variables)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}

// DecodeVariables reads the value of VariablesHeader. Its errors never repeat
// what was sent.
func DecodeVariables(header string) ([]Variable, error) {
	invalid := errors.New("the environment's variables cannot be read")
	if len(header) > base64.StdEncoding.EncodedLen(MaxVariablesBytes) || strings.ContainsAny(header, "\r\n") {
		return nil, invalid
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(header)
	if err != nil || !utf8.Valid(raw) {
		return nil, invalid
	}
	var variables []Variable
	if err := strictjson.DecodeBytes(raw, &variables, false); err != nil || len(variables) == 0 {
		return nil, invalid
	}
	if _, err := checkVariables(variables); err != nil {
		return nil, err
	}
	return variables, nil
}

// CheckVariables says why an environment cannot have these variables.
func CheckVariables(variables []Variable) error {
	_, err := checkVariables(variables)
	return err
}

// secretLine is how many characters a line of a value has at least to be a
// secret by itself, as the lines of a key are. A setting in the same file, such
// as NODE_ENV=production, is none.
const secretLine = 24

// canHide tells whether a value can be taken out of text without taking
// ordinary words with it.
func canHide(value string) bool {
	value = strings.TrimSpace(value)
	least := minSecret
	if !strings.ContainsFunc(value, func(r rune) bool { return !unicode.IsLetter(r) }) {
		least = minSecretWord
	}
	return utf8.RuneCountInString(value) >= least
}

// SecretTexts lists what must not be shown of a secret value, the longest
// first: the value, how JSON writes it, and its longer lines. It is empty for
// a value that is no secret.
func (v Variable) SecretTexts() []string {
	value := strings.TrimSpace(v.Value)
	if !v.Secret || value == "" {
		return nil
	}
	texts := []string{value}
	for _, escapeHTML := range []bool{false, true} {
		var quoted bytes.Buffer
		out := json.NewEncoder(&quoted)
		out.SetEscapeHTML(escapeHTML)
		if out.Encode(value) == nil {
			text := strings.TrimSpace(quoted.String())
			texts = append(texts, text[1:len(text)-1])
		}
	}
	if strings.Contains(value, "\n") {
		for line := range strings.Lines(value) {
			if line = strings.TrimSpace(line); utf8.RuneCountInString(line) >= secretLine && !strings.HasPrefix(line, "-----") {
				texts = append(texts, line)
			}
		}
	}
	slices.SortFunc(texts, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(b), len(a)), strings.Compare(a, b))
	})
	return slices.Compact(texts)
}

func checkVariables(variables []Variable) ([]byte, error) {
	if len(variables) > MaxVariables {
		return nil, fmt.Errorf("an environment has at most %d variables", MaxVariables)
	}
	seen := map[string]bool{}
	for _, v := range variables {
		if err := CheckVariableName(v.Name); err != nil {
			return nil, err
		}
		switch {
		case seen[v.Name]:
			return nil, fmt.Errorf("the variable %s is there twice", v.Name)
		case strings.ContainsRune(v.Value, 0) || !utf8.ValidString(v.Value):
			return nil, fmt.Errorf("the value of %s is not text", v.Name)
		case v.Secret && !canHide(v.Value):
			return nil, fmt.Errorf("the secret value of %s cannot be told from ordinary words, so it cannot be kept out of an answer. "+
				"Use a random one of %d characters or more, %d when it has only letters, or enter it as a plain value", v.Name, minSecret, minSecretWord)
		}
		seen[v.Name] = true
	}
	var raw bytes.Buffer
	out := json.NewEncoder(&raw)
	out.SetEscapeHTML(false)
	if err := out.Encode(variables); err != nil {
		return nil, errors.New("the environment's variables cannot be written")
	}
	encoded := bytes.TrimSpace(raw.Bytes())
	if len(encoded) > MaxVariablesBytes {
		return nil, fmt.Errorf("an environment's variables hold at most %d KiB together", MaxVariablesBytes>>10)
	}
	return encoded, nil
}
