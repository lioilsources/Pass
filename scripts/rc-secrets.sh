#!/bin/sh
# Put the RevenueCat public SDK keys of the Pass apps into their repos' GitHub
# secrets, so release builds carry Ol1n Pass. Reads RC_SECRET_API_KEY and
# RC_PROJECT_ID from .env; the keys go straight from RevenueCat to
# `gh secret set` and are never printed.
#   scripts/rc-secrets.sh          every row below
#   scripts/rc-secrets.sh <slug>   only that app
set -eu
cd "$(dirname "$0")/.."
only=${1:-}

make build >/dev/null
set -a
. ./.env
set +a

# slug  repo  store  secret
# iOS only where the app is on the App Store with its Pass product.
rows='
orbitrontactics     OrbitronTactics      ios     REVENUECAT_APPLE_KEY
orbitrontactics     OrbitronTactics      android REVENUECAT_GOOGLE_KEY
lexify              DuolingoCards        ios     RC_IOS_KEY
lexify              DuolingoCards        android RC_ANDROID_KEY
kaceny              Kaceny               ios     RC_IOS_KEY
kaceny              Kaceny               android RC_ANDROID_KEY
handwrittenstickers HandWrittenStickers  ios     RC_IOS_KEY
handwrittenstickers HandWrittenStickers  android RC_ANDROID_KEY
webtoon             Webtoon              ios     RC_IOS_KEY
webtoon             Webtoon              android RC_ANDROID_KEY
storyteller         storyteller          ios     RC_IOS_KEY
storyteller         storyteller          android RC_ANDROID_KEY
papanek             Papanek              ios     RC_IOS_KEY
papanek             Papanek              android RC_ANDROID_KEY
behanek             behanek              ios     RC_IOS_KEY
behanek             behanek              android RC_ANDROID_KEY
naproti             Naproti              ios     RC_IOS_KEY
rymomat             RymoMat              ios     RC_IOS_KEY
rymomat             RymoMat              android RC_ANDROID_KEY
'

status=0
while read -r slug repo store secret; do
  [ -n "$slug" ] || continue
  [ -z "$only" ] || [ "$only" = "$slug" ] || continue
  # Into a variable first: a failed lookup must never set an empty secret.
  if key=$(bin/passctl rc key --app "$slug" --store "$store") && [ -n "$key" ]; then
    if printf %s "$key" | gh secret set "$secret" -R "lioilsources/$repo"; then
      echo "ok    $repo $secret"
    else
      echo "FAIL  $repo $secret (gh secret set)"; status=1
    fi
  else
    echo "FAIL  $repo $secret (no key in RevenueCat)"; status=1
  fi
done <<ROWS
$rows
ROWS
exit $status
