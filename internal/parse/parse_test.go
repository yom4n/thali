package parse

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"thali/internal/food"
)

var table = food.New()

// 2:45 on a Sunday afternoon
var now = time.Date(2026, 12, 27, 14, 45, 0, 0, time.UTC)

func say(m Message) string {
	var out []string
	for _, e := range m.Entries {
		head := e.Meal
		if e.At != "" && e.At != "14:45" {
			head += "@" + e.At
		}
		if e.Day != "2026-12-27" {
			head += " " + e.Day[5:]
		}
		var l []string
		for _, i := range e.Items {
			s := "?" + i.Raw
			if i.Food != nil {
				s = i.Food.ID
				if i.Score < Sure {
					s = "~" + s
				}
			}
			if i.Unit == "g" || i.Unit == "ml" {
				s += fmt.Sprintf(" %g%s", i.Qty, i.Unit)
			} else if i.Food != nil {
				s += fmt.Sprintf(" %g %s", i.Qty, i.Unit)
			}
			l = append(l, s)
		}
		out = append(out, head+": "+strings.Join(l, ", "))
	}
	return strings.Join(out, " | ")
}

func TestOrdinaryTexting(t *testing.T) {
	for text, want := range map[string]string{
		// how people write
		"2 roti dal and aloo gobi":                             "lunch: roti 2 piece, dal 1 katori, aloo-gobi 1 katori",
		"had 2 rotis, a bowl of dal n some rice":               "lunch: roti 2 piece, dal 1 bowl, rice 1 katori",
		"I ate rajma chawal":                                   "lunch: rajma 1 katori, rice 1 bowl",
		"3 chapati with bhindi and dahi":                       "lunch: roti 3 piece, bhindi 1 katori, curd 1 katori",
		"Lunch: 4 phulke, matar paneer, salad":                 "lunch: roti 4 piece, matar-paneer 1 katori, salad 1 plate",
		"chicken biryani half plate and coke":                  "lunch: chicken-biryani 0.5 plate, coke 1 glass",
		"half plate chole bhature":                             "lunch: chole 0.5 katori, bhatura 1 piece",
		"paneer butter masala with 2 butter naan":              "lunch: paneer-butter-masala 1 katori, butter-naan 2 piece",
		"100g paneer + 2 brown bread":                          "lunch: paneer 100g, brown-bread 2 slice",
		"200 gm chicken breast, 1 cup rice":                    "lunch: chicken-breast 200g, rice 1 cup",
		"ate 5 momos and a cold drink":                         "lunch: momos 5 piece, coke 1 glass",
		"maggi":                                                "lunch: maggi 1 packet",
		"2 samosa aur chai":                                    "lunch: samosa 2 piece, chai 1 cup",
		"mac n cheese":                                         "lunch: white-pasta 1 plate",
		"chai without sugar":                                   "lunch: chai-no-sugar 1 cup",
		"oats with milk and 1 banana":                          "lunch: oats 1 bowl, banana 1 piece",
		"50g oats with 200ml milk":                             "lunch: oats-dry 50g, milk 200ml",
		"1 scoop whey in water":                                "lunch: whey 1 scoop, water 1 glass",
		"10 almonds, 2 walnuts, 5 dates":                       "lunch: almonds 10 piece, walnuts 2 piece, dates 5 piece",
		"10 peanuts":                                           "lunch: peanuts 10 piece",
		"handful of peanuts":                                   "lunch: peanuts 1 handful",
		"2-3 rotis":                                            "lunch: roti 2.5 piece",
		"1/2 katori curd":                                      "lunch: curd 0.5 katori",
		"1.5 katori rajma":                                     "lunch: rajma 1.5 katori",
		"one and a half paratha":                               "lunch: paratha 1.5 piece",
		"3 egg omelette and 2 toast":                           "lunch: omelette 3 egg, bread 2 slice",
		"omelette with 3 eggs":                                 "lunch: omelette 3 egg",
		"2 omelette":                                           "lunch: omelette 2 piece",
		"2 egg":                                                "lunch: boiled-egg 2 piece",
		"small pizza":                                          "lunch: pizza 1 small",
		"2 slices of pizza":                                    "lunch: pizza 2 slice",
		"roti with ghee, butter chicken":                       "lunch: ghee-roti 1 piece, butter-chicken 1 katori",
		"dal with 1 spoon ghee":                                "lunch: dal 1 katori, ghee 1 spoon",
		"rice no dal":                                          "lunch: rice 1 katori",
		"2 roti 1 katori dal 1 plate rice":                     "lunch: roti 2 piece, dal 1 katori, rice 1 plate",
		"roti 2, dal 1 katori":                                 "lunch: roti 2 piece, dal 1 katori",
		"roti x3 sabzi x1":                                     "lunch: roti 3 piece, mix-veg 1 katori",
		"dahi 100g":                                            "lunch: curd 100g",
		"chicken curry (200g) and rice (150g)":                 "lunch: chicken-curry 200g, rice 150g",
		"lays packet":                                          "lunch: chips 1 packet",
		"2 pegs whisky":                                        "lunch: whisky 2 peg",
		"gol gappe 1 plate":                                    "lunch: golgappa 1 plate",
		"half an apple":                                        "lunch: apple 0.5 piece",
		"mom made palak paneer with 3 hot rotis, so good":      "lunch: palak-paneer 1 katori, roti 3 piece",
		"just had idli sambar":                                 "lunch: idli 2 piece, sambar 1 katori, coconut-chutney 1 tbsp",
		"egg bhurji with 2 pav😋":                               "lunch: egg-bhurji 1 katori, pav 2 piece",
		"3 bread butter":                                       "lunch: bread 3 slice, butter 3 tsp",
		"3 idli sambar":                                        "lunch: idli 3 piece, sambar 1 katori, coconut-chutney 1.5 tbsp",
		"2 plate chole bhature":                                "lunch: chole 2 katori, bhatura 4 piece",
		"300g rajma chawal":                                    "lunch: rajma 0.83 katori, rice 0.83 bowl",
		"oats with 2 scoops whey and milk":                     "lunch: oats-water 1 bowl, whey 2 scoop, milk 1 glass",
		"2 parathas with achar and a cup of chai":              "lunch: paratha 2 piece, pickle 1 tsp, chai 1 cup",
		"Ate 2 egg whites, 1 whole egg & 2 slices brown bread": "lunch: egg-white 2 piece, boiled-egg 1 piece, brown-bread 2 slice",
		"had a big bowl of maggi":                              "lunch: maggi 1 bowl",
		"1 protein shake after gym":                            "lunch: whey 1 scoop",
		"3 rotis\n1 bowl mix veg\n1 glass chaas":               "lunch: roti 3 piece, mix-veg 1 bowl, buttermilk 1 glass",
		// ordinary words are no food, however much they look like it: whole/chole, thing/sting, makes/makka
		"ate a whole packet of kurkure lol":                       "lunch: kurkure 1 packet",
		"lunch was rice, dal, and that mixed veg thing mom makes": "lunch: rice 1 katori, dal 1 katori, mix-veg 1 katori",
		"chole kulche from the stall outside office":              "lunch: chole 1 katori, kulcha 2 piece",
		"4 egg whites omelette":                                   "lunch: egg-white 4 piece",
		"kachumber salad and sauteed paneer 150g":                 "lunch: salad 1 plate, paneer 150g",
		"2 aloo parathas w/ dahi for bfast, then chai around 11":  "breakfast: aloo-paratha 2 piece, curd 1 katori | breakfast@11:00: chai 1 cup",
		"I skipped breakfast and had 4 rotis with sabzi in lunch": "lunch: roti 4 piece, mix-veg 1 katori",
		// Hinglish
		"do roti aur ek katori dal":                 "lunch: roti 2 piece, dal 1 katori",
		"dopahar me teen roti aur lauki ki sabzi":   "lunch: roti 3 piece, lauki 1 katori",
		"aaj lunch me dal chawal khaya":             "lunch: dal 1 katori, rice 1 katori",
		"nashte me 2 aloo ke parathe dahi ke saath": "breakfast: aloo-paratha 2 piece, curd 1 katori",
		"dhai roti":                              "lunch: roti 2.5 piece",
		"thoda sa chawal aur aadhi katori rajma": "lunch: rice 0.5 katori, rajma 0.5 katori",
		"chaar puri aloo ki sabzi":               "lunch: puri 4 piece, aloo 1 katori",
		"ek glass doodh":                         "lunch: milk 1 glass",
		"chai aur 4 biscuit":                     "lunch: chai 1 cup, parle-g 4 piece",
		// spelled as it comes
		"2 chappati and panner butter masala": "lunch: roti 2 piece, paneer-butter-masala 1 katori",
		"rajmaa chaval":                       "lunch: rajma 1 katori, rice 1 bowl",
		"biriyani":                            "lunch: chicken-biryani 1 plate",
		"1 bnana":                             "lunch: banana 1 piece",
		"ghobi paratha":                       "lunch: gobi-paratha 1 piece",
		"chiken curry with rise":              "lunch: chicken-curry 1 katori, rice 1 katori",
		// which meal, and when
		"for breakfast I had 2 eggs and toast":              "breakfast: boiled-egg 2 piece, bread 1 slice",
		"had poha for breakfast and 2 roti dal for lunch":   "breakfast: poha 1 plate | lunch: roti 2 piece, dal 1 katori",
		"breakfast 2 eggs, lunch rajma chawal, snacks chai": "breakfast: boiled-egg 2 piece | lunch: rajma 1 katori, rice 1 bowl | snacks: chai 1 cup",
		"poha at 9am":                                             "breakfast@09:00: poha 1 plate",
		"2 roti sabzi at 1:30":                                    "lunch@13:30: roti 2 piece, mix-veg 1 katori",
		"at 1 pm dal chawal":                                      "lunch@13:00: dal 1 katori, rice 1 katori",
		"dal chawal 2 baje":                                       "lunch@14:00: dal 1 katori, rice 1 katori",
		"banana 30 min ago":                                       "lunch@14:15: banana 1 piece",
		"yesterday dinner 3 roti and dal makhani":                 "dinner 12-26: roti 3 piece, dal-makhani 1 katori",
		"last night I had pizza":                                  "dinner 12-26: pizza 1 slice",
		"kal raat ko khichdi khayi":                               "dinner 12-26: khichdi 1 bowl",
		"dinner: chicken tikka 6 pieces":                          "dinner: chicken-tikka 6 piece",
		"evening snack - bhel puri":                               "snacks: bhel-puri 1 plate",
		"morning chai with 2 rusk, lunch 3 roti gobi, 4pm coffee": "breakfast: chai 1 cup, rusk 2 piece | lunch: roti 3 piece, gobi 1 katori | snacks@16:00: coffee 1 cup",
		// not known: says so, and keeps the rest
		"2 roti and khow suey":    "lunch: roti 2 piece, ?khow suey",
		"spicy korean ramen bowl": "lunch: ?korean ramen",
		"skipped lunch":           "",
		"nothing":                 "",
		"hello":                   "lunch: ?hello",
		"":                        "",
	} {
		if got := say(Parse(table, text, now)); got != want {
			t.Errorf("%q\n  got  %s\n  want %s", text, got, want)
		}
	}
}

func TestAmounts(t *testing.T) {
	for text, want := range map[string]float64{
		"2 roti": 80, "1 katori dal": 150, "half plate chicken biryani": 220, "plate chicken biryani": 350, "1 kg watermelon": 1000, "large packet lays": 90, "2 large bananas": 105 * 2 * 1.35,
		"6 momos": 168, "1 plate momos": 170, "0.5 litre milk": 500, "3 egg omelette": 168, "thoda chawal": 75, "2 tbsp peanut butter": 32,
	} {
		m := Parse(table, text, now)
		if len(m.Entries) != 1 || len(m.Entries[0].Items) != 1 || math.Abs(m.Entries[0].Items[0].Grams-want) > 0.5 {
			t.Errorf("%q: %+v, want %g g", text, m.Entries, want)
		}
	}
}

func TestLateNightBelongsToTheDayBefore(t *testing.T) {
	late := time.Date(2026, 12, 28, 1, 20, 0, 0, time.UTC)
	m := Parse(table, "oats", late)
	if e := m.Entries[0]; e.Day != "2026-12-27" || e.Meal != "snacks" || e.At != "01:20" {
		t.Fatalf("%+v", e)
	}
	m = Parse(table, "3 roti for dinner", late)
	if e := m.Entries[0]; e.Day != "2026-12-27" || e.Meal != "dinner" {
		t.Fatalf("%+v", e)
	}
	// logged long after the meal: nobody knows when it was
	m = Parse(table, "poha for breakfast", now)
	if e := m.Entries[0]; e.At != "" {
		t.Fatalf("%+v", e)
	}
}

func TestWhatTheOwnerTeaches(t *testing.T) {
	own := food.New()
	own.Weigh("roti", "piece", 30)
	own.Call("office lunch", "khichdi")
	own.Call("sabzi", "bhindi")
	own.Learn(food.Food{ID: "mine-1", Name: "Mom's rajma", Aliases: []string{"rajma"}, Units: []food.Unit{{Name: "katori", Grams: 180}}})
	for text, want := range map[string]string{"office lunch": "lunch: khichdi 1 bowl", "sabzi": "lunch: bhindi 1 katori", "rajma": "lunch: mine-1 1 katori"} {
		if got := say(Parse(own, text, now)); got != want {
			t.Errorf("%q gave %s", text, got)
		}
	}
	if g := Parse(own, "2 roti", now).Entries[0].Items[0].Grams; g != 60 {
		t.Error("the roti weighs", g)
	}
	own.Forget("mine-1")
	if got := say(Parse(own, "rajma", now)); got != "lunch: rajma 1 katori" {
		t.Error(got)
	}
}

func FuzzNeverBreaks(f *testing.F) {
	for _, s := range []string{"2 roti", "at 25:99 pm", "½ ½ x x", "1/0 dal", "lunch lunch", "with with", "9999999999999999999999 roti", "- - -", "2.5.5 g g"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, e := range Parse(table, s, now).Entries {
			for _, i := range e.Items {
				if math.IsNaN(i.Grams) || math.IsInf(i.Grams, 0) || i.Grams < 0 || i.Grams > Most {
					t.Fatalf("%q: %g g", s, i.Grams)
				}
			}
		}
	})
}

// A brand and what follows it are one product, also when its words mean something else on their own.
func TestBrandsStayTogether(t *testing.T) {
	for text, want := range map[string]string{
		"1 packet too yumm chips":                 "too yumm chips|~chips 1 packet",
		"paper boat aam panna":                    "paper boat aam panna|~",
		"yoga bar protein muesli 1 bowl":          "yoga bar protein muesli|~muesli 1 bowl",
		"whole truth protein bar":                 "whole truth protein bar|~protein-bar 1 piece",
		"had 2 the whole truth protein bars":      "whole truth protein bars|~protein-bar 2 piece",
		"sleepy owl cold brew after gym":          "sleepy owl cold brew|~",
		"2 roti and epigamia strawberry yogurt":   "roti|roti 2 piece;epigamia strawberry yogurt|~",
		"raw pressery orange juice for breakfast": "raw pressery orange juice|~juice 1 glass",
		// these are known as they are
		"yoga bar":                 "yoga bar|protein-bar 1 piece",
		"epigamia":                 "epigamia|greek-yogurt 1 cup",
		"haldiram aloo bhujia":     "haldiram aloo bhujia|namkeen 1 katori",
		"2 toast with amul butter": "toast|bread 2 slice;amul butter|butter",
		"maggi masala noodles":     "maggi masala noodles|maggi 1 packet",
		"lays magic masala":        "lays magic masala|chips 1 packet",
	} {
		var got []string
		for _, e := range Parse(table, text, now).Entries {
			for _, i := range e.Items {
				one := Message{[]Entry{{Meal: "m", At: "14:45", Day: "2026-12-27", Items: []Item{i}}}}
				got = append(got, i.Raw+"|"+strings.TrimPrefix(say(one), "m: "))
			}
		}
		parts := strings.Split(want, ";")
		ok := len(parts) == len(got)
		for n := 0; ok && n < len(parts); n++ {
			ok = strings.HasPrefix(strings.Replace(got[n], "|?", "|~", 1), parts[n])
		}
		if !ok {
			t.Errorf("%s\n got %q\nwant %q", text, got, parts)
		}
	}
}

func TestWhatIsAskedOfALabel(t *testing.T) {
	for raw, want := range map[string]string{
		"too yumm chips": "too yumm chips", "the whole truth protein bar": "whole truth protein bar", "britannia good day": "britannia good day", "sleepy owl cold brew": "sleepy owl cold brew",
		"paper boat ka aam panna": "paper boat aam panna", "mummy ke haath ka khow suey": "haath khow suey",
	} {
		if got := strings.Join(Bare(raw), " "); got != want {
			t.Errorf("%s: %s, want %s", raw, got, want)
		}
	}
}

// With what the owner knows about it: each food, its amount, its energy and protein, and what is only said about a food nobody knows.
func filled(m Message) string {
	var out []string
	for _, e := range m.Entries {
		for _, i := range e.Items {
			if i.Food == nil {
				s := "?" + i.Raw
				for _, k := range []string{"kcal", "p", "c", "f", "fib"} {
					if v, ok := i.Claim[k]; ok {
						s += fmt.Sprintf(" %s=%g", k, math.Round(v))
					}
				}
				out = append(out, s)
				continue
			}
			s := i.Food.ID
			if i.Score < Sure {
				s = "~" + s
			}
			n := i.Per().Of(i.Grams)
			out = append(out, fmt.Sprintf("%s %g %s, %.0f kcal, %.0f g", s, i.Qty, i.Unit, n[food.Kcal], n[food.Protein]))
		}
	}
	return strings.Join(out, " | ")
}

func TestWhatTheOwnerSaysIsInIt(t *testing.T) {
	for text, want := range map[string]string{
		"yoga bar 20g protein":                       "protein-bar 1 piece, 260 kcal, 20 g",
		"1 yoga bar with 20g protein":                "protein-bar 1 piece, 260 kcal, 20 g",
		"yoga bar protein 20g":                       "protein-bar 1 piece, 260 kcal, 20 g",
		"yoga bar 20 protein":                        "protein-bar 1 piece, 260 kcal, 20 g",
		"20g protein yoga bar":                       "protein-bar 1 piece, 260 kcal, 20 g",
		"yoga bar, 20 grams of protien, 250 kcal":    "protein-bar 1 piece, 250 kcal, 20 g",
		"yoga bar (20g protein, 250 calories)":       "protein-bar 1 piece, 250 kcal, 20 g",
		"2 yoga bars 20g protein each":               "protein-bar 2 piece, 520 kcal, 40 g",
		"2 yoga bars 20g protein":                    "protein-bar 2 piece, 440 kcal, 20 g",
		"2 eggs 13g protein":                         "boiled-egg 2 piece, 145 kcal, 13 g",
		"paneer 100g 18g protein":                    "paneer 100 g, 304 kcal, 18 g",
		"bread 200 calories":                         "bread 1 slice, 200 kcal, 7 g",
		"1 roti and 20g protein yoga bar":            "roti 1 piece, 102 kcal, 4 g | protein-bar 1 piece, 260 kcal, 20 g",
		"yoga bar 20g protein and 1 roti":            "protein-bar 1 piece, 260 kcal, 20 g | roti 1 piece, 102 kcal, 4 g",
		"breakfast yoga bar 20g protein, lunch roti": "protein-bar 1 piece, 260 kcal, 20 g | roti 1 piece, 102 kcal, 4 g",
		"epigamia yogurt 15 g protein":               "~curd 1 katori, 131 kcal, 15 g",
		"burmese parcel 500 kcal 20g protein":        "?burmese kcal=500 p=20",
		"1 bar (21g protein, 200 kcal)":              "?bar kcal=200 p=21",
		"oats 40g protein 5g":                        "oats-dry 40 g, 151 kcal, 5 g",
		"curd 5g protein 3g fat 4g carbs":            "curd 1 katori, 63 kcal, 5 g",
		"roti sabzi 10g protein":                     "roti 2 piece, 201 kcal, 7 g | mix-veg 1 katori, 141 kcal, 3 g",
		// it says which kind, and that kind is not in the table
		"high protein oats 20g protein": "~oats 1 bowl, 307 kcal, 20 g",
		"2 slices protein bread":        "~bread 2 slice, 150 kcal, 5 g",
		// a banana cannot have so much. Something was left out, or it is another food
		"banana, 25g protein": "~banana 1 piece, 189 kcal, 25 g",
		// here protein is the food
		"1 scoop whey protein":       "whey 1 scoop, 116 kcal, 26 g",
		"protein 25g":                "whey 25 g, 88 kcal, 20 g",
		"25g protein powder":         "whey 25 g, 88 kcal, 20 g",
		"1 scoop protein":            "whey 1 scoop, 116 kcal, 26 g",
		"banana and 1 scoop protein": "banana 1 piece, 93 kcal, 1 g | whey 1 scoop, 116 kcal, 26 g",
		"1 protein bar":              "protein-bar 1 piece, 228 kcal, 12 g",
		"roti, 2 protein bars":       "roti 1 piece, 102 kcal, 4 g | protein-bar 2 piece, 456 kcal, 24 g",
		"30g protein bar":            "protein-bar 30 g, 114 kcal, 6 g",
		"roti and protein shake":     "roti 1 piece, 102 kcal, 4 g | whey 1 scoop, 116 kcal, 26 g",
		// more protein than there is food cannot be meant like that
		"boiled egg 90g protein": "~boiled-egg 1 piece, 72 kcal, 6 g",
	} {
		if got := filled(Parse(table, text, now)); got != want {
			t.Errorf("%q\n got %s\nwant %s", text, got, want)
		}
	}
}
