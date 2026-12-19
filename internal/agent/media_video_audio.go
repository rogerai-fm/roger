package agent

// media_video_audio.go: the always-audio list (docs/media-api.md N10). Some video upstreams
// return an AAC track whether asked or not; a silent offer for them would make every clip
// unusable (R3: AAC if and only if the offer says audio). Matched on the full model id, exactly.

// alwaysAudioVideo are the model ids known to return sound whether asked or not (live
// 2026-12-09 and 2026-12-12).
var alwaysAudioVideo = map[string]bool{
	"x-ai/grok-imagine-video-1.5-lite": true,
}

// AlwaysAudioVideo reports whether model is on the always-audio list (N10).
func AlwaysAudioVideo(model string) bool { return alwaysAudioVideo[model] }
