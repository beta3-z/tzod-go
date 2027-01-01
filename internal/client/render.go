package client

import (
	"fmt"
	"image"
	"image/color"
	"iter"
	"maps"
	"math"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

const animationRate = 30

func (g *game) frameOf(sprite string, rate float64) int {
	return g.assets.sprites.get(sprite).frameAt(g.time, rate)
}

func (g *game) shakeOffset() sim.Vec2 {
	if g.shake == 0 {
		return sim.Vec2{}
	}
	k := g.shake * block * 0.1
	return sim.Vec2{X: float32(math.Cos(float64(g.shake)*70.7)) * k, Y: float32(math.Sin(float64(g.shake)*86.6)) * k}
}

func fit(at, size, lo, hi float32) float32 {
	if hi-lo <= size {
		return (lo+hi)/2 - size/2
	}
	return max(lo, min(hi-size, at))
}

func (g *game) fit(corner sim.Vec2, w, h float32) sim.Vec2 {
	return sim.Vec2{X: fit(corner.X, w, g.left, g.right), Y: fit(corner.Y, h, g.top, g.bottom)}
}

func (g *game) aroundTank(w, h float32) sim.Vec2 {
	return g.fit(g.camera.Sub(sim.Vec2{X: w / 2, Y: h / 2}), w, h)
}

func (g *game) view(width, height int) sim.Vec2 { return g.detailedView(width, height, 1) }

func (g *game) detailedView(width, height, detail int) sim.Vec2 {
	w, h := float32(width), float32(height)
	p := g.camera.Sub(sim.Vec2{X: w / 2, Y: h / 2})
	if !g.still {
		p = g.fit(g.aroundTank(w, h).Add(g.ahead.shift), w, h).Add(g.shakeOffset())
	}
	step := func(x float32) float32 { return float32(math.Floor(float64(x)*float64(detail))) / float32(detail) }
	return sim.Vec2{X: step(p.X), Y: step(p.Y)}
}

func (g *game) draw(screen *ebiten.Image) { g.drawDetailed(screen, 1) }

func (g *game) drawDetailed(screen *ebiten.Image, detail int) {
	c := &canvas{dst: screen, sprites: g.assets.sprites, detail: detail, watch: g.watch}
	size := c.size()
	c.origin = g.detailedView(size.X, size.Y, detail)
	corner := image.Pt(int(c.origin.X), int(c.origin.Y))
	g.effects.sight = image.Rectangle{Min: corner, Max: corner.Add(size)}
	g.prepareLight(size.X, size.Y, c.origin)
	g.prepareRelief(size, c.origin, detail)
	g.prepareShade(size, c.origin)
	g.prepareCanopy(size, c.origin, detail)
	g.prepareWear(c)
	g.prepareCover(detail)
	g.prepareHints(size, c.origin, detail)
	g.prepareWaves(size, c.origin, detail)
	g.prepareNight(size, c.origin)
	screen.Fill(color.Black)
	c.tile("background", g.left, g.top, g.right, g.bottom)

	from := blockAt(c.origin)
	to := blockAt(c.origin.Add(sim.Vec2{X: float32(size.X), Y: float32(size.Y)}))
	blocks := func(visit func(at [2]int, pos sim.Vec2)) {
		for y := from[1] - 1; y <= to[1]+1; y++ {
			for x := from[0] - 1; x <= to[0]+1; x++ {
				visit([2]int{x, y}, sim.Vec2{X: float32(x*block + block/2), Y: float32(y*block + block/2)})
			}
		}
	}

	g.effects.draw(c, layerGround)
	right := sim.Vec2{X: 1}
	waterFrame := [4]int{4, 9, 10, 11}[int(math.Abs(g.time)*4)%4]
	if g.assets.waves.any {
		waterFrame = deepFrame
	}
	blocks(func(at [2]int, pos sim.Vec2) {
		if g.water[at] {
			c.sprite("water", waterFrame, opaque, pos, right)
		} else if g.inside(pos) {
			g.shore(at, func(frame int) { c.sprite("water", frame, opaque, pos, right) })
			if g.has("ground_decal") {
				g.drawDecal(c, at, pos)
			}
		}
	})
	c.drawWaves(&g.assets.waves)
	g.effects.draw(c, layerRay)
	if g.assets.shade.any {
		c.drawShade(&g.assets.shade)
	} else {
		blocks(func(at [2]int, _ sim.Vec2) { g.drawWallShadow(c, at) })
	}
	blocks(func(at [2]int, _ sim.Vec2) {
		for _, id := range g.grid[at] {
			g.drawWall(c, g.walls[id])
		}
	})

	bodies := make([]sim.BodyState, 0, len(g.bodies))
	for s := range inOrder(g.bodies) {
		bodies = append(bodies, g.bodyNow(s))
	}
	for _, s := range bodies {
		switch {
		case s.Kind == sim.KindCrate:
			g.drawCrate(c, s)
		case s.Kind.IsTurret():
			g.drawTurret(c, s)
		}
	}
	for _, l := range g.lamps {
		c.sprite("spotlight", 0, opaque, l.pos, l.dir)
	}
	g.drawItems(c)
	for _, s := range bodies {
		if s.Kind == sim.KindTank {
			g.drawTank(c, s)
		}
	}
	for _, s := range bodies {
		if s.Kind == sim.KindTank {
			g.drawGun(c, s)
		}
	}
	g.eachProjectile(func(p protocol.Projectile) { g.drawProjectile(c, p) })
	g.effects.draw(c, layerBlast)
	for _, s := range bodies {
		if s.Kind == sim.KindTank {
			g.drawFlash(c, s)
		}
		if s.Kind != sim.KindCrate && !g.still && !g.quiet && s.ID != g.assets.cover.tank {
			g.drawLabels(c, s)
		}
	}
	g.drawDrops(c)
	g.effects.draw(c, layerAir)
	for _, e := range g.effects.glows {
		if e.beam {
			c.line("lightning", fade(1-e.age/e.life), e.pos, e.to, rnd(256))
		}
	}
	blocks(func(at [2]int, pos sim.Vec2) {
		g.drawWood(c, at, pos.Add(sim.Vec2{X: 8, Y: 8}), "wood_shadow", tint{0, 0, 0, 0.31})
	})
	if g.assets.canopy.any {
		c.dst.DrawImage(g.assets.canopy.img, nil)
	} else {
		blocks(func(at [2]int, pos sim.Vec2) { g.drawWood(c, at, pos, "wood", opaque) })
	}
	if g.has("wood_light") && !g.assets.canopy.any {
		sway := sim.Vec2{X: float32(math.Sin(g.clock*0.5)) * 9, Y: float32(math.Sin(g.clock*0.37)) * 6}
		blocks(func(at [2]int, pos sim.Vec2) {
			if g.wood[at] {
				c.pattern("wood_light", rect{pos.X - block/2, pos.Y - block/2, block, block}, sway, 1, opaque)
			}
		})
	}

	c.drawHints(&g.assets.hints)
	g.drawCovered(c, bodies)

	switch {
	case g.assets.light != plainLight:
		c.shineOn(&g.assets.lightMap, &g.assets.relief)
	case g.has("glow"):
		g.drawGlows(c)
	}
	if !g.still {
		g.drawAir(c)
	}
	if g.welcome.Night {
		g.drawNight(c, bodies)
	}
	g.drawTexts(c)
}

func (g *game) inside(p sim.Vec2) bool {
	return p.X >= g.left && p.X < g.right && p.Y >= g.top && p.Y < g.bottom
}

var around = [8][2]int{{-1, -1}, {0, -1}, {1, -1}, {-1, 0}, {1, 0}, {-1, 1}, {0, 1}, {1, 1}}

const (
	lt = 1 << iota
	ct
	rt
	lc
	rc
	lb
	cb
	rb
)

var shoreRules = [...]struct{ frame, with, without int }{
	{0, rb, rc | cb}, {1, cb, lc | rc}, {2, lb, lc | cb}, {3, rc, ct | cb},
	{5, lc, ct | cb}, {6, rt, ct | rc}, {7, ct, lc | rc}, {8, lt, ct | lc},
	{12, ct | lc, rc | cb}, {13, ct | rc, lc | cb}, {15, lc | cb, ct | rc}, {16, rc | cb, ct | lc},
	{14, ct | lc | rc, cb}, {17, lc | rc | cb, ct}, {18, ct | lc | cb, rc}, {19, ct | rc | cb, lc},
	{20, ct | lc | rc | cb, 0},
}

func (g *game) shore(at [2]int, visit func(frame int)) {
	near := 0
	for i, d := range around {
		if g.water[[2]int{at[0] + d[0], at[1] + d[1]}] {
			near |= 1 << i
		}
	}
	if near == 0 {
		return
	}
	for _, r := range shoreRules {
		if near&r.with == r.with && near&r.without == 0 {
			visit(r.frame)
		}
	}
}

func (g *game) drawWood(c *canvas, at [2]int, pos sim.Vec2, sprite string, tone tint) {
	shift := pos.Sub(middleOf(at))
	g.woodAt(at, func(frame int, pos sim.Vec2) { c.sprite(sprite, frame, tone, pos.Add(shift), toRight) })
}

func middleOf(at [2]int) sim.Vec2 {
	return sim.Vec2{X: float32(at[0]*block + block/2), Y: float32(at[1]*block + block/2)}
}

func (g *game) woodAt(at [2]int, visit func(frame int, pos sim.Vec2)) {
	if !g.wood[at] {
		return
	}
	pos := middleOf(at)
	has := func(dx, dy int) bool {
		p := [2]int{at[0] + dx, at[1] + dy}
		return g.wood[p] || !g.inside(sim.Vec2{X: float32(p[0]*block + 1), Y: float32(p[1]*block + 1)})
	}
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if dx == 0 && dy == 0 {
				continue
			}
			if !has(dx, dy) && (dx == 0 || !has(dx, 0)) && (dy == 0 || !has(0, dy)) {
				visit((dy+1)*3+dx+1, pos.Add(sim.Vec2{X: float32(dx * block), Y: float32(dy * block)}))
			}
		}
	}
	visit(4, pos)
}

func (g *game) drawWall(c *canvas, w *wall) {
	switch w.kind {
	case sim.KindWater:
		return
	case sim.KindUserObject:
		look := w.look
		if g.assets.sprites[look] == nil {
			look = "turret_platform"
		}
		c.sprite(look, 0, opaque, w.pos, sim.Vec2{X: 1})
		return
	}
	s := g.assets.sprites.get(wallSprite(w.kind, w.corner))
	c.sized(s, g.wallFrame(w), opaque, w.pos, toRight, block, block)
	if w.kind == sim.KindConcrete && w.corner == 0 && g.has("wall_stain") {
		if frame := int(scatter(int(w.pos.X), int(w.pos.Y)) % 10); frame < wallStains {
			c.sprite("wall_stain", frame, opaque, w.pos, toRight)
		}
	}
}

func (g *game) wallFrame(w *wall) int {
	last := len(g.assets.sprites.get(wallSprite(w.kind, w.corner)).frames) - 1
	return int(float32(last)*w.damage + 0.999)
}

func wallSprite(kind sim.Kind, corner int) string {
	name := "brick"
	if kind == sim.KindConcrete {
		name = "concrete"
	}
	return name + [5]string{"_wall", "_lt", "_rt", "_rb", "_lb"}[corner]
}

func turretSprites(kind sim.Kind) (platform, gun string) {
	switch kind {
	case sim.KindTurretRocket:
		return "turret_platform", "turret_rocket"
	case sim.KindTurretMinigun:
		return "turret_mg_wake", "turret_mg"
	case sim.KindTurretGauss:
		return "turret_gauss_wake", "turret_gauss"
	}
	return "turret_platform", "turret_cannon"
}

func crateSprite(healthMax float32) string {
	if healthMax <= 0 {
		return "crate02"
	}
	return "crate01"
}

func (g *game) drawCrate(c *canvas, s sim.BodyState) {
	name := crateSprite(s.HealthMax)
	c.shadow(c.sprites.get(name), s.Pos, s.Dir)
	c.sprite(name, 0, opaque, s.Pos, s.Dir)
	if frame := crateDamage(s); frame >= 0 && g.has("crate_wear") {
		c.sprite("crate_wear", frame, opaque, s.Pos, s.Dir.Mul(float32(1-2*int(s.ID%2))))
	}
}

func (g *game) drawTurret(c *canvas, s sim.BodyState) {
	platform, gun := turretSprites(s.Kind)
	last := len(g.assets.sprites.get(platform).frames) - 1
	c.sprite(platform, int(float32(last)*s.Charge), opaque, s.Pos, s.Dir)
	if s.Charge >= 1 {
		dir := sim.Direction(s.Aim)
		c.sprite(gun, 0, shadowTint, s.Pos.Add(sim.Vec2{X: 4, Y: 4}), dir)
		c.sprite(gun, 0, opaque, s.Pos, dir)
	}
}

var gunSprites = map[sim.Kind]string{
	sim.KindRockets: "weap_ak47", sim.KindAutoCannon: "weap_ac", sim.KindCannon: "weap_cannon",
	sim.KindPlasma: "weap_plazma", sim.KindGauss: "weap_gauss", sim.KindRam: "weap_ram", sim.KindBFG: "weap_bfg",
	sim.KindRipper: "weap_ripper", sim.KindMinigun: "weap_mg2", sim.KindZippo: "weap_zippo",
}

func (g *game) gunLook(weapon sim.Kind) string {
	if weapon == sim.KindRockets && g.has("launcher") {
		return "launcher"
	}
	return gunSprites[weapon]
}

var itemSprites = map[sim.Kind]string{
	sim.KindHealth: "pu_health", sim.KindMine: "item_mine", sim.KindShield: "pu_inv",
	sim.KindShock: "pu_shock", sim.KindBooster: "pu_booster",
}

func inOrder[T any](things map[uint32]T) iter.Seq[T] {
	return func(yield func(T) bool) {
		for _, id := range slices.Sorted(maps.Keys(things)) {
			if !yield(things[id]) {
				return
			}
		}
	}
}

func (g *game) drawItems(c *canvas) {
	for i := range inOrder(g.items) {
		if i.Visible {
			g.drawItem(c, i)
		}
	}
}

func (g *game) drawItem(c *canvas, i sim.ItemState) {
	if gun := gunSprites[i.Kind]; gun != "" {
		dir := i.Dir
		if !i.Dropped {
			dir = sim.Direction(float32(math.Mod(g.time, 2*math.Pi)))
		}
		if i.Boosted {
			g.drawEnergy(c, i.Pos, g.time, false)
		}
		if i.Kind == sim.KindRockets && g.has("launcher") {
			g.drawLauncher(c, i.Pos, dir, nil, 4)
		} else {
			c.sprite(gun, 0, shadowTint, i.Pos.Add(sim.Vec2{X: 4, Y: 4}), dir)
			c.sprite(gun, 0, opaque, i.Pos, dir)
		}
		if i.Boosted {
			g.drawEnergy(c, i.Pos, g.time, true)
		}
		return
	}
	name := itemSprites[i.Kind]
	s := g.assets.sprites.get(name)
	k := s.scaleAt(g.time + float64(i.ID%7)*0.4)
	c.sized(s, g.frameOf(name, animationRate), opaque, i.Pos, sim.Vec2{X: 1}, s.width*k, s.height*k)
}

func (g *game) skinOf(s sim.BodyState) string {
	if skin := "skin/" + g.players[s.PlayerID].Skin; g.assets.sprites[skin] != nil {
		return skin
	}
	return "skin/red"
}

func (g *game) drawTank(c *canvas, s sim.BodyState) {
	skin := g.skinOf(s)
	c.shadow(g.assets.sprites.get(skin), s.Pos, s.Dir)
	g.drawBoost(c, s, false)
	look := g.assets.sprites.get(skin)
	if v := g.tanks[s.ID]; v != nil {
		look = v.wear.look(g.assets, skin)
	}
	c.sized(look, 0, opaque, s.Pos, s.Dir, look.width, look.height)
}

func (g *game) drawGun(c *canvas, s sim.BodyState) {
	if name := gunSprites[s.Weapon]; name != "" {
		moving, recoiling := recoils[s.Weapon]
		dir := s.Dir.Rotate(sim.Direction(s.Aim))
		if s.Weapon == sim.KindMinigun && s.Flags&sim.FlagFiring != 0 && math.Mod(g.clock, 0.1) < 0.05 {
			name = "weap_mg1"
		}
		switch {
		case s.Weapon == sim.KindMinigun && g.drawMinigun(c, s, dir):
		case s.Weapon == sim.KindPlasma && g.drawPlasma(c, s, dir, moving):
		case s.Weapon == sim.KindBFG && g.drawBFG(c, s, dir, moving):
		case s.Weapon == sim.KindRockets && g.has("launcher"):
			g.drawLauncher(c, g.jolted(s, dir, moving), dir, g.tanks[s.ID], 2)
		case s.Weapon == sim.KindRipper:
			g.drawRipper(c, s, dir, moving)
		case s.Weapon == sim.KindZippo:
			g.drawZippo(c, s, dir)
		case s.Weapon == sim.KindRam:
			g.drawRam(c, s, dir)
		case recoiling:
			pos := g.drawRecoiling(c, s, dir, moving)
			if s.Weapon == sim.KindGauss {
				g.drawCoils(c, g.tanks[s.ID], pos, dir)
			}
		default:
			c.sprite(name, 0, shadowTint, s.Pos.Add(sim.Vec2{X: 2, Y: 2}), dir)
			c.sprite(name, 0, opaque, s.Pos, dir)
		}
	}
	g.drawBoost(c, s, true)
	if s.Flags&sim.FlagShield != 0 {
		g.drawShield(c, s)
	}
	if s.Flags&sim.FlagShock != 0 {
		charge := "pu_shock"
		if g.has("shock_ball") {
			charge = "shock_ball"
		}
		c.sprite(charge, g.frameOf(charge, animationRate), opaque, s.Pos, toRight)
	}
}

type flash struct {
	sprite string
	time   float32
	offset float32
}

func (g *game) drawFlash(c *canvas, s sim.BodyState) {
	v := g.tanks[s.ID]
	if v == nil {
		return
	}
	boosted := s.Flags&sim.FlagBooster != 0
	var f flash
	switch s.Weapon {
	case sim.KindRockets:
		if g.has("launcher") {
			return
		}
		f = flash{"particle_fire3", 0.1, 13}
	case sim.KindAutoCannon:
		f = flash{"particle_fire3", 0.135, 17}
		if boosted {
			f.sprite = "particle_fire4"
		}
	case sim.KindCannon:
		f = flash{"particle_fire3", 0.2, 21}
	case sim.KindPlasma:
		f = flash{"particle_plazma_fire", 0.2, 0}
		if g.has("plasma_parts") {
			f.time = 0.1
		}
	case sim.KindGauss:
		f = flash{"particle_gaussfire", 0.15, 0}
	case sim.KindMinigun:
		f = flash{"minigun_fire", 0.1, 20}
	default:
		return
	}
	age := float32(v.shotAge(s.Weapon, g.clock)) / f.time
	if age < 0 || age >= 1 {
		return
	}
	gun := s.Dir.Rotate(sim.Direction(s.Aim))
	dir := gun
	if s.Weapon == sim.KindMinigun {
		dir = sim.Direction(float32(math.Mod(v.shotAt*1000, 2*math.Pi)))
	}
	frames := len(g.assets.sprites.get(f.sprite).frames)
	for _, side := range v.muzzles() {
		pos := s.Pos.Add(gun.Mul(f.offset)).Add(gun.Perp().Mul(side))
		c.sprite(f.sprite, int(age*float32(frames)), fade(1-age*age), pos, dir)
	}
}

func (g *game) drawProjectile(c *canvas, p protocol.Projectile) {
	dir := p.Velocity.Norm()
	name, frame := "", 0
	switch p.Kind {
	case sim.KindRocket:
		g.drawRocket(c, p, dir)
		return
	case sim.KindTankBullet:
		name = "projectile_cannon"
	case sim.KindPlasmaClod:
		name = "projectile_plazma"
	case sim.KindBFGCore:
		name = "projectile_bfg"
		frame = g.frameOf(name, 10)
	case sim.KindACBullet:
		name = "projectile_ac"
	case sim.KindDisk:
		name = "projectile_disk"
	case sim.KindFireSpark:
		s := g.assets.sprites.get("projectile_fire")
		size := 10 + 20*(1-min(1, p.Velocity.Len()/600))
		c.sized(s, int(p.ID)%len(s.frames), opaque, p.Pos, dir, size, size)
		return
	default:
		return
	}
	c.sprite(name, frame, opaque, p.Pos, dir)
}

func (g *game) drawLabels(c *canvas, s sim.BodyState) {
	radius := float32(27)
	if s.Kind.IsTurret() {
		if s.Charge < 1 {
			return
		}
		radius = block
	}
	health := s.Health / s.HealthMax
	g.bar(c, "indicator_health", s.Pos.Add(sim.Vec2{Y: -radius - 5}), health, stateOf(health))
	switch {
	case s.Weapon == sim.KindRam:
		g.bar(c, "indicator_fuel", s.Pos.Add(sim.Vec2{Y: radius}), s.Charge, amber)
	case s.Weapon == sim.KindAutoCannon && s.Flags&sim.FlagBooster == 0:
		c.magazine("indicator_ammo", s.Pos.Add(sim.Vec2{Y: radius}), s.Charge)
	}
	if s.Kind == sim.KindTank && g.assets.names {
		c.text(c.sprites.small(), g.nick(s.PlayerID), s.Pos.Add(sim.Vec2{Y: radius + 4}), alignCenter, fade(0.65))
	}
}

func (g *game) drawTexts(c *canvas) {
	const life = 1
	g.texts = slices.DeleteFunc(g.texts, func(t floatingText) bool { return g.time-t.born > life })
	for _, t := range g.texts {
		age := float32(g.time - t.born)
		k := 1 - age*age
		font, tone := t.letters(c.sprites)
		c.text(font, t.text, t.pos.Add(sim.Vec2{Y: -30 - 20*age}), alignCenter, tint{tone.r * k, tone.g * k, tone.b * k, k})
	}
}

func (g *game) prepareNight(size image.Point, origin sim.Vec2) {
	if !g.welcome.Night {
		return
	}
	l := &g.assets.lights
	l.begin(size, origin)
	for s := range inOrder(g.bodies) {
		if s.Kind != sim.KindTank || s.Flags&sim.FlagLight == 0 {
			continue
		}
		s = g.bodyNow(s)
		l.point(s.Pos, 150, 0.8)
		for _, side := range [2]float32{-0.6, 0.6} {
			from := s.Pos.Add(s.Dir.Rotate(sim.Direction(side)).Mul(20))
			l.spot(from, s.Dir, 300, 0.9, 290, 0.4)
		}
	}
	for _, x := range g.lamps {
		l.spot(x.pos.Add(x.dir.Mul(7)), x.dir, 200, 1, 170, 0.5)
	}
	g.eachProjectile(func(p protocol.Projectile) {
		switch p.Kind {
		case sim.KindRocket, sim.KindPlasmaClod:
			l.point(p.Pos, 200, 1)
		case sim.KindBFGCore:
			l.point(p.Pos, 400, 1)
		case sim.KindFireSpark:
			l.point(p.Pos, 60, 0.5)
		case sim.KindTankBullet, sim.KindACBullet:
			if p.Boosted {
				l.point(p.Pos, 80, 0.6)
			}
		}
	})
	g.eachPumped(func(nose sim.Vec2, pumped float32) { l.point(nose, 100+300*pumped, pumped) })
	for _, e := range g.effects.glows {
		if e.colorOnly {
			continue
		}
		k := e.age / e.life
		power := e.intensity * (1 - k*k*k)
		if e.beam {
			l.beam(e.pos, e.to, e.radius, power)
		} else {
			l.point(e.pos, e.radius, power)
		}
	}
	l.flush()
}

func (g *game) drawNight(c *canvas, bodies []sim.BodyState) {
	g.assets.lights.apply(c)
	for _, s := range bodies {
		if s.Flags&sim.FlagLight != 0 && s.Kind == sim.KindTank {
			for _, side := range [2]float32{-0.6, 0.6} {
				c.sprite("shine", 0, opaque, s.Pos.Add(s.Dir.Rotate(sim.Direction(side)).Mul(20)), sim.Vec2{Y: 1})
			}
		}
	}
}

const slowPing = 200

var (
	amber   = tint{1, 0.66, 0.24, 1}
	sound   = tint{0.56, 0.68, 0.36, 1}
	hurting = tint{0.9, 0.62, 0.2, 1}
	dying   = tint{0.86, 0.24, 0.16, 1}
)

func (g *game) modern() bool { return g.assets.modern() }

func (a *assets) modern() bool { return a.sprites["hud_small"] != nil }

func stateOf(health float32) tint {
	switch {
	case health > 0.6:
		return sound
	case health > 0.3:
		return hurting
	}
	return dying
}

func (g *game) bar(c *canvas, old string, pos sim.Vec2, value float32, tone tint) {
	if !g.modern() {
		c.indicator(old, pos, value)
		return
	}
	const wide, high = 36, 2
	value = max(0, min(1, value))
	p := pos.Sub(c.origin).Sub(sim.Vec2{X: wide / 2})
	x, y := float32(math.Round(float64(p.X))), float32(math.Round(float64(p.Y)))
	c.fill(rect{x - 1, y, wide + 2, high + 2}, tint{0.03, 0.025, 0.02, 0.7})
	c.fill(rect{x, y + 1, wide * value, high}, tone)
}

func (g *game) drawHUD(c *canvas, scores bool) {
	size := c.size()
	w, h := float32(size.X), float32(size.Y)
	font, small := c.sprites.title(), c.sprites.small()

	const messageLife = 8
	y := float32(8)
	for _, m := range g.messages {
		if age := g.clock - m.born; age < messageLife {
			k := float32(min(1, messageLife-age))
			if g.modern() {
				c.fill(rect{8, y, 2, small.height}, tint{amber.r, amber.g, amber.b, 0.8 * k})
				c.write(small, m.text, 14, y, alignLeft, fade(k))
			} else {
				c.write(small, m.text, 8, y, alignLeft, fade(k))
			}
			y += small.height + 2
		}
	}
	if g.ping.known {
		tone := fade(0.6)
		if g.ping.milliseconds() > slowPing {
			tone = tint{1, 0.4, 0.3, 1}
		}
		c.write(small, g.assets.trf("ping %d ms", g.ping.milliseconds()), w-8, 8, alignRight, tone)
	}
	const bannerLife = 4
	if age := g.clock - g.banner.born; g.banner.text != "" && age < bannerLife {
		c.write(font, g.banner.text, w/2, h/4, alignCenter, fade(float32(min(1, bannerLife-age))))
	}
	if limit := int(g.welcome.TimeLimit); limit > 0 {
		left := max(0, limit-int(g.time))
		if g.modern() {
			c.fill(rect{w/2 - 34, 6, 68, 24}, tint{0.04, 0.035, 0.03, 0.55})
			c.fill(rect{w/2 - 34, 29, 68, 1}, tint{amber.r, amber.g, amber.b, 0.7})
		}
		c.write(font, fmt.Sprintf("%d:%02d", left/60, left%60), w/2, 8, alignCenter, opaque)
	}
	switch {
	case g.roundEnd > 0:
		next := max(0, g.roundEnd-int(g.clock-g.endedAt))
		c.write(font, g.roundEndText(next), w/2, h-60, alignCenter, opaque)
		scores = true
	case g.me == 0:
	case !g.alive:
		c.write(font, g.assets.tr("Wait to respawn..."), w/2, h-60, alignCenter, opaque)
	case g.own.Weapon == 0:
		c.write(small, g.assets.tr("Find a weapon: just drive over it"), w/2, h-40, alignCenter, opaque)
	}
	if scores {
		g.drawScores(c)
	}
}

func (g *game) drawScores(c *canvas) {
	font := c.sprites.small()
	list := slices.Clone(g.order)
	slices.SortStableFunc(list, func(a, b protocol.Player) int { return int(b.Score - a.Score) })
	size := c.size()
	const width, row = 540, 18
	height := float32(row*(len(list)+2) + 20)
	x, y := (float32(size.X)-width)/2, (float32(size.Y)-height)/2
	c.panel(rect{x, y, width, height})
	x, y = x+16, y+12
	columns := func(tone tint, name, team, score, deaths, ping string) {
		c.write(font, name, x, y, alignLeft, tone)
		c.write(font, team, x+250, y, alignLeft, tone)
		c.write(font, score, x+350, y, alignRight, tone)
		c.write(font, deaths, x+428, y, alignRight, tone)
		c.write(font, ping, x+508, y, alignRight, tone)
		y += row
	}
	tr := g.assets.tr
	title := tr("Player")
	if g.welcome.FragLimit > 0 {
		title = g.assets.trf("Player (up to %d)", g.welcome.FragLimit)
	}
	columns(fade(0.6), title, tr("Team"), tr("Score"), tr("Deaths"), tr("Ping"))
	for _, p := range list {
		tone, team, ping := opaque, "-", "-"
		if p.ID == g.me {
			tone = c.sprites.look().own
		}
		if p.Team > 0 {
			team = fmt.Sprint(p.Team)
		}
		if !p.Bot {
			ping = fmt.Sprint(p.Ping)
		}
		columns(tone, p.Nick, team, fmt.Sprint(p.Score), fmt.Sprint(p.Deaths), ping)
	}
}
