# PiG extensions (not shipped with the relay)

Extensions for [PiG](https://github.com/Pi-in-Go/PiG) that are kept here instead
of being embedded in `pig-android`'s relay binary.

## Extensions

- [rtk](extensions/rtk/README.md) — rewrites `bash` tool calls into compressed
  `rtk` equivalents (`rtk >= 0.23.0` required in `PATH`).

## Install

```bash
pig install ~/dev/pig-extensions/extensions/rtk
```

Or add the path to `~/.pig/agent/settings.json` under `packages`:

```json
"../../dev/pig-extensions/extensions/rtk"
```
