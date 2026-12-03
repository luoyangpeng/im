import { signAdminRequest, newNonce } from "@/admin-sig";
import { loadSession, type AdminSession } from "@/session";

export interface AdminAPIResult<T = unknown> {
  code: number;
  msg: string;
  data: T;
}

function joinURL(base: string, path: string): string {
  if (!base) return path;
  return `${base.replace(/\/$/, "")}${path.startsWith("/") ? path : `/${path}`}`;
}

/** 带 AdminSig 的管理端请求。 */
export async function adminFetch<T = unknown>(
  method: string,
  path: string,
  opts?: {
    query?: Record<string, string | number | undefined | null>;
    body?: unknown;
    session?: AdminSession;
  },
): Promise<AdminAPIResult<T>> {
  const session = opts?.session ?? loadSession();
  const queryParts: string[] = [];
  if (opts?.query) {
    for (const [k, v] of Object.entries(opts.query)) {
      if (v === undefined || v === null || v === "") continue;
      queryParts.push(`${encodeURIComponent(k)}=${encodeURIComponent(String(v))}`);
    }
  }
  const rawQuery = queryParts.join("&");
  const urlPath = path.startsWith("/") ? path : `/${path}`;
  const fullPath = rawQuery ? `${urlPath}?${rawQuery}` : urlPath;
  const url = joinURL(session.apiBase, fullPath);

  const rawBodyStr = opts?.body === undefined ? "" : JSON.stringify(opts.body);
  const rawBody = new TextEncoder().encode(rawBodyStr);
  const ts = String(Math.floor(Date.now() / 1000));
  const nonce = newNonce();
  const sig = await signAdminRequest(
    session.secret,
    method,
    urlPath,
    rawQuery,
    session.sdkAppID,
    session.adminUser,
    ts,
    nonce,
    rawBody,
  );

  const headers: Record<string, string> = {
    "X-SDK-App-Id": session.sdkAppID,
    "X-Admin-User": session.adminUser,
    "X-Timestamp": ts,
    "X-Nonce": nonce,
    "X-Key-Id": session.keyID || "k_2026_01",
    "X-Admin-Sig": sig,
  };
  if (rawBodyStr) {
    headers["Content-Type"] = "application/json";
  }

  const resp = await fetch(url, {
    method: method.toUpperCase(),
    headers,
    body: rawBodyStr || undefined,
  });
  const json = (await resp.json()) as AdminAPIResult<T>;
  return json;
}

/** 公开健康检查。 */
export async function healthz(apiBase = ""): Promise<unknown> {
  const url = joinURL(apiBase || loadSession().apiBase, "/healthz");
  const resp = await fetch(url);
  return resp.json();
}
