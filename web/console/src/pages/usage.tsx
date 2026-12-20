import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  flexRender,
  getCoreRowModel,
  getFilteredRowModel,
  getPaginationRowModel,
  getSortedRowModel,
  useReactTable,
  type ColumnDef,
  type SortingState,
} from "@tanstack/react-table";
import { Link } from "react-router-dom";
import { useTranslation } from "react-i18next";
import { Area, AreaChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { ArrowUpDown, ChevronLeft, ChevronRight, FolderOpen, HardDrive, RefreshCw, Search, Upload } from "lucide-react";
import { useAuth } from "@/hooks/use-auth";
import { api, type BucketUsage } from "@/lib/api";
import { cn, formatBytes, formatBytesAxis, formatDate } from "@/lib/utils";
import { PageHeader } from "@/components/page-header";
import { MetricsCard } from "@/components/metrics-card";
import { EmptyState } from "@/components/empty-state";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";

type TopN = 5 | 10 | 20;
type RankMetric = "storage" | "objects";

type RankedRow = {
  key: string;
  name: string;
  href?: string;
  value: number;
  share: number;
  others?: boolean;
  othersCount?: number;
};

function formatShare(value: number, locale: string) {
  return `${new Intl.NumberFormat(locale, { maximumFractionDigits: 1, minimumFractionDigits: 1 }).format(value)}%`;
}

function Segmented<T extends string | number>({
  value,
  onChange,
  options,
  ariaLabel,
}: {
  value: T;
  onChange: (next: T) => void;
  options: { value: T; label: string }[];
  ariaLabel: string;
}) {
  return (
    <div className="inline-flex rounded-lg border bg-muted/40 p-0.5" role="group" aria-label={ariaLabel}>
      {options.map((option) => (
        <button
          key={String(option.value)}
          type="button"
          onClick={() => onChange(option.value)}
          className={cn(
            "rounded-md px-2.5 py-1 text-xs font-medium transition-colors",
            value === option.value
              ? "bg-background text-foreground shadow-xs"
              : "text-muted-foreground hover:text-foreground"
          )}
          aria-pressed={value === option.value}
        >
          {option.label}
        </button>
      ))}
    </div>
  );
}

function BarGauge({
  rows,
  metric,
  locale,
  emptyLabel,
}: {
  rows: RankedRow[];
  metric: RankMetric;
  locale: string;
  emptyLabel: string;
}) {
  const { t } = useTranslation("usage");
  if (rows.length === 0) {
    return <EmptyState title={emptyLabel} className="h-full min-h-56" />;
  }
  const max = Math.max(...rows.map((row) => row.value), 1);

  return (
    <div className="flex h-full flex-col justify-center gap-2.5">
      {rows.map((row) => {
        const width = Math.max(2, (row.value / max) * 100);
        const display =
          metric === "storage" ? formatBytes(row.value, locale) : row.value.toLocaleString(locale);
        const name = row.others
          ? t("gauge.others", { count: row.othersCount ?? 0 })
          : row.name;
        const label = row.href ? (
          <Link
            to={row.href}
            title={row.name}
            className="block truncate font-medium text-foreground hover:text-primary hover:underline"
          >
            {name}
          </Link>
        ) : (
          <span title={name} className="block truncate font-medium text-muted-foreground">
            {name}
          </span>
        );

        return (
          <div key={row.key} className="grid grid-cols-[minmax(0,9.5rem)_1fr_auto] items-center gap-3">
            <div className="min-w-0 text-sm">{label}</div>
            <div className="relative h-3 overflow-hidden rounded-full bg-muted">
              <div
                className={cn(
                  "absolute inset-y-0 left-0 rounded-full",
                  row.others ? "bg-muted-foreground/35" : "bg-primary"
                )}
                style={{ width: `${width}%` }}
                title={`${row.name}: ${display} · ${formatShare(row.share, locale)}`}
              />
            </div>
            <div className="metric-value min-w-[7.5rem] text-right text-xs text-muted-foreground">
              <span className="text-foreground">{display}</span>
              <span className="ml-2">{formatShare(row.share, locale)}</span>
            </div>
          </div>
        );
      })}
    </div>
  );
}

function SortButton({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <button type="button" className="inline-flex items-center gap-1 hover:text-foreground" onClick={onClick}>
      {label}
      <ArrowUpDown className="h-3.5 w-3.5" />
    </button>
  );
}

export function UsagePage() {
  const { t, i18n } = useTranslation(["usage", "common", "dashboard"]);
  const locale = i18n.language;
  const { isAdmin } = useAuth();
  const [topN, setTopN] = useState<TopN>(10);
  const [metric, setMetric] = useState<RankMetric>("storage");
  const [search, setSearch] = useState("");
  const [sorting, setSorting] = useState<SortingState>([{ id: "total_size", desc: true }]);
  const [pageSize, setPageSize] = useState(10);
  const [pageIndex, setPageIndex] = useState(0);

  const usage = useQuery({
    queryKey: ["usage"],
    queryFn: api.getUsage,
    refetchInterval: 60000,
  });

  const summary = usage.data?.summary;
  const buckets = usage.data?.buckets ?? [];
  const totalStorage = summary?.total_size ?? buckets.reduce((sum, b) => sum + b.total_size, 0);
  const totalObjects = summary?.object_count ?? buckets.reduce((sum, b) => sum + b.object_count, 0);

  const rankedRows = useMemo(() => {
    const sorted = [...buckets].sort((a, b) =>
      metric === "storage" ? b.total_size - a.total_size : b.object_count - a.object_count
    );
    const top = sorted.slice(0, topN);
    const rest = sorted.slice(topN);
    const denom = metric === "storage" ? totalStorage : totalObjects;
    const rows: RankedRow[] = top.map((bucket) => {
      const value = metric === "storage" ? bucket.total_size : bucket.object_count;
      return {
        key: bucket.name,
        name: bucket.name,
        href: `/buckets/${encodeURIComponent(bucket.name)}`,
        value,
        share: denom > 0 ? (value / denom) * 100 : 0,
      };
    });
    if (rest.length > 0) {
      const value = rest.reduce(
        (sum, bucket) => sum + (metric === "storage" ? bucket.total_size : bucket.object_count),
        0
      );
      rows.push({
        key: "__others__",
        name: t("usage:gauge.others", { count: rest.length }),
        value,
        share: denom > 0 ? (value / denom) * 100 : 0,
        others: true,
        othersCount: rest.length,
      });
    }
    return rows;
  }, [buckets, metric, topN, totalObjects, totalStorage, t]);

  const storageGrowth = (usage.data?.storage_growth ?? []).map((p) => ({
    date: p.date.slice(5),
    bytes: p.bytes,
  }));

  const columns: ColumnDef<BucketUsage>[] = useMemo(() => {
    const cols: ColumnDef<BucketUsage>[] = [
      {
        accessorKey: "name",
        header: ({ column }) => (
          <SortButton label={t("usage:columns.bucket")} onClick={() => column.toggleSorting(column.getIsSorted() === "asc")} />
        ),
        cell: ({ row }) => (
          <Link
            to={`/buckets/${encodeURIComponent(row.original.name)}`}
            className="font-medium text-primary hover:underline"
          >
            {row.original.name}
          </Link>
        ),
      },
    ];
    if (isAdmin) {
      cols.push({
        accessorKey: "owner",
        header: ({ column }) => (
          <SortButton label={t("usage:columns.owner")} onClick={() => column.toggleSorting(column.getIsSorted() === "asc")} />
        ),
      });
    }
    cols.push(
      {
        accessorKey: "object_count",
        header: ({ column }) => (
          <SortButton label={t("usage:columns.objects")} onClick={() => column.toggleSorting(column.getIsSorted() === "asc")} />
        ),
        cell: ({ row }) => <span className="metric-value">{row.original.object_count.toLocaleString(locale)}</span>,
      },
      {
        accessorKey: "total_size",
        header: ({ column }) => (
          <SortButton label={t("usage:columns.size")} onClick={() => column.toggleSorting(column.getIsSorted() === "asc")} />
        ),
        cell: ({ row }) => <span className="metric-value">{formatBytes(row.original.total_size, locale)}</span>,
      },
      {
        id: "share",
        accessorFn: (row) => (totalStorage > 0 ? row.total_size / totalStorage : 0),
        header: ({ column }) => (
          <SortButton label={t("usage:columns.share")} onClick={() => column.toggleSorting(column.getIsSorted() === "asc")} />
        ),
        cell: ({ row }) => {
          const share = totalStorage > 0 ? (row.original.total_size / totalStorage) * 100 : 0;
          return (
            <div className="flex min-w-[8.5rem] items-center gap-2">
              <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-muted">
                <div className="h-full rounded-full bg-primary" style={{ width: `${Math.min(100, share)}%` }} />
              </div>
              <span className="metric-value w-12 text-right text-xs">{formatShare(share, locale)}</span>
            </div>
          );
        },
      },
      {
        accessorKey: "last_activity",
        header: ({ column }) => (
          <SortButton label={t("usage:columns.lastActivity")} onClick={() => column.toggleSorting(column.getIsSorted() === "asc")} />
        ),
        cell: ({ row }) =>
          row.original.last_activity ? formatDate(row.original.last_activity, locale) : t("common:duration.empty"),
      }
    );
    return cols;
  }, [t, locale, isAdmin, totalStorage]);

  const table = useReactTable({
    data: buckets,
    columns,
    state: { sorting, globalFilter: search, pagination: { pageIndex, pageSize } },
    onSortingChange: setSorting,
    onPaginationChange: (updater) => {
      const next = typeof updater === "function" ? updater({ pageIndex, pageSize }) : updater;
      setPageIndex(next.pageIndex);
      setPageSize(next.pageSize);
    },
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
    getFilteredRowModel: getFilteredRowModel(),
    getPaginationRowModel: getPaginationRowModel(),
    globalFilterFn: (row, _columnId, filterValue) => {
      const q = String(filterValue ?? "").trim().toLowerCase();
      if (!q) return true;
      const name = row.original.name.toLowerCase();
      const owner = (row.original.owner ?? "").toLowerCase();
      return name.includes(q) || (isAdmin && owner.includes(q));
    },
  });

  const filteredCount = table.getFilteredRowModel().rows.length;
  const pageCount = Math.max(1, table.getPageCount());

  return (
    <div>
      <PageHeader
        title={t("usage:title")}
        description={isAdmin ? t("usage:description.admin") : t("usage:description.user")}
        actions={
          <Button variant="outline" size="sm" onClick={() => usage.refetch()} disabled={usage.isFetching}>
            <RefreshCw className={`h-4 w-4 ${usage.isFetching ? "animate-spin" : ""}`} />
            {t("common:refresh")}
          </Button>
        }
      />

      <div className="mb-6 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <MetricsCard
          title={isAdmin ? t("usage:metrics.bucketsAll") : t("usage:metrics.yourBuckets")}
          value={summary?.bucket_count ?? 0}
          icon={FolderOpen}
          loading={usage.isLoading}
        />
        <MetricsCard
          title={t("usage:metrics.objects")}
          value={summary?.object_count ?? 0}
          icon={HardDrive}
          loading={usage.isLoading}
        />
        <MetricsCard
          title={t("usage:metrics.totalStorage")}
          value={formatBytes(summary?.total_size ?? 0, locale)}
          icon={HardDrive}
          loading={usage.isLoading}
        />
        <MetricsCard
          title={t("usage:metrics.uploadBytes")}
          value={formatBytes(summary?.upload_bytes ?? 0, locale)}
          description={t("usage:metrics.download", { bytes: formatBytes(summary?.download_bytes ?? 0, locale) })}
          icon={Upload}
          loading={usage.isLoading}
        />
      </div>

      <div className="mb-6 grid gap-6 xl:grid-cols-2">
        <Card>
          <CardHeader className="gap-3">
            <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
              <div>
                <CardTitle className="text-base">
                  {isAdmin ? t("usage:chart.perBucket") : t("usage:chart.yourBucketStorage")}
                </CardTitle>
                <CardDescription>{t("usage:gauge.description")}</CardDescription>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <Segmented
                  ariaLabel={t("usage:gauge.topLabel")}
                  value={topN}
                  onChange={setTopN}
                  options={[
                    { value: 5, label: t("usage:gauge.top5") },
                    { value: 10, label: t("usage:gauge.top10") },
                    { value: 20, label: t("usage:gauge.top20") },
                  ]}
                />
                <Segmented
                  ariaLabel={t("usage:gauge.metricLabel")}
                  value={metric}
                  onChange={setMetric}
                  options={[
                    { value: "storage", label: t("usage:gauge.byStorage") },
                    { value: "objects", label: t("usage:gauge.byObjects") },
                  ]}
                />
              </div>
            </div>
          </CardHeader>
          <CardContent className="min-h-[22rem]">
            {usage.isLoading ? (
              <div className="space-y-3">
                {Array.from({ length: 8 }).map((_, i) => (
                  <Skeleton key={i} className="h-4 w-full" />
                ))}
              </div>
            ) : (
              <BarGauge
                rows={rankedRows}
                metric={metric}
                locale={locale}
                emptyLabel={t("usage:empty")}
              />
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("usage:chart.growth")}</CardTitle>
            <CardDescription>{t("usage:chart.last30Days")}</CardDescription>
          </CardHeader>
          <CardContent className="h-[22rem]">
            {usage.isLoading ? (
              <Skeleton className="h-full w-full" />
            ) : storageGrowth.length === 0 ? (
              <EmptyState title={t("usage:chart.growthEmpty")} className="h-full" />
            ) : (
              <ResponsiveContainer width="100%" height="100%">
                <AreaChart data={storageGrowth}>
                  <defs>
                    <linearGradient id="usageGrowthFill" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="5%" stopColor="hsl(var(--primary))" stopOpacity={0.28} />
                      <stop offset="95%" stopColor="hsl(var(--primary))" stopOpacity={0} />
                    </linearGradient>
                  </defs>
                  <CartesianGrid strokeDasharray="3 3" className="stroke-muted" />
                  <XAxis dataKey="date" tick={{ fill: "hsl(var(--muted-foreground))" }} />
                  <YAxis
                    tick={{ fill: "hsl(var(--muted-foreground))" }}
                    tickFormatter={(v) => formatBytesAxis(v, locale)}
                    width={72}
                  />
                  <Tooltip
                    formatter={(value: number) => formatBytes(value, locale)}
                    contentStyle={{
                      background: "hsl(var(--popover))",
                      border: "1px solid hsl(var(--border))",
                      borderRadius: "var(--radius)",
                      fontVariantNumeric: "tabular-nums",
                    }}
                  />
                  <Area
                    type="monotone"
                    dataKey="bytes"
                    stroke="hsl(var(--primary))"
                    fill="url(#usageGrowthFill)"
                    name={t("dashboard:chart.series")}
                  />
                </AreaChart>
              </ResponsiveContainer>
            )}
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader className="gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <CardTitle className="text-base">{t("usage:table.title")}</CardTitle>
            <CardDescription>{t("usage:table.description")}</CardDescription>
          </div>
          <div className="relative w-full sm:max-w-xs">
            <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                table.setPageIndex(0);
              }}
              placeholder={isAdmin ? t("usage:searchPlaceholderAdmin") : t("usage:searchPlaceholder")}
              className="pl-9"
            />
          </div>
        </CardHeader>
        <CardContent>
          {usage.isLoading ? (
            <Skeleton className="h-48 w-full" />
          ) : (
            <div className="space-y-4">
              <div className="overflow-hidden rounded-xl border">
                <Table>
                  <TableHeader>
                    {table.getHeaderGroups().map((headerGroup) => (
                      <TableRow key={headerGroup.id}>
                        {headerGroup.headers.map((header) => (
                          <TableHead key={header.id}>
                            {header.isPlaceholder
                              ? null
                              : flexRender(header.column.columnDef.header, header.getContext())}
                          </TableHead>
                        ))}
                      </TableRow>
                    ))}
                  </TableHeader>
                  <TableBody>
                    {table.getRowModel().rows.length ? (
                      table.getRowModel().rows.map((row) => (
                        <TableRow key={row.id}>
                          {row.getVisibleCells().map((cell) => (
                            <TableCell key={cell.id}>
                              {flexRender(cell.column.columnDef.cell, cell.getContext())}
                            </TableCell>
                          ))}
                        </TableRow>
                      ))
                    ) : (
                      <TableRow>
                        <TableCell colSpan={columns.length} className="h-24 text-center text-muted-foreground">
                          {t("usage:empty")}
                        </TableCell>
                      </TableRow>
                    )}
                  </TableBody>
                </Table>
              </div>
              <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
                <p className="text-sm text-muted-foreground">
                  {t("usage:table.pagination", {
                    shown: table.getRowModel().rows.length,
                    total: filteredCount,
                    page: pageIndex + 1,
                    pages: pageCount,
                  })}
                </p>
                <div className="flex flex-wrap items-center gap-2">
                  <Select
                    value={String(pageSize)}
                    onValueChange={(value) => {
                      const next = Number(value);
                      setPageSize(next);
                      table.setPageSize(next);
                      table.setPageIndex(0);
                    }}
                  >
                    <SelectTrigger className="h-9 w-[7.5rem]">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {[10, 25, 50].map((size) => (
                        <SelectItem key={size} value={String(size)}>
                          {t("usage:table.pageSize", { count: size })}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => table.previousPage()}
                    disabled={!table.getCanPreviousPage()}
                  >
                    <ChevronLeft className="h-4 w-4" />
                    {t("common:previous")}
                  </Button>
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => table.nextPage()}
                    disabled={!table.getCanNextPage()}
                  >
                    {t("common:next")}
                    <ChevronRight className="h-4 w-4" />
                  </Button>
                </div>
              </div>
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
