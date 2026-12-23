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
import { lazy, Suspense, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { getTaskEnumFields } from '@/features/pricing/lib/task-expr'
import type { FixedModelPrice } from '@/features/pricing/types'
import {
  CustomerPriceFields,
  type CustomerPriceDraft,
} from '@/features/system-settings/models/customer-price-fields'
import { getBillingCurrencyDisplay } from '@/lib/currency'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { useChannelCostSchema } from '../api'
import {
  channelCostEditorExpression,
  channelCostExpression,
  readChannelCostTiers,
} from '../lib/channel-cost-tiers'
import type { ModelRoutingOverride } from '../types'

const CostExpressionDialog = lazy(() => import('./cost-expression-dialog'))

export function ChannelCostTiers(props: {
  row: ModelRoutingOverride
  unit: string
  value: string
  disabled: boolean
  onEdit: () => void
  onCancel: () => void
  onApply: (unit: string, value: string) => void
}) {
  const { t } = useTranslation()
  const query = useChannelCostSchema(props.row.channel_id, props.row.model)
  const display = getBillingCurrencyDisplay(
    useSystemConfigStore((s) => s.config.currency)
  )
  const fields = useRef<HTMLFieldSetElement>(null)
  const [advanced, setAdvanced] = useState(false)
  const [draft, setDraft] = useState<CustomerPriceDraft | null>(null)
  if (query.isError) {
    return (
      <ErrorState
        description={query.error.message}
        onRetry={() => void query.refetch()}
      />
    )
  }
  if (!query.data) return <LoadingState />

  const schema = query.data.usage_schema
  const units: FixedModelPrice['unit'][] = ['request']
  if (schema.seconds?.unit === 'second') units.push('second')
  if (schema.image_count?.unit === 'count') units.push('image')

  const custom = props.unit === 'task_expr' || props.unit === 'tiered_expr'
  const source = channelCostEditorExpression(props, query.data)
  const decoded = source ? readChannelCostTiers(source, schema) : null
  let unit: FixedModelPrice['unit'] = units[1] ?? 'request'
  if (props.unit === 'per_second') unit = 'second'
  if (props.unit === 'per_request') unit = 'request'
  if (props.unit === 'per_image') unit = 'image'
  const initial: CustomerPriceDraft = {
    unit: decoded?.unit ?? unit,
    price: decoded ? String(decoded.price) : '',
    tiers: decoded?.tiers ?? [],
  }
  if (props.unit && !custom) initial.price = props.value
  const current = draft ?? initial
  const supported =
    query.data.mode === 'task_expr' &&
    getTaskEnumFields(schema).length > 0 &&
    units.includes(unit)
  const simple = supported && (!custom || !!decoded)
  const price = Number(current.price)
  const valid =
    current.price !== '' &&
    Number.isFinite(price) &&
    price >= 0 &&
    current.unit !== 'ratio'
  const rule =
    valid && current.unit !== 'ratio'
      ? channelCostExpression(
          { unit: current.unit, price, tiers: current.tiers },
          schema
        )
      : ''

  return (
    <div className='space-y-3'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <span className='text-muted-foreground text-xs'>
          {simple
            ? t(
                'Fixed prices replace all ratios. Leave a tier blank to use the base price. Enter 0 for free.'
              )
            : t(
                'Use the advanced editor for this pricing rule. The existing configuration is preserved.'
              )}
        </span>
        <Button
          type='button'
          size='sm'
          variant='outline'
          disabled={props.disabled || (!!draft && !valid)}
          onClick={() => setAdvanced(true)}
        >
          {t('Advanced expression')}
        </Button>
      </div>
      {simple && (
        <fieldset ref={fields} disabled={props.disabled} className='min-w-0'>
          <CustomerPriceFields
            modelField={
              <div className='flex min-h-9 flex-wrap items-center gap-x-2'>
                <span className='font-medium'>{t('Base Price')}</span>
                <span className='text-muted-foreground break-all'>
                  {props.row.channel_name} · {props.row.model}
                </span>
              </div>
            }
            currency={{
              label:
                display.kind === 'currency'
                  ? display.currencyCode
                  : display.symbol,
              symbol: display.symbol,
              exchangeRate: display.exchangeRate,
            }}
            schema={schema}
            availableUnits={units}
            expandTiers
            value={current}
            onChange={(next) => {
              setDraft(next)
              props.onEdit()
            }}
          />
        </fieldset>
      )}
      <div className='flex justify-end gap-2'>
        <Button
          type='button'
          variant='outline'
          size='sm'
          onClick={props.onCancel}
        >
          {t('Cancel')}
        </Button>
        {simple && (
          <Button
            type='button'
            size='sm'
            disabled={props.disabled || !draft || !valid}
            onClick={() => {
              const invalid =
                fields.current?.querySelector<HTMLInputElement>('input:invalid')
              if (invalid) {
                invalid.reportValidity()
                return
              }
              if (current.tiers.length) props.onApply('task_expr', rule)
              else props.onApply(`per_${current.unit}`, current.price)
            }}
          >
            {t('Apply')}
          </Button>
        )}
      </div>
      {advanced && (
        <Suspense fallback={<LoadingState />}>
          <CostExpressionDialog
            row={props.row}
            unit={draft && simple ? 'task_expr' : props.unit}
            value={draft && simple ? rule : props.value}
            onClose={() => setAdvanced(false)}
            onApply={props.onApply}
          />
        </Suspense>
      )}
    </div>
  )
}
