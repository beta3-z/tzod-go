package sim

type EventType uint8

const (
	EventShoot EventType = iota + 1
	EventLaunch
	EventHit
	EventExplosion
	EventDamage
	EventShieldHit
	EventShieldExpiring
	EventPickup
	EventItemBack
	EventItemGone
	EventSpawn
	EventScore
	EventKill
	EventShock
	EventImpact
	EventTurretState
	EventReload
)

type Event struct {
	Type  EventType
	Kind  Kind
	Flag  bool
	ID    uint32
	Pos   Vec2
	Dir   Vec2
	Value float32

	Player uint32
	Body   uint32
	Shot   uint32
	Serial uint32
}

func (e Event) OfShooter() bool {
	return e.Type == EventShoot || e.Type == EventLaunch || e.Type == EventReload
}

func (w *World) emit(e Event) { w.events = append(w.events, e) }

func (w *World) TakeEvents() []Event {
	e := w.events
	w.events = nil
	return e
}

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
