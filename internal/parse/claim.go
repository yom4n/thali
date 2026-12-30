package parse

import "thali/internal/food"

// What somebody says is in a food is about that food: "yoga bar 20g protein" has no protein powder in it.

var inside = map[string]string{
	"protein": "p", "proteins": "p", "protien": "p", "protiens": "p", "protin": "p", "protine": "p", "carb": "c", "carbs": "c", "carbohydrate": "c", "carbohydrates": "c", "fat": "f", "fats": "f",
	"fibre": "fib", "fiber": "fib", "kcal": "kcal", "kcals": "kcal", "cal": "kcal", "cals": "kcal", "calorie": "kcal", "calories": "kcal",
}

// After these words protein is a food, or part of the name of one.
var made = set("powder powders shake shakes bar bars scoop scoops isolate concentrate water drink cookie cookies smoothie smoothies free ball balls biscuit biscuits")

// Before protein, these measure the powder: "1 scoop protein 25g".
var powder = set("scoop tbsp tsp spoon glass cup serving")

type claim struct {
	key  string
	much float64
	each bool // of one piece
	next bool // of the food that comes, not of the one before
}

// claims puts one token in the place of everything that says what is in a food.
func claims(t *food.Table, tok []token) (out []token, any bool) {
	for i := 0; i < len(tok); {
		c, n := claimAt(t, tok, i)
		if n == 0 {
			out = append(out, tok[i])
			i++
			continue
		}
		if k := len(out) - 1; k >= 0 && (out[k].text == "contains" || out[k].text == "containing") {
			out = out[:k]
		}
		out = append(out, token{kind: fact, claim: c})
		any = true
		i += n
	}
	apart := func(x token) bool { return x.kind == stop || x.kind == mark || between[x.text] || meals[x.text] != "" }
	for i := 0; i < len(out); i++ {
		if out[i].kind != fact {
			continue
		}
		last := i // several of them in a row are about the same food
		for j := i + 1; j < len(out) && (out[j].kind == fact || apart(out[j]) && out[j].kind != mark); j++ {
			if out[j].kind == fact {
				last = j
			}
		}
		before, after := i > 0 && !apart(out[i-1]), last+1 < len(out) && !apart(out[last+1]) && !filler[out[last+1].text]
		for j := i; j <= last; j++ {
			out[j].claim.next = i == 0 || !before && after
		}
		i = last
	}
	return
}

// claimAt reads one at this place, and says how many tokens it has. 0 means that there is none.
func claimAt(t *food.Table, tok []token, i int) (c claim, n int) {
	at := func(k int) token {
		if k >= 0 && k < len(tok) {
			return tok[k]
		}
		return token{kind: stop}
	}
	name := func(from, to int) bool {
		var w []string
		for k := from; k < to; k++ {
			if at(k).kind != word {
				return false
			}
			w = append(w, tok[k].text)
		}
		f, combo, _ := t.Named(w)
		return f != nil || combo != nil
	}
	j := i
	if tok[i].kind == number { // 20g protein, 20 g of protein, 250 kcal
		c.much = tok[i].num
		j++
		weighed := units[at(j).text] == "g"
		if weighed {
			if j++; at(j).text == "of" {
				j++
			}
		}
		if at(j).kind != word {
			return c, 0
		}
		if c.key = inside[at(j).text]; c.key == "" || c.key == "kcal" && weighed || c.key != "kcal" && !weighed && c.much < 5 {
			return c, 0
		}
		if at(j+1).kind == number && units[at(j+2).text] == "g" && at(j+3).text != "of" && inside[at(j+3).text] == "" && c.key != "kcal" { // "oats 40g protein 5g": 5 g, in 40 g of oats
			return c, 0
		}
		if c.key != "kcal" && (made[at(j+1).text] || name(j, j+2) || name(j, j+3)) { // 30g protein bar
			return c, 0
		}
		j++
	} else { // protein 20g, calories 250
		if tok[i].kind != word || at(i+1).kind != number {
			return c, 0
		}
		c.key, c.much = inside[tok[i].text], tok[i+1].num
		weighed := units[at(i+2).text] == "g"
		if c.key == "" || c.key == "kcal" && weighed || c.key != "kcal" && !weighed && (c.much < 5 || at(i+2).kind == word || at(i+2).kind == number) {
			return c, 0
		}
		if c.key != "kcal" && (at(i-1).kind == number || at(i-2).kind == number && powder[units[at(i-1).text]] || name(i-1, i+1) || name(i-2, i+1)) { // whey protein 30g
			return c, 0
		}
		if j = i + 2; weighed {
			j++
		}
	}
	if x := at(j).text; x == "each" || x == "apiece" {
		c.each = true
		j++
	} else if x == "per" && at(j+1).kind == word {
		c.each = true
		j += 2
	}
	return c, j - i
}

// kind reads "high protein" of "high protein oats", and the "protein" of "protein bread". They are oats and bread, but which? It gives how many words that are.
func (r *reader) kind(i int) int {
	word := func(k int) string {
		if k >= 0 && k < len(r.tok) && r.tok[k].kind == word {
			return r.tok[k].text
		}
		return ""
	}
	n := 1
	if w := word(i); w == "high" || w == "low" || w == "extra" || w == "rich" {
		n = 2
	} else if r.qty > 0 && powder[r.unit] { // "1 scoop protein, banana"
		return 0
	}
	if k := inside[word(i+n-1)]; k == "" || k == "kcal" {
		return 0
	}
	for l := 1; l <= 3; l++ {
		var w []string
		for k := i + n; k < i+n+l && word(k) != ""; k++ {
			w = append(w, word(k))
		}
		if len(w) < l || filler[w[0]] || between[w[0]] || units[w[0]] != "" {
			return 0
		}
		if f, _, sure := r.t.Named(w); f != nil && sure >= Sure {
			return n
		}
	}
	return 0
}

// claim gives what was said to the food it is about.
func (r *reader) claim(c claim) {
	if c.next {
		r.claims = append(r.claims, c)
		return
	}
	r.flush()
	to := len(r.out) - 1
	for to >= 0 && len(r.out[to].items) == 0 {
		to--
	}
	if to < 0 && r.unit != "" { // "1 bar (21g protein)": nobody said what kind of bar
		r.loose, r.unit = []string{r.unit}, ""
		r.flush()
		to = len(r.out) - 1
	}
	if to < 0 {
		r.claims = append(r.claims, c)
		return
	}
	r.out[to].claims = append(r.out[to].claims, c)
}

// share hands the claims of an event to its foods. A combination shares them by what is in each.
func (e *event) share() {
	for _, c := range e.claims {
		much, sum, at := c.much, 0., index(c.key)
		if c.each && len(e.items) > 0 && e.items[0].Unit != "g" && e.items[0].Unit != "ml" && e.items[0].Qty > 0 {
			much *= e.items[0].Qty
		}
		for _, i := range e.items {
			if i.Food != nil {
				sum += i.Food.Per[at] * i.Grams
			}
		}
		for k := range e.items {
			i := &e.items[k]
			part := 1 / float64(len(e.items))
			if sum > 0 && len(e.items) > 1 && i.Food != nil {
				part = i.Food.Per[at] * i.Grams / sum
			}
			if i.Claim == nil {
				i.Claim = food.Claim{}
			}
			i.Claim[c.key] = much * part
		}
	}
}

func index(key string) int {
	for i, k := range food.Keys {
		if k == key {
			return i
		}
	}
	return 0
}

// believe puts what the owner said in the place of what the table says.
func (m *Message) believe() {
	for e := range m.Entries {
		for k := range m.Entries[e].Items {
			i := &m.Entries[e].Items[k]
			if len(i.Claim) == 0 || i.Food == nil {
				continue
			}
			per, grams, ok := i.Claim.On(i.Per(), i.Grams, i.Unit == "g" || i.Unit == "ml")
			if !ok || grams > Most {
				i.Score = min(i.Score, 0.6) // it cannot be this food
				continue
			}
			if had := i.Per().Of(i.Grams)[food.Protein]; i.Food.Tier < 2 && i.Claim["p"] > 3*had+10 { // "banana, 25g protein"
				i.Score = min(i.Score, 0.6)
			}
			i.Exact, i.Grams = &per, grams
		}
	}
}
