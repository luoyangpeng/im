// 自建 IM 协议类型定义（严格对齐 docs/architecture/04-protocol-api.md）

export enum MsgType {
  Text = 1,
  Image = 2,
  Sound = 3,
  Video = 4,
  File = 5,
  Location = 6,
  Face = 7,
  Custom = 8,
}

export type ConnectionState =
  | 'disconnected'
  | 'connecting'
  | 'connected'
  | 'logged_in'
  | 'kicked';

export interface ProtocolFrame<T = any> {
  ver: number;
  cmd: string;
  req_id?: string;
  push_id?: string;
  sdk_app_id?: string;
  user_id?: string;
  code?: number;
  msg?: string;
  body?: T;
}

export interface C2CMessage {
  msg_id: string;
  client_msg_id: string;
  from_id: string;
  to_id: string;
  msg_seq: number;
  msg_type: MsgType;
  content: Record<string, any>;
  status?: 'normal' | 'revoked';
  created_at: string;
  revoked_at?: string | null;
}

export interface MsgSummary {
  msg_type: MsgType;
  text?: string;
  from_id: string;
  status: string;
}

export interface ConversationItem {
  conv_id: string;
  conv_type: 'c2c' | 'group';
  peer_id?: string;
  last_msg_id?: string;
  last_msg_seq: number;
  last_msg_summary?: MsgSummary;
  last_time?: string;
  self_read_seq: number;
  peer_read_seq: number;
  unread: number;
  pinned: boolean;
  muted: boolean;
  updated_at: string;
  deleted?: boolean;
}

export interface UserProfile {
  user_id: string;
  nick: string;
  avatar: string;
  gender: number;
  signature: string;
  custom?: Record<string, any>;
  updated_at?: string;
}

export interface RelationItem {
  user_id: string;
  peer_id: string;
  type: 'friend' | 'blacklist';
  remark?: string;
  status: string;
  created_at: string;
}

export interface FriendRequestItem {
  request_id: string;
  from_id: string;
  to_id: string;
  message: string;
  remark?: string;
  status: 'pending' | 'accepted' | 'rejected' | 'expired';
  created_at: string;
}

// AVSignalEvent 统一承载 push.av.* 下行事件载荷（对齐 04-protocol-api.md 音视频信令章）。
export interface AVSignalEvent {
  // 事件子类型：invite / accepted / rejected / canceled / hangup / timeout / busy / accepted_by_other
  event: string;
  call_id: string;
  media_type?: 'audio' | 'video';
  caller?: string;
  callees?: string[];
  // 触发本次状态变更的操作者（如 reject / hangup 的操作人）
  operator?: string;
  room_id?: string;
  state?: string;
  timeout_sec?: number;
  timeout_at?: string;
  extra?: Record<string, any>;
  [key: string]: any;
}

// SocketConnection 抽象单条 WebSocket 连接，由 Web / 小程序各自实现。
export interface SocketConnection {
  send(data: string): void;
  close(code?: number, reason?: string): void;
  onOpen(cb: () => void): void;
  onMessage(cb: (data: string) => void): void;
  onClose(cb: (code: number, reason: string) => void): void;
  onError(cb: (err: unknown) => void): void;
}

// TransportAdapter 抽象不同运行时的建连与直传能力。
export interface TransportAdapter {
  connect(url: string): SocketConnection;
  uploadPut?(
    url: string,
    data: ArrayBuffer | Blob | Uint8Array | string,
    headers: Record<string, string>
  ): Promise<void>;
}

export interface ClientConfig {
  wsUrl: string;
  sdkAppId: string;
  platform: 'web' | 'miniprogram' | 'android' | 'ios';
  deviceId?: string;
  heartbeatIntervalMs?: number; // 默认 30000ms
  requestTimeoutMs?: number; // 默认 10000ms
  maxReconnectDelayMs?: number; // 默认 30000ms
  transport: TransportAdapter;
}

export interface IMEventMap {
  stateChange: ConnectionState;
  message: C2CMessage;
  revoke: { msg_id: string; msg_seq: number; from_id: string; to_id: string; peer: string; revoked_at: string };
  read: { from_id: string; peer: string; read_seq: number };
  convUpdate: ConversationItem & { unread_total: number; reason: string };
  friendRequest: FriendRequestItem;
  friendAdded: { request_id: string; peer_id: string; handled_at: string };
  kicked: { reason: string };
  syncCompleted: { conversations: ConversationItem[]; unread_total: number; server_time: string };
  avEvent: AVSignalEvent;
}
