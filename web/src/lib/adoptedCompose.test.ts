import { describe, it, expect } from "vitest";
import { classifyAdoptedComposeError } from "./adoptedCompose";

// WP-7 §3.6 (web 1): classifier arms — backend bodies (via the
// client "path: 409 …" wrap), preview flat sentences (§3.5),
// adoptstate tails, and the null red paths.

const NP_BODY =
  'stack "api" is adopted only (no Ferriage state dir) and its compose file /stacks/api/compose.yaml is not present on this host — the Ferriage peer on this host can\'t read it, so it can\'t edit, export or migrate the file from here. Normally external stacks migrate directly without importing first. Restore the file at that path, or paste the compose contents into the migrate dialog to migrate this stack from them. Services, logs and stats still work.';
const NA_BODY =
  'stack "api" is adopted only (no Ferriage state dir) and its compose file /stacks/api/compose.yaml is present on this host but the Ferriage peer on this host can\'t read it, so it can\'t edit, export or migrate the file from here. Normally external stacks migrate directly without importing first. Fix the file\'s permissions (or restore its readability), or paste the compose contents into the migrate dialog to migrate this stack from them. Services, logs and stats still work.';
const FB_BODY =
  'stack "api" is adopted only (no Ferriage state dir) and its compose file /stacks/api/compose.yaml can\'t be reached from this peer — restore that file on this host, or import a snapshot (POST /stacks/{name}/import) to manage it here. Services, logs and stats still work.';

describe("classifyAdoptedComposeError", () => {
  it("not-present backend body (client 409 wrap) → not-present + path", () => {
    const r = classifyAdoptedComposeError(`/stacks/api/compose: 409 ${NP_BODY}`);
    expect(r).toEqual({ miss: "not-present", path: "/stacks/api/compose.yaml" });
  });

  it("not-accessible backend body → not-accessible + path", () => {
    const r = classifyAdoptedComposeError(`/stacks/api/compose: 409 ${NA_BODY}`);
    expect(r).toEqual({ miss: "not-accessible", path: "/stacks/api/compose.yaml" });
  });

  it("fallback body → unknown + path", () => {
    const r = classifyAdoptedComposeError(`/stacks/api/compose: 409 ${FB_BODY}`);
    expect(r).toEqual({ miss: "unknown", path: "/stacks/api/compose.yaml" });
  });

  it("preview flat not-present sentence classifies (no 409 token)", () => {
    const flat =
      'external stack "api": its compose file /stacks/api/compose.yaml is not present on the source host — paste the compose contents to migrate it, or restore the file there. The stack keeps running untouched.';
    expect(classifyAdoptedComposeError(flat)).toEqual({
      miss: "not-present",
      path: "/stacks/api/compose.yaml",
    });
  });

  it("preview flat not-accessible sentence classifies", () => {
    const flat =
      'external stack "api": its compose file /stacks/api/compose.yaml is present on the source host but the Ferriage peer there can\'t read it — paste the compose contents to migrate it, or fix its permissions there. The stack keeps running untouched.';
    expect(classifyAdoptedComposeError(flat)).toEqual({
      miss: "not-accessible",
      path: "/stacks/api/compose.yaml",
    });
  });

  it("preview flat unknown sentence classifies as unknown", () => {
    const flat = `external stack "api": compose unreadable on source — ${FB_BODY}`;
    expect(classifyAdoptedComposeError(flat)).toEqual({
      miss: "unknown",
      path: "/stacks/api/compose.yaml",
    });
  });

  it("adoptstate tails classify (400 form, no 409/marker)", () => {
    expect(
      classifyAdoptedComposeError(
        "compose file /stacks/api/compose.yaml is not present on this host — restore the checkout file at that path first, then adopt — or import a snapshot instead, or migrate the stack from pasted compose contents",
      ),
    ).toEqual({ miss: "not-present", path: "/stacks/api/compose.yaml" });
    expect(
      classifyAdoptedComposeError(
        "compose file /stacks/api/compose.yaml is present on this host but the Ferriage peer there can't read it — fix its permissions first, then adopt — or import a snapshot instead, or migrate the stack from pasted compose contents",
      ),
    ).toEqual({ miss: "not-accessible", path: "/stacks/api/compose.yaml" });
  });

  it("D2 not-found sentence → null (red path preserved)", () => {
    const d2 =
      'stack "web" not found on edge-01 — source peer omitted, so peer-b was searched by default; specify "peer" to migrate from another peer';
    expect(classifyAdoptedComposeError(d2)).toBeNull();
  });

  it("ghost 404 text → null", () => {
    expect(classifyAdoptedComposeError("compose file not found")).toBeNull();
    expect(classifyAdoptedComposeError("/stacks/ghost/compose: 404 compose file not found")).toBeNull();
  });

  it("no-409 bare adopted body → null (spec gate)", () => {
    expect(classifyAdoptedComposeError(NP_BODY)).toBeNull();
  });

  it("unrelated errors → null", () => {
    expect(classifyAdoptedComposeError("network unreachable")).toBeNull();
    expect(classifyAdoptedComposeError("/peer/mesh/migrate/preview: 400 unknown peer")).toBeNull();
  });
});
