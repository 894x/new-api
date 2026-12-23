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
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { getCurrencyLabel } from '@/lib/currency'
import { cn } from '@/lib/utils'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { DEFAULT_TOKEN_UNIT } from '../constants'
import { useBillingTime } from '../hooks/use-billing-time'
import {
  getDynamicDisplayGroupRatio,
  getDynamicPriceUnitLabelKey,
  getDynamicPricingSummary,
  isUnconfiguredTaskUsageModel,
} from '../lib/dynamic-price'
import {
  catalogPricingModel,
  getGroupPricing,
  isTokenBasedModel,
} from '../lib/model-helpers'
import { formatPrice, formatRequestPrice } from '../lib/price'
import { taskPriceLabel, taskUsageUnitLabel } from '../lib/task-price-display'
import type { PricingModel, TokenUnit } from '../types'
import { GroupModelPriceList } from './group-model-price-list'

export type ModelPriceCellOptions = {
  tokenUnit?: TokenUnit
  priceRate?: number
  usdExchangeRate?: number
  showRechargePrice?: boolean
  selectedGroup?: string
}

type ModelPriceCellProps = {
  model: PricingModel
  options?: ModelPriceCellOptions
  showExpression?: boolean
  variant?: 'default' | 'model-list'
}

export function ModelPriceCell(props: ModelPriceCellProps) {
  const { model, options } = props
  const { prices, inherited } = getGroupPricing(model, options?.selectedGroup)
  if (!prices.length) return <BaseModelPriceCell {...props} />

  return (
    <div className='min-w-0 space-y-2'>
      <GroupModelPriceList
        prices={prices}
        selectedGroup={options?.selectedGroup}
        options={{
          ...options,
          tokenUnit: options?.tokenUnit ?? DEFAULT_TOKEN_UNIT,
        }}
      />
      {inherited.map((group) => (
        <div key={group} className='min-w-0 space-y-1'>
          <span className='text-muted-foreground text-sm break-words'>
            {group}
          </span>
          <BaseModelPriceCell
            {...props}
            options={{ ...options, selectedGroup: group }}
          />
        </div>
      ))}
    </div>
  )
}

function BaseModelPriceCell(props: ModelPriceCellProps) {
  const { t, i18n } = useTranslation()
  const model = useMemo(() => catalogPricingModel(props.model), [props.model])
  const currency = useSystemConfigStore((state) => state.config.currency)
  const currencyLabel =
    currency.quotaDisplayType === 'TOKENS' ? 'USD' : getCurrencyLabel()
  const options = props.options ?? {}
  const tokenUnit = options.tokenUnit ?? DEFAULT_TOKEN_UNIT
  const tokenUnitLabel = tokenUnit === 'K' ? '1K' : '1M'
  const billingTime = useBillingTime(props.model.billing_expr)
  const dynamic = useMemo(
    () =>
      getDynamicPricingSummary(model, {
        priceRate: options.priceRate,
        usdExchangeRate: options.usdExchangeRate,
        showRechargePrice: options.showRechargePrice,
        now: billingTime === undefined ? undefined : new Date(billingTime),
        tokenUnit,
        showCurrencySymbol: false,
        groupRatioMultiplier: getDynamicDisplayGroupRatio(
          model,
          options.selectedGroup
        ),
      }),
    // Currency is read indirectly by the price formatter.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [
      model,
      tokenUnit,
      options.priceRate,
      options.usdExchangeRate,
      options.showRechargePrice,
      options.selectedGroup,
      billingTime,
      currency,
    ]
  )
  if (model.model_price_unset || isUnconfiguredTaskUsageModel(model)) {
    return (
      <span className='text-muted-foreground text-sm'>
        {t('Not configured')}
      </span>
    )
  }
  const inModelList = props.variant === 'model-list'
  let metrics: Array<{ key: string; label: string; value: string }>
  let caption = inModelList
    ? t('{{unit}} tokens', { unit: tokenUnitLabel })
    : t('{{currency}} / {{unit}} tokens', {
        currency: currencyLabel,
        unit: tokenUnitLabel,
      })
  const details: string[] = []

  if (dynamic) {
    if (dynamic.isSpecialExpression) {
      return (
        <span className='block max-w-full min-w-0'>
          <span className='text-muted-foreground block truncate text-sm'>
            {t('Special billing expression')}
          </span>
          {props.showExpression !== false && (
            <code className='text-muted-foreground mt-1 line-clamp-2 block text-xs break-all whitespace-normal'>
              {dynamic.rawExpression}
            </code>
          )}
        </span>
      )
    }
    const hasRequestPrice = dynamic.primaryEntries.some(
      (entry) => entry.unit === 'request' || entry.unit === 'image'
    )
    metrics = dynamic.primaryEntries
      .slice(0, hasRequestPrice ? 3 : 2)
      .map((entry) => {
        const unit = getDynamicPriceUnitLabelKey(entry)
        const unitLabel = taskUsageUnitLabel(
          entry,
          i18n.language,
          unit ? t(unit) : ''
        )
        let suffix = unitLabel ? `/${unitLabel}` : ''
        if (hasRequestPrice && entry.unit === 'token') {
          suffix = `/${t('{{unit}} tokens', { unit: tokenUnitLabel })}`
        }
        let label: string
        if (entry.labelKind === 'schema') {
          const fallback =
            inModelList && dynamic.primaryEntries.length === 1
              ? t('Price')
              : entry.shortLabel
          label = taskPriceLabel(entry.description, fallback, i18n.language)
        } else {
          label = t(entry.shortLabel)
        }
        return {
          key: entry.key,
          label,
          value: `${entry.formattedRange ?? entry.formatted}${suffix}`,
        }
      })
    if (metrics.length === 0) {
      return (
        <span className='text-muted-foreground text-sm'>
          {t('Dynamic Pricing')}
        </span>
      )
    }
    if (dynamic.isTaskUsage || hasRequestPrice) {
      caption = inModelList ? '' : currencyLabel
    }
    if (dynamic.isTimePricing) details.push(t('Current period price'))
    if (dynamic.isMixedBilling) {
      details.push(t('Token or per-call pricing'))
    }
    if (dynamic.tierCount > 1) {
      details.push(t('{{count}} tiers', { count: dynamic.tierCount }))
    }
  } else {
    const tokenBased = isTokenBasedModel(props.model)
    if (
      !Number.isFinite(
        tokenBased ? props.model.model_ratio : props.model.model_price
      )
    ) {
      return (
        <span className='text-muted-foreground text-sm'>
          {t('Unset price')}
        </span>
      )
    }
    if (tokenBased) {
      metrics = [
        {
          key: 'input',
          label: t('Input'),
          value: formatPrice(
            props.model,
            'input',
            tokenUnit,
            options.showRechargePrice,
            options.priceRate,
            options.usdExchangeRate,
            options.selectedGroup,
            false
          ),
        },
        {
          key: 'output',
          label: t('Output'),
          value: formatPrice(
            props.model,
            'output',
            tokenUnit,
            options.showRechargePrice,
            options.priceRate,
            options.usdExchangeRate,
            options.selectedGroup,
            false
          ),
        },
      ]
    } else {
      metrics = [
        {
          key: 'request',
          label: t('Per-request'),
          value: formatRequestPrice(
            props.model,
            options.showRechargePrice,
            options.priceRate,
            options.usdExchangeRate,
            options.selectedGroup,
            false
          ),
        },
      ]
      caption = inModelList ? '' : `${currencyLabel} / ${t('request')}`
    }
  }
  const stacked = inModelList && (dynamic?.isTaskUsage || metrics.length === 1)
  const description = [caption, ...details].filter(Boolean).join(' · ')
  return (
    <span className='block w-full max-w-full min-w-0 space-y-1.5'>
      <span
        className={cn(
          'grid',
          stacked && 'gap-y-1',
          !stacked && metrics.length > 1 && 'grid-cols-2 gap-x-4'
        )}
      >
        {metrics.map((metric) => (
          <span
            key={metric.key}
            className={cn(
              'flex min-w-0 flex-col items-start gap-y-0.5 sm:flex-row sm:flex-wrap sm:items-baseline sm:gap-x-1.5',
              stacked && 'sm:justify-between'
            )}
          >
            <span
              className='text-muted-foreground max-w-full min-w-0 truncate text-xs font-normal'
              title={metric.label}
            >
              {metric.label}
            </span>
            <span
              className={cn(
                'min-w-0 font-mono text-sm break-words whitespace-normal tabular-nums',
                inModelList && 'text-foreground font-semibold'
              )}
              title={metric.value}
            >
              {metric.value}
            </span>
          </span>
        ))}
      </span>
      {inModelList ? (
        description && (
          <span className='text-muted-foreground flex flex-wrap items-center gap-1.5 text-xs whitespace-normal'>
            {caption}
            {details.map((detail) => (
              <Badge
                key={detail}
                variant='secondary'
                className='text-primary bg-primary/10 h-auto max-w-full whitespace-normal'
              >
                {detail}
              </Badge>
            ))}
          </span>
        )
      ) : (
        <span
          className='text-muted-foreground block text-xs font-normal break-words whitespace-normal sm:truncate'
          title={description}
        >
          {description}
        </span>
      )}
    </span>
  )
}
