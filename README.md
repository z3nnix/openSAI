# OpenSAI <img src="assets/logo.png" width=40 style="position: absolute; bottom: 0">

Open-source implementation of SAI (SimpleAI) written in Go. Works with Telegram, Discord, and local console.

![Static Badge](https://img.shields.io/badge/language-Go-blue) ![](https://img.shields.io/github/commit-activity/w/z3nnix/openSAI/main) ![](https://img.shields.io/github/stars/z3nnix/openSAI?style=flat-square)

# Setup

Install Go (`1.22+`):

- **Debian/Ubuntu:** `sudo apt install golang`
- **Arch/Manjaro/Artix:** `sudo pacman -S go`
- **Gentoo:** `emerge --ask dev-lang/go`
- **Other:** https://go.dev/doc/install

## Configuration

Copy `configs/config.example.toml` to `config.toml` and edit it:

```bash
cp configs/config.example.toml config.toml
```

Main sections in `config.toml`:
- `[tokens]` - fill in `telegram`, `discord`, or both (empty fields fall back to `TELEGRAM_TOKEN` / `DISCORD_TOKEN`)
- `[bot]` - bot `info`, `engine` (`stupidV1`, `embeddingsV1`, `lenkaV1`), prefix, trigger `names`, and `responses`
- `[behavior]` - typing delay, random reply frequency, recent history size, and learn blocklist
- `[rate_limit]` - global soft/hard limits and window size
- `[discord]` - slash commands (`/fetch`, `/amnesia`) and optional `guild_id` for fast sync
- `[storage]` - paths to `data/vocabulary.bot`, `data/neglected.bot`, and `data/local_dicts`
- `[logging]` - optional file logging (`data/logs.bot` by default)
- `[console]` - stdin/stdout mode for local testing without tokens
- `[lenka]` - endpoint and sampling params for `lenkaV1`

For Discord, turn on **Message Content Intent** in the Developer Portal or the bot won't see messages.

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

| Name | Desc. |
| --- | --- |
| `stupidV1` | classic SimpleAI engine (random vocabulary reply) |
| `embeddingsV1` | rune-based Levenshtein similarity search over vocabulary |
| `lenkaV1` | HTTP inference engine (like llama.cpp), recommended with [Lenka-LM](https://github.com/z3nnix/Lenka-LM) |