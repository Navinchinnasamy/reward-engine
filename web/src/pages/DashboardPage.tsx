import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Alert, Button, Card, Col, Empty, List, Progress, Row, Skeleton, Space, Statistic, Table, Tag, Typography } from 'antd'
import { CheckCircleOutlined, FireOutlined, GiftOutlined, ReloadOutlined, ThunderboltOutlined, WalletOutlined } from '@ant-design/icons'
import { Area, AreaChart, Bar, BarChart, CartesianGrid, Cell, Legend, Pie, PieChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { api } from '../lib/api'
import type { CampaignCard, Dashboard } from '../lib/types'
import { count, dateTime, dayLabel, money, moneyShort, pct, rewardTypeLabel, statusColor, statusLabel } from '../lib/format'

const PALETTE = ['#5b4bff', '#16b6a6', '#f5a524', '#ef5da8', '#3b82f6', '#8b5cf6', '#10b981']

function Kpi({ title, value, icon, color, suffix }: { title: string; value: string; icon: React.ReactNode; color: string; suffix?: React.ReactNode }) {
  return (
    <Card className="kpi" styles={{ body: { padding: 18 } }}>
      <Space align="start" style={{ justifyContent: 'space-between', width: '100%' }}>
        <Statistic title={title} value={value} valueStyle={{ fontWeight: 650, fontSize: 24 }} />
        <div className="kpi-icon" style={{ background: color + '1a', color }}>{icon}</div>
      </Space>
      {suffix && <div style={{ marginTop: 4 }}>{suffix}</div>}
    </Card>
  )
}

function Meters({ c }: { c: CampaignCard }) {
  if (!c.meters.length) return <span className="muted">No campaign-wide cap</span>
  return (
    <Space direction="vertical" size={2} style={{ width: '100%' }}>
      {c.meters.map((m) => {
        const p = m.limit ? Math.min(100, Math.round((m.used / m.limit) * 100)) : 0
        return (
          <div key={m.label}>
            <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
              <span className="muted">{m.label}</span>
              <span>{moneyShort(m.used)} of {moneyShort(m.limit)}</span>
            </div>
            <Progress percent={p} size="small" showInfo={false} strokeColor={p >= 90 ? '#ef4444' : p >= 70 ? '#f5a524' : '#5b4bff'} />
          </div>
        )
      })}
    </Space>
  )
}

export default function DashboardPage() {
  const [d, setD] = useState<Dashboard | null>(null)
  const [err, setErr] = useState('')
  const [loading, setLoading] = useState(false)

  const load = useCallback(() => {
    setLoading(true)
    api.dashboard().then((x) => { setD(x); setErr('') }).catch((e) => setErr(e.message)).finally(() => setLoading(false))
  }, [])

  useEffect(() => {
    load()
    const t = setInterval(load, 10000)
    return () => clearInterval(t)
  }, [load])

  if (err && !d) return <Alert type="error" showIcon message="Could not load the dashboard" description={err} />
  if (!d) return <Skeleton active paragraph={{ rows: 12 }} />

  const series = d.series.map((p) => ({ ...p, label: dayLabel(p.day) }))
  const byType = d.byType.map((s) => ({ name: rewardTypeLabel[s.key as keyof typeof rewardTypeLabel] || s.key, value: s.cost, count: s.count }))

  return (
    <>
      <Space style={{ justifyContent: 'space-between', width: '100%', alignItems: 'flex-start' }}>
        <div>
          <h1 className="page-title">Dashboard</h1>
          <p className="page-sub">Live view of today's rewards, spend against budgets and the last two weeks. Refreshes every 10 seconds.</p>
        </div>
        <Button icon={<ReloadOutlined />} loading={loading} onClick={load}>Refresh</Button>
      </Space>

      <Row gutter={[16, 16]}>
        <Col xs={24} sm={12} xl={6}><Kpi title="Payments evaluated today" value={count(d.today.evaluations)} icon={<ThunderboltOutlined />} color="#5b4bff" /></Col>
        <Col xs={24} sm={12} xl={6}><Kpi title="Rewards issued today" value={count(d.today.rewards)} icon={<GiftOutlined />} color="#16b6a6" suffix={<span className="muted">Hit rate {pct(d.hitRate)}</span>} /></Col>
        <Col xs={24} sm={12} xl={6}><Kpi title="Reward cost today" value={money(d.today.cost)} icon={<WalletOutlined />} color="#f5a524" suffix={<span className="muted">{money(d.today.cashback)} cashback · {count(d.today.points)} points</span>} /></Col>
        <Col xs={24} sm={12} xl={6}>
          <Kpi title="Live campaigns" value={String(d.activeCampaigns)} icon={<FireOutlined />} color="#ef5da8"
            suffix={d.pendingApproval > 0 ? <Link to="/campaigns?status=PENDING_APPROVAL"><Tag color="gold">{d.pendingApproval} waiting for approval</Tag></Link> : <span className="muted"><CheckCircleOutlined /> Nothing waiting for approval</span>} />
        </Col>
      </Row>

      <Row gutter={[16, 16]} style={{ marginTop: 16 }}>
        <Col xs={24} xl={16}>
          <Card title="Reward cost and volume, last 14 days">
            <ResponsiveContainer width="100%" height={280}>
              <AreaChart data={series} margin={{ left: 8, right: 8, top: 8 }}>
                <defs>
                  <linearGradient id="cost" x1="0" y1="0" x2="0" y2="1"><stop offset="0%" stopColor="#5b4bff" stopOpacity={0.35} /><stop offset="100%" stopColor="#5b4bff" stopOpacity={0} /></linearGradient>
                </defs>
                <CartesianGrid strokeDasharray="3 3" vertical={false} stroke="#eef0f6" />
                <XAxis dataKey="label" tickLine={false} axisLine={false} fontSize={12} />
                <YAxis yAxisId="cost" tickFormatter={(v) => moneyShort(v)} tickLine={false} axisLine={false} fontSize={12} width={70} />
                <YAxis yAxisId="n" orientation="right" tickLine={false} axisLine={false} fontSize={12} />
                <Tooltip formatter={(v: number, n: string) => (n === 'Cost' ? money(v) : count(v))} />
                <Legend />
                <Area yAxisId="cost" type="monotone" dataKey="cost" name="Cost" stroke="#5b4bff" strokeWidth={2} fill="url(#cost)" />
                <Area yAxisId="n" type="monotone" dataKey="rewards" name="Rewards" stroke="#16b6a6" strokeWidth={2} fillOpacity={0} />
              </AreaChart>
            </ResponsiveContainer>
          </Card>
        </Col>
        <Col xs={24} xl={8}>
          <Card title="Cost by reward type">
            {byType.length === 0 ? <Empty description="No rewards yet" style={{ height: 280, paddingTop: 80 }} /> : (
              <ResponsiveContainer width="100%" height={280}>
                <PieChart>
                  <Pie data={byType} dataKey="value" nameKey="name" innerRadius={62} outerRadius={100} paddingAngle={2}>
                    {byType.map((_, i) => <Cell key={i} fill={PALETTE[i % PALETTE.length]} />)}
                  </Pie>
                  <Tooltip formatter={(v: number) => money(v)} />
                  <Legend iconType="circle" />
                </PieChart>
              </ResponsiveContainer>
            )}
          </Card>
        </Col>
      </Row>

      <Row gutter={[16, 16]} style={{ marginTop: 16 }}>
        <Col xs={24} xl={16}>
          <Card title="Campaigns and budgets" extra={<Link to="/campaigns">Manage campaigns</Link>} styles={{ body: { padding: 0 } }}>
            <Table<CampaignCard>
              rowKey="id" dataSource={d.campaigns} pagination={false} size="middle"
              columns={[
                { title: 'Campaign', render: (_, c) => <Space direction="vertical" size={0}><Link to={`/campaigns/${c.id}`}><b>{c.name}</b></Link><span className="mono muted">{c.code}</span></Space> },
                { title: 'Status', width: 140, render: (_, c) => <Tag color={statusColor[c.status]}>{statusLabel(c.status)}</Tag> },
                { title: 'Rewards', width: 90, align: 'right', render: (_, c) => count(c.rewards) },
                { title: 'Spent', width: 120, align: 'right', render: (_, c) => <Space direction="vertical" size={0} style={{ alignItems: 'flex-end' }}><span>{money(c.cost)}</span><span className="muted" style={{ fontSize: 12 }}>{money(c.todayCost)} today</span></Space> },
                { title: 'Budget used', width: 260, render: (_, c) => <Meters c={c} /> },
              ]}
            />
          </Card>
        </Col>
        <Col xs={24} xl={8}>
          <Card title="Latest rewards" extra={<Link to="/rewards">Open ledger</Link>}>
            <List
              dataSource={d.recent} locale={{ emptyText: 'No rewards yet. Try a payment on the Test a payment screen.' }}
              renderItem={(r) => (
                <List.Item>
                  <List.Item.Meta
                    title={<Space><span>{r.userId}</span><Tag>{r.campaignCode}</Tag></Space>}
                    description={<span className="muted">{r.value.label || rewardTypeLabel[r.rewardType]} · {dateTime(r.createdAt)}</span>}
                  />
                  <Typography.Text strong>{r.value.points ? `${count(r.value.points)} pts` : money(r.value.cashback || r.value.cost)}</Typography.Text>
                </List.Item>
              )}
            />
          </Card>
          <Card title="Rewards by status" style={{ marginTop: 16 }}>
            {d.byStatus.length === 0 ? <Empty description="No rewards yet" /> : (
              <ResponsiveContainer width="100%" height={160}>
                <BarChart data={d.byStatus} layout="vertical" margin={{ left: 16 }}>
                  <XAxis type="number" hide />
                  <YAxis type="category" dataKey="key" width={90} tickLine={false} axisLine={false} fontSize={12} />
                  <Tooltip formatter={(v: number) => count(v)} />
                  <Bar dataKey="count" name="Rewards" fill="#5b4bff" radius={[0, 6, 6, 0]} />
                </BarChart>
              </ResponsiveContainer>
            )}
          </Card>
        </Col>
      </Row>
    </>
  )
}
