[简体中文](README.zh-CN.md) · **English**

# fetch extension

Packages the `~/bin/fetch` web-fetch router as PiG tools and bundles the Android arm64 stealth build of **obscura** as a release asset installed automatically.

## Tools

| Tool | Purpose |
| --- | --- |
| `web_fetch` | Fetch page content or ask a question about a page. Auto route `curl → obscura stealth → DeepSeek read_url`; GitHub blob→raw, issues/PRs (`gh`) and shallow clones; multi-URL; cache id resume; `find`; 16k-char default cap |
| `web_search` | DeepSeek `deepseek_web_search` search (dedupe + cache); `withContent: true` fetches top 3 results |
| `web_source_check` | Collect passage-level citations for a claim (lexical match, line numbers/scores; no semantic verdict). Searches first when no URL is given |
| `web_cache_read` | Read cached fetch/search output by id prefix with `offset` / `limit` / `find` |

Plus `/fetch` to show plugin/obscura status and `/fetch install` to reinstall obscura.

## Install

Install the `fetch` entry from the PiG plugin market, or:

```bash
pig install git:https://github.com/linuxwff789/pig-extensions.git#subdirectory=extensions%2Ffetch
```

## Bundled obscura

On first `web_fetch` / `web_source_check` or `/fetch install`, if no local obscura is found the plugin downloads
`obscura-aarch64-android.tar.gz` (~97 MB, ~250 MB unpacked) from
[release `fetch-v1.0.0`](https://github.com/linuxwff789/pig-extensions/releases/tag/fetch-v1.0.0),
verifies sha256 and extracts it to `~/.pig/state/fetch-plugin/obscura/` (`obscura`, `obscura-worker`, `libc++_shared.so`).

- sha256: `c830eb9d94a8171d6f84bf5e1cfcdd4a3f90e915ec83e199dee4233062d5f114`
- Existing `~/tmp/ob-stealth`, `~/tmp/ob-final2` or `~/opt/obscura` are reused without downloading.
- On non `android/arm64`, or with `FETCH_PLUGIN_NO_DOWNLOAD=1`, the download is skipped and the `curl`/`deepseek` lanes still work.

Upstream obscura: [h4ckf0r0day/obscura](https://github.com/h4ckf0r0day/obscura) (Apache-2.0, see `LICENSE.obscura`); the stealth build comes from the `linuxwff789/obscura` fork.

## Requirements

- Runtime: `bash`, `python3`, `curl`; optional `git` / `gh` for GitHub features. DeepSeek key in `~/.pig/agent/custom-endpoints.json` (`providers.deepseek.apiKey`) or `$DEEPSEEK_API_KEY`.
- Cache: `~/.cache/fetch` (6h TTL, max 128 entries / 128 MiB; override with `FETCH_CACHE_DIR`).
- Plugin state: `~/.pig/state/fetch-plugin/`.
