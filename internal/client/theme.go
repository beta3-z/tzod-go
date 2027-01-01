package client

import (
	"io/fs"
	"log/slog"
	"maps"

	"tzod/internal/sim"
)

const (
	classicTheme = "classic"
	usualTheme   = "military"
)

var themes = []struct{ name, title string }{
	{name: classicTheme, title: "Classic"},
	{name: usualTheme, title: "Military"},
}

const hudLetters = 224

var themeExtras = map[string]int{
	"wear": int(markKinds) * markLooks, "wear_dust": 1, "crate_wear": crateDamages,
	"ground_decal": groundDecals, "wall_stain": wallStains, "water_wet": 21, "water_foam": 21, "water_drop": 1, "wet_spot": 1, "wood_light": 1, "wood_crown": 1, "cloud_shadow": 1, "vignette": 1,
	"glow": 1, "shock_ring": 1, "mote": 1, "ember_bigblast": 1, "ember_smallblast": 1, "particle_soot": 16, "particle_dust": 8,
	"hud_small": hudLetters, "hud_title": hudLetters, "menu_text": hudLetters,
	"turret_mg_rise": riseFrames, "turret_gauss_rise": riseFrames, "turret_mg_spin": minigunFrames + 1, "turret_rocket_load": loadFrames, "turret_gauss_glow": turretRails * gaussCoils,
	"booster_ring": 1, "launcher": 1, "bfg_glow": bfgParts + 1, "bfg_parts": 3, "plasma_parts": plasmaParts + 1, "minigun_spin": minigunFrames + 1, "gauss_glow": gaussCoils + gaussCells, "shock_ball": 8, "track_rut": (rutDepths + 1) * rutLooks,
}

func framesFit(name string, frames, usual int) bool {
	smoother := name == "pu_health" || name == "pu_booster"
	return frames == usual || smoother && frames == 2*usual
}

func knownTheme(name string) bool {
	if _, own := ownThemeFolder(name); own {
		return true
	}
	for _, t := range themes {
		if t.name == name {
			return true
		}
	}
	return false
}

func loadTheme(data fs.FS, classic sprites, name string) (sprites, error) {
	if name == classicTheme {
		return classic, nil
	}
	own, err := loadPictures(data, "themes/"+name)
	if err != nil {
		return nil, err
	}
	all := maps.Clone(classic)
	maps.Copy(all, own)
	all.forgetParts(own)
	return all, nil
}

func (s sprites) forgetParts(own sprites) {
	for gun, part := range map[string]string{"weap_ak47": "launcher", "weap_gauss": "gauss_glow", "weap_mg2": "minigun_spin", "weap_plazma": "plasma_parts", "weap_bfg": "bfg_glow", "turret_mg": "turret_mg_spin", "turret_gauss": "turret_gauss_glow", "turret_rocket": "turret_rocket_load"} {
		if own[gun] != nil && own[part] == nil {
			delete(s, part)
		}
	}
}

func (a *assets) useTheme(id string) error {
	if a.theme == id && !a.reread || a.classic == nil {
		return nil
	}
	var loaded sprites
	var problems []string
	var err error
	if folder, own := ownThemeFolder(id); own {
		var pictures sprites
		if pictures, problems, err = loadOwnPictures(a.user, a.data, folder, a.classic); err == nil {
			loaded = maps.Clone(a.classic)
			maps.Copy(loaded, pictures)
			loaded.forgetParts(pictures)
		}
	} else {
		loaded, err = loadTheme(a.data, a.classic, id)
	}
	if err != nil {
		return err
	}
	a.sprites, a.theme, a.previews.pictures = loaded, id, nil
	a.themeProblems, a.reread = problems, false
	a.themeLoads++
	return nil
}

func (a *app) applyTheme() {
	for _, id := range []string{a.set.Theme, a.assets.theme, usualTheme, classicTheme} {
		if id == "" {
			continue
		}
		err := a.assets.useTheme(id)
		if err == nil {
			a.set.Theme = id
			for _, problem := range a.assets.themeProblems {
				slog.Warn("a picture of the theme is not used", "theme", id, "problem", problem)
			}
			return
		}
		slog.Error("theme is not loaded", "theme", id, "err", err)
	}
}

func (a *app) chooseTheme(id string) {
	a.set.Theme, a.assets.reread = id, true
	a.applyTheme()
}

func (a *assets) drawSample(c *canvas, r rect) {
	c.origin = sim.Vec2{X: -r.x, Y: -r.y}
	c.tile("background", 0, 0, r.w, r.h)
	right := sim.Vec2{X: 1}
	at := func(column int) sim.Vec2 { return sim.Vec2{X: float32(column)*block + block/2, Y: r.h / 2} }
	for i, name := range []string{"concrete_wall", "brick_wall", "crate01", "water", "wood"} {
		frame := 0
		if name == "water" || name == "wood" {
			frame = 4
		}
		c.sprite(name, frame, opaque, at(i), right)
	}
	for i, skin := range a.skins {
		c.sprite("skin/"+skin, 0, opaque, at(6).Add(sim.Vec2{X: float32(i) * 52}), right)
	}
}
