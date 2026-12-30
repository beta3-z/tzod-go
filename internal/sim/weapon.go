package sim

import (
	"math"
)

const (
	speedRocket     = 750
	speedPlasma     = 800
	speedBullet     = 4000
	speedTankBullet = 1400
	speedGauss      = 10000
	speedACBullet   = 1800
	speedDisk       = 2000
	speedBFG        = 500
	speedFire       = 600

	ramPercussion  = 8
	ramForce       = 2500
	ramJetDamage   = 100
	ramJetLength   = 50
	MinigunCooling = 3

	spreadMinigun    = 0.07
	spreadRocket     = 0.05
	spreadAutoCannon = 0.01
	spreadSpark      = 0.03
	strayTankBullet  = 50
	strayPlasma      = 20
	strayDisk        = 10

	rocketRack     = 15
	autoCannonSide = 9
	gaussSide      = 5
	zippoCooling   = 1
	rocketSeries   = 6
	defaultClassHP = 100
	towerSpeed     = 5.5
	towerAccel     = 15.5
	towerBrake     = 30.1
)

type aim struct {
	maxAngle     float32
	speed        float32
	near, far    float32
	critical     float32
	wallPenalty  int
	wallPenaltyB int
}

type weaponSpec struct {
	name   string
	muzzle Vec2
	reload func(boosted bool) float32
	series func(boosted bool) (length int, reload float32)
	keepOn func(boosted bool) bool
	adjust func(c *tankClass)
	shoot  func(w *World, p *Pickup, b *Body, dir Vec2, boosted bool)
	aim    aim

	reportsReload bool
}

func always(x float32) func(bool) float32 { return func(bool) float32 { return x } }

var weaponKinds = []Kind{
	KindRockets, KindAutoCannon, KindCannon, KindPlasma, KindGauss,
	KindRam, KindBFG, KindRipper, KindMinigun, KindZippo,
}

var weaponSpecs map[Kind]*weaponSpec

func init() {
	cos := func(a float64) float32 { return float32(math.Cos(float64(float32(a)))) }
	weaponSpecs = map[Kind]*weaponSpec{
		KindRockets: {
			name: "weap_rockets", muzzle: Vec2{13, 0},
			reload: func(boosted bool) float32 {
				if boosted {
					return 0.13
				}
				return 2
			},
			series: func(boosted bool) (int, float32) {
				if boosted {
					return 1, 0.13
				}
				return rocketSeries, 0.13
			},
			keepOn: func(boosted bool) bool { return !boosted },
			adjust: func(c *tankClass) {
				c.health *= 0.85
				c.mass *= 1.16
				c.inertia *= 1.2
				c.maxSpeed *= 0.83
			},
			shoot:         shootRocket,
			reportsReload: true,
			aim:           aim{maxAngle: cos(0.2), speed: speedRocket, near: 100, far: 600, critical: 40, wallPenalty: 4, wallPenaltyB: 2},
		},
		KindAutoCannon: {
			name: "weap_autocannon", muzzle: Vec2{17, 0},
			reload: func(boosted bool) float32 {
				if boosted {
					return 0.135
				}
				return 3.7
			},
			series: func(boosted bool) (int, float32) {
				if boosted {
					return 1, 0.135
				}
				return 30, 0.135
			},
			adjust: func(c *tankClass) {
				c.health *= 0.8
				c.maxSpeed *= 1.33
			},
			shoot:         shootAutoCannon,
			reportsReload: true,
			aim:           aim{maxAngle: cos(0.1), speed: speedACBullet, near: 100, far: 500, wallPenalty: 13, wallPenaltyB: 3},
		},
		KindCannon: {
			name: "weap_cannon", muzzle: Vec2{21, 0},
			reload: always(0.9),
			adjust: func(c *tankClass) {
				c.health *= 1.25
				c.maxSpeed *= 0.89
			},
			shoot: func(w *World, p *Pickup, b *Body, dir Vec2, boosted bool) {
				w.launch(KindTankBullet, p.Pos.Add(dir.Mul(17)), dir.Mul(speedTankBullet).Add(w.randomVec(strayTankBullet)), b, b.tank.player, boosted)
				if !boosted {
					b.dyn.impulse = b.dyn.impulse.Add(dir.Mul(-80))
				}
			},
			aim: aim{maxAngle: cos(0.1), speed: speedTankBullet, near: 100, far: 500, wallPenalty: 8, wallPenaltyB: 2},
		},
		KindPlasma: {
			name: "weap_plazma", muzzle: Vec2{15, 0},
			reload: always(0.3),
			adjust: func(*tankClass) {},
			shoot: func(w *World, p *Pickup, b *Body, dir Vec2, boosted bool) {
				w.launch(KindPlasmaClod, p.Pos.Add(dir.Mul(15)), dir.Mul(speedPlasma).Add(w.randomVec(strayPlasma)), b, b.tank.player, boosted)
			},
			aim: aim{maxAngle: cos(0.2), speed: speedPlasma, near: 100, far: 300, wallPenalty: 8, wallPenaltyB: 2},
		},
		KindGauss: {
			name:   "weap_gauss",
			reload: always(1.3),
			adjust: func(c *tankClass) {
				c.health *= 0.7
				c.maxSpeed *= 0.9
			},
			shoot: func(w *World, p *Pickup, b *Body, dir Vec2, boosted bool) {
				from := Vec2{p.Pos.X + dir.X + gaussSide*dir.Y, p.Pos.Y + dir.Y - gaussSide*dir.X}
				w.launch(KindGaussRay, from, dir.Mul(speedGauss), b, b.tank.player, boosted)
			},
			aim: aim{maxAngle: cos(0.01), near: 400, far: 800, wallPenalty: 9, wallPenaltyB: 5},
		},
		KindRam: {
			name: "weap_ram",
			adjust: func(c *tankClass) {
				c.health *= 3.5
				c.mass *= 2
				c.inertia *= 2
				c.percussion *= 5
				c.fragility *= 0.5
			},
			aim: aim{maxAngle: cos(0.3), far: 100, wallPenalty: 6, wallPenaltyB: 3},
		},
		KindBFG: {
			name: "weap_bfg", muzzle: Vec2{16, 0},
			reload: always(1.1),
			series: func(boosted bool) (int, float32) {
				if boosted {
					return 2, 0
				}
				return 2, 0.7
			},
			keepOn: func(bool) bool { return true },
			adjust: func(c *tankClass) {
				c.health *= 1.1
				c.maxSpeed *= 1.11
			},
			shoot: func(w *World, p *Pickup, b *Body, dir Vec2, boosted bool) {
				if p.weapon.shots > 0 {
					w.launch(KindBFGCore, p.Pos.Add(dir.Mul(16)), dir.Mul(speedBFG), b, b.tank.player, boosted)
				}
			},
			aim: aim{maxAngle: cos(0.01), speed: speedBFG, near: 200, far: 600, wallPenalty: 20, wallPenaltyB: 13},
		},
		KindRipper: {
			name:   "weap_ripper",
			reload: always(0.5),
			adjust: func(c *tankClass) {
				c.health *= 0.8
				c.maxSpeed *= 1.33
			},
			shoot: func(w *World, p *Pickup, b *Body, dir Vec2, boosted bool) {
				disk := w.launch(KindDisk, p.Pos.Sub(dir.Mul(9)), dir.Mul(speedDisk).Add(w.randomVec(strayDisk)), b, b.tank.player, boosted)
				disk.bounces = 6
				if boosted {
					disk.bounces = 12
				}
				disk.bounces += w.random() % 4
			},
			aim: aim{maxAngle: cos(0.2), speed: speedDisk, near: 500, far: 700, critical: 60, wallPenalty: 40, wallPenaltyB: 3},
		},
		KindMinigun: {
			name: "weap_minigun", muzzle: Vec2{20, 0},
			reload: minigunReload,
			adjust: func(c *tankClass) {
				c.health *= 0.65
				c.mass *= 0.7
				c.maxSpeed *= 1.9
			},
			shoot: shootMinigun,
			aim:   aim{maxAngle: cos(0.3), speed: speedBullet, near: 100, far: 200, wallPenalty: 10, wallPenaltyB: 5},
		},
		KindZippo: {
			name: "weap_zippo", muzzle: Vec2{18, 0},
			reload: always(0.02),
			adjust: func(c *tankClass) { c.health *= 1.3 },
			shoot: func(w *World, p *Pickup, b *Body, dir Vec2, boosted bool) {
				g := p.weapon
				g.heat = min(g.cooled(w.time)+0.02*2, zippoCooling)
				a := dir.Mul(1 - w.randomFloat(0.2))
				spark := w.launch(KindFireSpark, p.Pos.Add(a.Mul(18)), b.dyn.lv.Add(a.Mul(speedFire)), b, b.tank.player, boosted)
				spark.life, spark.heal, spark.setFire = g.heat, boosted, true
			},
			aim: aim{maxAngle: cos(0.5), speed: speedFire, near: 100, far: 300, critical: 10, wallPenalty: 10, wallPenaltyB: 5},
		},
	}
}

func shootRocket(w *World, p *Pickup, b *Body, dir Vec2, boosted bool) {
	n := p.weapon.shots
	if boosted {
		n = w.random() % rocketSeries
	}
	dy := (0.5 - float32(n)/(rocketSeries-1)) * rocketRack
	p.weapon.muzzle = Vec2{13, dy}
	from := p.Pos.Add(Vec2{dir.X*15 + dy*dir.Y, dir.Y*15 - dy*dir.X})
	rocket := w.launch(KindRocket, from, dir.Rotate(Direction(w.randomFloat(2*spreadRocket)-spreadRocket)).Mul(speedRocket), b, b.tank.player, boosted)
	if boosted {
		w.lockRocket(rocket)
	}
}

func shootAutoCannon(w *World, p *Pickup, b *Body, dir Vec2, boosted bool) {
	barrel := func(dy float32) Vec2 {
		return p.Pos.Add(Vec2{dir.X*17 - dy*dir.Y, dir.Y*17 + dy*dir.X})
	}
	if boosted {
		p.weapon.muzzle = Vec2{17, 0}
		w.launch(KindACBullet, barrel(-autoCannonSide), dir.Mul(speedACBullet), b, b.tank.player, true)
		w.launch(KindACBullet, barrel(autoCannonSide), dir.Mul(speedACBullet), b, b.tank.player, true)
		return
	}
	dy := float32(autoCannonSide)
	if p.weapon.shots%2 == 0 {
		dy = -autoCannonSide
	}
	p.weapon.muzzle = Vec2{17, -dy}
	w.launch(KindACBullet, barrel(dy), dir.Rotate(Direction(w.randomFloat(2*spreadAutoCannon)-spreadAutoCannon)).Mul(speedACBullet), b, b.tank.player, false)
}

func minigunReload(boosted bool) float32 {
	if boosted {
		return 0.02
	}
	return 0.04
}

func shootMinigun(w *World, p *Pickup, b *Body, dir Vec2, boosted bool) {
	g := p.weapon
	g.heat = min(g.cooled(w.time)+minigunReload(boosted)*3, MinigunCooling)
	spread := g.heat * spreadMinigun / MinigunCooling
	a := dir.Rotate(Direction(w.randomFloat(spread*2) - spread))
	a = a.Mul(1 - w.randomFloat(0.2))
	if !boosted && w.randomFloat(MinigunCooling*5) < g.heat-MinigunCooling*0.2 {
		b.dyn.momentum += 3000 * (w.randomFloat(1) - 0.5)
	}
	w.launch(KindBullet, p.Pos.Add(a.Mul(18)), a.Mul(speedBullet), b, b.tank.player, boosted)
}

type weapon struct {
	spec       *weaponSpec
	gun        rotator
	booster    *Pickup
	trigger    bool
	stay       float32
	detachedAt float64

	shots    int
	lastShot float64
	loading  *timer
	nextShot float64
	first    bool
	muzzle   Vec2
	heat     float32

	fuel  float32
	ready bool
	burn  float32
}

func (g *weapon) cooled(now float64) float32 {
	return max(g.heat-float32(now-g.lastShot), 0)
}

func (g *weapon) wallPenalty() int {
	if g.booster != nil {
		return g.spec.aim.wallPenaltyB
	}
	return g.spec.aim.wallPenalty
}

func (g *weapon) seriesInfo() (int, float32) {
	if g.spec.series == nil {
		return 1, 0
	}
	return g.spec.series(g.booster != nil)
}

func (g *weapon) magazine() (size int, ok bool) {
	size, _ = g.seriesInfo()
	return size, size > 1 && g.spec.keepOn == nil
}

func (g *weapon) magazineLeft(now float64) float32 {
	size, _ := g.magazine()
	if g.shots < size {
		return 1 - float32(g.shots)/float32(size)
	}
	return max(0, 1-float32(max(0, g.nextShot-now))/g.spec.reload(g.booster != nil))
}

func (w *World) startReload(p *Pickup) (reload float32, ok bool) {
	g := p.weapon
	size, ok := g.magazine()
	if !ok || g.shots == 0 || g.shots >= size {
		return 0, false
	}
	g.shots = size
	reload = g.spec.reload(g.booster != nil)
	w.reportReload(p, reload)
	return reload, true
}

func (w *World) reportReload(p *Pickup, reload float32) {
	t := p.tank
	w.emit(Event{Type: EventReload, Kind: p.Kind, ID: t.ID, Shot: t.tank.shotSerial, Value: reload, Pos: p.Pos, Player: t.tank.player.ID})
}

func (w *World) reloadEarly(p *Pickup) {
	if reload, ok := w.startReload(p); ok {
		p.weapon.loading.cancel()
		w.load(p, reload)
	}
}

func (w *World) load(p *Pickup, reload float32) {
	p.weapon.loading = w.after(reload, func() { w.loaded(p) })
	p.weapon.nextShot = w.time + float64(reload)
}

func (w *World) attachWeapon(p *Pickup, b *Body) {
	g := p.weapon
	if p.Kind == KindRam {
		g.fuel, g.ready = 1, true
	}
	if old := b.tank.weapon; old != nil {
		w.disappear(old)
	}
	w.setWeapon(b, p)
	p.tank = b
	g.gun = newRotator(0, towerSpeed, towerAccel, towerBrake)
	p.visible, p.blinking = true, false
}

func (w *World) detachWeapon(p *Pickup) {
	g := p.weapon
	g.shots, g.lastShot, g.heat = 0, math.Inf(-1), 0
	g.loading.cancel()
	g.loading = nil
	g.nextShot = 0
	w.setWeapon(p.tank, nil)
	p.tank = nil
	g.detachedAt = w.time
	g.trigger = false
}

func (w *World) setWeapon(b *Body, p *Pickup) {
	t := b.tank
	if t.shield != nil && t.shield.defaultItem {
		w.disappear(t.shield)
	}
	t.weapon = p
	class := w.class(t.player.Class)
	if p != nil {
		w.movePickup(p, b.Pos)
		p.Dir = b.Dir
		p.weapon.spec.adjust(&class)
	}
	b.setClass(&class)
}

func (w *World) setBooster(p, booster *Pickup) {
	switch p.Kind {
	case KindAutoCannon:
		p.weapon.shots, p.weapon.lastShot = 0, math.Inf(-1)
	case KindRam:
		if p.attached {
			p.tank.dyn.percussion = ramPercussion
			if booster != nil {
				p.tank.dyn.percussion = 2 * ramPercussion
			}
		}
	}
	p.weapon.booster = booster
}

func (w *World) pull(p *Pickup, on bool) {
	g := p.weapon
	g.trigger = on
	if p.Kind == KindRam {
		if on && g.ready {
			b := p.tank
			b.dyn.force = b.dyn.force.Add(p.Dir.Mul(ramForce))
		}
		return
	}
	if on && g.loading == nil {
		w.loaded(p)
	}
}

func (w *World) loaded(p *Pickup) {
	g := p.weapon
	if p.dead || !p.attached {
		return
	}
	g.loading = nil
	g.nextShot = 0
	if reload, ok := w.shoot(p); ok {
		w.load(p, reload)
	}
}

func (w *World) shoot(p *Pickup) (reload float32, ok bool) {
	g := p.weapon
	boosted := g.booster != nil
	length, seriesReload := g.seriesInfo()
	if g.shots >= length {
		g.shots = 0
	}
	if !g.trigger && !(g.shots > 0 && g.spec.keepOn != nil && g.spec.keepOn(boosted)) {
		return 0, false
	}

	p.tank.tank.shotSerial++
	w.emit(Event{Type: EventShoot, Kind: p.Kind, Flag: boosted, ID: p.tank.ID, Shot: p.tank.tank.shotSerial, Value: float32(g.shots), Pos: p.Pos, Dir: p.Dir, Player: p.tank.tank.player.ID})
	w.seeded(p.tank.ID, p.tank.tank.shotSerial, func() { g.spec.shoot(w, p, p.tank, p.Dir, boosted) })
	g.shots++
	g.lastShot = w.time
	if g.shots >= length {
		reload = g.spec.reload(boosted)
		if g.spec.reportsReload && length > 1 {
			w.reportReload(p, reload)
		}
		return reload, true
	}
	return seriesReload, true
}

func (w *World) ReloadTime(b *Body) float64 {
	if b.tank == nil || b.tank.weapon == nil {
		return 0
	}
	g := b.tank.weapon.weapon
	if g.loading == nil {
		return 0
	}
	return max(math.SmallestNonzeroFloat64, g.nextShot-w.time)
}

func (w *World) State(b *Body) BodyState {
	s := b.State()
	s.Reload = w.ReloadTime(b)
	if b.tank != nil && b.tank.weapon != nil {
		switch g := b.tank.weapon.weapon; b.tank.weapon.Kind {
		case KindMinigun:
			s.Charge = g.cooled(w.time) / MinigunCooling
		case KindZippo:
			s.Charge = g.cooled(w.time)
		default:
			if _, ok := g.magazine(); ok {
				s.Charge = g.magazineLeft(w.time)
			}
		}
	}
	return s
}

func (w *World) stepWeapon(p *Pickup, dt float32) {
	g := p.weapon
	if p.Kind == KindZippo && g.booster != nil {
		w.burnAround(p, dt)
	}
	if !p.attached {
		if p.dropped && p.visible && w.time >= g.detachedAt+float64(g.stay) {
			w.disappear(p)
		}
		return
	}
	g.gun.step(dt)
	g.gun.aim(p.tank.tank.control)
	p.Dir = p.tank.Dir.Rotate(Direction(g.gun.angle))
	if p.Kind == KindRam {
		w.stepRam(p, dt)
	}
}

func (w *World) stepRam(p *Pickup, dt float32) {
	g, b := p.weapon, p.tank
	if g.booster != nil {
		g.fuel = 1
	}
	if !g.trigger || !g.ready {
		g.fuel = min(1, g.fuel+0.1*dt)
		g.ready = 1 < g.fuel*4
		return
	}
	g.fuel = max(0, g.fuel-0.2*dt)
	if g.fuel == 0 {
		g.ready = false
	}
	jet := func(dir, emitter Vec2, offset float32) {
		target, hit, _ := w.traceNearest(b, emitter.Add(dir.Mul(offset)), dir.Mul(-ramJetLength))
		if target != nil {
			amount := dt * ramJetDamage * (1 - hit.Sub(emitter).Len()/ramJetLength)
			w.damage(target, damage{amount: amount, hit: hit, by: b.tank.player})
		}
	}
	jet(p.Dir, p.Pos.Sub(p.Dir.Mul(20)), 0)
	for _, side := range [2]float32{-1, 1} {
		a := p.Dir.Rotate(Direction(side * 0.15))
		jet(a, p.Pos.Sub(a.Mul(15)).Add(a.Perp().Mul(-side*17)), 2)
	}
}

func (w *World) burnAround(p *Pickup, dt float32) {
	g := p.weapon
	for g.burn += dt; g.burn > 0; g.burn -= 0.01 {
		var owner *Player
		if p.tank != nil {
			owner = p.tank.tank.player
		}
		spark := w.launch(KindFireSpark, p.Pos.Add(w.randomVec(33)), Vec2{0, -20}, p.tank, owner, true)
		spark.life = 0.3
		spark.step(w, g.burn)
	}
}
