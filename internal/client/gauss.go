package client

import "tzod/internal/sim"

const (
	gaussCoils  = 5
	gaussCells  = 4
	gaussReload = 1.3

	coilDelay = 0.03
	coilFlash = 0.16
	coilCool  = 1.05
	cellFill  = 0.08
)

var (
	coilSpark = tint{0.1, 0.55, 1, 0}
	coilHeat  = tint{0.95, 0.27, 0.02, 0}
)

func coilGlow(coil int, age float64) (spark, heat float32) {
	age -= float64(coil) * coilDelay
	if age < 0 {
		return 0, 0
	}
	left := func(length float64) float32 {
		rest := float32(max(0, 1-age/length))
		return rest * rest
	}
	spark = left(coilFlash)
	return spark, left(coilCool) * (1 - spark)
}

func emptyCell(cell int, age float64) float32 {
	full := gaussReload * float64(cell+1) / gaussCells
	return float32(max(0, min(1, (full-age)/cellFill)))
}

func (g *game) drawCoils(c *canvas, v *tankView, pos, dir sim.Vec2) {
	const name = "gauss_glow"
	if v == nil || v.shotBy != sim.KindGauss || !g.has(name) {
		return
	}
	age := g.clock - v.shotAt
	if age < 0 || age >= gaussReload {
		return
	}
	for coil := range gaussCoils {
		spark, heat := coilGlow(coil, age)
		if heat == 0 {
			continue
		}
		c.sprite(name, coil, tint{
			coilSpark.r*spark + coilHeat.r*heat, coilSpark.g*spark + coilHeat.g*heat, coilSpark.b*spark + coilHeat.b*heat, 0,
		}, pos, dir)
	}
	for cell := range gaussCells {
		if empty := emptyCell(cell, age); empty > 0 {
			c.sprite(name, gaussCoils+cell, fade(empty), pos, dir)
		}
	}
}
