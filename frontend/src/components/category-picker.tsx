"use client";

import { useState } from "react";
import type { CategoryNode } from "@/lib/types";
import { CategoryTree } from "./category-tree";
import { Button, ClassBadge, Code, Modal, Notice, useTr } from "./ui";

/** Модальный выбор категории из дерева (с поиском). */
export function CategoryPicker({
  open,
  onClose,
  onPick,
  title,
  leafHint = true,
}: {
  open: boolean;
  onClose: () => void;
  onPick: (n: CategoryNode) => void;
  title?: string;
  leafHint?: boolean;
}) {
  const t = useTr();
  const [sel, setSel] = useState<CategoryNode | null>(null);
  return (
    <Modal
      open={open}
      onClose={onClose}
      title={title ?? t("picker.title")}
      wide
      footer={
        <>
          <Button onClick={onClose}>{t("ui.cancel")}</Button>
          <Button
            variant="primary"
            disabled={!sel}
            onClick={() => {
              if (sel) onPick(sel);
              onClose();
            }}
          >
            {t("picker.pick")}
          </Button>
        </>
      }
    >
      <div className="flex h-[55vh] flex-col gap-2">
        <CategoryTree selected={sel?.id} onSelect={setSel} className="min-h-0 flex-1 rounded border border-slate-200" />
        {sel && (
          <div className="flex flex-wrap items-center gap-2 text-sm">
            {t("picker.picked")}: <b>{sel.name}</b> <Code>{sel.code}</Code> <ClassBadge value={sel.data_class} />
          </div>
        )}
        {leafHint && sel && !sel.is_leaf && (
          <Notice tone="amber">{t("picker.notLeaf")}</Notice>
        )}
      </div>
    </Modal>
  );
}
