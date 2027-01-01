/* agent-core web UI — локальная панель состояния. Без внешних зависимостей. */
(() => {
  "use strict";

  const $ = (id) => document.getElementById(id);
  const THEME_KEY = "agent-core-theme";

  const TABS = ["overview", "general", "dsh", "system"];
  const TAB_HEADINGS = {
    overview: {
      kicker: "agent-core / состояние",
      title: "Обзор",
      subtitle: "Коротко о том, что установлено, что подключено и где искать расхождения.",
      crumb: "Обзор"
    },
    general: {
      kicker: "agent-core / общее",
      title: "Общее",
      subtitle: "Инструменты, сервисы, LSP, форматтеры, скиллы и правила, которые не привязаны к конкретному агенту.",
      crumb: "Общее"
    },
    dsh: {
      kicker: "agent-core / агенты / dsh",
      title: "DeepSeek Harness",
      subtitle: "Только внутренности DSH: профиль, плагины, MCP-подключения, проверки и дом.",
      crumb: "DSH"
    },
    system: {
      kicker: "agent-core / платформа",
      title: "Система",
      subtitle: "Сам agent-core: бинарник, компоненты, lock-файл и раскладка путей.",
      crumb: "Система"
    }
  };

  const PATCH_STATES = {
    missing: { text: "отсутствует", tone: "err" },
    same: { text: "совпадает с шаблоном", tone: "ok" },
    stale: { text: "устарел", tone: "warn" },
    foreign: { text: "изменён вне шаблона", tone: "warn" }
  };

  const DEP_STATUS = {
    ok: { text: "совпадает", tone: "ok" },
    missing_in_live: { text: "нет в профиле", tone: "err" },
    extra_in_live: { text: "только в профиле", tone: "warn" },
    version_drift: { text: "версии разные", tone: "warn" }
  };

  const LINK_STATES = {
    linked: { text: "подключено", tone: "ok" },
    inline: { text: "рядом с DSH", tone: "ok" },
    missing: { text: "ссылка не создана", tone: "warn" },
    broken: { text: "ссылка сломана", tone: "err" },
    "not-a-link": { text: "на месте ссылки файл", tone: "warn" },
    unreadable: { text: "ссылка не читается", tone: "err" }
  };

  const PATH_ROWS = [
    ["config", "Конфиг"],
    ["data", "Данные"],
    ["state", "Состояние"],
    ["cache", "Кэш"],
    ["dsh_home", "Дом DSH"],
    ["manifest", "Манифест инструментов"],
    ["lock", "Lock-файл"],
    ["profile", "Профиль DSH"],
    ["template_manifest", "Шаблон package.json"],
    ["template_patch", "Шаблон патча"],
    ["live_manifest", "Живой package.json"],
    ["live_patch", "Живой патч"],
    ["env_file", "Файл окружения"],
    ["skills_dir", "Каталог скиллов"],
    ["live_skills", "Скиллы в DSH"],
    ["agents_file", "AGENTS.md"],
    ["live_agents", "AGENTS.md в DSH"]
  ];

  const state = {
    overview: null,
    tab: "overview",
    loading: false,
    error: "",
    theme: "light",
    checks: new Map(),
    tools: { filter: "all", query: "" },
    lsp: { query: "" },
    formatters: { query: "" },
    skills: { query: "" }
  };

  let toastTimer = null;

  function esc(value) {
    return String(value ?? "").replace(/[&<>"']/g, (ch) => ({
      "&": "&amp;",
      "<": "&lt;",
      ">": "&gt;",
      '"': "&quot;",
      "'": "&#39;"
    }[ch]));
  }

  function pathHtml(value) {
    return esc(value).replace(/\//g, "/<wbr>");
  }

  function plural(n, one, few, many) {
    const abs = Math.abs(n) % 100;
    const last = abs % 10;
    if (abs >= 11 && abs <= 19) return many;
    if (last === 1) return one;
    if (last >= 2 && last <= 4) return few;
    return many;
  }

  function formatDuration(ms) {
    if (typeof ms !== "number" || !Number.isFinite(ms)) return "";
    if (ms < 1000) return `${Math.round(ms)} мс`;
    return `${(ms / 1000).toFixed(1).replace(".", ",")} с`;
  }

  function formatBytes(size) {
    if (typeof size !== "number" || !Number.isFinite(size)) return "—";
    if (size < 1024) return `${size} Б`;
    return `${(size / 1024).toFixed(1).replace(".", ",")} КБ`;
  }

  function formatTime(iso) {
    if (!iso) return "—";
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) return "—";
    return date.toLocaleTimeString("ru-RU", { hour: "2-digit", minute: "2-digit" });
  }

  function formatDateTime(iso) {
    if (!iso) return "—";
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) return "—";
    return date.toLocaleString("ru-RU", {
      day: "numeric",
      month: "long",
      year: "numeric",
      hour: "2-digit",
      minute: "2-digit"
    });
  }

  function truncate(text, max) {
    const value = String(text ?? "");
    return value.length > max ? `${value.slice(0, max - 1)}…` : value;
  }

  function linkInfo(stateName) {
    return LINK_STATES[stateName] || { text: stateName || "неизвестно", tone: "warn" };
  }

  function statusBadge(text, tone, extraClass = "") {
    return `<span class="status status-${tone}${extraClass ? ` ${extraClass}` : ""}">${esc(text)}</span>`;
  }

  function originFrom(manager, exists = true) {
    const value = String(manager || "");
    if (!value) {
      return exists ? { name: "система", cls: "origin-system", detail: "PATH" } : null;
    }
    switch (value) {
      case "agent":
      case "npm":
      case "uv":
      case "link":
        return { name: "agent-core", cls: "origin-agent", detail: `манифест · ${value}` };
      case "nix-profile":
        return { name: "система", cls: "origin-system", detail: "Nix profile" };
      case "nix-system":
      case "nix":
        return { name: "система", cls: "origin-system", detail: "Nix (система)" };
      case "user":
        return { name: "система", cls: "origin-system", detail: "пользовательский путь" };
      case "path":
        return { name: "система", cls: "origin-system", detail: "PATH" };
      default:
        return { name: "система", cls: "origin-system", detail: value };
    }
  }

  function originHTML(manager, exists = true) {
    const info = originFrom(manager, exists);
    if (!info) return `<span class="cell-path">—</span>`;
    return `<span class="origin ${info.cls}">${esc(info.name)}</span><div class="origin-detail">${esc(info.detail)}</div>`;
  }

  function toolOrigin(tool) {
    const manager = tool.manager || "";
    if (["agent", "npm", "uv", "link"].includes(manager)) return "agent";
    return "system";
  }

  function emptyBlock(text) {
    return `<div class="empty">${esc(text)}</div>`;
  }

  function readJSON(response) {
    return response.json().catch(() => ({})).then((data) => {
      if (!response.ok) {
        throw new Error(data.error || `HTTP ${response.status}`);
      }
      return data;
    });
  }

  /* ───────────── Тема и уведомления ───────────── */

  function applyTheme(theme, persist) {
    const value = theme === "dark" ? "dark" : "light";
    state.theme = value;
    document.documentElement.dataset.theme = value;
    const isDark = value === "dark";
    const label = $("theme-label");
    const icon = $("theme-icon");
    const button = $("theme-toggle");
    if (label) label.textContent = isDark ? "Светлая тема" : "Тёмная тема";
    if (icon) icon.textContent = isDark ? "☀" : "☾";
    if (button) {
      button.setAttribute(
        "aria-label",
        isDark ? "Включить светлую тему" : "Включить тёмную тему"
      );
    }
    if (persist) {
      try {
        localStorage.setItem(THEME_KEY, value);
      } catch {
        /* localStorage may be unavailable */
      }
    }
  }

  function initTheme() {
    let stored = "";
    try {
      stored = localStorage.getItem(THEME_KEY) || "";
    } catch {
      stored = "";
    }
    if (stored === "dark" || stored === "light") {
      applyTheme(stored, false);
      return;
    }
    const prefersDark =
      window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches;
    applyTheme(prefersDark ? "dark" : "light", false);
  }

  function showToast(message) {
    const node = $("toast");
    if (!node) return;
    node.textContent = message;
    node.classList.add("is-visible");
    window.clearTimeout(toastTimer);
    toastTimer = window.setTimeout(() => node.classList.remove("is-visible"), 3200);
  }

  /* ───────────── Навигация ───────────── */

  function tabFromHash() {
    const raw = (window.location.hash || "").replace(/^#/, "");
    return TABS.includes(raw) ? raw : "overview";
  }

  function activateTab(tab, options = {}) {
    const name = TABS.includes(tab) ? tab : "overview";
    state.tab = name;
    const heading = TAB_HEADINGS[name];

    document.querySelectorAll('[role="tab"]').forEach((button) => {
      const active = button.dataset.tab === name;
      button.setAttribute("aria-selected", active ? "true" : "false");
      button.tabIndex = active ? 0 : -1;
    });
    document.querySelectorAll('[role="tabpanel"]').forEach((panel) => {
      panel.hidden = panel.id !== `panel-${name}`;
    });

    const kicker = $("page-kicker");
    const title = $("page-title");
    const subtitle = $("page-subtitle");
    const crumb = $("crumb-current");
    if (kicker) kicker.textContent = heading.kicker;
    if (title) title.textContent = heading.title;
    if (subtitle) subtitle.textContent = heading.subtitle;
    if (crumb) crumb.textContent = heading.crumb;
    document.title = `${heading.title} — agent-core`;

    if (options.scroll !== false) {
      window.scrollTo(0, 0);
    }
  }

  function goTab(tab) {
    const name = TABS.includes(tab) ? tab : "overview";
    if (window.location.hash !== `#${name}`) {
      window.location.hash = name;
    }
    activateTab(name);
  }

  function scrollToAnchor(anchor) {
    if (!anchor) return;
    const node = document.getElementById(anchor);
    if (!node) return;
    window.requestAnimationFrame(() => {
      node.scrollIntoView({ block: "start", behavior: "auto" });
    });
  }

  /* ───────────── Проверки ───────────── */

  function checkKey(kind, agent, id) {
    return `${kind}|${agent || ""}|${id || ""}`;
  }

  function targetsFor(kind, agent) {
    const overview = state.overview;
    if (!overview) return [];
    if (kind === "lsp") {
      return ((overview.global && overview.global.lsp) || []).map((item) => ({
        id: item.id,
        name: item.name
      }));
    }
    if (kind === "service") {
      return ((overview.global && overview.global.services) || []).map((item) => ({
        id: item.id,
        name: item.name
      }));
    }
    const tab = (overview.agents || []).find((item) => item.id === agent);
    if (!tab) return [];
    if (kind === "mcp") {
      return (tab.mcp || []).map((item) => ({ id: item.id, name: item.name }));
    }
    if (kind === "agent_tool") {
      return (tab.tool_checks || []).map((item) => ({ id: item.id, name: item.name }));
    }
    if (kind === "tool") {
      return [{ id: "tesseract", name: "tesseract" }];
    }
    return [];
  }

  function checkResultHTML(result) {
    if (!result) return "";
    if (result.status === "running") {
      return `<span class="check-result">проверяю…</span>`;
    }
    if (result.status === "ok") {
      const detail = result.detail ? ` · ${esc(truncate(result.detail, 80))}` : "";
      const duration = result.duration_ms ? ` · ${formatDuration(result.duration_ms)}` : "";
      return `<span class="check-result is-ok">готово${detail}${duration}</span>`;
    }
    const title = result.error ? ` title="${esc(result.error)}"` : "";
    const label = result.status === "timeout" ? "таймаут" : "ошибка";
    const reason = result.error ? `: ${esc(truncate(result.error, 70))}` : "";
    return `<span class="check-result is-err"${title}>${label}${reason}</span>`;
  }

  function checkControls(kind, agent, id, name) {
    const key = checkKey(kind, agent, id);
    const result = state.checks.get(key);
    const running = result && result.status === "running";
    const attrs = [
      'class="button button-quiet button-small"',
      'type="button"',
      `data-check-kind="${esc(kind)}"`,
      `data-check-agent="${esc(agent || "")}"`,
      `data-check-id="${esc(id || "")}"`,
      `data-check-name="${esc(name || id || "")}"`
    ];
    if (running) attrs.push("disabled");
    return `<span class="check-cell">${checkResultHTML(result)}<button ${attrs.join(
      " "
    )}>${running ? "Проверяю…" : "Проверить"}</button></span>`;
  }

  function updateAllCheckButtons() {
    document.querySelectorAll('[data-check-all="1"]').forEach((button) => {
      const kind = button.dataset.checkKind || "";
      const agent = button.dataset.checkAgent || "";
      const running = [...state.checks.values()].some(
        (result) => result.kind === kind && (result.agent || "") === agent && result.status === "running"
      );
      const label = button.dataset.defaultLabel || button.textContent.trim();
      if (!button.dataset.defaultLabel) button.dataset.defaultLabel = label;
      button.disabled = running;
      button.textContent = running ? "Проверяю…" : label;
    });
  }

  async function runCheck(kind, agent, id, all) {
    if (!state.overview) return;
    const targets = all
      ? targetsFor(kind, agent)
      : [{ id, name: "" }].filter((item) => item.id || kind === "agent_tool" || kind === "tool");
    if (all && targets.length === 0) {
      showToast("В этом разделе нечего проверять");
      return;
    }
    if (!all && targets.length === 0) return;

    const targetKeys = targets.map((target) => checkKey(kind, agent, target.id));
    targets.forEach((target) => {
      const key = checkKey(kind, agent, target.id);
      state.checks.set(key, {
        kind,
        agent: agent || "",
        id: target.id || "",
        name: target.name || target.id || "",
        status: "running"
      });
    });
    renderAll();

    const body = { kind };
    if (agent) body.agent = agent;
    if (all) {
      body.all = true;
    } else {
      body.id = id;
    }

    try {
      const response = await fetch("/api/check", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body)
      });
      const data = await readJSON(response);
      const seen = new Set();
      for (const result of data.results || []) {
        const resultKind = result.kind || kind;
        const resultAgent = result.kind === "mcp" || result.kind === "agent_tool" ? agent : (result.kind === "lsp" ? agent : "");
        const resultId = result.id || id || "";
        const key = checkKey(resultKind, resultAgent, resultId);
        const target = targets.find((item) => item.id === resultId);
        state.checks.set(key, {
          ...result,
          kind: resultKind,
          agent: resultAgent,
          id: resultId,
          name: result.name || (target && target.name) || resultId
        });
        seen.add(key);
      }

      if (all) {
        targets.forEach((target) => {
          const key = checkKey(kind, agent, target.id);
          if (!seen.has(key)) {
            state.checks.set(key, {
              kind,
              agent: agent || "",
              id: target.id,
              name: target.name || target.id,
              status: "failed",
              error: "проверка не вернула результат"
            });
          }
        });
      } else if (!seen.has(targetKeys[0])) {
        throw new Error("проверка не вернула результат");
      }

      const okCount = data.ok ?? 0;
      const failedCount = data.failed ?? 0;
      if (all) {
        showToast(`Проверено: ${okCount} ${plural(okCount, "успешно", "успешно", "успешно")}${failedCount ? `, ${failedCount} ${plural(failedCount, "ошибка", "ошибки", "ошибок")}` : ""}`);
      } else {
        const result = state.checks.get(targetKeys[0]);
        if (result && result.status === "ok") showToast("Проверка пройдена");
        else showToast("Проверка не прошла");
      }
    } catch (error) {
      const message = error && error.message ? error.message : String(error);
      targets.forEach((target) => {
        const key = checkKey(kind, agent, target.id);
        state.checks.set(key, {
          kind,
          agent: agent || "",
          id: target.id || "",
          name: target.name || target.id || "",
          status: "failed",
          error: message
        });
      });
      showToast("Не удалось выполнить проверку");
    } finally {
      renderAll();
    }
  }

  /* ───────────── Issues и индикаторы ───────────── */

  function collectIssues(overview) {
    const issues = [];
    const add = (tone, section, anchor, text) => {
      issues.push({ tone, section, anchor: anchor || "", text });
    };

    for (const warning of overview.warnings || []) {
      add("warn", "system", "", String(warning));
    }

    const core = overview.core || {};
    const components = core.components || [];
    for (const component of components) {
      if (!component.state || component.state === "ok") continue;
      const question = component.state === "MISSING" ? "err" : "warn";
      const label = component.state === "MISSING" ? "не найдено" : "расхождение";
      const suffix = component.type ? ` (${component.type})` : "";
      add(
        question,
        "system",
        "",
        `Компонент «${component.component}»${suffix}: ${label}`
      );
    }

    const global = overview.global || {};
    const tools = global.tools || [];
    for (const tool of tools) {
      if (!tool.exists) {
        add("err", "general", "sec-tools", `Не найден инструмент «${tool.name}»`);
      }
    }

    const lsp = global.lsp || [];
    for (const server of lsp) {
      if (!server.available) {
        add("err", "general", "sec-lsp", `LSP-сервер «${server.name}» не найден в PATH`);
      }
    }

    const formatters = global.formatters || [];
    for (const formatter of formatters) {
      if (!formatter.exists) {
        add(
          "warn",
          "general",
          "sec-formatters",
          `Форматтер «${formatter.name}» не найден`
        );
      }
    }

    const skills = global.skills || {};
    const skillsLink = linkInfo(skills.state);
    if (skills.state && !["linked", "inline"].includes(skills.state)) {
      add(
        skillsLink.tone === "err" ? "err" : "warn",
        "general",
        "sec-skills",
        `Скиллы: ${skillsLink.text}`
      );
    }
    if (skills.error) {
      add("warn", "general", "sec-skills", `Скиллы: ${truncate(skills.error, 160)}`);
    }

    const agentsFile = global.agents_file || {};
    if (!agentsFile.exists) {
      add("err", "general", "sec-agents", "AGENTS.md не найден в конфиге agent-core");
    } else if (agentsFile.state && !["linked", "inline"].includes(agentsFile.state)) {
      const info = linkInfo(agentsFile.state);
      add(
        info.tone === "err" ? "err" : "warn",
        "general",
        "sec-agents",
        `AGENTS.md: ${info.text}`
      );
    }

    const agent = (overview.agents || [])[0];
    if (agent) {
      const profile = agent.profile || {};
      if (!profile.deployed) {
        add("err", "dsh", "sec-dsh-profile", "Живой профиль не найден");
      } else if (!profile.in_sync) {
        add(
          "warn",
          "dsh",
          "sec-dsh-profile",
          "Профиль не совпадает с шаблоном"
        );
      }
      const patch = PATCH_STATES[profile.patch_code];
      if (patch && profile.patch_code === "missing") {
        add("err", "dsh", "sec-dsh-profile", "Живой патч отсутствует");
      }
    }

    const lock = core.lock || {};
    if (!lock.present) {
      add("warn", "system", "", "Lock-файл не создан — запустите agent-core lock");
    } else if (lock.error) {
      add("err", "system", "", `Lock: ${truncate(lock.error, 160)}`);
    } else if (lock.drift > 0) {
      add(
        "warn",
        "system",
        "",
        `Lock: расхождений ${lock.drift} — проверьте agent-core audit`
      );
    }

    for (const result of state.checks.values()) {
      if (result.status === "ok" || result.status === "running") continue;
      const kind = result.kind || "";
      let section = "general";
      let anchor = "";
      if (kind === "mcp") {
        section = "dsh";
        anchor = "sec-dsh-mcp";
      } else if (kind === "agent_tool") {
        section = "dsh";
        anchor = "sec-dsh-checks";
      } else if (kind === "tool") {
        section = "system";
      } else if (kind === "lsp") {
        anchor = "sec-lsp";
      } else if (kind === "service") {
        anchor = "sec-services";
      }
      const label = result.name || result.id || "проверка";
      const reason = result.error || (result.status === "timeout" ? "таймаут" : "не пройдена");
      add("err", section, anchor, `Проверка «${label}»: ${truncate(reason, 160)}`);
    }

    return issues;
  }

  function renderHealth(overview, issues) {
    const pill = $("health-pill");
    const text = $("health-text");
    if (!pill || !text) return;

    const errors = issues.filter((issue) => issue.tone === "err").length;
    const warnings = issues.filter((issue) => issue.tone === "warn").length;
    if (issues.length === 0) {
      pill.dataset.tone = "ok";
      text.textContent = "Всё сходится";
    } else if (errors > 0) {
      pill.dataset.tone = "err";
      const errorLabel = `${errors} ${plural(errors, "ошибка", "ошибки", "ошибок")}`;
      const warningLabel = warnings ? ` · ${warnings} ${plural(warnings, "замечание", "замечания", "замечаний")}` : "";
      text.textContent = `${errorLabel}${warningLabel}`;
    } else {
      pill.dataset.tone = "warn";
      text.textContent = `${warnings} ${plural(warnings, "замечание", "замечания", "замечаний")}`;
    }

    const toneFor = (tab) => {
      if (tab === "overview") return "";
      const scoped = issues.filter((issue) => issue.section === tab);
      if (scoped.length === 0) return "ok";
      return scoped.some((issue) => issue.tone === "err") ? "err" : "warn";
    };
    const tabLabels = { general: "Общее", dsh: "DSH", system: "Система" };
    for (const tab of TABS) {
      const flag = $(`flag-${tab}`);
      const button = $(`tab-${tab}`);
      const tone = toneFor(tab);
      if (flag) {
        if (tone && tone !== "ok") flag.dataset.tone = tone;
        else flag.removeAttribute("data-tone");
      }
      if (button && tab !== "overview") {
        if (tone && tone !== "ok") {
          const statusLabel = tone === "err" ? "есть ошибки" : "есть замечания";
          button.setAttribute("aria-label", `${tabLabels[tab]}, ${statusLabel}`);
          button.title = statusLabel;
        } else {
          button.removeAttribute("aria-label");
          button.removeAttribute("title");
        }
      }
    }
  }

  function sectionLabel(section) {
    if (section === "general") return "Общее";
    if (section === "dsh") return "DSH";
    if (section === "system") return "Система";
    return section || "";
  }

  function sectionButtonLabel(section) {
    if (section === "general") return "Открыть «Общее»";
    if (section === "dsh") return "Открыть DSH";
    if (section === "system") return "Открыть «Систему»";
    return "Открыть";
  }

  function renderIssues(overview, issues) {
    const container = $("overview-issues");
    if (!container) return;
    if (issues.length === 0) {
      container.innerHTML = `
        <div class="notice notice-ok">
          <div class="notice-icon" aria-hidden="true">✓</div>
          <div class="notice-body">
            <h3>Всё сходится</h3>
            <p>Активных расхождений нет: общие инструменты, DSH и платформа выглядят согласованно.</p>
          </div>
        </div>`;
      return;
    }

    const errors = issues.filter((issue) => issue.tone === "err").length;
    const warnings = issues.length - errors;
    const tone = errors ? "err" : "warn";
    const icon = errors ? "!" : "i";
    const summaryParts = [];
    if (errors) summaryParts.push(`${errors} ${plural(errors, "ошибка", "ошибки", "ошибок")}`);
    if (warnings) summaryParts.push(`${warnings} ${plural(warnings, "замечание", "замечания", "замечаний")}`);
    const visible = issues.slice(0, 6);
    const hidden = issues.length - visible.length;

    container.innerHTML = `
      <div class="notice notice-${tone}">
        <div class="notice-icon" aria-hidden="true">${icon}</div>
        <div class="notice-body">
          <h3>Требует внимания: ${esc(summaryParts.join(" · "))}</h3>
          <p>Что именно не сходится и в какой раздел перейти.</p>
          <ul class="issue-list">
            ${visible
              .map(
                (issue) => `<li>
                  <div class="issue-text"><span class="issue-section">${esc(sectionLabel(issue.section))}</span>${esc(issue.text)}</div>
                  <button class="button button-quiet button-small" type="button" data-tab-jump="${esc(issue.section)}"${issue.anchor ? ` data-anchor="${esc(issue.anchor)}"` : ""}>${esc(sectionButtonLabel(issue.section))}</button>
                </li>`
              )
              .join("")}
          </ul>
          ${hidden > 0 ? `<p class="issue-more">Ещё ${hidden} ${plural(hidden, "замечание", "замечания", "замечаний")} — откройте нужный раздел.</p>` : ""}
        </div>
      </div>`;
  }

  /* ───────────── Обзор ───────────── */

  function statRow(label, value, tone) {
    return `<div class="stat-row"><dt class="stat-label">${esc(label)}</dt><dd class="stat-value${tone ? ` ${tone}` : ""}">${esc(value)}</dd></div>`;
  }

  function renderOverview(overview) {
    const general = overview.global || {};
    const agent = (overview.agents || [])[0] || {};
    const core = overview.core || {};
    const tools = general.tools || [];
    const services = general.services || [];
    const lsp = general.lsp || [];
    const formatters = general.formatters || [];
    const skills = general.skills || {};
    const agentsFile = general.agents_file || {};
    const toolOk = tools.filter((item) => item.exists).length;
    const lspOk = lsp.filter((item) => item.available).length;
    const formattersOk = formatters.filter((item) => item.exists).length;
    const skillsInfo = linkInfo(skills.state);
    const agentsInfo = linkInfo(agentsFile.state);

    const generalStats = $("overview-general-stats");
    if (generalStats) {
      generalStats.innerHTML = [
        statRow("Инструменты", `${toolOk} из ${tools.length} на месте`, toolOk === tools.length ? "ok" : "err"),
        statRow(
          "Сервисы",
          services.length
            ? `${services.length} ${plural(services.length, "сервис", "сервиса", "сервисов")}`
            : "не настроены",
          services.length ? "" : "warn"
        ),
        statRow("LSP", `${lspOk} из ${lsp.length} доступны`, lspOk === lsp.length ? "ok" : "err"),
        statRow(
          "Форматтеры",
          `${formattersOk} из ${formatters.length} найдены`,
          formattersOk === formatters.length ? "ok" : "warn"
        ),
        statRow(
          "Скиллы",
          skills.count ? `${skills.count} · ${skillsInfo.text}` : "не найдены",
          skillsInfo.tone
        ),
        statRow(
          "AGENTS.md",
          agentsFile.exists ? agentsInfo.text : "не найден",
          agentsFile.exists ? agentsInfo.tone : "err"
        )
      ].join("");
    }

    const profile = agent.profile || {};
    const deps = profile.dependencies || [];
    const bundles = profile.bundles || [];
    const mcp = agent.mcp || [];
    const checks = agent.tool_checks || [];
    const home = agent.home || {};
    const badDeps = deps.filter((dep) => dep.status !== "ok").length;
    const badBundles = bundles.filter((bundle) => bundle.status !== "ok").length;
    const badItems = badDeps + badBundles;
    const badProfileItems =
      badItems > 0;
    const profileTone = profile.deployed ? (profile.in_sync && !badProfileItems ? "ok" : "warn") : "err";
    const dshStats = $("overview-dsh-stats");
    if (dshStats) {
      dshStats.innerHTML = [
        statRow(
          "Профиль",
          !profile.deployed ? "не найден" : profile.in_sync ? "синхронизирован" : "не совпадает с шаблоном",
          profileTone
        ),
        statRow(
          "Плагины",
          `${deps.length} ${plural(deps.length, "пакет", "пакета", "пакетов")} · ${bundles.length} ${plural(bundles.length, "бандл", "бандла", "бандлов")}${
            badItems ? ` · ${badItems} ${plural(badItems, "расхождение", "расхождения", "расхождений")}` : ""
          }`,
          badProfileItems ? "warn" : "ok"
        ),
        statRow("MCP-подключения", `${mcp.length} ${plural(mcp.length, "подключение", "подключения", "подключений")}`),
        statRow("Проверки", `${checks.length} ${plural(checks.length, "проверка", "проверки", "проверок")}`),
        statRow("Дом DSH", home.exists ? "на месте" : "не найден", home.exists ? "ok" : "err")
      ].join("");
    }

    const generalCount = $("overview-general-count");
    if (generalCount) {
      generalCount.textContent = `${tools.length} ${plural(tools.length, "инструмент", "инструмента", "инструментов")} · ${lsp.length} LSP`;
    }
    const dshCount = $("overview-dsh-count");
    if (dshCount) {
      dshCount.textContent = `${mcp.length} MCP · ${deps.length} ${plural(deps.length, "плагин", "плагина", "плагинов")}`;
    }

    const systemBox = $("overview-system");
    if (systemBox) {
      const binary = core.binary || {};
      const lock = core.lock || {};
      const lockText = !lock.present
        ? "не создан"
        : lock.drift > 0
          ? `дрейф ${lock.drift}`
          : "без дрейфа";
      const facts = [
        ["Версия", binary.version || "—"],
        ["Коммит", binary.commit && binary.commit !== "unknown" ? String(binary.commit).slice(0, 8) : "неизвестен"],
        ["Go", binary.go || "—"],
        ["Режим", core.mode || "—"],
        ["Компоненты", core.components ? `${(core.summary && core.summary.ok) || 0} из ${core.components.length}` : "—"],
        ["Lock", lockText]
      ];
      systemBox.innerHTML = facts
        .map(
          ([label, value]) =>
            `<div class="fact"><span class="fact-label">${esc(label)}</span><span class="fact-value">${esc(value)}</span></div>`
        )
        .join("");
    }
  }

  /* ───────────── Общее ───────────── */

  function toolMatches(tool, filter, query) {
    const origin = toolOrigin(tool);
    const filterOk =
      filter === "all" ||
      (filter === "agent" && origin === "agent") ||
      (filter === "system" && origin === "system") ||
      (filter === "missing" && !tool.exists);
    if (!filterOk) return false;
    if (!query) return true;
    const haystack = [
      tool.name,
      tool.path,
      tool.manager,
      tool.kind,
      tool.version,
      tool.note
    ]
      .filter(Boolean)
      .join(" ")
      .toLowerCase();
    return haystack.includes(query);
  }

  function renderTools(overview) {
    const all = (overview.global && overview.global.tools) || [];
    const filter = state.tools.filter;
    const query = state.tools.query.trim().toLowerCase();
    const tools = all.filter((tool) => toolMatches(tool, filter, query));
    const summary = $("tools-summary");
    const existsCount = all.filter((tool) => tool.exists).length;
    if (summary) {
      summary.textContent =
        filter !== "all" || query
          ? `показано ${tools.length} из ${all.length}`
          : `${existsCount} из ${all.length} на месте`;
    }

    const body = $("global-tools");
    if (!body) return;
    if (all.length === 0) {
      body.innerHTML = emptyBlock("В манифесте пока нет инструментов.");
      return;
    }
    if (tools.length === 0) {
      body.innerHTML = emptyBlock("Ничего не найдено. Измените фильтр или запрос.");
      return;
    }

    body.innerHTML = `<table class="data-table">
      <thead><tr>
        <th scope="col">Инструмент</th>
        <th scope="col">Установка</th>
        <th scope="col">Где находится</th>
        <th scope="col">Статус</th>
      </tr></thead>
      <tbody>
        ${tools
          .map((tool) => {
            const origin = originFrom(tool.manager, tool.exists) || { name: "—", cls: "micro-tag", detail: "" };
            const meta = [
              tool.version ? `v${esc(tool.version)}` : "",
              tool.kind ? esc(tool.kind) : "",
              tool.note ? esc(tool.note) : ""
            ]
              .filter(Boolean)
              .join(" · ");
            return `<tr>
              <td data-label="Инструмент">
                <div class="cell-title-row">
                  <span class="cell-title">${esc(tool.name)}</span>
                  ${tool.mcp ? '<span class="micro-tag" title="Программа общая; DSH подключает её как MCP">MCP</span>' : ""}
                </div>
                ${meta ? `<div class="cell-sub">${meta}</div>` : ""}
              </td>
              <td data-label="Установка" class="cell-origin">
                ${origin.detail ? `<span class="origin ${origin.cls}">${esc(origin.name)}</span><div class="origin-detail">${esc(origin.detail)}</div>` : `<span class="micro-tag">${esc(origin.name)}</span>`}
              </td>
              <td data-label="Где находится" class="cell-path">
                ${tool.path ? `<code class="path">${pathHtml(tool.path)}</code>` : '<span class="cell-sub">—</span>'}
              </td>
              <td data-label="Статус" class="cell-status">
                ${tool.exists ? statusBadge("на месте", "ok") : statusBadge("не найден", "err")}
              </td>
            </tr>`;
          })
          .join("")}
      </tbody>
    </table>`;
  }

  function renderServices(overview) {
    const services = (overview.global && overview.global.services) || [];
    const summary = $("services-summary");
    if (summary) {
      summary.textContent = services.length
        ? `${services.length} ${plural(services.length, "сервис", "сервиса", "сервисов")}`
        : "не настроены";
    }
    const body = $("global-services");
    if (!body) return;
    if (services.length === 0) {
      body.innerHTML = emptyBlock(
        "Общие сервисы не настроены. Добавьте web-stack в профиль или укажите адреса в его конфиге."
      );
      return;
    }
    body.innerHTML = services
      .map(
        (service) => `<article class="service-card" role="listitem">
          <div class="service-head">
            <h3 class="service-name">${esc(service.name || service.id)}</h3>
            <span class="micro-tag" title="Адрес берётся из конфигурации DSH">DSH · ${esc(service.source || "web-stack")}</span>
          </div>
          ${service.description ? `<p class="service-desc">${esc(service.description)}</p>` : ""}
          <div class="service-url">
            <span class="service-url-label">Адрес</span>
            <code class="path">${pathHtml(service.url || "—")}</code>
          </div>
          <div class="service-foot">
            <span class="service-source">Общий HTTP-сервис</span>
            ${checkControls("service", "", service.id, service.name || service.id)}
          </div>
        </article>`
      )
      .join("");
  }

  function renderLsp(overview) {
    const all = (overview.global && overview.global.lsp) || [];
    const query = state.lsp.query.trim().toLowerCase();
    const servers = all.filter((server) => {
      if (!query) return true;
      return [server.name, server.command, server.path, server.id]
        .filter(Boolean)
        .join(" ")
        .toLowerCase()
        .includes(query);
    });
    const available = all.filter((server) => server.available).length;
    const summary = $("lsp-summary");
    if (summary) summary.textContent = `${available} из ${all.length} доступны`;
    const note = $("lsp-note");
    if (note) {
      note.textContent = all.length
        ? "Проверка запускает сервер и ждёт ответа."
        : "LSP-серверы не заданы.";
    }

    const body = $("global-lsp");
    if (!body) return;
    if (all.length === 0) {
      body.innerHTML = emptyBlock("LSP-серверы не заданы в конфигурации.");
      return;
    }
    if (servers.length === 0) {
      body.innerHTML = emptyBlock("Ничего не найдено по запросу.");
      return;
    }

    body.innerHTML = `<table class="data-table">
      <thead><tr>
        <th scope="col">Сервер</th>
        <th scope="col">Команда</th>
        <th scope="col">Установка</th>
        <th scope="col">Где находится</th>
        <th scope="col">Проверка</th>
      </tr></thead>
      <tbody>
        ${servers
          .map((server) => {
            const origin = originFrom(server.manager, server.available);
            return `<tr>
              <td data-label="Сервер" class="cell-title">${esc(server.name)}</td>
              <td data-label="Команда" class="cell-path"><code class="path">${pathHtml(server.command || "—")}</code></td>
              <td data-label="Установка" class="cell-origin">${
                origin
                  ? `<span class="origin ${origin.cls}">${esc(origin.name)}</span><div class="origin-detail">${esc(origin.detail)}</div>`
                  : `<span class="micro-tag">не найдено</span>`
              }</td>
              <td data-label="Где находится" class="cell-path">${
                server.available && server.path
                  ? `<code class="path">${pathHtml(server.path)}</code>`
                  : statusBadge("нет в PATH", "err")
              }</td>
              <td data-label="Проверка" class="cell-actions">${checkControls("lsp", "dsh", server.id, server.name)}</td>
            </tr>`;
          })
          .join("")}
      </tbody>
    </table>`;
  }

  function renderFormatters(overview) {
    const all = (overview.global && overview.global.formatters) || [];
    const query = state.formatters.query.trim().toLowerCase();
    const formatters = all.filter((formatter) => {
      if (!query) return true;
      return [formatter.name, formatter.command, formatter.path, formatter.languages]
        .filter(Boolean)
        .join(" ")
        .toLowerCase()
        .includes(query);
    });
    const exists = all.filter((formatter) => formatter.exists).length;
    const summary = $("formatters-summary");
    if (summary) summary.textContent = `${exists} из ${all.length} найдены`;
    const note = $("formatters-note");
    if (note) note.textContent = "Проверяется только наличие команды, без запуска.";

    const body = $("formatters-body");
    if (!body) return;
    if (all.length === 0) {
      body.innerHTML = emptyBlock("Форматтеры не заданы.");
      return;
    }
    if (formatters.length === 0) {
      body.innerHTML = emptyBlock("Ничего не найдено по запросу.");
      return;
    }

    body.innerHTML = `<table class="data-table">
      <thead><tr>
        <th scope="col">Форматтер</th>
        <th scope="col">Языки</th>
        <th scope="col">Установка</th>
        <th scope="col">Где находится</th>
        <th scope="col">Статус</th>
      </tr></thead>
      <tbody>
        ${formatters
          .map((formatter) => {
            const origin = originFrom(formatter.manager, formatter.exists);
            const languages = formatter.languages ? String(formatter.languages) : "";
            return `<tr>
              <td data-label="Форматтер" class="cell-title">${esc(formatter.name)}</td>
              <td data-label="Языки">${languages ? esc(languages) : "—"}</td>
              <td data-label="Установка" class="cell-origin">${
                origin
                  ? `<span class="origin ${origin.cls}">${esc(origin.name)}</span><div class="origin-detail">${esc(origin.detail)}</div>`
                  : `<span class="micro-tag">не найдено</span>`
              }</td>
              <td data-label="Где находится" class="cell-path">${
                formatter.exists && formatter.path
                  ? `<code class="path">${pathHtml(formatter.path)}</code>`
                  : `<span class="cell-sub">—</span>`
              }</td>
              <td data-label="Статус" class="cell-status">${
                formatter.exists ? statusBadge("на месте", "ok") : statusBadge("не найден", "warn")
              }</td>
            </tr>`;
          })
          .join("")}
      </tbody>
    </table>`;
  }

  function renderSkills(overview) {
    const skills = (overview.global && overview.global.skills) || {};
    const items = skills.items || [];
    const info = linkInfo(skills.state);
    const query = state.skills.query.trim().toLowerCase();
    const summary = $("skills-summary");
    if (summary) summary.textContent = `${skills.count || items.length} · ${info.text}`;
    const note = $("skills-note");
    if (note) {
      const parts = [];
      if (skills.path) parts.push(`Каталог: <code class="path">${pathHtml(skills.path)}</code>`);
      if (skills.live_path) {
        parts.push(`DSH: ${statusBadge(info.text, info.tone)}`);
      }
      if (skills.error) parts.push(`ошибка: ${esc(truncate(skills.error, 120))}`);
      note.innerHTML = parts.join(" · ");
    }

    const body = $("global-skills");
    if (!body) return;
    if (items.length === 0) {
      body.innerHTML = emptyBlock("Скиллы не найдены в каталоге конфига.");
      return;
    }

    const groups = new Map();
    const filtered = items.filter((item) => {
      if (!query) return true;
      return `${item.name} ${item.group || ""}`.toLowerCase().includes(query);
    });
    for (const item of filtered) {
      const group = item.group || "";
      if (!groups.has(group)) groups.set(group, []);
      groups.get(group).push(item);
    }
    const entries = [...groups.entries()].sort((a, b) => {
      if (a[0] === "") return 1;
      if (b[0] === "") return -1;
      return a[0].localeCompare(b[0], "ru");
    });

    if (entries.length === 0) {
      body.innerHTML = emptyBlock("Ничего не найдено по запросу.");
      return;
    }
    body.innerHTML = entries
      .map(
        ([group, list]) => `<section class="skill-group">
          <h3 class="skill-group-title">
            <span>${esc(group || "Без группы")}</span>
            <span class="skill-group-count">${list.length} ${plural(list.length, "скилл", "скилла", "скиллов")}</span>
          </h3>
          <div class="skill-chips">
            ${list
              .map(
                (item) =>
                  `<span class="skill-chip" title="${esc(item.path || "")}">${esc(
                    item.group && item.name.startsWith(`${item.group}/`)
                      ? item.name.slice(item.group.length + 1)
                      : item.name
                  )}</span>`
              )
              .join("")}
          </div>
        </section>`
      )
      .join("");
  }

  function renderAgentsFile(overview) {
    const agentsFile = (overview.global && overview.global.agents_file) || {};
    const info = linkInfo(agentsFile.state);
    const summary = $("agents-summary");
    if (summary) {
      summary.textContent = agentsFile.exists ? info.text : "не найден";
    }
    const body = $("global-agents");
    if (!body) return;
    if (!agentsFile.exists && !agentsFile.path) {
      body.innerHTML = emptyBlock("AGENTS.md не настроен.");
      return;
    }
    const rows = [
      ["Файл", agentsFile.path ? `<code class="path">${pathHtml(agentsFile.path)}</code>` : "—"],
      ["Размер", agentsFile.exists ? formatBytes(agentsFile.size) : "—"],
      [
        "Ссылка в DSH",
        agentsFile.live_path
          ? `<code class="path">${pathHtml(agentsFile.live_path)}</code><div class="cell-sub">${statusBadge(info.text, info.tone)}</div>`
          : "—"
      ],
      [
        "Состояние",
        agentsFile.exists
          ? statusBadge(info.text, info.tone)
          : statusBadge("файл не найден", "err")
      ]
    ];
    body.innerHTML = `<div class="info-grid">${rows
      .map(
        ([label, value]) =>
          `<div class="info-row"><span class="info-label">${esc(label)}</span><span class="info-value">${value}</span></div>`
      )
      .join("")}</div>`;
  }

  /* ───────────── DSH ───────────── */

  function renderProfile(agent) {
    const profile = agent.profile || {};
    const status = $("dsh-profile-status");
    const badge = !profile.deployed
      ? { text: "не найден", tone: "err" }
      : profile.in_sync
        ? { text: "синхронизирован", tone: "ok" }
        : { text: "есть расхождения", tone: "warn" };
    if (status) status.innerHTML = statusBadge(badge.text, badge.tone);

    const body = $("dsh-profile");
    if (!body) return;
    const patch = PATCH_STATES[profile.patch_code] || {
      text: profile.patch_state || "—",
      tone: "warn"
    };
    const rows = [];
    rows.push(["Шаблон", profile.template_path ? `<code class="path">${pathHtml(profile.template_path)}</code>` : "—"]);
    if (profile.live_path) {
      rows.push(["Живой профиль", `<code class="path">${pathHtml(profile.live_path)}</code>`]);
    }
    rows.push([
      "Патч",
      profile.patch_state || profile.patch_code
        ? `${statusBadge(patch.text, patch.tone)}${profile.patch_state && profile.patch_state !== patch.text ? `<span class="cell-sub">${esc(profile.patch_state)}</span>` : ""}`
        : "—"
    ]);
    if (profile.deployed === false) rows.push(["Состояние", statusBadge("не развёрнут", "err")]);

    const hint = !profile.deployed
      ? "Живой профиль не найден: запустите agent-core profile sync."
      : profile.in_sync
        ? "Живой профиль совпадает с шаблоном. Правки вносятся в шаблон и применяются через agent-core sync или render."
        : "Живой профиль отличается от шаблона. Проверьте изменения и пересоберите его через agent-core render.";

    body.innerHTML = `<div class="profile-grid">
      <div class="info-grid">${rows
        .map(
          ([label, value]) =>
            `<div class="info-row"><span class="info-label">${esc(label)}</span><span class="info-value">${value}</span></div>`
        )
        .join("")}</div>
      <p class="hint">${esc(hint)}</p>
    </div>`;
  }

  function renderPlugins(agent) {
    const profile = agent.profile || {};
    const deps = profile.dependencies || [];
    const bundles = profile.bundles || [];
    const summary = $("dsh-plugins-summary");
    if (summary) {
      const bad = deps.filter((dep) => dep.status !== "ok").length + bundles.filter((bundle) => bundle.status !== "ok").length;
      summary.textContent = bad
        ? `${deps.length} пакетов · ${bundles.length} бандлов · ${bad} ${plural(bad, "расхождение", "расхождения", "расхождений")}`
        : `${deps.length} пакетов · ${bundles.length} бандлов`;
    }

    const pluginsBody = $("dsh-plugins");
    if (pluginsBody) {
      if (deps.length === 0) {
        pluginsBody.innerHTML = emptyBlock("В профиле нет зависимостей плагинов.");
      } else {
        pluginsBody.innerHTML = `<table class="data-table">
          <thead><tr>
            <th scope="col">Пакет</th>
            <th scope="col">В живом</th>
            <th scope="col">В шаблоне</th>
            <th scope="col">Статус</th>
          </tr></thead>
          <tbody>
            ${deps
              .map((dep) => {
                const info = DEP_STATUS[dep.status] || { text: dep.status || "—", tone: "warn" };
                return `<tr>
                  <td data-label="Пакет" class="cell-title">${esc(dep.name)}</td>
                  <td data-label="В живом" class="cell-path"><code class="path">${pathHtml(dep.live || "—")}</code></td>
                  <td data-label="В шаблоне" class="cell-path"><code class="path">${pathHtml(dep.template || "—")}</code></td>
                  <td data-label="Статус" class="cell-status">${statusBadge(info.text, info.tone)}</td>
                </tr>`;
              })
              .join("")}
          </tbody>
        </table>`;
      }
    }

    const bundlesBody = $("dsh-bundles");
    if (bundlesBody) {
      if (bundles.length === 0) {
        bundlesBody.innerHTML = `<div class="empty">В профиле нет бандлов.</div>`;
      } else {
        bundlesBody.innerHTML = bundles
          .map((bundle) => {
            const info = DEP_STATUS[bundle.status] || { text: bundle.status || "—", tone: "warn" };
            return `<span class="bundle" role="listitem" title="${esc(info.text)}">${esc(bundle.name)} ${statusBadge(info.text, info.tone)}</span>`;
          })
          .join("");
      }
    }
  }

  function renderMcp(agent) {
    const mcp = agent.mcp || [];
    const summary = $("dsh-mcp-summary");
    if (summary) summary.textContent = `${mcp.length} ${plural(mcp.length, "подключение", "подключения", "подключений")}`;
    const body = $("dsh-mcp");
    if (!body) return;
    if (mcp.length === 0) {
      body.innerHTML = emptyBlock("MCP-подключений в профиле нет.");
      return;
    }
    body.innerHTML = `<table class="data-table">
      <thead><tr>
        <th scope="col">Сервер</th>
        <th scope="col">Команда</th>
        <th scope="col">Аргументы</th>
        <th scope="col">Проверка</th>
      </tr></thead>
      <tbody>
        ${mcp
          .map(
            (server) => `<tr>
              <td data-label="Сервер" class="cell-title">${esc(server.name)}</td>
              <td data-label="Команда" class="cell-path"><code class="path">${pathHtml(server.command || "—")}</code></td>
              <td data-label="Аргументы">${server.args_count ? `${server.args_count} шт.` : "—"}</td>
              <td data-label="Проверка" class="cell-actions">${checkControls("mcp", agent.id, server.id, server.name)}</td>
            </tr>`
          )
          .join("")}
      </tbody>
    </table>`;
  }

  function renderToolChecks(agent) {
    const checks = agent.tool_checks || [];
    const body = $("dsh-tool-checks");
    if (!body) return;
    if (checks.length === 0) {
      body.innerHTML = emptyBlock("Проверок для DSH нет.");
      return;
    }
    body.innerHTML = checks
      .map(
        (check) => `<div class="check-row" role="listitem">
          <div>
            <div class="check-title">${esc(check.name)}</div>
            <div class="check-desc">${esc(check.description || "Диагностика инструмента, подключённого к DSH.")}</div>
          </div>
          <div class="check-control">${checkControls("agent_tool", agent.id, check.id, check.name)}</div>
        </div>`
      )
      .join("");
  }

  function renderHome(agent) {
    const home = agent.home || {};
    const body = $("dsh-home");
    if (!body) return;
    const rows = [
      ["Каталог", home.path ? `<code class="path">${pathHtml(home.path)}</code>` : "—"],
      ["Состояние", home.exists ? statusBadge("на месте", "ok") : statusBadge("не найден", "err")]
    ];
    body.innerHTML = `<div class="info-grid">${rows
      .map(
        ([label, value]) =>
          `<div class="info-row"><span class="info-label">${esc(label)}</span><span class="info-value">${value}</span></div>`
      )
      .join("")}</div>
      <div class="counts" role="list" aria-label="Содержимое дома">
        <div class="count" role="listitem"><div class="count-value">${esc(home.sessions ?? 0)}</div><div class="count-label">сессий</div></div>
        <div class="count" role="listitem"><div class="count-value">${esc(home.storages ?? 0)}</div><div class="count-label">хранилищ</div></div>
        <div class="count" role="listitem"><div class="count-value">${esc(home.attachments ?? 0)}</div><div class="count-label">вложений</div></div>
      </div>`;
  }

  function renderDsh(overview) {
    const agent = (overview.agents || [])[0];
    if (!agent) {
      for (const id of ["dsh-profile", "dsh-mcp", "dsh-plugins", "dsh-bundles", "dsh-tool-checks", "dsh-home"]) {
        const node = $(id);
        if (node) node.innerHTML = emptyBlock("Агент DSH не описан в обзоре.");
      }
      return;
    }
    renderProfile(agent);
    renderPlugins(agent);
    renderMcp(agent);
    renderToolChecks(agent);
    renderHome(agent);
  }

  /* ───────────── Система ───────────── */

  function stateLabel(stateName) {
    if (stateName === "ok") return { text: "сходится", tone: "ok" };
    if (stateName === "MISSING" || stateName === "missing") return { text: "не найдено", tone: "err" };
    if (stateName === "DRIFT" || stateName === "drift" || stateName === "changed" || stateName === "stale" || stateName === "version_drift") {
      return { text: "расхождение", tone: "warn" };
    }
    if (stateName === "extra" || stateName === "extra_in_live") return { text: "лишнее", tone: "warn" };
    return { text: stateName || "—", tone: "warn" };
  }

  function renderSystem(overview) {
    const core = overview.core || {};
    const binary = core.binary || {};

    const binaryBody = $("core-binary");
    if (binaryBody) {
      const unknown = (value) => (value && value !== "unknown" ? value : "неизвестен");
      const rows = [
        ["Версия", binary.version || "—"],
        ["Коммит", unknown(binary.commit)],
        ["Сборка", unknown(binary.date)],
        ["Go", binary.go || "—"],
        ["Путь", binary.path ? `<code class="path">${pathHtml(binary.path)}</code>` : "—"]
      ];
      binaryBody.innerHTML = `<div class="info-grid">${rows
        .map(
          ([label, value]) =>
            `<div class="info-row"><span class="info-label">${esc(label)}</span><span class="info-value">${value}</span></div>`
        )
        .join("")}</div>`;
    }

    const components = core.components || [];
    const componentsBody = $("core-components");
    const componentsSummary = $("core-components-summary");
    if (componentsSummary) {
      const ok = components.filter((component) => component.state === "ok").length;
      const drift = components.filter((component) => component.state && component.state !== "ok" && component.state !== "MISSING").length;
      const missing = components.filter((component) => component.state === "MISSING").length;
      componentsSummary.textContent = `${ok} ок${drift ? ` · ${drift} ${plural(drift, "расхождение", "расхождения", "расхождений")}` : ""}${missing ? ` · ${missing} ${plural(missing, "нет", "нет", "нет")}` : ""}`;
    }
    if (componentsBody) {
      if (components.length === 0) {
        componentsBody.innerHTML = emptyBlock("Компоненты не перечислены.");
      } else {
        componentsBody.innerHTML = `<table class="data-table">
          <thead><tr>
            <th scope="col">Компонент</th>
            <th scope="col">Тип</th>
            <th scope="col">Ожидается</th>
            <th scope="col">Есть</th>
            <th scope="col">Состояние</th>
          </tr></thead>
          <tbody>
            ${components
              .map((component) => {
                const info = stateLabel(component.state);
                return `<tr>
                  <td data-label="Компонент" class="cell-title">${esc(component.component)}</td>
                  <td data-label="Тип">${esc(component.type || "—")}</td>
                  <td data-label="Ожидается" class="cell-path">${component.want ? `<code class="path">${pathHtml(component.want)}</code>` : "—"}</td>
                  <td data-label="Есть" class="cell-path">${component.have ? `<code class="path">${pathHtml(component.have)}</code>` : "—"}</td>
                  <td data-label="Состояние" class="cell-status">${statusBadge(info.text, info.tone)}</td>
                </tr>`;
              })
              .join("")}
          </tbody>
        </table>`;
      }
    }

    const lock = core.lock || {};
    const lockBody = $("core-lock");
    const lockSummary = $("core-lock-summary");
    if (lockSummary) {
      lockSummary.textContent = !lock.present
        ? "не создан"
        : lock.error
          ? "ошибка"
          : lock.drift > 0
            ? `дрейф ${lock.drift}`
            : "без дрейфа";
    }
    if (lockBody) {
      if (!lock.present) {
        lockBody.innerHTML = `<p class="lock-summary">Lock-файл ещё не создан. Запустите <code class="path">agent-core lock</code>, чтобы зафиксировать версии и контрольные суммы.</p>`;
      } else if (lock.error) {
        lockBody.innerHTML = `<p class="hint">${esc(lock.error)}</p>`;
      } else {
        const audit = lock.audit || [];
        const rows = [
          ["Создан", lock.generated ? formatDateTime(lock.generated) : "—"],
          ["Инструментов", lock.tools ?? "—"],
          ["Файлов профиля", lock.profile_files ?? "—"],
          ["Дрейф", lock.drift ? `${lock.drift}` : "0"]
        ];
        const auditTable = audit.length
          ? `<div class="table-wrap"><table class="data-table">
              <thead><tr>
                <th scope="col">Что</th>
                <th scope="col">В lock</th>
                <th scope="col">На диске</th>
                <th scope="col">Статус</th>
              </tr></thead>
              <tbody>
                ${audit
                  .map((row) => {
                    const info = stateLabel(row.state);
                    return `<tr>
                      <td data-label="Что" class="cell-title">${esc(row.name)}${row.note ? `<div class="cell-sub">${esc(row.note)}</div>` : ""}</td>
                      <td data-label="В lock" class="cell-path"><code class="path">${pathHtml(row.lock || "—")}</code></td>
                      <td data-label="На диске" class="cell-path"><code class="path">${pathHtml(row.disk || "—")}</code></td>
                      <td data-label="Статус" class="cell-status">${statusBadge(info.text, info.tone)}</td>
                    </tr>`;
                  })
                  .join("")}
              </tbody>
            </table></div>`
          : `<p class="lock-summary">Аудит пуст: все записи совпадают.</p>`;
        lockBody.innerHTML = `<div class="lock-grid">
          <div class="info-grid">${rows
            .map(
              ([label, value]) =>
                `<div class="info-row"><span class="info-label">${esc(label)}</span><span class="info-value">${esc(value)}</span></div>`
            )
            .join("")}</div>
          ${auditTable}
        </div>`;
      }
    }

    const paths = core.paths || {};
    const pathsBody = $("core-paths");
    if (pathsBody) {
      const rows = PATH_ROWS.filter(([key]) => paths[key] !== undefined)
        .map(
          ([key, label]) =>
            `<div class="path-row"><span class="path-key">${esc(label)}</span><span class="path-value"><code class="path">${pathHtml(paths[key] || "—")}</code></span></div>`
        )
        .join("");
      pathsBody.innerHTML = rows || emptyBlock("Пути не переданы.");
    }
  }

  /* ───────────── Общий рендер и загрузка ───────────── */

  function renderBanner() {
    const banner = $("banner");
    if (!banner) return;
    if (!state.error) {
      banner.hidden = true;
      banner.textContent = "";
      return;
    }
    banner.hidden = false;
    banner.textContent = `Не удалось загрузить данные: ${state.error}`;
  }

  function renderHeaderMeta(overview) {
    const updated = $("updated");
    const generated = $("generated");
    if (updated) {
      updated.textContent = overview
        ? `обновлено в ${formatTime(new Date().toISOString())}`
        : "загрузка…";
    }
    if (generated) {
      generated.textContent = overview ? formatDateTime(overview.generated_at) : "—";
    }
  }

  function renderAll() {
    renderBanner();
    const overview = state.overview;
    if (!overview) {
      renderHeaderMeta(null);
      const health = $("health-pill");
      if (health) {
        health.dataset.tone = "neutral";
        $("health-text").textContent = state.loading ? "Загружаем…" : "Нет данных";
      }
      return;
    }
    const issues = collectIssues(overview);
    renderHealth(overview, issues);
    renderIssues(overview, issues);
    renderOverview(overview);
    renderTools(overview);
    renderServices(overview);
    renderLsp(overview);
    renderFormatters(overview);
    renderSkills(overview);
    renderAgentsFile(overview);
    renderDsh(overview);
    renderSystem(overview);
    renderHeaderMeta(overview);
    updateAllCheckButtons();
  }

  async function loadOverview(manual) {
    if (state.loading) return;
    state.loading = true;
    const refresh = $("refresh");
    if (refresh) {
      refresh.disabled = true;
      refresh.setAttribute("aria-busy", "true");
    }
    if (!state.overview) renderAll();
    try {
      const response = await fetch("/api/overview", { cache: "no-store" });
      const data = await readJSON(response);
      state.overview = data;
      state.error = "";
      renderAll();
      if (manual) showToast("Данные обновлены");
    } catch (error) {
      state.error = error && error.message ? error.message : String(error);
      renderAll();
      showToast("Не удалось обновить данные");
    } finally {
      state.loading = false;
      if (refresh) {
        refresh.disabled = false;
        refresh.removeAttribute("aria-busy");
      }
      renderHeaderMeta(state.overview);
    }
  }

  /* ───────────── События ───────────── */

  function bindEvents() {
    document.querySelectorAll('[role="tab"]').forEach((button) => {
      button.addEventListener("click", () => goTab(button.dataset.tab));
    });

    const tablist = document.querySelector('[role="tablist"]');
    if (tablist) {
      tablist.addEventListener("keydown", (event) => {
        const current = event.target.closest('[role="tab"]');
        if (!current) return;
        const tabs = [...tablist.querySelectorAll('[role="tab"]')];
        const index = tabs.indexOf(current);
        let next = -1;
        if (event.key === "ArrowDown" || event.key === "ArrowRight") next = (index + 1) % tabs.length;
        else if (event.key === "ArrowUp" || event.key === "ArrowLeft") next = (index - 1 + tabs.length) % tabs.length;
        else if (event.key === "Home") next = 0;
        else if (event.key === "End") next = tabs.length - 1;
        if (next < 0) return;
        event.preventDefault();
        goTab(tabs[next].dataset.tab);
        tabs[next].focus();
      });
    }

    document.addEventListener("click", (event) => {
      const target = event.target instanceof Element ? event.target : null;
      if (!target) return;

      const themeToggle = target.closest("#theme-toggle");
      if (themeToggle) {
        applyTheme(state.theme === "dark" ? "light" : "dark", true);
        return;
      }

      const healthPill = target.closest("#health-pill");
      if (healthPill) {
        goTab("overview");
        scrollToAnchor("overview-issues");
        return;
      }

      const tabLink = target.closest("[data-tab-link]");
      if (tabLink) {
        event.preventDefault();
        goTab(tabLink.dataset.tabLink);
        return;
      }

      const jump = target.closest("[data-tab-jump]");
      if (jump) {
        const tab = jump.dataset.tabJump;
        goTab(tab);
        if (jump.dataset.anchor) scrollToAnchor(jump.dataset.anchor);
        return;
      }

      const filter = target.closest("[data-tool-filter]");
      if (filter) {
        state.tools.filter = filter.dataset.toolFilter || "all";
        document.querySelectorAll("[data-tool-filter]").forEach((button) => {
          button.setAttribute("aria-pressed", button === filter ? "true" : "false");
        });
        if (state.overview) renderTools(state.overview);
        return;
      }

      const refresh = target.closest("#refresh");
      if (refresh) {
        loadOverview(true);
        return;
      }

      const check = target.closest("[data-check-kind]");
      if (check && !check.disabled) {
        const kind = check.dataset.checkKind || "";
        const agent = check.dataset.checkAgent || "";
        const all = check.dataset.checkAll === "1";
        const id = check.dataset.checkId || "";
        if (all) runCheck(kind, agent, "", true);
        else runCheck(kind, agent, id, false);
      }
    });

    document.addEventListener("input", (event) => {
      const input = event.target;
      if (!(input instanceof HTMLInputElement)) return;
      if (input.id === "tool-filter") {
        state.tools.query = input.value;
        if (state.overview) renderTools(state.overview);
      } else if (input.id === "lsp-filter") {
        state.lsp.query = input.value;
        if (state.overview) renderLsp(state.overview);
      } else if (input.id === "formatter-filter") {
        state.formatters.query = input.value;
        if (state.overview) renderFormatters(state.overview);
      } else if (input.id === "skill-filter") {
        state.skills.query = input.value;
        if (state.overview) renderSkills(state.overview);
      }
    });

    window.addEventListener("hashchange", () => {
      activateTab(tabFromHash(), { scroll: false });
    });
  }

  function init() {
    initTheme();
    bindEvents();
    if (!window.location.hash) {
      history.replaceState(null, "", "#overview");
    }
    activateTab(tabFromHash(), { scroll: false });
    loadOverview(false);
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})();
