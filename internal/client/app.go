package client

import (
	"errors"
	"fmt"
	"image/png"
	"io/fs"
	"log/slog"
	"math"
	"math/rand/v2"
	"net"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"tzod/internal/mapfile"
	"tzod/internal/protocol"
	"tzod/internal/script"
	"tzod/internal/server"
	"tzod/internal/sim"
)

const viewHeight = 768 // the picture has this height on any screen

func itoa(n int) string { return strconv.Itoa(n) }

// assets are loaded once.
type assets struct {
	lang    string // see languages
	data    fs.FS
	user    fs.FS // files of the player, may be nil
	sprites sprites
	sounds  *soundBank
	lights  lights
	maps    []string
	ownMaps []string        // of the player
	draft   *server.MapFile // is being tried from the editor
	skins   []string
}

func loadAssets(data fs.FS) (*assets, error) {
	a := &assets{data: data, user: userFiles()}
	var err error
	if a.sprites, err = loadSprites(data); err != nil {
		return nil, err
	}
	if a.sounds, err = loadSounds(data); err != nil {
		return nil, err
	}
	if err := a.findMaps(); err != nil {
		return nil, err
	}
	for name, s := range a.sprites {
		if skin, ok := strings.CutPrefix(name, "skin/"); ok && len(s.frames) == 1 {
			a.skins = append(a.skins, skin)
		}
	}
	slices.Sort(a.skins)
	if len(a.maps) == 0 || len(a.skins) == 0 {
		return nil, errors.New("the data directory has no maps or tanks")
	}
	return a, nil
}

// Options come from the command line.
type Options struct {
	Data     fs.FS
	Server   string        // where the page has come from, in a browser
	Connect  string        // join this server at once
	Play     string        // start a game with bots on this map at once
	Scenario string        // start this scenario at once
	Bots     int           // for Play, -1 is as in the settings
	Night    bool          // for Play
	Demo     bool          // the computer presses the keys
	Lag      time.Duration // artificial network delay
	Shot     string        // save a picture to this file and quit
	ShotAt   time.Duration // when to do it
}

type app struct {
	opt       Options
	set       settings
	assets    *assets
	link      *link
	game      *game
	menu      *menu // nil while playing or editing
	editor    *editor
	notice    string
	size      [2]int
	chat      *string
	lightsOff bool
	aim       aim
	final     *ebiten.Image // the whole screen with the crosshair
	demo      sim.Control
	ticks     int
	shot      bool
	quit      bool
	debug     bool
	server    string // address of the remote server, or empty
	retries   int
}

// Run opens the window and returns when the player quits.
func Run(opt Options) error {
	set, err := loadSettings()
	if err != nil {
		slog.Warn("settings are not loaded", "err", err)
	}
	if opt.Shot != "" {
		set.Volume, set.Music = 0, 0 // nobody listens
	}
	if opt.Server != "" {
		set.Address = opt.Server
	}
	a := &app{opt: opt, set: set, debug: opt.Demo, size: [2]int{1024, viewHeight}}
	if a.assets, err = loadAssets(opt.Data); err != nil {
		return err
	}
	a.applySettings()
	if err := a.assets.sounds.startMusic(opt.Data, float32(a.set.Music)/100); err != nil {
		slog.Warn("no music", "err", err)
	}
	a.menu = a.mainMenu()
	switch {
	case opt.Connect != "":
		a.join(opt.Connect)
	case opt.Scenario != "":
		a.startScenario("campaign/" + opt.Scenario + ".lua")
	case opt.Play != "":
		a.set.Map, a.set.Night = opt.Play, opt.Night
		if opt.Bots >= 0 {
			a.set.Bots = opt.Bots
		}
		a.start("")
	}
	ebiten.SetWindowTitle("Tank: Zone of Death")
	ebiten.SetWindowSize(1024, viewHeight)
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	ebiten.SetRunnableOnUnfocused(true)
	err = ebiten.RunGame(a)
	a.leave("")
	if opt.Shot == "" && !opt.Demo {
		err = errors.Join(err, a.set.save())
	}
	return err
}

func (a *app) applySettings() {
	a.assets.lang = a.set.Lang
	a.assets.sounds.volume = float32(a.set.Volume) / 100
	a.assets.sounds.setMusicVolume(float32(a.set.Music) / 100)
	if ebiten.IsFullscreen() != a.set.FullScreen {
		ebiten.SetFullscreen(a.set.FullScreen)
	}
}

func (a *app) hello() protocol.Hello {
	return protocol.Hello{Nick: a.set.Nick, Class: a.set.Class, Skin: a.set.Skin}
}

func (a *app) join(address string) {
	a.leave("")
	a.server = address
	a.notice = a.assets.trf("Connecting to %s", address)
	a.link = connect(normalizeAddress(address), a.hello(), a.opt.Lag)
	a.menu = a.waitMenu()
}

// start runs a server with the chosen settings and joins it. The chosen map
// goes first, then the rest of them in turn.
func (a *app) start(addr string) {
	a.leave("")
	maps, err := a.assets.mapRotation(a.set.Map)
	if err != nil {
		a.fail(err)
		return
	}
	a.play(addr, maps)
}

func (a *app) play(addr string, maps []server.MapFile) {
	cfg := server.Config{
		Maps: maps, MaxPlayers: 16, Bots: a.set.Bots, Difficulty: sim.Difficulty(a.set.Difficulty),
		FragLimit: a.set.Frags, TimeLimit: time.Duration(a.set.Minutes) * time.Minute, Night: a.set.Night,
		Seed: rand.Uint32(), StartScripts: startScripts, Log: slog.Default(),
	}
	l, err := host(cfg, addr, a.hello(), a.opt.Lag)
	if err != nil {
		a.fail(err)
		return
	}
	a.link, a.notice = l, a.assets.tr("Starting the game")
	a.menu = a.waitMenu()
}

func startScripts(w *sim.World, m *mapfile.Map) (server.Scripts, error) {
	return script.StartMap(w, m, "", slog.Default())
}

// startScenario runs a scenario from the campaign directory.
func (a *app) startScenario(file string) {
	a.leave("")
	code, err := fs.ReadFile(a.assets.data, file)
	if err != nil {
		a.fail(err)
		return
	}
	cfg := server.Config{MaxPlayers: 4, Log: slog.Default(), StartScenario: func() (server.Scenario, error) {
		return script.StartScenario(string(code), a.assets.data, rand.Uint32(), slog.Default())
	}}
	l, err := host(cfg, "", a.hello(), a.opt.Lag)
	if err != nil {
		a.fail(err)
		return
	}
	a.link, a.notice = l, a.assets.tr("Starting the scenario")
	a.menu = a.waitMenu()
}

func (a *app) fail(err error) {
	slog.Error("game failed", "err", err)
	a.leave(a.assets.trf("Error: %s", a.assets.tr(err.Error())))
}

// leave returns to the main menu.
func (a *app) leave(notice string) {
	if a.link != nil {
		a.link.cancel()
		go func(in <-chan protocol.Message) {
			for range in { // let the connection finish
			}
		}(a.link.in)
		a.link = nil
	}
	a.assets.sounds.stopAll()
	a.game, a.chat, a.notice = nil, nil, notice
	a.server, a.retries = "", 0
	if a.menu = a.mainMenu(); a.editor != nil {
		a.menu = nil // go back to the map
		if notice != "" {
			a.editor.warn(notice)
			a.notice = ""
		}
	}
}

func (a *app) Layout(width, height int) (int, int) {
	if height > 0 {
		a.size = [2]int{max(640, width*viewHeight/height), viewHeight}
	}
	return a.size[0], a.size[1]
}

func (a *app) Update() error {
	a.ticks++
	a.assets.sounds.step()
	a.receive()
	if inpututil.IsKeyJustPressed(ebiten.KeyF3) {
		a.debug = !a.debug
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyF11) {
		a.set.FullScreen = !a.set.FullScreen
		a.applySettings()
	}
	switch {
	case a.editing():
		a.editor.update(readInput(), a.size[0], a.size[1])
	case a.menu != nil:
		a.menu.update(a.size[0], a.size[1], a.assets.sounds)
	case a.chat != nil:
		a.typeChat()
	default:
		if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
			a.menu = a.pauseMenu()
			a.pause(true)
		}
		if inpututil.IsKeyJustPressed(ebiten.KeyF) {
			a.lightsOff = !a.lightsOff
		}
		if inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyT) {
			a.chat = new("")
			ebiten.AppendInputChars(nil)
		}
	}
	if a.paused() && a.ticks%sim.TickRate == 0 {
		a.link.send(&protocol.Input{Seq: a.game.seq}) // show that we are still here
	}
	if g := a.game; g != nil && !a.paused() {
		in := g.control(a.controls())
		a.link.send(&in)
		g.step()
	}
	a.showCursor(!a.aiming())
	if a.quit || a.shot {
		return ebiten.Termination
	}
	return nil
}

// aiming reports whether the mouse aims the gun now, so there is a crosshair
// instead of the usual cursor.
func (a *app) aiming() bool {
	return a.game != nil && a.menu == nil && a.chat == nil && ebiten.IsFocused()
}

func (a *app) showCursor(show bool) {
	mode := ebiten.CursorModeHidden
	if show {
		mode = ebiten.CursorModeVisible
	}
	if ebiten.CursorMode() != mode {
		ebiten.SetCursorMode(mode)
	}
}

// editing reports whether the editor is on the screen. While a map is being
// tried, the editor waits.
func (a *app) editing() bool { return a.editor != nil && a.link == nil && a.menu == nil }

func (a *app) openEditor() {
	a.editor = newEditor(a.assets, a.try, func() {
		a.editor = nil
		a.menu = a.mainMenu()
	})
	a.menu = nil
}

// try plays a map from the editor.
func (a *app) try(name string, data []byte) {
	a.leave("")
	a.assets.draft = &server.MapFile{Name: name, Data: data}
	a.play("", []server.MapFile{*a.assets.draft})
}

// alone reports whether the game can be paused.
func (a *app) alone() bool {
	return a.link != nil && a.link.match != nil && a.game != nil && len(a.game.humans()) < 2
}

func (a *app) paused() bool { return a.menu != nil && a.alone() }

func (a *app) pause(on bool) {
	if a.link != nil && a.link.match != nil {
		a.link.match.SetPaused(on && a.alone())
	}
}

func (g *game) humans() []protocol.Player {
	return slices.DeleteFunc(slices.Clone(g.order), func(p protocol.Player) bool { return p.Bot })
}

// receive handles everything that has come from the server.
func (a *app) receive() {
	for a.link != nil {
		select {
		case m, ok := <-a.link.in:
			if !ok {
				const maxRetries = 3
				if server := a.server; server != "" && a.retries < maxRetries && (a.game != nil || a.retries > 0) {
					retries := a.retries + 1
					a.join(server)
					a.retries = retries
					a.notice = a.assets.trf("Connection lost, attempt %d of %d", retries, maxRetries)
					return
				}
				text := a.assets.tr("The connection is closed")
				if a.link.err != nil {
					text = a.assets.trf("No connection: %s", a.link.err)
				}
				a.leave(shorten(text, 90))
				return
			}
			if err := a.message(m); err != nil {
				a.fail(err)
				return
			}
		default:
			return
		}
	}
}

func (a *app) message(m protocol.Message) error {
	if w, ok := m.(*protocol.Welcome); ok {
		var clock float64
		var seq uint32
		starting := a.game == nil
		if !starting {
			clock, seq = a.game.clock, a.game.seq
		}
		a.assets.sounds.stopAll()
		g, err := newGame(a.assets, w, clock)
		if err != nil {
			return err
		}
		g.seq = seq // the server remembers the numbers of inputs
		if starting || a.game.welcome.Map != w.Map {
			g.say(a.assets.trf("Map %s", strings.TrimSuffix(path.Base(w.Map), path.Ext(w.Map))))
		}
		if !starting {
			g.banner = a.game.banner
		}
		a.game = g
		if starting {
			a.menu, a.notice, a.retries = nil, "", 0
		}
		return nil
	}
	g := a.game
	if g == nil {
		return errors.New("the server sent messages in a wrong order")
	}
	switch m := m.(type) {
	case *protocol.Snapshot:
		g.receive(m)
	case *protocol.Players:
		g.setPlayers(m.Players)
	case *protocol.RoundEnd:
		g.roundEnd, g.endedAt = int(m.NextIn), g.clock
		a.assets.sounds.play("misc/limit", g.camera)
	case *protocol.Chat:
		if m.PlayerID == 0 {
			g.banner = message{m.Text, g.clock}
		} else {
			g.say(g.nick(m.PlayerID) + ": " + m.Text)
		}
	}
	return nil
}

func (a *app) typeChat() {
	edit(a.chat, 100)
	switch {
	case inpututil.IsKeyJustPressed(ebiten.KeyEscape):
		a.chat = nil
	case inpututil.IsKeyJustPressed(ebiten.KeyEnter):
		if text := strings.TrimSpace(*a.chat); text != "" {
			a.link.send(&protocol.Chat{Text: text})
		}
		a.chat = nil
	}
}

func anyKey(keys ...ebiten.Key) bool { return slices.ContainsFunc(keys, ebiten.IsKeyPressed) }

func axis(minus, plus bool) (v float32) {
	if minus {
		v--
	}
	if plus {
		v++
	}
	return v
}

// controls turns keys and the mouse into what the tank must do.
func (a *app) controls() sim.Control {
	g := a.game
	if a.opt.Demo {
		return a.demoControls()
	}
	c := sim.Control{Light: g.welcome.Night && !a.lightsOff}
	if !g.alive {
		a.aim.step(sim.BodyState{}, 0) // no gun, so the circle shrinks
	}
	if a.menu != nil || a.chat != nil || !g.alive {
		return c
	}
	up, down := anyKey(ebiten.KeyW, ebiten.KeyArrowUp), anyKey(ebiten.KeyS, ebiten.KeyArrowDown)
	left, right := anyKey(ebiten.KeyA, ebiten.KeyArrowLeft), anyKey(ebiten.KeyD, ebiten.KeyArrowRight)
	dir := g.own.Dir
	if a.set.Arcade {
		c.Steering = sim.Vec2{X: axis(left, right), Y: axis(up, down)}.Norm()
		c.Gas = c.Steering.Dot(dir)
		if c.Gas > 0 && c.Gas < math.Sqrt2/2 && g.predictor.Blocked() {
			c.Gas = -1 // drive away from the wall to turn
		}
	} else {
		c.Gas = axis(down, up)
		if turn := axis(left, right); turn != 0 {
			c.Steering = sim.Vec2{X: -dir.Y, Y: dir.X}.Mul(turn)
		}
	}
	c.Attack = anyKey(ebiten.KeySpace) || ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft)
	c.Pickup = anyKey(ebiten.KeyE) || ebiten.IsMouseButtonPressed(ebiten.MouseButtonRight)

	x, y := ebiten.CursorPosition()
	at := g.view(a.size[0], a.size[1]).Add(sim.Vec2{X: float32(x), Y: float32(y)})
	if way := at.Sub(g.own.Pos.Add(g.slip)); way.Sqr() > 1 {
		a.aim.step(g.ownNow(), way.Len())
		c.RotateWeapon = true
		c.WeaponAngle = way.Angle() - dir.Angle() - g.predictor.Spinup()
	}
	return c
}

// demoControls drives at random and shoots at the nearest tank.
func (a *app) demoControls() sim.Control {
	g := a.game
	if a.ticks%50 == 0 {
		a.demo = sim.Control{Steering: sim.Direction(rand.Float32() * 2 * math.Pi), Gas: 1, Pickup: true, Light: true}
	}
	c := a.demo
	nearest := float32(math.MaxFloat32)
	for _, s := range g.bodies {
		if way := s.Pos.Sub(g.own.Pos); s.Kind == sim.KindTank && s.PlayerID != g.me && way.Len() < nearest {
			nearest = way.Len()
			c.RotateWeapon, c.Attack = true, a.ticks%100 < 70
			c.WeaponAngle = way.Angle() - g.own.Dir.Angle() - g.predictor.Spinup()
		}
	}
	return c
}

func (a *app) Draw(screen *ebiten.Image) {
	size := screen.Bounds().Size()
	switch {
	case a.editing():
		a.editor.drawTo(screen)
	case a.game != nil:
		a.game.draw(screen)
		a.game.drawHUD(screen, a.menu == nil && anyKey(ebiten.KeyTab))
		if a.debug {
			a.drawDebug(screen)
		}
	default:
		splash := a.assets.sprites.get("gui_splash")
		op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
		k := max(float64(size.X)/float64(splash.width), float64(size.Y)/float64(splash.height))
		op.GeoM.Scale(k, k)
		op.GeoM.Translate((float64(size.X)-float64(splash.width)*k)/2, (float64(size.Y)-float64(splash.height)*k)/2)
		screen.DrawImage(splash.frames[0], op)
	}
	font := a.assets.sprites.get("font_default")
	if a.chat != nil {
		panel(screen, 8, float32(size.Y)-44, float32(size.X)-16, 34)
		drawText(screen, font, "> "+*a.chat+"_", 16, float32(size.Y)-38, alignLeft, opaque)
	}
	if a.menu != nil {
		a.menu.draw(screen, a.assets)
	}
	if a.notice != "" {
		drawText(screen, a.assets.sprites.get("font_small"), a.notice, float32(size.X)/2, float32(size.Y)-30, alignCenter, tint{1, 0.9, 0.5, 1})
	}
	if a.opt.Shot != "" && !a.shot && a.ticks >= int(a.opt.ShotAt.Seconds()*sim.TickRate) {
		a.shot = true
		if err := savePicture(screen, a.opt.Shot); err != nil {
			slog.Error("picture is not saved", "err", err)
		}
	}
}

// DrawFinalScreen puts the picture on the screen and the crosshair over it.
func (a *app) DrawFinalScreen(screen ebiten.FinalScreen, picture *ebiten.Image, place ebiten.GeoM) {
	if !a.aiming() {
		ebiten.DefaultDrawFinalScreen(screen, picture, place)
		return
	}
	// The screen must be drawn at once: it is cleared if anything is drawn
	// elsewhere in between, and the crosshair needs that.
	size := screen.Bounds().Size()
	if a.final == nil || a.final.Bounds().Size() != size {
		a.final = ebiten.NewImage(size.X, size.Y)
	}
	a.final.Clear()
	ebiten.DefaultDrawFinalScreen(a.final, picture, place)
	cx, cy := ebiten.CursorPosition()
	x, y := place.Apply(float64(cx), float64(cy))
	a.aim.draw(a.final, float32(x), float32(y), float32(place.Element(0, 0)), a.game.alive && a.game.own.Weapon != 0)
	screen.DrawImage(a.final, &ebiten.DrawImageOptions{Blend: ebiten.BlendCopy})
}

func savePicture(img *ebiten.Image, file string) error {
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	return errors.Join(png.Encode(f, img), f.Close())
}

func (a *app) drawDebug(screen *ebiten.Image) {
	g := a.game
	text := fmt.Sprintf("fps %.0f  tps %.0f  delay %.1f ticks  unconfirmed %d  particles %d  correction %.1f",
		ebiten.ActualFPS(), ebiten.ActualTPS(), float64(g.latest)-g.tick, len(g.pending), len(g.effects.particles), g.slip.Len())
	drawText(screen, a.assets.sprites.get("font_small"), text, 8, float32(screen.Bounds().Dy())-20, alignLeft, tint{1, 1, 0.4, 1})
}

// Menus.

func (a *app) open(m *menu) { a.menu = m }

func (a *app) mainMenu() *menu {
	m := &menu{title: "TANK: ZONE OF DEATH", rows: []row{
		{label: "Play with bots", act: func() { a.open(a.gameMenu(false)) }},
		{label: "Campaign", act: func() { a.open(a.campaignMenu()) }},
		{label: "Join a server", act: func() { a.open(a.joinMenu()) }},
		{label: "Settings", act: func() { a.open(a.settingsMenu(a.mainMenu)) }},
	}}
	if canHost { // not in a browser
		m.rows = append(m.rows,
			row{label: "Host a server", act: func() { a.open(a.gameMenu(true)) }},
			row{label: "Map editor", act: a.openEditor},
			row{label: "Quit", act: func() { a.quit = true }})
	}
	return m
}

func (a *app) campaignMenu() *menu {
	m := &menu{title: "Campaign", back: func() { a.open(a.mainMenu()) }}
	files, _ := fs.Glob(a.assets.data, "campaign/*.lua") // the pattern is correct
	for _, f := range files {
		m.rows = append(m.rows, row{label: strings.TrimSuffix(path.Base(f), ".lua"), act: func() { a.startScenario(f) }})
	}
	m.rows = append(m.rows, row{label: "Back", act: m.back})
	return m
}

func (a *app) gameMenu(public bool) *menu {
	s, tr := &a.set, a.assets.tr
	number := func(p *int) func() string {
		return func() string {
			if *p == 0 {
				return tr("none")
			}
			return itoa(*p)
		}
	}
	m := &menu{title: "Play with bots", back: func() { a.open(a.mainMenu()) }, rows: []row{
		{label: "Map", value: func() string { return shorten(s.Map, 20) }, change: choice(&s.Map, a.assets.maps)},
		{label: "Bots", value: number(&s.Bots), change: clampStep(&s.Bots, 0, 15, 1), number: &s.Bots, lo: 0, hi: 15},
		{label: "Difficulty", value: func() string {
			return [3]string{tr("easy"), tr("medium"), tr("hard")}[min(2, max(0, s.Difficulty))]
		}, change: clampStep(&s.Difficulty, 0, 2, 1)},
		{label: "Frag limit", value: number(&s.Frags), change: clampStep(&s.Frags, 0, 100, 5), number: &s.Frags, lo: 0, hi: 100},
		{label: "Time limit, min", value: number(&s.Minutes), change: clampStep(&s.Minutes, 0, 60, 5), number: &s.Minutes, lo: 0, hi: 60},
		{label: "Night", value: func() string { return tr(yesNo(s.Night)) }, change: func(int) { s.Night = !s.Night }},
	}}
	addr, action := "", "Start"
	if public {
		addr, action = ":8080", "Host"
		m.title = "New server"
		if ips := localAddresses(); len(ips) > 0 {
			a.notice = a.assets.trf("Address for other players: %s (port 8080)", strings.Join(ips, ", "))
			m.back = func() { a.notice = ""; a.open(a.mainMenu()) }
		}
	}
	m.rows = append(m.rows, row{label: action, act: func() { a.start(addr) }})
	m.chosen = len(m.rows) - 1
	return m
}

// localAddresses returns addresses of this computer in local networks.
func localAddresses() []string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var list []string
	for _, addr := range addrs {
		if n, ok := addr.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			list = append(list, n.IP.String())
		}
	}
	return list
}

func (a *app) joinMenu() *menu {
	return &menu{title: "Join a server", back: func() { a.open(a.mainMenu()) }, rows: []row{
		{label: "Address", edit: &a.set.Address, act: func() { a.join(a.set.Address) }},
		{label: "Join a server", act: func() { a.join(a.set.Address) }},
	}}
}

func (a *app) waitMenu() *menu {
	cancel := func() { a.leave("") }
	return &menu{title: "Connecting...", back: cancel, rows: []row{{label: "Cancel", act: cancel}}}
}

func (a *app) settingsMenu(back func() *menu) *menu {
	s, tr := &a.set, a.assets.tr
	percent := func(p *int) func() string { return func() string { return itoa(*p) + "%" } }
	volume := func(p *int) func(int) {
		return func(k int) { clampStep(p, 0, 100, 10)(k); a.applySettings() }
	}
	leave := func() {
		if err := a.set.save(); err != nil {
			slog.Warn("settings are not saved", "err", err)
		}
		a.open(back())
	}
	return &menu{title: "Settings", back: leave, rows: []row{
		{label: "Language", value: func() string { return languageNames[s.Lang] }, change: func(k int) { choice(&s.Lang, languages)(k); a.applySettings() }},
		{label: "Name", edit: &s.Nick},
		{label: "Tank", value: func() string { return s.Skin }, change: choice(&s.Skin, a.assets.skins)},
		{label: "Class", value: func() string {
			if s.Class == "heavy" {
				return tr("heavy")
			}
			return tr("normal")
		}, change: choice(&s.Class, []string{"default", "heavy"})},
		{label: "Steering", value: func() string {
			if s.Arcade {
				return tr("by screen")
			}
			return tr("by tank")
		}, change: func(int) { s.Arcade = !s.Arcade }},
		{label: "Sound", value: percent(&s.Volume), change: volume(&s.Volume), number: &s.Volume, hi: 100, after: a.applySettings},
		{label: "Music", value: percent(&s.Music), change: volume(&s.Music), number: &s.Music, hi: 100, after: a.applySettings},
		{label: "Full screen", value: func() string { return tr(yesNo(s.FullScreen)) }, change: func(int) { s.FullScreen = !s.FullScreen; a.applySettings() }},
		{label: "Back", act: leave},
	}}
}

func (a *app) pauseMenu() *menu {
	resume := func() { a.pause(false); a.menu = nil }
	return &menu{title: "Pause", back: resume, rows: []row{
		{label: "Resume", act: resume},
		{label: "Settings", act: func() { a.open(a.settingsMenu(a.pauseMenu)) }},
		{label: "Leave the game", act: func() { a.leave("") }},
	}}
}
