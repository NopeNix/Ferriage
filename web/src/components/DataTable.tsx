import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import {
  ArrowDown,
  ArrowUp,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ChevronUp,
  ChevronsLeft,
  ChevronsRight,
  Filter,
  X,
} from "lucide-react";
import { Button } from "./ui/button";
import { Input } from "./ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "./ui/table";
import { cn } from "../lib/utils";

/**
 * DataTable — shared table chrome for Ferriage lists.
 *
 * Grafana-style, session 099:
 * - Every table scrolls inside its own container (sticky header,
 *   both axes), instead of stretching the page.
 * - Per-column filter row under the header (Grafana filter
 *   option): text columns get a substring box, enum columns get
 *   a multi-select dropdown; active filters badge the header.
 * - Pagination with a directly editable page size (input, not
 *   just presets), default 100 rows/page.
 * - "Variable" display mode: the table area fills the available
 *   page height (flex-1, min-h-0) and the scroll region is the
 *   table body itself — no page-level scrollbar. Variable
 *   auto-fits the page size to the visible height, so the last
 *   row always lands at the fold.
 *
 * Display mode + page size persist per-table in localStorage
 * (presentation-only, never mesh state).
 */

export type DisplayMode = "scroll" | "variable";

export interface ColumnDef<T> {
  id: string;
  header: React.ReactNode;
  /** Text shown / searched for this row in this column. */
  text: (row: T) => string;
  /** Rendered cell. Defaults to `text(row)`. */
  cell?: (row: T) => React.ReactNode;
  /** Enum values for a multi-select filter (omit for text filter). */
  values?: string[];
  /** Hide the filter for this column (e.g. checkbox / actions). */
  noFilter?: boolean;
  /** Sortable (default true). Header click toggles asc/desc. */
  sortable?: boolean;
  className?: string;
  headClassName?: string;
  /** Hide this column below the md breakpoint (phone layouts,
   *  session 442): col, header, filter cell and rendered row
   *  cells all drop out; the column stays in `columns` so
   *  filters/sort state and tests keep working, and its filter
   *  control renders hidden but functional. */
  hideBelowMd?: boolean;
  /** Hide below ~400px (Tailwind `min-[400px]`): used for the
   *  Origin badge column on very narrow phones (442). */
  hideBelow400?: boolean;
}

export interface DataTableProps<T> {
  testId: string;
  columns: ColumnDef<T>[];
  rows: T[];
  rowKey: (row: T) => string;
  /** Render one body row's cells (must return <TableRow>). */
  renderRow: (row: T) => React.ReactNode;
  defaultPageSize?: number;
  /** External text search applied before column filters. */
  searchText?: (row: T) => string;
  emptyLabel?: string;
  onRowClick?: (row: T) => void;
  /** Fixed header row rendered above the column headers (e.g. select-all checkbox row is part of renderRow). */
  className?: string;
  /**
   * Reports the rows visible *after* column filters (and
   * external search), across all pages — not just the
   * current page. Tables with a leading select column use
   * this for the header select-all: "select all" must mean
   * "everything the filter shows", never the unfiltered set.
   */
  onFilteredRows?: (rows: T[]) => void;
  /**
   * 446: hide the pager below md (~phone) while `true` — the
   * services tools drawer opening squeezes this table to ~4px
   * and `shrink-0` pager bars then overflow unattended into
   * the drawer zone. Desktop (md+) always shows the pager.
   */
  hidePagerBelowMd?: boolean;
}

const DEFAULT_PAGE_SIZE = 100;
export const PAGE_SIZE_OPTIONS = [10, 25, 50, 100, 250, 500];

function lsKey(testId: string) {
  return `ferriage:table:${testId}`;
}

function readPrefs(testId: string): { pageSize: number; mode: DisplayMode } {
  try {
    const raw = window.localStorage.getItem(lsKey(testId));
    if (raw) {
      const p = JSON.parse(raw) as { pageSize?: number; mode?: string };
      return {
        pageSize: typeof p.pageSize === "number" && p.pageSize > 0 ? Math.floor(p.pageSize) : DEFAULT_PAGE_SIZE,
        mode: p.mode === "variable" ? "variable" : "scroll",
      };
    }
  } catch {
    /* private mode — in-session prefs still work */
  }
  return { pageSize: DEFAULT_PAGE_SIZE, mode: "scroll" };
}

function writePrefs(testId: string, pageSize: number, mode: DisplayMode) {
  try {
    window.localStorage.setItem(lsKey(testId), JSON.stringify({ pageSize, mode }));
  } catch {
    /* ignore */
  }
}

/** Row height estimate for Variable auto-fit (Tailwind h-10 header, ~41px rows). */
const ROW_PX = 41;
const HEADER_PX = 80; // header + filter row + pager chrome

export function DataTable<T>({
  testId,
  columns,
  rows,
  rowKey: _rowKey,
  renderRow,
  defaultPageSize = DEFAULT_PAGE_SIZE,
  searchText,
  emptyLabel = "No rows match the current filters.",
  onRowClick,
  onFilteredRows,
  hidePagerBelowMd,
}: DataTableProps<T>) {
  void onRowClick;
  void _rowKey;
  const [prefs, setPrefs] = useState(() => {
    const p = readPrefs(testId);
    return { pageSize: defaultPageSize && readPrefs(testId).pageSize === DEFAULT_PAGE_SIZE ? defaultPageSize : p.pageSize, mode: p.mode };
  });
  const [page, setPage] = useState(0);
  const [sort, setSort] = useState<{ id: string; dir: 1 | -1 } | null>(null);
  const [textFilters, setTextFilters] = useState<Record<string, string>>({});
  const [multiFilters, setMultiFilters] = useState<Record<string, Set<string>>>({});
  const [openFilter, setOpenFilter] = useState<string | null>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const [variableSize, setVariableSize] = useState(prefs.pageSize);

  const pageSize = prefs.mode === "variable" ? variableSize : prefs.pageSize;
  const mode = prefs.mode;

  useEffect(() => {
    writePrefs(testId, prefs.pageSize, prefs.mode);
  }, [testId, prefs.pageSize, prefs.mode]);

  // Variable: fit page size to the available height so the
  // table always fills the page exactly — no scrollbars, no gap.
  // Measure the *parent* (the flex-1 wrapper), not the scroll
  // area itself: the scroll area's height is what we're solving
  // for, and reading it back is circular (a collapsed parent
  // yields 1 row forever). Fall back to the viewport when the
  // parent has no height yet (e.g. nested Card wrappers that
  // don't stretch) instead of collapsing to 1 row.
  useLayoutEffect(() => {
    if (mode !== "variable") return;
    const el = scrollRef.current;
    if (!el) return;
    const fit = () => {
      const parent = el.parentElement as HTMLElement | null;
      const avail = parent?.clientHeight ?? 0;
      const h = avail > 0 ? avail : Math.max(320, window.innerHeight - 240);
      const n = Math.max(5, Math.floor((h - HEADER_PX) / ROW_PX));
      setVariableSize((cur) => (cur === n ? cur : n));
    };
    fit();
    const observed = el.parentElement ?? el;
    const ro = new ResizeObserver(fit);
    ro.observe(observed);
    window.addEventListener("resize", fit);
    return () => {
      ro.disconnect();
      window.removeEventListener("resize", fit);
    };
  }, [mode, rows.length]);

  // Reset to first page when the row set or filters change.
  useEffect(() => {
    setPage(0);
  }, [rows, textFilters, multiFilters, searchText, pageSize]);

  const filtered = useMemo(() => {
    let out = rows;
    for (const [colId, q] of Object.entries(textFilters)) {
      const needle = q.trim().toLowerCase();
      if (!needle) continue;
      const col = columns.find((c) => c.id === colId);
      if (!col) continue;
      out = out.filter((r) => col.text(r).toLowerCase().includes(needle));
    }
    for (const [colId, selected] of Object.entries(multiFilters)) {
      if (selected.size === 0) continue;
      const col = columns.find((c) => c.id === colId);
      if (!col) continue;
      out = out.filter((r) => selected.has(col.text(r)));
    }
    if (sort) {
      const col = columns.find((c) => c.id === sort.id);
      if (col) {
        out = [...out].sort((a, b) => col.text(a).localeCompare(col.text(b), undefined, { numeric: true }) * sort.dir);
      }
    }
    return out;
  }, [rows, textFilters, multiFilters, sort, columns, searchText]);

  // Keep the parent's "filtered" view in step with the
  // filters/sort — it drives the header select-all. The
  // ref guard matters: `filtered` is a fresh array every
  // render, and the parent's setState re-renders us — an
  // unguarded effect would loop.
  const onFilteredRowsRef = useRef(onFilteredRows);
  onFilteredRowsRef.current = onFilteredRows;
  const lastReportedRef = useRef<T[] | null>(null);
  useEffect(() => {
    const last = lastReportedRef.current;
    if (
      last !== null &&
      last.length === filtered.length &&
      last.every((r, i) => r === filtered[i])
    ) {
      return;
    }
    lastReportedRef.current = filtered;
    onFilteredRowsRef.current?.(filtered);
  }, [filtered]);

  const total = filtered.length;
  const pageCount = Math.max(1, Math.ceil(total / pageSize));
  const safePage = Math.min(page, pageCount - 1);
  const from = total === 0 ? 0 : safePage * pageSize + 1;
  const to = Math.min(total, safePage * pageSize + pageSize);
  const pageRows = filtered.slice(safePage * pageSize, safePage * pageSize + pageSize);

  const activeFilterCount =
    Object.values(textFilters).filter((v) => v.trim()).length +
    Object.values(multiFilters).filter((s) => s.size > 0).length;

  const clearFilters = () => {
    setTextFilters({});
    setMultiFilters({});
    setOpenFilter(null);
  };

  const setPageSize = (n: number) => {
    const v = Math.max(1, Math.floor(n) || DEFAULT_PAGE_SIZE);
    setPrefs((p) => ({ ...p, pageSize: v }));
    setPage(0);
  };

  const toggleSort = (id: string) => {
    setSort((cur) => (cur?.id === id ? { id, dir: cur.dir === 1 ? -1 : 1 } : { id, dir: 1 }));
  };

  const sortIcon = (id: string) =>
    sort?.id !== id ? (
      <ChevronUp className="size-3.5 opacity-40" />
    ) : sort.dir === 1 ? (
      <ArrowUp className="size-3.5" />
    ) : (
      <ArrowDown className="size-3.5" />
    );

  const filterActive = (col: ColumnDef<T>) => {
    if (col.values) return (multiFilters[col.id]?.size ?? 0) > 0;
    return Boolean(textFilters[col.id]?.trim());
  };

  const filterLabel = (col: ColumnDef<T>) => {
    if (col.values) {
      const n = multiFilters[col.id]?.size ?? 0;
      return n > 0 ? `Filter ${String(col.header)} (${n})` : `Filter ${String(col.header)}`;
    }
    return `Filter ${String(col.header)}`;
  };

  // Grafana-style filter row: one control per column, directly
  // under the header, always visible (no hover needed).
  const filterRow = (
    <TableRow className="hover:bg-transparent">
      {columns.map((col) => {
        if (col.noFilter) return <TableCell key={col.id} className={cn("p-1", col.hideBelow400 && "hidden min-[400px]:table-cell", col.hideBelowMd && "hidden md:table-cell")} />;
        if (col.values) {
          const selected = multiFilters[col.id] ?? new Set<string>();
          const isOpen = openFilter === col.id;
          return (
            <TableCell key={col.id} className={cn("relative p-1", col.hideBelow400 && "hidden min-[400px]:table-cell", col.hideBelowMd && "hidden md:table-cell")}>
              <button
                type="button"
                data-testid={`${testId}-filter-${col.id}`}
                aria-label={filterLabel(col)}
                aria-expanded={isOpen}
                onClick={() => setOpenFilter(isOpen ? null : col.id)}
                className={cn(
                  "flex h-7 w-full items-center gap-1 rounded-md border px-2 text-xs",
                  filterActive(col) ? "border-primary bg-primary/10 text-foreground" : "text-muted-foreground hover:bg-accent",
                )}
              >
                <Filter className="size-3 shrink-0" />
                <span className="truncate">
                  {selected.size > 0 ? `${selected.size} selected` : "All"}
                </span>
                <ChevronDown className="ml-auto size-3 shrink-0" />
              </button>
              {isOpen && (
                <div
                  className="absolute z-20 mt-1 w-44 rounded-md border bg-popover p-1 text-popover-foreground shadow-md"
                  data-testid={`${testId}-filter-menu-${col.id}`}
                >
                  <button
                    type="button"
                    className="flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-xs hover:bg-accent"
                    onClick={() => {
                      setMultiFilters((f) => ({ ...f, [col.id]: new Set() }));
                    }}
                    data-testid={`${testId}-filter-clear-${col.id}`}
                  >
                    <X className="size-3" /> Clear
                  </button>
                  {col.values.map((v) => {
                    const on = selected.has(v);
                    return (
                      <label key={v} className="flex cursor-pointer items-center gap-2 rounded-sm px-2 py-1.5 text-xs hover:bg-accent">
                        <input
                          type="checkbox"
                          checked={on}
                          onChange={() =>
                            setMultiFilters((f) => {
                              const next = new Set(f[col.id] ?? []);
                              if (on) next.delete(v);
                              else next.add(v);
                              return { ...f, [col.id]: next };
                            })
                          }
                          data-testid={`${testId}-filter-value-${col.id}-${v}`}
                        />
                        <span className="truncate">{v}</span>
                      </label>
                    );
                  })}
                </div>
              )}
            </TableCell>
          );
        }
        return (
          <TableCell key={col.id} className={cn("p-1", col.hideBelow400 && "hidden min-[400px]:table-cell", col.hideBelowMd && "hidden md:table-cell")}>
            <Input
              className={cn("h-7 px-2 text-xs", filterActive(col) && "border-primary bg-primary/10")}
              placeholder={`Filter ${String(col.header)}…`}
              value={textFilters[col.id] ?? ""}
              onChange={(e) => setTextFilters((f) => ({ ...f, [col.id]: e.target.value }))}
              data-testid={`${testId}-filter-${col.id}`}
              aria-label={filterLabel(col)}
            />
          </TableCell>
        );
      })}
    </TableRow>
  );

  const pager = (
    <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground" data-testid={`${testId}-pager`}>
      <span data-testid={`${testId}-count`}>
        {from}–{to} of {total}
      </span>
      {mode === "scroll" && (
      <div className="flex items-center gap-0.5" role="group" aria-label="Page size presets">
        {PAGE_SIZE_OPTIONS.map((n) => (
          <button
            key={n}
            type="button"
            onClick={() => setPageSize(n)}
            data-testid={`${testId}-page-size-${n}`}
            aria-pressed={prefs.pageSize === n}
            className={cn(
              "h-7 rounded-md px-2 text-xs hover:bg-accent",
              prefs.pageSize === n && "bg-accent font-medium text-foreground",
            )}
          >
            {n}
          </button>
        ))}
      </div>
      )}
      <div className="ml-auto flex items-center gap-1">
        <Button variant="outline" size="sm" disabled={safePage === 0} onClick={() => setPage(0)} data-testid={`${testId}-first`} aria-label="First page">
          <ChevronsLeft className="size-4" />
        </Button>
        <Button variant="outline" size="sm" disabled={safePage === 0} onClick={() => setPage((p) => Math.max(0, p - 1))} data-testid={`${testId}-prev`} aria-label="Previous page">
          <ChevronLeft className="size-4" />
        </Button>
        <span data-testid={`${testId}-page-info`} className="px-1 text-xs tabular-nums">
          Page {safePage + 1} / {pageCount}
        </span>
        <Button variant="outline" size="sm" disabled={safePage >= pageCount - 1} onClick={() => setPage((p) => p + 1)} data-testid={`${testId}-next`} aria-label="Next page">
          <ChevronRight className="size-4" />
        </Button>
        <Button variant="outline" size="sm" disabled={safePage >= pageCount - 1} onClick={() => setPage(pageCount - 1)} data-testid={`${testId}-last`} aria-label="Last page">
          <ChevronsRight className="size-4" />
        </Button>
      </div>
      <div className="flex items-center gap-0.5" role="group" aria-label="Display mode">
        <button
          type="button"
          onClick={() => setPrefs((p) => ({ ...p, mode: "scroll" }))}
          data-testid={`${testId}-mode-scroll`}
          aria-pressed={mode === "scroll"}
          className={cn("h-7 rounded-md px-2 text-xs hover:bg-accent", mode === "scroll" && "bg-accent font-medium text-foreground")}
          title="Fixed: scroll inside the table, page scrolls normally"
        >
          Fixed
        </button>
        <button
          type="button"
          onClick={() => setPrefs((p) => ({ ...p, mode: "variable" }))}
          data-testid={`${testId}-mode-variable`}
          aria-pressed={mode === "variable"}
          className={cn("h-7 rounded-md px-2 text-xs hover:bg-accent", mode === "variable" && "bg-accent font-medium text-foreground")}
          title="Fill Height: fill the page height exactly, no scrollbars"
        >
          Fill Height
        </button>
      </div>
      {activeFilterCount > 0 && (
        <button
          type="button"
          onClick={clearFilters}
          data-testid={`${testId}-clear-filters`}
          className="inline-flex h-7 items-center gap-1 rounded-md px-2 text-xs text-muted-foreground hover:bg-accent hover:text-foreground"
        >
          <X className="size-3" /> Clear filters ({activeFilterCount})
        </button>
      )}
    </div>
  );

  const body = (
    <>
      <div
        ref={scrollRef}
        data-testid={`${testId}-scroll`}
        className={cn(
          "relative w-full overflow-auto rounded-md border max-md:rounded-none max-md:border-x-0",
          "min-h-0 flex-1",
        )}
      >
        {/* Sticky header is handled by TableHeader's sticky class;
            this wrapper only scrolls. table-fixed + col widths
            from ColumnDef keep wide tables inside narrow panes
            (session 113: no horizontal scroll, cells truncate).
            ColumnDef.className carries the <col> width. */}
        <Table data-testid={testId} className="table-fixed">
          <colgroup>
            {columns.map((col) => (
              <col key={col.id} className={cn(col.className, col.hideBelow400 && "hidden min-[400px]:table-column", col.hideBelowMd && "hidden md:table-column")} />
            ))}
          </colgroup>
          <TableHeader>
            <TableRow>
              {columns.map((col) => (
                <TableHead key={col.id} className={cn(col.headClassName, col.hideBelow400 && "hidden min-[400px]:table-cell", col.hideBelowMd && "hidden md:table-cell")}>
                  {col.sortable === false ? (
                    col.header
                  ) : (
                    <button type="button" className="flex items-center gap-1" onClick={() => toggleSort(col.id)} data-testid={`${testId}-sort-${col.id}`}>
                      {col.header} {sortIcon(col.id)}
                    </button>
                  )}
                </TableHead>
              ))}
            </TableRow>
            {filterRow}
          </TableHeader>
          <TableBody>
            {pageRows.map((r) => renderRow(r))}
            {pageRows.length === 0 && (
              <TableRow>
                <TableCell colSpan={columns.length} className="py-8 text-center text-sm text-muted-foreground">
                  {emptyLabel}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>
      <div className={cn("shrink-0 pt-2", hidePagerBelowMd && "max-md:hidden")}>{pager}</div>
    </>
  );

  if (mode === "variable") {
    return (
      <div data-testid={`${testId}-variable`} className="flex min-h-0 flex-1 flex-col">
        {body}
      </div>
    );
  }
  // Scroll mode declares a height budget, not a vh
  // request (session 115): a max-h-[70vh] on a 18-row
  // stack eats the whole detail pane and pushed the
  // tools drawer below the fold — the original 114 bug.
  // Sized by the parent, the table body scrolls inside
  // whatever height it is given.
  return (
    <div data-testid={`${testId}-scroll-mode`} className="flex min-h-0 flex-1 flex-col">
      {body}
    </div>
  );
}
