package client

import (
	"crypto/sha256"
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
	"runtime"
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

const viewHeight = 768

func itoa(n int) string { return strconv.Itoa(n) }

type assets struct {
	lang          string
	data          fs.FS
	user          fs.FS
	sprites       sprites
	classic       sprites
	theme         string
	reread        bool
	themeLoads    int
	themeProblems []string
	ownThemes     []string
	sounds        *soundBank
	lights        lights
	light         int
	lightMap      lightMap
	relief        relief
	flat          bool
	cover         cover
	hints         hints
	waves         waves
	shade         shade
	canopy        canopy
	maps          []string
	ownMaps       []string
	draft         *server.MapFile
	previews      previews
	received      map[[32]byte][]byte
	names         bool
	skins         []string
}

func loadAssets(data fs.FS) (*assets, error) {
	a := &assets{data: data, user: userFiles()}
	var err error
	if a.classic, err = loadSprites(data); err != nil {
		return nil, err
	}
	a.sprites = a.classic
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

type Options struct {
	Data       fs.FS
	Server     string
	Connect    string
	Password   string
	Play       string
	Scenario   string
	Bots       int
	Night      bool
	Demo       bool
	FullScreen bool
	Network    Network
	Shot       string
	ShotAt     time.Duration
}

type app struct {
	opt         Options
	set         settings
	full        fullScreen
	screenKey   screenKey
	assets      *assets
	link        *link
	game        *game
	menu        page
	shell       shell
	home        page
	tiers       []tier
	mission     *campaignGame
	won         bool
	editor      *editor
	notice      string
	size        [2]int
	chat        *string
	lightsOff   bool
	mouseSeen   bool
	aim         aim
	final       *ebiten.Image
	world       *ebiten.Image
	title       *title
	sharp       bool
	finalHeight int
	demo        sim.Control
	ticks       int
	shot        bool
	quit        bool
	debug       bool
	server      string
	retries     int
	lostAt      time.Time
	wanted      *protocol.Welcome
	waiting     bool
	passwords   map[string]string
	lock        string
	lobby       *lobbyState
	pass        pass
}

func Run(opt Options) error {
	if err := opt.Network.check(); err != nil {
		return err
	}
	set, err := loadSettings()
	if err != nil {
		slog.Warn("settings are not loaded as they were", "err", err)
	}
	if opt.Shot != "" {
		set.Volume, set.Music = 0, 0
	}
	if opt.Server != "" {
		set.Address = opt.Server
	}
	a := &app{opt: opt, set: set, debug: opt.Demo, size: [2]int{1024, viewHeight}}
	if a.assets, err = loadAssets(opt.Data); err != nil {
		return err
	}
	a.applySettings()
	a.startFullScreen()
	if err := a.assets.sounds.startMusic(opt.Data, float32(a.set.Music)/100); err != nil {
		slog.Warn("no music", "err", err)
	}
	if a.tiers, err = loadCampaign(opt.Data); err != nil {
		slog.Warn("no campaign", "err", err)
	}
	a.shell = shell{ui: ui{assets: a.assets}, a: a}
	a.open((*shell).mainPage)
	switch {
	case opt.Connect != "":
		a.passwords = map[string]string{opt.Connect: opt.Password}
		a.join(opt.Connect)
	case opt.Scenario != "":
		a.startScenario("campaign/" + opt.Scenario + ".lua")
	case opt.Play != "":
		a.set.Map, a.set.Night = opt.Play, opt.Night
		if opt.Bots >= 0 {
			a.set.Roster = server.UsualBots(opt.Bots, sim.Difficulty(a.set.Difficulty))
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

func remember(list []string, address string) []string {
	const most = 6
	list = append([]string{address}, slices.DeleteFunc(slices.Clone(list), func(s string) bool { return s == address })...)
	return list[:min(len(list), most)]
}

func (a *app) saveSettings() {
	if a.opt.Shot != "" || a.opt.Demo {
		return
	}
	if err := a.set.save(); err != nil {
		slog.Warn("settings are not saved", "err", err)
	}
}

func (a *app) applySettings() {
	a.assets.lang, a.assets.names = a.set.Lang, a.set.Names
	a.assets.light = max(plainLight, min(softLight, a.set.Light))
	a.assets.flat = !a.set.Relief
	a.applyTheme()
	a.assets.sounds.volume = float32(a.set.Volume) / 100
	a.assets.sounds.setMusicVolume(float32(a.set.Music) / 100)
}

func (a *app) startFullScreen() {
	a.full.wanted = a.opt.FullScreen || a.set.FullScreen
	ebiten.SetFullscreen(a.full.wanted)
}

func (a *app) stepFullScreen(toggle bool) {
	if !a.full.step(ebiten.IsFullscreen(), toggle) {
		return
	}
	a.set.FullScreen = a.full.wanted
	ebiten.SetFullscreen(a.full.wanted)
	a.saveSettings()
}

func (a *app) keys() bindings {
	if a.screenKey.taken {
		return a.set.Keys.without(ebiten.KeyF)
	}
	return a.set.Keys
}

func (a *app) readInput() input {
	if a.screenKey.taken {
		return readInput().without(ebiten.KeyF)
	}
	return readInput()
}

func (a *app) hello() protocol.Hello {
	hello := protocol.Hello{Nick: a.set.Nick, Class: a.set.Class, Skin: a.set.Skin, Team: uint8(a.set.Team)}
	if a.server != "" && a.pass.server == a.server {
		hello.Token = a.pass.token
	}
	return hello
}

func (a *app) join(address string) { a.joinAfter(address, 0) }

func (a *app) joinAfter(address string, pause time.Duration) {
	a.leave("")
	a.open((*shell).waitPage)
	a.server = address
	a.notice = a.assets.trf("Connecting to %s", address)
	a.link = connect(normalizeAddress(address), a.passwords[address], a.hello(), a.opt.Network, pause)
}

func (a *app) start(addr string) {
	a.leave("")
	maps, err := a.assets.mapRotation(a.set.Map, addr != "")
	if err != nil {
		a.fail(err)
		return
	}
	a.play(addr, maps)
}

func (a *app) play(addr string, maps []server.MapFile) {
	a.host(addr, a.hello(), server.Config{
		Maps: maps, Roster: slices.Clip(append([]server.Bot{}, a.set.Roster...)),
		FragLimit: a.set.Frags, TimeLimit: time.Duration(a.set.Minutes) * time.Minute, Night: a.set.Night,
	})
}

func (a *app) host(addr string, hello protocol.Hello, cfg server.Config) {
	cfg.MaxPlayers, cfg.Seed, cfg.StartScripts, cfg.Log = 16, rand.Uint32(), startScripts, slog.Default()
	if addr != "" {
		cfg.Password = a.lock
	}
	l, err := host(cfg, addr, hello, a.opt.Network)
	if err != nil {
		a.fail(err)
		return
	}
	a.open((*shell).waitPage)
	a.link, a.notice = l, a.assets.tr("Starting the game")
}

func startScripts(w *sim.World, m *mapfile.Map) (server.Scripts, error) {
	return script.StartMap(w, m, "", slog.Default())
}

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
	l, err := host(cfg, "", a.hello(), a.opt.Network)
	if err != nil {
		a.fail(err)
		return
	}
	a.open((*shell).waitPage)
	a.link, a.notice = l, a.assets.tr("Starting the scenario")
}

func (a *app) fail(err error) {
	slog.Error("game failed", "err", err)
	a.leave(a.assets.trf("Error: %s", a.assets.tr(err.Error())))
}

func (a *app) leave(notice string) {
	if a.link != nil {
		a.link.cancel()
		go func(in <-chan protocol.Message) {
			for range in {
			}
		}(a.link.in)
		a.link = nil
	}
	a.assets.sounds.stopAll()
	a.game, a.chat, a.mission, a.lobby = nil, nil, nil, nil
	a.server, a.retries = "", 0
	a.wanted, a.assets.received, a.assets.draft = nil, nil, nil
	if a.home == nil {
		a.home = (*shell).mainPage
	}
	a.open(a.home)
	a.notice = notice
	if a.editor != nil {
		a.menu = nil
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
	a.stepLobby()
	if inpututil.IsKeyJustPressed(ebiten.KeyF3) {
		a.debug = !a.debug
	}
	a.stepFullScreen(a.screenKey.step(runtime.GOOS, ebiten.IsKeyPressed, inpututil.IsKeyJustPressed))
	switch {
	case a.editing():
		a.editor.update(a.readInput(), a.size[0], a.size[1])
	case a.menu != nil:
		a.shell.update(a.readInput(), a.size[0], a.size[1])
	case a.chat != nil:
		if !a.screenKey.taken {
			a.typeChat()
		}
	default:
		if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
			a.open((*shell).pausePage)
			a.pause(true)
		}
		if a.keys().pressed(actLights) {
			a.lightsOff = !a.lightsOff
		}
		if a.lobby == nil && a.keys().pressed(actChat) {
			a.chat = new("")
			ebiten.AppendInputChars(nil)
		}
	}
	a.assets.sounds.hold(a.paused())
	if a.paused() && a.ticks%sim.TickRate == 0 {
		a.link.send(&protocol.Input{Seq: a.game.seq, Ping: a.game.ping.reported()})
	}
	if g := a.game; g != nil && !a.paused() {
		in := g.control(a.controls())
		a.link.send(&in)
		a.lookAround()
		g.step()
	}
	if a.game == nil && a.editor == nil && a.assets.modern() {
		if a.title == nil {
			a.title = newTitle(a.assets)
		}
		a.title.step(a.set.Skin, a.shell.in.x, a.shell.in.y, a.size[0], a.size[1])
	}
	a.showCursor(!a.aiming())
	if a.quit || a.shot {
		return ebiten.Termination
	}
	return nil
}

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

func (a *app) editing() bool { return a.editor != nil && a.link == nil && a.menu == nil }

func (a *app) openEditor() {
	a.editor = newEditor(a.assets, a.try, func() {
		a.editor = nil
		a.assets.previews.pictures = nil
		a.home = nil
		a.open((*shell).mainPage)
	})
	a.menu = nil
}

func (a *app) try(name string, data []byte) {
	a.leave("")
	a.assets.draft = &server.MapFile{Name: name, Data: data}
	a.play("", []server.MapFile{*a.assets.draft})
}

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

func (a *app) receive() {
	for a.link != nil {
		select {
		case m, ok := <-a.link.in:
			if !ok {
				if a.rejoin() {
					return
				}
				text := a.assets.tr("The connection is closed")
				if a.link.err != nil {
					text = a.assets.trf("No connection: %s", a.assets.tr(a.link.err.Error()))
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
	if taken, err := a.lobbyMessage(m); taken {
		return err
	}
	if w, ok := m.(*protocol.Welcome); ok {
		if !a.assets.hasMap(w) {
			a.askMap(w)
			return nil
		}
		if a.wanted != nil {
			a.wanted = nil
			if a.waiting {
				a.menu, a.notice = nil, ""
			}
		}
		var clock float64
		var seq uint32
		var known ping
		starting := a.game == nil
		if !starting {
			clock, seq, known = a.game.clock, a.game.seq, a.game.ping
		}
		a.assets.sounds.stopAll()
		g, err := newGame(a.assets, w, clock)
		if err != nil {
			return err
		}
		g.seq, g.ping = seq, known
		g.lastRound = a.lobby != nil && a.lobby.room != nil && !a.lobby.room.Quick
		if starting || a.game.welcome.Map != w.Map {
			g.say(a.assets.trf("Map %s", strings.TrimSuffix(path.Base(w.Map), path.Ext(w.Map))))
		}
		if !starting {
			g.banner = a.game.banner
		}
		a.game = g
		if starting {
			a.menu, a.notice, a.retries = nil, "", 0
			if a.server != "" {
				a.set.Recent = remember(a.set.Recent, a.server)
				a.saveSettings()
			}
		}
		return nil
	}
	if a.wanted != nil {
		if m, ok := m.(*protocol.Map); ok {
			return a.takeMap(m)
		}
		return nil
	}
	g := a.game
	if g == nil {
		return errors.New("the server sent messages in a wrong order")
	}
	switch m := m.(type) {
	case *protocol.Snapshot:
		if err := g.check(m); err != nil {
			return err
		}
		g.receive(m)
	case *protocol.Players:
		g.setPlayers(m.Players)
	case *protocol.RoundEnd:
		g.finish()
		a.assets.sounds.play("misc/limit", g.camera)
		if a.mission != nil {
			a.endMission()
			break
		}
		g.roundEnd, g.endedAt = int(m.NextIn), g.clock
	case *protocol.Chat:
		if m.PlayerID == 0 {
			g.banner = message{m.Text, g.clock}
		} else {
			g.say(g.nick(m.PlayerID) + ": " + m.Text)
		}
	}
	return nil
}

func (a *app) askMap(w *protocol.Welcome) {
	if a.wanted == nil {
		a.waiting = a.menu == nil
	}
	a.wanted = w
	if a.waiting || a.game == nil {
		a.open((*shell).waitPage)
	}
	a.notice = a.assets.tr("Receiving the map")
	a.link.send(&protocol.MapRequest{Hash: w.MapHash})
}

func (a *app) takeMap(m *protocol.Map) error {
	if len(m.Packed) == 0 {
		return errors.New(a.assets.trf("the server cannot send the map %q", a.wanted.Map))
	}
	data, err := mapfile.Unpack(m.Packed)
	if err != nil {
		return err
	}
	if sha256.Sum256(data) != a.wanted.MapHash {
		return errors.New("the server sent another map")
	}
	const most = 8
	if a.assets.received == nil || len(a.assets.received) >= most {
		a.assets.received = map[[32]byte][]byte{}
	}
	a.assets.received[a.wanted.MapHash] = data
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

func axis(minus, plus bool) (v float32) {
	if minus {
		v--
	}
	if plus {
		v++
	}
	return v
}

func (a *app) controls() sim.Control {
	g := a.game
	if a.opt.Demo {
		return a.demoControls()
	}
	c := sim.Control{Light: g.welcome.Night && !a.lightsOff}
	if !g.alive {
		a.aim.step(sim.BodyState{}, 0)
	}
	if a.menu != nil || a.chat != nil || !g.alive {
		return c
	}
	keys := a.keys()
	up, down, left, right := keys.held(actForward), keys.held(actBack), keys.held(actLeft), keys.held(actRight)
	dir := g.own.Dir
	if a.set.Arcade {
		c.Steering = sim.Vec2{X: axis(left, right), Y: axis(up, down)}.Norm()
		c.Gas = c.Steering.Dot(dir)
		if c.Gas > 0 && c.Gas < math.Sqrt2/2 && g.predictor.Blocked() {
			c.Gas = -1
		}
	} else {
		c.Gas = axis(down, up)
		if turn := axis(left, right); turn != 0 {
			c.Steering = sim.Vec2{X: -dir.Y, Y: dir.X}.Mul(turn)
		}
	}
	c.Attack, c.Pickup = keys.held(actFire), keys.held(actPickup)
	c.Reload = keys.pressed(actReload)
	if a.set.AimKeys {
		c.RotateWeapon, c.WeaponAngle = turnGun(keys.held(actGunL), keys.held(actGunC), keys.held(actGunR), g.own.Aim)
		a.aim.step(g.ownNow(), keysAim)
		return c
	}
	c.Attack = c.Attack || ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft)
	c.Pickup = c.Pickup || ebiten.IsMouseButtonPressed(ebiten.MouseButtonRight)

	x, y := ebiten.CursorPosition()
	at := g.view(a.size[0], a.size[1]).Add(sim.Vec2{X: float32(x), Y: float32(y)})
	if way := at.Sub(g.own.Pos.Add(g.slip)); way.Sqr() > 1 {
		a.aim.step(g.ownNow(), way.Len())
		c.RotateWeapon = true
		c.WeaponAngle = way.Angle() - dir.Angle() - g.predictor.Spinup()
	}
	return c
}

const keysAim = 250

func turnGun(left, center, right bool, now float32) (turn bool, angle float32) {
	switch {
	case center || left && right:
		return true, 0
	case left:
		return true, now - math.Pi/2
	case right:
		return true, now + math.Pi/2
	}
	return false, 0
}

func (a *app) aimPoint() (x, y float64) {
	if !a.set.AimKeys {
		x, y := ebiten.CursorPosition()
		return float64(x), float64(y)
	}
	g := a.game
	at := g.own.Pos.Add(g.slip).Add(g.own.Dir.Rotate(sim.Direction(g.own.Aim)).Mul(keysAim))
	p := at.Sub(g.view(a.size[0], a.size[1]))
	return float64(p.X), float64(p.Y)
}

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
	over := &canvas{dst: screen, sprites: a.assets.sprites}
	a.sharp = false
	switch {
	case a.editing():
		a.editor.drawTo(over)
	case a.game != nil:
		a.drawScene(a.game, over)
		a.game.drawHUD(over, a.menu == nil && a.keys().held(actScores))
		if a.debug {
			a.drawDebug(over)
		}
	case a.title != nil && a.game == nil && a.assets.modern():
		a.drawScene(a.title.game, over)
	default:
		splash := a.assets.sprites.get("gui_splash")
		k := max(float64(size.X)/float64(splash.width), float64(size.Y)/float64(splash.height))
		w, h := float64(splash.width)*k, float64(splash.height)*k
		const aside = 185
		for _, x := range [2]float64{aside - w, aside} {
			op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
			op.GeoM.Scale(k, k)
			op.GeoM.Translate((float64(size.X)-w)/2+x, (float64(size.Y)-h)/2)
			screen.DrawImage(splash.frames[0], op)
		}
	}
	font := a.assets.sprites.title()
	if a.chat != nil {
		over.panel(rect{8, float32(size.Y) - 44, float32(size.X) - 16, 34})
		over.write(font, "> "+*a.chat+"_", 16, float32(size.Y)-38, alignLeft, opaque)
	}
	if a.menu != nil {
		a.shell.show(over)
	}
	if l := a.lobby; l != nil && l.newsAtTick(a.ticks) != "" {
		drawNews(over, a.assets, l.news)
	}
	if a.notice != "" && a.link == nil {
		over.write(over.sprites.text(), a.notice, float32(size.X)/2, float32(size.Y)-30, alignCenter, over.sprites.look().notice)
	}
	if a.opt.Shot != "" && !a.shot && a.ticks >= int(a.opt.ShotAt.Seconds()*sim.TickRate) {
		a.shot = true
		if err := savePicture(a.wholePicture(screen), a.opt.Shot); err != nil {
			slog.Error("picture is not saved", "err", err)
		}
	}
}

const worldDetail = 2

func (a *app) wantsDetail() bool {
	const enough = 1.15
	return a.set.Detail && float64(a.finalHeight) > viewHeight*enough
}

func (a *app) drawScene(g *game, over *canvas) {
	size := over.size()
	if a.sharp = a.wantsDetail(); !a.sharp {
		g.draw(over.dst)
		return
	}
	a.drawWorld(g, size.X*worldDetail, size.Y*worldDetail)
	over.dst, over.detail = a.world, worldDetail
}

func (a *app) drawWorld(g *game, width, height int) {
	if a.world == nil || a.world.Bounds().Dx() != width || a.world.Bounds().Dy() != height {
		if a.world != nil {
			a.world.Deallocate()
		}
		a.world = ebiten.NewImage(width, height)
	}
	g.drawDetailed(a.world, worldDetail)
}

func (a *app) wholePicture(screen *ebiten.Image) *ebiten.Image {
	if !a.sharp {
		return screen
	}
	img := ebiten.NewImageFromImage(a.world)
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(worldDetail, worldDetail)
	img.DrawImage(screen, op)
	return img
}

func (a *app) DrawFinalScreen(screen ebiten.FinalScreen, picture *ebiten.Image, place ebiten.GeoM) {
	a.finalHeight = screen.Bounds().Dy()
	if !a.aiming() && !a.sharp {
		ebiten.DefaultDrawFinalScreen(screen, picture, place)
		return
	}
	size := screen.Bounds().Size()
	if a.final == nil || a.final.Bounds().Size() != size {
		a.final = ebiten.NewImage(size.X, size.Y)
	}
	a.final.Clear()
	if a.sharp {
		op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
		op.GeoM.Scale(1./worldDetail, 1./worldDetail)
		op.GeoM.Concat(place)
		a.final.DrawImage(a.world, op)
	}
	ebiten.DefaultDrawFinalScreen(a.final, picture, place)
	x, y := place.Apply(a.aimPoint())
	if a.aiming() {
		a.aim.draw(a.final, float32(x), float32(y), float32(place.Element(0, 0)), a.game.alive && a.game.own.Weapon != 0)
	}
	screen.DrawImage(a.final, &ebiten.DrawImageOptions{Blend: ebiten.BlendCopy})
}

func savePicture(img *ebiten.Image, file string) error {
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	return errors.Join(png.Encode(f, img), f.Close())
}

func (a *app) drawDebug(c *canvas) {
	g := a.game
	text := fmt.Sprintf("fps %.0f  tps %.0f  delay %.1f ticks  unconfirmed %d  particles %d  correction %.1f",
		ebiten.ActualFPS(), ebiten.ActualTPS(), float64(g.latest)-g.tick, len(g.pending), len(g.effects.particles)+len(g.effects.marks), g.slip.Len())
	c.write(c.sprites.small(), text, 8, float32(c.size().Y)-20, alignLeft, fade(0.6))
}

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
