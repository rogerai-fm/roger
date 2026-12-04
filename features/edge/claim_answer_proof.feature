# ROGER EDGE - A CLAIM ANSWER IS TIED TO THE REQUEST THAT ASKED FOR IT.
#
# STATUS: APPROVED 2026-12-02 (founder: "ok to both specs"). Asked for by the founder 2026-12-02 ("2. ok") after
# the iOS 1.5 device tests (HANDOFF-rogerai-edge-ios-1.5.md, question 3).
#
# THE GAP. A device that was adopted, or forgotten and then readmitted, polls the authority's
# /edge/claim (claim.feature) and gets back a certificate (edgeauth.Response: node id, account,
# certificate, root). The request carries a fresh nonce, signed by the device's node key. The answer
# carries nothing tied to that nonce. A device that already holds the root checks the answer against
# it, and the iOS app also requires the new certificate to be newer than the one it holds. Even so, a
# recorded answer that is newer than what the device holds can be replayed to it. Example: an answer
# from a readmit that the owner then undid with a second forget. The device would believe it is a
# member while the Edge refuses it. It cannot make the device someone else, because the certificate
# is bound to the device's own key.
#
# THE CHANGE. Every claim answer carries `claim_proof`: the Edge root's ECDSA P-256 signature (hex,
# ASN.1 DER) over, joined by "\n":
#   "rogerai-edge-claim-answer/v1", the request's nonce, node_id, account, SHA-256 hex of the
#   certificate DER
# The root key is the one that signs the certificate, so a device that holds the root can check it
# with what it already has, as it checks the relay attestation (phone_consume.feature).
#
# HOW A DEVICE KNOWS TO REQUIRE IT. A device that does not yet hold a root cannot check a root's
# signature anyway, so this protects devices that already hold one: readmits and re-adoptions. The
# authority says it sends proofs in the presence answer over its TLS listener, `"claim_proof": true`
# beside `"ok": true`. That answer comes over a connection the device has already checked against
# the root. A device that has seen it requires `claim_proof` on every later claim answer from that
# Edge. A device that never saw it, because the Edge is older, accepts answers as it does today.
# Someone who strips the field gains nothing over the behaviour without it.
#
# GROUND TRUTH once built: internal/edgeauth (Response, Claim), internal/edgeauth/enrollhttp (the
# claim handler and the reference client enrollhttp.Claim), internal/edge/presence.go (the presence
# answer), internal/edgeauth/testdata/claim_proof_vectors.json (the golden vectors).
#
# Tags: @edge in internal/edgeauth and internal/edge; @security marks the trust checks.

Feature: A claim answer proves it was made for the request that asked for it

  Background:
    Given a local authority "shed" with its plain and TLS listeners up
    And a phone "gentle-ibex-14" that was a member, was forgotten, and has been readmitted

  # 1. THE PROOF

  @edge @security
  Scenario: a claim answer carries a root signature over the request's nonce
    When the phone claims with a fresh nonce
    Then the answer carries claim_proof
    And claim_proof verifies under the Edge root over the nonce, node id, account and certificate hash

  @edge @security
  Scenario: a first claim, before the device holds a root, carries the proof too
    Given a phone that was adopted and has never held this Edge's root
    When it claims
    Then the answer carries claim_proof, and it verifies under the root in the same answer

  @edge
  Scenario: the proof fits a golden vector the apps can test against
    Then a fixed root key, nonce, node id, account and certificate give the signed input in the vector file, byte for byte
    And the vector's signature verifies under the vector's root

  @edge @security
  Scenario: the proof is made with the root key and nothing else
    When the authority answers a claim
    Then claim_proof is signed by the key whose certificate is the Edge root
    And no other key the authority holds verifies it

  # 2. THE CHECK A DEVICE MAKES
  # Only phones claim today; roger's own CLI never does. The check is a Go function the reference
  # claim client uses and the golden vectors pin, so the iOS app and any later client check the
  # same bytes. Remembering the promise across restarts is the app's job and is out of scope here.

  @edge @security
  Scenario Outline: the reference claim client refuses an answer that fails, once proofs are required
    Given the reference claim client is told this Edge sends claim proofs
    When a claim answer arrives <how>
    Then the client refuses it and returns no certificate
    And it says "that answer was not made for this request"

    Examples:
      | how                                                  |
      | with no claim_proof                                  |
      | with a proof over another nonce (a recorded answer)  |
      | with a proof over another certificate                |
      | with a proof over another node id                    |
      | with a proof over another account                    |
      | with a proof signed by a key that is not the root    |
      | with a proof that is not hex or not a signature      |

  @edge
  Scenario: the reference claim client accepts an older Edge's answer when proofs are not required
    Given the reference claim client is not told this Edge sends claim proofs
    When a claim answer with no claim_proof arrives
    Then the client accepts it with the checks it makes today

  # 3. THE PROMISE

  @edge
  Scenario: the presence answer over TLS says proofs are sent
    When the phone presents over the TLS listener
    Then the answer is {"ok":true,"claim_proof":true}

  @edge @security
  Scenario: the plain listener does not make the promise
    When a member presents over the plain listener
    Then the answer does not carry claim_proof
    And so a forged plain answer cannot switch a device's checks on or off

  # 4. NOTHING ELSE CHANGES

  @edge
  Scenario: an older device that does not know the field still claims
    Given a device from before this change
    When it claims
    Then it receives its certificate and ignores claim_proof

  @edge @security
  Scenario: every claim refusal is unchanged
    Then the four claim refusals in claim.feature are answered exactly as before
    And none of those refusals carries a claim_proof
