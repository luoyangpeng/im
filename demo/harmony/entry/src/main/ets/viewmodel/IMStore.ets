import {
  SelfHostedIMClient,
  IMEventListener,
  ConnectionState,
  MsgType,
  JsonObject,
  GenerateTestUserSig,
  asObj,
  asArr,
  asStr,
  asNum,
  asBool
} from '@selfhosted/im';
import { promptAction, router } from '@kit.ArkUI';

// ChatMsg 为聊天页消息模型（id 即 msg_id）。
export class ChatMsg {
  id: string = '';
  fromID: string = '';
  toID: string = '';
  seq: number = 0;
  msgType: number = 0;
  status: string = 'normal';
  createdAt: string = '';
  text: string = '';
  url: string = '';

  constructor(raw: JsonObject) {
    this.id = asStr(raw['msg_id']);
    this.fromID = asStr(raw['from_id']);
    this.toID = asStr(raw['to_id']);
    this.seq = asNum(raw['msg_seq']);
    this.msgType = asNum(raw['msg_type']);
    const status = asStr(raw['status']);
    this.status = status.length > 0 ? status : 'normal';
    this.createdAt = asStr(raw['created_at']);
    const content = asObj(raw['content']);
    this.text = asStr(content['text']);
    this.url = asStr(content['url']);
  }
}

// ConvItem 为会话列表项模型（id 即 conv_id）。
export class ConvItem {
  id: string = '';
  peerID: string = '';
  preview: string = '';
  timeText: string = '';
  unread: number = 0;
  pinned: boolean = false;
  peerReadSeq: number = 0;
}

// FriendItem 为好友列表项模型。
export class FriendItem {
  peerID: string = '';

  constructor(peerID: string) {
    this.peerID = peerID;
  }
}

// AppItem 为好友申请模型。
export class AppItem {
  id: string = '';
  fromID: string = '';
  message: string = '';

  constructor(id: string, fromID: string, message: string) {
    this.id = id;
    this.fromID = fromID;
    this.message = message;
  }
}

// CallInfo 覆盖音视频通话 UI 状态机：idle / outgoing / incoming / inCall / ended。
export class CallInfo {
  phase: string = 'idle';
  callID: string = '';
  peer: string = '';
  mediaType: string = 'video';
  token: string = '';
  roomID: string = '';
  reason: string = '';
  startedAt: number = 0;
}

/** initialOf 取用户 ID 首字符作为头像占位。 */
export function initialOf(id: string): string {
  const s = id.startsWith('u_') ? id.substring(2) : id;
  return s.length > 0 ? s.substring(0, 1).toUpperCase() : '?';
}

/** formatMsgTime 聊天消息时间戳（HH:mm）。 */
export function formatMsgTime(iso: string): string {
  if (iso.length === 0) {
    return '';
  }
  let s = iso.replace(' ', 'T');
  if (!s.endsWith('Z') && !s.includes('+')) {
    s += 'Z';
  }
  s = s.replace(/\.(\d{3})\d+/, '.$1');
  const t = Date.parse(s);
  if (Number.isNaN(t)) {
    return '';
  }
  const d = new Date(t);
  return `${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
}

/** msgPreview 生成会话列表最后一条消息摘要。 */
export function msgPreview(summary: JsonObject | null): string {
  if (summary === null) {
    return '';
  }
  if (asStr(summary['status']) === 'revoked') {
    return '[消息已撤回]';
  }
  switch (asNum(summary['msg_type'])) {
    case MsgType.TEXT: {
      const t = asStr(summary['text']);
      return t.length > 0 ? t : '[文本]';
    }
    case MsgType.IMAGE:
      return '[图片]';
    case MsgType.SOUND:
      return '[语音]';
    case MsgType.VIDEO:
      return '[视频]';
    case MsgType.FILE:
      return '[文件]';
    case MsgType.LOCATION:
      return '[位置]';
    case MsgType.FACE:
      return '[表情]';
    default:
      return '[自定义消息]';
  }
}

function pad2(n: number): string {
  return n < 10 ? `0${n}` : `${n}`;
}

/** formatTime 解析服务端 UTC 时间，按本地时区展示「今天 HH:mm / 昨天 / MM-dd」。 */
export function formatTime(iso: string): string {
  if (iso.length === 0) {
    return '';
  }
  let s = iso.replace(' ', 'T');
  if (!s.endsWith('Z') && !s.includes('+')) {
    s += 'Z';
  }
  // ArkTS Date.parse 仅识别毫秒三位，裁掉微秒部分
  s = s.replace(/\.(\d{3})\d+/, '.$1');
  const t = Date.parse(s);
  if (Number.isNaN(t)) {
    return '';
  }
  const d = new Date(t);
  const now = new Date();
  const sameDay = d.getFullYear() === now.getFullYear() && d.getMonth() === now.getMonth()
    && d.getDate() === now.getDate();
  if (sameDay) {
    return `${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
  }
  const yesterday = new Date(now.getTime() - 86_400_000);
  const isYesterday = d.getFullYear() === yesterday.getFullYear() && d.getMonth() === yesterday.getMonth()
    && d.getDate() === yesterday.getDate();
  if (isYesterday) {
    return '昨天';
  }
  if (d.getFullYear() === now.getFullYear()) {
    return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`;
  }
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`;
}

function toast(message: string): void {
  promptAction.showToast({ message, duration: 2000 });
}

// IMStore 为全局状态层（@Observed 单例）：包装 SelfHostedIMClient，把事件桥接到可观测状态。
@Observed
export class IMStore {
  private static readonly inst: IMStore = new IMStore();

  static instance(): IMStore {
    return IMStore.inst;
  }

  client: SelfHostedIMClient | null = null;
  state: ConnectionState = ConnectionState.Disconnected;
  userId: string = '';
  conversations: Array<ConvItem> = [];
  unreadTotal: number = 0;
  msgMap: Map<string, Array<ChatMsg>> = new Map();
  peerReadSeq: Map<string, number> = new Map();
  roamDone: Map<string, boolean> = new Map();
  friends: Array<FriendItem> = [];
  applications: Array<AppItem> = [];
  call: CallInfo = new CallInfo();
  activePeer: string = '';

  // MARK: - 连接生命周期

  // login 本地签发测试 UserSig 并登录（仅 Demo 调试用，生产必须由业务服务端签发）。
  login(wsUrl: string, sdkAppID: string, userID: string, secret: string): void {
    if (this.state === ConnectionState.Connecting) {
      return;
    }
    const c = new SelfHostedIMClient(wsUrl, sdkAppID);
    c.addListener(new StoreListener(this));
    this.client = c;
    this.userId = userID;
    GenerateTestUserSig.sign(secret, sdkAppID, userID)
      .then((sig: string) => {
        c.login(userID, sig, {
          onSuccess: (_data: JsonObject) => {
            this.refreshConversations();
            this.loadFriends();
            this.loadApplications();
            c.syncPull(100, IMStore.noopCallback());
            toast(`欢迎，${userID}`);
            router.replaceUrl({ url: 'pages/MainPage' });
          },
          onError: (code: number, message: string) => {
            toast(`登录失败：[${code}] ${message}`);
          }
        });
      })
      .catch((err: Error) => {
        toast(`UserSig 签发失败：${err.message}`);
      });
  }

  logout(): void {
    const c = this.client;
    this.resetLocal();
    c?.logout(null);
    router.replaceUrl({ url: 'pages/LoginPage' });
  }

  private resetLocal(): void {
    this.client = null;
    this.state = ConnectionState.Disconnected;
    this.conversations = [];
    this.unreadTotal = 0;
    this.msgMap = new Map();
    this.peerReadSeq = new Map();
    this.roamDone = new Map();
    this.friends = [];
    this.applications = [];
    this.call = new CallInfo();
    this.activePeer = '';
  }

  onKicked(reason: string): void {
    const c = this.client;
    this.resetLocal();
    c?.logout(null);
    toast(`账号在他端登录（${reason}）`);
    router.replaceUrl({ url: 'pages/LoginPage' });
  }

  // MARK: - 会话

  refreshConversations(): void {
    this.client?.getConversationList(50, '', {
      onSuccess: (data: JsonObject) => {
        const list = asArr(data['conversations']).map((raw: JsonObject) => IMStore.makeConv(raw));
        this.conversations = IMStore.sortConvs(list);
        this.unreadTotal = asNum(data['unread_total']);
      },
      onError: (_code: number, _message: string) => {
      }
    });
  }

  upsertConversation(raw: JsonObject): void {
    const item = IMStore.makeConv(raw);
    const rest = this.conversations.filter((c: ConvItem) => c.id !== item.id);
    const next: Array<ConvItem> = [item, ...rest];
    this.conversations = IMStore.sortConvs(next);
    this.unreadTotal = asNum(raw['unread_total']);
  }

  onSyncCompleted(resp: JsonObject): void {
    const map: Map<string, ConvItem> = new Map();
    this.conversations.forEach((c: ConvItem) => {
      map.set(c.id, c);
    });
    asArr(resp['conversations']).forEach((raw: JsonObject) => {
      const item = IMStore.makeConv(raw);
      map.set(item.id, item);
    });
    const merged: Array<ConvItem> = [];
    map.forEach((v: ConvItem) => {
      merged.push(v);
    });
    this.conversations = IMStore.sortConvs(merged);
    this.unreadTotal = asNum(resp['unread_total']);
  }

  private static sortConvs(list: Array<ConvItem>): Array<ConvItem> {
    return list.sort((a: ConvItem, b: ConvItem) => {
      if (a.pinned !== b.pinned) {
        return a.pinned ? -1 : 1;
      }
      return a.timeText > b.timeText ? -1 : a.timeText < b.timeText ? 1 : 0;
    });
  }

  private static makeConv(raw: JsonObject): ConvItem {
    const item = new ConvItem();
    item.id = asStr(raw['conv_id']);
    item.peerID = asStr(raw['peer_id']);
    const summaryValue = raw['last_msg_summary'];
    item.preview = msgPreview(summaryValue === undefined ? null : asObj(summaryValue));
    const lastTime = asStr(raw['last_time']);
    item.timeText = lastTime.length > 0 ? lastTime : asStr(raw['updated_at']);
    item.unread = asNum(raw['unread']);
    item.pinned = asBool(raw['pinned']);
    item.peerReadSeq = asNum(raw['peer_read_seq']);
    return item;
  }

  // MARK: - 单聊消息

  messagesOf(peer: string): Array<ChatMsg> {
    return this.msgMap.get(peer) ?? [];
  }

  loadRoam(peer: string, lastSeq: number = 0): void {
    this.client?.roamMessages(peer, lastSeq, 20, 'older', {
      onSuccess: (data: JsonObject) => {
        const older = asArr(data['messages'])
          .map((raw: JsonObject) => new ChatMsg(raw))
          .reverse();
        const cur = this.messagesOf(peer);
        const seen = new Set<string>(cur.map((m: ChatMsg) => m.id));
        const fresh = older.filter((m: ChatMsg) => !seen.has(m.id));
        const next = new Map(this.msgMap);
        next.set(peer, [...fresh, ...cur]);
        this.msgMap = next;
        const done = new Map(this.roamDone);
        done.set(peer, !asBool(data['has_more']));
        this.roamDone = done;
        // 首屏时从会话同步对端已读游标
        const conv = this.conversations.find((c: ConvItem) => c.peerID === peer);
        if (conv !== undefined) {
          const seqMap = new Map(this.peerReadSeq);
          seqMap.set(peer, conv.peerReadSeq);
          this.peerReadSeq = seqMap;
        }
      },
      onError: (code: number, message: string) => {
        toast(`漫游加载失败：[${code}] ${message}`);
      }
    });
  }

  sendText(peer: string, text: string): void {
    const content: JsonObject = {};
    content['text'] = text;
    this.client?.sendC2CMessage(peer, MsgType.TEXT, content, '', {
      onSuccess: (data: JsonObject) => {
        // 当前连接不回显 push，用 c2c.send ack 立即补齐本端气泡。
        this.appendSelfFromAck(peer, data, MsgType.TEXT, content);
      },
      onError: (code: number, message: string) => {
        toast(`发送失败：[${code}] ${message}`);
      }
    });
  }

  sendImage(peer: string, data: ArrayBuffer, mime: string): void {
    const meta: JsonObject = {};
    this.client?.uploadAndSendMedia(peer, MsgType.IMAGE, 'image', `image_${Date.now()}.jpg`, mime, data, meta, {
      onSuccess: (data: JsonObject) => {
        const embedded = asObj(data['content']);
        const merged: JsonObject = {};
        merged['url'] = asStr(embedded['url']);
        merged['mime'] = asStr(embedded['mime']).length > 0 ? asStr(embedded['mime']) : mime;
        merged['size'] = embedded['size'];
        this.appendSelfFromAck(peer, data, MsgType.IMAGE, merged);
      },
      onError: (code: number, message: string) => {
        toast(`图片发送失败：[${code}] ${message}`);
      }
    });
  }

  // appendSelfFromAck 将发送 ack 写入本地消息列表（去重）。
  private appendSelfFromAck(peer: string, ack: JsonObject, msgType: number, content: JsonObject): void {
    const msgId = asStr(ack['msg_id']);
    if (msgId.length === 0) {
      return;
    }
    const list = this.messagesOf(peer);
    if (list.some((m: ChatMsg) => m.id === msgId)) {
      return;
    }
    const raw: JsonObject = {};
    raw['msg_id'] = msgId;
    raw['from_id'] = this.userId;
    raw['to_id'] = peer;
    raw['msg_seq'] = ack['msg_seq'];
    raw['msg_type'] = msgType;
    raw['status'] = 'normal';
    raw['created_at'] = asStr(ack['created_at']);
    raw['content'] = content;
    const m = new ChatMsg(raw);
    const next = new Map(this.msgMap);
    next.set(peer, [...list, m]);
    this.msgMap = next;
  }

  revoke(msgID: string): void {
    this.client?.revokeMessage(msgID, {
      onSuccess: (_data: JsonObject) => {
        this.markRevoked(msgID);
      },
      onError: (code: number, message: string) => {
        toast(`撤回失败：[${code}] ${message}`);
      }
    });
  }

  markRevoked(msgID: string): void {
    const next = new Map<string, Array<ChatMsg>>();
    this.msgMap.forEach((list: Array<ChatMsg>, peer: string) => {
      next.set(peer, list.map((m: ChatMsg) => {
        if (m.id === msgID) {
          const copy = new ChatMsg({});
          copy.id = m.id;
          copy.fromID = m.fromID;
          copy.toID = m.toID;
          copy.seq = m.seq;
          copy.msgType = m.msgType;
          copy.status = 'revoked';
          copy.createdAt = m.createdAt;
          copy.text = m.text;
          copy.url = m.url;
          return copy;
        }
        return m;
      }));
    });
    this.msgMap = next;
  }

  // markRead 上报已读游标（服务端联动清零会话未读并回执对端）。
  markRead(peer: string): void {
    const list = this.messagesOf(peer);
    const lastFromPeer = [...list].reverse().find((m: ChatMsg) => m.fromID === peer);
    if (lastFromPeer === undefined) {
      return;
    }
    this.client?.markC2CRead(peer, lastFromPeer.seq, IMStore.noopCallback());
  }

  // MARK: - 好友

  loadFriends(): void {
    this.client?.getFriendList(100, '', {
      onSuccess: (data: JsonObject) => {
        this.friends = asArr(data['friends']).map((raw: JsonObject) => new FriendItem(asStr(raw['peer_id'])));
      },
      onError: (_code: number, _message: string) => {
      }
    });
  }

  loadApplications(): void {
    this.client?.getFriendApplications('pending', 50, {
      onSuccess: (data: JsonObject) => {
        this.applications = asArr(data['applications']).map((raw: JsonObject) =>
          new AppItem(asStr(raw['request_id']), asStr(raw['from_id']), asStr(raw['message'])));
      },
      onError: (_code: number, _message: string) => {
      }
    });
  }

  addFriend(toUserID: string, message: string): void {
    this.client?.addFriend(toUserID, message, '', {
      onSuccess: (_data: JsonObject) => {
        toast('好友申请已发送');
      },
      onError: (code: number, message: string) => {
        toast(`申请失败：[${code}] ${message}`);
      }
    });
  }

  respondFriend(requestID: string, action: string): void {
    this.client?.respondFriend(requestID, action, '', {
      onSuccess: (_data: JsonObject) => {
        this.applications = this.applications.filter((a: AppItem) => a.id !== requestID);
        if (action === 'accept') {
          this.loadFriends();
        }
      },
      onError: (code: number, message: string) => {
        toast(`操作失败：[${code}] ${message}`);
      }
    });
  }

  removeFriend(peerID: string): void {
    this.client?.deleteFriend(peerID, {
      onSuccess: (_data: JsonObject) => {
        this.friends = this.friends.filter((f: FriendItem) => f.peerID !== peerID);
      },
      onError: (code: number, message: string) => {
        toast(`删除失败：[${code}] ${message}`);
      }
    });
  }

  // MARK: - 音视频通话信令

  startCall(peer: string, mediaType: string): void {
    const c = this.client;
    if (c === null || this.call.phase !== 'idle') {
      return;
    }
    const extra: JsonObject = {};
    c.avInvite([peer], mediaType, 60, extra, {
      onSuccess: (data: JsonObject) => {
        const next = new CallInfo();
        next.phase = 'outgoing';
        next.callID = asStr(data['call_id']);
        next.peer = peer;
        next.mediaType = mediaType;
        next.token = asStr(data['token']);
        next.roomID = asStr(data['room_id']);
        this.call = next;
      },
      onError: (code: number, message: string) => {
        toast(`呼叫失败：[${code}] ${message}`);
      }
    });
  }

  acceptCall(): void {
    const c = this.client;
    if (c === null || this.call.phase !== 'incoming') {
      return;
    }
    const callID = this.call.callID;
    c.avAccept(callID, {
      onSuccess: (data: JsonObject) => {
        const next = this.copyCall();
        next.phase = 'inCall';
        next.token = asStr(data['token']);
        next.roomID = asStr(data['room_id']);
        next.startedAt = Date.now();
        this.call = next;
      },
      onError: (code: number, message: string) => {
        toast(`接听失败：[${code}] ${message}`);
      }
    });
  }

  rejectCall(): void {
    if (this.call.phase !== 'incoming') {
      return;
    }
    this.client?.avReject(this.call.callID, IMStore.noopCallback());
    this.call = new CallInfo();
  }

  cancelCall(): void {
    if (this.call.phase !== 'outgoing') {
      return;
    }
    this.client?.avCancel(this.call.callID, IMStore.noopCallback());
    this.call = new CallInfo();
  }

  hangupCall(): void {
    if (this.call.phase !== 'inCall') {
      return;
    }
    this.client?.avHangup(this.call.callID, IMStore.noopCallback());
    this.call = new CallInfo();
  }

  // dismissCall 关闭通话结束页，回到空闲态。
  dismissCall(): void {
    this.call = new CallInfo();
  }

  private copyCall(): CallInfo {
    const next = new CallInfo();
    next.phase = this.call.phase;
    next.callID = this.call.callID;
    next.peer = this.call.peer;
    next.mediaType = this.call.mediaType;
    next.token = this.call.token;
    next.roomID = this.call.roomID;
    next.reason = this.call.reason;
    next.startedAt = this.call.startedAt;
    return next;
  }

  private endCallWithReason(reason: string): void {
    const next = this.copyCall();
    next.phase = 'ended';
    next.reason = reason;
    this.call = next;
  }

  handleAVSignal(e: JsonObject): void {
    const event = asStr(e['event']);
    const callID = asStr(e['call_id']);
    switch (event) {
      case 'invite':
        if (this.call.phase === 'idle') {
          const next = new CallInfo();
          next.phase = 'incoming';
          next.callID = callID;
          next.peer = asStr(e['caller']);
          const mt = asStr(e['media_type']);
          next.mediaType = mt.length > 0 ? mt : 'video';
          this.call = next;
          router.pushUrl({ url: 'pages/CallPage' });
        }
        break;
      case 'accepted':
        if (this.call.phase === 'outgoing' && callID === this.call.callID) {
          const next = this.copyCall();
          next.phase = 'inCall';
          next.startedAt = Date.now();
          this.call = next;
        }
        break;
      case 'rejected':
        if (callID === this.call.callID) {
          this.endCallWithReason('对方已拒绝');
        }
        break;
      case 'canceled':
        if (callID === this.call.callID) {
          this.endCallWithReason('对方已取消呼叫');
        }
        break;
      case 'hangup':
        if (callID === this.call.callID) {
          this.endCallWithReason('对方已挂断');
        }
        break;
      case 'timeout':
        if (callID === this.call.callID) {
          this.endCallWithReason('呼叫超时未接听');
        }
        break;
      case 'busy':
        if (callID === this.call.callID) {
          this.endCallWithReason('对方忙线中');
        }
        break;
      case 'accepted_by_other':
        if (this.call.phase === 'incoming' && callID === this.call.callID) {
          this.call = new CallInfo();
        }
        break;
      default:
        break;
    }
  }

  // MARK: - 事件入口（由 StoreListener 转发）

  onIncomingMessage(raw: JsonObject): void {
    const m = new ChatMsg(raw);
    const peer = m.fromID === this.userId ? m.toID : m.fromID;
    const list = this.messagesOf(peer);
    if (list.some((x: ChatMsg) => x.id === m.id)) {
      return;
    }
    const next = new Map(this.msgMap);
    next.set(peer, [...list, m]);
    this.msgMap = next;
    if (peer === this.activePeer && m.fromID !== this.userId) {
      this.markRead(peer);
    }
  }

  onPeerRead(event: JsonObject): void {
    // 服务端 push.c2c.read 中 from_id 即阅读者
    const reader = asStr(event['from_id']);
    const next = new Map(this.peerReadSeq);
    next.set(reader, asNum(event['read_seq']));
    this.peerReadSeq = next;
  }

  private static noopCallback(): IMCallback {
    return {
      onSuccess: (_data: JsonObject) => {
      },
      onError: (_code: number, _message: string) => {
      }
    };
  }
}

// StoreListener 把 SDK 下行事件转发到 IMStore（SDK 事件线程触发；ArkUI 状态赋值自动切主线程刷新）。
class StoreListener extends IMEventListener {
  private readonly store: IMStore;

  constructor(store: IMStore) {
    super();
    this.store = store;
  }

  override onStateChanged(state: ConnectionState): void {
    this.store.state = state;
  }

  override onC2CMessage(msg: JsonObject): void {
    this.store.onIncomingMessage(msg);
  }

  override onC2CRevoke(event: JsonObject): void {
    this.store.markRevoked(asStr(event['msg_id']));
  }

  override onC2CRead(event: JsonObject): void {
    this.store.onPeerRead(event);
  }

  override onConversationUpdate(event: JsonObject): void {
    this.store.upsertConversation(event);
  }

  override onFriendRequest(_event: JsonObject): void {
    this.store.loadApplications();
  }

  override onFriendAdded(_event: JsonObject): void {
    this.store.loadFriends();
  }

  override onKicked(reason: string): void {
    this.store.onKicked(reason);
  }

  override onSyncCompleted(resp: JsonObject): void {
    this.store.onSyncCompleted(resp);
  }

  override onAVSignal(event: JsonObject): void {
    this.store.handleAVSignal(event);
  }
}
