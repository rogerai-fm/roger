# Media API: the image money contract.
#
# v3.4, approved by the founder 2026-12-09. Founder rulings 2026-12-09 (Miguel): images are metered
# per megapixel; fix the hold-sweep double refund; fix the economics so a house station does not
# lose money on small outputs; the broker does not host media, so money moves when a file has
# actually been streamed through the broker and measured. An image job is held for the most it
# could cost and settled FILE BY FILE on what the broker itself measured, on the same wallet,
# ledger, fee and payout rules as chat, voice and search. Only the unit, the per-file minimum
# and the per-file settle are new.
#
# Ground truth (origin/main e6904543c):
#   cmd/rogerai-broker/audio.go audioRelayCore: resolvePricing, unit hold via holdUnderCap,
#     ReleaseHoldFor on every early return, settleRequest, the $0 metering receipt on the free
#     path.
#   cmd/rogerai-broker/pricesafety.go: clampSettleCost (NaN, Inf, negative -> 0, capped at the
#     hold); maxPriceOutCeiling 100 per 1M (the token ceiling that would refuse every real media
#     price) and the search precedent maxSearchPricePer1K.
#   cmd/rogerai-broker/holdsweep.go: defaultHoldTTL 10 min, releaseStaleHoldsSweepOnce ->
#     ReleaseStaleHolds. internal/store/postgres.go: Finalize (credits back held - cost, then
#     DELETEs pending_holds and ignores sql.ErrNoRows: the double refund), SettleEdge (DELETE ...
#     RETURNING amount: settles from the hold row it consumes; no row, no money), HoldForCapped
#     (monthly cap counts open holds), realEarnShareTx (seed credits draw first).
#   cmd/rogerai-broker/monthlycap.go: the monthly cap refusal is 402.
#   cmd/rogerai-broker/grant.go: grant caps count tokens today and refuse with 429.
#   features/money/cost_precision.feature: the ledger keeps the unrounded cost (no round6).
#   features/search/relay_metering.feature, features/curated/curated_pricing.feature.
#
# ARITHMETIC (P2, M1, M2, M3)
#   MP(file)        = pixels / 1,000,000 (exact)
#   unit price      = price per 1,000,000 megapixels / 1,000,000 (credits per MP)
#   per-file amount = max(min_per_image, unit price x MP)
#   hold            = n x per-file amount at the requested size
#   file charge     = per-file amount at min(measured pixels, requested pixels) for a usable,
#                     first-of-its-sha256 file; 0 for a duplicate, an unusable file or a
#                     written-off file
#   job charge      = sum of file charges, never above the hold
#   Every number below was checked with exact fractions. The Background station charges
#   10000 credits per 1,000,000 MP (0.01 per MP) with a minimum of 0.005 per image, so the
#   minimum decides every image under 0.5 MP (500,000 pixels). Since 1 MP became 1,000,000
#   pixels (founder ruling 2026-12-09), the examples use decimal sizes (1000x1000 is 1 MP,
#   4000x4000 is 16 MP) so the money stays round; 1792x2400 is a real upstream size.
#
# DECISIONS PINNED BY THIS SPEC (docs/media-api.md v3.4):
#   P2  1 MP = 1,000,000 pixels (founder ruling 2026-12-09); the ledger records the exact pixel count.
#   P3  price stored per 1,000,000 MP; price_in forced to 0; the active output price is charged.
#   M1  per-file amount = max(min_per_image, unit price x billable MP).
#   M2  hold = sum over requested files at the requested size. The charge never exceeds it.
#   M3  billable pixels = min(measured, requested), measured from the file header.
#   M4  max_price is enforced by the broker: a hold above it is 402 before dispatch. Default
#       2.00 credits per image job when omitted.
#   M5  registration ceilings: at most 1.00 credit per MP (1,000,000 per 1M MP) and at most
#       1.00 minimum per image. The 100-per-1M token ceiling does not apply to media.
#   M6  the hold belongs to the job: the orphan-hold sweep skips it, only the job state machine
#       moves it, by compare-and-set, and every settle takes its amount from the hold row. No
#       hold row, no money moves.
#   M8  a job that fails refunds its hold in full; the station is paid nothing for it.
#   M9  free offers and free windows are $0: no hold, no money rows, one $0 receipt.
#   M10 grants count media in credits, not tokens (a grant media credit cap refuses with 429, as
#       grant.go does). Seed credits cannot pay for media.
#   M11 fee, payout hold, reserve and monthly cap rules are unchanged.
#   Z1  each FILE settles on its first full, sequential, non-Range delivery (hashed against the
#       receipt and measured). Files not delivered get a verify pass at 1 h, 3 h and 6 h after
#       ready, run by exactly one broker instance (claimed on the job row). A file still
#       unreachable after the third try is written off: never charged, the station unpaid for
#       it. The job is settled when every file is settled, verified, unusable or written off;
#       then whatever is left of the hold is returned, once. The job fails only if no file was
#       ever delivered or verified. A failed fetch never fails the job by itself. Cost appears on
#       the status response, never as a header on a content response.
#   R5  two files with the same sha256 in one job: both deliverable, the second billed 0.
#   R6  a file whose aspect ratio is more than 2% off the requested size's is unusable
#       (image_results.feature), so never charged.
#
# OPEN: the per-file minimum is not windowed. A priced time-of-use window changes the unit
#       price only; a free window zeroes the whole charge, minimum included. Confirm.
# OPEN: billing is from the header, not decoded pixels (the audit's money #5 and security M4).
#       The broker does not decode (output is not screened, and a decoder is attack surface). A
#       header that lies is capped at the requested size (and R6 bounds its shape), so the
#       charge never exceeds what the caller agreed to; a tiny image under a big header bills as
#       big. Kept as an accepted risk; reopen if stations abuse it.
# OPEN: the grant field that caps media credits (grants have token caps today). Named here
#       "media credit cap" until the grants spec names it.
# OPEN: a verify-pass claim held by a broker instance that stops is taken over at the next
#       scheduled try (or by a sweep 15 minutes after the claim); the 15 minutes is new here.
#
# Step definitions come AFTER approval, RED first.

@money @media @image @metering
Feature: An image job is held at its most, settled file by file on measured delivery, and owned by its job

  Background:
    Given the image switch is on
    And a consumer "alice" with a funded wallet of 10.00 credits
    And a declared media station "@acme" on air for "qwen/qwen-image-3" with sizes "256x256,512x512,1000x496,1000x504,1000x520,1000x1000,1600x1000,1792x2400,2000x2000,4000x4000" at 10000 credits per 1,000,000 megapixels and a minimum of 0.005 per image

  Rule: the per-file amount is the larger of the minimum and the megapixel price (P2, M1)

    Scenario Outline: One image, delivered at the requested size
      When alice asks for one image of size "<size>"
      And alice fully fetches the delivered <size> PNG
      Then the cost is <cost> credits
      And the ledger row records unit "megapixel" and <pixels> pixels

      Examples:
        | size      | pixels   | cost     |
        | 256x256   | 65536    | 0.005    |
        | 512x512   | 262144   | 0.005    |
        | 1000x496  | 496000   | 0.005    |
        | 1000x504  | 504000   | 0.00504  |
        | 1000x520  | 520000   | 0.0052   |
        | 1000x1000 | 1000000  | 0.01     |
        | 1600x1000 | 1600000  | 0.016    |
        | 1792x2400 | 4300800  | 0.043008 |
        | 2000x2000 | 4000000  | 0.04     |
        | 4000x4000 | 16000000 | 0.16     |

    Scenario Outline: The megapixel arithmetic is exact at any price (no minimum)
      Given the station's price is <price> credits per 1,000,000 megapixels with a minimum of 0
      When alice asks for one image of size "<size>"
      And alice fully fetches the delivered <size> PNG
      Then the cost is <cost> credits

      Examples:
        | price   | size      | cost     |
        | 1       | 1000x1000 | 0.000001 |
        | 7       | 1000x1000 | 0.000007 |
        | 7       | 4000x4000 | 0.000112 |
        | 31250   | 1000x1000 | 0.03125  |
        | 31250   | 4000x4000 | 0.5      |
        | 40000   | 4000x4000 | 0.64     |
        | 1000000 | 1000x1000 | 1        |

    Scenario: The minimum protects a station whose upstream bills flat per image
      Given the station's upstream bills 0.03 per image whatever the size
      And the station's price is 10000 credits per 1,000,000 megapixels with a minimum of 0.03 per image
      When alice asks for one image of size "256x256"
      And alice fully fetches it
      Then the cost is 0.03 credits
      And the station is not underwater on the job

    Scenario: A minimum of 0 means the megapixel price alone
      Given the station's minimum is 0
      When alice asks for one image of size "256x256"
      And alice fully fetches it
      Then the cost is 0.00065536 credits

    Scenario: The prompt is never billed
      When alice asks for one image of size "1000x1000" with a 4000 character prompt
      And alice fully fetches it
      Then the cost is 0.01 credits
      And the ledger row records 0 input units

    Scenario: The ledger keeps the exact cost and the status shows it
      When alice asks for one image of size "1792x2400"
      And alice fully fetches it
      Then the ledger records the cost 0.043008 unrounded
      And the status shows cost 0.043008

  Rule: the hold is the most the job can cost (M2)

    Scenario Outline: Hold for n images at the requested size
      When alice asks for <n> images of size "<size>"
      Then the hold is <hold> credits
      And alice's spendable balance drops by <hold> at once

      Examples:
        | n | size      | hold        |
        | 1 | 256x256   | 0.005       |
        | 4 | 256x256   | 0.02        |
        | 1 | 1000x1000 | 0.01        |
        | 4 | 1000x1000 | 0.04        |
        | 3 | 1792x2400 | 0.129024    |
        | 4 | 4000x4000 | 0.64        |

    Scenario: The hold is shown in the 202
      When alice asks for 2 images of size "1600x1000"
      Then the 202 response says hold 0.032

    Scenario: A hold larger than the balance is refused before dispatch
      Given alice's balance is 0.03 credits
      When alice asks for 4 images of size "1000x1000"
      Then the response status is 402
      And no job is created
      And the station is never called

    Scenario: A hold equal to the balance is accepted
      Given alice's balance is 0.04 credits
      When alice asks for 4 images of size "1000x1000"
      Then the response status is 202

    Scenario: The price is locked when the hold is placed
      Given alice's job for one 1000x1000 image is queued
      When the station raises its price to 20000 credits per 1,000,000 megapixels
      And the job is finished and alice fully fetches the file
      Then the cost is 0.01 credits

  Rule: each file is charged on what was measured, capped at the request and the hold (M2, M3, R5, R6)

    Scenario: A smaller image than requested costs its own size
      When alice asks for one image of size "1000x1000"
      And the station delivers a 992x992 PNG and alice fully fetches it
      Then the cost is 0.00984064 credits
      And the ledger row records 984064 pixels

    Scenario: A much smaller image still costs the minimum
      When alice asks for one image of size "1000x1000"
      And the station delivers a 256x256 PNG and alice fully fetches it
      Then the cost is 0.005 credits

    Scenario: A larger image than requested costs the requested size
      When alice asks for one image of size "1000x1000"
      And the station delivers a 2000x2000 PNG and alice fully fetches it
      Then the cost is 0.01 credits
      And the ledger row records 1000000 pixels

    Scenario: A header claiming more pixels than requested cannot raise the bill (OPEN)
      When alice asks for one image of size "1000x1000"
      And the station delivers a file whose header says 4096x4096 and alice fully fetches it
      Then the cost is 0.01 credits

    Scenario Outline: A file of the wrong shape is unusable and never charged (R6)
      When alice asks for one image of size "1000x1000"
      And the station delivers a PNG whose header says <w>x<h> and alice fully fetches it
      Then the file is <result>
      And the cost is <cost> credits

      Examples:
        | w    | h    | result   | cost    |
        | 1019 | 1000 | usable   | 0.01    |
        | 1021 | 1000 | unusable | 0       |
        | 1000 | 981  | usable   | 0.00981 |
        | 1000 | 979  | unusable | 0       |
        | 1600 | 1000 | unusable | 0       |
        | 4096 | 1    | unusable | 0     |

    Scenario Outline: Some files unusable, charged only for the usable ones
      When alice asks for 4 images of size "1000x1000"
      And the station delivers <usable> usable and <unusable> unusable files and alice fully fetches them all
      Then the cost is <cost> credits
      And <refund> credits of the hold are returned when the job is settled

      Examples:
        | usable | unusable | cost | refund |
        | 4      | 0        | 0.04 | 0      |
        | 3      | 1        | 0.03 | 0.01   |
        | 1      | 3        | 0.01 | 0.03   |

    Scenario: Every delivered file unusable fails the job and refunds in full
      When alice asks for 2 images of size "1000x1000"
      And the station delivers 2 unusable files and alice fetches them
      Then the job is failed with reason "unusable_file"
      And alice's balance is 10.00 credits
      And the station earns nothing

    Scenario: Fewer files than requested are charged per file delivered
      When alice asks for 4 images of size "1000x1000"
      And the station's receipt lists 2 files and alice fully fetches them
      Then the cost is 0.02 credits
      And 0.02 of the hold is returned when the job is settled

    Scenario: Files beyond n are dropped and never charged
      When alice asks for 2 images of size "1000x1000"
      And the station's receipt lists 5 files
      Then the job lists only files 0 and 1
      And the cost after fully fetching them is 0.02 credits

    Scenario: A duplicate file is deliverable and billed 0 (R5)
      When alice asks for 4 images of size "1000x1000"
      And the station delivers 4 files with the same sha256
      Then the job lists 4 files
      And alice can fully fetch each of them
      And the cost after fetching all four is 0.01 credits
      And 0.03 of the hold is returned when the job is settled

    Scenario: Two duplicates and two distinct files
      When alice asks for 4 images of size "1000x1000"
      And the station delivers files A, A, B and C (by sha256)
      Then the cost after fully fetching all four is 0.03 credits

    Scenario: The first copy of a sha256 to settle is the one that is charged
      When alice asks for 2 images of size "1000x1000"
      And the station delivers files A and A (by sha256)
      And alice fully fetches file 1 before file 0
      Then file 1 is charged 0.01
      And file 0 is charged 0

    Scenario: The station's own unit claim never sets the bill
      Given the station's receipt claims 64 megapixels
      When alice asks for one image of size "1000x1000" and fully fetches it
      Then the cost is 0.01 credits
      And no recount strike is recorded against the station

    Scenario: The charge never exceeds the hold, whatever happens
      When alice asks for 1 image of size "1000x1000"
      And the hold is 0.01
      Then no sequence of fetches, Range reads or verify passes charges more than 0.01

  Rule: max_price and the default cap (M4)

    Scenario Outline: The broker refuses a hold above max_price
      When alice asks for 4 images of size "4000x4000" with max_price <max>
      Then the response status is <status>

      Examples:
        | max      | status |
        | 0.64     | 202    |
        | 0.65     | 202    |
        | 0.639999 | 402    |
        | 0.5      | 402    |
        | 0        | 402    |

    Scenario: A refused max_price says what the hold would have been
      When alice asks for 4 images of size "4000x4000" with max_price 0.5
      Then the error says the job would hold 0.64 credits
      And no hold is placed
      And the station is never called

    Scenario Outline: Without max_price the cap is 2.00 credits per image job
      Given the station's price is <price> credits per 1,000,000 megapixels with a minimum of 0
      When alice asks for 4 images of size "4000x4000" without max_price
      Then the response status is <status>

      Examples:
        | price | status |
        | 31250 | 202    |
        | 31251 | 402    |
        | 40000 | 402    |

    Scenario: A caller may raise the cap above the default
      Given the station's price is 40000 credits per 1,000,000 megapixels with a minimum of 0
      When alice asks for 4 images of size "4000x4000" with max_price 3.00
      Then the response status is 202
      And the hold is 2.56 credits

    Scenario: max_price is checked against the locked price, not a later one
      Given alice's job is accepted with max_price 0.04 and hold 0.04
      When the station raises its price before dispatch
      Then the job still costs at most 0.04

  Rule: registration ceilings for media prices (M5)

    Scenario Outline: The unit price ceiling is 1.00 credit per megapixel
      When a station registers an image offer at <price> credits per 1,000,000 megapixels
      Then the registration is <result>

      Examples:
        | price      | result   |
        | 0          | accepted |
        | 10000      | accepted |
        | 1000000    | accepted |
        | 1000000.01 | rejected |
        | 2500000    | rejected |
        | -1         | rejected |
        | NaN        | rejected |
        | Infinity   | rejected |

    Scenario Outline: The minimum ceiling is 1.00 credit per image
      When a station registers an image offer with a minimum of <min> per image
      Then the registration is <result>

      Examples:
        | min      | result   |
        | 0        | accepted |
        | 0.03     | accepted |
        | 1.00     | accepted |
        | 1.000001 | rejected |
        | -0.01    | rejected |
        | NaN      | rejected |

    Scenario: The token ceiling no longer refuses a real media price
      Given the token ceiling is 100 per 1,000,000 units
      When a station registers an image offer at 10000 credits per 1,000,000 megapixels
      Then the registration is accepted

    Scenario: A priced window above the ceiling is rejected like the base price
      When a station registers an image offer with a window priced at 2000000 credits per 1,000,000 megapixels
      Then the registration is rejected

    Scenario: The chat token ceiling is unchanged
      When a station registers a chat offer at 101 credits per 1,000,000 output tokens
      Then the registration is rejected

  Rule: the job owns its hold, so it is never refunded twice (M6)

    Scenario: Regression: a hold older than the sweep age is not swept from under a live job
      Given the hold sweep reclaims relay holds older than 10 minutes
      And alice asks for 4 images of size "1000x1000", holding 0.04
      And the job is ready at 4 minutes
      When alice first fully fetches the files at 30 minutes and 3 of the 4 are usable
      Then the hold was still in place at 30 minutes
      And the cost is 0.03 credits
      And the remaining 0.01 of the hold is returned exactly once
      And alice's balance is 9.97 credits
      # The defect this pins: with the generic sweep the hold went back at 10 minutes (balance
      # 10.00), then Finalize credited held - cost = 0.01 again, leaving alice at 10.01 and the
      # station paid 0.03 of money nobody paid in.

    Scenario: Regression: a hold still in place at the 6 hour verify try
      Given the hold sweep reclaims relay holds older than 10 minutes
      And alice asks for one image of size "1000x1000", holding 0.01
      And the job is ready and alice never fetches it
      And the station is unreachable at the 1 hour and 3 hour verify tries
      When the 6 hour verify try streams the file and it is usable
      Then the cost is 0.01 credits
      And alice's balance is 9.99 credits
      And no refund was ever issued for the job

    Scenario: The sweep skips holds tagged to a media job
      Given alice has an image job whose hold is 2 hours old
      When the orphan-hold sweep runs
      Then the job's hold is still in place

    Scenario: The sweep still reclaims an untagged relay hold
      Given a chat relay hold 11 minutes old from a killed process
      When the orphan-hold sweep runs
      Then that hold is reclaimed

    Scenario: Each file's settle takes its amount from the hold row
      Given alice's job for 4 images of size "1000x1000" holds 0.04
      When files 0 and 1 settle at 0.01 each
      Then the hold row holds 0.02
      And alice's balance is 9.96 credits
      And no refund has been issued yet

    Scenario: The last settle returns what is left of the hold, once
      Given alice's job for 4 images of size "1000x1000" holds 0.04
      And files 0, 1 and 2 settled at 0.01 each and file 3 was unusable
      When the job is settled
      Then exactly one hold row is deleted
      And 0.01 is returned to alice once
      And alice's balance is 9.97 credits

    Scenario: No hold row means no money moves
      Given alice's job's hold row is already gone
      When a file of the job tries to settle at 0.01
      Then alice's balance is unchanged
      And the station earns nothing
      And the event is logged as a settle without a hold

    Scenario: A failed job's late result never charges or refunds again
      Given alice's job holds 0.02 and failed at its run deadline, refunding 0.02
      When the station's files arrive and alice could fetch them
      Then the files are never offered
      And alice's balance is 10.00 credits
      And the station earns nothing

    Scenario: A fetch and a verify try of the same file settle it once
      Given alice's job for 1 image is ready
      When alice's full fetch of file 0 completes at the same moment the verify pass finishes reading file 0
      Then exactly one settle is written for file 0
      And the cost is 0.01 credits

    Scenario: Two full fetches completing at once settle once
      Given alice's job for 1 image is ready
      When alice completes two full fetches of file 0 at the same moment on two broker instances
      Then exactly one settle is written
      And the cost is 0.01 credits

    Scenario: A redelivered settle is a no-op
      Given file 0 of alice's job has settled
      When the settle for file 0 is attempted again
      Then the wallet and ledger are unchanged

  Rule: when money moves (Z1)

    Scenario: Each file settles on its own first full delivery
      Given alice's job for 2 images of size "1000x1000" is ready
      When alice fully fetches file 0
      Then file 0 is charged 0.01
      And the status shows cost 0.01 and settled_files [0]
      When alice fully fetches file 1
      Then the status shows cost 0.02 and settled_files [0, 1]
      And the job is settled

    Scenario: A Range read of an unsettled file is refused and moves no money
      Given alice's job for 1 image is ready
      When alice reads bytes 0 to 1023 of file 0
      Then the response status is 409
      And no money has moved

    Scenario: A Range read of a settled file moves no money
      Given file 0 of alice's job has settled at 0.01
      When alice reads bytes 0 to 1023 of file 0
      Then the response status is 206
      And no money moves

    Scenario: A fetch the station aborts does not settle the file or fail the job
      Given alice's job for 1 image is ready
      When alice's full fetch of file 0 is aborted because the station stalled
      Then no money has moved
      And the job is still "ready"
      And file 0 can still settle on a later full fetch

    Scenario: A hash mismatch makes the file unusable and it is never charged
      Given alice's job for 2 images of size "1000x1000" is ready
      When alice fully fetches file 0 and its sha256 does not match the receipt
      Then file 0 is unusable and charged 0
      And the job is still "ready"
      When alice fully fetches file 1
      Then the cost is 0.01 credits
      And 0.01 of the hold is returned when the job is settled

    Scenario: Fetches after a file has settled are free
      Given file 0 of alice's job has settled at 0.01
      When alice fully fetches file 0 again
      Then no money moves

    Scenario: No content response carries cost or balance headers
      When alice fully fetches file 0 and it settles the file
      Then the content response has no "X-RogerAI-Cost" header
      And the content response has no "X-RogerAI-Balance" header
      And the next status read shows the cost

    Scenario Outline: The verify pass tries at 1 hour, 3 hours and 6 hours after ready
      Given alice's job for 1 image is ready and never fetched
      And the station is unreachable on every try
      When <age> passes after ready
      Then the verify pass has made <tries> tries

      Examples:
        | age        | tries |
        | 59 minutes | 0     |
        | 60 minutes | 1     |
        | 2h59m      | 1     |
        | 3h00m      | 2     |
        | 5h59m      | 2     |
        | 6h00m      | 3     |
        | 23h59m     | 3     |

    Scenario Outline: The verify pass settles what it can reach and writes off the rest
      Given alice's job for 2 images of size "1000x1000" is ready
      And <history>
      When the verify tries are over
      Then the cost is <cost> credits
      And alice's balance is <balance> credits
      And the job is "<status>"

      Examples:
        | history                                                                          | cost | balance | status |
        | alice fully fetched file 0 and file 1 was verified at the 1 hour try             | 0.02 | 9.98    | ready  |
        | alice fully fetched file 0 and file 1 was unreachable on all three tries         | 0.01 | 9.99    | ready  |
        | nothing was fetched and both files were verified at the 3 hour try               | 0.02 | 9.98    | ready  |
        | nothing was fetched and file 0 was verified at the 6 hour try, file 1 never      | 0.01 | 9.99    | ready  |
        | nothing was fetched and the station was unreachable on all three tries           | 0    | 10.00   | failed |

    Scenario: A job never delivered or verified fails with station_gone and refunds in full
      Given alice's job for 1 image is ready and never fetched
      And the station is unreachable on all three verify tries
      Then the job is failed with reason "station_gone"
      And alice's balance is 10.00 credits
      And the station earns nothing

    Scenario: A written-off file pays the station nothing for it
      Given alice fully fetched file 0 of a 2 image job and file 1 was written off
      Then the station's earning for the job comes from file 0 only

    Scenario: Exactly one broker instance runs a job's verify try
      Given three broker instances and alice's job for 1 image is ready and never fetched
      When the 1 hour verify try is due
      Then exactly one instance claims the try on the job row
      And the station is asked for file 0 exactly once

    Scenario: A verify try claimed by an instance that stopped is taken over (OPEN)
      Given an instance claimed the 1 hour verify try and then stopped
      When 15 minutes pass after the claim
      Then another instance takes the try over
      And the station is asked for the file at most twice in total for that try

    Scenario: A file alice fetched before a verify try is not read again
      Given alice fully fetched file 0 at 30 minutes
      When the 1 hour verify try runs
      Then the station is not asked for file 0

  Rule: a failed job refunds in full (M8)

    Scenario Outline: Full refund and no station pay
      Given alice's job holds 0.04
      When <failure>
      Then alice's balance is 10.00 credits
      And the station earns nothing

      Examples:
        | failure                                                          |
        | the queue deadline passes                                        |
        | the run deadline passes                                          |
        | alice cancels while queued                                       |
        | the station reports an upstream error                            |
        | every file delivered or verified is unusable                     |
        | the station is unreachable on all three verify tries             |
        | the station deregisters while the job is running                 |
        | the image switch is turned off while the job is queued           |

    Scenario: A refusal before the hold never touches money
      When alice submits a prompt the screen flags
      Then no hold is placed and no ledger row is written

  Rule: free is exactly free (M9)

    Scenario: A free offer has no hold and no money rows
      Given a declared media station "@free" on air for "free/image-model" at 0 credits with a minimum of 0
      When alice asks for 4 images from "free/image-model" and fully fetches them
      Then no hold is placed
      And no money rows are written
      And one $0 metering receipt is recorded

    Scenario: A free window zeroes the whole charge, minimum included (OPEN)
      Given "@acme" has a free window covering now
      When alice asks for one image of size "256x256" and fully fetches it
      Then the cost is 0 credits
      And no hold is placed

    Scenario: A priced window changes the unit price, the minimum stays (OPEN)
      Given "@acme" has a window priced at 20000 credits per 1,000,000 megapixels covering now
      When alice asks for one image of size "1000x1000" and fully fetches it
      Then the cost is 0.02 credits
      When alice asks for one image of size "256x256" and fully fetches it
      Then the cost is 0.005 credits

    Scenario: A price of 0 with a minimum is not free
      Given the station's price is 0 with a minimum of 0.005 per image
      When alice asks for one image of size "1000x1000" and fully fetches it
      Then the cost is 0.005 credits

    Scenario: A negative price that reached the market never moves money
      Given the station's price is -10000 credits per 1,000,000 megapixels with a minimum of 0
      When alice asks for one image and fully fetches it
      Then alice's balance is 10.00 credits
      And the station earns nothing

  Rule: grants and seed credits (M10)

    Scenario: A grant's media spend is counted in credits and refused with 429 over its cap
      Given alice's grant key "g1" has a media credit cap of 0.05 per day
      When the holder of "g1" asks for 4 images of size "1000x1000"
      Then the response status is 202
      When the holder of "g1" asks for 4 more images of size "1000x1000"
      Then the response status is 429
      And the error names the grant's media credit cap
      And no hold is placed

    Scenario: A grant's token cap does not make media free or unlimited
      Given alice's grant key "g1" has a token cap of 1000 per day and no media credit cap
      When the holder of "g1" asks for images
      Then each job is counted against the grant in credits
      And the tokens counted for the grant stay unchanged

    Scenario: Seed credits cannot pay for media
      Given alice's wallet holds 0 paid credits and 5.00 seed credits
      When alice asks for one image
      Then the response status is 402
      And the error says seed credits cannot pay for images or video
      And no hold is placed

    Scenario: Paid credits pay, seed credits are left alone
      Given alice's wallet holds 1.00 paid credits and 5.00 seed credits
      When alice asks for one image of size "1000x1000" and fully fetches it
      Then 0.01 is taken from paid credits
      And alice still has 5.00 seed credits

    Scenario: A hold larger than the paid credits is refused even with seed credits
      Given alice's wallet holds 0.03 paid credits and 5.00 seed credits
      When alice asks for 4 images of size "1000x1000"
      Then the response status is 402

  # Money fixes before media goes on (founder approved 2026-12-13; docs/media-api.md "Money and
  # store fixes before media goes on"). Covered by media_money_fixes_test.go; not wired as
  # scenarios yet.
  Rule: money fixes before media goes on (2026-12-13)

    Scenario: The signed receipt carries the amount charged and the station share
      When alice asks for one image of size "1000x1000" and fully fetches it
      Then the file's receipt reads charged 0.01 and station_share 0.009
      And the broker signature covers both amounts
      And a receipt signed before 2026-12-13, without them, still verifies

    Scenario: A grant's credit cap counts open holds before anything settles
      Given olive made a grant "club" at $0.004 per megapixel with a daily credit cap of 0.01
      And frank added the "club" secret to his account
      And frank asked for 2 images of size "1000x1000", holding 0.008, and fetched nothing yet
      When frank asks for one more image of size "1000x1000"
      Then the job is held at the station's price of 0.01 and names no grant

    Scenario: Submits from many accounts at once cannot pass a grant's cap together
      Given a grant "club" with a daily credit cap of 0.05 that prices 0.01 images
      When 24 accounts that added it each ask for one image at the same moment
      Then exactly 5 jobs are held at the grant's price

    Scenario: A free job's one $0 receipt names the job and what was delivered
      Given a declared media station "@free" on air for "free/image-model" at 0 credits with a minimum of 0
      When alice asks for 2 images of size "1000x1000" from "free/image-model" and fully fetches them
      Then one receipt names the job, unit "megapixel" and 2000000 units, charged 0 and station_share 0
      And it shows in alice's metering at cost 0
      And no wallet, hold, ledger or earnings row is written

    Scenario: The station's share follows the broker's platform fee, as chat's does
      Given the broker's platform fee is set to 20%
      When alice asks for one image of size "1000x1000" and fully fetches it
      Then the station earns 0.008 of the 0.01 charged
      And with the fee left at its default the station earns 90%

    Scenario: A slow station's verify pass keeps its claim, so two brokers never burn two tries
      Given alice's images are ready and unfetched, and the station sends slowly
      When a second broker sweeps while the first broker's verify try is still reading
      Then the second broker does not claim the job
      And a try whose claim lapsed and was taken over is not counted twice

    Scenario: A submit whose station owner cannot be read is refused before any hold
      Given reading the owner of alice's image station fails
      When alice asks for one image of size "1000x1000"
      Then the response status is 503
      And no hold is placed

  # Second review fixes A (2026-12-13; docs/media-api.md "Second review fixes A"). Covered by
  # media_review2a_test.go in cmd/rogerai-broker and internal/store; not wired as scenarios yet.
  Rule: second review fixes A (2026-12-13)

    Scenario: A stuck verify pass does not stop the sweep
      Given a verify pass of alice's ready images is reading a station that does not answer
      And bob's image job has been queued past its queue deadline
      When the media sweep runs
      Then bob's job fails with "queue_timeout" and his hold goes back
      And the stuck pass is still running

    Scenario: A broker that stops gives its verify claims back
      Given a verify pass of alice's ready images is reading
      When the broker stops
      Then the pass stops, its try is not counted and the job can be claimed again

    Scenario: Pruning keeps going while a table has more than one batch due
      Given 2500 media audit rows are past their retention
      When one prune pass runs
      Then all 2500 rows are gone

    Scenario: The rollback check needs both switches off
      Given no media hold is open
      And the image switch is on
      When the admin reads /admin/media?view=holds
      Then safe_to_roll_back is false
      And once the image and video switches are both off it is true

    Scenario: The next grant prices the job when the cheapest is at its cap
      Given alice added grant "cheap" at $0.002 per megapixel with a daily credit cap of 0.001
      And alice added grant "next" at $0.004 per megapixel with no cap
      When alice asks for one image of size "1000x1000"
      Then the job is held at 0.004 and names grant "next"

    Scenario: The station's price applies only when no grant fits
      Given every grant alice added for the station is at its daily credit cap
      When alice asks for one image of size "1000x1000"
      Then the job is held at the station's price of 0.01 and names no grant

    Scenario: A charged-back top-up is never paid, and the webhook is retried on a store error
      Given alice's only top-up is charged back
      Then the dispute's chargeback rows and the charge's recovered amount are written together
      And alice's account is not paid
      And a store error answers 500 so the dispute is sent again

    Scenario: An image whose measured size cannot be written is not billed at the full size
      Given writing the measured size of alice's image fails every time
      When alice fully fetches the image
      Then the file is not settled and nothing is charged yet

    Scenario: A Range read whose count cannot be recorded is refused
      Given recording Range reads fails
      When alice reads bytes 0-9 of her settled image
      Then the response status is 503 and the station is not asked

    Scenario: Concurrent Range reads stop at 20
      When 40 Range reads of one file arrive at once
      Then exactly 20 are counted

    Scenario: A duplicate image is free only when its twin was paid
      Given alice's job made 2 identical images and the first was written off
      When the second is fully fetched
      Then the second is billed 0.01

    # Not built yet (docs/media-api.md A10): left for the next pass.
    Scenario: A station with no owner takes no media job
      Given alice's image station has no owner on record
      When alice asks for one image of size "1000x1000"
      Then the response status is 503
      And no hold is placed

  Rule: the existing money rules are unchanged (M11)

    Scenario: The monthly cap counts open media holds
      Given alice has a monthly cap of 0.05 and has spent 0.02 this month
      When alice asks for 4 images of size "1000x1000", holding 0.04
      Then the response status is 402
      And the error is the monthly cap error
      And no hold is placed

    Scenario: The fee and payout hold are the ones every modality uses
      When alice's job settles at 0.04
      Then the station's owner share and the platform fee are split by the current fee rules
      And the owner share enters the standard payout hold

    Scenario: Chat, voice and search money is unchanged
      Then the chat, tts, stt and search metering scenarios pass unchanged
