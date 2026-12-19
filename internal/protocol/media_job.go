// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 RogerAI
//
// This file is part of the RogerAI node-agent protocol + usage-receipt SDK, released
// under the Apache License 2.0 so anyone can implement a compatible node or verify a
// receipt independently. The rest of the RogerAI platform is licensed separately (see
// LICENSING.md). Do not add platform logic to this file.

package protocol

// media_job.go is how a media job reaches a station and how the station answers it (media
// slice 4, docs/media-api.md I1, N2-N4, N7; features/media/node_share.feature). The broker
// builds the job body from the caller's request; the station asks its upstream, keeps the
// files it made (the broker hosts nothing), and answers with the facts of each file only:
// index, sha256, length and media type. The bytes travel later, on a fetch (media_wire.go).

const (
	// PathImages is the job path of an image job: an image share answers it, nothing else does.
	PathImages = "/v1/images/generations"
	// PathVideos is the job path of a video job.
	PathVideos = "/v1/videos"

	// MaxImageN is the most images one job may ask for (I2).
	MaxImageN = 4
	// MaxImageFileBytes and MaxVideoFileBytes bound one generated file (D, N5).
	MaxImageFileBytes = 16 << 20
	MaxVideoFileBytes = 256 << 20

	// Media job reasons a station reports in MediaJobResult.Reason.
	MediaReasonStationError = "station_error"       // the upstream failed or answered something unusable
	MediaReasonUnavailable  = "station_unavailable" // the station's own budget or disk cap is reached
	MediaReasonRefused      = "refused"             // the job asked for something the offer does not serve
)

// MediaImageJob is the body of an image job. The broker builds it from the caller's request
// and fills the offer's default size, so every field is present (I1, I2).
type MediaImageJob struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
	N      int    `json:"n"`
	Size   string `json:"size"`
}

// MediaVideoJob is the body of a video job (V1 to V5, N3). The broker builds it from the
// caller's request and the station it picked: every field is present, so the station is told
// the length, shape, tier and sound it must make, and refuses, calling nothing, a job its offer
// does not declare.
type MediaVideoJob struct {
	Model      string `json:"model"`
	Prompt     string `json:"prompt"`
	Seconds    int    `json:"seconds"`
	Aspect     string `json:"aspect"`
	Resolution string `json:"resolution"`
	Audio      bool   `json:"audio"`
}

// MediaFile is one generated file as its station reports it: never its bytes.
type MediaFile struct {
	Index     int    `json:"index"`
	SHA256    string `json:"sha256"`
	Bytes     int64  `json:"bytes"`
	MediaType string `json:"media_type"`
}

// MediaJobResult is the JobResult body of a media job: the facts of every file kept, in index
// order, or the reason there are none.
type MediaJobResult struct {
	Files  []MediaFile `json:"files,omitempty"`
	Reason string      `json:"reason,omitempty"`
	// UpstreamCost is what the upstream reported it billed for this job (OpenRouter usage.cost),
	// when it reported a usable number (C2). It travels outside the node-signed receipt and is
	// never billed: the broker reads it only for the underwater alarm and the off-air rule. A
	// failed job carries it too when the upstream billed before the failure.
	UpstreamCost *float64 `json:"upstream_cost,omitempty"`
	// Error is a station error's redacted detail (502); callers never see it.
	Error string `json:"error,omitempty"`
}
