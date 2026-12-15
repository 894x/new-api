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
  Activity,
  ChartColumn,
  ClipboardList,
  FileText,
  FlaskConical,
  Key,
  LayoutDashboard,
  ListTodo,
  MessageSquare,
  ShieldCheck,
  User,
  Users,
  Wallet,
} from '@/components/icons'
import { getAdminNavGroups } from '@/components/layout/config/admin.config'
import type { NavCount, SidebarData } from '@/components/layout/types'
import {
  sidebarListCountQuery,
  sidebarLogCountQuery,
} from '@/hooks/use-sidebar-list'
import {
  hasPermission,
  ADMIN_PERMISSION_RESOURCES,
  ADMIN_PERMISSION_ACTIONS,
} from '@/lib/admin-permissions'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

export function useSidebarData(): SidebarData {
  const { t } = useTranslation()
  const user = useAuthStore((state) => state.auth.user)
  const logCount = (
    category: 'common' | 'audit' | 'task'
  ): NavCount | undefined => {
    if (!user) return
    const canReadAll =
      user.role >= ROLE.ADMIN &&
      (category !== 'audit' ||
        hasPermission(
          user,
          ADMIN_PERMISSION_RESOURCES.AUDIT,
          ADMIN_PERMISSION_ACTIONS.READ
        ))
    const scope = canReadAll ? 'all' : 'self'
    return {
      label: `${t('Today')} · ${canReadAll ? t('All') : t('Only Mine')}`,
      ...sidebarLogCountQuery(category, user.id, user.role, scope),
    }
  }
  const canReadManagedUsers = hasPermission(
    user,
    ADMIN_PERMISSION_RESOURCES.USER,
    ADMIN_PERMISSION_ACTIONS.READ
  )
  return {
    navGroups: [
      {
        id: 'chat',
        title: t('Chat'),
        items: [
          {
            title: t('Playground'),
            url: '/playground',
            icon: FlaskConical,
          },
          {
            title: t('Chat'),
            icon: MessageSquare,
            type: 'chat-presets',
          },
        ],
      },
      {
        id: 'general',
        title: t('General'),
        items: [
          {
            title: t('Overview'),
            url: '/dashboard/overview',
            icon: Activity,
          },
          {
            title: t('Dashboard'),
            url: '/dashboard/models',
            icon: LayoutDashboard,
          },
          {
            title: t('API Keys'),
            url: '/keys',
            icon: Key,
            count: user
              ? {
                  label: t('All API keys'),
                  ...sidebarListCountQuery('keys', user.id),
                }
              : undefined,
          },
          {
            title: t('Usage Logs'),
            url: '/usage-logs/common',
            icon: FileText,
            count: logCount('common'),
          },
          {
            title: t('Audit Logs'),
            url: '/usage-logs/audit',
            icon: ClipboardList,
            count: logCount('audit'),
          },
          {
            title: t('Task Logs'),
            url: '/usage-logs/task',
            activeUrls: ['/usage-logs/drawing'],
            configUrls: ['/usage-logs/drawing', '/usage-logs/task'],
            icon: ListTodo,
            count: logCount('task'),
          },
          ...((user?.role ?? 0) >= ROLE.ADMIN
            ? [
                {
                  title: t('User Channel Analytics'),
                  url: '/usage-logs/user-analytics',
                  icon: ChartColumn,
                },
              ]
            : []),
        ],
      },
      {
        id: 'personal',
        title: t('Personal'),
        items: [
          {
            title: t('Wallet'),
            url: '/wallet',
            icon: Wallet,
          },
          {
            title: t('Profile'),
            url: '/profile',
            icon: User,
          },
          {
            title: t('Security & Access'),
            url: '/security',
            icon: ShieldCheck,
          },
        ],
      },
      ...(canReadManagedUsers && (user?.role ?? 0) < ROLE.ADMIN
        ? [
            {
              id: 'management',
              title: t('Management'),
              items: [
                {
                  title: t('Users'),
                  url: '/users',
                  icon: Users,
                },
              ],
            },
          ]
        : []),
      ...getAdminNavGroups(t, user),
    ],
  }
}
