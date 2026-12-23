# PiG 扩展（不随 relay 分发）

这里放置不内嵌进 `pig-android` relay 二进制的 PiG 扩展。

## 扩展

- [rtk](extensions/rtk/README.zh-CN.md) — 把 `bash` 工具调用重写成 `rtk`
  压缩输出形式（`PATH` 需要 `rtk >= 0.23.0`）。

## 安装

```bash
pig install ~/dev/pig-extensions/extensions/rtk
```

或手工在 `~/.pig/agent/settings.json` 的 `packages` 加入：

```json
"../../dev/pig-extensions/extensions/rtk"
```
