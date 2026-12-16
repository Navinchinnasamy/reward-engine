import { useState } from 'react'
import { App, Button, Card, Col, Descriptions, Form, Input, Row, Tag } from 'antd'
import { loadSettings, saveSettings } from '../lib/api'
import { useMeta } from '../lib/meta'

export default function SettingsPage() {
  const meta = useMeta()
  const { message } = App.useApp()
  const [s, setS] = useState(loadSettings())
  return (
    <>
      <h1 className="page-title">Settings</h1>
      <p className="page-sub">Who you are acting as, and how this server is set up.</p>
      <Row gutter={16}>
        <Col xs={24} lg={12}>
          <Card title="You">
            <Form layout="vertical" onFinish={() => { saveSettings(s); message.success('Saved. Reloading...'); setTimeout(() => window.location.reload(), 500) }}>
              <Form.Item label="Your name" extra="Recorded in the history of every change. To show maker-checker, save a change as one name and approve it as another.">
                <Input value={s.user} onChange={(e) => setS({ ...s, user: e.target.value })} />
              </Form.Item>
              <Form.Item label="Admin API key" extra={meta?.server.securityEnabled ? 'Required on this server.' : 'Not required on this server.'}>
                <Input.Password value={s.apiKey} onChange={(e) => setS({ ...s, apiKey: e.target.value })} autoComplete="off" />
              </Form.Item>
              <Button type="primary" htmlType="submit">Save</Button>
            </Form>
          </Card>
        </Col>
        <Col xs={24} lg={12}>
          <Card title="Server">
            {meta && (
              <Descriptions column={1} size="small" bordered>
                <Descriptions.Item label="Version">{meta.server.version}</Descriptions.Item>
                <Descriptions.Item label="Mode">{meta.server.mode === 'full' ? 'Full (shared database and Redis, ready for several servers)' : 'Lite (single file database, one server, for trials)'}</Descriptions.Item>
                <Descriptions.Item label="Database">{meta.server.database === 'sqlserver' ? 'Microsoft SQL Server' : meta.server.database === 'mysql' ? 'MySQL' : 'SQLite file'}</Descriptions.Item>
                <Descriptions.Item label="Redis">{meta.server.redis ? <Tag color="green">Connected</Tag> : <Tag>Not used</Tag>}</Descriptions.Item>
                <Descriptions.Item label="Maker-checker">{meta.server.approvalRequired ? <Tag color="green">On</Tag> : <Tag color="orange">Off</Tag>}</Descriptions.Item>
                <Descriptions.Item label="API keys">{meta.server.securityEnabled ? <Tag color="green">Required</Tag> : <Tag color="orange">Off</Tag>}</Descriptions.Item>
                <Descriptions.Item label="Time zone for budgets">{meta.server.timezone}</Descriptions.Item>
                <Descriptions.Item label="API reference"><a href="/api/openapi.yaml" target="_blank">OpenAPI spec</a></Descriptions.Item>
              </Descriptions>
            )}
          </Card>
        </Col>
      </Row>
    </>
  )
}
