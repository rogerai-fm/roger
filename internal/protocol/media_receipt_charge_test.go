package protocol

// media_receipt_charge_test.go: a media receipt carries the amount actually charged and the
// station share inside the broker signature (docs/media-api.md, "Money and store fixes before
// media goes on (2026-12-13)", fix 1). Receipts signed before the fields existed still verify.

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func mediaChargeReceipt() UsageReceipt {
	return UsageReceipt{RequestID: "img_1/0", NodeID: "n1", Model: "qwen/qwen-image-3", Unit: UnitMegapixel,
		Units: 1_000_000, PriceOut: 10000, TS: 1,
		MediaFiles: []MediaFile{{Index: 0, SHA256: strings.Repeat("a", 64), Bytes: 10, MediaType: "image/png"}}}
}

func TestMediaReceiptSignsTheCharge(t *testing.T) {
	_, npriv, _ := ed25519.GenerateKey(nil)
	_, bpriv, _ := ed25519.GenerateKey(nil)
	npub := hex.EncodeToString(npriv.Public().(ed25519.PublicKey))
	bpub := hex.EncodeToString(bpriv.Public().(ed25519.PublicKey))

	rec := mediaChargeReceipt()
	rec.SignNode(npriv)
	hash := rec.Hash()
	charged, share := 0.01, 0.009
	rec.Charged, rec.StationShare = &charged, &share
	rec.SignBroker(bpriv)

	require.True(t, rec.VerifyNode(npub), "the charge is broker-set: the node signature still holds")
	require.Equal(t, hash, rec.Hash(), "the per-node chain hash does not depend on the charge")
	ok, covers := rec.VerifyBrokerCoverage(bpub)
	require.True(t, ok)
	require.True(t, covers)

	// It survives the store round trip (receipts.receipt is the JSON).
	raw, err := json.Marshal(rec)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"charged":0.01`)
	require.Contains(t, string(raw), `"station_share":0.009`)
	var back UsageReceipt
	require.NoError(t, json.Unmarshal(raw, &back))
	ok, _ = back.VerifyBrokerCoverage(bpub)
	require.True(t, ok)

	// Editing either amount breaks the broker signature.
	more := 0.02
	edited := back
	edited.Charged = &more
	ok, _ = edited.VerifyBrokerCoverage(bpub)
	require.False(t, ok, "a changed charge must not verify")
	edited = back
	edited.StationShare = &more
	ok, _ = edited.VerifyBrokerCoverage(bpub)
	require.False(t, ok, "a changed station share must not verify")
	edited = back
	edited.Charged, edited.StationShare = nil, nil
	ok, _ = edited.VerifyBrokerCoverage(bpub)
	require.False(t, ok, "stripping the charge must not verify")
}

func TestMediaReceiptZeroChargeIsWritten(t *testing.T) {
	zero := 0.0
	rec := mediaChargeReceipt()
	rec.Charged, rec.StationShare = &zero, &zero
	raw, err := json.Marshal(rec)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"charged":0`, "a $0 charge is stated, not left out")
	require.Contains(t, string(raw), `"station_share":0`)
}

func TestReceiptSignedBeforeTheChargeStillVerifies(t *testing.T) {
	_, bpriv, _ := ed25519.GenerateKey(nil)
	bpub := hex.EncodeToString(bpriv.Public().(ed25519.PublicKey))
	// A media receipt as the broker signed it before 2026-12-13: no charge fields.
	old := mediaChargeReceipt()
	old.SignBroker(bpriv)
	raw, err := json.Marshal(old)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "charged")
	require.NotContains(t, string(raw), "station_share")
	var back UsageReceipt
	require.NoError(t, json.Unmarshal(raw, &back))
	ok, covers := back.VerifyBrokerCoverage(bpub)
	require.True(t, ok, "a receipt signed before the fields existed still verifies")
	require.True(t, covers)
}
