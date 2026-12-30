// Package web is the app: the page, and what the page asks for.
package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"thali/internal/ai"
	"thali/internal/food"
	"thali/internal/label"
	"thali/internal/parse"
	"thali/internal/store"
	"thali/internal/usage"
)

//go:embed static
var files embed.FS

type Server struct {
	Host, Port string // the address on Tailscale
	Owner      string // the only account that may open it
	Local      bool   // on this computer only, to try it
	Version    string
	Build      string
	Store      *store.Store
	Table      *food.Table
	Brain      *ai.Brain
	Labels     *label.Shelf // what is printed on packs, or nil
	Usage      *usage.Book  // what Gemini was asked, by this program and by others that share the key
	Default    ai.Keys      // from the environment, until one is entered in Settings
	Apps       string       // a page with the owner's other apps, for a link in Settings; usually empty
	Told       func() any   // how it went with new versions; may be nil

	mu    sync.Mutex
	watch map[chan string]bool
	busy  sync.WaitGroup

	began, changes atomic.Int64 // see rev
}

var meals = []string{"breakfast", "lunch", "snacks", "dinner"}

const csp = "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; connect-src 'self'; img-src 'self'; manifest-src 'self'; worker-src 'self'; frame-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

type problem struct {
	code int
	text string
}

func (p problem) Error() string { return p.text }

func bad(text string) error { return problem{400, text} }

func (s *Server) allowed(r *http.Request) bool {
	host := strings.ToLower(r.Host)
	if s.Local {
		return strings.HasPrefix(host, "127.0.0.1:") || strings.HasPrefix(host, "localhost:")
	}
	login := r.Header.Values("Tailscale-User-Login")
	return host == s.Host+":"+s.Port && r.Header.Get("Tailscale-Funnel-Request") == "" && len(login) == 1 && s.Owner != "" && strings.EqualFold(login[0], s.Owner)
}

// own says whether a change comes from the app's own page. Websites cannot set this header without being asked, and send their own Origin.
func (s *Server) own(r *http.Request) bool {
	o := r.Header.Get("Origin")
	return r.Header.Get("X-Thali") == "1" && (o == "" || o == "https://"+s.Host+":"+s.Port || s.Local && o == "http://"+r.Host)
}

// worker is sw.js with the mark of these files in it, so that phones notice every new version.
func worker(static fs.FS) []byte {
	sum := sha256.New()
	fs.WalkDir(static, ".", func(name string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := fs.ReadFile(static, name)
			fmt.Fprintf(sum, "%s %d\n", name, len(b))
			sum.Write(b)
		}
		return nil
	})
	b, _ := fs.ReadFile(static, "sw.js")
	return bytes.ReplaceAll(b, []byte("@BUILD@"), []byte(hex.EncodeToString(sum.Sum(nil))[:12]))
}

func (s *Server) Handler() http.Handler {
	static, _ := fs.Sub(files, "static")
	page, sw := http.FileServerFS(static), worker(static)
	api := http.NewServeMux()
	on := func(path string, do func(*http.Request) (any, error)) {
		api.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			out, err := do(r)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			if err != nil {
				p := problem{500, "Something went wrong on the server."}
				if !errors.As(err, &p) {
					if errors.Is(err, store.ErrNone) {
						p = problem{404, "That is not there any more."}
					} else {
						log.Print(path, ": ", err)
					}
				}
				w.WriteHeader(p.code)
				out = map[string]string{"error": p.text}
			}
			json.NewEncoder(w).Encode(out)
		})
	}
	on("GET /api/day", s.day)
	on("GET /api/days", s.days)
	on("POST /api/parse", s.read)
	on("POST /api/log", s.log)
	on("PATCH /api/item/{id}", s.change)
	on("DELETE /api/item/{id}", s.itemGone(true))
	on("POST /api/item/{id}/back", s.itemGone(false))
	on("PATCH /api/entry/{id}", s.move)
	on("DELETE /api/entry/{id}", s.entryGone(true))
	on("POST /api/entry/{id}/back", s.entryGone(false))
	on("GET /api/foods", s.search)
	on("GET /api/food/{id}", s.food)
	on("POST /api/foods", s.learn)
	on("GET /api/settings", s.settings)
	on("PUT /api/targets", s.setTargets)
	on("PUT /api/ai", s.setAI)
	on("GET /api/usage", s.usage)
	on("PUT /api/usage", s.setLimits)
	api.HandleFunc("GET /api/live", s.live)
	api.HandleFunc("GET /api/diary.csv", s.export)
	api.HandleFunc("GET /api/item/{id}/searches", s.searches)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		for k, v := range map[string]string{"Content-Security-Policy": csp, "X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY", "Referrer-Policy": "no-referrer", "Cross-Origin-Opener-Policy": "same-origin", "Cross-Origin-Resource-Policy": "same-origin", "Cache-Control": "no-cache"} {
			h.Set(k, v)
		}
		if r.URL.Path == "/healthz" {
			h.Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"ok": true, "app": "thali", "version": s.Version, "build": s.Build})
			return
		}
		if r.URL.Path == "/usage.json" && r.Method == http.MethodGet && usage.Here(r) { // numbers for the other programs on this computer
			own, err := s.Usage.Own()
			if err != nil {
				http.Error(w, "Not now", http.StatusServiceUnavailable)
				return
			}
			h.Set("Content-Type", "application/json")
			h.Set("Cache-Control", "no-store")
			json.NewEncoder(w).Encode(own)
			return
		}
		read := r.Method == http.MethodGet || r.Method == http.MethodHead
		if !s.allowed(r) || !read && !s.own(r) {
			h.Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]string{"error": "Only the owner's own devices can open this."})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
			api.ServeHTTP(w, r)
			return
		}
		if !read {
			http.Error(w, "Not found", http.StatusNotFound)
			return
		}
		if r.URL.Path == "/sw.js" {
			h.Set("Content-Type", "text/javascript; charset=utf-8")
			w.Write(sw)
			return
		}
		page.ServeHTTP(w, r)
	})
}

// ---- telling the other devices

func (s *Server) tell(day string) {
	s.changes.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.watch {
		select {
		case c <- day:
		default: // it will look again when it wakes up
		}
	}
}

func (s *Server) live(w http.ResponseWriter, r *http.Request) {
	c := make(chan string, 8)
	s.mu.Lock()
	if s.watch == nil {
		s.watch = map[chan string]bool{}
	}
	if len(s.watch) >= 40 {
		s.mu.Unlock()
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	s.watch[c] = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.watch, c); s.mu.Unlock() }()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	ctl := http.NewResponseController(w)
	send := func(text string) bool {
		ctl.SetWriteDeadline(time.Now().Add(20 * time.Second))
		_, err := io.WriteString(w, text)
		return err == nil && ctl.Flush() == nil
	}
	if !send("retry: 3000\n\n") {
		return
	}
	beat := time.NewTicker(25 * time.Second)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case day := <-c:
			if !send("data: " + day + "\n\n") {
				return
			}
		case <-beat.C:
			if !send(": still here\n\n") {
				return
			}
		}
	}
}

// ---- a day

// rev numbers what the pages get, because an older answer can arrive after a newer one. The first number is this run of the program: after a restart they start again.
func (s *Server) rev() [2]int64 {
	s.began.CompareAndSwap(0, time.Now().UnixMilli())
	return [2]int64{s.began.Load(), s.changes.Load()}
}

type itemView struct {
	store.Item
	N       food.Nutrients `json:"n"`
	Options []option       `json:"options,omitempty"`  // when only the owner knows which
	Shows   bool           `json:"searches,omitempty"` // Google's searches belong beside it
}

type option struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	Kcal float64 `json:"kcal"` // in the usual amount
	Per  string  `json:"per"`  // "1 katori"
}

type entryView struct {
	store.Entry
	Items []itemView `json:"items"`
}

type mealView struct {
	ID      string         `json:"id"`
	Entries []entryView    `json:"entries"`
	Sum     food.Nutrients `json:"sum"`
}

var dayForm = regexp.MustCompile(`^\d{4}-\d\d-\d\d$`)

func oneDay(v string) (string, error) {
	if t, err := time.Parse(time.DateOnly, v); err != nil || !dayForm.MatchString(v) || t.Year() < 2020 || t.Year() > 2100 {
		return "", bad("That is no day.")
	}
	return v, nil
}

func (s *Server) options(raw string) (out []option) {
	for _, h := range s.Table.Search(raw, 4) {
		if h.Score < 0.3 {
			continue
		}
		g, u := s.Table.Weight(h.Food, 1, "")
		out = append(out, option{h.Food.ID, h.Food.Name, h.Food.Per[food.Kcal] * g / 100, "1 " + u})
	}
	return
}

func (s *Server) view(day string) (any, error) {
	rev := s.rev() // before it is read: what is written meanwhile gets a number of its own
	list, err := s.Store.Days(day, day)
	if err != nil {
		return nil, err
	}
	byMeal := map[string]*mealView{}
	out := make([]*mealView, len(meals))
	for i, m := range meals {
		out[i] = &mealView{ID: m, Entries: []entryView{}}
		byMeal[m] = out[i]
	}
	var all []food.Nutrients
	per := map[string][]food.Nutrients{}
	for _, e := range list {
		v := entryView{Entry: e}
		for _, i := range e.Items {
			iv := itemView{Item: i, N: i.Per.Of(i.Grams), Shows: i.Web != nil && i.Web.Searches != ""}
			if i.State == "ask" {
				iv.Options = s.options(i.Raw)
			}
			if i.State != "ask" && i.State != "look" {
				all = append(all, iv.N)
				per[e.Meal] = append(per[e.Meal], iv.N)
			}
			v.Items = append(v.Items, iv)
		}
		if m := byMeal[e.Meal]; m != nil {
			m.Entries = append(m.Entries, v)
		}
	}
	for _, m := range out {
		m.Sum, _ = food.Totals(per[m.ID])
	}
	sum, known := food.Totals(all)
	t := s.targets()
	return map[string]any{"rev": rev, "day": day, "meals": out, "sum": sum, "known": known, "targets": t, "needs": needs(t.Sex, t.Fib)}, nil
}

func (s *Server) day(r *http.Request) (any, error) {
	d, err := oneDay(r.URL.Query().Get("d"))
	if err != nil {
		return nil, err
	}
	return s.view(d)
}

type daySum struct {
	Day   string          `json:"day"`
	Sum   food.Nutrients  `json:"sum"`
	Known [food.N]float64 `json:"known"`
	Meals int             `json:"meals"`
}

func (s *Server) days(r *http.Request) (any, error) {
	q := r.URL.Query()
	from, err := oneDay(q.Get("from"))
	if err != nil {
		return nil, err
	}
	to, err := oneDay(q.Get("to"))
	if err != nil {
		return nil, err
	}
	a, _ := time.Parse(time.DateOnly, from)
	if b, _ := time.Parse(time.DateOnly, to); b.Before(a) || b.Sub(a) > 370*24*time.Hour {
		return nil, bad("That is too long a time.")
	}
	list, err := s.Store.Days(from, to)
	if err != nil {
		return nil, err
	}
	out := []daySum{}
	for len(list) > 0 {
		n := 0
		var all []food.Nutrients
		seen := map[string]bool{}
		for ; n < len(list) && list[n].Day == list[0].Day; n++ {
			seen[list[n].Meal] = true
			for _, i := range list[n].Items {
				if i.State != "ask" && i.State != "look" {
					all = append(all, i.Per.Of(i.Grams))
				}
			}
		}
		d := daySum{Day: list[0].Day, Meals: len(seen)}
		d.Sum, d.Known = food.Totals(all)
		out = append(out, d)
		list = list[n:]
	}
	t := s.targets()
	return map[string]any{"days": out, "targets": t, "needs": needs(t.Sex, t.Fib)}, nil
}

// ---- writing something down

type said struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Now  string `json:"now"`  // the clock of the phone: 2026-12-27T14:45
	Meal string `json:"meal"` // chosen by hand
	Day  string `json:"day"`  // the day that is open, when it is not today
}

var again = regexp.MustCompile(`(?i)^\W*(?:had |ate )?(?:the )?(?:same|repeat|wahi|vahi|same to same)\b.*\b(?:yesterday|kal|last)\b.*$`)

func (s *Server) understand(r *http.Request) (q said, m parse.Message, now time.Time, err error) {
	if err = json.NewDecoder(r.Body).Decode(&q); err != nil {
		return q, m, now, bad("Not understood.")
	}
	if now, err = time.Parse("2006-01-02T15:04", q.Now); err != nil {
		return q, m, now, bad("The phone did not say what time it is.")
	}
	if q.Text = strings.TrimSpace(q.Text); len([]rune(q.Text)) > 1000 {
		return q, m, now, bad("That is a long message. Send it in two parts.")
	}
	if q.Meal != "" && !slices.Contains(meals, q.Meal) {
		return q, m, now, bad("There is no such meal.")
	}
	today := parse.DayOf(now)
	if q.Day != "" {
		if q.Day, err = oneDay(q.Day); err != nil {
			return
		}
	}
	if again.MatchString(q.Text) {
		m, err = s.yesterday(q, now)
	}
	if err == nil && len(m.Entries) == 0 {
		m = parse.Parse(s.Table, q.Text, now)
	}
	for i := range m.Entries {
		e := &m.Entries[i]
		if q.Meal != "" && len(m.Entries) == 1 && e.Meal != q.Meal {
			e.Meal = q.Meal
			if e.At == now.Format("15:04") && parse.MealAt(now.Hour()*60+now.Minute()) != q.Meal {
				e.At = "" // eaten at another time than now, and nobody said when
			}
		}
		if q.Day != "" && q.Day != today && e.Day == today { // written into the day that is open
			e.Day = q.Day
			if e.At == now.Format("15:04") {
				e.At = ""
			}
		}
	}
	return
}

// yesterday repeats a meal: "same as yesterday".
func (s *Server) yesterday(q said, now time.Time) (m parse.Message, err error) {
	meal := q.Meal
	for _, w := range food.Words(q.Text) {
		if slices.Contains(meals, w) {
			meal = w
		}
	}
	if meal == "" {
		meal = parse.MealAt(now.Hour()*60 + now.Minute())
	}
	day := parse.DayOf(now)
	before := parse.DayOf(now.AddDate(0, 0, -1))
	list, err := s.Store.Days(before, before)
	if err != nil {
		return m, err
	}
	e := parse.Entry{Day: day, Meal: meal}
	if parse.MealAt(now.Hour()*60+now.Minute()) == meal {
		e.At = now.Format("15:04")
	}
	for _, x := range list {
		for _, i := range x.Items {
			if f := s.Table.Get(i.Food); x.Meal == meal && f != nil && i.State == "" {
				e.Items = append(e.Items, parse.Item{Raw: i.Raw, Food: f, Qty: i.Qty, Unit: i.Unit, Grams: i.Grams, Score: 1, Said: true, Claim: i.Said, Exact: &i.Per})
			}
		}
	}
	if len(e.Items) > 0 {
		m.Entries = []parse.Entry{e}
	}
	return m, nil
}

type previewItem struct {
	Raw   string          `json:"raw"`
	Name  string          `json:"name,omitempty"`
	Qty   float64         `json:"qty"`
	Unit  string          `json:"unit"`
	Grams float64         `json:"grams"`
	N     *food.Nutrients `json:"n"`
	Sure  bool            `json:"sure"`
	Look  bool            `json:"look,omitempty"` // somebody will be asked about it
}

// read shows what a message would become, while it is still being typed.
func (s *Server) read(r *http.Request) (any, error) {
	_, m, now, err := s.understand(r)
	if err != nil {
		return nil, err
	}
	type entry struct {
		Meal  string        `json:"meal"`
		Day   string        `json:"day"`
		At    string        `json:"at"`
		Items []previewItem `json:"items"`
	}
	out := []entry{}
	var all []food.Nutrients
	_, off := s.Brain.State()
	for _, e := range m.Entries {
		v := entry{Meal: e.Meal, Day: e.Day, At: e.At}
		for _, i := range e.Items {
			p := previewItem{Raw: i.Raw, Qty: i.Qty, Unit: i.Unit, Grams: i.Grams, Sure: i.Score >= parse.Sure}
			p.Look = !p.Sure && (off == "" || s.packed(i.Raw))
			if i.Food != nil {
				n := i.Per().Of(i.Grams)
				p.Name, p.N = i.Food.Name, &n
				all = append(all, n)
			} else if len(i.Claim) > 0 {
				n := only(i.Claim, 100)
				p.N = &n
				all = append(all, n)
			}
			v.Items = append(v.Items, p)
		}
		out = append(out, v)
	}
	sum, _ := food.Totals(all)
	return map[string]any{"entries": out, "sum": sum, "today": parse.DayOf(now)}, nil
}

var idForm = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)

func (s *Server) log(r *http.Request) (any, error) {
	q, m, now, err := s.understand(r)
	if err != nil {
		return nil, err
	}
	if !idForm.MatchString(q.ID) {
		return nil, bad("Not understood.")
	}
	if len(m.Entries) == 0 {
		return nil, bad("There is no food in that message.")
	}
	_, off := s.Brain.State()
	var list []store.Entry
	look := false
	for n, e := range m.Entries {
		x := store.Entry{ID: q.ID + "-" + strconv.Itoa(n), Day: e.Day, Meal: e.Meal, At: e.At, Logged: time.Now().UnixMilli(), Text: q.Text}
		for _, i := range e.Items {
			it := store.Item{Name: i.Raw, Raw: i.Raw, Qty: i.Qty, Unit: i.Unit, Grams: i.Grams, Said: i.Claim}
			if i.Food != nil {
				it.Name, it.Food, it.Per, it.Guess = i.Food.Name, i.Food.ID, i.Per(), strings.HasPrefix(i.Food.ID, "ai-")
			}
			switch {
			case i.Food != nil && i.Score >= parse.Sure:
			case off == "" || s.packed(i.Raw):
				it.State, it.Unit, look = "look", i.Own, true
			default:
				s.alone(&it)
			}
			x.Items = append(x.Items, it)
		}
		list = append(list, x)
	}
	fresh, err := s.Store.Log(q.ID, list)
	if err != nil {
		return nil, err
	}
	if fresh && look {
		s.busy.Add(1)
		go func() { defer s.busy.Done(); s.lookUp(q.Text) }()
	}
	day := list[0].Day
	for _, e := range list {
		s.tell(e.Day)
	}
	v, err := s.view(day)
	return map[string]any{"day": v, "today": parse.DayOf(now)}, err
}

// Resume asks again about what was open when the program stopped.
func (s *Server) Resume() { s.lookUp("") }

// Wait returns when nobody is being asked any more.
func (s *Server) Wait() { s.busy.Wait() }

var asking sync.Mutex

// lookUp finds out about everything that waits for it: on labels first, then from the AI.
func (s *Server) lookUp(text string) {
	asking.Lock()
	defer asking.Unlock()
	wait, err := s.Store.Waiting()
	if err != nil {
		return
	}
	if wait = s.readLabels(wait); len(wait) == 0 {
		return
	}
	parts := []ai.Asked{}
	for _, i := range wait {
		a := ai.Asked{Said: i.Raw, Qty: i.Qty, Unit: i.Unit, Holds: i.Said}
		for _, h := range s.Table.Search(i.Raw, 8) {
			if h.Score > 0.35 {
				a.Likely = append(a.Likely, h.Food)
			}
		}
		if f := s.Table.Get(i.Food); f != nil && !slices.Contains(a.Likely, f) {
			a.Likely = append(a.Likely, f)
		}
		parts = append(parts, a)
		if text == "" {
			text = i.Raw
		} else if !strings.Contains(strings.ToLower(text), i.Raw) {
			text += "\n" + i.Raw
		}
	}
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Minute)
	defer stop()
	found, from, err := s.Brain.Ask(ctx, text, parts)
	if err != nil {
		log.Print("the AI: ", err)
	}
	for n, i := range wait {
		if err != nil || len(found[n]) == 0 { // or the AI says it is no food. The owner has the last word.
			if f := s.Table.Get(i.Food); f != nil && err != nil {
				_, i.Unit = s.Table.Weight(f, i.Qty, i.Unit)
			} else {
				i.Food = ""
			}
			s.alone(&i)
			s.Store.Settle(i)
			continue
		}
		var with []store.Item
		for _, f := range found[n] {
			it := store.Item{Name: f.Name, Food: f.ID, Raw: i.Raw, Qty: f.Qty, Unit: f.Unit, Grams: f.Grams, Per: f.Per, State: "near", Guess: f.ID == "" || strings.HasPrefix(f.ID, "ai-")}
			if len(found[n]) > 1 {
				it.Raw = f.Name // what was said does not mean this one alone
			} else {
				it.Said = i.Said
				believe(&it)
			}
			if from != nil && f.ID == "" {
				it.Web = &store.Web{Searches: from.Searches}
				for _, x := range from.Sites {
					it.Web.Sites = append(it.Web.Sites, store.Site(x))
				}
			}
			with = append(with, it)
		}
		if err := s.Store.Replace(i.ID, with); err != nil {
			log.Print("the AI: ", err)
		}
	}
	s.tellOf(wait)
}

// alone settles a food when nobody else can be asked: by what the owner said is in it, by the closest one of the table, or not at all.
func (s *Server) alone(i *store.Item) {
	if s.Table.Get(i.Food) != nil {
		i.State = "near"
		return
	}
	i.State = "ask"
	if _, ok := i.Said["kcal"]; !ok || !(i.Qty > 0) {
		return
	}
	i.State, i.Grams = "", 100*i.Qty // nobody knows how much it weighed, and it does not matter
	if i.Unit == "g" || i.Unit == "ml" {
		i.Grams = i.Qty
	} else if i.Unit == "" {
		i.Unit = "portion"
	}
	i.Per = only(i.Said, i.Grams)
	s.keep(i, "Numbers from you")
}

// only is a food of which nothing is known but what the owner said.
func only(c food.Claim, grams float64) (per food.Nutrients) {
	for k := range per {
		per[k] = math.NaN()
		if v, ok := c[food.Keys[k]]; ok {
			per[k] = v * 100 / grams
		}
	}
	return
}

// believe puts what the owner said in the place of what was found, as far as it can be true.
func believe(i *store.Item) {
	if per, grams, ok := i.Said.On(i.Per, i.Grams, i.Unit == "g" || i.Unit == "ml"); ok && grams <= parse.Most {
		i.Per, i.Grams = per, grams
	}
}

func (s *Server) tellOf(list []store.Item) {
	days := map[string]bool{}
	for _, i := range list {
		if _, day, err := s.Store.Item(i.ID); err == nil && !days[day] {
			days[day] = true
			s.tell(day)
		}
	}
}

// packed says whether this may be a product with a label that can be looked up now.
func (s *Server) packed(raw string) bool {
	return s.Labels != nil && s.Labels.Open() && label.Worth(parse.Bare(raw), s.Table.Common)
}

// readLabels looks for the packaged foods among these, and gives back what it did not find.
func (s *Server) readLabels(wait []store.Item) (rest []store.Item) {
	type answer struct {
		list []label.Product
		sure bool
	}
	got := make([]answer, len(wait))
	var all sync.WaitGroup
	few := make(chan bool, 4)
	for n, i := range wait {
		if !s.packed(i.Raw) {
			continue
		}
		all.Add(1)
		go func() {
			defer all.Done()
			few <- true
			defer func() { <-few }()
			l, sure, err := s.Labels.Find(context.Background(), parse.Bare(i.Raw), s.Table.Common)
			if err != nil {
				log.Print("labels: ", err)
			}
			got[n] = answer{l, sure}
		}()
	}
	all.Wait()
	var done []store.Item
	for n, i := range wait {
		a := got[n]
		if len(a.list) == 0 {
			rest = append(rest, i)
			continue
		}
		done = append(done, i)
		like := s.Table.Get(i.Food)
		f := s.shelve(a.list[0], like, i.Raw, a.sure)
		it := store.Item{ID: i.ID, Name: f.Name, Food: f.ID, Raw: i.Raw, Qty: i.Qty, Unit: i.Unit, Per: f.Per}
		has := i.Unit == "" || i.Unit == "g" || i.Unit == "ml" || slices.ContainsFunc(f.Units, func(u food.Unit) bool { return u.Name == i.Unit })
		if !has && !(a.list[0].Liquid || f.Per[food.Kcal] < 250) && slices.Contains([]string{"bowl", "katori", "plate", "cup", "glass", "mug"}, i.Unit) {
			it.Unit, a.sure = "", false // a bowl of dry muesli is not 230 g of it
		}
		if it.Unit == "" && it.Qty > 1 && like != nil && len(like.Units) > 0 && like.Units[0].Name == "piece" && slices.ContainsFunc(f.Units, func(u food.Unit) bool { return u.Name == "piece" }) {
			it.Unit = "piece" // "good day 4" are biscuits, not packets
		}
		var as string
		it.Grams, as = s.Table.Weight(f, it.Qty, it.Unit)
		if it.Unit != "" && as != it.Unit { // it was said in something that says nothing here
			a.sure = false
		}
		it.Unit = as
		if it.Grams > parse.Most {
			it.Qty, it.Unit, a.sure = 1, "", false
			it.Grams, it.Unit = s.Table.Weight(f, 1, "")
		}
		if had := it.Per.Of(it.Grams); len(i.Said) > 0 {
			it.Said = i.Said
			believe(&it)
			for k, v := range i.Said { // another flavour, or another pack
				if h := had[slices.Index(food.Keys, k)]; math.Abs(h-v) > 0.3*v+1 {
					a.sure = false
				}
			}
		}
		if !a.sure {
			it.State = "near"
			names := map[string]bool{f.Name: true}
			for _, p := range a.list[1:] { // the other flavours, to choose from
				if len(names) < 5 && !names[p.Name] {
					names[p.Name] = true
					s.shelve(p, like, "", false)
				}
			}
		}
		if err := s.Store.Settle(it); err != nil {
			log.Print("labels: ", err)
		}
	}
	s.tellOf(done)
	return
}

// shelve keeps a label as a food. When it is surely what was meant, those words mean it from now on.
func (s *Server) shelve(p label.Product, like *food.Food, raw string, sure bool) *food.Food {
	x := p.Food
	x.Units = p.Units(like)
	if had := s.Table.Get(x.ID); had != nil {
		x.Aliases = slices.Clone(had.Aliases)
	}
	if raw = strings.ToLower(raw); sure && !slices.Contains(x.Aliases, raw) {
		x.Aliases = append(x.Aliases, raw)
	}
	if err := s.Store.Learn(store.Mine{Food: x, By: "label"}); err != nil {
		log.Print(err)
	}
	s.Table.Learn(x)
	return s.Table.Get(x.ID)
}

// keep makes a food of the owner out of an item, so that the same words mean the same values next time.
func (s *Server) keep(i *store.Item, source string) error {
	name := i.Name
	if i.Food != "" && len(i.Said) > 0 { // the food of the table, but with other numbers
		name = i.Raw
	}
	w := food.Words(name)
	if len(w) == 0 || !(i.Qty > 0) {
		return bad("Give it a name.")
	}
	first := []rune(name)
	name = strings.ToUpper(string(first[:1])) + string(first[1:])
	id := "me-"
	if i.Guess {
		id = "ai-"
	}
	x := food.Food{ID: id + strings.Join(w, "-"), Name: name, Source: source, Per: i.Per, Units: []food.Unit{{Name: i.Unit, Grams: i.Grams / i.Qty}}}
	if i.Unit == "g" || i.Unit == "ml" {
		x.Units[0] = food.Unit{Name: "serving", Grams: i.Grams}
	}
	if raw := strings.ToLower(i.Raw); len(food.Words(raw)) <= 5 {
		x.Aliases = []string{raw}
	}
	by := "me"
	if i.Guess {
		by = "ai"
	}
	if err := s.Store.Learn(store.Mine{Food: x, By: by}); err != nil {
		return err
	}
	s.Table.Learn(x)
	i.Name, i.Food = name, x.ID
	return nil
}

func (s *Server) call(raw, id string) {
	if w := food.Words(raw); len(w) == 0 || len(w) > 5 {
		return
	}
	if err := s.Store.Call(raw, id); err != nil {
		log.Print(err)
	}
	s.Table.Call(raw, id)
}

// ---- putting something right

func number(r *http.Request, name string) (int64, error) {
	n, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		return 0, store.ErrNone
	}
	return n, nil
}

func (s *Server) change(r *http.Request) (any, error) {
	id, err := number(r, "id")
	if err != nil {
		return nil, err
	}
	i, day, err := s.Store.Item(id)
	if err != nil {
		return nil, err
	}
	var q struct {
		Food  *string
		Qty   *float64
		Unit  *string
		Weigh *float64 // what one unit weighs here, from now on
		Known bool     // what is there is right
	}
	if json.NewDecoder(r.Body).Decode(&q) != nil {
		return nil, bad("Not understood.")
	}
	if q.Food != nil {
		f := s.Table.Get(*q.Food)
		if f == nil {
			return nil, bad("There is no such food.")
		}
		asked := i.State != "" || i.Raw != "" && i.Food != f.ID
		i.Name, i.Food, i.Per, i.State, i.Guess, i.Web = f.Name, f.ID, f.Per, "", strings.HasPrefix(f.ID, "ai-"), nil
		if q.Qty == nil && q.Unit == nil {
			unit := i.Unit
			i.Grams, i.Unit = s.Table.Weight(f, i.Qty, unit)
			believe(&i)
		}
		if asked {
			s.call(i.Raw, f.ID)
		}
	}
	if q.Known && i.State == "near" {
		switch {
		case i.Food == "" || len(i.Said) > 0:
			from := "Estimated by AI, and you said it is right"
			if i.Web != nil {
				from = "Found on the web, and you said it is right"
			} else if !i.Guess {
				from = "Numbers from you"
			}
			if err := s.keep(&i, from); err != nil {
				return nil, err
			}
		case s.Table.Get(i.Food) != nil:
			s.call(i.Raw, i.Food)
		}
		i.State, i.Web = "", nil
	}
	was := i
	if q.Qty != nil {
		i.Qty = *q.Qty
	}
	if q.Unit != nil {
		i.Unit = *q.Unit
	}
	if q.Weigh != nil {
		if !(*q.Weigh > 0 && *q.Weigh <= 2000) || i.Unit == "g" || i.Unit == "ml" {
			return nil, bad("That weight cannot be right.")
		}
		if s.Table.Get(i.Food) != nil {
			if err := s.Store.Weigh(i.Food, i.Unit, *q.Weigh); err != nil {
				return nil, err
			}
			s.Table.Weigh(i.Food, i.Unit, *q.Weigh)
		}
	}
	if q.Qty != nil || q.Unit != nil || q.Weigh != nil {
		if !(i.Qty > 0 && i.Qty <= 5000) {
			return nil, bad("That amount cannot be right.")
		}
		f := s.Table.Get(i.Food)
		switch {
		case q.Weigh == nil && i.Unit == was.Unit && was.Qty > 0 && (f == nil || len(i.Said) > 0): // twice what it was
			i.Grams = was.Grams * i.Qty / was.Qty
		case f != nil:
			i.Grams, i.Unit = s.Table.Weight(f, i.Qty, i.Unit)
		case i.Unit == "g" || i.Unit == "ml":
			i.Grams = i.Qty
		default:
			return nil, bad("Say first whether this is the right food.")
		}
		if was.Grams > 0 && len(i.Said) > 0 {
			i.Said = i.Said.Times(i.Grams / was.Grams)
		}
	}
	if !(i.Grams > 0 && i.Grams <= parse.Most) && i.State == "" {
		return nil, bad("That amount cannot be right.")
	}
	if err := s.Store.SetItem(i); err != nil {
		return nil, err
	}
	s.tell(day)
	return s.view(day)
}

// searches is what Google wants to be shown beside an answer from its search, as a page of its own that can do nothing but link to Google.
func (s *Server) searches(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'self'; sandbox allow-popups allow-popups-to-escape-sandbox")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Type", "text/html; charset=utf-8")
	var i store.Item
	id, err := number(r, "id")
	if err == nil {
		i, _, err = s.Store.Item(id)
	}
	if err != nil || i.Web == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	io.WriteString(w, `<!DOCTYPE html><html lang="en"><meta charset="utf-8"><title>Google searches</title><base target="_blank"><style>body{margin:0}</style>`+i.Web.Searches)
}

func (s *Server) itemGone(gone bool) func(*http.Request) (any, error) {
	return func(r *http.Request) (any, error) {
		id, err := number(r, "id")
		if err != nil {
			return nil, err
		}
		_, day, err := s.Store.Item(id)
		if err == nil {
			err = s.Store.Gone(id, gone)
		}
		if err != nil {
			return nil, err
		}
		s.tell(day)
		return s.view(day)
	}
}

func (s *Server) entryGone(gone bool) func(*http.Request) (any, error) {
	return func(r *http.Request) (any, error) {
		e, err := s.Store.Entry(r.PathValue("id"))
		if err == nil {
			err = s.Store.EntryGone(e.ID, gone)
		}
		if err != nil {
			return nil, err
		}
		s.tell(e.Day)
		return s.view(e.Day)
	}
}

func (s *Server) move(r *http.Request) (any, error) {
	e, err := s.Store.Entry(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	var q struct{ Meal, At, Day *string }
	if json.NewDecoder(r.Body).Decode(&q) != nil {
		return nil, bad("Not understood.")
	}
	from := e.Day
	if q.Meal != nil {
		if !slices.Contains(meals, *q.Meal) {
			return nil, bad("There is no such meal.")
		}
		e.Meal = *q.Meal
	}
	if q.At != nil {
		if _, err := time.Parse("15:04", *q.At); err != nil && *q.At != "" {
			return nil, bad("That is no time.")
		}
		e.At = *q.At
	}
	if q.Day != nil {
		if e.Day, err = oneDay(*q.Day); err != nil {
			return nil, err
		}
	}
	if err := s.Store.Move(e); err != nil {
		return nil, err
	}
	s.tell(from)
	if e.Day != from {
		s.tell(e.Day)
	}
	return s.view(from)
}

// ---- foods

type foodView struct {
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	Source string         `json:"source"`
	Made   string         `json:"made,omitempty"`
	Per    food.Nutrients `json:"per"`
	Units  []food.Unit    `json:"units"`
}

func (s *Server) show(f *food.Food) foodView {
	return foodView{f.ID, f.Name, f.Source, f.Made, f.Per, s.Table.UnitsOf(f)}
}

func (s *Server) search(r *http.Request) (any, error) {
	out := []foodView{}
	for _, h := range s.Table.Search(r.URL.Query().Get("q"), 25) {
		out = append(out, s.show(h.Food))
	}
	return out, nil
}

func (s *Server) food(r *http.Request) (any, error) {
	f := s.Table.Get(r.PathValue("id"))
	if f == nil {
		return nil, store.ErrNone
	}
	return s.show(f), nil
}

// learn adds a food with the numbers from its pack.
func (s *Server) learn(r *http.Request) (any, error) {
	var q struct {
		Name                               string
		Unit                               string
		Grams, Kcal, P, C, F, Fib, Sug, Na *float64
	}
	if json.NewDecoder(r.Body).Decode(&q) != nil {
		return nil, bad("Not understood.")
	}
	q.Name = strings.Join(strings.Fields(q.Name), " ")
	if len(food.Words(q.Name)) == 0 || len([]rune(q.Name)) > 60 {
		return nil, bad("Give it a name.")
	}
	if q.Unit == "" {
		q.Unit = "serving"
	}
	if q.Grams == nil || !(*q.Grams > 0 && *q.Grams <= 2000) {
		return nil, bad("How many grams is one " + q.Unit + "?")
	}
	if q.Kcal == nil || !(*q.Kcal >= 0) {
		return nil, bad("The calories are missing.")
	}
	f := food.Food{ID: "me-" + strings.Join(food.Words(q.Name), "-"), Name: q.Name, Source: "Added by you", Units: []food.Unit{{Name: q.Unit, Grams: *q.Grams}}}
	for i := range f.Per {
		f.Per[i] = math.NaN()
	}
	for i, v := range map[int]*float64{food.Kcal: q.Kcal, food.Protein: q.P, food.Carbs: q.C, food.Fat: q.F, food.Fibre: q.Fib, 5: q.Sug, 7: q.Na} {
		if v != nil {
			if !(*v >= 0) {
				return nil, bad("A value below zero cannot be right.")
			}
			f.Per[i] = *v * 100 / *q.Grams
		}
	}
	for _, i := range []int{food.Protein, food.Carbs, food.Fat} {
		if math.IsNaN(f.Per[i]) {
			f.Per[i] = 0
		}
	}
	if f.Per[food.Kcal] > 905 || f.Per[1]+f.Per[2]+f.Per[3] > 105 {
		return nil, bad(fmt.Sprintf("That is more than fits into %g g. Check the weight.", *q.Grams))
	}
	if err := s.Store.Learn(store.Mine{Food: f, By: "me"}); err != nil {
		return nil, err
	}
	s.Table.Learn(f)
	return s.show(&f), nil
}

// ---- targets and settings

type Targets struct {
	Set  bool    `json:"set"` // by the owner. Until then these are only a common example.
	Kcal float64 `json:"kcal"`
	P    float64 `json:"p"`
	C    float64 `json:"c"`
	F    float64 `json:"f"`
	Fib  float64 `json:"fib"`
	Sex  string  `json:"sex,omitempty"`
	Age  float64 `json:"age,omitempty"`
	Cm   float64 `json:"cm,omitempty"`
	Kg   float64 `json:"kg,omitempty"`
	Move float64 `json:"move,omitempty"`
	Goal string  `json:"goal,omitempty"`
}

func (s *Server) targets() Targets {
	t := Targets{Kcal: 2000, P: 75, C: 265, F: 65, Fib: 30}
	s.Store.Get("targets", &t)
	return t
}

type need struct {
	Key  string  `json:"key"`
	Goal float64 `json:"goal"`
	Most bool    `json:"most,omitempty"` // not more than this, instead of at least this
}

// needs are India's recommended daily allowances (ICMR-NIN 2020, tables 3 and 4), men's until something else is set.
// Potassium 3,500 mg and sodium below 2,000 mg are the WHO's values, which ICMR follows.
func needs(sex string, fibre float64) []need {
	w := sex == "f"
	pick := func(m, f float64) float64 {
		if w {
			return f
		}
		return m
	}
	return []need{{"fib", fibre, false}, {"fe", pick(19, 29), false}, {"ca", 1000, false}, {"mg", pick(440, 370), false}, {"zn", pick(17, 13), false}, {"k", 3500, false},
		{"va", pick(1000, 840), false}, {"vc", pick(80, 65), false}, {"vd", 15, false}, {"b12", 2.2, false}, {"fol", pick(300, 220), false}, {"na", 2000, true}}
}

func (s *Server) settings(r *http.Request) (any, error) {
	who, why := s.Brain.State()
	meal := r.URL.Query().Get("meal")
	usual := []store.Usual{}
	if slices.Contains(meals, meal) {
		var err error
		if usual, err = s.Store.Usuals(meal, time.Now().AddDate(0, 0, -60).Format(time.DateOnly), 6); err != nil {
			return nil, err
		}
	}
	var told any
	if s.Told != nil {
		told = s.Told()
	}
	return map[string]any{"update": told, "targets": s.targets(), "ai": map[string]any{"who": who, "problem": why, "search": s.Brain.Searches(), "spare": s.Default.Claude != "" || s.Default.Gemini != ""}, "apps": s.Apps, "usual": usual, "version": s.Version, "build": s.Build}, nil
}

func (s *Server) setTargets(r *http.Request) (any, error) {
	var t Targets
	if json.NewDecoder(r.Body).Decode(&t) != nil {
		return nil, bad("Not understood.")
	}
	in := func(v, a, b float64) bool { return v >= a && v <= b }
	if !in(t.Kcal, 800, 8000) || !in(t.P, 10, 500) || !in(t.C, 0, 1200) || !in(t.F, 10, 400) || !in(t.Fib, 5, 100) {
		return nil, bad("One of these targets cannot be right.")
	}
	if t.Sex != "" && t.Sex != "m" && t.Sex != "f" || t.Age != 0 && !in(t.Age, 14, 110) || t.Cm != 0 && !in(t.Cm, 100, 250) || t.Kg != 0 && !in(t.Kg, 25, 350) {
		return nil, bad("One of these numbers about you cannot be right.")
	}
	t.Set = true
	if err := s.Store.Set("targets", t); err != nil {
		return nil, err
	}
	s.tell("settings")
	return t, nil
}

// Keys gives the AI keys in use: those entered in Settings, or else those of the environment.
func (s *Server) Keys() ai.Keys {
	var own ai.Keys
	if s.Store.Get("ai", &own) && (own.Claude != "" || own.Gemini != "") {
		return own
	}
	return s.Default
}

// setAI takes a key. It never leaves again: the page only learns whether one is there.
func (s *Server) setAI(r *http.Request) (any, error) {
	var q struct{ Key string }
	if json.NewDecoder(r.Body).Decode(&q) != nil {
		return nil, bad("Not understood.")
	}
	var k ai.Keys
	switch q.Key = strings.TrimSpace(q.Key); {
	case q.Key == "":
	case !regexp.MustCompile(`^[\x21-\x7e]{20,300}$`).MatchString(q.Key):
		return nil, bad("That does not look like a key.")
	case strings.HasPrefix(q.Key, "sk-ant-"):
		k.Claude = q.Key
	default:
		k.Gemini = q.Key
	}
	if err := s.Store.Set("ai", k); err != nil {
		return nil, err
	}
	s.Brain.Use(s.Keys())
	who, why := s.Brain.State()
	return map[string]any{"who": who, "problem": why, "search": s.Brain.Searches()}, nil
}

func (s *Server) usage(r *http.Request) (any, error) { return s.Usage.All(r.Context()) }

// setLimits takes what the owner read in Google AI Studio.
func (s *Server) setLimits(r *http.Request) (any, error) {
	var q struct{ Limits map[string]*int64 }
	if json.NewDecoder(r.Body).Decode(&q) != nil || s.Usage.SetLimits(q.Limits) != nil {
		return nil, bad("A limit is a number, such as 250.")
	}
	return s.Usage.All(r.Context())
}

// export gives the whole diary as a table for a spreadsheet.
func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.Days("2020-01-01", "2100-12-31")
	if err != nil {
		http.Error(w, "The diary could not be read.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="thali.csv"`)
	c := csv.NewWriter(w)
	head := []string{"day", "meal", "eaten at", "logged at", "message", "food", "amount", "unit", "grams", "kcal", "protein g", "carbs g", "fat g", "fibre g", "sugar g", "saturated fat g", "sodium mg", "potassium mg", "calcium mg", "iron mg", "magnesium mg", "zinc mg", "vitamin A ug", "vitamin C mg", "vitamin D ug", "vitamin B12 ug", "folate ug"}
	c.Write(head)
	text := func(v string) string { // a cell that starts like this would be run by a spreadsheet
		if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
			return "'" + v
		}
		return v
	}
	f := func(v float64) string {
		if math.IsNaN(v) {
			return ""
		}
		return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
	}
	for _, e := range list {
		for _, i := range e.Items {
			row := []string{e.Day, e.Meal, e.At, time.UnixMilli(e.Logged).Format("2006-01-02 15:04"), text(e.Text), text(i.Name), f(i.Qty), i.Unit, f(i.Grams)}
			for _, v := range i.Per.Of(i.Grams) {
				row = append(row, f(v))
			}
			c.Write(row)
		}
	}
	c.Flush()
}
