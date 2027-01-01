package client

import (
	"math"
	"testing"

	"tzod/internal/sim"
)

func TestPlasmaIsReadyForTheNextShot(t *testing.T) {
	gun := recoils[sim.KindPlasma]
	last := float32(0)
	for age := 0.0; age < plasmaReload; age += sim.Step / 2 {
		now := plasmaCharge(age)
		if now < last || now > 1 {
			t.Errorf("the charge goes from %v to %v", last, now)
		}
		last = now
	}
	if plasmaCharge(0) != 0 || plasmaCharge(plasmaReload) != 1 || plasmaCharge(math.Inf(1)) != 1 {
		t.Error("the charge does not show the reload")
	}
	for _, boosted := range []bool{false, true} {
		if gun.at(gun.kick, boosted) != 1 || gun.at(plasmaReload-sim.Step, boosted) != 0 || gun.at(math.Inf(1), boosted) != 0 {
			t.Errorf("boosted %v: the prongs do not open and close", boosted)
		}
	}
}
