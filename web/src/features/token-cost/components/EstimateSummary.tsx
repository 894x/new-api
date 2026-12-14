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
import type { ReactElement } from 'react'
import { useTranslation } from 'react-i18next'

import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { formatBillingCurrencyFromUSD } from '@/lib/currency'

import { formatTokenCount, type TokenCostEstimate } from '../lib'
import type { CalculatorMode } from './CalculatorForm'
import { Metric } from './Fields'

type EstimateSummaryProps = {
  mode: CalculatorMode
  totalTokens: number
  purchasableTokens: number
  estimate: TokenCostEstimate
}

export function EstimateSummary(props: EstimateSummaryProps): ReactElement {
  const { t } = useTranslation()

  let primaryDisplay = formatTokenCount(props.purchasableTokens)
  if (props.mode === 'cost') {
    primaryDisplay = props.estimate.error
      ? '-'
      : formatBillingCurrencyFromUSD(props.estimate.customerCostUSD, {
          digitsLarge: 4,
          digitsSmall: 6,
          abbreviate: false,
        })
  }

  return (
    <Card className='studio-glass-panel border-[var(--studio-signal)]/20 ring-0'>
      <CardHeader>
        <CardTitle>
          {props.mode === 'cost'
            ? t('Estimated customer payment')
            : t('Estimated token capacity')}
        </CardTitle>
        <CardDescription>
          {props.mode === 'cost'
            ? t('For the token volume and usage mix above.')
            : t('For the budget and usage scenario above.')}
        </CardDescription>
      </CardHeader>
      <CardContent className='space-y-5'>
        <div>
          <div className='text-[var(--studio-signal)] text-4xl font-semibold tracking-tight tabular-nums'>
            {primaryDisplay}
          </div>
          <p className='text-muted-foreground mt-1 text-sm'>
            {props.mode === 'cost'
              ? `${formatTokenCount(props.totalTokens)} ${t('tokens')}`
              : t('tokens covered by this budget')}
          </p>
        </div>
        {props.mode === 'cost' && (
          <div className='grid grid-cols-2 gap-3 text-sm'>
            <Metric
              label={t('Regular input')}
              value={formatTokenCount(props.estimate.regularInputTokens)}
            />
            <Metric
              label={t('Cache read')}
              value={formatTokenCount(props.estimate.cacheReadTokens)}
            />
            <Metric
              label={t('Cache write')}
              value={formatTokenCount(props.estimate.cacheWriteTokens)}
            />
            <Metric
              label={t('Output')}
              value={formatTokenCount(props.estimate.outputTokens)}
            />
          </div>
        )}
        {props.estimate.error && (
          <p className='text-destructive text-sm'>
            {t("Unable to calculate this model's dynamic price.")}
          </p>
        )}
        {props.estimate.hasRequestRules && (
          <p className='text-muted-foreground text-sm'>
            {t('Request-specific pricing rules are not included.')}
          </p>
        )}
      </CardContent>
    </Card>
  )
}
