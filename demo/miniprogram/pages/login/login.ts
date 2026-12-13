import { login } from '../../utils/im';

Page({
  data: {
    quickUsers: ['u_a', 'u_b', 'u_c'],
    // 默认值对齐 configs/config.yaml 的开发配置，开箱即可跑通
    wsUrl: 'ws://127.0.0.1:8080/ws',
    sdkAppId: '10001',
    userId: 'u_a',
    secret: 'dev_secret_change_me',
    loading: false,
  },

  onInput(e: any) {
    const field = e.currentTarget.dataset.field;
    this.setData({ [field]: e.detail.value });
  },

  onPickUser(e: any) {
    this.setData({ userId: e.currentTarget.dataset.id });
  },

  async onLogin() {
    const { wsUrl, sdkAppId, userId, secret } = this.data;
    if (!wsUrl || !sdkAppId || !userId || !secret) {
      wx.showToast({ title: '请完整填写连接信息', icon: 'none' });
      return;
    }
    this.setData({ loading: true });
    try {
      await login({ wsUrl, sdkAppId, userId, secret });
      wx.showToast({ title: `欢迎，${userId}`, icon: 'none' });
      wx.switchTab({ url: '/pages/conversation/conversation' });
    } catch (err: any) {
      wx.showToast({ title: `登录失败：${err && err.message ? err.message : err}`, icon: 'none' });
    } finally {
      this.setData({ loading: false });
    }
  },
});
