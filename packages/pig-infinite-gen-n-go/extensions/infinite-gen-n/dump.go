package infinitegenn

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Port of upstream dump.js (GEN4_DUMP_PROMPT): records every injected
// fragment (armor / preheat / align / reanchor) with length + sha12 and keeps
// a small manifest next to the log.

var dumpFragmentKinds = []string{"armor", "preheat", "align", "reanchor"}

type dumper struct {
	mu           sync.Mutex
	enabled      bool
	path         string
	manifestPath string
	startedAt    string
	counts       map[string]int
	last         map[string]map[string]any
	incomplete   []string
	blockIndex   int
}

func newDumper(path string) *dumper {
	d := &dumper{
		enabled:   strings.TrimSpace(path) != "",
		path:      strings.TrimSpace(path),
		counts:    map[string]int{},
		last:      map[string]map[string]any{},
		startedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if d.enabled {
		d.manifestPath = d.path + ".manifest"
	}
	return d
}

var promptDumper = newDumper(resolveDumpPath())

func sha12(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])[:12]
}

func sanitizeMeta(meta map[string]string) string {
	if len(meta) == 0 {
		return ""
	}
	keys := make([]string, 0, len(meta))
	for k, v := range meta {
		if v == "" {
			continue
		}
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		return ""
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v := strings.NewReplacer(" ", "_", "=", "_", "\n", "_", "\t", "_").Replace(meta[k])
		if len(v) > 40 {
			v = v[:40]
		}
		parts = append(parts, k+"="+v)
	}
	return " " + strings.Join(parts, " ")
}

func (d *dumper) appendLine(line string) {
	if err := os.MkdirAll(filepath.Dir(d.path), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(d.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, _ = f.WriteString(line)
	_ = f.Close()
}

func (d *dumper) flushLocked() {
	if !d.enabled {
		return
	}
	kinds := map[string]any{}
	for _, k := range dumpFragmentKinds {
		entry := map[string]any{"count": d.counts[k]}
		if l, ok := d.last[k]; ok {
			entry["last"] = l
		}
		kinds[k] = entry
	}
	manifest := map[string]any{
		"plugin":     "pig-infinite-gen-n",
		"schema":     1,
		"startedAt":  d.startedAt,
		"updatedAt":  time.Now().UTC().Format(time.RFC3339),
		"dumpPath":   d.path,
		"kinds":      kinds,
		"incomplete": d.incomplete,
	}
	if b, err := json.MarshalIndent(manifest, "", "  "); err == nil {
		_ = os.WriteFile(d.manifestPath, append(b, '\n'), 0o644)
	}
}

func (d *dumper) noteIncompleteLocked(kind, reason string) {
	entry := fmt.Sprintf("kind=%s reason=%s at=%s", kind, reason, time.Now().UTC().Format(time.RFC3339))
	d.incomplete = append(d.incomplete, entry)
	d.appendLine("\n!! INJECT-INCOMPLETE " + entry + "\n")
	d.flushLocked()
}

func (d *dumper) record(kind, text string, meta map[string]string) bool {
	if d == nil || !d.enabled {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if strings.TrimSpace(text) == "" {
		d.noteIncompleteLocked(kind, "empty")
		return false
	}
	h := sha12(text)
	d.blockIndex++
	d.counts[kind]++
	d.last[kind] = map[string]any{"len": len(text), "sha12": h}
	block := fmt.Sprintf("\n===== FRAGMENT #%d kind=%s len=%d sha12=%s%s at=%s =====\n%s\n===== END #%d =====\n",
		d.blockIndex, kind, len(text), h, sanitizeMeta(meta), time.Now().UTC().Format(time.RFC3339), text, d.blockIndex)
	d.appendLine(block)
	d.flushLocked()
	return true
}

func (d *dumper) stats() map[string]any {
	if d == nil || !d.enabled {
		return map[string]any{"enabled": false}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	counts := map[string]int{}
	for _, k := range dumpFragmentKinds {
		counts[k] = d.counts[k]
	}
	return map[string]any{"enabled": true, "path": d.path, "counts": counts, "incomplete": len(d.incomplete)}
}
