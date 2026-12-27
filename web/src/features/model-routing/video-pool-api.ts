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
import { skipToken, useQuery } from '@tanstack/react-query'
import { z } from 'zod'

import type { ChannelMonitorSummary } from '@/features/channel-monitoring/api'
import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

import { retryTimesOverrideSchema, type PoolCandidate } from './api'
import { mediaRetrySchema } from './media-retry'

export type VideoScope = {
  model: string
  routing_group: string
  user_id?: number
  service_type_id?: number
}

export const videoSettings = {
  max_concurrent: [0, 100000],
  window_minutes: [1, 1440],
  min_samples: [1, 100],
  target_seconds_per_second: [0, 86400],
  failure_threshold: [0, 100],
  cooldown_seconds: [0, 86400],
} as const

export const videoPoolSchema = z
  .object({
    mode: z.enum(['priority', 'smart']),
    max_concurrent: z.number().int().min(0).max(100000),
    window_minutes: z.number().int().min(1).max(1440),
    min_samples: z.number().int().min(1).max(100),
    target_seconds_per_second: z.number().min(0).max(86400),
    failure_threshold: z.number().int().min(0).max(100),
    cooldown_seconds: z.number().int().min(0).max(86400),
    allow_estimates: z.boolean(),
    media_retry: mediaRetrySchema.optional(),
    exclude_queue: z.boolean(),
    channels: z
      .array(
        z.object({
          channel_id: z.number().int().positive(),
          priority: z.number().int().min(0).max(2147483647),
          weight: z.number().int().min(0).max(2147483637),
          enabled: z.boolean(),
          retry_times_override: retryTimesOverrideSchema,
        })
      )
      .max(500),
  })
  .refine(
    (v) =>
      !v.failure_threshold ||
      (v.cooldown_seconds > 0 && v.cooldown_seconds <= v.window_minutes * 60),
    { path: ['cooldown_seconds'] }
  )

export type VideoValues = z.infer<typeof videoPoolSchema>
export type VideoPool = VideoValues & { resolution: string; revision: string }
export type VideoMetric = {
  channel_id: number
  rank: number
  priority: number
  weight: number
  state:
    | 'measured'
    | 'priority'
    | 'learning'
    | 'slow'
    | 'cooldown'
    | 'unavailable'
  samples: number
  estimated_samples: number
  seconds_per_second: number
  average_seconds: number
  queue_samples: number
  timed_successes: number
  average_queue_seconds: number
  successes: number
  failures: number
  active: number
  score?: number
  cooldown_until_ms?: number
}

export type VideoPoolData = {
  resolutions: string[]
  pools: VideoPool[]
  candidates: PoolCandidate[]
  incompatible: number[]
  default_pool: VideoPool
  effective_pool?: VideoPool | null
  preview: {
    scope: VideoScope
    inherited: boolean
    active: number
    full: boolean
    window_minutes: number
    sample_limit: number
    candidates: VideoMetric[]
  }
}

type Result<T> = { success: boolean; message?: string; data: T }
function endpoint(scope: VideoScope) {
  const prefix = scope.user_id ? `/api/user/${scope.user_id}` : '/api/channel'
  const params = {
    routing_group: scope.routing_group,
    model: scope.model,
    ...(scope.service_type_id && !scope.user_id
      ? { service_type_id: scope.service_type_id }
      : {}),
  }
  return { url: `${prefix}/video-routing-pools`, params }
}

type VideoHistory = {
  start: number
  truncated: boolean
  channels: {
    channel_id: number
    active: number
    average_seconds?: number
    buckets: Record<number, { successes: number; failures: number }>
  }[]
}

export function useVideoHistory(scope?: VideoScope, resolution?: string) {
  return useQuery({
    queryKey: ['video-routing-pools', 'history', scope, resolution],
    queryFn: scope
      ? ({ signal }) => getVideoHistory(scope, resolution, signal)
      : skipToken,
    staleTime: 30_000,
    refetchInterval: 30_000,
    retry: false,
    meta: { errorToast: false },
  })
}

async function getVideoHistory(
  scope: VideoScope,
  resolution: string | undefined,
  signal: AbortSignal
): Promise<ChannelMonitorSummary[]> {
  const { url, params } = endpoint(scope)
  const response = await api.get<Result<VideoHistory>>(url, {
    params: { ...params, history: true, ...(resolution && { resolution }) },
    signal,
    disableDuplicate: true,
  })
  const history = requireServerSuccess(response.data).data
  return history.channels.map((channel) => {
    let completed = 0
    let successful = 0
    const buckets = Array.from({ length: 96 }, (_, index) => {
      const { successes = 0, failures = 0 } = channel.buckets[index] ?? {}
      const count = successes + failures
      completed += count
      successful += successes
      let state = 'empty'
      if (failures) state = 'unavailable'
      else if (successes) state = 'healthy'
      return {
        timestamp: history.start + index * 900,
        count,
        success_count: successes,
        state,
        state_counts: { healthy: successes, unavailable: failures },
        latency_ms: null,
      }
    })
    return {
      channel_id: channel.channel_id,
      enabled: true,
      registered: true,
      state: completed ? 'measured' : 'pending',
      latest: null,
      sample_count: completed,
      success_rate: completed ? (successful * 100) / completed : null,
      truncated: history.truncated,
      video: {
        active: channel.active,
        average_seconds: channel.average_seconds,
      },
      buckets,
    }
  })
}

export async function getVideoPools(scope: VideoScope, resolution: string) {
  const { url, params } = endpoint(scope)
  const response = await api.get<Result<VideoPoolData>>(url, {
    params: { ...params, resolution },
  })
  return requireServerSuccess(response.data).data
}

export async function saveVideoPools(scope: VideoScope, pools: VideoPool[]) {
  const { url, params } = endpoint(scope)
  const response = await api.put<Result<VideoPool[]>>(
    url,
    { pools },
    { params }
  )
  return requireServerSuccess(response.data).data
}

export async function restoreVideoPool(
  scope: VideoScope,
  resolution: string,
  revision: string
) {
  const { url, params } = endpoint(scope)
  const response = await api.delete<Result<null>>(url, {
    params,
    data: { resolution, revision },
  })
  requireServerSuccess(response.data)
}
