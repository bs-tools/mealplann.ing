import ListDates from "@components/shopping/list-dates";
import { ErrorText } from "@components/ui/query-error";
import { primaryButton, secondaryButton } from "@components/ui/styles";
import { useMutation } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { createShoppingList } from "gen/shopping/v1/shopping-ShoppingService_connectquery";
import { ShoppingService } from "gen/shopping/v1/shopping_pb";
import { addDays, isDateString, today } from "helpers/dates";
import { invalidateServices } from "helpers/query";
import React, { useState } from "react";

interface NewListFormProps {
  // Called with the ID of the created list.
  onCreated: (id: string) => void;
  onCancel?: (() => void) | undefined;
}

/**
 * NewListForm makes the household's shopping list, for some days of the
 * plan from the day of the shop. It's only offered without an open list:
 * the household has one at most.
 */
const NewListForm: React.FC<NewListFormProps> = ({ onCreated, onCancel }) => {
  const queryClient = useQueryClient();
  const [start, setStart] = useState(today());
  const [days, setDays] = useState(7);
  const create = useMutation(createShoppingList, {
    onSuccess: async (response) => {
      await invalidateServices(queryClient, [ShoppingService]);
      onCreated(response.list?.id ?? "");
    },
  });
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        create.mutate({ endDate: addDays(start, days - 1), startDate: start });
      }}
    >
      <ListDates
        start={start}
        days={days}
        onChange={(nextStart, nextDays) => {
          setStart(nextStart);
          setDays(nextDays);
        }}
      />
      <ErrorText error={create.error} />
      <div className="flex justify-end gap-2">
        {onCancel !== undefined && (
          <button type="button" className={secondaryButton} onClick={onCancel}>
            Cancel
          </button>
        )}
        <button
          type="submit"
          className={primaryButton}
          disabled={!isDateString(start) || create.isPending}
        >
          {create.isPending ? "Making the list…" : "Make the list"}
        </button>
      </div>
    </form>
  );
};

export default NewListForm;
