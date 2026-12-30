(() => {
  "use strict";

  const $ = (id) => document.getElementById(id);

  const TAB_META = {
    core: {
      eyebrow: "agent-core / общее",
      title: "Обзор системы",
      subtitle: "Установка, инструменты и сверка с манифестом",
    },
    dsh: {
      eyebrow: "agent-core / dsh",
      title: "DSH",
      subtitle: "Профиль, подключения MCP/LSP и личные файлы агента",
    },
  };

  const ICONS = {
    search: '<svg class="icon" viewBox="0 0 24 24" aria-hidden="true"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg>',
  };

  const THEME_KEY = "agent-core-theme";

  const state = {
    overview: null,
    tab: "core",
    toolQuery: "",
    toolFilter: "all",
    skillQuery: "",
    busyAreas: new Set(),
    checks: {
      mcp: new Map(),
      lsp: new Map(),
      tool: new Map(),
    },
  };

  function esc(value) {
    return String(value ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;")
      .replaceAll("'", "&#39;");
  }

  function badge(text, tone = "") {
    return `<span class="badge ${tone}">${esc(text)}</span>`;
  }

  function fmtTime(iso) {
    if (!iso) return "—";
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return String(iso);
    return new Intl.DateTimeFormat("ru-RU", {
      day: "2-digit",
      month: "2-digit",
      year: "numeric",
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
    }).format(d);
  }

  function fmtDuration(ms) {
    const n = Number(ms) || 0;
    if (n < 1000) return `${n} мс`;
    if (n < 10000) return `${(n / 1000).toFixed(2)} с`;
    return `${(n / 1000).toFixed(1)} с`;
  }

  function fmtBytes(n) {
    const v = Number(n) || 0;
    if (v < 1024) return `${v} Б`;
    if (v < 1024 * 1024) return `${(v / 1024).toFixed(1)} КБ`;
    return `${(v / (1024 * 1024)).toFixed(1)} МБ`;
  }

  function empty(text, isError = false) {
    return `<p class="empty${isError ? " is-error" : ""}">${esc(text)}</p>`;
  }

  function toneForState(value) {
    const s = String(value || "").toLowerCase();
    if (["ok", "same", "linked", "inline", "ready", "present", "active", "in_sync", "synced"].includes(s)) return "ok";
    if (["drift", "stale", "warn", "warning", "changed", "version_drift", "extra_in_live", "timeout"].includes(s)) return "warn";
    if (["missing", "error", "failed", "broken", "missing_in_live", "unreadable", "not-a-link"].includes(s)) return "err";
    return "";
  }

  function stateLabel(value) {
    switch (String(value || "").toUpperCase()) {
      case "OK":
        return "сходится";
      case "DRIFT":
        return "расходится";
      case "MISSING":
        return "отсутствует";
      default:
        return value ? String(value).toLowerCase() : "—";
    }
  }

  function fileStateLabel(code) {
    switch (code) {
      case "inline":
        return "на месте (без симлинка)";
      case "linked":
        return "симлинк на конфиг";
      case "missing":
        return "нет";
      case "broken":
        return "битый симлинк";
      case "not-a-link":
        return "не симлинк";
      case "unreadable":
        return "не читается";
      default:
        return code || "—";
    }
  }

  function patchLabel(code, fallback) {
    switch (code) {
      case "same":
        return "совпадает с шаблоном";
      case "missing":
        return "live-файла ещё нет";
      case "stale":
        return "есть отличия от шаблона";
      case "foreign":
        return "живой файл изменён отдельно";
      default:
        return fallback || code || "—";
    }
  }

  function depStateLabel(code) {
    switch (code) {
      case "ok":
        return "совпадает";
      case "missing_in_live":
        return "нет в живом";
      case "extra_in_live":
        return "лишний в живом";
      case "version_drift":
        return "другая версия";
      default:
        return code || "—";
    }
  }

  function tableHTML(headers, rows, opts = {}) {
    if (!rows.length) return empty(opts.emptyText || "Нет данных");
    const head = headers.map((h) => `<th scope="col">${esc(h)}</th>`).join("");
    const body = rows
      .map((row) => {
        const attrs = row.attrs ? ` ${row.attrs}` : "";
        const cells = row.cells
          .map((cell, index) => {
            const header = headers[index] || "";
            if (cell && typeof cell === "object" && !Array.isArray(cell)) {
              const label = cell.label === undefined ? header : cell.label;
              const cls = cell.cls ? ` class="${cell.cls}"` : "";
              const labelAttr = label ? ` data-label="${esc(label)}"` : ' data-label=""';
              return `<td${cls}${labelAttr}>${cell.html ?? ""}</td>`;
            }
            return `<td data-label="${esc(header)}">${cell ?? ""}</td>`;
          })
          .join("");
        return `<tr${attrs}>${cells}</tr>`;
      })
      .join("");
    const id = opts.id ? ` id="${esc(opts.id)}"` : "";
    const caption = opts.caption ? `<caption class="visually-hidden">${esc(opts.caption)}</caption>` : "";
    return `<div class="table-wrap"><table class="data-table"${id}>${caption}<thead><tr>${head}</tr></thead><tbody>${body}</tbody></table></div>`;
  }

  function kv(rows) {
    return `<dl class="kv">${rows
      .map(([label, value]) => `<dt>${esc(label)}</dt><dd>${value || "—"}</dd>`)
      .join("")}</dl>`;
  }

  function pathItem(label, value) {
    return `<div class="path-item"><dt>${esc(label)}</dt><dd>${esc(value || "—")}</dd></div>`;
  }

  function pathsList(paths) {
    const items = [
      ["Конфиг", paths.config],
      ["Данные", paths.data],
      ["Состояние", paths.state],
      ["Кэш", paths.cache],
      ["DSH_HOME", paths.dsh_home],
      ["Манифест (шаблон)", paths.template_manifest],
      ["Шаблон патча DSH", paths.template_patch],
      ["Живой манифест", paths.live_manifest],
      ["Живой патч DSH", paths.live_patch],
      ["Манифест (активный)", paths.manifest],
      ["Lock", paths.lock],
      ["Профиль", paths.profile],
      ["Файл ключей", paths.env_file],
      ["Скиллы (конфиг)", paths.skills_dir],
      ["Скиллы (DSH)", paths.live_skills],
      ["AGENTS.md (конфиг)", paths.agents_file],
      ["AGENTS.md (DSH)", paths.live_agents],
    ];
    return `<dl class="path-list">${items.map(([label, value]) => pathItem(label, value)).join("")}</dl>`;
  }

  function setHealthPill(text, tone) {
    const pill = $("health-pill");
    if (!pill) return;
    pill.className = `health-pill${tone ? ` is-${tone}` : ""}`;
    pill.textContent = text;
  }

  function setBanner(html, isError = false) {
    const banner = $("banner");
    banner.hidden = !html;
    banner.className = `banner${isError ? " is-error" : ""}`;
    banner.innerHTML = html || "";
  }

  function healthOf(ov) {
    const summary = ov.core?.summary || {};
    const issues = (Number(summary.drift) || 0) + (Number(summary.missing) || 0);
    const lockDrift = Number(ov.core?.lock?.drift) || 0;
    const warnings = (ov.warnings || []).length;
    const profile = ov.agent?.profile || {};
    const profileBad = profile.deployed && !profile.in_sync;
    if (issues > 0 || lockDrift > 0) return { tone: "warn", text: "Есть расхождения", issues };
    if (warnings > 0 || profileBad) return { tone: "warn", text: "Внимание", issues };
    return { tone: "ok", text: "Всё сходится", issues };
  }

  function metricHTML({ label, value, tone = "", text = false, note = "", aria = "" }) {
    return `<div class="metric is-${tone || "neutral"}" role="group" aria-label="${esc(aria || `${label}: ${value}`)}">
      <dt class="metric-label">${esc(label)}</dt>
      <dd class="metric-value${text ? " is-text" : ""}" title="${esc(value)}">${esc(value)}</dd>
      ${note ? `<dd class="metric-note">${esc(note)}</dd>` : ""}
    </div>`;
  }

  function renderHero(ov) {
    const summary = ov.core?.summary || {};
    const tools = ov.core?.tools || [];
    const profile = ov.agent?.profile || {};
    const warnings = ov.warnings || [];
    const health = healthOf(ov);
    const bin = ov.core?.binary || {};

    const context = $("overview-context");
    if (context) {
      context.textContent = `${bin.version || "версия неизвестна"} · режим ${ov.core?.mode || "—"} · обновлено ${fmtTime(ov.generated_at)} · ${ov.root || "—"}`;
    }

    const present = tools.filter((t) => t.exists).length;
    const missing = tools.filter((t) => !t.exists).length;
    const templateOnly = tools.filter((t) => !t.in_manifest).length;
    const profileText = !profile.deployed ? "не развёрнут" : (profile.in_sync ? "синхронно" : "есть отличия");
    const profileTone = !profile.deployed ? "warn" : (profile.in_sync ? "ok" : "warn");
    const summaryStats = [
      {
        label: "Сверка",
        value: health.issues === 0 ? "ОК" : String(health.issues),
        tone: health.issues === 0 ? "ok" : "warn",
        note: `${Number(summary.ok) || 0} в порядке · ${Number(summary.changes) || 0} к изменению`,
        aria: health.issues === 0 ? "Расхождений нет" : `Расхождений: ${health.issues}`,
      },
      {
        label: "Инструменты",
        value: `${present}/${tools.length}`,
        tone: missing > 0 ? "warn" : "ok",
        note: `${missing} не найдено · ${templateOnly} из шаблона`,
        aria: `Найдено инструментов: ${present} из ${tools.length}`,
      },
      {
        label: "Профиль DSH",
        value: profileText,
        tone: profileTone,
        text: true,
        note: `${(profile.dependencies || []).length} пакетов · ${(profile.bundles || []).length} бандлов`,
        aria: `Профиль DSH: ${profileText}`,
      },
      {
        label: "Предупреждения",
        value: String(warnings.length),
        tone: warnings.length ? "warn" : "ok",
        note: warnings.length ? "требуют внимания" : "замечаний нет",
        aria: `Предупреждений: ${warnings.length}`,
      },
    ];
    $("metrics").innerHTML = summaryStats.map(metricHTML).join("");

    if (warnings.length) {
      setBanner(
        `<div class="banner-title">Предупреждения</div><ul>${warnings.map((w) => `<li>${esc(w)}</li>`).join("")}</ul>`
      );
    } else if (health.issues > 0) {
      const details = [];
      if (summary.drift) details.push(`расхождений: ${summary.drift}`);
      if (summary.missing) details.push(`отсутствует: ${summary.missing}`);
      setBanner(
        `<div class="banner-title">Есть расхождения сверки</div><div>${esc(details.join(" · "))}. Проверьте раздел «Компоненты».</div>`
      );
    } else {
      setBanner("");
    }

    setHealthPill(health.text, health.tone);

    const sidebarMeta = $("sidebar-meta");
    if (sidebarMeta) sidebarMeta.textContent = `agent-core ${bin.version || "—"} · ${ov.core?.mode || "—"}`;
    const footer = $("footer-updated");
    if (footer) footer.textContent = `Обновлено ${fmtTime(ov.generated_at)}`;
  }

  function renderCore(ov) {
    const core = ov.core || {};
    const bin = core.binary || {};
    const s = core.summary || {};

    $("core-binary").innerHTML = kv([
      ["Версия", esc(bin.version || "—")],
      ["Коммит", `<span class="mono">${esc(bin.commit || "—")}</span>`],
      ["Дата сборки", esc(bin.date || "—")],
      ["Go", esc(bin.go || "—")],
      ["Бинарник", `<span class="mono">${esc(bin.path || "—")}</span>`],
      ["Режим", badge(core.mode || "—", "accent")],
      ["Корень", `<span class="mono">${esc(ov.root || "—")}</span>`],
    ]);

    const compSummary = $("components-summary");
    if (compSummary) {
      const parts = [
        badge(`в порядке: ${Number(s.ok) || 0}`, "ok"),
        badge(`расхождений: ${Number(s.drift) || 0}`, s.drift ? "warn" : ""),
        badge(`отсутствует: ${Number(s.missing) || 0}`, s.missing ? "err" : ""),
      ];
      if (Number(s.changes) > 0) parts.push(badge(`к изменениям: ${s.changes}`, "warn"));
      compSummary.innerHTML = parts.join("");
    }

    const comps = core.components || [];
    const compRows = comps.map((it) => ({
      cells: [
        { html: `<span class="cell-main">${esc(it.component)}</span>` },
        { html: esc(it.type || "—"), cls: "mono-cell" },
        { html: esc(it.want || "—"), cls: "mono-cell" },
        { html: esc(it.have || "—"), cls: "mono-cell" },
        { html: badge(stateLabel(it.state), toneForState(it.state)) },
        esc(it.action || "—"),
      ],
    }));
    $("core-components").innerHTML = tableHTML(
      ["Компонент", "Тип", "Нужно", "Есть", "Состояние", "Действие"],
      compRows,
      { caption: "Компоненты и результаты сверки", emptyText: "Компонентов нет" }
    );

    renderTools(ov);
    renderLock(core.lock || {});
    renderToolChecks();

    $("core-paths").innerHTML = pathsList(core.paths || {});
    const pathsSummary = $("paths-summary");
    if (pathsSummary) pathsSummary.innerHTML = badge("17 путей", "");
  }

  function formatToolKind(t) {
    const kind = t.kind || "—";
    const manager = t.manager || "—";
    const provider = t.provider || "";
    const sub = provider && provider !== manager ? `${provider} · ${manager}` : manager;
    return { kind, sub };
  }

  function renderTools(ov) {
    const tools = ov.core?.tools || [];
    const present = tools.filter((t) => t.exists).length;
    const summary = $("tools-summary");
    if (summary) {
      summary.innerHTML = [
        badge(`найдено: ${present}/${tools.length}`, present === tools.length ? "ok" : "warn"),
        tools.some((t) => t.mcp) ? badge("есть MCP", "accent") : "",
      ].join("");
    }
    if (!tools.length) {
      $("core-tools").innerHTML = empty("Инструменты не заданы в манифесте или шаблоне");
      return;
    }

    const filters = [
      ["all", "Все"],
      ["present", "На диске"],
      ["missing", "Нет"],
      ["template", "Из шаблона"],
    ];
    const filterButtons = filters
      .map(
        ([value, label]) =>
          `<button class="filter-btn" type="button" data-tool-filter="${value}" aria-pressed="${state.toolFilter === value}">${esc(label)}</button>`
      )
      .join("");
    const rows = tools.map((t) => {
      const kind = formatToolKind(t);
      const status = t.exists
        ? badge("есть", "ok")
        : badge("нет", t.in_manifest ? "err" : "warn");
      const source = t.in_manifest ? badge("манифест", "") : badge("шаблон", "accent");
      const toolCell = `<span class="cell-main">${esc(t.name)}${t.mcp ? ` ${badge("MCP", "accent")}` : ""}</span>${
        t.note ? `<span class="cell-sub">${esc(t.note)}</span>` : ""
      }`;
      const typeCell = `<span class="mono">${esc(kind.kind)}</span><span class="cell-sub">${esc(kind.sub)}</span>`;
      return {
        attrs: `data-exists="${t.exists ? "true" : "false"}" data-manifest="${t.in_manifest ? "true" : "false"}"`,
        cells: [
          { html: toolCell },
          { html: typeCell, cls: "mono-cell" },
          { html: esc(t.version || "—"), cls: "mono-cell" },
          { html: source },
          { html: status },
          { html: esc(t.path || "—"), cls: "path-cell" },
        ],
      };
    });

    const table = tableHTML(
      ["Инструмент", "Тип", "Версия", "Источник", "Статус", "Путь"],
      rows,
      { id: "tools-table", caption: "Инструменты из манифеста и шаблона" }
    );

    $("core-tools").innerHTML = `
      <div class="toolbar" role="search">
        <label class="search-field" for="tool-search">
          <span class="visually-hidden">Поиск по инструментам</span>
          ${ICONS.search}
          <input id="tool-search" class="input" type="search" placeholder="Поиск: имя, путь, менеджер…" value="${esc(state.toolQuery)}" autocomplete="off">
        </label>
        <div class="filter-group" role="group" aria-label="Фильтр инструментов">${filterButtons}</div>
        <span id="tool-count" class="table-count" aria-live="polite"></span>
      </div>
      ${table}
      <p id="tool-empty" class="empty" hidden>Ничего не найдено — измените запрос или фильтр.</p>`;

    const search = $("tool-search");
    if (search) {
      search.addEventListener("input", (event) => {
        state.toolQuery = event.target.value;
        applyToolFilter();
      });
    }
    document.querySelectorAll("[data-tool-filter]").forEach((btn) => {
      btn.addEventListener("click", () => {
        state.toolFilter = btn.dataset.toolFilter;
        document.querySelectorAll("[data-tool-filter]").forEach((b) => {
          b.setAttribute("aria-pressed", b.dataset.toolFilter === state.toolFilter ? "true" : "false");
        });
        applyToolFilter();
      });
    });
    applyToolFilter();
  }

  function applyToolFilter() {
    const rows = [...document.querySelectorAll("#tools-table tbody tr")];
    const query = state.toolQuery.trim().toLowerCase();
    let visible = 0;
    for (const tr of rows) {
      const exists = tr.dataset.exists === "true";
      const manifest = tr.dataset.manifest === "true";
      let ok = true;
      if (state.toolFilter === "missing") ok = !exists;
      if (state.toolFilter === "present") ok = exists;
      if (state.toolFilter === "template") ok = !manifest;
      if (ok && query) ok = tr.textContent.toLowerCase().includes(query);
      tr.hidden = !ok;
      if (ok) visible += 1;
    }
    const count = $("tool-count");
    if (count) count.textContent = `видно ${visible} из ${rows.length}`;
    const emptyRow = $("tool-empty");
    if (emptyRow) emptyRow.hidden = visible !== 0;
  }

  function renderLock(lock) {
    const summary = $("lock-summary");
    if (lock.error) {
      if (summary) summary.innerHTML = badge("ошибка чтения", "err");
      $("core-lock").innerHTML = empty(`Ошибка lock: ${lock.error}`, true);
      return;
    }
    if (!lock.present) {
      if (summary) summary.innerHTML = badge("не создан", "warn");
      $("core-lock").innerHTML = empty(
        "Lock ещё не создан. Выполните agent-core lock, чтобы зафиксировать версии и отпечатки профиля."
      );
      return;
    }
    if (summary) {
      summary.innerHTML = [
        badge(`создан: ${fmtTime(lock.generated)}`, ""),
        badge(`инструментов: ${lock.tools}`, ""),
        badge(`файлов профиля: ${lock.profile_files}`, ""),
        badge(`drift: ${lock.drift || 0}`, lock.drift ? "warn" : "ok"),
      ].join("");
    }
    const audit = lock.audit || [];
    const auditRows = audit.map((r) => ({
      cells: [
        { html: `<span class="cell-main">${esc(r.name)}</span>` },
        { html: esc(r.lock || "—"), cls: "mono-cell" },
        { html: esc(r.disk || "—"), cls: "mono-cell" },
        { html: badge(stateLabel(r.state), toneForState(r.state)) },
        { html: esc(r.note || "—"), cls: "path-cell" },
      ],
    }));
    const auditTable = tableHTML(
      ["Компонент", "Lock", "На диске", "Состояние", "Примечание"],
      auditRows,
      { caption: "Аудит lock", emptyText: "Строк аудита нет" }
    );
    const open = Number(lock.drift) > 0 ? " open" : "";
    $("core-lock").innerHTML = `
      <div class="chip-row" aria-label="Параметры lock">
        <span class="chip"><strong>создан</strong> ${esc(fmtTime(lock.generated))}</span>
        <span class="chip"><strong>инструментов</strong> ${esc(lock.tools)}</span>
        <span class="chip"><strong>файлов профиля</strong> ${esc(lock.profile_files)}</span>
      </div>
      <details class="inline-disclosure"${open}>
        <summary>Аудит lock <span class="muted">— ${audit.length} строк</span></summary>
        <div class="inline-disclosure-body">${auditTable}</div>
      </details>`;
  }

  function checkStatusLabel(status) {
    switch (status) {
      case "ok":
        return "успешно";
      case "failed":
        return "ошибка";
      case "timeout":
        return "таймаут";
      default:
        return status || "—";
    }
  }

  function checkResultHTML(r) {
    const tone = r.status === "ok" ? "ok" : (r.status === "failed" ? "err" : "warn");
    let html = `<span class="check-state is-${tone}">${badge(checkStatusLabel(r.status), tone)}<span class="mono muted">${esc(fmtDuration(r.duration_ms))}</span></span>`;
    if (r.tools) html += `<span class="check-detail">инструментов: ${esc(r.tools)}</span>`;
    if (r.detail) html += `<span class="check-detail">${esc(r.detail)}</span>`;
    if (r.error) html += `<span class="check-detail check-error">${esc(r.error)}</span>`;
    return html;
  }

  function renderToolChecks() {
    const toolChecks = [
      { id: "tesseract", name: "tesseract" },
      { id: "vision-lite", name: "vision-lite" },
    ];
    const rows = toolChecks.map((t) => ({
      cells: [
        {
          html: `<span class="cell-main mono">${esc(t.id)}</span>${t.name && t.name !== t.id ? `<span class="cell-sub">${esc(t.name)}</span>` : ""}`,
        },
        {
          html: `<span class="check-result" data-check-result="tool:${esc(t.id)}"><span class="muted">не проверено</span></span>`,
          label: "Результат",
          cls: "check-cell",
        },
        {
          html: `<button class="btn btn-small check-row-btn" type="button" data-check-kind="tool" data-check-id="${esc(t.id)}" data-check-area="tool" aria-label="Проверить ${esc(t.id)}">Проверить</button>`,
          label: "",
          cls: "action-cell",
        },
      ],
    }));
    $("core-tool-checks").innerHTML = `
      <div class="check-toolbar">
        <span class="muted small">doctor по требованию</span>
        <button class="btn btn-small btn-primary" type="button" data-check-kind="tool" data-check-area="tool">Проверить все</button>
      </div>
      ${tableHTML(["Инструмент", "Результат", ""], rows, { caption: "Ручные проверки инструментов" })}
      <div id="tool-status" class="check-status" role="status" aria-live="polite"></div>`;
  }

  function checkTargetsHTML(kind, items, area, emptyText) {
    if (!items.length) return empty(emptyText);
    const rows = items.map((it) => ({
      cells: [
        { html: `<span class="cell-main mono">${esc(it.id)}</span>`, cls: "mono-cell" },
        esc(it.name || "—"),
        { html: esc(it.command || "—"), cls: "path-cell" },
        { html: esc(it.args_count ?? 0), cls: "num-cell" },
        {
          html: `<span class="check-result" data-check-result="${kind}:${esc(it.id)}"><span class="muted">не проверено</span></span>`,
          label: "Проверка",
          cls: "check-cell",
        },
        {
          html: `<button class="btn btn-small check-row-btn" type="button" data-check-kind="${kind}" data-check-id="${esc(it.id)}" data-check-area="${area}" aria-label="Проверить ${esc(it.id)}">Проверить</button>`,
          label: "",
          cls: "action-cell",
        },
      ],
    }));
    return `
      <div class="check-toolbar">
        <span class="muted small">Ручной запуск проверки</span>
        <button class="btn btn-small btn-primary" type="button" data-check-kind="${kind}" data-check-area="${area}">Проверить все</button>
      </div>
      ${tableHTML(["ID", "Имя", "Команда", "Аргументов", "Проверка", ""], rows, {
        caption: `${kind.toUpperCase()} — ручная проверка`,
      })}
      <div id="${area}-status" class="check-status" role="status" aria-live="polite"></div>`;
  }

  function renderDSH(ov) {
    const agent = ov.agent || {};
    const profile = agent.profile || {};

    const profileSummary = $("dsh-profile-summary");
    if (profileSummary) {
      profileSummary.innerHTML = [
        profile.deployed
          ? badge(profile.in_sync ? "синхронно с шаблоном" : "есть отличия", profile.in_sync ? "ok" : "warn")
          : badge("не развёрнут", "warn"),
        badge(patchLabel(profile.patch_code, profile.patch_state), toneForState(profile.patch_code)),
      ].join("");
    }

    const depRows = (profile.dependencies || []).map((d) => ({
      cells: [
        { html: `<span class="cell-main mono">${esc(d.name)}</span>` },
        { html: esc(d.template || "—"), cls: "mono-cell" },
        { html: esc(d.live || "—"), cls: "mono-cell" },
        { html: badge(depStateLabel(d.status), toneForState(d.status)) },
      ],
    }));
    const bundles = profile.bundles || [];
    const bundleChips = bundles.length
      ? `<div class="chip-row" aria-label="Бандлы профиля">${bundles
          .map(
            (b) =>
              `<span class="chip"><strong>${esc(b.name)}</strong><span class="chip-muted">${esc(depStateLabel(b.status))}</span></span>`
          )
          .join("")}</div>`
      : empty("Бандлов нет");

    $("dsh-profile").innerHTML = `
      <dl class="path-list">
        <div class="path-item"><dt>Статус</dt><dd>${profile.deployed
          ? badge(profile.in_sync ? "синхронно с шаблоном" : "есть отличия", profile.in_sync ? "ok" : "warn")
          : badge("не развёрнут", "warn")}</dd></div>
        <div class="path-item"><dt>Патч DSH</dt><dd>${badge(patchLabel(profile.patch_code, profile.patch_state), toneForState(profile.patch_code))}</dd></div>
        <div class="path-item"><dt>Шаблон профиля</dt><dd class="mono">${esc(profile.template_path || "—")}</dd></div>
        <div class="path-item"><dt>Живой профиль</dt><dd class="mono">${esc(profile.live_path || "—")}</dd></div>
      </dl>
      <h3 class="subhead">Пакеты профиля</h3>
      ${
        depRows.length
          ? tableHTML(["Пакет", "Шаблон", "Живой", "Статус"], depRows, {
              caption: "Зависимости профиля DSH",
            })
          : empty("Зависимостей в профиле нет")
      }
      <h3 class="subhead">Бандлы</h3>
      ${bundleChips}
      <p class="profile-notice">Живой профиль пересобирается командами agent-core sync / render; правки в нём не сохраняются.</p>`;

    const mcp = agent.mcp || [];
    const lsp = agent.lsp || [];
    const mcpSummary = $("dsh-mcp-summary");
    if (mcpSummary) mcpSummary.innerHTML = badge(`серверов: ${mcp.length}`, mcp.length ? "" : "warn");
    $("dsh-mcp").innerHTML = checkTargetsHTML("mcp", mcp, "mcp", "MCP-серверы не настроены в шаблоне");
    const lspSummary = $("dsh-lsp-summary");
    if (lspSummary) lspSummary.innerHTML = badge(`серверов: ${lsp.length}`, lsp.length ? "" : "warn");
    $("dsh-lsp").innerHTML = checkTargetsHTML("lsp", lsp, "lsp", "LSP-серверы не настроены в шаблоне");

    const home = agent.home || {};
    $("dsh-home").innerHTML = `
      ${kv([
        ["DSH_HOME", `<span class="mono">${esc(home.path || "—")}</span>`],
        ["Состояние", home.exists ? badge("каталог есть", "ok") : badge("каталога нет", "warn")],
      ])}
      <dl class="home-stats">
        <div class="home-stat"><dt>Сессии</dt><dd>${esc(home.sessions ?? 0)}</dd></div>
        <div class="home-stat"><dt>Хранилища</dt><dd>${esc(home.storages ?? 0)}</dd></div>
        <div class="home-stat"><dt>Вложения</dt><dd>${esc(home.attachments ?? 0)}</dd></div>
      </dl>
      <p class="note">Считаются только записи в каталогах; содержимое сессий, токены и ключи не показываются.</p>`;

    const af = agent.agents_file || {};
    $("dsh-agents").innerHTML = kv([
      ["Файл в конфиге", `<span class="mono">${esc(af.path || "—")}</span>`],
      ["Ссылка в DSH", `<span class="mono">${esc(af.live_path || "—")}</span>`],
      ["Состояние", badge(fileStateLabel(af.state), toneForState(af.state))],
      ["Наличие", af.exists ? badge(`есть, ${fmtBytes(af.size)}`, "ok") : badge("нет", "warn")],
    ]);

    renderSkills(agent.skills || {});
  }

  function renderSkills(skills) {
    const items = skills.items || [];
    const skillsSummary = $("dsh-skills-summary");
    if (skillsSummary) {
      skillsSummary.innerHTML = [
        badge(`скиллов: ${skills.count ?? items.length}`, "accent"),
        badge(`ссылка DSH: ${fileStateLabel(skills.state)}`, toneForState(skills.state)),
      ].join("");
    }
    const paths = skills.error
      ? ""
      : `
      <dl class="kv">
        <dt>Каталог конфига</dt><dd class="mono">${esc(skills.path || "—")}</dd>
        <dt>Ссылка в DSH</dt><dd class="mono">${esc(skills.live_path || "—")}</dd>
      </dl>`;
    const error = skills.error ? empty(`Ошибка чтения скиллов: ${skills.error}`, true) : "";
    if (!items.length) {
      $("dsh-skills").innerHTML = `${error}${paths}${empty("Скиллов пока нет")}`;
      return;
    }
    const grid = items
      .map((s) => {
        const text = `${s.name || ""} ${s.group || ""}`.toLowerCase();
        return `<div class="skill" data-skill-text="${esc(text)}"><span class="skill-name">${esc(s.name)}</span><span class="skill-group">${esc(s.group || "общий")}</span></div>`;
      })
      .join("");
    $("dsh-skills").innerHTML = `
      ${error}
      ${paths}
      <div class="skills-toolbar">
        <label class="search-field" for="skill-search">
          <span class="visually-hidden">Поиск по скиллам</span>
          ${ICONS.search}
          <input id="skill-search" class="input" type="search" placeholder="Поиск: имя или группа…" value="${esc(state.skillQuery)}" autocomplete="off">
        </label>
        <span id="skill-count" class="table-count" aria-live="polite"></span>
      </div>
      <div id="skills-grid" class="skills-grid" aria-label="Список скиллов">${grid}</div>
      <p id="skills-empty" class="empty" hidden>Ничего не найдено — измените запрос.</p>`;

    const search = $("skill-search");
    if (search) {
      search.addEventListener("input", (event) => {
        state.skillQuery = event.target.value;
        applySkillFilter();
      });
    }
    applySkillFilter();
  }

  function applySkillFilter() {
    const items = [...document.querySelectorAll("#skills-grid .skill")];
    if (!items.length) return;
    const query = state.skillQuery.trim().toLowerCase();
    let visible = 0;
    for (const item of items) {
      const ok = !query || (item.dataset.skillText || "").includes(query);
      item.hidden = !ok;
      if (ok) visible += 1;
    }
    const count = $("skill-count");
    if (count) count.textContent = `видно ${visible} из ${items.length}`;
    const emptyRow = $("skills-empty");
    if (emptyRow) emptyRow.hidden = visible !== 0;
  }

  function renderAll(ov) {
    state.overview = ov;
    state.checks = { mcp: new Map(), lsp: new Map(), tool: new Map() };
    renderHero(ov);
    renderCore(ov);
    renderDSH(ov);
  }

  function showFatalError(message) {
    setHealthPill("Нет данных", "err");
    setBanner(
      `<div class="banner-title">Не удалось загрузить панель</div><div>${esc(message)}</div><div class="small muted">Убедитесь, что agent-core web запущен, и нажмите «Обновить».</div>`,
      true
    );
    const context = $("overview-context");
    if (context) context.textContent = "Данные недоступны.";
    const metrics = $("metrics");
    if (metrics) metrics.innerHTML = "";
    const ids = [
      "core-binary",
      "core-components",
      "core-tools",
      "core-tool-checks",
      "core-lock",
      "core-paths",
      "dsh-profile",
      "dsh-mcp",
      "dsh-lsp",
      "dsh-home",
      "dsh-agents",
      "dsh-skills",
    ];
    for (const id of ids) {
      const el = $(id);
      if (el) el.innerHTML = empty(`Нет данных: ${message}`, true);
    }
  }

  async function loadOverview() {
    const btn = $("refresh");
    const label = btn?.querySelector(".btn-label");
    if (btn) {
      btn.disabled = true;
      btn.setAttribute("aria-busy", "true");
    }
    if (label) label.textContent = "Обновляю…";
    const main = $("main");
    if (main) main.setAttribute("aria-busy", "true");
    try {
      const res = await fetch("/api/overview", { headers: { Accept: "application/json" } });
      let data = null;
      try {
        data = await res.json();
      } catch {
        data = null;
      }
      if (!res.ok) throw new Error(data?.error || `HTTP ${res.status}`);
      renderAll(data);
    } catch (err) {
      const msg = err && err.message ? err.message : String(err);
      if (state.overview) {
        setHealthPill("Устарело", "err");
        setBanner(
          `<div class="banner-title">Не удалось обновить данные</div><div>${esc(msg)}</div><div class="small muted">Показаны данные прошлой загрузки.</div>`,
          true
        );
      } else {
        showFatalError(msg);
      }
    } finally {
      if (btn) {
        btn.disabled = false;
        btn.removeAttribute("aria-busy");
      }
      if (label) label.textContent = "Обновить";
      if (main) main.removeAttribute("aria-busy");
    }
  }

  function updateTabsUI() {
    const tabs = [...document.querySelectorAll('[role="tab"][data-tab]')];
    for (const btn of tabs) {
      const active = btn.dataset.tab === state.tab;
      btn.setAttribute("aria-selected", active ? "true" : "false");
      btn.tabIndex = active ? 0 : -1;
      const panel = document.getElementById(btn.getAttribute("aria-controls") || `panel-${btn.dataset.tab}`);
      if (panel) panel.hidden = !active;
    }
    const meta = TAB_META[state.tab] || {
      eyebrow: `agent-core / ${state.tab}`,
      title: state.tab,
      subtitle: "Данные раздела",
    };
    const eyebrow = $("page-eyebrow");
    const title = $("page-title");
    const subtitle = $("page-subtitle");
    if (eyebrow) eyebrow.textContent = meta.eyebrow;
    if (title) title.textContent = meta.title;
    if (subtitle) subtitle.textContent = meta.subtitle;
    document.title = `${meta.title} — agent-core`;
  }

  function selectTab(name, focus = false) {
    const tabs = [...document.querySelectorAll('[role="tab"][data-tab]')];
    if (!tabs.some((btn) => btn.dataset.tab === name)) name = "core";
    state.tab = name;
    updateTabsUI();
    if (location.hash !== `#${name}`) {
      history.replaceState(null, "", `${location.pathname}${location.search}#${name}`);
    }
    if (focus) {
      const active = tabs.find((btn) => btn.dataset.tab === name);
      if (active) active.focus();
    }
  }

  function setupTabs() {
    const tabs = [...document.querySelectorAll('[role="tab"][data-tab]')];
    const tablist = document.querySelector(".tablist");
    const syncOrientation = () => {
      if (!tablist) return;
      const horizontal = window.matchMedia && window.matchMedia("(max-width: 900px)").matches;
      tablist.setAttribute("aria-orientation", horizontal ? "horizontal" : "vertical");
    };
    syncOrientation();
    window.addEventListener("resize", syncOrientation);
    tabs.forEach((btn, index) => {
      btn.addEventListener("click", () => selectTab(btn.dataset.tab));
      btn.addEventListener("keydown", (event) => {
        let next = null;
        if (event.key === "ArrowRight" || event.key === "ArrowDown") next = (index + 1) % tabs.length;
        if (event.key === "ArrowLeft" || event.key === "ArrowUp") next = (index - 1 + tabs.length) % tabs.length;
        if (event.key === "Home") next = 0;
        if (event.key === "End") next = tabs.length - 1;
        if (next === null) return;
        event.preventDefault();
        selectTab(tabs[next].dataset.tab, true);
      });
    });
    const initial = location.hash.replace(/^#/, "");
    selectTab(initial && tabs.some((btn) => btn.dataset.tab === initial) ? initial : state.tab);
    window.addEventListener("hashchange", () => {
      const name = location.hash.replace(/^#/, "");
      if (name && name !== state.tab && tabs.some((btn) => btn.dataset.tab === name)) {
        selectTab(name);
      }
    });
  }

  function applyTheme(theme) {
    document.documentElement.dataset.theme = theme;
    const btn = $("theme-toggle");
    if (!btn) return;
    const next = theme === "light" ? "тёмную" : "светлую";
    btn.setAttribute("aria-label", `Переключить на ${next} тему`);
    btn.title = `Переключить на ${next} тему`;
  }

  function initTheme() {
    let saved = null;
    try {
      saved = localStorage.getItem(THEME_KEY);
    } catch {
      saved = null;
    }
    const prefersLight = window.matchMedia && window.matchMedia("(prefers-color-scheme: light)").matches;
    const initial = saved === "dark" || saved === "light" ? saved : (prefersLight ? "light" : "dark");
    applyTheme(initial);
    const btn = $("theme-toggle");
    if (!btn) return;
    btn.addEventListener("click", () => {
      const current = document.documentElement.dataset.theme === "light" ? "light" : "dark";
      const next = current === "light" ? "dark" : "light";
      applyTheme(next);
      try {
        localStorage.setItem(THEME_KEY, next);
      } catch {
        /* localStorage недоступен — тема останется только на эту сессию */
      }
    });
  }

  function setAreaControlsBusy(area, busy) {
    document.querySelectorAll(`[data-check-area="${area}"]`).forEach((btn) => {
      btn.disabled = busy;
    });
  }

  function updateCheckRows(kind) {
    const map = state.checks[kind];
    if (!map) return;
    document.querySelectorAll("[data-check-result]").forEach((el) => {
      const key = el.dataset.checkResult || "";
      const sep = key.indexOf(":");
      if (sep < 0 || key.slice(0, sep) !== kind) return;
      const id = key.slice(sep + 1);
      const result = map.get(id);
      el.innerHTML = result ? checkResultHTML(result) : '<span class="muted">не проверено</span>';
    });
  }

  async function runChecks(kind, id, area) {
    if (state.busyAreas.has(area)) return;
    const map = state.checks[kind] || (state.checks[kind] = new Map());
    state.busyAreas.add(area);
    setAreaControlsBusy(area, true);
    if (id) map.delete(id);
    else map.clear();

    const statusEl = $(`${area}-status`);
    if (statusEl) {
      statusEl.className = "check-status";
      statusEl.textContent = id ? `Проверяю ${id}…` : "Проверяю…";
    }

    document.querySelectorAll("[data-check-result]").forEach((el) => {
      const key = el.dataset.checkResult || "";
      const sep = key.indexOf(":");
      if (sep < 0 || key.slice(0, sep) !== kind) return;
      const target = key.slice(sep + 1);
      if (!id || target === id) {
        el.innerHTML = '<span class="check-state"><span class="spinner" aria-hidden="true"></span> проверяю…</span>';
      }
    });

    try {
      const payload = { kind };
      if (id) payload.id = id;
      const res = await fetch("/api/check", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(payload),
      });
      let data = null;
      try {
        data = await res.json();
      } catch {
        data = null;
      }
      if (!res.ok) {
        const errMsg = data?.error || `HTTP ${res.status}`;
        throw new Error(errMsg);
      }
      for (const result of data.results || []) {
        const rid = result.id || id;
        if (rid) map.set(rid, result);
      }
      updateCheckRows(kind);
      if (statusEl) {
        statusEl.textContent = `Проверка завершена: успешно ${Number(data.ok) || 0}, с ошибкой ${Number(data.failed) || 0}.`;
      }
    } catch (err) {
      const msg = err && err.message ? err.message : String(err);
      if (id) {
        map.set(id, { kind, id, status: "failed", error: msg, duration_ms: 0 });
      }
      updateCheckRows(kind);
      if (statusEl) {
        statusEl.className = "check-status is-error";
        statusEl.textContent = `Не удалось выполнить проверку: ${msg}`;
      }
    } finally {
      state.busyAreas.delete(area);
      setAreaControlsBusy(area, false);
    }
  }

  function setupChecks() {
    document.addEventListener("click", (event) => {
      const btn = event.target.closest("button[data-check-kind]");
      if (!btn) return;
      const kind = btn.dataset.checkKind;
      const id = btn.dataset.checkId || "";
      const area = btn.dataset.checkArea || kind;
      runChecks(kind, id, area);
    });
  }

  function init() {
    initTheme();
    setupTabs();
    setupChecks();
    $("refresh").addEventListener("click", loadOverview);
    loadOverview();
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})();
