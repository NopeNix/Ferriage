import { useEffect, useRef, useState } from "react";
import Editor from "@monaco-editor/react";
import { FileCode2, Save, X } from "lucide-react";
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
}

export function ComposeEditor({ stack, peer, onSaved, fill }: Props) {
  const [content, setContent] = useState<string | null>(null);
  // Adopted compose files (ADR 0022) are read-only: the
  // peer serves the labelled file, the UI cannot save it
  // (PUT stays 409 on the peer; the save button is hidden
  // here instead of failing loudly).
  const [readOnly, setReadOnly] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [savedAt, setSavedAt] = useState<string | null>(null);
  const [dirty, setDirty] = useState(false);
  const editorRef = useRef<{ setValue: (v: string) => void } | null>(null);
  const { resolved: theme } = useTheme();

  useEffect(() => {
    let cancelled = false;
    setError(null);
    setContent(null);
    setDirty(false);
    setSavedAt(null);
    setReadOnly(false);
    api
      .compose(stack, peer)
      .then((res) => {
        if (!cancelled) {
          setContent(res.content);
          setReadOnly(res.source === "adopted");
        }
      })
      .catch((err) => {
        if (!cancelled) setError(err instanceof Error ? err.message : String(err));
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
  // the same inline error slot.
  const saveDeploy = async () => {
    if (content === null) return;
    setSaving(true);
    setError(null);
    try {
      await api.saveCompose(stack, content, peer, true);
      setDirty(false);
      setSavedAt(new Date().toISOString());
      await api.deploy(stack, peer);
      onSaved?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className={fill ? "flex min-h-0 flex-1 flex-col" : "mt-4 border-t pt-4"} data-testid="compose-editor">
      <div className="flex flex-wrap items-center gap-2">
        <span className="flex items-center gap-1.5 text-sm font-medium">
          <FileCode2 className="size-4" /> compose.yaml
        </span>
        {readOnly ? (
          <Badge variant="secondary" data-testid="compose-readonly">
            external — read-only, import to edit
          </Badge>
        ) : (
          <>
            {dirty && <Badge variant="secondary">unsaved</Badge>}
            {savedAt && !dirty && <Badge variant="default">saved</Badge>}
          </>
        )}
        <span className="ml-auto flex gap-2">
          {readOnly ? (
            <Button size="sm" onClick={() => void save()} disabled data-testid="compose-save">
              <Save className="size-4" /> Save
            </Button>
          ) : (
            <>
              <Button size="sm" onClick={() => void save()} disabled={saving || content === null || !dirty} data-testid="compose-save">
                <Save className="size-4" /> {saving ? "Saving…" : "Save"}
              </Button>
              <Button size="sm" variant="outline" onClick={() => void saveDeploy()} disabled={saving || content === null || !dirty} data-testid="compose-save-deploy" title="Save, then deploy (pull + recreate + health gate)">
                <Save className="size-4" /> {saving ? "Working…" : "Save & Deploy"}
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
      {content === null && !error && <p className="mt-3 text-sm text-muted-foreground">Loading compose file…</p>}
      {content !== null && (
        <div className={fill ? "mt-3 min-h-0 flex-1 overflow-hidden rounded-md border" : "mt-3 overflow-hidden rounded-md border"} data-testid="compose-monaco">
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
      <p className="mt-2 text-xs text-muted-foreground">
        Schema-backed autocomplete + diagnostics (monaco-yaml). Save atomically replaces the
        state file; deploy to apply. State stays a file (CONCEPT req. 6).
      </p>
    </div>
  );
}
