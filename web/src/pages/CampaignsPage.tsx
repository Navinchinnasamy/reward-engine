import { useCallback, useEffect, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { App, Button, Card, Dropdown, Input, Modal, Segmented, Space, Table, Tag, Tooltip } from 'antd'
import { CopyOutlined, DownOutlined, PlusOutlined } from '@ant-design/icons'
import { api } from '../lib/api'
import type { Campaign } from '../lib/types'
import { dateTime, describeReward, statusColor, statusLabel } from '../lib/format'

// Which actions make sense in which state (the server enforces this too).
export const actionsFor: Record<string, { key: string; label: string; danger?: boolean }[]> = {
  DRAFT: [{ key: 'submit', label: 'Submit for approval' }, { key: 'archive', label: 'Archive', danger: true }],
  PENDING_APPROVAL: [{ key: 'approve', label: 'Approve' }, { key: 'reject', label: 'Send back to draft' }],
  ACTIVE: [{ key: 'pause', label: 'Pause' }, { key: 'end', label: 'End now', danger: true }],
  PAUSED: [{ key: 'resume', label: 'Resume' }, { key: 'end', label: 'End now', danger: true }, { key: 'archive', label: 'Archive', danger: true }],
  ENDED: [{ key: 'archive', label: 'Archive' }],
  ARCHIVED: [],
}

const filters = [
  { label: 'All', value: '' },
  { label: 'Live', value: 'ACTIVE' },
  { label: 'Waiting for approval', value: 'PENDING_APPROVAL' },
  { label: 'Drafts', value: 'DRAFT' },
  { label: 'Paused', value: 'PAUSED' },
  { label: 'Ended', value: 'ENDED,ARCHIVED' },
]

export default function CampaignsPage() {
  const { message, modal } = App.useApp()
  const nav = useNavigate()
  const [params, setParams] = useSearchParams()
  const status = params.get('status') || ''
  const [q, setQ] = useState('')
  const [rows, setRows] = useState<Campaign[]>([])
  const [loading, setLoading] = useState(false)
  const [cloneOf, setCloneOf] = useState<Campaign | null>(null)
  const [cloneCode, setCloneCode] = useState('')

  const load = useCallback(() => {
    setLoading(true)
    api.campaigns(status, q).then(setRows).catch((e) => message.error(e.message)).finally(() => setLoading(false))
  }, [status, q, message])

  useEffect(() => { load() }, [load])

  const run = (c: Campaign, action: string, label: string) => {
    modal.confirm({
      title: `${label}: ${c.name}?`,
      content: action === 'approve' ? 'The campaign goes live for payments straight away.' : action === 'end' ? 'Ending cannot be undone. Rewards already issued stay as they are.' : undefined,
      okText: label,
      onOk: () => api.action(c.id!, action, '', c.version).then(() => { message.success(`${c.code}: ${label.toLowerCase()} done`); load() }).catch((e) => message.error(e.message)),
    })
  }

  return (
    <>
      <Space style={{ justifyContent: 'space-between', width: '100%', alignItems: 'flex-start' }}>
        <div>
          <h1 className="page-title">Campaigns</h1>
          <p className="page-sub">Create, approve and control reward campaigns. A change by one person needs approval by another before it goes live.</p>
        </div>
        <Button type="primary" icon={<PlusOutlined />} onClick={() => nav('/campaigns/new')}>New campaign</Button>
      </Space>
      <Card styles={{ body: { padding: 0 } }}>
        <Space style={{ padding: 16, justifyContent: 'space-between', width: '100%' }} wrap>
          <Segmented options={filters} value={status} onChange={(v) => setParams(v ? { status: String(v) } : {})} />
          <Input.Search placeholder="Search code or name" allowClear onSearch={setQ} style={{ width: 260 }} />
        </Space>
        <Table<Campaign>
          rowKey="id" loading={loading} dataSource={rows} pagination={{ pageSize: 20, hideOnSinglePage: true }}
          columns={[
            { title: 'Campaign', render: (_, c) => <Space direction="vertical" size={0}><Link to={`/campaigns/${c.id}`}><b>{c.name}</b></Link><span className="mono muted">{c.code}</span></Space> },
            { title: 'Reward', render: (_, c) => describeReward(c.reward) },
            { title: 'Status', width: 170, render: (_, c) => <Tag color={statusColor[c.status!]}>{statusLabel(c.status)}</Tag> },
            { title: 'Priority', dataIndex: 'priority', width: 90, align: 'right', sorter: (a, b) => a.priority - b.priority },
            { title: 'Runs', width: 210, render: (_, c) => <span className="muted">{c.startAt ? dateTime(c.startAt) : 'Now'} to {c.endAt ? dateTime(c.endAt) : 'no end'}</span> },
            { title: 'Last change', width: 170, render: (_, c) => <Tooltip title={dateTime(c.updatedAt)}><span>{c.updatedBy}{c.approvedBy ? <span className="muted"> · approved by {c.approvedBy}</span> : null}</span></Tooltip> },
            {
              title: '', width: 150, align: 'right',
              render: (_, c) => (
                <Space>
                  <Tooltip title="Copy into a new draft"><Button size="small" icon={<CopyOutlined />} onClick={() => { setCloneOf(c); setCloneCode(c.code + '-COPY') }} /></Tooltip>
                  {actionsFor[c.status!]?.length > 0 && (
                    <Dropdown menu={{ items: actionsFor[c.status!].map((a) => ({ key: a.key, label: a.label, danger: a.danger })), onClick: ({ key }) => run(c, key, actionsFor[c.status!].find((a) => a.key === key)!.label) }}>
                      <Button size="small">Actions <DownOutlined /></Button>
                    </Dropdown>
                  )}
                </Space>
              ),
            },
          ]}
        />
      </Card>
      <Modal open={!!cloneOf} title={`Copy ${cloneOf?.name}`} okText="Create draft" onCancel={() => setCloneOf(null)}
        onOk={() => api.clone(cloneOf!.id!, cloneCode).then((c) => { setCloneOf(null); nav(`/campaigns/${c.id}`) }).catch((e) => message.error(e.message))}>
        <p>The copy starts as a draft with the code below.</p>
        <Input value={cloneCode} onChange={(e) => setCloneCode(e.target.value.toUpperCase())} />
      </Modal>
    </>
  )
}
