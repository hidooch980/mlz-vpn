#!/usr/bin/env bash
# Feed signing-key rotation helper (wave 1.1.0). Full procedure and safety
# rules: docs/FEED-KEY-ROTATION-FA.md. This script never writes a private
# key to disk or into the repo.
#
#   scripts/feed-key-rotation.sh status          # show current/next slots
#   scripts/feed-key-rotation.sh verify <pubkey> # validate a public key
#   scripts/feed-key-rotation.sh new-key         # OWNER ONLY: generate the
#                                                # next pair (prints the
#                                                # private half once; put it
#                                                # straight into the secret
#                                                # store, never commit it)
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
MAIN_GO="$REPO_ROOT/engine/cmd/mlz-engine/main.go"
MOBILE_GO="$REPO_ROOT/engine/mobile/api.go"

slot() { # file, var name
  grep -E "^\s*$2\s*=" "$1" | head -n1 | sed -E 's/.*"([^"]*)".*/\1/'
}

case "${1:-status}" in
  status)
    for f in "$MAIN_GO" "$MOBILE_GO"; do
      cur="$(slot "$f" feedPublicKey)"
      nxt="$(slot "$f" feedPublicKeyNext)"
      echo "$f"
      echo "  current feed key: ${cur:-(empty)}"
      echo "  next feed key:    ${nxt:-(empty — rotation not started)}"
    done
    ;;
  verify)
    pub="${2:?usage: feed-key-rotation.sh verify <base64-public-key>}"
    len="$(printf %s "$pub" | base64 -d 2>/dev/null | wc -c || true)"
    if [ "$len" != "32" ]; then
      echo "invalid: not a base64 Ed25519 public key (decoded ${len:-0} bytes, want 32)" >&2
      exit 1
    fi
    if [ "$pub" = "$(slot "$MAIN_GO" feedPublicKey)" ]; then
      echo "invalid: identical to the current feed key" >&2; exit 1
    fi
    echo "ok: valid Ed25519 public key, distinct from the current feed key"
    ;;
  new-key)
    echo "Generating the NEXT feed key pair. Store the private half ONLY in" >&2
    echo "the CI secret store (as the pending MLZ_FEED_PRIVKEY_NEXT), put the" >&2
    echo "public half in feedPublicKeyNext (both files), ship that release," >&2
    echo "wait for adoption, then swap the signer. See the rotation doc." >&2
    (cd "$REPO_ROOT/feeds" && go run ./cmd/keygen -purpose feed)
    ;;
  *)
    echo "usage: $0 [status|verify <pubkey>|new-key]" >&2; exit 2
    ;;
esac
