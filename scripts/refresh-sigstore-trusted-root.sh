#!/usr/bin/env bash
# Refresh the embedded Sigstore trusted-root snapshot used by the keyless
# update-manifest verifier (engine/pkg/updater/trusted_root.json).
#
# Run this before every release build so the shipped client trusts the
# current Fulcio/Rekor/CT/TSA material. It needs no secret and no owner
# key: the snapshot is fetched and verified through Sigstore's TUF
# repository by sigstore-go itself. Review the resulting git diff like any
# other trust-anchor change before committing.
set -euo pipefail

cd "$(dirname "$0")/../engine"
go run ./cmd/refresh-trusted-root pkg/updater/trusted_root.json
echo "Review the diff, then run: (cd engine && go test ./pkg/updater/)"
