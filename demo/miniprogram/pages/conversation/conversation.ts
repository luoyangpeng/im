import { formatTime, getClient, initialOf, msgPreview, off, on } from '../../utils/im';

Page({
  data: {
    newPeer: '',
    conversations: [] as any[],
  },

  onShow() {
    on('convUpdate', this.onConvUpdate);
    on('syncCompleted', this.onSyncCompleted);
    this.refresh();
  },

  onHide() {
    off('convUpdate', this.onConvUpdate);
    off('syncCompleted', this.onSyncCompleted);
  },

  onUnload() {
    off('convUpdate', this.onConvUpdate);
    off('syncCompleted', this.onSyncCompleted);
  },

  onPeerInput(e: any) {
    this.setData({ newPeer: e.detail.value });
  },

  onConvUpdate() {
    this.refresh();
  },

  onSyncCompleted() {
    this.refresh();
  },

  // refresh 拉取会话列表并生成展示字段（预览文案 / 时间 / 头像字母）
  async refresh() {
    const client = getClient();
    if (!client) return;
    try {
      const res = await client.getConversationList(50);
      const list = (res.conversations || []).map((c: any) => ({
        ...c,
        preview: msgPreview(c.last_msg_summary),
        timeText: formatTime(c.last_time || c.updated_at),
        initial: initialOf(c.peer_id || ''),
      }));
      this.setData({ conversations: list });
    } catch (_e) {
      // 登录尚未完成时静默，等待 syncCompleted 再刷新
    }
  },

  startChat() {
    const peer = (this.data.newPeer || '').trim();
    if (!peer) return;
    if (peer === getApp().globalData.userId) {
      wx.showToast({ title: '不能与自己会话', icon: 'none' });
      return;
    }
    this.setData({ newPeer: '' });
    wx.navigateTo({ url: `/pages/chat/chat?peer=${encodeURIComponent(peer)}` });
  },

  openChat(e: any) {
    const peer = e.currentTarget.dataset.peer;
    if (peer) {
      wx.navigateTo({ url: `/pages/chat/chat?peer=${encodeURIComponent(peer)}` });
    }
  },
});
