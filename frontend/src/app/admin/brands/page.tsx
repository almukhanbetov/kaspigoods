"use client";

import Link from "next/link";
import { RefList } from "@/components/ref-list";
import { Code, DemoBadge, StatusBadge, Td } from "@/components/ui";
import type { Brand } from "@/lib/types";

export default function BrandsPage() {
  return (
    <RefList<Brand>
      title="Бренды"
      sub="Бренды товаров; количество товаров и подтверждённых категорий бренда"
      endpoint="/brands"
      placeholder="Название или slug бренда…"
      head={["Бренд", "Slug", "Производитель", "Страна", "Товаров", "Категорий", "Статус", "Источник"]}
      row={(b) => (
        <tr key={b.id}>
          <Td className="font-medium">
            {b.name} <DemoBadge demo={b.is_demo} />
            {b.display_name && <div className="text-xs text-slate-500">{b.display_name}</div>}
          </Td>
          <Td>
            <Code>{b.slug}</Code>
          </Td>
          <Td>{b.manufacturer ?? "—"}</Td>
          <Td>{b.country_code ?? "—"}</Td>
          <Td className="tabular-nums">
            {b.products > 0 ? (
              <Link className="text-sky-700 hover:underline" href={`/admin/products?brand=${b.id}`}>
                {b.products}
              </Link>
            ) : (
              0
            )}
          </Td>
          <Td className="tabular-nums">{b.categories}</Td>
          <Td>
            <StatusBadge value={b.is_active ? "active" : "inactive"} />
          </Td>
          <Td>
            <Code>{b.source}</Code>
          </Td>
        </tr>
      )}
    />
  );
}
