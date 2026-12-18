//go:build !linux

package workerlimits

import "errors"

// Check refuses platforms without Linux resource isolation.
func Check() error {
	return errors.New("isolated function workers require Linux")
}
