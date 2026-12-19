import { useQuery } from '@tanstack/react-query'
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
import { useId, useRef } from 'react'
import { useTranslation } from 'react-i18next'

import { Plus, Trash2 } from '@/components/icons'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { getEnabledModels } from '@/features/channels/api'
import { PricingAmountInput } from '@/features/model-pricing/pricing-amount-input'
import { getBillingCurrencyDisplay } from '@/lib/currency'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { safeJsonParse } from '../utils/json-parser'
import type { GroupModelPrice } from './lib/group-model-prices'

type Draft = Omit<GroupModelPrice, 'price'> & { price: number | null }

export function GroupModelPriceEditor(props: {
  value: string
  groups: string[]
  onChange: (value: string) => void
}) {
  const { t } = useTranslation()
  const id = useId()
  const rowKeys = useRef({ keys: [] as number[], next: 0 })
  const siteCurrency = useSystemConfigStore((state) => state.config.currency)
  const display = getBillingCurrencyDisplay(siteCurrency)
  const currency = {
    label: display.kind === 'currency' ? display.currencyCode : display.symbol,
    symbol: display.symbol,
    exchangeRate: display.exchangeRate,
  }
  const modelQuery = useQuery({
    queryKey: ['enabled-models'],
    queryFn: async () => requireServerSuccess(await getEnabledModels()),
  })
  const parsed = safeJsonParse<Draft[]>(props.value, {
    fallback: [],
    silent: true,
  })
  const rows = Array.isArray(parsed)
    ? parsed.filter((row) => row != null && typeof row === 'object')
    : []
  while (rowKeys.current.keys.length < rows.length) {
    rowKeys.current.keys.push(rowKeys.current.next++)
  }
  const options = (values: string[]) =>
    values.map((value) => ({ value, label: value }))
  const update = (index: number, change: Partial<Draft>) =>
    props.onChange(
      JSON.stringify(
        rows.map((row, i) => (i === index ? { ...row, ...change } : row))
      )
    )

  return (
    <section className='space-y-3 rounded-xl border p-4' aria-labelledby={id}>
      <h3 id={id} className='font-medium'>
        {t('Direct group model prices')}
      </h3>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Leave resolution blank to set the default price. Customer group discounts still apply.'
        )}
      </p>
      {rows.map((row, index) => {
        const key = rowKeys.current.keys[index]
        const prefix = `${id}-${key}`
        return (
          <fieldset
            key={key}
            className='grid grid-cols-2 items-end gap-3 rounded-lg border p-3 xl:grid-cols-[1fr_1.4fr_1fr_1fr_1fr_auto]'
          >
            <div className='min-w-0 space-y-1.5'>
              <Label htmlFor={`${prefix}-group`}>{t('Billing group')}</Label>
              <Combobox
                id={`${prefix}-group`}
                value={row.group || null}
                options={options(props.groups)}
                onValueChange={(value) => update(index, { group: value ?? '' })}
              />
            </div>
            <div className='min-w-0 space-y-1.5'>
              <Label htmlFor={`${prefix}-model`}>{t('Public model ID')}</Label>
              <Combobox
                id={`${prefix}-model`}
                value={row.model || null}
                options={options(modelQuery.data?.data ?? [])}
                allowCustomValue
                onValueChange={(value) =>
                  update(index, { model: value?.trim() ?? '' })
                }
              />
            </div>
            <div className='space-y-1.5'>
              <Label htmlFor={`${prefix}-resolution`}>{t('Resolution')}</Label>
              <Input
                id={`${prefix}-resolution`}
                value={row.resolution ?? ''}
                placeholder={t('Default')}
                onChange={(event) =>
                  update(index, {
                    resolution: event.target.value.trim().toLowerCase(),
                  })
                }
              />
            </div>
            <div className='min-w-0 space-y-1.5'>
              <Label htmlFor={`${prefix}-unit`}>{t('Unit')}</Label>
              <Combobox
                id={`${prefix}-unit`}
                value={row.unit}
                options={[
                  { value: 'request', label: t('Per request') },
                  { value: 'second', label: t('Per second') },
                ]}
                onValueChange={(value) => {
                  if (value === 'request' || value === 'second') {
                    update(index, { unit: value })
                  }
                }}
              />
            </div>
            <div className='space-y-1.5'>
              <Label htmlFor={`${prefix}-price`}>
                {t('Unit price ({{currency}})', { currency: currency.label })}
              </Label>
              <PricingAmountInput
                id={`${prefix}-price`}
                value={row.price == null ? '' : String(row.price)}
                currency={currency}
                onChange={(usd) =>
                  update(index, { price: usd === '' ? null : Number(usd) })
                }
              />
            </div>
            <Button
              type='button'
              variant='ghost'
              size='icon'
              aria-label={t('Remove')}
              onClick={() => {
                rowKeys.current.keys.splice(index, 1)
                props.onChange(
                  JSON.stringify(rows.filter((_, i) => i !== index))
                )
              }}
            >
              <Trash2 />
            </Button>
          </fieldset>
        )
      })}
      <Button
        type='button'
        size='sm'
        variant='outline'
        onClick={() =>
          props.onChange(
            JSON.stringify([
              ...rows,
              { group: '', model: '', unit: 'request', price: null },
            ])
          )
        }
      >
        <Plus /> {t('Add model price')}
      </Button>
    </section>
  )
}
