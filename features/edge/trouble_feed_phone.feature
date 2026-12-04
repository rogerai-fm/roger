# ROGER EDGE - THE TROUBLE FEED FOR A PHONE: the same feed, on the authority's TLS listener.
#
# STATUS: APPROVED 2026-12-02 (founder: "ok to both specs"). Asked for by the founder 2026-12-02 ("1. ok") after
# the iOS 1.5 device tests (HANDOFF-rogerai-edge-ios-1.5.md, question 1).
#
# THE GAP. trouble_feed.feature (APPROVED 2026-09-26) serves the feed on each machine's face, over
# mutual TLS. A phone cannot present a client certificate: its node key is Ed25519 in CryptoKit,
# and Apple's Security framework has no SecKey type for it (phone_consume.feature says the same for
# turns). The phone talks to the AUTHORITY's listener instead, and there the three feed paths were
# never mounted, so every roger up to 7.2.2 answers them 404. The authority TLS listener's own
# header comment (cmd/rogerai/edgeauthtls.go) already says a phone's trouble reads go over it.
#
# PRIOR WORK. A branch from 2026-09-28 (wt/edge-trouble-phone-auth, one commit, never merged, no
# spec) built this on the PLAIN listener: internal/edge/troubleauth.go. The iOS app signs its feed
# requests to that wire. This spec keeps the wire and changes where it is served and how it refuses:
#   - TLS only. The TLS listener came after that branch (RULED 2026-10-13). A read, a ROGER and a
#     STAND BY are served only there, as /edge/phone/* are.
#   - One refusal for every identity failure, as phone_consume.feature has since its audit of
#     2026-10-13, so a captured certificate cannot tell a live member from a removed one. The old
#     branch said which check failed.
#   - Membership of this fleet is checked, as phone_consume.feature checks it, not only the root.
#
# THE WIRE (from troubleauth.go, kept so the app does not change). POST, JSON body, 64 KiB cap:
#   {"node_id","cert" (PEM leaf this authority issued),"since","rule","node","hours","nonce" (32
#    lowercase hex),"ts" (unix seconds),"sig" (hex Ed25519 by the certificate's key)}
# The signature covers, joined by "\n":
#   "rogerai-edge-trouble/v1", node_id, PATH, since, rule, node, hours, nonce, ts
# Freshness is presence's: 5 minutes either way. The path is inside it, so a captured read cannot be
# replayed as an acknowledgement. Fields an action does not use travel empty and are still signed.
# The answer to a read is the same JSON the face's GET /edge/trouble gives (the AlertLog feed).
# ROGER and STAND BY answer as the face does.
#
# GROUND TRUTH once built: internal/edge/troubleauth.go (ported from the old branch),
# cmd/rogerai/edgehost.go (the authority mux), cmd/rogerai/edgeauthtls.go (plain vs TLS),
# internal/edge/alertlog.go (the same log, names, attribution and the 1..8 hour clamp).
#
# Tags: @edge runs in internal/edge against a real handler; @authority in cmd/rogerai against a real
# authority with its plain and TLS listeners; @security marks the trust checks.

Feature: A member phone reads and answers the trouble feed on the authority's TLS listener

  Background:
    Given a local authority "shed" with its plain and TLS listeners up
    And a member phone "gentle-ibex-14" holding a certificate the authority issued
    And "desk" is a member that ran over 85 degrees, so one call is standing

  # 1. WHERE IT IS SERVED

  @authority
  Scenario: the phone reads the standing calls over the TLS listener
    When the phone posts a signed read to /edge/trouble on the TLS listener
    Then it receives the standing call for "desk", "cpu_temp > 85", with the value
    And the answer is the same feed the face gives a member over mutual TLS, field for field

  @authority @security
  Scenario Outline: the plain listener sends the phone to the TLS listener
    When the phone posts a signed <action> to <path> on the plain listener
    Then it is answered 421 with "a phone's requests are served over TLS on port <port>"
    And the answer carries the Roger-Edge-TLS and Roger-Edge-Authority headers
    And nothing about the fleet is in the answer
    And the call is not acknowledged or quieted

    Examples:
      | action   | path                  |
      | read     | /edge/trouble         |
      | ROGER    | /edge/trouble/roger   |
      | STAND BY | /edge/trouble/standby |

  @authority
  Scenario: an authority whose TLS listener could not start does not serve the feed in the clear
    Given the authority's TLS listener could not start
    When the phone posts a signed read to /edge/trouble on the plain listener
    Then it is refused with 503 "this Edge cannot serve that privately right now"
    And nothing about the fleet is in the answer

  @authority
  Scenario: the face keeps serving the feed over mutual TLS, unchanged
    When a member machine GETs /edge/trouble on the face with its client certificate
    Then it receives the same standing call

  # 2. ANSWERING A CALL

  @edge
  Scenario: the phone says ROGER and the call is acknowledged in its name
    When the phone posts a signed ROGER for "desk" "cpu_temp > 85"
    Then the call is acknowledged by "gentle-ibex-14"
    And the TUI, the console and the face's feed all show it acknowledged by that name

  @edge
  Scenario Outline: STAND BY quiets a call for a bounded time
    When the phone posts a signed STAND BY for "desk" "cpu_temp > 85" for <asked> hours
    Then the call is quieted for <given> hours, attributed to "gentle-ibex-14"

    Examples:
      | asked | given |
      | 1     | 1     |
      | 8     | 8     |
      | 0     | 1     |
      | 9     | 8     |
      | -3    | 1     |

  @edge
  Scenario: ROGER or STAND BY with no rule or node is refused
    When the phone posts a signed ROGER with an empty rule
    Then it is answered 400 "rule and node required"
    And nothing is recorded

  @edge
  Scenario: ROGER for a call that is not standing changes nothing and says so
    When the phone posts a signed ROGER for "desk" "disk_used > 90"
    Then it is answered 404 "no such standing call"
    And nothing is recorded

  @edge
  Scenario: the feed tells the phone what is new since its cursor
    Given the phone read the feed and kept the cursor it was given
    And "desk" cooled and ran hot again
    When the phone posts a signed read with that cursor
    Then the transitions are the clear and the firing, in order
    And a new cursor is given
    And the standing calls are still complete

  @edge
  Scenario: a cursor the feed did not give is refused
    When the phone posts a signed read with the cursor "yesterday"
    Then it is answered 400 "since must be a cursor this feed gave you"

  # 3. WHO MAY ASK

  @edge @security
  Scenario Outline: every identity failure is the one refusal
    Given <failure>
    When the request reaches the feed
    Then it is answered 403 "that request could not be verified as a member of this Edge"
    And the answer names no call, no member and no count
    And nothing is recorded in the log or the read record

    Examples:
      | failure                                                         |
      | the body carries no certificate                                 |
      | the certificate does not parse                                  |
      | the certificate is under another Edge's root                    |
      | the certificate has expired                                     |
      | the certificate was revoked when the owner forgot the phone     |
      | the node id is not the one the certificate's key derives        |
      | the certificate is good but the node is not in this fleet       |
      | the signature is missing                                        |
      | the signature was made by another key                           |
      | the signature covers a different since, rule, node or hours     |
      | the signature was made for the read path and sent to ROGER      |
      | the signature was made for ROGER and sent to STAND BY           |

  @edge @security
  Scenario: a revocation made while the authority runs is honoured on the next request
    Given the phone read the feed a moment ago
    When the owner forgets the phone
    And the phone posts another signed read
    Then it gets the one refusal

  @edge @security
  Scenario Outline: a request outside its time is refused for what it says
    Given a signed read whose ts is <skew> from the authority's clock
    When it reaches the feed
    Then it is answered <status>

    Examples:
      | skew              | status                                                  |
      | 30 seconds behind | 200                                                     |
      | 30 seconds ahead  | 200                                                     |
      | 6 minutes behind  | 403 "that request is stale: check this device's clock" |
      | 6 minutes ahead   | 403 "that request is stale: check this device's clock" |

  @edge @security
  Scenario: a request seen once is not served twice
    Given the phone posted a signed ROGER that was served
    When the same body is posted again
    Then it is answered 403 "that request was already seen"
    And the call carries one acknowledgement

  @edge @security
  Scenario Outline: what is not a request is refused before anything is checked
    When <request> reaches the feed
    Then it is answered <status>

    Examples:
      | request                              | status |
      | a GET                                | 405    |
      | a body that is not JSON              | 400    |
      | a body over 64 KiB                   | 413    |
      | a nonce that is not 32 lowercase hex | 400    |

  @edge @security
  Scenario: the table of seen nonces is bounded
    When 100000 distinct signed reads arrive inside the freshness window
    Then the authority's memory for nonces stays bounded
    And a replay of a request still inside the window is refused

  @edge @security
  Scenario: nothing a caller sends reaches a log line
    When signed and unsigned requests arrive with certificates, signatures and cursors
    Then no log line carries a certificate, a signature or a nonce

  # 4. THE PHONE AND THE CONSOLE AGREE

  @authority
  Scenario: the phone's feed and the console's Trouble section show the same calls
    Given "desk" is over 85 degrees and "pi-loft" has gone dark
    When the phone reads the feed and the owner opens the console's EDGE tab
    Then both list the same standing calls, by the same unit, rule and priority
    And a ROGER sent from the phone shows as acknowledged by "gentle-ibex-14" on the console
