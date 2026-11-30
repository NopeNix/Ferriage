import { render, screen, fireEvent } from "@testing-library/react";
import { describe, it, expect, beforeEach } from "vitest";
import { DataTable } from "./DataTable";
import { TableCell, TableRow } from "./ui/table";

interface Row { id: string; name: string; kind: string }
const ROWS: Row[] = [
  { id: "1", name: "alpha", kind: "state" },
  { id: "2", name: "beta", kind: "adopted" },
  { id: "3", name: "gamma", kind: "state" },
];

function setup() {
  return render(
    <DataTable<Row>
      testId="dt"
      columns={[
        { id: "name", header: "Name", text: (r) => r.name },
        { id: "kind", header: "Kind", text: (r) => r.kind, values: ["state", "adopted"] },
      ]}
      rows={ROWS}
      rowKey={(r) => r.id}
      renderRow={(r) => (
        <TableRow key={r.id}>
          <TableCell data-testid="dt-name">{r.name}</TableCell>
          <TableCell>{r.kind}</TableCell>
        </TableRow>
      )}
    />,
  );
}

describe("DataTable", () => {
  beforeEach(() => window.localStorage.clear());

  it("defaults to 100 rows per page", () => {
    setup();
    expect(screen.getByTestId("dt-page-size")).toHaveValue(100);
    expect(screen.getByTestId("dt-count")).toHaveTextContent("1–3 of 3");
  });

  it("text filter narrows rows (Grafana-style)", () => {
    setup();
    fireEvent.change(screen.getByTestId("dt-filter-name"), { target: { value: "alp" } });
    expect(screen.getAllByTestId("dt-name")).toHaveLength(1);
    expect(screen.getByTestId("dt-clear-filters")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("dt-clear-filters"));
    expect(screen.getAllByTestId("dt-name")).toHaveLength(3);
  });

  it("enum filter is a multi-select dropdown", () => {
    setup();
    fireEvent.click(screen.getByTestId("dt-filter-kind"));
    fireEvent.click(screen.getByTestId("dt-filter-value-kind-state"));
    expect(screen.getAllByTestId("dt-name")).toHaveLength(2);
    fireEvent.click(screen.getByTestId("dt-filter-value-kind-adopted"));
    expect(screen.getAllByTestId("dt-name")).toHaveLength(3);
  });

  it("page size is directly editable and paginates", () => {
    const many: Row[] = Array.from({ length: 30 }, (_, i) => ({ id: String(i), name: `s${i}`, kind: "state" }));
    render(
      <DataTable<Row>
        testId="dt2"
        columns={[{ id: "name", header: "Name", text: (r) => r.name }]}
        rows={many}
        rowKey={(r) => r.id}
        renderRow={(r) => (
          <TableRow key={r.id}>
            <TableCell data-testid="dt2-name">{r.name}</TableCell>
          </TableRow>
        )}
      />,
    );
    fireEvent.change(screen.getByTestId("dt2-page-size"), { target: { value: "10" } });
    expect(screen.getAllByTestId("dt2-name")).toHaveLength(10);
    expect(screen.getByTestId("dt2-page-info")).toHaveTextContent("Page 1 / 3");
    fireEvent.click(screen.getByTestId("dt2-next"));
    expect(screen.getByTestId("dt2-page-info")).toHaveTextContent("Page 2 / 3");
    fireEvent.click(screen.getByTestId("dt2-last"));
    expect(screen.getByTestId("dt2-page-info")).toHaveTextContent("Page 3 / 3");
    fireEvent.click(screen.getByTestId("dt2-first"));
    expect(screen.getByTestId("dt2-page-info")).toHaveTextContent("Page 1 / 3");
    // Preset buttons set the same value.
    fireEvent.click(screen.getByTestId("dt2-page-size-25"));
    expect(screen.getByTestId("dt2-page-size")).toHaveValue(25);
    expect(screen.getAllByTestId("dt2-name")).toHaveLength(25);
  });

  it("Variable mode fills height; Scroll is the other mode", () => {
    setup();
    expect(screen.getByTestId("dt-mode-scroll")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("dt-scroll")).toHaveClass("max-h-[70vh]");
    fireEvent.click(screen.getByTestId("dt-mode-variable"));
    expect(screen.getByTestId("dt-mode-variable")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("dt-variable")).toBeInTheDocument();
  });

  it("sorts by column header click", () => {
    setup();
    fireEvent.click(screen.getByTestId("dt-sort-name"));
    expect(screen.getAllByTestId("dt-name").map((n) => n.textContent)).toEqual(["alpha", "beta", "gamma"]);
    fireEvent.click(screen.getByTestId("dt-sort-name"));
    expect(screen.getAllByTestId("dt-name").map((n) => n.textContent)).toEqual(["gamma", "beta", "alpha"]);
  });
});
