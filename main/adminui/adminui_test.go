package adminui

import (
	"io/fs"
	"sort"
	"testing"
)

// common per prima (definisce window.mensa), poi le altre in ordine
// alfabetico; ogni estensione ha il suo main.js.
func TestExtensionsOrder(t *testing.T) {
	exts := extensions()
	if len(exts) < 2 || exts[0].Name != ExtensionPrefix+commonDir {
		t.Fatalf("la prima estensione deve essere %s: %v", ExtensionPrefix+commonDir, exts)
	}
	var rest []string
	for _, e := range exts[1:] {
		rest = append(rest, e.Name)
		if _, err := fs.Stat(e.FS, "main.js"); err != nil {
			t.Errorf("%s senza main.js: %v", e.Name, err)
		}
	}
	if !sort.StringsAreSorted(rest) {
		t.Errorf("estensioni non in ordine: %v", rest)
	}
}
