import {
  ArrowRight,
  CircleDot,
  Container,
  DatabaseBackup,
  History,
  Layers,
  ListTree,
  MonitorActivity,
  Network,
  Settings,
  Workflow,
  type LucideIcon,
} from "lucide-react";

export type NavLeaf = {
  id: string;
  label: string;
  icon: LucideIcon;
  /** Short hint shown on placeholder pages / tooltips. */
  hint: string;
  /** Real component already exists — true once migrated into the shell. */
  wired?: boolean;
};

export type NavSection = {
  id: string;
  label: string;
  icon: LucideIcon;
  children: NavLeaf[];
};

/**
 * Ferriage information architecture.
 * Menu = pages only. CRUD/actions (add/change/delete/start/stop/
 * export/import/move/...) live as buttons inside pages, never as
 * menu entries.
 */
export const NAV: NavSection[] = [
  {
    id: "stacks",
    label: "Stacks",
    icon: Layers,
    children: [
      { id: "stacks-list", label: "Stacks", icon: Container, hint: "Mesh stacks table — every peer's adopted stacks with filters/sort (ADR 0021). Status, logs, console, and settings are per stack: open a stack (StackDetail) for ServiceTools logs/console, StatsPanel, and ComposeEditor.", wired: true },
      { id: "stacks-migrations", label: "Migrations", icon: ArrowRight, hint: "Async stack moves orchestrated by this peer, peer-to-peer (ADR 0025). Start one from the Stacks table (checkboxes → Migrate); progress here.", wired: true },
      { id: "stacks-backups", label: "Backups", icon: DatabaseBackup, hint: "Snapshots stored on each peer this host talks to (incl. foreign-origin snapshots) — restore lives on each stack's Backups tab.", wired: true },
    ],
  },
  {
    id: "mesh",
    label: "Mesh",
    icon: Network,
    children: [
      { id: "mesh-map", label: "Mesh Map", icon: Workflow, hint: "Visual peer graph: nodes, links, sync freshness, per-peer tolerance (ADR 0012).", wired: true },
      { id: "mesh-peers", label: "Peers & Performance", icon: MonitorActivity, hint: "All peers (UI and normal) with live CPU / mem / disk / IO sparklines, sampled on the peer (GET /peer/mesh + GET /peer/stats, ADR 0019). Click a peer for connectivity, stacks, and history.", wired: true },
    ],
  },
  {
    id: "settings",
    label: "Settings",
    icon: Settings,
    children: [
      { id: "settings-audit", label: "Audit Log", icon: History, hint: "Who did what, when — append-only JSONL (ADR 0008).", wired: true },
      { id: "settings-defaults", label: "Defaults", icon: ListTree, hint: "Backups (restic, ADR 0011) + Notifications (Shoutrrr, ADR 0007) + Auto-Update (ADR 0009) — stacked cards on one page, not separate menu entries.", wired: true },
      { id: "settings-about", label: "About", icon: CircleDot, hint: "Peer version/commit, UI version, build info.", wired: true },
    ],
  },
];

export const ALL_LEAVES: NavLeaf[] = NAV.flatMap((s) => s.children);
export const SECTION_BY_LEAF = new Map<string, NavSection>(NAV.flatMap((s) => s.children.map((c) => [c.id, s])));

export function findLeaf(id: string): NavLeaf | undefined {
  return ALL_LEAVES.find((l) => l.id === id);
}

export function findSection(id: string): NavSection | undefined {
  return NAV.find((s) => s.id === id);
}


