# Media API: the roger CLI for images and video. @cli @media
#
# v3.4, approved by the founder 2026-12-09 (docs/media-api.md v3.4, 2026-12-09).
#
# Every media request is a background job (founder ruling 1). The CLI submits, long-polls the status
# (?wait, at most 25 s a call), fetches the file from the broker when it is ready, and writes it.
# Ctrl-C only detaches: the job keeps running and can be picked up later with `roger media`.
# The broker enforces the price limit (max_price); the CLI passes --max through and reads refusals
# out plainly. The CLI always downloads the whole file with no Range header (a Range before settle is
# 409, Z1), and prints the cost from the job status once the download has settled it (the content
# response carries no cost header, Z1).
#
# The SHARING side, `roger share <model> --media image|video` with its media prices, confirmation and
# saved declaration, is specified in node_share.feature (section S) and is not repeated here.
#
# Ground truth (checked on origin/main e6904543c):
#   cmd/rogerai/main.go               dispatch(): `case "search", "discover", "models"` runs
#                                     cmdMarketList with --kind models|voices|search and --json;
#                                     an unknown subcommand returns errUnknownCommand, main exits 1.
#   internal/client/market_list.go    ErrBadKind "--kind must be models, voices, search, images or videos" (FB4).
#   features/cli/market_listing_kinds.feature  K1-K9: sections MODELS, SPECIALIZED, VOICES, SEARCH,
#                                     OTHER; `roger models` means `--kind models`; K7 lists an unknown
#                                     modality under OTHER (its example today is "video").
#   features/cli/profiles.feature, routing_flags.feature  "the exit code is non-zero" convention.
#   internal/client/client.go FormatUSD  the one consumer money renderer.
#
# DECISIONS PINNED BY THIS SPEC (docs/media-api.md v3.3, L3, plus CLI conventions):
#   L3  commands: `roger image`, `roger video`, `roger media status|get|cancel ID`, and the listing.
#   C1  `roger image "PROMPT" [-m MODEL] [--size WxH] [-n N] [--max CREDITS] [-o PATH] [--json] [--force]`
#       `roger video "PROMPT" [-m MODEL] [--seconds S] [--max CREDITS] [-o PATH] [--json] [--force]`
#       2026-12-12 (V0): the video request now takes aspect, resolution and audio (docs/media-api.md
#       V1 to V3). The CLI flags that send them, and their scenarios, come with the video CLI slice
#       (V5). With no -m, `roger video` uses the only listed video model when there is exactly one,
#       else it refuses and lists the models from /discover?modality=video (plan Q18, accepted).
#       The broker's refusal codes (invalid_aspect, no_station_aspect and the rest) are printed as
#       the broker's message; the CLI reads the code, never the text.
#   C2  --max is sent as max_price. The broker decides; the CLI never sends a request it was asked
#       to cap without the cap. Without --max the broker default applies (2.00 image, 10.00 video).
#   C3  the CLI waits by long-polling with wait=25, never faster than one status call per 25 s
#       unless the status changed, and backs off on 429 using Retry-After. A status read that
#       gets no answer or a 5xx is tried again with backoff until the job's deadline (FB4).
#   C4  Ctrl-C detaches: it prints the job id and the command to resume, does not cancel, and exits
#       130. A second Ctrl-C within 2 s exits at once with the same message.
#   C5  default output name: images ID-1.EXT .. ID-N.EXT, video ID.mp4, in the current directory.
#       The extension follows the Content-Type the broker returns.
#   C6  never overwrite: an existing file asks once in a terminal (before any submit), refuses in a
#       non-interactive run, and --force overwrites. A file is written to a temp name in the target
#       directory and renamed only when complete. A symlink at the target is never followed.
#   C7  --json prints one JSON object per command on stdout, never file bytes or base64; errors are
#       JSON too, on stdout, with a non-zero exit.
#   C8  exit codes: 0 done; 1 any refusal or error; 130 detached by Ctrl-C.
#   C9  the listing: `--kind images|videos` adds IMAGES and VIDEOS sections to K1-K5, after SEARCH.
#       `--modality image|video` is accepted as another spelling of `--kind images|videos`.
#       `roger models` is unchanged (`--kind models`), so media never appears as a chat model.
#   C10 the CLI never prints station error text or node addresses; it names the station only by the
#       public callsign the listings show, and never names a station that is not publicly listed
#       (founder ruling 2026-12-10, Q4). It prints reason codes as plain sentences, media_disabled
#       included.
#   C11 downloads are whole-file GETs with no Range header. An interrupted download starts again from
#       byte 0. The cost shown is read from the job status after the download completes.
#   C12 each `roger image` or `roger video` run sends one Idempotency-Key it generates, and reuses it
#       if it has to resend the submit, so a network retry never makes a second job or hold.
#
# Audit findings resolved here: client-only --max (now the broker's max_price), --modality vs --kind,
# the IMAGES and VIDEOS sections, detach semantics, polling politeness under the 25 s cap.
#
# OPEN for the build: features/cli/market_listing_kinds.feature K7 uses modality "video" as its
# example of an unknown kind ("mystery" under OTHER). With C9 that example must move to a kind that
# stays unknown, for example "music". That file is outside this spec set and needs its own edit.

@cli @media
Feature: Anyone can make an image or a video with one roger command, and pick it up later

  Background:
    Given I am signed in to roger with a funded wallet of 10.00 credits
    And the image switch is on and the video switch is on
    And a declared image station for "qwen/qwen-image-3" with sizes 1024x1024 and 1536x1024 is on air
    And a declared video station for "x-ai/grok-imagine-video-1.5" at 720p with max_seconds 10 is on air
    And the current directory is empty

  Rule: roger image (C1, C3, C5)

    Scenario: The simplest image command submits, waits and writes one file
      When I run "roger image \"a lighthouse at dawn\""
      Then roger submits one image job and long-polls until it is ready
      And one file named after the job id with "-1.png" is written in the current directory
      And the output says the file name, the model, the station and the cost

    Scenario: --size picks one of the station's sizes
      When I run "roger image \"a fox\" --size 1536x1024"
      Then the job is submitted with size "1536x1024"

    Scenario: A size no station offers is refused with the sizes on air
      When I run "roger image \"a fox\" --size 999x999"
      Then the exit code is 1
      And the output lists 1024x1024 and 1536x1024

    Scenario: -n writes numbered files
      When I run "roger image \"a fox\" -n 3"
      Then files ending "-1.png", "-2.png" and "-3.png" are written

    Scenario: -o naming a file writes that file
      When I run "roger image \"a fox\" -o fox.png"
      Then "fox.png" is written

    Scenario: -o naming a file with -n 2 numbers it
      When I run "roger image \"a fox\" -n 2 -o fox.png"
      Then "fox-1.png" and "fox-2.png" are written

    Scenario: -o naming a directory writes into it
      Given a directory "out"
      When I run "roger image \"a fox\" -o out/"
      Then the file is written inside "out"

    Scenario: -o naming a directory that does not exist is refused before any submit
      When I run "roger image \"a fox\" -o missing/dir/"
      Then the exit code is 1 and no job is submitted

    Scenario Outline: The extension follows the Content-Type the broker returns
      Given the station delivers <type>
      When I run "roger image \"a fox\""
      Then the file ends in "<ext>"

      Examples:
        | type       | ext   |
        | image/png  | .png  |
        | image/jpeg | .jpg  |
        | image/webp | .webp |

    Scenario Outline: Bad arguments are refused before any request
      When I run "<command>"
      Then the exit code is 1
      And nothing is sent to the broker

      Examples:
        | command                                 |
        | roger image                             |
        | roger image ""                          |
        | roger image "   "                       |
        | roger image "a fox" -n 0                |
        | roger image "a fox" -n 5                |
        | roger image "a fox" -n two              |
        | roger image "a fox" --size 1024         |
        | roger image "a fox" --size 1024x        |
        | roger image "a fox" --max -1            |
        | roger image "a fox" --max lots          |
        | roger image "a fox" --unknown-flag      |

    Scenario Outline: The prompt length bound is checked locally
      When I run roger image with a prompt of <length> code points
      Then the exit code is <code>

      Examples:
        | length | code |
        | 1      | 0    |
        | 4000   | 0    |
        | 4001   | 1    |

    Scenario: -m omitted uses the only image model on air and names it (C1, FB4 2026-12-13)
      When I run "roger image \"a fox\""
      Then the only image model on air is sent
      And the output names the model and station the broker chose
      # The broker has no default model (image_jobs.feature I1: model omitted is 400), so the CLI
      # picks the only one on air, as roger video does (Q18).

    Scenario: -m omitted with several image models on air asks for -m (FB4)
      Given the image models on air are "acme/one" and "acme/two"
      When I run "roger image \"a fox\""
      Then the exit code is 1 and no job is submitted
      And the output says several image models are on air: acme/one, acme/two. Pick one with -m

    Scenario: No image station on air
      Given no declared image station is on air
      When I run "roger image \"a fox\""
      Then the exit code is 1
      And the output says no station can make images right now

    Scenario Outline: A paused modality reads differently from no station
      Given the <kind> switch is off
      When I run "roger <kind> \"a fox\""
      Then the exit code is 1
      And the output says <kind> generation is paused right now

      Examples:
        | kind  |
        | image |
        | video |

    Scenario: A chat model is not an image model
      When I run "roger image \"a fox\" -m gpt-oss-120b"
      Then the exit code is 1
      And the output says that model does not make images

    Scenario: The CLI shows it is working while it waits
      Given the image takes 75 seconds
      When I run "roger image \"a fox\"" in a terminal
      Then a status line shows the job id and the elapsed time
      And no status call is made more often than once per 25 seconds while the status is unchanged

  Rule: roger video (C1, C3, C5)

    Scenario: The simplest video command submits, waits and writes the file
      When I run "roger video \"waves at sunset\""
      Then roger submits one 5 second video job and long-polls until it is ready
      And a file named after the job id with ".mp4" is written

    Scenario Outline: Seconds
      When I run "roger video \"waves\" --seconds <s>"
      Then the exit code is <code>

      Examples:
        | s   | code |
        | 1   | 0    |
        | 10  | 0    |
        | 0   | 1    |
        | 11  | 1    |
        | 2.5 | 1    |
        | ten | 1    |

    Scenario: A video that runs for minutes is waited for politely
      Given the job takes 9 minutes
      When I run "roger video \"waves\""
      Then roger makes at most 23 status calls while waiting
      And the file is written when the job is ready

    Scenario: A 429 on a status call backs off by Retry-After
      Given the broker answers a status call with 429 and Retry-After 30
      Then the next status call is at least 30 seconds later

    Scenario Outline: A network blip while waiting is tried again (C3, FB4 2026-12-13)
      Given the broker drops 2 status calls and answers 2 more with 502
      When I run "roger <kind> \"waves\""
      Then the exit code is 0
      # A dropped connection, a body that broke off, or a 500, 502, 503 or 504 is tried again
      # after 1 s, doubling up to 30 s, until the job's own deadline (image 2 + 5 minutes, video
      # 5 + 15, from when it was created, plus 1 minute). A 4xx refusal still ends the wait.

      Examples:
        | kind  |
        | image |
        | video |

  Rule: Ctrl-C detaches, it does not cancel (C4)

    Scenario: Ctrl-C while waiting prints how to come back
      Given "roger video \"waves\"" is waiting on job "vid_0123456789abcdef0123456789abcdef"
      When I press Ctrl-C
      Then the output says the job keeps running
      And it prints "roger media get vid_0123456789abcdef0123456789abcdef"
      And the exit code is 130
      And no cancel request is sent

    Scenario: Ctrl-C before the submit has been answered
      Given the submit request is in flight
      When I press Ctrl-C
      Then roger waits up to 5 seconds for the job id and prints it if it arrives
      And otherwise it says the job may have been created and to check "roger media status"

    Scenario: Ctrl-C while writing the file leaves no partial file
      Given the file is half downloaded
      When I press Ctrl-C
      Then no file exists at the target name
      And the temp file is removed

  Rule: roger media status, get and cancel (L3)

    Scenario: roger media status shows the job
      Given my job "vid_0123456789abcdef0123456789abcdef" is running
      When I run "roger media status vid_0123456789abcdef0123456789abcdef"
      Then the output shows status "running", the model, the seconds and the hold

    Scenario: roger media get downloads a ready job
      Given my video job is ready
      When I run "roger media get ID"
      Then the file is written
      And the output shows the cost read from the job status after the download

    Scenario: roger media get waits for a running job
      Given my video job is running
      When I run "roger media get ID"
      Then roger long-polls until it is ready and then writes the file

    Scenario: roger media get on an image job writes every image
      Given my image job with n 2 is ready
      When I run "roger media get ID"
      Then two numbered files are written

    Scenario Outline: roger media get on a job that will never have content
      Given my job is <status>
      When I run "roger media get ID"
      Then the exit code is 1
      And the output says <message>

      Examples:
        | status                         | message                                       |
        | failed with queue_timeout      | no station picked the job up; you were refunded |
        | failed with run_timeout        | the station took too long; you were refunded  |
        | failed with station_error      | the station could not make it; you were refunded |
        | failed with station_unavailable | the station could not take the job right now; you were refunded |
        | failed with unusable_file      | the file could not be used; you were refunded |
        | failed with station_gone       | the station went away; you were refunded      |
        | failed with media_disabled     | video or image generation was paused before your job started; you were refunded |
        | cancelled                      | the job was cancelled; you were refunded      |
        | expired                        | the file is gone after 24 hours               |

    Scenario Outline: roger media cancel answers by the job's status
      Given my job is <status>
      When I run "roger media cancel ID"
      Then the exit code is <code>
      And the output says <message>

      Examples:
        | status    | code | message                                              |
        | queued    | 0    | cancelled; you were refunded                         |
        | cancelled | 0    | it was already cancelled                             |
        | running   | 1    | it is already running and can no longer be cancelled |
        | ready     | 1    | it is already done                                   |
        | failed    | 1    | it already ended                                     |
        | expired   | 1    | it already ended                                     |

    Scenario Outline: roger media cancel --json prints one object (C7, FB4 2026-12-13)
      Given my job is <status>
      When I run "roger media cancel ID --json"
      Then the exit code is <code>
      And stdout is one JSON object with <fields>

      Examples:
        | status    | code | fields                                   |
        | queued    | 0    | id, status "cancelled" and refunded true |
        | cancelled | 0    | id, status "cancelled" and already true  |
        | running   | 1    | an error code and message                |

  Rule: downloads are whole files and the cost comes from the status (C11)

    Scenario: The CLI never sends a Range header
      When I run "roger media get ID" on a ready job
      Then the content request carries no Range header

    Scenario: An interrupted download starts again from the beginning
      Given the download of a ready job breaks off at 40 percent
      When roger retries
      Then it fetches the whole file again from byte 0
      And it never asks for the remaining range

    Scenario: The cost is printed only once the job has settled
      Given the whole file has been downloaded
      When roger reads the job status
      Then the output shows the cost from the status field cost
      And if the status does not show a cost yet, roger reads it again once and otherwise says the cost will appear in "roger media status ID"

    Scenario: A station offline at download time is retried politely
      Given the content request answers 503 with Retry-After 30
      Then roger waits at least 30 seconds before asking again
      And Ctrl-C during that wait detaches with exit 130

  Rule: a resent submit never makes a second job (C12)

    Scenario: A submit retried after a network error reuses its Idempotency-Key
      Given the first submit's connection drops before the answer arrives
      When roger resends the submit
      Then both submits carry the same Idempotency-Key
      And at most one job and one hold exist

    Scenario: Two separate runs use different keys
      When I run "roger image \"a fox\"" twice
      Then two jobs are created

    Scenario: Someone else's job id reads like an unknown id
      When I run "roger media status" with another account's job id
      Then the output is the same as for an id that never existed

    Scenario Outline: Malformed ids are refused locally
      When I run "roger media status <id>"
      Then the exit code is 1 and nothing is sent

      Examples:
        | id          |
        | vid_123     |
        | job_abc     |
        | ../etc      |

    Scenario: The 4th active video job is refused with a plain reason
      Given I have 3 active video jobs
      When I run "roger video \"waves\""
      Then the exit code is 1
      And the output says I already have 3 videos running and to try when one finishes

  Rule: never overwrite without a yes (C6)

    Scenario: An existing file prompts once in a terminal, before any money moves
      Given "fox.png" exists
      When I run "roger image \"a fox\" -o fox.png" in a terminal
      Then roger asks once whether to overwrite "fox.png"
      And the question comes before the job is submitted

    Scenario: Answering no submits nothing
      Given "fox.png" exists
      When I run it in a terminal and answer n
      Then no job is submitted and the exit code is 1

    Scenario: Non-interactive runs refuse rather than overwrite
      Given "fox.png" exists
      When I run "roger image \"a fox\" -o fox.png" with no terminal
      Then the exit code is 1 and no job is submitted

    Scenario: --force overwrites
      Given "fox.png" exists
      When I run "roger image \"a fox\" -o fox.png --force"
      Then "fox.png" is replaced

    Scenario: A symlink at the output path is not followed
      Given "fox.png" is a symlink to "/etc/hosts"
      When I run "roger image \"a fox\" -o fox.png --force"
      Then "/etc/hosts" is unchanged
      And the exit code is 1

    Scenario: A file is written whole or not at all
      Given the download breaks off halfway
      Then no file exists at the target name

    Scenario: A file that appears at the target while waiting is not overwritten
      Given no file existed at submit
      And "fox.png" is created by something else while the job runs
      When the job is ready
      Then roger refuses to overwrite and prints "roger media get ID -o another-name"

  Rule: --max is the broker's max_price (C2)

    Scenario Outline: --max is passed through as max_price
      When I run "roger <kind> \"a fox\" --max <max>"
      Then the submit carries max_price <max>

      Examples:
        | kind  | max  |
        | image | 0.05 |
        | video | 1.00 |

    Scenario: A broker refusal for max_price reads plainly
      Given the hold would be 0.70 and I pass --max 0.50
      When I run "roger video \"waves\" --max 0.50"
      Then the exit code is 1
      And the output says this would hold $0.70, above the $0.50 limit

    Scenario: Without --max no max_price is sent
      When I run "roger image \"a fox\""
      Then the submit carries no max_price

  Rule: --json for scripts (C7)

    Scenario: roger image --json prints one object
      When I run "roger image \"a fox\" -n 2 --json"
      Then stdout is one JSON object with id, status, model, station, cost and files
      And files lists each path, media type, width and height

    Scenario: roger video --json prints the finished job
      When I run "roger video \"waves\" --json"
      Then stdout is one JSON object with id, status, model, station, seconds, cost and file

    Scenario: --json errors are JSON too
      When I run "roger image \"a fox\" -m gpt-oss-120b --json"
      Then stdout is one JSON object with an error code and message
      And the exit code is 1

    Scenario: --json never prints file bytes or base64
      When I run "roger image \"a fox\" --json"
      Then stdout contains no base64 image data

    Scenario: --json with Ctrl-C prints the detached job
      When I press Ctrl-C during "roger video \"waves\" --json"
      Then stdout is one JSON object with id and status "detached"
      And the exit code is 130

  Rule: refusals read plainly (C8, C10)

    Scenario Outline: Broker refusals become plain sentences and exit 1
      Given the broker answers the submit with <status>
      When I run "roger image \"a fox\""
      Then the exit code is 1
      And the output says <message>

      Examples:
        | status | message                                              |
        | 401    | sign in with "roger login" first                     |
        | 402    | not enough credits, or above your --max              |
        | 403    | your account cannot make media yet                   |
        | 429    | too many requests; try again shortly                 |
        | 451    | the prompt was blocked by the content policy         |
        | 503    | no station can make images right now                 |
        | 413    | the request is too large                             |
        | 422    | that request id was already used for a different request |

    Scenario: The CLI never prints the station's raw error text or node identity
      Given the job failed with a station error
      Then the output contains a plain reason and no station text, node id or address

  Rule: the listing (C9)

    Scenario Outline: --kind and --modality show only image or only video stations
      When I run "roger search <flag>"
      Then the output has only the <section> section

      Examples:
        | flag              | section |
        | --kind images     | IMAGES  |
        | --kind videos     | VIDEOS  |
        | --modality image  | IMAGES  |
        | --modality video  | VIDEOS  |

    Scenario: The full listing puts IMAGES and VIDEOS after SEARCH
      When I run "roger search"
      Then the sections appear in the order MODELS, SPECIALIZED, VOICES, SEARCH, IMAGES, VIDEOS, OTHER, skipping empty ones

    Scenario: An image row is priced in its own units
      When I run "roger search --kind images"
      Then the qwen/qwen-image-3 row shows its sizes, the price per megapixel, the minimum per image and the price for a 1024x1024 image

    Scenario: A video row is priced in its own units
      When I run "roger search --kind videos"
      Then the row shows 720p, audio or not, max seconds, the price per second and the minimum per clip

    Scenario: roger models never lists media
      When I run "roger models"
      Then no image or video station appears

    Scenario: A model shared without --media is never listed as media
      Given a station shares "acme/undeclared-image" as text only, with no --media flag
      When I run "roger search --kind images"
      Then "acme/undeclared-image" does not appear

    Scenario Outline: An unknown kind or modality is refused
      When I run "roger search <flag>"
      Then the exit code is 1
      And the output names the allowed values

      Examples:
        | flag             |
        | --kind pictures  |
        | --modality music |
        | --modality Image |

    Scenario: --json groups offers by kind including images and videos
      When I run "roger search --json"
      Then the JSON has "images" and "videos" groups alongside the existing ones
