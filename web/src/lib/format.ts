import type { Campaign, CampaignStatus, Condition, RewardConfig, RewardType } from './types'

const inr = new Intl.NumberFormat('en-IN', { style: 'currency', currency: 'INR', maximumFractionDigits: 2 })
const inrShort = new Intl.NumberFormat('en-IN', { style: 'currency', currency: 'INR', maximumFractionDigits: 0 })
const num = new Intl.NumberFormat('en-IN')

export const money = (v?: number) => inr.format(v ?? 0)
export const moneyShort = (v?: number) => inrShort.format(v ?? 0)
export const count = (v?: number) => num.format(v ?? 0)
export const pct = (v: number) => `${(v * 100).toFixed(1)}%`

export function dayLabel(d: string) {
  // yyyymmdd -> 16 Dec
  const dt = new Date(+d.slice(0, 4), +d.slice(4, 6) - 1, +d.slice(6, 8))
  return dt.toLocaleDateString('en-IN', { day: 'numeric', month: 'short' })
}

export function dateTime(iso?: string | null) {
  if (!iso) return ''
  return new Date(iso).toLocaleString('en-IN', { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit' })
}

export const statusColor: Record<CampaignStatus, string> = {
  DRAFT: 'default', PENDING_APPROVAL: 'gold', ACTIVE: 'green', PAUSED: 'orange', ENDED: 'blue', ARCHIVED: 'default',
}

export const statusLabel = (s?: string) => (s || '').replace(/_/g, ' ').toLowerCase().replace(/^\w/, (c) => c.toUpperCase())

export const rewardTypeLabel: Record<RewardType, string> = {
  CASHBACK_FIXED: 'Fixed cashback',
  CASHBACK_PERCENT: 'Percentage cashback',
  CASHBACK_TIERED: 'Tiered cashback',
  POINTS_FIXED: 'Fixed points',
  POINTS_PER_AMOUNT: 'Points per amount',
  SCRATCH_CARD: 'Scratch card',
  VOUCHER: 'Voucher code',
}

export const outcomeLabel: Record<string, { text: string; color: string }> = {
  REWARDED: { text: 'Rewarded', color: 'green' },
  NOT_IN_DATE_WINDOW: { text: 'Outside dates', color: 'default' },
  CONDITIONS_NOT_MET: { text: 'Rules not met', color: 'default' },
  NTH_NOT_MATCHED: { text: 'Not the Nth', color: 'purple' },
  NO_REWARD_VALUE: { text: 'No win', color: 'cyan' },
  BUDGET_EXHAUSTED: { text: 'Budget used up', color: 'red' },
  SKIPPED_BY_EXCLUSIVE: { text: 'Skipped (exclusive)', color: 'orange' },
  MAX_REWARDS_PER_TRANSACTION: { text: 'Per-txn limit', color: 'orange' },
  ERROR: { text: 'Error', color: 'red' },
}

export function describeReward(r: RewardConfig): string {
  switch (r.type) {
    case 'CASHBACK_FIXED': return `${money(r.fixedAmount)} cashback`
    case 'CASHBACK_PERCENT': return `${r.percent ?? 0}% cashback${r.maxAmount ? `, up to ${money(r.maxAmount)}` : ''}`
    case 'CASHBACK_TIERED': return `Tiered cashback (${r.tiers?.length ?? 0} tiers)${r.maxAmount ? `, up to ${money(r.maxAmount)}` : ''}`
    case 'POINTS_FIXED': return `${count(r.points)} points`
    case 'POINTS_PER_AMOUNT': return `${r.pointsPerUnit ?? 0} points per ${money(r.unitAmount)}${r.maxPoints ? `, up to ${count(r.maxPoints)}` : ''}`
    case 'SCRATCH_CARD': return `Scratch card with ${r.options?.length ?? 0} outcomes`
    case 'VOUCHER': return `${money(r.voucherValue)} voucher (${r.voucherPrefix || 'code'})`
  }
}

const opWords: Record<string, string> = {
  eq: 'is', neq: 'is not', gt: '>', gte: '≥', lt: '<', lte: '≤', in: 'is one of', not_in: 'is not one of',
  between: 'is between', contains: 'contains', starts_with: 'starts with', exists: 'is set', not_exists: 'is not set',
}

function valueText(v: unknown, field?: string): string {
  if (Array.isArray(v)) return v.map((x) => valueText(x, field)).join(field && v.length === 2 ? ' and ' : ', ')
  if (field === 'amount' && typeof v === 'number') return money(v)
  return String(v ?? '')
}

export function describeCondition(c?: Condition, depth = 0): string {
  if (!c) return 'every transaction'
  if (c.type === 'rule') {
    const op = c.operator || ''
    const val = op === 'exists' || op === 'not_exists' ? '' : ' ' + (op === 'between' && Array.isArray(c.value) ? (c.value as unknown[]).map((x) => valueText(x, c.field)).join(' and ') : valueText(c.value, c.field))
    return `${c.negate ? 'not ' : ''}${c.field} ${opWords[op] || op}${val}`
  }
  const kids = c.children ?? []
  if (kids.length === 0) return 'every transaction'
  const text = kids.map((k) => describeCondition(k, depth + 1)).join(c.logic === 'OR' ? ' or ' : ' and ')
  const wrapped = depth > 0 && kids.length > 1 ? `(${text})` : text
  return c.negate ? `not ${wrapped}` : wrapped
}

export function describeCampaign(c: Campaign): string[] {
  const out: string[] = []
  out.push(`When ${describeCondition(c.conditions)}`)
  if (c.nth?.mode && c.nth.mode !== 'NONE') {
    const scope = (c.nth.scope || 'LIFETIME').toLowerCase()
    const m = { EVERY_NTH: `on every ${ordinal(c.nth.n)} qualifying transaction`, EXACT_NTH: `only on the ${ordinal(c.nth.n)} qualifying transaction`, FIRST_N: `on each of the first ${c.nth.n} qualifying transactions` }[c.nth.mode]
    out.push(`${m} (${scope === 'lifetime' ? 'counted over the campaign' : 'counted ' + scope})`)
  }
  out.push(`give ${describeReward(c.reward)}`)
  const b = c.budget || {}
  const caps: string[] = []
  if (b.totalBudget) caps.push(`${money(b.totalBudget)} total`)
  if (b.monthlyBudget) caps.push(`${money(b.monthlyBudget)} a month`)
  if (b.dailyBudget) caps.push(`${money(b.dailyBudget)} a day`)
  if (b.userTotalBudget) caps.push(`${money(b.userTotalBudget)} per user`)
  if (b.userMonthlyBudget) caps.push(`${money(b.userMonthlyBudget)} per user a month`)
  if (b.userDailyBudget) caps.push(`${money(b.userDailyBudget)} per user a day`)
  if (b.maxRewardsPerUser) caps.push(`${b.maxRewardsPerUser} rewards per user`)
  if (b.maxRewardsTotal) caps.push(`${count(b.maxRewardsTotal)} rewards in all`)
  if (caps.length) out.push(`within ${caps.join(', ')}`)
  const s = c.schedule?.mode
  if (s === 'DELAYED') out.push(`released after ${c.schedule.delayDays} days`)
  else if (s === 'END_OF_MONTH') out.push('released at month end')
  else if (s === 'END_OF_CAMPAIGN') out.push('released when the campaign ends')
  else if (s === 'FIXED_DATE') out.push(`released on ${dateTime(c.schedule.date)}`)
  const e = c.expiry?.mode
  if (e === 'DAYS_AFTER') out.push(`expires ${c.expiry.days} days after release`)
  else if (e === 'END_OF_MONTH') out.push('expires at the end of the month')
  else if (e === 'FIXED_DATE') out.push(`expires on ${dateTime(c.expiry.date)}`)
  return out
}

export function ordinal(n?: number) {
  const v = n ?? 0
  const s = ['th', 'st', 'nd', 'rd']
  const m = v % 100
  return v + (s[(m - 20) % 10] || s[m] || s[0])
}

export function emptyCampaign(): Campaign {
  return {
    code: '', name: '', description: '', priority: 50, exclusive: false, startAt: null, endAt: null,
    conditions: { type: 'group', logic: 'AND', children: [{ type: 'rule', field: 'txnType', operator: 'eq', value: 'UPI' }] },
    reward: { type: 'CASHBACK_PERCENT', percent: 5, maxAmount: 50 },
    budget: { totalBudget: 10000, userDailyBudget: 100 },
    nth: { mode: 'NONE' }, schedule: { mode: 'INSTANT' }, expiry: { mode: 'NEVER' }, tags: [],
  }
}
