import type { NextConfig } from "next";

// Backend Go/Gin (cmd/api). Браузер обращается к тому же origin (/api/v1/...), Next.js проксирует запросы,
// поэтому CORS не нужен, а адрес backend задаётся только на сервере.
const backend = process.env.BACKEND_URL ?? "http://127.0.0.1:18088";

const config: NextConfig = {
  reactStrictMode: true,
  poweredByHeader: false,
  async rewrites() {
    return [
      { source: "/api/v1/:path*", destination: `${backend}/api/v1/:path*` },
      { source: "/health/:path*", destination: `${backend}/health/:path*` },
      { source: "/health", destination: `${backend}/health` },
    ];
  },
};

export default config;
