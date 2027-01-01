/* agent-core web UI — локальная панель состояния. Без внешних зависимостей. */
(() => {
  "use strict";

  const $ = (id) => document.getElementById(id);
  const THEME_KEY = "agent-core-theme";

  const TABS = {
    overview: {
      title: "Обзор",
      subtitle: "Что где лежит и что требует внимания",
      panel: "panel-overview",
    },
    general: {
      title: "Общее",
      subtitle: "Общие CLI, LSP-серверы и форматтеры — не зависят от DSH.",
      panel: "panel-general",
    },
    dsh: {
      title: "DSH",
      subtitle: "Профиль, MCP-подключения, скиллы и инструкции DeepSeek Harness.",
      panel: "panel-dsh",
    },
    system: {
      title: "Система",
      subtitle: "Запущенный agent-core, компоненты, lock и пути на диске.",
      panel: "panel-system",
    },
  };

  const LINK_INFO = {
    inline: ["ok", "на месте"],
    linked: ["ok", "ссылка рабочая"],
    missing: ["warn", "не найдено"],
    unreadable: ["err", "нет доступа"],
    "not-a-link": ["warn", "не ссылка"],
    broken: ["err", "битая ссылка"],
  };

  const PATCH_INFO = {
    same: ["ok", "совпадает с шаблоном"],
    missing: ["warn", "патча нет"],
    stale: ["warn", "отличается от шаблона"],
    foreign: ["err", "нет подходящего шаблона"],
  };

  const PROFILE_STATUS = {
    ok: ["ok", "совпадает"],
    missing_in_live: ["err", "нет в живом профиле"],
    extra_in_live: ["warn", "только в живом профиле"],
    version_drift: ["warn", "версия отличается"],
  };

  const PLAN_STATE = {
    OK: ["ok", "совпадает"],
    MISSING: ["err", "отсутствует"],
    DRIFT: ["warn", "расходится"],
  };

  const AUDIT_STATE = {
    OK: ["ok", "совпадает"],
    MISSING: ["err", "нет на диске"],
    VERSION: ["warn", "версия отличается"],
    CHANGED: ["warn", "файл изменён"],
  };

  const PATH_ROWS = [
    ["config", "Конфиг"],
    ["data", "Данные"],
    ["state", "Состояние"],
    ["cache", "Кэш"],
    ["dsh_home", "Дом DSH"],
    ["manifest", "Рабочий манифест"],
    ["lock", "Lock"],
    ["profile", "Живой профиль DSH"],
    ["template_manifest", "Шаблон манифеста"],
    ["template_patch", "Шаблон патча DSH"],
    ["live_manifest", "Живой package.json DSH"],
    ["live_patch", "Живой патч DSH"],
    ["env_file", "Файл окружения (не читается)"],
    ["skills_dir", "Каталог скиллов"],
    ["live_skills", "Скиллы в доме DSH"],
    ["agents_file", "AGENTS.md"],
    ["live_agents", "AGENTS.md в доме DSH"],
  ];

  const state = {
    overview: null,
    tab: "overview",
    loading: false,
    loadError: "",
    toolQuery: "",
    toolFilter: "all",
    skillQuery: "",
    checks: new Map(),
    firstLoaded: false,
  };

  let liveRegion = null;

  /* ---------- DOM helpers ---------- */

  function h(tag, cls, text) {
    const node = document.createElement(tag);
    if (cls) node.className = cls;
    if (text !== undefined && text !== null) node.textContent = text;
    return node;
  }

  function clear(node) {
    while (node.firstChild) node.removeChild(node.firstChild);
    return node;
  }

  function codePath(value) {
    return h("code", "path", value || "—");
  }

  function badge(text, tone) {
    return h("span", `badge badge--${tone}`, text);
  }

  function statusNode(label, tone = "neutral") {
    return h("span", `status status--${tone}`, label);
  }

  function plural(n, one, few, many) {
    const abs = Math.abs(n) % 100;
    const last = abs % 10;
    if (abs > 10 && abs < 20) return many;
    if (last === 1) return one;
    if (last >= 2 && last <= 4) return few;
    return many;
  }

  function formatDuration(ms) {
    if (typeof ms !== "number" || !isFinite(ms)) return "";
    if (ms < 1000) return `${Math.round(ms)} мс`;
    return `${(ms / 1000).toFixed(1)} с`;
  }

  function formatTime(iso) {
    if (!iso) return "—";
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    try {
      return new Intl.DateTimeFormat("ru-RU", {
        day: "numeric",
        month: "short",
        hour: "2-digit",
        minute: "2-digit",
      }).format(d);
    } catch (_err) {
      return d.toLocaleString();
    }
  }

  function announce(message) {
    if (!liveRegion) return;
    liveRegion.textContent = "";
    window.setTimeout(() => {
      liveRegion.textContent = message;
    }, 30);
  }

  function statList(dl, rows) {
    clear(dl);
    rows.forEach((row) => {
      const wrap = h("div", "stat-row");
      wrap.append(h("dt", null, row.label));
      const dd = h("dd");
      if (row.value instanceof Node) dd.append(row.value);
      else dd.textContent = row.value == null || row.value === "" ? "—" : String(row.value);
      if (row.tone) dd.className = `is-${row.tone}`;
      wrap.append(dd);
      dl.append(wrap);
    });
  }

  function factsGrid(items, cols) {
    const dl = h("dl", cols === 3 ? "facts-grid facts-grid--3" : "facts-grid");
    items.forEach((item) => {
      const wrap = h("div", "fact");
      wrap.append(h("dt", "fact-label", item.label));
      const dd = h("dd", "fact-value");
      if (item.value instanceof Node) dd.append(item.value);
      else dd.textContent = item.value == null || item.value === "" ? "—" : String(item.value);
      wrap.append(dd);
      dl.append(wrap);
    });
    return dl;
  }

  function table(headers, rows) {
    const wrap = h("div", "table-wrap");
    const t = h("table", "data-table");
    const thead = h("thead");
    const headRow = h("tr");
    headers.forEach((title) => headRow.append(h("th", null, title)));
    thead.append(headRow);
    t.append(thead);

    const tbody = h("tbody");
    rows.forEach((cells) => {
      const tr = h("tr");
      cells.forEach((cell, i) => {
        const td = h("td");
        td.dataset.label = headers[i];
        if (cell instanceof Node) td.append(cell);
        else td.textContent = cell == null || cell === "" ? "—" : String(cell);
        tr.append(td);
      });
      tbody.append(tr);
    });
    t.append(tbody);
    wrap.append(t);
    return wrap;
  }

  function stack(...nodes) {
    const box = h("div", "cell-stack");
    nodes.filter(Boolean).forEach((node) => box.append(node));
    return box;
  }

  function nameCell(name, sub, extra) {
    const box = h("div", "name-cell");
    const title = h("span", null, name || "—");
    box.append(title);
    if (extra) box.append(extra);
    const wrap = h("div");
    wrap.append(box);
    if (sub) wrap.append(h("div", "cell-sub", sub));
    return wrap;
  }

  function hint(content, tone) {
    const box = h("div", tone ? `hint hint--${tone}` : "hint");
    if (content instanceof Node) box.append(content);
    else box.textContent = content;
    return box;
  }

  function emptyBlock(title, text, actionLabel, onAction) {
    const box = h("div", "empty");
    box.append(h("span", "empty-mark", "—"), h("h3", null, title), h("p", null, text));
    if (actionLabel && typeof onAction === "function") {
      const btn = h("button", "btn btn--small", actionLabel);
      btn.type = "button";
      btn.addEventListener("click", onAction);
      box.append(btn);
    }
    return box;
  }

  function clearMeta(id) {
    const el = $(id);
    if (el) clear(el);
    return el;
  }

  /* ---------- Theme ---------- */

  function applyTheme(theme, persist) {
    const value = theme === "light" ? "light" : "dark";
    document.documentElement.dataset.theme = value;
    const btn = $("theme-toggle");
    const target = value === "dark" ? "светлую" : "тёмную";
    if (btn) {
      btn.title = `Включить ${target} тему`;
      btn.setAttribute("aria-label", `Включить ${target} тему`);
    }
    if (persist) {
      try {
        window.localStorage.setItem(THEME_KEY, value);
      } catch (_err) {
        /* localStorage может быть недоступен */
      }
    }
  }

  function initTheme() {
    let saved = "";
    try {
      saved = window.localStorage.getItem(THEME_KEY) || "";
    } catch (_err) {
      saved = "";
    }
    applyTheme(saved === "dark" ? "dark" : "light", false);
  }

  /* ---------- Tabs ---------- */

  function setTab(tab, options = {}) {
    if (!TABS[tab]) return;
    state.tab = tab;
    const tabs = Array.from(document.querySelectorAll('#tablist [role="tab"]'));
    tabs.forEach((btn) => {
      const active = btn.dataset.tab === tab;
      btn.setAttribute("aria-selected", active ? "true" : "false");
      btn.tabIndex = active ? 0 : -1;
    });
    Object.keys(TABS).forEach((key) => {
      const panel = $(TABS[key].panel);
      if (panel) panel.hidden = key !== tab;
    });
    const meta = TABS[tab];
    if ($("page-eyebrow")) $("page-eyebrow").textContent = meta.eyebrow;
    if ($("page-title")) $("page-title").textContent = meta.title;
    if ($("page-subtitle")) $("page-subtitle").textContent = meta.subtitle;
    document.title = `${meta.title} — agent-core`;

    if (options.updateHash !== false) {
      const next = `#${tab}`;
      if (window.location.hash !== next) {
        window.history.replaceState(null, "", next);
      }
    }
    if (options.focusPanel) {
      const panel = $(meta.panel);
      if (panel) panel.focus({ preventScroll: true });
    }
    if (options.scroll) {
      window.scrollTo({ top: 0, behavior: prefersReducedMotion() ? "auto" : "smooth" });
    }
  }

  function prefersReducedMotion() {
    return !!(window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches);
  }

  function scrollToSection(id) {
    const el = $(id);
    if (!el) return;
    el.scrollIntoView({ block: "start", behavior: prefersReducedMotion() ? "auto" : "smooth" });
  }

  function handleHashChange() {
    const tab = tabFromHash();
    if (!tab) return;
    const changed = tab !== state.tab;
    if (changed) setTab(tab, { updateHash: false });
    const id = decodeURIComponent(window.location.hash ? window.location.hash.slice(1) : "");
    if (id && id !== tab && $(id)) {
      window.requestAnimationFrame(() => scrollToSection(id));
    } else if (changed) {
      window.scrollTo({ top: 0, behavior: prefersReducedMotion() ? "auto" : "smooth" });
    }
  }

  function initTabs() {
    const tablist = $("tablist");
    if (!tablist) return;
    tablist.addEventListener("click", (event) => {
      const btn = event.target.closest('[role="tab"]');
      if (!btn || !tablist.contains(btn)) return;
      setTab(btn.dataset.tab, {});
    });
    tablist.addEventListener("keydown", (event) => {
      const tabs = Array.from(tablist.querySelectorAll('[role="tab"]'));
      const current = document.activeElement;
      const index = tabs.indexOf(current);
      if (index < 0) return;
      let next = null;
      switch (event.key) {
        case "ArrowDown":
        case "ArrowRight":
          next = (index + 1) % tabs.length;
          break;
        case "ArrowUp":
        case "ArrowLeft":
          next = (index - 1 + tabs.length) % tabs.length;
          break;
        case "Home":
          next = 0;
          break;
        case "End":
          next = tabs.length - 1;
          break;
        default:
          return;
      }
      event.preventDefault();
      const target = tabs[next];
      setTab(target.dataset.tab, {});
      target.focus();
    });
  }

  function tabFromHash() {
    const id = window.location.hash ? window.location.hash.slice(1) : "";
    if (!id) return null;
    if (TABS[id]) return id;
    const panelKey = id.replace(/^panel-/, "");
    if (TABS[panelKey] && TABS[panelKey].panel === id) return panelKey;
    const direct = $(id);
    if (!direct) return null;
    if (direct.classList.contains("panel")) {
      const key = Object.keys(TABS).find((name) => TABS[name].panel === id);
      return key || null;
    }
    const panel = direct.closest(".panel");
    if (!panel) return null;
    return Object.keys(TABS).find((name) => TABS[name].panel === panel.id) || null;
  }

  /* ---------- Data loading ---------- */

  function hideBanner() {
    const banner = $("banner");
    if (!banner) return;
    banner.hidden = true;
    clear(banner);
  }

  function showBanner(message) {
    const banner = $("banner");
    if (!banner) return;
    clear(banner);
    banner.hidden = false;
    const text = h("span", null, message);
    const close = h("button", "banner-close", "×");
    close.type = "button";
    close.setAttribute("aria-label", "Закрыть сообщение");
    close.addEventListener("click", hideBanner);
    banner.append(text, close);
  }

  async function fetchJSON(path, options) {
    let response;
    try {
      response = await window.fetch(path, {
        cache: "no-store",
        ...options,
      });
    } catch (_err) {
      throw new Error("Нет соединения с локальным сервером agent-core.");
    }
    const raw = await response.text();
    let data = null;
    if (raw) {
      try {
        data = JSON.parse(raw);
      } catch (_err) {
        data = null;
      }
    }
    if (!response.ok) {
      const message =
        (data && (data.error || data.message)) || `Сервер ответил ошибкой ${response.status}.`;
      throw new Error(message);
    }
    return data;
  }

  async function loadOverview(manual) {
    if (state.loading) return;
    state.loading = true;
    state.loadError = "";
    updateRefresh();
    if (!state.overview) updateHealth();
    try {
      const data = await fetchJSON("/api/overview");
      state.overview = data || {};
      state.checks = new Map();
      hideBanner();
      renderAll();
      if (!state.firstLoaded) {
        state.firstLoaded = true;
        const hash = window.location.hash ? window.location.hash.slice(1) : "";
        if (hash && hash !== "main" && !hash.startsWith("panel-")) {
          window.setTimeout(() => scrollToSection(hash), 0);
        }
      }
    } catch (err) {
      state.loadError = err && err.message ? err.message : "неизвестная ошибка";
      showBanner(`Не удалось получить состояние: ${state.loadError}`);
      if (!state.overview) renderFatalError(state.loadError);
      updateHealth();
      updateFlags();
    } finally {
      state.loading = false;
      updateRefresh();
      if (state.overview) updateHealth();
    }
    if (manual) announce("Данные обновлены.");
  }

  function updateRefresh() {
    const btn = $("refresh");
    if (!btn) return;
    btn.disabled = state.loading;
    btn.classList.toggle("is-spinning", state.loading);
    if (state.loading) btn.setAttribute("aria-busy", "true");
    else btn.removeAttribute("aria-busy");
    const label = btn.querySelector(".btn-label");
    if (label) label.textContent = state.loading ? "Загрузка…" : "Обновить";
  }

  function renderFatalError(message) {
    showBanner(`Не удалось получить состояние: ${message}`);
    const containers = [
      "overview-general-stats",
      "overview-dsh-stats",
      "overview-issues",
      "overview-system",
      "global-tools",
      "global-lsp",
      "formatters-body",
      "dsh-profile",
      "dsh-plugins",
      "dsh-bundles",
      "dsh-mcp",
      "dsh-skills",
      "dsh-agents",
      "dsh-tool-checks",
      "dsh-home",
      "core-binary",
      "core-components",
      "core-lock",
      "core-paths",
    ];
    containers.forEach((id) => {
      const el = $(id);
      if (!el) return;
      clear(el);
      if (el.tagName === "DL") {
        el.append(hint("Нет данных: панель не ответила.", "err"));
      } else {
        el.append(
          emptyBlock(
            "Нет данных",
            "Не удалось связаться с панелью agent-core. Проверьте, что процесс запущен, и нажмите «Обновить».",
          ),
        );
      }
    });
    ["overview-general-stats", "overview-dsh-stats"].forEach((id) => {
      const el = $(id);
      if (el && el.tagName === "DL") {
        clear(el);
        el.append(hint("Нет данных.", "err"));
      }
    });
    [
      "issues-count",
      "tools-summary",
      "global-lsp-summary",
      "formatters-summary",
      "dsh-profile-summary",
      "dsh-mcp-summary",
      "dsh-skills-summary",
      "dsh-agents-summary",
      "dsh-home-summary",
      "components-summary",
      "lock-summary",
      "paths-summary",
      "skill-visible-count",
    ].forEach((id) => {
      const el = $(id);
      if (el) el.textContent = "";
    });
    const meta = $("meta-updated");
    if (meta) meta.textContent = "данные не получены";
    const footer = $("footer-updated");
    if (footer) footer.textContent = "Нет данных";
  }

  /* ---------- Overview ---------- */

  function getDshAgent() {
    const agents = (state.overview && state.overview.agents) || [];
    return agents.find((a) => a.id === "dsh") || agents[0] || null;
  }

  function linkInfo(value) {
    return LINK_INFO[value] || ["neutral", value || "неизвестно"];
  }

  function goodLink(value) {
    const info = linkInfo(value);
    return info[0] === "ok";
  }

  function linkBadge(value) {
    const [tone, label] = linkInfo(value);
    return badge(label, tone === "neutral" ? "neutral" : tone);
  }

  function failedChecks() {
    return Array.from(state.checks.values()).filter(
      (r) => r && (r.status === "failed" || r.status === "timeout"),
    );
  }

  function classifyWarning(text) {
    const s = String(text || "").toLowerCase();
    if (s.includes("lsp") || s.includes("форматтер") || s.includes("formatter")) return "general";
    if (
      s.includes("инструмент") ||
      s.includes("tool") ||
      s.includes("манифест") ||
      s.includes("manifest")
    ) {
      return "general";
    }
    if (
      s.includes("dsh") ||
      s.includes("профил") ||
      s.includes("mcp") ||
      s.includes("плагин") ||
      s.includes("бандл") ||
      s.includes("скилл") ||
      s.includes("agents")
    ) {
      return "dsh";
    }
    return "system";
  }

  function sectionForWarning(text) {
    const s = String(text || "").toLowerCase();
    if (s.includes("lsp")) return "sec-lsp";
    if (s.includes("форматтер") || s.includes("formatter")) return "sec-formatters";
    if (s.includes("mcp")) return "sec-dsh-mcp";
    if (s.includes("скилл") || s.includes("skill")) return "sec-dsh-skills";
    if (s.includes("agents") || s.includes("инструкц")) return "sec-dsh-agents";
    if (s.includes("lock") || s.includes("аудит")) return "sec-lock";
    if (
      s.includes("профил") ||
      s.includes("патч") ||
      s.includes("плагин") ||
      s.includes("бандл") ||
      s.includes("dsh")
    ) {
      return "sec-dsh-profile";
    }
    if (s.includes("манифест") || s.includes("инструмент") || s.includes("tool")) return "sec-tools";
    return "sec-components";
  }

  function tabLabel(tab) {
    if (tab === "general") return "Общее";
    if (tab === "dsh") return "DSH";
    if (tab === "system") return "Система";
    return "Обзор";
  }

  function sectionForCheck(result) {
    if (result.kind === "lsp") return "sec-lsp";
    if (result.kind === "mcp") return "sec-dsh-mcp";
    if (result.kind === "agent_tool") return "sec-dsh-checks";
    return "sec-tools";
  }

  function shortList(names, limit = 5) {
    const shown = names.slice(0, limit).join(", ");
    return names.length > limit ? `${shown} и ещё ${names.length - limit}` : shown;
  }

  function derivedIssues() {
    const ov = state.overview;
    if (!ov) return [];
    const issues = [];
    const global = ov.global || {};
    const tools = global.tools || [];
    const lsp = global.lsp || [];

    const missingTools = tools.filter((t) => !t.exists);
    if (missingTools.length) {
      issues.push({
        text: `Не найдены инструменты: ${shortList(missingTools.map((t) => t.name || "—"))}`,
        detail: `${missingTools.length} ${plural(missingTools.length, "запись есть", "записи есть", "записей есть")} в манифесте, но файла на диске нет. Откройте «Общее → Инструменты» и выполните sync.`,
        tab: "general",
        section: "sec-tools",
        severity: "warn",
      });
    }
    const missingLsp = lsp.filter((t) => !t.available);
    if (missingLsp.length) {
      issues.push({
        text: `Не найдены LSP-серверы: ${shortList(missingLsp.map((t) => t.name || t.id || "—"))}`,
        detail: "Команда не найдена в PATH. Проверьте установку или список LSP в конфигурации DSH. Это общие серверы, не часть DSH.",
        tab: "general",
        section: "sec-lsp",
        severity: "warn",
      });
    }

    const agent = getDshAgent();
    if (!agent) {
      issues.push({
        text: "Агент DSH не найден в конфигурации",
        detail: "Вкладка DSH не может показать профиль. Проверьте рабочий конфиг agent-core.",
        tab: "dsh",
        section: "sec-dsh-profile",
        severity: "warn",
      });
    } else {
      const profile = agent.profile || {};
      if (!profile.in_sync) {
        const deps = profile.dependencies || [];
        const bundles = profile.bundles || [];
        const depDrift = deps.filter((d) => d.status !== "ok");
        const bundleDrift = bundles.filter((b) => b.status !== "ok");
        const patch = PATCH_INFO[profile.patch_code] || ["neutral", profile.patch_code || "неизвестно"];
        const reasons = [];
        if (!profile.deployed) reasons.push("живой профиль не развёрнут");
        if (depDrift.length) {
          reasons.push(
            `пакеты: ${shortList(depDrift.map((d) => d.name || "—"))} (${depDrift.length})`,
          );
        }
        if (bundleDrift.length) {
          reasons.push(
            `бандлы: ${shortList(bundleDrift.map((b) => b.name || "—"))} (${bundleDrift.length})`,
          );
        }
        if (profile.patch_code && profile.patch_code !== "same") {
          reasons.push(`патч ${patch[1]}`);
        }
        issues.push({
          text: "Живой профиль DSH отличается от шаблона",
          detail: reasons.length
            ? `${reasons.join("; ")}. Сверьте таблицы в разделе «DSH → Профиль»: после ручных правок в DSH помогает profile import, применить шаблон — render или sync.`
            : "Сверьте пакеты, бандлы и патч в разделе «DSH → Профиль». Применить шаблон помогают render или sync, после ручных правок — profile import.",
          tab: "dsh",
          section: "sec-dsh-profile",
          severity: "warn",
        });
      }
      const skills = agent.skills || {};
      if (skills.error) {
        issues.push({
          text: "Не удалось прочитать каталог скиллов DSH",
          detail: skills.error,
          tab: "dsh",
          section: "sec-dsh-skills",
          severity: "warn",
        });
      }
      if (!goodLink(skills.state)) {
        issues.push({
          text: `Скиллы DSH не подключены: ${linkInfo(skills.state)[1]}`,
          detail: "Ссылка из дома DSH на каталог скиллов отсутствует или не в порядке. Ссылку пересобирает agent-core sync.",
          tab: "dsh",
          section: "sec-dsh-skills",
          severity: "warn",
        });
      }
      const agentsFile = agent.agents_file || {};
      if (!goodLink(agentsFile.state)) {
        issues.push({
          text: `AGENTS.md не подключён в доме DSH: ${linkInfo(agentsFile.state)[1]}`,
          detail: "Ссылка AGENTS.md в доме DSH отсутствует или не в порядке. Это часть инструкций DSH; ссылку пересобирает agent-core sync.",
          tab: "dsh",
          section: "sec-dsh-agents",
          severity: "warn",
        });
      }
      const home = agent.home || {};
      if (!home.exists) {
        issues.push({
          text: "Дом DSH не создан",
          detail: "Каталог DSH_HOME отсутствует. Его создаёт запуск DSH или agent-core sync.",
          tab: "dsh",
          section: "sec-dsh-home",
          severity: "warn",
        });
      }
    }

    const core = ov.core || {};
    const summary = core.summary || {};
    const compDrift = summary.drift || 0;
    const compMissing = summary.missing || 0;
    if (compDrift || compMissing) {
      issues.push({
        text: `Компоненты agent-core: ${compDrift} ${plural(compDrift, "расходится", "расходятся", "расходятся")}, ${compMissing} ${plural(compMissing, "отсутствует", "отсутствуют", "отсутствуют")}`,
        detail: "Ожидаемое состояние на диске не совпадает с фактическим. Откройте «Система → Компоненты и файлы», чтобы увидеть, что именно и каким действием исправить.",
        tab: "system",
        section: "sec-components",
        severity: "warn",
      });
    }
    const lock = core.lock || {};
    if (!lock.present) {
      issues.push({
        text: "Lock не создан",
        detail: "Снимок версий и отпечатков отсутствует. Его фиксирует команда agent-core lock.",
        tab: "system",
        section: "sec-lock",
        severity: "warn",
      });
    } else if (lock.error) {
      issues.push({
        text: "Ошибка чтения lock",
        detail: lock.error,
        tab: "system",
        section: "sec-lock",
        severity: "warn",
      });
    } else if (lock.drift) {
      issues.push({
        text: `Lock расходится с диском: ${lock.drift} ${plural(lock.drift, "позиция", "позиции", "позиций")}`,
        detail: "После фиксации версий файлы или версии изменились. Откройте «Система → Lock» и сверьте таблицу аудита.",
        tab: "system",
        section: "sec-lock",
        severity: "warn",
      });
    }
    return issues;
  }

  function allIssues() {
    const ov = state.overview;
    if (!ov) return [];
    const items = [];
    (ov.warnings || []).forEach((text) => {
      const tab = classifyWarning(text);
      items.push({
        text: String(text),
        detail: `Сверка состояния. Откройте раздел «${tabLabel(tab)}» и нужную карточку.`,
        tab,
        section: sectionForWarning(text),
        severity: "warn",
      });
    });
    derivedIssues().forEach((item) => items.push(item));
    failedChecks().forEach((r) => {
      const tab =
        r.kind === "lsp" ? "general" : r.kind === "mcp" || r.kind === "agent_tool" ? "dsh" : "general";
      items.push({
        text: `Проверка не прошла: ${r.name || r.id || r.kind}`,
        detail: r.error || r.detail || "Проверка завершилась ошибкой.",
        tab,
        section: sectionForCheck(r),
        severity: "error",
      });
    });
    return items;
  }

  function renderOverview() {
    const ov = state.overview;
    if (!ov) return;
    const global = ov.global || {};
    const tools = global.tools || [];
    const lsp = global.lsp || [];
    const formatters = global.formatters || [];
    const missingTools = tools.filter((t) => !t.exists).length;
    const availableLsp = lsp.filter((t) => t.available).length;
    const foundFormat = formatters.filter((f) => f.exists).length;

    statList($("overview-general-stats"), [
      {
        label: "Инструменты",
        value: `${tools.length} шт.${missingTools ? ` · нет ${missingTools}` : ""}`,
        tone: missingTools ? "warn" : tools.length ? "ok" : null,
      },
      {
        label: "LSP-серверы",
        value: `${availableLsp} из ${lsp.length}`,
        tone: lsp.length ? (availableLsp === lsp.length ? "ok" : "warn") : null,
      },
      {
        label: "Форматтеры",
        value: `${foundFormat} из ${formatters.length}`,
        tone: formatters.length && foundFormat === formatters.length ? "ok" : null,
      },
    ]);

    const agent = getDshAgent();
    const dshStats = [];
    if (!agent) {
      dshStats.push(
        { label: "Профиль", value: "DSH не найден", tone: "warn" },
        { label: "MCP-серверы", value: "—" },
        { label: "Скиллы", value: "—" },
        { label: "AGENTS.md", value: "—" },
        { label: "Дом DSH", value: "—" },
      );
    } else {
      const profile = agent.profile || {};
      const skills = agent.skills || {};
      const agentsFile = agent.agents_file || {};
      const home = agent.home || {};
      dshStats.push(
        {
          label: "Профиль",
          value: profile.in_sync ? "синхронизирован" : "есть расхождения",
          tone: profile.in_sync ? "ok" : "warn",
        },
        {
          label: "MCP-серверы",
          value: `${(agent.mcp || []).length} ${plural((agent.mcp || []).length, "сервер", "сервера", "серверов")}`,
        },
        {
          label: "Скиллы",
          value: `${skills.count || 0} шт. · ${goodLink(skills.state) ? "подключены" : "нет ссылки"}`,
          tone: goodLink(skills.state) ? "ok" : "warn",
        },
        {
          label: "AGENTS.md",
          value: goodLink(agentsFile.state) ? "подключён" : linkInfo(agentsFile.state)[1],
          tone: goodLink(agentsFile.state) ? "ok" : "warn",
        },
        {
          label: "Дом DSH",
          value: home.exists ? "создан" : "не найден",
          tone: home.exists ? "ok" : "warn",
        },
      );
    }
    statList($("overview-dsh-stats"), dshStats);

    renderOverviewIssues();
    renderOverviewSystem();
  }

  function renderOverviewIssues() {
    const ov = state.overview;
    const body = $("overview-issues");
    const count = $("issues-count");
    if (!ov || !body) return;
    const items = allIssues();

    clear(body);
    clearMeta("issues-count");
    if (!items.length) {
      const clean = h("div", "clean-state");
      const text = h("div");
      text.append(
        h("div", null, "Расхождений не найдено"),
        h(
          "div",
          "cell-sub",
          "Сверка состояния на диске прошла без замечаний. Активные проверки запускаются в своих разделах по кнопке.",
        ),
      );
      clean.append(text);
      body.append(clean);
      if (count) count.append(badge("всё чисто", "ok"));
      return;
    }

    if (count) {
      count.append(
        badge(
          `${items.length} ${plural(items.length, "пункт", "пункта", "пунктов")}`,
          items.some((i) => i.severity === "error") ? "err" : "warn",
        ),
      );
    }
    const list = h("ul", "issue-list");
    items.forEach((item) => {
      const li = h("li", item.severity === "error" ? "issue issue--error" : "issue");
      li.append(h("span", "issue-mark"));
      const main = h("div", "issue-main");
      const title = h("div", "issue-title");
      title.append(h("span", null, item.text), badge(tabLabel(item.tab), item.tab === "general" ? "agent" : item.tab === "dsh" ? "dsh" : "core"));
      main.append(title, h("p", "issue-detail", item.detail));
      const btn = h("button", "btn btn--small", "Открыть");
      btn.type = "button";
      btn.dataset.gotoTab = item.tab;
      btn.dataset.gotoSection = item.section;
      li.append(main, btn);
      list.append(li);
    });
    body.append(list);
  }

  function renderOverviewSystem() {
    const ov = state.overview;
    const body = $("overview-system");
    if (!ov || !body) return;
    const core = ov.core || {};
    const binary = core.binary || {};
    const summary = core.summary || {};
    const lock = core.lock || {};
    clear(body);
    body.append(
      factsGrid(
        [
          {
            label: "Версия agent-core",
            value: `v${binary.version || "—"}${binary.commit ? ` · ${binary.commit}` : ""}`,
          },
          { label: "Бинарник", value: codePath(binary.path) },
          { label: "Режим", value: core.mode || "—" },
          { label: "Корень", value: codePath(ov.root) },
          {
            label: "Компоненты",
            value: `ок ${summary.ok || 0} · расходится ${summary.drift || 0} · нет ${summary.missing || 0}`,
          },
          {
            label: "Lock",
            value: !lock.present
              ? badge("не создан", "warn")
              : (lock.drift || 0) > 0
                ? badge(`дрейф ${lock.drift}`, "err")
                : badge("актуален", "ok"),
          },
        ],
        3,
      ),
    );
  }

  /* ---------- General: tools ---------- */

  function toolCategory(tool) {
    const provider = String(tool.provider || "").toLowerCase();
    const path = String(tool.path || "");
    const dataDir = String((state.overview && state.overview.core && state.overview.core.paths && state.overview.core.paths.data) || "");
    if (provider === "nix" || path.startsWith("/nix/store/")) return "system";
    if (provider === "agent" || provider === "") return "agent-core";
    if (["npm", "uv", "release", "link", "go"].includes(provider)) return "agent-core";
    if (dataDir && path.startsWith(dataDir.replace(/\/+$/, "") + "/")) return "agent-core";
    return "other";
  }

  function toolCategoryLabel(category) {
    if (category === "agent-core") return "Agent Core";
    if (category === "system") return "Система";
    return "Другое";
  }

  function toolCategoryTone(category) {
    if (category === "agent-core") return "agent";
    if (category === "system") return "system";
    return "other";
  }

  function toolSourceLine(tool, category) {
    const manager = tool.manager ? String(tool.manager) : "";
    const parts = [];
    if (category === "agent-core") {
      parts.push(manager ? `agent-core · ${manager}` : "манифест agent-core");
    } else if (category === "system") {
      parts.push(manager ? `система · ${manager}` : "система (Nix)");
    } else {
      parts.push(tool.provider ? `найдено · ${tool.provider}` : "найдено в PATH");
    }
    if (tool.note) parts.push(String(tool.note));
    return parts.join(" · ");
  }

  function updateToolCounts(tools) {
    const counts = { all: tools.length, "agent-core": 0, system: 0, other: 0, missing: 0 };
    tools.forEach((t) => {
      counts[toolCategory(t)] += 1;
      if (!t.exists) counts.missing += 1;
    });
    document.querySelectorAll("[data-tool-count]").forEach((el) => {
      const key = el.dataset.toolCount;
      el.textContent = counts[key] != null ? String(counts[key]) : "";
    });
    document.querySelectorAll("#tool-filters [data-tool-filter]").forEach((btn) => {
      const active = btn.dataset.toolFilter === state.toolFilter;
      btn.setAttribute("aria-pressed", active ? "true" : "false");
      btn.classList.toggle("is-active", active);
    });
    const otherBtn = $("tool-filter-other");
    if (otherBtn) otherBtn.hidden = counts.other === 0;
    if (counts.other === 0 && state.toolFilter === "other") state.toolFilter = "all";
    return counts;
  }

  function renderTools() {
    const ov = state.overview;
    if (!ov) return;
    const tools = (ov.global && ov.global.tools) || [];
    const body = $("global-tools");
    const search = $("tool-search");
    if (search && search.value !== state.toolQuery) search.value = state.toolQuery;
    const counts = updateToolCounts(tools);

    const query = state.toolQuery.trim().toLowerCase();
    const filtered = tools.filter((tool) => {
      const category = toolCategory(tool);
      if (state.toolFilter === "missing") {
        if (tool.exists) return false;
      } else if (state.toolFilter !== "all" && category !== state.toolFilter) {
        return false;
      }
      if (!query) return true;
      const haystack = [
        tool.name,
        tool.path,
        tool.version,
        tool.provider,
        tool.manager,
        tool.kind,
        tool.note,
      ]
        .filter(Boolean)
        .join(" ")
        .toLowerCase();
      return haystack.includes(query);
    });

    clear(body);
    if (!tools.length) {
      body.append(
        emptyBlock(
          "Инструменты не заданы",
          "В рабочем манифесте agent-core нет ни одной записи. Добавьте инструмент в манифест и выполните sync.",
        ),
      );
    } else if (!filtered.length) {
      body.append(
        emptyBlock(
          "Ничего не найдено",
          "Под текущий запрос и фильтр не подошёл ни один инструмент.",
          "Сбросить фильтр",
          () => {
            state.toolQuery = "";
            state.toolFilter = "all";
            if (search) search.value = "";
            renderTools();
          },
        ),
      );
    } else {
      const rows = filtered.map((tool) => {
        const category = toolCategory(tool);
        let mcpBadge = null;
        if (tool.mcp) {
          mcpBadge = badge("MCP в DSH", "mcp");
          mcpBadge.title = "Бинарник установлен как общий инструмент; в DSH подключён по MCP";
        }
        const version = tool.version ? `v${String(tool.version).replace(/^v/i, "")}` : "";
        const toolMeta = [version, tool.kind].filter(Boolean).join(" · ");
        const name = nameCell(
          tool.name || "—",
          toolMeta || "—",
          mcpBadge,
        );
        const source = stack(
          badge(toolCategoryLabel(category), toolCategoryTone(category)),
          h("span", "cell-sub", toolSourceLine(tool, category)),
        );
        const where = stack(
          codePath(tool.path),
          !tool.exists ? h("span", "cell-sub", "файл не найден") : null,
        );
        const status = statusNode(tool.exists ? "на месте" : "не найден", tool.exists ? "ok" : "err");
        return [name, source, where, status];
      });
      body.append(table(["Инструмент", "Кто установил", "Где лежит", "Статус"], rows));
    }

    const summary = clearMeta("tools-summary");
    if (summary) {
      const missing = counts.missing;
      const found = tools.length - missing;
      const text = document.createElement("span");
      text.textContent = `На месте ${found} из ${tools.length}`;
      summary.append(text);
      if (filtered.length !== tools.length) {
        const shown = document.createElement("span");
        shown.textContent = ` · показано ${filtered.length}`;
        summary.append(shown);
      }
      if (missing) summary.append(badge(`${missing} ${plural(missing, "не найден", "не найдены", "не найдены")}`, "err"));
    }
  }

  /* ---------- Active checks ---------- */

  function checkKey(kind, agent, id) {
    return `${kind}\u0000${agent || ""}\u0000${id || ""}`;
  }

  function getCheck(kind, agent, id) {
    return state.checks.get(checkKey(kind, agent || "dsh", id));
  }

  function targetsFor(kind, agent) {
    const ov = state.overview;
    if (!ov) return [];
    if (kind === "lsp") return (ov.global && ov.global.lsp) || [];
    const dsh = getDshAgent();
    if (!dsh) return [];
    if (kind === "mcp") return dsh.mcp || [];
    if (kind === "agent_tool") return dsh.tool_checks || [];
    return [];
  }

  function checkResultNode(result, baseLabel, baseTone) {
    const box = h("div", "check-result");
    if (!result) {
      box.append(statusNode(baseLabel, baseTone));
      return box;
    }
    if (result.status === "running") {
      box.append(statusNode("проверка…", "running"));
      return box;
    }
    if (result.status === "ok") {
      box.append(statusNode("работает", "ok"));
      const parts = [];
      if (result.tools > 0) {
        parts.push(`${result.tools} ${plural(result.tools, "инструмент", "инструмента", "инструментов")}`);
      }
      const dur = formatDuration(result.duration_ms);
      if (dur) parts.push(dur);
      if (result.detail) parts.push(String(result.detail));
      if (parts.length) box.append(h("span", "cell-sub", parts.join(" · ")));
      return box;
    }
    if (result.status === "timeout") {
      box.append(statusNode("таймаут", "warn"));
      box.append(h("span", "check-error", result.error || result.detail || "превышено время проверки"));
      return box;
    }
    box.append(statusNode("ошибка", "err"));
    box.append(h("span", "check-error", result.error || result.detail || "проверка не удалась"));
    return box;
  }

  function checkCell(kind, agent, id, name, baseLabel, baseTone) {
    const result = getCheck(kind, agent, id);
    const wrap = h("div", "cell-actions");
    wrap.append(checkResultNode(result, baseLabel, baseTone));
    const running = result && result.status === "running";
    const btn = h("button", "btn btn--small", running ? "Проверка…" : result ? "Повторить" : "Проверить");
    btn.type = "button";
    btn.dataset.checkKind = kind;
    btn.dataset.checkAgent = agent;
    btn.dataset.checkId = id;
    btn.dataset.checkLabel = name || id;
    if (running) {
      btn.disabled = true;
      btn.setAttribute("aria-busy", "true");
    }
    wrap.append(btn);
    return wrap;
  }

  function syncAllButton(button, kind, agent, targets) {
    if (!button) return;
    const running = targets.some((t) => {
      const r = getCheck(kind, agent, t.id);
      return r && r.status === "running";
    });
    button.disabled = !targets.length || running;
    button.textContent = running ? "Проверка…" : "Проверить все";
    if (running) button.setAttribute("aria-busy", "true");
    else button.removeAttribute("aria-busy");
  }

  function handleCheckClick(button) {
    const kind = button.dataset.checkKind;
    const agent = button.dataset.checkAgent || "dsh";
    const id = button.dataset.checkId || "";
    const label = button.dataset.checkLabel || "";
    runCheck(kind, agent, id, label);
  }

  async function runCheck(kind, agent, id, label) {
    const targets = targetsFor(kind, agent);
    const ids = id ? [id] : targets.map((t) => t.id);
    const names = new Map();
    targets.forEach((t) => names.set(t.id, t.name || t.id));
    if (id && !names.has(id)) names.set(id, label || id);
    const pending = ids.filter((x) => {
      const current = getCheck(kind, agent, x);
      return !current || current.status !== "running";
    });
    if (!pending.length) return;

    pending.forEach((x) => {
      state.checks.set(checkKey(kind, agent, x), {
        kind,
        id: x,
        name: names.get(x) || x,
        status: "running",
      });
    });
    renderForKind(kind);
    updateOverviewAfterCheck();
    announce(`Запущена проверка: ${label || tabLabel(kind === "lsp" ? "general" : "dsh")}.`);

    const idsToAnnounce = pending.slice();
    let announceText = "";

    let body = { kind, agent };
    if (id) body.id = id;

    try {
      const data = await fetchJSON("/api/check", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      });
      const results = Array.isArray(data && data.results) ? data.results : [];
      const seen = new Set();
      results.forEach((res) => {
        const rid = res.id || id;
        if (!rid) return;
        const rkind = res.kind || kind;
        state.checks.set(checkKey(rkind, agent, rid), res);
        seen.add(`${rkind}\u0000${rid}`);
      });
      idsToAnnounce.forEach((x) => {
        if (!seen.has(`${kind}\u0000${x}`)) {
          state.checks.set(checkKey(kind, agent, x), {
            kind,
            id: x,
            name: names.get(x) || x,
            status: "failed",
            duration_ms: 0,
            error: "Проверка не вернула результат.",
          });
        }
      });
      const bad = results.filter((r) => r.status === "failed" || r.status === "timeout").length;
      const good = results.filter((r) => r.status === "ok").length;
      const fallbackBad = idsToAnnounce.filter((x) => !seen.has(`${kind}\u0000${x}`)).length;
      announceText = `Проверка завершена: успешно ${good}, с ошибкой ${bad + fallbackBad}.`;
    } catch (err) {
      const message = err && err.message ? err.message : "неизвестная ошибка";
      idsToAnnounce.forEach((x) => {
        state.checks.set(checkKey(kind, agent, x), {
          kind,
          id: x,
          name: names.get(x) || x,
          status: "failed",
          duration_ms: 0,
          error: message,
        });
      });
      announceText = `Проверка не выполнена: ${message}`;
    }

    renderAll();
    if (announceText) announce(announceText);
    const fresh = Array.from(document.querySelectorAll("[data-check-kind][data-check-id]")).find(
      (el) =>
        el.isConnected &&
        !el.disabled &&
        el.dataset.checkKind === kind &&
        (el.dataset.checkAgent || "dsh") === agent &&
        (el.dataset.checkId || "") === id,
    );
    if (fresh) fresh.focus();
  }

  function updateOverviewAfterCheck() {
    renderOverviewIssues();
    updateFlags();
    updateHealth();
  }

  function renderForKind(kind) {
    if (kind === "lsp") renderLsp();
    else if (kind === "mcp") {
      const agent = getDshAgent();
      if (agent) renderMcp(agent);
    } else if (kind === "agent_tool") {
      const agent = getDshAgent();
      if (agent) renderDshToolChecks(agent);
    }
  }

  /* ---------- General: LSP and formatters ---------- */

  function renderLsp() {
    const ov = state.overview;
    if (!ov) return;
    const targets = (ov.global && ov.global.lsp) || [];
    const body = $("global-lsp");
    const available = targets.filter((t) => t.available).length;
    if ($("global-lsp-summary")) {
      $("global-lsp-summary").textContent = `${available} из ${targets.length} доступны`;
    }
    syncAllButton($("lsp-check-all"), "lsp", "dsh", targets);
    clear(body);
    if (!targets.length) {
      body.append(
        emptyBlock(
          "LSP-серверы не заданы",
          "В конфигурации DSH не найдено ни одного языкового сервера. Это общие программы, но их список берётся из конфигурации.",
        ),
      );
      return;
    }
    const rows = targets.map((target) => {
      const name = nameCell(target.name || target.id, target.id && target.id !== target.name ? `id: ${target.id}` : "");
      const command = stack(
        codePath(target.command),
        target.args_count ? h("span", "cell-sub", `аргументов: ${target.args_count}`) : null,
      );
      const where = stack(
        target.available ? codePath(target.path) : h("span", null, "не найден в PATH"),
        target.manager ? h("span", "cell-sub", `менеджер: ${target.manager}`) : null,
      );
      const check = checkCell(
        "lsp",
        "dsh",
        target.id,
        target.name || target.id,
        target.available ? "доступен" : "не найден",
        target.available ? "ok" : "err",
      );
      return [name, command, where, check];
    });
    body.append(table(["Сервер", "Команда", "Где лежит", "Проверка"], rows));
  }

  function renderFormatters() {
    const ov = state.overview;
    if (!ov) return;
    const formatters = (ov.global && ov.global.formatters) || [];
    const body = $("formatters-body");
    const found = formatters.filter((f) => f.exists).length;
    const summary = clearMeta("formatters-summary");
    if (summary) {
      const text = document.createElement("span");
      text.textContent = `Найдено ${found} из ${formatters.length}`;
      summary.append(text);
      if (!formatters.length) summary.append(badge("каталог пуст", "neutral"));
    }
    clear(body);
    if (!formatters.length) {
      body.append(
        emptyBlock("Форматтеры не заданы", "Каталог общих форматтеров пуст."),
      );
      return;
    }
    const rows = formatters.map((f) => {
      const name = nameCell(f.name || f.id, f.languages || "");
      const command = codePath(f.command);
      const where = f.exists
        ? stack(codePath(f.path), f.manager ? h("span", "cell-sub", `менеджер: ${f.manager}`) : null)
        : stack(h("span", null, "не найден в PATH"), h("span", "cell-sub", "необязательный инструмент"));
      const status = statusNode(f.exists ? "найден" : "не найден", f.exists ? "ok" : "neutral");
      return [name, command, where, status];
    });
    body.append(table(["Форматтер", "Команда", "Где лежит", "Статус"], rows));
  }

  /* ---------- DSH ---------- */

  function renderDsh() {
    const ov = state.overview;
    if (!ov) return;
    const agent = getDshAgent();
    if (!agent) {
      fillDshEmpty();
      return;
    }
    renderProfile(agent);
    renderMcp(agent);
    renderSkills(agent);
    renderAgents(agent);
    renderDshToolChecks(agent);
    renderHome(agent);
  }

  function fillDshEmpty() {
    const text = "В конфигурации agent-core не найден агент dsh.";
    ["dsh-profile", "dsh-plugins", "dsh-bundles", "dsh-mcp", "dsh-skills", "dsh-agents", "dsh-tool-checks", "dsh-home"].forEach(
      (id) => {
        const el = $(id);
        if (el) {
          clear(el);
          el.append(emptyBlock("DSH не настроен", text));
        }
      },
    );
    [
      "dsh-profile-summary",
      "dsh-mcp-summary",
      "dsh-skills-summary",
      "dsh-agents-summary",
      "dsh-home-summary",
      "skill-visible-count",
    ].forEach((id) => {
      const el = $(id);
      if (el) el.textContent = "";
    });
    const mcpBtn = $("mcp-check-all");
    if (mcpBtn) mcpBtn.disabled = true;
  }

  function renderProfile(agent) {
    const profile = agent.profile || {};
    const summary = clearMeta("dsh-profile-summary");
    if (summary) {
      summary.append(
        badge(
          profile.in_sync ? "синхронизирован" : "есть расхождения",
          profile.in_sync ? "ok" : "warn",
        ),
      );
      const patch = PATCH_INFO[profile.patch_code] || ["neutral", profile.patch_code || "патч"];
      summary.append(badge(`патч: ${patch[1]}`, patch[0]));
    }

    const body = $("dsh-profile");
    clear(body);
    const wrap = h("div", "profile-body");
    const status = h("div", "profile-status");
    status.append(
      statusNode(profile.deployed ? "живой профиль развёрнут" : "живой профиль не развёрнут", profile.deployed ? "ok" : "err"),
      statusNode(profile.in_sync ? "живой профиль совпадает с шаблоном" : "живой профиль отличается от шаблона", profile.in_sync ? "ok" : "warn"),
    );
    wrap.append(status);

    const patch = PATCH_INFO[profile.patch_code] || ["neutral", profile.patch_code || "неизвестно"];
    wrap.append(
      factsGrid([
        { label: "Живой профиль", value: codePath(profile.live_path) },
        { label: "Шаблон профиля", value: codePath(profile.template_path) },
        {
          label: "Патч",
          value: stack(
            badge(patch[1], patch[0]),
            h("span", "cell-sub", `состояние файла: ${profile.patch_state || "—"}`),
          ),
        },
        {
          label: "Пакеты и бандлы",
          value: `${(profile.dependencies || []).length} пакетов · ${(profile.bundles || []).length} бандлов`,
        },
      ]),
    );
    if (!profile.deployed) {
      wrap.append(
        hint(
          "Живой профиль DSH не развёрнут. Его собирает команда profile sync (или sync целиком); вручную файлы в доме DSH не правятся.",
          "err",
        ),
      );
    } else if (!profile.in_sync) {
      wrap.append(
        hint(
          "Живой профиль и шаблон расходятся. После ручных правок в DSH используйте profile import; чтобы применить шаблон — render или sync. Перед render сохраняется .bak живого патча.",
          "warn",
        ),
      );
    }
    body.append(wrap);

    const plugins = clear($("dsh-plugins"));
    const deps = profile.dependencies || [];
    if (!deps.length) {
      plugins.append(emptyBlock("Пакетов нет", "В профиле DSH не задано ни одной зависимости."));
    } else {
      const rows = deps.map((dep) => {
        const info = PROFILE_STATUS[dep.status] || ["neutral", dep.status || "неизвестно"];
        const name = nameCell(dep.name, "");
        const live = dep.live ? codePath(dep.live) : h("span", "cell-sub", "нет в живом профиле");
        const tpl = dep.template ? codePath(dep.template) : h("span", "cell-sub", "нет в шаблоне");
        const status = stack(badge(info[1], info[0]));
        return [name, live, tpl, status];
      });
      plugins.append(table(["Пакет", "Живой профиль", "Шаблон", "Статус"], rows));
    }

    const bundles = clear($("dsh-bundles"));
    const list = profile.bundles || [];
    if (!list.length) {
      bundles.append(emptyBlock("Бандлов нет", "В профиле DSH не подключено ни одного бандла."));
    } else {
      const rows = list.map((b) => {
        const info = PROFILE_STATUS[b.status] || ["neutral", b.status || "неизвестно"];
        return [nameCell(b.name, ""), badge(info[1], info[0])];
      });
      bundles.append(table(["Бандл", "Статус"], rows));
    }
  }

  function renderMcp(agent) {
    const targets = agent.mcp || [];
    const body = $("dsh-mcp");
    if ($("dsh-mcp-summary")) {
      $("dsh-mcp-summary").textContent = `${targets.length} ${plural(targets.length, "сервер", "сервера", "серверов")} из живого профиля`;
    }
    syncAllButton($("mcp-check-all"), "mcp", agent.id || "dsh", targets);
    clear(body);
    if (!targets.length) {
      body.append(
        emptyBlock(
          "MCP-серверов нет",
          "В живом профиле DSH не подключено ни одного MCP-сервера. MCP — это привязка к DSH; сами бинарники остаются в разделе «Общее».",
        ),
      );
      return;
    }
    const agentId = agent.id || "dsh";
    const rows = targets.map((target) => {
      const name = nameCell(target.name || target.id, target.id && target.id !== target.name ? `id: ${target.id}` : "");
      const command = stack(
        target.command ? codePath(target.command) : h("span", "cell-sub", "команда не задана"),
        target.args_count ? h("span", "cell-sub", `аргументов: ${target.args_count}`) : null,
      );
      const source = stack(badge("живой профиль DSH", "dsh"));
      const check = checkCell("mcp", agentId, target.id, target.name || target.id, "не проверялся", "neutral");
      return [name, command, source, check];
    });
    body.append(table(["Сервер", "Команда", "Источник", "Проверка"], rows));
  }

  function renderSkills(agent) {
    const skills = agent.skills || {};
    const body = $("dsh-skills");
    const summary = clearMeta("dsh-skills-summary");
    if (summary) {
      summary.append(badge(linkInfo(skills.state)[1], linkInfo(skills.state)[0]));
      const count = document.createElement("span");
      count.textContent = `${skills.count || 0} ${plural(skills.count || 0, "скилл", "скилла", "скиллов")}`;
      summary.append(count);
    }
    const search = $("skill-search");
    if (search && search.value !== state.skillQuery) search.value = state.skillQuery;

    clear(body);
    const infoBox = h("div", "skill-groups");
    const info = h("div", "hint");
    info.append(
      document.createTextNode("Каталог: "),
      codePath(skills.path),
      document.createElement("br"),
      document.createTextNode("Ссылка в доме DSH: "),
      codePath(skills.live_path),
    );
    infoBox.append(info);
    if (skills.error) {
      infoBox.append(hint(`Не удалось прочитать каталог скиллов: ${skills.error}`, "err"));
    }
    if (!goodLink(skills.state)) {
      infoBox.append(
        hint(
          `Ссылка из дома DSH на каталог скиллов не в порядке: ${linkInfo(skills.state)[1]}. Скиллы подключаются в DSH через симлинк skills; его пересобирает sync.`,
          "warn",
        ),
      );
    }

    const items = skills.items || [];
    const query = state.skillQuery.trim().toLowerCase();
    const filtered = items.filter((item) => {
      if (!query) return true;
      return `${item.name || ""} ${item.group || ""}`.toLowerCase().includes(query);
    });
    const visibleCount = $("skill-visible-count");
    if (visibleCount) {
      visibleCount.textContent = query
        ? `Показано ${filtered.length} из ${items.length} по запросу`
        : `Всего ${items.length} ${plural(items.length, "скилл", "скилла", "скиллов")}`;
    }

    if (!items.length) {
      infoBox.append(
        emptyBlock(
          "Скиллов нет",
          skills.error
            ? "Каталог скиллов недоступен. Проверьте путь и права доступа."
            : "В каталоге скиллов нет ни одной папки с SKILL.md.",
        ),
      );
    } else if (!filtered.length) {
      infoBox.append(
        emptyBlock("Ничего не найдено", "Среди скиллов нет подходящих по имени или группе."),
      );
    } else {
      const groups = new Map();
      filtered.forEach((item) => {
        const group = item.group || "Без группы";
        if (!groups.has(group)) groups.set(group, []);
        groups.get(group).push(item);
      });
      Array.from(groups.keys())
        .sort((a, b) => a.localeCompare(b, "ru"))
        .forEach((group) => {
          const list = groups.get(group);
          const section = h("section", "skill-group");
          const title = h("h3", "skill-group-title");
          title.append(
            h("span", null, group),
            h(
              "span",
              "skill-group-count",
              `${list.length} ${plural(list.length, "скилл", "скилла", "скиллов")}`,
            ),
          );
          section.append(title);
          const ul = h("ul", "chip-grid");
          list
            .slice()
            .sort((a, b) => String(a.name || "").localeCompare(String(b.name || ""), "ru"))
            .forEach((item) => {
              const li = h("li", "skill-chip", item.name || "—");
              if (item.path) li.title = item.path;
              ul.append(li);
            });
          section.append(ul);
          infoBox.append(section);
        });
    }
    body.append(infoBox);
  }

  function renderAgents(agent) {
    const file = agent.agents_file || {};
    const body = $("dsh-agents");
    const summary = clearMeta("dsh-agents-summary");
    const info = linkInfo(file.state);
    if (summary) summary.append(badge(info[1], info[0]));
    clear(body);
    const wrap = h("div", "padded");
    wrap.append(
      factsGrid([
        { label: "Общий файл инструкций", value: codePath(file.path) },
        { label: "Ссылка в доме DSH", value: codePath(file.live_path) },
        {
          label: "Состояние ссылки",
          value: badge(info[1], info[0]),
        },
        {
          label: "Файл",
          value: file.exists
            ? `${file.size} ${plural(file.size, "байт", "байта", "байт")}`
            : "не найден",
        },
      ]),
    );
    if (!goodLink(file.state)) {
      wrap.append(
        hint(
          "Ссылка AGENTS.md в доме DSH отсутствует или сломана. Это часть инструкций DSH; ссылку пересобирает agent-core sync.",
          "warn",
        ),
      );
    }
    body.append(wrap);
  }

  function renderDshToolChecks(agent) {
    const targets = agent.tool_checks || [];
    const body = $("dsh-tool-checks");
    clear(body);
    if (!targets.length) {
      body.append(
        emptyBlock(
          "Нет проверок инструментов",
          "В профиле DSH не задано ни одной активной проверки инструментов. MCP и LSP проверяются в своих разделах.",
        ),
      );
      return;
    }
    const agentId = agent.id || "dsh";
    const rows = targets.map((target) => {
      const check = checkCell(
        "agent_tool",
        agentId,
        target.id,
        target.name || target.id,
        "не проверялся",
        "neutral",
      );
      return [
        nameCell(target.name || target.id, target.id && target.id !== target.name ? `id: ${target.id}` : ""),
        stack(badge("инструмент DSH", "dsh"), h("span", "cell-sub", "ручная проверка доступности")),
        check,
      ];
    });
    body.append(table(["Проверка", "Область", "Результат"], rows));
  }

  function renderHome(agent) {
    const home = agent.home || {};
    const body = $("dsh-home");
    const summary = clearMeta("dsh-home-summary");
    if (summary) {
      summary.append(badge(home.exists ? "дом создан" : "дом не найден", home.exists ? "ok" : "warn"));
    }
    clear(body);
    const wrap = h("div", "padded");
    wrap.append(
      factsGrid([
        { label: "Путь DSH_HOME", value: codePath(home.path) },
        {
          label: "Состояние",
          value: badge(home.exists ? "создан" : "не найден", home.exists ? "ok" : "warn"),
        },
        {
          label: "Сессии",
          value: `${home.sessions || 0} ${plural(home.sessions || 0, "сессия", "сессии", "сессий")}`,
        },
        {
          label: "Хранилища",
          value: `${home.storages || 0} ${plural(home.storages || 0, "хранилище", "хранилища", "хранилищ")}`,
        },
        {
          label: "Вложения",
          value: `${home.attachments || 0} ${plural(home.attachments || 0, "вложение", "вложения", "вложений")}`,
        },
      ]),
    );
    if (!home.exists) {
      wrap.append(
        hint("Дом DSH ещё не создан. Его создаёт запуск DSH или agent-core sync.", "warn"),
      );
    }
    body.append(wrap);
  }

  /* ---------- System ---------- */

  function planStateInfo(stateValue) {
    const key = String(stateValue || "").toUpperCase();
    return PLAN_STATE[key] || ["neutral", stateValue || "неизвестно"];
  }

  function auditStateInfo(stateValue) {
    const key = String(stateValue || "").toUpperCase();
    return AUDIT_STATE[key] || ["neutral", stateValue || "неизвестно"];
  }

  function renderSystem() {
    const ov = state.overview;
    if (!ov) return;
    const core = ov.core || {};
    const binary = core.binary || {};
    const summary = core.summary || {};
    const lock = core.lock || {};

    const binBody = clear($("core-binary"));
    binBody.append(
      factsGrid(
        [
          { label: "Версия", value: binary.version || "—" },
          {
            label: "Сборка",
            value: [binary.commit, binary.date].filter(Boolean).join(" · ") || "—",
          },
          { label: "Go", value: binary.go || "—" },
          { label: "Путь к бинарнику", value: codePath(binary.path) },
          { label: "Режим", value: core.mode || "—" },
          { label: "Корень", value: codePath(ov.root) },
        ],
        3,
      ),
    );

    const compSummary = clearMeta("components-summary");
    if (compSummary) {
      const ok = summary.ok || 0;
      const drift = summary.drift || 0;
      const missing = summary.missing || 0;
      compSummary.append(
        badge(`ок ${ok}`, ok ? "ok" : "neutral"),
        badge(`расходится ${drift}`, drift ? "warn" : "neutral"),
        badge(`нет ${missing}`, missing ? "err" : "neutral"),
      );
      if (summary.changes) compSummary.append(badge(`изменений ${summary.changes}`, "warn"));
    }

    const compBody = clear($("core-components"));
    const components = core.components || [];
    if (!components.length) {
      compBody.append(emptyBlock("Компонентов нет", "Сверка не вернула ни одной строки: проверьте рабочую конфигурацию."));
    } else {
      const rows = components.map((item) => {
        const info = planStateInfo(item.state);
        const name = nameCell(item.component || "—", item.type || "");
        const want = item.want ? codePath(item.want) : "—";
        const have = item.have ? codePath(item.have) : "—";
        const status = stack(
          badge(info[1], info[0]),
          item.action ? h("span", "cell-sub", `действие: ${item.action}`) : null,
        );
        return [name, want, have, status];
      });
      compBody.append(table(["Компонент", "Ожидается", "На самом деле", "Статус"], rows));
    }

    const lockSummary = clearMeta("lock-summary");
    if (lockSummary) {
      if (!lock.present) {
        lockSummary.append(badge("не создан", "warn"));
      } else if (lock.drift) {
        lockSummary.append(badge(`дрейф ${lock.drift}`, "err"));
      } else {
        lockSummary.append(badge("без дрейфа", "ok"));
      }
    }

    const lockBody = clear($("core-lock"));
    if (!lock.present) {
      lockBody.append(
        emptyBlock(
          "Lock не создан",
          lock.error
            ? `Файл lock отсутствует или не читается: ${lock.error}. Зафиксируйте снимок командой agent-core lock.`
            : "Снимок версий и отпечатков ещё не зафиксирован. Его создаёт команда agent-core lock.",
        ),
      );
    } else {
      const pad = h("div", "padded");
      pad.append(
        factsGrid([
          { label: "Создан", value: formatTime(lock.generated) },
          { label: "Инструментов в снимке", value: String(lock.tools || 0) },
          { label: "Файлов профиля", value: String(lock.profile_files || 0) },
          {
            label: "Дрейф",
            value: lock.error
              ? hint(`Ошибка сверки: ${lock.error}`, "err")
              : badge(lock.drift ? `расхождений ${lock.drift}` : "нет", lock.drift ? "err" : "ok"),
          },
        ]),
      );
      lockBody.append(pad);
      const audit = lock.audit || [];
      if (audit.length) {
        const rows = audit.map((row) => {
          const info = auditStateInfo(row.state);
          const name = nameCell(row.name || "—", row.note && row.note !== row.name ? row.note : "");
          return [
            name,
            row.lock ? codePath(row.lock) : "—",
            row.disk ? codePath(row.disk) : "—",
            badge(info[1], info[0]),
          ];
        });
        lockBody.append(table(["Что проверялось", "В lock", "На диске", "Статус"], rows));
      } else {
        lockBody.append(hint("В lock нет записей аудита: снимок пуст.", "warn"));
      }
    }

    const pathRows = clear($("core-paths"));
    const paths = core.paths || {};
    const rows = PATH_ROWS.filter(([key]) => paths[key]).map(([key, label]) => [
      h("span", null, label),
      codePath(paths[key]),
    ]);
    if (!rows.length) {
      pathRows.append(emptyBlock("Пути не заданы", "Раскладка XDG не вернула ни одного пути."));
    } else {
      pathRows.append(table(["Что", "Где"], rows));
    }
    const pathsSummary = $("paths-summary");
    if (pathsSummary) {
      pathsSummary.textContent = `${rows.length} ${plural(rows.length, "путь", "пути", "путей")}`;
    }
  }

  /* ---------- Meta, health, flags ---------- */

  function updateMeta() {
    const ov = state.overview;
    if (!ov) return;
    const when = formatTime(ov.generated_at);
    if ($("meta-updated")) $("meta-updated").textContent = `обновлено ${when}`;
    if ($("footer-updated")) $("footer-updated").textContent = `Данные на ${when}`;
  }

  function updateHealth() {
    const pill = $("health-pill");
    if (!pill) return;
    pill.className = "health-pill";
    if (state.loading && !state.overview) {
      pill.classList.add("is-loading");
      pill.textContent = "Загрузка…";
      pill.title = "Загрузка данных";
      return;
    }
    if (!state.overview) {
      pill.classList.add("is-err");
      pill.textContent = "Нет данных";
      pill.title = "Данные не загружены";
      return;
    }
    if (state.loadError) {
      pill.classList.add("is-err");
      pill.textContent = "Нет свежих данных";
      pill.title = "Не удалось обновить данные";
      return;
    }
    const total = allIssues().length;
    if (total) {
      pill.classList.add("is-warn");
      pill.textContent = `${total} ${plural(total, "замечание", "замечания", "замечаний")}`;
      pill.title = "Открыть список замечаний";
      return;
    }
    pill.classList.add("is-ok");
    pill.textContent = "Расхождений нет";
    pill.title = "Открыть обзор";
  }

  function setFlag(tab, count) {
    const el = document.querySelector(`[data-flag-for="${tab}"]`);
    if (!el) return;
    if (count > 0) {
      el.textContent = String(count);
      el.hidden = false;
      el.setAttribute("aria-hidden", "true");
      el.title = `Требует внимания: ${count}`;
    } else {
      el.textContent = "";
      el.hidden = true;
      el.removeAttribute("title");
    }
  }

  function updateFlags() {
    const ov = state.overview;
    if (!ov) {
      ["overview", "general", "dsh", "system"].forEach((tab) => setFlag(tab, 0));
      return;
    }
    const derived = derivedIssues();
    const failed = failedChecks();
    const count = (tab) =>
      derived.filter((issue) => issue.tab === tab).length +
      failed.filter((item) => {
        if (item.kind === "mcp" || item.kind === "agent_tool") return tab === "dsh";
        return tab === "general";
      }).length;
    const general = count("general");
    const dsh = count("dsh");
    const system = count("system");
    setFlag("overview", 0);
    setFlag("general", general);
    setFlag("dsh", dsh);
    setFlag("system", system);
  }

  /* ---------- Orchestration ---------- */

  function renderAll() {
    if (!state.overview) return;
    renderOverview();
    renderTools();
    renderLsp();
    renderFormatters();
    renderDsh();
    renderSystem();
    updateMeta();
    updateFlags();
    updateHealth();
  }

  function initToolbar() {
    const search = $("tool-search");
    if (search) {
      search.addEventListener("input", () => {
        state.toolQuery = search.value || "";
        renderTools();
      });
    }
    const filters = $("tool-filters");
    if (filters) {
      filters.addEventListener("click", (event) => {
        const btn = event.target.closest("[data-tool-filter]");
        if (!btn || !filters.contains(btn)) return;
        state.toolFilter = btn.dataset.toolFilter || "all";
        renderTools();
      });
    }
    const skillSearch = $("skill-search");
    if (skillSearch) {
      skillSearch.addEventListener("input", () => {
        state.skillQuery = skillSearch.value || "";
        const agent = getDshAgent();
        if (agent) renderSkills(agent);
      });
    }
  }

  function initActions() {
    document.addEventListener("click", (event) => {
      const checkBtn = event.target.closest("[data-check-kind]");
      if (checkBtn && !checkBtn.disabled) {
        handleCheckClick(checkBtn);
        return;
      }
      const gotoBtn = event.target.closest("[data-goto-tab]");
      if (gotoBtn) {
        if (gotoBtn.tagName === "A") event.preventDefault();
        const tab = gotoBtn.dataset.gotoTab;
        if (!TABS[tab]) return;
        setTab(tab, {});
        const section = gotoBtn.dataset.gotoSection;
        const panel = $(TABS[tab].panel);
        if (panel) panel.focus({ preventScroll: true });
        if (section) {
          window.requestAnimationFrame(() => scrollToSection(section));
        } else {
          window.scrollTo({ top: 0, behavior: prefersReducedMotion() ? "auto" : "smooth" });
        }
      }
    });

    const health = $("health-pill");
    if (health) {
      health.addEventListener("click", () => {
        setTab("overview", {});
        const hasIssues = allIssues().length > 0;
        window.requestAnimationFrame(() => {
          if (hasIssues) {
            scrollToSection("issues-title");
          } else {
            window.scrollTo({ top: 0, behavior: prefersReducedMotion() ? "auto" : "smooth" });
          }
        });
      });
    }

    const refresh = $("refresh");
    if (refresh) {
      refresh.addEventListener("click", () => loadOverview(true));
    }
    const theme = $("theme-toggle");
    if (theme) {
      theme.addEventListener("click", () => {
        const current = document.documentElement.dataset.theme === "light" ? "light" : "dark";
        applyTheme(current === "dark" ? "light" : "dark", true);
      });
    }
  }

  function initLiveRegion() {
    liveRegion = h("div", "visually-hidden");
    liveRegion.id = "sr-status";
    liveRegion.setAttribute("role", "status");
    liveRegion.setAttribute("aria-live", "polite");
    liveRegion.setAttribute("aria-atomic", "true");
    document.body.append(liveRegion);
  }

  function init() {
    initTheme();
    initLiveRegion();
    initTabs();
    window.addEventListener("hashchange", handleHashChange);
    initToolbar();
    initActions();
    const hashTab = tabFromHash();
    if (hashTab) setTab(hashTab, { updateHash: false });
    else setTab("overview", { updateHash: false });
    loadOverview(false);
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})();
