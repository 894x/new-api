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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { NotificationPopover } from '@/components/notification-popover'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'
import { useSystemConfigStore } from '@/stores/system-config-store'

let client: QueryClient
let notice: string
let enabled: boolean
const originalGetAnimations = Element.prototype.getAnimations
let announcements: { id: number; content: string; publishDate: string }[]
const item = {
  id: 1,
  content: 'Scheduled maintenance',
  publishDate: '2026-01-01T10:00:00Z',
}

function showNotifications() {
  return render(
    <QueryClientProvider client={client}>
      <NotificationPopover />
    </QueryClientProvider>
  )
}

function signIn(sid: string) {
  useAuthStore.getState().auth.setBundle({
    user: { id: 1, username: 'reader', role: 1 },
    session: {
      sid,
      current: true,
      login_method: 'password',
      ip: '',
      user_agent: '',
      created_at: 1700000000,
      last_active_at: 1700000000,
      expires_at: 1700100000,
    },
    access_token: 'test',
    token_type: 'Bearer',
    access_expires_at: 1700000600,
  })
}

beforeEach(() => {
  Element.prototype.getAnimations ??= () => []
  localStorage.clear()
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  notice = ''
  enabled = true
  announcements = []
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    const data =
      url === '/api/notice'
        ? notice
        : { announcements_enabled: enabled, announcements }
    return { data: { success: true, data } }
  })
})

afterEach(() => {
  cleanup()
  Element.prototype.getAnimations = originalGetAnimations
  client.clear()
  vi.useRealTimers()
  useAuthStore.setState(useAuthStore.getInitialState(), true)
  useSystemConfigStore.setState(useSystemConfigStore.getInitialState(), true)
  localStorage.clear()
})

test('the bell can reopen deferred updates for explicit confirmation across reloads', async () => {
  notice = 'New service hours'
  announcements = [item]
  const view = showNotifications()
  const dialog = await screen.findByRole('alertdialog', {
    name: 'System Announcements',
  })
  expect(await within(dialog).findByText(notice)).toBeVisible()
  expect(await within(dialog).findByText(item.content)).toBeVisible()
  await userEvent.click(within(dialog).getByRole('button', { name: 'Later' }))
  const bell = await screen.findByRole('button', { name: 'Notifications' })
  expect(bell).toHaveTextContent('2')
  await userEvent.click(bell)
  const confirm = await screen.findByRole('button', { name: 'Mark as read' })
  confirm.focus()
  await userEvent.keyboard('{Enter}')
  expect(
    await screen.findByRole('button', { name: 'Notifications' })
  ).not.toHaveTextContent('2')
  view.unmount()
  client.clear()
  showNotifications()
  await userEvent.click(screen.getByRole('button', { name: 'Notifications' }))
  expect(await screen.findByText(notice)).toBeVisible()
  await userEvent.click(screen.getByRole('button', { name: 'Close' }))
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  notice = 'Updated service hours'
  await client.invalidateQueries({ queryKey: ['notice'] })
  const update = await screen.findByRole('alertdialog')
  expect(within(update).getByText(notice)).toBeVisible()
  expect(within(update).queryByText(item.content)).not.toBeInTheDocument()
})

test.each(['Later', 'Escape'])(
  '%s defers the notice across reloads until the next login',
  async (action) => {
    signIn('initial-login')
    notice = 'Please review'
    const view = showNotifications()
    await screen.findByRole('alertdialog')
    if (action === 'Escape') {
      await userEvent.keyboard('{Escape}')
    } else {
      await userEvent.click(screen.getByRole('button', { name: 'Later' }))
    }
    expect(
      await screen.findByRole('button', { name: 'Notifications' })
    ).toHaveTextContent('1')
    view.unmount()
    client.clear()
    signIn('initial-login')
    showNotifications()
    expect(await screen.findByText('1')).toBeVisible()
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    act(() => signIn('next-login'))
    expect(await screen.findByRole('alertdialog')).toHaveTextContent(notice)
    await userEvent.click(screen.getByRole('button', { name: 'Mark as read' }))
    act(() => signIn('third-login'))
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  }
)

test('a new account and a replacement announcement with a reused ID both prompt again', async () => {
  announcements = [item]
  useAuthStore.getState().auth.setUser({ id: 1, username: 'first', role: 1 })
  showNotifications()
  await userEvent.click(
    await screen.findByRole('button', { name: 'Mark as read' })
  )
  await screen.findByRole('button', { name: 'Notifications' })
  act(() =>
    useAuthStore.getState().auth.setUser({ id: 2, username: 'second', role: 1 })
  )
  expect(await screen.findByRole('alertdialog')).toHaveTextContent(item.content)
  await userEvent.click(screen.getByRole('button', { name: 'Mark as read' }))
  announcements = [{ ...item, content: 'Replacement' }]
  await client.invalidateQueries({ queryKey: ['status'] })
  expect(await screen.findByRole('alertdialog')).toHaveTextContent(
    'Replacement'
  )
})

test('polling only interrupts for new content after a user defers a timeline announcement', async () => {
  signIn('initial-login')
  enabled = false
  announcements = [item]
  vi.useFakeTimers()
  showNotifications()
  await act(() => vi.advanceTimersByTimeAsync(100))
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  enabled = true
  await act(() => vi.advanceTimersByTimeAsync(60_000))
  expect(screen.getByRole('alertdialog')).toHaveTextContent(item.content)
  fireEvent.click(screen.getByRole('button', { name: 'Later' }))
  await act(() => vi.advanceTimersByTimeAsync(600_000))
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  notice = 'A new notice'
  await act(() => vi.advanceTimersByTimeAsync(60_000))
  expect(screen.getByRole('alertdialog')).toHaveTextContent(notice)
  expect(screen.getByRole('alertdialog')).not.toHaveTextContent(item.content)
  fireEvent.click(screen.getByRole('button', { name: 'Mark as read' }))
  await act(() => vi.advanceTimersByTimeAsync(60_000))
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  act(() => signIn('next-login'))
  expect(screen.getByRole('alertdialog')).toHaveTextContent(item.content)
  expect(screen.getByRole('alertdialog')).not.toHaveTextContent(notice)
})

test('a notification arriving during reading requires its own confirmation', async () => {
  notice = 'Already on screen'
  showNotifications()
  expect(await screen.findByRole('alertdialog')).toHaveTextContent(notice)
  announcements = [item]
  await client.invalidateQueries({ queryKey: ['status'] })
  await userEvent.click(screen.getByRole('button', { name: 'Mark as read' }))
  const next = await screen.findByRole('alertdialog')
  expect(next).toHaveTextContent(item.content)
  expect(next).not.toHaveTextContent(notice)
  await userEvent.click(screen.getByRole('button', { name: 'Mark as read' }))
  const bell = await screen.findByRole('button', { name: 'Notifications' })
  await userEvent.click(bell)
  expect(await screen.findByRole('tab', { name: 'Notice' })).toHaveAttribute(
    'aria-selected',
    'true'
  )
  await userEvent.click(screen.getByRole('tab', { name: 'Timeline' }))
  expect(await screen.findByText(item.content)).toBeVisible()
})

test('a long timeline includes unread entries beyond the first twenty and keeps the action outside the scroll area', async () => {
  announcements = Array.from({ length: 21 }, (_, id) => ({
    ...item,
    id,
    content: `Release ${id + 1}`,
  }))
  const view = showNotifications()
  const dialog = await screen.findByRole('alertdialog')
  const last = within(dialog).getByText('Release 21')
  const body = last.closest('.overflow-y-auto')
  expect(body).toHaveClass('overscroll-contain')
  const button = within(dialog).getByRole('button', { name: 'Mark as read' })
  expect(body).not.toContainElement(button)
  await userEvent.click(button)
  view.unmount()
  showNotifications()
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
})

test('a failed notice request does not hide the timeline or mark a later recovery read', async () => {
  notice = 'Recovered notice'
  announcements = [item]
  vi.mocked(api.get).mockRejectedValueOnce(new Error('Offline'))
  showNotifications()
  expect(await screen.findByRole('alertdialog')).toHaveTextContent(item.content)
  await userEvent.click(screen.getByRole('button', { name: 'Mark as read' }))
  await client.invalidateQueries({ queryKey: ['notice'] })
  expect(await screen.findByRole('alertdialog')).toHaveTextContent(notice)
})
