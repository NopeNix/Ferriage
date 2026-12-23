import { useCallback, useEffect, useRef, useState } from "react";
import Editor from "@monaco-editor/react";
import { FileCode2, Maximize, Minimize, Rocket, Save, X } from "lucide-react";
import { api } from "../api/client";
import { useTheme } from "../hooks/useTheme";
import { beforeMountComposeMonaco } from "../lib/composeMonaco";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";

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
  const [unavailablePath, setUnavailablePath] = useState<string | null>(null);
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
    setUnavailablePath(null);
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
        if (/\b409\b/.test(msg) && msg.includes("is adopted only")) {
          const m = msg.match(/its compose file (\S+) can't be reached/);
          setUnavailablePath(m ? m[1] : "");
        } else {
          setError(msg);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [stack, peer]);

  const save = async () => {
    if (content === null) return;
    setSaving(true);
    setError(null);
    try {
      // The editor fetched this file, so the save is a
      // known edit — overwrite:true (session 100).
      await api.saveCompose(stack, content, peer, true);
      setDirty(false);
      setSavedAt(new Date().toISOString());
      onSaved?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  // Session 115: Save & Deploy — save, then deploy so the
  // edit goes live in one click. Deploy errors surface in
  // the same inline error slot. Session 127: with
  // onDeploy the deploy half is an async job (ADR 0044)
  // owned by the parent's status bar; the save half stays
  // here.
  const saveDeploy = async () => {
    if (content === null) return;
    setSaving(true);
    setError(null);
    try {
      await api.saveCompose(stack, content, peer, true);
      setDirty(false);
      setSavedAt(new Date().toISOString());
      if (onDeploy) {
        onDeploy();
      } else {
        await api.deploy(stack, peer);
      }
      onSaved?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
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
              <Button size="sm" variant="outline" className="max-md:h-10 [@media(pointer:coarse)]:h-10" onClick={() => void save()} disabled={saving || content === null || !dirty} data-testid="compose-save">
                <Save className="size-4" /> {saving ? "Saving…" : "Save"}
              </Button>
              {/* Session 119: the Save & Deploy button
                  is the highlighted one (operator — the
                  primary action was incorrectly on plain
                  Save). Order unchanged. */}
              <Button size="sm" className="max-md:h-10 [@media(pointer:coarse)]:h-10" onClick={() => void saveDeploy()} disabled={saving || content === null || !dirty} data-testid="compose-save-deploy" title="Save, then deploy (pull + recreate + health gate)">
                <Save className="size-4" /> {saving ? "Working…" : "Save & Deploy"}
              </Button>
              <Button size="sm" variant="outline" className="max-md:h-10 [@media(pointer:coarse)]:h-10" onClick={() => dirty ? setConfirmDeploy(true) : void deployOnly()} disabled={saving || busy || content === null} data-testid="compose-deploy" title="Deploy the last saved compose (pull + recreate + health gate)">
                <Rocket className="size-4" /> {busy ? "Deploying…" : "Deploy"}
              </Button>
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
      {unavailablePath !== null && (
        <p data-testid="compose-unavailable" className="mt-2 text-sm text-muted-foreground">
          This stack's compose file can't be reached from this computer — it isn't in
          Ferriage state and the original file{unavailablePath ? <> (<code className="font-mono">{unavailablePath}</code>)</> : ""} isn't
          readable here. Its services, logs and stats above still work. Restore the file
          on this host, or import a snapshot, to edit it here.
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
      {content === null && !error && unavailablePath === null && <p className="mt-3 text-sm text-muted-foreground">Loading compose file…</p>}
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
    </div>
  );
}
