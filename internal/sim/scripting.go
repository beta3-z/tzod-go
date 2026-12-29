package sim

import (
	"errors"
	"fmt"
	"math"
)

// This file is the interface of the world for scripts. An object is one of
// *Body, *Pickup, *Trigger, *SpawnPoint and *Player.

// Property is a named value of an object. The value is a float64 or a string.
type Property struct {
	Name string
	Get  func() any
	Set  func(any) error
}

func number(name string, lo, hi float64, get func() float64, set func(float64)) Property {
	return Property{
		Name: name,
		Get:  func() any { return get() },
		Set: func(v any) error {
			x, ok := v.(float64)
			if !ok {
				return fmt.Errorf("property '%s' - expected number value", name)
			}
			if !(x >= lo && x <= hi) {
				return fmt.Errorf("property '%s' - value %g is out of range [%g, %g]", name, x, lo, hi)
			}
			set(x)
			return nil
		},
	}
}

func float(name string, lo, hi float64, p *float32) Property {
	return number(name, lo, hi, func() float64 { return float64(*p) }, func(x float64) { *p = float32(x) })
}

func integer(name string, lo, hi int, p *int) Property {
	return number(name, float64(lo), float64(hi), func() float64 { return float64(*p) }, func(x float64) { *p = int(x) })
}

func boolean(name string, p *bool) Property {
	get := func() float64 {
		if *p {
			return 1
		}
		return 0
	}
	return number(name, 0, 1, get, func(x float64) { *p = x != 0 })
}

func text(name string, p *string) Property {
	return Property{
		Name: name,
		Get:  func() any { return *p },
		Set: func(v any) error {
			s, ok := v.(string)
			if !ok {
				return fmt.Errorf("property '%s' - expected string value", name)
			}
			*p = s
			return nil
		},
	}
}

func angle(name string, get func() Vec2, set func(float32)) Property {
	return number(name, -fullTurn, fullTurn, func() float64 { return float64(get().Angle()) }, func(x float64) { set(float32(x)) })
}

func inverse(name string, p *float32) Property {
	get := func() float64 {
		if *p == 0 {
			return 0
		}
		return 1 / float64(*p)
	}
	return number(name, 0, 10000, get, func(x float64) {
		*p = 0
		if x > 0 {
			*p = float32(1 / x)
		}
	})
}

// Properties returns the properties of an object.
func (w *World) Properties(object any) []Property {
	const huge = 100000
	name := func(get func() string) Property {
		return Property{Name: "name", Get: func() any { return get() }, Set: func(v any) error {
			s, ok := v.(string)
			if !ok {
				return errors.New("property 'name' - expected string value")
			}
			if !w.SetName(object, s) {
				return fmt.Errorf("object with name \"%s\" already exists", s)
			}
			return nil
		}}
	}
	switch o := object.(type) {
	case *Body:
		list := []Property{
			name(func() string { return o.Name }),
			text("on_destroy", &o.OnDestroy), text("on_damage", &o.OnDamage),
			// The order matters: max_health limits health.
			number("max_health", 0, huge, func() float64 { return float64(o.HealthMax) }, func(x float64) {
				o.HealthMax = float32(x)
				o.Health = min(o.Health, o.HealthMax)
				w.changed(o)
			}),
			number("health", 0, huge, func() float64 { return float64(o.Health) }, func(x float64) {
				o.Health = min(float32(x), o.HealthMax)
				w.changed(o)
			}),
		}
		switch {
		case o.Kind == KindBrick || o.Kind == KindConcrete:
			list = append(list, number("corner", 0, 4, func() float64 { return float64(o.Corner) }, func(x float64) {
				w.field.remove(o, w.field.area(o))
				o.Corner = int(x)
				w.field.add(o)
				w.changed(o)
			}), integer("style", 0, 3, &o.Style))
		case o.Kind == KindUserObject:
			list = append(list, text("texture", &o.Texture))
		case o.turret != nil:
			t := o.turret
			list = append(list, integer("team", 0, MaxTeam, &t.team),
				number("sight", 0, 100, func() float64 { return float64(t.sight / BlockSize) }, func(x float64) { t.sight = float32(x) * BlockSize }),
				angle("dir", func() Vec2 { return Direction(t.home) }, func(a float32) {
					t.home = normalAngle(a)
					t.gun.angle = t.home
					if t.bunker {
						o.Dir = Direction(a)
					}
				}))
		}
		if d := o.dyn; d != nil {
			list = append(list, inverse("M", &d.invMass), inverse("I", &d.invInertia),
				float("percussion", 0, 10000, &d.percussion), float("fragility", 0, 10000, &d.fragility),
				float("Nx", 0, 10000, &d.dryX), float("Ny", 0, 10000, &d.dryY), float("Nw", 0, 10000, &d.dryW),
				angle("rotation", func() Vec2 { return o.Dir }, func(a float32) { o.Dir = Direction(a) }))
		}
		return list
	case *Pickup:
		list := []Property{
			name(func() string { return o.Name }),
			number("respawn_time", 0, 1e6, func() float64 { return math.Round(float64(o.respawnTime) * 1000) }, func(x float64) { o.respawnTime = float32(x / 1000) }),
			text("on_pickup", &o.OnPickup),
		}
		if o.weapon != nil {
			list = append(list, number("stay_time", 0, 1e6, func() float64 { return math.Round(float64(o.weapon.stay) * 1000) }, func(x float64) { o.weapon.stay = float32(x / 1000) }))
		}
		return list
	case *Trigger:
		return []Property{
			name(func() string { return o.Name }),
			boolean("active", &o.Active), integer("team", 0, MaxTeam, &o.Team),
			float("radius", 0, 100, &o.Radius), float("radius_delta", 0, 100, &o.RadiusDelta),
			boolean("only_visible", &o.OnlyVisible), boolean("only_human", &o.OnlyHuman),
			text("on_enter", &o.OnEnter), text("on_leave", &o.OnLeave),
		}
	case *SpawnPoint:
		return []Property{
			name(func() string { return o.Name }), integer("team", 0, MaxTeam, &o.Team),
			angle("dir", func() Vec2 { return o.Dir }, func(a float32) { o.Dir = Direction(a) }),
		}
	case *Player:
		return []Property{
			name(func() string { return o.Name }),
			integer("team", 0, MaxTeam, &o.Team), integer("score", math.MinInt32, math.MaxInt32, &o.Score),
			text("nick", &o.Nick), text("class", &o.Class), text("skin", &o.Skin), text("vehname", &o.TankName),
			text("on_die", &o.OnDie), text("on_respawn", &o.OnRespawn),
		}
	}
	return nil
}

func (w *World) changed(b *Body) {
	if b.dyn == nil && b.turret == nil {
		w.touch(b)
	}
}

// ClassOf returns the class name of an object, or "".
func ClassOf(object any) string {
	switch o := object.(type) {
	case *Body:
		return o.Kind.Class()
	case *Pickup:
		return o.Kind.Class()
	case *Trigger:
		return KindTrigger.Class()
	case *SpawnPoint:
		return KindSpawnPoint.Class()
	case *Player:
		return KindPlayer.Class()
	}
	return ""
}

// Alive reports whether the object is still in the world.
func Alive(object any) bool {
	switch o := object.(type) {
	case *Body:
		return !o.dead
	case *Pickup:
		return !o.dead
	case *Trigger:
		return !o.dead
	case *SpawnPoint:
		return !o.dead
	case *Player:
		return !o.left
	}
	return false
}

// Create adds an object of the given class.
func (w *World) Create(class string, pos Vec2) (any, error) {
	kind := kindNames[class]
	if !pos.finite() || max(abs(pos.X), abs(pos.Y)) > 1<<20 {
		return nil, errors.New("invalid position")
	}
	const maxObjects = 20000 // a script may go mad
	if len(w.bodies)+len(w.pickups)+len(w.triggers)+len(w.spawns) > maxObjects {
		return nil, errors.New("too many objects")
	}
	switch {
	case kind == KindTrigger:
		t := &Trigger{ID: w.newID(), Pos: pos, Radius: 1, Active: true, OnlyVisible: true}
		w.addTrigger(t)
		return t, nil
	case kind == KindSpawnPoint:
		s := &SpawnPoint{Pos: pos, Dir: Vec2{1, 0}}
		w.spawns = append(w.spawns, s)
		return s, nil
	case kind.isPickup():
		return w.addPickup(w.newPickup(w.newID(), kind, pos)), nil
	case kind.IsTurret():
		b := newTurret(kind, pos, 0)
		b.ID = w.newID()
		w.add(b)
		return b, nil
	case kind == KindBrick || kind == KindConcrete || kind == KindWater || kind == KindUserObject || kind == KindCrate:
		b := newBody(kind, pos)
		if kind == KindCrate {
			const mass = 5
			b.Health, b.HealthMax = 30, 30
			b.dyn = &dynamics{invMass: mass, invInertia: mass * 3.0 / (BlockSize * BlockSize / 2), percussion: 1, fragility: 1, dryX: 400, dryY: 400, dryW: 40}
		}
		b.ID = w.newID()
		w.add(b)
		w.changed(b)
		return b, nil
	}
	return nil, fmt.Errorf("unknown type '%s'", class)
}

// Kill removes an object. The tank of a player appears again.
func (w *World) Kill(object any) {
	switch o := object.(type) {
	case *Body:
		w.remove(o, false, nil)
	case *Pickup:
		w.killPickup(o)
	case *Trigger:
		o.dead = true
		w.forget(o.Name)
	case *SpawnPoint:
		o.dead = true
		w.forget(o.Name)
	case *Player:
		w.RemovePlayer(o)
	}
}

// Damage hurts a body on behalf of nobody.
func (w *World) Damage(b *Body, amount float32) {
	if finite(amount) {
		w.damage(b, damage{amount: amount, hit: b.Pos})
	}
}

// Position returns where an object is, if it has a place at all.
func Position(object any) (Vec2, bool) {
	switch o := object.(type) {
	case *Body:
		return o.Pos, true
	case *Pickup:
		return o.Pos, true
	case *Trigger:
		return o.Pos, true
	case *SpawnPoint:
		return o.Pos, true
	}
	return Vec2{}, false
}

// Move puts an object to another place.
func (w *World) Move(object any, pos Vec2) error {
	if !pos.finite() || max(abs(pos.X), abs(pos.Y)) > 1<<20 {
		return errors.New("invalid position")
	}
	switch o := object.(type) {
	case *Body:
		w.moveTo(o, pos)
		w.changed(o)
	case *Pickup:
		w.movePickup(o, pos)
	case *Trigger:
		o.Pos = pos
	case *SpawnPoint:
		o.Pos = pos
	default:
		return errors.New("incompatible object type")
	}
	return nil
}

// Equip gives an item to a tank.
func (w *World) Equip(tank *Body, p *Pickup) error {
	if tank.tank == nil {
		return errors.New("incompatible object type")
	}
	if p.attached {
		w.detach(p)
	}
	if !p.visible {
		return errors.New("the item is not here now")
	}
	w.attach(p, tank)
	return nil
}

// TankClass describes how a kind of tanks drives. See tankClasses for units.
type TankClass struct {
	Health                float32
	Percussion, Fragility float32
	Length, Width         float32
	Mass, Inertia         float32
	Dry, Viscous          [3]float32 // along, across, angular
	MaxSpeed, MaxRotSpeed float32
}

// SetClass adds or replaces a class of tanks in this world.
func (w *World) SetClass(name string, c TankClass) error {
	for _, x := range [...]float32{c.Health, c.Length, c.Width, c.Mass, c.Inertia, c.MaxSpeed, c.MaxRotSpeed} {
		if !(x > 0 && x < 1e6) {
			return fmt.Errorf("class '%s' has invalid values", name)
		}
	}
	for _, x := range [...]float32{c.Percussion, c.Fragility, c.Dry[0], c.Dry[1], c.Dry[2], c.Viscous[0], c.Viscous[1], c.Viscous[2]} {
		if !(x >= 0 && x < 1e6) {
			return fmt.Errorf("class '%s' has invalid values", name)
		}
	}
	if max(c.Length, c.Width) > cellSize/2 || c.Dry[0]+c.Viscous[0] == 0 || c.Dry[2]+c.Viscous[2] == 0 {
		return fmt.Errorf("class '%s' has invalid values", name)
	}
	w.classes[name] = tankClass{
		health: c.Health, percussion: c.Percussion, fragility: c.Fragility, length: c.Length, width: c.Width,
		mass: c.Mass, inertia: c.Inertia, dryX: c.Dry[0], dryY: c.Dry[1], dryW: c.Dry[2],
		viscX: c.Viscous[0], viscY: c.Viscous[1], viscW: c.Viscous[2], maxSpeed: c.MaxSpeed, maxRotSpeed: c.MaxRotSpeed,
	}
	return nil
}

// class returns the characteristics of tanks of a class.
func (w *World) class(name string) tankClass {
	if c, ok := w.classes[name]; ok {
		return c
	}
	if c, ok := tankClasses[name]; ok {
		return c
	}
	return tankClasses[DefaultTankClass]
}
