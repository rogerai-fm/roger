package main

// features/edge/trouble_feed_phone.feature, the @authority scenarios: a real authority with its plain
// and TLS listeners up, a phone that enrolled and presented as the app does, and the trouble feed
// served to it on the TLS listener only. The phone's requests are built by hand from the wire (its
// JSON keys and canonical lines), not with the Go request type, so a change the app would trip over
// fails here.
//
// "the face keeps serving the feed over mutual TLS, unchanged" is internal/edge/trouble_test.go,
// which this change leaves as it was and which must stay green.

import (
	"bytes"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/edgeauth"
	"rogerai.fm/roger/v7/internal/store"
	"rogerai.fm/roger/v7/internal/tui"
)

type feedPhone struct {
	h        *edgeHost
	plain    string // host:port of the plain listener
	tls      string // host:port of the TLS listener
	key      ed25519.PrivateKey
	id, cert string
	root     *x509.Certificate
}

// enrolledFeedPhone stands up the authority "shed" with TLS, enrolls a phone the way the app does
// (allow-key enrollment, then a presence over the plain listener), and makes "desk" run hot.
func enrolledFeedPhone(t *testing.T) *feedPhone {
	t.Helper()
	// The server certificate names this machine's LAN addresses; here the LAN is loopback, so the
	// phone checks the very name it dials.
	lan := edgeLANIPs
	t.Cleanup(func() { edgeLANIPs = lan })
	edgeLANIPs = func() []string { return []string{"127.0.0.1"} }
	h, addr := servingAuthorityWithTLS(t)
	node, user := oldAppKey(0x40), oldAppKey(0x60)
	nodePub, userPub := hex.EncodeToString(node.Public().(ed25519.PublicKey)), hex.EncodeToString(user.Public().(ed25519.PublicKey))
	id := edgeauth.NodeID(node.Public().(ed25519.PublicKey))
	_, code := edgeRun(t, "edge", "authority", "allow", userPub)
	require.Equal(t, 0, code)
	nonce, ts := oldAppNonce(t), time.Now().Unix()
	status, _, raw := oldAppPost(t, addr, "/edge/enroll", map[string]any{"account": "", "node_id": id, "node_key": nodePub,
		"name": "gentle-ibex-14", "kind": "mobile", "nonce": nonce, "ts": ts, "user_key": userPub,
		"sig": oldAppSign(user, "rogerai-edge-enroll/v1", "", id, nodePub, "gentle-ibex-14", "mobile", nonce, strconv.FormatInt(ts, 10))})
	require.Equal(t, http.StatusOK, status, string(raw))
	var resp struct {
		Cert string `json:"cert"`
		Root string `json:"root"`
	}
	require.NoError(t, json.Unmarshal(raw, &resp))
	status, _, raw = oldAppPost(t, addr, "/edge/present", oldAppPresence(t, node, id, resp.Cert, "gentle-ibex-14", nil))
	require.Equal(t, http.StatusOK, status, string(raw))
	root, err := edgeauth.DecodeCert(resp.Root)
	require.NoError(t, err)
	p := &feedPhone{h: h, plain: addr, key: node, id: id, cert: resp.Cert, root: root,
		tls: "127.0.0.1:" + strconv.Itoa(edgeAuthorityTLSPort(h.authTLSLn))}
	now := time.Now()
	_, _, err = edgeAlertLog().Judge(feedHealth(now, false), now)
	require.NoError(t, err)
	return p
}

func feedHealth(now time.Time, loftDark bool) []edge.NodeHealth {
	temp := 95.0
	hs := []edge.NodeHealth{{ID: "n_desk", Name: "desk", Kind: "host", Presence: string(edge.PresenceVerified), LastHeard: now,
		Readings: &store.EdgeResources{CPUTempC: &temp, ReadAt: now.Unix()}}}
	if loftDark {
		hs = append(hs, edge.NodeHealth{ID: "n_loft", Name: "pi-loft", Presence: string(edge.PresenceDark), Dark: true,
			DarkFor: 10 * time.Minute, LastHeard: now.Add(-10 * time.Minute)})
	}
	return hs
}

// body is one signed feed request, built as the app builds it.
func (p *feedPhone) body(t *testing.T, path, since, rule, node string, hours int) []byte {
	t.Helper()
	nonce, ts := oldAppNonce(t), time.Now().Unix()
	sig := oldAppSign(p.key, "rogerai-edge-trouble/v1", p.id, path, since, rule, node, strconv.Itoa(hours), nonce, strconv.FormatInt(ts, 10))
	b, err := json.Marshal(map[string]any{"node_id": p.id, "cert": p.cert, "since": since, "rule": rule, "node": node,
		"hours": hours, "nonce": nonce, "ts": ts, "sig": sig})
	require.NoError(t, err)
	return b
}

func (p *feedPhone) overTLS(t *testing.T, path string, body []byte) (int, []byte) {
	t.Helper()
	pool := x509.NewCertPool()
	pool.AddCert(p.root)
	c := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	resp, err := c.Post("https://"+p.tls+path, "application/json", bytes.NewReader(body))
	require.NoError(t, err, "the phone, anchored only at the Edge root, reaches the TLS listener")
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

func (p *feedPhone) overPlain(t *testing.T, path string, body []byte) (int, http.Header, []byte) {
	t.Helper()
	resp, err := http.Post("http://"+p.plain+path, "application/json", bytes.NewReader(body))
	require.NoError(t, err)
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, out
}

func deskCall(t *testing.T) edge.TroubleCall {
	t.Helper()
	calls, err := edgeAlertLog().Standing(time.Now())
	require.NoError(t, err)
	for _, c := range calls {
		if c.NodeID == "n_desk" {
			return c
		}
	}
	t.Fatal("no standing call for desk")
	return edge.TroubleCall{}
}

// Scenario: the phone reads the standing calls over the TLS listener.
func TestThePhoneReadsTheStandingCallsOverTheTLSListener(t *testing.T) {
	p := enrolledFeedPhone(t)
	status, raw := p.overTLS(t, edge.TroublePath, p.body(t, edge.TroublePath, "", "", "", 0))
	require.Equal(t, http.StatusOK, status, string(raw))
	var feed edge.TroubleFeed
	require.NoError(t, json.Unmarshal(raw, &feed))
	require.Len(t, feed.Standing, 1)
	require.Equal(t, "desk", feed.Standing[0].Node)
	require.Equal(t, "cpu_temp > 85", feed.Standing[0].When)
	require.Equal(t, "95.0°C", feed.Standing[0].Value)
	// The face's feed for a member over mutual TLS is log.Feed worded by the fleet's names: the same
	// standing calls, field for field.
	want, err := edgeAlertLog().Feed(time.Unix(feed.At, 0), time.Unix(feed.At, 0), p.h.nameOf)
	require.NoError(t, err)
	require.Equal(t, want.Standing, feed.Standing)
}

// Scenario Outline: the plain listener sends the phone to the TLS listener.
func TestThePlainListenerSendsThePhoneToTheTLSListener(t *testing.T) {
	p := enrolledFeedPhone(t)
	rule := deskCall(t).RuleID
	port := strconv.Itoa(edgeAuthorityTLSPort(p.h.authTLSLn))
	for _, tc := range []struct{ action, path, rule, node string }{
		{"read", edge.TroublePath, "", ""},
		{"ROGER", edge.TroubleRogerPath, rule, "n_desk"},
		{"STAND BY", edge.TroubleStandByPath, rule, "n_desk"},
	} {
		status, hdr, raw := p.overPlain(t, tc.path, p.body(t, tc.path, "", tc.rule, tc.node, 2))
		require.Equal(t, http.StatusMisdirectedRequest, status, "%s: %s", tc.action, raw)
		require.Contains(t, string(raw), "a phone's requests are served over TLS on port "+port, tc.action)
		require.Equal(t, port, hdr.Get("Roger-Edge-TLS"), tc.action)
		require.NotEmpty(t, hdr.Get("Roger-Edge-Authority"), tc.action)
		for _, leak := range []string{"desk", "cpu_temp", "standing", "gentle-ibex"} {
			require.NotContains(t, string(raw), leak, "%s: nothing about the fleet is in the answer", tc.action)
		}
		c := deskCall(t)
		require.False(t, c.Acked, "%s: the call is not acknowledged", tc.action)
		require.False(t, c.Shelved, "%s: the call is not quieted", tc.action)
	}
}

// Scenario: an authority whose TLS listener could not start does not serve the feed in the clear. An
// authority with no node identity of its own starts no TLS listener (startAuthorityTLS).
func TestAnAuthorityWithNoTLSListenerDoesNotServeTheFeedInTheClear(t *testing.T) {
	h, addr := servingAuthority(t)
	require.Nil(t, h.authTLSLn, "no node identity: no TLS listener")
	now := time.Now()
	_, _, err := edgeAlertLog().Judge(feedHealth(now, false), now)
	require.NoError(t, err)
	for _, path := range []string{edge.TroublePath, edge.TroubleRogerPath, edge.TroubleStandByPath} {
		resp, err := http.Post("http://"+addr+path, "application/json", strings.NewReader(`{"nonce":"00112233445566778899aabbccddeeff"}`))
		require.NoError(t, err)
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		require.Equal(t, http.StatusServiceUnavailable, resp.StatusCode, path)
		require.Contains(t, string(raw), "this Edge cannot serve that privately right now", path)
		require.NotContains(t, string(raw), "desk", "nothing about the fleet is in the answer")
	}
}

// The plain listener refuses the feed however its path is spelled: no spelling reaches the feed in the
// clear. (Review 2026-12-02: trailing slash, an encoded letter, a doubled slash, another case.)
func TestThePlainListenerRefusesEverySpellingOfTheFeedPath(t *testing.T) {
	p := enrolledFeedPhone(t)
	for _, path := range []string{"/edge/trouble/", "/edge/trouble/roger/", "/edge/%74rouble", "/edge/trouble/%72oger", "//edge/trouble", "/edge//trouble", "/EDGE/TROUBLE", "/edge/Trouble"} {
		req, err := http.NewRequest(http.MethodPost, "http://"+p.plain+path, bytes.NewReader(p.body(t, edge.TroublePath, "", "", "", 0)))
		require.NoError(t, err)
		resp, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
		require.NoError(t, err)
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		require.NotEqual(t, http.StatusOK, resp.StatusCode, "%s: %s", path, raw)
		for _, leak := range []string{"desk", "cpu_temp", "standing"} {
			require.NotContains(t, string(raw), leak, path)
		}
	}
	c := deskCall(t)
	require.False(t, c.Acked)
}

// Scenario: the phone's feed and the console's Trouble section show the same calls.
func TestThePhonesFeedAndTheConsolesTroubleSectionAgree(t *testing.T) {
	p := enrolledFeedPhone(t)
	now := time.Now()
	_, _, err := edgeAlertLog().Judge(feedHealth(now, true), now)
	require.NoError(t, err)

	status, raw := p.overTLS(t, edge.TroublePath, p.body(t, edge.TroublePath, "", "", "", 0))
	require.Equal(t, http.StatusOK, status, string(raw))
	var feed edge.TroubleFeed
	require.NoError(t, json.Unmarshal(raw, &feed))

	var hooks tui.Hooks
	p.h.wire(&hooks)
	floor := edgeFloorHook(&hooks)(time.Now())
	type call struct{ unit, rule, priority string }
	var phone, console []call
	for _, it := range feed.Standing {
		phone = append(phone, call{it.NodeID, it.Rule, it.Priority})
	}
	edge.SortCalls(floor.Calls)
	for _, c := range floor.Calls {
		console = append(console, call{c.NodeID, c.RuleID, edge.Priority(c.Metric)})
	}
	require.Len(t, phone, 2, "desk hot and pi-loft dark")
	require.Equal(t, console, phone, "the same standing calls, by the same unit, rule and priority")

	rule := deskCall(t).RuleID
	status, raw = p.overTLS(t, edge.TroubleRogerPath, p.body(t, edge.TroubleRogerPath, "", rule, "n_desk", 0))
	require.Equal(t, http.StatusOK, status, string(raw))
	floor = edgeFloorHook(&hooks)(time.Now())
	acked := false
	for _, c := range floor.Calls {
		if c.NodeID == "n_desk" {
			acked = c.Acked && c.AckBy == "gentle-ibex-14"
		}
	}
	require.True(t, acked, "a ROGER sent from the phone shows as acknowledged by gentle-ibex-14 on the console")
}

// claim_answer_proof.feature, THE PROMISE, against the real listeners: presence over TLS says claim
// proofs are sent; presence over the plain listener does not.
func TestTheAuthorityPromisesClaimProofsOnlyOverTLS(t *testing.T) {
	p := enrolledFeedPhone(t)
	beat := func() []byte {
		b, err := json.Marshal(oldAppPresence(t, p.key, p.id, p.cert, "gentle-ibex-14", nil))
		require.NoError(t, err)
		return b
	}
	status, raw := p.overTLS(t, edge.PresencePath, beat())
	require.Equal(t, http.StatusOK, status, string(raw))
	require.JSONEq(t, `{"ok":true,"claim_proof":true}`, string(raw))
	status, _, raw = p.overPlain(t, edge.PresencePath, beat())
	require.Equal(t, http.StatusOK, status, string(raw))
	require.JSONEq(t, `{"ok":true}`, string(raw))
}
