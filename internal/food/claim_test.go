package food

import (
	"math"
	"testing"
)

func per(kcal, p, c, f float64) (n Nutrients) {
	for i := range n {
		n[i] = math.NaN()
	}
	n[Kcal], n[Protein], n[Carbs], n[Fat] = kcal, p, c, f
	return
}

func TestAClaimChangesWhatWasSaidAndItsEnergy(t *testing.T) {
	n, g, ok := Claim{"p": 20}.On(per(380, 20, 40, 13), 60, false) // the table has 12 g in 60 g
	if !ok || g != 60 || math.Abs(n.Of(g)[Protein]-20) > 1e-9 || math.Abs(n.Of(g)[Kcal]-(228+4*8)) > 1e-9 || n[Carbs] != 40 {
		t.Fatal(n, g, ok)
	}
	if n, _, ok = (Claim{"p": 20, "kcal": 240}).On(per(380, 20, 40, 13), 60, false); !ok || math.Abs(n.Of(60)[Kcal]-240) > 1e-9 || math.Abs(n.Of(60)[Protein]-20) > 1e-9 {
		t.Fatal("the energy was said as well", n)
	}
}

func TestMoreOfOneLeavesLessRoomForTheOthers(t *testing.T) {
	n, _, ok := Claim{"p": 60}.On(per(380, 20, 50, 10), 100, false)
	if !ok || n[Protein] != 60 || math.Abs(n[Carbs]+n[Fat]-40) > 1e-9 {
		t.Fatal(n, ok)
	}
}

func TestMoreEnergyIsABiggerPortion(t *testing.T) {
	n, g, ok := Claim{"kcal": 200}.On(per(250, 10, 30, 10), 40, false) // 100 kcal by the table
	if !ok || g != 80 || n[Kcal] != 250 || n[Protein] != 10 {
		t.Fatal(n, g, ok)
	}
	n, g, ok = Claim{"kcal": 200}.On(per(250, 10, 30, 10), 40, true) // but 40 g stay 40 g when they were weighed
	if !ok || g != 40 || math.Abs(n.Of(g)[Kcal]-200) > 1e-9 || math.Abs(n.Of(g)[Protein]-8) > 1e-9 {
		t.Fatal(n, g, ok)
	}
}

func TestAnImpossibleClaimIsRefused(t *testing.T) {
	was := per(150, 13, 1, 10)
	if n, g, ok := (Claim{"p": 90}).On(was, 50, false); ok || g != 50 || n[Protein] != 13 {
		t.Fatal(n, g, ok)
	}
	if _, _, ok := (Claim{"kcal": 900}).On(was, 50, true); ok {
		t.Fatal("900 kcal in 50 g")
	}
}

func TestNoClaimChangesNothing(t *testing.T) {
	if n, g, ok := (Claim)(nil).On(per(150, 13, 1, 10), 50, false); !ok || g != 50 || n[Kcal] != 150 {
		t.Fatal(n, g, ok)
	}
}
