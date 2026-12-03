import PortionDialog from "@components/plan/portion-dialog";
import { markEaten, scalePortions } from "@components/today/day-change";
import DisplacedChoice from "@components/today/displaced-choice";
import {
  PortionList,
  Plate,
  SidesCard,
  useStapleSkips,
} from "@components/today/plate";
import Modal from "@components/ui/modal";
import { ErrorText } from "@components/ui/query-error";
import { choiceClass } from "@components/ui/styles";
import type { ConnectError } from "@connectrpc/connect";
import { createClient } from "@connectrpc/connect";
import { useQuery, useTransport } from "@connectrpc/connect-query";
import {
  BuildingStorefrontIcon,
  CheckIcon,
  ScaleIcon,
  XMarkIcon,
} from "@heroicons/react/24/outline";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { PantryService } from "gen/pantry/v1/pantry_pb";
import { listPeople } from "gen/people/v1/people-PersonService_connectquery";
import { HouseholdMeal } from "gen/people/v1/people_pb";
import type {
  GetWeekResponse,
  PersonDay,
  PlannedEatingTime,
  PlannedPortion,
} from "gen/plans/v1/plans_pb";
import { PlanService } from "gen/plans/v1/plans_pb";
import { ShoppingService } from "gen/shopping/v1/shopping_pb";
import { SuggestionService } from "gen/suggestions/v1/suggestions_pb";
import { formatList } from "helpers/format";
import { invalidateServices } from "helpers/query";
import React, { useState } from "react";

// AMOUNTS are how much more or less of a meal can be said to be eaten.
const AMOUNTS: { factor: number; label: string }[] = [
  { factor: 0.5, label: "Half" },
  { factor: 0.75, label: "¾" },
  { factor: 1.25, label: "1¼" },
  { factor: 1.5, label: "1½" },
  { factor: 2, label: "Double" },
];

type Step = "actions" | "amount" | "out" | "skip";

interface MealSheetProps {
  week: GetWeekResponse;
  day: PersonDay;
  planned: PlannedEatingTime;
  date: string;
  today: string;
  onClose: () => void;
  /*
   * Opens another person's portion of the same shared meal, to change
   * theirs; without it, the sheet only shows the person's own.
   */
  onSwitch?: ((personId: string) => void) | undefined;
}

/**
 * MealSheet changes a meal of the day as it happens: it was eaten, more
 * or less of it, eaten out, or skipped. A meal
 * not eaten then asks what happens to it. What it is can be changed too,
 * each recipe, food or leftovers, or added to, like a light lunch.
 */
const MealSheet: React.FC<MealSheetProps> = ({
  week,
  day,
  planned,
  date,
  today,
  onClose,
  onSwitch,
}) => {
  const queryClient = useQueryClient();
  const transport = useTransport();
  const [step, setStep] = useState<Step>("actions");
  /*
   * The portion being changed, null to add one, or undefined while
   * neither: the portion's dialog takes the sheet's place, and closing it
   * comes back to the sheet.
   */
  const [editing, setEditing] = useState<PlannedPortion | null | undefined>(
    undefined
  );
  const people = useQuery(listPeople, {});
  const et = planned.eatingTime;
  const { portions } = planned;
  const stapleSkips = useStapleSkips(day.personId, et?.id ?? "", date);
  // What to call the meal in a sentence, e.g. "breakfast" or "this meal".
  const mealName =
    et === undefined || et.name === "" ? "this meal" : et.name.toLowerCase();
  /*
   * The others at the same shared meal, whose portions are marked eaten
   * with this person's, so one tap covers the household's dinner.
   */
  const others =
    et === undefined || et.meal === HouseholdMeal.UNSPECIFIED
      ? []
      : (week.days.find((other) => other.date === date)?.people ?? [])
          .filter((person) => person.personId !== day.personId)
          .flatMap((person) => {
            const theirs = person.eatingTimes
              .filter((other) => other.eatingTime?.meal === et.meal)
              .flatMap((other) => other.portions);
            return theirs.length === 0
              ? []
              : [
                  {
                    id: person.personId,
                    name: person.personName,
                    portions: theirs,
                  },
                ];
          });
  const mealPortions = [
    ...portions,
    ...others.flatMap((other) => other.portions),
  ];
  const eaten =
    mealPortions.length > 0 && mealPortions.every((portion) => portion.eaten);
  /*
   * Whose meal it is, named when the household has others, as the sheet
   * shows one person's portions and nutrition; and who has the same at
   * it, as marking it eaten covers them too.
   */
  const household = (
    week.days.find((other) => other.date === date)?.people ?? []
  ).length;
  const owner = household > 1 ? `${day.personName}'s ` : "";
  const title =
    et === undefined || et.name === ""
      ? `${owner === "" ? "This" : owner}meal`
      : `${owner}${owner === "" ? et.name : et.name.toLowerCase()}`;
  const mine = new Set(portions.map((portion) => portion.name));
  const sharedWith = others
    .filter((other) => {
      const theirs = new Set(other.portions.map((portion) => portion.name));
      return (
        theirs.size === mine.size && [...theirs].every((name) => mine.has(name))
      );
    })
    .map((other) => other.name);
  const subtitle = [
    et?.time ?? "",
    sharedWith.length > 0 ? `Shared with ${formatList(sharedWith)}` : "",
  ]
    .filter((part) => part !== "")
    .join(" · ");
  // The meal's cooks of the day that aren't marked cooked yet.
  const toCook = [...week.earlierLeftovers, ...week.cooks].filter(
    (other) =>
      other.cook !== undefined &&
      !other.cook.done &&
      other.cook.date === date &&
      mealPortions.some((portion) => portion.cookId === other.cook?.id)
  );
  let eatLabel = "Ate it";
  if (eaten) {
    eatLabel = "Not eaten yet";
  } else if (toCook.length > 0) {
    eatLabel = "Cooked and eaten";
  } else if (others.length > 0) {
    eatLabel = "Everyone ate it";
  }

  const change = useMutation<void, ConnectError, () => Promise<void>>({
    mutationFn: async (run) => {
      await run();
    },
    onSuccess: async () => {
      await invalidateServices(queryClient, [
        PlanService,
        PantryService,
        ShoppingService,
        SuggestionService,
      ]);
      onClose();
    },
  });
  const client = createClient(PlanService, transport);
  const eatingOut = async (): Promise<void> => {
    await client.setEatingOut({
      date,
      eatingOut: true,
      eatingTimeId: et?.id ?? "",
      personId: day.personId,
    });
  };

  const actionClass =
    "flex w-full items-center gap-4 border-b border-line py-3.5 text-left text-base text-ink-soft last:border-b-0";
  const iconClass =
    "flex size-9 shrink-0 items-center justify-center rounded-full";

  let content: React.ReactNode = null;
  switch (step) {
    case "actions": {
      content = (
        <div className="flex flex-col">
          <div className="flex flex-col gap-3 pb-3">
            <PortionList
              portions={portions}
              onSelect={setEditing}
              staples={stapleSkips}
              onAdd={
                et === undefined
                  ? undefined
                  : () => {
                      setEditing(null);
                    }
              }
            />
          </div>
          {portions.length > 0 && (
            <div className="flex flex-col gap-3 pb-3">
              {owner !== "" && (
                <p className="text-xs font-bold tracking-[0.08em] text-muted uppercase">
                  {day.personName}&apos;s portion
                </p>
              )}
              <Plate nutrients={planned.nutrients} />
              {et !== undefined &&
                portions.some((portion) => portion.cookId !== "") && (
                  <SidesCard
                    personId={day.personId}
                    eatingTimeId={et.id}
                    date={date}
                  />
                )}
            </div>
          )}
          <button
            type="button"
            className={actionClass}
            disabled={change.isPending || portions.length === 0}
            onClick={() => {
              change.mutate(async () => {
                // Eating a meal means it was cooked, which takes its food.
                if (!eaten) {
                  await Promise.all(
                    toCook.map(async (other) => {
                      await client.updateCook({
                        cook: { done: true, id: other.cook?.id ?? "" },
                        updateMask: { paths: ["done"] },
                      });
                    })
                  );
                }
                await markEaten(client, mealPortions, date, !eaten);
              });
            }}
          >
            <span className={`${iconClass} bg-ready-tint text-ready`}>
              <CheckIcon className="size-5 stroke-2" aria-hidden="true" />
            </span>
            <span className="flex flex-col">
              {eatLabel}
              {others.length > 0 && (
                <span className="text-sm text-muted">
                  For{" "}
                  {formatList([
                    day.personName,
                    ...others.map((other) => other.name),
                  ])}
                </span>
              )}
            </span>
          </button>
          {/* One person eating it leaves the others' as they are. */}
          {others.length > 0 &&
            !eaten &&
            !portions.every((portion) => portion.eaten) && (
              <button
                type="button"
                className={actionClass}
                disabled={change.isPending || portions.length === 0}
                onClick={() => {
                  change.mutate(async () => {
                    await markEaten(client, portions, date, true);
                  });
                }}
              >
                <span className={`${iconClass} bg-ground-dark text-ink-soft`}>
                  <CheckIcon className="size-5" aria-hidden="true" />
                </span>
                Only {day.personName} ate it
              </button>
            )}
          <button
            type="button"
            className={actionClass}
            disabled={portions.length === 0}
            onClick={() => {
              setStep("amount");
            }}
          >
            <span className={`${iconClass} bg-ground-dark text-ink-soft`}>
              <ScaleIcon className="size-5" aria-hidden="true" />
            </span>
            <span className="flex flex-col">
              Ate more or less
              <span className="text-sm text-muted">Half, ¾, double…</span>
            </span>
          </button>
          <button
            type="button"
            className={actionClass}
            onClick={() => {
              if (portions.length === 0) {
                change.mutate(eatingOut);
              } else {
                setStep("out");
              }
            }}
          >
            <span className={`${iconClass} bg-ground-dark text-ink-soft`}>
              <BuildingStorefrontIcon className="size-5" aria-hidden="true" />
            </span>
            Ate out
          </button>
          {portions.length > 0 && (
            <button
              type="button"
              className={actionClass}
              onClick={() => {
                setStep("skip");
              }}
            >
              <span className={`${iconClass} bg-ground-dark text-ink-soft`}>
                <XMarkIcon className="size-5" aria-hidden="true" />
              </span>
              Skipped it
            </button>
          )}
        </div>
      );
      break;
    }
    case "amount": {
      content = (
        <div className="flex flex-col gap-3">
          <p className="text-base text-ink-soft">How much of it was eaten?</p>
          <div className="flex flex-wrap gap-2">
            {AMOUNTS.map(({ factor, label }) => (
              <button
                key={label}
                type="button"
                className={`${choiceClass(false)} px-4 py-2.5 text-base`}
                disabled={change.isPending}
                onClick={() => {
                  change.mutate(async () => {
                    await scalePortions(client, portions, factor);
                    await markEaten(client, portions, date, true);
                  });
                }}
              >
                {label}
              </button>
            ))}
          </div>
        </div>
      );
      break;
    }
    default: {
      content = (
        <div className="flex flex-col gap-3">
          <p className="text-lg font-bold text-ink-soft">
            What about {mealName}?
          </p>
          <DisplacedChoice
            week={week}
            personId={day.personId}
            date={date}
            today={today}
            time={et?.time ?? ""}
            portions={portions}
            name={mealName}
            then={step === "out" ? eatingOut : undefined}
            onDone={onClose}
          />
        </div>
      );
    }
  }

  if (editing !== undefined && et !== undefined) {
    return (
      <PortionDialog
        slot={{ date, eatingTimeId: et.id, personId: day.personId }}
        portion={editing ?? undefined}
        people={people.data?.people ?? []}
        dates={week.days.map((other) => other.date)}
        cooks={[...week.earlierLeftovers, ...week.cooks]}
        mealName={et.name === "" ? "this meal" : et.name}
        onClose={() => {
          setEditing(undefined);
        }}
      />
    );
  }

  return (
    <Modal open onClose={onClose} title={title}>
      <div className="flex flex-col gap-3">
        {subtitle !== "" && (
          <p className="-mt-2 text-sm text-muted">{subtitle}</p>
        )}
        {/* At a meal with others, whose portion to see and change. */}
        {onSwitch !== undefined && others.length > 0 && step === "actions" && (
          <div
            className="grid rounded-xl bg-ground-dark p-1 text-sm"
            style={{
              gridTemplateColumns: `repeat(${others.length + 1}, minmax(0, 1fr))`,
            }}
            role="group"
            aria-label="Whose portion"
          >
            {(week.days.find((other) => other.date === date)?.people ?? [])
              .filter(
                (person) =>
                  person.personId === day.personId ||
                  others.some((other) => other.id === person.personId)
              )
              .map((person) => (
                <button
                  key={person.personId}
                  type="button"
                  aria-pressed={person.personId === day.personId}
                  className={`truncate rounded-lg px-3 py-2 ${
                    person.personId === day.personId
                      ? "bg-white font-bold text-ink-soft shadow-sm"
                      : "text-muted"
                  }`}
                  onClick={() => {
                    onSwitch(person.personId);
                  }}
                >
                  {person.personName}
                </button>
              ))}
          </div>
        )}
        {content}
        <ErrorText error={change.error} />
      </div>
    </Modal>
  );
};

export default MealSheet;
