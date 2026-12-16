import { AutoComplete, Button, Checkbox, InputNumber, Segmented, Select, Space, Tooltip } from 'antd'
import { DeleteOutlined, PlusOutlined, SubnodeOutlined } from '@ant-design/icons'
import type { Condition, FieldSpec, OperatorSpec } from '../lib/types'

interface Props {
  value: Condition
  onChange: (c: Condition) => void
  fields: FieldSpec[]
  operators: OperatorSpec[]
  depth?: number
  onRemove?: () => void
}

const MAX_DEPTH = 4

// Operators that make sense for each kind of field.
const opsByKind: Record<string, string[]> = {
  money: ['eq', 'neq', 'gt', 'gte', 'lt', 'lte', 'between', 'in', 'not_in'],
  number: ['eq', 'neq', 'gt', 'gte', 'lt', 'lte', 'between', 'in', 'not_in'],
  day: ['eq', 'neq', 'in', 'not_in'],
  string: ['eq', 'neq', 'in', 'not_in', 'contains', 'starts_with', 'exists', 'not_exists'],
  any: ['eq', 'neq', 'gt', 'gte', 'lt', 'lte', 'in', 'not_in', 'between', 'contains', 'exists', 'not_exists'],
}

export function fieldSpec(fields: FieldSpec[], name?: string): FieldSpec {
  return fields.find((f) => f.name === name) || { name: name || '', label: name || '', kind: 'any' }
}

function ValueInput({ rule, spec, op, onChange }: { rule: Condition; spec: FieldSpec; op?: OperatorSpec; onChange: (v: unknown) => void }) {
  const numeric = spec.kind === 'money' || spec.kind === 'number'
  const arity = op?.arity || 'single'
  if (arity === 'none') return null
  if (arity === 'range') {
    const [a, b] = Array.isArray(rule.value) ? (rule.value as number[]) : [undefined, undefined]
    return (
      <Space.Compact>
        <InputNumber placeholder="from" value={a} onChange={(v) => onChange([v, b])} prefix={spec.kind === 'money' ? '₹' : undefined} style={{ width: 120 }} />
        <InputNumber placeholder="to" value={b} onChange={(v) => onChange([a, v])} prefix={spec.kind === 'money' ? '₹' : undefined} style={{ width: 120 }} />
      </Space.Compact>
    )
  }
  if (arity === 'list') {
    const vals = Array.isArray(rule.value) ? (rule.value as unknown[]).map(String) : rule.value ? String(rule.value).split(',') : []
    return (
      <Select mode="tags" style={{ minWidth: 240 }} placeholder="type and press Enter" value={vals}
        options={spec.options?.map((o) => ({ value: o, label: o }))}
        onChange={(v: string[]) => onChange(numeric ? v.map(Number) : v)} tokenSeparators={[',']} />
    )
  }
  if (numeric) {
    return <InputNumber style={{ width: 160 }} value={rule.value as number} onChange={(v) => onChange(v)} prefix={spec.kind === 'money' ? '₹' : undefined} />
  }
  return (
    <AutoComplete style={{ width: 200 }} value={rule.value as string} placeholder="value"
      options={spec.options?.map((o) => ({ value: o }))} onChange={(v) => onChange(v)}
      filterOption={(input, o) => String(o?.value).toLowerCase().includes(input.toLowerCase())} />
  )
}

function RuleRow({ value, onChange, fields, operators, onRemove }: Props) {
  const spec = fieldSpec(fields, value.field)
  const allowed = opsByKind[spec.kind] || opsByKind.any
  const ops = operators.filter((o) => allowed.includes(o.name))
  const op = operators.find((o) => o.name === value.operator)
  return (
    <Space wrap align="center" data-testid="rule-row">
      <AutoComplete style={{ width: 220 }} value={value.field} placeholder="field or attribute"
        options={fields.map((f) => ({ value: f.name, label: <span>{f.label} <span className="muted mono">{f.name}</span></span> }))}
        filterOption={(input, o) => String(o?.value).toLowerCase().includes(input.toLowerCase())}
        onChange={(f) => onChange({ ...value, field: f })} />
      <Select style={{ width: 170 }} value={value.operator} options={ops.map((o) => ({ value: o.name, label: o.label }))}
        onChange={(o) => {
          const next = operators.find((x) => x.name === o)
          const prevArity = op?.arity
          onChange({ ...value, operator: o, value: next?.arity === prevArity ? value.value : next?.arity === 'list' || next?.arity === 'range' ? [] : undefined })
        }} />
      <ValueInput rule={value} spec={spec} op={op} onChange={(v) => onChange({ ...value, value: v })} />
      <Tooltip title="Remove rule"><Button type="text" danger icon={<DeleteOutlined />} onClick={onRemove} /></Tooltip>
    </Space>
  )
}

export default function ConditionBuilder({ value, onChange, fields, operators, depth = 0, onRemove }: Props) {
  if (value.type === 'rule') return <RuleRow value={value} onChange={onChange} fields={fields} operators={operators} onRemove={onRemove} />
  const children = value.children ?? []
  const setChild = (i: number, c: Condition) => onChange({ ...value, children: children.map((x, j) => (j === i ? c : x)) })
  const removeChild = (i: number) => onChange({ ...value, children: children.filter((_, j) => j !== i) })
  return (
    <div className="cond-group" data-testid="cond-group">
      <Space style={{ marginBottom: 10 }} wrap>
        {depth === 0 ? <b>Payment qualifies when</b> : <b>Group</b>}
        <Segmented size="small" value={value.logic || 'AND'} onChange={(l) => onChange({ ...value, logic: l as 'AND' | 'OR' })}
          options={[{ label: 'all of these match', value: 'AND' }, { label: 'any of these match', value: 'OR' }]} />
        <Checkbox checked={!!value.negate} onChange={(e) => onChange({ ...value, negate: e.target.checked })}>NOT</Checkbox>
        {depth > 0 && <Button size="small" type="text" danger icon={<DeleteOutlined />} onClick={onRemove}>Remove group</Button>}
      </Space>
      <Space direction="vertical" style={{ width: '100%' }} size={8}>
        {children.length === 0 && <span className="muted">No rules: every payment qualifies.</span>}
        {children.map((c, i) => (
          <ConditionBuilder key={i} value={c} depth={depth + 1} fields={fields} operators={operators}
            onChange={(nc) => setChild(i, nc)} onRemove={() => removeChild(i)} />
        ))}
        <Space>
          <Button size="small" icon={<PlusOutlined />} onClick={() => onChange({ ...value, children: [...children, { type: 'rule', field: 'amount', operator: 'gte', value: 100 }] })}>Add rule</Button>
          {depth < MAX_DEPTH && (
            <Button size="small" icon={<SubnodeOutlined />} onClick={() => onChange({ ...value, children: [...children, { type: 'group', logic: 'OR', children: [{ type: 'rule', field: 'channel', operator: 'eq', value: 'APP' }] }] })}>Add group</Button>
          )}
        </Space>
      </Space>
    </div>
  )
}
