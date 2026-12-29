package nodeauth

import (
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/delegation"
)

// Story 11.13: a joined machine holds an API token to the scope the home answers.
func TestATokensScopeReachesTheMachine(t *testing.T) {
	p := toPrincipal(&delegation.IntrospectAnswer{Source: "pat",
		Principal: delegation.Principal{UserID: "u1", TokenScope: "read", Libraries: []string{"l1"}}})
	if p.TokenScope != "read" || p.IsAdmin || p.AccessAllLibraries || !p.MintsNoCredential() {
		t.Errorf("%+v", p)
	}
}
