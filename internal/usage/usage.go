// Package usage counts what the Gemini key is used for, and adds what other programs on this computer that use the same key have counted.
//
// Google does not tell a program how much is left: there is no address to ask, and the numbers are not published. So every program writes
// down its own requests and shows them to the others at /usage.json, on this computer only. The limit for a day comes from Google's own
// words, which name it when it is reached, or from the owner, who can read it in Google AI Studio. It is never guessed.
//
// It holds numbers only: no key, no question, no answer.
package usage

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // midnight in California, also on a computer that has no list of time zones
)

const (
	slot  = 1800 // half an hour, so that a day begins at the right place in every time zone
	kept  = 35 * 86400
	fresh = 10 * time.Second // before the others are asked again
	most  = 1_000_000_000
)

const schema = `
CREATE TABLE IF NOT EXISTS usage_slots (slot INTEGER NOT NULL, model TEXT NOT NULL, key TEXT NOT NULL, calls INTEGER NOT NULL DEFAULT 0, sent INTEGER NOT NULL DEFAULT 0, got INTEGER NOT NULL DEFAULT 0, failed INTEGER NOT NULL DEFAULT 0, PRIMARY KEY (slot, model, key));
CREATE TABLE IF NOT EXISTS usage_recent (id INTEGER PRIMARY KEY, at INTEGER NOT NULL, model TEXT NOT NULL, sent INTEGER NOT NULL, got INTEGER NOT NULL, ok INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS usage_limits (key TEXT NOT NULL, model TEXT NOT NULL, most INTEGER, at INTEGER NOT NULL, said TEXT NOT NULL, full INTEGER NOT NULL DEFAULT 0, PRIMARY KEY (key, model));
`

// Book is where it is written down.
type Book struct {
	App    string
	Tint   int           // which colour stands for this program, 1 to 3
	Models []string      // the ones that are asked, best first
	Key    func() string // the Gemini key, or empty
	Others []string      // addresses of the other programs, such as http://127.0.0.1:8000
	Now    func() time.Time

	db    *sql.DB
	mu    sync.Mutex
	feeds map[string]*heard
	asked time.Time
}

type heard struct {
	feed Feed
	at   int64
	up   bool
}

// Feed is what a program tells the others.
type Feed struct {
	V      int              `json:"v"`
	App    string           `json:"app"`
	Tint   int              `json:"tint"`
	Key    string           `json:"key"`
	Keys   []string         `json:"keys"`
	Models []string         `json:"models"`
	Slots  []Slot           `json:"slots"`
	Recent []Recent         `json:"recent"`
	Limits map[string]Limit `json:"limits"`
}

// Slot is half an hour of one model. In JSON it is a list: slot, model, calls, tokens sent, tokens got, failed, which of the keys.
type Slot struct {
	At                       int64
	Model                    string
	Calls, Sent, Got, Failed int64
	Key                      int
}

// Recent is one request: when, model, tokens sent, tokens got, answered.
type Recent struct {
	At        int64
	Model     string
	Sent, Got int64
	OK        bool
}

// Limit is a limit for a day: how many requests or null, when that was heard, from whom, and until when it is reached.
type Limit struct {
	Most *int64
	At   int64
	Said string
	Full int64
}

func (s Slot) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{s.At, s.Model, s.Calls, s.Sent, s.Got, s.Failed, s.Key})
}
func (r Recent) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{r.At, r.Model, r.Sent, r.Got, r.OK})
}
func (l Limit) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{l.Most, l.At, l.Said, l.Full})
}

// list reads a JSON list into the given places, and wants exactly as many.
func list(b []byte, into ...any) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil || len(raw) != len(into) {
		return errors.New("not the agreed list")
	}
	for i, r := range raw {
		if err := json.Unmarshal(r, into[i]); err != nil {
			return err
		}
	}
	return nil
}
func (s *Slot) UnmarshalJSON(b []byte) error {
	return list(b, &s.At, &s.Model, &s.Calls, &s.Sent, &s.Got, &s.Failed, &s.Key)
}
func (r *Recent) UnmarshalJSON(b []byte) error {
	return list(b, &r.At, &r.Model, &r.Sent, &r.Got, &r.OK)
}
func (l *Limit) UnmarshalJSON(b []byte) error { return list(b, &l.Most, &l.At, &l.Said, &l.Full) }

// Open makes its tables in the given database.
func Open(db *sql.DB) (*Book, error) {
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	return &Book{db: db, Now: time.Now, Key: func() string { return "" }, Tint: 1, feeds: map[string]*heard{}}, nil
}

var california = func() *time.Location { l, _ := time.LoadLocation("America/Los_Angeles"); return l }()

// Day says when the present day of Google began, and when the next one begins: midnight in California.
func Day(now time.Time) (began, ends int64) {
	t := now.In(california)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, california).Unix(), time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, california).Unix()
}

var (
	block = regexp.MustCompile(`\{[^{}]*(?:\{[^{}]*\}[^{}]*)*\}`)
	daily = regexp.MustCompile(`"quotaId"\s*:\s*"[^"]*RequestsPerDay`)
	value = regexp.MustCompile(`"quotaValue"\s*:\s*"?(\d{1,9})`)
	whole = regexp.MustCompile(`PerDay|per day|quota_exceeded|daily`)
)

// Refused reads the words of a refusal: whether the limit for the whole day is reached, and what it is, when Google says so.
func Refused(text []byte) (day bool, limit *int64) {
	for _, b := range block.FindAll(text, -1) {
		if daily.Match(b) {
			if m := value.FindSubmatch(b); m != nil {
				n, _ := strconv.ParseInt(string(m[1]), 10, 64)
				limit = &n
			}
		}
	}
	return limit != nil || whole.Match(text), limit
}

// mark tells one key from another. It is not the key, and does not lead to it.
func mark(key string) string {
	if key = strings.TrimSpace(key); key == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])[:12]
}

// Note writes down one request. Those that Google did not answer are counted apart: they cost nothing.
func (b *Book) Note(model string, sent, got int64, ok bool) {
	now, yes := b.Now().Unix(), 0
	if ok {
		yes = 1
	}
	b.db.Exec("INSERT INTO usage_slots (slot, model, key, calls, sent, got, failed) VALUES (?,?,?,?,?,?,?) ON CONFLICT (slot, model, key) DO UPDATE SET calls=calls+excluded.calls, sent=sent+excluded.sent, got=got+excluded.got, failed=failed+excluded.failed", now/slot, model, mark(b.Key()), yes, sent, got, 1-yes)
	b.db.Exec("INSERT INTO usage_recent (at, model, sent, got, ok) VALUES (?,?,?,?,?)", now, model, sent, got, yes)
	b.db.Exec("DELETE FROM usage_recent WHERE id <= (SELECT MAX(id) FROM usage_recent) - 40")
	b.db.Exec("DELETE FROM usage_slots WHERE slot < ?", (now-kept)/slot)
}

// UsedUp is what Google says when the day's limit is reached.
func (b *Book) UsedUp(model string, limit *int64) {
	now, at := b.Now(), int64(0)
	if limit != nil {
		at = now.Unix()
	}
	_, ends := Day(now)
	b.db.Exec("INSERT INTO usage_limits (key, model, most, at, said, full) VALUES (?,?,?,?,'google',?) ON CONFLICT (key, model) DO UPDATE SET full=excluded.full", mark(b.Key()), model, limit, at, ends)
	if limit != nil {
		b.db.Exec("UPDATE usage_limits SET most=?, at=?, said='google' WHERE key=? AND model=?", *limit, at, mark(b.Key()), model)
	}
}

// SetLimits keeps what the owner read in Google AI Studio. Nil: not known.
func (b *Book) SetLimits(limits map[string]*int64) error {
	b.mu.Lock()
	key := b.key()
	b.mu.Unlock()
	for m, n := range limits {
		if m == "" || len(m) > 60 || n != nil && (*n < 0 || *n > most) || len(limits) > 20 {
			return errors.New("a limit is a number, such as 250")
		}
	}
	for m, n := range limits {
		if _, err := b.db.Exec("INSERT INTO usage_limits (key, model, most, at, said) VALUES (?,?,?,?,'you') ON CONFLICT (key, model) DO UPDATE SET most=excluded.most, at=excluded.at, said='you'", key, m, n, b.Now().Unix()); err != nil {
			return err
		}
	}
	return nil
}

// key is the one the page is about: this program's own, or the one the others use when this one has none.
func (b *Book) key() string {
	if k := mark(b.Key()); k != "" {
		return k
	}
	for _, a := range b.Others {
		if h := b.feeds[a]; h != nil && h.feed.Key != "" {
			return h.feed.Key
		}
	}
	return ""
}

// rows reads all of an answer before anything else is asked: there is only one connection.
func rows[T any](db *sql.DB, scan func(*sql.Rows, *T) error, query string, args ...any) ([]T, error) {
	r, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := []T{}
	for r.Next() {
		var x T
		if err := scan(r, &x); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, r.Err()
}

func (b *Book) own(key string) (Feed, error) {
	f := Feed{V: 1, App: b.App, Tint: b.Tint, Key: mark(b.Key()), Keys: []string{}, Models: b.Models, Limits: map[string]Limit{}}
	var err error
	if f.Slots, err = rows(b.db, func(r *sql.Rows, s *Slot) error {
		var k string
		if err := r.Scan(&s.At, &s.Model, &k, &s.Calls, &s.Sent, &s.Got, &s.Failed); err != nil {
			return err
		}
		if s.Key = slices.Index(f.Keys, k); s.Key < 0 {
			f.Keys, s.Key = append(f.Keys, k), len(f.Keys)
		}
		return nil
	}, "SELECT slot, model, key, calls, sent, got, failed FROM usage_slots ORDER BY slot"); err != nil {
		return f, err
	}
	if f.Recent, err = rows(b.db, func(r *sql.Rows, x *Recent) error { return r.Scan(&x.At, &x.Model, &x.Sent, &x.Got, &x.OK) }, "SELECT at, model, sent, got, ok FROM usage_recent ORDER BY id DESC"); err != nil {
		return f, err
	}
	_, err = rows(b.db, func(r *sql.Rows, l *Limit) error {
		var m string
		err := r.Scan(&m, &l.Most, &l.At, &l.Said, &l.Full)
		f.Limits[m] = *l
		return err
	}, "SELECT model, most, at, said, full FROM usage_limits WHERE key=?", key)
	return f, err
}

// Own is what the other programs may read.
func (b *Book) Own() (Feed, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.own(b.key())
}

var client = &http.Client{Timeout: 1500 * time.Millisecond, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func ask(ctx context.Context, address string) (f Feed, ok bool) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/usage.json", nil)
	if err != nil {
		return f, false
	}
	res, err := client.Do(r)
	if err != nil {
		return f, false
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&f) != nil || f.V != 1 || strings.TrimSpace(f.App) == "" || len([]rune(f.App)) > 30 {
		return f, false
	}
	f.Tint = min(3, max(1, f.Tint))
	for _, s := range f.Slots { // numbers that cannot be are not added to the others
		if min(s.At, s.Calls, s.Sent, s.Got, s.Failed) < 0 || max(s.Calls, s.Sent, s.Got, s.Failed) > most*10 {
			return f, false
		}
	}
	return f, true
}

// listen asks the other programs, at most every few seconds. What one said last stays when it does not answer.
func (b *Book) listen(ctx context.Context) {
	if time.Since(b.asked) < fresh {
		return
	}
	type said struct {
		feed Feed
		ok   bool
	}
	got := make([]said, len(b.Others))
	var wg sync.WaitGroup
	for i, a := range b.Others {
		wg.Go(func() { got[i].feed, got[i].ok = ask(ctx, a) })
	}
	wg.Wait()
	for i, a := range b.Others {
		if got[i].ok {
			b.feeds[a] = &heard{got[i].feed, b.Now().Unix(), true}
		} else if h := b.feeds[a]; h != nil {
			h.up = false
		}
	}
	b.asked = time.Now()
}

// View is what the page shows.
type View struct {
	Now    int64     `json:"now"`
	Began  int64     `json:"began"`
	Ends   int64     `json:"ends"`
	Slot   int64     `json:"slot"`
	Apps   []App     `json:"apps"`
	Models []*Model  `json:"models"`
	Used   int64     `json:"used"`
	AnyKey bool      `json:"any_key"`
	Left   *int64    `json:"left"`
	Most   *int64    `json:"most"`
	No     int       `json:"unknown"`
	Rows   [][]int64 `json:"rows"`
	Recent []Call    `json:"recent"`
	Since  int64     `json:"since"`
}

type App struct {
	Name  string `json:"name"`
	Tint  int    `json:"tint"`
	Me    bool   `json:"me"`
	Up    bool   `json:"up"`
	Heard int64  `json:"heard"`
	Key   string `json:"key"` // same, other, none
}

type Model struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Used int64  `json:"used"`
	Sent int64  `json:"sent"`
	Got  int64  `json:"got"`
	Most *int64 `json:"most"`
	Said string `json:"said"`
	Left *int64 `json:"left"`
	Full bool   `json:"full"`
}

type Call struct {
	At    int64  `json:"at"`
	App   int    `json:"app"`
	Model string `json:"model"`
	Sent  int64  `json:"sent"`
	Got   int64  `json:"got"`
	OK    bool   `json:"ok"`
}

func title(id string) string {
	words := strings.Split(strings.TrimPrefix(id, "gemini-"), "-")
	for i, w := range words {
		if w != "" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.ReplaceAll(strings.Join(words, " "), "Flash Lite", "Flash-Lite")
}

// All asks the others and adds everything up.
func (b *Book) All(ctx context.Context) (*View, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.listen(ctx)
	now, key := b.Now().Unix(), b.key()
	began, ends := Day(b.Now())
	v := &View{Now: now, Began: began, Ends: ends, Slot: slot, Apps: []App{}, Models: []*Model{}, AnyKey: key != "", Rows: [][]int64{}, Recent: []Call{}, Since: now}
	mine, err := b.own(key)
	if err != nil {
		return nil, err
	}
	all := []*heard{{mine, now, true}}
	for _, a := range b.Others {
		if h := b.feeds[a]; h != nil {
			all = append(all, h)
		}
	}
	slices.SortStableFunc(all[1:], func(x, y *heard) int { return cmp.Compare(x.feed.App, y.feed.App) })
	model := func(id string) *Model {
		for _, m := range v.Models {
			if m.ID == id {
				return m
			}
		}
		m := &Model{ID: id, Name: title(id)}
		v.Models = append(v.Models, m)
		return m
	}
	limits, sums := map[string]Limit{}, map[[2]int64][]int64{}
	for n, h := range all {
		f, whose := h.feed, "other"
		if f.Key == "" {
			whose = "none"
		} else if f.Key == key {
			whose = "same"
			for _, m := range f.Models {
				model(m)
			}
			for m, l := range f.Limits { // the newest word counts, whichever program heard it
				had := limits[m]
				full := max(had.Full, l.Full)
				if l.At > had.At {
					had = l
				}
				had.Full = full
				limits[m] = had
			}
		}
		v.Apps = append(v.Apps, App{f.App, f.Tint, n == 0, h.up, h.at, whose})
		for _, s := range f.Slots {
			at := [2]int64{s.At, int64(n)}
			if sums[at] == nil {
				sums[at] = make([]int64, 4)
			}
			for i, x := range []int64{s.Calls, s.Sent, s.Got, s.Failed} {
				sums[at][i] += x
			}
			if s.Key >= 0 && s.Key < len(f.Keys) && f.Keys[s.Key] == key && s.At*slot >= began {
				m := model(s.Model)
				m.Used, m.Sent, m.Got = m.Used+s.Calls, m.Sent+s.Sent, m.Got+s.Got
			}
		}
		for _, r := range f.Recent {
			v.Recent = append(v.Recent, Call{r.At, n, r.Model, r.Sent, r.Got, r.OK})
		}
	}
	for _, m := range v.Models {
		l := limits[m.ID]
		m.Most, m.Full = l.Most, l.Full > now
		if l.Most != nil {
			m.Said = l.Said
		}
		v.Used += m.Used
		if m.Most == nil && !m.Full {
			v.No++
			continue
		}
		left, limit := int64(0), m.Used
		if m.Most != nil {
			limit = *m.Most
			if !m.Full {
				left = max(0, *m.Most-m.Used)
			}
		}
		m.Left = &left
		if v.Left == nil {
			v.Left, v.Most = new(int64), new(int64)
		}
		*v.Left, *v.Most = *v.Left+left, *v.Most+limit
	}
	for at, s := range sums {
		v.Rows = append(v.Rows, append([]int64{at[0], at[1]}, s...))
		v.Since = min(v.Since, at[0]*slot)
	}
	slices.SortFunc(v.Rows, func(x, y []int64) int { return cmp.Or(cmp.Compare(x[0], y[0]), cmp.Compare(x[1], y[1])) })
	slices.SortStableFunc(v.Recent, func(x, y Call) int { return cmp.Compare(y.At, x.At) })
	v.Recent = v.Recent[:min(30, len(v.Recent))]
	return v, nil
}

// Here says whether a request comes from a program on this computer. What comes through Tailscale has another name, and is marked.
func Here(r *http.Request) bool {
	if !strings.HasPrefix(r.Host, "127.0.0.1:") {
		return false
	}
	for h := range r.Header {
		if h = strings.ToLower(h); strings.HasPrefix(h, "x-forwarded") || strings.HasPrefix(h, "tailscale-") || h == "forwarded" {
			return false
		}
	}
	return true
}
