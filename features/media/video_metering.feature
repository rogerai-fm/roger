# Media API: the video money contract. @money @media @video
#
# v3.4, approved by the founder 2026-12-09 (docs/media-api.md v3.4, 2026-12-09). v3.5 (2026-12-12,
# phase V0): the measured duration is the stts sum rounded down to the millisecond; the grant credit
# caps are M10's daily_credit_cap and monthly_credit_cap; a curated clip settles under C1; a grant's
# price_per_second prices a video job (P22). Fixtures use acme/ model ids.
#
# A video is metered per second (founder ruling 2026-12-09) with a per-clip minimum (ruling 6: the
# economics must hold for house stations whose upstream bills a flat price per clip). The hold is
# placed at submit and belongs to the job; the charge is the broker's own measurement of the file as
# it streams through (media_delivery.feature, video_results.feature), never the station's claim.
# A video job has exactly one file, so "the file settles" and "the job settles" are the same event.
#
# Ground truth (checked on origin/main e6904543c):
#   internal/protocol/protocol.go     Cost()/CostWith2: units x price / 1e6, the per-1M arithmetic.
#   cmd/rogerai-broker/audio.go       resolvePricing, clampSettleCost, holdUnderCap, ReleaseHoldFor,
#                                     settleRequest, monthlyCapCheckCap. Note audioRelayCore prices from
#                                     pricing.in; media prices from the active OUTPUT price (P3).
#   cmd/rogerai-broker/holdsweep.go   releaseStaleHoldsSweepOnce with defaultHoldTTL 10 min: the sweep
#                                     that, unguarded, released a 20 min video hold early.
#   internal/store/postgres.go        Finalize (adds back the held amount it is PASSED, never checks
#                                     the hold row), SettleEdge (reads the held amount from the row it
#                                     deletes). Media settles the SettleEdge way (M6).
#   cmd/rogerai-broker/pricesafety.go the 100-per-1M ceiling for non-search offers (not applied to media, M5).
#   cmd/rogerai-broker/grant.go       grant caps count tokens and answer 429 today; M10 adds credits.
#   features/money/cost_precision.feature  the ledger keeps the UNROUNDED cost; no round6 on cost.
#
# DECISIONS PINNED BY THIS SPEC (docs/media-api.md v3.3):
#   M1  per clip: charge = max(min_per_clip, price_per_second x billable seconds).
#   M2  hold = max(min_per_clip, price x requested seconds). The charge never exceeds the hold.
#   M3  billable seconds = requested seconds if measured >= requested - 0.5 s, else the measured
#       duration to the millisecond. Measured above requested bills requested. The measured
#       duration is R4's: the stts sample sum, rounded down to the whole millisecond (2026-12-12).
#   M4  max_price (total credits) is enforced by the broker before dispatch: hold above it is 402.
#       Default when omitted: 10.00 credits per video job.
#   M5  registration ceilings for video: at most 2.00 credits per second (2,000,000 per 1M) and at
#       most 20.00 credits min_per_clip.
#   M6  the hold belongs to the job. The generic orphan-hold sweep skips it. Only the job state
#       machine releases or settles it, by compare-and-set on the job state, reading the held amount
#       from the hold row it deletes. A missing hold row moves no money.
#   Z1  the file settles on its first FULL, SEQUENTIAL delivery (a GET without Range that streams the
#       whole file, hashes it against the receipt and measures it). Range requests are allowed only
#       after settle; before settle they are 409 with a hint to fetch the whole file first. Clients
#       that play video (AVPlayer) download the whole file first, then play it locally. Ranges after
#       settle count against the daily fetch bytes (D5), not the 5-fetch limit.
#       Verify pass for a file not yet delivered: at 1 h, 3 h and 6 h after ready. Exactly one broker
#       instance runs a given try, claimed on the job row. If every try fails, the file is written off
#       (not charged, station unpaid) and, as the job's only file, the job becomes failed.
#       A failed fetch (transport) never fails the job by itself. A file found unusable (content)
#       is written off at once.
#       No X-RogerAI-Cost or X-RogerAI-Balance header on content responses: settlement happens after
#       the body. The job status response carries `cost` and `settled_files` once known.
#   M8  every failure before settle refunds in full and pays the station nothing.
#   M9  free offers and free windows are $0: no hold, no money rows, one $0 metering receipt.
#   M10 grants count spend in credits, chat and media together; a grant at its daily_credit_cap or
#       monthly_credit_cap is 429 for its bearer key (Z3 step 7) and gives no price when added.
#       A grant's own price_per_second prices a video job exactly, with no station minimum.
#       Seed credits cannot pay for media.
#   M11 fee, payout hold, reserve and monthly cap rules are unchanged.
#
# Audit findings resolved here: hold-sweep double refund (M6, regression with numbers), curated loss
# on short clips (per-clip minimum), clips slightly short of the request (M3), price ceilings and
# max_price (M4, M5), round6 contradiction (dropped: cost_precision wins), cost headers that could not
# be sent after the body (moved to status, Z1), Range fetches that never settled (Z1), settlement on a
# single 30-second window (three verify tries, Z1), double verify across instances (row claim, Z1),
# grant cap status (429), seed-funded media (M10).
#
# OPEN: the status `cost` field renders the exact ledger value as a plain decimal string. If a header
# is ever added to the STATUS response, it uses fmtCostHeader (6 significant figures).

@money @media @video @metering
Feature: A video costs its billable seconds, with a per-clip floor, held by its job and settled once

  Background:
    Given a consumer "alice" with a funded wallet of 10.00 credits
    And the video switch is on
    And a declared video station "@house" for "acme/video-1" at 720p, max_seconds 10, 140000 credits per 1,000,000 seconds, min_per_clip 0.50

  Rule: the hold is the most a job can cost (M1, M2)

    Scenario Outline: The hold is max(min_per_clip, price x requested seconds)
      Given the station's price is <price> per 1,000,000 seconds and min_per_clip <min>
      When alice submits a job for <seconds> seconds
      Then the hold is <hold> credits

      Examples:
        | price   | min  | seconds | hold     |
        | 140000  | 0.50 | 1       | 0.50     |
        | 140000  | 0.50 | 3       | 0.50     |
        | 140000  | 0.50 | 4       | 0.56     |
        | 140000  | 0.50 | 5       | 0.70     |
        | 140000  | 0.50 | 10      | 1.40     |
        | 80000   | 0    | 5       | 0.40     |
        | 80000   | 0    | 10      | 0.80     |
        | 250000  | 1.00 | 3       | 1.00     |
        | 250000  | 1.00 | 4       | 1.00     |
        | 250000  | 1.00 | 10      | 2.50     |
        | 123457  | 0    | 7       | 0.864199 |
        | 1       | 0    | 1       | 0.000001 |

    Scenario: The price is the active output price, never the input price
      Given the station's registration carried price_in 999999
      When alice submits a 5 second job
      Then price_in was forced to 0 at registration
      And the hold is 0.70

    Scenario: A wallet that cannot cover the hold is refused before any job exists
      Given alice's balance is 0.69
      When she submits a 5 second job
      Then the response status is 402
      And no job and no hold exist

    Scenario: A wallet that exactly covers the hold is accepted
      Given alice's balance is 0.70
      When she submits a 5 second job
      Then the response status is 202 and her available balance is 0

    Scenario: The monthly cap counts the hold
      Given alice's monthly cap leaves 0.60 of room
      When she submits a 5 second job
      Then the response status is 402 and no hold is placed

    Scenario: A price window covering submit sets the price for the whole job
      Given the station has a window at 70000 per 1,000,000 seconds covering now and ending in 1 minute
      When alice submits a 10 second job that renders for 9 minutes
      Then the hold is 0.70
      And the charge uses 70000 even though the window ended while it ran

  Rule: the charge is the broker's measured seconds, capped by the request (M1, M3)

    Scenario Outline: Billable seconds and the charge
      Given alice's job asked for <requested> seconds
      When the delivered file measures <measured_ms> milliseconds
      Then the billable seconds are <billable>
      And the charge is <charge> credits

      Examples:
        | requested | measured_ms | billable | charge      |
        | 5         | 5041        | 5        | 0.70        |
        | 5         | 5000        | 5        | 0.70        |
        | 5         | 4960        | 5        | 0.70        |
        | 5         | 4500        | 5        | 0.70        |
        | 5         | 4499        | 4.499    | 0.62986     |
        | 5         | 3000        | 3        | 0.50        |
        | 5         | 5800        | 5        | 0.70        |
        | 5         | 6000        | 5        | 0.70        |
        | 10        | 10900       | 10       | 1.40        |
        | 10        | 9499        | 9.499    | 1.32986     |
        | 1         | 1000        | 1        | 0.50        |
        | 1         | 500         | 1        | 0.50        |
        | 1         | 499         | 0.499    | 0.50        |

    Scenario Outline: Millisecond precision with no floor
      Given the station's price is 123457 per 1,000,000 seconds and min_per_clip 0
      And alice's job asked for 7 seconds
      When the delivered file measures <measured_ms> milliseconds
      Then the ledger records <measured_ms> milliseconds billed as <billable_ms>
      And the ledger cost is exactly <ledger>
      And the job status field cost reads "<ledger>"

      Examples:
        | measured_ms | billable_ms | ledger      |
        | 7000        | 7000        | 0.864199    |
        | 6500        | 7000        | 0.864199    |
        | 4321        | 4321        | 0.533457697 |

    Scenario: The measured duration is the sample sum rounded down to the millisecond
      Given the video track has 121 samples of 512 at timescale 12288 (5041.667 ms)
      And mvhd says 5042 ms
      Then the measured duration is 5041 ms, the figure the ledger records and bills from

    Scenario: The cost is never rounded before the ledger
      Given the station's price is 123457 per 1,000,000 seconds and min_per_clip 0
      When a 7 second job delivers 4321 milliseconds
      Then the wallet is debited 0.533457697, not 0.533458

    Scenario: The station's claimed duration never sets the bill
      Given the station's receipt claims 10 seconds
      And the file it delivers measures 3000 milliseconds on a 5 second job
      Then the charge is 0.50
      And the claim is ignored without a strike

    Scenario: A station claiming less than it delivered is still billed on the measurement
      Given the station's receipt claims 1 second
      And the file measures 5000 milliseconds on a 5 second job
      Then the charge is 0.70

    Scenario: A measured count is never a recount strike
      When any video job settles
      Then no recount over-report or void strike is recorded against the station

    Scenario: The charge never exceeds the hold
      Given a 5 second job held 0.70
      When the station's price rises to 2000000 before delivery
      Then the charge is at most 0.70

  Rule: max_price is enforced by the broker (M4)

    Scenario Outline: The hold is checked against max_price before dispatch
      Given the station's price is 2000000 per 1,000,000 seconds and min_per_clip 0
      When alice submits a <seconds> second job with max_price <max>
      Then the response status is <status>

      Examples:
        | seconds | max       | status |
        | 5       | 10.00     | 202    |
        | 5       | 9.999999  | 402    |
        | 6       | 12.00     | 202    |
        | 6       | 11.99     | 402    |
        | 1       | 0         | 402    |
        | 1       | -1        | 400    |
        | 1       | "two"     | 400    |

    Scenario Outline: The default max_price is 10.00 per video job
      Given the station's price is 2000000 per 1,000,000 seconds and min_per_clip 0
      When alice submits a <seconds> second job with no max_price
      Then the response status is <status>

      Examples:
        | seconds | status |
        | 5       | 202    |
        | 6       | 402    |

    Scenario: The 402 says the hold and the limit, never the station
      When a submit is refused for max_price
      Then the body names the hold and the max_price
      And it names no station or node

  Rule: registration ceilings for video (M5)

    Scenario Outline: Price and minimum ceilings
      When a video station registers with price <price> per 1,000,000 seconds and min_per_clip <min>
      Then the offer is <result>

      Examples:
        | price    | min       | result   |
        | 2000000  | 20.00     | accepted |
        | 2000001  | 0         | refused  |
        | 0        | 20.000001 | refused  |
        | -1       | 0         | refused  |
        | 0        | -0.01     | refused  |
        | NaN      | 0         | refused  |
        | 140000   | 0.50      | accepted |

    Scenario: The chat ceiling does not apply to video
      When a video station registers at 140000 per 1,000,000 seconds
      Then the 100-per-1M non-search ceiling does not refuse it

  Rule: the hold belongs to the job (M6)

    Scenario: The orphan-hold sweep never touches a media job's hold
      Given the hold TTL is 10 minutes
      And alice's job has been running for 12 minutes with a hold of 0.70
      When the orphan-hold sweep runs
      Then the job's hold is still 0.70

    Scenario: The double refund regression, with numbers
      Given a declared video station for "acme/long-video" with max_seconds 60, 100000 per 1,000,000 seconds, min_per_clip 0
      And alice's balance is 10.00
      When she submits a 60 second job and the hold is 6.00
      And the orphan-hold sweep runs at minutes 10, 11, 12 and 13
      And the station delivers a file measuring 30000 milliseconds at minute 14
      And alice fetches it in full
      Then the charge is 3.00
      And alice's balance is exactly 7.00
      And the hold was released exactly once

    Scenario: The same regression on the verify-pass path
      Given the same 60 second job held 6.00 and the sweep ran at minutes 10 to 13
      And the file measuring 30000 milliseconds was ready at minute 14
      When alice never fetches it and the 1 h verify try succeeds
      Then alice's balance is exactly 7.00
      And the hold was released exactly once

    Scenario: A settle with no hold row moves no money
      Given a job whose hold row no longer exists
      When the job's first full delivery completes
      Then no credit is added and no debit is made
      And an alert is raised for the missing hold

    Scenario: Deadline and settle race, one wins
      Given a running job at its run deadline
      When the deadline release and the station's report happen at the same instant
      Then exactly one of them takes effect
      And the job ends either failed and refunded, or ready and later settled, never both

    Scenario: Two first full deliveries racing settle once
      Given a ready job not yet fetched
      When alice fetches it in full from two devices at the same instant
      Then the job settles exactly once

    Scenario: A full delivery racing a verify try settles once
      Given a ready job not yet fetched at 10:59:59
      When alice's full fetch and the 11:00 verify try complete at the same instant
      Then the job settles exactly once

    Scenario: Settle reads the held amount from the hold row, not from the job record
      Given the job record says hold 0.70 and the hold row says 0.70
      When the job settles at 0.50
      Then 0.20 is returned to alice, read from the hold row it deleted

  Rule: when money moves (Z1)

    Scenario: The first full, sequential delivery settles the file and the job
      Given alice's 5 second job is ready
      When she fetches the content without a Range header and the stream completes
      Then the job settles at the measured charge
      And her status read shows cost 0.70 and settled_files 1

    Scenario: The content response carries no cost or balance header
      Given alice's 5 second job is ready
      When she fetches the content in full
      Then the response has no X-RogerAI-Cost header
      And it has no X-RogerAI-Balance header

    Scenario: The status shows no cost before settle
      Given alice's job is ready and not yet fetched
      When she reads the status
      Then cost is absent and settled_files is 0

    Scenario: Later full fetches are free
      Given alice's job has settled at 0.70
      When she fetches it in full again
      Then her balance does not change

    Scenario Outline: A Range request before settle is 409 with a hint
      Given alice's job is ready and not settled
      When she fetches the content with Range "<range>"
      Then the response status is 409
      And the body says to fetch the whole file first
      And no bytes are streamed and the job does not settle

      Examples:
        | range             |
        | bytes=0-          |
        | bytes=0-1048575   |
        | bytes=1048576-    |
        | bytes=-500        |

    Scenario: A Range request after settle is served and is not a new charge
      Given alice's job has settled at 0.70
      When she fetches the content with Range "bytes=0-1048575"
      Then the response status is 206
      And her balance does not change

    Scenario: Range fetches after settle count bytes, not fetches
      Given alice's job has settled after 1 full fetch
      When she makes 20 Range fetches of 1 MiB each
      Then all are served
      And her daily fetch byte count rose by 20 MiB
      And the file's full-fetch count is still 1

    Scenario: A player is expected to download the whole file first
      Given alice's app plays the video with a player that uses Range requests
      When the job is ready and not settled
      Then the app first fetches the whole file without Range
      And only then plays it from local storage

    Scenario: A fetch that breaks off midway does not settle
      Given alice's job is ready
      When her fetch disconnects after half the file
      Then the job has not settled and the hold is still 0.70
      And the job is still ready

    Scenario: The station being offline at fetch time does not fail the job
      Given alice's job is ready
      When she fetches while the station is offline
      Then the response status is 503 with Retry-After
      And the job is still ready and the hold is still 0.70

    Scenario: A first full fetch that finds the file unusable writes it off
      Given alice's job is ready
      When her full fetch finds the file unusable while streaming
      Then the stream is aborted
      And the file is written off, the job is failed with unusable_file
      And the hold is released in full and the station earns nothing

  Rule: the verify pass, three tries, one runner (Z1)

    Scenario: Not fetched within an hour, the 1 h verify try settles
      Given alice's job became ready at 10:00 and she has not fetched it
      When it is 11:00 and the station is online
      Then the broker streams the file once from the station, measures it and discards it
      And the job settles at the measured charge

    Scenario: A full fetch at 10:59 settles and no verify try runs
      Given alice's job became ready at 10:00
      When she fetches it in full at 10:59
      Then no verify try runs at 11:00

    Scenario Outline: The verify schedule
      Given alice's job became ready at 10:00 and she never fetches it
      And the station is reachable only at <reachable>
      Then the job <outcome>

      Examples:
        | reachable          | outcome                                              |
        | 11:00              | settles at the 11:00 try                              |
        | 13:00              | settles at the 13:00 try                              |
        | 16:00              | settles at the 16:00 try                              |
        | 12:00 only         | fails with station_gone at 16:00, refunded in full    |
        | never              | fails with station_gone at 16:00, refunded in full    |

    Scenario: A full fetch between verify tries settles normally
      Given alice's job became ready at 10:00 and the 11:00 try found the station offline
      When she fetches it in full at 12:00
      Then the job settles and no try runs at 13:00 or 16:00

    Scenario: Exactly one broker instance runs a verify try
      Given three broker instances
      When the 11:00 verify try is due for alice's job
      Then exactly one instance claims it on the job row
      And the station streams the file exactly once

    Scenario: A crashed verify runner releases its claim for the next try
      Given instance A claimed the 11:00 try and crashed mid-stream
      Then the job did not settle at 11:00
      And the 13:00 try is claimed by any live instance

    Scenario: The verify pass finds an unusable file
      When a verify try finds the file unusable
      Then the file is written off and the job is failed with unusable_file
      And alice is refunded in full and the station is unpaid

    Scenario: The verify pass stores nothing
      When a verify try runs
      Then no media bytes are written to any broker disk, store or bus

    Scenario: A job written off at 16:00 serves no content
      Given the job failed with station_gone at 16:00
      When alice fetches the content at 17:00
      Then the response status is 404

  Rule: free is exactly zero (M9)

    Scenario: A free offer moves no money
      Given the station's price is 0 and min_per_clip 0
      When alice's 5 second job is fetched in full
      Then no hold was placed and no money rows were written
      And one $0 metering receipt exists
      And the job status field cost reads "0"

    Scenario: A free window at submit moves no money
      Given a free window covers the moment alice submits
      When her job is fetched after the window ends
      Then the charge is 0

    Scenario: A minimum on an otherwise free price is still charged
      Given the station's price is 0 and min_per_clip 0.25
      When alice's job is fetched in full
      Then the charge is 0.25

    Scenario: A negative price that reached the market never mints credit
      Given the station's active price is -140000 per 1,000,000 seconds
      When alice's job is fetched in full
      Then her balance does not rise and the station earns nothing

  Rule: every failure before settle refunds in full (M8)

    Scenario Outline: Failure paths release the whole hold
      Given alice's 5 second job held 0.70
      When <failure>
      Then her balance is 10.00 and the station earns nothing

      Examples:
        | failure                                                        |
        | the queue deadline passes                                      |
        | the run deadline passes                                        |
        | the station reports an error                                   |
        | the station's node is banned while it runs                     |
        | the video switch is turned off while the job is queued         |
        | the first full fetch finds the file unusable                   |
        | the file's sha256 does not match the signed receipt            |
        | every verify try at 1 h, 3 h and 6 h finds the station gone    |
        | alice cancels while queued                                     |

    Scenario: A refund is released once even when two failures race
      When the run deadline and a station error arrive at the same instant
      Then the hold is released exactly once

    Scenario: A late report after a refund never charges
      Given the job failed and was refunded
      When the station reports a file
      Then the report is refused and no money moves

  Rule: grants, seed credits, fees and caps (M10, M11)

    Scenario Outline: A grant key's daily credit cap is checked at submit and answers 429
      Given alice's grant "g1" has a daily_credit_cap of 1.00 and has spent <spent> today
      When "g1" submits a <seconds> second job
      Then the response status is <status>

      Examples:
        | spent | seconds | status |
        | 0     | 5       | 202    |
        | 0.30  | 5       | 202    |
        | 0.31  | 5       | 429    |
        | 0     | 10      | 429    |

    Scenario: A grant with room is charged in credits, not tokens
      Given grant "g1" has spent 0.20 of 1.00 credits
      When "g1"'s 5 second job settles at 0.70
      Then "g1" has spent 0.90 credits
      And no token counter changed

    Scenario: Seed credits cannot pay for video
      Given alice's only balance is 5.00 seed credits
      When she submits a video job
      Then the response status is 402 and the body says seed credits do not cover media

    Scenario: Mixed balances use paid credits only
      Given alice has 5.00 seed credits and 1.00 paid credits
      When she submits a 5 second job
      Then the hold of 0.70 comes from paid credits

    Scenario: The platform fee splits the charge like every modality
      When a video job settles at 0.70
      Then the station's share and the platform's share follow the same fee rule as chat

    Scenario: A curated video station settles under C1, with no markup
      Given a curated video station posting 0.16 per second with a minimum of 0.6 per file over a declared upstream list of 0.14 and floor of 0.5
      When a clip billed at 5 seconds settles
      Then the charge is 0.80, the operator receives 0.72 and the network keeps 0.08
      And no 1.10x markup or 50/50 fee pool applies
      # The worked formula and its other rows are in curated_media.feature (C1).

  Rule: a grant's own price per second prices a video job (M10, P22)

    Background:
      Given media registrations are on
      And olive owns "@house" and made a grant "club" at 0.05 per second
      And alice added the "club" secret to her account

    Scenario: The grant's price holds and charges exactly, with no station minimum
      When alice submits a 3 second job on "@house"
      Then the hold is 0.15, not the station minimum of 0.50
      And the job names the grant "club"

    Scenario Outline: The charge is the grant price times the billable seconds
      Given alice's 5 second job on "@house" was held 0.25 at the grant's price
      When the delivered file measures <measured_ms> milliseconds
      Then the charge is <charge>
      And the grant "club" shows <charge> credits spent today

      Examples:
        | measured_ms | charge  |
        | 5000        | 0.25    |
        | 4500        | 0.25    |
        | 3000        | 0.15    |

    Scenario: A grant with only an image price leaves the station's video price
      Given olive made a grant "pics" at 0.004 per megapixel and alice added it
      And alice removed "club"
      When alice submits a 5 second job on "@house"
      Then the hold is 0.70, the station's price

    Scenario: A grant at its daily credit cap gives no price
      Given "club" has a daily_credit_cap of 0.25 and has spent 0.25 today
      When alice submits a 5 second job on "@house"
      Then the hold is 0.70, the station's price, and the job names no grant

  # Money fixes before media goes on (founder approved 2026-12-13; docs/media-api.md "Money and
  # store fixes before media goes on"). Covered by media_money_fixes_test.go; not wired as
  # scenarios yet.
  Rule: money fixes before media goes on (2026-12-13)

    Scenario: The signed receipt carries the amount charged and the station share
      Given the station's price is 0.05 per second and min_per_clip 0.15
      When alice's 5 second job is fetched in full
      Then the clip's receipt reads charged 0.25 and station_share 0.225
      And the broker signature covers both amounts

    Scenario: A grant's credit cap counts open holds before anything settles
      Given "club" prices video at 0.02 per second with a daily_credit_cap of 0.15
      And alice's first 5 second job holds 0.10 at the grant's price and has not settled
      When alice submits another 5 second job
      Then the hold is 0.25, the station's price and minimum, and the job names no grant

    Scenario: A free job's one $0 receipt names the job and what was delivered
      Given the station's price is 0 and min_per_clip 0
      When alice's 5 second job is fetched in full
      Then one receipt names the job, unit "second" and 5000 units, charged 0 and station_share 0
      And it shows in alice's metering at cost 0

    Scenario: The station's share follows the broker's platform fee, as chat's does
      Given the broker's platform fee is set to 20%
      When alice's 5 second job settles at 0.25
      Then the station earns 0.20

    Scenario: A slow station's verify pass keeps its claim, so two brokers never burn two tries
      Given the job is ready, unfetched, and its station sends slowly
      And broker A starts the 17:00 verify try
      When broker B runs its sweep 11 minutes later, and again 3 hours later
      Then B does not read the file while A's claim holds
      And when A's claim has lapsed and B took it over, only one try is counted

    Scenario: A submit whose station owner cannot be read is refused before any hold
      Given reading the owner of the video station fails
      When alice submits a 5 second job
      Then the response status is 503 and no hold was placed

  # Second review fixes A (2026-12-13; docs/media-api.md "Second review fixes A"). Covered by
  # media_review2a_test.go in cmd/rogerai-broker; not wired as scenarios yet.
  Rule: second review fixes A (2026-12-13)

    Scenario: A clip whose measured length cannot be written is not billed the seconds asked
      Given writing the measured milliseconds of alice's clip fails every time
      When alice fully fetches the clip
      Then the clip is not settled and nothing is charged yet

    Scenario: A clip that was never measured is never billed
      Given alice's clip is delivered with no measured milliseconds
      Then nothing is charged for it

    Scenario: A job with no recorded tier fails closed
      Given alice's video job has no recorded resolution
      When alice fully fetches the clip
      Then the clip is unusable and nothing is charged

    Scenario: The next grant prices the clip when the cheapest is at its cap
      Given alice added grant "cheap" at 0.01 per second with a daily credit cap of 0.01
      And alice added grant "next" at 0.02 per second with no cap
      When alice submits a 5 second job
      Then the hold is 0.10 and the job names grant "next"
      And the tier choice compares the hold at grant "next"

  Rule: the ledger names the unit

    Scenario: The ledger row carries the unit, the milliseconds and the shape
      When a 5 second 16:9 720p silent job settles on a 4960 ms file
      Then the ledger row has unit "second", 4960 measured milliseconds and 5000 billed milliseconds
      And it records aspect "16:9", resolution "720p" and audio false

    Scenario: The usage view lists video by seconds, not tokens
      When alice reads her usage by model
      Then video rows show seconds and credits, and no token counts
