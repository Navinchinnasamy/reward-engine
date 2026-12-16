CREATE TABLE campaigns (
  id BIGINT IDENTITY(1,1) NOT NULL PRIMARY KEY,
  code NVARCHAR(50) NOT NULL,
  name NVARCHAR(150) NOT NULL,
  description NVARCHAR(1000) NULL,
  status NVARCHAR(20) NOT NULL,
  priority INT NOT NULL DEFAULT 0,
  is_exclusive BIT NOT NULL DEFAULT 0,
  reward_type NVARCHAR(30) NOT NULL,
  start_at DATETIME2(3) NULL,
  end_at DATETIME2(3) NULL,
  config_json NVARCHAR(MAX) NOT NULL,
  version INT NOT NULL DEFAULT 1,
  created_by NVARCHAR(100) NULL,
  updated_by NVARCHAR(100) NULL,
  approved_by NVARCHAR(100) NULL,
  created_at DATETIME2(3) NOT NULL,
  updated_at DATETIME2(3) NOT NULL
);
CREATE UNIQUE INDEX ux_campaigns_code ON campaigns (code);
CREATE INDEX ix_campaigns_status ON campaigns (status);

CREATE TABLE campaign_audits (
  id BIGINT IDENTITY(1,1) NOT NULL PRIMARY KEY,
  campaign_id BIGINT NOT NULL,
  audit_action NVARCHAR(30) NOT NULL,
  actor NVARCHAR(100) NULL,
  note NVARCHAR(500) NULL,
  snapshot_json NVARCHAR(MAX) NULL,
  created_at DATETIME2(3) NOT NULL
);
CREATE INDEX ix_audits_campaign ON campaign_audits (campaign_id, created_at);

CREATE TABLE evaluations (
  id BIGINT IDENTITY(1,1) NOT NULL PRIMARY KEY,
  transaction_id NVARCHAR(64) NOT NULL,
  user_id NVARCHAR(64) NOT NULL,
  amount_minor BIGINT NOT NULL,
  txn_type NVARCHAR(30) NULL,
  outcome NVARCHAR(20) NOT NULL,
  total_cashback_minor BIGINT NOT NULL DEFAULT 0,
  total_points BIGINT NOT NULL DEFAULT 0,
  reward_count INT NOT NULL DEFAULT 0,
  decisions_json NVARCHAR(MAX) NULL,
  latency_us INT NOT NULL DEFAULT 0,
  eval_day CHAR(8) NOT NULL,
  created_at DATETIME2(3) NOT NULL
);
CREATE UNIQUE INDEX ux_evaluations_txn ON evaluations (transaction_id);
CREATE INDEX ix_evaluations_user ON evaluations (user_id, created_at);
CREATE INDEX ix_evaluations_day ON evaluations (eval_day);

CREATE TABLE rewards (
  id BIGINT IDENTITY(1,1) NOT NULL PRIMARY KEY,
  evaluation_id BIGINT NOT NULL,
  transaction_id NVARCHAR(64) NOT NULL,
  user_id NVARCHAR(64) NOT NULL,
  campaign_id BIGINT NOT NULL,
  campaign_code NVARCHAR(50) NOT NULL,
  campaign_name NVARCHAR(150) NOT NULL,
  reward_type NVARCHAR(30) NOT NULL,
  cashback_minor BIGINT NOT NULL DEFAULT 0,
  points BIGINT NOT NULL DEFAULT 0,
  voucher_code NVARCHAR(40) NULL,
  label NVARCHAR(120) NULL,
  cost_minor BIGINT NOT NULL DEFAULT 0,
  status NVARCHAR(20) NOT NULL,
  is_partial BIT NOT NULL DEFAULT 0,
  available_at DATETIME2(3) NOT NULL,
  expires_at DATETIME2(3) NULL,
  reward_day CHAR(8) NOT NULL,
  budget_lines_json NVARCHAR(MAX) NULL,
  created_at DATETIME2(3) NOT NULL,
  reversed_at DATETIME2(3) NULL,
  reverse_reason NVARCHAR(200) NULL
);
CREATE INDEX ix_rewards_txn ON rewards (transaction_id);
CREATE INDEX ix_rewards_user ON rewards (user_id, created_at);
CREATE INDEX ix_rewards_campaign ON rewards (campaign_id, status);
CREATE INDEX ix_rewards_release ON rewards (status, available_at);
CREATE INDEX ix_rewards_expiry ON rewards (status, expires_at);
CREATE INDEX ix_rewards_day ON rewards (reward_day);
