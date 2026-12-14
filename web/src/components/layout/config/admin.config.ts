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
import {
  ADMIN_PERMISSION_ACTIONS,
  ADMIN_PERMISSION_RESOURCES,
  hasPermission,
} from '@/lib/admin-permissions'
import { ROLE } from '@/lib/roles'
import type { AuthUser } from '@/stores/auth-store'

import type { NavGroup } from '../types'
import { getSystemSettingsNavGroup } from './system-settings.config'

export function getAdminNavGroups(
  t: TFunction,
  user: AuthUser | null
): NavGroup[] {
  if ((user?.role ?? ROLE.GUEST) < ROLE.ADMIN) return []

  const channels = [
    { title: t('Channels'), url: '/channels', icon: Radio },
    {
      title: t('Channel Monitoring'),
      url: '/channels/monitoring',
      icon: Activity,
    },
    { title: t('Models'), url: '/models/metadata', icon: Box },
  ]
  if (
    hasPermission(
      user,
      ADMIN_PERMISSION_RESOURCES.CHANNEL,
      ADMIN_PERMISSION_ACTIONS.READ
    )
  ) {
    channels.push({
      title: t('Model routing'),
      url: '/model-channel-matrix',
      icon: Grid2X2,
    })
  }

  const users = [{ title: t('Users'), url: '/users', icon: User }]
  if (
    hasPermission(
      user,
      ADMIN_PERMISSION_RESOURCES.USER,
      ADMIN_PERMISSION_ACTIONS.READ
    )
  ) {
    users.push({
      title: t('User Monitoring'),
      url: '/users/monitoring',
      icon: Activity,
    })
  }
  users.push(
    { title: t('Redemption Codes'), url: '/redemption-codes', icon: Ticket },
    { title: t('Subscriptions'), url: '/subscriptions', icon: CreditCard }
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
      { title: t('Task Plugins'), url: '/task-plugins', icon: PlugZap },
    ],
  })
  return [admin, getSystemSettingsNavGroup(t)]
}
