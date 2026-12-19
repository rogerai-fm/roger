# Media generation: exposure controls. Who may serve media, who may use it, how much, and the off switches.
#
# v3.4, approved by the founder 2026-12-09. Contract: docs/media-api.md v3.4 (decisions F1-F5, Z3).
#
# Founder ruling 4, as amended 2026-12-09: whether a model serves media is declared by its operator,
# deliberately, when sharing the model, with media pricing separate from token pricing (media-api.md
# section S, node_share.feature). Founder ruling 2026-12-09 on exposure: admins can switch media off on
# any model at any time, and any provider may share a model with media (or text and media) without
# being on an allowlist. This file holds the broker-side exposure controls: a kill switch per
# modality, an admin per-model off switch, an optional consumer allowlist, a daily media spend cap,
# and fail-closed behavior.
#
# Because output is not screened (founder ruling 2) and content rules come later (ruling 3), early
# exposure is held by these controls: media off on first deploy (F5), any model can be switched off
# at once (F1), and the consumer allowlist decides who may submit.
#
# Ground truth (read 2026-12-09 on origin/main e6904543c):
#   cmd/rogerai-broker/recourse.go   requireAdmin: X-Roger-Admin broker key compared in constant
#                                    time, or the configured super-admin GitHub session; "admin
#                                    surface disabled" 403 when neither is configured; credentialed
#                                    CORS preflight answered before the gate (adminUnhold)
#   cmd/rogerai-broker/sharedstore.go  the shared (Valkey) store every broker instance reads, the
#                                    home of cross-instance state
#   cmd/rogerai-broker/monthlycap.go monthlyCapState / monthlyCapCheck (open holds count toward
#                                    the cap inside the hold transaction)
#   cmd/rogerai-broker/grant.go      grant caps answer 429 when exceeded (lines 123-129)
#   cmd/rogerai-broker/tunnel.go     register(): per-offer validation after the signature check
#   cmd/rogerai-broker/main.go       admin routes (/admin/unhold, /admin/live ...)
#
# DECISIONS PINNED BY THIS SPEC (await founder approval):
#   F1  admin per-model media switch (off switch). An admin can switch media off for any model id,
#       for image, video or both, at any time, and back on. Default: no model switched off. Exact,
#       case-sensitive full model id. While off: new submits for that model 503 "media is paused for
#       this model" with no hold; its queued jobs fail "media_disabled" with a full refund; running
#       jobs finish and deliver; status and content keep working; its media offers are delisted
#       within 5 seconds; stations may still register it but get no jobs; its text offers are
#       untouched. Every change is in the admin audit log.
#   F2  kill switch per modality (image, video). Off: new submits 503 with no hold; queued jobs of
#       that modality fail with reason "media_disabled" and a full refund. Running jobs finish and
#       deliver. Status and content fetches keep working.
#   F3  optional consumer allowlist. On: only listed accounts may submit (403, no hold).
#   F4  per-account daily media spend cap, default 20.00 credits, counted with open holds; over:
#       429 before any hold. In addition to the monthly cap.
#   F5  defaults: both modality kill switches off (media off), consumer allowlist on and empty, no
#       model switched off. Any signed-in owner may declare media. Media is dark on first deploy.
#   Z3  canonical submit check order (this file pins steps 5, 6, 7 and 11; the job files pin the
#       rest): 1 body 413/400, 2 auth 401, 3 Idempotency-Key, 4 rate limit 429, 5 media switch 503
#       (modality kill switch, or the per-model switch; the modality reason wins when both are off),
#       6 consumer allowlist 403, 7 grant scope 403 and grant media credit cap 429, 8 station
#       resolution 503 (self-dealing 403), 9 prompt screen 451/503, 10 job concurrency 429,
#       11 daily media cap 429, 12 price 402, 13 hold then 202. None of 1 to 12 places a hold.
#   Z4  a queued job ended by any switch-off (modality or per-model) fails with reason "media_disabled".
#
# TERMS USED IN THESE STEPS (shared with image_jobs, video_jobs and media_moderation):
#   "the image switch is on"  image generation is allowed. "the image switch is off" it is paused.
#   The same for "the video switch". Error text when off: "image generation is paused" /
#   "video generation is paused".
#   "media is switched off for model M" the admin per-model switch (F1) is off for M, for the
#   modality in question. Error text: "media is paused for this model".
#
# PINNED HERE (detail the design doc leaves to the spec):
#   - the admin surface is GET/POST /admin/media, behind requireAdmin, every change logged.
#   - a change is in force at every broker instance within 5 seconds, with no restart.
#   - shared store unreachable: media is treated as off (fail closed), chat is untouched.
#
# OPEN (needs a founder ruling):
#   OPEN-17 the daily cap is one broker-wide value this phase (admin-settable). Per-account
#           overrides are not specced.
#   OPEN-1  (design doc question 1) who may change these controls: this spec allows exactly the
#           existing admin gate (broker key or super-admin session).

@media @flags @security
Feature: Media is dark until the switches are on, any model can be switched off, and every exposure has a limit

  Background:
    Given a consumer "@ana" with a funded wallet of 100.00 credits
    And the house account "@house" owns an image station offering "qwen/qwen-image-3" declared with --media image, sizes "1024x1024", at 7000 per 1,000,000 megapixels and a minimum of 0.03 per image
    And "@house" owns a video station offering "alibaba/wan-3.0" declared with --media video, "720p", max_seconds 10, at 140000 per 1,000,000 seconds and a minimum of 0.30 per clip

  Rule: media ships dark (F5)

    Scenario: A freshly deployed broker has media off everywhere
      Given a broker that has never had its media settings changed
      Then the image switch and the video switch are off
      And the consumer allowlist is on and empty
      And no model is switched off
      And the daily media cap is 20.00 credits

    Scenario Outline: On a dark broker every media submit is refused before any hold
      Given a broker that has never had its media settings changed
      When "@ana" sends POST <route> for model "<model>"
      Then the response status is 503
      And the error says <text>
      And no hold is placed and no station is called

      Examples:
        | route                   | model             | text                        |
        | /v1/images/generations  | qwen/qwen-image-3 | image generation is paused  |
        | /v1/videos              | alibaba/wan-3.0   | video generation is paused  |

    Scenario Outline: A dark broker still accepts declared media registrations from any signed-in owner
      Given a broker that has never had its media settings changed
      When <owner> registers a declared image offer
      Then the registration is accepted
      And the offer is listed with its media prices only once the image switch is on

      Examples:
        | owner                          |
        | "@house"                       |
        | a signed-in owner "@acme"      |

    Scenario: A dark broker serves chat, voice and search exactly as before
      Given a broker that has never had its media settings changed
      Then chat, tts, stt and search requests behave byte-for-byte as on a broker built before media

  Rule: the admin surface (F1-F4 controls)

    Scenario Outline: Only an admin can read or change the media settings
      When <caller> sends <method> /admin/media
      Then the response status is <status>
      And the media settings are unchanged

      Examples:
        | caller                                       | method | status |
        | an anonymous caller                          | GET    | 403    |
        | an anonymous caller                          | POST   | 403    |
        | a signed-in consumer                         | POST   | 403    |
        | a station owner                              | POST   | 403    |
        | the house account's owner session            | POST   | 403    |
        | a caller with a wrong X-Roger-Admin key      | POST   | 403    |
        | a caller with an empty X-Roger-Admin header  | POST   | 403    |
        | a grant key                                  | POST   | 403    |
      # requireAdmin answers 403 for every non-admin; the status never says which part failed.

    Scenario Outline: An admin can change the media settings
      When an admin with <credential> sends POST /admin/media to <change>
      Then the response status is 200
      And the change is in force

      Examples:
        | credential                         | change                                    |
        | the X-Roger-Admin broker key       | turn the image switch on                  |
        | the super-admin GitHub session     | turn the video switch off                 |
        | the X-Roger-Admin broker key       | add "@ana" to the consumer allowlist      |
        | the X-Roger-Admin broker key       | turn the consumer allowlist off           |
        | the X-Roger-Admin broker key       | switch media off for model "qwen/qwen-image-3" |
        | the super-admin GitHub session     | switch video off for model "alibaba/wan-3.0"   |
        | the X-Roger-Admin broker key       | switch media back on for model "qwen/qwen-image-3" |
        | the X-Roger-Admin broker key       | set the daily media cap to 5.00           |

    Scenario: Who may serve media is not an admin setting
      When an admin sends POST /admin/media to limit media serving to the owner "@house"
      Then the response status is 400
      And the error says any signed-in owner may declare media when sharing
      And the media settings are unchanged

    Scenario: With no admin configured, the media settings cannot be changed at all
      Given a broker with neither BROKER_PRIVATE_KEY nor ADMIN_GITHUB_ID configured
      When anyone sends POST /admin/media
      Then the response status is 403 and says the admin surface is disabled
      And media stays at its dark defaults

    Scenario: A browser preflight is answered but grants nothing
      When a browser sends OPTIONS /admin/media from the admin portal origin
      Then the preflight is answered
      And the following POST is still gated by requireAdmin

    Scenario: The admin key is compared in constant time
      Then the X-Roger-Admin comparison for /admin/media uses the same constant-time check as /admin/unhold

    Scenario: GET /admin/media shows the full state to an admin
      Given the image switch is on, "@ana" is on the consumer allowlist and image is switched off for model "qwen/qwen-image-3"
      When an admin sends GET /admin/media
      Then the response lists both switch states, the consumer allowlist's state and members, the daily cap and every model switched off with its modalities

    Scenario Outline: Malformed changes are refused and change nothing
      When an admin sends POST /admin/media with <body>
      Then the response status is 400
      And the media settings are unchanged

      Examples:
        | body                                                    |
        | a switch for modality "chat"                            |
        | a switch for modality "Image"                           |
        | a switch for modality ""                                |
        | an allowlist member that is empty                       |
        | an allowlist member of 257 characters                   |
        | an allowlist member containing a newline                |
        | a per-model switch with an empty model id               |
        | a per-model switch with a model id of 257 characters    |
        | a per-model switch with a model id containing a newline |
        | a per-model switch for modality "chat"                  |
        | a daily cap of -1                                       |
        | a daily cap of NaN                                      |
        | a daily cap of Infinity                                 |
        | a daily cap of "20"                                     |
        | an unknown action                                       |
        | a body over 64 KiB                                      |
        | malformed JSON                                          |

    Scenario Outline: Every change is logged with who made it
      When an admin sends POST /admin/media to <change>
      Then an audit entry records the admin identity, the time, the setting, the old value and the new value
      And the entry contains no admin key, session token or cookie

      Examples:
        | change                                  |
        | turn the video switch off               |
        | remove "@ana" from the consumer allowlist |
        | switch media off for model "qwen/qwen-image-3" |
        | set the daily media cap to 5.00         |

    Scenario: A refused change is logged as refused
      When a non-admin sends POST /admin/media to turn the image switch on
      Then an audit entry records a refused media settings change with the caller's account or address
      And no setting changes

  Rule: the kill switch per modality (F2, Z3 step 5)

    Background:
      Given the consumer allowlist is off

    Scenario Outline: A modality that is switched off refuses new submits with no hold
      Given the <modality> switch is off and the <other> switch is on
      When "@ana" submits a <modality> job
      Then the response status is 503 with a Retry-After header
      And the error says <modality> generation is paused
      And no hold is placed and no station is called

      Examples:
        | modality | other |
        | image    | video |
        | video    | image |

    Scenario Outline: The other modality keeps working
      Given the <off> switch is off and the <on> switch is on
      When "@ana" submits a <on> job
      Then the response status is 202

      Examples:
        | off   | on    |
        | image | video |
        | video | image |

    Scenario: Switching off lets running jobs finish and keeps status and content working
      Given the image switch is on and "@ana" has an image job running and another ready
      When an admin turns the image switch off
      Then the running job finishes, becomes ready and settles normally
      And "@ana" can read both jobs' status and fetch both jobs' files

    Scenario Outline: Switching off fails still-queued jobs of that modality with a full refund (Z4)
      Given the <modality> switch is on and "@ana" has a <modality> job queued, not yet dispatched, with a hold of <hold>
      When an admin turns the <modality> switch off
      Then the job becomes failed with reason "media_disabled"
      And its hold of <hold> is released in full
      And no station receives it

      Examples:
        | modality | hold |
        | image    | 0.03 |
        | video    | 1.40 |

    Scenario: Switching one modality off leaves the other modality's queued jobs alone
      Given both switches are on and "@ana" has a video job queued
      When an admin turns the image switch off
      Then the video job is still queued and is dispatched normally

    Scenario: A paused modality answers the same for every model id
      Given the image switch is off
      When "@ana" submits image jobs for "qwen/qwen-image-3" and for a model no station offers
      Then both responses are byte-identical 503 "image generation is paused"
      # The switch is checked before station resolution (Z3 step 5 before step 8), so it reveals
      # nothing about which models have declared stations.

    Scenario: The switch never touches chat, voice or search
      Given both switches are off
      Then chat, tts, stt and search requests are served exactly as before
      And a chat request for "google/gemini-3.1-flash-image" is served by its text offer as before

    Scenario: Switching on takes effect at every instance within 5 seconds, without a restart
      Given three broker instances sharing one store and the image switch off
      When an admin turns the image switch on at instance 1
      Then within 5 seconds an image submit at instance 2 or 3 is accepted
      And no instance was restarted

    Scenario: Switching off takes effect at every instance within 5 seconds
      Given three broker instances sharing one store and the image switch on
      When an admin turns the image switch off at instance 3
      Then within 5 seconds an image submit at any instance is refused with 503
      And no hold is placed for the refused submit

    Scenario: Switching off then on again is the same as never switching off
      Given the image switch was turned off and then on again
      When "@ana" submits an image job
      Then the response status is 202

    Scenario: A switch-off does not wait on a stuck station
      Given the video switch is on and "@ana" has a video job queued whose station never polls
      When an admin turns the video switch off
      Then the job fails with reason "media_disabled" at once, not at the queue deadline

  Rule: the optional consumer allowlist (F3, Z3 step 6)

    Background:
      Given the image switch is on

    Scenario Outline: With the allowlist on, only listed accounts may submit
      Given the consumer allowlist is on with members "@ana"
      When <caller> submits an image job for "qwen/qwen-image-3"
      Then the response status is <status>

      Examples:
        | caller                                   | status |
        | "@ana"                                   | 202    |
        | "@bo", signed in but not listed          | 403    |
        | an anonymous caller                      | 401    |
        | a grant key whose owner is "@ana"        | 202    |
        | a grant key whose owner is "@bo"         | 403    |
        | a revoked grant key whose owner is "@ana" | 401   |

    Scenario: A refused caller gets no hold and a plain reason
      Given the consumer allowlist is on with members "@ana"
      When "@bo" submits an image job
      Then no hold is placed and no station is called
      And the error says media generation is limited to invited accounts

    Scenario: With the allowlist off, any signed-in account may submit
      Given the consumer allowlist is off
      When "@bo" submits an image job for "qwen/qwen-image-3"
      Then the response status is 202

    Scenario: Anonymous callers never get media, allowlist or not
      Given the consumer allowlist is off
      When an anonymous caller submits an image job
      Then the response status is 401
      And no hold is placed

    Scenario: Removing an account stops its new jobs but not its existing ones
      Given the consumer allowlist is on and "@ana" has a running job and a ready job
      When an admin removes "@ana" from the consumer allowlist
      Then "@ana"'s new submits are refused with 403
      And the running job finishes and settles, and both jobs stay readable and fetchable

    Scenario: The allowlist matches the account, not a display name
      Given the consumer allowlist is on with members "@ana"
      When a different account renames itself to "@ana"
      Then that account is still refused

    Scenario: A paused modality answers before the allowlist, so it reveals nothing about membership
      Given the image switch is off and the consumer allowlist is on with members "@ana"
      When "@bo" submits an image job
      Then the response status is 503, not 403

  Rule: grants at submit (Z3 step 7)

    Background:
      Given the image switch is on and the consumer allowlist is off

    Scenario: A grant key scoped to other models is refused before station resolution
      Given "@ana" has a grant key "g1" allowing only model "grok-4.5"
      When the holder of "g1" submits an image job for "qwen/qwen-image-3"
      Then the response status is 403
      And no hold is placed

    Scenario Outline: A grant's media credit cap answers 429, as grant caps do today
      Given "@ana" has a grant key "g2" with a media credit cap of 1.00 and <spent> spent or held today
      When the holder of "g2" submits an image job whose hold would be <hold>
      Then the response status is <status>

      Examples:
        | spent | hold | status |
        | 0     | 0.03 | 202    |
        | 0.97  | 0.03 | 202    |
        | 0.98  | 0.03 | 429    |
        | 1.00  | 0.03 | 429    |

    Scenario: The consumer allowlist is checked before the grant scope
      Given the consumer allowlist is on with members "@ana" only
      And "@bo" has a grant key "g3" allowing only model "grok-4.5"
      When the holder of "g3" submits an image job for "qwen/qwen-image-3"
      Then the response status is 403 with the allowlist reason, not the grant reason

  Rule: the admin per-model media switch (F1, Z3 step 5)

    Background:
      Given both switches are on and the consumer allowlist is off
      And "@acme" owns a station offering "google/gemini-3.1-flash-image" as a chat offer and a declared image offer

    Scenario Outline: A model switched off refuses new submits with no hold
      Given media is switched off for model "<model>" for <scope>
      When "@ana" sends POST <route> for model "<model>"
      Then the response status is 503 with a Retry-After header
      And the error says media is paused for this model
      And no hold is placed and no station is called

      Examples:
        | model             | scope           | route                  |
        | qwen/qwen-image-3 | image           | /v1/images/generations |
        | qwen/qwen-image-3 | image and video | /v1/images/generations |
        | alibaba/wan-3.0   | video           | /v1/videos             |

    Scenario: Switching off one modality of a model leaves its other modality open
      Given "@house" also offers "alibaba/wan-3.0" as a declared image offer at 1024x1024
      And media is switched off for model "alibaba/wan-3.0" for video only
      When "@ana" submits an image job for "alibaba/wan-3.0"
      Then the response status is 202

    Scenario: Other models keep working
      Given media is switched off for model "qwen/qwen-image-3" for image
      When "@ana" submits an image job for "google/gemini-3.1-flash-image"
      Then the response status is 202

    Scenario: Matching is on the exact full model id
      Given media is switched off for model "qwen/qwen-image-3" for image
      When "@ana" submits image jobs for "Qwen/Qwen-Image-3" and for "qwen/qwen-image-3:free"
      Then neither is refused by the per-model switch
      # Each is then answered by the later steps as for any model id (no declared station is 503 at step 8).

    Scenario: Switching a model off fails its still-queued jobs with a full refund (Z4)
      Given "@ana" has an image job for "qwen/qwen-image-3" queued, not yet dispatched, with a hold of 0.03
      And "@ana" has an image job for "google/gemini-3.1-flash-image" queued
      When an admin switches media off for model "qwen/qwen-image-3"
      Then the "qwen/qwen-image-3" job becomes failed with reason "media_disabled"
      And its hold of 0.03 is released in full and no station receives it
      And the "google/gemini-3.1-flash-image" job is still queued and is dispatched normally

    Scenario: Switching a model off lets its running jobs finish and keeps status and content working
      Given "@ana" has an image job for "qwen/qwen-image-3" running and another ready
      When an admin switches media off for model "qwen/qwen-image-3"
      Then the running job finishes, becomes ready and settles normally
      And "@ana" can read both jobs' status and fetch both jobs' files

    Scenario: A model switched off is delisted within 5 seconds and listed again when switched on
      Given "qwen/qwen-image-3" is listed under GET /v1/models?modality=image and on /market
      When an admin switches media off for model "qwen/qwen-image-3"
      Then within 5 seconds it is listed under neither
      When an admin switches media back on for model "qwen/qwen-image-3"
      Then within 5 seconds it is listed under both again with its declared media prices

    Scenario: Stations may still register a switched-off model but get no jobs for it
      Given media is switched off for model "qwen/qwen-image-3" for image
      When "@acme" registers a declared image offer for "qwen/qwen-image-3"
      Then the registration is accepted and the declaration is kept
      And no job for "qwen/qwen-image-3" is dispatched to it while the model is switched off

    Scenario: A model's text offers are never touched by its media switch
      Given media is switched off for model "google/gemini-3.1-flash-image" for image and video
      When "@ana" sends a chat request for "google/gemini-3.1-flash-image"
      Then it is served by "@acme"'s chat offer exactly as before
      And the chat offer stays listed under GET /v1/models

    Scenario: The modality reason wins when both switches are off
      Given the image switch is off and media is switched off for model "qwen/qwen-image-3" for image
      When "@ana" submits an image job for "qwen/qwen-image-3"
      Then the response status is 503 and the error says image generation is paused

    Scenario: A model switched off answers before the consumer allowlist
      Given the consumer allowlist is on with members "@ana"
      And media is switched off for model "qwen/qwen-image-3" for image
      When "@bo" submits an image job for "qwen/qwen-image-3"
      Then the response status is 503, not 403

    Scenario: Switching a model off takes effect at every instance within 5 seconds
      Given three broker instances sharing one store
      When an admin switches media off for model "qwen/qwen-image-3" at instance 1
      Then within 5 seconds an image submit for "qwen/qwen-image-3" at instance 2 or 3 is refused with 503
      And no instance was restarted

    Scenario: Switching a model off and on again is the same as never switching it off
      Given media was switched off for model "qwen/qwen-image-3" and then back on
      When "@ana" submits an image job for "qwen/qwen-image-3"
      Then the response status is 202

    Scenario: Any operator may serve media without an allowlist
      Given a signed-in owner "@acme" who has never been named in any media setting
      When "@acme" shares "black-forest-labs/flux-2-pro" with --media image and media pricing
      Then the registration is accepted
      And with the image switch on the offer is listed and receives jobs

  Rule: the daily media spend cap (F4, Z3 step 11)

    Background:
      Given both switches are on and the consumer allowlist is off

    Scenario Outline: The cap counts today's settled media spend plus open media holds
      Given the daily media cap is 20.00
      And "@ana" has settled media spend of <settled> and open media holds of <held> today (UTC)
      When "@ana" submits a media job whose hold would be <hold>
      Then the submit is <result>

      Examples:
        | settled | held  | hold  | result                         |
        | 0       | 0     | 0.70  | accepted                       |
        | 19.00   | 0.30  | 0.70  | accepted                       |
        | 19.00   | 0.31  | 0.70  | refused with 429 and no hold   |
        | 20.00   | 0     | 0.01  | refused with 429 and no hold   |
        | 0       | 0     | 20.00 | accepted                       |
        | 0       | 0     | 20.01 | refused with 429 and no hold   |
        | 10.00   | 10.00 | 0     | accepted                       |

    Scenario: Image and video share one daily cap
      Given the daily media cap is 20.00
      And "@ana" has 19.50 of settled image spend today
      When "@ana" submits a video job whose hold would be 0.70
      Then the submit is refused with 429

    Scenario: A released hold no longer counts
      Given the daily media cap is 20.00
      And "@ana" had a 5.00 video hold today that was released in full after a failure
      And 15.00 of other settled media spend today
      When "@ana" submits a media job whose hold would be 4.00
      Then the submit is accepted

    Scenario: Settlement below the hold frees the difference for the rest of the day
      Given the daily media cap is 20.00
      And "@ana" had a 10.00 hold today that settled at 4.00
      When "@ana" submits a media job whose hold would be 16.00
      Then the submit is accepted

    Scenario: The day is the UTC day
      Given the daily media cap is 20.00
      And "@ana" reached the cap at 23:59 UTC
      When "@ana" submits a media job at 00:00 UTC the next day
      Then the submit is accepted

    Scenario: A hold that spans midnight counts on the day it was placed
      Given the daily media cap is 20.00
      And "@ana" placed a 15.00 video hold at 23:55 UTC that settles at 00:05 UTC at 15.00
      Then the 15.00 counts toward the day it was placed and not toward the next day

    Scenario: Free media jobs count nothing toward the cap
      Given a free image station and "@ana" at the cap
      When "@ana" submits an image job to the free station
      Then the submit is accepted

    Scenario: Concurrent submits cannot jointly break the cap
      Given the daily media cap is 20.00 and "@ana" has 19.00 of settled media spend today
      When "@ana" submits two media jobs at the same moment, each with a hold of 0.70
      Then exactly one is accepted and the other is refused with 429

    Scenario: The daily cap and the monthly cap both apply, and the stricter wins
      Given the daily media cap is 20.00
      And "@ana" has a monthly cap with 0.50 left this month
      When "@ana" submits a media job whose hold would be 0.70
      Then the submit is refused by the monthly cap exactly as a chat request would be

    Scenario: The cap counts media only
      Given the daily media cap is 20.00
      And "@ana" spent 50.00 on chat today
      When "@ana" submits a media job whose hold would be 0.70
      Then the submit is accepted

    Scenario: Grant keys count toward their owner's daily cap
      Given the daily media cap is 20.00 and "@ana" has 19.50 of settled media spend today
      When a grant key owned by "@ana" submits a media job whose hold would be 0.70
      Then the submit is refused with 429

    Scenario: The daily cap is checked after the job concurrency limit
      Given the daily media cap is 20.00 and "@ana" has 20.00 of settled media spend today
      And "@ana" already has 4 image jobs queued or running
      When "@ana" submits another image job
      Then the response status is 429 for the job limit, not the daily cap
      # Z3 step 10 (job concurrency) comes before step 11 (daily cap); both are 429 with different reasons.

    Scenario: Changing the cap applies to the next submit
      Given "@ana" has 6.00 of settled media spend today
      When an admin sets the daily media cap to 5.00
      Then "@ana"'s next media submit is refused with 429
      And "@ana"'s running and ready jobs are unaffected

  Rule: the owner may raise their own daily cap after a paid top-up (F4a, founder ruling 2026-12-09)
    # A raise applies 24 hours after the owner asks; a lower, and any admin change, applies at
    # once (founder ruling 2026-12-10). A raise up to the broker default applies at once; only the
    # part above the default waits (founder ruling 2026-12-10, Q2). A raise that comes due after
    # its paid top-up was refunded or charged back is dropped.

    Background:
      Given both switches are on and the consumer allowlist is off
      And the broker default daily media cap is 20.00

    Scenario: An account that never set its cap reads the default
      When "@ana" sends GET /v1/media/cap
      Then the response says daily_cap 20.00, source "default", self_raise_ceiling 100.00

    Scenario Outline: Raising needs a paid top-up and stays at or under 100.00
      Given "@ana" <history>
      When "@ana" sets her daily media cap to <cap>
      Then the response status is <status>
      And her daily media cap 24 hours later is <after>

      Examples:
        | history                                              | cap    | status | after  |
        | has made one Stripe top-up of 5.00                   | 50.00  | 202    | 50.00  |
        | has made one Apple in-app top-up of 4.99             | 100.00 | 202    | 100.00 |
        | has made one Stripe top-up of 5.00                   | 100.01 | 403    | 20.00  |
        | has only seed credit                                 | 21.00  | 403    | 20.00  |
        | has only grant credit                                | 21.00  | 403    | 20.00  |
        | has only credit an admin added                       | 21.00  | 403    | 20.00  |
        | has never topped up                                  | 20.00  | 200    | 20.00  |

    Scenario Outline: Lowering is always allowed, paid or not
      Given "@ana" has never topped up
      When "@ana" sets her daily media cap to <cap>
      Then the response status is 200
      And her daily media cap is <cap>

      Examples:
        | cap   |
        | 0.00  |
        | 5.00  |
        | 19.99 |

    Scenario Outline: Malformed cap values are refused and change nothing
      Given "@ana" has made one Stripe top-up of 5.00
      When "@ana" sends POST /v1/media/cap with <body>
      Then the response status is 400
      And her daily media cap is 20.00

      Examples:
        | body                       |
        | a daily_cap of -1          |
        | a daily_cap of NaN         |
        | a daily_cap of Infinity    |
        | a daily_cap of "50"        |
        | no daily_cap field         |
        | malformed JSON             |
        | a body over 64 KiB         |

    Scenario Outline: Only the account itself may change its cap
      When <caller> tries to set "@ana"'s daily media cap to 50.00
      Then the response status is <status>
      And "@ana"'s daily media cap is 20.00

      Examples:
        | caller                                   | status |
        | an anonymous caller                      | 401    |
        | a grant key owned by "@ana"              | 403    |
        | a frequency code                         | 401    |
        | a signed request from "@bo"              | 202    |
      # "@bo" changes "@bo"'s own cap; the request carries no account to name, so it can never reach "@ana"'s.

    Scenario: A raise takes effect 24 hours after it is asked
      Given "@ana" has made one Stripe top-up of 5.00 and has 20.00 of settled media spend today
      When "@ana" sets her daily media cap to 30.00
      Then the response status is 202
      And the response names a pending daily_cap 30.00 applying 24 hours from now
      And her next media submit whose hold would be 0.70 is refused with 429
      When 24 hours pass
      Then her next media submit whose hold would be 0.70 is accepted
      And an audit entry records that the raise to 30.00 applied

    Scenario: A lower applies at once and cancels a pending raise
      Given "@ana" has made one Stripe top-up of 5.00
      And "@ana" asked to raise her daily media cap to 80.00
      When "@ana" sets her daily media cap to 5.00
      Then the response status is 200
      And her daily media cap is 5.00
      And her daily media cap 24 hours later is 5.00

    Scenario: A new raise restarts the 24 hours
      Given "@ana" has made one Stripe top-up of 5.00
      And "@ana" asked to raise her daily media cap to 40.00 23 hours ago
      When "@ana" sets her daily media cap to 60.00
      Then the response status is 202
      And the response names a pending daily_cap 60.00 applying 24 hours from now

    Scenario: An admin change applies at once and drops a pending raise
      Given "@ana" has made one Stripe top-up of 5.00
      And "@ana" asked to raise her daily media cap to 90.00
      When an admin sets "@ana"'s daily media cap to 250.00 through /admin/media
      Then "@ana"'s daily media cap is 250.00 with source "admin"
      And her daily media cap 24 hours later is 250.00

    Scenario: The owner can read a pending raise
      Given "@ana" has made one Stripe top-up of 5.00
      And "@ana" asked to raise her daily media cap to 70.00
      When "@ana" sends GET /v1/media/cap
      Then the response says daily_cap 20.00, source "default", self_raise_ceiling 100.00
      And the response names a pending daily_cap 70.00 applying 24 hours from now

    Scenario: A lower cap takes effect on the next submit and running jobs are unaffected
      Given "@ana" has 6.00 of settled media spend today and a running image job
      When "@ana" sets her daily media cap to 5.00
      Then her next media submit is refused with 429
      And her running job finishes and delivers

    Scenario: An admin may set any account's cap above the self-raise ceiling
      When an admin sets "@ana"'s daily media cap to 250.00 through /admin/media
      Then "@ana"'s daily media cap is 250.00 with source "admin"
      And "@ana" may lower it but may not raise it above 250.00 herself

    Scenario: A raise back up to the default applies at once
      Given "@ana" set her daily media cap to 5.00
      When "@ana" sets her daily media cap to 20.00
      Then the response status is 200
      And her daily media cap is 20.00

    Scenario: A raise past the default applies up to the default at once and waits for the rest
      Given "@ana" has made one Stripe top-up of 5.00
      And "@ana" set her daily media cap to 5.00
      When "@ana" sets her daily media cap to 50.00
      Then the response status is 202
      And her daily media cap is 20.00
      And the response names a pending daily_cap 50.00 applying 24 hours from now
      And her daily media cap 24 hours later is 50.00

    Scenario: A raise whose paid top-up was charged back is dropped when it comes due
      Given "@ana" has made one Stripe top-up of 5.00
      And "@ana" asked to raise her daily media cap to 50.00
      And "@ana"'s Stripe top-up was charged back
      When 24 hours pass
      Then her daily media cap is 20.00
      And an audit entry records that the raise was dropped

    # Fix 3 of 2026-12-13 (docs/media-api.md): "paid" is a top-up that still stands.
    Scenario Outline: A refunded or charged-back top-up does not count as paid
      Given "@ana" has made one Stripe top-up of 5.00
      And "@ana"'s Stripe top-up was <reversed>
      When "@ana" sets her daily media cap to 50.00
      Then the response status is 403
      And her daily media cap 24 hours later is 20.00

      Examples:
        | reversed     |
        | refunded     |
        | charged back |

    Scenario: A cap set by the owner survives a change of the broker default
      Given "@ana" set her daily media cap to 40.00
      When an admin sets the broker default daily media cap to 5.00
      Then "@ana"'s daily media cap is still 40.00
      And an account that never set a cap reads 5.00

    Scenario: Every cap change is written to the audit log
      Given "@ana" has made one Stripe top-up of 5.00
      When "@ana" sets her daily media cap to 60.00
      Then an audit entry records "@ana", the old value 20.00, the new value 60.00 and the time
      And the entry contains no session token, cookie or signature

    Scenario: There is no paid unlock
      Then no route, product or price raises the daily media cap in exchange for payment

  Rule: the canonical check order for this file's steps (Z3)

    Scenario Outline: When several controls refuse at once, the earliest step answers
      Given <state>
      When "@bo" submits an image job for "qwen/qwen-image-3"
      Then the response status is <status> with the reason <reason>
      And no hold is placed

      Examples:
        | state                                                                                 | status | reason                                  |
        | the image switch is off and "@bo" is not on the consumer allowlist                    | 503    | image generation is paused              |
        | image is switched off for model "qwen/qwen-image-3" and "@bo" is not on the consumer allowlist | 503 | media is paused for this model |
        | the image switch is on and "@bo" is not on the consumer allowlist and is over the cap | 403    | limited to invited accounts             |
        | the image switch is on, the allowlist is off, and "@bo" is over the daily cap          | 429    | daily media spend limit reached         |

  Rule: the shared store is the source of truth, and its loss fails closed

    Scenario: With the shared store unreachable, media is off and chat is untouched
      Given both switches are on
      When the shared store becomes unreachable
      Then every media submit is refused with 503 and no hold
      And chat, tts, stt and search are served as they would be on that broker without media
      # A broker that cannot read the switches must never assume they are on.

    Scenario: A broker that cannot read the settings lists no media offer
      Given the shared store is unreachable
      When an anonymous GET /discover arrives
      Then no media offer is listed

    Scenario: With the shared store unreachable, media registrations are refused, text registrations are not
      Given the shared store is unreachable
      When "@house" registers a declared image offer and a chat offer from separate node identities
      Then the image registration is refused with 503
      And the chat registration is accepted as before

    Scenario: With the shared store unreachable, no per-model state is assumed
      Given the shared store is unreachable
      Then every media submit for any model is refused with 503 and no hold

    Scenario: Settings are not cached past the 5-second bound
      Given an instance read the image switch as on
      When an admin turns it off and 6 seconds pass
      Then that instance refuses new image submits
