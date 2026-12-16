#!/bin/bash
set -euo pipefail
unset CPA_KEY_GUARD_KEEPER_URL
lib=$(realpath dist/cpa-api-key-manager.so)
export KEY_GUARD_CONFIG=config.yaml CPA_KEY_GUARD_DATA="custom data"
dir=$(mktemp -d)
cd "$dir"
mkdir -p plugins/linux/amd64
cp "$lib" plugins/linux/amd64/cpa-api-key-manager.so
cat >config.yaml <<'EOF'
config-version: 8
server:
  port: 8317
management:
  secret-key: test-management
  disable-control-panel: true
access:
  api-keys: [test-client-one, test-client-two]
plugins:
  enabled: true
  dir: plugins
  configs:
    cpa-api-key-manager:
      enabled: true
EOF
base=http://127.0.0.1:8317
url=$base/v0/management/plugins/cpa-api-key-manager/keys
api(){ curl -fsS -H 'Authorization: Bearer test-management' "$@" "$url"; }
start(){
 "${CPA_BIN:-/go/cpa}" -config config.yaml -local-model >log 2>&1 &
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
grep -q '<h2>Подключение к CPA</h2>' ui.html
grep -q '<h1>Клиентские ключи</h1>' ui.html
grep -q 'Создать ключ' ui.html
management(){ curl -fsS -H 'Authorization: Bearer test-management' -H 'Content-Type: application/json' "$@"; }
management "$base/v0/management/plugins" -o plugins.json
if grep -q '<html lang="ru" data-keeper' ui.html; then exit 1; fi
management "${url%/keys}/keeper" | grep -q '"enabled":false'
grep -q 'data:image/svg+xml;base64,' plugins.json
check 401 'X-Api-Key: test-client-one' /v0/management/plugins/cpa-api-key-manager/keys
check 200 'Authorization: Bearer test-client-one' /v1/models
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
id=$(printf test-client-one | sha256sum | cut -d' ' -f1)
api | grep -q "$id"
update(){ api -X PUT -H 'Content-Type: application/json' --data "{\"id\":\"$id\",$1}"; }
update '"disabled":true'
update '"label":"Команда"'
test -s "$CPA_KEY_GUARD_DATA/state.json"
test ! -e plugins/data/key-guard/state.json
check 403 'Authorization: Bearer test-client-one' /v1/models
check 403 'X-Goog-Api-Key: test-client-one' /v1beta/models
check 403 'X-Api-Key: test-client-one' /v1/models
check 403 '' '/v1/models?key=test-client-one'
check 403 '' '/v1/models?auth_token=test-client-one'
check 200 'X-Api-Key: test-client-two' /v1/models
kill "$pid";wait "$pid" || true
start
api | grep -q 'Команда'
check 403 'Authorization: Bearer test-client-one' /v1/models
update '"disabled":false'
check 200 'Authorization: Bearer test-client-one' /v1/models
code=$(curl -s -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: application/json' -H 'Authorization: Bearer test-client-one' -d '{}' "$base/v1/chat/completions")
test "$code" != 403
update '"disabled":true'
code=$(curl -s -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: application/json' -H 'Authorization: Bearer test-client-one' -d '{}' "$base/v1/chat/completions")
test "$code" = 403
echo PASS
