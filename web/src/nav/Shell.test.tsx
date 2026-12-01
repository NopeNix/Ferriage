import { render, screen } from "@testing-library/react";
import { describe, it, expect } from "vitest";
import { ShellHeader } from "./Shell";
import { findLeaf } from "./model";

const LEAF = findLeaf("stacks-list")!;

describe("ShellHeader (WP 5.1 live + theme)", () => {
  it("shows user badge, live indicator and theme switcher — no refresh, no second headline", () => {
    render(<ShellHeader sub="dev@example.com" lastAt={null} leaf={LEAF} />);
    // Session 105 #4: the module name double-header was
    // removed — the sidebar nav carries it; here only the
    // <hr>-ed live bar remains.
    expect(screen.queryByTestId("page-headline")).toBeNull();
    expect(screen.getByTestId("user-badge")).toHaveTextContent("dev@example.com");
    expect(screen.getByTestId("live-indicator")).toHaveTextContent("Live");
    expect(screen.getByTestId("theme-switcher")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /refresh/i })).toBeNull();
  });

  it("omits the user badge when there is no user yet", () => {
    render(<ShellHeader sub={null} lastAt={null} leaf={LEAF} />);
    expect(screen.queryByTestId("user-badge")).toBeNull();
  });
});
