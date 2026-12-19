# Media generation: the provider's node and `roger share`. @security
#
# v3.4, approved by the founder 2026-12-09. Contract: docs/media-api.md v3.4 (section S, decisions N1-N8,
# the node side of D1-D3, D7, Z1, Z2, Z5 and Z7, and P7/P8 as they reach the CLI). v1 was audited
# 2026-12-09 (docs/media-audit-2026-12-09.md); v2 was re-audited the same day.
#
# Founder ruling 4, as amended 2026-12-09: a model serves generated media only because its operator
# says so, DELIBERATELY, when sharing it, and gives media pricing that is separate from the model's
# token pricing. Nothing is inferred and no admin flips a model on (section S). This file pins that
# declaration at the CLI, and what the NODE then does: take image or video jobs, ask its upstream
# through the adapter for its modality, KEEP the generated files on its own disk (founder ruling 7:
# the broker does not host media), and stream a file to the broker only when the broker asks for it
# on a caller's behalf. The node is never the caller's trust boundary: the broker re-measures every
# byte as it streams (image_results.feature, video_results.feature, media_delivery.feature). Above
# all the node must never: leak its upstream key, forward a caller's raw body, retry a paid upstream
# call, fetch a file from a private address, serve a file it did not generate, or spend past its
# owner's budget.
#
# Ground truth (read 2026-12-09 on origin/main e6904543c):
#   cmd/rogerai/main.go       cmdShare and its flags: --model, --upstream, --upstream-key,
#                             --modality (closed enum check via ModelOffer.ValidModality, today
#                             "want tts or stt (or chat)"), --price-in/--price-out, --curated,
#                             --at-cost, --upstream-price-in/out, --yes; the search guard that
#                             refuses --modality search without --search (share_search.go)
#   cmd/rogerai/onboard.go    the existing interactive confirm pattern and its --yes bypass
#   internal/agent/agent.go   serveCtx: cleanUpstreamPath + isAllowedUpstreamPath (the node-side
#                             trust boundary; pathChat, pathTranscribe, pathSearch consts near
#                             agent.go:1051), the modality-vs-path check (agent.go:973),
#                             redactUpstreamKey (station.RedactKey), cancelledResult (499 on a
#                             broker cancel), ShareNodeID (the per-share node identity)
#   internal/detect           what detection can learn from an upstream's model list
#   cmd/rogerai-broker/tunnel.go  agentPoll / agentPollMulti (the node dials out and long-polls
#                             for work), agentStream (the node streams chunks back, today one read
#                             of 8 KiB per publish): the outbound connection a content fetch rides,
#                             so the node's address never reaches a caller
#   internal/netpriv/vet.go   VetIP, ParseLooseIP: the address guard of the resolve-then-dial
#                             SSRF guard specced in features/answers/fetch_hardening.feature
#                             (internal/harness/fetch.go vetAndPin calls it), reused here without
#                             linking the harness (docs/media-api.md RR12)
#   features/search/node_bridge.feature  N2 (key never leaves the node), N3 (one call, no retry)
#   features/search/owner_required.feature  OR2 (`roger share` says to log in first)
#   features/voice/relay_allowlist.feature  (the node is the trust boundary for its local routes)
#   OpenRouter live test 2026-12-08: images answered on POST /api/v1/images (b64_json), not on
#                             /chat/completions for qwen/qwen-image-3
#
# DECISIONS PINNED BY THIS SPEC (await founder approval):
#   S1  a model serves media only with an explicit --media flag: image, video or image,video. No
#       default, nothing inferred. A share without --media is exactly today's share.
#   S2  --media needs its media pricing: image needs --sizes, --price-per-mp and --min-per-image;
#       video needs --resolution, --max-seconds, --price-per-second and --min-per-clip (--audio
#       optional). Any missing: the share refuses to start and names every missing flag. A media
#       price or shape flag without --media is refused too.
#   S3  token prices (--price-in, --price-out) never apply to media; media prices never apply to text.
#   S4  in a terminal, the first share with a given media declaration asks for confirmation once,
#       showing what is served, media prices next to token prices, the price of one 1024x1024 image
#       and of one 5-second clip, and that RogerAI does not screen generated output. --yes confirms
#       for scripts. The declaration is saved with the share's config: restarts keep it without
#       asking; a changed declaration asks again; --media none turns media off.
#   S5  detection may SUGGEST media, never enable it.
#   S6  a model that does text and media is shared once. The CLI registers the text offer as today
#       and the media offer(s) under a sibling node identity derived from the share's own.
#   N1  share syntax is section S.
#   N2  upstream adapters: "openai-images" for image, "openrouter-videos" for video (create, poll
#       every 5 s, fetch the file). The upstream value is the EXACT endpoint URL the node posts to,
#       so no path is guessed. Gemini image models use "openai-images" on the images route too
#       (verified live 2026-12-09); there is no chat-image adapter. ComfyUI is a later phase.
#   N9  size mapping: for model families that refuse pixel sizes (x-ai/grok-imagine-image-*,
#       black-forest-labs/flux-3-*; live 400s 2026-12-09) the adapter sends resolution (tier named
#       by the declared size's long side) plus aspect_ratio (W:H reduced) instead of size. The table
#       is a node constant matched on the model id prefix. An unmappable declared size is refused at
#       share time. The broker meters received pixels, capped at the requested size.
#   N10 always-audio upstreams (x-ai/grok-imagine-video-1.5-lite, live 2026-12-09): detection
#       suggests --audio, and a share of one without --audio is refused, because R3 would make
#       every silent clip unusable.
#   N3  the node builds the upstream body from the broker's job fields only and pins size or
#       resolution to the offer. It never sends the caller's raw body. A video body carries the
#       prompt, the seconds, the offer's resolution, the job's aspect and, where the upstream has
#       one, its audio setting (field names written in after live check L1, 2026-12-12). A job
#       whose aspect, resolution or audio the offer does not declare is refused, nothing called.
#   N4  one upstream call per job (video: one create, then polls). No retry. The node gives up at
#       the job's run deadline for images (5 min). For video it stops polling 13 min after
#       dispatch (founder ruling 2026-12-12), leaving 2 min of the broker's 15 min run deadline
#       to download and hash; a cost reported by then is recorded as unrecovered.
#   N5  a file URL from the upstream is fetched over https only, to a public address only, at
#       most 3 redirects under the same rule, dial pinned to the vetted address. The node never
#       follows the upstream's polling_url: it polls GET {upstream}/{id} built from its configured
#       upstream, the id checked against a strict pattern, the key sent only to that origin
#       (founder ruling 2026-12-12).
#   N11 one share cannot serve image and video for now (founder ruling 2026-12-12): --media
#       image,video (in any order, with or without text) is refused with "share image and video
#       in two runs for now". The "--media accepts only known members" rows for image and video
#       together say so (V5).
#   P5  (CLI side) --aspects lists the shapes a video share makes, from 16:9, 9:16 and 1:1,
#       default 16:9 (2026-12-12, proposed with V0). The aspect never changes the price.
#   N6  the upstream key never leaves the node.
#   N7  the node keeps each generated file in its own media directory for 24 h after the job is
#       ready, then deletes it, with an owner-set disk cap. Full: it takes no media jobs until
#       space frees.
#   N8  --daily-budget USD caps the node's own upstream spend per UTC day. Reached: it takes no
#       media jobs until the next UTC day. A curated media share must set one.
#   D3  (node side) the node serves a stored file only to the broker, over its own outbound
#       connection, only for a job it served, by job id and file index.
#   Z2  (node side) a file streams to the broker as chunk POSTs of at most 8 MiB, each carrying its
#       byte offset; the node sends the next chunk only after the broker acknowledges the last.
#   Z5  model ids are the full upstream id everywhere ("qwen/qwen-image-3").
#   Z7  (node side) media files are written owner-only (0600) in an owner-only directory (0700) and
#       deleted at 24 h.
#   P7  (CLI side) the media offer is registered under its own node identity, never inside the
#       node's text registration.
#   P8  (CLI side) a media share needs `roger login` and says so before anything else.
#
# PINNED HERE (detail section S leaves to the spec):
#   - "text" may be named in the list (--media text,image) to share the text side of a model that
#     does both. --media image alone serves NO text offer, and then --price-in / --price-out are
#     refused (S3). Without --media the share is text only, exactly as today.
#   - when a share serves text and media, --upstream is the text endpoint and --media-upstream is
#     the media endpoint (required). When a share serves media only, --upstream is the media
#     endpoint.
#   - the sibling node identity is the share's node id with "-media" appended, stable across
#     restarts, registered separately.
#   - free media is allowed only explicitly: --price-per-mp 0 --min-per-image 0 (or the video pair).
#   - outside a terminal, --media without --yes refuses: a script must confirm deliberately too.
#   - `roger share --modality image|video` is refused with a hint to use --media.
#
# RESOLVED FROM v2: the --modality image|video syntax is replaced by --media (S1); a media share's
# prices are required, no longer defaulted to 0 (S2); chunked uploads with offsets (Z2).
#
# OPEN (needs a founder ruling):
#   OPEN-7  search runs one check query before going on air (share_cli C5). A media check is a
#           real paid generation. This spec does NOT run one; the node goes on air untested.
#   OPEN-13 RESOLVED 2026-12-09 (live): create is POST /api/v1/videos (202 with id and polling_url),
#           poll is GET /api/v1/videos/{id} until status "completed", the file is at the result's
#           unsigned_urls (/api/v1/videos/{id}/content?index=0, needs the key).
#   OPEN-14 resolved 2026-12-09 (founder): the default disk cap when --media-disk-cap is omitted is 20 GiB.
#   OPEN-19 the "text" member of --media and the --media-upstream flag (pinned above) are this
#           spec's reading of S6. The endpoint question is resolved: a Gemini image model's
#           media side answers on /api/v1/images (live 2026-12-09).

@media @node @security
Feature: A model serves media only when its operator declares it with media prices, and the node then serves it safely

  Rule: media is declared explicitly with --media, never inferred (S1, S5)

    Scenario: A share without --media is exactly today's share
      Given roger is logged in as "@acme"
      When the provider runs "roger share gpt-oss-20b --upstream http://127.0.0.1:8060/v1 --price-in 0.1 --price-out 0.4"
      Then the node registers one text offer "gpt-oss-20b" exactly as a broker built before media expects
      And no media offer and no sibling node identity is registered

    Scenario: An image share registers an image offer with its sizes, price and minimum
      Given roger is logged in as "@house"
      When the provider runs "roger share qwen/qwen-image-3 --media image --sizes 1024x1024,1536x1024 --price-per-mp 0.007 --min-per-image 0.03 --upstream https://openrouter.ai/api/v1/images --upstream-key k --yes"
      Then the node registers an offer "qwen/qwen-image-3" with modality "image"
      And the offer's sizes are "1024x1024" then "1536x1024"
      And its price_out is 7000 per 1,000,000 megapixels, its min_per_image is 0.03 and its price_in is 0
      And no text offer is registered for "qwen/qwen-image-3"

    Scenario: A video share registers one tier with its price and minimum
      Given roger is logged in as "@house"
      When the provider runs "roger share alibaba/wan-3.0 --media video --resolution 720p --max-seconds 10 --price-per-second 0.14 --min-per-clip 0.5 --upstream https://openrouter.ai/api/v1/videos --upstream-key k --yes"
      Then the node registers an offer "alibaba/wan-3.0" with modality "video", resolution "720p", audio false and max_seconds 10
      And its price_out is 140000 per 1,000,000 seconds and its min_per_clip is 0.5

    Scenario: --audio marks the tier as carrying sound
      Given roger is logged in as "@house"
      When the provider runs "roger share alibaba/wan-3.0 --media video --resolution 1080p --max-seconds 5 --audio --price-per-second 0.25 --min-per-clip 1 --upstream https://openrouter.ai/api/v1/videos --upstream-key k --yes"
      Then the node registers an offer with audio true

    Scenario: Detection suggests --audio for an upstream that always returns sound (N10)
      Given roger is logged in as "@house"
      When the provider runs "roger share x-ai/grok-imagine-video-1.5-lite --media video --resolution 480p --max-seconds 10 --price-per-second 0.022 --min-per-clip 0.11 --upstream https://openrouter.ai/api/v1/videos --upstream-key k --yes"
      Then the share exits non-zero before registering anything
      And the message says "x-ai/grok-imagine-video-1.5-lite always returns sound: add --audio (a silent offer would make every clip unusable)"

    Scenario: An always-audio upstream shared with --audio registers an audio tier (N10)
      Given roger is logged in as "@house"
      When the provider runs "roger share x-ai/grok-imagine-video-1.5-lite --media video --resolution 480p --max-seconds 10 --audio --price-per-second 0.022 --min-per-clip 0.11 --upstream https://openrouter.ai/api/v1/videos --upstream-key k --yes"
      Then the node registers an offer "x-ai/grok-imagine-video-1.5-lite" with modality "video", resolution "480p", audio true and max_seconds 10

    Scenario: A model not on the always-audio list may be shared silent (N10)
      Given roger is logged in as "@house"
      When the provider runs "roger share alibaba/wan-3.0 --media video --resolution 720p --max-seconds 10 --price-per-second 0.14 --min-per-clip 0.5 --upstream https://openrouter.ai/api/v1/videos --upstream-key k --yes"
      Then the node registers an offer with audio false
      # R3 is unchanged. If this upstream returns sound anyway, every clip is unusable and the
      # underwater rule (curated_media C2) takes the station off air.

    Scenario: The always-audio list matches the full model id exactly (N10)
      Given the always-audio list holds "x-ai/grok-imagine-video-1.5-lite"
      Then "X-AI/grok-imagine-video-1.5-lite", "x-ai/grok-imagine-video-1.5" and "grok-imagine-video-1.5-lite" are not on it

    @later
    Scenario: One share can declare both image and video for the same model
      Given roger is logged in as "@house"
      When the provider runs a share of "x-ai/grok-imagine" with --media image,video and every image and video flag
      Then the sibling node identity registers one image offer and one video offer for "x-ai/grok-imagine"
      # Deferred by founder ruling 2026-12-12 (N11) until the node routes each job path to its offer.

    Scenario Outline: A share of image and video together is refused for now (N11)
      Given roger is logged in as "@house"
      When the provider runs a share of "x-ai/grok-imagine" with "--media <value>" and every image and video flag
      Then the share exits non-zero before registering anything
      And the message says "share image and video in two runs for now"

      Examples:
        | value            |
        | image,video      |
        | video,image      |
        | text,image,video |

    Scenario Outline: --aspects declares the shapes a video share makes
      Given roger is logged in as "@house"
      When the provider runs a complete "--media video" share of "alibaba/wan-3.0" at 720p with <flag>
      Then <outcome>

      Examples:
        | flag                    | outcome                                                          |
        | no --aspects            | the offer lists aspects "16:9"                                   |
        | --aspects 16:9,9:16     | the offer lists aspects "16:9" and "9:16"                        |
        | --aspects 1:1           | the offer lists aspects "1:1"                                    |
        | --aspects 16:9,16:9     | the share exits non-zero: 16:9 is listed twice                   |
        | --aspects 4:3           | the share exits non-zero: aspect 4:3: use 16:9, 9:16 or 1:1      |
        | --aspects 16:9,         | the share exits non-zero: --aspects needs 16:9, 9:16 or 1:1      |

    Scenario Outline: --modality image or video is refused with a pointer to --media
      Given roger is logged in as "@acme"
      When the provider runs "roger share m --modality <modality> --upstream https://u/x"
      Then the command exits non-zero
      And the message says "to serve generated media, use --media <modality> with its prices"
      And nothing is registered

      Examples:
        | modality |
        | image    |
        | video    |

    Scenario: The --modality error lists only the non-media modalities and names --media
      When the provider runs "roger share m --modality music --upstream https://u/v1"
      Then the command exits non-zero
      And the message lists tts, stt and search as the modalities --modality accepts
      And it says generated media is declared with --media

    Scenario Outline: --media accepts only known members, each at most once
      Given roger is logged in as "@acme"
      When the provider runs a share with "--media <value>" and every flag the known members need
      Then the command <outcome>

      Examples:
        | value             | outcome                                              |
        | image             | starts                                               |
        | video             | starts                                               |
        | image,video       | exits non-zero: share image and video in two runs for now |
        | video,image       | exits non-zero: share image and video in two runs for now |
        | text,image        | starts                                               |
        | text,video        | starts                                               |
        | text,image,video  | exits non-zero: share image and video in two runs for now |
        | none              | starts with no media offer                           |
        | Image             | exits non-zero naming "Image"                        |
        | images            | exits non-zero naming "images"                       |
        | image,image       | exits non-zero: image is listed twice                |
        | text              | exits non-zero: --media text alone is a plain share, drop --media |
        | audio             | exits non-zero naming "audio"                        |
        | image,none        | exits non-zero: none cannot be combined              |
        |                   | exits non-zero: --media needs a value                |
        | image, video      | exits non-zero naming " video"                       |

    Scenario Outline: Detection may suggest media, never enable it (S5)
      Given roger is logged in as "@acme"
      And the upstream's model list says "<model>" outputs <outputs>
      When the provider runs "roger share <model> --upstream https://u/v1" with no --media
      Then no media offer is registered
      And the output <suggestion>

      Examples:
        | model                         | outputs        | suggestion                                                       |
        | google/gemini-3.1-flash-image | text and image | suggests "this model can make images: add --media text,image and its image prices to serve them" |
        | qwen/qwen-image-3             | image          | suggests "this model makes images: share it with --media image and its image prices" |
        | x-ai/grok-imagine-video-1.5   | video          | suggests "this model makes video: share it with --media video and its video prices" |
        | gpt-oss-20b                   | text           | suggests nothing about media                                     |

    Scenario: A suggestion never registers anything by itself, even with --yes
      Given the upstream's model list says "qwen/qwen-image-3" outputs image
      When the provider runs "roger share qwen/qwen-image-3 --upstream https://u/v1 --yes" with no --media
      Then no media offer is registered

    Scenario: Detection never adds --media to a saved share config
      Given a saved text share of "google/gemini-3.1-flash-image"
      When the upstream later reports that the model outputs images
      Then the saved config still has no media declaration

  Rule: --media requires its own pricing and shape, and media flags require --media (S2)

    Scenario Outline: A media share missing any required flag refuses and names every missing one
      Given roger is logged in as "@house"
      When the provider runs "roger share m --upstream https://u/x --yes <args>"
      Then the command exits non-zero
      And the message names exactly <missing>
      And nothing is registered

      Examples:
        | args                                                                              | missing                                                |
        | --media image                                                                     | --sizes, --price-per-mp and --min-per-image            |
        | --media image --sizes 1024x1024                                                   | --price-per-mp and --min-per-image                     |
        | --media image --sizes 1024x1024 --price-per-mp 0.007                              | --min-per-image                                        |
        | --media image --price-per-mp 0.007 --min-per-image 0.03                           | --sizes                                                |
        | --media video                                                                     | --resolution, --max-seconds, --price-per-second and --min-per-clip |
        | --media video --resolution 720p --max-seconds 10                                  | --price-per-second and --min-per-clip                  |
        | --media video --resolution 720p --max-seconds 10 --price-per-second 0.14          | --min-per-clip                                         |
        | --media video --price-per-second 0.14 --min-per-clip 0.5 --max-seconds 10         | --resolution                                           |
        | --media image,video --sizes 1024x1024 --price-per-mp 0.007 --min-per-image 0.03   | --resolution, --max-seconds, --price-per-second and --min-per-clip |

    Scenario Outline: A media price or shape flag without --media is refused
      Given roger is logged in as "@acme"
      When the provider runs "roger share m --upstream https://u/v1 <flag>"
      Then the command exits non-zero
      And the message says "<flag-name> is a media setting: add --media to serve generated media"
      And nothing is registered

      Examples:
        | flag                       | flag-name           |
        | --price-per-mp 0.007       | --price-per-mp      |
        | --min-per-image 0.03       | --min-per-image     |
        | --price-per-second 0.14    | --price-per-second  |
        | --min-per-clip 0.5         | --min-per-clip      |
        | --sizes 1024x1024          | --sizes             |
        | --resolution 720p          | --resolution        |
        | --max-seconds 10           | --max-seconds       |
        | --audio                    | --audio             |
        | --media-upstream https://u/images | --media-upstream |
        | --media-disk-cap 20GiB     | --media-disk-cap    |

    Scenario Outline: A flag for the other media modality is refused
      Given roger is logged in as "@house"
      When the provider runs a complete "--media <declared>" share that also passes "<flag>"
      Then the command exits non-zero
      And nothing is registered

      Examples:
        | declared | flag                     |
        | image    | --price-per-second 0.1   |
        | image    | --min-per-clip 0.5       |
        | image    | --resolution 720p        |
        | image    | --max-seconds 5          |
        | image    | --audio                  |
        | video    | --price-per-mp 0.01      |
        | video    | --min-per-image 0.01     |
        | video    | --sizes 1024x1024        |

    Scenario Outline: Shape flags are validated
      Given roger is logged in as "@house"
      When the provider runs a complete media share whose <flag> is <value>
      Then the command exits non-zero
      And the message says "<reason>"
      And nothing is registered

      Examples:
        | flag           | value                 | reason                                              |
        | --sizes        | 1023x1024             | size 1023x1024: each side must be a multiple of 8   |
        | --sizes        | 128x128               | size 128x128: each side must be 256 to 4096         |
        | --sizes        | 4104x4096             | size 4104x4096: each side must be 256 to 4096       |
        | --sizes        | 1024x1024,1024x1024   | size 1024x1024 is listed twice                      |
        | --sizes        | 1024                  | size 1024: write it as WIDTHxHEIGHT                 |
        | --sizes        | 9 sizes               | at most 8 sizes                                     |
        | --resolution   | 4k                    | resolution 4k: use 480p, 720p or 1080p              |
        | --resolution   | 720P                  | resolution 720P: use 480p, 720p or 1080p            |
        | --max-seconds  | 0                     | --max-seconds must be 1 to 60                       |
        | --max-seconds  | 61                    | --max-seconds must be 1 to 60                       |
        | --max-seconds  | 2.5                   | --max-seconds must be a whole number                |

    Scenario Outline: Media prices are given in people's units and stored per 1M
      Given roger is logged in as "@house"
      When the provider runs a complete "--media <modality>" share with "<price>"
      Then the registered price_out is <stored> credits per 1,000,000 units
      And the registered <minfield> is <min>
      And the registered price_in is 0

      Examples:
        | modality | price                                        | stored  | minfield      | min   |
        | image    | --price-per-mp 0.007 --min-per-image 0.03    | 7000    | min_per_image | 0.03  |
        | image    | --price-per-mp 0.007 --min-per-image 0       | 7000    | min_per_image | 0     |
        | image    | --price-per-mp 1 --min-per-image 1           | 1000000 | min_per_image | 1     |
        | image    | --price-per-mp 0 --min-per-image 0           | 0       | min_per_image | 0     |
        | video    | --price-per-second 0.14 --min-per-clip 0.5   | 140000  | min_per_clip  | 0.5   |
        | video    | --price-per-second 2 --min-per-clip 20       | 2000000 | min_per_clip  | 20    |
        | video    | --price-per-second 0 --min-per-clip 0        | 0       | min_per_clip  | 0     |

    Scenario Outline: A price or minimum outside its range is refused before registering
      Given roger is logged in as "@house"
      When the provider runs a complete "--media <modality>" share whose <flag> is <value>
      Then the command exits non-zero
      And the message names the limit

      Examples:
        | modality | flag               | value    |
        | image    | --price-per-mp     | -0.01    |
        | image    | --price-per-mp     | 1.000001 |
        | image    | --price-per-mp     | NaN      |
        | image    | --price-per-mp     | Inf      |
        | image    | --price-per-mp     | abc      |
        | image    | --price-per-mp     |          |
        | image    | --min-per-image    | -0.001   |
        | image    | --min-per-image    | 1.01     |
        | video    | --price-per-second | 2.01     |
        | video    | --price-per-second | -0.1     |
        | video    | --min-per-clip     | 20.01    |
        | video    | --min-per-clip     | -1       |

  Rule: token prices are for text and media prices are for media (S3)

    Scenario: A media-only share refuses token prices
      Given roger is logged in as "@house"
      When the provider runs a complete "--media image" share of "qwen/qwen-image-3" that also passes "--price-in 1 --price-out 5"
      Then the command exits non-zero
      And the message says "--price-in and --price-out price text; this share serves no text. Add text to --media to share the text side too"

    Scenario: A text-and-media share applies each price to its own offer only
      Given roger is logged in as "@acme"
      When the provider runs "roger share google/gemini-3.1-flash-image --media text,image --upstream https://openrouter.ai/api/v1/chat/completions --media-upstream https://openrouter.ai/api/v1/images --price-in 0.5 --price-out 3 --sizes 1024x1024 --price-per-mp 0.06 --min-per-image 0.07 --yes"
      Then the text offer's price_in is 0.5 and price_out is 3 per 1,000,000 tokens
      And the image offer's price_out is 60000 per 1,000,000 megapixels, min_per_image 0.07 and price_in 0
      And the image offer carries no token price and the text offer carries no media field

    Scenario: A text-and-media share needs a media endpoint of its own
      Given roger is logged in as "@acme"
      When the provider runs a complete "--media text,image" share without --media-upstream
      Then the command exits non-zero
      And the message says "a share serving text and media needs --media-upstream for the media endpoint"

    Scenario: Changing a token price never changes a media price, and the other way round
      Given a running text-and-media share of "google/gemini-3.1-flash-image"
      When the owner changes only --price-out and restarts the share
      Then the image offer's price_out and min_per_image are unchanged
      And the media declaration is not asked to be confirmed again

  Rule: one deliberate confirmation, then the declaration is saved (S4)

    Scenario: The first media share in a terminal shows what it will serve and asks once
      Given roger is logged in as "@acme" in an interactive terminal
      When the provider runs "roger share google/gemini-3.1-flash-image --media text,image --upstream https://openrouter.ai/api/v1/chat/completions --media-upstream https://openrouter.ai/api/v1/images --price-in 0.5 --price-out 3 --sizes 1024x1024 --price-per-mp 0.06 --min-per-image 0.07"
      Then before anything is registered the terminal shows:
        """
        This share will serve generated images for google/gemini-3.1-flash-image.
          text   0.50 in / 3.00 out per 1M tokens
          image  0.06 per megapixel, at least 0.07 per image
                 one 1024x1024 image costs 0.07
        RogerAI does not screen generated images or video.
        Serve generated media from this model? [y/N]
        """
      And nothing is registered until the provider answers

    Scenario Outline: The confirmation shows the per-image and per-clip price with the minimum applied
      Given roger is logged in as "@house" in an interactive terminal
      When the provider runs a complete "--media <modality>" share with "<price>"
      Then the confirmation shows "<line>"

      Examples:
        | modality | price                                       | line                              |
        | image    | --price-per-mp 0.007 --min-per-image 0.03   | one 1024x1024 image costs 0.03    |
        | image    | --price-per-mp 0.06 --min-per-image 0.01    | one 1024x1024 image costs 0.06    |
        | image    | --price-per-mp 0 --min-per-image 0          | one 1024x1024 image costs 0 (free) |
        | video    | --price-per-second 0.14 --min-per-clip 0.5  | one 5-second clip costs 0.70      |
        | video    | --price-per-second 0.08 --min-per-clip 0.5  | one 5-second clip costs 0.50      |
        | video    | --price-per-second 0.1 --min-per-clip 0.5   | one 5-second clip costs 0.50      |
      # per image = max(min_per_image, price_per_mp x 1 MP); per clip = max(min_per_clip, price_per_second x 5).

    Scenario: A video share's confirmation states its tier and the screening line
      Given roger is logged in as "@house" in an interactive terminal
      When the provider runs a complete "--media video" share of "alibaba/wan-3.0" at 720p, max 10 seconds, without audio
      Then the confirmation shows "video  720p, no audio, up to 10 seconds"
      And it shows "RogerAI does not screen generated images or video."

    Scenario Outline: Only a yes registers media
      Given the first media confirmation is on screen
      When the provider answers "<answer>"
      Then <outcome>

      Examples:
        | answer | outcome                                                        |
        | y      | the media offer is registered                                  |
        | yes    | the media offer is registered                                  |
        | Y      | the media offer is registered                                  |
        | n      | nothing is registered and the command exits non-zero           |
        |        | nothing is registered and the command exits non-zero           |
        | maybe  | nothing is registered and the command exits non-zero           |

    Scenario: Declining a text-and-media share registers neither side
      Given the first confirmation for a "--media text,image" share is on screen
      When the provider answers "n"
      Then neither the text offer nor the image offer is registered

    Scenario: --yes confirms for scripts and shows the same summary without asking
      Given roger is logged in as "@house" in an interactive terminal
      When the provider runs a complete "--media image" share with --yes
      Then the summary is printed once
      And the media offer is registered without a question

    Scenario: Outside a terminal, --media without --yes refuses
      Given roger is logged in as "@house" with no interactive terminal
      When the provider runs a complete "--media image" share without --yes
      Then the command exits non-zero
      And the message says "serving generated media needs confirmation: run in a terminal or pass --yes"
      And nothing is registered

    Scenario: The declaration is saved with the share config and restarts keep it without asking
      Given a confirmed "--media image" share of "qwen/qwen-image-3"
      When the share restarts from its saved config, by the owner or by a service manager
      Then the same image offer is registered with the same sizes, price and minimum
      And no confirmation is asked

    Scenario Outline: A changed declaration asks again
      Given a confirmed and saved "--media image" share of "qwen/qwen-image-3" at 0.007 per MP, minimum 0.03
      When the owner restarts it with <change> in an interactive terminal
      Then the confirmation is shown again before anything new is registered

      Examples:
        | change                                   |
        | --price-per-mp 0.01                      |
        | --min-per-image 0.02                     |
        | --sizes 1024x1024,1536x1024              |
        | --media image,video and the video flags  |
        | --media-upstream https://other/images    |

    Scenario: A changed declaration from a script without --yes keeps media off
      Given a confirmed and saved "--media image" share
      When a service manager restarts it with --min-per-image 0.02 and no --yes and no terminal
      Then the command exits non-zero
      And the saved declaration is unchanged

    Scenario: --media none turns media off and is saved
      Given a confirmed and saved "--media text,image" share of "google/gemini-3.1-flash-image"
      When the owner restarts it with --media none
      Then the sibling media node identity deregisters its image offer
      And the text offer stays on air unchanged
      And the saved config has no media declaration, so later restarts register no media

    Scenario: --media none on a media-only share leaves nothing to serve
      Given a confirmed and saved "--media image" share of "qwen/qwen-image-3"
      When the owner restarts it with --media none
      Then the image offer is deregistered
      And the command says there is nothing left to share and exits

    Scenario: The saved declaration file is owner-only
      When a media declaration is saved
      Then the share config file holding it is readable and writable only by the owner's user
      And it holds no upstream key in clear text beyond what today's share config already holds

  Rule: a model that does text and media is shared once (S6, P7, P8)

    Scenario: The media side registers under a sibling node identity derived from the share's own
      Given roger is logged in as "@acme"
      When the provider runs a confirmed text-and-media share of "google/gemini-3.1-flash-image" whose node id is "acme-google-gemini-3-1-flash-image"
      Then the text offer is registered under "acme-google-gemini-3-1-flash-image"
      And the image offer is registered under "acme-google-gemini-3-1-flash-image-media"
      And no registration contains both a media offer and a non-media offer

    Scenario: The sibling identity is stable across restarts
      Given a text-and-media share whose media identity is "acme-m-media"
      When the share restarts
      Then the media offer registers again as "acme-m-media"

    Scenario: The operator handles one command and one process
      When the provider runs a confirmed text-and-media share
      Then one roger process serves both the text and the media jobs
      And "roger share status" shows both offers under one share

    Scenario: A media-only share registers under the media identity only
      When the provider runs a confirmed "--media image" share of "qwen/qwen-image-3" whose node id is "house-qwen-qwen-image-3"
      Then the image offer is registered under "house-qwen-qwen-image-3-media"
      And nothing is registered under "house-qwen-qwen-image-3"

    Scenario: A broker that refuses the media registration leaves the text side on air
      Given a broker that predates media, or one that refuses this owner's media offers
      When the provider runs a confirmed text-and-media share
      Then the text offer is registered and on air exactly as without --media
      And the command reports that the media side was refused, with the broker's reason

    Scenario: Media offers on one machine do not disturb its other shares
      Given a machine already sharing chat model "gpt-oss-20b"
      When the provider adds an image share and the broker refuses it
      Then "gpt-oss-20b" stays on air unchanged

    Scenario: A media share needs a signed-in owner and says so first
      Given roger is not logged in
      When the provider runs "roger share m --media image --sizes 1024x1024 --price-per-mp 0.007 --min-per-image 0.03 --upstream https://u/images --yes"
      Then the command exits non-zero
      And the message says "a media station needs a signed-in owner: run `roger login` first"
      And the message comes before any flag or upstream check
      And nothing is registered

    Scenario: A text-and-media share by a signed-out owner registers neither side
      Given roger is not logged in
      When the provider runs a complete "--media text,image" share
      Then the command exits non-zero with the login message
      And no text offer is registered either
      # A deliberate media declaration that silently fell back to text only would surprise the owner.

    Scenario Outline: The media endpoint must be explicit and https
      Given roger is logged in as "@house"
      When the provider runs a complete "--media image" share with upstream "<upstream>"
      Then the command <outcome>

      Examples:
        | upstream                                | outcome                                              |
        | https://openrouter.ai/api/v1/images     | starts                                               |
        | http://openrouter.ai/api/v1/images      | exits non-zero: the media upstream must be https     |
        |                                         | exits non-zero: an image station needs an explicit upstream |

  Rule: the node routes each job to the right adapter and nowhere else (N2, N3)

    Scenario Outline: The media paths join the node's allowlist, bound to the share's modality
      Given a share node serving <modality> offer "m"
      When the broker relays a job with path "<path>" for model "m"
      Then the node <outcome>

      Examples:
        | modality | path                     | outcome                                          |
        | image    | /v1/images/generations   | calls its image adapter once                     |
        | image    | /v1/videos               | refuses the job with 404 and calls nothing       |
        | image    | /v1/chat/completions     | refuses the job with 404 and calls nothing       |
        | image    | /v1/audio/speech         | refuses the job with 404 and calls nothing       |
        | image    | /v1/search               | refuses the job with 404 and calls nothing       |
        | image    | /v1/images/edits         | refuses the job with 404 and calls nothing       |
        | image    | /v1/images/variations    | refuses the job with 404 and calls nothing       |
        | video    | /v1/videos               | calls its video adapter once                     |
        | video    | /v1/images/generations   | refuses the job with 404 and calls nothing       |
        | video    | /v1/chat/completions     | refuses the job with 404 and calls nothing       |
        | chat     | /v1/images/generations   | refuses the job with 404 and calls nothing       |
        | chat     | /v1/videos               | refuses the job with 404 and calls nothing       |
        | tts      | /v1/images/generations   | refuses the job with 404 and calls nothing       |
        | search   | /v1/videos               | refuses the job with 404 and calls nothing       |

    Scenario Outline: Path tricks are cleaned before the allowlist check
      Given a share node serving image offer "m"
      When the broker relays a job with path "<path>"
      Then the node refuses the job with 404 and calls nothing

      Examples:
        | path                                   |
        | /v1/images/generations/../../agents/x  |
        | /v1/images/generations?x=1             |
        | /v1/images/generations#frag            |
        | /V1/IMAGES/GENERATIONS                 |
        | //v1/images/generations                |
        | /v1/images/generations%2f..%2fmcp      |
        | /v1/images/./generations/../edits      |

    Scenario Outline: The node posts to exactly the endpoint it was given
      Given a share node serving <modality> offer "m" with upstream "<upstream>"
      When a <modality> job arrives
      Then the node sends one POST to "<upstream>" and to no other path

      Examples:
        | modality | upstream                                  |
        | image    | https://openrouter.ai/api/v1/images       |
        | image    | https://up.example/v1/images/generations  |
        | video    | https://openrouter.ai/api/v1/videos       |

    Scenario: The video adapter creates one upstream job and polls it
      Given a share node serving video offer "m" with upstream "https://up.example/api/v1/videos"
      When a video job arrives
      Then the node sends one create POST to "https://up.example/api/v1/videos"
      And it polls that upstream job every 5 seconds until it finishes or the run deadline passes

    Scenario: The image upstream body is built from the job's fields only
      Given a share node serving image offer "qwen/qwen-image-3" with sizes "1024x1024,1536x1024"
      When an image job arrives with prompt "a cat", n 2 and size "1536x1024"
      Then the upstream body is exactly model "qwen/qwen-image-3", prompt "a cat", n 2, size "1536x1024" and response_format "b64_json"

    Scenario: Fields a caller might smuggle never reach the upstream
      Given a share node serving image offer "m"
      When an image job arrives whose body also carries "user", "style", "quality", "seed", "webhook", "callback_url", "api_key", "model": "openai/gpt-image-2", "provider" and "max_price"
      Then none of those keys or values are in the upstream body
      And the upstream model is the offer's model "m"

    Scenario Outline: A size outside the offer is refused by the node too
      Given a share node serving image offer "m" with sizes "1024x1024"
      When an image job arrives with size "<size>"
      Then the node refuses the job and calls nothing

      Examples:
        | size      |
        | 1536x1024 |
        | 4096x4096 |
        | 1024x1025 |
        | 1024      |
        |           |
      # The broker fills the offer default before dispatch. A job without a size is malformed.

    Scenario Outline: n outside 1 to 4 is refused by the node
      Given a share node serving image offer "m"
      When an image job arrives with n <n>
      Then the node refuses the job and calls nothing

      Examples:
        | n   |
        | 0   |
        | 5   |
        | -1  |
        | 100 |

    Scenario: The video upstream body pins the offer's tier
      Given a share node serving video offer "m" at "720p" without audio and max_seconds 10
      When a video job arrives with prompt "waves", seconds 5 and aspect "16:9"
      Then the upstream body carries prompt "waves", 5 seconds, resolution "720p", aspect "16:9" and no audio
      And it carries nothing else from the job
      # The upstream's field names for the aspect and the sound are written in after live check L1.

    Scenario Outline: A video job asking beyond the tier is refused by the node
      Given a share node serving video offer "m" at "720p" without audio and max_seconds 10
      When a video job arrives with <field>
      Then the node refuses the job and calls nothing

      Examples:
        | field                |
        | seconds 11           |
        | seconds 0            |
        | resolution "1080p"   |
        | audio true           |
        | aspect "1:1"         |
        | aspect "4:3"         |
      # The offer here lists aspects "16:9" only.

    Scenario: The upstream never sees who asked
      When an image job arrives for caller pseudonym "u_7f3a" with job id "img_123"
      Then neither "u_7f3a" nor "img_123" appears in the upstream request's URL, headers or body

  Rule: the image adapter maps declared sizes to the upstream's tier and ratio when it refuses pixel sizes (N9)

    Scenario Outline: The upstream body for each model family
      Given a share node serving image offer "<model>" with sizes "<size>"
      When an image job arrives with prompt "a cat", n 1 and size "<size>"
      Then the upstream body's size fields are exactly <fields>

      Examples:
        | model                                  | size      | fields                                         |
        | qwen/qwen-image-3                      | 1024x1024 | size "1024x1024"                               |
        | google/gemini-3.1-flash-image          | 1024x1024 | size "1024x1024"                               |
        | bytedance-seed/seedream-5-0-flash      | 1024x1024 | size "1024x1024"                               |
        | x-ai/grok-imagine-image-2.0            | 1024x1024 | resolution "1K" and aspect_ratio "1:1"         |
        | x-ai/grok-imagine-image-2.0            | 1536x1024 | resolution "1.5K" and aspect_ratio "3:2"       |
        | x-ai/grok-imagine-image-2.0            | 768x1024  | resolution "1K" and aspect_ratio "3:4"         |
        | x-ai/grok-imagine-image-2.0            | 2048x2048 | resolution "2K" and aspect_ratio "1:1"         |
        | black-forest-labs/flux-3-image-klein   | 1024x1024 | resolution "1K" and aspect_ratio "1:1"         |
        | black-forest-labs/flux-3-image         | 1536x1024 | resolution "1.5K" and aspect_ratio "3:2"       |
        | black-forest-labs/flux-3-image         | 4096x4096 | resolution "4K" and aspect_ratio "1:1"         |

    Scenario: A mapped body never also carries size
      Given a share node serving image offer "x-ai/grok-imagine-image-2.0" with sizes "1024x1024"
      When an image job arrives with size "1024x1024"
      Then the upstream body has no "size" key

    Scenario Outline: A declared size that does not map to the family's tiers is refused at share time
      Given roger is logged in as "@house"
      When the provider shares "<model>" with "--media image --sizes <sizes>" and complete image pricing
      Then the share exits non-zero before registering anything
      And the message names the size "<bad>" and lists the tiers "<tiers>"

      Examples:
        | model                                  | sizes              | bad       | tiers                                     |
        | x-ai/grok-imagine-image-2.0            | 1024x1024,1000x1000 | 1000x1000 | 512, 768, 1K, 1.5K, 2K, 4K                |
        | black-forest-labs/flux-3-image-klein   | 2560x2560          | 2560x2560 | 768, 1K, 1.5K, 2K, 4K                     |
        | black-forest-labs/flux-3-image-klein   | 512x512            | 512x512   | 768, 1K, 1.5K, 2K, 4K                     |

    Scenario: Family matching is on the full model id prefix, exact and case-sensitive
      Given the size-mapping table lists the prefixes "x-ai/grok-imagine-image-" and "black-forest-labs/flux-3-"
      Then "x-ai/grok-imagine-image-2.0" and "black-forest-labs/flux-3-image" are mapped
      And "X-AI/grok-imagine-image-2.0", "grok-imagine-image-2.0", "x-ai/grok-4.5" and "black-forest-labs/flux.2-pro" get size

    Scenario: The same declared size always maps to the same body
      Given a share node serving image offer "x-ai/grok-imagine-image-2.0" with sizes "1536x1024"
      When two image jobs arrive with size "1536x1024"
      Then both upstream bodies are byte-identical apart from the prompt

    Scenario: The broker meters the pixels it receives from a mapped upstream, capped at the requested size
      Given a declared image station for "x-ai/grok-imagine-image-2.0" with sizes "1536x1024" at 10000 credits per 1,000,000 megapixels and a minimum of 0.005 per image
      When the upstream returns a 1600x1066 JPEG for a 1536x1024 job
      Then the file is metered at 1536x1024, the requested size
      And when the upstream returns a 1440x960 JPEG for a 1536x1024 job the file is metered at 1440x960
      # R6: 1440x960 is 3:2, within 2% of the request. A ratio more than 2% off is unusable.

  Rule: one upstream call, no retry, bounded by the run deadline (N4)

    Scenario Outline: An upstream failure ends the job, it is never retried
      Given a share node serving image offer "m"
      And the upstream answers <answer>
      When an image job arrives
      Then the node sent exactly one request to the upstream
      And the job ends as a station error with no files kept

      Examples:
        | answer                    |
        | 429 Too Many Requests     |
        | 500 Internal Server Error |
        | 502 Bad Gateway           |
        | 503 with Retry-After 1    |
        | a connection reset        |
        | a TLS handshake failure   |
        | 200 with no data          |
        | 200 with malformed JSON   |
        | 200 with data that is not base64 |

    Scenario Outline: The image upstream is given until the image run deadline
      Given a share node serving image offer "m"
      And the upstream answers after <secs> seconds
      When an image job arrives
      Then the job <outcome>

      Examples:
        | secs | outcome                                         |
        | 75   | is ready with its files kept                    |
        | 239  | is ready with its files kept                    |
        | 241  | ends as a station error at 240 seconds          |
      # SB6 (2026-12-13): the station's image run is 240 s, 60 s inside the broker's 300 s run
      # deadline (media-api.md J6), whose clock starts before the station has the job.

    Scenario: A failed video create is not retried
      Given a share node serving video offer "m"
      And the upstream answers the create with 503
      When a video job arrives
      Then the node sent exactly one create request
      And the job ends as a station error

    Scenario: A failed poll is not a second create
      Given a share node serving video offer "m"
      And the upstream's poll endpoint answers 500 twice and then "completed"
      When a video job arrives
      Then the node sent exactly one create request
      And it kept polling every 5 seconds and fetched the file once

    # SB6 (2026-12-13): 12 minutes after the station received it, which leaves 2 minutes of the
    # station's own 14 minute run, itself 60 s inside the broker's 15 minutes.
    Scenario: A video job is abandoned 12 minutes after the station received it
      Given a share node serving video offer "m"
      And the upstream job never completes
      When a video job arrives
      Then the node stops polling 12 minutes after it received the job, 2 minutes before its own run deadline
      And the job ends as a station error with no files kept

    Scenario: The node polls its own upstream, never the polling_url it is given
      Given a share node serving video offer "m" with upstream "https://up.example/api/v1/videos"
      And the upstream answers the create with id "job_1" and polling_url "https://evil.example/poll/job_1"
      When a video job arrives
      Then every poll goes to "https://up.example/api/v1/videos/job_1"
      And no request is sent to "evil.example"

    Scenario Outline: An upstream job id outside the strict pattern is a station error
      Given a share node serving video offer "m"
      And the upstream answers the create with id "<id>"
      When a video job arrives
      Then the node polls nothing and the job ends as a station error

      Examples:
        | id                 |
        | ../../admin        |
        | job_1?x=1          |
        | job 1              |
        |                    |

    Scenario Outline: The poll interval is 5 seconds, not faster
      Given a share node serving video offer "m"
      And the upstream job completes after <secs> seconds
      When a video job arrives
      Then the node sent at most <polls> poll requests

      Examples:
        | secs | polls |
        | 4    | 1     |
        | 30   | 6     |
        | 300  | 60    |

    Scenario: A broker cancel stops the upstream work
      Given a share node mid-way through an image job
      When the broker cancels the job
      Then the upstream request is aborted
      And the job is reported as cancelled with no files kept

  Rule: the node keeps its own files for 24 hours (N7, D2)

    Scenario: A finished image job keeps its files on the node and reports only their facts
      Given a share node serving image offer "m"
      When an image job with n 2 finishes upstream
      Then the node writes both images to its media directory
      And the job result it sends carries, per file, only its index, sha256, byte length and media type
      And the job result carries no image bytes and no base64

    Scenario: The node-signed receipt carries every file's sha256
      When an image job with n 2 finishes on the node
      Then the receipt the node signs carries the sha256 of file 0 and file 1 in index order

    Scenario: The sha256 the node reports is of the exact bytes it will serve
      When an image job finishes on the node
      Then the sha256 in the receipt equals the sha256 of the bytes the node later streams for that file

    Scenario: Stored files are named by the node, never by the caller or the upstream
      Given an upstream reply whose file name or URL path is "../../.ssh/authorized_keys"
      When the node stores the file
      Then it is stored under a name derived from the job id and file index inside the media directory
      And nothing is written outside the media directory

    Scenario: The media directory and every file in it are private to the node's user (Z7)
      When the node creates its media directory and stores a generated file
      Then the directory's mode is 0700 and the file's mode is 0600
      And both are owned by the node's own user

    Scenario: A media directory that is readable by others is refused at start
      Given an existing media directory with mode 0755
      When the provider starts a media share
      Then the node tightens it to 0700 before storing anything, or exits non-zero if it cannot

    # SB11 (2026-12-13): the broker's 24 hours start at ready, after the node answers. The node
    # keeps its copy 24 hours and 10 minutes from the moment it answers the job (T), so the file
    # is always there for the broker's whole window.
    Scenario Outline: Files are deleted 24 hours and 10 minutes after the node answers, fetched or not
      Given an image job that became ready on the node at T
      When the time is <when>
      Then the job's files are <state>

      Examples:
        | when                  | state                    |
        | T + 1 hour            | kept                     |
        | T + 23 hours 59 min   | kept                     |
        | T + 24 hours          | kept                     |
        | T + 24 hours 9 min    | kept                     |
        | T + 24 hours 10 min   | deleted                  |
        | T + 25 hours          | deleted                  |

    Scenario: A failed, cancelled or abandoned job leaves no files behind
      Given a job that ends as a station error, is cancelled, or passes its run deadline
      Then no file of that job remains in the media directory

    Scenario: Files survive a node restart inside the 24 hours
      Given a ready image job on the node
      When the node restarts within 24 hours
      Then the job's files can still be served and are still deleted at the original 24-hour mark

    # Merge fix 3 (2026-12-12): the 24-hour delete does not wait for the next job. While a share
    # has a media store, the node sweeps it once when the share goes on air and then every 10
    # minutes, idle or not, and the sweep stops when the share stops.
    Scenario: An idle node still deletes its files at the 24-hour mark
      Given a media share on air whose media store holds a file that became ready at T
      When no job and no fetch arrives and the time passes T + 24 hours
      Then the node's own sweep deletes the file within 10 minutes
      And the sweep stops when the share stops

    Scenario: A node that goes on air with expired files deletes them at once
      Given a media store holding a file that became ready more than 24 hours ago
      When the node's media share goes on air
      Then the file is deleted before any job or sweep interval

    Scenario: Files the node does not recognize are never served
      Given a file placed in the media directory by hand
      Then the node never serves it under any job id

    Scenario Outline: The disk cap stops new media work, never deletes early
      Given a share node with --media-disk-cap <cap> and <used> of ready files kept
      When a new media job is offered to the node
      Then the node <outcome>

      Examples:
        | cap    | used     | outcome                                                     |
        | 20GiB  | 1GiB     | takes the job                                               |
        | 20GiB  | 19.9GiB  | takes the job only if its worst-case size still fits        |
        | 20GiB  | 20GiB    | takes no media job and tells the broker it is unavailable   |
        | 1GiB   | 1GiB     | takes no media job and tells the broker it is unavailable   |

    Scenario: A full node resumes once files expire
      Given a share node that stopped taking media jobs because its disk cap was reached
      When enough files pass their 24-hour mark and are deleted
      Then the node takes media jobs again without a restart

    Scenario: A full node never deletes unexpired files to make room
      Given a share node at its disk cap
      Then no ready file younger than 24 hours is deleted to free space

    Scenario Outline: The disk cap flag is validated
      When the provider runs a media share with --media-disk-cap <value>
      Then the command <outcome>

      Examples:
        | value  | outcome                         |
        | 20GiB  | starts                          |
        | 512MiB | starts                          |
        | 0      | exits non-zero                  |
        | -1GiB  | exits non-zero                  |
        | lots   | exits non-zero                  |
        |        | starts with the default (OPEN-14) |

  Rule: the node serves a stored file only to the broker, for its own job (D3)

    Scenario: A content fetch rides the node's outbound connection
      Given a ready image job on the node
      When the broker asks the node for file 0 of that job
      Then the node streams the file to the broker over the connection the node itself opened
      And the node opens no listening port for it

    Scenario Outline: The node refuses a fetch it cannot honestly serve
      Given a ready image job "img_a" with 2 files on the node
      When the broker asks for <request>
      Then the node answers "<answer>" and streams nothing

      Examples:
        | request                                   | answer   |
        | file 2 of "img_a"                         | no such file |
        | file -1 of "img_a"                        | no such file |
        | file "0/../../etc/passwd" of "img_a"      | no such file |
        | file 0 of "img_unknown"                   | no such file |
        | file 0 of a job served by another node    | no such file |
        | file 0 of "img_a" after its 24 hours      | gone     |
        | file 0 of a cancelled job                 | no such file |

    Scenario: A fetch request that did not come through the broker connection is never answered
      Given a ready image job on the node
      When anything other than the broker asks the node for a file
      Then the node serves nothing
      # The node has no inbound media surface at all; the only path is the broker's request on the
      # node's own authenticated outbound connection.

    Scenario: The node streams a file as chunk POSTs of at most 8 MiB, each with its offset (Z2)
      Given a ready 200 MiB video on the node
      When the broker asks for it
      Then the node sends it as 25 chunk POSTs on its outbound connection
      And each chunk carries the job id, the file index and its byte offset
      And no chunk is larger than 8 MiB
      And the offsets are 0, 8388608, 16777216 and so on, with no gap and no overlap
      And the node never reads the whole file into memory

    Scenario Outline: Chunk sizes at the 8 MiB boundary
      Given a ready file of <size> on the node
      When the broker asks for it
      Then the node sends <chunks> chunk POSTs and the last one is <last>

      Examples:
        | size              | chunks | last              |
        | 1 byte            | 1      | 1 byte            |
        | 8 MiB             | 1      | 8 MiB             |
        | 8 MiB plus 1 byte | 2      | 1 byte            |
        | 16 MiB            | 2      | 8 MiB             |
        | 256 MiB           | 32     | 8 MiB             |

    Scenario: The node waits for each chunk to be acknowledged before sending the next (backpressure)
      Given the node is streaming a file to the broker
      And the caller on the other side reads slowly
      When the broker has not yet acknowledged chunk 3
      Then the node does not send chunk 4
      And the node's memory use for the fetch stays bounded by one chunk

    Scenario Outline: A chunk that is not acknowledged ends the fetch without a retry storm
      Given the node is streaming a file to the broker
      When the broker answers chunk 2 with <answer>
      Then the node <outcome>

      Examples:
        | answer                         | outcome                                                      |
        | an acknowledgement             | sends chunk 3                                                |
        | 409 (offset out of order)      | stops the fetch and sends nothing more for it                |
        | 410 (the fetch was cancelled)  | stops the fetch and sends nothing more for it                |
        | no answer within 60 seconds    | stops the fetch and sends nothing more for it                |
        | 413 (chunk too large)          | stops the fetch and sends nothing more for it                |
      # The broker starts a new fetch if it wants the file again; the node never resends on its own.

    Scenario: The chunk framing carries no upstream key and no caller detail
      When the node streams a file to the broker
      Then no chunk's headers or framing carry the upstream key, the caller's pseudonym or the prompt

    Scenario: The bytes the node sends are exactly the stored bytes
      Given a ready image on the node
      When the broker asks for it
      Then the concatenated chunks equal the stored file byte for byte
      And their sha256 equals the sha256 in the node-signed receipt

    Scenario: The node serves a byte range when the broker asks for one
      Given a ready video on the node
      When the broker asks for bytes 1000 to 1999 of it
      Then the node streams exactly those 1000 bytes, in one chunk with offset 1000
      # The broker asks for a range only for a file it has already settled (media-api.md Z1).

    Scenario: A fetch interrupted by the broker stops the node's read
      Given the node is streaming a file to the broker
      When the broker cancels the fetch
      Then the node stops reading and sending the file

    Scenario: Serving a fetch does not count against the node's upstream budget
      Given a node at its daily upstream budget
      When the broker asks for a file of a ready job
      Then the node still serves it
      # The upstream was paid when the job ran; delivery costs the node only bandwidth.

  Rule: the node's own daily upstream budget (N8)

    Scenario Outline: The budget stops new media jobs once reached
      Given a share node with --daily-budget <budget> that has spent <spent> upstream today (UTC)
      When a media job whose worst-case upstream cost is <worst> is offered
      Then the node <outcome>

      Examples:
        | budget | spent | worst | outcome                                                   |
        | 20     | 0     | 0.03  | takes the job                                             |
        | 20     | 19.97 | 0.03  | takes the job                                             |
        | 20     | 19.98 | 0.03  | takes no media job and tells the broker it is unavailable |
        | 20     | 20    | 0.03  | takes no media job and tells the broker it is unavailable |
        | 5      | 2     | 3.5   | takes no media job and tells the broker it is unavailable |

    Scenario Outline: What counts as spent
      Given a share node with a daily budget
      When a job finishes and the upstream <report>
      Then the node adds <added> to today's spend

      Examples:
        | report                                       | added                                          |
        | reports a cost of 0.03                       | 0.03                                           |
        | reports no cost, and the station is curated  | the declared upstream list for the delivered units, floor included |
        | reports no cost, and the station is not curated | the posted price for the requested units, minimum included |
        | reports a cost of -1                         | the same fallback as reporting no cost         |
        | reports a cost of NaN                        | the same fallback as reporting no cost         |

    Scenario: A failed or cancelled job still counts what the upstream reported
      Given a job the upstream billed 0.03 for and that then ended as a station error
      Then 0.03 is added to today's spend

    Scenario Outline: A failure after the upstream took the job counts the reservation (FB1, 2026-12-13)
      Given a share node of <modality> with a daily budget
      When the upstream <what> and reports no cost
      Then the node adds <added> to today's spend

      Examples:
        | modality | what                                                     | added                  |
        | image    | answers 200 with a file that is not an image             | the job's worst case   |
        | image    | takes the request and the run deadline passes first      | the job's worst case   |
        | image    | answers 400                                              | 0                      |
        | image    | cannot be reached                                        | 0                      |
        | video    | accepts the create and later says the job failed         | the job's worst case   |
        | video    | accepts the create and never finishes within 12 minutes  | the job's worst case   |
        | video    | answers the create with 402                              | 0                      |

    Scenario: A failure after the upstream took the job counts its reported cost when there is one (FB1)
      Given a video job whose clip could not be fetched after the upstream reported 0.07
      Then 0.07 is added to today's spend

    Scenario: The budget resets at midnight UTC
      Given a node that stopped taking media jobs at 23:50 UTC because its budget was reached
      When the time passes 00:00 UTC
      Then the node takes media jobs again without a restart

    Scenario: A curated media share must set a budget
      Given roger is logged in as "@house"
      When the provider runs a curated image share with no --daily-budget
      Then the command exits non-zero
      And the message says a curated media station needs --daily-budget

    Scenario Outline: The budget flag is validated
      When the provider runs a media share with --daily-budget <value>
      Then the command <outcome>

      Examples:
        | value | outcome                                  |
        | 20    | starts                                   |
        | 0.5   | starts                                   |
        | 0     | exits non-zero                           |
        | -5    | exits non-zero                           |
        | NaN   | exits non-zero                           |
        | abc   | exits non-zero                           |

    Scenario: The budget and today's spend are shown to the owner only
      When the owner runs "roger share status"
      Then it shows the daily budget and today's spend
      And neither appears in the registration, the heartbeat or any public listing

  Rule: a file is fetched from the upstream only at a public https address (N5)

    Scenario: A public https file URL is fetched
      Given the upstream's finished job names the file "https://cdn.example/v/abc.mp4"
      And "cdn.example" resolves to a public address
      When the node fetches the file
      Then the file is fetched once

    Scenario Outline: A non-https file URL is refused before any connection
      Given the upstream's finished job names the file "<url>"
      When the node fetches the file
      Then no connection is made
      And the job ends as a station error

      Examples:
        | url                            |
        | http://cdn.example/v.mp4       |
        | ftp://cdn.example/v.mp4        |
        | file:///etc/passwd             |
        | gopher://cdn.example/v         |
        | data:video/mp4;base64,AAAA     |
        | //cdn.example/v.mp4            |
        | /v.mp4                         |
        |                                |

    Scenario Outline: A file URL at a private or internal address is refused
      Given the upstream's finished job names the file "https://<target>/v.mp4"
      When the node fetches the file
      Then no connection is made
      And the job ends as a station error

      Examples:
        | target                   |
        | 127.0.0.1                |
        | 127.8.8.8                |
        | localhost                |
        | 0.0.0.0                  |
        | 10.0.0.5                 |
        | 172.16.0.1               |
        | 172.31.255.254           |
        | 192.168.1.1              |
        | 169.254.169.254          |
        | 169.254.0.1              |
        | 100.64.0.1               |
        | 100.100.100.100          |
        | 192.0.0.1                |
        | 198.18.0.1               |
        | 240.0.0.1                |
        | 255.255.255.255          |
        | [::1]                    |
        | [::]                     |
        | [fc00::1]                |
        | [fd12:3456::1]           |
        | [fe80::1]                |
        | [fec0::1]                |
        | [::ffff:127.0.0.1]       |
        | [::ffff:169.254.169.254] |
        | [64:ff9b::a9fe:a9fe]     |
        | [2002:a9fe:a9fe::1]      |
        | [::7f00:1]               |
        | 2130706433               |
        | 0x7f000001               |
        | 0177.0.0.1               |
        | 127.1                    |
      # The same address classes as features/answers/fetch_hardening.feature, through the same
      # guard (internal/netpriv/vet.go VetIP), so the two lists can never drift apart.

    Scenario: A public hostname that resolves to a private address is refused
      Given the upstream's finished job names "https://files.attacker.example/v.mp4"
      And "files.attacker.example" resolves to 10.0.0.7
      When the node fetches the file
      Then the resolved address is vetted and no connection is made

    Scenario: The dial is pinned to the vetted address (DNS rebinding)
      Given a file hostname whose DNS answer changes from a public address to 127.0.0.1 between lookups
      When the node fetches the file
      Then the hostname is resolved once and the connection goes to the vetted public address

    Scenario Outline: Redirects are followed at most 3 times, each hop vetted
      Given a public https file URL that redirects <hops> times through public https addresses
      When the node fetches the file
      Then the fetch <outcome>

      Examples:
        | hops | outcome                                     |
        | 0    | succeeds                                    |
        | 1    | succeeds                                    |
        | 3    | succeeds                                    |
        | 4    | is abandoned and the job is a station error |

    Scenario Outline: A redirect to a forbidden target is refused at the hop
      Given a public https file URL that redirects to "<target>"
      When the node fetches the file
      Then no request is sent to the redirect target
      And the job ends as a station error

      Examples:
        | target                                       |
        | https://169.254.169.254/latest/meta-data/    |
        | https://127.0.0.1:8188/history               |
        | https://[::1]/                               |
        | https://192.168.1.1/                         |
        | http://cdn.example/v.mp4                     |
        | file:///etc/shadow                           |

    Scenario: A redirect with no Location is an error, not a file
      Given a public https file URL that answers 302 with no Location header
      When the node fetches the file
      Then the job ends as a station error

    Scenario: Userinfo in the file URL does not confuse the vet
      Given the upstream's finished job names "https://cdn.example@127.0.0.1/v.mp4"
      When the node fetches the file
      Then the vetted host is 127.0.0.1 and no connection is made

    Scenario Outline: The download from the upstream is bounded per file
      Given a public https file URL serving <size> for a <modality> job
      When the node fetches the file
      Then the node <outcome>

      Examples:
        | modality | size    | outcome                                                     |
        | video    | 256MiB  | keeps the file                                              |
        | video    | 300MiB  | stops reading after 256 MiB and the job is a station error  |
        | image    | 16MiB   | keeps the file                                              |
        | image    | 17MiB   | stops reading after 16 MiB and the job is a station error   |

    Scenario: An image returned inline as base64 is bounded the same way
      Given the image upstream returns one b64_json value that decodes to 20 MiB
      When the node stores the file
      Then the node stops decoding at 16 MiB and the job is a station error

  Rule: the upstream key never leaves the node (N6)

    Scenario Outline: The key appears nowhere outside the upstream request
      Given a share node with upstream key "sk-or-TESTKEY-123"
      When the node <action>
      Then "sk-or-TESTKEY-123" does not appear in <place>

      Examples:
        | action                                 | place                         |
        | registers its media offer              | the registration body         |
        | sends a heartbeat                      | the heartbeat body            |
        | completes an image job                 | the signed receipt            |
        | completes an image job                 | the job result                |
        | streams a stored file to the broker    | the stream's headers or bytes framing |
        | stores a generated file                | the file's name or path       |
        | fails because the upstream echoed it   | the error the broker receives |
        | logs a failed upstream call            | any log line                  |
        | prints its share status                | the terminal output           |

    Scenario: An upstream error that echoes the key is redacted before it leaves
      Given the upstream answers 401 with a body containing the node's key
      When an image job arrives
      Then the error relayed to the broker has the key redacted

    Scenario: The key is sent only to the upstream's own origin
      Given a share node with upstream "https://up.example/api/v1/videos" and a key
      And the finished video job names its file on "https://cdn.example/v.mp4"
      When the node fetches the file
      Then the request to "cdn.example" carries no Authorization header

    Scenario: The key is dropped when a redirect leaves the upstream's origin
      Given the upstream's file URL on "https://up.example" redirects to "https://cdn.example/v.mp4"
      When the node follows the redirect
      Then the request to "cdn.example" carries no Authorization header

    Scenario: The key is never placed in a URL
      When the node calls its upstream for an image or a video job
      Then the key is sent only in the Authorization header, never in a query string or path
