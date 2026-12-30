package web

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"thali/internal/ai"
	"thali/internal/food"
	"thali/internal/label"
	"thali/internal/store"
)

func made(t *testing.T, k ai.Keys) *Server {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	book, err := st.Usage()
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Host: "home.example.ts.net", Port: "8445", Owner: "me@example.com", Version: "t", Store: st, Table: food.New(), Brain: ai.New(k), Usage: book}
	book.App, book.Models, book.Key, s.Brain.Book = "Thali", ai.GeminiModels, func() string { return k.Gemini }, book
	return s
}

func ask(s *Server, method, path, body string, change func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = "home.example.ts.net:8445"
	r.Header.Set("Tailscale-User-Login", "me@example.com")
	r.Header.Set("X-Thali", "1")
	if change != nil {
		change(r)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

type seen struct {
	Day   string
	Sum   food.Nutrients
	Known []float64
	Meals []struct {
		ID      string
		Sum     food.Nutrients
		Entries []struct {
			ID, At, Text string
			Items        []struct {
				ID         int64
				Name, Food string
				Raw, State string
				Qty, Grams float64
				Unit       string
				N          food.Nutrients
				Guess      bool
				Options    []option
			}
		}
	}
}

func (s seen) say() string {
	var out []string
	for _, m := range s.Meals {
		for _, e := range m.Entries {
			var l []string
			for _, i := range e.Items {
				l = append(l, strings.TrimSpace(fmt.Sprintf("%g %s %s %s", i.Qty, i.Unit, i.Name, i.State)))
			}
			out = append(out, m.ID+" "+e.At+": "+strings.Join(l, ", "))
		}
	}
	return strings.Join(out, " | ")
}

var n int

func write(t *testing.T, s *Server, text string, more string) seen {
	t.Helper()
	n++
	b, _ := json.Marshal(text)
	w := ask(s, "POST", "/api/log", fmt.Sprintf(`{"id":"message-%04d","text":%s,"now":"2026-12-27T14:45"%s}`, n, b, more), nil)
	if w.Code != 200 {
		t.Fatalf("%q: %d %s", text, w.Code, w.Body)
	}
	var x struct{ Day seen }
	json.Unmarshal(w.Body.Bytes(), &x)
	return x.Day
}

func open(t *testing.T, s *Server, day string) (x seen) {
	t.Helper()
	w := ask(s, "GET", "/api/day?d="+day, "", nil)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	json.Unmarshal(w.Body.Bytes(), &x)
	return
}

func TestOnlyTheOwnerGetsIn(t *testing.T) {
	s := made(t, ai.Keys{})
	for name, c := range map[string]func(*http.Request){
		"another account": func(r *http.Request) { r.Header.Set("Tailscale-User-Login", "you@example.com") },
		"two accounts":    func(r *http.Request) { r.Header.Add("Tailscale-User-Login", "you@example.com") },
		"past Tailscale":  func(r *http.Request) { r.Header.Del("Tailscale-User-Login") },
		"another name":    func(r *http.Request) { r.Host = "evil.example" },
		"through Funnel":  func(r *http.Request) { r.Header.Set("Tailscale-Funnel-Request", "?1") },
	} {
		for _, p := range []string{"/", "/api/day?d=2026-12-27", "/api/diary.csv", "/api/live"} {
			if w := ask(s, "GET", p, "", c); w.Code != 403 {
				t.Errorf("%s: %s gave %d", name, p, w.Code)
			}
		}
	}
	for name, c := range map[string]func(*http.Request){
		"a website":           func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		"a form":              func(r *http.Request) { r.Header.Del("X-Thali") },
		"another of its apps": func(r *http.Request) { r.Header.Set("Origin", "https://home.example.ts.net") },
	} {
		if w := ask(s, "POST", "/api/log", `{"id":"message-x1","text":"roti","now":"2026-12-27T14:45"}`, c); w.Code != 403 {
			t.Errorf("%s may write: %d", name, w.Code)
		}
	}
	if w := ask(s, "POST", "/api/log", `{"id":"message-x2","text":"roti","now":"2026-12-27T14:45"}`, func(r *http.Request) { r.Header.Set("Origin", "https://home.example.ts.net:8445") }); w.Code != 200 {
		t.Error("its own page may not write:", w.Code)
	}
	if w := ask(s, "GET", "/", "", nil); w.Code != 200 || !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatal(w.Code)
	}
	if w := ask(s, "GET", "/healthz", "", func(r *http.Request) { r.Host = "127.0.0.1:8769"; r.Header.Del("Tailscale-User-Login") }); w.Code != 200 || !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatal(w.Code, w.Body)
	}
}

func TestLunchLandsInLunch(t *testing.T) {
	s := made(t, ai.Keys{})
	d := write(t, s, "2 roti dal and aloo gobi", "")
	if got := d.say(); got != "lunch 14:45: 2 piece Roti, 1 katori Dal, 1 katori Aloo gobi" {
		t.Fatal(got)
	}
	lunch := d.Meals[1].Sum
	if k := lunch[food.Kcal]; k < 440 || k > 520 || math.Abs(k-d.Sum[food.Kcal]) > 0.01 || lunch[food.Protein] < 14 {
		t.Fatalf("%.0f kcal, %.1f g protein", k, lunch[food.Protein])
	}
	// chosen by hand
	if got := write(t, s, "poha", `,"meal":"breakfast"`).say(); !strings.HasPrefix(got, "breakfast : 1 plate Poha") {
		t.Fatal(got)
	}
	// several meals in one message
	if got := write(t, s, "dinner yesterday 3 roti and rajma", "").say(); got != "dinner : 3 piece Roti, 1 katori Rajma" {
		t.Fatal(got)
	}
	if d := open(t, s, "2026-12-26"); d.Sum[food.Kcal] < 400 {
		t.Fatal(d.say())
	}
	// the day that is open gets it, not today
	if got := write(t, s, "chai", `,"day":"2026-12-20"`); got.Day != "2026-12-20" || got.say() != "lunch : 1 cup Chai" {
		t.Fatal(got.Day, got.say())
	}
}

func TestTheSameMessageTwiceIsOneMeal(t *testing.T) {
	s := made(t, ai.Keys{})
	body := `{"id":"message-twice","text":"2 roti","now":"2026-12-27T14:45"}`
	ask(s, "POST", "/api/log", body, nil)
	if w := ask(s, "POST", "/api/log", body, nil); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if d := open(t, s, "2026-12-27"); len(d.Meals[1].Entries) != 1 {
		t.Fatal(d.say())
	}
}

func TestWithoutAIItAsksTheOwner(t *testing.T) {
	s := made(t, ai.Keys{})
	d := write(t, s, "2 roti and khow suey", "")
	i := d.Meals[1].Entries[0].Items[1]
	if i.State != "ask" || i.Raw != "khow suey" || d.Sum[food.Kcal] > 210 {
		t.Fatalf("%+v", i)
	}
	// its numbers, from the pack or the menu
	w := ask(s, "POST", "/api/foods", `{"name":"Khow suey","unit":"bowl","grams":350,"kcal":520,"p":18,"c":55,"f":25}`, nil)
	var f foodView
	json.Unmarshal(w.Body.Bytes(), &f)
	if w.Code != 200 || f.ID != "me-khow-suey" || !math.IsNaN(f.Per[9]) {
		t.Fatal(w.Code, w.Body)
	}
	w = ask(s, "PATCH", fmt.Sprintf("/api/item/%d", i.ID), `{"food":"me-khow-suey"}`, nil)
	json.Unmarshal(w.Body.Bytes(), &d)
	if k := d.Meals[1].Entries[0].Items[1].N[food.Kcal]; math.Abs(k-520) > 1 {
		t.Fatal(k, d.say())
	}
	// and from now on it knows
	if got := write(t, s, "khow suey", "").Meals[1].Entries[1].Items[0]; got.State != "" || got.Food != "me-khow-suey" {
		t.Fatalf("%+v", got)
	}
	for _, body := range []string{`{"name":"x","grams":10,"kcal":500}`, `{"name":"","grams":10,"kcal":5}`, `{"name":"x","kcal":5}`, `{"name":"x","grams":10,"kcal":5,"p":-1}`, `{"name":"x","grams":10}`} {
		if w := ask(s, "POST", "/api/foods", body, nil); w.Code != 400 {
			t.Errorf("%s gave %d", body, w.Code)
		}
	}
}

func TestPuttingThingsRight(t *testing.T) {
	s := made(t, ai.Keys{})
	d := write(t, s, "2 roti and sabzi", "")
	e := d.Meals[1].Entries[0]
	path := fmt.Sprintf("/api/item/%d", e.Items[0].ID)
	do := func(method, path, body string) seen {
		t.Helper()
		w := ask(s, method, path, body, nil)
		if w.Code != 200 {
			t.Fatal(method, path, body, w.Code, w.Body)
		}
		var x seen
		json.Unmarshal(w.Body.Bytes(), &x)
		return x
	}
	roti := func(x seen) float64 { return x.Meals[1].Entries[0].Items[0].Grams }
	if g := roti(do("PATCH", path, `{"qty":3}`)); g != 120 {
		t.Fatal(g)
	}
	if g := roti(do("PATCH", path, `{"weigh":30}`)); g != 90 { // this home's rotis are small
		t.Fatal(g)
	}
	if g := write(t, s, "2 roti", "").Meals[1].Entries[1].Items[0].Grams; g != 60 {
		t.Fatal("it forgot:", g)
	}
	if g := roti(do("PATCH", path, `{"qty":100,"unit":"g"}`)); g != 100 {
		t.Fatal(g)
	}
	sabzi := fmt.Sprintf("/api/item/%d", e.Items[1].ID)
	do("PATCH", sabzi, `{"food":"bhindi"}`)
	if got := write(t, s, "sabzi", "").Meals[1].Entries[2].Items[0].Food; got != "bhindi" { // at home, sabzi was bhindi last time
		t.Fatal(got)
	}
	if x := do("DELETE", sabzi, ""); len(x.Meals[1].Entries[0].Items) != 1 {
		t.Fatal(x.say())
	}
	if x := do("POST", sabzi+"/back", ""); len(x.Meals[1].Entries[0].Items) != 2 {
		t.Fatal(x.say())
	}
	do("PATCH", "/api/entry/"+e.ID, `{"meal":"dinner","at":"20:30"}`)
	if x := open(t, s, "2026-12-27"); x.Meals[3].Entries[0].At != "20:30" {
		t.Fatal(x.say())
	}
	do("DELETE", "/api/entry/"+e.ID, "")
	if x := open(t, s, "2026-12-27"); len(x.Meals[3].Entries) != 0 {
		t.Fatal(x.say())
	}
	do("POST", "/api/entry/"+e.ID+"/back", "")
	for _, x := range [][2]string{{path, `{"qty":0}`}, {path, `{"qty":-3}`}, {path, `{"food":"nothing"}`}, {path, `{"weigh":99999}`}, {"/api/entry/" + e.ID, `{"meal":"tea"}`}, {"/api/entry/" + e.ID, `{"at":"25:00"}`}, {"/api/entry/" + e.ID, `{"day":"tomorrow"}`}} {
		if w := ask(s, "PATCH", x[0], x[1], nil); w.Code != 400 {
			t.Errorf("%s gave %d %s", x[1], w.Code, w.Body)
		}
	}
	if w := ask(s, "PATCH", "/api/item/99999", `{"qty":1}`, nil); w.Code != 404 {
		t.Error(w.Code)
	}
	// everything learnt survives a restart
	fresh := food.New()
	if err := s.Store.Teach(fresh); err != nil {
		t.Fatal(err)
	}
	if g, _ := fresh.Weight(fresh.Get("roti"), 2, ""); g != 60 {
		t.Fatal(g)
	}
}

func TestSameAsYesterday(t *testing.T) {
	s := made(t, ai.Keys{})
	write(t, s, "yesterday lunch 3 roti and chole", "")
	if got := write(t, s, "same as yesterday", "").say(); got != "lunch 14:45: 3 piece Roti, 1 katori Chole" {
		t.Fatal(got)
	}
	w := ask(s, "GET", "/api/settings?meal=lunch", "", nil)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	write(t, s, "2 roti dal", "")
	write(t, s, "2 roti dal", "")
	var x struct{ Usual []store.Usual }
	json.Unmarshal(ask(s, "GET", "/api/settings?meal=lunch", "", nil).Body.Bytes(), &x)
	if len(x.Usual) == 0 || x.Usual[0].Text != "2 roti dal" || x.Usual[0].Kcal < 200 {
		t.Fatalf("%+v", x.Usual)
	}
}

const estimate = `{"parts":[{"part":1,"foods":[{"id":"","name":"Khow suey","qty":1,"unit":"bowl","grams":350,"kcal":150,"protein_g":5,"carbs_g":16,"fat_g":7.3,"fibre_g":1,"sugar_g":2,"saturated_fat_g":4,"sodium_mg":300,"potassium_mg":150,"calcium_mg":20,"iron_mg":0.8,"magnesium_mg":18,"zinc_mg":0.5,"vitamin_a_ug":20,"vitamin_c_mg":3,"vitamin_d_ug":0,"vitamin_b12_ug":0.1,"folate_ug":15}]}]}`

func claude(t *testing.T, status int, text string, saw *string) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if saw != nil {
			*saw = string(b)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if status != 200 {
			io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid"}}`)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"id": "m", "type": "message", "role": "assistant", "model": "claude-opus-5-6", "stop_reason": "end_turn", "content": []any{map[string]string{"type": "text", "text": text}}, "usage": map[string]int{"input_tokens": 1, "output_tokens": 1}})
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestTheAIFillsInWhatIsNotKnown(t *testing.T) {
	var saw string
	s := made(t, ai.Keys{Claude: "sk-ant-test"})
	s.Brain.Claude = claude(t, 200, estimate, &saw)
	d := write(t, s, "2 roti and khow suey", "")
	if d.Meals[1].Entries[0].Items[1].State != "look" || d.Sum[food.Kcal] > 210 {
		t.Fatal(d.say()) // it answers at once, and does not count what it does not know
	}
	s.Wait()
	d = open(t, s, "2026-12-27")
	i := d.Meals[1].Entries[0].Items[1]
	if i.Name != "Khow suey" || i.State != "near" || !i.Guess || math.Abs(i.N[food.Kcal]-525) > 1 {
		t.Fatalf("%+v", i)
	}
	if !strings.Contains(saw, "khow suey") || !strings.Contains(saw, `"effort":"low"`) || strings.Contains(saw, "example.com") {
		t.Fatal(saw)
	}
	if w := ask(s, "PATCH", fmt.Sprintf("/api/item/%d", i.ID), `{"known":true}`, nil); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	saw = ""
	if got := write(t, s, "2 bowl khow suey", "").Meals[1].Entries[1].Items[0]; got.State != "" || math.Abs(got.N[food.Kcal]-1050) > 1 || saw != "" {
		t.Fatalf("asked again: %+v", got)
	}
}

func TestWhenTheAIFails(t *testing.T) {
	for name, c := range map[string]struct {
		status int
		text   string
	}{
		"a wrong key":        {401, ""},
		"no JSON":            {200, "Sure! Here is"},
		"nothing answered":   {200, `{"parts":[]}`},
		"impossible values":  {200, strings.Replace(estimate, `"kcal":150`, `"kcal":850`, 1)},
		"impossible weight":  {200, strings.Replace(estimate, `"grams":350`, `"grams":0`, 1)},
		"it says it is none": {200, `{"parts":[{"part":1,"foods":[]}]}`},
	} {
		s := made(t, ai.Keys{Claude: "sk-ant-test"})
		s.Brain.Claude = claude(t, c.status, c.text, nil)
		write(t, s, "2 roti and khow suey", "")
		s.Wait()
		d := open(t, s, "2026-12-27")
		if i := d.Meals[1].Entries[0].Items[1]; i.State != "ask" || d.Sum[food.Kcal] < 200 {
			t.Errorf("%s: %s", name, d.say())
		}
	}
}

func TestTheOwnerIsFasterThanTheAI(t *testing.T) {
	hold := make(chan bool)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-hold
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"id": "m", "type": "message", "role": "assistant", "model": "claude-opus-5-6", "stop_reason": "end_turn", "content": []any{map[string]string{"type": "text", "text": estimate}}, "usage": map[string]int{}})
	}))
	defer srv.Close()
	s := made(t, ai.Keys{Claude: "sk-ant-test"})
	s.Brain.Claude = srv.URL
	i := write(t, s, "khow suey", "").Meals[1].Entries[0].Items[0]
	ask(s, "PATCH", fmt.Sprintf("/api/item/%d", i.ID), `{"food":"chowmein"}`, nil)
	close(hold)
	s.Wait()
	if got := open(t, s, "2026-12-27").say(); got != "lunch 14:45: 1 plate Chowmein" {
		t.Fatal(got)
	}
}

func TestGeminiTakesTheNextModel(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		if r.Header.Get("x-goog-api-key") != "gem-test" || strings.Contains(r.URL.String(), "gem-test") {
			t.Error("the key is in the wrong place")
		}
		if strings.Contains(r.URL.Path, "gemini-helium") { // with a search and without
			w.WriteHeader(429)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{"finishReason": "STOP", "content": map[string]any{"parts": []any{map[string]string{"text": estimate}}}}}})
	}))
	defer srv.Close()
	s := made(t, ai.Keys{Gemini: "gem-test"})
	s.Brain.Gemini = srv.URL
	write(t, s, "khow suey", "")
	s.Wait()
	if d := open(t, s, "2026-12-27"); len(asked) != 3 || d.Meals[1].Entries[0].Items[0].State != "near" {
		t.Fatal(asked, d.say())
	}
}

func TestSettings(t *testing.T) {
	s := made(t, ai.Keys{})
	if w := ask(s, "PUT", "/api/targets", `{"kcal":2300,"p":130,"c":270,"f":70,"fib":35,"sex":"f"}`, nil); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	body := ask(s, "GET", "/api/day?d=2026-12-27", "", nil).Body.String()
	if !strings.Contains(body, `"kcal":2300`) || !strings.Contains(body, `{"key":"fe","goal":29}`) {
		t.Fatal(body)
	}
	for _, b := range []string{`{"kcal":100,"p":130,"c":270,"f":70,"fib":35}`, `{"kcal":2300,"p":130,"c":270,"f":70,"fib":35,"kg":5}`, `no`} {
		if w := ask(s, "PUT", "/api/targets", b, nil); w.Code != 400 {
			t.Errorf("%s gave %d", b, w.Code)
		}
	}
	if w := ask(s, "PUT", "/api/ai", `{"key":"sk-ant-`+strings.Repeat("0", 24)+`"}`, nil); w.Code != 200 || strings.Contains(w.Body.String(), "sk-ant") {
		t.Fatal(w.Code, w.Body)
	}
	if b := ask(s, "GET", "/api/settings", "", nil).Body.String(); strings.Contains(b, "sk-ant") || !strings.Contains(b, `"who":"claude"`) {
		t.Fatal(b)
	}
}

func TestExportAndDays(t *testing.T) {
	s := made(t, ai.Keys{})
	write(t, s, "2 roti\n=cmd", "")
	w := ask(s, "GET", "/api/diary.csv", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "2026-12-27,lunch,14:45") || strings.Contains(w.Body.String(), ",=") {
		t.Fatal(w.Body)
	}
	write(t, s, "yesterday dinner khichdi", "")
	var x struct{ Days []daySum }
	json.Unmarshal(ask(s, "GET", "/api/days?from=2026-12-20&to=2026-12-27", "", nil).Body.Bytes(), &x)
	if len(x.Days) != 2 || x.Days[0].Day != "2026-12-26" || x.Days[0].Sum[0] < 200 {
		t.Fatalf("%+v", x)
	}
	if w := ask(s, "GET", "/api/days?from=2020-01-01&to=2026-12-27", "", nil); w.Code != 400 {
		t.Fatal(w.Code)
	}
}

func TestTheLaptopSeesWhatThePhoneWrites(t *testing.T) {
	s := made(t, ai.Keys{})
	s.Local = true
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	r, err := http.Get(srv.URL + "/api/live")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	in := bufio.NewReader(r.Body)
	in.ReadString('\n')
	q, _ := http.NewRequest("POST", srv.URL+"/api/log", strings.NewReader(`{"id":"message-live","text":"chai","now":"2026-12-27T14:45"}`))
	q.Header.Set("X-Thali", "1")
	if a, err := http.DefaultClient.Do(q); err != nil || a.StatusCode != 200 {
		t.Fatal(err, a)
	}
	got := make(chan string, 1)
	go func() {
		for {
			l, err := in.ReadString('\n')
			if err != nil || strings.HasPrefix(l, "data:") {
				got <- l
				return
			}
		}
	}()
	select {
	case l := <-got:
		if l != "data: 2026-12-27\n" {
			t.Fatal(l)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nothing came")
	}
}

func TestBackup(t *testing.T) {
	s := made(t, ai.Keys{})
	write(t, s, "2 roti", "")
	for d := range 17 {
		if err := s.Store.Backup(time.Date(2026, 12, 1+d, 3, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	}
}

// ---- labels

const flavours = `{"hits":[
{"code":"8906001","product_name":"Epigamia Greek Yogurt Strawberry","brands":["xx:epigamia"],"product_quantity":85,"nutriments":{"energy-kcal_100g":110,"proteins_100g":6.2,"carbohydrates_100g":17,"fat_100g":2}},
{"code":"8906002","product_name":"Epigamia Greek Yogurt Blueberry","brands":["xx:epigamia"],"product_quantity":85,"nutriments":{"energy-kcal_100g":68,"proteins_100g":6.8,"carbohydrates_100g":5.9,"fat_100g":1.9}},
{"code":"8906003","product_name":"Yoga Bar Muesli Dark Chocolate","brands":["xx:Yoga Bar"],"product_quantity":700,"serving_quantity":45,"nutriments":{"energy-kcal_100g":400,"proteins_100g":12,"carbohydrates_100g":65,"fat_100g":10}},
{"code":"8906004","product_name":"Too Yumm! Chips","brands":["xx:Too Yumm"],"nutriments":{"energy-kcal_100g":540,"proteins_100g":9,"carbohydrates_100g":54,"fat_100g":32}}]}`

func labels(t *testing.T, s *Server, answer func()) *[]string {
	asked := &[]string{}
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		*asked = append(*asked, r.URL.Query().Get("q"))
		mu.Unlock()
		if answer != nil {
			answer()
		}
		io.WriteString(w, flavours)
	}))
	t.Cleanup(srv.Close)
	s.Labels = label.New()
	s.Labels.URL = srv.URL
	return asked
}

func TestALabelGivesTheNumbers(t *testing.T) {
	s := made(t, ai.Keys{})
	asked := labels(t, s, nil)
	i := write(t, s, "2 roti and 1 packet too yumm chips", "").Meals[1].Entries[0].Items[1]
	if i.State != "look" {
		t.Fatalf("%+v", i)
	}
	s.Wait()
	i = open(t, s, "2026-12-27").Meals[1].Entries[0].Items[1]
	if i.Name != "Too Yumm! Chips" || i.State != "" || i.Guess || i.Unit != "packet" || math.Abs(i.N[food.Kcal]-162) > 1 {
		t.Fatalf("%+v", i)
	}
	if i := write(t, s, "too yumm chips", "").Meals[1].Entries[1].Items[0]; i.State != "" || i.Name != "Too Yumm! Chips" {
		t.Fatalf("not remembered: %+v", i)
	}
	if len(*asked) != 1 || (*asked)[0] != "too yumm chips" {
		t.Fatal(*asked) // only the name of the food, and once
	}
}

func TestTheFlavourIsForTheOwnerToSay(t *testing.T) {
	s := made(t, ai.Keys{})
	labels(t, s, nil)
	write(t, s, "epigamia yogurt", "")
	s.Wait()
	i := open(t, s, "2026-12-27").Meals[1].Entries[0].Items[0]
	if i.State != "near" || !strings.HasPrefix(i.Name, "Epigamia Greek Yogurt") || i.Grams != 85 {
		t.Fatalf("%+v", i)
	}
	found := ask(s, "GET", "/api/foods?q=epigamia+yogurt", "", nil).Body.String()
	if !strings.Contains(found, "off-8906001") || !strings.Contains(found, "off-8906002") {
		t.Fatal(found)
	}
	ask(s, "PATCH", fmt.Sprintf("/api/item/%d", i.ID), `{"food":"off-8906002"}`, nil)
	if i := write(t, s, "epigamia yogurt", "").Meals[1].Entries[1].Items[0]; i.State != "" || i.Name != "Epigamia Greek Yogurt Blueberry" {
		t.Fatalf("not remembered: %+v", i)
	}
}

func TestABowlOfDryMuesliIsChecked(t *testing.T) {
	s := made(t, ai.Keys{})
	labels(t, s, nil)
	write(t, s, "1 bowl yoga bar dark chocolate muesli", "")
	s.Wait()
	if i := open(t, s, "2026-12-27").Meals[1].Entries[0].Items[0]; i.State != "near" || i.Grams != 45 {
		t.Fatalf("%+v", i)
	}
}

func TestAnAmountThatWasSaidStays(t *testing.T) {
	for text, want := range map[string]string{"2 epigamia blueberry yogurt": "2 packet 170", "200g epigamia blueberry yogurt": "200 g 200", "1 katori epigamia blueberry yogurt": "1 katori 150", "large packet too yumm chips": "1 large packet 90"} {
		s := made(t, ai.Keys{})
		labels(t, s, nil)
		write(t, s, text, "")
		s.Wait()
		i := open(t, s, "2026-12-27").Meals[1].Entries[0].Items[0]
		if got := fmt.Sprintf("%g %s %g", i.Qty, i.Unit, i.Grams); got != want || i.State != "" {
			t.Errorf("%s: %s (%s), want %s", text, got, i.State, want)
		}
	}
	// nobody finds it: the closest food keeps its own usual amount
	s := made(t, ai.Keys{})
	labels(t, s, nil)
	write(t, s, "amul strawberry curd", "")
	s.Wait()
	if i := open(t, s, "2026-12-27").Meals[1].Entries[0].Items[0]; i.State != "near" || i.Unit != "katori" || i.Grams != 150 {
		t.Errorf("%+v", i)
	}
}

func TestWhatIsOnNoLabel(t *testing.T) {
	var saw string
	s := made(t, ai.Keys{Claude: "sk-ant-test"})
	s.Brain.Claude = claude(t, 200, estimate, &saw)
	asked := labels(t, s, nil)
	write(t, s, "khow suey", "")
	s.Wait()
	if i := open(t, s, "2026-12-27").Meals[1].Entries[0].Items[0]; i.Name != "Khow suey" || !i.Guess || len(*asked) != 1 || saw == "" {
		t.Fatalf("%+v %v", i, *asked)
	}
	s = made(t, ai.Keys{})
	asked = labels(t, s, nil)
	write(t, s, "khow suey, 2 roti, masala noodles and korean paneer", "") // nobody else to ask
	s.Wait()
	d := open(t, s, "2026-12-27")
	if i := d.Meals[1].Entries[0].Items[0]; i.State != "ask" {
		t.Fatal(d.say())
	}
	for _, q := range *asked {
		if strings.Contains(q, "roti") || strings.Contains(q, "masala") {
			t.Error("it asked about home food:", q)
		}
	}
}

func TestTheOwnerIsFasterThanTheLabel(t *testing.T) {
	hold := make(chan bool)
	s := made(t, ai.Keys{})
	labels(t, s, func() { <-hold })
	i := write(t, s, "epigamia yogurt", "").Meals[1].Entries[0].Items[0]
	ask(s, "PATCH", fmt.Sprintf("/api/item/%d", i.ID), `{"food":"curd"}`, nil)
	close(hold)
	s.Wait()
	if i := open(t, s, "2026-12-27").Meals[1].Entries[0].Items[0]; i.Food != "curd" || i.State != "" {
		t.Fatalf("%+v", i)
	}
}
