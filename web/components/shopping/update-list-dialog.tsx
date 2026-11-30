import ListDates, { MAX_DAYS } from "@components/shopping/list-dates";
import Modal from "@components/ui/modal";
import { ErrorText } from "@components/ui/query-error";
import { primaryButton, secondaryButton } from "@components/ui/styles";
import type { ConnectError } from "@connectrpc/connect";
import type { ShoppingList } from "gen/shopping/v1/shopping_pb";
import {
  addDays,
  daysBetween,
  isDateString,
  maxDate,
  today,
} from "helpers/dates";
import React, { useState } from "react";

interface UpdateListDialogProps {
  list: ShoppingList;
  pending: boolean;
  error: ConnectError | null;
  onClose: () => void;
  // Called with the list's new dates.
  onUpdate: (startDate: string, endDate: string) => void;
}

/**
 * UpdateListDialog updates the open list from the plan, for a shopping day
 * and a number of days, which start at the list's own. A list made for a
 * shop that's past starts from today instead, as it's shopped from now.
 */
const UpdateListDialog: React.FC<UpdateListDialogProps> = ({
  list,
  pending,
  error,
  onClose,
  onUpdate,
}) => {
  const [start, setStart] = useState(maxDate(list.startDate, today()));
  const [days, setDays] = useState(
    Math.min(
      MAX_DAYS,
      Math.max(1, daysBetween(list.startDate, list.endDate) + 1)
    )
  );
  return (
    <Modal open title="Update from the plan" onClose={onClose}>
      <form
        className="flex flex-col gap-4"
        onSubmit={(event) => {
          event.preventDefault();
          onUpdate(start, addDays(start, days - 1));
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
        <p className="text-sm text-muted">
          What you&apos;ve ticked, and items you added yourself, stay on the
          list.
        </p>
        <ErrorText error={error} />
        <div className="flex justify-end gap-2">
          <button type="button" className={secondaryButton} onClick={onClose}>
            Cancel
          </button>
          <button
            type="submit"
            className={primaryButton}
            disabled={!isDateString(start) || pending}
          >
            {pending ? "Updating…" : "Update the list"}
          </button>
        </div>
      </form>
    </Modal>
  );
};

export default UpdateListDialog;
