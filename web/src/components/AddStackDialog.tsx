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
  // Default: deploy everywhere reachable (watchtower-style helpers).
  const [selected, setSelected] = useState<ReadonlySet<string>>(
    () => new Set(hosts.filter((h) => h.reachable).map((h) => h.value)),
  );
  const [dontStart, setDontStart] = useState(false);
  const [busy, setBusy] = useState(false);
  const [results, setResults] = useState<HostResult[]>([]);
  const [error, setError] = useState<string | null>(null);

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

  const toggleAll = (on: boolean) => {
    setSelected(on ? new Set(hosts.filter((h) => h.reachable).map((h) => h.value)) : new Set());
  };

  const allReachableSelected =
    hosts.filter((h) => h.reachable).length > 0 &&
    hosts.filter((h) => h.reachable).every((h) => selected.has(h.value));

  const submit = async () => {
    if (!canSubmit) return;
    const stackName = name.trim();
    setBusy(true);
    setError(null);
    setResults([]);
    const out: HostResult[] = [];
    let anyOk = false;
    for (const host of hosts.filter((h) => selected.has(h.value))) {
      const label = host.label;
      try {
        await api.saveCompose(stackName, content, host.value || undefined);
      } catch (err) {
        out.push({ host: host.value, label, ok: false, detail: `create: ${err instanceof Error ? err.message : String(err)}` });
        continue;
      }
      if (dontStart) {
        out.push({ host: host.value, label, ok: true, detail: "created, not started" });
        anyOk = true;
        continue;
      }
      try {
        await api.deploy(stackName, host.value || undefined);
        out.push({ host: host.value, label, ok: true, detail: "created + deployed" });
        anyOk = true;
      } catch (err) {
        out.push({ host: host.value, label, ok: false, detail: `created, deploy failed: ${err instanceof Error ? err.message : String(err)}` });
      }
    }
    setResults(out);
    setBusy(false);
    if (anyOk) onDone?.();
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
              {hosts.map((h) => (
                <label key={h.value || "self"} className={`flex items-center gap-2.5 text-sm ${h.reachable ? "" : "opacity-50"}`}>
                  <Checkbox
                    checked={selected.has(h.value)}
                    onCheckedChange={(v) => toggleHost(h.value, v === true)}
                    disabled={!h.reachable || busy}
                    data-testid={`add-stack-host-${h.value || "self"}`}
                    aria-label={`Deploy on ${h.label}`}
                  />
                  <span className="font-medium">{h.label}</span>
                  {h.value === "" && <Badge variant="secondary">self</Badge>}
                  {!h.reachable && <Badge variant="outline">offline</Badge>}
                </label>
              ))}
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
                <li key={r.host || "self"} className="flex items-center gap-2 text-sm" data-testid={`add-stack-result-${r.host || "self"}`}>
                  <Badge variant={r.ok ? "default" : "destructive"}>{r.ok ? "ok" : "failed"}</Badge>
                  <span className="font-medium">{r.label}</span>
                  <span className="text-muted-foreground">{r.detail}</span>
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
