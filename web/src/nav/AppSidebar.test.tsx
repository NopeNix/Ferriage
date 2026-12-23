import { render, screen, fireEvent, within } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { AppSidebar } from "./AppSidebar";
import { ALL_LEAVES, NAV } from "./model";
import { SECTION_KEY } from "./persistence";

// Session 111: leaf ids exist twice in the DOM (expanded
// row + collapsed icon). Queries target the expanded
// subtree ("app-nav"); the icon lane is its own nav.
const expandedLeaf = (id: string) =>
  within(screen.getByTestId("app-nav")).getByTestId(`nav-leaf-${id}`);
const expandedQuery = (id: string) =>
  within(screen.getByTestId("app-nav")).queryByTestId(`nav-leaf-${id}`);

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
    expect(expandedLeaf("stacks-list")).toBeInTheDocument();
    // Folded sections keep their leaves out of the expanded
    // subtree until unfolded (the icon lane carries them
    // separately).
    expect(expandedQuery("mesh-peers")).toBeNull();
    expect(expandedQuery("settings-audit")).toBeNull();
    expect(screen.getByTestId("app-shell")).toBeInTheDocument();
    expect(screen.getByTestId("app-nav")).toBeInTheDocument();
    expect(screen.getByTestId("app-content")).toHaveTextContent("child");
    // 447 mobile full-bleed: no page padding below md, desktop px-4 restored at md.
    expect(screen.getByTestId("app-content")).toHaveClass("px-0", "md:px-4");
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
      if (expandedQuery(section.children[0].id) === null) {
        fireEvent.click(screen.getByTestId(`nav-toggle-${section.id}`));
      }
    }
    for (const leaf of ALL_LEAVES) {
      expect(expandedLeaf(leaf.id)).toBeInTheDocument();
    }
  });

  it("444 mobile menu trigger lives in the header area (>=40px, md:hidden) and exists in AppSidebar render", () => {
    render(
      <AppSidebar active="stacks-list" onSelect={() => {}} header={<p data-testid="hdr">header</p>}>
        <p>child</p>
      </AppSidebar>,
    );
    const t = screen.getByTestId("app-menu-trigger");
    expect(t).toBeInTheDocument();
    expect(t).toHaveAttribute("aria-label", "Menu");
    expect(t.className).toContain("size-10");
    expect(t.className).toContain("md:hidden");
    // Sits beside (not inside) the sidebar sheet content: header sibling.
    expect(screen.getByTestId("hdr")).toBeInTheDocument();
  });

  it("calls onSelect with the leaf id when clicked", () => {
    const onSelect = vi.fn();
    render(
      <AppSidebar active="stacks-list" onSelect={onSelect} header={<p>header</p>}>
        <p>child</p>
      </AppSidebar>,
    );
    fireEvent.click(screen.getByTestId("nav-toggle-settings"));
    fireEvent.click(expandedLeaf("settings-audit"));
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
    expect(expandedLeaf("settings-defaults")).toHaveAttribute("data-active", "true");
    expect(expandedLeaf("stacks-list")).toHaveAttribute("data-active", "false");
  });

  it("persists section folds across remounts", () => {
    const { unmount } = render(
      <AppSidebar active="stacks-list" onSelect={() => {}} header={<p>header</p>}>
        <p>child</p>
      </AppSidebar>,
    );
    fireEvent.click(screen.getByTestId("nav-toggle-mesh"));
    expect(expandedLeaf("mesh-peers")).toBeInTheDocument();
    expect(JSON.parse(window.localStorage.getItem(SECTION_KEY) ?? "{}")).toMatchObject({ mesh: true });
    unmount();

    render(
      <AppSidebar active="stacks-list" onSelect={() => {}} header={<p>header</p>}>
        <p>child</p>
      </AppSidebar>,
    );
    // The fold survived the "refresh" (remount with same storage).
    expect(expandedLeaf("mesh-peers")).toBeInTheDocument();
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
    expect(expandedQuery("mesh-peers")).toBeNull();
    rerender(
      <AppSidebar {...props} active="mesh-peers">
        <p>child</p>
      </AppSidebar>,
    );
    expect(expandedLeaf("mesh-peers")).toBeInTheDocument();
    expect(expandedLeaf("mesh-peers")).toHaveAttribute("data-active", "true");
  });

  // Session 420 (WP-7 keyboard fix): the expanded leaf
  // rendered as a href-less <a> (no tabindex) -> absent from
  // Tab order, .focus() no-op, Enter/Space dead (finisher 418
  // live). It must be keyboard-operable like the collapsed
  // <button> leaf: focusable and Enter/Space activate onSelect.
  // jsdom does not synthesise native <button> activation from
  // key events, so after dispatching the real keydown/keyup we
  // dispatch the click a browser would fire for a BUTTON leaf;
  // a manual-handler (anchor) leaf must already have fired.
  it("expanded leaf is focusable and Enter/Space activate onSelect", () => {
    const onSelect = vi.fn();
    render(
      <AppSidebar active="stacks-list" onSelect={onSelect} header={<p>header</p>}>
        <p>child</p>
      </AppSidebar>,
    );
    const leaf = expandedLeaf("stacks-list");
    // Focusable: a real <button>, or any element with tabIndex >= 0.
    expect(leaf.tagName === "BUTTON" || leaf.tabIndex >= 0).toBe(true);
    leaf.focus();
    expect(document.activeElement).toBe(leaf);

    const press = (key: string, code: string) => {
      fireEvent.keyDown(leaf, { key, code });
      fireEvent.keyUp(leaf, { key, code });
      // Browser activation for a native button (jsdom skips it).
      if (leaf.tagName === "BUTTON") leaf.click();
    };
    press("Enter", "Enter");
    expect(onSelect).toHaveBeenCalledWith("stacks-list");
    expect(onSelect).toHaveBeenCalledTimes(1);
    press(" ", "Space");
    expect(onSelect).toHaveBeenCalledWith("stacks-list");
    expect(onSelect).toHaveBeenCalledTimes(2);
  });

  it("folds and unfolds a section via its toggle", () => {
    render(
      <AppSidebar active="stacks-list" onSelect={() => {}} header={<p>header</p>}>
        <p>child</p>
      </AppSidebar>,
    );
    // Mesh starts closed (active leaf is stacks-list).
    expect(expandedQuery("mesh-peers")).toBeNull();
    fireEvent.click(screen.getByTestId("nav-toggle-mesh"));
    expect(expandedLeaf("mesh-peers")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("nav-toggle-mesh"));
    expect(expandedQuery("mesh-peers")).toBeNull();
  });
});
