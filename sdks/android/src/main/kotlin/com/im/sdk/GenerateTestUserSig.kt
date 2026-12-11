package com.im.sdk

import android.util.Base64
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

/**
 * UserSig 本地调试签发工具（对齐服务端 internal/auth/usersig.go 的 Sign）。
 *
 * 安全警示：仅限本地联调使用！密钥内置在客户端等同于公开，生产环境必须由业务服务端签发 UserSig。
 */
object GenerateTestUserSig {

    /**
     * 以 HMAC-SHA256 本地签发 UserSig，输出格式 base64url(expire_at).hex(hmac)，
     * 载荷明文为 "sdk_app_id:user_id:expire_at"。
     */
    @JvmStatic
    fun sign(secret: String, sdkAppId: String, userId: String, ttlSec: Long = 7L * 24 * 3600): String {
        val expireAt = System.currentTimeMillis() / 1000 + ttlSec
        val payload = "$sdkAppId:$userId:$expireAt"
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(SecretKeySpec(secret.toByteArray(Charsets.UTF_8), "HmacSHA256"))
        val sig = mac.doFinal(payload.toByteArray(Charsets.UTF_8)).toHex()
        val meta = Base64.encodeToString(
            expireAt.toString().toByteArray(Charsets.UTF_8),
            Base64.URL_SAFE or Base64.NO_WRAP or Base64.NO_PADDING
        )
        return "$meta.$sig"
    }

    private fun ByteArray.toHex(): String {
        val sb = StringBuilder(size * 2)
        for (b in this) {
            sb.append(((b.toInt() shr 4) and 0xF).toString(16)).append((b.toInt() and 0xF).toString(16))
        }
        return sb.toString()
    }
}
