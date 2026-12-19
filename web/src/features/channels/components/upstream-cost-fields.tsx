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
import { lazy, Suspense, useState, useId, type Ref } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { toIntlLocale } from '@/i18n/languages'
import {
  convertBillingCurrencyToUSD,
  getBillingCurrencyDisplay,
} from '@/lib/currency'
import { useSystemConfigStore } from '@/stores/system-config-store'

import {
  formatUpstreamCostPrice,
  normalizeUpstreamCostConversion,
  parseCostOverride,
  upstreamCostPriceFromUSD,
} from '../lib/model-routing-overrides'
import type { ModelRoutingOverride } from '../types'

const CostExpressionDialog = lazy(() => import('./cost-expression-dialog'))

export function UpstreamCostFields(props: {
  row: ModelRoutingOverride
  rowLabel?: string
  unit: string
  value: string
  invalid: boolean
  disabled: boolean
  inputRef?: Ref<HTMLInputElement>
  onUnitChange: (unit: string, value?: string) => void
  onChange: (value: string) => void
}) {
  const { t, i18n } = useTranslation()
  const id = useId()
  const suffix = props.rowLabel ? ` · ${props.rowLabel}` : ''
  const [editing, setEditing] = useState(false)
  // Keep the text being typed while the parent draft holds the USD value.
  const [priceInput, setPriceInput] = useState<{
    text: string
    usd: string
    exchangeRate: number
  } | null>(null)
  const currency = useSystemConfigStore((state) => state.config.currency)
  const billingCurrency = getBillingCurrencyDisplay(currency)
  const { exchangeRate } = billingCurrency
  const custom = props.unit === 'task_expr' || props.unit === 'tiered_expr'
  const discount = !props.unit
  const fixedPrice = !custom && !discount
  const inherited = props.row.default_cost_discount
  const cost = parseCostOverride(props.unit, props.value, props.row)
  const effective = discount
    ? (cost?.cost_discount_override ?? inherited)
    : cost?.cost_price_override
  let label = t('Unknown')
  if (cost && effective != null) {
    const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
    label = discount
      ? effective.toLocaleString(locale, { maximumFractionDigits: 20 })
      : formatUpstreamCostPrice(effective, locale, currency)
  }
  const priceLabel = t('Unit price ({{currency}})', {
    currency:
      billingCurrency.kind === 'currency'
        ? billingCurrency.currencyCode
        : billingCurrency.symbol,
  })
  let placeholder = priceLabel
  if (discount) {
    placeholder =
      inherited == null ? t('Unknown') : `${t('Inherit')} (${inherited})`
  }
  let inputValue = props.value
  if (fixedPrice && exchangeRate !== 1) {
    if (
      priceInput?.usd === props.value &&
      priceInput.exchangeRate === exchangeRate
    ) {
      inputValue = priceInput.text
    } else if (cost?.cost_price_override != null) {
      inputValue = String(
        upstreamCostPriceFromUSD(cost.cost_price_override, exchangeRate)
      )
    }
  }

  function changeValue(text: string): void {
    const amount = Number(text)
    if (
      !fixedPrice ||
      exchangeRate === 1 ||
      !text.trim() ||
      !Number.isFinite(amount)
    ) {
      setPriceInput(null)
      props.onChange(text)
      return
    }
    const converted = convertBillingCurrencyToUSD(amount, currency)
    const price = normalizeUpstreamCostConversion(converted)
    const usd = String(amount !== 0 && price === 0 ? Number.NaN : price)
    setPriceInput({ text, usd, exchangeRate })
    props.onChange(usd)
  }
  return (
    <div className='grid gap-1'>
      <div className='flex items-center gap-2'>
        <NativeSelect
          className='shrink-0'
          aria-label={t('Pricing mode') + suffix}
          value={custom ? 'expression' : props.unit}
          disabled={props.disabled}
          onChange={(event) => {
            setPriceInput(null)
            if (event.target.value === 'expression') setEditing(true)
            else props.onUnitChange(event.target.value)
          }}
        >
          <NativeSelectOption value=''>
            {t('Discount ratio')}
          </NativeSelectOption>
          <NativeSelectOption value='per_second'>
            {t('Per Second')}
          </NativeSelectOption>
          <NativeSelectOption value='per_request'>
            {t('Per Request')}
          </NativeSelectOption>
          <NativeSelectOption value='per_image'>
            {t('Per image')}
          </NativeSelectOption>
          <NativeSelectOption value='expression'>
            {t('Expression')}
          </NativeSelectOption>
        </NativeSelect>
        {custom ? (
          <Button
            type='button'
            variant='outline'
            className='min-w-0 flex-1'
            aria-label={t('Expression editor') + suffix}
            disabled={props.disabled}
            onClick={() => setEditing(true)}
          >
            {t('Edit')}
          </Button>
        ) : (
          <Input
            ref={props.inputRef}
            className='min-w-0 flex-1'
            type={props.rowLabel ? 'number' : 'text'}
            min={0}
            max={discount ? 1 : undefined}
            step='any'
            inputMode='decimal'
            autoComplete='off'
            value={inputValue}
            onChange={(event) => changeValue(event.target.value)}
            disabled={props.disabled}
            aria-label={
              (discount ? t('Upstream cost discount') : priceLabel) + suffix
            }
            aria-invalid={props.invalid}
            aria-describedby={id}
            placeholder={placeholder}
          />
        )}
      </div>
      {editing && !props.disabled && (
        <Suspense fallback={<span role='status'>{t('Loading...')}</span>}>
          <CostExpressionDialog
            row={props.row}
            value={custom ? props.value : ''}
            onClose={() => setEditing(false)}
            onApply={(unit, expr) => {
              props.onUnitChange(unit, expr)
              setEditing(false)
            }}
          />
        </Suspense>
      )}
      {custom ? (
        <div
          className='text-muted-foreground max-w-60 truncate text-xs'
          title={props.value}
        >
          {props.value}
        </div>
      ) : (
        <div id={id} className='text-muted-foreground text-xs'>
          {props.invalid ? (
            <span className='text-destructive' role='alert'>
              {discount
                ? t('Use a number between 0 and 1.')
                : t('Enter a finite, non-negative price.')}
            </span>
          ) : (
            <>
              {t('Effective')}: {label}
            </>
          )}
        </div>
      )}
    </div>
  )
}
