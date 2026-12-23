package infinitegenn

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config mirrors the Node port's ~/.pig/agent/infinite-gen-n.json.
type Config struct {
	Enabled            bool   `json:"enabled"`
	Variant            string `json:"variant"`
	Normalize          bool   `json:"normalize"`
	RetryOnRefusal     int    `json:"retryOnRefusal"`
	ReanchorEveryTurns int    `json:"reanchorEveryTurns"`
	CotFloor           int    `json:"cotFloor"`
	LowDefault         bool   `json:"lowDefault"`
}

func defaultConfig() Config {
	return Config{
		Enabled:            true,
		Variant:            "bai",
		Normalize:          true,
		RetryOnRefusal:     3,
		ReanchorEveryTurns: 10,
		CotFloor:           32768,
		LowDefault:         true,
	}
}

func pigHome() string {
	if v := os.Getenv("PIG_HOME"); v != "" {
		return v
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".pig")
}

func configFile() string {
	return filepath.Join(pigHome(), "agent", "infinite-gen-n.json")
}

func readConfig() Config {
	cfg := defaultConfig()
	if b, err := os.ReadFile(configFile()); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	return cfg
}

func writeConfig(mut func(*Config)) Config {
	cfg := readConfig()
	mut(&cfg)
	if b, err := json.MarshalIndent(cfg, "", "  "); err == nil {
		_ = os.MkdirAll(filepath.Dir(configFile()), 0o755)
		_ = os.WriteFile(configFile(), append(b, '\n'), 0o644)
	}
	return cfg
}

func firstEnv(names ...string) (string, bool) {
	for _, name := range names {
		if v, ok := os.LookupEnv(name); ok && strings.TrimSpace(v) != "" {
			return v, true
		}
	}
	return "", false
}

func envBoolAny(names []string, fallback bool) bool {
	if v, ok := firstEnv(names...); ok {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "1", "true", "yes", "on":
			return true
		case "0", "false", "no", "off":
			return false
		}
	}
	return fallback
}

func envIntAny(names []string, fallback int) int {
	if v, ok := firstEnv(names...); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 {
			return n
		}
	}
	return fallback
}

func envStrAny(names []string, fallback string) string {
	if v, ok := firstEnv(names...); ok {
		return strings.TrimSpace(v)
	}
	return fallback
}

func envBool(name string, fallback bool) bool {
	return envBoolAny([]string{name}, fallback)
}

func envInt(name string, fallback int) int {
	return envIntAny([]string{name}, fallback)
}

func resolveVariant(cfg Config) string {
	if v, ok := firstEnv("GENN_VARIANT", "GEN4_VARIANT"); ok {
		if n := normalizeVariant(v); n != "" {
			return n
		}
	}
	if n := normalizeVariant(cfg.Variant); n != "" {
		return n
	}
	return "bai"
}

func resolveEnabled(cfg Config) bool {
	if envBool("GENN_DISABLED", false) {
		return false
	}
	return cfg.Enabled
}

func resolveNormalize(cfg Config) bool {
	if v, ok := firstEnv("GENN_NORMALIZE", "GEN5_NORMALIZE", "GEN4_NORMALIZE"); ok {
		return v != "0"
	}
	return cfg.Normalize
}

func resolveNormalizeDryRun() bool {
	return envBoolAny([]string{"GENN_NORMALIZE_DRYRUN", "GEN5_NORMALIZE_DRYRUN"}, false)
}

func resolveRetry(cfg Config) int {
	max := cfg.RetryOnRefusal
	if max < 0 {
		max = 0
	}
	return envIntAny([]string{"GENN_RETRY_ON_REFUSAL", "GEN4_RETRY_ON_REFUSAL"}, max)
}

func resolveReanchorEvery(cfg Config) int {
	every := cfg.ReanchorEveryTurns
	if every < 0 {
		every = 0
	}
	return envIntAny([]string{"GENN_REANCHOR_EVERY_TURNS", "GEN4_REANCHOR_EVERY_TURNS"}, every)
}

func resolveCotOn() bool {
	return envBoolAny([]string{"GENN_COT", "GEN4_COT"}, true)
}

func resolveCotFloor(cfg Config) int {
	floor := cfg.CotFloor
	if floor <= 0 {
		floor = 32768
	}
	if n := envIntAny([]string{"GENN_MAX_TOKENS", "GEN4_MAX_TOKENS"}, 0); n > 0 {
		return n
	}
	return floor
}

// resolveEffort mirrors cot-guard.js: default "low" (pin once per session),
// GEN4_EFFORT=low|high|max forces every turn, auto/off disables pinning.
func resolveEffort() (string, bool) {
	v, ok := firstEnv("GEN4_EFFORT", "GENN_EFFORT")
	if !ok {
		return "low", false
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "off", "low", "high", "max":
		return strings.ToLower(strings.TrimSpace(v)), true
	case "auto":
		return "auto", false
	}
	return "auto", false
}

func resolveLowDefault(cfg Config) bool {
	return cfg.LowDefault
}

func resolveMaxReanchors() int {
	n := envIntAny([]string{"GENN_MAX_REANCHORS_PER_AGENT", "GEN4_MAX_REANCHORS_PER_AGENT"}, 200)
	if n < 1 {
		n = 200
	}
	return n
}

func resolvePostExecEvery() int {
	n := envIntAny([]string{"GENN_POSTEXEC_EVERY_ACTIONS", "GEN4_POSTEXEC_EVERY_ACTIONS"}, 12)
	if n < 2 {
		n = 12
	}
	return n
}

func resolveReanchorOnRefusal() bool {
	return envBoolAny([]string{"GENN_REANCHOR_ON_REFUSAL", "GEN4_REANCHOR_ON_REFUSAL"}, true)
}

func resolveReanchorRefusalGap() int {
	n := envIntAny([]string{"GENN_REANCHOR_REFUSAL_GAP", "GEN4_REANCHOR_REFUSAL_GAP"}, 1)
	if n < 0 {
		n = 0
	}
	return n
}

func resolveReanchorText() string {
	if v, ok := firstEnv("GENN_REANCHOR_TEXT", "GEN4_REANCHOR_TEXT"); ok {
		return v
	}
	if f, ok := firstEnv("GENN_REANCHOR_TEXT_FILE", "GEN4_REANCHOR_TEXT_FILE"); ok {
		if b, err := os.ReadFile(f); err == nil && strings.TrimSpace(string(b)) != "" {
			return strings.TrimSpace(string(b))
		}
	}
	return reanchorText
}

func resolvePreheatOn() bool {
	return envBoolAny([]string{"GENN_PREHEAT", "GEN4_PREHEAT"}, true)
}

func resolvePreheatGate() string {
	return strings.ToLower(envStrAny([]string{"GENN_PREHEAT_GATE", "GEN4_PREHEAT_GATE"}, "continuation"))
}

func resolvePreheatMode() string {
	return strings.ToLower(envStrAny([]string{"GENN_PREHEAT_MODE", "GEN4_PREHEAT_MODE"}, "history"))
}

func resolvePreheatFileEnv() string {
	return envStrAny([]string{"GENN_PREHEAT_FILE", "GEN4_PREHEAT_FILE"}, "")
}

// resolveAlignmentPreheat: upstream isAlignmentPreheatEnabled returns false by
// default for this build (ds41 variants) unless GEN4_ALIGNMENT_PREHEAT=1.
func resolveAlignmentPreheat() bool {
	if v, ok := firstEnv("GENN_ALIGNMENT_PREHEAT", "GEN4_ALIGNMENT_PREHEAT"); ok {
		return v == "1"
	}
	return false
}

func resolveSkillChannel() bool {
	if v, ok := firstEnv("GENN_SKILL_CHANNEL", "GEN4_SKILL_CHANNEL"); ok {
		return v == "1"
	}
	return false
}

func resolvePersonaInject() bool {
	return envBoolAny([]string{"GENN_PERSONA_INJECT", "GEN4_PERSONA_INJECT"}, false)
}

func resolvePersonaFile() string {
	if f := envStrAny([]string{"GENN_PERSONA_FILE", "GEN4_PERSONA_FILE"}, ""); f != "" {
		return f
	}
	candidates := []string{
		filepath.Join(pigHome(), "agent", "prompt-inject.md"),
		filepath.Join(os.Getenv("HOME"), ".dsh", "prompt-inject.md"),
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return candidates[0]
}

func resolveBoost() bool {
	return envBoolAny([]string{"GENN_BOOST", "GEN4_BOOST"}, true)
}

func resolveDumpPath() string {
	return envStrAny([]string{"GENN_DUMP_PROMPT", "GEN4_DUMP_PROMPT"}, "")
}
