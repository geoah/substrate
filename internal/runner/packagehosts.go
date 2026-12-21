package runner

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
)

// PackageHostsVar is the operator's list of hosts that functions' packages may
// be installed from. Unset, a script block may name any public host.
const PackageHostsVar = "SUBSTRATE_PYTHON_PACKAGE_HOSTS"

// pypiHosts are the hosts uv asks when a script block names no package source:
// PyPI's index, and where that index's files are.
var pypiHosts = []string{"pypi.org", "files.pythonhosted.org"}

// packageHosts reads PackageHostsVar. Set to nothing usable it still
// restricts: a list that names no host must not read as every host.
func packageHosts() (hosts []string, restricted bool) {
	raw := os.Getenv(PackageHostsVar)
	for host := range strings.SplitSeq(raw, ",") {
		if host = strings.TrimSpace(host); host != "" {
			hosts = append(hosts, host)
		}
	}
	return hosts, strings.TrimSpace(raw) != ""
}

// packageHostsUnenforceable answers why a restricted install may not run on
// this host, or nil when it may.
func (r *Runner) packageHostsUnenforceable() error {
	if err := r.sandbox.EgressConfinable(true); err != nil {
		return fmt.Errorf("runner: %s is set and cannot be held here: %w", PackageHostsVar, err)
	}
	return nil
}

// ErrPackageHosts is a failed install under PackageHostsVar's restriction.
var ErrPackageHosts = errors.New("only the hosts in " + PackageHostsVar + " may supply packages")

// blockURL finds each scheme and authority written in a script block.
var blockURL = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*)://([^\s"'/\\?#]*)`)

// OtherPackageHosts lists the hosts besides PyPI's that a body's script block
// names, in order and once each, or "local files" for a file URL. It reads the
// text and contacts nothing, so it finds who a restriction would affect; what
// holds the restriction is the host proxy, which sees where uv goes whatever
// the block looks like. Only the host is returned: a URL may hold a
// credential.
func OtherPackageHosts(source string) []string {
	block, ok := pep723Block(source)
	if !ok {
		return nil
	}
	var out []string
	for _, m := range blockURL.FindAllStringSubmatch(block, -1) {
		host := strings.ToLower(m[2][strings.LastIndex(m[2], "@")+1:])
		if !strings.HasPrefix(host, "[") {
			host, _, _ = strings.Cut(host, ":")
		}
		if host == "" || strings.EqualFold(m[1], "file") {
			host = "local files"
		}
		if !slices.Contains(pypiHosts, host) && !slices.Contains(out, host) {
			out = append(out, host)
		}
	}
	return out
}
