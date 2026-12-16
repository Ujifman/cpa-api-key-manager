#!/usr/bin/env bash
# Install from a directory containing install.sh and cpa-api-key-manager.so on Linux amd64 or arm64.
set -euo pipefail
umask 077

fail() { echo "Error: $*" >&2; exit 1; }
[[ $EUID == 0 ]] || fail 'Run sudo bash install.sh'
case "$(uname -sm)" in
    "Linux x86_64") arch=amd64 ;;
    "Linux aarch64"|"Linux arm64") arch=arm64 ;;
    *) fail 'Linux amd64 or arm64 is required' ;;
esac
lib=$(dirname "$(realpath "$0")")/cpa-api-key-manager.so
[[ -s $lib ]] || fail "Missing library beside the installer: cpa-api-key-manager.so"
python3 -I -c 'import yaml' 2>/dev/null || fail 'Install python3 and python3-yaml'
exec 9>/run/lock/cpa-api-key-manager.lock
flock -n 9 || fail 'Another installation is in progress'

unit=${1:-cpa.service}
[[ $unit =~ ^[a-zA-Z0-9_][a-zA-Z0-9_@.-]*\.service$ ]] || fail 'Specify a service name ending in .service'
main_pid() { systemctl show "$unit" -p MainPID --value; }
pid=$(main_pid)
[[ $pid =~ ^[1-9][0-9]*$ ]] || fail "Start this service first: $unit"
cwd=$(readlink -e "/proc/$pid/cwd")
owner=$(stat -c '%u:%g' "/proc/$pid")
drop=/etc/systemd/system/$unit.d/90-api-key-manager.conf
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT

# Keep keys and YAML content out of the console.
python3 -I - "$pid" "$cwd" "$tmp" "$lib" "$arch" <<'PY'
import os, sys
from pathlib import Path
import yaml

proc = Path('/proc') / sys.argv[1]
cwd, tmp, lib = map(Path, sys.argv[2:5])
arch = sys.argv[5]
machine = {"amd64": 62, "arm64": 183}[arch]
binary = lib.read_bytes()
if not (binary.startswith(b'\x7fELF\x02\x01') and binary[16:18] == b'\x03\x00'
        and int.from_bytes(binary[18:20], "little") == machine
        and b'CPA_API_KEY_MANAGER_DATA_DIR' in binary):
    sys.exit(f'Expected an Api Key Manager library for Linux {arch} with CPA_API_KEY_MANAGER_DATA_DIR support.')
args = (proc / 'cmdline').read_bytes().decode().split('\0')
config = 'config.yaml'
for i, arg in enumerate(args):
    flag, sep, value = arg.partition('=')
    if flag in ('-config', '--config'):
        config = value if sep else args[i+1]
config = (cwd / config).resolve(strict=True)
env = dict(s.split('=', 1) for s in (proc / 'environ').read_bytes().decode().split('\0') if '=' in s)
data = env.get('CPA_API_KEY_MANAGER_DATA_DIR') or 'plugins/data/api-key-manager'

def parse(text):
    try:
        return yaml.safe_load(text), yaml.compose(text)
    except yaml.YAMLError:
        sys.exit('Could not parse YAML. Configuration unchanged.')

# Preserve formatting when inserting missing keys or updating flags.
def enable(text, path):
    cfg, node = parse(text)
    target = cfg
    for i, name in enumerate(path):
        if not isinstance(target, dict):
            sys.exit('Expected a mapping in plugins.')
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
            sys.exit('Check duplicate keys and YAML aliases in plugins.')
        node = matches[0]
        if i == len(path)-1:
            if target[name] is True:
                return text
            if not isinstance(target[name], bool):
                sys.exit('The enabled flag must be true or false.')
            target[name] = True
            start, end, insert = node.start_mark.index, node.end_mark.index, 'true'
            break
        target = target[name]
    result = text[:start] + insert + text[end:]
    if parse(result)[0] != cfg:
        sys.exit('Unsafe YAML change. Check the configuration manually.')
    return result

source = config.read_bytes()
(tmp / 'original').write_bytes(source)
text = source.decode()
cfg, _ = parse(text)
keys = cfg.get('access', {}).get('api-keys', cfg.get('api-keys'))
if not isinstance(keys, list) or not any(isinstance(k, str) and k.strip() for k in keys):
    sys.exit('No CPA client keys found.')
text = enable(text, ['plugins', 'enabled'])
text = enable(text, ['plugins', 'configs', 'cpa-api-key-manager', 'enabled'])
plugins = cfg.get('plugins', {}).get('dir') or 'plugins'
(tmp / 'new').write_text(text)
for name, path in [('config', config), ('plugins', cwd / plugins), ('data', cwd / data)]:
    if any(ord(c) < 32 for c in str(path)):
        sys.exit('Invalid path.')
    (tmp / name).write_text(os.path.abspath(path))
PY

config=$(<"$tmp/config")
dest=$(<"$tmp/plugins")/linux/$arch/cpa-api-key-manager.so
default=$(<"$tmp/data")
echo "Service: $unit, configuration: $config"
echo "Library: $dest"
printf 'Data directory CPA_API_KEY_MANAGER_DATA_DIR [Enter — %s]: ' "$default"
read -r data
data=${data:-$default}
[[ $data == /* ]] || fail 'Enter an absolute path'
data=$(realpath -ms -- "$data")
echo "Data directory: $data"
for path in "$data" "$config"; do
    [[ $path != *[[:cntrl:]]* && $path != *'"'* && $path != *'\'* ]] || fail 'Unsupported characters in path'
done
for file in state.json keeper.json keeper-settings.json; do
    if [[ -f $default/$file && $default != "$data" && ! $default -ef $data ]]; then
        fail "Found existing data in $default: $file. Keep this path or migrate data while the service is stopped."
    fi
done
if [[ -e $data/state.json ]]; then
    python3 -I -c 'import json, sys
with open(sys.argv[1]) as f:
    sys.exit(not isinstance(json.load(f), dict))' "$data/state.json" 2>/dev/null ||
        fail "Check the contents of $data/state.json"
fi
[[ ! -L $dest && ! -L $drop ]] || fail 'Destination is a symlink'
if [[ -e $drop ]]; then
    grep -Fxq '# Managed by Api Key Manager' "$drop" || fail "Refusing to overwrite custom file $drop"
fi
cat >"$tmp/env" <<EOF
# Managed by Api Key Manager
[Service]
Environment="CPA_API_KEY_MANAGER_CONFIG=${config//%/%%}"
Environment="CPA_API_KEY_MANAGER_DATA_DIR=${data//%/%%}"
EOF

echo 'Api Key Manager will become the exclusive client authentication provider.'
printf 'Install and restart %s? [y/N] ' "$unit"
read -r answer
[[ $answer =~ ^([Yy]|[Дд]|yes|да)$ ]] || exit 0
[[ $(main_pid) == "$pid" ]] || fail 'CPA process changed. Run the installer again.'
cmp -s "$config" "$tmp/original" || fail 'Configuration changed. Run the installer again.'
mkdir -p /var/backups
backup=$(mktemp -d /var/backups/api-key-manager.XXXXXXXX)
echo "Backup: $backup"
cp -a -- "$config" "$backup/config.yaml"
[[ ! -e $dest ]] || cp -a -- "$dest" "$backup/cpa-api-key-manager.so"
[[ ! -e $drop ]] || cp -a -- "$drop" "$backup/90-api-key-manager.conf"
printf '%s\n' "$config" "$dest" "$drop" "$data" >"$backup/paths"
(umask 022; mkdir -p -- "$(dirname "$dest")" "$(dirname "$drop")")
if [[ ! -d $data ]]; then
    (umask 022; mkdir -p -- "$(dirname "$data")")
    mkdir -- "$data"
    chown "$owner" "$data"
fi
if [[ ${owner%:*} != 0 ]]; then
    runuser -u "$(id -nu "${owner%:*}")" -- test -w "$data" ||
        fail "Service cannot write to $data"
fi

rollback() {
    trap - EXIT INT TERM
    set +e
    echo "Installation interrupted. Restoring files from $backup" >&2
    systemctl stop "$unit"
    cp -a -- "$backup/config.yaml" "$config"
    for file in "$dest" "$drop"; do
        if [[ -f $backup/${file##*/} ]]; then
            cp -a -- "$backup/${file##*/}" "$file"
        else
            rm -f -- "$file"
        fi
    done
    systemctl daemon-reload && systemctl start "$unit" || echo "Check $unit manually!" >&2
    rm -rf -- "$tmp"
    exit 1
}
trap 'exit 1' INT TERM
trap 'systemctl start "$unit"; rm -rf -- "$tmp"' EXIT
systemctl stop "$unit"
if ! cmp -s "$config" "$tmp/original"; then
    fail 'CPA changed its configuration during shutdown. Run the installer again.'
fi
trap rollback EXIT
cmp -s "$tmp/new" "$config" || cat "$tmp/new" >"$config"
[[ $lib -ef $dest ]] || install -m 0644 "$lib" "$dest"
install -m 0644 "$tmp/env" "$drop"
systemctl daemon-reload
systemctl start "$unit"
hash=$(sha256sum <"$lib")
for i in {1..30}; do
    pid=$(main_pid)
    if [[ $pid != 0 ]] && grep -Fq "cliproxy-plugin-cpa-api-key-manager-${hash:0:32}.so" "/proc/$pid/maps" 2>/dev/null &&
        grep -Fzxq "CPA_API_KEY_MANAGER_DATA_DIR=$data" "/proc/$pid/environ" &&
        grep -Fzxq "CPA_API_KEY_MANAGER_CONFIG=$config" "/proc/$pid/environ"; then
        trap 'rm -rf -- "$tmp"' EXIT
        echo "Api Key Manager loaded. State: $data/state.json"
        echo 'Open Api Key Manager and check access with a test key.'
        exit 0
    fi
    sleep 1
done
fail 'CPA did not load the expected library or environment variables'
