// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 RogerAI
//
// This file is part of the RogerAI node-agent protocol + usage-receipt SDK, released
// under the Apache License 2.0 so anyone can implement a compatible node or verify a
// receipt independently. The rest of the RogerAI platform is licensed separately (see
// LICENSING.md). Do not add platform logic to this file.

package protocol

// media.go holds the image and video offer rules (features/media/offer_modality.feature,
// docs/media-api.md P1-P8): the modalities, their derived units, and what a complete media
// declaration is. A media offer exists only because its operator declared it with its own
// prices; nothing here infers one.

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// ModalityImage is /v1/images/generations, billed per megapixel of output.
	ModalityImage = "image"
	// ModalityVideo is /v1/videos, billed per second of output.
	ModalityVideo = "video"

	UnitMegapixel = "megapixel"
	UnitSecond    = "second"

	// MegapixelPixels is one megapixel: 1,000,000 pixels (P2, founder ruling 2026-12-09).
	// A 1024x1024 image is 1.048576 MP.
	MegapixelPixels = 1_000_000

	MinImageSide  = 256
	MaxImageSide  = 4096
	imageSideStep = 8
	// MaxImagePixels is the largest image: 4096 x 4096 = 16,777,216 pixels (P4), stated in
	// pixels so the cap did not move when the megapixel became 1,000,000 pixels.
	MaxImagePixels = MaxImageSide * MaxImageSide
	MaxImageSizes  = 8

	MaxVideoSeconds = 60

	// DefaultVideoAspect is the shape of a video job that names none, and of an offer that
	// declares none (V1, P5, 2026-12-12).
	DefaultVideoAspect = "16:9"
	// MaxVideoAspects is how many aspects one video offer may declare.
	MaxVideoAspects = 3
)

// videoAspects is the closed set of video shapes (V1, P5, 2026-12-12), case-sensitive.
var videoAspects = map[string]bool{"16:9": true, "9:16": true, "1:1": true}

// IsVideoAspect reports whether a is one of "16:9", "9:16" and "1:1".
func IsVideoAspect(a string) bool { return videoAspects[a] }

// IsVideoResolution reports whether r is one of the video tiers "480p", "720p" and "1080p".
func IsVideoResolution(r string) bool { return videoResolutions[r] }

// VideoAspects are the shapes a video offer makes: its declared aspects, else 16:9.
func (o ModelOffer) VideoAspects() []string {
	if len(o.Aspects) == 0 {
		return []string{DefaultVideoAspect}
	}
	return o.Aspects
}

// MakesAspect reports whether a video offer makes clips of aspect a.
func (o ModelOffer) MakesAspect(a string) bool {
	for _, x := range o.VideoAspects() {
		if x == a {
			return true
		}
	}
	return false
}

// videoResolutions is the closed set of video tiers (P5).
var videoResolutions = map[string]bool{"480p": true, "720p": true, "1080p": true}

// IsChatModality reports whether m files as chat: empty (back-compat), "chat" or its alias
// "text". Pickers that offer a model for conversation allow these and nothing else, so a new
// modality never lands in them by default.
func IsChatModality(m string) bool { return m == "" || m == ModalityChat || m == modalityTextAlias }

// IsMedia reports whether m is a media modality (image or video).
func IsMedia(m string) bool { return m == ModalityImage || m == ModalityVideo }

// ImagePixels is the exact pixel count of a w x h image: what the ledger records (P2).
func ImagePixels(w, h int) int64 { return int64(w) * int64(h) }

// Megapixels converts a pixel count to megapixels without rounding.
func Megapixels(px int64) float64 { return float64(px) / MegapixelPixels }

// PerUnit reads a price stored per 1,000,000 units as a price per unit (P3).
func PerUnit(per1M float64) float64 { return per1M / 1e6 }

// sizeRe is "WxH" in plain ASCII digits, no sign, no leading zero, no spaces.
var sizeRe = regexp.MustCompile(`^([1-9][0-9]{0,3})x([1-9][0-9]{0,3})$`)

// ParseImageSize parses one declared image size and checks it against P4: each side
// MinImageSide..MaxImageSide and a multiple of 8, at most MaxImagePixels.
func ParseImageSize(s string) (w, h int, ok bool) {
	m := sizeRe.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, false
	}
	w, _ = strconv.Atoi(m[1])
	h, _ = strconv.Atoi(m[2])
	side := func(n int) bool { return n >= MinImageSide && n <= MaxImageSide && n%imageSideStep == 0 }
	if !side(w) || !side(h) || ImagePixels(w, h) > MaxImagePixels {
		return 0, 0, false
	}
	return w, h, true
}

// DefaultSize is an image offer's default size: the first one it declared (P4).
func (o ModelOffer) DefaultSize() string {
	if len(o.Sizes) == 0 {
		return ""
	}
	return o.Sizes[0]
}

// MediaUnitPrice is the price per 1,000,000 units a media request is charged at time t: the
// ACTIVE OUTPUT price, never price_in (P3).
func (o ModelOffer) MediaUnitPrice(t time.Time) float64 {
	_, out, _, _ := o.ActivePrice(t)
	return out
}

// mediaFieldsPresent lists, in a fixed order, the media fields the offer carries.
func (o ModelOffer) mediaFieldsPresent() (image, video []string) {
	if len(o.Sizes) > 0 {
		image = append(image, "sizes")
	}
	if o.MinPerImage != nil {
		image = append(image, "min_per_image")
	}
	if o.UpstreamMinPerImage != nil {
		image = append(image, "upstream_min_per_image")
	}
	if o.Resolution != "" {
		video = append(video, "resolution")
	}
	if o.Audio {
		video = append(video, "audio")
	}
	if o.MaxSeconds != 0 {
		video = append(video, "max_seconds")
	}
	if len(o.Aspects) > 0 {
		video = append(video, "aspects")
	}
	if o.MinPerClip != nil {
		video = append(video, "min_per_clip")
	}
	if o.UpstreamMinPerClip != nil {
		video = append(video, "upstream_min_per_clip")
	}
	return image, video
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// mediaOfferError is OfferError's media part, judged on the signed claim before Normalize:
// media fields belong to media offers only, and a media offer must be a complete declaration
// (shape AND per-file minimum, S7) inside the P4/P5 bounds. "" when acceptable.
func (o ModelOffer) mediaOfferError() string {
	kind := o.Modality
	if kind == "" || kind == modalityTextAlias {
		kind = ModalityChat
	}
	imageFields, videoFields := o.mediaFieldsPresent()
	foreign := append(imageFields, videoFields...)
	switch kind {
	case ModalityImage:
		foreign = videoFields
	case ModalityVideo:
		foreign = imageFields
	}
	if len(foreign) > 0 {
		return fmt.Sprintf("%s offer %q cannot carry %s", kind, o.Model, foreign[0])
	}
	if !IsMedia(kind) {
		return ""
	}
	var missing []string
	if kind == ModalityImage {
		if len(o.Sizes) == 0 {
			missing = append(missing, "sizes")
		}
		if o.MinPerImage == nil {
			missing = append(missing, "min_per_image")
		}
	} else {
		if o.Resolution == "" {
			missing = append(missing, "resolution")
		}
		if o.MaxSeconds == 0 {
			missing = append(missing, "max_seconds")
		}
		if o.MinPerClip == nil {
			missing = append(missing, "min_per_clip")
		}
	}
	if len(missing) > 0 {
		return fmt.Sprintf("%s offer %q is missing %s: a media offer is a complete declaration of its shape and prices", kind, o.Model, strings.Join(missing, " and "))
	}
	if !finite(o.PriceIn) || !finite(o.PriceOut) {
		return fmt.Sprintf("%s offer %q: a price must be a finite number", kind, o.Model)
	}
	for _, w := range o.Schedule {
		if !finite(w.In) || !finite(w.Out) {
			return fmt.Sprintf("%s offer %q: a window price must be a finite number", kind, o.Model)
		}
	}
	if kind == ModalityImage {
		return o.imageShapeError()
	}
	return o.videoShapeError()
}

func (o ModelOffer) imageShapeError() string {
	if len(o.Sizes) > MaxImageSizes {
		return fmt.Sprintf("image offer %q declares %d sizes: at most %d", o.Model, len(o.Sizes), MaxImageSizes)
	}
	seen := map[string]bool{}
	for _, sz := range o.Sizes {
		if _, _, ok := ParseImageSize(sz); !ok {
			return fmt.Sprintf("image offer %q has an invalid size %q: want WxH, each side %d to %d and a multiple of %d", o.Model, sz, MinImageSide, MaxImageSide, imageSideStep)
		}
		if seen[sz] {
			return fmt.Sprintf("image offer %q declares the duplicate size %q", o.Model, sz)
		}
		seen[sz] = true
	}
	if v := *o.MinPerImage; !finite(v) || v < 0 {
		return fmt.Sprintf("image offer %q: min_per_image must be a finite number at least 0", o.Model)
	}
	if p := o.UpstreamMinPerImage; p != nil && (!finite(*p) || *p < 0) {
		return fmt.Sprintf("image offer %q: upstream_min_per_image must be a finite number at least 0", o.Model)
	}
	return ""
}

func (o ModelOffer) videoShapeError() string {
	if !videoResolutions[o.Resolution] {
		return fmt.Sprintf("video offer %q has resolution %q: want 480p, 720p or 1080p", o.Model, o.Resolution)
	}
	if o.MaxSeconds < 1 || o.MaxSeconds > MaxVideoSeconds {
		return fmt.Sprintf("video offer %q has max_seconds %d: want 1 to %d", o.Model, o.MaxSeconds, MaxVideoSeconds)
	}
	if len(o.Aspects) > MaxVideoAspects {
		return fmt.Sprintf("video offer %q declares %d aspects: at most %d", o.Model, len(o.Aspects), MaxVideoAspects)
	}
	seenAspect := map[string]bool{}
	for _, a := range o.Aspects {
		if !videoAspects[a] {
			return fmt.Sprintf("video offer %q has aspect %q: want 16:9, 9:16 or 1:1", o.Model, a)
		}
		if seenAspect[a] {
			return fmt.Sprintf("video offer %q declares the duplicate aspect %q", o.Model, a)
		}
		seenAspect[a] = true
	}
	if v := *o.MinPerClip; !finite(v) || v < 0 {
		return fmt.Sprintf("video offer %q: min_per_clip must be a finite number at least 0", o.Model)
	}
	if p := o.UpstreamMinPerClip; p != nil && (!finite(*p) || *p < 0) {
		return fmt.Sprintf("video offer %q: upstream_min_per_clip must be a finite number at least 0", o.Model)
	}
	return ""
}

// normalizeMedia is Normalize's media part: media is priced on the output side only, carries
// no chat capabilities and no context window (P3, P6).
func (o *ModelOffer) normalizeMedia() {
	o.PriceIn = 0
	for i := range o.Schedule {
		o.Schedule[i].In = 0
	}
	o.Capabilities = nil
	o.Ctx, o.CtxEstimated = 0, false
}
