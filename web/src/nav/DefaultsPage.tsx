import { ArrowRightLeft, Bell, Database } from "lucide-react";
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
      <div>
        <h2 className="flex items-center gap-2 text-lg font-semibold">
          <Database className="size-5" /> Defaults
        </h2>
        <p className="text-sm text-muted-foreground">
          Global defaults for backup, notifications, and auto-update. These are not separate menu pages —
          they are configured here.
        </p>
      </div>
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
