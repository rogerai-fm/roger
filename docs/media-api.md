# Media generation: image and video as marketplace modalities

Status: SPEC v3.4, approved by the founder 2026-12-09. Slices 1 (protocol), 2 (delivery), 3 (image jobs and money), 4 (the station image adapter and the image CLI) and 5 (listings, L1 and L2) are built and dark, and so are the pre-enable items: measured-size metering and media reports (items 2 and 3), the underwater off-air rule and scenario wiring (items 4 and 5), the 24 hour cap raise delay and the private-band switch gate. v3 = v2 plus the share-time media declaration (section S) and the fixes from the v2 re-audit (section Z). v3.1 = v3 with the operator allowlist removed and an admin per-model media off switch added (F1). v3.2 = v3.1 plus the four live-check findings the founder approved the same day (N2, N9, N10, R3, S6). v3.3 = v3.2 plus the founder rulings of the same evening: 1 MP = 1,000,000 pixels (P2), no curated markup on media and a separate declared upstream cost on every curated media offer (C1, Z6), more allowed MP4 top-level boxes (R3), video tiers keyed by resolution and audio (P5), generation/image and generation/video reserved to media offers (P6), the media wire under Apache-2.0 (P9), CSAM preservation 1 year (Z7) and the default limits decided. v3.4 (2026-12-09): the daily cap can be raised by its owner after a paid top-up (F4); house stations' real upstream cost is never public (L4). v3.4 review fixes (2026-12-09): a file settles when its bytes match (Z1), the verify pass reads files nobody fetched, a terminal change returns the hold in the same transaction (M6), an admin's account cap is the owner's ceiling (F4a), long-polls are capped across instances (Z5), the house cost hiding fails closed (L4). Blocked stations (B1 to B11, iOS 1.5, founder approval 2026-12-10) are built and dark. v3.5 (2026-12-12, video phase V0, spec only): the founder's video rulings of 2026-12-12 (aspect, resolution and audio on the request, the house video price and length, the paid live-check budget, garbled screen verdicts) and the plan's technical recommendations; see "Video rulings (2026-12-12)" below. The fields marked "proposed" there (the `aspects` listing field and the refusal codes) await founder approval with the rest of V0.
Specs: `features/media/*.feature`. Step definitions come after approval, RED first.
v1 (2026-12-09) was audited the same day (docs/media-audit-2026-12-09.md) and revised into this v2.

## Founder rulings

- 2026-12-12, video phase V0 (written in as v3.5, details in "Video rulings (2026-12-12)"): (1) every technical recommendation of the video plan (~/PLAN-rogerai-media-video-2026-12-12.md) is accepted; (2) the video request takes an optional `aspect` ("16:9", "9:16" or "1:1", default "16:9"), offers declare the aspects they make, and the broker routes only to stations that make the asked aspect; (3) the video request takes optional `resolution` and `audio`, the broker routes only to matching stations, and when they are omitted it picks the cheapest matching tier; (4) the house price of x-ai/grok-imagine-video-1.5-lite at 480p is 0.05 per second, replacing the 0.03 of 2026-12-09; the house price of other tiers is OPEN until the live check (rule: upstream cost per second x 2.5, rounded up to the cent); (5) the house max_seconds is 15, if the live check shows the model takes 15 s, else the model's own maximum; (6) up to $5.00 of paid live checks on the house key; (7) media keeps chat's verdict rules for a garbled classifier answer (X2).
- 2026-12-10 (Miguel), after the merge review, one by one, second part: (Q6) a grant may carry its own media prices, a price per megapixel for images and a price per second for video, and an added grant with a price for the job's modality prices that job (M10, built); (Q7) a grant's media price is charged exactly, with no station minimum (M10, built); (Q8) csam report rows stay at 90 days in the code until counsel rules; the spec target stays 1 year (Z7); (Q9) a JPEG's EXIF orientation is read, so a picture stored sideways is measured as it is shown (R1, built); (Q10) a file with either side under half of the requested side is unusable (R1, built); (Q11) a report on someone else's job keeps recording no link, for counsel to confirm (X5); (Q12) the public callsign is enough as the station's public name; there are no separate station names (C10).
- 2026-12-10 (Miguel), after the merge review, one by one: (Q1) an off-air station comes back on air when its operator re-shares with any change to a media price, minimum, list or floor, however small (C2, unchanged); (Q2) an owner's raise of the daily media cap up to the broker default applies at once, and only the part above the default waits 24 hours (F4a); (Q3) when an admin puts a station back on air, its count of underwater jobs starts over (C2, already built); (Q4) the job status and the CLI name the station by the public callsign the listings show, never a station that is not publicly listed, never its address or error text (C10); (Q5) a reported upstream cost above 10 times the job's hold is ignored as hostile and audited; a free job has no such ceiling and its cost is recorded as free (C2).
- 2026-12-09, second review of slice 2 (technical defaults set by the build lead, founder-reviewable in Z1/Z2): the station read budget scales with the chunk at the 64 KiB/s floor; Range opens once a full fetch is complete, before settlement is recorded; a live forward renews its claim.
- 2026-12-09 (Miguel), evening: (1) a non-media offer cannot claim generation/image or generation/video; (2) 720p silent and 720p with audio are separate video tiers; (3) house media stations declare their real upstream cost separately from the posted house price; (4) `skip`, `sidx`, `styp` and `mfra` join `uuid` and `free` as allowed MP4 top-level boxes; (5) third-party curated media gets no 1.10x markup: the operator types its own media price and RogerAI's cut is the platform fee; (6) the media wire constants and wire types are Apache-2.0; (7) 1 MP = 1,000,000 pixels; (8) reported CSAM is preserved 1 year, not 90 days (still a legal OPEN item); (9) default limits confirmed: 20.00 credits per day per account, 2 GiB of downloads per day per account, 5 full fetches per file, 20 GiB station disk cap. Who may change the switches stays open. Written in as v3.3.
- 2026-12-09 (Miguel): house media prices are round per-item numbers set by the founders, not 1.10x the upstream (section Z6). The text curated 1.10x rule is unchanged for now (it is being audited).
- 2026-12-09 (Miguel): the four live-check findings are approved (Gemini on the images route, size mapping in the node, always-audio upstreams, top-level `uuid` and `free` boxes). Written in as v3.2.
- 2026-12-08 (Miguel): media works on off-the-shelf models first (OpenRouter: grok-imagine, qwen-image, wan). Our own ComfyUI/Flux stations later.
- 2026-12-09 (Miguel), v3.4: the daily media cap can be raised by the account owner, free, up to 100.00 credits a day, once the account has made at least one paid top-up; higher only by an admin; no paid unlock. House stations' real upstream cost is never shown publicly.
- 2026-12-09 (Miguel): images metered **per megapixel**, video **per second**.
- 2026-12-09 (Miguel), after the audit:
  1. Background jobs, not a held request. No synchronous wait for any media.
  2. Generated output is **not screened**, the same as TTS audio today. The prompt is still screened.
  3. Content rules (adult content, likeness) come later. Not in this phase.
  4. Media is **allowed or not per model**. Amended the same day: this is NOT an admin flipping a
     model on the broker. The operator declares it, deliberately, when sharing the model, and must
     give media pricing that is separate from the model's token pricing (section S).
  5. Fix the hold-sweep double refund.
  6. Fix the economics so house stations do not lose money on small outputs.
  7. **The broker does not host media.** The station keeps the files it generated. The broker relays them to the caller on request and never stores them.

- 2026-12-09 (Miguel), exposure: admins can switch media off on any model at any time. Any provider
  may share a model with media, or with text and media, without being on any list of approved
  operators.

Consequence of rulings 2 and 4 together: output is unscreened and any operator can declare media. Until
content rules land, exposure is held by the per-modality kill switches, the admin per-model off switch and
the optional consumer allowlist in section F (media off on first deploy), not by gating who may serve.

## Why

A chat station cannot carry media. Live test 2026-12-08 with the house OpenRouter key: `qwen/qwen-image-3`
works only on OpenRouter `POST /api/v1/images` (1792x2400 PNG, 75 s, 7.9 MB reply, $0.03 reported cost).
The chat relay's `completionText` (recount.go) reads text only, so an image reply on chat is a void plus a
recount over-report strike. Media needs its own modality, meter and delivery path.

## Shape

```
POST   /v1/images/generations        202 {id:"img_...", status:"queued", hold, ...}
POST   /v1/videos                    202 {id:"vid_...", status:"queued", hold, ...}
GET    /v1/images/{id}[?wait=S]      status (long-poll up to 25 s)
GET    /v1/videos/{id}[?wait=S]
GET    /v1/images/{id}/content/{i}   the i-th image, streamed from the station through the broker
GET    /v1/videos/{id}/content       the mp4, streamed the same way
DELETE /v1/images/{id}, /v1/videos/{id}   cancel while queued
```

Same spine as voice and search (`audioRelayCore`: auth, rate limits, prompt moderation, `pickFor` modality
isolation, resolvePricing, holds, settle, receipt VerifyNode + BindsTo, X-RogerAI-* headers). New: a job
record, a streamed fetch from the node, a streaming meter, the media flag.

## Pinned decisions (all await founder approval)

### P: protocol (offer_modality.feature)
- P1 Modalities `image` and `video`. Units derived, never trusted: `megapixel`, `second`. Enum closed, case-sensitive.
- P2 One megapixel is 1,000,000 pixels (founder ruling 2026-12-09). A 1024x1024 image is 1.048576 MP. The ledger records exact pixels; video records milliseconds.
- P3 Prices stored per 1,000,000 units like every modality, shown per megapixel, per 1024x1024 image, and per second. Media is priced on the output side only: `price_in` is forced to 0, and the active output price is the one charged.
- P4 Image offer `sizes`: 1 to 8 "WxH" entries, each side 256..4096 and a multiple of 8, at most 16,777,216 pixels (4096 x 4096) each, no duplicates. First is the default.
- P5 Video offer: `resolution` (`480p`, `720p`, `1080p`), `audio` (bool), `max_seconds` (1..60) and `aspects` (2026-12-12: the shapes the station makes, 1 to 3 distinct values from "16:9", "9:16" and "1:1", in the closed, case-sensitive set; the CLI's `--aspects` defaults to `16:9`, and a video offer without the field is refused like any incomplete declaration, S7). One tier per offer. A tier is the model plus resolution plus audio: 720p silent and 720p with audio are two tiers and may both be declared; the same model, resolution and audio twice is refused. The aspect is not part of the tier and does not change the price: one offer makes every aspect it lists at its one price. `aspects` is covered by the registration signature (P7).
- P6 Category derived: `generation` (already in taxonomy.go), subcategory `image` or `video`. Only a media offer carries those two subcategories: a chat or other non-media offer that claims generation/image or generation/video keeps the category and loses the subcategory (features/categories/offer_taxonomy.feature, amended 2026-12-09).
- P7 Every field that sets a hold or a charge (sizes, resolution, audio, max_seconds, min charges) IS covered by the node's registration signature. Because an older broker would then reject the whole registration, a media offer must be registered under its own node identity, never mixed into a chat registration, and brokers deploy before nodes. The iOS ShareWire signed-bytes builder must follow this.
- P8 A media station must have a signed-in owner (as search OR1), so accountability lands on an account.
- P9 The media wire is part of the Apache-2.0 node protocol (LICENSING.md): `internal/protocol/media.go` (modalities, units, the offer shape rules) `internal/protocol/media_wire.go` (the fetch job and chunk wire) and `internal/protocol/media_job.go` (the media job body, the file facts a station reports, slice 4) carry the Apache-2.0 header. Broker-only logic stays outside them.

### S: declaring media when sharing (node_share.feature, offer_modality.feature)
- S1 A model serves generated media only if the operator says so when sharing it, with an explicit flag: `--media image`, `--media video`, or `--media image,video`. There is no default and nothing is inferred. A share without `--media` is text only, exactly as today. For now `--media image,video` is refused (N11, 2026-12-12).
- S2 `--media` requires media pricing, separate from token pricing: image needs `--price-per-mp` and `--min-per-image`; video needs `--price-per-second`, `--min-per-clip`, `--resolution`, `--max-seconds` (and optional `--audio`, and optional `--aspects`, default `16:9`, 2026-12-12). Image also takes `--sizes`. Missing any: the share refuses to start and names what is missing. Media price flags without `--media`: refused too, so nobody prices media by accident.
- S3 Token prices (`--price-in`, `--price-out`) never apply to media, and media prices never apply to text.
- S4 In a terminal, the first share with `--media` shows a one-time confirmation: what will be served, the media prices next to the token prices, the per-1024x1024-image and per-5-second-clip price, and that RogerAI does not screen generated output. `--yes` skips it for scripts. The declaration is saved with the share's config, so restarts keep it; changing or removing it needs the flag again (`--media none` turns it off).
- S5 Detection may SUGGEST media (for example when the upstream's model list says it outputs images), never enable it.
- S6 A model that does both text and media (for example a Gemini image model; its media side is served on the images route by `openai-images`, N2) is shared once. The CLI registers the text offer as today and the media offer(s) under a sibling node identity derived from the station (P7), so the operator never handles two identities and an older broker never loses the text offer.
- S7 A media offer can only come from a declared share. The broker refuses a media offer whose signed registration lacks the media fields and pricing (S2), whatever the model id.

### F: exposure controls (media_flags.feature)
- F1 **Admin per-model media switch (off switch).** Whether a model serves media is the operator's declaration at share time (section S). Separately, an admin (X-Roger-Admin, same auth as the other switches) can switch media off for any model id at any time, for `image`, `video` or both, and turn it back on. Default: no model is switched off. Matching is on the full model id, exact and case-sensitive. While a model is switched off: new submits for it are 503 "media is paused for this model" with no hold; its queued jobs fail with `media_disabled` and a full refund; running jobs finish and deliver; status and content fetches keep working; its media offers leave `?modality=` listings and /market within 5 seconds; stations may still register it (the declaration is kept) but get no jobs for it; its text offers are not affected at all. Each change is written to the admin audit log with who and when; a refused change from a caller without admin auth is audited at most once per caller address per minute, so it cannot grow the table. The switch states are not public.
- F2 **Kill switch per modality** (`image`, `video`). Off: new submits are 503 with no hold; queued jobs fail with `media_disabled` and a full refund. Running jobs finish and deliver. Status and content fetches keep working.
- F3 Optional consumer allowlist. When on, only listed accounts may submit media jobs (others 403, no hold).
- F3b Removed 2026-12-09 (founder): no operator allowlist. Any signed-in owner who declares media with pricing at share time (S1, S2) may serve it. Owner required (P8) and the broker check on the declaration (S7) still apply.
- F4 Per-account daily media spend cap, default 20.00 credits, counted with open holds. Over it: 429 before any hold. Separate from and in addition to the monthly cap.
- F4a **Owner self-raise (founder ruling 2026-12-09).** Each account has a daily media cap: the broker default (20.00) unless the owner or an admin set one. The owner sets it with `POST /v1/media/cap {"daily_cap": X}`, a signed request or web session of the account itself (never a grant key, never a frequency code). Lowering to any value from 0.00 up is always allowed. Raising above the broker default is allowed only once the account has made at least one paid top-up (a Stripe checkout or an Apple in-app purchase credited to that account; seed credit, grant credit and admin credit do not count), and only up to 100.00 credits a day; above that is 403 "ask support to raise it further". An admin may set any account's cap to any finite value >= 0 through /admin/media. A lower takes effect on the next submit. A raise waits 24 hours (founder ruling 2026-12-10): the POST answers 202 with the cap still in force and `pending: {daily_cap, applies_at}`, and the raise applies on the first read of the cap after that time. A new raise restarts the 24 hours; a lower, or any admin change, applies at once and drops a pending raise. A raise up to the broker default applies at once (founder ruling 2026-12-10, Q2): from 5 to 20 is a 200; from 5 to 50 sets 20 at once and leaves 50 pending (202). Under an admin cap, the default counts only up to the admin's value. A raise that comes due after a refund or chargeback on the account since it was asked, or with no paid top-up left on the account, is dropped and audited. `GET` shows a pending raise. `GET /v1/media/cap` returns the account's cap, where it came from (default, owner, admin), the 100.00 self-raise ceiling and whether the account may raise. Every change is written to the audit log with who, old and new value. When an admin set the account's cap, that value is the owner's ceiling: the owner may lower it and raise it back up to the admin's value, never above (403 "an admin set this account's media cap"); only an admin can lift it. There is no paid unlock.
  - Note on the raise delay: the cap exists to bound one day's loss from a stolen account or a runaway script. Without a delay a thief holding the account's credentials could raise it to 100.00 at once. With the 24 hour delay on raises (lowering at once), chosen by the founder on 2026-12-10, the bound for a stolen paid account stays at the cap in force, 20.00 by default.
- F5 Defaults: both modality kill switches off (media off), consumer allowlist on and empty, no model switched off; any signed-in owner may declare media. Media is dark on first deploy.

### J: jobs (image_jobs.feature, video_jobs.feature)
- J1 Submit returns 202 at once with `{id, status:"queued", hold, ...}`. There is no synchronous wait.
- J2 Ids: 128-bit random, `img_` or `vid_` prefix. Malformed ids 404 without a lookup.
- J3 Status: `queued` -> `running` -> `ready` -> `expired`; or `failed`; or `cancelled`. Forward only. `failed` carries a reason code (queue_timeout, run_timeout, station_error, station_unavailable, unusable_file, station_gone, media_disabled), never station text.
- J4 Status supports `?wait=S` (1..25 s) long-poll so clients do not spin. Ordinary rate limits apply.
- J5a Media is never anonymous: a signed-out submit is 401, free stations included.
- J5 Readable only by the account that created the job (or the grant key that created it, while the grant is live). Anyone else: byte-identical 404.
- J6 Deadlines: image queue 2 min, run 5 min; video queue 5 min, run 15 min. Missed: `failed`, full refund.
- J7 Cancel only while `queued` (full refund). After dispatch 409.
- J8 At most 4 image and 3 video jobs `queued` or `running` per account. Over: 429, no hold.
- J9 `Idempotency-Key` header on submit: the same key and body within 24 h returns the same job, never a second hold.
- J10 Job state lives in Postgres, written in the same transaction as the hold and the settle. Any broker instance answers for any job.

### I: image request (image_jobs.feature)
- I1 JSON body at most 64 KiB. Kept: `model`, `prompt`, `n`, `size`, `max_price`. Everything else dropped; the broker builds the job body.
- I2 `prompt` 1..4000 code points after trim. `n` 1..4, default 1. `size` one of the offer's sizes, default the offer default.
- I3 `response_format` omitted or `b64_json` is accepted and ignored (content is fetched from the broker). `url` is 400.
- I4 `/v1/images/edits` and `/variations` are 404 this phase.

### V: video request (video_jobs.feature)
- V1 Kept: `model`, `prompt` (as I2), `seconds`, `aspect`, `resolution`, `audio`, `max_price`. Everything else is dropped; the broker builds the job body.
  - `seconds`: an integer JSON number from 1 to 60 (2.5, "5", null and 1e9 are 400). Omitted: 5, capped at the largest max_seconds among the stations that match the rest of the request (V2).
  - `aspect` (2026-12-12): exactly "16:9", "9:16" or "1:1" as a JSON string. Omitted: "16:9". Anything else is 400 `invalid_aspect` "aspect must be 16:9, 9:16 or 1:1".
  - `resolution` (2026-12-12): exactly "480p", "720p" or "1080p" as a JSON string. Omitted: no preference. Anything else is 400 `invalid_resolution` "resolution must be 480p, 720p or 1080p".
  - `audio` (2026-12-12): a JSON boolean. Omitted: no preference, the cheapest matching tier wins with or without sound. Anything else is 400 `invalid_audio` "audio must be true or false".
  - These are field rules (Z3 step 1): checked before auth, no hold.
- V2 Station match (Z3 step 8, 2026-12-12). A station matches a video job when it has a declared video offer for the model that the caller may reach (public, or the private band named by the frequency code) and that offer lists the job's aspect, has the asked resolution (if asked), has the asked audio (if asked), and has max_seconds of at least the job's seconds. The broker narrows in this order and answers for the first field that leaves no station:
  1. No video station for the model at all: the 503 that reads the same as an unknown model (unchanged).
  2. Resolution: 503 `no_station_resolution` "no video station for <model> makes <resolution> clips right now".
  3. Audio: 503 `no_station_audio` "no video station for <model> makes clips with sound right now" (audio true) or "no video station for <model> makes silent clips right now" (audio false).
  4. Aspect: 503 `no_station_aspect` "no video station for <model> makes <aspect> clips right now".
  5. Seconds: 400 `seconds_too_long` "no video station for <model> makes clips longer than <N> seconds", where N is the largest max_seconds among the stations left. A request is 400 only when no station would take that many seconds; with two stations of max 5 and max 10, a 10 s request goes to the second.
  These five come before the back-off, block and own-station rules, which then apply to the stations left as before (B6, the media back-off, the own-station 403). Nothing is held. The codes and the 503 wording are proposed with V0 and await founder approval.
- V3 Tier choice (2026-12-12). When `resolution` or `audio` is omitted, the broker picks the cheapest matching tier: the tier whose cheapest matching station would hold the least for this job (M2 at the price this caller pays, an added grant's video price included, M10). Ties go to the lower resolution, then to silent. Within the tier, the station is picked as for images. The job records the resolution, audio and aspect it got, and those are what the station is asked for and what R3 and R4 check.
- V4 A job with audio false is never served a clip with sound and a job with audio true is never served a silent clip: the station is asked for the job's audio, and a delivered clip whose sound does not match is unusable (R3), so the job fails and is refunded. The node refuses a job whose resolution, audio or aspect its offer does not declare (N3).
- V5 Status (J1): the submit body and the status carry `seconds`, `aspect`, `resolution` and `audio` as the job got them, and once the file is measured, `duration_ms`, `width` and `height`. The content path is `/v1/videos/{id}/content`.

### M: money (image_metering.feature, video_metering.feature)
- M1 Each offer has a per-unit price AND a minimum charge per file: `min_per_image` or `min_per_clip` (credits, >= 0). Per file: charge = max(min, unit price x billable units).
- M2 Hold = sum over requested files of max(min, unit price x requested units). The charge never exceeds the hold.
- M3 Billable image units = min(measured pixels, requested pixels). Billable video seconds = requested seconds if measured >= requested - 0.5 s, else measured to the millisecond. The measured duration is R4's: the stts sample sum, rounded down to the whole millisecond (2026-12-12), and since RR15 (2026-12-14) only the frames the edit shows.
- M4 `max_price` on the request (total credits) is enforced by the broker: a hold above it is 402 before dispatch. Default when omitted: 2.00 credits per image job, 10.00 per video job.
- M5 Registration ceilings: unit price at most 1.00 credit per MP and 2.00 per second; minimums at most 1.00 per image and 20.00 per clip. The existing 100-per-1M ceiling in pricesafety.go does not apply to media; these do.
- M6 **Hold ownership (fixes the double refund).** A media hold belongs to its job. The generic orphan-hold sweep skips holds tagged to a media job. Only the job state machine releases or settles it, by compare-and-set on the job state, and settle reads the held amount from the hold row it deletes (the SettleEdge pattern, postgres.go). A missing hold row means no money moves. A terminal change (failed, cancelled, expired) and the return of what is left of the hold are one transaction, and the job row is always locked before the hold row; a sweep returns any hold a finished job still has (defense in depth). Media charges never draw starter credit: they come out of paid funds and the station earns its full share.
- M7 **When money moves.** The job settles on its first successful, fully measured delivery to the caller. If the caller has not fetched within 1 hour of `ready`, the broker runs one verify pass (streams every file from the station, measures, discards) and settles on that. If the verify pass fails (station gone, unusable file), the job is `failed`, refunded, the station unpaid.
- M8 Failures before settle refund in full. The station is not paid for a failed job.
- M9 Free offers and free windows are $0: no hold, no money rows, one $0 metering receipt.
- M10 Grants count media in credits (not tokens). Seed credits cannot pay for media. A grant's chat price (per 1M tokens) never prices media. A grant may carry its own media prices (founder rulings 2026-12-10, Q6 and Q7): `price_per_mp` for images and `price_per_second` for video, given per unit and stored per 1,000,000 units like an offer's price. A media job by an account that added a live grant covering the station and model, with a price for the job's modality, is held and settled at exactly that price, with no station minimum; the cheapest such grant wins, and a grant at its cap or ended gives no price. The job records the grant (`added_grant`), its receipts name it, and the account that made the job still reads it (J5 is unchanged: the bearer field stays the read key). A grant with no media price for the modality does not cover it: the station's media price and minimum apply, and a grant priced on input only, or an added free grant, does not make media free. A grant with any media price, even 0, is never marked free, and a grant priced on media only never prices chat (review fixes 2026-12-11). A grant priced on media only is a priced grant: never a bare API key (P5), and it does not cover chat. Media prices are held to the media price ceilings, are never negative, can only go down on an edit, and adding a modality is a reprice with a new secret (P17). A free grant key and self-use stay free on media. Grant usage counts credits spent as well as tokens (founder ruling 2026-12-11): every settled media file and every priced chat request served through a grant (the bearer key, or the grant the caller added that priced it) adds its charge to the grant's credits for the UTC day and month. A grant may carry a daily and a monthly cap in credits (`daily_credit_cap`, `monthly_credit_cap`, 0 = none, at most 1,000,000), which covers chat and media in one measure; token caps still count chat tokens only. A grant at any of its caps gives no price, media included (P19), and a bearer key at a cap is refused. Free and self-use requests add no credits. Credit caps may go up or down on an edit, since they protect the owner.
- M11 Fee, payout hold, reserve and monthly cap rules are unchanged.

### D: delivery, no hosting (media_delivery.feature)
- D1 The broker **never writes media bytes to disk or to any store**, and never puts them on the shared bus as a whole. Bytes move station -> broker -> caller as a stream, in bounded chunks.
- D2 The station keeps each generated file for 24 hours after `ready`, then deletes it. After that the job is `expired` (410 to the owner).
- D3 `GET .../content` asks the station for the file over the node's existing outbound connection (the node dials out; its address never reaches the caller) and streams it through. Station offline: 503 with Retry-After, no charge. Station gone past the window: 410.
- D4 While streaming, the broker computes sha256 and checks it against the node-signed receipt, and runs the meter parsers. Mismatch or unusable: the stream is aborted and the file counts as unusable.
- D5 Each file may be fetched at most 5 times. Per account, at most 2 GiB of media fetched per day. Over either: 429.
- D6 Response headers: correct Content-Type, `X-Content-Type-Options: nosniff`, `Content-Disposition: attachment`, `Cache-Control: private, no-store`, single Range supported (206), no cookies honored on the credentialed console origin. Web downloads use the signed key, never the session cookie (founder ruling 2026-12-10): a valid session cookie from an allowed Origin gets the same 404 as a missing job.
- D7 Per-file limits: image 16 MiB, video 256 MiB, enforced while streaming.

### R: results (image_results.feature, video_results.feature)
- R1 Images: PNG, JPEG or WebP by magic bytes; declared type must agree. Width and height from the header, 1..4096 per side and at most 16,777,216 pixels. Animated images unusable. A side under half of the requested side is unusable (founder ruling 2026-12-10, Q10), so a thumbnail is never paid as a full image. A JPEG's EXIF orientation (IFD0 tag 0x0112 in the first Exif APP1 before the frame) of 5 to 8 swaps width and height, so a picture stored sideways is measured as it is shown (founder ruling 2026-12-10, Q9); a missing or broken tag measures the file as stored.
- R2 Bytes are passed through unchanged (founder ruling 2: output is not screened). Trailing data and metadata are not inspected.
- R3 Video: MP4 with `moov` before `mdat` (faststart, so it can be measured while streaming), H.264 or H.265, one video track, AAC track iff the offer says audio, only `vide` and `soun` tracks, at most one plain edit list entry. Top-level boxes: `ftyp` first, then exactly one `moov` and the media data, with `uuid`, `free`, `skip`, `styp`, `sidx` and `mfra` boxes allowed anywhere after `ftyp` (C2PA provenance arrives as a top-level `uuid` before `moov`, live 2026-12-09; `styp`, `sidx` and `mfra` are common in fragmented MP4). These six are never parsed for the meter, count toward the file size and the box count, and count toward the bytes the broker may hold before the first byte (Z2). Any other top-level box type is unusable. Fragmented MP4 is deferred (2026-12-12): a top-level `moof` is unusable in this phase, and `styp`, `sidx` and `mfra` stay allowed as boxes that are skipped. The handler rule (only `vide` and `soun`) is read on `trak/mdia/hdlr` only; a `hdlr` elsewhere, such as the `mdir` one inside `moov/udta/meta` of the live clip, is metadata and is not checked. Edit lists (2026-12-12): per track at most one entry, with rate 1, media_time from 0 to 1 s of the track's media time, and a segment duration within one frame of the track's duration, ignoring media_time. The audio track follows the same rule. The live clip (one entry, media_time 1024 at timescale 12288, about 83 ms, segment 5042 ms against a 5041.667 ms track) is usable. Since 2026-12-14 (RR15, approved by the founder on 2026-12-14) a video clip is billed only for the frames its edit shows, and its tkhd and mdhd durations must agree with that within one frame plus 100 ms, so a video edit may skip at most about one frame plus 100 ms of shown frames. The live clip's media_time skips only the B-frame delay before its first frame is shown, so it is billed as before.
- R4 Video duration is the sum of the video track's sample durations (stts) over the media timescale, rounded down to the whole millisecond (2026-12-12: the live clip is 5041 ms, not mvhd's 5042). Since RR15 (2026-12-14) the billed duration is the time the frames are shown: from the earliest composition time (stts plus ctts) to the latest plus its frame, within the edit, rounded down to the whole millisecond; it must agree with the stts sum within one frame. For every live clip it is the same number. It must agree with mvhd within one frame, else unusable. A timescale of 0 is unusable, and a count that would overflow is unusable with nothing allocated for it. A file longer than the offer's max_seconds + 1 s is unusable. The average frame rate, frames over the stts duration, must be 8 to 120 fps (2026-12-12). Shape (2026-12-12): width and height come from the video sample entry as stored and must agree with tkhd. The short side must be within 10% of the tier (480, 720, 1080), and W:H must be within 2% of the job's aspect (16:9, 9:16 or 1:1, as R6 for images): at 480p a 16:9 job is about 848x480 or 854x480, a 9:16 job about 480x848, and a 1:1 job about 480x480. A clip of the right tier in the wrong shape (a landscape clip on a 9:16 job) is unusable.
- R5 Two files in one job with the same sha256: both are deliverable, the second is billed 0.
- R6 A delivered image's aspect ratio must be within 2% of the requested size's, else unusable.

### X: moderation (media_moderation.feature)
- X1 The prompt is screened by the existing text screen before any hold. Flagged: 451, no charge, no station call. CSAM-category prompts follow the existing preserveCSAM and report path.
- X2 On media routes the prompt screen fails closed: screen unavailable is 503, no hold. This holds on both backends (groq and url) and for every outage with no verdict: not configured, a transport error, a timeout, a non-200 answer, or a 200 with no verdict. The answer is 503 "content screening unavailable" ("content screening required but not configured" when no backend is set), which the apps show as "We can't check prompts right now". `ROGERAI_REQUIRE_MODERATION` does not open media routes. Chat keeps its own posture: a groq outage on chat still fails open as before (merge fix 1, 2026-12-12).
  - Garbled verdicts (founder decision 2026-12-12, deliberate, not an oversight). A classifier that answers, but with a verdict that cannot be read as a decision, is not an outage. Media keeps chat's verdict rules for it: an "unsafe" verdict with no category, an unparseable verdict, or an empty results array is retried once and then allowed. On the groq backend that is chat's retry with the tightened prompt and then the lean-pass; a CSAM signal on either pass always blocks and never passes on retry. On the url backend, chat's rules today read an empty results array as not flagged with no retry, and a top-level `{"flagged": true}` with no categories as a block (451, the documented adapter shape); media follows them as they are (OPEN: whether the url backend should retry an empty results array first). Only an answer with no verdict at all (not configured, a transport error, a timeout, a non-200 answer, an empty body, or a 200 body with neither a verdict nor a results field) is an outage, and outages still fail closed with 503.
- X3 Generated output is not screened in this phase (founder ruling 2). Content rules come later (ruling 3).
- X4 A station's error text passes the same screen as chat and voice error text.
- X5 `/report` accepts a media job id as `request_id`, so a person can report a result (needed for App Store guideline 1.2). Only the job's creator (as J5 reads it) gets the report linked to the job and its station; anyone else's report is recorded with no job id and no station, and the answer is the same. Kept by founder ruling 2026-12-10 (Q11), for counsel to confirm.

### N: node (node_share.feature)
- N1 Share syntax is section S: `roger share <model> --media image --sizes 1024x1024,1536x1024 --price-per-mp X --min-per-image Y` and `--media video --resolution 720p --max-seconds 10 [--audio] --price-per-second X --min-per-clip Y`.
- N2 Upstream adapters: `openai-images` (POST to the upstream images route; OpenRouter's is `/api/v1/images`, verified live 2026-12-09) and `openrouter-videos` (create, poll every 5 s, fetch the file; routes verified live 2026-12-09). Gemini image models (for example `google/gemini-3.1-flash-image`) are served by the same `openai-images` adapter on the images route, verified live; there is no chat-image adapter in this phase. ComfyUI later.
- N3 The node builds the upstream body from the broker's job fields only and pins size or resolution to the offer. A video body carries the prompt, the seconds, the offer's resolution, the job's aspect and, where the upstream has one, its audio setting; the field names, from live check L1 (2026-12-12), are `duration` (the seconds), `resolution`, `aspect_ratio` and `generate_audio`, beside `model` and `prompt`. The node refuses, calling nothing, a job whose seconds are outside 1..max_seconds or whose resolution, audio or aspect its offer does not declare.
- N4 One upstream call per job, no retry. A video job is one create and then polls; a failed poll is not a second create. The node stops polling 13 minutes after dispatch (2026-12-12), which leaves 2 minutes before the broker's 15 minute run deadline to download and hash the file. When it gives up, the job ends as a station error with no files kept, and any reported cost is recorded as unrecovered (C2).
- N5 Fetching a video from an upstream URL: https only, public addresses only, at most 3 redirects with the same rule, dial pinned to the vetted address. Polling (2026-12-12): the node never follows the `polling_url` the upstream names. It builds `GET {upstream}/{id}` from its configured upstream, with the id checked against a strict pattern, and sends the key only to the upstream's own origin.
- N11 One share cannot serve image and video for now (2026-12-12). A share that declares `--media image,video` is refused with "share image and video in two runs for now", until the node can route each job path to its matching offer. S6 is unchanged for text plus one media modality.
- N6 The upstream key never leaves the node.
- N7 The node stores generated files in its own media directory for 24 h (D2), with an owner-set disk cap. Full: the node stops taking media jobs until space frees. The node deletes a file at 24 h even when it is idle: while a share has a media store it sweeps the store when the share goes on air and then every 10 minutes, and the sweep stops when the share stops (merge fix 3, 2026-12-12).
- N8 `--daily-budget USD`: the node's own cap on upstream spend per UTC day. Reached: it stops taking media jobs until the next day. House media stations always run with one.
- N9 Size mapping in the node. Some upstreams refuse pixel sizes (live 2026-12-09: `x-ai/grok-imagine-image-*` and `black-forest-labs/flux-3-*` answer 400 to `size`). For those model families the `openai-images` adapter sends `resolution` (the family's tier named by the declared size's long side: 512, 768, 1K = 1024, 1.5K = 1536, 2K = 2048, 4K = 4096) plus `aspect_ratio` (the declared W:H reduced) instead of `size`. The family table is a constant in the node, matched on the full model id prefix, deterministic and documented; every other model gets `size`. A declared size that does not map to a tier and ratio of its family is refused at share time, naming the size. The broker still meters the pixels it receives (header dimensions), capped at the requested size, and R6 still applies.
- N10 Always-audio upstreams. Some video upstreams return an AAC track whether asked or not (live 2026-12-09: `x-ai/grok-imagine-video-1.5-lite`). The node keeps a constant list of known always-audio model ids. For those, detection suggests `--audio`, and a share without `--audio` is refused with a message saying the upstream always returns sound and every silent clip would be unusable (R3). R3 is unchanged: AAC if and only if the offer says audio.

### C: curated (curated_media.feature)
- C1 No curated markup on media (founder ruling 2026-12-09). A curated media station types its own posted media price and minimum, like any media share (S2), and also declares the upstream's per-unit list and per-file floor (`upstream_out`, `upstream_min_per_image` or `upstream_min_per_clip`): the real upstream cost, kept apart from the posted price and covered by the signature. Settlement is the standard platform fee (the operator keeps 1 - fee of each file's charge, 90% today; the network keeps the fee). The broker refuses a curated media offer whose operator share of the posted unit price or minimum is below the declared upstream list or floor. Only the house account may share media at cost (Z6): it keeps the whole charge, and its posted price and minimum must be at least the declared upstream list and floor. The curated 1.10x markup and its 50/50 fee pool stay a text rule.
- C2 The node records the upstream's reported cost per job when available (OpenRouter `usage.cost`). If it exceeds what the job earned, the operator dashboard shows an underwater alarm; after 5 underwater jobs in 24 h the broker takes the station's media offers off air (built 2026-12-10, see the items 4 and 5 build notes). Off air covers private bands too. Any change to a media price, minimum, list or floor on re-share brings it back (founder ruling 2026-12-10, Q1); after an admin puts it back on air the count starts over (Q3). A reported cost above 10 times the job's hold is ignored as hostile and audited (Q5). A job that expires, or whose ready update fails, has its cost judged or marked unrecovered, so no cost record stays open.

### L: discovery and clients (media_discovery.feature, cli_media.feature)
- L1 `/discover` and `/market` list declared media offers with modality, unit, sizes or tier, unit price, minimum, and display prices. One `/market` row per model and modality. Video (2026-12-12, proposed): each video offer lists `aspects` (for example `["16:9","9:16"]`) next to its resolution, audio and max_seconds. A video row on `/market` and the `rogerai` block of `/v1/models?modality=video` list `tiers`, one per resolution and audio, each with its own `price_per_second`, `min_per_clip`, `price_per_clip_5s`, the largest `max_seconds` and the union of `aspects` of the stations in that tier. The aspect never changes a price.
- L2 `/v1/models` stays chat-only. Media appears only with `?modality=image|video`.
- L3 CLI: `roger image`, `roger video`, `roger media status|get|cancel <id>`, `roger models --modality`. The CLI submits, long-polls, downloads, and Ctrl-C detaches (the job keeps running).
- L4 **House upstream cost is private (founder ruling 2026-12-09).** For a media offer owned by the house account, `/discover`, `/market` and every `?modality=` listing omit the declared upstream list and floor (`upstream_out`, `upstream_min_per_image`, `upstream_min_per_clip`, and `upstream_in`). The broker keeps them for the registration floor check (C1), the underwater alarm (C2) and admin views. Third-party curated media rows keep showing their declared upstream list and floor, so a caller can see what the operator pays. When the node's owner cannot be read, the cost is hidden (fails closed).

## Out of scope this phase
Output screening and content rules; image edits and image-to-video; ComfyUI adapter; chat models returning images inline; 4k video.

## Open questions
1. Who may change the switches (modality and per-model) and the consumer allowlist (admin key only, or founders through roger-admin).
2. Decided 2026-12-09: daily media cap 20.00 credits per account, 2 GiB of downloads per account per day, 5 full fetches per file, 20 GiB default station disk cap. House `--daily-budget` is set per house station in its config.
3. Decided 2026-12-09: 1 MP = 1,000,000 px (P2).

## Z: fixes from the v2 re-audit (2026-12-09)

### Z1 delivery and when money moves (replaces M7 and parts of D)
- Each FILE settles on its first full, sequential delivery: a GET without Range that streams the whole file, hashes it against the receipt and measures it. The job is settled when every file is settled, verified, or written off.
- Range requests are allowed only for files whose full fetch is complete: every byte has matched the receipt and the last one is on its way to the caller. The broker marks the file complete, and settles it, before it releases that final byte, so a caller that asks for a range the moment it holds the whole file is never refused, and a caller that resets the connection on the last byte has still been delivered the file and pays for it. Range requests count against the account's daily fetch bytes (D5), not the 5-fetch limit. A Range request on a file that is not yet complete is 409 with a hint to fetch the whole file first. Clients that play video (AVPlayer) download the whole file first, then play it locally.
- Verify pass for files not yet delivered: first at 1 h after `ready`, retried at 3 h and 6 h. Exactly one broker instance runs a job's pass, claimed on the job row in Postgres. The pass asks the station for the file through the fetch path with no caller: the bytes are hashed against the receipt and discarded, never stored, and never counted against the account's fetch limits; a match settles the file. Files delivered or verified are charged. Until then a file stays fetchable; a file is written off (not charged, station unpaid for it) only when the third try still could not read it. The job only becomes `failed` if no file was ever delivered or verified.
- A failed fetch never fails the job by itself.
- Cost and balance are NOT sent as headers on content responses (settlement happens after the body). They appear on the job status response (`cost`, `settled_files`) once known.

### Z2 transport
- Station to broker: each file streams as a sequence of chunk POSTs of at most 8 MiB, each with its byte offset, on the node's outbound connection. The broker forwards a chunk to the caller before acknowledging it, so a slow caller slows the station (backpressure). Fits under the Cloudflare request-body cap.
- Across broker instances: a per-fetch channel with credit-based flow control (at most 4 MiB in flight), never on the shared per-instance dispatch inbox, so media cannot crowd out chat streams.
- The broker may hold up to 1 MiB (image) or 8 MiB (video, for `moov`) before the first byte reaches the caller, to read headers. Box parser bounds: depth at most 8, at most 10,000 boxes. Every box up to and including `moov` must fit in the 8 MiB video hold; a box that claims more (including a hostile 64-bit size) is unusable at once, and every size is compared as a 64-bit number against the bytes in hand before use.
- Slice 2 review defaults (2026-12-09, founder-reviewable):
  - One chunk forward per fetch across instances: the forwarding instance claims the fetch in the shared store for the chunk and renews the claim every third of its 10-minute TTL while the forward is alive (so a very slow caller never lets it lapse; a dead instance's claim expires within 10 minutes), and every frame and credit carries the forward's nonce. A second chunk POST for the same fetch while one is in flight is 409. In-flight bytes for one fetch stay at most 4 MiB across all its forwards.
  - The caller's instance publishes that a fetch exists; a chunk POST for a fetch that does not exist is 404 before any subscription is opened.
  - Station read budget: one chunk may spend at most 30 s plus its bytes at 64 KiB per second in total waiting on the station's bytes (an 8 MiB chunk: about 158 s; the same 64 KiB/s floor as the whole-fetch deadline, so a station uploading at that rate is never cut). Time spent waiting on the caller does not count. A chunk with no declared length is budgeted as the bytes left in the file, at most 8 MiB. Each read's deadline is the 30 s gap window or what is left of the budget, whichever is shorter, so the cut lands within about a second of the budget on one instance and across two. Over it: the chunk is refused 408 and the fetch aborts.
  - Whole-fetch deadline: 5 minutes plus the file's bytes at 64 KiB per second (an 8 MiB image: about 7 minutes; a 256 MiB video: about 73 minutes). Over it: the fetch ends with 504 (or an aborted body once bytes have been sent).
  - Caller stall window: 60 s per write, the same on one instance and across two. The caller's instance sends the forwarding instance a heartbeat every 15 s while it is still taking a chunk, and the forwarding instance waits 90 s (the stall window plus the 30 s gap window) for any word, so only the caller's own instance decides a slow caller.
  - The station's read deadline is cleared once a chunk's body has ended, so a verdict that waits on a slow caller is never cut by an idle-read timeout on the station's connection.
  - A panic in any media goroutine is recovered: it aborts that one fetch and never takes the instance down.

#### Enablement checklist (before ROGERAI_MEDIA_REGISTRATIONS is turned on in production)
- Media fetches go only to stations that registered a media offer. An older station would treat `/rogerai/media/fetch` as an ordinary job, so the dispatch must check the station's declared modality first.
- The per-account limits (daily fetch bytes D5, open fetches Z5) move beside the job table in shared state (slice 3). Until then they are counted per broker instance, so N instances allow N times the limit.
- The full-fetch slot reservation (5 per file) runs as one conditional update in Postgres (slice 3); the in-memory stand-in is test-only.

### Z3 canonical submit check order (every media submit, both modalities)
1. Body size 413, then parse and field rules 400.
2. Auth 401 (media is never anonymous).
3. Idempotency-Key: a known key with the same body returns the existing job (200) before any other check; a known key with a different body is 422.
4. Per-caller rate limit 429.
5. Media switch 503: the kill switch for the modality ("image generation is paused" / "video generation is paused"), or the per-model switch for this model ("media is paused for this model"). When both are off, the modality reason is returned.
6. Consumer allowlist 403.
7. Grant scope 403; a grant key at its `daily_credit_cap` or `monthly_credit_cap` 429 (M10, as grant.go does today).
8. Station resolution: no declared media station for the model is 503. For video, the stations are then narrowed by resolution, audio, aspect and seconds (V2), each with its own refusal. A caller who owns the only matching station is refused 403 (no self-dealing).
9. Prompt screen: 451 flagged, 503 screen unavailable.
10. Job concurrency (J8) 429.
11. Daily media cap (F4) 429.
12. Price: max_price 402, seed-only funds 402, monthly cap, balance 402.
13. Hold, then 202.
None of 1 to 12 places a hold.

### Z4 status and reason codes (one table for all files)
- Content of a `failed` or `cancelled` job: 404. `expired`: 410. `queued` or `running`: 409.
- A revoked grant reading its job: 404 (uniform with any non-owner).
- Cancel an already cancelled job: 200, unchanged. Cancel after dispatch: 409.
- Reason codes: queue_timeout, run_timeout, station_error (the station failed while running the job, or answered something unusable), station_unavailable (the station refused the job before running it because its daily upstream budget or its disk cap was reached; nothing was called; added 2026-12-12), unusable_file (every delivered or verified file was unusable), station_gone (the station deregistered while running, or was unreachable on every verify try), media_disabled.

### Z5 numbers that were missing
- Concurrent content fetches per account: 4. Concurrent status long-polls per account: 8, counted across instances with a lease (a crashed instance cannot hold a slot); a 9th is 429. Status reads use the per-caller rate limit. A content fetch's lease (2 h) outlives its whole-fetch deadline (at most about 73 min for a 256 MiB video), so a live fetch never loses its slot; unsent bytes go back to the UTC day they were reserved on.
- Model ids are the full upstream id everywhere (`qwen/qwen-image-3`).
- Prompts are deleted from the job record when the job reaches a terminal state, for images and video alike.

### Z6 house media prices (founder ruling 2026-12-09)
House media stations post round per-item prices set by the founders. No markup applies to them (C1): they run as curated `--at-cost` shares owned by the house account, which keeps the whole charge. Their posted per-unit price and per-file minimum are the house price; their declared upstream list and floor are the real upstream cost recorded live (founder ruling 2026-12-09), so the broker's floor check and the underwater alarm judge the real cost, not the house price. The house size is fixed at 1024x1024, which is 1.048576 MP (P2). The per-MP price is the house price divided by 1.048576, rounded down to a whole credit per 1,000,000 MP, so the per-file minimum decides and one house image costs exactly the house price.

| Model | Per image or second | price_out per 1,000,000 units | Minimum per file | Upstream cost recorded live 2026-12-09 (declared upstream list / floor) |
|---|---|---|---|---|
| black-forest-labs/flux-3-image-klein | 0.015 per image | 14,305 per 1M megapixels | 0.015 | 0.009 (0 / 0.009) |
| bytedance-seed/seedream-5-0-flash | 0.03 per image | 28,610 per 1M megapixels | 0.03 | 0.018 (0 / 0.018) |
| qwen/qwen-image-3 | 0.05 per image | 47,683 per 1M megapixels | 0.05 | 0.03 (0 / 0.03) |
| x-ai/grok-imagine-image-2.0 | 0.08 per image | 76,293 per 1M megapixels | 0.08 | 0.06 (0 / 0.06) |
| google/gemini-3.1-flash-image | 0.09 per image | 85,830 per 1M megapixels | 0.09 | 0.067 (0 / 0.067) |
| x-ai/grok-imagine-video-1.5-lite, 480p, audio | 0.05 per second (2026-12-12; was 0.03) | 50,000 per 1M seconds | 0.15 in force (OPEN, see below) | 0.02 per second (20,000 per 1M seconds / 0) |

Video house rules (founder rulings 2026-12-12):
- The 480p price is 0.05 per second, replacing the 0.03 of 2026-12-09. A 5 s clip costs 0.25, a 10 s clip 0.50 and a 15 s clip 0.75.
- Other tiers (720p, silent, and so on): the house price is OPEN until the live check records their upstream cost. The rule is the upstream cost per second x 2.5, rounded up to the cent. 480p fits it: 0.02 x 2.5 = 0.05. Recorded 2026-12-12 (see the live check results): 720p with sound cost 0.03 a second, so its house price is 0.08 a second (0.075 rounded up); a silent clip costs the same as one with sound but comes back with its moov after its mdat, which R3 refuses, so no silent house tier is offered; 1080p was not checked.
- max_seconds is 15. Live check L2 must show that the model takes a 15 s clip; if it does not, the house uses the model's own maximum.
- The house video offer lists the aspects the live checks show the model makes (16:9 is checked; 9:16 and 1:1 are checks L6 and L7).
- OPEN (founder): the house minimum per clip. 0.15 (one 5 s clip at the old price) stays in force until it is ruled. The iOS draft proposes 0.25, so a 3 s clip costs the same as a 5 s one.
- iOS: at 0.05 per second, 0.035 of each second is kept after Apple's 30%, against 0.02 upstream, before any fee for buying upstream credits.

- A house media share whose configured price is below the model's recorded live upstream cost does not start. The record (model, size or tier, date, reported cost) lives in the house station config. The reported cost reaches the broker only as the declared upstream list and floor; the date never does.
- The underwater rule (C2) stays: 5 underwater jobs in 24 h take a station's media offers off air, house stations included.
- iOS: RogerAI is not in Apple's Small Business Program, so Apple keeps 30% of an iOS top-up. At these prices grok-imagine-image-2.0 and gemini-3.1-flash-image lose money when paid from iOS credits: about 9% of the price per the founder's note of 2026-12-09. Against the upstream cost alone, before any fee for buying upstream credits, the loss is 5.0% of the price for grok (0.056 kept against 0.06) and 4.7% for gemini (0.063 against 0.0672).

### Z7 privacy and reports

Founder ruling 2026-12-10 (Q8): the code keeps a csam-category report row 90 days (csamPreservationDays, report.go) and the spec target below stays 1 year, pending counsel. Nothing changes in the code until counsel rules.
- The job submit response and the API docs say plainly: the prompt and the result go to the station's operator and, for curated stations, to the named upstream provider; the station keeps the result for 24 hours.
- Node media files are written owner-only (0600) and deleted at 24 h. RogerAI cannot enforce deletion on third-party machines and says so.
- OPEN (legal): preserving output that is reported as CSAM. Proposal: a report in that category sends the station a freeze (keep the file 1 year: 18 U.S.C. 2258A(h) as amended by the REPORT Act of 2024 moved the preservation period from 90 days to 1 year; research of 2026-12-09 in ~/Development/ai/RESEARCH-rogerai-csam-generated-media-2026-12-09.md) and the broker pulls one copy into the existing encrypted evidence store. That is the only case where the broker keeps media bytes. Needs legal sign-off before launch. Who files the NCMEC report and who keeps the copy is for counsel.
- The iOS-side consent (App Store 5.1.2(i)), block and age-gate items belong to the iOS phase, not this broker spec.

## Video rulings (2026-12-12), phase V0

The founder's video rulings of 2026-12-12, written in as v3.5. Nothing here is built yet; the build slices are V1 to V6 of the video plan. Every video job, status, listing and receipt rule above already reads with them.

Technical recommendations of the plan, accepted as a whole:
- Edit lists: one entry per track, rate 1, media_time 0 to 1 s, the segment within one frame of the track, ignoring media_time; the audio track the same (R3).
- Duration: the stts sample sum, rounded down to the millisecond, is both the measured and the billed duration (R4, M3).
- Frame rate: 8 to 120 fps, frames over the stts duration (R4). No longer OPEN.
- Fragmented MP4 is deferred: `moof` is unusable, and the two scenarios that called fragments usable are fixed (R3).
- Stations are filtered on max_seconds, so seconds is 400 only when no station takes that many (V2).
- The media back-off is keyed per station, model and modality (integration notes).
- One share cannot serve image and video for now (N11).
- The node builds its polling URL from the configured upstream and never follows `polling_url` (N5), and stops polling at 13 minutes (N4).
- Stale scenarios fixed: the curated video settle scenario now uses C1 (no markup, the platform fee), "media credit cap" now reads as the grant's `daily_credit_cap` and `monthly_credit_cap` (M10), and a grant's `price_per_second` pricing a video job has its own scenarios (priced_grants.feature P22).

New in the request (V1 to V5): `aspect`, `resolution` and `audio`, the station match and its refusals, the tier choice, and the status fields. New on the offer: `aspects` (P5). New in the listings: `aspects` and per-tier prices (L1). New in R4: the shape check per aspect.

Receipts and the ledger (2026-12-12): the job record, its status and its ledger row carry the job's aspect, resolution and audio beside the measured and billed milliseconds. The node-signed receipt is unchanged (it lists `media_files`); the broker's own measurement, not the station's claim, decides what was delivered.

Proposed with V0, pending founder approval (asked for by the iOS spec so both read the same contract): the `aspects` listing field and the machine codes `invalid_aspect`, `invalid_resolution`, `invalid_audio`, `no_station_resolution`, `no_station_audio`, `no_station_aspect` and `seconds_too_long`, carried as `error.code` in the error body like `only_blocked`, so clients never read the message text.

### Paid live checks (budget approved 2026-12-12)

The founder approved up to $5.00 on the house OpenRouter key for the video live checks. None has been run; the build runs them before V4 and writes the results here. Estimates at $0.02 per second at 480p:

| Check | Why | Seconds | Estimate |
|---|---|---|---|
| L1, 1 s at 480p | Request field names (aspect, resolution, audio), the shortest length, per-second billing or a floor, whether the content URL leaves the origin | 1 | $0.02, up to $0.10 with a 5 s floor |
| L2, 15 s at 480p | The house max_seconds of 15 (Z6), file size, cost at the longest length | 15 | $0.30 |
| L3, 7 s at 480p | Whether lengths that are not round are taken | 7 | $0.14 |
| L4, 5 s end to end on staging, fetched | The whole path: submit, station, meter, settle, CLI | 5 | $0.10 |
| L5, 5 s end to end on staging, not fetched | The verify pass at 1 h settles | 5 | $0.10 |
| L6, 5 s at 480p, 9:16 | The portrait shape and its pixel size | 5 | $0.10 |
| L7, 5 s at 480p, 1:1 | The square shape and its pixel size | 5 | $0.10 |
| L8, 5 s at 720p | The 720p upstream cost, which sets its house price (Z6) | 5 | unknown, about $0.10 to $0.25 |
| L9, 5 s at 480p with sound turned off | Whether audio can be turned off, and what the field is called | 5 | $0.10 |

Expected total about $1.21 to $1.44; the $5.00 cap covers a floor on L1 and re-runs. Polling is assumed free (not checked).

### Live check results (2026-12-12, house OpenRouter key)

Run by the video build before V4. Spend: $0.91 for the seven direct checks (OpenRouter total usage 2.199175 before, 3.109175 after; the sum of the reported `usage.cost` is the same). The two end-to-end clips (in place of L4) cost $0.20 more, for $1.11 in all; see the video build notes below. L5 (the verify pass at 1 h on a live clip) was not run. Clips and their measured facts are in ~/media-live-2026-12-12 (`clips/`, `facts.json`, `measured.json`); the request and poll records there have the key redacted.

| Check | Asked | Result | Upstream cost | Time to ready |
|---|---|---|---|---|
| L1 | 1 s, 480p, 16:9 | 848x480, 25 frames at 24 fps, 1041 ms (stts), AAC | $0.02 | 29 s |
| L2 | 15 s, 480p, 16:9 | taken; 848x480, 15041 ms, 3.65 MB | $0.30 | 29 s |
| L3 | 7 s, 480p, 16:9 | taken; 848x480, 7041 ms | $0.14 | 28 s |
| L6 | 5 s, 480p, 9:16 | 480x848, 5041 ms | $0.10 | 29 s |
| L7 | 5 s, 480p, 1:1 | 480x480, 5041 ms | $0.10 | 24 s |
| L8 | 5 s, 720p, 16:9 | 1280x720, 5041 ms | $0.15 | 24 s |
| L9 | 5 s, 480p, 16:9, `generate_audio: false` | silent (one H.264 track), 5041 ms, but moov AFTER mdat (not faststart) | $0.10 | 28 s |

What they settle:
- Request fields (N3): `model`, `prompt`, `duration` (whole seconds), `resolution` ("480p", "720p", "1080p"), `aspect_ratio` ("16:9", "9:16", "1:1" among others) and `generate_audio` (boolean). The free catalog `GET /api/v1/videos/models` lists the same: durations 1 to 15, resolutions 480p, 720p and 1080p, nine aspect ratios, `generate_audio`, and prices of 2, 3 and 14 cents a second at 480p, 720p and 1080p.
- Lengths: every whole second from 1 to 15 is taken (1, 5, 7 and 15 tried). The house max_seconds is 15.
- Billing is per second with no floor and no per-clip charge: 1 s cost $0.02. Sound does not change the price ($0.10 for 5 s with or without).
- Shapes: 16:9 is 848x480, 9:16 is 480x848, 1:1 is 480x480 at 480p; 720p 16:9 is 1280x720. Every clip: ftyp `isom`, a 13,672 byte C2PA `uuid`, moov, free, mdat (faststart); H.264 with B-frames at 24 fps (121 samples of 512 at 12288 for 5 s); AAC at 48 kHz; one edit per track with media_time 1024; mvhd one frame past the stts sum.
- The audio edit list: its segment (5041 ms) is 22 ms short of the AAC track (5063 ms), more than one AAC frame (21.3 ms) but within one video frame (41.7 ms). The broker's "one frame" is the video frame for both tracks, so the live clips are usable.
- The content URL (`unsigned_urls[0]`) is on the upstream's own origin (`/api/v1/videos/{id}/content?index=0`), answers 200 `video/mp4`, no redirect. Some results also carry `urls` (an origin `/api/v1/videos/media/...` address) and `expires_at`; the node reads neither.
- Sound off: `generate_audio: false` is accepted and returns a silent clip, but that encoder writes the moov after the mdat, so R3 refuses it. A silent tier of this model is not offered (N10 stays: the share refuses a silent offer of it).
- House tiers (rule: upstream cost per second x 2.5, rounded up to the cent): 480p with sound 0.02 x 2.5 = 0.05 a second (as ruled); 720p with sound 0.03 x 2.5 = 0.075, rounded up to 0.08 a second. Silent tiers: none, the file is unusable. 1080p: not checked live (the catalog lists 0.14), so no house price.

### Open questions the rulings created
1. The house minimum per clip at 0.05 per second (Z6). 0.15 stays in force until ruled; the iOS draft proposes 0.25.
2. The house price of 720p and of a silent tier: waits on L8 and L9, then the 2.5x rule.
3. Whether the model makes 9:16 and 1:1 at all, and at what pixel size (L6, L7). If it makes only 16:9, the house offer lists only 16:9.
4. A tkhd rotation matrix. R4 reads the sample entry as stored, so a portrait clip stored landscape with a 90 degree rotation would be unusable on a 9:16 job. Recommend keeping that until an upstream is seen to do it.
5. Tier choice ties beyond resolution and sound (V3): two stations of the same tier at the same hold are picked as for images. Confirm that the cheapest tier is judged by the hold for the job's seconds, not by the price per second alone.
6. The url screen backend reads an empty results array as not flagged without a retry (X2). Should it retry once first, as the groq backend does?
7. The stations that are still filtered after V2 (blocked, backing off, own) can make a shape answer misleading: a caller who blocked the only 9:16 station gets `only_blocked`, not `no_station_aspect`. Recommend keeping that order.

## Live checks before build (2026-12-09, house OpenRouter key, total spend about $0.29)

Images, one each, `POST /api/v1/images`, prompt of 13 to 16 tokens, 1024x1024 asked:

| Model | Request shape | Result | Time | Upstream cost |
|---|---|---|---|---|
| qwen/qwen-image-3 | `size: "1024x1024"` | 1024x1024 PNG, 1.7 MB | 61 s | $0.03 (same as at 4.3 MP on 2026-12-08: flat per image) |
| google/gemini-3.1-flash-image | `size: "1024x1024"` | 1024x1024 PNG, 1.9 MB | 12 s | $0.067 |
| bytedance-seed/seedream-5-0-flash | `size: "1024x1024"` | 1024x1024 JPEG, 0.27 MB | 14 s | $0.018 |
| x-ai/grok-imagine-image-2.0 | `size` refused (400). Needs `resolution: "1K"` plus `aspect_ratio: "1:1"` | 1024x1024 JPEG, 0.33 MB | 54 s | $0.06 |
| black-forest-labs/flux-3-image-klein | `size` refused (400). Needs `resolution` tier plus `aspect_ratio` | 1024x1024 JPEG, 0.45 MB | 5 s | $0.009 |

Video, one clip, x-ai/grok-imagine-video-1.5-lite, 5 s, 480p, 16:9:
- `POST /api/v1/videos` returns 202 `{id, polling_url, status:"pending"}`. Poll `GET /api/v1/videos/{id}` until `status:"completed"` (45 s). The result has `unsigned_urls` (`/api/v1/videos/{id}/content?index=0`, needs the key) and `usage.cost`.
- Cost $0.10 for 5 s ($0.02 per second at 480p).
- File: 1.18 MB MP4. Top-level boxes ftyp, uuid (13.7 KB C2PA provenance), moov, free, mdat. Faststart: yes.
- Tracks: one H.264 video track 848x480 at 24 fps, one AAC audio track. A JPEG cover image sits in moov/udta/meta, not as a track.
- mvhd says 5.042 s. Stream duration 5.041667 s (121 frames at 24 fps). Within one frame.

What this changes for the build (all four approved by the founder 2026-12-09 and written in as v3.2: 1 is N2 and S6, 2 is N9, 3 is N10, 4 is R3):
1. Gemini image models work on the images route. No chat adapter needed for them.
2. The openai-images adapter must map `size` to `resolution` plus `aspect_ratio` for xAI and FLUX 3 models. Proposed: the operator's declared sizes map to tiers in the adapter, and the broker still meters the pixels it gets.
3. The lite video model returned an audio track without being asked. A house video offer for it must declare `audio: true`, or R3 marks every clip unusable.
4. A top-level `uuid` box (C2PA) comes before `moov`. video_results has no scenario for unknown top-level boxes. Proposed: allow `uuid` and `free` at top level, never parse them for the meter.
5. 480p here is 848 wide, not 854. R4 checks the short side within 10%, so it passes.
6. Recorded upstream costs per item, used as the lower bound for house prices (Z6): qwen-image-3 0.03, gemini-3.1-flash-image 0.067, grok-imagine-image-2.0 0.06, seedream-5-0-flash 0.018, flux-3-image-klein 0.009, grok-imagine-video-1.5-lite at 480p 0.02 per second. The house prices themselves are the founder's round numbers in Z6, not these costs times 1.10.

## Slice 4 build notes (2026-12-09): the station's image adapter and the image CLI

Built in parallel with slice 3 (broker jobs); these are the integration points slice 3 must meet.

- Job path and body: an image job reaches a station on `PathImages` (`/v1/images/generations`, exact form only) with `protocol.MediaImageJob` {model, prompt, n, size} as its body (internal/protocol/media_job.go). The broker fills the offer's default size.
- Job id: the station stores files under the job's id, so `Job.ID` must be the `img_` + 32 hex job id (the media store refuses any other name, and the slice 2 fetch addresses files by the same id).
- Station answers (JobResult): 200 with `protocol.MediaJobResult{files}` (per file only index, sha256, bytes, media_type) and the node-signed receipt carrying `media_files` in index order; 400 reason `refused` (size outside the offer, n outside 1..4, nothing called); 503 reason `station_unavailable` (the station's daily budget or disk cap is reached, nothing called; slice 3 should try another station or let the job queue); 502 reason `station_error` (with redacted detail the broker must not show callers, C10); 499 cancelled. A failed or cancelled job leaves no files.
- Receipt: `UsageReceipt.media_files` is node-set and covered by both signatures; omitted when empty, so no other receipt's bytes change.
- CLI: `roger image` and `roger media status|get|cancel` read the job status shape of image_jobs.feature; they also print `station` when the status carries it (the status shape does not list it yet: OPEN for slice 3). A size the CLI cannot parse is refused locally; a well-formed size no station serves lists the sizes from `GET /discover?modality=image` (the listing slice owns that response's final shape).
- Share: a media share registers under `<node id>-media`; its files live in `<config dir>/media/<node id>` (0700, files 0600); the default disk cap is 20 GiB. The spec's placeholder key "k" is too short for a real share (tower_upstream_key.feature): the BDD harness stands a long key in for it.
- Not built here: video (adapter, `roger video`, video share registration: refused with a clear message), detection suggesting media (S5), `roger share status` for media, the listing (C9).
- Retries (for slice 3): never retry a `station_error` (502) on the same job id. It may follow a paid upstream call, and the station's store renames over existing files, so a same-station retry would replace bytes the signed sha256 already covers. A 503 `station_unavailable` is safe to retry or move to another station: nothing was called. The job id must be `img_` + 32 lowercase hex (J2); the station and the CLI refuse any other form.
- Review fixes (2026-12-09, after the fresh review of f28b504d7):
  - The station's daily budget reserves each job's worst case at admission and settles it to the real cost (the reported cost, else the worst case on success, else 0), so jobs arriving together cannot all pass one check.
  - A curated media share declares the upstream pair it pays (`--upstream-price-per-mp` and `--upstream-min-per-image`; `--upstream-price-per-second` and `--upstream-min-per-clip` for video), signed in the offer as `upstream_out` and `upstream_min_per_image` (C1). The token lists `--upstream-price-in/out` are refused on a media-only share, and a share that is not curated declares no upstream pair.
  - The upstream image POST follows no redirect. An upstream error body is redacted (the whole key, then any 8+ character prefix of it) before it is cut.
  - File addresses an upstream names must use port 443 and carry no user info.
  - The xAI tiers are N9's list (512, 768, 1K, 1.5K, 2K, 4K). A tiered family is asked only for the aspect ratios 1:1, 2:3, 3:2, 3:4, 4:3, 9:16 and 16:9 (a conservative common set and a reviewable default); any other declared ratio is refused at share time.
  - A streaming job on a media path never takes the stream route, on any share (N2).
  - The CLI refuses a job id the broker returns that is malformed or not the one asked for, refuses more files than were asked for, caps each download at 16 MiB (image) or 256 MiB (video), honors Ctrl-C at the overwrite prompt and on every status read, uses HTTP clients with timeouts, and prints each error once (only JSON on stdout with `--json`).

## Integration notes (slices 3 and 4 joined, 2026-12-09)

- One wire for media jobs: the job path is `PathImages` (`/v1/images/generations`), the body is
  `protocol.MediaImageJob` (model, prompt, n, size), and the job's own id (`Job.ID`) is the
  `img_` + 32 hex id. The station keeps its files under that id and the fetch path addresses them
  by it. The station's signed receipt lists `media_files` (index, sha256, bytes, media_type), and
  the broker takes those as the job's files. Slice 3's own copies of these types are gone; the
  Apache file `internal/protocol/media_job.go` is the only definition (P9).
- Station answers: 200 with the file facts is recorded. A 503 whose body reason is
  `station_unavailable` fails the job with `station_unavailable` (2026-12-12): the station refused
  it at admission, before any upstream call, because its daily upstream budget or its disk cap
  was reached. Any other status, a bare 503 included, fails the job with `station_error`. Both
  get a full refund. The broker never retries a job on the same id: a 502 may follow a paid
  upstream call. A 503 (`station_unavailable`) could be retried on another station later; this
  phase does not retry at all.
- The wire does not say which cap a `station_unavailable` hit. The station's 503 body carries
  only the reason (no `error` detail), so the broker cannot tell the budget from the disk and
  does not ask. Telling them apart needs a new station field; not done (2026-12-12).
- The broker logs each such refusal with the reason and the station's callsign (the node id the
  job status shows as `station`), never the node key, the prompt or station text.
- Media back-off (founder ruling 2026-12-12, option D). A `station_unavailable` refusal puts
  that station, model and modality on a back-off: the broker stops sending new jobs of that model to that
  station for a while. It does not move the refused job elsewhere.
  - Length: 1 minute for the first refusal, then doubling on each refusal that arrives after
    the back-off ended (2, 4, 8, 16 minutes), capped at 30 minutes. A refusal that arrives
    while a back-off is running (a job dispatched before it began) changes nothing.
  - The first job of that station and model that comes back ready (200 with its files) clears
    the back-off and its doubling. With no refusal and no success, the doubling is forgotten
    24 hours after the last back-off ended.
  - Per station, model and modality (2026-12-12): the same station's other models are not affected, and a video refusal does not back off the same model's images. The video answer reads "no video station for <model> can take a job right now".
  - Shared: kept in the cooldown's shared store (`rogerai:mboff:...`), so every broker instance
    routes around it, and in memory when there is no shared store. It is separate from the chat
    station cooldown: it never counts toward the cooling alert, its events or its counters.
  - Submit (Z3 step 8): a station on back-off is not picked. When every station that would
    otherwise serve the model is on back-off, the submit answers 503 "no image station for
    <model> can take a job right now" with `Retry-After` set to the whole seconds until the
    soonest back-off ends, before any hold. This answer comes first whenever lifting the
    back-off (the caller's blocks and own stations still applying) would find a station: it is
    the true reason. Otherwise the own-station 403 and the only-blocked 503 answer as before.
  - Not included: trying another station for the refused job. A refused job still fails with
    `station_unavailable` and a full refund (separate founder decision).
  - The broker logs each back-off with its length, the station's callsign and the model.
- The job status shape now matches image_jobs.feature: `object` is `image.job`, `files[]` carries
  index, media_type, bytes, sha256 and the `content` path once ready, and a failed job carries
  `failure.reason`.
- A curated media offer's per-file minimum must cover its declared upstream floor after the
  platform fee (C1, Z6), the same rule as the per-unit price. `/discover` lists
  `upstream_min_per_image` and `upstream_min_per_clip` beside the posted minimum for third-party
  curated offers and hides them for the house (L4).
- `cmd/rogerai-broker/media_station_e2e_test.go` runs a real station (the agent and its
  openai-images adapter, a local fake upstream) against the real broker, on Postgres when
  `ROGERAI_TEST_DATABASE_URL` is set.

## Slice 5 build notes (2026-12-10): listings (L1, L2)

- `?modality=chat|image|video` filters `/discover`, `/market` and `/v1/models`. Any other value is
  400 `invalid_query_param` naming "chat, image or video" (case-sensitive: `Image` is refused). An
  empty value is no filter. `tts` and `stt` stay out of the filter (founder ruling 2026-12-10):
  `?modality=tts` is 400 on every surface; voice is listed with `--kind voices`. Without the parameter every listing is unchanged: chat, voice and
  search offers carry no media field.
- A media offer on `/discover` carries `unit` (`megapixel` or `second`), its shape (`sizes` and
  `default_size`, or `resolution`, `audio` and `max_seconds`), its minimum and the display prices
  (`price_per_megapixel`, `min_per_image`, `price_per_image_1024`, or `price_per_second`,
  `min_per_clip`, `price_per_clip_5s`). Display prices follow the active price, windows included; a
  free window shows 0 for the unit price, the minimum and the reference price. `ctx`, `tps` and
  `ttft_ms` read 0 on a media offer.
- A media offer's inferred category is `generation` with its modality as the subcategory, never a
  guess from the model id (P6). Before this fix an undeclared image offer was counted as
  `language/chat`.
- `/market` keeps one row per model and modality: an id served as chat and as image, or as image
  and as video, is two rows, and neither row counts the other's stations. A media row carries
  `unit`, the sizes union (image) or `tiers` (video, the cheapest offer per resolution and audio)
  and the display prices of the cheapest offer by its reference file (online first). A node that
  declares several tiers of one model counts as one station. `/market?modality=` keeps offers by
  node, model and modality, so one node that declares image and video of the same model shows only
  the asked modality's row. `/v1/models?modality=` counts a node once per model the same way.
- `/v1/models?modality=image|video` lists one entry per media model with `modality`,
  `output_modalities` and a `rogerai` block (unit, sizes or tiers, minimum, display prices,
  provider counts), and no context length. `/v1/models/{id}?modality=image` reads one entry;
  without the parameter a media id is 404 as before.
- Listing gate (F1, F2, F5): a media offer is listed only while its modality switch is on and its
  model is not switched off; when the switches cannot be read (a store error or bad JSON) no media
  offer is listed. A broker with media registrations off never reads the switches for a listing.
  Delist bound: the listing re-reads the switches at most every 1 second, and a listing is cached
  for at most 3 seconds plus the shared cache's 15% jitter (3.45 s). `/categories` is remembered
  per version of that cached feed, with no timer of its own. A change written by any instance
  leaves every instance's `/discover`, `/market`, `/v1/models?modality=` and `/categories` within
  4.45 seconds plus the time a listing takes to compute, which must stay under the 0.55 second
  margin left inside the 5 seconds F1 promises. The test measures the cache windows on a fake
  clock (miniredis and a clock seam), not compute time.
- House upstream cost (L4) stays hidden on every listing; media rows on `/market` and
  `/v1/models` carry no upstream field at all. A node whose owner cannot be found (no owner on
  record, or the lookup fails) has its upstream cost hidden too. A Tower login on the house list
  is the house. With media registrations on and no house list configured, every media offer's
  upstream cost is hidden.
- CLI: `roger models --modality image|video [--json]` prints the stations of that modality with
  their shape and display prices. Media prices and costs print exactly (every significant digit,
  at least 2 decimals): a $0.015 image reads $0.015 in the listing, after `roger image` and in
  `roger media status`, never $0.01. The `roger image` size hint reads `{"offers": [...]}` from
  `/discover?modality=image` (slice 4 read a bare array, which never matched the broker).
- Private bands (founder ruling 2026-12-10): the media switches cover private bands too, so
  switching media off means off everywhere. `/bands/resolve` and a relay by frequency code apply the
  same gate as the public listings: a media offer whose modality switch is off, whose model is
  switched off, or whose switches cannot be read is not on the band, and a band left with no
  offer gets the same uniform negative as any band that is off air. A band whose node carries no
  media offer never reads the switches.
- Rollout: media registrations (`ROGERAI_MEDIA_REGISTRATIONS`) stay off during any deploy that mixes
  old and new broker instances. The cache keys are unchanged, so an older instance can serve a
  cached `/discover` or `/market` built by a newer one and the reverse; an older instance does not
  apply the switch gate to listings, and an older `/categories` keeps its own cache.


## Items 2 and 3 build notes (2026-12-10): measured-size metering and media reports

Built dark on wt/media-meter, from wt/media-spec at 153b5a805.

- Measuring: the delivery path reads width and height from the PNG IHDR, the JPEG start-of-frame or
  the WebP VP8, VP8L or VP8X header, in the bytes it already holds before the first byte goes out.
  A PNG is walked chunk by chunk to its first IDAT; an acTL or fcTL before it (an animated PNG), an
  IEND before it, or no IDAT within the held bytes is unusable. A WebP with the VP8X animation flag
  is unusable.
- R1 and R6 are checked on a full fetch and on the verify pass, before any byte goes out. A side
  outside 1..4096, more than 16,777,216 pixels, or an aspect ratio more than 2% off the requested
  size makes the file unusable (422 to the fetch, the file unpaid, the job failed `unusable_file`
  once no file is deliverable, refunded per M8).
- Metering: when the hash matches, the file records the measured width, height and pixels. It
  settles on min(measured pixels, requested pixels) (M3), so a smaller image of the right shape
  costs less, down to the minimum, and a larger one never costs more than the hold.
- Status: each file shows `width` and `height` once measured. The job shows `station`, the public Founder ruling 2026-12-10 (Q4): `station` is the public callsign the listings show; a station that is not publicly listed (a private band) is never named.
  node id that runs it, as `X-RogerAI-Provider` does on chat. Never its address or text.
- JPEG EXIF orientation is applied since the 2026-12-10 rulings (Q9, R1): a JPEG stored sideways with
  an orientation of 5 to 8 is measured as shown. Video sizes and duration (R4) come with the
  video slice.
- Reports: `POST /report` with `request_id` set to an `img_` or `vid_` job id. Anyone who may read
  the job (J5, the same caller resolution as a status read: the grant key that created it, the
  account's signed request, or its website session from an allowed Origin) gets a report with that
  job id and the job's station as `node_id`, whatever node the body named. Anyone else, signed out included, gets a report with no
  job id; the node id they named, if any, is kept as on any report. The answer is
  `{"received":true}` either way. Corroboration and the csam handling are the existing report
  path: a csam report is recorded for review and bans nothing by itself.
- Not built (Z7 OPEN, legal): the freeze at the station and the evidence copy. A report never makes
  the broker fetch or keep media bytes, and never changes the job or its money. A csam-category
  report row is kept csamPreservationDays (90 today, report.go), not the 1 year in Z7; that waits on
  the same legal ruling.
- Grants: superseded by the 2026-12-10 rulings (Q6, Q7, M10). An added grant covers a media offer
  only when it has a media price for that modality; its chat price is still ignored on media. The
  job names it in its own field (`added_grant`), never in the J5 read key.
- Known limits, left as they are (review of 2026-12-10):
  - PNG chunk CRCs are not checked; the walk reads lengths and types only.
  - A WebP VP8X canvas size is taken as the image size; the frame inside is not cross-checked.
  - Metadata before the image data must fit in the 1 MiB held before the first byte goes out; a
    larger PNG text or profile chunk, or JPEG APP segment, makes the file unusable.
  - A JPEG with a DHP (hierarchical) marker or other unusual frame layouts is read from its first
    start-of-frame only.
  - JPEG EXIF orientation: applied since 2026-12-10 (Q9), from the first Exif APP1 before the frame.
  - Images below the R1 lower limit: refused since 2026-12-10 (Q10), under half of a requested side.

## Items 4 and 5 build notes (2026-12-10)

Built on wt/media-ops, dark like the rest. Founder rulings of 2026-12-10 built here: a raise of the daily media cap waits 24 hours (F4a), and web downloads use the signed key, never the session cookie (D6).

Item 4, the underwater rule (C2):
- The station puts the upstream's reported cost (`usage.cost`) in the job result as `upstream_cost`, outside the node-signed receipt. A failed job carries it too when the upstream billed first. An unusable report (absent, `null`, a string, negative, NaN) is left out. Fixed on the way: a `null` cost used to read as 0, so the station's daily budget counted nothing for that job; it now counts the worst case.
- The broker reads `upstream_cost` only as a plain JSON number from 0 to 1,000 credits; anything else is no report. On a priced job, a report above 10 times the job's hold is also no report, and is audited (founder ruling 2026-12-10, Q5); a free job keeps only the 1,000 bound and is recorded as free. It is kept per job (`rogerai.media_upstream_costs`) and never billed.
- When every file of the job is resolved, the broker judges the cost once against what the job earned the operator: each settled file's charge times the operator share. Underwater means more than earned (a 1e-9 slack keeps float noise from tipping an even job). A job that settled nothing, or failed after the upstream billed, is "unrecovered": shown to the operator, never counted.
- Five underwater jobs inside 24 hours, counted since the station last came back on air, take its media offers off air (`rogerai.media_offair`), with an audit row and the reason "the media offers are off air because 5 jobs in 24 hours cost more upstream than they earned". House stations are included.
- Off air: no new job is picked for the station and it is not listed (`/discover`, `/market`, `/v1/models`, `/categories`). Running jobs finish and settle; ready files stay fetchable. Chat stations of the same operator are untouched. Each instance re-reads the off-air list at most every 2 s; an unreadable list counts every media station off air (fails closed).
- Back on air: an admin (`POST /admin/media {"action":"on_air","node":...}`, audited), or the operator re-registering with a changed media price, minimum, upstream list or floor. The same offer stays off air; time alone never clears it.
- The operator sees the alarm on `/earnings?node=` for a node they own: `media.off_air`, `off_air_reason`, `off_air_at`, `underwater` (job, reported, earned, at) and `unrecovered` (job, reported, at), for the last 7 days. No public view carries any of it.
- Not built: the dashboard count of jobs whose upstream reported no cost (curated_media.feature "An upstream that reports no cost raises no alarm and changes nothing"), and video (no video jobs yet).

Item 5, scenarios run as tests:
- media_delivery.feature runs twice: on the stand-in job state as before, and on the real job store through storeMediaJobs (`TestMediaDeliveryBDDOnTheStore`), on Postgres when ROGERAI_TEST_DATABASE_URL is set. 122 of 122 selected scenarios pass on Postgres. The store run reads its fetch limits from the store (any store-backed job state now does). The scenarios the stand-in run defers to the jobs slice (`mediaDeliveryLater`) are still deferred in both runs.
- media_flags.feature, the F4a rule (the owner's cap, now with the 24 hour delay): 32 scenario rows run (`TestMediaCapRaiseBDD`).
- curated_media.feature, both C2 rules: 28 scenario rows run (`TestCuratedMediaC2BDD`), all but the video one above.
- Not wired yet, and still only covered by Go tests where they exist: the rest of media_flags.feature (dark default, admin surface, kill switch, allowlist, grants, per-model switch, daily cap, check order, store loss), image_jobs.feature, image_metering.feature, the other rules of curated_media.feature, image_results.feature, media_moderation.feature and the video files. These suites run on the in-memory store; the Postgres store is exercised by the store tests and the delivery run.

## Rulings Q6 to Q12 build notes (2026-12-10)

Built dark on wt/media-spec.

- Grants with media prices (Q6, Q7, M10):
  - Store: `price_image` and `price_video` on `rogerai.grants` (nullable, per 1,000,000 units; NULL is
    no price). `added_grant` on `rogerai.media_jobs`. Both are `ADD COLUMN IF NOT EXISTS`.
  - API: `POST /grants`, `PATCH /grants/{id}` and `POST /grants/{id}/reprice` take `price_per_mp` and
    `price_per_second` per unit. The stored per-1M fields are never read from a body. The grant view,
    the list and the added-grant view show `price_per_mp` and `price_per_second`, and the price words
    add "$x per megapixel" and "$x per second" after the chat price.
  - A reprice that names one media price keeps the other.
  - The added-grant view lists a media station with `public_per_mp` or `public_per_second`, and
    `above_public` compares the grant's media price with the station's.
  - CLI: `roger grant create --price-per-mp <P> --price-per-second <P>`; `roger grant show` prints an
    `image` and a `video` line; `roger grant list` shows the price words. `roger grant set` and
    `reprice` take `--price-per-mp` and `--price-per-second` too (founder ruling 2026-12-11): `set` keeps
    the secret and the broker refuses a raise there, naming reprice; `reprice` sends only the media prices
    stated, so the broker keeps the other; a reprice that only lowers is refused as a cut, and a new media
    modality is a reprice.
  - Scenarios: features/grants/priced_grants.feature, rule P22, tagged @later until the kg5 harness
    drives media jobs. media_grant_media_price_test.go covers each one.
- Q9: the orientation reader is bounds-checked against the APP1 payload and refuses an IFD that runs
  past it; it reads only a complete APP1, which the walk to the frame header already needs. Fuzzed.
- Q10: the lower limit is in mediaImageShapeOK, so it applies on a full fetch and on the verify pass.
  Exactly half is usable.

## Blocked stations (iOS 1.5)

Founder approval 2026-12-10: a per-account list of blocked stations, a release blocker for the iOS 1.5 media release (App Store guideline 1.2). The app spec is `roger-ios/docs/MEDIA-GENERATION-SPEC.md` section 8. `expires_at` on the job status stays as built in slice 3; no new expiry work (founder ruling 2026-12-10).

- B1 `POST /v1/media/blocks` with `{"job_id": "img_..."}` blocks the station that ran that job, for the caller's account. The broker resolves the job to its node; the caller never sends or learns a node id. The job must be readable by the caller under J5; a missing job, a malformed id, a job with no station yet and another account's job all get the same 404 "no such job". Answer 200 `{block_id, station, created_at}`. `station` is the public callsign the listings show (C10, Q12) and is absent for a private station. `created_at` is RFC 3339 UTC. Idempotent: blocking a station already blocked returns the existing block, 200.
- B2 `GET /v1/media/blocks` answers `{"blocks": [{block_id, station, created_at}]}`, newest first. The callsign is read at list time, so a station that has gone private since shows no callsign.
- B3 `DELETE /v1/media/blocks/{block_id}` answers 204. A block id that is unknown or belongs to another account gets 404 "no such block".
- B4 At most 200 blocks per account. A new block above that is 429 with code `media_block_limit`; re-blocking a station already blocked still answers 200. The count and the insert are one step per account, so two instances cannot pass 200 together.
- B5 Who may block: a signed request or a website session from an allowed Origin (the same callers as J5). Only signed-in accounts block (founder ruling 2026-12-11): a grant key cannot read or change blocks and gets 403 "Sign in to block stations"; blocks belong to the account, and a grant key only reaches its issuer's own stations anyway. Anonymous callers get 401 with the same words.
- B6 At submit (Z3 step 8), the caller's blocked stations are never picked. If no other station serves the model and size (for video: the station match of V2), and a blocked one would have, the submit is refused with 503 code `only_blocked`, message "only stations you blocked serve this model right now". Nothing is held. A grant key submit is not filtered by the grant owner's blocks: it only reaches the owner's own stations. When the block list cannot be read, the submit fails closed with 503 "media is unavailable right now"; it never dispatches to a station that might be blocked.
- B7 Blocks live in the shared store (`rogerai.media_blocks`, one row per account and node), so every instance applies them on the next submit. The table is created only if missing.
- B8 Every add and remove is audited in the media audit log, naming the account and the node. The audit is admin-only.
- B9 Blocks never appear on any public listing, are never shown or sent to the station, and never change a station's off-air state or counts.
- B10 Deleting an account deletes its blocks.
- B11 Media must be live (`mediaRegistrations` and a media store), otherwise the routes are 404, like the other media routes.

## Review fixes for media grants and blocked stations (2026-12-11)

From the review of 838f013b0 and 207ebaf8f.

- A grant prices chat only when it has a chat price, or when it carries no price at all (a free grant). A grant priced on media only never prices chat, even on a station that lists the same model id for chat and for media, and even when a saved copy recorded that model. This is checked when the price is read, so copies added before the fix are covered too.
- Only a grant's own media price covers media. The free and self flags never give media a price of 0 on an added grant: an added free grant leaves the station's media price and minimum in place. A free grant key and self-use stay free on media through the request's own pricing, as before.
- A grant with any media price, even 0, is never marked free: not at create, not on an edit, and not on a reprice where the chat price is 0/0. The grant view never shows `free: true` or the word "free" beside a media price.
- An edit cannot mark a grant with a media price free (400). Turning free off on an older grant that is free and has a media price is a raise (409), so it needs a reprice.
- An edit cannot widen the stations or models of any grant that charges something, chat or media (409, P17). A free grant with no price may still be widened.
- Rolling deploy: media grants stay off during any deploy that mixes old and new brokers. An old broker reads the free flag as free on media and does not know the media prices. Media registrations stay off during such a deploy anyway, as the slice 5 notes say.
- B2: each block stores whether its station was private when it was blocked. Blocking it again while it is private marks the stored block private. The list names a station only if neither the stored flag nor this instance's live flag says private, so an instance that never learned the station is private still names nothing.
- Grant usage in credits (founder ruling 2026-12-11, M10): `rogerai.grant_usage` gains `credits` and `rogerai.grants` gains `daily_credit_cap` and `monthly_credit_cap`, all `ADD COLUMN IF NOT EXISTS` (applied by `ensureColumns` since merge fix 4, 2026-12-12). The grant view shows both caps and `usage.day_credits` and `usage.month_credits`. A media file adds its charge once, when it settles. The credit add and the settle are separate writes, so a crash between them can miss one file's credits; it never counts a file twice.
- B10: on account deletion the blocks go first, retried up to 3 times. If they still cannot be deleted, the deletion fails with 503 and nothing is deleted.

## Merge and deploy fixes (2026-12-12)

From the merge and deploy review of 182050c9c. The founder approved the fixes.

- Screen (X2): media fails closed on both backends, groq included, for every outage with no verdict. Chat keeps its groq fail-open posture. See X2.
- Grants (P24 in features/grants/priced_grants.feature): media prices and credit caps stay dark until media registrations are on. While `ROGERAI_MEDIA_REGISTRATIONS` is off, a grant create, edit (PATCH) or reprice whose body carries `price_per_mp`, `price_per_second`, `daily_credit_cap` or `monthly_credit_cap` is refused with 400 "Media prices and credit caps are not available yet." before anything is read or stored. Clearing stays open (founder ruling 2026-12-12, after the review of 182050c9c..90f4b2ce3): a value of 0 or null is allowed while media is off, and only another value, a positive one above all, is refused. On an edit, null clears a media price (no price) and 0 or null clears a credit cap; 0 lowers a media price the grant has to 0. A 0 or null on a create or a reprice never adds a media price the grant did not have. A grant that still carries a media price, even 0, stays a paid key and is never marked free; a PATCH with `free: true` that clears every media price the grant has in the same body works and makes it free. So no grant made while media is off carries them, and chat on every such grant is priced, capped and keyed exactly as on main. A credit cap stored while media was on is not enforced while media is off, so it cannot refuse chat. Credits spent are still counted, so a cap is accurate once media is on. A media price stored while media was on is kept while media is off: such a grant stays a priced grant (never a bare API key) and does not price chat, which is the safe side; on main it would read as free.

- Station files (N7, D2): a station deletes a file at 24 hours even when it takes no job and serves no fetch. While a share has a media store, the node sweeps it once when the share goes on air and then every 10 minutes, and the sweep stops when the share stops. Before, the sweep ran only inside a new job's store and room check, so an idle station kept files past 24 hours.

- Start-up migration (merge fix 4): `ALTER TABLE ... ADD COLUMN IF NOT EXISTS` takes an ACCESS EXCLUSIVE lock even when the column is there, with no lock timeout, so a start waited behind any open transaction on the table (7 s behind one reader in review) and traffic on the table queued behind the start. This fix covers only the columns this version adds. The columns this version adds (`grants.price_image`, `price_video`, `daily_credit_cap`, `monthly_credit_cap`, `grant_usage.credits`, `media_jobs.added_grant`, `media_blocks.private`) are now applied by `ensureColumns` (internal/store/migrate_columns.go) after the schema: a column already in the catalog is skipped with no table lock; a missing one is added in its own transaction with `lock_timeout` 1 s, tried 10 times 1 s apart (it was 5 s and 3 tries until A10 of the second review fixes), and then the start fails with an error naming the table and column. The ALTERs main already had are unchanged and still run on every start, so a start can still wait behind a reader on those tables: `rogerai.grants` (main's `gen` column) and `rogerai.receipts` (`owner_share`, `relay_request_id`, `grant_id`) still take an ACCESS EXCLUSIVE lock with no lock timeout. Moving them is left to main.

- Test only (merge fix 5): the node_share.feature run-deadline outline no longer scales 300 s down to 6 s of wall clock, which left the 299 s row a 20 ms margin and failed under load. The node starts its run deadline through `imageRunContext`; the test records the deadline it was given (it must be 300 s) and fires it by hand when the answer is due after it. The rule is unchanged.

### Deploy notes: rolling back once media is on

`grantIsFree` on origin/main reads only the chat price (`in == 0 && out == 0`), and main knows nothing of credit caps or media prices. So once media registrations are on and any grant carries a media price, rolling the broker back to main turns every grant priced on media only into a free chat key (a bare API key that charges nothing), and drops every credit cap. The ruling (founder, 2026-12-12) is to revoke.

The old binary also knows nothing of media holds (fix 8 of 2026-12-13). Its orphan-hold sweep would return every open `img_` or `vid_` hold to the payer, so files delivered or verified after the rollback would go unpaid to their stations. The old binary cannot be changed, so the holds must all be closed before it runs. Before rolling back past this version, in this order:

1. Switch media off: both modality kill switches off on `/admin/media` (`{"action":"switch","modality":"image","on":false}`, the same for `video`). No new job is taken, queued jobs fail with a full refund, and running and ready jobs keep delivering, verifying and settling (F2).
2. Wait until no media hold is open. `GET /admin/media?view=holds` (admin key) answers `{"open", "image", "video", "held", "safe_to_roll_back"}` across every instance; wait for `open` 0 and `safe_to_roll_back` true (true only once both switches of step 1 are off too, A3). A ready job holds until its files settle, are verified (1, 3 and 6 hours after ready) or it expires (24 hours after ready), so allow up to about 24 hours after the last job went ready. The same check in SQL, usable any time (also once `ROGERAI_MEDIA_REGISTRATIONS` is off and the route is gone):

   ```sql
   SELECT count(*) AS open, COALESCE(sum(amount), 0) AS held
     FROM rogerai.pending_holds WHERE left(request_id, 4) IN ('img_', 'vid_');
   ```

   Keep `ROGERAI_MEDIA_REGISTRATIONS` on until it reads 0: with it off the media sweep stops, so verify passes and expiry stop and the holds never close.
3. Turn `ROGERAI_MEDIA_REGISTRATIONS` off on every broker instance, so no new media price or credit cap can be set while the cleanup runs.
4. In one transaction, revoke every grant priced on media only, then clear the media prices and credit caps on the rest:

   ```sql
   BEGIN;
   UPDATE rogerai.grants SET revoked = true
    WHERE (price_image IS NOT NULL OR price_video IS NOT NULL)
      AND COALESCE(price_in, 0) <= 0 AND COALESCE(price_out, 0) <= 0
      AND NOT self;
   UPDATE rogerai.grants
      SET price_image = NULL, price_video = NULL, daily_credit_cap = 0, monthly_credit_cap = 0;
   COMMIT;
   ```

   `<= 0` also catches a stored negative chat price, which charges nothing either (prices are clamped to 0 when billed). Clearing the media price alone is not enough: a grant priced on media only would then read as free on main.
5. Run the SQL check of step 2 once more; it must read 0. Then roll back.

While media registrations stay off, no grant can be given a media price or a credit cap (P24), but grants given one while media was on keep it, so the steps above still apply once media has ever been on.

### Deploy notes: a behaviour change outside media (A6)

A6 of the second review fixes changed the Stripe dispute webhook for every top-up, chat money included, and it is live whatever `ROGERAI_MEDIA_REGISTRATIONS` says. A dispute's chargeback rows and the charge's `recovered` amount are now written in one transaction (`ChargebackOnCharge`). If that fails the webhook answers 500 and Stripe sends the event again, where before the second write's error was ignored. And `recovered` goes up only on a dispute's first delivery: a redelivered event adds nothing, where before each delivery added the amount again and so counted one dispute two or more times. It is kept on purpose (re-review of 2026-12-13): it fixes a real double count. After the deploy, a redelivered `charge.dispute.created` event no longer moves `recovered`, and a dispute whose write fails shows up as a 500 in the Stripe dashboard until a redelivery succeeds.

## Money and store fixes before media goes on (2026-12-13)

The founder approved this fix list on 2026-12-13. Each rule covers image and video alike. Covered by `media_money_fixes_test.go` in cmd/rogerai-broker and internal/store (both stores, Postgres included).

### Fix 1: the signed receipt carries what was charged
- Every settled media file's receipt carries `charged` (the credits that file was actually charged, after the per-file minimum and the hold cap) and `station_share` (the part of that charge the station earned: charged x its share). Both are written as numbers, so a $0 charge reads `"charged":0`.
- They are broker-set: zeroed in the node's signing form like `unit` and `units`, so the node signature and the per-node chain hash are unchanged, and covered by the broker signature (sig_version 1). The store writes them once the charge is final, inside the settle transaction, and the broker signs the receipt there, so the signature never covers an amount that was capped afterwards.
- Every other receipt leaves both fields out, so no receipt signed before this fix changes its bytes: chat, voice, search and media receipts signed before 2026-12-13 still verify. The verifiers are `VerifyNode` and `VerifyBrokerCoverage` (internal/protocol); the broker, the CLI and internal/edge call only these, and none needs a change.

### Fix 2: a grant's credit caps count open media holds
- A grant's daily and monthly credit caps (M10) count, besides the credits it spent today and this month, every open media hold on a job it priced (an added grant) or made (a grant key), the way F4 counts the account's open holds. A submit passes the cap when credits spent + open holds + this job's hold > the cap.
- A grant the caller added that would pass a cap with this job gives no price (P19): the next cheapest added grant that fits prices the job, and only when none fits is it held and settled at the station's price and minimum, naming no grant (A4 of the second review fixes). A grant key's own media jobs are always free or refused before this check (a grant key cannot pay a hold), so no grant key submit is refused by it today; the pending founder scenario "a grant key's media spend is refused over its cap" is not decided here.
- The decision is made in the create transaction under a lock per grant, taken after the account locks, so many submits on one grant from many accounts cannot jointly pass its cap.
- A file's charge moves from the grant's open holds to its credits in the settle transaction itself (it used to be a separate write after the settle), so the measure never dips between the two and a crash can no longer miss a file's credits.
- The cap check every chat and media request makes (`grantCapCheck`) counts the grant's open media holds too, so a grant whose cap is full of open holds is at its cap.

### Fix 3: a refunded or charged-back top-up is not "paid"
- How reversals are recorded today: a Stripe `charge.refunded` runs `RefundLineage` (a `refund` ledger row on the wallet, and `recovered` on the charge's `checkout_charges` row goes up); a Stripe `charge.dispute.created` runs `ChargebackLineage` (a `chargeback` ledger row) and then `NoteRecovery` (`recovered` goes up); an Apple `REFUND` notification runs `RefundLineage` under `applerefund:<transaction>`. Every paid top-up is linked to its charge at credit time (`LinkCharge`: the Stripe checkout session, or `apple-txn-<transaction>`). Nothing records a dispute won back or an Apple refund reversed, so a reversal is final here.
- Rule (F4, F4a): an account is "paid" while it has at least one Stripe or Apple top-up that still stands, that is, whose charge has nothing recovered. A refund of any part of a top-up, or a chargeback on it, stops that top-up counting. A top-up whose charge was never linked (a failed `LinkCharge`) counts only while the account has no refund or chargeback at all. The hook is `HasPaidTopup`, read by the owner's raise and by a pending raise when it comes due, so a pending raise whose only top-up was reversed is dropped as before.
- The cap covers image and video spend together, so both are bounded by it.

### Fix 4: a free job writes one $0 metering receipt (M9)
- A free job (hold 0: a free offer, a free window, self-use, a free grant key, or a grant price of 0) writes exactly one receipt once all its files are resolved and at least one was delivered or verified: request id = the job id, the job's unit (`megapixel` or `second`), units = the megapixels or billed milliseconds delivered, `charged` 0 and `station_share` 0, co-signed by the broker. It is kept as a receipt row at cost 0 for the payer and the station, so the job shows in metering (`/me`, usage by model). It writes no wallet, hold, ledger, earnings or payout row. A job of which nothing was delivered writes none. A priced job keeps one receipt per settled file, as before.

### Fix 5: the media fee is the broker's platform fee
- The spec never set 90/10 as a media policy of its own: C1 says settlement is "the standard platform fee (the operator keeps 1 - fee of each file's charge, 90% today)" and M11 keeps the fee rules unchanged. The code had the 10% as a constant. A media job's station share and the curated media floor check (C1) now read the broker's fee setting, the one chat uses (`--fee`, `ROGERAI_FEE`). The default is still 10%, so the station keeps 90%. The house at cost still keeps the whole charge (Z6).
- The share is fixed on the job at submit, so a fee change applies to jobs submitted after it.

### Fix 6: the media tables are pruned
Each broker instance prunes once an hour from the media sweep, in batches of 1,000 rows per table, repeated while a batch is full for up to 30 s a pass (`PruneMedia`, `store.DefaultMediaRetention`; A2 of the second review fixes). The spec had no row retention; these defaults are conservative and await founder confirmation:

| Table | Kept | Never pruned |
|---|---|---|
| `media_fetches` (fetch leases) | until the lease expires (2 h) | a live lease |
| `media_fetch_bytes` (D5 daily bytes) | today and yesterday (UTC) | today's count |
| `media_jobs` | 400 days after the job finished | a job not finished (queued, running, ready), or one that still has `held_open` or a hold row (M6) |
| `media_upstream_costs` (C2) | 400 days after it was judged | an `open` record (its job is not resolved) |
| `media_audit` | 2 years | - |

- 400 days outlasts the card dispute window (120 days), app store refund windows and the 1 year preservation target in Z7, so a job row is still there for an abuse report, a chargeback or a payout question. The money itself lives in tables this never touches: receipts, ledger, earnings, earning lots, payouts and holds. Reports (`report.go`, csam rows at 90 days today) and blocks (B10) keep their own rules.
- Files themselves stay on the station, deleted at 24 hours (D2, N7); the broker stores none.

### Fix 7: two money items from the money review
- Verify claim (Z1). The claim on a job's verify pass held 10 minutes, but one pass can read for much longer: its files one after another, each up to the whole-fetch deadline (5 minutes plus the bytes at 64 KiB/s). With several brokers and a slow station, a second broker claimed the job while the first was still reading, both counted a try, and the next try's time was already past, so the 3 tries burned in one window and the file was written off: the station unpaid, the caller refunded. Now the claim lasts the slowest pass a job can make (four 16 MiB images, or one 256 MiB clip, plus 10 minutes: about 84 minutes), and a try counts only while the pass still holds the claim it was given (same try number and claim), so a pass whose claim lapsed and was taken over never adds a second try. A broker that dies mid-pass delays that job's next try by up to the claim, well inside the 24 hours.
- Owner lookup at submit. The submit read the station's owner and ignored a failed read, so the job went ahead with no owner on it, and each settled file added to the station's earnings balance with no earning lot behind it: earnings with no payout record. A failed read is now an error, never "no owner": the submit is refused 503 "media is unavailable right now" before any hold (Z3 step 13 needs the owner), image and video alike. The shared binding cache still stores a failed read as "no owner" for its TTL (cacheaccel.go, used by chat too); media reads the store again whenever the cache says "no owner", so it is not misled by it.

### Fix 8: rollback after media was on
- The deploy notes above now switch media off, wait until no media hold is open, and only then turn registrations off, revoke grants priced on media only (the founder's "Revoke them" ruling of 2026-12-12, unchanged) and roll back.
- The check: `GET /admin/media?view=holds` (admin only, like the rest of `/admin/media`), read from the shared store, and the SQL query in step 2 for when the route is gone.

## Second review fixes A (2026-12-13)

From the second review of the broker's money, store and sweep code. The founder said to continue with fixes on 2026-12-13. Each rule covers image and video alike. Covered by `media_review2a_test.go` in cmd/rogerai-broker and internal/store (both stores, Postgres included, where the rule is in the store).

### A1 a verify pass never holds up the media sweep
- The sweep used to wait for every verify pass it started, and one pass can read a slow station for up to its claim (about 84 minutes, Fix 7). For that long the instance enforced no queue or run deadline, no 24 hour expiry, closed no stuck hold, pruned nothing and failed no queued job of a paused model.
- Now each verify pass runs on its own, beside the sweep, at most 8 at once on an instance (`mediaVerifyMax`). The sweep claims only as many due jobs as it has free places, so no claimed job waits behind another pass, and then goes on at once. Everything else the sweep does runs every 15 s while passes are reading.
- Shutdown: when the broker stops, running passes are told to stop. A pass stops before its next file and ends the read it is in. A pass stopped this way gives its claim back without counting a try, so another instance (or this one after the restart) takes the job at its next sweep. The sweep loop waits for its passes before it returns.

### A2 pruning keeps up with the tables
- A prune pass (once an hour per instance, Fix 6) deletes in batches of up to 1,000 rows per table, each batch one short statement on an index. It repeats while any table's last batch was full, until nothing more is due or the pass has run 30 s (`mediaPruneBudget`). What is left at 30 s goes at the next hour's pass. The retention and what is never pruned are unchanged.

### A3 the rollback check needs media switched off
- `GET /admin/media?view=holds` answers `safe_to_roll_back` true only when no media hold is open and both modality switches, image and video, are off in the shared settings. It also answers `image_on` and `video_on`. Settings that cannot be read answer 503, as unreadable holds do.
- Rollback order (deploy notes): the steps are unchanged. Step 2 now also checks step 1. An instance reads the switches every 5 s, so a job can still be taken in the seconds after the switch, which is why step 5 runs the SQL check again before rolling back. If step 5 reads more than 0, turn `ROGERAI_MEDIA_REGISTRATIONS` back on and go back to step 2: with it off the sweep stops and that hold never closes.

### A4 the next grant prices the job when the cheapest is at its cap (M10)
- M10 says the cheapest grant not at its cap wins. Among the grants the caller added that cover the station and model and carry a price for the job's modality, the cheapest one whose credit caps this job fits (credits spent today and this month + its open media holds + this job's hold at that grant's price, Fix 2) prices the job. When it does not fit, the next cheapest is tried, and so on. The station's price and minimum apply only when no added grant fits. Ties go to the lower grant id.
- The station and tier choice (V3) price each candidate the same way, so the hold it compares is the one the job would get. A grant whose credits or open holds cannot be read counts as not fitting there; the hold shown is never lowered by a grant that may be at its cap.
- The create transaction still decides under the grant's lock (Fix 2). When it finds the chosen grant over a cap (another submit got there first), the next cheapest grant is tried in a new create, and the station's price only after the last.

### A5 the Postgres prune guard is tested
- Test only: a finished job past its retention with `held_open` 0 but a hold row still in `pending_holds` is never pruned, on Postgres as on the in-memory store.

### A6 a charged-back top-up never reads as paid
- A Stripe dispute used to write its chargeback rows (`ChargebackLineage`) and then, in a separate write whose error was ignored, add the amount to the charge's `recovered` (`NoteRecovery`). When that second write failed, the top-up still had nothing recovered and still counted as paid (Fix 3).
- Now both are one transaction (`ChargebackOnCharge`). If it fails, the webhook answers 500 and Stripe sends the event again. `recovered` goes up only on a dispute's first delivery; a redelivery adds nothing, where before every delivery added the amount again.

### A7 a file is billed only once it is measured
- A full fetch writes what it measured (an image's size; a clip's size and milliseconds) before the file settles. That write is tried 3 times. If it still fails, the file does not settle at that fetch: it stays unresolved and is billed when a later full fetch or verify pass measures it, or it is written off at the last verify try or at expiry. It used to settle anyway, billing an image at the full requested size and a clip at the seconds asked.
- A clip with no measured milliseconds is never billed: the "seconds asked" fallback is gone.
- A video job with no recorded tier (`resolution` empty) is measured against an unknown tier, so its clip is unusable (R4) and never billed. It used to skip the measure and bill the seconds asked.

### A8 the Range-read and full-fetch counts fail closed
- When a file's Range-read or full-fetch count cannot be recorded (a store error), the read is refused with 503 "media is unavailable right now" and the station is not asked. It used to go ahead uncounted.

### A9 the end-to-end image test runs more than once
- Test only: `TestMediaStationEndToEnd` uses a node id, model and caller of its own each run, so `-count` above 1 passes on Postgres.

### A10 small items
- Migration lock wait (merge fix 4): a missing column is added with `lock_timeout` 1 s, tried 10 times 1 s apart. Each try holds up reads of the table for at most 1 s; it was 5 s a try, 3 tries, about 17 s.
- Duplicate images (R5): a file whose sha256 matches another file of the same job is billed 0 only when that other file was settled (paid). A duplicate of a file that was written off, unusable or gone is billed like any file. It used to be billed 0 whenever an earlier index had the same sha256, so a job whose first copy was written off paid for neither.
- A station with no owner (not changed in this pass): a media job on a station with no owner on record still settles, and the station's earnings balance grows with no earning lot behind it (Fix 7 covers only a failed owner read). Refusing such a job, or refusing media registration without an owner, is the fix. It was left out because the test stations of most media suites have no owner, and node binding keeps the first owner, so either change means reworking those suites. It is next in line.
- Chat with media off (not changed, needs a ruling): every priced chat request on a grant writes the grant's credits (`AddGrantCredits`, one more transaction with two `grant_usage` writes), even while media is off. The P24 notes say credits spent are still counted while media is off, so a credit cap is right once media is on. Skipping the write while media is off would make chat match main, but a cap set later would miss that month's chat spend. Left as it is until the founder rules.

## Video build notes (2026-12-12): V1 to V6

Built dark on wt/media-spec from 5b7c07872. Every video route sits behind `mediaLive()`, the video kill switch defaults off, and the consumer allowlist defaults on.

- Protocol: a video offer declares `aspects` (16:9, 9:16, 1:1; none means 16:9), covered by the signature. `protocol.MediaVideoJob` {model, prompt, seconds, aspect, resolution, audio} is the job body on `PathVideos`; every field is sent, audio false included.
- Store: `media_jobs` gains `seconds`, `max_seconds`, `aspect`, `resolution` and `audio` through `ensureColumns`; each file keeps its measured (`ms`) and billed (`billed_ms`) milliseconds in the files JSON. An Idempotency-Key is looked up within its modality (J9), and the sweep reads each modality's jobs on their own page (J6).
- Broker (V2, V3): `POST /v1/videos` runs Z3 with the V1 field rules and their codes, the V2 narrowing (no station, `no_station_resolution`, `no_station_audio`, `no_station_aspect`, `seconds_too_long`), the V3 tier choice by the job's hold at the caller's price (ties to the lower resolution, then silent), a frequency code for private bands (as on the audio relay), and a hold of max(min_per_clip, price x seconds). Video keeps its own limits (3 active, max_price 10.00, 5 min queue, 15 min run), its own kill switch in the sweep and run, and its own back-off key (`<model>#video`). The image submit shares the gate, blocks and create steps. A clip settles on its billable milliseconds (M3) with a receipt of unit `second` whose Units are the billed milliseconds. The status shows `video.job`, seconds, aspect, resolution and audio, and once measured `duration_ms`, `width` and `height`.
- Listings (L1): each video offer lists `aspects`; each tier lists the largest max_seconds and the union of its stations' aspects.
- MP4 meter (V1): `media_mp4.go` reads the moov (brand, codec, tracks, tkhd against the sample entry, stts sum floored to the ms, mvhd within one frame, 8 to 120 fps, length up to max_seconds + 1 s, edit lists, AAC iff audio, tier and aspect), and a tail walker checks the boxes after the moov and that every sample's bytes sit inside an mdat before the held last byte is released. "One frame" in the edit-list rule is the video frame for both tracks (the live AAC edit is 22 ms short of its track). On a matched full fetch or verify pass the file records width, height and the measured ms.
- Station (V4): `openrouter-videos` in internal/agent/media_video.go, as N2 to N5 and the live checks describe: one create, a poll every 5 s at `{upstream}/{id}` until 13 minutes, the clip streamed from `unsigned_urls[0]` (keyed on the upstream origin only, vetted with no key elsewhere) straight to the store, at most 256 MiB.
- CLI (V5): `roger video` (seconds, aspect, resolution, --audio or --no-audio, max, -o, --json, --detach), and `roger share --media video` with `--aspects`, the N10 refusal and the N11 refusal ("share image and video in two runs for now").
- Scenarios run: video_jobs.feature 109 rows (TestVideoJobsBDD), video_metering.feature 52 rows (TestVideoMeteringBDD), video_results.feature 171 rows (TestVideoResultsBDD), the @video rows of media_moderation X2, the node half of node_share.feature's video rows, and the CLI half (node_share and cli_media). Left out and why are listed in each harness. One fixture note: the max_price rows of video_metering.feature hold up to 12.00 against the Background's 10.00 wallet, so the harness adds 10.00 for those rows.
- End to end (V6): `TestMediaVideoStationEndToEnd` runs the real agent against the real broker and a fake upstream. Live on 2026-12-12, a throwaway broker on 192.168.1.69:18431 with the branch's station (480p with sound, 16:9, 9:16 and 1:1, 0.05 a second, 0.15 a clip, max 15 s, curated over 0.02 a second, daily budget $1.00) made one 16:9 and one 9:16 5 s clip with `roger video`: each was ready in about 28 s, held and charged 0.25, measured 5041 ms at 848x480 and 480x848, billed 5000 ms, the station earned 90% (0.225 each), a second full fetch matched and Range after settle answered 206. Upstream cost $0.20.
- Not built: the dashboard count of video jobs whose upstream reported no cost (C2), fragmented MP4 (deferred), and the image CLI's default model (`roger image` with no `-m` sends no model, which the broker refuses; `roger video` picks the only listed video model).

## Before media goes on: station, download and client fixes (2026-12-13)

Founder-approved fix list of 2026-12-13, built on wt/media-fix-b. Each part below replaces the rule it names.

### FB1 the station budget counts billed failures (N8)

- Replaces "settles it to the real cost (the reported cost, else the worst case on success, else 0)" in the slice 4 review fixes.
- A job that ends counts, against the station's daily budget: the upstream's usable reported cost when it gave one; else the whole reservation (the job's worst case) when the upstream accepted the job; else 0.
- The upstream accepted the job when it answered the image POST or the video create with a 2xx, or when the whole request was written to the upstream and no answer came (a timeout, a reset). From then on a failure may still be billed: a file that is unusable, empty, too large or not the right type, a video the upstream says failed, a poll that runs past 13 minutes, a download that breaks, a broker cancel.
- 0 is counted only when the upstream never took the job: it answered with an error status or a redirect, or the request never reached it (no connection). A refusal at admission (`station_unavailable`: the budget or the disk) reserves nothing and counts nothing.
- Image and video follow the same rule.

### FB3 Range reads: a per-file limit and the whole file's sha256 (D5, D6, Z1)

- Each file answers at most 20 Range reads (`mediaRangeReadLimit`), counted on the file in the job store beside its full fetches, in the same atomic step, so every broker instance shares the count. The 21st is 429 "this file was already read by range 20 times". A file has one reader (its owner, J5), so the count is per account and file. A Range read the station never started sending (offline, unreachable) gives its slot back, as a full fetch does.
- Range reads still count toward the account's 2 GiB a day (D5) and the 4 open fetches (Z5), and never toward the 5 full fetches. A multi-range or unreadable Range header is still served whole and counts as a full fetch.
- Hash check (trust model): the broker hashes every full fetch against the node-signed receipt (D4) and cannot hash a part. So every content answer, 200 and 206, carries the whole file's sha256 from the receipt: `X-RogerAI-SHA256: <hex>` (the same value as the status's `files[].sha256`) and `Repr-Digest: sha-256=:<base64>:` (RFC 9530, the digest of the whole representation, not of the range). A client that puts a file together from ranges checks the result against it; the broker does not fetch the whole file to check a range.
- Resuming: Range works from the moment a full fetch is complete (Z1), as before. The broker sends no ETag or Last-Modified, so a background URLSession does not make resume data for these downloads; the iOS app restarts a failed download from byte 0 (MEDIA-GENERATION-SPEC section 8), which this limit does not touch.

### FB2 chat pickers never list media (L2)

- The TUI dial, the TUI agent picker and the node web console's chat picker read `/discover` without `?modality=`, which lists image and video offers beside chat (slice 5). Each now keeps a station only when its modality is chat, empty (an older broker) or the older `text`: an allow-list, the same one the broker's chat routing and the local picker rows use (`protocol.IsChatModality`). Voice, search, image, video and any kind the client does not know yet are never offered as a chat partner.
- The TUI builds no band from an image or video offer, so a media price never folds into a chat band of the same model id. A model the feed lists only as media is not offered to the agent even when it was tuned earlier in the session.
- The CLI's `roger models` already lists chat only (`--kind models`, C9).

### FB4 CLI gaps (L3, cli_media.feature C1, C3, C7, C9)

- `roger media cancel ID --json` prints one JSON object: `{"id", "status": "cancelled", "refunded": true}`, or `"already": true` for a job that was cancelled before. A refusal (running, done, ended) is the usual JSON error with exit 1.
- The wait in `roger image`, `roger video` and `roger media get` tries a status read again when no answer came (a network error, a dropped connection, a body that broke off) or the broker answered 500, 502, 503 or 504: after 1 s, doubling up to 30 s, until the job's own deadline, which is the broker's queue and run waits from the job's `created` time (image 2 + 5 minutes, video 5 + 15) plus 1 minute. A 4xx still ends the wait at once, and a 429 still waits its Retry-After.
- `--kind images` and `--kind videos` list the image or video stations, the same listing as `--modality image|video` (C9). An unknown kind is refused with "--kind must be models, voices, search, images or videos". The full listing without a kind still files media under OTHER (the IMAGES and VIDEOS sections of the full listing are not built).
- `roger image` with no `-m` uses the only image model on air, read from `/discover?modality=image`, as `roger video` does (Q18). With several it refuses before any submit: "several image models are on air: A, B. Pick one with -m". With none: "no station can make images right now". The broker still has no default model (image_jobs.feature: model omitted is 400). This replaces "Not built: the image CLI's default model" in the video build notes.

## Second review fixes B (2026-12-13)

The founder said on 2026-12-13 to continue with the fixes from the second review. Built on wt/media-fix-b. Each part below replaces or pins the rule it names.

### SB1 the video size comes from the SPS (R3, R4)

- Replaces "width and height come from the video sample entry as stored and must agree with tkhd" in R4.
- An H.264 track (`avc1`, `avc3`) must carry exactly one `avcC` with at least one SPS. An H.265 track (`hvc1`, `hev1`) must carry exactly one `hvcC` with at least one SPS (NAL type 33). R3 keeps H.265, so both are read. Any other video codec is unusable, as before.
- The meter reads each SPS up to its size: for H.264 the profile, chroma format, frame_mbs_only, the size in macroblocks and the frame cropping; for H.265 the chroma format, pic_width and pic_height in luma samples and the conformance window. The coded size is the size after cropping. Every SPS in the record must give the same size.
- That coded size must equal the sample entry's width and height, which must still equal tkhd's. A file whose headers claim a size its SPS does not code is unusable. The tier and aspect checks read this size, so a 424x240 encode with its headers edited to 1920x1080 is never paid as 1080p.
- Bounds: each SPS is read from at most its first 4 KiB after the emulation-prevention bytes are taken out. An exp-Golomb code longer than 32 bits, a picture over 8192 a side, a crop as large as the picture, more than 255 picture-order offsets, or an SPS that ends early is unusable. Nothing is allocated from a size or count the SPS claims.
- An SPS that only arrives in band (an `avc3` or `hev1` stream with an empty record) cannot be measured from the moov, so it is unusable.

### SB2 a short sample description (R3)

- An `stsd` too short to hold its entry count and one box header is unusable. It used to panic the reader. The crashing input is a seed of FuzzMP4Header.

### SB3 files a player cannot play are unusable (R3)

- Every sample is at least 1 byte (stsz). A zero-byte sample, and so an empty mdat, is unusable.
- No byte of the media data belongs to two chunks, in one track or across tracks. Each chunk runs from its `stco` or `co64` offset over its samples' sizes; two chunks that overlap are unusable. A file has at most 65,536 chunks in all its tracks; more is unusable (the overlap check sorts them, so this bounds its memory).
- Each box the meter reads appears at most once in its parent: `mvhd` in `moov`; `tkhd`, `edts` and `mdia` in a `trak`; `elst` in `edts`; `mdhd`, `hdlr` and `minf` in `mdia`; `stbl` in `minf`; `stsd`, `stts`, `stsz`, `stsc` and one of `stco` or `co64` in `stbl`; `avcC`, `hvcC` and `esds` in their sample entry. A second one, or both `stco` and `co64`, is unusable.
- An `mp4a` track is AAC only when its `esds` decoder config names MPEG-4 Audio (objectTypeIndication 0x40) with an AudioSpecificConfig whose audio object type is AAC (1 to 4), SBR (5) or PS (29), or names MPEG-2 AAC (0x66, 0x67 or 0x68). An `mp4a` track holding MP3, MP2 or anything else, or with no `esds`, is "an audio track that is not AAC". An H.264 track with no `avcC` is unusable (SB1).

### SB4 rotation (R4, closes video open question 4)

- The video track's tkhd matrix must have no rotation, flip or scale: a = d = 1.0 and b = c = 0 (16.16). A translation is ignored. A clip turned 90, 180 or 270 degrees is unusable.
- This keeps "the shape is read as stored" (open question 4 recommended it) and closes the hole it left: an 848x480 clip with a 90 degree matrix plays as 480x848 portrait, and used to pass a 16:9 job. Checking the displayed shape instead would need a founder ruling; no upstream has been seen to rotate.

### SB5 a station's downloads never wait behind its jobs (Z2, D3)

- Replaces "the fetch shares the station's pollers" (it was never written down; the build did it). A media share runs one more poller than its `--parallel`: a fetch poller. Every job still counts against `--parallel` slots, so no more jobs run at once than before.
- A poller that gets a fetch hands it to its own goroutine and polls again at once. The job pollers take a slot before they serve a job and give it back after. The fetch poller holds no slot while it polls, so when every slot is busy with a job (a video can run 14 minutes), the fetch poller is the one polling and picks the fetch up as soon as the broker hands it over.
- If the fetch poller gets a job instead, it starts it in the background when a slot is free and goes back to polling. When no slot is free it waits for one before polling again: that job was queued ahead of anything behind it at the broker too.
- A fetch runs under the share's context: Stop cancels every fetch in flight. Its HTTP client has a 10 s dial and TLS handshake bound, a 90 s bound on the broker's answer to each chunk (the broker answers once the bytes are written to the caller, and gives up on a stalled caller at 60 s), and 5 minutes for any one chunk, upload included.
- A share without a media store runs exactly `--parallel` pollers, as before.

### SB6 the station stops before the broker does (J6, N4)

- Replaces "The node stops polling 13 minutes after dispatch" in N4 and the station's run deadlines.
- The broker's run clock starts when it hands the job to the station's queue, before the station receives it. So the station's own clock, which starts when it receives the job, ends 60 s before the broker's: an image job runs at most 4 minutes on the station (the broker allows 5), a video job at most 14 (the broker allows 15).
- A video stops polling 12 minutes after the station received it, which leaves 2 minutes of its own run to download and hash the clip. Each poll GET has its own 30 s timeout, so one hung poll cannot use up the run; a poll that times out is tried again at the next tick, never a second create.
- A job that sat in the station's queue still eats into the 60 s margin. Putting the broker's deadline on the job would close that, but the job body is built in media_jobs.go and is left for the money and store work.

### SB7 the station's daily budget survives a restart (N8)

- The budget's state, today's UTC date and today's spend (reservations included), is kept in `budget.json` in the station's media directory, written to a temporary file and renamed, mode 0600. It is read at start.
- Missing: a fresh day at 0. Readable and dated today: that spend. Readable and dated another day: a fresh day at 0. Present but unreadable (not JSON, a spend that is negative, not a number or infinite, a date that is not a date): today counts as fully spent, and the station takes no media job until the next UTC day.
- A reservation is written before the job is admitted. If the write fails, the job is refused as `station_unavailable` and nothing is held, so a restart can never forget spend it admitted. A settle that cannot be written keeps its value in memory and is written with the next change. A crash mid-job leaves that job's worst case counted for the day: safe, never under.

### SB8 the disk check holds the space (N7)

- Replaces the disk half of "a refusal at admission (station_unavailable: the budget or the disk)": the check now reserves.
- At admission the station holds the job's worst case on its disk cap: n times 16 MiB for an image job, 256 MiB for a video. Kept files plus every hold must fit the cap, so two jobs can never both pass a check only one of them fits and one then fail after the paid upstream call.
- Each file the job writes is counted against its own hold, never against another job's. The hold is given back when the job ends, kept files or not.

### SB9 CLI (L3, cli_media.feature)

- Downloads: `roger image`, `roger video` and `roger media get` hash every file as it arrives. A file whose sha256 differs from its `files[].sha256` in the status, or from the `X-RogerAI-SHA256` header, is deleted (it was only ever a temp file) and the command fails with "the downloaded file does not match its sha256; it was not saved". It is not tried again.
- No `-m`: only models on air are counted. A listed offer with `online: false` is skipped, for image and video alike.
- The wait: a 429 waits its Retry-After, but never past the job's deadline (FB4), like any other answer that is tried again.
- A name that does not resolve (DNS) and a TLS certificate that does not verify (unknown authority, wrong host, expired or otherwise invalid) are not network blips: the wait and the submit do not try them again.
- `roger video` with a listing it cannot read says "could not reach the broker: try again shortly", as `roger image` does, not "no station can make video right now".
- A usage error is JSON when `--json` is anywhere in the arguments, even when the bad argument comes before it: `roger image --bogus --json "x"`, `roger media --json`.
- A broken download starts again at most 2 times: 3 full fetches in all, so 2 of the file's 5 (D5) are left for a later `roger media get`. The broker does not tell a client how many fetches a file has left, so the cap is fixed.

### SB10 media is never a chat model in a listing (L2)

- Web: the Playbox, the homepage market panel, the /models bands and the calculator read `/discover` or `/market`, which list image and video offers beside chat. Each now keeps an offer only through an allow-list (`isListable`): chat, the older `text`, or none (an older broker), the same set as the broker's chat routing. The Playbox, the market panel and the bands also keep `tts` and `stt`, which they already show in their own voice roles, never as chat. Image, video, search and any kind a page does not know are left out: never a chat model, never a vision chat model, never priced per token. The calculator, which prices tokens, keeps chat only. No web page shows media yet, so exclusion was chosen over media rows.
- CLI: the full `roger models` listing (no `--kind`) prints image offers under IMAGES (price per megapixel, minimum per image, sizes) and video offers under VIDEOS (tier, sound, price per second, minimum per clip, max seconds), after SEARCH and before OTHER. `--json` carries them as `images` and `videos`. OTHER is left for kinds this build does not know. This replaces "the full listing without a kind still files media under OTHER" in FB4.

### SB11 small fixes

- Station retention (D2, N7): the broker's 24 hours start at `ready`, which comes after the station answers. The station now keeps each file 24 hours and 10 minutes from the moment it answers the job (it sets the files' time then), so its copy is there for the broker's whole window. Replaces "for 24 hours after they are written".
- House prices (Z6): a house line whose price is more than 10 times its recorded upstream cost does not start, as a price below the cost already did: "the house price 0.5 is more than 10 times the recorded upstream cost 0.02 (2026-12-12): check the line". It catches a slipped decimal point. A recorded cost of 0 skips the 10 times check.
- Receipts: the node signs `media_files` into a media receipt. A client or SDK built before the media wire computes the signed bytes without that field, so it cannot verify a media receipt (its check fails; it never passes a wrong one). Verify media receipts with a build that knows `media_files`.

## Third review fixes (2026-12-13)

From the third security review of wt/media-spec at 6c4208053. The founder said on 2026-12-13 to continue with fixes. Each rule covers image and video alike. Covered by `media_review3_test.go` in cmd/rogerai-broker (on the in-memory store and, with `ROGERAI_TEST_DATABASE_URL` set, on Postgres where the rule touches the store) and by `media_review3_test.go` in internal/store. The founder rulings of 2026-12-12 stay as they are: garbled screening verdicts on media keep chat's rules (X2), owners can clear media fields on grants while media is off and null always clears (P24), and grant credits keep counting while media is off.

### Founder rulings (2026-12-13)

Recorded here as given; none needs a code change.

1. Media screening keeps chat's allowed categories: a groq verdict of S2, S7 or S8 is logged, not refused (X2).
2. A file that settled and later fails the buyer's downloads stays charged, as Z1 says. No refund, no clawback.
3. A rotated video stays refused (SB4).
4. No broker deadline is put on the job. The station keeps its fixed limits: image 4 minutes, video 14 minutes (SB6).

### T1 media off looks like origin/main

"Media off" here means `ROGERAI_MEDIA_REGISTRATIONS` is not `1`.

- Reports (X5). `/report` treats a request id shaped like a media job id (`img_` or `vid_` and 32 hex digits) as a media job only while the media routes are live (registrations on and a store that keeps media jobs). With media off, the report records the request id and node id as given, exactly as origin/main does. It used to resolve the caller and drop the id even with media off.
- Grant views (the owner's create, list, show, edit and reprice answers). With media off, `usage` carries `day_tokens` and `month_tokens` only, as on main: `day_credits` and `month_credits` are left out. `daily_credit_cap` and `monthly_credit_cap` appear only when the grant carries one (a stored value above 0; 0 means none, so it is the field's null), so an owner can see a cap that was set while media was on and clear it. `price_per_mp` and `price_per_second` appear only when the grant has that price, as before. Credits are still counted while media is off (ruling); they are just not shown, since main has no such field and a cap is not enforced while media is off. With media on, the views are unchanged.
- Grant edits. origin/main decodes a PATCH into its own fields and ignores every other key, so `price_per_mp: 0` or `price_per_second: 0` is a no-op there. With media off, a 0 for a modality the grant has no price for is now ignored the same way: it no longer answers 409 ("widen") or, beside `free: true`, 400 ("free or price"). A 0 on a price the grant has still lowers it to 0, and null still clears it (ruling, unchanged). A credit cap of 0 or null still clears the cap. A create and a reprice already ignored such a 0.
- A grant priced on media only, with media off. Its bare key is refused for chat ("a priced grant is never an API key"), where main would accept it as a free key. The cause: `grantIsFree` reads `Grant.Priced()`, which counts a media price above 0. This is left as it is, on purpose. On main such a grant reads as free, so matching main would turn the key into a free chat key on every station of its owner, a price its owner never set. That is the hole the founder's "Revoke them" ruling of 2026-12-12 closes before a rollback (deploy notes, step 4), and P24 already pins "such a grant stays a priced grant (never a bare API key)". A grant with a chat price is refused bare on main too, so the only difference is a grant whose only price is a media price above 0, which can exist only if media was on. Changing it needs a founder ruling.

### T2 the chat goldens come from origin/main

- The four goldens behind `TestChatListingsByteIdenticalToBeforeSlice5` and `TestChatListingsUnchangedBesideAnImageOfTheSameID` (`testdata/media_slice5_chat_*.golden.json`) were generated at a branch commit (60cf6d7c2). They are now generated at origin/main (e6904543c) from the same two chat stations, in a temporary worktree that was removed afterwards. `/categories` came out byte for byte the same. `/discover`, `/market` and `/v1/models` differ only in the fields the test leaves out because they read the wall clock (the signal terms other than the total, and `created`). The branch passes against them with media off (registrations off, with and without a media node) and with media on and dark. No code change was needed.

### T3 the idempotency fingerprint is keyed (J9)

- The fingerprint an Idempotency-Key is compared against was an unsalted sha256 of the model, the prompt and the other submit fields, and it is kept on the job row for 400 days (Fix 6) while the prompt is cleared at `ready`. Anyone who could read the table could test a guessed prompt against it.
- Now it is HMAC-SHA256 over the same length-prefixed fields, keyed by `deriveSecret("rogerai media idempotency v1")`: an HMAC of that label under the broker's ed25519 seed (`BROKER_PRIVATE_KEY`), the way the affinity and home network keys are derived. Every instance runs with the same broker key (it co-signs receipts, and `ROGERAI_REQUIRE_BROKER_KEY` refuses to boot without it), so the fingerprint is the same on every instance and after a restart.
- Rolling deploy. A new instance also accepts a job whose stored fingerprint is the old unsalted one, when the request matches it, so a retry of a job made by an old instance is answered with that job. An old instance cannot read the new fingerprint, so a retry that lands on an old instance during the rollout of a job made by a new one answers 422 "this Idempotency-Key was used with a different request". That is a refusal, never a second job or a second hold, it lasts only while old instances are serving, and media routes are 404 until the founder turns `ROGERAI_MEDIA_REGISTRATIONS` on, so this matters only when the upgrade happens with media already on. Two submits with one key racing in the create transaction, one from each version, can also get that 422. Rows written before the upgrade keep their unsalted fingerprint until they are pruned.

### T4 the refused admin change keeps only a network prefix

- A refused `/admin/media` change writes one audit row a minute per caller address (`refused:<address>`), kept 2 years (Fix 6). The row now stores the caller's network, not the address: the /24 of an IPv4 address (`refused:203.0.113.0/24`) or the /48 of an IPv6 address (`refused:2001:db8:1::/48`), from the start. An IPv4 address carried in IPv6 is written as IPv4. An address that does not parse is written as `refused:unknown`.
- The once a minute limit still counts per full address, in memory only. The broker log line for a refused change that is not written keeps the address, as every other broker log line does.
- Rows written before this fix keep the full address until they are pruned at 2 years.

### T5 the file counters fail closed on any store error (A8)

- A content request reads the job, then the file's state, then takes a slot. A store error on any of the three now answers 503 "media is unavailable right now" and the station is not asked. The job read used to answer 404 (as if there were no job) and the file state read used to answer as if the file were fine (not unusable, not gone, not complete), so a file that was unusable or gone could be asked of the station again when the state read failed and the slot write did not.
- A slot (full fetch or Range read) counts only when the store says the write landed: the counter takes its answer from the store's own "changed" result, never from a flag set inside the change before the commit.
- Giving a slot back, and marking a file unusable or gone, are still best effort: a failed write is logged, the slot stays used and the file stays unresolved (it is then billed or written off by the verify pass), which is the closed side.

### T6 a media job needs a station with an owner

- A media job on a station with no owner on record is refused at submit, before any hold, with 503 "this station cannot take media jobs right now: it has no owner on record", image and video alike. It used to go ahead, and each settled file added to the station's earnings balance with no earning lot behind it. A failed owner read is still 503 "media is unavailable right now" (Fix 7).
- A media registration is already owner-only (P8). It now also fails when the store cannot record the station's owner: 503 "could not record this station's owner - try again", and the station is not put on air. It used to ignore that write's error.
- This closes the A10 note "A station with no owner (not changed in this pass)".
- Test fixtures: the stations the media suites put on air by hand are bound to an owner through one shared test helper (`bindTestStations`), called where those rigs are built.

### T7 a signed Range read signs its Range (D6)

- A signed content GET (`/v1/images/{id}/content/{i}`, `/v1/videos/{id}/content`) that carries a `Range` header must sign it. The canonical request is unchanged in shape (`CanonicalRequest`: method, path, timestamp, body hash). For such a request the signed body is the bytes `Range: ` followed by the header value exactly as sent (`protocol.MediaRangeSignedBody`), where a GET without Range signs the empty body as before. So a captured signed request cannot be replayed with a different range, or turned into a Range read.
- A signed Range read whose signature does not cover that Range is answered like any bad signature on the content route: 404, the same as a missing job.
- Compatibility: a content GET with no Range is signed and verified exactly as before. Neither client sends Range on these routes (the iOS app fetches whole files with no Range, MEDIA-GENERATION-SPEC section 8; the CLI restarts a broken download from byte 0, SB9), so no shipped client changes. A grant key (bearer) is not a signature and is unchanged.
- No replay cache. An identical replay of a captured signed GET still works for the 5 minutes of `SigMaxSkew`. A seen-signature set that holds across instances would need a shared write on every content request; it is not added. A replay is still bounded by the file's 5 full fetches and 20 Range reads, the account's 2 GiB a day and 4 open fetches, and it needs the request in clear, which TLS prevents. Follow-up if wanted: a nonce (`X-Roger-Nonce`, already verified when present) with a seen-set in the shared store.

## Re-review fixes (2026-12-13)

From the re-review of wt/media-spec at d4c5b863c. The founder said on 2026-12-13 to continue with the fixes. Each part below replaces or pins the rule it names. The meter parts (RR1 to RR4) are covered by `media_mp4_rr_test.go` in cmd/rogerai-broker, and RR13 to RR16 (from the fourth meter review, 2026-12-14) by `media_mp4_rr13_test.go`.

### RR1 the decoder configuration holds only what its lists say (R3, SB1)

- Replaces "Every SPS in the record must give the same size" in SB1. A decoder reads every NAL unit in a decoder configuration record by its own header, not by the list it sits in, so the meter now does the same.
- `avcC`: the SPS list holds exactly one NAL unit and it is an SPS (type 7). Every NAL unit in the PPS list is a PPS (type 8). An SPS extension (type 13) is not allowed in either list. When the record carries the High profile extension after the PPS list, its SPS extension count must be 0, and nothing may follow it. Anything else is unusable.
- `hvcC`: each array is labelled with a NAL unit type, and every NAL unit in it must carry that type in its own header. The labels allowed are VPS (32), SPS (33), PPS (34) and SEI (39, 40). The record holds exactly one SPS. Anything else is unusable.
- So an SPS can no longer hide in the PPS list, in an array labelled 34, or beside a second SPS that codes another size. The size the meter reads is the size of the one SPS a decoder will use.

### RR2 an SPS in the samples must be the record's SPS (R3, SB1)

- Replaces "An SPS that only arrives in band (an `avc3` or `hev1` stream with an empty record) cannot be measured from the moov, so it is unusable" in SB1, and the `avc3` and `hev1` rows of the codec table in video_results.feature.
- Only `avc1` and `hvc1` sample entries are usable. `avc3` and `hev1` are unusable: R3 asks for H.264 or H.265, not for these entries, and every live clip so far is `avc1`.
- A decoder also reads an SPS that arrives inside a sample. So as the media data streams past, the meter walks the video track's samples in file order, NAL unit by NAL unit, with the record's length size (1, 2 or 4 bytes; 3 is unusable). An SPS in a sample (H.264 type 7, H.265 type 33) must be byte for byte the SPS in the decoder configuration. Any other SPS is unusable, so a 424x240 encode that repeats its SPS in band cannot pass as 1080p with only its moov edited.
- A NAL length that runs past the end of its sample is unusable. A NAL length of 0 is skipped, and fewer bytes than a length field at the end of a sample are ignored, as a decoder does; neither can hold an SPS.
- Bounds: the walk reads NAL lengths and the first byte of each NAL header, and compares an SPS byte by byte as it passes. It holds no sample bytes between reads and allocates nothing per sample. The video track's chunk list (at most 65,536, SB3) is sorted once by offset when the walk starts.
- Checked first on the real clips: every grok clip of 2026-12-09 and 2026-12-12 and both e2e clips carry their one SPS in the record only, none in band, so they are unchanged.

### RR3 no rotation in the movie header either (R4, SB4)

- Extends SB4. The `mvhd` matrix is applied to every track, after the track's own, so a 90 degree `mvhd` matrix plays an 848x480 clip as 480x848 portrait just as a `tkhd` one does.
- The `mvhd` matrix must have no rotation, flip or scale, by the same rule as `tkhd`: a = d = 1.0 and b = c = 0 (16.16). A translation is ignored. Anything else is unusable.
- An `mvhd` too short to hold its matrix (100 bytes for version 0, 112 for version 1, with the version and flags) cannot be read and is unusable.

### RR4 and RR5 the meter's adversarial tests and the fuzz seeds

- Each trick in RR1 to RR3 has a test that fails on the meter before its fix: an SPS in the PPS list and in an `hvcC` array labelled 34, built from real libx264 and libx265 encodes with the headers edited to 1920x1080; a 424x240 libx264 and libx265 encode that repeats its SPS in band, with its record, sample entry and tkhd edited to 1920x1080; and a 90 degree `mvhd` matrix on a built file and on a real encode. The encodes are small files in `testdata/mp4`.
- Every real grok clip on the test machine is run through the whole meter (header, judge, tail) at its own tier, shape and sound: the 2026-12-09 clip, the 2026-12-12 clips L1, L2, L3, L6, L7 and L8, and the two e2e clips with their two delivered copies. All are usable. L9 (silent) is unusable as before: its moov comes after its mdat (R3, the live check of 2026-12-12). The test skips a clip that is not on the machine.
- FuzzMP4Header's seeds are kept small (the C2PA `uuid` seed is 40 bytes, not 13,672), so the fuzzer does not spend its time minimizing large inputs. Run it with `-fuzzminimizetime=0` as well, for example `go test ./cmd/rogerai-broker -run '^$' -fuzz FuzzMP4Header -fuzztime 5m -fuzzminimizetime 0`.

### RR6 a duplicate is decided inside the settle (R5, A10)

- Replaces where A10's rule is applied, not the rule: a duplicate image is free only when a file of the same job with the same sha256 is already settled.
- The broker used to read the job, decide "the twin is already settled" and then settle, outside the settle's transaction. Two identical files settling at once both read "not yet" and both were billed (17 of 40 runs in the reviewer's probe).
- Now `SettleMediaFile` decides it, on both stores, under the job's lock (the row lock `FOR UPDATE` on Postgres, the store lock in memory), in the same step that charges: when another file of the job with the same non-empty sha256 is settled, the charge is 0. Of two twins settling at once exactly one is billed. A twin that is written off, unusable or gone is not settled, so the duplicate is billed, as before.

### RR7 verify passes give their claims back on SIGTERM (A1)

- A1 said a pass stopped by shutdown counts no try and gives its claim back. That only ran when the broker's stop channel closed, which happens in tests: in production the broker runs with no stop channel and shuts down on SIGTERM, so the passes ran on and their claims stayed until the lease ran out (more than an hour).
- Now the SIGTERM drain stops the verify runner first, beside the HTTP drain: the passes' context ends, each running pass gives its claim back without counting a try, and the drain waits for them within the same grace (30 s). Once the drain starts, the runner takes no new pass, so the sweep that keeps running during the drain claims no verify job.
- Covered through the real shutdown path: a test runs the broker's serve loop with no stop channel, holds a verify pass, sends the process SIGTERM, and checks the claim is back and no try was counted.

### RR8 the fetch poller never waits for a job slot (SB5, SB6, Z2)

- Replaces in SB5: "When no slot is free it waits for one before polling again: that job was queued ahead of anything behind it at the broker too." While it waited, no poller was left to pick up a fetch: with `--parallel 1` and one running job, a fetch waited more than 5 s in 13 of 20 runs.
- Now the fetch poller takes a free slot only if one is free at once. When none is, it answers the job `station_unavailable` (503) before any upstream call, and polls again at once. Nothing was held or spent for that job. The broker fails the job and refunds it, as for any `station_unavailable`. The job pollers still wait for a slot as before; they do not serve fetches.
- Replaces in SB6 "the station's own clock, which starts when it receives the job": the run clocks now really start when the poller receives the job, not after it waited for a slot. An image job's 4 minutes, a video job's 14 minutes and the video's 12 minute poll limit all count from the moment the job was received. A job that has already used up its run (an image past 4 minutes, a video past 12) by the time it gets a slot is answered `station_unavailable` before any upstream call, so the station never pays for a clip it would have to give up on.

### RR9 the CLI submit does not resend a DNS or certificate failure (SB9, C12)

- SB9 said the wait and the submit do not try a name that does not resolve, or a certificate that does not verify, again. The wait kept to it; the submit still resent every error that was not a broker refusal, three times in all. Now the submit resends only an error `IsTransient` calls a blip (no answer came: a dropped connection, a refused dial, a body that broke off), with the same Idempotency-Key, as C12 says. A broker refusal is still never resent.
- Replaces "A name that does not resolve (DNS) ... are not network blips" in SB9 for one case: a resolver that timed out (`DNSError.IsTimeout`, or any DNS error other than "not found") is a blip and is tried again. Only "not found" (`IsNotFound`) is final. A certificate that does not verify stays final.

### RR10 a 429 never sleeps past the job's deadline (SB9, FB4)

- SB9 said a 429 waits its Retry-After but never past the job's deadline. The check only stopped a wait from starting after the deadline: the sleep itself was max(Retry-After, 1 s) with no cap, so a Retry-After of an hour slept an hour. Now every sleep in the wait (a 429's Retry-After, and the backoff after a blip) is cut to the time left before the job's deadline. When none is left, the command stops with the last error.

### RR11 small fixes

- Tests: `TestMediaFullFetchSlotReleasedWhenStationNeverSends` raced the fake station's first poll against marking the station offline; a poll that landed after it marked the station live again (98 of 200 runs failed under `-race -cpu 1`). It now waits for the first poll and stops the poller before marking the station offline (0 of 200).
- The measure write (A7) is tried 4 times, waiting 100 ms, 400 ms and 1 s between tries, instead of 3 times back to back, so a database blip of a second does not leave a delivered file unbilled until a verify pass.
- Station pick (T6): the pick skips a station with no owner on record, image and video alike, so when an owned station can take the job it gets it. It used to pick the ownerless station and then refuse the job with "it has no owner on record". When the only stations left have no owner, the submit still answers T6's 503. A station whose owner could not be read is not skipped: the submit then answers "media is unavailable right now", as T6 says.
- CLI downloads (SB9): a file with no sha256 anywhere, none in `files[].sha256` of the status and no `X-RogerAI-SHA256` header, is not kept. It is deleted (it was only ever a temp file) and the command fails with "the broker sent no sha256 for this file, so it cannot be checked; it was not saved". It is not tried again. The broker always sends both, so this only stops a broker or proxy that drops them from slipping an unchecked file through. A test also pins that the status hash alone catches a bad file when the header is missing.
- Station budget (SB7): an unreadable `budget.json` used to stay unreadable, so every restart read it again as "today fully spent" and the station never took a media job again. Now the first time the station uses it, it writes `budget.json` again as today fully spent, so a restart the same day still takes nothing (never open within the same day), and the next UTC day starts at 0 as for any older day. The station also writes the file at the start of each new UTC day. After the rename, the media directory is synced as well, so the rename itself survives a power cut.
- Tests: `TestMediaFetchIsNotStarvedByJobs` sent exactly `--parallel` jobs, so the job pollers could take them all and the fetch poller was never tested holding a job; it passed with the fetch poller serving jobs in its own loop. It now sends one job more than `--parallel`, so every job poller is busy or waiting for a slot, and repeats the check 8 times for each `--parallel`, since which poller takes which job is a race. With the fetch poller's `go serve()` made a plain call it fails.
- Tests: the TUI picker test now fails when either filter is removed. It checks the dial builds no band from a media offer (so no media band exists and a media price never folds into the chat band of the same id), and, separately, that a media model the person tuned earlier is not offered to the agent even though no band names it. Each filter was removed in turn to see the test fail.
- Web console: `chatCannotTalk` lowercases and trims the modality before it reads it, as the broker and the TUI do, so a station that sends `Chat` or `TEXT` is still a chat partner and `Image` or `VIDEO` is still left out.
- The chargeback change of A6 touches chat money too and is live with media off. It is kept, since it fixes a real double count, and it is now named in the deploy notes ("Deploy notes: a behaviour change outside media (A6)").

### RR12 the station's file fetch does not link the harness (N5)

- The media file fetch (`internal/agent/media_fetchurl.go`) used `harness.VetIP` and `harness.ParseLooseIP`, so the node and sharing path linked `internal/harness`, the tool-executing harness. That broke the isolation rule in `web/test/broadcast-gpu-isolation.test.mjs`: only `internal/tui` and `internal/webui` import the harness.
- The address guard (`VetIP`, `ParseLooseIP` and the reserved ranges they use) now lives in `internal/netpriv/vet.go` and uses netpriv's own classes. The harness web fetch and the station both call it, so there is still one guard. `internal/harness/vet_export.go` is gone. The blocked addresses are unchanged: loopback, private, link-local, CGNAT, reserved and not global unicast, and the inet_aton forms (2130706433, 0x7f000001, 0177.0.0.1, 127.1). Its table tests moved with it, case for case.
- `TestNodeAndSharingPathNeverLinkTheHarness` (internal/agent) fails when any package under `internal/agent`, `internal/node` or `internal/station` links `internal/harness`, read from `go list -deps`, with `internal/tui` as the positive control.
- The private-address scan in `netpriv_bdd_test.go` needed no change: its allow-list already covers every file under `internal/netpriv/`, and the moved ranges are not among the ones it looks for.

### RR13 the samples hold only NAL units a decoder reads as pictures or headers (R3, RR2)

- From the fourth meter review (2026-12-14), B1. A sample can carry a whole AVCDecoderConfigurationRecord: ffmpeg's H.264 decoder takes a sample that starts with `buf[0] == 1`, `buf[2] == 0` and `buf[4] & 0xFC == 0xFC` and holds a valid SPS and PPS list as new extradata. With 2-byte NAL lengths the meter read such a sample as one NAL unit of type 0 and never saw the SPS inside it. The reviewer's file (a 424x240 libx264 encode, a 1080p SPS in the moov, sample 0 an inline record of the 424x240 SPS and PPS padded to 358 bytes) was billed as 5 s of 1080p; ffprobe decodes 120 frames at 424x240.
- Extends RR2's walk. In every video sample, a NAL unit (of length 1 or more) is unusable when its forbidden_zero_bit is set or its type is not one a decoder reads as a picture or a header:
  - H.264: types 1 to 12 only. Type 0 and 24 to 31 (unspecified) and 13 to 23 (reserved, and the SVC, MVC and 3D extensions this meter does not read) are unusable.
  - H.265: types 0 to 9, 16 to 21 and 32 to 40 only. 10 to 15, 22 to 31 and 41 to 47 (reserved) and 48 to 63 (unspecified) are unusable. The NAL unit must also be in the base layer (nuh_layer_id 0) with nuh_temporal_id_plus1 not 0, and at least 2 bytes long.
- A sample whose first five bytes match ffmpeg's inline record pattern above is unusable, whatever its NAL units are.
- Bounds: the walk keeps the first header byte of the NAL unit it is passing and the first five bytes of the sample it is in. Nothing else is held or allocated.

### RR14 the SPS profiles and layers the meter reads (R3, SB1)

- B2. The H.264 SPS carries chroma_format_idc, bit depths and scaling lists only for some profile_idc values, and decoders do not agree on the list: the meter read those fields for 134, 135 and 139 but not 144, and ffmpeg does the reverse (it also reads them for 44, 83, 86, 118, 128 and 138). The reviewer's profile 144 SPS read as 1920x1080 to the meter and as 424x240 to ffmpeg.
- An H.264 SPS (in the record, and so in band too, RR2) must have profile_idc 66, 77, 88, 100, 110, 122 or 244. Any other value is unusable. The high fields are read for 100, 110, 122 and 244, as every decoder does.
- H.265 has no such split before the picture size: the profile_tier_level syntax does not depend on the profile. It does depend on the layer: a decoder reads an SPS with nuh_layer_id above 0 with the multi-layer syntax (F.7.3.2.2.1), which can drop the profile_tier_level. So the record's SPS must have nuh_layer_id 0 and TemporalId 0, and a sample's NAL units must be in the base layer (RR13).

### RR15 the picture and the time a player shows (R3, R4, M3)

- B3. A `clap` box makes a player crop. On a real 854x480 clip, a 16x9 `clap` makes ffmpeg output 16x8 frames, and the meter billed 480p. A `clap` in the video sample entry must cover the whole picture the SPS codes: width N/D equal to the coded width, height N/D equal to the coded height, both offsets 0 and every denominator above 0. Anything else, or two `clap` boxes, is unusable.
- Should-fix 3. A non-square pixel aspect stretches the picture to another shape than R4's check. A `pasp` box must say square pixels (hSpacing equal to vSpacing, above 0), and so must the VUI of the H.264 or H.265 SPS: aspect_ratio_idc 0 (unspecified) or 1 (1:1), or 255 with sar_width equal to sar_height and above 0. An H.265 VUI must not carry a default display window, a second crop that some players apply (ffprobe with `-apply_defdispwin 1` shows a libx265 clip with one at another size). Two `pasp` boxes are unusable. The H.265 SPS is now read through to its VUI (scaling lists, PCM, short-term and long-term reference picture sets), with the same bounds as before.
- B4 and should-fix 1. The billed duration is now the time the frames are on screen, not the stts sum:
  - The presentation runs from the earliest composition time (decode time from stts plus the `ctts` offset, read as signed for both versions, as players do) to the latest composition time plus that sample's duration, over every sample. With no `ctts` it is 0 to the stts sum. It must be within one frame (the average) of the stts sum, else unusable: negative offsets that squeeze 120 frames into 0.46 s while stts says 5 s are refused. A `ctts` that does not count exactly the stts samples, or a second `ctts`, is unusable. The walk goes over the stts and ctts runs together, so it is linear in the tables, not in the samples.
  - With an edit, only the part of the presentation from media_time to media_time plus the segment (in the track's timescale) is billed. An edit that shows none of the frames is unusable.
  - Should-fix 2. The video track's tkhd duration (movie timescale) and mdhd duration (track timescale) must each agree with the billed duration within one frame plus 100 ms, else unusable. Together with the edit rule this means an edit may skip at most about one frame plus 100 ms of shown frames: the reviewer's clip whose edit starts 1 s into the media (ffprobe: 96 frames over 4 s, billed 5000 ms) is now unusable.
  - The live clips are unchanged: their media_time of 1024 at 12288 is exactly the B-frame delay before their first frame is shown, so every grok clip of 2026-12-09 and 2026-12-12 and every e2e clip is billed the same milliseconds as before (5041 ms for the 5 s clips, 1041, 7041 and 15041 ms for L1, L3 and L2).
- This tightens R3's edit list rule and changes what R4 and M3 call the measured duration. The founder approved the R3 change on 2026-12-14, and R3, R4 and M3 above now say so.

### RR16 the decoder configuration order, a disabled track, and the tests

- An `hvcC` must list its parameter set arrays in decoding order: VPS, then SPS, then PPS, with a VPS array before the SPS. SEI arrays may sit anywhere. ffprobe decodes 0 frames of a real libx265 clip whose arrays were reordered PPS, SPS, VPS; the meter used to accept it.
- A video track whose tkhd flags do not have track_enabled (1) set is unusable: players do not show it.
- Each fix has a test in `media_mp4_rr13_test.go` that fails on the meter before the fix, on a real file where one exists: the reviewer's inline record and profile 144 files rebuilt from libx264 encodes, a `clap` added to the real 854x480 clip, libx264 and libx265 encodes with a 2:1 pixel aspect and a libx265 encode with a display window, and libx264 encodes with an edit that skips 1 s, with a squeezing `ctts`, with tkhd and mdhd saying 15 s, and with the track disabled. They are small files in `testdata/mp4` (flat gray, 3 to 6 KB). The inline record, `ctts` and 2:1 clips are also FuzzMP4Header seeds.
- One row of video_results.feature changes with the approved R3 change: an edit with media_time 1 s and a 5042 ms segment on the 5041.667 ms track was usable and is now unusable.
