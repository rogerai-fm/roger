package edge

// THE TROUBLE FEED FOR A PHONE (features/edge/trouble_feed_phone.feature). The face serves the feed to
// members over mutual TLS (trouble.go). A phone cannot present a client certificate: its node key is
// Ed25519 in CryptoKit, and Apple's Security framework has no SecKey type for it. So the authority
// serves the same feed on its TLS listener, and the phone proves itself the way presence and a phone's
// turns do: its member certificate travels in the body, and the body is signed by that certificate's
// key over a canonical form that names the PATH, so a captured read cannot be replayed as an
// acknowledgement. The log, the names, the ROGER attribution and the 1..8 hour STAND BY clamp are the
// face's own code. The plain listener never serves these paths (cmd/rogerai/edgeauthtls.go).
//
// The wire is the one a 2026-09-28 branch defined and the Roger app already signs to. Every identity
// failure is one refusal (errNotVerified), as phone_consume.feature has it since its 2026-10-13 audit,
// so a captured certificate cannot tell a live member from a removed one. Nothing a caller sends is
// logged.

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"rogerai.fm/roger/v7/internal/towercore/cert"
)

// troublePrefix domain-separates feed signatures from presence, claim and enrol.
const troublePrefix = "rogerai-edge-trouble/v1"

// TroubleAuthRequest is one signed request to the feed on the authority. JSON keys are the wire.
// `since` is for a read; `rule` and `node` for ROGER; those and `hours` for STAND BY. Fields an action
// does not use travel empty and are still signed.
type TroubleAuthRequest struct {
	NodeID string `json:"node_id"`
	Cert   string `json:"cert"`  // PEM leaf this authority issued
	Since  string `json:"since"` // a cursor this feed gave you, or ""
	Rule   string `json:"rule"`
	Node   string `json:"node"`
	Hours  int    `json:"hours"` // 1..8; the authority clamps
	Nonce  string `json:"nonce"` // 32 lowercase hex
	TS     int64  `json:"ts"`    // unix seconds
	Sig    string `json:"sig"`   // hex Ed25519 over Canonical(path), by the certificate's key
}

// Canonical is exactly what is signed for path. The path is inside it, so a signature is bound to the
// action it was made for.
func (t TroubleAuthRequest) Canonical(path string) []byte {
	return []byte(strings.Join([]string{
		troublePrefix, t.NodeID, path, t.Since, t.Rule, t.Node, strconv.Itoa(t.Hours),
		t.Nonce, strconv.FormatInt(t.TS, 10),
	}, "\n"))
}

// TroubleAuth is what the authority needs to serve a phone the feed.
type TroubleAuth struct {
	Log *AlertLog
	// Names words a node id by the name the fleet knows it by ("" when it knows none).
	Names func(id string) string
	// Trust is a verify-only authority read per request, so a node revoked while this runs is refused
	// at once. nil (it cannot be read) refuses every request.
	Trust func() *cert.Authority
	// Member reports whether a node is in this authority's fleet.
	Member func(id string) bool
	Now    func() time.Time
}

type troubleAuth struct {
	TroubleAuth
	seen *nonceCache
}

// TroubleAuthHandler serves TroublePath, TroubleRogerPath and TroubleStandByPath for members that prove
// themselves by signature. Mount it on the authority's TLS listener only.
func TroubleAuthHandler(ta TroubleAuth) http.Handler {
	if ta.Log == nil {
		return http.NotFoundHandler() // a node that keeps no trouble log serves no feed
	}
	if ta.Now == nil {
		ta.Now = time.Now
	}
	return &troubleAuth{TroubleAuth: ta, seen: newNonceCache()}
}

func (h *troubleAuth) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if path != TroublePath && path != TroubleRogerPath && path != TroubleStandByPath {
		http.NotFound(w, r)
		return
	}
	id, req, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	now := h.Now()
	switch path {
	case TroublePath:
		serveFeed(w, h.Log, id, req.Since, now, h.Names)
	case TroubleRogerPath:
		rogerCall(w, h.Log, req.Rule, req.Node, nameOr(h.Names, id), now)
	default:
		standByCall(w, h.Log, req.Rule, req.Node, nameOr(h.Names, id), float64(req.Hours), now)
	}
}

// authenticate settles who is asking before anything about the fleet is said, and writes every
// refusal itself. What is not a request is refused first; then a request outside its time, the one
// refusal a phone with a wrong clock needs to read; then every identity failure, as one; then a replay.
func (h *troubleAuth) authenticate(w http.ResponseWriter, r *http.Request) (string, TroubleAuthRequest, bool) {
	var req TroubleAuthRequest
	if r.Method != http.MethodPost {
		inferError(w, http.StatusMethodNotAllowed, "method not allowed")
		return "", req, false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, presenceMaxBody)).Decode(&req); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			inferError(w, http.StatusRequestEntityTooLarge, "that request is too large")
			return "", req, false
		}
		inferError(w, http.StatusBadRequest, "that request could not be read")
		return "", req, false
	}
	if !isLowerHex(req.Nonce, 32) {
		inferError(w, http.StatusBadRequest, malformedNonce)
		return "", req, false
	}
	now := h.Now()
	if d := now.Sub(time.Unix(req.TS, 0)); d > presenceFreshness || d < -presenceFreshness {
		inferError(w, http.StatusForbidden, "that request is stale: check this device's clock")
		return "", req, false
	}
	// Signed by the key the certificate names, over these fields and this path, by the id that key
	// derives. Nothing about the caller's standing is consulted before this.
	leaf, err := parseLeafPEM(req.Cert)
	if err != nil {
		inferError(w, http.StatusForbidden, errNotVerified)
		return "", req, false
	}
	pub, okKey := leaf.PublicKey.(ed25519.PublicKey)
	sig, errSig := hex.DecodeString(req.Sig)
	if !okKey || NodeID(pub) != req.NodeID || errSig != nil || !ed25519.Verify(pub, req.Canonical(r.URL.Path), sig) {
		inferError(w, http.StatusForbidden, errNotVerified)
		return "", req, false
	}
	// A member: under this root, in date, not revoked (read now), in this fleet.
	var trust *cert.Authority
	if h.Trust != nil {
		trust = h.Trust()
	}
	if trust == nil {
		inferError(w, http.StatusServiceUnavailable, "this node cannot verify callers right now")
		return "", req, false
	}
	if id, err := trust.Authenticate(leaf); err != nil || id != req.NodeID || h.Member == nil || !h.Member(id) {
		inferError(w, http.StatusForbidden, errNotVerified)
		return "", req, false
	}
	// Not a replay. The nonce lives until the request could no longer be fresh.
	if !h.seen.admit(req.NodeID, req.Nonce, time.Unix(req.TS, 0).Add(presenceFreshness).Unix(), now.Unix()) {
		inferError(w, http.StatusForbidden, orReplay(h.seen.refusal(req.NodeID, req.Nonce, now.Unix()), "that request was already seen"))
		return "", req, false
	}
	return req.NodeID, req, true
}
