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
import { useEffect, useMemo } from 'react'
import { createStore, useStore } from 'zustand'
import { persist } from 'zustand/middleware'

interface DeferredNotifications {
  login: string
  notice: string
  announcementKeys: string[]
}

interface NotificationState {
  lastReadNotice: string
  readAnnouncementKeys: string[]
  deferred: DeferredNotifications | null
  defer: (batch: DeferredNotifications) => void
  confirmRead: (notice: string, keys: string[], publishedKeys: string[]) => void
}

// The legacy, browser-wide read flags were set by simply opening the bell.
// Only explicit confirmations belong in this account's history.
export function useNotificationStore(reader: string) {
  const name = `notification-confirmations:${reader}`
  const store = useMemo(
    () =>
      createStore<NotificationState>()(
        persist(
          (set) => ({
            lastReadNotice: '',
            readAnnouncementKeys: [],
            deferred: null,
            defer: (batch) => set({ deferred: batch }),
            confirmRead: (notice, keys, publishedKeys) => {
              set((state) => {
                const read = new Set([...state.readAnnouncementKeys, ...keys])
                return {
                  lastReadNotice: notice || state.lastReadNotice,
                  // Drop obsolete revisions when confirming a new timeline batch.
                  readAnnouncementKeys: keys.length
                    ? publishedKeys.filter((key) => read.has(key))
                    : state.readAnnouncementKeys,
                }
              })
            },
          }),
          { name }
        )
      ),
    [name]
  )

  useEffect(() => {
    const sync = (event: StorageEvent) => {
      if (event.key === name && event.newValue) void store.persist.rehydrate()
    }
    window.addEventListener('storage', sync)
    return () => window.removeEventListener('storage', sync)
  }, [name, store])

  return useStore(store)
}
