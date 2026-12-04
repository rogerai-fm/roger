package edge

// features/edge/trouble_feed_phone.feature, the @edge scenarios: a member phone reads, ROGERs and
// STAND BYs the trouble feed through the authority, proving itself by a signed body because it
// cannot present a client certificate. Real handler, real alert log, real certificates; only the
// phone is played by this test, and it signs exactly as the app does.

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"log"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/towercore/cert"
)

type phoneFeedRig struct {
	h       http.Handler
	a       *cert.Authority
	log     AlertLog
	key     ed25519.PrivateKey
	id      string
	certPEM string
	serial  string
	revoked []string
	members map[string]string // node id -> name: the fleet
	now     time.Time
}

const deskID = "n_desk"

func certPEM(der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// issuePhone makes a node key and a certificate a for it, naming the id its key derives.
func issuePhone(t *testing.T, a *cert.Authority) (ed25519.PrivateKey, string, string, string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	id := NodeID(pub)
	leaf, err := a.Issue(id, pub)
	require.NoError(t, err)
	return priv, id, certPEM(leaf.Raw), leaf.SerialNumber.String()
}

func newPhoneFeedRig(t *testing.T) *phoneFeedRig {
	t.Helper()
	a, err := cert.NewAuthority(cert.Config{TTL: time.Hour})
	require.NoError(t, err)
	rig := &phoneFeedRig{a: a, log: AlertLog{Dir: t.TempDir()}, now: time.Now().Truncate(time.Second)}
	rig.key, rig.id, rig.certPEM, rig.serial = issuePhone(t, a)
	rig.members = map[string]string{rig.id: "gentle-ibex-14", deskID: "desk"}
	rig.h = TroubleAuthHandler(TroubleAuth{
		Log:    &rig.log,
		Names:  func(id string) string { return rig.members[id] },
		Trust:  func() *cert.Authority { return mustVerifier(t, a, rig.revoked) },
		Member: func(id string) bool { return rig.members[id] != "" },
		Now:    func() time.Time { return rig.now },
	})
	// "desk" ran over 85 degrees, so one call is standing.
	_, _, err = rig.log.Judge(hotDesk(rig.now.Add(-time.Minute), 95), rig.now.Add(-time.Minute))
	require.NoError(t, err)
	return rig
}

// signed is one request as the app builds it: every field signed, the path inside the signature.
func (r *phoneFeedRig) signed(path, since, rule, node string, hours int) TroubleAuthRequest {
	q := TroubleAuthRequest{NodeID: r.id, Cert: r.certPEM, Since: since, Rule: rule, Node: node, Hours: hours,
		Nonce: freshNonce(), TS: r.now.Unix()}
	q.Sig = hex.EncodeToString(ed25519.Sign(r.key, q.Canonical(path)))
	return q
}

func (r *phoneFeedRig) postRaw(path string, body []byte) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body)))
	return w
}

func (r *phoneFeedRig) post(t *testing.T, path string, q TroubleAuthRequest) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(q)
	require.NoError(t, err)
	return r.postRaw(path, b)
}

func (r *phoneFeedRig) feed(t *testing.T, w *httptest.ResponseRecorder) TroubleFeed {
	t.Helper()
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var f TroubleFeed
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &f))
	return f
}

func (r *phoneFeedRig) desk(t *testing.T) TroubleCall {
	t.Helper()
	calls, err := r.log.Standing(r.now)
	require.NoError(t, err)
	require.Len(t, calls, 1)
	return calls[0]
}

func errMsg(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &e), w.Body.String())
	return e.Error.Message
}

const deskRule = "cpu_temp > 85"

// Rule ids are what the feed names a call by; the phone sends back the rule and node id it read.
func (r *phoneFeedRig) deskRule(t *testing.T) string { return r.desk(t).RuleID }

// --- 2. ANSWERING A CALL -------------------------------------------------------------------------

func TestThePhoneReadsTheFeedThroughTheAuthority(t *testing.T) {
	rig := newPhoneFeedRig(t)
	f := rig.feed(t, rig.post(t, TroublePath, rig.signed(TroublePath, "", "", "", 0)))
	require.Len(t, f.Standing, 1)
	require.Equal(t, "desk", f.Standing[0].Node)
	require.Equal(t, deskRule, f.Standing[0].When)
	require.Equal(t, "95.0°C", f.Standing[0].Value)
	// The answer is the feed the face gives a member over mutual TLS, field for field: a real face
	// over the same log, read by the same phone with its certificate as a client certificate.
	face := rig.face(t)
	resp, err := face.Client().Get(face.URL + TroublePath)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var viaFace TroubleFeed
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&viaFace))
	require.Equal(t, viaFace, f)
	reads, err := rig.log.Reads()
	require.NoError(t, err)
	require.Contains(t, reads, rig.id, "the read is recorded, as the face records it")
}

// face is this Edge's member face over the rig's log and clock, with a client that presents the
// phone's certificate over mutual TLS.
func (r *phoneFeedRig) face(t *testing.T) *httptest.Server {
	t.Helper()
	_, faceKey, _ := ed25519.GenerateKey(rand.Reader)
	leaf, err := r.a.Issue(deskID, faceKey.Public())
	require.NoError(t, err)
	srv := NewServer(Describe{NodeID: deskID, Account: "acct-1", Kind: "host"}, tls.Certificate{Certificate: [][]byte{leaf.Raw}, PrivateKey: faceKey})
	srv.SetServing(Serving{
		Trust: mustVerifier(t, r.a, nil), TrustNow: func() *cert.Authority { return mustVerifier(t, r.a, r.revoked) },
		Member: func(id string) bool { return r.members[id] != "" }, NodeID: deskID, Key: faceKey,
		Now: func() time.Time { return r.now }, Trouble: &r.log, Names: r.members2names(),
	})
	ts := httptest.NewUnstartedServer(srv.Handler())
	ts.TLS = srv.ListenerTLS()
	ts.StartTLS()
	t.Cleanup(ts.Close)
	block, _ := pem.Decode([]byte(r.certPEM))
	ts.Client().Transport = &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12,
		Certificates: []tls.Certificate{{Certificate: [][]byte{block.Bytes}, PrivateKey: r.key}}}}
	return ts
}

func (r *phoneFeedRig) members2names() func(string) string {
	return func(id string) string { return r.members[id] }
}

// Scenario: the phone says ROGER and the call is acknowledged in its name.
func TestThePhoneSaysRogerAndTheCallIsAcknowledgedInItsName(t *testing.T) {
	rig := newPhoneFeedRig(t)
	w := rig.post(t, TroubleRogerPath, rig.signed(TroubleRogerPath, "", rig.deskRule(t), deskID, 0))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	c := rig.desk(t)
	require.True(t, c.Acked)
	require.Equal(t, "gentle-ibex-14", c.AckBy)
	// The TUI and the console read the log's report; the face's feed reads Feed. All say the same.
	calls, _, _, err := rig.log.Report(rig.now)
	require.NoError(t, err)
	require.Equal(t, "gentle-ibex-14", calls[0].AckBy)
	f, err := rig.log.Feed(time.Time{}, rig.now, rig.members2names())
	require.NoError(t, err)
	require.True(t, f.Standing[0].Acked)
	require.Equal(t, "gentle-ibex-14", f.Standing[0].AckBy)
}

// Scenario Outline: STAND BY quiets a call for a bounded time.
func TestThePhoneStandsByForABoundedTime(t *testing.T) {
	for _, tc := range []struct{ asked, given int }{{1, 1}, {8, 8}, {0, 1}, {9, 8}, {-3, 1}} {
		rig := newPhoneFeedRig(t)
		w := rig.post(t, TroubleStandByPath, rig.signed(TroubleStandByPath, "", rig.deskRule(t), deskID, tc.asked))
		require.Equal(t, http.StatusOK, w.Code, "asked %d: %s", tc.asked, w.Body.String())
		c := rig.desk(t)
		require.True(t, c.Shelved, "asked %d", tc.asked)
		require.Equal(t, rig.now.Add(time.Duration(tc.given)*time.Hour).Unix(), c.StandByUntil.Unix(), "asked %d", tc.asked)
		require.Equal(t, "gentle-ibex-14", c.StandByBy)
	}
}

// Scenario: ROGER or STAND BY with no rule or node is refused.
func TestRogerOrStandByWithNoRuleOrNodeIsRefused(t *testing.T) {
	rig := newPhoneFeedRig(t)
	rule := rig.deskRule(t)
	for _, tc := range []struct{ path, rule, node string }{
		{TroubleRogerPath, "", deskID}, {TroubleRogerPath, rule, ""},
		{TroubleStandByPath, "", deskID}, {TroubleStandByPath, rule, ""},
	} {
		w := rig.post(t, tc.path, rig.signed(tc.path, "", tc.rule, tc.node, 2))
		require.Equal(t, http.StatusBadRequest, w.Code, "%+v", tc)
		require.Equal(t, "rule and node required", errMsg(t, w))
	}
	c := rig.desk(t)
	require.False(t, c.Acked, "nothing is recorded")
	require.False(t, c.Shelved, "nothing is recorded")
}

// Scenario: ROGER for a call that is not standing changes nothing and says so.
func TestRogerForACallThatIsNotStandingSaysSo(t *testing.T) {
	rig := newPhoneFeedRig(t)
	w := rig.post(t, TroubleRogerPath, rig.signed(TroubleRogerPath, "", "disk_used > 90", deskID, 0))
	require.Equal(t, http.StatusNotFound, w.Code)
	require.Equal(t, "no such standing call", errMsg(t, w))
	require.False(t, rig.desk(t).Acked)
}

// Scenario: the feed tells the phone what is new since its cursor.
func TestThePhonesCursorTellsWhatIsNew(t *testing.T) {
	rig := newPhoneFeedRig(t)
	t0 := rig.now
	rig.now = t0.Add(10 * time.Minute)
	first := rig.feed(t, rig.post(t, TroublePath, rig.signed(TroublePath, "", "", "", 0)))
	_, _, _ = rig.log.Judge(hotDesk(t0, 70), t0.Add(15*time.Minute)) // cooled
	_, _, _ = rig.log.Judge(hotDesk(t0, 95), t0.Add(20*time.Minute)) // ran hot again
	rig.now = t0.Add(21 * time.Minute)
	second := rig.feed(t, rig.post(t, TroublePath, rig.signed(TroublePath, first.Cursor, "", "", 0)))
	require.Len(t, second.Transitions, 2)
	require.False(t, second.Transitions[0].Firing, "the clear")
	require.True(t, second.Transitions[1].Firing, "then the firing")
	require.NotEqual(t, first.Cursor, second.Cursor)
	require.Len(t, second.Standing, 1, "the standing calls are still complete")
}

// Scenario: a cursor the feed did not give is refused.
func TestACursorTheFeedDidNotGiveIsRefused(t *testing.T) {
	rig := newPhoneFeedRig(t)
	w := rig.post(t, TroublePath, rig.signed(TroublePath, "yesterday", "", "", 0))
	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Equal(t, "since must be a cursor this feed gave you", errMsg(t, w))
}

// --- 3. WHO MAY ASK ------------------------------------------------------------------------------

// requireNothingTold is the one refusal, and nothing about the fleet or the log in it or written.
func (r *phoneFeedRig) requireNothingTold(t *testing.T, w *httptest.ResponseRecorder, why string) {
	t.Helper()
	require.Equal(t, http.StatusForbidden, w.Code, "%s: %s", why, w.Body.String())
	require.Equal(t, errNotVerified, errMsg(t, w), why)
	body := w.Body.String()
	for _, leak := range []string{"desk", deskID, "cpu_temp", "standing", "gentle-ibex", r.id, "1"} {
		require.NotContains(t, body, leak, "%s: the answer names no call, no member and no count", why)
	}
	reads, err := r.log.Reads()
	require.NoError(t, err)
	require.Empty(t, reads, "%s: nothing in the read record", why)
	c := r.desk(t)
	require.False(t, c.Acked, why)
	require.False(t, c.Shelved, why)
}

// Scenario Outline: every identity failure is the one refusal.
func TestEveryIdentityFailureIsTheOneRefusal(t *testing.T) {
	other, err := cert.NewAuthority(cert.Config{TTL: time.Hour})
	require.NoError(t, err)

	for _, tc := range []struct {
		failure string
		path    string
		make    func(t *testing.T, r *phoneFeedRig) TroubleAuthRequest
	}{
		{"the body carries no certificate", TroublePath, func(t *testing.T, r *phoneFeedRig) TroubleAuthRequest {
			q := r.signed(TroublePath, "", "", "", 0)
			q.Cert = ""
			return q
		}},
		{"the certificate does not parse", TroublePath, func(t *testing.T, r *phoneFeedRig) TroubleAuthRequest {
			q := r.signed(TroublePath, "", "", "", 0)
			q.Cert = "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"
			return q
		}},
		{"the certificate is under another Edge's root", TroublePath, func(t *testing.T, r *phoneFeedRig) TroubleAuthRequest {
			leaf, err := other.Issue(r.id, r.key.Public())
			require.NoError(t, err)
			r.certPEM = certPEM(leaf.Raw)
			return r.signed(TroublePath, "", "", "", 0)
		}},
		{"the certificate has expired", TroublePath, func(t *testing.T, r *phoneFeedRig) TroubleAuthRequest {
			r.certPEM = expiredLeaf(t, r.a, r.id, r.key.Public().(ed25519.PublicKey))
			return r.signed(TroublePath, "", "", "", 0)
		}},
		{"the certificate was revoked when the owner forgot the phone", TroublePath, func(t *testing.T, r *phoneFeedRig) TroubleAuthRequest {
			r.revoked = []string{r.serial}
			return r.signed(TroublePath, "", "", "", 0)
		}},
		{"the node id is not the one the certificate's key derives", TroublePath, func(t *testing.T, r *phoneFeedRig) TroubleAuthRequest {
			// The certificate names the member's id but binds another key, which signs.
			pub, priv, _ := ed25519.GenerateKey(rand.Reader)
			leaf, err := r.a.Issue(r.id, pub)
			require.NoError(t, err)
			r.key, r.certPEM = priv, certPEM(leaf.Raw)
			return r.signed(TroublePath, "", "", "", 0)
		}},
		{"the certificate is good but the node is not in this fleet", TroublePath, func(t *testing.T, r *phoneFeedRig) TroubleAuthRequest {
			r.key, r.id, r.certPEM, _ = issuePhone(t, r.a)
			return r.signed(TroublePath, "", "", "", 0)
		}},
		{"the signature is missing", TroublePath, func(t *testing.T, r *phoneFeedRig) TroubleAuthRequest {
			q := r.signed(TroublePath, "", "", "", 0)
			q.Sig = ""
			return q
		}},
		{"the signature was made by another key", TroublePath, func(t *testing.T, r *phoneFeedRig) TroubleAuthRequest {
			_, r.key, _ = ed25519.GenerateKey(rand.Reader)
			return r.signed(TroublePath, "", "", "", 0)
		}},
		{"the signature covers a different since", TroublePath, func(t *testing.T, r *phoneFeedRig) TroubleAuthRequest {
			q := r.signed(TroublePath, "", "", "", 0)
			q.Since = "1"
			return q
		}},
		{"the signature covers a different rule", TroubleRogerPath, func(t *testing.T, r *phoneFeedRig) TroubleAuthRequest {
			q := r.signed(TroubleRogerPath, "", "other", deskID, 0)
			q.Rule = r.deskRule(t)
			return q
		}},
		{"the signature covers a different node", TroubleRogerPath, func(t *testing.T, r *phoneFeedRig) TroubleAuthRequest {
			q := r.signed(TroubleRogerPath, "", r.deskRule(t), "n_other", 0)
			q.Node = deskID
			return q
		}},
		{"the signature covers different hours", TroubleStandByPath, func(t *testing.T, r *phoneFeedRig) TroubleAuthRequest {
			q := r.signed(TroubleStandByPath, "", r.deskRule(t), deskID, 1)
			q.Hours = 8
			return q
		}},
		{"the signature was made for the read path and sent to ROGER", TroubleRogerPath, func(t *testing.T, r *phoneFeedRig) TroubleAuthRequest {
			return r.signed(TroublePath, "", r.deskRule(t), deskID, 0)
		}},
		{"the signature was made for ROGER and sent to STAND BY", TroubleStandByPath, func(t *testing.T, r *phoneFeedRig) TroubleAuthRequest {
			return r.signed(TroubleRogerPath, "", r.deskRule(t), deskID, 2)
		}},
	} {
		t.Run(tc.failure, func(t *testing.T) {
			rig := newPhoneFeedRig(t)
			rig.requireNothingTold(t, rig.post(t, tc.path, tc.make(t, rig)), tc.failure)
		})
	}
}

// expiredLeaf is a member certificate THIS Edge's root signed, shaped as Issue shapes one, whose
// validity ended an hour ago.
func expiredLeaf(t *testing.T, a *cert.Authority, id string, pub ed25519.PublicKey) string {
	t.Helper()
	u, err := url.Parse(cert.TowerURI(id).String())
	require.NoError(t, err)
	now := time.Now()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(now.UnixNano()), Subject: pkix.Name{CommonName: id},
		URIs: []*url.URL{u}, NotBefore: now.Add(-2 * time.Hour), NotAfter: now.Add(-time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, a.Root(), pub, a.RootKey())
	require.NoError(t, err)
	return certPEM(der)
}

// Scenario: a revocation made while the authority runs is honoured on the next request.
func TestARevocationIsHonouredOnTheNextRequest(t *testing.T) {
	rig := newPhoneFeedRig(t)
	rig.feed(t, rig.post(t, TroublePath, rig.signed(TroublePath, "", "", "", 0)))
	rig.revoked = []string{rig.serial} // the owner forgets the phone
	w := rig.post(t, TroublePath, rig.signed(TroublePath, "", "", "", 0))
	require.Equal(t, http.StatusForbidden, w.Code)
	require.Equal(t, errNotVerified, errMsg(t, w))
}

// Scenario Outline: a request outside its time is refused for what it says.
func TestARequestOutsideItsTimeIsRefusedForWhatItSays(t *testing.T) {
	for _, tc := range []struct {
		skew time.Duration
		ok   bool
	}{{-30 * time.Second, true}, {30 * time.Second, true}, {-6 * time.Minute, false}, {6 * time.Minute, false}} {
		rig := newPhoneFeedRig(t)
		q := TroubleAuthRequest{NodeID: rig.id, Cert: rig.certPEM, Nonce: freshNonce(), TS: rig.now.Add(tc.skew).Unix()}
		q.Sig = hex.EncodeToString(ed25519.Sign(rig.key, q.Canonical(TroublePath)))
		w := rig.post(t, TroublePath, q)
		if tc.ok {
			require.Equal(t, http.StatusOK, w.Code, "skew %s: %s", tc.skew, w.Body.String())
			continue
		}
		require.Equal(t, http.StatusForbidden, w.Code, "skew %s", tc.skew)
		require.Equal(t, "that request is stale: check this device's clock", errMsg(t, w))
	}
}

// Scenario: a request seen once is not served twice.
func TestARequestSeenOnceIsNotServedTwice(t *testing.T) {
	rig := newPhoneFeedRig(t)
	b, _ := json.Marshal(rig.signed(TroubleRogerPath, "", rig.deskRule(t), deskID, 0))
	require.Equal(t, http.StatusOK, rig.postRaw(TroubleRogerPath, b).Code)
	acked := rig.desk(t).AckAt
	rig.now = rig.now.Add(time.Minute)
	w := rig.postRaw(TroubleRogerPath, b)
	require.Equal(t, http.StatusForbidden, w.Code)
	require.Equal(t, "that request was already seen", errMsg(t, w))
	require.Equal(t, acked, rig.desk(t).AckAt, "the call carries one acknowledgement")
}

// Scenario Outline: what is not a request is refused before anything is checked. Each request below
// is unsigned and carries no certificate, so a 403 would mean identity was checked first.
func TestWhatIsNotARequestIsRefusedBeforeAnythingIsChecked(t *testing.T) {
	rig := newPhoneFeedRig(t)
	w := httptest.NewRecorder()
	rig.h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, TroublePath, nil))
	require.Equal(t, http.StatusMethodNotAllowed, w.Code)

	require.Equal(t, http.StatusBadRequest, rig.postRaw(TroublePath, []byte("not json")).Code)

	big := `{"node_id":"` + strings.Repeat("a", 65<<10) + `"}`
	require.Equal(t, http.StatusRequestEntityTooLarge, rig.postRaw(TroublePath, []byte(big)).Code)

	for _, n := range []string{"", "abc", strings.Repeat("A", 32), strings.Repeat("a", 33), strings.Repeat("g", 32)} {
		b, _ := json.Marshal(TroubleAuthRequest{Nonce: n, TS: rig.now.Unix()})
		require.Equal(t, http.StatusBadRequest, rig.postRaw(TroublePath, b).Code, "nonce %q", n)
	}
	// A bad nonce on a stale request is still a 400: the shape is checked before the time.
	b, _ := json.Marshal(TroubleAuthRequest{Nonce: "abc", TS: rig.now.Add(-time.Hour).Unix()})
	require.Equal(t, http.StatusBadRequest, rig.postRaw(TroublePath, b).Code)
}

// Scenario: the table of seen nonces is bounded.
func TestTheTableOfSeenNoncesIsBounded(t *testing.T) {
	rig := newPhoneFeedRig(t)
	h := rig.h.(*troubleAuth)
	first, _ := json.Marshal(rig.signed(TroublePath, "", "", "", 0))
	require.Equal(t, http.StatusOK, rig.postRaw(TroublePath, first).Code)
	// One phone's signed reads stop at its own quota: the rest are refused as too many, not stored.
	served := 1
	for i := 0; i < maxNoncesPerNode+50; i++ {
		w := rig.post(t, TroublePath, rig.signed(TroublePath, "", "", "", 0))
		if w.Code == http.StatusOK {
			served++
			continue
		}
		require.Equal(t, http.StatusForbidden, w.Code)
		require.Equal(t, nonceQuotaFull, errMsg(t, w))
	}
	require.Equal(t, maxNoncesPerNode, served, "one phone holds at most its quota of live nonces")
	// The rest of 100000 distinct nonces inside the window, from many members: the whole table never
	// passes its bound.
	for i := served; i < 100000; i++ {
		owner := "n_" + hex.EncodeToString([]byte{byte(i >> 16), byte(i >> 8), byte(i)})
		h.seen.admit(owner, freshNonce(), rig.now.Add(presenceFreshness).Unix(), rig.now.Unix())
	}
	h.seen.mu.Lock()
	size, mine := len(h.seen.seen), h.seen.byOwner[rig.id]
	h.seen.mu.Unlock()
	require.LessOrEqual(t, size, maxNonces)
	require.Equal(t, maxNoncesPerNode, mine)
	w := rig.postRaw(TroublePath, first)
	require.Equal(t, http.StatusForbidden, w.Code, "a replay still inside the window is refused")
	require.Equal(t, "that request was already seen", errMsg(t, w))
}

// Scenario: nothing a caller sends reaches a log line.
func TestNothingACallerSendsReachesALogLine(t *testing.T) {
	rig := newPhoneFeedRig(t)
	var buf bytes.Buffer
	prev, flags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev); log.SetFlags(flags) })

	good := rig.signed(TroublePath, "", "", "", 0)
	rig.post(t, TroublePath, good)
	rig.post(t, TroublePath, good) // a replay
	bad := rig.signed(TroublePath, "yesterday", "", "", 0)
	rig.post(t, TroublePath, bad)
	unsigned := good
	unsigned.Sig, unsigned.Nonce = "", freshNonce()
	rig.post(t, TroublePath, unsigned)
	for _, secret := range []string{good.Sig, good.Nonce, bad.Nonce, "BEGIN CERTIFICATE", "yesterday"} {
		require.NotContains(t, buf.String(), secret)
	}
}
