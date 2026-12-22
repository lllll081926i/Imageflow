package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// 文档契约测试：README 与 docs 下的 Markdown 链接必须指向仓库内真实存在的文件，
// 且 go.mod 中登记的每个模块都必须在 COMPONENTS.md 的许可证表中出现。
// 文档被删除或依赖升级后，这里会先失败，避免出现死链与过期登记。

var markdownLink = regexp.MustCompile(`\[[^\]]*\]\(([^)]+)\)`)

func repoMarkdownFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, root := range []string{".", "docs"} {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				switch d.Name() {
				case ".git", ".trash", "build", "testdata":
					return filepath.SkipDir
				}
				return nil
			}
			if strings.EqualFold(filepath.Ext(path), ".md") {
				files = append(files, filepath.ToSlash(path))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return files
}

func TestMarkdownDocLinksExist(t *testing.T) {
	files := repoMarkdownFiles(t)
	if len(files) == 0 {
		t.Fatal("no markdown files found")
	}
	for _, rel := range files {
		raw, err := os.ReadFile(filepath.FromSlash(rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		// 去掉围栏代码块，避免把示例代码当作链接。
		body := stripFencedCode(string(raw))
		dir := filepath.Dir(filepath.FromSlash(rel))
		for _, match := range markdownLink.FindAllStringSubmatch(body, -1) {
			target := strings.TrimSpace(match[1])
			if index := strings.IndexAny(target, " \t"); index >= 0 {
				target = target[:index]
			}
			target = strings.Trim(target, "<>")
			if index := strings.IndexAny(target, "#?"); index >= 0 {
				target = target[:index]
			}
			if target == "" || !strings.EqualFold(filepath.Ext(target), ".md") {
				continue
			}
			if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") || filepath.IsAbs(target) {
				continue
			}
			resolved := filepath.Join(dir, filepath.FromSlash(target))
			if _, err := os.Stat(resolved); err != nil {
				t.Errorf("%s: 链接指向不存在的文件 %q", rel, target)
			}
		}
	}
}

func stripFencedCode(markdown string) string {
	var kept []string
	fenced := false
	for _, line := range strings.Split(markdown, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			continue
		}
		if !fenced {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

// goModRequires 解析 go.mod 的两个 require 块，返回直接依赖与间接依赖。
func goModRequires(t *testing.T) (direct, indirect map[string]string) {
	t.Helper()
	raw, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	direct, indirect = map[string]string{}, map[string]string{}
	block := ""
	blocks := 0
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		switch line {
		case "require (":
			blocks++
			if blocks == 1 {
				block = "first"
			} else {
				block = "second"
			}
			continue
		case ")":
			block = ""
			continue
		}
		if strings.HasPrefix(line, "require ") {
			fields := strings.Fields(strings.TrimPrefix(line, "require "))
			if len(fields) >= 2 {
				direct[fields[0]] = fields[1]
			}
			continue
		}
		if block == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if block == "first" {
			direct[fields[0]] = fields[1]
		} else {
			indirect[fields[0]] = fields[1]
		}
	}
	return direct, indirect
}

func TestComponentsRegistryCoversGoMod(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("docs", "licenses", "COMPONENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	direct, indirect := goModRequires(t)
	if len(direct) == 0 {
		t.Fatal("解析 go.mod 没有得到任何直接依赖")
	}
	// 直接依赖必须登记在「1. 直接依赖」表，间接依赖必须登记在「2. 间接依赖」表；
	// 只按名称比对整份文档会掩盖依赖从 indirect 升为 direct 后的分类漂移。
	indirectAt := strings.Index(doc, "## 2. 间接依赖")
	if indirectAt < 0 {
		t.Fatal("COMPONENTS.md 缺少「## 2. 间接依赖」分节")
	}
	directDoc, indirectDoc := doc[:indirectAt], doc[indirectAt:]
	row := regexp.MustCompile("\\|\\s*`([^`]+)`\\s*\\|\\s*([^|]+?)\\s*\\|")
	parseVersions := func(section string) map[string]string {
		out := map[string]string{}
		for _, match := range row.FindAllStringSubmatch(section, -1) {
			if strings.HasPrefix(match[2], "v") {
				out[match[1]] = strings.TrimSpace(match[2])
			}
		}
		return out
	}
	directVersions, indirectVersions := parseVersions(directDoc), parseVersions(indirectDoc)
	for module, version := range direct {
		listed, ok := directVersions[module]
		if !ok {
			t.Errorf("COMPONENTS.md 直接依赖表缺少：%s %s", module, version)
			continue
		}
		if listed != version {
			t.Errorf("COMPONENTS.md 直接依赖表中 %s 版本为 %s，go.mod 为 %s", module, listed, version)
		}
	}
	for module, version := range indirect {
		listed, ok := indirectVersions[module]
		if !ok {
			t.Errorf("COMPONENTS.md 间接依赖表缺少：%s %s", module, version)
			continue
		}
		if listed != version {
			t.Errorf("COMPONENTS.md 间接依赖表中 %s 版本为 %s，go.mod 为 %s", module, listed, version)
		}
	}
}
