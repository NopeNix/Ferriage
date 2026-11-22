import { render, screen, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi } from "vitest";
import { AboutPage } from "./AboutPage";

const PEER = { peer_id: "abcdef1234567890abcdef1234567890", version: "v0.1.0", commit: "abc123def456" };

describe("AboutPage", () => {
  it("shows peer + UI build identity and signed-in user", () => {
    render(
      <AboutPage peer={PEER} sub="dev@example.com" uiVersion="dev" uiCommit="unknown" onRefresh={() => {}} />,
    );
    expect(screen.getByTestId("about-page")).toBeInTheDocument();
    expect(screen.getByTestId("about-peer-id")).toHaveTextContent(PEER.peer_id);
    expect(screen.getByTestId("about-peer-version")).toHaveTextContent("v0.1.0");
    expect(screen.getByTestId("about-peer-commit")).toHaveTextContent("abc123def456");
    expect(screen.getByTestId("about-ui-version")).toHaveTextContent("dev");
    expect(screen.getByTestId("about-ui-commit")).toHaveTextContent("unknown");
    expect(screen.getByTestId("about-user")).toHaveTextContent("dev@example.com");
  });

  it("shows placeholders when the peer is unavailable", () => {
    render(<AboutPage peer={null} sub={null} uiVersion="dev" uiCommit="unknown" onRefresh={() => {}} />);
    expect(screen.getByTestId("about-peer-id")).toHaveTextContent("—");
    expect(screen.getByTestId("about-user")).toHaveTextContent("—");
  });

  it("calls onRefresh when the refresh button is clicked", () => {
    const onRefresh = vi.fn();
    render(<AboutPage peer={PEER} sub="dev@example.com" uiVersion="dev" uiCommit="unknown" onRefresh={onRefresh} />);
    fireEvent.click(screen.getByTestId("about-refresh"));
    expect(onRefresh).toHaveBeenCalledTimes(1);
  });
});
