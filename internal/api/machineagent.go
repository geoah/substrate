package api

import (
	_ "embed"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/geoah/substrate/internal/build"
	"github.com/geoah/substrate/internal/machine"
)

// The agent of a machine comes from the server that it will belong to
// (decision record 0367): a script that installs it, and its program for each
// system. A machine that has nothing yet asks for them, so they take no
// credential, and they hold nothing that is not public. They are outside /api,
// since no client but a shell reads them.

const (
	agentScriptRoute  = "/agent/install.sh"
	agentProgramRoute = "/agent/{system}/" + machine.ProgramName
	agentHashRoute    = agentProgramRoute + ".sha256"
)

//go:embed machineagent.sh
var agentScript string

// noAgentScript goes to a shell as well. With an error status curl would keep
// what it says to itself, and the shell would do nothing without a word.
const noAgentScript = `#!/bin/sh
echo "This server does not know its own address, so it cannot install the agent. Its operator has to set SUBSTRATE_PUBLIC_URL." >&2
exit 1
`

// inScript is what may stand between single quotes in the script and in a
// service file, for a server's address and a version.
var inScript = regexp.MustCompile(`^[A-Za-z0-9.:/\[\]_+-]+$`)

func (h *handler) getAgentScript(w http.ResponseWriter, r *http.Request) {
	hdr := w.Header()
	hdr.Set("Content-Type", "text/x-shellscript; charset=utf-8")
	hdr.Set("Cache-Control", cacheRevalidate)
	// The address is the configured one alone. A machine runs what this says
	// and sends its token there, so the Host of a request, which whoever made
	// the request chose, must not get into it.
	if !inScript.MatchString(h.publicURL) {
		_, _ = io.WriteString(w, noAgentScript)
		return
	}
	version := build.Version()
	if !inScript.MatchString(version) {
		version = ""
	}
	var programs []string
	for _, system := range h.agentPrograms.Systems() {
		goos, goarch, _ := strings.Cut(system, "-")
		program, err := h.agentPrograms.Program(goos, goarch)
		if err != nil {
			writeSubstrateError(w, r, err)
			return
		}
		programs = append(programs, system+"="+program.SHA256)
	}
	_, _ = strings.NewReplacer(
		"@SERVER@", h.publicURL, "@VERSION@", version, "@PROGRAMS@", strings.Join(programs, " "),
	).WriteString(w, agentScript)
}

func (h *handler) getAgentProgram(w http.ResponseWriter, r *http.Request) {
	program, ok := h.agentProgram(w, r)
	if !ok {
		return
	}
	body, err := program.Open()
	if err != nil {
		writeSubstrateError(w, r, err)
		return
	}
	defer func() { _ = body.Close() }()
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(blobTransferDeadline))
	hdr := w.Header()
	hdr.Set("Content-Type", "application/octet-stream")
	hdr.Set("Cache-Control", cacheRevalidate)
	hdr.Set("ETag", `"`+program.SHA256+`"`)
	http.ServeContent(w, r, "", time.Time{}, body)
}

func (h *handler) getAgentHash(w http.ResponseWriter, r *http.Request) {
	program, ok := h.agentProgram(w, r)
	if !ok {
		return
	}
	hdr := w.Header()
	hdr.Set("Content-Type", "text/plain; charset=utf-8")
	hdr.Set("Cache-Control", cacheRevalidate)
	// The form that sha256sum -c reads.
	_, _ = io.WriteString(w, program.SHA256+"  "+machine.ProgramName+"\n")
}

func (h *handler) agentProgram(w http.ResponseWriter, r *http.Request) (machine.Program, bool) {
	goos, goarch, _ := strings.Cut(chi.URLParam(r, "system"), "-")
	program, err := h.agentPrograms.Program(goos, goarch)
	var none *machine.NoProgramError
	switch {
	case errors.As(err, &none):
		writeError(w, http.StatusNotFound, codeNotFound, err.Error())
		return machine.Program{}, false
	case err != nil:
		writeSubstrateError(w, r, err)
		return machine.Program{}, false
	}
	return program, true
}
