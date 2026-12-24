package engine

// WHAT READS A PRIVATE REPOSITORY is a GitHub token or a private SSH key, a
// deploy key of that repository (decision record 0374). Both are the same
// secret of an environment, under the same rules, and travel in one header.

import (
	"errors"
	"fmt"
	"strings"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/substrate"
)

const (
	checkoutHeader    = "X-Substrate-Checkout-Token"
	checkoutPinHeader = "X-Substrate-Checkout-Pin"
)

var (
	errKeyOldMachine = errors.New("the program of Substrate on this environment's machine is too old to read the repository with an SSH key. Ask the owner to look at the environment's page, which says how to update it")
	errKeyOldWorker  = errors.New("the worker of this environment is too old to read the repository with an SSH key. Ask the owner to update the worker and then to refresh its connection")
)

// checkoutCredential writes a stored credential as the value of its header and
// lists what must not be shown of it. Its error is for the owner.
func checkoutCredential(value string) (header string, secrets []string, err error) {
	header, err = machine.EncodeCheckout(value)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %w", substrate.ErrValidation, err)
	}
	return header, machine.CheckoutTexts(value, header), nil
}

func validCheckoutCredential(value string) bool {
	_, err := machine.EncodeCheckout(value)
	return err == nil
}

// takesCheckoutKey tells whether a connection's worker said that it can use a
// key. One that did not would refuse the call, in words that nobody
// understands.
func takesCheckoutKey(server *erow) bool {
	desc, _ := checkoutDescriptor(server)
	return desc[machine.CheckoutKeyMark] == true
}

// oldProgramFor is what the owner does about a machine whose program does not
// know keys.
func oldProgramFor(provider *erow) string {
	const what = "The SSH key for its repository was not sent, because Substrate's program on this machine is too old to use one. "
	if propString(provider, "connect") == connectSSH {
		return what + "The server updates the program by itself as soon as no command runs or waits there."
	}
	return what + "To update the program, run the install command on the machine again, without a token."
}

// unreadByOldProgram tells whether an environment failed for want of the key
// that its machine's program does not know. The program's own words then ask
// for something that the owner has already.
func unreadByOldProgram(status machine.Status) bool {
	return status.State == machine.StateFailed && strings.HasPrefix(status.Detail, "The repository cannot be read")
}
