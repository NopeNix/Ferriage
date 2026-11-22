import { useCallback, useState } from "react";
import { AlertTriangle, Check, Loader2, Boxes, Trash2, X } from "lucide-react";
import { api } from "../api/client";
import type { PeerMesh, PeerMeshPeer, RemoveResponse } from "../api/types";
import { useLiveTopic } from "../hooks/useLiveTopic";
import { Badge } from "../components/ui/badge";
import { Button } from "../components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "../components/ui/card";
import { OnboardHost } from "../components/OnboardHost";

function fmtTs(ts?: string): string {
  if (!ts) return "—";
  const d = new Date(ts);
  return Number.isNaN(d.getTime()) ? ts : d.toLocaleString();
}

function PeerRow({ peer }: { peer: PeerMeshPeer }) {
  return (
    <li
      data-testid="peer-row"
      data-kind={peer.reachable ? "peer" : "offline"}
      className={`flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md border border-border p-3 ${peer.reachable ? "" : "opacity-70"}`}
    >
      <span className="font-mono text-sm">{peer.peer_id ? `${peer.peer_id.slice(0, 12)}…` : peer.url}</span>
      <span className="text-sm text-muted-foreground">{peer.url}</span>
      {peer.is_ui !== undefined && (
        <Badge variant="secondary">{peer.is_ui ? "ui peer" : "peer"}</Badge>
      )}
      {peer.reachable ? (
        <span className="text-sm text-muted-foreground">
          reachable · {peer.version ?? "—"} · {peer.entries ?? 0} entries · last seen {fmtTs(peer.last_seen)}
        </span>
      ) : (
        <span className="text-sm text-destructive">offline — {peer.error ?? "unreachable"}</span>
      )}
    </li>
  );
}

type RemoveStatus =
  | { kind: "idle" }
  | { kind: "running" }
  | { kind: "done"; result: RemoveResponse }
  | { kind: "error"; message: string };

/** Remove flow (ADR 0016): address + key → optional node
 *  backup → `docker compose down` (volume kept) → mesh
 *  config unlink. Honest steps from the peer. */
export function RemovePeer({ peerUrl, onRemoved }: { peerUrl: string; onRemoved: () => void }) {
  const [address, setAddress] = useState("");
  const [user, setUser] = useState("root");
  const [keyFile, setKeyFile] = useState<File | null>(null);
  const [backup, setBackup] = useState(false);
  const [status, setStatus] = useState<RemoveStatus>({ kind: "idle" });
  const running = status.kind === "running";

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!keyFile) return;
    setStatus({ kind: "running" });
    try {
      const privateKey = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(String(reader.result ?? ""));
        reader.onerror = () => reject(new Error("could not read key file"));
        reader.readAsText(keyFile);
      });
      const result = await api.removeHost({
        address: address.trim(),
        user: user.trim() || undefined,
        privateKey,
        peerUrl: peerUrl || undefined,
        backup,
      });
      if (result.error) {
        setStatus({ kind: "error", message: result.error });
      } else {
        setStatus({ kind: "done", result });
        onRemoved();
      }
    } catch (err) {
      setStatus({ kind: "error", message: err instanceof Error ? err.message : String(err) });
    }
  }

  const steps = status.kind === "done" ? status.result.steps : null;

  return (
    <Card data-testid="remove-peer">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Trash2 className="size-5" /> Remove a peer
        </CardTitle>
        <CardDescription>
          SSH teardown: optional node backup first, then <code className="font-mono">docker compose down</code> — the
          state volume is <strong>kept</strong>. If this peer is in this peer&apos;s mesh config, it is unlinked
          (ADR 0016).
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form onSubmit={(e) => void submit(e)} className="grid gap-3 sm:grid-cols-2">
          <label className="grid gap-1 text-sm">
            <span className="font-medium">Address (host or host:port)</span>
            <input
              className="rounded-md border border-input bg-background px-3 py-2 text-sm"
              placeholder="192.168.1.10 or vps.example.com:22"
              value={address}
              onChange={(e) => setAddress(e.target.value)}
              required
              disabled={running}
              data-testid="remove-address"
            />
          </label>
          <label className="grid gap-1 text-sm">
            <span className="font-medium">SSH user</span>
            <input
              className="rounded-md border border-input bg-background px-3 py-2 text-sm"
              value={user}
              onChange={(e) => setUser(e.target.value)}
              disabled={running}
              data-testid="remove-user"
            />
          </label>
          <label className="grid gap-1 text-sm">
            <span className="font-medium">SSH private key (.pem)</span>
            <input
              type="file"
              accept=".pem,.key"
              className="rounded-md border border-input bg-background px-3 py-2 text-sm"
              onChange={(e) => setKeyFile(e.target.files?.[0] ?? null)}
              required
              disabled={running}
              data-testid="remove-key"
            />
          </label>
          <label className="flex items-center gap-2 text-sm sm:pt-6">
            <input
              type="checkbox"
              className="size-4 accent-current"
              checked={backup}
              onChange={(e) => setBackup(e.target.checked)}
              disabled={running}
              data-testid="remove-backup"
            />
            <span>Back up node before teardown</span>
          </label>
          <div className="sm:col-span-2">
            <Button type="submit" variant="destructive" disabled={running || !address.trim() || !keyFile} data-testid="remove-submit">
              {running ? (
                <>
                  <Loader2 className="size-4 animate-spin" /> Removing…
                </>
              ) : (
                "Remove peer"
              )}
            </Button>
          </div>
        </form>

        {status.kind === "error" && (
          <p data-testid="remove-error" className="mt-4 rounded-lg border border-destructive/50 p-3 text-sm text-destructive">
            {status.message}
          </p>
        )}
        {steps && (
          <ol data-testid="remove-steps" className="mt-4 grid gap-1 text-sm">
            {steps.map((s) => (
              <li key={s.name} className="flex items-center gap-2">
                {s.ok ? <Check className="size-4 text-emerald-600" /> : <X className="size-4 text-destructive" />}
                <span className="font-medium">{s.name}</span>
                {s.detail && <span className="text-muted-foreground">{s.detail}</span>}
              </li>
            ))}
          </ol>
        )}
        {status.kind === "done" && (
          <p data-testid="remove-success" className="mt-4 text-sm text-emerald-600">
            {status.result.address} removed — volume kept{status.result.backup_done ? ", backup done" : ""}
            {status.result.unlinked ? ", unlinked from mesh" : ""}.
          </p>
        )}
      </CardContent>
    </Card>
  );
}

type ConfigStatus =
  | { kind: "idle" }
  | { kind: "saving" }
  | { kind: "saved"; source: string }
  | { kind: "error"; message: string };

/** Mesh config affordance (ADR 0016): the live sync-peer
 *  list, editable as one URL per line. PUT validates
 *  server-side and swaps the list live — no restart. */
export function MeshConfig() {
  const [peers, setPeers] = useState<string[]>([]);
  const [source, setSource] = useState<string>("env");
  const [text, setText] = useState("");
  const [status, setStatus] = useState<ConfigStatus>({ kind: "idle" });
  const saving = status.kind === "saving";

  const load = useCallback(async () => {
    try {
      const cfg = await api.peerConfig();
      setPeers(cfg.sync_peers);
      setSource(cfg.source);
      setText(cfg.sync_peers.join("\n"));
    } catch {
      // Config load failure must not break the page — the
      // mesh table above is the primary view.
    }
  }, []);

  useLiveTopic("stacks", load);

  async function save(e: React.FormEvent) {
    e.preventDefault();
    const list = text
      .split("\n")
      .map((l) => l.trim())
      .filter(Boolean);
    setStatus({ kind: "saving" });
    try {
      const cfg = await api.setPeerConfig(list);
      setPeers(cfg.sync_peers);
      setSource(cfg.source);
      setText(cfg.sync_peers.join("\n"));
      setStatus({ kind: "saved", source: cfg.source });
    } catch (err) {
      setStatus({ kind: "error", message: err instanceof Error ? err.message : String(err) });
    }
  }

  return (
    <Card data-testid="mesh-config">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Boxes className="size-5" /> Mesh config
        </CardTitle>
        <CardDescription>
          This peer&apos;s sync-peer list (one URL per line). Source: <strong>{source}</strong> —{" "}
          {source === "file" ? "file wins over env" : "env seeds until you save"}. Saving swaps the list live, no
          restart (ADR 0016).
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form onSubmit={(e) => void save(e)} className="grid gap-3">
          <label className="grid gap-1 text-sm">
            <span className="font-medium">Sync peers (one URL per line)</span>
            <textarea
              className="min-h-20 rounded-md border border-input bg-background px-3 py-2 font-mono text-sm"
              placeholder="http://peer-b:8080"
              value={text}
              onChange={(e) => setText(e.target.value)}
              disabled={saving}
              data-testid="config-peers"
            />
          </label>
          <div className="flex flex-wrap items-center gap-3">
            <Button type="submit" disabled={saving} data-testid="config-save">
              {saving ? (
                <>
                  <Loader2 className="size-4 animate-spin" /> Saving…
                </>
              ) : (
                "Save mesh config"
              )}
            </Button>
            <span className="text-xs text-muted-foreground" data-testid="config-count">
              {peers.length} configured peer{peers.length === 1 ? "" : "s"}
            </span>
            {status.kind === "saved" && (
              <span data-testid="config-saved" className="text-sm text-emerald-600">
                Saved (source: {status.source}).
              </span>
            )}
          </div>
          {status.kind === "error" && (
            <p data-testid="config-error" className="rounded-lg border border-destructive/50 p-3 text-sm text-destructive">
              {status.message}
            </p>
          )}
        </form>
      </CardContent>
    </Card>
  );
}

/** Mesh → Peer List (5.2.2): the peer list is the mesh
 *  itself — self + one row per configured sync peer from
 *  `GET /peer/mesh` (ADR 0015). A dead peer is an offline
 *  row, never a page error (mesh independence). Onboarding
 *  is the "add a peer" action; removal + mesh config
 *  share the same page. Live topic: `stacks`. */
export function PeerList() {
  const [mesh, setMesh] = useState<PeerMesh | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setMesh(await api.peerMesh());
      setError(null);
    } catch (err) {
      setMesh(null);
      setError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  useLiveTopic("stacks", load);
  const [showActions, setShowActions] = useState(false);

  if (mesh === null && error === null) {
    return (
      <div data-testid="peer-list" className="flex items-center gap-2 text-sm text-muted-foreground">
        <Loader2 className="size-4 animate-spin" /> Loading peers…
      </div>
    );
  }
  if (mesh === null) {
    return (
      <div data-testid="peer-list-error" className="flex items-start gap-3 rounded-lg border border-destructive/50 p-4">
        <AlertTriangle className="mt-0.5 size-5 text-destructive" />
        <div>
          <p className="font-medium">Could not reach the mesh</p>
          <p className="text-sm text-muted-foreground">{error}</p>
          <Button className="mt-3" onClick={() => void load()}>
            Retry
          </Button>
        </div>
      </div>
    );
  }

  const singlePeer = mesh.peers.length === 0;

  return (
    <div data-testid="peer-list" className="space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <h2 className="flex items-center gap-2 text-lg font-semibold">
          <Boxes className="size-5" /> Peer List
        </h2>
        <Badge variant="secondary" data-testid="peer-count">
          {1 + mesh.peers.length} peer{mesh.peers.length === 0 ? "" : "s"}
        </Badge>
        <Button variant="outline" size="sm" className="ml-auto" onClick={() => setShowActions((v) => !v)} data-testid="peer-actions-toggle">
          {showActions ? "Hide peer actions" : "Add / remove a peer"}
        </Button>
      </div>
      <CardDescription>
        Every peer in the mesh — UI peers and normal peers. Data flows peer→UI through the mesh itself; a peer that
        is down degrades its own row to “offline”, never the page.
      </CardDescription>

      <Card>
        <CardHeader>
          <CardTitle>Peers</CardTitle>
          <CardDescription>
            This peer (self) plus one row per configured sync peer, live from <code className="font-mono">GET /peer/mesh</code>.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <ul className="grid gap-2">
            <li data-testid="peer-row" data-kind="self" className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md border border-primary/30 bg-primary/5 p-3">
              <span className="font-mono text-sm">{mesh.self.peer_id.slice(0, 12)}…</span>
              <Badge>this peer</Badge>
              <span className="text-sm text-muted-foreground">
                {mesh.self.version} · {mesh.self.commit} · syncs from {mesh.self.sync_peers.length} configured peer
                {mesh.self.sync_peers.length === 1 ? "" : "s"}
              </span>
            </li>
            {mesh.peers.map((p) => (
              <PeerRow key={p.url} peer={p} />
            ))}
          </ul>
          {singlePeer && (
            <p data-testid="peer-single" className="mt-3 text-sm text-muted-foreground">
              Only this peer — add a peer to form a mesh. Peers join via SSH onboarding below or by setting{" "}
              <code className="font-mono">FERRIAGE_PEER</code> on the peer, or by editing the mesh config.
            </p>
          )}
        </CardContent>
      </Card>

      {showActions && (
        <div className="grid gap-4">
          <OnboardHost />
          <RemovePeer peerUrl={mesh.self.sync_peers[0] ?? ""} onRemoved={() => void load()} />
          <MeshConfig />
        </div>
      )}
    </div>
  );
}
