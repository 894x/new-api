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
import type { BillingUsageSchema } from '@/features/pricing/types'
import { getBillingCurrencyDisplay } from '@/lib/currency'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { CustomerPriceFields } from './customer-price-fields'
import type { GroupModelPriceDraft } from './lib/group-model-prices'

export function GroupModelPriceEditor(props: {
  value: GroupModelPriceDraft[]
  groups: string[]
  modelName: string
  schema: BillingUsageSchema
  onChange: (value: GroupModelPriceDraft[]) => void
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
  const rows = props.value
  while (rowKeys.current.keys.length < rows.length) {
    rowKeys.current.keys.push(rowKeys.current.next++)
  }
  const options = props.groups.map((value) => ({ value, label: value }))
  const update = (index: number, change: Partial<GroupModelPriceDraft>) =>
    props.onChange(
      rows.map((row, i) => (i === index ? { ...row, ...change } : row))
    )

  return (
    <section className='space-y-3 rounded-xl border p-4' aria-labelledby={id}>
      <h3 id={id} className='font-medium'>
        {t('Direct group model prices')} · {props.modelName}
      </h3>
      <p className='text-muted-foreground text-sm'>
        {t(
          'These prices apply to this Key group. A customer price overrides the matching tier or base price. Enter 0 for free.'
        )}
      </p>
      {rows.map((row, index) => {
        const key = rowKeys.current.keys[index]
        const prefix = `${id}-${key}`
        const resolutions = props.schema.resolution?.enum
        const showResolution =
          row.resolution !== undefined ||
          (!resolutions?.length &&
            !Object.keys(props.schema).length &&
            row.unit !== 'image')
        let schema = props.schema
        // Older prices can be keyed by resolution. Only offer combinations
        // that the corresponding row can match at submission.
        if (resolutions?.length) {
          const choices = resolutions.filter((value) => {
            if (row.resolution) return value.toLowerCase() === row.resolution
            return !rows.some(
              (other) =>
                other.group === row.group &&
                other.resolution === value.toLowerCase()
            )
          })
          schema = choices.length
            ? { ...schema, resolution: { ...schema.resolution, enum: choices } }
            : {}
        }
        return (
          <fieldset
            key={key}
            className='grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-start gap-2 rounded-lg border p-3'
          >
            <CustomerPriceFields
              modelField={
                <div className='flex min-w-0 flex-wrap items-start gap-2'>
                  <div className='min-w-0 flex-1 basis-32'>
                    <Label className='sr-only' htmlFor={`${prefix}-group`}>
                      {t('Key group')}
                    </Label>
                    <Combobox
                      id={`${prefix}-group`}
                      placeholder={t('Key group')}
                      value={row.group || null}
                      options={options}
                      onValueChange={(value) =>
                        update(index, { group: value ?? '' })
                      }
                    />
                  </div>
                  {showResolution && (
                    <div className='min-w-0 flex-1 basis-32'>
                      <Label
                        className='sr-only'
                        htmlFor={`${prefix}-resolution`}
                      >
                        {t('Resolution')}
                      </Label>
                      <Input
                        id={`${prefix}-resolution`}
                        className='h-9'
                        disabled={row.unit === 'image' || !!row.tiers?.length}
                        value={row.resolution ?? ''}
                        placeholder={t('Resolution')}
                        onChange={(event) =>
                          update(index, {
                            resolution: event.target.value.trim().toLowerCase(),
                          })
                        }
                      />
                    </div>
                  )}
                </div>
              }
              value={{
                unit: row.unit,
                price: row.price == null ? '' : String(row.price),
                tiers: row.tiers ?? [],
              }}
              currency={currency}
              schema={schema}
              onChange={(next) => {
                if (next.unit === 'ratio') return
                update(index, {
                  unit: next.unit,
                  price: next.price === '' ? null : Number(next.price),
                  tiers: next.tiers.length ? next.tiers : undefined,
                  ...(next.unit === 'image' ? { resolution: undefined } : {}),
                })
              }}
            />
            <Button
              type='button'
              variant='ghost'
              size='icon'
              className='size-9'
              aria-label={t('Remove')}
              onClick={() => {
                rowKeys.current.keys.splice(index, 1)
                props.onChange(rows.filter((_, i) => i !== index))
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
          props.onChange([
            ...rows,
            { group: '', model: props.modelName, unit: 'request', price: null },
          ])
        }
      >
        <Plus /> {t('Add model price')}
      </Button>
    </section>
  )
}
