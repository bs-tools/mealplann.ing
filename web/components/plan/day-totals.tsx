import type { PersonDay } from "gen/plans/v1/plans_pb";
import type { NutrientKey } from "helpers/nutrients";
import React from "react";

interface Total {
  key: NutrientKey;
  // Field is the nutrient's name in the API, as incomplete_nutrients has it.
  field: string;
  label: string;
  unit: string;
}

// TOTALS are the energy and macronutrients summed up for the day.
const TOTALS: Total[] = [
  { field: "energy_kcal", key: "energyKcal", label: "Energy", unit: "kcal" },
  {
    field: "protein_grams",
    key: "proteinGrams",
    label: "Protein",
    unit: "g",
  },
  {
    field: "carbohydrate_grams",
    key: "carbohydrateGrams",
    label: "Carbs",
    unit: "g",
  },
  { field: "fat_grams", key: "fatGrams", label: "Fat", unit: "g" },
];

interface DayTotalsProps {
  // The people's days, in the order of the day's columns.
  days: PersonDay[];
}

/**
 * DayTotals sums up each person's planned day: energy, protein, carbs and
 * fat, a column per person, lined up with the day's columns below. A total
 * some foods lack the nutrient of is at least that much, so it says so.
 */
const DayTotals: React.FC<DayTotalsProps> = ({ days }) => {
  const columns = {
    gridTemplateColumns: `5.5rem repeat(${days.length}, minmax(0, 1fr))`,
  };
  return (
    <section
      aria-label="Today's energy and macronutrients"
      className="flex flex-col gap-1.5 rounded-2xl border border-line bg-white px-3 py-3"
    >
      {days.length > 1 && (
        <div
          className="grid gap-2 text-xs font-bold tracking-[0.08em] text-muted uppercase"
          style={columns}
        >
          <span />
          {days.map((day) => (
            <span key={day.personId} className="truncate">
              {day.personName}
            </span>
          ))}
        </div>
      )}
      {TOTALS.map((total) => (
        <div
          key={total.key}
          className="grid items-baseline gap-2"
          style={columns}
        >
          <span className="text-sm text-muted">{total.label}</span>
          {days.map((day) => {
            const value = day.nutrients?.[total.key];
            const partial = day.incompleteNutrients.includes(total.field);
            return (
              <span
                key={day.personId}
                className="text-base font-bold text-ink-soft tabular-nums"
                title={
                  partial
                    ? "At least this much: some foods lack this nutrient"
                    : undefined
                }
              >
                {value === undefined
                  ? "–"
                  : `${partial ? "≥ " : ""}${Math.round(value).toLocaleString()}`}
                {value !== undefined && (
                  <span className="ml-0.5 text-xs font-medium text-muted">
                    {total.unit === "kcal" ? " kcal" : total.unit}
                  </span>
                )}
              </span>
            );
          })}
        </div>
      ))}
    </section>
  );
};

export default DayTotals;
