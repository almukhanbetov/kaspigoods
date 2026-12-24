import type { Metadata, Viewport } from "next";
import "./globals.css";
import { SettingsProvider } from "@/components/settings";

export const metadata: Metadata = {
  title: { default: "KASPIGOODS — каталог товаров", template: "%s · KASPIGOODS" },
  description: "Каталог товаров KASPIGOODS: категории, характеристики, продавцы",
};

export const viewport: Viewport = { width: "device-width", initialScale: 1, themeColor: "#0f766e" };

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="ru">
      <body>
        <SettingsProvider>{children}</SettingsProvider>
      </body>
    </html>
  );
}
