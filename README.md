# tzod-go

A port of [Tank: Zone of Death](https://github.com/les-sosna/tzod) by Andrey Aristarkhov to Go, with network play.
Rules for changes: [AGENTS.md](AGENTS.md). License: GPL v3.

## Play

```bash
go run ./cmd/tzod
```

| Action | Usual keys |
|---|---|
| Drive | WASD or arrows: W and S go forward and back, A and D turn |
| Aim and shoot | mouse, left button or space |
| Reload the autocannon before it is empty | R |
| Swap your weapon for another one | E or right button |
| Headlights at night | F |
| Chat, scores, pause | T, Tab, Esc |
| Full screen | F11, or Ctrl+Cmd+F on macOS |
| Debug line | F3 |

To start in full screen this time only, without changing the settings: `go run ./cmd/tzod -fullscreen`.

Keys can be changed in the settings. There you can also aim without the mouse, and drive where the key points on the
screen. Menus work with the mouse and with arrows and Enter.

A tank appears without a weapon: drive over one to take it.

In the campaign a victory gives from one to three stars, depending on the difficulty. The next tier opens when all maps
of the previous one are won.

## Map editor

It is in the main menu. Choose an object on the right and paint with the left button, the right one erases, one more
click turns. F5 plays the map at once, F1 shows all keys.

Your maps are kept apart from those of the game, in `tzod-go/maps` of the directory for settings
(`~/Library/Application Support` on macOS, `%AppData%` on Windows, `~/.config` on Linux). They appear in the list of
maps. The original game can open these maps too.

When you play your map with others, they receive it from you when they join: the whole file, with the names of the author
and the link. It stays in their memory until they leave and is not saved. Scripts of the map run only on your computer.

## Server

To play over a local network:

```bash
go run ./cmd/tzod-server -addr :8080 -maps dm2,dm3 -bots 3
```

Anyone who knows the address can join. To let in only those who know a password, set it before the start:

```bash
TZOD_PASSWORD=secret go run ./cmd/tzod-server -addr :8080
```

The game asks for it on the page "Join a server", and "Host a server" has a field for it. The password itself is not sent
and not saved, but the connection is not encrypted: others in the same network can read the chat. A short password can be
guessed from what they record. For a public server put a proxy with HTTPS before it and join by `wss://`.

Behind a proxy on the same computer:

```bash
go run ./cmd/tzod-server -addr localhost:8080 -proxy 127.0.0.1,::1 -health localhost:8081 -idle 5m
```

- `-proxy`: addresses or networks of your proxies. Only they may tell the address of a player in `X-Forwarded-For`. The
  proxy must replace this header or add the address of the player to its end, never pass it on as it came.
- `-health`: a separate address for `/healthz`. It answers 204 while the match runs, else 503. Do not open it to players.
- `-idle`: disconnects players who do nothing for so long. It is off by default, so set it for a public server.
- `-per-address`: how many players may join from one address, 4 by default. Players on the computer of the server are not
  counted when there is no proxy. People behind one router, in a dormitory or at a mobile operator can share an address:
  raise the number if they are refused, 0 is no limit.
- `-heavy=false`: forbids the heavy tank.

If the match fails, the server writes the reason to the log and ends with an error, so let a service manager start it again.

Lua mods and scenarios: `-script mod.lua` and `-scenario "campaign/Battle City.lua"`.

## Browser

```bash
tools/web.sh
```

```bash
go run ./cmd/tzod-server -web bin/web
```

Then open http://localhost:8080.

## Checks

```bash
go test -race ./...
```
