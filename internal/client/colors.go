package client

import "image/color"

type uiLook struct {
	back, edge, button, hover, active, field, chosen color.RGBA
	boxBack, boxEdge                                 color.RGBA
	title, caption, notice, bad, own                 tint
	pressed                                          bool
}

var classicLook = uiLook{
	back: color.RGBA{18, 24, 20, 240}, edge: color.RGBA{70, 95, 78, 255},
	button: color.RGBA{44, 58, 49, 255}, hover: color.RGBA{64, 86, 71, 255}, active: color.RGBA{36, 118, 128, 255},
	field: color.RGBA{8, 11, 9, 255}, chosen: color.RGBA{120, 235, 245, 255},
	boxBack: color.RGBA{12, 18, 12, 215}, boxEdge: color.RGBA{90, 130, 90, 255},
	title: tint{0.7, 1, 0.7, 1}, caption: tint{0.5, 0.95, 1, 1}, notice: tint{1, 0.9, 0.5, 1}, bad: tint{1, 0.55, 0.4, 1}, own: tint{1, 0.9, 0.3, 1},
}

var fieldLook = uiLook{
	back: color.RGBA{20, 18, 15, 232}, edge: color.RGBA{70, 62, 48, 255},
	button: color.RGBA{45, 41, 33, 255}, hover: color.RGBA{66, 58, 43, 255}, active: color.RGBA{116, 72, 24, 255},
	field: color.RGBA{11, 10, 8, 255}, chosen: color.RGBA{255, 168, 61, 255},
	boxBack: color.RGBA{18, 16, 13, 220}, boxEdge: color.RGBA{92, 78, 54, 255},
	title: opaque, caption: amber, notice: tint{1, 0.84, 0.5, 1}, bad: tint{1, 0.5, 0.36, 1}, own: tint{1, 0.78, 0.36, 1},
	pressed: true,
}

func (s sprites) look() *uiLook {
	if s["hud_small"] != nil {
		return &fieldLook
	}
	return &classicLook
}
