package client

import (
	"testing"

	"tzod/internal/sim"
)

func TestGlowRunsAlongTheCoils(t *testing.T) {
	for coil := range gaussCoils {
		at := float64(coil) * coilDelay
		if _, heat := coilGlow(coil, at-0.001); heat != 0 {
			t.Errorf("coil %d glows before its turn", coil)
		}
		if spark, heat := coilGlow(coil, at); spark < 0.99 || heat > 0.01 {
			t.Errorf("coil %d does not flash in its turn", coil)
		}
		if spark, heat := coilGlow(coil, at+2*coilFlash); spark != 0 || heat < 0.3 {
			t.Errorf("coil %d is not hot after its flash: %v, %v", coil, spark, heat)
		}
		if _, heat := coilGlow(coil, gaussReload); heat != 0 {
			t.Errorf("coil %d is still hot at the next shot", coil)
		}
	}
}

func TestGaussFillsItsCells(t *testing.T) {
	filled := func(age float64) (n int) {
		for cell := range gaussCells {
			if emptyCell(cell, age) == 0 {
				n++
			}
		}
		return n
	}
	for age, last := 0.0, 0; age < gaussReload; age += sim.Step {
		now := filled(age)
		if now < last || now == gaussCells {
			t.Fatalf("%d cells are full after %.2f s", now, age)
		}
		last = now
	}
	if filled(0) != 0 || filled(gaussReload) != gaussCells {
		t.Error("the cells do not show the reload")
	}
}
