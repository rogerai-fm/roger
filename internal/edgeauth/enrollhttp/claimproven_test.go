package enrollhttp_test

// ClaimProven (features/edge/claim_answer_proof.feature, section 2) over a real listener: a good
// answer is accepted, an answer checked against another Edge's root is refused with no certificate,
// and a refusal from the authority comes back as it does from Claim.

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/edgeauth"
	"rogerai.fm/roger/v7/internal/edgeauth/enrollhttp"
)

func TestClaimProvenAcceptsAnAnswerMadeForThisRequest(t *testing.T) {
	local, url, _ := rig(t)
	pub, priv := adoptedPhone(t, local)
	resp, err := enrollhttp.ClaimProven(context.Background(), url, claimFor(pub, priv, time.Now()), local.Authority().Root())
	require.NoError(t, err)
	require.Equal(t, edgeauth.NodeID(pub), resp.NodeID)
	require.NotEmpty(t, resp.ClaimProof)
}

func TestClaimProvenRefusesAnAnswerItsRootDidNotSign(t *testing.T) {
	local, url, _ := rig(t)
	pub, priv := adoptedPhone(t, local)
	other, err := edgeauth.Designate(t.TempDir(), "barn")
	require.NoError(t, err)
	resp, err := enrollhttp.ClaimProven(context.Background(), url, claimFor(pub, priv, time.Now()), other.Authority().Root())
	require.ErrorIs(t, err, edgeauth.ErrClaimNotForRequest)
	require.Equal(t, edgeauth.Response{}, resp, "no certificate is returned")
}

func TestClaimProvenPassesTheAuthoritysRefusalThrough(t *testing.T) {
	local, url, _ := rig(t)
	pub, priv := adoptedPhone(t, local)
	_, err := enrollhttp.Claim(context.Background(), url, claimFor(pub, priv, time.Now()))
	require.NoError(t, err)
	resp, err := enrollhttp.ClaimProven(context.Background(), url, claimFor(pub, priv, time.Now()), local.Authority().Root())
	require.Error(t, err)
	require.Contains(t, err.Error(), edgeauth.ErrNotAdopted.Error(), "the grant is spent: the authority's refusal, as Claim gives it")
	require.Equal(t, edgeauth.Response{}, resp)
}
