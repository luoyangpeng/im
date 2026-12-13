package com.im.sdk

import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger

/**
 * 自建 IM 协议消息类型常量（对齐 docs/architecture/04-protocol-api.md）。
 */
object MsgType {
    const val TEXT = 1
    const val IMAGE = 2
    const val SOUND = 3
    const val VIDEO = 4
    const val FILE = 5
    const val LOCATION = 6
    const val FACE = 7
    const val CUSTOM = 8
}

/**
 * 客户端连接状态。
 */
enum class ConnectionState {
    DISCONNECTED,
    CONNECTING,
    CONNECTED,
    LOGGED_IN,
    KICKED
}

/**
 * 异步请求回调。
 */
interface IMCallback<T> {
    fun onSuccess(data: T)
    fun onError(code: Int, message: String)
}

/**
 * 服务端下行事件监听器。
 */
interface IMEventListener {
    fun onStateChanged(state: ConnectionState) {}
    fun onC2CMessage(msg: JSONObject) {}
    fun onC2CRevoke(event: JSONObject) {}
    fun onC2CRead(event: JSONObject) {}
    fun onConversationUpdate(event: JSONObject) {}
    fun onFriendRequest(event: JSONObject) {}
    fun onFriendAdded(event: JSONObject) {}
    fun onKicked(reason: String) {}
    fun onSyncCompleted(resp: JSONObject) {}

    /**
     * 音视频信令下行事件（push.av.* 统一入口，body 内 event 字段标识子类型：
     * invite / accepted / rejected / canceled / hangup / timeout / busy / accepted_by_other）。
     */
    fun onAVSignal(event: JSONObject) {}
}

/**
 * SelfHostedIMClient 为原生 Android 轻量自建 IM 客户端。
 * 直接复用项目现有 OkHttp 依赖，不引入重型三方框架；内置 30s 心跳、指数退避重连与断网 sync.pull 补齐。
 */
class SelfHostedIMClient(
    private val wsUrl: String,
    private val sdkAppId: String,
    private val deviceId: String = "and_${UUID.randomUUID()}",
    private val httpClient: OkHttpClient = OkHttpClient.Builder()
        .pingInterval(30, TimeUnit.SECONDS)
        .readTimeout(0, TimeUnit.MILLISECONDS)
        .build(),
    private val heartbeatIntervalSec: Long = 30L,
    private val requestTimeoutMs: Long = 10_000L
) {
    private data class PendingReq(
        val callback: IMCallback<JSONObject>,
        val timeoutTask: ScheduledFuture<*>
    )

    private val scheduler = Executors.newSingleThreadScheduledExecutor { r ->
        Thread(r, "im-sdk-scheduler").apply { isDaemon = true }
    }
    private val pending = ConcurrentHashMap<String, PendingReq>()
    private val listeners = ConcurrentHashMap.newKeySet<IMEventListener>()
    private val manualClosed = AtomicBoolean(false)
    private val reconnectAttempts = AtomicInteger(0)

    @Volatile
    private var webSocket: WebSocket? = null
    @Volatile
    private var state: ConnectionState = ConnectionState.DISCONNECTED
    @Volatile
    private var currentUserId: String = ""
    @Volatile
    private var currentUserSig: String = ""
    @Volatile
    private var lastSyncCursor: String = ""
    @Volatile
    private var heartbeatTask: ScheduledFuture<*>? = null
    @Volatile
    private var reconnectTask: ScheduledFuture<*>? = null

    fun addListener(listener: IMEventListener) {
        listeners.add(listener)
    }

    fun removeListener(listener: IMEventListener) {
        listeners.remove(listener)
    }

    fun getState(): ConnectionState = state

    /**
     * 建立 WebSocket 连接并执行 auth.login。
     */
    fun login(userId: String, userSig: String, callback: IMCallback<JSONObject>? = null) {
        currentUserId = userId
        currentUserSig = userSig
        manualClosed.set(false)
        reconnectAttempts.set(0)
        connectInternal(callback, isReconnect = false)
    }

    /**
     * 主动登出并停止自动重连与心跳。
     */
    fun logout(callback: IMCallback<JSONObject>? = null) {
        manualClosed.set(true)
        stopTimers()
        if (state == ConnectionState.LOGGED_IN) {
            request("auth.logout", JSONObject(), object : IMCallback<JSONObject> {
                override fun onSuccess(data: JSONObject) {
                    closeSocket()
                    updateState(ConnectionState.DISCONNECTED)
                    callback?.onSuccess(data)
                }

                override fun onError(code: Int, message: String) {
                    closeSocket()
                    updateState(ConnectionState.DISCONNECTED)
                    callback?.onSuccess(JSONObject())
                }
            })
        } else {
            closeSocket()
            updateState(ConnectionState.DISCONNECTED)
            callback?.onSuccess(JSONObject())
        }
    }

    /**
     * App 切回前台或网络恢复时调用，快速探测连接并触发增量同步。
     */
    fun onAppForeground() {
        if (manualClosed.get() || currentUserId.isEmpty()) return
        if (state == ConnectionState.LOGGED_IN) {
            request("ping", JSONObject(), object : IMCallback<JSONObject> {
                override fun onSuccess(data: JSONObject) {
                    syncPull(null)
                }

                override fun onError(code: Int, message: String) {
                    closeSocket()
                    scheduleReconnect(200)
                }
            })
        } else if (state == ConnectionState.DISCONNECTED) {
            scheduleReconnect(100)
        }
    }

    fun sendC2CMessage(
        to: String,
        msgType: Int,
        content: JSONObject,
        clientMsgId: String = "c_${UUID.randomUUID()}",
        callback: IMCallback<JSONObject>
    ) {
        val body = JSONObject()
            .put("to", to)
            .put("type", msgType)
            .put("content", content)
            .put("client_msg_id", clientMsgId)
        request("c2c.send", body, callback)
    }

    /**
     * 富媒体完整上传并发送：media.prepare -> OkHttp PUT 直传 OSS -> media.finish -> c2c.send。
     */
    fun uploadAndSendMedia(
        to: String,
        msgType: Int,
        mediaType: String,
        filename: String,
        mime: String,
        bytes: ByteArray,
        extraMeta: JSONObject = JSONObject(),
        callback: IMCallback<JSONObject>
    ) {
        val prepBody = JSONObject()
            .put("media_type", mediaType)
            .put("filename", filename)
            .put("mime", mime)
            .put("size", bytes.size)
        request("media.prepare", prepBody, object : IMCallback<JSONObject> {
            override fun onSuccess(prep: JSONObject) {
                val uploadUrl = prep.optString("upload_url")
                val objectKey = prep.optString("object_key")
                val putReq = Request.Builder()
                    .url(uploadUrl)
                    .put(bytes.toRequestBody(mime.toMediaType()))
                    .build()
                httpClient.newCall(putReq).enqueue(object : okhttp3.Callback {
                    override fun onFailure(call: okhttp3.Call, e: IOException) {
                        callback.onError(3003, e.message ?: "upload failed")
                    }

                    override fun onResponse(call: okhttp3.Call, response: Response) {
                        response.use {
                            if (!it.isSuccessful) {
                                callback.onError(3003, "upload http ${it.code}")
                                return
                            }
                            val finBody = JSONObject()
                                .put("object_key", objectKey)
                                .put("size", bytes.size)
                                .put("width", extraMeta.optInt("width", 0))
                                .put("height", extraMeta.optInt("height", 0))
                                .put("duration", extraMeta.optInt("duration", 0))
                            request("media.finish", finBody, object : IMCallback<JSONObject> {
                                override fun onSuccess(fin: JSONObject) {
                                    val content = JSONObject(extraMeta.toString())
                                        .put("url", fin.optString("url"))
                                        .put("object_key", objectKey)
                                        .put("mime", mime)
                                        .put("size", bytes.size)
                                    // 回执合并媒体 url，便于发送方当前连接本地展示（与 ts-core uploadAndSendMedia 一致）
                                    sendC2CMessage(to, msgType, content, callback = object : IMCallback<JSONObject> {
                                        override fun onSuccess(data: JSONObject) {
                                            callback.onSuccess(
                                                data.put("url", fin.optString("url"))
                                            )
                                        }

                                        override fun onError(code: Int, message: String) {
                                            callback.onError(code, message)
                                        }
                                    })
                                }

                                override fun onError(code: Int, message: String) {
                                    callback.onError(code, message)
                                }
                            })
                        }
                    }
                })
            }

            override fun onError(code: Int, message: String) {
                callback.onError(code, message)
            }
        })
    }

    fun roamMessages(
        peer: String,
        lastSeq: Long = 0,
        count: Int = 20,
        direction: String = "older",
        callback: IMCallback<JSONObject>
    ) {
        val body = JSONObject()
            .put("peer", peer)
            .put("last_seq", lastSeq)
            .put("count", count)
            .put("direction", direction)
        request("c2c.roam", body, callback)
    }

    fun revokeMessage(msgId: String, callback: IMCallback<JSONObject>) {
        request("c2c.revoke", JSONObject().put("msg_id", msgId), callback)
    }

    fun markC2CRead(peer: String, readSeq: Long, callback: IMCallback<JSONObject>) {
        request("c2c.read", JSONObject().put("peer", peer).put("read_seq", readSeq), callback)
    }

    fun getConversationList(limit: Int = 20, cursor: String = "", callback: IMCallback<JSONObject>) {
        request("conv.list", JSONObject().put("limit", limit).put("cursor", cursor), callback)
    }

    fun pinConversation(convId: String, enabled: Boolean, callback: IMCallback<JSONObject>) {
        request("conv.pin", JSONObject().put("conv_id", convId).put("enabled", enabled), callback)
    }

    fun muteConversation(convId: String, enabled: Boolean, callback: IMCallback<JSONObject>) {
        request("conv.mute", JSONObject().put("conv_id", convId).put("enabled", enabled), callback)
    }

    fun deleteConversation(convId: String, callback: IMCallback<JSONObject>) {
        request("conv.delete", JSONObject().put("conv_id", convId), callback)
    }

    fun syncPull(callback: IMCallback<JSONObject>?, limit: Int = 100) {
        val body = JSONObject().put("updated_after", lastSyncCursor).put("limit", limit)
        request("sync.pull", body, object : IMCallback<JSONObject> {
            override fun onSuccess(data: JSONObject) {
                val next = data.optString("next_updated_after", "").ifEmpty { data.optString("server_time", "") }
                if (next.isNotEmpty()) {
                    lastSyncCursor = next
                }
                listeners.forEach { it.onSyncCompleted(data) }
                callback?.onSuccess(data)
            }

            override fun onError(code: Int, message: String) {
                callback?.onError(code, message)
            }
        })
    }

    fun getProfiles(userIds: List<String>, callback: IMCallback<JSONObject>) {
        request("profile.get", JSONObject().put("user_ids", JSONArray(userIds)), callback)
    }

    fun setProfile(profile: JSONObject, callback: IMCallback<JSONObject>) {
        request("profile.set", profile, callback)
    }

    fun addFriend(toUserId: String, message: String = "", remark: String = "", callback: IMCallback<JSONObject>) {
        val body = JSONObject().put("to_user_id", toUserId).put("message", message).put("remark", remark)
        request("friend.add", body, callback)
    }

    fun respondFriend(requestId: String, action: String, remark: String = "", callback: IMCallback<JSONObject>) {
        val body = JSONObject().put("request_id", requestId).put("action", action).put("remark", remark)
        request("friend.response", body, callback)
    }

    fun deleteFriend(peerId: String, callback: IMCallback<JSONObject>) {
        request("friend.delete", JSONObject().put("peer_id", peerId), callback)
    }

    fun getFriendList(limit: Int = 50, cursor: String = "", callback: IMCallback<JSONObject>) {
        request("friend.list", JSONObject().put("limit", limit).put("cursor", cursor), callback)
    }

    /** 查询发给当前用户的好友申请列表；status 取 pending / all。 */
    fun getFriendApplications(status: String = "pending", limit: Int = 50, callback: IMCallback<JSONObject>) {
        request("friend.application.list", JSONObject().put("status", status).put("limit", limit), callback)
    }

    fun addBlacklist(peerId: String, callback: IMCallback<JSONObject>) {
        request("blacklist.add", JSONObject().put("peer_id", peerId), callback)
    }

    fun removeBlacklist(peerId: String, callback: IMCallback<JSONObject>) {
        request("blacklist.remove", JSONObject().put("peer_id", peerId), callback)
    }

    fun getBlacklist(limit: Int = 50, cursor: String = "", callback: IMCallback<JSONObject>) {
        request("blacklist.list", JSONObject().put("limit", limit).put("cursor", cursor), callback)
    }

    /**
     * 发起音视频呼叫；服务端创建媒体房、签发主叫 Token，并向被叫下行 push.av.invite。
     */
    fun avInvite(
        callees: List<String>,
        mediaType: String,
        timeoutSec: Int = 60,
        extra: JSONObject = JSONObject(),
        callback: IMCallback<JSONObject>
    ) {
        val body = JSONObject()
            .put("callees", JSONArray(callees))
            .put("media_type", mediaType)
            .put("timeout_sec", timeoutSec)
            .put("extra", extra)
        request("av.invite", body, callback)
    }

    /**
     * 被叫接听，返回媒体房 Token 并通知主叫 push.av.accepted。
     */
    fun avAccept(callId: String, callback: IMCallback<JSONObject>) {
        request("av.accept", JSONObject().put("call_id", callId), callback)
    }

    /**
     * 被叫拒绝，主叫将收到 push.av.rejected。
     */
    fun avReject(callId: String, callback: IMCallback<JSONObject>) {
        request("av.reject", JSONObject().put("call_id", callId), callback)
    }

    /**
     * 主叫在无人接通前取消呼叫，被叫将收到 push.av.canceled。
     */
    fun avCancel(callId: String, callback: IMCallback<JSONObject>) {
        request("av.cancel", JSONObject().put("call_id", callId), callback)
    }

    /**
     * 接通后任一方挂断，其余参与方将收到 push.av.hangup。
     */
    fun avHangup(callId: String, callback: IMCallback<JSONObject>) {
        request("av.hangup", JSONObject().put("call_id", callId), callback)
    }

    private fun connectInternal(loginCallback: IMCallback<JSONObject>?, isReconnect: Boolean) {
        closeSocket()
        updateState(ConnectionState.CONNECTING)
        val req = Request.Builder().url(wsUrl).build()
        webSocket = httpClient.newWebSocket(req, object : WebSocketListener() {
            override fun onOpen(ws: WebSocket, response: Response) {
                updateState(ConnectionState.CONNECTED)
                val body = JSONObject()
                    .put("user_id", currentUserId)
                    .put("user_sig", currentUserSig)
                    .put("platform", "android")
                    .put("device_id", deviceId)
                request("auth.login", body, object : IMCallback<JSONObject> {
                    override fun onSuccess(data: JSONObject) {
                        reconnectAttempts.set(0)
                        updateState(ConnectionState.LOGGED_IN)
                        startHeartbeat()
                        if (isReconnect) {
                            syncPull(null)
                        }
                        loginCallback?.onSuccess(data)
                    }

                    override fun onError(code: Int, message: String) {
                        loginCallback?.onError(code, message)
                        if (code == 1001 || code == 1002 || code == 1008) {
                            // 鉴权/失效错误不盲目重连，等待业务刷新 UserSig
                            manualClosed.set(true)
                        }
                        closeSocket()
                    }
                })
            }

            override fun onMessage(ws: WebSocket, text: String) {
                handleFrame(text)
            }

            override fun onFailure(ws: WebSocket, t: Throwable, response: Response?) {
                onDisconnected(t.message ?: "ws failure")
                loginCallback?.onError(9000, t.message ?: "ws failure")
            }

            override fun onClosed(ws: WebSocket, code: Int, reason: String) {
                onDisconnected(reason)
            }
        })
    }

    private fun handleFrame(raw: String) {
        val frame = try {
            JSONObject(raw)
        } catch (_: Exception) {
            return
        }
        val reqId = frame.optString("req_id", "")
        if (reqId.isNotEmpty()) {
            val p = pending.remove(reqId)
            if (p != null) {
                p.timeoutTask.cancel(false)
                val code = frame.optInt("code", 0)
                if (code == 0) {
                    p.callback.onSuccess(frame.optJSONObject("body") ?: JSONObject())
                } else {
                    p.callback.onError(code, frame.optString("msg", "error"))
                }
                return
            }
        }
        val body = frame.optJSONObject("body") ?: JSONObject()
        when (frame.optString("cmd")) {
            "push.c2c.msg" -> listeners.forEach { it.onC2CMessage(body) }
            "push.c2c.revoke" -> listeners.forEach { it.onC2CRevoke(body) }
            "push.c2c.read" -> listeners.forEach { it.onC2CRead(body) }
            "push.conv.update" -> listeners.forEach { it.onConversationUpdate(body) }
            "push.friend.request" -> listeners.forEach { it.onFriendRequest(body) }
            "push.friend.added" -> listeners.forEach { it.onFriendAdded(body) }
            "push.auth.kick" -> {
                manualClosed.set(true)
                stopTimers()
                updateState(ConnectionState.KICKED)
                val reason = body.optString("reason", "kicked")
                request("auth.kick_ack", JSONObject(), object : IMCallback<JSONObject> {
                    override fun onSuccess(data: JSONObject) {}
                    override fun onError(code: Int, message: String) {}
                })
                listeners.forEach { it.onKicked(reason) }
            }
            else -> {
                val cmd = frame.optString("cmd", "")
                // 音视频信令一族统一透传为 onAVSignal，事件子类型取 cmd 后缀。
                if (cmd.startsWith("push.av.")) {
                    body.put("event", cmd.removePrefix("push.av."))
                    listeners.forEach { it.onAVSignal(body) }
                }
            }
        }
    }

    private fun request(cmd: String, body: JSONObject, callback: IMCallback<JSONObject>) {
        val ws = webSocket
        if (ws == null) {
            callback.onError(1003, "not connected")
            return
        }
        val reqId = "r_${UUID.randomUUID()}"
        val frame = JSONObject()
            .put("ver", 1)
            .put("cmd", cmd)
            .put("req_id", reqId)
            .put("sdk_app_id", sdkAppId)
            .put("user_id", currentUserId)
            .put("body", body)

        val timeoutTask = scheduler.schedule({
            val p = pending.remove(reqId)
            p?.callback?.onError(9000, "request timeout: $cmd")
        }, requestTimeoutMs, TimeUnit.MILLISECONDS)

        pending[reqId] = PendingReq(callback, timeoutTask)
        if (!ws.send(frame.toString())) {
            pending.remove(reqId)?.timeoutTask?.cancel(false)
            callback.onError(9000, "ws send failed")
        }
    }

    private fun startHeartbeat() {
        heartbeatTask?.cancel(false)
        heartbeatTask = scheduler.scheduleAtFixedRate({
            if (state != ConnectionState.LOGGED_IN) return@scheduleAtFixedRate
            request("ping", JSONObject(), object : IMCallback<JSONObject> {
                override fun onSuccess(data: JSONObject) {}
                override fun onError(code: Int, message: String) {
                    closeSocket()
                    scheduleReconnect()
                }
            })
        }, heartbeatIntervalSec, heartbeatIntervalSec, TimeUnit.SECONDS)
    }

    private fun onDisconnected(reason: String) {
        heartbeatTask?.cancel(false)
        failAllPending(reason)
        if (state != ConnectionState.KICKED) {
            updateState(ConnectionState.DISCONNECTED)
        }
        if (!manualClosed.get() && state != ConnectionState.KICKED) {
            scheduleReconnect()
        }
    }

    private fun scheduleReconnect(overrideMs: Long? = null) {
        if (manualClosed.get() || currentUserId.isEmpty()) return
        val attempt = reconnectAttempts.getAndIncrement()
        val delayMs = overrideMs ?: minOf(1000L shl minOf(attempt, 5), 30_000L)
        reconnectTask?.cancel(false)
        reconnectTask = scheduler.schedule({
            if (!manualClosed.get()) {
                connectInternal(null, isReconnect = true)
            }
        }, delayMs, TimeUnit.MILLISECONDS)
    }

    private fun closeSocket() {
        webSocket?.close(1000, "closing")
        webSocket = null
    }

    private fun stopTimers() {
        heartbeatTask?.cancel(false)
        reconnectTask?.cancel(false)
    }

    private fun failAllPending(reason: String) {
        val keys = pending.keys.toList()
        for (k in keys) {
            val p = pending.remove(k)
            p?.timeoutTask?.cancel(false)
            p?.callback?.onError(9000, reason)
        }
    }

    private fun updateState(next: ConnectionState) {
        if (state != next) {
            state = next
            listeners.forEach { it.onStateChanged(next) }
        }
    }
}
