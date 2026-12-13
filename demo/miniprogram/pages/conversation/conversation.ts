import {
  avatarColor,
  formatTime,
  getClient,
  initialOf,
  msgPreview,
  off,
  on,
} from '../../utils/im';

Page({
  data: {
    keyword: '',
    showCreate: false,
    newPeer: '',
    friends: [] as any[],
    conversations: [] as any[],
    filtered: [] as any[],
  },

  onShow() {
    on('convUpdate', this.onConvUpdate);
    on('syncCompleted', this.onSyncCompleted);
    this.refresh();
    this.loadFriends();
  },

  onHide() {
    off('convUpdate', this.onConvUpdate);
    off('syncCompleted', this.onSyncCompleted);
  },

  onUnload() {
    off('convUpdate', this.onConvUpdate);
    off('syncCompleted', this.onSyncCompleted);
  },

  onKeywordInput(e: any) {
    this.setData({ keyword: e.detail.value });
    this.applyFilter(this.data.conversations);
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

  openCreate() {
    this.setData({ showCreate: true, newPeer: '' });
    this.loadFriends();
  },

  closeCreate() {
    this.setData({ showCreate: false, newPeer: '' });
  },

  pickFriend(e: any) {
    const peer = e.currentTarget.dataset.peer;
    this.closeCreate();
    this.goChatPeer(peer);
  },

  // applyFilter 按关键词过滤会话（匹配 peer_id）
  applyFilter(list: any[]) {
    const kw = (this.data.keyword || '').trim().toLowerCase();
    const filtered = kw
      ? list.filter((c) => (c.peer_id || '').toLowerCase().includes(kw))
      : list;
    this.setData({ filtered });
  },

  async loadFriends() {
    const client = getClient();
    if (!client) return;
    try {
      const res = await client.getFriendList(50);
      this.setData({
        friends: (res.friends || []).map((f: any) => ({
          ...f,
          initial: initialOf(f.peer_id),
          avatarColor: avatarColor(f.peer_id),
        })),
      });
    } catch (_e) {
      // 登录未完成时静默
    }
  },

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
        avatarColor: avatarColor(c.peer_id || ''),
      }));
      this.setData({ conversations: list });
      this.applyFilter(list);
    } catch (_e) {
      // 登录尚未完成时静默，等待 syncCompleted 再刷新
    }
  },

  confirmCreate() {
    const peer = (this.data.newPeer || '').trim();
    if (!peer) return;
    if (peer === getApp().globalData.userId) {
      wx.showToast({ title: '不能与自己会话', icon: 'none' });
      return;
    }
    this.closeCreate();
    this.goChatPeer(peer);
  },

  goChatPeer(peer: string) {
    wx.navigateTo({ url: `/pages/chat/chat?peer=${encodeURIComponent(peer)}` });
  },

  openChat(e: any) {
    const peer = e.currentTarget.dataset.peer;
    if (peer) this.goChatPeer(peer);
  },
});