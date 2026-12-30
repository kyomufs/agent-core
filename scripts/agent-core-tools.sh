#!/usr/bin/env bash
# agent-core-tools — сводка: какие инструменты из манифеста и шаблона найдены,
# откуда они (agent/npm/uv/nix/...) и где лежат.
# Использование: agent-core-tools [--json] [--no-color]
set -Eeuo pipefail
IFS=$'\n\t'

color=auto
if [ ! -t 1 ] || [ "${NO_COLOR:-}" != "" ]; then
  color=never
fi
json_mode=false
for a in "$@"; do
  case $a in
    --no-color)
      color=never
      ;;
    --json)
      json_mode=true
      ;;
    -h | --help)
      cat <<'EOF'
использование: agent-core-tools [--no-color] [--json]

  --no-color  без ANSI-цветов
  --json      отдать сырой JSON от `agent-core tools --json`
EOF
      exit 0
      ;;
    *)
      echo "agent-core-tools: неизвестный аргумент: $a" >&2
      exit 2
      ;;
  esac
done

self_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
agent_core=${AGENT_CORE_BIN:-}
if [ -z "$agent_core" ]; then
  if [ -x "$self_dir/agent-core" ]; then
    agent_core=$self_dir/agent-core
  elif command -v agent-core >/dev/null 2>&1; then
    agent_core=$(command -v agent-core)
  else
    echo "agent-core-tools: не найден agent-core (задай AGENT_CORE_BIN)" >&2
    exit 1
  fi
fi

if [ "$json_mode" = true ]; then
  exec "$agent_core" tools --json
fi
if ! command -v jq >/dev/null 2>&1; then
  exec "$agent_core" tools
fi

if [ "$color" = always ] || { [ "$color" = auto ] && [ -t 1 ] && [ "${NO_COLOR:-}" = "" ]; }; then
  bold=$'\e[1m' reset=$'\e[0m'
else
  bold='' reset=''
fi

tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT
"$agent_core" tools --json | jq -r '
  def clean: if . == null or . == "" then "-" else tostring end;
  def mgr_label:
    if .manager == "agent" then "agent (манифест)"
    elif .manager == "npm" then "npm (манифест)"
    elif .manager == "uv" then "uv (манифест)"
    elif .manager == "link" then "link (манифест)"
    elif .manager == "nix" then "nix"
    elif .manager == "nix-system" then "nix system"
    elif .manager == "nix-profile" then "nix profile"
    elif .manager == "not-in-manifest" then "не в манифесте"
    elif .manager == "missing" then "отсутствует"
    elif .manager == "" or .manager == null then "?"
    else .manager end;
  def tag:
    if .in_manifest == false then "TEMPLATE"
    elif .exists then
      if (.manager | test("^nix")) then "NIX" else "AGENT" end
    else "MISSING" end;
  .[] | [
    (tag),
    ((.name // "") | clean),
    ((.kind // "") | clean),
    ((.provider // "") | clean),
    (mgr_label | clean),
    ((.version // "") | clean),
    ((.path // "") | clean)
  ] | @tsv
' > "$tmp"

counts=$(awk -F'\t' '
  { c[$1]++ }
  END { printf "%d\t%d\t%d\t%d", c["AGENT"]+0, c["NIX"]+0, c["TEMPLATE"]+0, c["MISSING"]+0 }
' "$tmp")
read -r n_agent n_nix n_template n_missing <<< "$counts"

printf '%s%s%s\n' "$bold" "ИНСТРУМЕНТ  ВИД  ПРОВАЙДЕР  ОТКУДА  ВЕРСИЯ  ПУТЬ" "$reset"
cut -f2- "$tmp" | if command -v column >/dev/null 2>&1; then
  column -t -s $'\t' -o '  '
else
  cat
fi

printf '\n%sитого:%s агент %d · nix %d · шаблон %d · не найдено %d\n' \
  "$bold" "$reset" "$n_agent" "$n_nix" "$n_template" "$n_missing"
if [ "$n_missing" -gt 0 ]; then
  exit 2
fi
