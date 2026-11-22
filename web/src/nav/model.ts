import {
  Boxes,
  CircleDot,
  Container,
  Gauge,
  History,
  Layers,
  ListTree,
  Network,
  Server,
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
    id: "nodes",
    label: "Nodes",
    icon: Server,
    children: [
      { id: "nodes-list", label: "Nodes", icon: Server, hint: "Peer list: add (OnboardHost), change, remove, per-node status.", wired: true },
      { id: "nodes-performance", label: "Node Performance", icon: Gauge, hint: "Per-node CPU / mem / disk / container stats." },
    ],
  },
  {
    id: "stacks",
    label: "Stacks",
    icon: Layers,
    children: [
      { id: "stacks-list", label: "Stacks", icon: Container, hint: "StackCard grid — adopted vs state stacks. Status, logs, console, and settings are per stack: open a stack (StackDetail) for ServiceTools logs/console, StatsPanel, and ComposeEditor.", wired: true },
    ],
  },
  {
    id: "mesh",
    label: "Mesh",
    icon: Network,
    children: [
      { id: "mesh-status", label: "Mesh Status", icon: Workflow, hint: "Visual peer graph: nodes, links, sync freshness, per-peer tolerance (ADR 0012).", wired: true },
      { id: "mesh-peers", label: "Peers", icon: Boxes, hint: "Peer identities, mesh sync manifest (GET /sync), last-seen." },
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


