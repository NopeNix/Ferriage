import { useEffect, useState } from "react";
import { AlertTriangle, ArrowRight, CheckCircle2, KeyRound, Loader2, MinusCircle, Package, FolderOpen, Lock } from "lucide-react";
import { api } from "../api/client";
import { classifyAdoptedComposeError, adoptUnavailableCopy } from "../lib/adoptedCompose";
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
        {error && (() => {
          // WP-7 §3.4 (AdoptDialog verdict — IN, minimal):
          // adopted-unreadable adopt-plan failures render the
          // amber notice (testid kept); everything else red.
          const info = classifyAdoptedComposeError(error);
          return info ? (
            <p data-testid="adopt-error" role="alert" className="flex items-start gap-2 rounded-md border border-amber-500/50 bg-amber-500/10 p-3 text-sm">
              <AlertTriangle className="mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden />
              <span>{adoptUnavailableCopy(info)}</span>
            </p>
          ) : (
            <p data-testid="adopt-error" className="rounded-md border border-destructive/50 p-3 text-sm">
              {error}
            </p>
          );
        })()}

        {plan && (
          <div className="space-y-4 text-sm" data-testid="adopt-plan">
            {/* From → to */}
            <div className="space-y-1 rounded-md border p-3" data-testid="adopt-from-to">
              <p className="flex items-center gap-2 font-medium">
                From <ArrowRight className="size-4" /> To
              </p>
              <p className="text-muted-foreground">
                <code className="font-mono">{plan.working_dir || "working dir unknown"}</code>
                {" · "}compose: <code className="font-mono">{plan.compose_file}</code>
              </p>
              <p className="text-muted-foreground">
                <code className="font-mono">stacks/{stack}/</code> on this peer
                {peer ? <code className="font-mono"> · {peer}</code> : " · this peer"}
                {" — Ferriage state, syncs mesh-wide"}
              </p>
            </div>

            {/* The full deal: copied / left behind / stays put */}
            <div className="space-y-3" data-testid="adopt-full-deal">
              <p className="font-medium">Is this the full deal?</p>
              <p className="text-muted-foreground">
                After import this is the full deal <strong>except volumes and absolute binds</strong>, which stay
                on this host.
              </p>

              <div className="space-y-1" data-testid="adopt-copied">
                <p className="flex items-center gap-2 font-medium">
                  <CheckCircle2 className="size-4 text-green-600" /> Copied into Ferriage state
                </p>
                <ul className="space-y-1 pl-6 list-disc text-muted-foreground">
                  {plan.files
                    .filter((f) => f.action === "will_copy")
                    .map((f) => (
                      <li key={f.path}>
                        <code className="font-mono">{f.path}</code>
                        {f.path === plan.compose_file && <span> → renamed to compose.yaml</span>}
                        {f.bytes != null && <span> ({f.bytes} B)</span>}
                      </li>
                    ))}
                  {(plan.env_files?.length ?? 0) > 0 && (
                    <li>
                      Env/secret files ({plan.env_files!.join(", ")}) — copied, then <strong>sync to all peers</strong>
                    </li>
                  )}
                  {(plan.secret_files?.length ?? 0) > 0 && (
                    <li>Secret files ({plan.secret_files!.join(", ")}) — copied, then sync to all peers</li>
                  )}
                </ul>
                {plan.files.filter((f) => f.action === "will_copy").length === 0 && (
                  <p className="pl-6 text-muted-foreground">No files will be copied.</p>
                )}
              </div>

              <div className="space-y-1" data-testid="adopt-left-behind">
                <p className="flex items-center gap-2 font-medium">
                  <MinusCircle className="size-4" /> Left behind — and why
                </p>
                <ul className="space-y-1 pl-6 list-disc text-muted-foreground">
                  {plan.files
                    .filter((f) => f.action !== "will_copy")
                    .map((f) => (
                      <li key={f.path}>
                        <code className="font-mono">{f.path}</code>
                        {f.reason ? ` — ${f.reason}` : ""}
                      </li>
                    ))}
                  {(plan.bind_mounts ?? [])
                    .filter((b) => !b.portable)
                    .map((b, i) => (
                      <li key={`bind-${i}`}>
                        Bind <code className="font-mono">{b.service}: {b.source}</code> — absolute host path that does
                        not exist on other peers; the copy keeps pointing at this host
                        {b.reason ? ` (${b.reason})` : ""}
                      </li>
                    ))}
                  {plan.files.filter((f) => f.action !== "will_copy").length === 0 &&
                    (plan.bind_mounts ?? []).filter((b) => !b.portable).length === 0 && (
                      <li>Nothing is left behind — every file and bind is portable.</li>
                    )}
                </ul>
              </div>

              <div className="space-y-1" data-testid="adopt-stays">
                <p className="flex items-center gap-2 font-medium">
                  <Lock className="size-4" /> Stays put — untouched
                </p>
                <ul className="space-y-1 pl-6 list-disc text-muted-foreground">
                  <li>The original checkout, with every file exactly as it is now.</li>
                  <li>All running containers — never stopped, removed, or recreated.</li>
                  {(plan.named_volumes?.length ?? 0) > 0 ? (
                    <li>Named volumes ({plan.named_volumes!.join(", ")}) — data stays on this host; volumes are registered, never moved. Use snapshot/migrate to move data.</li>
                  ) : (
                    <li>No named volumes on this stack.</li>
                  )}
                  <li>Per-host env overrides stay on this host (CONCEPT: per-host env files).</li>
                </ul>
                <p className="pl-6 text-muted-foreground">
                  After import the Ferriage copy is canonical: hand-edits in the checkout are ignored and sync
                  wins. You gain edit, export, backup, and mesh sync; volumes and absolute binds are the
                  exception — they stay local.
                </p>
              </div>

              <div className="space-y-1">
                <p className="flex items-center gap-2 text-muted-foreground">
                  <FolderOpen className="size-4" /> {plan.files.filter((f) => f.action === "will_copy").length}{" "}
                  file(s) to copy
                  {plan.files.some((f) => f.action !== "will_copy") && (
                    <span> · {plan.files.filter((f) => f.action !== "will_copy").length} skipped/ignored</span>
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
