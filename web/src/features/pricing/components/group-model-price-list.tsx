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
import type { DirectGroupModelPrice } from '../types'

export function GroupModelPriceList(props: {
  prices: DirectGroupModelPrice[]
  selectedGroup?: string
  options: DynamicPriceOptions
}) {
  const { t } = useTranslation()
  return (
    <dl className='min-w-0 space-y-1 text-sm'>
      {props.prices.map((price) => (
        <div
          key={JSON.stringify([price.group, price.resolution])}
          className='flex flex-wrap items-baseline justify-between gap-x-3'
        >
          <dt className='text-muted-foreground min-w-0 break-words'>
            {(!props.selectedGroup || props.selectedGroup !== price.group) &&
              price.group}
            {(!props.selectedGroup || props.selectedGroup !== price.group) &&
              price.resolution &&
              ' · '}
            {price.resolution ||
              (props.selectedGroup === price.group ? t('Default') : '')}
          </dt>
          <dd className='shrink-0 tabular-nums'>
            {formatTaskUsageUnitPrice(price.price, {
              ...props.options,
              groupRatioMultiplier: 1,
            })}
            {' · '}
            {price.unit === 'second' ? t('Per second') : t('Per request')}
          </dd>
        </div>
      ))}
    </dl>
  )
}
