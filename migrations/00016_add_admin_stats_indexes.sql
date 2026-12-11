-- +goose Up
-- 管理后台仪表盘按 (sdk_app_id, created_at) 范围统计所需的覆盖索引，避免全表扫描。
ALTER TABLE im_c2c_messages
    ADD KEY idx_app_created (sdk_app_id, created_at);

ALTER TABLE im_group_messages
    ADD KEY idx_app_created (sdk_app_id, created_at);

ALTER TABLE im_accounts
    ADD KEY idx_app_created (sdk_app_id, created_at);

ALTER TABLE im_av_calls
    ADD KEY idx_app_created (sdk_app_id, created_at);

-- +goose Down
ALTER TABLE im_av_calls
    DROP KEY idx_app_created;

ALTER TABLE im_accounts
    DROP KEY idx_app_created;

ALTER TABLE im_group_messages
    DROP KEY idx_app_created;

ALTER TABLE im_c2c_messages
    DROP KEY idx_app_created;
