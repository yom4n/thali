package food

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
)

// Words cuts a text into lower-case words without punctuation.
func Words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(strings.NewReplacer("'s", "", "’s", "", "'", "", "’", "").Replace(s)), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) })
}

// Fold writes a word the way it sounds, because Hindi in Latin letters has no fixed spelling: gobhi, gobi and gobhee are one word.
func Fold(w string) string {
	if len(w) <= 2 {
		return w
	}
	for _, r := range [][2]string{{"chh", "ch"}, {"ph", "f"}, {"aa", "a"}, {"ee", "i"}, {"ea", "i"}, {"oo", "u"}, {"ou", "u"}, {"w", "v"}, {"z", "j"}, {"q", "k"}, {"ck", "k"}, {"y", "i"}, {"ii", "i"}} {
		w = strings.ReplaceAll(w, r[0], r[1])
	}
	var b []rune
	r := []rune(w)
	for i, c := range r {
		if i > 0 && c == r[i-1] { // double letters
			continue
		}
		if c == 'h' && i > 0 && strings.ContainsRune("bdgjkt", r[i-1]) { // breath
			continue
		}
		b = append(b, c)
	}
	if len(b) > 3 && b[len(b)-1] == 's' {
		b = b[:len(b)-1]
	}
	if len(b) > 3 && strings.ContainsRune("aeiu", b[len(b)-1]) { // paratha, parathe
		b = b[:len(b)-1]
	}
	return string(b)
}

func foldAll(w []string) string {
	out := make([]string, len(w))
	for i, x := range w {
		out[i] = Fold(x)
	}
	return strings.Join(out, " ")
}

// Named finds the food, or the foods of a combination, that these words name exactly or by their sound. sure is 1 for the written name.
func (t *Table) Named(w []string) (f *Food, combo []Portion, sure float64) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if len(w) == 0 || len(w) > t.longest {
		return nil, nil, 0
	}
	said := strings.Join(w, " ")
	if l := t.exact[said]; len(l) > 0 {
		return l[0], nil, 1
	}
	if l := t.exact[strings.TrimSuffix(said, "s")]; len(l) > 0 {
		return l[0], nil, 0.98
	}
	k := foldAll(w)
	for _, p := range t.combos[k] {
		combo = append(combo, Portion{t.byID[p.Food], p.Qty, p.Unit})
	}
	if combo != nil {
		return nil, combo, 1
	}
	if l := t.folded[k]; len(l) > 0 && len(said) > 4 {
		return l[0], nil, 0.94
	} else if len(l) > 0 && len(k) > 2 { // too short to be sure: "room" sounds like rum
		return l[0], nil, 0.7
	}
	return nil, nil, 0
}

// Near finds the food whose name these words misspell.
func (t *Table) Near(w []string) (*Food, float64) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	k, long := foldAll(w), len(strings.Join(w, ""))
	if long < 5 || len(k) < 4 {
		return nil, 0
	}
	var best *Food
	near := 3
	for name, l := range t.folded {
		if d := len(name) - len(k); d > 2 || d < -2 || strings.Count(name, " ") != strings.Count(k, " ") || name[0] != k[0] { // people slip in the middle of a word, not at its start
			continue
		}
		// ties go to the everyday food, then to the first in the alphabet, so that the answer never changes
		if d := apart(name, k); d < near || d == near && best != nil && (l[0].Tier < best.Tier || l[0].Tier == best.Tier && l[0].ID < best.ID) {
			near, best = d, l[0]
		}
	}
	if near == 1 || near == 2 && len(k) >= 9 {
		return best, 0.92 - 0.05*float64(near)
	}
	return nil, 0
}

type Portion struct {
	Food *Food
	Qty  float64
	Unit string
}

// Longest is how many words a name can have.
func (t *Table) Longest() int { t.mu.RLock(); defer t.mu.RUnlock(); return t.longest }

type Hit struct {
	Food  *Food
	Score float64 // from 0 to 1. Above 0.8 it is a misspelling of that name; below, only something like it.
}

// Search finds foods by a name that may be misspelt or incomplete, best first.
func (t *Table) Search(q string, most int) []Hit {
	t.mu.RLock()
	defer t.mu.RUnlock()
	w := Words(q)
	if len(w) == 0 {
		return nil
	}
	fq := strings.Fields(foldAll(w))
	whole := strings.Join(fq, " ")
	var out []Hit
	for _, f := range t.all {
		best := score(fq, whole, f.Name)
		for _, a := range f.Aliases {
			best = max(best, score(fq, whole, a)*0.995)
		}
		if best > 0.3 {
			out = append(out, Hit{f, best - 0.04*float64(max(f.Tier, 0)) + 0.01*float64(max(-f.Tier, 0))})
		}
	}
	slices.SortStableFunc(out, func(a, b Hit) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		return len(a.Food.Name) - len(b.Food.Name)
	})
	return out[:min(most, len(out))]
}

func score(q []string, whole, name string) float64 {
	n := strings.Fields(foldAll(Words(name)))
	if len(n) == 0 {
		return 0
	}
	joined := strings.Join(n, " ")
	if joined == whole {
		return 0.97
	}
	if d, l := apart(whole, joined), min(len(whole), len(joined)); l >= 4 && (d == 1 || d == 2 && l >= 8) {
		return 0.9 - 0.04*float64(d)
	}
	found, weight := 0.0, 0.0
	for i, a := range q {
		best := 0.0
		for _, b := range n {
			switch {
			case a == b:
				best = 1
			case len(a) >= 2 && strings.HasPrefix(b, a) && i == len(q)-1: // still typing
				best = max(best, 0.85)
			case len(a) >= 5 && len(b) >= 5 && apart(a, b) == 1:
				best = max(best, 0.8)
			}
		}
		found += best * float64(len(a))
		weight += float64(len(a))
	}
	covered := found / weight
	if covered < 0.45 {
		return 0
	}
	return 0.78*covered*covered - 0.02*float64(min(max(0, len(n)-len(q)), 8))
}

// apart counts the letters to change, add, drop or swap to get from one word to the other. It gives up above 2.
func apart(a, b string) int {
	x, y := []rune(a), []rune(b)
	if len(x)-len(y) > 2 || len(y)-len(x) > 2 {
		return 3
	}
	before, prev, cur := make([]int, len(y)+1), make([]int, len(y)+1), make([]int, len(y)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(x); i++ {
		cur[0] = i
		for j := 1; j <= len(y); j++ {
			c := 1
			if x[i-1] == y[j-1] {
				c = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+c)
			if i > 1 && j > 1 && x[i-1] == y[j-2] && x[i-2] == y[j-1] {
				cur[j] = min(cur[j], before[j-2]+1)
			}
		}
		before, prev, cur = prev, cur, before
	}
	return prev[len(y)]
}
