"use client";

import { useState } from "react";
import { api, type Page } from "@/lib/api";
import { useDebounced, useLoad } from "@/lib/hooks";
import { useSettings } from "./settings";
import { Card, ErrorBox, PageHeader, Pagination, SearchInput, Spinner, Table } from "./ui";

/** Страница справочника: поиск, таблица, пагинация (данные из GET endpoint с q/limit/offset). */
export function RefList<T>({
  title,
  sub,
  endpoint,
  head,
  row,
  placeholder,
}: {
  title: string;
  sub?: string;
  endpoint: string;
  head: string[];
  row: (x: T) => React.ReactNode;
  placeholder?: string;
}) {
  const { lang } = useSettings();
  const [q, setQ] = useState("");
  const dq = useDebounced(q, 300);
  const [offset, setOffset] = useState(0);
  const limit = 50;
  const list = useLoad(() => api.get<Page<T>>(endpoint, { params: { q: dq, limit, offset } }).then((r) => r.data), [endpoint, dq, offset, lang]);
  return (
    <div>
      <PageHeader title={title} sub={sub} />
      <Card>
        <div className="border-b border-slate-100 p-3">
          <SearchInput
            value={q}
            onChange={(v) => {
              setQ(v);
              setOffset(0);
            }}
            placeholder={placeholder}
            className="max-w-md"
          />
        </div>
        <ErrorBox error={list.error} onRetry={list.reload} />
        {list.loading && !list.data && <Spinner />}
        {list.data && (
          <>
            <Table head={head} empty={list.data.items.length === 0}>
              {list.data.items.map(row)}
            </Table>
            <Pagination total={list.data.total} limit={limit} offset={offset} onChange={setOffset} />
          </>
        )}
      </Card>
    </div>
  );
}
