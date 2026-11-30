import { loader } from "@monaco-editor/react";
import type { Monaco } from "@monaco-editor/react";
import { configureMonacoYaml } from "monaco-yaml";

// The monaco-editor package is vendored into the UI image at
// build time (web/scripts/copy-monaco.mjs): no CDN fetch at
// runtime, the editor works offline on the LAN. loader.config
// points at the local copy served from the same origin.
loader.config({ paths: { vs: "/monaco/vs" } });

// The compose JSON schema, bundled so the edit loop works
// offline in the UI container (no CDN fetch at runtime).
const COMPOSE_SCHEMA_URL = "https://raw.githubusercontent.com/compose-spec/compose-go/main/docs/reference/schema.json";

let yamlConfigured = false;

export function beforeMountComposeMonaco(monaco: Monaco) {
  if (yamlConfigured) return;
  yamlConfigured = true;
  configureMonacoYaml(monaco, {
    enableSchemaRequest: false,
    schemas: [
      {
        uri: COMPOSE_SCHEMA_URL,
        fileMatch: ["compose.yaml", "compose.yml"],
      },
    ],
    format: { enable: true },
    completion: true,
    hover: true,
    validate: true,
  });
}
