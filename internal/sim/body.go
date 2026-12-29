package sim

// Kind is the type of an object.
type Kind uint8

// The values are a part of the network protocol.
const (
	KindBrick Kind = iota + 1
	KindConcrete
	KindWater
	KindCrate
	KindTank
	KindUserObject
	KindTurretRocket
	KindTurretCannon
	KindTurretMinigun
	KindTurretGauss
)

const (
	KindHealth Kind = iota + 32
	KindMine
	KindShield
	KindShock
	KindBooster
	KindRockets
	KindAutoCannon
	KindCannon
	KindPlasma
	KindGauss
	KindRam
	KindBFG
	KindRipper
	KindMinigun
	KindZippo
)

const (
	KindRocket Kind = iota + 64
	KindBullet
	KindTankBullet
	KindPlasmaClod
	KindBFGCore
	KindFireSpark
	KindACBullet
	KindGaussRay
	KindDisk
	KindExplosionBig
	KindExplosionStandard
)

// KindTrigger is an area that runs scripts, KindPlayer is a participant.
const (
	KindTrigger Kind = iota + 96
	KindPlayer
	KindSpawnPoint
)

// Names of classes in map files and scripts.
var kindNames = map[string]Kind{
	"wall_brick": KindBrick, "wall_concrete": KindConcrete, "water": KindWater,
	"crate": KindCrate, "tank": KindTank, "user_object": KindUserObject,
	"turret_rocket": KindTurretRocket, "turret_cannon": KindTurretCannon,
	"turret_minigun": KindTurretMinigun, "turret_gauss": KindTurretGauss,
	"pu_health": KindHealth, "pu_mine": KindMine, "pu_shield": KindShield,
	"pu_shock": KindShock, "pu_booster": KindBooster,
	"weap_rockets": KindRockets, "weap_autocannon": KindAutoCannon, "weap_cannon": KindCannon,
	"weap_plazma": KindPlasma, "weap_gauss": KindGauss, "weap_ram": KindRam, "weap_bfg": KindBFG,
	"weap_ripper": KindRipper, "weap_minigun": KindMinigun, "weap_zippo": KindZippo,
	"trigger": KindTrigger, "player": KindPlayer, "respawn_point": KindSpawnPoint,
}

var classNames = func() map[Kind]string {
	m := map[Kind]string{}
	for name, k := range kindNames {
		m[k] = name
	}
	return m
}()

// KindByClass returns the kind for a class name from a map file, or 0.
func KindByClass(name string) Kind { return kindNames[name] }

// Class returns the class name used in map files, or "".
func (k Kind) Class() string { return classNames[k] }

// Classes returns all class names known to scripts.
func Classes() []string {
	var names []string
	for name := range kindNames {
		names = append(names, name)
	}
	return names
}

// IsTurret reports whether the kind is one of the turrets.
func (k Kind) IsTurret() bool { return k >= KindTurretRocket && k <= KindTurretGauss }

// IsWeapon reports whether the kind is one of the weapons.
func (k Kind) IsWeapon() bool { return k >= KindRockets && k <= KindZippo }

func (k Kind) isPickup() bool { return k >= KindHealth && k <= KindZippo }

// defaultHealth is used when the map does not say otherwise.
func (k Kind) defaultHealth() float32 {
	switch k {
	case KindWater:
		return 0
	case KindUserObject, KindTurretRocket:
		return 500
	case KindTurretCannon:
		return 600
	case KindTurretMinigun, KindTurretGauss:
		return 250
	case KindTank:
		return 100
	}
	return 50
}

// Obstacles for the path search. What is marked as breakable can be passed by
// a tank that has a weapon.
const (
	obstacleBreakable = 0x01
	obstacleWater     = 0x40
	obstacleConcrete  = 0x80
	obstacleEdge      = 0xff
)

func (k Kind) obstacle() uint8 {
	switch k {
	case KindTank:
		return 0
	case KindWater:
		return obstacleWater
	case KindConcrete:
		return obstacleConcrete
	}
	return obstacleBreakable
}

// Body is a solid rectangular object. Walls may have one corner cut off,
// which turns them into triangles.
type Body struct {
	ID   uint32
	Kind Kind
	Name string

	Pos       Vec2
	Dir       Vec2 // unit vector
	Health    float32
	HealthMax float32

	// Corner is the cut corner of a wall: 0 is none, 1-4 as in the map file.
	Corner int
	Style  int
	// Texture is the look of a user object.
	Texture string

	// Scripts to run.
	OnDestroy string
	OnDamage  string

	halfLength float32 // along Dir
	halfWidth  float32

	dyn    *dynamics // nil for static bodies
	tank   *tank     // nil for everything but tanks
	turret *turret   // nil for everything but turrets

	cell      int
	destroyed bool // out of health, will be removed now
	dead      bool // removed from the world
}

func newBody(kind Kind, pos Vec2) *Body {
	size := float32(BlockSize)
	if kind.IsTurret() || kind == KindUserObject {
		size *= 2
	}
	health := kind.defaultHealth()
	return &Body{
		Kind: kind, Pos: pos, Dir: Vec2{1, 0}, Health: health, HealthMax: health,
		halfLength: size / 2, halfWidth: size / 2,
	}
}

// Velocity returns the linear and angular velocity.
func (b *Body) Velocity() (linear Vec2, angular float32) {
	if b.dyn == nil {
		return Vec2{}, 0
	}
	return b.dyn.lv, b.dyn.av
}

// Player returns the player that drives this tank, or nil.
func (b *Body) Player() *Player {
	if b.tank == nil {
		return nil
	}
	return b.tank.player
}

func (b *Body) radius() float32 {
	return sqrt(b.halfWidth*b.halfWidth + b.halfLength*b.halfLength)
}

func (b *Body) gone() bool { return b.dead }

func (b *Body) step(w *World, dt float32) {
	switch {
	case b.tank != nil:
		w.stepTank(b, dt)
	case b.turret != nil:
		w.stepTurret(b, dt)
	default:
		w.moveBody(b, dt)
	}
}
