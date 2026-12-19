# Media generation: how image and video stations are listed in the marketplace.
#
# v3.4, approved by the founder 2026-12-09. Contract: docs/media-api.md v3.4 (decisions L1, L2, P6, S1,
# S7, Z5, and the listing side of F1 and F2). v1 was audited 2026-12-09
# (docs/media-audit-2026-12-09.md); v2 was re-audited the same day.
#
# An image or video station is not a chat model: it has no context window and no tokens per
# second, and it must never be handed to a chat client as a chat band (the voice lesson: the
# "504 no station is serving <voice>" bug, market.go offerView.Modality doc). A media offer exists
# only because its operator DECLARED it when sharing, with media prices (S1, S7). It is listed only
# while its modality's switch is on (F2) and its model is not switched off by an admin (F1), with
# its modality, unit, shape, minimum and display prices visible.
#
# Ground truth (read 2026-12-09 on origin/main e6904543c):
#   cmd/rogerai-broker/market.go    offerView (Modality, Unit, Engine, Scope, Capabilities,
#                                   Taxonomy, Input, Curated, UpstreamIn/Out, In/Out, PriceTier,
#                                   Ctx, TPS ...), offerModality, inputAccepts, discover(), the
#                                   per-model /market aggregation ("chat when any offer is chat,
#                                   else the lexically first modality", market.go:747)
#   cmd/rogerai-broker/models.go    collapseModels: skips every offer whose modality is not
#                                   "chat" ("a voice offer is not a chat model", models.go:118)
#   cmd/rogerai-broker/main.go      routes /discover, /market, /v1/models, /v1/models/, /categories
#   internal/protocol/taxonomy.go   category "generation" with subcategories image, video, music
#   features/search/discovery.feature (L2 no node address, L4 /v1/models excludes search)
#   iOS RogerAI/Models/Models.swift  isChat (modality nil or "chat"): clients set non-chat aside
#
# DECISIONS PINNED BY THIS SPEC (await founder approval):
#   L1  /discover and /market list declared media offers with modality, unit, sizes or
#       resolution/audio/max_seconds, unit price, minimum, and display prices. One /market row
#       per (model, modality).
#   L2  /v1/models stays chat-only. Media appears only with ?modality=image or ?modality=video.
#   P6  the category is derived: "generation", subcategory "image" or "video".
#   S1  (listing side) only a declared media offer is ever listed as media. A chat offer for a model
#       that can make images is listed as chat only, whatever the model id or upstream says.
#   F2  (listing side) while a modality's switch is off, its offers are not listed.
#   F1  (listing side) a model switched off by an admin has its media offers for that modality
#       delisted within 5 seconds; its chat offers stay listed.
#   Z5  model ids are the full upstream id everywhere.
#
# DISPLAY FIELDS (resolves v1 OPEN-5; USD at credit = $1, as search's price_per_1k_queries):
#   image: price_per_megapixel, min_per_image, price_per_image_1024
#          price_per_image_1024 = max(min_per_image, price_per_megapixel x 1.048576)
#          (a 1024x1024 image is 1.048576 MP since 1 MP = 1,000,000 pixels, P2)
#   video: price_per_second, min_per_clip, price_per_clip_5s
#          price_per_clip_5s = max(min_per_clip, price_per_second x 5)
#   video shape (2026-12-12, proposed with V0, pending founder approval): resolution, audio,
#          max_seconds and aspects (the shapes the offer makes, from "16:9", "9:16", "1:1").
#          The aspect never changes a price. A /market video row and the rogerai block of
#          /v1/models?modality=video list tiers, one per resolution and audio, each with its own
#          price_per_second, min_per_clip, price_per_clip_5s, the largest max_seconds and the
#          union of the aspects its stations make.
#
# RESOLVED FROM v1: OPEN-4 (one /market row per model and modality, no longer @open);
# OPEN-5 (field names above). Rollout audit H2 (/v1/models chat-only by default).

@media @discovery
Feature: Declared media stations are listed with their shape and honest prices, never as chat

  Background:
    Given the image switch and the video switch are on
    And an image station "@acme" offering "qwen/qwen-image-3" with sizes "1024x1024,1536x1024" at 7000 credits per 1,000,000 megapixels and min_per_image 0.003
    And a video station "@acme" offering "alibaba/wan-3.0" at "720p" without audio, max_seconds 10, at 140000 credits per 1,000,000 seconds and min_per_clip 0.5
    And a chat station "@beta" offering "gpt-oss-20b"

  Rule: /discover carries the media shape, the minimum and the display prices (L1)

    Scenario: An image offer on /discover
      When an anonymous GET /discover arrives
      Then the "qwen/qwen-image-3" offer has modality "image" and unit "megapixel"
      And it lists sizes "1024x1024" and "1536x1024" with "1024x1024" as the default
      And it shows price_per_megapixel 0.007, min_per_image 0.003 and price_per_image_1024 0.007340032
      And it shows no per-second price and no min_per_clip

    Scenario: A video offer on /discover
      When an anonymous GET /discover arrives
      Then the "alibaba/wan-3.0" offer has modality "video" and unit "second"
      And it shows resolution "720p", audio false, max_seconds 10 and aspects ["16:9"]
      And it shows price_per_second 0.14, min_per_clip 0.5 and price_per_clip_5s 0.7
      And it shows no per-megapixel price and no min_per_image

    Scenario Outline: The per-1024 image price is the larger of the minimum and 1.048576 megapixels
      Given the image station's price is <price> per 1,000,000 megapixels with min_per_image <min>
      When an anonymous GET /discover arrives
      Then the "qwen/qwen-image-3" offer shows price_per_image_1024 <per_image>

      Examples:
        | price | min   | per_image   |
        | 7000  | 0     | 0.007340032 |
        | 7000  | 0.003 | 0.007340032 |
        | 7000  | 0.007 | 0.007340032 |
        | 7000  | 0.008 | 0.008       |
        | 7000  | 0.03  | 0.03        |
        | 3000  | 0.02  | 0.02        |
        | 0     | 0     | 0           |

    Scenario Outline: The 5-second clip price is the larger of the minimum and five seconds
      Given the video station's price is <price> per 1,000,000 seconds with min_per_clip <min>
      When an anonymous GET /discover arrives
      Then the "alibaba/wan-3.0" offer shows price_per_clip_5s <per_clip>

      Examples:
        | price  | min  | per_clip |
        | 140000 | 0    | 0.7      |
        | 140000 | 0.5  | 0.7      |
        | 140000 | 0.7  | 0.7      |
        | 140000 | 1    | 1        |
        | 80000  | 0.4  | 0.4      |
        | 0      | 0    | 0        |

    Scenario Outline: The display prices follow the active price, including windows
      Given the image station has a window priced at <window> covering now
      When an anonymous GET /discover arrives
      Then the "qwen/qwen-image-3" offer shows price_per_megapixel <per_mp> and price_per_image_1024 <per_image>

      Examples:
        | window | per_mp | per_image   |
        | 3500   | 0.0035 | 0.003670016 |
        | 2000   | 0.002  | 0.003       |
        | 14000  | 0.014  | 0.014     |

    Scenario: A free window shows the offer as free now, minimum included
      Given the video station has a free window covering now
      When an anonymous GET /discover arrives
      Then the "alibaba/wan-3.0" offer has free_now true, price_per_second 0 and price_per_clip_5s 0

    Scenario: A media offer has no context window and no speed
      When an anonymous GET /discover arrives
      Then neither media offer shows a context window, an estimated-context flag as a fact, tokens per second or time to first token

    Scenario: A media offer's input is text
      When an anonymous GET /discover arrives
      Then both media offers say they accept "text"
      And neither says it accepts "image"
      # Image and video inputs (edits, image-to-video) are out of scope this phase.

    Scenario: The listing never exposes a node address or key
      When an anonymous GET /discover arrives
      Then no media offer carries a node hostname, bridge URL, IP address, bridge token, upstream URL or upstream key

    Scenario: A media listing does not expose the node's storage or budget state
      When an anonymous GET /discover arrives
      Then no media offer shows its node's disk use, file count, daily upstream budget or budget spent

    Scenario: A curated media station is badged with its provider and declared list and floor
      Given a curated image station "@house-or" offering it for provider "openrouter" with a declared list of 0.00958 per megapixel and a declared floor of 0.01 per image
      When an anonymous GET /discover arrives
      Then that offer is curated with curated_provider "openrouter"
      And it shows its declared upstream list and floor beside its posted price and minimum

  Rule: the house's real upstream cost is never public (L4, founder ruling 2026-12-09)

    Scenario Outline: A house media offer shows its price but not what the house pays
      Given the house account "@house" owns an image station for "qwen/qwen-image-3" at cost with a declared upstream floor of 0.03 per image and a posted minimum of 0.05
      When an anonymous GET <surface> arrives
      Then the "qwen/qwen-image-3" media offer shows its posted price and minimum
      And it carries no upstream_in, upstream_out, upstream_min_per_image or upstream_min_per_clip field

      Examples:
        | surface                    |
        | /discover                  |
        | /market                    |
        | /v1/models?modality=image  |

    Scenario: A signed-in caller does not see the house upstream cost either
      Given the house account "@house" owns an image station for "qwen/qwen-image-3" at cost with a declared upstream floor of 0.03 per image
      When a signed-in consumer sends GET /discover
      Then the house media offer carries no upstream field

    Scenario: A third-party curated media offer still shows its declared upstream list and floor
      Given a curated image station "@house-or" owned by "@acme", not the house, declaring an upstream floor of 0.01 per image
      When an anonymous GET /discover arrives
      Then that offer shows its declared upstream list and floor

    Scenario: The house's text offers are unchanged by this rule
      Given the house account "@house" owns a curated chat station
      When an anonymous GET /discover arrives
      Then the chat offer shows its upstream_in and upstream_out as before

    Scenario: An admin can still read the house upstream cost
      Given the house account "@house" owns an image station for "qwen/qwen-image-3" at cost with a declared upstream floor of 0.03 per image
      When an admin sends GET /admin/media
      Then the response shows the house offer's declared upstream floor 0.03

  Rule: only declared media offers under a live switch are listed (S1, F1, F2)

    Scenario Outline: A chat offer for a model that can make images is never listed as media
      Given a chat station "@gamma" offering "google/gemini-3.1-flash-image" with token prices and no media declaration
      When an anonymous GET <surface> arrives
      Then "google/gemini-3.1-flash-image" appears <how>

      Examples:
        | surface                                              | how                                        |
        | /discover                                            | only as a chat offer                       |
        | /market                                              | only in a row with modality "chat"         |
        | /categories                                          | never under "generation"                   |
        | /v1/models?modality=image                            | nowhere                                    |
        | /v1/models                                           | as a chat model, exactly as before         |

    Scenario: A media model id with no declared media station is 404 on the media catalog, like any model not on air
      Given only a chat offer for "google/gemini-3.1-flash-image" is on air
      When an anonymous GET /v1/models/google/gemini-3.1-flash-image?modality=image arrives
      Then the response is byte-identical to the one for a model no station offers

    Scenario: A newly declared media offer is listed on the next read without a restart
      Given "@gamma" shares "black-forest-labs/flux-3-image" with --media image and its image prices
      When its registration is accepted
      Then the next anonymous GET /discover lists the "black-forest-labs/flux-3-image" image offer
      And a GET /discover answered by any other broker instance lists it too

    Scenario: A share that turns media off is delisted on the next read
      Given "@acme" restarts its "qwen/qwen-image-3" share with --media none
      When the media offer deregisters
      Then the next anonymous GET /discover, /market and /categories do not list it on any broker instance

    Scenario Outline: A modality whose switch is off is not listed
      Given the <modality> switch is off
      When an anonymous GET /discover arrives
      Then no <modality> offer is listed
      And the other media modality is listed as before

      Examples:
        | modality |
        | image    |
        | video    |

    Scenario: A model switched off by an admin is delisted within 5 seconds
      Given "@gamma" also offers "qwen/qwen-image-3" as a chat offer
      When an admin switches media off for model "qwen/qwen-image-3" for image
      Then within 5 seconds no broker instance lists a "qwen/qwen-image-3" image offer on /discover, /market, /categories or /v1/models?modality=image
      And "@gamma"'s "qwen/qwen-image-3" chat offer and the "alibaba/wan-3.0" video offer are listed as before

    Scenario: Every declared station of one model is listed, each with its own prices
      Given a second image station "@gamma" also declaring "qwen/qwen-image-3"
      When an anonymous GET /discover arrives
      Then both "@acme" and "@gamma" offers of "qwen/qwen-image-3" are listed with their own prices and minimums

    Scenario: The switch states and allowlists are not public
      Given media is switched off for model "alibaba/wan-3.0" for video
      When an anonymous GET /discover, /market or /v1/models arrives
      Then no response names a switch state, a switched-off model, the consumer allowlist or its members
      And no response names a media model that has no station on air

  Rule: /market keeps one row per model and modality (L1)

    Scenario: Media models appear on /market with their modality
      When an anonymous GET /market arrives
      Then there is a row for "qwen/qwen-image-3" with modality "image"
      And there is a row for "alibaba/wan-3.0" with modality "video"
      And the "gpt-oss-20b" row is unchanged

    Scenario: A media row's prices are the cheapest live offer's display prices
      Given a second image station "@gamma" offering "qwen/qwen-image-3" at 5000 credits per 1,000,000 megapixels with min_per_image 0.01
      When an anonymous GET /market arrives
      Then the "qwen/qwen-image-3" row ranks offers by price_per_image_1024
      And the row shows price_per_image_1024 0.007340032 from "@acme"
      # "@gamma" is cheaper per megapixel but dearer per default image (0.01 vs 0.007340032): the
      # row ranks by what a person actually pays for the default image, not the bare unit price.

    Scenario: Two video tiers of one model are both visible
      Given the video station also offers "alibaba/wan-3.0" at "1080p" with audio, max_seconds 10, at 250000 per 1,000,000 seconds and min_per_clip 1
      When an anonymous GET /market arrives
      Then a consumer can see both the "720p" and the "1080p" tier of "alibaba/wan-3.0" with their own prices and minimums

    Scenario: Each video tier lists its price, its longest clip and the shapes its stations make
      Given "@acme"'s 720p offer of "alibaba/wan-3.0" makes aspects "16:9,9:16"
      And a second station "@delta" offers "alibaba/wan-3.0" at "720p" without audio, aspects "1:1", max_seconds 15, at 120000 per 1,000,000 seconds and min_per_clip 0.5
      When an anonymous GET /market arrives
      Then the "alibaba/wan-3.0" video row has one "720p" silent tier
      And that tier shows price_per_second 0.12, min_per_clip 0.5 and price_per_clip_5s 0.6 from "@delta"
      And it shows max_seconds 15 and aspects ["16:9","9:16","1:1"]
      # A tier's price is its cheapest offer's; the aspect does not change it (2026-12-12).

    Scenario: A video offer that makes several shapes is one offer at one price
      Given "@acme"'s 720p offer of "alibaba/wan-3.0" makes aspects "16:9,9:16,1:1"
      When an anonymous GET /discover arrives
      Then there is one "alibaba/wan-3.0" video offer at 720p with aspects ["16:9","9:16","1:1"] and price_per_second 0.14

    Scenario: One id served as chat by one station and as image by another is two rows
      Given a chat station offering "google/gemini-3.1-flash-image" and an image station that declared the same id
      When an anonymous GET /market arrives
      Then there is one row for that id with modality "chat" and one with modality "image"
      And neither row's prices, station count or signal include the other modality's offers

    Scenario: One id served as image and as video is two rows
      Given an image station and a video station both declaring "x-ai/grok-imagine"
      When an anonymous GET /market arrives
      Then there is one row with modality "image" and one with modality "video"
      # Rollout audit medium: market.go:747 would have folded both to "image".

    Scenario: A chat-only market row is byte-identical to before media
      Given no media station is on air
      When an anonymous GET /market arrives
      Then every row is exactly what a broker built before media returns for the same stations

  Rule: /v1/models stays chat-only unless media is asked for (L2)

    Scenario: The default catalog lists no media model
      When an anonymous GET /v1/models arrives
      Then neither "qwen/qwen-image-3" nor "alibaba/wan-3.0" is in the catalog
      And every entry is a chat model
      # Rollout audit H2: OpenAI-compatible clients ignore a modality field and would offer an
      # image model as a chat model.

    Scenario Outline: The modality filter lists media models
      When an anonymous GET /v1/models?modality=<modality> arrives
      Then the catalog has an entry "<model>" with modality "<modality>" and output_modalities ["<modality>"]
      And it has no chat entry

      Examples:
        | modality | model        |
        | image    | qwen/qwen-image-3 |
        | video    | alibaba/wan-3.0 |

    Scenario Outline: An unknown or chat modality filter behaves plainly
      When an anonymous GET /v1/models?modality=<value> arrives
      Then the response is <outcome>

      Examples:
        | value  | outcome                                   |
        | chat   | the same catalog as GET /v1/models        |
        | Image  | 400 naming the accepted values            |
        | music  | 400 naming the accepted values            |
        | tts    | 400 naming the accepted values            |
        |        | the same catalog as GET /v1/models        |

    Scenario: A media model by id needs the filter
      When an anonymous GET /v1/models/qwen/qwen-image-3 arrives
      Then the response status is 404
      When an anonymous GET /v1/models/qwen/qwen-image-3?modality=image arrives
      Then the entry has modality "image", unit "megapixel", its sizes and its minimum
      And it has no context length

    Scenario: /v1/models still lists no search or voice offer
      Given a search station "web-search" and a tts station "voice" on air
      When an anonymous GET /v1/models arrives
      Then neither "web-search" nor "voice" is in the catalog

  Rule: chat never routes to a media offer

    Scenario: A chat request for a media-only model id finds no chat station
      When a consumer sends POST /v1/chat/completions for model "qwen/qwen-image-3"
      Then no media station is called
      And the consumer is not charged
      And the error says the model is an image model and names /v1/images/generations

    Scenario: A chat request for a video-only model id names the video route
      When a consumer sends POST /v1/chat/completions for model "alibaba/wan-3.0"
      Then no media station is called
      And the error names /v1/videos

    Scenario: A chat request for a media model id whose switch is off reveals nothing
      Given the image switch is off and "black-forest-labs/flux-3-image" is served only by a declared image station
      When a consumer sends POST /v1/chat/completions for model "black-forest-labs/flux-3-image"
      Then the response is byte-identical to the one for a model no station offers
      And the image station receives no job

    Scenario: When one id is served as chat and as image, chat goes only to the chat station
      Given a chat station and an image station that declared "google/gemini-3.1-flash-image"
      When a consumer sends POST /v1/chat/completions for that model 20 times
      Then every request is dispatched to the chat station
      And the image station receives no job

    Scenario: A route explain never proposes a media station for chat
      When a consumer sends POST /v1/route/explain for model "qwen/qwen-image-3"
      Then no media station appears as a candidate

    Scenario Outline: A media station never receives a job for another modality's route
      When a consumer sends POST <route> for model "qwen/qwen-image-3"
      Then the image station receives no job

      Examples:
        | route                     |
        | /v1/chat/completions      |
        | /v1/route/explain         |
        | /v1/audio/speech          |
        | /v1/audio/transcriptions  |
        | /v1/search                |
        | /v1/videos                |

    Scenario: The agent pickers never show a media station as a chat agent
      Given a local share serving "qwen/qwen-image-3" with modality "image"
      When the TUI or web agent picker lists local stations
      Then the image share is not offered as an agent

    Scenario Outline: The chat pickers never offer a media station from /discover as a chat partner (FB2, 2026-12-13)
      Given /discover lists the chat model "llama3.2", the image model "qwen/qwen-image-3" and the video model "x-ai/grok-imagine-video-1.5"
      When the <surface> builds its chat list
      Then "llama3.2" is in it
      And neither "qwen/qwen-image-3" nor "x-ai/grok-imagine-video-1.5" is in it
      # An allow-list, as the broker routes chat: only chat (or no modality, or the older "text")
      # is a chat partner. A kind the client does not know yet is left out too.

      Examples:
        | surface                         |
        | TUI dial chat section           |
        | TUI agent picker                |
        | node web console market picker  |
        | node web console local picker   |

  Rule: categories (P6)

    Scenario: /categories counts live declared image and video stations under generation
      When an anonymous GET /categories arrives
      Then "generation" lists subcategory "image" with 1 live station
      And "generation" lists subcategory "video" with 1 live station

    Scenario: An offline media station leaves the live count
      Given the image station goes off air
      When an anonymous GET /categories arrives
      Then "generation" lists subcategory "image" with 0 live stations

    Scenario: A chat model that claims generation/image is not counted as an image station
      Given a chat station that declares category "generation/image"
      When an anonymous GET /categories arrives
      Then it is not counted under "generation" / "image"

  Rule: clients released before media do not mistake a media band for chat

    Scenario: Every listed media offer carries a modality a client can set aside
      When an anonymous GET /discover arrives
      Then every media offer has a non-empty modality that is not "chat"
      # A client that sets voice and search aside by modality (the iOS app's isChat, the TUI) sets
      # media aside the same way. Routing isolation keeps an older client harmless: a chat
      # request never reaches a media station.
