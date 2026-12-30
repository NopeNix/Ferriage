import { useCallback, useEffect, useMemo, useRef, useState, useLayoutEffect } from "react";
import { createPortal } from "react-dom";
import {
  Braces,
  ChevronDown,
  Database,
  Download,
  FileCode2,
  FileText,
  FileBox,
  FileImage,
  FileCog,
  Files,
  KeyRound,
  Loader2,
  Plus,
  Search,
  Terminal,
  Upload,
  X,
} from "lucide-react";
import { api } from "../api/client";
import type { StackFileInfo } from "../api/types";
import { classifyAdoptedComposeError } from "../lib/adoptedCompose";
import { shortPeerLabel } from "./MigrateDialog";
import { fmtBytes } from "../nav/statsfmt";
import { cn } from "../lib/utils";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { Input } from "./ui/input";

const COMPOSE_BASENAMES = new Set(["compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"]);

export function basename(path: string): string {
  const parts = path.split("/");
  return parts[parts.length - 1] || path;
}

export function isComposePath(path: string): boolean {
  return COMPOSE_BASENAMES.has(basename(path));
}

export function isEnvPath(path: string): boolean {
  const b = basename(path);
  return b === ".env" || b.endsWith(".env");
}

export function fileKindIcon(path: string, kind: string) {
  if (kind === "binary") return <FileBox className="size-4 shrink-0" aria-hidden />;
  const b = basename(path).toLowerCase();
  if (isEnvPath(b)) return <KeyRound className="size-4 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden />;
  if (b.endsWith(".yaml") || b.endsWith(".yml")) return <FileCode2 className="size-4 shrink-0" aria-hidden />;
  if (b.endsWith(".sql")) return <Database className="size-4 shrink-0" aria-hidden />;
  if (b.endsWith(".json")) return <Braces className="size-4 shrink-0" aria-hidden />;
  if (b.endsWith(".toml") || b.endsWith(".ini") || b.endsWith(".conf") || b.endsWith(".cfg")) return <FileCog className="size-4 shrink-0" aria-hidden />;
  if (b.endsWith(".sh") || b.endsWith(".bash") || b.endsWith(".zsh")) return <Terminal className="size-4 shrink-0" aria-hidden />;
  if (b.endsWith(".md") || b.endsWith(".txt") || b.endsWith(".log")) return <FileText className="size-4 shrink-0" aria-hidden />;
  if (/\.(png|jpe?g|gif|webp|svg|ico|bmp)$/.test(b)) return <FileImage className="size-4 shrink-0" aria-hidden />;
  return <FileText className="size-4 shrink-0" aria-hidden />;
}

export function fmtMtime(iso: string, now: Date = new Date()): string {
  if (!iso) return "unknown time";
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return "unknown time";
  const d = new Date(t);
  const diffMs = now.getTime() - t;
  const mins = Math.floor(diffMs / 60000);
  if (diffMs >= 0 && mins < 1) return "just now";
  if (diffMs >= 0 && mins < 60) return `${mins}m ago`;
  const hrs = Math.floor(diffMs / 3600000);
  if (diffMs >= 0 && hrs < 24) return `${hrs}h ago`;
  const days = Math.floor(diffMs / 86400000);
  if (diffMs >= 0 && days < 7) return `${days}d ago`;
  return d.toLocaleDateString([], { month: "short", day: "numeric", year: d.getFullYear() === now.getFullYear() ? undefined : "numeric" });
}

export function fmtMtimeTitle(iso: string): string {
  if (!iso) return "";
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return iso;
  return new Date(t).toLocaleString();
}

interface Props {
  stack: string;
  peer?: string;
  /** 588-RETRY1 (A4): accepted for compat but never shown —
   *  the compact picker button carries no filename (tabs do). */
  activeFile?: string;
  /** WP-7 588 (A3): popover is a picker only — click opens a tab. */
  onSelectFile?: (path: string) => void;
  /** §4.1: dirty dot on rows that are open-dirty in the workspace. */
  dirtyPaths?: ReadonlySet<string>;
  /** §4.5: managed-only Add-file picker (hidden input lives here). */
  onAddFiles?: (files: File[]) => void;
  /** §4.2: inline new-file creation (PUT empty + open tab). */
  onCreateFile?: (path: string) => void;
  /** Upload in flight (parent owns the sequential uploads). */
  uploading?: boolean;
  /** 588-RETRY3: when true the component renders ONLY the
   *  compact picker button (no popover) — ComposeEditor mounts
   *  it as a sibling of the scrolling strip and drives it via
   *  <NewFilePrompt> for the + button. Default false keeps the
   *  standalone popover (unit tests). */
  buttonOnly?: boolean;
  /** 588-RETRY3: controlled open for buttonOnly (parent owns). */
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
}

/** 588-RETRY3: pure validator + positioning shared by picker
 *  and the +-button new-file prompt (exported for tests). */
export function validateNewFileName(raw: string): string | null {
  const name = raw.trim();
  if (!name) return "Enter a file name first.";
  if (name.startsWith("/") || name.endsWith("/") || name.includes("..") || name.includes("\\"))
    return "That name can't be used — use a plain file name like notes.txt.";
  if (name === "compose.yaml") return "compose.yaml already exists — open it from the list.";
  return null;
}

export interface AnchoredRect { top: number; left: number; width: number; maxHeight: number; }

/** Position a popover below its anchor, clamped into the
 *  viewport (flips above near the bottom edge, clamps left).
 *  Pure — unit-testable without layout. */
export function anchoredPosition(anchor: { bottom: number; top: number; left: number; right: number }, vw: number, vh: number, prefW = 380, prefH = 520): AnchoredRect {
  const width = Math.min(prefW, vw - 24);
  const spaceBelow = vh - anchor.bottom - 12;
  const spaceAbove = anchor.top - 12;
  const flip = spaceBelow < Math.min(prefH, 320) && spaceAbove > spaceBelow;
  const maxHeight = Math.max(160, Math.min(prefH, flip ? spaceAbove : spaceBelow));
  const left = Math.max(12, Math.min(anchor.left, vw - 12 - width));
  const top = flip ? Math.max(12, anchor.top - 8 - maxHeight) : anchor.bottom + 8;
  return { top, left, width, maxHeight };
}

type LoadState =
  | { status: "loading" }
  | { status: "error"; message: string; adoptedInfo: { miss: string; path: string } | null }
  | { status: "ready"; source: string; synced: boolean; files: StackFileInfo[] };

export function StackFilesExplorer({ stack, peer, onSelectFile, dirtyPaths, onAddFiles, onCreateFile, uploading, buttonOnly, open: openProp, onOpenChange }: Props) {
  const [openInternal, setOpenInternal] = useState(false);
  const open = buttonOnly ? !!openProp : openInternal;
  const setOpen = useCallback((v: boolean | ((prev: boolean) => boolean)) => {
    const next = typeof v === "function" ? v(open) : v;
    if (!buttonOnly) setOpenInternal(next);
    onOpenChange?.(next);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [buttonOnly, onOpenChange, open]);
  const [query, setQuery] = useState("");
  const [load, setLoad] = useState<LoadState>({ status: "loading" });
  const [openPath, setOpenPath] = useState<string | null>(null);
  const [downloadError, setDownloadError] = useState<string | null>(null);
  const [newName, setNewName] = useState("");
  const [newError, setNewError] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);

  const chipRef = useRef<HTMLButtonElement | null>(null);
  const panelRef = useRef<HTMLDivElement | null>(null);
  const searchRef = useRef<HTMLInputElement | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const [portalRect, setPortalRect] = useState<AnchoredRect | null>(null);
  const updatePortalRect = useCallback(() => {
    const el = chipRef.current; if (!el) return;
    const r = el.getBoundingClientRect();
    setPortalRect(anchoredPosition({ bottom: r.bottom, top: r.top, left: r.left, right: r.right }, window.innerWidth, window.innerHeight));
  }, []);
  const requestIdRef = useRef(0);

  const isAdopted = load.status === "ready" && load.source === "adopted";
  const managed = load.status === "ready" && !isAdopted;

  async function loadFiles() {
    const id = ++requestIdRef.current;
    setLoad({ status: "loading" });
    try {
      const res = await api.stackFiles(stack, peer);
      if (id !== requestIdRef.current) return;
      setLoad({ status: "ready", source: res.source, synced: res.synced, files: res.files ?? [] });
    } catch (err) {
      if (id !== requestIdRef.current) return;
      const msg = err instanceof Error ? err.message : String(err);
      setLoad({ status: "error", message: msg, adoptedInfo: classifyAdoptedComposeError(msg) });
    }
  }

  function closeAndFocusChip() {
    setOpen(false);
    requestAnimationFrame(() => chipRef.current?.focus());
  }

  useEffect(() => {
    if (!open) return;
    void loadFiles();
    const t = window.setTimeout(() => searchRef.current?.focus(), 30);
    return () => window.clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, stack, peer]);

  // 588-RETRY3: portal positioning — measure before paint,
  // track scroll/resize while open.
  useLayoutEffect(() => {
    if (!open) { setPortalRect(null); return; }
    updatePortalRect();
    const onResize = () => updatePortalRect();
    window.addEventListener("resize", onResize);
    window.addEventListener("scroll", onResize, true);
    return () => { window.removeEventListener("resize", onResize); window.removeEventListener("scroll", onResize, true); };
  }, [open, updatePortalRect]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        closeAndFocusChip();
      }
    };
    const onPointer = (e: MouseEvent) => {
      const target = e.target as Node | null;
      if (!target) return;
      if (panelRef.current?.contains(target)) return;
      if (chipRef.current?.contains(target)) return;
      setOpen(false);
    };
    document.addEventListener("keydown", onKey, true);
    document.addEventListener("mousedown", onPointer);
    return () => {
      document.removeEventListener("keydown", onKey, true);
      document.removeEventListener("mousedown", onPointer);
    };
  }, [open]);

  const filtered = useMemo(() => {
    if (load.status !== "ready") return [];
    const q = query.trim().toLowerCase();
    return q ? load.files.filter((f) => f.path.toLowerCase().includes(q)) : load.files;
  }, [load, query]);

  async function doDownload(path: string) {
    setDownloadError(null);
    try {
      const blob = await api.downloadStackFile(stack, path, peer);
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = basename(path);
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
    } catch (err) {
      setDownloadError(err instanceof Error ? err.message : String(err));
    }
  }

  // A3: click = open in the full editor tab (parent owns tabs).
  // Compose files switch to the pinned compose tab there.
  function pickFile(file: StackFileInfo) {
    setOpenPath(file.path);
    setDownloadError(null);
    onSelectFile?.(file.path);
    closeAndFocusChip();
  }

  async function submitNewFile() {
    const name = newName.trim();
    if (!name || creating) return;
    const invalid = validateNewFileName(name);
    if (invalid) { setNewError(invalid); return; }
    setCreating(true);
    setNewError(null);
    try {
      await api.writeStackFile(stack, name, "", undefined, peer);
      setNewName("");
      onCreateFile?.(name);
      closeAndFocusChip();
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      setNewError(/409|file exists/i.test(msg) ? `${basename(name)} already exists — open it from the list.` : msg);
    } finally {
      setCreating(false);
    }
  }

  const countLabel =
    load.status === "ready"
      ? isAdopted
        ? `${load.files.length} ${load.files.length === 1 ? "file" : "files"} · this host only`
        : `${load.files.length} ${load.files.length === 1 ? "file" : "files"} · synced to all peers`
      : "";

  return (
    <span className="relative inline-flex" data-testid="stack-files-explorer">
      <Button
        ref={chipRef}
        type="button"
        variant="ghost"
        size="sm"
        data-testid="stack-files-chip"
        aria-label="Open file…"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-controls="stack-files-popover"
        className="h-10 min-w-10 shrink-0 gap-1 px-2 text-sm font-medium max-md:h-10 [@media(pointer:coarse)]:h-10"
        onClick={() => { if (!open) updatePortalRect(); setOpen((v) => !v); }}
        title="Stack files — click a file to open it in the editor"
      >
        <Files className="size-4 shrink-0" aria-hidden />
        <ChevronDown className={cn("size-4 shrink-0 transition-transform", open && "rotate-180")} aria-hidden />
      </Button>

      {open && createPortal(
        <div
          ref={panelRef}
          id="stack-files-popover"
          data-testid="stack-files-popover"
          role="dialog"
          aria-modal="false"
          aria-label={`Files in ${stack}`}
          style={portalRect ? { position: "fixed", top: portalRect.top, left: portalRect.left, width: portalRect.width, maxHeight: `calc(100dvh - 24px)` } : { position: "fixed", top: 64, left: 12, width: "min(92vw,380px)", maxHeight: "calc(100dvh - 24px)" }}
          className="z-50 flex max-h-[calc(100dvh-24px)] flex-col overflow-hidden rounded-xl border bg-popover text-popover-foreground shadow-lg"
        >
          <div className="flex items-center gap-2 border-b px-3 py-2">
            <span className="min-w-0 truncate text-sm font-semibold">{stack}</span>
            {load.status === "ready" &&
              (load.synced ? (
                <Badge variant="outline" className="shrink-0 border-emerald-500/50 text-emerald-700 dark:text-emerald-400" data-testid="stack-files-synced-badge">
                  synced
                </Badge>
              ) : (
                <Badge variant="secondary" className="shrink-0" data-testid="stack-files-hostonly-badge">
                  this host only
                </Badge>
              ))}
            <span className="ml-auto" />
            {managed && onAddFiles && (
              <>
                <input
                  ref={fileInputRef}
                  type="file"
                  className="hidden"
                  data-testid="stack-file-upload-input"
                  aria-label="Add file to this stack"
                  onChange={(e) => {
                    const files = Array.from(e.target.files ?? []);
                    e.target.value = "";
                    if (files.length) onAddFiles(files);
                  }}
                />
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="h-10 w-10 shrink-0"
                  data-testid="stack-file-upload-btn"
                  aria-label="Add file"
                  title="Add file — uploads into this stack"
                  disabled={uploading}
                  onClick={() => fileInputRef.current?.click()}
                >
                  <Upload className="size-4" aria-hidden />
                </Button>
              </>
            )}
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-10 w-10 shrink-0"
              data-testid="stack-files-close"
              aria-label="Close files"
              onClick={closeAndFocusChip}
            >
              <X className="size-4" aria-hidden />
            </Button>
          </div>

          <div className="relative border-b px-3 py-2">
            <Search className="pointer-events-none absolute left-5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
            <Input
              ref={searchRef}
              data-testid="stack-files-search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Search files…"
              aria-label="Search files"
              className="h-10 pl-9"
            />
          </div>

          <div className="flex min-h-0 flex-col">
            <div className="max-h-[min(46dvh,320px)] overflow-y-auto" data-testid="stack-files-list-scroll">
              {load.status === "loading" && (
                <p className="flex items-center gap-2 px-3 py-6 text-sm text-muted-foreground" data-testid="stack-files-loading">
                  <Loader2 className="size-4 animate-spin" aria-hidden /> Loading files…
                </p>
              )}

              {load.status === "error" && (
                <div className="px-3 py-4" data-testid="stack-files-error">
                  {load.adoptedInfo ? (
                    <p className="text-sm text-muted-foreground" data-testid="stack-files-unreachable">
                      This stack&apos;s compose file{load.adoptedInfo.path ? <> (<code className="font-mono">{load.adoptedInfo.path}</code>)</> : null}{" "}
                      {load.adoptedInfo.miss === "not-present"
                        ? "is not present on this host — restore the file at that path."
                        : load.adoptedInfo.miss === "not-accessible"
                          ? "is present on this host but this peer can't read it — fix the file's permissions."
                          : "can't be reached from this peer — restore that file on this host."}{" "}
                      Its services, logs and stats still work.
                    </p>
                  ) : (
                    <p className="text-sm text-muted-foreground">{load.message}</p>
                  )}
                  <Button type="button" variant="outline" size="sm" className="mt-3 h-10" data-testid="stack-files-retry" onClick={() => void loadFiles()}>
                    Retry
                  </Button>
                </div>
              )}

              {load.status === "ready" && filtered.length === 0 && (
                <p className="px-3 py-6 text-sm text-muted-foreground" data-testid="stack-files-empty">
                  {query.trim() ? <>No files match &lsquo;{query.trim()}&rsquo;</> : "No files in this stack yet."}
                </p>
              )}

              {load.status === "ready" && filtered.length > 0 && (
                <ul role="listbox" aria-label="Stack files" data-testid="stack-files-list" className="py-1">
                  {filtered.map((file) => {
                    const depth = file.path.split("/").length - 1;
                    const isBinary = file.kind === "binary";
                    const isTooLarge = file.kind === "text-too-large";
                    const selected = openPath === file.path;
                    const dirty = dirtyPaths?.has(file.path);
                    return (
                      <li key={file.path} role="presentation">
                        <div
                          className={cn("flex w-full items-center gap-1 px-2", selected && "bg-accent")}
                          style={{ paddingLeft: `${8 + depth * 16}px` }}
                        >
                          <button
                            type="button"
                            role="option"
                            aria-selected={selected}
                            data-testid={`stack-files-row-${file.path}`}
                            className="flex min-h-10 min-w-0 flex-1 items-center gap-2 rounded-md px-1 py-1.5 text-left hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring max-md:min-h-11"
                            onClick={() => pickFile(file)}
                          >
                            {fileKindIcon(file.path, file.kind)}
                            <span className="min-w-0 flex-1">
                              <span className="block truncate text-sm" title={file.path}>
                                {file.path}
                              </span>
                              <span className="block text-xs text-muted-foreground">
                                {fmtBytes(file.size)} ·{" "}
                                <span title={fmtMtimeTitle(file.mtime)}>{fmtMtime(file.mtime)}</span>
                                {isBinary && " · binary"}
                                {isTooLarge && " · too large to edit"}
                              </span>
                            </span>
                            {dirty && (
                              <span
                                className="size-2 shrink-0 rounded-full bg-amber-500"
                                data-testid={`stack-files-dirty-${file.path}`}
                                role="img"
                                aria-label={`Unsaved changes in ${file.path}`}
                              />
                            )}
                            {isEnvPath(file.path) && (
                              <Badge variant="secondary" className="shrink-0" data-testid={`stack-files-secrets-${file.path}`}>
                                secrets
                              </Badge>
                            )}
                            {file.origin_peer && (
                              <Badge
                                variant="outline"
                                className="shrink-0"
                                data-testid={`stack-files-origin-${file.path}`}
                                title={`Created on peer ${file.origin_peer} — saving here makes this peer its new home`}
                              >
                                created on *{shortPeerLabel(file.origin_peer)}*
                              </Badge>
                            )}
                            {!file.writable && (
                              <Badge variant="secondary" className="shrink-0">
                                read-only
                              </Badge>
                            )}
                          </button>
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon"
                            className="h-10 w-10 shrink-0"
                            data-testid={`stack-files-download-${file.path}`}
                            aria-label={`Download ${file.path}`}
                            title={`Download ${file.path}`}
                            onClick={() => void doDownload(file.path)}
                          >
                            <Download className="size-4" aria-hidden />
                          </Button>
                        </div>
                      </li>
                    );
                  })}
                </ul>
              )}
            </div>

            {downloadError && (
              <p className="border-t px-3 py-2 text-sm text-muted-foreground" data-testid="stack-files-download-error" role="status">
                Download didn&apos;t work — try again. <span className="text-xs">({downloadError})</span>
              </p>
            )}
          </div>

          {managed && onCreateFile && (
            <div className="border-t px-3 py-2">
              <div className="flex items-center gap-2">
                <Input
                  data-testid="stack-file-new-name"
                  value={newName}
                  onChange={(e) => {
                    setNewName(e.target.value);
                    setNewError(null);
                  }}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") {
                      e.preventDefault();
                      void submitNewFile();
                    }
                  }}
                  placeholder="New file name, e.g. notes.txt"
                  aria-label="New file name"
                  className="h-10 min-w-0 flex-1"
                />
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-10 shrink-0"
                  data-testid="stack-file-new-create"
                  disabled={!newName.trim() || creating}
                  onClick={() => void submitNewFile()}
                >
                  <Plus className="size-4" aria-hidden /> {creating ? "Creating…" : "New file"}
                </Button>
              </div>
              {newError && (
                <p className="mt-1 text-xs text-destructive" data-testid="stack-file-new-error" role="alert">
                  {newError}
                </p>
              )}
              <p className="mt-1 text-xs text-muted-foreground">Creates an empty file in this stack and opens it in the editor.</p>
            </div>
          )}

          <div className="border-t px-3 py-2">
            {load.status === "ready" && isAdopted ? (
              <p className="text-xs text-muted-foreground" data-testid="stack-files-adopted-footer">
                External stacks show their compose files only. Adopt the stack to manage its files.
              </p>
            ) : load.status === "ready" ? (
              <p className="text-xs text-muted-foreground" data-testid="stack-files-count">
                {countLabel}
              </p>
            ) : (
              <p className="text-xs text-muted-foreground">Files in this stack</p>
            )}
            {load.status === "ready" && !isAdopted && (
              <p className="mt-0.5 text-xs text-muted-foreground">Click a file to open it in the editor above. You can also drop files onto the editor to add them.</p>
            )}
          </div>
        </div>,
        document.body,
      )}
    </span>
  );
}

/** 588-RETRY3: the pinned "+" button's new-file prompt.
 *  Anchored popover (portal to body, fixed positioning from
 *  the + button rect) with name input + Create/Cancel.
 *  Validates, PUTs empty content (base absent), then hands
 *  the path up so the parent opens it in the full editor. */
export function NewFilePrompt({ stack, peer, anchorRef, open, onClose, onCreated }: {
  stack: string;
  peer?: string;
  anchorRef: React.RefObject<HTMLElement | null>;
  open: boolean;
  onClose: () => void;
  onCreated: (path: string) => void;
}) {
  const [name, setName] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [rect, setRect] = useState<AnchoredRect | null>(null);
  const panelRef = useRef<HTMLDivElement | null>(null);
  const inputRef = useRef<HTMLInputElement | null>(null);

  const place = useCallback(() => {
    const el = anchorRef.current;
    if (!el) return;
    const r = el.getBoundingClientRect();
    setRect(anchoredPosition({ bottom: r.bottom, top: r.top, left: r.left, right: r.right }, window.innerWidth, window.innerHeight, 340, 280));
  }, [anchorRef]);

  useLayoutEffect(() => {
    if (!open) return;
    place();
    const t = window.setTimeout(() => inputRef.current?.focus(), 30);
    const onResize = () => place();
    window.addEventListener("resize", onResize);
    window.addEventListener("scroll", onResize, true);
    return () => { window.clearTimeout(t); window.removeEventListener("resize", onResize); window.removeEventListener("scroll", onResize, true); };
  }, [open, place]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") { e.stopPropagation(); onClose(); requestAnimationFrame(() => anchorRef.current?.focus()); }
    };
    const onPointer = (e: MouseEvent) => {
      const target = e.target as Node | null;
      if (!target) return;
      if (panelRef.current?.contains(target)) return;
      if (anchorRef.current?.contains(target)) return;
      onClose();
    };
    document.addEventListener("keydown", onKey, true);
    document.addEventListener("mousedown", onPointer);
    return () => { document.removeEventListener("keydown", onKey, true); document.removeEventListener("mousedown", onPointer); };
  }, [open, onClose, anchorRef]);

  async function submit() {
    const trimmed = name.trim();
    if (!trimmed || creating) return;
    const invalid = validateNewFileName(trimmed);
    if (invalid) { setError(invalid); return; }
    setCreating(true); setError(null);
    try {
      await api.writeStackFile(stack, trimmed, "", undefined, peer);
      setName("");
      onCreated(trimmed);
      onClose();
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      setError(/409|file exists/i.test(msg) ? `${basename(trimmed)} already exists — open it from the list.` : msg);
    } finally { setCreating(false); }
  }

  if (!open) return null;
  return createPortal(
    <div
      ref={panelRef}
      data-testid="stack-file-new-prompt"
      role="dialog"
      aria-label="New file"
      style={rect ? { position: "fixed", top: rect.top, left: rect.left, width: rect.width, maxHeight: "calc(100dvh - 24px)" } : { position: "fixed", top: 64, right: 12, width: "min(92vw,340px)" }}
      className="z-50 overflow-hidden rounded-xl border bg-popover text-popover-foreground shadow-lg"
    >
      <div className="px-3 pt-3">
        <p className="text-sm font-semibold">New file</p>
        <p className="mt-0.5 text-xs text-muted-foreground">Creates an empty file in this stack and opens it in the editor.</p>
      </div>
      <div className="px-3 py-2">
        <Input
          ref={inputRef}
          data-testid="stack-file-new-name"
          value={name}
          onChange={(e) => { setName(e.target.value); setError(null); }}
          onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); void submit(); } }}
          placeholder="New file name, e.g. notes.txt"
          aria-label="New file name"
          className="h-10"
        />
        {error && (
          <p className="mt-1 text-xs text-destructive" data-testid="stack-file-new-error" role="alert">{error}</p>
        )}
      </div>
      <div className="flex items-center justify-end gap-2 border-t px-3 py-2">
        <Button type="button" variant="ghost" size="sm" className="h-10" data-testid="stack-file-new-cancel" onClick={() => { setName(""); setError(null); onClose(); requestAnimationFrame(() => anchorRef.current?.focus()); }}>
          Cancel
        </Button>
        <Button type="button" size="sm" className="h-10" data-testid="stack-file-new-create" disabled={!name.trim() || creating} onClick={() => void submit()}>
          <Plus className="size-4" aria-hidden /> {creating ? "Creating…" : "Create"}
        </Button>
      </div>
    </div>,
    document.body,
  );
}
