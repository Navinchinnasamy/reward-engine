import { useEffect, useState } from 'react'
import { Link, Route, Routes, useLocation } from 'react-router-dom'
import { Layout, Menu, Space, Tag, Typography } from 'antd'
import { AppstoreOutlined, DashboardOutlined, ExperimentOutlined, SendOutlined, SettingOutlined, WalletOutlined } from '@ant-design/icons'
import DashboardPage from './pages/DashboardPage'
import CampaignsPage from './pages/CampaignsPage'
import CampaignEditorPage from './pages/CampaignEditorPage'
import DryRunPage from './pages/DryRunPage'
import RewardsPage from './pages/RewardsPage'
import TesterPage from './pages/TesterPage'
import SettingsPage from './pages/SettingsPage'
import { api, loadSettings } from './lib/api'
import type { Meta } from './lib/types'
import { MetaContext } from './lib/meta'

const { Sider, Header, Content } = Layout

const items = [
  { key: '/', icon: <DashboardOutlined />, label: <Link to="/">Dashboard</Link> },
  { key: '/campaigns', icon: <AppstoreOutlined />, label: <Link to="/campaigns">Campaigns</Link> },
  { key: '/dry-run', icon: <ExperimentOutlined />, label: <Link to="/dry-run">Dry run</Link> },
  { key: '/tester', icon: <SendOutlined />, label: <Link to="/tester">Test a payment</Link> },
  { key: '/rewards', icon: <WalletOutlined />, label: <Link to="/rewards">Rewards ledger</Link> },
  { key: '/settings', icon: <SettingOutlined />, label: <Link to="/settings">Settings</Link> },
]

export default function App() {
  const loc = useLocation()
  const [meta, setMeta] = useState<Meta | null>(null)
  const [metaError, setMetaError] = useState('')
  const user = loadSettings().user

  useEffect(() => {
    api.meta().then(setMeta).catch((e) => setMetaError(e.message))
  }, [])

  const selected = items.map((i) => i.key).filter((k) => (k === '/' ? loc.pathname === '/' : loc.pathname.startsWith(k))).pop() || '/'

  return (
    <MetaContext.Provider value={meta}>
      <Layout style={{ minHeight: '100vh' }}>
        <Sider width={228} breakpoint="lg" collapsedWidth={0}>
          <div className="brand">
            <div className="brand-mark">
              <svg width="16" height="16" viewBox="0 0 32 32"><path d="M8 17l5 5 11-12" stroke="white" strokeWidth="4" fill="none" strokeLinecap="round" strokeLinejoin="round" /></svg>
            </div>
            Reward Engine
          </div>
          <Menu theme="dark" mode="inline" selectedKeys={[selected]} items={items} />
        </Sider>
        <Layout>
          <Header style={{ display: 'flex', justifyContent: 'flex-end', alignItems: 'center', borderBottom: '1px solid #eceef5', paddingInline: 24 }}>
            <Space size="middle">
              {meta && (
                <>
                  <Tag color={meta.server.mode === 'full' ? 'green' : 'blue'}>{meta.server.mode === 'full' ? 'Full mode' : 'Lite mode'}</Tag>
                  <Tag>{meta.server.database === 'sqlserver' ? 'MSSQL' : meta.server.database.toUpperCase()}{meta.server.redis ? ' + Redis' : ''}</Tag>
                </>
              )}
              {metaError && <Tag color="red">Server unreachable: {metaError}</Tag>}
              <Typography.Text type="secondary">Signed in as <Link to="/settings"><b>{user}</b></Link></Typography.Text>
            </Space>
          </Header>
          <Content style={{ padding: 24, maxWidth: 1440, width: '100%', margin: '0 auto' }}>
            <Routes>
              <Route path="/" element={<DashboardPage />} />
              <Route path="/campaigns" element={<CampaignsPage />} />
              <Route path="/campaigns/new" element={<CampaignEditorPage />} />
              <Route path="/campaigns/:id" element={<CampaignEditorPage />} />
              <Route path="/dry-run" element={<DryRunPage />} />
              <Route path="/tester" element={<TesterPage />} />
              <Route path="/rewards" element={<RewardsPage />} />
              <Route path="/settings" element={<SettingsPage />} />
            </Routes>
          </Content>
        </Layout>
      </Layout>
    </MetaContext.Provider>
  )
}
