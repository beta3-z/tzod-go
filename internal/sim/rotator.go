package sim

import "math"

const fullTurn = 2 * math.Pi

type rotatorState uint8

const (
	rotatorStopped rotatorState = iota
	rotatorBraking
	rotatorTurning
)

// rotator turns a gun to the target angle with limited speed and acceleration.
type rotator struct {
	angle    float32
	velocity float32
	target   float32
	state    rotatorState

	limit, accel, brake float32
}

func newRotator(angle, limit, accel, brake float32) rotator {
	return rotator{angle: angle, limit: limit, accel: accel, brake: brake}
}

func normalAngle(a float32) float32 {
	a = float32(math.Mod(float64(a), float64(float32(fullTurn))))
	if a < 0 {
		a += fullTurn
	}
	return a
}

func (r *rotator) rotateTo(angle float32) {
	angle = normalAngle(angle)
	if angle == r.angle && r.state == rotatorStopped {
		return
	}
	r.target, r.state = angle, rotatorTurning
}

func (r *rotator) stop() {
	if r.state != rotatorStopped {
		r.state = rotatorBraking
	}
}

func (r *rotator) step(dt float32) {
	switch r.state {
	case rotatorBraking:
		s := float32(-1)
		if r.velocity > 0 {
			s = 1
		}
		v := r.velocity - s*dt*r.brake
		if v*s < 0 {
			r.angle += s * r.velocity * r.velocity / (2 * r.brake)
			r.velocity, r.state = 0, rotatorStopped
		} else {
			r.angle += dt * (r.velocity - s*r.brake*dt*0.5)
			r.velocity = v
		}
	case rotatorTurning:
		r.turn(dt)
	}
	r.angle = normalAngle(r.angle)
}

func (r *rotator) turn(dt float32) {
	// Choose the shortest way.
	xt := r.target
	d0, d1, d2 := abs(r.angle-xt), abs(r.angle-(xt-fullTurn)), abs(r.angle-(xt+fullTurn))
	forward := xt > r.angle
	switch {
	case d1 < d2 && d1 < d0:
		xt, forward = xt-fullTurn, false
	case d2 < d1 && d2 < d0:
		xt, forward = xt+fullTurn, true
	}
	limit, accel, brake := -r.limit, -r.accel, r.brake
	if forward {
		limit, accel, brake = r.limit, r.accel, -r.brake
	}

	xc, vc := r.angle, r.velocity
	if xc == xt && vc == 0 {
		r.state = rotatorStopped
		return
	}
	if !(xt > xc && vc >= 0 || xt < xc && vc <= 0) {
		r.brakeThenTurn(dt, -brake) // wrong direction
		return
	}
	between := func(x float32) bool { return xc <= x && x <= xt || xc >= x && x >= xt }
	switch {
	case between((limit*limit-vc*vc)/(2*accel) - limit*limit/(2*brake) + xc):
		r.withCruise(dt, accel, brake, limit, xt)
	case between(xc - vc*vc/(2*brake)):
		r.withoutCruise(dt, accel, brake, xt)
	default:
		r.brakeThenTurn(dt, brake) // too late to stop at the target
	}
}

// withCruise accelerates, turns at the maximum speed, then slows down.
func (r *rotator) withCruise(t, ac, as, vl, xt float32) {
	xc, vc := r.angle, r.velocity
	dv := (vc - vl) * (vc - vl)
	if t <= (vl-vc)/ac {
		r.angle, r.velocity = ac*t*t*0.5+t*vc+xc, ac*t+vc
		return
	}
	if t <= (ac*vl*vl+as*(dv+2*ac*(xt-xc)))/(2*ac*as*vl) {
		r.angle, r.velocity = t*vl-dv/(2*ac)+xc, vl
		return
	}
	if t <= (as*(dv+2*ac*(-xc+xt))-ac*vl*vl)/(2*ac*as*vl) {
		k := dv - 2*ac*(t*vl+xc-xt)
		r.angle = (vl*vl/as + as*k*k/(ac*ac*vl*vl) + (-2*dv+4*ac*(t*vl+xc+xt))/ac) / 8
		r.velocity = (4*vl - 4*as*k/(ac*vl)) / 8
		return
	}
	r.angle, r.velocity, r.state = xt, 0, rotatorStopped
}

// withoutCruise accelerates and immediately slows down.
func (r *rotator) withoutCruise(t, ac, as, xt float32) {
	xc, vc := r.angle, r.velocity
	s := float32(-1)
	if ac-as > 0 && as < 0 {
		s = 1
	}
	k := 2*ac*(xc-xt) - vc*vc
	if t <= (-vc+s*sqrt(as*k/(ac-as)))/ac {
		r.angle, r.velocity = ac*t*t*0.5+t*vc+xc, ac*t+vc
		return
	}
	if t <= (-vc+s*sqrt((ac-as)*k/as))/ac {
		root := sqrt((ac - as) * as * k)
		r.angle = (ac*ac*as*t*t + 2*ac*as*t*vc - ac*vc*vc + 2*as*vc*vc +
			2*ac*ac*xc - 2*ac*as*xc + 2*(ac*t+vc)*root + 2*ac*as*xt) / (2 * ac * ac)
		r.velocity = (ac*as*t + as*vc + root) / ac
		return
	}
	r.angle, r.velocity, r.state = xt, 0, rotatorStopped
}

// brakeThenTurn stops first and then starts again from zero speed.
func (r *rotator) brakeThenTurn(t, as float32) {
	stop := -r.velocity / as
	if t <= stop {
		r.angle += as*t*t*0.5 + t*r.velocity
		r.velocity += as * t
		return
	}
	r.velocity = 0
	r.step(t - stop)
}
