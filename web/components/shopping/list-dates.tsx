import { TextField } from "@components/ui/fields";
import { iconButton } from "@components/ui/styles";
import { MinusIcon, PlusIcon } from "@heroicons/react/24/outline";
import { addDays, isDateString, startOfWeek, today } from "helpers/dates";
import { formatDay } from "helpers/format";
import React from "react";

// MAX_DAYS is the most days a list shops for: the server's two weeks.
export const MAX_DAYS = 14;

// DAY_CHOICES are the numbers of days offered in one tap.
const DAY_CHOICES = [3, 5, 7, 10, 14];

// Chip is the class of a choice's button, filled when it's chosen.
const chip = (selected: boolean): string =>
  `rounded-full border px-3 py-1.5 text-sm font-bold ${
    selected
      ? "border-pine bg-pine text-white"
      : "border-line bg-white text-ink-soft hover:border-muted"
  }`;

interface ListDatesProps {
  // Start is the shopping day, YYYY-MM-DD.
  start: string;
  // Days is how many days of meals, from the shopping day, to shop for.
  days: number;
  onChange: (start: string, days: number) => void;
}

/**
 * ListDates picks a shopping list's dates as people think of them: the day
 * of the shop, and how many days of meals from it to buy for.
 */
const ListDates: React.FC<ListDatesProps> = ({ start, days, onChange }) => {
  const now = today();
  const nextMonday = addDays(startOfWeek(now), 7);
  const setDays = (value: number) => {
    onChange(start, Math.min(MAX_DAYS, Math.max(1, value)));
  };
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-2">
        <TextField
          label="Shopping day"
          type="date"
          value={start}
          onChange={(value) => {
            onChange(value, days);
          }}
        />
        <div className="flex flex-wrap gap-2">
          <button
            type="button"
            className={chip(start === now)}
            onClick={() => {
              onChange(now, days);
            }}
          >
            Today
          </button>
          <button
            type="button"
            className={chip(start === nextMonday)}
            onClick={() => {
              onChange(nextMonday, days);
            }}
          >
            Next Monday
          </button>
        </div>
      </div>
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-2 text-sm font-medium text-ink-soft">
          Shop for
        </legend>
        <div className="flex items-center gap-3">
          <button
            type="button"
            className={iconButton}
            aria-label="One day fewer"
            disabled={days <= 1}
            onClick={() => {
              setDays(days - 1);
            }}
          >
            <MinusIcon className="size-5" />
          </button>
          <span className="min-w-20 text-center text-lg font-bold text-ink-soft tabular-nums">
            {days === 1 ? "1 day" : `${days} days`}
          </span>
          <button
            type="button"
            className={iconButton}
            aria-label="One day more"
            disabled={days >= MAX_DAYS}
            onClick={() => {
              setDays(days + 1);
            }}
          >
            <PlusIcon className="size-5" />
          </button>
        </div>
        <div className="flex flex-wrap gap-2">
          {DAY_CHOICES.map((choice) => (
            <button
              key={choice}
              type="button"
              className={chip(days === choice)}
              onClick={() => {
                setDays(choice);
              }}
            >
              {choice === 7 ? "A week" : `${choice} days`}
            </button>
          ))}
        </div>
      </fieldset>
      {isDateString(start) && (
        <p className="text-sm text-muted">
          The meals of {formatDay(start)}
          {days > 1 ? ` to ${formatDay(addDays(start, days - 1))}` : ""}, less
          what&apos;s in the pantry.
        </p>
      )}
    </div>
  );
};

export default ListDates;
