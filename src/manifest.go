package main

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Manifest — manifest/tools.yaml.
type Manifest struct {
	Version  int `yaml:"version"`
	Runtimes struct {
		Node   string `yaml:"node"`
		Python string `yaml:"python"`
		Go     string `yaml:"go"`
	} `yaml:"runtimes"`
	Tools []Tool `yaml:"tools"`
}

// Tool — один инструмент. Kind решает, как он ставится:
//
//	uv     — venv в tools/<name>/venv, пакет из PyPI
//	npm    — node_modules в tools/<name>, пакет из npm
//	binary  — один файл с URL (шаблон {version})
//	release — архив релиза (gz/tar.gz/zip): распаковать в tools/<name>/<version>
//	go      — go install <package>@<version> (нужен тулчейн из runtimes.go)
//	link    — симлинк на уже существующий путь (временный компромисс)
type Tool struct {
	Name     string            `yaml:"name"`
	Provider string            `yaml:"provider"`
	Kind     string            `yaml:"kind"`
	Package  string            `yaml:"package"`
	Version  string            `yaml:"version"`
	Bin      string            `yaml:"bin"`
	Bins     []string          `yaml:"bins"`
	Extra    []string          `yaml:"extra"`
	URL      string            `yaml:"url"`
	From     string            `yaml:"from"`
	MCP      bool              `yaml:"mcp"`
	Env      map[string]string `yaml:"env"`
	// release: архив и распаковка.
	Archive string `yaml:"archive"`
	SHA256  string `yaml:"sha256"`
	Member  string `yaml:"member"`
	Strip   int    `yaml:"strip"`
	// npm: браузеры playwright, которые надо скачать после установки.
	Browsers []string `yaml:"browsers"`
}

func LoadManifest(root string) (*Manifest, error) {
	path := layoutFor(root).manifest()
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := yaml.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if m.Version != 1 {
		return nil, fmt.Errorf("%s: неизвестная версия манифеста %d", path, m.Version)
	}
	return &m, nil
}

func (t Tool) provider() string {
	if t.Provider == "" {
		return "agent"
	}
	return t.Provider
}

func (t Tool) targetBin(root string) string {
	if t.Bin != "" {
		return t.Bin
	}
	if len(t.Bins) > 0 {
		return t.Bins[0]
	}
	return t.Name
}

// byMCP — инструменты-бинарники, упомянутые в шаблоне DSH.
func (m *Manifest) mcpTools() map[string]bool {
	if m == nil {
		return nil
	}
	res := map[string]bool{}
	for _, t := range m.Tools {
		if t.MCP {
			res[t.targetBin("")] = true
		}
	}
	return res
}
