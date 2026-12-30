// Package parse reads what somebody texts about their food: "2 roti dal n some rice, chai at 5".
//
// It never guesses in silence. Every food it finds has a score, and what it does not know comes back as the words that were said.
package parse

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"thali/internal/food"
)

const (
	Sure = 0.8   // from here on a food counts as understood
	Most = 5000. // grams of one thing at one meal
	Turn = 5     // the hour at which a new day starts: what is eaten at 1 at night belongs to the evening
)

type Item struct {
	Raw   string     // the words it was said with
	Food  *food.Food // nil when not known
	Qty   float64
	Unit  string
	Grams float64
	Score float64
	Said  bool            // an amount was said
	Own   string          // the unit as it was said. Unit is filled in when there is none.
	Claim food.Claim      // what was said to be in it
	Exact *food.Nutrients // in 100 g, when it is not what the table says
}

// Per is what 100 g of it hold.
func (i Item) Per() food.Nutrients {
	if i.Exact != nil {
		return *i.Exact
	}
	return i.Food.Per
}

type Entry struct {
	Day   string // 2026-12-27
	Meal  string // breakfast, lunch, snacks, dinner
	At    string // 14:45, or empty when nobody knows
	Items []Item
}

type Message struct{ Entries []Entry }

// Sure says whether everything was understood.
func (m Message) Sure() bool {
	for _, e := range m.Entries {
		for _, i := range e.Items {
			if i.Food == nil || i.Score < Sure {
				return false
			}
		}
	}
	return len(m.Entries) > 0
}

// DayOf gives the day a moment belongs to.
func DayOf(t time.Time) string { return t.Add(-Turn * time.Hour).Format(time.DateOnly) }

// MealAt gives the meal of a time of day.
func MealAt(minute int) string {
	switch {
	case minute >= Turn*60 && minute < 11*60+30:
		return "breakfast"
	case minute >= 11*60+30 && minute < 16*60:
		return "lunch"
	case minute >= 16*60 && minute < 19*60:
		return "snacks"
	case minute >= 19*60 && minute < 23*60:
		return "dinner"
	}
	return "snacks"
}

type kind int

const (
	word kind = iota
	number
	stop // a comma, a new line
	mark // a meal, a time or a day
	fact // what is in a food
)

type token struct {
	kind  kind
	text  string
	num   float64
	mark  marker
	claim claim
}

type marker struct {
	meal string
	at   int  // minutes since midnight, -1 for none
	half bool // at is on a 12-hour clock, and nobody said which half
	day  int  // 0 today, -1 yesterday
	days bool // a day was said
}

var (
	fractions = strings.NewReplacer("½", " 1/2 ", "¼", " 1/4 ", "¾", " 3/4 ", "⅓", " 1/3 ", "⅔", " 2/3 ", "7up", "sprite", "7 up", "sprite", "w/o", " without ", "w/", " with ", "’", "'")
	clock     = regexp.MustCompile(`(?:\b(?:at|around|about|by)\s+|@\s*)?\b(\d{1,2})(?:[:.](\d{2}))?\s*(am|pm|a\.m\.?|p\.m\.?|baje|bje|bajey|baj|o'?\s?clock)(?:\b|$)|(?:\b(?:at|around|about|by)\s+|@\s*)?\b(\d{1,2}):(\d{2})\b`)
	atHour    = regexp.MustCompile(`(?:\b(?:at|around)\s+|@\s*)(\d{1,2})(?:\.(\d{2}))?\s*($|[,;\n]|\b(?:i|had|for|in|and|we|ate)\b)`)
	ago       = regexp.MustCompile(`\b(half an|half|an|a|one|two|\d+(?:\.\d+)?)\s*(minutes?|mins?|hours?|hrs?|ghante|ghanta)\s*(?:ago|back|pehle|phle)\b`)
	pieces    = regexp.MustCompile(`\d+/\d+|\d+(?:\.\d+)?|\.\d+|[\p{L}\p{M}']+|[,;\n+&|]|\.(?:\s|$)|\x01\d+\x01`)
	span      = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*(?:-|–|to|or|ya)\s*(\d+(?:\.\d+)?)`)
	yesterday = regexp.MustCompile(`\b(?:yesterday'?s?|yday|kal|last (night)|day before yesterday|parson?|parso)\b`)
)

// tokens cuts a message into words, numbers, stops and marks.
func tokens(text string, now time.Time) (out []token) {
	if len(text) > 2000 {
		text = text[:2000]
	}
	s := fractions.Replace(strings.ToLower(strings.ToValidUTF8(strings.ReplaceAll(text, "\x01", " "), " ")))
	var marks []marker
	put := func(m marker) string {
		marks = append(marks, m)
		return " \x01" + strconv.Itoa(len(marks)-1) + "\x01 "
	}
	s = yesterday.ReplaceAllStringFunc(s, func(x string) string {
		m := marker{at: -1, day: -1, days: true}
		if strings.HasPrefix(x, "day before") || strings.HasPrefix(x, "parso") {
			m.day = -2
		}
		if x == "last night" {
			m.meal = "dinner"
		}
		return put(m)
	})
	s = ago.ReplaceAllStringFunc(s, func(x string) string {
		p := ago.FindStringSubmatch(x)
		n, ok := map[string]float64{"half an": 0.5, "half": 0.5, "an": 1, "a": 1, "one": 1, "two": 2}[p[1]]
		if !ok {
			n, _ = strconv.ParseFloat(p[1], 64)
		}
		if p[2][0] != 'm' {
			n *= 60
		}
		if n > 24*60 {
			return x
		}
		t := now.Add(-time.Duration(n) * time.Minute)
		return put(marker{at: t.Hour()*60 + t.Minute()})
	})
	hour := func(h, m, half string) (marker, bool) {
		a, _ := strconv.Atoi(h)
		b, _ := strconv.Atoi(m)
		if a > 24 || b > 59 {
			return marker{}, false
		}
		at := (a%24)*60 + b
		switch {
		case strings.HasPrefix(half, "p"):
			at = (a%12+12)*60 + b
		case strings.HasPrefix(half, "a"):
			at = a%12*60 + b
		case a <= 12:
			return marker{at: a%12*60 + b, half: true}, true
		}
		return marker{at: at}, true
	}
	s = clock.ReplaceAllStringFunc(s, func(x string) string {
		p := clock.FindStringSubmatch(x)
		m, ok := hour(p[1]+p[4], p[2]+p[5], p[3])
		if !ok {
			return x
		}
		return put(m)
	})
	s = atHour.ReplaceAllStringFunc(s, func(x string) string {
		p := atHour.FindStringSubmatch(x)
		m, ok := hour(p[1], p[2], "")
		if !ok {
			return x
		}
		return put(m) + " " + p[3]
	})
	s = span.ReplaceAllStringFunc(s, func(x string) string {
		p := span.FindStringSubmatch(x)
		a, _ := strconv.ParseFloat(p[1], 64)
		b, _ := strconv.ParseFloat(p[2], 64)
		if b <= a || b > 3*a {
			return x
		}
		return strconv.FormatFloat((a+b)/2, 'f', -1, 64)
	})
	for _, p := range pieces.FindAllString(s, -1) {
		switch {
		case p[0] == 1:
			i, _ := strconv.Atoi(strings.Trim(p, "\x01"))
			out = append(out, token{kind: mark, mark: marks[i]})
		case strings.Contains(p, "/"):
			a, b, _ := strings.Cut(p, "/")
			x, _ := strconv.ParseFloat(a, 64)
			y, _ := strconv.ParseFloat(b, 64)
			if y > 0 {
				out = append(out, token{kind: number, text: p, num: x / y})
			}
		case unicode.IsDigit(rune(p[0])) || len(p) > 1 && p[0] == '.' && unicode.IsDigit(rune(p[1])):
			x, _ := strconv.ParseFloat(p, 64)
			out = append(out, token{kind: number, text: p, num: x})
		case strings.ContainsAny(p, ",;\n+&|."):
			out = append(out, token{kind: stop})
		default:
			if p = strings.ReplaceAll(p, "'", ""); p != "" {
				out = append(out, token{kind: word, text: p})
			}
		}
	}
	return
}

// event is what the first reading finds, in the order it was said.
type event struct {
	items  []Item
	mark   *marker
	stop   bool
	claims []claim
}

type reader struct {
	t      *food.Table
	tok    []token
	out    []event
	qty    float64 // said, and not used yet
	unit   string
	size   string
	loose  []string // words nobody knows yet
	skip   bool     // "no ..."
	claims []claim  // said about the food that comes next
	last   int      // the event of the food just read, or -1: what follows may still belong to it
}

// Parse reads a message. now is the time on the phone.
func Parse(t *food.Table, text string, now time.Time) Message {
	said := tokens(text, now)
	if tok, any := claims(t, said); any {
		if m := read(t, tok, now); len(m.Entries) > 0 {
			return m
		} // only "25g protein": then that is the food
	}
	return read(t, said, now)
}

func read(t *food.Table, tok []token, now time.Time) Message {
	r := &reader{t: t, tok: tok, last: -1}
	for i := 0; i < len(r.tok); {
		i += r.step(i)
	}
	r.flush()
	for i := range r.out {
		r.out[i].share()
	}
	m := group(t, r.out, now)
	m.believe()
	return m
}

func (r *reader) words(i, n int) (w []string) {
	if i+n > len(r.tok) {
		return nil
	}
	for _, x := range r.tok[i : i+n] {
		if x.kind != word && x.kind != number {
			return nil
		}
		w = append(w, x.text)
	}
	return
}

func (r *reader) step(i int) int {
	x := r.tok[i]
	if x.kind == fact {
		r.claim(x.claim)
		return 1
	}
	if x.kind == stop {
		r.flush()
		r.end()
		return 1
	}
	if x.kind == mark {
		r.flush()
		m := x.mark
		r.out = append(r.out, event{mark: &m})
		r.last = -1
		return 1
	}
	if n := r.product(i); n > 0 {
		return n
	}
	// a name first, the longest one: "bread and butter", "5 star", "half fry"
	for n := min(r.t.Longest(), len(r.tok)-i); n > 0; n-- {
		w := r.words(i, n)
		if w == nil || n == 1 && (x.kind == number || (filler[x.text] || between[x.text])) {
			continue
		}
		if f, combo, sure := r.t.Named(w); sure >= 0.98 || sure > 0 && !r.known(w) {
			if k := r.kind(i); k > 0 && n <= k {
				r.flush()
				r.loose, r.last = r.words(i, k), -1
				return k
			}
			r.found(i, n, f, combo, sure)
			return n
		}
	}
	if x.kind == number {
		return r.number(i, x.num)
	}
	if k := r.kind(i); k > 0 {
		r.flush()
		r.loose, r.last = r.words(i, k), -1
		return k
	}
	w := x.text
	if m, ok := meals[w]; ok {
		r.flush()
		r.out = append(r.out, event{mark: &marker{meal: m, at: -1}})
		r.last = -1
		return 1
	}
	if without[w] {
		r.flush()
		r.skip = true
		return 1
	}
	if r.leads(i) { // "in" of "in lunch", which separates nothing
		return 1
	}
	if between[w] {
		r.flush()
		r.end()
		return 1
	}
	if n, ok := numbers[w]; ok {
		if (w == "a" || w == "an") && r.qty > 0 { // "half an apple"
			return 1
		}
		return r.number(i, n)
	}
	if u, ok := units[w]; ok {
		r.measure(u)
		return 1
	}
	if s, ok := sizes[w]; ok {
		r.size = s
		return 1
	}
	if filler[w] {
		return 1
	}
	// misspelt?
	for n := min(4, len(r.tok)-i); n > 0; n-- {
		w := r.words(i, n)
		if w == nil || r.known(w) && n > 1 {
			continue
		}
		if f, sure := r.t.Near(w); f != nil {
			r.found(i, n, f, nil, sure)
			return n
		}
	}
	r.loose = append(r.loose, w)
	return 1
}

// product reads a brand and what follows it as one thing: "paper boat aam panna" has no papad in it. It gives 0 when there is no brand, or when the usual way does as well.
func (r *reader) product(i int) int {
	from := i
	if r.tok[i].text == "the" { // The Whole Truth
		from++
	}
	n := from
	for n < len(r.tok) && n < from+9 && r.tok[n].kind == word {
		w := r.tok[n].text
		if n > from && (between[w] || without[w] || meals[w] != "" || sizes[w] != "" || numbers[w] > 0 || units[w] != "" && units[w] != "bar") {
			break
		}
		n++
	}
	var w []string
	for _, x := range r.tok[from:n] {
		w = append(w, x.text)
	}
	own := food.Brand(w)
	for len(w) > own && filler[w[len(w)-1]] { // "after gym"
		w = w[:len(w)-1]
	}
	if own == 0 || len(w) == own {
		return 0
	}
	if f, combo, sure := r.t.Named(w); sure >= Sure && (f != nil || combo != nil) {
		return 0
	}
	brand, _, _ := r.t.Named(w[:own])
	if f, _, sure := r.t.Named(w[own:]); f != nil && f == brand && sure >= Sure { // "haldiram aloo bhujia"
		return 0
	}
	// What is it like? The words after the brand say it, the last ones best.
	like := brand
	try := func(w []string) {
		if like != brand || len(w) == 1 && (filler[w[0]] || units[w[0]] != "") {
			return
		}
		if f, _, sure := r.t.Named(w); f != nil && sure >= Sure {
			like = f
		}
	}
	for a := own; a < len(w); a++ { // "dark chocolate muesli" is muesli
		try(w[a:])
	}
	for z := len(w) - 1; z > own; z-- {
		for a := own; a < z; a++ {
			try(w[a:z])
		}
	}
	r.flush()
	if like != nil {
		r.last = -1 // "curd, epigamia yogurt" are two
		r.found(from, len(w), like, nil, 0.6)
	} else {
		r.loose = w
		if r.last = -1; from+len(w) == len(r.tok) || r.tok[from+len(w)].kind == word && filler[r.tok[from+len(w)].text] {
			r.flush()
		}
	}
	return from - i + len(w)
}

// Bare gives the words that say something about the food itself. After a brand nearly every word does: "too yumm", "good day", "cold brew".
func Bare(raw string) (out []string) {
	w := food.Words(raw)
	brand := false
	for i := range w {
		brand = brand || food.Brand(w[i:]) > 0
	}
	for i, x := range w {
		if brand && !glue[x] || !brand && !filler[x] && !between[x] || food.Brand(w[i:]) > 0 {
			out = append(out, x)
		}
	}
	return
}

// known says whether one of the words has a meaning of its own, so that a likeness to a food proves nothing.
func (r *reader) known(w []string) bool {
	for _, x := range w {
		if _, n := numbers[x]; n || filler[x] || between[x] || without[x] || units[x] != "" || meals[x] != "" || unicode.IsDigit(rune(x[0])) {
			return true
		}
	}
	return false
}

// leads says whether only small words stand between here and a meal or a time.
func (r *reader) leads(i int) bool {
	for j := i; j < len(r.tok) && j < i+4; j++ {
		x := r.tok[j]
		if x.kind == mark || x.kind == word && meals[x.text] != "" {
			return j > i
		}
		if x.kind != word || !(x.text == "in" || x.text == "for" || x.text == "at" || x.text == "as" || x.text == "my" || x.text == "the" || x.text == "this" || x.text == "during" || x.text == "on") {
			return false
		}
	}
	return false
}

func (r *reader) number(i int, n float64) int {
	used := 1
	next := func(k int) string {
		if i+k < len(r.tok) {
			return r.tok[i+k].text
		}
		return ""
	}
	if n >= 1 && n == math.Trunc(n) { // "one and a half", "2 1/2"
		k := 1
		if next(k) == "and" || next(k) == "aur" || next(k) == "n" {
			k++
			if next(k) == "a" {
				k++
			}
		}
		if f, ok := numbers[next(k)]; ok && f < 1 && next(k) != "thoda" && next(k) != "thodi" && next(k) != "little" {
			n, used = n+f, k+1
		} else if i+1 < len(r.tok) && r.tok[i+1].kind == number && strings.Contains(r.tok[i+1].text, "/") && r.tok[i+1].num < 1 {
			n, used = n+r.tok[i+1].num, 2
		}
	}
	if len(r.loose) > 0 {
		r.flush()
	}
	if r.last >= 0 && r.trails(i, used) {
		r.qty = n
		r.apply(i + used)
		return used
	}
	r.qty = n
	return used
}

// trails says whether a number after a food belongs to that food ("roti 2, dal 1 katori") and not to the next one ("2 roti 1 katori dal").
func (r *reader) trails(i, used int) bool {
	it := r.out[r.last].items
	if len(it) == 0 || it[len(it)-1].Said {
		return false
	}
	if i > 0 && r.tok[i-1].text == "x" {
		return true
	}
	for j := i + used; j < len(r.tok); j++ { // up to the stop: does a food still come?
		x := r.tok[j]
		if x.kind == stop || x.kind == mark || between[x.text] || meals[x.text] != "" {
			return true
		}
		if x.kind == number || x.kind == fact || units[x.text] != "" || filler[x.text] || sizes[x.text] != "" {
			continue
		}
		// a food comes. Said like "roti 2 dal 1", the last word is a number or a unit
		for k := len(r.tok) - 1; k > j; k-- {
			if e := r.tok[k]; e.kind == number || units[e.text] != "" {
				return true
			} else if e.kind != stop && !filler[e.text] {
				return false
			}
		}
		return false
	}
	return true
}

// apply gives what was said after a food to that food.
func (r *reader) apply(i int) {
	if i < len(r.tok) && units[r.tok[i].text] != "" { // its unit follows, and measure() finishes this
		return
	}
	r.amount(r.out[r.last].items, r.qty, "", "")
	r.qty = 0
}

func (r *reader) measure(u string) {
	if len(r.loose) > 0 { // "korean ramen bowl"
		r.unit = u
		r.flush()
		return
	}
	if r.last >= 0 {
		it := r.out[r.last].items
		if len(it) > 0 && !it[len(it)-1].Said && (r.qty > 0 || r.unit == "") && r.unit == "" {
			q := r.qty
			if q == 0 {
				q = 1
			}
			r.amount(it, q, u, r.size)
			r.qty, r.size = 0, ""
			return
		}
	}
	r.unit = u
}

func (r *reader) found(i, n int, f *food.Food, combo []food.Portion, sure float64) {
	if r.skip {
		r.skip, r.loose, r.qty, r.unit, r.size = false, nil, 0, "", ""
		return
	}
	raw := strings.Join(append(r.loose, r.words(i, n)...), " ")
	if len(r.loose) > 0 { // "korean noodles" are noodles, but which?
		sure = min(sure, 0.6)
		r.loose = nil
	}
	// "omelette with 3 eggs"
	if f != nil && f.ID == "boiled-egg" && r.qty > 0 && len(r.out) > 0 {
		for j := len(r.out) - 1; j >= 0 && r.out[j].mark == nil; j-- {
			if it := r.out[j].items; len(it) == 1 {
				if it[0].Food != nil && !it[0].Said && has(it[0].Food, "egg") && i > 1 && (r.tok[i-2].text == "with" || r.tok[i-2].text == "of" || r.tok[i-2].text == "from") {
					r.amount(it, r.qty, "egg", "")
					r.qty, r.unit, r.size = 0, "", ""
					return
				}
				break
			}
		}
	}
	if f != nil && r.last >= 0 && r.last == len(r.out)-1 && r.qty == 0 && r.unit == "" { // "kachumber salad" is one salad
		if it := r.out[r.last].items; len(it) == 1 && it[0].Food == f {
			it[0].Raw += " " + raw
			return
		}
	}
	unit := r.unit
	if f != nil && unit == "" && r.qty > 0 && has(f, "egg") && strings.HasPrefix(raw, "egg ") && strings.Contains(raw, "om") { // "3 egg omelette"
		unit = "egg"
	}
	var items []Item
	if f != nil {
		items = []Item{{Raw: raw, Food: f, Score: sure}}
	} else {
		for _, p := range combo {
			items = append(items, Item{Raw: raw, Food: p.Food, Qty: p.Qty, Unit: p.Unit, Score: sure})
		}
	}
	q, said := r.qty, r.qty > 0 || unit != "" || r.size != ""
	if q == 0 {
		if q = 1; len(items) > 1 && unit == "" {
			q = 0 // the usual amounts
		}
	}
	r.amount(items, q, unit, r.size)
	for k := range items {
		items[k].Said = said
	}
	r.out = append(r.out, event{items: items, claims: r.claims})
	r.claims = nil
	r.last = len(r.out) - 1
	r.qty, r.unit, r.size = 0, "", ""
}

func has(f *food.Food, unit string) bool {
	for _, u := range f.Units {
		if u.Name == unit {
			return true
		}
	}
	return false
}

// amount sets how much of the items it was. The parts of a combination keep their proportions.
func (r *reader) amount(items []Item, qty float64, unit, size string) {
	switch unit {
	case "kg", "l":
		qty, unit = qty*1000, map[string]string{"kg": "g", "l": "ml"}[unit]
	case "oz":
		qty, unit = qty*28.35, "g"
	}
	if len(items) > 1 {
		if first := &items[0]; unit == "" && qty >= 1 && (first.Unit == "piece" || first.Unit == "slice") { // "3 roti sabzi" is three rotis and one sabzi
			for k := 1; k < len(items); k++ {
				if items[k].Unit == "tsp" || items[k].Unit == "tbsp" { // but every toast has its butter
					items[k].Qty *= qty / first.Qty
				}
			}
			first.Qty, qty = qty, 1
		}
		if qty == 0 {
			qty = 1
		}
		var whole float64
		for k := range items {
			items[k].Grams, _ = r.t.Weight(items[k].Food, items[k].Qty, items[k].Unit)
			whole += items[k].Grams
		}
		times := qty
		if unit == "g" || unit == "ml" {
			times = qty / whole
		}
		for k := range items {
			i := &items[k]
			i.Qty = math.Round(i.Qty*times*100) / 100
			i.Grams, i.Unit = r.t.Weight(i.Food, i.Qty, i.Unit)
			i.Grams, i.Said = min(i.Grams, Most), true
		}
		return
	}
	i := &items[0]
	i.Said = true
	if i.Food == nil {
		i.Qty, i.Unit, i.Own = qty, unit, unit
		return
	}
	if unit == "g" && i.Food.Dry != "" { // oats are weighed dry
		if d := r.t.Get(i.Food.Dry); d != nil {
			i.Food = d
		}
	}
	grow := 1.0
	if size != "" {
		switch {
		case unit != "" && has(i.Food, size+" "+unit):
			unit = size + " " + unit
		case unit == "" && has(i.Food, size):
			unit = size
		case unit != "g" && unit != "ml":
			grow = bigger[size]
		}
	}
	i.Qty, i.Own = qty, unit
	i.Grams, i.Unit = r.t.Weight(i.Food, qty, unit)
	i.Grams = min(i.Grams*grow, Most)
}

// flush turns loose words into something not known. Words right after a food say more about that food.
func (r *reader) flush() {
	if len(r.loose) == 0 {
		return
	}
	raw := strings.Join(r.loose, " ")
	r.loose = nil
	if r.skip {
		r.skip, r.qty, r.unit, r.size = false, 0, "", ""
		return
	}
	if r.last >= 0 && r.last == len(r.out)-1 && r.qty == 0 && r.unit == "" {
		for k := range r.out[r.last].items {
			i := &r.out[r.last].items[k]
			i.Raw, i.Score = i.Raw+" "+raw, min(i.Score, 0.6)
		}
		return
	}
	q := r.qty
	if q == 0 {
		q = 1
	}
	r.out = append(r.out, event{items: []Item{{Raw: raw, Qty: min(q, Most), Unit: r.unit, Said: r.qty > 0 || r.unit != ""}}, claims: r.claims})
	r.claims = nil
	r.last = -1
	r.qty, r.unit, r.size = 0, "", ""
}

// end closes what belongs together: after a comma an amount is about something new.
func (r *reader) end() {
	r.last, r.skip = -1, false
	r.out = append(r.out, event{stop: true})
}

type part struct {
	marker
	open  bool // what comes next belongs here too
	items []Item
}

// group gives every food its meal, its time and its day.
func group(t *food.Table, in []event, now time.Time) (m Message) {
	var parts []*part
	var cur *part
	var pending []Item
	foodAhead := func(i int) bool {
		for ; i < len(in); i++ {
			if in[i].mark != nil {
				return false
			}
			if len(in[i].items) > 0 {
				return true
			}
		}
		return false
	}
	settle := func() {
		if len(pending) == 0 {
			return
		}
		if cur == nil {
			cur = &part{marker: marker{at: -1}}
			parts = append(parts, cur)
		}
		cur.items = append(cur.items, pending...)
		pending = nil
	}
	day, days := 0, 0
	for i := 0; i < len(in); i++ {
		e := in[i]
		if e.mark == nil {
			if cur != nil && cur.open {
				cur.items = append(cur.items, e.items...)
			} else {
				pending = append(pending, e.items...)
			}
			continue
		}
		starts := i == 0 || in[i-1].stop
		k := marker{at: -1}
		for ; i < len(in) && (in[i].mark != nil || in[i].stop); i++ { // "yesterday, for dinner at 9"
			if x := in[i].mark; x != nil {
				if x.meal != "" {
					k.meal = x.meal
				}
				if x.at >= 0 {
					k.at, k.half = x.at, x.half
				}
				if x.days {
					k.day, k.days = x.day, true
				}
			}
		}
		i--
		if k.days {
			day = k.day
			days++
		}
		before := len(pending) > 0 || cur != nil && len(cur.items) > 0
		if (starts || !before) && foodAhead(i+1) {
			settle()
			cur = &part{marker: k, open: true}
			parts = append(parts, cur)
			continue
		}
		if len(pending) > 0 {
			cur = &part{marker: k, items: pending}
			parts = append(parts, cur)
			pending = nil
		} else if cur != nil {
			if k.meal != "" {
				cur.meal = k.meal
			}
			if k.at >= 0 {
				cur.at, cur.half = k.at, k.half
			}
			if k.days {
				cur.day, cur.days = k.day, true
			}
		}
	}
	settle()
	minute := now.Hour()*60 + now.Minute()
	late := func(m int) int { // minutes since the day began, so that 1 at night comes after 11
		if m < Turn*60 {
			return m + 24*60
		}
		return m
	}
	for _, p := range parts {
		if len(p.items) == 0 {
			continue
		}
		if days == 1 {
			p.day = day // "yesterday breakfast poha, lunch dal chawal": both
		}
		if p.at >= 0 && p.half {
			switch noon := p.at + 12*60; {
			case p.meal == "breakfast":
			case p.meal == "dinner" && p.at < Turn*60: // midnight, or 1
			case p.meal != "" && !(p.meal == "lunch" && p.at >= 11*60):
				p.at = noon
			case p.meal == "" && (p.day < 0 && p.at < 7*60 || p.day == 0 && (late(noon%(24*60)) <= late(minute)+15 || p.at < Turn*60 && late(p.at) > late(minute)+15)):
				p.at = noon
			}
			p.at %= 24 * 60
		}
		e := Entry{Meal: p.meal, Items: p.items}
		if e.Meal == "" {
			if p.at >= 0 {
				e.Meal = MealAt(p.at)
			} else {
				e.Meal = MealAt(minute)
			}
		}
		switch {
		case p.at >= 0:
			e.At = time.Date(2000, 1, 1, p.at/60, p.at%60, 0, 0, time.UTC).Format("15:04")
		case p.day == 0 && MealAt(minute) == e.Meal:
			e.At = now.Format("15:04")
		}
		e.Day = now.Add(-Turn*time.Hour).AddDate(0, 0, p.day).Format(time.DateOnly)
		milkOnce(t, &e)
		// the same meal said in two halves is one meal
		if n := len(m.Entries); n > 0 && m.Entries[n-1].Meal == e.Meal && m.Entries[n-1].At == e.At && m.Entries[n-1].Day == e.Day {
			m.Entries[n-1].Items = append(m.Entries[n-1].Items, e.Items...)
			continue
		}
		m.Entries = append(m.Entries, e)
	}
	return
}

// milkOnce: a bowl of oats counts with its milk, but not when the milk is mentioned as well.
func milkOnce(t *food.Table, e *Entry) {
	milk := false
	for _, i := range e.Items {
		milk = milk || i.Food != nil && (i.Food.ID == "milk" || i.Food.ID == "full-cream-milk" || i.Food.ID == "skim-milk")
	}
	for k := range e.Items {
		if i := &e.Items[k]; milk && i.Food != nil && i.Food.ID == "oats" && i.Unit != "g" {
			if w := t.Get("oats-water"); w != nil {
				i.Food = w
			}
		}
	}
}
