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

import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

export type RateLimitSnapshot = {
  rpm: number
  tpm: number
  reserved: number
  rpm_next: number
  tpm_next: number
}

export function RateLimitUsage(props: {
  snapshot?: RateLimitSnapshot
  kind: 'rpm' | 'tpm'
  limit: number
}) {
  const { t, i18n } = useTranslation()
  if (props.limit <= 0) return null
  if (!props.snapshot) {
    return (
      <p className='text-muted-foreground text-xs'>{t('Usage unavailable')}</p>
    )
  }
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const occupied = props.snapshot[props.kind]
  const reserved = props.kind === 'tpm' ? props.snapshot.reserved : 0
  const next = props.snapshot[`${props.kind}_next`]
  return (
    <div className='text-muted-foreground mt-1 space-y-0.5 text-xs whitespace-normal tabular-nums'>
      <p>
        {t('Used {{used}} · Available {{available}}', {
          used: formatNumber(occupied - reserved, locale),
          available: formatNumber(Math.max(0, props.limit - occupied), locale),
        })}
      </p>
      {reserved > 0 && (
        <p>
          {t('Reserved {{amount}}', { amount: formatNumber(reserved, locale) })}
        </p>
      )}
      {next > 0 && (
        <p>
          {t('Next release in {{seconds}}s', {
            seconds: formatNumber(next, locale),
          })}
        </p>
      )}
    </div>
  )
}
