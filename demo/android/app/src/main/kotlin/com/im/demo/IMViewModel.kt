package com.im.demo

import android.app.Application
import androidx.lifecycle.AndroidViewModel
import com.im.sdk.ConnectionState
import com.im.sdk.GenerateTestUserSig
import com.im.sdk.IMCallback
import com.im.sdk.IMEventListener
import com.im.sdk.MsgType
import com.im.sdk.SelfHostedIMClient
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import org.json.JSONArray
import org.json.JSONObject

// CallState 覆盖音视频通话 UI 状态机：idle / outgoing / incoming / in_call。
data class CallState(
    val phase: String = "idle",
    val callId: String = "",
    val peer: String = "",
    val mediaType: String = "video",
    val token: String = "",
    val roomId: String = "",
    val reason: String = "",
    val startedAt: Long = 0L
)

// UiEvent 为一次性提示事件（Toast 消费后置 null）。
data class UiEvent(val message: String, val toLogin: Boolean = false)

fun JSONArray.toJSONObjectList(): List<JSONObject> = (0 until length()).map { getJSONObject(it) }

class IMViewModel(app: Application) : AndroidViewModel(app) {

    var client: SelfHostedIMClient? = null
        private set

    private val _connState = MutableStateFlow(ConnectionState.DISCONNECTED)
    val connState = _connState.asStateFlow()

    private val _userId = MutableStateFlow("")
    val userId = _userId.asStateFlow()

    private val _conversations = MutableStateFlow<List<JSONObject>>(emptyList())
    val conversations = _conversations.asStateFlow()

    private val _unreadTotal = MutableStateFlow(0)
    val unreadTotal = _unreadTotal.asStateFlow()

    // peer -> 升序消息列表
    private val _messages = MutableStateFlow<Map<String, List<JSONObject>>>(emptyMap())
    val messages = _messages.asStateFlow()

    // peer -> 对端已读 msg_seq（己方消息已读回执展示）
    private val _peerReadSeq = MutableStateFlow<Map<String, Long>>(emptyMap())
    val peerReadSeq = _peerReadSeq.asStateFlow()

    private val _roamDone = MutableStateFlow<Map<String, Boolean>>(emptyMap())
    val roamDone = _roamDone.asStateFlow()

    private val _friends = MutableStateFlow<List<JSONObject>>(emptyList())
    val friends = _friends.asStateFlow()

    private val _applications = MutableStateFlow<List<JSONObject>>(emptyList())
    val applications = _applications.asStateFlow()

    private val _call = MutableStateFlow(CallState())
    val call = _call.asStateFlow()

    private val _event = MutableStateFlow<UiEvent?>(null)
    val event = _event.asStateFlow()

    // 当前打开的聊天对象（收到新消息时即时上报已读）
    var activePeer = ""

    private val listener = object : IMEventListener {
        override fun onStateChanged(state: ConnectionState) {
            _connState.value = state
        }

        override fun onC2CMessage(msg: JSONObject) {
            val from = msg.optString("from_id")
            val to = msg.optString("to_id")
            val peer = if (from == _userId.value) to else from
            val cur = _messages.value[peer] ?: emptyList()
            if (cur.none { it.optString("msg_id") == msg.optString("msg_id") }) {
                _messages.value = _messages.value + (peer to cur + msg)
            }
            if (peer == activePeer && from != _userId.value) {
                markRead(peer)
            }
        }

        override fun onC2CRevoke(event: JSONObject) {
            markRevoked(event.optString("msg_id"))
        }

        override fun onC2CRead(event: JSONObject) {
            // 服务端 push.c2c.read 中 from_id 即阅读者
            val reader = event.optString("from_id")
            _peerReadSeq.value = _peerReadSeq.value + (reader to event.optLong("read_seq"))
        }

        override fun onConversationUpdate(event: JSONObject) {
            upsertConversation(event)
            _unreadTotal.value = event.optInt("unread_total")
        }

        override fun onFriendRequest(event: JSONObject) {
            _applications.value = listOf(event) + _applications.value
        }

        override fun onFriendAdded(event: JSONObject) {
            loadFriends()
        }

        override fun onKicked(reason: String) {
            logoutLocal()
            _event.value = UiEvent("账号在他端登录（$reason）", toLogin = true)
        }

        override fun onSyncCompleted(resp: JSONObject) {
            val list = resp.optJSONArray("conversations")?.toJSONObjectList() ?: return
            val map = _conversations.value.associateBy { it.optString("conv_id") }.toMutableMap()
            list.forEach { map[it.optString("conv_id")] = it }
            _conversations.value = sortConversations(map.values.toList())
            _unreadTotal.value = resp.optInt("unread_total")
        }

        override fun onAVSignal(event: JSONObject) {
            handleAVSignal(event)
        }
    }

    // ---------- 连接生命周期 ----------

    fun login(wsUrl: String, sdkAppId: String, userId: String, secret: String) {
        val c = SelfHostedIMClient(wsUrl = wsUrl, sdkAppId = sdkAppId)
        c.addListener(listener)
        client = c
        _userId.value = userId
        // 本地调试签发 UserSig（仅 Demo 调试用，生产必须由业务服务端签发）
        val sig = GenerateTestUserSig.sign(secret, sdkAppId, userId)
        c.login(userId, sig, object : IMCallback<JSONObject> {
            override fun onSuccess(data: JSONObject) {
                afterLogin()
                _event.value = UiEvent("欢迎，$userId")
            }

            override fun onError(code: Int, message: String) {
                _event.value = UiEvent("登录失败：[$code] $message")
            }
        })
    }

    private fun afterLogin() {
        refreshConversations()
        loadFriends()
        loadApplications()
        client?.syncPull(null)
    }

    fun consumeEvent() {
        _event.value = null
    }

    fun logout() {
        val c = client
        logoutLocal()
        c?.logout(null)
    }

    private fun logoutLocal() {
        client?.removeListener(listener)
        client = null
        _connState.value = ConnectionState.DISCONNECTED
        _conversations.value = emptyList()
        _messages.value = emptyMap()
        _peerReadSeq.value = emptyMap()
        _roamDone.value = emptyMap()
        _friends.value = emptyList()
        _applications.value = emptyList()
        _call.value = CallState()
        activePeer = ""
    }

    // ---------- 会话 ----------

    private fun upsertConversation(conv: JSONObject) {
        val rest = _conversations.value.filter { it.optString("conv_id") != conv.optString("conv_id") }
        _conversations.value = sortConversations(listOf(conv) + rest)
    }

    private fun sortConversations(list: List<JSONObject>): List<JSONObject> =
        list.sortedWith(compareByDescending<JSONObject> { it.optBoolean("pinned") }
            .thenByDescending { it.optString("last_time").ifEmpty { it.optString("updated_at") } })

    fun refreshConversations() {
        client?.getConversationList(50, "", object : IMCallback<JSONObject> {
            override fun onSuccess(data: JSONObject) {
                _conversations.value = sortConversations(
                    data.optJSONArray("conversations")?.toJSONObjectList() ?: emptyList()
                )
                _unreadTotal.value = data.optInt("unread_total")
            }

            override fun onError(code: Int, message: String) {}
        })
    }

    fun deleteConversation(convId: String) {
        client?.deleteConversation(convId, object : IMCallback<JSONObject> {
            override fun onSuccess(data: JSONObject) {
                _conversations.value = _conversations.value.filter { it.optString("conv_id") != convId }
            }

            override fun onError(code: Int, message: String) {
                _event.value = UiEvent("删除会话失败：[$code] $message")
            }
        })
    }

    // ---------- 单聊消息 ----------

    fun convIdOf(peer: String): String {
        val self = _userId.value
        return if (self < peer) "c2c:$self:$peer" else "c2c:$peer:$self"
    }

    private fun markRevoked(msgId: String) {
        _messages.value = _messages.value.mapValues { (_, list) ->
            list.map { if (it.optString("msg_id") == msgId) it.put("status", "revoked") else it }
        }
    }

    fun loadRoam(peer: String, lastSeq: Long = 0) {
        client?.roamMessages(peer, lastSeq, 20, "older", object : IMCallback<JSONObject> {
            override fun onSuccess(data: JSONObject) {
                val older = data.optJSONArray("messages")?.toJSONObjectList()?.reversed() ?: emptyList()
                val cur = _messages.value[peer] ?: emptyList()
                val seen = cur.map { it.optString("msg_id") }.toSet()
                _messages.value = _messages.value + (peer to older.filter { it.optString("msg_id") !in seen } + cur)
                _roamDone.value = _roamDone.value + (peer to !data.optBoolean("has_more"))
                // 首屏时从会话同步对端已读游标
                val conv = _conversations.value.firstOrNull { it.optString("peer_id") == peer }
                if (conv != null) {
                    _peerReadSeq.value = _peerReadSeq.value + (peer to conv.optLong("peer_read_seq"))
                }
            }

            override fun onError(code: Int, message: String) {
                _event.value = UiEvent("漫游加载失败：[$code] $message")
            }
        })
    }

    // appendSelfMessage 用 c2c.send 回执补齐本连接发送方的本地消息列表。
    // push.c2c.msg 仅回显到其他连接，当前连接不会收到自己的下行推送。
    private fun appendSelfMessage(msg: JSONObject) {
        val peer = msg.optString("to_id")
        val cur = _messages.value[peer] ?: emptyList()
        if (cur.none { it.optString("msg_id") == msg.optString("msg_id") }) {
            _messages.value = _messages.value + (peer to cur + msg)
        }
    }

    fun sendText(peer: String, text: String) {
        val trimmed = text.trim()
        if (trimmed.isEmpty()) return
        val content = JSONObject().put("text", trimmed)
        client?.sendC2CMessage(peer, MsgType.TEXT, content, callback = object : IMCallback<JSONObject> {
            override fun onSuccess(data: JSONObject) {
                appendSelfMessage(
                    JSONObject()
                        .put("msg_id", data.optString("msg_id"))
                        .put("from_id", _userId.value)
                        .put("to_id", peer)
                        .put("msg_seq", data.optLong("msg_seq"))
                        .put("msg_type", MsgType.TEXT)
                        .put("content", content)
                        .put("status", "normal")
                        .put("created_at", data.optString("created_at"))
                )
            }

            override fun onError(code: Int, message: String) {
                _event.value = UiEvent("发送失败：[$code] $message")
            }
        })
    }

    fun sendImage(peer: String, filename: String, mime: String, bytes: ByteArray) {
        client?.uploadAndSendMedia(
            peer, MsgType.IMAGE, "image", filename, mime, bytes,
            callback = object : IMCallback<JSONObject> {
                override fun onSuccess(data: JSONObject) {
                    val content = JSONObject()
                        .put("url", data.optString("url"))
                        .put("mime", mime)
                        .put("size", bytes.size)
                    appendSelfMessage(
                        JSONObject()
                            .put("msg_id", data.optString("msg_id"))
                            .put("from_id", _userId.value)
                            .put("to_id", peer)
                            .put("msg_seq", data.optLong("msg_seq"))
                            .put("msg_type", MsgType.IMAGE)
                            .put("content", content)
                            .put("status", "normal")
                            .put("created_at", data.optString("created_at"))
                    )
                }

                override fun onError(code: Int, message: String) {
                    _event.value = UiEvent("图片发送失败：[$code] $message")
                }
            }
        )
    }

    fun revoke(msgId: String) {
        client?.revokeMessage(msgId, object : IMCallback<JSONObject> {
            override fun onSuccess(data: JSONObject) {
                markRevoked(msgId)
            }

            override fun onError(code: Int, message: String) {
                _event.value = UiEvent("撤回失败：[$code] $message")
            }
        })
    }

    // markRead 上报对 peer 的已读游标（服务端联动清零会话未读并回执对端）
    fun markRead(peer: String) {
        val lastFromPeer = (_messages.value[peer] ?: emptyList()).lastOrNull { it.optString("from_id") == peer }
            ?: return
        client?.markC2CRead(peer, lastFromPeer.optLong("msg_seq"), object : IMCallback<JSONObject> {
            override fun onSuccess(data: JSONObject) {}

            override fun onError(code: Int, message: String) {}
        })
    }

    // ---------- 好友 ----------

    fun loadFriends() {
        client?.getFriendList(100, "", object : IMCallback<JSONObject> {
            override fun onSuccess(data: JSONObject) {
                _friends.value = data.optJSONArray("friends")?.toJSONObjectList() ?: emptyList()
            }

            override fun onError(code: Int, message: String) {}
        })
    }

    fun loadApplications() {
        client?.getFriendApplications("pending", 50, object : IMCallback<JSONObject> {
            override fun onSuccess(data: JSONObject) {
                _applications.value = data.optJSONArray("applications")?.toJSONObjectList() ?: emptyList()
            }

            override fun onError(code: Int, message: String) {}
        })
    }

    fun addFriend(toUserId: String, message: String) {
        client?.addFriend(toUserId, message, "", object : IMCallback<JSONObject> {
            override fun onSuccess(data: JSONObject) {
                _event.value = UiEvent("好友申请已发送")
            }

            override fun onError(code: Int, message: String) {
                _event.value = UiEvent("申请失败：[$code] $message")
            }
        })
    }

    fun respondFriend(requestId: String, action: String) {
        client?.respondFriend(requestId, action, "", object : IMCallback<JSONObject> {
            override fun onSuccess(data: JSONObject) {
                _applications.value = _applications.value.filter { it.optString("request_id") != requestId }
                if (action == "accept") loadFriends()
            }

            override fun onError(code: Int, message: String) {
                _event.value = UiEvent("操作失败：[$code] $message")
            }
        })
    }

    fun removeFriend(peerId: String) {
        client?.deleteFriend(peerId, object : IMCallback<JSONObject> {
            override fun onSuccess(data: JSONObject) {
                _friends.value = _friends.value.filter { it.optString("peer_id") != peerId }
            }

            override fun onError(code: Int, message: String) {
                _event.value = UiEvent("删除失败：[$code] $message")
            }
        })
    }

    // ---------- 音视频通话信令 ----------

    fun startCall(peer: String, mediaType: String) {
        val c = client ?: return
        if (_call.value.phase != "idle") return
        c.avInvite(listOf(peer), mediaType, 60, JSONObject(), object : IMCallback<JSONObject> {
            override fun onSuccess(data: JSONObject) {
                _call.value = CallState(
                    phase = "outgoing",
                    callId = data.optString("call_id"),
                    peer = peer,
                    mediaType = mediaType,
                    token = data.optString("token"),
                    roomId = data.optString("room_id")
                )
            }

            override fun onError(code: Int, message: String) {
                _event.value = UiEvent("呼叫失败：[$code] $message")
            }
        })
    }

    fun acceptCall() {
        val c = client ?: return
        if (_call.value.phase != "incoming") return
        c.avAccept(_call.value.callId, object : IMCallback<JSONObject> {
            override fun onSuccess(data: JSONObject) {
                _call.value = _call.value.copy(
                    phase = "in_call",
                    token = data.optString("token"),
                    roomId = data.optString("room_id"),
                    startedAt = System.currentTimeMillis()
                )
            }

            override fun onError(code: Int, message: String) {
                _event.value = UiEvent("接听失败：[$code] $message")
            }
        })
    }

    fun rejectCall() {
        if (_call.value.phase != "incoming") return
        client?.avReject(_call.value.callId, emptyCallback())
        _call.value = CallState()
    }

    fun cancelCall() {
        if (_call.value.phase != "outgoing") return
        client?.avCancel(_call.value.callId, emptyCallback())
        _call.value = CallState()
    }

    fun hangupCall() {
        if (_call.value.phase != "in_call") return
        client?.avHangup(_call.value.callId, emptyCallback())
        _call.value = CallState()
    }

    fun clearCallReason() {
        _call.value = _call.value.copy(reason = "")
    }

    private fun endCallWithReason(reason: String) {
        _call.value = CallState(reason = reason)
    }

    private fun handleAVSignal(e: JSONObject) {
        val call = _call.value
        when (e.optString("event")) {
            "invite" -> {
                if (call.phase == "idle") {
                    _call.value = CallState(
                        phase = "incoming",
                        callId = e.optString("call_id"),
                        peer = e.optString("caller"),
                        mediaType = e.optString("media_type").ifEmpty { "video" }
                    )
                }
            }

            "accepted" -> {
                if (call.phase == "outgoing" && e.optString("call_id") == call.callId) {
                    _call.value = call.copy(phase = "in_call", startedAt = System.currentTimeMillis())
                }
            }

            "rejected" -> if (e.optString("call_id") == call.callId) endCallWithReason("对方已拒绝")
            "canceled" -> if (e.optString("call_id") == call.callId) endCallWithReason("对方已取消呼叫")
            "hangup" -> if (e.optString("call_id") == call.callId) endCallWithReason("对方已挂断")
            "timeout" -> if (e.optString("call_id") == call.callId) endCallWithReason("呼叫超时未接听")
            "busy" -> if (e.optString("call_id") == call.callId) endCallWithReason("对方忙线中")
            "accepted_by_other" -> {
                if (call.phase == "incoming" && e.optString("call_id") == call.callId) {
                    _call.value = CallState()
                }
            }
        }
    }

    private fun emptyCallback() = object : IMCallback<JSONObject> {
        override fun onSuccess(data: JSONObject) {}
        override fun onError(code: Int, message: String) {}
    }
}
