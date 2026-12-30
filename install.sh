#!/usr/bin/env bash
# install.sh — установка agent-core: бинарь в систему (prefix/bin), чистый
# конфиг в XDG config, данные/кэш/состояние в XDG data/state/cache.
# Для NixOS есть flake: nix profile install github:kyomufs/agent-core.
set -Eeuo pipefail
IFS=$'\n\t'

src=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
legacy_root=""
prefix=${PREFIX:-$HOME/.local}
config_dir=${AGENT_CONFIG:-${XDG_CONFIG_HOME:-$HOME/.config}/agent-core}
data_dir=${AGENT_DATA:-${XDG_DATA_HOME:-$HOME/.local/share}/agent-core}
state_dir=${AGENT_STATE:-${XDG_STATE_HOME:-$HOME/.local/state}/agent-core}
cache_dir=${AGENT_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/agent-core}
port=3090
host=127.0.0.1
start=true
unit=true
sync=true
binary_only=false

usage() {
  cat <<'EOF'
использование: ./install.sh [опции]

Общие (бинарь в систему, конфиг отдельно):
  --prefix DIR       куда ставить бинарь (по умолчанию ~/.local -> ~/.local/bin)
  --config DIR       каталог чистого конфига (AGENT_CONFIG, ~/.config/agent-core)
  --data DIR         каталог данных (AGENT_DATA, ~/.local/share/agent-core)
  --state DIR        каталог состояния (AGENT_STATE, ~/.local/state/agent-core)
  --cache DIR        каталог кэша (AGENT_CACHE, ~/.cache/agent-core)
  --binary-only      только собрать и положить agent-core и agent-core-tools
  --no-sync          не запускать agent-core sync
  --host ADDR        адрес dsh web (по умолчанию 127.0.0.1)
  --port N           порт dsh web (по умолчанию 3090)
  --no-start         не включать и не запускать user-юнит
  --no-unit          не ставить user-юнит (процессом владеет система)

Legacy (один каталог, как раньше):
  --root DIR         конфиг, данные и кэш в одном DIR (аналог AGENT_HOME)
EOF
}

while [ $# -gt 0 ]; do
  case $1 in
    --root)
      legacy_root=${2:?--root требует каталог}
      shift 2
      ;;
    --root=*)
      legacy_root=${1#*=}
      shift
      ;;
    --prefix)
      prefix=${2:?--prefix требует каталог}
      shift 2
      ;;
    --prefix=*)
      prefix=${1#*=}
      shift
      ;;
    --config)
      config_dir=${2:?--config требует каталог}
      shift 2
      ;;
    --data)
      data_dir=${2:?--data требует каталог}
      shift 2
      ;;
    --state)
      state_dir=${2:?--state требует каталог}
      shift 2
      ;;
    --cache)
      cache_dir=${2:?--cache требует каталог}
      shift 2
      ;;
    --port)
      port=${2:?--port требует значение}
      shift 2
      ;;
    --host)
      host=${2:?--host требует значение}
      shift 2
      ;;
    --binary-only)
      binary_only=true
      shift
      ;;
    --no-sync)
      sync=false
      shift
      ;;
    --no-start)
      start=false
      shift
      ;;
    --no-unit)
      unit=false
      shift
      ;;
    -h | --help)
      usage
      exit 0
      ;;
    *)
      echo "install: неизвестный аргумент: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

require_go() {
  command -v go >/dev/null 2>&1 || {
    echo "install: нужен Go 1.26+ — https://go.dev/dl/" >&2
    exit 1
  }
  command -v git >/dev/null 2>&1 || {
    echo "install: нужен git" >&2
    exit 1
  }
  local go_version
  go_version=$(go env GOVERSION | sed 's/^go//')
  if [ "${go_version%%.*}" -lt 1 ] || { [ "${go_version%%.*}" -eq 1 ] && [ "$(echo "$go_version" | cut -d. -f2)" -lt 26 ]; }; then
    echo "install: Go $go_version, нужен 1.26+" >&2
    exit 1
  fi
  echo "install: Go $go_version"
}

build_binary() {
  local out=$1
  mkdir -p "$(dirname -- "$out")"
  local commit date
  commit=$(git -C "$src" rev-parse --short HEAD 2>/dev/null || echo unknown)
  date=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  (
    cd "$src"
    CGO_ENABLED=0 go build -trimpath \
      -ldflags="-s -w -X main.buildCommit=$commit -X main.buildDate=$date" \
      -o "$out" ./src
  )
}

install_binary() {
  local dst=$1
  mkdir -p "$(dirname -- "$dst")"
  local tmp="$dst.new.$$"
  build_binary "$tmp"
  chmod 0755 "$tmp"
  mv -f "$tmp" "$dst"
  echo "install: бинарь $dst"
}

copy_template() {
  local rel=$1
  local dst=$config_dir/$rel
  if [ -e "$dst" ]; then
    return 0
  fi
  if [ -f "$src/examples/$rel" ]; then
    mkdir -p "$(dirname -- "$dst")"
    cp -p "$src/examples/$rel" "$dst"
    echo "install: шаблон $rel -> $dst"
  fi
}

if [ -n "$legacy_root" ]; then
  root=$legacy_root
  if [ "$root" != "$src" ] && [ ! -f "$root/manifest/tools.yaml" ]; then
    echo "install: раскладываю исходники в $root"
    mkdir -p "$root"
    tar -C "$src" \
      --exclude=.git --exclude=bin --exclude=tools --exclude=runtime \
      --exclude=state --exclude=cache --exclude=.pnpm-store --exclude=agents/dsh/home \
      --exclude=examples \
      -cf - . | tar -C "$root" -xf -
  fi
  config_dir=$root
  copy_template manifest/tools.yaml
  copy_template agents/dsh/package.json
  copy_template agents/dsh/cordis.patch.yml.tmpl
  require_go
  install_binary "$root/bin/agent-core"
  install -m 0755 "$src/scripts/agent-core-tools.sh" "$root/bin/agent-core-tools"
  export AGENT_HOME=$root
  if [ "$sync" = true ]; then
    "$root/bin/agent-core" sync
  fi
  "$root/bin/agent-core" install --host "$host" --port "$port" --start="$start" --systemd="$unit"
  if [ ! -f "$root/agents/dsh/env" ]; then
    echo "install: agents/dsh/env нет — локальная модель (llm-local) не получит ключ." >&2
  fi
  exit 0
fi

require_go
bin_dir=$prefix/bin
install_binary "$bin_dir/agent-core"
if [ -f "$src/scripts/agent-core-tools.sh" ]; then
  install -m 0755 "$src/scripts/agent-core-tools.sh" "$bin_dir/agent-core-tools"
  echo "install: обертка $bin_dir/agent-core-tools"
fi

mkdir -p "$config_dir"
copy_template manifest/tools.yaml
copy_template agents/dsh/package.json
copy_template agents/dsh/cordis.patch.yml.tmpl

if [ "$binary_only" = true ]; then
  echo "install: готово (только бинарь): $bin_dir/agent-core"
  exit 0
fi

export AGENT_CONFIG=$config_dir
export AGENT_DATA=$data_dir
export AGENT_STATE=$state_dir
export AGENT_CACHE=$cache_dir
if [ "$sync" = true ]; then
  "$bin_dir/agent-core" sync
fi
if [ "$unit" = true ] || [ "$start" = true ]; then
  AGENT_CORE_BIN="$bin_dir/agent-core" "$bin_dir/agent-core" install \
    --host "$host" --port "$port" --start="$start" --systemd="$unit"
fi

if [ ! -f "$config_dir/agents/dsh/env" ]; then
  echo "install: $config_dir/agents/dsh/env нет — локальная модель (llm-local) не получит ключ." >&2
  echo "install: положи туда строку BETELGEUSE_API_KEY=… и перезапусти сервис." >&2
fi

if [ "$start" = true ]; then
  echo "install: DSH на http://$host:$port"
  echo "install: токен входа — journalctl --user -u agent-core | grep token="
fi
