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
  RouterProvider,
} from '@tanstack/react-router'
import { getCoreRowModel, useReactTable } from '@tanstack/react-table'
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { formatLogQuota } from '@/lib/format'
import { Route as UsageLogsRoute } from '@/routes/_authenticated/usage-logs/$section'
import { useAuthStore } from '@/stores/auth-store'

import { fetchLogsByCategory } from '../../lib/utils'
import type { LogCategory } from '../../types'
import { CommonLogsFilterBar } from '../common-logs-filter-bar'
import { TaskLogsFilterBar } from '../task-logs-filter-bar'
import { UsageLogsProvider } from '../usage-logs-provider'
import { UsageLogsTable } from '../usage-logs-table'

const commonLogs: Record<string, unknown>[] = [
  {
    model_name: 'recent-model',
    token_name: 'recent-token',
    username: 'recent-user',
    channel: 99,
    channel_name: 'Archived channel',
    request_id: 'request-1',
    upstream_request_id: 'upstream-1',
    other: '{"status_code":429}',
  },
]
let statusCodes: number[] | null = []
let logStats: Record<string, unknown>
const pointerCaptureDescriptor = Object.getOwnPropertyDescriptor(
  HTMLElement.prototype,
  'setPointerCapture'
)

function FilterFixture(props: {
  logCategory: LogCategory
  data: Record<string, unknown>[]
}) {
  const table = useReactTable({
    data: props.data,
    columns: [],
    getCoreRowModel: getCoreRowModel(),
  })
  return (
    <UsageLogsProvider>
      {props.logCategory === 'common' ? (
        <CommonLogsFilterBar table={table} />
      ) : (
        <TaskLogsFilterBar table={table} logCategory={props.logCategory} />
      )}
    </UsageLogsProvider>
  )
}

async function renderFilter(
  logCategory: LogCategory = 'common',
  data: Record<string, unknown>[] = commonLogs,
  initialEntry = `/usage-logs/${logCategory}`,
  withTable = false
) {
  const root = createRootRoute()
  const auth = createRoute({ getParentRoute: () => root, id: '_authenticated' })
  const logs = createRoute({
    getParentRoute: () => auth,
    path: '/usage-logs/$section',
    component: () =>
      withTable ? (
        <UsageLogsProvider>
          <UsageLogsTable logCategory={logCategory} />
        </UsageLogsProvider>
      ) : (
        <FilterFixture logCategory={logCategory} data={data} />
      ),
    validateSearch: UsageLogsRoute.options.validateSearch,
  })
  const router = createRouter({
    routeTree: root.addChildren([auth.addChildren([logs])]),
    history: createMemoryHistory({
      initialEntries: [initialEntry],
    }),
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  if (window.matchMedia('(max-width: 640px)').matches) {
    await userEvent.click(
      await screen.findByRole('button', { name: /^Filter/ })
    )
  }
  await screen.findByRole('combobox', {
    name: logCategory === 'common' ? 'Model Name' : 'Task ID',
  })
  return router
}

beforeEach(() => {
  logStats = { quota: 0, rpm: 0, tpm: 0 }
  statusCodes = [200, 429, 503]
  useAuthStore.getState().auth.setUser({ id: 1, username: 'admin', role: 10 })
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url.startsWith('/api/log/stat?')) {
      return { data: { success: true, data: logStats } }
    }
    if (url.startsWith('/api/log?')) {
      return { data: { success: true, data: { items: [], total: 300 } } }
    }
    if (url === '/api/subscription/admin/plans') {
      return { data: { success: true, data: [] } }
    }
    if (url === '/api/log/status_codes') {
      if (statusCodes === null) throw new Error('Status codes unavailable')
      return { data: { success: true, data: statusCodes } }
    }
    if (url === '/api/user/models') {
      return { data: { success: true, data: ['available-model'] } }
    }
    if (url === '/api/token/?p=1&size=100') {
      return {
        data: {
          success: true,
          data: { items: [{ name: 'available-token' }], total: 1 },
        },
      }
    }
    if (url === '/api/user/') {
      return {
        data: {
          success: true,
          data: { items: [{ username: 'available-user' }], total: 1 },
        },
      }
    }
    if (url === '/api/channel') {
      return {
        data: {
          success: true,
          data: {
            items: [{ id: 7, name: 'Primary channel' }],
            total: 1,
          },
        },
      }
    }
    if (url === '/api/group/') {
      return { data: { success: true, data: ['default'] } }
    }
    return { data: { success: true, data: { quota: 0, rpm: 0, tpm: 0 } } }
  })
})

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  useAuthStore.getState().auth.setUser(null)
  if (pointerCaptureDescriptor) {
    Object.defineProperty(
      HTMLElement.prototype,
      'setPointerCapture',
      pointerCaptureDescriptor
    )
  } else {
    Reflect.deleteProperty(HTMLElement.prototype, 'setPointerCapture')
  }
})

it('loads one page at a time and refreshes only the selected filters', async () => {
  const router = await renderFilter('common', [], '/usage-logs/common', true)
  const user = userEvent.setup()
  const requests = (prefix: string) =>
    vi
      .mocked(api.get)
      .mock.calls.map(([url]) => url)
      .filter((url) => url.startsWith(prefix))
  const pages = () => requests('/api/log?')
  const stats = () => requests('/api/log/stat?')
  await waitFor(() => expect(pages()).toHaveLength(1))
  expect(pages()[0]).toContain('page_size=50')
  await router.history.push('/usage-logs/common?page=2&pageSize=50')
  await waitFor(() => expect(pages()).toHaveLength(2))
  expect(pages()[1]).toContain('p=2')
  expect(stats()).toHaveLength(1)
  await user.click(screen.getByRole('combobox', { name: 'Model Name' }))
  await user.click(
    await screen.findByRole('option', { name: 'available-model' })
  )
  const search = screen.getByRole('button', { name: 'Search' })
  await user.click(search)
  await waitFor(() =>
    expect(pages()[2]).toContain('model_name=available-model')
  )
  expect(stats()).toHaveLength(2)
  await user.click(search)
  await waitFor(() => expect(pages()).toHaveLength(4))
  expect(stats()).toHaveLength(3)
  await user.click(screen.getByRole('button', { name: 'Reset' }))
  await waitFor(() => expect(pages()).toHaveLength(5))
  expect(pages()[4]).not.toContain('model_name')
  expect(stats()).toHaveLength(4)
})

it('shows filtered request totals and weighted cache usage even when the page is empty', async () => {
  logStats = {
    quota: 500000,
    rpm: 12,
    tpm: 1200,
    metrics: {
      request_count: 4,
      failure_count: 1,
      http_429: 1,
      http_5xx: 0,
      input_tokens: 200,
      cache_read_tokens: 120,
      cache_write_tokens: 30,
      avg_ttft_ms: 1250,
      ttft_samples: 2,
      avg_output_tps: 25,
      speed_samples: 1,
      p50_ms: 500,
      p90_ms: 2000,
      p95_ms: 2000,
      p99_ms: 2000,
    },
  }
  await renderFilter('common', [], '/usage-logs/common?model=sample')
  const user = userEvent.setup()
  const cache = await screen.findByRole('button', {
    name: /Cache hit rate.*60%/,
  })
  expect(api.get).toHaveBeenCalledWith(
    expect.stringMatching(/log\/stat\?.*model_name=sample.*metrics=true/)
  )
  expect(screen.getByText('75%')).toBeVisible()
  expect(screen.getByText('25 t/s')).toBeVisible()
  expect(screen.getByText(formatLogQuota(125000))).toBeVisible()
  await user.hover(cache)
  const details = await screen.findByRole('dialog', { name: 'Cache hit rate' })
  expect(within(details).getByText('120')).toBeVisible()
  expect(within(details).getByText('30')).toBeVisible()
  expect(within(details).getByText('50')).toBeVisible()
  await user.keyboard('{Escape}')
  const latency = screen.getByRole('button', { name: /Avg. TTFT.*1.25/ })
  latency.focus()
  await user.keyboard('{Enter}')
  const timing = await screen.findByRole('dialog', { name: 'Avg. TTFT' })
  expect(within(timing).getByText('P99')).toBeVisible()
  expect(within(timing).getByText('500 ms')).toBeVisible()
  await user.keyboard('{Escape}')
  await user.click(screen.getByRole('button', { name: 'Hide' }))
  expect(screen.getAllByText('••••')).toHaveLength(2)
  expect(screen.queryByText(formatLogQuota(125000))).not.toBeInTheDocument()
})

it('separates empty measurements from a recorded zero cache hit rate', async () => {
  logStats = {
    quota: 0,
    rpm: 0,
    tpm: 0,
    metrics: {
      request_count: 1,
      failure_count: 0,
      input_tokens: 100,
      cache_read_tokens: 0,
      cache_write_tokens: 0,
      avg_ttft_ms: null,
      avg_output_tps: null,
    },
  }
  await renderFilter('common', [])
  expect(await screen.findByText('0%')).toBeVisible()
  expect(screen.getAllByText('—')).toHaveLength(2)
  expect(screen.getByText('100%')).toBeVisible()
})

it('keeps the date, type and status columns compact as the admin filter bar grows', async () => {
  await renderFilter()
  const date = screen.getByRole('button', { name: /^\d{4}-\d{2}/ })
  const grid = date.closest('.grid')
  expect(grid).toHaveClass('grid-cols-2')
  expect(grid).toHaveClass(
    /grid-cols-\[repeat\(2,11rem\)_1fr_1fr\]/,
    /grid-cols-\[.*_8rem_7\.5rem_.*_minmax\(14rem,/
  )
  for (const name of ['Type', 'Status Code', 'Username', 'Channel ID']) {
    expect(grid).toContainElement(screen.getByRole('combobox', { name }))
  }
})

it('lets admins select a user and channel without expanding the secondary filters', async () => {
  const router = await renderFilter()
  const user = userEvent.setup()
  const expand = screen.getByRole('button', { name: 'Expand' })
  expect(expand).toHaveAttribute('aria-expanded', 'false')
  expect(screen.queryByRole('combobox', { name: 'Token Name' })).toBeNull()
  expect(api.get).not.toHaveBeenCalledWith('/api/channel', expect.anything())
  expect(api.get).not.toHaveBeenCalledWith('/api/user/', expect.anything())

  await user.click(screen.getByRole('combobox', { name: 'Username' }))
  await user.click(
    await screen.findByRole('option', { name: 'available-user' })
  )
  const channelInput = screen.getByRole('combobox', { name: 'Channel ID' })
  await user.click(channelInput)
  expect(
    await screen.findByRole('option', { name: 'Archived channel (#99)' })
  ).toBeVisible()
  await user.click(
    await screen.findByRole('option', { name: 'Primary channel (#7)' })
  )
  expect(channelInput).toHaveValue('Primary channel (#7)')
  expect(expand).toHaveAccessibleName('Expand')
  expect(screen.getByRole('button', { name: 'Reset' })).toBeEnabled()
  expect(api.get).not.toHaveBeenCalledWith('/api/token/?p=1&size=100')
  await user.click(screen.getByRole('button', { name: 'Search' }))
  await waitFor(() =>
    expect(router.state.location.search).toMatchObject({
      username: 'available-user',
      channel: '7',
    })
  )
})

it('counts only hidden filters on the desktop expand button', async () => {
  await renderFilter(
    'common',
    [],
    '/usage-logs/common?username=test&channel=%227%22&token=key'
  )
  expect(screen.getByRole('button', { name: /^Expand\s*1$/ })).toBeVisible()
  await waitFor(() =>
    expect(screen.getByRole('combobox', { name: 'Channel ID' })).toHaveValue(
      'Primary channel (#7)'
    )
  )
})

it('recommends models immediately and token and request IDs after expansion', async () => {
  await renderFilter()
  const user = userEvent.setup()

  await user.click(screen.getByRole('combobox', { name: 'Model Name' }))
  expect(
    await screen.findByRole('option', { name: 'available-model' })
  ).toBeVisible()
  expect(screen.getByRole('option', { name: 'recent-model' })).toBeVisible()
  await user.keyboard('{Escape}')

  expect(api.get).not.toHaveBeenCalledWith('/api/token/?p=1&size=100')
  await user.click(screen.getByRole('button', { name: 'Expand' }))
  for (const [field, option] of [
    ['Token Name', 'available-token'],
    ['Request ID', 'request-1'],
    ['Upstream Request ID', 'upstream-1'],
  ]) {
    await user.click(screen.getByRole('combobox', { name: field }))
    expect(await screen.findByRole('option', { name: option })).toBeVisible()
    await user.keyboard('{Escape}')
  }
})

it('recommends recent task IDs while keeping custom task IDs editable', async () => {
  const router = await renderFilter('task', [{ task_id: 'task-1' }])
  const user = userEvent.setup()
  const input = screen.getByRole('combobox', { name: 'Task ID' })

  await user.click(input)
  await user.click(await screen.findByRole('option', { name: 'task-1' }))
  await user.clear(input)
  await user.type(input, 'custom-task')
  await user.click(screen.getByRole('button', { name: 'Search' }))

  await waitFor(() =>
    expect(router.state.location.search).toMatchObject({
      filter: 'custom-task',
    })
  )
})

it('offers configured status codes beyond the current page and sends the selection to the log API', async () => {
  const router = await renderFilter(
    'common',
    commonLogs,
    '/usage-logs/common?page=3&model=recent-model'
  )
  const user = userEvent.setup()
  const statusInput = screen.getByRole('combobox', { name: 'Status Code' })
  expect(api.get).not.toHaveBeenCalledWith('/api/log/status_codes')
  await user.click(statusInput)
  expect(statusInput).toHaveAttribute('aria-expanded', 'true')
  await screen.findByRole('option', { name: 'HTTP 503' })
  await user.keyboard('{End}{Enter}')
  expect(statusInput).toHaveAttribute('aria-expanded', 'false')
  expect(statusInput).toHaveTextContent('HTTP 503')
  expect(router.state.location.search).not.toHaveProperty('statusCode')
  await user.click(screen.getByRole('button', { name: 'Search' }))
  await waitFor(() =>
    expect(router.state.location.search).toMatchObject({
      statusCode: '503',
      model: 'recent-model',
      page: 1,
    })
  )
  await fetchLogsByCategory({
    logCategory: 'common',
    isAdmin: true,
    page: 1,
    pageSize: 20,
    searchParams: router.state.location.search,
    columnFilters: [],
  })
  expect(api.get).toHaveBeenCalledWith(
    expect.stringMatching(/\/api\/log\?.*status_code=503/)
  )
})

it('restores a status from the URL, clears it with All, and resets it with other filters', async () => {
  const router = await renderFilter(
    'common',
    [],
    '/usage-logs/common?statusCode=429'
  )
  const user = userEvent.setup()
  const input = screen.getByRole('combobox', { name: 'Status Code' })
  expect(input).toHaveTextContent('HTTP 429')
  await user.click(input)
  await user.click(await screen.findByRole('option', { name: /^All$/ }))
  await user.click(screen.getByRole('button', { name: 'Search' }))
  await waitFor(() =>
    expect(router.state.location.search).not.toHaveProperty('statusCode')
  )
  await router.history.push('/usage-logs/common?statusCode=503')
  await waitFor(() => expect(input).toHaveTextContent('HTTP 503'))
  await user.click(screen.getByRole('button', { name: 'Reset' }))
  await waitFor(() =>
    expect(router.state.location.search).not.toHaveProperty('statusCode')
  )
  expect(input).not.toHaveTextContent('HTTP 503')
})

it.each([{ codes: [] }, { codes: null }])(
  'keeps a linked status usable when recorded choices are empty or unavailable ($codes)',
  async ({ codes }) => {
    statusCodes = codes
    await renderFilter('common', [], '/usage-logs/common?statusCode=502')
    const input = screen.getByRole('combobox', { name: 'Status Code' })
    expect(input).toHaveTextContent('HTTP 502')
    await userEvent.click(input)
    expect(
      await screen.findByRole('option', { name: 'HTTP 502' })
    ).toBeVisible()
    expect(
      screen.queryByRole('option', { name: 'HTTP 429' })
    ).not.toBeInTheDocument()
    expect(screen.getByRole('option', { name: /^All$/ })).toBeVisible()
  }
)

it('hides the status control and omits its API parameter in the personal log view', async () => {
  useAuthStore.getState().auth.setUser({ id: 2, username: 'user', role: 1 })
  const router = await renderFilter(
    'common',
    [],
    '/usage-logs/common?statusCode=503'
  )
  expect(
    screen.queryByRole('combobox', { name: 'Status Code' })
  ).not.toBeInTheDocument()
  expect(screen.queryByRole('combobox', { name: 'Username' })).toBeNull()
  expect(screen.queryByRole('combobox', { name: 'Channel ID' })).toBeNull()
  expect(api.get).not.toHaveBeenCalledWith('/api/log/status_codes')
  await fetchLogsByCategory({
    logCategory: 'common',
    isAdmin: false,
    page: 1,
    pageSize: 20,
    searchParams: router.state.location.search,
    columnFilters: [],
  })
  expect(api.get).toHaveBeenCalledWith(
    expect.stringMatching(/\/api\/log\/self\?/)
  )
  expect(api.get).not.toHaveBeenCalledWith(
    expect.stringContaining('status_code=')
  )
})

it('selects a status in the mobile drawer and applies it when Search is pressed', async () => {
  Object.defineProperty(HTMLElement.prototype, 'setPointerCapture', {
    configurable: true,
    value: vi.fn(),
  })
  const matchMedia = window.matchMedia
  vi.spyOn(window, 'matchMedia').mockImplementation((query) => ({
    ...matchMedia(query),
    matches: query === '(max-width: 640px)',
  }))
  const router = await renderFilter()
  const user = userEvent.setup()
  const drawer = screen.getByRole('dialog')
  for (const name of ['Username', 'Channel ID']) {
    expect(within(drawer).getByRole('combobox', { name })).toBeVisible()
  }
  await user.click(screen.getByRole('combobox', { name: 'Status Code' }))
  await user.click(await screen.findByRole('option', { name: 'HTTP 503' }))
  expect(router.state.location.search).not.toHaveProperty('statusCode')
  const dialog = screen.getByRole('dialog')
  await user.click(within(dialog).getByRole('button', { name: 'Search' }))
  await waitFor(() =>
    expect(router.state.location.search).toMatchObject({
      statusCode: '503',
      page: 1,
    })
  )
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
})
