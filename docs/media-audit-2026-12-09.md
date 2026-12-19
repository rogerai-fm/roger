# Media spec audit, 2026-12-09

Three independent reviewers (security, money, spec quality and rollout) audited docs/media-api.md and
features/media/*.feature against origin/main e6904543c. Nothing was edited during the audit. No paid APIs called.

Verdict: **not ready to approve.** The design holds up (broker-measured meter, holds, fail-closed
screening, SSRF guards, job id handling were all called out as good), but 7 critical issues must be
fixed in the specs first, and the specs have no rollout controls at all.

## Critical

1. **Sync image wait breaks the Cloudflare cap** (all three reviewers). T5 = 180 s, but non-stream relays are held under 90 s (tunnel.go nonStreamRelayWait, now_hardening_test.go, features/voice/relay_timeout.feature). Cloudflare drops the client at about 100 s while the broker settles: the caller pays for an image they never got. Fix: images use the job API like video, with an optional sync wait of at most 85 s.
2. **Screened pixels are not the delivered bytes** (security). R5 returns bytes unchanged, and image_results accepts data after PNG IEND and JPEG COM segments; video passes udta/uuid boxes and unreferenced mdat. A station can smuggle unscreened content (even a ZIP) behind a clean frame. Fix: re-encode images and remux video from exactly what was screened, or strict allowlist parsing that rejects any trailing or unknown data.
3. **Adult sexual content, nudity and real-person likeness are not screened** (rollout). The text screen knows S1..S8 only (moderation.go:115-122); media_moderation maps the image screen to the same list. Conflicts with App Store 1.1.4 and 1.2. Fix: a media policy with those categories, blocked by default.
4. **No rollout controls** (rollout). No flag, kill switch, allowlist or house-only gate anywhere. The first deploy would open media to every operator and account.
5. **Hold sweep double refund** (money). Holds are swept after 10 min (holdsweep.go:13); video runs up to 20 min; Finalize (postgres.go:1175) adds back the held amount without checking the hold row exists. A late success refunds the hold twice and pays the station. Fix: settle from the hold row like SettleEdge (postgres.go:1262), job-owned holds outside the generic sweep, compare-and-set job state.
6. **Curated house stations lose money on small outputs** (money). OpenRouter bills flat per image or clip in many cases (qwen-image-3 cost $0.03 at 4.3 MP). At 256x256 we would charge 0.0004 against $0.03. The C2 alarm does not stop it. Fix: minimum billable size per image and length per clip, or per-size pricing; auto off-air after K underwater jobs; daily cap on the house OpenRouter key.
7. **Free video is a free file host** (security). V8 caps active jobs only, V7 allows unlimited downloads for 24 h, free offers have no hold. A self-dealing operator can store and serve 256 MiB files at our cost. Fix: caps on stored bytes, succeeded jobs and downloads per account per day; self-dealing jobs refused or counted separately; no anonymous media.

## High

- **Price ceilings**: pricesafety.go caps non-search offers at 100 per 1M units, so every real media price is refused; bypassing it would leave media with no ceiling. Add per-modality ceilings, a broker-enforced `max_price` request field, a default cap.
- **Blocked or failed output costs us money with no bound**: refunds on flagged output while the house station pays OpenRouter. STT already charges on flagged output (audio.go:448). Add a per-account flagged-output counter with cooldown and lockout; decide charge vs refund.
- **MP4 meter can be inflated**: mvhd/tkhd are station-written. Measure from frame durations (stts/trun) and SPS resolution; reject edit lists; reject decoded vs header size mismatch for images; charge duplicate files (same sha256) once.
- **Untrusted video decoding**: decode in a sandboxed process with memory, CPU, frame-count and fps limits.
- **Frame sampling is predictable**: sample every keyframe plus 2 fps with a random offset on the presentation timeline; allow only video and sound tracks; screen audio through STT.
- **CSAM evidence**: whole MP4s inline in a Postgres row and a 500-row admin query will exhaust memory. Store encrypted in an evidence bucket by reference; quarantine and retry on preserve failure; record node, owner, node IP, model, sha256. Legal sign-off, and legal review before any vendor sees possible CSAM.
- **/v1/models**: listing media there breaks OpenAI-compatible clients. Keep it chat-only; media through `?modality=`.
- **Owner required**: media stations must have a signed-in owner (copy search OR1), so strikes land on an account.
- **Mixed registrations**: a node adding an image offer to its chat registration loses chat on an older broker. Brokers deploy first; media runs on a separate node identity; the iOS ShareWire signed-bytes builder must follow any change to signing.
- **Grants count tokens**: media grants would be unlimited. Count credits or units.
- **Idempotency**: add Idempotency-Key on submits; keep job state in Postgres in the same transaction as the hold.

## App Store (Apple guidelines read live 2026-12-08)

1.2 names AI content creation apps: needs filtering, in-app report with timely response, block abusive users, published contact. 1.2.1(a) and 4.7.5: age gate for content above the app's rating. 5.1.2(i): explicit consent before personal data goes to third-party AI. Not confirmed: whether the rating questionnaire has a specific generative-AI item.

## Medium and low

Status code for "no station" differs (video 404, image 503); video rounding contradicts cost_precision; image side and aspect tolerance missing; about 85 MiB sync responses; more back-compat sites (internal/client/market_list_test.go, features/cli/market_listing_kinds.feature, agent pickers deny-lists in internal/tui/agent_local.go and internal/webui/agent.go); /market folding of image and video under one id; thinner video auth coverage; no caller privacy doc; video content headers (nosniff, attachment, no-store); prompt kept 7 days in job records; several untestable scenarios. Full detail in the reviewer reports summarized here.
