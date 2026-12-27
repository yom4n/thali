// Package label looks up packaged foods in Open Food Facts, a free database of what is printed on packs. https://world.openfoodfacts.org
package label

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"thali/internal/food"
)

const (
	most  = 8 // questions in a minute. They allow 10.
	agent = "food-diary/1.0"
	asks  = "code,product_name,product_name_en,brands,nutriments,quantity,product_quantity,product_quantity_unit,serving_quantity,serving_quantity_unit"
)

type Shelf struct {
	URL   string // for tests
	Now   func() time.Time
	mu    sync.Mutex
	asked []time.Time
	rest  time.Time // not to be asked before
}

func New() *Shelf { return &Shelf{URL: "https://search.openfoodfacts.org", Now: time.Now} }

// Product is a food with what its pack holds.
type Product struct {
	food.Food
	Code    string
	Pack    float64 // grams or ml, 0 when it is not known
	Serving float64
	Liquid  bool
	extra   int // words of its name that nobody said
}

// Worth says whether a label may exist for this: there is a brand, or a word that is no ordinary food. Only then does anything leave the house.
func Worth(said []string, common func(string) bool) bool {
	if len(said) == 0 || len(said) > 8 {
		return false
	}
	return branded(said) != nil || slices.ContainsFunc(said, func(w string) bool { return telling(w, common) })
}

func telling(w string, common func(string) bool) bool { return len(w) >= 4 && !common(w) }

// branded gives the words of the brand that is named in it.
func branded(w []string) []string {
	for i := range w {
		if n := food.Brand(w[i:]); n > 0 {
			return w[i : i+n]
		}
	}
	return nil
}

// Open says whether it can be asked at the moment.
func (s *Shelf) Open() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.Now().Before(s.rest)
}

func (s *Shelf) turn() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now()
	s.asked = slices.DeleteFunc(s.asked, func(t time.Time) bool { return now.Sub(t) >= time.Minute })
	if now.Before(s.rest) || len(s.asked) >= most {
		return false
	}
	s.asked = append(s.asked, now)
	return true
}

func (s *Shelf) pause(d time.Duration) { s.mu.Lock(); defer s.mu.Unlock(); s.rest = s.Now().Add(d) }

// Find gives the products these words name, the likeliest first. sure means that the first one is it; otherwise the owner has to say which.
func (s *Shelf) Find(ctx context.Context, said []string, common func(string) bool) (list []Product, sure bool, err error) {
	said = food.Words(strings.Join(said, " ")) // letters and digits only: nothing that means something to a search engine
	if !Worth(said, common) || !s.turn() {
		return nil, false, nil
	}
	hits, err := s.ask(ctx, strings.Join(said, " "))
	if err != nil {
		return nil, false, err
	}
	for _, raw := range hits {
		var h hit
		if json.Unmarshal(raw, &h) != nil { // one odd entry does not spoil the others
			continue
		}
		if p, ok := h.product(); ok && p.is(said, h.brands(), common) {
			list = append(list, p)
		}
	}
	if len(list) == 0 {
		return nil, false, nil
	}
	least := slices.MinFunc(list, func(a, b Product) int { return a.extra - b.extra }).extra
	var energy []float64
	for _, p := range list {
		if p.extra == least {
			energy = append(energy, p.Per[food.Kcal])
		}
	}
	slices.Sort(energy)
	middle := energy[(len(energy)-1)/2] // among several entries of one product, a wrong one stands at the edge
	slices.SortStableFunc(list, func(a, b Product) int {
		return cmp.Or(a.extra-b.extra, foreign(a)-foreign(b), cmp.Compare(math.Abs(a.Per[food.Kcal]-middle), math.Abs(b.Per[food.Kcal]-middle)), cmp.Compare(b.Pack+b.Serving, a.Pack+a.Serving), cmp.Compare(a.Code, b.Code))
	})
	near := func(p Product, part, g float64) bool {
		return math.Abs(p.Per[food.Kcal]-list[0].Per[food.Kcal]) <= part*list[0].Per[food.Kcal]+5 && math.Abs(p.Per[food.Protein]-list[0].Per[food.Protein]) <= g
	}
	if least == 0 {
		// Several entries of that very name watch over each other. A single one is compared with its sisters: people type numbers wrong.
		sure = !slices.ContainsFunc(list, func(p Product) bool {
			return p.extra == 0 && !near(p, 0.2, 4) || len(energy) == 1 && p.extra == 1 && !near(p, 0.3, 100)
		})
	} else { // a flavour that was not said matters only when it changes the numbers
		// The only one that fits is it when brand, flavour and kind were said: "epigamia blueberry yogurt".
		sure = (len(list) > 1 || least == 1 && len(said)-len(branded(said)) >= 2) && !slices.ContainsFunc(list, func(p Product) bool { return !near(p, 0.1, 2.5) })
	}
	return list, sure, nil
}

func foreign(p Product) int {
	if strings.HasPrefix(p.Code, "890") { // India's barcodes
		return 0
	}
	return 1
}

func (s *Shelf) ask(ctx context.Context, q string) ([]json.RawMessage, error) {
	ctx, stop := context.WithTimeout(ctx, 7*time.Second)
	defer stop()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL+"/search?"+url.Values{"q": {q}, "page_size": {"24"}, "langs": {"en"}, "fields": {asks}}.Encode(), nil)
	if err != nil {
		return nil, errors.New("Open Food Facts could not be asked")
	}
	r.Header.Set("User-Agent", agent)
	resp, err := http.DefaultClient.Do(r)
	if err != nil { // its text would hold the words that were asked for
		s.pause(2 * time.Minute)
		return nil, errors.New("Open Food Facts could not be reached")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		s.pause(10 * time.Minute)
		return nil, errors.New("Open Food Facts answered with an error (" + strconv.Itoa(resp.StatusCode) + ")")
	}
	var a struct{ Hits []json.RawMessage }
	if json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&a) != nil {
		s.pause(2 * time.Minute)
		return nil, errors.New("the answer of Open Food Facts could not be read")
	}
	return a.Hits, nil
}

// num reads a number that may be written as a text. NaN is for everything else.
type num float64

func (n *num) UnmarshalJSON(b []byte) error {
	v, err := strconv.ParseFloat(strings.Trim(string(b), `" `), 64)
	if err != nil || math.IsInf(v, 0) || v < 0 {
		v = math.NaN()
	}
	*n = num(v)
	return nil
}

type hit struct {
	Code        string
	Name        string `json:"product_name"`
	English     string `json:"product_name_en"`
	Brands      json.RawMessage
	Nutriments  map[string]num
	Quantity    string
	Pack        *num   `json:"product_quantity"`
	PackUnit    string `json:"product_quantity_unit"`
	Serving     *num   `json:"serving_quantity"`
	ServingUnit string `json:"serving_quantity_unit"`
}

// brands come as a list, or in one text with commas.
func (h hit) brands() (out []string) {
	var one string
	if json.Unmarshal(h.Brands, &out) != nil && json.Unmarshal(h.Brands, &one) == nil {
		out = strings.Split(one, ",")
	}
	for i, b := range out {
		if len(b) > 3 && b[2] == ':' { // "xx:Amul"
			b = b[3:]
		}
		out[i] = strings.TrimSpace(strings.ReplaceAll(b, "-", " "))
	}
	return
}

// What the pack says for each of food.Keys, from grams, and the most that is possible in 100 g.
var from = []struct {
	key         string
	times, most float64
}{{"energy-kcal", 1, 905}, {"proteins", 1, 100}, {"carbohydrates", 1, 100}, {"fat", 1, 100}, {"fiber", 1, 60}, {"sugars", 1, 100}, {"saturated-fat", 1, 100},
	{"sodium", 1e3, 15000}, {"potassium", 1e3, 6000}, {"calcium", 1e3, 3000}, {"iron", 1e3, 80}, {"magnesium", 1e3, 900}, {"zinc", 1e3, 50},
	{"vitamin-a", 1e6, 5000}, {"vitamin-c", 1e3, 1500}, {"vitamin-d", 1e6, 100}, {"vitamin-b12", 1e6, 100}, {"vitamin-b9", 1e6, 2500}}

var litres = regexp.MustCompile(`(?i)\d\s*(ml|cl|l|ltr|litres?)\b`)
var weight = regexp.MustCompile(`(?i)[(\[,-]*\s*\b\d+([.,]\d+)?\s*(g|gm|gms|grm|gram|grams|kg|ml|l|ltr|litre)\b.*$`)

func (h hit) product() (p Product, ok bool) {
	get := func(k string) float64 {
		if v, ok := h.Nutriments[k+"_100g"]; ok {
			return float64(v)
		}
		return math.NaN()
	}
	for i, f := range from {
		if p.Per[i] = get(f.key) * f.times; p.Per[i] > f.most {
			p.Per[i] = math.NaN()
		}
	}
	v := &p.Per
	if math.IsNaN(v[food.Kcal]) {
		v[food.Kcal] = get("energy-kj") / 4.184
	}
	if math.IsNaN(v[7]) {
		if v[7] = get("salt") * 400; v[7] > 15000 {
			v[7] = math.NaN()
		}
	}
	macros := 4*v[food.Protein] + 4*v[food.Carbs] + 9*v[food.Fat]
	if h.Code == "" || math.IsNaN(macros+v[food.Kcal]) || v[1]+v[2]+v[3] > 103 || v[food.Kcal] > 905 || v[food.Kcal] < macros*0.75-15 || v[food.Kcal] > macros*1.3+25 {
		return p, false
	}
	if v[6] > v[food.Fat]+0.5 {
		v[6] = math.NaN()
	}
	if v[5] > v[food.Carbs]+0.5 {
		v[5] = math.NaN()
	}
	name := cmp.Or(strings.TrimSpace(h.English), strings.TrimSpace(h.Name))
	name = strings.TrimSpace(weight.ReplaceAllString(name, ""))
	if len(food.Words(name)) == 0 {
		return p, false
	}
	if b := h.brands(); len(b) > 0 && !covers(food.Words(name), food.Words(b[0])[:min(1, len(food.Words(b[0])))]) {
		name = b[0] + " " + name
	}
	if strings.ToUpper(name) == name || strings.ToLower(name) == name || strings.Contains(name, " ") && shouts(name) {
		name = title(name)
	}
	if r := []rune(name); len(r) > 60 {
		name = strings.TrimSpace(string(r[:60]))
	}
	p.Code, p.Name = h.Code, name
	p.ID, p.Source = "off-"+h.Code, "Label of "+name+", "+h.Code+", from Open Food Facts"
	some := func(n *num) float64 {
		if n == nil || !(*n >= 5 && *n <= 5000) {
			return 0
		}
		return float64(*n)
	}
	p.Pack, p.Serving = some(h.Pack), some(h.Serving)
	p.Liquid = h.PackUnit == "ml" || h.ServingUnit == "ml" || litres.MatchString(h.Quantity)
	return p, true
}

func shouts(s string) bool { // "Haldiram's ALOO BHUJIA"
	for _, w := range strings.Fields(s) {
		if len(w) > 4 && strings.ToUpper(w) == w && strings.IndexFunc(w, unicode.IsLetter) >= 0 {
			return true
		}
	}
	return false
}

func title(s string) string {
	w := strings.Fields(strings.ToLower(s))
	for i := range w {
		r := []rune(w[i])
		r[0] = unicode.ToUpper(r[0])
		w[i] = string(r)
	}
	return strings.Join(w, " ")
}

// covers says whether all these words are in the name, however they are spelt or joined: yogabar, Yoga Bar.
func covers(name, words []string) bool {
	n := map[string]bool{}
	for i, w := range name {
		n[food.Fold(w)] = true
		if i > 0 {
			n[food.Fold(name[i-1]+w)] = true
		}
	}
	for i, w := range words {
		if !n[food.Fold(w)] && !(i > 0 && n[food.Fold(words[i-1]+w)]) && !(i+1 < len(words) && n[food.Fold(w+words[i+1])]) {
			return false
		}
	}
	return true
}

// Words on a pack that tell nothing.
var nothing = map[string]bool{"new": true, "the": true, "of": true, "with": true, "and": true, "a": true, "in": true, "for": true, "pack": true, "packet": true, "pouch": true, "flavour": true, "flavor": true, "flavoured": true, "flavored": true, "india": true, "unit": true, "pc": true, "pcs": true}

// is says whether this is the product that was named: its brand was said, and nothing was said that it is not.
func (p *Product) is(said, brands []string, common func(string) bool) bool {
	name := food.Words(p.Name)
	var made []string
	for _, b := range brands {
		made = append(made, food.Words(b)...)
	}
	own := branded(said)
	all := append(slices.Clone(name), made...)
	if !covers(all, said) {
		return false
	}
	if own == nil && !slices.ContainsFunc(said, func(w string) bool { return telling(w, common) && covers(made, []string{w}) }) {
		return false
	}
	p.extra = 0
	known := append(slices.Clone(said), made...)
	for _, w := range name {
		if !nothing[w] && !unicode.IsDigit(rune(w[0])) && !covers(known, []string{w}) && !joins(known, w, name) {
			p.extra++
			if w == "mini" { // nobody leaves that out
				p.extra++
			}
		}
	}
	return true
}

// joins: the pack says "Yogabar", the owner "yoga bar", or the other way round.
func joins(known []string, w string, name []string) bool {
	for i := range name {
		if i+1 < len(name) && (name[i] == w || name[i+1] == w) && covers(known, []string{name[i] + name[i+1]}) {
			return true
		}
	}
	return false
}

var bar, yoga = regexp.MustCompile(`(?i)\bbars?\b`), regexp.MustCompile(`(?i)\byoga ?bars?\b`) // Yoga Bar makes muesli too

// Units are what it is counted in, the usual one first. like is the food of the table that comes nearest: its handful is the same.
func (p Product) Units(like *food.Food) (out []food.Unit) {
	add := func(name string, g float64) {
		if g > 0 && !slices.ContainsFunc(out, func(u food.Unit) bool { return u.Name == name }) {
			out = append(out, food.Unit{Name: name, Grams: g})
		}
	}
	kcal := p.Per[food.Kcal]
	if like != nil && (like.Per[food.Kcal] > kcal*1.6 || like.Per[food.Kcal] < kcal/1.6) { // cooked noodles are no measure for dry ones
		like = nil
	}
	box, single := "packet", 200.0
	switch {
	case bar.MatchString(yoga.ReplaceAllString(p.Name, "")) && p.Pack <= 120 && p.Serving <= 120:
		box = "bar"
	case p.Liquid:
		box, single = "bottle", 350
	case like != nil && len(like.Units) > 0 && slices.Contains([]string{"cup", "tub", "can", "bottle"}, like.Units[0].Name):
		box = like.Units[0].Name
	}
	if p.Pack <= single {
		add(box, p.Pack)
	}
	if box == "bar" {
		add(box, p.Serving)
		if len(out) > 0 {
			add("piece", out[0].Grams)
		}
	}
	if like != nil {
		for _, u := range like.Units {
			add(u.Name, u.Grams)
		}
	}
	if p.Liquid && p.Pack > single { // half a litre of milk is drunk by the glass
		add("glass", 250)
		if p.Pack <= 1000 {
			add(box, p.Pack)
		}
	}
	add("serving", p.Serving)
	if len(out) == 0 {
		switch {
		case p.Liquid:
			add("glass", 250)
		case kcal > 250:
			add("serving", 30)
		default:
			add("serving", 100)
		}
	}
	return
}
