package edgeauth_test

// features/edge/claim_answer_proof.feature, sections 1, 2 and 4: every claim answer carries the Edge
// root's signature over the request's nonce, the node id, the account and the certificate's hash; the
// reference claim client refuses an answer that fails once it is told proofs are sent; older devices
// and every refusal are unchanged.

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/edgeauth"
	"rogerai.fm/roger/v7/internal/edgeauth/enrollhttp"
)

func certSHA(t *testing.T, certPEM string) string {
	t.Helper()
	leaf, err := edgeauth.DecodeCert(certPEM)
	require.NoError(t, err)
	sum := sha256.Sum256(leaf.Raw)
	return hex.EncodeToString(sum[:])
}

// verifyUnder checks a hex DER ECDSA proof over input under pub, the way a phone does.
func verifyUnder(pub any, input []byte, proofHex string) bool {
	k, ok := pub.(*ecdsa.PublicKey)
	if !ok {
		return false
	}
	sig, err := hex.DecodeString(proofHex)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(input)
	return ecdsa.VerifyASN1(k, sum[:], sig)
}

// readmitted is a phone that was a member, was forgotten, and has been readmitted: it holds the root.
func readmitted(t *testing.T) (*edgeauth.Local, ed25519.PublicKey, ed25519.PrivateKey, string) {
	t.Helper()
	local, pub, priv, id := claimFixture(t)
	require.NoError(t, local.GrantClaim(id, "gentle-ibex-14"))
	_, err := local.Claim(signedClaim(t, pub, priv, time.Now()), time.Now())
	require.NoError(t, err)
	_, err = local.Revoke(id)
	require.NoError(t, err)
	_, err = local.ReAdmit(id, "gentle-ibex-14")
	require.NoError(t, err)
	return local, pub, priv, id
}

// --- 1. THE PROOF --------------------------------------------------------------------------------

// Scenario: a claim answer carries a root signature over the request's nonce.
func TestAClaimAnswerCarriesARootSignatureOverTheNonce(t *testing.T) {
	local, pub, priv, id := readmitted(t)
	req := signedClaim(t, pub, priv, time.Now())
	resp, err := local.Claim(req, time.Now())
	require.NoError(t, err)
	require.NotEmpty(t, resp.ClaimProof)
	input := []byte(strings.Join([]string{"rogerai-edge-claim-answer/v1", req.Nonce, id, resp.Account, certSHA(t, resp.Cert)}, "\n"))
	require.True(t, verifyUnder(local.Authority().Root().PublicKey, input, resp.ClaimProof),
		"claim_proof verifies under the Edge root over the nonce, node id, account and certificate hash")
	require.Equal(t, input, edgeauth.ClaimAnswerInput(req.Nonce, id, resp.Account, mustDER(t, resp.Cert)))
}

func mustDER(t *testing.T, certPEM string) []byte {
	t.Helper()
	leaf, err := edgeauth.DecodeCert(certPEM)
	require.NoError(t, err)
	return leaf.Raw
}

// Scenario: a first claim, before the device holds a root, carries the proof too.
func TestAFirstClaimCarriesTheProofToo(t *testing.T) {
	local, pub, priv, id := claimFixture(t)
	require.NoError(t, local.GrantClaim(id, "pixel-8"))
	req := signedClaim(t, pub, priv, time.Now())
	resp, err := local.Claim(req, time.Now())
	require.NoError(t, err)
	require.NotEmpty(t, resp.ClaimProof, "the answer carries claim_proof")
	root, err := edgeauth.DecodeCert(resp.Root)
	require.NoError(t, err)
	input := []byte(strings.Join([]string{"rogerai-edge-claim-answer/v1", req.Nonce, id, resp.Account, certSHA(t, resp.Cert)}, "\n"))
	require.True(t, verifyUnder(root.PublicKey, input, resp.ClaimProof), "it verifies under the root in the same answer")
	require.NoError(t, edgeauth.VerifyClaimProof(resp, req.Nonce, root))
}

type claimVectors struct {
	Domain     string `json:"domain"`
	RootPEM    string `json:"root_pem"`
	CertDERHex string `json:"cert_der_hex"`
	CertSHA256 string `json:"cert_sha256"`
	Vectors    []struct {
		Name     string `json:"name"`
		Nonce    string `json:"nonce"`
		NodeID   string `json:"node_id"`
		Account  string `json:"account"`
		InputHex string `json:"input_hex"`
		ProofHex string `json:"proof_hex"`
	} `json:"vectors"`
	NotRootProofHex string `json:"not_root_proof_hex"`
}

// Scenario: the proof fits a golden vector the apps can test against.
func TestTheClaimProofFitsTheGoldenVectors(t *testing.T) {
	b, err := os.ReadFile("testdata/claim_proof_vectors.json")
	require.NoError(t, err)
	var v claimVectors
	require.NoError(t, json.Unmarshal(b, &v))
	require.Equal(t, "rogerai-edge-claim-answer/v1", v.Domain)
	root, err := edgeauth.DecodeCert(v.RootPEM)
	require.NoError(t, err)
	der, err := hex.DecodeString(v.CertDERHex)
	require.NoError(t, err)
	sum := sha256.Sum256(der)
	require.Equal(t, v.CertSHA256, hex.EncodeToString(sum[:]))
	certPEM := edgeauth.EncodeCert(mustParse(t, der))
	require.Len(t, v.Vectors, 3)
	for _, vec := range v.Vectors {
		want, err := hex.DecodeString(vec.InputHex)
		require.NoError(t, err)
		require.Equal(t, want, edgeauth.ClaimAnswerInput(vec.Nonce, vec.NodeID, vec.Account, der), "%s: the signed input, byte for byte", vec.Name)
		resp := edgeauth.Response{NodeID: vec.NodeID, Account: vec.Account, Cert: certPEM, ClaimProof: vec.ProofHex}
		require.NoError(t, edgeauth.VerifyClaimProof(resp, vec.Nonce, root), "%s: the vector's signature verifies under its root", vec.Name)
	}
	second := v.Vectors[1]
	bad := edgeauth.Response{NodeID: second.NodeID, Account: second.Account, Cert: certPEM, ClaimProof: v.NotRootProofHex}
	require.ErrorIs(t, edgeauth.VerifyClaimProof(bad, second.Nonce, root), edgeauth.ErrClaimNotForRequest)
}

func mustParse(t *testing.T, der []byte) *x509.Certificate {
	t.Helper()
	c, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	return c
}

// Scenario: the proof is made with the root key and nothing else.
func TestTheClaimProofIsMadeWithTheRootKeyAndNothingElse(t *testing.T) {
	local, pub, priv, id := claimFixture(t)
	require.NoError(t, local.GrantClaim(id, "pixel-8"))
	req := signedClaim(t, pub, priv, time.Now())
	resp, err := local.Claim(req, time.Now())
	require.NoError(t, err)
	input := edgeauth.ClaimAnswerInput(req.Nonce, id, resp.Account, mustDER(t, resp.Cert))
	require.True(t, verifyUnder(local.Authority().Root().PublicKey, input, resp.ClaimProof), "signed by the key whose certificate is the Edge root")
	// The other keys the authority holds: the server certificate's key for its TLS listener, and the
	// certificates it issued (Ed25519, not the root's kind at all).
	server, _, err := local.Authority().IssueServer("n_3f9a1c2b7d4e5f60a1b2c3d4e5f60718293a4b5c6d7e8f90", []net.IP{net.ParseIP("127.0.0.1")}, time.Hour)
	require.NoError(t, err)
	require.False(t, verifyUnder(server.PublicKey, input, resp.ClaimProof), "the server certificate's key does not verify it")
	leaf, err := edgeauth.DecodeCert(resp.Cert)
	require.NoError(t, err)
	require.False(t, verifyUnder(leaf.PublicKey, input, resp.ClaimProof), "the issued certificate's key does not verify it")
	stranger, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.False(t, verifyUnder(&stranger.PublicKey, input, resp.ClaimProof))
}

// --- 2. THE CHECK A DEVICE MAKES -----------------------------------------------------------------

// claimServer is the real claim endpoint over local, with a hook to rewrite the answer in flight.
func claimServer(t *testing.T, local *edgeauth.Local, rewrite func(*edgeauth.Response)) *httptest.Server {
	t.Helper()
	real := enrollhttp.Handler(local)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		real.ServeHTTP(rec, r)
		if rec.Code != http.StatusOK || rewrite == nil {
			for k, v := range rec.Header() {
				w.Header()[k] = v
			}
			w.WriteHeader(rec.Code)
			_, _ = w.Write(rec.Body.Bytes())
			return
		}
		var resp edgeauth.Response
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		rewrite(&resp)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// Scenario Outline: the reference claim client refuses an answer that fails, once proofs are required.
func TestTheReferenceClaimClientRefusesAnAnswerThatFails(t *testing.T) {
	otherKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	signWith := func(k *ecdsa.PrivateKey, input []byte) string {
		sum := sha256.Sum256(input)
		sig, err := ecdsa.SignASN1(rand.Reader, k, sum[:])
		require.NoError(t, err)
		return hex.EncodeToString(sig)
	}
	for _, tc := range []struct {
		how     string
		rewrite func(t *testing.T, local *edgeauth.Local, r *edgeauth.Response)
	}{
		{"with no claim_proof", func(t *testing.T, _ *edgeauth.Local, r *edgeauth.Response) { r.ClaimProof = "" }},
		{"with a proof over another nonce (a recorded answer)", func(t *testing.T, l *edgeauth.Local, r *edgeauth.Response) {
			r.ClaimProof = signWith(rootKey(t, l), edgeauth.ClaimAnswerInput(strings.Repeat("ab", 16), r.NodeID, r.Account, mustDER(t, r.Cert)))
		}},
		{"with a proof over another certificate", func(t *testing.T, l *edgeauth.Local, r *edgeauth.Response) {
			r.ClaimProof = signWith(rootKey(t, l), edgeauth.ClaimAnswerInput(nonceOf(r), r.NodeID, r.Account, []byte("another certificate")))
		}},
		{"with a proof over another node id", func(t *testing.T, l *edgeauth.Local, r *edgeauth.Response) {
			r.ClaimProof = signWith(rootKey(t, l), edgeauth.ClaimAnswerInput(nonceOf(r), "n_other", r.Account, mustDER(t, r.Cert)))
		}},
		{"with a proof over another account", func(t *testing.T, l *edgeauth.Local, r *edgeauth.Response) {
			r.ClaimProof = signWith(rootKey(t, l), edgeauth.ClaimAnswerInput(nonceOf(r), r.NodeID, "someone-else", mustDER(t, r.Cert)))
		}},
		{"with a proof signed by a key that is not the root", func(t *testing.T, _ *edgeauth.Local, r *edgeauth.Response) {
			r.ClaimProof = signWith(otherKey, edgeauth.ClaimAnswerInput(nonceOf(r), r.NodeID, r.Account, mustDER(t, r.Cert)))
		}},
		// Review 2026-12-02: a whole answer, rightly signed, but for ANOTHER adopted node that reused this
		// request's nonce. Its proof holds for what it says; it was still not made for this request.
		{"for another node, whole and signed over this nonce", func(t *testing.T, l *edgeauth.Local, r *edgeauth.Response) {
			otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
			other := edgeauth.NodeID(otherPub)
			leaf, err := l.Authority().Issue(other, otherPub)
			require.NoError(t, err)
			r.NodeID, r.Cert = other, edgeauth.EncodeCert(leaf)
			r.ClaimProof = signWith(rootKey(t, l), edgeauth.ClaimAnswerInput(nonceOf(r), other, r.Account, leaf.Raw))
		}},
		{"with a certificate for another key, signed over this node id and nonce", func(t *testing.T, l *edgeauth.Local, r *edgeauth.Response) {
			otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
			leaf, err := l.Authority().Issue(r.NodeID, otherPub)
			require.NoError(t, err)
			r.Cert = edgeauth.EncodeCert(leaf)
			r.ClaimProof = signWith(rootKey(t, l), edgeauth.ClaimAnswerInput(nonceOf(r), r.NodeID, r.Account, leaf.Raw))
		}},
		{"with a proof that is not hex", func(t *testing.T, _ *edgeauth.Local, r *edgeauth.Response) { r.ClaimProof = "not hex at all" }},
		{"with a proof that is not a signature", func(t *testing.T, _ *edgeauth.Local, r *edgeauth.Response) { r.ClaimProof = "00ff00ff" }},
	} {
		t.Run(tc.how, func(t *testing.T) {
			local, pub, priv, _ := readmitted(t)
			req := signedClaim(t, pub, priv, time.Now())
			lastNonce = req.Nonce
			srv := claimServer(t, local, func(r *edgeauth.Response) { tc.rewrite(t, local, r) })
			resp, err := enrollhttp.ClaimProven(context.Background(), srv.URL, req, local.Authority().Root())
			require.ErrorIs(t, err, edgeauth.ErrClaimNotForRequest, tc.how)
			require.Equal(t, "that answer was not made for this request", edgeauth.ErrClaimNotForRequest.Error())
			require.Empty(t, resp.Cert, "the client returns no certificate")
		})
	}
}

// lastNonce is the nonce of the claim in flight, which the rewrites above sign over where the case
// keeps the nonce and changes something else.
var lastNonce string

func nonceOf(*edgeauth.Response) string { return lastNonce }

func rootKey(t *testing.T, l *edgeauth.Local) *ecdsa.PrivateKey {
	t.Helper()
	k, ok := l.Authority().RootKey().(*ecdsa.PrivateKey)
	require.True(t, ok, "the Edge root is ECDSA P-256")
	return k
}

// The client accepts a good answer when proofs are required: the outline above refuses for the
// reason it names, not for everything.
func TestTheReferenceClaimClientAcceptsAGoodProvenAnswer(t *testing.T) {
	local, pub, priv, id := readmitted(t)
	srv := claimServer(t, local, nil)
	resp, err := enrollhttp.ClaimProven(context.Background(), srv.URL, signedClaim(t, pub, priv, time.Now()), local.Authority().Root())
	require.NoError(t, err)
	require.Equal(t, id, resp.NodeID)
	require.Contains(t, resp.Cert, "BEGIN CERTIFICATE")
}

// Scenario: the reference claim client accepts an older Edge's answer when proofs are not required.
func TestTheReferenceClaimClientAcceptsAnOlderEdgesAnswer(t *testing.T) {
	local, pub, priv, id := readmitted(t)
	srv := claimServer(t, local, func(r *edgeauth.Response) { r.ClaimProof = "" })
	resp, err := enrollhttp.Claim(context.Background(), srv.URL, signedClaim(t, pub, priv, time.Now()))
	require.NoError(t, err, "not told proofs are sent: the checks it makes today")
	require.Equal(t, id, resp.NodeID)
	require.Contains(t, resp.Cert, "BEGIN CERTIFICATE")
}

// --- 4. NOTHING ELSE CHANGES ---------------------------------------------------------------------

// Scenario: an older device that does not know the field still claims.
func TestAnOlderDeviceThatDoesNotKnowTheFieldStillClaims(t *testing.T) {
	local, pub, priv, id := readmitted(t)
	srv := claimServer(t, local, nil)
	req := signedClaim(t, pub, priv, time.Now())
	b, _ := json.Marshal(req)
	resp, err := http.Post(srv.URL+enrollhttp.ClaimPath, "application/json", strings.NewReader(string(b)))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	// The body an older device decodes: its four fields, with the new one beside them to ignore.
	var old struct {
		NodeID  string `json:"node_id"`
		Account string `json:"account"`
		Cert    string `json:"cert"`
		Root    string `json:"root"`
	}
	dec := json.NewDecoder(resp.Body)
	require.NoError(t, dec.Decode(&old))
	require.Equal(t, id, old.NodeID)
	require.Contains(t, old.Cert, "BEGIN CERTIFICATE")
	require.Contains(t, old.Root, "BEGIN CERTIFICATE")
}

// Scenario: every claim refusal is unchanged, and none carries a claim_proof. The four refusals of
// claim.feature, each answered 403 with exactly the authority's own reason, as before this change.
func TestEveryClaimRefusalIsUnchangedAndCarriesNoProof(t *testing.T) {
	_, pub, priv, id := claimFixture(t)
	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	for _, tc := range []struct {
		name  string
		adopt bool
		make  func() edgeauth.ClaimRequest
		is    error
	}{
		{"a node the owner did not adopt", false, func() edgeauth.ClaimRequest { return signedClaim(t, pub, priv, time.Now()) }, edgeauth.ErrNotAdopted},
		{"a node id that does not match its node key", true, func() edgeauth.ClaimRequest {
			c := edgeauth.NewClaimRequest("pixel-8", "mobile", pub, time.Now())
			c.Sign(otherPriv)
			return c
		}, edgeauth.ErrBadSignature},
		{"a bad or missing signature", true, func() edgeauth.ClaimRequest {
			c := signedClaim(t, pub, priv, time.Now())
			c.Sig = ""
			return c
		}, edgeauth.ErrBadSignature},
		{"a stale claim", true, func() edgeauth.ClaimRequest { return signedClaim(t, pub, priv, time.Now().Add(-time.Hour)) }, edgeauth.ErrStaleRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			local, _ := edgeauth.Designate(t.TempDir(), "hub")
			if tc.adopt {
				require.NoError(t, local.GrantClaim(id, "pixel-8"))
			}
			req := tc.make()
			_, direct := local.Claim(req, time.Now())
			require.ErrorIs(t, direct, tc.is, "the refusal is the one claim.feature names")
			srv := claimServer(t, local, nil)
			b, _ := json.Marshal(req)
			resp, err := http.Post(srv.URL+enrollhttp.ClaimPath, "application/json", strings.NewReader(string(b)))
			require.NoError(t, err)
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			require.Equal(t, http.StatusForbidden, resp.StatusCode)
			require.Equal(t, direct.Error()+"\n", string(body), "answered exactly as before")
			require.NotContains(t, string(body), "claim_proof")
		})
	}
}
