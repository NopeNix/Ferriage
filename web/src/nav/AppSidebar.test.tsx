import { render, screen, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi } from "vitest";
import { AppSidebar } from "./AppSidebar";
import { ALL_LEAVES, NAV } from "./model";

describe("AppSidebar", () => {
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
    expect(screen.queryByTestId("nav-leaf-nodes-list")).toBeNull();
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
    expect(screen.getByTestId("nav-leaf-settings-defaults")).toHaveClass("font-medium");
    expect(screen.getByTestId("nav-leaf-stacks-list")).not.toHaveClass("font-medium");
  });

  it("folds and unfolds a section via its toggle", () => {
    render(
      <AppSidebar active="stacks-list" onSelect={() => {}} header={<p>header</p>}>
        <p>child</p>
      </AppSidebar>,
    );
    // Nodes starts closed (active leaf is stacks-list).
    expect(screen.queryByTestId("nav-leaf-nodes-list")).toBeNull();
    fireEvent.click(screen.getByTestId("nav-toggle-nodes"));
    expect(screen.getByTestId("nav-leaf-nodes-list")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("nav-toggle-nodes"));
    expect(screen.queryByTestId("nav-leaf-nodes-list")).toBeNull();
  });
});
