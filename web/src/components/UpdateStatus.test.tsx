import { render, screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, test, vi } from "vitest";
import { UpdateStatus } from "./UpdateStatus";
import { api } from "../api/client";

vi.mock("../api/client", () => ({
  api: {
    update: vi.fn(),
    setUpdatePolicy: vi.fn(),
  },
}));

beforeEach(() => {
  vi.mocked(api.update).mockResolvedValue({
    stacks: [
      {
        stack: "demo",
        state: "available",
        policy: "poll",
        stateful: true,
        checked_at: "2026-11-20T18:00:00Z",
        services: [{ service: "app", image: "nginx:1", outcome: "available" }],
      },
    ],
  });
});

test("renders policy, state, and stateful flag", async () => {
  render(<UpdateStatus />);
  await waitFor(() => expect(screen.getByTestId("update-stack")).toBeInTheDocument());
  expect(screen.getByText("demo")).toBeInTheDocument();
  expect(screen.getAllByText("poll").length).toBeGreaterThan(0);
  expect(screen.getByText(/stateful/)).toBeInTheDocument();
  expect(screen.getAllByText(/available/).length).toBeGreaterThan(0);
});

test("shows empty state", async () => {
  vi.mocked(api.update).mockResolvedValue({ stacks: [] });
  render(<UpdateStatus />);
  await waitFor(() => expect(screen.getByTestId("update-empty")).toBeInTheDocument());
});

test("surfaces policy errors instead of swallowing them", async () => {
  const { fireEvent } = await import("@testing-library/react");
  vi.mocked(api.setUpdatePolicy).mockRejectedValue(new Error("409 adopted only"));
  render(<UpdateStatus />);
  await waitFor(() => expect(screen.getByTestId("update-policy-demo")).toBeInTheDocument());
  fireEvent.click(screen.getByTestId("update-policy-demo"));
  await waitFor(() => expect(screen.getByTestId("update-policy-error")).toBeInTheDocument());
  expect(screen.getByTestId("update-policy-error")).toHaveTextContent("409 adopted only");
});
