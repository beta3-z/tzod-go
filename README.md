# tzod-go

A port of [Tank: Zone of Death](https://github.com/les-sosna/tzod) by Andrey Aristarkhov to Go, with network play.
Plan, state and decisions: [PLAN.md](PLAN.md). License: GPL v3.

## Play

```bash
go run ./cmd/tzod
```

| Action | Keys |
|---|---|
| Drive | WASD or arrows: W and S go forward and back, A and D turn |
| Aim and shoot | mouse, left button or space |
| Swap your weapon for another one | E or right button |
| Headlights at night | F |
| Chat, scores, pause | T, Tab, Esc |
| Full screen, debug line | F11, F3 |

A tank appears without a weapon: drive over one to take it.
To drive where the key points on the screen, choose "Steering: by screen" in the settings.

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
