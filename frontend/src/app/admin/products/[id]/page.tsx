"use client";

import { useParams } from "next/navigation";
import { useEffect, useState } from "react";
import { ProductEditor } from "@/components/product-editor";
import { useSettings } from "@/components/settings";
import { useCrumbs } from "@/components/shell";
import { Code, ErrorBox, Notice, PageHeader, Spinner } from "@/components/ui";
import { api } from "@/lib/api";
import { useLoad } from "@/lib/hooks";
import type { ProductCard } from "@/lib/types";

export default function ProductPage() {
  const { id } = useParams<{ id: string }>();
  const { lang } = useSettings();
  const card = useLoad(() => api.get<ProductCard>(`/admin/products/${id}`).then((r) => r.data), [id, lang]);
  const [flash, setFlash] = useState<{ created: boolean; valuesError?: string }>();
  useEffect(() => {
    const p = new URLSearchParams(window.location.search);
    if (p.get("saved") === "created") setFlash({ created: true, valuesError: p.get("values_error") ?? undefined });
    if (p.has("saved")) window.history.replaceState(null, "", `/admin/products/${id}`);
  }, [id]);
  useCrumbs(card.data ? [{ label: card.data.name ?? card.data.slug }] : [{ label: `Товар ${id}` }]);

  if (card.error) return <ErrorBox error={card.error} onRetry={card.reload} />;
  if (!card.data) return <Spinner />;
  const c = card.data;
  return (
    <div>
      <PageHeader
        title={c.name ?? c.slug}
        sub={
          <span>
            ID {c.id} · <Code>{c.sku ?? c.slug}</Code> · {c.primary_category.path}
          </span>
        }
      />
      {flash?.created && (
        <div className="mb-3">
          <Notice tone="green">Товар создан и сохранён в PostgreSQL (статус «Черновик»), карточка открыта повторно из базы.</Notice>
        </div>
      )}
      {flash?.valuesError && <ErrorBox error={`Характеристики не сохранены: ${flash.valuesError}`} />}
      <ProductEditor card={c} onSaved={card.reload} />
    </div>
  );
}
