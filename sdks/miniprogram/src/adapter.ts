// 显式引用 index，兼容微信小程序 CommonJS 运行时的模块解析（目录 require 不保证命中 index.js）
import {
  SelfHostedIMClient,
  SocketConnection,
  TransportAdapter,
} from '../../ts-core/src/index';

// 精简微信全局声明，避免强依赖特定版本的 miniprogram-api-typings
declare const wx: {
  connectSocket(opts: { url: string }): {
    send(opts: { data: string }): void;
    close(opts?: { code?: number; reason?: string }): void;
    onOpen(cb: () => void): void;
    onMessage(cb: (res: { data: string | ArrayBuffer }) => void): void;
    onClose(cb: (res: { code: number; reason: string }) => void): void;
    onError(cb: (err: unknown) => void): void;
  };
  request(opts: {
    url: string;
    method: 'PUT';
    header?: Record<string, string>;
    data: ArrayBuffer | string;
    success?: (res: { statusCode: number }) => void;
    fail?: (err: unknown) => void;
  }): void;
};

// MiniProgramTransportAdapter 将微信小程序 SocketTask 与 wx.request PUT 适配到 ts-core。
// 上线前需在微信公众平台配置自建 wss:// 域名与对象存储上传域名为合法域名。
export class MiniProgramTransportAdapter implements TransportAdapter {
  connect(url: string): SocketConnection {
    const task = wx.connectSocket({ url });
    return {
      send(data: string) {
        task.send({ data });
      },
      close(code?: number, reason?: string) {
        task.close({ code, reason });
      },
      onOpen(cb: () => void) {
        task.onOpen(() => cb());
      },
      onMessage(cb: (data: string) => void) {
        task.onMessage((res) => {
          if (typeof res.data === 'string') {
            cb(res.data);
          }
        });
      },
      onClose(cb: (code: number, reason: string) => void) {
        task.onClose((res) => cb(res.code, res.reason));
      },
      onError(cb: (err: unknown) => void) {
        task.onError((err) => cb(err));
      },
    };
  }

  uploadPut(
    url: string,
    data: ArrayBuffer | Blob | Uint8Array | string,
    headers: Record<string, string>
  ): Promise<void> {
    return new Promise((resolve, reject) => {
      const body = data instanceof Uint8Array ? data.buffer : (data as ArrayBuffer | string);
      wx.request({
        url,
        method: 'PUT',
        header: headers,
        data: body,
        success: (res) => {
          if (res.statusCode >= 200 && res.statusCode < 300) {
            resolve();
          } else {
            reject(new Error(`miniprogram upload failed: HTTP ${res.statusCode}`));
          }
        },
        fail: (err) => reject(err),
      });
    });
  }
}

// createMiniProgramIMClient 构建微信小程序端自建 IM 客户端；请在 App.onShow 中调用 client.onAppForeground()。
export function createMiniProgramIMClient(opts: {
  wsUrl: string;
  sdkAppId: string;
  deviceId?: string;
}): SelfHostedIMClient {
  return new SelfHostedIMClient({
    wsUrl: opts.wsUrl,
    sdkAppId: opts.sdkAppId,
    platform: 'miniprogram',
    deviceId: opts.deviceId,
    transport: new MiniProgramTransportAdapter(),
  });
}
