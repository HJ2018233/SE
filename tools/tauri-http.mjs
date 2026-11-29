import { spawnSync } from "node:child_process";

const args = process.argv.slice(2);
let apiInput = (process.env.VITE_API_BASE_URL || "").trim();
const passthrough = [];

for (let i = 0; i < args.length; i += 1) {
  const arg = args[i];
  if (arg === "--api") {
    const next = args[i + 1];
    if (!next) {
      console.error("--api 需要提供服务源地址，例如 --api http://192.168.1.10:8080");
      process.exit(1);
    }
    apiInput = next.trim();
    i += 1;
  } else if (arg.startsWith("--api=")) {
    apiInput = arg.slice("--api=".length).trim();
  } else {
    passthrough.push(arg);
  }
}

const endpoint = apiInput || "http://127.0.0.1:8080";
let url;
try {
  url = new URL(endpoint);
} catch {
  console.error(
    "服务地址无效，请提供纯净的 HTTP 或 HTTPS 源地址，例如 http://192.168.1.10:8080。",
  );
  process.exit(1);
}

if (
  (url.protocol !== "http:" && url.protocol !== "https:") ||
  url.username ||
  url.password ||
  url.pathname !== "/" ||
  url.search ||
  url.hash
) {
  console.error(
    "服务地址应为纯净的 HTTP 或 HTTPS 源地址，例如 http://192.168.1.10:8080。",
  );
  process.exit(1);
}

const configFlag = ["--config", "src-tauri/tauri.http.conf.json"];
let tauriArgs;
if (passthrough[0] === "android" || passthrough[0] === "ios") {
  const platform = passthrough[0];
  const rest =
    passthrough[1] === "build" ? passthrough.slice(2) : passthrough.slice(1);
  tauriArgs = [platform, "build", ...configFlag, ...rest];
} else if (passthrough[0] === "build") {
  tauriArgs = ["build", ...configFlag, ...passthrough.slice(1)];
} else {
  tauriArgs = ["build", ...configFlag, ...passthrough];
}

const npm = process.platform === "win32" ? "npm.cmd" : "npm";
const child = spawnSync(npm, ["run", "tauri", "--", ...tauriArgs], {
  stdio: "inherit",
  shell: process.platform === "win32",
  env: {
    ...process.env,
    HOTEL_ALLOW_HTTP: "1",
    VITE_API_BASE_URL: url.origin,
  },
});
if (child.error) console.error(child.error.message);
process.exit(child.status ?? 1);
