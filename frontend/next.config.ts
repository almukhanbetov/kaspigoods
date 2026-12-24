import type { NextConfig } from "next";

// Backend Go/Gin (cmd/api). Браузер обращается к тому же origin (/api/v1/...), Next.js проксирует запросы,
// поэтому CORS не нужен, а адрес backend задаётся только на сервере.
// Next.js фиксирует rewrites при сборке: в Docker-образе BACKEND_URL передаётся как build-arg
// (по умолчанию http://api:8088 — имя сервиса во внутренней сети docker-compose.prod.yml).
const backend = process.env.BACKEND_URL ?? "http://127.0.0.1:18088";

const config: NextConfig = {
  reactStrictMode: true,
  poweredByHeader: false,
  // Самодостаточный server.js для Docker-образа: frontend/Dockerfile задаёт NEXT_OUTPUT=standalone.
  // Локальные `next dev` / `next start` работают как раньше.
  output: process.env.NEXT_OUTPUT === "standalone" ? "standalone" : undefined,
  async rewrites() {
    return [
      { source: "/api/v1/:path*", destination: `${backend}/api/v1/:path*` },
      { source: "/health/:path*", destination: `${backend}/health/:path*` },
      { source: "/health", destination: `${backend}/health` },
    ];
  },
};

export default config;
