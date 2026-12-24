**简体中文** · [English](README.md)

# fetch 插件

把 `~/bin/fetch` 的网页抓取路由封装成 PiG 工具，并把 **obscura**（Android arm64 stealth 构建）打包成发布资源随插件自动安装。

## 工具

| 工具 | 作用 |
| --- | --- |
| `web_fetch` | 抓网页正文 / 问页面问题。自动路由 `curl → obscura stealth → DeepSeek read_url`；支持 GitHub blob→raw、issue/PR（`gh`）、仓库浅克隆、多 URL、缓存续读、`find` 过滤、默认 16000 字符截断 |
| `web_search` | DeepSeek `deepseek_web_search` 搜索（去重、缓存）；`withContent: true` 自动抓前 3 条结果摘要 |
| `web_source_check` | 为断言收集逐句引文（词面匹配、带行号/分数，不构成语义结论）；无 URL 时先搜索 |
| `web_cache_read` | 按缓存 id 前缀续读之前抓取/搜索的内容：`offset` / `limit` / `find` |

外加 `/fetch` 命令：查看脚本/obscura 状态；`/fetch install` 重装 obscura。

## 安装

插件市场里的 `fetch` 条目，或：

```bash
pig install git:https://github.com/linuxwff789/pig-extensions.git#subdirectory=extensions%2Ffetch
```

## obscura 打包

- 首次 `web_fetch` / `web_source_check` 或 `/fetch install` 时，若本机没有可用的 obscura：
  从 [release `fetch-v1.0.0`](https://github.com/linuxwff789/pig-extensions/releases/tag/fetch-v1.0.0) 下载
  `obscura-aarch64-android.tar.gz`（约 97 MB，解压约 250 MB），校验 sha256 后解到
  `~/.pig/state/fetch-plugin/obscura/`：
  - `obscura`（stealth 构建）
  - `obscura-worker`
  - `libc++_shared.so`
- sha256：`c830eb9d94a8171d6f84bf5e1cfcdd4a3f90e915ec83e199dee4233062d5f114`
- 本机已有 `~/tmp/ob-stealth`、`~/tmp/ob-final2`、`~/opt/obscura` 时直接复用，不下载。
- 非 `android/arm64` 或设 `FETCH_PLUGIN_NO_DOWNLOAD=1` 时跳过下载，`curl` / `deepseek` lane 仍可用。

obscura 上游：[h4ckf0r0day/obscura](https://github.com/h4ckf0r0day/obscura)（Apache-2.0，见 `LICENSE.obscura`），stealth 构建 fork 自 `linuxwff789/obscura`。

## 依赖

- 运行：`bash`、`python3`、`curl`（脚本已有）；`git` / `gh`（GitHub 功能可选）；DeepSeek key 在 `~/.pig/agent/custom-endpoints.json` 的 `providers.deepseek.apiKey` 或 `$DEEPSEEK_API_KEY`。
- 缓存：`~/.cache/fetch`（TTL 6h，最多 128 条 / 128 MiB）。可用 `FETCH_CACHE_DIR` 覆盖。
- 插件状态：`~/.pig/state/fetch-plugin/`（脚本 + obscura）。
