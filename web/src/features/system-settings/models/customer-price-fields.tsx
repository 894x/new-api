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
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { ChevronDown } from '@/components/icons'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { Label } from '@/components/ui/label'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import {
  formatPricingAmount,
  type PricingCurrency,
} from '@/features/model-pricing/currency'
import { PricingAmountInput } from '@/features/model-pricing/pricing-amount-input'
import { getTaskEnumCombinations } from '@/features/pricing/lib/task-expr'
import { fixedPriceConditions } from '@/features/pricing/lib/task-price-display'
import type {
  BillingUsageSchema,
  FixedModelPrice,
  ModelPriceTier,
} from '@/features/pricing/types'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

export type CustomerPriceDraft = {
  unit: 'ratio' | FixedModelPrice['unit']
  price: string
  tiers: ModelPriceTier[]
}

function conditionKey(when: Record<string, string>) {
  return JSON.stringify(
    Object.keys(when)
      .sort()
      .map((key) => [key, when[key]])
  )
}

export function CustomerPriceFields(props: {
  modelField: ReactNode
  ratioField: ReactNode
  value: CustomerPriceDraft
  currency: PricingCurrency
  schema: BillingUsageSchema
  onChange: (value: CustomerPriceDraft) => void
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [open, setOpen] = useState(false)
  const { unit, price, tiers } = props.value
  const combinations =
    unit !== 'ratio' && Object.keys(props.schema).length
      ? getTaskEnumCombinations(props.schema)
      : []
  const overrides = new Map(
    tiers.map((tier) => [conditionKey(tier.when), tier])
  )
  const currency =
    props.currency.label === 'CNY' ? t('CNY') : props.currency.label
  return (
    <div className='min-w-0 space-y-2'>
      <div className='grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-start gap-2 sm:grid-cols-[minmax(0,1.8fr)_minmax(7rem,1fr)_auto]'>
        <div className='col-span-full min-w-0 sm:col-span-1'>
          {props.modelField}
        </div>
        {unit === 'ratio' ? (
          props.ratioField
        ) : (
          <div className='min-w-0'>
            <PricingAmountInput
              aria-label={t('Unit price ({{currency}})', { currency })}
              className='min-w-0 tabular-nums'
              currency={props.currency}
              placeholder='0.0000'
              required
              value={price}
              onChange={(next) =>
                props.onChange({ ...props.value, price: next })
              }
            />
          </div>
        )}
        <NativeSelect
          className='max-w-40 min-w-24'
          aria-label={t('Pricing mode')}
          value={unit}
          onChange={(event) => {
            const next = event.target.value
            if (
              next === 'ratio' ||
              next === 'second' ||
              next === 'image' ||
              next === 'request'
            ) {
              props.onChange({ ...props.value, unit: next })
            }
          }}
        >
          <NativeSelectOption value='ratio'>{t('Ratio')}</NativeSelectOption>
          <NativeSelectOption value='request'>
            {t('{{currency}} / request', { currency })}
          </NativeSelectOption>
          <NativeSelectOption value='second'>
            {t('{{currency}} / second', { currency })}
          </NativeSelectOption>
          <NativeSelectOption value='image'>
            {t('{{currency}} / image', { currency })}
          </NativeSelectOption>
        </NativeSelect>
      </div>
      {combinations.length > 0 && (
        <Collapsible open={open} onOpenChange={setOpen}>
          <CollapsibleTrigger
            render={
              <Button
                type='button'
                variant='ghost'
                size='sm'
                className='text-muted-foreground h-auto w-full justify-start px-0 py-1 whitespace-normal'
              />
            }
          >
            <ChevronDown
              aria-hidden
              className={open ? 'size-3.5' : 'size-3.5 -rotate-90'}
            />
            {t('{{total}} tiers · {{custom}} priced separately', {
              total: formatNumber(combinations.length, locale),
              custom: formatNumber(tiers.length, locale),
            })}
          </CollapsibleTrigger>
          <CollapsibleContent className='max-h-[32dvh] space-y-1 overflow-y-auto overscroll-contain rounded-lg border p-2 sm:max-h-[40dvh]'>
            {combinations.map((when) => {
              const key = conditionKey(when)
              const label = fixedPriceConditions(when)
              const custom = overrides.get(key)
              return (
                <Label
                  key={key}
                  className='grid min-w-0 grid-cols-[minmax(0,1fr)_7rem] items-center gap-2 px-1 py-1.5'
                >
                  <span className='text-sm font-normal break-words'>
                    {label}
                  </span>
                  <PricingAmountInput
                    aria-label={label}
                    currency={props.currency}
                    className='tabular-nums'
                    value={custom ? String(custom.price) : ''}
                    placeholder={
                      formatPricingAmount(price, props.currency) || t('Inherit')
                    }
                    onChange={(next) => {
                      const updated = new Map(overrides)
                      if (next === '') updated.delete(key)
                      else updated.set(key, { when, price: Number(next) })
                      props.onChange({
                        ...props.value,
                        tiers: [...updated.values()],
                      })
                    }}
                  />
                </Label>
              )
            })}
          </CollapsibleContent>
        </Collapsible>
      )}
      {unit !== 'ratio' && (
        <p className='text-muted-foreground text-xs'>
          {t(
            'Fixed prices replace all ratios. Leave a tier blank to use the base price. Enter 0 for free.'
          )}
        </p>
      )}
    </div>
  )
}
