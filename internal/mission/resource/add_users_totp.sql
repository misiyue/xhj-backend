-- App 用户谷歌验证器。密钥和恢复代码只存密文。
ALTER TABLE `users`
  ADD COLUMN `totp_secret` varchar(512) NOT NULL DEFAULT '' COMMENT 'TOTP密钥，AES-GCM密文' AFTER `level_pro_at`,
  ADD COLUMN `totp_enabled` tinyint(4) NOT NULL DEFAULT '0' COMMENT '是否已绑定谷歌验证器:0否,1是' AFTER `totp_secret`,
  ADD COLUMN `totp_confirmed_at` bigint(20) unsigned NOT NULL DEFAULT '0' COMMENT '绑定确认时间' AFTER `totp_enabled`,
  ADD COLUMN `recovery_codes` text COMMENT '一次性恢复代码，AES-GCM密文' AFTER `totp_confirmed_at`;
