package adminui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Accessi a configs che lo scanner non sa risolvere a una chiave, con le
// chiavi che possono produrre: "file: espressione" -> chiavi. Le chiavi
// vanno comunque trovate anche altrove, qui si dichiara solo che il punto e`
// stato guardato.
var configDynamicRefs = map[string][]string{
	// board e` una delle due classifiche di thresholds.go
	"tools/leaderboardnotify/thresholds.go: board.enabledKey": {"leaderboard_members_enabled", "leaderboard_regions_enabled"},
}

// Funzioni che nominano la collection configs senza leggerne una chiave in
// un modo che lo scanner riconosce: "dir: funzione", o "dir: *".
var configAllowedRefs = map[string]bool{
	// questa pagina
	"main/adminui: *": true,
}

// TestConfigRegistryCoversCode: ogni chiave di configs letta o scritta dal
// codice deve stare nel registro, e ogni chiave del registro deve essere
// ancora usata. Vedi configScanKeys per cosa conta come uso.
func TestConfigRegistryCoversCode(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	found, problems := configScanKeys(t, root)
	for _, p := range problems {
		t.Error(p)
	}

	for key, files := range found {
		def := configFindKey(key)
		if def == nil {
			t.Errorf("chiave %q usata in %v ma non registrata in config_keys.go", key, files)
			continue
		}
		for _, f := range files {
			if !configContains(def.Usages, f) {
				t.Errorf("chiave %q: %s manca tra gli Usages del registro", key, f)
			}
		}
	}
	for _, def := range configRegistry {
		if _, ok := found[def.Key]; !ok {
			t.Errorf("chiave %q registrata ma non trovata nel codice", def.Key)
		}
		for _, f := range def.Usages {
			if _, err := os.Stat(filepath.Join(root, f)); err != nil {
				t.Errorf("chiave %q: Usages %s non esiste", def.Key, f)
			}
		}
	}
	if len(found) < 20 {
		t.Errorf("trovate solo %d chiavi: lo scanner si e` rotto?", len(found))
	}
}

func TestConfigRegistryConsistent(t *testing.T) {
	groups := map[string]bool{}
	for _, g := range configGroups {
		groups[g.ID] = true
	}
	seen := map[string]bool{}
	for _, def := range configRegistry {
		if seen[def.Key] {
			t.Errorf("chiave %q registrata due volte", def.Key)
		}
		seen[def.Key] = true
		if !groups[def.Group] {
			t.Errorf("chiave %q: gruppo %q inesistente", def.Key, def.Group)
		}
		if def.Label == "" || def.Description == "" || def.DefaultNote == "" || len(def.Usages) == 0 {
			t.Errorf("chiave %q: etichetta, descrizione, default e usi sono obbligatori", def.Key)
		}
		if def.Kind != configKindBool && (def.ConfirmOn != "" || def.ConfirmOff != "") {
			t.Errorf("chiave %q: ConfirmOn/ConfirmOff valgono solo per le booleane", def.Key)
		}
		if def.Kind == configKindBool && def.Confirm != "" {
			t.Errorf("chiave %q: per le booleane usa ConfirmOn/ConfirmOff", def.Key)
		}
	}
}

func configContains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

type configScanFile struct {
	rel     string // path relativo alla root, con /
	dir     string // directory relativa
	ast     *ast.File
	imports map[string]string // nome locale -> dir relativa
}

type configFuncRef struct{ dir, name string }

// configScanKeys trova le chiavi di configs usate nei sorgenti non di test.
// Conta come uso:
//
//   - in una funzione che nomina "configs", FindFirstRecordByData(_, "key", K);
//   - la chiamata di una funzione che passa un suo parametro come K a uno
//     dei punti sopra (GetInternalConfig, SetInternalConfig, i loro
//     doppioni, boardEnabled...), trovata a ritroso fino al punto fisso;
//   - un confronto x.GetString("key") == K dentro un hook legato a configs
//     (app.OnRecord...("configs").BindFunc(f)) o nelle funzioni del suo
//     pacchetto che chiama.
//
// K puo` essere una stringa, una costante del pacchetto o pkg.Costante.
// Ritorna chiave -> file che la usano, e i problemi trovati.
func configScanKeys(t *testing.T, root string) (map[string][]string, []string) {
	t.Helper()
	module := configModuleName(t, root)
	fset := token.NewFileSet()

	var files []*configScanFile
	consts := map[string]map[string]string{} // dir -> nome -> valore
	pkgNames := map[string]string{}          // dir -> nome del pacchetto

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules" || name == "testdata" || name == "pb_data") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		sf := &configScanFile{rel: rel, dir: filepath.ToSlash(filepath.Dir(rel)), ast: f}
		files = append(files, sf)
		pkgNames[sf.dir] = f.Name.Name
		if consts[sf.dir] == nil {
			consts[sf.dir] = map[string]string{}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if gd, ok := n.(*ast.GenDecl); ok && gd.Tok == token.CONST {
				for _, spec := range gd.Specs {
					vs := spec.(*ast.ValueSpec)
					for i, id := range vs.Names {
						if i < len(vs.Values) {
							if s, ok := configStringLit(vs.Values[i]); ok {
								consts[sf.dir][id.Name] = s
							}
						}
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, sf := range files {
		sf.imports = map[string]string{}
		for _, imp := range sf.ast.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if !strings.HasPrefix(p, module+"/") {
				continue
			}
			dir := strings.TrimPrefix(p, module+"/")
			local := pkgNames[dir]
			if imp.Name != nil {
				local = imp.Name.Name
			}
			sf.imports[local] = dir
		}
	}

	found := map[string]map[string]bool{}
	var problems []string
	add := func(key, file string) {
		if found[key] == nil {
			found[key] = map[string]bool{}
		}
		found[key][file] = true
	}

	// resolve: chiave, oppure indice del parametro di fn, oppure dinamica.
	resolve := func(sf *configScanFile, fn *ast.FuncDecl, e ast.Expr) (key string, param int, ok bool) {
		if s, isLit := configStringLit(e); isLit {
			return s, -1, true
		}
		switch x := e.(type) {
		case *ast.Ident:
			if i := configParamIndex(fn, x.Name); i >= 0 {
				return "", i, true
			}
			if v, isConst := consts[sf.dir][x.Name]; isConst {
				return v, -1, true
			}
		case *ast.SelectorExpr:
			if pkg, isIdent := x.X.(*ast.Ident); isIdent {
				if dir, isImport := sf.imports[pkg.Name]; isImport {
					if v, isConst := consts[dir][x.Sel.Name]; isConst {
						return v, -1, true
					}
				}
			}
		}
		return "", -1, false
	}

	// hook su configs: le funzioni passate a BindFunc e quelle che chiamano
	decls := map[configFuncRef]*ast.FuncDecl{}
	declFile := map[configFuncRef]*configScanFile{}
	binders := map[configFuncRef]bool{}
	var queue []configFuncRef
	for _, sf := range files {
		for _, decl := range sf.ast.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Recv != nil {
				continue
			}
			ref := configFuncRef{sf.dir, fn.Name.Name}
			decls[ref], declFile[ref] = fn, sf
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				c, ok := n.(*ast.CallExpr)
				if !ok || (configCalleeName(c) != "BindFunc" && configCalleeName(c) != "Bind") {
					return true
				}
				hook, ok := c.Fun.(*ast.SelectorExpr).X.(*ast.CallExpr)
				if !ok || !configHasStringLitArg(hook, configsCollection) {
					return true
				}
				binders[ref] = true
				for _, a := range c.Args {
					if r, ok := configFuncValueRef(sf, a); ok {
						queue = append(queue, r)
					}
				}
				return true
			})
		}
	}
	configHooks := map[configFuncRef]bool{}
	for len(queue) > 0 {
		ref := queue[0]
		queue = queue[1:]
		fn := decls[ref]
		if configHooks[ref] || fn == nil {
			continue
		}
		configHooks[ref] = true
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if r, ok := configCalleeRef(declFile[ref], c); ok && r.dir == ref.dir {
					queue = append(queue, r)
				}
			}
			return true
		})
	}

	wrappers := map[configFuncRef]int{} // funzione -> indice del parametro chiave
	dynamic := map[string]bool{}

	handle := func(sf *configScanFile, fn *ast.FuncDecl, e ast.Expr) bool {
		key, param, ok := resolve(sf, fn, e)
		switch {
		case !ok:
			dynamic[sf.rel+": "+configExprString(fset, e)] = true
		case param >= 0:
			ref := configFuncRef{sf.dir, fn.Name.Name}
			if _, known := wrappers[ref]; !known {
				wrappers[ref] = param
				return true
			}
		default:
			add(key, sf.rel)
		}
		return false
	}

	// punto fisso: ogni giro puo` scoprire nuovi wrapper
	for changed := true; changed; {
		changed = false
		found = map[string]map[string]bool{}
		dynamic = map[string]bool{}
		for _, sf := range files {
			for _, decl := range sf.ast.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				namesConfigs := configHasStringLit(fn.Body, configsCollection)
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					switch x := n.(type) {
					case *ast.CallExpr:
						name := configCalleeName(x)
						if namesConfigs && name == "FindFirstRecordByData" && len(x.Args) == 3 {
							if s, _ := configStringLit(x.Args[1]); s == "key" {
								changed = handle(sf, fn, x.Args[2]) || changed
							}
						}
						if ref, ok := configCalleeRef(sf, x); ok {
							if idx, isWrapper := wrappers[ref]; isWrapper && idx < len(x.Args) {
								changed = handle(sf, fn, x.Args[idx]) || changed
							}
						}
					case *ast.BinaryExpr:
						if configHooks[configFuncRef{sf.dir, fn.Name.Name}] && (x.Op == token.EQL || x.Op == token.NEQ) {
							if configIsGetStringKey(x.X) {
								handle(sf, fn, x.Y)
							} else if configIsGetStringKey(x.Y) {
								handle(sf, fn, x.X)
							}
						}
					}
					return true
				})
			}
		}
	}

	// chi nomina configs (anche in SQL) deve leggerne chiavi in un modo
	// riconosciuto o stare nella lista
	for _, sf := range files {
		for _, decl := range sf.ast.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			// anche dentro una query SQL o un filtro
			if !ok || fn.Body == nil || !configHasWord(fn.Body) {
				continue
			}
			if configAllowedRefs[sf.dir+": "+fn.Name.Name] || configAllowedRefs[sf.dir+": *"] ||
				binders[configFuncRef{sf.dir, fn.Name.Name}] {
				continue
			}
			if !configHasKeyLookup(fn.Body) {
				problems = append(problems, sf.rel+": "+fn.Name.Name+" nomina configs ma lo scanner non capisce quale chiave legge: aggiorna config_keys_test.go")
			}
		}
	}

	for ref := range dynamic {
		if _, ok := configDynamicRefs[ref]; !ok {
			problems = append(problems, "accesso a configs con chiave non risolvibile: "+ref+" (aggiungilo a configDynamicRefs)")
		}
	}
	for ref := range configDynamicRefs {
		if !dynamic[ref] {
			problems = append(problems, "configDynamicRefs: "+ref+" non esiste piu`")
		}
	}

	out := map[string][]string{}
	for key, set := range found {
		for f := range set {
			if strings.HasPrefix(f, "main/adminui/") {
				continue
			}
			out[key] = append(out[key], f)
		}
		sort.Strings(out[key])
		if len(out[key]) == 0 {
			delete(out, key)
		}
	}
	sort.Strings(problems)
	return out, problems
}

func configModuleName(t *testing.T, root string) string {
	b, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		if rest, ok := strings.CutPrefix(line, "module "); ok {
			return strings.TrimSpace(rest)
		}
	}
	t.Fatal("go.mod senza module")
	return ""
}

func configStringLit(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

func configHasStringLit(n ast.Node, s string) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if v, ok := n.(ast.Expr); ok {
			if lit, ok := configStringLit(v); ok && lit == s {
				found = true
			}
		}
		return !found
	})
	return found
}

var configsWord = regexp.MustCompile(`\bconfigs\b`)

// configHasWord: una stringa che contiene la parola configs.
func configHasWord(n ast.Node) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if v, ok := n.(ast.Expr); ok {
			if lit, ok := configStringLit(v); ok && configsWord.MatchString(lit) {
				found = true
			}
		}
		return !found
	})
	return found
}

func configHasStringLitArg(c *ast.CallExpr, s string) bool {
	for _, a := range c.Args {
		if v, ok := configStringLit(a); ok && v == s {
			return true
		}
	}
	return false
}

// configFuncValueRef: f o pkg.F usata come valore (es. passata a BindFunc).
func configFuncValueRef(sf *configScanFile, e ast.Expr) (configFuncRef, bool) {
	return configCalleeRef(sf, &ast.CallExpr{Fun: e})
}

// configHasKeyLookup: c'e` FindFirstRecordByData(_, "key", _).
func configHasKeyLookup(n ast.Node) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok && configCalleeName(c) == "FindFirstRecordByData" && len(c.Args) == 3 {
			if s, _ := configStringLit(c.Args[1]); s == "key" {
				found = true
			}
		}
		return !found
	})
	return found
}

func configParamIndex(fn *ast.FuncDecl, name string) int {
	i := 0
	for _, field := range fn.Type.Params.List {
		for _, n := range field.Names {
			if n.Name == name {
				return i
			}
			i++
		}
		if len(field.Names) == 0 {
			i++
		}
	}
	return -1
}

func configCalleeName(c *ast.CallExpr) string {
	switch f := c.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

// configCalleeRef risolve f(...) e pkg.F(...) a una funzione del modulo.
func configCalleeRef(sf *configScanFile, c *ast.CallExpr) (configFuncRef, bool) {
	switch f := c.Fun.(type) {
	case *ast.Ident:
		return configFuncRef{sf.dir, f.Name}, true
	case *ast.SelectorExpr:
		if pkg, ok := f.X.(*ast.Ident); ok {
			if dir, ok := sf.imports[pkg.Name]; ok {
				return configFuncRef{dir, f.Sel.Name}, true
			}
		}
	}
	return configFuncRef{}, false
}

// configIsGetStringKey: x.GetString("key")
func configIsGetStringKey(e ast.Expr) bool {
	c, ok := e.(*ast.CallExpr)
	if !ok || configCalleeName(c) != "GetString" || len(c.Args) != 1 {
		return false
	}
	s, _ := configStringLit(c.Args[0])
	return s == "key"
}

func configExprString(fset *token.FileSet, e ast.Expr) string {
	var b strings.Builder
	switch x := e.(type) {
	case *ast.SelectorExpr:
		b.WriteString(configExprString(fset, x.X) + "." + x.Sel.Name)
	case *ast.Ident:
		b.WriteString(x.Name)
	default:
		b.WriteString(fset.Position(e.Pos()).String())
	}
	return b.String()
}
