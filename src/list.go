package main

import (
	"fmt"
	"path/filepath"
)

// cmdList показывает, что из манифеста уже стоит.
type listRow struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Provider string `json:"provider"`
	Manager  string `json:"manager"`
	Version  string `json:"version"`
	Status   string `json:"status"`
	Path     string `json:"path"`
}

func cmdList(root string, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("list не принимает аргументов (глобальные: --json)")
	}
	m, err := LoadManifest(root)
	if err != nil {
		return err
	}
	tplBins := templateBins(root)
	missing := 0
	rows := make([]listRow, 0, len(m.Tools))
	for _, t := range m.Tools {
		info := resolveTool(root, m, t, tplBins)
		status := "ok"
		if !info.Exists {
			status = "MISSING"
			missing++
		}
		rows = append(rows, listRow{
			Name: t.Name, Kind: t.Kind, Provider: info.Provider, Manager: info.Manager,
			Version: info.Version, Status: status, Path: info.Path,
		})
	}
	if gFlags.json {
		if err := emitJSON(rows); err != nil {
			return err
		}
	} else {
		fmt.Printf("%-16s %-8s %-10s %-14s %-10s %-8s %s\n", "NAME", "KIND", "PROVIDER", "MANAGER", "VERSION", "STATUS", "PATH")
		for _, r := range rows {
			fmt.Printf("%-16s %-8s %-10s %-14s %-10s %-8s %s\n", r.Name, r.Kind, r.Provider, managerLabel(r.Manager), r.Version, r.Status, r.Path)
		}
	}
	if missing > 0 {
		return fmt.Errorf("не хватает %d инструментов — запусти agent-core sync", missing)
	}
	return nil
}

func toolPath(root string, t Tool) string {
	l := layoutFor(root)
	if t.provider() == "nix" {
		if p, ok := findInPath(root, t.targetBin(root)); ok {
			return p
		}
		return ""
	}
	switch t.Kind {
	case "uv":
		return l.dataPath("tools", t.Name, "venv", "bin", t.Bin)
	case "npm":
		return l.dataPath("tools", t.Name, "node_modules", ".bin", t.Bin)
	case "binary":
		return l.dataPath("tools", t.Name, t.Version, t.Bin)
	case "release", "go":
		return l.dataPath("tools", t.Name, t.Version)
	case "link":
		if t.Bin != "" {
			return l.dataPath("bin", t.Bin)
		}
		return l.dataPath("bin", filepath.Base(t.From))
	}
	return ""
}
