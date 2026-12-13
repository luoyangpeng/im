// 小程序端 IM 核心工具：SDK 单例、事件总线、登录持久化与音视频通话状态机。
// vendor/im-sdk 由 scripts/sync-sdk.mjs 编译 sdks/ts-core + sdks/miniprogram 生成。
const sdk = require('../vendor/im-sdk');

// LoginInfo 为登录页输入项；secret 仅本地调试签发用，生产严禁内置。
export interface LoginInfo {
  wsUrl: string;
  sdkAppId: string;
  userId: string;
  secret: string;
}

const LOGIN_KEY = 'im_demo_login';

let client: any = null;
let loggedIn = false;
const bus: Record<string, Array<(payload: any) => void>> = {};

// ---------- 事件总线（页面 onUnload 时务必 off） ----------

export function on(event: string, cb: (payload: any) => void): void {
  (bus[event] = bus[event] || []).push(cb);
}

export function off(event: string, cb: (payload: any) => void): void {
  const list = bus[event];
  if (!list) return;
  const idx = list.indexOf(cb);
  if (idx >= 0) list.splice(idx, 1);
}

function emit(event: string, payload: any): void {
  (bus[event] || []).slice().forEach((cb) => {
    try {
      cb(payload);
    } catch (_e) {
      // 页面回调异常不影响其他订阅者
    }
  });
}

// ---------- 连接生命周期 ----------

export function getClient(): any {
  return client;
}

export function isLoggedIn(): boolean {
  return loggedIn;
}

function bindEvents(c: any): void {
  c.on('stateChange', (s: string) => {
    loggedIn = s === 'logged_in';
    emit('stateChange', s);
  });
  c.on('message', (m: any) => emit('message', m));
  c.on('revoke', (e: any) => emit('revoke', e));
  c.on('read', (e: any) => emit('read', e));
  c.on('convUpdate', (e: any) => emit('convUpdate', e));
  c.on('friendRequest', (e: any) => emit('friendRequest', e));
  c.on('friendAdded', (e: any) => emit('friendAdded', e));
  c.on('kicked', (e: any) => {
    logoutLocal();
    wx.showToast({ title: `账号他端登录(${e.reason || 'kicked'})`, icon: 'none' });
    wx.reLaunch({ url: '/pages/login/login' });
  });
  c.on('syncCompleted', (e: any) => emit('syncCompleted', e));
  c.on('avEvent', (e: any) => onAVSignal(e));
}

// login 本地签发测试 UserSig 并登录（仅调试用途）。
export async function login(info: LoginInfo): Promise<void> {
  if (client) {
    await client.logout().catch(() => undefined);
  }
  const { userSig } = sdk.genTestUserSig({
    secret: info.secret,
    sdkAppId: info.sdkAppId,
    userId: info.userId,
  });
  client = sdk.createMiniProgramIMClient({ wsUrl: info.wsUrl, sdkAppId: info.sdkAppId });
  bindEvents(client);
  await client.login(info.userId, userSig);
  getApp().globalData.userId = info.userId;
  wx.setStorageSync(LOGIN_KEY, info);
}

// autoRelogin 使用缓存的连接信息自动重登（App.onLaunch 调用，失败静默等用户手动登录）。
export function autoRelogin(): void {
  const info = wx.getStorageSync(LOGIN_KEY) as LoginInfo | '';
  if (!info || !info.userId) return;
  login(info).catch(() => undefined);
}

export function logout(): void {
  const c = client;
  logoutLocal();
  if (c) {
    c.logout().catch(() => undefined);
  }
}

function logoutLocal(): void {
  loggedIn = false;
  client = null;
  wx.removeStorageSync(LOGIN_KEY);
  const gd = getApp().globalData;
  gd.userId = '';
  gd.activePeer = '';
  gd.call = emptyCall();
}

// ---------- 音视频通话状态机（写 globalData.call 并广播 call 事件） ----------

function emptyCall() {
  return {
    phase: 'idle',
    callId: '',
    peer: '',
    mediaType: 'video',
    token: '',
    roomId: '',
    reason: '',
    startedAt: 0,
  };
}

function setCall(patch: Record<string, any>): void {
  const gd = getApp().globalData;
  gd.call = { ...gd.call, ...patch };
  emit('call', gd.call);
}

export async function startCall(peer: string, mediaType: 'audio' | 'video'): Promise<void> {
  const gd = getApp().globalData;
  if (!client || gd.call.phase !== 'idle') return;
  const res = await client.avInvite({ callees: [peer], mediaType, timeoutSec: 60 });
  setCall({ ...emptyCall(), phase: 'outgoing', callId: res.call_id, peer, mediaType, token: res.token, roomId: res.room_id });
}

export async function acceptCall(): Promise<void> {
  const gd = getApp().globalData;
  if (!client || gd.call.phase !== 'incoming') return;
  const res = await client.avAccept(gd.call.callId);
  setCall({ phase: 'in_call', token: res.token, roomId: res.room_id, startedAt: Date.now() });
}

export async function rejectCall(): Promise<void> {
  const gd = getApp().globalData;
  if (client && gd.call.phase === 'incoming') {
    await client.avReject(gd.call.callId).catch(() => undefined);
  }
  setCall(emptyCall());
}

export async function cancelCall(): Promise<void> {
  const gd = getApp().globalData;
  if (client && gd.call.phase === 'outgoing') {
    await client.avCancel(gd.call.callId).catch(() => undefined);
  }
  setCall(emptyCall());
}

export async function hangupCall(): Promise<void> {
  const gd = getApp().globalData;
  if (client && gd.call.phase === 'in_call') {
    await client.avHangup(gd.call.callId).catch(() => undefined);
  }
  setCall(emptyCall());
}

function endCallWithReason(reason: string): void {
  setCall({ ...emptyCall(), reason });
}

function onAVSignal(e: any): void {
  const gd = getApp().globalData;
  const call = gd.call;
  switch (e.event) {
    case 'invite':
      if (call.phase === 'idle') {
        setCall({ ...emptyCall(), phase: 'incoming', callId: e.call_id, peer: e.caller || '', mediaType: e.media_type || 'video' });
        // 全屏来电页（不在通话页时自动跳入）
        const pages = getCurrentPages();
        const cur = pages.length ? pages[pages.length - 1].route : '';
        if (cur !== 'pages/call/call') {
          wx.navigateTo({ url: '/pages/call/call' });
        }
      }
      break;
    case 'accepted':
      if (call.phase === 'outgoing' && e.call_id === call.callId) {
        setCall({ phase: 'in_call', startedAt: Date.now() });
      }
      break;
    case 'rejected':
      if (e.call_id === call.callId) endCallWithReason('对方已拒绝');
      break;
    case 'canceled':
      if (e.call_id === call.callId) endCallWithReason('对方已取消呼叫');
      break;
    case 'hangup':
      if (e.call_id === call.callId) endCallWithReason('对方已挂断');
      break;
    case 'timeout':
      if (e.call_id === call.callId) endCallWithReason('呼叫超时未接听');
      break;
    case 'busy':
      if (e.call_id === call.callId) endCallWithReason('对方忙线中');
      break;
    case 'accepted_by_other':
      if (call.phase === 'incoming' && e.call_id === call.callId) {
        setCall(emptyCall());
      }
      break;
  }
}

// ---------- 通用小工具 ----------

// convIdOf 与服务端 internal/conversation C2CConvID 规则一致：c2c:{min}:{max}
export function convIdOf(peer: string): string {
  const self = getApp().globalData.userId;
  return self < peer ? `c2c:${self}:${peer}` : `c2c:${peer}:${self}`;
}

export function msgPreview(summary: any): string {
  if (!summary) return '';
  if (summary.status === 'revoked') return '[消息已撤回]';
  switch (summary.msg_type) {
    case 1: return summary.text || '[文本]';
    case 2: return '[图片]';
    case 3: return '[语音]';
    case 4: return '[视频]';
    case 5: return '[文件]';
    case 6: return '[位置]';
    case 7: return '[表情]';
    default: return '[自定义消息]';
  }
}

export function formatTime(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const pad = (n: number) => (n < 10 ? `0${n}` : `${n}`);
  const now = new Date();
  const startOfToday = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  if (d.getTime() >= startOfToday) return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  if (d.getTime() >= startOfToday - 24 * 3600 * 1000) return '昨天';
  if (d.getFullYear() === now.getFullYear()) return `${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

export function initialOf(id: string): string {
  return (id || '?').replace(/^u_/, '').charAt(0).toUpperCase() || '?';
}

// avatarColor 按 userId 哈希生成稳定头像底色（对齐腾讯 IM Demo 多彩头像）。
const AVATAR_PALETTE = [
  '#1c66e5',
  '#07c160',
  '#ff8f1f',
  '#fa5151',
  '#8a64e5',
  '#00b8a9',
  '#ed7b2f',
  '#2b87db',
];

export function avatarColor(id: string): string {
  if (!id) return AVATAR_PALETTE[0];
  let hash = 0;
  for (let i = 0; i < id.length; i++) {
    hash = (hash * 31 + id.charCodeAt(i)) >>> 0;
  }
  return AVATAR_PALETTE[hash % AVATAR_PALETTE.length];
}

// formatMsgTime 为聊天页消息时间戳格式（HH:mm）。
export function formatMsgTime(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const pad = (n: number) => (n < 10 ? `0${n}` : `${n}`);
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

// formatTimeDivider 为聊天页时间分隔条文案。
export function formatTimeDivider(iso?: string): string {
  if (!iso) return '';
  const datePart = formatTime(iso);
  if (datePart.includes(':')) return datePart;
  return `${datePart} ${formatMsgTime(iso)}`;
}

export { sdk };
