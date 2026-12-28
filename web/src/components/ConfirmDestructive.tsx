import { useEffect, useRef, useState } from "react";
import { AlertTriangle } from "lucide-react";
import { Button } from "./ui/button";
import { Checkbox } from "./ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "./ui/dialog";

export interface ConfirmDestructiveProps {
  open: boolean;
  /** data-testid of the modal root (kept stable where legacy tests used the inline bar id). */
  testId: string;
  title: string;
  /** Concrete consequence bullets — names from state, never boilerplate when names exist. */
  consequences: string[];
  /** Explicit irreversibility line, e.g. "This cannot be undone — the data cannot be recovered." */
  irreversible?: string;
  /** Checkbox label shown next to the acknowledgement box. */
  acknowledgeLabel: string;
  /** data-testid of the acknowledgement checkbox. */
  acknowledgeTestId: string;
  /** Label of the destructive confirm button. */
  confirmLabel: string;
  /** data-testid of the destructive confirm button. */
  confirmTestId: string;
  /** Optional data-testid for the cancel button. */
  cancelTestId?: string;
  /** Optional extra content rendered between the irreversible
   *  line and the acknowledgement (e.g. a skip-safety tick). */
  extra?: React.ReactNode;
  /** Additive (539): also disables the confirm button — e.g. a
   *  restore with no part selected. All other callers unaffected. */
  confirmDisabled?: boolean;
  /** Called with true only after the checkbox is ticked and the confirm button pressed. */
  onConfirm: () => void;
  /** Called on Cancel / Esc / backdrop / X (close without confirming). */
  onCancel: () => void;
}

/*
 * Shared destructive-confirm modal (session 430). Replaces the scattered
 * inline confirm bars in MigrateDialog / RemoveDialog / ServicesTable:
 * a centred modal over the current surface, a red-tinted warning disc,
 * a consequence list with concrete names, an explicit "cannot be undone"
 * line, an acknowledgement checkbox gating a destructive confirm button,
 * and a ghost Cancel that holds initial focus (the safe default).
 * Esc / backdrop / X all route to onCancel. Built on the Radix Dialog
 * primitive (ui/dialog) — focus trapping and Esc handling come free.
 * The acknowledgement starts unchecked on every open.
 */
export function ConfirmDestructive({
  open,
  testId,
  title,
  consequences,
  irreversible = "This cannot be undone — the data cannot be recovered.",
  acknowledgeLabel,
  acknowledgeTestId,
  confirmLabel,
  confirmTestId,
  cancelTestId,
  extra,
  confirmDisabled = false,
  onConfirm,
  onCancel,
}: ConfirmDestructiveProps) {
  const [ack, setAck] = useState(false);
  const cancelRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (open) setAck(false);
  }, [open]);

  // Focus starts on Cancel (safe default) — Radix will focus it on open.
  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        if (!o) onCancel();
      }}
    >
      <DialogContent
        data-testid={testId}
        className="flex max-h-[92dvh] max-w-[500px] flex-col gap-0 overflow-hidden p-0 shadow-2xl [&>button]:-m-3 [&>button]:p-3"
        onOpenAutoFocus={(e) => {
          e.preventDefault();
          cancelRef.current?.focus();
        }}
      >
        {/* Red-tinted header zone */}
        <div className="border-b border-destructive/20 bg-destructive/[0.06] px-5 pb-4 pt-5 dark:bg-destructive/10">
          <div className="flex items-start gap-3.5">
            <span
              className="flex size-11 shrink-0 items-center justify-center rounded-full bg-destructive text-destructive-foreground shadow-sm"
              aria-hidden
            >
              <AlertTriangle className="size-5" />
            </span>
            <div className="min-w-0 pt-0.5">
              <DialogTitle className="text-base font-semibold leading-snug">{title}</DialogTitle>
              <DialogDescription className="mt-1 text-xs leading-snug text-muted-foreground">
                Read this before continuing — nothing happens until you confirm below.
              </DialogDescription>
            </div>
          </div>
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto px-5 py-4">
          {consequences.length > 0 && (
            <ul className="grid gap-1.5 text-sm leading-snug" data-testid={`${testId}-consequences`}>
              {consequences.map((c) => (
                <li key={c} className="flex items-start gap-2">
                  <span className="mt-[7px] size-1.5 shrink-0 rounded-full bg-destructive" aria-hidden />
                  <span>{c}</span>
                </li>
              ))}
            </ul>
          )}
          {irreversible && (
          <p className="mt-3.5 rounded-md border border-destructive/25 bg-destructive/5 px-3 py-2 text-sm font-medium text-destructive" data-testid={`${testId}-irreversible`}>
            {irreversible}
          </p>
          )}

          {extra}
          <label className="mt-4 flex min-h-10 cursor-pointer items-center gap-2.5 rounded-md px-2 py-2 text-sm max-md:min-h-11 [@media(pointer:coarse)]:min-h-11" data-testid={`${testId}-ack-label`}>
            <Checkbox checked={ack} onCheckedChange={(v) => setAck(v === true)} data-testid={acknowledgeTestId} className="mt-0.5" />
            <span className="font-medium leading-snug">{acknowledgeLabel}</span>
          </label>
        </div>

        <div className="flex shrink-0 items-center justify-end gap-2 border-t bg-muted/40 px-5 py-3">
          <Button ref={cancelRef} type="button" variant="ghost" onClick={onCancel} data-testid={cancelTestId ?? `${testId}-cancel`} className="h-9 px-4 max-md:h-11 [@media(pointer:coarse)]:h-11">
            Cancel
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={!ack || confirmDisabled}
            onClick={() => {
              if (ack && !confirmDisabled) onConfirm();
            }}
            data-testid={confirmTestId}
            className="h-9 px-4 max-md:h-11 [@media(pointer:coarse)]:h-11"
          >
            {confirmLabel}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}

export default ConfirmDestructive;
