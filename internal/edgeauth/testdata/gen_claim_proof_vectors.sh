#!/bin/sh
# Generate claim_proof_vectors.json independently of the Go code, with openssl and the shell only.
#
# The claim answer proof (internal/edgeauth, features/edge/claim_answer_proof.feature) is:
#
#   input = utf8("rogerai-edge-claim-answer/v1" "\n" nonce "\n" node_id "\n" account "\n"
#                lowercase hex(SHA-256(certificate DER)))
#   proof = lowercase hex(ASN.1 DER ECDSA P-256 signature over SHA-256(input)), by the Edge root key
#
# ECDSA signatures are randomised, so a run makes new keys and new signatures. What every
# implementation must reproduce is `input_hex` byte for byte, and every `proof_hex` must verify under
# `root_pem`. The private keys are thrown away; none is written to this file or the repo.
# Run from this directory:  sh gen_claim_proof_vectors.sh > claim_proof_vectors.json
set -eu
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"

openssl ecparam -name prime256v1 -genkey -noout -out root.key 2>/dev/null
openssl req -x509 -new -key root.key -subj "/CN=claim-proof-vector-root" -days 36500 -sha256 -out root.pem 2>/dev/null
openssl ecparam -name prime256v1 -genkey -noout -out other.key 2>/dev/null
openssl ecparam -name prime256v1 -genkey -noout -out leaf.key 2>/dev/null
openssl req -new -key leaf.key -subj "/CN=n_3f9a1c2b7d4e5f60a1b2c3d4e5f60718293a4b5c6d7e8f90" -out leaf.csr 2>/dev/null
openssl x509 -req -in leaf.csr -CA root.pem -CAkey root.key -set_serial 7 -days 36500 -sha256 -outform DER -out leaf.der 2>/dev/null

hexof() { od -An -v -tx1 "$1" | tr -d ' \n'; }
pemjson() { awk 'BEGIN{ORS=""} {printf "%s\\n", $0}' "$1"; }

cert_hex=$(hexof leaf.der)
cert_sha=$(openssl dgst -sha256 -r leaf.der | cut -d' ' -f1)

vector() { # name nonce node account
  printf 'rogerai-edge-claim-answer/v1\n%s\n%s\n%s\n%s' "$2" "$3" "$4" "$cert_sha" > in.bin
  openssl dgst -sha256 -sign root.key -out sig.der in.bin
  printf '    {"name": "%s", "nonce": "%s", "node_id": "%s", "account": "%s", "input_hex": "%s", "proof_hex": "%s"}' \
    "$1" "$2" "$3" "$4" "$(hexof in.bin)" "$(hexof sig.der)"
}

printf 'rogerai-edge-claim-answer/v1\nffffffffffffffffffffffffffffffff\nn_3f9a1c2b7d4e5f60a1b2c3d4e5f60718293a4b5c6d7e8f90\nlocal\n%s' "$cert_sha" > other.bin
openssl dgst -sha256 -sign other.key -out othersig.der other.bin

# Every value is made before the file is written, so a failed openssl call stops the run (set -e does
# not reach inside a heredoc's command substitutions).
root_json=$(pemjson root.pem)
v1=$(vector "first claim" "00112233445566778899aabbccddeeff" "n_3f9a1c2b7d4e5f60a1b2c3d4e5f60718293a4b5c6d7e8f90" "local")
v2=$(vector "readmit, another nonce" "ffffffffffffffffffffffffffffffff" "n_3f9a1c2b7d4e5f60a1b2c3d4e5f60718293a4b5c6d7e8f90" "local")
v3=$(vector "an account with a slash" "0f1e2d3c4b5a69788796a5b4c3d2e1f0" "n_3f9a1c2b7d4e5f60a1b2c3d4e5f60718293a4b5c6d7e8f90" "acct/42")
not_root=$(hexof othersig.der)

cat <<JSON
{
  "comment": "Golden vectors for the claim answer proof (features/edge/claim_answer_proof.feature). Made by gen_claim_proof_vectors.sh with openssl, independently of the Go code. Shared with roger-ios: every implementation must build input_hex byte for byte from the fields, and every proof must verify under root_pem. not_root_proof_hex is a proof over the second vector's input by a key that is not the root, and must fail.",
  "domain": "rogerai-edge-claim-answer/v1",
  "input": "utf8(domain + \"\\\\n\" + nonce + \"\\\\n\" + node_id + \"\\\\n\" + account + \"\\\\n\" + lowercase hex(SHA-256(cert DER)))",
  "proof": "lowercase hex(ASN.1 DER ECDSA P-256 over SHA-256(input)), by the Edge root key",
  "root_pem": "$root_json",
  "cert_der_hex": "$cert_hex",
  "cert_sha256": "$cert_sha",
  "vectors": [
$v1,
$v2,
$v3
  ],
  "not_root_proof_hex": "$not_root"
}
JSON
