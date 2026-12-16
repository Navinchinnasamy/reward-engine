import { useEffect, useMemo, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { Alert, App, Button, Card, Col, DatePicker, Form, Input, InputNumber, Row, Select, Skeleton, Space, Switch, Tabs, Tag, Timeline, Tooltip } from 'antd'
import { CheckOutlined, ExperimentOutlined, SaveOutlined } from '@ant-design/icons'
import dayjs from 'dayjs'
import ConditionBuilder from '../components/ConditionBuilder'
import RewardForm from '../components/RewardForm'
import { api, ApiError, type FieldError } from '../lib/api'
import { useMeta } from '../lib/meta'
import type { AuditEntry, BudgetConfig, Campaign } from '../lib/types'
import { dateTime, describeCampaign, emptyCampaign, statusColor, statusLabel } from '../lib/format'
import { actionsFor } from './CampaignsPage'

const rupee = { prefix: '₹', min: 0, style: { width: '100%' } }

export default function CampaignEditorPage() {
  const { id } = useParams()
  const isNew = !id
  const nav = useNavigate()
  const meta = useMeta()
  const { message, modal } = App.useApp()
  const [c, setC] = useState<Campaign | null>(isNew ? emptyCampaign() : null)
  const [errors, setErrors] = useState<FieldError[]>([])
  const [saving, setSaving] = useState(false)
  const [audit, setAudit] = useState<AuditEntry[]>([])
  const [loadErr, setLoadErr] = useState('')

  useEffect(() => {
    if (isNew) return
    api.campaign(+id!).then(setC).catch((e) => setLoadErr(e.message))
    api.audit(+id!).then(setAudit).catch(() => {})
  }, [id, isNew])

  const summary = useMemo(() => (c ? describeCampaign(c) : []), [c])
  if (loadErr) return <Alert type="error" showIcon message="Could not open the campaign" description={loadErr} />
  if (!c || !meta) return <Skeleton active paragraph={{ rows: 14 }} />

  const readOnly = c.status === 'ENDED' || c.status === 'ARCHIVED'
  const set = (patch: Partial<Campaign>) => setC({ ...c, ...patch })
  const setBudget = (patch: Partial<BudgetConfig>) => set({ budget: { ...c.budget, ...patch } })
  const err = (field: string) => {
    const e = errors.find((x) => x.field === field || x.field.startsWith(field + '.') || x.field.startsWith(field + '['))
    return e ? { validateStatus: 'error' as const, help: e.message } : {}
  }
  const tabHasError = (...prefixes: string[]) => errors.some((e) => prefixes.some((p) => e.field.startsWith(p)))
  const tabLabel = (text: string, ...prefixes: string[]) => (tabHasError(...prefixes) ? <span style={{ color: '#ef4444' }}>{text} •</span> : text)

  const handle = (e: unknown) => {
    if (e instanceof ApiError && e.fields.length) {
      setErrors(e.fields)
      message.error('Please fix the highlighted fields')
    } else {
      message.error((e as Error).message)
    }
  }

  const save = async () => {
    setSaving(true)
    setErrors([])
    try {
      const saved = isNew ? await api.createCampaign(c) : await api.updateCampaign(c.id!, c)
      message.success(isNew ? 'Draft saved' : saved.status === 'PENDING_APPROVAL' && c.status !== 'PENDING_APPROVAL' ? 'Saved. The live campaign now waits for approval of this change.' : 'Saved')
      if (isNew) nav(`/campaigns/${saved.id}`, { replace: true })
      setC(saved)
      if (saved.id) api.audit(saved.id).then(setAudit)
    } catch (e) {
      handle(e)
    } finally {
      setSaving(false)
    }
  }

  const validate = () => {
    setErrors([])
    api.validateCampaign(c).then(() => message.success('Everything checks out')).catch(handle)
  }

  const act = (action: string, label: string) =>
    modal.confirm({
      title: `${label}?`, okText: label,
      onOk: () => api.action(c.id!, action, '', c.version).then((x) => { setC(x); api.audit(x.id!).then(setAudit); message.success(`${label} done`) }).catch(handle),
    })

  const dateField = (label: string, key: 'startAt' | 'endAt') => (
    <Form.Item label={label} {...err(key)}>
      <DatePicker showTime={{ format: 'HH:mm' }} format="D MMM YYYY HH:mm" style={{ width: '100%' }} value={c[key] ? dayjs(c[key]) : null}
        onChange={(d) => set({ [key]: d ? d.toISOString() : null })} placeholder={key === 'startAt' ? 'Starts when approved' : 'No end date'} />
    </Form.Item>
  )

  const tabs = [
    {
      key: 'basics', label: tabLabel('Basics', 'code', 'name', 'priority', 'startAt', 'endAt', 'description'),
      children: (
        <Form layout="vertical" disabled={readOnly}>
          <Row gutter={16}>
            <Col span={8}><Form.Item label="Code" required extra="Letters, digits, - and _" {...err('code')}><Input value={c.code} onChange={(e) => set({ code: e.target.value.toUpperCase() })} placeholder="UPI-DIWALI-10" /></Form.Item></Col>
            <Col span={16}><Form.Item label="Name" required {...err('name')}><Input value={c.name} onChange={(e) => set({ name: e.target.value })} placeholder="10% Diwali UPI cashback" /></Form.Item></Col>
          </Row>
          <Form.Item label="Description" {...err('description')}><Input.TextArea rows={2} value={c.description} onChange={(e) => set({ description: e.target.value })} /></Form.Item>
          <Row gutter={16}>
            <Col span={8}>{dateField('Starts', 'startAt')}</Col>
            <Col span={8}>{dateField('Ends', 'endAt')}</Col>
            <Col span={8}><Form.Item label="Tags"><Select mode="tags" value={c.tags} onChange={(t) => set({ tags: t })} tokenSeparators={[',']} /></Form.Item></Col>
          </Row>
          <Row gutter={16}>
            <Col span={8}><Form.Item label="Priority" extra="Higher runs first (0 to 1000)" {...err('priority')}><InputNumber min={0} max={1000} style={{ width: '100%' }} value={c.priority} onChange={(v) => set({ priority: v ?? 0 })} /></Form.Item></Col>
            <Col span={16}><Form.Item label="Exclusive" extra="When this campaign rewards a payment, lower-priority campaigns are skipped for it."><Switch checked={!!c.exclusive} onChange={(v) => set({ exclusive: v })} /></Form.Item></Col>
          </Row>
        </Form>
      ),
    },
    {
      key: 'rules', label: tabLabel('Who qualifies', 'conditions'),
      children: (
        <>
          {tabHasError('conditions') && <Alert type="error" showIcon style={{ marginBottom: 12 }} message={errors.filter((e) => e.field.startsWith('conditions')).map((e) => `${e.field}: ${e.message}`).join('; ')} />}
          <fieldset disabled={readOnly} style={{ border: 0, padding: 0, margin: 0 }}>
            <ConditionBuilder value={c.conditions ?? { type: 'group', logic: 'AND', children: [] }} onChange={(cond) => set({ conditions: cond })} fields={meta.fields} operators={meta.operators} />
          </fieldset>
          <p className="muted" style={{ marginTop: 12 }}>Custom attributes such as userSegment, tier or city come from the payment's attributes. Text matches ignore case.</p>
        </>
      ),
    },
    { key: 'reward', label: tabLabel('Reward', 'reward'), children: <fieldset disabled={readOnly} style={{ border: 0, padding: 0, margin: 0 }}><RewardForm value={c.reward} onChange={(r) => set({ reward: r })} err={err} /></fieldset> },
    {
      key: 'budget', label: tabLabel('Budgets and limits', 'budget'),
      children: (
        <Form layout="vertical" disabled={readOnly}>
          <p className="muted">Leave a box empty for no limit. Budgets are reserved atomically, so parallel payments can never overspend.</p>
          <h4>Campaign budget</h4>
          <Row gutter={16}>
            <Col span={8}><Form.Item label="Total" {...err('budget.totalBudget')}><InputNumber {...rupee} value={c.budget.totalBudget} onChange={(v) => setBudget({ totalBudget: v ?? undefined })} /></Form.Item></Col>
            <Col span={8}><Form.Item label="Per month" {...err('budget.monthlyBudget')}><InputNumber {...rupee} value={c.budget.monthlyBudget} onChange={(v) => setBudget({ monthlyBudget: v ?? undefined })} /></Form.Item></Col>
            <Col span={8}><Form.Item label="Per day" {...err('budget.dailyBudget')}><InputNumber {...rupee} value={c.budget.dailyBudget} onChange={(v) => setBudget({ dailyBudget: v ?? undefined })} /></Form.Item></Col>
          </Row>
          <h4>Per user budget</h4>
          <Row gutter={16}>
            <Col span={8}><Form.Item label="Total per user" {...err('budget.userTotalBudget')}><InputNumber {...rupee} value={c.budget.userTotalBudget} onChange={(v) => setBudget({ userTotalBudget: v ?? undefined })} /></Form.Item></Col>
            <Col span={8}><Form.Item label="Per user per month" {...err('budget.userMonthlyBudget')}><InputNumber {...rupee} value={c.budget.userMonthlyBudget} onChange={(v) => setBudget({ userMonthlyBudget: v ?? undefined })} /></Form.Item></Col>
            <Col span={8}><Form.Item label="Per user per day" {...err('budget.userDailyBudget')}><InputNumber {...rupee} value={c.budget.userDailyBudget} onChange={(v) => setBudget({ userDailyBudget: v ?? undefined })} /></Form.Item></Col>
          </Row>
          <h4>Number of rewards</h4>
          <Row gutter={16}>
            <Col span={6}><Form.Item label="In all" {...err('budget.maxRewardsTotal')}><InputNumber min={0} style={{ width: '100%' }} value={c.budget.maxRewardsTotal} onChange={(v) => setBudget({ maxRewardsTotal: v ?? undefined })} /></Form.Item></Col>
            <Col span={6}><Form.Item label="Per user" {...err('budget.maxRewardsPerUser')}><InputNumber min={0} style={{ width: '100%' }} value={c.budget.maxRewardsPerUser} onChange={(v) => setBudget({ maxRewardsPerUser: v ?? undefined })} /></Form.Item></Col>
            <Col span={6}><Form.Item label="Per user per month" {...err('budget.maxRewardsPerUserMonthly')}><InputNumber min={0} style={{ width: '100%' }} value={c.budget.maxRewardsPerUserMonthly} onChange={(v) => setBudget({ maxRewardsPerUserMonthly: v ?? undefined })} /></Form.Item></Col>
            <Col span={6}><Form.Item label="Per user per day" {...err('budget.maxRewardsPerUserDaily')}><InputNumber min={0} style={{ width: '100%' }} value={c.budget.maxRewardsPerUserDaily} onChange={(v) => setBudget({ maxRewardsPerUserDaily: v ?? undefined })} /></Form.Item></Col>
          </Row>
          <Form.Item label="Partial rewards" extra="When the budget left is smaller than the reward, give what is left instead of nothing (cashback only).">
            <Switch checked={!!c.budget.allowPartial} onChange={(v) => setBudget({ allowPartial: v })} />
          </Form.Item>
        </Form>
      ),
    },
    {
      key: 'nth', label: tabLabel('Nth transaction', 'nth'),
      children: (
        <Form layout="vertical" disabled={readOnly}>
          <p className="muted">Count only payments that meet the rules, per user.</p>
          <Row gutter={16}>
            <Col span={10}><Form.Item label="Rule" {...err('nth.mode')}>
              <Select value={c.nth.mode || 'NONE'} onChange={(m) => set({ nth: { ...c.nth, mode: m, n: c.nth.n || 5, scope: c.nth.scope || 'LIFETIME' } })}
                options={[{ value: 'NONE', label: 'Every qualifying payment' }, { value: 'EVERY_NTH', label: 'Every Nth payment (N, 2N, 3N...)' }, { value: 'EXACT_NTH', label: 'Only the Nth payment' }, { value: 'FIRST_N', label: 'Each of the first N payments' }]} />
            </Form.Item></Col>
            {c.nth.mode && c.nth.mode !== 'NONE' && (
              <>
                <Col span={6}><Form.Item label="N" {...err('nth.n')}><InputNumber min={1} max={10000} style={{ width: '100%' }} value={c.nth.n} onChange={(v) => set({ nth: { ...c.nth, n: v ?? 1 } })} /></Form.Item></Col>
                <Col span={8}><Form.Item label="Count" {...err('nth.scope')}>
                  <Select value={c.nth.scope || 'LIFETIME'} onChange={(s) => set({ nth: { ...c.nth, scope: s } })}
                    options={[{ value: 'LIFETIME', label: 'Over the whole campaign' }, { value: 'MONTHLY', label: 'Each calendar month' }, { value: 'DAILY', label: 'Each day' }]} />
                </Form.Item></Col>
              </>
            )}
          </Row>
        </Form>
      ),
    },
    {
      key: 'release', label: tabLabel('Release and expiry', 'schedule', 'expiry'),
      children: (
        <Form layout="vertical" disabled={readOnly}>
          <Row gutter={16}>
            <Col span={12}><Form.Item label="When the user can use the reward" {...err('schedule')}>
              <Select value={c.schedule.mode || 'INSTANT'} onChange={(m) => set({ schedule: { ...c.schedule, mode: m, delayDays: c.schedule.delayDays || 7 } })}
                options={[{ value: 'INSTANT', label: 'Straight away' }, { value: 'DELAYED', label: 'After a number of days (cooling-off)' }, { value: 'FIXED_DATE', label: 'On a fixed date' }, { value: 'END_OF_MONTH', label: 'At the end of the month' }, { value: 'END_OF_CAMPAIGN', label: 'When the campaign ends' }]} />
            </Form.Item></Col>
            <Col span={12}>
              {c.schedule.mode === 'DELAYED' && <Form.Item label="Days" {...err('schedule.delayDays')}><InputNumber min={1} max={365} style={{ width: '100%' }} value={c.schedule.delayDays} onChange={(v) => set({ schedule: { ...c.schedule, delayDays: v ?? 1 } })} /></Form.Item>}
              {c.schedule.mode === 'FIXED_DATE' && <Form.Item label="Release date" {...err('schedule.date')}><DatePicker style={{ width: '100%' }} value={c.schedule.date ? dayjs(c.schedule.date) : null} onChange={(d) => set({ schedule: { ...c.schedule, date: d ? d.startOf('day').toISOString() : null } })} /></Form.Item>}
            </Col>
          </Row>
          <Row gutter={16}>
            <Col span={12}><Form.Item label="Expiry" {...err('expiry')}>
              <Select value={c.expiry.mode || 'NEVER'} onChange={(m) => set({ expiry: { ...c.expiry, mode: m, days: c.expiry.days || 30 } })}
                options={[{ value: 'NEVER', label: 'Never expires' }, { value: 'DAYS_AFTER', label: 'A number of days after release' }, { value: 'FIXED_DATE', label: 'On a fixed date' }, { value: 'END_OF_MONTH', label: 'End of the month it is released' }]} />
            </Form.Item></Col>
            <Col span={12}>
              {c.expiry.mode === 'DAYS_AFTER' && <Form.Item label="Days" {...err('expiry.days')}><InputNumber min={1} max={3650} style={{ width: '100%' }} value={c.expiry.days} onChange={(v) => set({ expiry: { ...c.expiry, days: v ?? 1 } })} /></Form.Item>}
              {c.expiry.mode === 'FIXED_DATE' && <Form.Item label="Expiry date" {...err('expiry.date')}><DatePicker style={{ width: '100%' }} value={c.expiry.date ? dayjs(c.expiry.date) : null} onChange={(d) => set({ expiry: { ...c.expiry, date: d ? d.endOf('day').toISOString() : null } })} /></Form.Item>}
            </Col>
          </Row>
        </Form>
      ),
    },
  ]

  const actions = c.id ? actionsFor[c.status!] ?? [] : []

  return (
    <>
      <Space style={{ justifyContent: 'space-between', width: '100%', alignItems: 'flex-start' }} wrap>
        <div>
          <h1 className="page-title">{isNew ? 'New campaign' : c.name} {c.status && <Tag color={statusColor[c.status]} style={{ verticalAlign: 'middle' }}>{statusLabel(c.status)}</Tag>}</h1>
          <p className="page-sub">{isNew ? 'Saved as a draft. Submit it for approval when it is ready.' : <>Version {c.version} · last changed by {c.updatedBy} on {dateTime(c.updatedAt)}{c.approvedBy ? ` · approved by ${c.approvedBy}` : ''}</>}</p>
        </div>
        <Space wrap>
          <Tooltip title="Try this version on sample data without saving"><Button icon={<ExperimentOutlined />} onClick={() => nav('/dry-run', { state: { draft: c } })}>Dry run</Button></Tooltip>
          <Button icon={<CheckOutlined />} onClick={validate}>Check</Button>
          {!readOnly && <Button type="primary" icon={<SaveOutlined />} loading={saving} onClick={save}>{isNew ? 'Save draft' : 'Save'}</Button>}
          {actions.map((a) => <Button key={a.key} danger={a.danger} onClick={() => act(a.key, a.label)}>{a.label}</Button>)}
        </Space>
      </Space>
      {c.status === 'ACTIVE' && meta.server.approvalRequired && <Alert type="info" showIcon style={{ marginBottom: 16 }} message="This campaign is live. Saving a change takes it out of the live set until someone else approves the change." />}
      {readOnly && <Alert type="warning" showIcon style={{ marginBottom: 16 }} message="Ended and archived campaigns cannot be changed. Use Copy on the campaigns list to start a new one." />}
      {errors.length > 0 && <Alert type="error" showIcon closable onClose={() => setErrors([])} style={{ marginBottom: 16 }} message={`${errors.length} thing${errors.length > 1 ? 's' : ''} to fix`} description={<ul style={{ margin: 0, paddingLeft: 18 }}>{errors.map((e, i) => <li key={i}><span className="mono">{e.field}</span>: {e.message}</li>)}</ul>} />}
      <Row gutter={16}>
        <Col xs={24} xl={16}>
          <Card><Tabs items={tabs} /></Card>
        </Col>
        <Col xs={24} xl={8}>
          <Card title="In plain words" style={{ position: 'sticky', top: 16 }}>
            <ul className="summary-list">{summary.map((s, i) => <li key={i}>{s}</li>)}</ul>
            <p className="muted" style={{ marginBottom: 0, marginTop: 8 }}>Priority {c.priority}{c.exclusive ? ', exclusive' : ''}. Runs {c.startAt ? `from ${dateTime(c.startAt)}` : 'from approval'}{c.endAt ? ` to ${dateTime(c.endAt)}` : ' with no end date'}.</p>
          </Card>
          {audit.length > 0 && (
            <Card title="History" style={{ marginTop: 16 }}>
              <Timeline items={audit.map((a) => ({ color: a.action === 'APPROVE' ? 'green' : a.action === 'REJECT' ? 'red' : 'blue', children: <><b>{statusLabel(a.action)}</b> by {a.actor}<div className="muted" style={{ fontSize: 12 }}>{dateTime(a.createdAt)}{a.note ? ` · ${a.note}` : ''}</div></> }))} />
            </Card>
          )}
        </Col>
      </Row>
    </>
  )
}
