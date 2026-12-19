# Media API: the video job lifecycle. @media @video
#
# v3.4, approved by the founder 2026-12-09 (docs/media-api.md v3.4, 2026-12-09). v3.5 (2026-12-12,
# phase V0): the founder's video rulings of 2026-12-12 (aspect, resolution and audio on the request,
# stations filtered on max_seconds) are written in. The error codes and the `aspects` offer field are
# proposed with V0 and await founder approval. The fixtures use acme/ model ids, so no scenario reads
# as a statement about a real upstream model.
#
# A video is always a background job (founder ruling 1, 2026-12-09). POST /v1/videos answers 202 at
# once with a job id. The caller long-polls GET /v1/videos/{id} and then fetches the file, which the
# STATION keeps for 24 hours and the broker streams through on request (founder ruling 7: the broker
# does not host media, media_delivery.feature). Nothing waits on a held request, so the Cloudflare
# cap that bounds every non-stream relay (nonStreamRelayWait 90 s, features/voice/relay_timeout.feature)
# never applies to a video.
#
# A model serves video only through a station whose operator DECLARED it when sharing (section S,
# founder amendment 2026-12-09). node_share.feature owns the declaration; this file only relies on
# "a declared video station". An admin can still switch media off for any model (F1, media_flags.feature).
#
# Ground truth (checked on origin/main e6904543c):
#   cmd/rogerai-broker/audio.go      audioRelayCore: auth, rate limits, prompt screen, pickFor modality
#                                    isolation, resolvePricing, holdUnderCap, ReleaseHoldFor, settle.
#   cmd/rogerai-broker/search.go     the newest modality relay on that spine (routing_access precedent).
#   cmd/rogerai-broker/tunnel.go     agentPoll / agentResult / agentStream: the node dials out, so no
#                                    node address is ever known to a caller.
#   cmd/rogerai-broker/holdsweep.go  releaseStaleHoldsSweepOnce, defaultHoldTTL 10 min (see M6).
#   cmd/rogerai-broker/grant.go      grant caps answer 429 today (Z3 step 7 keeps that status).
#   internal/store/postgres.go       holds table (request_id PK), Finalize, SettleEdge, ReleaseHoldFor.
#   features/search/routing_access.feature  the auth matrix and modality isolation this file mirrors.
#
# DECISIONS PINNED BY THIS SPEC (docs/media-api.md v3.3):
#   S1  video is served only by a station that declared `--media video` at share time.
#   J1  submit is 202 at once with {id, status:"queued", seconds, aspect, resolution, audio, hold}.
#       No sync wait. Once measured, the status adds duration_ms, width and height (V5).
#   J2  ids are 128-bit random with the "vid_" prefix; a malformed id is 404 without a lookup.
#   J3  queued -> running -> ready -> expired, or failed, or cancelled. Forward only.
#   Z4  reason codes: queue_timeout, run_timeout, station_error, station_unavailable, unusable_file,
#       station_gone, media_disabled. station_unavailable = the station refused the job before
#       running it (daily upstream budget or disk cap reached, nothing called). station_gone = the station deregistered (or was banned) while running, or was
#       unreachable on every verify try; run_timeout = the run deadline passed with no report.
#   J4  GET status takes ?wait=S, 1..25 s, a long-poll. Rate limits apply.
#   J5  only the creating account (or the creating grant key while the grant is live) reads a job.
#       Anyone else, a revoked grant included, gets a byte-identical 404 (Z4).
#   J5a media is never anonymous: a signed-out submit is 401, free stations included.
#   J6  video queue deadline 5 min, run deadline 15 min from dispatch. Missed: failed, full refund.
#   J7  cancel only while queued, full refund. After dispatch 409. Cancel of a cancelled job is 200.
#   J8  at most 3 video jobs queued or running per account. The 4th is 429 with no hold.
#   J9  Idempotency-Key on submit: same key and body within 24 h returns the same job (200), one hold.
#       Same key, different body: 422 (Z3 step 3).
#   J10 job state lives in Postgres, in the same transaction as the hold and the settle.
#   V1  kept fields: model, prompt (1..4000 code points after trim), seconds, aspect, resolution,
#       audio, max_price. aspect is "16:9", "9:16" or "1:1" (default "16:9"); resolution is "480p",
#       "720p" or "1080p" (default: no preference); audio is a boolean (default: no preference).
#       A bad value is 400 invalid_aspect, invalid_resolution or invalid_audio (Z3 step 1).
#   V2  station match at Z3 step 8, narrowed in this order, the first empty step answering:
#       no station for the model (503, the unknown-model answer), resolution (503
#       no_station_resolution), audio (503 no_station_audio), aspect (503 no_station_aspect),
#       seconds above every station's max_seconds (400 seconds_too_long). Founder ruling
#       2026-12-12: stations are filtered on max_seconds, so a request is 400 only when no station
#       would take that many seconds.
#   V3  resolution or audio omitted: the cheapest matching tier (by the hold for this job), ties
#       to the lower resolution, then to silent.
#   Z3  canonical submit check order, 1 to 13. Seconds outside 1..60 is a field rule (step 1, 400).
#   Z5  concurrent status long-polls per account: 8. Full model ids everywhere.
#   D2  the station keeps the file 24 h after ready; then the job is expired and content is 410.
#   Z4  content: failed or cancelled 404, expired 410, queued or running 409.
#   X1  the prompt is screened before any hold (media_moderation.feature).
#   F2  the video switch (kill switch): off means new submits 503 "video generation is paused";
#       queued jobs fail with media_disabled and a full refund; running jobs finish (media_flags.feature).
#   F1  media switched off for the model: 503 "media is paused for this model" at step 5, same effects
#       scoped to that model. When both are off, the video switch's reason answers.
#
# Audit findings resolved here (docs/media-audit-2026-12-09.md and the v2 re-audit): sync wait (jobs
# only), Postgres job state with the hold (J10), idempotency (J9, 422), no-station status 503 like
# images, auth matrix, private band, node drop mid-run, prompt deleted when the job leaves the active
# states, revoked grant 404, body over 64 KiB 413, cancel of a cancelled job 200, media_disabled,
# station_gone vs run_timeout, untestable scenarios replaced, media declared by the operator (S).
#
# OPEN (for the founders): the CSAM-category prompt is kept only through preserveCSAM, as chat does.

@media @video @jobs
Feature: A video is a background job its owner submits, polls and fetches

  Background:
    Given a consumer "alice" signed in with a funded wallet of 10.00 credits
    And the video switch is on
    And a declared video station "@house" on air for "acme/video-1" at 720p, no audio, aspects "16:9", max_seconds 10, 140000 credits per 1,000,000 seconds, min_per_clip 0.50

  Rule: submit answers at once with a queued job (J1, V1)

    Scenario: A well-formed submit is accepted and queued
      When alice posts to "/v1/videos" with model "acme/video-1", prompt "waves at sunset" and seconds 5
      Then the response status is 202
      And the body has id, status "queued", seconds 5, aspect "16:9", resolution "720p", audio false and hold 0.70
      And the response arrives before any station is called
      And the body has no station address, node id or upstream key

    Scenario: The submit never holds the connection open for the generation
      Given the station takes 9 minutes to render
      When alice submits a video job
      Then the submit response arrives before the station is called
      And no request to the broker stays open longer than 25 seconds while the job runs

    Scenario: Seconds omitted defaults to 5
      When alice submits a video job with no seconds
      Then the job has seconds 5

    Scenario: The default is capped at the offer's max_seconds
      Given the only declared video station for "acme/short-video" has max_seconds 3
      When alice submits a "acme/short-video" job with no seconds
      Then the job has seconds 3

    Scenario Outline: Seconds that fail the field rule are 400 before any hold (Z3 step 1)
      When alice submits a video job with seconds <seconds>
      Then the response status is 400
      And no job is created and no hold is placed

      Examples:
        | seconds |
        | 0       |
        | -1      |
        | 61      |
        | 2.5     |
        | "5"     |
        | null    |
        | 1e9     |

    Scenario Outline: Seconds above every matching station's max_seconds are 400 at station resolution (Z3 step 8, V2)
      When alice submits a video job with seconds <seconds>
      Then the response status is <status>

      Examples:
        | seconds | status |
        | 10      | 202    |
        | 11      | 400    |
        | 60      | 400    |

    Scenario: The 400 for too many seconds names the longest clip on offer
      When alice submits a video job with seconds 11
      Then the response status is 400 with code "seconds_too_long"
      And the body says "no video station for acme/video-1 makes clips longer than 10 seconds"
      And no hold is placed

    Scenario: Stations are filtered on max_seconds, so a long request goes to the station that takes it
      Given a second declared station "@long" for "acme/video-1" at 720p, no audio, max_seconds 20, at the same price
      When alice submits a video job with seconds 15
      Then the response status is 202
      And the job runs on "@long", never on "@house"

    Scenario: The default of 5 seconds is capped by the longest matching station
      Given the only declared video stations for "acme/short-video" have max_seconds 2 and 3
      When alice submits a "acme/short-video" job with no seconds
      Then the job has seconds 3 and runs on the station with max_seconds 3

    Scenario Outline: Seconds at the edges are accepted
      When alice submits a video job with seconds <seconds>
      Then the response status is 202

      Examples:
        | seconds |
        | 1       |
        | 10      |

    Scenario Outline: The prompt rule
      When alice submits a video job whose prompt is <prompt>
      Then the response status is <status>

      Examples:
        | prompt                                   | status |
        | ""                                       | 400    |
        | "    "                                   | 400    |
        | one code point                           | 202    |
        | 4000 code points                         | 202    |
        | 4001 code points                         | 400    |
        | 4000 code points plus surrounding spaces | 202    |
        | 4000 emoji (4000 code points)            | 202    |
        | a JSON number instead of a string        | 400    |

    Scenario: Unknown fields are dropped, never forwarded to the station
      When alice submits a video job with extra fields "style":"anime", "callback_url":"http://10.0.0.1/" and "user":"bob"
      Then the job is accepted at 720p
      And the station receives exactly model, prompt, seconds, aspect and the offer's resolution and audio
      And no extra field appears in the job record

    Scenario Outline: A body the broker cannot parse is 400 before any hold
      When alice posts <body> to "/v1/videos"
      Then the response status is 400
      And no hold is placed

      Examples:
        | body                       |
        | a JSON array               |
        | not JSON                   |
        | an object with no model    |
        | an object with no prompt   |

    Scenario Outline: The 64 KiB body limit is 413 (Z3 step 1, Z4)
      When alice posts a JSON body of <size> to "/v1/videos"
      Then the response status is <status>

      Examples:
        | size                | status |
        | 64 KiB exactly      | 202    |
        | 64 KiB plus 1 byte  | 413    |
        | 1 MiB               | 413    |

    Scenario: A model with no declared video station on air is 503, the same status images use
      When alice submits a video job for model "acme/nobody-serves-this"
      Then the response status is 503
      And no hold is placed

    Scenario: The 503 for an unknown model reads the same as for an offline one
      Given "acme/video-1" has gone off air
      When alice submits a job for it and a job for "acme/never-existed"
      Then both responses have the same status and the same body

    Scenario: A station that shares the model without declaring video never gets a video job (S1)
      Given the only station for "acme/dual" shares it as text only, with no --media flag
      When alice submits a video job for model "acme/dual"
      Then the response status is 503
      And that station receives nothing

    Scenario: A station that declared image but not video never gets a video job (S1)
      Given the only station for "acme/pic" declared "--media image"
      When alice submits a video job for model "acme/pic"
      Then the response status is 503

    Scenario Outline: A video job never reaches a station of another modality
      Given the only station for model "acme/dual" serves modality <modality>
      When alice submits a video job for model "acme/dual"
      Then the response status is 503

      Examples:
        | modality |
        | chat     |
        | tts      |
        | stt      |
        | search   |
        | image    |

    Scenario Outline: A declared video station is never picked for another route
      When a caller posts to <route> with model "acme/video-1"
      Then the video station is never called

      Examples:
        | route                    |
        | /v1/chat/completions     |
        | /v1/audio/speech         |
        | /v1/audio/transcriptions |
        | /v1/search               |
        | /v1/images/generations   |

    Scenario: A 720p station and a 1080p station of one model are separate offers
      Given a second declared station for "acme/video-1" at 1080p
      When alice submits a job with resolution "1080p"
      Then the job resolution is "1080p" and the hold uses that station's price

    Scenario: A short model id is not the full id (Z5)
      When alice submits a video job for model "video-1"
      Then the response status is 503
      And the body says no station serves that model

    Scenario: A caller who owns the only matching station is refused (Z3 step 8, no self-dealing)
      Given alice owns the only declared video station for "alice/own-video"
      When alice submits a job for "alice/own-video"
      Then the response status is 403
      And no hold is placed

  Rule: the submit check order for video (Z3)

    Scenario Outline: Earlier steps win over later ones
      Given <earlier condition>
      And <later condition>
      When alice submits a video job
      Then the response status is <status>
      And no hold is placed

      Examples:
        | earlier condition                         | later condition                         | status |
        | the body is 65 KiB                        | alice is signed out                     | 413    |
        | seconds is 0                              | alice is signed out                     | 400    |
        | aspect is "4:3"                           | alice is signed out                     | 400    |
        | resolution is "4k"                        | alice is signed out                     | 400    |
        | alice is signed out                       | the video switch is off                 | 401    |
        | alice exceeds her per-caller rate limit   | the video switch is off                 | 429    |
        | the video switch is off                   | alice is not on the consumer allowlist  | 503    |
        | media is switched off for the model       | alice is not on the consumer allowlist  | 503    |
        | alice is not on the consumer allowlist    | her grant scope excludes the model      | 403    |
        | no declared station serves the model      | the prompt is flagged                   | 503    |
        | no station makes the asked aspect         | the prompt is flagged                   | 503    |
        | no station takes the asked seconds        | the prompt is flagged                   | 400    |
        | every video station for the model backs off (station_unavailable) | the prompt is flagged | 503 |
        | the prompt is flagged                     | alice has 3 active video jobs           | 451    |
        | alice has 3 active video jobs             | her daily media cap is reached          | 429    |
        | her daily media cap is reached            | her balance is 0                        | 429    |

    Scenario: The kill switch message names video
      Given the video switch is off
      When alice submits a video job
      Then the response status is 503 with "video generation is paused"

    Scenario: A model switched off for video says so
      Given media is switched off for model "alibaba/wan-3.0" for video
      When alice submits a video job for "alibaba/wan-3.0"
      Then the response status is 503 with "media is paused for this model"
      And no hold is placed

    Scenario Outline: A known Idempotency-Key returns the existing job before any later check (Z3 step 3)
      Given alice submitted a body with Idempotency-Key "k1" and got job "J"
      And <later condition>
      When she submits the same body with "k1" again
      Then the response status is 200 with job "J"
      And no second hold is placed

      Examples:
        | later condition                         |
        | the video switch is now off             |
        | alice now has 3 active video jobs       |
        | her daily media cap is now reached      |
        | her balance is now 0                    |
        | the station has gone off air            |
        | the prompt screen is now unavailable    |

    Scenario: The Idempotency-Key lookup still comes after auth
      Given alice submitted with Idempotency-Key "k1"
      When a signed-out caller sends the same body with "k1"
      Then the response status is 401
      And nothing about alice's job is revealed

  Rule: aspect, resolution and audio on the request (V1 to V5, founder rulings 2026-12-12)

    Scenario Outline: A bad aspect, resolution or audio is 400 before any hold (Z3 step 1)
      When alice submits a video job with <field> <value>
      Then the response status is 400 with code "<code>"
      And the body says "<message>"
      And no job is created and no hold is placed

      Examples:
        | field      | value   | code               | message                                 |
        | aspect     | "4:3"   | invalid_aspect     | aspect must be 16:9, 9:16 or 1:1        |
        | aspect     | "16x9"  | invalid_aspect     | aspect must be 16:9, 9:16 or 1:1        |
        | aspect     | "16:9 " | invalid_aspect     | aspect must be 16:9, 9:16 or 1:1        |
        | aspect     | 1.78    | invalid_aspect     | aspect must be 16:9, 9:16 or 1:1        |
        | aspect     | null    | invalid_aspect     | aspect must be 16:9, 9:16 or 1:1        |
        | resolution | "720P"  | invalid_resolution | resolution must be 480p, 720p or 1080p  |
        | resolution | "4k"    | invalid_resolution | resolution must be 480p, 720p or 1080p  |
        | resolution | 720     | invalid_resolution | resolution must be 480p, 720p or 1080p  |
        | audio      | "true"  | invalid_audio      | audio must be true or false             |
        | audio      | 1       | invalid_audio      | audio must be true or false             |
        | audio      | null    | invalid_audio      | audio must be true or false             |

    Scenario: The aspect defaults to 16:9
      When alice submits a video job with no aspect
      Then the job has aspect "16:9"
      And the station is asked for 16:9

    Scenario Outline: Only a station that makes the asked aspect is picked
      Given a second declared station "@tall" for "acme/video-1" at 720p, no audio, aspects "9:16,1:1"
      When alice submits a video job with aspect "<aspect>"
      Then the job runs on <station>

      Examples:
        | aspect | station  |
        | 16:9   | "@house" |
        | 9:16   | "@tall"  |
        | 1:1    | "@tall"  |

    Scenario: No station makes the asked aspect
      When alice submits a video job with aspect "9:16"
      Then the response status is 503 with code "no_station_aspect"
      And the body says "no video station for acme/video-1 makes 9:16 clips right now"
      And no hold is placed

    Scenario: The aspect never changes the price
      Given "@house" makes aspects "16:9,9:16,1:1"
      When alice submits 5 second jobs with aspect "16:9", "9:16" and "1:1"
      Then every hold is 0.70

    Scenario: No station makes the asked resolution
      When alice submits a video job with resolution "1080p"
      Then the response status is 503 with code "no_station_resolution"
      And the body says "no video station for acme/video-1 makes 1080p clips right now"
      And no hold is placed

    Scenario Outline: The asked sound decides the station, never the other way
      Given a second declared station "@loud" for "acme/video-1" at 720p with audio, aspects "16:9"
      When alice submits a video job with audio <audio>
      Then the job runs on <station> and the job has audio <audio>

      Examples:
        | audio | station  |
        | false | "@house" |
        | true  | "@loud"  |

    Scenario: No station makes clips with sound
      When alice submits a video job with audio true
      Then the response status is 503 with code "no_station_audio"
      And the body says "no video station for acme/video-1 makes clips with sound right now"
      And no hold is placed

    Scenario: A silent-only request never reaches a station that only makes sound
      Given the only declared station for "acme/loud-only" makes clips with audio
      When alice submits a "acme/loud-only" job with audio false
      Then the response status is 503 with code "no_station_audio"
      And the body says "no video station for acme/loud-only makes silent clips right now"
      And the station receives nothing

    Scenario: The narrowing order decides which refusal answers (V2)
      Given the only declared station for "acme/one" makes 720p, silent, 16:9, max_seconds 5
      When alice submits a "acme/one" job with resolution "1080p", audio true, aspect "1:1" and seconds 10
      Then the code is "no_station_resolution"
      When she asks 720p, audio true, aspect "1:1" and seconds 10
      Then the code is "no_station_audio"
      When she asks 720p, audio false, aspect "1:1" and seconds 10
      Then the code is "no_station_aspect"
      When she asks 720p, audio false, aspect "16:9" and seconds 10
      Then the response status is 400 with code "seconds_too_long"

    Scenario Outline: With resolution or audio omitted the cheapest matching tier wins (V3)
      Given declared stations for "acme/tiers" at <tiers>
      When alice submits a 5 second "acme/tiers" job with <asked>
      Then the job is <got>

      Examples:
        | tiers                                                                       | asked                  | got                       |
        | 480p silent at 0.10 per second, 720p silent at 0.20 per second                | no resolution or audio | 480p, silent, hold 0.50   |
        | 480p with audio at 0.30 per second, 720p silent at 0.20 per second            | no resolution or audio | 720p, silent, hold 1.00   |
        | 480p silent at 0.10 per second, 480p with audio at 0.08 per second            | resolution "480p"      | 480p, with audio, hold 0.40 |
        | 480p silent at 0.10 per second, 480p with audio at 0.08 per second            | audio false            | 480p, silent, hold 0.50   |
        | 480p with audio at 0.10 per second, 720p silent at 0.10 per second            | no resolution or audio | 480p, with audio, hold 0.50 |
        | 720p with audio at 0.10 per second, 720p silent at 0.10 per second            | no resolution or audio | 720p, silent, hold 0.50   |
      # Ties go to the lower resolution, then to silent. Minimums are 0 in these rows.

    Scenario: The tier is judged by what this caller pays
      Given declared stations for "acme/tiers" at 480p silent at 0.10 per second and 720p silent at 0.20 per second
      And alice added a grant priced at 0.05 per second that covers only the 720p station
      When alice submits a 5 second "acme/tiers" job with no resolution
      Then the job is 720p with a hold of 0.25

    Scenario: A shape refusal for a private station reads like no station at all
      Given the only station that makes 9:16 for "acme/video-1" is on a private band
      When alice submits a 9:16 job without the band's code
      Then the response status is 503 with code "no_station_aspect"
      And nothing in the body reveals the private station

    Scenario: The status shows the shape the job got, and the measured clip once known (V5)
      Given alice's 5 second job with aspect "16:9" became ready and was fetched in full
      When she reads its status
      Then it has seconds 5, aspect "16:9", resolution "720p" and audio false
      And it has duration_ms, width and height from the broker's measurement
      And the file's content path is "/v1/videos/{id}/content"

    Scenario: The Idempotency-Key fingerprint covers the shape fields
      Given alice submitted with Idempotency-Key "k1" and aspect "16:9"
      When she submits the same prompt with "k1" and aspect "9:16"
      Then the response status is 422

  Rule: ids (J2)

    Scenario: A job id is vid_ followed by 128 random bits
      When alice submits a video job
      Then the id matches "vid_" followed by 32 lowercase hex characters

    Scenario: Two jobs submitted at the same instant get different ids
      When alice submits two video jobs at the same instant
      Then the two ids differ

    Scenario: An id carries nothing about the caller, model or time
      When alice submits 1000 video jobs over an hour
      Then no id contains alice's account id, the model name or a timestamp

    Scenario Outline: Malformed ids are 404 without a store lookup
      When alice gets "/v1/videos/<id>"
      Then the response status is 404
      And the job store is not queried

      Examples:
        | id                                       |
        | vid_                                     |
        | vid_123                                  |
        | VID_0123456789abcdef0123456789abcdef     |
        | img_0123456789abcdef0123456789abcdef     |
        | vid_0123456789ABCDEF0123456789ABCDEF     |
        | vid_0123456789abcdef0123456789abcdeg     |
        | vid_0123456789abcdef0123456789abcdef0    |
        | ../vid_0123456789abcdef0123456789abcdef  |

  Rule: statuses move only forward (J3, Z1, Z4)

    Scenario Outline: Allowed transitions
      Given a job in status <from>
      When <event>
      Then the job status is <to>

      Examples:
        | from    | event                                                                 | to        |
        | queued  | a station picks the job up                                            | running   |
        | queued  | alice cancels                                                         | cancelled |
        | queued  | 5 minutes pass with no station                                        | failed    |
        | queued  | the video switch is turned off                                        | failed    |
        | running | the station reports a file                                            | ready     |
        | running | the station reports an error                                          | failed    |
        | running | 15 minutes pass since dispatch                                        | failed    |
        | running | the station's node is banned                                          | failed    |
        | ready   | 24 hours pass since ready                                             | expired   |
        | ready   | the third verify try at 6 h finds the never-delivered file unreachable | failed    |
        | ready   | the first full fetch finds the file unusable                          | failed    |

    Scenario Outline: Forbidden transitions never happen
      Given a job in status <from>
      When <event>
      Then the job status is still <from>
      And no money moves

      Examples:
        | from      | event                                               |
        | running   | alice cancels                                       |
        | running   | the video switch is turned off                      |
        | ready     | alice cancels                                       |
        | ready     | the station reports an error                        |
        | ready     | a fetch breaks off halfway                          |
        | ready     | the station is offline when alice fetches           |
        | ready     | the first verify try at 1 h finds the station offline |
        | failed    | the station reports a file                          |
        | cancelled | a station picks the job up                          |
        | cancelled | the station reports a file                          |
        | expired   | the station reports a file                          |
        | failed    | 15 more minutes pass                                |

    Scenario: A job is dispatched to exactly one station
      Given two declared video stations for the model are on air
      When alice submits a video job
      Then exactly one station receives it, once

    Scenario Outline: A failed job carries a reason code, never station text (Z4)
      Given a job in status <from>
      When <cause>
      Then the job status is "failed" with reason <reason>
      And the status body contains no text the station sent

      Examples:
        | from    | cause                                                              | reason         |
        | queued  | no station picks it up within 5 minutes                            | queue_timeout  |
        | queued  | the video switch is turned off                                     | media_disabled |
        | running | the station does not report within 15 minutes                      | run_timeout    |
        | running | the station reports "upstream said: key sk-abc..."                 | station_error  |
        | running | the station answers 503 station_unavailable before running it      | station_unavailable |
        | running | the station's node is banned                                       | station_gone   |
        | running | the station's node deregisters                                     | station_gone   |
        | ready   | the first full fetch finds the file is not a usable MP4            | unusable_file  |
        | ready   | the 1 h, 3 h and 6 h verify tries all find the station unreachable | station_gone   |
        | ready   | a verify try finds the file unusable                               | unusable_file  |

  Rule: the caller long-polls, never spins (J4, Z5)

    Scenario: wait returns as soon as the status changes
      Given a running job
      When alice gets the status with wait 25
      And the job becomes ready 3 seconds later
      Then the response arrives within 4 seconds with status "ready"

    Scenario: wait returns at the deadline with the unchanged status
      Given a running job that stays running
      When alice gets the status with wait 25
      Then the response arrives after 25 seconds with status "running"

    Scenario Outline: The wait bound
      When alice gets the status with wait <wait>
      Then the response status is <status>

      Examples:
        | wait | status |
        | 0    | 400    |
        | 1    | 200    |
        | 25   | 200    |
        | 26   | 400    |
        | -1   | 400    |
        | abc  | 400    |

    Scenario: No wait means an immediate answer
      When alice gets the status with no wait
      Then the response arrives at once

    Scenario Outline: At most 8 concurrent long-polls per account (Z5)
      Given alice has <open> status long-polls open
      When she opens one more
      Then the response status is <status>

      Examples:
        | open | status |
        | 7    | 200    |
        | 8    | 429    |

    Scenario: The long-poll limit counts across broker instances
      Given alice has 4 long-polls open on instance A and 4 on instance B
      When she opens a ninth on either instance
      Then the response status is 429

    Scenario: Status reads never move money
      Given a running job
      When alice polls the status 500 times
      Then her balance and holds are unchanged

    Scenario: A polling flood is rate limited per caller
      When alice polls one job faster than her account's rate limit allows
      Then the excess polls get 429 with Retry-After
      And bob's polls of his own job are not slowed

  Rule: only the owner can see a job (J5, Z4)

    Scenario: The owner reads status and fetches content
      Given alice's job is ready
      Then alice can read its status and fetch its content

    Scenario Outline: Anyone else gets 404, the same as for an id that never existed
      Given alice's job is ready
      When <caller> requests <path> for alice's job
      Then the response is byte-identical to the response for an unknown id

      Examples:
        | caller                                         | path    |
        | bob, signed in                                 | status  |
        | bob, signed in                                 | content |
        | bob, signed in                                 | cancel  |
        | a free grant key of bob's                      | status  |
        | a grant key of alice's that did not create it  | status  |
        | the station operator who rendered it           | status  |
        | a revoked grant key that created it            | status  |
        | a revoked grant key that created it            | content |

    Scenario: A signed-out caller reading a job is 401, like any signed-out request
      When a signed-out caller requests the status of alice's job
      Then the response status is 401
      And the body is the same as for an unknown id read signed-out

    Scenario: A grant key reads the jobs it created while the grant is live
      Given alice's grant key "g1" created a job
      Then "g1" can read that job's status and content
      And alice, signed in, can read it too

    Scenario: A revoked grant loses access to the jobs it created
      Given alice's grant key "g1" created a ready job
      When alice revokes "g1"
      Then "g1" gets 404 for that job
      And alice, signed in, can still read it

    Scenario: Guessing ids in bulk is rate limited and finds nothing
      When bob requests 10000 random well-formed video ids
      Then every answer is 404 or 429
      And none of them reveals that any id exists

  Rule: the auth matrix for submit (J5a)

    Scenario: A signed request submits
      When alice submits a signed video job
      Then the response status is 202

    Scenario: A signed-out caller is refused a paid video station
      When a signed-out caller submits a video job for the paid station
      Then the response status is 401
      And no hold is placed

    Scenario: A signed-out caller is refused even a free video station
      Given a free declared video station is on air
      When a signed-out caller submits a video job for it
      Then the response status is 401

    Scenario: A priced grant key sent as a bearer key is refused
      When a priced grant key is sent as an OpenAI-style bearer key to "/v1/videos"
      Then the response status is 401

    Scenario Outline: A bad credential is refused before anything else but the body checks
      When a video job is submitted with <credential>
      Then the response status is 401
      And the prompt is not screened and no hold is placed

      Examples:
        | credential                         |
        | a revoked grant key                |
        | an unknown grant key               |
        | a signature over a different body  |
        | a signature by an unbound key      |
        | an expired web session cookie      |

    Scenario: A grant reaches only its owner's video stations
      Given alice's grant key "g1" is limited to her own stations
      And "@house" is not alice's
      When "g1" submits a video job for "acme/video-1"
      Then the response status is 503

    Scenario: A grant's model list confines video jobs
      Given grant "g1" allows only "acme/video-1-lite"
      When "g1" submits a job for "acme/video-1"
      Then the response status is 403

    Scenario: A grant over its daily credit cap is 429
      Given grant "g1" has a daily_credit_cap of 1.00 and has spent 0.40 today
      When "g1" submits a 5 second job with a hold of 0.70
      Then the response status is 429
      And no hold is placed

  Rule: private bands

    Scenario: A private video station is reached only through its frequency code
      Given a declared private video station on band "band_x" with a frequency code
      When alice submits a video job with that frequency code
      Then the job runs on that station

    Scenario: A private video station is never picked without its code
      Given the only declared station for "acme/private-video" is on a private band
      When alice submits a job for "acme/private-video" without the code
      Then the response status is 503

    Scenario: A wrong frequency code reads like no station
      When alice submits a job for "acme/private-video" with the code "0000-0000"
      Then the response is byte-identical to a submit for a model with no station

  Rule: both deadlines refund in full (J6)

    Scenario: No station picks the job up within 5 minutes
      Given every declared video station is busy
      When 5 minutes pass after alice submits
      Then the job is failed with reason queue_timeout
      And alice's hold of 0.70 is released and her balance is 10.00

    Scenario: A job picked up at 4 minutes 59 seconds is not failed by the queue deadline
      When a station picks the job up 4 minutes 59 seconds after submit
      Then the job is running

    Scenario: The station does not report within 15 minutes of dispatch
      Given the job was dispatched
      When 15 minutes pass with no report
      Then the job is failed with reason run_timeout and refunded in full

    Scenario: A report at 14 minutes 59 seconds is accepted
      When the station reports a file 14 minutes 59 seconds after dispatch
      Then the job is ready

    Scenario: A report after the run deadline is refused and changes nothing
      Given the job failed with run_timeout
      When the station reports a file
      Then the report is refused
      And the job stays failed and no money moves

    Scenario: The run deadline counts from dispatch, not submit
      Given the job waited 4 minutes in the queue
      When the station reports at 14 minutes after dispatch, 18 after submit
      Then the job is ready

  Rule: a station that drops mid-run (Z4)

    Scenario: The station's connection drops and comes back before the deadline
      Given a running job
      When the station's node disconnects for 30 seconds and reconnects
      And it reports a file within the run deadline
      Then the job is ready

    Scenario: The station's node is banned while the job runs
      Given a running job
      When the station's node is banned
      Then the job is failed with reason station_gone and refunded in full

    Scenario: The station deregisters while the job runs
      Given a running job
      When the station's node deregisters
      Then the job is failed with reason station_gone and refunded in full

    Scenario: The station silently never comes back
      Given a running job
      When the station's node stops polling and never deregisters
      Then the job is failed with reason run_timeout at the run deadline

    Scenario: A station that withdraws its video declaration while running finishes the job
      Given a running job on "@house"
      When "@house" restarts its share with "--media none"
      Then the running job may still report its file before the run deadline
      And no new video job is routed to "@house"

    Scenario: A job is never moved to a second station after dispatch
      Given a running job whose station dropped
      Then no other station receives that job

  Rule: cancel only while queued (J7, Z4)

    Scenario: Cancel while queued refunds in full
      Given alice's job is queued with a hold of 0.70
      When alice deletes "/v1/videos/{id}"
      Then the response status is 200 with status "cancelled"
      And her balance is 10.00 and no station ever receives the job

    Scenario Outline: Cancel after dispatch, or of a job that ended another way, is 409
      Given alice's job is <status>
      When alice cancels it
      Then the response status is 409
      And the job status is unchanged

      Examples:
        | status  |
        | running |
        | ready   |
        | failed  |
        | expired |

    Scenario: Cancelling a cancelled job is 200 and changes nothing
      Given alice cancelled a queued job
      When she cancels it again
      Then the response status is 200 with status "cancelled"
      And the hold is not released a second time

    Scenario: Cancel racing dispatch resolves to exactly one outcome
      When alice cancels at the same instant a station picks the job up
      Then exactly one outcome holds: the job is cancelled and no station runs it, or the job is running and the cancel gets 409
      And never both

  Rule: content is the station's, for 24 hours (D2, Z4)

    Scenario: A ready job is fetchable until 24 hours after ready
      Given alice's job became ready at 10:00 and settled
      Then she can fetch its content at 09:59 the next day

    Scenario: After 24 hours the job is expired and content is 410
      Given alice's job became ready at 10:00 and settled
      When she fetches its content at 10:00 the next day
      Then the response status is 410
      And the job status is "expired"

    Scenario: The status says when the content expires
      Given alice's job is ready
      When she reads its status
      Then the body has expires_at 24 hours after ready

    Scenario Outline: Jobs without content
      Given alice's job is <status>
      When she fetches its content
      Then the response status is <code>

      Examples:
        | status    | code |
        | queued    | 409  |
        | running   | 409  |
        | failed    | 404  |
        | cancelled | 404  |
        | expired   | 410  |

    Scenario: The broker never holds the file
      Given alice's job is ready
      Then no media bytes for it exist on any broker disk, store or bus

  Rule: at most 3 active video jobs per account (J8)

    Scenario: The third active job is accepted
      Given alice has 2 video jobs running
      When she submits a third
      Then the response status is 202

    Scenario: The fourth active job is refused with no hold
      Given alice has 3 video jobs queued or running
      When she submits a fourth
      Then the response status is 429
      And no hold is placed

    Scenario Outline: An ended job frees a slot
      Given alice has 3 active video jobs
      When one of them becomes <status>
      Then a new submit is accepted

      Examples:
        | status    |
        | ready     |
        | failed    |
        | cancelled |

    Scenario: A ready job no longer counts as active
      Given alice has 3 ready video jobs not yet fetched
      When she submits another
      Then the response status is 202

    Scenario: Four submits at the same instant admit exactly three
      When alice submits 4 video jobs at the same instant
      Then exactly 3 are 202 and 1 is 429

    Scenario: The limit holds across broker instances
      When alice submits 2 jobs through one instance and 2 through another
      Then exactly 3 are accepted

    Scenario: A grant key's jobs count against its owner
      Given alice has 2 active jobs and her grant key "g1" has 1
      When "g1" submits another
      Then the response status is 429

    Scenario: Image jobs do not use video slots
      Given alice has 4 image jobs running
      When she submits a video job
      Then the response status is 202

    Scenario: Bob's jobs never count against alice
      Given bob has 3 active video jobs
      When alice submits one
      Then the response status is 202

  Rule: a retried submit never makes a second job (J9)

    Scenario: The same Idempotency-Key and body returns the same job
      Given alice submitted with Idempotency-Key "k1"
      When she submits the same body with "k1" again
      Then the response status is 200 with the same job id and the same status
      And exactly one hold exists

    Scenario: The same key with a different body is 422
      Given alice submitted with Idempotency-Key "k1"
      When she submits a different prompt with "k1"
      Then the response status is 422
      And no second hold is placed

    Scenario: A key is per account
      Given alice used Idempotency-Key "k1"
      When bob submits with "k1"
      Then bob gets his own new job

    Scenario Outline: The 24 hour window
      Given alice used "k1" <age> ago
      When she submits the same body with "k1"
      Then <outcome>

      Examples:
        | age                       | outcome                      |
        | 23 hours 59 minutes       | she gets the same job        |
        | 24 hours and 1 second     | a new job is created         |

    Scenario: Two submits with the same key at the same instant make one job
      When alice sends the same body with "k1" twice at once
      Then both responses carry the same job id
      And exactly one hold exists

    Scenario: No key means every submit is a new job
      When alice submits the same body twice without a key
      Then two jobs and two holds exist

    Scenario: A key on an image submit and a video submit never collide
      Given alice used "k1" on an image submit
      When she submits a video job with "k1"
      Then she gets a new video job

  Rule: one durable record with the money (J10)

    Scenario: Any broker instance answers for any job
      Given alice's job was submitted through instance A
      When she reads it through instance B
      Then she gets the same status

    Scenario: A station report landing on another instance completes the job
      Given the job was dispatched by instance A
      When the station's report arrives at instance B
      Then the job is ready

    Scenario: A broker restart loses no job and no hold
      Given alice has a running job with a hold of 0.70
      When every broker instance restarts
      Then the job is still running and the hold is still 0.70

    Scenario: Deadlines still fire after a restart
      Given a running job whose run deadline passes while the brokers are down
      When they come back
      Then the job is failed with run_timeout and refunded once

    Scenario: The deadline sweep acts once, not once per instance
      Given three broker instances
      When a queued job passes its queue deadline
      Then the hold is released exactly once

    Scenario: A job and its hold are written together or not at all
      When the database fails between writing the job and writing its hold
      Then neither exists and the submit answers 503

  Rule: the prompt is not kept after the job leaves the active states (Z5)

    Scenario Outline: The prompt is deleted when the job leaves queued or running
      Given alice's job with prompt "a red boat"
      When the job becomes <status>
      Then the job record no longer holds the prompt
      And the status body never contains it

      Examples:
        | status    |
        | ready     |
        | failed    |
        | cancelled |

    Scenario: The prompt never appears in a log line
      When alice submits a video job with prompt "a red boat"
      Then no broker log line contains "a red boat"

    Scenario: An Idempotency-Key match after the prompt is deleted compares a digest
      Given alice's job with Idempotency-Key "k1" is ready and its prompt was deleted
      When she resubmits the same body with "k1"
      Then she gets the same job, matched on a digest of the body, not on the stored prompt
