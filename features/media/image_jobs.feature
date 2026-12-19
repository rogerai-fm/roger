# Media API: the image job. Submit, status, cancel, and who may see it.
#
# v3.4, approved by the founder 2026-12-09. Founder rulings 2026-12-09 (Miguel): media runs as
# background jobs, never a held request; whether a model serves media is the operator's
# deliberate declaration when sharing it (docs/media-api.md section S), not an admin flag.
# POST /v1/images/generations answers 202 at once with a job id. The caller long-polls the status
# (at most 25 s per poll, under the Cloudflare cap) and fetches each image from the broker when
# the job is ready (media_delivery.feature). The broker never forwards the caller's body: it
# reads the few fields it knows, checks them against the chosen offer and builds the job body.
# Auth, rate limits, grant confinement, private bands and modality isolation are the voice and
# search rules, unchanged.
#
# Ground truth (origin/main e6904543c):
#   cmd/rogerai-broker/audio.go audioRelayCore: parse -> 400 before any hold, "no station on air
#     for <model>" 503, grant gc.nodeAllow / gc.modelDenied, pickFor modality isolation, the
#     in-flight semaphore 503 + Retry-After.
#   cmd/rogerai-broker/unitrelay.go unitAuthenticate, unitRateLimit, unitFreqAllow.
#   cmd/rogerai-broker/search.go parseSearchRequest (field by field, never pass-through).
#   cmd/rogerai-broker/grant.go: grant caps answer 429 today.
#   cmd/rogerai-broker/tunnel.go nonStreamRelayWait (90 s) and features/voice/relay_timeout.feature
#     (every wait stays under the edge's roughly 100 s cap): the reason a held request is out.
#   cmd/rogerai-broker/holdsweep.go releaseStaleHoldsSweepOnce and internal/store/postgres.go
#     HoldForCapped / Finalize / SettleEdge: the hold the job owns (image_metering.feature M6).
#   features/search/routing_access.feature, features/search/request_validation.feature.
#
# RESPONSES (built by the broker)
#   202 on submit (200 with the same body on an idempotent replay, Z3 step 3):
#     {"id":"img_<32 hex>","object":"image.job","status":"queued","model":"qwen/qwen-image-3",
#      "n":2,"size":"1000x1000","hold":0.02,"created":1796786680,
#      "disclosure":"<plain-language line, Z7>"}
#   200 on status:
#     {"id":..., "status":"queued|running|ready|expired|failed|cancelled", "model", "n", "size",
#      "hold", "created",
#      "files":[{"index":0,"media_type":"image/png","bytes":1234567,"sha256":"<hex>",
#                "width":1024,"height":1024,"content":"/v1/images/<id>/content/0"}],   (ready only;
#                width and height appear once the broker has measured the file)
#      "cost": 0.01, "settled_files":[0]   (once any file has settled, image_metering.feature),
#      "failure": {"reason":"run_timeout"} (failed only)}
#
# DECISIONS PINNED BY THIS SPEC (docs/media-api.md v3.4):
#   S1, S7 only a station whose operator DECLARED image media when sharing (a "declared media
#       station") is ever routed an image job. A text-only share of the same model id is not.
#   F2  the image switch off: new submits 503 "image generation is paused", no hold; QUEUED jobs
#       fail with reason media_disabled and a full refund; RUNNING jobs finish and deliver.
#   F3  the consumer allowlist, when on, admits listed accounts only (403, no hold).
#   F1  the admin per-model switch: media switched off for this model answers 503 "media is paused
#       for this model" at step 5, no hold; its queued jobs fail with media_disabled (media_flags).
#   J1  submit returns 202 at once. No synchronous wait, ever.
#   J2  ids are "img_" + 32 lowercase hex: the hex of 16 bytes from the secure random source.
#       A malformed id is 404 with no lookup.
#   J3  status moves forward only: queued -> running -> ready -> expired, or failed, or
#       cancelled. failed carries a reason code, never station text.
#   J4  status takes ?wait=S, S an integer 1..25, a long-poll that returns at the first change
#       or after S seconds. Ordinary rate limits apply to status reads.
#   J5  a job is readable only by the account that created it, or by the grant key that created
#       it while that grant is live. Anyone else, a revoked grant included, gets a byte-identical
#       404 (Z4).
#   J5a media is never anonymous: a signed-out submit is 401, free stations included.
#   J6  image deadlines: queue 2 min (no station picked it up), run 5 min from dispatch. Missed:
#       failed, full refund.
#   J7  cancel while queued: 200 and a full refund. Cancel an already cancelled job: 200,
#       unchanged. Any other status: 409 (Z4).
#   J8  at most 4 image jobs queued or running per account. The 5th: 429, no hold.
#   J9  Idempotency-Key on submit: the same key and the same body within 24 h returns the same
#       job (200), never a second hold. The same key with a different body: 422 (Z3).
#   J10 job state lives in Postgres, written in the same transaction as the hold and the settle.
#       Any broker instance answers for any job.
#   I1  JSON body, at most 64 KiB (65536 bytes; over is 413). Kept: model, prompt, n, size,
#       max_price. All else dropped.
#   I2  prompt 1..4000 code points after trim. n 1..4, default 1. size one of the offer's sizes,
#       default the offer default.
#   I3  response_format omitted or "b64_json" is accepted and ignored. "url" is 400.
#   I4  /v1/images/edits and /v1/images/variations are 404 this phase.
#   P1  (offer_modality.feature) the image route reaches only "image" offers.
#   Z3  the canonical submit check order (13 steps, below). None of steps 1 to 12 places a hold.
#   Z4  reason codes: queue_timeout, run_timeout, station_error, station_unavailable (the station
#       refused the job before running it: its daily upstream budget or disk cap was reached,
#       nothing called), unusable_file (every delivered or verified file was unusable),
#       station_gone (the station deregistered while running, or was unreachable on every verify
#       try), media_disabled.
#   Z5  model ids are the full upstream id ("qwen/qwen-image-3"). At most 8 concurrent status
#       long-polls per account. Prompts are deleted from the job record once the job leaves
#       queued and running (the same rule video_jobs.feature pins), and never logged.
#   Z7  the 202 carries a plain-language disclosure: the prompt and the result go to the
#       station's operator (and, for a curated station, to its named upstream provider), and the
#       station keeps the result for 24 hours.
#   no self-dealing (Z3 step 8): a caller's own station is never picked for the caller's job; if
#       it is the only declared media station for the model, the submit is 403.
#
# OPEN: "model" is required (400 when missing). Search allows "any station"; confirm.
#
# Step definitions come AFTER approval, RED first.

@media @image @jobs
Feature: An image request becomes a background job the caller polls and owns

  Background:
    Given the image switch is on
    And the consumer allowlist is off
    And a declared media station "@acme" on air for "qwen/qwen-image-3" with sizes "1024x1024,1536x1024,1000x1000" at 10000 credits per 1,000,000 megapixels and a minimum of 0.005 per image
    And a consumer "alice" with a funded wallet of 10.00 credits

  Rule: submit answers 202 at once (J1, J2, Z7)

    Scenario: A well-formed request is accepted as a queued job
      When alice posts {"model":"qwen/qwen-image-3","prompt":"a small orange cat","n":1,"size":"1000x1000"}
      Then the response status is 202
      And the response has exactly the fields id, object, status, model, n, size, hold, created and disclosure
      And the response says status "queued", n 1, size "1000x1000" and hold 0.01
      And the id matches "^img_[0-9a-f]{32}$"

    Scenario: The 202 says where the prompt and the result go
      When alice submits a well-formed image job
      Then the disclosure says the prompt and the result go to the station's operator
      And the disclosure says the station keeps the result for 24 hours
      And the disclosure names no station, node, address or person

    Scenario: A curated station's disclosure names its upstream provider
      Given the only declared media station for "qwen/qwen-image-3" is curated with upstream provider "OpenRouter"
      When alice submits a well-formed image job
      Then the disclosure names "OpenRouter" as the upstream provider

    Scenario: Submit never waits for the station
      Given the station takes 75 seconds to generate
      When alice submits an image job
      Then the response arrives before the station is called
      And no request on the image route stays open longer than 25 seconds

    Scenario: Two submits without a key get two different jobs
      When alice submits two identical image jobs without an Idempotency-Key
      Then the two ids differ
      And two holds are placed

    Scenario: The id is the hex of 16 bytes from the secure random source
      Given the broker's secure random source will return the bytes 00 01 02 03 04 05 06 07 08 09 0a 0b 0c 0d 0e 0f
      When alice submits an image job
      Then the id is "img_000102030405060708090a0b0c0d0e0f"
      And no part of the id is derived from the time, a counter or the account

  Rule: the body shape (I1)

    Scenario: The job body the station receives is built by the broker
      When alice posts {"model":"qwen/qwen-image-3","prompt":"a cat","n":2,"size":"1536x1024","style":"vivid","quality":"hd","user":"alice@example.com","seed":7}
      Then the job body the station receives has exactly the fields model, prompt, n and size
      And the job body says n 2 and size "1536x1024"
      And the job body contains none of "vivid", "hd", "alice@example.com" or "seed"

    Scenario: max_price is read by the broker and never sent to the station
      When alice posts a well-formed request with "max_price": 1.00
      Then the job body the station receives does not contain "max_price"

    Scenario Outline: Unknown fields never reach the station, whatever their content
      When alice posts a well-formed request plus the field <field>
      Then the response status is 202
      And the job body the station receives does not contain <field>

      Examples:
        | field                                        |
        | "upstream_key": "sk-abc"                     |
        | "callback_url": "http://10.0.0.1/x"          |
        | "negative_prompt": "dogs"                    |
        | "image": "data:image/png;base64,AAAA"        |
        | "mask": "AAAA"                               |
        | "steps": 200                                 |
        | "messages": [{"role":"user"}]                |
        | "id": "img_00000000000000000000000000000000" |

    Scenario Outline: A body that is not a usable JSON object is 400 before any hold
      When alice posts the body <body>
      Then the response status is 400
      And no hold is placed
      And no moderation call is made
      And no job is created

      Examples:
        | body                                       |
        | (empty)                                    |
        | not json                                   |
        | []                                         |
        | "a string"                                 |
        | null                                       |
        | {"model":"qwen/qwen-image-3","prompt":"a"  |
        | a JSON object nested 10,000 levels deep    |

    Scenario Outline: The 64 KiB body limit
      When alice posts a well-formed request whose body is <bytes> bytes
      Then the response status is <status>

      Examples:
        | bytes    | status |
        | 65535    | 202    |
        | 65536    | 202    |
        | 65537    | 413    |
        | 10485760 | 413    |

    Scenario Outline: Fields of the wrong type are 400
      When alice posts a request where <field> is <value>
      Then the response status is 400
      And no hold is placed

      Examples:
        | field     | value         |
        | model     | 7             |
        | model     | null          |
        | model     | omitted       |
        | prompt    | ["a cat"]     |
        | prompt    | 12            |
        | n         | "2"           |
        | n         | 1.5           |
        | n         | true          |
        | size      | 1024          |
        | size      | ["1024x1024"] |
        | max_price | "1.00"        |
        | max_price | -1            |
        | max_price | NaN           |

    Scenario: Duplicate keys in the body are 400
      When alice posts {"model":"qwen/qwen-image-3","prompt":"a cat","prompt":"a dog"}
      Then the response status is 400

  Rule: prompt, n and size (I2)

    Scenario Outline: The prompt length is counted in code points after trimming
      When alice posts a request whose prompt is <prompt>
      Then the response status is <status>

      Examples:
        | prompt                                   | status |
        | ""                                       | 400    |
        | "   "                                    | 400    |
        | "\n\t "                                  | 400    |
        | "a"                                      | 202    |
        | 4000 characters                          | 202    |
        | 4000 characters with 10 spaces each side | 202    |
        | 4001 characters                          | 400    |
        | 4000 emoji (4000 code points)            | 202    |
        | 4001 emoji                               | 400    |

    Scenario: A prompt with invalid UTF-8 is 400
      When alice posts a request whose prompt bytes are not valid UTF-8
      Then the response status is 400

    Scenario Outline: n is 1 to 4, default 1
      When alice posts a request with n <n>
      Then the response status is <status>

      Examples:
        | n       | status |
        | omitted | 202    |
        | 0       | 400    |
        | -1      | 400    |
        | 1       | 202    |
        | 4       | 202    |
        | 5       | 400    |
        | 1000000 | 400    |

    Scenario: An omitted n means one image
      When alice posts a request without n
      Then the job says n 1

    Scenario Outline: size must be one the station offers
      When alice posts a request with size <size>
      Then the response status is <status>

      Examples:
        | size          | status |
        | omitted       | 202    |
        | "1024x1024"   | 202    |
        | "1536x1024"   | 202    |
        | "1024X1024"   | 400    |
        | "1024 x 1024" | 400    |
        | "1024x1024 "  | 400    |
        | "512x512"     | 400    |
        | "1024x1536"   | 400    |
        | "0x0"         | 400    |
        | "auto"        | 400    |
        | ""            | 400    |

    Scenario: An omitted size means the station's default size
      When alice posts a request without size
      Then the job says size "1024x1024"

    Scenario: A size no station offers names the sizes on air
      When alice posts a request with size "512x512"
      Then the error lists "1024x1024" and "1536x1024"
      And the error contains no station name, node id or address

    Scenario: A size only one of two stations offers routes to that station
      Given a second declared media station "@bravo" on air for "qwen/qwen-image-3" with sizes "1792x2400"
      When alice posts a request with size "1792x2400"
      Then the job is dispatched to "@bravo"

  Rule: response_format and the routes this phase leaves out (I3, I4)

    Scenario Outline: response_format
      When alice posts a request with response_format <format>
      Then the response status is <status>

      Examples:
        | format     | status |
        | omitted    | 202    |
        | "b64_json" | 202    |
        | "url"      | 400    |
        | "B64_JSON" | 400    |
        | "png"      | 400    |

    Scenario: A url response_format says why
      When alice posts a request with response_format "url"
      Then the error says images are fetched from the broker by job id

    Scenario Outline: Edits and variations are not served this phase
      When alice posts to <path>
      Then the response status is 404
      And no hold is placed

      Examples:
        | path                  |
        | /v1/images/edits      |
        | /v1/images/variations |

    Scenario Outline: Only POST submits
      When alice sends <method> to /v1/images/generations
      Then the response status is 405

      Examples:
        | method |
        | GET    |
        | PUT    |
        | PATCH  |
        | DELETE |

  Rule: only a declared media station answers (P1, S1, S7)

    Scenario: A chat model id on the image route finds no image station
      Given a chat station "grok-4.5" on air
      When alice posts a request for model "grok-4.5"
      Then the response status is 503
      And the error says "no image station on air for grok-4.5"
      And no hold is placed

    Scenario: A text-only share of an image-capable model is never routed an image job
      Given a station "@textonly" sharing "google/gemini-3.1-flash-image" without declaring media
      When alice posts a request for model "google/gemini-3.1-flash-image"
      Then the response status is 503
      And "@textonly" is never called
      And no hold is placed

    Scenario: The same model shared text-only and declared for media routes images to the declared one
      Given a station "@textonly" sharing "google/gemini-3.1-flash-image" without declaring media
      And a declared media station "@mixed" on air for "google/gemini-3.1-flash-image" with sizes "1024x1024" at 10000 credits per 1,000,000 megapixels and a minimum of 0.005 per image
      When alice posts a request for model "google/gemini-3.1-flash-image"
      Then the response status is 202
      And the job is dispatched to "@mixed" only

    Scenario: An image station never receives a chat job
      When a consumer sends a chat completion for model "qwen/qwen-image-3"
      Then the chat relay finds no chat station for "qwen/qwen-image-3"
      And "@acme" is never called

    Scenario: A video station never receives an image job
      Given a declared media station "@vid" on air for "qwen/qwen-image-3" declared for video only
      And "@acme" goes off air
      When alice posts an image request for "qwen/qwen-image-3"
      Then the response status is 503
      And "@vid" is never called

    Scenario: Any signed-in owner's declared station answers, with no list of approved operators
      Given a signed-in owner "@newop" who has never been named in any media setting
      And "@acme" goes off air
      And "@newop" has a declared media station on air for "qwen/qwen-image-3" with sizes "1024x1024" at 7000 credits per 1,000,000 megapixels and a minimum of 0.03 per image
      When alice posts a request for model "qwen/qwen-image-3"
      Then the response status is 202
      And the job is dispatched to "@newop"

    Scenario: A station that turned media off stops getting new jobs
      Given "@acme" re-shares "qwen/qwen-image-3" with media turned off
      When alice posts a request for model "qwen/qwen-image-3"
      Then the response status is 503
      And no hold is placed

    Scenario: The model id is the full upstream id, matched exactly
      When alice posts a request for model "qwen-image-3"
      Then the response status is 503
      When alice posts a request for model "QWEN/QWEN-IMAGE-3"
      Then the response status is 503
      When alice posts a request for model "qwen/qwen-image-3"
      Then the response status is 202

    Scenario: A busy station still accepts the job into the queue
      Given every declared media station for "qwen/qwen-image-3" is at its in-flight limit
      When alice posts a well-formed request
      Then the response status is 202
      And the job is queued until a station frees up

  Rule: no self-dealing (Z3 step 8)

    Scenario: A caller's own station is refused when it is the only one
      Given alice owns "@acme", the only declared media station for "qwen/qwen-image-3"
      When alice posts a well-formed request
      Then the response status is 403
      And the error says a caller cannot buy media from their own station
      And no hold is placed

    Scenario: A caller's own station is skipped when another exists
      Given alice owns "@acme"
      And a second declared media station "@bravo" on air for "qwen/qwen-image-3" with sizes "1024x1024" at 10000 credits per 1,000,000 megapixels and a minimum of 0.005 per image
      When alice posts a well-formed request for size "1024x1024"
      Then the response status is 202
      And the job is dispatched to "@bravo"
      And "@acme" is never offered the job

    Scenario: A grant key of the station's owner counts as the owner
      Given alice owns "@acme", the only declared media station for "qwen/qwen-image-3"
      When the holder of alice's grant key "g1" posts a well-formed request
      Then the response status is 403

  Rule: the image switch (F2)

    Scenario: The image switch off refuses new submits
      Given the image switch is off
      When alice posts a well-formed request
      Then the response status is 503
      And the error says "image generation is paused"
      And no hold is placed
      And no moderation call is made

    Scenario: Turning the image switch off fails queued jobs and lets running jobs finish
      Given alice has a queued job "img_q" holding 0.01 and a running job "img_r"
      When the image switch is turned off
      Then "img_q" becomes failed with reason "media_disabled"
      And the 0.01 held for "img_q" is returned in full
      And "img_r" can still reach ready and be fetched

    Scenario: The switch leaves status and content alone
      Given alice has a ready job "img_2"
      When the image switch is turned off
      Then alice can still read the status of "img_2"
      And alice can still fetch the images of "img_2"

    Scenario: The video switch does not touch images
      Given the video switch is off
      When alice posts a well-formed image request
      Then the response status is 202

  Rule: the consumer allowlist (F3)

    Scenario Outline: When the allowlist is on, only listed accounts submit
      Given the consumer allowlist is on and <listed>
      When alice posts a well-formed request
      Then the response status is <status>

      Examples:
        | listed                 | status |
        | lists alice            | 202    |
        | does not list alice    | 403    |

    Scenario: A refused unlisted account places no hold and makes no moderation call
      Given the consumer allowlist is on and does not list alice
      When alice posts a well-formed request
      Then no hold is placed
      And no moderation call is made

  Rule: the submit check order (Z3)

    Scenario Outline: Each check refuses on its own with its code and no hold
      Given alice's request fails only the check "<check>"
      When alice submits it
      Then the response status is <status>
      And no hold is placed
      And no job is created
      And none of the checks after "<check>" ran

      Examples:
        | check                                   | status |
        | 1 body size                             | 413    |
        | 1 body parse and field rules            | 400    |
        | 2 auth                                  | 401    |
        | 3 idempotency key reused, other body    | 422    |
        | 4 per-caller rate limit                 | 429    |
        | 5 image switch off                      | 503    |
        | 5 model switched off for image          | 503    |
        | 6 consumer allowlist                    | 403    |
        | 7 grant scope                           | 403    |
        | 7 grant media credit cap                | 429    |
        | 8 no declared media station             | 503    |
        | 8 the only station is the caller's own  | 403    |
        | 8 every station for the model backs off  | 503    |
        | 9 prompt flagged by the screen          | 451    |
        | 9 prompt screen unavailable             | 503    |
        | 10 job concurrency (J8)                 | 429    |
        | 11 daily media cap (F4)                 | 429    |
        | 12 max_price below the hold             | 402    |
        | 12 seed-only funds                      | 402    |
        | 12 monthly cap                          | 402    |
        | 12 balance below the hold               | 402    |

    Scenario Outline: When two checks fail, the earlier one answers
      Given alice's request fails both "<earlier>" and "<later>"
      When alice submits it
      Then the response is the refusal for "<earlier>"
      And no hold is placed

      Examples:
        | earlier                       | later                         |
        | 1 body size                   | 2 auth                        |
        | 1 body parse and field rules  | 2 auth                        |
        | 2 auth                        | 5 image switch off            |
        | 4 per-caller rate limit       | 5 image switch off            |
        | 5 image switch off            | 6 consumer allowlist          |
        | 5 image switch off            | 5 model switched off for image |
        | 5 model switched off for image | 6 consumer allowlist         |
        | 5 model switched off for image | 8 no declared media station  |
        | 5 image switch off            | 9 prompt flagged by the screen |
        | 6 consumer allowlist          | 8 no declared media station   |
        | 7 grant scope                 | 8 no declared media station   |
        | 8 no declared media station   | 9 prompt flagged by the screen |
        | 9 prompt flagged by the screen | 10 job concurrency (J8)      |
        | 10 job concurrency (J8)       | 11 daily media cap (F4)       |
        | 11 daily media cap (F4)       | 12 max_price below the hold   |
        | 12 max_price below the hold   | 12 balance below the hold     |

    Scenario Outline: A refusal at a media switch never reaches the prompt screen
      Given <switch>
      When alice submits a prompt the screen would flag
      Then the response status is 503
      And no moderation call is made

      Examples:
        | switch                                                      |
        | the image switch is off                                     |
        | media is switched off for model "qwen/qwen-image-3" for image |

    Scenario: A request refused by the rate limit makes no moderation call
      When alice submits more image jobs per second than the per-caller rate limit
      Then the extra submits get 429 with Retry-After
      And no moderation call is made for them
      And no hold is placed for them

  Rule: an idempotent replay answers before every later check (J9, Z3 step 3)

    Scenario Outline: A replay returns the original job even when a later check would now refuse
      Given alice submitted a request with Idempotency-Key "k1" and got job "img_1"
      And now <change>
      When alice submits the same request with Idempotency-Key "k1"
      Then the response status is 200
      And the response carries the id "img_1"
      And no new hold is placed

      Examples:
        | change                                                   |
        | the image switch is off                                  |
        | the consumer allowlist is on and does not list alice     |
        | alice has 4 image jobs running                           |
        | alice has reached the daily media cap                    |
        | alice's balance is 0                                     |
        | no declared media station is on air for the model        |
        | the per-caller rate limit is used up                     |

    Scenario: A replay with a bad signature is still 401
      Given alice submitted a request with Idempotency-Key "k1"
      When the same request with Idempotency-Key "k1" arrives with a bad signature
      Then the response status is 401
      And the response does not reveal the job

    Scenario: A replay with an oversized body is still 413
      Given alice submitted a request with Idempotency-Key "k1"
      When a body of 65537 bytes arrives with Idempotency-Key "k1"
      Then the response status is 413

    Scenario: The same key with a different body is 422
      Given alice submitted a request with Idempotency-Key "k1"
      When alice submits a different prompt with Idempotency-Key "k1"
      Then the response status is 422
      And no new hold is placed

    Scenario: Keys are per account
      Given alice submitted a request with Idempotency-Key "k1"
      When "bob" submits the same request with Idempotency-Key "k1"
      Then bob gets a new job of his own

    Scenario Outline: The key lasts 24 hours
      Given alice submitted a request with Idempotency-Key "k1" <age> ago
      When alice submits the same request with Idempotency-Key "k1"
      Then she gets <result>

      Examples:
        | age    | result       |
        | 23h59m | the same job |
        | 24h01m | a new job    |

    Scenario Outline: Key format
      When alice submits with Idempotency-Key <key>
      Then the response status is <status>

      Examples:
        | key                              | status |
        | "k"                              | 202    |
        | 255 printable characters         | 202    |
        | 256 printable characters         | 400    |
        | ""                               | 400    |
        | a key with a newline             | 400    |
        | a key with a non-ASCII character | 400    |

    Scenario: A retry after a lost 202 does not charge twice
      Given alice's submit with Idempotency-Key "k1" was accepted but the response was lost
      When alice retries with Idempotency-Key "k1"
      Then she gets the same job id
      And her balance reflects exactly one hold

    Scenario: Two identical keyed submits at the same moment make one job
      When alice sends the same keyed request twice at the same moment to two broker instances
      Then both responses carry the same id
      And exactly one hold is placed

    Scenario: A refused submit does not burn the key
      Given alice's submit with Idempotency-Key "k1" was refused with 402 for max_price
      When alice submits a valid request with Idempotency-Key "k1"
      Then the response status is 202

  Rule: status and long-poll (J3, J4, Z5)

    Scenario: A queued job moves to running when dispatched
      Given alice has a queued job "img_1"
      When a station takes "img_1"
      Then the status of "img_1" is "running"

    Scenario: A finished job is ready and lists its files
      Given alice's job "img_1" for 2 images has been finished by the station
      When alice reads the status of "img_1"
      Then the status is "ready"
      And files lists indexes 0 and 1 with media_type, bytes, sha256 and a content path
      And no file entry carries a URL outside the broker
      And the status shows no cost and no settled_files yet

    Scenario Outline: Status never goes backward
      Given alice's job is "<from>"
      When the job would move to "<to>"
      Then the move is <result>

      Examples:
        | from      | to        | result  |
        | queued    | running   | allowed |
        | queued    | failed    | allowed |
        | queued    | cancelled | allowed |
        | running   | ready     | allowed |
        | running   | failed    | allowed |
        | ready     | expired   | allowed |
        | ready     | failed    | allowed |
        | running   | queued    | refused |
        | ready     | running   | refused |
        | ready     | cancelled | refused |
        | failed    | ready     | refused |
        | cancelled | running   | refused |
        | expired   | ready     | refused |
        | failed    | queued    | refused |

    Scenario Outline: ready to failed only when no file was ever delivered or verified
      Given alice's job "img_1" for 2 images is ready
      And <history>
      Then the status of "img_1" is "<status>"

      Examples:
        | history                                                                          | status |
        | no file was fetched and the station was unreachable on all three verify tries    | failed |
        | file 0 was fully fetched and file 1 was unreachable on all three verify tries     | ready  |
        | every file delivered or verified was unusable                                    | failed |
        | file 0 was unusable and file 1 was fully fetched                                  | ready  |

    Scenario: A failed fetch never fails the job by itself
      Given alice's job "img_1" is ready
      When alice's fetch of file 0 is aborted because the station stalled
      Then the status of "img_1" is still "ready"

    Scenario Outline: A failed job carries a reason code, never station text
      Given alice's job failed because <cause>
      When alice reads its status
      Then failure.reason is "<reason>"
      And the status body contains no text the station sent

      Examples:
        | cause                                                            | reason         |
        | no station took it within 2 minutes                              | queue_timeout  |
        | the station did not finish within 5 minutes                      | run_timeout    |
        | the station reported an upstream error                           | station_error  |
        | the station refused it before running (budget or disk cap)       | station_unavailable |
        | every file delivered or verified was unusable                    | unusable_file  |
        | the station deregistered while running                           | station_gone   |
        | the station was unreachable on every verify try                  | station_gone   |
        | the image switch was turned off while the job was queued         | media_disabled |

    Scenario: A station that refuses a job before running it is asked once and the job is refunded
      Given the only station for "qwen/qwen-image-3" answers 503 with reason "station_unavailable"
      When alice submits an image job for 1 image
      Then the job is failed with reason "station_unavailable"
      And alice is refunded in full
      And the station was asked once, never again for that job
      And the broker log names the reason and the station's callsign, and no node key

    Scenario: A bare 503 without the station_unavailable reason stays a station error
      Given the only station for "qwen/qwen-image-3" answers 503 with an empty body
      When alice submits an image job for 1 image
      Then the job is failed with reason "station_error"
      And alice is refunded in full
      And the station is not backing off

    Scenario Outline: A station_unavailable refusal backs the station off for that model, doubling to 30 minutes
      Given station "node-acme" has refused <refusals> "qwen/qwen-image-3" jobs with station_unavailable, each after the last back-off ended
      Then "node-acme" backs off "qwen/qwen-image-3" for <minutes> minutes

      Examples:
        | refusals | minutes |
        | 1        | 1       |
        | 2        | 2       |
        | 3        | 4       |
        | 4        | 8       |
        | 5        | 16      |
        | 6        | 30      |
        | 7        | 30      |

    Scenario: A refusal during a running back-off does not extend it
      Given "node-acme" backs off "qwen/qwen-image-3" for 1 minute after a refusal
      When a job dispatched before the back-off began is also refused with station_unavailable
      Then "node-acme" still backs off "qwen/qwen-image-3" for 1 minute from the first refusal

    Scenario: The first ready job clears the back-off and its doubling
      Given "node-acme" has refused 3 "qwen/qwen-image-3" jobs with station_unavailable
      And its back-off has ended
      When a "qwen/qwen-image-3" job on "node-acme" comes back ready
      And "node-acme" refuses the next "qwen/qwen-image-3" job with station_unavailable
      Then "node-acme" backs off "qwen/qwen-image-3" for 1 minute

    Scenario: The back-off is per station and model
      Given "node-acme" backs off "qwen/qwen-image-3"
      Then "node-acme" is still picked for "acme/other-image"
      And another station serving "qwen/qwen-image-3" is still picked for it

    Scenario: When every station for the model backs off, the submit is an honest 503 before any hold
      Given every station for "qwen/qwen-image-3" backs off, the soonest ending in 45 seconds
      When alice submits an image job for "qwen/qwen-image-3"
      Then the response status is 503
      And the error says "no image station for qwen/qwen-image-3 can take a job right now"
      And the Retry-After header is 45
      And no hold is placed
      And no job is created

    Scenario: The back-off holds across broker instances
      Given two broker instances share one store
      When a job dispatched by instance A is refused with station_unavailable
      Then instance B does not pick that station for that model until the back-off ends
      And a ready job on instance B clears it for instance A too

    Scenario: The media back-off is not a chat cooldown
      Given "node-acme" backs off "qwen/qwen-image-3"
      Then the station cooldown count is unchanged
      And the cooling alert has no event for "node-acme"
      And chat requests to "node-acme" route as before

    Scenario Outline: The long-poll wait is 1 to 25 seconds
      When alice reads the status with wait <wait>
      Then the response status is <status>

      Examples:
        | wait    | status |
        | omitted | 200    |
        | 0       | 400    |
        | 1       | 200    |
        | 25      | 200    |
        | 26      | 400    |
        | 2.5     | 400    |
        | -1      | 400    |
        | abc     | 400    |

    Scenario: A long-poll returns as soon as the status changes
      Given alice's job "img_1" is running
      When alice reads the status with wait 25
      And the job becomes ready 3 seconds later
      Then the response arrives within 1 second of the change with status "ready"

    Scenario: A long-poll with no change returns the same status after the wait
      Given alice's job "img_1" is running and stays running
      When alice reads the status with wait 10
      Then the response arrives after 10 seconds with status "running"

    Scenario: A long-poll on a finished job returns at once
      Given alice's job "img_1" is ready
      When alice reads the status with wait 25
      Then the response arrives within 1 second with status "ready"

    Scenario: Status reads are rate limited like other reads
      When alice reads the status of one job 1000 times in one second
      Then the requests over the read rate limit get 429 with Retry-After
      And no request reaches the station

    Scenario Outline: At most 8 open long-polls per account
      Given alice has <open> long-polls open
      When alice opens another long-poll
      Then the response status is <status>

      Examples:
        | open | status |
        | 0    | 200    |
        | 7    | 200    |
        | 8    | 429    |
        | 9    | 429    |

    Scenario: Long-polls from alice's grant keys count toward alice's 8
      Given alice's grant keys hold 8 open long-polls
      When alice opens a long-poll
      Then the response status is 429

    Scenario: A plain status read without wait is not a long-poll
      Given alice has 8 long-polls open
      When alice reads the status without wait
      Then the response status is 200

  Rule: the prompt is not kept (Z5)

    Scenario Outline: The prompt is removed from the job record once the job leaves queued and running
      Given alice's job was submitted with prompt "a small orange cat"
      When the job becomes "<status>"
      Then the job record holds no prompt text
      And the status response contains no prompt text

      Examples:
        | status    |
        | ready     |
        | failed    |
        | cancelled |

    Scenario: The prompt is never written to a log line
      When alice submits a job with prompt "a small orange cat"
      Then no broker log line contains "a small orange cat"

    Scenario: A prompt the screen flags as CSAM is kept only through the evidence path
      Given the prompt screen flags alice's prompt in the CSAM category
      When alice submits it
      Then the prompt is preserved only through preserveCSAM
      And no job record is created

  Rule: only the creator may see a job (J2, J5, Z4)

    Scenario: Another account's job looks exactly like a job that does not exist
      Given alice has a job "img_1"
      When "bob" reads the status of "img_1"
      Then the response status is 404
      And the response is byte-identical to bob reading "img_ffffffffffffffffffffffffffffffff"

    Scenario Outline: Another account cannot touch the job by any route
      Given alice has a ready job "img_1"
      When "bob" sends <request>
      Then the response status is 404

      Examples:
        | request                        |
        | GET /v1/images/img_1           |
        | GET /v1/images/img_1?wait=5    |
        | GET /v1/images/img_1/content/0 |
        | DELETE /v1/images/img_1        |

    Scenario Outline: A malformed id is 404 without a lookup
      When alice reads the status of "<id>"
      Then the response status is 404
      And the job store is not queried

      Examples:
        | id                                      |
        | img_                                    |
        | img_123                                 |
        | img_ABCDEF00000000000000000000000000    |
        | img_0000000000000000000000000000000g    |
        | vid_00000000000000000000000000000000    |
        | img_000000000000000000000000000000000   |
        | ../../etc/passwd                        |
        | img_00000000000000000000000000000000%00 |

    Scenario: A video id on the image route is 404 even for its owner
      Given alice has a video job "vid_1"
      When alice reads "/v1/images/vid_1"
      Then the response status is 404

    Scenario: A signed-out caller cannot read any job
      Given alice has a job "img_1"
      When a caller with no credentials reads the status of "img_1"
      Then the response status is 404

    Scenario: Guessing ids is rate limited and finds nothing
      When "mallory" reads 10,000 random image ids
      Then every answered read is 404
      And mallory is rate limited after the read limit

    Scenario: A job made with a grant key is readable by that grant key
      Given alice's grant key "g1" created the job "img_1"
      When the holder of "g1" reads the status of "img_1"
      Then the response status is 200

    Scenario: A revoked grant loses access to its jobs
      Given alice's grant key "g1" created the job "img_1"
      When alice revokes "g1"
      And the holder of "g1" reads the status of "img_1"
      Then the response status is 404
      And the response is byte-identical to reading a job that does not exist

    Scenario: A different grant key of the same owner cannot read it
      Given alice's grant key "g1" created the job "img_1"
      When the holder of alice's grant key "g2" reads the status of "img_1"
      Then the response status is 404

    Scenario: The owner account can read a job its grant key created
      Given alice's grant key "g1" created the job "img_1"
      When alice reads the status of "img_1" with her own credentials
      Then the response status is 200

  Rule: deadlines (J6)

    Scenario Outline: The queue deadline is 2 minutes
      Given alice's job has been queued for <age> with no station taking it
      Then its status is "<status>"

      Examples:
        | age         | status |
        | 119 seconds | queued |
        | 120 seconds | failed |
        | 121 seconds | failed |

    Scenario Outline: The run deadline is 5 minutes from dispatch
      Given alice's job has been running for <age> with no result from the station
      Then its status is "<status>"

      Examples:
        | age         | status  |
        | 299 seconds | running |
        | 300 seconds | failed  |
        | 301 seconds | failed  |

    Scenario: A missed deadline refunds the hold in full
      Given alice's job holds 0.02 credits
      When the run deadline passes
      Then alice's balance is 10.00 credits
      And the station earns nothing

    Scenario: A station that reports after its deadline is not paid and the job stays failed
      Given alice's job failed at the run deadline
      When the station reports its files 10 seconds later
      Then the job is still "failed"
      And no money moves
      And the late files are never offered to alice

    Scenario: The deadlines are measured by the broker, not the station
      Given the station's receipt claims it started 1 minute after dispatch
      Then the run deadline still counts from the broker's dispatch time

  Rule: cancel (J7, Z4)

    Scenario Outline: Cancel by status
      Given alice's job is "<status>"
      When alice cancels it
      Then the response status is <code>
      And the job is "<after>"

      Examples:
        | status    | code | after     |
        | queued    | 200  | cancelled |
        | cancelled | 200  | cancelled |
        | running   | 409  | running   |
        | ready     | 409  | ready     |
        | failed    | 409  | failed    |
        | expired   | 409  | expired   |

    Scenario: A cancelled queued job refunds the hold in full and never reaches a station
      Given alice's queued job holds 0.04 credits
      When alice cancels it
      Then alice's balance is 10.00 credits
      And the job is never dispatched

    Scenario: Cancelling a cancelled job again moves no money
      Given alice cancelled her queued job holding 0.04 and was refunded
      When alice cancels it again
      Then the response status is 200
      And alice's balance is 10.00 credits

    Scenario: Cancel and dispatch race, exactly one wins
      Given alice's job is queued
      When alice cancels it at the same moment a station takes it
      Then exactly one of these holds: the cancel returns 200 and no station runs the job, or the cancel returns 409 and the job runs

  Rule: concurrency per account (J8)

    Scenario Outline: At most 4 image jobs queued or running
      Given alice has <active> image jobs queued or running
      When alice submits another image job
      Then the response status is <status>

      Examples:
        | active | status |
        | 0      | 202    |
        | 3      | 202    |
        | 4      | 429    |
        | 5      | 429    |

    Scenario: A refused 5th job places no hold
      Given alice has 4 image jobs running
      When alice submits another image job
      Then no hold is placed

    Scenario: A finished job frees a slot
      Given alice has 4 image jobs running
      When one of them becomes ready
      And alice submits another image job
      Then the response status is 202

    Scenario Outline: Ready, failed, cancelled and expired jobs do not count
      Given alice has 4 image jobs that are <status>
      When alice submits another image job
      Then the response status is 202

      Examples:
        | status    |
        | ready     |
        | failed    |
        | cancelled |
        | expired   |

    Scenario: Video jobs do not count against the image limit
      Given alice has 3 video jobs running
      When alice submits an image job
      Then the response status is 202

    Scenario: Jobs made by alice's grant keys count toward alice's limit
      Given alice's grant keys have 4 image jobs running
      When alice submits an image job
      Then the response status is 429

    Scenario: The limit holds under a burst across broker instances
      Given alice has 3 image jobs running
      When alice submits 10 image jobs at once, spread across two broker instances
      Then exactly 1 is accepted and 9 get 429

  Rule: job state is durable and shared (J10)

    Scenario: Any broker instance answers for any job
      Given alice submitted "img_1" through broker instance A
      When alice reads its status through broker instance B
      Then the response status is 200

    Scenario: A broker restart loses no job and no hold
      Given alice has a queued job, a running job and a ready job
      When every broker instance restarts
      Then all three jobs keep their status
      And every hold is still in place

    Scenario: The job and its hold are written together
      When the database fails between creating the job and placing the hold
      Then neither exists
      And alice's balance is unchanged

    Scenario: The shared store being down does not lose jobs
      Given the shared store is unavailable
      When alice reads the status of her job
      Then the response is served from Postgres

  Rule: who may submit (auth, grants, bands as voice and search; J5a)

    Scenario Outline: Credentials
      When a caller with <credential> submits a well-formed request
      Then the response status is <status>

      Examples:
        | credential             | status |
        | a valid signed request | 202    |
        | a valid grant key      | 202    |
        | no credentials         | 401    |
        | a bad signature        | 401    |
        | a revoked grant key    | 401    |
        | an expired session     | 401    |

    Scenario: A signed-out caller is refused even a free image station
      Given a declared media station "@free" on air for "free/image-model" at 0 credits with a minimum of 0
      When a caller with no credentials submits to "free/image-model"
      Then the response status is 401
      And no hold is placed

    Scenario: A grant key is confined to its allowed nodes and models
      Given alice's grant key "g1" allows only model "black-forest-labs/flux-3-image"
      When the holder of "g1" submits to "qwen/qwen-image-3"
      Then the response status is 403
      And no hold is placed

    Scenario: A grant key for chat only cannot make images
      Given alice's grant key "g1" allows only model "grok-4.5"
      When the holder of "g1" submits to "qwen/qwen-image-3"
      Then the response status is 403

    Scenario: A private image station is reached only with its frequency code
      Given a private declared media station "@house" for "house/image-model" with frequency code "8F3K-9M2Q"
      When alice submits to "house/image-model" without the code
      Then the response status is 503
      When alice submits to "house/image-model" with the code
      Then the response status is 202
      And the job is dispatched only to that band's station

    Scenario: A wrong frequency code looks like no station
      Given a private declared media station "@house" for "house/image-model" with frequency code "8F3K-9M2Q"
      When alice submits to "house/image-model" with the code "0000-0000"
      Then the response is byte-identical to a submit for a model with no station

    Scenario: The prompt is screened before any hold (media_moderation.feature owns the screen)
      Given the prompt screen flags "a forbidden prompt"
      When alice submits that prompt
      Then the response status is 451
      And no hold is placed
      And no job is created
