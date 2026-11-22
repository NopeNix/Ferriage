import { render, screen } from "@testing-library/react";
import { describe, it, expect } from "vitest";
import { AboutPage } from "./AboutPage";

const PEER = { peer_id: "abcdef1234567890abcdef1234567890", version: "v0.1.0", commit: "c0ffee123456" };

describe("AboutPage", () => {
  it("shows peer + UI build identity and signed-in user (no refresh button — WP 5.1)", () => {
    render(
      <AboutPage peer={PEER} sub="dev@example.com" uiVersion="dev" uiCommit="unknown" />,
    );
    expect(screen.getByTestId("about-page")).toBeInTheDocument();
    expect(screen.getByTestId("about-peer-id")).toHaveTextContent(PEER.peer_id);
    expect(screen.getByTestId("about-peer-version")).toHaveTextContent("v0.1.0");
    expect(screen.getByTestId("about-peer-commit")).toHaveTextContent("c0ffee123456");
    expect(screen.getByTestId("about-ui-version")).toHaveTextContent("dev");
    expect(screen.getByTestId("about-ui-commit")).toHaveTextContent("unknown");
    expect(screen.getByTestId("about-user")).toHaveTextContent("dev@example.com");
    expect(screen.queryByTestId("about-refresh")).toBeNull();
  });

  it("shows placeholders when the peer is unavailable", () => {
    render(<AboutPage peer={null} sub={null} uiVersion="dev" uiCommit="unknown" />);
    expect(screen.getByTestId("about-peer-id")).toHaveTextContent("—");
    expect(screen.getByTestId("about-user")).toHaveTextContent("—");
  });
});
