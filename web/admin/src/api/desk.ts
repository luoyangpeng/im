/**
 * Desk 客服 API 层（/v1/desk/*，响应信封 {code,msg,body}）。
 * 与 /v1/admin/* 共用 AdminSig 签名，仅解封字段不同。
 */
import { signAdminRequest, newNonce } from "@/admin-sig";
import { loadSession, type AdminSession } from "@/session";

/** DeskAPIResult 为 Desk 接口统一信封。 */
export interface DeskAPIResult<T = unknown> {
  code: number;
  msg: string;
  body: T;
}

function joinURL(base: string, path: string): string {
  if (!base) return path;
  return `${base.replace(/\/$/, "")}${path.startsWith("/") ? path : `/${path}`}`;
}

/** deskFetch 带 AdminSig 的 Desk 请求。 */
export async function deskFetch<T = unknown>(
  method: string,
  path: string,
  opts?: {
    query?: Record<string, string | number | undefined | null>;
    body?: unknown;
    session?: AdminSession;
  },
): Promise<DeskAPIResult<T>> {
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
  return (await resp.json()) as DeskAPIResult<T>;
}

/* ---------------- 会话 ---------------- */

/** DeskSession 为客服会话视图。 */
export interface DeskSession {
  session_id: string;
  user_id: string;
  channel: string;
  skill_group_id: string;
  state: string;
  bot_id?: string;
  agent_id?: string;
  im_peer_id: string;
  queue_pos?: number;
  queue_joined_at?: string;
  assigned_at?: string;
  closed_at?: string;
  rate_score?: number;
  rate_comment?: string;
  created_at: string;
  updated_at: string;
}

/** listDeskSessions 会话列表（user_id/agent_id/state 过滤）。 */
export function listDeskSessions(filter: { user_id?: string; agent_id?: string; state?: string }, limit = 100) {
  return deskFetch<{ sessions: DeskSession[] }>("GET", "/v1/desk/sessions", {
    query: {
      user_id: filter.user_id || undefined,
      agent_id: filter.agent_id || undefined,
      state: filter.state || undefined,
      limit,
    },
  });
}

/* ---------------- 机器人 / 知识库 ---------------- */

/** DeskBotFAQ 为机器人 FAQ 条目。 */
export interface DeskBotFAQ {
  keywords: string[];
  answer: string;
}

/** DeskBot 为机器人配置。 */
export interface DeskBot {
  bot_id: string;
  name: string;
  welcome: string;
  faq: DeskBotFAQ[];
  transfer_rules?: unknown;
  prompt_version?: string;
  llm_quota_daily?: number;
  enabled: boolean;
  updated_at: string;
}

/** listDeskBots 机器人列表（bot_id 可选精确查询）。 */
export function listDeskBots(botID?: string) {
  return deskFetch<{ bots: DeskBot[] }>("GET", "/v1/desk/bots", {
    query: { bot_id: botID || undefined },
  });
}

/** upsertDeskBot 创建/更新机器人。 */
export function upsertDeskBot(bot: Partial<DeskBot> & { bot_id: string }) {
  return deskFetch("POST", "/v1/desk/bots", { body: bot });
}

/** DeskKnowledgeDoc 为知识库文档。 */
export interface DeskKnowledgeDoc {
  doc_id: string;
  bot_id: string;
  title: string;
  keywords: string[];
  content: string;
  source: string;
  status: string;
  updated_at: string;
}

/** listDeskKnowledge 知识库文档列表。 */
export function listDeskKnowledge(botID: string) {
  return deskFetch<{ docs: DeskKnowledgeDoc[] }>("GET", "/v1/desk/knowledge", {
    query: { bot_id: botID },
  });
}

/** upsertDeskKnowledge 创建/更新知识库文档。 */
export function upsertDeskKnowledge(doc: { bot_id: string; title: string; keywords: string[]; content: string }) {
  return deskFetch("POST", "/v1/desk/knowledge", { body: doc });
}
