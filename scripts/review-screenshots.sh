#!/bin/sh
# Upload store/review/<slug>.png as the review screenshot of each app's Pass
# product in App Store Connect.
#   scripts/review-screenshots.sh <slug>...
# Keys come from the Distribution checkout next to this repo (DIST_ROOT to
# override); their values are never printed.
set -eu
cd "$(dirname "$0")/.."
[ $# -gt 0 ] || { echo "usage: scripts/review-screenshots.sh <slug>..." >&2; exit 2; }

make build >/dev/null
dist=${DIST_ROOT:-../Distribution}
set -a
. "$dist/Apple/_Keys/distctl.env"
set +a
export ASC_KEY_ID="$DISTCTL_ASC_KEY_ID" ASC_ISSUER_ID="$DISTCTL_ASC_ISSUER"
export ASC_PRIVATE_KEY_PATH="${DISTCTL_ASC_KEY:-$dist/Apple/_Keys/AuthKey_$ASC_KEY_ID.p8}"

# One app failing must not hide the others.
status=0
for slug in "$@"; do
  bin/passctl asc review-screenshot --app "$slug" || status=1
done
exit $status
