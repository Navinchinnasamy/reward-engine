// Renders every screen against a running server. Skipped unless SMOKE_URL is
// set, e.g. SMOKE_URL=http://localhost:8080 npx vitest run src/smoke.test.tsx
import { describe, expect, it } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { App as AntApp } from 'antd'
import App from './App'

const base = process.env.SMOKE_URL
const realFetch = globalThis.fetch

describe.skipIf(!base)('smoke against a live server', () => {
  globalThis.fetch = ((input: RequestInfo | URL, init?: RequestInit) => realFetch(base + String(input), init)) as typeof fetch

  const pages: [string, RegExp][] = [
    ['/', /Campaigns and budgets/],
    ['/campaigns', /New campaign/],
    ['/campaigns/1', /In plain words/],
    ['/campaigns/new', /Save draft/],
    ['/dry-run', /Mixed traffic, 500 transactions/],
    ['/tester', /Test a payment/],
    ['/rewards', /Rewards ledger/],
    ['/settings', /Maker-checker/],
  ]
  for (const [path, text] of pages) {
    it(`renders ${path}`, async () => {
      const errors: unknown[] = []
      const orig = console.error
      console.error = (...a: unknown[]) => { const m = String(a[0]); if (!m.includes('Warning') && !m.includes('Not implemented')) errors.push(m.slice(0, 300)) }
      render(<AntApp><MemoryRouter initialEntries={[path]}><App /></MemoryRouter></AntApp>)
      await waitFor(() => expect(screen.getAllByText(text).length).toBeGreaterThan(0), { timeout: 8000 })
      console.error = orig
      expect(errors).toEqual([])
    })
  }
})
