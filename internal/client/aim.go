package client

import (
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"

	"tzod/internal/sim"
)

// aim is the crosshair, which is drawn instead of the mouse cursor. Shots go
// inside its circle at this distance.
type aim struct {
	weapon sim.Kind
	heat   float32 // of a minigun
	radius float32 // pixels
	img    *ebiten.Image
}

const smallest = 6 // pixels, or the circle of an accurate gun would vanish

// step follows the weapon of the player. The distance is from the tank to the
// mouse.
func (a *aim) step(own sim.BodyState, distance float32) {
	if own.Weapon != a.weapon {
		a.weapon, a.heat = own.Weapon, 0
	}
	if own.Flags&sim.FlagFiring != 0 {
		a.heat = own.Charge
	} else {
		// The server counts the heat only when the gun shoots.
		a.heat = max(0, a.heat-sim.Step/sim.MinigunCooling)
	}
	if own.Weapon == sim.KindMinigun {
		own.Charge = a.heat
	}
	side, stray := own.Spread(distance)
	a.radius += (max(smallest, side) + stray - a.radius) * 0.3
}

// draw is dim while there is nothing to shoot with. The scale is of the final
// screen, because the picture of the game has fewer pixels than some screens.
func (a *aim) draw(screen *ebiten.Image, x, y, scale float32, ready bool) {
	const line, edge = 1.5, 1
	light, dark := color.NRGBA{70, 240, 255, 255}, color.NRGBA{0, 0, 0, 150}
	if !ready {
		light.A, dark.A = 130, 70
	}
	radius := max(smallest, a.radius) * scale
	center := float32(math.Ceil(float64(radius + (line+edge)*scale + 1)))
	if size := int(2 * center); a.img == nil || a.img.Bounds().Dx() < size {
		a.img = ebiten.NewImage(size+64, size+64)
	}
	a.img.Clear()
	// The dark edge keeps it visible on light walls.
	vector.StrokeCircle(a.img, center, center, radius, (line+2*edge)*scale, dark, true)
	vector.FillCircle(a.img, center, center, (line+edge)*scale, dark, true)
	vector.StrokeCircle(a.img, center, center, radius, line*scale, light, true)
	vector.FillCircle(a.img, center, center, line*scale, light, true)

	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(float64(x-center), float64(y-center))
	screen.DrawImage(a.img, op)
}
