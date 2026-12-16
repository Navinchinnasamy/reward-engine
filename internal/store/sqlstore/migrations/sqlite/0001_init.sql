CREATE TABLE campaigns (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  code VARCHAR(50) NOT NULL,
  name VARCHAR(150) NOT NULL,
  description VARCHAR(1000) NULL,
  status VARCHAR(20) NOT NULL,
  priority INT NOT NULL DEFAULT 0,
  is_exclusive INTEGER NOT NULL DEFAULT 0,
  reward_type VARCHAR(30) NOT NULL,
  start_at DATETIME NULL,
  end_at DATETIME NULL,
  config_json TEXT NOT NULL,
  version INT NOT NULL DEFAULT 1,
  created_by VARCHAR(100) NULL,
  updated_by VARCHAR(100) NULL,
  approved_by VARCHAR(100) NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL
);

CREATE TABLE campaign_audits (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  campaign_id BIGINT NOT NULL,
  audit_action VARCHAR(30) NOT NULL,
  actor VARCHAR(100) NULL,
  note VARCHAR(500) NULL,
  snapshot_json TEXT NULL,
  created_at DATETIME NOT NULL
);

CREATE TABLE evaluations (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  transaction_id VARCHAR(64) NOT NULL,
  user_id VARCHAR(64) NOT NULL,
  amount_minor BIGINT NOT NULL,
  txn_type VARCHAR(30) NULL,
  outcome VARCHAR(20) NOT NULL,
  total_cashback_minor BIGINT NOT NULL DEFAULT 0,
  total_points BIGINT NOT NULL DEFAULT 0,
  reward_count INT NOT NULL DEFAULT 0,
  decisions_json TEXT NULL,
  latency_us INT NOT NULL DEFAULT 0,
  eval_day CHAR(8) NOT NULL,
  created_at DATETIME NOT NULL
);

CREATE TABLE rewards (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  evaluation_id BIGINT NOT NULL,
  transaction_id VARCHAR(64) NOT NULL,
  user_id VARCHAR(64) NOT NULL,
  campaign_id BIGINT NOT NULL,
  campaign_code VARCHAR(50) NOT NULL,
  campaign_name VARCHAR(150) NOT NULL,
  reward_type VARCHAR(30) NOT NULL,
  cashback_minor BIGINT NOT NULL DEFAULT 0,
  points BIGINT NOT NULL DEFAULT 0,
  voucher_code VARCHAR(40) NULL,
  label VARCHAR(120) NULL,
  cost_minor BIGINT NOT NULL DEFAULT 0,
  status VARCHAR(20) NOT NULL,
  is_partial INTEGER NOT NULL DEFAULT 0,
  available_at DATETIME NOT NULL,
  expires_at DATETIME NULL,
  reward_day CHAR(8) NOT NULL,
  budget_lines_json TEXT NULL,
  created_at DATETIME NOT NULL,
  reversed_at DATETIME NULL,
  reverse_reason VARCHAR(200) NULL
);

CREATE UNIQUE INDEX ux_campaigns_code ON campaigns (code);
CREATE INDEX ix_campaigns_status ON campaigns (status);
CREATE INDEX ix_audits_campaign ON campaign_audits (campaign_id, created_at);
CREATE UNIQUE INDEX ux_evaluations_txn ON evaluations (transaction_id);
CREATE INDEX ix_evaluations_user ON evaluations (user_id, created_at);
CREATE INDEX ix_evaluations_day ON evaluations (eval_day);
CREATE INDEX ix_rewards_txn ON rewards (transaction_id);
CREATE INDEX ix_rewards_user ON rewards (user_id, created_at);
CREATE INDEX ix_rewards_campaign ON rewards (campaign_id, status);
CREATE INDEX ix_rewards_release ON rewards (status, available_at);
CREATE INDEX ix_rewards_expiry ON rewards (status, expires_at);
CREATE INDEX ix_rewards_day ON rewards (reward_day);
