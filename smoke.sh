#!/bin/bash
set -euo pipefail
unset CPA_API_KEY_MANAGER_KEEPER_URL
lib=$(realpath "${PLUGIN_LIB:-dist/cpa-api-key-manager.so}")
arch=$(go env GOARCH)
unset CPA_API_KEY_MANAGER_CONFIG CPA_API_KEY_MANAGER_DATA_DIR
dir=$(mktemp -d)
cd "$dir"
mkdir -p "installed plugins/linux/$arch"
cp "$lib" "installed plugins/linux/$arch"/cpa-api-key-manager.so
management_key=$(cat /proc/sys/kernel/random/uuid)
client_key=$(cat /proc/sys/kernel/random/uuid)
cat >service.yaml <<EOF
config-version: 8
server:
  host: "127.0.0.1"
  port: 8317
management:
  secret-key: $management_key
  disable-control-panel: true
access:
  api-keys: [$client_key, test-client-two]
plugins:
  enabled: true
  dir: "$dir/installed plugins"
  configs:
    cpa-api-key-manager:
      enabled: true
EOF
base=http://127.0.0.1:8317
url=$base/v0/management/plugins/cpa-api-key-manager/keys
api(){ curl -fsS -H "Authorization: Bearer $management_key" "$@" "$url"; }
start(){
 "${CPA_BIN:-/go/cpa}" -config="$dir/service.yaml" -local-model >log 2>&1 &
 pid=$!
 for i in {1..50};do if curl -s "$base/" >/dev/null;then break;fi;sleep .2;done
}
trap 'tail -20 log; kill "$pid" 2>/dev/null || true' EXIT
check(){
 local code
 code=$(curl -s -o /dev/null -w '%{http_code}' -H "$2" "$base$3")
 echo "$3 $code expected $1"
 test "$code" = "$1"
}
start
curl -fsS "$base/v0/resource/plugins/cpa-api-key-manager/ui" -o ui.html
grep -q '<h2 data-i18n="connect">' ui.html
grep -q '<h1 data-i18n="keys">' ui.html
grep -q 'data-i18n="create"' ui.html
management(){ curl -fsS -H "Authorization: Bearer $management_key" -H 'Content-Type: application/json' "$@"; }
management "$base/v0/management/plugins" -o plugins.json
if grep -q '<html lang="en" data-keeper' ui.html; then exit 1; fi
management "${url%/keys}/keeper" | grep -q '"enabled":false'
if [[ -n "${RELEASE_VERSION:-}" ]]; then
 python3 -c 'import json, sys
plugins = json.load(open("plugins.json"))
assert any(p["id"] == "cpa-api-key-manager" and p["metadata"]["version"] == sys.argv[1] for p in plugins["plugins"]), plugins.keys()' "$RELEASE_VERSION"
fi
grep -q 'data:image/svg+xml;base64,' plugins.json
check 401 "X-Api-Key: $client_key" /v0/management/plugins/cpa-api-key-manager/keys
check 200 "Authorization: Bearer $client_key" /v1/models
keys=$base/v0/management/api-keys
added=$(printf test-client-three | sha256sum | cut -d' ' -f1)
for i in 1 2; do
 management -X PATCH -d '{"old":"test-client-three","new":"test-client-three"}' "$keys"
done
check 200 'Authorization: Bearer test-client-three' /v1/models
management "$keys" | grep -q 'test-client-three'
api >masked.json
grep -q "$added" masked.json
if grep -q 'test-client-three' masked.json; then exit 1; fi
management -X DELETE "$keys?index=2"
check 401 'Authorization: Bearer test-client-three' /v1/models
check 200 'Authorization: Bearer test-client-two' /v1/models
id=$(printf '%s' "$client_key" | sha256sum | cut -d' ' -f1)
api | grep -q "$id"
update(){ api -X PUT -H 'Content-Type: application/json' --data "{\"id\":\"$id\",$1}"; }
update '"disabled":true'
update '"label":"Команда"'
test -s "installed plugins/data/api-key-manager/state.json"
test ! -e plugins/data/api-key-manager/state.json
check 403 "Authorization: Bearer $client_key" /v1/models
check 403 "X-Goog-Api-Key: $client_key" /v1beta/models
check 403 "X-Api-Key: $client_key" /v1/models
check 403 '' "/v1/models?key=$client_key"
check 403 '' "/v1/models?auth_token=$client_key"
check 200 'X-Api-Key: test-client-two' /v1/models
kill "$pid";wait "$pid" || true
export CPA_API_KEY_MANAGER_CONFIG="$dir/service.yaml" CPA_API_KEY_MANAGER_DATA_DIR="$dir/custom data"
mv "installed plugins/data/api-key-manager" "$CPA_API_KEY_MANAGER_DATA_DIR"
start
api | grep -q 'Команда'
check 403 "Authorization: Bearer $client_key" /v1/models
update '"disabled":false'
test -s "$CPA_API_KEY_MANAGER_DATA_DIR/state.json"
test ! -e "installed plugins/data/api-key-manager/state.json"
check 200 "Authorization: Bearer $client_key" /v1/models
code=$(curl -s -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: application/json' -H "Authorization: Bearer $client_key" -d '{}' "$base/v1/chat/completions")
test "$code" != 403
update '"disabled":true'
code=$(curl -s -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: application/json' -H "Authorization: Bearer $client_key" -d '{}' "$base/v1/chat/completions")
test "$code" = 403
echo PASS
