import { useEffect, useMemo, useState } from 'react'
import { useLocation } from 'react-router-dom'
import { Alert, Button, Card, Checkbox, Col, Empty, Radio, Row, Segmented, Select, Space, Statistic, Switch, Table, Tag, Typography, Upload } from 'antd'
import { CloseOutlined, DownloadOutlined, InboxOutlined, PlayCircleOutlined } from '@ant-design/icons'
import { Bar, BarChart, CartesianGrid, Legend, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { api, ApiError } from '../lib/api'
import type { Campaign, Dataset, DryRunReport, DryRunRow } from '../lib/types'
import { count, dateTime, money, outcomeLabel, statusLabel } from '../lib/format'

const TEMPLATE = 'transactionId,userId,amount,txnType,channel,paymentMethod,merchantId,mcc,timestamp,userSegment,tier,city,isNewUser\n' +
  'T1,U1001,499.00,UPI,APP,UPI,M001,5411,2026-12-16 10:30:00,REGULAR,SILVER,Pune,false\n' +
  'T2,U1002,2500,CARD,POS,CREDIT_CARD,M014,5812,2026-12-19 20:15:00,HNI,PLATINUM,Mumbai,false\n'

function download(name: string, text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: 'text/csv' }))
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  URL.revokeObjectURL(url)
}

export function reportToCSV(rep: DryRunReport): string {
  const esc = (s: unknown) => `"${String(s ?? '').replace(/"/g, '""')}"`
  const lines = ['row,transactionId,userId,amount,txnType,timestamp,cashback,points,rewards,decisions']
  for (const r of rep.rows) {
    lines.push([r.index, r.transactionId, r.userId, r.amount, r.txnType ?? '', r.timestamp, r.totalCashback, r.totalPoints,
      r.rewards.map((x) => `${x.campaignCode}: ${x.value.label || x.value.cashback}`).join(' | '),
      r.decisions.map((d) => `${d.campaignCode}=${d.outcome}`).join(' | ')].map(esc).join(','))
  }
  return lines.join('\n')
}

export default function DryRunPage() {
  const location = useLocation()
  const [draft, setDraft] = useState<Campaign | null>((location.state as { draft?: Campaign } | null)?.draft ?? null)
  const [campaigns, setCampaigns] = useState<Campaign[]>([])
  const [selected, setSelected] = useState<number[]>([])
  const [includeActive, setIncludeActive] = useState(!draft)
  const [datasets, setDatasets] = useState<Dataset[]>([])
  const [source, setSource] = useState<'dataset' | 'csv'>('dataset')
  const [dataset, setDataset] = useState('mixed-500')
  const [file, setFile] = useState<File | null>(null)
  const [running, setRunning] = useState(false)
  const [rep, setRep] = useState<DryRunReport | null>(null)
  const [error, setError] = useState('')
  const [onlyRewarded, setOnlyRewarded] = useState(false)

  useEffect(() => {
    api.campaigns().then((l) => setCampaigns(l.filter((c) => c.status !== 'ARCHIVED'))).catch(() => {})
    api.datasets().then(setDatasets).catch(() => {})
  }, [])

  const run = async () => {
    setRunning(true)
    setError('')
    const ids = selected.filter((id) => id !== draft?.id)
    const input = { campaignIds: ids, includeActive, draft: draft ?? undefined }
    try {
      const r = source === 'csv' ? await api.dryRunCSV(file!, input) : await api.dryRun({ ...input, dataset })
      setRep(r)
    } catch (e) {
      setRep(null)
      setError(e instanceof ApiError && e.fields.length ? e.fields.map((f) => `${f.field}: ${f.message}`).join('; ') : (e as Error).message)
    } finally {
      setRunning(false)
    }
  }

  const rows = useMemo(() => (rep ? rep.rows.filter((r) => !onlyRewarded || r.rewards.length > 0) : []), [rep, onlyRewarded])
  const chart = rep?.campaigns.map((c) => ({ name: c.code, Rewarded: c.rewarded, 'Not the Nth': c.nthSkipped, 'Budget used up': c.budgetExhausted, 'No win': c.noWin, Skipped: c.skipped })) ?? []
  const canRun = (includeActive || selected.length > 0 || !!draft) && (source === 'dataset' || !!file)

  return (
    <>
      <h1 className="page-title">Dry run</h1>
      <p className="page-sub">Replay transactions through campaigns before they go live. Nothing is saved and live budgets are not touched; each run starts with fresh budgets and counters.</p>
      <Row gutter={16}>
        <Col xs={24} lg={10}>
          <Card title="1. Campaigns to test">
            {draft && (
              <Alert type="info" style={{ marginBottom: 12 }} showIcon
                message={<>Unsaved version of <b>{draft.name || 'a new campaign'}</b> from the editor</>}
                action={<Button size="small" type="text" icon={<CloseOutlined />} onClick={() => setDraft(null)} />} />
            )}
            <Space direction="vertical" style={{ width: '100%' }}>
              <Checkbox checked={includeActive} onChange={(e) => setIncludeActive(e.target.checked)}>All live campaigns</Checkbox>
              <Select mode="multiple" allowClear style={{ width: '100%' }} placeholder="Add drafts or other campaigns" value={selected} onChange={setSelected}
                optionFilterProp="label" options={campaigns.map((c) => ({ value: c.id!, label: `${c.code} · ${c.name} (${statusLabel(c.status)})` }))} />
            </Space>
          </Card>
          <Card title="2. Transactions" style={{ marginTop: 16 }} extra={<Button type="link" icon={<DownloadOutlined />} onClick={() => download('transactions-template.csv', TEMPLATE)}>CSV template</Button>}>
            <Segmented block value={source} onChange={(v) => setSource(v as 'dataset' | 'csv')} options={[{ label: 'Sample data', value: 'dataset' }, { label: 'Upload CSV', value: 'csv' }]} style={{ marginBottom: 12 }} />
            {source === 'dataset' ? (
              <Radio.Group value={dataset} onChange={(e) => setDataset(e.target.value)} style={{ width: '100%' }}>
                <Space direction="vertical" style={{ width: '100%' }}>
                  {datasets.map((d) => (
                    <Radio key={d.name} value={d.name} style={{ alignItems: 'flex-start' }}>
                      <b>{d.title}</b>
                      <div className="muted" style={{ fontSize: 12 }}>{d.description} <a href={`/api/v1/dry-run/datasets/${d.name}`} onClick={(e) => e.stopPropagation()}>Download</a></div>
                    </Radio>
                  ))}
                </Space>
              </Radio.Group>
            ) : (
              <Upload.Dragger accept=".csv,text/csv" maxCount={1} beforeUpload={(f) => { setFile(f); return false }} onRemove={() => setFile(null)} fileList={file ? [{ uid: '1', name: file.name, status: 'done' }] : []}>
                <p className="ant-upload-drag-icon"><InboxOutlined /></p>
                <p className="ant-upload-text">Drop a CSV here or click to choose</p>
                <p className="ant-upload-hint">Needs userId and amount columns. Up to 50,000 rows. Extra columns become attributes for rules.</p>
              </Upload.Dragger>
            )}
          </Card>
          <Button type="primary" size="large" block icon={<PlayCircleOutlined />} style={{ marginTop: 16 }} loading={running} disabled={!canRun} onClick={run}>Run</Button>
          {error && <Alert type="error" showIcon style={{ marginTop: 16 }} message="The run did not complete" description={error} />}
        </Col>
        <Col xs={24} lg={14}>
          {!rep ? (
            <Card style={{ height: '100%' }}><Empty description="Pick campaigns and transactions, then press Run" style={{ marginTop: 80 }} /></Card>
          ) : (
            <Space direction="vertical" size={16} style={{ width: '100%' }}>
              <Card>
                <Row gutter={[16, 16]}>
                  <Col span={6}><Statistic title="Transactions" value={count(rep.summary.transactions)} /></Col>
                  <Col span={6}><Statistic title="Rewarded" value={count(rep.summary.rewardedTransactions)} suffix={<span className="muted" style={{ fontSize: 14 }}>{rep.summary.transactions ? Math.round((rep.summary.rewardedTransactions / rep.summary.transactions) * 100) : 0}%</span>} /></Col>
                  <Col span={6}><Statistic title="Total cost" value={money(rep.summary.totalCost)} /></Col>
                  <Col span={6}><Statistic title="Users" value={count(rep.summary.uniqueUsers)} /></Col>
                  <Col span={6}><Statistic title="Rewards" value={count(rep.summary.rewards)} /></Col>
                  <Col span={6}><Statistic title="Cashback" value={money(rep.summary.totalCashback)} /></Col>
                  <Col span={6}><Statistic title="Points" value={count(rep.summary.totalPoints)} /></Col>
                  <Col span={6}><Statistic title="Engine time" value={`${rep.summary.durationMs} ms`} /></Col>
                </Row>
                {rep.errors.length > 0 && (
                  <Alert type="warning" showIcon style={{ marginTop: 16 }} message={`${rep.summary.rowsSkipped} rows skipped`}
                    description={<ul style={{ margin: 0, paddingLeft: 18, maxHeight: 120, overflow: 'auto' }}>{rep.errors.slice(0, 50).map((e, i) => <li key={i}>Row {e.row}: {e.message}</li>)}</ul>} />
                )}
              </Card>
              <Card title="By campaign">
                <ResponsiveContainer width="100%" height={Math.max(160, chart.length * 42)}>
                  <BarChart data={chart} layout="vertical" margin={{ left: 40 }}>
                    <CartesianGrid strokeDasharray="3 3" horizontal={false} stroke="#eef0f6" />
                    <XAxis type="number" fontSize={12} />
                    <YAxis type="category" dataKey="name" width={150} fontSize={12} tickLine={false} />
                    <Tooltip />
                    <Legend />
                    <Bar dataKey="Rewarded" stackId="a" fill="#16b6a6" />
                    <Bar dataKey="Not the Nth" stackId="a" fill="#8b5cf6" />
                    <Bar dataKey="Budget used up" stackId="a" fill="#ef4444" />
                    <Bar dataKey="No win" stackId="a" fill="#93c5fd" />
                    <Bar dataKey="Skipped" stackId="a" fill="#f5a524" />
                  </BarChart>
                </ResponsiveContainer>
                <Table size="small" rowKey="campaignId" pagination={false} dataSource={rep.campaigns}
                  columns={[
                    { title: 'Campaign', render: (_, c) => <><b>{c.code}</b>{c.campaignId < 0 && <Tag color="blue" style={{ marginLeft: 6 }}>draft</Tag>}</> },
                    { title: 'Matched rules', dataIndex: 'matched', align: 'right' },
                    { title: 'Rewarded', dataIndex: 'rewarded', align: 'right' },
                    { title: 'Budget used up', dataIndex: 'budgetExhausted', align: 'right' },
                    { title: 'Cost', align: 'right', render: (_, c) => money(c.cost) },
                    { title: 'Points', align: 'right', render: (_, c) => count(c.points) },
                  ]} />
              </Card>
              <Card title="Transactions" extra={<Space><Switch size="small" checked={onlyRewarded} onChange={setOnlyRewarded} /> Only rewarded <Button size="small" icon={<DownloadOutlined />} onClick={() => download('dry-run-results.csv', reportToCSV(rep))}>Export</Button></Space>}>
                {rep.truncated && <Typography.Paragraph type="secondary">Showing the first {count(rep.rows.length)} rows; totals above include every row.</Typography.Paragraph>}
                <Table<DryRunRow> size="small" rowKey="index" dataSource={rows} pagination={{ pageSize: 15, showSizeChanger: false }}
                  expandable={{
                    expandedRowRender: (r) => (
                      <Space wrap>
                        {r.decisions.map((d) => (
                          <Tag key={d.campaignId} color={outcomeLabel[d.outcome]?.color}>{d.campaignCode}: {outcomeLabel[d.outcome]?.text || d.outcome}{d.detail ? ` (${d.detail})` : ''}{d.nthCount ? ` · count ${d.nthCount}` : ''}</Tag>
                        ))}
                      </Space>
                    ),
                  }}
                  columns={[
                    { title: '#', dataIndex: 'index', width: 56 },
                    { title: 'User', dataIndex: 'userId' },
                    { title: 'Type', dataIndex: 'txnType' },
                    { title: 'Amount', align: 'right', render: (_, r) => money(r.amount) },
                    { title: 'When', render: (_, r) => <span className="muted">{dateTime(r.timestamp)}</span> },
                    { title: 'Reward', render: (_, r) => r.rewards.length === 0 ? <span className="muted">None</span> : r.rewards.map((x) => <Tag key={x.campaignId} color="green">{x.campaignCode}: {x.value.label || money(x.value.cashback)}</Tag>) },
                  ]} />
              </Card>
            </Space>
          )}
        </Col>
      </Row>
    </>
  )
}
