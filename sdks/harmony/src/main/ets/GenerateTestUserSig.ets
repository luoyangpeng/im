import { cryptoFramework } from '@kit.CryptoFrameworkKit';
import { util } from '@kit.ArkTS';

/**
 * UserSig 本地调试签发工具（对齐服务端 internal/auth/usersig.go 的 Sign，
 * 输出与腾讯云 genTestUserSig 相同格式：base64url(expire_at).hex(hmac_sha256(secret, "sdk_app_id:user_id:expire_at"))）。
 *
 * 安全警示：仅限本地联调使用！密钥内置在客户端等同于公开，生产环境必须由业务服务端签发 UserSig。
 */
export class GenerateTestUserSig {
  /**
   * 以 HMAC-SHA256 本地签发 UserSig。
   * @param secret 租户密钥（开发默认 dev_secret_change_me）
   * @param sdkAppID 应用 ID（开发默认 10001）
   * @param userID 用户 ID
   * @param ttlSec 有效期秒数，默认 7 天
   */
  static async sign(secret: string, sdkAppID: string, userID: string, ttlSec: number = 7 * 24 * 3600): Promise<string> {
    const expireAt = Math.floor(Date.now() / 1000) + ttlSec;
    const payload = `${sdkAppID}:${userID}:${expireAt}`;
    const digest = await GenerateTestUserSig.hmacSha256(secret, payload);
    const meta = GenerateTestUserSig.base64UrlEncode(GenerateTestUserSig.encodeUtf8(expireAt.toString()));
    return `${meta}.${GenerateTestUserSig.toHex(digest)}`;
  }

  /** HMAC-SHA256 计算（CryptoFramework：HMAC 对称密钥 + SHA256 MAC）。 */
  private static async hmacSha256(secret: string, data: string): Promise<Uint8Array> {
    const keyBlob: cryptoFramework.DataBlob = { data: GenerateTestUserSig.encodeUtf8(secret) };
    const symKeyGenerator = cryptoFramework.createSymKeyGenerator('HMAC');
    const symKey = await symKeyGenerator.convertKey(keyBlob);
    const mac = cryptoFramework.createMac('SHA256');
    await mac.init(symKey);
    const input: cryptoFramework.DataBlob = { data: GenerateTestUserSig.encodeUtf8(data) };
    await mac.update(input);
    const out = await mac.doFinal();
    return out.data;
  }

  private static encodeUtf8(s: string): Uint8Array {
    return util.TextEncoder.create('utf-8').encodeInto(s);
  }

  /** base64url 无填充编码（与服务端 base64.RawURLEncoding 一致）。 */
  private static base64UrlEncode(bytes: Uint8Array): string {
    const helper = new util.Base64Helper();
    return helper.encodeToStringSync(bytes)
      .replace(/\+/g, '-')
      .replace(/\//g, '_')
      .replace(/=+$/g, '');
  }

  private static toHex(bytes: Uint8Array): string {
    let out = '';
    bytes.forEach((b: number) => {
      out += b.toString(16).padStart(2, '0');
    });
    return out;
  }
}
