# tzod-go: porting "Tank: Zone of Death" to Go

This file is meant for work over several sessions. A new session starts here: read "State", take the first open
stage, and update this file at the end.

- Original (C++): `../tzod`, commit `80b827ec`. It is a reference, do not change it.
- License: GPL v3, same as the original (the port is a derivative work).
- Code and documents are in English. The game is in English by default, Russian is chosen in the settings;
  add new texts of the interface to `internal/client/lang.go`, a test checks that.

## State

All stages are done, the menu is new, maps are sent to players who do not have them, and a server may have a password. The client predicts its own shots and corrects them with each snapshot; the wire format is version 9. Left: the small things from "What else can be done", and checks by a human: how the controls feel and how it sounds.

## Decisions

| Question | Decision | Why |
|---|---|---|
| Client | Ebitengine v2 | 2D, all desktop systems and the browser |
| Who simulates the world | Only the server | The original used lockstep: one slow player held up everyone, and a desync broke the match |
| Simulation step | Fixed, 60 Hz | In the original it depended on the frame rate |
| Transport | WebSocket | Simple and works in the browser. The game logic does not depend on it, so UDP can replace it if needed |
| Own shots | Predicted on the client and corrected by the server | The own tank is shown ahead of the snapshots, so its shots must start from the predicted tank rather than from an old snapshot |
| Single player | The same server inside the client | One logic for both modes |
| Scripts | Lua via gopher-lua (Lua 5.1, as in the original) | Needed for mods; only the server runs scripts |
| Numbers | `float32` and the constants of the original | To keep the feel of the controls |

## Structure

- `internal/mapfile`: reads and writes `.tzod` maps
- `internal/sim`: world, physics, weapons, bots. Does not import graphics or network
- `internal/protocol`: messages between client and server
- `internal/server`: matches and broadcasting, works without a screen
- `internal/netclient`: connection to a server, shared by the client and the tests
- `internal/client`: Ebitengine, sound, input, menu, display between snapshots
- `internal/script`: Lua: maps, mods, scenarios
- `cmd/tzod-server`: the server; `cmd/tzod`: the game (also for the browser, `tools/web.sh`)
- `cmd/tzod-probe`: drivers without graphics, to check the server
- `tools/original`: records references from the C++ original

Rules:
- No global mutable state: many matches live in one process.
- Randomness in `sim` comes only from the generator of the world, so that tests repeat.
- The client creates particles, tracks and light. `sim` gives events ("an explosion here").

## Stages

1. Base: maps, physics, tanks, protocol, server. **Done.**
2. Client: sprites, map, camera, controls, shooting. **Done.**
3. Network: input queue by ticks, prediction, smoothing, reconnection. **Done.**
4. Content: 10 weapons, items, 4 turrets, bots, deathmatch with teams and limits. **Done.**
5. Lua: both generations of the API, mods (`-script`), scenarios (`-scenario`). **Done**, see the limits below.
6. Shell: effects, sound, music, night, menu, chat, score table. **Done.**
7. Optional:
   - [x] Battle City campaign (a 2007 scenario from the git history, only the messages are translated) and Demo
   - [x] Browser version
   - [x] Map editor (not in the browser)

### What else can be done
- A server list (lobby): for now the address is typed by hand.
- `ai_march`, `ai_attack`, `ai_pickup`, `ai_stop` in Lua: the last version of the original did not have them either.
- `msgbox` dialogs in Lua: for now the text is shown and the first option is chosen.
- The editor in the browser, it needs a place for files.
- Gamepad, two players on one screen, speed of the game.

## How to check

- `go test -race ./...`: physics, maps, protocol, server with a client over a real WebSocket.
- Comparison with the original: `tools/original/record.sh` records trajectories and collisions from C++, and
  `internal/sim/original_test.go` compares Go with them. Check new weapons the same way.
  It needs the original in `../tzod`. Run `build` once, then:
  - `record.sh collisions`
  - `record.sh drive <map> <tanks> <seed> <default|heavy>`
  - `record.sh range <weapon or turret class> <boosted: 0, 1> <seed>`
  - `record.sh match <map> <players> <bot: 0 none, 1 medium, 2 hard> <seed> <ticks>`
- Whole matches: `TestMatchLikeOriginal` also compares the state of the random generator with C++, so it catches any
  difference in logic. `TestRangeLikeOriginal` does the same for every weapon and turret.
- Live server: `go run ./cmd/tzod-server`, then `go run ./cmd/tzod-probe`.
- Client: `go run ./cmd/tzod -play dm2 -demo -shot a.png -shot-at 10s` saves a frame (the display must be awake);
  `-lag 150ms` adds a delay, F3 shows the debug line.
- Broken maps: `go test -run xxx -fuzz FuzzReceivedMap -fuzztime 30s -fuzzminimizetime 1x ./internal/sim`; without the last
  option it spends all the time on making its examples shorter.
- Feel of the controls: a human compares it with the original.

## Where things are in the original

| Topic | Files |
|---|---|
| World, step, tracing | `game/gc/World.cpp`, `game/gc/inc/gc/World.inl` |
| Physics | `game/gc/RigidBody.cpp`, `game/gc/RigidBodyDynamic.cpp` |
| Tank | `game/gc/Vehicle.cpp`, `game/gc/VehicleClasses.cpp` |
| Walls | `game/gc/Wall.cpp` |
| Weapons and projectiles | `game/gc/Weapons.cpp`, `game/gc/WeaponBase.cpp`, `game/gc/Projectiles.cpp` |
| Bots | `game/ai/` |
| Rules | `game/ctx/Deathmatch.cpp` |
| Lua | `game/script/`, `game/gclua/` |
| Rendering | `game/render/`, `engine/video/` |
| Old network code (removed) | `git show 'a176e5a7^:src/net/TankServer.cpp'` |

## Journal

### 2026-12-29, stage 1
- Physics matches C++ on 7 records of 400 ticks and on 2000 single collisions. After that trajectories drift apart
  because of rounding: the original built with other compiler flags drifts away from itself in the same way.
- The iteration order matters for the match: the original goes from newer objects to older ones.
- The collision depth of cut walls is approximate in the original. Kept as is.
- Differences from the original: on maps that only have team spawn points (`01`-`05`, `Two Fortresses`) a player
  without a team gets one automatically; if all points are taken, the respawn is delayed instead of cancelled.
- Objects that `sim` did not have yet (weapons, items, turrets, woods, spotlights, triggers) were skipped on loading.
- Checked locally: 16 drivers on the largest map, 30 snapshots per second, about 18 KB/s per player.

### 2026-12-29, stages 2-7
- Weapons, items, turrets and bots are compared with C++ on 22 matches and 24 shooting ranges. Records are trimmed
  where the original built with other flags drifts away from itself. Checked on arm64, amd64 and with the race detector.
- The reference is slightly changed (see `tools/original/record.sh`): time is in double, respawn when the points are
  taken, a bot forgets its old path after death.
- Quirks of the original that are kept: a boosted flamethrower heals those it touches.
- Maps `01`-`05` turned out to be stages of Battle City. The scenario is restored from commit `4be63ec8`.
- In old maps the name of the `corner` attribute is quoted. The last version of the original did not understand it,
  the port does.
- With a 150 ms delay: 15 corrections of the player's tank in 410 frames, 2 pixels on average.
- The largest map with 15 bots: 60 frames per second, about 25% of one core (M4 Pro).

### 2026-12-29, after the first play
- Easy bots shoot again. The original switched it off in 2019 (commit `6c9dc893`), before that all levels did.
- To keep easy bots weaker, they shoot in bursts of 0.5 s with 3 s of rest (our difference). They destroy the player
  about half as often as the medium ones: 69 against 150 kills in two hours of game time, `internal/sim/bot_test.go`.
  Measure this on hours of game time: in 20 minutes the noise is larger than the difference.
- The project is translated into English, and the language of the interface is a setting. Messages of the campaign
  scenarios are only in English. Cyrillic is still supported in names, chat and old Windows-1251 mods.

### 2026-12-29, after the first review
- Fixed: chat from a client without a player crashed the match; long texts were cut inside a character; there were no
  limits for connections, messages and chat; scripts could take all the memory or block the match for minutes.
- Limits of scripts are in `internal/script/limits.go` and `memory.go`. The interpreter has no memory quota, so strings
  are limited in every function that makes them longer, and the operator `..` is replaced when a script is compiled.
  One engine may use 64 MB, measured by walking its tables and its stack. A moment later than that it is stopped, so
  the peak can be several times higher. Always compile scripts with `Engine.load`, call `Engine.charge` in new functions
  that take much memory by themselves, and never give scripts a part of a longer string: it keeps the whole in memory.
- Ten timeouts in a minute or too much memory stop the scripts. A scenario is then restarted, a usual map plays on.
- Known gap: one search with a pattern such as `.-.-.-x` can still take very long, it cannot be interrupted.
  Run mods of strangers in a separate process or container.
- Limits of connections are in `internal/server/limit.go`: the number of players plus 32, and 8 joining at once from
  one address. Those who play are not counted, so many players may share an address. Behind a proxy all addresses are
  local, so the proxy must limit them.
- The crosshair replaces the mouse cursor (`internal/client/aim.go`). Its circle is the real spread at that distance,
  `BodyState.Spread`. The marks in front of the gun that the original had are removed at the request of the user.
- Never draw to another image between two draws to the final screen: Ebitengine then clears the screen on macOS.
- Lua stays 5.1. It is what the original and its mods use, and gopher-lua v1.1.2 is the latest version.

### 2026-12-29, map editor
- `editor_doc.go` is the map with undo, layers and the grid, it does not draw. `editor.go` is the mouse, keys and the
  picture, which is drawn by the code of the game (`game.still`). `editor_ui.go` has panels and windows, `ui.go` has
  buttons: they are described anew every tick.
- All 79 maps stay the same byte by byte after reading and writing. Unknown objects and properties are kept.
- Maps of the player are in the directory of settings and never replace those of the game. A client looks for the
  version that the server has, so equal names are not a problem.

### 2026-12-29, new menu
- `pages.go` has the pages, `shell.go` what they share. A page is a function that is called every tick, `app.menu` is
  the current one. Buttons register themselves, so arrows go to the nearest one (`ui.walk`).
- The campaign (`campaign.go`) follows the rules of the original: stars are the difficulty of a victory, and a tier opens
  after victories on all maps of the previous one. The server plays one round with a very long break after it.
- A player chooses a team (protocol version 3), and every bot has its own name, tank, team and difficulty
  (`server.Config.Roster`).
- Pictures of maps are drawn by the game itself, one in a frame (`preview.go`).
- Settings keep only the keys that differ from the usual ones.

### 2026-12-29, maps over the network and passwords
- Protocol version 4. The server speaks first: `Challenge` has its version and a nonce. A client answers with a proof
  made of the password (`protocol/password.go`), so the password itself is never sent. An empty password lets everyone in.
- A client without the map asks for it by its hash and skips everything until the second `Welcome`. The server sends a map
  to a client once in a round.
- Received maps are only in memory (`assets.received`) until the player leaves. They are never saved, edited or hosted,
  and their scripts are not run. `mapfile.Unpack` checks everything before the use; its limits are in `transfer.go`.
- `client/trust.go` refuses impossible numbers from a server. A bad server can still slow the client down or send
  nonsense, but it must not crash it: `hostile_test.go` and `received_test.go` check that.
- Passwords are not saved in the settings and not taken from arguments: other users of the computer see those.

### 2026-12-30, prediction of the own shots
- Protocol version 9. `sim/predict.go` repeats the weapon and the projectiles of the own tank, also after its death.
  Copies from the server are never drawn. Hits, damage and explosions still come from the server.
- Shots and projectiles are matched by serial numbers, not by ticks. Shards of a disk get theirs from the disk
  (`shardSerial`), so nobody has to count them.
- A shot of the server is hidden only if the client has predicted a shot with the same number at about the same time
  (`sameShotTicks`). The number alone is not enough: the server may refuse a shot, and the next real one gets its number.
  Until the client learns about a new weapon it shows a few shots of the old one. `EventLaunch` and
  `EventHit` complete the trails of the shots that were predicted wrong or not at all.
- `Snapshot.For` and `BodiesFor` leave out what only the owner of a tank needs, so the reload of others is not sent to a
  player. `Event.Owner` is for this filter only and is not sent.
- `Event.Ref` depends on the type: the number of the shot in `EventShoot` of a tank, the player who fires in
  `EventLaunch` (0 for other players), the body in `EventHit`, the tank in `EventPickup`, the player in `EventSpawn`
  and the killer in `EventKill`. Typed events would be clearer, that is work for another branch.
- `Projectile.KindState` is one number with another meaning for every kind: turns and bounces left of a disk, power of
  a gauss ray, remaining life of a spark, the player followed by a rocket or a BFG core.
- The spread of a shot depends only on the tank and the number of the shot (`World.seeded`), so the server and the client
  get the same one, as well as the shake of a hot minigun and the shards of a disk. Only the sparks of a flamethrower
  differ, they turn at random all the way, and disks that push their own tank. A corrected shot slides to its place
  (`keepShots`). The original has one generator for everything: `World.oneSeed` keeps that for
  the tests that compare with it.
- The server moves the newest objects first. A gun made by a script after the tank turns before it, a gun of the map after
  it: `FlagGunFirst` tells that to the client. The first shot of such a gun after a snapshot may still miss one tick of
  the turn of the tank.
- The time until the next shot is sent as float64: many reloads are whole numbers of ticks, and float32 misses the tick.

### 2026-12-29, review of the editor and of sending maps
- Keys that change the map stop dragging (`editor.letGo`). The draft that is tried from the editor lives until the
  player comes back (`app.leave`). Whether a name is taken is asked from the file system, it may ignore the case.
- The limits of `mapfile/transfer.go` fit the largest map of the editor, 256x256 filled with walls and woods. A map
  that still cannot be sent can be saved and played alone, the editor warns about it, and it is not hosted.

### 2026-12-29, crates that cannot be destroyed
- Crates with no health in the map (`health_max` is 0) cannot be destroyed, as in the original. Now they look different:
  `data/sprites/crate02.tga` is `crate01.tga` with an iron frame and rib, it is ours. The rules have not changed.
