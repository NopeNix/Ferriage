import { useCallback, useEffect, useRef, useState } from "react";
import Editor from "@monaco-editor/react";
import { Check, FileCode2, HardDrive, KeyRound, Loader2, Maximize, Minimize, MoreHorizontal, PackageOpen, Rocket, Save, X } from "lucide-react";
import { api } from "../api/client";
import type { BackupEstimateResponse, BackupJob } from "../api/types";
import { useTheme } from "../hooks/useTheme";
import { beforeMountComposeMonaco } from "../lib/composeMonaco";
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

export function ComposeEditor({ stack, peer, onSaved, fill, onDeploy, deploying }: Props) {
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

  return (
    <div
      ref={containerRef}
      className={`${fill ? "flex min-h-0 flex-1 flex-col max-md:min-h-[60dvh]" : "mt-4 border-t pt-4"}${fsFallback ? " fixed inset-0 z-50 h-dvh w-dvw overflow-auto bg-background p-2" : ""}${fsNative ? " bg-background" : ""}`}
      data-testid="compose-editor"
    >
      <div className="flex flex-wrap items-center gap-2 max-md:px-3">
        <span className="flex items-center gap-1.5 text-sm font-medium">
          <FileCode2 className="size-4" /> compose.yaml
        </span>
        {readOnly ? (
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
        )}
        <span className="ml-auto flex gap-2">
          {readOnly ? (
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
              {/* WP-7 §3.1: primary Save & Deploy (session 119
                  highlight kept) + ⋯ menu holding Save/Deploy —
                  testids/disabled rules identical, just moved. */}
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
                    <HardDrive className="size-4" /> Full backup &amp; Save &amp; Deploy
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
          )}
        </span>
      </div>
      {error && (
        <p data-testid="compose-error" className="mt-2 flex items-start gap-2 text-sm text-destructive">
          <X className="mt-0.5 size-4" /> {error}
        </p>
      )}
      {backupResult && (
        <p data-testid="compose-backup-result" className="mt-2 flex items-start gap-2 rounded-md border border-emerald-500/40 bg-emerald-500/10 p-2 text-sm text-emerald-900 dark:text-emerald-200">
          <Check className="mt-0.5 size-4 shrink-0" aria-hidden />
          <span>{backupResult}</span>
        </p>
      )}
      {unavailable !== null && (
        <p data-testid="compose-unavailable" className="mt-2 text-sm text-muted-foreground">
          This stack's compose file ({unavailable.path ? <code className="font-mono">{unavailable.path}</code> : "—"}) {composeEditorUnavailableCopy(unavailable)}. Its services, logs and stats above still work.
        </p>
      )}
      {confirmDeploy && (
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
      {content === null && !error && unavailable === null && <p className="mt-3 text-sm text-muted-foreground">Loading compose file…</p>}
      {content !== null && (
        <div ref={monacoWrapRef} className={fill ? "mt-3 min-h-0 flex-1 overflow-hidden rounded-md border max-md:mt-2 max-md:min-h-[60dvh] max-md:rounded-none max-md:border-x-0" : "mt-3 overflow-hidden rounded-md border"} data-testid="compose-monaco">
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
      {content !== null && !readOnly && unavailable === null && predeploySetting !== null && !isFs && (
        <p className="mt-2 text-xs text-muted-foreground max-md:px-3" data-testid="compose-backup-note">
          {predeployNoteText[predeploySetting]}
        </p>
      )}
      <p className={isFs ? "hidden" : "mt-2 text-xs text-muted-foreground max-md:hidden max-md:px-3"}>
        Schema-backed autocomplete + diagnostics (monaco-yaml). Save atomically replaces the
        state file; deploy to apply. State stays a file (CONCEPT req. 6).
      </p>
      {external && !readOnly && (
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
