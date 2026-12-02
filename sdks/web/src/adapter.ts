import {
  SelfHostedIMClient,
  SocketConnection,
  TransportAdapter,
} from '../../ts-core/src';

// WebSocketTransportAdapter 将浏览器原生 WebSocket 与 fetch 适配到 ts-core。
export class WebSocketTransportAdapter implements TransportAdapter {
  connect(url: string): SocketConnection {
    const ws = new WebSocket(url);
    return {
      send(data: string) {
        ws.send(data);
      },
      close(code?: number, reason?: string) {
        ws.close(code, reason);
      },
      onOpen(cb: () => void) {
        ws.addEventListener('open', () => cb());
      },
      onMessage(cb: (data: string) => void) {
        ws.addEventListener('message', (ev) => {
          if (typeof ev.data === 'string') {
            cb(ev.data);
          }
        });
      },
      onClose(cb: (code: number, reason: string) => void) {
        ws.addEventListener('close', (ev) => cb(ev.code, ev.reason));
      },
      onError(cb: (err: unknown) => void) {
        ws.addEventListener('error', (ev) => cb(ev));
      },
    };
  }

  async uploadPut(
    url: string,
    data: ArrayBuffer | Blob | Uint8Array | string,
    headers: Record<string, string>
  ): Promise<void> {
    const resp = await fetch(url, {
      method: 'PUT',
      headers,
      body: data as BodyInit,
    });
    if (!resp.ok) {
      throw new Error(`media upload failed: HTTP ${resp.status}`);
    }
  }
}

// createWebIMClient 快速构建浏览器端自建 IM 客户端并自动监听页面可见性恢复。
export function createWebIMClient(opts: {
  wsUrl: string;
  sdkAppId: string;
  deviceId?: string;
}): SelfHostedIMClient {
  const client = new SelfHostedIMClient({
    wsUrl: opts.wsUrl,
    sdkAppId: opts.sdkAppId,
    platform: 'web',
    deviceId: opts.deviceId,
    transport: new WebSocketTransportAdapter(),
  });
  if (typeof document !== 'undefined') {
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'visible') {
        client.onAppForeground();
      }
    });
  }
  return client;
}
