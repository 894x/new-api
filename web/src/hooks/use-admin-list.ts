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
import { useCallback, useState } from 'react'

import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

const adminLists = {
  users: '/api/user/',
  redemptions: '/api/redemption/',
  'admin-subscription-plans': '/api/subscription/admin/plans',
} as const

type AdminList = keyof typeof adminLists

export function adminListCountQuery(list: AdminList, userId: number) {
  return {
    queryKey: [list, 'sidebar', userId] as const,
    queryFn: async () => {
      const response = await api.get<{
        success: boolean
        data?: { total: number }
      }>(adminLists[list], {
        params: { count_only: true, p: 1, page_size: 1 },
      })
      return requireServerSuccess(response.data).data?.total ?? null
    },
  }
}

export function useAdminListRefresh(list: AdminList) {
  const client = useQueryClient()
  const [refreshTrigger, setRefreshTrigger] = useState(0)
  const triggerRefresh = useCallback(() => {
    setRefreshTrigger((prev) => prev + 1)
    void client.invalidateQueries({ queryKey: [list, 'sidebar'] })
  }, [client, list])
  return { refreshTrigger, triggerRefresh }
}
