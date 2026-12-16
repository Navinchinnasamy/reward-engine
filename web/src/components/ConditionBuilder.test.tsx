import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import ConditionBuilder, { fieldSpec } from './ConditionBuilder'
import type { Condition, FieldSpec, OperatorSpec } from '../lib/types'

const fields: FieldSpec[] = [
  { name: 'amount', label: 'Amount', kind: 'money' },
  { name: 'txnType', label: 'Type', kind: 'string', options: ['UPI', 'CARD'] },
]
const operators: OperatorSpec[] = [
  { name: 'eq', label: 'equals', arity: 'single' }, { name: 'gte', label: 'greater or equal', arity: 'single' },
  { name: 'in', label: 'is one of', arity: 'list' }, { name: 'between', label: 'between', arity: 'range' },
]

describe('ConditionBuilder', () => {
  const tree: Condition = { type: 'group', logic: 'AND', children: [{ type: 'rule', field: 'txnType', operator: 'eq', value: 'UPI' }] }

  it('renders one row per rule', () => {
    render(<ConditionBuilder value={tree} onChange={() => {}} fields={fields} operators={operators} />)
    expect(screen.getAllByTestId('rule-row')).toHaveLength(1)
    expect(screen.getByText('Payment qualifies when')).toBeInTheDocument()
  })

  it('adds a rule and a nested group', () => {
    const onChange = vi.fn()
    render(<ConditionBuilder value={tree} onChange={onChange} fields={fields} operators={operators} />)
    fireEvent.click(screen.getByText('Add rule'))
    expect(onChange.mock.calls[0][0].children).toHaveLength(2)
    fireEvent.click(screen.getByText('Add group'))
    expect(onChange.mock.calls[1][0].children[1].type).toBe('group')
  })

  it('removes a rule', () => {
    const onChange = vi.fn()
    render(<ConditionBuilder value={tree} onChange={onChange} fields={fields} operators={operators} />)
    fireEvent.click(screen.getByLabelText('delete'))
    expect(onChange).toHaveBeenCalledWith({ ...tree, children: [] })
  })

  it('shows the empty state', () => {
    render(<ConditionBuilder value={{ type: 'group', logic: 'AND', children: [] }} onChange={() => {}} fields={fields} operators={operators} />)
    expect(screen.getByText(/every payment qualifies/)).toBeInTheDocument()
  })

  it('treats unknown fields as custom attributes', () => {
    expect(fieldSpec(fields, 'loyaltyScore').kind).toBe('any')
    expect(fieldSpec(fields, 'amount').kind).toBe('money')
  })
})
