import { Fragment, useEffect, useState } from "react";
import { ChevronRight, Ship } from "lucide-react";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSub,
  SidebarMenuSubButton,
  SidebarMenuSubItem,
  SidebarProvider,
  SidebarSeparator,
  SidebarTrigger,
} from "../components/ui/sidebar";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "../components/ui/collapsible";
import { NAV } from "../nav/model";
import { getStoredSections, persistSections } from "../nav/persistence";
import { getStoredSidebarOpen, persistSidebarOpen } from "../lib/sidebarState";

/**
 * App sidebar — collapsible tree (explorer / File Tree pattern).
 * The chosen shell (operator decision, session 024). Each section
 * is a Radix Collapsible: chevron rotates on expand, subitems
 * indented with a threading border-l. Uses the full shadcn
 * Sidebar chrome + Collapsible.
 */
export function AppSidebar({
  active,
  onSelect,
  children,
  header,
  peerBadge,
}: {
  active: string;
  onSelect: (id: string) => void;
  children: React.ReactNode;
  header: React.ReactNode;
  /** Peer identity block for the sidebar head (session
   *  104 #4): brand + peer badge live in the menu area,
   *  above the nav, with the <hr> under it. */
  peerBadge?: React.ReactNode;
}) {
  // Section folds persist (localStorage): the fold the operator
  // left survives a refresh. The section holding the active page
  // is always restored open (getStoredSections forces it) so the
  // active leaf is visible/clickable after a refresh.
  const [open, setOpen] = useState<Record<string, boolean>>(() => getStoredSections(active));
  const [sidebarOpen, setSidebarOpen] = useState<boolean>(() => getStoredSidebarOpen());

  // Late page changes (hashchange / back-forward) must open the
  // section that holds the new page, even if the operator had
  // folded it in a previous session.
  useEffect(() => {
    setOpen((prev) => {
      const section = NAV.find((s) => s.children.some((c) => c.id === active));
      if (!section || prev[section.id]) return prev;
      const next = { ...prev, [section.id]: true };
      persistSections(next);
      return next;
    });
  }, [active]);

  const toggleSection = (id: string, v: boolean) => {
    setOpen((prev) => {
      const next = { ...prev, [id]: v };
      persistSections(next);
      return next;
    });
  };

  // `open`/`onOpenChange` make the provider controlled, so
  // SidebarTrigger (and Cmd/Ctrl+B, SidebarRail) flow through
  // `sidebarOpen`. `defaultOpen` is intentionally NOT used —
  // passing it alongside `open` would silently prefer `open`
  // and make the restored value a no-op in the shadcn impl.
  const onSidebarChange = (v: boolean) => {
    setSidebarOpen(v);
    persistSidebarOpen(v);
  };

  return (
    <SidebarProvider open={sidebarOpen} onOpenChange={onSidebarChange}>
      <div className="flex h-screen w-full" data-testid="app-shell">
        <Sidebar collapsible="icon">
          {/* Peer identity head (session 104 #4): brand +
              peer badge + user, in the menu area, with the
              <hr> under it — not in the main area. */}
          <SidebarHeader>
            {/* Session 110: in icon mode the primitives hide
                only overwrites via overflow, not ad-hoc divs —
                the brand text must be hidden, not clipped,
                or it overlaps the main header. */}
            <div className="flex items-center gap-2 px-2 py-1.5 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-0" data-testid="sidebar-peer-head">
              <Ship className="size-5 shrink-0" />
              <span className="text-base font-semibold tracking-tight group-data-[collapsible=icon]:hidden">Ferriage</span>
            </div>
            {peerBadge}
            <SidebarSeparator />
          </SidebarHeader>
          <SidebarContent>
            {/* Session 110: the menu is built from the shadcn
                SidebarMenu primitives so the `icon` collapse
                mode works as designed — expanded: section
                label + leaf rows; collapsed: icon-only
                buttons with tooltips. Sections are divided
                by an <hr> in both modes (the primitives hide
                sub-rows/labels when collapsed). */}
            <nav data-testid="app-nav" aria-label="Sections">
              <SidebarMenu>
                {NAV.map((s, si) => {
                  const SIcon = s.icon;
                  const isOpen = !!open[s.id];
                  return (
                    <Fragment key={s.id}>
                      {si > 0 && <SidebarSeparator className="my-1" />}
                      <SidebarMenuItem>
                        <Collapsible
                          open={isOpen}
                          onOpenChange={(v) => toggleSection(s.id, v)}
                        >
                          <CollapsibleTrigger asChild>
                            <SidebarMenuButton
                              data-testid={`nav-toggle-${s.id}`}
                              tooltip={s.label}
                            >
                              <SIcon />
                              <span>{s.label}</span>
                              <ChevronRight
                                className={`size-4 shrink-0 transition-transform ${isOpen ? "rotate-90" : ""}`}
                              />
                            </SidebarMenuButton>
                          </CollapsibleTrigger>
                          <CollapsibleContent>
                            <SidebarMenuSub>
                              {s.children.map((c) => {
                                const Icon = c.icon;
                                const isActive = c.id === active;
                                return (
                                  <SidebarMenuSubItem key={c.id}>
                                    <SidebarMenuSubButton
                                      data-testid={`nav-leaf-${c.id}`}
                                      isActive={isActive}
                                      onClick={() => onSelect(c.id)}
                                    >
                                      <Icon />
                                      <span>{c.label}</span>
                                    </SidebarMenuSubButton>
                                  </SidebarMenuSubItem>
                                );
                              })}
                            </SidebarMenuSub>
                          </CollapsibleContent>
                        </Collapsible>
                      </SidebarMenuItem>
                    </Fragment>
                  );
                })}
              </SidebarMenu>
            </nav>
          </SidebarContent>
          {/* Collapse control at the very bottom of the
              menu band (session 104 #4). Session 107 #2:
              labeled "Collapse" when the sidebar is open,
              icon-only when folded. Session 110: with
              collapsible="icon" the sidebar never leaves
              the layout — no rail needed (rail + edge tab
              from 108/109 removed). */}
          <SidebarFooter>
            <SidebarTrigger
              className={sidebarOpen ? "w-full justify-start gap-2 px-2" : undefined}
            >
              {sidebarOpen && <span className="text-sm">Collapse</span>}
            </SidebarTrigger>
          </SidebarFooter>
        </Sidebar>
        <div className="flex h-screen min-w-0 flex-1 flex-col">
          {header}
          <main className="flex min-h-0 flex-1 flex-col px-4 pb-6" data-testid="app-content">
            {children}
          </main>
        </div>
      </div>
    </SidebarProvider>
  );
}
