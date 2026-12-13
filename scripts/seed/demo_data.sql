-- 本地开发演示种子数据（租户 sdk_app_id=10001）
-- 场景：虚构公司「星河科技」IM 协作一周内的真实业务痕迹
-- 用法（PowerShell）：
--   & "C:\Program Files\MySQL\MySQL Server 8.0\bin\mysql.exe" -uroot -proot --default-character-set=utf8mb4 im < scripts/seed/demo_data.sql
-- 可重复执行：先按租户清理再写入。

SET NAMES utf8mb4;
SET time_zone = '+00:00';

START TRANSACTION;

-- ---------------------------------------------------------------------------
-- 清理本租户旧数据（子表优先）
-- ---------------------------------------------------------------------------
DELETE FROM im_c2c_messages        WHERE sdk_app_id = '10001';
DELETE FROM im_group_messages      WHERE sdk_app_id = '10001';
DELETE FROM im_conversations       WHERE sdk_app_id = '10001';
DELETE FROM im_group_members       WHERE sdk_app_id = '10001';
DELETE FROM im_group_join_requests WHERE sdk_app_id = '10001';
DELETE FROM im_groups              WHERE sdk_app_id = '10001';
DELETE FROM im_friend_requests     WHERE sdk_app_id = '10001';
DELETE FROM im_relations           WHERE sdk_app_id = '10001';
DELETE FROM im_devices             WHERE sdk_app_id = '10001';
DELETE FROM im_user_tags           WHERE sdk_app_id = '10001';
DELETE FROM im_moderation_hits     WHERE sdk_app_id = '10001';
DELETE FROM im_moderation_words    WHERE sdk_app_id = '10001';
DELETE FROM im_moderation_strategies WHERE sdk_app_id = '10001';
DELETE FROM im_av_calls            WHERE sdk_app_id = '10001';
DELETE FROM im_desk_sessions       WHERE sdk_app_id = '10001';
DELETE FROM im_desk_agents         WHERE sdk_app_id = '10001';
DELETE FROM im_desk_knowledge_docs WHERE sdk_app_id = '10001';
DELETE FROM im_desk_bots           WHERE sdk_app_id = '10001';
DELETE FROM im_desk_skill_groups   WHERE sdk_app_id = '10001';
DELETE FROM im_push_campaigns      WHERE sdk_app_id = '10001';
DELETE FROM im_admin_audit_logs    WHERE sdk_app_id = '10001';
DELETE FROM im_app_configs         WHERE sdk_app_id = '10001';
DELETE FROM im_profiles            WHERE sdk_app_id = '10001';
DELETE FROM im_accounts            WHERE sdk_app_id = '10001';

-- ---------------------------------------------------------------------------
-- 账号
-- ---------------------------------------------------------------------------
INSERT INTO im_accounts (sdk_app_id, user_id, status, created_at, updated_at) VALUES
('10001', 'u_chenhao',        'active',   '2025-03-01 02:00:00.000000', '2026-12-10 01:00:00.000000'),
('10001', 'u_linyue',         'active',   '2025-03-01 02:05:00.000000', '2026-12-11 03:20:00.000000'),
('10001', 'u_zhangwei',       'active',   '2025-03-02 01:10:00.000000', '2026-12-11 08:00:00.000000'),
('10001', 'u_liuna',          'active',   '2025-03-02 01:15:00.000000', '2026-12-12 01:30:00.000000'),
('10001', 'u_wangqiang',      'active',   '2025-04-08 03:00:00.000000', '2026-12-12 02:10:00.000000'),
('10001', 'u_zhoumin',        'active',   '2025-04-10 04:00:00.000000', '2026-12-11 09:40:00.000000'),
('10001', 'u_sunlei',         'active',   '2025-05-12 02:30:00.000000', '2026-12-12 00:50:00.000000'),
('10001', 'u_huangjie',       'active',   '2025-05-20 06:00:00.000000', '2026-12-10 11:00:00.000000'),
('10001', 'u_xiaoyu',         'active',   '2025-06-01 01:00:00.000000', '2026-12-12 03:00:00.000000'),
('10001', 'u_gaofeng',        'active',   '2025-06-15 02:00:00.000000', '2026-12-11 07:15:00.000000'),
('10001', 'u_meiling',        'active',   '2025-07-01 01:30:00.000000', '2026-12-12 01:00:00.000000'),
('10001', 'u_agent_xiaoli',   'active',   '2025-07-01 01:35:00.000000', '2026-12-12 01:05:00.000000'),
('10001', 'u_agent_daming',   'active',   '2025-07-01 01:36:00.000000', '2026-12-12 01:06:00.000000'),
('10001', 'u_newcomer',       'active',   '2026-11-20 02:00:00.000000', '2026-12-11 02:00:00.000000'),
('10001', 'u_vip_customer',   'active',   '2026-01-08 03:00:00.000000', '2026-12-12 02:40:00.000000'),
('10001', 'u_blocked_spam',   'disabled', '2026-08-01 08:00:00.000000', '2026-11-01 08:00:00.000000'),
('10001', 'desk_svc_support', 'active',   '2025-07-01 01:00:00.000000', '2026-12-01 00:00:00.000000');

-- ---------------------------------------------------------------------------
-- 资料
-- ---------------------------------------------------------------------------
INSERT INTO im_profiles (sdk_app_id, user_id, nick, avatar, gender, signature, custom, created_at, updated_at) VALUES
('10001', 'u_chenhao', '陈浩', 'https://api.dicebear.com/7.x/avataaars/svg?seed=chenhao', 1, '把复杂的事情做简单', CAST('{"dept":"产品中心","title":"产品总监","city":"上海","employee_no":"SH1001"}' AS JSON), '2025-03-01 02:00:00.000000', '2026-12-10 01:00:00.000000'),
('10001', 'u_linyue', '林悦', 'https://api.dicebear.com/7.x/avataaars/svg?seed=linyue', 2, '需求对齐比加班更重要', CAST('{"dept":"产品中心","title":"高级产品经理","city":"上海","employee_no":"SH1008"}' AS JSON), '2025-03-01 02:05:00.000000', '2026-12-11 03:20:00.000000'),
('10001', 'u_zhangwei', '张伟', 'https://api.dicebear.com/7.x/avataaars/svg?seed=zhangwei', 1, '代码写给人看，也能跑给机器看', CAST('{"dept":"研发中心","title":"后端负责人","city":"上海","employee_no":"SH2011"}' AS JSON), '2025-03-02 01:10:00.000000', '2026-12-11 08:00:00.000000'),
('10001', 'u_liuna', '刘娜', 'https://api.dicebear.com/7.x/avataaars/svg?seed=liuna', 2, '像素对齐强迫症晚期', CAST('{"dept":"研发中心","title":"前端工程师","city":"杭州","employee_no":"HZ2033"}' AS JSON), '2025-03-02 01:15:00.000000', '2026-12-12 01:30:00.000000'),
('10001', 'u_wangqiang', '王强', 'https://api.dicebear.com/7.x/avataaars/svg?seed=wangqiang', 1, 'iOS / Android 双端都搞', CAST('{"dept":"研发中心","title":"移动端工程师","city":"深圳","employee_no":"SZ2048"}' AS JSON), '2025-04-08 03:00:00.000000', '2026-12-12 02:10:00.000000'),
('10001', 'u_zhoumin', '周敏', 'https://api.dicebear.com/7.x/avataaars/svg?seed=zhoumin', 2, '先把体验讲清楚再画稿', CAST('{"dept":"设计中心","title":"UI 设计师","city":"上海","employee_no":"SH3012"}' AS JSON), '2025-04-10 04:00:00.000000', '2026-12-11 09:40:00.000000'),
('10001', 'u_sunlei', '孙磊', 'https://api.dicebear.com/7.x/avataaars/svg?seed=sunlei', 1, '测不出 Bug 才是 Bug', CAST('{"dept":"质量中心","title":"测试工程师","city":"上海","employee_no":"SH4019"}' AS JSON), '2025-05-12 02:30:00.000000', '2026-12-12 00:50:00.000000'),
('10001', 'u_huangjie', '黄杰', 'https://api.dicebear.com/7.x/avataaars/svg?seed=huangjie', 1, '线上稳定压倒一切', CAST('{"dept":"基础设施","title":"运维工程师","city":"上海","employee_no":"SH5010"}' AS JSON), '2025-05-20 06:00:00.000000', '2026-12-10 11:00:00.000000'),
('10001', 'u_xiaoyu', '肖雨', 'https://api.dicebear.com/7.x/avataaars/svg?seed=xiaoyu', 2, '本周活动节奏：周三预热 / 周五转化', CAST('{"dept":"运营中心","title":"用户运营","city":"北京","employee_no":"BJ6007"}' AS JSON), '2025-06-01 01:00:00.000000', '2026-12-12 03:00:00.000000'),
('10001', 'u_gaofeng', '高峰', 'https://api.dicebear.com/7.x/avataaars/svg?seed=gaofeng', 1, '客户成功才是真成功', CAST('{"dept":"销售中心","title":"大客户经理","city":"广州","employee_no":"GZ7003"}' AS JSON), '2025-06-15 02:00:00.000000', '2026-12-11 07:15:00.000000'),
('10001', 'u_meiling', '梅玲', 'https://api.dicebear.com/7.x/avataaars/svg?seed=meiling', 2, '客服值班：工作日 9:00-21:00', CAST('{"dept":"客户成功","title":"客服主管","city":"上海","employee_no":"SH8001"}' AS JSON), '2025-07-01 01:30:00.000000', '2026-12-12 01:00:00.000000'),
('10001', 'u_agent_xiaoli', '客服小李', 'https://api.dicebear.com/7.x/avataaars/svg?seed=agentli', 2, '您好，我是星河客服小李', CAST('{"dept":"客户成功","title":"一线坐席","city":"上海","employee_no":"SH8008"}' AS JSON), '2025-07-01 01:35:00.000000', '2026-12-12 01:05:00.000000'),
('10001', 'u_agent_daming', '客服大明', 'https://api.dicebear.com/7.x/avataaars/svg?seed=agentming', 1, '技术问题优先转研发值班', CAST('{"dept":"客户成功","title":"一线坐席","city":"上海","employee_no":"SH8012"}' AS JSON), '2025-07-01 01:36:00.000000', '2026-12-12 01:06:00.000000'),
('10001', 'u_newcomer', '叶小舟', 'https://api.dicebear.com/7.x/avataaars/svg?seed=yezxz', 1, '新人请多指教～', CAST('{"dept":"产品中心","title":"产品实习生","city":"上海","employee_no":"SH1099","onboard":"2026-11-20"}' AS JSON), '2026-11-20 02:00:00.000000', '2026-12-11 02:00:00.000000'),
('10001', 'u_vip_customer', '赵总', 'https://api.dicebear.com/7.x/avataaars/svg?seed=zhaozong', 1, '星河企业版客户', CAST('{"company":"云启零售","level":"VIP","contact":"采购负责人"}' AS JSON), '2026-01-08 03:00:00.000000', '2026-12-12 02:40:00.000000'),
('10001', 'u_blocked_spam', '异常账号', 'https://api.dicebear.com/7.x/bottts/svg?seed=spam', 0, '', CAST('{"reason":"营销骚扰"}' AS JSON), '2026-08-01 08:00:00.000000', '2026-11-01 08:00:00.000000'),
('10001', 'desk_svc_support', '星河客服', 'https://api.dicebear.com/7.x/shapes/svg?seed=desk', 0, '智能客服服务号', CAST('{"role":"service_account"}' AS JSON), '2025-07-01 01:00:00.000000', '2026-12-01 00:00:00.000000');

-- ---------------------------------------------------------------------------
-- 好友关系（双向）
-- ---------------------------------------------------------------------------
INSERT INTO im_relations (sdk_app_id, user_id, peer_id, type, remark, status, created_at, updated_at) VALUES
-- 陈浩 ↔ 林悦
('10001', 'u_chenhao', 'u_linyue', 'friend', '悦悦-产品', 'normal', '2025-03-05 03:00:00.000000', '2025-03-05 03:00:00.000000'),
('10001', 'u_linyue', 'u_chenhao', 'friend', '浩哥', 'normal', '2025-03-05 03:00:00.000000', '2025-03-05 03:00:00.000000'),
-- 陈浩 ↔ 张伟
('10001', 'u_chenhao', 'u_zhangwei', 'friend', '伟哥-后端', 'normal', '2025-03-06 04:00:00.000000', '2025-03-06 04:00:00.000000'),
('10001', 'u_zhangwei', 'u_chenhao', 'friend', '陈总', 'normal', '2025-03-06 04:00:00.000000', '2025-03-06 04:00:00.000000'),
-- 林悦 ↔ 张伟
('10001', 'u_linyue', 'u_zhangwei', 'friend', '张伟', 'normal', '2025-03-08 02:00:00.000000', '2025-03-08 02:00:00.000000'),
('10001', 'u_zhangwei', 'u_linyue', 'friend', '林悦 PM', 'normal', '2025-03-08 02:00:00.000000', '2025-03-08 02:00:00.000000'),
-- 林悦 ↔ 刘娜
('10001', 'u_linyue', 'u_liuna', 'friend', '娜娜', 'normal', '2025-03-10 02:00:00.000000', '2025-03-10 02:00:00.000000'),
('10001', 'u_liuna', 'u_linyue', 'friend', '林悦', 'normal', '2025-03-10 02:00:00.000000', '2025-03-10 02:00:00.000000'),
-- 张伟 ↔ 刘娜
('10001', 'u_zhangwei', 'u_liuna', 'friend', '前端刘娜', 'normal', '2025-03-12 03:00:00.000000', '2025-03-12 03:00:00.000000'),
('10001', 'u_liuna', 'u_zhangwei', 'friend', '后端张伟', 'normal', '2025-03-12 03:00:00.000000', '2025-03-12 03:00:00.000000'),
-- 张伟 ↔ 王强
('10001', 'u_zhangwei', 'u_wangqiang', 'friend', '强哥-移动', 'normal', '2025-04-15 03:00:00.000000', '2025-04-15 03:00:00.000000'),
('10001', 'u_wangqiang', 'u_zhangwei', 'friend', '伟哥', 'normal', '2025-04-15 03:00:00.000000', '2025-04-15 03:00:00.000000'),
-- 刘娜 ↔ 周敏
('10001', 'u_liuna', 'u_zhoumin', 'friend', '敏敏-设计', 'normal', '2025-04-20 05:00:00.000000', '2025-04-20 05:00:00.000000'),
('10001', 'u_zhoumin', 'u_liuna', 'friend', '刘娜', 'normal', '2025-04-20 05:00:00.000000', '2025-04-20 05:00:00.000000'),
-- 孙磊 ↔ 张伟
('10001', 'u_sunlei', 'u_zhangwei', 'friend', '后端值班', 'normal', '2025-05-20 02:00:00.000000', '2025-05-20 02:00:00.000000'),
('10001', 'u_zhangwei', 'u_sunlei', 'friend', '测试孙磊', 'normal', '2025-05-20 02:00:00.000000', '2025-05-20 02:00:00.000000'),
-- 黄杰 ↔ 张伟
('10001', 'u_huangjie', 'u_zhangwei', 'friend', '研发对接', 'normal', '2025-05-25 06:00:00.000000', '2025-05-25 06:00:00.000000'),
('10001', 'u_zhangwei', 'u_huangjie', 'friend', '运维黄杰', 'normal', '2025-05-25 06:00:00.000000', '2025-05-25 06:00:00.000000'),
-- 肖雨 ↔ 陈浩
('10001', 'u_xiaoyu', 'u_chenhao', 'friend', '陈浩总监', 'normal', '2025-06-10 01:00:00.000000', '2025-06-10 01:00:00.000000'),
('10001', 'u_chenhao', 'u_xiaoyu', 'friend', '运营肖雨', 'normal', '2025-06-10 01:00:00.000000', '2025-06-10 01:00:00.000000'),
-- 高峰 ↔ 陈浩
('10001', 'u_gaofeng', 'u_chenhao', 'friend', '产品陈浩', 'normal', '2025-06-20 02:00:00.000000', '2025-06-20 02:00:00.000000'),
('10001', 'u_chenhao', 'u_gaofeng', 'friend', '销售高峰', 'normal', '2025-06-20 02:00:00.000000', '2025-06-20 02:00:00.000000'),
-- 高峰 ↔ VIP 客户
('10001', 'u_gaofeng', 'u_vip_customer', 'friend', '云启-赵总', 'normal', '2026-01-10 03:00:00.000000', '2026-01-10 03:00:00.000000'),
('10001', 'u_vip_customer', 'u_gaofeng', 'friend', '星河-高峰', 'normal', '2026-01-10 03:00:00.000000', '2026-01-10 03:00:00.000000'),
-- 梅玲 ↔ 客服坐席
('10001', 'u_meiling', 'u_agent_xiaoli', 'friend', '坐席小李', 'normal', '2025-07-02 01:00:00.000000', '2025-07-02 01:00:00.000000'),
('10001', 'u_agent_xiaoli', 'u_meiling', 'friend', '梅主管', 'normal', '2025-07-02 01:00:00.000000', '2025-07-02 01:00:00.000000'),
-- 新人 ↔ 林悦
('10001', 'u_newcomer', 'u_linyue', 'friend', '导师林悦', 'normal', '2026-11-21 02:00:00.000000', '2026-11-21 02:00:00.000000'),
('10001', 'u_linyue', 'u_newcomer', 'friend', '实习生小舟', 'normal', '2026-11-21 02:00:00.000000', '2026-11-21 02:00:00.000000'),
-- 黑名单：陈浩拉黑异常账号
('10001', 'u_chenhao', 'u_blocked_spam', 'blacklist', '', 'normal', '2026-11-01 08:10:00.000000', '2026-11-01 08:10:00.000000');

INSERT INTO im_friend_requests (sdk_app_id, request_id, from_id, to_id, message, remark, status, expire_at, created_at, handled_at) VALUES
('10001', 'fr_seed_001', 'u_newcomer', 'u_zhangwei', '浩哥让我加您，方便请教接口问题', '张伟老师', 'accepted', '2026-11-28 02:00:00.000000', '2026-11-21 03:00:00.000000', '2026-11-21 04:10:00.000000'),
('10001', 'fr_seed_002', 'u_newcomer', 'u_liuna', '您好，我是新产品实习生叶小舟', '刘娜', 'accepted', '2026-11-28 02:00:00.000000', '2026-11-21 03:05:00.000000', '2026-11-21 05:00:00.000000'),
('10001', 'fr_seed_003', 'u_zhoumin', 'u_wangqiang', '切图规范想跟你对齐一下', '王强', 'pending',  '2026-12-19 08:00:00.000000', '2026-12-12 01:20:00.000000', NULL),
('10001', 'fr_seed_004', 'u_vip_customer', 'u_chenhao', '高峰介绍的，想直接跟产品聊下定制需求', '陈浩', 'pending', '2026-12-19 09:00:00.000000', '2026-12-12 02:00:00.000000', NULL),
('10001', 'fr_seed_005', 'u_sunlei', 'u_liuna', '有个前端复现问题想拉你一起看', '刘娜', 'rejected', '2026-12-10 02:00:00.000000', '2026-12-03 06:00:00.000000', '2026-12-03 07:30:00.000000');

-- 新人与张伟/刘娜 好友（申请已同意）
INSERT INTO im_relations (sdk_app_id, user_id, peer_id, type, remark, status, created_at, updated_at) VALUES
('10001', 'u_newcomer', 'u_zhangwei', 'friend', '张伟老师', 'normal', '2026-11-21 04:10:00.000000', '2026-11-21 04:10:00.000000'),
('10001', 'u_zhangwei', 'u_newcomer', 'friend', '实习生小舟', 'normal', '2026-11-21 04:10:00.000000', '2026-11-21 04:10:00.000000'),
('10001', 'u_newcomer', 'u_liuna', 'friend', '刘娜', 'normal', '2026-11-21 05:00:00.000000', '2026-11-21 05:00:00.000000'),
('10001', 'u_liuna', 'u_newcomer', 'friend', '实习生小舟', 'normal', '2026-11-21 05:00:00.000000', '2026-11-21 05:00:00.000000');

-- ---------------------------------------------------------------------------
-- 群
-- ---------------------------------------------------------------------------
INSERT INTO im_groups (sdk_app_id, group_id, type, name, owner_id, notification, face_url, max_member, apply_mode, invite_mode, custom, msg_seq, status, created_at, updated_at, dismissed_at) VALUES
('10001', 'g_product_rd', 'Work', '星河-产品研发群', 'u_chenhao',
 '本群用于产品/研发日常同步。需求评审每周三 15:00，发版窗口周五 20:00。请勿讨论无关话题。',
 'https://api.dicebear.com/7.x/identicon/svg?seed=productrd', 200, 'free', 'member',
 CAST('{"project":"IM 企业版","channel":"feishu-mirror"}' AS JSON), 18, 'normal',
 '2025-03-10 02:00:00.000000', '2026-12-12 03:10:00.000000', NULL),
('10001', 'g_design_collab', 'Work', '设计协作小分队', 'u_zhoumin',
 '设计稿统一放在 Figma「星河 IM」文件；标注完成后 @前端 再开工。',
 'https://api.dicebear.com/7.x/identicon/svg?seed=design', 200, 'free', 'member',
 CAST('{"figma":"https://figma.com/file/demo-xinghe-im"}' AS JSON), 9, 'normal',
 '2025-04-12 03:00:00.000000', '2026-12-11 10:20:00.000000', NULL),
('10001', 'g_company_all', 'Public', '星河科技全员群', 'u_chenhao',
 '公司公告与活动通知群。入群需管理员审批。禁止发广告。',
 'https://api.dicebear.com/7.x/identicon/svg?seed=company', 200, 'need_approve', 'member',
 CAST('{"org":"星河科技"}' AS JSON), 6, 'normal',
 '2025-03-01 03:00:00.000000', '2026-12-11 01:00:00.000000', NULL),
('10001', 'g_sprint_meet', 'Meeting', 'S48 冲刺站会', 'u_linyue',
 '本迭代站会临时群，周五复盘后自动淡出。',
 'https://api.dicebear.com/7.x/identicon/svg?seed=sprint', 2000, 'free', 'member',
 CAST('{"sprint":"S48","ends_on":"2026-12-19"}' AS JSON), 5, 'normal',
 '2026-12-08 01:00:00.000000', '2026-12-12 01:45:00.000000', NULL);

INSERT INTO im_group_members (sdk_app_id, group_id, user_id, role, mute_until, nickname_in_group, join_time) VALUES
-- 产品研发群
('10001', 'g_product_rd', 'u_chenhao',   'Owner',  0, '浩哥',     '2025-03-10 02:00:00.000000'),
('10001', 'g_product_rd', 'u_linyue',    'Admin',  0, '林悦',     '2025-03-10 02:01:00.000000'),
('10001', 'g_product_rd', 'u_zhangwei',  'Admin',  0, '张伟',     '2025-03-10 02:02:00.000000'),
('10001', 'g_product_rd', 'u_liuna',     'Member', 0, '刘娜',     '2025-03-10 02:03:00.000000'),
('10001', 'g_product_rd', 'u_wangqiang', 'Member', 0, '王强',     '2025-04-09 03:00:00.000000'),
('10001', 'g_product_rd', 'u_sunlei',    'Member', 0, '孙磊',     '2025-05-13 02:00:00.000000'),
('10001', 'g_product_rd', 'u_huangjie',  'Member', 0, '黄杰',     '2025-05-21 06:00:00.000000'),
('10001', 'g_product_rd', 'u_newcomer',  'Member', 0, '小舟',     '2026-11-21 02:30:00.000000'),
-- 设计协作
('10001', 'g_design_collab', 'u_zhoumin', 'Owner',  0, '周敏', '2025-04-12 03:00:00.000000'),
('10001', 'g_design_collab', 'u_liuna',   'Admin',  0, '刘娜', '2025-04-12 03:01:00.000000'),
('10001', 'g_design_collab', 'u_linyue',  'Member', 0, '林悦', '2025-04-12 03:02:00.000000'),
('10001', 'g_design_collab', 'u_wangqiang','Member',0, '王强', '2025-04-15 04:00:00.000000'),
-- 全员群
('10001', 'g_company_all', 'u_chenhao',  'Owner',  0, '', '2025-03-01 03:00:00.000000'),
('10001', 'g_company_all', 'u_linyue',   'Admin',  0, '', '2025-03-01 03:01:00.000000'),
('10001', 'g_company_all', 'u_zhangwei', 'Member', 0, '', '2025-03-02 01:20:00.000000'),
('10001', 'g_company_all', 'u_liuna',    'Member', 0, '', '2025-03-02 01:25:00.000000'),
('10001', 'g_company_all', 'u_wangqiang','Member', 0, '', '2025-04-08 03:10:00.000000'),
('10001', 'g_company_all', 'u_zhoumin',  'Member', 0, '', '2025-04-10 04:10:00.000000'),
('10001', 'g_company_all', 'u_sunlei',   'Member', 0, '', '2025-05-12 02:40:00.000000'),
('10001', 'g_company_all', 'u_huangjie', 'Member', 0, '', '2025-05-20 06:10:00.000000'),
('10001', 'g_company_all', 'u_xiaoyu',   'Admin',  0, '', '2025-06-01 01:10:00.000000'),
('10001', 'g_company_all', 'u_gaofeng',  'Member', 0, '', '2025-06-15 02:10:00.000000'),
('10001', 'g_company_all', 'u_meiling',  'Member', 0, '', '2025-07-01 01:40:00.000000'),
('10001', 'g_company_all', 'u_newcomer', 'Member', 0, '', '2026-11-21 02:40:00.000000'),
-- 冲刺站会
('10001', 'g_sprint_meet', 'u_linyue',   'Owner',  0, '主持人', '2026-12-08 01:00:00.000000'),
('10001', 'g_sprint_meet', 'u_zhangwei', 'Member', 0, '', '2026-12-08 01:01:00.000000'),
('10001', 'g_sprint_meet', 'u_liuna',    'Member', 0, '', '2026-12-08 01:02:00.000000'),
('10001', 'g_sprint_meet', 'u_wangqiang','Member', 0, '', '2026-12-08 01:03:00.000000'),
('10001', 'g_sprint_meet', 'u_sunlei',   'Member', 0, '', '2026-12-08 01:04:00.000000');

INSERT INTO im_group_join_requests (sdk_app_id, request_id, group_id, from_id, message, status, handled_by, expire_at, created_at, handled_at) VALUES
('10001', 'gjr_seed_001', 'g_company_all', 'u_agent_xiaoli', '客服同学申请进全员群看公告', 'accepted', 'u_xiaoyu', '2026-07-08 01:00:00.000000', '2026-07-01 02:00:00.000000', '2026-07-01 03:00:00.000000'),
('10001', 'gjr_seed_002', 'g_company_all', 'u_vip_customer', '想关注产品动态，高峰说可以申请', 'pending',  '', '2026-12-19 03:00:00.000000', '2026-12-12 02:30:00.000000', NULL),
('10001', 'gjr_seed_003', 'g_company_all', 'u_blocked_spam', '加群有福利吗', 'rejected', 'u_chenhao', '2026-11-08 08:00:00.000000', '2026-11-01 08:05:00.000000', '2026-11-01 08:20:00.000000');

-- ---------------------------------------------------------------------------
-- 单聊消息
-- ---------------------------------------------------------------------------
INSERT INTO im_c2c_messages (sdk_app_id, msg_id, client_msg_id, from_id, to_id, conv_key, msg_seq, msg_type, content, status, created_at, expire_at, revoked_at) VALUES
-- 陈浩 ↔ 林悦：需求对齐
('10001', 'm_c2c_001', 'c_seed_001', 'u_chenhao', 'u_linyue', 'u_chenhao:u_linyue', 1, 1, CAST('{"text":"悦悦，S48 的「运营推送」这块周三能过评审吗？"}' AS JSON), 'normal', '2026-12-10 01:12:00.000000', '2027-06-10 01:12:00.000000', NULL),
('10001', 'm_c2c_002', 'c_seed_002', 'u_linyue', 'u_chenhao', 'u_chenhao:u_linyue', 2, 1, CAST('{"text":"可以，我今天下午把 PRD 补齐受众圈选和失败重试策略。"}' AS JSON), 'normal', '2026-12-10 01:18:00.000000', '2027-06-10 01:18:00.000000', NULL),
('10001', 'm_c2c_003', 'c_seed_003', 'u_chenhao', 'u_linyue', 'u_chenhao:u_linyue', 3, 1, CAST('{"text":"好，记得同步销售侧的「按标签推送」诉求，高峰那边催了两次了。"}' AS JSON), 'normal', '2026-12-10 01:21:00.000000', '2027-06-10 01:21:00.000000', NULL),
('10001', 'm_c2c_004', 'c_seed_004', 'u_linyue', 'u_chenhao', 'u_chenhao:u_linyue', 4, 5, CAST('{"url":"https://cdn.example.com/files/S48-campaign-prd-v3.pdf","name":"S48-运营推送PRD-v3.pdf","size":482113}' AS JSON), 'normal', '2026-12-10 06:40:00.000000', '2027-06-10 06:40:00.000000', NULL),
('10001', 'm_c2c_005', 'c_seed_005', 'u_chenhao', 'u_linyue', 'u_chenhao:u_linyue', 5, 1, CAST('{"text":"收到，我先翻一遍，晚上给你批注。"}' AS JSON), 'normal', '2026-12-10 07:05:00.000000', '2027-06-10 07:05:00.000000', NULL),
('10001', 'm_c2c_006', 'c_seed_006', 'u_linyue', 'u_chenhao', 'u_chenhao:u_linyue', 6, 1, CAST('{"text":"浩哥，批注我已合入。评审纪要我发群里了。"}' AS JSON), 'normal', '2026-12-11 09:30:00.000000', '2027-06-11 09:30:00.000000', NULL),

-- 林悦 ↔ 张伟：接口联调
('10001', 'm_c2c_010', 'c_seed_010', 'u_linyue', 'u_zhangwei', 'u_linyue:u_zhangwei', 1, 1, CAST('{"text":"伟哥，campaign.create 的 audience_type=tags 时，tags_and 空数组你们会不会直接报错？"}' AS JSON), 'normal', '2026-12-11 02:10:00.000000', '2027-06-11 02:10:00.000000', NULL),
('10001', 'm_c2c_011', 'c_seed_011', 'u_zhangwei', 'u_linyue', 'u_linyue:u_zhangwei', 2, 1, CAST('{"text":"会校验，至少要有一个 tags_and 或 tags_or。空条件返回 3012。"}' AS JSON), 'normal', '2026-12-11 02:14:00.000000', '2027-06-11 02:14:00.000000', NULL),
('10001', 'm_c2c_012', 'c_seed_012', 'u_linyue', 'u_zhangwei', 'u_linyue:u_zhangwei', 3, 1, CAST('{"text":"明白。另外预估人数接口能不能异步？大客户标签会很慢。"}' AS JSON), 'normal', '2026-12-11 02:20:00.000000', '2027-06-11 02:20:00.000000', NULL),
('10001', 'm_c2c_013', 'c_seed_013', 'u_zhangwei', 'u_linyue', 'u_linyue:u_zhangwei', 4, 1, CAST('{"text":"这版还是同步夹紧 3s，超时返回估算中。下迭代再拆异步任务。"}' AS JSON), 'normal', '2026-12-11 02:26:00.000000', '2027-06-11 02:26:00.000000', NULL),
('10001', 'm_c2c_014', 'c_seed_014', 'u_linyue', 'u_zhangwei', 'u_linyue:u_zhangwei', 5, 1, CAST('{"text":"行，我在 PRD 里注明限制。"}' AS JSON), 'revoked', '2026-12-11 02:28:00.000000', '2027-06-11 02:28:00.000000', '2026-12-11 02:28:40.000000'),
('10001', 'm_c2c_015', 'c_seed_015', 'u_linyue', 'u_zhangwei', 'u_linyue:u_zhangwei', 6, 1, CAST('{"text":"OK，我在 PRD「限制与兜底」小节写清楚了。"}' AS JSON), 'normal', '2026-12-11 02:29:10.000000', '2027-06-11 02:29:10.000000', NULL),

-- 张伟 ↔ 刘娜：前端联调
('10001', 'm_c2c_020', 'c_seed_020', 'u_zhangwei', 'u_liuna', 'u_liuna:u_zhangwei', 1, 1, CAST('{"text":"娜娜，管理后台推送任务列表的分页游标我改成 next_cursor 了，注意一下。"}' AS JSON), 'normal', '2026-12-11 08:05:00.000000', '2027-06-11 08:05:00.000000', NULL),
('10001', 'm_c2c_021', 'c_seed_021', 'u_liuna', 'u_zhangwei', 'u_liuna:u_zhangwei', 2, 1, CAST('{"text":"收到，我这边 Element Plus 表格已经切了。另外详情页失败原因字段叫 error_message 对吧？"}' AS JSON), 'normal', '2026-12-11 08:12:00.000000', '2027-06-11 08:12:00.000000', NULL),
('10001', 'm_c2c_022', 'c_seed_022', 'u_zhangwei', 'u_liuna', 'u_liuna:u_zhangwei', 3, 1, CAST('{"text":"对。空串就是成功。"}' AS JSON), 'normal', '2026-12-11 08:13:20.000000', '2027-06-11 08:13:20.000000', NULL),
('10001', 'm_c2c_023', 'c_seed_023', 'u_liuna', 'u_zhangwei', 'u_liuna:u_zhangwei', 4, 2, CAST('{"url":"https://cdn.example.com/img/admin-campaign-list.png","width":1600,"height":900,"size":312400}' AS JSON), 'normal', '2026-12-11 09:40:00.000000', '2027-06-11 09:40:00.000000', NULL),
('10001', 'm_c2c_024', 'c_seed_024', 'u_liuna', 'u_zhangwei', 'u_liuna:u_zhangwei', 5, 1, CAST('{"text":"列表页截图，空态文案你看看是否 OK。"}' AS JSON), 'normal', '2026-12-11 09:40:30.000000', '2027-06-11 09:40:30.000000', NULL),
('10001', 'm_c2c_025', 'c_seed_025', 'u_zhangwei', 'u_liuna', 'u_liuna:u_zhangwei', 6, 1, CAST('{"text":"挺好。空态可以补一句「去创建推送任务」。"}' AS JSON), 'normal', '2026-12-12 01:05:00.000000', '2027-06-12 01:05:00.000000', NULL),

-- 高峰 ↔ VIP：商务跟进
('10001', 'm_c2c_030', 'c_seed_030', 'u_gaofeng', 'u_vip_customer', 'u_gaofeng:u_vip_customer', 1, 1, CAST('{"text":"赵总早上好，昨晚发版后企业版「按门店标签推送」已经可用了。"}' AS JSON), 'normal', '2026-12-12 01:30:00.000000', '2027-06-12 01:30:00.000000', NULL),
('10001', 'm_c2c_031', 'c_seed_031', 'u_vip_customer', 'u_gaofeng', 'u_gaofeng:u_vip_customer', 2, 1, CAST('{"text":"好的，我们想先在华东 12 家门店试一轮双十二活动。"}' AS JSON), 'normal', '2026-12-12 01:42:00.000000', '2027-06-12 01:42:00.000000', NULL),
('10001', 'm_c2c_032', 'c_seed_032', 'u_gaofeng', 'u_vip_customer', 'u_gaofeng:u_vip_customer', 3, 1, CAST('{"text":"没问题。我帮您约一下产品和客成，下午 3 点线上过方案？"}' AS JSON), 'normal', '2026-12-12 01:48:00.000000', '2027-06-12 01:48:00.000000', NULL),
('10001', 'm_c2c_033', 'c_seed_033', 'u_vip_customer', 'u_gaofeng', 'u_gaofeng:u_vip_customer', 4, 6, CAST('{"desc":"云启零售上海总部","lat":31.230416,"lng":121.473701}' AS JSON), 'normal', '2026-12-12 02:05:00.000000', '2027-06-12 02:05:00.000000', NULL),
('10001', 'm_c2c_034', 'c_seed_034', 'u_vip_customer', 'u_gaofeng', 'u_gaofeng:u_vip_customer', 5, 1, CAST('{"text":"如果方便也可以来我们这边，地址如上。"}' AS JSON), 'normal', '2026-12-12 02:05:40.000000', '2027-06-12 02:05:40.000000', NULL),
('10001', 'm_c2c_035', 'c_seed_035', 'u_gaofeng', 'u_vip_customer', 'u_gaofeng:u_vip_customer', 6, 1, CAST('{"text":"收到，我先线上过一轮，现场拜访另约。"}' AS JSON), 'normal', '2026-12-12 02:18:00.000000', '2027-06-12 02:18:00.000000', NULL),

-- 新人 ↔ 林悦：入职辅导
('10001', 'm_c2c_040', 'c_seed_040', 'u_newcomer', 'u_linyue', 'u_linyue:u_newcomer', 1, 1, CAST('{"text":"悦姐，账号和后台权限都开通了，接下来我先熟悉哪一块？"}' AS JSON), 'normal', '2026-12-11 02:00:00.000000', '2027-06-11 02:00:00.000000', NULL),
('10001', 'm_c2c_041', 'c_seed_041', 'u_linyue', 'u_newcomer', 'u_linyue:u_newcomer', 2, 1, CAST('{"text":"先跟一遍「会话未读」和「好友申请」两个模块，下午我带你旁听评审。"}' AS JSON), 'normal', '2026-12-11 02:08:00.000000', '2027-06-11 02:08:00.000000', NULL),
('10001', 'm_c2c_042', 'c_seed_042', 'u_newcomer', 'u_linyue', 'u_linyue:u_newcomer', 3, 1, CAST('{"text":"好的！我已经把架构文档 04/05 章过了一遍。"}' AS JSON), 'normal', '2026-12-11 03:20:00.000000', '2027-06-11 03:20:00.000000', NULL),
('10001', 'm_c2c_043', 'c_seed_043', 'u_linyue', 'u_newcomer', 'u_linyue:u_newcomer', 4, 1, CAST('{"text":"不错。有不懂的随时问，别憋着。"}' AS JSON), 'normal', '2026-12-11 03:25:00.000000', '2027-06-11 03:25:00.000000', NULL),

-- 孙磊 ↔ 张伟：缺陷跟进
('10001', 'm_c2c_050', 'c_seed_050', 'u_sunlei', 'u_zhangwei', 'u_sunlei:u_zhangwei', 1, 1, CAST('{"text":"伟哥，复现到一个群漫游偶发丢序，环境是 staging，步骤我贴群里了。"}' AS JSON), 'normal', '2026-12-12 00:55:00.000000', '2027-06-12 00:55:00.000000', NULL),
('10001', 'm_c2c_051', 'c_seed_051', 'u_zhangwei', 'u_sunlei', 'u_sunlei:u_zhangwei', 2, 1, CAST('{"text":"我看到了，像是 Redis seq 与 MySQL 快照短暂不一致。我先加日志。"}' AS JSON), 'normal', '2026-12-12 01:02:00.000000', '2027-06-12 01:02:00.000000', NULL),
('10001', 'm_c2c_052', 'c_seed_052', 'u_sunlei', 'u_zhangwei', 'u_sunlei:u_zhangwei', 3, 1, CAST('{"text":"好，我继续压测，有新现象再同步。"}' AS JSON), 'normal', '2026-12-12 01:08:00.000000', '2027-06-12 01:08:00.000000', NULL),

-- 黄杰 ↔ 张伟：发布窗口
('10001', 'm_c2c_060', 'c_seed_060', 'u_huangjie', 'u_zhangwei', 'u_huangjie:u_zhangwei', 1, 1, CAST('{"text":"今晚 20:00 发版窗口，回滚脚本我放在 deploy/runbook 了。"}' AS JSON), 'normal', '2026-12-12 02:30:00.000000', '2027-06-12 02:30:00.000000', NULL),
('10001', 'm_c2c_061', 'c_seed_061', 'u_zhangwei', 'u_huangjie', 'u_huangjie:u_zhangwei', 2, 1, CAST('{"text":"收到。变更单：仅 worker 与 admin 静态资源，conn 无变更。"}' AS JSON), 'normal', '2026-12-12 02:36:00.000000', '2027-06-12 02:36:00.000000', NULL),

-- VIP ↔ 客服服务号
('10001', 'm_c2c_070', 'c_seed_070', 'u_vip_customer', 'desk_svc_support', 'desk_svc_support:u_vip_customer', 1, 1, CAST('{"text":"你好，企业版推送任务创建后一直显示 running，已经 20 分钟了。"}' AS JSON), 'normal', '2026-12-12 02:40:00.000000', '2027-06-12 02:40:00.000000', NULL),
('10001', 'm_c2c_071', 'c_seed_071', 'desk_svc_support', 'u_vip_customer', 'desk_svc_support:u_vip_customer', 2, 1, CAST('{"text":"您好，已为您接入人工客服，请稍候。","bot_id":"bot_default"}' AS JSON), 'normal', '2026-12-12 02:40:20.000000', '2027-06-12 02:40:20.000000', NULL),
('10001', 'm_c2c_072', 'c_seed_072', 'u_agent_xiaoli', 'u_vip_customer', 'u_agent_xiaoli:u_vip_customer', 1, 1, CAST('{"text":"赵总您好，我是客服小李。正在帮您查询任务 camp_20261212_vip01 的投递进度。"}' AS JSON), 'normal', '2026-12-12 02:42:00.000000', '2027-06-12 02:42:00.000000', NULL);

-- ---------------------------------------------------------------------------
-- 群消息
-- ---------------------------------------------------------------------------
INSERT INTO im_group_messages (sdk_app_id, group_id, msg_id, client_msg_id, from_id, msg_seq, msg_type, content, status, created_at, expire_at, revoked_at) VALUES
-- 产品研发群
('10001', 'g_product_rd', 'm_grp_001', 'gc_seed_001', 'u_chenhao', 1, 9,
 CAST('{"tip_type":"create","operator_id":"u_chenhao","group_name":"星河-产品研发群","group_type":"Work","member_ids":["u_linyue","u_zhangwei","u_liuna"]}' AS JSON),
 'normal', '2025-03-10 02:00:05.000000', NULL, NULL),
('10001', 'g_product_rd', 'm_grp_002', 'gc_seed_002', 'u_linyue', 2, 1,
 CAST('{"text":"周三 15:00 评审「运营推送」：受众圈选、失败重试、审计日志，请相关同学预留时间。"}' AS JSON),
 'normal', '2026-12-09 02:00:00.000000', '2027-06-09 02:00:00.000000', NULL),
('10001', 'g_product_rd', 'm_grp_003', 'gc_seed_003', 'u_zhangwei', 3, 1,
 CAST('{"text":"后端接口草案已提 MR，路径 /v1/admin/campaigns，欢迎拍砖。"}' AS JSON),
 'normal', '2026-12-09 03:30:00.000000', '2027-06-09 03:30:00.000000', NULL),
('10001', 'g_product_rd', 'm_grp_004', 'gc_seed_004', 'u_liuna', 4, 1,
 CAST('{"text":"管理后台列表页原型我放设计群了，今晚可以过一遍。"}' AS JSON),
 'normal', '2026-12-09 06:10:00.000000', '2027-06-09 06:10:00.000000', NULL),
('10001', 'g_product_rd', 'm_grp_005', 'gc_seed_005', 'u_wangqiang', 5, 1,
 CAST('{"text":"移动端这周先做推送到达回执展示，创建入口下迭代。"}' AS JSON),
 'normal', '2026-12-09 07:00:00.000000', '2027-06-09 07:00:00.000000', NULL),
('10001', 'g_product_rd', 'm_grp_006', 'gc_seed_006', 'u_sunlei', 6, 1,
 CAST('{"text":"测试用例已更新：全员推送 / 标签推送 / 取消任务 / 失败重试，共 28 条。"}' AS JSON),
 'normal', '2026-12-10 01:40:00.000000', '2027-06-10 01:40:00.000000', NULL),
('10001', 'g_product_rd', 'm_grp_007', 'gc_seed_007', 'u_huangjie', 7, 1,
 CAST('{"text":"staging 已扩容 worker 副本到 2，观察 MQ lag。"}' AS JSON),
 'normal', '2026-12-10 04:20:00.000000', '2027-06-10 04:20:00.000000', NULL),
('10001', 'g_product_rd', 'm_grp_008', 'gc_seed_008', 'u_linyue', 8, 5,
 CAST('{"url":"https://cdn.example.com/files/S48-review-notes.docx","name":"S48-评审纪要.docx","size":92160}' AS JSON),
 'normal', '2026-12-11 08:50:00.000000', '2027-06-11 08:50:00.000000', NULL),
('10001', 'g_product_rd', 'm_grp_009', 'gc_seed_009', 'u_linyue', 9, 1,
 CAST('{"text":"评审纪要如上。结论：本周五灰度 10% 租户，下周一全量。"}' AS JSON),
 'normal', '2026-12-11 08:51:00.000000', '2027-06-11 08:51:00.000000', NULL),
('10001', 'g_product_rd', 'm_grp_010', 'gc_seed_010', 'u_chenhao', 10, 1,
 CAST('{"text":"同意。灰度期间客服值班加一个人。@梅玲 这边你排一下。"}' AS JSON),
 'normal', '2026-12-11 09:05:00.000000', '2027-06-11 09:05:00.000000', NULL),
('10001', 'g_product_rd', 'm_grp_011', 'gc_seed_011', 'u_newcomer', 11, 1,
 CAST('{"text":"纪要里「失败重试上限 3 次」我记到 FAQ 草稿了，稍后给悦姐确认。"}' AS JSON),
 'normal', '2026-12-11 09:20:00.000000', '2027-06-11 09:20:00.000000', NULL),
('10001', 'g_product_rd', 'm_grp_012', 'gc_seed_012', 'u_zhangwei', 12, 1,
 CAST('{"text":"灰度开关 feature_flags.campaign=true，配置走 im_app_configs。"}' AS JSON),
 'normal', '2026-12-12 01:20:00.000000', '2027-06-12 01:20:00.000000', NULL),
('10001', 'g_product_rd', 'm_grp_013', 'gc_seed_013', 'u_sunlei', 13, 1,
 CAST('{"text":"刚发现 staging 群漫游偶发丢序，已私聊伟哥，大家先别用大页漫游压测。"}' AS JSON),
 'normal', '2026-12-12 01:10:00.000000', '2027-06-12 01:10:00.000000', NULL),
('10001', 'g_product_rd', 'm_grp_014', 'gc_seed_014', 'u_liuna', 14, 1,
 CAST('{"text":"后台「创建任务」按钮我加了二次确认，避免误触全员推送。"}' AS JSON),
 'normal', '2026-12-12 02:00:00.000000', '2027-06-12 02:00:00.000000', NULL),
('10001', 'g_product_rd', 'm_grp_015', 'gc_seed_015', 'u_wangqiang', 15, 1,
 CAST('{"text":"Harmony 端推送展示联调通过，截图稍后发设计群。"}' AS JSON),
 'normal', '2026-12-12 02:25:00.000000', '2027-06-12 02:25:00.000000', NULL),
('10001', 'g_product_rd', 'm_grp_016', 'gc_seed_016', 'u_huangjie', 16, 1,
 CAST('{"text":"今晚发版窗口 20:00，变更单已建，回滚脚本就绪。"}' AS JSON),
 'normal', '2026-12-12 02:40:00.000000', '2027-06-12 02:40:00.000000', NULL),
('10001', 'g_product_rd', 'm_grp_017', 'gc_seed_017', 'u_chenhao', 17, 1,
 CAST('{"text":"辛苦各位。发版后盯 30 分钟错误率和 MQ lag。"}' AS JSON),
 'normal', '2026-12-12 03:00:00.000000', '2027-06-12 03:00:00.000000', NULL),
('10001', 'g_product_rd', 'm_grp_018', 'gc_seed_018', 'u_linyue', 18, 1,
 CAST('{"text":"我会同步运营侧文案审核进度，最晚 18:00 前定稿。"}' AS JSON),
 'normal', '2026-12-12 03:10:00.000000', '2027-06-12 03:10:00.000000', NULL),

-- 设计协作群
('10001', 'g_design_collab', 'm_grp_d01', 'gc_seed_d01', 'u_zhoumin', 1, 9,
 CAST('{"tip_type":"create","operator_id":"u_zhoumin","group_name":"设计协作小分队","group_type":"Work","member_ids":["u_liuna","u_linyue"]}' AS JSON),
 'normal', '2025-04-12 03:00:05.000000', NULL, NULL),
('10001', 'g_design_collab', 'm_grp_d02', 'gc_seed_d02', 'u_zhoumin', 2, 2,
 CAST('{"url":"https://cdn.example.com/img/campaign-create-v2.png","width":1440,"height":960,"size":428000}' AS JSON),
 'normal', '2026-12-10 08:00:00.000000', '2027-06-10 08:00:00.000000', NULL),
('10001', 'g_design_collab', 'm_grp_d03', 'gc_seed_d03', 'u_zhoumin', 3, 1,
 CAST('{"text":"推送创建页 v2：受众选择改成标签组合，右侧实时预估人数。"}' AS JSON),
 'normal', '2026-12-10 08:01:00.000000', '2027-06-10 08:01:00.000000', NULL),
('10001', 'g_design_collab', 'm_grp_d04', 'gc_seed_d04', 'u_linyue', 4, 1,
 CAST('{"text":"预估人数旁边加一句「仅供参考，实际以投递时为准」吧。"}' AS JSON),
 'normal', '2026-12-10 08:20:00.000000', '2027-06-10 08:20:00.000000', NULL),
('10001', 'g_design_collab', 'm_grp_d05', 'gc_seed_d05', 'u_liuna', 5, 1,
 CAST('{"text":"交互没问题，我按这个开干。空态我单独补一屏。"}' AS JSON),
 'normal', '2026-12-10 08:40:00.000000', '2027-06-10 08:40:00.000000', NULL),
('10001', 'g_design_collab', 'm_grp_d06', 'gc_seed_d06', 'u_wangqiang', 6, 1,
 CAST('{"text":"移动端列表密度再紧一点，一屏希望看到 6 条任务。"}' AS JSON),
 'normal', '2026-12-11 03:00:00.000000', '2027-06-11 03:00:00.000000', NULL),
('10001', 'g_design_collab', 'm_grp_d07', 'gc_seed_d07', 'u_zhoumin', 7, 1,
 CAST('{"text":"可以，我出一版紧凑列表给强哥。"}' AS JSON),
 'normal', '2026-12-11 03:30:00.000000', '2027-06-11 03:30:00.000000', NULL),
('10001', 'g_design_collab', 'm_grp_d08', 'gc_seed_d08', 'u_wangqiang', 8, 2,
 CAST('{"url":"https://cdn.example.com/img/harmony-push-card.png","width":1080,"height":1920,"size":256000}' AS JSON),
 'normal', '2026-12-12 02:28:00.000000', '2027-06-12 02:28:00.000000', NULL),
('10001', 'g_design_collab', 'm_grp_d09', 'gc_seed_d09', 'u_wangqiang', 9, 1,
 CAST('{"text":"Harmony 推送卡片实机图，间距按 8pt 栅格。"}' AS JSON),
 'normal', '2026-12-12 02:28:30.000000', '2027-06-12 02:28:30.000000', NULL),

-- 全员群
('10001', 'g_company_all', 'm_grp_c01', 'gc_seed_c01', 'u_chenhao', 1, 9,
 CAST('{"tip_type":"create","operator_id":"u_chenhao","group_name":"星河科技全员群","group_type":"Public","member_ids":[]}' AS JSON),
 'normal', '2025-03-01 03:00:05.000000', NULL, NULL),
('10001', 'g_company_all', 'm_grp_c02', 'gc_seed_c02', 'u_xiaoyu', 2, 1,
 CAST('{"text":"【活动预告】本周五下午茶：星河咖啡角，欢迎大家来换脑袋。"}' AS JSON),
 'normal', '2026-12-09 01:00:00.000000', '2027-06-09 01:00:00.000000', NULL),
('10001', 'g_company_all', 'm_grp_c03', 'gc_seed_c03', 'u_chenhao', 3, 1,
 CAST('{"text":"【公告】12 月绩效考核材料请于 12/20 前提交 HRBP。"}' AS JSON),
 'normal', '2026-12-10 01:00:00.000000', '2027-06-10 01:00:00.000000', NULL),
('10001', 'g_company_all', 'm_grp_c04', 'gc_seed_c04', 'u_xiaoyu', 4, 1,
 CAST('{"text":"【福利】年度体检预约通道已开，链接发邮件了，请查收。"}' AS JSON),
 'normal', '2026-12-11 01:00:00.000000', '2027-06-11 01:00:00.000000', NULL),
('10001', 'g_company_all', 'm_grp_c05', 'gc_seed_c05', 'u_gaofeng', 5, 1,
 CAST('{"text":"恭喜云启零售完成企业版签约续费！感谢产品研发兄弟们的支持。"}' AS JSON),
 'normal', '2026-12-11 06:30:00.000000', '2027-06-11 06:30:00.000000', NULL),
('10001', 'g_company_all', 'm_grp_c06', 'gc_seed_c06', 'u_meiling', 6, 1,
 CAST('{"text":"客服中心本周排班已更新，灰度期间晚班加开 1 人。"}' AS JSON),
 'normal', '2026-12-12 00:30:00.000000', '2027-06-12 00:30:00.000000', NULL),

-- 冲刺站会
('10001', 'g_sprint_meet', 'm_grp_s01', 'gc_seed_s01', 'u_linyue', 1, 9,
 CAST('{"tip_type":"create","operator_id":"u_linyue","group_name":"S48 冲刺站会","group_type":"Meeting","member_ids":["u_zhangwei","u_liuna","u_wangqiang","u_sunlei"]}' AS JSON),
 'normal', '2026-12-08 01:00:05.000000', NULL, NULL),
('10001', 'g_sprint_meet', 'm_grp_s02', 'gc_seed_s02', 'u_linyue', 2, 1,
 CAST('{"text":"站会开始：昨天 / 今天 / 阻塞，每人 1 分钟。"}' AS JSON),
 'normal', '2026-12-12 01:30:00.000000', '2027-06-12 01:30:00.000000', NULL),
('10001', 'g_sprint_meet', 'm_grp_s03', 'gc_seed_s03', 'u_zhangwei', 3, 1,
 CAST('{"text":"昨天：完成投递扇出；今天：修 staging 丢序；阻塞：无。"}' AS JSON),
 'normal', '2026-12-12 01:32:00.000000', '2027-06-12 01:32:00.000000', NULL),
('10001', 'g_sprint_meet', 'm_grp_s04', 'gc_seed_s04', 'u_liuna', 4, 1,
 CAST('{"text":"昨天：列表空态；今天：二次确认弹窗；阻塞：等文案终稿。"}' AS JSON),
 'normal', '2026-12-12 01:34:00.000000', '2027-06-12 01:34:00.000000', NULL),
('10001', 'g_sprint_meet', 'm_grp_s05', 'gc_seed_s05', 'u_wangqiang', 5, 1,
 CAST('{"text":"昨天：Harmony 卡片；今天：到达回执；阻塞：无。"}' AS JSON),
 'normal', '2026-12-12 01:36:00.000000', '2027-06-12 01:36:00.000000', NULL);

-- ---------------------------------------------------------------------------
-- 会话镜像
-- ---------------------------------------------------------------------------
INSERT INTO im_conversations (
  sdk_app_id, user_id, conv_id, conv_type, peer_id,
  last_msg_id, last_msg_seq, last_msg_summary, last_time,
  self_read_seq, peer_read_seq, unread, pinned, muted, deleted_at, created_at, updated_at
) VALUES
-- 陈浩 ↔ 林悦
('10001', 'u_chenhao', 'c2c:u_chenhao:u_linyue', 'c2c', 'u_linyue',
 'm_c2c_006', 6, CAST('{"msg_type":1,"text":"浩哥，批注我已合入。评审纪要我发群里了。","from_id":"u_linyue","status":"normal"}' AS JSON),
 '2026-12-11 09:30:00.000000', 6, 6, 0, 1, 0, NULL, '2026-12-10 01:12:00.000000', '2026-12-11 09:30:00.000000'),
('10001', 'u_linyue', 'c2c:u_chenhao:u_linyue', 'c2c', 'u_chenhao',
 'm_c2c_006', 6, CAST('{"msg_type":1,"text":"浩哥，批注我已合入。评审纪要我发群里了。","from_id":"u_linyue","status":"normal"}' AS JSON),
 '2026-12-11 09:30:00.000000', 6, 5, 0, 1, 0, NULL, '2026-12-10 01:12:00.000000', '2026-12-11 09:30:00.000000'),
-- 林悦 ↔ 张伟
('10001', 'u_linyue', 'c2c:u_linyue:u_zhangwei', 'c2c', 'u_zhangwei',
 'm_c2c_015', 6, CAST('{"msg_type":1,"text":"OK，我在 PRD「限制与兜底」小节写清楚了。","from_id":"u_linyue","status":"normal"}' AS JSON),
 '2026-12-11 02:29:10.000000', 6, 4, 0, 0, 0, NULL, '2026-12-11 02:10:00.000000', '2026-12-11 02:29:10.000000'),
('10001', 'u_zhangwei', 'c2c:u_linyue:u_zhangwei', 'c2c', 'u_linyue',
 'm_c2c_015', 6, CAST('{"msg_type":1,"text":"OK，我在 PRD「限制与兜底」小节写清楚了。","from_id":"u_linyue","status":"normal"}' AS JSON),
 '2026-12-11 02:29:10.000000', 4, 6, 2, 0, 0, NULL, '2026-12-11 02:10:00.000000', '2026-12-11 02:29:10.000000'),
-- 张伟 ↔ 刘娜
('10001', 'u_zhangwei', 'c2c:u_liuna:u_zhangwei', 'c2c', 'u_liuna',
 'm_c2c_025', 6, CAST('{"msg_type":1,"text":"挺好。空态可以补一句「去创建推送任务」。","from_id":"u_zhangwei","status":"normal"}' AS JSON),
 '2026-12-12 01:05:00.000000', 6, 5, 0, 0, 0, NULL, '2026-12-11 08:05:00.000000', '2026-12-12 01:05:00.000000'),
('10001', 'u_liuna', 'c2c:u_liuna:u_zhangwei', 'c2c', 'u_zhangwei',
 'm_c2c_025', 6, CAST('{"msg_type":1,"text":"挺好。空态可以补一句「去创建推送任务」。","from_id":"u_zhangwei","status":"normal"}' AS JSON),
 '2026-12-12 01:05:00.000000', 5, 6, 1, 0, 0, NULL, '2026-12-11 08:05:00.000000', '2026-12-12 01:05:00.000000'),
-- 高峰 ↔ VIP
('10001', 'u_gaofeng', 'c2c:u_gaofeng:u_vip_customer', 'c2c', 'u_vip_customer',
 'm_c2c_035', 6, CAST('{"msg_type":1,"text":"收到，我先线上过一轮，现场拜访另约。","from_id":"u_gaofeng","status":"normal"}' AS JSON),
 '2026-12-12 02:18:00.000000', 6, 5, 0, 1, 0, NULL, '2026-12-12 01:30:00.000000', '2026-12-12 02:18:00.000000'),
('10001', 'u_vip_customer', 'c2c:u_gaofeng:u_vip_customer', 'c2c', 'u_gaofeng',
 'm_c2c_035', 6, CAST('{"msg_type":1,"text":"收到，我先线上过一轮，现场拜访另约。","from_id":"u_gaofeng","status":"normal"}' AS JSON),
 '2026-12-12 02:18:00.000000', 5, 6, 1, 0, 0, NULL, '2026-12-12 01:30:00.000000', '2026-12-12 02:18:00.000000'),
-- 新人 ↔ 林悦
('10001', 'u_newcomer', 'c2c:u_linyue:u_newcomer', 'c2c', 'u_linyue',
 'm_c2c_043', 4, CAST('{"msg_type":1,"text":"不错。有不懂的随时问，别憋着。","from_id":"u_linyue","status":"normal"}' AS JSON),
 '2026-12-11 03:25:00.000000', 4, 4, 0, 0, 0, NULL, '2026-12-11 02:00:00.000000', '2026-12-11 03:25:00.000000'),
('10001', 'u_linyue', 'c2c:u_linyue:u_newcomer', 'c2c', 'u_newcomer',
 'm_c2c_043', 4, CAST('{"msg_type":1,"text":"不错。有不懂的随时问，别憋着。","from_id":"u_linyue","status":"normal"}' AS JSON),
 '2026-12-11 03:25:00.000000', 4, 3, 0, 0, 0, NULL, '2026-12-11 02:00:00.000000', '2026-12-11 03:25:00.000000'),
-- 孙磊 ↔ 张伟
('10001', 'u_sunlei', 'c2c:u_sunlei:u_zhangwei', 'c2c', 'u_zhangwei',
 'm_c2c_052', 3, CAST('{"msg_type":1,"text":"好，我继续压测，有新现象再同步。","from_id":"u_sunlei","status":"normal"}' AS JSON),
 '2026-12-12 01:08:00.000000', 3, 2, 0, 0, 0, NULL, '2026-12-12 00:55:00.000000', '2026-12-12 01:08:00.000000'),
('10001', 'u_zhangwei', 'c2c:u_sunlei:u_zhangwei', 'c2c', 'u_sunlei',
 'm_c2c_052', 3, CAST('{"msg_type":1,"text":"好，我继续压测，有新现象再同步。","from_id":"u_sunlei","status":"normal"}' AS JSON),
 '2026-12-12 01:08:00.000000', 2, 3, 1, 0, 0, NULL, '2026-12-12 00:55:00.000000', '2026-12-12 01:08:00.000000'),
-- 黄杰 ↔ 张伟
('10001', 'u_huangjie', 'c2c:u_huangjie:u_zhangwei', 'c2c', 'u_zhangwei',
 'm_c2c_061', 2, CAST('{"msg_type":1,"text":"收到。变更单：仅 worker 与 admin 静态资源，conn 无变更。","from_id":"u_zhangwei","status":"normal"}' AS JSON),
 '2026-12-12 02:36:00.000000', 2, 1, 0, 0, 0, NULL, '2026-12-12 02:30:00.000000', '2026-12-12 02:36:00.000000'),
('10001', 'u_zhangwei', 'c2c:u_huangjie:u_zhangwei', 'c2c', 'u_huangjie',
 'm_c2c_061', 2, CAST('{"msg_type":1,"text":"收到。变更单：仅 worker 与 admin 静态资源，conn 无变更。","from_id":"u_zhangwei","status":"normal"}' AS JSON),
 '2026-12-12 02:36:00.000000', 2, 2, 0, 0, 0, NULL, '2026-12-12 02:30:00.000000', '2026-12-12 02:36:00.000000'),
-- VIP ↔ 客服
('10001', 'u_vip_customer', 'c2c:desk_svc_support:u_vip_customer', 'c2c', 'desk_svc_support',
 'm_c2c_071', 2, CAST('{"msg_type":1,"text":"您好，已为您接入人工客服，请稍候。","from_id":"desk_svc_support","status":"normal"}' AS JSON),
 '2026-12-12 02:40:20.000000', 2, 1, 0, 0, 0, NULL, '2026-12-12 02:40:00.000000', '2026-12-12 02:40:20.000000'),
('10001', 'desk_svc_support', 'c2c:desk_svc_support:u_vip_customer', 'c2c', 'u_vip_customer',
 'm_c2c_071', 2, CAST('{"msg_type":1,"text":"您好，已为您接入人工客服，请稍候。","from_id":"desk_svc_support","status":"normal"}' AS JSON),
 '2026-12-12 02:40:20.000000', 1, 2, 1, 0, 0, NULL, '2026-12-12 02:40:00.000000', '2026-12-12 02:40:20.000000'),
-- 群会话（各成员）
('10001', 'u_chenhao', 'group:g_product_rd', 'group', NULL,
 'm_grp_018', 18, CAST('{"msg_type":1,"text":"我会同步运营侧文案审核进度，最晚 18:00 前定稿。","from_id":"u_linyue","status":"normal"}' AS JSON),
 '2026-12-12 03:10:00.000000', 17, 0, 1, 1, 0, NULL, '2025-03-10 02:00:00.000000', '2026-12-12 03:10:00.000000'),
('10001', 'u_linyue', 'group:g_product_rd', 'group', NULL,
 'm_grp_018', 18, CAST('{"msg_type":1,"text":"我会同步运营侧文案审核进度，最晚 18:00 前定稿。","from_id":"u_linyue","status":"normal"}' AS JSON),
 '2026-12-12 03:10:00.000000', 18, 0, 0, 1, 0, NULL, '2025-03-10 02:00:00.000000', '2026-12-12 03:10:00.000000'),
('10001', 'u_zhangwei', 'group:g_product_rd', 'group', NULL,
 'm_grp_018', 18, CAST('{"msg_type":1,"text":"我会同步运营侧文案审核进度，最晚 18:00 前定稿。","from_id":"u_linyue","status":"normal"}' AS JSON),
 '2026-12-12 03:10:00.000000', 16, 0, 2, 0, 0, NULL, '2025-03-10 02:00:00.000000', '2026-12-12 03:10:00.000000'),
('10001', 'u_liuna', 'group:g_product_rd', 'group', NULL,
 'm_grp_018', 18, CAST('{"msg_type":1,"text":"我会同步运营侧文案审核进度，最晚 18:00 前定稿。","from_id":"u_linyue","status":"normal"}' AS JSON),
 '2026-12-12 03:10:00.000000', 14, 0, 4, 0, 0, NULL, '2025-03-10 02:00:00.000000', '2026-12-12 03:10:00.000000'),
('10001', 'u_wangqiang', 'group:g_product_rd', 'group', NULL,
 'm_grp_018', 18, CAST('{"msg_type":1,"text":"我会同步运营侧文案审核进度，最晚 18:00 前定稿。","from_id":"u_linyue","status":"normal"}' AS JSON),
 '2026-12-12 03:10:00.000000', 15, 0, 3, 0, 0, NULL, '2025-04-09 03:00:00.000000', '2026-12-12 03:10:00.000000'),
('10001', 'u_sunlei', 'group:g_product_rd', 'group', NULL,
 'm_grp_018', 18, CAST('{"msg_type":1,"text":"我会同步运营侧文案审核进度，最晚 18:00 前定稿。","from_id":"u_linyue","status":"normal"}' AS JSON),
 '2026-12-12 03:10:00.000000', 13, 0, 5, 0, 0, NULL, '2025-05-13 02:00:00.000000', '2026-12-12 03:10:00.000000'),
('10001', 'u_huangjie', 'group:g_product_rd', 'group', NULL,
 'm_grp_018', 18, CAST('{"msg_type":1,"text":"我会同步运营侧文案审核进度，最晚 18:00 前定稿。","from_id":"u_linyue","status":"normal"}' AS JSON),
 '2026-12-12 03:10:00.000000', 16, 0, 2, 0, 0, NULL, '2025-05-21 06:00:00.000000', '2026-12-12 03:10:00.000000'),
('10001', 'u_newcomer', 'group:g_product_rd', 'group', NULL,
 'm_grp_018', 18, CAST('{"msg_type":1,"text":"我会同步运营侧文案审核进度，最晚 18:00 前定稿。","from_id":"u_linyue","status":"normal"}' AS JSON),
 '2026-12-12 03:10:00.000000', 11, 0, 7, 0, 0, NULL, '2026-11-21 02:30:00.000000', '2026-12-12 03:10:00.000000'),
('10001', 'u_zhoumin', 'group:g_design_collab', 'group', NULL,
 'm_grp_d09', 9, CAST('{"msg_type":1,"text":"Harmony 推送卡片实机图，间距按 8pt 栅格。","from_id":"u_wangqiang","status":"normal"}' AS JSON),
 '2026-12-12 02:28:30.000000', 9, 0, 0, 0, 0, NULL, '2025-04-12 03:00:00.000000', '2026-12-12 02:28:30.000000'),
('10001', 'u_liuna', 'group:g_design_collab', 'group', NULL,
 'm_grp_d09', 9, CAST('{"msg_type":1,"text":"Harmony 推送卡片实机图，间距按 8pt 栅格。","from_id":"u_wangqiang","status":"normal"}' AS JSON),
 '2026-12-12 02:28:30.000000', 7, 0, 2, 0, 0, NULL, '2025-04-12 03:00:00.000000', '2026-12-12 02:28:30.000000'),
('10001', 'u_linyue', 'group:g_design_collab', 'group', NULL,
 'm_grp_d09', 9, CAST('{"msg_type":1,"text":"Harmony 推送卡片实机图，间距按 8pt 栅格。","from_id":"u_wangqiang","status":"normal"}' AS JSON),
 '2026-12-12 02:28:30.000000', 5, 0, 4, 0, 1, NULL, '2025-04-12 03:00:00.000000', '2026-12-12 02:28:30.000000'),
('10001', 'u_wangqiang', 'group:g_design_collab', 'group', NULL,
 'm_grp_d09', 9, CAST('{"msg_type":1,"text":"Harmony 推送卡片实机图，间距按 8pt 栅格。","from_id":"u_wangqiang","status":"normal"}' AS JSON),
 '2026-12-12 02:28:30.000000', 9, 0, 0, 0, 0, NULL, '2025-04-15 04:00:00.000000', '2026-12-12 02:28:30.000000'),
('10001', 'u_chenhao', 'group:g_company_all', 'group', NULL,
 'm_grp_c06', 6, CAST('{"msg_type":1,"text":"客服中心本周排班已更新，灰度期间晚班加开 1 人。","from_id":"u_meiling","status":"normal"}' AS JSON),
 '2026-12-12 00:30:00.000000', 6, 0, 0, 0, 1, NULL, '2025-03-01 03:00:00.000000', '2026-12-12 00:30:00.000000'),
('10001', 'u_xiaoyu', 'group:g_company_all', 'group', NULL,
 'm_grp_c06', 6, CAST('{"msg_type":1,"text":"客服中心本周排班已更新，灰度期间晚班加开 1 人。","from_id":"u_meiling","status":"normal"}' AS JSON),
 '2026-12-12 00:30:00.000000', 4, 0, 2, 1, 0, NULL, '2025-06-01 01:10:00.000000', '2026-12-12 00:30:00.000000'),
('10001', 'u_linyue', 'group:g_sprint_meet', 'group', NULL,
 'm_grp_s05', 5, CAST('{"msg_type":1,"text":"昨天：Harmony 卡片；今天：到达回执；阻塞：无。","from_id":"u_wangqiang","status":"normal"}' AS JSON),
 '2026-12-12 01:36:00.000000', 5, 0, 0, 0, 0, NULL, '2026-12-08 01:00:00.000000', '2026-12-12 01:36:00.000000'),
('10001', 'u_zhangwei', 'group:g_sprint_meet', 'group', NULL,
 'm_grp_s05', 5, CAST('{"msg_type":1,"text":"昨天：Harmony 卡片；今天：到达回执；阻塞：无。","from_id":"u_wangqiang","status":"normal"}' AS JSON),
 '2026-12-12 01:36:00.000000', 3, 0, 2, 0, 0, NULL, '2026-12-08 01:00:00.000000', '2026-12-12 01:36:00.000000');

-- ---------------------------------------------------------------------------
-- 设备 Token
-- ---------------------------------------------------------------------------
INSERT INTO im_devices (sdk_app_id, user_id, device_id, platform, vendor, token, created_at, updated_at) VALUES
('10001', 'u_chenhao',   'dev_ios_chenhao_01',   'ios',     'apns',   'apns_token_chenhao_9f2a', '2026-01-01 02:00:00.000000', '2026-12-10 01:00:00.000000'),
('10001', 'u_linyue',    'dev_web_linyue_01',    'web',     'fcm',    'fcm_token_linyue_web_77',  '2026-02-01 03:00:00.000000', '2026-12-11 03:20:00.000000'),
('10001', 'u_zhangwei',  'dev_mac_zhangwei_01',  'macos',   'apns',   'apns_token_zhangwei_mac',  '2026-03-01 04:00:00.000000', '2026-12-11 08:00:00.000000'),
('10001', 'u_liuna',     'dev_win_liuna_01',     'windows', 'fcm',    'fcm_token_liuna_win_12',   '2026-03-05 05:00:00.000000', '2026-12-12 01:30:00.000000'),
('10001', 'u_wangqiang', 'dev_hm_wangqiang_01',  'harmony', 'huawei', 'hw_token_wangqiang_88',    '2026-04-01 06:00:00.000000', '2026-12-12 02:10:00.000000'),
('10001', 'u_wangqiang', 'dev_and_wangqiang_01', 'android', 'xiaomi', 'mi_token_wangqiang_19',    '2026-04-01 06:05:00.000000', '2026-12-10 08:00:00.000000'),
('10001', 'u_vip_customer','dev_ios_zhao_01',    'ios',     'apns',   'apns_token_zhao_vip_01',   '2026-01-08 03:10:00.000000', '2026-12-12 02:40:00.000000'),
('10001', 'u_agent_xiaoli','dev_web_agent_li',   'web',     'fcm',    'fcm_token_agent_li_01',    '2025-07-02 01:00:00.000000', '2026-12-12 01:05:00.000000');

-- ---------------------------------------------------------------------------
-- 用户标签（运营推送受众）
-- ---------------------------------------------------------------------------
INSERT INTO im_user_tags (sdk_app_id, user_id, tag, created_at) VALUES
('10001', 'u_chenhao',      'employee',  '2025-03-01 02:10:00.000000'),
('10001', 'u_chenhao',      'manager',   '2025-03-01 02:10:00.000000'),
('10001', 'u_linyue',       'employee',  '2025-03-01 02:10:00.000000'),
('10001', 'u_linyue',       'product',   '2025-03-01 02:10:00.000000'),
('10001', 'u_zhangwei',     'employee',  '2025-03-02 01:20:00.000000'),
('10001', 'u_zhangwei',     'engineer',  '2025-03-02 01:20:00.000000'),
('10001', 'u_liuna',        'employee',  '2025-03-02 01:20:00.000000'),
('10001', 'u_liuna',        'engineer',  '2025-03-02 01:20:00.000000'),
('10001', 'u_wangqiang',    'employee',  '2025-04-08 03:10:00.000000'),
('10001', 'u_wangqiang',    'engineer',  '2025-04-08 03:10:00.000000'),
('10001', 'u_wangqiang',    'mobile',    '2025-04-08 03:10:00.000000'),
('10001', 'u_zhoumin',      'employee',  '2025-04-10 04:10:00.000000'),
('10001', 'u_zhoumin',      'design',    '2025-04-10 04:10:00.000000'),
('10001', 'u_sunlei',       'employee',  '2025-05-12 02:40:00.000000'),
('10001', 'u_sunlei',       'qa',        '2025-05-12 02:40:00.000000'),
('10001', 'u_huangjie',     'employee',  '2025-05-20 06:10:00.000000'),
('10001', 'u_huangjie',     'sre',       '2025-05-20 06:10:00.000000'),
('10001', 'u_xiaoyu',       'employee',  '2025-06-01 01:10:00.000000'),
('10001', 'u_xiaoyu',       'ops',       '2025-06-01 01:10:00.000000'),
('10001', 'u_gaofeng',      'employee',  '2025-06-15 02:10:00.000000'),
('10001', 'u_gaofeng',      'sales',     '2025-06-15 02:10:00.000000'),
('10001', 'u_meiling',      'employee',  '2025-07-01 01:40:00.000000'),
('10001', 'u_meiling',      'cs',        '2025-07-01 01:40:00.000000'),
('10001', 'u_newcomer',     'employee',  '2026-11-20 02:10:00.000000'),
('10001', 'u_newcomer',     'intern',    '2026-11-20 02:10:00.000000'),
('10001', 'u_vip_customer', 'customer',  '2026-01-08 03:10:00.000000'),
('10001', 'u_vip_customer', 'vip',       '2026-01-08 03:10:00.000000'),
('10001', 'u_vip_customer', 'region_east','2026-01-08 03:10:00.000000');

-- ---------------------------------------------------------------------------
-- 运营推送任务
-- ---------------------------------------------------------------------------
INSERT INTO im_push_campaigns (
  sdk_app_id, campaign_id, title, from_id, body_json, audience_type, condition_json,
  online_only, status, total_targets, sent_count, fail_count, cursor_user_id,
  created_by, error_message, created_at, updated_at, finished_at
) VALUES
('10001', 'camp_20261205_all', '双十二活动预热-全员', 'u_xiaoyu',
 CAST('{"title":"星河双十二","text":"企业版限时权益已开启，点击查看活动详情","deep_link":"xinghe://campaign/1212"}' AS JSON),
 'all', CAST('{}' AS JSON), 0, 'done', 15, 14, 1, 'u_zhoumin',
 'admin_xiaoyu', '', '2026-12-05 02:00:00.000000', '2026-12-05 02:08:00.000000', '2026-12-05 02:08:00.000000'),
('10001', 'camp_20261211_eng', '研发同学灰度提醒', 'u_linyue',
 CAST('{"title":"S48 灰度通知","text":"今晚 20:00 灰度 10% 租户，请相关同学在线值守","deep_link":"xinghe://ops/oncall"}' AS JSON),
 'tags', CAST('{"tags_and":["employee"],"tags_or":["engineer","qa","sre"],"tags_not":["intern"]}' AS JSON),
 1, 'done', 6, 6, 0, 'u_zhangwei',
 'admin_linyue', '', '2026-12-11 08:00:00.000000', '2026-12-11 08:03:00.000000', '2026-12-11 08:03:00.000000'),
('10001', 'camp_20261212_vip01', '云启零售门店试推', 'u_gaofeng',
 CAST('{"title":"门店活动试推","text":"华东门店双十二优惠已就绪","deep_link":"xinghe://vip/east"}' AS JSON),
 'tags', CAST('{"tags_and":["vip","region_east"]}' AS JSON),
 0, 'running', 1, 0, 0, '',
 'admin_gaofeng', '', '2026-12-12 02:20:00.000000', '2026-12-12 02:21:00.000000', NULL),
('10001', 'camp_20261120_fail', '失败样例-错误受众', 'u_xiaoyu',
 CAST('{"title":"测试","text":"不应投递"}' AS JSON),
 'tags', CAST('{"tags_and":["not_exist_tag"]}' AS JSON),
 1, 'failed', 0, 0, 0, '',
 'admin_xiaoyu', 'audience resolved empty', '2026-11-20 03:00:00.000000', '2026-11-20 03:00:05.000000', '2026-11-20 03:00:05.000000');

-- ---------------------------------------------------------------------------
-- 内容审核
-- ---------------------------------------------------------------------------
INSERT INTO im_moderation_strategies (sdk_app_id, sync_json, async_json, actions_json, fail_mode, enabled, updated_at) VALUES
('10001',
 CAST('{"text_keyword":true,"regex_rules":true,"max_text_len":8192}' AS JSON),
 CAST('{"image":true,"audio":false,"video":false,"text_model":false}' AS JSON),
 CAST('{"on_block":["reject_send"],"on_severe":["reject_send","notify_admin"]}' AS JSON),
 'open', 1, '2026-12-01 00:00:00.000000');

INSERT INTO im_moderation_words (sdk_app_id, word, match_mode, label, action, version, enabled, created_at, updated_at) VALUES
('10001', '加微信领红包', 'fuzzy', 'spam',    'block',   3, 1, '2026-01-10 00:00:00.000000', '2026-11-01 00:00:00.000000'),
('10001', '代开发票',   'fuzzy', 'fraud',   'block',   3, 1, '2026-01-10 00:00:00.000000', '2026-11-01 00:00:00.000000'),
('10001', '色情',       'fuzzy', 'porn',    'block',   3, 1, '2026-01-10 00:00:00.000000', '2026-11-01 00:00:00.000000'),
('10001', '傻逼',       'exact', 'abuse',   'replace', 3, 1, '2026-02-01 00:00:00.000000', '2026-11-01 00:00:00.000000'),
('10001', '内部股价',   'fuzzy', 'politics','block',   3, 1, '2026-03-01 00:00:00.000000', '2026-11-01 00:00:00.000000');

INSERT INTO im_moderation_hits (sdk_app_id, msg_id, chat_type, from_id, target_id, scene, labels_json, action, operator, detail, created_at) VALUES
('10001', '', 'c2c', 'u_blocked_spam', 'u_chenhao', 'text',
 CAST('["spam"]' AS JSON), 'block', 'system', '命中敏感词：加微信领红包', '2026-11-01 08:02:00.000000'),
('10001', 'm_c2c_014', 'c2c', 'u_linyue', 'u_zhangwei', 'text',
 CAST('["default"]' AS JSON), 'revoke', 'admin_ops', '发送方主动撤回', '2026-12-11 02:28:45.000000'),
('10001', '', 'group', 'u_blocked_spam', 'g_company_all', 'text',
 CAST('["spam"]' AS JSON), 'block', 'system', '入群申请附言命中营销话术', '2026-11-01 08:06:00.000000');

-- ---------------------------------------------------------------------------
-- 音视频通话详单
-- ---------------------------------------------------------------------------
INSERT INTO im_av_calls (
  sdk_app_id, call_id, media_type, caller_id, callees_json, participants_json,
  state, media_room_id, timeout_sec, timeout_at, end_reason, created_at, updated_at, ended_at
) VALUES
('10001', 'call_seed_001', 'video', 'u_linyue',
 CAST('["u_zhangwei","u_liuna"]' AS JSON),
 CAST('[{"user_id":"u_linyue","role":"caller","state":"left"},{"user_id":"u_zhangwei","role":"callee","state":"left"},{"user_id":"u_liuna","role":"callee","state":"left"}]' AS JSON),
 'ended', 'room_seed_001', 60, '2026-12-11 03:01:00.000000', 'hangup',
 '2026-12-11 03:00:00.000000', '2026-12-11 03:28:00.000000', '2026-12-11 03:28:00.000000'),
('10001', 'call_seed_002', 'audio', 'u_gaofeng',
 CAST('["u_vip_customer"]' AS JSON),
 CAST('[{"user_id":"u_gaofeng","role":"caller","state":"left"},{"user_id":"u_vip_customer","role":"callee","state":"rejected"}]' AS JSON),
 'ended', '', 60, '2026-12-12 01:51:00.000000', 'reject',
 '2026-12-12 01:50:00.000000', '2026-12-12 01:50:40.000000', '2026-12-12 01:50:40.000000'),
('10001', 'call_seed_003', 'video', 'u_chenhao',
 CAST('["u_linyue"]' AS JSON),
 CAST('[{"user_id":"u_chenhao","role":"caller","state":"left"},{"user_id":"u_linyue","role":"callee","state":"timeout"}]' AS JSON),
 'ended', '', 45, '2026-12-10 07:20:45.000000', 'timeout',
 '2026-12-10 07:20:00.000000', '2026-12-10 07:20:45.000000', '2026-12-10 07:20:45.000000');

-- ---------------------------------------------------------------------------
-- 智能客服
-- ---------------------------------------------------------------------------
INSERT INTO im_desk_skill_groups (sdk_app_id, skill_group_id, name, im_peer_id, queue_timeout_sec, extra_json, created_at, updated_at) VALUES
('10001', 'sg_support', '综合客服', 'desk_svc_support', 300,
 CAST('{"business_hours":"09:00-21:00","timezone":"Asia/Shanghai"}' AS JSON),
 '2025-07-01 01:00:00.000000', '2026-12-01 00:00:00.000000'),
('10001', 'sg_tech', '技术支持', 'desk_svc_support', 180,
 CAST('{"escalate_to":"sg_support"}' AS JSON),
 '2025-07-01 01:00:00.000000', '2026-12-01 00:00:00.000000');

INSERT INTO im_desk_agents (sdk_app_id, agent_id, user_id, display_name, skill_group_ids, max_concurrent, status, created_at, updated_at) VALUES
('10001', 'agent_xiaoli', 'u_agent_xiaoli', '客服小李', CAST('["sg_support"]' AS JSON), 5, 'busy',    '2025-07-01 01:35:00.000000', '2026-12-12 02:42:00.000000'),
('10001', 'agent_daming', 'u_agent_daming', '客服大明', CAST('["sg_support","sg_tech"]' AS JSON), 8, 'ready', '2025-07-01 01:36:00.000000', '2026-12-12 01:06:00.000000'),
('10001', 'agent_meiling','u_meiling',      '梅玲(主管)', CAST('["sg_support","sg_tech"]' AS JSON), 3, 'offline', '2025-07-01 01:30:00.000000', '2026-12-12 01:00:00.000000');

INSERT INTO im_desk_bots (sdk_app_id, bot_id, name, welcome, faq_json, transfer_rules_json, prompt_version, llm_quota_daily, enabled, created_at, updated_at) VALUES
('10001', 'bot_default', '星河智能助手',
 '您好，我是星河智能助手，可先试试输入「退货」「发版」「推送」等关键词，或直接转人工。',
 CAST('[
   {"keywords":["退货","退款","七天"],"answer":"企业版支持按合同约定退订；个人版支持七天无理由退货，提交工单后 1-3 个工作日处理。"},
   {"keywords":["发版","灰度","上线"],"answer":"常规发版窗口为周五 20:00；紧急热修需走变更单并由值班 SRE 审批。"},
   {"keywords":["推送","运营推送","标签"],"answer":"可在管理后台「运营推送」创建任务，支持全员或按标签圈选；建议先灰度再全量。"},
   {"keywords":["密码","登录","UserSig"],"answer":"UserSig 由业务后台签发，过期请联系贵司研发重新获取，客服无法直接重置。"}
 ]' AS JSON),
 CAST('{"keywords":["人工","客服","转人工"],"faq_miss_threshold":2,"fallback_reply":"暂时没有理解您的问题，已为您转接人工客服。"}' AS JSON),
 'v2026.12.01', 50000, 1, '2025-07-01 01:00:00.000000', '2026-12-01 00:00:00.000000');

INSERT INTO im_desk_knowledge_docs (sdk_app_id, doc_id, bot_id, title, keywords_json, content, source, status, created_at, updated_at) VALUES
('10001', 'doc_refund', 'bot_default', '退货与退款说明',
 CAST('["退货","退款","七天无理由"]' AS JSON),
 '个人版：购买后 7 日内未超额使用可申请退款。企业版：按合同条款执行，需客户成功经理审批。',
 'upload', 'indexed', '2026-06-01 00:00:00.000000', '2026-11-01 00:00:00.000000'),
('10001', 'doc_campaign', 'bot_default', '运营推送使用指南',
 CAST('["运营推送","标签推送","全员推送"]' AS JSON),
 '进入管理后台 → 运营推送 → 新建任务。选择受众后可预估人数。建议先小流量验证文案与落地页。',
 'upload', 'indexed', '2026-10-01 00:00:00.000000', '2026-12-01 00:00:00.000000'),
('10001', 'doc_oncall', 'bot_default', '值班与故障升级',
 CAST('["值班","故障","升级"]' AS JSON),
 'P0 故障立即 @SRE 值班并拉起语音会议；P1 15 分钟内响应；P2 工作时段处理。',
 'api', 'indexed', '2026-08-15 00:00:00.000000', '2026-12-01 00:00:00.000000');

INSERT INTO im_desk_sessions (
  sdk_app_id, session_id, user_id, channel, skill_group_id, state, bot_id, agent_id, im_peer_id,
  queue_joined_at, assigned_at, closed_at, rate_score, rate_comment, extra_json, created_at, updated_at
) VALUES
('10001', 'ds_seed_001', 'u_vip_customer', 'app', 'sg_support', 'agent_serving', 'bot_default', 'agent_xiaoli', 'desk_svc_support',
 '2026-12-12 02:40:25.000000', '2026-12-12 02:41:50.000000', NULL, NULL, '',
 CAST('{"campaign_id":"camp_20261212_vip01","priority":"vip"}' AS JSON),
 '2026-12-12 02:40:00.000000', '2026-12-12 02:42:00.000000'),
('10001', 'ds_seed_002', 'u_gaofeng', 'web', 'sg_tech', 'closed', 'bot_default', 'agent_daming', 'desk_svc_support',
 '2026-12-08 03:00:00.000000', '2026-12-08 03:02:00.000000', '2026-12-08 03:25:00.000000', 5, '解答及时，问题已解决',
 CAST('{"topic":"企业版报价单导出"}' AS JSON),
 '2026-12-08 02:58:00.000000', '2026-12-08 03:25:00.000000'),
('10001', 'ds_seed_003', 'u_newcomer', 'app', 'sg_support', 'closed', 'bot_default', '', 'desk_svc_support',
 NULL, NULL, '2026-12-11 04:10:00.000000', 4, '机器人回答了退货政策',
 CAST('{"resolved_by":"bot"}' AS JSON),
 '2026-12-11 04:00:00.000000', '2026-12-11 04:10:00.000000'),
('10001', 'ds_seed_004', 'u_liuna', 'web', 'sg_support', 'queuing', '', '', 'desk_svc_support',
 '2026-12-12 03:05:00.000000', NULL, NULL, NULL, '',
 CAST('{"topic":"管理后台权限申请"}' AS JSON),
 '2026-12-12 03:05:00.000000', '2026-12-12 03:05:00.000000');

-- ---------------------------------------------------------------------------
-- 应用配置 / 审计日志
-- ---------------------------------------------------------------------------
INSERT INTO im_app_configs (sdk_app_id, multi_login_policy, retention_days, feature_flags_json, updated_at, created_at) VALUES
('10001', 'kick_same_platform', 180,
 CAST('{"read_receipt":true,"moderation":true,"desk":true,"av":true,"campaign":true}' AS JSON),
 '2026-12-01 00:00:00.000000', '2025-03-01 00:00:00.000000');

INSERT INTO im_admin_audit_logs (sdk_app_id, domain, operator, action, target, detail, ip, result, latency_ms, created_at) VALUES
('10001', 'admin', 'admin_xiaoyu',  'campaign.create', 'camp_20261205_all',  '创建全员推送任务', '10.8.1.21', 'ok', 42, '2026-12-05 02:00:01.000000'),
('10001', 'admin', 'admin_linyue',  'campaign.create', 'camp_20261211_eng',  '创建研发灰度提醒', '10.8.1.33', 'ok', 38, '2026-12-11 08:00:02.000000'),
('10001', 'admin', 'admin_ops',     'message.revoke',  'm_c2c_014',          '管理员协助撤回', '10.8.0.10', 'ok', 25, '2026-12-11 02:28:50.000000'),
('10001', 'admin', 'admin_chenhao', 'account.invalidate', 'u_blocked_spam',  '封禁营销骚扰账号', '10.8.0.2', 'ok', 31, '2026-11-01 08:15:00.000000'),
('10001', 'desk',  'u_agent_xiaoli','desk.session.assign','ds_seed_001',     'VIP 会话接入', '10.8.2.15', 'ok', 18, '2026-12-12 02:41:55.000000'),
('10001', 'admin', 'admin_gaofeng', 'campaign.create', 'camp_20261212_vip01','创建 VIP 门店试推', '10.8.1.55', 'ok', 51, '2026-12-12 02:20:03.000000'),
('10001', 'admin', 'admin_xiaoyu',  'campaign.create', 'camp_20261120_fail', '空受众任务失败样例', '10.8.1.21', 'failed', 19, '2026-11-20 03:00:04.000000');

COMMIT;

-- 汇总
SELECT 'accounts' AS item, COUNT(*) AS cnt FROM im_accounts WHERE sdk_app_id='10001'
UNION ALL SELECT 'profiles', COUNT(*) FROM im_profiles WHERE sdk_app_id='10001'
UNION ALL SELECT 'relations', COUNT(*) FROM im_relations WHERE sdk_app_id='10001'
UNION ALL SELECT 'groups', COUNT(*) FROM im_groups WHERE sdk_app_id='10001'
UNION ALL SELECT 'group_members', COUNT(*) FROM im_group_members WHERE sdk_app_id='10001'
UNION ALL SELECT 'c2c_messages', COUNT(*) FROM im_c2c_messages WHERE sdk_app_id='10001'
UNION ALL SELECT 'group_messages', COUNT(*) FROM im_group_messages WHERE sdk_app_id='10001'
UNION ALL SELECT 'conversations', COUNT(*) FROM im_conversations WHERE sdk_app_id='10001'
UNION ALL SELECT 'desk_sessions', COUNT(*) FROM im_desk_sessions WHERE sdk_app_id='10001'
UNION ALL SELECT 'campaigns', COUNT(*) FROM im_push_campaigns WHERE sdk_app_id='10001';
