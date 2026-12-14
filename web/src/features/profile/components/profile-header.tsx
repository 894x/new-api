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

import { Activity, BarChart3, WalletCards } from '@/components/icons'
import { StatusBadge } from '@/components/status-badge'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { Card, CardContent } from '@/components/ui/card'
import { IconBadge, type IconBadgeTone } from '@/components/ui/icon-badge'
import { Skeleton } from '@/components/ui/skeleton'
import { getUserAvatarFallback, getUserAvatarStyle } from '@/lib/avatar'
import { formatCompactNumber, formatQuota } from '@/lib/format'
import { getRoleLabel } from '@/lib/roles'

import { getDisplayName } from '../lib'
import type { UserProfile } from '../types'

// ============================================================================
// Profile Header Component
// ============================================================================

interface ProfileHeaderProps {
  profile: UserProfile | null
  loading: boolean
}

export function ProfileHeader({ profile, loading }: ProfileHeaderProps) {
  const { t } = useTranslation()

  const summaryLayout =
    'grid grid-cols-1 items-center gap-3 p-3 sm:p-4 @4xl/content:grid-cols-2'

  if (loading) {
    return (
      <Card data-card-hover='false' className='py-0'>
        <CardContent className={summaryLayout}>
          <div className='flex items-center gap-3'>
            <Skeleton className='size-12 rounded-xl' />
            <div className='flex min-w-0 flex-1 flex-col gap-2'>
              <Skeleton className='h-6 w-48 max-w-full' />
              <Skeleton className='h-4 w-32 max-w-full' />
            </div>
          </div>
          <div className='grid grid-cols-3 gap-3'>
            {['balance', 'usage', 'requests'].map((key) => (
              <Skeleton key={key} className='h-12 rounded-lg' />
            ))}
          </div>
        </CardContent>
      </Card>
    )
  }

  if (!profile) return null

  const displayName = getDisplayName(profile)
  const avatarName = profile.username || displayName
  const avatarFallback = getUserAvatarFallback(avatarName)
  const avatarFallbackStyle = getUserAvatarStyle(avatarName)
  const roleLabel = getRoleLabel(profile.role)
  const stats: {
    label: string
    value: string
    icon: typeof WalletCards
    tone: IconBadgeTone
  }[] = [
    {
      label: t('Current Balance'),
      value: formatQuota(profile.quota),
      icon: WalletCards,
      tone: 'success',
    },
    {
      label: t('Total Usage'),
      value: formatQuota(profile.used_quota),
      icon: BarChart3,
      tone: 'info',
    },
    {
      label: t('API Requests'),
      value: formatCompactNumber(profile.request_count),
      icon: Activity,
      tone: 'chart-4',
    },
  ]

  return (
    <Card data-card-hover='false' className='gap-0 overflow-hidden py-0'>
      <CardContent className={summaryLayout}>
        <div className='flex min-w-0 items-center gap-3'>
          <Avatar className='size-12 rounded-xl text-sm'>
            <AvatarFallback
              className='rounded-xl font-semibold text-white'
              style={avatarFallbackStyle}
            >
              {avatarFallback}
            </AvatarFallback>
          </Avatar>

          <div className='flex min-w-0 flex-1 flex-col gap-1'>
            <div className='flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1'>
              <h1
                title={displayName}
                className='truncate text-lg font-semibold tracking-tight sm:text-xl'
              >
                {displayName}
              </h1>
              <StatusBadge
                label={roleLabel}
                variant='neutral'
                copyable={false}
              />
              <StatusBadge
                label={`${t('User ID')} ${profile.id}`}
                variant='info'
                copyText={String(profile.id)}
              />
            </div>

            <div className='text-muted-foreground flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs sm:gap-x-4 sm:text-sm'>
              <span className='truncate'>@{profile.username}</span>
              {profile.email && (
                <>
                  <span>•</span>
                  <span className='truncate'>{profile.email}</span>
                </>
              )}
              {profile.group && (
                <>
                  <span>•</span>
                  <span className='truncate'>{profile.group}</span>
                </>
              )}
            </div>
          </div>
        </div>
        <dl className='grid grid-cols-3 divide-x divide-[var(--studio-divider)]'>
          {stats.map((item) => (
            <div
              key={item.label}
              className='min-w-0 px-2 first:pl-0 last:pr-0 sm:px-4'
            >
              <dt className='text-muted-foreground flex items-center gap-1.5 text-xs font-medium wrap-anywhere'>
                <IconBadge
                  tone={item.tone}
                  size='xs'
                  className='hidden sm:flex'
                >
                  <item.icon />
                </IconBadge>
                {item.label}
              </dt>
              <dd className='mt-1 font-mono text-base font-bold tracking-tight wrap-anywhere tabular-nums sm:text-xl'>
                {item.value}
              </dd>
            </div>
          ))}
        </dl>
      </CardContent>
    </Card>
  )
}
