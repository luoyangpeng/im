import { acceptCall, avatarColor, cancelCall, hangupCall, initialOf, off, on, rejectCall } from '../../utils/im';

Page({
  data: {
    call: {} as any,
    initial: '?',
    avatarColor: '#1c66e5',
    durationText: '00:00',
  },

  timer: 0 as any,

  onLoad() {
    on('call', this.onCallChange);
    this.syncFromGlobal();
    this.timer = setInterval(() => this.tick(), 1000);
  },

  onUnload() {
    off('call', this.onCallChange);
    clearInterval(this.timer);
  },

  onCallChange() {
    this.syncFromGlobal();
  },

  syncFromGlobal() {
    const call = getApp().globalData.call;
    const peer = call.peer || '';
    this.setData({
      call,
      initial: initialOf(peer),
      avatarColor: avatarColor(peer),
    });
    if (call.phase === 'idle' && call.reason) {
      wx.showToast({ title: call.reason, icon: 'none' });
      getApp().globalData.call = { ...call, reason: '' };
      setTimeout(() => this.goBack(), 1200);
    }
  },

  tick() {
    const call = this.data.call;
    if (call.phase === 'in_call' && call.startedAt) {
      this.setData({ durationText: this.formatDuration(Date.now() - call.startedAt) });
    }
  },

  formatDuration(ms: number): string {
    const total = Math.max(0, Math.floor(ms / 1000));
    const h = Math.floor(total / 3600);
    const m = Math.floor((total % 3600) / 60);
    const s = total % 60;
    const pad = (n: number) => (n < 10 ? `0${n}` : `${n}`);
    return h > 0 ? `${pad(h)}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`;
  },

  async onAccept() {
    try {
      await acceptCall();
    } catch (err: any) {
      wx.showToast({ title: `接听失败：${err && err.message ? err.message : err}`, icon: 'none' });
    }
  },

  async onReject() {
    await rejectCall();
    this.goBack();
  },

  async onCancel() {
    await cancelCall();
    this.goBack();
  },

  async onHangup() {
    await hangupCall();
    this.goBack();
  },

  goBack() {
    const pages = getCurrentPages();
    if (pages.length > 1) {
      wx.navigateBack();
    } else {
      wx.switchTab({ url: '/pages/conversation/conversation' });
    }
  },
});