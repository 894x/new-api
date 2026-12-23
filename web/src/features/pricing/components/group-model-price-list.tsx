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

import {
  formatTaskUsageUnitPrice,
  type DynamicPriceOptions,
} from '../lib/dynamic-price'
import { fixedPriceConditions } from '../lib/task-price-display'
import type { DirectGroupModelPrice } from '../types'

export function GroupModelPriceList(props: {
  prices: DirectGroupModelPrice[]
  selectedGroup?: string
  options: DynamicPriceOptions
}) {
  const { t } = useTranslation()
  const unitLabels = {
    second: t('Per second'),
    request: t('Per request'),
    image: t('Per image'),
  }
  const options = { ...props.options, groupRatioMultiplier: 1 }
  return (
    <dl className='@container min-w-0 space-y-1 text-sm whitespace-normal'>
      {props.prices.flatMap((price) => {
        const group = props.selectedGroup === price.group ? '' : price.group
        const base =
          price.resolution ||
          (!group || price.tiers?.length ? t('Base Price') : '')
        const rows = [
          ...(price.price_unset
            ? []
            : [{ label: base, amount: price.price, unit: price.unit }]),
          ...(price.tiers ?? []).map((tier) => ({
            label: fixedPriceConditions(tier.when),
            amount: tier.price,
            unit: tier.unit ?? price.unit,
          })),
        ]
        return rows.map(({ label, amount, unit }, index) => (
          <div
            key={JSON.stringify([price.group, price.resolution, index])}
            className='grid grid-cols-1 items-baseline gap-x-3 @min-[16rem]:grid-cols-[minmax(0,1fr)_auto]'
          >
            <dt className='text-muted-foreground min-w-0 break-words'>
              {[group, label].filter(Boolean).join(' · ')}
            </dt>
            <dd className='shrink-0 tabular-nums'>
              {formatTaskUsageUnitPrice(amount, options)} · {unitLabels[unit]}
            </dd>
          </div>
        ))
      })}
    </dl>
  )
}
