/**
 * 管理端 API 层（/v1/admin/*，响应信封 {code,msg,data}）。
 * 统一在此声明接口返回类型与请求封装，页面不直接拼路径。
 */
import { adminFetch } from "./client";

/** ListResult 为游标分页列表的统一信封 data 形态。 */
export interface ListResult<T> {
  has_more: boolean;
  next_cursor?: string;
  /** items 仅作泛型占位（各接口实际以具名字段返回列表，如 logs/routes），运行时未必存在 */
  items?: T[];
}

/* ---------------- 账号 ---------------- */

/** AccountItem 为账号列表条目。 */
export interface AccountItem {
  sdk_app_id: string;
  user_id: string;
  status: string;
  created_at: string;
  updated_at: string;
}

/** listAccounts 账号列表（q 子串搜索，游标分页）。 */
export async function listAccounts(q: string, cursor: string, limit: number) {
  const res = await adminFetch<ListResult<AccountItem> & { accounts: AccountItem[] }>(
    "GET",
    "/v1/admin/accounts",
    { query: { q: q || undefined, cursor: cursor || undefined, limit } },
  );
  return res;
}

/** getAccount 查询单个账号。 */
export function getAccount(userID: string) {
  return adminFetch<AccountItem>("GET", `/v1/admin/accounts/${encodeURIComponent(userID)}`);
}

/** importAccounts 批量导入账号。 */
export function importAccounts(userIDs: string[]) {
  return adminFetch("POST", "/v1/admin/accounts/import", { body: { user_ids: userIDs } });
}

/** invalidateAccount 失效账号登录态；disable 为 true 时同时封禁。 */
export function invalidateAccount(userID: string, disable: boolean) {
  return adminFetch("POST", "/v1/admin/accounts/invalidate", { body: { user_id: userID, disable } });
}

/** updateProfile 管理员代改资料。 */
export function updateProfile(userID: string, nick: string, faceURL: string) {
  return adminFetch("PUT", `/v1/admin/profiles/${encodeURIComponent(userID)}`, {
    body: { nick, face_url: faceURL },
  });
}

/** getPresence 批量查询在线状态。 */
export async function getPresence(userIDs: string[]) {
  if (!userIDs.length) return new Map<string, boolean>();
  const res = await adminFetch<{ online: Record<string, boolean> }>("GET", "/v1/admin/presence", {
    query: { user_ids: userIDs.join(",") },
  });
  const map = new Map<string, boolean>();
  if (res.code === 0 && res.data?.online) {
    for (const [k, v] of Object.entries(res.data.online)) map.set(k, !!v);
  }
  return map;
}

/* ---------------- 用户标签 / 设备 ---------------- */

/** getUserTags 查询用户标签。 */
export function getUserTags(userID: string) {
  return adminFetch<{ user_id: string; tags: string[] }>(
    "GET",
    `/v1/admin/users/${encodeURIComponent(userID)}/tags`,
  );
}

/** setUserTags 覆盖式更新用户标签。 */
export function setUserTags(userID: string, tags: string[]) {
  return adminFetch("PUT", `/v1/admin/users/${encodeURIComponent(userID)}/tags`, {
    body: { op: "replace", tags },
  });
}

/** PushDevice 为推送设备条目。 */
export interface PushDevice {
  device_id: string;
  vendor?: string;
  platform?: string;
  token?: string;
  updated_at?: string;
}

/** listPushDevices 查询用户推送设备。 */
export function listPushDevices(userID: string) {
  return adminFetch<{ devices: PushDevice[] }>("GET", "/v1/admin/push/devices", {
    query: { user_id: userID },
  });
}

/** unbindPushDevice 解绑推送设备。 */
export function unbindPushDevice(userID: string, deviceID: string) {
  return adminFetch("DELETE", `/v1/admin/push/devices/${encodeURIComponent(deviceID)}`, {
    query: { user_id: userID },
  });
}

/* ---------------- 消息 ---------------- */

/** MessageItem 为历史消息条目。 */
export interface MessageItem {
  msg_id: string;
  from_id: string;
  msg_seq?: number;
  msg_type?: number;
  type?: number;
  status?: string;
  content?: Record<string, unknown>;
  created_at?: string;
}

/** listC2CMessages 拉取单聊历史。 */
export function listC2CMessages(fromID: string, toID: string, startSeq: number, limit: number) {
  return adminFetch<{ messages: MessageItem[] }>("GET", "/v1/admin/messages/c2c", {
    query: { from_id: fromID, to_id: toID, start_seq: startSeq, limit },
  });
}

/** listGroupMessages 拉取群聊历史。 */
export function listGroupMessages(groupID: string, startSeq: number, limit: number) {
  return adminFetch<{ messages: MessageItem[] }>(
    "GET",
    `/v1/admin/messages/group/${encodeURIComponent(groupID)}`,
    { query: { start_seq: startSeq, limit } },
  );
}

/** sendC2CMessage 管理员代发单聊消息（type=1 文本）。 */
export function sendC2CMessage(from: string, to: string, text: string) {
  return adminFetch<{ msg_id: string }>("POST", "/v1/admin/messages/c2c", {
    body: { from, to, type: 1, content: { text } },
  });
}

/** sendBatchMessage 管理员批量代发单聊消息。 */
export function sendBatchMessage(from: string, toList: string[], text: string) {
  return adminFetch("POST", "/v1/admin/messages/batch", {
    body: { from, to_list: toList, type: 1, content: { text } },
  });
}

/** sendGroupMessage 管理员代发群消息。 */
export function sendGroupMessage(from: string, groupID: string, text: string) {
  return adminFetch<{ msg_id: string }>("POST", "/v1/admin/messages/group", {
    body: { from, group_id: groupID, type: 1, content: { text } },
  });
}

/** revokeMessage 强制撤回消息。 */
export function revokeMessage(msgID: string, chatType?: string) {
  const body: Record<string, string> = { msg_id: msgID };
  if (chatType) body.chat_type = chatType;
  return adminFetch("POST", "/v1/admin/messages/revoke", { body });
}

/* ---------------- 群组 ---------------- */

/** GroupItem 为群列表条目。 */
export interface GroupItem {
  group_id: string;
  name: string;
  type?: string;
  owner_id: string;
  member_count?: number;
  max_member_count?: number;
  msg_seq?: number;
  notification?: string;
  status?: string;
  mute_all?: boolean;
  created_at?: string;
}

/** listGroups 群列表（q 前缀搜索，游标分页）。 */
export function listGroups(q: string, status: string, cursor: string, limit: number) {
  return adminFetch<ListResult<GroupItem> & { groups: GroupItem[] }>("GET", "/v1/admin/groups", {
    query: { q: q || undefined, status: status || undefined, cursor: cursor || undefined, limit },
  });
}

/** getGroup 群详情。 */
export function getGroup(groupID: string) {
  return adminFetch<GroupItem>("GET", `/v1/admin/groups/${encodeURIComponent(groupID)}`);
}

/** GroupMember 为群成员条目。 */
export interface GroupMember {
  user_id: string;
  role: string;
  mute_until?: number;
  join_time?: string;
}

/** listGroupMembers 群成员列表。 */
export function listGroupMembers(groupID: string, limit: number) {
  return adminFetch<{ members: GroupMember[] }>(
    "GET",
    `/v1/admin/groups/${encodeURIComponent(groupID)}/members`,
    { query: { limit } },
  );
}

/** createGroup 创建群。 */
export function createGroup(ownerID: string, name: string, type: string, memberIDs: string[]) {
  return adminFetch<{ group_id: string }>("POST", "/v1/admin/groups", {
    body: { owner_id: ownerID, name, type, member_ids: memberIDs },
  });
}

/** dismissGroup 解散群。 */
export function dismissGroup(groupID: string) {
  return adminFetch("DELETE", `/v1/admin/groups/${encodeURIComponent(groupID)}`);
}

/** mutateGroupMembers 加人/踢人。 */
export function mutateGroupMembers(groupID: string, op: "add" | "remove", userIDs: string[]) {
  return adminFetch("POST", `/v1/admin/groups/${encodeURIComponent(groupID)}/members`, {
    body: { op, user_ids: userIDs },
  });
}

/** muteGroupMember 禁言/解禁群成员；muteSeconds=0 解禁。 */
export function muteGroupMember(groupID: string, userID: string, muteSeconds: number) {
  return adminFetch("POST", `/v1/admin/groups/${encodeURIComponent(groupID)}/mute`, {
    body: { user_id: userID, mute_seconds: muteSeconds },
  });
}

/** muteGroupAll 全员禁言开关。 */
export function muteGroupAll(groupID: string, muteAll: boolean) {
  return adminFetch("POST", `/v1/admin/groups/${encodeURIComponent(groupID)}/mute`, {
    body: { mute_all: muteAll },
  });
}

/** setGroupRole 设置群成员角色。 */
export function setGroupRole(groupID: string, userID: string, role: string) {
  return adminFetch("POST", `/v1/admin/groups/${encodeURIComponent(groupID)}/roles`, {
    body: { user_id: userID, role },
  });
}

/** transferGroup 转让群主。 */
export function transferGroup(groupID: string, newOwnerID: string) {
  return adminFetch("POST", `/v1/admin/groups/${encodeURIComponent(groupID)}/transfer`, {
    body: { new_owner_id: newOwnerID },
  });
}

/* ---------------- 内容审核 ---------------- */

/** ModerationHit 为审核命中记录。 */
export interface ModerationHit {
  id: number;
  msg_id: string;
  chat_type: string;
  from_id: string;
  target_id: string;
  scene: string;
  labels: string[];
  action: string;
  operator?: string;
  detail?: string;
  created_at: string;
}

/** listModerationHits 命中记录列表。 */
export function listModerationHits(fromID: string, limit: number) {
  return adminFetch<{ hits: ModerationHit[] }>("GET", "/v1/admin/moderation/hits", {
    query: { from_id: fromID || undefined, limit },
  });
}

/** ModerationStrategy 为审核策略。 */
export interface ModerationStrategy {
  sdk_app_id?: string;
  sync?: { text_keyword?: boolean; regex_rules?: boolean; max_text_len?: number };
  async?: { image?: boolean; audio?: boolean; video?: boolean; text_model?: boolean };
  actions?: { on_block?: string[]; on_severe?: string[] };
  fail_mode?: string;
  enabled?: boolean;
  updated_at?: string;
}

/** getModerationStrategy 回读审核策略。 */
export function getModerationStrategy() {
  return adminFetch<ModerationStrategy>("GET", "/v1/admin/moderation/strategies");
}

/** saveModerationStrategy 保存审核策略。 */
export function saveModerationStrategy(st: ModerationStrategy) {
  return adminFetch("POST", "/v1/admin/moderation/strategies", {
    body: {
      enabled: st.enabled,
      fail_mode: st.fail_mode,
      sync: st.sync,
      async: st.async,
      actions: st.actions,
    },
  });
}

/** ModerationWord 为敏感词条目。 */
export interface ModerationWord {
  word: string;
  match_mode: string;
  label: string;
  action: string;
  enabled: boolean;
  version: number;
  updated_at: string;
}

/** listModerationWords 词库列表（游标分页）。 */
export function listModerationWords(cursor: string, limit: number) {
  return adminFetch<ListResult<ModerationWord> & { words: ModerationWord[] }>(
    "GET",
    "/v1/admin/moderation/words",
    { query: { cursor: cursor || undefined, limit } },
  );
}

/** saveModerationWords 批量写入/删除敏感词。 */
export function saveModerationWords(
  op: "upsert" | "delete",
  words: { word: string; match_mode: string; label: string; action: string; enabled: boolean }[],
) {
  return adminFetch("POST", "/v1/admin/moderation/words", { body: { op, words } });
}

/* ---------------- 音视频通话 ---------------- */

/** CallItem 为通话详单条目。 */
export interface CallItem {
  call_id: string;
  media_type: string;
  caller_id: string;
  callees: string[];
  state: string;
  end_reason: string;
  duration_sec: number;
  created_at: string;
  ended_at?: string;
}

/** listCalls 通话详单（类型/关键词过滤，游标分页）。 */
export function listCalls(type: string, q: string, cursor: string, limit: number) {
  return adminFetch<ListResult<CallItem> & { calls: CallItem[] }>("GET", "/v1/admin/calls", {
    query: { type: type || undefined, q: q || undefined, cursor: cursor || undefined, limit },
  });
}

/** CallStats 为通话统计。 */
export interface CallStats {
  total: number;
  connected: number;
  connect_rate: number;
  avg_duration_sec: number;
  failed: number;
}

/** getCallStats 通话统计（days 窗口）。 */
export function getCallStats(days: number) {
  return adminFetch<CallStats>("GET", "/v1/admin/calls/stats", { query: { days } });
}

/* ---------------- 仪表盘 ---------------- */

/** DashboardSummary 为仪表盘汇总。 */
export interface DashboardSummary {
  online: number;
  online_by_platform: Record<string, number>;
  msg_today: number;
  c2c_msg_today: number;
  group_msg_today: number;
  new_users_today: number;
  active_groups_today: number;
  moderation_hits_today: number;
}

/** getDashboardSummary 仪表盘汇总。 */
export function getDashboardSummary() {
  return adminFetch<DashboardSummary>("GET", "/v1/admin/dashboard/summary");
}

/** DashboardTrend 为仪表盘趋势。 */
export interface DashboardTrend {
  labels: string[];
  c2c: number[];
  group: number[];
  new_users: number[];
}

/** getDashboardTrend 仪表盘趋势。 */
export function getDashboardTrend(days: number) {
  return adminFetch<DashboardTrend>("GET", "/v1/admin/dashboard/trend", { query: { days } });
}

/** getDashboardPlatforms 在线平台分布。 */
export function getDashboardPlatforms() {
  return adminFetch<{ platforms: Record<string, number>; total: number }>(
    "GET",
    "/v1/admin/dashboard/platforms",
  );
}

/** DashboardEvent 为实时动态事件。 */
export interface DashboardEvent {
  kind: string;
  actor: string;
  action: string;
  target: string;
  detail: string;
  created_at: string;
}

/** getDashboardEvents 实时动态。 */
export function getDashboardEvents(limit: number) {
  return adminFetch<{ events: DashboardEvent[] }>("GET", "/v1/admin/dashboard/events", {
    query: { limit },
  });
}

/* ---------------- 推送运营 ---------------- */

/** CampaignItem 为推送任务条目。 */
export interface CampaignItem {
  campaign_id: string;
  title: string;
  from_id: string;
  audience_type: string;
  online_only: boolean;
  status: string;
  total_targets: number;
  sent_count: number;
  fail_count: number;
  created_by: string;
  created_at: string;
  updated_at: string;
  finished_at?: string;
}

/** listCampaigns 推送任务列表（游标分页）。 */
export function listCampaigns(cursor: string, limit: number) {
  return adminFetch<ListResult<CampaignItem> & { campaigns: CampaignItem[] }>(
    "GET",
    "/v1/admin/push/campaigns",
    { query: { cursor: cursor || undefined, limit } },
  );
}

/** getCampaign 推送任务详情。 */
export function getCampaign(campaignID: string) {
  return adminFetch<CampaignItem>(
    "GET",
    `/v1/admin/push/campaigns/${encodeURIComponent(campaignID)}`,
  );
}

/** createCampaign 创建推送任务。 */
export function createCampaign(body: {
  title: string;
  from_id: string;
  online_only: boolean;
  content: { title: string; desc: string; data: Record<string, unknown> };
  condition?: { tags_and: string[]; tags_or: string[]; tags_not: string[] };
}) {
  return adminFetch<{ campaign_id: string }>("POST", "/v1/admin/push/campaigns", { body });
}

/** TagStat 为标签人数统计。 */
export interface TagStat {
  name: string;
  count: number;
}

/** getTagStats 标签人数统计。 */
export function getTagStats() {
  return adminFetch<{ tags: TagStat[] }>("GET", "/v1/admin/push/tags/stats");
}

/* ---------------- 灰度路由 ---------------- */

/** BridgeRouteList 为灰度路由列表响应。 */
export interface BridgeRouteList extends ListResult<{ user_id: string; provider: string }> {
  routes: { user_id: string; provider: string }[];
  self_count: number;
  total_accounts: number;
}

/** listBridgeRoutes 灰度路由列表（游标分页）。 */
export function listBridgeRoutes(cursor: string, limit: number) {
  return adminFetch<BridgeRouteList>("GET", "/v1/admin/bridge/routes", {
    query: { cursor: cursor || undefined, limit },
  });
}

/** updateBridgeRoutes 批量调整灰度路由（add 切自建，remove 切回腾讯云）。 */
export function updateBridgeRoutes(add: string[], remove: string[]) {
  return adminFetch("PUT", "/v1/admin/bridge/routes", { body: { add, remove } });
}

/* ---------------- 审计日志 ---------------- */

/** AuditLog 为操作审计条目。 */
export interface AuditLog {
  id: number;
  sdk_app_id: string;
  domain: string;
  operator: string;
  action: string;
  target: string;
  detail: string;
  ip: string;
  result: string;
  latency_ms: number;
  created_at: string;
}

/** listAuditLogs 审计日志（operator/action 过滤，游标分页）。 */
export function listAuditLogs(operator: string, action: string, cursor: string, limit: number) {
  return adminFetch<ListResult<AuditLog> & { logs: AuditLog[] }>("GET", "/v1/admin/audit-logs", {
    query: {
      operator: operator || undefined,
      action: action || undefined,
      cursor: cursor || undefined,
      limit,
    },
  });
}

/* ---------------- 集群节点 / 密钥 ---------------- */

/** NodeItem 为进程节点自上报条目。 */
export interface NodeItem {
  node_id: string;
  role: string;
  region_id: string;
  mem_bytes: number;
  goroutines: number;
  connections: number;
  started_at: string;
  updated_at: string;
}

/** listNodes 节点列表。 */
export function listNodes() {
  return adminFetch<{ nodes: NodeItem[] }>("GET", "/v1/admin/nodes");
}

/** KeyItem 为脱敏密钥条目。 */
export interface KeyItem {
  key_id: string;
  fingerprint: string;
  source: string;
}

/** listKeys 密钥列表（脱敏）。 */
export function listKeys() {
  return adminFetch<{ keys: KeyItem[] }>("GET", "/v1/admin/keys");
}

/* ---------------- 应用配置 / 回调 ---------------- */

/** AppConfig 为应用功能配置。 */
export interface AppConfig {
  multi_login_policy: string;
  retention_days: number;
  feature_flags: Record<string, boolean>;
}

/** getAppConfig 读取应用配置。 */
export function getAppConfig(sdkAppID: string) {
  return adminFetch<AppConfig>("GET", `/v1/admin/apps/${encodeURIComponent(sdkAppID)}/config`);
}

/** saveAppConfig 保存应用配置。 */
export function saveAppConfig(sdkAppID: string, cfg: AppConfig) {
  return adminFetch("PUT", `/v1/admin/apps/${encodeURIComponent(sdkAppID)}/config`, { body: cfg });
}

/** CallbackConfig 为业务回调配置。 */
export interface CallbackConfig {
  url: string;
  secret?: string;
  key_id: string;
  events: string[];
  timeout_ms: number;
  fail_open: boolean;
  retry_max: number;
}

/** getCallbackConfig 读取回调配置（secret 回读脱敏）。 */
export function getCallbackConfig(sdkAppID: string) {
  return adminFetch<CallbackConfig>(
    "GET",
    `/v1/admin/apps/${encodeURIComponent(sdkAppID)}/callback`,
  );
}

/** saveCallbackConfig 保存回调配置。 */
export function saveCallbackConfig(sdkAppID: string, cfg: CallbackConfig) {
  return adminFetch("PUT", `/v1/admin/apps/${encodeURIComponent(sdkAppID)}/callback`, {
    body: cfg,
  });
}
