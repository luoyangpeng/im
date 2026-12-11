// gen-test-user-sig 提供纯 TypeScript 的 UserSig 本地调试签发（对齐服务端 internal/auth/usersig.go）。
//
// 安全警示：仅限本地联调使用！密钥内置在客户端等同于公开，生产环境必须由业务服务端签发 UserSig。

const K = new Uint32Array([
  0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
  0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
  0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
  0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
  0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
  0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
  0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
  0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
]);

// rotr 实现 32 位循环右移（JS 位运算基于有符号 int32，位移 32 会溢出，需拆位处理）。
function rotr(x: number, n: number): number {
  return (x >>> n) | (x << (32 - n));
}

// sha256 计算消息的 SHA-256 摘要（纯 TS 实现，兼容 Web 与微信小程序无 Node crypto 环境）。
export function sha256(data: Uint8Array): Uint8Array {
  const h = new Uint32Array([
    0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19,
  ]);
  const bitLen = data.length * 8;
  const paddedLen = (((data.length + 8) >> 6) + 1) << 6;
  const buf = new Uint8Array(paddedLen);
  buf.set(data);
  buf[data.length] = 0x80;
  const view = new DataView(buf.buffer);
  // 长度按 64 位大端写入（UserSig 载荷极短，高 32 位恒为 0）
  view.setUint32(paddedLen - 8, Math.floor(bitLen / 0x100000000));
  view.setUint32(paddedLen - 4, bitLen >>> 0);

  const w = new Uint32Array(64);
  for (let offset = 0; offset < paddedLen; offset += 64) {
    for (let t = 0; t < 16; t++) {
      w[t] = view.getUint32(offset + t * 4);
    }
    for (let t = 16; t < 64; t++) {
      const s0 = rotr(w[t - 15], 7) ^ rotr(w[t - 15], 18) ^ (w[t - 15] >>> 3);
      const s1 = rotr(w[t - 2], 17) ^ rotr(w[t - 2], 19) ^ (w[t - 2] >>> 10);
      w[t] = (w[t - 16] + s0 + w[t - 7] + s1) >>> 0;
    }
    let a = h[0];
    let b = h[1];
    let c = h[2];
    let d = h[3];
    let e = h[4];
    let f = h[5];
    let g = h[6];
    let hh = h[7];
    for (let t = 0; t < 64; t++) {
      const s1 = rotr(e, 6) ^ rotr(e, 11) ^ rotr(e, 25);
      const ch = (e & f) ^ (~e & g);
      const temp1 = (hh + s1 + ch + K[t] + w[t]) >>> 0;
      const s0 = rotr(a, 2) ^ rotr(a, 13) ^ rotr(a, 22);
      const maj = (a & b) ^ (a & c) ^ (b & c);
      const temp2 = (s0 + maj) >>> 0;
      hh = g;
      g = f;
      f = e;
      e = (d + temp1) >>> 0;
      d = c;
      c = b;
      b = a;
      a = (temp1 + temp2) >>> 0;
    }
    h[0] = (h[0] + a) >>> 0;
    h[1] = (h[1] + b) >>> 0;
    h[2] = (h[2] + c) >>> 0;
    h[3] = (h[3] + d) >>> 0;
    h[4] = (h[4] + e) >>> 0;
    h[5] = (h[5] + f) >>> 0;
    h[6] = (h[6] + g) >>> 0;
    h[7] = (h[7] + hh) >>> 0;
  }
  const out = new Uint8Array(32);
  const outView = new DataView(out.buffer);
  for (let i = 0; i < 8; i++) {
    outView.setUint32(i * 4, h[i]);
  }
  return out;
}

function concatBytes(a: Uint8Array, b: Uint8Array): Uint8Array {
  const out = new Uint8Array(a.length + b.length);
  out.set(a);
  out.set(b, a.length);
  return out;
}

// hmacSha256 计算 HMAC-SHA256（RFC 2104，块大小 64 字节）。
export function hmacSha256(key: Uint8Array, message: Uint8Array): Uint8Array {
  const blockSize = 64;
  let k = key;
  if (k.length > blockSize) {
    k = sha256(k);
  }
  const pad = new Uint8Array(blockSize);
  pad.set(k);
  const ipad = new Uint8Array(blockSize);
  const opad = new Uint8Array(blockSize);
  for (let i = 0; i < blockSize; i++) {
    ipad[i] = pad[i] ^ 0x36;
    opad[i] = pad[i] ^ 0x5c;
  }
  return sha256(concatBytes(opad, sha256(concatBytes(ipad, message))));
}

// utf8Encode 手工实现 UTF-8 编码（含代理对），避免依赖小程序低版本基础库缺失的 TextEncoder。
function utf8Encode(text: string): Uint8Array {
  const out: number[] = [];
  for (let i = 0; i < text.length; i++) {
    let code = text.charCodeAt(i);
    if (code >= 0xd800 && code <= 0xdbff && i + 1 < text.length) {
      const next = text.charCodeAt(i + 1);
      if (next >= 0xdc00 && next <= 0xdfff) {
        code = 0x10000 + ((code - 0xd800) << 10) + (next - 0xdc00);
        i++;
      }
    }
    if (code < 0x80) {
      out.push(code);
    } else if (code < 0x800) {
      out.push(0xc0 | (code >> 6), 0x80 | (code & 0x3f));
    } else if (code < 0x10000) {
      out.push(0xe0 | (code >> 12), 0x80 | ((code >> 6) & 0x3f), 0x80 | (code & 0x3f));
    } else {
      out.push(
        0xf0 | (code >> 18),
        0x80 | ((code >> 12) & 0x3f),
        0x80 | ((code >> 6) & 0x3f),
        0x80 | (code & 0x3f)
      );
    }
  }
  return new Uint8Array(out);
}

function toHex(data: Uint8Array): string {
  let s = '';
  for (let i = 0; i < data.length; i++) {
    s += ('0' + data[i].toString(16)).slice(-2);
  }
  return s;
}

const B64_CHARS = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';

// base64UrlEncodeRaw 输出不带填充的 base64url（与服务端 base64.RawURLEncoding 一致）。
function base64UrlEncodeRaw(data: Uint8Array): string {
  let s = '';
  for (let i = 0; i < data.length; i += 3) {
    const b0 = data[i];
    const b1 = i + 1 < data.length ? data[i + 1] : -1;
    const b2 = i + 2 < data.length ? data[i + 2] : -1;
    s += B64_CHARS.charAt(b0 >> 2);
    s += B64_CHARS.charAt(((b0 & 0x03) << 4) | (b1 >= 0 ? b1 >> 4 : 0));
    if (b1 >= 0) {
      s += B64_CHARS.charAt(((b1 & 0x0f) << 2) | (b2 >= 0 ? b2 >> 6 : 0));
    }
    if (b2 >= 0) {
      s += B64_CHARS.charAt(b2 & 0x3f);
    }
  }
  return s.replace(/\+/g, '-').replace(/\//g, '_');
}

// genTestUserSig 以 HMAC-SHA256 本地签发 UserSig，格式与 auth.Sign 完全一致：
// base64url(expire_at).hex(hmac_sha256(secret, "sdk_app_id:user_id:expire_at"))。
export function genTestUserSig(params: {
  secret: string;
  sdkAppId: string;
  userId: string;
  ttlSec?: number; // 默认 7 天
}): { userSig: string; expireAt: number } {
  const ttl = params.ttlSec ?? 7 * 24 * 3600;
  const expireAt = Math.floor(Date.now() / 1000) + ttl;
  const payload = `${params.sdkAppId}:${params.userId}:${expireAt}`;
  const sig = toHex(hmacSha256(utf8Encode(params.secret), utf8Encode(payload)));
  const meta = base64UrlEncodeRaw(utf8Encode(String(expireAt)));
  return { userSig: `${meta}.${sig}`, expireAt };
}
