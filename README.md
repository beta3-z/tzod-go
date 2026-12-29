# tzod-go

A port of [Tank: Zone of Death](https://github.com/les-sosna/tzod) by Andrey Aristarkhov to Go, with network play.
Plan, state and decisions: [PLAN.md](PLAN.md). License: GPL v3.

## Play

```bash
go run ./cmd/tzod
```

| Action | Usual keys |
|---|---|
| Drive | WASD or arrows: W and S go forward and back, A and D turn |
| Aim and shoot | mouse, left button or space |
| Swap your weapon for another one | E or right button |
| Headlights at night | F |
| Chat, scores, pause | T, Tab, Esc |
| Full screen, debug line | F11, F3 |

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
maps. To play your map with others, they need the same file there. The original game can open these maps too.

## Server

To play over a local network:

```bash
go run ./cmd/tzod-server -addr :8080 -maps dm2,dm3 -bots 3
```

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
