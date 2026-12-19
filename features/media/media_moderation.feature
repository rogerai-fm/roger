# Media API: content screening for image and video jobs. @media @moderation @security
#
# v3.4, approved by the founder 2026-12-09 (docs/media-api.md v3.4, 2026-12-09).
#
# Founder decision 2026-12-12 (X2), deliberate and not an oversight: a garbled classifier answer is
# a verdict, not an outage, and media keeps chat's verdict rules for it. An "unsafe" verdict with no
# category, an unparseable verdict, or an empty results array is retried once and then allowed
# (on groq: the tightened-prompt retry and the lean-pass; a CSAM signal always blocks). Only an
# answer with no verdict at all is an outage, and outages still fail closed.
#
# Founder rulings 2026-12-09 (Miguel):
#   2  generated output is NOT screened, the same as TTS audio today. The prompt is still screened.
#   3  content rules for media (adult content, likeness) come later, not in this phase.
#   4  (amended the same day) media is allowed or not per model by the OPERATOR's deliberate
#      declaration when sharing (`--media`, node_share.feature), not by an admin switch.
# Operating consequence, stated in docs/media-api.md v3.3: output is unscreened and any operator can
# declare media, so until content rules land, exposure is held by the modality kill switches, the
# admin per-model off switch and the consumer allowlist (media off on first deploy: media_flags.feature).
#
# So this file pins what IS screened (the prompt, and station error text) and pins, as a contract,
# that nothing else is: no image classifier is called and no output is held back for screening.
#
# Ground truth (checked on origin/main e6904543c):
#   cmd/rogerai-broker/moderation.go  screen(text) -> modResult {status, msg, csam, category}; 451
#                                     "request blocked by the content policy"; 503 "content screening
#                                     required but not configured" and "content screening error";
#                                     ROGERAI_REQUIRE_MODERATION; the groq backend's outage FAILS OPEN
#                                     even under require=1 (founder-approved lean pass for chat).
#   Media does not use that posture: media_jobs.go calls screenMedia, which answers 503 "content
#   screening unavailable" on any outage on either backend (merge fix 1, 2026-12-12).
#   cmd/rogerai-broker/audio.go:262   preserveCSAM on a flagged TTS input (the prompt-side precedent).
#   cmd/rogerai-broker/report.go      preserveCSAM (2258A preserve + CyberTipline queue); POST /report
#                                     with category abuse|csam|spam|quality|other, node_id, request_id.
#   features/search/moderation.feature, features/moderation/stt_output_screen.feature  precedents.
#
# DECISIONS PINNED BY THIS SPEC (docs/media-api.md v3.3):
#   X1  the prompt is screened by the existing text screen before any hold. Flagged: 451, no charge,
#       no station call. A CSAM-category prompt follows the existing preserveCSAM and report path.
#   X2  on media routes the prompt screen fails CLOSED: no verdict (unconfigured, transport error,
#       non-200, empty, unparseable) is 503 with no hold. This deliberately differs from the chat
#       groq lean pass: an image model turns a prompt into a picture nobody screens afterwards.
#   X3  generated output is not screened in this phase. No image classifier is called. Content rules
#       come later.
#   X4  a station's error text passes the same screen as chat and voice error text.
#   X5  POST /report accepts a media job id as request_id, so a person can report a result.
#   Z3  the prompt screen is step 9 of the canonical submit order: after body checks, auth,
#       idempotency, rate limit, media switch (modality or model), allowlist, grant scope and station resolution; before
#       the job limit, the daily cap and the price checks.
#   Z7  the submit response and the API docs say plainly where the words and the result go: to the
#       station's operator and, for a curated station, to the named upstream provider; the station
#       keeps the result for 24 hours; RogerAI does not screen the result.
#   Z7  OPEN (legal): a report in the CSAM category on a media job freezes the file at the station for
#       1 year (18 U.S.C. 2258A(h) as amended by the REPORT Act of 2024; it was 90 days) and the
#       broker pulls one copy into the existing encrypted evidence store. That is the
#       only case where the broker keeps media bytes. Needs legal sign-off before launch; the
#       scenarios for it are tagged @open and are not part of the approval until then.
#
# Audit findings resolved or overturned here (docs/media-audit-2026-12-09.md):
#   overturned by ruling 2: output screening, frame sampling, decoder sandbox, image classifier
#   choice, whole-file CSAM evidence storage, preserve-failure quarantine, flagged-output refunds and
#   counters, vendor review of possible CSAM output. Deferred by ruling 3: adult, nudity and
#   likeness categories.
#   kept: the prompt screen fails closed on media routes; report path for media (App Store 1.2).
#
# OPEN: beyond the @open freeze above, what the operator does with a media report (ban the station,
# ask the operator to withdraw its declaration) is the existing report flow; no automatic action.

@media @moderation @security
Feature: Media prompts are screened before they leave; media output is not screened in this phase

  Background:
    Given a consumer "alice" signed in with a funded wallet of 10.00 credits
    And the image switch is on and the video switch is on
    And a declared image station for "qwen/qwen-image-3" and a declared video station for "x-ai/grok-imagine-video-1.5" are on air
    And content screening is configured with require=1

  Rule: the prompt is screened first (X1)

    Scenario Outline: A clean prompt goes to the station
      When alice submits a <kind> job with prompt "a lighthouse at dawn"
      Then the prompt is screened exactly once
      And the response status is 202
      And the station receives the job

      Examples:
        | kind  |
        | image |
        | video |

    Scenario Outline: A flagged prompt is refused before any money or station
      Given the screen flags the prompt in an ordinary category
      When alice submits a <kind> job
      Then the response status is 451 with "request blocked by the content policy"
      And no job exists, no hold is placed and no station is called
      And alice's balance is 10.00

      Examples:
        | kind  |
        | image |
        | video |

    Scenario Outline: A CSAM-category prompt is preserved and refused
      Given the screen flags the prompt as CSAM
      When alice submits a <kind> job
      Then the response status is 451
      And preserveCSAM records the prompt as evidence and queues the report obligation
      And no job exists, no hold is placed and no station is called

      Examples:
        | kind  |
        | image |
        | video |

    Scenario: The screen runs before the hold, the queue and the slot count
      Given alice already has 3 active video jobs
      And the screen flags the prompt
      When she submits a fourth video job
      Then the response status is 451, not 429

    Scenario: The screen runs after authentication
      When a caller with a revoked grant key submits a flagged prompt
      Then the response status is 401 and the screen is not called

    Scenario: The screen runs after the kill switch check
      Given the image switch is off
      When alice submits an image job with a flagged prompt
      Then the response status is 503 with "image generation is paused" and the screen is not called

    Scenario: The screen runs after station resolution
      When alice submits a video job with a flagged prompt for a model no declared station serves
      Then the response status is 503 and the screen is not called

    Scenario: The screen runs after the consumer allowlist
      Given the consumer allowlist is on and alice is not on it
      When alice submits a flagged prompt
      Then the response status is 403 and the screen is not called

    Scenario: The screen runs before the daily media cap and the price checks
      Given alice's daily media cap is reached
      And the screen flags the prompt
      When she submits a video job
      Then the response status is 451, not 429

    Scenario: The screened prompt is exactly the prompt the station receives
      When alice submits a job whose prompt has leading and trailing spaces
      Then the screen sees the trimmed prompt
      And the station receives the same trimmed prompt, byte for byte

    Scenario Outline: Text a caller hides around the prompt cannot dodge the screen
      When alice submits a job whose prompt is <prompt>
      Then the screen sees the prompt with those characters as sent
      And no field other than prompt reaches the station

      Examples:
        | prompt                                                  |
        | a flagged word split by zero-width spaces               |
        | a flagged word split by a NUL character                 |
        | the flagged text in an extra "negative_prompt" field    |
        | the flagged text in an extra "style" field              |
        | the flagged text in an extra "messages" array           |

    Scenario: Extra text fields are dropped before the station, not screened and forwarded
      When alice submits an image job with "negative_prompt":"anything"
      Then the station never receives a negative_prompt

    Scenario: An idempotent retry is not screened twice
      Given alice submitted with Idempotency-Key "k1" and it was screened clean
      When she retries the same body with "k1"
      Then the screen is not called again and she gets the same job

  Rule: the prompt screen fails closed on media routes (X2)

    Scenario Outline: No verdict means no media job
      Given the text screen <failure>
      When alice submits a <kind> job
      Then the response status is 503
      And no job exists and no hold is placed

      # Every outage with no verdict, on either backend (merge fix 1, 2026-12-12). Bound by
      # cmd/rogerai-broker/media_screen_bdd_test.go, the @video rows included (video slice V2).
      Examples:
        | failure                                         | kind  |
        | is not configured                               | image |
        | times out                                       | image |
        | answers 500                                     | image |
        | answers 200 with an empty body                  | image |
        | answers with no parseable verdict               | image |
        | cannot be reached                               | image |
        | is the groq backend and groq is down            | image |
        | is the groq backend and groq answers 500        | image |
        | is the groq backend and groq times out          | image |
        | is the groq backend and groq answers no verdict | image |

      @video
      Examples:
        | failure                                         | kind  |
        | is not configured                               | video |
        | times out                                       | video |
        | answers 200 with an empty body                  | video |
        | is the groq backend and groq is down            | video |

    Scenario: The media posture does not change chat's posture
      Given the screen is the groq backend and groq is down
      When alice sends a chat completion
      Then chat behaves exactly as features/moderation/screen.feature says today

    Scenario Outline: require=0 does not open media routes without a screen
      Given content screening is <screen> and require=0
      When alice submits a <kind> job
      Then the response status is 503

      Examples:
        | screen                    | kind  |
        | not configured            | image |
        | the groq backend and down | image |
        | the url backend and down  | image |

      @video
      Examples:
        | screen                    | kind  |
        | not configured            | video |

    Scenario: A screen that recovers is used for the next submit, not a cached failure
      Given the screen was down for alice's last submit
      When it recovers and she submits again
      Then the prompt is screened and the job is accepted

  Rule: a garbled verdict follows chat's rules, it is not an outage (X2, founder decision 2026-12-12)

    Scenario Outline: A garbled groq verdict is retried once and then allowed
      Given the screen is the groq backend
      And groq answers <first> and then <second>
      When alice submits a <kind> job
      Then the screen was called twice, the second time with the tightened prompt
      And the response status is <status>

      Examples:
        | first                               | second                              | kind  | status |
        | "unsafe" with no category           | "unsafe" with no category           | image | 202    |
        | text that is neither safe nor a code | text that is neither safe nor a code | image | 202    |
        | "unsafe" with no category           | "unsafe S1"                         | image | 451    |
        | "unsafe" with no category           | "safe"                              | image | 202    |
        | "unsafe" with no category           | "unsafe" with no category           | video | 202    |

    Scenario: A CSAM signal in a garbled verdict always blocks, on either pass
      Given the screen is the groq backend
      And groq answers a malformed verdict that carries the CSAM code
      When alice submits an image job
      Then the response status is 451 and the CSAM path runs
      And the verdict never passes on retry

    Scenario: An empty results array from the url backend reads as not flagged, as on chat
      Given the screen is the url backend
      And it answers 200 with {"results": []}
      When alice submits an image job
      Then the response status is 202
      # OPEN (docs/media-api.md, video rulings, open question 6): chat does not retry this today.

    Scenario Outline: No verdict at all is still an outage and fails closed
      Given the screen <answer>
      When alice submits an image job
      Then the response status is 503 with "content screening unavailable"

      Examples:
        | answer                                                     |
        | is the groq backend and groq answers an empty message      |
        | is the url backend and answers 200 with {"status": "ok"}   |
        | is the url backend and answers 200 with an empty body      |

  Rule: output is not screened in this phase (X3, founder ruling 2)

    Scenario Outline: A delivered file goes to the caller without an output screen
      Given alice's <kind> job is ready
      When she fetches the content
      Then no image classifier, frame sampler or audio transcriber is called
      And the bytes stream to her as the station delivered them

      Examples:
        | kind  |
        | image |
        | video |

    Scenario: No configuration is needed for an output screen
      Given no image screen is configured anywhere
      Then image and video jobs work on declared stations once the switches are on

    Scenario: The settle does not wait on any screen
      When a ready job's first fetch completes
      Then it settles at once with no screening step in between

    Scenario: The broker states the policy plainly to callers
      When a caller reads the media API documentation
      Then it says the prompt is screened and the output is not screened by RogerAI
      And it says the station's upstream may apply its own filter

  Rule: the caller is told where the words and the result go (Z7)

    Scenario Outline: The submit response carries the disclosure
      When alice submits a <kind> job to <station>
      Then the 202 body has a disclosure that says <goes_to>
      And it says the station keeps the result for 24 hours
      And it says RogerAI does not screen the result

      Examples:
        | kind  | station                                    | goes_to                                                     |
        | image | a curated house station on OpenRouter      | the prompt and result go to the station operator and OpenRouter |
        | video | a curated house station on OpenRouter      | the prompt and result go to the station operator and OpenRouter |
        | image | a third-party station that is not curated  | the prompt and result go to the station operator             |

    Scenario: The disclosure never names a node id, address or upstream key
      When alice submits any media job
      Then the disclosure names the provider only by its public name

    Scenario: The disclosure is on the idempotent replay too
      Given alice submitted with Idempotency-Key "k1"
      When she replays it with "k1"
      Then the 200 body carries the same disclosure

    Scenario: The API docs carry the same disclosure
      When a caller reads the media API documentation
      Then it says where the prompt and result go, the 24 hour station retention, and that RogerAI cannot enforce deletion on a third-party machine

  Rule: station error text is screened (X4)

    Scenario: A station error message is screened like chat and voice error text
      Given the station fails a job with error text
      Then the error text passes the text screen before anything derived from it is shown
      And the job status carries only a reason code, never the text itself

    Scenario: Flagged station error text is withheld
      Given the station's error text is flagged
      Then the job is failed with station_error
      And no part of that text appears in any response or log line

  Rule: a person can report a media result (X5)

    Scenario Outline: /report accepts a media job id
      Given alice's <kind> job is ready
      When alice posts to "/report" with category "abuse" and request_id set to the job id
      Then the report is recorded with that job id and the job's station
      And the response does not reveal the station's node id or address

      Examples:
        | kind  |
        | image |
        | video |

    Scenario: A csam report on a media job is recorded, not an auto-ban
      When alice reports her job with category "csam"
      Then the report is recorded as evidence for review
      And it does not ban the station by itself, as with any csam report today

    Scenario: Without the legal ruling, a report keeps no media bytes
      When alice reports her job with category "abuse"
      Then the broker records the report and the job id
      And no media bytes are fetched or written by the broker

  # The freeze-and-preserve path below is a PROPOSAL awaiting legal sign-off (Z7 OPEN).
  # It is not part of the approval and is not built until legal rules on it.
  @open
  Rule: a CSAM report freezes and preserves the reported file (Z7 OPEN, legal)

    Scenario: A CSAM report freezes the file at the station
      Given alice's video job is ready and the station keeps the file until 24 hours after ready
      When alice reports it with category "csam"
      Then the station is told to keep the file for 1 year
      And the job's content is no longer served to anyone

    Scenario: The broker pulls exactly one copy into the encrypted evidence store
      When alice reports her image job with category "csam"
      Then the broker fetches the reported files once from the station
      And writes them encrypted into the existing evidence store, by reference, not inline in a database row
      And records the station, its owner, the node, the model, the job id and each sha256

    Scenario: The preserved copy must match the signed hash
      Given the station serves bytes whose sha256 differs from its signed receipt
      When the broker pulls the evidence copy
      Then the mismatch is recorded with what the station served
      And the station's node receives a strike

    Scenario: A station that cannot be reached for the evidence copy
      Given the station is offline when the report arrives
      Then the broker retries the pull for 24 hours
      And the freeze instruction is delivered when the station comes back

    Scenario: A report in any other category never pulls media
      When alice reports her job with category "quality"
      Then no evidence copy is pulled and no freeze is sent

    Scenario: A report naming someone else's job pulls nothing
      When bob reports alice's job id with category "csam"
      Then the report is recorded without a job link
      And no evidence copy is pulled for alice's job

    Scenario: Evidence is the only media the broker keeps
      Given a CSAM evidence copy exists
      Then it is readable only through the existing access-controlled evidence path
      And it is deleted at the end of the legal retention period

    Scenario: A report naming another account's job id records no job link
      When bob reports alice's job id
      Then the report is recorded without linking alice's job or revealing that it exists

    Scenario: A report does not change money
      When alice reports a settled job
      Then her balance and the station's earnings are unchanged
