package food

import (
	"slices"
	"strings"
)

// brands are names that say: what follows is one packaged product, not several foods. Only names that mean nothing else in a message about food.
// A brand that is missing here is still found on labels when its name is no ordinary word.
var brands = func() (out [][]string) {
	for _, b := range strings.Split(`amul, britannia, parle, haldiram, haldirams, bikaji, bikano, bikanervala, balaji, gopal, nestle, cadbury, mother dairy, milky mist, nandini, akshayakalpa, country delight, heritage, epigamia, sofit, so good, raw pressery,
 mtr, gits, itc, sunfeast, bingo, too yumm, too yum, tooyumm, yoga bar, yogabar, whole truth, ritebite, rite bite, max protein, muscleblaze, optimum nutrition, myprotein, the health factory, health factory, super you, superyou, true elements, slurrp farm, happilo, farmley, open secret, eat better,
 paper boat, tropicana, b natural, minute maid, sleepy owl, blue tokai, rage coffee, nescafe, starbucks, red bull, hershey, hersheys, kelloggs, kellogg, quaker, saffola, bagrrys, soulfull, tata soulfull, pintola, myfitness, my fitness, alpino, disano, veeba, kissan, knorr, chings, wai wai, top ramen, yippee, nissin,
 patanjali, dabur, tata sampann, licious, mccain, sumeru, id fresh, fresho, lays, kurkure, pringles, doritos, act ii, uncle chips, wingreens, mcvities, unibic, dukes, priyagold, winkies, english oven, harvest gold, modern bread, bonn, havmor, kwality walls, baskin robbins, naturals, vadilal, noto, get a way, brooklyn creamery, hocco, go zero`, ",") {
		out = append(out, strings.Fields(b))
	}
	slices.SortFunc(out, func(a, b []string) int { return len(b) - len(a) })
	return
}()

// Brand tells how many of these words are the name of a brand they begin with, or 0.
func Brand(w []string) int {
	for _, b := range brands { // the longest first
		if len(w) >= len(b) && slices.Equal(w[:len(b)], b) {
			return len(b)
		}
	}
	return 0
}

// Common says whether a word belongs to the name of some dish or ordinary food, so that it cannot tell one brand from another.
func (t *Table) Common(word string) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.ordinary[Fold(word)]
}
