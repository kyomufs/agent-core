# agent-core

Управление инструментами агента (MCP/LSP/CLI), профилем DeepSeek Harness (DSH)
и чистым конфигом. Программа-бинарь отделена от конфига: конфиг можно унести на
другую машину без пакетов, рантаймов и кэша.

## Что где лежит

|Что|Где по умолчанию|Переменная|
| --- | --- | --- |
|бинарь и обёртка|`~/.local/bin/agent-core`, `agent-core-tools`|`PREFIX` при установке|
|конфиг (переносится)|`~/.config/agent-core/`|`AGENT_CONFIG`|
|личный конфиг DSH: `skills/`, `AGENTS.md`|`~/.config/agent-core/`|`AGENT_CONFIG`|
|данные: `tools/`, `runtime/`, `bin/`|`~/.local/share/agent-core/`|`AGENT_DATA`|
|состояние: поколения, lock истории|`~/.local/state/agent-core/`|`AGENT_STATE`|
|кэш загрузок|`~/.cache/agent-core/`|`AGENT_CACHE`|
|DSH_HOME|`$AGENT_DATA/dsh-home`|`DSH_HOME`|

В конфиге только то, что переносится: `manifest/tools.yaml`,
`agents/dsh/package.json`, `agents/dsh/cordis.patch.yml.tmpl`, `README.md`,
`.gitignore`, а также личные `skills/` и `AGENTS.md` DSH. В `$DSH_HOME`
вместо них лежат симлинки на конфиг; старую раскладку переносит
`agent-core render`/`sync`/`doctor --fix`. Секреты (`agents/dsh/env`), сессии,
`node_modules/`, `tools/`, `runtime/` в конфиг не входят.

Обезличенные стартовые шаблоны лежат в `examples/`. `install.sh` копирует их
в конфиг только при первом запуске и не перезаписывает существующие файлы.
Дальше конфиг полностью ваш: правьте его под свои инструменты и MCP.

Старый единый корень остался для совместимости: `--root DIR` или `AGENT_HOME`
кладут всё в один каталог.

## Установка

### Императивно (Arch, NixOS, обычный Linux)

Нужны Go 1.26+, git и сеть.

```sh
git clone https://github.com/kyomufs/agent-core.git
cd agent-core
./install.sh                 # бинарь в ~/.local/bin, конфиг в ~/.config/agent-core
./install.sh --prefix /usr/local --binary-only   # только бинарь в систему
```

`install.sh` соберёт `agent-core` и `agent-core-tools`, положит шаблоны конфига
из `examples/` (не перезаписывая существующие), выполнит `sync` и поставит
user-юнит, если не задан `--no-unit`/`--no-start`. Полезные флаги: `--config`,
`--data`, `--state`, `--cache`, `--port`, `--host`, `--no-sync`, `--binary-only`.

Бинарь можно собрать вручную:

```sh
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o agent-core ./src
```

### NixOS / Nix (flake)

```sh
nix run github:kyomufs/agent-core -- --help
nix profile install github:kyomufs/agent-core
# или в своей конфигурации:
# environment.systemPackages = [ inputs.agent-core.packages.${pkgs.system}.default ];
```

Flake даёт пакет `agent-core` и обёртку `agent-core-tools`; пользовательский
конфиг и systemd-интеграция остаются на стороне вашей NixOS-конфигурации.

## Быстрый старт

```sh
agent-core where          # какие каталоги используются
agent-core info           # раскладка и режим (XDG/legacy)
agent-core tools          # что найдено, откуда и где (--json)
agent-core-tools          # красивая таблица (нужны jq и column; --no-color, --json)
agent-core sync           # скачать рантаймы, пакеты и зависимости профиля
agent-core render         # шаблон -> живой cordis.patch.yml (с бэкапом)
agent-core lock           # зафиксировать версии и sha256
agent-core audit          # сверить lock с диском
agent-core plan           # что изменит sync (exit 2 — есть расхождения)
agent-core status         # сверка манифеста с диском
agent-core profile status # состав плагинов DSH
agent-core doctor         # живой прогон MCP/LSP
agent-core web            # локальная веб-панель состояния (loopback, порт 8090)
```

Поле `extra` у инструмента `kind: uv` или `npm` задаёт дополнительные пакеты,
которые ставятся в тот же venv/каталог и входят в маркер установки, `status`,
`plan` и `lock` (например, `extra: ["scipy==1.18.1"]` для graphify).

Все команды понимают глобальные `--root DIR`, `--dry-run`, `--json`, `--yes`.
Коды: `0` — сходится, `1` — ошибка, `2` — расхождение.

### `agent-core-tools`

Показывает каждый инструмент из манифеста и шаблона: вид, провайдер, источник
(`agent (манифест)`, `npm (манифест)`, `uv (манифест)`, `nix`, `nix profile`,
`nix system`, `не в манифесте`), версию и путь. Если инструмент не найден —
помечает его и возвращает `2`. Без `jq`/`column` откатывается на таблицу
`agent-core tools`.

### `agent-core web`

Локальная read-only панель состояния из четырёх разделов:

- «Обзор» — что где лежит и что требует внимания;
- «Общее» — то, что не зависит от DSH: инструменты из манифеста (включая
  MCP-бинарники) с источником и путём, общие HTTP-сервисы (SearXNG, Crawl4AI),
  LSP-серверы, форматтеры, скиллы и `AGENTS.md`. У каждого инструмента
  написано, установлен ли он через agent-core или системой, и где он лежит.
  Список LSP берётся из шаблона DSH, но сами серверы общие и в DSH не
  дублируются;
- «DSH» — только DeepSeek Harness: живой профиль и его шаблон, пакеты,
  бандлы, MCP-подключения, проверки инструментов и дом DSH. Здесь нет общих
  инструментов, сервисов, LSP, форматтеров, скиллов и `AGENTS.md`;
- «Система» — сам agent-core, компоненты, lock и пути XDG.

По умолчанию панель слушает только `127.0.0.1:8090` (`--host` — только
loopback, `--port`, `--check-timeout`). Живые проверки MCP, LSP и инструментов
запускаются только по кнопке; содержимое сессий, токены и ключи не читаются.
Есть поиск и фильтр инструментов, фильтры LSP/форматтеров/скиллов, светлая и
тёмная темы. Страница использует встроенные ассеты и не требует сети.

## Перенос конфига на другую машину

```sh
# на старой машине: только чистый конфиг (включая AGENTS.md и skills)
agent-core export --out ~/agent-core-config.tar.gz
# опционально: --with-state (сессии/креды), --with-tools (пакеты, для офлайна),
# --with-visuals (494 МБ картинок скилла), --with-package (исходники)

# на новой машине: поставить бинарь (install.sh/flake), затем
agent-core import ~/agent-core-config.tar.gz
agent-core sync
agent-core render
```

Архив по умолчанию не содержит `tools/`, `runtime/`, `node_modules/`, сессий,
кредов и `agents/dsh/env` — секреты переносятся отдельно.

## Инструменты из Nix

В `manifest/tools.yaml` у инструмента можно указать `provider: nix` — тогда
`sync` его не скачивает, а `tools` ищет бинарь в `PATH` (включая
`~/.nix-profile/bin`, `/etc/profiles/per-user/<user>/bin`,
`/run/current-system/sw/bin`) и показывает источник `nix`/`nix profile`/
`nix system`. Команды из шаблона DSH (`command: ...` и `{{bin "..."}}`) также
попадают в инвентаризацию.

## Разработка

```sh
gofmt -l src
go vet ./src/...
go test ./src/...
shellcheck install.sh scripts/agent-core-tools.sh
./install.sh --root /tmp/agent-check --no-unit --no-start
```
