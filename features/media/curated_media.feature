# Media generation: CURATED image and video stations (a commercial upstream behind a station).
#
# v3.4, approved by the founder 2026-12-09. Contract: docs/media-api.md v3.4 (decisions C1, C2, S2 and Z6,
# and M1, M10 as they reach curated stations). v1 was audited 2026-12-09
# (docs/media-audit-2026-12-09.md); v2 was re-audited the same day.
#
# A curated media station is still a DELIBERATE declaration (founder ruling 4 as amended, section S
# of the design doc): the operator shares the model with --media and its media pricing. On a curated
# share the operator types its own posted media price and minimum AND declares the upstream's list
# and floor beside them (founder ruling 2026-12-09 evening: no curated markup on media). Admins can
# only switch media OFF for a model (F1), never on.
#
# The first media on the dial will be curated: the house stations on roggentoo front OpenRouter
# (rogerai-house/run-station.sh, "--curated openrouter --at-cost"). Founder ruling 6 (2026-12-09):
# fix the economics so house stations do not lose money on small outputs. The v1 problem: many
# media upstreams bill a FLAT price per image or per clip (OpenRouter lists a per-image "image"
# price for some models), so a per-megapixel list alone undercharges a small image badly
# (256x256 at 0.007 per MP is 0.0004375 against an upstream bill near 0.01 to 0.03). v2 has the
# curated station declare BOTH the upstream's per-unit list and its per-file floor. v3.3 drops the
# markup: the posted price and minimum are the operator's own, checked against the declared upstream
# at the platform fee.
#
# Ground truth (read 2026-12-09 on origin/main e6904543c):
#   cmd/rogerai-broker/curated_pricing.go  curatedMarkup = 1.10, curatedPosted (list x markup;
#                                          at-cost posts the list itself; zero stays zero),
#                                          curatedFeeShare = 0.50, curatedOwnerShare (at-cost:
#                                          the whole cost back; else list + half the fee pool),
#                                          nodeCurated, nodeCuratedAtCost
#   cmd/rogerai/main.go                    share flags --curated, --at-cost,
#                                          --upstream-price-in/out (curated needs an explicit
#                                          --upstream)
#   internal/protocol/protocol.go          ModelOffer.UpstreamIn / UpstreamOut (signed)
#   cmd/rogerai-broker realEarnShareTx     seed-funded spend earns the operator nothing
#   features/curated/curated_pricing.feature   (posted = list x markup, nobody underwater)
#   features/curated/curated_probes.feature    (curated verification rides a slow lane)
#   OpenRouter /api/v1/models 2026-12-08: x-ai/grok-imagine-image-2.0 lists "image": 0.01;
#   qwen/qwen-image-3 cost 0.03 for one 1792x2400 image (usage.cost, live test 2026-12-08)
#
# DECISIONS PINNED BY THIS SPEC (await founder approval):
#   C1  no curated markup on media (founder ruling 2026-12-09 evening). A curated media station
#       types its own posted unit price and minimum, like any media share, and declares the
#       upstream's per-unit list and per-file floor beside them: the real upstream cost, kept apart
#       from the posted price and covered by the signature. Settlement is the standard platform fee
#       (operator 1 - fee of each file's charge, 0.90 today; network the fee, 0.10 today), not the
#       curated 50/50 fee pool. The broker refuses a curated media offer whose operator share
#       (0.90 x posted) of the unit price or the minimum is below the declared list or floor. At
#       cost is for the house account only (Z6): the house keeps the whole charge, and its posted
#       price and minimum must be at least the declared list and floor.
#   C2  the node records the upstream's reported cost per job when the upstream reports one
#       (OpenRouter usage.cost). If it exceeds what the job earned the operator, the operator
#       dashboard shows an underwater alarm. After 5 underwater jobs in 24 h the station's media
#       offers go off air. The reported cost never feeds the bill.
#   M1  (curated side) per file, charge = max(posted minimum, posted unit price x billable units).
#   M10 seed credits cannot pay for media (a curated operator still pays its upstream).
#   S2  (curated side) a curated media share takes BOTH pairs: the posted pair it charges
#       (--price-per-mp and --min-per-image, or --price-per-second and --min-per-clip) and the
#       upstream pair it pays (--upstream-price-per-mp and --upstream-min-per-image, or
#       --upstream-price-per-second and --upstream-min-per-clip). Missing either half refuses the
#       share, naming the flag.
#   Z6  founder ruling 2026-12-09: HOUSE media prices (curated, owned by the house account) are round
#       per-item numbers. A house media share runs --at-cost: its posted minimum IS the house price,
#       and its declared upstream list and floor are the real upstream cost recorded live (founder
#       ruling 2026-12-09 evening), so the floor check and the underwater alarm judge the real
#       cost. The house size is 1024x1024, which is 1.048576 MP (P2: 1 MP = 1,000,000 pixels); the
#       posted per-MP price is the house price / 1.048576 rounded down to a whole credit per
#       1,000,000 MP, so the minimum decides and one house image costs exactly the house price.
#       Video is 480p with audio. Prices: flux-3-image-klein 0.015, seedream-5-0-flash 0.03,
#       qwen-image-3 0.05, grok-imagine-image-2.0 0.08, gemini-3.1-flash-image 0.09 per image;
#       grok-imagine-video-1.5-lite at 480p 0.05 per second (founder ruling 2026-12-12, replacing
#       0.03), max_seconds 15 if live check L2 shows the model takes it, else the model's own maximum.
#       The 0.15 minimum stays in force until the founder rules the house minimum (OPEN, the iOS
#       draft proposes 0.25). Other video tiers: OPEN until their live cost is recorded, then the
#       upstream cost per second x 2.5, rounded up to the cent. A house share
#       whose price is below the model's recorded live upstream cost does not start. The curated
#       1.10x rule for text is unchanged.
#
# WORKED FORMULA (platform fee 0.10, no markup; 1 MP = 1,000,000 pixels):
#   charge of a file  = max(posted minimum, posted unit price x billable units)
#   operator credit   = charge x 0.90              (house at cost: charge)
#   network keeps     = charge x 0.10              (house at cost: 0)
#   accepted only if  0.90 x posted unit price >= declared list and 0.90 x posted minimum >=
#                     declared floor (house at cost: posted >= declared), so by construction
#                     operator credit >= max(floor, list x units), the declared upstream cost.
#   Every number below was checked with exact fractions.
#
# RESOLVED FROM v1: OPEN-6 (flags: --upstream-price-per-mp, --upstream-price-per-second,
# --upstream-min-per-image, --upstream-min-per-clip); OPEN-11 (the reported cost travels in the
# job result metadata, outside the signed receipt, and is read only for the alarm and the off-air
# rule); money audit critical 2 (the floor) and its "auto off-air" fix.
#
# OPEN (needs a founder ruling):
#   OPEN-10 no paid media canary: verification comes from real delivered jobs. Pinned below. Z6's
#           live upstream cost per house model was recorded by hand on 2026-12-09, not by a
#           broker-run canary.
#   OPEN-20 where the Z6 record lives: this spec pins the house station config
#           (rogerai-house/stations.conf), one line per model with its house price, size or tier,
#           and the date and reported cost of the live generation, read by the share at start.
#   OPEN-15 only SETTLED jobs count toward the 5-in-24-h off-air rule. A failed job whose upstream
#           still billed is shown as an unrecovered cost, not counted, because off-air is a
#           mispricing guard, not a reliability one.

@media @curated @money
Feature: Curated media stations post their own media price beside the declared upstream cost, and stop when underwater

  Background:
    Given a consumer with a funded wallet of 10.00 credits
    And the image switch and the video switch are on

  Rule: a curated media station posts its own price, never a markup, beside the declared upstream (C1)

    Scenario Outline: The posted unit price and minimum are the values the operator typed
      Given a curated <modality> station posting <price> per <unit> with a minimum of <min> per file over a declared upstream list of <list> and floor of <floor>
      Then its posted price is <price> per <unit>
      And its posted minimum is <min> per file
      And its declared upstream list and floor are <list> and <floor>

      Examples:
        | modality | price | unit      | min   | list  | floor |
        | image    | 0.01  | megapixel | 0.012 | 0.007 | 0.01  |
        | image    | 0.02  | megapixel | 0.04  | 0.018 | 0.03  |
        | video    | 0.16  | second    | 0.6   | 0.14  | 0.5   |
        | video    | 0.3   | second    | 1.2   | 0.25  | 1     |

    Scenario Outline: A posted price whose operator share is below the declared upstream is refused
      Given a curated <modality> station posting <price> per <unit> with a minimum of <min> per file over a declared upstream list of <list> and floor of <floor>
      When it registers
      Then the registration is <result>

      Examples:
        | modality | price  | unit      | min    | list  | floor | result   |
        | image    | 0.01   | megapixel | 0.012  | 0.009 | 0.01  | accepted |
        | image    | 0.0099 | megapixel | 0.012  | 0.009 | 0.01  | refused  |
        | image    | 0.01   | megapixel | 0.011  | 0.009 | 0.01  | refused  |
        | image    | 0.007  | megapixel | 0.03   | 0.007 | 0.01  | refused  |
        | video    | 0.2    | second    | 0.5    | 0.18  | 0.45  | accepted |
        | video    | 0.199  | second    | 0.5    | 0.18  | 0.45  | refused  |
        | video    | 0.2    | second    | 0.499  | 0.18  | 0.45  | refused  |
      # The operator keeps 0.90 of each charge. 0.90 x 0.0099 = 0.00891 < 0.009 (list);
      # 0.90 x 0.011 = 0.0099 < 0.01 (floor); 0.90 x 0.007 = 0.0063 < 0.007; 0.90 x 0.199 = 0.1791
      # < 0.18; 0.90 x 0.499 = 0.4491 < 0.45. The equal cases (0.009, 0.18, 0.45) are accepted.

    Scenario: The refusal names the price and what it would earn
      Given a curated image station posting 0.007 per megapixel with a minimum of 0.03 per file over a declared upstream list of 0.007 and floor of 0.01
      When it registers
      Then the registration is refused naming price_out, the operator share 0.0063 per megapixel and the declared list 0.007

    Scenario: A free upstream stays free
      Given a curated image station posting 0 per megapixel with a minimum of 0 per file over a declared upstream list of 0 and floor of 0
      Then its posted price and minimum are 0
      And a request to it moves no money

    Scenario: The declared list is stored in per-1M units, the floor in credits per file
      Given a curated image station posting 0.01 per megapixel with a minimum of 0.012 per file over a declared upstream list of 0.007 and floor of 0.01
      Then its upstream_out is 7000 credits per 1,000,000 megapixels
      And its upstream_min_per_image is 0.01
      And its upstream_in is 0
      And its price_out is 10000 credits per 1,000,000 megapixels

    Scenario: A curated media station cannot declare an input list
      Given a curated image station declaring an upstream input list of 0.001
      When it registers
      Then the registration is refused with a plain reason

    Scenario Outline: A floor for the wrong modality is refused
      Given a curated <modality> station declaring <flag> 0.01
      When the share starts
      Then the command exits non-zero

      Examples:
        | modality | flag                      |
        | image    | --upstream-min-per-clip   |
        | video    | --upstream-min-per-image  |

    Scenario Outline: The posted values sit inside the media ceilings like any media offer
      Given a curated <modality> station posting <posted>
      When it registers
      Then the registration is <result>

      Examples:
        | modality | posted                     | result   |
        | image    | 1.00 per megapixel         | accepted |
        | image    | 1.000001 per megapixel     | refused  |
        | image    | a minimum of 1.00 per image | accepted |
        | image    | a minimum of 1.01 per image | refused  |
        | video    | 2.00 per second            | accepted |
        | video    | 2.01 per second            | refused  |
        | video    | a minimum of 20.00 per clip | accepted |
        | video    | a minimum of 20.01 per clip | refused  |
      # The ceilings are offer_modality.feature M5. No markup is applied first.

    Scenario: The declared list and floor are covered by the node's signature
      Given a curated image station posting 0.01 per megapixel with a minimum of 0.012 per file over a declared upstream list of 0.007 and floor of 0.01
      When a relay rewrites its upstream_out or upstream_min_per_image in flight
      Then the possession proof fails and the registration is rejected

    Scenario: The curated markup never touches a media price
      Given a curated image station posting 0.01 per megapixel with a minimum of 0.012 per file over a declared upstream list of 0.007 and floor of 0.01
      Then its posted price is 0.01 per megapixel, not 0.0077 or 0.011
      And changing the curated markup constant changes curated chat prices and no media price

    Scenario Outline: A curated media share takes the posted pair and the upstream pair (S2)
      Given roger is logged in as "@acme"
      When the provider runs a curated "--media <modality>" share with <flags>
      Then the command <outcome>

      Examples:
        | modality | flags                                                                                                         | outcome                                                       |
        | image    | --price-per-mp 0.01 --min-per-image 0.04 --upstream-price-per-mp 0.007 --upstream-min-per-image 0.03          | starts                                                        |
        | image    | --price-per-mp 0.01 --min-per-image 0.04 --upstream-price-per-mp 0.007                                        | exits non-zero naming --upstream-min-per-image                |
        | image    | --price-per-mp 0.01 --min-per-image 0.04 --upstream-min-per-image 0.03                                        | exits non-zero naming --upstream-price-per-mp                 |
        | image    | --upstream-price-per-mp 0.007 --upstream-min-per-image 0.03                                                   | exits non-zero naming --price-per-mp and --min-per-image      |
        | image    | --upstream-price-in 1 --upstream-price-out 5                                                                  | exits non-zero: token lists price text; a media share needs the media list and floor |
        | video    | --price-per-second 0.2 --min-per-clip 0.6 --upstream-price-per-second 0.14 --upstream-min-per-clip 0.5        | starts                                                        |
        | video    | --price-per-second 0.2 --min-per-clip 0.6 --upstream-price-per-second 0.14                                    | exits non-zero naming --upstream-min-per-clip                 |
        | video    | --upstream-price-per-second 0.14 --upstream-min-per-clip 0.5                                                  | exits non-zero naming --price-per-second and --min-per-clip   |

    Scenario: A curated media share at cost is the house account's only
      Given roger is logged in as "@acme", which is not the house account
      When "@acme" registers a curated --at-cost "--media image" share
      Then the registration is refused with status 403
      And the message says only the house account may share media at cost
      # Without the markup, at cost for a third party would mean the network keeps nothing on
      # someone else's station (founder ruling 2026-12-09: RogerAI's cut is the platform fee).

    Scenario: A curated share without --media is a text share, whatever its upstream bills
      Given roger is logged in as "@house"
      When the provider runs a curated share of "qwen/qwen-image-3" with --upstream-price-in and --upstream-price-out and no --media
      Then no image offer is registered
      And the upstream media list flags, if given, are refused as media settings without --media

    Scenario: A curated media station needs an explicit upstream and a daily budget
      When the provider runs a curated image share with no --upstream or no --daily-budget
      Then the command exits non-zero with a message naming the missing flag
      And nothing is registered

  Rule: a curated media file settles at its posted price with the platform fee (C1, M1)

    Scenario Outline: One curated image settles per the worked formula
      Given a curated image station posting 0.01 per megapixel with a minimum of 0.012 per file over a declared upstream list of 0.007 and floor of 0.01
      When the consumer receives one <size> image from it
      Then the consumer is charged <charge> credits
      And the operator is credited <operator> credits
      And the network retains <network> credits

      Examples:
        | size      | charge     | operator    | network     |
        | 256x256   | 0.012      | 0.0108      | 0.0012      |
        | 1024x1024 | 0.012      | 0.0108      | 0.0012      |
        | 1536x1024 | 0.01572864 | 0.014155776 | 0.001572864 |
        | 1792x2400 | 0.043008   | 0.0387072   | 0.0043008   |
      # 256x256 is 0.065536 MP and 1024x1024 is 1.048576 MP: 0.00065536 and 0.01048576 are under
      # the 0.012 minimum. 1536x1024 is 1.572864 MP; 1792x2400 is 4.3008 MP.

    Scenario: The minimum applies to each file, not once per job
      Given a curated image station posting 0.01 per megapixel with a minimum of 0.012 per file over a declared upstream list of 0.007 and floor of 0.01
      When the consumer receives four 256x256 images in one job
      Then the consumer is charged 0.048 credits
      And the operator is credited 0.0432 credits

    Scenario Outline: One curated clip settles per the worked formula
      Given a curated video station posting 0.16 per second with a minimum of 0.6 per file over a declared upstream list of 0.14 and floor of 0.5
      When the consumer receives a clip billed at <seconds> seconds
      Then the consumer is charged <charge> credits
      And the operator is credited <operator> credits
      And the network retains <network> credits

      Examples:
        | seconds | charge | operator | network |
        | 2       | 0.6    | 0.54     | 0.06    |
        | 3.75    | 0.6    | 0.54     | 0.06    |
        | 3.76    | 0.6016 | 0.54144  | 0.06016 |
        | 5       | 0.8    | 0.72     | 0.08    |
      # 0.6 / 0.16 = 3.75 s is where the per-second price passes the minimum.

    Scenario Outline: The house account at cost keeps the whole charge
      Given the house account's curated image station at cost posting 0.01 per megapixel with a minimum of 0.012 per file over a declared upstream list of 0.007 and floor of 0.01
      When the consumer receives one <size> image from it
      Then the consumer is charged <charge> credits
      And the operator is credited <charge> credits
      And the network retains 0

      Examples:
        | size      | charge   |
        | 256x256   | 0.012    |
        | 1024x1024 | 0.012    |
        | 1792x2400 | 0.043008 |

    Scenario: The operator is never paid less than the declared cost of what was delivered
      Given a curated media station at any posted price the broker accepted
      When any job to it is settled
      Then the operator's credit is at least the declared floor-or-list cost of the delivered files

    Scenario: A failed curated media job moves no money either way
      Given a curated image station whose upstream fails
      When the consumer asks for an image
      Then the consumer is refunded in full
      And the operator is credited nothing
      # The operator's upstream may still have billed them. That loss is theirs, bounded by the
      # node's daily budget (node_share.feature N8).

    Scenario: Seed credits cannot pay for a curated media job
      Given a consumer whose only balance is seed credits
      When they submit an image job to a curated image station
      Then the job is refused with status 402 before any hold
      And the message says media needs purchased credits
      # Seed-funded spend earns the operator nothing (realEarnShareTx), but a curated operator
      # still pays its upstream for every file.

  Rule: the operator sees when the upstream bills more than the job earned (C2)

    Scenario: A reported upstream cost above what the job earned raises the alarm
      Given a curated image station posting 0.01 per megapixel with a minimum of 0 per file over a declared upstream list of 0.007 and floor of 0
      And its upstream reports a cost of 0.05 for a delivered 1792x2400 image
      When the job is settled
      Then the job earned the operator 0.0387072
      And the operator's dashboard shows an underwater alarm for that station
      And the alarm shows the reported 0.05 beside the earned 0.0387072

    Scenario Outline: The alarm fires only when the reported cost exceeds what the job earned
      Given a curated image station posting 0.01 per megapixel with a minimum of 0.012 per file over a declared upstream list of 0.007 and floor of 0.01
      And its upstream reports a cost of <reported> for one delivered 1024x1024 image
      When the job is settled
      Then the job earned the operator 0.0108
      And the underwater alarm is <alarm>

      Examples:
        | reported | alarm |
        | 0.006    | off   |
        | 0.0108   | off   |
        | 0.010801 | on    |
        | 0.03     | on    |

    Scenario: A minimum that covers the upstream's flat price keeps small images above water
      Given a curated image station posting 0.01 per megapixel with a minimum of 0.012 per file over a declared upstream list of 0.007 and floor of 0.01
      And its upstream bills a flat 0.01 per image
      When the consumer receives one 256x256 image
      Then the job earned the operator 0.0108
      And no alarm is raised
      # The v1 loss case: without the minimum this image would earn 0.000589824.

    Scenario: A curated job compares against the operator's credit after the fee, not the posted price
      Given a curated image station posting 0.01 per megapixel with a minimum of 0.012 per file over a declared upstream list of 0.007 and floor of 0.01
      And its upstream reports a cost of 0.0115 for one delivered 1024x1024 image
      When the job is settled
      Then the job earned the operator 0.0108
      And the underwater alarm is on

    Scenario: An upstream that reports no cost raises no alarm and changes nothing
      Given a curated video station whose upstream reports no cost
      When the job is settled
      Then no alarm is raised
      And the station's dashboard says the upstream did not report a cost

    Scenario: The reported upstream cost never changes the consumer's bill
      Given a curated image station posting 0.01 per megapixel with a minimum of 0.012 per file over a declared upstream list of 0.007 and floor of 0.01
      And its upstream reports a cost of 0.03 for a delivered 1024x1024 image
      When the job is settled
      Then the consumer is charged 0.012 credits, from the broker's measured units and the posted prices
      And the operator is credited 0.0108 credits

    Scenario: The reported cost travels outside the signed receipt and is never billed
      When a curated node reports an upstream cost for a job
      Then the cost is carried in the job result metadata, not in the node-signed receipt
      And it is read only by the alarm and the off-air rule

    Scenario Outline: A malformed or hostile reported cost is ignored
      Given a curated image station
      And its upstream reports a cost of <reported>
      When the job is settled
      Then the bill is the broker's measured units times the posted prices
      And no alarm value is recorded from that report
      And the job does not count toward the off-air rule

      Examples:
        | reported |
        | -1       |
        | NaN      |
        | Infinity |
        | "0.03"   |
        | 1e308    |
        | null     |

    Scenario: The alarm is shown to that station's operator only
      Given an underwater alarm on a curated station owned by operator A
      When operator B or an anonymous caller reads the dashboard or the public market
      Then the alarm and the reported upstream costs are not shown to them

  Rule: five underwater jobs in 24 hours take the station's media offers off air (C2, OPEN-15)

    Scenario Outline: The off-air count
      Given a curated image station that had <count> settled underwater jobs in the last 24 hours
      When one more settled job is <state>
      Then the station's media offers are <air>

      Examples:
        | count | state      | air                   |
        | 3     | underwater | still on air          |
        | 4     | underwater | taken off air         |
        | 4     | above water | still on air         |
        | 0     | underwater | still on air          |

    Scenario: Underwater jobs older than 24 hours do not count
      Given a curated image station with 4 settled underwater jobs, the oldest 24 hours and 1 minute ago
      When one more settled job is underwater
      Then the station's media offers are still on air

    Scenario: Going off air stops new jobs but not running ones
      Given a curated image station with 2 running jobs and 4 underwater jobs in the last 24 hours
      When a fifth underwater job settles
      Then no new job is routed to the station's media offers
      And the 2 running jobs finish and deliver and settle normally
      And files of its ready jobs can still be fetched

    Scenario: The operator is told why, and the chat offers are untouched
      When a curated station's media offers are taken off air by the underwater rule
      Then the operator's dashboard says the media offers are off air because 5 jobs in 24 hours cost more upstream than they earned
      And the same operator's chat stations stay on air

    Scenario Outline: Coming back on air
      Given a curated station taken off air by the underwater rule
      When <event>
      Then the station's media offers are <air>

      Examples:
        | event                                                         | air          |
        | the operator re-registers with a changed price, minimum, list or floor | back on air  |
        | the operator re-registers with the same price, minimum, list and floor | still off air |
        | an admin clears the off-air state                             | back on air  |
        | 24 hours pass with nothing else changing                      | still off air |

    Scenario: A failed job with an upstream bill is shown but not counted (OPEN-15)
      Given a curated image station whose job failed after its upstream reported a cost of 0.03
      Then the dashboard shows 0.03 as an unrecovered upstream cost
      And the job does not count toward the off-air rule

  Rule: house media stations post the founders' round prices at cost, beside the real upstream cost (Z6, OPEN-20)

    Scenario Outline: Each house image model posts its round price at the house size
      Given the house station config pins "<model>" at 1024x1024 for <price> per image, recorded live on 2026-12-09 at <cost>
      When "@house" starts its curated --at-cost "--media image" share of "<model>"
      Then the image offer posts price_out <per_1m> per 1,000,000 megapixels and min_per_image <price>
      And it declares an upstream list of 0 per megapixel and an upstream floor of <cost> per image
      And its only size is "1024x1024"
      And one 1024x1024 image costs the consumer exactly <price>

      Examples:
        | model                                | price | per_1m | cost  |
        | black-forest-labs/flux-3-image-klein | 0.015 | 14305  | 0.009 |
        | bytedance-seed/seedream-5-0-flash    | 0.03  | 28610  | 0.018 |
        | qwen/qwen-image-3                    | 0.05  | 47683  | 0.03  |
        | x-ai/grok-imagine-image-2.0          | 0.08  | 76293  | 0.06  |
        | google/gemini-3.1-flash-image        | 0.09  | 85830  | 0.067 |
      # per_1m = the price / 1.048576 MP, rounded down to a whole credit per 1,000,000 MP, so the
      # per-MP price at 1024x1024 sits just under the minimum and the minimum decides. The upstream
      # list is 0 because these upstreams bill flat per image: the floor carries the real cost.

    Scenario: The house video model posts 0.05 per second at 480p (founder ruling 2026-12-12)
      Given the house station config pins "x-ai/grok-imagine-video-1.5-lite" at 480p with audio for 0.05 per second and 0.15 per clip, max_seconds 15, recorded live on 2026-12-09 at 0.02 per second
      When "@house" starts its curated --at-cost "--media video" share of it
      Then the video offer posts price_out 50000 per 1,000,000 seconds and min_per_clip 0.15, at "480p" with audio true and max_seconds 15
      And it declares an upstream list of 20000 per 1,000,000 seconds and an upstream floor of 0 per clip
      And a 1 second clip costs the consumer 0.15, the minimum
      And a 3 second clip costs the consumer exactly 0.15
      And a 5 second clip costs the consumer exactly 0.25
      And a 10 second clip costs the consumer exactly 0.50
      And a 15 second clip costs the consumer exactly 0.75
      # OPEN (founder): the house minimum per clip. 0.15 is the 2026-12-09 value, still in force. The
      # iOS draft proposes 0.25, so a 3 second clip would cost the same as a 5 second one.

    Scenario: The house video max_seconds falls back to the model's own maximum
      Given live check L2 shows "x-ai/grok-imagine-video-1.5-lite" refuses 15 seconds and takes at most 10
      When the house station config is written
      Then the house video offer declares max_seconds 10
      # Recorded by hand from the live check, like the upstream cost; the share never probes it.

    Scenario Outline: A house video tier with no recorded upstream cost does not start
      Given the house station config pins "x-ai/grok-imagine-video-1.5-lite" at <tier> with no live-cost record
      When "@house" starts its media share
      Then the command exits non-zero
      And the message says the price needs one live paid generation recorded first

      Examples:
        | tier             |
        | 720p with audio  |
        | 480p silent      |
      # Once recorded, the house price of the tier is its upstream cost per second x 2.5, rounded up
      # to the cent (founder ruling 2026-12-12). 480p with audio: 0.02 x 2.5 = 0.05.

    Scenario: No markup is applied to a house media price
      Given the house station config pins "qwen/qwen-image-3" at 1024x1024 for 0.05 per image
      When "@house" starts its media share
      Then the posted min_per_image is 0.05, not 0.055
      And the operator credit for one 1024x1024 image is 0.05 and the network keeps 0
      # The house account is the operator; at cost, the whole charge is the house's (C1).

    Scenario Outline: A house price below the recorded live upstream cost does not start
      Given the house station config pins "<model>" for <price>, recorded live on 2026-12-09 at <cost>
      When "@house" starts its media share
      Then the command exits non-zero: the house price <price> is below the recorded upstream cost <cost> (2026-12-09)
      And nothing is registered

      Examples:
        | model                       | price | cost  |
        | qwen/qwen-image-3           | 0.025 | 0.03  |
        | google/gemini-3.1-flash-image | 0.06  | 0.067 |
        | x-ai/grok-imagine-image-2.0 | 0     | 0.06  |

    Scenario: A house image share at any size but 1024x1024 does not start
      Given the house station config pins "qwen/qwen-image-3" at 1024x1024 for 0.05 per image
      When "@house" starts its media share with sizes "1024x1024,1536x1024"
      Then the command exits non-zero naming the size "1536x1024" and the house size "1024x1024"

    Scenario: A house media share with no live-cost record does not start
      Given the house station config pins "qwen/qwen-image-3" for 0.05 per image with no live-cost record
      When "@house" starts its media share
      Then the command exits non-zero
      And the message says the price needs one live paid generation recorded first
      And nothing is registered

    Scenario Outline: A malformed house price line never lets a share start
      Given the house station config's line for the model is <record>
      When "@house" starts the curated media share
      Then the command exits non-zero naming the bad line

      Examples:
        | record                                   |
        | missing a date                           |
        | missing the reported cost                |
        | missing the house price                  |
        | a reported cost of -0.03                 |
        | a reported cost of NaN                   |
        | a house price of NaN                     |
        | a size that is not WIDTHxHEIGHT          |
        | a date in the future                     |

    Scenario: The Z6 rule binds house stations only
      Given an operator "@acme" that is not the house account
      When "@acme" starts a curated "--media image" share with its posted pair and upstream pair and no live-cost record
      Then the share starts and its posted prices are the ones it typed
      # Third-party curated operators price at their own risk; the underwater alarm and the
      # off-air rule (C2) still apply to them.

    Scenario: The underwater rule still binds house stations
      Given a house media station for "x-ai/grok-imagine-image-2.0" at 0.08 per image
      When 5 of its settled jobs in 24 hours report an upstream cost above what they earned
      Then its media offers go off air as for any curated station (C2)

    Scenario: The live-cost record reaches the broker only as the declared upstream floor
      Given a house media station started from its house price line
      Then the line's reported cost is in the signed registration as the upstream floor (or list, for video)
      And the line's date is not in the registration, the heartbeat or any public listing

  Rule: verification never costs a consumer (OPEN-10)

    Scenario: No paid media canary is run against a curated station
      Given a curated image station on air
      Then the broker sends it no verification generation
      And no consumer wallet or prompt is used to verify it
