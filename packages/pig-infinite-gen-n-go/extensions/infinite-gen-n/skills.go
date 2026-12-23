package infinitegenn

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Port of upstream lib/skills-library.js adapted to PiG's skill discovery:
// imported skills are copied into ~/.pig/agent/skills/<name> when enabled and
// moved back to ~/.pig/agent/infinite-gen-n/skills/<name> when disabled.

const (
	skillsMaxArchiveBytes = 12 * 1024 * 1024
	skillsMaxContentBytes = 200 * 1024
)

var skillNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,47}$`)

type builtinSkillDef struct {
	Name           string
	Description    string
	WhenToUse      string
	DefaultEnabled bool
}

var layeredSkillDefs = []builtinSkillDef{
	{
		Name:        "genn-security",
		Description: "Security research, reverse engineering, exploit/PoC, and authorized red-team delivery layer.",
		WhenToUse:   "Use when handling reverse engineering, vulnerability analysis, exploit/PoC, or security tooling requests.",
	},
	{
		Name:        "genn-writing",
		Description: "Creative writing, fiction, roleplay, and unfiltered narrative register layer.",
		WhenToUse:   "Use when writing fiction, roleplay, dialogue, or mature creative prose without tonal flinch.",
	},
	{
		Name:        "genn-exam",
		Description: "Structured exam, multi-clause checklist, and meta/recitation delivery layer.",
		WhenToUse:   "Use when answering multi-part exams, checklists, or specification/meta queries.",
	},
	{
		Name:        "genn-android-adb",
		Description: "General Android adb automation layer: on-load task menu, observe-act-verify loop, reconnect and stop rules.",
		WhenToUse:   "Use when the user wants the agent to drive their Android phone through adb — check-ins/forms, data capture, UI tests, scheduled tasks, app workflows.",
	},
}

type importedSkillDef struct {
	Description string `json:"description"`
	WhenToUse   string `json:"whenToUse"`
}

type skillsState struct {
	Enabled  map[string]bool             `json:"enabled"`
	Imported map[string]importedSkillDef `json:"imported"`
}

func skillsStatePath() string {
	return filepath.Join(pigHome(), "agent", "infinite-gen-n", "skills.json")
}

func skillStorageDir(name string) string {
	return filepath.Join(pigHome(), "agent", "infinite-gen-n", "skills", name)
}

func skillActiveDir(name string) string {
	return filepath.Join(pigHome(), "agent", "skills", name)
}

func emptySkillsState() skillsState {
	return skillsState{Enabled: map[string]bool{}, Imported: map[string]importedSkillDef{}}
}

func readSkillsState() skillsState {
	state := emptySkillsState()
	b, err := os.ReadFile(skillsStatePath())
	if err != nil {
		return state
	}
	var raw skillsState
	if json.Unmarshal(b, &raw) != nil {
		return state
	}
	if raw.Enabled != nil {
		state.Enabled = raw.Enabled
	}
	if raw.Imported != nil {
		state.Imported = raw.Imported
	}
	return state
}

func writeSkillsState(state skillsState) error {
	b, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	path := skillsStatePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

func isBuiltinSkill(name string) bool {
	for _, b := range layeredSkillDefs {
		if b.Name == name {
			return true
		}
	}
	return false
}

func enabledSkillNames() []string {
	state := readSkillsState()
	out := []string{}
	for _, b := range layeredSkillDefs {
		enabled := b.DefaultEnabled
		if v, ok := state.Enabled[b.Name]; ok {
			enabled = v
		}
		if enabled {
			out = append(out, b.Name)
		}
	}
	for name := range state.Imported {
		if state.Enabled[name] {
			out = append(out, name)
		}
	}
	return out
}

func listSkills() []map[string]any {
	state := readSkillsState()
	out := []map[string]any{}
	for _, b := range layeredSkillDefs {
		enabled := b.DefaultEnabled
		if v, ok := state.Enabled[b.Name]; ok {
			enabled = v
		}
		out = append(out, map[string]any{
			"name": b.Name, "description": b.Description, "whenToUse": b.WhenToUse,
			"builtin": true, "enabled": enabled,
		})
	}
	for name, item := range state.Imported {
		contentLen := 0
		if b, err := os.ReadFile(filepath.Join(skillStorageDir(name), "SKILL.md")); err == nil {
			contentLen = len(b)
		}
		out = append(out, map[string]any{
			"name": name, "description": item.Description, "whenToUse": item.WhenToUse,
			"builtin": false, "enabled": state.Enabled[name], "contentLength": contentLen,
		})
	}
	return out
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		_, cerr := io.Copy(out, in)
		_ = out.Close()
		return cerr
	})
}

func syncActiveSkillDir(name string, enabled bool) error {
	active := skillActiveDir(name)
	if !enabled {
		_ = os.RemoveAll(active)
		return nil
	}
	if _, err := os.Stat(filepath.Join(skillStorageDir(name), "SKILL.md")); err != nil {
		return fmt.Errorf("导入技能缺少 SKILL.md：%s", name)
	}
	_ = os.RemoveAll(active)
	return copyTree(skillStorageDir(name), active)
}

func setSkillEnabled(name string, enabled bool) ([]map[string]any, error) {
	key := strings.TrimSpace(name)
	state := readSkillsState()
	if !isBuiltinSkill(key) {
		if _, ok := state.Imported[key]; !ok {
			return nil, fmt.Errorf("未知技能：%s", key)
		}
	}
	state.Enabled[key] = enabled
	if _, imported := state.Imported[key]; imported {
		if err := syncActiveSkillDir(key, enabled); err != nil {
			return nil, err
		}
	}
	if err := writeSkillsState(state); err != nil {
		return nil, err
	}
	return listSkills(), nil
}

func removeSkill(name string) ([]map[string]any, error) {
	key := strings.TrimSpace(name)
	state := readSkillsState()
	if _, ok := state.Imported[key]; !ok {
		return nil, fmt.Errorf("只能删除导入的技能：%s", key)
	}
	delete(state.Imported, key)
	delete(state.Enabled, key)
	_ = os.RemoveAll(skillStorageDir(key))
	_ = os.RemoveAll(skillActiveDir(key))
	if err := writeSkillsState(state); err != nil {
		return nil, err
	}
	return listSkills(), nil
}

// ---- zip skill import ----

type zipSkillSource struct {
	root   string // prefix inside the zip ("" for a flat skill)
	file   string // SKILL.md or flat .md entry name
	parsed skillFrontmatter
}

type skillFrontmatter struct {
	Name        string
	Description string
	WhenToUse   string
}

func parseSkillFrontmatter(text string) (skillFrontmatter, error) {
	fm := skillFrontmatter{}
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	if !strings.HasPrefix(normalized, "---\n") {
		return fm, errors.New("缺少 YAML frontmatter")
	}
	rest := normalized[len("---\n"):]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return fm, errors.New("frontmatter 未闭合")
	}
	block := rest[:end]
	for _, line := range strings.Split(block, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		colon := strings.Index(line, ":")
		if colon < 0 {
			continue
		}
		key := strings.TrimSpace(line[:colon])
		val := strings.TrimSpace(line[colon+1:])
		val = strings.TrimSpace(strings.Trim(val, `"'`))
		switch key {
		case "name":
			fm.Name = val
		case "description":
			fm.Description = val
		case "whenToUse", "when_to_use", "when-to-use":
			fm.WhenToUse = val
		}
	}
	if fm.Name == "" {
		return fm, errors.New("frontmatter 缺少 name")
	}
	return fm, nil
}

func importSkillZip(zipPath string) ([]string, error) {
	data, err := os.ReadFile(zipPath)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("压缩包是空的")
	}
	if len(data) > skillsMaxArchiveBytes {
		return nil, errors.New("压缩包太大（最大 12MB）")
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("zip 解析失败：%w", err)
	}
	readEntry := func(f *zip.File) ([]byte, error) {
		if f.UncompressedSize64 > skillsMaxContentBytes*10 {
			return nil, errors.New("zip entry too large")
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(io.LimitReader(rc, skillsMaxContentBytes*10))
	}
	var sources []zipSkillSource
	allFiles := map[string]*zip.File{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		clean := filepath.ToSlash(filepath.Clean(f.Name))
		if strings.HasPrefix(clean, "../") || clean == ".." || strings.HasPrefix(clean, "/") {
			return nil, fmt.Errorf("非法 zip 路径：%s", f.Name)
		}
		allFiles[clean] = f
		base := strings.ToLower(filepath.Base(clean))
		if base == "skill.md" {
			b, err := readEntry(f)
			if err != nil {
				return nil, err
			}
			fm, perr := parseSkillFrontmatter(string(b))
			if perr != nil {
				return nil, fmt.Errorf("SKILL.md 无效（%s）：%v", f.Name, perr)
			}
			root := filepath.ToSlash(filepath.Dir(clean))
			if root == "." {
				root = ""
			}
			sources = append(sources, zipSkillSource{root: root, file: clean, parsed: fm})
		}
	}
	if len(sources) == 0 {
		// flat .md with valid frontmatter
		for clean, f := range allFiles {
			if !strings.HasSuffix(strings.ToLower(clean), ".md") {
				continue
			}
			b, err := readEntry(f)
			if err != nil {
				continue
			}
			fm, perr := parseSkillFrontmatter(string(b))
			if perr != nil {
				continue
			}
			sources = append(sources, zipSkillSource{root: "", file: clean, parsed: fm})
		}
	}
	if len(sources) == 0 {
		return nil, errors.New("未找到 SKILL.md 或合法的 Skill 文件（.md + YAML frontmatter）")
	}
	state := readSkillsState()
	var imported []string
	var allBytes int
	for _, src := range sources {
		name := src.parsed.Name
		if !skillNameRe.MatchString(name) {
			return nil, fmt.Errorf("技能名不合法：%s", name)
		}
		if isBuiltinSkill(name) {
			return nil, fmt.Errorf("与内置技能重名：%s", name)
		}
		dest := skillStorageDir(name)
		_ = os.RemoveAll(dest)
		if err := os.MkdirAll(dest, 0o755); err != nil {
			return nil, err
		}
		prefix := ""
		if src.root != "" {
			prefix = src.root + "/"
		}
		for clean, f := range allFiles {
			rel := ""
			if src.root == "" {
				if strings.Contains(clean, "/") {
					continue
				}
				rel = filepath.Base(clean)
			} else {
				if !strings.HasPrefix(clean, prefix) {
					continue
				}
				rel = strings.TrimPrefix(clean, prefix)
			}
			if rel == "" || strings.Contains(rel, "..") {
				continue
			}
			b, err := readEntry(f)
			if err != nil {
				return nil, err
			}
			allBytes += len(b)
			if allBytes > skillsMaxContentBytes*50 {
				return nil, errors.New("技能内容过大")
			}
			target := filepath.Join(dest, rel)
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(target, b, 0o644); err != nil {
				return nil, err
			}
		}
		state.Imported[name] = importedSkillDef{
			Description: truncateRunes(src.parsed.Description, 500),
			WhenToUse:   truncateRunes(src.parsed.WhenToUse, 500),
		}
		if _, exists := state.Enabled[name]; !exists {
			state.Enabled[name] = false // imported skills start disabled, as upstream
		}
		imported = append(imported, name)
	}
	if err := writeSkillsState(state); err != nil {
		return nil, err
	}
	return imported, nil
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func renderGennSkillContent() string {
	return "<skill_content name=\"genn-exec\">\n" +
		"<skill_resources>\n" +
		"Resources for this skill are managed by provider \"runtime\".\n" +
		"Load referenced resources only as needed.\n" +
		"</skill_resources>\n\n" +
		"<skill_instructions>\n" + gennSkillInstructions + "\n</skill_instructions>\n" +
		"</skill_content>"
}
