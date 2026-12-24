// WP-7 external-migrate-message §3.4: the ONE adopted-compose
// classifier + copy home. The backend 409 body is the contract
// (status 409 + "is adopted only" + labelled path + variant
// clause — §3.3 string-only); the migrate preview flat
// sentences carry the same clauses in their "source host"
// forms (§3.5). Both forms classify here so every surface
// (MigrateDialog, ComposeEditor, StackDetail, AdoptDialog)
// speaks identically. Returns null for non-adopted errors —
// every red path is preserved.

export type AdoptedComposeMiss = "not-present" | "not-accessible" | "unknown";

export interface AdoptedComposeInfo {
  miss: AdoptedComposeMiss;
  path: string;
}

// Path forms: backend 409 ("its compose file <path> is …" /
// "… can't be reached") and adoptstate tail ("compose file
// <path> is …"). The preview flat sentence reuses the backend
// prefix ("its compose file <path> is …"), so one regex pair
// covers every producer.
const PATH_PATTERNS = [
  /its compose file (\S+)/,
  /compose file (\S+) is (?:not present|present)/,
];

export function classifyAdoptedComposeError(msg: string): AdoptedComposeInfo | null {
  // Three producer forms, one gate (§3.4 + §3.5 reconciliation):
  //  - backend 409 body via the client ("path: 409 … is adopted
  //    only …"): needs BOTH the 409 token and the marker —
  //    a bare no-409 body is null (§3.6 pin);
  //  - migrate preview flat sentence (§3.5): external-stack
  //    prefix, no code/marker — classifies by prefix;
  //  - adoptstate 400 tail ("compose file <path> is …"): no
  //    409/marker — classifies by its own clauses (but never
  //    when it is really a bare backend body, above).
  const previewForm = msg.startsWith('external stack "');
  const bodyForm = /\b409\b/.test(msg) && msg.includes("is adopted only");
  const tailForm =
    !msg.includes("is adopted only") &&
    /compose file \S+ is (?:not present on this host|present on this host but|not readable)/.test(msg);
  if (!previewForm && !bodyForm && !tailForm) return null;
  let path = "";
  for (const re of PATH_PATTERNS) {
    const m = msg.match(re);
    if (m) {
      path = m[1];
      break;
    }
  }
  let miss: AdoptedComposeMiss = "unknown";
  if (
    msg.includes("is not present on this host") ||
    msg.includes("is not present on the source host")
  ) {
    miss = "not-present";
  } else if (
    msg.includes("is present on this host but") ||
    msg.includes("is present on the source host but")
  ) {
    miss = "not-accessible";
  }
  return { miss, path };
}

// --- Shared copy constants (single home, §2.6/§3.4) ---

/** MigrateDialog source-card amber notice (§3.4.2). */
export function migrateUnavailableCopy(info: AdoptedComposeInfo): string {
  const where = info.path ? ` (${info.path})` : "";
  switch (info.miss) {
    case "not-present":
      return `This external stack's compose file${where} is not present on the source host. Normally external stacks migrate directly without importing first — the stack keeps running untouched; this only limits what Ferriage can do (migrate, edit, export) until the file is restored at that path. Or paste the compose contents below and migrate from them.`;
    case "not-accessible":
      return `This external stack's compose file${where} is present on the source host but the Ferriage peer there can't read it. Normally external stacks migrate directly without importing first — the stack keeps running untouched; this only limits what Ferriage can do (migrate, edit, export) until you fix the file's permissions at that path. Or paste the compose contents below and migrate from them.`;
    default:
      return `This external stack's compose file${where} can't be reached from the source host. Normally external stacks migrate directly without importing first — the stack keeps running untouched; this only limits what Ferriage can do (migrate, edit, export) until the file is restored at that path. Or paste the compose contents below and migrate from them.`;
  }
}

/** ComposeEditor calm pane variant sentence (§3.4). */
export function composeEditorUnavailableCopy(info: AdoptedComposeInfo): string {
  switch (info.miss) {
    case "not-present":
      return "is not present on this host — restore the file at that path, or paste its contents into the migrate dialog";
    case "not-accessible":
      return "is present on this host but this peer can't read it — fix the file's permissions, or paste its contents into the migrate dialog";
    default:
      return "can't be reached from this peer — restore that file on this host, or import a snapshot (POST /stacks/{name}/import) to manage it here";
  }
}

/** StackDetail amber alert variant sentence (§3.4). */
export function stackIoUnavailableCopy(info: AdoptedComposeInfo): string {
  switch (info.miss) {
    case "not-present":
      return "is not present on this host, so it can't be exported here. Restore the file at that path, or paste its contents into the migrate dialog — its services, logs and stats still work.";
    case "not-accessible":
      return "is present on this host but this peer can't read it, so it can't be exported here. Fix the file's permissions, or paste its contents into the migrate dialog — its services, logs and stats still work.";
    default:
      return "can't be reached from this computer, so it can't be exported here. Restore the file on this host, or import a snapshot, to manage it here — its services, logs and stats still work.";
  }
}

/** AdoptDialog amber variant sentence (§3.4 AdoptDialog). */
export function adoptUnavailableCopy(info: AdoptedComposeInfo): string {
  const where = info.path ? ` (${info.path})` : "";
  switch (info.miss) {
    case "not-present":
      return `This stack's compose file${where} is not present on this host. Restore the checkout file at that path first, then adopt — or import a snapshot instead, or migrate the stack from pasted compose contents in the migrate dialog. The stack keeps running untouched.`;
    case "not-accessible":
      return `This stack's compose file${where} is present on this host but the Ferriage peer there can't read it. Fix its permissions first, then adopt — or import a snapshot instead, or migrate the stack from pasted compose contents in the migrate dialog. The stack keeps running untouched.`;
    default:
      return `This stack's compose file${where} can't be reached from this peer. Restore the checkout file on this host first, then adopt — or import a snapshot instead, or migrate the stack from pasted compose contents in the migrate dialog. The stack keeps running untouched.`;
  }
}
