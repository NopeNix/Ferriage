import { describe, it, expect, vi } from "vitest";

// composeMonaco imports @monaco-editor/react's loader at
// module scope; stub it so the pure language table can be
// tested without a DOM Monaco.
vi.mock("@monaco-editor/react", () => ({
  loader: { config: () => {} },
}));
vi.mock("monaco-yaml", () => ({ configureMonacoYaml: () => {} }));

import { stackFileLanguage } from "./composeMonaco";

describe("stackFileLanguage (WP-7 §4.4)", () => {
  it("yaml family -> yaml (schema stays compose-only in config)", () => {
    expect(stackFileLanguage("compose.yaml")).toBe("yaml");
    expect(stackFileLanguage("compose.override.yaml")).toBe("yaml");
    expect(stackFileLanguage("conf.d/app.yml")).toBe("yaml");
    expect(stackFileLanguage("UPPER.YAML")).toBe("yaml");
  });

  it("json -> json (vendored basic language)", () => {
    expect(stackFileLanguage("data.json")).toBe("json");
    expect(stackFileLanguage("conf.d/settings.JSON")).toBe("json");
  });

  it("sql/sh/env/ini/conf/toml/md/txt/unknown -> plaintext (no vendored tokenizer)", () => {
    for (const p of [
      "init.sql",
      "run.sh",
      ".env",
      "conf.d/app.env",
      "app.ini",
      "nginx.conf",
      "app.cfg",
      "pyproject.toml",
      "README.md",
      "notes.txt",
      "Dockerfile",
      "no-extension",
    ]) {
      expect(stackFileLanguage(p), p).toBe("plaintext");
    }
  });
});
