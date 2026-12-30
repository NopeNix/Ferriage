import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import Editor from "@monaco-editor/react";
import { Check, ChevronDown, FileBox, HardDrive, KeyRound, Loader2, Maximize, Minimize, MoreHorizontal, PackageOpen, Pin, Plus, Rocket, Save, Upload, X } from "lucide-react";
import { api } from "../api/client";
import type { BackupEstimateResponse, BackupJob, StackFileInfo } from "../api/types";
import { useTheme } from "../hooks/useTheme";
import { beforeMountComposeMonaco, stackFileLanguage } from "../lib/composeMonaco";
import { classifyAdoptedComposeError, composeEditorUnavailableCopy, type AdoptedComposeInfo } from "../lib/adoptedCompose";
import { cn } from "../lib/utils";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "./ui/dialog";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "./ui/dropdown-menu";
import { adoptedEstimateNote, backupDoneLine, backupEstimateLine } from "./BackupDialog";
import { backupPwBannerCopy, pwHostWord } from "./StackBackups";
import { runBackupJobToSettled } from "./backupJob";
import { shortPeerLabel } from "./MigrateDialog";
import { StackFilesExplorer, NewFilePrompt, basename, fileKindIcon, isComposePath } from "./StackFilesExplorer";
import { ConfirmDestructive } from "./ConfirmDestructive";
import { fmtBytes } from "../nav/statsfmt";

interface Props {
  stack: string;
  // Owning peer's configured URL for remote stacks (ADR
  // 0022). Undefined = the local peer. The Monaco model
  // path embeds the peer so two same-named stacks on
  // different peers never share an editor model.
  peer?: string;
  onSaved?: () => void;
  // fill: the editor takes the tab's full height
  // (session 059 full-height detail).
  fill?: boolean;
  // Session 127 (ADR 0044): when the parent owns the
  // deploy job, Deploy/Save & Deploy start a job instead
  // of blocking on the sync endpoint. `deploying` disables
  // the buttons while a job runs.
  onDeploy?: () => void;
  deploying?: boolean;
}

/** WP-7 §4.2/§4.3: one open file tab. The compose tab is
 *  pinned (path "compose", the legacy controlled flow);
 *  every other tab is a hash-guarded text/binary file. */
interface FileTab {
  path: string;
  kind: string;
  size: number;
  mtime: string;
  sha256?: string;
  writable: boolean;
  synced: boolean;
  source: string;
  content: string;
  baseContent: string;
  savedSha?: string;
  loading: boolean;
  error: string | null;
  dirty: boolean;
  savedAt: string | null;
  conflict: string | null;
}

const COMPOSE_TAB = "compose";

export function ComposeEditor({ stack, peer, onSaved, fill, onDeploy, deploying }: Props) {
  // WP-7 §5.4/A3 + 588-RETRY1/A4: tabs workspace. The
  // compact picker button (first in the tab bar) opens the
  // stack-files popover; the active file shows in the tabs.
  const [tabs, setTabs] = useState<FileTab[]>([]);
  const [activeTab, setActiveTab] = useState<string>(COMPOSE_TAB);
  const [closeConfirmPath, setCloseConfirmPath] = useState<string | null>(null);
  const [overwritePending, setOverwritePending] = useState<{ file: File; path: string; size?: number; mtime?: string } | null>(null);
  const [uploading, setUploading] = useState(false);
  const [uploadResult, setUploadResult] = useState<string | null>(null);
  const [dragOver, setDragOver] = useState(false);
  const [updatedNote, setUpdatedNote] = useState<string | null>(null);
  const [filesList, setFilesList] = useState<StackFileInfo[] | null>(null);
  const [filesSource, setFilesSource] = useState<string | null>(null);
  const dragDepthRef = useRef(0);
  const tabsRef = useRef<FileTab[]>([]);
  tabsRef.current = tabs;
  const activeTabRef = useRef<string>(COMPOSE_TAB);
  activeTabRef.current = activeTab;
  const tabTriggersRef = useRef<Map<string, HTMLButtonElement | null>>(new Map());
  const pickerWrapRef = useRef<HTMLSpanElement | null>(null);
  // 588-RETRY3: picker is a sibling OUTSIDE the scrolling
  // strip (its popover portals to body — inside overflow-x-auto
  // it was clipped to just the search input). + opens the
  // new-file prompt, never the picker.
  const [pickerOpen588, setPickerOpen588] = useState(false);
  const [newPromptOpen, setNewPromptOpen] = useState(false);
  const newTabBtnRef = useRef<HTMLButtonElement | null>(null);
  // A5 (588-RETRY2): VSCode-style tab overflow — the strip
  // clips cleanly and a chevron menu lists every open tab;
  // +, upload, Save/Save&Deploy, fullscreen are pinned
  // OUTSIDE the scrolling strip so they never pass the fold.
  const tablistRef = useRef<HTMLDivElement | null>(null);
  const overflowBtnRef = useRef<HTMLButtonElement | null>(null);
  const overflowMenuRef = useRef<HTMLDivElement | null>(null);
  const [tabsOverflow, setTabsOverflow] = useState(false);
  const [overflowOpen, setOverflowOpen] = useState(false);
  const [content, setContent] = useState<string | null>(null);
  // ADR 0045: external (adopted) compose is editable when
  // the peer reports writable=true (checkout file is
  // same-fs//host-root writable). Otherwise read-only with
  // the reason spelled out. Managed (state) is always
  // writable.
  const [readOnly, setReadOnly] = useState(false);
  const [external, setExternal] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [unavailable, setUnavailable] = useState<AdoptedComposeInfo | null>(null);
  const [saving, setSaving] = useState(false);
  const [savedAt, setSavedAt] = useState<string | null>(null);
  const [dirty, setDirty] = useState(false);
  const editorRef = useRef<{ setValue: (v: string) => void; layout?: () => void } | null>(null);
  const monacoWrapRef = useRef<HTMLDivElement | null>(null);
  // 449: editor fullscreen — same native-then-fallback pattern
  // as ServiceTools. Monaco is laid out off its wrapper div,
  // so every fullscreen transition (and wrapper resize) calls
  // editor.layout(); fullscreenchange is the native source
  // of truth (Esc exits), the fixed class is the fallback.
  const containerRef = useRef<HTMLDivElement | null>(null);
  const [fsNative, setFsNative] = useState(false);
  const [fsFallback, setFsFallback] = useState(false);
  const isFs = fsNative || fsFallback;
  const layoutEditor = useCallback(() => {
    requestAnimationFrame(() => {
      try {
        editorRef.current?.layout?.();
      } catch {
        /* editor not mounted yet */
      }
    });
  }, []);
  useEffect(() => {
    const wrap = monacoWrapRef.current;
    if (!wrap || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => layoutEditor());
    ro.observe(wrap);
    return () => ro.disconnect();
  }, [content, layoutEditor]);
  useEffect(() => {
    const onFsChange = () => {
      const native = !!document.fullscreenElement;
      setFsNative(native);
      if (!native) setFsFallback(false);
      layoutEditor();
    };
    document.addEventListener("fullscreenchange", onFsChange);
    return () => document.removeEventListener("fullscreenchange", onFsChange);
  }, [layoutEditor]);
  useEffect(() => {
    if (!fsFallback) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setFsFallback(false);
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [fsFallback]);
  const toggleFullscreen = useCallback(async () => {
    if (fsNative) {
      try {
        await document.exitFullscreen();
      } catch {
        /* already exited — fullscreenchange reconciles */
      }
      setFsNative(false);
      layoutEditor();
      return;
    }
    if (fsFallback) {
      setFsFallback(false);
      layoutEditor();
      return;
    }
    const el = containerRef.current;
    if (!el || typeof el.requestFullscreen !== "function") {
      setFsFallback(true);
      layoutEditor();
      return;
    }
    try {
      const p = el.requestFullscreen() as unknown as Promise<void> | undefined;
      if (p && typeof p.then === "function") await p;
      setFsNative(true);
    } catch {
      setFsFallback(true);
    }
    layoutEditor();
  }, [fsNative, fsFallback, layoutEditor]);
  const { resolved: theme } = useTheme();

  useEffect(() => {
    let cancelled = false;
    setError(null);
    setUnavailable(null);
    setContent(null);
    setDirty(false);
    setSavedAt(null);
    setReadOnly(false);
    setExternal(false);
    api
      .compose(stack, peer)
      .then((res) => {
        if (!cancelled) {
          setContent(res.content);
          setExternal(res.source === "adopted");
          // ADR 0045: writable=true is required for external
          // edits. State (or old-state shapes) is writable by
          // default — only an explicit writable:false locks it.
          // Explicit external read-only stays read-only.
          setReadOnly(res.source === "adopted" ? res.writable !== true : res.writable === false);
        }
      })
      .catch((err) => {
        if (cancelled) return;
        const msg = err instanceof Error ? err.message : String(err);
        // C5: an adopted stack whose labelled compose file is
        // unreachable answers 409 with the shared "is adopted
        // only" wording. Render that as a calm unavailable
        // pane, not the raw red "/stacks/...: 409 ..." line.
        // The labelled path, when the message carries it
        // ("its compose file <path> can't be reached"), is
        // named; all other errors keep compose-error.
        const info = classifyAdoptedComposeError(msg);
        if (info) {
          setUnavailable(info);
        } else {
          setError(msg);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [stack, peer]);

  // WP-7 backup-before-deploy (§3.4): the save body shared by
  // Save-only and every Save & Deploy path. Behaviour-identical
  // to the pre-531 save(): setDirty(false)/setSavedAt/onSaved
  // only after saveCompose resolves; errors go to compose-error
  // (callers read the boolean for their strip wording).
  const runSave = async (): Promise<boolean> => {
    if (content === null) return false;
    setSaving(true);
    setError(null);
    try {
      // The editor fetched this file, so the save is a
      // known edit — overwrite:true (session 100).
      await api.saveCompose(stack, content, peer, true);
      setDirty(false);
      setSavedAt(new Date().toISOString());
      onSaved?.();
      return true;
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      return false;
    } finally {
      setSaving(false);
    }
  };

  const save = async () => {
    await runSave();
  };

  // --- WP-7 §4.2/§4.3 tabs workspace (588, A3) ----------------
  // Compose tab keeps the legacy flow above UNCHANGED
  // (controlled value, BBD, menu Save). Other tabs are
  // hash-guarded W1 saves: base_sha256 = the sha read at
  // open (or returned by the last save); a 409 paints the
  // conflict strip, never writes.
  const isAdoptedStack = filesSource === "adopted" || external;
  const canUpload = !isAdoptedStack && !readOnly;

  const patchTab = useCallback((path: string, patch: Partial<FileTab>) => {
    setTabs((prev) => prev.map((t) => (t.path === path ? { ...t, ...patch } : t)));
  }, []);

  const activateTab = useCallback((path: string) => {
    setActiveTab(path);
    activeTabRef.current = path;
    setUpdatedNote(null);
  }, []);

  const fetchFilesList = useCallback(async (): Promise<StackFileInfo[]> => {
    try {
      const res = await api.stackFiles(stack, peer);
      setFilesList(res.files ?? []);
      setFilesSource(res.source);
      return res.files ?? [];
    } catch {
      return [];
    }
  }, [stack, peer]);

  // Managed-ness without waiting for the popover: one list
  // fetch on mount (also seeds tab metadata for the picker).
  useEffect(() => {
    void fetchFilesList();
  }, [fetchFilesList]);

  const openFileTab = useCallback(
    async (path: string, info?: StackFileInfo) => {
      if (isComposePath(path)) {
        activateTab(COMPOSE_TAB);
        return;
      }
      const existing = tabsRef.current.find((t) => t.path === path);
      if (existing) {
        activateTab(path);
        return;
      }
      // Binary / too-large: tab with metadata only — the
      // L2 read is never fetched (no bytes into any editor).
      const meta: StackFileInfo | undefined =
        info ?? filesList?.find((f) => f.path === path);
      if (meta && (meta.kind === "binary" || meta.kind === "text-too-large")) {
        const tab: FileTab = {
          path,
          kind: meta.kind,
          size: meta.size,
          mtime: meta.mtime,
          sha256: meta.sha256,
          writable: meta.writable,
          synced: meta.synced,
          source: meta.source,
          content: "",
          baseContent: "",
          loading: false,
          error: null,
          dirty: false,
          savedAt: null,
          conflict: null,
        };
        setTabs((prev) => [...prev, tab]);
        activateTab(path);
        return;
      }
      const tab: FileTab = {
        path,
        kind: meta?.kind ?? "text",
        size: meta?.size ?? 0,
        mtime: meta?.mtime ?? "",
        sha256: meta?.sha256,
        writable: meta?.writable ?? true,
        synced: meta?.synced ?? true,
        source: meta?.source ?? "state",
        content: "",
        baseContent: "",
        loading: true,
        error: null,
        dirty: false,
        savedAt: null,
        conflict: null,
      };
      setTabs((prev) => [...prev, tab]);
      activateTab(path);
      try {
        const res = await api.readStackFile(stack, path, peer);
        if (res.kind === "binary" || res.kind === "text-too-large") {
          patchTab(path, {
            kind: res.kind,
            size: res.size,
            mtime: res.mtime,
            sha256: res.sha256,
            writable: res.writable,
            synced: res.synced,
            source: res.source,
            loading: false,
          });
          return;
        }
        void api_readStackFile;
        patchTab(path, {
          kind: res.kind,
          content: res.content ?? "",
          baseContent: res.content ?? "",
          size: res.size,
          mtime: res.mtime,
          sha256: res.sha256,
          savedSha: res.sha256,
          writable: res.writable,
          synced: res.synced,
          source: res.source,
          loading: false,
          dirty: false,
        });
      } catch (err) {
        patchTab(path, { loading: false, error: err instanceof Error ? err.message : String(err) });
      }
    },
    [activateTab, api_readStackFile, filesList, patchTab, peer, stack],
  );

  // Referenced above via a stable indirection so the useCallback
  // deps stay honest without re-creating on every render.
  function api_readStackFile(name: string, path: string, peerArg?: string) {
    return api.readStackFile(name, path, peerArg);
  }

  const closeTab = useCallback(
    (path: string) => {
      if (path === COMPOSE_TAB) return;
      const tab = tabsRef.current.find((t) => t.path === path);
      if (tab?.dirty) {
        setCloseConfirmPath(path);
        return;
      }
      setTabs((prev) => prev.filter((t) => t.path !== path));
      if (activeTabRef.current === path) {
        const rest = tabsRef.current.filter((t) => t.path !== path);
        activateTab(rest.length ? rest[rest.length - 1].path : COMPOSE_TAB);
      }
      requestAnimationFrame(() => {
        const chip = pickerWrapRef.current?.querySelector<HTMLButtonElement>('[data-testid="stack-files-chip"]');
        chip?.focus();
      });
    },
    [activateTab],
  );

  const saveFileTab = useCallback(
    async (path: string): Promise<boolean> => {
      const tab = tabsRef.current.find((t) => t.path === path);
      if (!tab || tab.loading || !tab.writable) return false;
      patchTab(path, { error: null, conflict: null });
      try {
        const res = await api.writeStackFile(stack, path, tab.content, tab.savedSha, peer);
        patchTab(path, {
          baseContent: tab.content,
          savedSha: res.sha256,
          sha256: res.sha256,
          size: res.size,
          mtime: res.mtime,
          dirty: false,
          savedAt: new Date().toISOString(),
        });
        onSaved?.();
        return true;
      } catch (err) {
        const msg = err instanceof Error ? err.message : String(err);
        if (/changed outside Ferriage since it last synced/i.test(msg)) {
          // ADR 0058 pinned copy: calm conflict strip (same
          // amber pane as base-hash conflicts), never raw red.
          patchTab(path, { conflict: "This file changed outside Ferriage since it last synced — reload before saving" });
        } else if (/^409\s|changed on .* since you opened it/i.test(msg)) {
          patchTab(path, { conflict: msg });
        } else {
          patchTab(path, { error: msg });
        }
        return false;
      }
    },
    [onSaved, patchTab, peer, stack],
  );

  // Ctrl+S routes to the ACTIVE tab only (§4.2). Compose
  // keeps its legacy save (menu Save behaviour); a dirty
  // other-tab saves hash-guarded, never deploys.
  const saveActiveTab = useCallback(async () => {
    const active = activeTabRef.current;
    if (active === COMPOSE_TAB) {
      if (content !== null && dirty && !readOnly) await save();
      return;
    }
    const tab = tabsRef.current.find((t) => t.path === active);
    if (tab?.dirty && tab.writable) await saveFileTab(active);
  }, [content, dirty, readOnly, save, saveFileTab]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") {
        e.preventDefault();
        void saveActiveTab();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [saveActiveTab]);

  const reloadFileTab = useCallback(
    async (path: string) => {
      patchTab(path, { loading: true, conflict: null, error: null });
      try {
        const res = await api.readStackFile(stack, path, peer);
        patchTab(path, {
          kind: res.kind,
          content: res.content ?? "",
          baseContent: res.content ?? "",
          size: res.size,
          mtime: res.mtime,
          sha256: res.sha256,
          savedSha: res.sha256,
          writable: res.writable,
          synced: res.synced,
          source: res.source,
          loading: false,
          dirty: false,
          savedAt: null,
          conflict: null,
        });
      } catch (err) {
        patchTab(path, { loading: false, error: err instanceof Error ? err.message : String(err) });
      }
    },
    [patchTab, peer, stack],
  );

  // §4.3 L1 refetch on focus: a CLEAN open tab whose hash
  // moved reloads silently (note in the status strip); a
  // dirty one gets the pre-emptive conflict copy.
  useEffect(() => {
    const onFocus = () => {
      void (async () => {
        const files = await fetchFilesList();
        const byPath = new Map(files.map((f) => [f.path, f]));
        for (const tab of tabsRef.current) {
          const fresh = byPath.get(tab.path);
          if (!fresh || fresh.kind !== "text" || !tab.sha256) continue;
          if (fresh.sha256 === tab.savedSha || fresh.sha256 === tab.sha256) continue;
          if (!tab.dirty) {
            await reloadFileTab(tab.path);
            setUpdatedNote(`${tab.path} updated on ${peer ? "that peer" : "this host"} — reloaded`);
          } else {
            patchTab(tab.path, {
              conflict: `${tab.path} changed on ${peer ? "that peer" : "this host"} since you opened it — reload before saving`,
            });
          }
        }
      })();
    };
    window.addEventListener("focus", onFocus);
    return () => window.removeEventListener("focus", onFocus);
  }, [fetchFilesList, patchTab, peer, reloadFileTab]);

  const doDownload = useCallback(
    async (path: string) => {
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
      } catch {
        patchTab(path, { error: "Download didn't work — try again." });
      }
    },
    [patchTab, peer, stack],
  );

  // --- §4.5 upload (picker + drag-drop share this path) -----
  const uploadOne = useCallback(
    async (file: File, overwrite: boolean): Promise<"added" | "conflict" | "failed"> => {
      try {
        await api.uploadStackFile(stack, file.name, file, peer, overwrite);
        return "added";
      } catch (err) {
        const msg = err instanceof Error ? err.message : String(err);
        if (/409|file exists/i.test(msg)) return "conflict";
        setUploadResult(`Couldn't add ${file.name}: ${msg}`);
        return "failed";
      }
    },
    [peer, stack],
  );

  const uploadFiles = useCallback(
    async (incoming: File[]) => {
      if (!incoming.length || !canUpload) return;
      setUploading(true);
      setUploadResult(null);
      const added: string[] = [];
      for (const file of incoming) {
        if (file.name === "compose.yaml") {
          setUploadResult("compose.yaml already exists — use the compose tab to edit it.");
          continue;
        }
        // Sequential (spec §4.5): a collision parks the queue
        // behind the overwrite confirm; the rest resume on
        // confirm/cancel via pendingUploadsRef.
        const outcome = await uploadOne(file, false);
        if (outcome === "added") {
          added.push(file.name);
          continue;
        }
        if (outcome === "conflict") {
          setOverwritePending({ file, path: file.name });
          const rest = incoming.slice(incoming.indexOf(file) + 1);
          if (rest.length) pendingUploadsRef.current = rest;
          setUploading(false);
          return;
        }
      }
      setUploading(false);
      if (added.length) {
        setUploadResult(`Added ${added.join(", ")} — synced within ~30s`);
        void fetchFilesList();
        for (const name of added) void openFileTab(name);
      }
    },
    [canUpload, fetchFilesList, openFileTab, uploadOne],
  );
  const pendingUploadsRef = useRef<File[]>([]);

  const confirmOverwrite = useCallback(async () => {
    const pending = overwritePending;
    setOverwritePending(null);
    const rest = pendingUploadsRef.current;
    pendingUploadsRef.current = [];
    if (!pending) return;
    setUploading(true);
    const outcome = await uploadOne(pending.file, true);
    const added = outcome === "added" ? [pending.file.name] : [];
    if (rest.length) {
      for (const file of rest) {
        const o = await uploadOne(file, false);
        if (o === "added") added.push(file.name);
      }
    }
    setUploading(false);
    if (added.length) {
      setUploadResult(`Added ${added.join(", ")} — synced within ~30s`);
      void fetchFilesList();
      for (const name of added) void openFileTab(name);
    }
  }, [fetchFilesList, openFileTab, overwritePending, uploadOne]);

  const cancelOverwrite = useCallback(() => {
    setOverwritePending(null);
    const rest = pendingUploadsRef.current;
    pendingUploadsRef.current = [];
    if (rest.length) void uploadFiles(rest);
  }, [uploadFiles]);

  const onDrop = useCallback(
    (e: React.DragEvent) => {
      e.preventDefault();
      dragDepthRef.current = 0;
      setDragOver(false);
      if (!canUpload) return;
      const dropped = Array.from(e.dataTransfer.files ?? []);
      if (dropped.length) void uploadFiles(dropped);
    },
    [canUpload, uploadFiles],
  );

  const createAndOpen = useCallback(
    (path: string) => {
      void openFileTab(path, {
        path,
        size: 0,
        mtime: new Date().toISOString(),
        kind: "text",
        writable: true,
        synced: !isAdoptedStack,
        source: filesSource ?? "state",
      });
      void fetchFilesList();
    },
    [fetchFilesList, filesSource, isAdoptedStack, openFileTab],
  );

  const activeFileTab = activeTab !== COMPOSE_TAB ? tabs.find((t) => t.path === activeTab) : undefined;
  const dirtyPaths = useMemo(
    () => new Set(tabs.filter((t) => t.dirty).map((t) => t.path)),
    [tabs],
  );

  // A4+A5: keep the ACTIVE tab fully visible right of the
  // sticky picker/compose head (re-run when the overflow
  // chevron appears and shrinks the strip viewport).
  useEffect(() => {
    const el = tabTriggersRef.current.get(activeTab);
    if (!el) return;
    const list = el.closest<HTMLElement>('[data-testid="stack-file-tabs"]');
    if (!list) return;
    const elR = el.getBoundingClientRect();
    const listR = list.getBoundingClientRect();
    const visL = listR.left;
    const visR = listR.right;
    if (elR.left < visL) list.scrollLeft += elR.left - visL - 4;
    else if (elR.right > visR) list.scrollLeft += elR.right - visR + 4;
  }, [activeTab, tabs.length, tabsOverflow]);

  // A5: overflow detection — measure the strip, observe
  // resizes (monaco container, fullscreen, tab add/close).
  // Hysteresis: once overflowing, stay overflowing until the
  // strip fits with room for the chevron slot, so the chevron
  // never flickers at the boundary width.
  useEffect(() => {
    const list = tablistRef.current;
    if (!list) return;
    let raf = 0;
    const measure = () => {
      cancelAnimationFrame(raf);
      raf = requestAnimationFrame(() => {
        const el = tablistRef.current;
        if (!el) return;
        setTabsOverflow((prev) => (prev ? el.scrollWidth > el.clientWidth - 44 : el.scrollWidth > el.clientWidth + 1));
      });
    };
    measure();
    const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(measure) : null;
    ro?.observe(list);
    if (list.firstElementChild) ro?.observe(list.firstElementChild);
    return () => {
      cancelAnimationFrame(raf);
      ro?.disconnect();
    };
  }, [tabs]);
  useEffect(() => {
    if (!tabsOverflow) setOverflowOpen(false);
  }, [tabsOverflow]);

  // A5: overflow menu dismiss — Esc/outside click closes and
  // focus returns to the chevron.
  useEffect(() => {
    if (!overflowOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        setOverflowOpen(false);
        requestAnimationFrame(() => overflowBtnRef.current?.focus());
      }
    };
    const onPointer = (e: MouseEvent) => {
      const target = e.target as Node | null;
      if (!target) return;
      if (overflowMenuRef.current?.contains(target)) return;
      if (overflowBtnRef.current?.contains(target)) return;
      setOverflowOpen(false);
    };
    document.addEventListener("keydown", onKey, true);
    document.addEventListener("mousedown", onPointer);
    return () => {
      document.removeEventListener("keydown", onKey, true);
      document.removeEventListener("mousedown", onPointer);
    };
  }, [overflowOpen]);

  // Session 115/127: deploy half of Save & Deploy — with
  // onDeploy the parent owns the async job (ADR 0044) and its
  // DeployStatusBar shows the outcome; sync path awaits
  // api.deploy and a throw surfaces in compose-error.
  // Returns false only when the sync deploy threw.
  const runDeployHalf = async (): Promise<boolean> => {
    if (onDeploy) {
      onDeploy();
      return true;
    }
    try {
      await api.deploy(stack, peer);
      return true;
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      return false;
    }
  };

  // Today's Save & Deploy sequence byte-identical: save ->
  // onDeploy/deploy -> (runSave already fired onSaved).
  const saveDeploy = async () => {
    if (content === null) return;
    if (!(await runSave())) return;
    await runDeployHalf();
  };

  // --- WP-7 backup-before-deploy (§3.2-3.4) -------------------
  type BackupChoice = "full" | "compose" | "none";
  type BackupPhase = "idle" | "choosing" | "backing-up" | "failed";
  const [backupPhase, setBackupPhase] = useState<BackupPhase>("idle");
  const [backupChoice, setBackupChoice] = useState<BackupChoice>("none");
  const [backupEst, setBackupEst] = useState<BackupEstimateResponse | null>(null);
  const [backupEstError, setBackupEstError] = useState<string | null>(null);
  const [backupEstimating, setBackupEstimating] = useState(false);
  const [backupFailedError, setBackupFailedError] = useState<string | null>(null);
  const [backupJobId, setBackupJobId] = useState<string | null>(null);
  const [backupResult, setBackupResult] = useState<string | null>(null);
  const backupChoiceRef = useRef<BackupChoice>("none");
  const autoKindPrefixRef = useRef<string | null>(null);
  const backupJobIdRef = useRef<string | null>(null);
  const dialogOpen = backupPhase !== "idle";
  const backupBusy = backupPhase === "backing-up";
  const hostLabel = peer === undefined ? "this peer" : shortPeerLabel(peer);

  // 549 predeploy dispatch: fetched once per mount (peer-aware).
  // null = unsettled; "ask" after a failed/absent-field-unreadable GET
  // (pre-548 peer degrade, spec §B.4.3 — dialog w/ full preselect).
  type PredeploySetting = "compose-only" | "full" | "ask" | "none";
  const [predeploySetting, setPredeploySetting] = useState<PredeploySetting | null>(null);
  // pwSet/fetchFailed live in predeployRef (dispatch reads them
  // synchronously); kept in state only to trigger note re-render
  // via predeploySetting — see applyPredeploy.
  const [, setPredeployPwSet] = useState<boolean | null>(null);
  const [, setPredeployFetchFailed] = useState(false);
  // 552b: refs mirror the state so a click handler can read the
  // just-refetched values synchronously; the latch guards every
  // Save & Deploy entry against re-entrancy (request 2/3).
  const predeployRef = useRef<{ setting: PredeploySetting | null; pwSet: boolean | null; failed: boolean }>({ setting: null, pwSet: null, failed: false });
  const applyPredeploy = useCallback((setting: PredeploySetting, pwSet: boolean | null, failed: boolean) => {
    predeployRef.current = { setting, pwSet, failed };
    setPredeploySetting(setting);
    setPredeployPwSet(pwSet);
    setPredeployFetchFailed(failed);
  }, []);
  const fetchPredeploy = useCallback(async (): Promise<{ setting: PredeploySetting; pwSet: boolean | null; failed: boolean }> => {
    try {
      const res = await api.backupSettings(stack, peer);
      const v = res?.scope?.predeploy_backup;
      if (v === "compose-only" || v === "full" || v === "ask" || v === "none") {
        const out = { setting: v as PredeploySetting, pwSet: res?.password_set === true, failed: false };
        applyPredeploy(out.setting, out.pwSet, out.failed);
        return out;
      }
      // Absent/unknown field (pre-548 peer without the field):
      // unknown safety choice -> ask dialog (degrade arm).
      const out = { setting: "ask" as PredeploySetting, pwSet: res?.password_set === true, failed: true };
      applyPredeploy(out.setting, out.pwSet, out.failed);
      return out;
    } catch {
      // Failure degrades to ask (spec §B.4.3) — never block deploy.
      const out = { setting: "ask" as PredeploySetting, pwSet: null, failed: true };
      applyPredeploy(out.setting, out.pwSet, out.failed);
      return out;
    }
  }, [stack, peer, applyPredeploy]);
  useEffect(() => {
    predeployRef.current = { setting: null, pwSet: null, failed: false };
    setPredeploySetting(null);
    setPredeployPwSet(null);
    setPredeployFetchFailed(false);
    void fetchPredeploy();
  }, [fetchPredeploy]);
  // 552b: keep the note fresh on window focus too (cheap GET,
  // same arm); the dispatch-time refetch below is the mandatory one.
  useEffect(() => {
    const onFocus = () => { void fetchPredeploy(); };
    window.addEventListener("focus", onFocus);
    document.addEventListener("visibilitychange", onFocus);
    return () => {
      window.removeEventListener("focus", onFocus);
      document.removeEventListener("visibilitychange", onFocus);
    };
  }, [fetchPredeploy]);
  // 576 visibility-return: editor stays mounted-hidden across
  // stack-detail tab switches — an IntersectionObserver on the
  // root refetches while hidden→visible (latch: first fire is
  // the mount fire, skipped; content must be loaded).
  const ioLatchRef = useRef(false);
  const ioWasVisibleRef = useRef<boolean | null>(null);
  useEffect(() => {
    const el = containerRef.current;
    if (!el || typeof IntersectionObserver === "undefined") return;
    const io = new IntersectionObserver((entries) => {
      for (const e of entries) {
        const vis = e.isIntersecting;
        const was = ioWasVisibleRef.current;
        ioWasVisibleRef.current = vis;
        if (!ioLatchRef.current) { ioLatchRef.current = true; continue; }
        if (vis && was === false && content !== null) void fetchPredeploy();
      }
    });
    io.observe(el);
    return () => io.disconnect();
  }, [fetchPredeploy, content]);
  // Synchronous busy latch: set before any async work on every
  // Save & Deploy entry; cleared on settle. Re-entrant
  // clicks/Enter while an estimate/job is in flight are no-ops.
  const dispatchLatchRef = useRef(false);
  const withLatch = useCallback(async (fn: () => Promise<void> | void): Promise<void> => {
    if (dispatchLatchRef.current) return;
    dispatchLatchRef.current = true;
    try {
      await fn();
    } finally {
      dispatchLatchRef.current = false;
    }
  }, []);
  const predeployNoteText: Record<PredeploySetting, string> = {
    "compose-only": "Before deploying, Ferriage automatically saves a files-only backup of this stack — change this in the Backups tab.",
    full: "Before deploying, Ferriage automatically saves a full backup (files + data volumes) of this stack — change this in the Backups tab.",
    ask: "You'll be asked whether to back up before deploying — change this in the Backups tab.",
    none: "No automatic backup before deploying — change this in the Backups tab.",
  };

  const paintBackupError = (job: BackupJob | null, err: unknown): string => {
    if (err !== null && err !== undefined) return err instanceof Error ? err.message : String(err);
    return job?.error || job?.result?.detail || "backup failed";
  };

  const openBackupDialog = (fetchFailedOverride?: boolean) => {
    if (content === null || !dirty || saving) return;
    setBackupResult(null);
    setBackupFailedError(null);
    setBackupEst(null);
    setBackupEstError(null);
    setBackupEstimating(true);
    setBackupChoice("none");
    backupChoiceRef.current = "none";
    setBackupPhase("choosing");
    void (async () => {
      try {
        const est = await api.backupEstimate(stack, { include_volumes: true }, peer);
        setBackupEst(est);
        // Availability per §3.3 table (BackupDialog §5 order):
        // unreadable adopted (settled, files_bytes==0) disables
        // both; pw-unset disables both; otherwise runnable.
        const unreadable = est.adopted === true && est.files_bytes === 0;
        const pwOff = est.password_set === false;
        if (!unreadable && !pwOff) {
          // 549 §B.3: ask-mode preselects files-only (compose) —
          // except the pre-548 fetch-fail degrade, which keeps
          // the 531 full preselect (§B.4.3).
          const pick: BackupChoice = (fetchFailedOverride ?? predeployRef.current.failed) ? "full" : "compose";
          setBackupChoice(pick);
          backupChoiceRef.current = pick;
        }
      } catch (err) {
        setBackupEstError(err instanceof Error ? err.message : String(err));
        setBackupChoice("none");
        backupChoiceRef.current = "none";
      } finally {
        setBackupEstimating(false);
      }
    })();
  };

  const closeBackupDialog = () => {
    if (backupBusy) return;
    setBackupPhase("idle");
    setBackupFailedError(null);
  };

  // 549 automatic arm (compose-only/full + menu override): the
  // job runs in the existing dialog chrome (backing-up/failed
  // phases only, never "choosing"). `kindPrefix` is the strip's
  // "Files-only backup ·" / "Full backup ·" lingo-v2 prefix; the
  // ask arm keeps its byte-identical strip (no prefix).
  const runAutomaticBackup = async (choice: BackupChoice, kindPrefix: string | null) => {
    setBackupPhase("backing-up");
    setBackupFailedError(null);
    setBackupJobId(null);
    backupJobIdRef.current = null;
    backupChoiceRef.current = choice;
    try {
      const job = await runBackupJobToSettled(
        stack,
        peer,
        { kind: "backup", include_volumes: choice === "full" },
        (j) => {
          backupJobIdRef.current = j.id;
          setBackupJobId(j.id);
        },
        () => false,
      );
      if (job.status !== "done") {
        const msg = job.status === "cancelled" ? job.error || "backup cancelled" : paintBackupError(job, null);
        setBackupFailedError(msg);
        setBackupPhase("failed");
        return;
      }
      const base = kindPrefix ? `${kindPrefix} · ${backupDoneLine(job)}` : backupDoneLine(job);
      setBackupPhase("idle");
      setBackupResult(`${base} — saving…`);
      if (!(await runSave())) {
        setBackupResult(`${base} · save refused — stack unchanged`);
        return;
      }
      const deployed = await runDeployHalf();
      setBackupResult(deployed ? `${base} — saved; ${onDeploy ? "deploy started" : "deployed"}` : `${base} · compose saved · deploy failed`);
    } catch (err) {
      setBackupFailedError(paintBackupError(null, err));
      setBackupPhase("failed");
    }
  };

  const runBackupThenSaveDeploy = async () => {
    await withLatch(async () => {
      const choice = backupChoiceRef.current;
      if (choice === "none") {
        setBackupPhase("idle");
        await saveDeploy();
        return;
      }
      await runAutomaticBackup(choice, null);
    });
  };

  // 549 pw-unset degrade (automatic modes + menu override): skip
  // the job entirely, saveDeploy, strip names the host. Never
  // attempt-and-fail. 552b copy: host word = hostname when the
  // peer ref carries one (shortPeerLabel collapses hex ids —
  // pwHostWord maps those to "this host", never raw hex).
  const runPwUnsetDegrade = async () => {
    setBackupResult(`No backup taken — no backup password configured on this host. ${pwHostWord(hostLabel)} can't back up until one is set — saved and deployed without a backup.`);
    await saveDeploy();
  };

  // 552b: refetch settings FRESH at dispatch (one cheap GET at
  // click) — the mount-time value may be stale after a Backups-tab
  // change. Fetch failure degrades into the ask arm, never blocks.
  const dispatchSaveDeploy = () => {
    if (content === null || !dirty || saving) return;
    if (dispatchLatchRef.current) return;
    void withLatch(async () => {
      const fresh = await fetchPredeploy();
      const setting = fresh.setting;
      if (setting === "none") {
        await saveDeploy();
        return;
      }
      if ((setting === "compose-only" || setting === "full") && fresh.pwSet === false) {
        await runPwUnsetDegrade();
        return;
      }
      if (setting === "compose-only") {
        autoKindPrefixRef.current = "Files-only backup";
        setBackupResult(null);
        await runAutomaticBackup("compose", "Files-only backup");
        return;
      }
      if (setting === "full") {
        autoKindPrefixRef.current = "Full backup";
        setBackupResult(null);
        await runAutomaticBackup("full", "Full backup");
        return;
      }
      autoKindPrefixRef.current = null;
      openBackupDialog(fresh.failed);
      // The dialog stays open for the operator; release the latch
      // once the estimate has been kicked off (openBackupDialog
      // fires it synchronously) so dialog Continue — itself
      // latched — owns the next step. Estimate-in-flight
      // re-clicks are blocked by the open dialog (button disabled
      // via dialogOpen) plus this latch window.
    });
  };

  const dispatchFullMenuOverride = () => {
    if (content === null || !dirty || saving) return;
    if (dispatchLatchRef.current) return;
    void withLatch(async () => {
      const fresh = await fetchPredeploy();
      if (fresh.pwSet === false) {
        await runPwUnsetDegrade();
        return;
      }
      autoKindPrefixRef.current = "Full backup";
      setBackupResult(null);
      await runAutomaticBackup("full", "Full backup");
    });
  };

  const cancelRunningBackup = async () => {
    const id = backupJobIdRef.current;
    if (!id) return;
    try {
      await api.cancelBackupJob(stack, id, peer);
    } catch {
      /* poll settles it cancelled */
    }
  };

  const continueWithoutBackup = async () => {
    const detail = backupFailedError;
    setBackupPhase("idle");
    setBackupFailedError(null);
    setBackupResult(`No backup taken — continued without a backup after the backup failed.${detail ? ` ${detail}` : ""}`);
    await saveDeploy();
  };

  // 549 retry from the failure panel must re-run the AUTOMATIC
  // arm when the failure came from an automatic/menu run (strip
  // keeps its kind prefix), and the ask arm when it came from
  // the dialog. runAutomaticBackup sets backupChoiceRef, so the
  // ref distinguishes them only via the phase history — track
  // the automatic prefix explicitly.
  const runBackupThenSaveDeployWithPrefix = async () => {
    const choice = backupChoiceRef.current;
    if (choice === "none") {
      setBackupPhase("idle");
      await saveDeploy();
      return;
    }
    await runAutomaticBackup(choice, autoKindPrefixRef.current);
  };

  // Session 118: plain Deploy. Deploy runs the LAST
  // SAVED compose — if the editor is dirty the deploy
  // would silently run the old file. The confirm below
  // warns about exactly that before anything runs.
  const [confirmDeploy, setConfirmDeploy] = useState(false);
  const [localDeploying, setLocalDeploying] = useState(false);
  const busy = deploying ?? localDeploying;
  const deployOnly = async () => {
    setConfirmDeploy(false);
    if (onDeploy) {
      onDeploy();
      return;
    }
    setLocalDeploying(true);
    setError(null);
    try {
      await api.deploy(stack, peer);
      onSaved?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLocalDeploying(false);
    }
  };

  // A5: overflow menu pick — activate (the scroll effect
  // above brings the tab into view) and close the menu.
  const selectOverflowTab = (path: string) => {
    setOverflowOpen(false);
    activateTab(path);
  };

  const statusParts = (() => {
    // A4: path head (dir/) + tail (basename) so narrow widths
    // collapse the middle of long paths; head+tail+rest is
    // byte-identical to the pre-A4 status string.
    const split = (path: string) => {
      const i = path.lastIndexOf("/");
      return i >= 0 ? { head: path.slice(0, i + 1), tail: path.slice(i + 1) } : { head: "", tail: path };
    };
    if (activeTab === COMPOSE_TAB) {
      if (content === null || content === undefined) return { ...split("compose.yaml"), rest: " \u00b7 loading\u2026" };
      const lines = content.split("\n").length;
      const state = readOnly ? "read-only" : dirty ? "unsaved changes" : savedAt ? `saved ${new Date(savedAt).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" })}` : "saved";
      return { ...split("compose.yaml"), rest: ` \u00b7 ${fmtBytes(content.length)} \u00b7 ${lines} ${lines === 1 ? "line" : "lines"} \u00b7 yaml \u00b7 ${external ? "this host only" : "synced"} \u00b7 ${state}` };
    }
    const t = activeFileTab;
    if (!t) return { head: "", tail: "", rest: "" };
    const state = t.loading ? "loading\u2026" : t.dirty ? "unsaved changes" : t.savedAt ? `saved ${new Date(t.savedAt).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" })}` : "saved";
    if (t.kind === "binary") return { ...split(t.path), rest: ` \u00b7 ${fmtBytes(t.size)} \u00b7 binary \u00b7 ${t.synced ? "synced" : "this host only"} \u00b7 download to view` };
    if (t.kind === "text-too-large") return { ...split(t.path), rest: ` \u00b7 ${fmtBytes(t.size)} \u00b7 too large to edit here \u00b7 ${t.synced ? "synced" : "this host only"} \u00b7 download to view` };
    const lines = t.content.split("\n").length;
    const lang = stackFileLanguage(t.path);
    return { ...split(t.path), rest: ` \u00b7 ${fmtBytes(t.size)} \u00b7 ${lines} lines \u00b7 ${lang} \u00b7 ${t.synced ? "synced" : "this host only"} \u00b7 ${state}` };
  })();

  return (
    <div
      ref={containerRef}
      data-testid="compose-editor"
      className={`${fill ? "flex min-h-0 flex-1 flex-col max-md:min-h-[60dvh]" : "mt-4 border-t pt-4"}${fsFallback ? " fixed inset-0 z-50 h-dvh w-dvw overflow-auto bg-background p-2" : ""}${fsNative ? " bg-background" : ""}`}
      onDragEnter={(e) => {
        if (!canUpload || !Array.from(e.dataTransfer.types ?? []).includes("Files")) return;
        e.preventDefault();
        dragDepthRef.current += 1;
        setDragOver(true);
      }}
      onDragOver={(e) => {
        if (!canUpload || !Array.from(e.dataTransfer.types ?? []).includes("Files")) return;
        e.preventDefault();
      }}
      onDragLeave={() => {
        if (!canUpload) return;
        dragDepthRef.current -= 1;
        if (dragDepthRef.current <= 0) {
          dragDepthRef.current = 0;
          setDragOver(false);
        }
      }}
      onDrop={onDrop}
    >
      <div className="flex items-center gap-2 max-md:px-3">
      <span ref={pickerWrapRef} className="inline-flex shrink-0" data-testid="stack-files-picker-wrap">
        <StackFilesExplorer
          stack={stack}
          peer={peer}
          buttonOnly
          open={pickerOpen588}
          onOpenChange={(v) => { setPickerOpen588(v); if (v) setNewPromptOpen(false); }}
          dirtyPaths={dirtyPaths}
          onSelectFile={(path) => void openFileTab(path)}
          onAddFiles={(files) => void uploadFiles(files)}
          onCreateFile={createAndOpen}
          uploading={uploading}
        />
      </span>
      <div
        role="tablist"
        aria-label="Open files"
        data-testid="stack-file-tabs"
        ref={tablistRef}
        className="scrollbar-none flex min-w-0 flex-1 items-center gap-1 overflow-x-auto pb-1"
        onKeyDown={(e) => {
          if (e.key !== "ArrowRight" && e.key !== "ArrowLeft") return;
          if ((e.target as HTMLElement).closest?.('[data-testid="stack-files-chip"]')) return;
          const order = [COMPOSE_TAB, ...tabs.map((t) => t.path)];
          const idx = order.indexOf(activeTabRef.current);
          if (idx < 0) return;
          const next = e.key === "ArrowRight" ? order[(idx + 1) % order.length] : order[(idx - 1 + order.length) % order.length];
          e.preventDefault();
          activateTab(next);
          requestAnimationFrame(() => tabTriggersRef.current.get(next)?.focus());
        }}
      >
        {canUpload && (
          <input
            type="file"
            className="hidden"
            data-testid="stack-file-upload-input"
            aria-label="Add file to this stack"
            onChange={(e) => {
              const files = Array.from(e.target.files ?? []);
              e.target.value = "";
              if (files.length) void uploadFiles(files);
            }}
          />
        )}
        <div className="flex shrink-0 items-center gap-1">
          <button
            type="button"
            role="tab"
            id="stack-file-tab-compose"
            aria-selected={activeTab === COMPOSE_TAB}
            aria-controls="stack-file-panel"
            data-testid="stack-file-tab-compose"
            ref={(el) => { tabTriggersRef.current.set(COMPOSE_TAB, el); }}
            className={cn("flex h-10 shrink-0 items-center gap-1.5 rounded-md border px-2.5 text-sm font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring", activeTab === COMPOSE_TAB ? "border-primary bg-primary/10 text-foreground" : "border-border bg-muted/40 text-muted-foreground hover:bg-accent")}
            onClick={() => activateTab(COMPOSE_TAB)}
            title="compose.yaml — pinned, always here"
          >
            <Pin className="size-3.5 shrink-0" aria-hidden />
            <span className="max-w-36 truncate">compose.yaml</span>
            {dirty && activeTab !== COMPOSE_TAB && <span className="size-2 shrink-0 rounded-full bg-amber-500" aria-label="Unsaved changes in compose.yaml" />}
          </button>
        </div>
        {tabs.map((tab) => (
          <div
            key={tab.path}
            className={cn("flex h-10 shrink-0 items-center gap-1 rounded-md border px-1.5", activeTab === tab.path ? "border-primary bg-primary/10" : "border-border bg-muted/40 hover:bg-accent")}
          >
            <button
              type="button"
              role="tab"
              id={`stack-file-tab-${tab.path}`}
              aria-selected={activeTab === tab.path}
              aria-controls="stack-file-panel"
              data-testid={`stack-file-tab-${tab.path}`}
              ref={(el) => { tabTriggersRef.current.set(tab.path, el); }}
              className="flex min-w-0 items-center gap-1.5 rounded-md px-1 py-1 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              onClick={() => activateTab(tab.path)}
              title={tab.path}
            >
              {fileKindIcon(tab.path, tab.kind)}
              <span className="max-w-36 truncate">{basename(tab.path)}</span>
              {tab.dirty && (
                <span className="size-2 shrink-0 rounded-full bg-amber-500" data-testid={`stack-file-dirty-${tab.path}`} role="img" aria-label={`Unsaved changes in ${tab.path}`} />
              )}
            </button>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-8 w-8 shrink-0"
              data-testid={`stack-file-close-${tab.path}`}
              aria-label={`Close ${tab.path}`}
              onClick={() => closeTab(tab.path)}
            >
              <X className="size-4" aria-hidden />
            </Button>
          </div>
        ))}
      </div>
      <div className="relative flex shrink-0 items-center gap-1" data-testid="stack-file-pinned-actions">
        {tabsOverflow && (
          <>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-10 w-10 shrink-0"
              data-testid="stack-file-overflow-btn"
              aria-label="Show all open files"
              aria-haspopup="menu"
              aria-expanded={overflowOpen}
              aria-controls="stack-file-overflow-menu"
              title="Show all open files"
              ref={overflowBtnRef}
              onClick={() => setOverflowOpen((v) => !v)}
            >
              <ChevronDown className={cn("size-4 transition-transform", overflowOpen && "rotate-180")} aria-hidden />
            </Button>
            {overflowOpen && (
              <div
                ref={overflowMenuRef}
                id="stack-file-overflow-menu"
                data-testid="stack-file-overflow-menu"
                role="menu"
                aria-label="Open files"
                className="absolute right-0 top-full z-50 mt-1 max-h-[min(70dvh,360px)] w-[min(92vw,320px)] overflow-y-auto rounded-xl border bg-popover p-1 text-popover-foreground shadow-lg"
              >
                {[COMPOSE_TAB, ...tabs.map((t) => t.path)].map((path) => {
                  const isActive = activeTab === path;
                  const tab = path === COMPOSE_TAB ? undefined : tabs.find((t) => t.path === path);
                  const isDirty = path === COMPOSE_TAB ? dirty && activeTab !== COMPOSE_TAB : !!tab?.dirty;
                  return (
                    <button
                      key={path}
                      type="button"
                      role="menuitemradio"
                      aria-checked={isActive}
                      data-testid={`stack-file-overflow-item-${path}`}
                      title={path === COMPOSE_TAB ? "compose.yaml" : path}
                      className={cn("flex min-h-10 w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring", isActive && "bg-accent font-medium")}
                      onClick={() => selectOverflowTab(path)}
                    >
                      {path === COMPOSE_TAB ? <Pin className="size-4 shrink-0" aria-hidden /> : fileKindIcon(path, tab?.kind ?? "text")}
                      <span className="min-w-0 flex-1 truncate">{path === COMPOSE_TAB ? "compose.yaml" : basename(path)}</span>
                      {isDirty && (
                        <span className="size-2 shrink-0 rounded-full bg-amber-500" data-testid={`stack-file-overflow-dirty-${path}`} role="img" aria-label={`Unsaved changes in ${path === COMPOSE_TAB ? "compose.yaml" : path}`} />
                      )}
                      {isActive && <Check className="size-4 shrink-0" aria-hidden />}
                    </button>
                  );
                })}
              </div>
            )}
          </>
        )}
        {canUpload && (
          <>
          <Button
            ref={newTabBtnRef}
            type="button"
            variant="ghost"
            size="icon"
            className="h-10 w-10 shrink-0"
            data-testid="stack-file-new-tab"
            aria-label="New file"
            aria-haspopup="dialog"
            aria-expanded={newPromptOpen}
            title="New file — creates an empty file and opens it"
            disabled={uploading}
            onClick={() => { setPickerOpen588(false); setNewPromptOpen((v) => !v); }}
          >
            <Plus className="size-4" aria-hidden />
          </Button>
          <NewFilePrompt
            stack={stack}
            peer={peer}
            anchorRef={newTabBtnRef}
            open={newPromptOpen && canUpload}
            onClose={() => setNewPromptOpen(false)}
            onCreated={createAndOpen}
          />
          </>
        )}
        {canUpload && (
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="h-10 w-10 shrink-0"
            data-testid="stack-file-upload-btn"
            aria-label="Add file"
            title="Add file — uploads into this stack"
            disabled={uploading}
            onClick={() => {
              const input = containerRef.current?.querySelector<HTMLInputElement>('[data-testid="stack-file-upload-input"]');
              input?.click();
            }}
          >
            <Upload className="size-4" aria-hidden />
          </Button>
        )}
        <span className="hidden shrink-0 items-center gap-1 xl:flex">
        {activeTab === COMPOSE_TAB &&
          (readOnly ? (
            <Badge variant="secondary" data-testid="compose-readonly">
              external — read-only: checkout not writable from this peer
            </Badge>
          ) : external ? (
            <>
              <Badge variant="outline" data-testid="compose-external-writable">
                external — edits the checkout in place · not synced
              </Badge>
              {dirty && <Badge variant="secondary">unsaved</Badge>}
              {savedAt && !dirty && <Badge variant="default">saved</Badge>}
            </>
          ) : (
            <>
              {dirty && <Badge variant="secondary">unsaved</Badge>}
              {savedAt && !dirty && <Badge variant="default">saved</Badge>}
            </>
          ))}
        {activeTab !== COMPOSE_TAB && activeFileTab && !activeFileTab.writable && (
          <Badge variant="secondary" data-testid="stack-file-readonly">read-only — this file can't be changed here</Badge>
        )}
        </span>
        <span className="flex items-center gap-2">
          {activeTab === COMPOSE_TAB ? (
            readOnly ? (
              <>
                <Button size="sm" className="max-md:h-10 [@media(pointer:coarse)]:h-10" onClick={() => void save()} disabled data-testid="compose-save">
                  <Save className="size-4" /> Save
                </Button>
                <Button size="sm" variant="ghost" className="h-10 min-w-10 max-md:h-10 [@media(pointer:coarse)]:h-10" onClick={() => void toggleFullscreen()} data-testid="compose-fullscreen-btn" aria-label="Fullscreen" aria-pressed={isFs} title={isFs ? "Exit fullscreen" : "Fullscreen"}>
                  {isFs ? <Minimize className="size-4" /> : <Maximize className="size-4" />}
                </Button>
              </>
            ) : (
              <>
                <Button size="sm" className="max-md:h-10 [@media(pointer:coarse)]:h-10" onClick={dispatchSaveDeploy} disabled={saving || backupBusy || dialogOpen || content === null || !dirty} data-testid="compose-save-deploy" title="Save, then deploy (pull + recreate + health gate)" aria-haspopup="dialog">
                  <Save className="size-4" /> {backupBusy ? "Backing up…" : saving ? "Working…" : "Save & Deploy"}
                </Button>
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button size="sm" variant="ghost" className="h-10 min-w-10 max-md:h-10 [@media(pointer:coarse)]:h-10" disabled={saving || backupBusy || dialogOpen} data-testid="compose-more-btn" aria-label="More actions" aria-haspopup="menu">
                      <MoreHorizontal className="size-4" />
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end" data-testid="compose-more-menu">
                    <DropdownMenuItem data-testid="compose-save" title="Save without deploying" disabled={saving || backupBusy || dialogOpen || content === null || !dirty} onSelect={() => void save()}>
                      <Save className="size-4" /> Save
                    </DropdownMenuItem>
                    <DropdownMenuItem data-testid="compose-full-backup-deploy" title="Back up fully, then save and deploy" disabled={saving || backupBusy || dialogOpen || content === null || !dirty} onSelect={() => dispatchFullMenuOverride()}>
                      <HardDrive className="size-4" /> Full backup & Save & Deploy
                    </DropdownMenuItem>
                    <DropdownMenuItem data-testid="compose-deploy" title="Deploy the last saved compose (pull + recreate + health gate)" disabled={saving || backupBusy || dialogOpen || busy || content === null} onSelect={() => (dirty ? setConfirmDeploy(true) : void deployOnly())}>
                      <Rocket className="size-4" /> Deploy
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
                <Button size="sm" variant="ghost" className="h-10 min-w-10 max-md:h-10 [@media(pointer:coarse)]:h-10" onClick={() => void toggleFullscreen()} data-testid="compose-fullscreen-btn" aria-label="Fullscreen" aria-pressed={isFs} title={isFs ? "Exit fullscreen" : "Fullscreen"}>
                  {isFs ? <Minimize className="size-4" /> : <Maximize className="size-4" />}
                </Button>
              </>
            )
          ) : activeFileTab && (activeFileTab.kind === "binary" || activeFileTab.kind === "text-too-large") ? (
            <>
              <Button size="sm" className="max-md:h-10 [@media(pointer:coarse)]:h-10" data-testid="stack-file-download" aria-label={`Download ${activeFileTab.path}`} onClick={() => void doDownload(activeFileTab.path)}>
                <FileBox className="size-4" /> Download
              </Button>
              <Button size="sm" variant="ghost" className="h-10 min-w-10 max-md:h-10 [@media(pointer:coarse)]:h-10" onClick={() => void toggleFullscreen()} data-testid="compose-fullscreen-btn" aria-label="Fullscreen" aria-pressed={isFs} title={isFs ? "Exit fullscreen" : "Fullscreen"}>
                {isFs ? <Minimize className="size-4" /> : <Maximize className="size-4" />}
              </Button>
            </>
          ) : (
            <>
              <Button
                size="sm"
                className="max-md:h-10 [@media(pointer:coarse)]:h-10"
                data-testid="stack-file-save"
                disabled={!activeFileTab?.dirty || !activeFileTab?.writable || activeFileTab?.loading}
                onClick={() => activeFileTab && void saveFileTab(activeFileTab.path)}
              >
                <Save className="size-4" /> Save
              </Button>
              <Button size="sm" variant="ghost" className="h-10 min-w-10 max-md:h-10 [@media(pointer:coarse)]:h-10" onClick={() => void toggleFullscreen()} data-testid="compose-fullscreen-btn" aria-label="Fullscreen" aria-pressed={isFs} title={isFs ? "Exit fullscreen" : "Fullscreen"}>
                {isFs ? <Minimize className="size-4" /> : <Maximize className="size-4" />}
              </Button>
            </>
          )}
        </span>
      </div>
      </div>
      <p
        data-testid="stack-file-status"
        className="mt-1 flex min-w-0 max-w-full items-baseline text-xs text-muted-foreground max-md:px-3"
        title={statusParts.tail ? `${statusParts.head}${statusParts.tail}${activeFileTab?.sha256 ? ` \u00b7 sha256 ${activeFileTab.sha256}` : ""}` : undefined}
      >
        <span className="flex min-w-0 items-baseline">
          <span className="min-w-0 max-w-40 truncate">{statusParts.head}</span>
          <span className="shrink-0">{statusParts.tail}</span>
        </span>
        <span className="min-w-0 shrink truncate">
          {statusParts.rest}
          {updatedNote && <span data-testid="stack-file-updated-note"> \u00b7 {updatedNote}</span>}
          {uploadResult && <span data-testid="stack-file-upload-result"> \u00b7 {uploadResult}</span>}
          {uploading && <span data-testid="stack-file-uploading"> \u00b7 Adding files\u2026</span>}
        {activeTab !== COMPOSE_TAB && activeFileTab?.kind === "text" && (
          <span className="hidden shrink-0 min-[480px]:inline" data-testid="stack-file-save-note">
            {" \u00b7 Save only \u2014 deploy runs the compose file"}
          </span>
        )}
        </span>
      </p>

      {error && activeTab === COMPOSE_TAB && (
        <p data-testid="compose-error" className="mt-2 flex items-start gap-2 text-sm text-destructive">
          <X className="mt-0.5 size-4" /> {error}
        </p>
      )}
      {activeFileTab?.error && (
        <p data-testid="stack-file-error" className="mt-2 flex items-start gap-2 text-sm text-destructive" role="alert">
          <X className="mt-0.5 size-4" /> {activeFileTab.error}
        </p>
      )}
      {activeFileTab?.conflict && (
        <div data-testid="stack-file-conflict" role="alert" className="mt-2 flex flex-wrap items-center gap-2 rounded-md border border-amber-500/50 bg-amber-500/10 p-2 text-sm max-md:mx-3">
          <span className="text-amber-900 dark:text-amber-200">
            {activeFileTab.conflict} <span className="text-muted-foreground">Your edits are still here — nothing was overwritten.</span>
          </span>
          <span className="ml-auto flex gap-2">
            <Button size="sm" variant="outline" className="max-md:h-10" data-testid="stack-file-reload" onClick={() => void reloadFileTab(activeFileTab.path)}>
              Reload file
            </Button>
            <Button size="sm" variant="ghost" className="max-md:h-10" data-testid="stack-file-keep-editing" onClick={() => patchTab(activeFileTab.path, { conflict: null })}>
              Keep editing
            </Button>
          </span>
        </div>
      )}
      {backupResult && activeTab === COMPOSE_TAB && (
        <p data-testid="compose-backup-result" className="mt-2 flex items-start gap-2 rounded-md border border-emerald-500/40 bg-emerald-500/10 p-2 text-sm text-emerald-900 dark:text-emerald-200">
          <Check className="mt-0.5 size-4 shrink-0" aria-hidden />
          <span>{backupResult}</span>
        </p>
      )}
      {unavailable !== null && activeTab === COMPOSE_TAB && (
        <p data-testid="compose-unavailable" className="mt-2 text-sm text-muted-foreground">
          This stack's compose file ({unavailable.path ? <code className="font-mono">{unavailable.path}</code> : "—"}) {composeEditorUnavailableCopy(unavailable)}. Its services, logs and stats above still work.
        </p>
      )}
      {confirmDeploy && activeTab === COMPOSE_TAB && (
        <div data-testid="compose-deploy-confirm" className="mt-2 flex flex-wrap items-center gap-2 rounded-md border border-amber-500/50 bg-amber-500/10 p-2 text-sm">
          <span className="text-amber-600 dark:text-amber-400">
            unsaved changes — Deploy runs the <strong>last saved</strong> compose, not the editor content.
          </span>
          <span className="ml-auto flex gap-2">
            <Button size="sm" variant="outline" onClick={() => void deployOnly()} data-testid="compose-deploy-confirm-btn">
              Deploy saved anyway
            </Button>
            <Button size="sm" variant="ghost" onClick={() => setConfirmDeploy(false)} data-testid="compose-deploy-cancel-btn">
              Cancel
            </Button>
          </span>
        </div>
      )}

      <div role="tabpanel" id="stack-file-panel" aria-labelledby={activeTab === COMPOSE_TAB ? "stack-file-tab-compose" : `stack-file-tab-${activeTab}`} className={fill ? "flex min-h-0 flex-1 flex-col" : undefined}>
        {activeTab === COMPOSE_TAB && content === null && !error && unavailable === null && <p className="mt-3 text-sm text-muted-foreground">Loading compose file…</p>}
        {activeTab === COMPOSE_TAB && content !== null && (
          <div ref={monacoWrapRef} className={fill ? "mt-2 min-h-0 flex-1 overflow-hidden rounded-md border max-md:mt-2 max-md:min-h-[60dvh] max-md:rounded-none max-md:border-x-0" : "mt-2 overflow-hidden rounded-md border"} data-testid="compose-monaco">
            <Editor
              height={fill ? "100%" : "420px"}
              language="yaml"
              path={`compose-${peer ?? "local"}-${stack}.yaml`}
              theme={theme === "dark" ? "vs-dark" : "light"}
              value={content}
              onMount={(editor) => {
                editorRef.current = editor;
              }}
              onChange={(v) => {
                setContent(v ?? "");
                if (!readOnly) setDirty(true);
              }}
              beforeMount={beforeMountComposeMonaco}
              options={{
                minimap: { enabled: false },
                fontSize: 13,
                lineNumbers: "on",
                tabSize: 2,
                insertSpaces: true,
                detectIndentation: false,
                readOnly,
              }}
            />
          </div>
        )}
        {activeTab !== COMPOSE_TAB && activeFileTab && (activeFileTab.kind === "binary" || activeFileTab.kind === "text-too-large") && (
          <div data-testid={activeFileTab.kind === "binary" ? "stack-file-binary-pane" : "stack-file-toolarge-pane"} className="mt-2 flex min-h-0 flex-1 flex-col items-start justify-center gap-2 rounded-md border p-6 max-md:mx-3">
            <FileBox className="size-8 text-muted-foreground" aria-hidden />
            <p className="text-sm font-medium">{basename(activeFileTab.path)}</p>
            {activeFileTab.kind === "binary" ? (
              <p className="text-sm text-muted-foreground">Binary file — download to view. ({fmtBytes(activeFileTab.size)})</p>
            ) : (
              <p className="text-sm text-muted-foreground">Too large to edit here ({fmtBytes(activeFileTab.size)}) — download it, or replace it by uploading a smaller file.</p>
            )}
            <p className="text-xs text-muted-foreground">{activeFileTab.path} · {fmtBytes(activeFileTab.size)}{activeFileTab.synced ? " · synced" : " · this host only"}</p>
            <Button size="sm" className="max-md:h-10" data-testid="stack-file-binary-download" aria-label={`Download ${activeFileTab.path}`} onClick={() => void doDownload(activeFileTab.path)}>
              <FileBox className="size-4" /> Download
            </Button>
          </div>
        )}
        {activeTab !== COMPOSE_TAB && activeFileTab && activeFileTab.kind === "text" && (
          <div className={fill ? "mt-2 flex min-h-0 flex-1 flex-col overflow-hidden rounded-md border max-md:mt-2 max-md:min-h-[60dvh] max-md:rounded-none max-md:border-x-0" : "mt-2 overflow-hidden rounded-md border"} data-testid="stack-file-monaco">
            {activeFileTab.loading ? (
              <p className="flex items-center gap-2 p-4 text-sm text-muted-foreground" data-testid="stack-file-loading">
                <Loader2 className="size-4 animate-spin" aria-hidden /> Loading {activeFileTab.path}…
              </p>
            ) : (
              <Editor
                height={fill ? "100%" : "420px"}
                language={stackFileLanguage(activeFileTab.path)}
                path={`stackfile-${peer ?? "local"}-${stack}-${activeFileTab.path}`}
                theme={theme === "dark" ? "vs-dark" : "light"}
                value={activeFileTab.content}
                onChange={(v) => {
                  const next = v ?? "";
                  patchTab(activeFileTab.path, { content: next, dirty: next !== activeFileTab.baseContent });
                }}
                beforeMount={beforeMountComposeMonaco}
                options={{
                  minimap: { enabled: false },
                  fontSize: 13,
                  lineNumbers: "on",
                  tabSize: 2,
                  insertSpaces: true,
                  detectIndentation: false,
                  readOnly: !activeFileTab.writable,
                }}
              />
            )}
          </div>
        )}
      </div>

      {dragOver && canUpload && (
        <div data-testid="stack-files-drop-overlay" className="pointer-events-none fixed inset-3 z-50 flex items-center justify-center rounded-xl border-2 border-dashed border-primary bg-primary/10 backdrop-blur-[1px]">
          <p className="rounded-md bg-background px-4 py-2 text-sm font-medium shadow">Drop to add to {stack} — files sync to all peers</p>
        </div>
      )}

      <ConfirmDestructive
        open={closeConfirmPath !== null}
        testId="stack-file-close-confirm"
        title={`Discard changes to ${closeConfirmPath ?? ""}?`}
        consequences={[
          `Your unsaved edits to ${closeConfirmPath ?? ""} will be lost.`,
          `${closeConfirmPath ?? ""} on this host stays as it was — nothing was saved.`,
        ]}
        irreversible="This cannot be undone — the unsaved edits cannot be recovered."
        acknowledgeLabel={`Discard my changes to ${closeConfirmPath ?? ""}`}
        acknowledgeTestId="stack-file-close-acknowledge"
        confirmLabel="Discard changes"
        confirmTestId="stack-file-close-confirm-btn"
        onConfirm={() => {
          const path = closeConfirmPath;
          setCloseConfirmPath(null);
          if (path) {
            setTabs((prev) => prev.filter((t) => t.path !== path));
            if (activeTabRef.current === path) {
              const rest = tabsRef.current.filter((t) => t.path !== path);
              activateTab(rest.length ? rest[rest.length - 1].path : COMPOSE_TAB);
            }
          }
        }}
        onCancel={() => setCloseConfirmPath(null)}
      />

      <ConfirmDestructive
        open={overwritePending !== null}
        testId="stack-file-overwrite-confirm"
        title={`Replace ${overwritePending?.path ?? ""}?`}
        consequences={[
          `${overwritePending?.path ?? ""} already exists in ${stack}${overwritePending?.size !== undefined ? ` (${fmtBytes(overwritePending.size)})` : ""}.`,
          `Replacing it changes the file on all peers.`,
        ]}
        irreversible="This cannot be undone — the current version cannot be recovered from this stack."
        acknowledgeLabel={`Replace ${overwritePending?.path ?? ""}`}
        acknowledgeTestId="stack-file-overwrite-acknowledge"
        confirmLabel="Replace file"
        confirmTestId="stack-file-overwrite-confirm-btn"
        onConfirm={() => void confirmOverwrite()}
        onCancel={cancelOverwrite}
      />

      {activeTab === COMPOSE_TAB && content !== null && !readOnly && unavailable === null && predeploySetting !== null && !isFs && (
        <p className="mt-2 text-xs text-muted-foreground max-md:px-3" data-testid="compose-backup-note">
          {predeployNoteText[predeploySetting]}
        </p>
      )}
      {activeTab === COMPOSE_TAB && (
        <p className={isFs ? "hidden" : "mt-2 text-xs text-muted-foreground max-md:hidden max-md:px-3"}>
          Schema-backed autocomplete + diagnostics (monaco-yaml). Save atomically replaces the
          state file; deploy to apply. State stays a file (CONCEPT req. 6).
        </p>
      )}
      {activeTab === COMPOSE_TAB && external && !readOnly && (
        <p className={isFs ? "hidden" : "mt-1 text-xs text-muted-foreground"} data-testid="compose-external-note">
          External stack (ADR 0045): Save writes the checkout file on this host only — the
          original is kept as <code className="font-mono">&lt;file&gt;.ferriage-bak</code> in the
          same directory, nothing syncs to other peers, and only this compose file is edited
          (`.env`, other files, mounts are read-only). Adopt the stack for full parity
          (sync, export, backup).
        </p>
      )}
      {readOnly && (
        <p className={isFs ? "hidden" : "mt-1 text-xs text-muted-foreground"} data-testid="compose-readonly-note">
          Read-only: this peer cannot write the checkout file (mounted read-only or visible
          only via the Docker daemon). Deploy, logs, console, and export still work. Adopt
          the stack to make it fully manageable.
        </p>
      )}
      <Dialog open={dialogOpen} onOpenChange={(o) => { if (!o && !backupBusy) closeBackupDialog(); }}>
        <DialogContent data-testid="compose-backup-dialog" className="w-[96vw] max-w-[560px] max-md:w-[96vw]">
          <DialogTitle className="flex items-center gap-2">
            <HardDrive className="size-4 shrink-0" aria-hidden /> Back up before deploying?
          </DialogTitle>
          <DialogDescription>
            Save &amp; Deploy will first save a backup of {stack} exactly as it is now on {hostLabel} — so you can restore it later — then save your edit and deploy it.
          </DialogDescription>
          {backupPhase === "backing-up" ? (
            <div data-testid="compose-backup-running" className="flex flex-col items-start gap-2">
              <p className="flex items-center gap-2 text-sm font-medium">
                <Loader2 className="size-4 animate-spin" aria-hidden /> Backing up {stack}…
              </p>
              <p className="text-sm text-muted-foreground">
                Capturing on {hostLabel} — the stack keeps running. {backupChoice === "compose" ? "files only" : "files and volumes"}
              </p>
              <Button size="sm" variant="outline" className="h-10" data-testid="compose-backup-cancel-job" onClick={() => void cancelRunningBackup()} disabled={!backupJobId}>
                <X className="size-4" /> Cancel backup
              </Button>
            </div>
          ) : backupPhase === "failed" ? (
            <div data-testid="compose-backup-failed" className="flex flex-col items-start gap-2 rounded-md border border-destructive/50 bg-destructive/5 p-3">
              <p className="text-sm font-medium text-destructive">Backup failed — nothing was saved or deployed. Your edit is still in the editor.</p>
              <p className="text-sm text-destructive">{backupFailedError}</p>
              <span className="flex flex-wrap gap-2">
                <Button size="sm" data-testid="compose-backup-retry" onClick={() => void runBackupThenSaveDeployWithPrefix()} className="max-md:h-10">
                  Retry backup
                </Button>
                <Button size="sm" variant="outline" data-testid="compose-backup-continue-without" onClick={() => void continueWithoutBackup()} className="max-md:h-10">
                  Continue without backup
                </Button>
                <Button size="sm" variant="ghost" data-testid="compose-backup-failed-cancel" onClick={closeBackupDialog} className="max-md:h-10">
                  Cancel
                </Button>
              </span>
            </div>
          ) : (
            <>
              <div role="radiogroup" aria-label="Backup before deploying" className="flex flex-col gap-2">
                {(
                  [
                    {
                      value: "full" as BackupChoice,
                      tid: "compose-backup-opt-full",
                      label: "Full backup (files + data volumes)",
                      desc: "Everything: compose files and data volumes. It takes as long as it takes — you'll be shown the backup id when it finishes.",
                    },
                    {
                      value: "compose" as BackupChoice,
                      tid: "compose-backup-opt-compose",
                      label: "Files-only backup",
                      desc: "Stack files only — data volumes are NOT in this backup. Restoring it later replaces the files and leaves today's volumes as they are; volume data changed after this backup stays changed.",
                    },
                    {
                      value: "none" as BackupChoice,
                      tid: "compose-backup-opt-none",
                      label: "No backup",
                      desc: "Save and deploy without saving a safety backup first. Your edit replaces the current compose file, with no way back through Backups.",
                    },
                  ]
                ).map((opt) => {
                  const est = backupEst;
                  const unreadable = !!est && est.adopted === true && est.files_bytes === 0;
                  const pwOff = !!est && est.password_set === false;
                  const disabled = backupEstimating || (opt.value !== "none" && (!!backupEstError || unreadable || pwOff || !est));
                  const selected = backupChoice === opt.value;
                  return (
                    <label
                      key={opt.value}
                      className={cn(
                        "flex min-h-10 cursor-pointer items-start gap-2.5 rounded-md border p-3 transition-colors has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-ring",
                        selected ? "border-primary bg-primary/5" : "border-border hover:bg-accent/50",
                        disabled && "pointer-events-none opacity-50",
                      )}
                    >
                      <input
                        type="radio"
                        name="compose-backup-choice"
                        className="mt-0.5 size-4 shrink-0 accent-primary"
                        data-testid={opt.tid}
                        value={opt.value}
                        checked={selected}
                        disabled={disabled}
                        onChange={() => {
                          setBackupChoice(opt.value);
                          backupChoiceRef.current = opt.value;
                        }}
                      />
                      <span className="min-w-0">
                        <span className="block text-sm font-medium">{opt.label}</span>
                        <span className="block text-xs leading-snug text-muted-foreground">{opt.desc}</span>
                        {opt.value === "full" && est && !backupEstimating && (
                          <span className="mt-1 block text-xs leading-snug text-muted-foreground" data-testid="compose-backup-estimate-line">
                            {backupEstimateLine(est)}
                          </span>
                        )}
                      </span>
                    </label>
                  );
                })}
              </div>
              {!!backupEst && backupEst.password_set === false && !(backupEst.adopted === true && backupEst.files_bytes === 0) && (
                <p data-testid="compose-backup-nopassword-reason" className="text-xs leading-snug text-muted-foreground">
                  The backup options above are off — no backup password configured on this host.
                </p>
              )}
              {backupEstimating && (
                <p data-testid="compose-backup-estimating" className="flex items-center gap-2 text-sm text-muted-foreground">
                  <Loader2 className="size-4 animate-spin" aria-hidden /> Measuring {stack}…
                </p>
              )}
              {backupEstError && (
                <p data-testid="compose-backup-estimate-error" className="rounded-md border border-destructive/50 bg-destructive/5 p-2 text-sm text-destructive">
                  {backupEstError}
                </p>
              )}
              {!!backupEst && backupEst.password_set === false && !(backupEst.adopted === true && backupEst.files_bytes === 0) && (
                <p data-testid="compose-backup-nopassword" className="flex items-start gap-2 rounded-md border border-amber-500/50 bg-amber-500/10 p-2 text-sm text-amber-900 dark:text-amber-200">
                  <KeyRound className="mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden />
                  <span>{backupPwBannerCopy(pwHostWord(hostLabel))}</span>
                </p>
              )}
              {!!backupEst && adoptedEstimateNote(backupEst) && (
                <p data-testid="compose-backup-adopted-note" className="flex items-start gap-2 text-xs leading-snug text-muted-foreground">
                  <PackageOpen className="mt-0.5 size-3.5 shrink-0" aria-hidden />
                  <span>{adoptedEstimateNote(backupEst)}</span>
                </p>
              )}
              <div className="flex flex-wrap items-center gap-2">
                <span className="ml-auto flex gap-2">
                  <Button variant="ghost" data-testid="compose-backup-cancel" onClick={closeBackupDialog} className="max-md:h-10">
                    Cancel
                  </Button>
                  <Button
                    data-testid="compose-backup-continue"
                    onClick={() => void runBackupThenSaveDeploy()}
                    disabled={backupEstimating}
                    className="max-md:h-10"
                  >
                    {backupChoice === "full" ? "Back up & Save & Deploy" : backupChoice === "compose" ? "Save & Deploy with files-only backup" : "Save & Deploy without a backup"}
                  </Button>
                </span>
              </div>
            </>
          )}
        </DialogContent>
      </Dialog>
    </div>
  );
}
