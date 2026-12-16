import { describe, expect, it } from 'vitest'
import { count, dayLabel, describeCampaign, describeCondition, describeReward, emptyCampaign, money, ordinal } from './format'

describe('format', () => {
  it('formats rupees the Indian way', () => {
    expect(money(125050.5)).toBe('₹1,25,050.50')
    expect(count(1000000)).toBe('10,00,000')
    expect(money(undefined)).toBe('₹0.00')
  })
  it('labels days and ordinals', () => {
    expect(dayLabel('20261216')).toMatch(/16 Dec/)
    expect([1, 2, 3, 4, 11, 12, 21, 22, 103].map(ordinal)).toEqual(['1st', '2nd', '3rd', '4th', '11th', '12th', '21st', '22nd', '103rd'])
  })
  it('describes nested conditions', () => {
    const c = describeCondition({ type: 'group', logic: 'AND', children: [
      { type: 'rule', field: 'txnType', operator: 'eq', value: 'UPI' },
      { type: 'group', logic: 'OR', children: [{ type: 'rule', field: 'amount', operator: 'between', value: [100, 500] }, { type: 'rule', field: 'city', operator: 'in', value: ['Pune', 'Mumbai', 'Delhi'] }] },
    ] })
    expect(c).toBe('txnType is UPI and (amount is between ₹100.00 and ₹500.00 or city is one of Pune, Mumbai, Delhi)')
  })
  it('treats an empty or missing tree as every transaction', () => {
    expect(describeCondition(undefined)).toBe('every transaction')
    expect(describeCondition({ type: 'group', logic: 'AND', children: [] })).toBe('every transaction')
  })
  it('describes each reward type', () => {
    expect(describeReward({ type: 'CASHBACK_PERCENT', percent: 5, maxAmount: 50 })).toBe('5% cashback, up to ₹50.00')
    expect(describeReward({ type: 'POINTS_PER_AMOUNT', pointsPerUnit: 10, unitAmount: 100 })).toBe('10 points per ₹100.00')
    expect(describeReward({ type: 'VOUCHER', voucherValue: 200, voucherPrefix: 'NY27' })).toBe('₹200.00 voucher (NY27)')
  })
  it('summarises a whole campaign in plain words', () => {
    const c = emptyCampaign()
    c.nth = { mode: 'EVERY_NTH', n: 5, scope: 'MONTHLY' }
    c.schedule = { mode: 'DELAYED', delayDays: 7 }
    c.expiry = { mode: 'DAYS_AFTER', days: 30 }
    const lines = describeCampaign(c)
    expect(lines[0]).toBe('When txnType is UPI')
    expect(lines).toContain('on every 5th qualifying transaction (counted monthly)')
    expect(lines).toContain('within ₹10,000.00 total, ₹100.00 per user a day')
    expect(lines).toContain('released after 7 days')
    expect(lines).toContain('expires 30 days after release')
  })
})
