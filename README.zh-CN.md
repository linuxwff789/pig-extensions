# PiG 扩展（不随 relay 分发）

这里放置不内嵌进 `pig-android` relay 二进制的 PiG 扩展。

## 扩展

- [fetch](extensions/fetch/README.zh-CN.md) — 网页抓取/搜索/证据核对工具，内嵌并自动安装 Android arm64 obscura。

- [rtk](extensions/rtk/README.zh-CN.md) — 把 `bash` 工具调用重写成 `rtk`
  压缩输出形式（`PATH` 需要 `rtk >= 0.23.0`）。

- [pig-infinite-gen-n-go](packages/pig-infinite-gen-n-go/README.md) — 提示词包、
  输入规范化、漂移守卫和投递工具（上游 `Minglink/dsh-infinite-gen-n` 的 Go
  移植），附带 `genn-*` skills。

## 安装

```bash
pig install ~/dev/pig-extensions/extensions/rtk
```

或手工在 `~/.pig/agent/settings.json` 的 `packages` 加入：

```json
"../../dev/pig-extensions/extensions/rtk"
```
