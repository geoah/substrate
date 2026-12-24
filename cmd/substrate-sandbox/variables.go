package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/machine"
)

// The variables of an environment come with each call that runs commands. The
// worker holds them in memory for that call and its background work, gives
// them to the commands and takes the secret ones out of what these print.

// variables are those of one call. A nil one has none.
type variables struct {
	list []machine.Variable
	// secrets are what must not be printed, the longest first.
	secrets []secretText
}

// secretText is one way in which the secret value of a variable is printed.
type secretText struct {
	name string
	text []byte
}

func newVariables(list []machine.Variable) *variables {
	v := &variables{list: list}
	for _, one := range list {
		for _, text := range one.SecretTexts() {
			v.secrets = append(v.secrets, secretText{one.Name, []byte(text)})
		}
	}
	slices.SortStableFunc(v.secrets, func(a, b secretText) int { return cmp.Compare(len(b.text), len(a.text)) })
	return v
}

type variablesKey struct{}

func withVariables(ctx context.Context, v *variables) context.Context {
	return context.WithValue(ctx, variablesKey{}, v)
}

func variablesFrom(ctx context.Context) *variables {
	v, _ := ctx.Value(variablesKey{}).(*variables)
	return v
}

// secret tells whether one of them is a secret.
func (v *variables) secret() bool {
	return v != nil && slices.ContainsFunc(v.list, func(one machine.Variable) bool { return one.Secret })
}

// env lists the variables for a program that is to have them.
func (v *variables) env() []string {
	if v == nil {
		return nil
	}
	env := make([]string, 0, len(v.list))
	for _, one := range v.list {
		env = append(env, one.Name+"="+one.Value)
	}
	return env
}

// assignments is shell text that sets the variables.
func (v *variables) assignments() string {
	var out strings.Builder
	for _, one := range v.list {
		out.WriteString(one.Name + "='" + strings.ReplaceAll(one.Value, "'", `'\''`) + "'\n")
	}
	return out.String()
}

// redact puts the names of secret variables in the place of their values.
func (v *variables) redact(text string) string {
	if v == nil || len(v.secrets) == 0 {
		return text
	}
	var out bytes.Buffer
	w := v.writer(&out)
	_, _ = io.WriteString(w, text)
	w.flush()
	return out.String()
}

// redactError keeps an error that holds no secret as it is.
func (v *variables) redactError(err error) error {
	if err == nil {
		return nil
	}
	if text := err.Error(); v.redact(text) != text {
		return errors.New(v.redact(text))
	}
	return err
}

// writer redacts what is written before it reaches to. A secret can come in
// several writes, so the end of one waits for the next, or for flush.
func (v *variables) writer(to io.Writer) *redactingWriter {
	w := &redactingWriter{to: to}
	if v != nil {
		w.secrets = v.secrets
	}
	for _, s := range w.secrets {
		w.starts[s.text[0]] = true
	}
	return w
}

type redactingWriter struct {
	to      io.Writer
	secrets []secretText
	starts  [256]bool
	held    []byte
}

func (w *redactingWriter) Write(p []byte) (int, error) {
	if len(w.secrets) == 0 {
		return w.to.Write(p)
	}
	w.held = append(w.held, p...)
	return len(p), w.pass(false)
}

func (w *redactingWriter) flush() {
	_ = w.pass(true)
}

// pass writes what is held, up to where a secret may have begun.
func (w *redactingWriter) pass(end bool) error {
	var out []byte
	at := 0
scan:
	for at < len(w.held) {
		rest := w.held[at:]
		if w.starts[rest[0]] {
			for _, s := range w.secrets {
				if bytes.HasPrefix(rest, s.text) {
					out = append(out, "["+s.name+"]"...)
					at += len(s.text)
					continue scan
				}
				if !end && bytes.HasPrefix(s.text, rest) {
					break scan
				}
			}
		}
		out = append(out, rest[0])
		at++
	}
	w.held = append(w.held[:0], w.held[at:]...)
	if len(out) == 0 {
		return nil
	}
	_, err := w.to.Write(out)
	return err
}

// in names the variable whose secret value text holds.
func (v *variables) in(text []byte) string {
	if v != nil {
		for _, s := range v.secrets {
			if bytes.Contains(text, s.text) {
				return s.name
			}
		}
	}
	return ""
}

// keepOut refuses files that would carry a secret away. What the base has, a
// value in a file or a path, is no secret of this draft.
func (v *variables) keepOut(files, before agentgithub.Files) error {
	if v == nil {
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if _, had := before[name]; had {
			// The base shows this name already.
		} else if secret := v.in([]byte(name)); secret != "" {
			return fmt.Errorf("the name of the file %s holds the secret value of %s. Rename it: the value must not leave with the draft", v.redact(plainName(name)), secret)
		}
		for _, s := range v.secrets {
			if bytes.Contains(files[name].Data, s.text) && !bytes.Contains(before[name].Data, s.text) {
				return fmt.Errorf("%s holds the secret value of %s. Take it out: the value must not leave with the draft", v.redact(plainName(name)), s.name)
			}
		}
	}
	return nil
}

// takesVariables tells whether this worker's commands can have an
// environment's variables. An actor's guest has no way for them yet.
func (p project) takesVariables() bool {
	return p.binding != "" && p.Worktree != nil && p.Worktree.Actor == nil
}

// variableTools are the calls that variables may accompany. A publication runs
// no command and needs them to find a secret in the draft.
var variableTools = []string{"workspace_exec", "workspace_check", "workspace_publish"}

func (p project) variablesCall(body []byte) bool {
	var msg struct {
		Method string `json:"method"`
		Params struct {
			Name string `json:"name"`
		} `json:"params"`
	}
	return p.takesVariables() && json.Unmarshal(body, &msg) == nil && msg.Method == "tools/call" && slices.Contains(variableTools, msg.Params.Name)
}

// variablesShell runs the command $1 with the variables that stdin assigns.
// Docker keeps the environment of a container where anybody who may inspect it
// can read it, so that is no way for them.
const variablesShell = `set -a
eval "$(cat)"
set +a
exec /bin/sh -ec "$1" < /dev/null`
