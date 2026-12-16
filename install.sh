#!/usr/bin/env bash
# Установка из каталога с install.sh и cpa-api-key-manager.so на Linux amd64.
set -euo pipefail
umask 077

fail() { echo "Ошибка: $*" >&2; exit 1; }
[[ $EUID == 0 ]] || fail 'Запустите sudo bash install.sh'
[[ $(uname -sm) == 'Linux x86_64' ]] || fail 'Нужен Linux amd64'
lib=$(dirname "$(realpath "$0")")/cpa-api-key-manager.so
[[ -s $lib ]] || fail "Рядом со скриптом нужен cpa-api-key-manager.so"
python3 -I -c 'import yaml' 2>/dev/null || fail 'Нужны python3 и python3-yaml'
exec 9>/run/lock/cpa-key-guard.lock
flock -n 9 || fail 'Установка уже выполняется'

unit=${1:-cpa.service}
[[ $unit =~ ^[a-zA-Z0-9_][a-zA-Z0-9_@.-]*\.service$ ]] || fail 'Укажите имя службы с .service'
main_pid() { systemctl show "$unit" -p MainPID --value; }
pid=$(main_pid)
[[ $pid =~ ^[1-9][0-9]*$ ]] || fail "Сначала запустите $unit"
cwd=$(readlink -e "/proc/$pid/cwd")
owner=$(stat -c '%u:%g' "/proc/$pid")
drop=/etc/systemd/system/$unit.d/90-key-guard.conf
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT

# Не выводим ключи и содержимое YAML.
python3 -I - "$pid" "$cwd" "$tmp" "$lib" <<'PY'
import os, sys
from pathlib import Path
import yaml

proc = Path('/proc') / sys.argv[1]
cwd, tmp, lib = map(Path, sys.argv[2:])
binary = lib.read_bytes()
if not (binary.startswith(b'\x7fELF\x02\x01') and binary[16:20] == b'\x03\x00\x3e\x00'
        and b'CPA_KEY_GUARD_DATA' in binary):
    sys.exit('Нужна библиотека Api Key Manager для Linux amd64 с поддержкой CPA_KEY_GUARD_DATA.')
args = (proc / 'cmdline').read_bytes().decode().split('\0')
config = 'config.yaml'
for i, arg in enumerate(args):
    flag, sep, value = arg.partition('=')
    if flag in ('-config', '--config'):
        config = value if sep else args[i+1]
config = (cwd / config).resolve(strict=True)
env = dict(s.split('=', 1) for s in (proc / 'environ').read_bytes().decode().split('\0') if '=' in s)
data = env.get('CPA_KEY_GUARD_DATA') or env.get('KEY_GUARD_DATA_DIR')
if not data:
    # При ручной установке плагин мог уже записать данные без переменных окружения.
    legacy = cwd / 'plugins/data/key-guard'
    files = ('state.json', 'keeper-settings.json', 'keeper.json')
    data = legacy if any((legacy / name).exists() for name in files) else '/opt/cpa/plugins/data/key-guard'

def parse(text):
    try:
        return yaml.safe_load(text), yaml.compose(text)
    except yaml.YAMLError:
        sys.exit('Не удалось разобрать YAML. Конфигурация не изменена.')

# Для обычных секций меняем только флаги и добавляем недостающие строки.
def enable(text, path, enabled=True):
    cfg, node = parse(text)
    target = cfg
    for i, name in enumerate(path):
        if not isinstance(target, dict):
            sys.exit('Ожидался словарь в секции plugins.')
        if name not in target:
            new = True
            for key in reversed(path[i+1:]):
                new = {key: new}
            target[name] = new
            if node.flow_style:
                start, end = node.start_mark.index, node.end_mark.index
                insert = yaml.safe_dump(target, default_flow_style=True, width=10**6).strip()
            else:
                col = node.start_mark.column
                start = end = node.start_mark.index - col
                insert = ''.join(' '*col + line for line in yaml.safe_dump({name: new}).splitlines(True))
            break
        matches = [v for k, v in node.value if k.value == name]
        if len(matches) != 1:
            sys.exit('Проверьте дубликаты и YAML-ссылки в секции plugins.')
        node = matches[0]
        if i == len(path)-1:
            if target[name] is enabled:
                return text
            if not isinstance(target[name], bool):
                sys.exit('Флаг enabled должен иметь значение true или false.')
            target[name] = enabled
            start, end, insert = node.start_mark.index, node.end_mark.index, str(enabled).lower()
            break
        target = target[name]
    result = text[:start] + insert + text[end:]
    if parse(result)[0] != cfg:
        sys.exit('Небезопасное изменение YAML. Проверьте конфигурацию вручную.')
    return result

source = config.read_bytes()
(tmp / 'original').write_bytes(source)
text = source.decode()
cfg, _ = parse(text)
keys = cfg.get('access', {}).get('api-keys', cfg.get('api-keys'))
if not isinstance(keys, list) or not any(isinstance(k, str) and k.strip() for k in keys):
    sys.exit('Не найден список клиентских ключей CPA.')
text = enable(text, ['plugins', 'enabled'])
old = cfg.get('plugins', {}).get('configs', {}).get('key-guard')
if isinstance(old, dict) and old.get('enabled') is True:
    text = enable(text, ['plugins', 'configs', 'key-guard', 'enabled'], False)
text = enable(text, ['plugins', 'configs', 'cpa-api-key-manager', 'enabled'])
plugins = cfg.get('plugins', {}).get('dir') or 'plugins'
(tmp / 'new').write_text(text)
for name, path in [('config', config), ('plugins', cwd / plugins), ('data', cwd / data)]:
    if any(ord(c) < 32 for c in str(path)):
        sys.exit('Недопустимый путь.')
    (tmp / name).write_text(os.path.abspath(path))
PY

config=$(<"$tmp/config")
dest=$(<"$tmp/plugins")/linux/amd64/cpa-api-key-manager.so
previous=${dest%/*}/key-guard.so
[[ ! -L $previous ]] || fail 'Старая библиотека является символической ссылкой'
if [[ -f $previous ]]; then
    echo "При обновлении $previous будет перенесён в резервную копию. Новые запросы попадут в отдельную группу Keeper."
fi
default=$(<"$tmp/data")
echo "Служба: $unit, конфигурация: $config"
echo "Библиотека: $dest"
printf 'Каталог данных CPA_KEY_GUARD_DATA [Enter — %s]: ' "$default"
read -r data
data=${data:-$default}
[[ $data == /* ]] || fail 'Введите абсолютный путь'
data=$(realpath -ms -- "$data")
echo "Каталог данных: $data"
for path in "$data" "$config"; do
    [[ $path != *[[:cntrl:]]* && $path != *'"'* && $path != *'\'* ]] || fail 'Недопустимые символы пути'
done
if [[ -f $default/state.json && $default != "$data" && ! $default -ef $data ]]; then
    fail "В $default уже есть state.json. Сохраните прежний путь или перенесите состояние при остановленной службе."
fi
if [[ -e $data/state.json ]]; then
    python3 -I -c 'import json, sys
with open(sys.argv[1]) as f:
    sys.exit(not isinstance(json.load(f), dict))' "$data/state.json" 2>/dev/null ||
        fail "Проверьте содержимое $data/state.json"
fi
[[ ! -L $dest && ! -L $drop ]] || fail 'Целевой файл является символической ссылкой'
if [[ -e $drop ]]; then
    grep -Fxq -e '# Managed by Key Guard' -e '# Managed by Api Key Manager' "$drop" || fail "Файл $drop создан вручную"
fi
cat >"$tmp/env" <<EOF
# Managed by Api Key Manager
[Service]
Environment="KEY_GUARD_CONFIG=${config//%/%%}"
Environment="CPA_KEY_GUARD_DATA=${data//%/%%}"
EOF

echo 'Api Key Manager станет единственным провайдером клиентской авторизации.'
printf 'Установить и перезапустить %s? [y/N] ' "$unit"
read -r answer
[[ $answer =~ ^([Yy]|[Дд]|yes|да)$ ]] || exit 0
[[ $(main_pid) == "$pid" ]] || fail 'Процесс CPA сменился. Запустите установку заново.'
cmp -s "$config" "$tmp/original" || fail 'Конфигурация изменилась. Повторите установку.'
mkdir -p /var/backups
backup=$(mktemp -d /var/backups/key-guard.XXXXXXXX)
echo "Резервная копия: $backup"
cp -a -- "$config" "$backup/config.yaml"
[[ ! -e $dest ]] || cp -a -- "$dest" "$backup/cpa-api-key-manager.so"
[[ ! -f $previous ]] || cp -a -- "$previous" "$backup/key-guard.so"
[[ ! -e $drop ]] || cp -a -- "$drop" "$backup/90-key-guard.conf"
printf '%s\n' "$config" "$dest" "$drop" "$data" >"$backup/paths"
(umask 022; mkdir -p -- "$(dirname "$dest")" "$(dirname "$drop")")
if [[ ! -d $data ]]; then
    (umask 022; mkdir -p -- "$(dirname "$data")")
    mkdir -- "$data"
    chown "$owner" "$data"
fi
if [[ ${owner%:*} != 0 ]]; then
    runuser -u "$(id -nu "${owner%:*}")" -- test -w "$data" ||
        fail "У службы нет доступа на запись в $data"
fi

rollback() {
    trap - EXIT INT TERM
    set +e
    echo "Установка прервана, восстанавливаю файлы из $backup" >&2
    systemctl stop "$unit"
    cp -a -- "$backup/config.yaml" "$config"
    if [[ -f $backup/key-guard.so ]]; then cp -a -- "$backup/key-guard.so" "$previous"; fi
    for file in "$dest" "$drop"; do
        if [[ -f $backup/${file##*/} ]]; then
            cp -a -- "$backup/${file##*/}" "$file"
        else
            rm -f -- "$file"
        fi
    done
    systemctl daemon-reload && systemctl start "$unit" || echo "Проверьте $unit вручную!" >&2
    rm -rf -- "$tmp"
    exit 1
}
trap 'exit 1' INT TERM
trap 'systemctl start "$unit"; rm -rf -- "$tmp"' EXIT
systemctl stop "$unit"
if ! cmp -s "$config" "$tmp/original"; then
    fail 'CPA изменил конфигурацию при остановке. Повторите установку.'
fi
trap rollback EXIT
if [[ -f $backup/key-guard.so ]]; then
    cmp -s "$previous" "$backup/key-guard.so" || fail 'Старая библиотека изменилась'
    rm -- "$previous"
fi
cmp -s "$tmp/new" "$config" || cat "$tmp/new" >"$config"
[[ $lib -ef $dest ]] || install -m 0644 "$lib" "$dest"
install -m 0644 "$tmp/env" "$drop"
systemctl daemon-reload
systemctl start "$unit"
hash=$(sha256sum <"$lib")
for i in {1..30}; do
    pid=$(main_pid)
    if [[ $pid != 0 ]] && grep -Fq "cliproxy-plugin-cpa-api-key-manager-${hash:0:32}.so" "/proc/$pid/maps" 2>/dev/null &&
        grep -Fzxq "CPA_KEY_GUARD_DATA=$data" "/proc/$pid/environ" &&
        grep -Fzxq "KEY_GUARD_CONFIG=$config" "/proc/$pid/environ"; then
        trap 'rm -rf -- "$tmp"' EXIT
        echo "Api Key Manager загружен. Состояние: $data/state.json"
        echo 'Откройте вкладку Api Key Manager и проверьте доступ тестовым ключом.'
        exit 0
    fi
    sleep 1
done
fail 'CPA не загрузил ожидаемую библиотеку или переменные окружения'
