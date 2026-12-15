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
import { useEffect, useMemo, useState } from 'react'

import { getNotice } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'
import { statusQueryOptions } from '@/lib/status-query'
import { useAuthStore } from '@/stores/auth-store'
import { useNotificationStore } from '@/stores/notification-store'

export interface AnnouncementItem {
  id?: number | string
  type?: string
  content: string
  extra?: string
  publishDate?: string
}

// IDs may be reused after a deletion. Include the published content as well.
export function getAnnouncementKey(item: AnnouncementItem): string {
  return JSON.stringify([
    item.id,
    item.publishDate,
    item.content,
    item.extra,
    item.type,
  ])
}

const notificationPolling = {
  staleTime: 60_000,
  refetchInterval: 60_000,
  refetchOnWindowFocus: true,
  // Background checks must not interrupt the user's work during an outage.
  meta: { errorToast: false, redirectOnServerError: false },
}

interface Reminder {
  login: string
  notice: string
  announcements: AnnouncementItem[]
}

export function useNotifications(historyOpen = false) {
  const reader = useAuthStore((state) => String(state.auth.user?.id ?? 'guest'))
  const login = useAuthStore(({ auth }) => {
    const session = auth.session
    if (!session) return reader
    // Login timestamps have second precision. Distinguish rapid re-logins
    // without persisting the session ID or any credentials.
    let tag = 0
    for (const char of session.sid) {
      tag = (tag * 31 + char.charCodeAt(0)) >>> 0
    }
    return `${reader}:${session.created_at}:${tag}`
  })
  const { lastReadNotice, readAnnouncementKeys, confirmRead, deferred, defer } =
    useNotificationStore(reader)
  const postponed = deferred?.login === login ? deferred : null
  const [manualLogin, setManualLogin] = useState<string | null>(null)
  const [reminder, setReminder] = useState<Reminder | null>(null)

  const noticeQuery = useQuery({
    queryKey: ['notice'],
    queryFn: async () => requireServerSuccess(await getNotice()),
    ...notificationPolling,
  })
  // Subscribe to the shared query without showing stale localStorage placeholders.
  const statusQuery = useQuery({
    ...statusQueryOptions,
    ...notificationPolling,
  })

  const notice = noticeQuery.data?.data?.trim() ?? ''
  const unreadNotice = notice !== lastReadNotice ? notice : ''
  const status = statusQuery.data
  const announcements = useMemo(() => {
    if (
      !status?.announcements_enabled ||
      !Array.isArray(status.announcements)
    ) {
      return []
    }
    return status.announcements.filter(
      (item): item is AnnouncementItem =>
        typeof item?.content === 'string' && item.content.trim() !== ''
    )
  }, [status])
  const unreadAnnouncements = useMemo(() => {
    const read = new Set(readAnnouncementKeys)
    return announcements.filter((item) => !read.has(getAnnouncementKey(item)))
  }, [announcements, readAnnouncementKeys])
  const unreadCount = Number(Boolean(unreadNotice)) + unreadAnnouncements.length
  const loading = noticeQuery.isLoading || statusQuery.isLoading

  useEffect(() => {
    if (loading || historyOpen || !unreadCount) {
      setReminder(null)
      return
    }

    const skip = manualLogin === login ? null : postponed
    const pendingNotice = unreadNotice === skip?.notice ? '' : unreadNotice
    const skipped = new Set(skip?.announcementKeys)
    const pending = unreadAnnouncements.filter(
      (item) => !skipped.has(getAnnouncementKey(item))
    )
    const keys = new Set(pending.map(getAnnouncementKey))
    setReminder((current) => {
      if (!pendingNotice && !pending.length) return null
      // Keep the batch stable while reading. Newly arrived items need their
      // own confirmation, but withdrawn or already confirmed items must go.
      if (
        current?.login === login &&
        (!current.notice || current.notice === pendingNotice) &&
        current.announcements.every((item) =>
          keys.has(getAnnouncementKey(item))
        )
      ) {
        return current
      }
      return {
        login,
        notice: pendingNotice,
        announcements: pending,
      }
    })
  }, [
    postponed,
    manualLogin,
    historyOpen,
    loading,
    login,
    unreadAnnouncements,
    unreadCount,
    unreadNotice,
  ])

  return {
    notice,
    announcements,
    loading,
    unreadCount,
    reminder: reminder?.login === login ? reminder : null,
    remindLater: () => {
      if (reminder?.login !== login) return
      const keys = new Set(postponed?.announcementKeys)
      for (const item of reminder.announcements) {
        keys.add(getAnnouncementKey(item))
      }
      defer({
        login,
        notice: reminder.notice || postponed?.notice || '',
        announcementKeys: unreadAnnouncements
          .map(getAnnouncementKey)
          .filter((key) => keys.has(key)),
      })
      setManualLogin(null)
      setReminder(null)
    },
    showNow: () => setManualLogin(login),
    confirmRead: () => {
      if (reminder?.login !== login) return
      confirmRead(
        reminder.notice,
        reminder.announcements.map(getAnnouncementKey),
        announcements.map(getAnnouncementKey)
      )
      setReminder(null)
      setManualLogin(null)
    },
  }
}
