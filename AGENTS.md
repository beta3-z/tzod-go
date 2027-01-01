# Agent instructions: tzod-go

Applies to every coding agent. The game is a Go port of "Tank: Zone of Death". The original in C++ is expected in
`../tzod`, commit `80b827ec`: it is a reference, do not change it.

## Code style
- MUST NOT write comments in code. Names and structure say what the code does; the reason for a change goes in the
  commit message. Rules that names cannot show go in this file.
- The only exception is a comment that a tool reads: `//go:` directives and `#!` lines.
- Code and documents are in English. New texts of the interface go in `internal/client/lang.go` with a translation.

## Rules
- Only the server decides. A single player game runs the same server inside the client.
- `sim` does not import graphics or network. It gives events, the client makes particles, tracks, light and sound.
- No global mutable state: many matches live in one process.
- Randomness in `sim` comes only from the generator of the world. The spread of a shot depends on the tank and the number
  of the shot (`World.seeded`), so the server and the prediction get the same one. `World.likeOriginal` keeps the
  single generator of the original and its bots, which get stuck at corners, for the tests that compare with it.
- The lightning (`KindShock`) goes with its tank and, without a target in sight, destroys this tank. The original has this line commented out:
  the difference is on purpose.
- The gauss turret stays out while it sees a tank and rests `gaussTurretRest` after two shots: each rail shoots again when
  its coils (`coilGlow`) are cold for the eye. It hides as soon as it loses the tank. The original hides it after each two shots: the difference is on purpose.
- The server moves the newest objects first, as the original does. This order decides matches.
- Any change of the wire format changes `protocol.Version`.
- `server`, `lobby`, `catalog` and `admin` do not import each other: `cmd/tzod-server` connects them. The state of the lobby belongs
  to the goroutine of `Lobby.Run`, others change it only through `Lobby.do`, which must never wait for a player.
- Addresses of players are personal data: only the admin page and the log may show them, never a message to players.
- The path of the admin page is its only protection: it is only in `state/admin-path` and must not get to a log, to `Referer` or to an answer to others.
- `web/admin` is written for Solid 2, which differs from Solid 1 and React: read
  https://raw.githubusercontent.com/solidjs/solid/main/packages/solid/CHEATSHEET.md first. TypeScript stays at 6.
- What only the owner of a tank needs is left out for other players in `Snapshot.For` and `BodiesFor`.
- Numbers from a server are checked in `client/trust.go`: a bad server must not crash or hang the client.
- Always compile scripts with `Engine.load`, call `Engine.charge` in functions that take much memory, and never give
  scripts a part of a longer string: it keeps the whole in memory. A search with a pattern such as `.-.-.-x` cannot be
  interrupted, so mods of strangers need a separate process.
- Received maps stay in memory, are never saved or hosted, and their scripts are not run.
- `data/themes/<name>` holds only the pictures that differ from `data/sprites`, with the same names and frames: a missing one is
  taken from there. `tools/themes/paint.py` (Python with numpy and Pillow, and Go for its font) draws them and also
  `particle_wood`, `glow`, `gauss_glow`, `minigun_spin`, `plasma_parts` and `bfg_glow` of Classic: change the script and not the files. A pixel of TGA brighter than its alpha adds light.
- On large screens the world is drawn with `worldDetail` pixels for a unit of the map (`canvas.detail`), texts and menus over it with
  one. Code that draws to `canvas.dst` itself multiplies by `canvas.scale()`. Military has two pixels for a unit (`DENSE`).
- Themes of players (`own_theme.go`) may come from strangers: check size, frames and numbers before use, a mistake costs one picture.
- Effects go through `effects.add` (`marks.go`): a short one further than `attention` from the screen is not made, a mark on the ground stays
  and is not stepped. What makes many particles asks `effects.near` before its loop, but leaves its marks first. Lights go through
  `effects.shine`, which adds their reach. Sounds and messages are never cut.
- The look of Military: ground and walls are dark and quiet, hulls stand out, guns are lighter than hulls and known by the shape when
  filled with black, one small glow has the colour of the shot. Light comes from the upper left, `shade.go` casts shadows of walls.
- Texts of a battle take `sprites.small()` and `sprites.title()`: with `hud_small` in the theme letters have own widths (`advances`) and
  are drawn on the detailed world. `canopy.go` makes crowns of trees over the repeated leaves.
- Menus and the editor are drawn on a `canvas` like the battle and take `sprites.text()` and the colours of `sprites.look()` (`colors.go`), never
  own numbers of colours. `title.go` is the scene behind the menus of a theme with `hud_small`: a `game` without a server, with the letters of the
  name built of walls. Classic keeps `gui_splash`.
- The age of a shot comes only from `tankView.shotAge`. A gun that never shot has the finite `neverShot`, never an infinity: a sine of it is NaN, and
  what has NaN in its place is silently not drawn. `guns_test.go` draws every gun in every theme just taken, shooting and at rest: a new
  gun in `gunSprites` is checked there by itself.
- `battle_test.go` draws a whole battle and looks for NaN in all that is drawn. Code that fills its own triangles calls `canvas.saw`, otherwise the
  test does not see it. A `tankView` of the game is made only by `newTankView`.
- Turrets of Military are solids: `Solid` in `paint.py` draws meshes from above with a perspective. `BUNKERS` are seen by frames of `_wake` (base and
  doors, without a gun) and `_rise` (only the gun, cut by the edge of the shaft), the last one is the same as the gun itself. In Classic `_wake` has
  both. `turrets.go` puts them together and adds shadows, recoil, heat and the hatch of the launcher, which has to be closed again before the next shot.
- What moves on a gun between shots (disk, hot nozzle, ram) is in `motion.go`. `nozzle` in the `.lua` of the flamethrower is where its fire begins.
- The rays of a hologram (`holograms` in `paint.py`) must look as what makes the sign: they start in the lamp, end exactly on its near edge
  (`reached`) or, fainter, behind it on the corners of its back (`corners`), move with it. The wave of light runs only over the sign, never along the rays.
- Marks of damage (`wear.go`) are only a picture, each client makes its own from events and health.
- Waves (`waves.go`), light behind walls (`light.go`) and the own tank under leaves (`cover.go`) are drawn to their pictures before the frame starts.
  Leaves, also their edges on the cells around the wood, show the own tank, walls, water, crates, items and, fainter, turrets and mines: the wood must hide other tanks.
- Draw the things of a map with `inOrder`: Go gives them in a random order, and things that overlap would flicker.
- Ripples (`ripples.go`) are a grid of heights that only the client steps. It lies only around the screen (`game.sight`) and follows the camera. Never draw a wave as a light shape: lift or push the grid, and
  `water.kage` shades it and reflects lamps by its slopes. The calm swell is made there too: no moving texture lies on the water. All `imageSrcNAt` of Kage take positions of the image 0. A shield with `dome` and `comb` in its `.lua` is not drawn
  from its picture: `sparkle.go` lights some of its combs, never all at once and never none, and `combs.go` answers a hit.
- `barrels` in the `.lua` of a gun is where its barrels leave the body: `recoil.go` slides what is in front of it under the rest.
- `relief/` of a theme holds the slopes of its pictures (red to the right, green down), `paint.py` writes them from the same heights.
  `relief.go` draws the slopes of everything in sight and `shine.kage` lights the sides that look at a lamp. A new wall or body needs both.
- Drops of water (`splash.go`) have a height over the ground: a higher one is bigger and its shadow is further away.
- Never draw to another image between two draws to the final screen: Ebitengine then clears the screen on macOS. Pictures of
  a frame are made by the `prepare…` functions at the start of `drawDetailed`.

## How to check
- `go test -race ./...` and `GOOS=js GOARCH=wasm go build -o /dev/null ./cmd/tzod`.
- The admin page: `pnpm check` in `web/admin`, `pnpm storybook` shows its parts.
- Tests of the prediction run the server and the client by ticks (`tickSession`), not by a real clock.
- `internal/sim/original_test.go` compares with records of the C++ original. `tools/original/record.sh` makes them:
  `build` once, then `collisions`, `drive <map> <tanks> <seed> <default|heavy>`,
  `range <weapon or turret class> <boosted: 0, 1> <seed>` or
  `match <map> <players> <bot: 0 none, 1 medium, 2 hard> <seed> <ticks>`.
- A tank is wider than a cell, so a way for it needs two: `reach_test.go` checks that it gets to all items and respawn points.
  `internal/sim/testdata/maps` keeps the maps of the original that have records, only to compare with them. A new record needs its map there.
- A frame of the game: `go run ./cmd/tzod -play dm2 -demo -shot a.png -shot-at 10s`. `-lag 150ms` adds a delay.
  A bad network: `-lag 150ms -lag-jitter 40ms -lag-loss 2`.
- Broken maps: `go test -run xxx -fuzz FuzzReceivedMap -fuzztime 30s -fuzzminimizetime 1x ./internal/sim`.
