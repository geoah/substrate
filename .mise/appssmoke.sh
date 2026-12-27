#!/usr/bin/env bash
# Boot the standalone web app without a database, credentials or a writable
# filesystem. The public OAuth address must survive a proxy rewriting Host.
set -euo pipefail

image="${1:?usage: appssmoke.sh IMAGE}"
site=https://apps.example.com/
id="$(docker run --rm -d --read-only --cap-drop=ALL -p 127.0.0.1::8080 \
  -e "SUBSTRATE_WEB_URL=$site" "$image")"
trap 'docker rm -f "$id" >/dev/null' EXIT
base="http://$(docker port "$id" 8080/tcp)"
html="$(curl -fsS --retry 5 --retry-connrefused "$base/")"
grep -q '<title>Substrate Apps</title>' <<<"$html"
script="$(sed -n 's/.*src="\(\/assets\/[^"]*\.js\)".*/\1/p' <<<"$html")"
test -n "$script"
curl -fsS -o /dev/null -D - "$base$script" | grep -i 'content-type: .*javascript'
curl -fsS "$base/client.json" | jq -e --arg site "$site" '
  .client_id == ($site + "client.json") and .redirect_uris == [$site] and
  .client_uri == $site and .logo_uri == ($site + "icon-512.png") and
  .token_endpoint_auth_method == "none"'
curl -fsS -o /dev/null "$base/icon-512.png"
curl -fsS -o /dev/null -D - "$base/icons/book-open.png" | grep -i 'content-type: image/png'
curl -fsS -o /dev/null -D - "$base/manifest.webmanifest" | grep -i 'content-type: application/manifest+json'
curl -fsS -o /dev/null -D - "$base/apps-worker.js" | grep -i 'content-type: .*javascript'
test "$(curl -sS -o /dev/null -w '%{http_code}' "$base$script.map")" = 404
echo 'apps:smoke: ok'
