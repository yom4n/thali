package usage

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

var noon = time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC) // two hours into Google's day

const refused = `{"error": {"code": 429, "details": [{"@type": "QuotaFailure", "violations": [
 {"quotaId": "GenerateContentInputTokensPerModelPerMinute-FreeTier", "quotaDimensions": {"model": "gemini-helium"}, "quotaValue": "250000"},
 {"quotaId": "GenerateRequestsPerDayPerProjectPerModel-FreeTier", "quotaDimensions": {"model": "gemini-helium"}, "quotaValue": "20"}]}]}}`

func open(t *testing.T, app, key string, others ...string) *Book {
	db, err := sql.Open("sqlite", "file:"+t.Name()+app+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	b, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
	b.App, b.Models, b.Key, b.Others, b.Now = app, []string{"gemini-helium", "gemini-3.5-flash-lite"}, func() string { return key }, others, func() time.Time { return noon }
	return b
}

func n(x int64) *int64 { return &x }

func see(t *testing.T, b *Book) *View {
	b.asked = time.Time{}
	v, err := b.All(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestDay(t *testing.T) {
	began, ends := Day(noon)
	if time.Unix(began, 0).UTC().Hour() != 8 || ends-began != 86400 {
		t.Fatal(began, ends)
	}
	if a, z := Day(time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)); z-a != 25*3600 {
		t.Fatal("the long day in autumn", z-a)
	}
}

func TestRefused(t *testing.T) {
	if day, most := Refused([]byte(refused)); !day || most == nil || *most != 20 {
		t.Fatal(day, most)
	}
	if day, most := Refused([]byte(`{"error":{"message":"try again in 20 s"}}`)); day || most != nil {
		t.Fatal(day, most)
	}
	if day, most := Refused([]byte(`{"error":{"message":"the limit per day"}}`)); !day || most != nil {
		t.Fatal(day, most)
	}
}

func TestUsedAndLeft(t *testing.T) {
	b := open(t, "One", "k1")
	b.Note("gemini-helium", 1000, 200, true)
	b.Note("gemini-helium", 0, 0, false)
	if v := see(t, b); v.Left != nil || v.Used != 1 || v.No != 2 {
		t.Fatalf("a limit was made up: %+v", v)
	}
	if b.SetLimits(map[string]*int64{"gemini-helium": n(50)}) != nil {
		t.Fatal("not kept")
	}
	if v := see(t, b); *v.Left != 49 || *v.Most != 50 || v.No != 1 || fmt.Sprint(v.Rows) != fmt.Sprintf("[[%d 0 1 1000 200 1]]", noon.Unix()/slot) {
		t.Fatalf("%+v", v)
	}
	b.UsedUp("gemini-helium", n(20))
	if m := see(t, b).Models[0]; *m.Most != 20 || m.Said != "google" || *m.Left != 0 || !m.Full {
		t.Fatalf("%+v", m)
	}
	b.Now = func() time.Time { return noon.Add(24 * time.Hour) }
	if v := see(t, b); *v.Left != 20 || v.Models[0].Full {
		t.Fatalf("%+v", v)
	}
	if b.SetLimits(map[string]*int64{"m": n(-1)}) == nil {
		t.Fatal("a negative limit was taken")
	}
}

func TestOthers(t *testing.T) {
	two := open(t, "Two", "k1 ")
	two.Tint = 2
	two.Note("gemini-helium", 300, 30, true)
	two.Now = func() time.Time { return noon.Add(time.Minute) }
	two.SetLimits(map[string]*int64{"gemini-helium": n(40)})
	up, text := true, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if text != "" {
			fmt.Fprint(w, text)
		} else if up {
			f, _ := two.Own()
			json.NewEncoder(w).Encode(f)
		} else {
			w.WriteHeader(502)
		}
	}))
	defer srv.Close()
	b := open(t, "One", "k1", srv.URL, "http://127.0.0.1:9")
	b.Note("gemini-helium", 100, 10, true)
	b.SetLimits(map[string]*int64{"gemini-helium": n(10)}) // older than what the other one heard
	v := see(t, b)
	if len(v.Apps) != 2 || v.Apps[1].Name != "Two" || v.Apps[1].Tint != 2 || v.Apps[1].Key != "same" || *v.Left != 38 || v.Used != 2 {
		t.Fatalf("%+v", v)
	}
	up = false
	if v := see(t, b); v.Apps[1].Up || *v.Left != 38 {
		t.Fatalf("%+v", v)
	}
	for _, bad := range []string{`[]`, `{"v":2,"app":"x"}`, `{"v":1,"app":"x","slots":[[1,"m",-5,0,0,0,0]]}`, `{"v":1,"app":"x","slots":[[1]]}`} {
		text = bad
		if _, ok := ask(t.Context(), srv.URL); ok {
			t.Fatal("taken: " + bad)
		}
	}
	text = ""
	up = true
	none := open(t, "None", "", srv.URL)
	if v := see(t, none); !v.AnyKey || *v.Left != 39 || v.Apps[0].Key != "none" {
		t.Fatalf("%+v", v)
	}
}

func TestHere(t *testing.T) {
	r := httptest.NewRequest("GET", "http://127.0.0.1:8000/usage.json", nil)
	if !Here(r) {
		t.Fatal("a program on this computer was refused")
	}
	for k, v := range map[string]string{"X-Forwarded-For": "100.1.1.1", "Tailscale-User-Login": "me@example.com"} {
		q := r.Clone(t.Context())
		q.Header.Set(k, v)
		if Here(q) {
			t.Fatal(k)
		}
	}
	r.Host = "server.example.ts.net:8445"
	if Here(r) {
		t.Fatal("another name")
	}
}
