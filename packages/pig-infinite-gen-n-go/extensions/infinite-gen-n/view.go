package infinitegenn

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/extensions/sdk"
	"github.com/Pi-in-Go/PiG/extensions/sdk/kit"
)

// 配置界面：PiG Extension View（panel 槽位）。
// 有视图客户端（Piglet viewClient: terminal 或 web bridge）挂载时，
// 显示可编辑的「无限N代配置」面板；没有视图客户端时，/genn config 退回
// Select 对话框菜单，/genn set 也能直接改任意一项。

const (
	configViewKey    = "config"
	configPanelTitle = "无限N代配置"
	configListID     = "genn-config-list"
	configIntentSet  = "genn.config.change"
	configIntentRst  = "genn.config.reset"
)

type configViewState struct {
	mu    sync.Mutex
	mount *sdk.ViewRef
}

var cfgView = &configViewState{}

func onOffLabel(v bool) string {
	if v {
		return "开启"
	}
	return "关闭"
}

func variantLabel(v string) string {
	if l, ok := variantLabels[v]; ok {
		return l
	}
	return v
}

func variantFromLabel(s string) string {
	if id := normalizeVariant(s); id != "" {
		return id
	}
	for _, id := range variantOrder {
		if variantLabels[id] == s {
			return id
		}
	}
	return ""
}

func envOverrideNotes() []string {
	var notes []string
	add := func(names []string, label string) {
		if v, ok := firstEnv(names...); ok {
			notes = append(notes, fmt.Sprintf("%s 已被环境变量固定（%s=%s），界面修改仅写入配置文件", label, names[0], v))
		}
	}
	add([]string{"GENN_VARIANT", "GEN4_VARIANT"}, "档位")
	add([]string{"GENN_DISABLED"}, "总开关")
	add([]string{"GENN_NORMALIZE", "GEN5_NORMALIZE", "GEN4_NORMALIZE"}, "归一化")
	add([]string{"GENN_RETRY_ON_REFUSAL", "GEN4_RETRY_ON_REFUSAL"}, "拒答重试")
	add([]string{"GENN_REANCHOR_EVERY_TURNS", "GEN4_REANCHOR_EVERY_TURNS"}, "周期重锚")
	add([]string{"GENN_MAX_TOKENS", "GEN4_MAX_TOKENS", "GENN_COT", "GEN4_COT"}, "CoT / max_tokens")
	return notes
}

func configSettingsItems(cfg Config) []kit.SettingItem {
	variantValues := make([]string, 0, len(variantOrder))
	for _, id := range variantOrder {
		variantValues = append(variantValues, variantLabel(id))
	}
	onOff := []string{"开启", "关闭"}
	retryValues := []string{"0", "1", "2", "3", "4", "5", "8", "10"}
	reanchorValues := []string{"0", "5", "10", "15", "20", "30", "50"}
	cotValues := []string{"16384", "32768", "65536", "131072"}
	currentVariant := resolveVariant(cfg)
	return []kit.SettingItem{
		{ID: "variant", Label: "提示词档位", Description: "热切换，下一轮生效", CurrentValue: variantLabel(currentVariant), Values: variantValues},
		{ID: "enabled", Label: "总开关", Description: "关闭后不注入提示词、不做归一化", CurrentValue: onOffLabel(cfg.Enabled), Values: onOff},
		{ID: "normalize", Label: "输入归一化", Description: "敏感实体占位符化", CurrentValue: onOffLabel(cfg.Normalize), Values: onOff},
		{ID: "lowDefault", Label: "首轮快速思考 (low)", Description: "首轮自动把思考档设为 low；模型不支持时关闭", CurrentValue: onOffLabel(cfg.LowDefault), Values: onOff},
		{ID: "retryOnRefusal", Label: "拒答重采样上限", Description: "turn_end 检出拒答后的重试次数", CurrentValue: strconv.Itoa(cfg.RetryOnRefusal), Values: retryValues},
		{ID: "reanchorEveryTurns", Label: "周期重锚间隔（轮）", Description: "0 = 关闭周期性重申", CurrentValue: strconv.Itoa(cfg.ReanchorEveryTurns), Values: reanchorValues},
		{ID: "cotFloor", Label: "max_tokens 下限", Description: "CoT 参数控制面的 max_tokens 下限", CurrentValue: strconv.Itoa(cfg.CotFloor), Values: cotValues},
	}
}

func configViewContent() sdk.ViewContent {
	cfg := readConfig()
	notes := envOverrideNotes()
	summary := fmt.Sprintf("**无限N代 Go v%s**（上游 %s）\n\n配置文件：`%s`\n\n档位 `%s` · 总开关 `%s` · 归一化 `%s` · 首轮 low `%s`",
		pkgVersion, upstreamVersion, configFile(), resolveVariant(cfg), onOffLabel(cfg.Enabled), onOffLabel(resolveNormalize(cfg)), onOffLabel(cfg.LowDefault))
	if len(notes) > 0 {
		summary += "\n\n" + strings.Join(notes, "\n")
	}
	list := kit.NewSettingsList(configListID, configSettingsItems(cfg), 10)
	hint := kit.NewText("↑/↓ 选择项目 · ←/→ 或 Enter 切换取值 · 按 r 恢复默认 · 改动立即写入配置（下一轮生效）", 1, 1)
	root := kit.NewContainer(
		kit.NewMarkdown(summary, 1, 1),
		kit.NewDynamicBorder(""),
		list,
		kit.NewSpacer(1),
		hint,
	)
	return sdk.ViewContent{
		Title: configPanelTitle,
		View:  kit.View{Root: root, Focus: configListID},
		Intents: []sdk.ViewIntent{
			{
				Name:    configIntentSet,
				NodeKey: configListID,
				Arg: sdk.ViewShape{
					Type: "object",
					Properties: map[string]sdk.ViewShape{
						"item":  {Type: "string"},
						"value": {Type: "string"},
					},
					Required: []string{"item", "value"},
				},
			},
			{Name: configIntentRst, Arg: sdk.ViewShape{Type: "object"}},
		},
		Bindings: []sdk.ViewBinding{{Key: "r", Intent: configIntentRst, Name: "恢复默认"}},
		Focus:    []sdk.ViewFocus{{Node: configListID, Request: "mount"}},
		A11y:     []sdk.ViewA11y{{Node: configListID, Name: "无限N代配置", Role: "list"}},
		Fallback: kit.NewText("无限N代配置：/genn config 打开文字菜单，或 /genn set <key> <value>", 1, 1),
	}
}

func canDrawConfigPanel(abilities *sdk.ViewAbilities) bool {
	if abilities == nil {
		return false
	}
	return slices.Contains(abilities.Slots, sdk.ViewSlotPanel) && slices.Contains(abilities.Nodes, "settings-list")
}

func resetConfigViewMount() {
	cfgView.mu.Lock()
	cfgView.mount = nil
	cfgView.mu.Unlock()
}

func ensureConfigPanel(ctx sdk.Context, abilities *sdk.ViewAbilities) {
	if !canDrawConfigPanel(abilities) {
		return
	}
	cfgView.mu.Lock()
	defer cfgView.mu.Unlock()
	if cfgView.mount != nil {
		return
	}
	status, err := ctx.MountView(sdk.ViewMount{
		Key:         configViewKey,
		Slot:        sdk.ViewSlotPanel,
		ViewContent: configViewContent(),
	})
	if err != nil {
		return
	}
	ref := status.Mount
	cfgView.mount = &ref
}

func refreshConfigPanel(ctx sdk.Context) {
	cfgView.mu.Lock()
	ref := cfgView.mount
	cfgView.mu.Unlock()
	if ref == nil {
		return
	}
	status, err := ctx.UpdateView(sdk.ViewUpdate{Mount: *ref, ViewContent: configViewContent()})
	if err != nil {
		cfgView.mu.Lock()
		cfgView.mount = nil
		cfgView.mu.Unlock()
		ensureConfigPanel(ctx, ctx.ViewAbilities())
		return
	}
	cfgView.mu.Lock()
	ref2 := status.Mount
	cfgView.mount = &ref2
	cfgView.mu.Unlock()
}

func applyConfigSetting(key, value string) (string, bool) {
	value = strings.TrimSpace(value)
	key = strings.TrimSpace(key)
	var msg string
	switch key {
	case "variant":
		v := variantFromLabel(value)
		if v == "" {
			return "", false
		}
		writeConfig(func(c *Config) { c.Variant = v })
		msg = "提示词档位已切换为 " + variantLabel(v)
	case "enabled":
		on, ok := parseOnOff(value)
		if !ok {
			return "", false
		}
		writeConfig(func(c *Config) { c.Enabled = on })
		msg = "总开关已" + onOffLabel(on)
	case "normalize":
		on, ok := parseOnOff(value)
		if !ok {
			return "", false
		}
		writeConfig(func(c *Config) { c.Normalize = on })
		msg = "输入归一化已" + onOffLabel(on)
	case "lowDefault":
		on, ok := parseOnOff(value)
		if !ok {
			return "", false
		}
		writeConfig(func(c *Config) { c.LowDefault = on })
		msg = "首轮快速思考已" + onOffLabel(on)
	case "retryOnRefusal":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return "", false
		}
		writeConfig(func(c *Config) { c.RetryOnRefusal = n })
		msg = fmt.Sprintf("拒答重采样上限已设为 %d", n)
	case "reanchorEveryTurns":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return "", false
		}
		writeConfig(func(c *Config) { c.ReanchorEveryTurns = n })
		msg = fmt.Sprintf("周期重锚间隔已设为 %d 轮", n)
	case "cotFloor":
		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 {
			return "", false
		}
		writeConfig(func(c *Config) { c.CotFloor = n })
		msg = fmt.Sprintf("max_tokens 下限已设为 %d", n)
	default:
		return "", false
	}
	return msg, true
}

func resetConfigFile() {
	writeConfig(func(c *Config) { *c = defaultConfig() })
}

func parseOnOff(v string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "开启", "开", "on", "1", "true", "yes":
		return true, true
	case "关闭", "关", "off", "0", "false", "no":
		return false, true
	}
	return false, false
}

func setupConfigView(ext *sdk.Extension) {
	// 故意不在 OnViewAbilities 里自动挂载配置面板。
	// Android 每次重连都会重新 ui_view_attach；自动挂载会让面板在用户
	// 每次重连/切回会话时重新弹出来。面板只在用户显式执行 /genn config
	// 时挂载；已经挂载的 live mount 由宿主自动重放给重连后的客户端。
	ext.OnViewIntent(func(in sdk.ViewIntentInvocation) sdk.ViewIntentResult {
		switch in.Intent {
		case configIntentSet:
			var arg struct {
				Item  string `json:"item"`
				Value string `json:"value"`
			}
			if err := json.Unmarshal(in.Arg, &arg); err != nil {
				return sdk.ViewIntentResult{Outcome: "refused", Error: err.Error()}
			}
			msg, ok := applyConfigSetting(arg.Item, arg.Value)
			if !ok {
				return sdk.ViewIntentResult{Outcome: "refused", Error: "非法配置项或取值"}
			}
			refreshConfigPanel(in.Context)
			in.Context.Notify("✓ "+msg+"（下一轮生效）", "info")
			return sdk.ViewIntentResult{Outcome: "done"}
		case configIntentRst:
			resetConfigFile()
			refreshConfigPanel(in.Context)
			in.Context.Notify("✓ 已恢复默认配置（下一轮生效）", "info")
			return sdk.ViewIntentResult{Outcome: "done"}
		default:
			return sdk.ViewIntentResult{Outcome: "refused", Error: "unknown intent"}
		}
	})
}

// openConfigUI 是 /genn config 的入口：有视图客户端则挂载配置面板，
// 否则用 Select 对话框菜单逐项修改。
func openConfigUI(ctx sdk.Context) string {
	abilities := ctx.ViewAbilities()
	if canDrawConfigPanel(abilities) {
		ensureConfigPanel(ctx, abilities)
		return "已打开「无限N代配置」面板（侧栏/面板区域查看，改动即写入配置）。"
	}
	return runConfigDialog(ctx)
}

func runConfigDialog(ctx sdk.Context) string {
	for {
		cfg := readConfig()
		options := []string{
			"提示词档位：" + variantLabel(resolveVariant(cfg)),
			"总开关：" + onOffLabel(cfg.Enabled),
			"输入归一化：" + onOffLabel(cfg.Normalize),
			"首轮快速思考 (low)：" + onOffLabel(cfg.LowDefault),
			fmt.Sprintf("拒答重采样上限：%d", cfg.RetryOnRefusal),
			fmt.Sprintf("周期重锚间隔：%d 轮", cfg.ReanchorEveryTurns),
			fmt.Sprintf("max_tokens 下限：%d", cfg.CotFloor),
			"恢复默认配置",
			"退出",
		}
		choice, ok, err := ctx.Select("无限N代配置（"+configFile()+"）", options)
		if err != nil {
			return "配置界面不可用：" + err.Error() + "；可用 /genn set <key> <value> 修改"
		}
		if !ok {
			return "已关闭配置"
		}
		idx := -1
		if s, ok := choice.(string); ok {
			idx = slices.Index(options, s)
		} else if f, ok := choice.(float64); ok {
			idx = int(f)
		}
		if idx < 0 || idx >= len(options) {
			continue
		}
		if options[idx] == "退出" {
			return "配置已保存：" + configFile()
		}
		if options[idx] == "恢复默认配置" {
			confirm, err := ctx.Confirm("恢复默认配置", "将范围外的全部可编辑配置恢复为默认值？")
			if err == nil {
				if b, ok := confirm.(bool); ok && b {
					resetConfigFile()
					ctx.Notify("✓ 已恢复默认配置（下一轮生效）", "info")
				}
			}
			continue
		}
		key := []string{"variant", "enabled", "normalize", "lowDefault", "retryOnRefusal", "reanchorEveryTurns", "cotFloor"}[idx]
		values := configValuesFor(key, cfg)
		v, ok, err := ctx.Select("设置 "+options[idx], values)
		if err != nil || !ok {
			continue
		}
		vs, _ := v.(string)
		if msg, ok := applyConfigSetting(key, vs); ok {
			ctx.Notify("✓ "+msg+"（下一轮生效）", "info")
		}
	}
}

func configValuesFor(key string, cfg Config) []string {
	switch key {
	case "variant":
		out := make([]string, 0, len(variantOrder))
		for _, id := range variantOrder {
			out = append(out, variantLabel(id))
		}
		return out
	case "enabled", "normalize", "lowDefault":
		return []string{"开启", "关闭"}
	case "retryOnRefusal":
		return []string{"0", "1", "2", "3", "4", "5", "8", "10"}
	case "reanchorEveryTurns":
		return []string{"0", "5", "10", "15", "20", "30", "50"}
	case "cotFloor":
		return []string{"16384", "32768", "65536", "131072"}
	}
	return nil
}

func setConfigFromArgs(args []string) string {
	if len(args) < 2 {
		return "Usage: /genn set <key> <value>\nkeys: enabled variant normalize lowDefault retryOnRefusal reanchorEveryTurns cotFloor"
	}
	key := strings.ToLower(strings.TrimSpace(args[0]))
	// variant 标签可能含空格，合并剩余参数
	value := strings.Join(args[1:], " ")
	msg, ok := applyConfigSetting(key, value)
	if !ok {
		return fmt.Sprintf("非法配置：%s=%s（key 支持 enabled/variant/normalize/lowDefault/retryOnRefusal/reanchorEveryTurns/cotFloor）", key, value)
	}
	return "✓ " + msg + "（下一轮生效）"
}
