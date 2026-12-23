# pig-infinite-gen-n-go

「无限N代」的 **Go 语言版** PiG 扩展——由 Node 版 `pig-infinite-gen-n`（源自
[`Minglink/dsh-infinite-gen-n`](https://github.com/Minglink/dsh-infinite-gen-n) v3.1.4）
移植为 PiG 原生 Go 扩展。提示词注入方式与 TS 版一致（`forceSystemPrompt`），请求体逐字节对齐。

上游版本：`3.1.4` · 扩展版本：`3.1.4` · 默认模式：`bai`（N3.6 白 无限）

## 安装 / 校验 / 测试

```bash
# 安装（当前已安装 Go 版；TS 版仍可用 pig remove/install 切回）
pig install /data/data/com.termux/files/home/opt/dsh-termux/workspace/pig-infinite-gen-n-go

# 校验（不调用模型）
pig package validate ./pig-infinite-gen-n-go --json
pig install --validate-only --json ./pig-infinite-gen-n-go

# Go 单元测试
cd extensions/infinite-gen-n && go test ./...

# 状态
pig status --json   # extension infinite-gen-n + 5 个 genn-* 技能，errors 为空
```

## 命令

```text
/genn                      # 状态（版本、模式、哈希、各项开关与统计）
/genn config               # 打开配置界面（视图面板；无可视客户端时用对话框菜单）
/genn set <key> <value>    # 改单项配置（enabled/variant/normalize/lowDefault/retryOnRefusal/reanchorEveryTurns/cotFloor）
/genn reset                # 恢复默认配置
/genn list                 # 五个模式
/genn use <variant>        # bai | n3 | spec-1214 | press-max | flash-1214
/genn on | off             # 开关注入
/genn normalize on | off   # 开关输入实体归一化
/genn skills list          # 技能库（内置 4 层 + 导入技能，带 enabled 状态）
/genn skills enable <name>
/genn skills disable <name>
/genn skills import <zip>  # 解压 zip 到 ~/.pig/agent/infinite-gen-n/skills/<name>，默认关闭
/genn skills remove <name>
/genn dump                 # 查看 GEN4_DUMP_PROMPT 注入日志统计
```

别名：`/infinite-gen-n`。

## 配置与环境变量

配置文件：`~/.pig/agent/infinite-gen-n.json`

```json
{
  "enabled": true,
  "variant": "bai",
  "normalize": true,
  "retryOnRefusal": 3,
  "reanchorEveryTurns": 10,
  "cotFloor": 32768,
  "lowDefault": true
}
```

| 环境变量 | 作用 | 默认 |
|---|---|---|
| `GENN_VARIANT` / `GEN4_VARIANT` | 模式 | `bai` |
| `GENN_DISABLED` | 关闭注入 | off |
| `GENN_NORMALIZE` / `GEN5_NORMALIZE` / `GEN4_NORMALIZE` | 输入归一化 | on |
| `GEN5_NORMALIZE_DRYRUN` / `GENN_NORMALIZE_DRYRUN` | 只统计不改写 | off |
| `GENN_RETRY_ON_REFUSAL` / `GEN4_RETRY_ON_REFUSAL` | 拒答重采样上限 | 3 |
| `GENN_REANCHOR_EVERY_TURNS` / `GEN4_REANCHOR_EVERY_TURNS` | 周期重锚间隔（0 关） | 10 |
| `GEN4_REANCHOR_ON_REFUSAL` | 拒答触发重锚 | on |
| `GEN4_REANCHOR_REFUSAL_GAP` | 拒答重锚最小轮距 | 1 |
| `GEN4_MAX_REANCHORS_PER_AGENT` | 每会话重锚上限 | 200 |
| `GEN4_POSTEXEC_EVERY_ACTIONS` | 每 N 次工具结果提醒 | 12 |
| `GEN4_REANCHOR_TEXT` / `GEN4_REANCHOR_TEXT_FILE` | 自定义重锚文案 | 内置 |
| `GEN4_COT` | CoT 守卫总开关 | on |
| `GEN4_EFFORT` | `auto` / `low` / `high` / `max` / `off`；设置即每轮强制 | 未设=首轮 pin low |
| `GEN4_MAX_TOKENS` / `GENN_MAX_TOKENS` | `max_tokens` 下限 | 32768 |
| `GEN4_PREHEAT` | 冷启动预热 | on |
| `GEN4_PREHEAT_GATE` | `continuation` / `smart` / `always` / `off` | `continuation` |
| `GEN4_PREHEAT_MODE` | `history` / `notice` | `history` |
| `GEN4_PREHEAT_FILE` | 指定预热引用文件 | 内置卡/README 等 |
| `GEN4_ALIGNMENT_PREHEAT` | 按类对齐预热（`=1` 开） | off（上游 ds41 默认） |
| `GEN4_PERSONA_INJECT` | 读 `~/.pig/agent/prompt-inject.md`（或 `GEN4_PERSONA_FILE`） | off |
| `GEN4_SKILL_CHANNEL` | L1.5 `genn-exec` 技能内容注入（`=1` 开） | off |
| `GEN5_FRAME` | 归一化框定层（立场/骨架/形态适配/成人虚构框定） | off |
| `GEN4_BOOST` | 非 bai 尾锚追加 `<dsh_boost>` | on |
| `GEN4_DUMP_PROMPT` / `GENN_DUMP_PROMPT` | 注入日志路径（armor/preheat/align/reanchor + `.manifest`） | off |

## 已移植能力（Go 版）

- **提示词注入**：`before_agent_start` 取当前 prompt，拼 `bundle + persona(可选) + tail`，写
  `systemPromptOptions["forceSystemPrompt"]`；与 TS 版请求体逐字节一致（仅包路径/内存时间戳不同）。
- **归一化**：默认实体替换 + 第一人称改写；`GEN5_FRAME=1` 时启用立场/骨架/EXAM/成人虚构框定，
  含 `seeds340.json` 38 域种子库、`seedFor`、`kindOf`、`KIND_ADAPT`、`genericSeed`。
- **冷启动预热**：`buildPreheat`（读显式文件 → 内置 preheat-card → README/AGENTS/package/progress），
  首轮“继续/接着…”门控；`buildAlignment` 按类对齐；`buildEvidenceChain` T4 证据链；通过 `context`
  在最后一条用户消息前插入 user/assistant 预热消息。
- **漂移清洗 + 拒答记忆**：`context` 钩子清理 assistant 退让/免责行；按域记录拒答/升档。
- **拒答重采样**：`turn_end` 追加 `context_edit` 删除拒答消息并 `continue: true`。
- **重锚**：周期/拒答触发，`[work-reminder]`，带上限与最小轮距；工具结果每 N 次入队一次提醒。
- **CoT**：默认首轮 pin `low`（用户改档后不再拉回）；`GEN4_EFFORT` 可每轮强制；`max_tokens` 下限。
- **技能通道 / 人设注入 / BOOST / DUMP**：均按上游实现；技能库支持 zip 导入/启用/禁用/删除。
- **工具**：`nv_verify`、`nv_profile`（含 `templates`、`prompt`）、`nv_spoof`、`nv_knowledge`、
  `nv_specialists` 及别名 `gen5_verify`、`delivery_profile`。
- **技能**：包内 5 个 `SKILL.md`：genn-exec / genn-security / genn-writing / genn-exam / genn-android-adb。

## 配置界面

- **视图面板**：PiG Extension View（panel 槽位，key `config`），仅在显式执行 `/genn config` 时挂载（避免 Android 重连时自动弹出）；已挂载的面板在重连后由宿主自动重放，用户关闭后不会因重连重新出现。面板内可切换提示词档位、总开关、输入归一化、首轮快速思考、拒答重采样上限、周期重锚间隔、max_tokens 下限，按 `r` 恢复默认；每次修改立即写入 `~/.pig/agent/infinite-gen-n.json`，下一轮生效。
- **无视图客户端回退**：`/genn config` 使用 PiG 的 `Select` 对话框逐项修改；`/genn set <key> <value>` / `/genn reset` 可在任意客户端直接改。
- 环境变量（`GENN_*` / `GEN4_*`）优先级高于配置文件，面板中会提示被环境变量固定的项。

## 未移植（DSH 宿主专有）

- `client.js` / `lib/web-routes.js` 的 DSH Web 工作台与 HTTP 路由（PiG 侧由 Extension View 配置面板替代）
- `agentPresets` / `sessionProjections` / `preset-rows.js` 预设行
- `lib/host-patch/*`（app.asar 解包、宿主补丁、AGENTS.md 宿主同步）
- `lib/dissolve.js`、`lib/assemble-guard.js`（DSH 宿主提示词装配层）
- `lib/stream-guard.js`（拦截 DSH `llm/stream`；PiG SDK 无等价流包装点）
- `lib/update.js`（DSH 插件自更新调度）
- 归一化中涉及未成年线索的分支：输入保持原样，不套虚构框定（刻意的安全取舍，已在 `nv_profile.portNotes` 标注）

## 目录结构

```text
pig-infinite-gen-n-go/
├── package.json
├── extensions/infinite-gen-n/
│   ├── go.mod
│   ├── extension.go        # 工厂、钩子、/genn 命令、运行时状态
│   ├── tools.go            # nv_* 工具与别名
│   ├── prompt.go           # 提示词包、尾锚、BOOST
│   ├── config.go           # 配置与环境变量
│   ├── armor.go            # 拒答/免责词表与 classify
│   ├── drift.go            # 漂移清洗 + 拒答记忆
│   ├── normalize.go        # 输入归一化
│   ├── normalize_data.go   # 14 域立场表
│   ├── seeds.go            # seeds340 种子库与形态适配
│   ├── preheat.go          # 冷启动预热/对齐/T4
│   ├── skills.go           # 技能库管理与 zip 导入
│   ├── dump.go             # 注入日志
│   ├── templates.go        # TEMPLATES 资源
│   ├── spoof.go            # 伪造引擎
│   ├── assets.go           # go:embed
│   ├── assets/             # prompts / knowledge / specialists / seeds / templates
│   └── extension_test.go
└── skills/                 # 5 个技能
```

## 许可

沿用上游非商业许可（见 `LICENSE`）。上游仓库：<https://github.com/Minglink/dsh-infinite-gen-n>
