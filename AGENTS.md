# AGENTS.md — контракт работы с agent-core

Этот файл — правила для агента, который трогает репозиторий `agent-core`.
Руководство пользователя — [README.md](README.md); здесь только то, что
нельзя узнать из README и на чём уже ломались.

## 0. Приоритет

Пользователь → этот файл → `AGENTS.md` DSH-профиля (`$DSH_HOME/AGENTS.md`) →
скилл. Проект перекрывает глобальное. Конфликт — один вопрос, потом работа.

Факты о поведении DSH (плагины, патчи, профили) берутся из `dsh-doc` или
проверяются командой, а не по памяти: `dsh --profile web --dump-config`.

## 1. Карта

| Что | Где | Владелец |
| --- | --- | --- |
| исходники CLI | `src/*.go` | человек/агент |
| стартовый манифест | `examples/manifest/tools.yaml` | agent-core (обезличенный шаблон) |
| стартовый состав плагинов | `examples/agents/dsh/package.json` | agent-core (обезличенный шаблон) |
| стартовый шаблон DSH | `examples/agents/dsh/cordis.patch.yml.tmpl` | agent-core (обезличенный шаблон) |
| рабочий конфиг пользователя | `$AGENT_CONFIG/{manifest,agents/dsh}/` | пользователь |
| личные `skills/`, `AGENTS.md` DSH | `$AGENT_CONFIG/skills/`, `$AGENT_CONFIG/AGENTS.md` | пользователь (переносится) |
| симлинки на них в доме DSH | `$DSH_HOME/skills`, `$DSH_HOME/AGENTS.md` | agent-core |
| живой конфиг DSH | `$AGENT_DATA/dsh-home/profiles/<p>/cordis.patch.yml` | DSH (рендер) |
| живой состав плагинов | `$AGENT_DATA/dsh-home/profiles/<p>/package.json`, `node_modules/` | DSH (pnpm) |
| инструменты, рантаймы, симлинки | `$AGENT_DATA/{tools,runtime,bin}/` | agent-core |
| кэш, состояние, сессии | `$AGENT_CACHE/`, `$AGENT_STATE/`, `$AGENT_DATA/dsh-home/{sessions,storages,attachments}` | agent-core/DSH |
| токены и ключи | `$AGENT_CONFIG/agents/dsh/env` (0600), `$AGENT_STATE/` | пользователь |
| дефолты XDG | конфиг `~/.config/agent-core`, данные `~/.local/share/agent-core`, состояние `~/.local/state/agent-core`, кэш `~/.cache/agent-core` | агент/пользователь |

Правило: в репозитории только обезличенные `examples/`. Личные пути, домены,
приватные плагины, токены и рабочий конфиг в репозиторий не добавляются.
`install.sh` копирует `examples/` в `$AGENT_CONFIG` только при первом запуске
и не перезаписывает существующие файлы.

Правило: **живой профиль пересобирается командами**, руками — никогда.

## 2. Цикл изменения

### Новый инструмент или MCP

1. Строка в стартовом `examples/manifest/tools.yaml` (в рабочем конфиге — в
   `$AGENT_CONFIG/manifest/tools.yaml`): `kind: npm|release|uv|link|go`,
   `version` (точная, не диапазон), `bin`, `mcp: true` для MCP-сервера.
2. MCP в DSH — запись в `examples/agents/dsh/cordis.patch.yml.tmpl` (в рабочем
   конфиге — в `$AGENT_CONFIG/agents/dsh/cordis.patch.yml.tmpl`): `insert` с
   `id`, `name`, `serverName`, `transport: stdio`, `command: {{bin "<имя>"}}`
   (или `{{venv}}`, `{{state}}`, `{{workspace}}`). Актуальное имя плагина
   сверяйте с текущим шаблоном. Абсолютные пути в шаблон не писать — их
   подставляет `render`.
3. `agent-core sync` (скачает и поставит) → `agent-core render` (перепишет
   живой конфиг, старый — в `.bak-<unix>`) → `agent-core lock` (зафиксировать
   версии и sha256) → `agent-core audit` (0).
4. `agent-core status`, `agent-core plan`, `agent-core profile status` — все
   три должны вернуть 0.
5. `agent-core doctor --only <id>` — сервер реально поднимается и отдаёт
   инструменты.

### Новая настройка плагина DSH

Правка живого профиля теряется при следующем `render`. Правильно: запись с
тем же `id` и `config:` в шаблоне — патч сливается с существующей записью
(в `--dump-config` это видно как «patched by …»).

`node_modules/` не правится никогда: пакет перезапишется при обновлении.

### Правки, сделанные пользователем в живом профиле

`agent-core profile import` переносит живой `package.json` (зависимости и
бандлы) в рабочий шаблон и пересобирает `cordis.patch.yml.tmpl` из живого
конфига. После импорта `profile status` = 0 и `render --dry-run` = «без
изменений».

## 3. Команды и коды

| Команда | Смысл |
| --- | --- |
| `plan`, `status`, `profile status` | read-only сверка; `2` — есть расхождения |
| `sync` | установка по манифесту + `pnpm install` профиля + `render` |
| `render` | шаблон → живой `cordis.patch.yml` (бэкап, атомарная запись) |
| `lock`, `audit` | зафиксировать/сверить версии, sha256 и отпечатки профиля |
| `history`, `rollback last\|<id>` | поколения `$AGENT_STATE/generations/`, откат с `.bak` |
| `doctor [--only <id>] [--fix] [--json]` | живой прогон MCP/LSP, права, каталоги |
| `web [--host 127.0.0.1] [--port 8090]` | локальная read-only панель состояния; активные проверки только по кнопке |
| `run dsh --profile web …` | запуск с `DSH_HOME=$AGENT_DATA/dsh-home` и `PATH` из `bin/` и nix |
| `tools [--json]`, `agent-core-tools` | инвентарь: инструмент, источник (agent/npm/uv/nix/шаблон), путь |
| `info`, `where`, `env` | раскладка XDG/legacy и переменные для оболочки |
| `export [--with-state --with-tools]`, `import <tar.gz>` | чистый конфиг на другой ПК (без секретов и пакетов) |
| `upgrade [--apply]` | сверка версий с апстримами; `--apply` = sync + render + lock |
| `profile sync [--check] [--force]` | доставить плагины и конфиг профиля |
| `uninstall [--keep-service]` | снять юнит и симлинк; данные остаются |

Глобально: `--root DIR` (`AGENT_HOME`), `--dry-run`, `--json`, `--quiet`,
`--verbose`, `--yes`. Коды: `0` сходится, `1` ошибка, `2` расхождение.

Перед `sync` автоматически пишется поколение — поэтому «сломалось после
sync» лечится `agent-core rollback last`, а не ручным восстановлением.

## 4. Гейты перед коммитом

```sh
gofmt -l src                                  # пусто
go vet ./src/...                              # 0
go test ./src/...                             # 0
agent-core plan; agent-core status; agent-core profile status; agent-core audit
./install.sh --root /tmp/agent-check --no-unit --no-start   # legacy-установка
./install.sh --prefix /tmp/ac-prefix --config /tmp/ac-config --data /tmp/ac-data \
  --state /tmp/ac-state --cache /tmp/ac-cache --no-unit --no-start   # XDG-установка
```

Первые четыре — обязательны. Чистая установка — когда менялись `install.sh`
или `examples/` (проверяет, что стартовый конфиг самодостаточен: без живого
конфига и без приватных git-зависимостей). `golangci-lint run ./src/...`
и `shellcheck install.sh scripts/agent-core-tools.sh` — как в CI.

В отчёте: файлы, команды с exit-кодами, что не проверено, следующее действие.

## 5. DSH: что нужно знать перед правкой

- `DSH_HOME` по умолчанию `$AGENT_DATA/dsh-home` (в живом XDG-режиме —
  `~/.local/share/agent-core/dsh-home`); профиль по умолчанию — `web` (порт 3080,
  юнит `agent-core.service`).
- Состав плагинов — `bundles` в `package.json`; порядок загрузки: бандлы →
  `cordis.patch.yml` → оверлеи.
- `insert` в патче добавляет запись; запись с существующим `id` патчит её.
  Поля с `volatile` применяются без перезапуска, остальные — при следующем
  старте.
- Проверка конфига без запуска: `dsh --profile web --dump-config`.
- Перезапуск: `systemctl --user restart agent-core`. Сессия в GUI при этом
  рвётся — предупредить, не делать посреди ответа пользователю.
- Скиллы — `$AGENT_CONFIG/skills/<group>/<skill>/SKILL.md`, в `$DSH_HOME/skills`
  на них симлинк; список собирается харнессом из `description`, руками не
  ведётся. `AGENTS.md` DSH так же лежит в конфиге, а в `$DSH_HOME` — симлинк.
- Работающий DSH сам переписывает живой `cordis.patch.yml` (свои настройки,
  volatile-поля). После рестарта DSH и перед коммитом: `agent-core plan`;
  `2` — сравнить `.bak-*` (не потерялись ли настройки пользователя) и только
  потом `agent-core render`.
- Пресеты агентов и модели — в живом профиле (`storages/`, патч), правка —
  через шаблон.

## 6. Запреты

- Не писать руками в `$DSH_HOME/profiles/*/{package.json,cordis.patch.yml}`
  и `node_modules/`.
- Не запускать `uninstall --purge` на живом конфиге/данных; проверка сноса — на
  копии в `/tmp`.
- Не коммитить `agents/dsh/env`, состояние, кэш, `tools/`, `runtime/`,
  сгенерированный `agent-core.lock`, а также `$DSH_HOME/profiles/`.
- В `examples/` только обезличенные примеры: без абсолютных путей, личных
  доменов, приватных git-зависимостей и ключей.
- Не трогать чужие незакоммиченные файлы: `git status` читается до правки,
  чужое остаётся как есть.
- Не менять `go.mod` без нужды: `go 1.26` — минимальная версия для установки.
- Не обещать «применится сразу»: `render`/`sync` меняют файлы, DSH подхватит
  их при следующем старте.

## 7. Класс задачи

| Класс | Когда | Действие |
| --- | --- | --- |
| T0 | вопрос, известный факт, одна команда | ответ без правок |
| T1 | правка в одном-трёх файлах | один гейт, один цикл починки |
| T2 | новая версия, API, поведение DSH | сначала `dsh-doc`/`--dump-config`, потом правка |
| T3 | новый инструмент, миграция, смена контракта | план до первой правки |
| T4 | секреты, живой профиль, удаление, перезапуск DSH | подтверждение, бэкап, откат |

Сомнение — класс выше. Больше девяти шагов — разбить на фазы.

## 8. Связь с NixOS

Flake и `nix/package.nix` дают только пакет `agent-core`. Интеграция с
NixOS (модули, systemd-юниты, секреты, личные сервисы) живёт в конфигурации
пользователя и в этот репозиторий не добавляется.
