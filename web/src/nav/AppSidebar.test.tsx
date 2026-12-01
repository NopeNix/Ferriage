import { render, screen, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { AppSidebar } from "./AppSidebar";
import { ALL_LEAVES, NAV } from "./model";
import { SECTION_KEY } from "./persistence";

describe("AppSidebar", () => {
  beforeEach(() => {
    window.localStorage.clear();
    document.cookie = "sidebar_state=; expires=Thu, 01 Jan 1970 00:00:00 GMT; path=/";
  });
  it("renders every section toggle and the default-open leaf", () => {
    render(
      <AppSidebar active="stacks-list" onSelect={() => {}} header={<p>header</p>}>
        <p>child</p>
      </AppSidebar>,
    );
    for (const section of NAV) {
      expect(screen.getByTestId(`nav-toggle-${section.id}`)).toBeInTheDocument();
    }
    // Stacks is open by default (it holds the active leaf).
    expect(screen.getByTestId("nav-leaf-stacks-list")).toBeInTheDocument();
    // Folded sections keep their leaves out of the DOM until unfolded.
    expect(screen.queryByTestId("nav-leaf-mesh-peers")).toBeNull();
    expect(screen.queryByTestId("nav-leaf-settings-audit")).toBeNull();
    expect(screen.getByTestId("app-shell")).toBeInTheDocument();
    expect(screen.getByTestId("app-nav")).toBeInTheDocument();
    expect(screen.getByTestId("app-content")).toHaveTextContent("child");
  });

  it("reveals every leaf once its section is unfolded", () => {
    render(
      <AppSidebar active="stacks-list" onSelect={() => {}} header={<p>header</p>}>
        <p>child</p>
      </AppSidebar>,
    );
    // Stacks is open by default; every other section starts folded.
    // Unfold each folded section, then assert all leaves are present.
    for (const section of NAV) {
      if (screen.queryByTestId(`nav-leaf-${section.children[0].id}`) === null) {
        fireEvent.click(screen.getByTestId(`nav-toggle-${section.id}`));
      }
    }
    for (const leaf of ALL_LEAVES) {
      expect(screen.getByTestId(`nav-leaf-${leaf.id}`)).toBeInTheDocument();
    }
  });

  it("calls onSelect with the leaf id when clicked", () => {
    const onSelect = vi.fn();
    render(
      <AppSidebar active="stacks-list" onSelect={onSelect} header={<p>header</p>}>
        <p>child</p>
      </AppSidebar>,
    );
    fireEvent.click(screen.getByTestId("nav-toggle-settings"));
    fireEvent.click(screen.getByTestId("nav-leaf-settings-audit"));
    expect(onSelect).toHaveBeenCalledWith("settings-audit");
  });

  it("marks only the active leaf", () => {
    render(
      <AppSidebar active="settings-defaults" onSelect={() => {}} header={<p>header</p>}>
        <p>child</p>
      </AppSidebar>,
    );
    // Session 110: active state rides data-active (the
    // SidebarMenuSubButton primitive), not a font class.
    expect(screen.getByTestId("nav-leaf-settings-defaults")).toHaveAttribute("data-active", "true");
    expect(screen.getByTestId("nav-leaf-stacks-list")).toHaveAttribute("data-active", "false");
  });

  it("persists section folds across remounts", () => {
    const { unmount } = render(
      <AppSidebar active="stacks-list" onSelect={() => {}} header={<p>header</p>}>
        <p>child</p>
      </AppSidebar>,
    );
    fireEvent.click(screen.getByTestId("nav-toggle-mesh"));
    expect(screen.getByTestId("nav-leaf-mesh-peers")).toBeInTheDocument();
    expect(JSON.parse(window.localStorage.getItem(SECTION_KEY) ?? "{}")).toMatchObject({ mesh: true });
    unmount();

    render(
      <AppSidebar active="stacks-list" onSelect={() => {}} header={<p>header</p>}>
        <p>child</p>
      </AppSidebar>,
    );
    // The fold survived the "refresh" (remount with same storage).
    expect(screen.getByTestId("nav-leaf-mesh-peers")).toBeInTheDocument();
  });

  it("restores the outer sidebar fold from the stored preference", () => {
    const { unmount } = render(
      <AppSidebar active="stacks-list" onSelect={() => {}} header={<p>header</p>}>
        <p>child</p>
      </AppSidebar>,
    );
    // Collapse via the footer trigger (outer offcanvas, not
    // sections). The footer trigger's accessible name is its
    // sr-only "Toggle Sidebar" span (session 108: the rail
    // also carries that aria-label, so scope to the footer).
    fireEvent.click(document.querySelector("[data-sidebar='trigger']")!);
    expect(window.localStorage.getItem("ferriage:sidebar:open")).toBe("false");
    unmount();

    render(
      <AppSidebar active="stacks-list" onSelect={() => {}} header={<p>header</p>}>
        <p>child</p>
      </AppSidebar>,
    );
    expect(screen.getByTestId("app-shell")).toBeInTheDocument();
    // Controlled provider kept it collapsed; the footer
    // trigger stays in the layout (icon mode) and reopens
    // it, persisting "true".
    fireEvent.click(document.querySelector("[data-sidebar='trigger']")!);
    expect(window.localStorage.getItem("ferriage:sidebar:open")).toBe("true");
  });

  it("opens the section that holds a late active change (hashchange path)", () => {
    const props = { active: "stacks-list", onSelect: () => {}, header: <p>header</p> };
    const { rerender } = render(
      <AppSidebar {...props}>
        <p>child</p>
      </AppSidebar>,
    );
    expect(screen.queryByTestId("nav-leaf-mesh-peers")).toBeNull();
    rerender(
      <AppSidebar {...props} active="mesh-peers">
        <p>child</p>
      </AppSidebar>,
    );
    expect(screen.getByTestId("nav-leaf-mesh-peers")).toBeInTheDocument();
    expect(screen.getByTestId("nav-leaf-mesh-peers")).toHaveAttribute("data-active", "true");
  });

  it("folds and unfolds a section via its toggle", () => {
    render(
      <AppSidebar active="stacks-list" onSelect={() => {}} header={<p>header</p>}>
        <p>child</p>
      </AppSidebar>,
    );
    // Mesh starts closed (active leaf is stacks-list).
    expect(screen.queryByTestId("nav-leaf-mesh-peers")).toBeNull();
    fireEvent.click(screen.getByTestId("nav-toggle-mesh"));
    expect(screen.getByTestId("nav-leaf-mesh-peers")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("nav-toggle-mesh"));
    expect(screen.queryByTestId("nav-leaf-mesh-peers")).toBeNull();
  });
});
