"use client";

import { ProductEditor } from "@/components/product-editor";
import { useCrumbs } from "@/components/shell";
import { PageHeader } from "@/components/ui";

export default function NewProductPage() {
  useCrumbs([{ label: "Новый товар" }]);
  return (
    <div>
      <PageHeader
        title="Новый товар"
        sub="Выберите основную категорию — форма характеристик сформируется по её действующему набору характеристик"
      />
      <ProductEditor />
    </div>
  );
}
