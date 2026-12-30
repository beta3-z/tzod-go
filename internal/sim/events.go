package sim

// EventType is the type of a momentary event. Events carry what the client
// needs to show effects; the state of the world never depends on them.
type EventType uint8

const (
	// EventShoot: tank or turret ID fired from Kind (a weapon or a turret).
	EventShoot EventType = iota + 1
	// EventLaunch: projectile ID of Kind appeared at Pos with velocity Dir.
	EventLaunch
	// EventHit: projectile ID of Kind hit body Ref at Pos, Dir is the normal.
	EventHit
	// EventExplosion: explosion of Kind at Pos.
	EventExplosion
	// EventDamage: body ID of Kind was hit at Pos, Value is the damage.
	EventDamage
	// EventShieldHit: the shield of tank ID took a hit from the direction Dir.
	EventShieldHit
	// EventShieldExpiring: the shield of tank ID is about to end.
	EventShieldExpiring
	// EventPickup: tank Ref took item ID of Kind at Pos.
	EventPickup
	// EventItemBack: item ID of Kind appeared at Pos again.
	EventItemBack
	// EventItemGone: item ID of Kind has ended or disappeared at Pos.
	EventItemGone
	// EventSpawn: tank ID of player Ref appeared at Pos.
	EventSpawn
	// EventScore: score Value to show at Pos, Flag tells it has grown.
	EventScore
	// EventKill: player Ref (0 is nobody) destroyed the tank of player ID.
	// Flag is set when they are in one team.
	EventKill
	// EventShock: a discharge from Pos to Dir.
	EventShock
	// EventImpact: bodies collided at Pos, Value is the impulse.
	EventImpact
	// EventTurretState: turret ID of Kind started (Flag) or stopped being ready.
	EventTurretState
)

// Event is something that has just happened.
type Event struct {
	Type  EventType
	Kind  Kind
	Flag  bool // the weapon, projectile or item is boosted, if not said otherwise
	ID    uint32
	Ref   uint32
	Pos   Vec2
	Dir   Vec2
	Value float32

	Serial uint32
}

func (w *World) emit(e Event) { w.events = append(w.events, e) }

// TakeEvents returns the events since the previous call.
func (w *World) TakeEvents() []Event {
	e := w.events
	w.events = nil
	return e
}

// Listener is notified about events that scripts can react to. It may change
// the world, so the simulation re-checks objects after every call.
type Listener interface {
	OnDamage(b *Body, by *Player)
	OnDestroy(b *Body, by *Player)
	OnPickup(p *Pickup, tank *Body)
	OnRespawn(p *Player)
	OnDie(p *Player)
	OnEnter(t *Trigger, tank *Body)
	OnLeave(t *Trigger)
}

type noListener struct{}

func (noListener) OnDamage(*Body, *Player)  {}
func (noListener) OnDestroy(*Body, *Player) {}
func (noListener) OnPickup(*Pickup, *Body)  {}
func (noListener) OnRespawn(*Player)        {}
func (noListener) OnDie(*Player)            {}
func (noListener) OnEnter(*Trigger, *Body)  {}
func (noListener) OnLeave(*Trigger)         {}
