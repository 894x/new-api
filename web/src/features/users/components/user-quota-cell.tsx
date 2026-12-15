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
import { useTranslation } from 'react-i18next'

import { QuotaDetailsPopover } from '@/components/quota-details-popover'
import { StatusBadge } from '@/components/status-badge'
import { formatQuotaWithCurrency, getCurrencyDisplay } from '@/lib/currency'
import { cn } from '@/lib/utils'
import { useSystemConfigStore } from '@/stores/system-config-store'

type UserQuotaCellProps = {
  remaining: number
  used: number
  creditLimit?: number
}

export function UserQuotaCell(props: UserQuotaCellProps) {
  const { t } = useTranslation()
  useSystemConfigStore((state) => state.config.currency)

  const { meta: currency } = getCurrencyDisplay()
  const quotaUnit = currency.kind === 'tokens' ? t('Tokens') : currency.symbol
  const limit = props.creditLimit ?? 0
  const hasQuota = props.remaining !== 0 || props.used !== 0 || limit > 0
  const debt = Math.max(0, -props.remaining)
  const availableCredit = formatQuotaWithCurrency(Math.max(0, limit - debt), {
    showSymbol: false,
  })
  const formattedRemaining = formatQuotaWithCurrency(props.remaining, {
    showSymbol: false,
  })
  const formattedUsed = formatQuotaWithCurrency(props.used, {
    showSymbol: false,
  })
  const details = [
    { label: t('Available Balance'), value: formattedRemaining },
    { label: t('Total Used'), value: formattedUsed },
  ]
  let triggerLabel = `${t('Available Balance')} ${formattedRemaining}; ${t('Used amount')} ${formattedUsed}`
  if (limit > 0) {
    triggerLabel += `; ${t('Available credit')} ${availableCredit}`
    details.push(
      {
        label: t('Credit limit'),
        value: formatQuotaWithCurrency(limit, { showSymbol: false }),
      },
      {
        label: t('Credit used'),
        value: formatQuotaWithCurrency(debt, { showSymbol: false }),
      },
      { label: t('Available credit'), value: availableCredit }
    )
  }

  return (
    <QuotaDetailsPopover
      title={`${t('Quota')} (${quotaUnit})`}
      triggerLabel={hasQuota ? triggerLabel : t('No Quota')}
      details={details}
    >
      {hasQuota ? (
        <span className='grid min-w-0 grid-cols-1 gap-y-1 text-sm tabular-nums'>
          <span
            className={cn(
              props.remaining < 0 && 'text-destructive',
              props.remaining === 0 && 'text-muted-foreground'
            )}
          >
            {formattedRemaining}
            {limit > 0 && (
              <span className='text-muted-foreground ms-2 text-xs'>
                {t('Available credit')} {availableCredit}
              </span>
            )}
          </span>
          <span
            data-table-text='secondary'
            className='text-muted-foreground flex items-baseline gap-1 text-xs font-normal'
          >
            <span>{t('Used amount')}</span>
            <span>{formattedUsed}</span>
          </span>
        </span>
      ) : (
        <StatusBadge
          label={t('No Quota')}
          variant='neutral'
          copyable={false}
          className='-ml-1.5 font-normal'
        />
      )}
    </QuotaDetailsPopover>
  )
}
