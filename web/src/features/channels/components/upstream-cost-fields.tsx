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
import { lazy, Suspense, useMemo, useState, useId, type Ref } from 'react'
import { useTranslation } from 'react-i18next'

import { TruncatedCell } from '@/components/data-table/core/truncated-cell'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toIntlLocale } from '@/i18n/languages'
import {
  convertBillingCurrencyToUSD,
  getBillingCurrencyDisplay,
} from '@/lib/currency'
import { cn } from '@/lib/utils'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { readChannelCostTiers } from '../lib/channel-cost-tiers'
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
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  let label = t('Unknown')
  if (cost && effective != null) {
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
    placeholder = t('Unknown')
    if (inherited != null) placeholder = `${t('Inherit')} (${inherited})`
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
    <div className='grid min-w-0 gap-1'>
      <div
        className={cn(
          'flex items-center gap-2',
          !props.rowLabel && 'max-sm:flex-col max-sm:items-stretch'
        )}
      >
        <Select
          value={custom ? 'expression' : props.unit || 'discount'}
          disabled={props.disabled}
          onValueChange={(next) => {
            if (!next) return
            if (next === 'expression') {
              setEditing(true)
              return
            }
            const unit = next === 'discount' ? '' : next
            if (unit === props.unit) return
            setPriceInput(null)
            props.onUnitChange(unit)
          }}
        >
          <SelectTrigger
            aria-label={t('Pricing mode') + suffix}
            className={cn(
              'w-32 shrink-0',
              props.rowLabel
                ? 'max-sm:w-27 max-sm:gap-1 max-sm:px-2'
                : 'max-sm:w-full'
            )}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent align='start'>
            <SelectItem value='discount'>{t('Discount ratio')}</SelectItem>
            <SelectItem value='per_second'>{t('Per Second')}</SelectItem>
            <SelectItem value='per_request'>{t('Per Request')}</SelectItem>
            <SelectItem value='per_image'>{t('Per image')}</SelectItem>
            <SelectItem value='expression'>{t('Expression')}</SelectItem>
          </SelectContent>
        </Select>
        {custom ? (
          <Button
            type='button'
            variant='outline'
            className={cn('min-w-0', props.rowLabel ? 'flex-1' : 'sm:flex-1')}
            aria-label={t('Expression editor') + suffix}
            disabled={props.disabled}
            onClick={() => setEditing(true)}
          >
            {t('Edit')}
          </Button>
        ) : (
          <Input
            ref={props.inputRef}
            className={cn(
              'min-w-0',
              props.rowLabel
                ? 'flex-1 max-sm:px-1.5 max-sm:placeholder:text-xs'
                : 'sm:flex-1'
            )}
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
            unit={props.unit}
            value={props.value}
            onClose={() => setEditing(false)}
            onApply={(unit, expr) => {
              props.onUnitChange(unit, expr)
              setEditing(false)
            }}
          />
        </Suspense>
      )}
      <div id={id} className='text-muted-foreground min-w-0 text-xs'>
        {props.invalid && (
          <span className='text-destructive whitespace-normal' role='alert'>
            {discount
              ? t('Use a number between 0 and 1.')
              : t('Enter a finite, non-negative price.')}
          </span>
        )}
        {!props.invalid &&
          (custom ? (
            <CostExpressionSummary
              value={props.value}
              task={props.unit === 'task_expr'}
              showSource={!!props.rowLabel}
            />
          ) : (
            <>
              {props.rowLabel && effective != null && (
                <>
                  {discount && !props.value
                    ? t('Channel')
                    : t('Model override')}{' '}
                  ·{' '}
                </>
              )}
              <span>
                {t('Effective')}: {label}
              </span>
            </>
          ))}
      </div>
    </div>
  )
}

function CostExpressionSummary(props: {
  value: string
  task: boolean
  showSource: boolean
}) {
  const { t, i18n } = useTranslation()
  const currency = useSystemConfigStore((state) => state.config.currency)
  const expression = props.task ? props.value : ''
  const source = props.showSource ? t('Model override') : ''

  // Without fetching a plugin schema, only show a price for an exact
  // single-unit rule. Never present a fallback tier as the entire cost.
  const rate = useMemo(
    () =>
      expression
        ? readChannelCostTiers(expression, {
            seconds: { type: 'number', unit: 'second' },
            image_count: { type: 'number', unit: 'count' },
          })
        : null,
    [expression]
  )
  let summary = t('Expression')
  if (rate && !rate.tiers?.length) {
    const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
    const units = {
      second: t('second'),
      image: t('image'),
      request: t('request'),
    }
    summary = `${formatUpstreamCostPrice(rate.price, locale, currency)}/${units[rate.unit]}`
  }
  return (
    <TruncatedCell
      tabIndex={0}
      className='max-w-60 cursor-help'
      tooltipClassName='max-w-sm whitespace-pre-wrap'
      tooltipContent={props.value}
    >
      {source ? `${source} · ${summary}` : summary}
    </TruncatedCell>
  )
}
