import { convIdOf, formatTime, getClient, initialOf, off, on, startCall as startAVCall } from '../../utils/im';

Page({
  data: {
    peer: '',
    messages: [] as any[],
    peerReadSeq: 0,
    roamDone: false,
    loadingRoam: false,
    draft: '',
    anchorId: '',
  },

  onLoad(query: any) {
    const peer = decodeURIComponent(query.peer || '');
    getApp().globalData.activePeer = peer;
    this.setData({ peer });
    wx.setNavigationBarTitle({ title: peer });
    this.init();
  },

  onUnload() {
    getApp().globalData.activePeer = '';
    off('message', this.onMessage);
    off('revoke', this.onRevoke);
    off('read', this.onRead);
  },

  // init 拉取漫游首屏、读取会话已读游标并订阅实时事件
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
    // 服务端 push.c2c.read 中 from_id 即阅读者
    if (e.from_id === this.data.peer) {
      this.setData({ peerReadSeq: e.read_seq, messages: this.decorate(this.data.messages) });
    }
  },

  // loadOlder 向更老方向翻页拉取漫游消息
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
      // 首屏时同步对端已读游标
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

  // appendMessages 合并消息（去重），prepend 用于加载更老历史
  appendMessages(list: any[], prepend = false) {
    const seen = new Set(this.data.messages.map((m: any) => m.msg_id));
    const fresh = list.filter((m: any) => !seen.has(m.msg_id));
    const merged = prepend ? [...fresh, ...this.data.messages] : [...this.data.messages, ...fresh];
    this.setData({ messages: this.decorate(merged) });
    this.scrollToLast();
  },

  // decorate 补充展示字段（头像字母 / 时间 / 最后一条己方消息已读标签）
  decorate(list: any[]): any[] {
    const selfId = getApp().globalData.userId;
    let lastSelfIdx = -1;
    list.forEach((m: any, i: number) => {
      if (m.from_id === selfId && m.status !== 'revoked') lastSelfIdx = i;
    });
    return list.map((m: any, i: number) => ({
      ...m,
      self: m.from_id === selfId,
      initial: initialOf(m.from_id),
      timeText: formatTime(m.created_at),
      isLastSelf: i === lastSelfIdx,
      readLabel: m.msg_seq <= this.data.peerReadSeq ? '已读' : '未读',
    }));
  },

  scrollToLast() {
    const last = this.data.messages[this.data.messages.length - 1];
    if (last) {
      this.setData({ anchorId: '' });
      wx.nextTick(() => this.setData({ anchorId: `m${last.msg_seq}` }));
    }
  },

  onDraft(e: any) {
    this.setData({ draft: e.detail.value });
  },

  async onSend() {
    const client = getClient();
    const text = (this.data.draft || '').trim();
    if (!client || !text) return;
    this.setData({ draft: '' });
    try {
      await client.sendMessage({ to: this.data.peer, type: 1, content: { text } });
    } catch (err: any) {
      wx.showToast({ title: `发送失败：${err && err.message ? err.message : err}`, icon: 'none' });
    }
  },

  // chooseImage 选图并走 media.prepare -> 直传 -> media.finish -> c2c.send 全链路
  chooseImage() {
    const client = getClient();
    if (!client) return;
    wx.chooseMedia({
      count: 1,
      mediaType: ['image'],
      success: async (res: any) => {
        const file = res.tempFiles[0];
        try {
          const data = wx.getFileSystemManager().readFileSync(file.tempFilePath);
          await client.uploadAndSendMedia({
            to: this.data.peer,
            msgType: 2,
            mediaType: 'image',
            filename: `image_${Date.now()}.jpg`,
            mime: file.fileType === 'image' ? 'image/jpeg' : file.fileType || 'image/jpeg',
            size: file.size || data.byteLength,
            data,
            extraMeta: {},
          });
        } catch (err: any) {
          wx.showToast({ title: `图片发送失败：${err && err.message ? err.message : err}`, icon: 'none' });
        }
      },
    });
  },

  previewImage(e: any) {
    wx.previewImage({ urls: [e.currentTarget.dataset.url] });
  },

  // onLongPress 长按己方消息弹出撤回操作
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

  // markRead 上报已读游标并清零会话未读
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
