import { useEffect, useMemo, useState } from "react";
import Editor from "@monaco-editor/react";
import {
  AlertTriangle,
  ArrowRight,
  Ban,
  Bell,
  Camera,
  Check,
  Container,
  Copy,
  Database,
  FileCode2,
  FileText,
  Files,
  HardDrive,
  HeartPulse,
  KeyRound,
  Loader2,
  MoveRight,
  PackageOpen,
  RefreshCw,
  RotateCcw,
  Server,
} from "lucide-react";
import { api } from "../api/client";
import type { MigratePreviewItem, MigrationSettings, PeerMeshStacks } from "../api/types";
import { useTheme } from "../hooks/useTheme";
import { beforeMountComposeMonaco } from "../lib/composeMonaco";
import { classifyAdoptedComposeError, migrateUnavailableCopy } from "../lib/adoptedCompose";
import { cn } from "../lib/utils";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { Checkbox } from "./ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "./ui/dialog";
import { ConfirmDestructive } from "./ConfirmDestructive";
import type { MeshStackRow } from "./StacksTable";

export interface MigrateTarget {
  value: string;
  label: string;
  reachable: boolean;
}

/** Display-short peer label (session 442): full 64-hex peer ids /
 *  peer URLs overflow the 412px dialog (441: scrollW 500 > 394).
 *  Anything URL-ish or longer than 16 chars collapses to its first
 *  8 chars + ellipsis; short hostnames pass through untouched.
 *  Wire values (target `value`) never change — display only, and
 *  callers keep the full label in `title`. */
export function shortPeerLabel(label: string): string {
  if (/^[0-9a-f]{16,}$/i.test(label)) return `${label.slice(0, 8)}…`;
  try {
    const u = new URL(label);
    const host = u.hostname || label;
    return /^[0-9a-f]{16,}$/i.test(host) ? `${host.slice(0, 8)}…` : host;
  } catch {
    return label.length > 16 ? `${label.slice(0, 8)}…` : label;
  }
}

export function migrateTargets(mesh: PeerMeshStacks): MigrateTarget[] {
  const targets: MigrateTarget[] = [{ value: "", label: "this peer (self)", reachable: true }];
  for (const peer of mesh.peers) {
    const host = peer.hostname && peer.hostname.length > 2 ? peer.hostname : peer.url;
    targets.push({ value: peer.url, label: host, reachable: peer.reachable });
  }
  const hasRemote = mesh.peers.length > 0;
  return hasRemote ? targets : targets.slice(1);
}

const DEFAULTS: MigrationSettings = {
  include_volumes: true,
  stop_before_snapshot: true,
  source_action: "move-stop",
  remove_source_only_if_healthy: true,
  start_mode: "preserve",
  pull_images: true,
  verify_render: true,
  backup_source_first: false,
  notify: true,
  overwrite_volumes: false,
  overwrite_stack: false,
};

/* Compact checkbox chip for the settings strip. data-testid sits on the
   Radix checkbox button (same node the tests click) while the chip label
   stays clickable via the wrapping label. */
function Chip({ label, title, checked, onChange, testId, danger }: { label: string; title?: string; checked: boolean; onChange: (v: boolean) => void; testId: string; danger?: boolean }) {
  return (
    <label
      title={title}
      className={cn(
        "inline-flex min-h-6 cursor-pointer items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs leading-none transition-colors max-md:min-h-10 max-md:py-2 [@media(pointer:coarse)]:min-h-10",
        danger ? "border-amber-500/60 bg-amber-500/10 font-medium text-amber-900 dark:text-amber-200" : "border-border bg-background text-foreground hover:bg-accent",
        !checked && "text-muted-foreground",
      )}
    >
      <Checkbox checked={checked} onCheckedChange={(v) => onChange(v === true)} data-testid={testId} className="size-3.5" />
      <span>{label}</span>
    </label>
  );
}

/* Segmented radio group (source action / start mode). */
function SegGroup<T extends string>({ legend, options, value, onChange, name, testIdPrefix, activeClass }: {
  legend: string;
  options: readonly (readonly [T, string, string])[];
  value: T;
  onChange: (v: T) => void;
  name: string;
  testIdPrefix: string;
  activeClass?: string;
}) {
  return (
    <div className="flex items-center gap-1.5" role="group" aria-label={legend}>
      <span className="text-[11px] font-medium uppercase tracking-wide text-muted-foreground">{legend}</span>
      <div className="inline-flex items-center rounded-full border bg-muted/40 p-0.5">
        {options.map(([v, short, full]) => {
          const active = value === v;
          return (
            <label
              key={v}
              title={full}
              className={cn(
                "inline-flex min-h-6 cursor-pointer items-center rounded-full px-2.5 py-1 text-xs leading-none transition-colors max-md:min-h-10 [@media(pointer:coarse)]:min-h-10",
                active ? cn("bg-background font-medium shadow-sm", activeClass) : "text-muted-foreground hover:text-foreground",
              )}
            >
              <input type="radio" name={name} value={v} checked={active} onChange={() => onChange(v)} data-testid={`${testIdPrefix}-${v}`} className="sr-only" />
              <span>{short}</span>
            </label>
          );
        })}
      </div>
    </div>
  );
}

function ChangedDot() {
  return <span className="size-1.5 shrink-0 rounded-full bg-amber-500" aria-hidden />;
}

/* One dense comparison row. Icon 14px (size-3.5), label left, value right;
   changed rows get a subtle amber wash + dot on both sides. */
function Row({ icon, label, value, changed, testId }: { icon: React.ReactNode; label: string; value: React.ReactNode; changed?: boolean; testId?: string }) {
  return (
    <li data-testid={testId} className={cn("flex items-center gap-2 px-2.5 py-1 text-xs", changed ? "bg-amber-500/10 text-foreground" : "text-muted-foreground")}>
      <span className="shrink-0" aria-hidden>{icon}</span>
      {changed && <ChangedDot />}
      <span className="shrink-0 font-medium text-foreground/80">{label}</span>
      <span className="min-w-0 flex-1 truncate text-right">{value}</span>
    </li>
  );
}

const VOL_BADGE: Record<string, { cls: string; text: string }> = {
  create: { cls: "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300", text: "create" },
  overwrite: { cls: "bg-amber-500/20 text-amber-800 dark:text-amber-200", text: "overwrite" },
  "skip-conflict": { cls: "bg-muted text-muted-foreground", text: "conflict" },
  "skip-excluded": { cls: "bg-muted text-muted-foreground", text: "excluded" },
};

function formatBytes(n: number): string {
  if (!n || n <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let v = n;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
  return `${v >= 10 || i === 0 ? Math.round(v) : v.toFixed(1)} ${units[i]}`;
}

function StackSections({ item, row, side, editorDirty }: { item: MigratePreviewItem | undefined; row: MeshStackRow; side: "current" | "target"; editorDirty: boolean }) {
  const isTarget = side === "target";
  const origin = row.stack.origin ?? item?.origin ?? "adopted";
  const services = (row.stack.services ?? []).map((s) => s.name).filter(Boolean);
  const files = item?.files ?? [];
  const otherFiles = files.filter((f) => f !== "compose.yaml" && f !== ".env");
  const hasEnv = files.includes(".env");
  const volumes = item?.volumes ?? [];
  const skipped = item?.skipped_volumes ?? [];
  const notes = item?.notes ?? [];
  const prefix = isTarget ? "migrate-target" : "migrate-current";
  const sha = item?.compose_sha256 ? item.compose_sha256.slice(0, 8) : null;
  return (
    <div className={cn("overflow-hidden rounded-lg border", !isTarget && "bg-muted/20")}>
      <p className="flex items-center gap-1.5 border-b bg-background/60 px-2.5 py-1.5 text-xs font-medium">
        <PackageOpen className="size-3.5 shrink-0" aria-hidden />
        <span className="truncate">{row.stack.name}</span>
        {origin === "adopted" ? <Badge variant="secondary" className="px-1.5 py-0 text-[10px]">external</Badge> : <Badge variant="outline" className="px-1.5 py-0 text-[10px]">managed</Badge>}
        <span className="ml-auto min-w-0 truncate font-normal text-muted-foreground" title={row.host}>{shortPeerLabel(row.host)}</span>
      </p>
      {item?.error ? (
        isTarget ? (
          classifyAdoptedComposeError(item.error) ? (
            <ul className="divide-y divide-border/60">
              <Row icon={<Server className="size-3.5" />} label="Target" value={item.target_exists ? "already exists on target" : "new stack"} changed={item.target_exists} testId="migrate-target-exists" />
            </ul>
          ) : <p className="px-2.5 py-1.5 text-xs text-muted-foreground">—</p>
        ) : classifyAdoptedComposeError(item.error) ? (
          <p data-testid="migrate-item-unavailable" role="alert" className="m-2 flex items-start gap-2 rounded-md border border-amber-500/50 bg-amber-500/10 p-2 text-xs text-amber-900 dark:text-amber-200">
            <AlertTriangle className="mt-px size-3.5 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden />
            <span>{migrateUnavailableCopy(classifyAdoptedComposeError(item.error)!)}</span>
          </p>
        ) : <p data-testid="migrate-item-error" className="m-2 rounded-md border border-destructive/50 bg-destructive/5 p-2 text-xs text-destructive">{item.error}</p>
      ) : (
        <ul className="divide-y divide-border/60">
          <Row
            icon={<FileCode2 className="size-3.5" />}
            label="Compose"
            value={<>{"compose.yaml"}{sha && <span className="ml-1.5 font-mono text-[10px] text-muted-foreground">·{sha}</span>}{isTarget && editorDirty ? <span data-testid="migrate-compose-edited" className="ml-1.5 inline-flex items-center gap-1 font-medium text-amber-600 dark:text-amber-300"><span className="size-1.5 rounded-full bg-amber-500" aria-hidden />edited</span> : null}</>}
            changed={isTarget && editorDirty}
            testId={`${prefix}-compose`}
          />
          <Row icon={<Container className="size-3.5" />} label="Services" value={services.length ? services.join(", ") : "—"} testId={`${prefix}-services`} />
          {volumes.map((v) => {
            const changed = isTarget && (v.action === "overwrite" || v.action === "skip-conflict");
            const full = v.full && v.full !== v.name ? v.full : v.name;
            const badge = VOL_BADGE[v.action];
            const value = isTarget ? (
              <span className="inline-flex items-center gap-1.5">
                <span className="truncate">{full}</span>
                {badge && <span className={cn("shrink-0 rounded px-1 py-px text-[10px] font-medium leading-none", badge.cls)}>{v.action === "skip-conflict" ? "conflict — will refuse" : badge.text}</span>}
                <span className="shrink-0 text-[10px] text-muted-foreground">{formatBytes(v.bytes)}</span>
              </span>
            ) : (
              <>
                {full}
                {v.action === "skip-excluded" && <span className="text-muted-foreground"> — excluded</span>}
                <span className="ml-1.5 shrink-0 text-[10px] text-muted-foreground">{formatBytes(v.bytes)}</span>
              </>
            );
            return <Row key={v.name} icon={isTarget ? <HardDrive className="size-3.5" /> : <Database className="size-3.5" />} label="Volume" value={value} changed={changed} testId={isTarget ? `migrate-target-volume-${v.full ?? v.name}` : `migrate-current-volume-${v.full ?? v.name}`} />;
          })}
          {skipped.map((v) => (
            <Row key={v.name} icon={<AlertTriangle className="size-3.5" />} label="Skipped" value={<>{v.name} — {v.reason}{isTarget ? ": won't move" : ""}</>} changed testId={`${prefix}-skipped-${v.name}`} />
          ))}
          {otherFiles.map((f) => <Row key={f} icon={<Files className="size-3.5" />} label="File" value={f} testId={isTarget ? `migrate-target-file-${f}` : `migrate-current-file-${f}`} />)}
          {hasEnv && <Row icon={<KeyRound className="size-3.5" />} label=".env" value=".env — moves as-is (contents not shown)" testId={`${prefix}-env`} />}
          {isTarget && item && <Row icon={<Server className="size-3.5" />} label="Target" value={item.target_exists ? "already exists on target" : "new stack"} changed={item.target_exists} testId="migrate-target-exists" />}
          {item && files.length === 0 && !hasEnv && otherFiles.length === 0 && <Row icon={<FileText className="size-3.5" />} label="Files" value="—" testId={`${prefix}-files`} />}
        </ul>
      )}
      {notes.length > 0 && (
        <div className="border-t px-2.5 py-1.5">
          {notes.map((n) => (
            <p key={n} data-testid={`migrate-note-${isTarget ? "target" : "current"}`} className="flex items-start gap-1.5 text-[11px] leading-snug text-muted-foreground">
              <AlertTriangle className="mt-px size-3 shrink-0" aria-hidden /> <span>{n}</span>
            </p>
          ))}
        </div>
      )}
    </div>
  );
}

/* Session 430: the inline ConfirmBars became the shared ConfirmDestructive
   modal (see ConfirmDestructive.tsx). Toggling a destructive setting ON
   opens the modal; confirming records consent; cancelling reverts the
   toggle. Submit stays blocked until consent (unchanged semantics). */
type PendingConfirm = "full" | "overwrite" | "overwrite-stack" | null;

export function MigrateDialog({ open, rows, mesh, onClose, onStarted }: { open: boolean; rows: MeshStackRow[]; mesh: PeerMeshStacks; onClose: () => void; onStarted: (id: string) => void }) {
  const targets = useMemo(() => migrateTargets(mesh), [mesh]);
  const { resolved: theme } = useTheme();
  const [target, setTarget] = useState("");
  const [settings, setSettings] = useState<MigrationSettings>(DEFAULTS);
  const [confirmFull, setConfirmFull] = useState(false);
  const [confirmOverwrite, setConfirmOverwrite] = useState(false);
  const [confirmOverwriteStack, setConfirmOverwriteStack] = useState(false);
  // Which destructive-confirm modal is currently open (430). The setting is
  // applied only on confirm; cancel reverts to the previous value.
  const [pendingConfirm, setPendingConfirm] = useState<PendingConfirm>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [preview, setPreview] = useState<MigratePreviewItem[] | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);
  const [previewError, setPreviewError] = useState<string | null>(null);
  const [previewNonce, setPreviewNonce] = useState(0);
  const [edits, setEdits] = useState<Record<string, string>>({});
  const [activeStack, setActiveStack] = useState<string | null>(null);
  const set = (patch: Partial<MigrationSettings>) => setSettings((s) => ({ ...s, ...patch }));
  const isFull = settings.source_action === "move-full";
  const wantsOverwrite = settings.overwrite_volumes === true;
  const wantsOverwriteStack = settings.overwrite_stack === true;
  // WP-7 §3.4.4/§3.4.6: paste-eligible items (adopted-unreadable)
  // count for target-exists confirms like readable items, and
  // block Start only until pasted. Non-paste errors block always.
  const pasteEligible = (i: MigratePreviewItem) => !!i.error && classifyAdoptedComposeError(i.error) !== null;
  const pasteOf = (name: string) => edits[name] ?? "";
  const anyTargetExists = (preview ?? []).some((i) => i.target_exists && (!i.error || pasteEligible(i)));
  const blockingItem = (preview ?? []).find((i) => !!i.error && (!pasteEligible(i) || pasteOf(i.stack).trim() === ""));
  const anyItemError = !!blockingItem;
  const pasteBlockedNames = (preview ?? []).filter((i) => pasteEligible(i) && pasteOf(i.stack).trim() === "").map((i) => i.stack);
  const rowsKey = rows.map((r) => `${r.stack.name}|${r.peerUrl ?? ""}|${r.stack.origin ?? ""}`).join(";");

  useEffect(() => { setActiveStack((cur) => (cur && rows.some((r) => r.stack.name === cur) ? cur : rows[0]?.stack.name ?? null)); }, [rows, rowsKey]);

  useEffect(() => {
    if (!open) return;
    if (rows.length === 0) { setPreview([]); return; }
    let cancelled = false;
    setPreviewLoading(true);
    setPreviewError(null);
    api.migratePreview(rows.map((r) => ({ stack: r.stack.name, peer: r.peerUrl ?? "", origin: r.stack.origin ?? "adopted" })), target, { includeVolumes: settings.include_volumes, overwriteVolumes: wantsOverwrite })
      .then((res) => {
        if (cancelled) return;
        setPreview(res.items ?? []);
        setPreviewLoading(false);
        setEdits((prev) => {
          const next: Record<string, string> = {};
          for (const item of res.items ?? []) if (prev[item.stack] !== undefined && prev[item.stack] !== item.compose) next[item.stack] = prev[item.stack];
          return next;
        });
      })
      .catch((err) => { if (cancelled) return; setPreview(null); setPreviewLoading(false); setPreviewError(err instanceof Error ? err.message : String(err)); });
    return () => { cancelled = true; };
  }, [open, target, settings.include_volumes, wantsOverwrite, rowsKey, previewNonce]);

  const previewByStack = useMemo(() => { const m = new Map<string, MigratePreviewItem>(); for (const i of preview ?? []) m.set(i.stack, i); return m; }, [preview]);
  const activeName = activeStack && rows.some((r) => r.stack.name === activeStack) ? activeStack : rows[0]?.stack.name;
  const activeItem = activeName ? previewByStack.get(activeName) : undefined;
  const activeEdit = activeName ? edits[activeName] : undefined;
  const activeDirty = !!activeItem && activeEdit !== undefined && activeEdit !== activeItem.compose;
  const activeComposeValue = activeItem ? (activeDirty ? activeEdit! : activeItem.compose) : "";
  const submitOk = !busy && rows.length > 0 && !previewLoading && preview !== null && !previewError && !anyItemError && pendingConfirm === null && (!isFull || confirmFull) && (!wantsOverwrite || confirmOverwrite) && (!wantsOverwriteStack || !anyTargetExists || confirmOverwriteStack) && targets.some((t) => t.value === target && t.reachable);

  const submit = async () => {
    setBusy(true); setError(null);
    try {
      const res = await api.startMigration(rows.map((r) => {
        const item = previewByStack.get(r.stack.name);
        const edited = edits[r.stack.name];
        const base = { stack: r.stack.name, peer: r.peerUrl ?? "", origin: r.stack.origin ?? "adopted" };
        return item && edited !== undefined && edited !== item.compose ? { ...base, compose_override: edited } : base;
      }), target, settings);
      onStarted(res.id); onClose();
    } catch (err) { setError(err instanceof Error ? err.message : String(err)); } finally { setBusy(false); }
  };

  const targetLabel = targets.find((t) => t.value === target)?.label ?? "target";
  const sourceLabel = rows[0]?.host ?? "source";
  const shortTargetLabel = shortPeerLabel(targetLabel);
  const shortSourceLabel = shortPeerLabel(sourceLabel);
  const stackNames = rows.map((r) => r.stack.name).join(", ");

  // 430 modal open/confirm/cancel plumbing. The setting is applied only on
  // confirm, so cancel needs no revert — except the segment radio, which
  // already flipped visually when clicked: cancel restores the previous
  // source_action (remembered on open), never a guessed default.
  const [prevSourceAction, setPrevSourceAction] = useState<MigrationSettings["source_action"]>("move-stop");
  const openConfirm = (kind: Exclude<PendingConfirm, null>) => {
    if (kind === "full") setPrevSourceAction(settings.source_action === "move-full" ? "move-stop" : settings.source_action);
    setPendingConfirm(kind);
  };
  const confirmPending = () => {
    if (pendingConfirm === "full") { set({ source_action: "move-full" }); setConfirmFull(true); }
    else if (pendingConfirm === "overwrite") { set({ overwrite_volumes: true }); setConfirmOverwrite(true); }
    else if (pendingConfirm === "overwrite-stack") { set({ overwrite_stack: true }); setConfirmOverwriteStack(true); }
    setPendingConfirm(null);
  };
  const cancelPending = () => {
    if (pendingConfirm === "full") { set({ source_action: prevSourceAction }); setConfirmFull(false); }
    else if (pendingConfirm === "overwrite") { set({ overwrite_volumes: false }); setConfirmOverwrite(false); }
    else if (pendingConfirm === "overwrite-stack") { set({ overwrite_stack: false }); setConfirmOverwriteStack(false); }
    setPendingConfirm(null);
  };
  // Concrete names for the modal consequence lists (never boilerplate when
  // the plan already names the volumes / stacks involved).
  const conflictVolumeNames = [...new Set((preview ?? []).flatMap((i) => (i.volumes ?? []).filter((v) => v.action === "skip-conflict" || v.action === "overwrite").map((v) => v.full ?? `${i.stack}_${v.name}`)))];
  const sourceVolumeNames = [...new Set((preview ?? []).flatMap((i) => (i.volumes ?? []).map((v) => v.full ?? `${i.stack}_${v.name}`)))];
  const existingTargetStacks = (preview ?? []).filter((i) => i.target_exists && (!i.error || pasteEligible(i))).map((i) => i.stack);

  const statusText = previewLoading
    ? "Loading plan from peers…"
    : previewError
      ? previewError
      : error
        ? error
        : pasteBlockedNames.length > 0 && !(preview ?? []).some((i) => !!i.error && !pasteEligible(i))
          ? `Paste the compose contents for ${pasteBlockedNames[0]} to enable Start \u2014 or restore the file on the source host.`
          : anyItemError
            ? (preview ?? []).find((i) => i.error)?.error ?? "A stack could not be read on the source."
            : !target
            ? "Pick a target host to start."
            : wantsOverwrite && !confirmOverwrite
              ? "Confirm overwriting target volumes to enable Start."
              : isFull && !confirmFull
                ? "Confirm deleting the source volumes to enable Start."
                : wantsOverwriteStack && anyTargetExists && !confirmOverwriteStack
                  ? "Confirm overwriting the existing target stack to enable Start."
                  : activeDirty
                    ? "Compose edited — exactly this text lands on the target."
                    : "Ready — the planned compose lands on the target.";

  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        data-testid="migrate-dialog"
        className="flex h-[94dvh] max-h-[94dvh] w-[96vw] max-w-[1400px] flex-col gap-0 overflow-hidden rounded-xl p-0 shadow-2xl max-md:h-[100dvh] max-md:max-h-[100dvh] max-md:w-[100dvw] max-md:max-w-[100dvw] max-md:rounded-none lg:overflow-hidden"
      >
        {/* Header: title, route strip, target picker */}
        <div className="shrink-0 border-b px-5 pb-3 pt-4 max-md:px-3">
          <div className="flex flex-wrap items-start gap-x-4 gap-y-2">
            <div className="min-w-0">
              <DialogTitle className="text-base">Migrate stack{rows.length === 1 ? "" : "s"}</DialogTitle>
              <p className="mt-0.5 truncate text-sm font-medium text-foreground" data-testid="migrate-rows">{stackNames}</p>
              <DialogDescription className="text-xs">Runs on this peer, peer-to-peer — closing this tab does not stop it. Progress lands on <strong>Stacks → Migrations</strong>.</DialogDescription>
            </div>
            <div className="ml-auto flex min-w-0 flex-wrap items-center gap-2" data-testid="migrate-targets">
              <span className="hidden min-w-0 items-center gap-1.5 text-xs text-muted-foreground sm:flex" title={`${sourceLabel} → ${targetLabel}`}>
                <Server className="size-3.5 shrink-0" aria-hidden /> <span className="truncate">{shortSourceLabel}</span>
                <ArrowRight className="size-3.5 shrink-0" aria-hidden />
                <span className="truncate font-medium text-foreground">{shortTargetLabel}</span>
              </span>
              <span className="text-[11px] font-medium uppercase tracking-wide text-muted-foreground">Target host</span>
              <div className="inline-flex max-w-full flex-wrap items-center gap-1">
                {targets.map((t) => (
                  <label
                    key={t.value || "self"}
                    className={cn(
                      "inline-flex min-h-6 cursor-pointer items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs leading-none transition-colors max-md:min-h-10 max-md:py-2 [@media(pointer:coarse)]:min-h-10",
                      target === t.value ? "border-primary bg-primary font-medium text-primary-foreground" : "border-border bg-background hover:bg-accent",
                      !t.reachable && "cursor-not-allowed opacity-50",
                    )}
                    title={!t.reachable ? `offline — ${t.label}` : t.label}
                  >
                    <input type="radio" name="migrate-target" value={t.value} checked={target === t.value} disabled={!t.reachable} onChange={() => setTarget(t.value)} data-testid={`migrate-target-${t.value || "self"}`} className="sr-only" />
                    <span className="truncate">{t.value === "self" ? t.label : shortPeerLabel(t.label)}</span>
                    {!t.reachable && <Badge variant="destructive" className="px-1 py-0 text-[10px]">offline</Badge>}
                  </label>
                ))}
              </div>
            </div>
          </div>
        </div>

        {rows.length === 0 ? (
          <p className="px-5 py-4 text-sm text-muted-foreground" data-testid="migrate-empty">No stacks selected</p>
        ) : (
          <>
            {/* Scrollable middle only below lg / on short viewports; at lg+ the
                fixed-height flex column pins every zone in view. */}
            <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-5 py-3 max-md:px-3 lg:overflow-hidden">
              {previewLoading && <p className="flex shrink-0 items-center gap-2 text-xs text-muted-foreground" data-testid="migrate-preview-loading"><Loader2 className="size-3.5 animate-spin" /> Loading plan from peers…</p>}
              {previewError && (
                <div data-testid="migrate-preview-error" className="flex shrink-0 flex-wrap items-center gap-2 rounded-lg border border-destructive/50 bg-destructive/5 px-3 py-2 text-xs text-destructive">
                  <span className="min-w-0 flex-1">{previewError}</span>
                  <Button type="button" variant="outline" size="sm" className="h-6 px-2 text-xs" data-testid="migrate-preview-retry" onClick={() => setPreviewNonce((n) => n + 1)}>Retry</Button>
                </div>
              )}

              {/* Comparison: two mirrored columns */}
              <div className="grid shrink-0 gap-3 lg:grid-cols-2">
                <section aria-label={`Current stack on ${sourceLabel}`} data-testid="migrate-current" className="grid content-start gap-2">
                  <h3 className="flex min-w-0 items-center gap-1.5 text-xs font-semibold uppercase tracking-wide text-muted-foreground" title={sourceLabel}><Server className="size-3.5 shrink-0" aria-hidden /> <span className="truncate">Current — {shortSourceLabel}</span></h3>
                  {rows.map((r) => <StackSections key={r.key} item={previewByStack.get(r.stack.name)} row={r} side="current" editorDirty={false} />)}
                </section>
                <section aria-label={`Target stack on ${targetLabel}`} data-testid="migrate-target" className="grid content-start gap-2">
                  <h3 className="flex min-w-0 items-center gap-1.5 text-xs font-semibold uppercase tracking-wide text-primary" title={targetLabel}><Server className="size-3.5 shrink-0" aria-hidden /> <span className="truncate">Target — {shortTargetLabel}</span></h3>
                  {rows.map((r) => <StackSections key={r.key} item={previewByStack.get(r.stack.name)} row={r} side="target" editorDirty={edits[r.stack.name] !== undefined && edits[r.stack.name] !== (previewByStack.get(r.stack.name)?.compose ?? "")} />)}
                  <p className="flex items-center gap-1.5 px-0.5 text-[11px] text-muted-foreground"><Ban className="size-3 shrink-0" aria-hidden /> Networks and secrets objects are not migrated — they stay as compose text only.</p>
                </section>
              </div>

              {/* Editor pane: fills the remaining height at lg+ */}
              {activeItem && (!activeItem.error || pasteEligible(activeItem)) ? (
                <div className="flex min-h-[220px] flex-1 flex-col gap-1.5 lg:min-h-0" data-testid="migrate-compose-editor-pane">
                  <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                    <span className="flex items-center gap-1.5 text-xs font-semibold uppercase tracking-wide"><FileCode2 className="size-3.5" aria-hidden /> {pasteEligible(activeItem) ? "Target compose \u2014 paste this stack's compose contents" : "Target compose"}</span>
                    <span className="text-[11px] text-muted-foreground">{pasteEligible(activeItem) ? "The source file can't be read, so nothing is pre-filled. Paste the compose contents \u2014 exactly this text lands on the target." : "Exactly this text lands on the target"}</span>
                    {activeDirty && (
                      <span data-testid="migrate-compose-edited-hint" className="inline-flex items-center gap-1 text-[11px] font-medium text-amber-600 dark:text-amber-300">
                        <span className="size-1.5 rounded-full bg-amber-500" aria-hidden /> edited
                      </span>
                    )}
                    {rows.length > 1 && (
                      <span className="ml-auto inline-flex items-center gap-1" data-testid="migrate-stack-switcher">
                        {rows.map((r) => (
                          <button key={r.key} type="button" onClick={() => setActiveStack(r.stack.name)} aria-pressed={r.stack.name === activeName} className={cn("rounded-full border px-2 py-0.5 text-[11px] leading-none transition-colors", r.stack.name === activeName ? "border-primary bg-primary font-medium text-primary-foreground" : "border-border bg-background text-muted-foreground hover:bg-accent hover:text-foreground")}>
                            {r.stack.name}
                          </button>
                        ))}
                      </span>
                    )}
                    {activeDirty && !pasteEligible(activeItem) && (
                      <Button type="button" variant="ghost" size="sm" className="h-6 px-2 text-xs" data-testid="migrate-reset-compose" onClick={() => setEdits((e) => { const n = { ...e }; delete n[activeName!]; return n; })}>
                        <RotateCcw className="size-3" /> Reset to planned compose
                      </Button>
                    )}
                  </div>
                  <div className="min-h-0 flex-1 overflow-hidden rounded-lg border [&_.monaco-editor]:!rounded-none" data-testid="migrate-compose-monaco">
                    <Editor height="100%" language="yaml" path={`compose-migrate-${activeItem.stack}-target.yaml`} theme={theme === "dark" ? "vs-dark" : "light"} value={activeComposeValue} onChange={(v) => { if (activeName) setEdits((e) => ({ ...e, [activeName]: v ?? "" })); }} beforeMount={beforeMountComposeMonaco} options={{ minimap: { enabled: false }, fontSize: 13, lineNumbers: "on", tabSize: 2, insertSpaces: true, detectIndentation: false }} />
                  </div>
                </div>
              ) : activeItem?.error ? (
                <p data-testid="migrate-compose-editor-pane" className="flex shrink-0 items-start gap-2 rounded-lg border border-destructive/50 bg-destructive/5 p-3 text-xs text-destructive">
                  <AlertTriangle className="mt-px size-3.5 shrink-0" aria-hidden /> <span>{activeItem.error}</span>
                </p>
              ) : null}
            </div>

            {/* Settings strip: one compact wrapping row, always visible */}
            <div className="shrink-0 border-t bg-muted/20 px-5 py-2.5" data-testid="migrate-settings">
              <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
                <SegGroup
                  legend="Source"
                  name="migrate-source-action"
                  value={settings.source_action}
                  onChange={(v) => { if (v === "move-full") openConfirm("full"); else { set({ source_action: v }); if (settings.source_action === "move-full") setConfirmFull(false); } }}
                  testIdPrefix="migrate-source"
                  activeClass={settings.source_action === "move-full" ? "bg-destructive text-destructive-foreground" : undefined}
                  options={[
                    ["copy", "Copy", "Copy — source untouched, still running"],
                    ["move-stop", "Move (stop)", "Move (stop) — source stopped, state + volumes kept"],
                    ["move-full", "Move (full)", "Move (full) — down -v: source volumes deleted"],
                  ]}
                />
                <SegGroup
                  legend="Start"
                  name="migrate-start-mode"
                  value={settings.start_mode}
                  onChange={(v) => set({ start_mode: v })}
                  testIdPrefix="migrate-start"
                  options={[
                    ["never", "Never", "Never start — import only"],
                    ["preserve", "Preserve", "Preserve source state — running → deploy, stopped → import only"],
                    ["always", "Always", "Always start (health-gated deploy)"],
                  ]}
                />
                <span className="hidden h-5 w-px bg-border md:block" aria-hidden />
                <Chip label="Volumes" title="Include volume data. Off = compose-only; the target gets fresh empty volumes." checked={settings.include_volumes} onChange={(v) => set({ include_volumes: v })} testId="migrate-include-volumes" />
                <Chip label="Stop first" title="Stop source before taking the copy. Off = live copy — databases may be inconsistent." checked={settings.stop_before_snapshot} onChange={(v) => set({ stop_before_snapshot: v })} testId="migrate-stop-before" />
                <Chip label="Only if healthy" title="Only remove source if target is healthy. A failed health gate leaves the source up." checked={settings.remove_source_only_if_healthy} onChange={(v) => set({ remove_source_only_if_healthy: v })} testId="migrate-only-if-healthy" />
                <Chip label="Verify render" title="Check the compose file renders on the target. Renders only; catches bad YAML / env / extends. Starts nothing." checked={settings.verify_render === true} onChange={(v) => set({ verify_render: v })} testId="migrate-verify-render" />
                <Chip label="Pull images" title="Pull images on the target. Downloads every image; catches missing/private images. Starts nothing." checked={settings.pull_images} onChange={(v) => set({ pull_images: v })} testId="migrate-pull-images" />
                <Chip label="Backup source" title="Save a backup of the source stack before migrating, kept on this host as a way back if the move goes wrong." checked={settings.backup_source_first} onChange={(v) => set({ backup_source_first: v })} testId="migrate-backup-first" />
                <label className="inline-flex min-h-6 cursor-pointer items-center gap-1.5 text-xs text-muted-foreground max-md:min-h-10 [@media(pointer:coarse)]:min-h-10" title="Notify on completion">
                  <Bell className="size-3.5" aria-hidden />
                  <Checkbox checked={settings.notify} onCheckedChange={(v) => set({ notify: v === true })} data-testid="migrate-notify" className="size-3.5" />
                  <span>Notify</span>
                </label>
                <span className="hidden h-5 w-px bg-border md:block" aria-hidden />
                <Chip label="Overwrite volumes" title="Overwrite existing volumes on the target. Off = refuse (skip the stack) when a volume of the same name already exists on the target. On = delete the target's volume and restore the source's data into it." checked={wantsOverwrite} onChange={(v) => { if (v) openConfirm("overwrite"); else { set({ overwrite_volumes: false }); setConfirmOverwrite(false); } }} testId="migrate-overwrite-volumes" danger={wantsOverwrite} />
                <Chip label="Overwrite stack" title="Overwrite existing stack on target. Off = skip this stack if the name exists on the target. On = merge into it." checked={wantsOverwriteStack} onChange={(v) => { if (v) openConfirm("overwrite-stack"); else { set({ overwrite_stack: false }); setConfirmOverwriteStack(false); } }} testId="migrate-overwrite-stack" danger={wantsOverwriteStack} />
              </div>
              <p className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[11px] text-muted-foreground">
                <span className="inline-flex items-center gap-1"><Copy className="size-3" aria-hidden /> Copy keeps the source running.</span>
                <span className="inline-flex items-center gap-1"><MoveRight className="size-3" aria-hidden /> Move (stop) stops the source, keeps its state + volumes.</span>
                <span className="inline-flex items-center gap-1"><HeartPulse className="size-3" aria-hidden /> “Only if healthy” keeps the source up when the health gate fails.</span>
                <span className="inline-flex items-center gap-1"><RefreshCw className="size-3" aria-hidden /> Name conflicts refuse that stack and continue with the rest.</span>
                <span className="inline-flex items-center gap-1"><Camera className="size-3" aria-hidden /> Host paths in compose files are copied verbatim — fix them on the target if they point at the source host.</span>
                <span className="ml-auto inline-flex items-center gap-1 font-medium text-muted-foreground"><Check className="size-3" aria-hidden /> Hover a control for details</span>
              </p>
              {/* 430: destructive consents live in the shared modal now.
                  Unconfirmed settings show a compact red summary chip (not
                  a second inline checkbox) so a blocked Start is never a
                  mystery; clicking it re-opens the modal. */}
              {isFull && !confirmFull && pendingConfirm !== "full" && (
                <div className="mt-2 flex flex-wrap items-center gap-2 rounded-lg border border-destructive/50 bg-destructive/5 px-3 py-1.5" data-testid="migrate-full-unconfirmed">
                  <p className="flex items-center gap-1.5 text-xs text-destructive"><AlertTriangle className="size-3.5 shrink-0" aria-hidden />Move (full) deletes the source volumes — confirm to enable Start.</p>
                  <Button type="button" size="sm" variant="destructive" className="ml-auto h-6 px-2 text-xs" data-testid="migrate-full-reopen" onClick={() => openConfirm("full")}>Review</Button>
                </div>
              )}
              {wantsOverwrite && !confirmOverwrite && pendingConfirm !== "overwrite" && (
                <div className="mt-2 flex flex-wrap items-center gap-2 rounded-lg border border-destructive/50 bg-destructive/5 px-3 py-1.5" data-testid="migrate-overwrite-unconfirmed">
                  <p className="flex items-center gap-1.5 text-xs text-destructive"><AlertTriangle className="size-3.5 shrink-0" aria-hidden />Overwriting target volumes deletes existing data — confirm to enable Start.</p>
                  <Button type="button" size="sm" variant="destructive" className="ml-auto h-6 px-2 text-xs" data-testid="migrate-overwrite-reopen" onClick={() => openConfirm("overwrite")}>Review</Button>
                </div>
              )}
              {wantsOverwriteStack && anyTargetExists && !confirmOverwriteStack && pendingConfirm !== "overwrite-stack" && (
                <div className="mt-2 flex flex-wrap items-center gap-2 rounded-lg border border-destructive/50 bg-destructive/5 px-3 py-1.5" data-testid="migrate-overwrite-stack-unconfirmed">
                  <p className="flex items-center gap-1.5 text-xs text-destructive"><AlertTriangle className="size-3.5 shrink-0" aria-hidden />Overwriting the existing target stack — confirm to enable Start.</p>
                  <Button type="button" size="sm" variant="destructive" className="ml-auto h-6 px-2 text-xs" data-testid="migrate-overwrite-stack-reopen" onClick={() => openConfirm("overwrite-stack")}>Review</Button>
                </div>
              )}
            </div>

            {/* Pinned footer */}
            <div className="flex shrink-0 flex-wrap items-center gap-2 border-t px-5 py-3">
              <p className={cn("min-w-0 flex-1 truncate text-xs", previewError || error || (preview ?? []).some((i) => !!i.error && !pasteEligible(i)) ? "text-destructive" : pasteBlockedNames.length > 0 ? "text-amber-600 dark:text-amber-400" : "text-muted-foreground")} data-testid="migrate-status" title={pasteBlockedNames.length > 0 ? `Paste needed for: ${pasteBlockedNames.join(", ")}` : statusText}>
                {statusText}
              </p>
              <button type="button" onClick={onClose} disabled={busy} className="inline-flex h-9 items-center rounded-md px-3 text-sm text-muted-foreground transition-colors hover:bg-accent hover:text-foreground disabled:pointer-events-none disabled:opacity-50">
                Cancel
              </button>
              <Button onClick={() => void submit()} disabled={!submitOk} data-testid="migrate-submit" className="h-9 px-4">
                {busy ? (<><Loader2 className="size-4 animate-spin" /> Starting…</>) : (<><MoveRight className="size-4" /> Start migration</>)}
              </Button>
            </div>
          </>
        )}
      </DialogContent>

      {/* 430: shared destructive-confirm modals over the migrate dialog.
          Legacy *-confirm testids now live on the modal root (was the
          inline bar); acknowledge boxes keep their migrate-confirm-*
          ids; the destructive button is *-confirm-btn. */}
      <ConfirmDestructive
        open={pendingConfirm === "full"}
        testId="migrate-full-confirm"
        title={`Move (full) deletes the source volumes on ${sourceLabel}?`}
        consequences={[
          `Runs docker compose down -v on “${stackNames}” — every volume of the stack on ${sourceLabel} is deleted after the move.`,
          ...(sourceVolumeNames.length > 0 ? [`Volumes deleted on ${sourceLabel}: ${sourceVolumeNames.join(", ")}.`] : [`Source volumes of ${stackNames} on ${sourceLabel} are deleted.`]),
          `The target copy on ${targetLabel} is unaffected — this deletes only the source-side data.`,
        ]}
        irreversible="This cannot be undone — the source volume data cannot be recovered."
        acknowledgeLabel="I understand the source volumes will be deleted"
        acknowledgeTestId="migrate-confirm-full"
        confirmLabel="Delete source volumes"
        confirmTestId="migrate-confirm-full-btn"
        onConfirm={confirmPending}
        onCancel={cancelPending}
      />
      <ConfirmDestructive
        open={pendingConfirm === "overwrite"}
        testId="migrate-overwrite-confirm"
        title={`Overwrite volumes on ${targetLabel}?`}
        consequences={[
          `Existing volumes on ${targetLabel} with the same name as “${stackNames}” are deleted first, then replaced with the source data.`,
          ...(conflictVolumeNames.length > 0 ? [`Volumes deleted and replaced on ${targetLabel}: ${conflictVolumeNames.join(", ")}.`] : [`Any same-named volume on ${targetLabel} is deleted and replaced.`]),
          `Stacks on ${targetLabel} using those volumes lose their current data.`,
        ]}
        irreversible="This cannot be undone — the deleted target data cannot be recovered."
        acknowledgeLabel="I understand the target's existing volumes will be deleted and replaced"
        acknowledgeTestId="migrate-confirm-overwrite"
        confirmLabel="Overwrite target volumes"
        confirmTestId="migrate-confirm-overwrite-btn"
        onConfirm={confirmPending}
        onCancel={cancelPending}
      />
      <ConfirmDestructive
        open={pendingConfirm === "overwrite-stack"}
        testId="migrate-overwrite-stack-confirm"
        title={`Overwrite “${stackNames}” on ${targetLabel}?`}
        consequences={[
          ...(existingTargetStacks.length > 0 ? [`A stack named ${existingTargetStacks.join(", ")} already exists on ${targetLabel}.`] : [`A stack with this name already exists on ${targetLabel}.`]),
          `Overwriting merges the migrated stack into the existing one on ${targetLabel} — its compose and state are replaced.`,
        ]}
        irreversible="This cannot be undone — the existing target stack cannot be recovered."
        acknowledgeLabel="I understand the existing stack on the target will be overwritten / merged"
        acknowledgeTestId="migrate-confirm-overwrite-stack"
        confirmLabel="Overwrite target stack"
        confirmTestId="migrate-confirm-overwrite-stack-btn"
        onConfirm={confirmPending}
        onCancel={cancelPending}
      />
    </Dialog>
  );
}
