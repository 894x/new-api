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
import { z } from 'zod'

import type { DynamicRoutingSettings } from '@/features/system-settings/types'
import type { UserChannelRoutingConfig } from '@/features/users/types'
import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

import type { EarlyChunkPool } from './early-chunk'
import type { MediaRetry } from './media-retry'

export type RoutingMode = 'priority' | 'smart' | 'discount'

export const ROUTING_MODE_LABELS = {
  priority: 'Priority routing',
  smart: 'Smart routing',
  discount: 'Discount-first routing',
} as const

export const DEFAULT_DISCOUNT_LIMITS = {
  max_ttft_ms: 15000,
  max_tpot_ms: 200,
} as const

export interface UserRoutingPoolConfig extends UserChannelRoutingConfig {
  user_id: number
  username: string
  user_role: number
  model_groups?: Record<string, string[]>
  source: 'user' | 'service_type' | 'default_pool' | 'channel_defaults'
  service_type_id?: number
  service_type_name?: string
  mode: RoutingMode
  configured: boolean
  strategy_mode?: RoutingMode | 'inherit'
  strategy_revision?: string
  strategy_user_override?: boolean
  max_ttft_ms?: number
  max_tpot_ms?: number
  pool_channels?: PoolChannel[]
  early_chunk?: EarlyChunkPool | null
  media_retry?: MediaRetry | null
}

export async function saveUserRoutingStrategy(
  userId: number,
  model: string,
  group: string,
  strategy: {
    mode: RoutingMode | 'inherit'
    revision: string
    max_ttft_ms: number
    max_tpot_ms: number
    early_chunk?: EarlyChunkPool
    media_retry?: MediaRetry
  }
) {
  const response = await api.patch<{ success: boolean; message?: string }>(
    `/api/user/${userId}/channel-routing-overrides`,
    { model, routing_group: group, strategy }
  )
  requireServerSuccess(response.data)
}

export const userRoutingPoolKeys = {
  all: (userId: number) => ['user-routing-pools', userId] as const,
  catalog: (userId: number) =>
    ['user-routing-pools', userId, 'catalog'] as const,
  detail: (userId: number, group: string, model: string) =>
    ['user-routing-pools', userId, group, model] as const,
}

export async function getUserRoutingPool(
  userId: number,
  group = '',
  model = ''
) {
  const response = await api.get<{
    success: boolean
    message?: string
    data: UserRoutingPoolConfig
  }>(`/api/user/${userId}/channel-routing-overrides`, {
    params: { model, ...(group ? { routing_group: group } : {}), view: 'pool' },
  })
  return requireServerSuccess(response.data).data
}

export const retryTimesOverrideSchema = z
  .number()
  .int()
  .min(0)
  .max(99)
  .nullish()

export interface PoolChannel {
  channel_id: number
  priority: number
  weight: number
  enabled: boolean
  retry_times_override?: number | null
}

export interface PoolCandidate {
  cost_unit_override?: import('@/features/channels/types').CostUnit
  cost_price_override?: number
  channel_id: number
  channel_name: string
  priority: number
  weight: number
  available: boolean
  effective_cost_discount?: number | null
}

export interface RoutingPool {
  service_type_id?: number
  routing_group: string
  model: string
  mode: RoutingMode
  revision: string
  channels: PoolChannel[]
  max_ttft_ms?: number
  max_tpot_ms?: number
  tuning?:
    | (Partial<Omit<DynamicRoutingSettings, 'enabled'>> & {
        chat_prefix_enabled?: boolean
        chat_early_chunk?: EarlyChunkPool
        media_retry?: MediaRetry
      })
    | null
}

export interface RoutingPoolView extends RoutingPool {
  video_resolutions?: string[]
  video_only?: boolean
  user_id?: number
  username?: string
  candidates: PoolCandidate[]
  tuning_defaults?: DynamicRoutingSettings
}

export interface PoolFilters {
  service_type_id?: number
  scope?: 'all'
  channel_id?: number
  channel_role?: 'primary' | 'non_primary'
  model: string
  routing_group: string
  mode: RoutingMode | ''
  page: number
  page_size?: number
}

export const routingPoolKeys = {
  all: ['model-routing-pools'] as const,
  list: (filters: PoolFilters) => [...routingPoolKeys.all, filters] as const,
  detail: (group: string, model: string, serviceTypeId = 0) =>
    [...routingPoolKeys.all, 'detail', group, model, serviceTypeId] as const,
  catalog: (group: string) => ['model-routing-catalog', group] as const,
}

export async function listRoutingPools(filters: PoolFilters) {
  const response = await api.get<{
    success: boolean
    message?: string
    data: {
      items: RoutingPoolView[]
      total: number
      page: number
      page_size: number
    }
  }>('/api/channel/routing-pools', { params: filters })
  return requireServerSuccess(response.data).data
}

export async function getRoutingCatalog(group = '') {
  const response = await api.get<{
    success: boolean
    message?: string
    data: {
      groups: Record<string, string>
      models: string[]
      channels?: { id: number; name: string }[]
    }
  }>('/api/channel/routing-pools/catalog', { params: { routing_group: group } })
  return requireServerSuccess(response.data).data
}

export async function getRoutingPool(
  group: string,
  model: string,
  serviceTypeId = 0
) {
  const response = await api.get<{
    success: boolean
    message?: string
    data: {
      pool: RoutingPool | null
      candidates: PoolCandidate[]
      effective_mode?: RoutingMode | '' | null
      tuning_defaults?: DynamicRoutingSettings
    }
  }>('/api/channel/routing-pool', {
    params: {
      routing_group: group,
      model,
      ...(serviceTypeId ? { service_type_id: serviceTypeId } : {}),
    },
  })
  return requireServerSuccess(response.data).data
}

export async function saveRoutingPool(pool: RoutingPool) {
  const response = await api.put<{
    success: boolean
    message?: string
    data: RoutingPool
  }>('/api/channel/routing-pool', pool)
  return requireServerSuccess(response.data).data
}

export async function deleteRoutingPool(pool: RoutingPool) {
  const response = await api.delete<{ success: boolean; message?: string }>(
    '/api/channel/routing-pool',
    {
      data: {
        routing_group: pool.routing_group,
        model: pool.model,
        revision: pool.revision,
        ...(pool.service_type_id
          ? { service_type_id: pool.service_type_id }
          : {}),
      },
    }
  )
  requireServerSuccess(response.data)
}

export interface RoutingServiceType {
  id: number
  name: string
  revision: string
}

export interface UserServiceTypeBinding {
  model: string
  routing_group: string
  service_type_id: number
  revision: string
}

export const serviceTypeKeys = {
  all: ['routing-service-types'] as const,
  user: (userId: number) => ['user-routing-service-types', userId] as const,
}

export async function listRoutingServiceTypes() {
  const response = await api.get<{
    success: boolean
    data: RoutingServiceType[]
  }>('/api/channel/routing-service-types')
  return requireServerSuccess(response.data).data
}

export async function saveRoutingServiceType(serviceType: RoutingServiceType) {
  const response = await api.put<{
    success: boolean
    data: RoutingServiceType
  }>('/api/channel/routing-service-types', serviceType)
  return requireServerSuccess(response.data).data
}

export async function deleteRoutingServiceType(
  serviceType: RoutingServiceType
) {
  const response = await api.delete<{ success: boolean }>(
    '/api/channel/routing-service-types',
    { data: serviceType }
  )
  requireServerSuccess(response.data)
}

export async function getUserServiceTypes(userId: number) {
  const response = await api.get<{
    success: boolean
    data: {
      bindings: UserServiceTypeBinding[]
      service_types: RoutingServiceType[]
    }
  }>(`/api/user/${userId}/routing-service-types`)
  return requireServerSuccess(response.data).data
}

export async function saveUserServiceType(
  userId: number,
  binding: UserServiceTypeBinding & { reset?: boolean }
) {
  const response = await api.put<{ success: boolean }>(
    `/api/user/${userId}/routing-service-types`,
    binding
  )
  requireServerSuccess(response.data)
}
