package protocol

// media_offer_bdd_test.go runs the scenarios of features/media/offer_modality.feature that read
// the registration's SIGNED BYTES (P7). The rest of that feature runs against the broker's
// register door in cmd/rogerai-broker/media_offer_bdd_test.go. The pre-media registrations
// under testdata/ were signed by the protocol package as it was before media (eb8ca8f09).

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/cucumber/godog"
	"rogerai.fm/roger/v7/internal/bddrun"
)

var mediaKeys = []string{"sizes", "resolution", "audio", "max_seconds", "min_per_image", "min_per_clip"}

type mediaBytesState struct {
	reg      NodeRegistration
	regs     []NodeRegistration
	signed   []byte
	videoSig []byte
	out      []byte
	o        ModelOffer
}

func loadPreMedia(name string) (NodeRegistration, error) {
	var r NodeRegistration
	b, err := os.ReadFile("testdata/premedia_" + name + "_registration.json")
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(b, &r)
}

func hasKeys(b []byte, keys ...string) error {
	for _, k := range keys {
		if !strings.Contains(string(b), `"`+k+`":`) {
			return fmt.Errorf("signed bytes lack %q: %s", k, b)
		}
	}
	return nil
}

func lacksKeys(b []byte) error {
	for _, k := range mediaKeys {
		if strings.Contains(string(b), `"`+k+`":`) {
			return fmt.Errorf("bytes carry %q: %s", k, b)
		}
	}
	return nil
}

func TestMediaOfferBytesBDD(t *testing.T) {
	paths := bddrun.Scenarios("../../features/media/offer_modality.feature", bddrun.Titled(false,
		"The signed bytes of a media offer include its shape and minimum",
		"A chat-only registration signs the same bytes before and after media",
		"An absent media field serializes to no key at all",
		"A voice and a search registration verify unchanged",
	))
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			s := &mediaBytesState{}
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				*s = mediaBytesState{}
				return ctx, nil
			})
			sc.Step(`^a signed-in owner "@acme" registering a node with the broker$`, func() error { return nil })
			sc.Step(`^an image offer with sizes "1024x1024", min_per_image 0\.03 and price_out 7000$`, func() error {
				min := 0.03
				s.reg = NodeRegistration{NodeID: "n-media", Offers: []ModelOffer{{Model: "qwen/qwen-image-3",
					Modality: ModalityImage, Sizes: []string{"1024x1024"}, MinPerImage: &min, PriceOut: 7000}}}
				return nil
			})
			sc.Step(`^the registration's signing bytes are computed$`, func() error {
				s.signed = s.reg.regSigningBytes()
				clip := 0.4
				v := NodeRegistration{NodeID: "n-media", Offers: []ModelOffer{{Model: "alibaba/wan-3.0", Modality: ModalityVideo,
					Resolution: "720p", Audio: true, MaxSeconds: 10, MinPerClip: &clip, PriceOut: 140000}}}
				s.videoSig = v.regSigningBytes()
				return nil
			})
			sc.Step(`^they contain the offer's sizes, min_per_image, modality and price_out$`, func() error {
				if err := hasKeys(s.signed, "sizes", "min_per_image", "modality", "price_out"); err != nil {
					return err
				}
				if !strings.Contains(string(s.signed), `"sizes":["1024x1024"]`) || !strings.Contains(string(s.signed), `"min_per_image":0.03`) {
					return fmt.Errorf("signed bytes do not carry the declared values: %s", s.signed)
				}
				return nil
			})
			sc.Step(`^for a video offer they contain resolution, audio, max_seconds and min_per_clip$`, func() error {
				return hasKeys(s.videoSig, "resolution", "audio", "max_seconds", "min_per_clip")
			})
			sc.Step(`^a registration from a node built before media with one chat offer$`, func() (err error) {
				s.reg, err = loadPreMedia("chat")
				return err
			})
			sc.Step(`^a broker that knows media verifies (?:it|them)$`, func() error { return nil })
			sc.Step(`^the possession proof verifies$`, func() error {
				if !s.reg.VerifyRegistration() {
					return fmt.Errorf("the pre-media chat registration no longer verifies")
				}
				return nil
			})
			sc.Step(`^the registration's signed bytes contain no "sizes", "resolution", "audio", "max_seconds", "min_per_image" or "min_per_clip" key$`, func() error {
				return lacksKeys(s.reg.regSigningBytes())
			})
			sc.Step(`^an offer whose media fields are all zero values$`, func() error {
				s.o = ModelOffer{Model: "m", Modality: ModalityChat, PriceIn: 1, PriceOut: 2}
				return nil
			})
			sc.Step(`^it is serialized to JSON$`, func() (err error) {
				s.out, err = json.Marshal(s.o)
				return err
			})
			sc.Step(`^the output has no "sizes", "resolution", "audio", "max_seconds", "min_per_image" or "min_per_clip" key$`, func() error {
				return lacksKeys(s.out)
			})
			sc.Step(`^the signed registration fixtures for a tts offer and a search offer from before media$`, func() error {
				for _, n := range []string{"tts", "search"} {
					r, err := loadPreMedia(n)
					if err != nil {
						return err
					}
					s.regs = append(s.regs, r)
				}
				return nil
			})
			sc.Step(`^both possession proofs verify$`, func() error {
				for _, r := range s.regs {
					if !r.VerifyRegistration() {
						return fmt.Errorf("pre-media %s registration no longer verifies", r.NodeID)
					}
				}
				return nil
			})
		},
		Options: &godog.Options{Format: "pretty", Paths: paths, TestingT: t, Strict: true},
	}
	if bddrun.Run(suite) != 0 {
		t.Fatal("media/offer_modality signed-bytes scenarios failed (see godog output above)")
	}
}

// TestPreMediaFixturesAreGenuine guards the fixtures themselves: each must verify under its own
// key and fail when one byte of its offer changes, so a fixture cannot pass by being unsigned.
func TestPreMediaFixturesAreGenuine(t *testing.T) {
	for _, n := range []string{"chat", "tts", "search"} {
		r, err := loadPreMedia(n)
		if err != nil {
			t.Fatal(err)
		}
		pub, _ := hex.DecodeString(r.PubKey)
		if len(pub) != ed25519.PublicKeySize || !r.VerifyRegistration() {
			t.Fatalf("%s fixture does not verify", n)
		}
		r.Offers[0].PriceIn++
		if r.VerifyRegistration() {
			t.Fatalf("%s fixture verifies after a change", n)
		}
	}
}
