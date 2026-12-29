// Package addresstest says where Plotgres is in tests.
package addresstest

import (
	"os"

	"github.com/Sealos/plotgres/internal/address"
)

// At is where people open Plotgres on this host. It is below the path in PLOTGRES_TEST_PATH, so that the same tests can run
// there. Without that variable, it is the root of the host.
func At(origin string) address.Public {
	return address.MustParse(origin + os.Getenv("PLOTGRES_TEST_PATH"))
}
