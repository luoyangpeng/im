-- +goose Up
CREATE TABLE IF NOT EXISTS im_devices (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id  VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    user_id     VARCHAR(64)     NOT NULL COMMENT '绑定用户 ID',
    device_id   VARCHAR(64)     NOT NULL COMMENT '客户端设备唯一标识',
    platform    VARCHAR(16)     NOT NULL COMMENT '设备平台：ios/android/web/windows/macos/harmony',
    vendor      VARCHAR(32)     NOT NULL COMMENT '推送厂商：apns/fcm/huawei/xiaomi/oppo/vivo/honor/getui/jpush/mock',
    token       VARCHAR(512)    NOT NULL COMMENT '厂商推送 Token；同一租户下 vendor+token 唯一以防串推',
    created_at  DATETIME(6)     NOT NULL COMMENT '首次绑定时间（UTC）',
    updated_at  DATETIME(6)     NOT NULL COMMENT '最近更新时间（UTC）',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_app_user_device (sdk_app_id, user_id, device_id),
    UNIQUE KEY uniq_app_vendor_token (sdk_app_id, vendor, token),
    KEY idx_app_user_updated (sdk_app_id, user_id, updated_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='离线推送设备 Token 绑定表';

-- +goose Down
DROP TABLE IF EXISTS im_devices;
