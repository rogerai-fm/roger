// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 RogerAI
//
// This file is part of the RogerAI node-agent protocol + usage-receipt SDK, released
// under the Apache License 2.0 so anyone can implement a compatible node or verify a
// receipt independently. The rest of the RogerAI platform is licensed separately (see
// LICENSING.md). Do not add platform logic to this file.

package protocol

// media_wire.go is how a generated file moves from the station to the broker (media slice 2,
// features/media/media_delivery.feature, docs/media-api.md D and Z2). The station keeps the
// files it made; the broker asks for one over the station's outbound poll and the station sends
// it back as ordered chunk POSTs, each answered only after the broker has written it onward.

const (
	// PathMediaFetch marks a polled Job as a fetch of one stored file, never an upstream call.
	PathMediaFetch = "/rogerai/media/fetch"
	// MediaChunkPath is where a station POSTs the bytes of a fetch, one chunk per POST.
	MediaChunkPath = "/agent/media/chunk"
	// MediaChunkMax is the largest chunk a station may POST (8 MiB), under the edge's body cap.
	MediaChunkMax = 8 << 20
)

// MediaFetch is the body of a PathMediaFetch job: send Length bytes of the job's file Index,
// starting at byte Offset, to MediaChunkPath under the fetch id.
type MediaFetch struct {
	Fetch  string `json:"fetch"`
	Job    string `json:"job"`
	Index  int    `json:"index"`
	Offset int64  `json:"offset"`
	Length int64  `json:"length"`
}

// MediaRangeSignedBody is what a signed media content GET that carries a Range header signs in
// place of its empty body: "Range: " followed by the header value exactly as sent. The canonical
// request keeps its shape (CanonicalRequest over method, path, timestamp and this body hash), so a
// GET without Range is signed and verified as before (docs/media-api.md T7).
func MediaRangeSignedBody(rangeHeader string) []byte { return []byte("Range: " + rangeHeader) }
