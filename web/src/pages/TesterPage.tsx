import { useState } from 'react'
import { Alert, App, Button, Card, Col, DatePicker, Descriptions, Form, Input, InputNumber, Row, Select, Space, Table, Tag, Typography } from 'antd'
import { SendOutlined, ThunderboltOutlined } from '@ant-design/icons'
import dayjs, { type Dayjs } from 'dayjs'
import { api } from '../lib/api'
import { useMeta } from '../lib/meta'
import type { EvaluationResult } from '../lib/types'
import { count, dateTime, money, outcomeLabel } from '../lib/format'

interface FormValues {
  transactionId: string; userId: string; amount: number; txnType: string; channel?: string; paymentMethod?: string; mcc?: string; merchantId?: string
  timestamp?: Dayjs; userSegment?: string; tier?: string; city?: string; isNewUser?: string
}

const newId = () => 'TXN-' + Date.now().toString(36).toUpperCase()

export default function TesterPage() {
  const meta = useMeta()
  const { message } = App.useApp()
  const [form] = Form.useForm<FormValues>()
  const [res, setRes] = useState<EvaluationResult | null>(null)
  const [busy, setBusy] = useState(false)
  const [request, setRequest] = useState<object | null>(null)
  const opts = (name: string) => meta?.fields.find((f) => f.name === name)?.options?.map((o) => ({ value: o, label: o })) ?? []

  const submit = async (v: FormValues) => {
    const attributes: Record<string, unknown> = {}
    if (v.userSegment) attributes.userSegment = v.userSegment
    if (v.tier) attributes.tier = v.tier
    if (v.city) attributes.city = v.city
    if (v.isNewUser) attributes.isNewUser = v.isNewUser === 'true'
    const txn = {
      transactionId: v.transactionId, userId: v.userId, amount: v.amount, txnType: v.txnType, channel: v.channel, paymentMethod: v.paymentMethod,
      mcc: v.mcc, merchantId: v.merchantId, timestamp: v.timestamp ? v.timestamp.toISOString() : undefined, attributes,
    }
    setRequest(txn)
    setBusy(true)
    try {
      setRes(await api.evaluate(txn))
    } catch (e) {
      message.error((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <h1 className="page-title">Test a payment</h1>
      <p className="page-sub">Sends a real evaluation, exactly as a payment system would. Rewards are saved and budgets are spent. Use the same transaction ID twice to see idempotency.</p>
      <Row gutter={16}>
        <Col xs={24} lg={10}>
          <Card>
            <Form form={form} layout="vertical" onFinish={submit}
              initialValues={{ transactionId: newId(), userId: 'U1001', amount: 499, txnType: 'UPI', channel: 'APP', paymentMethod: 'UPI', userSegment: 'REGULAR', tier: 'SILVER', isNewUser: 'false' }}>
              <Row gutter={12}>
                <Col span={14}><Form.Item label="Transaction ID" name="transactionId" rules={[{ required: true }]}><Input suffix={<a onClick={() => form.setFieldValue('transactionId', newId())}>new</a>} /></Form.Item></Col>
                <Col span={10}><Form.Item label="User ID" name="userId" rules={[{ required: true }]}><Input /></Form.Item></Col>
              </Row>
              <Row gutter={12}>
                <Col span={12}><Form.Item label="Amount" name="amount" rules={[{ required: true }]}><InputNumber prefix="₹" min={0.01} style={{ width: '100%' }} /></Form.Item></Col>
                <Col span={12}><Form.Item label="Type" name="txnType"><Select options={opts('txnType')} /></Form.Item></Col>
              </Row>
              <Row gutter={12}>
                <Col span={8}><Form.Item label="Channel" name="channel"><Select allowClear options={opts('channel')} /></Form.Item></Col>
                <Col span={8}><Form.Item label="Method" name="paymentMethod"><Select allowClear options={opts('paymentMethod')} /></Form.Item></Col>
                <Col span={8}><Form.Item label="MCC" name="mcc"><Select allowClear options={opts('mcc')} /></Form.Item></Col>
              </Row>
              <Form.Item label="Time (blank = now)" name="timestamp"><DatePicker showTime style={{ width: '100%' }} disabledDate={(d) => d.isAfter(dayjs().add(1, 'day'))} /></Form.Item>
              <Typography.Text strong>Customer attributes</Typography.Text>
              <Row gutter={12} style={{ marginTop: 8 }}>
                <Col span={6}><Form.Item label="Segment" name="userSegment"><Select allowClear options={opts('userSegment')} /></Form.Item></Col>
                <Col span={6}><Form.Item label="Tier" name="tier"><Select allowClear options={opts('tier')} /></Form.Item></Col>
                <Col span={6}><Form.Item label="City" name="city"><Input /></Form.Item></Col>
                <Col span={6}><Form.Item label="New user" name="isNewUser"><Select options={[{ value: 'true', label: 'Yes' }, { value: 'false', label: 'No' }]} /></Form.Item></Col>
              </Row>
              <Space>
                <Button type="primary" htmlType="submit" icon={<SendOutlined />} loading={busy}>Evaluate</Button>
                <Button icon={<ThunderboltOutlined />} onClick={() => { form.setFieldValue('transactionId', newId()); form.submit() }}>New ID and evaluate</Button>
              </Space>
            </Form>
          </Card>
        </Col>
        <Col xs={24} lg={14}>
          {res ? (
            <Card title={<Space>Result {res.duplicate && <Tag color="purple">Replay: stored result returned, nothing spent</Tag>}</Space>}>
              {res.rewards.length === 0 ? <Alert type="info" showIcon message="No reward for this payment" description="The decisions below say why for each campaign." style={{ marginBottom: 16 }} /> : (
                <Alert type="success" showIcon style={{ marginBottom: 16 }}
                  message={<>Rewarded: <b>{money(res.totalCashback)}</b> cashback{res.totalPoints ? <> and <b>{count(res.totalPoints)}</b> points</> : null}</>} />
              )}
              {res.rewards.map((r) => (
                <Descriptions key={r.campaignId} size="small" bordered column={2} style={{ marginBottom: 12 }} title={r.campaignName}>
                  <Descriptions.Item label="Reward">{r.value.label}</Descriptions.Item>
                  <Descriptions.Item label="Cost">{money(r.value.cost)}{r.partial ? <Tag color="orange" style={{ marginLeft: 6 }}>partial</Tag> : null}</Descriptions.Item>
                  <Descriptions.Item label="Status"><Tag color={r.status === 'AVAILABLE' ? 'green' : 'gold'}>{r.status}</Tag></Descriptions.Item>
                  <Descriptions.Item label="Usable from">{dateTime(r.availableAt)}</Descriptions.Item>
                  {r.value.voucherCode && <Descriptions.Item label="Voucher" span={2}><span className="mono">{r.value.voucherCode}</span></Descriptions.Item>}
                  {r.expiresAt && <Descriptions.Item label="Expires" span={2}>{dateTime(r.expiresAt)}</Descriptions.Item>}
                </Descriptions>
              ))}
              <Table size="small" rowKey="campaignId" pagination={false} dataSource={res.decisions}
                columns={[
                  { title: 'Campaign', render: (_, d) => <><b>{d.campaignCode}</b><div className="muted" style={{ fontSize: 12 }}>{d.campaignName}</div></> },
                  { title: 'Decision', render: (_, d) => <Tag color={outcomeLabel[d.outcome]?.color}>{outcomeLabel[d.outcome]?.text || d.outcome}</Tag> },
                  { title: 'Detail', render: (_, d) => <span className="muted">{d.detail}{d.nthCount ? ` (count ${d.nthCount})` : ''}</span> },
                ]} />
              <details style={{ marginTop: 12 }}><summary className="muted">Request and response JSON</summary>
                <pre className="mono" style={{ background: '#f7f8fc', padding: 12, borderRadius: 8, overflow: 'auto', maxHeight: 300 }}>{JSON.stringify({ request, response: res }, null, 2)}</pre>
              </details>
            </Card>
          ) : (
            <Card><Typography.Paragraph type="secondary" style={{ margin: 40, textAlign: 'center' }}>The decision for each campaign appears here.</Typography.Paragraph></Card>
          )}
        </Col>
      </Row>
    </>
  )
}
