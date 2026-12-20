#!/bin/sh
# Create the Pass products of one app in App Store Connect and Google Play.
#   scripts/store-products.sh <slug>          print the plan (no network)
#   scripts/store-products.sh <slug> apply    create what is missing
#   scripts/store-products.sh <slug> sync     create what is missing and put the
#                                             introductory prices in both stores on
#                                             the catalog amounts
# Keys come from the Distribution checkout next to this repo (DIST_ROOT to
# override); their values are never printed.
set -eu
cd "$(dirname "$0")/.."
slug=${1:?usage: scripts/store-products.sh <slug> [apply|sync]}
mode=${2:-plan}
case $mode in plan|apply|sync) ;; *) echo "unknown mode: $mode" >&2; exit 2 ;; esac

make build >/dev/null
sync=
if [ "$mode" = sync ]; then sync=1 mode=apply; fi
if [ "$mode" = apply ]; then
  dist=${DIST_ROOT:-../Distribution}
  set -a
  . "$dist/Apple/_Keys/distctl.env"
  set +a
  export ASC_KEY_ID="$DISTCTL_ASC_KEY_ID" ASC_ISSUER_ID="$DISTCTL_ASC_ISSUER"
  export ASC_PRIVATE_KEY_PATH="${DISTCTL_ASC_KEY:-$dist/Apple/_Keys/AuthKey_$ASC_KEY_ID.p8}"
  # The only JSON in the folder, whatever its name.
  play_sa=${DISTCTL_PLAY_SA:-$(ls "$dist"/Android/_GoogleConsole/GooglePlay/*.json | head -1)}
  export GOOGLE_PLAY_SERVICE_ACCOUNT_JSON="$play_sa"
fi

# One store failing must not hide the result of the other.
status=0
echo "== App Store"
bin/passctl asc products "$mode" --app "$slug" || status=1
if [ -n "$sync" ]; then bin/passctl asc intro sync --app "$slug" || status=1; fi
echo "== Google Play"
bin/passctl play products "$mode" --app "$slug" || status=1
if [ -n "$sync" ]; then bin/passctl play intro sync --app "$slug" || status=1; fi
exit $status
