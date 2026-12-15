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
import { useQueryClient } from '@tanstack/react-query'
import dayjs from 'dayjs'
import { useCallback, useState } from 'react'

import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

const lists = {
  keys: '/api/token/',
  users: '/api/user/',
  redemptions: '/api/redemption/',
  'admin-subscription-plans': '/api/subscription/admin/plans',
} as const

type SidebarList = keyof typeof lists

async function fetchCount(
  url: string,
  range?: { start_timestamp: number; end_timestamp: number }
) {
  const response = await api.get<{
    success: boolean
    data?: { total: number }
  }>(url, {
    params: { count_only: true, p: 1, page_size: 1, ...range },
  })
  return requireServerSuccess(response.data).data?.total ?? null
}

export function sidebarListCountQuery(list: SidebarList, userId: number) {
  return {
    queryKey: [list, 'sidebar', userId] as const,
    queryFn: () => fetchCount(lists[list]),
  }
}

const logLists = {
  common: { all: '/api/log/', self: '/api/log/self' },
  audit: { all: '/api/audit', self: '/api/audit/self' },
  task: { all: '/api/task', self: '/api/task/self' },
}

export function sidebarLogCountQuery(
  category: keyof typeof logLists,
  userId: number,
  role: number,
  scope: 'all' | 'self'
) {
  return {
    queryKey: [category, userId, scope, 'sidebar', role] as const,
    refetchInterval: 5 * 60_000,
    queryFn: () => {
      const now = dayjs()
      return fetchCount(logLists[category][scope], {
        start_timestamp: now.startOf('day').unix(),
        end_timestamp: now.unix(),
      })
    },
  }
}

export function useSidebarListRefresh(list: SidebarList) {
  const client = useQueryClient()
  const [refreshTrigger, setRefreshTrigger] = useState(0)
  const triggerRefresh = useCallback(() => {
    setRefreshTrigger((prev) => prev + 1)
    void client.invalidateQueries({ queryKey: [list, 'sidebar'] })
  }, [client, list])
  return { refreshTrigger, triggerRefresh }
}
