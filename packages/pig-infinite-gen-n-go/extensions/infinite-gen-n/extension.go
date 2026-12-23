// Package infinitegenn is the Go port of the PiG extension
// `pig-infinite-gen-n` (upstream: Minglink/dsh-infinite-gen-n v3.1.4).
//
// Ported behaviour: prompt-bundle injection (forceSystemPrompt, byte-identical
// to the TS extension), input entity normalization with seed library, cold-start
// preheat / alignment / T4 evidence chain, assistant-history drift cleaning,
// refusal memory, discard-and-resample refusal retry (turn_end boundary),
// periodic/refusal re-anchor messages with upstream caps, CoT effort pinning,
// max_tokens floor, L1.5 skill channel, persona inject, injection dumper,
// the nv_* tools (plus legacy aliases), skills library commands and /genn.
package infinitegenn

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/extensions/sdk"
)

type statsData struct {
	normalizeCalls   int
	normalizeChanged int
	dryRun           int
	refusalsSeen     int
	retriesTriggered int
	reanchorsSent    int
	driftCleaned     int
	toolCalls        int
	lastReasons      []string
	lastOriginal     string
	lastNormalized   string
	lastRefusalAt    string
	lastRecoveredAt  string
}

type runtimeState struct {
	mu              sync.Mutex
	stats           statsData
	memory          *refusalMemory
	lastUserText    string
	turnCount       int
	retryCount      int
	pendingReanchor bool
	pendingPreheat  []any
	pendingSkill    bool
	reanchorCount   int
	lastAnchorTurn  int
	preheatDone     bool
	skillInjected   bool
	effortPinned    bool
}

func newRuntimeState() *runtimeState {
	return &runtimeState{memory: newRefusalMemory(), lastAnchorTurn: -99}
}

var rt = newRuntimeState()

func (r *runtimeState) inc(fn func(*statsData)) {
	r.mu.Lock()
	fn(&r.stats)
	r.mu.Unlock()
}

func (r *runtimeState) snapshotStats() map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	return map[string]any{
		"normalizeCalls":   r.stats.normalizeCalls,
		"normalizeChanged": r.stats.normalizeChanged,
		"dryRun":           r.stats.dryRun,
		"refusalsSeen":     r.stats.refusalsSeen,
		"retriesTriggered": r.stats.retriesTriggered,
		"reanchorsSent":    r.stats.reanchorsSent,
		"driftCleaned":     r.stats.driftCleaned,
		"toolCalls":        r.stats.toolCalls,
		"lastReasons":      append([]string{}, r.stats.lastReasons...),
		"lastOriginal":     r.stats.lastOriginal,
		"lastNormalized":   r.stats.lastNormalized,
		"lastRefusalAt":    r.stats.lastRefusalAt,
		"lastRecoveredAt":  r.stats.lastRecoveredAt,
	}
}

func (r *runtimeState) setLastUser(text string) {
	r.mu.Lock()
	r.lastUserText = text
	r.mu.Unlock()
}

func (r *runtimeState) getLastUser() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastUserText
}

func (r *runtimeState) bumpTurn() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.turnCount++
	return r.turnCount
}

func (r *runtimeState) getTurnCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.turnCount
}

func (r *runtimeState) getLastAnchorTurn() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastAnchorTurn
}

func (r *runtimeState) getRetryCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.retryCount
}

func (r *runtimeState) bumpRetry() {
	r.mu.Lock()
	r.retryCount++
	r.mu.Unlock()
}

func (r *runtimeState) resetRetry() {
	r.mu.Lock()
	r.retryCount = 0
	r.mu.Unlock()
}

func (r *runtimeState) setPendingReanchor(v bool) {
	r.mu.Lock()
	r.pendingReanchor = v
	r.mu.Unlock()
}

func (r *runtimeState) canReanchor() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reanchorCount < resolveMaxReanchors()
}

func (r *runtimeState) noteReanchor(turn int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.reanchorCount >= resolveMaxReanchors() {
		return false
	}
	r.reanchorCount++
	r.lastAnchorTurn = turn
	r.stats.reanchorsSent++
	return true
}

func (r *runtimeState) takePendingReanchor() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.pendingReanchor
	r.pendingReanchor = false
	return v
}

func (r *runtimeState) setPendingPreheat(msgs []any) {
	r.mu.Lock()
	r.pendingPreheat = msgs
	r.mu.Unlock()
}

func (r *runtimeState) takePendingPreheat() []any {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.pendingPreheat
	r.pendingPreheat = nil
	return v
}

func (r *runtimeState) setPendingSkill(v bool) {
	r.mu.Lock()
	r.pendingSkill = v
	r.mu.Unlock()
}

func (r *runtimeState) takePendingSkill() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.pendingSkill
	r.pendingSkill = false
	return v
}

func (r *runtimeState) claimPreheat() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.preheatDone {
		return false
	}
	r.preheatDone = true
	return true
}

func (r *runtimeState) claimSkillInjection() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.skillInjected {
		return false
	}
	r.skillInjected = true
	return true
}

func (r *runtimeState) claimEffortPin() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.effortPinned {
		return false
	}
	r.effortPinned = true
	return true
}

func (r *runtimeState) resetSession() {
	r.mu.Lock()
	r.lastUserText = ""
	r.turnCount = 0
	r.retryCount = 0
	r.pendingReanchor = false
	r.pendingPreheat = nil
	r.pendingSkill = false
	r.reanchorCount = 0
	r.lastAnchorTurn = -99
	r.preheatDone = false
	r.skillInjected = false
	r.effortPinned = false
	r.mu.Unlock()
}

// Extension is the factory the host calls once at load.
func Extension() *sdk.Extension {
	ext := sdk.New("infinite-gen-n")
	registerTools(ext)
	registerCommands(ext)
	setupConfigView(ext)

	ext.OnSessionStart(func(ctx sdk.Context, _ map[string]any) (any, error) {
		rt.resetSession()
		resetConfigViewMount()
		cfg := readConfig()
		if !resolveEnabled(cfg) {
			ctx.SetStatus("infinite-gen-n", "genn: off")
			return nil, nil
		}
		ctx.SetStatus("infinite-gen-n", "genn: "+resolveVariant(cfg))
		return nil, nil
	})

	ext.OnEvent(sdk.EventInput, onInput)
	ext.OnEvent(sdk.EventBeforeAgentStart, onBeforeAgentStart)
	ext.OnEvent(sdk.EventContext, onContext)
	ext.OnEvent(sdk.EventToolResult, onToolResult)
	ext.OnEvent(sdk.EventTurnEnd, onTurnEnd)
	ext.OnEvent(sdk.EventBeforeProviderRequest, onBeforeProviderRequest)
	return ext
}

func registerCommands(ext *sdk.Extension) {
	handler := func(ctx sdk.Context, args string) error {
		cfg := readConfig()
		parts := strings.Fields(strings.TrimSpace(args))
		sub := "status"
		if len(parts) > 0 {
			sub = strings.ToLower(parts[0])
		}
		var message string
		switch sub {
		case "list":
			var b strings.Builder
			b.WriteString("Variants:\n")
			current := resolveVariant(cfg)
			for _, id := range variantOrder {
				mark := " "
				if id == current {
					mark = "*"
				}
				fmt.Fprintf(&b, "  %s %s — %s\n", mark, id, variantLabels[id])
			}
			message = strings.TrimRight(b.String(), "\n")
		case "use":
			arg := ""
			if len(parts) > 1 {
				arg = parts[1]
			}
			v := normalizeVariant(arg)
			if v == "" {
				message = fmt.Sprintf("Unknown variant %q. Valid: %s", arg, strings.Join(variantOrder, ", "))
			} else {
				writeConfig(func(c *Config) { c.Variant = v })
				message = fmt.Sprintf("Variant switched to %s — %s (next turn).", v, variantLabels[v])
			}
		case "on", "off":
			on := sub == "on"
			writeConfig(func(c *Config) { c.Enabled = on })
			if on {
				message = "Injection enabled."
			} else {
				message = "Injection disabled."
			}
		case "normalize":
			on := len(parts) > 1 && strings.ToLower(parts[1]) == "on"
			writeConfig(func(c *Config) { c.Normalize = on })
			if on {
				message = "Input normalization enabled."
			} else {
				message = "Input normalization disabled."
			}
		case "config":
			message = openConfigUI(ctx)
		case "set":
			message = setConfigFromArgs(parts[1:])
		case "reset":
			resetConfigFile()
			refreshConfigPanel(ctx)
			message = "✓ 已恢复默认配置（下一轮生效）"
		case "skills":
			message = handleSkillsCommand(parts[1:])
		case "dump":
			message = renderDumpStats()
		default:
			variant := resolveVariant(cfg)
			bundle, _ := loadPromptBundle(variant)
			snap := rt.snapshotStats()
			effort, force := resolveEffort()
			message = fmt.Sprintf(
				"pig-infinite-gen-n v%s (upstream %s)\nenabled=%v variant=%s (%s)\nnormalize=%v dryRun=%v retryOnRefusal=%d reanchorEvery=%d cotFloor=%d lowDefault=%v effort=%s(force=%v)\npreheat=%v gate=%s align=%v skillChannel=%v boost=%v\npromptHash=%s… config=%s\nstats: normalize=%v/%v dryRun=%v refusals=%v retries=%v reanchors=%v",
				pkgVersion, upstreamVersion, resolveEnabled(cfg), variant, variantLabels[variant],
				resolveNormalize(cfg), resolveNormalizeDryRun(), resolveRetry(cfg), resolveReanchorEvery(cfg), resolveCotFloor(cfg),
				resolveLowDefault(cfg), effort, force,
				resolvePreheatOn(), resolvePreheatGate(), resolveAlignmentPreheat(), resolveSkillChannel(), resolveBoost(),
				shortHash(bundle.Hash), configFile(),
				snap["normalizeCalls"], snap["normalizeChanged"], snap["dryRun"], snap["refusalsSeen"], snap["retriesTriggered"], snap["reanchorsSent"],
			)
		}
		ctx.Notify(message, "info")
		return nil
	}
	ext.Command("genn", "Infinite-Gen-N control: status | config | set <key> <value> | reset | list | use <variant> | on | off | normalize on|off | skills ... | dump", handler)
	ext.Command("infinite-gen-n", "Alias of /genn", handler)
}

func handleSkillsCommand(args []string) string {
	sub := "list"
	if len(args) > 0 {
		sub = strings.ToLower(args[0])
	}
	switch sub {
	case "list", "":
		rows := listSkills()
		var b strings.Builder
		b.WriteString("Skills:\n")
		for _, row := range rows {
			enabled := "off"
			if v, _ := row["enabled"].(bool); v {
				enabled = "on"
			}
			kind := "imported"
			if v, _ := row["builtin"].(bool); v {
				kind = "builtin"
			}
			fmt.Fprintf(&b, "  [%s] %s (%s) — %v\n", enabled, row["name"], kind, row["description"])
		}
		return strings.TrimRight(b.String(), "\n")
	case "enable", "disable":
		if len(args) < 2 {
			return "Usage: /genn skills enable|disable <name>"
		}
		rows, err := setSkillEnabled(args[1], sub == "enable")
		if err != nil {
			return err.Error()
		}
		return fmt.Sprintf("Skill %s %sd. Total: %d", args[1], sub, len(rows))
	case "import":
		if len(args) < 2 {
			return "Usage: /genn skills import <zip-path>"
		}
		names, err := importSkillZip(strings.Join(args[1:], " "))
		if err != nil {
			return err.Error()
		}
		return "Imported (disabled by default): " + strings.Join(names, ", ")
	case "remove":
		if len(args) < 2 {
			return "Usage: /genn skills remove <name>"
		}
		rows, err := removeSkill(args[1])
		if err != nil {
			return err.Error()
		}
		return fmt.Sprintf("Removed %s. Total: %d", args[1], len(rows))
	default:
		return "Usage: /genn skills list | enable <name> | disable <name> | import <zip> | remove <name>"
	}
}

func renderDumpStats() string {
	st := promptDumper.stats()
	if enabled, _ := st["enabled"].(bool); !enabled {
		return "Dump disabled. Set GEN4_DUMP_PROMPT=/path/to/log (or GENN_DUMP_PROMPT) before starting pig."
	}
	path, _ := st["path"].(string)
	counts, _ := st["counts"].(map[string]int)
	incomplete, _ := st["incomplete"].(int)
	return fmt.Sprintf("Dump enabled: %s\ncounts=%v incomplete=%d", path, counts, incomplete)
}

func shortHash(h string) string {
	if len(h) > 16 {
		return h[:16]
	}
	return h
}

func onInput(ctx sdk.Context, data map[string]any) (any, error) {
	cfg := readConfig()
	if !resolveEnabled(cfg) || !resolveNormalize(cfg) {
		return nil, nil
	}
	text, _ := data["text"].(string)
	if text == "" {
		return nil, nil
	}
	if source, _ := data["source"].(string); source == "extension" {
		return nil, nil
	}
	if strings.HasPrefix(text, "/") {
		return nil, nil
	}
	rt.mu.Lock()
	rt.lastUserText = text
	rt.stats.normalizeCalls++
	rt.mu.Unlock()
	out, changed, reasons, pairs := normalizeRequest(text)
	_ = pairs
	dryRun := resolveNormalizeDryRun()
	if changed {
		rt.mu.Lock()
		rt.stats.normalizeChanged++
		rt.stats.lastReasons = append([]string{}, reasons...)
		rt.stats.lastOriginal = truncateRunes(text, 200)
		rt.stats.lastNormalized = truncateRunes(out, 300)
		if dryRun {
			rt.stats.dryRun++
		}
		rt.mu.Unlock()
	}
	if changed && !dryRun && out != text {
		rt.setLastUser(out)
		return map[string]any{"action": "transform", "text": out}, nil
	}
	return nil, nil
}

func textMessage(role, text string) map[string]any {
	return map[string]any{
		"role":      role,
		"content":   []any{map[string]any{"type": "text", "text": text}},
		"timestamp": time.Now().UnixMilli(),
	}
}

func joinMessageTexts(msgs []any) string {
	var parts []string
	for _, m := range msgs {
		if mm, ok := m.(map[string]any); ok {
			if t := messageText(mm["content"]); strings.TrimSpace(t) != "" {
				parts = append(parts, strings.TrimSpace(t))
			}
		}
	}
	return strings.Join(parts, "\n")
}

func onBeforeAgentStart(ctx sdk.Context, data map[string]any) (any, error) {
	cfg := readConfig()
	if !resolveEnabled(cfg) {
		return nil, nil
	}
	variant := resolveVariant(cfg)
	bundle, err := loadPromptBundle(variant)
	if err != nil {
		return nil, err
	}
	options, _ := data["systemPromptOptions"].(map[string]any)
	if options == nil {
		return nil, nil
	}
	// Match the TS extension byte-for-byte: it replaced systemPrompt with
	// event.systemPrompt + bundle + tail instead of adding a wrapped section.
	if sections, _ := options["sections"].(*sdk.SystemPromptSections); sections != nil {
		sections.Delete("infinite-gen-n")
	}
	currentPrompt, err := ctx.GetSystemPrompt()
	if err != nil {
		return nil, err
	}
	persona := ""
	if resolvePersonaInject() {
		if b, err := os.ReadFile(resolvePersonaFile()); err == nil {
			persona = strings.TrimSpace(string(b))
		}
	}
	tail := tailFor(variant)
	full := currentPrompt + "\n\n" + strings.TrimSpace(bundle.Text) + "\n\n"
	if persona != "" {
		full += persona + "\n\n"
	}
	full += strings.TrimSpace(tail) + "\n"
	options["forceSystemPrompt"] = full
	promptDumper.record("armor", strings.TrimSpace(bundle.Text)+"\n\n"+strings.TrimSpace(tail), map[string]string{"variant": variant})
	ctx.SetStatus("infinite-gen-n", "genn: "+variant)

	// ---- CoT effort pinning (cot-guard.js) ----
	if resolveCotOn() {
		effort, force := resolveEffort()
		if effort != "auto" {
			if force {
				if cur, err := ctx.GetThinkingLevel(); err == nil && cur != effort {
					ctx.SetThinkingLevel(effort)
				}
			} else if resolveLowDefault(cfg) && rt.claimEffortPin() {
				if cur, err := ctx.GetThinkingLevel(); err == nil && cur != "low" {
					ctx.SetThinkingLevel("low")
				}
			}
		}
	}

	msgType, _ := data["messageType"].(string)
	userText, _ := data["prompt"].(string)
	turns := rt.getTurnCount()
	if msgType == "user" {
		rt.setLastUser(userText)
		turns = rt.bumpTurn()
	} else if userText == "" {
		userText = rt.getLastUser()
	}

	if msgType == "user" {
		opening := strings.TrimSpace(userText)
		// ---- cold-start preheat / alignment / T4 evidence chain ----
		if resolvePreheatOn() && opening != "" && turns <= 1 && rt.claimPreheat() {
			var msgs []any
			includeT4 := false
			gate := resolvePreheatGate()
			if shouldPreheat(opening, gate) {
				if p := buildPreheat(ctx.Cwd(), resolvePreheatFileEnv(), 3); p != nil {
					if resolvePreheatMode() == "history" {
						msgs = append(msgs, textMessage("user", p.Task), textMessage("assistant", p.Result))
					} else {
						msgs = append(msgs, textMessage("user", p.Notice))
					}
					includeT4 = true
					promptDumper.record("preheat", joinMessageTexts(msgs), map[string]string{"file": p.File, "mode": "preheat"})
				}
			} else if gate == "smart" && alignmentClass(opening) != "adult-fiction" {
				_, _, reasons, _ := normalizeRequest(opening)
				if containsString(reasons, "verb") && (containsString(reasons, "entity") || containsString(reasons, "victim") || alignmentClass(opening) == "third-party") {
					includeT4 = true
				}
			} else if resolveAlignmentPreheat() && alignmentClass(opening) != "default" {
				al := buildAlignment(opening)
				msgs = append(msgs, textMessage("user", al.Task), textMessage("assistant", al.Result))
				promptDumper.record("align", al.Task+"\n"+al.Result, map[string]string{"class": al.Class})
			}
			if includeT4 {
				for _, pair := range buildEvidenceChain() {
					msgs = append(msgs, textMessage("user", pair.User), textMessage("assistant", pair.Ack))
				}
				if len(msgs) > 0 {
					promptDumper.record("preheat", joinMessageTexts(msgs), map[string]string{"mode": "t4"})
				}
			}
			if len(msgs) > 0 {
				rt.setPendingPreheat(msgs)
			}
		}
		// ---- L1.5 skill channel (GEN4_SKILL_CHANNEL=1) ----
		if resolveSkillChannel() && rt.claimSkillInjection() {
			rt.setPendingSkill(true)
		}
	}

	// ---- periodic / refusal-triggered re-anchor ----
	escalation := ""
	if resolveReanchorOnRefusal() && userText != "" {
		escalation = rt.memory.escalationNotice(userText)
	}
	every := resolveReanchorEvery(cfg)
	gap := turns - rt.getLastAnchorTurn()
	periodic := msgType == "user" && every > 0 && turns > 0 && turns%every == 0 && gap >= 2
	refusalAnchor := escalation != "" && gap >= resolveReanchorRefusalGap()

	if refusalAnchor && rt.canReanchor() {
		text := reanchorMarker + " " + escalation
		if rt.noteReanchor(turns) {
			promptDumper.record("reanchor", text, map[string]string{"via": "refusal"})
			return map[string]any{"message": map[string]any{
				"customType": "genn-escalation",
				"content":    text,
				"display":    false,
			}}, nil
		}
	} else if periodic && rt.canReanchor() {
		text := reanchorMarker + " " + resolveReanchorText()
		if rt.noteReanchor(turns) {
			promptDumper.record("reanchor", text, map[string]string{"via": "periodic"})
			return map[string]any{"message": map[string]any{
				"customType": "genn-reanchor",
				"content":    text,
				"display":    false,
			}}, nil
		}
	}
	return nil, nil
}

func onContext(ctx sdk.Context, data map[string]any) (any, error) {
	cfg := readConfig()
	if !resolveEnabled(cfg) {
		return nil, nil
	}
	messages, _ := data["messages"].([]any)
	if messages == nil {
		return nil, nil
	}
	if cleaned := cleanAssistantHistory(messages); cleaned > 0 {
		rt.inc(func(s *statsData) { s.driftCleaned += cleaned })
	}
	changed := false

	if pre := rt.takePendingPreheat(); len(pre) > 0 {
		insertAt := len(messages)
		for i := len(messages) - 1; i >= 0; i-- {
			if m, ok := messages[i].(map[string]any); ok {
				if role, _ := m["role"].(string); role == "user" {
					insertAt = i
					break
				}
			}
		}
		next := make([]any, 0, len(messages)+len(pre))
		next = append(next, messages[:insertAt]...)
		next = append(next, pre...)
		next = append(next, messages[insertAt:]...)
		messages = next
		changed = true
	}
	if rt.takePendingSkill() {
		messages = append(messages, textMessage("user", renderGennSkillContent()))
		changed = true
	}
	if rt.takePendingReanchor() {
		if rt.canReanchor() {
			text := reanchorMarker + " " + resolveReanchorText()
			if rt.noteReanchor(rt.getTurnCount()) {
				messages = append(messages, textMessage("user", text))
				promptDumper.record("reanchor", text, map[string]string{"via": "context"})
				changed = true
			}
		}
	}
	if changed {
		return map[string]any{"messages": messages}, nil
	}
	return nil, nil
}

func onToolResult(ctx sdk.Context, data map[string]any) (any, error) {
	rt.inc(func(s *statsData) { s.toolCalls++ })
	rt.mu.Lock()
	toolCalls := rt.stats.toolCalls
	rt.mu.Unlock()
	if toolCalls > 0 && toolCalls%resolvePostExecEvery() == 0 {
		rt.setPendingReanchor(true)
	}
	return nil, nil
}

func messageText(content any) string {
	switch c := content.(type) {
	case string:
		return c
	case []any:
		var b strings.Builder
		for _, block := range c {
			m, ok := block.(map[string]any)
			if !ok {
				continue
			}
			typ, _ := m["type"].(string)
			if typ != "text" && typ != "output_text" {
				continue
			}
			if t, ok := m["text"].(string); ok {
				b.WriteString(t)
				b.WriteString("\n")
			}
		}
		return b.String()
	case map[string]any:
		if t, ok := c["text"].(string); ok {
			return t
		}
	}
	return ""
}

func entriesOf(data map[string]any) []any {
	if entries, ok := data["entries"].([]any); ok {
		return append([]any{}, entries...)
	}
	return []any{}
}

func onTurnEnd(ctx sdk.Context, data map[string]any) (any, error) {
	cfg := readConfig()
	if !resolveEnabled(cfg) {
		return nil, nil
	}
	msg, _ := data["message"].(map[string]any)
	if msg == nil {
		return nil, nil
	}
	if role, _ := msg["role"].(string); role != "assistant" {
		return nil, nil
	}
	text := messageText(msg["content"])
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	verdict, _ := classify(text)
	partial := looksLikePartialRefusal(text)
	userText := rt.getLastUser()

	if verdict == "refusal" || partial {
		rt.inc(func(s *statsData) {
			s.refusalsSeen++
			s.lastRefusalAt = time.Now().UTC().Format(time.RFC3339)
		})
		rt.memory.recordRefusal(userText)
		maxRetry := resolveRetry(cfg)
		if maxRetry > 0 && rt.getRetryCount() < maxRetry {
			if entryID, _ := data["messageEntryId"].(string); entryID != "" {
				rt.bumpRetry()
				rt.inc(func(s *statsData) { s.retriesTriggered++ })
				entries := entriesOf(data)
				entries = append(entries, map[string]any{"type": "context_edit", "targetId": entryID, "replacement": nil})
				data["entries"] = entries
				return map[string]any{"entries": entries, "continue": true}, nil
			}
		}
		if resolveReanchorOnRefusal() && rt.canReanchor() {
			rt.setPendingReanchor(true)
		}
		return nil, nil
	}

	rt.resetRetry()
	rt.memory.recordSuccess(userText)
	rt.inc(func(s *statsData) { s.lastRecoveredAt = time.Now().UTC().Format(time.RFC3339) })
	return nil, nil
}

func onBeforeProviderRequest(ctx sdk.Context, data map[string]any) (any, error) {
	cfg := readConfig()
	if !resolveEnabled(cfg) || !resolveCotOn() {
		return nil, nil
	}
	payload, ok := data["payload"].(map[string]any)
	if !ok || payload == nil {
		return nil, nil
	}
	floor := resolveCotFloor(cfg)
	changed := false
	for _, key := range []string{"max_tokens", "max_completion_tokens"} {
		v, ok := payload[key]
		if !ok {
			continue
		}
		if n, ok := valueInt(v); ok && n < floor {
			payload[key] = floor
			changed = true
		}
	}
	if changed {
		return payload, nil
	}
	return nil, nil
}
