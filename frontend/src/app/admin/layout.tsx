import type { Metadata } from "next";
import { AdminGate } from "@/components/admin-gate";

export const metadata: Metadata = {
  title: { default: "Управление каталогом", template: "%s · Управление · KASPIGOODS" },
  robots: { index: false, follow: false },
};

export default function AdminLayout({ children }: { children: React.ReactNode }) {
  return <AdminGate>{children}</AdminGate>;
}
