package aitools

import (
	"image"
	"image/color"
	"testing"
)

func TestRecolorStamp(t *testing.T) {
	// sfondo bianco con un pixel nero: il nero diventa inchiostro opaco,
	// il bianco trasparente
	src := image.NewNRGBA(image.Rect(0, 0, 3, 3))
	for y := 0; y < 3; y++ {
		for x := 0; x < 3; x++ {
			src.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
		}
	}
	src.SetNRGBA(1, 1, color.NRGBA{0, 0, 0, 255})

	for name, ink := range map[string]color.NRGBA{"black": InkBlack, "red": InkRed, "gold": InkGold} {
		out := recolorStamp(src, ink)

		got := out.NRGBAAt(1, 1)
		if got.R != ink.R || got.G != ink.G || got.B != ink.B || got.A != 255 {
			t.Errorf("%s: pixel disegnato = %v, atteso %v opaco", name, got, ink)
		}
		if bg := out.NRGBAAt(0, 0); bg.A != 0 {
			t.Errorf("%s: sfondo alpha = %d, atteso 0", name, bg.A)
		}
	}
}
