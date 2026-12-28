import { useMemo, useState } from "react";
import Editor from "@monaco-editor/react";
import { Loader2 } from "lucide-react";
import { api } from "../api/client";
import type { PeerMeshStacks } from "../api/types";
import { useTheme } from "../hooks/useTheme";
import { beforeMountComposeMonaco } from "../lib/composeMonaco";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { Checkbox } from "./ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "./ui/dialog";
import { Input } from "./ui/input";
import { ConfirmDestructive } from "./ConfirmDestructive";
import { settingsFormFromResponse, settingsRequestFromForm } from "./StackBackups";

export interface AddStackHost {
  // "" = this peer (self); otherwise the peer's configured URL.
  value: string;
  label: string;
  reachable: boolean;
}

export function addStackHosts(mesh: PeerMeshStacks): AddStackHost[] {
  const hosts: AddStackHost[] = [{ value: "", label: "this peer", reachable: true }];
  for (const peer of mesh.peers) {
    const host = peer.hostname && peer.hostname.length > 2 ? peer.hostname : peer.url;
    hosts.push({ value: peer.url, label: host, reachable: peer.reachable });
  }
  return hosts;
}

// Default hosts (session 105 #8): the operator's standing
// "deploy here unless I say otherwise" set — presentation
// only, localStorage, like the table prefs. Any number of
// hosts can be defaults; none is the initial state.
const DEFAULT_HOSTS_KEY = "ferriage:add-stack:default-hosts";

export function readDefaultHosts(): Set<string> {
  try {
    const raw = window.localStorage.getItem(DEFAULT_HOSTS_KEY);
    if (!raw) return new Set();
    const parsed = JSON.parse(raw) as unknown;
    if (!Array.isArray(parsed)) return new Set();
    return new Set(parsed.filter((v): v is string => typeof v === "string"));
  } catch {
    return new Set();
  }
}

export function writeDefaultHosts(hosts: ReadonlySet<string>) {
  try {
    window.localStorage.setItem(DEFAULT_HOSTS_KEY, JSON.stringify([...hosts]));
  } catch {
    // private mode — in-session defaults still work
  }
}

// Mirrors the peer-side validName (internal/compose): a-zA-Z0-9-_.
const VALID_NAME = /^[a-zA-Z0-9-_.]+$/;

export function validStackName(name: string): boolean {
  return name !== "" && name !== "." && name !== ".." && VALID_NAME.test(name);
}

const STARTER = `services:
  app:
    image: nginx:alpine
    restart: unless-stopped
`;

interface HostResult {
  host: string;
  label: string;
  ok: boolean;
  detail: string;
  // The peer refused the create (409): the name already
  // exists on this host. Resolved per host — never blocks
  // the rollout to the other hosts.
  conflict?: boolean;
  // A pre-submit warning: the name is already in the mesh
  // rows for this host. Not a result yet — the peer's 409
  // is the authoritative signal.
  preExisting?: boolean;
}

export function AddStackDialog({
  open,
  mesh,
  onClose,
  onDone,
}: {
  open: boolean;
  mesh: PeerMeshStacks;
  onClose: () => void;
  onDone?: () => void;
}) {
  const { resolved: theme } = useTheme();
  const hosts = useMemo(() => addStackHosts(mesh), [mesh]);
  const [name, setName] = useState("");
  const [content, setContent] = useState(STARTER);
  // No host is preselected (session 105 #8, operator):
  // the dialog starts empty; the operator ticks hosts or
  // sets standing defaults via the per-host star.
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set());
  // Standing defaults (persisted): hosts ticked here are
  // ticked in the dialog on open. Many hosts allowed.
  const [defaults, setDefaults] = useState<ReadonlySet<string>>(() => readDefaultHosts());
  const [dontStart, setDontStart] = useState(false);
  const [predeployBackup, setPredeployBackup] = useState<"compose-only" | "full" | "ask" | "none">("compose-only");
  const [busy, setBusy] = useState(false);
  const [results, setResults] = useState<HostResult[]>([]);
  const [error, setError] = useState<string | null>(null);
  // 430: purge is destructive (removes the host's existing stack) — route
  // it through the shared ConfirmDestructive modal like every other
  // destructive confirmation. `pendingPurge` holds the conflict row.
  const [pendingPurge, setPendingPurge] = useState<HostResult | null>(null);

  const nameValid = validStackName(name.trim());
  const noHost = selected.size === 0;
  const canSubmit = nameValid && !noHost && !busy;

  const toggleHost = (value: string, on: boolean) => {
    setSelected((cur) => {
      const next = new Set(cur);
      if (on) next.add(value);
      else next.delete(value);
      return next;
    });
  };

  // Standing-default toggle (session 105 #8): persists
  // and ticks the host in this dialog too, so the effect
  // is visible immediately.
  const toggleDefault = (value: string) => {
    setDefaults((cur) => {
      const next = new Set(cur);
      if (next.has(value)) next.delete(value);
      else next.add(value);
      writeDefaultHosts(next);
      return next;
    });
    setSelected((cur) => {
      const next = new Set(cur);
      if (defaults.has(value)) next.delete(value);
      else next.add(value);
      return next;
    });
  };

  const toggleAll = (on: boolean) => {
    setSelected(on ? new Set(hosts.filter((h) => h.reachable).map((h) => h.value)) : new Set());
  };

  const allReachableSelected =
    hosts.filter((h) => h.reachable).length > 0 &&
    hosts.filter((h) => h.reachable).every((h) => selected.has(h.value));

  // Hosts that already list this name in the mesh rows —
  // a pre-submit warning only; the peer's 409 is the
  // authoritative signal (rows can be stale).
  const preExisting = useMemo(() => {
    const n = name.trim();
    if (!n) return new Set<string>();
    const out = new Set<string>();
    if (mesh.self.stacks.some((s) => s.name === n)) out.add("");
    for (const peer of mesh.peers) {
      if (peer.reachable && (peer.stacks ?? []).some((s) => s.name === n)) out.add(peer.url);
    }
    return out;
  }, [mesh, name]);



  // 549: write the chosen predeploy behaviour only when
  // non-default (absent config == compose-only). GET-then-patch-
  // only-scope.predeploy_backup -> POST preserves every other
  // field. Failure never fails creation — per-host detail only.
  const writePredeploySetting = async (stackName: string, host: AddStackHost): Promise<string | null> => {
    if (predeployBackup === "compose-only") return null;
    try {
      const cur = await api.backupSettings(stackName, host.value || undefined);
      const req = settingsRequestFromForm(settingsFormFromResponse(cur));
      req.scope.predeploy_backup = predeployBackup;
      await api.saveBackupSettings(stackName, req, host.value || undefined);
      return null;
    } catch (err) {
      return err instanceof Error ? err.message : String(err);
    }
  };

  const saveAndDeploy = async (stackName: string, host: AddStackHost, overwrite: boolean): Promise<HostResult> => {
    const label = host.label;
    try {
      await api.saveCompose(stackName, content, host.value || undefined, overwrite);
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      // The peer's 409 is what surfaces the conflict —
      // resolved per host, never fatal to the rollout.
      if (msg.includes("409")) {
        return { host: host.value, label, ok: false, detail: msg, conflict: true };
      }
      return { host: host.value, label, ok: false, detail: `create: ${msg}` };
    }
    if (dontStart) {
      const werr = await writePredeploySetting(stackName, host);
      return { host: host.value, label, ok: true, detail: werr ? `created, not started — couldn't save the backup setting: ${werr}` : "created, not started" };
    }
    try {
      await api.deploy(stackName, host.value || undefined);
      const werr = await writePredeploySetting(stackName, host);
      return { host: host.value, label, ok: true, detail: werr ? `created + deployed — couldn't save the backup setting: ${werr}` : "created + deployed" };
    } catch (err) {
      return { host: host.value, label, ok: false, detail: `created, deploy failed: ${err instanceof Error ? err.message : String(err)}` };
    }
  };

  const submit = async () => {
    if (!canSubmit) return;
    const stackName = name.trim();
    setBusy(true);
    setError(null);
    setResults([]);
    const out: HostResult[] = [];
    let anyOk = false;
    for (const host of hosts.filter((h) => selected.has(h.value))) {
      const r = await saveAndDeploy(stackName, host, false);
      out.push(r);
      if (r.ok) anyOk = true;
    }
    setResults(out);
    setBusy(false);
    if (anyOk) onDone?.();
  };

  // Per-host conflict resolution (session 100): the rollout
  // to the other hosts already finished — only this host is
  // retried, in the operator's chosen mode.
  const resolve = async (target: HostResult, mode: "skip" | "overwrite" | "purge") => {
    const host = hosts.find((h) => h.value === target.host);
    if (!host) return;
    const stackName = name.trim();
    setBusy(true);
    setError(null);
    if (mode === "skip") {
      setResults((cur) => cur.map((r) => (r.host === target.host ? { ...r, ok: true, conflict: false, detail: "skipped — existing stack left untouched" } : r)));
      setBusy(false);
      return;
    }
    let r: HostResult;
    if (mode === "overwrite") {
      r = await saveAndDeploy(stackName, host, true);
    } else {
      // Purge: remove the host's existing stack first
      // (volumes kept — the old stack's data survives),
      // then create fresh.
      try {
        await api.removeStack(stackName, false, host.value || undefined);
        r = await saveAndDeploy(stackName, host, false);
      } catch (err) {
        r = { host: host.value, label: host.label, ok: false, detail: `purge: ${err instanceof Error ? err.message : String(err)}` };
      }
    }
    setResults((cur) => cur.map((x) => (x.host === target.host ? r : x)));
    setBusy(false);
    if (r.ok) onDone?.();
  };

  return (
    <Dialog open={open} onOpenChange={(o) => !o && !busy && onClose()}>
      <DialogContent className="max-w-3xl max-h-[90vh] overflow-y-auto" data-testid="add-stack-dialog">
        <DialogHeader>
          <DialogTitle>Add stack</DialogTitle>
          <DialogDescription>
            Create a new stack from a Compose file and deploy it on the selected hosts. The same file is written to
            every selected host; unreachable hosts are skipped.
          </DialogDescription>
        </DialogHeader>

        <div className="flex flex-col gap-4">
          <div>
            <label htmlFor="add-stack-name" className="mb-1.5 block text-sm font-medium">
              Stack name
            </label>
            <Input
              id="add-stack-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="e.g. watchtower"
              data-testid="add-stack-name"
              aria-invalid={!nameValid}
              disabled={busy}
            />
            {!nameValid && (
              <p className="mt-1 text-xs text-muted-foreground" data-testid="add-stack-name-hint">
                Letters, digits, <code>-</code>, <code>_</code>, <code>.</code> only — same rule the peer enforces.
              </p>
            )}
          </div>

          <div>
            <span className="mb-1.5 block text-sm font-medium">Compose file</span>
            <div className="overflow-hidden rounded-md border" data-testid="add-stack-monaco">
              <Editor
                height="300px"
                language="yaml"
                path={`compose-new-${name.trim() || "stack"}.yaml`}
                theme={theme === "dark" ? "vs-dark" : "light"}
                value={content}
                onChange={(v) => setContent(v ?? "")}
                beforeMount={beforeMountComposeMonaco}
                options={{
                  minimap: { enabled: false },
                  fontSize: 13,
                  lineNumbers: "on",
                  tabSize: 2,
                  insertSpaces: true,
                  detectIndentation: false,
                }}
              />
            </div>
          </div>

          <fieldset>
            <legend className="mb-1.5 text-sm font-medium">Hosts</legend>
            <div className="flex items-center gap-3 pb-2">
              <Checkbox checked={allReachableSelected} onCheckedChange={(v) => toggleAll(v === true)} data-testid="add-stack-host-all" aria-label="Select all reachable hosts" disabled={busy} />
              <span className="text-sm text-muted-foreground">All reachable hosts</span>
            </div>
            <div className="flex max-h-44 flex-col gap-1 overflow-y-auto rounded-md border p-2" data-testid="add-stack-hosts">
              {hosts.map((h) => {
                const isDefault = defaults.has(h.value);
                return (
                  <div key={h.value || "self"} className={`group flex items-center gap-2.5 text-sm ${h.reachable ? "" : "opacity-50"}`}>
                    <label className="flex cursor-pointer items-center gap-2.5">
                      <Checkbox
                        checked={selected.has(h.value)}
                        onCheckedChange={(v) => toggleHost(h.value, v === true)}
                        disabled={!h.reachable || busy}
                        data-testid={`add-stack-host-${h.value || "self"}`}
                        aria-label={`Deploy on ${h.label}`}
                      />
                      <span className="font-medium">{h.label}</span>
                    </label>
                    {h.value === "" && <Badge variant="secondary">self</Badge>}
                    {!h.reachable && <Badge variant="outline">offline</Badge>}
                    {isDefault && (
                      <Badge data-testid={`add-stack-default-badge-${h.value || "self"}`} title="This host is a standing default for new stacks">
                        default
                      </Badge>
                    )}
                    {nameValid && preExisting.has(h.value) && (
                      <Badge variant="secondary" data-testid={`add-stack-exists-${h.value || "self"}`} title="A stack with this name already exists on this host — you'll be asked what to do after submit">
                        exists
                      </Badge>
                    )}
                    {/* Standing-default toggle (session 105 #8):
                        hidden until hover; a default host shows
                        "Unset default" on hover, any other host
                        shows "Set as default". Many hosts allowed. */}
                    <button
                      type="button"
                      onClick={() => toggleDefault(h.value)}
                      disabled={busy || !h.reachable}
                      data-testid={`add-stack-default-${h.value || "self"}`}
                      aria-pressed={isDefault}
                      className="ml-auto rounded px-1.5 py-0.5 text-xs text-muted-foreground opacity-0 transition-opacity hover:bg-accent hover:text-foreground focus:opacity-100 group-hover:opacity-100"
                    >
                      {isDefault ? "Unset default" : "Set as default"}
                    </button>
                  </div>
                );
              })}
            </div>
          </fieldset>

          <fieldset>
            <legend className="mb-1.5 text-sm font-medium">Before Save &amp; Deploy</legend>
            <p className="mb-1 text-xs text-muted-foreground">Automatic (scheduled) backups are not affected.</p>
            <div className="flex flex-col gap-1" role="radiogroup" aria-label="Before Save & Deploy">
              {([
                { value: "compose-only" as const, tid: "add-stack-predeploy-compose-only", label: "Files-only backup first (default)", sub: "Save & Deploy first saves a files-only backup of the stack's files only — no data volumes — then saves and deploys. No question asked." },
                { value: "full" as const, tid: "add-stack-predeploy-full", label: "Full backup first", sub: "Save & Deploy first saves a full backup (files + data volumes), then saves and deploys. Slower on big volumes." },
                { value: "ask" as const, tid: "add-stack-predeploy-ask", label: "Ask every time", sub: "Show the choice dialog on every Save & Deploy." },
                { value: "none" as const, tid: "add-stack-predeploy-none", label: "No backup", sub: "Save & Deploy without saving a backup first. Your edits have no way back through Backups." },
              ]).map((opt) => {
                const selected = predeployBackup === opt.value;
                return (
                  <label key={opt.value} className="inline-flex min-h-10 cursor-pointer items-start gap-2 text-sm">
                    <input
                      type="radio"
                      name="add-stack-predeploy"
                      data-testid={opt.tid}
                      checked={selected}
                      disabled={busy}
                      onChange={() => setPredeployBackup(opt.value)}
                      className="mt-0.5 size-4 shrink-0"
                    />
                    <span className="min-w-0">
                      <span className="font-medium leading-snug">{opt.label}</span>
                      <span className={opt.value === "none" && selected ? "block text-xs leading-snug text-destructive" : "block text-xs leading-snug text-muted-foreground"}>{opt.sub}</span>
                    </span>
                  </label>
                );
              })}
            </div>
          </fieldset>

          <label className="flex items-start gap-2.5 text-sm">
            <Checkbox checked={dontStart} onCheckedChange={(v) => setDontStart(v === true)} data-testid="add-stack-dont-start" className="mt-0.5" disabled={busy} />
            <span>
              <span className="font-medium">Don't start the stack yet</span>
              <span className="block text-xs text-muted-foreground">Create the stack on the hosts but skip the deploy — start it later from the table.</span>
            </span>
          </label>

          {results.length > 0 && (
            <ul className="flex flex-col gap-1.5" data-testid="add-stack-results">
              {results.map((r) => (
                <li key={r.host || "self"} className="flex flex-wrap items-center gap-2 text-sm" data-testid={`add-stack-result-${r.host || "self"}`}>
                  <Badge variant={r.ok ? "default" : "destructive"}>{r.ok ? "ok" : "failed"}</Badge>
                  <span className="font-medium">{r.label}</span>
                  <span className="text-muted-foreground">{r.detail}</span>
                  {r.conflict && !busy && (
                    <span className="flex items-center gap-1.5" data-testid={`add-stack-resolve-${r.host || "self"}`}>
                      <Button size="sm" variant="outline" onClick={() => void resolve(r, "skip")} data-testid={`add-stack-skip-${r.host || "self"}`}>
                        Skip
                      </Button>
                      <Button size="sm" variant="outline" onClick={() => void resolve(r, "overwrite")} data-testid={`add-stack-overwrite-${r.host || "self"}`} title="Replace this host's compose file with the new one">
                        Overwrite
                      </Button>
                      <Button size="sm" variant="destructive" onClick={() => setPendingPurge(r)} data-testid={`add-stack-purge-${r.host || "self"}`} title="Remove this host's existing stack (volumes kept), then create fresh">
                        Purge + recreate
                      </Button>
                    </span>
                  )}
                </li>
              ))}
            </ul>
          )}
          {error && (
            <p className="text-sm text-destructive" data-testid="add-stack-error">
              {error}
            </p>
          )}
        </div>

      <ConfirmDestructive
        open={pendingPurge !== null}
        testId="add-stack-purge-confirm"
        title={`Purge “${name.trim()}” on ${pendingPurge?.label ?? "this host"}?`}
        consequences={[
          `Removes the existing stack “${name.trim()}” on ${pendingPurge?.label ?? "this host"} first, then creates it fresh from the compose in this dialog.`,
          `Named volumes are kept — the old stack's data survives. Its containers and compose file do not.`,
        ]}
        irreversible="This cannot be undone — the removed containers and compose cannot be recovered."
        acknowledgeLabel={`I understand the existing “${name.trim()}” stack on ${pendingPurge?.label ?? "this host"} will be removed and recreated`}
        acknowledgeTestId="add-stack-purge-acknowledge"
        confirmLabel="Purge and recreate"
        confirmTestId="add-stack-purge-confirm-btn"
        onConfirm={() => {
          const target = pendingPurge;
          setPendingPurge(null);
          if (target) void resolve(target, "purge");
        }}
        onCancel={() => setPendingPurge(null)}
      />

        <DialogFooter>
          <Button variant="ghost" onClick={onClose} disabled={busy} data-testid="add-stack-cancel">
            Close
          </Button>
          <Button onClick={() => void submit()} disabled={!canSubmit} data-testid="add-stack-submit">
            {busy ? <Loader2 className="size-4 animate-spin" /> : null}
            {busy ? "Creating…" : "Create stack"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
