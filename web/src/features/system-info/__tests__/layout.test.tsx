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
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'

import { SystemInfo } from '../index'
import type { SystemInstance } from '../types'

afterEach(cleanup)

function renderSystemInfo() {
  const client = new QueryClient({
    defaultOptions: { queries: { enabled: false, gcTime: Infinity } },
  })
  client.setQueryData<SystemInstance[]>(
    ['system-info', 'instances'],
    [
      {
        node_name: 'node-1',
        status: 'online',
        stale_after_seconds: 90,
        started_at: 100,
        last_seen_at: 200,
      },
    ]
  )
  render(
    <QueryClientProvider client={client}>
      <SystemInfo />
    </QueryClientProvider>
  )
}

it('centers the system info title and all panels within the same responsive width limit', () => {
  renderSystemInfo()

  for (const name of [
    /System Info/,
    'Instances',
    'DNS traffic allocation',
    'System Tasks',
  ]) {
    const heading = screen.getByRole('heading', { name })
    expect(heading.closest('.mx-auto')).toHaveClass(
      'w-full',
      'min-w-0',
      'max-w-[1600px]'
    )
  }
})

it('keeps horizontal scrolling inside the instances panel when the table is wider than the page', () => {
  renderSystemInfo()

  const table = screen.getByRole('table')
  expect(table.closest('section')).toContainElement(
    table.closest('.overflow-x-auto')
  )
})
