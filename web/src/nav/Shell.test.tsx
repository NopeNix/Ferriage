import { render, screen } from "@testing-library/react";
import { describe, it, expect } from "vitest";
import { ShellHeader } from "./Shell";

const PEER = { peer_id: "abcdef1234567890abcdef1234567890", version: "v0.1.0", commit: "c0ffee12", sync_peers: ["http://peer-b:8080"] };

describe("ShellHeader (WP 5.1 live + theme)", () => {
  it("shows brand, peer + user badges, live indicator and theme switcher — no refresh", () => {
    render(<ShellHeader peer={PEER} sub="dev@example.com" lastAt={null} />);
    expect(screen.getByText("Ferriage")).toBeInTheDocument();
    expect(screen.getByTestId("peer-badge")).toHaveTextContent("abcdef123456");
    expect(screen.getByTestId("user-badge")).toHaveTextContent("dev@example.com");
    expect(screen.getByTestId("live-indicator")).toHaveTextContent("Live");
    expect(screen.getByTestId("theme-switcher")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /refresh/i })).toBeNull();
  });

  it("omits badges when there is no peer or user yet", () => {
    render(<ShellHeader peer={null} sub={null} lastAt={null} />);
    expect(screen.queryByTestId("peer-badge")).toBeNull();
    expect(screen.queryByTestId("user-badge")).toBeNull();
  });
});
