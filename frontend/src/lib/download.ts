import { api } from "./api";

export function saveBlob(data: Blob | string, name: string, type = "text/csv;charset=utf-8") {
  const url = URL.createObjectURL(typeof data === "string" ? new Blob([data], { type }) : data);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
}

/** Скачивание через axios: ошибку (истёкшая сессия, нет права) можно показать на странице. */
export async function downloadFile(path: string, name: string) {
  const r = await api.get<Blob>(path, { responseType: "blob" });
  saveBlob(r.data, name);
}
