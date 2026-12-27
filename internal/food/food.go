// Package food knows what is in food: the table of foods, their names in English and Hinglish, and what a katori or a scoop of each weighs.
package food

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"sync"
)

//go:embed foods.json.gz
var packed []byte

// Keys are the nutrients, in the order they are stored everywhere: energy, macros, then vitamins and minerals.
var Keys = []string{"kcal", "p", "c", "f", "fib", "sug", "sat", "na", "k", "ca", "fe", "mg", "zn", "va", "vc", "vd", "b12", "fol"}

const (
	Kcal = iota
	Protein
	Carbs
	Fat
	Fibre
	N = 18
)

// Nutrients are amounts, per 100 g or in a portion. NaN means that nobody measured it, which is not the same as none.
type Nutrients [N]float64

func (n Nutrients) MarshalJSON() ([]byte, error) {
	out := make([]*float64, N)
	for i, v := range n {
		if !math.IsNaN(v) {
			r := math.Round(v*1000) / 1000
			out[i] = &r
		}
	}
	return json.Marshal(out)
}

func (n *Nutrients) UnmarshalJSON(b []byte) error {
	var in []*float64
	if err := json.Unmarshal(b, &in); err != nil {
		return err
	}
	for i := range n {
		n[i] = math.NaN()
		if i < len(in) && in[i] != nil {
			n[i] = *in[i]
		}
	}
	return nil
}

// Of gives what is in so many grams.
func (n Nutrients) Of(grams float64) (out Nutrients) {
	for i, v := range n {
		out[i] = v * grams / 100
	}
	return
}

type Unit struct {
	Name  string
	Grams float64
}

func (u Unit) MarshalJSON() ([]byte, error) { return json.Marshal([]any{u.Name, u.Grams}) }
func (u *Unit) UnmarshalJSON(b []byte) error {
	return json.Unmarshal(b, &[]any{&u.Name, &u.Grams})
}

type Food struct {
	ID      string    `json:"id"`
	Name    string    `json:"n"`
	Aliases []string  `json:"a,omitempty"`
	Source  string    `json:"s"`
	Made    string    `json:"m,omitempty"` // the ingredients, when it was worked out from them
	Per     Nutrients `json:"v"`           // in 100 g
	Units   []Unit    `json:"u"`           // the first one counts when none is said
	Dry     string    `json:"dry,omitempty"`
	Tier    int       `json:"t,omitempty"` // 0 everyday, 1 Indian dishes, 2 everything else
}

type part struct {
	Food string
	Qty  float64
	Unit string
}

func (p *part) UnmarshalJSON(b []byte) error {
	return json.Unmarshal(b, &[]any{&p.Food, &p.Qty, &p.Unit})
}

// Table is all foods, with those of the owner on top.
type Table struct {
	mu       sync.RWMutex
	byID     map[string]*Food
	all      []*Food
	exact    map[string][]*Food // by the name as it is written
	folded   map[string][]*Food // by how it sounds
	combos   map[string][]part
	longest  int                // words in the longest name
	portions map[string]float64 // what the owner's own katori weighs: food + "/" + unit
	ordinary map[string]bool    // every word of the names this program came with, by how it sounds
}

func New() *Table {
	z, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		panic(err)
	}
	var in struct {
		Keys   []string
		Foods  []*Food
		Combos []struct {
			A []string
			I []part
		}
	}
	if err := json.NewDecoder(z).Decode(&in); err != nil || !slices.Equal(in.Keys, Keys) {
		panic("the food table is not the one this program was made for")
	}
	t := &Table{byID: map[string]*Food{}, exact: map[string][]*Food{}, folded: map[string][]*Food{}, combos: map[string][]part{}, portions: map[string]float64{}, ordinary: map[string]bool{}}
	for _, f := range in.Foods {
		t.add(f)
		if f.Tier < 2 {
			for _, a := range append([]string{f.Name}, f.Aliases...) {
				for _, w := range Words(a) {
					t.ordinary[Fold(w)] = true
				}
			}
		}
	}
	for _, c := range in.Combos {
		for _, a := range c.A {
			k := foldAll(Words(a))
			t.combos[k] = c.I
			t.longest = max(t.longest, len(strings.Fields(k)))
		}
	}
	return t
}

func (t *Table) add(f *Food) {
	t.byID[f.ID] = f
	t.all = append(t.all, f)
	if f.Tier == 2 { // only found by searching: thousands of names would claim words of ordinary messages
		return
	}
	for _, a := range append([]string{f.Name}, f.Aliases...) {
		t.name(a, f)
	}
}

func (t *Table) name(a string, f *Food) {
	w := Words(a)
	if len(w) == 0 {
		return
	}
	put := func(m map[string][]*Food, k string) {
		if !slices.Contains(m[k], f) {
			m[k] = append(m[k], f)
			slices.SortStableFunc(m[k], func(a, b *Food) int { return a.Tier - b.Tier })
		}
	}
	put(t.exact, strings.Join(w, " "))
	put(t.folded, foldAll(w))
	t.longest = max(t.longest, len(w))
}

// Learn puts a food of the owner before all others of that name, or replaces it.
func (t *Table) Learn(f Food) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.forget(f.ID)
	f.Tier = -1
	t.add(&f)
}

// Forget takes a food of the owner out again.
func (t *Table) Forget(id string) { t.mu.Lock(); defer t.mu.Unlock(); t.forget(id) }

func (t *Table) forget(id string) {
	if t.byID[id] == nil {
		return
	}
	drop := func(f *Food) bool { return f.ID == id }
	t.all = slices.DeleteFunc(t.all, drop)
	for _, m := range []map[string][]*Food{t.exact, t.folded} {
		for k, l := range m {
			if slices.ContainsFunc(l, drop) {
				if l = slices.DeleteFunc(slices.Clone(l), drop); len(l) == 0 {
					delete(m, k)
				} else {
					m[k] = l
				}
			}
		}
	}
	delete(t.byID, id)
}

// Call makes a name mean this food from now on.
func (t *Table) Call(name, id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	w := Words(name)
	if f := t.byID[id]; f != nil && len(w) > 0 {
		for m, k := range map[*map[string][]*Food]string{&t.exact: strings.Join(w, " "), &t.folded: foldAll(w)} {
			(*m)[k] = append([]*Food{f}, slices.DeleteFunc(slices.Clone((*m)[k]), func(x *Food) bool { return x.ID == id })...)
		}
		delete(t.combos, foldAll(w))
		t.longest = max(t.longest, len(w))
	}
}

// Weigh remembers what one unit of a food weighs at the owner's home. 0 forgets it.
func (t *Table) Weigh(id, unit string, grams float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if grams > 0 {
		t.portions[id+"/"+unit] = grams
	} else {
		delete(t.portions, id+"/"+unit)
	}
}

func (t *Table) Get(id string) *Food { t.mu.RLock(); defer t.mu.RUnlock(); return t.byID[id] }

// usual is what a unit weighs when the food itself does not say.
var usual = map[string]float64{"katori": 150, "bowl": 230, "plate": 280, "cup": 180, "mug": 250, "glass": 250, "tbsp": 15, "tsp": 5, "spoon": 12, "ladle": 80, "handful": 30,
	"slice": 30, "scoop": 30, "packet": 50, "can": 330, "bottle": 500, "peg": 30, "shot": 30, "pint": 330, "cube": 20, "bar": 40, "tub": 100}

// Weight gives the grams of so many units. An empty unit is the food's own first one, whose name comes back.
func (t *Table) Weight(f *Food, qty float64, unit string) (grams float64, as string) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	find := func(u string) (float64, bool) {
		if g := t.portions[f.ID+"/"+u]; g > 0 {
			return g, true
		}
		for _, x := range f.Units {
			if x.Name == u {
				return x.Grams, true
			}
		}
		return 0, false
	}
	first := Unit{"serving", 100}
	if len(f.Units) > 0 {
		first = f.Units[0]
	}
	switch unit {
	case "g", "ml":
		return qty, unit
	case "":
		unit = first.Name
		if _, ok := find("piece"); ok && qty >= 5 { // nobody eats ten handfuls of peanuts
			unit = "piece"
		}
	}
	if qty == 0.5 {
		if g, ok := find("half " + unit); ok { // half a plate of a restaurant is more than half
			return g, unit
		}
		if g, ok := find("half"); ok && unit == first.Name {
			return g, unit
		}
	}
	if g, ok := find(unit); ok {
		return qty * g, unit
	}
	if g := usual[unit]; g > 0 {
		return qty * g, unit
	}
	g, _ := find(first.Name)
	if g == 0 {
		g = first.Grams
	}
	return qty * g, first.Name
}

// UnitsOf lists the units to choose from, with the owner's own weights.
func (t *Table) UnitsOf(f *Food) []Unit {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := []Unit{}
	for _, u := range f.Units {
		if g := t.portions[f.ID+"/"+u.Name]; g > 0 {
			u.Grams = g
		}
		if !strings.HasPrefix(u.Name, "half") {
			out = append(out, u)
		}
	}
	return out
}

// Totals adds up amounts. Known tells how much of the energy comes from foods where each nutrient was measured, from 0 to 1.
func Totals(list []Nutrients) (sum Nutrients, known [N]float64) {
	var energy float64
	for _, n := range list {
		energy += n[Kcal]
		for i, v := range n {
			if !math.IsNaN(v) {
				sum[i] += v
				known[i] += n[Kcal]
			}
		}
	}
	for i := range known {
		if energy > 0 {
			known[i] /= energy
		} else {
			known[i] = 1
		}
	}
	return
}
