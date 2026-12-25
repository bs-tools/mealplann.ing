import FoodPicker from "@components/foods/food-picker";
import { useQuery } from "@connectrpc/connect-query";
import { XMarkIcon } from "@heroicons/react/24/outline";
import { getFood } from "gen/foods/v1/foods-FoodService_connectquery";
import React from "react";

// MAX_SUBSTITUTES is the most foods the server lets count toward one.
const MAX_SUBSTITUTES = 5;

interface SubstituteChipProps {
  id: string;
  onRemove: () => void;
}

/**
 * SubstituteChip is a food counting toward another's stock level, named
 * by reading it, which the foods list has already, with a button to
 * remove it.
 */
const SubstituteChip: React.FC<SubstituteChipProps> = ({ id, onRemove }) => {
  const food = useQuery(getFood, { id });
  const name = food.data?.food?.name ?? "…";
  return (
    <li className="flex items-center gap-1 rounded-full border border-line bg-white py-1 pr-1 pl-3 text-sm text-ink-soft">
      <span className="truncate">{name}</span>
      <button
        type="button"
        className="rounded-full p-1 text-muted hover:bg-ground-dark hover:text-ink-soft"
        aria-label={`Stop counting ${name}`}
        onClick={onRemove}
      >
        <XMarkIcon className="size-4" aria-hidden="true" />
      </button>
    </li>
  );
};

interface StockSubstitutesProps {
  // The food whose stock level they count toward, which can't be one.
  foodId: string;
  // The IDs of the foods counting toward it.
  value: string[];
  onChange: (ids: string[]) => void;
}

/**
 * StockSubstitutes picks the foods that count toward a food's stock level,
 * as they're used interchangeably with it, like firm tofu for extra-firm:
 * any mix of them in the pantry meets it.
 */
const StockSubstitutes: React.FC<StockSubstitutesProps> = ({
  foodId,
  value,
  onChange,
}) => (
  <div className="flex flex-col gap-2">
    <span className="text-sm font-medium text-ink-soft">Also counts</span>
    {value.length > 0 && (
      <ul className="flex flex-wrap gap-2">
        {value.map((id) => (
          <SubstituteChip
            key={id}
            id={id}
            onRemove={() => {
              onChange(value.filter((other) => other !== id));
            }}
          />
        ))}
      </ul>
    )}
    {value.length < MAX_SUBSTITUTES && (
      <FoodPicker
        label="Add a food that counts toward it"
        value={null}
        onChange={(picked) => {
          if (picked.id !== foodId && !value.includes(picked.id)) {
            onChange([...value, picked.id]);
          }
        }}
      />
    )}
    <p className="text-xs text-muted">
      Foods you use instead of this one, like firm tofu for extra-firm: any mix
      of them in the pantry counts toward it, and what&apos;s short is bought of
      this food.
    </p>
  </div>
);

export default StockSubstitutes;
