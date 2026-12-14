// Package recapplayer da' i file del lettore del recap (questa cartella) a
// chi li usa fuori dalla dashboard, oggi la pagina del wrap nell'app
// (tools/wrap), senza copiarli nel repo e senza dipendere da main/adminui.
//
// La dashboard continua a servire la cartella con il suo embed di ext/
// (main/adminui/adminui.go): questo file e' l'unico file Go della cartella,
// e finisce anche li' tra i file statici dell'estensione, senza effetti.
package recapplayer

import "embed"

// FS sono i file del lettore, con i percorsi relativi a questa cartella
// (recap.js, fonts/GothamBlack.ttf, data/italy.json, ...).
//
//go:embed *.js *.css fonts img data vendor
var FS embed.FS
