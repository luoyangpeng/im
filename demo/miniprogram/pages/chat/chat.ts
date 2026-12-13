import {
  avatarColor,
  convIdOf,
  formatTimeDivider,
  getClient,
  initialOf,
  off,
  on,
  startCall as startAVCall,
} from '../../utils/im';

// 聊天页常用表情（与 Web Demo 一致）
const EMOJIS = [
  '😀', '😁', '😂', '🤣', '😃', '😄', '😅', '😆', '😉', '😊',
  '😋', '😎', '😍', '😘', '🥰', '😗', '🙂', '🤗', '🤩', '🤔',
  '🤨', '😐', '😑', '😶', '🙄', '😏', '😣', '😥', '😮', '🤐',
  '😯', '😪', '😫', '🥱', '😴', '😌', '😛', '😜', '😝', '🤤',
  '😒', '😓', '😔', '😕', '🙃', '🤑', '😲', '☹️', '🙁', '😖',
  '😞', '😟', '😤', '😢', '😭', '😦', '😧', '😨', '😩', '🤯',
  '😬', '😰', '😱', '🥵', '🥶', '😳', '🤪', '😵', '😡', '😠',
  '🤬', '😷', '🤒', '🤕', '🤢', '🤮', '🥴', '😇', '🥳', '🥺',
  '🤠', '🤡', '🤥', '🤫', '🤭', '🧐', '🤓', '😈', '👿', '👍',
  '👎', '👏', '🙏', '💪', '❤️', '💔', '🔥', '⭐', '🎉', '💯',
];

Page({
  data: {
    statusBarHeight: 20,
    navBarHeight: 64,
    peer: '',
    messages: [] as any[],
    peerReadSeq: 0,
    roamDone: false,
    loadingRoam: false,
    draft: '',
    anchorId: '',
    emojiOpen: false,
    emojis: EMOJIS,
    sending: false,
    canSend: false,
  },

  onLoad(query: any) {
    const sys = wx.getSystemInfoSync();
    const statusBarHeight = sys.statusBarHeight || 20;
    const peer = decodeURIComponent(query.peer || '');
    getApp().globalData.activePeer = peer;
    this.setData({
      statusBarHeight,
      navBarHeight: statusBarHeight + 44,
      peer,
    });
    this.init();
  },

  onUnload() {
    getApp().globalData.activePeer = '';
    off('message', this.onMessage);
    off('revoke', this.onRevoke);
    off('read', this.onRead);
  },

  goBack() {
    const pages = getCurrentPages();
    if (pages.length > 1) {
      wx.navigateBack();
    } else {
      wx.switchTab({ url: '/pages/conversation/conversation' });
    }
  },

  onMore() {
    const peer = this.data.peer;
    wx.showActionSheet({
      itemList: ['查看 UserID', '清空草稿'],
      success: (res: any) => {
        if (res.tapIndex === 0) {
          wx.showModal({ title: '会话对象', content: peer, showCancel: false });
        } else if (res.tapIndex === 1) {
          this.setData({ draft: '' });
        }
      },
    });
  },

  toggleEmoji() {
    this.setData({ emojiOpen: !this.data.emojiOpen });
  },

  insertEmoji(e: any) {
    const emoji = e.currentTarget.dataset.emoji;
    this.setData({ draft: (this.data.draft || '') + emoji });
  },

  async init() {
    on('message', this.onMessage);
    on('revoke', this.onRevoke);
    on('read', this.onRead);
    await this.loadOlder();
    await this.markRead();
  },

  onMessage(msg: any) {
    const peer = msg.from_id === getApp().globalData.userId ? msg.to_id : msg.from_id;
    if (peer !== this.data.peer) return;
    this.appendMessages([msg]);
    if (msg.from_id !== getApp().globalData.userId) {
      this.markRead();
    }
  },

  onRevoke(e: any) {
    const list = this.data.messages.map((m: any) =>
      m.msg_id === e.msg_id ? { ...m, status: 'revoked' } : m
    );
    this.setData({ messages: this.decorate(list) });
  },

  onRead(e: any) {
    if (e.from_id === this.data.peer) {
      this.setData({ peerReadSeq: e.read_seq, messages: this.decorate(this.data.messages) });
    }
  },

  shouldShowDivider(list: any[], idx: number): boolean {
    if (idx === 0) return true;
    const prev = list[idx - 1];
    const cur = list[idx];
    if (!prev?.created_at || !cur?.created_at) return false;
    return Math.abs(new Date(cur.created_at).getTime() - new Date(prev.created_at).getTime()) > 5 * 60 * 1000;
  },

  async loadOlder() {
    const client = getClient();
    if (!client || this.data.loadingRoam) return;
    this.setData({ loadingRoam: true });
    try {
      const first = this.data.messages[0];
      const res = await client.roamMessages({
        peer: this.data.peer,
        lastSeq: first ? first.msg_seq : 0,
        count: 20,
        direction: 'older',
      });
      const older = [...(res.messages || [])].reverse();
      this.appendMessages(older, true);
      this.setData({ roamDone: !res.has_more });
      if (!first) {
        await this.syncPeerReadSeq();
      }
    } catch (err: any) {
      wx.showToast({ title: `漫游加载失败：${err && err.message ? err.message : err}`, icon: 'none' });
    } finally {
      this.setData({ loadingRoam: false });
    }
  },

  async syncPeerReadSeq() {
    const client = getClient();
    if (!client) return;
    try {
      const res = await client.getConversationList(50);
      const conv = (res.conversations || []).find((c: any) => c.peer_id === this.data.peer);
      if (conv) {
        this.setData({ peerReadSeq: conv.peer_read_seq || 0, messages: this.decorate(this.data.messages) });
      }
    } catch (_e) {
      // 已读游标获取失败不影响聊天主流程
    }
  },

  appendMessages(list: any[], prepend = false) {
    const seen = new Set(this.data.messages.map((m: any) => m.msg_id));
    const fresh = list.filter((m: any) => !seen.has(m.msg_id));
    const merged = prepend ? [...fresh, ...this.data.messages] : [...this.data.messages, ...fresh];
    this.setData({ messages: this.decorate(merged) });
    this.scrollToLast();
  },

  decorate(list: any[]): any[] {
    const selfId = getApp().globalData.userId;
    let lastSelfIdx = -1;
    list.forEach((m: any, i: number) => {
      if (m.from_id === selfId && m.status !== 'revoked') lastSelfIdx = i;
    });
    return list.map((m: any, i: number) => {
      const showDivider = this.shouldShowDivider(list, i);
      return {
        ...m,
        self: m.from_id === selfId,
        initial: initialOf(m.from_id),
        avatarColor: avatarColor(m.from_id),
        isLastSelf: i === lastSelfIdx,
        readLabel: m.msg_seq <= this.data.peerReadSeq ? '已读' : '未读',
        showDivider,
        dividerText: showDivider ? formatTimeDivider(m.created_at) : '',
      };
    });
  },

  scrollToLast() {
    const last = this.data.messages[this.data.messages.length - 1];
    if (last) {
      this.setData({ anchorId: '' });
      wx.nextTick(() => this.setData({ anchorId: `m${last.msg_seq}` }));
    }
  },

  onDraft(e: any) {
    const draft = e.detail.value;
    this.setData({ draft, canSend: !!(draft && String(draft).trim()) });
  },

  async onSend() {
    const client = getClient();
    const text = (this.data.draft || '').trim();
    if (!client || !text || this.data.sending) return;
    const peer = this.data.peer;
    const selfId = getApp().globalData.userId;
    this.setData({ draft: '', canSend: false, emojiOpen: false, sending: true });
    try {
      const content = { text };
      const res = await client.sendMessage({ to: peer, type: 1, content });
      // 服务端不向发送连接推 push.c2c.msg，需用 send 回包补齐本端气泡
      this.appendMessages([
        {
          msg_id: res.msg_id,
          client_msg_id: '',
          from_id: selfId,
          to_id: peer,
          msg_seq: res.msg_seq,
          msg_type: 1,
          content,
          status: 'normal',
          created_at: res.created_at,
        },
      ]);
    } catch (err: any) {
      wx.showToast({ title: `发送失败：${err && err.message ? err.message : err}`, icon: 'none' });
      this.setData({ draft: text, canSend: true });
    } finally {
      this.setData({ sending: false });
    }
  },

  chooseImage() {
    const client = getClient();
    if (!client) return;
    const peer = this.data.peer;
    const selfId = getApp().globalData.userId;
    wx.chooseMedia({
      count: 1,
      mediaType: ['image'],
      success: async (res: any) => {
        const file = res.tempFiles[0];
        try {
          const data = wx.getFileSystemManager().readFileSync(file.tempFilePath);
          const sendRes = await client.uploadAndSendMedia({
            to: peer,
            msgType: 2,
            mediaType: 'image',
            filename: `image_${Date.now()}.jpg`,
            mime: file.fileType === 'image' ? 'image/jpeg' : file.fileType || 'image/jpeg',
            size: file.size || data.byteLength,
            data,
            extraMeta: {},
          });
          this.appendMessages([
            {
              msg_id: sendRes.msg_id,
              from_id: selfId,
              to_id: peer,
              msg_seq: sendRes.msg_seq,
              msg_type: 2,
              content: { url: sendRes.url },
              status: 'normal',
              created_at: sendRes.created_at,
            },
          ]);
        } catch (err: any) {
          wx.showToast({ title: `图片发送失败：${err && err.message ? err.message : err}`, icon: 'none' });
        }
      },
    });
  },

  previewImage(e: any) {
    wx.previewImage({ urls: [e.currentTarget.dataset.url] });
  },

  onLongPress(e: any) {
    const msg = e.currentTarget.dataset.msg;
    if (!msg || !msg.self || msg.status === 'revoked') return;
    wx.showActionSheet({
      itemList: ['撤回'],
      success: async (res: any) => {
        if (res.tapIndex !== 0) return;
        try {
          await getClient().revokeMessage(msg.msg_id);
          this.onRevoke({ msg_id: msg.msg_id });
        } catch (err: any) {
          wx.showToast({ title: `撤回失败：${err && err.message ? err.message : err}`, icon: 'none' });
        }
      },
    });
  },

  async markRead() {
    const client = getClient();
    if (!client) return;
    const lastFromPeer = [...this.data.messages].reverse().find((m: any) => m.from_id === this.data.peer);
    try {
      if (lastFromPeer) {
        await client.markC2CRead(this.data.peer, lastFromPeer.msg_seq);
      }
      await client.clearConversationUnread(convIdOf(this.data.peer));
    } catch (_e) {
      // 已读上报失败可容忍
    }
  },

  async startCall(e: any) {
    const mediaType = e.currentTarget.dataset.type;
    try {
      await startAVCall(this.data.peer, mediaType);
      wx.navigateTo({ url: '/pages/call/call' });
    } catch (err: any) {
      wx.showToast({ title: `呼叫失败：${err && err.message ? err.message : err}`, icon: 'none' });
    }
  },
});