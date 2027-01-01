# tzod-go

A port of [Tank: Zone of Death](https://github.com/les-sosna/tzod) by Andrey Aristarkhov to Go, with network play.
Rules for changes: [AGENTS.md](AGENTS.md). License: GPL v3. The letters of Military are made of the
Go fonts by Bigelow & Holmes, see [their license](data/themes/military/LICENSE-Go-fonts.txt).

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

To look farther, hold the cursor at the very edge of the screen for a moment: the camera shifts that way and shows less
behind the tank. It returns as soon as the cursor leaves the edge. "Look ahead" in the settings of controls says
how far, 0% switches it off.

A tank appears without a weapon: drive over one to take it.

"Look of the game" in the settings of screen changes the pictures: Classic as in the original (only the first aid kit
pulses, walls and tanks have softer shadows and shots light the floor) or Military. Everybody sees their own choice. In
Military a tank wears out as it loses health, on the side where it was hit, and a repair makes it like new.
"High detail" draws the world with twice as many lines on screens over about 880 lines. "Light of shots" chooses whether
walls stop the light of shots and explosions. "Relief in the light" lets them light the sides of walls, crates and tanks
in Military, it needs shadows.

In the campaign a victory gives from one to three stars, depending on the difficulty. The next tier opens when all maps
of the previous one are won.

### What computer it needs

| | Least | For Military with everything on |
|---|---|---|
| Processor | 4 cores, 64 bit | 6 cores |
| Graphics | built-in, such as Radeon Vega 8 | GeForce GTX 1060 or similar |
| Memory | 8 GB with built-in graphics, else 4 GB | 8 GB |
| Disk | 100 MB | 100 MB |

Only two graphics cards of one laptop (Ryzen 9 5900HX) were measured, the rest of the table is an estimate. One frame at
1920 x 1080 with ten tanks and explosions takes:

| Military, soft shadows and relief | Built-in Radeon | GeForce RTX 3070 Laptop |
|---|---|---|
| without high detail | 9 ms | 7 ms |
| with high detail | 12 ms | 7 ms |
| with high detail and a lake on a ninth of the screen | 16 ms | 9 ms |

60 frames a second need less than 16.7 ms. F3 shows the frames a second. If there are too few, change one thing at a time
in the settings, on the page of sound and screen, and look again:

1. Turn off "High detail". It helps most when the graphics card is slow.
2. Turn off "Relief in the light". Shadows stay.
3. Set "Light of shots" to simple. Shadows cost little, so this step gives less.
4. Set "Look of the game" to Classic. It has no waves on water and few effects, and it is the lightest.

Maps with large lakes are the heaviest in Military. Fewer bots help when the processor is slow.

### Your own look

Make a folder in `tzod-go/themes` of the directory for settings (it is shown on the same page) and put pictures there, for
example `themes/mine/crate01.png` or `themes/mine/skin/blue.png`. The names are those of `data/sprites`, what you do not
draw is taken from Classic. The folder appears in the settings, one more click on its button reads the pictures again. The
easiest start is a copy of `data/themes/military`. A picture with twice as many pixels needs `xscale = 0.5` and `yscale = 0.5` in its `.lua`, a
pivot is in pixels of the picture.

- Pictures are PNG or TGA, at most 2048 pixels on a side. Tanks and weapons look to the right.
- An animation keeps the number of its frames, only `pu_health` and `pu_booster` may have twice as many. A file `.lua` with the same name describes them, as in `data/sprites`:
  `xframes`, `yframes`, `xpivot`, `ypivot`, and `xscale = 0.5`, `yscale = 0.5` for a picture of double size. `barrels` in
  `weap_ac.lua`, `weap_cannon.lua` and `weap_mg2.lua` is the distance from the left edge to the barrels, which go back after a shot.
- `wear` (scratches, chips and soot, four of each) and `wear_dust` are the damage of tanks. Without them tanks stay clean.
  `crate_wear` is three stages of damage drawn over a crate. `rest` in `particle_brick.lua` and `particle_wood.lua` is
  how many seconds pieces lie on the floor.
- `gauss_glow` (3 x 3, of the size of `weap_gauss`) lies over the gauss after a shot: five white coils, which get their colour in the
  game, and four empty cells of its charge. A theme with its own `weap_gauss` and without it has no glow.
- `minigun_spin` (3 x 3, of the size of `weap_mg2`) are only the barrels of the minigun: eight steps of a turn by one barrel and
  the white glow of hot ones. A theme with its own `weap_mg2` and without it changes `weap_mg1` and `weap_mg2` in turn.
- `plasma_parts` (3 x 2, of the size of `weap_plazma`): the plasma gun without its prongs, the upper prong, the lower one, the
  empty window and the white ball that grows between them. A theme with its own `weap_plazma` and without it does not move them.
- `bfg_glow` (3 x 2, of the size of `weap_bfg`) lies over the BFG: white light of the rear ribs, the front ribs, the collar and the
  window, then the empty window. A theme with its own `weap_bfg` and without it does not show how the gun is pumped.
- `turret_mg_rise` and `turret_gauss_rise` (6 x 4): only the gun that comes out of its bunker, drawn over `turret_mg_wake` and
  `turret_gauss_wake`. Without them these two show the gun themselves, as in Classic.
- `turret_mg_spin` (3 x 3, like `minigun_spin`, but each of the eight steps is the whole gun) and `turret_rocket_load` (8 x 4: the launcher
  from the shot, with its mouth open and hot, to the closed hatch and all lamps lit). A theme with its own `turret_mg` or `turret_rocket` and without them does not move these parts.
- `turret_gauss_glow` (5 x 2): white light of the five coils of the upper rail of the gauss turret, then of the lower one.
- More pictures that Classic does not have, each can be left out: `ground_decal` (4 x 2 things on the floor),
  `wall_stain` (4), `wood_light`, `cloud_shadow`, `vignette`, `mote`, `shock_ring`, `ember_bigblast`,
  `ember_smallblast`, `particle_soot` (16 frames), `particle_dust` (8).
- A picture with a mistake is taken from Classic, the settings say what is wrong.

Only you see your look. In a browser there are no own looks.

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
guessed from what they record. For a public server put a proxy with HTTPS before it.

The game joins an address of a local network by `ws://` and port 8080, any other by `wss://`. To choose yourself, write
the whole address: `ws://example.com:8080/ws`.

A server with rooms, where players choose maps and rules themselves or start a quick game with those who are there:

```bash
go run ./cmd/tzod-server -addr :8080 -rooms 10
```

Here `-maps` are the maps of quick games, and players can choose any map from `data/maps`. The rules are set in the room, so
`-players`, `-bots`, `-frags` and similar flags do nothing, and there is no chat. A player who loses the connection has 30
seconds to come back to the same room with the same score.

The owner of a room sets the map, the rules, the teams and a password, removes players, can reset the room to the
usual settings and close it for everybody. A game lasts one round and starts when half of the players are ready with the owner, but at least two.
An owner who is alone can play with bots. Others can join it later. An owner who does nothing for 5 minutes before a
game leaves the room, and the next player owns it. Quick games are always open and do not count among the rooms.

Behind a proxy on the same computer:

```bash
go run ./cmd/tzod-server -addr localhost:8080 -proxy 127.0.0.1,::1 -health localhost:8081 -idle 5m
```

- `-proxy`: addresses or networks of your proxies. Only they may tell the address of a player in `X-Forwarded-For`. The
  proxy must replace this header or add the address of the player to its end, never pass it on as it came.
- `-health`: a separate address for `/healthz`. It answers 204 while all matches run, else 503. Do not open it to players.
- `-idle`: takes players who do nothing for so long out of the match. It is off by default, so set it for a public server.
  With `-rooms` they return to the lobby.
- `-per-address`: how many players may join from one address, 64 by default. Players on the computer of the server are not
  counted when there is no proxy. People behind one router, in a dormitory or at a mobile operator can share an address:
  raise the number if they are refused, 0 is no limit, a negative number is an error.
- `-heavy=false`: forbids the heavy tank.

If the only match fails, the server writes the reason to the log and ends with an error, so let a service manager start
it again. With `-rooms` only the room of the failed match ends its game.

The admin page shows rooms and players, changes the number of rooms, closes rooms, removes players, sends a message to
everybody and stops accepting new players. Build it with Node.js 26 and pnpm:

```bash
tools/admin.sh
```

```bash
go run ./cmd/tzod-server -addr localhost:8080 -rooms 10 -admin bin/admin -state state
```

The server makes a random path for the page and keeps it only in the file `state/admin-path`. With `7c0f…` in the file
the page is at `http://localhost:8080/7c0f…/`. **There is no password: whoever has this link rules the server and sees the
addresses of players.** With `-admin` the server starts only on a local address such as `localhost:8080`: open the page on
the same computer or through a proxy with HTTPS, and keep the path out of the logs of the proxy. To get a new path, delete `state/admin-path` and restart the server.

- `-state`: the directory for the path and the number of rooms set on the page, which is used instead of `-rooms` after
  a restart. "Accept nobody new" is switched off by a restart.
- Actions of the administrator go to the common log of the server with the fields `action` and `remote`. They are never
  dropped, unlike other records that come too often.
- `-max-rooms`: the largest number of rooms that the page can set, 50 by default.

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
