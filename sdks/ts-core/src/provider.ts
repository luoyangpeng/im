import { SelfHostedIMClient } from './client';
import { C2CMessage, ConversationItem, MsgType, UserProfile } from './types';

// IMRouteConfig 由业务登录接口下发，控制当前用户命中腾讯云还是自建 IM。
export interface IMRouteConfig {
  provider: 'tencent' | 'self';
  sdkAppId: string;
  userId: string;
  userSig: string;
  wsUrl?: string;
}

// UnifiedIMProvider 对应业务侧现有统一 IM 管理层的最小抽象接口，
// 保持现有业务 UI 与调用点零改动，仅按灰度配置切换底层 Provider。
export interface UnifiedIMProvider {
  login(userId: string, userSig: string): Promise<void>;
  logout(): Promise<void>;
  sendText(to: string, text: string): Promise<{ msgId: string }>;
  sendCustom(to: string, payload: Record<string, any>): Promise<{ msgId: string }>;
  getConversationList(limit?: number): Promise<ConversationItem[]>;
  getHistory(peer: string, lastSeq?: number, count?: number): Promise<C2CMessage[]>;
  revokeMessage(msgId: string): Promise<void>;
  markAsRead(peer: string, readSeq: number): Promise<void>;
  getProfiles(userIds: string[]): Promise<UserProfile[]>;
  onMessage(cb: (msg: C2CMessage) => void): () => void;
  onKicked(cb: (reason: string) => void): () => void;
}

// SelfHostedIMProvider 将 SelfHostedIMClient 适配到业务统一的 IMProvider 接口。
export class SelfHostedIMProvider implements UnifiedIMProvider {
  constructor(private readonly client: SelfHostedIMClient) {}

  async login(userId: string, userSig: string): Promise<void> {
    await this.client.login(userId, userSig);
  }

  async logout(): Promise<void> {
    await this.client.logout();
  }

  async sendText(to: string, text: string): Promise<{ msgId: string }> {
    const res = await this.client.sendMessage({ to, type: MsgType.Text, content: { text } });
    return { msgId: res.msg_id };
  }

  async sendCustom(to: string, payload: Record<string, any>): Promise<{ msgId: string }> {
    const res = await this.client.sendMessage({ to, type: MsgType.Custom, content: payload });
    return { msgId: res.msg_id };
  }

  async getConversationList(limit = 20): Promise<ConversationItem[]> {
    const res = await this.client.getConversationList(limit);
    return res.conversations;
  }

  async getHistory(peer: string, lastSeq = 0, count = 20): Promise<C2CMessage[]> {
    const res = await this.client.roamMessages({ peer, lastSeq, count, direction: 'older' });
    return res.messages;
  }

  async revokeMessage(msgId: string): Promise<void> {
    await this.client.revokeMessage(msgId);
  }

  async markAsRead(peer: string, readSeq: number): Promise<void> {
    await this.client.markC2CRead(peer, readSeq);
  }

  async getProfiles(userIds: string[]): Promise<UserProfile[]> {
    const res = await this.client.getProfiles(userIds);
    return res.profiles;
  }

  onMessage(cb: (msg: C2CMessage) => void): () => void {
    return this.client.on('message', cb);
  }

  onKicked(cb: (reason: string) => void): () => void {
    return this.client.on('kicked', (e) => cb(e.reason));
  }
}

// createRoutedIMProvider 按业务后端下发的灰度配置动态返回自建或腾讯云 Provider。
export function createRoutedIMProvider(
  route: IMRouteConfig,
  factories: {
    createTencent: (route: IMRouteConfig) => UnifiedIMProvider;
    createSelfHosted: (route: IMRouteConfig) => UnifiedIMProvider;
  }
): UnifiedIMProvider {
  if (route.provider === 'self') {
    return factories.createSelfHosted(route);
  }
  return factories.createTencent(route);
}
