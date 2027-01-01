package client

import (
	"testing"

	"tzod/internal/sim"
)

func newTitleOf(t *testing.T) *title {
	t.Helper()
	a := silent()
	a.sprites = must(loadTheme(testData, must(loadSprites(testData)), usualTheme))
	return newTitle(a)
}

func TestTitleFitsBesideTheMenu(t *testing.T) {
	scene := newTitleOf(t)
	for _, width := range []int{1024, 1366, 1835, 2730} {
		scene.aim(float32(width))
		corner := scene.view(width, viewHeight)
		left, right := titleLeft*block-corner.X, (titleLeft+titleCells)*block-corner.X
		if left < titleMenu-1 || right > float32(width) {
			t.Errorf("width %d: the letters are from %v to %v", width, left, right)
		}
	}
}

func TestTitleTankDrivesInAndAims(t *testing.T) {
	scene := newTitleOf(t)
	blocked := func(p sim.Vec2) bool {
		for _, w := range scene.walls {
			if d := w.pos.Sub(p); max(abs(d.X), abs(d.Y)) < 32 {
				return true
			}
		}
		return false
	}
	start := heroWay(0)
	for range 5 * sim.TickRate {
		scene.step("blue", 0, viewHeight/2, 1024, viewHeight)
		if hero := scene.bodies[titleHero]; blocked(hero.Pos) {
			t.Fatalf("the tank goes through a wall at %v", hero.Pos)
		}
	}
	hero := scene.bodies[titleHero]
	if start.X-hero.Pos.X < 200 {
		t.Errorf("the tank moved from %v to %v", start, hero.Pos)
	}
	corner := scene.view(1024, viewHeight)
	want := corner.Add(sim.Vec2{Y: viewHeight / 2}).Sub(hero.Pos).Norm()
	if gun := hero.Dir.Rotate(sim.Direction(hero.Aim)); gun.Dot(want) < 0.99 {
		t.Errorf("the gun looks at %v, the mouse is at %v", gun, want)
	}
	if scene.skinOf(hero) != "skin/blue" {
		t.Error("the tank is not the one of the player")
	}
}
