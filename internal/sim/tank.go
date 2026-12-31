package sim

type Control struct {
	Steering     Vec2
	Gas          float32
	WeaponAngle  float32
	RotateWeapon bool
	Attack       bool
	Pickup       bool
	Reload       bool
	Light        bool
}

func (c Control) sanitize() Control {
	if !c.Steering.finite() {
		c.Steering = Vec2{}
	}
	c.Steering.X = min(1, max(-1, c.Steering.X))
	c.Steering.Y = min(1, max(-1, c.Steering.Y))
	if c.Steering.Sqr() > 1 {
		c.Steering = c.Steering.Norm()
	}
	if !finite(c.Gas) {
		c.Gas = 0
	}
	c.Gas = min(1, max(-1, c.Gas))
	if !finite(c.WeaponAngle) {
		c.WeaponAngle, c.RotateWeapon = 0, false
	}
	return c
}

type tank struct {
	player      *Player
	control     Control
	enginePower float32
	rotatePower float32

	weapon    *Pickup
	shield    *Pickup
	shieldHit float64
	shocks    int

	shotSerial uint32
}

type tankClass struct {
	health                float32
	percussion, fragility float32
	length, width         float32
	mass, inertia         float32
	dryX, dryY, dryW      float32
	viscX, viscY, viscW   float32
	maxRotSpeed           float32
	maxSpeed              float32
}

const (
	DefaultTankClass = "default"
	HeavyTankClass   = "heavy"
)

var tankClasses = map[string]tankClass{
	DefaultTankClass: {
		health: 100, percussion: 1, fragility: 1,
		length: 37.5, width: 37,
		mass: 1, inertia: 700,
		dryX: 450, dryY: 5000, dryW: 28,
		viscX: 2, viscY: 2.5,
		maxRotSpeed: 3.4, maxSpeed: 200,
	},
	HeavyTankClass: {
		health: 600, percussion: 1.5, fragility: 0.8,
		length: 40, width: 40,
		mass: 2, inertia: 1000,
		dryX: 450, dryY: 5000, dryW: 27,
		viscX: 2, viscY: 2.5, viscW: 9,
		maxRotSpeed: 3.5, maxSpeed: 180,
	},
}

func GroundLoad(class string, weapon Kind) float32 {
	usual := tankClasses[DefaultTankClass]
	c, ok := tankClasses[class]
	if !ok {
		c = usual
	}
	if spec := weaponSpecs[weapon]; spec != nil {
		spec.adjust(&c)
	}
	return c.mass / usual.mass * usual.maxSpeed / c.maxSpeed
}

func newTank(p *Player, c tankClass, pos Vec2) *Body {
	b := newBody(KindTank, pos)
	b.dyn = &dynamics{}
	b.tank = &tank{player: p}
	b.setClass(&c)
	return b
}

func (b *Body) setClass(c *tankClass) {
	b.halfLength, b.halfWidth = c.length/2, c.width/2
	b.Health, b.HealthMax = c.health*b.Health/b.HealthMax, c.health
	d := b.dyn
	d.invMass, d.invInertia = 1/c.mass, 1/c.inertia
	d.dryX, d.dryY, d.dryW = c.dryX, c.dryY, c.dryW
	d.viscousX, d.viscousY, d.viscW = c.viscX, c.viscY, c.viscW
	d.percussion, d.fragility = c.percussion, c.fragility
	b.tank.enginePower = c.mass * c.maxSpeed * (c.viscX*c.maxSpeed + c.dryX)
	b.tank.rotatePower = c.inertia * c.maxRotSpeed * (c.viscW*c.maxRotSpeed + c.dryW)
}

func (b *Body) maxSpeed() float32 {
	d := b.dyn
	return max(0, (sqrt(d.dryX*d.dryX+d.viscousX*b.tank.enginePower*d.invMass*4)-d.dryX)/(d.viscousX*2))
}

func (w *World) stepTank(b *Body, dt float32) {
	w.takeItems(b)
	if b.dead {
		return
	}
	b.drive()
	w.moveBody(b, dt)
	if weapon := b.tank.weapon; weapon != nil {
		if b.tank.control.Reload {
			w.reloadEarly(weapon)
		}
		w.pull(weapon, b.tank.control.Attack)
	}
	if !b.dead && !w.contains(b.Pos) {
		w.destroy(b, b.tank.player)
	}
}

func (b *Body) drive() {
	d, t := b.dyn, b.tank

	if power := t.enginePower * abs(t.control.Gas); power > 1e-5 {
		speed := abs(b.Dir.Dot(d.lv))
		force := d.dryY / d.invMass
		if power < force*speed {
			force = power / speed
		}
		d.force = d.force.Add(b.Dir.Mul(force * sign(t.control.Gas)))
	}

	if power := t.rotatePower * t.control.Steering.Len(); power > 1e-5 {
		eventual := b.Dir.Rotate(Direction(d.spinup()))
		torque := d.dryW / d.invInertia * 2
		if power < torque*abs(d.av) {
			torque = power / abs(d.av)
		}
		d.torque += torque * sign(eventual.Cross(t.control.Steering))
	}
}
