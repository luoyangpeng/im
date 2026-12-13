import { computed, ref, shallowRef } from "vue";
import { defineStore } from "pinia";
import {
  AVSignalEvent,
  C2CMessage,
  ConnectionState,
  ConversationItem,
  FriendRequestItem,
  MsgType,
  RelationItem,
  SelfHostedIMClient,
  UserProfile,
  genTestUserSig,
} from "@im/ts-core";
import { createWebIMClient } from "@im/web/adapter";

// LoginForm 为登录页输入项；secret 仅本地调试签发用，生产严禁内置。
export interface LoginForm {
  wsUrl: string;
  sdkAppId: string;
  userId: string;
  secret: string;
}

// CallPhase 覆盖音视频通话 UI 状态机：空闲 / 呼出等待 / 来电振铃 / 通话中。
export type CallPhase = "idle" | "outgoing" | "incoming" | "in_call";

export interface CallState {
  phase: CallPhase;
  callId: string;
  peer: string;
  mediaType: "audio" | "video";
  // 媒体房 Token（S12 MediaAdapter 为 mock，真实 RTC 对接后用于进房）
  token: string;
  roomId: string;
  reason: string;
  // 通话开始毫秒时间戳（in_call 阶段计时用）
  startedAt: number;
}

const emptyCall = (): CallState => ({
  phase: "idle",
  callId: "",
  peer: "",
  mediaType: "video",
  token: "",
  roomId: "",
  reason: "",
  startedAt: 0,
});

// 会话持久化键：刷新页面后自动重连（UserSig 默认 7 天有效）。
const SESSION_KEY = "im_demo_web_session";

interface SavedSession {
  wsUrl: string;
  sdkAppId: string;
  userId: string;
  userSig: string;
  expireAt: number;
}

export const useIMStore = defineStore("im", () => {
  const client = shallowRef<SelfHostedIMClient | null>(null);
  const connState = ref<ConnectionState>("disconnected");
  const userId = ref("");
  const profiles = ref<Record<string, UserProfile>>({});
  const conversations = ref<ConversationItem[]>([]);
  const unreadTotal = ref(0);
  // peer -> 升序消息列表
  const messages = ref<Record<string, C2CMessage[]>>({});
  // peer -> 对端已读 msg_seq（用于己方消息已读回执展示）
  const peerReadSeq = ref<Record<string, number>>({});
  // peer -> 更老漫游是否已拉完
  const roamDone = ref<Record<string, boolean>>({});
  const friends = ref<RelationItem[]>([]);
  const applications = ref<FriendRequestItem[]>([]);
  const call = ref<CallState>(emptyCall());
  // 当前打开的聊天对象（用于收到新消息时即时上报已读）
  const activePeer = ref("");

  const loggedIn = computed(() => connState.value === "logged_in" && !!client.value);

  // ---------- 连接生命周期 ----------

  function bindEvents(c: SelfHostedIMClient) {
    c.on("stateChange", (s) => {
      connState.value = s;
    });
    c.on("message", (msg) => onNewMessage(msg));
    c.on("revoke", (e) => onRevoke(e.msg_id));
    c.on("read", (e) => {
      // 服务端 push.c2c.read 中 from_id 即阅读者（我的聊天对象）
      peerReadSeq.value = { ...peerReadSeq.value, [e.from_id]: e.read_seq };
    });
    c.on("convUpdate", (e) => {
      upsertConversation(e);
      unreadTotal.value = e.unread_total;
    });
    c.on("friendRequest", (e) => {
      applications.value = [e, ...applications.value];
    });
    c.on("friendAdded", () => {
      void loadFriends();
    });
    c.on("kicked", () => {
      void logout();
    });
    c.on("syncCompleted", (e) => {
      mergeConversations(e.conversations);
      unreadTotal.value = e.unread_total;
    });
    c.on("avEvent", (e) => onAVSignal(e));
  }

  // loginBySig 使用已有 UserSig 登录（供登录页与刷新自动重连共用）。
  async function loginBySig(form: { wsUrl: string; sdkAppId: string; userId: string; userSig: string; expireAt: number }) {
    if (client.value) {
      await client.value.logout().catch(() => undefined);
    }
    const c = createWebIMClient({ wsUrl: form.wsUrl, sdkAppId: form.sdkAppId });
    bindEvents(c);
    client.value = c;
    userId.value = form.userId;
    await c.login(form.userId, form.userSig);
    const sess: SavedSession = {
      wsUrl: form.wsUrl,
      sdkAppId: form.sdkAppId,
      userId: form.userId,
      userSig: form.userSig,
      expireAt: form.expireAt,
    };
    sessionStorage.setItem(SESSION_KEY, JSON.stringify(sess));
    await afterLogin();
  }

  // login 本地签发测试 UserSig 并登录（仅调试用途）。
  async function login(form: LoginForm) {
    const { userSig, expireAt } = genTestUserSig({
      secret: form.secret,
      sdkAppId: form.sdkAppId,
      userId: form.userId,
    });
    await loginBySig({ ...form, userSig, expireAt });
  }

  // tryRestore 在应用启动时尝试用会话缓存自动重连。
  async function tryRestore(): Promise<boolean> {
    const raw = sessionStorage.getItem(SESSION_KEY);
    if (!raw) return false;
    try {
      const sess = JSON.parse(raw) as SavedSession;
      if (!sess.userSig || sess.expireAt * 1000 < Date.now() + 60_000) return false;
      await loginBySig(sess);
      return true;
    } catch {
      return false;
    }
  }

  async function afterLogin() {
    await Promise.all([refreshConversations(), loadFriends(), loadApplications()]);
    await client.value?.syncPull().catch(() => undefined);
  }

  async function logout() {
    sessionStorage.removeItem(SESSION_KEY);
    const c = client.value;
    client.value = null;
    connState.value = "disconnected";
    userId.value = "";
    conversations.value = [];
    messages.value = {};
    peerReadSeq.value = {};
    roamDone.value = {};
    friends.value = [];
    applications.value = [];
    call.value = emptyCall();
    activePeer.value = "";
    await c?.logout().catch(() => undefined);
  }

  // ---------- 资料 ----------

  // ensureProfiles 批量补齐用户资料缓存（昵称/头像），静默失败时回落展示 user_id。
  async function ensureProfiles(userIds: string[]) {
    const missing = [...new Set(userIds)].filter((id) => id && !profiles.value[id]);
    if (!missing.length || !client.value) return;
    try {
      const res = await client.value.getProfiles(missing);
      const next = { ...profiles.value };
      for (const p of res.profiles) {
        next[p.user_id] = p;
      }
      profiles.value = next;
    } catch {
      // 资料缺失不阻断主流程
    }
  }

  function displayName(id: string): string {
    return profiles.value[id]?.nick || id;
  }

  // ---------- 会话 ----------

  function mergeConversations(list: ConversationItem[]) {
    const map = new Map(conversations.value.map((c) => [c.conv_id, c]));
    for (const c of list) {
      map.set(c.conv_id, c);
    }
    conversations.value = sortConversations([...map.values()]);
    void ensureProfiles(list.map((c) => c.peer_id || ""));
  }

  function upsertConversation(c: ConversationItem) {
    const rest = conversations.value.filter((x) => x.conv_id !== c.conv_id);
    conversations.value = sortConversations([c, ...rest]);
    if (c.peer_id) void ensureProfiles([c.peer_id]);
  }

  function sortConversations(list: ConversationItem[]): ConversationItem[] {
    return list.sort((a, b) => {
      if (a.pinned !== b.pinned) return a.pinned ? -1 : 1;
      return (b.last_time || b.updated_at).localeCompare(a.last_time || a.updated_at);
    });
  }

  async function refreshConversations() {
    if (!client.value) return;
    const res = await client.value.getConversationList(50);
    conversations.value = sortConversations(res.conversations);
    unreadTotal.value = res.unread_total;
    await ensureProfiles(res.conversations.map((c) => c.peer_id || ""));
  }

  async function togglePin(conv: ConversationItem) {
    if (!client.value) return;
    const res = await client.value.pinConversation(conv.conv_id, !conv.pinned);
    upsertConversation(res);
  }

  async function toggleMute(conv: ConversationItem) {
    if (!client.value) return;
    const res = await client.value.muteConversation(conv.conv_id, !conv.muted);
    upsertConversation(res);
  }

  async function removeConversation(conv: ConversationItem) {
    if (!client.value) return;
    await client.value.deleteConversation(conv.conv_id);
    conversations.value = conversations.value.filter((x) => x.conv_id !== conv.conv_id);
  }

  // ---------- 单聊消息 ----------

  function convIdOf(peer: string): string {
    return userId.value < peer ? `c2c:${userId.value}:${peer}` : `c2c:${peer}:${userId.value}`;
  }

  function onNewMessage(msg: C2CMessage) {
    const peer = msg.from_id === userId.value ? msg.to_id : msg.from_id;
    const list = [...(messages.value[peer] || [])];
    if (!list.some((m) => m.msg_id === msg.msg_id)) {
      list.push(msg);
      messages.value = { ...messages.value, [peer]: list };
    }
    void ensureProfiles([peer]);
    // 正在查看该会话时立即上报已读
    if (peer === activePeer.value && msg.from_id !== userId.value) {
      void markRead(peer);
    }
  }

  function onRevoke(msgId: string) {
    const next: Record<string, C2CMessage[]> = {};
    for (const [peer, list] of Object.entries(messages.value)) {
      next[peer] = list.map((m) => (m.msg_id === msgId ? { ...m, status: "revoked" as const } : m));
    }
    messages.value = next;
  }

  // loadRoam 拉取与 peer 的历史消息；传 lastSeq 时向更老方向翻页。
  async function loadRoam(peer: string, lastSeq = 0) {
    if (!client.value) return;
    const res = await client.value.roamMessages({ peer, lastSeq, count: 20, direction: "older" });
    const older = [...res.messages].reverse();
    const cur = messages.value[peer] || [];
    const seen = new Set(cur.map((m) => m.msg_id));
    const merged = [...older.filter((m) => !seen.has(m.msg_id)), ...cur];
    messages.value = { ...messages.value, [peer]: merged };
    roamDone.value = { ...roamDone.value, [peer]: !res.has_more };
    const conv = conversations.value.find((c) => c.peer_id === peer);
    if (conv) {
      peerReadSeq.value = { ...peerReadSeq.value, [peer]: conv.peer_read_seq };
    }
  }

  // appendSelfMessage 将本端发送成功的消息写入本地列表。
  // 服务端 push.c2c.msg 只回显到发送方其他连接，当前连接需用 ack 补齐。
  function appendSelfMessage(msg: C2CMessage) {
    const peer = msg.to_id;
    const list = [...(messages.value[peer] || [])];
    if (list.some((m) => m.msg_id === msg.msg_id)) return;
    list.push(msg);
    messages.value = { ...messages.value, [peer]: list };
  }

  async function sendText(peer: string, text: string) {
    if (!client.value || !text.trim()) return;
    const content = { text: text.trim() };
    const res = await client.value.sendMessage({
      to: peer,
      type: MsgType.Text,
      content,
    });
    appendSelfMessage({
      msg_id: res.msg_id,
      client_msg_id: "",
      from_id: userId.value,
      to_id: peer,
      msg_seq: res.msg_seq,
      msg_type: MsgType.Text,
      content,
      status: "normal",
      created_at: res.created_at,
    });
  }

  async function sendImage(peer: string, file: File) {
    if (!client.value) return;
    const buf = await file.arrayBuffer();
    const dim = await readImageSize(file).catch(() => ({ width: 0, height: 0 }));
    const res = await client.value.uploadAndSendMedia({
      to: peer,
      msgType: MsgType.Image,
      mediaType: "image",
      filename: file.name,
      mime: file.type || "image/jpeg",
      size: file.size,
      data: buf,
      extraMeta: dim,
    });
    appendSelfMessage({
      msg_id: res.msg_id,
      client_msg_id: "",
      from_id: userId.value,
      to_id: peer,
      msg_seq: res.msg_seq,
      msg_type: MsgType.Image,
      content: { url: res.url, ...dim },
      status: "normal",
      created_at: res.created_at,
    });
  }

  function readImageSize(file: File): Promise<{ width: number; height: number }> {
    return new Promise((resolve, reject) => {
      const url = URL.createObjectURL(file);
      const img = new Image();
      img.onload = () => {
        URL.revokeObjectURL(url);
        resolve({ width: img.naturalWidth, height: img.naturalHeight });
      };
      img.onerror = () => {
        URL.revokeObjectURL(url);
        reject(new Error("read image failed"));
      };
      img.src = url;
    });
  }

  async function revoke(msgId: string) {
    if (!client.value) return;
    await client.value.revokeMessage(msgId);
    onRevoke(msgId);
  }

  // markRead 上报对 peer 的已读游标并清零本地未读。
  async function markRead(peer: string) {
    if (!client.value) return;
    const list = messages.value[peer] || [];
    const lastFromPeer = [...list].reverse().find((m) => m.from_id === peer);
    if (!lastFromPeer) {
      await clearUnread(peer);
      return;
    }
    await client.value.markC2CRead(peer, lastFromPeer.msg_seq).catch(() => undefined);
    await clearUnread(peer);
  }

  async function clearUnread(peer: string) {
    if (!client.value) return;
    const conv = conversations.value.find((c) => c.peer_id === peer);
    if (!conv || conv.unread === 0) return;
    try {
      const res = await client.value.clearConversationUnread(conv.conv_id);
      upsertConversation(res);
    } catch {
      // 未读清零失败可容忍，下次 sync.pull 会兜底
    }
  }

  // ---------- 好友 ----------

  async function loadFriends() {
    if (!client.value) return;
    const res = await client.value.getFriendList(100);
    friends.value = res.friends;
    await ensureProfiles(res.friends.map((f) => f.peer_id));
  }

  async function loadApplications() {
    if (!client.value) return;
    const res = await client.value.getFriendApplications("pending", 50);
    applications.value = res.applications;
  }

  async function addFriend(toUserId: string, message: string) {
    if (!client.value) return;
    await client.value.addFriend(toUserId, message);
  }

  async function respondFriend(requestId: string, action: "accept" | "reject") {
    if (!client.value) return;
    await client.value.respondFriend(requestId, action);
    applications.value = applications.value.filter((a) => a.request_id !== requestId);
    if (action === "accept") {
      await loadFriends();
    }
  }

  async function removeFriend(peerId: string) {
    if (!client.value) return;
    await client.value.deleteFriend(peerId);
    friends.value = friends.value.filter((f) => f.peer_id !== peerId);
  }

  // ---------- 音视频通话信令 ----------

  // startCall 主叫发起呼叫，保存媒体房 Token 等待被叫接听。
  async function startCall(peer: string, mediaType: "audio" | "video") {
    if (!client.value || call.value.phase !== "idle") return;
    const res = await client.value.avInvite({ callees: [peer], mediaType, timeoutSec: 60 });
    call.value = {
      ...emptyCall(),
      phase: "outgoing",
      callId: res.call_id,
      peer,
      mediaType,
      token: res.token,
      roomId: res.room_id,
    };
  }

  // acceptCall 被叫接听，返回媒体房 Token 进入通话。
  async function acceptCall() {
    if (!client.value || call.value.phase !== "incoming") return;
    const res = await client.value.avAccept(call.value.callId);
    call.value = {
      ...call.value,
      phase: "in_call",
      token: res.token,
      roomId: res.room_id,
      startedAt: Date.now(),
    };
  }

  async function rejectCall() {
    if (!client.value || call.value.phase !== "incoming") return;
    await client.value.avReject(call.value.callId).catch(() => undefined);
    call.value = emptyCall();
  }

  async function cancelCall() {
    if (!client.value || call.value.phase !== "outgoing") return;
    await client.value.avCancel(call.value.callId).catch(() => undefined);
    call.value = emptyCall();
  }

  async function hangupCall() {
    if (!client.value || call.value.phase !== "in_call") return;
    await client.value.avHangup(call.value.callId).catch(() => undefined);
    call.value = emptyCall();
  }

  // endCallWithReason 本地终结通话 UI（对端拒绝/取消/超时/忙线等下行事件触发）。
  function endCallWithReason(reason: string) {
    call.value = { ...call.value, phase: "idle", reason };
  }

  function onAVSignal(e: AVSignalEvent) {
    switch (e.event) {
      case "invite": {
        // 来电振铃（正在通话时由服务端按忙线处理，这里只处理空闲态）
        if (call.value.phase === "idle") {
          call.value = {
            ...emptyCall(),
            phase: "incoming",
            callId: e.call_id,
            peer: e.caller || "",
            mediaType: e.media_type || "video",
          };
          void ensureProfiles([e.caller || ""]);
        }
        break;
      }
      case "accepted": {
        if (call.value.phase === "outgoing" && e.call_id === call.value.callId) {
          call.value = { ...call.value, phase: "in_call", startedAt: Date.now() };
        }
        break;
      }
      case "rejected":
        if (e.call_id === call.value.callId) endCallWithReason("对方已拒绝");
        break;
      case "canceled":
        if (e.call_id === call.value.callId) endCallWithReason("对方已取消呼叫");
        break;
      case "hangup":
        if (e.call_id === call.value.callId) endCallWithReason("对方已挂断");
        break;
      case "timeout":
        if (e.call_id === call.value.callId) endCallWithReason("呼叫超时未接听");
        break;
      case "busy":
        if (e.call_id === call.value.callId) endCallWithReason("对方忙线中");
        break;
      case "accepted_by_other":
        // 同账号其他端已接听，本端停止振铃
        if (call.value.phase === "incoming" && e.call_id === call.value.callId) {
          call.value = emptyCall();
        }
        break;
    }
  }

  return {
    client,
    connState,
    userId,
    profiles,
    conversations,
    unreadTotal,
    messages,
    peerReadSeq,
    roamDone,
    friends,
    applications,
    call,
    activePeer,
    loggedIn,
    login,
    loginBySig,
    tryRestore,
    logout,
    ensureProfiles,
    displayName,
    refreshConversations,
    togglePin,
    toggleMute,
    removeConversation,
    convIdOf,
    loadRoam,
    sendText,
    sendImage,
    revoke,
    markRead,
    loadFriends,
    loadApplications,
    addFriend,
    respondFriend,
    removeFriend,
    startCall,
    acceptCall,
    rejectCall,
    cancelCall,
    hangupCall,
  };
});
