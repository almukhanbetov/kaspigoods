// Подписи статусов и форматирование.

export const dataTypeLabels: Record<string, string> = {
  string: "Текст",
  integer: "Целое число",
  decimal: "Дробное число",
  boolean: "Да / нет",
  enum: "Список (одно значение)",
  multi_enum: "Список (несколько значений)",
  date: "Дата",
  range: "Диапазон",
};

export const dataClassLabels: Record<string, string> = {
  real: "Подтверждено",
  confirmed: "Подтверждено",
  license_pending: "Подтверждено, лицензия не проверена",
  unconfirmed: "Не подтверждено",
  imported: "Импортировано, не подтверждено",
  demo: "Демо",
  system: "Служебная",
  deprecated: "Устарело",
};

export const statusLabels: Record<string, string> = {
  draft: "Черновик",
  pending_review: "На проверке",
  published: "Опубликован",
  archived: "В архиве",
  blocked: "Заблокирован",
  proposed: "Предложено",
  confirmed: "Подтверждено",
  rejected: "Отклонено",
  deprecated: "Устарело",
  unplaced: "Не размещена",
  succeeded: "Успешно",
  partially_succeeded: "Частично",
  failed: "Ошибка",
  running: "Выполняется",
  queued: "В очереди",
  cancelled: "Отменено",
  paused: "Пауза",
  active: "Активен",
  inactive: "Неактивен",
  unreviewed: "Не проверено",
  approved: "Проверено",
  matched: "Сопоставлен",
  pending: "Ожидает",
  out_of_stock: "Нет в наличии",
  suspended: "Приостановлен",
  closed: "Закрыт",
};

export const methodLabels: Record<string, string> = {
  source: "из источника",
  manual: "вручную",
  machine: "машинный",
};

export const optionsPolicyLabels: Record<string, string> = {
  none: "—",
  closed: "Закрытый список",
  recommended: "Рекомендуемый список",
  open: "Открытый список",
};

export function label(map: Record<string, string>, v: string | null | undefined): string {
  if (!v) return "—";
  return map[v] ?? v;
}

export function fmtDate(v: string | null | undefined): string {
  if (!v) return "—";
  const d = new Date(v);
  if (Number.isNaN(d.getTime())) return v;
  return d.toLocaleString("ru-RU", { dateStyle: "short", timeStyle: "short" });
}

export function fmtNum(v: number | null | undefined): string {
  if (v === null || v === undefined) return "—";
  return v.toLocaleString("ru-RU");
}

export function fmtMoney(v: number | null | undefined, cur = "KZT"): string {
  if (v === null || v === undefined) return "—";
  return `${v.toLocaleString("ru-RU", { maximumFractionDigits: 2 })} ${cur === "KZT" ? "₸" : cur}`;
}

export function names(translations: { locale: string; name: string }[] | undefined): Record<string, string> {
  const out: Record<string, string> = { ru: "", kk: "", en: "" };
  for (const t of translations ?? []) out[t.locale] = t.name;
  return out;
}
