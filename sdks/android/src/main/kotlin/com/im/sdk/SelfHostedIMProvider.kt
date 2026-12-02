package com.im.sdk

import org.json.JSONObject

/**
 * 业务后端登录接口下发的灰度路由配置。
 */
data class IMRouteConfig(
    val provider: String, // "tencent" | "self"
    val sdkAppId: String,
    val userId: String,
    val userSig: String,
    val wsUrl: String = ""
)

/**
 * 对应现有 Android 业务侧统一 IM 管理层接口；业务页面与 ViewModel 零改动。
 */
interface UnifiedIMProvider {
    fun login(userId: String, userSig: String, cb: IMCallback<Unit>)
    fun logout(cb: IMCallback<Unit>)
    fun sendText(to: String, text: String, cb: IMCallback<String>)
    fun sendCustom(to: String, payload: JSONObject, cb: IMCallback<String>)
    fun getConversationList(limit: Int, cb: IMCallback<JSONObject>)
    fun roamMessages(peer: String, lastSeq: Long, count: Int, cb: IMCallback<JSONObject>)
    fun markRead(peer: String, readSeq: Long, cb: IMCallback<Unit>)
    fun revokeMessage(msgId: String, cb: IMCallback<Unit>)
}

/**
 * 自建 IM Provider 实现：将 SelfHostedIMClient 适配到现有 UnifiedIMProvider。
 */
class SelfHostedIMProvider(
    private val client: SelfHostedIMClient
) : UnifiedIMProvider {

    override fun login(userId: String, userSig: String, cb: IMCallback<Unit>) {
        client.login(userId, userSig, wrapUnit(cb))
    }

    override fun logout(cb: IMCallback<Unit>) {
        client.logout(wrapUnit(cb))
    }

    override fun sendText(to: String, text: String, cb: IMCallback<String>) {
        client.sendC2CMessage(to, MsgType.TEXT, JSONObject().put("text", text), callback = object : IMCallback<JSONObject> {
            override fun onSuccess(data: JSONObject) = cb.onSuccess(data.optString("msg_id"))
            override fun onError(code: Int, message: String) = cb.onError(code, message)
        })
    }

    override fun sendCustom(to: String, payload: JSONObject, cb: IMCallback<String>) {
        client.sendC2CMessage(to, MsgType.CUSTOM, payload, callback = object : IMCallback<JSONObject> {
            override fun onSuccess(data: JSONObject) = cb.onSuccess(data.optString("msg_id"))
            override fun onError(code: Int, message: String) = cb.onError(code, message)
        })
    }

    override fun getConversationList(limit: Int, cb: IMCallback<JSONObject>) {
        client.getConversationList(limit = limit, callback = cb)
    }

    override fun roamMessages(peer: String, lastSeq: Long, count: Int, cb: IMCallback<JSONObject>) {
        client.roamMessages(peer = peer, lastSeq = lastSeq, count = count, callback = cb)
    }

    override fun markRead(peer: String, readSeq: Long, cb: IMCallback<Unit>) {
        client.markC2CRead(peer, readSeq, wrapUnit(cb))
    }

    override fun revokeMessage(msgId: String, cb: IMCallback<Unit>) {
        client.revokeMessage(msgId, wrapUnit(cb))
    }

    private fun wrapUnit(cb: IMCallback<Unit>) = object : IMCallback<JSONObject> {
        override fun onSuccess(data: JSONObject) = cb.onSuccess(Unit)
        override fun onError(code: Int, message: String) = cb.onError(code, message)
    }
}
