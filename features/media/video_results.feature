# Media API: what the broker checks in a delivered video. @media @video @security
#
# v3.4, approved by the founder 2026-12-09 (docs/media-api.md v3.4, 2026-12-09). v3.5 (2026-12-12,
# phase V0, founder rulings): fragmented MP4 is deferred (a moof is unusable); the duration is the stts
# sum rounded down to the millisecond; 8 to 120 fps is approved; the edit-list tolerance is pinned;
# the delivered shape is checked against the job's aspect. Fixtures use acme/ model ids.
#
# The broker reads every video as it streams from the station to the caller (media_delivery.feature)
# and meters it while it passes. It never stores the file (founder ruling 7) and it never screens or
# decodes the pictures (founder ruling 2: output is not screened in this phase). So the checks here
# are only what the meter and the caller's player need: the container, the tracks, the true duration,
# the resolution tier, and the hash the station signed. Every reading is from box headers and sample
# tables; no frame is decoded.
#
# Ground truth (checked on origin/main e6904543c):
#   cmd/rogerai-broker/audio.go       ttsContentType: the broker sniffs bytes rather than trusting a
#                                     station-declared type; transcriptText: shape check, never forward
#                                     an unrecognized body.
#   internal/protocol/protocol.go     UsageReceipt, node signature (VerifyNode); v2 adds file sha256s.
#   features/search/result_validation.feature  the "station is untrusted, rebuild or refuse" precedent.
#   ISO/IEC 14496-12 box layout (ftyp, moov, mvhd, trak, tkhd, mdia, mdhd, hdlr, stbl, stsd, stts,
#   elst, mdat, moof, trun) as the parser's reference.
#
# DECISIONS PINNED BY THIS SPEC (docs/media-api.md v3.3):
#   R3  MP4 with moov before mdat (faststart, so it can be measured while streaming). H.264 or H.265
#       video, exactly one video track, an AAC audio track if and only if the job's tier says audio,
#       only "vide" and "soun" handler types read on trak/mdia/hdlr (a hdlr inside moov/udta/meta is
#       metadata and is not checked). Edit lists, per track (video and audio alike): at most one
#       entry, rate 1, media_time 0 to 1 s, and a segment duration within one frame of the track's
#       duration, ignoring media_time (founder ruling 2026-12-12); since RR15 (founder approval
#       2026-12-14) the clip is billed only for the frames its edit shows, so an edit may skip at
#       most about one frame plus 100 ms of them. A top-level moof is unusable in
#       this phase: fragmented MP4 is deferred (2026-12-12). Top level: ftyp first,
#       then one moov before the media data; uuid, free, skip, styp, sidx and mfra boxes are allowed
#       anywhere after ftyp (C2PA provenance arrives as a top-level uuid before moov, live
#       2026-12-09; styp, sidx and mfra are common in fragmented MP4, founder ruling 2026-12-09
#       evening). They are never
#       parsed for the meter, count toward the file size, the box count and the Z2 hold. Any other
#       top-level box type is unusable.
#   R4  duration is the sum of the video track's sample durations (stts) over the media timescale,
#       rounded down to the whole millisecond. It must agree with mvhd within one frame, else
#       unusable. The average frame rate must be 8 to 120 fps. Width and height come from the
#       sample entry as stored and must agree with tkhd. The short side must be within 10% of the
#       tier (480, 720, 1080), and W:H within 2% of the job's aspect (16:9, 9:16 or 1:1).
#   R5  one file per video job; a file whose sha256 is not the one in the node-signed receipt is
#       unusable.
#   R2  bytes are passed through unchanged; metadata boxes are not inspected or removed.
#   D7  at most 256 MiB, enforced while streaming.
#   P5  max_seconds 1..60; a file longer than max_seconds + 1 s is unusable.
#   Z2  the broker may hold up to 8 MiB before the first byte reaches the caller, to read the moov;
#       a moov over 8 MiB is unusable. Box parser bounds: nesting depth at most 8, at most 10,000
#       boxes in the file's box tree. Over either bound: unusable.
#   Z1  a file found unusable on its first full fetch or on a verify try is written off; a video job
#       has one file, so the job becomes failed with unusable_file and the hold is refunded.
#
# Audit findings resolved here: meter inflation through mvhd/tkhd (duration now from sample
# durations, cross-checked), stretched frames and edit lists (one plain entry only), fragmented MP4
# (measured from trun, not refused), resolution from the sample entry cross-checked with tkhd, track
# allowlist. Overturned by v2: frame sampling, decoding, sandboxed decoder and unscreened trailing
# data (no output screen), whole-file evidence storage (no output screen, no media store).
#
# RESOLVED 2026-12-12 (founder): an average frame rate of 8 to 120 fps, frames over the stts
# duration, so one long still frame is not billed as video. (The 8 MiB moov cap is pinned by Z2.)
#
# OPEN (accepted risk): bytes served to Range requests after settle cannot be checked against the
# whole-file sha256. The caller already received and the broker already verified the full file on the
# settling fetch; a station that serves different bytes to later ranges is a report matter.
# FB3 (2026-12-13): every answer names the whole file's sha256, so a client can check what it
# assembles from ranges (media_delivery.feature).
#
# RESOLVED 2026-12-09 (live): x-ai/grok-imagine-video-1.5-lite via OpenRouter returns faststart MP4
# (ftyp, uuid, moov, free, mdat), duration from stts within one frame of mvhd. Faststart stays required.

@media @video @results @security
Feature: The broker measures every delivered video from its boxes and refuses what it cannot measure

  Background:
    Given a consumer "alice" with a funded wallet
    And a declared video station "@house" for "acme/video-1" at 720p, no audio, aspects "16:9,9:16,1:1", max_seconds 10, 140000 credits per 1,000,000 seconds, min_per_clip 0.50
    And alice has a 5 second 16:9 job that is ready

  Rule: the container is faststart MP4 (R3)

    Scenario Outline: The ftyp major brand decides the container
      Given the file's ftyp major brand is "<brand>"
      When alice fetches the content
      Then the file is <result>

      Examples:
        | brand | result   |
        | isom  | usable   |
        | mp42  | usable   |
        | mp41  | usable   |
        | avc1  | usable   |
        | iso6  | usable   |
        | qt    | unusable |
        | M4V   | unusable |
        | 3gp4  | unusable |
        | heic  | unusable |
        | ""    | unusable |

    Scenario Outline: Files that are not MP4 at all are unusable
      Given the station delivers <file>
      When alice fetches the content
      Then the file is written off and the job fails with unusable_file

      Examples:
        | file                         |
        | a WebM file                  |
        | a Matroska file              |
        | an animated GIF              |
        | a PNG image                  |
        | an HTML page                 |
        | a ZIP archive                |
        | zero bytes                   |
        | 7 bytes of an ftyp box       |

    Scenario: moov before mdat is usable
      Given the file's top-level boxes are ftyp, moov, mdat
      Then the file is usable

    Scenario: moov after mdat is unusable (not faststart)
      Given the file's top-level boxes are ftyp, mdat, moov
      Then the file is unusable
      And the broker never buffered the mdat to find the moov

    Scenario Outline: uuid, free, skip, styp, sidx and mfra are allowed at the top level, other unknown boxes are not
      Given the file's top-level boxes are <boxes>
      Then the file is <result>

      Examples:
        | boxes                              | result   |
        | ftyp, uuid, moov, free, mdat       | usable   |
        | ftyp, free, moov, mdat             | usable   |
        | ftyp, moov, mdat, uuid             | usable   |
        | ftyp, uuid, uuid, moov, mdat       | usable   |
        | ftyp, moov, free, mdat, free       | usable   |
        | ftyp, skip, moov, mdat             | usable   |
        | ftyp, styp, sidx, moov, mdat       | usable   |
        | ftyp, moov, mdat, mfra             | usable   |
        | ftyp, moov, sidx, moof, mdat, mfra | unusable |
        | ftyp, sidx, moov, mdat, skip       | usable   |
        | uuid, ftyp, moov, mdat             | unusable |
        | ftyp, moov, junk, mdat             | unusable |
        | ftyp, wide, moov, mdat             | unusable |
        | ftyp, meta, moov, mdat             | unusable |
        | ftyp, moov, moov, mdat             | unusable |

    Scenario: A top-level uuid box is never read for the meter
      Given the file's top-level boxes are ftyp, uuid, moov, mdat
      And the uuid payload holds bytes shaped like an mvhd box saying 60 seconds
      And the moov's video track sums to 5 seconds
      Then the file is metered at 5 seconds

    Scenario: uuid and free boxes count toward the file size
      Given the offer's size cap is 256 MiB
      And the file is a usable 255 MiB MP4 plus a 2 MiB top-level free box
      Then the file is unusable for size

    Scenario: A uuid before moov counts toward the 8 MiB the broker may hold
      Given the file's top-level boxes are ftyp, a 9 MiB uuid, moov, mdat
      Then the file is unusable
      And the broker held no more than 8 MiB before giving up

    Scenario: The live upstream layout is usable
      Given an 848x480 H.264 file of 121 samples of 512 at timescale 12288 with one AAC track at timescale 48000
      And its top-level boxes are ftyp, uuid of 13,672 bytes, moov, free, mdat
      And mvhd says 5042 at timescale 1000
      And the video edit list is one entry with media_time 1024, segment 5042 ms and rate 1
      And the audio edit list is one entry with media_time 1024 at timescale 48000 and rate 1
      And moov/udta/meta has its own hdlr of type "mdir" and a JPEG cover
      And the job is 480p, 16:9, with audio
      Then the file is usable and metered at 5041 milliseconds

    Scenario: A moof is unusable in this phase (fragmented MP4 is deferred)
      Given the file is ftyp, moov, then moof and mdat pairs
      Then the file is unusable

    @later
    Scenario: Fragmented MP4 with moov first and moof fragments is usable
      Given the file is ftyp, moov, then moof and mdat pairs
      Then the file is usable and its duration comes from the trun sample durations
      # Deferred 2026-12-12: no upstream in use sends fragments. Kept for the phase that reads trun.

    Scenario: The declared media type must agree with the bytes
      Given the station declares "video/mp4" for a WebM file
      Then the file is unusable

    Scenario: The response Content-Type comes from the bytes, not the station
      Given the station declares "text/html" for a valid MP4
      Then the file is unusable
      And a valid MP4 declared as "video/mp4" is served as "video/mp4"

  Rule: tracks (R3)

    Scenario Outline: The video codec
      Given the video track's sample entry is "<codec>"
      Then the file is <result>

      Examples:
        | codec | result   |
        | avc1  | usable   |
        | avc3  | unusable |
        | hvc1  | usable   |
        | hev1  | unusable |
        | av01  | unusable |
        | vp09  | unusable |
        | mp4v  | unusable |
        | encv  | unusable |

    Scenario: A video sample may repeat the decoder configuration's SPS (RR2)
      Given the first video sample carries the decoder configuration's SPS
      Then the file is usable

    Scenario: An SPS in a video sample that the decoder configuration does not hold is unusable (RR2)
      Given the first video sample carries an SPS that codes 424 by 240
      Then the file is unusable

    Scenario: A NAL length that runs past its video sample is unusable (RR2)
      Given the first video sample has a NAL length longer than the sample
      Then the file is unusable

    Scenario: A movie header that rotates the clip is unusable (RR3)
      Given the file's mvhd matrix rotates it 90 degrees
      Then the file is unusable

    Scenario: No video track is unusable
      Given the file has only an audio track
      Then the file is unusable

    Scenario: Two video tracks are unusable
      Given the file has two vide tracks
      Then the file is unusable

    Scenario Outline: Only vide and soun handlers are allowed
      Given the file has a video track and a track with handler "<handler>"
      Then the file is <result>

      Examples:
        | handler | result   |
        | soun    | usable on an audio offer, unusable on a silent offer |
        | text    | unusable |
        | sbtl    | unusable |
        | subt    | unusable |
        | tmcd    | unusable |
        | meta    | unusable |
        | hint    | unusable |

  Rule: an audio track exactly when the offer says audio (R3)

    Scenario Outline: Audio presence must match the offer
      Given the offer audio is <offer_audio>
      And the file <has_audio>
      Then the file is <result>

      Examples:
        | offer_audio | has_audio                         | result   |
        | true        | has one AAC (mp4a) track          | usable   |
        | true        | has no audio track                | unusable |
        | true        | has an Opus audio track           | unusable |
        | true        | has two AAC tracks                | unusable |
        | false       | has no audio track                | usable   |
        | false       | has one AAC track                 | unusable |

    Scenario: An audio track with no samples counts as missing
      Given the offer audio is true
      And the file's AAC track has zero samples
      Then the file is unusable

  Rule: size (D7)

    Scenario Outline: At most 256 MiB
      Given the file is <size>
      Then the file is <result>

      Examples:
        | size                | result   |
        | 256 MiB exactly     | usable   |
        | 256 MiB plus 1 byte | unusable |
        | 1 GiB               | unusable |

    Scenario: The cap is enforced while streaming
      Given the station starts streaming a 1 GiB file
      When 256 MiB plus 1 byte have passed
      Then the stream to the caller is aborted at once
      And the file is written off, the job fails with unusable_file and alice is refunded

  Rule: duration is the sum of sample durations (R4, M3, P5)

    Scenario Outline: The duration a station can claim is the duration it delivered
      Given the video track timescale is <timescale>
      And the stts sample durations sum to <sum>
      And mvhd says <mvhd> in its own timescale of 1000
      Then the measured duration is <measured>

      Examples:
        | timescale | sum                    | mvhd  | measured                  |
        | 12288     | 121 samples of 512     | 5042  | 5041 ms                   |
        | 30000     | 149 samples of 1001    | 4972  | 4971 ms                   |
        | 30000     | 150 samples of 1001    | 5005  | 5005 ms                   |
        | 90000     | 120 samples of 3750    | 5000  | 5000 ms                   |
        | 24        | 120 samples of 1       | 5000  | 5000 ms                   |
        | 30000     | 150 samples of 1001    | 5100  | unusable (mvhd disagrees) |
        | 30000     | 150 samples of 1001    | 5038  | 5005 ms                   |
        | 30000     | 150 samples of 1001    | 5039  | unusable (mvhd disagrees) |

    Scenario: One frame of tolerance between mvhd and the sample sum
      Given the frame duration is 33.367 ms
      Then mvhd within 33.367 ms of the sample sum is accepted
      And mvhd 33.368 ms or more away is unusable

    Scenario: One frame stretched to fill the clip is not 5 seconds of video
      Given the file has 1 sample with duration 5 seconds
      Then the file is unusable
      # a single long-lived frame is a still, not a video; minimum frame rate below

    Scenario Outline: A minimum frame rate
      Given the file's average frame rate from the sample table is <fps>
      Then the file is <result>

      Examples:
        | fps   | result   |
        | 8     | usable   |
        | 7.99  | unusable |
        | 24    | usable   |
        | 60    | usable   |
        | 120   | usable   |
        | 120.1 | unusable |

    Scenario Outline: Duration bounds
      Given the offer's max_seconds is 10
      And the measured duration is <ms> milliseconds
      Then the file is <result>

      Examples:
        | ms    | result   |
        | 0     | unusable |
        | 1     | usable   |
        | 11000 | usable   |
        | 11001 | unusable |

    Scenario: A zero timescale is unusable, never a division by zero
      Given the video track mdhd timescale is 0
      Then the file is unusable

    Scenario: A sample count that overflows is unusable
      Given the stts entry count claims 4294967295 entries in a 1 KiB box
      Then the file is unusable and the reader allocates nothing for those entries

    Scenario: A header claiming a long duration over a short sample table bills the sample table
      Given mvhd and tkhd claim 10 seconds
      And the stts samples sum to 10 seconds but the mdat holds only 1 second of sample bytes
      Then the file is unusable (sample sizes do not fit in mdat)

  Rule: edit lists (R3)

    Scenario Outline: At most one plain edit list entry, its segment within one frame of the track
      Given the video track is 5041.667 ms at 24 fps (one frame is 41.667 ms)
      And the video track's edit list is <elst>
      Then the file is <result>

      Examples:
        | elst                                                                   | result   |
        | absent                                                                 | usable   |
        | one entry, media_time 0, rate 1, segment 5042 ms                       | usable   |
        | one entry, media_time 83 ms (the live priming offset), segment 5042 ms | usable   |
        | one entry, media_time 1 s, segment 5042 ms                             | unusable |
        | one entry, media_time 1.001 s, segment 5042 ms                         | unusable |
        | one entry, media_time 0, segment 5083 ms (within one frame)            | usable   |
        | one entry, media_time 0, segment 5084 ms (more than one frame)         | unusable |
        | one entry, media_time 0, segment 5000 ms (within one frame)            | usable   |
        | one entry, media_time 0, segment 4999 ms (more than one frame)         | unusable |
        | two entries                                                            | unusable |
        | one entry with media_rate 0 (a dwell)                                  | unusable |
        | one empty edit (media_time -1)                                         | unusable |
        | one entry whose duration exceeds the track by 1 second                 | unusable |
      # The tolerance ignores media_time (founder ruling 2026-12-12): the live clip's segment runs
      # about 83 ms past the end of its media, and it is usable. Its media_time skips only the
      # B-frame delay before the first frame is shown. An edit that skips 1 s of shown frames is
      # billed only for what it shows, and then mdhd is about 1 s longer than that, so it is
      # unusable (RR15, founder approval 2026-12-14).

    Scenario Outline: The audio track's edit list follows the same rule
      Given the job is with audio and the AAC track's edit list is <elst>
      Then the file is <result>

      Examples:
        | elst                                                       | result   |
        | one entry, media_time 21 ms (1024 at 48000), rate 1          | usable   |
        | two entries                                                | unusable |
        | one entry, media_time 1.5 s                                | unusable |

  Rule: the resolution tier (R4)

    Scenario Outline: The short side must be within 10% of the tier
      Given the offer resolution is <tier> and the job's aspect is 16:9
      And the video sample entry width and height are <w> by <h>
      Then the file is <result>

      Examples:
        | tier  | w    | h    | result   |
        | 480p  | 854  | 480  | usable   |
        | 480p  | 848  | 480  | usable   |
        | 480p  | 768  | 432  | usable   |
        | 480p  | 766  | 431  | unusable |
        | 480p  | 939  | 528  | usable   |
        | 480p  | 941  | 529  | unusable |
        | 720p  | 1280 | 720  | usable   |
        | 720p  | 1152 | 648  | usable   |
        | 720p  | 1150 | 647  | unusable |
        | 720p  | 1408 | 792  | usable   |
        | 720p  | 1410 | 793  | unusable |
        | 1080p | 1920 | 1080 | usable   |
        | 1080p | 1728 | 972  | usable   |
        | 1080p | 1726 | 971  | unusable |
        | 1080p | 2112 | 1188 | usable   |
        | 1080p | 2114 | 1189 | unusable |

    Scenario Outline: The delivered shape must be the job's aspect, within 2% (founder ruling 2026-12-12)
      Given the offer resolution is <tier>
      And the job's aspect is <aspect>
      And the video is <w> by <h>
      Then the file is <result>

      Examples:
        | tier | aspect | w    | h    | result   |
        | 720p | 16:9   | 1280 | 720  | usable   |
        | 720p | 9:16   | 720  | 1280 | usable   |
        | 720p | 1:1    | 720  | 720  | usable   |
        | 480p | 16:9   | 848  | 480  | usable   |
        | 480p | 9:16   | 480  | 848  | usable   |
        | 480p | 1:1    | 480  | 480  | usable   |
        | 480p | 16:9   | 816  | 480  | unusable |
        | 480p | 1:1    | 490  | 480  | unusable |
        | 720p | 9:16   | 1280 | 720  | unusable |
        | 720p | 16:9   | 720  | 1280 | unusable |
        | 720p | 1:1    | 1280 | 720  | unusable |
        | 720p | 16:9   | 720  | 720  | unusable |
        | 720p | 9:16   | 480  | 854  | unusable |
      # 848x480 is 0.6% off 16:9; 816x480 is 4.4% off; 490x480 is 2.1% off 1:1. The last row has the
      # right shape at the wrong tier (short side 480 on a 720p job).

    Scenario: The shape is read as stored, so a rotated clip is not turned upright
      Given the job's aspect is 9:16 at 720p
      And the file is stored as 1280 by 720 with a tkhd matrix that rotates it 90 degrees
      Then the file is unusable
      # SB4 (2026-12-13, closes video open question 4): any rotation, flip or scale in the video
      # tkhd matrix is unusable; a translation is ignored.

    Scenario: A landscape clip turned to portrait by its matrix is not a 16:9 clip (SB4)
      Given the job's aspect is 16:9 at 720p
      And the file is stored as 1280 by 720 with a tkhd matrix that rotates it 90 degrees
      Then the file is unusable

    Scenario: The size is the one the SPS codes, not the one the headers claim (SB1)
      Given the offer resolution is 1080p and the job's aspect is 16:9
      And the video sample entry is 1920 by 1080
      And its SPS codes 848 by 480
      Then the file is unusable
      # A small encode with its sample entry and tkhd edited to 1920x1080 is never paid as 1080p.

    Scenario: An SPS that codes the sample entry's size, after cropping, is usable (SB1)
      Given the offer resolution is 480p and the job's aspect is 16:9
      And the video sample entry is 854 by 480
      And its SPS codes 854 by 480
      Then the file is usable
      # 854 is not a whole number of macroblocks: the SPS codes 864 and crops 10.

    Scenario Outline: Files a player cannot play are unusable (SB2, SB3)
      Given the file has <what>
      Then the file is unusable

      Examples:
        | what                                              |
        | a zero-byte sample                                |
        | a second stts in its video track                  |
        | an H.264 track with no avcC                       |
        | an audio chunk that points at the video's bytes   |
        | an mp4a audio track whose esds names MP3          |
        | a sample description too short for its one entry  |

    Scenario: A 480p file on a 1080p offer is a station lie
      Given the offer resolution is 1080p and the job's aspect is 16:9
      And the file is 854 by 480
      Then the file is unusable, the job fails and alice is refunded

    Scenario: A 1080p file on a 720p offer is unusable too
      Given the offer resolution is 720p
      And the file is 1920 by 1080
      Then the file is unusable

    Scenario Outline: Degenerate dimensions are unusable
      Given the video sample entry is <w> by <h>
      Then the file is unusable

      Examples:
        | w     | h     |
        | 0     | 720   |
        | 1280  | 0     |
        | 65535 | 720   |
        | 1280  | 65535 |

    Scenario: The tkhd size and the sample entry size must agree
      Given tkhd says 1920 by 1080 and the avc1 sample entry says 854 by 480
      Then the file is unusable

  Rule: hostile boxes never crash or hang the reader

    Scenario Outline: Broken box structure is unusable
      Given the file has <defect>
      When alice fetches the content
      Then the file is unusable within 1 second of reading the boxes
      And the broker process keeps serving other requests

      Examples:
        | defect                                              |
        | a box size of 0 before the end of the file          |
        | a box size of 1 with a 64-bit size past the file    |
        | a box size smaller than its 8-byte header           |
        | a moov nested 10000 boxes deep                      |
        | boxes nested 9 deep                                 |
        | 10001 boxes in the file's box tree                  |
        | a stsd that claims 1000000 entries                  |
        | an stts that claims more samples than the stsz      |
        | two moov boxes                                      |
        | a trak with no mdia                                 |
        | a truncated moov                                    |
        | a mdat that ends before the last sample's bytes     |

    Scenario: The reader keeps only box headers and sample tables in memory
      Given a valid 256 MiB file
      When it streams to the caller
      Then the broker's memory for that stream stays under the stream chunk buffer plus the moov size
      And the moov itself is capped at 8 MiB, over which the file is unusable

    Scenario Outline: The parser bounds, both sides (Z2)
      Given the file's box tree has <shape>
      Then the file is <result>

      Examples:
        | shape                                  | result   |
        | a maximum nesting depth of 8           | usable   |
        | a maximum nesting depth of 9           | unusable |
        | 10000 boxes in total                   | usable   |
        | 10001 boxes in total                   | unusable |

    Scenario Outline: The moov hold before the first byte (Z2)
      Given the file's moov is <size>
      When alice fetches the content in full
      Then <outcome>

      Examples:
        | size                 | outcome                                                     |
        | 64 KiB               | the first byte reaches alice once the moov has been read     |
        | 8 MiB exactly        | the first byte reaches alice after the broker held 8 MiB     |
        | 8 MiB plus 1 byte    | the file is unusable and no byte reaches alice               |

    Scenario: Bytes held for the moov are never written anywhere
      When the broker holds a 6 MiB moov before forwarding it
      Then those bytes live only in that stream's memory and are dropped when the stream ends

  Rule: bytes are passed through unchanged and match the signed hash (R2, R5)

    Scenario: The fetched bytes are the delivered bytes
      When alice fetches the content
      Then the bytes she receives have the sha256 in the node-signed receipt

    Scenario: A file whose hash is not the signed one is unusable
      Given the station streams bytes whose sha256 differs from its signed receipt
      Then the stream is aborted, the file is written off, the job fails with unusable_file, and alice is refunded

    Scenario: The hash is checked on every fetch, not only the first
      Given alice's job has settled
      When the station streams different bytes on her second fetch
      Then that fetch is aborted
      And her balance does not change
      And the job stays settled

    Scenario: A Range request after settle is not hash-checked (accepted risk)
      Given alice's job has settled
      When she fetches the content with Range "bytes=0-1048575"
      Then the response status is 206
      And the broker does not claim those bytes match the signed hash
      # FB3 (2026-12-13): the answer names the WHOLE file's sha256 (X-RogerAI-SHA256, Repr-Digest),
      # for a client that assembles ranges to check; it never sends a Content-Digest or ETag that
      # would claim the range itself was checked.

    Scenario: Metadata boxes pass through untouched
      Given the file carries udta and uuid boxes inside moov
      Then the file is usable and those boxes reach alice unchanged
      # founder ruling 2: output is not screened in this phase; the broker does not read them

    Scenario: The station identity on the job comes from the registration record
      Given the file's metadata names a different station
      Then the job's provider is still "@house"
