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
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, assert, expect, it, vi } from 'vitest'

import { useAuthStore } from '@/stores/auth-store'

import { UsageLogs } from '..'

const navigate = vi.hoisted(() => vi.fn())
vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  getRouteApi: () => ({ useParams: () => ({ section: 'task' }) }),
  useNavigate: () => navigate,
}))
vi.mock('@/hooks/use-status', () => ({ useStatus: () => ({}) }))
vi.mock('../components/usage-logs-table', () => ({
  UsageLogsTable: () => <div>Log records</div>,
}))
vi.mock('../components/dialogs/user-info-dialog', () => ({
  UserInfoDialog: () => null,
}))
vi.mock(
  '@/features/system-settings/general/channel-affinity/cache-stats-dialog',
  () => ({
    CacheStatsDialog: () => null,
  })
)

afterEach(() => useAuthStore.getState().auth.reset())

it('keeps task category and admin scope beside the heading outside the log table', async () => {
  useAuthStore.getState().auth.setUser({ id: 1, username: 'admin', role: 10 })
  const user = userEvent.setup()
  render(<UsageLogs />)

  const header = screen
    .getByRole('heading', { name: 'Task Logs' })
    .closest('header')
  assert.isNotNull(header)
  expect(header).toHaveClass('flex', 'flex-wrap', 'items-center', 'justify-end')
  expect(header).not.toContainElement(screen.getByText('Log records'))
  const category = within(header).getByRole('tablist', { name: 'Log Type' })
  expect(category).toHaveClass('max-w-full', 'flex-wrap', 'max-sm:*:px-1.5')
  expect(
    within(category).getByRole('tab', { selected: true })
  ).toHaveTextContent('Task Logs')
  const scope = within(header).getByRole('tablist', { name: 'View scope' })
  await user.click(within(scope).getByRole('tab', { name: 'Only Mine' }))
  expect(within(scope).getByRole('tab', { selected: true })).toHaveTextContent(
    'Only Mine'
  )
  expect(navigate).not.toHaveBeenCalled()
  within(category).getByRole('tab', { selected: true }).focus()
  await user.keyboard('{ArrowLeft}')
  expect(
    within(category).getByRole('tab', { name: 'Drawing Logs' })
  ).toHaveFocus()
  await user.keyboard('{Enter}')
  expect(navigate).toHaveBeenCalledWith({
    to: '/usage-logs/$section',
    params: { section: 'drawing' },
  })
})

it('omits both switches for a member with only task logs enabled', () => {
  useAuthStore.getState().auth.setUser({
    id: 2,
    username: 'member',
    role: 1,
    sidebar_modules: JSON.stringify({ console: { midjourney: false } }),
  })
  render(<UsageLogs />)
  expect(screen.getByRole('heading', { name: 'Task Logs' })).toBeVisible()
  expect(screen.queryByRole('tablist')).not.toBeInTheDocument()
})
