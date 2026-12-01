import { ArrowRightLeft, Bell } from "lucide-react";
import { BackupStatus } from "../components/BackupStatus";
import { NotifyStatus } from "../components/NotifyStatus";
import { UpdateStatus } from "../components/UpdateStatus";

/**
 * Settings → Defaults page (skeleton session).
 * Backup / Notifications / Auto-Update are *not* menu entries —
 * they live as stacked cards inside Defaults.
 */
export function DefaultsPage() {
  return (
    <div data-testid="defaults-page" className="space-y-6">
      {/* Session 108: the page headline lives in ShellHeader
          above the <hr>; this page carries only its explainer. */}
      <p className="text-sm text-muted-foreground">
        Global defaults for backup, notifications, and auto-update. These are not separate menu pages —
        they are configured here.
      </p>
      <section aria-label="Backups">
        <BackupStatus />
      </section>
      <section aria-label="Notifications">
        <NotifyStatus />
      </section>
      <section aria-label="Auto-Update">
        <UpdateStatus />
      </section>
      <p className="flex items-center gap-2 text-xs text-muted-foreground">
        <ArrowRightLeft className="size-3.5" />
        <Bell className="size-3.5" />
        Backup, Notifications, and Auto-Update cards are stacked on this Defaults page.
      </p>
    </div>
  );
}
