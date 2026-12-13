package stamps

import "image/color"

// Accessi per i test del package stamps_test (che importa le migrazioni, le
// quali importano stamps: dall'interno sarebbe un ciclo).

// SetImageGenerator sostituisce Gemini e restituisce la funzione che rimette
// quello vero.
func SetImageGenerator(f func(prompt string, ink Ink) ([]byte, error)) (restore func()) {
	old := generateImage
	generateImage = f
	return func() { generateImage = old }
}

func InkColor(i Ink) color.NRGBA { return i.color() }
