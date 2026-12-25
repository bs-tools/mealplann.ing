package shopping

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/bs-tools/mealplann.ing/internal/foods"
	"github.com/bs-tools/mealplann.ing/internal/nutrition"
	"github.com/bs-tools/mealplann.ing/internal/pantry"
	"github.com/bs-tools/mealplann.ing/internal/plans"
	"github.com/bs-tools/mealplann.ing/internal/recipes"
	"github.com/jackc/pgx/v5/pgtype"
)

func date(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func id(b byte) pgtype.UUID {
	return pgtype.UUID{Bytes: [16]byte{b}, Valid: true}
}

// The foods of the tests.
var (
	chickpeas = &foods.Food{ID: id(1), Name: "Chickpeas, canned", PackageGrams: 400, ShelfLifeDays: 730, StoreSection: foods.StoreSectionCanned}
	onions    = &foods.Food{ID: id(2), Name: "Onions", GramsPerPiece: 150, ShelfLifeDays: 30, StoreSection: foods.StoreSectionProduce}
	spinach   = &foods.Food{ID: id(3), Name: "Spinach", ShelfLifeDays: 4, StoreSection: foods.StoreSectionProduce, PreferredStoreID: id(90)}
	soyMilk   = &foods.Food{ID: id(4), Name: "Soy milk", GramsPerMilliliter: 1.03, ShelfLifeDays: 60, StoreSection: foods.StoreSectionDrinks}
	salt      = &foods.Food{ID: id(5), Name: "Salt", AlwaysInStock: true}
	garlic    = &foods.Food{ID: id(6), Name: "Garlic", StoreSection: foods.StoreSectionProduce}
	cartons   = &foods.Food{ID: id(7), Name: "Oat milk", GramsPerMilliliter: 1, PackageGrams: 1000}
	allFoods  = map[pgtype.UUID]*foods.Food{
		chickpeas.ID: chickpeas, onions.ID: onions, spinach.ID: spinach, soyMilk.ID: soyMilk, salt.ID: salt, garlic.ID: garlic, cartons.ID: cartons,
	}
)

func TestNeedsOf(t *testing.T) {
	t.Parallel()
	// A curry of 4 servings, cooked for 2 on Monday and 6 on Wednesday, the
	// latter already done; a portion of spinach; and a staple of a recipe
	// of 2 servings, every day, skipped on Tuesday.
	curry := &recipes.Recipe{ID: id(50), Name: "Curry", Servings: 4, Ingredients: []*recipes.Ingredient{
		{FoodID: chickpeas.ID, Amount: 800, Unit: nutrition.Grams},
		{FoodID: onions.ID, Amount: 2, Unit: nutrition.Pieces},
		{FoodID: spinach.ID, Amount: 50, Unit: nutrition.Grams, Optional: true},
	}}
	oats := &recipes.Recipe{ID: id(51), Name: "Oats", Servings: 2, Ingredients: []*recipes.Ingredient{
		{FoodID: soyMilk.ID, Amount: 400, Unit: nutrition.Milliliters},
	}}
	plan := &plans.Plan{
		From: date("2026-11-02"),
		To:   date("2026-11-03"),
		Cooks: []*plans.Cook{
			{RecipeID: curry.ID, Date: date("2026-11-02"), Servings: 2},
			{RecipeID: curry.ID, Date: date("2026-11-03"), Servings: 6, Done: true},
		},
		Portions: []*plans.Portion{
			{FoodID: spinach.ID, Date: date("2026-11-03"), Amount: 80, Unit: nutrition.Grams},
			// A share of a cook is bought for with the cook.
			{CookID: id(60), CookRecipeID: curry.ID, Date: date("2026-11-03"), Servings: 1},
		},
		Staples: []*plans.Staple{
			{RecipeID: oats.ID, Servings: 1, SkippedDates: []time.Time{date("2026-11-03")}},
		},
	}
	got := NeedsOf(plan, map[pgtype.UUID]*recipes.Recipe{curry.ID: curry, oats.ID: oats})
	curryRef, oatsRef := RecipeRef{ID: curry.ID, Name: "Curry"}, RecipeRef{ID: oats.ID, Name: "Oats"}
	want := []Need{
		{FoodID: chickpeas.ID, Date: date("2026-11-02"), Amount: 400, Unit: nutrition.Grams, Recipe: curryRef},
		{FoodID: onions.ID, Date: date("2026-11-02"), Amount: 1, Unit: nutrition.Pieces, Recipe: curryRef},
		{FoodID: soyMilk.ID, Date: date("2026-11-02"), Amount: 200, Unit: nutrition.Milliliters, Recipe: oatsRef},
		{FoodID: spinach.ID, Date: date("2026-11-03"), Amount: 80, Unit: nutrition.Grams},
	}
	// Needs hold their alternatives, so they aren't comparable.
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestGenerate(t *testing.T) {
	t.Parallel()
	shop := date("2026-11-07")
	type item struct {
		food                      pgtype.UUID
		amount                    string
		grams, needed, fromPantry float64
		packages                  int32
		neededBy                  string
		topUp                     bool
		warns                     bool
	}
	tests := map[string]struct {
		needs []Need
		lots  []*pantry.Item
		want  []item
	}{
		"rounded up to whole packs": {
			needs: []Need{
				{FoodID: chickpeas.ID, Date: date("2026-11-07"), Amount: 300, Unit: nutrition.Grams},
				{FoodID: chickpeas.ID, Date: date("2026-11-09"), Amount: 250, Unit: nutrition.Grams},
			},
			want: []item{{food: chickpeas.ID, amount: "2 × 400 g", grams: 800, needed: 550, packages: 2, neededBy: "2026-11-07"}},
		},
		"pieces kept for display": {
			needs: []Need{
				{FoodID: onions.ID, Date: date("2026-11-07"), Amount: 1.5, Unit: nutrition.Pieces},
				{FoodID: onions.ID, Date: date("2026-11-08"), Amount: 100, Unit: nutrition.Grams},
			},
			want: []item{{food: onions.ID, amount: "3 pieces (~450 g)", grams: 450, needed: 325, neededBy: "2026-11-07"}},
		},
		"milliliters kept for display": {
			needs: []Need{{FoodID: soyMilk.ID, Date: date("2026-11-07"), Amount: 1250, Unit: nutrition.Milliliters}},
			want:  []item{{food: soyMilk.ID, amount: "1.25 l", grams: 1288, needed: 1287.5, neededBy: "2026-11-07"}},
		},
		"packs in milliliters": {
			needs: []Need{{FoodID: cartons.ID, Date: date("2026-11-07"), Amount: 1500, Unit: nutrition.Milliliters}},
			want:  []item{{food: cartons.ID, amount: "2 × 1 l", grams: 2000, needed: 1500, packages: 2, neededBy: "2026-11-07"}},
		},
		"pantry subtracted, usable lots only, soonest first": {
			needs: []Need{
				{FoodID: chickpeas.ID, Date: date("2026-11-08"), Amount: 400, Unit: nutrition.Grams},
				{FoodID: chickpeas.ID, Date: date("2026-11-12"), Amount: 400, Unit: nutrition.Grams},
			},
			lots: []*pantry.Item{
				// Expires before it's needed on the 12th, so only covers the
				// 8th.
				{FoodID: chickpeas.ID, Grams: 300, ExpiryDate: date("2026-11-10")},
				{FoodID: chickpeas.ID, Grams: 200},
			},
			// 300 g of the first lot and 100 g of the second go on the 8th,
			// and the 100 g left of the second on the 12th.
			want: []item{{food: chickpeas.ID, amount: "1 × 400 g", grams: 400, needed: 300, fromPantry: 500, packages: 1, neededBy: "2026-11-12"}},
		},
		"covered by the pantry": {
			needs: []Need{{FoodID: onions.ID, Date: date("2026-11-08"), Amount: 2, Unit: nutrition.Pieces}},
			lots:  []*pantry.Item{{FoodID: onions.ID, Grams: 299.8}},
		},
		"always in stock left out": {
			needs: []Need{{FoodID: salt.ID, Date: date("2026-11-08"), Amount: 5, Unit: nutrition.Grams}},
		},
		"what won't keep is topped up later": {
			needs: []Need{
				{FoodID: spinach.ID, Date: date("2026-11-08"), Amount: 100, Unit: nutrition.Grams},
				{FoodID: spinach.ID, Date: date("2026-11-11"), Amount: 50, Unit: nutrition.Grams},
				{FoodID: spinach.ID, Date: date("2026-11-12"), Amount: 120.2, Unit: nutrition.Grams},
				{FoodID: spinach.ID, Date: date("2026-11-13"), Amount: 80, Unit: nutrition.Grams},
			},
			want: []item{
				{food: spinach.ID, amount: "150 g", grams: 150, needed: 150, neededBy: "2026-11-08"},
				{food: spinach.ID, amount: "201 g", grams: 201, needed: 200.2, neededBy: "2026-11-12", topUp: true, warns: true},
			},
		},
		"unweighed amounts": {
			needs: []Need{
				{FoodID: garlic.ID, Date: date("2026-11-08"), Amount: 3, Unit: nutrition.Pieces},
				{FoodID: garlic.ID, Date: date("2026-11-09"), Amount: 20, Unit: nutrition.Grams},
			},
			want: []item{{food: garlic.ID, amount: "20 g + 3 pieces", grams: 20, needed: 20, neededBy: "2026-11-08", warns: true}},
		},
		"foods unknown left out": {
			needs: []Need{{FoodID: id(99), Date: date("2026-11-08"), Amount: 5, Unit: nutrition.Grams}},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var got []item
			for _, it := range Generate(&Input{ShopDate: shop, Needs: tt.needs, Foods: allFoods, Lots: tt.lots}) {
				got = append(got, item{
					food:       it.FoodID,
					amount:     it.AmountText,
					grams:      it.Grams,
					needed:     it.NeededGrams,
					fromPantry: it.PantryGrams,
					packages:   it.Packages,
					neededBy:   it.NeededBy.Format(time.DateOnly),
					topUp:      it.TopUp,
					warns:      it.Warning != "",
				})
				f := allFoods[it.FoodID]
				if it.Name != f.Name || it.StoreSection != f.StoreSection || it.StoreID != f.PreferredStoreID {
					t.Errorf("got %v, want the name, section and store of %v", it, f)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %+v,\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestGenerateTopUpWarning(t *testing.T) {
	t.Parallel()
	items := Generate(&Input{
		ShopDate: date("2026-11-07"),
		Needs:    []Need{{FoodID: spinach.ID, Date: date("2026-11-12"), Amount: 100, Unit: nutrition.Grams}},
		Foods:    allFoods,
	})
	want := "Won't keep until Thu, Nov 12, as it keeps 4 days: buy it fresh closer to then, or move the meal earlier."
	if len(items) != 1 || items[0].Warning != want {
		t.Errorf("got %v, want one item warning %q", items, want)
	}
}

func TestSortItems(t *testing.T) {
	t.Parallel()
	main, bulk := &Store{ID: id(80), Name: "Supermarket"}, &Store{ID: id(81), Name: "Bulk store"}
	stores := []*Store{main, bulk}
	items := []*Item{
		{Name: "Dish soap", StoreSection: foods.StoreSectionOther},
		{Name: "Lentils", StoreSection: foods.StoreSectionDryGoods, StoreID: bulk.ID},
		{Name: "spinach", StoreSection: foods.StoreSectionProduce, TopUp: true},
		{Name: "Mystery", StoreSection: foods.StoreSectionUnspecified},
		{Name: "Spinach", StoreSection: foods.StoreSectionProduce},
		{Name: "Apples", StoreSection: foods.StoreSectionProduce, StoreID: main.ID},
		{Name: "Tofu", StoreSection: foods.StoreSectionChilled, StoreID: id(99)},
	}
	SortItems(items, stores)
	var got []string
	for _, it := range items {
		name := it.Name
		if it.TopUp {
			name += " (top-up)"
		}
		got = append(got, name)
	}
	want := []string{"Apples", "Spinach", "spinach (top-up)", "Tofu", "Dish soap", "Mystery", "Lentils"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestKeepChecks(t *testing.T) {
	t.Parallel()
	checkTime := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	old := []*Item{
		{ID: id(10), FoodID: chickpeas.ID, Checked: true, CheckedBy: id(70), CheckTime: checkTime, Note: "the organic ones"},
		{ID: id(11), FoodID: spinach.ID},
		{ID: id(12), FoodID: spinach.ID, TopUp: true, Checked: true, CheckedBy: id(70), CheckTime: checkTime},
		{ID: id(13), FoodID: onions.ID, Checked: true, CheckedBy: id(70), CheckTime: checkTime},
		{ID: id(14), FoodID: garlic.ID, Manual: true, Checked: true},
	}
	generated := []*Item{
		{FoodID: chickpeas.ID},
		{FoodID: spinach.ID, TopUp: true},
		{FoodID: spinach.ID},
		// Onions are topped up now; they keep the check of the onions bought
		// before.
		{FoodID: onions.ID, TopUp: true},
		// Garlic was only added by hand before.
		{FoodID: garlic.ID},
		{FoodID: soyMilk.ID},
	}
	KeepChecks(old, generated)
	type kept struct {
		id      pgtype.UUID
		checked bool
		note    string
	}
	var got []kept
	for _, it := range generated {
		got = append(got, kept{it.ID, it.Checked, it.Note})
	}
	want := []kept{
		{id(10), true, "the organic ones"},
		{id(12), true, ""},
		{id(11), false, ""},
		{id(13), true, ""},
		{},
		{},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if generated[0].CheckedBy != id(70) || !generated[0].CheckTime.Equal(checkTime) {
		t.Errorf("got %v, want who checked it and when", generated[0])
	}
}

func TestPantryGrams(t *testing.T) {
	t.Parallel()
	// The pantry covers all of the onions, which have no item, part of the
	// chickpeas, and none of the spinach, gone off by Wednesday. Salt is
	// always in stock.
	got := PantryGrams(&Input{
		ShopDate: date("2026-11-02"),
		Needs: []Need{
			{FoodID: onions.ID, Date: date("2026-11-02"), Amount: 1, Unit: nutrition.Pieces},
			{FoodID: chickpeas.ID, Date: date("2026-11-02"), Amount: 600, Unit: nutrition.Grams},
			{FoodID: spinach.ID, Date: date("2026-11-04"), Amount: 100, Unit: nutrition.Grams},
			{FoodID: salt.ID, Date: date("2026-11-02"), Amount: 5, Unit: nutrition.Grams},
		},
		Foods: allFoods,
		Lots: []*pantry.Item{
			{FoodID: onions.ID, Grams: 300},
			{FoodID: chickpeas.ID, Grams: 400},
			{FoodID: spinach.ID, Grams: 200, ExpiryDate: date("2026-11-03")},
			{FoodID: salt.ID, Grams: 500},
		},
	})
	want := map[pgtype.UUID]float64{onions.ID: 150, chickpeas.ID: 400, spinach.ID: 0}
	if len(got) != len(want) {
		t.Errorf("got %v, want %v", got, want)
	}
	for id, grams := range want {
		if got[id] != grams {
			t.Errorf("got %v, want %v", got, want)
		}
	}
}

// TestGenerateRestock checks that a food kept in stock is bought once the
// pantry, less what's planned, has less than its amount, rounded up to
// whole packs, and not otherwise; that the pantry covers the plan first;
// and that it's bought whether or not it keeps.
func TestGenerateRestock(t *testing.T) {
	t.Parallel()
	shop := date("2026-11-07")
	// Peanut butter in 1 kg jars, keeping 30 days, with a jar kept in stock.
	peanutButter := &foods.Food{
		ID: id(20), Name: "Peanut butter", PackageGrams: 1000, ShelfLifeDays: 30,
		KeepInStockAmount: 1, KeepInStockUnit: nutrition.Packages,
	}
	byID := map[pgtype.UUID]*foods.Food{peanutButter.ID: peanutButter}
	lot := func(grams float64) []*pantry.Item {
		return []*pantry.Item{{FoodID: peanutButter.ID, Grams: grams}}
	}
	planned := Need{FoodID: peanutButter.ID, Date: date("2026-12-20"), Amount: 100, Unit: nutrition.Grams}
	tests := map[string]struct {
		needs    []Need
		lots     []*pantry.Item
		packages int32
		restock  bool
	}{
		"low: a jar to get back to one": {
			lots: lot(300), packages: 1, restock: true,
		},
		"enough: nothing": {
			lots: lot(1000),
		},
		"enough but for the plan, which comes first": {
			needs: []Need{planned}, lots: lot(1000), packages: 1, restock: true,
		},
		"none: a jar": {
			packages: 1, restock: true,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			needs := append(slices.Clone(tt.needs), RestockNeeds([]*foods.Food{peanutButter}, shop)...)
			items := Generate(&Input{ShopDate: shop, Needs: needs, Foods: byID, Lots: tt.lots})
			if tt.packages == 0 {
				if len(items) != 0 {
					t.Errorf("got %+v, want nothing to buy", items)
				}
				return
			}
			if len(items) != 1 {
				t.Fatalf("got %+v, want one item", items)
			}
			it := items[0]
			if it.Packages != tt.packages || it.Restock != tt.restock || it.TopUp || !it.NeededBy.Equal(shop) {
				t.Errorf("got %d packs, restock %v, top up %v, needed by %v; want %d packs, restock %v, not a top up, needed by the shop",
					it.Packages, it.Restock, it.TopUp, it.NeededBy, tt.packages, tt.restock)
			}
		})
	}
}

// TestGenerateSplitsAlternatives checks that a need no one food covers is
// split between what's left of its alternatives, like ham and turkey slices
// for a sandwich of bologna, so nothing is bought while together they're
// enough; that one alternative covering it is used alone; and that what they
// don't cover is bought of the ingredient's own food.
func TestGenerateSplitsAlternatives(t *testing.T) {
	t.Parallel()
	bologna := &foods.Food{ID: id(10), Name: "Veggie bologna"}
	ham := &foods.Food{ID: id(11), Name: "Veggie ham"}
	turkey := &foods.Food{ID: id(12), Name: "Veggie turkey"}
	byID := map[pgtype.UUID]*foods.Food{bologna.ID: bologna, ham.ID: ham, turkey.ID: turkey}
	sandwich := RecipeRef{ID: id(20), Name: "Deli sandwich"}
	need := func(day string, grams float64) Need {
		return Need{
			FoodID: bologna.ID, Date: date(day), Amount: grams, Unit: nutrition.Grams, Recipe: sandwich,
			Alternatives: []recipes.Alternative{{FoodID: ham.ID}, {FoodID: turkey.ID}},
		}
	}
	lots := []*pantry.Item{{FoodID: ham.ID, Grams: 200}, {FoodID: turkey.ID, Grams: 312}}
	// Four cooks of 110 g: ham, turkey, turkey, then the last 90 g of ham
	// with 20 g of turkey. Nothing's bought.
	got := Generate(&Input{
		ShopDate: date("2026-12-08"),
		Needs:    []Need{need("2026-12-08", 110), need("2026-12-09", 110), need("2026-12-10", 110), need("2026-12-11", 110)},
		Foods:    byID, Lots: lots,
	})
	if len(got) != 0 {
		t.Errorf("got %v, want nothing to buy, as the ham and turkey cover the bologna together", got)
	}
	// A fifth cook leaves 38 g short of both, so that much bologna is
	// bought, for the sandwich.
	got = Generate(&Input{
		ShopDate: date("2026-12-08"),
		Needs: []Need{
			need("2026-12-08", 110), need("2026-12-09", 110), need("2026-12-10", 110), need("2026-12-11", 110),
			need("2026-12-12", 110),
		},
		Foods: byID, Lots: lots,
	})
	if len(got) != 1 || got[0].FoodID != bologna.ID || got[0].NeededGrams != 38 || !slices.Equal(got[0].Recipes, []RecipeRef{sandwich}) {
		t.Errorf("got %+v, want 38 g of bologna for the sandwich", got)
	}
}

// TestGenerateAlternativesSkipExpiredLots checks that an expired lot of a
// need's own food doesn't keep an alternative in date from covering it, so
// the alternative is used rather than the food bought, as when the expired
// lot isn't there.
func TestGenerateAlternativesSkipExpiredLots(t *testing.T) {
	t.Parallel()
	extraFirm := &foods.Food{ID: id(30), Name: "Tofu, extra-firm", PackageGrams: 454}
	firm := &foods.Food{ID: id(31), Name: "Tofu, firm"}
	byID := map[pgtype.UUID]*foods.Food{extraFirm.ID: extraFirm, firm.ID: firm}
	stirFry := RecipeRef{ID: id(40), Name: "Tofu stir fry"}
	needs := []Need{{
		FoodID: extraFirm.ID, Date: date("2026-12-24"), Amount: 1, Unit: nutrition.Packages, Recipe: stirFry,
		Alternatives: []recipes.Alternative{{FoodID: firm.ID}},
	}}
	inDate := &pantry.Item{FoodID: firm.ID, Grams: 700, ExpiryDate: date("2027-01-21")}
	for name, lots := range map[string][]*pantry.Item{
		"with an expired lot": {{FoodID: extraFirm.ID, Grams: 454, ExpiryDate: date("2026-12-22")}, inDate},
		"without it":          {inDate},
	} {
		if got := Generate(&Input{ShopDate: date("2026-12-24"), Needs: needs, Foods: byID, Lots: lots}); len(got) != 0 {
			t.Errorf("%s: got %+v, want nothing to buy, as the firm tofu covers the extra-firm", name, got[0])
		}
	}
}

// TestGenerateRestockSubstitutes checks that the foods counting toward a
// food's stock level meet it in any mix with it, and that what they don't
// cover is bought of the food itself, rounded up to whole packs.
func TestGenerateRestockSubstitutes(t *testing.T) {
	t.Parallel()
	extraFirm := &foods.Food{
		ID: id(50), Name: "Tofu, extra-firm", PackageGrams: 454,
		KeepInStockAmount: 2, KeepInStockUnit: nutrition.Packages, StockSubstituteIDs: []pgtype.UUID{id(51)},
	}
	firm := &foods.Food{ID: id(51), Name: "Tofu, firm", PackageGrams: 454}
	byID := map[pgtype.UUID]*foods.Food{extraFirm.ID: extraFirm, firm.ID: firm}
	shop := date("2026-12-24")
	for _, tc := range []struct {
		name      string
		lots      []*pantry.Item
		wantBlock int32
	}{
		{"two blocks of firm", []*pantry.Item{{FoodID: firm.ID, Grams: 908}}, 0},
		{"one of each", []*pantry.Item{{FoodID: firm.ID, Grams: 454}, {FoodID: extraFirm.ID, Grams: 454}}, 0},
		{"one block of firm", []*pantry.Item{{FoodID: firm.ID, Grams: 454}}, 1},
		{"none", nil, 2},
		{"expired firm", []*pantry.Item{{FoodID: firm.ID, Grams: 908, ExpiryDate: date("2026-12-20")}}, 2},
	} {
		got := Generate(&Input{ShopDate: shop, Needs: RestockNeeds([]*foods.Food{extraFirm}, shop), Foods: byID, Lots: tc.lots})
		switch {
		case tc.wantBlock == 0 && len(got) != 0:
			t.Errorf("%s: got %+v, want nothing to buy", tc.name, got[0])
		case tc.wantBlock > 0 && (len(got) != 1 || got[0].FoodID != extraFirm.ID || got[0].Packages != tc.wantBlock || !got[0].Restock):
			t.Errorf("%s: got %+v, want %d blocks of extra-firm to restock", tc.name, got, tc.wantBlock)
		}
	}
}
