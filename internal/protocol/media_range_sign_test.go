package protocol

import (
	"crypto/ed25519"
	"testing"
)

// T7: a Range-bound signature verifies for its range only.
func TestMediaRangeSignedBody(t *testing.T) {
	if got := string(MediaRangeSignedBody("bytes=0-9")); got != "Range: bytes=0-9" {
		t.Fatalf("signed body %q", got)
	}
	_, priv, _ := ed25519.GenerateKey(nil)
	pub, ts, sig := SignRequest(priv, "GET", "/v1/images/x/content/0", MediaRangeSignedBody("bytes=0-9"))
	if _, ok := VerifyRequest(pub, sig, ts, "GET", "/v1/images/x/content/0", MediaRangeSignedBody("bytes=0-9")); !ok {
		t.Fatal("the signed range verifies")
	}
	if _, ok := VerifyRequest(pub, sig, ts, "GET", "/v1/images/x/content/0", MediaRangeSignedBody("bytes=0-99")); ok {
		t.Fatal("another range must not verify")
	}
	if _, ok := VerifyRequest(pub, sig, ts, "GET", "/v1/images/x/content/0", nil); ok {
		t.Fatal("a range signature is not a whole-fetch signature")
	}
}
