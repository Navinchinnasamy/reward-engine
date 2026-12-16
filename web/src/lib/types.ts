export type CampaignStatus = 'DRAFT' | 'PENDING_APPROVAL' | 'ACTIVE' | 'PAUSED' | 'ENDED' | 'ARCHIVED'
export type RewardType = 'CASHBACK_FIXED' | 'CASHBACK_PERCENT' | 'CASHBACK_TIERED' | 'POINTS_FIXED' | 'POINTS_PER_AMOUNT' | 'SCRATCH_CARD' | 'VOUCHER'

export interface Condition {
  type: 'group' | 'rule'
  logic?: 'AND' | 'OR'
  negate?: boolean
  children?: Condition[]
  field?: string
  operator?: string
  value?: unknown
}

export interface Tier { minAmount: number; maxAmount?: number; percent?: number; fixed?: number }
export interface ScratchOption { label: string; amount?: number; points?: number; weight: number }

export interface RewardConfig {
  type: RewardType
  fixedAmount?: number
  percent?: number
  maxAmount?: number
  points?: number
  pointsPerUnit?: number
  unitAmount?: number
  maxPoints?: number
  pointValue?: number
  tiers?: Tier[]
  options?: ScratchOption[]
  voucherPrefix?: string
  voucherValue?: number
}

export interface BudgetConfig {
  totalBudget?: number
  dailyBudget?: number
  monthlyBudget?: number
  userTotalBudget?: number
  userDailyBudget?: number
  userMonthlyBudget?: number
  maxRewardsTotal?: number
  maxRewardsPerUser?: number
  maxRewardsPerUserDaily?: number
  maxRewardsPerUserMonthly?: number
  allowPartial?: boolean
}

export interface Campaign {
  id?: number
  code: string
  name: string
  description?: string
  status?: CampaignStatus
  priority: number
  exclusive?: boolean
  startAt?: string | null
  endAt?: string | null
  conditions?: Condition
  reward: RewardConfig
  budget: BudgetConfig
  nth: { mode?: string; n?: number; scope?: string }
  schedule: { mode?: string; delayDays?: number; date?: string | null }
  expiry: { mode?: string; days?: number; date?: string | null }
  tags?: string[]
  version?: number
  createdBy?: string
  updatedBy?: string
  approvedBy?: string
  createdAt?: string
  updatedAt?: string
}

export interface RewardValue { cashback: number; points: number; voucherCode?: string; label?: string; cost: number }
export interface Reward {
  id?: number
  transactionId: string
  userId: string
  campaignId: number
  campaignCode: string
  campaignName: string
  rewardType: RewardType
  value: RewardValue
  status: 'PENDING' | 'AVAILABLE' | 'EXPIRED' | 'REVERSED'
  availableAt: string
  expiresAt?: string
  partial?: boolean
  createdAt: string
}
export interface Decision { campaignId: number; campaignCode: string; campaignName: string; outcome: string; detail?: string; nthCount?: number }
export interface EvaluationResult {
  transactionId: string
  userId: string
  rewards: Reward[]
  decisions: Decision[]
  totalCashback: number
  totalPoints: number
  duplicate?: boolean
}

export interface FieldSpec { name: string; label: string; kind: 'money' | 'number' | 'string' | 'day' | 'any'; options?: string[] }
export interface OperatorSpec { name: string; label: string; arity: 'none' | 'single' | 'list' | 'range' }
export interface ServerInfo { version: string; mode: string; database: string; redis: boolean; approvalRequired: boolean; securityEnabled: boolean; timezone: string }
export interface Meta {
  fields: FieldSpec[]
  operators: OperatorSpec[]
  rewardTypes: RewardType[]
  statuses: CampaignStatus[]
  nthModes: string[]
  nthScopes: string[]
  scheduleModes: string[]
  expiryModes: string[]
  server: ServerInfo
}

export interface SeriesPoint { day: string; evaluations: number; rewards: number; cashback: number; points: number; cost: number }
export interface BudgetMeter { label: string; used: number; limit: number }
export interface CampaignCard { id: number; code: string; name: string; status: CampaignStatus; rewardType: RewardType; rewards: number; cost: number; todayCost: number; meters: BudgetMeter[] }
export interface Dashboard {
  generatedAt: string
  today: SeriesPoint
  hitRate: number
  activeCampaigns: number
  pendingApproval: number
  series: SeriesPoint[]
  campaigns: CampaignCard[]
  byType: { key: string; count: number; cost: number }[]
  byStatus: { key: string; count: number; cost: number }[]
  recent: Reward[]
}

export interface DryRunCampaignStat {
  campaignId: number; code: string; name: string; status: string
  matched: number; rewarded: number; notEligible: number; nthSkipped: number; budgetExhausted: number; noWin: number; skipped: number
  cashback: number; points: number; cost: number
}
export interface DryRunRow {
  index: number; transactionId: string; userId: string; amount: number; txnType?: string; timestamp: string
  totalCashback: number; totalPoints: number; rewards: Reward[]; decisions: Decision[]
}
export interface DryRunReport {
  summary: { transactions: number; rewardedTransactions: number; rewards: number; totalCashback: number; totalPoints: number; totalCost: number; uniqueUsers: number; durationMs: number; rowsSkipped: number }
  campaigns: DryRunCampaignStat[]
  rows: DryRunRow[]
  truncated: boolean
  errors: { row: number; message: string }[]
}
export interface Dataset { name: string; title: string; description: string; rows: number }
export interface AuditEntry { id: number; campaignId: number; action: string; actor: string; note?: string; createdAt: string }
