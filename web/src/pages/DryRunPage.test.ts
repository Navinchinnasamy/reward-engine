import { describe, expect, it } from 'vitest'
import { reportToCSV } from './DryRunPage'
import type { DryRunReport } from '../lib/types'

describe('reportToCSV', () => {
  it('escapes quotes and joins decisions', () => {
    const rep = {
      summary: {} as DryRunReport['summary'], campaigns: [], truncated: false, errors: [],
      rows: [{ index: 1, transactionId: 'T"1', userId: 'U1', amount: 100, txnType: 'UPI', timestamp: '2026-12-16T00:00:00Z', totalCashback: 5, totalPoints: 0,
        rewards: [{ campaignCode: 'UPI5', value: { label: '5% cashback', cashback: 5, points: 0, cost: 5 } }],
        decisions: [{ campaignId: 1, campaignCode: 'UPI5', campaignName: '', outcome: 'REWARDED' }, { campaignId: 2, campaignCode: 'BILL', campaignName: '', outcome: 'CONDITIONS_NOT_MET' }] }],
    } as unknown as DryRunReport
    const csv = reportToCSV(rep).split('\n')
    expect(csv).toHaveLength(2)
    expect(csv[1]).toContain('"T""1"')
    expect(csv[1]).toContain('"UPI5=REWARDED | BILL=CONDITIONS_NOT_MET"')
  })
})
