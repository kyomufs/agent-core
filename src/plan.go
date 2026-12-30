package main

import (
	"fmt"
	"io"
	"os"
)

// planItem — одна строка плана: что за компонент, чего ждём и что делаем.
type planItem struct {
	Component string `json:"component"`
	Type      string `json:"type"`
	Want      string `json:"want,omitempty"`
	Have      string `json:"have,omitempty"`
	State     string `json:"state"`
	Action    string `json:"action,omitempty"`
}

// collectRow — хук, через который status отдаёт строки плану.
var collectRow func(name, kind, want, have, state string)

func actionFor(state string) string {
	switch state {
	case "MISSING":
		return "добавить"
	case "DRIFT":
		return "обновить"
	default:
		return ""
	}
}

// statusItems прогоняет status в коллектор и возвращает строки.
func statusItems(root string) []planItem {
	var items []planItem
	collectRow = func(name, kind, want, have, state string) {
		items = append(items, planItem{
			Component: name,
			Type:      kind,
			Want:      want,
			Have:      have,
			State:     state,
			Action:    actionFor(state),
		})
	}
	defer func() { collectRow = nil }()
	old := statusOut
	statusOut = io.Discard
	defer func() { statusOut = old }()
	// Расхождения — не ошибка: план их и описывает.
	_, _ = cmdStatus(root, nil)
	return items
}

// profileSummary — расхождения профиля и состояние cordis.patch.yml.
func profileSummary(root string) (manifestDiff, patchState, error) {
	tpl, err := loadJSON(templateManifest(root))
	if err != nil {
		return manifestDiff{}, patchMissing, err
	}
	live, err := loadJSON(liveManifest(root))
	if err != nil {
		if os.IsNotExist(err) {
			return manifestDiff{}, patchMissing, nil
		}
		return manifestDiff{}, patchMissing, err
	}
	st, err := classifyPatch(root)
	if err != nil {
		return manifestDiff{}, patchMissing, err
	}
	return diffManifests(tpl, live), st, nil
}

// profileJSON — машинное описание расхождений профиля.
func profileJSON(d manifestDiff, st patchState) map[string]any {
	versions := make([]map[string]string, 0, len(d.versionDiff))
	for _, v := range d.versionDiff {
		versions = append(versions, map[string]string{"name": v.name, "live": v.live, "template": v.tpl})
	}
	return map[string]any{
		"missing_deps":    d.missingDeps,
		"extra_deps":      d.extraDeps,
		"version_drift":   versions,
		"missing_bundles": d.missingBundles,
		"extra_bundles":   d.extraBundles,
		"patch":           patchStateName(st),
		"in_sync":         d.empty() && st == patchSame,
	}
}

// cmdPlan — read-only: показывает, что сделает sync.
func cmdPlan(root string, args []string) error {
	items := statusItems(root)
	d, st, err := profileSummary(root)
	if err != nil {
		return err
	}

	changes := 0
	for _, it := range items {
		if it.Action != "" {
			changes++
		}
	}
	// Состав профиля DSH живёт своей жизнью (плагин-менеджер): расхождение
	// с шаблоном — норма, а не работа для sync. Считаем только отсутствие.
	if st != patchSame && st != patchMissing {
		changes++
	}

	if gFlags.json {
		return emitJSON(map[string]any{
			"root":         root,
			"changes":      changes,
			"components":   items,
			"profile":      profileJSON(d, st),
			"profile_note": "живой package.json — источник истины DSH; расхождение с шаблоном нормально",
		})
	}

	info("план: %s", root)
	for _, it := range items {
		if it.Action != "" {
			fmt.Printf("  %-22s %-7s %s\n", it.Component, it.Type, it.Action)
		}
	}
	if !d.empty() {
		fmt.Printf("  %-22s %-7s %s (зависимости: нет %d, лишних %d, версий %d; бандлы: нет %d, лишних %d)\n",
			"профиль", "заметка", "отличается от шаблона — норма, владелец DSH",
			len(d.missingDeps), len(d.extraDeps), len(d.versionDiff),
			len(d.missingBundles), len(d.extraBundles))
	}
	if st != patchSame && st != patchMissing {
		fmt.Printf("  %-22s %-7s обновить (%s)\n", "cordis.patch.yml", "file", patchStateName(st))
	}
	if changes == 0 {
		info("изменений нет — всё сходится")
		return nil
	}
	return driftErr("план: %d изменени(й) — применить: agent-core sync", changes)
}

// cmdStatusJSON — status для машин.
func cmdStatusJSON(root string) error {
	items := statusItems(root)
	drift := 0
	for _, it := range items {
		if it.State != "ok" {
			drift++
		}
	}
	if err := emitJSON(map[string]any{
		"root":       root,
		"components": items,
		"drift":      drift,
	}); err != nil {
		return err
	}
	if drift > 0 {
		return driftErr("status: %d расхождени(й)", drift)
	}
	return nil
}
