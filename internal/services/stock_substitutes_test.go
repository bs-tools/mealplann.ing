package services_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	foodsv1 "github.com/bs-tools/mealplann.ing/internal/gen/foods/v1"
	pantryv1 "github.com/bs-tools/mealplann.ing/internal/gen/pantry/v1"
	shoppingv1 "github.com/bs-tools/mealplann.ing/internal/gen/shopping/v1"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// TestStockSubstitutes checks the foods counting toward another's stock
// level: that they must be the household's other foods, with the level
// set; that they're kept; and that the shopping list counts them, so two
// blocks of firm tofu meet a stock level of two blocks of extra-firm.
func TestStockSubstitutes(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := context.Background()
	block := func(f *foodsv1.Food) { f.SetPackageGrams(454) }
	firm := customFood(t, e, "Tofu, firm", 144, 15, 3, 1, 9, block)
	extraFirm := customFood(t, e, "Tofu, extra-firm", 150, 16, 3, 1, 9, func(f *foodsv1.Food) {
		block(f)
		f.SetKeepInStockAmount(2)
		f.SetKeepInStockUnit(foodsv1.AmountUnit_AMOUNT_UNIT_PACKAGES)
		f.SetStockSubstituteIds([]string{firm.GetId()})
	})
	if got := extraFirm.GetStockSubstituteIds(); !slices.Equal(got, []string{firm.GetId()}) {
		t.Errorf("got stock substitutes %v, want the firm tofu", got)
	}

	update := func(substitutes []string, paths ...string) error {
		t.Helper()
		_, err := e.foods.UpdateFood(ctx, foodsv1.UpdateFoodRequest_builder{
			Food:       foodsv1.Food_builder{Id: extraFirm.GetId(), StockSubstituteIds: substitutes}.Build(),
			UpdateMask: &fieldmaskpb.FieldMask{Paths: append([]string{"stock_substitute_ids"}, paths...)},
		}.Build())
		return err
	}
	for name, substitutes := range map[string][]string{
		"itself":    {extraFirm.GetId()},
		"unknown":   {"0b6f3c47-6c9c-4d7e-9a3e-1f2d3c4b5a69"},
		"twice":     {firm.GetId(), firm.GetId()},
		"not an ID": {"firm"},
	} {
		if err := update(substitutes); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: got %v, want invalid argument", name, err)
		}
	}
	// Without a stock level, there's nothing for them to count toward.
	_, err := e.foods.CreateFood(ctx, foodsv1.CreateFoodRequest_builder{Food: foodsv1.Food_builder{
		Name: "Tofu, silken", StockSubstituteIds: []string{firm.GetId()},
	}.Build()}.Build())
	wantCode(t, err, connect.CodeInvalidArgument)

	// With two blocks of firm in the pantry, no extra-firm is bought.
	addToPantry(t, e, pantryv1.AddToPantryRequest_builder{FoodId: firm.GetId(), Amount: 908, Unit: grams}.Build())
	today := time.Now().UTC().Format(time.DateOnly)
	created, err := e.shopping.CreateShoppingList(ctx, shoppingv1.CreateShoppingListRequest_builder{StartDate: today}.Build())
	if err != nil {
		t.Fatalf("CreateShoppingList: %v", err)
	}
	if got := shoppingLines(created.GetList()); len(got) != 0 {
		t.Errorf("got %v, want nothing to buy, as the firm tofu counts toward the extra-firm", got)
	}
	// Without the substitute, two blocks of extra-firm are bought.
	if err := update(nil); err != nil {
		t.Fatalf("UpdateFood: %v", err)
	}
	regenerated, err := e.shopping.RegenerateShoppingList(ctx, shoppingv1.RegenerateShoppingListRequest_builder{Id: created.GetList().GetId()}.Build())
	if err != nil {
		t.Fatalf("RegenerateShoppingList: %v", err)
	}
	if got := shoppingLines(regenerated.GetList()); !slices.Equal(got, []string{" · Tofu, extra-firm · 2 × 454 g"}) {
		t.Errorf("got %v, want 2 blocks of extra-firm", got)
	}
}
