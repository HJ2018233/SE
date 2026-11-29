import type {
  Conditions,
  DemoData,
  Hotel,
  HotelPhoto,
  Incident,
  Night,
  Order,
  Role,
  Room,
  statistics,
} from "./model";

export const prototype = import.meta.env.MODE === "prototype";
export const allowHttp = import.meta.env.VITE_ALLOW_HTTP === "1";
export const defaultApiBase = (
  import.meta.env.VITE_API_BASE_URL || ""
).replace(/\/$/, "");
const apiBaseKey = "hotel-api-base-v1";
const tokenKey = "hotel-session-v2";

export function parseApiBase(
  input: string,
  httpAllowed = allowHttp,
): { ok: true; value: string } | { ok: false; message: string } {
  const trimmed = input.trim();
  if (!trimmed) return { ok: true, value: "" };
  let parsed: URL;
  try {
    parsed = new URL(trimmed);
  } catch {
    return {
      ok: false,
      message: httpAllowed
        ? "请输入有效的服务源地址，例如 http://192.168.1.10:8080 或 https://hotel.example.edu。"
        : "请输入有效的 HTTPS 服务源地址，例如 https://hotel.example.edu。",
    };
  }
  const protocolOk = httpAllowed
    ? parsed.protocol === "https:" || parsed.protocol === "http:"
    : parsed.protocol === "https:";
  if (
    !protocolOk ||
    parsed.username ||
    parsed.password ||
    parsed.pathname !== "/" ||
    parsed.search ||
    parsed.hash
  ) {
    return {
      ok: false,
      message: httpAllowed
        ? "服务地址应为纯净的 HTTP 或 HTTPS 源地址（不含路径、参数或认证信息）。"
        : "服务地址应为纯净的 HTTPS 源地址（不含路径、参数或认证信息）。",
    };
  }
  return { ok: true, value: parsed.origin };
}

export function getApiBase(): string {
  if (!prototype && allowHttp) {
    try {
      const saved = localStorage.getItem(apiBaseKey);
      if (saved) {
        const parsed = parseApiBase(saved, true);
        if (parsed.ok && parsed.value) return parsed.value;
      }
    } catch {
      /* Ignore storage access errors in restricted WebViews. */
    }
  }
  return defaultApiBase;
}

export function setApiBase(
  input: string,
): { ok: true; value: string } | { ok: false; message: string } {
  const parsed = parseApiBase(input, allowHttp);
  if (!parsed.ok) return parsed;
  try {
    if (parsed.value) localStorage.setItem(apiBaseKey, parsed.value);
    else localStorage.removeItem(apiBaseKey);
  } catch {
    return { ok: false, message: "当前环境无法保存服务地址。" };
  }
  return { ok: true, value: getApiBase() };
}

export function isInsecureHttpBase(url = getApiBase()): boolean {
  return url.startsWith("http://");
}

export function resolveAssetUrl(url?: string): string {
  if (!url) return "";
  const base = getApiBase();
  if (url.startsWith("/api/") && base) return `${base}${url}`;
  return url;
}

export type Identity = {
  id: string;
  username: string;
  label: string;
  role: Role;
  hotel: string;
  enabled: boolean;
};
export type Credentials = {
  username: string;
  password: string;
  label?: string;
  hotel?: string;
};
type Stay = Pick<Conditions, "start" | "end" | "people" | "rooms"> & {
  room: string;
};
export type BookingInput = Stay & {
  name: string;
  phone: string;
  version?: number;
  nights: Night[];
};
export type Command = {
  action: string;
  id?: string;
  key?: string;
  hotel?: string;
  room?: string;
  note?: string;
  mode?: string;
  enabled?: boolean;
  booking?: BookingInput;
  calendar?: {
    date: string;
    total: number;
    price: number;
    stopped: boolean;
    version: number;
  }[];
  property?: Partial<Omit<Hotel, "offset">>;
  roomType?: Partial<Omit<Room, "price">>;
  incident?: Partial<Incident>;
  user?: Credentials;
  photoOrder?: string[];
  photoUrl?: string;
};
export type CommandResult = {
  id?: string;
  order?: Order;
  name?: string;
  phone?: string;
  photo?: HotelPhoto;
  problem?: { code: string; message: string; nights?: Night[] };
};
type State = DemoData & { account: Identity | null };
export type Quote = {
  room: string;
  hotel: string;
  total: number;
  available: number;
  nights: Night[];
};
export type Stats = ReturnType<typeof statistics> & {
  at: string;
  start: string;
  end: string;
  room: string;
};

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    public nights?: Night[],
    public order?: string,
    public date?: string,
  ) {
    super(message);
  }
}

export function getToken() {
  return sessionStorage.getItem(tokenKey) || "";
}

export function setToken(token: string) {
  if (token) sessionStorage.setItem(tokenKey, token);
  else sessionStorage.removeItem(tokenKey);
}

async function request<T>(
  path: string,
  payload?: unknown,
  token = getToken(),
): Promise<T> {
  const headers = new Headers({ Accept: "application/json" });
  if (token) headers.set("Authorization", `Bearer ${token}`);
  if (payload !== undefined) headers.set("Content-Type", "application/json");
  const response = await fetch(`${getApiBase()}/api${path}`, {
    method: payload === undefined ? "GET" : "POST",
    headers,
    body: payload === undefined ? undefined : JSON.stringify(payload),
    cache: "no-store",
    signal: AbortSignal.timeout(20000),
  });
  if (!response.headers.get("content-type")?.includes("application/json")) {
    throw new ApiError(
      response.status,
      "transport",
      "无法读取服务器响应，请检查服务地址",
    );
  }
  const data = await response.json();
  if (!response.ok) {
    throw new ApiError(
      response.status,
      data.code,
      data.message,
      data.nights,
      data.order,
      data.date,
    );
  }
  return data as T;
}

export function errorMessage(error: unknown) {
  return error instanceof ApiError
    ? error.message
    : "暂时无法连接服务器，请稍后查回结果";
}

function query(path: string, fields: Record<string, string | number>) {
  return (
    path +
    "?" +
    new URLSearchParams(
      Object.entries(fields)
        .filter(([, value]) => value !== "")
        .map(([key, value]) => [key, String(value)]),
    ).toString()
  );
}

export function bookingInput(
  conditions: Conditions,
  room: string,
  name: string,
  phone: string,
  nights: Night[],
): BookingInput {
  return {
    room,
    start: conditions.start,
    end: conditions.end,
    people: conditions.people,
    rooms: conditions.rooms,
    name: name.trim(),
    phone,
    nights,
  };
}

export const api = {
  state: (token?: string) => request<State>("/state", undefined, token),
  login: (credentials: Credentials, register: boolean) =>
    request<{ account: Identity; token: string }>(
      register ? "/register" : "/login",
      credentials,
      "",
    ),
  logout: (token: string) => request("/logout", {}, token),
  command: (command: Command) => request<CommandResult>("/commands", command),
  order: (id: string) => request<Order>("/orders/" + encodeURIComponent(id)),
  orders: (filters: Record<string, string | number>) =>
    request<Order[]>(query("/orders", filters)),
  operation: (key: string) =>
    request<CommandResult>("/operations/" + encodeURIComponent(key)),
  quote: (hotel: string, stay: Stay, order = "") =>
    request<Quote>(query("/quote", { hotel, ...stay, order })),
  search: (conditions: Conditions, room = "", offset = 0) =>
    request<Quote[]>(
      query("/search", {
        city: conditions.city,
        start: conditions.start,
        end: conditions.end,
        people: conditions.people,
        rooms: conditions.rooms,
        room,
        min: conditions.min ? Math.round(Number(conditions.min) * 100) : "",
        max: conditions.max ? Math.round(Number(conditions.max) * 100) : "",
        limit: 100,
        offset,
      }),
    ),
  stats: (start: string, end: string, room: string) =>
    request<Stats>(query("/stats", { start, end, room })),
  incidentPreview: (
    hotel: string,
    room: string,
    start: string,
    end: string,
  ) =>
    request<{ count: number }>(
      query("/incidents/preview", { hotel, room, start, end }),
    ),
  uploadPhoto: async (
    hotel: string,
    file: Blob,
    filename: string,
    caption = "",
  ): Promise<HotelPhoto> => {
    const form = new FormData();
    form.set("hotel", hotel);
    form.set("caption", caption);
    form.set("file", file, filename);
    const headers = new Headers({ Accept: "application/json" });
    const token = getToken();
    if (token) headers.set("Authorization", `Bearer ${token}`);
    const response = await fetch(`${getApiBase()}/api/photos`, {
      method: "POST",
      headers,
      body: form,
      cache: "no-store",
      signal: AbortSignal.timeout(30000),
    });
    if (!response.headers.get("content-type")?.includes("application/json")) {
      throw new ApiError(
        response.status,
        "transport",
        "无法读取服务器响应，请检查服务地址",
      );
    }
    const data = await response.json();
    if (!response.ok) {
      throw new ApiError(
        response.status,
        data.code,
        data.message,
        data.nights,
        data.order,
        data.date,
      );
    }
    return data as HotelPhoto;
  },
};

export function operationKey() {
  return crypto.randomUUID();
}
