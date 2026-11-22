import { useState } from "react";
import { ChevronRight } from "lucide-react";
import {
  Sidebar,
  SidebarContent,
  SidebarGroup,
  SidebarProvider,
  SidebarTrigger,
} from "../components/ui/sidebar";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "../components/ui/collapsible";
import { NAV } from "../nav/model";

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
}: {
  active: string;
  onSelect: (id: string) => void;
  children: React.ReactNode;
  header: React.ReactNode;
}) {
  const [open, setOpen] = useState<Record<string, boolean>>(() =>
    Object.fromEntries(NAV.map((s) => [s.id, s.children.some((c) => c.id === active) || s.id === "stacks"])),
  );
  return (
    <SidebarProvider>
      <div className="flex w-full" data-testid="app-shell">
        <Sidebar collapsible="offcanvas">
          <SidebarContent>
            <SidebarGroup>
              <nav data-testid="app-nav" aria-label="Sections" className="flex flex-col gap-0.5">
                {NAV.map((s) => {
                  const SIcon = s.icon;
                  const isOpen = !!open[s.id];
                  return (
                    <Collapsible
                      key={s.id}
                      open={isOpen}
                      onOpenChange={(v) => setOpen((o) => ({ ...o, [s.id]: v }))}
                    >
                      <CollapsibleTrigger
                        data-testid={`nav-toggle-${s.id}`}
                        className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-sm hover:bg-sidebar-accent"
                      >
                        <SIcon className="size-4 shrink-0" />
                        <span className="flex-1 text-left font-medium">{s.label}</span>
                        <ChevronRight
                          className={`size-4 shrink-0 transition-transform ${isOpen ? "rotate-90" : ""}`}
                        />
                      </CollapsibleTrigger>
                      <CollapsibleContent>
                        <ul className="ml-4 flex flex-col gap-0.5 border-l border-sidebar-border py-1 pl-3">
                          {s.children.map((c) => {
                            const Icon = c.icon;
                            const isActive = c.id === active;
                            return (
                              <li key={c.id}>
                                <button
                                  type="button"
                                  data-testid={`nav-leaf-${c.id}`}
                                  onClick={() => onSelect(c.id)}
                                  className={`flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-sm ${
                                    isActive
                                      ? "bg-sidebar-accent font-medium text-sidebar-accent-foreground"
                                      : "hover:bg-sidebar-accent/60"
                                  }`}
                                >
                                  <Icon className="size-4 shrink-0" />
                                  {c.label}
                                </button>
                              </li>
                            );
                          })}
                        </ul>
                      </CollapsibleContent>
                    </Collapsible>
                  );
                })}
              </nav>
            </SidebarGroup>
          </SidebarContent>
        </Sidebar>
        <div className="flex min-w-0 flex-1 flex-col">
          {header}
          <div className="flex items-center gap-2 px-4 py-2">
            <SidebarTrigger />
            <span className="text-xs text-muted-foreground">Sections fold, subitems threaded</span>
          </div>
          <main className="px-4 pb-6" data-testid="app-content">
            {children}
          </main>
        </div>
      </div>
    </SidebarProvider>
  );
}
