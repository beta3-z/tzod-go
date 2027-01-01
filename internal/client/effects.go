package client

import (
	"fmt"
	"image"
	"maps"
	"math"
	"math/rand/v2"
	"slices"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

type layer uint8

const (
	layerGround layer = iota
	layerWater
	layerRay
	layerBlast
	layerAir
	layerCount
)

type particle struct {
	pos, vel, dir sim.Vec2
	sprite        string
	age, life     float32
	rest          float32
	size, grow    float32
	faint, widen  float32
	spin          float32
	fade, slowing bool
	layer         layer
	frame         int
}

type glow struct {
	pos, to   sim.Vec2
	radius    float32
	intensity float32
	tone      tint
	age, life float32
	beam      bool
	colorOnly bool
}

type effects struct {
	particles []particle
	marks     []trace
	glows     []glow
	sight     image.Rectangle
	batch     batch
	clock     float64
	tidyAt    float64
}

const maxParticles = 12000

func (f *effects) add(p particle) {
	if p.dir == (sim.Vec2{}) {
		p.dir = sim.Vec2{X: 1}
	}
	if p.frame == 0 {
		p.frame = -1
	}
	switch {
	case p.stays():
		f.leave(p)
	case len(f.particles) < maxParticles && (p.rest > 0 || f.near(p.pos, attention)):
		f.particles = append(f.particles, p)
	}
}

var (
	warmLight   = tint{1, 0.62, 0.28, 1}
	greenLight  = tint{0.3, 1, 0.42, 1}
	blueLight   = tint{0.4, 0.68, 1, 1}
	yellowLight = tint{1, 0.86, 0.4, 1}
)

func (f *effects) light(pos sim.Vec2, radius, intensity, life float32) {
	f.lightOf(warmLight, pos, radius, intensity, life)
}

func (f *effects) lightOf(tone tint, pos sim.Vec2, radius, intensity, life float32) {
	f.shine(glow{pos: pos, radius: radius, intensity: intensity, life: life, tone: tone})
}

func (f *effects) shine(g glow) {
	reach := attention + g.radius
	if g.beam {
		reach += g.to.Sub(g.pos).Len()
	}
	if f.near(g.pos, reach) {
		f.glows = append(f.glows, g)
	}
}

func (f *effects) step(dt float32) {
	f.stepMarks(dt)
	for i := range f.particles {
		p := &f.particles[i]
		p.age += dt
		v := p.vel
		if part, landed := p.flight(); landed {
			p.layer = layerGround
			f.leave(*p)
			continue
		} else if p.slowing {
			v = v.Mul(float32(math.Cos(float64(part * math.Pi / 2))))
		}
		p.pos = p.pos.Add(v.Mul(dt))
	}
	f.particles = slices.DeleteFunc(f.particles, func(p particle) bool {
		_, landed := p.flight()
		return landed || p.age >= p.life
	})
	for i := range f.glows {
		f.glows[i].age += dt
	}
	f.glows = slices.DeleteFunc(f.glows, func(g glow) bool { return g.age >= g.life })
}

func rnd(limit float32) float32 { return rand.Float32() * limit }

func rndVec(length float32) sim.Vec2 { return sim.Direction(rnd(2 * math.Pi)).Mul(length) }

var smokeSpeed = sim.Vec2{Y: -40}

func (f *effects) smoke(pos, vel sim.Vec2, life float32) {
	f.add(particle{pos: pos, vel: vel, sprite: "particle_smoke", life: life, layer: layerAir})
}

func (f *effects) spray(pos, normal sim.Vec2, sprite string, count int, angle, speed, spread, life, lifeSpread float32) {
	if !f.near(pos, attention) {
		return
	}
	from := normal.Angle() - angle
	for range count {
		dir := sim.Direction(from + rnd(2*angle))
		f.add(particle{
			pos: pos, vel: dir.Mul(speed + rnd(spread)), dir: dir, sprite: sprite,
			life: life + rnd(lifeSpread), layer: layerAir,
		})
	}
}

func (f *effects) ring(pos sim.Vec2) {
	if !f.near(pos, attention) {
		return
	}
	for i := range 50 {
		a := sim.Direction(2 * math.Pi * float32(i) / 50).Mul(25)
		f.add(particle{pos: pos.Add(a), vel: a, sprite: "particle_1", life: 0.1 + rnd(0.5), layer: layerAir})
	}
}

const shardLooks = 32

func (g *game) shards(sprite string, pos sim.Vec2, count int, spread float32) {
	rest := float32(0)
	if s := g.assets.sprites[sprite]; s != nil {
		rest = s.rest
	}
	if rest == 0 && !g.effects.near(pos, attention) {
		return
	}
	for range count {
		vel := sim.Vec2{X: rnd(100) - 50, Y: -rnd(100)}
		if rest > 0 {
			vel = rndVec(60 + rnd(110))
		}
		p := particle{
			pos: pos.Add(rndVec(rnd(spread))), vel: vel, dir: rndVec(1), sprite: sprite,
			life: 0.2 + rnd(0.1), spin: rnd(20) - 10, slowing: true, layer: layerAir, frame: 1 + rand.IntN(shardLooks-1),
		}
		if rest > 0 {
			p.rest = rest * (0.7 + rnd(0.6))
			p.life += p.rest
		}
		g.effects.add(p)
	}
}

func (p *particle) flight() (part float32, landed bool) {
	fly := p.life - p.rest
	return min(1, p.age/fly), p.rest > 0 && p.age >= fly
}

func (f *effects) explosion(kind sim.Kind, pos sim.Vec2) {
	big := kind == sim.KindExplosionBig
	if big {
		f.add(particle{pos: pos, dir: rndVec(1), sprite: "bigblast", life: 20, fade: true, layer: layerGround})
		f.light(pos, 640, 1, 1.08)
	} else {
		f.add(particle{pos: pos, dir: rndVec(1), sprite: "smallblast", life: 8, fade: true, layer: layerGround})
		f.light(pos, 350, 1, 0.48)
	}
	if !f.near(pos, attention) {
		return
	}
	if big {
		f.add(particle{pos: pos, dir: rndVec(1), sprite: "explosion_big", life: 0.72, layer: layerBlast})
		for range 80 {
			for range 2 {
				f.add(particle{pos: pos.Add(rndVec(rnd(20))), vel: rndVec(180 + rnd(27)), sprite: "particle_1", life: 0.1 + rnd(0.6), layer: layerAir})
			}
			a := rndVec(rnd(40))
			f.add(particle{pos: pos.Add(a), vel: a.Mul(2), sprite: "particle_2", life: 0.25 + rnd(0.5), layer: layerAir})
			a = rndVec(1)
			f.add(particle{pos: pos.Add(a.Mul(rnd(40))), vel: a.Mul(rnd(80)), dir: a, sprite: "particle_trace", life: 0.2 + rnd(0.3), layer: layerAir})
			a = rndVec(rnd(48))
			f.smoke(pos.Add(a), smokeSpeed.Add(a.Mul(0.5)), 0.5+rnd(1))
		}
		return
	}
	f.add(particle{pos: pos, dir: rndVec(1), sprite: "explosion_o", life: 0.32, layer: layerBlast})
	for range 28 {
		f.add(particle{pos: pos, vel: rndVec(100), sprite: "particle_1", life: 0.1 + rnd(0.5), layer: layerAir})
		f.smoke(pos.Add(rndVec(rnd(32))), smokeSpeed, 0.5+rnd(1))
	}
}

var trailStep = map[sim.Kind]float32{
	sim.KindRocket: 1.5, sim.KindBullet: 5, sim.KindTankBullet: 5, sim.KindPlasmaClod: 4, sim.KindBFGCore: 2.5,
	sim.KindFireSpark: 9, sim.KindACBullet: 5, sim.KindGaussRay: 16, sim.KindDisk: 5,
}

func (f *effects) trail(v *shot, pos, dir sim.Vec2, speed float32) {
	if !f.near(pos, attention) {
		return
	}
	p := particle{pos: pos, dir: dir, layer: layerAir}
	switch v.kind {
	case sim.KindRocket:
		p.pos = pos.Sub(dir.Mul(8))
		p.vel, p.sprite, p.life = dir.Mul(speed*0.3), "particle_fire", 0.02+rnd(0.1)
		if v.boost {
			p.sprite = "particle_fire2"
		}
	case sim.KindBullet:
		if int(pos.X+pos.Y)/160%3 != 0 {
			return
		}
		p.sprite, p.life = "particle_trace2", 0.09+rnd(0.01)
	case sim.KindTankBullet:
		p.sprite, p.life = "particle_trace2", 0.05+rnd(0.05)
		if v.boost {
			p.sprite = "particle_trace"
		}
	case sim.KindPlasmaClod:
		p.sprite, p.life = "particle_green", 0.1+rnd(0.15)
	case sim.KindBFGCore:
		p.pos, p.vel, p.sprite, p.life = pos.Add(rndVec(rnd(200))), rndVec(7), "particle_green", 0.7
	case sim.KindACBullet:
		p.sprite, p.life = "particle_trace2", 0.05+rnd(0.05)
	case sim.KindGaussRay:
		p.sprite, p.life, p.fade, p.layer = "particle_gauss1", 0.2, true, layerRay
		if v.boost {
			p.sprite = "particle_gauss2"
		}
	case sim.KindDisk:
		p.pos, p.sprite, p.life = pos.Add(rndVec(3)).Sub(dir.Mul(4)), "particle_trace2", 0.03+rnd(0.01)
	case sim.KindFireSpark:
		p.vel, p.dir = dir.Mul(speed/3).Add(rndVec(10)), rndVec(1)
		p.sprite, p.life, p.fade, p.size, p.spin = "projectile_fire", 0.1+rnd(0.3), true, 16+rnd(16), rnd(18)-9
	default:
		return
	}
	f.add(p)
}

func (g *game) extend(v *shot, to sim.Vec2, speed float32) {
	way := to.Sub(v.pos)
	length := way.Len()
	step := trailStep[v.kind]
	if length > 0 && step > 0 {
		dir := way.Mul(1 / length)
		for ; v.left < length; v.left += step {
			g.effects.trail(v, v.pos.Add(dir.Mul(v.left)), dir, speed)
		}
		v.left -= length
	}
	if v.kind == sim.KindGaussRay && length > 0 {
		g.lightRay(v.pos, way, v.boost)
	}
	g.skim(v.pos, to, v.kind)
	v.pos = to
}

func (g *game) lightRay(from, way sim.Vec2, boosted bool) {
	const apart = 64
	if g.assets.light == plainLight {
		return
	}
	tone := blueLight
	if boosted {
		tone = yellowLight
	}
	parts := float32(math.Ceil(float64(way.Len() / apart)))
	for i := range int(parts) {
		at := from.Add(way.Mul((float32(i) + 0.5) / parts))
		g.effects.shine(glow{pos: at, radius: 120, intensity: 0.45, life: 0.25, tone: tone, colorOnly: true})
	}
}

func (g *game) animateShots() {
	g.flying(func(p protocol.Projectile) {
		if v := g.shots[p.ID]; v != nil {
			g.extend(v, p.Pos, p.Velocity.Len())
			v.voice.move(p.Pos, 1, 1)
		}
	})
}

func (g *game) trailOwn(p sim.ShotState) {
	speed := p.Velocity.Len()
	v := g.pred[p.ID]
	switch {
	case v == nil:
		v = &shot{pos: p.Start}
		if _, done := g.ended[p.ID]; done {
			v.pos = p.Pos
		}
		g.pred[p.ID] = v
	case p.Pos.Sub(v.pos).Len() > 2*speed*sim.Step+block:
		v.pos, v.left = p.Pos, 0
	}
	if v.kind != p.Kind {
		v.voice.stop()
		v.voice = nil
		v.kind = p.Kind
		if p.Kind == sim.KindRocket {
			v.voice = g.assets.sounds.loop("projectiles/rocketfly")
		}
	}
	v.boost = p.Boosted
	v.dir = p.Velocity.Norm()
	g.extend(v, p.Pos, speed)
	v.voice.move(p.Pos, 1, 1)
}

func (g *game) finishOwnTrail(e sim.Event) {
	f, own := g.fired[e.ID]
	if !own {
		return
	}
	from := f.last
	f.last = e.Pos
	g.fired[e.ID] = f
	if g.pred[f.id] != nil {
		return
	}
	if end, drawn := g.ended[f.id]; drawn {
		const sameLine = block / 2
		rest := e.Pos.Sub(end.pos)
		if e.Value != 0 || rest.Dot(end.dir) <= 0 || abs(rest.Cross(end.dir)) > sameLine {
			return
		}
		from = end.pos
		g.ended[f.id] = trailEnd{pos: e.Pos, dir: end.dir, tick: g.latest}
	}
	g.extend(&shot{pos: from, kind: e.Kind, boost: e.Flag}, e.Pos, 0)
}

func (g *game) animatePredictedShots() {
	seen := map[uint32]bool{}
	for _, p := range g.predictedShots() {
		seen[p.ID] = true
		g.trailOwn(p)
	}
	for id, v := range g.pred {
		if !seen[id] {
			v.voice.stop()
			delete(g.pred, id)
			if _, done := g.ended[id]; !done {
				g.ended[id] = trailEnd{pos: v.pos, dir: v.dir, tick: g.latest}
			}
		}
	}
	const longestFlight = 60 * sim.TickRate
	maps.DeleteFunc(g.ended, func(_ uint32, e trailEnd) bool { return e.tick+longestFlight < g.latest })
	maps.DeleteFunc(g.fired, func(_ uint32, f ownShot) bool { return f.tick+longestFlight < g.latest })
}

func (g *game) animateTank(id uint32, s sim.BodyState, dt float32) {
	v := g.tanks[id]
	if v == nil {
		v = newTankView(s)
		v.engine = g.assets.sounds.loop("vehicle/tank_move")
		g.tanks[id] = v
	}
	v.drawn = s

	side := s.Dir.Perp().Mul(15)
	was := v.last
	if v.lastDir != (sim.Vec2{}) && s.Pos.Sub(was).Len() < 64 {
		oldSide := v.lastDir.Perp().Mul(15)
		depth := trackDepth(sim.GroundLoad(g.players[s.PlayerID].Class, s.Weapon))
		v.trackL = g.track(was.Add(oldSide), s.Pos.Add(side), v.trackL, depth)
		v.trackR = g.track(was.Sub(oldSide), s.Pos.Sub(side), v.trackR, depth)
	}
	speed := s.Pos.Sub(was).Len() / dt
	g.raiseDust(v, s, s.Pos.Sub(was).Len())
	g.stirWater(v, s, was)
	v.last, v.lastDir = s.Pos, s.Dir

	if hurt := max(0, s.Health/s.HealthMax); hurt < 0.4 && g.effects.near(s.Pos, attention) {
		for v.smoke += dt; v.smoke > 0; v.smoke -= 1 / (60 * (1 - hurt*2)) {
			g.effects.smoke(s.Pos.Add(rndVec(rnd(24))), smokeSpeed, 0.5+rnd(1))
		}
		g.burn(s, hurt)
	}
	if s.PlayerID == g.me && s.Health < v.health {
		g.shake = min(1, g.shake+0.5*min(1, (v.health-s.Health)/30))
	}
	v.health = s.Health
	v.wear.follow(s, g.strikeOn(s))

	firing := s.Flags&sim.FlagFiring != 0
	if s.Weapon == sim.KindMinigun {
		g.animateMinigun(&v.minigun, s.Pos, s.Dir.Rotate(sim.Direction(s.Aim)), 14, firing, dt)
	} else {
		v.minigun = minigun{}
	}
	if s.Weapon == sim.KindBFG {
		g.animateBFG(v, s, dt)
	}
	g.moveGun(v, s, firing, dt)
	if s.Weapon == sim.KindRam && firing {
		g.ramJets(s)
	}

	pace := min(1, speed/200)
	v.engine.move(s.Pos, 0.1+0.9*pace, 0.5+0.5*pace)
	sounds := g.assets.sounds
	turning := s.Weapon != 0 && math.Abs(float64(s.AimSpeed)) > 0.05
	rate := min(1, float32(math.Abs(float64(s.AimSpeed)))/5.5)
	sounds.keep(&v.turn, turning, "pickup/tower_rotate", s.Pos, rate, 0.5+0.5*rate)
	name := "pickup/ram_engine"
	if s.Weapon == sim.KindMinigun {
		name = "pickup/MinigunFire"
	}
	loud := s.Weapon == sim.KindMinigun || s.Weapon == sim.KindZippo || s.Weapon == sim.KindRam
	sounds.keep(&v.fire, firing && loud, name, s.Pos, 1, 1)
	sounds.keep(&v.boost, s.Flags&sim.FlagBooster != 0 && !g.ceased, "pickup/b_loop", s.Pos, 1, 1)
	if s.Weapon != sim.KindAutoCannon || s.Flags&sim.FlagBooster != 0 {
		v.stopReload()
	}
	v.reload.move(s.Pos, 1, 1)

	if lit := s.Flags&sim.FlagLight != 0; lit != v.wasLit {
		if v.seen && g.welcome.Night {
			sounds.play("misc/light1", s.Pos)
		}
		v.wasLit = lit
	}
	v.seen = true
}

const (
	rutDepths = 11
	rutLooks  = 4
)

func trackDepth(load float32) float32 {
	return min(1, max(0, 0.5+0.6*float32(math.Log2(float64(load)))))
}

func trackMark(depth float32, ruts bool) particle {
	p := particle{sprite: "cat_track", life: 8 + 8*depth, fade: true, layer: layerGround}
	if ruts {
		p.sprite, p.frame = "track_rut", 1+int(math.Round(float64(depth*(rutDepths-1))))
		return p
	}
	p.faint, p.widen = max(0, 0.5-depth), max(0, depth-0.5)
	return p
}

func (g *game) track(from, to sim.Vec2, left, depth float32) float32 {
	const step = 8
	way := to.Sub(from)
	length := way.Len()
	if length == 0 {
		return left
	}
	dir := way.Mul(1 / length)
	ruts := g.has("track_rut")
	mark := trackMark(depth, ruts)
	rut := mark.frame
	mark.dir = dir
	for ; left < length; left += step {
		mark.pos = from.Add(dir.Mul(left))
		if ruts {
			mark.frame = rut + rand.IntN(rutLooks)*(rutDepths+1)
		}
		g.effects.add(mark)
	}
	return left - length
}

func (g *game) ramJets(s sim.BodyState) {
	if !g.effects.near(s.Pos, attention) {
		return
	}
	gun := s.Dir.Rotate(sim.Direction(s.Aim))
	jet := func(dir, from sim.Vec2, count int, width, speed float32, near, far string) {
		for range count {
			life := 0.02 + rnd(0.05)
			t := rnd(2*width) - width
			dx := dir.Perp().Mul(-t)
			name := near
			if math.Abs(float64(t)) > 1.5 {
				name = far
			}
			vel := s.Velocity.Sub(dir.Mul(rnd(speed))).Sub(dx.Mul(1 / life))
			g.effects.add(particle{pos: from.Add(dx), vel: vel, sprite: name, life: life, layer: layerAir})
		}
	}
	jet(gun, s.Pos.Sub(gun.Mul(20)), 15, 3, 800, "particle_yellow", "particle_fire2")
	for _, side := range [2]float32{-1, 1} {
		dir := gun.Rotate(sim.Direction(side * 0.15))
		jet(dir, s.Pos.Sub(dir.Mul(15)).Add(dir.Perp().Mul(-side*17)), 5, 1.25, 600, "particle_fire", "particle_fire")
	}
	g.effects.light(s.Pos.Sub(gun.Mul(20)), 120, 1, 0.05)
}

func (g *game) nick(player uint32) string { return g.players[player].Nick }

func (g *game) event(e sim.Event) {
	f, sounds := &g.effects, g.assets.sounds
	switch e.Type {
	case sim.EventLaunch:
		v := &shot{pos: e.Pos, kind: e.Kind, boost: e.Flag}
		if e.Kind == sim.KindRocket {
			v.voice = sounds.loop("projectiles/rocketfly")
			v.voice.move(e.Pos, 1, 1)
		}
		g.shots[e.ID] = v
	case sim.EventShoot:
		g.shoot(e)
	case sim.EventReload:
		g.reload(e)
	case sim.EventHit:
		g.hit(e)
	case sim.EventExplosion:
		f.explosion(e.Kind, e.Pos)
		g.fury(e.Kind, e.Pos)
		if e.Kind == sim.KindExplosionBig {
			sounds.play("explosions/big", e.Pos)
		} else {
			sounds.play("explosions/standard", e.Pos)
		}
		if g.alive {
			if d := e.Pos.Sub(g.own.Pos).Len(); d < 200 {
				g.shake = min(1, g.shake+0.3*(1-d/200))
			}
		}
	case sim.EventDamage:
		g.shards("particle_brick", e.Pos, 1, 4)
		f.smoke(e.Pos.Add(rndVec(8)), smokeSpeed, 0.3+rnd(0.2))
	case sim.EventShieldHit:
		g.shieldHit(e)
		sounds.play([]string{"pickup/inv_hit1", "pickup/inv_hit2"}[rand.IntN(2)], e.Pos)
	case sim.EventShieldExpiring:
		sounds.play("pickup/inv_end", e.Pos)
	case sim.EventPickup:
		if v := g.tanks[e.Body]; v != nil && e.Kind.IsWeapon() {
			v.stopReload()
		}
		switch {
		case e.Kind.IsWeapon():
			sounds.play("pickup/w_pickup", e.Pos)
		case e.Kind == sim.KindHealth:
			sounds.play("pickup/pickup", e.Pos)
		case e.Kind == sim.KindShield:
			sounds.play("pickup/inv", e.Pos)
		case e.Kind == sim.KindShock:
			sounds.play("pickup/shockactivate", e.Pos)
		case e.Kind == sim.KindBooster:
			sounds.play("pickup/b_start", e.Pos)
		}
	case sim.EventItemBack:
		f.ring(e.Pos)
		sounds.play("pickup/puRespawn", e.Pos)
	case sim.EventItemGone:
		if e.Kind == sim.KindBooster {
			sounds.play("pickup/b_end", e.Pos)
		}
	case sim.EventSpawn:
		g.texts = append(g.texts, floatingText{g.nick(e.Player), textName, e.Pos, g.time})
	case sim.EventScore:
		kind := textLoss
		if e.Flag {
			kind = textGain
		}
		g.texts = append(g.texts, floatingText{fmt.Sprint(int(e.Value)), kind, e.Pos, g.time})
	case sim.EventKill:
		victim, killer := g.nick(e.ID), g.nick(e.Player)
		switch {
		case e.Player == 0:
			g.say(g.assets.trf("%s died", victim))
		case e.Player == e.ID:
			g.say(g.assets.trf("%s destroyed themselves", victim))
		case e.Flag:
			g.say(g.assets.trf("%s destroyed a teammate, %s", killer, victim))
		default:
			g.say(g.assets.trf("%s destroyed %s", killer, victim))
		}
	case sim.EventShock:
		f.shine(glow{pos: g.shownAt(e.ID, e.Pos), to: g.shownAt(e.Body, e.Dir), radius: 100, intensity: 1, life: 0.2, beam: true, tone: blueLight})
	case sim.EventImpact:
		if e.Value/60 > 10 {
			sounds.play("vehicle/impact2", e.Pos)
		} else if e.Value/60 > 3 {
			sounds.play("vehicle/impact1", e.Pos)
		}
	case sim.EventTurretState:
		switch {
		case e.Value == 1:
			sounds.play("turrets/activate", e.Pos)
		case e.Flag:
			sounds.play("turrets/arming", e.Pos)
			g.openBunker(e.Pos)
		default:
			sounds.play("turrets/unarming", e.Pos)
		}
	}
}

var shootSounds = map[sim.Kind]string{
	sim.KindAutoCannon: "pickup/ac_shoot", sim.KindCannon: "pickup/Shoot", sim.KindGauss: "pickup/boltshoot",
	sim.KindPlasma: "pickup/plazma1", sim.KindRipper: "pickup/ripper", sim.KindRockets: "pickup/rocketshoot",
	sim.KindTurretCannon: "pickup/Shoot", sim.KindTurretRocket: "pickup/rocketshoot", sim.KindTurretGauss: "pickup/boltshoot",
	sim.KindTurretMinigun: "pickup/MinigunFire",
}

func (g *game) reload(e sim.Event) {
	v := g.tanks[e.ID]
	if v == nil || e.Kind != sim.KindAutoCannon {
		return
	}
	v.stopReload()
	v.reload = g.assets.sounds.start("pickup/ac_reload", e.Pos, 1, false)
}

func (v *tankView) stopReload() {
	v.reload.stop()
	v.reload = nil
}

const twinSide = 9

func (v *tankView) muzzles() []float32 {
	if v.shotBy == sim.KindAutoCannon && v.shotBoosted {
		return []float32{-twinSide, twinSide}
	}
	return []float32{v.shotOffset}
}

func (g *game) shoot(e sim.Event) {
	f := &g.effects
	if name := shootSounds[e.Kind]; name != "" {
		g.assets.sounds.play(name, e.Pos)
	}
	if e.Kind.IsTurret() {
		g.nest(e.ID).shoot(g.clock)
		if e.Kind != sim.KindTurretGauss {
			f.add(particle{pos: e.Pos.Add(e.Dir.Mul(32)), vel: e.Dir.Mul(400 + rnd(400)), sprite: "particle_1", life: 0.03 + rnd(0.06), layer: layerAir})
		}
		if e.Kind == sim.KindTurretCannon {
			for range 4 {
				f.smoke(e.Pos.Add(e.Dir.Mul(33)), smokeSpeed.Add(e.Dir.Mul(50)), 0.2+rnd(0.3))
			}
		}
		if e.Kind == sim.KindTurretRocket && g.has("turret_rocket_load") {
			for range launchSmoke {
				f.smoke(e.Pos.Add(e.Dir.Mul(launcherMouth)), smokeSpeed.Add(e.Dir.Mul(20+rnd(40))).Add(rndVec(10)), 0.3+rnd(0.5))
			}
		}
		f.light(e.Pos.Add(e.Dir.Mul(32)), 200, 1, 0.1)
		return
	}
	if e.Kind == sim.KindBFG {
		switch {
		case e.Value > 0:
			g.assets.sounds.play("pickup/bfgfire", e.Pos)
		case !e.Flag:
			g.assets.sounds.play("pickup/bfginit", e.Pos)
		}
	}
	v := g.tanks[e.ID]
	if v == nil {
		return
	}
	v.shotAt, v.shots, v.shotOffset = g.clock, int(e.Value), 0
	v.shotBy, v.shotBoosted = e.Kind, e.Flag
	if v.bfg(g.clock).pumping {
		return
	}
	if e.Kind == sim.KindRockets {
		slot := v.shots
		if e.Flag {
			slot = rand.IntN(launcherSlots)
		}
		g.backBlast(v, slot)
	}
	switch {
	case e.Kind == sim.KindAutoCannon && !e.Flag:
		v.shotOffset = twinSide
		if v.shots%2 == 1 {
			v.shotOffset = -twinSide
		}
	case e.Kind == sim.KindRockets && !e.Flag:
		v.shotOffset = (0.5 - e.Value/5) * 15
	case e.Kind == sim.KindCannon:
		gun := v.drawn.Dir.Rotate(sim.Direction(v.drawn.Aim))
		for range 8 {
			f.smoke(v.drawn.Pos.Add(gun.Mul(26)), smokeSpeed.Add(gun.Mul(50+rnd(30))), 0.2+rnd(0.5))
		}
	}
	v.barrels.shot(v.shotOffset, g.clock)
	if e.Kind != sim.KindZippo {
		tone, side := warmLight, v.shotOffset
		switch e.Kind {
		case sim.KindPlasma, sim.KindBFG:
			tone = greenLight
		case sim.KindGauss:
			tone, side = blueLight, sim.GaussSide
		}
		muzzle := e.Pos.Add(e.Dir.Mul(20)).Add(e.Dir.Perp().Mul(side))
		f.lightOf(tone, muzzle, 200, 1, 0.15)
		g.muzzleHaze(muzzle, e.Dir)
	}
}

func (g *game) hit(e sim.Event) {
	f, sounds := &g.effects, g.assets.sounds
	g.finishOwnTrail(e)
	if crate, ok := g.bodies[e.Body]; ok && crate.Kind == sim.KindCrate && crate.HealthMax > 0 {
		g.shards("particle_wood", e.Pos, 1, 4)
	}
	if v := g.shots[e.ID]; v != nil {
		g.extend(v, e.Pos, 0)
		if e.Value == 0 {
			v.voice.stop()
			delete(g.shots, e.ID)
		}
	}
	burst := func(sprite string, life float32) {
		f.add(particle{pos: e.Pos, dir: rndVec(1), sprite: sprite, life: life, layer: layerAir})
	}
	switch e.Kind {
	case sim.KindBullet:
		f.spray(e.Pos, e.Dir, "particle_trace", 4, 1.4, 50, 50, 0.03, 0.1)
		f.light(e.Pos, 50, 0.5, 0.3)
	case sim.KindTankBullet:
		sounds.play("projectiles/bullet", e.Pos)
		if !e.Flag {
			f.spray(e.Pos, e.Dir, "particle_trace", 9, 1.4, 50, 100, 0.05, 0.2)
			f.light(e.Pos, 80, 1.5, 0.3)
			burst("explosion_s", 0.3)
		}
	case sim.KindPlasmaClod:
		sounds.play("projectiles/plazmahit", e.Pos)
		f.spray(e.Pos, e.Dir, "particle_green", 15, 1.5, 50, 100, 0.05, 0.2)
		f.lightOf(greenLight, e.Pos, 90, 1.5, 0.4)
		burst("explosion_plazma", 0.3)
	case sim.KindBFGCore:
		sounds.play("projectiles/bfgflash", e.Pos)
		f.spray(e.Pos, e.Dir, "particle_green", 64, 1.4, 50, 100, 0.15, 0.3)
		f.lightOf(greenLight, e.Pos, 600, 1.5, 0.5)
		burst("explosion_g", 0.3)
	case sim.KindACBullet:
		name := "projectiles/ac_hit_1"
		if w := g.walls[e.Body]; w != nil && w.kind == sim.KindConcrete {
			name = []string{"projectiles/ac_hit_2", "projectiles/ac_hit_3"}[rand.IntN(2)]
		}
		sounds.play(name, e.Pos)
		f.spray(e.Pos, e.Dir, "particle_trace", 12, 1, 0, 300, 0.05, 0.05)
		f.light(e.Pos.Add(e.Dir.Mul(5)), 80, 1.5, 0.1)
	case sim.KindGaussRay:
		f.add(particle{pos: e.Pos, dir: e.Dir.Perp(), sprite: "particle_gausshit", life: 0.5, fade: true, layer: layerAir})
	case sim.KindDisk:
		f.spray(e.Pos, e.Dir, "particle_trace", 11, 1, 60, 80, 0.02, 0.2)
		if e.Value == 0 {
			sounds.play("projectiles/bullet", e.Pos)
			burst("explosion_e", 0.2)
			f.lightOf(yellowLight, e.Pos, 100, 1.5, 0.2)
		} else {
			sounds.play("projectiles/DiskHit", e.Pos)
			f.light(e.Pos.Add(e.Dir.Mul(5)), 70, 1.5, 0.1)
		}
	}
}

func (g *game) bodyGone(r sim.Removed) {
	if !r.Destroyed {
		return
	}
	switch r.Kind {
	case sim.KindBrick, sim.KindCrate:
		if r.Kind == sim.KindCrate {
			g.shards("particle_wood", r.Pos, 7, 18)
		} else {
			g.shards("particle_brick", r.Pos, 5, 22)
		}
		g.effects.smoke(r.Pos, smokeSpeed, 0.3+rnd(0.2))
		g.assets.sounds.play("explosions/wall", r.Pos)
	}
}
