import { avatarColor, getClient, initialOf, off, on } from '../../utils/im';

Page({
  data: {
    showAdd: false,
    toUserId: '',
    message: '',
    adding: false,
    friends: [] as any[],
    applications: [] as any[],
    showApplications: false,
  },

  onShow() {
    on('friendRequest', this.onFriendRequest);
    on('friendAdded', this.onFriendAdded);
    this.refresh();
  },

  onHide() {
    off('friendRequest', this.onFriendRequest);
    off('friendAdded', this.onFriendAdded);
  },

  onUnload() {
    off('friendRequest', this.onFriendRequest);
    off('friendAdded', this.onFriendAdded);
  },

  openAdd() {
    this.setData({ showAdd: true, toUserId: '', message: '' });
  },

  closeAdd() {
    this.setData({ showAdd: false, toUserId: '', message: '' });
  },

  onToInput(e: any) {
    this.setData({ toUserId: e.detail.value });
  },

  onMsgInput(e: any) {
    this.setData({ message: e.detail.value });
  },

  onFriendRequest() {
    this.loadApplications();
  },

  onFriendAdded() {
    this.loadFriends();
  },

  toggleApplications() {
    this.setData({ showApplications: !this.data.showApplications });
  },

  refresh() {
    this.loadFriends();
    this.loadApplications();
  },

  decorateFriend(f: any) {
    return {
      ...f,
      initial: initialOf(f.peer_id),
      avatarColor: avatarColor(f.peer_id),
    };
  },

  async loadFriends() {
    const client = getClient();
    if (!client) return;
    try {
      const res = await client.getFriendList(100);
      this.setData({
        friends: (res.friends || []).map((f: any) => this.decorateFriend(f)),
      });
    } catch (_e) {
      // 登录未完成时静默
    }
  },

  async loadApplications() {
    const client = getClient();
    if (!client) return;
    try {
      const res = await client.getFriendApplications('pending', 50);
      this.setData({
        applications: (res.applications || []).map((a: any) => ({
          ...a,
          initial: initialOf(a.from_id),
          avatarColor: avatarColor(a.from_id),
        })),
      });
    } catch (_e) {
      // 登录未完成时静默
    }
  },

  async onAdd() {
    const client = getClient();
    const to = (this.data.toUserId || '').trim();
    if (!client || !to) {
      wx.showToast({ title: '请输入对方 UserID', icon: 'none' });
      return;
    }
    this.setData({ adding: true });
    try {
      await client.addFriend(to, (this.data.message || '').trim());
      wx.showToast({ title: '好友申请已发送', icon: 'none' });
      this.closeAdd();
    } catch (err: any) {
      wx.showToast({ title: `申请失败：${err && err.message ? err.message : err}`, icon: 'none' });
    } finally {
      this.setData({ adding: false });
    }
  },

  async onRespond(e: any) {
    const { id, action } = e.currentTarget.dataset;
    try {
      await getClient().respondFriend(id, action);
      wx.showToast({ title: action === 'accept' ? '已同意' : '已拒绝', icon: 'none' });
      this.loadApplications();
      if (action === 'accept') this.loadFriends();
    } catch (err: any) {
      wx.showToast({ title: `操作失败：${err && err.message ? err.message : err}`, icon: 'none' });
    }
  },

  onFriendLongPress(e: any) {
    const peer = e.currentTarget.dataset.peer;
    wx.showActionSheet({
      itemList: ['发消息', '删除好友'],
      success: async (res: any) => {
        if (res.tapIndex === 0) {
          this.goChat({ currentTarget: { dataset: { peer } } });
          return;
        }
        if (res.tapIndex === 1) {
          try {
            await getClient().deleteFriend(peer);
            wx.showToast({ title: '已删除好友', icon: 'none' });
            this.loadFriends();
          } catch (err: any) {
            wx.showToast({ title: `删除失败：${err && err.message ? err.message : err}`, icon: 'none' });
          }
        }
      },
    });
  },

  goChat(e: any) {
    const peer = e.currentTarget.dataset.peer;
    wx.navigateTo({ url: `/pages/chat/chat?peer=${encodeURIComponent(peer)}` });
  },
});