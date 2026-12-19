# Media API: what the broker checks in a delivered image, and what it leaves alone. @security
#
# v3.4, approved by the founder 2026-12-09. Founder ruling 2026-12-09 (Miguel): generated output is
# not screened, the same as TTS audio today, and the broker does not host media. So the broker
# checks a delivered image only as far as it needs to bill it honestly and to keep a non-image
# from being served as one: it identifies the file by its own bytes, reads the dimensions from
# the header without decoding pixels, and enforces the size, pixel and shape limits. It does not
# decode, re-encode, strip or inspect anything else. The bytes the caller receives are exactly
# the bytes the station signed.
#
# Ground truth (origin/main e6904543c):
#   cmd/rogerai-broker/audio.go ttsContentType: magic-byte sniffing (ID3 / MPEG frame sync)
#     before trusting a declared format; transcriptText: shape check, never forward an
#     unrecognized body raw.
#   cmd/rogerai-broker/unitrelay.go writeStationError ("station returned an unreadable result").
#   cmd/rogerai-broker/search.go cleanSearchReply: station identity from registration, never
#     from the reply.
#   internal/protocol/protocol.go UsageReceipt: the node-signed receipt that will carry each
#     file's sha256, bytes and media type (media_delivery.feature D4).
#   features/search/result_validation.feature (V1, V6, V7) for the untrusted-station stance.
#
# FILE CHECKS (in this order; any failure makes that file unusable, and an unusable file is
# never charged, image_metering.feature)
#   1 size     the receipt's byte count and the streamed bytes: 1..16,777,216 (16 MiB)
#   2 type     magic bytes: PNG 89 50 4E 47 0D 0A 1A 0A; JPEG FF D8 FF; WebP "RIFF" <size>
#              "WEBP". The receipt's media type must name the same type.
#   3 header   PNG: IHDR is the first chunk, length 13, CRC correct. JPEG: the first SOF0..SOF15
#              marker that is not DHT (C4), JPG (C8) or DAC (CC). WebP: VP8, VP8L or VP8X.
#              Width and height are read without decoding any pixel.
#   4 bounds   width and height each 1..4096, width x height at most 16,777,216 pixels (4096 x 4096).
#   5 frames   a single still image. APNG (acTL before the first IDAT) and animated WebP
#              (VP8X animation flag or an ANIM chunk) are unusable.
#   6 shape    the aspect ratio (width / height) is within 2% of the requested size's:
#              |(w/h) / (W/H) - 1| <= 0.02. Otherwise unusable (R6).
#   The broker holds at most the first 1 MiB (1,048,576 bytes) of a file before the first byte
#   reaches the caller, to do checks 2 to 6 (Z2). A JPEG's marker walk visits at most 10,000
#   segments; a file needing more is unusable.
#
# DECISIONS PINNED BY THIS SPEC (docs/media-api.md v3.4):
#   R1  PNG, JPEG or WebP by magic bytes; the declared type must agree. Width and height from
#       the header, 1..4096 per side and at most 16,777,216 pixels. Animated images unusable.
#   R2  bytes pass through unchanged. Trailing data and metadata are not inspected.
#   R5  two files with the same sha256 in one job: both are listed and deliverable, the second
#       is billed 0 (money in image_metering.feature).
#   R6  the aspect ratio must be within 2% of the requested size's, else unusable.
#   Z2  at most 1 MiB held before the first byte reaches the caller; parser bounds.
#   D4  (media_delivery.feature) the sha256 is checked while streaming.
#   D7  (media_delivery.feature) 16 MiB per image, enforced while streaming.
#
# What v3 deliberately does NOT do (founder ruling 2): no pixel decode, no re-encode, no
# metadata strip, no check of bytes after IEND / EOI / the RIFF end, no output screen. The v1
# audit findings about smuggled trailing data (security C2) and decoded-vs-header size (security
# M4, money #5) are therefore accepted risks in this phase, not fixed here.
#
# Step definitions come AFTER approval, RED first.

@media @image @security
Feature: The broker identifies and bounds every delivered image and passes its bytes through unchanged

  Background:
    Given the image switch is on
    And a consumer "alice" with a funded wallet of 10.00 credits
    And a declared media station "@acme" on air for "qwen/qwen-image-3" with sizes "1024x1024" at 10000 credits per 1,000,000 megapixels and a minimum of 0.005 per image
    And alice's job "img_1" for one 1024x1024 image is ready

  Rule: the type is what the bytes say (R1)

    Scenario Outline: Accepted image types
      Given the station delivers a well-formed 1024x1024 <type> declared as "<declared>"
      When alice fetches file 0
      Then the file is usable
      And the response Content-Type is "<declared>"

      Examples:
        | type | declared   |
        | PNG  | image/png  |
        | JPEG | image/jpeg |
        | WebP | image/webp |

    Scenario Outline: A declared type that disagrees with the bytes is unusable
      Given the station delivers a well-formed 1024x1024 <type> declared as "<declared>"
      When alice fetches file 0
      Then the file is unusable

      Examples:
        | type | declared   |
        | PNG  | image/jpeg |
        | JPEG | image/png  |
        | WebP | image/png  |
        | PNG  | image/gif  |
        | PNG  | text/html  |
        | PNG  | (empty)    |

    Scenario Outline: Files that are not PNG, JPEG or WebP are unusable whatever they claim
      Given the station delivers <file> declared as "image/png"
      When alice fetches file 0
      Then the file is unusable
      And no byte of it is sent to alice

      Examples:
        | file                                   |
        | a GIF                                  |
        | a BMP                                  |
        | a TIFF                                 |
        | an SVG                                 |
        | an HTML page                           |
        | a PDF                                  |
        | a ZIP archive                          |
        | an MP4 video                           |
        | a HEIC image                           |
        | an AVIF image                          |
        | a JPEG XL image                        |
        | 16 bytes of zeros                      |
        | the PNG signature alone                |
        | the PNG signature with one byte wrong  |
        | "RIFF" then "WAVE" (an audio file)     |

    Scenario: The declared type is case-insensitive but must be exact otherwise
      Given the station delivers a well-formed PNG declared as "Image/PNG"
      When alice fetches file 0
      Then the file is usable

    Scenario: A declared type with parameters is unusable
      Given the station delivers a well-formed PNG declared as "image/png; charset=utf-8"
      When alice fetches file 0
      Then the file is unusable

  Rule: dimensions come from the header, never a decode (R1)

    Scenario Outline: The header gives the size
      Given the station delivers a well-formed <type> whose header says <w>x<h>
      When alice fetches file 0
      Then the broker measured width <w> and height <h>
      And no pixel data was decoded

      Examples:
        | type | w    | h    |
        | PNG  | 1024 | 1024 |
        | JPEG | 1024 | 1024 |
        | WebP | 1024 | 1024 |
        | PNG  | 1000 | 1000 |

    Scenario Outline: WebP sizes are read from the right sub-format
      Given the station delivers a WebP of kind <kind> whose header says 1024x1024
      When alice fetches file 0
      Then the broker measured width 1024 and height 1024

      Examples:
        | kind                     |
        | VP8 (lossy)              |
        | VP8L (lossless)          |
        | VP8X (extended, still)   |

    Scenario Outline: A broken header makes the file unusable
      Given the station delivers <file>
      When alice fetches file 0
      Then the file is unusable

      Examples:
        | file                                                        |
        | a PNG whose first chunk is not IHDR                         |
        | a PNG whose IHDR length is 12                               |
        | a PNG whose IHDR CRC is wrong                               |
        | a PNG cut off inside IHDR                                   |
        | a JPEG with no SOF marker in the first 1 MiB                |
        | a JPEG whose marker walk needs more than 10,000 segments    |
        | a JPEG whose first SOF-range marker is DHT (FFC4) only      |
        | a JPEG cut off inside its SOF segment                       |
        | a JPEG whose SOF says height 0 (DNL-defined height)         |
        | a WebP whose RIFF size is larger than the file              |
        | a WebP whose chunk is neither VP8, VP8L nor VP8X            |
        | a WebP VP8 chunk with a bad start code                      |
        | a WebP VP8L chunk with a bad signature byte                 |

    Scenario Outline: The SOF must sit inside the first 1 MiB
      Given the station delivers a JPEG whose SOF segment ends at byte <end>
      When alice fetches file 0
      Then the file is <result>

      Examples:
        | end     | result   |
        | 61440   | usable   |
        | 1048576 | usable   |
        | 1048577 | unusable |

    Scenario: A JPEG with large EXIF and ICC segments before its SOF is still read
      Given the station delivers a JPEG with 900 KiB of APP1 and APP2 segments before its SOF
      When alice fetches file 0
      Then the broker measured the size from the SOF

    Scenario: No byte reaches the caller before the header checks pass
      Given the station delivers a JPEG whose SOF segment ends at byte 900000
      When alice fetches file 0
      Then the first byte alice receives is sent only after the broker has read the SOF
      And the broker never held more than 1 MiB of the file before that

  Rule: side and pixel limits (R1)

    Scenario Outline: Each side is 1 to 4096 and the total is at most 16,777,216 pixels
      Given the station delivers a well-formed PNG whose header says <w>x<h>
      When alice fetches file 0
      Then the file is <result>

      Examples:
        | w        | h        | result   |
        | 1        | 1        | usable   |
        | 4096     | 4096     | usable   |
        | 4096     | 1        | usable   |
        | 4097     | 1        | unusable |
        | 1        | 4097     | unusable |
        | 0        | 1024     | unusable |
        | 1024     | 0        | unusable |
        | 16777216 | 1        | unusable |
        | 65535    | 65535    | unusable |
        | 2147483647 | 2147483647 | unusable |

    Scenario: The limits are checked before any byte past the header is sent
      Given the station delivers a PNG whose header says 65535x65535
      When alice fetches file 0
      Then alice receives an error and no image bytes

    Scenario: A legal header over a request still caps the bill, not the file
      Given the station delivers a well-formed 2048x2048 PNG for a 1024x1024 request
      When alice fetches file 0
      Then the file is usable
      And it is billed at 1024x1024 (image_metering.feature)

  Rule: the shape must match the request (R6)

    Scenario Outline: The aspect ratio may be at most 2% off the requested size's
      Given alice's job asked for size "<requested>"
      And the station delivers a well-formed PNG whose header says <w>x<h>
      When alice fetches file 0
      Then the file is <result>

      Examples:
        | requested | w    | h    | result   |
        | 1024x1024 | 1024 | 1024 | usable   |
        | 1024x1024 | 512  | 512  | usable   |
        | 1024x1024 | 2048 | 2048 | usable   |
        | 1024x1024 | 1044 | 1024 | usable   |
        | 1024x1024 | 1045 | 1024 | unusable |
        | 1024x1024 | 1024 | 1004 | usable   |
        | 1024x1024 | 1024 | 1003 | unusable |
        | 1024x1024 | 1536 | 1024 | unusable |
        | 1024x1024 | 1024 | 1536 | unusable |
        | 1536x1024 | 1536 | 1024 | usable   |
        | 1536x1024 | 1024 | 1536 | unusable |
        | 1536x1024 | 1024 | 1024 | unusable |

    Scenario: A wrong-shape file is refused before any byte reaches the caller
      Given alice's job asked for size "1024x1024"
      And the station delivers a well-formed PNG whose header says 4096x1
      When alice fetches file 0
      Then alice receives 502 saying the station returned an unusable file
      And no byte of the file is sent to alice

  Rule: still images only (R1)

    Scenario Outline: Animated images are unusable
      Given the station delivers <file>
      When alice fetches file 0
      Then the file is unusable

      Examples:
        | file                                          |
        | an APNG (acTL chunk before the first IDAT)    |
        | an animated WebP (VP8X animation flag set)    |
        | a WebP with an ANIM chunk                     |

    Scenario: A PNG with an acTL chunk after IDAT is still a single image
      Given the station delivers a PNG whose only acTL chunk follows the IDAT chunks
      When alice fetches file 0
      Then the file is usable

  Rule: the bytes pass through unchanged (R2)

    Scenario: The caller receives exactly the bytes the station signed
      Given the station delivers a well-formed PNG with sha256 "S"
      When alice fetches file 0
      Then the bytes alice receives have sha256 "S"
      And the response Content-Length equals the receipt's byte count

    Scenario Outline: Metadata and trailing data are left alone
      Given the station delivers <file>
      When alice fetches file 0
      Then the file is usable
      And alice receives it byte for byte

      Examples:
        | file                                                  |
        | a PNG with tEXt and iTXt chunks                       |
        | a PNG with bytes after IEND                           |
        | a JPEG with EXIF and XMP APP segments                 |
        | a JPEG with a COM segment                             |
        | a JPEG with bytes after EOI                           |
        | a JPEG with a C2PA manifest                           |
        | a WebP with EXIF and XMP chunks                       |
        | a WebP whose RIFF size is smaller than the file       |

    Scenario: The broker never re-encodes or rewrites a file
      When alice fetches any usable file
      Then the broker has not decoded, re-encoded, stripped or rewritten it

  Rule: what the caller sees about the file (status, D4)

    Scenario: The status lists only fields the broker knows or measured
      Given the station's receipt for file 0 says media type "image/png", 1234567 bytes and sha256 "S"
      When alice reads the status before any fetch
      Then file 0 shows media_type "image/png", bytes 1234567 and sha256 "S"
      And file 0 shows no width or height yet

    Scenario: Width and height appear once measured
      Given alice has fetched file 0, a 1024x1024 PNG
      When alice reads the status
      Then file 0 shows width 1024 and height 1024

    Scenario: The station's own fields never reach the caller
      Given the station's result carries the extra keys "revised_prompt", "seed", "upstream", "debug" and "url"
      When alice reads the status and fetches file 0
      Then neither response contains those keys or their values

    Scenario: The provider is the registered station, whatever the result claims
      Given the station's result claims provider station "@openai"
      When alice reads the status
      Then the provider station is "@acme"

    Scenario Outline: Bad receipt entries make that file unusable without a fetch
      Given the station's receipt for file 0 has <entry>
      When alice reads the status
      Then file 0 is listed as unusable or the job fails with reason "unusable_file"

      Examples:
        | entry                                 |
        | byte count 0                          |
        | byte count 16777217                   |
        | byte count -1                         |
        | sha256 "xyz"                          |
        | sha256 of 63 hex characters           |
        | sha256 in uppercase hex               |
        | media type "video/mp4"                |
        | no media type                         |

  Rule: duplicates (R5)

    Scenario: Two files with the same sha256 are both listed and both deliverable
      Given alice's job for 2 images is delivered as two files with the same sha256
      When alice reads the status
      Then the job lists 2 files with the same sha256
      And alice can fully fetch file 0 and file 1
      And image_metering.feature bills the second of them 0

    Scenario: Same pixels, different bytes are two files
      Given alice's job for 2 images is delivered as the same picture saved twice with different metadata
      Then the job lists 2 files
