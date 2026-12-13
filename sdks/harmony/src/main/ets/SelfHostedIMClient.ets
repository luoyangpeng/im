import { webSocket } from '@kit.NetworkKit';
import { http } from '@kit.NetworkKit';
import { BusinessError } from '@kit.BasicServicesKit';

/**
 * JsonObject 为协议 JSON 对象的统一载体。
 * ArkTS 不支持索引签名 `{ [k: string]: T }`，按官方迁移指南以 Record<string, Object> 承载动态键值。
 */
export type JsonObject = Record<string, Object>;

/** 客户端连接状态。 */
export enum ConnectionState {
  Disconnected,
  Connecting,
  Connected,
  LoggedIn,
  Kicked
}

/** 消息类型常量（与服务端协议一致）。 */
export class MsgType {
  static readonly TEXT: number = 1;
  static readonly IMAGE: number = 2;
  static readonly SOUND: number = 3;
  static readonly VIDEO: number = 4;
  static readonly FILE: number = 5;
  static readonly LOCATION: number = 6;
  static readonly FACE: number = 7;
  static readonly CUSTOM: number = 8;
}

/** 异步请求回调（所有回调均在 SDK 事件线程触发，UI 更新请自行切主线程，ArkUI 状态变量直接赋值即可）。 */
export interface IMCallback {
  onSuccess(data: JsonObject): void;

  onError(code: number, message: string): void;
}

/**
 * 服务端下行事件监听器。
 * ArkTS 接口不支持默认方法体，故以空实现基类提供「按需重写」能力。
 */
export class IMEventListener {
  onStateChanged(state: ConnectionState): void {
  }

  onC2CMessage(msg: JsonObject): void {
  }

  onC2CRevoke(event: JsonObject): void {
  }

  onC2CRead(event: JsonObject): void {
  }

  onConversationUpdate(event: JsonObject): void {
  }

  onFriendRequest(event: JsonObject): void {
  }

  onFriendAdded(event: JsonObject): void {
  }

  onKicked(reason: string): void {
  }

  onSyncCompleted(resp: JsonObject): void {
  }

  /**
   * 音视频信令下行事件（push.av.* 统一入口，body 内 event 字段标识子类型：
   * invite / accepted / rejected / canceled / hangup / timeout / busy / accepted_by_other）。
   */
  onAVSignal(event: JsonObject): void {
  }
}

/** asObj 安全地把 JSON 值读取为对象（缺失时给空对象）。 */
export function asObj(v: Object | null | undefined): JsonObject {
  if (v === null || v === undefined) {
    const empty: JsonObject = {};
    return empty;
  }
  return v as JsonObject;
}

/** asArr 安全地把 JSON 值读取为对象数组（缺失时给空数组）。 */
export function asArr(v: Object | null | undefined): Array<JsonObject> {
  if (v === null || v === undefined) {
    return [];
  }
  return v as Array<JsonObject>;
}

/** asStr 安全地把 JSON 值读取为字符串（缺失时给空串）。 */
export function asStr(v: Object | null | undefined): string {
  if (v === null || v === undefined) {
    return '';
  }
  return v as string;
}

/** asNum 安全地把 JSON 值读取为数字（缺失时给 0）。 */
export function asNum(v: Object | null | undefined): number {
  if (v === null || v === undefined) {
    return 0;
  }
  return v as number;
}

/** asBool 安全地把 JSON 值读取为布尔（缺失时给 false）。 */
export function asBool(v: Object | null | undefined): boolean {
  if (v === null || v === undefined) {
    return false;
  }
  return v as boolean;
}

class PendingReq {
  callback: IMCallback;
  timer: number;

  constructor(callback: IMCallback, timer: number) {
    this.callback = callback;
    this.timer = timer;
  }
}

/**
 * SelfHostedIMClient 为 HarmonyOS 原生轻量自建 IM 客户端（对标 Android/iOS SDK 同构 API）。
 * 基于 @kit.NetworkKit 的 WebSocket 与 Http（零第三方依赖），内置 30s 心跳、指数退避重连与断网 sync.pull 补齐。
 */
export class SelfHostedIMClient {
  private readonly wsUrl: string;
  private readonly sdkAppId: string;
  private readonly deviceId: string;
  private readonly heartbeatIntervalMs: number;
  private readonly requestTimeoutMs: number;
  private readonly maxReconnectDelayMs: number = 30_000;

  private ws: webSocket.WebSocket | null = null;
  private readonly listeners: Set<IMEventListener> = new Set();
  private readonly pending: Map<string, PendingReq> = new Map();
  private state: ConnectionState = ConnectionState.Disconnected;
  private userId: string = '';
  private userSig: string = '';
  private manualClosed: boolean = false;
  private reconnectAttempts: number = 0;
  private reconnectTimer: number = -1;
  private heartbeatTimer: number = -1;
  private lastSyncCursor: string = '';
  private seqCounter: number = 0;
  private pendingLoginCallback: IMCallback | null = null;
  private reconnectLogin: boolean = false;

  constructor(wsUrl: string, sdkAppId: string, deviceId: string = '', heartbeatIntervalMs: number = 30_000,
    requestTimeoutMs: number = 10_000) {
    this.wsUrl = wsUrl;
    this.sdkAppId = sdkAppId;
    this.deviceId = deviceId.length > 0 ? deviceId : this.genId('harmony');
    this.heartbeatIntervalMs = heartbeatIntervalMs;
    this.requestTimeoutMs = requestTimeoutMs;
  }

  getState(): ConnectionState {
    return this.state;
  }

  addListener(listener: IMEventListener): void {
    this.listeners.add(listener);
  }

  removeListener(listener: IMEventListener): void {
    this.listeners.delete(listener);
  }

  // login 建立 WebSocket 连接并执行 auth.login，自动开启心跳与断线重连。
  login(userId: string, userSig: string, callback: IMCallback): void {
    this.userId = userId;
    this.userSig = userSig;
    this.manualClosed = false;
    this.reconnectAttempts = 0;
    this.reconnectLogin = false;
    this.pendingLoginCallback = callback;
    this.connectInternal();
  }

  logout(callback: IMCallback | null): void {
    this.manualClosed = true;
    this.stopTimers();
    if (this.ws !== null && this.state === ConnectionState.LoggedIn) {
      this.request('auth.logout', {}, {
        onSuccess: (_data: JsonObject) => {
        },
        onError: (_code: number, _message: string) => {
        }
      });
    }
    this.closeSocket();
    this.updateState(ConnectionState.Disconnected);
    if (callback !== null) {
      const empty: JsonObject = {};
      callback.onSuccess(empty);
    }
  }

  // ---------- 单聊消息 ----------

  sendC2CMessage(to: string, msgType: number, content: JsonObject, clientMsgId: string,
    callback: IMCallback): void {
    const body: JsonObject = {};
    body['to'] = to;
    body['type'] = msgType;
    body['content'] = content;
    body['client_msg_id'] = clientMsgId.length > 0 ? clientMsgId : this.genId('c');
    this.request('c2c.send', body, callback);
  }

  /**
   * 富媒体完整上传并发送：media.prepare -> Http PUT 直传 OSS -> media.finish -> c2c.send。
   */
  uploadAndSendMedia(to: string, msgType: number, mediaType: string, filename: string, mime: string,
    data: ArrayBuffer, extraMeta: JsonObject, callback: IMCallback): void {
    const prepBody: JsonObject = {};
    prepBody['media_type'] = mediaType;
    prepBody['filename'] = filename;
    prepBody['mime'] = mime;
    prepBody['size'] = data.byteLength;
    this.request('media.prepare', prepBody, {
      onSuccess: (prep: JsonObject) => {
        const uploadUrl = asStr(prep['upload_url']);
        const objectKey = asStr(prep['object_key']);
        this.uploadPut(uploadUrl, mime, data)
          .then(() => {
            const finBody: JsonObject = {};
            finBody['object_key'] = objectKey;
            finBody['size'] = data.byteLength;
            const width = asNum(extraMeta['width']);
            const height = asNum(extraMeta['height']);
            const duration = asNum(extraMeta['duration']);
            if (width > 0) {
              finBody['width'] = width;
            }
            if (height > 0) {
              finBody['height'] = height;
            }
            if (duration > 0) {
              finBody['duration'] = duration;
            }
            this.request('media.finish', finBody, {
              onSuccess: (fin: JsonObject) => {
                const content: JsonObject = {};
                content['url'] = asStr(fin['url']);
                content['object_key'] = objectKey;
                content['mime'] = mime;
                content['size'] = data.byteLength;
                if (width > 0) {
                  content['width'] = width;
                }
                if (height > 0) {
                  content['height'] = height;
                }
                this.sendC2CMessage(to, msgType, content, '', {
                  onSuccess: (sendData: JsonObject) => {
                    // 回传 content，供 Demo 用 ack 立即渲染本端图片气泡。
                    sendData['content'] = content;
                    callback.onSuccess(sendData);
                  },
                  onError: (code: number, message: string) => {
                    callback.onError(code, message);
                  }
                });
              },
              onError: (code: number, message: string) => {
                callback.onError(code, message);
              }
            });
          })
          .catch((err: Error) => {
            callback.onError(3003, err.message);
          });
      },
      onError: (code: number, message: string) => {
        callback.onError(code, message);
      }
    });
  }

  roamMessages(peer: string, lastSeq: number, count: number, direction: string, callback: IMCallback): void {
    const body: JsonObject = {};
    body['peer'] = peer;
    body['last_seq'] = lastSeq;
    body['count'] = count;
    body['direction'] = direction;
    this.request('c2c.roam', body, callback);
  }

  revokeMessage(msgId: string, callback: IMCallback): void {
    const body: JsonObject = {};
    body['msg_id'] = msgId;
    this.request('c2c.revoke', body, callback);
  }

  markC2CRead(peer: string, readSeq: number, callback: IMCallback): void {
    const body: JsonObject = {};
    body['peer'] = peer;
    body['read_seq'] = readSeq;
    this.request('c2c.read', body, callback);
  }

  // ---------- 会话 ----------

  getConversationList(limit: number, cursor: string, callback: IMCallback): void {
    const body: JsonObject = {};
    body['limit'] = limit;
    body['cursor'] = cursor;
    this.request('conv.list', body, callback);
  }

  deleteConversation(convId: string, callback: IMCallback): void {
    const body: JsonObject = {};
    body['conv_id'] = convId;
    this.request('conv.delete', body, callback);
  }

  /**
   * 断网/重连后的增量会话同步；完成后以 onSyncCompleted 事件下发结果。
   */
  syncPull(limit: number, callback: IMCallback): void {
    const body: JsonObject = {};
    body['updated_after'] = this.lastSyncCursor;
    body['limit'] = limit;
    this.request('sync.pull', body, {
      onSuccess: (data: JsonObject) => {
        const nextCursor = asStr(data['next_updated_after']);
        const serverTime = asStr(data['server_time']);
        if (nextCursor.length > 0) {
          this.lastSyncCursor = nextCursor;
        } else if (serverTime.length > 0) {
          this.lastSyncCursor = serverTime;
        }
        const evt: JsonObject = {};
        evt['conversations'] = asArr(data['conversations']);
        evt['unread_total'] = asNum(data['unread_total']);
        evt['server_time'] = serverTime;
        this.listeners.forEach((l: IMEventListener) => {
          l.onSyncCompleted(evt);
        });
        callback.onSuccess(data);
      },
      onError: (code: number, message: string) => {
        callback.onError(code, message);
      }
    });
  }

  // ---------- 资料与关系链 ----------

  addFriend(toUserId: string, message: string, remark: string, callback: IMCallback): void {
    const body: JsonObject = {};
    body['to_user_id'] = toUserId;
    body['message'] = message;
    body['remark'] = remark;
    this.request('friend.add', body, callback);
  }

  respondFriend(requestId: string, action: string, remark: string, callback: IMCallback): void {
    const body: JsonObject = {};
    body['request_id'] = requestId;
    body['action'] = action;
    body['remark'] = remark;
    this.request('friend.response', body, callback);
  }

  deleteFriend(peerId: string, callback: IMCallback): void {
    const body: JsonObject = {};
    body['peer_id'] = peerId;
    this.request('friend.delete', body, callback);
  }

  getFriendList(limit: number, cursor: string, callback: IMCallback): void {
    const body: JsonObject = {};
    body['limit'] = limit;
    body['cursor'] = cursor;
    this.request('friend.list', body, callback);
  }

  /** 查询发给当前用户的好友申请列表；status 取 pending / all。 */
  getFriendApplications(status: string, limit: number, callback: IMCallback): void {
    const body: JsonObject = {};
    body['status'] = status;
    body['limit'] = limit;
    this.request('friend.application.list', body, callback);
  }

  // ---------- 音视频通话信令（av.*） ----------

  /**
   * 发起音视频呼叫；服务端创建媒体房、签发主叫 Token，并向被叫下行 push.av.invite。
   */
  avInvite(callees: Array<string>, mediaType: string, timeoutSec: number, extra: JsonObject,
    callback: IMCallback): void {
    const body: JsonObject = {};
    body['callees'] = callees;
    body['media_type'] = mediaType;
    body['timeout_sec'] = timeoutSec;
    body['extra'] = extra;
    this.request('av.invite', body, callback);
  }

  /** 被叫接听，返回媒体房 Token 并通知主叫 push.av.accepted。 */
  avAccept(callId: string, callback: IMCallback): void {
    const body: JsonObject = {};
    body['call_id'] = callId;
    this.request('av.accept', body, callback);
  }

  /** 被叫拒绝，主叫将收到 push.av.rejected。 */
  avReject(callId: string, callback: IMCallback): void {
    const body: JsonObject = {};
    body['call_id'] = callId;
    this.request('av.reject', body, callback);
  }

  /** 主叫在无人接通前取消呼叫，被叫将收到 push.av.canceled。 */
  avCancel(callId: string, callback: IMCallback): void {
    const body: JsonObject = {};
    body['call_id'] = callId;
    this.request('av.cancel', body, callback);
  }

  /** 接通后任一方挂断，其余参与方将收到 push.av.hangup。 */
  avHangup(callId: string, callback: IMCallback): void {
    const body: JsonObject = {};
    body['call_id'] = callId;
    this.request('av.hangup', body, callback);
  }

  /** onAppForeground 供 Ability onForeground 调用：快速探测心跳并对已断开的连接立即重连。 */
  onAppForeground(): void {
    if (this.manualClosed || this.userId.length === 0) {
      return;
    }
    if (this.state === ConnectionState.LoggedIn) {
      this.request('ping', {}, {
        onSuccess: (_data: JsonObject) => {
        },
        onError: (_code: number, _message: string) => {
        }
      });
    } else if (this.state === ConnectionState.Disconnected) {
      this.scheduleReconnect(100);
    }
  }

  // ---------- 连接生命周期（内部实现） ----------

  private connectInternal(): void {
    this.closeSocket();
    this.updateState(ConnectionState.Connecting);
    const ws = webSocket.createWebSocket();
    this.ws = ws;
    ws.on('open', (_err: BusinessError, _value: Object) => {
      this.onWsOpen();
    });
    ws.on('message', (_err: BusinessError, value: string | ArrayBuffer) => {
      if (typeof value === 'string') {
        this.handleFrame(value);
      }
    });
    ws.on('close', (_err: BusinessError, _value: webSocket.CloseResult) => {
      this.onDisconnected('closed');
    });
    ws.on('error', (_err: BusinessError) => {
      this.onDisconnected('error');
    });
    ws.connect(this.wsUrl, (err: BusinessError, value: boolean) => {
      if (err || !value) {
        this.onDisconnected('connect failed');
      }
    });
  }

  private onWsOpen(): void {
    this.reconnectAttempts = 0;
    this.updateState(ConnectionState.Connected);
    if (this.userId.length === 0) {
      return;
    }
    const body: JsonObject = {};
    body['user_id'] = this.userId;
    body['user_sig'] = this.userSig;
    body['platform'] = 'harmony';
    body['device_id'] = this.deviceId;
    this.request('auth.login', body, {
      onSuccess: (data: JsonObject) => {
        this.updateState(ConnectionState.LoggedIn);
        this.startHeartbeat();
        const cb = this.pendingLoginCallback;
        this.pendingLoginCallback = null;
        if (cb !== null) {
          cb.onSuccess(data);
        }
        // 重连成功后执行增量会话同步，防止断网期间丢失下行帧
        if (this.reconnectLogin) {
          this.reconnectLogin = false;
          this.syncPull(100, {
            onSuccess: (_d: JsonObject) => {
            },
            onError: (_c: number, _m: string) => {
            }
          });
        }
      },
      onError: (code: number, message: string) => {
        const cb = this.pendingLoginCallback;
        this.pendingLoginCallback = null;
        if (cb !== null) {
          cb.onError(code, message);
        }
        this.closeSocket();
        this.scheduleReconnect();
      }
    });
  }

  private handleFrame(raw: string): void {
    let frame: JsonObject;
    try {
      frame = JSON.parse(raw) as JsonObject;
    } catch (_e) {
      return;
    }
    const reqId = asStr(frame['req_id']);
    if (reqId.length > 0 && this.pending.has(reqId)) {
      const p = this.pending.get(reqId);
      if (p !== undefined) {
        this.pending.delete(reqId);
        clearTimeout(p.timer);
        const code = asNum(frame['code']);
        if (code === 0) {
          p.callback.onSuccess(asObj(frame['body']));
        } else {
          const msg = asStr(frame['msg']);
          p.callback.onError(code, msg.length > 0 ? msg : 'request failed');
        }
      }
      return;
    }

    const cmd = asStr(frame['cmd']);
    const body = asObj(frame['body']);
    switch (cmd) {
      case 'push.c2c.msg':
        this.listeners.forEach((l: IMEventListener) => {
          l.onC2CMessage(body);
        });
        break;
      case 'push.c2c.revoke':
        this.listeners.forEach((l: IMEventListener) => {
          l.onC2CRevoke(body);
        });
        break;
      case 'push.c2c.read':
        this.listeners.forEach((l: IMEventListener) => {
          l.onC2CRead(body);
        });
        break;
      case 'push.conv.update':
        this.listeners.forEach((l: IMEventListener) => {
          l.onConversationUpdate(body);
        });
        break;
      case 'push.friend.request':
        this.listeners.forEach((l: IMEventListener) => {
          l.onFriendRequest(body);
        });
        break;
      case 'push.friend.added':
        this.listeners.forEach((l: IMEventListener) => {
          l.onFriendAdded(body);
        });
        break;
      case 'push.auth.kick':
        this.manualClosed = true;
        this.stopTimers();
        this.updateState(ConnectionState.Kicked);
        this.request('auth.kick_ack', {}, {
          onSuccess: (_d: JsonObject) => {
          },
          onError: (_c: number, _m: string) => {
          }
        });
        this.listeners.forEach((l: IMEventListener) => {
          const reason = asStr(body['reason']);
          l.onKicked(reason.length > 0 ? reason : 'kicked');
        });
        break;
      default:
        // 音视频信令一族统一透传，事件子类型取 cmd 后缀（invite/accepted/...）。
        if (cmd.startsWith('push.av.')) {
          body['event'] = cmd.substring('push.av.'.length);
          this.listeners.forEach((l: IMEventListener) => {
            l.onAVSignal(body);
          });
        }
        break;
    }
  }

  private request(cmd: string, body: JsonObject, callback: IMCallback): void {
    const ws = this.ws;
    if (ws === null) {
      callback.onError(1003, 'socket not connected');
      return;
    }
    const reqId = this.genId('r');
    const timer = setTimeout(() => {
      this.pending.delete(reqId);
      callback.onError(9000, `request timeout: ${cmd}`);
    }, this.requestTimeoutMs);
    this.pending.set(reqId, new PendingReq(callback, timer));

    const frame: JsonObject = {};
    frame['ver'] = 1;
    frame['cmd'] = cmd;
    frame['req_id'] = reqId;
    frame['sdk_app_id'] = this.sdkAppId;
    if (this.userId.length > 0) {
      frame['user_id'] = this.userId;
    }
    frame['body'] = body;
    let text: string;
    try {
      text = JSON.stringify(frame);
    } catch (_e) {
      clearTimeout(timer);
      this.pending.delete(reqId);
      callback.onError(1002, 'frame encode failed');
      return;
    }
    try {
      ws.send(text, (err: BusinessError, value: boolean) => {
        if (err || !value) {
          const p = this.pending.get(reqId);
          if (p !== undefined) {
            this.pending.delete(reqId);
            clearTimeout(p.timer);
            p.callback.onError(9000, `send failed: ${cmd}`);
          }
        }
      });
    } catch (_e) {
      const p = this.pending.get(reqId);
      if (p !== undefined) {
        this.pending.delete(reqId);
        clearTimeout(p.timer);
      }
      callback.onError(9000, `send exception: ${cmd}`);
    }
  }

  private uploadPut(url: string, mime: string, data: ArrayBuffer): Promise<void> {
    return new Promise<void>((resolve: () => void, reject: (err: Error) => void) => {
      const httpRequest = http.createHttp();
      const header: JsonObject = {};
      header['Content-Type'] = mime;
      const options: http.HttpRequestOptions = {
        method: http.RequestMethod.PUT,
        header: header,
        extraData: data,
        connectTimeout: 30_000,
        readTimeout: 30_000
      };
      httpRequest.request(url, options, (err: BusinessError, resp: http.HttpResponse) => {
        httpRequest.destroy();
        if (err) {
          reject(new Error(`upload http error ${err.code}`));
          return;
        }
        if (resp.responseCode >= 200 && resp.responseCode < 300) {
          resolve();
        } else {
          reject(new Error(`upload http ${resp.responseCode}`));
        }
      });
    });
  }

  private startHeartbeat(): void {
    this.stopHeartbeat();
    this.heartbeatTimer = setInterval(() => {
      if (this.state !== ConnectionState.LoggedIn) {
        return;
      }
      this.request('ping', {}, {
        onSuccess: (_d: JsonObject) => {
        },
        onError: (_c: number, _m: string) => {
          this.closeSocket();
          this.onDisconnected('heartbeat failed');
        }
      });
    }, this.heartbeatIntervalMs);
  }

  private stopHeartbeat(): void {
    if (this.heartbeatTimer >= 0) {
      clearInterval(this.heartbeatTimer);
      this.heartbeatTimer = -1;
    }
  }

  private stopTimers(): void {
    this.stopHeartbeat();
    if (this.reconnectTimer >= 0) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = -1;
    }
  }

  private scheduleReconnect(overrideMs?: number): void {
    if (this.manualClosed || this.reconnectTimer >= 0 || this.userId.length === 0) {
      return;
    }
    const delay = overrideMs ?? Math.min(1000 * Math.pow(2, this.reconnectAttempts), this.maxReconnectDelayMs);
    this.reconnectAttempts++;
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = -1;
      if (this.manualClosed) {
        return;
      }
      // 重连沿用已保存的凭据重新登录
      this.reconnectLogin = true;
      this.connectInternal();
    }, delay);
  }

  private onDisconnected(reason: string): void {
    console.info(`[SelfHostedIM] disconnected: ${reason}`);
    this.stopHeartbeat();
    this.failAllPending('connection closed');
    if (this.state !== ConnectionState.Kicked) {
      this.updateState(ConnectionState.Disconnected);
    }
    if (!this.manualClosed && this.state !== ConnectionState.Kicked) {
      this.scheduleReconnect();
    }
  }

  private closeSocket(): void {
    const ws = this.ws;
    this.ws = null;
    if (ws !== null) {
      try {
        ws.close((_err: BusinessError, _value: boolean) => {
        });
      } catch (_e) {
        // 忽略关闭异常
      }
    }
  }

  private failAllPending(message: string): void {
    this.pending.forEach((p: PendingReq) => {
      clearTimeout(p.timer);
      p.callback.onError(9000, message);
    });
    this.pending.clear();
  }

  private updateState(next: ConnectionState): void {
    if (this.state !== next) {
      this.state = next;
      this.listeners.forEach((l: IMEventListener) => {
        l.onStateChanged(next);
      });
    }
  }

  private genId(prefix: string): string {
    this.seqCounter = (this.seqCounter + 1) % 1_000_000;
    return `${prefix}_${Date.now().toString(36)}_${this.seqCounter}_${Math.random().toString(36).slice(2, 8)}`;
  }
}
