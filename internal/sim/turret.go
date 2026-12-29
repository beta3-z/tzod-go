package sim

import (
	"math"
	"slices"
)

type turretState uint8

const (
	turretAttacking turretState = iota
	turretWaiting
	turretHidden
	turretWakingUp
	turretWakingDown
	turretReturning // turns back before hiding
)

const (
	turretSight       = 500
	rocketTurretDelay = 0.9
	cannonTurretDelay = 0.4
)

type turret struct {
	gun     rotator
	home    float32 // initial direction
	team    int
	sight   float32
	state   turretState
	target  *Body
	firing  bool
	loading float32
	shots   int

	// Turrets that hide in a bunker.
	bunker   bool
	accuracy float32
	wait     float32
	waitMax  float32
	open     float32
	openTime float32
}

func newTurret(kind Kind, pos Vec2, dir float32) *Body {
	b := newBody(kind, pos)
	dir = normalAngle(dir)
	t := &turret{home: dir, sight: turretSight, state: turretWaiting}
	switch kind {
	case KindTurretMinigun:
		t.gun = newRotator(dir, 6, 21, 36)
		t.accuracy, t.waitMax, t.openTime = 0.5, 1, 0.5
	case KindTurretGauss:
		t.gun = newRotator(dir, 10, 30, 60)
		t.accuracy, t.waitMax, t.openTime = 0.03, 0.1, 0.45
	default:
		t.gun = newRotator(dir, 2, 5, 10)
	}
	if t.waitMax > 0 {
		t.bunker, t.state, t.wait = true, turretHidden, 1
		b.Dir = Direction(dir)
	}
	b.turret = t
	return b
}

// Turret returns the state of a turret to show: the direction of the gun, how
// much it is open from 0 to 1, and whether it is firing.
func (b *Body) Turret() (angle, open float32, firing bool) {
	t := b.turret
	if t == nil {
		return 0, 0, false
	}
	open = 1
	if t.bunker {
		open = t.open / t.openTime
	}
	return t.gun.angle, open, t.firing
}

// Team returns the team of a tank or a turret, 0 is nobody's.
func (b *Body) Team() int {
	switch {
	case b.turret != nil:
		return b.turret.team
	case b.tank != nil:
		return b.tank.player.Team
	}
	return 0
}

// lookout lets idle turrets search for targets in turn, one per check.
type lookout struct {
	members []*Body
	active  int
}

func (l *lookout) add(b *Body) {
	l.members = append(l.members, b)
	if len(l.members) == 1 {
		l.active = 0
	}
}

func (l *lookout) remove(b *Body) {
	i := slices.Index(l.members, b)
	if i < 0 {
		return
	}
	l.members = slices.Delete(l.members, i, i+1)
	if i < l.active {
		l.active--
	}
	if l.active >= len(l.members) {
		l.active = 0
	}
}

func (l *lookout) take(b *Body) bool {
	if l.members[l.active] != b {
		return false
	}
	l.active = (l.active + 1) % len(l.members)
	return true
}

func (w *World) stepTurret(b *Body, dt float32) {
	t := b.turret
	t.gun.step(dt)
	t.firing = w.thinkTurret(b, dt)

	switch b.Kind {
	case KindTurretRocket, KindTurretCannon:
		if t.firing && t.loading <= 0 {
			w.turretShoot(b)
			t.loading = rocketTurretDelay
			if b.Kind == KindTurretCannon {
				t.loading = cannonTurretDelay
			}
		}
		t.loading -= dt
	case KindTurretMinigun:
		if t.firing {
			for t.loading += dt; t.loading > 0; t.loading -= 0.04 {
				w.turretShoot(b)
			}
		}
	case KindTurretGauss:
		if t.firing {
			if t.shots == 0 {
				t.loading = 0
			}
			if t.loading >= float32(t.shots)*0.2 {
				w.turretShoot(b)
				if t.shots++; t.shots == 2 {
					w.loseTarget(b)
					w.closeTurret(b)
				}
			}
		}
		t.loading += dt
	}
}

func (w *World) turretShoot(b *Body) {
	t := b.turret
	a := Direction(t.gun.angle)
	w.emit(Event{Type: EventShoot, Kind: b.Kind, ID: b.ID, Pos: b.Pos, Dir: a})
	switch b.Kind {
	case KindTurretRocket:
		w.lockRocket(w.launch(KindRocket, b.Pos.Add(a.Mul(25)), a.Mul(speedRocket), b, nil, true))
	case KindTurretCannon:
		w.launch(KindTankBullet, b.Pos.Add(a.Mul(31.9)), a.Mul(speedTankBullet).Add(w.randomVec(40)), b, nil, false)
	case KindTurretMinigun:
		dir := Direction(t.gun.angle + w.randomFloat(0.1) - 0.05)
		w.launch(KindBullet, b.Pos.Add(a.Mul(31.9)), dir.Mul(speedBullet), b, nil, false)
	case KindTurretGauss:
		dy := float32(7)
		if t.shots == 0 {
			dy = -7
		}
		from := Vec2{b.Pos.X + a.X*20 - dy*a.Y, b.Pos.Y + a.Y*20 + dy*a.X}
		w.launch(KindGaussRay, from, a.Mul(speedGauss), b, nil, false)
	}
}

var turretProjectileSpeed = map[Kind]float32{
	KindTurretRocket: speedRocket, KindTurretCannon: speedTankBullet,
	KindTurretMinigun: speedBullet, KindTurretGauss: speedGauss,
}

// thinkTurret changes the state and returns whether to fire.
func (w *World) thinkTurret(b *Body, dt float32) bool {
	t := b.turret
	switch t.state {
	case turretAttacking:
		fire := false
		if t.target != nil && !t.target.dead && w.sees(b, t.target) {
			at, _ := w.outstrip(b.Pos, turretProjectileSpeed[b.Kind], t.target.Pos, t.target.dyn.lv)
			angle := at.Sub(b.Pos).Angle()
			t.gun.rotateTo(angle)
			diff := abs(angle - t.gun.angle)
			diff = min(diff, twoPi-diff)
			if t.bunker {
				fire = diff <= t.accuracy
			} else {
				fire = diff < math.Pi/36
			}
		} else {
			w.loseTarget(b)
		}
		if t.bunker {
			t.wait = w.randomFloat(t.waitMax)
		}
		return fire

	case turretWaiting:
		if t.bunker {
			t.wait -= dt
			if t.wait <= 0 {
				t.wait = w.randomFloat(t.waitMax)
				w.closeTurret(b)
				return false
			}
		} else if !w.lookout.take(b) {
			return false
		}
		if target := w.findTarget(b); target != nil {
			w.lookout.remove(b)
			t.target, t.state = target, turretAttacking
			w.emit(Event{Type: EventTurretState, Kind: b.Kind, ID: b.ID, Pos: b.Pos, Flag: true, Value: 1})
		}

	case turretHidden:
		if w.lookout.take(b) && w.findTarget(b) != nil {
			w.lookout.remove(b)
			t.state = turretWakingUp
			w.emit(Event{Type: EventTurretState, Kind: b.Kind, ID: b.ID, Pos: b.Pos, Flag: true})
		}

	case turretWakingUp:
		t.open += dt
		if t.open >= t.openTime {
			t.open, t.state = t.openTime, turretWaiting
			w.lookout.add(b)
		}

	case turretWakingDown:
		t.open -= dt
		if t.open <= 0 {
			t.open, t.state = 0, turretHidden
			w.lookout.add(b)
		}

	case turretReturning:
		if t.home != t.gun.angle || t.gun.state != rotatorStopped {
			t.gun.rotateTo(t.home)
		} else {
			t.state = turretWakingDown
			w.emit(Event{Type: EventTurretState, Kind: b.Kind, ID: b.ID, Pos: b.Pos})
		}
	}
	return false
}

func (w *World) loseTarget(b *Body) {
	t := b.turret
	w.lookout.add(b)
	t.target, t.state = nil, turretWaiting
	if b.Kind == KindTurretGauss {
		t.shots, t.loading = 0, 0
	}
}

func (w *World) closeTurret(b *Body) {
	b.turret.state = turretReturning
	w.lookout.remove(b)
}

func (w *World) sees(b, target *Body) bool {
	seen, _, _ := w.traceNearest(b, b.Pos, target.Pos.Sub(b.Pos))
	return seen == target
}

// findTarget returns the nearest visible tank of another team.
func (w *World) findTarget(b *Body) *Body {
	t := b.turret
	var best *Body
	nearest := t.sight * t.sight
	for _, tank := range slices.Backward(w.tanks) {
		if tank.dead || t.team != 0 && tank.Team() == t.team {
			continue
		}
		if d := b.Pos.Sub(tank.Pos).Sqr(); d < nearest && w.sees(b, tank) {
			best, nearest = tank, d
		}
	}
	return best
}
