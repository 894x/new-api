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
import type { TFunction } from 'i18next'

import {
  Activity,
  Box,
  CreditCard,
  Grid2X2,
  Network,
  PlugZap,
  Radio,
  Server,
  ServerCog,
  Ticket,
  User,
  Users,
} from '@/components/icons'
import { getChannels } from '@/features/channels/api'
import { channelsQueryKeys } from '@/features/channels/lib/channel-actions'
import { listRoutingPools, routingPoolKeys } from '@/features/model-routing/api'
import { getModels } from '@/features/models/api'
import { modelsQueryKeys } from '@/features/models/lib/query-keys'
import {
  getModelPricingIssues,
  MODEL_PRICING_ISSUES_QUERY_KEY,
} from '@/features/system-settings/models/pricing-issues'
import { sidebarListCountQuery } from '@/hooks/use-sidebar-list'
import {
  ADMIN_PERMISSION_ACTIONS,
  ADMIN_PERMISSION_RESOURCES,
  hasPermission,
} from '@/lib/admin-permissions'
import { ROLE } from '@/lib/roles'
import { requireServerSuccess } from '@/lib/server-error-message'
import type { AuthUser } from '@/stores/auth-store'

import type { NavCollapsible, NavCount, NavGroup } from '../types'
import { getSystemSettingsNavGroup } from './system-settings.config'

export function getAdminNavGroups(
  t: TFunction,
  user: AuthUser | null
): NavGroup[] {
  if (!user || user.role < ROLE.ADMIN) return []

  const canReadChannels = hasPermission(
    user,
    ADMIN_PERMISSION_RESOURCES.CHANNEL,
    ADMIN_PERMISSION_ACTIONS.READ
  )
  const channelCount = (status?: 'enabled'): NavCount | undefined => {
    if (!canReadChannels) return
    return {
      label: status ? t('Enabled channels') : t('All channels'),
      queryKey: [...channelsQueryKeys.lists(), 'sidebar', user.id, status],
      queryFn: async () => {
        const result = await getChannels({ p: 1, page_size: 1, status })
        return requireServerSuccess(result).data?.total ?? null
      },
    }
  }
  // Price warnings share the sidebar's lazy counts. Hidden links and
  // users without pricing access must not start a request.
  const pricingWarning: NavCount | undefined =
    user.role === ROLE.SUPER_ADMIN
      ? {
          label: t('Price needs attention'),
          queryKey: [...MODEL_PRICING_ISSUES_QUERY_KEY, 'sidebar', user.id],
          queryFn: async () => {
            const issues = await getModelPricingIssues()
            return new Set(issues.map((issue) => issue.model_name)).size || null
          },
        }
      : undefined
  const channels: NavCollapsible['items'] = [
    {
      title: t('Channels'),
      url: '/channels',
      icon: Radio,
      count: channelCount(),
    },
    {
      title: t('Channel Monitoring'),
      url: '/channels/monitoring',
      icon: Activity,
      count: channelCount('enabled'),
    },
    {
      title: t('Models'),
      url: '/models/metadata',
      warningCount: pricingWarning,
      icon: Box,
      count: {
        label: t('All models'),
        queryKey: [...modelsQueryKeys.lists(), 'sidebar', user.id],
        queryFn: async () => {
          const result = await getModels({
            include_channel_models: true,
            p: 1,
            page_size: 1,
          })
          return requireServerSuccess(result).data?.total ?? null
        },
      },
    },
  ]
  if (canReadChannels) {
    channels.push({
      title: t('Model routing'),
      url: '/model-channel-matrix',
      icon: Grid2X2,
      count: {
        label: t('Routing pools'),
        queryKey: [...routingPoolKeys.all, 'sidebar', user.id],
        queryFn: async () => {
          const result = await listRoutingPools({
            model: '',
            routing_group: '',
            mode: '',
            page: 1,
            page_size: 1,
          })
          return result.total
        },
      },
    })
  }

  const canReadUsers = hasPermission(
    user,
    ADMIN_PERMISSION_RESOURCES.USER,
    ADMIN_PERMISSION_ACTIONS.READ
  )
  const users: NavCollapsible['items'] = [
    {
      title: t('Users'),
      url: '/users',
      icon: User,
      count: canReadUsers
        ? { label: t('All users'), ...sidebarListCountQuery('users', user.id) }
        : undefined,
    },
  ]
  if (canReadUsers) {
    users.push({
      title: t('User Monitoring'),
      url: '/users/monitoring',
      icon: Activity,
    })
  }
  users.push(
    {
      title: t('Redemption Codes'),
      url: '/redemption-codes',
      icon: Ticket,
      count: {
        label: t('Redemption Codes'),
        ...sidebarListCountQuery('redemptions', user.id),
      },
    },
    {
      title: t('Subscriptions'),
      url: '/subscriptions',
      icon: CreditCard,
      count: {
        label: t('Subscription Plans'),
        ...sidebarListCountQuery('admin-subscription-plans', user.id),
      },
    }
  )

  const admin: NavGroup = {
    id: 'admin',
    title: t('Admin'),
    items: [
      { title: t('Channels & Models'), icon: Network, items: channels },
      { title: t('Users & Subscriptions'), icon: Users, items: users },
    ],
  }
  if (user?.role !== ROLE.SUPER_ADMIN) return [admin]

  admin.items.push({
    title: t('System Administration'),
    icon: Server,
    items: [
      { title: t('System Info'), url: '/system-info', icon: ServerCog },
      {
        title: t('Task Plugins'),
        url: '/task-plugins',
        icon: PlugZap,
        warningCount: pricingWarning,
      },
    ],
  })
  return [admin, getSystemSettingsNavGroup(t)]
}
