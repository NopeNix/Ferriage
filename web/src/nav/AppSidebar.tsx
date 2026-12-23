import { Fragment, useEffect, useState } from "react";
import { ChevronRight, Menu, Ship } from "lucide-react";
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
  useSidebar,
} from "../components/ui/sidebar";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "../components/ui/collapsible";
import { ResizableHandle } from "../components/ResizableHandle";
import { NAV } from "../nav/model";
import { getStoredSections, persistSections } from "../nav/persistence";
import { getStoredSidebarOpen, persistSidebarOpen } from "../lib/sidebarState";
import {
  SIDEBAR_MIN,
  SIDEBAR_MAX,
  getSidebarWidth,
  persistSidebarWidth,
} from "../lib/sizes";

/**
 * App sidebar — collapsible icon rail (session 024 shell,
 * 110 icon mode, 111 collapsed):
 *  - Expanded: section header + page rows (submenu leaves),
 *    sections divided by an <hr>.
 *  - Collapsed: only the real pages' icons (the sections
 *    are just headlines, never pages). The Ferriage logo
 *    alone rides in the head — no peer/build info.
 */
/** Mobile menu trigger for the main header (session 444):
 *  the SidebarTrigger in the footer lives inside <Sidebar>,
 *  which renders as a closed Sheet on mobile — unreachable.
 *  This button sits in the main-area header (outside the
 *  sidebar), visible below md only, >=40px, and toggles the
 *  mobile sheet via the provider's toggleSidebar (isMobile
 *  branch flips openMobile). Desktop keeps the footer Collapse. */
function MobileMenuTrigger() {
  const { toggleSidebar } = useSidebar();
  return (
    <button
      type="button"
      data-testid="app-menu-trigger"
      aria-label="Menu"
      onClick={toggleSidebar}
      className="ml-2 mt-1 inline-flex size-10 shrink-0 items-center justify-center rounded-md hover:bg-accent md:hidden"
    >
      <Menu className="size-5" />
    </button>
  );
}

/** Closes the mobile sheet when a nav leaf is tapped
 *  (bubble phase, after the leaf handler,
 *  leaf testids only — section toggles stay open).
 *  No-op on desktop (isMobile false). */
function MobileCloseOnNav({ children }: { children: React.ReactNode }) {
  const { isMobile, setOpenMobile } = useSidebar();
  return (
    <div
      onClick={(e) => {
        if (isMobile && (e.target as HTMLElement).closest('[data-testid^="nav-leaf-"]')) setOpenMobile(false);
      }}
    >
      {children}
    </div>
  );
}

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

  // Session 116: drag-resizable sidebar width (expanded
  // only). The handle sits on the sidebar's right edge;
  // the size persists in localStorage (lib/sizes) and is
  // applied via --sidebar-width on the provider wrapper.
  const [sidebarWidth, setSidebarWidth] = useState<number>(() =>
    getSidebarWidth(),
  );
  const onSidebarWidth = (px: number) => {
    setSidebarWidth(px);
    persistSidebarWidth(px);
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

  // Draggable width handle (expanded sidebar only):
  // on the right edge, always on top (z-20 comes from
  // the handle itself). Overflow-hidden so its 8px
  // strip doesn't push the main area.
  const widthHandle = sidebarOpen ? (
    <span className="hidden md:contents">
      <ResizableHandle
        testId="sidebar-resize"
        orientation="vertical"
        ariaLabel="Resize sidebar width"
        value={sidebarWidth}
        onChange={onSidebarWidth}
        min={SIDEBAR_MIN}
        max={SIDEBAR_MAX}
      />
    </span>
  ) : null;

  return (
    <SidebarProvider
      open={sidebarOpen}
      onOpenChange={onSidebarChange}
      style={{ "--sidebar-width": `${sidebarWidth}px` } as React.CSSProperties}
    >
      <div className="flex h-screen w-full" data-testid="app-shell">
        <Sidebar collapsible="icon">
          {/* Peer identity head (session 104 #4): brand +
              peer badge + user, in the menu area, with the
              <hr> under it — not in the main area. */}
          <SidebarHeader>
            {/* Session 111: collapsed head = logo only.
                Peer/build info is expanded-only.
                Session 112: the head <hr> carries extra
                whitespace (py-4) to set the logo off from
                the page <hr>s, and the head's top padding
                is one step shorter than the main header's
                (py-3 vs py-4-ish) so the sidebar <hr> lands
                exactly on the main header's bottom border
                row — verified by pixel scan, not by eye. */}
            <div className="flex items-center gap-2 px-2 py-1.5 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-0" data-testid="sidebar-peer-head">
              <Ship className="size-5 shrink-0" />
              <span className="text-base font-semibold tracking-tight group-data-[collapsible=icon]:hidden">Ferriage</span>
            </div>
            <div className="group-data-[collapsible=icon]:hidden">{peerBadge}</div>
            <SidebarSeparator className="my-3!" />
          </SidebarHeader>
          <SidebarContent>
            {/* Session 111: collapsed shows ONLY the real
                pages — the submenu (leaf) icons, one button
                each, with tooltips. The section rows are
                headlines (Stacks/Mesh/Settings) and must
                never appear in the icon lane; <hr>
                separators still divide the page groups.
                Session 112: the whole expanded nav is
                hidden in icon mode (not just the section
                rows), so the collapsed lane is exactly one
                <hr> (the head's) plus the page group <hr>s,
                and the icons are horizontally centred. */}
            <MobileCloseOnNav><nav data-testid="app-nav" aria-label="Sections" className="group-data-[collapsible=icon]:hidden">
              <SidebarMenu>
                {NAV.map((s, si) => {
                  const SIcon = s.icon;
                  const isOpen = !!open[s.id];
                  return (
                    <Fragment key={s.id}>
                      {si > 0 && <SidebarSeparator className="my-1" />}
                      {/* Section headline — expanded only:
                          in icon mode it would show an icon
                          for a non-page. */}
                      <SidebarMenuItem className="group-data-[collapsible=icon]:hidden">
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
                                const leaf = (
                                  <SidebarMenuSubItem key={c.id}>
                                    <SidebarMenuSubButton
                                      data-testid={`nav-leaf-${c.id}`}
                                      data-layout="expanded"
                                      isActive={isActive}
                                      onClick={() => onSelect(c.id)}
                                    >
                                      <Icon />
                                      <span>{c.label}</span>
                                    </SidebarMenuSubButton>
                                  </SidebarMenuSubItem>
                                );
                                return leaf;
                              })}
                            </SidebarMenuSub>
                          </CollapsibleContent>
                        </Collapsible>
                      </SidebarMenuItem>
                    </Fragment>
                  );
                })}
              </SidebarMenu>
            </nav></MobileCloseOnNav>
            {/* Collapsed pages: one icon button per real
                page, in section order across the <hr>s.
                The expanded subtree above hides these via
                the same primitives' icon-mode rules inverted:
                below we use the button primitive with its
                built-in icon-mode sizing.
                Session 112: icons are horizontally centred
                in the 48px lane (mx-auto per item). */}
            <MobileCloseOnNav><nav data-testid="app-nav-pages" aria-label="Pages" className="hidden group-data-[collapsible=icon]:block">
              <SidebarMenu>
                {NAV.map((s, si) => (
                  <Fragment key={s.id}>
                    {si > 0 && <SidebarSeparator className="my-1" />}
                    {s.children.map((c) => {
                      const Icon = c.icon;
                      const isActive = c.id === active;
                      return (
                        <SidebarMenuItem key={c.id} className="flex justify-center">
                          <SidebarMenuButton
                            data-testid={`nav-leaf-${c.id}`}
                            data-layout="icon"
                            isActive={isActive}
                            tooltip={c.label}
                            onClick={() => onSelect(c.id)}
                            className="w-auto! shrink-0"
                          >
                            <Icon />
                          </SidebarMenuButton>
                        </SidebarMenuItem>
                      );
                    })}
                  </Fragment>
                ))}
              </SidebarMenu>
            </nav></MobileCloseOnNav>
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
        {widthHandle}
        <div className="flex h-screen min-w-0 flex-1 flex-col">
          <div className="flex items-start">
            <MobileMenuTrigger />
            <div className="min-w-0 flex-1">{header}</div>
          </div>
          <main className="flex min-h-0 flex-1 flex-col px-0 pb-6 md:px-4" data-testid="app-content">
            {children}
          </main>
        </div>
      </div>
    </SidebarProvider>
  );
}
