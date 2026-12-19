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
import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'

import { useStatus } from '@/hooks/use-status'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import { getAccountPricing, getPricing } from '../api'
import type { DirectGroupModelPrice } from '../types'

export function usePricingData(
  enabled = true,
  source: 'catalog' | 'account' = 'catalog',
  options?: { errorToast?: boolean }
) {
  const { status } = useStatus()
  const userId = useAuthStore((state) => state.auth.user?.id)

  const { data, isLoading, isFetching, error, refetch } = useQuery({
    queryKey: ['pricing', source, userId],
    meta: { errorToast: options?.errorToast },
    queryFn: async () =>
      requireServerSuccess(
        await (source === 'account' ? getAccountPricing() : getPricing())
      ),
    staleTime: source === 'account' ? 0 : 5 * 60 * 1000,
    enabled: enabled && (source !== 'account' || userId !== undefined),
  })

  // Ensure rates never reach zero to prevent division errors
  const priceRate = useMemo(
    () => Math.max((status?.price as number) ?? 1, 0.001),
    [status?.price]
  )
  const usdExchangeRate = useMemo(
    () => Math.max((status?.usd_exchange_rate as number) ?? priceRate, 0.001),
    [status?.usd_exchange_rate, priceRate]
  )

  const models = useMemo(() => {
    if (!data?.data || !data?.vendors) return []

    const vendorMap = new Map(data.vendors.map((v) => [v.id, v]))
    const modelPrices = new Map<string, DirectGroupModelPrice[]>()
    for (const price of data.group_model_prices ?? []) {
      const prices = modelPrices.get(price.model) ?? []
      prices.push(price)
      modelPrices.set(price.model, prices)
    }

    return data.data.map((model) => {
      const vendor = model.vendor_id
        ? vendorMap.get(model.vendor_id)
        : undefined
      const groupRatios = { ...data.group_ratio }
      for (const [group, ratios] of Object.entries(
        data.group_model_ratio ?? {}
      )) {
        if (Object.hasOwn(ratios, model.model_name)) {
          groupRatios[group] = ratios[model.model_name]
        }
      }
      return {
        ...model,
        key: model.model_name,
        vendor_name: vendor?.name,
        vendor_icon: vendor?.icon,
        vendor_description: vendor?.description,
        group_ratio: groupRatios,
        group_model_prices: modelPrices.get(model.model_name),
      }
    })
  }, [data])

  return {
    models,
    vendors: data?.vendors ?? [],
    groupRatio: data?.group_ratio ?? {},
    groupModelRatio: data?.group_model_ratio ?? {},
    currentGroup: data?.current_group ?? '',
    usableGroup: data?.usable_group ?? {},
    endpointMap: data?.supported_endpoint ?? {},
    autoGroups: data?.auto_groups ?? [],
    isLoading,
    isFetching,
    error,
    refetch,
    priceRate,
    usdExchangeRate,
  }
}
