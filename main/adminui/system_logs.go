package adminui

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// Lo stato dei componenti si ricava dai log che PocketBase salva nel DB
// ausiliario (_logs): app.Logger() scrive li`, il logger standard (log.Print,
// slog di default) no, e quei messaggi qui non si vedono.
//
// I messaggi si cercano per prefisso con un confronto di intervallo
// (message >= p AND message < p+1), che usa idx_logs_message. LIKE non lo
// userebbe (l'indice non e` NOCASE) e GLOB nemmeno, perche' i nostri
// prefissi cominciano con "[", che per GLOB e` una classe di caratteri.

const (
	sysLevelInfo  = int(slog.LevelInfo)
	sysLevelWarn  = int(slog.LevelWarn)
	sysLevelError = int(slog.LevelError)
)

// sysLog e` una riga di log come la vede la pagina.
type sysLog struct {
	ID      string `json:"id"`
	Time    string `json:"time"`
	Level   int    `json:"level"`
	Message string `json:"message"`
	// Error e` data.err o data.error, se c'e`, accorciato.
	Error string `json:"error,omitempty"`

	at time.Time
}

type sysLogRow struct {
	ID      string             `db:"id"`
	Created types.DateTime     `db:"created"`
	Level   int                `db:"level"`
	Message string             `db:"message"`
	Data    types.JSONMap[any] `db:"data"`
}

func (r sysLogRow) toSysLog() *sysLog {
	out := &sysLog{
		ID:      r.ID,
		Time:    r.Created.String(),
		Level:   r.Level,
		Message: sysClip(r.Message, 300),
		at:      r.Created.Time(),
	}
	for _, k := range []string{"err", "error"} {
		if v, ok := r.Data[k]; ok && v != nil {
			out.Error = sysClip(fmt.Sprint(v), 500)
			break
		}
	}
	return out
}

func sysClip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	// non tagliare a meta` di un carattere
	for n > 0 && n < len(s) && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n] + "…"
}

// sysPrefixEnd e` la piu` piccola stringa maggiore di tutte quelle che
// cominciano con p: p con l'ultimo byte incrementato.
func sysPrefixEnd(p string) string {
	b := []byte(p)
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] < 0xFF {
			b[i]++
			return string(b[:i+1])
		}
	}
	return p + "\xff"
}

// sysPrefixExp e` la condizione "message comincia con uno di questi prefissi".
func sysPrefixExp(prefixes []string) dbx.Expression {
	exps := make([]dbx.Expression, 0, len(prefixes))
	for i, p := range prefixes {
		a, b := fmt.Sprintf("pa%d", i), fmt.Sprintf("pb%d", i)
		exps = append(exps, dbx.NewExp(
			fmt.Sprintf("([[message]] >= {:%s} AND [[message]] < {:%s})", a, b),
			dbx.Params{a: p, b: sysPrefixEnd(p)},
		))
	}
	return dbx.Or(exps...)
}

// sysLogReader interroga _logs; gli errori di lettura finiscono in errs e
// la pagina li mostra invece di inventare uno stato.
type sysLogReader struct {
	app  core.App
	errs []string
}

// last ritorna l'ultimo log con uno dei prefissi e il livello in
// [minLevel, maxLevel], nil se non ce n'e`.
func (lr *sysLogReader) last(prefixes []string, minLevel, maxLevel int) *sysLog {
	if len(prefixes) == 0 {
		return nil
	}
	var row sysLogRow
	err := lr.app.AuxDB().
		Select("id", "created", "level", "message", "data").
		From(core.LogsTableName).
		Where(sysPrefixExp(prefixes)).
		AndWhere(dbx.Between("level", minLevel, maxLevel)).
		OrderBy("created DESC").
		Limit(1).
		One(&row)
	if err != nil {
		if !sysIsNoRows(err) {
			lr.errs = append(lr.errs, "lettura log: "+err.Error())
		}
		return nil
	}
	return row.toSysLog()
}

// count conta i log con uno dei prefissi, livello >= minLevel, dopo since.
func (lr *sysLogReader) count(prefixes []string, minLevel int, since time.Time) int {
	var n int
	sinceDT, _ := types.ParseDateTime(since)
	err := lr.app.AuxDB().
		Select("COUNT(*)").
		From(core.LogsTableName).
		Where(sysPrefixExp(prefixes)).
		AndWhere(dbx.NewExp("[[level]] >= {:lvl}", dbx.Params{"lvl": minLevel})).
		AndWhere(dbx.NewExp("[[created]] >= {:since}", dbx.Params{"since": sinceDT.String()})).
		Row(&n)
	if err != nil {
		lr.errs = append(lr.errs, "conteggio log: "+err.Error())
	}
	return n
}

// oldest e` la data del log piu` vecchio ancora conservato. Per rowid,
// che segue l'ordine di inserimento, invece di MIN(created) che
// scorrerebbe tutta la tabella (non c'e` un indice su created).
func (lr *sysLogReader) oldest() time.Time {
	var created types.DateTime
	err := lr.app.AuxDB().
		Select("created").
		From(core.LogsTableName).
		OrderBy("rowid ASC").
		Limit(1).
		Row(&created)
	if err != nil {
		if !sysIsNoRows(err) {
			lr.errs = append(lr.errs, "log più vecchio: "+err.Error())
		}
		return time.Time{}
	}
	return created.Time()
}

// sysErrorGroup e` un messaggio di errore con quante volte e` comparso.
type sysErrorGroup struct {
	Message string `json:"message"`
	Count   int    `json:"count"`
	Last    string `json:"last"`
	LastID  string `json:"last_id"`
}

// topErrors raggruppa per messaggio gli errori applicativi (esclusi i log
// delle richieste HTTP, che hanno un messaggio per URL) dopo since.
func (lr *sysLogReader) topErrors(since time.Time, limit int) []sysErrorGroup {
	sinceDT, _ := types.ParseDateTime(since)
	var rows []struct {
		Message string `db:"message"`
		Count   int    `db:"n"`
		Last    string `db:"last"`
		LastID  string `db:"last_id"`
	}
	// last_id: con MAX() in un GROUP BY SQLite prende le altre colonne
	// dalla riga del massimo.
	err := lr.app.AuxDB().NewQuery(`
		SELECT [[message]], COUNT(*) AS n, MAX([[created]]) AS last, [[id]] AS last_id
		FROM {{` + core.LogsTableName + `}}
		WHERE [[level]] >= {:lvl}
		  AND [[created]] >= {:since}
		  AND COALESCE(json_extract([[data]], '$.type'), '') != 'request'
		GROUP BY [[message]]
		ORDER BY n DESC, last DESC
		LIMIT {:limit}`).
		Bind(dbx.Params{"lvl": sysLevelError, "since": sinceDT.String(), "limit": limit}).
		All(&rows)
	if err != nil {
		lr.errs = append(lr.errs, "errori recenti: "+err.Error())
		return nil
	}
	out := make([]sysErrorGroup, 0, len(rows))
	for _, r := range rows {
		out = append(out, sysErrorGroup{Message: sysClip(r.Message, 300), Count: r.Count, Last: r.Last, LastID: r.LastID})
	}
	return out
}

// requestErrors conta le richieste HTTP finite con 5xx dopo since.
func (lr *sysLogReader) requestErrors(since time.Time) int {
	sinceDT, _ := types.ParseDateTime(since)
	var n int
	err := lr.app.AuxDB().NewQuery(`
		SELECT COUNT(*) FROM {{` + core.LogsTableName + `}}
		WHERE [[level]] >= {:lvl}
		  AND [[created]] >= {:since}
		  AND json_extract([[data]], '$.type') = 'request'
		  AND CAST(json_extract([[data]], '$.status') AS INTEGER) >= 500`).
		Bind(dbx.Params{"lvl": sysLevelError, "since": sinceDT.String()}).
		Row(&n)
	if err != nil {
		lr.errs = append(lr.errs, "richieste 5xx: "+err.Error())
	}
	return n
}

func sysIsNoRows(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}

// sysLogsFilter e` il filtro da passare alla pagina Logs di PocketBase
// (#/logs?filter=...) per vedere i messaggi di un componente.
func sysLogsFilter(prefixes []string) string {
	parts := make([]string, 0, len(prefixes))
	for _, p := range prefixes {
		parts = append(parts, fmt.Sprintf("message ~ %q", p))
	}
	return strings.Join(parts, " || ")
}
