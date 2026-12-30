package sim

import (
	"math"
	"slices"
)

const (
	damageRocket     = 50
	damageBullet     = 4
	damagePlasma     = 30
	damageTankBullet = 60
	damageBFG        = 60
	damageFire       = 4.2
	damageFireHit    = 1.2
	damageACBullet   = 15
	damageGauss      = 60
	damageGaussFade  = 15
	damageDiskMax    = 28
	damageDiskFade   = 3

	rocketHoming     = 600
	rocketHomingTime = 4
	bfgHoming        = 500
	bfgTargetSpeed   = 500
	bfgRadius        = 200
	sparkTrail       = 4.5
)

// Distance between trail particles. The value only matters for sparks, but
// every projectile takes one random number for it, as in the original.
var trailDensity = map[Kind]float32{
	KindRocket: 1.5, KindBullet: 5, KindTankBullet: 5, KindPlasmaClod: 4, KindBFGCore: 2.5,
	KindFireSpark: sparkTrail, KindACBullet: 5, KindGaussRay: 16, KindDisk: 5,
}

// damage is a hit to a body.
type damage struct {
	amount float32
	hit    Vec2
	by     *Player
}

// Projectile flies until it hits something.
type Projectile struct {
	ID      uint32
	Kind    Kind
	Pos     Vec2
	Dir     Vec2
	Speed   float32
	Boosted bool

	owner  *Player
	ignore *Body  // the shooter, until the first hit
	target *Body  // rocket, BFG
	serial uint32 // number of the projectile of the player
	start  Vec2   // where the projectile appeared

	age, life     float32
	trail         float32
	bounces       int     // disk: how many are left
	turns         int     // disk: how many there were
	power         float32 // gauss
	heal, setFire bool    // fire

	dead bool
}

func (p *Projectile) gone() bool { return p.dead }

// OwnerID returns the player who fired the projectile, or zero for a turret.
func (p *Projectile) OwnerID() uint32 {
	if p.owner == nil {
		return 0
	}
	return p.owner.ID
}

// Serial returns the number of the projectile of its player, or zero.
func (p *Projectile) Serial() uint32 { return p.serial }

// Aux returns the state that only some kinds of projectiles have: the bounces
// of a disk, the power of a gauss ray, the remaining life of a fire spark, or
// the player whose tank a rocket or a BFG core follows.
func (p *Projectile) Aux() float32 {
	switch p.Kind {
	case KindDisk:
		return float32(p.bounces + diskTurns*p.turns)
	case KindGaussRay:
		return p.power
	case KindFireSpark:
		return max(0, p.life-p.age)
	case KindRocket, KindBFGCore:
		if p.target != nil {
			return float32(p.target.Player().ID)
		}
	}
	return 0
}

// setAux restores what Aux has returned.
func (p *Projectile) setAux(w *World, x float32) {
	switch p.Kind {
	case KindDisk:
		p.bounces, p.turns = int(x)%diskTurns, int(x)/diskTurns
	case KindGaussRay:
		p.power = x
	case KindFireSpark:
		p.life = x
	case KindRocket, KindBFGCore:
		for _, b := range w.tanks {
			if x != 0 && float32(b.Player().ID) == x {
				p.target = b
			}
		}
	}
}

const (
	diskTurns = 32 // more than the bounces that a disk may have left

	// Serials of shards have this bit. The rest tells which disk it was, how
	// many times it had turned and which of the shards it is. The server and
	// the client get the same number without counting shards.
	shardBit   = 1 << 30
	serialMask = shardBit - 1
)

func shardSerial(disk uint32, turn, shard int) uint32 {
	return shardBit | (disk<<8|uint32(turn&15)<<4|uint32(shard&15))&serialMask
}

func ShotID(serial uint32) uint32 { return localShot | serial }

func (w *World) launch(kind Kind, pos, velocity Vec2, shooter *Body, owner *Player, boosted bool) *Projectile {
	var serial uint32
	if shooter != nil && shooter.tank != nil {
		player := shooter.tank.player
		player.projSerial = (player.projSerial + 1) & serialMask
		serial = player.projSerial
	}
	return w.launchNumbered(serial, kind, pos, velocity, shooter, owner, boosted)
}

func (w *World) launchNumbered(serial uint32, kind Kind, pos, velocity Vec2, shooter *Body, owner *Player, boosted bool) *Projectile {
	p := &Projectile{
		ID: w.newID(), Kind: kind, Pos: pos, Dir: velocity.Norm(), Speed: velocity.Len(), start: pos,
		Boosted: boosted, owner: owner, ignore: shooter, serial: serial, life: 1, power: damageGauss,
	}
	if w.ghost && serial != 0 {
		p.ID = ShotID(serial)
	}
	w.projectiles = append(w.projectiles, p)
	if !w.ghost {
		w.actors = append(w.actors, p)
	}
	p.trail = w.randomFloat(trailDensity[kind])
	if kind == KindBFGCore {
		p.target = w.findBFGTarget(p)
	}
	if kind != KindFireSpark { // there are too many of them, snapshots are enough
		w.emit(Event{Type: EventLaunch, Kind: kind, Flag: boosted, ID: p.ID, Ref: p.OwnerID(), Pos: pos, Dir: velocity, Serial: serial})
	}
	return p
}

func (p *Projectile) step(w *World, dt float32) {
	switch p.Kind {
	case KindRocket:
		p.age += dt
		if p.target != nil && (p.target.dead || p.age > rocketHomingTime) {
			p.target = nil
		}
		if p.target != nil {
			p.homeIn(w, rocketHoming, dt)
		}
	case KindBFGCore:
		w.stepBFG(p, dt)
	case KindFireSpark:
		w.burnNear(p, dt)
		p.age += dt
		if p.age > p.life {
			p.dead = true
			return
		}
	}
	w.fly(p, dt)
}

func (p *Projectile) homeIn(w *World, factor, dt float32) {
	at, _ := w.outstrip(p.Pos, p.Speed, p.target.Pos, p.target.dyn.lv)
	v := at.Sub(p.Pos).Sub(p.Dir)
	v = v.Sub(p.Dir.Mul(p.Dir.Dot(v)))
	if l := v.Len(); l > 0 {
		p.Dir = p.Dir.Add(v.Mul(factor / (l * p.Speed) * dt)).Norm()
	}
}

func (w *World) fly(p *Projectile, dt float32) {
	way := p.Dir.Mul(p.Speed * dt)
	for _, c := range w.traceAll(p.Pos, way) {
		if c.body == p.ignore || c.body.dead {
			continue
		}
		p.ignore = nil
		hit := p.Pos.Add(way.Mul(c.enter + 0.5))
		part := float32(1) // of the body that was passed in this step
		if depth := c.exit - c.enter; depth > epsilon {
			part = (min(0.5, c.exit) - max(-0.5, c.enter)) / depth
		}
		if w.strike(p, c.body, hit, c.normal, part) {
			return
		}
	}
	w.moveProjectile(p, p.Pos.Add(way))
	if !w.contains(p.Pos) {
		p.dead = true
	}
}

func (w *World) moveProjectile(p *Projectile, pos Vec2) {
	if p.Kind == KindFireSpark {
		length := pos.Sub(p.Pos).Len()
		for ; p.trail < length; p.trail += sparkTrail {
			p.Dir = p.Dir.Add(p.Dir.Perp().Mul(w.randomFloat(2*spreadSpark) - spreadSpark)).Norm() // random walk
		}
		p.trail -= length
	}
	p.Pos = pos
}

// strike handles a hit. It returns false if the projectile goes on.
func (w *World) strike(p *Projectile, b *Body, hit, normal Vec2, part float32) bool {
	e := Event{Type: EventHit, Kind: p.Kind, Flag: p.Boosted, ID: p.ID, Ref: b.ID, Pos: hit, Dir: normal}
	d := damage{hit: hit, by: p.owner}
	p.dead = true
	if w.ghost { // prediction needs the path, but no damage and no events
		switch p.Kind {
		case KindGaussRay:
			if p.Boosted {
				part /= 4
			}
			p.power -= part * damageGaussFade
			if p.dead = p.power <= 0; p.dead {
				p.Pos = hit
			}
			return p.dead
		case KindDisk:
			w.turnDisk(p, hit, normal)
		case KindFireSpark:
			w.bounceSparkGhost(p, b, hit, normal)
		default:
			p.Pos = hit // the trail ends here
		}
		return true
	}
	switch p.Kind {
	case KindRocket:
		w.emit(e)
		w.explode(KindExplosionStandard, hit.Add(normal), p.owner, damageRocket)
		w.hitBody(b, d, p.Dir.Mul(15))
	case KindBullet:
		w.emit(e)
		d.amount = damageBullet
		if p.Boosted {
			d.amount *= 2
		}
		w.hitBody(b, d, p.Dir.Mul(5))
	case KindTankBullet:
		w.emit(e)
		if p.Boosted {
			w.explodeAfter(0.05, KindExplosionBig, w.clamp(hit.Add(normal)), p.owner, 0)
		}
		d.amount = damageTankBullet
		w.hitBody(b, d, p.Dir.Mul(100))
	case KindPlasmaClod:
		w.emit(e)
		if p.Boosted {
			w.burnBody(b, p.owner, 15, 2)
		}
		d.amount = damagePlasma
		w.hitBody(b, d, Vec2{})
	case KindBFGCore:
		w.emit(e)
		d.amount = damageBFG
		w.hitBody(b, d, Vec2{})
	case KindACBullet:
		w.emit(e)
		d.amount = damageACBullet
		w.hitBody(b, d, p.Dir.Mul(20))
	case KindGaussRay:
		p.dead = false
		d.amount = p.power * part
		push := p.Dir.Mul(p.power / damageGauss * 100)
		if p.Boosted {
			part /= 4
		}
		p.power -= part * damageGaussFade
		p.dead = p.power <= 0
		if !p.dead {
			e.Value = 1
		}
		w.emit(e)
		w.hitBody(b, d, push)
		return p.dead
	case KindDisk:
		w.bounceDisk(p, b, d, e)
	case KindFireSpark:
		w.bounceSpark(p, b, d, normal)
	}
	return true
}

// turnDisk sends a disk back from a body. Some hits break off shards, the last
// one breaks the disk itself.
func (w *World) turnDisk(p *Projectile, hit, normal Vec2) {
	p.Dir = p.Dir.Sub(normal.Mul(2 * p.Dir.Dot(normal)))
	p.Pos = hit.Add(normal)

	last := p.bounces == 0
	shards, angle := 0, float32(0)
	switch {
	case last:
		shards, angle = 14, math.Pi/3
	case p.Boosted:
		shards, angle = 11, math.Pi/4
	}
	from := normal.Angle() - angle
	for i := range shards {
		dir := Direction(from + w.randomFloat(2*angle))
		var serial uint32
		if p.serial != 0 {
			serial = shardSerial(p.serial, p.turns, i)
		}
		w.launchNumbered(serial, KindBullet, p.Pos, dir.Mul(w.randomFloat(2000)+3000), nil, p.owner, p.Boosted)
	}
	if !last {
		p.bounces--
		p.turns++
		p.dead = false
	}
}

func (w *World) bounceSparkGhost(p *Projectile, b *Body, hit, normal Vec2) {
	along := normal.Perp()
	if p.Dir.Dot(along) < w.randomFloat(0.6)-0.3 {
		along = along.Neg()
	}
	up := 0.5 - 0.6*w.randomFloat(p.Dir.Dot(normal))
	for range 4 {
		up *= up
	}
	p.Dir = along.Add(normal.Mul(up)).Norm()
	p.Speed *= 0.9 / (1 + up*4)
	p.dead = false

	next, _, _ := w.traceNearest(b, hit, normal)
	switch {
	case next == nil:
		w.moveProjectile(p, hit.Add(normal))
	case next.Player() != p.owner:
		p.dead = true
	}
}

func (w *World) hitBody(b *Body, d damage, impulse Vec2) {
	b.applyImpulse(impulse, d.hit)
	if d.amount >= 0 {
		w.damage(b, d)
	} else {
		b.Health = min(b.Health-d.amount, b.HealthMax)
	}
}

func (w *World) bounceDisk(p *Projectile, b *Body, d damage, e Event) {
	normal := e.Dir
	d.amount = float32(p.bounces+1) * damageDiskFade
	if p.Boosted && p.owner == b.Player() {
		d.amount /= 3
	}
	last := p.bounces == 0
	if !last {
		e.Value = 1
	}
	w.emit(e)
	w.hitBody(b, d, p.Dir.Mul(d.amount/damageDiskMax*20))
	w.turnDisk(p, d.hit, normal)
}

func (w *World) bounceSpark(p *Projectile, b *Body, d damage, normal Vec2) {
	along := normal.Perp()
	if p.Dir.Dot(along) < w.randomFloat(0.6)-0.3 {
		along = along.Neg()
	}
	up := 0.5 - 0.6*w.randomFloat(p.Dir.Dot(normal))
	for range 4 {
		up *= up
	}
	p.Dir = along.Add(normal.Mul(up)).Norm()
	p.Speed *= 0.9 / (1 + up*4)

	stranger := b.Player() != p.owner
	if p.Boosted && stranger && w.random()&1 != 0 && p.setFire {
		w.burnBody(b, p.owner, 10, 3)
	}
	d.amount = damageFireHit
	if p.Boosted && stranger {
		d.amount = 0
		if p.heal {
			d.amount = -damageFireHit
		}
	}
	w.hitBody(b, d, Vec2{})

	p.dead = false
	next, _, _ := w.traceNearest(b, d.hit, normal)
	switch {
	case next == nil:
		w.moveProjectile(p, d.hit.Add(normal))
	case next.Player() != p.owner:
		w.hitBody(next, d, Vec2{})
		p.dead = true
	}
}

// burnNear damages everything around a spark.
func (w *World) burnNear(p *Projectile, dt float32) {
	reach := (p.age + 0.2) * 50 * 1.5
	for _, cell := range w.cellsAround(p.Pos) {
		if len(w.cells[cell]) == 0 {
			continue
		}
		w.nearby = append(w.nearby[:0], w.cells[cell]...)
		for _, b := range slices.Backward(w.nearby) {
			if b.dead {
				continue
			}
			away := p.Pos.Sub(b.Pos)
			amount := (1 - away.Len()/reach) * damageFire * dt
			if amount <= 0 {
				continue
			}
			if p.Boosted && p.owner == b.Player() {
				if p.heal {
					b.Health = min(b.Health+amount, b.HealthMax)
				}
				continue
			}
			from := away.Norm().Add(w.randomVec(1))
			w.damage(b, damage{amount, b.Pos.Add(from), p.owner})
		}
	}
}

func (w *World) stepBFG(p *Projectile, dt float32) {
	if t := w.findBFGTarget(p); t != nil {
		p.target = t
	}
	for _, b := range slices.Backward(slices.Clone(w.tanks)) {
		if b.dead || p.Boosted && p.owner == b.Player() {
			continue
		}
		delta := p.Pos.Sub(b.Pos)
		amount := (1 - delta.Len()/bfgRadius) * (b.dyn.lv.Len()/speedBFG*10 + 0.5)
		if amount > 0 {
			from := delta.Norm().Add(w.randomVec(1))
			w.damage(b, damage{amount * damageBFG * dt, b.Pos.Add(from), p.owner})
		}
	}
	if p.target != nil && p.target.dead {
		p.target = nil
	}
	if p.target != nil {
		factor := 3 * p.target.dyn.lv.Len() / bfgTargetSpeed
		if p.Boosted {
			factor++
		}
		p.homeIn(w, factor*bfgHoming, dt)
	}
}

func (w *World) findBFGTarget(p *Projectile) *Body {
	return w.aimedTank(p, 0.87, func(b *Body) (Vec2, bool) { return b.Pos, true })
}

// lockRocket makes a rocket follow a tank that is right ahead.
func (w *World) lockRocket(p *Projectile) {
	p.target = w.aimedTank(p, 0.94, func(b *Body) (Vec2, bool) {
		return w.outstrip(p.Pos, p.Speed, b.Pos, b.dyn.lv)
	})
}

// aimedTank returns the visible tank closest to the course of a projectile.
func (w *World) aimedTank(p *Projectile, minCos float32, where func(*Body) (Vec2, bool)) *Body {
	var best *Body
	for _, b := range slices.Backward(w.tanks) {
		if b.dead || b.Player() == p.owner {
			continue
		}
		if seen, _, _ := w.traceNearest(p.ignore, p.Pos, b.Pos.Sub(p.Pos)); seen != b {
			continue
		}
		if at, ok := where(b); ok {
			a := at.Sub(p.Pos)
			if c := a.Dot(p.Dir) / a.Len(); c > minCos {
				best, minCos = b, c
			}
		}
	}
	return best
}

// burn hurts a body for some time.
type burn struct {
	victim *Body
	by     *Player
	rate   float32 // per second
	left   float32
}

func (w *World) burnBody(b *Body, by *Player, rate, seconds float32) {
	if w.ghost {
		return
	}
	w.actors = append(w.actors, &burn{b, by, rate, seconds})
}

func (f *burn) gone() bool { return f.left <= 0 || f.victim.dead }

func (f *burn) step(w *World, dt float32) {
	if f.gone() {
		return
	}
	f.left -= dt
	if f.left < 0 {
		dt += f.left
	}
	w.damage(f.victim, damage{dt * f.rate, f.victim.Pos, f.by})
}
