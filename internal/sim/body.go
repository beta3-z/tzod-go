package sim

type Kind uint8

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

const (
	KindTrigger Kind = iota + 96
	KindPlayer
	KindSpawnPoint
)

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

func KindByClass(name string) Kind { return kindNames[name] }

func (k Kind) Class() string { return classNames[k] }

func Classes() []string {
	var names []string
	for name := range kindNames {
		names = append(names, name)
	}
	return names
}

func (k Kind) IsTurret() bool { return k >= KindTurretRocket && k <= KindTurretGauss }

func (k Kind) IsWeapon() bool { return k >= KindRockets && k <= KindZippo }

func (k Kind) isPickup() bool { return k >= KindHealth && k <= KindZippo }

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

type Body struct {
	ID   uint32
	Kind Kind
	Name string

	Pos       Vec2
	Dir       Vec2
	Health    float32
	HealthMax float32

	Corner  int
	Style   int
	Texture string

	OnDestroy string
	OnDamage  string

	halfLength float32
	halfWidth  float32

	dyn    *dynamics
	tank   *tank
	turret *turret

	cell      int
	destroyed bool
	dead      bool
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

func (b *Body) Velocity() (linear Vec2, angular float32) {
	if b.dyn == nil {
		return Vec2{}, 0
	}
	return b.dyn.lv, b.dyn.av
}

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
