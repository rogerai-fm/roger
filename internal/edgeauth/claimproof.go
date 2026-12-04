package edgeauth

// THE CLAIM ANSWER PROOF (features/edge/claim_answer_proof.feature). A claim request carries a fresh
// nonce signed by the device's node key; the answer carries the Edge root's signature over that nonce,
// the node id, the account and the certificate's hash, so a recorded answer cannot be replayed to a
// device that already holds the root (a readmit the owner later undid, say). The golden vectors are
// testdata/claim_proof_vectors.json, made with openssl.

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"strings"
)

// claimAnswerPrefix domain-separates the proof from everything else the root signs.
const claimAnswerPrefix = "rogerai-edge-claim-answer/v1"

// ErrClaimNotForRequest is a claim answer whose proof does not hold for the request that asked.
var ErrClaimNotForRequest = errors.New("that answer was not made for this request")

// ClaimAnswerInput is exactly what the root signs for one claim answer.
func ClaimAnswerInput(nonce, nodeID, account string, certDER []byte) []byte {
	sum := sha256.Sum256(certDER)
	return []byte(strings.Join([]string{claimAnswerPrefix, nonce, nodeID, account, hex.EncodeToString(sum[:])}, "\n"))
}

// signClaimAnswer is the proof: hex of the root's ASN.1 DER ECDSA signature over SHA-256 of the input.
func signClaimAnswer(root crypto.Signer, nonce, nodeID, account string, certDER []byte) (string, error) {
	sum := sha256.Sum256(ClaimAnswerInput(nonce, nodeID, account, certDER))
	sig, err := root.Sign(rand.Reader, sum[:], crypto.SHA256)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(sig), nil
}

// VerifyClaimProof checks resp's proof against the nonce the device sent and the root it holds. Every
// failure is ErrClaimNotForRequest.
func VerifyClaimProof(resp Response, nonce string, root *x509.Certificate) error {
	pub, ok := root.PublicKey.(*ecdsa.PublicKey)
	if !ok {
		return ErrClaimNotForRequest
	}
	leaf, err := DecodeCert(resp.Cert)
	if err != nil {
		return ErrClaimNotForRequest
	}
	sig, err := hex.DecodeString(resp.ClaimProof)
	if err != nil || len(sig) == 0 {
		return ErrClaimNotForRequest
	}
	sum := sha256.Sum256(ClaimAnswerInput(nonce, resp.NodeID, resp.Account, leaf.Raw))
	if !ecdsa.VerifyASN1(pub, sum[:], sig) {
		return ErrClaimNotForRequest
	}
	return nil
}
