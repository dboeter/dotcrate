#!/usr/bin/env bash
# Builds the frontend and fails when the committed internal/ui/dist is not
# what the source builds: a changed, missing or new file fails (ADR 0013).
set -euo pipefail
cd "$(dirname "$0")"
npm run build
status=$(git status --porcelain ../internal/ui/dist)
if [ -n "$status" ]; then
  echo "internal/ui/dist differs from what npm run build writes; run it and commit:"
  echo "$status"
  exit 1
fi
