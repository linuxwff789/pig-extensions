# PiG extensions (not shipped with the relay)

Extensions for [PiG](https://github.com/Pi-in-Go/PiG) that are kept here instead
of being embedded in `pig-android`'s relay binary.

## Extensions

- [fetch](extensions/fetch/README.md) — web fetch/search/source-check tools with bundled obscura auto-install (Android arm64).

- [rtk](extensions/rtk/README.md) — rewrites `bash` tool calls into compressed
  `rtk` equivalents (`rtk >= 0.23.0` required in `PATH`).

- [pig-infinite-gen-n-go](packages/pig-infinite-gen-n-go/README.md) — prompt
  bundles, input normalization, drift guard and delivery tools (upstream
  `Minglink/dsh-infinite-gen-n` Go port), including the `genn-*` skills.

## Install

```bash
pig install ~/dev/pig-extensions/extensions/rtk
```

Or add the path to `~/.pig/agent/settings.json` under `packages`:

```json
"../../dev/pig-extensions/extensions/rtk"
```
