package food

import (
	"maps"
	"math"
	"strconv"
	"strings"
)

// Claim is what the owner says is in what they ate: "20g protein, 250 kcal". The keys are those of Keys, the amounts are for all of it.
type Claim map[string]float64

// Told are the values people know of a food, the energy first.
var told = []struct {
	key  string
	at   int
	unit string
}{{"kcal", Kcal, " kcal"}, {"p", Protein, " g protein"}, {"c", Carbs, " g carbs"}, {"f", Fat, " g fat"}, {"fib", Fibre, " g fibre"}}

func (c Claim) String() string {
	var out []string
	for _, x := range told {
		if v, ok := c[x.key]; ok {
			out = append(out, strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64)+x.unit)
		}
	}
	return strings.Join(out, ", ")
}

// Times is the claim for more or less of the same.
func (c Claim) Times(n float64) Claim {
	out := maps.Clone(c)
	for k := range out {
		out[k] *= n
	}
	return out
}

// On gives what is in 100 g of a food, and how much of it there was, when the claim is true. What was not said stays as the table has it.
// weighed means that the grams are certain. ok is false when the claim cannot be true for this food, and then nothing changes.
func (c Claim) On(per Nutrients, grams float64, weighed bool) (now Nutrients, much float64, ok bool) {
	if len(c) == 0 {
		return per, grams, true
	}
	if !(grams > 0) {
		return per, grams, false
	}
	now, much = per, grams
	if kcal, said := c["kcal"]; said {
		if have := now[Kcal] * much / 100; have > 0 {
			switch times := kcal / have; {
			case times == 0:
				now[Kcal] = 0
			case weighed || times >= 0.7 && times <= 1.3:
				now = now.Of(times * 100)
			default: // twice the energy is twice as much of it
				much *= times
			}
		} else {
			now[Kcal] = kcal * 100 / much
		}
	}
	energy := func(only bool) (kcal float64) {
		for _, x := range told[1:4] {
			if _, is := c[x.key]; (is || !only) && now[x.at] > 0 {
				kcal += now[x.at] * map[int]float64{Protein: 4, Carbs: 4, Fat: 9}[x.at]
			}
		}
		return
	}
	said, rest, was := 0., 0., energy(false)
	for _, x := range told[1:] {
		v, is := c[x.key]
		if is {
			now[x.at] = v * 100 / much
		}
		if x.at != Fibre && is {
			said += now[x.at]
		} else if x.at != Fibre && now[x.at] > 0 {
			rest += now[x.at]
		}
	}
	if said > 100 {
		return per, grams, false
	}
	if said+rest > 100 { // more of one means less of the others
		for _, x := range told[1:4] {
			if _, is := c[x.key]; !is {
				now[x.at] *= (100 - said) / rest
			}
		}
	}
	if _, is := c["kcal"]; !is { // 8 g more protein are 32 kcal more
		now[Kcal] = max(now[Kcal]+energy(false)-was, energy(true))
	}
	if now[Kcal] > 905 || energy(true) > now[Kcal]*1.25+15 {
		return per, grams, false
	}
	return now, much, true
}
