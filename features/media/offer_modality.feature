# Media generation as marketplace modalities: layer 1 (protocol).
#
# v3.4, approved by the founder 2026-12-09. Contract: docs/media-api.md v3.4 (decisions P1-P8, S6, S7,
# Z5, and the registration side of M1 and M5). v1 was audited 2026-12-09
# (docs/media-audit-2026-12-09.md); v2 was re-audited the same day. This revision follows the
# founder rulings of 2026-12-09 at the top of the design doc, including ruling 4 as amended: a model
# serves media only because its operator DECLARED it when sharing, with media pricing separate from
# token pricing. Admins can only switch media OFF for a model (F1), never on.
#
# Image and video join chat, tts, stt and search as offer modalities. A provider declares them with
# `roger share --media` (node_share.feature). This file pins what a valid, declared media offer IS
# on the wire and at registration. Any signed-in owner may register one (no list of approved
# operators); whether the modality or the model is switched on is media_flags.feature (F1, F2).
#
# Ground truth (read 2026-12-09 on origin/main e6904543c):
#   internal/protocol/protocol.go   ModelOffer (Modality, Unit, PriceIn, PriceOut, Schedule,
#                                   Capabilities, Quant/Weights/Variant, ParamsB, Taxonomy,
#                                   UpstreamIn/UpstreamOut), the Modality/Unit consts,
#                                   canonicalUnit, Normalize (search zeroes PriceOut and window
#                                   Out), ValidModality (closed enum), regSigningBytes (clears
#                                   Capabilities, Quant, Weights, Variant, ParamsB, Taxonomy
#                                   before signing; everything else is signed)
#   internal/protocol/search.go     OfferError (modality check, engine only on search offers)
#   internal/protocol/taxonomy.go   the closed category list: "generation" already holds the
#                                   subcategories "image", "video" and "music"
#   cmd/rogerai-broker/tunnel.go    register: VerifyRegistration on the raw signed claim, then
#                                   OfferError per offer (400 on the first bad offer), then
#                                   Normalize; the owner gate (gated := priced || private)
#   cmd/rogerai-broker/pricesafety.go  maxPriceOutCeiling (ROGERAI_MAX_PRICE_OUT, default 100 per
#                                   1M): the chat ceiling, which media prices would all exceed
#   features/search/owner_required.feature  OR1 (401 unsigned, 403 unlinked, banned refused)
#   iOS RogerAI/Services/ShareWire.swift    builds the signed registration bytes by hand
#
# DECISIONS PINNED BY THIS SPEC (await founder approval):
#   P1  modalities "image" and "video". Units derived, never trusted: image -> "megapixel",
#       video -> "second". The enum stays closed and case-sensitive.
#   P2  one megapixel is 1,000,000 pixels (founder ruling 2026-12-09; a 1024x1024 image is
#       1.048576 MP). The ledger records the exact pixel count.
#   P3  prices are stored per 1,000,000 units like every modality, shown per megapixel, per
#       1024x1024 image and per second. Media is priced on the output side only: price_in (and a
#       window's in) is forced to 0, and the active OUTPUT price is the one charged.
#   P4  an image offer declares sizes: 1 to 8 entries "WxH", each side 256..4096 and a multiple
#       of 8, each at most 16,777,216 pixels (4096 x 4096). First is the default. Duplicates rejected.
#   P5  a video offer declares resolution (480p, 720p or 1080p), audio (bool) and max_seconds
#       (1..60). One tier per offer. A tier is model + resolution + audio: 720p silent and 720p
#       with audio are two tiers (founder ruling 2026-12-09). 2026-12-12 (V0, proposed): a video
#       offer also declares `aspects`, 1 to 3 distinct values from "16:9", "9:16" and "1:1"
#       (closed, case-sensitive), covered by the signature (P7). The aspect is not part of the tier
#       and does not change the price. Its scenarios join this file with the video broker slice
#       (V2), when the protocol type carries the field; until then a video offer here has no
#       aspects and the CLI's default, 16:9, is what it would declare.
#   P6  the category is derived: "generation" (already in taxonomy.go), subcategory "image" or
#       "video". Never a node claim.
#   P7  every field that sets a hold or a charge (sizes, resolution, audio, max_seconds,
#       min_per_image, min_per_clip) IS covered by the registration signature. A media offer
#       registers under its own node identity, never mixed with a non-media offer, and brokers
#       deploy before nodes.
#   P8  a media station needs a signed-in, unbanned owner, as search OR1.
#   S6  the media side of a share registers under a sibling node identity derived from the share's
#       own ("<node id>-media"), never inside the text registration.
#   S7  the broker refuses a media offer whose signed registration lacks any part of the media
#       declaration: the shape (sizes, or resolution and max_seconds) AND the pricing (price_out
#       and the per-file minimum), whatever the model id.
#   Z5  model ids are the full upstream id everywhere ("qwen/qwen-image-3").
#   M1  (registration side) a media offer carries a minimum charge per file: min_per_image on an
#       image offer, min_per_clip on a video offer, in credits, at least 0.
#   M5  (registration side) ceilings: unit price at most 1.00 credit per megapixel (1,000,000 per
#       1M) and 2.00 per second (2,000,000 per 1M); min_per_image at most 1.00, min_per_clip at
#       most 20.00. The chat ceiling in pricesafety.go does not apply to media; these do.
#
# RESOLVED FROM v1 OPEN ITEMS:
#   OPEN-1 category is "generation" (design doc v2 P6 now says so).
#   OPEN-2 the media fields are signed (v2 P7). The v1 @open exclusion scenario is removed.
#   OPEN-3 a schedule window prices megapixels and seconds exactly like the base output price
#          (pinned below; the minimum charge is not windowed, see OPEN-12).
#   OPEN-5 display field names are pinned in media_discovery.feature.
#   OPEN-6 price flags are pinned in node_share.feature (--price-per-mp, --price-per-second,
#          --min-per-image, --min-per-clip).
#   Money audit, low finding 17: the v1 scenario titled "The pixel count ... is what the ledger
#   keeps" kept its body; the scenario that repeated the price_in example under a pixel title is
#   gone (price_in has one rule block below).
#
# PINNED HERE (detail the design doc leaves to the spec):
#   - a media offer always carries its minimum as a key, even when it is 0 (an explicit free
#     minimum); a non-media offer never carries the key. So "absent" and "0" are told apart on the
#     wire, and absent is refused (S7).
#   - the iOS share path builds chat registrations only this phase; it must keep producing the same
#     chat signing bytes, and builds no media registration.
#
# OPEN (new, needs a founder ruling):
#   OPEN-12 does a free window also zero the minimum charge? This spec says YES (free means $0,
#           media-api.md M9), and a priced window leaves the minimum unchanged.
#
# BACK-COMPAT NOTE FOR THE BUILD: these existing tests and specs use "video" (or a media word) as
# their example of an UNKNOWN or OTHER modality and must move to a still-unknown value such as
# "music", never be deleted or weakened: cmd/rogerai/share_modality_test.go:162,
# internal/protocol/search_test.go:46, internal/client/market_list_test.go:60 and :70,
# features/cli/market_listing_kinds.feature:82-84. The agent pickers' deny-lists
# (internal/tui/agent_local.go:80, internal/webui/agent.go:175) must become allow-lists of chat,
# or a local image share would show up as a chat agent.

@media @protocol
Feature: Image and video offers carry a closed modality, a derived unit, a signed shape and a floor

  Background:
    Given a signed-in owner "@acme" registering a node with the broker

  Rule: image and video are known modalities with broker-derived units (P1)

    Scenario: An image offer is billed per megapixel
      Given an offer for model "qwen/qwen-image-3" with modality "image" and sizes "1024x1024"
      When the broker normalizes the offer
      Then the offer unit is "megapixel"

    Scenario: A video offer is billed per second
      Given an offer for model "alibaba/wan-3.0" with modality "video", resolution "720p", audio false and max_seconds 10
      When the broker normalizes the offer
      Then the offer unit is "second"

    Scenario Outline: The unit is derived from the modality whatever the node sent
      Given an offer with modality "<modality>", a valid media shape and a claimed unit "<sent_unit>"
      When the broker normalizes the offer
      Then the offer unit is "<unit>"

      Examples:
        | modality | sent_unit | unit      |
        | image    | megapixel | megapixel |
        | image    | token     | megapixel |
        | image    | second    | megapixel |
        | image    | query     | megapixel |
        | image    | pixel     | megapixel |
        | image    | image     | megapixel |
        | image    |           | megapixel |
        | video    | second    | second    |
        | video    | token     | second    |
        | video    | megapixel | second    |
        | video    | frame     | second    |
        | video    | clip      | second    |
        | video    | byte      | second    |
        | video    |           | second    |

    Scenario Outline: The modality enum stays closed and case-sensitive
      Given an offer with modality "<modality>" and a valid media shape
      When the broker validates the offer
      Then the offer is "<result>"

      Examples:
        | modality   | result   |
        | image      | accepted |
        | video      | accepted |
        | Image      | rejected |
        | IMAGE      | rejected |
        | Video      | rejected |
        | VIDEO      | rejected |
        | images     | rejected |
        | videos     | rejected |
        | img        | rejected |
        | picture    | rejected |
        | image_gen  | rejected |
        | text2image | rejected |
        | t2v        | rejected |
        | media      | rejected |
        | generation | rejected |
        | music      | rejected |
        | " image"   | rejected |
        | "image "   | rejected |

    Scenario: An unknown modality refuses the whole registration with a plain reason
      Given a media registration with an image offer "a" and an offer "x" with modality "Image"
      When the broker receives the registration
      Then it is rejected with status 400
      And the error says offer "x" has unknown modality "Image"
      And no offer from that registration goes on air

    Scenario: Existing modalities are unchanged by the new ones
      Given offers with modality "", "chat", "text", "tts", "stt" and "search"
      When the broker normalizes them
      Then their modalities are "chat", "chat", "chat", "tts", "stt" and "search"
      And their units are "token", "token", "token", "char", "byte" and "query" exactly as before
      And their price_in is untouched

    Scenario: A media modality is judged on the signed claim, before any default is filled
      Given an offer with modality "image" and no sizes
      When the broker receives the registration
      Then it is rejected with status 400 before Normalize runs
      And the offer is never filed as chat

  Rule: one megapixel is 1,000,000 pixels and prices are per 1,000,000 units (P2, P3)

    Scenario Outline: Pixel counts convert to megapixels exactly
      Given an image of <width> by <height> pixels
      When its size is expressed in megapixels
      Then the pixel count is <pixels>
      And the megapixels are <megapixels>

      Examples:
        | width | height | pixels   | megapixels |
        | 1000  | 1000   | 1000000  | 1          |
        | 1024  | 1024   | 1048576  | 1.048576   |
        | 512   | 512    | 262144   | 0.262144   |
        | 2048  | 2048   | 4194304  | 4.194304   |
        | 1536  | 1024   | 1572864  | 1.572864   |
        | 1792  | 2400   | 4300800  | 4.3008     |
        | 4096  | 4096   | 16777216 | 16.777216  |
        | 256   | 256    | 65536    | 0.065536   |

    Scenario Outline: A per-1M image price reads as the display prices
      Given an image offer priced at <price> credits per 1,000,000 megapixels
      Then its price per megapixel is <per_mp>
      And its price per 1024x1024 image before any minimum is <per_image>

      Examples:
        | price   | per_mp   | per_image      |
        | 0       | 0        | 0              |
        | 1       | 0.000001 | 0.000001048576 |
        | 3000    | 0.003    | 0.003145728    |
        | 7000    | 0.007    | 0.007340032    |
        | 20000   | 0.02     | 0.02097152     |
        | 1000000 | 1        | 1.048576       |

    Scenario Outline: A per-1M video price reads as a per-second price
      Given a video offer priced at <price> credits per 1,000,000 seconds
      Then its price per second is <per_second>

      Examples:
        | price   | per_second |
        | 0       | 0          |
        | 1       | 0.000001   |
        | 80000   | 0.08       |
        | 140000  | 0.14       |
        | 250000  | 0.25       |
        | 2000000 | 2          |

    Scenario: The pixel count, not a rounded megapixel figure, is what the ledger keeps
      Given an image of 1792 by 2400 pixels
      When it is recorded
      Then the record holds 4300800 pixels and unit "megapixel"
      And no rounding to whole or tenth megapixels happens before the cost is computed

    Scenario Outline: price_in on a media offer is forced to 0, price_out is kept
      Given a <modality> offer with a valid shape, price_in 5000 and price_out <out>
      When the broker normalizes the offer
      Then the offer's price_in is 0
      And the offer's price_out is <out>

      Examples:
        | modality | out    |
        | image    | 7000   |
        | video    | 140000 |

    Scenario Outline: A window's input price on a media offer is forced to 0 as well
      Given a <modality> offer with a valid shape and a window priced at in 9000 and out <out>
      When the broker normalizes the offer
      Then the window's price_in is 0 and its price_out is <out>

      Examples:
        | modality | out    |
        | image    | 12000  |
        | video    | 160000 |

    Scenario: The active output price is the one a media request is charged at
      Given an image offer at price_in 0 and price_out 7000
      When the broker resolves the price for a media request now
      Then the unit price used is 7000 per 1,000,000 megapixels
      And no media request is ever priced from price_in
      # Money audit H7: audioRelayCore prices from pricing.in; reused unchanged, every media
      # request would cost 0 without being on the free path.

    Scenario Outline: A window prices the unit exactly like the base price (OPEN-3)
      Given a <modality> offer at <base> per 1,000,000 <unit>s with a window at <window> covering now
      Then the active price per <unit> is <active>

      Examples:
        | modality | base   | unit      | window | active  |
        | image    | 7000   | megapixel | 3500   | 0.0035  |
        | image    | 7000   | megapixel | 14000  | 0.014   |
        | video    | 140000 | second    | 70000  | 0.07    |

    Scenario Outline: A window that does not cover now leaves the base price
      Given a <modality> offer at <base> per 1,000,000 units with a window at <window> that ended a minute ago
      Then the active output price is <base>

      Examples:
        | modality | base   | window |
        | image    | 7000   | 3500   |
        | video    | 140000 | 70000  |

  Rule: a media offer carries a minimum charge per file (M1)

    Scenario Outline: The minimum is stored on the offer for its modality
      Given a <modality> offer with a valid shape and <field> <value>
      When the broker normalizes the offer
      Then the offer's <field> is <value>

      Examples:
        | modality | field         | value |
        | image    | min_per_image | 0     |
        | image    | min_per_image | 0.003 |
        | image    | min_per_image | 0.03  |
        | video    | min_per_clip  | 0     |
        | video    | min_per_clip  | 0.4   |
        | video    | min_per_clip  | 2.5   |

    Scenario Outline: An absent minimum is refused, because the declaration is incomplete (S7)
      Given a <modality> offer with a valid shape, a price_out and no <field> key
      When the broker receives the registration
      Then it is rejected with status 400
      And the error says the <modality> offer is missing <field>
      And no offer from that registration goes on air

      Examples:
        | modality | field         |
        | image    | min_per_image |
        | video    | min_per_clip  |

    Scenario Outline: A minimum for the wrong modality is refused
      Given a <modality> offer with a valid shape that carries <field> 0.01
      When the broker validates the offer
      Then the offer is "rejected"
      And the error says a <modality> offer cannot carry <field>

      Examples:
        | modality | field         |
        | image    | min_per_clip  |
        | video    | min_per_image |
        | chat     | min_per_image |
        | chat     | min_per_clip  |
        | tts      | min_per_clip  |
        | stt      | min_per_image |
        | search   | min_per_image |

    Scenario Outline: A minimum that is not a finite number at least 0 is refused
      Given an image offer with sizes "1024x1024" and min_per_image <value>
      When the broker validates the offer
      Then the offer is "rejected"

      Examples:
        | value     |
        | -0.000001 |
        | -1        |
        | NaN       |
        | Infinity  |
        | -Infinity |
        | "0.03"    |
        | true      |

    Scenario Outline: A minimum is display-rounded only, never stored rounded
      Given an image offer with sizes "1024x1024" and min_per_image <value>
      When the broker normalizes the offer
      Then the offer's min_per_image is exactly <value>

      Examples:
        | value       |
        | 0.0000001   |
        | 0.003141592 |

  Rule: registration ceilings for media prices and minimums (M5)

    Scenario Outline: The per-megapixel price is at most 1.00 credit
      Given an image offer with sizes "1024x1024" at price_out <price> per 1,000,000 megapixels
      When the broker receives the registration
      Then the offer is "<result>"

      Examples:
        | price         | result   |
        | 0             | accepted |
        | 3000          | accepted |
        | 999999        | accepted |
        | 1000000       | accepted |
        | 1000000.000001 | rejected |
        | 1000001       | rejected |
        | 2500000       | rejected |
        | 1e308         | rejected |
        | -1            | rejected |
        | NaN           | rejected |
        | Infinity      | rejected |

    Scenario Outline: The per-second price is at most 2.00 credits
      Given a video offer at "720p" with price_out <price> per 1,000,000 seconds
      When the broker receives the registration
      Then the offer is "<result>"

      Examples:
        | price   | result   |
        | 0       | accepted |
        | 250000  | accepted |
        | 1999999 | accepted |
        | 2000000 | accepted |
        | 2000001 | rejected |
        | 2500000 | rejected |
        | -1      | rejected |
        | NaN     | rejected |

    Scenario Outline: The minimum per file has its own ceiling
      Given a <modality> offer with a valid shape and <field> <value>
      When the broker receives the registration
      Then the offer is "<result>"

      Examples:
        | modality | field         | value    | result   |
        | image    | min_per_image | 1        | accepted |
        | image    | min_per_image | 1.000001 | rejected |
        | image    | min_per_image | 5        | rejected |
        | video    | min_per_clip  | 20       | accepted |
        | video    | min_per_clip  | 20.000001 | rejected |
        | video    | min_per_clip  | 100      | rejected |

    Scenario Outline: A window priced above the ceiling is refused like a base price
      Given a <modality> offer with a valid shape and a window priced at out <out>
      When the broker receives the registration
      Then the offer is "rejected"

      Examples:
        | modality | out     |
        | image    | 1000001 |
        | video    | 2000001 |

    Scenario: The chat price ceiling does not refuse a realistic media price
      Given ROGERAI_MAX_PRICE_OUT is at its default of 100 per 1M
      And an image offer with sizes "1024x1024" at price_out 7000 per 1,000,000 megapixels
      When the broker receives the registration
      Then the offer is "accepted"
      # Money audit H6: pricesafety.go caps every non-search offer at 100 per 1M; a real media
      # price is 3,000 to 250,000 per 1M. The media ceilings above replace it for media only.

    Scenario: The chat price ceiling is unchanged for chat
      Given ROGERAI_MAX_PRICE_OUT is at its default of 100 per 1M
      And a chat offer at price_out 101 per 1M tokens
      When the broker receives the registration
      Then it is refused exactly as before media existed

  Rule: an image offer declares its sizes (P4)

    Scenario: The first size is the default
      Given an image offer with sizes "1536x1024,1024x1024"
      When the broker normalizes the offer
      Then the offer's default size is "1536x1024"
      And the offer's sizes are "1536x1024" and "1024x1024" in that order

    Scenario Outline: The number of sizes is 1 to 8
      Given an image offer with <count> distinct valid sizes
      When the broker validates the offer
      Then the offer is "<result>"

      Examples:
        | count | result   |
        | 0     | rejected |
        | 1     | accepted |
        | 2     | accepted |
        | 7     | accepted |
        | 8     | accepted |
        | 9     | rejected |
        | 100   | rejected |

    Scenario Outline: Each side is 256 to 4096 and a multiple of 8
      Given an image offer with sizes "<size>"
      When the broker validates the offer
      Then the offer is "<result>"

      Examples:
        | size       | result   |
        | 1024x1024  | accepted |
        | 256x256    | accepted |
        | 4096x4096  | accepted |
        | 4096x256   | accepted |
        | 256x4096   | accepted |
        | 1792x2400  | accepted |
        | 1000x1000  | accepted |
        | 264x256    | accepted |
        | 4088x4096  | accepted |
        | 248x256    | rejected |
        | 256x248    | rejected |
        | 255x256    | rejected |
        | 4104x256   | rejected |
        | 256x4104   | rejected |
        | 4097x4096  | rejected |
        | 1025x1024  | rejected |
        | 1024x1020  | rejected |
        | 0x1024     | rejected |
        | 1024x0     | rejected |
        | -1024x1024 | rejected |

    Scenario: Every size within the side limits is within the 16,777,216 pixel cap
      Given the side limit is 4096 and the cap is 16,777,216 pixels
      Then the largest size an offer can declare, 4096x4096, is exactly 16,777,216 pixels
      # Kept as a guard: if the side limit is ever raised, the product cap still applies.

    Scenario Outline: Malformed size strings are rejected
      Given an image offer with sizes "<size>"
      When the broker validates the offer
      Then the offer is "rejected"

      Examples:
        | size            |
        | 1024            |
        | 1024x           |
        | x1024           |
        | 1024X1024       |
        | 1024*1024       |
        | 1024 x 1024     |
        | 1024x1024x1024  |
        | 01024x1024      |
        | +1024x1024      |
        | 1024.0x1024     |
        | 1e3x1024        |
        | 0x400x1024      |
        | １０２４x1024    |
        | 1024x1024\n     |
        | auto            |
        | square          |
        | ""              |

    Scenario: Duplicate sizes are rejected, not silently merged
      Given an image offer with sizes "1024x1024,1536x1024,1024x1024"
      When the broker validates the offer
      Then the offer is "rejected"
      And the error names the duplicate size "1024x1024"

    Scenario: A size and its transpose are different sizes
      Given an image offer with sizes "1536x1024,1024x1536"
      When the broker validates the offer
      Then the offer is "accepted"

    Scenario Outline: Video fields on an image offer are refused
      Given an image offer with sizes "1024x1024" that also carries <field>
      When the broker validates the offer
      Then the offer is "rejected"

      Examples:
        | field              |
        | resolution "720p"  |
        | audio true         |
        | max_seconds 10     |
        | min_per_clip 0.4   |

  Rule: a video offer declares one tier (P5)

    Scenario Outline: Only the three resolutions are accepted
      Given a video offer with resolution "<resolution>", audio false and max_seconds 10
      When the broker validates the offer
      Then the offer is "<result>"

      Examples:
        | resolution | result   |
        | 480p       | accepted |
        | 720p       | accepted |
        | 1080p      | accepted |
        |            | rejected |
        | 360p       | rejected |
        | 1440p      | rejected |
        | 4k         | rejected |
        | 2160p      | rejected |
        | 720P       | rejected |
        | 720        | rejected |
        | 1280x720   | rejected |
        | hd         | rejected |

    Scenario Outline: max_seconds is 1 to 60
      Given a video offer with resolution "720p", audio false and max_seconds <max>
      When the broker validates the offer
      Then the offer is "<result>"

      Examples:
        | max  | result   |
        | 0    | rejected |
        | 1    | accepted |
        | 2    | accepted |
        | 15   | accepted |
        | 59   | accepted |
        | 60   | accepted |
        | 61   | rejected |
        | -1   | rejected |
        | 1.5  | rejected |
        | 3600 | rejected |

    Scenario Outline: audio is a declared fact of the tier
      Given a video offer with resolution "720p", audio <audio> and max_seconds 10
      When the broker normalizes the offer
      Then the offer's audio flag is <audio>

      Examples:
        | audio |
        | true  |
        | false |

    Scenario: An absent audio field means no audio
      Given a video offer with resolution "720p", max_seconds 10 and no audio field
      When the broker normalizes the offer
      Then the offer's audio flag is false

    Scenario: Two tiers of the same model are two offers
      Given a node registering "x-ai/grok-imagine-video-1.5" at "480p" and at "1080p" as two offers
      When the broker accepts the registration
      Then the market holds two offers for that model, one per resolution, each with its own price and minimum

    Scenario: 720p silent and 720p with audio are two tiers of one model
      Given a node registering "alibaba/wan-3.0" at "720p" without audio and at "720p" with audio as two offers
      When the broker accepts the registration
      Then the market holds two offers for that model at "720p", one silent and one with audio

    Scenario: Two offers of one model at the same tier on one node are refused
      Given a node registering "alibaba/wan-3.0" at "720p" without audio twice
      When the broker receives the registration
      Then it is rejected with status 400
      And the error names the duplicate tier

    Scenario Outline: Image fields on a video offer are refused
      Given a video offer with resolution "720p", audio false and max_seconds 10 that also carries <field>
      When the broker validates the offer
      Then the offer is "rejected"

      Examples:
        | field                |
        | sizes "1024x1024"    |
        | min_per_image 0.003  |

  Rule: media fields belong to media offers only

    Scenario Outline: A non-media offer carrying a media field is refused
      Given an offer with modality "<modality>" that carries <field>
      When the broker validates the offer
      Then the offer is "rejected"
      And the error says a <modality> offer cannot carry that field

      Examples:
        | modality | field              |
        | chat     | sizes "1024x1024"  |
        | chat     | resolution "720p"  |
        | chat     | max_seconds 10     |
        | chat     | audio true         |
        | tts      | sizes "1024x1024"  |
        | stt      | resolution "720p"  |
        | search   | max_seconds 10     |

    Scenario: An engine on a media offer is refused, as on any non-search offer
      Given an offer with modality "image", sizes "1024x1024" and engine "brave"
      When the broker validates the offer
      Then the offer is "rejected"

    Scenario Outline: A media offer cannot claim chat capabilities
      Given an offer with modality "<modality>", a valid media shape and capabilities "<caps>"
      When the broker normalizes the offer
      Then the offer carries no capabilities

      Examples:
        | modality | caps          |
        | image    | tools         |
        | image    | vision        |
        | video    | tools,vision  |

    Scenario: A media offer has no context window
      Given an image offer with sizes "1024x1024" and ctx 131072
      When the broker normalizes the offer
      Then the offer's context window is 0 and is never shown as a fact

  Rule: the category is derived, never claimed (P6)

    Scenario Outline: The broker sets the category from the modality
      Given an offer with modality "<modality>", a valid media shape and a declared category "<claimed>"
      When the broker normalizes the offer
      Then the offer's category is "generation" and its subcategory is "<modality>"

      Examples:
        | modality | claimed           |
        | image    |                   |
        | image    | language/chat     |
        | image    | generation/video  |
        | image    | generation/music  |
        | image    | vision/vlm        |
        | video    |                   |
        | video    | generation/image  |
        | video    | audio/tts         |
        | video    | retrieval/search  |

    Scenario Outline: A non-media offer cannot claim a media subcategory
      Given an offer with modality "chat" and a declared category "generation/<sub>"
      When the broker normalizes the offer
      Then the offer's subcategory is empty

      Examples:
        | sub   |
        | image |
        | video |

    Scenario: A media offer's category alone does not mark the taxonomy as declared
      Given an image offer with no tags, tuning, base model, content policy or license
      When the broker normalizes the offer
      Then its taxonomy source is empty, as for a voice or search offer

  Rule: the fields that set money are signed, and media registers under its own identity (P7)

    Scenario Outline: Tampering with a money-setting field in flight breaks the signature
      Given a media registration whose <offer> was signed by the node
      When a relay rewrites <field> in flight
      Then the possession proof fails and the registration is rejected with status 401
      And no offer from it goes on air

      Examples:
        | offer                                   | field                          |
        | image offer with sizes "1024x1024"      | sizes to "4096x4096"           |
        | image offer with sizes "1024x1024"      | sizes to "1024x1024,4096x4096" |
        | image offer with min_per_image 0.03     | min_per_image to 0.3           |
        | image offer with price_out 7000         | price_out to 70000             |
        | image offer                             | modality to "chat"             |
        | video offer at "480p"                   | resolution to "1080p"          |
        | video offer with audio false            | audio to true                  |
        | video offer with max_seconds 10         | max_seconds to 60              |
        | video offer with min_per_clip 0.4       | min_per_clip to 4              |
        | curated image offer with upstream_out 7000 | upstream_out to 70000       |

    Scenario: The signed bytes of a media offer include its shape and minimum
      Given an image offer with sizes "1024x1024", min_per_image 0.03 and price_out 7000
      When the registration's signing bytes are computed
      Then they contain the offer's sizes, min_per_image, modality and price_out
      And for a video offer they contain resolution, audio, max_seconds and min_per_clip

    Scenario: A chat-only registration signs the same bytes before and after media
      Given a registration from a node built before media with one chat offer
      When a broker that knows media verifies it
      Then the possession proof verifies
      And the registration's signed bytes contain no "sizes", "resolution", "audio", "max_seconds", "min_per_image" or "min_per_clip" key

    Scenario: An absent media field serializes to no key at all
      Given an offer whose media fields are all zero values
      When it is serialized to JSON
      Then the output has no "sizes", "resolution", "audio", "max_seconds", "min_per_image" or "min_per_clip" key

    Scenario: A voice and a search registration verify unchanged
      Given the signed registration fixtures for a tts offer and a search offer from before media
      When a broker that knows media verifies them
      Then both possession proofs verify

    Scenario Outline: A registration mixing media with any non-media offer is refused
      Given a registration with an image offer and a <other> offer
      When the broker receives it
      Then it is rejected with status 400
      And the error says media offers register under their own node identity
      And no offer from that registration goes on air

      Examples:
        | other  |
        | chat   |
        | tts    |
        | stt    |
        | search |

    Scenario: Image and video offers may share one media registration
      Given a media registration with an image offer and a video offer
      When the broker receives it
      Then both offers are accepted

    Scenario: A node's chat identity stays on air when its media identity is refused
      Given a node with a chat registration on air under identity "acme-chat"
      And a separate media registration under identity "acme-media" that a broker refuses
      Then the chat offers under "acme-chat" stay on air and routable
      # Rollout audit H5: on a broker that predates media, a mixed registration would have taken
      # the node's chat offers offline with it.

    Scenario: A broker that predates media refuses a media registration without touching chat
      Given a broker built before media
      When a node registers a media offer under its media identity
      Then the broker refuses it with status 400 or 401
      And the offer is never listed as chat
      And the same node's chat registration under its chat identity is unaffected

    Scenario: The iOS share path's chat registration signs the same bytes as before media
      Given a chat registration built by the iOS ShareWire byte builder
      And the same chat registration built by the Go node of a media-aware build
      Then both produce identical signing bytes and both verify
      And neither contains a media key
      # The iOS app does not register media this phase; it only must not drift on chat.

  Rule: a media offer is only valid as a complete declaration (S7)

    Scenario: A complete image declaration is accepted
      Given an image offer for "qwen/qwen-image-3" with sizes "1024x1024", price_out 7000 and min_per_image 0.03, signed by the node
      When the broker receives the registration
      Then the offer is "accepted"

    Scenario: A complete video declaration is accepted
      Given a video offer for "alibaba/wan-3.0" at "720p", audio false, max_seconds 10, price_out 140000 and min_per_clip 0.5, signed by the node
      When the broker receives the registration
      Then the offer is "accepted"

    Scenario Outline: A media offer missing any part of its declaration is refused and names what is missing
      Given a <modality> offer signed by the node without <missing>
      When the broker receives the registration
      Then it is rejected with status 400
      And the error names <missing>

      Examples:
        | modality | missing                       |
        | image    | sizes                         |
        | image    | min_per_image                 |
        | image    | sizes and min_per_image       |
        | video    | resolution                    |
        | video    | max_seconds                   |
        | video    | min_per_clip                  |
        | video    | resolution and min_per_clip   |

    Scenario: An explicit zero minimum is a declaration, not an absence
      Given an image offer with sizes "1024x1024", price_out 0 and a min_per_image key of 0
      When the broker receives the registration
      Then the offer is "accepted" as a free image offer

    Scenario Outline: The declaration is required whatever the model id
      Given an offer with modality "<modality>" and no media declaration for model "<model>"
      When the broker receives the registration
      Then it is rejected with status 400

      Examples:
        | modality | model                          |
        | image    | qwen/qwen-image-3              |
        | image    | google/gemini-3.1-flash-image  |
        | video    | x-ai/grok-imagine-video-1.5    |
        | image    | gpt-oss-20b                    |

    Scenario: A chat offer for a model that can make images is never turned into a media offer
      Given a chat offer for "google/gemini-3.1-flash-image" with token prices and no media declaration
      When the broker normalizes the offer
      Then it stays a chat offer billed per token
      And it is never listed or routed as image
      # Only the operator's --media declaration makes a media offer (S1); nothing is inferred from
      # the model id or from what the upstream says it can output.

    Scenario: A declaration added by anyone but the node is refused
      Given a signed chat registration for "google/gemini-3.1-flash-image"
      When a relay adds modality "image", sizes and a min_per_image to it in flight
      Then the possession proof fails and the registration is rejected with status 401

  Rule: the media side of a share registers under a sibling node identity (S6)

    Scenario: A text identity and its "-media" sibling are two registrations of one owner
      Given "@acme" has a chat registration on air under node id "acme-google-gemini-3-1-flash-image"
      When "@acme" registers an image offer under node id "acme-google-gemini-3-1-flash-image-media"
      Then both registrations are on air, each with its own offers
      And the image offer is filed under "@acme"

    Scenario: Re-registering the sibling replaces only the media offers
      Given both identities of one share are on air
      When the "-media" identity re-registers with a new min_per_image
      Then only the image offer's minimum changes
      And the chat offer under the text identity is untouched

    Scenario: A sibling identity belonging to a different owner is just another station
      Given "@acme" has a chat registration under node id "acme-m"
      When "@evil" registers an image offer under node id "acme-m-media"
      Then the image offer is filed under "@evil", never under "@acme"
      And nothing about "@acme"'s chat offer changes
      # The suffix is a CLI naming convention, not an authority; ownership comes from the signed key.

  Rule: a media station needs a signed-in owner (P8)

    Scenario Outline: The broker refuses an anonymous media registration
      Given a node with <identity>
      When it registers a free <modality> offer
      Then the registration is refused with status <status>
      And the message says a media station requires `roger login`

      Examples:
        | identity                       | modality | status |
        | no signature                   | image    | 401    |
        | no signature                   | video    | 401    |
        | a signature by an unlinked key | image    | 403    |
        | a signature by an unlinked key | video    | 403    |

    Scenario: A banned owner cannot put a media station on air
      Given an owner whose account is banned
      When their node registers an image offer
      Then the registration is refused with status 403

    Scenario: An owner banned after registering is taken off air for media
      Given a signed-in owner's image station on air
      When the owner's account is banned
      Then the image offer is no longer listed or routed

    Scenario: A signed-in owner's media station is attributed to the owner
      Given a signed-in owner "@acme"
      When their node registers an image offer
      Then the offer is filed under "@acme"
      And every job it serves names "@acme" as provider.station

    Scenario: Anonymous free chat registration is unchanged
      Given a node with no signature
      When it registers a free chat offer
      Then the registration is accepted
