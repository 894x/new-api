/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { Check, GitBranch } from '@/components/icons'
import { Badge } from '@/components/ui/badge'
import { TableCell, TableRow } from '@/components/ui/table'
import { formatNumber } from '@/lib/format'

import {
  capabilityLabel,
  isMediaCapabilityPath,
  parseParameterCapabilityConfigStrict,
} from '../lib/parameter-capabilities'
import type { ParameterPolicyScope } from '../types'
import { OperationBadge } from './dialogs/param-override-editor-dialog'
import { CapabilitySummary } from './dialogs/parameter-capability-editor-dialog'
import {
  ParameterTable,
  type ParameterField,
  type ParameterSelection,
} from './dialogs/parameter-editor'
import {
  headerMode,
  useHeaderModes,
  ACTION_OPTIONS,
  type InspectParameter,
} from './parameter-view'

type Row = { selection: ParameterSelection; cells: ReactNode[] }

function isRecord(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === 'object' && !Array.isArray(value)
}

export function ParameterOverview(props: {
  name: ParameterField
  policyScope?: ParameterPolicyScope
  defaultLabel?: string
  value: string
  label: string
  onInspect: InspectParameter
  disabled?: boolean
  children: ReactNode
}) {
  const { t } = useTranslation()
  const modes = useHeaderModes()
  let columns: [string, string][]
  const rows: Row[] = []
  if (props.name === 'parameter_capabilities') {
    const parsed = parseParameterCapabilityConfigStrict(
      props.value,
      props.policyScope
    )
    if (!parsed.success) return props.children
    const scopes = [
      {
        label: props.defaultLabel ?? t('Model default'),
        parameters: parsed.config.defaults ?? {},
      },
      ...(parsed.config.rules ?? []).map((rule) => ({
        label: rule.selector.value,
        parameters: rule.parameters,
      })),
    ]
    columns = [
      [t('Parameter'), 'w-[27%]'],
      [t('Support status'), 'w-[15%]'],
      [t('Constraints'), ''],
    ]
    const showSelection = !props.policyScope || props.policyScope === 'channel'
    if (!props.policyScope) columns.push([t('On violation'), 'w-[19%]'])
    if (showSelection) columns.push([t('Selection'), 'w-[10%]'])
    if (scopes.length > 1) columns.splice(1, 0, [t('Scope'), 'w-[14%]'])
    for (const [i, scope] of scopes.entries()) {
      for (const [path, capability] of Object.entries(scope.parameters)) {
        const action = ACTION_OPTIONS.find(
          (option) => option.value === (capability.on_violation ?? 'reject')
        )
        let support: ReactNode = (
          <span className='text-muted-foreground'>{t('Inherit')}</span>
        )
        if (capability.supported !== undefined) {
          support = (
            <Badge
              variant='outline'
              className={
                capability.supported
                  ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                  : 'bg-rose-500/10 text-rose-700 dark:text-rose-300'
              }
            >
              {capability.supported ? t('Supported') : t('Unsupported')}
            </Badge>
          )
        }
        const cells: ReactNode[] = [
          <code key='path' title={path}>
            {capabilityLabel(path, t)}
          </code>,
          support,
          <CapabilitySummary
            key='limits'
            capability={capability}
            constraintsOnly
          />,
        ]
        if (!props.policyScope) cells.push(action ? t(action.label) : '—')
        if (showSelection) {
          cells.push(
            capability.participate_in_selection ||
              (props.policyScope === 'channel' &&
                isMediaCapabilityPath(path) &&
                capability.supported !== undefined) ? (
              <Check
                key='selection'
                className='text-primary size-4'
                aria-label={t('Enabled')}
              />
            ) : (
              '—'
            )
          )
        }
        if (scopes.length > 1) cells.splice(1, 0, scope.label)
        rows.push({
          selection: { path, ruleIndex: i ? i - 1 : undefined },
          cells,
        })
      }
    }
  } else {
    let parsed: unknown
    try {
      parsed = JSON.parse(props.value.trim() || '{}')
    } catch {
      return props.children
    }
    if (!isRecord(parsed)) return props.children
    if (
      props.name === 'header_override' ||
      props.name === 'response_header_override'
    ) {
      columns = [
        [t('Name'), 'w-[32%]'],
        [t('Operation Type'), 'w-[26%]'],
        [t('Value / Source'), ''],
      ]
      for (const [name, value] of Object.entries(parsed)) {
        const mode = headerMode(value)
        let display = JSON.stringify(value)
        if (mode === 'from_body' && isRecord(value)) {
          display = String(value.from_body)
        }
        if (mode === 'remove') display = '—'
        rows.push({
          selection: { index: rows.length },
          cells: [
            <code key='name'>{name}</code>,
            <OperationBadge key='mode' mode={mode} label={modes[mode]} />,
            <code key='value' title={display}>
              {display}
            </code>,
          ],
        })
      }
    } else {
      columns = [
        [t('Order'), 'w-[9%]'],
        [t('Operation Type'), 'w-[20%]'],
        [t('Target Field Path'), 'w-[29%]'],
        [t('Value / Source'), ''],
        [t('Conditions'), 'w-[12%]'],
      ]
      const operations = parsed.operations
      // Legacy object overrides retain their original representation on edit.
      if (
        operations !== undefined &&
        (!Array.isArray(operations) || Object.keys(parsed).length !== 1)
      ) {
        return props.children
      }
      const items =
        operations ??
        Object.entries(parsed).map(([path, value]) => ({
          mode: 'set',
          path,
          value,
        }))
      for (const operation of items) {
        if (
          !isRecord(operation) ||
          typeof operation.mode !== 'string' ||
          (operation.conditions != null && !Array.isArray(operation.conditions))
        ) {
          return props.children
        }
        const index = rows.length
        const target = String(operation.path ?? operation.to ?? '—')
        let source = String(operation.from ?? '—')
        if (operation.mode === 'clamp') {
          source = [operation.min ?? '−∞', operation.max ?? '+∞'].join(' – ')
        } else if (Object.hasOwn(operation, 'value')) {
          source = JSON.stringify(operation.value)
        }
        const count = operation.conditions?.length ?? 0
        rows.push({
          selection: { index },
          cells: [
            formatNumber(index + 1),
            <OperationBadge
              key='mode'
              mode={operation.mode}
              scope={props.policyScope}
            />,
            <code key='path' title={target}>
              {target}
            </code>,
            <code
              key='source'
              title={source}
              className='text-amber-700 dark:text-amber-300'
            >
              {source}
            </code>,
            count ? (
              <span key='conditions' className='flex items-center gap-1'>
                <GitBranch className='size-3.5' />
                {formatNumber(count)}
              </span>
            ) : (
              '—'
            ),
          ],
        })
      }
    }
  }
  if (!rows.length) {
    return (
      <p className='text-muted-foreground bg-muted/20 rounded-md border border-dashed px-3 py-2 text-xs'>
        {t('Not configured')}
      </p>
    )
  }
  const countColumn = props.name === 'parameter_capabilities' ? 0 : 1
  columns[countColumn][0] += ` (${formatNumber(rows.length)})`
  return (
    <ParameterTable overview label={props.label} columns={columns}>
      {rows.map(({ selection, cells }) => (
        <TableRow
          key={JSON.stringify(selection)}
          tabIndex={props.disabled ? undefined : 0}
          className={
            props.disabled
              ? 'cursor-default!'
              : 'focus-visible:-outline-offset-2'
          }
          onClick={() => {
            if (!props.disabled) props.onInspect(props.name, selection)
          }}
          onKeyDown={(event) => {
            if (
              !props.disabled &&
              (event.key === 'Enter' || event.key === ' ')
            ) {
              event.preventDefault()
              props.onInspect(props.name, selection)
            }
          }}
        >
          {cells.map((cell, i) => (
            <TableCell key={columns[i][0]}>{cell}</TableCell>
          ))}
        </TableRow>
      ))}
    </ParameterTable>
  )
}
