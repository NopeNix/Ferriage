import { render, screen } from "@testing-library/react";
import { describe, it, expect } from "vitest";
import { ShellHeader } from "./Shell";
import { findLeaf } from "./model";

const LEAF = findLeaf("stacks-list")!;

describe("ShellHeader (WP 5.1 live + theme)", () => {
  it("shows the module headline, user badge, live indicator and theme switcher — no refresh", () => {
    render(<ShellHeader sub="dev@example.com" lastAt={null} leaf={LEAF} />);
    // Session 107 #1: the headline sits in the main-area
    // top bar, above the <hr> (the page's own table headline
    // was removed instead — no double header).
    expect(screen.getByTestId("page-headline")).toHaveTextContent("Stacks");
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
