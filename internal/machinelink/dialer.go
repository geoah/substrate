package machinelink

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/geoah/substrate/internal/machine"
)

// signInLimit is how long a machine may take until it has said what it is.
// Tests shorten it.
var signInLimit = time.Minute

// Dialer opens Links over SSH. dial makes the connections and has the server's
// rules about where it may connect. The caller's ctx leaves time to upload the
// agent. A machine that has not even told its system gets no more than
// signInLimit of it.
func Dialer(dial func(ctx context.Context, network, address string) (net.Conn, error), programs Programs) machine.Dialer {
	return func(ctx context.Context, to machine.SSH) (machine.Link, error) {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		limit := time.AfterFunc(signInLimit, cancel)
		defer limit.Stop()
		link, err := Open(ctx, SSHConfig{
			Host: to.Host, Port: to.Port, User: to.User, PrivateKey: []byte(to.Key), HostKey: to.HostKey, Dial: dial,
		}, to.Agent, func(goos, goarch string) (machine.Program, error) {
			limit.Stop()
			return programs(goos, goarch)
		})
		if unknown := new(HostKeyError); errors.As(err, &unknown) {
			return nil, &machine.HostKeyError{Offered: unknown.Offered}
		}
		if err != nil {
			return nil, err
		}
		return link, nil
	}
}
