/** AdminSig 规范化签名（与服务端 internal/admin/sign.go 对齐）。 */

function toHex(buf: ArrayBuffer): string {
  return [...new Uint8Array(buf)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

async function sha256Hex(data: Uint8Array): Promise<string> {
  // 复制到独立 ArrayBuffer，避免 TS DOM 对 Uint8Array/ArrayBufferLike 的过严约束。
  const copy = new Uint8Array(data.byteLength);
  copy.set(data);
  const digest = await crypto.subtle.digest("SHA-256", copy);
  return toHex(digest);
}

function canonicalQuery(rawQuery: string): string {
  if (!rawQuery) return "";
  const params = new URLSearchParams(rawQuery);
  const keys = [...new Set([...params.keys()])].sort();
  const parts: string[] = [];
  for (const key of keys) {
    const values = params.getAll(key).sort();
    for (const value of values) {
      parts.push(`${encodeURIComponent(key)}=${encodeURIComponent(value)}`);
    }
  }
  return parts.join("&");
}

/** 计算 X-Admin-Sig = hex(HMAC-SHA256(secret, canonical_string))。 */
export async function signAdminRequest(
  secret: string,
  method: string,
  path: string,
  rawQuery: string,
  sdkAppID: string,
  adminUser: string,
  timestamp: string,
  nonce: string,
  rawBody: Uint8Array,
): Promise<string> {
  const bodyHash = await sha256Hex(rawBody);
  const canonical = [
    method.toUpperCase(),
    path,
    canonicalQuery(rawQuery),
    sdkAppID,
    adminUser,
    timestamp,
    nonce,
    bodyHash,
  ].join("\n");

  const key = await crypto.subtle.importKey(
    "raw",
    new TextEncoder().encode(secret),
    { name: "HMAC", hash: "SHA-256" },
    false,
    ["sign"],
  );
  const sig = await crypto.subtle.sign("HMAC", key, new TextEncoder().encode(canonical));
  return toHex(sig);
}

/** 生成 UUID v4 风格 Nonce。 */
export function newNonce(): string {
  if (typeof crypto.randomUUID === "function") {
    return crypto.randomUUID();
  }
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = (bytes[6] & 0x0f) | 0x40;
  bytes[8] = (bytes[8] & 0x3f) | 0x80;
  const hex = toHex(bytes.buffer);
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}
