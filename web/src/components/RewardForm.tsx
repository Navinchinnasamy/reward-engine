import { Button, Col, Form, Input, InputNumber, Row, Select, Space } from 'antd'
import { DeleteOutlined, PlusOutlined } from '@ant-design/icons'
import type { RewardConfig, RewardType, ScratchOption, Tier } from '../lib/types'
import { rewardTypeLabel } from '../lib/format'

interface Props {
  value: RewardConfig
  onChange: (r: RewardConfig) => void
  err: (field: string) => { validateStatus?: 'error'; help?: string }
}

const rupee = { prefix: '₹', min: 0, style: { width: '100%' } }

const typeHelp: Record<RewardType, string> = {
  CASHBACK_FIXED: 'The same amount on every qualifying payment.',
  CASHBACK_PERCENT: 'A share of the payment amount, with an optional cap.',
  CASHBACK_TIERED: 'Bigger payments earn a higher rate. Tiers must not overlap.',
  POINTS_FIXED: 'A fixed number of loyalty points.',
  POINTS_PER_AMOUNT: 'Points for every block of spend, for example 10 points per ₹100.',
  SCRATCH_CARD: 'A random outcome picked by weight, including "better luck next time".',
  VOUCHER: 'A unique voucher code worth a set amount.',
}

export default function RewardForm({ value, onChange, err }: Props) {
  const set = (patch: Partial<RewardConfig>) => onChange({ ...value, ...patch })
  const tiers = value.tiers ?? []
  const options = value.options ?? []
  const setTier = (i: number, p: Partial<Tier>) => set({ tiers: tiers.map((t, j) => (j === i ? { ...t, ...p } : t)) })
  const setOpt = (i: number, p: Partial<ScratchOption>) => set({ options: options.map((o, j) => (j === i ? { ...o, ...p } : o)) })
  const totalWeight = options.reduce((s, o) => s + (o.weight || 0), 0)

  return (
    <Form layout="vertical">
      <Form.Item label="Reward type" extra={typeHelp[value.type]} {...err('reward.type')}>
        <Select value={value.type} onChange={(t: RewardType) => onChange(defaultsFor(t))}
          options={(Object.keys(rewardTypeLabel) as RewardType[]).map((t) => ({ value: t, label: rewardTypeLabel[t] }))} />
      </Form.Item>

      {value.type === 'CASHBACK_FIXED' && (
        <Form.Item label="Cashback amount" {...err('reward.fixedAmount')}><InputNumber {...rupee} value={value.fixedAmount} onChange={(v) => set({ fixedAmount: v ?? undefined })} /></Form.Item>
      )}

      {value.type === 'CASHBACK_PERCENT' && (
        <Row gutter={16}>
          <Col span={12}><Form.Item label="Percent of payment" {...err('reward.percent')}><InputNumber min={0} max={100} step={0.5} suffix="%" style={{ width: '100%' }} value={value.percent} onChange={(v) => set({ percent: v ?? undefined })} /></Form.Item></Col>
          <Col span={12}><Form.Item label="Cap per payment (optional)" {...err('reward.maxAmount')}><InputNumber {...rupee} value={value.maxAmount} onChange={(v) => set({ maxAmount: v ?? undefined })} /></Form.Item></Col>
        </Row>
      )}

      {value.type === 'CASHBACK_TIERED' && (
        <>
          <Form.Item label="Tiers" {...err('reward.tiers')}>
            <Space direction="vertical" style={{ width: '100%' }}>
              {tiers.map((t, i) => (
                <Space key={i} wrap>
                  <InputNumber prefix="₹" placeholder="from" value={t.minAmount} onChange={(v) => setTier(i, { minAmount: v ?? 0 })} />
                  <InputNumber prefix="₹" placeholder="to (blank = no top)" value={t.maxAmount} onChange={(v) => setTier(i, { maxAmount: v ?? undefined })} style={{ width: 170 }} />
                  <InputNumber suffix="%" placeholder="percent" value={t.percent} onChange={(v) => setTier(i, { percent: v ?? undefined, fixed: undefined })} />
                  <span className="muted">or</span>
                  <InputNumber prefix="₹" placeholder="fixed" value={t.fixed} onChange={(v) => setTier(i, { fixed: v ?? undefined, percent: undefined })} />
                  <Button type="text" danger icon={<DeleteOutlined />} onClick={() => set({ tiers: tiers.filter((_, j) => j !== i) })} />
                </Space>
              ))}
              <Button size="small" icon={<PlusOutlined />} onClick={() => set({ tiers: [...tiers, { minAmount: (tiers.at(-1)?.maxAmount ?? 0) + 1, percent: 1 }] })}>Add tier</Button>
            </Space>
          </Form.Item>
          <Form.Item label="Cap per payment (optional)" {...err('reward.maxAmount')}><InputNumber {...rupee} value={value.maxAmount} onChange={(v) => set({ maxAmount: v ?? undefined })} /></Form.Item>
        </>
      )}

      {value.type === 'POINTS_FIXED' && (
        <Row gutter={16}>
          <Col span={12}><Form.Item label="Points" {...err('reward.points')}><InputNumber min={0} style={{ width: '100%' }} value={value.points} onChange={(v) => set({ points: v ?? undefined })} /></Form.Item></Col>
          <Col span={12}><Form.Item label="Cost of one point (for budgets)" extra="Default ₹0.25" {...err('reward.pointValue')}><InputNumber {...rupee} step={0.05} value={value.pointValue} onChange={(v) => set({ pointValue: v ?? undefined })} /></Form.Item></Col>
        </Row>
      )}

      {value.type === 'POINTS_PER_AMOUNT' && (
        <Row gutter={16}>
          <Col span={6}><Form.Item label="Points" {...err('reward.pointsPerUnit')}><InputNumber min={0} style={{ width: '100%' }} value={value.pointsPerUnit} onChange={(v) => set({ pointsPerUnit: v ?? undefined })} /></Form.Item></Col>
          <Col span={6}><Form.Item label="for every" {...err('reward.unitAmount')}><InputNumber {...rupee} value={value.unitAmount} onChange={(v) => set({ unitAmount: v ?? undefined })} /></Form.Item></Col>
          <Col span={6}><Form.Item label="Max points (optional)" {...err('reward.maxPoints')}><InputNumber min={0} style={{ width: '100%' }} value={value.maxPoints} onChange={(v) => set({ maxPoints: v ?? undefined })} /></Form.Item></Col>
          <Col span={6}><Form.Item label="Cost of one point" extra="Default ₹0.25" {...err('reward.pointValue')}><InputNumber {...rupee} step={0.05} value={value.pointValue} onChange={(v) => set({ pointValue: v ?? undefined })} /></Form.Item></Col>
        </Row>
      )}

      {value.type === 'SCRATCH_CARD' && (
        <Form.Item label="Outcomes" extra={`Chances are weight divided by total weight (${totalWeight}).`} {...err('reward.options')}>
          <Space direction="vertical" style={{ width: '100%' }}>
            {options.map((o, i) => (
              <Space key={i} wrap>
                <Input placeholder="label shown to the user" value={o.label} onChange={(e) => setOpt(i, { label: e.target.value })} style={{ width: 220 }} />
                <InputNumber prefix="₹" placeholder="cashback" value={o.amount} onChange={(v) => setOpt(i, { amount: v ?? undefined })} />
                <InputNumber placeholder="points" value={o.points} onChange={(v) => setOpt(i, { points: v ?? undefined })} />
                <InputNumber placeholder="weight" min={0} value={o.weight} onChange={(v) => setOpt(i, { weight: v ?? 0 })} addonAfter={totalWeight ? `${Math.round(((o.weight || 0) / totalWeight) * 100)}%` : '0%'} style={{ width: 150 }} />
                <Button type="text" danger icon={<DeleteOutlined />} onClick={() => set({ options: options.filter((_, j) => j !== i) })} />
              </Space>
            ))}
            <Button size="small" icon={<PlusOutlined />} onClick={() => set({ options: [...options, { label: '', amount: 10, weight: 10 }] })}>Add outcome</Button>
          </Space>
        </Form.Item>
      )}

      {value.type === 'VOUCHER' && (
        <Row gutter={16}>
          <Col span={12}><Form.Item label="Code prefix" extra="Codes look like PREFIX-7KQ2MZ9WXP" {...err('reward.voucherPrefix')}><Input value={value.voucherPrefix} onChange={(e) => set({ voucherPrefix: e.target.value.toUpperCase() })} /></Form.Item></Col>
          <Col span={12}><Form.Item label="Voucher value" {...err('reward.voucherValue')}><InputNumber {...rupee} value={value.voucherValue} onChange={(v) => set({ voucherValue: v ?? undefined })} /></Form.Item></Col>
        </Row>
      )}
    </Form>
  )
}

export function defaultsFor(t: RewardType): RewardConfig {
  switch (t) {
    case 'CASHBACK_FIXED': return { type: t, fixedAmount: 25 }
    case 'CASHBACK_PERCENT': return { type: t, percent: 5, maxAmount: 50 }
    case 'CASHBACK_TIERED': return { type: t, tiers: [{ minAmount: 500, maxAmount: 1999, percent: 1 }, { minAmount: 2000, percent: 2 }], maxAmount: 200 }
    case 'POINTS_FIXED': return { type: t, points: 100 }
    case 'POINTS_PER_AMOUNT': return { type: t, pointsPerUnit: 10, unitAmount: 100, maxPoints: 500 }
    case 'SCRATCH_CARD': return { type: t, options: [{ label: 'Better luck next time', weight: 50 }, { label: '₹10 cashback', amount: 10, weight: 40 }, { label: '₹100 cashback', amount: 100, weight: 10 }] }
    case 'VOUCHER': return { type: t, voucherPrefix: 'GIFT', voucherValue: 100 }
  }
}
