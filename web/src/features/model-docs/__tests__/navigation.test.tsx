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
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'
import { api } from '@/lib/api'
import { STATUS_QUERY_KEY } from '@/lib/status-query'

import { ModelDocs } from '../index'

const entry = {
  model: 'sample-id',
  title: 'Example model',
  vendor: 'Example provider',
  slug: 'sample',
  category: 'video',
  interface_name: 'Standard',
  interface_key: 'default',
  summary: '',
  updated_at: '2026-08-04',
}
const catalog = [
  entry,
  {
    ...entry,
    slug: 'sample-alt',
    interface_name: 'Native',
    interface_key: 'native',
  },
]

const animations = Object.getOwnPropertyDescriptor(
  Element.prototype,
  'getAnimations'
)
afterEach(() => {
  vi.unstubAllGlobals()
  if (animations) {
    Object.defineProperty(Element.prototype, 'getAnimations', animations)
  } else Reflect.deleteProperty(Element.prototype, 'getAnimations')
})

function renderDocs(
  options: {
    mobile?: boolean
    guide?: string
    empty?: boolean
    failure?: boolean
  } = {}
) {
  Object.defineProperty(Element.prototype, 'getAnimations', {
    configurable: true,
    value: () => [],
  })
  vi.stubGlobal('scrollTo', vi.fn())
  if (!options.mobile) {
    const media = window.matchMedia
    vi.stubGlobal('matchMedia', (query: string) => ({
      ...media(query),
      matches: query.includes('min-width') || media(query).matches,
    }))
  }
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  client.setQueryData(STATUS_QUERY_KEY, {
    server_address: 'https://example.com/proxy/v1/',
  })
  if (!options.failure) {
    client.setQueryData(['model-docs'], {
      success: true,
      data: options.empty ? [] : catalog,
    })
  }
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: false, message: 'catalog unavailable' },
  })
  const root = createRootRoute()
  const parent = createRoute({ getParentRoute: () => root, path: 'model-docs' })
  const route = createRoute({
    getParentRoute: () => parent,
    path: '/',
    component: ModelDocs,
    validateSearch: (search: Record<string, unknown>) => search,
  })
  const router = createRouter({
    routeTree: root.addChildren([parent.addChildren([route])]),
    history: createMemoryHistory({
      initialEntries: [
        options.guide ? `/model-docs?guide=${options.guide}` : '/model-docs',
      ],
    }),
  })
  render(
    <QueryClientProvider client={client}>
      <TooltipProvider>
        <RouterProvider router={router} />
      </TooltipProvider>
    </QueryClientProvider>
  )
  return userEvent.setup()
}

test('searching for a mode keeps the current document until the matching link is opened', async () => {
  const user = renderDocs()
  const search = await screen.findByRole('textbox', { name: 'Search docs' })
  const page = screen.getByRole('main')
  expect(page).toHaveClass('mx-auto', 'max-w-[1560px]')
  expect(screen.getByTitle('Example model - Standard')).toHaveAttribute(
    'sandbox',
    'allow-same-origin'
  )
  await user.type(search, 'native')
  expect(screen.getByTitle('Example model - Standard')).toBeInTheDocument()
  const link = screen.getByRole('link', { name: 'Example model' })
  expect(link).toHaveAttribute('href', '/model-docs?slug=sample-alt')
  await user.click(link)
  expect(await screen.findByTitle('Example model - Native')).toHaveAttribute(
    'src',
    '/api/model-docs/sample-alt'
  )
  await user.click(screen.getByRole('combobox', { name: 'Switch API mode' }))
  await user.click(await screen.findByRole('option', { name: 'Standard' }))
  expect(
    await screen.findByTitle('Example model - Standard')
  ).toBeInTheDocument()
})

test('an empty catalog keeps guides usable and searches inside collapsed groups', async () => {
  const user = renderDocs({ empty: true })
  const toggle = await screen.findByRole('button', {
    name: 'Configuration managers',
  })
  expect(toggle).toHaveAttribute('aria-expanded', 'true')
  toggle.focus()
  await user.keyboard('{Enter}')
  expect(toggle).toHaveAttribute('aria-expanded', 'false')
  await user.type(
    screen.getByRole('textbox', { name: 'Search docs' }),
    'cc switch'
  )
  await user.click(screen.getByRole('link', { name: 'CC Switch' }))
  const article = await screen.findByRole('article', { name: 'CC Switch' })
  expect(within(article).getByText('https://example.com/proxy')).toBeVisible()
  await user.click(within(article).getByRole('tab', { name: 'Codex CLI' }))
  expect(
    within(article).getByText('https://example.com/proxy/v1')
  ).toBeVisible()
  expect(
    within(article).getByRole('tab', { name: 'Codex CLI' })
  ).toHaveAttribute('aria-selected', 'true')
})

test('a catalog failure leaves the linked guide and shell selection available', async () => {
  const user = renderDocs({ guide: 'claude-code', failure: true })
  expect(
    await screen.findByText('Unable to load model documentation')
  ).toBeInTheDocument()
  const article = await screen.findByRole('article', { name: 'Claude Code' })
  await user.click(
    within(article).getByRole('tab', { name: 'PowerShell 7.1+' })
  )
  expect(article).toHaveTextContent(
    "$env:ANTHROPIC_BASE_URL = 'https://example.com/proxy'"
  )
  expect(article).toHaveTextContent('$env:ANTHROPIC_AUTH_TOKEN = Read-Host')
})

test('on mobile the reader opens first and choosing a guide closes the menu', async () => {
  const user = renderDocs({ mobile: true, guide: 'codex' })
  expect(await screen.findByRole('article', { name: 'Codex CLI' })).toHaveClass(
    'overflow-auto'
  )
  expect(screen.queryByRole('textbox', { name: 'Search docs' })).toBeNull()
  await user.click(screen.getByRole('button', { name: 'Developer docs' }))
  const menu = await screen.findByRole('dialog', { name: 'Developer docs' })
  await user.click(within(menu).getByRole('link', { name: 'OpenCode' }))
  expect(await screen.findByRole('article', { name: 'OpenCode' })).toBeVisible()
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  await user.click(screen.getByRole('button', { name: 'On this page' }))
  expect(
    await screen.findByRole('button', { name: 'Configure the model' })
  ).toBeVisible()
})
