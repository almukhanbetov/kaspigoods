"use client";

import { RefList } from "@/components/ref-list";
import { Code, DemoBadge, StatusBadge, Td } from "@/components/ui";
import type { Seller } from "@/lib/types";

export default function SellersPage() {
  return (
    <RefList<Seller>
      title="Продавцы"
      sub="Продавцы, их товары (сопоставленные с карточками каталога), активные предложения и склады"
      endpoint="/sellers"
      placeholder="Название или код продавца…"
      head={["Продавец", "Код", "БИН", "Статус", "Товаров продавца", "Сопоставлено", "Активных предложений", "Складов", "Источник"]}
      row={(s) => (
        <tr key={s.id}>
          <Td className="font-medium">
            {s.name} <DemoBadge demo={s.is_demo} />
            {s.legal_name && <div className="text-xs text-slate-500">{s.legal_name}</div>}
          </Td>
          <Td>
            <Code>{s.code}</Code>
          </Td>
          <Td className="font-mono text-xs">{s.bin ?? "—"}</Td>
          <Td>
            <StatusBadge value={s.status} />
          </Td>
          <Td className="tabular-nums">{s.seller_products}</Td>
          <Td className="tabular-nums">{s.matched_products}</Td>
          <Td className="tabular-nums">{s.active_offers}</Td>
          <Td className="tabular-nums">{s.warehouses}</Td>
          <Td>
            <Code>{s.source}</Code>
          </Td>
        </tr>
      )}
    />
  );
}
