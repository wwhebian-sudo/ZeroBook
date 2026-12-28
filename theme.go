package main

import "image/color"

type Theme struct {
	Name      string
	BG        color.RGBA
	FG        color.RGBA
	BarBG     color.RGBA
	BarFG     color.RGBA
	Accent    color.RGBA
	Muted     color.RGBA
	SelectBG  color.RGBA
	SelectFG  color.RGBA
	Divider   color.RGBA
	Progress  color.RGBA
	TrackBG   color.RGBA
	BadgeBG   color.RGBA
	BadgeFG   color.RGBA
}

// Default theme is index 0: 夜间暗黑 (matches user's choice F).
var Themes = []Theme{
	{
		Name:     "夜间暗黑",
		BG:       color.RGBA{14, 16, 18, 255},
		FG:       color.RGBA{198, 205, 214, 255},
		BarBG:    color.RGBA{26, 29, 34, 255},
		BarFG:    color.RGBA{145, 155, 168, 255},
		Accent:   color.RGBA{96, 178, 255, 255},
		Muted:    color.RGBA{102, 112, 126, 255},
		SelectBG: color.RGBA{34, 48, 66, 255},
		SelectFG: color.RGBA{235, 242, 250, 255},
		Divider:  color.RGBA{40, 45, 52, 255},
		Progress: color.RGBA{88, 166, 255, 255},
		TrackBG:  color.RGBA{42, 48, 56, 255},
		BadgeBG:  color.RGBA{38, 54, 72, 255},
		BadgeFG:  color.RGBA{140, 198, 255, 255},
	},
	{
		Name:     "墨水纸白",
		BG:       color.RGBA{244, 241, 234, 255},
		FG:       color.RGBA{28, 28, 28, 255},
		BarBG:    color.RGBA{228, 224, 214, 255},
		BarFG:    color.RGBA{88, 86, 80, 255},
		Accent:   color.RGBA{36, 96, 168, 255},
		Muted:    color.RGBA{128, 124, 116, 255},
		SelectBG: color.RGBA{214, 219, 226, 255},
		SelectFG: color.RGBA{18, 24, 32, 255},
		Divider:  color.RGBA{208, 204, 194, 255},
		Progress: color.RGBA{48, 102, 168, 255},
		TrackBG:  color.RGBA{210, 206, 196, 255},
		BadgeBG:  color.RGBA{218, 224, 232, 255},
		BadgeFG:  color.RGBA{36, 84, 148, 255},
	},
	{
		Name:     "羊皮暖黄",
		BG:       color.RGBA{247, 239, 218, 255},
		FG:       color.RGBA{58, 42, 26, 255},
		BarBG:    color.RGBA{234, 223, 196, 255},
		BarFG:    color.RGBA{112, 92, 66, 255},
		Accent:   color.RGBA{158, 82, 32, 255},
		Muted:    color.RGBA{146, 124, 96, 255},
		SelectBG: color.RGBA{228, 212, 178, 255},
		SelectFG: color.RGBA{46, 30, 16, 255},
		Divider:  color.RGBA{216, 202, 172, 255},
		Progress: color.RGBA{168, 92, 42, 255},
		TrackBG:  color.RGBA{220, 206, 176, 255},
		BadgeBG:  color.RGBA{226, 208, 174, 255},
		BadgeFG:  color.RGBA{132, 64, 22, 255},
	},
	{
		Name:     "赛博终端",
		BG:       color.RGBA{8, 14, 10, 255},
		FG:       color.RGBA{112, 232, 148, 255},
		BarBG:    color.RGBA{14, 26, 18, 255},
		BarFG:    color.RGBA{72, 168, 102, 255},
		Accent:   color.RGBA{162, 255, 188, 255},
		Muted:    color.RGBA{54, 120, 74, 255},
		SelectBG: color.RGBA{22, 52, 32, 255},
		SelectFG: color.RGBA{196, 255, 214, 255},
		Divider:  color.RGBA{24, 48, 32, 255},
		Progress: color.RGBA{82, 224, 128, 255},
		TrackBG:  color.RGBA{20, 38, 26, 255},
		BadgeBG:  color.RGBA{20, 46, 28, 255},
		BadgeFG:  color.RGBA{142, 248, 172, 255},
	},
}

func toRGB565(c color.RGBA) uint16 {
	return (uint16(c.R>>3) << 11) | (uint16(c.G>>2) << 5) | uint16(c.B>>3)
}

func blendRGB565(bg uint16, fg color.RGBA, alpha uint8) uint16 {
	if alpha == 0 {
		return bg
	}
	if alpha == 255 {
		return toRGB565(fg)
	}
	a := uint32(alpha)
	inv := 255 - a
	br := uint32((bg>>11)&0x1F) * 255 / 31
	bgG := uint32((bg>>5)&0x3F) * 255 / 63
	bb := uint32(bg&0x1F) * 255 / 31

	r := (uint32(fg.R)*a + br*inv) / 255
	g := (uint32(fg.G)*a + bgG*inv) / 255
	b := (uint32(fg.B)*a + bb*inv) / 255

	return uint16((r>>3)<<11) | uint16((g>>2)<<5) | uint16(b>>3)
}
