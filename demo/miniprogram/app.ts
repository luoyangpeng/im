import { autoRelogin, getClient, isLoggedIn } from './utils/im';

App({
  globalData: {
    userId: '',
    activePeer: '',
    // 音视频通话状态机：idle / outgoing / incoming / in_call
    call: {
      phase: 'idle',
      callId: '',
      peer: '',
      mediaType: 'video',
      token: '',
      roomId: '',
      reason: '',
      startedAt: 0,
    },
  },

  onLaunch() {
    // 启动时尝试用缓存的连接信息自动重登（UserSig 本地重新签发）
    autoRelogin();
  },

  onShow() {
    const client = getClient();
    if (client) {
      client.onAppForeground();
    }
    // 未登录统一回登录页（tabBar 页用 reLaunch 避免返回栈问题）
    if (!isLoggedIn()) {
      const pages = getCurrentPages();
      const cur = pages.length ? pages[pages.length - 1].route : '';
      if (cur && cur !== 'pages/login/login') {
        wx.reLaunch({ url: '/pages/login/login' });
      }
    }
  },
});
