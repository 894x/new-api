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
import {
  formatBillingCurrencyFromUSD,
  getBillingCurrencyDisplay,
} from '@/lib/currency'
import { formatNumber } from '@/lib/format'
import { useSystemConfigStore } from '@/stores/system-config-store'

export function useKeyCurrency() {
  const config = useSystemConfigStore((s) => s.config.currency)
  const { i18n, t } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const meta = getBillingCurrencyDisplay(config)
  const label = meta.kind === 'currency' ? meta.currencyCode : meta.symbol
  return {
    currency: { ...meta, label },
    locale,
    money: (value: string | number) =>
      formatBillingCurrencyFromUSD(Number(value), {
        abbreviate: false,
        digitsSmall: 9,
        digitsLarge: 4,
        locale,
      }),
    discount: (value: number) =>
      t('{{value}} / 10', {
        value: (value * 10).toLocaleString(locale, {
          maximumFractionDigits: 3,
        }),
      }),
    number: (value: number) => formatNumber(value, locale),
  }
}
