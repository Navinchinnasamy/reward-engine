import React from 'react'
import ReactDOM from 'react-dom/client'
import { BrowserRouter } from 'react-router-dom'
import { App as AntApp, ConfigProvider } from 'antd'
import enGB from 'antd/locale/en_GB'
import App from './App'
import './styles.css'

ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <ConfigProvider
      locale={enGB}
      theme={{
        token: { colorPrimary: '#5b4bff', borderRadius: 10, fontFamily: "Inter, -apple-system, 'Segoe UI', Roboto, sans-serif", colorBgLayout: '#f5f6fb' },
        components: { Layout: { siderBg: '#14123a', headerBg: '#ffffff' }, Menu: { darkItemBg: '#14123a', darkItemSelectedBg: '#5b4bff' }, Card: { headerFontSize: 15 } },
      }}
    >
      <AntApp>
        <BrowserRouter>
          <App />
        </BrowserRouter>
      </AntApp>
    </ConfigProvider>
  </React.StrictMode>,
)
