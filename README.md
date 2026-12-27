# OpenSAI <img src="logo.png" width=40 style="position: absolute; bottom: 0">

Open-source implementation of SAI (SimpleAI) in Go with support for Telegram, Discord (including native slash commands), and a local console mode.

![Static Badge](https://img.shields.io/badge/language-Go-blue) ![](https://img.shields.io/github/commit-activity/w/z3nnix/openSAI/main) ![](https://img.shields.io/github/stars/z3nnix/openSAI?style=flat-square)

# Setup

Install Go (`1.22+`):

- **Debian/Ubuntu:** `sudo apt install golang`
- **Arch/Manjaro/Artix:** `sudo pacman -S go`
- **Gentoo:** `emerge --ask dev-lang/go`
- **Other:** https://go.dev/doc/install

## Configuration

Copy `config.example.toml` to `config.toml` in the repository root and edit it:

```bash
cp config.example.toml config.toml
```

All settings live in `config.toml`:
- `[tokens]`: set `telegram`, `discord`, or ``both`` to run multiple platforms simultaneously. Empty fields fall back to `TELEGRAM_TOKEN` and `DISCORD_TOKEN` environment variables.
- `[bot]`: description (`info`), response engine (`stupidV1` or `embeddingsV1`), command prefix, trigger `names`, and `responses`.
- `[behavior]`: typing delay, random reply interval (`random_reply_every`), repeat-avoidance history size, and phrase learning blocklist.
- `[rate_limit]`: global soft/hard limits and window duration.
- `[discord]`: native slash command registration (`/fetch`, `/amnesia`) and optional `guild_id` for instant command sync.
- `[storage]`: paths for `vocabulary.bot`, `neglected.bot`, and `local_dicts`.
- `[logging]`: set `enabled = false` to disable writing to `logs.bot` (or `true` to log to `logging.file`).
- `[console]`: set `enabled = true` to test locally via stdin/stdout without network tokens.

> **Discord setup:** Enable the **Message Content Intent** for your bot in the Discord Developer Portal so it can read channel messages.

## Build & Run

```bash
go build -o bot .
./bot
```

You can also pass a custom config path:

```bash
./bot -config /path/to/config.toml
```

### Engine list
- `stupidV1`: classic SimpleAI engine (exact name match, random vocabulary reply)
- `embeddingsV1`: modified engine (rune-based similarity search on exact name match, substring mention handling)
