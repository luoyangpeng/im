import {
  AVSignalEvent,
  C2CMessage,
  ClientConfig,
  ConnectionState,
  ConversationItem,
  FriendRequestItem,
  IMEventMap,
  MsgType,
  ProtocolFrame,
  RelationItem,
  SocketConnection,
  UserProfile,
} from './types';

interface PendingRequest {
  resolve: (value: any) => void;
  reject: (err: Error) => void;
  timer: ReturnType<typeof setTimeout>;
}

export class IMError extends Error {
  constructor(
    public readonly code: number,
    message: string
  ) {
    super(message);
    this.name = 'IMError';
  }
}

// SelfHostedIMClient 为 Web 与微信小程序共享的轻量级自建 IM 协议客户端。
export class SelfHostedIMClient {
  private readonly cfg: Required<Pick<ClientConfig, 'heartbeatIntervalMs' | 'requestTimeoutMs' | 'maxReconnectDelayMs'>> & ClientConfig;
  private socket: SocketConnection | null = null;
  private state: ConnectionState = 'disconnected';
  private userId = '';
  private userSig = '';
  private manualClosed = false;
  private reconnectAttempts = 0;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private heartbeatTimer: ReturnType<typeof setInterval> | null = null;
  private lastSyncCursor = '';
  private seqCounter = 0;

  private readonly pending = new Map<string, PendingRequest>();
  private readonly listeners = new Map<keyof IMEventMap, Set<(payload: any) => void>>();

  constructor(config: ClientConfig) {
    this.cfg = {
      heartbeatIntervalMs: 30_000,
      requestTimeoutMs: 10_000,
      maxReconnectDelayMs: 30_000,
      ...config,
    };
  }

  public getState(): ConnectionState {
    return this.state;
  }

  public on<K extends keyof IMEventMap>(event: K, handler: (payload: IMEventMap[K]) => void): () => void {
    let set = this.listeners.get(event);
    if (!set) {
      set = new Set();
      this.listeners.set(event, set);
    }
    set.add(handler);
    return () => this.off(event, handler);
  }

  public off<K extends keyof IMEventMap>(event: K, handler: (payload: IMEventMap[K]) => void): void {
    this.listeners.get(event)?.delete(handler);
  }

  // login 建立 WebSocket 连接并执行 auth.login，自动开启心跳与断线重连。
  public async login(userId: string, userSig: string): Promise<{ session_id: string; policy: string }> {
    this.userId = userId;
    this.userSig = userSig;
    this.manualClosed = false;
    this.reconnectAttempts = 0;
    await this.openSocket();
    const res = await this.request<{ session_id: string; policy: string }>('auth.login', {
      user_id: userId,
      user_sig: userSig,
      platform: this.cfg.platform,
      device_id: this.cfg.deviceId || this.genId('d'),
    });
    this.setState('logged_in');
    this.startHeartbeat();
    return res;
  }

  public async logout(): Promise<void> {
    this.manualClosed = true;
    this.stopTimers();
    if (this.socket && this.state === 'logged_in') {
      try {
        await this.request('auth.logout', {});
      } catch {
        // 登出超时或已断连时忽略错误，直接关闭本地连接
      }
    }
    this.teardownSocket();
    this.setState('disconnected');
  }

  // sendMessage 发送单聊文本/富媒体/自定义消息（自动分配幂等 client_msg_id）。
  public sendMessage(params: {
    to: string;
    type: MsgType;
    content: Record<string, any>;
    clientMsgId?: string;
  }): Promise<{ msg_id: string; msg_seq: number; created_at: string; duplicate?: boolean }> {
    return this.request('c2c.send', {
      to: params.to,
      type: params.type,
      content: params.content,
      client_msg_id: params.clientMsgId || this.genId('c'),
    });
  }

  // uploadAndSendMedia 封装完整富媒体发送链路：media.prepare -> 直传 OSS -> media.finish -> c2c.send。
  public async uploadAndSendMedia(params: {
    to: string;
    msgType: MsgType.Image | MsgType.Sound | MsgType.Video | MsgType.File;
    mediaType: 'image' | 'sound' | 'video' | 'file';
    filename: string;
    mime: string;
    size: number;
    data: ArrayBuffer | Blob | Uint8Array | string;
    extraMeta?: { width?: number; height?: number; duration?: number; name?: string };
    clientMsgId?: string;
  }): Promise<{ msg_id: string; msg_seq: number; url: string; created_at: string }> {
    if (!this.cfg.transport.uploadPut) {
      throw new IMError(3003, 'transport adapter does not implement uploadPut');
    }
    const prep = await this.request<{
      object_key: string;
      upload_url: string;
      headers?: Record<string, string>;
    }>('media.prepare', {
      media_type: params.mediaType,
      filename: params.filename,
      mime: params.mime,
      size: params.size,
    });
    await this.cfg.transport.uploadPut(prep.upload_url, params.data, prep.headers || { 'Content-Type': params.mime });
    const fin = await this.request<{ object_key: string; url: string; size: number; mime: string }>('media.finish', {
      object_key: prep.object_key,
      size: params.size,
      width: params.extraMeta?.width,
      height: params.extraMeta?.height,
      duration: params.extraMeta?.duration,
    });
    const sendRes = await this.sendMessage({
      to: params.to,
      type: params.msgType,
      clientMsgId: params.clientMsgId,
      content: {
        url: fin.url,
        object_key: fin.object_key,
        mime: fin.mime,
        size: fin.size,
        ...params.extraMeta,
      },
    });
    return { ...sendRes, url: fin.url };
  }

  public roamMessages(params: {
    peer: string;
    lastSeq?: number;
    count?: number;
    direction?: 'older' | 'newer';
  }): Promise<{ peer: string; messages: C2CMessage[]; has_more: boolean }> {
    return this.request('c2c.roam', {
      peer: params.peer,
      last_seq: params.lastSeq ?? 0,
      count: params.count ?? 20,
      direction: params.direction ?? 'older',
    });
  }

  public revokeMessage(msgId: string): Promise<{ msg_id: string; msg_seq: number; revoked_at: string }> {
    return this.request('c2c.revoke', { msg_id: msgId });
  }

  public markC2CRead(peer: string, readSeq: number): Promise<{ peer: string; read_seq: number }> {
    return this.request('c2c.read', { peer, read_seq: readSeq });
  }

  public getConversationList(limit = 20, cursor = ''): Promise<{
    conversations: ConversationItem[];
    next_cursor?: string;
    has_more: boolean;
    unread_total: number;
  }> {
    return this.request('conv.list', { limit, cursor });
  }

  public pinConversation(convId: string, enabled: boolean): Promise<ConversationItem> {
    return this.request('conv.pin', { conv_id: convId, enabled });
  }

  public muteConversation(convId: string, enabled: boolean): Promise<ConversationItem> {
    return this.request('conv.mute', { conv_id: convId, enabled });
  }

  public deleteConversation(convId: string): Promise<{ conv_id: string; deleted: boolean }> {
    return this.request('conv.delete', { conv_id: convId });
  }

  public clearConversationUnread(convId: string): Promise<ConversationItem> {
    return this.request('conv.read', { conv_id: convId });
  }

  public async syncPull(updatedAfter?: string, limit = 100): Promise<{
    conversations: ConversationItem[];
    server_time: string;
    next_updated_after?: string;
    has_more: boolean;
    unread_total: number;
  }> {
    const res = await this.request<{
      conversations: ConversationItem[];
      server_time: string;
      next_updated_after?: string;
      has_more: boolean;
      unread_total: number;
    }>('sync.pull', { updated_after: updatedAfter ?? this.lastSyncCursor, limit });
    this.lastSyncCursor = res.next_updated_after || res.server_time || this.lastSyncCursor;
    this.emit('syncCompleted', {
      conversations: res.conversations,
      unread_total: res.unread_total,
      server_time: res.server_time,
    });
    return res;
  }

  public getProfiles(userIds: string[]): Promise<{ profiles: UserProfile[] }> {
    return this.request('profile.get', { user_ids: userIds });
  }

  public setProfile(profile: Partial<Omit<UserProfile, 'user_id' | 'updated_at'>>): Promise<UserProfile> {
    return this.request('profile.set', profile);
  }

  public addFriend(toUserId: string, message = '', remark = ''): Promise<FriendRequestItem> {
    return this.request('friend.add', { to_user_id: toUserId, message, remark });
  }

  public respondFriend(requestId: string, action: 'accept' | 'reject', remark = ''): Promise<any> {
    return this.request('friend.response', { request_id: requestId, action, remark });
  }

  public deleteFriend(peerId: string): Promise<{ peer_id: string; deleted: boolean }> {
    return this.request('friend.delete', { peer_id: peerId });
  }

  public getFriendList(limit = 50, cursor = ''): Promise<{ friends: RelationItem[]; next_cursor: string; has_more: boolean }> {
    return this.request('friend.list', { limit, cursor });
  }

  public getFriendApplications(status: 'pending' | 'all' = 'pending', limit = 50): Promise<{ applications: FriendRequestItem[] }> {
    return this.request('friend.application.list', { status, limit });
  }

  public addBlacklist(peerId: string): Promise<{ peer_id: string; blocked: boolean }> {
    return this.request('blacklist.add', { peer_id: peerId });
  }

  public removeBlacklist(peerId: string): Promise<{ peer_id: string; blocked: boolean }> {
    return this.request('blacklist.remove', { peer_id: peerId });
  }

  public getBlacklist(limit = 50, cursor = ''): Promise<{ blacklist: RelationItem[]; next_cursor: string; has_more: boolean }> {
    return this.request('blacklist.list', { limit, cursor });
  }

  // avInvite 发起音视频呼叫；服务端创建媒体房、签发主叫 Token，并向被叫下行 push.av.invite。
  public avInvite(params: {
    callees: string[];
    mediaType: 'audio' | 'video';
    timeoutSec?: number;
    extra?: Record<string, any>;
  }): Promise<{
    call_id: string;
    media_type: string;
    room_id: string;
    token: string;
    timeout_sec: number;
    timeout_at: string;
  }> {
    return this.request('av.invite', {
      callees: params.callees,
      media_type: params.mediaType,
      timeout_sec: params.timeoutSec ?? 60,
      extra: params.extra || {},
    });
  }

  // avAccept 被叫接听，返回媒体房 Token 并通知主叫 push.av.accepted。
  public avAccept(callId: string): Promise<{
    call_id: string;
    room_id: string;
    token: string;
    media_type: string;
    caller: string;
  }> {
    return this.request('av.accept', { call_id: callId });
  }

  // avReject 被叫拒绝，主叫将收到 push.av.rejected。
  public avReject(callId: string): Promise<{ call_id: string; state: string }> {
    return this.request('av.reject', { call_id: callId });
  }

  // avCancel 主叫在无人接通前取消呼叫，被叫将收到 push.av.canceled。
  public avCancel(callId: string): Promise<{ call_id: string; state: string }> {
    return this.request('av.cancel', { call_id: callId });
  }

  // avHangup 接通后任一方挂断，其余参与方将收到 push.av.hangup。
  public avHangup(callId: string): Promise<{ call_id: string; state: string }> {
    return this.request('av.hangup', { call_id: callId });
  }

  // onAppForeground 供小程序 onShow / 页面 visibilitychange 调用，快速探测或重连。
  public onAppForeground(): void {
    if (this.manualClosed || !this.userId) {
      return;
    }
    if (this.state === 'logged_in') {
      this.request('ping', {}).catch(() => this.scheduleReconnect());
    } else if (this.state === 'disconnected') {
      this.scheduleReconnect(100);
    }
  }

  private openSocket(): Promise<void> {
    this.teardownSocket();
    this.setState('connecting');
    return new Promise((resolve, reject) => {
      let settled = false;
      const sock = this.cfg.transport.connect(this.cfg.wsUrl);
      this.socket = sock;

      sock.onOpen(() => {
        if (!settled) {
          settled = true;
          this.setState('connected');
          resolve();
        }
      });

      sock.onMessage((raw) => this.handleRawFrame(raw));

      sock.onError((err) => {
        if (!settled) {
          settled = true;
          reject(err instanceof Error ? err : new Error(String(err)));
        }
      });

      sock.onClose(() => {
        this.stopHeartbeat();
        this.rejectAllPending(new IMError(9000, 'connection closed'));
        if (this.state !== 'kicked') {
          this.setState('disconnected');
        }
        if (!this.manualClosed && this.state !== 'kicked') {
          this.scheduleReconnect();
        }
      });
    });
  }

  private handleRawFrame(raw: string): void {
    let frame: ProtocolFrame;
    try {
      frame = JSON.parse(raw);
    } catch {
      return;
    }
    if (frame.req_id && this.pending.has(frame.req_id)) {
      const p = this.pending.get(frame.req_id)!;
      this.pending.delete(frame.req_id);
      clearTimeout(p.timer);
      if ((frame.code ?? 0) === 0) {
        p.resolve(frame.body);
      } else {
        p.reject(new IMError(frame.code ?? 9000, frame.msg || 'request failed'));
      }
      return;
    }

    switch (frame.cmd) {
      case 'push.c2c.msg':
        this.emit('message', frame.body);
        break;
      case 'push.c2c.revoke':
        this.emit('revoke', frame.body);
        break;
      case 'push.c2c.read':
        this.emit('read', frame.body);
        break;
      case 'push.conv.update':
        this.emit('convUpdate', frame.body);
        break;
      case 'push.friend.request':
        this.emit('friendRequest', frame.body);
        break;
      case 'push.friend.added':
        this.emit('friendAdded', frame.body);
        break;
      case 'push.auth.kick':
        this.manualClosed = true;
        this.stopTimers();
        this.setState('kicked');
        this.request('auth.kick_ack', {}).catch(() => undefined);
        this.emit('kicked', frame.body || { reason: 'kicked' });
        break;
      default:
        // 音视频信令一族统一透传为 avEvent，事件子类型取 cmd 后缀（invite/accepted/...）。
        if (frame.cmd.startsWith('push.av.')) {
          const payload: AVSignalEvent = {
            event: frame.cmd.slice('push.av.'.length),
            ...(frame.body || {}),
          };
          this.emit('avEvent', payload);
        }
        break;
    }
  }

  private request<T>(cmd: string, body: any): Promise<T> {
    if (!this.socket) {
      return Promise.reject(new IMError(1003, 'socket not connected'));
    }
    const reqId = this.genId('r');
    const frame: ProtocolFrame = {
      ver: 1,
      cmd,
      req_id: reqId,
      sdk_app_id: this.cfg.sdkAppId,
      user_id: this.userId || undefined,
      body,
    };
    return new Promise<T>((resolve, reject) => {
      const timer = setTimeout(() => {
        this.pending.delete(reqId);
        reject(new IMError(9000, `request timeout: ${cmd}`));
      }, this.cfg.requestTimeoutMs);

      this.pending.set(reqId, { resolve, reject, timer });
      try {
        this.socket!.send(JSON.stringify(frame));
      } catch (err) {
        clearTimeout(timer);
        this.pending.delete(reqId);
        reject(err instanceof Error ? err : new Error(String(err)));
      }
    });
  }

  private startHeartbeat(): void {
    this.stopHeartbeat();
    this.heartbeatTimer = setInterval(() => {
      if (this.state !== 'logged_in') return;
      this.request('ping', {}).catch(() => {
        this.teardownSocket();
        this.scheduleReconnect();
      });
    }, this.cfg.heartbeatIntervalMs);
  }

  private stopHeartbeat(): void {
    if (this.heartbeatTimer) {
      clearInterval(this.heartbeatTimer);
      this.heartbeatTimer = null;
    }
  }

  private stopTimers(): void {
    this.stopHeartbeat();
    if (this.reconnectTimer) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
  }

  private scheduleReconnect(overrideMs?: number): void {
    if (this.manualClosed || this.reconnectTimer || !this.userId) {
      return;
    }
    const delay =
      overrideMs ??
      Math.min(1000 * Math.pow(2, this.reconnectAttempts), this.cfg.maxReconnectDelayMs);
    this.reconnectAttempts++;
    this.reconnectTimer = setTimeout(async () => {
      this.reconnectTimer = null;
      if (this.manualClosed) return;
      try {
        await this.login(this.userId, this.userSig);
        // 重连成功后执行增量会话同步，防止断网期间丢失下行帧
        await this.syncPull().catch(() => undefined);
      } catch {
        this.scheduleReconnect();
      }
    }, delay);
  }

  private teardownSocket(): void {
    if (this.socket) {
      try {
        this.socket.close();
      } catch {
        // 忽略关闭异常
      }
      this.socket = null;
    }
  }

  private rejectAllPending(err: Error): void {
    for (const [, p] of this.pending) {
      clearTimeout(p.timer);
      p.reject(err);
    }
    this.pending.clear();
  }

  private setState(next: ConnectionState): void {
    if (this.state !== next) {
      this.state = next;
      this.emit('stateChange', next);
    }
  }

  private emit<K extends keyof IMEventMap>(event: K, payload: IMEventMap[K]): void {
    this.listeners.get(event)?.forEach((fn) => {
      try {
        fn(payload);
      } catch {
        // 避免业务监听异常中断底层读循环
      }
    });
  }

  private genId(prefix: string): string {
    this.seqCounter = (this.seqCounter + 1) % 1_000_000;
    return `${prefix}_${Date.now().toString(36)}_${this.seqCounter}_${Math.random().toString(36).slice(2, 8)}`;
  }
}
