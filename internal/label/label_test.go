package label

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"thali/internal/food"
)

var table = food.New()

func entry(code, name, brand string, kcal, p, c, f float64, more string) string {
	b := "null"
	if brand != "" {
		b = `["xx:` + brand + `"]`
	}
	return fmt.Sprintf(`{"code":%q,"product_name":%q,"brands":%s,"nutriments":{"energy-kcal_100g":%g,"proteins_100g":%g,"carbohydrates_100g":%g,"fat_100g":%g,"sodium_100g":0.05,"nutrition-score-fr":"x"}%s}`, code, name, b, kcal, p, c, f, more)
}

// The names and numbers are as Open Food Facts gave them on 27 December 2026.
var (
	strawberry = entry("8906001", "Epigamia Greek Yogurt Strawberry", "epigamia", 110.66, 6.25, 17, 1.96, `,"product_quantity":90,"product_quantity_unit":"g","serving_quantity":"85"`)
	blueberry  = entry("8906002", "Epigamia Zero Sugar Blueberry Greek Yogurt", "Epigamia", 68.2, 6.8, 5.9, 1.9, `,"product_quantity":85`)
	yumm       = entry("8906090578486", "Too Yumm! Chips", "", 539, 8.9, 54, 31.7, "")
	yummBlue   = entry("8906090573122", "Too yumm Chips blue", "", 552, 7.3, 55, 33.5, `,"serving_quantity":12`)
	mango      = entry("8906080", "AAM PANNA", "Paper Boat", 46, 0, 11.4, 0, `,"quantity":"200 ml","product_quantity":200,"product_quantity_unit":"ml"`)
)

func shelf(t *testing.T, status int, hits ...string) (*Shelf, *[]string) {
	asked := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, r.URL.Query().Get("q"))
		if a := r.Header.Get("User-Agent"); a != agent || strings.Contains(strings.ToLower(a), "thali") {
			t.Errorf("it says who is asking: %q", a)
		}
		w.WriteHeader(status)
		io.WriteString(w, `{"hits":[`+strings.Join(hits, ",")+`]}`)
	}))
	t.Cleanup(srv.Close)
	s := New()
	s.URL = srv.URL
	return s, asked
}

func TestWhatIsTakenForTheProduct(t *testing.T) {
	kit := entry("8901", "Gobi Manchurian Mix", "Chings", 350, 9, 70, 2, "")
	for name, c := range map[string]struct {
		said string
		hits []string
		want string // the first found, ! when sure
	}{
		"the flavour was said":         {"epigamia strawberry yogurt", []string{blueberry, strawberry}, "Epigamia Greek Yogurt Strawberry!"},
		"only one, but which?":         {"epigamia yogurt", []string{strawberry}, "Epigamia Greek Yogurt Strawberry"},
		"the flavours differ":          {"epigamia greek yogurt", []string{blueberry, strawberry}, "Epigamia Greek Yogurt Strawberry"},
		"not the protein ones":         {"too yumm chips", []string{entry("8906", "Too Yumm Protein Chips", "too-yumm", 480, 17.3, 52, 22.4, ""), yumm}, "Too Yumm! Chips!"},
		"a number that is odd":         {"amul kool kesar", []string{entry("8901", "Amul Kool Kesar Flavour", "Amul", 139, 5.7, 18, 5, ""), entry("8902", "Amul Kool Premium Kesar Flavour", "Amul", 91, 3.1, 12, 3.4, "")}, "Amul Kool Kesar Flavour"},
		"the big one":                  {"whole truth protein bar", []string{entry("8908", "The Whole Truth Protein Bar Cranberry mini", "The Whole Truth", 452, 23, 40.7, 21.9, ""), entry("8909", "The whole truth coffee cocoa protein bar", "The whole Truth", 472, 27.5, 37.3, 23.7, "")}, "The whole truth coffee cocoa protein bar"},
		"the very name":                {"too yumm chips", []string{yummBlue, yumm}, "Too Yumm! Chips!"},
		"the brand is not in the name": {"paper boat aam panna", []string{mango}, "Paper Boat Aam Panna!"},
		"one word is missing":          {"epigamia mango yogurt", []string{blueberry, strawberry}, ""},
		"a dish, and a mix for it":     {"gobi manchurian", []string{kit}, ""},
		"the brand of the mix":         {"chings gobi manchurian mix", []string{kit}, "Chings Gobi Manchurian Mix!"},
		"nothing there":                {"yoga bar muesli", nil, ""},
	} {
		s, _ := shelf(t, 200, c.hits...)
		l, sure, err := s.Find(context.Background(), food.Words(c.said), table.Common)
		got := ""
		if len(l) > 0 {
			got = l[0].Name
			if sure {
				got += "!"
			}
		}
		if err != nil || got != c.want {
			t.Errorf("%s: %q, want %q (%v)", name, got, c.want, err)
		}
	}
}

func TestTheNumbersOfALabel(t *testing.T) {
	full := `{"code":"8901","product_name":"yoga bar oats 400g","brands":"Yoga Bar, Sproutlife","nutriments":{"energy-kj_100g":1674,"proteins_100g":"12","carbohydrates_100g":65,"fat_100g":9,"fiber_100g":8,"salt_100g":0.5,"iron_100g":0.0042,"vitamin-d_100g":0.000005,"vitamin-b12_100g":0.000001,"vitamin-a_100g":9,"potassium_100g":0.35}}`
	s, _ := shelf(t, 200, full)
	l, sure, err := s.Find(context.Background(), []string{"yoga", "bar", "oats"}, table.Common)
	if err != nil || !sure || len(l) != 1 {
		t.Fatal(l, sure, err)
	}
	for i, want := range map[int]float64{0: 400, 1: 12, 4: 8, 7: 200, 8: 350, 10: 4.2, 15: 5, 16: 1, 13: math.NaN(), 9: math.NaN()} { // 9 g of vitamin A is a slip, and calcium is not on it
		if got := l[0].Per[i]; math.Abs(got-want) > 0.5 || math.IsNaN(got) != math.IsNaN(want) {
			t.Errorf("%s: %g, want %g", food.Keys[i], got, want)
		}
	}
	if l[0].Name != "Yoga Bar Oats" || !strings.Contains(l[0].Source, "8901") || !strings.Contains(l[0].Source, "Open Food Facts") {
		t.Error(l[0].Name, l[0].Source)
	}
}

func TestALabelThatCannotBeRight(t *testing.T) {
	for name, h := range map[string]string{
		"more than 100 g in 100 g": entry("8901", "Yoga bar oats", "Yoga Bar", 400, 50, 60, 20, ""),
		"no energy to speak of":    entry("8901", "Yoga bar oats", "Yoga Bar", 40, 12, 60, 9, ""),
		"too much energy":          entry("8901", "Yoga bar oats", "Yoga Bar", 1700, 12, 60, 9, ""),
		"no macros":                `{"code":"8901","product_name":"Yoga bar oats","brands":["xx:Yoga Bar"],"nutriments":{"energy-kcal_100g":400}}`,
		"no numbers":               `{"code":"8901","product_name":"Yoga bar oats","brands":["xx:Yoga Bar"]}`,
		"no code":                  entry("", "Yoga bar oats", "Yoga Bar", 400, 12, 60, 9, ""),
		"another shape":            `{"code":["8901"],"product_name":{"en":"Yoga bar oats"}}`,
	} {
		s, _ := shelf(t, 200, h)
		if l, _, err := s.Find(context.Background(), []string{"yoga", "bar", "oats"}, table.Common); err != nil || len(l) > 0 {
			t.Errorf("%s: %v %v", name, l, err)
		}
	}
}

func TestWhatOnePackIs(t *testing.T) {
	chips, bar, yogurt := table.Get("chips"), table.Get("protein-bar"), table.Get("greek-yogurt")
	for name, c := range map[string]struct {
		p     Product
		guess *food.Food
		want  string
	}{
		"nothing on it, so as chips are": {Product{Food: food.Food{Name: "Too Yumm! Chips", Per: food.Nutrients{539}}}, chips, "packet 30"},
		"a serving on it":                {Product{Food: food.Food{Name: "X Chips", Per: food.Nutrients{539}}, Serving: 25}, chips, "packet 30"},
		"a small pack":                   {Product{Food: food.Food{Name: "X Chips", Per: food.Nutrients{539}}, Pack: 52}, chips, "packet 52"},
		"a family pack":                  {Product{Food: food.Food{Name: "X Muesli", Per: food.Nutrients{400}}, Pack: 700, Serving: 45}, nil, "serving 45"},
		"a bar":                          {Product{Food: food.Food{Name: "X Protein Bar", Per: food.Nutrients{470}}, Pack: 52}, bar, "bar 52"},
		"a cup of yogurt":                {Product{Food: food.Food{Name: "X Yogurt", Per: food.Nutrients{90}}, Pack: 85}, yogurt, "cup 85"},
		"a drink":                        {Product{Food: food.Food{Name: "X", Per: food.Nutrients{46}}, Pack: 250, Liquid: true}, nil, "bottle 250"},
		"half a litre of milk":           {Product{Food: food.Food{Name: "X Milk", Per: food.Nutrients{62}}, Pack: 500, Liquid: true}, nil, "glass 250"},
		"a big bottle":                   {Product{Food: food.Food{Name: "X", Per: food.Nutrients{46}}, Pack: 1500, Liquid: true}, nil, "glass 250"},
		"dry noodles are no plate":       {Product{Food: food.Food{Name: "X Noodles", Per: food.Nutrients{440}}, Pack: 70}, table.Get("chowmein"), "packet 70"},
		"nobody knows":                   {Product{Food: food.Food{Name: "X", Per: food.Nutrients{440}}}, nil, "serving 30"},
	} {
		u := c.p.Units(c.guess)
		if got := fmt.Sprintf("%s %g", u[0].Name, u[0].Grams); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
		for _, x := range u {
			if x.Grams <= 0 || x.Name == "plate" && c.p.Per[0] > 400 {
				t.Errorf("%s: %+v", name, u)
			}
		}
	}
}

func TestItAsksLittle(t *testing.T) {
	s, asked := shelf(t, 200, strawberry)
	if Worth([]string{"gobi", "manchurian"}, table.Common) || Worth([]string{"korean", "ramen", "from", "a", "very", "long", "story", "x", "y"}, table.Common) || !Worth([]string{"epigamia", "yogurt"}, table.Common) || !Worth([]string{"khow", "suey"}, table.Common) {
		t.Error("it asks about the wrong things")
	}
	s.Find(context.Background(), food.Words(`epigamia "yogurt" AND code:*`), table.Common)
	if q := (*asked)[0]; strings.ContainsAny(q, `":*`) || q != strings.ToLower(q) {
		t.Error("it can be told to search for something else:", q)
	}
	for range 20 {
		s.Find(context.Background(), []string{"epigamia", "yogurt"}, table.Common)
	}
	if n := len(*asked); n > most {
		t.Errorf("%d questions in a minute", n)
	}
	s.Now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	if n := len(*asked); func() int {
		s.Find(context.Background(), []string{"epigamia", "yogurt"}, table.Common)
		return len(*asked)
	}() != n+1 {
		t.Error("it never asks again")
	}
}

func TestWhenItDoesNotAnswer(t *testing.T) {
	s, asked := shelf(t, 503)
	if _, _, err := s.Find(context.Background(), []string{"epigamia", "yogurt"}, table.Common); err == nil {
		t.Error("no error")
	}
	if s.Open() {
		t.Error("it asks again at once")
	}
	s.Find(context.Background(), []string{"epigamia", "yogurt"}, table.Common)
	if len(*asked) != 1 {
		t.Error("asked", len(*asked))
	}
}
