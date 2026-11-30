import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const auditMock = vi.fn();

vi.mock("../api/client", () => ({
  api: {
    auditSearch: (opts?: unknown) => auditMock(opts),
    auditExportUrl: "/api/audit/export",
  },
}));

import { AuditLog } from "./AuditLog";

const ENTRIES = [
  { ts: "2026-11-20T10:00:00Z", actor: "alice@example.com", action: "deploy", target: "demo", status: 200 },
  { ts: "2026-11-20T11:00:00Z", actor: "bob@example.com", action: "exec", target: "demo/app", status: 502 },
];

beforeEach(() => {
  auditMock.mockReset();
});

describe("AuditLog", () => {
  it("renders entries newest-first with actor, action, target, and status", async () => {
    auditMock.mockResolvedValue({ entries: ENTRIES, total: 2 });
    render(<AuditLog />);
    expect(screen.getByTestId("audit-log")).toBeTruthy();
    await waitFor(() => expect(screen.getAllByTestId("audit-entry")).toHaveLength(2));
    const entries = screen.getAllByTestId("audit-entry");
    expect(entries[0]).toHaveTextContent("alice@example.com");
    expect(entries[0]).toHaveTextContent("deploy");
    expect(entries[0]).toHaveTextContent("demo");
    expect(entries[0]).toHaveTextContent("200");
    expect(entries[1]).toHaveTextContent("502");
  });

  it("shows the empty state when nothing has been recorded", async () => {
    auditMock.mockResolvedValue({ entries: [], total: 0 });
    render(<AuditLog />);
    await waitFor(() => expect(screen.getByTestId("audit-empty")).toBeTruthy());
  });

  it("shows an error state when the peer fails", async () => {
    auditMock.mockRejectedValue(new Error("peer down"));
    render(<AuditLog />);
    await waitFor(() => expect(screen.getByTestId("audit-error")).toBeTruthy());
  });

  it("debounces filter input: typing fires one request per 300ms", async () => {
    auditMock.mockResolvedValue({ entries: [], total: 0 });
    render(<AuditLog />);
    await waitFor(() => expect(auditMock).toHaveBeenCalled());
    const callsAfterMount = auditMock.mock.calls.length;
    const input = screen.getByTestId("audit-actor-filter");
    fireEvent.change(input, { target: { value: "a" } });
    fireEvent.change(input, { target: { value: "ab" } });
    fireEvent.change(input, { target: { value: "abc" } });
    // Rapid typing: still no new request until 300ms elapse.
    expect(auditMock.mock.calls.length).toBe(callsAfterMount);
    await waitFor(
      () => expect(auditMock.mock.calls.length).toBe(callsAfterMount + 1),
      { interval: 10, timeout: 2_000 },
    );
    expect(auditMock.mock.calls.at(-1)?.[0]).toMatchObject({ actor: "abc" });
  });

  it("paginates with total: next/prev move the offset by the page size", async () => {
    auditMock.mockResolvedValue({ entries: ENTRIES, total: 120 });
    render(<AuditLog />);
    await waitFor(() => expect(screen.getByTestId("audit-count")).toHaveTextContent("Showing 1–100 of 120"));
    expect(screen.queryByTestId("audit-page-size")).toBeNull();
    expect(screen.getByTestId("audit-page-size-100")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("audit-prev")).toHaveProperty("disabled", true);
    fireEvent.click(screen.getByTestId("audit-next"));
    await waitFor(() => expect(auditMock.mock.calls.at(-1)?.[0]).toMatchObject({ limit: 100, offset: 100 }));
    await waitFor(() => expect(screen.getByTestId("audit-count")).toHaveTextContent("Showing 101–120 of 120"));
    fireEvent.click(screen.getByTestId("audit-prev"));
    await waitFor(() => expect(auditMock.mock.calls.at(-1)?.[0]).toMatchObject({ limit: 100, offset: 0 }));
    await waitFor(() => expect(screen.getByTestId("audit-count")).toHaveTextContent("Showing 1–100 of 120"));
  });

  it("sends since for a time-range preset", async () => {
    auditMock.mockResolvedValue({ entries: [], total: 0 });
    render(<AuditLog />);
    await waitFor(() => expect(auditMock).toHaveBeenCalled());
    fireEvent.change(screen.getByTestId("audit-range-filter"), { target: { value: "24h" } });
    await waitFor(() => expect(auditMock.mock.calls.at(-1)?.[0]).toHaveProperty("since"));
    const last = auditMock.mock.calls.at(-1)?.[0] as { since?: string } | undefined;
    expect(last?.since).toBeTruthy();
    // since must be a valid RFC 3339 timestamp in the past.
    expect(Date.parse(last!.since!)).not.toBeNaN();
    expect(Date.parse(last!.since!)).toBeLessThanOrEqual(Date.now());
  });

  it("export link points at the raw JSONL download", async () => {
    auditMock.mockResolvedValue({ entries: [], total: 0 });
    render(<AuditLog />);
    await waitFor(() => expect(auditMock).toHaveBeenCalled());
    const link = screen.getByTestId("audit-export");
    expect(link).toHaveAttribute("href", "/api/audit/export");
    expect(link).toHaveAttribute("download", "audit.jsonl");
  });
});
