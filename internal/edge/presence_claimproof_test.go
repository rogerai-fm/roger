package edge

// features/edge/claim_answer_proof.feature, section 3 (THE PROMISE): the presence answer over the
// authority's TLS listener says this Edge sends claim proofs; over the plain listener it does not, so
// a forged plain answer cannot switch a device's checks on or off.

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func presentOver(t *testing.T, overTLS bool) *httptest.ResponseRecorder {
	t.Helper()
	f, a, priv, id, certPEM := presenceFixture(t)
	p := validPresence(id, certPEM)
	signPresence(&p, priv)
	body, _ := json.Marshal(p)
	r := httptest.NewRequest(http.MethodPost, PresencePath, strings.NewReader(string(body)))
	if overTLS {
		r.TLS = &tls.ConnectionState{HandshakeComplete: true}
	}
	w := httptest.NewRecorder()
	PresenceHandler(f, a, time.Now).ServeHTTP(w, r)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	return w
}

// Scenario: the presence answer over TLS says proofs are sent.
func TestThePresenceAnswerOverTLSSaysClaimProofsAreSent(t *testing.T) {
	require.JSONEq(t, `{"ok":true,"claim_proof":true}`, presentOver(t, true).Body.String())
}

// Scenario: the plain listener does not make the promise.
func TestThePlainPresenceAnswerMakesNoPromise(t *testing.T) {
	w := presentOver(t, false)
	require.JSONEq(t, `{"ok":true}`, w.Body.String())
	require.NotContains(t, w.Body.String(), "claim_proof")
}
