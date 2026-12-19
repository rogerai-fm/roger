package client

// media_list.go: `roger models --modality image|video` (docs/media-api.md L1, L3): the image or
// video stations on air, read from GET /discover?modality=, with each offer's shape and the
// display prices a person pays (one 1024x1024 image, one 5 second clip). Prices are credits,
// one credit is one US dollar.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// ErrBadModality is the refusal for an unknown --modality.
var ErrBadModality = errors.New("--modality must be chat, image or video")

type mediaListOffer struct {
	NodeID            string   `json:"node_id"`
	Model             string   `json:"model"`
	Modality          string   `json:"modality"`
	Online            bool     `json:"online"`
	Sizes             []string `json:"sizes"`
	Resolution        string   `json:"resolution"`
	Audio             bool     `json:"audio"`
	MaxSeconds        int      `json:"max_seconds"`
	MinPerImage       float64  `json:"min_per_image"`
	PricePerImage1024 float64  `json:"price_per_image_1024"`
	PricePerSecond    float64  `json:"price_per_second"`
	MinPerClip        float64  `json:"min_per_clip"`
	PricePerClip5s    float64  `json:"price_per_clip_5s"`
}

// MediaMarket prints the stations of one media modality ("image" or "video") to w.
func MediaMarket(broker, modality string, asJSON bool, w io.Writer) error {
	if modality != "image" && modality != "video" {
		return ErrBadModality
	}
	var d struct {
		Offers []json.RawMessage `json:"offers"`
	}
	if err := getJSON(broker, "/discover?modality="+modality, "", &d); err != nil {
		return err
	}
	raws := []json.RawMessage{}
	var rows []mediaListOffer
	for _, raw := range d.Offers {
		var o mediaListOffer
		// The broker already filtered; the modality check keeps an older broker that ignores
		// the filter from printing chat offers as media.
		if json.Unmarshal(raw, &o) != nil || o.Modality != modality {
			continue
		}
		rows = append(rows, o)
		raws = append(raws, raw)
	}
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string][]json.RawMessage{modality: raws})
	}
	if len(rows) == 0 {
		_, err := fmt.Fprintf(w, "no %s stations on the air right now\n", modality)
		return err
	}
	if modality == "image" {
		fmt.Fprintln(w, "IMAGE  priced per image, shown for one 1024x1024 image (credits, 1 credit = $1)")
	} else {
		fmt.Fprintln(w, "VIDEO  priced per second, shown for one 5 s clip (credits, 1 credit = $1)")
	}
	for _, o := range rows {
		status := glyphOnAir
		if !o.Online {
			status = glyphOffAir
		}
		var shape, price string
		if modality == "image" {
			shape = "sizes " + strings.Join(o.Sizes, ", ")
			price = fmt.Sprintf("%s per 1024x1024 image, min %s", mediaMoney(o.PricePerImage1024), mediaMoney(o.MinPerImage))
		} else {
			sound := "no sound"
			if o.Audio {
				sound = "with sound"
			}
			shape = fmt.Sprintf("%s, %s, up to %d s", o.Resolution, sound, o.MaxSeconds)
			price = fmt.Sprintf("%s per second, %s per 5 s clip, min %s", mediaMoney(o.PricePerSecond), mediaMoney(o.PricePerClip5s), mediaMoney(o.MinPerClip))
		}
		line := fmt.Sprintf("%s %s  %s  %s  %s", status, o.Model, o.NodeID, shape, price)
		if !o.Online {
			line += "  (off air)"
		}
		fmt.Fprintln(w, line)
	}
	return nil
}

// mediaMoney prints a media price exactly: every significant digit, at least 2 decimals. It never
// rounds: a $0.015 image reads 0.015, not 0.01, and 0.06291456 reads 0.06291456.
func mediaMoney(v float64) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	dot := strings.IndexByte(s, '.')
	if dot < 0 {
		return s + ".00"
	}
	if d := len(s) - dot - 1; d < 2 {
		s += strings.Repeat("0", 2-d)
	}
	return s
}

// FormatMediaUSD is a media price or cost in dollars, printed exactly (mediaMoney).
func FormatMediaUSD(v float64) string { return "$" + mediaMoney(v) }
