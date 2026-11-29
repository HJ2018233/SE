import { spawnSync } from "node:child_process";

const allowHttp = /^(1|true)$/i.test(
  (process.env.HOTEL_ALLOW_HTTP || "").trim(),
);
const rawEndpoint = (process.env.VITE_API_BASE_URL || "").trim();
const endpoint =
  rawEndpoint || (allowHttp ? "http://127.0.0.1:8080" : "");

if (!rawEndpoint && allowHttp) {
  console.log(
    "已启用 HOTEL_ALLOW_HTTP=1 且未设置 VITE_API_BASE_URL，默认使用 http://127.0.0.1:8080。",
  );
}

let url;
try {
  url = new URL(endpoint);
} catch {
  console.error(
    allowHttp
      ? "请将 VITE_API_BASE_URL 设置为有效的 HTTP 或 HTTPS 源地址，例如 http://192.168.1.10:8080。"
      : "请将 VITE_API_BASE_URL 设置为酒店服务的 HTTPS 源地址（本地或局域网免证书联调可使用 npm run tauri:build:http 或设置 HOTEL_ALLOW_HTTP=1）。",
  );
  process.exit(1);
}

const protocolAllowed = allowHttp
  ? url.protocol === "https:" || url.protocol === "http:"
  : url.protocol === "https:";

if (
  !protocolAllowed ||
  url.username ||
  url.password ||
  url.pathname !== "/" ||
  url.search ||
  url.hash
) {
  console.error(
    allowHttp
      ? "VITE_API_BASE_URL 应为纯净的 HTTP 或 HTTPS 源地址，例如 http://192.168.1.10:8080 或 https://hotel.example.edu。"
      : "VITE_API_BASE_URL 应为 HTTPS 源地址，例如 https://hotel.example.edu（若需局域网 HTTP 联调，请改用 npm run tauri:build:http 或设置 HOTEL_ALLOW_HTTP=1）。",
  );
  process.exit(1);
}

const npm = process.platform === "win32" ? "npm.cmd" : "npm";
const build = spawnSync(npm, ["run", "build"], {
  stdio: "inherit",
  shell: process.platform === "win32",
  env: {
    ...process.env,
    VITE_API_BASE_URL: url.origin,
    ...(allowHttp ? { VITE_ALLOW_HTTP: "1" } : {}),
  },
});
if (build.error) console.error(build.error.message);
process.exit(build.status ?? 1);
