import { useCallback, useEffect, useState } from 'react'
import { App, Button, Card, Form, Input, Popconfirm, Select, Table, Tag } from 'antd'
import { RollbackOutlined, SearchOutlined } from '@ant-design/icons'
import { api } from '../lib/api'
import type { Reward } from '../lib/types'
import { count, dateTime, money, rewardTypeLabel } from '../lib/format'

const statusColors: Record<string, string> = { PENDING: 'gold', AVAILABLE: 'green', EXPIRED: 'default', REVERSED: 'red' }

export default function RewardsPage() {
  const { message } = App.useApp()
  const [q, setQ] = useState<Record<string, string>>({})
  const [page, setPage] = useState(1)
  const [data, setData] = useState<{ items: Reward[]; total: number }>({ items: [], total: 0 })
  const [loading, setLoading] = useState(false)
  const pageSize = 20

  const load = useCallback(() => {
    setLoading(true)
    api.rewards({ ...q, limit: pageSize, offset: (page - 1) * pageSize }).then(setData).catch((e) => message.error(e.message)).finally(() => setLoading(false))
  }, [q, page, message])

  useEffect(() => { load() }, [load])

  const reverse = (txn: string) =>
    api.reverse(txn, 'refund from dashboard').then((r) => { message.success(`Reversed ${r.reversed} reward(s), ${money(r.releasedBudget)} back in budget`); load() }).catch((e) => message.error(e.message))

  return (
    <>
      <h1 className="page-title">Rewards ledger</h1>
      <p className="page-sub">Every reward issued, with its release and expiry. Reversing a refunded payment claws back its rewards and returns the budget.</p>
      <Card styles={{ body: { padding: 0 } }}>
        <Form layout="inline" style={{ padding: 16, rowGap: 8 }} onFinish={(v) => { setPage(1); setQ(Object.fromEntries(Object.entries(v).filter(([, x]) => x)) as Record<string, string>) }}>
          <Form.Item name="userId"><Input placeholder="User ID" allowClear /></Form.Item>
          <Form.Item name="transactionId"><Input placeholder="Transaction ID" allowClear /></Form.Item>
          <Form.Item name="status"><Select placeholder="Any status" allowClear style={{ width: 150 }} options={Object.keys(statusColors).map((s) => ({ value: s, label: s }))} /></Form.Item>
          <Button type="primary" htmlType="submit" icon={<SearchOutlined />}>Search</Button>
        </Form>
        <Table<Reward> rowKey="id" loading={loading} dataSource={data.items}
          pagination={{ current: page, pageSize, total: data.total, onChange: setPage, showTotal: (t) => `${count(t)} rewards`, showSizeChanger: false }}
          columns={[
            { title: 'When', width: 170, render: (_, r) => <span className="muted">{dateTime(r.createdAt)}</span> },
            { title: 'User', dataIndex: 'userId' },
            { title: 'Transaction', render: (_, r) => <span className="mono">{r.transactionId}</span> },
            { title: 'Campaign', render: (_, r) => <Tag>{r.campaignCode}</Tag> },
            { title: 'Reward', render: (_, r) => <>{r.value.label || rewardTypeLabel[r.rewardType]}{r.value.voucherCode && <div className="mono muted">{r.value.voucherCode}</div>}</> },
            { title: 'Cost', align: 'right', render: (_, r) => money(r.value.cost) },
            { title: 'Status', render: (_, r) => <Tag color={statusColors[r.status]}>{r.status}</Tag> },
            { title: 'Usable', render: (_, r) => <span className="muted" style={{ fontSize: 12 }}>{dateTime(r.availableAt)}{r.expiresAt ? <><br />until {dateTime(r.expiresAt)}</> : null}</span> },
            {
              title: '', width: 110, render: (_, r) => (r.status === 'PENDING' || r.status === 'AVAILABLE') && (
                <Popconfirm title="Reverse every reward of this payment?" description="Use when the payment was refunded or cancelled." okText="Reverse" onConfirm={() => reverse(r.transactionId)}>
                  <Button size="small" danger icon={<RollbackOutlined />}>Reverse</Button>
                </Popconfirm>
              ),
            },
          ]} />
      </Card>
    </>
  )
}
