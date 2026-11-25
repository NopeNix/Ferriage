import { useEffect, useState } from "react";
import { AlertTriangle, FileCode2, KeyRound, Loader2, Package, FolderOpen } from "lucide-react";
import { api } from "../api/client";
import type { AdoptPlan } from "../api/types";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "./ui/dialog";

interface Props {
  stack: string;
  peer?: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onAdopted: () => void;
}

export function AdoptDialog({ stack, peer, open, onOpenChange, onAdopted }: Props) {
  const [plan, setPlan] = useState<AdoptPlan | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!open) return;
    setPlan(null);
    setError(null);
    setLoading(true);
    api
      .adoptPlan(stack, peer)
      .then((p) => setPlan(p))
      .catch((e) => setError(e instanceof Error ? e.message : String(e)))
      .finally(() => setLoading(false));
  }, [open, stack, peer]);

  const confirm = async () => {
    setBusy(true);
    setError(null);
    try {
      await api.adoptState(stack, peer);
      onAdopted();
      onOpenChange(false);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent data-testid="adopt-dialog" className="max-h-[85vh] overflow-auto">
        <DialogHeader>
          <DialogTitle>Import “{stack}” into Ferriage</DialogTitle>
          <DialogDescription>
            Copies the stack&apos;s files into Ferriage state. The original checkout, running containers, and volumes
            are not touched. After this, Ferriage manages the stack and the copy syncs across the mesh.
          </DialogDescription>
        </DialogHeader>

        {loading && (
          <p className="flex items-center gap-2 text-sm text-muted-foreground" data-testid="adopt-loading">
            <Loader2 className="size-4 animate-spin" /> Inventorying the stack…
          </p>
        )}
        {error && (
          <p data-testid="adopt-error" className="rounded-md border border-destructive/50 p-3 text-sm">
            {error}
          </p>
        )}

        {plan && (
          <div className="space-y-4 text-sm" data-testid="adopt-plan">
            <div className="space-y-1">
              <p className="flex items-center gap-2 text-muted-foreground">
                <FolderOpen className="size-4" /> {plan.working_dir || "working dir unknown"} · compose:{" "}
                {plan.compose_file}
              </p>
              <p className="flex items-center gap-2">
                <FileCode2 className="size-4" /> {plan.files.filter((f) => f.action === "will_copy").length} file(s) to
                copy
                {plan.files.some((f) => f.action !== "will_copy") && (
                  <span className="text-muted-foreground">
                    · {plan.files.filter((f) => f.action !== "will_copy").length} skipped/ignored
                  </span>
                )}
              </p>
              {plan.named_volumes && plan.named_volumes.length > 0 && (
                <p className="flex items-center gap-2">
                  <Package className="size-4" /> Named volumes kept as-is: {plan.named_volumes.join(", ")}
                </p>
              )}
              {plan.env_files && plan.env_files.length > 0 && (
                <p className="flex items-center gap-2">
                  <KeyRound className="size-4" /> Env files: {plan.env_files.join(", ")}
                </p>
              )}
              {plan.bind_mounts && plan.bind_mounts.length > 0 && (
                <ul className="space-y-1">
                  {plan.bind_mounts.map((b, i) => (
                    <li key={i} className="flex items-center gap-2">
                      <Badge variant={b.portable ? "secondary" : "destructive"}>
                        {b.portable ? "bind" : "non-portable bind"}
                      </Badge>
                      <span className="truncate">
                        {b.service}: {b.source}
                      </span>
                    </li>
                  ))}
                </ul>
              )}
            </div>

            {plan.files.filter((f) => f.action !== "will_copy").length > 0 && (
              <ul className="space-y-1 text-muted-foreground" data-testid="adopt-skipped">
                {plan.files
                  .filter((f) => f.action !== "will_copy")
                  .map((f) => (
                    <li key={f.path} className="flex items-center gap-2">
                      <Badge variant="outline">{f.action}</Badge>
                      <span className="truncate">
                        {f.path}
                        {f.reason ? ` — ${f.reason}` : ""}
                      </span>
                    </li>
                  ))}
              </ul>
            )}

            {plan.warnings && plan.warnings.length > 0 && (
              <div className="space-y-1 rounded-md border border-amber-500/40 p-3" data-testid="adopt-warnings">
                <p className="flex items-center gap-2 font-medium">
                  <AlertTriangle className="size-4" /> Needs your eyes
                </p>
                <ul className="list-disc space-y-1 pl-5 text-muted-foreground">
                  {plan.warnings.map((w, i) => (
                    <li key={i}>{w}</li>
                  ))}
                </ul>
              </div>
            )}

            {!plan.render_ok && (
              <p className="text-muted-foreground">
                The stack could not be fully rendered (<code>docker compose config</code>); files were still
                inventoried. The render error stays on the server, never in this dialog.
              </p>
            )}
          </div>
        )}

        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)} disabled={busy}>
            Cancel
          </Button>
          <Button onClick={() => void confirm()} disabled={busy || !plan} data-testid="adopt-confirm">
            {busy ? (
              <>
                <Loader2 className="size-4 animate-spin" /> Importing…
              </>
            ) : (
              "Import into Ferriage"
            )}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
