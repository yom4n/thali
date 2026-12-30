package web

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"thali/internal/ai"
	"thali/internal/food"
	"thali/internal/store"
)

const chips = `<style>.chip{color:red}</style><div class="chip"><a href="https://www.google.com/search?q=khow+suey+calories">khow suey calories</a></div>`

// google is Gemini with its search. plain says whether the key may search.
func google(t *testing.T, may bool, text string) (string, *[]string) {
	asked := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*asked = append(*asked, string(b))
		search := strings.Contains(string(b), `"google_search":{}`)
		if search && !may {
			w.WriteHeader(429)
			io.WriteString(w, `{"error":{"code":429,"status":"RESOURCE_EXHAUSTED"}}`)
			return
		}
		c := map[string]any{"finishReason": "STOP", "content": map[string]any{"parts": []any{map[string]string{"text": text}}}}
		if search {
			c["groundingMetadata"] = map[string]any{"webSearchQueries": []string{"khow suey calories"}, "searchEntryPoint": map[string]string{"renderedContent": chips},
				"groundingChunks": []any{map[string]any{"web": map[string]string{"uri": "https://example.org/a", "title": "example.org"}}, map[string]any{"web": map[string]string{"uri": "javascript:alert(1)", "title": "bad"}}, map[string]any{"web": map[string]string{"uri": "https://example.org/a", "title": "example.org"}}}}
		}
		json.NewEncoder(w).Encode(map[string]any{"candidates": []any{c}})
	}))
	t.Cleanup(srv.Close)
	return srv.URL, asked
}

type found struct {
	State string
	Guess bool
	Name  string
	Food  string
	Web   *struct{ Sites []struct{ URL, Title string } }
	N     food.Nutrients
}

func first(t *testing.T, s *Server) (id int64, f found) {
	t.Helper()
	var x struct {
		Meals []struct {
			Entries []struct{ Items []json.RawMessage }
		}
	}
	json.Unmarshal(ask(s, "GET", "/api/day?d=2026-12-27", "", nil).Body.Bytes(), &x)
	for _, m := range x.Meals {
		for _, e := range m.Entries {
			var i struct{ ID int64 }
			json.Unmarshal(e.Items[0], &i)
			json.Unmarshal(e.Items[0], &f)
			return i.ID, f
		}
	}
	t.Fatal("nothing there")
	return
}

func TestWhatTheWebSaysIsForTheOwnerToConfirm(t *testing.T) {
	s := made(t, ai.Keys{Gemini: "gem-test"})
	url, asked := google(t, true, estimate)
	s.Brain.Gemini = url
	write(t, s, "khow suey", "")
	s.Wait()
	id, i := first(t, s)
	if i.State != "near" || !i.Guess || i.Name != "Khow suey" || i.Web == nil || len(i.Web.Sites) != 1 || i.Web.Sites[0].Title != "example.org" || math.Abs(i.N[food.Kcal]-525) > 1 {
		t.Fatalf("%+v", i)
	}
	if len(*asked) != 1 || i.Food != "" || len(s.Table.Search("khow suey", 1)) > 0 && s.Table.Search("khow suey", 1)[0].Food.Name == "Khow suey" {
		t.Fatal("it was learnt before anybody said that it is right", *asked)
	}
	w := ask(s, "GET", fmt.Sprintf("/api/item/%d/searches", id), "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), chips) || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") || strings.Contains(w.Header().Get("Content-Security-Policy"), "script") || w.Header().Get("X-Frame-Options") != "SAMEORIGIN" {
		t.Fatal(w.Code, w.Header(), w.Body)
	}
	if w := ask(s, "PATCH", fmt.Sprintf("/api/item/%d", id), `{"known":true}`, nil); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if _, i = first(t, s); i.State != "" || i.Web != nil || i.Food == "" || math.Abs(i.N[food.Kcal]-525) > 1 {
		t.Fatalf("%+v", i)
	}
	if w := ask(s, "GET", fmt.Sprintf("/api/item/%d/searches", id), "", nil); w.Code != 404 {
		t.Fatal("what Google sent is still there", w.Code)
	}
	if got := write(t, s, "2 bowl khow suey", "").Meals[1].Entries[1].Items[0]; got.State != "" || math.Abs(got.N[food.Kcal]-1050) > 1 || len(*asked) != 1 {
		t.Fatalf("asked again: %+v", got)
	}
}

func TestAnAmountCanBeChangedBeforeItIsConfirmed(t *testing.T) {
	s := made(t, ai.Keys{Gemini: "gem-test"})
	s.Brain.Gemini, _ = google(t, true, estimate)
	write(t, s, "khow suey", "")
	s.Wait()
	id, _ := first(t, s)
	if w := ask(s, "PATCH", fmt.Sprintf("/api/item/%d", id), `{"qty":2,"unit":"bowl"}`, nil); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if _, i := first(t, s); math.Abs(i.N[food.Kcal]-1050) > 1 || i.State != "near" {
		t.Fatalf("%+v", i)
	}
}

func TestSayingNoLearnsNothing(t *testing.T) {
	s := made(t, ai.Keys{Gemini: "gem-test"})
	s.Brain.Gemini, _ = google(t, true, estimate)
	write(t, s, "khow suey", "")
	s.Wait()
	id, _ := first(t, s)
	ask(s, "PATCH", fmt.Sprintf("/api/item/%d", id), `{"food":"chowmein"}`, nil)
	if _, i := first(t, s); i.Food != "chowmein" || i.State != "" || i.Web != nil || i.Guess {
		t.Fatalf("%+v", i)
	}
	if m, _ := s.Store.Mine(); len(m) != 0 {
		t.Fatal(m)
	}
}

func TestAKeyThatMayNotSearch(t *testing.T) {
	s := made(t, ai.Keys{Gemini: "gem-test"})
	url, asked := google(t, false, estimate)
	s.Brain.Gemini = url
	write(t, s, "khow suey", "")
	s.Wait()
	if _, i := first(t, s); i.State != "near" || !i.Guess || i.Web != nil || i.Name != "Khow suey" {
		t.Fatalf("%+v", i)
	}
	if b := ask(s, "GET", "/api/settings", "", nil).Body.String(); !strings.Contains(b, `"search":false`) || !strings.Contains(b, `"problem":""`) {
		t.Fatal(b)
	}
	was := len(*asked)
	write(t, s, "burmese laphet", "")
	s.Wait()
	if len(*asked) != was+1 {
		t.Fatal("it tried to search again at once")
	}
}

func TestTheOwnersNumbersWin(t *testing.T) {
	s := made(t, ai.Keys{Gemini: "gem-test"})
	url, asked := google(t, true, estimate)
	s.Brain.Gemini = url
	i := write(t, s, "yoga bar 20g protein", "").Meals[1].Entries[0].Items
	if len(i) != 1 || i[0].State != "" || math.Abs(i[0].N[food.Protein]-20) > 0.01 || i[0].Unit != "piece" || len(*asked) != 0 {
		t.Fatalf("%+v", i)
	}
	ask(s, "PATCH", fmt.Sprintf("/api/item/%d", i[0].ID), `{"qty":2,"unit":"piece"}`, nil)
	if got := open(t, s, "2026-12-27").Meals[1].Entries[0].Items[0]; math.Abs(got.N[food.Protein]-40) > 0.01 {
		t.Fatalf("two of them: %+v", got)
	}
	write(t, s, "khow suey 30g protein 600 kcal", "")
	s.Wait()
	got := open(t, s, "2026-12-27").Meals[1].Entries[1].Items[0]
	if math.Abs(got.N[food.Protein]-30) > 0.01 || math.Abs(got.N[food.Kcal]-600) > 0.01 || got.State != "near" {
		t.Fatalf("%+v", got)
	}
	if !strings.Contains((*asked)[0], "600 kcal, 30 g protein") {
		t.Fatal("it was not told", (*asked)[0])
	}
}

func TestTheOwnersNumbersAreEnough(t *testing.T) { // nobody to ask, but the owner knows
	s := made(t, ai.Keys{})
	d := write(t, s, "khow suey 600 kcal 30g protein", "")
	i := d.Meals[1].Entries[0].Items[0]
	if i.State != "" || math.Abs(i.N[food.Kcal]-600) > 0.01 || math.Abs(i.N[food.Protein]-30) > 0.01 || !math.IsNaN(i.N[food.Carbs]) || math.Abs(d.Sum[food.Kcal]-600) > 0.01 {
		t.Fatalf("%+v %v", i, d.Sum)
	}
	d = write(t, s, "mohinga 30g protein", "") // but the energy is missing here
	i = d.Meals[1].Entries[1].Items[0]
	if i.State != "ask" {
		t.Fatalf("%+v", i)
	}
	ask(s, "PATCH", fmt.Sprintf("/api/item/%d", i.ID), `{"food":"chowmein"}`, nil)
	if got := open(t, s, "2026-12-27").Meals[1].Entries[1].Items[0]; got.Food != "chowmein" || math.Abs(got.N[food.Protein]-30) > 0.01 {
		t.Fatalf("forgot what was said: %+v", got)
	}
}

func TestALabelThatContradictsTheOwner(t *testing.T) {
	s := made(t, ai.Keys{})
	labels(t, s, nil)
	write(t, s, "1 packet too yumm chips 9g protein", "")
	s.Wait()
	if i := open(t, s, "2026-12-27").Meals[1].Entries[0].Items[0]; i.State != "near" || math.Abs(i.N[food.Protein]-9) > 0.01 {
		t.Fatalf("%+v", i)
	}
}

func TestSameAsYesterdayKeepsTheOwnersNumbers(t *testing.T) {
	s := made(t, ai.Keys{})
	write(t, s, "yesterday lunch yoga bar 20g protein", "")
	if i := write(t, s, "same as yesterday", "").Meals[1].Entries[0].Items[0]; math.Abs(i.N[food.Protein]-20) > 0.01 {
		t.Fatalf("%+v", i)
	}
}

func TestAnOlderDiaryOpens(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "thali.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"CREATE TABLE entry (id TEXT PRIMARY KEY, day TEXT NOT NULL, meal TEXT NOT NULL, at TEXT NOT NULL, logged INTEGER NOT NULL, text TEXT NOT NULL, part TEXT NOT NULL DEFAULT '', gone INTEGER NOT NULL DEFAULT 0)",
		"CREATE TABLE item (id INTEGER PRIMARY KEY AUTOINCREMENT, entry TEXT NOT NULL REFERENCES entry(id), name TEXT NOT NULL, food TEXT NOT NULL, raw TEXT NOT NULL, qty REAL NOT NULL, unit TEXT NOT NULL, grams REAL NOT NULL, per TEXT NOT NULL, state TEXT NOT NULL, guess INTEGER NOT NULL DEFAULT 0, gone INTEGER NOT NULL DEFAULT 0)",
		"INSERT INTO entry (id,day,meal,at,logged,text) VALUES ('old-1','2026-12-27','lunch','14:10',1,'roti')",
		"INSERT INTO item (entry,name,food,raw,qty,unit,grams,per,state) VALUES ('old-1','Roti','roti','roti',1,'piece',40,'[255,9.9]','')",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	for range 2 { // and once more, when it is no longer old
		st, err := store.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		l, err := st.Days("2026-12-27", "2026-12-27")
		if err != nil || len(l) != 1 || l[0].Items[0].Name != "Roti" || l[0].Items[0].Per[0] != 255 {
			t.Fatal(l, err)
		}
		st.Close()
	}
}

// Answers can overtake each other on their way. The page has to know which one is newer.
func TestALaterDayHasAHigherNumber(t *testing.T) {
	s := made(t, ai.Keys{})
	rev := func(b []byte) (x struct{ Rev []int64 }) { json.Unmarshal(b, &x); return }
	a := rev(ask(s, "GET", "/api/day?d=2026-12-27", "", nil).Body.Bytes()).Rev
	id := write(t, s, "roti", "").Meals[1].Entries[0].Items[0].ID
	b := rev(ask(s, "GET", "/api/day?d=2026-12-27", "", nil).Body.Bytes()).Rev
	c := rev(ask(s, "DELETE", fmt.Sprintf("/api/item/%d", id), "", nil).Body.Bytes()).Rev
	if len(a) != 2 || len(b) != 2 || len(c) != 2 || a[0] == 0 || a[0] != b[0] || b[0] != c[0] || a[1] >= b[1] || b[1] >= c[1] {
		t.Fatal(a, b, c)
	}
}
