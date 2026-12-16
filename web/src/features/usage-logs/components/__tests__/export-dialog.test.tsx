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
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  defaultStringifySearch,
  RouterProvider,
} from '@tanstack/react-router'
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { toast } from 'sonner'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { ROLE } from '@/lib/roles'
import { STATUS_QUERY_KEY } from '@/lib/status-query'
import { useAuthStore } from '@/stores/auth-store'

import { ExportLogsDialog } from '../dialogs/export-logs-dialog'
import { UsageLogsProvider } from '../usage-logs-provider'

const animations = Object.getOwnPropertyDescriptor(
  Element.prototype,
  'getAnimations'
)
const DAY_MS = 24 * 60 * 60 * 1000

const exportConfig = {
  max_rows: 100000,
  currency: { type: 'CNY', symbol: '¥', rate: 7.2 },
  retention_days: 7,
  max_file_bytes: 1073741824,
}

beforeEach(() => {
  Object.defineProperty(Element.prototype, 'getAnimations', {
    configurable: true,
    value: () => [],
  })
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/log/export/config') {
      return { data: { success: true, data: exportConfig } }
    }
    return { data: { success: true, data: [], total: 0 } }
  })
})

afterEach(() => {
  if (animations) {
    Object.defineProperty(Element.prototype, 'getAnimations', animations)
  } else Reflect.deleteProperty(Element.prototype, 'getAnimations')
  cleanup()
  vi.restoreAllMocks()
  useAuthStore.getState().auth.reset()
})

function renderExport(options: {
  role: number
  status?: Record<string, unknown>
  search: Record<string, string | number | string[]>
}) {
  useAuthStore.setState((state) => ({
    auth: {
      ...state.auth,
      user: { id: 7, username: 'alice', role: options.role },
      accessToken: 'test-token',
      accessExpiresAt: Math.floor(Date.now() / 1000) + 3600,
    },
  }))
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  queryClient.setQueryData(STATUS_QUERY_KEY, options.status ?? {})
  const root = createRootRoute()
  const auth = createRoute({ getParentRoute: () => root, id: '_authenticated' })
  const logs = createRoute({
    getParentRoute: () => auth,
    path: '/usage-logs/$section',
    component: () => (
      <UsageLogsProvider>
        <h1>Common Logs</h1>
        <ExportLogsDialog />
      </UsageLogsProvider>
    ),
    validateSearch: (search: Record<string, unknown>) => search,
  })
  const query = defaultStringifySearch(options.search)
  const router = createRouter({
    routeTree: root.addChildren([auth.addChildren([logs])]),
    history: createMemoryHistory({
      initialEntries: [`/usage-logs/common${query}`],
    }),
  })
  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return router
}

const recentRange = () => ({
  startTime: Date.now() - DAY_MS,
  endTime: Date.now(),
})

it('hides Export from users when the administrator turned user export off', async () => {
  renderExport({
    role: ROLE.USER,
    status: { log_export_enabled: false },
    search: recentRange(),
  })

  await screen.findByRole('heading', { name: 'Common Logs' })
  expect(screen.queryByRole('button', { name: 'Export' })).toBeNull()
})

it('keeps Export for administrators when user export is off', async () => {
  renderExport({
    role: ROLE.ADMIN,
    status: { log_export_enabled: false },
    search: recentRange(),
  })

  expect(await screen.findByRole('button', { name: 'Export' })).toBeVisible()
})

it('blocks a range longer than the configured limit before any request', async () => {
  const post = vi.spyOn(api, 'post')
  const user = userEvent.setup()
  renderExport({
    role: ROLE.USER,
    status: { log_max_range_days: 7 },
    search: { startTime: Date.now() - 10 * DAY_MS, endTime: Date.now() },
  })

  await user.click(await screen.findByRole('button', { name: 'Export' }))

  expect(await screen.findByRole('alert')).toHaveTextContent(
    'The time range cannot exceed 7 days'
  )
  expect(
    within(screen.getByRole('dialog')).getByRole('button', { name: 'Export' })
  ).toBeDisabled()
  expect(post).not.toHaveBeenCalled()
})

it('queues the filtered ZIP in the configured currency and opens history', async () => {
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: { task_id: 'queued' } },
  })
  const user = userEvent.setup()
  const range = recentRange()
  renderExport({ role: ROLE.USER, search: { ...range, model: 'gpt-4o' } })
  await user.click(await screen.findByRole('button', { name: 'Export' }))
  const dialog = within(await screen.findByRole('dialog'))
  expect(await dialog.findByText('Export currency: CNY')).toBeVisible()
  expect(dialog.getAllByRole('tab')).toHaveLength(2)
  expect(dialog.getByRole('tab', { name: 'Background ZIP' })).toHaveAttribute(
    'aria-selected',
    'true'
  )
  await user.click(dialog.getByRole('button', { name: 'Export' }))
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/api/log/self/exports',
      expect.objectContaining({
        view: 'self',
        model_name: 'gpt-4o',
        start_timestamp: Math.floor(range.startTime / 1000),
        end_timestamp: Math.floor(range.endTime / 1000),
      })
    )
  )
  await waitFor(() =>
    expect(dialog.getByRole('tab', { name: 'Export history' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
  )
})

it('keeps history available when the selected log type cannot be exported', async () => {
  const user = userEvent.setup()
  renderExport({ role: ROLE.USER, search: { ...recentRange(), type: ['1'] } })
  await user.click(await screen.findByRole('button', { name: 'Export' }))
  const dialog = within(await screen.findByRole('dialog'))
  expect(
    await dialog.findByText(/This log type cannot be exported/)
  ).toBeVisible()
  expect(dialog.getByRole('button', { name: 'Export' })).toBeDisabled()
  expect(dialog.getByRole('tab', { name: 'Export history' })).toBeEnabled()
})

it('keeps the form open when the server refuses another export', async () => {
  const message = 'Another log export is running. Try again after it finishes.'
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: false, message, message_key: message },
  })
  const error = vi.spyOn(toast, 'error')
  const user = userEvent.setup()
  renderExport({ role: ROLE.ADMIN, search: recentRange() })
  await user.click(await screen.findByRole('button', { name: 'Export' }))
  const dialog = within(await screen.findByRole('dialog'))
  await dialog.findByText('Export currency: CNY')
  await user.click(dialog.getByRole('button', { name: 'Export' }))
  await waitFor(() => expect(error).toHaveBeenCalledWith(message))
  expect(dialog.getByRole('button', { name: 'Export' })).toBeEnabled()
})
