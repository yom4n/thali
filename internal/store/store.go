// Package store keeps the diary in one SQLite file.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"thali/internal/food"
	"thali/internal/usage"
)

// Entry is one message about one meal.
type Entry struct {
	ID     string `json:"id"`
	Day    string `json:"-"`
	Meal   string `json:"-"`
	At     string `json:"at,omitempty"` // when it was eaten, empty when nobody said
	Logged int64  `json:"logged"`       // when it was written down
	Text   string `json:"text"`
	Items  []Item `json:"items"`
}

// Item is one food in it. What was in it is kept as it was on that day.
type Item struct {
	ID    int64          `json:"id"`
	Name  string         `json:"name"`
	Food  string         `json:"food,omitempty"`
	Raw   string         `json:"raw,omitempty"`
	Qty   float64        `json:"qty"`
	Unit  string         `json:"unit"`
	Grams float64        `json:"grams"`
	Per   food.Nutrients `json:"-"`
	State string         `json:"state,omitempty"` // empty: fine, near: the closest match, look: the AI is asked, ask: only the owner knows
	Guess bool           `json:"guess,omitempty"` // the AI estimated what is in it
	Said  food.Claim     `json:"said,omitempty"`  // what the owner said is in it
	Web   *Web           `json:"web,omitempty"`   // where the AI found it, until the owner says whether it is right
}

// Web is what came with an answer from a web search. Google wants its search suggestions to be shown beside the answer, and neither to be kept for longer than that.
type Web struct {
	Sites    []Site `json:"sites"`
	Searches string `json:"-"` // HTML
}

type Site struct {
	URL   string `json:"url"`
	Title string `json:"title"`
}

// Mine is a food the owner or the AI added.
type Mine struct {
	food.Food
	By string // me, ai, label
}

type Store struct {
	db  *sql.DB
	dir string
}

const schema = `
CREATE TABLE IF NOT EXISTS entry (id TEXT PRIMARY KEY, day TEXT NOT NULL, meal TEXT NOT NULL, at TEXT NOT NULL, logged INTEGER NOT NULL, text TEXT NOT NULL, part TEXT NOT NULL DEFAULT '', gone INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS entry_day ON entry(day);
CREATE INDEX IF NOT EXISTS entry_part ON entry(part);
CREATE TABLE IF NOT EXISTS item (id INTEGER PRIMARY KEY AUTOINCREMENT, entry TEXT NOT NULL REFERENCES entry(id), name TEXT NOT NULL, food TEXT NOT NULL, raw TEXT NOT NULL, qty REAL NOT NULL, unit TEXT NOT NULL, grams REAL NOT NULL, per TEXT NOT NULL, state TEXT NOT NULL, guess INTEGER NOT NULL DEFAULT 0, gone INTEGER NOT NULL DEFAULT 0, said TEXT NOT NULL DEFAULT '', sites TEXT NOT NULL DEFAULT '', searches TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS item_entry ON item(entry);
CREATE TABLE IF NOT EXISTS mine (id TEXT PRIMARY KEY, food TEXT NOT NULL, by TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS called (name TEXT PRIMARY KEY, food TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS weighs (food TEXT NOT NULL, unit TEXT NOT NULL, grams REAL NOT NULL, PRIMARY KEY (food, unit));
CREATE TABLE IF NOT EXISTS setting (key TEXT PRIMARY KEY, value TEXT NOT NULL);
`

// ErrNone means that there is no such thing.
var ErrNone = errors.New("not there")

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.ToSlash(filepath.Join(dir, "thali.db"))
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one person writes here; nothing to gain from more
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("the diary cannot be opened: %w", err)
	}
	for _, c := range []string{"said", "sites", "searches"} { // a diary from before 1.2 has no such columns
		var n int
		err := db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('item') WHERE name=?", c).Scan(&n)
		if err == nil && n == 0 {
			_, err = db.Exec("ALTER TABLE item ADD COLUMN " + c + " TEXT NOT NULL DEFAULT ''")
		}
		if err != nil {
			db.Close()
			return nil, fmt.Errorf("the diary cannot be brought up to date: %w", err)
		}
	}
	return &Store{db, dir}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Usage is the book of what the AI was asked, in the same file.
func (s *Store) Usage() (*usage.Book, error) { return usage.Open(s.db) }

func (s *Store) tx(do func(*sql.Tx) error) error {
	t, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := do(t); err != nil {
		t.Rollback()
		return err
	}
	return t.Commit()
}

// Log writes the entries of one message. Sent again, as a phone does after a lost answer, the same message changes nothing.
func (s *Store) Log(message string, list []Entry) (fresh bool, err error) {
	err = s.tx(func(t *sql.Tx) error {
		var n int
		if err := t.QueryRow("SELECT COUNT(*) FROM entry WHERE part=?", message).Scan(&n); err != nil || n > 0 {
			return err
		}
		fresh = true
		for _, e := range list {
			if _, err := t.Exec("INSERT INTO entry (id,day,meal,at,logged,text,part) VALUES (?,?,?,?,?,?,?)", e.ID, e.Day, e.Meal, e.At, e.Logged, e.Text, message); err != nil {
				return err
			}
			for _, i := range e.Items {
				if err := put(t, e.ID, i); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return
}

func put(t *sql.Tx, entry string, i Item) error {
	_, err := t.Exec("INSERT INTO item (entry,raw,"+itemSets+") VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)", append([]any{entry, i.Raw}, i.sets()...)...)
	return err
}

const (
	itemCols = "i.id,i.name,i.food,i.raw,i.qty,i.unit,i.grams,i.per,i.state,i.guess,i.said,i.sites,i.searches"
	itemSets = "name,food,qty,unit,grams,per,state,guess,said,sites,searches"
)

// sets gives the values for itemSets.
func (i Item) sets() []any {
	per, _ := json.Marshal(i.Per)
	var said, sites []byte
	var searches string
	if len(i.Said) > 0 {
		said, _ = json.Marshal(i.Said)
	}
	if i.Web != nil {
		sites, _ = json.Marshal(i.Web.Sites)
		searches = i.Web.Searches
	}
	return []any{i.Name, i.Food, i.Qty, i.Unit, i.Grams, string(per), i.State, i.Guess, string(said), string(sites), searches}
}

func scan(r interface{ Scan(...any) error }, more ...any) (i Item, err error) {
	var per, said, sites, searches string
	err = r.Scan(append(more, &i.ID, &i.Name, &i.Food, &i.Raw, &i.Qty, &i.Unit, &i.Grams, &per, &i.State, &i.Guess, &said, &sites, &searches)...)
	if err == nil {
		err = json.Unmarshal([]byte(per), &i.Per)
	}
	if err == nil && said != "" {
		err = json.Unmarshal([]byte(said), &i.Said)
	}
	if err == nil && sites != "" {
		i.Web = &Web{Searches: searches}
		err = json.Unmarshal([]byte(sites), &i.Web.Sites)
	}
	return
}

// Days gives everything eaten from one day to another, in the order it was eaten.
func (s *Store) Days(from, to string) ([]Entry, error) {
	rows, err := s.db.Query("SELECT e.id,e.day,e.meal,e.at,e.logged,e.text,"+itemCols+" FROM entry e JOIN item i ON i.entry=e.id WHERE e.gone=0 AND i.gone=0 AND e.day BETWEEN ? AND ? ORDER BY e.day,e.logged,e.id,i.id", from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var e Entry
		i, err := scan(rows, &e.ID, &e.Day, &e.Meal, &e.At, &e.Logged, &e.Text)
		if err != nil {
			return nil, err
		}
		if n := len(out); n == 0 || out[n-1].ID != e.ID {
			out = append(out, e)
		}
		out[len(out)-1].Items = append(out[len(out)-1].Items, i)
	}
	// By the clock where it is known, with the small hours at the end of the day. The others keep their place in the order of writing.
	key := func(e Entry) string {
		if e.At == "" {
			return "~"
		}
		if e.At < "05:00" {
			return "3" + e.At
		}
		return "0" + e.At
	}
	slices.SortStableFunc(out, func(a, b Entry) int {
		if c := strings.Compare(a.Day, b.Day); c != 0 {
			return c
		}
		return strings.Compare(key(a), key(b))
	})
	return out, rows.Err()
}

// Item finds one food that was eaten, and the day of it.
func (s *Store) Item(id int64) (i Item, day string, err error) {
	i, err = scan(s.db.QueryRow("SELECT e.day,"+itemCols+" FROM item i JOIN entry e ON e.id=i.entry WHERE i.id=?", id), &day)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNone
	}
	return
}

func (s *Store) SetItem(i Item) error {
	return one(s.db.Exec("UPDATE item SET ("+itemSets+")=(?,?,?,?,?,?,?,?,?,?,?) WHERE id=?", append(i.sets(), i.ID)...))
}

// Settle writes what was found out about an item, unless the owner was faster.
func (s *Store) Settle(i Item) error {
	_, err := s.db.Exec("UPDATE item SET ("+itemSets+")=(?,?,?,?,?,?,?,?,?,?,?) WHERE id=? AND state='look'", append(i.sets(), i.ID)...)
	return err
}

// Replace puts what the AI found in the place of an item. Nothing at all takes it away: it was no food.
func (s *Store) Replace(id int64, with []Item) error {
	return s.tx(func(t *sql.Tx) error {
		var entry, state string
		var gone bool
		if err := t.QueryRow("SELECT entry,state,gone FROM item WHERE id=?", id).Scan(&entry, &state, &gone); err != nil {
			return ErrNone
		}
		if state != "look" || gone { // the owner was faster
			return nil
		}
		if _, err := t.Exec("UPDATE item SET gone=1 WHERE id=?", id); err != nil {
			return err
		}
		for _, i := range with {
			if err := put(t, entry, i); err != nil {
				return err
			}
		}
		return nil
	})
}

func one(r sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNone
	}
	return nil
}

func (s *Store) Gone(id int64, gone bool) error {
	return one(s.db.Exec("UPDATE item SET gone=? WHERE id=?", gone, id))
}

func (s *Store) Entry(id string) (e Entry, err error) {
	err = s.db.QueryRow("SELECT id,day,meal,at,logged,text FROM entry WHERE id=?", id).Scan(&e.ID, &e.Day, &e.Meal, &e.At, &e.Logged, &e.Text)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNone
	}
	return
}

func (s *Store) Move(e Entry) error {
	return one(s.db.Exec("UPDATE entry SET day=?,meal=?,at=? WHERE id=?", e.Day, e.Meal, e.At, e.ID))
}

func (s *Store) EntryGone(id string, gone bool) error {
	return one(s.db.Exec("UPDATE entry SET gone=? WHERE id=?", gone, id))
}

// Waiting lists what the AI was still asked about, for after a restart.
func (s *Store) Waiting() (out []Item, err error) {
	rows, err := s.db.Query("SELECT " + itemCols + " FROM item i JOIN entry e ON e.id=i.entry WHERE i.state='look' AND i.gone=0 AND e.gone=0")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		i, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

type Usual struct {
	Text string  `json:"text"`
	Kcal float64 `json:"kcal"`
}

// Usuals gives what is often eaten at a meal, as it was written, the most frequent first.
func (s *Store) Usuals(meal, since string, most int) (out []Usual, err error) {
	rows, err := s.db.Query(`SELECT MAX(e.text), AVG(k.kcal) FROM entry e
JOIN (SELECT entry, SUM(json_extract(per,'$[0]')*grams/100) kcal, SUM(state<>'') open FROM item WHERE gone=0 GROUP BY entry) k ON k.entry=e.id
WHERE e.gone=0 AND k.open=0 AND e.meal=? AND e.day>=? AND LENGTH(e.text)<=80 AND (SELECT COUNT(*) FROM entry x WHERE x.part=e.part)=1
GROUP BY LOWER(TRIM(e.text)) ORDER BY COUNT(*) DESC, MAX(e.logged) DESC LIMIT ?`, meal, since, most)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out = []Usual{}
	for rows.Next() {
		var u Usual
		if err := rows.Scan(&u.Text, &u.Kcal); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) Learn(m Mine) error {
	b, err := json.Marshal(m.Food)
	if err == nil {
		_, err = s.db.Exec("INSERT INTO mine VALUES (?,?,?) ON CONFLICT(id) DO UPDATE SET food=excluded.food, by=excluded.by", m.ID, string(b), m.By)
	}
	return err
}

func (s *Store) Forget(id string) error { return one(s.db.Exec("DELETE FROM mine WHERE id=?", id)) }

func (s *Store) Mine() (out []Mine, err error) {
	rows, err := s.db.Query("SELECT food,by FROM mine ORDER BY rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var b string
		var m Mine
		if err := rows.Scan(&b, &m.By); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(b), &m.Food); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) Call(name, food string) error {
	_, err := s.db.Exec("INSERT INTO called VALUES (?,?) ON CONFLICT(name) DO UPDATE SET food=excluded.food", strings.ToLower(name), food)
	return err
}

func (s *Store) Weigh(food, unit string, grams float64) (err error) {
	if grams <= 0 {
		_, err = s.db.Exec("DELETE FROM weighs WHERE food=? AND unit=?", food, unit)
	} else {
		_, err = s.db.Exec("INSERT INTO weighs VALUES (?,?,?) ON CONFLICT(food,unit) DO UPDATE SET grams=excluded.grams", food, unit, grams)
	}
	return
}

// Teach hands everything learnt so far to the table.
func (s *Store) Teach(t *food.Table) error {
	mine, err := s.Mine()
	if err != nil {
		return err
	}
	for _, m := range mine {
		t.Learn(m.Food)
	}
	read := func(q string, use func(a, b string, g float64)) error {
		rows, err := s.db.Query(q)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a, b string
			var g float64
			if err := rows.Scan(&a, &b, &g); err != nil {
				return err
			}
			use(a, b, g)
		}
		return rows.Err()
	}
	if err := read("SELECT name,food,0 FROM called ORDER BY rowid", func(a, b string, _ float64) { t.Call(a, b) }); err != nil {
		return err
	}
	return read("SELECT food,unit,grams FROM weighs", t.Weigh)
}

func (s *Store) Get(key string, into any) bool {
	var v string
	return s.db.QueryRow("SELECT value FROM setting WHERE key=?", key).Scan(&v) == nil && json.Unmarshal([]byte(v), into) == nil
}

func (s *Store) Set(key string, v any) error {
	b, err := json.Marshal(v)
	if err == nil {
		_, err = s.db.Exec("INSERT INTO setting VALUES (?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, string(b))
	}
	return err
}

// Backup writes a copy for today, and keeps those of the last 14 days it ran.
func (s *Store) Backup(now time.Time) error {
	dir := filepath.Join(s.dir, "backup")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file := filepath.Join(dir, "thali-"+now.Format(time.DateOnly)+".db")
	if _, err := os.Stat(file); err == nil {
		return nil
	}
	part := file + ".part"
	os.Remove(part)
	if _, err := s.db.Exec("VACUUM INTO ?", filepath.ToSlash(part)); err != nil {
		return err
	}
	if err := os.Rename(part, file); err != nil {
		return err
	}
	old, _ := filepath.Glob(filepath.Join(dir, "thali-*.db"))
	slices.Sort(old)
	for ; len(old) > 14; old = old[1:] {
		os.Remove(old[0])
	}
	return nil
}
